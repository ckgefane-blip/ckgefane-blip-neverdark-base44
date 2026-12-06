# Package 4 Completion Report: Backend Control Plane

**Date:** 2026-12-07
**Status:** **Done (lab-grade; see limitations)**

## Summary

Extended the existing NEVERDARK backend (single subscription authority, no second service) with NEXUS endpoints, all behind `NEXUS_ENABLED` (default off).

## Endpoints (`backend/nexus_control.go`)
- `POST /v1/nexus/devices/register` and `/renew`: Account Key + active entitlement; validates the CSR (signature, Ed25519/ECDSA key), issues a 24 h client-auth certificate from the NEXUS Device CA, and returns `deviceCertPem`, `caPem`, `assignedIp`, `certSha256`, `expiresAt`. The device private key never leaves the device. Renew keeps the same `assignedIp`.
- `POST /v1/nexus/devices/revoke`: account key or admin secret; adds the certificate SHA-256 to the revocation feed.
- `GET /v1/nexus/revocations`: gateway token or admin secret; returns `revoked_sha256` (the format the gateway `PollHTTP` already consumes).
- `POST /v1/nexus/gateways/heartbeat`: gateway token; stores gateway status including `labOnly`.
- `GET /v1/nodes`: now also returns `nexusEnabled`, `nexusCaPem`, `nexusGateways`. Existing `nodes` field is unchanged.

## Tests
- `go test -count=1 ./...` in `backend`: **PASS** (4.894 s), including `TestNexusControlLifecycle` (register, cert chain verify, ~24 h TTL, renew keeps IP, revoke, gateway-token enforcement returns 401 without token, heartbeat, `/v1/nodes` shows `nexusEnabled=false` by default).

## Known limitations (not hidden)
- The NEXUS Device CA is generated on first use in the data directory (`nexus_ca.crt`/`nexus_ca.key`, key mode 0600). Not yet backed by an HSM/KMS. **Production CA key custody needs an owner decision.**
- Slots, revocations and gateway state are in memory only; they are lost on backend restart (certificates expire within 24 h, so devices re-register, but revocations would be lost). Persistence is needed before production use.
- The tunnel IP pool in the backend (`10.99.0.0/16`) is a placeholder and is not yet reconciled with the gateway pool (`-pool`). Reconcile in Package 5/6.
- Not deployed to `api.otsi.cc`. No production change was made.

## Rollback
Leave `NEXUS_ENABLED` unset. Remove `registerNexusControlV1` call in `server.go` to drop the routes.
