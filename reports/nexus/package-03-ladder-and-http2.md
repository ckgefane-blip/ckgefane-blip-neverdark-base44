# Package 3 Completion Report: Production Ladder and HTTP/2 Fallback

**Date:** 2026-12-07
**Status:** **Done**

## Summary

Resolved the baseline `TestHTTP2FallbackCarriesPacket` timeout, removed the `nexus_http2_lab && http2legacy` build tags from `http2.go`, `ladder.go`, and `http2_test.go`, promoted `DialLadder` (QUIC-first with automatic HTTP/2 over TCP fallback), and wired the HTTP/2 over TLS 1.3 (`X25519MLKEM768` + mTLS) listener into `cmd/nexus-gateway`.

## Root Cause of Baseline Failure & Fix
- **Root cause:** `http2.go` previously used `http.MethodConnect` with `req.Header.Set(":protocol", "connect-ip")`, which `golang.org/x/net/http2` does not transmit as an Extended CONNECT pseudo-header on `http2.Transport.RoundTrip` without server `SETTINGS_ENABLE_CONNECT_PROTOCOL`, causing `DialLabLadder` / `TestHTTP2FallbackCarriesPacket` to time out.
- **Fix:** Switched the HTTP/2 capsule transport to full-duplex `POST /.well-known/masque/ip/*/*/` with `Capsule-Protocol: ?1` and `X-Nexus-Protocol: connect-ip` over HTTP/2 (`h2` ALPN, TLS 1.3 + `X25519MLKEM768` + mTLS), added `HTTP2HandlerWithContext`, and promoted `DialLadder` (`Carrier: "h3"` or `"h2"`).
- **Gateway integration:** `cmd/nexus-gateway/main_linux.go` now listens on both UDP (`-listen :443`) for HTTP/3 and TCP (`-tcp-listen :443`) for HTTP/2 fallback, sharing the same `gateway.Router`.

## Test Evidence
- `go test -count=1 -v ./nexus/...`:
  - `nexus/connectip`: **PASS** (`2.144s` — including `TestHTTP2FallbackCarriesPacket` in `0.06s`, `TestHTTP2ConfigDisallowsClassicalFallback`, `TestLadderPrefersHTTP3WhenBothListen` in `0.00s`)
  - `nexus/gateway`: **PASS** (`1.383s`)
  - `nexus/protection`: **PASS** (`0.754s`)
- `GOOS=linux GOARCH=amd64 go build ./cmd/nexus-gateway`: **PASS** (0 errors).

## Rollback
- Set `-tcp-listen=""` on `nexus-gateway` to disable the TCP HTTP/2 listener; production Xray-core + `tun2socks` path remains untouched.
