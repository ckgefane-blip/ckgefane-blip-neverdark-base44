# NEXUS Error Codes & Timeouts

## Error Taxonomy
| Code | Meaning | User-Facing Action |
|---|---|---|
| `NX101` / `E101` | Unsupported protocol major version | Update app |
| `NX102` / `E102` | TLS 1.3 / hybrid KEX negotiation failed (downgrade rejected) | Switch carrier / network |
| `NX201` / `E200` | Handshake or route verification timeout | Automatic fallback to H2 / Xray-core |
| `NX301` / `E301` | Entitlement expired or unpaid (`402`) | Choose plan |
| `NX302` / `E302` | Device certificate revoked or slot removed | Re-register device |
| `NX401` / `E400` | Tunnel packet / capsule malformed or MTU violation | Reconnect |
| `NX501` / `E500` | DNS or IPv6 leak check failed during Verifying | Kill-switch hold + re-route |
| `NX601` / `E600` | OS VPN permission denied or TUN creation failed | Grant VPN permission |

## Standard Timeouts
- QUIC Dial + TLS 1.3 handshake: `4000 ms`
- HTTP/2 race delay after QUIC start: `250 ms`
- End-to-end Verifying (DNS + IPv6 + egress): `5000 ms`
- Gateway revocation sync interval: `<= 60 s` (hard fail if control plane unreachable past cert expiry)
- Idle session keepalive (`SESSION_STATUS`): `25 s`
