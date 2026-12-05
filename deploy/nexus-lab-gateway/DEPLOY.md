# NEXUS lab test gateway — DEPLOY.md

**TEST — NOT FOR PRODUCTION. LAB ONLY.**

Package: `nexus-gateway-deploy-v1.zip` (see Appendix for contents, sizes,
SHA-256). Built 2026-12-05. The gateway binary is the frozen `nexus-core`
0.1.0 lab gateway (noq 1.6.0), packaged as-is — the core was not changed.
This package is for the SEPARATE NEXUS lab app only. It does not touch
the production NEVERDARK app, its repo, or its release.

## §1 — What this deploys

A public test host running `nexus-gateway`, so the TECNO can reach it
directly on **both Wi-Fi and mobile data** for gates G1–G3. The gateway
serves:

| Service | Protocol | What it does |
|---|---|---|
| QUIC | UDP | Datagram echo + bidi-stream echo (framed wire/capsule), capsule answers (PATH_POLICY → SESSION_STATUS ok) |
| H2 fallback | TCP + TLS 1.3 | `GET /` → `nexus-fallback-ok`; `POST /tunnel` → framed echo |
| Plain HTTP | TCP | `GET /check` → exactly 65,536 bytes; `GET /counters` → JSON; `GET /health` → `{"status":"ok"}` |

No auth, no credentials, no internet egress from the gateway itself.
Lab only, on a host that is destroyed when the gates are done.

## §2 — Deploy (one command)

On the host, from the extracted bundle directory:

```sh
./deploy.sh
```

That is the whole deploy. It does, in order:

1. Verifies the binary checksum (`nexus-gateway.sha256`).
2. Generates LAB-ONLY test certs (`gen-test-certs.sh`) into
   `./certs-test-only/` — TEST-marked, 7-day, never shipped in the bundle.
3. Starts `nexus-gateway` bound to `0.0.0.0` (nohup, log
   `./nexus-gateway.log`). The binary binds **ephemeral ports** and prints
   them as JSON — the script reads them back from the log.
4. Opens exactly those three ports in the host firewall (ufw, firewalld
   or iptables, whichever exists; if none, it prints the cloud-console
   steps).
5. Tries to capture the certificate the running gateway actually presents
   (see §4 — expected to fail on stock openssl, by design).
6. Writes `./nexus-lab-config.json` (JSON contract, real host + ports).
7. Writes `./nexus-lab/` — the four files the real lab app reads (§3).
8. Self-checks: `/health`, `/check` == exactly 65,536 bytes, `/counters`,
   QUIC UDP port bound.

Optional environment overrides: `NEXUS_BIND` (default `0.0.0.0`),
`GATEWAY_HOST` (default: auto-detected public IP),
`NEXUS_NO_FIREWALL=1` (skip local firewall changes),
`NEXUS_INSTALL_DIR` (default: the bundle directory).
Re-running `./deploy.sh` stops the old gateway and starts a fresh one
(new ephemeral ports + new ephemeral cert — the config is regenerated).

Requirements on the host: linux x86_64, `bash`, `python3`, `curl`,
`openssl`, `sha256sum`. No Rust toolchain needed on the host (the binary
is prebuilt). No `systemd` needed (`deploy.sh` uses nohup; an optional
`nexus-gateway.service` unit is included — see its header: a restart
changes the ephemeral ports, so re-run `deploy.sh` after any restart).

## §3 — Config: decision (read this — the format changed)

**Decision (2026-12-05, from a firsthand read of Codex's handoff
sources): the package writes the lab app's NATIVE config files, and keeps
the JSON contract as a companion.**

The brief's `nexus-lab-config.json` contract was held until the real lab
app's config mechanism was known. It is now known firsthand from the
handoff zip (`NEVERDARK-source-handoff-2026-12-05.zip`, SHA-256
`d6290f48…212a7c`, 147 entries, testzip clean):

- `NEVERDARK/app/android/app/src/debug/kotlin/NexusLabVpnService.kt`,
  `openTunnel()` + the status refresh: the app reads **four files** from
  its private `filesDir/nexus-lab/` and keeps Connect disabled
  ("Lab gateway setup is required.") until all four exist:
  - `gateway` — text `host:port`, **numeric IP only** (validated with
    `Os.inet_pton`; a hostname is rejected).
  - `ca.pem` — gateway trust CA PEM.
  - `client.pem` — device certificate PEM.
  - `client.key` — device private key PEM.
- `NEVERDARK/transport-manager/nexus_android.go`, `StartNexusLab(fd,
  gateway, addresses, gatewayCA, deviceCertificate, deviceKey, ...)`:
  dials that `gateway` over UDP with the CA + device cert/key; 12 s
  timeout; fixed TUN addresses `198.51.100.2/32, 2001:db8::2/128`.
- `NEVERDARK/transport-manager/cmd/nexus-lab-client/main_linux.go`:
  the same four inputs as CLI flags (`-gateway`, `-gateway-ca`, `-cert`,
  `-key`).

So `deploy.sh` writes `./nexus-lab/` with exactly those four files:

| File | Content (written by deploy.sh) |
|---|---|
| `gateway` | `<public-IP>:<QUIC-port>` — numeric IP, Rust gateway's QUIC port |
| `ca.pem` | TEST CA certificate (`TEST-nexus-lab-ca.crt`) |
| `client.pem` | LAB test device certificate (TEST-marked, 7-day) |
| `client.key` | LAB test device private key (0600; keep on the test phone only) |

**`nexus-lab-config.json` is kept** as the machine-readable companion
for the Rust-core tooling, with the brief's fields
(`gateway_host`, `gateway_port`, `quic_port`, `h2_port`, `check_port`,
`check_path`, `ca_cert_pem`, `app_label`) — but the app itself reads the
four files above, not the JSON. Both are written by the same deploy run,
so they can never disagree.

**Copy to the phone** (Codex — he owns the phone/ADB session): push the
four files into the app's private directory
`/data/data/com.otsi.neverdark.neverdark_vpn/files/nexus-lab/`
(`gateway`, `ca.pem`, `client.pem`, `client.key`). The debug build is
debuggable, so `adb shell run-as com.otsi.neverdark.neverdark_vpn` can
place them if a direct push is refused.

**Status of this decision:** `INVENTORY.md` for the handoff had NOT
landed at packaging time, so this decision rests on the firsthand read of
the sources above, not on the inventory. Cross-check it against
`INVENTORY.md` when it lands; if the inventory shows a different config
mechanism, the `nexus-lab/` writer in `deploy.sh` is the one place to
change.

**Honest limit — read before expecting a tunnel:** the app dials
CONNECT-IP over HTTP/3 with mutual TLS (Go `transport-manager`). The
RUST gateway in this package does NOT implement CONNECT-IP and does NOT
request client certificates, so the app's tunnel Connect will NOT succeed
against it. The `client.pem`/`client.key` pair exists only because the
app requires the files to be present; the Rust gateway ignores them.
What DOES work against this package: the plain-HTTP `/check` leg (curl
from the phone) and the QUIC datagram-echo leg (via the Rust core's own
client / the future Rust-core app). The tunnel leg needs Codex's Go lab
gateway — see §8.

## §4 — Ports, certificates, and the two things that will surprise you

**Ephemeral ports.** The binary takes no port arguments: QUIC, H2 and
HTTP each bind `:0` and the OS assigns a port. `deploy.sh` reads the
three real ports from the gateway's first stdout line (JSON) and writes
them into both config artifacts. A restart changes all three ports —
always re-run `deploy.sh` and re-copy the config; never hard-code a port.

**Ephemeral certificate, PQ-only.** The binary generates its own
self-signed `localhost` certificate on every run (`rcgen`, random key)
and serves QUIC + H2 with the **PQ-only provider (X25519MLKEM768, TLS
1.3, no silent downgrade)**. Consequences, verified firsthand on this VM:

- `openssl s_client` (3.0.x), `curl` and Python `ssl` CANNOT handshake
  with the gateway — they do not offer X25519MLKEM768, so the server
  aborts before sending its certificate. `deploy.sh` still attempts the
  capture (with `-alpn h2`, 3 tries); on a stock host it records the
  expected failure in
  `certs-test-only/TEST-gateway-presented-cert.README` instead of
  pretending. On a host with OpenSSL 3.5+ (ML-KEM support) the capture
  works — the command is in that README.
- The lab app is the real TLS client (rustls + MLKEM): it pins the
  gateway's presented certificate on first connect (trust-on-first-use,
  LAB ONLY) and records the SHA-256 fingerprint from its own handshake.
- The generated TEST CA + gateway cert (`TEST-nexus-lab-ca.crt`,
  `TEST-nexus-gateway.crt`, 7-day, `OU=TEST - NOT FOR PRODUCTION`) are
  the lab trust material for the app's trust store and for the future
  gateway build that loads cert files from disk. They are NOT what the
  current binary presents. Private keys are generated on the host at
  deploy time, 0600, and are never shipped in the bundle.

## §5 — Verify from the phone

From any machine (phone via Termux/adb, or the PC), with the deployed
config values — or run `./verify.sh [config] [host]` from the bundle,
which performs these same checks:

```sh
# 1. Health — must print {"status":"ok"}
curl http://<HOST>:<CHECK_PORT>/health
# 2. /check — must print exactly 65536 (bytes downloaded)
curl http://<HOST>:<CHECK_PORT>/check -o /dev/null -w '%{size_download} bytes (want 65536)\n'
# 3. Counters — JSON, http_check_served increments per /check
curl http://<HOST>:<CHECK_PORT>/counters
```

**UDP / QUIC echo:** a raw UDP packet to the QUIC port will NOT echo —
QUIC needs a handshake first, and the gateway only echoes datagrams
inside a QUIC session. The real UDP check is the lab app's QUIC datagram
round-trip (gate G1): connect, send a datagram, expect the same bytes
back. A raw `python3` UDP send that gets no ICMP port-unreachable reply
only proves the socket is bound (`verify.sh` does this check and says
so). On the TECNO, run G1 over Wi-Fi, then again over mobile data — the
mobile leg is the one the LAN setup could never test.

**What "pass" looks like:** `/check` 65,536 bytes on both Wi-Fi and
mobile data; QUIC datagram echo round-trips on both; H2 fallback
reachable on both. If the mobile leg fails while Wi-Fi passes, the fault
is in the mobile path (carrier NAT/firewall), not in this gateway —
record which leg failed, do not re-test the Wi-Fi leg as a substitute.

## §6 — Host costing (read-only; nothing started, nothing spent)

All prices below were read firsthand on 2026-12-05: RunPod from the
account's own API (`runpod_api.py myself` + `gpu_types`), VPS prices
from the providers' own published pricing pages as returned by search.

**RunPod — NOT VIABLE for this test, at any price.** Balance verified
firsthand: **$1.8997** (account `otsiscoutlab@gmail.com`). Cheapest GPU
community price: **RTX A2000 $0.12/hr** (RTX 3070 $0.13/hr). No CPU-only
pricing is exposed by the API helper — the cheapest GPU community price
is the floor the API can show. But price is moot: **RunPod pods do not
support UDP** (RunPod's own migration docs: "Pods don't support UDP",
"UDP ports aren't exposed", "Docker Compose and UDP ports aren't
supported"). The QUIC leg is UDP — it physically cannot reach a pod.
RunPod could serve only the TCP/H2 + `/check` legs, never the QUIC leg,
so it cannot host the full G1–G3 gates. Do not start a pod for this.

**Recommended host — DigitalOcean Basic Droplet, 1 GiB.**
Public IPv4, full UDP, per-second billing (60 s / $0.01 minimum),
monthly cap. From DigitalOcean's own pricing page
(digitalocean.com/pricing/droplets):

| Plan | vCPU | RAM | SSD | $/hr | $/mo (cap) | 4-hour test total |
|---|---|---|---|---|---|---|
| Basic 512 MiB | 1 | 512 MiB | 10 GiB | $0.00595 | $4.00 | $0.0238 (~$0.02) |
| **Basic 1 GiB (recommended)** | **1** | **1 GiB** | **25 GiB** | **$0.00893** | **$6.00** | **$0.0357 (~$0.04)** |

Recommendation is the 1 GiB, not the 512 MiB: $0.01 more for the window,
and 512 MiB is tight for Ubuntu + gateway + SSH. **4-hour total:
$0.0357, about $0.04.** A powered-off Droplet still bills — destroy it
to stop charges (§7).

**Alternative — Hetzner Cloud CX23** (successor to CX22, same specs:
2 shared vCPU, 4 GB RAM, 40 GB NVMe, 20 TB traffic, public IPv4, UDP
open). Checked on Hetzner's own plan pages 2026-10-30:
**€5.99/month including IPv4, ex VAT**; hourly ≈ €5.99/730 ≈
**€0.0082/hr; 4 hours ≈ €0.03 ex VAT**. Caveats: Hetzner has limited
new cloud-server creation since 2026-06-26 and cost-optimized plans
were reported "temporarily unavailable" — Awore must check availability
at order time. If Hetzner cannot provision, use the DigitalOcean
recommendation above. (Older guides quoting €3.79/mo for CX22 are
pre-2026-price-rise figures and no longer apply.)

**Single recommendation: DigitalOcean Basic Droplet 1 GiB — $0.00893/hr,
$6.00/mo cap, 4-hour test ≈ $0.04.** Nothing starts without Awore's yes.

## §7 — Teardown

On the host:

```sh
./teardown.sh
```

Stops the gateway, removes the firewall rules it added, deletes the TEST
certs (`certs-test-only/`) and the lab-app files (`nexus-lab/` — they
contain a TEST device key). Then **destroy the host in the provider
console** (DigitalOcean control panel / Hetzner Console) — this is a
manual, billed step and the only thing that stops billing. A powered-off
server still bills; only DESTROY stops it. `./teardown.sh --keep-certs`
keeps the certs/files and only stops the gateway + firewall rules.

## §8 — Known context: Codex's LAN test and the two gateways

From Codex's handoff (MUSE-HANDOFF.md line 7, and the 2026-12-05 ~17:22
report via Awore), firsthand from the handoff sources:

- **The Go lab gateway** (`transport-manager/cmd/nexus-lab-gateway/main_linux.go`):
  one QUIC port, default `127.0.0.1:4433` (`-listen` flag), HTTP/3
  (`quic-go/http3`, `EnableDatagrams`), CONNECT-IP handler at
  `/.well-known/masque/ip/*/*/` (anything else → 400 "CONNECT-IP
  required"), mutual TLS (gateway cert from `-cert`/`-key` files;
  device cert verified against `-device-ca` + `-device-sha256`
  fingerprint; single session at a time), dedicated TUN `nexus-lab`.
  It does **not** serve `/check` — there is no 65,536-byte route in the
  Go code.
- **The 17:22 LAN result:** TECNO reached `192.168.1.68:4433` over Wi-Fi
  and got the full 65,536-byte `/check` body over **plain HTTP** — so
  that `/check` came from a plain-HTTP server on the PC (lab-harness
  stub or similar), not from the Go HTTP/3 gateway. UDP: the PC
  received + echoed 3/3 phone probes, the TECNO received 0/3 replies
  (timeouts 2,000/2,001/2,002 ms); Windows rejected the requested
  firewall rules (no administrator elevation). G1/G2/G3: no runs.
- **This package's Rust gateway is a different program:**

| | Codex's Go lab gateway | This package (Rust `nexus-gateway`) |
|---|---|---|
| Port | One fixed port, default 4433 | Three ephemeral ports (read back from log) |
| Tunnel | CONNECT-IP over HTTP/3 + TUN bridge | None — datagram/stream echo only |
| Auth | Mutual TLS, device fingerprint | None |
| `/check` 65,536 B | No | Yes (plain HTTP) |
| H2 fallback | Yes (CONNECT-IP over H2) | Yes (echo) |
| Certs | From `-cert`/`-key` files | Ephemeral self-signed, per run |

Nothing here contradicts the LAN result: the public host removes the
LAN-only addressing (both legs over the internet, no Wi-Fi NAT
asymmetry), but it does not by itself prove the return path — the
phone-side QUIC echo check (§5, gate G1) is what proves it. If the
mobile leg fails on the public host, the next suspect is the mobile
carrier's UDP handling, not the gateway.

## §9 — Fallback: if no public host is approved (LAN-only, honest limits)

If Awore does not approve a public host, the gates stay LAN-only and
that limitation must be stated plainly:

- **Wi-Fi leg: testable.** The TECNO on the same Wi-Fi can reach the
  PC's LAN gateway (`192.168.1.68:4433` for the Go gateway; the Rust
  gateway with `-bind 0.0.0.0` on the PC) and run `/check` + the QUIC
  echo over Wi-Fi.
- **Mobile leg: NOT testable.** The PC's LAN address is unreachable
  from mobile data. No Windows inbound firewall rule changes this — a
  firewall rule is not a public address, and the 17:22 return-leg
  failure (0/3 replies) was never verified fixed.
- **Do not present the PC LAN gateway as a fix for the mobile leg.**
  G1–G3 stay unproven until a public host (or another directly
  reachable address) exists. The honest status in that case is:
  "Wi-Fi leg verified, mobile leg blocked — no public test host."

## Appendix — Bundle contents (verified 2026-12-05)

| File | Size (bytes) | SHA-256 |
|---|---|---|
| `nexus-gateway` | 8,922,936 | `7acfa55c8234feaf02d5b3617179d1edb65f19838088e9d06b187c18ff7a725d` |
| `nexus-gateway.sha256` | 80 | `32abcd7830e419ad1005079041c47735b06ed4a2fa9e0fb89b1196b1f759ff85` |
| `deploy.sh` | 15,392 | `10c748c9f21272ed8f135eac995bee7b9eb9f97367e094cf5165bab5cbed5668` |
| `teardown.sh` | 3,013 | `8b98b7d015ac87827233fc8c6408ded055088e2b6395d25a470b91206172123d` |
| `verify.sh` | 4,387 | `98f153100b4230c4f3f7ec915a25f32e2205abec464e7038aca32ece2b591026` |
| `gen-test-certs.sh` | 5,045 | `656b7fe26ec20473974a68015466865c713e1c83904c4ead452abb0018db5236` |
| `nexus-gateway.service` | 1,389 | `20dc983554be6e36f3666411f51749643c0e0aa498ff3cf873f3a925debcfd8f` |
| `nexus-lab-config.json` | 251 | `4c5bbe5f07e3b21cbfb4d743117b996d3e6cba49c35f2e8912b0192508139277` |
| `README.md` | 3,394 | `85940b2b5e4fee948059a482f51cc6d8f2ab83be61a551642564bb7998c5aa71` |
| `DEPLOY.md` | (this file) | see `MANIFEST.sha256` |
| `MANIFEST.sha256` | 809 | SHA-256 of every file in the bundle |

`nexus-lab/` is created by `deploy.sh` at deploy time (gateway, ca.pem,
client.pem, client.key, README-TEST-ONLY.txt) and is NOT in the bundle —
it contains a TEST device private key generated on the host.

Binary identity: `nexus-gateway`, ELF 64-bit LSB, x86-64, release build
of `nexus-core` 0.1.0 (`cargo build --release --bin nexus-gateway`,
rustc 1.100.1, frozen noq 1.6.0). Verified firsthand on this VM:
self-check `/check bytes = 65536`; `curl /check` → HTTP 200, exactly
65,536 bytes, payload `byte(i % 251)`; `/health` → `{"status":"ok"}`;
`/counters` → JSON. UDP echo could not be verified on this VM (the VM
blocks UDP send — EPERM); the QUIC leg is phone-tested on the public
host (§5).
