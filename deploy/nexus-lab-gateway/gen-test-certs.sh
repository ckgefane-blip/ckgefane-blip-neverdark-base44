#!/usr/bin/env bash
# gen-test-certs.sh — NEXUS lab TEST certificates ONLY.
#
# Generates a self-signed TEST CA plus a gateway server certificate signed
# by that TEST CA. LAB ONLY — NOT FOR PRODUCTION. These certs carry no
# trust anywhere except a lab phone that is explicitly configured to trust
# them for the G1–G3 gates, and they must never be installed anywhere else.
#
# IMPORTANT (read before use): the packaged nexus-gateway binary generates
# its OWN ephemeral self-signed "localhost" certificate on every run and
# does NOT load cert files. So the certs made here are NOT what the running
# gateway presents. They are the lab trust material for the app side:
#   * TEST-nexus-lab-ca.crt  — trust anchor the lab app is configured with.
#   * TEST-nexus-gateway.crt — server cert for the future gateway build
#     that loads cert files from disk.
# deploy.sh additionally captures the certificate the RUNNING gateway
# actually presents (TEST-gateway-presented-cert.pem + fingerprint) and
# that is what the lab app pins for the current run. See DEPLOY.md §4.
#
# Usage:
#   ./gen-test-certs.sh [OUT_DIR] [GATEWAY_HOST]
# Defaults: OUT_DIR=./certs-test-only, GATEWAY_HOST=<public IP if detectable>
# Output files are all prefixed TEST- and the certs themselves carry
# "TEST — NOT FOR PRODUCTION" in their subject/OU. Private keys are
# created with 0600 permissions and are NEVER shipped in the bundle —
# generate them on the host at deploy time.
set -euo pipefail

OUT_DIR="${1:-./certs-test-only}"
GATEWAY_HOST="${2:-}"
mkdir -p "$OUT_DIR"
chmod 700 "$OUT_DIR"

if [ -z "$GATEWAY_HOST" ]; then
  GATEWAY_HOST="$(curl -fsS --max-time 10 https://checkip.amazonaws.com 2>/dev/null | tr -d '[:space:]' || true)"
fi
if [ -z "$GATEWAY_HOST" ]; then
  GATEWAY_HOST="$(hostname -I 2>/dev/null | awk '{print $1}')"
fi
GATEWAY_HOST="${GATEWAY_HOST:-localhost}"
echo "TEST certs: gateway host/DNS for SAN = $GATEWAY_HOST"
echo "TEST certs: output dir = $OUT_DIR"

CA_CRT="$OUT_DIR/TEST-nexus-lab-ca.crt"
CA_KEY="$OUT_DIR/TEST-nexus-lab-ca.key"
GW_CRT="$OUT_DIR/TEST-nexus-gateway.crt"
GW_KEY="$OUT_DIR/TEST-nexus-gateway.key"
GW_CSR="$OUT_DIR/TEST-nexus-gateway.csr"
DEV_CRT="$OUT_DIR/TEST-nexus-lab-device.crt"
DEV_KEY="$OUT_DIR/TEST-nexus-lab-device.key"
DEV_CSR="$OUT_DIR/TEST-nexus-lab-device.csr"

# --- TEST CA (self-signed, 7 days — lab only, short-lived on purpose) ---
openssl req -x509 -newkey rsa:2048 -sha256 -days 7 -nodes \
  -keyout "$CA_KEY" -out "$CA_CRT" \
  -subj "/C=NG/O=NEXUS LAB TEST ONLY/OU=TEST - NOT FOR PRODUCTION/CN=NEXUS LAB TEST CA - NOT FOR PRODUCTION" \
  -addext "basicConstraints=critical,CA:TRUE,pathlen:0" \
  -addext "keyUsage=critical,keyCertSign,cRLSign" 2>/dev/null
chmod 600 "$CA_KEY"

# --- Gateway server cert, signed by the TEST CA ---
SAN="DNS:localhost,IP:127.0.0.1"
case "$GATEWAY_HOST" in
  *.*.*.*) SAN="$SAN,IP:$GATEWAY_HOST" ;;
  *)       SAN="$SAN,DNS:$GATEWAY_HOST" ;;
esac
openssl req -newkey rsa:2048 -sha256 -nodes \
  -keyout "$GW_KEY" -out "$GW_CSR" \
  -subj "/C=NG/O=NEXUS LAB TEST ONLY/OU=TEST - NOT FOR PRODUCTION/CN=$GATEWAY_HOST" 2>/dev/null
chmod 600 "$GW_KEY"
openssl x509 -req -in "$GW_CSR" -CA "$CA_CRT" -CAkey "$CA_KEY" -CAcreateserial \
  -days 7 -sha256 -out "$GW_CRT" \
  -extfile <(printf "basicConstraints=CA:FALSE\nkeyUsage=digitalSignature,keyEncipherment\nextendedKeyUsage=serverAuth\nsubjectAltName=%s" "$SAN")
rm -f "$GW_CSR" "$OUT_DIR/TEST-nexus-lab-ca.srl"

# --- LAB device cert, signed by the TEST CA ---
# The lab app (NexusLabVpnService.kt) requires a device certificate +
# private key to be present before it enables Connect, and the Go lab
# client/gateway use them for mutual TLS. The RUST gateway in this
# package does NOT request or verify device certificates — this pair
# exists only so the app's setup check passes; it carries no access
# on the Rust gateway. LAB ONLY, 7-day, TEST-marked.
openssl req -newkey rsa:2048 -sha256 -nodes \
  -keyout "$DEV_KEY" -out "$DEV_CSR" \
  -subj "/C=NG/O=NEXUS LAB TEST ONLY/OU=TEST - NOT FOR PRODUCTION/CN=NEXUS LAB TEST DEVICE - NOT FOR PRODUCTION" 2>/dev/null
chmod 600 "$DEV_KEY"
openssl x509 -req -in "$DEV_CSR" -CA "$CA_CRT" -CAkey "$CA_KEY" -CAcreateserial \
  -days 7 -sha256 -out "$DEV_CRT" \
  -extfile <(printf "basicConstraints=CA:FALSE\nkeyUsage=digitalSignature\nextendedKeyUsage=clientAuth")
rm -f "$DEV_CSR" "$OUT_DIR/TEST-nexus-lab-ca.srl"

echo
echo "TEST certificates generated (LAB ONLY — NOT FOR PRODUCTION):"
ls -l "$OUT_DIR"
echo
openssl x509 -in "$CA_CRT" -noout -subject -issuer -dates
openssl x509 -in "$GW_CRT" -noout -subject -issuer -dates -ext subjectAltName
openssl x509 -in "$DEV_CRT" -noout -subject -issuer -dates
echo
echo "Fingerprints (SHA-256):"
openssl x509 -in "$CA_CRT" -noout -fingerprint -sha256
openssl x509 -in "$GW_CRT" -noout -fingerprint -sha256
openssl x509 -in "$DEV_CRT" -noout -fingerprint -sha256
echo
echo "DO NOT copy these private keys off the test host. Delete the whole"
echo "directory with teardown.sh when the gates are done."
