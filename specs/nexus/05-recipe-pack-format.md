# NEXUS Recipe Pack & Lifeline Format

## 1. Signed Recipe Pack JSON
```json
{
  "packId": "pack-2026-12-07-01",
  "version": 1,
  "issuedAt": "2026-12-07T00:00:00Z",
  "expiresAt": "2026-12-14T00:00:00Z",
  "recipes": [
    {
      "id": "sg-h3-primary",
      "engine": "nexus-h3",
      "gateways": ["153.79.248.191"],
      "port": 443,
      "tlsProfile": "nexus-1.0-pq",
      "hostnames": ["edge.otsi.cc"],
      "relayOption": "none",
      "timing": {"raceDelayMs": 250, "dialTimeoutMs": 4000, "verifyTimeoutMs": 5000},
      "priority": 100,
      "networkFilters": ["*"]
    }
  ],
  "signature": "<base64 Ed25519 over canonical JSON without signature>"
}
```
- **Trust rule:** Unsigned, expired, or unknown-key packs are rejected. Pinned Ed25519 public key ships inside the app.

## 2. Lifeline Channels (Ordered)
1. Cached verified pack on device
2. Alternate API domains
3. Signed pack on content network / CDN
4. Existing Telegram bot delivery (`@neverdark_vpn_bot`)
5. Email / manual link
6. Signed bootstrap pack inside APK

## 3. Lifeline Share
- Export/import via QR code or `.ndpack` JSON file; import enforces Ed25519 signature + `expiresAt > now`.
