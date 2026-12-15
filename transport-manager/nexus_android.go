//go:build android

package transportmanager

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/otsi/neverdark/transport-manager/nexus/connectip"
	"golang.org/x/sys/unix"
)

// NexusLabSession owns a lab carrier on a protected UDP socket and a duplicate
// of the Android VpnService TUN descriptor. It grants no entitlement.
type NexusLabSession struct {
	cancel  context.CancelFunc
	done    chan struct{}
	carrier string
	stats   connectip.BridgeStats
	tunCh   chan *connectip.NativeDevice
	mu      sync.Mutex
	err     error
}

func (s *NexusLabSession) Carrier() string { return s.carrier }

// StartNexusLab opens the isolated NEXUS carrier and attaches the supplied TUN.
// The caller still owns the original descriptor and its OS routing policy.
func StartNexusLab(fd int32, gateway, addresses string, gatewayCA, deviceCertificate, deviceKey []byte, protector SocketProtector) (*NexusLabSession, error) {
	var prefixes []netip.Prefix
	for _, address := range strings.Split(addresses, ",") {
		prefix, err := netip.ParsePrefix(strings.TrimSpace(address))
		if err != nil || prefix.Addr().Is4In6() || prefix.Bits() != prefix.Addr().BitLen() {
			return nil, errors.New("NEXUS requires assigned /32 or /128 addresses")
		}
		prefixes = append(prefixes, prefix)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(gatewayCA) {
		return nil, errors.New("invalid NEXUS gateway CA")
	}
	cert, err := tls.X509KeyPair(deviceCertificate, deviceKey)
	if err != nil {
		return nil, errors.New("invalid NEXUS lab device credential")
	}
	return startNexusSession(fd, gateway, prefixes, roots, cert, protector, "h3")
}

// StartNexus is the production entry point. The device key stays in the Android
// Keystore; signer only signs digests. The tunnel address comes from the
// control-plane-issued certificate, so the app cannot choose its own address.
func StartNexus(fd int32, gateway string, gatewayCA, deviceCertPEM []byte, signer NexusSigner, protector SocketProtector) (*NexusLabSession, error) {
	return StartNexusWithMode(fd, gateway, gatewayCA, deviceCertPEM, signer, protector, "auto")
}

// StartNexusWithMode is like StartNexus but accepts carrierMode: "auto", "h3", or "h2".
func StartNexusWithMode(fd int32, gateway string, gatewayCA, deviceCertPEM []byte, signer NexusSigner, protector SocketProtector, carrierMode string) (*NexusLabSession, error) {
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(gatewayCA) {
		return nil, errors.New("invalid NEXUS gateway CA")
	}
	cert, prefix, err := nexusCredential(signer, deviceCertPEM)
	if err != nil {
		return nil, err
	}
	if cert.Leaf != nil && time.Now().After(cert.Leaf.NotAfter) {
		return nil, errors.New("NEXUS device certificate expired")
	}
	return startNexusSession(fd, gateway, []netip.Prefix{prefix}, roots, cert, protector, carrierMode)
}

// DialNexusSession connects and protects the carrier socket BEFORE the Android
// TUN device is established, then AttachTUN starts packet bridging.
func DialNexusSession(gateway string, gatewayCA, deviceCertPEM []byte, signer NexusSigner, protector SocketProtector, carrierMode string) (*NexusLabSession, error) {
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(gatewayCA) {
		return nil, errors.New("invalid NEXUS gateway CA")
	}
	cert, prefix, err := nexusCredential(signer, deviceCertPEM)
	if err != nil {
		return nil, err
	}
	if cert.Leaf != nil && time.Now().After(cert.Leaf.NotAfter) {
		return nil, errors.New("NEXUS device certificate expired")
	}
	return startNexusSession(-1, gateway, []netip.Prefix{prefix}, roots, cert, protector, carrierMode)
}

func startNexusSession(fd int32, gateway string, prefixes []netip.Prefix, roots *x509.CertPool, cert tls.Certificate, protector SocketProtector, carrierMode string) (*NexusLabSession, error) {
	if protector == nil {
		return nil, errors.New("NEXUS needs socket protection")
	}
	remote, err := net.ResolveUDPAddr("udp", gateway)
	if err != nil {
		return nil, err
	}
	var dev *connectip.NativeDevice
	if fd >= 0 {
		duplicate, err := unix.FcntlInt(uintptr(fd), unix.F_DUPFD_CLOEXEC, 0)
		if err != nil {
			return nil, err
		}
		file := os.NewFile(uintptr(duplicate), "nexus-vpn-tun")
		dev, err = connectip.AdoptTUN(file)
		if err != nil {
			_ = file.Close()
			return nil, err
		}
	}
	ctl := func(_, _ string, control syscall.RawConn) error {
		safe := false
		if err := control.Control(func(sock uintptr) { safe = protector.Protect(int32(sock)) }); err != nil {
			return err
		}
		if !safe {
			return errors.New("Android refused to protect the NEXUS socket")
		}
		return nil
	}
	tlsCfg := &tls.Config{RootCAs: roots, Certificates: []tls.Certificate{cert}}

	// 1. Race HTTP/3 (4s QUIC timeout) vs HTTP/2 over TLS 1.3 TCP (started after 250ms).
	type raceResult struct {
		tunnel  *connectip.Tunnel
		closer  interface{ Close() error }
		packet  net.PacketConn
		carrier string
		err     error
	}
	resCh := make(chan raceResult, 2)
	raceCtx, raceCancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer raceCancel()

	dialH2 := func(ctx context.Context) (*connectip.HTTP2Client, error) {
		d := &net.Dialer{Timeout: 6 * time.Second, Control: ctl}
		return connectip.DialHTTP2WithDialer(ctx, gateway, tlsCfg, d)
	}

	var winner raceResult
	if carrierMode == "h2" {
		h2Ctx, h2Cancel := context.WithTimeout(context.Background(), 8*time.Second)
		c, herr := dialH2(h2Ctx)
		h2Cancel()
		if herr != nil {
			if dev != nil {
				_ = dev.Close()
			}
			return nil, herr
		}
		winner = raceResult{tunnel: c.Tunnel, closer: c, carrier: "h2"}
	} else {
		go func() {
			h3Ctx, h3Cancel := context.WithTimeout(raceCtx, 4*time.Second)
			defer h3Cancel()
			listener := net.ListenConfig{Control: ctl}
			network := "udp6"
			if remote.IP.To4() != nil {
				network = "udp4"
			}
			p, perr := listener.ListenPacket(h3Ctx, network, ":0")
			if perr != nil {
				resCh <- raceResult{err: perr}
				return
			}
			c, cerr := connectip.DialOnSocket(h3Ctx, gateway, tlsCfg, p.(*net.UDPConn), remote)
			if cerr != nil {
				_ = p.Close()
				resCh <- raceResult{err: cerr}
				return
			}
			resCh <- raceResult{tunnel: c.Tunnel, closer: c, packet: p, carrier: "h3"}
		}()

		h2Timer := time.NewTimer(250 * time.Millisecond)
		defer h2Timer.Stop()
		h2Started := false
		startH2 := func() {
			if h2Started || carrierMode == "h3" {
				return
			}
			h2Started = true
			go func() {
				c, err := dialH2(raceCtx)
				if err != nil {
					resCh <- raceResult{err: err}
					return
				}
				resCh <- raceResult{tunnel: c.Tunnel, closer: c, carrier: "h2"}
			}()
		}

		var errs []error
		expectedResults := 1
		for winner.tunnel == nil {
			if len(errs) >= expectedResults && (h2Started || carrierMode == "h3") {
				break
			}
			select {
			case <-h2Timer.C:
				if carrierMode != "h3" {
					expectedResults = 2
					startH2()
				}
			case r := <-resCh:
				if r.tunnel != nil {
					winner = r
					break
				}
				errs = append(errs, r.err)
				if !h2Started && carrierMode != "h3" {
					h2Timer.Stop()
					expectedResults = 2
					startH2()
				}
			case <-raceCtx.Done():
				errs = append(errs, raceCtx.Err())
				if dev != nil {
					_ = dev.Close()
				}
				return nil, errors.Join(errs...)
			}
		}
		if winner.tunnel == nil {
			if dev != nil {
				_ = dev.Close()
			}
			return nil, errors.Join(errs...)
		}
		if h2Started {
			go func() {
				select {
				case other := <-resCh:
					if other.closer != nil {
						_ = other.closer.Close()
					}
					if other.packet != nil {
						_ = other.packet.Close()
					}
				case <-time.After(9 * time.Second):
				}
			}()
		}
	}

	sessionCtx, stop := context.WithCancel(context.Background())
	tunCh := make(chan *connectip.NativeDevice, 1)
	if dev != nil {
		tunCh <- dev
	}
	session := &NexusLabSession{cancel: stop, done: make(chan struct{}), carrier: winner.carrier, tunCh: tunCh}
	go func() {
		defer close(session.done)
		var activeDev *connectip.NativeDevice
		select {
		case activeDev = <-tunCh:
		case <-sessionCtx.Done():
			_ = winner.closer.Close()
			if winner.packet != nil {
				_ = winner.packet.Close()
			}
			return
		}
		defer activeDev.Close()
		err := connectip.BridgeWithStats(sessionCtx, winner.tunnel, activeDev, prefixes, false, &session.stats)
		_ = winner.closer.Close()
		if winner.packet != nil {
			_ = winner.packet.Close()
		}
		// If QUIC was blackholed after connect, fail over to HTTP/2 TCP without closing TUN.
		if err != nil && sessionCtx.Err() == nil && winner.packet != nil {
			h2Ctx, h2Cancel := context.WithTimeout(sessionCtx, 8*time.Second)
			h2, herr := dialH2(h2Ctx)
			h2Cancel()
			if herr == nil {
				err = connectip.BridgeWithStats(sessionCtx, h2.Tunnel, activeDev, prefixes, false, &session.stats)
				_ = h2.Close()
			}
		}
		session.mu.Lock()
		session.err = err
		session.mu.Unlock()
	}()
	return session, nil
}

func (s *NexusLabSession) AttachTUN(fd int32) error {
	if fd < 0 {
		return errors.New("invalid TUN fd")
	}
	duplicate, err := unix.FcntlInt(uintptr(fd), unix.F_DUPFD_CLOEXEC, 0)
	if err != nil {
		return err
	}
	file := os.NewFile(uintptr(duplicate), "nexus-vpn-tun")
	dev, err := connectip.AdoptTUN(file)
	if err != nil {
		_ = file.Close()
		return err
	}
	select {
	case s.tunCh <- dev:
		return nil
	default:
		_ = dev.Close()
		return errors.New("TUN already attached")
	}
}

func (s *NexusLabSession) Stop() {
	s.cancel()
	<-s.done
}

func (s *NexusLabSession) Stats() string {
	return fmt.Sprintf("firstReturnMs=%d devRead=%d tunSent=%d tunRecv=%d devWrite=%d tunToGw=%d",
		s.stats.FirstReturnMs.Load(), s.stats.DevRead.Load(), s.stats.TunSent.Load(), s.stats.TunRecv.Load(), s.stats.DevWrite.Load(), s.stats.TunToGateway.Load())
}

func (s *NexusLabSession) LastError() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err == nil || errors.Is(s.err, context.Canceled) {
		return ""
	}
	return s.err.Error()
}
