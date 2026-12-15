package transportmanager

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"syscall"
	"time"

	utls "github.com/refraction-networking/utls"
)

// Route probing.
//
// A bare TCP connect is not proof that a route works: on some networks a
// middlebox answers the TCP handshake itself (1–2 ms to a server 200 ms away),
// and others let the first ~16 KB through and then freeze the flow. The real
// probe therefore:
//  1. makes a protected TCP connection,
//  2. completes a TLS handshake with the route's own server name and a Chrome
//     fingerprint (the same look as the real tunnel),
//  3. sends a request padded past 16 KB and needs a response to come back.
//
// Reality servers hand an unauthenticated handshake to their cover site, so
// the response is a genuine round trip through the exit server. The latency
// returned is connect + TLS handshake, which reflects the real path.

const (
	probeDialTimeout  = 2500 * time.Millisecond
	probeTotalTimeout = 4 * time.Second
	// probePadBytes pushes the request past the 16 KB point where some DPI
	// systems freeze foreign TLS flows.
	probePadBytes = 18 * 1024
)

func protectedDialer(protector SocketProtector) *net.Dialer {
	return &net.Dialer{
		Timeout: probeDialTimeout,
		Control: func(network, address string, c syscall.RawConn) error {
			if protector == nil {
				return nil
			}
			var pErr error
			err := c.Control(func(fd uintptr) {
				if !protector.Protect(int32(fd)) {
					pErr = errors.New("protect() failed")
				}
			})
			if err != nil {
				return err
			}
			return pErr
		},
	}
}

// probeUsesTLS says whether the endpoint speaks TLS on its port (tls/reality).
func probeUsesTLS(ep *ParsedEndpoint) bool {
	s := strings.ToLower(ep.Security)
	return s == "tls" || s == "reality" || s == "xtls"
}

// defaultRouteProbe is the hunter's standard probe.
func defaultRouteProbe(ctx context.Context, ep *ParsedEndpoint, protector SocketProtector) (int64, error) {
	if !probeUsesTLS(ep) {
		return defaultTCPProbe(ctx, ep, protector)
	}
	return tlsRoundTripProbe(ctx, ep, protector, probePadBytes)
}

func tlsRoundTripProbe(ctx context.Context, ep *ParsedEndpoint, protector SocketProtector, padBytes int) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, probeTotalTimeout)
	defer cancel()

	addr := net.JoinHostPort(ep.Host, fmt.Sprintf("%d", ep.Port))
	sni := ep.SNI
	if sni == "" {
		sni = ep.Host
	}

	start := time.Now()
	raw, err := protectedDialer(protector).DialContext(ctx, "tcp", addr)
	if err != nil {
		return 0, err
	}
	defer raw.Close()
	if dl, ok := ctx.Deadline(); ok {
		_ = raw.SetDeadline(dl)
	}

	uconn := utls.UClient(raw, &utls.Config{
		ServerName:         sni,
		InsecureSkipVerify: true, // reachability only; nothing secret is sent
	}, utls.HelloCustom)
	spec, err := utls.UTLSIdToSpec(utls.HelloChrome_Auto)
	if err != nil {
		return 0, fmt.Errorf("probe hello: %w", err)
	}
	for _, ext := range spec.Extensions {
		if alpn, ok := ext.(*utls.ALPNExtension); ok {
			alpn.AlpnProtocols = []string{"http/1.1"} // plain request below
		}
	}
	if err := uconn.ApplyPreset(&spec); err != nil {
		return 0, fmt.Errorf("probe hello: %w", err)
	}
	if err := uconn.HandshakeContext(ctx); err != nil {
		return 0, fmt.Errorf("tls handshake: %w", err)
	}
	latency := time.Since(start).Milliseconds()

	if _, err := uconn.Write(buildProbeRequest(sni, padBytes)); err != nil {
		return 0, fmt.Errorf("probe send stalled: %w", err)
	}
	buf := make([]byte, 512)
	n, err := io.ReadAtLeast(uconn, buf, 12)
	if err != nil {
		return 0, fmt.Errorf("no reply after %d-byte request: %w", padBytes, err)
	}
	if !strings.HasPrefix(string(buf[:n]), "HTTP/") {
		return 0, errors.New("probe reply was not HTTP")
	}
	if latency < 1 {
		latency = 1
	}
	return latency, nil
}

// buildProbeRequest builds an HTTP/1.1 GET carrying padBytes of padding,
// spread over several headers so no single header is oversized.
func buildProbeRequest(host string, padBytes int) []byte {
	var b strings.Builder
	b.WriteString("GET / HTTP/1.1\r\nHost: ")
	b.WriteString(host)
	b.WriteString("\r\nUser-Agent: Mozilla/5.0 (Linux; Android 14) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/133.0 Mobile Safari/537.36\r\n")
	b.WriteString("Accept: */*\r\nConnection: close\r\n")
	const chunk = 3000
	for i := 0; padBytes > 0; i++ {
		n := chunk
		if padBytes < n {
			n = padBytes
		}
		fmt.Fprintf(&b, "X-Pad-%d: %s\r\n", i, strings.Repeat("a", n))
		padBytes -= n
	}
	b.WriteString("\r\n")
	return []byte(b.String())
}
