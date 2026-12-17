# Package 2 Completion Report: Multi-Session Gateway

**Date:** 2026-12-07
**Status:** **Done**

## Summary

Implemented the multi-session NEVERDARK NEXUS CONNECT-IP gateway (`nexus/gateway` + `cmd/nexus-gateway`), replacing the single hardcoded lab device model with per-certificate device identity, dynamic `/32` pool allocation, `O(1)` session routing, anti-spoofing, bounded downlink queues, privacy-safe byte accounting, revocation enforcement within `<60s`, expired-cert fail-closed enforcement, and graceful `DRAIN`.

## Files Added / Updated
- `transport-manager/nexus/connectip/carrier.go` — exported `ValidIPPacket` and added `HandlerWithContext` for session-scoped request authorization.
- `transport-manager/nexus/connectip/bridge.go` — exported `PacketAddrs` for IPv4/IPv6 header validation and address extraction.
- `transport-manager/nexus/gateway/pool.go` — `IPPool` managing IPv4 CIDR allocations with sticky per-device reuse and `.1` gateway reservation.
- `transport-manager/nexus/gateway/revocation.go` — `RevocationList`, `PollHTTP` (default 15s poll interval, `<60s` revocation propagation), and strict expiry checks regardless of control-plane reachability.
- `transport-manager/nexus/gateway/router.go` — `Router` with session table (`byIP`, `byDevice`, `byID`), bounded per-session `sendQ` (default 256 packets) with non-blocking backpressure drop counter, anti-spoof source-IP check, malformed packet drop counter, per-session byte/packet accounting without destination logging, and `Drain`.
- `transport-manager/nexus/gateway/router_test.go` — automated tests for multi-session routing, anti-spoofing, bounded-queue backpressure, revocation, expired-cert rejection, and drain.
- `transport-manager/cmd/nexus-gateway/main_linux.go` — Linux daemon binary (`nexus-gateway-linux` cross-compiled cleanly).

## Test Evidence
- `go test -count=1 ./nexus/...`:
  - `nexus/connectip`: **PASS** (`TestBridgeEnforcesAssignedGatewayAddresses`, `TestHTTP3ConnectIPCarriesIPv4AndIPv6`, `TestPackage0SpecVectors`)
  - `nexus/gateway`: **PASS** (`TestMultiSessionRoutingAndAntiSpoof`, `TestBoundedQueueBackpressure`, `TestRevocationExpiredCertAndDrain`)
  - `nexus/protection`: **PASS** (`TestProtectionRequiresFreshEvidenceForCurrentGeneration`, `TestProtectionIgnoresOutOfOrderAndFutureObservations`)
- `GOOS=linux GOARCH=amd64 go build ./cmd/nexus-gateway`: **PASS** (0 errors).

## Rollback
- Keep `cmd/nexus-lab-gateway` untouched and production Xray-core + `tun2socks` unchanged. Stop `nexus-gateway` if deployed.
