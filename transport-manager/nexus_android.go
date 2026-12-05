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

// NexusLabSession owns a lab carrier on a protected socket and a duplicate
// of the Android VpnService TUN descriptor. It grants no entitlement.
//
// The carrier is picked by the lab ladder (QUIC/HTTP-3 first, HTTP/2 after
// a 250 ms stagger; first success wins). Carrier() reports the winner so
// the lab UI can show it truthfully. TunnelCounts() reports tunnelled
// packets (sent/received) for the G2 Disconnect gate. Migrate() performs
// one-path-at-a-time QUIC migration (G3 mechanism) on a fresh protected
// socket; it fails on the h2 carrier, which has no QUIC connection.
type NexusLabSession struct {
	cancel    context.CancelFunc
	done      chan struct{}
	mu        sync.Mutex
	err       error
	carrier   string
	conn      *connectip.LabConnection
	packet    *net.UDPConn // winning QUIC socket (nil on h2); closed at Stop
	protector SocketProtector
	gateway   string
	tlsCfg    *tls.Config
}

// protectedUDPSocket opens a UDP socket the Android VPN will protect
// (traffic on it bypasses the TUN, so the tunnel does not try to carry
// itself). The caller owns the socket.
func protectedUDPSocket(protector SocketProtector, network string) (*net.UDPConn, error) {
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
	packet, err := listener.ListenPacket(context.Background(), network, ":0")
	if err != nil {
		return nil, err
	}
	udp, ok := packet.(*net.UDPConn)
	if !ok {
		_ = packet.Close()
		return nil, errors.New("NEXUS socket is not UDP")
	}
	return udp, nil
}

// StartNexusLab opens the isolated NEXUS carrier and attaches the supplied TUN.
// The caller still owns the original descriptor and its OS routing policy.
func StartNexusLab(fd int32, gateway, addresses string, gatewayCA, deviceCertificate, deviceKey []byte, protector SocketProtector) (*NexusLabSession, error) {
	if fd < 0 || protector == nil {
		return nil, errors.New("NEXUS needs a native TUN and socket protection")
	}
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
	tlsCfg := &tls.Config{RootCAs: roots, Certificates: []tls.Certificate{cert}}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()

	// Protected UDP socket for the QUIC leg. The ladder's QUIC dialer
	// owns it: on dial failure it closes it (the ladder then tries TCP);
	// on success the session owns it until Stop.
	network := "udp6"
	if remote.IP.To4() != nil {
		network = "udp4"
	}
	packet, err := protectedUDPSocket(protector, network)
	if err != nil {
		_ = dev.Close()
		return nil, err
	}
	quicDial := func(dialCtx context.Context, authority string, config *tls.Config) (*connectip.Client, error) {
		client, err := connectip.DialOnSocket(dialCtx, authority, config, packet, remote)
		if err != nil {
			_ = packet.Close()
			return nil, err
		}
		return client, nil
	}
	// Protected TCP+TLS dialer for the HTTP/2 fallback leg: the socket is
	// protect()ed before the handshake, so fallback traffic does not
	// route into the TUN it is trying to carry.
	tcpDial := func(dialCtx context.Context, authority string, config *tls.Config) (*connectip.HTTP2Client, error) {
		return connectip.DialHTTP2WithDialer(dialCtx, authority, config,
			func(tlsCtx context.Context, dialNetwork, addr string, cfg *tls.Config) (net.Conn, error) {
				dialer := net.Dialer{Control: func(_, _ string, control syscall.RawConn) error {
					safe := false
					if err := control.Control(func(sock uintptr) { safe = protector.Protect(int32(sock)) }); err != nil {
						return err
					}
					if !safe {
						return errors.New("Android refused to protect the NEXUS fallback socket")
					}
					return nil
				}}
				raw, err := dialer.DialContext(tlsCtx, dialNetwork, addr)
				if err != nil {
					return nil, err
				}
				tlsConn := tls.Client(raw, cfg)
				if err := tlsConn.HandshakeContext(tlsCtx); err != nil {
					_ = raw.Close()
					return nil, err
				}
				return tlsConn, nil
			})
	}
	labConn, err := connectip.DialLabLadderWithDialers(ctx, gateway, tlsCfg, 250*time.Millisecond, quicDial, tcpDial)
	if err != nil {
		_ = packet.Close() // safe if quicDial already closed it
		_ = dev.Close()
		return nil, err
	}
	sessionCtx, stop := context.WithCancel(context.Background())
	session := &NexusLabSession{
		cancel:    stop,
		done:      make(chan struct{}),
		carrier:   labConn.Carrier,
		conn:      labConn,
		protector: protector,
		gateway:   gateway,
		tlsCfg:    tlsCfg,
	}
	if labConn.Carrier == "h3" {
		session.packet = packet
	} else {
		// QUIC lost the race: quicDial already closed the socket.
		session.packet = nil
	}
	go func() {
		defer close(session.done)
		defer func() {
			_ = labConn.Close()
			session.mu.Lock()
			pkt := session.packet
			session.packet = nil
			session.mu.Unlock()
			if pkt != nil {
				_ = pkt.Close()
			}
			_ = dev.Close()
		}()
		err := connectip.Bridge(sessionCtx, labConn.Tunnel, dev, prefixes, false)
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

// Carrier reports the winning ladder carrier: "h3" (QUIC) or "h2" (HTTP/2
// fallback). Empty before a session exists.
func (s *NexusLabSession) Carrier() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.carrier
}

// TunnelCounts reports tunnelled packets as JSON:
// {"carrier":"h3","sent":N,"received":N}. The counters freeze when the
// session stops, so the G2 gate watches them for 10 s after Disconnect.
func (s *NexusLabSession) TunnelCounts() string {
	s.mu.Lock()
	conn := s.conn
	carrier := s.carrier
	s.mu.Unlock()
	if conn == nil || conn.Tunnel == nil {
		return fmt.Sprintf(`{"carrier":%q,"sent":0,"received":0,"error":"no session"}`, carrier)
	}
	sent, received := conn.Tunnel.Counts()
	return fmt.Sprintf(`{"carrier":%q,"sent":%d,"received":%d}`, carrier, sent, received)
}

// Migrate performs one-path-at-a-time QUIC migration (G3 mechanism): a
// fresh protected UDP socket is probed on the existing connection, then
// the CONNECT-IP stream switches to it. Returns JSON:
// {"ok":true,"carrier":"h3"} or {"ok":false,"error":"..."}.
// The old socket is left open until Stop: closing it here could race the
// abandoned path's transport teardown. One migration per session in the
// lab runs, so at most one extra socket is held.
func (s *NexusLabSession) Migrate() string {
	s.mu.Lock()
	conn := s.conn
	protector := s.protector
	s.mu.Unlock()
	if conn == nil {
		return `{"ok":false,"error":"no session"}`
	}
	if conn.Carrier != "h3" {
		return `{"ok":false,"error":"migration needs the h3 carrier (this session is h2)"}`
	}
	network := "udp6"
	if s.gateway != "" {
		if remote, err := net.ResolveUDPAddr("udp", s.gateway); err == nil && remote.IP.To4() != nil {
			network = "udp4"
		}
	}
	sock, err := protectedUDPSocket(protector, network)
	if err != nil {
		return fmt.Sprintf(`{"ok":false,"error":"candidate socket: %s"}`, err.Error())
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	candidate, err := conn.PreparePath(ctx, sock)
	if err != nil {
		_ = sock.Close()
		return fmt.Sprintf(`{"ok":false,"error":"prepare path: %s"}`, err.Error())
	}
	if err := candidate.Switch(); err != nil {
		_ = candidate.Close()
		_ = sock.Close()
		return fmt.Sprintf(`{"ok":false,"error":"switch path: %s"}`, err.Error())
	}
	// The new socket now carries the connection. The old socket stays
	// open until Stop (see the doc comment above).
	s.mu.Lock()
	s.packet = sock
	s.mu.Unlock()
	return `{"ok":true,"carrier":"h3"}`
}
