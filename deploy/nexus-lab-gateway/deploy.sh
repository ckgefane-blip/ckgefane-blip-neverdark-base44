#!/usr/bin/env bash
# deploy.sh — NEXUS lab test gateway, ONE-COMMAND deploy.
#
#   ./deploy.sh
#
# What it does, in order:
#   1. Verifies the nexus-gateway binary checksum (nexus-gateway.sha256).
#   2. Generates LAB-ONLY test certs (gen-test-certs.sh) into
#      ./certs-test-only/ — TEST-marked, 7-day, never shipped in the bundle.
#   3. Starts nexus-gateway bound to 0.0.0.0 (nohup, log
#      ./nexus-gateway.log). The binary binds EPHEMERAL ports and prints
#      them as JSON — this script reads them back from the log.
#   4. Opens the three ports in the host firewall (ufw, firewalld or
#      iptables, whichever exists; if none, prints the cloud-console steps).
#   5. Captures the certificate the RUNNING gateway actually presents on
#      its H2/TLS port (the binary generates its own ephemeral cert per
#      run) into ./certs-test-only/TEST-gateway-presented-cert.pem.
#   6. Writes ./nexus-lab-config.json with the real host + ports — this is
#      the file the lab app / Codex copies to the phone.
#   7. Self-checks: /health, /check == exactly 65,536 bytes, /counters.
#
# Environment overrides (all optional):
#   NEXUS_BIND=0.0.0.0        bind address (default 0.0.0.0; 127.0.0.1 = local only)
#   GATEWAY_HOST=1.2.3.4      public host/IP written into the config (default: auto-detect)
#   NEXUS_NO_FIREWALL=1      skip firewall changes (host firewall managed elsewhere)
#   NEXUS_INSTALL_DIR=/path   install dir (default: directory of this script)
#
# Re-running deploy.sh stops the old gateway and starts a fresh one
# (new ephemeral ports + new ephemeral cert — the config is regenerated).
# Tear everything down with ./teardown.sh. LAB ONLY — NOT FOR PRODUCTION.
set -euo pipefail

INSTALL_DIR="${NEXUS_INSTALL_DIR:-$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)}"
cd "$INSTALL_DIR"
BIN="$INSTALL_DIR/nexus-gateway"
LOG="$INSTALL_DIR/nexus-gateway.log"
PIDFILE="$INSTALL_DIR/nexus-gateway.pid"
STATE="$INSTALL_DIR/nexus-gateway.state"
CONFIG="$INSTALL_DIR/nexus-lab-config.json"
CERTS_DIR="$INSTALL_DIR/certs-test-only"
BIND="${NEXUS_BIND:-0.0.0.0}"

echo "== NEXUS lab gateway deploy (LAB ONLY — TEST, NOT FOR PRODUCTION) =="
echo "install dir: $INSTALL_DIR"

# --- 0. Stop any previous gateway from this install ---
if [ -f "$PIDFILE" ]; then
  OLD_PID="$(cat "$PIDFILE" || true)"
  if [ -n "$OLD_PID" ] && kill -0 "$OLD_PID" 2>/dev/null; then
    echo "stopping previous gateway (pid $OLD_PID)..."
    kill "$OLD_PID" 2>/dev/null || true
    sleep 2
    kill -9 "$OLD_PID" 2>/dev/null || true
  fi
  rm -f "$PIDFILE"
fi

# --- 1. Binary checksum ---
echo "== 1. verifying binary checksum =="
sha256sum -c nexus-gateway.sha256
file "$BIN" | grep -q "ELF 64-bit LSB.*x86-64" || { echo "ERROR: binary is not a linux x86_64 ELF"; exit 1; }

# --- 2. Test certs ---
echo "== 2. generating LAB-ONLY test certs =="
GATEWAY_HOST_DETECT="${GATEWAY_HOST:-}"
if [ -z "$GATEWAY_HOST_DETECT" ]; then
  GATEWAY_HOST_DETECT="$(curl -fsS --max-time 10 https://checkip.amazonaws.com 2>/dev/null | tr -d '[:space:]' || true)"
fi
if [ -z "$GATEWAY_HOST_DETECT" ]; then
  GATEWAY_HOST_DETECT="$(hostname -I 2>/dev/null | awk '{print $1}')"
fi
GATEWAY_HOST_DETECT="${GATEWAY_HOST_DETECT:-localhost}"
bash "$INSTALL_DIR/gen-test-certs.sh" "$CERTS_DIR" "$GATEWAY_HOST_DETECT" | tail -5

# --- 3. Start gateway (nohup; ephemeral ports, JSON on stdout) ---
echo "== 3. starting nexus-gateway (bind $BIND) =="
: > "$LOG"
nohup "$BIN" -bind "$BIND" > "$LOG" 2>&1 &
echo $! > "$PIDFILE"
GW_PID="$(cat "$PIDFILE")"
echo "gateway pid: $GW_PID (log: $LOG)"

JSON_LINE=""
for _ in $(seq 1 30); do
  sleep 1
  if ! kill -0 "$GW_PID" 2>/dev/null; then echo "ERROR: gateway exited early. Log:"; cat "$LOG"; exit 1; fi
  JSON_LINE="$(grep -m1 '^{"quic"' "$LOG" || true)"
  [ -n "$JSON_LINE" ] && break
done
[ -n "$JSON_LINE" ] || { echo "ERROR: no JSON address line in log after 30s"; cat "$LOG"; exit 1; }
echo "gateway says: $JSON_LINE"

QUIC_ADDR="$(printf '%s' "$JSON_LINE" | python3 -c 'import sys,json;print(json.load(sys.stdin)["quic"])')"
H2_ADDR="$(printf '%s' "$JSON_LINE" | python3 -c 'import sys,json;print(json.load(sys.stdin)["tcp_h2"])')"
HTTP_ADDR="$(printf '%s' "$JSON_LINE" | python3 -c 'import sys,json;print(json.load(sys.stdin)["http"])')"
QUIC_PORT="${QUIC_ADDR##*:}"; H2_PORT="${H2_ADDR##*:}"; HTTP_PORT="${HTTP_ADDR##*:}"
echo "QUIC (UDP) port: $QUIC_PORT | H2 (TCP/TLS) port: $H2_PORT | HTTP /check (TCP) port: $HTTP_PORT"

# --- 4. Firewall (best effort; cloud console firewall is separate) ---
echo "== 4. firewall =="
FW_TOOL="none"
if [ -z "${NEXUS_NO_FIREWALL:-}" ]; then
  if command -v ufw >/dev/null 2>&1 && ufw status 2>/dev/null | grep -q "Status: active"; then
    ufw allow "$QUIC_PORT/udp" comment "NEXUS lab TEST gateway QUIC" || true
    ufw allow "$H2_PORT/tcp" comment "NEXUS lab TEST gateway H2" || true
    ufw allow "$HTTP_PORT/tcp" comment "NEXUS lab TEST gateway check" || true
    FW_TOOL="ufw"
  elif command -v firewall-cmd >/dev/null 2>&1 && firewall-cmd --state 2>/dev/null | grep -q running; then
    firewall-cmd --add-port="$QUIC_PORT/udp" --add-port="$H2_PORT/tcp" --add-port="$HTTP_PORT/tcp" || true
    FW_TOOL="firewalld"
  elif command -v iptables >/dev/null 2>&1; then
    iptables -C INPUT -p udp --dport "$QUIC_PORT" -j ACCEPT 2>/dev/null || iptables -I INPUT -p udp --dport "$QUIC_PORT" -j ACCEPT 2>/dev/null || true
    iptables -C INPUT -p tcp --dport "$H2_PORT" -j ACCEPT 2>/dev/null || iptables -I INPUT -p tcp --dport "$H2_PORT" -j ACCEPT 2>/dev/null || true
    iptables -C INPUT -p tcp --dport "$HTTP_PORT" -j ACCEPT 2>/dev/null || iptables -I INPUT -p tcp --dport "$HTTP_PORT" -j ACCEPT 2>/dev/null || true
    FW_TOOL="iptables"
  fi
fi
echo "firewall tool used: $FW_TOOL"
if [ "$FW_TOOL" = "none" ]; then
  echo "NOTE: no local firewall tool changed anything. If the host has a"
  echo "cloud-console firewall (Hetzner / DigitalOcean / etc.), open these"
  echo "in the console: UDP $QUIC_PORT, TCP $H2_PORT, TCP $HTTP_PORT."
fi

# --- 5. Capture the certificate the RUNNING gateway presents ---
# The gateway's QUIC + H2 servers use the PQ-ONLY provider
# (X25519MLKEM768, no silent downgrade — by design). Stock openssl
# (3.0.x) and curl cannot negotiate that group, so on a stock host this
# capture is EXPECTED to fail: the server aborts the handshake before
# sending its certificate. A host with OpenSSL 3.5+ (ML-KEM support) can
# capture it with the command below. Either way the LAB APP is the real
# TLS client (rustls + MLKEM): it pins the gateway cert on first connect
# (trust-on-first-use, LAB ONLY) and records the fingerprint from its own
# handshake. The TEST CA/cert pair from step 2 is the lab trust material
# for the app's trust store and for the future gateway build that loads
# cert files from disk.
echo "== 5. capturing presented gateway certificate =="
PRESENTED="$CERTS_DIR/TEST-gateway-presented-cert.pem"
PRESENTED_NOTE="$CERTS_DIR/TEST-gateway-presented-cert.README"
FP=""
if command -v openssl >/dev/null 2>&1; then
  for _ in 1 2 3; do
    (echo | openssl s_client -connect "127.0.0.1:$H2_PORT" -servername localhost -alpn h2 -showcerts 2>/dev/null \
      | awk '/-----BEGIN CERTIFICATE-----/{f=1} f{print} /-----END CERTIFICATE-----/{exit}' > "$PRESENTED" || true)
    [ -s "$PRESENTED" ] && break
    sleep 2
  done
fi
if [ -s "$PRESENTED" ]; then
  FP="$(openssl x509 -in "$PRESENTED" -noout -fingerprint -sha256)"
  echo "presented cert saved: $PRESENTED ($FP)"
else
  rm -f "$PRESENTED"
  cat > "$PRESENTED_NOTE" <<'NOTE'
TEST — NOT FOR PRODUCTION. LAB ONLY.
=====================================
The running gateway's presented certificate was NOT captured at deploy
time. Why: the gateway's TLS is PQ-ONLY (X25519MLKEM768, TLS 1.3, no
silent downgrade — by design), and stock openssl 3.0.x / curl cannot
negotiate that key-exchange group, so the server aborts the handshake
before sending its certificate. This is expected on a stock host, NOT
a gateway failure.

How the lab app gets the certificate (lab only):
  1. The app (rustls + MLKEM) connects to the gateway's QUIC/H2 port.
  2. On first connect it pins the presented certificate
     (trust-on-first-use, LAB ONLY) and records its SHA-256 fingerprint.
  3. Later runs compare against that recorded fingerprint.

On a host with OpenSSL 3.5+ (ML-KEM support), capture it directly:
  echo | openssl s_client -connect 127.0.0.1:<H2_PORT> \
      -servername localhost -alpn h2 -showcerts
  (save the first -----BEGIN CERTIFICATE----- block as
   TEST-gateway-presented-cert.pem and point ca_cert_pem at it.)

The TEST-nexus-lab-ca.crt in this directory is the lab trust anchor for
the app's trust store and for the future gateway build that loads cert
files from disk. It is NOT what the current binary presents.
NOTE
  echo "NOTE: presented cert not captured with stock openssl (expected:"
  echo "gateway TLS is X25519MLKEM768-only; stock openssl 3.0 cannot"
  echo "negotiate it). See $PRESENTED_NOTE"
  echo "The lab app pins the cert on first connect (TOFU, LAB ONLY)."
  PRESENTED=""
fi

# --- 6. Write the lab-app config (shared contract format) ---
echo "== 6. writing $CONFIG =="
GATEWAY_HOST="$GATEWAY_HOST_DETECT"
CA_PEM_PATH="$([ -n "$PRESENTED" ] && printf '%s' "$PRESENTED" || printf '%s' "$CERTS_DIR/TEST-nexus-lab-ca.crt")"
python3 - "$CONFIG" <<EOF
import json, sys
cfg = {
  "gateway_host": "$GATEWAY_HOST",
  "gateway_port": $QUIC_PORT,
  "quic_port": $QUIC_PORT,
  "h2_port": $H2_PORT,
  "check_port": $HTTP_PORT,
  "check_path": "/check",
  "ca_cert_pem": "$CA_PEM_PATH",
  "app_label": "NEXUS LAB TEST — NOT FOR PRODUCTION"
}
with open(sys.argv[1], "w") as f:
    json.dump(cfg, f, indent=2)
    f.write("\n")
print(json.dumps(cfg, indent=2))
EOF

# --- 6b. Lab-app native config files (the format the REAL lab app reads) ---
# Firsthand from Codex's handoff sources (NEVERDARK-source-handoff-2026-12-05.zip):
# app/android/app/src/debug/kotlin/NexusLabVpnService.kt — the app reads
# FOUR files from its private filesDir/nexus-lab/ and keeps Connect
# disabled ("Lab gateway setup is required.") until all four exist:
#   gateway    — text "host:port", NUMERIC IP only (inet_pton check)
#   ca.pem     — gateway trust CA PEM
#   client.pem — device certificate PEM
#   client.key — device private key PEM
# deploy.sh writes those four files here (./nexus-lab/) for Codex to copy
# onto the phone (adb push to the app's files dir — see DEPLOY.md §3).
# HONEST LIMIT: the app dials CONNECT-IP over HTTP/3 with mutual TLS
# (Go transport-manager). The RUST gateway in this package is a different
# program (QUIC datagram echo + H2 echo + plain-HTTP /check); the app's
# Go CONNECT-IP dial will NOT tunnel through it. These files exist so the
# app's setup check passes and the /check + QUIC-echo legs can be run
# against the Rust gateway; the tunnel leg needs Codex's Go gateway.
# The Rust gateway ignores client certificates entirely.
echo "== 6b. writing lab-app native files (./nexus-lab/) =="
GATEWAY_IP="$GATEWAY_HOST"
if ! python3 -c "import ipaddress,sys; ipaddress.ip_address(sys.argv[1])" "$GATEWAY_IP" 2>/dev/null; then
  RESOLVED="$(getent ahosts "$GATEWAY_IP" 2>/dev/null | awk '{print $1; exit}')"
  if [ -n "$RESOLVED" ]; then
    echo "gateway host $GATEWAY_IP is not numeric — resolved to $RESOLVED for the app's gateway file (the app requires a numeric IP)."
    GATEWAY_IP="$RESOLVED"
  else
    echo "ERROR: gateway host '$GATEWAY_IP' is not a numeric IP and cannot be resolved."
    echo "The lab app requires a numeric IP in its gateway file (inet_pton)."
    echo "Set GATEWAY_HOST to the host's public IPv4 address and re-run."
    exit 1
  fi
fi
LAB_DIR="$INSTALL_DIR/nexus-lab"
mkdir -p "$LAB_DIR"
printf '%s:%s' "$GATEWAY_IP" "$QUIC_PORT" > "$LAB_DIR/gateway"
cp "$CERTS_DIR/TEST-nexus-lab-ca.crt" "$LAB_DIR/ca.pem"
cp "$CERTS_DIR/TEST-nexus-lab-device.crt" "$LAB_DIR/client.pem"
cp "$CERTS_DIR/TEST-nexus-lab-device.key" "$LAB_DIR/client.key"
chmod 600 "$LAB_DIR/client.key"
cat > "$LAB_DIR/README-TEST-ONLY.txt" <<'NOTETXT'
TEST — NOT FOR PRODUCTION. LAB ONLY.
=====================================
Copy these four files to the lab app's private directory on the phone
(filesDir/nexus-lab/) — see DEPLOY.md §3 for the adb push commands.
The app enables Connect only when all four exist.

  gateway    "host:port" of the Rust lab gateway's QUIC port (numeric IP only)
  ca.pem     TEST CA certificate (lab trust anchor)
  client.pem LAB test device certificate (TEST-marked, 7-day)
  client.key LAB test device private key — keep on the test phone only

READ THIS — what the Rust gateway can and cannot do:
- The Rust gateway serves plain-HTTP /check (exactly 65,536 bytes),
  a QUIC datagram echo and an H2 echo. Those legs work against it.
- The lab app dials CONNECT-IP over HTTP/3 with mutual TLS (Go
  transport-manager). The Rust gateway does NOT implement CONNECT-IP
  and does NOT request client certificates, so the app's tunnel
  Connect will NOT succeed against it. The tunnel leg needs Codex's
  Go lab gateway (nexus-lab-gateway, default port 4433).
- The client.pem/client.key pair exists only because the app requires
  the files to be present; the Rust gateway ignores them entirely.
- The Rust gateway presents its OWN ephemeral self-signed certificate
  per run (PQ-only X25519MLKEM768). The ca.pem here is the lab TEST CA,
  not the presented cert. The app pins the presented cert on first
  connect (trust-on-first-use, LAB ONLY); see
  certs-test-only/TEST-gateway-presented-cert.README.
NOTETXT
echo "lab-app files: $LAB_DIR/gateway ($GATEWAY_IP:$QUIC_PORT), ca.pem, client.pem, client.key"
cat > "$STATE" <<EOF
QUIC_PORT=$QUIC_PORT
H2_PORT=$H2_PORT
HTTP_PORT=$HTTP_PORT
GATEWAY_HOST=$GATEWAY_HOST
FW_TOOL=$FW_TOOL
PRESENTED_CERT_FP=${FP:-}
EOF

# --- 7. Self-checks ---
echo "== 7. self-checks =="
curl -fsS "http://127.0.0.1:$HTTP_PORT/health" && echo "  <- /health OK"
CHECK_BYTES="$(curl -fsS "http://127.0.0.1:$HTTP_PORT/check" -o /tmp/nexus-check.bin -w '%{size_download}')"
if [ "$CHECK_BYTES" = "65536" ]; then echo "/check: 65536 bytes OK"; else echo "ERROR: /check returned $CHECK_BYTES bytes (want 65536)"; exit 1; fi
curl -fsS "http://127.0.0.1:$HTTP_PORT/counters" && echo "  <- /counters OK"
if command -v ss >/dev/null 2>&1; then
  ss -uln 2>/dev/null | grep -q ":$QUIC_PORT " && echo "QUIC UDP port $QUIC_PORT is bound (ss)" || echo "NOTE: ss could not confirm UDP bind"
fi

echo
echo "== DEPLOYED (LAB ONLY — TEST, NOT FOR PRODUCTION) =="
echo "gateway host : $GATEWAY_HOST"
echo "QUIC (UDP)   : $GATEWAY_HOST:$QUIC_PORT"
echo "H2 (TCP/TLS) : $GATEWAY_HOST:$H2_PORT"
echo "HTTP /check  : $GATEWAY_HOST:$HTTP_PORT/check  (exactly 65,536 bytes)"
echo "config (JSON)  : $CONFIG"
echo "lab-app files  : $INSTALL_DIR/nexus-lab/ (gateway, ca.pem, client.pem, client.key)"
echo "                 copy to the phone per DEPLOY.md §3 — the app reads THOSE files"
echo "log          : $LOG"
echo
echo "Phone checks (see DEPLOY.md §5):"
echo "  curl http://$GATEWAY_HOST:$HTTP_PORT/check -o /dev/null -w '%{size_download} bytes (want 65536)'"
echo "  curl http://$GATEWAY_HOST:$HTTP_PORT/health"
echo "  Lab app: load $CONFIG, run the QUIC datagram echo (G1) — a raw UDP"
echo "  packet to the QUIC port will NOT echo (QUIC needs a handshake first)."
echo
echo "Tear down with: ./teardown.sh"
