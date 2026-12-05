#!/usr/bin/env bash
set -euo pipefail

# NEVERDARK Exit Node Quick Setup (Ubuntu 22.04/24.04)
# Installs Xray-core with VLESS + Vision + REALITY on port 443
# and prints a vless:// URI ready to import into the NEVERDARK Android app.

if [ "$(id -u)" -ne 0 ]; then
  echo "Run as root: sudo bash setup-vps-xray.sh"
  exit 1
fi

apt-get update -y && apt-get install -y curl jq openssl

bash -c "$(curl -L https://github.com/XTLS/Xray-install/raw/main/install-release.sh)" @ install

UUID=$(xray uuid)
KEYS=$(xray x25519)
PRIV_KEY=$(echo "$KEYS" | awk '/Private key:/ {print $3}')
PUB_KEY=$(echo "$KEYS" | awk '/Public key:/ {print $3}')
SHORT_ID=$(openssl rand -hex 4)
SERVER_IP=$(curl -s4 https://api.ipify.org)
SNI="www.cloudflare.com"

cat >/usr/local/etc/xray/config.json <<EOF
{
  "log": { "loglevel": "warning" },
  "inbounds": [
    {
      "port": 443,
      "protocol": "vless",
      "settings": {
        "clients": [
          {
            "id": "$UUID",
            "flow": "xtls-rprx-vision"
          }
        ],
        "decryption": "none"
      },
      "streamSettings": {
        "network": "tcp",
        "security": "reality",
        "realitySettings": {
          "show": false,
          "dest": "$SNI:443",
          "xver": 0,
          "serverNames": ["$SNI"],
          "privateKey": "$PRIV_KEY",
          "shortIds": ["$SHORT_ID"]
        }
      }
    }
  ],
  "outbounds": [
    { "protocol": "freedom", "tag": "direct" }
  ]
}
EOF

systemctl restart xray
systemctl enable xray

echo ""
echo "=================================================="
echo "NEVERDARK VLESS+REALITY Node Ready!"
echo "Import this URI in Settings -> Server Endpoint:"
echo ""
echo "vless://${UUID}@${SERVER_IP}:443?encryption=none&flow=xtls-rprx-vision&security=reality&sni=${SNI}&fp=chrome&pbk=${PUB_KEY}&sid=${SHORT_ID}&type=tcp#NEVERDARK-Edge"
echo "=================================================="
