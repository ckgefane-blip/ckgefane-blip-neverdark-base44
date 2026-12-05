//go:build nexus_http2_lab && http2legacy

package connectip

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sync"

	"github.com/apernet/quic-go/quicvarint"
	"golang.org/x/net/http2"
)

const maxCapsulePayload = 65583

type capsuleStream struct {
	reader  *bufio.Reader
	receive io.ReadCloser
	write   io.Writer
	flush   func() error
	mu      sync.Mutex
}

func (s *capsuleStream) SendDatagram(p []byte) error {
	if len(p) > maxCapsulePayload {
		return ErrPacket
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	data := quicvarint.Append(nil, 0)
	data = quicvarint.Append(data, uint64(len(p)))
	data = append(data, p...)
	if _, err := s.write.Write(data); err != nil {
		return err
	}
	if s.flush != nil {
		return s.flush()
	}
	return nil
}

func (s *capsuleStream) ReceiveDatagram(ctx context.Context) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = s.receive.Close() })
	defer stop()
	for {
		kind, err := quicvarint.Read(s.reader)
		if err != nil {
			return nil, err
		}
		size, err := quicvarint.Read(s.reader)
		if err != nil {
			return nil, err
		}
		if size > maxCapsulePayload {
			return nil, errors.New("CONNECT-IP capsule exceeds limit")
		}
		if kind != 0 {
			if _, err = io.CopyN(io.Discard, s.reader, int64(size)); err != nil {
				return nil, err
			}
			continue
		}
		p := make([]byte, int(size))
		if _, err = io.ReadFull(s.reader, p); err != nil {
			return nil, err
		}
		return p, nil
	}
}

// HTTP2TLSConfig enforces the same security profile as HTTP/3 with h2 ALPN.
func HTTP2TLSConfig(base *tls.Config) *tls.Config {
	config := TLSConfig(base)
	config.NextProtos = []string{"h2"}
	return config
}

type HTTP2Client struct {
	*Tunnel
	input     *io.PipeWriter
	output    io.ReadCloser
	transport *http2.Transport
}

func (c *HTTP2Client) Close() error {
	_ = c.input.Close()
	err := c.output.Close()
	c.transport.CloseIdleConnections()
	return err
}

func DialHTTP2(ctx context.Context, authority string, base *tls.Config) (*HTTP2Client, error) {
	return DialHTTP2WithDialer(ctx, authority, base, nil)
}

// DialTLSFunc dials and TLS-handshakes a TCP connection. Android supplies
// one that protect()s the socket first (VpnService.protect), so fallback
// traffic does not route into the TUN it is trying to carry.
type DialTLSFunc func(ctx context.Context, network, addr string, config *tls.Config) (net.Conn, error)

// DialHTTP2WithDialer is DialHTTP2 with a caller-supplied TLS dialer.
// A nil dialer uses the http2.Transport default (unprotected socket).
func DialHTTP2WithDialer(ctx context.Context, authority string, base *tls.Config, dialTLS DialTLSFunc) (*HTTP2Client, error) {
	if base == nil || base.InsecureSkipVerify || len(base.Certificates) == 0 {
		return nil, errors.New("CONNECT-IP requires verified TLS and a device certificate")
	}
	config := HTTP2TLSConfig(base)
	transport := &http2.Transport{TLSClientConfig: config}
	if dialTLS != nil {
		transport.DialTLSContext = dialTLS
	}
	body, send := io.Pipe()
	u := &url.URL{Scheme: "https", Host: authority, Path: tunnelPath, RawPath: tunnelPath}
	req, err := http.NewRequestWithContext(ctx, http.MethodConnect, u.String(), body)
	if err != nil {
		_ = body.Close()
		_ = send.Close()
		return nil, err
	}
	req.Header.Set(":protocol", protocol)
	req.Header.Set(capsuleHeader, "?1")
	resp, err := transport.RoundTrip(req)
	if err != nil {
		_ = send.Close()
		transport.CloseIdleConnections()
		return nil, err
	}
	if resp.ProtoMajor != 2 || resp.StatusCode != http.StatusOK || resp.Header.Get(capsuleHeader) != "?1" ||
		resp.TLS == nil || resp.TLS.Version != tls.VersionTLS13 || resp.TLS.CurveID != tls.X25519MLKEM768 {
		_ = send.Close()
		_ = resp.Body.Close()
		transport.CloseIdleConnections()
		return nil, fmt.Errorf("HTTP/2 CONNECT-IP rejected: HTTP %d", resp.StatusCode)
	}
	stream := &capsuleStream{reader: bufio.NewReader(resp.Body), receive: resp.Body, write: send}
	return &HTTP2Client{Tunnel: &Tunnel{stream: stream}, input: send, output: resp.Body, transport: transport}, nil
}

// HTTP2Handler requires the server's Extended CONNECT support to be enabled.
// The gateway must set ClientAuth to VerifyClientCertIfGiven or stricter.
func HTTP2Handler(authorize func(*http.Request) bool, serve func(context.Context, *Tunnel)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ProtoMajor != 2 || r.Method != http.MethodConnect || r.Header.Get(":protocol") != protocol ||
			r.URL.Path != tunnelPath || r.Header.Get(capsuleHeader) != "?1" {
			http.Error(w, "HTTP/2 CONNECT-IP required", http.StatusBadRequest)
			return
		}
		if r.TLS == nil || r.TLS.Version != tls.VersionTLS13 || r.TLS.CurveID != tls.X25519MLKEM768 || len(r.TLS.VerifiedChains) == 0 ||
			authorize == nil || !authorize(r) || serve == nil {
			http.Error(w, "device authorization required", http.StatusForbidden)
			return
		}
		ctx, cancel := context.WithDeadline(r.Context(), r.TLS.PeerCertificates[0].NotAfter)
		defer cancel()
		controller := http.NewResponseController(w)
		w.Header().Set(capsuleHeader, "?1")
		w.WriteHeader(http.StatusOK)
		if err := controller.Flush(); err != nil {
			return
		}
		stream := &capsuleStream{reader: bufio.NewReader(r.Body), receive: r.Body, write: w, flush: controller.Flush}
		serve(ctx, &Tunnel{stream: stream})
	})
}
