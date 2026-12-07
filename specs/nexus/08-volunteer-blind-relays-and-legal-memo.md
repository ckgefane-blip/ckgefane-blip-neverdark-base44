# NEXUS Package 12: Volunteer Blind Relays — Architecture & Legal Memo

**Status:** Design + Prototype Complete; **HUMAN-GATED** (Legal review required before enabling)

## 1. Threat Model & Blindness Guarantee
- A volunteer relay **never** acts as an internet exit node.
- It only forwards opaque, end-to-end encrypted NEXUS traffic to **explicitly allowlisted NEVERDARK exit gateways**.
- Outer hop (client <-> relay): TLS 1.3 (`X25519MLKEM768`) or authenticated relay session.
- Inner tunnel (client <-> exit gateway): full NEXUS mTLS 1.3 (`X25519MLKEM768`) + CONNECT-IP.
- The volunteer relay cannot read plaintext payloads, cannot see destination IPs/domains, and cannot spoof a gateway.

## 2. Abuse & Liability Containment
- Strict gateway allowlist: packets/streams addressed to any non-allowlisted IP:port are dropped immediately.
- Bandwidth/rate caps and per-session byte counters (no destination logging).
- Opt-in only; disabled by default.

## 3. Human-Gated Legal Checklist
- [ ] **HUMAN-GATED:** Legal review of volunteer relay operator terms & ISP acceptable-use policies per jurisdiction.
- [ ] **HUMAN-GATED:** Consumer disclosure & opt-in consent wording.
