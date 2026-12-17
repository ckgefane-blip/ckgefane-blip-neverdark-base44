# NEXUS Control Plane API Contract (v1 Extension)

All endpoints extend the existing Go control plane (`api.otsi.cc`) using its account-key / admin auth conventions.

| Endpoint | Method | Auth | Purpose |
|---|---|---|---|
| `/v1/nexus/devices/register` | `POST` | Account Key (active entitlement) | Submit device CSR (`pem`), slot ID -> returns 24h `deviceCertPem`, `caPem`, `assignedIp` (`/32`), `expiresAt` |
| `/v1/nexus/devices/renew` | `POST` | Account Key + Device Cert | Renew 24h cert at half-life (idempotent) |
| `/v1/nexus/devices/revoke` | `POST` | Account Key | Revoke a registered device slot; adds cert SHA-256 to revocation feed |
| `/v1/nexus/revocations` | `GET` | Gateway Token | Returns revoked cert SHA-256 list + `revokedBefore` timestamp (`<= 60s` poll) |
| `/v1/nexus/gateways/heartbeat` | `POST` | Gateway Token | Gateway reports live session count, CPU/mem, verified egress IP |
| `/v1/nodes` | `GET` | Account Key | Existing node objects gain `nexus` block: `gatewayCaPem`, `endpoints`, `supportedEngines` |
| `/v1/nexus/recipes` | `GET` | Public | Returns signed Recipe Pack JSON |
| `/v1/nexus/atlas` | `POST` | App Install Check | Accepts anonymous Recipe Atlas report |
