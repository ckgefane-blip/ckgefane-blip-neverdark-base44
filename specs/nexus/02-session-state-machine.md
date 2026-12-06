# NEXUS Session State Machine

## States
1. `Disconnected` — No TUN active, no carrier open, OS routes normal.
2. `Preparing` — Opening TUN, loading Recipe Pack & device certificate, validating local clock/entitlement cache.
3. `Authenticating` — Completing TLS 1.3 (`X25519MLKEM768` where supported, 0-RTT disabled) + mTLS client cert handshake + `NEXUS/1.0.0` negotiation.
4. `Verifying` — Tunnel up, routes installed, verifying DNS path, IPv6 handling, and egress IP before reporting Connected.
5. `Connected` — Proof of Protection valid; user traffic protected.
6. `Recovering` / `Migrating` — Network change or carrier degradation detected; kill-switch / TUN holds traffic (zero leak) while migrating or racing fallback carrier.
7. `Reconnected` — New carrier/path verified; Proof of Protection refreshed.
8. `Blocked` — Revoked/expired certificate, kill-switch lockdown, or all engines exhausted without unprotected fallback.

## Timeouts & Recovery Actions
| Transition | Timeout | Recovery Action |
|---|---|---|
| `Preparing` -> `Authenticating` | `2s` | If cert missing/expired -> refresh CSR from control plane; if offline -> `Blocked` |
| `Authenticating` -> `Verifying` | `4s` (QUIC), `4s` (H2) | Start H2 fallback 250ms after QUIC; if both fail -> Xray-core recipe or `Blocked` |
| `Verifying` -> `Connected` | `5s` | If DNS/IPv6/egress check fails -> mark route broken, try next candidate |
| `Connected` -> `Recovering` | `3` missed probes or OS network callback | Hold TUN (no leak), migrate QUIC or redial H2 |
| `Recovering` -> `Reconnected` | `15s` max window | If exceeded -> escalate down Engine Ladder; if all fail -> `Blocked` |
| Gateway `DRAIN` received | `grace_seconds` (max `60s`) | Pre-warm replacement gateway before closing drained session |
