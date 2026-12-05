# NEXUS lab test-gateway deployment package

**TEST — NOT FOR PRODUCTION. LAB ONLY.**

A self-contained bundle that puts the frozen NEXUS lab gateway
(`nexus-core` 0.1.0, noq 1.6.0 — the binary is packaged as-is, the core
was not changed) on a public test host so the TECNO can reach it directly
on **both Wi-Fi and mobile data** for gates G1–G3.

**Do not use for the production NEVERDARK app. No production files are
touched by anything in this bundle.**

## Deploy (one command, on the host)

```sh
./deploy.sh
```

It verifies the binary, generates LAB-ONLY test certs, starts the gateway,
opens the three ports, captures the gateway's presented certificate, writes
`nexus-lab-config.json` with the real host + ports, and self-checks
(`/health`, `/check` = exactly 65,536 bytes, `/counters`).

Full instructions, phone verification, host costing and teardown:
**see `DEPLOY.md`**.

## Contents

| File | What it is |
|---|---|
| `nexus-gateway` | Lab gateway binary, linux x86_64, release build (QUIC + H2 + HTTP `/check` 65,536 B). SHA-256 in `nexus-gateway.sha256`. |
| `nexus-gateway.sha256` | Binary checksum (verified by `deploy.sh`). |
| `deploy.sh` | One-command deploy (install + start + firewall + config + self-check). |
| `teardown.sh` | Stop gateway, remove firewall rules, delete TEST certs. |
| `verify.sh` | Read-only checks against a deployed gateway (from any machine). |
| `gen-test-certs.sh` | Generates the self-signed TEST CA + gateway cert (LAB-ONLY, 7-day). |
| `nexus-gateway.service` | OPTIONAL systemd unit (see note inside — restarts change the ephemeral ports). |
| `nexus-lab-config.json` | Lab-app config, shared contract format. Template with placeholders — `deploy.sh` overwrites it with the real host + ports. |
| `nexus-lab/` (created by `deploy.sh`) | The lab app's NATIVE config files — the format the real app reads (`gateway`, `ca.pem`, `client.pem`, `client.key`). See `DEPLOY.md` §3 for why both exist. |
| `DEPLOY.md` | Exact command, ports, phone verification, host costing, teardown, LAN-only fallback. |
| `MANIFEST.sha256` | SHA-256 of every file in this bundle. |

## The one thing to know about ports and certs

The gateway binary binds **ephemeral ports** and generates its **own
ephemeral self-signed certificate** on every run — it takes no port or
cert arguments. `deploy.sh` therefore reads the real ports back from the
gateway's log, opens exactly those ports, captures the certificate the
running gateway actually presents, and writes the real values into
`nexus-lab-config.json`. Re-running `deploy.sh` restarts everything and
regenerates the config. Details in `DEPLOY.md` §4.

## Config: two artifacts, one decision

The lab app does **not** read JSON. Read firsthand from Codex's handoff
sources (`NexusLabVpnService.kt`), the app reads four files from its
private `filesDir/nexus-lab/`: `gateway` (numeric `host:port`),
`ca.pem`, `client.pem`, `client.key`. `deploy.sh` writes those four
files into `./nexus-lab/` — copy them to the phone per `DEPLOY.md` §3.
`nexus-lab-config.json` is kept as the machine-readable companion for
the Rust-core tooling. Full decision note in `DEPLOY.md` §3, including
the honest limit: the app's Go CONNECT-IP tunnel dial does **not** work
against this Rust echo gateway; the tunnel leg needs Codex's Go lab
gateway. The `/check` and QUIC-echo legs do work against this package.
