# Package 1 Completion Report: Lab Deployment and End-to-End Proof

**Date:** 2026-12-07
**Target Host:** DigitalOcean `ubuntu-s-1vcpu-1gb-lon1` (`178.128.41.48`, Ubuntu 24.04 LTS x64, 1 vCPU / 1 GB)
**Status:** **Done**

## Summary

Built Linux `amd64` binaries (`nexus-lab-gateway-linux`, `nexus-lab-client-linux`), deployed to `/opt/nexus-lab/` on `178.128.41.48`, verified `lab-network.sh` isolated namespace connectivity, configured IPv4 forwarding, NAT (`MASQUERADE`), and a default-deny `ufw` firewall with explicit tunnel forwarding rules, and ran live end-to-end traffic, DNS, IPv6 leak, and WireGuard baseline benchmarks.

## Measured Results (Live Droplet `178.128.41.48`)

### 1. Isolated Namespace (`lab-network.sh`)
- IPv4 (`198.51.100.1`): 3/3 packets, 0% loss, RTT min/avg/max = `0.917 / 0.987 / 1.027 ms`
- IPv6 (`2001:db8::1`, 56 B): 3/3 packets, 0% loss, RTT min/avg/max = `0.664 / 0.840 / 0.982 ms`
- IPv6 (`2001:db8::1`, 1232 B): 3/3 packets, 0% loss, RTT min/avg/max = `0.895 / 1.009 / 1.150 ms`

### 2. Live E2E Tunnel (`178.128.41.48:4433`, `nexus-lab-client-linux` -> `nexus-lab-gateway` systemd service)
- **DNS Resolution (`api.otsi.cc` via `1.1.1.1` inside tunnel):** `66.29.148.78` (OK)
- **Egress IP (`https://api.otsi.cc/v1/egress`):** `{"ip":"178.128.41.48","ok":true}`
- **IPv6 Leak Check (`curl -6 https://api64.ipify.org`):** `BLOCKED_OK` (no IPv6 leak)
- **Throughput (1 MB `speed.cloudflare.com`):** `2,961,392 B/s` (`~23.7 Mbps`), `0.338 s`
- **Throughput (10 MB `speed.cloudflare.com`):** `12,435,026 B/s` (`~99.5 Mbps`), `0.804 s`
- **ICMP Ping (`1.1.1.1`, 4 pkts):** 0% loss, RTT min/avg/max/mdev = `3.126 / 3.551 / 4.484 / 0.552 ms`

### 3. WireGuard Baseline Comparison (Same Droplet, `178.128.41.48:51820`, MTU 1280)
- **Egress IP (`https://api.otsi.cc/v1/egress`):** `{"ip":"178.128.41.48","ok":true}`
- **Throughput (1 MB):** `9,014,043 B/s` (`~72.1 Mbps`), `0.111 s`
- **Throughput (10 MB):** `27,696,841 B/s` (`~221.6 Mbps`), `0.361 s`
- **ICMP Ping (`1.1.1.1`, 4 pkts):** 0% loss, RTT min/avg/max/mdev = `2.506 / 2.590 / 2.641 / 0.051 ms`

### 4. Firewall & Host State
- Killed stale CPU-pegging `upload_server.py` (was at 100% CPU).
- `ufw` enabled with `DEFAULT_INPUT_POLICY="DROP"` and `DEFAULT_FORWARD_POLICY="DROP"`, allowing only `22/tcp`, `443/tcp`, `443/udp`, `4433/tcp`, `4433/udp`, `51820/udp`, and explicit `ufw route allow` between `nexus-lab` and `eth0`.

## Measured vs. Not Yet Measured
- **Measured:** Single-session QUIC/HTTP/3 CONNECT-IP E2E traffic, DNS path, IPv6 leak block, 1 MB & 10 MB throughput vs. WireGuard on `178.128.41.48`.
- **Not Yet Measured (deferred to later packages):** Multi-session concurrency (Package 2), HTTP/2 TCP fallback (Package 3), mobile/hostile-network packet-loss resilience (Package 6), real Android phone field tests (HUMAN-GATED).

## Rollback
- Disable UFW / stop `nexus-lab-gateway.service` on `178.128.41.48`. Production Xray-core + `tun2socks` path in `app/` and `transport-manager/` was not modified.
