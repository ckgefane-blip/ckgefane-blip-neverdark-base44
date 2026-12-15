// Package connectip implements the single-path NEXUS HTTP/3 carrier.
package connectip

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"time"

	quic "github.com/apernet/quic-go"
	"github.com/apernet/quic-go/http3"
	"github.com/apernet/quic-go/quicvarint"
)

const (
	tunnelPath    = "/.well-known/masque/ip/*/*/"
	protocol      = "connect-ip"
	capsuleHeader = "Capsule-Protocol"
)

var ErrPacket = errors.New("invalid CONNECT-IP packet")

type datagrams interface {
	SendDatagram([]byte) error
	ReceiveDatagram(context.Context) ([]byte, error)
}

type Tunnel struct {
	stream datagrams
}

func (t *Tunnel) SendPacket(packet []byte) error {
	if !validIPPacket(packet) {
		return ErrPacket
	}
	payload := make([]byte, 1+len(packet)) // Context ID 0 as one QUIC variable-length byte.
	copy(payload[1:], packet)
	return t.stream.SendDatagram(payload)
}

func (t *Tunnel) ReceivePacket(ctx context.Context) ([]byte, error) {
	payload, err := t.stream.ReceiveDatagram(ctx)
	if err != nil {
		return nil, err
	}
	id, size, err := quicvarint.Parse(payload)
	if err != nil || id != 0 || !validIPPacket(payload[size:]) {
		return nil, ErrPacket
	}
	return payload[size:], nil
}

func ValidIPPacket(p []byte) bool {
	return validIPPacket(p)
}

func validIPPacket(p []byte) bool {
	if len(p) == 0 {
		return false
	}
	switch p[0] >> 4 {
	case 4:
		header := int(p[0]&15) * 4
		return len(p) >= 20 && header >= 20 && header <= len(p) && int(binary.BigEndian.Uint16(p[2:4])) == len(p)
	case 6:
		return len(p) >= 40 && 40+int(binary.BigEndian.Uint16(p[4:6])) == len(p)
	default:
		return false
	}
}

// Client owns a single HTTP/3 connection and its CONNECT-IP tunnel.
type Client struct {
	*Tunnel
	conn      *quic.Conn
	transport *quic.Transport
}

func (c *Client) Close() error {
	err := c.conn.CloseWithError(0, "")
	if c.transport != nil {
		return errors.Join(err, c.transport.Close())
	}
	return err
}

// TLSConfig pins the protocol profile to TLS 1.3 with hybrid key exchange.
func TLSConfig(base *tls.Config) *tls.Config {
	c := base.Clone()
	c.MinVersion = tls.VersionTLS13
	c.MaxVersion = tls.VersionTLS13
	c.CurvePreferences = []tls.CurveID{tls.X25519MLKEM768}
	c.NextProtos = []string{http3.NextProtoH3}
	return c
}

func Dial(ctx context.Context, authority string, base *tls.Config) (*Client, error) {
	return dial(ctx, authority, base, func(ctx context.Context, cfg *tls.Config, options *quic.Config) (*quic.Conn, error) {
		return quic.DialAddr(ctx, authority, cfg, options)
	})
}

// DialOnSocket uses a caller-owned UDP socket so native platforms can protect
// or bind the socket before QUIC sends anything. The caller closes it.
func DialOnSocket(ctx context.Context, authority string, base *tls.Config, socket *net.UDPConn, remote *net.UDPAddr) (*Client, error) {
	if socket == nil || remote == nil {
		return nil, errors.New("CONNECT-IP requires a UDP socket and remote address")
	}
	tr := &quic.Transport{Conn: socket, ConnectionIDLength: 8}
	client, err := dial(ctx, authority, base, func(ctx context.Context, cfg *tls.Config, options *quic.Config) (*quic.Conn, error) {
		return tr.Dial(ctx, remote, cfg, options)
	})
	if err != nil {
		_ = tr.Close()
		return nil, err
	}
	client.transport = tr
	return client, nil
}

func dial(ctx context.Context, authority string, base *tls.Config, connect func(context.Context, *tls.Config, *quic.Config) (*quic.Conn, error)) (*Client, error) {
	if base == nil || base.InsecureSkipVerify || len(base.Certificates) == 0 {
		return nil, errors.New("CONNECT-IP requires verified TLS and a device certificate")
	}
	u := &url.URL{Scheme: "https", Host: authority, Path: tunnelPath, RawPath: tunnelPath}
	req, err := http.NewRequestWithContext(ctx, http.MethodConnect, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Proto = protocol
	req.Header.Set(capsuleHeader, "?1")
	config := TLSConfig(base)
	if config.ServerName == "" {
		config.ServerName = req.URL.Hostname()
	}
	conn, err := connect(ctx, config, &quic.Config{
		EnableDatagrams: true,
		MaxIdleTimeout:  8 * time.Second,
		KeepAlivePeriod: 3 * time.Second,
	})
	if err != nil {
		return nil, err
	}
	client, err := openTunnel(ctx, conn, req)
	if err != nil {
		_ = conn.CloseWithError(0, "")
		return nil, err
	}
	return client, nil
}

func openTunnel(ctx context.Context, conn *quic.Conn, req *http.Request) (*Client, error) {
	transport := &http3.Transport{EnableDatagrams: true}
	h3 := transport.NewClientConn(conn)
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-h3.Context().Done():
		return nil, context.Cause(h3.Context())
	case <-h3.ReceivedSettings():
	}
	settings := h3.Settings()
	if !settings.EnableExtendedConnect || !settings.EnableDatagrams {
		return nil, errors.New("gateway did not negotiate CONNECT-IP datagrams")
	}
	stream, err := h3.OpenRequestStream(ctx)
	if err != nil {
		return nil, err
	}
	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(10 * time.Second)
	}
	if err := stream.SetDeadline(deadline); err != nil {
		return nil, err
	}
	if err := stream.SendRequestHeader(req); err != nil {
		return nil, err
	}
	response, err := stream.ReadResponse()
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK || response.Header.Get(capsuleHeader) != "?1" {
		return nil, fmt.Errorf("CONNECT-IP rejected: HTTP %d", response.StatusCode)
	}
	if err := stream.SetDeadline(time.Time{}); err != nil {
		return nil, err
	}
	return &Client{Tunnel: &Tunnel{stream: stream}, conn: conn}, nil
}

// Handler admits only authenticated devices explicitly accepted by authorize.
// serve owns the packet path for the lifetime of the request.
func Handler(authorize func(*http.Request) bool, serve func(context.Context, *Tunnel)) http.Handler {
	return HandlerWithContext(func(r *http.Request) (context.Context, bool) {
		if authorize == nil || !authorize(r) {
			return nil, false
		}
		return r.Context(), true
	}, serve)
}

// HandlerWithContext is like Handler but allows authorize to attach session
// metadata to the context passed to serve.
func HandlerWithContext(authorize func(*http.Request) (context.Context, bool), serve func(context.Context, *Tunnel)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect || r.Proto != protocol || r.URL.Path != tunnelPath || r.Header.Get(capsuleHeader) != "?1" {
			http.Error(w, "CONNECT-IP required", http.StatusBadRequest)
			return
		}
		if r.TLS == nil || r.TLS.Version != tls.VersionTLS13 || r.TLS.CurveID != tls.X25519MLKEM768 || len(r.TLS.VerifiedChains) == 0 ||
			authorize == nil {
			http.Error(w, "device authorization required", http.StatusForbidden)
			return
		}
		ctx, ok := authorize(r)
		if !ok {
			http.Error(w, "device authorization required", http.StatusForbidden)
			return
		}
		if ctx == nil {
			ctx = r.Context()
		}
		streamer, ok := w.(http3.HTTPStreamer)
		if !ok || serve == nil {
			http.Error(w, "HTTP/3 datagrams required", http.StatusNotImplemented)
			return
		}
		w.Header().Set(capsuleHeader, "?1")
		w.WriteHeader(http.StatusOK)
		stream := streamer.HTTPStream()
		defer stream.Close()
		serve(ctx, &Tunnel{stream: stream})
	})
}
