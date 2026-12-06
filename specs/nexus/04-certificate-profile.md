# NEXUS Certificate & TLS Profile

## 1. TLS 1.3 & Hybrid Key Exchange
- **Minimum & Only TLS Version:** TLS 1.3 (`tls.VersionTLS13`).
- **0-RTT / Early Data:** **Disabled** (`Allow0RTT: false` on QUIC).
- **Key Exchange:** Require `X25519MLKEM768` (`tls.X25519MLKEM768`, supported in Go 1.24+) where available, with `X25519` recorded if an endpoint lacks PQ support; reject silent downgrade below agreed `CurvePreferences`.
- **AEAD Suites:** Standard TLS 1.3 (`TLS_AES_128_GCM_SHA256`, `TLS_AES_256_GCM_SHA384`, `TLS_CHACHA20_POLY1305_SHA256`).

## 2. Device Identity & CSR
- **Key Generation:** Generated on-device inside Android Keystore (hardware-backed StrongBox/TEE where available) or Windows CNG/TPM. Private keys **never** leave the device.
- **Key Type:** ECDSA P-256 (`SHA256withECDSA`).
- **Certificate Lifetime:** **24 hours** (`NotAfter - NotBefore = 24h`).
- **Renewal:** Triggered automatically at half-life (**12 hours** remaining) via `/v1/nexus/devices/renew`.
- **Gateway Verification:** mTLS verifies client cert against the Control Plane Device CA AND checks the gateway revocation list (`<= 60s` freshness). Expired or revoked certs are rejected immediately.
