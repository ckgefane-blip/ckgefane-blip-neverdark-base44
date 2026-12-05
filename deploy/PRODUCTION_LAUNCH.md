# NEVERDARK — Production Launch Runbook

## 1. Deploy Control Plane VPS (Go + Caddy HTTPS)
1. Copy `backend/` to `/opt/neverdark/backend` and build:
   ```bash
   cd /opt/neverdark/backend && go build -o neverdark-backend .
   ```
2. Create `/opt/neverdark/backend/.env`:
   ```env
   PORT=8080
   ADMIN_SECRET=<32+-char-random-secret>
   ADMIN_TOTP_SECRET=<base32-totp-secret-optional>
   CONFIRMER_SECRET=<separate-confirmer-secret-optional>
   DISABLE_LEGACY_V1_PAYMENTS=true
   TELEGRAM_BOT_TOKEN=<optional-bot-token>
   TELEGRAM_ADMIN_CHAT_ID=<optional-chat-id>
   ```
3. Install `neverdark-backend.service` + `Caddyfile` (`api.yourdomain.com -> 127.0.0.1:8080`), then:
   ```bash
   sudo systemctl enable --now neverdark-backend caddy
   ```
4. Add daily cron for `backup-payments.sh`:
   ```cron
   0 2 * * * /opt/neverdark/deploy/backup-payments.sh /opt/neverdark/backend/data /opt/neverdark/backups
   ```

## 2. Deploy Offshore VPN Exit Nodes (VLESS + Reality)
On each VPS (e.g., DE, NL, AE):
```bash
sudo bash setup-exit-node.sh www.microsoft.com
```
Register the printed `vless://...` URI on the Control Plane:
```bash
curl -X POST https://api.yourdomain.com/v1/admin/nodes \
  -H "X-Admin-Secret: $ADMIN_SECRET" \
  -H "Content-Type: application/json" \
  -d '{"nodes":[{"countryCode":"DE","countryName":"Germany","city":"Frankfurt","uri":"vless://...","status":"Working","latencyMs":35}]}'
```

## 3. Configure Real Receivers & Build Production APK
1. Open `https://api.yourdomain.com/admin` → **Settings** and enter your real Bybit UID, TRC20 address, Russian SBP phone/bank/recipient, Nigerian bank account, and live prices.
2. In `app/android/app/src/main/AndroidManifest.xml`, remove `android:usesCleartextTraffic="true"`.
3. Build signed production APK/AAB:
   ```bash
   flutter build apk --release --dart-define=CONTROL_PLANE_URL=https://api.yourdomain.com
   ```
4. Run the `$1` real-money test across **Bybit UID**, **TRC20**, **SBP**, and **NGN** before opening to customers.
