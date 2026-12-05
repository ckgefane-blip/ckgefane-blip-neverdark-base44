#!/usr/bin/env bash
# teardown.sh — stop the NEXUS lab test gateway and clean up.
#
#   ./teardown.sh            stop gateway + remove firewall rules + delete TEST certs
#   ./teardown.sh --keep-certs   stop gateway + remove firewall rules, keep TEST certs
#
# It reads ./nexus-gateway.state (written by deploy.sh) for the ports and
# firewall tool. It does NOT destroy the host itself — that is a manual,
# billed step in the provider console (see DEPLOY.md §7).
set -euo pipefail

INSTALL_DIR="${NEXUS_INSTALL_DIR:-$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)}"
cd "$INSTALL_DIR"
KEEP_CERTS=0
[ "${1:-}" = "--keep-certs" ] && KEEP_CERTS=1

echo "== NEXUS lab gateway teardown =="

# --- Stop the gateway ---
if [ -f nexus-gateway.pid ]; then
  PID="$(cat nexus-gateway.pid || true)"
  if [ -n "$PID" ] && kill -0 "$PID" 2>/dev/null; then
    echo "stopping gateway (pid $PID)..."
    kill "$PID" 2>/dev/null || true
    sleep 2
    kill -9 "$PID" 2>/dev/null || true
  else
    echo "gateway not running (stale pid file)."
  fi
  rm -f nexus-gateway.pid
else
  pkill -f "nexus-gateway -bind" 2>/dev/null || true
  echo "no pid file; killed any matching gateway process."
fi

# --- Remove firewall rules ---
if [ -f nexus-gateway.state ]; then
  # shellcheck disable=SC1091
  . ./nexus-gateway.state
  echo "removing firewall rules (tool: ${FW_TOOL:-none})..."
  case "${FW_TOOL:-none}" in
    ufw)
      ufw delete allow "${QUIC_PORT:-0}/udp" 2>/dev/null || true
      ufw delete allow "${H2_PORT:-0}/tcp" 2>/dev/null || true
      ufw delete allow "${HTTP_PORT:-0}/tcp" 2>/dev/null || true
      ;;
    firewalld)
      firewall-cmd --remove-port="${QUIC_PORT:-0}/udp" --remove-port="${H2_PORT:-0}/tcp" --remove-port="${HTTP_PORT:-0}/tcp" 2>/dev/null || true
      ;;
    iptables)
      iptables -D INPUT -p udp --dport "${QUIC_PORT:-0}" -j ACCEPT 2>/dev/null || true
      iptables -D INPUT -p tcp --dport "${H2_PORT:-0}" -j ACCEPT 2>/dev/null || true
      iptables -D INPUT -p tcp --dport "${HTTP_PORT:-0}" -j ACCEPT 2>/dev/null || true
      ;;
    *)
      echo "(no local firewall tool was used at deploy time — remove any"
      echo " cloud-console firewall rules by hand if you added them.)"
      ;;
  esac
fi

# --- Delete TEST certs + lab-app files (unless --keep-certs) ---
if [ "$KEEP_CERTS" = "0" ]; then
  if [ -d certs-test-only ]; then
    echo "deleting TEST certs (certs-test-only/)..."
    rm -rf certs-test-only
  fi
  if [ -d nexus-lab ]; then
    echo "deleting lab-app files (nexus-lab/ — contains a TEST device key)..."
    rm -rf nexus-lab
  fi
else
  echo "keeping TEST certs (certs-test-only/) and lab-app files (nexus-lab/) as requested."
fi

rm -f nexus-gateway.state nexus-gateway.log /tmp/nexus-check.bin
echo
echo "Gateway stopped and cleaned up."
echo "NEXT (manual, billed): destroy the host in the provider console so"
echo "billing stops — Hetzner Console / DigitalOcean control panel."
echo "A powered-off Droplet/server still bills; only DESTROY stops it."
