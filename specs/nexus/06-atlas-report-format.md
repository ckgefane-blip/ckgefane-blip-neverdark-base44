# NEXUS Recipe Atlas Report Format

## 1. Client Report Schema (Strictly Anonymous)
```json
{
  "asn": 25159,
  "country": "RU",
  "recipeId": "sg-h3-primary",
  "outcome": "connected",
  "connectMs": 640,
  "throughputClass": "high",
  "hourBucket": "2026-12-07T01:00:00Z"
}
```
- **Forbidden fields:** Account key, device ID, client IP, destination hosts/IPs, DNS queries.
- **Privacy controls:** Opt-out toggle in Settings (`Atlas reporting`); server ignores cohorts with `< 20` distinct installs, enforces rate limits, and cross-checks with server-side probes.
