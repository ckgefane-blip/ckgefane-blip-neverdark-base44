# NEXUS Package 13: NeverDark Promise & Public Reliability Ledger

**Status:** Code & Spec Complete; **HUMAN-GATED** (Finance & consumer-terms legal review required before public launch)

## 1. Public Reliability Ledger (`GET /v1/nexus/ledger`)
- Publishes aggregate region availability, verified probe pass rate, and median connect time.
- Contains **zero** user PII, account keys, or client IP addresses.

## 2. NeverDark Promise SLO & Credit Policy
- **Target SLO:** `>= 99.0%` verified gateway availability per 24h window.
- **Trigger:** If verified availability in a customer's selected region drops below `99.0%` for a billing day, `EvaluatePromiseCredit` computes automatic `+1` day entitlement extension (capped and gated by finance-approved rules).

## 3. Human-Gated Release Checklist
- [ ] **HUMAN-GATED:** Finance review of credit liability caps and unit economics.
- [ ] **HUMAN-GATED:** Legal review of consumer Terms of Service for the NeverDark Promise.
