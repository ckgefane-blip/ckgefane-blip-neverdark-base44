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

const (
	maxCapsulePayload = 65583
	nexusProtoHeader  = "X-Nexus-Protocol"
)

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
	cancel    context.CancelFunc
	input     *io.PipeWriter
	output    io.ReadCloser
	transport *http2.Transport
}

func (c *HTTP2Client) Close() error {
	if c.cancel != nil {
		c.cancel()
	}
	_ = c.input.Close()
	err := c.output.Close()
	c.transport.CloseIdleConnections()
	return err
}

// DialHTTP2 opens a CONNECT-IP capsule stream over HTTP/2 (TLS 1.3 + X25519MLKEM768 + mTLS).
// ctx bounds the dial/handshake only; once established, the stream remains open until Close().
func DialHTTP2(ctx context.Context, authority string, base *tls.Config) (*HTTP2Client, error) {
	return DialHTTP2WithDialer(ctx, authority, base, nil)
}

// DialHTTP2WithDialer is like DialHTTP2 but uses dialer (for Android SocketProtector).
func DialHTTP2WithDialer(ctx context.Context, authority string, base *tls.Config, dialer *net.Dialer) (*HTTP2Client, error) {
	if base == nil || base.InsecureSkipVerify || len(base.Certificates) == 0 {
		return nil, errors.New("CONNECT-IP requires verified TLS and a device certificate")
	}
	config := HTTP2TLSConfig(base)
	transport := &http2.Transport{TLSClientConfig: config}
	if dialer != nil {
		transport.DialTLSContext = func(dctx context.Context, network, addr string, cfg *tls.Config) (net.Conn, error) {
			raw, err := dialer.DialContext(dctx, network, addr)
			if err != nil {
				return nil, err
			}
			tc := tls.Client(raw, cfg)
			if err := tc.HandshakeContext(dctx); err != nil {
				_ = raw.Close()
				return nil, err
			}
			return tc, nil
		}
	}
	body, send := io.Pipe()
	u := &url.URL{Scheme: "https", Host: authority, Path: tunnelPath, RawPath: tunnelPath}
	streamCtx, streamCancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(streamCtx, http.MethodPost, u.String(), body)
	if err != nil {
		streamCancel()
		_ = body.Close()
		_ = send.Close()
		return nil, err
	}
	req.Header.Set(nexusProtoHeader, protocol)
	req.Header.Set(capsuleHeader, "?1")

	stopDialWatch := context.AfterFunc(ctx, streamCancel)
	resp, err := transport.RoundTrip(req)
	dialAborted := !stopDialWatch()
	if err != nil {
		streamCancel()
		_ = send.Close()
		transport.CloseIdleConnections()
		return nil, err
	}
	if dialAborted || ctx.Err() != nil {
		streamCancel()
		_ = send.Close()
		_ = resp.Body.Close()
		transport.CloseIdleConnections()
		return nil, ctx.Err()
	}
	if resp.ProtoMajor != 2 || resp.StatusCode != http.StatusOK || resp.Header.Get(capsuleHeader) != "?1" ||
		resp.TLS == nil || resp.TLS.Version != tls.VersionTLS13 || resp.TLS.CurveID != tls.X25519MLKEM768 {
		streamCancel()
		_ = send.Close()
		_ = resp.Body.Close()
		transport.CloseIdleConnections()
		return nil, fmt.Errorf("HTTP/2 CONNECT-IP rejected: HTTP %d", resp.StatusCode)
	}
	stream := &capsuleStream{reader: bufio.NewReader(resp.Body), receive: resp.Body, write: send}
	return &HTTP2Client{Tunnel: &Tunnel{stream: stream}, cancel: streamCancel, input: send, output: resp.Body, transport: transport}, nil
}

// HTTP2Handler admits authenticated devices over HTTP/2 capsule streams.
func HTTP2Handler(authorize func(*http.Request) bool, serve func(context.Context, *Tunnel)) http.Handler {
	return HTTP2HandlerWithContext(func(r *http.Request) (context.Context, bool) {
		if authorize == nil || !authorize(r) {
			return nil, false
		}
		return r.Context(), true
	}, serve)
}

// HTTP2HandlerWithContext is like HTTP2Handler but allows authorize to attach
// session metadata to the context passed to serve.
func HTTP2HandlerWithContext(authorize func(*http.Request) (context.Context, bool), serve func(context.Context, *Tunnel)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ProtoMajor != 2 || r.Method != http.MethodPost || r.Header.Get(nexusProtoHeader) != protocol ||
			r.URL.Path != tunnelPath || r.Header.Get(capsuleHeader) != "?1" {
			http.Error(w, "HTTP/2 CONNECT-IP required", http.StatusBadRequest)
			return
		}
		if r.TLS == nil || r.TLS.Version != tls.VersionTLS13 || r.TLS.CurveID != tls.X25519MLKEM768 || len(r.TLS.VerifiedChains) == 0 ||
			authorize == nil || serve == nil {
			http.Error(w, "device authorization required", http.StatusForbidden)
			return
		}
		authCtx, ok := authorize(r)
		if !ok {
			http.Error(w, "device authorization required", http.StatusForbidden)
			return
		}
		if authCtx == nil {
			authCtx = r.Context()
		}
		ctx, cancel := context.WithDeadline(authCtx, r.TLS.PeerCertificates[0].NotAfter)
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
