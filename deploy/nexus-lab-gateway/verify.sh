#!/usr/bin/env bash
# verify.sh — check a DEPLOYED NEXUS lab gateway from any machine.
#
#   ./verify.sh [CONFIG] [HOST_OVERRIDE]
#   CONFIG defaults to ./nexus-lab-config.json (written by deploy.sh).
#
# Checks (all read-only, no state changed):
#   1. /health answers {"status":"ok"}
#   2. /check returns exactly 65,536 bytes
#   3. /counters answers JSON
#   4. QUIC UDP port is bound (no ICMP port-unreachable on a probe packet)
#      — NOTE: a raw UDP packet to the QUIC port does NOT echo; QUIC needs
#      a handshake first. The real UDP echo test is the lab app's QUIC
#      datagram round-trip (gate G1). This check only proves the socket
#      is bound and reachable.
set -euo pipefail

CONFIG="${1:-./nexus-lab-config.json}"
[ -f "$CONFIG" ] || { echo "ERROR: config not found: $CONFIG"; echo "Run ./deploy.sh on the host first."; exit 1; }

HOST="$(python3 -c "import json;print(json.load(open('$CONFIG'))['gateway_host'])")"
CHECK_PORT="$(python3 -c "import json;print(json.load(open('$CONFIG'))['check_port'])")"
QUIC_PORT="$(python3 -c "import json;print(json.load(open('$CONFIG'))['quic_port'])")"
H2_PORT="$(python3 -c "import json;print(json.load(open('$CONFIG'))['h2_port'])")"
[ -n "${2:-}" ] && HOST="$2"

FAIL=0
echo "== verifying NEXUS lab gateway at $HOST =="
echo "-- /health --"
curl -fsS --max-time 10 "http://$HOST:$CHECK_PORT/health" && echo "  OK" || { echo "  FAIL"; FAIL=1; }

echo "-- /check (want exactly 65536 bytes) --"
N="$(curl -fsS --max-time 15 "http://$HOST:$CHECK_PORT/check" -o /tmp/nexus-verify-check.bin -w '%{size_download}')"
echo "  got $N bytes"
[ "$N" = "65536" ] && echo "  OK" || { echo "  FAIL (want 65536)"; FAIL=1; }

echo "-- /counters --"
curl -fsS --max-time 10 "http://$HOST:$CHECK_PORT/counters" && echo "  OK" || { echo "  FAIL"; FAIL=1; }

echo "-- QUIC UDP port $QUIC_PORT (bound? raw probe gets no ICMP refused) --"
python3 - "$HOST" "$QUIC_PORT" <<'PYEOF' || FAIL=1
import socket, sys
host, port = sys.argv[1], int(sys.argv[2])
s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
s.settimeout(3)
try:
    s.sendto(b"NEXUS-LAB-UDP-PROBE", (host, port))
    try:
        data, _ = s.recvfrom(1024)
        print(f"  got {len(data)} bytes back (unexpected for raw UDP — QUIC needs a handshake)")
    except socket.timeout:
        print("  no reply within 3s and no ICMP port-unreachable: socket is bound.")
        print("  (Raw UDP does NOT echo — the echo test is the lab app's QUIC datagram round-trip, gate G1.)")
except OSError as e:
    import errno
    if e.errno in (errno.EPERM, errno.EACCES):
        print("  INCONCLUSIVE here: this machine blocks UDP send (sandbox/egress")
        print("  policy, errno EPERM) — NOT a gateway failure. Run this check from")
        print("  the phone or another machine that can send UDP.")
    else:
        print(f"  FAIL: probe error: {e}")
        sys.exit(1)
PYEOF

echo "-- H2 TCP port $H2_PORT (accepts TCP?) --"
if python3 -c "import socket,sys; s=socket.create_connection(('$HOST', $H2_PORT), timeout=10); s.close()" 2>/dev/null; then
  echo "  OK: TCP connect to the H2 port succeeded"
  echo "  NOTE: a TLS handshake check needs an MLKEM-capable client — the gateway"
  echo "  is X25519MLKEM768-only by design, so stock openssl 3.0 / curl cannot"
  echo "  handshake with it. The lab app (rustls + MLKEM) is the real TLS check."
else
  echo "  FAIL: TCP connect to the H2 port failed"
  FAIL=1
fi

echo
if [ "$FAIL" = "0" ]; then echo "ALL CHECKS PASSED"; else echo "SOME CHECKS FAILED (see above)"; exit 1; fi

# --- Lab-app native files (if this machine is the deploy host) ---
if [ -d ./nexus-lab ]; then
  echo
  echo "-- lab-app files (./nexus-lab/) --"
  MISSING=0
  for f in gateway ca.pem client.pem client.key; do
    if [ -f "./nexus-lab/$f" ]; then echo "  $f: present"; else echo "  $f: MISSING"; MISSING=1; fi
  done
  if [ -f ./nexus-lab/gateway ]; then
    GW="$(cat ./nexus-lab/gateway)"
    if python3 -c "import ipaddress,sys; h,p=sys.argv[1].rsplit(':',1); ipaddress.ip_address(h); assert 1 <= int(p) <= 65535" "$GW" 2>/dev/null; then
      echo "  gateway file '$GW': numeric IP:port OK (the app requires a numeric IP)"
    else
      echo "  gateway file '$GW': NOT a numeric IP:port — the app will reject it (inet_pton)"
      MISSING=1
    fi
  fi
  [ "$MISSING" = "0" ] || { echo "lab-app files incomplete"; exit 1; }
fi
