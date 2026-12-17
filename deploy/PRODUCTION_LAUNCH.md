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

## 4. Publish an Android release and announce it on Telegram

Upload the signed APKs and prepare the new release manifest with the increasing build
number and a versioned universal APK URL. Promote the manifest on the production host
with the release command:

```bash
python3 ~/otsi-vpn/telegram-release.py --publish /path/to/new-apk-release.json
```

The command publishes the manifest and starts the Telegram worker in the background.
The production cron job runs the same worker every minute as a fallback. The worker
checks the public build metadata and APK before posting to `@neverdark_vpn`. It records
the Telegram message ID and keeps previous manifests available if another release
goes live while Telegram is unavailable. Build 2069 was recorded as the starting
point when automation was enabled.

Run the script with `--verify` to check production metadata, APK availability and bot
posting permissions. If a Telegram send has an unknown outcome, inspect the channel
for that build. Use `--confirm-message MESSAGE_ID` if the post exists or
`--confirm-absent` if it does not. The worker can then resume queued announcements.
Release publication continues independently of Telegram.

## 5. Queue an approved Telegram campaign

On the production host, place the draft JSON and its matching PNG in a private
directory. Give each campaign a unique filename stem. Preview the caption and
review the image before queuing the approval digest shown by the preview.

```bash
python3 ~/otsi-vpn/telegram-campaign.py campaign.json
python3 ~/otsi-vpn/telegram-campaign.py campaign.json --enqueue APPROVAL_DIGEST
```

The production cron job checks the queue every minute. It sends the image and
caption as a single post to `@neverdark_vpn` and records the message ID. If
Telegram delivery is uncertain, the worker holds that campaign for review.
Check the channel and `~/otsi-vpn/telegram-campaign.log` to reconcile delivery.
