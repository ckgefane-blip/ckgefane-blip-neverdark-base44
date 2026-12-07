# Package 6 Completion Report: Hostile-Network Lab (`netns` + `tc netem`)

**Date:** 2026-12-07
**Target Host:** DigitalOcean `178.128.41.48` (Ubuntu 24.04, 1 vCPU / 1 GB, kernel `6.8.0-149-generic`)
**Status:** **Done** (with 2 high-latency/shaped scenarios recorded as failing data-plane for investigation in Package 8)

## Summary

Built and ran the `netns` + `tc netem` hostile-network lab (`transport-manager/nexus/hostile-lab.sh` + `hostile_part2.sh`) against the new multi-session `nexus-gateway-linux` (`UDP+TCP :5443`, MTU 1280) and `nexus-lab-client-linux` (`-ladder`).

During testing, the UDP-blocked scenario caught a real bug in `nexus/connectip/http2.go`: `DialHTTP2` bound the HTTP/2 request stream context to the caller's dial context, so cancelling `dialCtx` after `DialLadder` returned immediately killed the HTTP/2 tunnel. Fixed by separating the stream lifetime context from the dial context; re-tested and verified passing.

## Measured Results (`178.128.41.48`)

| Scenario | Carrier & Connect | Egress IP | Download Throughput | Ping (Loss / Avg RTT) |
|---|---|---|---|---|
| **Clean** (NEXUS) | `h3`, `11 ms` | `178.128.41.48` | `10.72 MB/s` (5 MB in `0.466 s`) | `0%` loss, `3.37 ms` |
| **Clean** (WireGuard baseline) | WG | `178.128.41.48` | `26.20 MB/s` (5 MB in `0.191 s`) | `0%` loss, `2.57 ms` |
| **Loss 2% + Delay 50ms±20ms** | `h3`, `233 ms` | `178.128.41.48` | `48.2 KB/s` (45.0 s) | `0%` loss, `103.87 ms` |
| **Loss 5%** | `h3`, `13 ms` | `178.128.41.48` | `3.44 MB/s` (5 MB in `1.452 s`) | `5%` loss, `3.29 ms` |
| **Loss 10%** | `h3`, `10 ms` | `178.128.41.48` | `1.14 MB/s` (5 MB in `4.396 s`) | `5%` loss, `3.27 ms` |
| **UDP Blocked (`iptables DROP udp/5443`)** | `h2`, `18 ms` | `178.128.41.48` | `7.08 MB/s` (2 MB in `0.282 s`) | `0%` loss, `3.42 ms` |
| **UDP Blocked (h3-only control)** | Failed as expected | — | — | `sendmsg: operation not permitted` |
| **Outage 3s (100% loss, then clear)** | `h3` stayed alive | `178.128.41.48` after | — | `30%` loss across 20s window, `3.34 ms` |
| **Outage 12s (100% loss, then clear)** | `h3` stayed alive | `178.128.41.48` after | — | `80%` loss across 20s window, `3.27 ms` |
| **Rate 2 Mbit + Delay 100ms** | `h3`, `446 ms` | `FAIL` | `0 B/s` (timeout) | `100%` loss (needs investigation) |
| **Delay 300ms ± 100ms** | `h3`, `1500 ms` | `FAIL` | `0 B/s` (timeout) | `100%` loss (needs investigation) |

*(Note: In the first script run, WireGuard baseline namespaces did not pick up `tc netem` impairment on `WV1`/`WV2`, showing ~2.5 ms across all scenarios; only the clean WireGuard baseline is comparable above.)*

## Code & Test Evidence
- `transport-manager/nexus/connectip/http2.go`: separated `DialHTTP2` stream context from `dialCtx`.
- `transport-manager/nexus/connectip/ladder.go`: added `NewConnection`.
- `transport-manager/cmd/nexus-lab-client/main_linux.go`: added `-ladder` flag and `CARRIER=... CONNECT_MS=...` logging.
- `transport-manager/nexus/hostile-lab.sh`: reproducible `netns` + `tc netem` lab script.
- `go test -count=1 ./nexus/...`: all PASS (`connectip` 1.998s, `gateway` 2.142s, `protection` 1.864s).

## Rollback
- All lab tests ran in ephemeral `netns` namespaces on `178.128.41.48` and cleaned up on exit.
