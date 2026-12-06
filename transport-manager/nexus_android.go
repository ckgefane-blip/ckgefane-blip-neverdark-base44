//go:build android

package transportmanager

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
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
	cancel context.CancelFunc
	done   chan struct{}
	mu     sync.Mutex
	err    error
}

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
	return startNexusSession(fd, gateway, prefixes, roots, cert, protector)
}

// StartNexus is the production entry point. The device key stays in the Android
// Keystore; signer only signs digests. The tunnel address comes from the
// control-plane-issued certificate, so the app cannot choose its own address.
func StartNexus(fd int32, gateway string, gatewayCA, deviceCertPEM []byte, signer NexusSigner, protector SocketProtector) (*NexusLabSession, error) {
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
	return startNexusSession(fd, gateway, []netip.Prefix{prefix}, roots, cert, protector)
}

func startNexusSession(fd int32, gateway string, prefixes []netip.Prefix, roots *x509.CertPool, cert tls.Certificate, protector SocketProtector) (*NexusLabSession, error) {
	if fd < 0 || protector == nil {
		return nil, errors.New("NEXUS needs a native TUN and socket protection")
	}
	remote, err := net.ResolveUDPAddr("udp", gateway)
	if err != nil {
		return nil, err
	}
	duplicate, err := unix.FcntlInt(uintptr(fd), unix.F_DUPFD_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(duplicate), "nexus-vpn-tun")
	dev, err := connectip.AdoptTUN(file)
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	listener := net.ListenConfig{Control: func(_, _ string, control syscall.RawConn) error {
		safe := false
		if err := control.Control(func(sock uintptr) { safe = protector.Protect(int32(sock)) }); err != nil {
			return err
		}
		if !safe {
			return errors.New("Android refused to protect the NEXUS socket")
		}
		return nil
	}}
	network := "udp6"
	if remote.IP.To4() != nil {
		network = "udp4"
	}
	packet, err := listener.ListenPacket(ctx, network, ":0")
	if err != nil {
		_ = dev.Close()
		return nil, err
	}
	client, err := connectip.DialOnSocket(ctx, gateway, &tls.Config{RootCAs: roots, Certificates: []tls.Certificate{cert}}, packet.(*net.UDPConn), remote)
	if err != nil {
		_ = packet.Close()
		_ = dev.Close()
		return nil, err
	}
	sessionCtx, stop := context.WithCancel(context.Background())
	session := &NexusLabSession{cancel: stop, done: make(chan struct{})}
	go func() {
		defer close(session.done)
		defer client.Close()
		defer packet.Close()
		defer dev.Close()
		err := connectip.Bridge(sessionCtx, client.Tunnel, dev, prefixes, false)
		session.mu.Lock()
		session.err = err
		session.mu.Unlock()
	}()
	return session, nil
}

func (s *NexusLabSession) Stop() {
	s.cancel()
	<-s.done
}

func (s *NexusLabSession) LastError() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err == nil || errors.Is(s.err, context.Canceled) {
		return ""
	}
	return s.err.Error()
}
