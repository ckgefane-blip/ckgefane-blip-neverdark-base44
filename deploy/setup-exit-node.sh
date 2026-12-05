#!/usr/bin/env bash
set -euo pipefail

# One-command Ubuntu/Debian VPS installer for a NEVERDARK Xray VLESS+Reality exit node.
# Usage: sudo bash setup-exit-node.sh [SNI_DOMAIN]
SNI="${1:-www.microsoft.com}"

apt-get update -y
apt-get install -y curl jq unzip ufw

bash -c "$(curl -L https://github.com/XTLS/Xray-install/raw/main/install-release.sh)" @ install

KEYS=$(xray x25519)
PRIV=$(echo "$KEYS" | awk -F': ' '/Private/ {print $2; exit}')
PUB=$(echo "$KEYS" | awk -F': ' '/Public|Password/ {print $2; exit}')
UUID=$(cat /proc/sys/kernel/random/uuid)
SID=$(openssl rand -hex 8)
IP=$(curl -4 -s https://api.ipify.org)

cat >/usr/local/etc/xray/config.json <<EOF
{
  "log": { "loglevel": "warning" },
  "inbounds": [
    {
      "listen": "0.0.0.0",
      "port": 443,
      "protocol": "vless",
      "settings": {
        "clients": [{ "id": "$UUID", "flow": "xtls-rprx-vision" }],
        "decryption": "none"
      },
      "streamSettings": {
        "network": "tcp",
        "security": "reality",
        "realitySettings": {
          "show": false,
          "dest": "${SNI}:443",
          "xver": 0,
          "serverNames": ["$SNI"],
          "privateKey": "$PRIV",
          "shortIds": ["$SID"]
        }
      }
    }
  ],
  "outbounds": [
    { "tag": "direct", "protocol": "freedom" }
  ]
}
EOF

ufw allow 443/tcp || true
systemctl enable xray
systemctl restart xray

URI="vless://${UUID}@${IP}:443?encryption=none&flow=xtls-rprx-vision&security=reality&sni=${SNI}&fp=chrome&pbk=${PUB}&sid=${SID}&type=tcp#NEVERDARK"
echo ""
echo "=== NEVERDARK EXIT NODE READY ==="
echo "Node URI:"
echo "$URI"
