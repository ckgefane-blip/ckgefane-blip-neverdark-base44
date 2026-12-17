# NEXUS Package 14: NEXUS Weave (Research Track)

**Status:** Research Prototype Complete (**NOT FOR PRODUCTION**; disabled by default)

## 1. Goal
Evaluate multipath packet scheduling (Wi-Fi + Cellular simultaneously) and lightweight XOR Forward Error Correction (FEC) over `NEXUS/1.0.0` `SEQ_CONTEXT` (`0x4E5804`) to survive bursty packet loss without waiting for QUIC retransmission.

## 2. Design (`transport-manager/nexus/weave/`)
- **MinRTT Path Scheduler:** Selects the lowest-RTT healthy path (`PathMetric`) for latency-sensitive packets, or stripes across paths.
- **XOR FEC Block (`N` data packets + 1 parity packet):** Recovers any single lost packet in a block of `N` packets with zero retransmission delay (`1/N` bandwidth overhead).
- **Duplicate suppression:** Pairs with `shield.SeqDeduplicator` when striping redundant packets.
