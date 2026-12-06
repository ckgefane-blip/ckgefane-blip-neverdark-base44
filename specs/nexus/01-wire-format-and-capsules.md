# NEXUS/1.0.0 Wire Format & Capsules Specification

## 1. Protocol Versioning
- **Protocol Identifier:** `NEXUS/1.0.0` (ALPN / HTTP Header `X-Nexus-Version: 1.0.0`).
- **Rule:** Unknown major versions (`!= 1`) MUST be rejected immediately with HTTP `426 Upgrade Required` / `E101`. Minor features are negotiated via authenticated capsule exchange after mTLS handshake.

## 2. Tunnel Carrier
- **Primary:** CONNECT-IP (RFC 9484) over HTTP/3 (QUIC), unreliable HTTP Datagrams (RFC 9297), 0-RTT disabled.
- **Fallback:** CONNECT-IP over HTTP/2 (TLS 1.3 over TCP/443), length-prefixed IP packets on the CONNECT stream, same mTLS.

## 3. Capsule Framing (RFC 9297 / RFC 9484)
Every capsule is encoded as:
```
Capsule {
  Type (varint, 1-8 bytes),
  Length (varint, 1-8 bytes),
  Value (Length bytes)
}
```
Max single capsule payload length: **4096 bytes** (reject larger with `PROTOCOL_ERROR`).

### Assigned Extension Capsule Types (Private Use Range `0x4E5800`+)
| Name | Capsule Type | Max Value Len | Direction | Purpose |
|---|---|---|---|---|
| `PATH_POLICY` | `0x4E5801` | 256 bytes | Gateway -> Client | MTU, allowed routes, IPv6 policy (`block` / `tunnel`) |
| `SESSION_STATUS` | `0x4E5802` | 128 bytes | Bidirectional | Keepalive, RTT hint, degraded/healthy carrier status |
| `DRAIN` | `0x4E5803` | 64 bytes | Gateway -> Client | Planned maintenance drain with `grace_seconds` (uint16 BE) |
| `SEQ_CONTEXT` | `0x4E5804` | 32 bytes | Bidirectional | Negotiated sequenced-packet context ID + window size for dedup |

### Byte Layouts
1. **`PATH_POLICY` (`0x4E5801`):**
   - `flags` (`uint8`): bit 0 = `ipv6_tunnel` (`0` = block IPv6, `1` = tunnel IPv6)
   - `mtu` (`uint16 BE`): must be `>= 1280` and `<= 1500`
   - `reserved` (`uint8`): `0x00`
2. **`SESSION_STATUS` (`0x4E5802`):**
   - `state_code` (`uint8`): `1=healthy`, `2=degraded`, `3=revoking`
   - `rx_bps_hint` (`uint32 BE`)
3. **`DRAIN` (`0x4E5803`):**
   - `grace_seconds` (`uint16 BE`): seconds before gateway closes session (`0` = immediate)
   - `reason_len` (`uint8`) + UTF-8 reason (`reason_len <= 61`)
4. **`SEQ_CONTEXT` (`0x4E5804`):**
   - `context_id` (`uint32 BE`)
   - `window_size` (`uint16 BE`, default `256`)

## 4. Test Vectors (Hex)
- **Vector 1 — `PATH_POLICY` (MTU 1380, IPv6 blocked):**
  - Type `0x4E5801` (4-byte QUIC varint `804E5801`), Length `0x04`, Value `00 05 64 00`
  - Hex: `804e58010400056400`
- **Vector 2 — `DRAIN` (grace 30s, reason `"maint"`):**
  - Type `0x4E5803` (4-byte QUIC varint `804E5803`), Length `0x08`, Value `00 1E 05 6D 61 69 6E 74`
  - Hex: `804e580308001e056d61696e74`
- **Vector 3 — `SEQ_CONTEXT` (context `1`, window `256`):**
  - Type `0x4E5804` (4-byte QUIC varint `804E5804`), Length `0x06`, Value `00 00 00 01 01 00`
  - Hex: `804e580406000000010100`
