# IPsec Phase 2 - Design Overview & Architecture

**Document Version:** 1.0  
**Date:** January 17, 2026  
**Series:** Phase 2 Implementation Design (Part 1/7)  
**Related:** [Part 2: Map Lifecycle](PHASE2_DESIGN_2_MAP_LIFECYCLE.md) | [Part 3: Implementation](PHASE2_DESIGN_3_IMPLEMENTATION.md) | [Phase 1 Summary](IPSEC_PHASE1_COMPLETION_SUMMARY.md)

---

## Executive Summary

Phase 2 adds **eBPF fast-path bypass for ESP packets** to reduce kernel overhead and improve throughput by 20-30%. This document provides comprehensive production-ready implementation design based on Phase 1 completion and real-world deployment requirements.

### Key Design Principles

1. **Fail open, not closed** - Always XDP_PASS when uncertain, never DROP
2. **Kernel is authoritative** - eBPF is optimization layer, kernel XFRM is source of truth
3. **Graceful degradation** - Feature flag for instant enable/disable
4. **Zero data loss** - Archive statistics before SA deletion
5. **Production-first** - Memory leak prevention, edge case handling, monitoring

---

## Document Series Overview

This comprehensive design is split into 7 documents:

| Part | Document | Focus Area |
|------|----------|-----------|
| **1** | **PHASE2_DESIGN_1_OVERVIEW.md** (this) | Architecture, goals, technical approach |
| **2** | PHASE2_DESIGN_2_MAP_LIFECYCLE.md | eBPF map initialization, SA lifecycle, memory leaks |
| **3** | PHASE2_DESIGN_3_IMPLEMENTATION.md | Week-by-week tasks, code structure, deliverables |
| **4** | PHASE2_DESIGN_4_EDGE_CASES.md | Closed ESP cases, rekeying, SPI collisions |
| **5** | PHASE2_DESIGN_5_RELEASE.md | Feature flags, gradual rollout, rollback procedures |
| **6** | PHASE2_DESIGN_6_TESTING.md | Unit tests, integration tests, CICD validation |
| **7** | PHASE2_DESIGN_7_MONITORING.md | Metrics, alerts, dashboards, operations runbook |

---

## Phase 2 Goals

### Primary Objective
**Add eBPF fast-path bypass for ESP packets to reduce kernel overhead**

### Specific Deliverables
1. ✅ **ESP packet detection** in XDP/TC entry point
2. ✅ **SA lookup** via eBPF hash map (SPI-indexed)
3. ✅ **XFRM SA synchronization** from kernel → eBPF maps
4. ✅ **Fast-path bypass** for established SAs (redirect to kernel XFRM)
5. ✅ **Statistics collection** (bytes, packets per SA)
6. ✅ **CICD validation** with performance benchmarks

### Non-Goals (Deferred to Phase 3)
- ❌ User-space crypto (AES-GCM, etc.)
- ❌ Hardware offload plugins (QAT, DPAA2)
- ❌ Full inline ESP decryption in eBPF

### Performance Targets
- **Throughput:** 10 Gbps → **12-13 Gbps** (+20-30%)
- **Latency:** 50µs → **40µs** (-20%)
- **CPU:** 80% → **65%** (-19%)

---

## Revision from Original Phase 2 Plan

### What Changed?

**Original Plan (IPSEC_OFFLOAD_IMPLEMENTATION_PLAN.md):**
- User-space crypto plugins
- Per-tunnel eBPF programs
- Inline ESP decryption in Phase 2

**Revised Plan (This Design):**
- Focus on SA lookup + bypass only
- Single eBPF program for all tunnels
- Defer inline crypto to Phase 3

### Why?

1. **eBPF instruction limit** - AES-GCM too complex for verifier
2. **Kernel XFRM works well** - Hardware offload already available
3. **VTI integration** - Most deployments use VTI (requires kernel routing)
4. **Reduced risk** - SA lookup is low-risk, high-value improvement
5. **Phase 1 insights** - Real strongSwan integration patterns observed

---

## Technical Architecture

### High-Level Packet Flow

```
┌─────────────────────────────────────────────────────────────┐
│                    Packet Flow (XDP/TC)                     │
└─────────────────────────────────────────────────────────────┘

1. Packet arrives → XDP program (llb_kern_entry.c)
   ↓
2. Check IP protocol
   if (iph->protocol == IPPROTO_ESP) {  // 50
       goto esp_fast_path;
   }
   ↓
3. Extract SPI from ESP header (4 bytes after IP header)
   struct esp_hdr {
       __u32 spi;      // Security Parameter Index
       __u32 seq;      // Sequence Number
       __u8  iv[...];  // Initialization Vector
   };
   ↓
4. Lookup SA in ipsec_sa_map (BPF_MAP_TYPE_HASH)
   struct ipsec_sa_key key = { .spi = spi };
   sa = bpf_map_lookup_elem(&ipsec_sa_map, &key);
   ↓
5. Decision Logic:
   ┌─────────────────────────────────────────────────┐
   │ SA not found → XDP_PASS to kernel              │
   │ SA state == REKEYING → XDP_PASS                │
   │ SA state == EXPIRED → XDP_PASS                 │
   │ SA state == ESTABLISHED → Fast-path ✓          │
   └─────────────────────────────────────────────────┘
   ↓
6. Fast-path processing (Phase 2 scope):
   a) Set skb mark = sa->mark (VTI routing hint)
   b) Update per-SA statistics (packets, bytes)
   c) Pass to kernel XFRM (XDP_PASS)
   d) Kernel decrypts ESP → routes via VTI
   ↓
7. Continue to existing loxilb pipeline:
   Connection Tracking (CT) → NAT → Load Balancing → Forward
```

### Why Not Inline Crypto in Phase 2?

**Phase 2: SA Lookup + Bypass**
```
Packet → eBPF SA lookup → Set mark → XDP_PASS → Kernel XFRM decrypt
Benefit: Skip eBPF connection tracking overhead (~20-30% faster)
Risk: Low (just map lookup + metadata)
```

**Phase 3: Inline Decryption (Future)**
```
Packet → eBPF SA lookup → eBPF AES-GCM decrypt → Inner packet → CT/NAT/LB
Benefit: Full kernel bypass (~10x faster)
Risk: High (complex crypto, eBPF limits, anti-replay)
```

**Phase 2 Advantages:**
- ✅ Simple implementation (2-3 weeks)
- ✅ Low risk (no crypto bugs)
- ✅ Kernel XFRM handles edge cases
- ✅ Hardware offload still available
- ✅ VTI integration works naturally

---

## Architecture Diagrams

### Component Interaction

```
┌─────────────────────────────────────────────────────────────┐
│                     Control Plane (Go)                      │
├─────────────────────────────────────────────────────────────┤
│                                                             │
│  ┌──────────────┐      ┌──────────────┐                   │
│  │ IPsec Handler│      │ XFRM Monitor │                   │
│  │  (ipsec.go)  │      │(ipsec_xfrm.go)│                   │
│  └──────┬───────┘      └──────┬───────┘                   │
│         │                     │                            │
│         │ REST API            │ Netlink Events             │
│         │                     │                            │
│  ┌──────▼──────────────────────▼───────┐                  │
│  │    strongSwan Configuration         │                  │
│  │    /etc/swanctl/conf.d/*.conf       │                  │
│  └─────────────┬───────────────────────┘                  │
│                │                                           │
└────────────────┼───────────────────────────────────────────┘
                 │
                 │ IKE Negotiation
                 │
┌────────────────▼───────────────────────────────────────────┐
│                   Kernel Space                             │
├────────────────────────────────────────────────────────────┤
│                                                            │
│  ┌──────────────┐      ┌──────────────┐                  │
│  │  strongSwan  │      │  XFRM Stack  │                  │
│  │  IKE Daemon  │─────▶│  (Kernel)    │                  │
│  └──────────────┘      └──────┬───────┘                  │
│                               │                           │
│                               │ SA Created/Deleted        │
│                               │ (Netlink)                 │
│  ┌────────────────────────────▼─────────┐                │
│  │      XFRM SA Database (Kernel)       │                │
│  │   - SPI, Encryption Keys, Lifetime   │                │
│  │   - Source/Dest IP, Replay Window    │                │
│  └──────────────┬───────────────────────┘                │
│                 │                                         │
│                 │ Sync                                    │
│                 │                                         │
│  ┌──────────────▼──────────────────────┐                 │
│  │       eBPF Maps (Phase 2)           │                 │
│  │  ┌──────────────────────────────┐   │                 │
│  │  │  ipsec_sa_map (HASH)         │   │                 │
│  │  │  Key: SPI                    │   │                 │
│  │  │  Value: SA metadata          │   │                 │
│  │  └──────────────────────────────┘   │                 │
│  │  ┌──────────────────────────────┐   │                 │
│  │  │  ipsec_stats_map (PERCPU)    │   │                 │
│  │  │  Key: SPI                    │   │                 │
│  │  │  Value: Packets, bytes       │   │                 │
│  │  └──────────────────────────────┘   │                 │
│  └─────────────────────────────────────┘                 │
│                                                           │
└────────────────────────────────────────────────────────────┘
                 │
                 │ ESP Packets
                 │
┌────────────────▼───────────────────────────────────────────┐
│                   Data Plane (eBPF/XDP)                    │
├────────────────────────────────────────────────────────────┤
│                                                            │
│  ┌────────────────────────────────────────┐               │
│  │  llb_kern_entry.c (XDP Entry Point)    │               │
│  │                                        │               │
│  │  if (proto == ESP) {                   │               │
│  │      spi = extract_spi(packet);        │               │
│  │      sa = lookup_map(spi);             │               │
│  │                                        │               │
│  │      if (sa && sa->state == OK) {      │               │
│  │          skb->mark = sa->mark;         │◀── Phase 2   │
│  │          update_stats(sa);             │               │
│  │          return XDP_PASS;  ───────┐    │               │
│  │      }                            │    │               │
│  │      return XDP_PASS;  ───────────┤    │               │
│  │  }                                │    │               │
│  └────────────────────────────────────┘   │               │
│                                       │                   │
└───────────────────────────────────────┼───────────────────┘
                                        │
                                        │ Pass to Kernel
                                        │
┌───────────────────────────────────────▼───────────────────┐
│              Kernel Network Stack                         │
│  ┌────────────────────────────────────────┐               │
│  │  XFRM Input Processing                 │               │
│  │  1. ESP decryption (AES-GCM)           │               │
│  │  2. Anti-replay check                  │               │
│  │  3. Remove ESP header/trailer          │               │
│  │  4. Route inner packet via VTI         │               │
│  │     (using skb->mark from eBPF)        │               │
│  └────────────────────────────────────────┘               │
│                         │                                 │
└─────────────────────────┼─────────────────────────────────┘
                          │
                          │ Decrypted Packet
                          │
┌─────────────────────────▼─────────────────────────────────┐
│              loxilb Load Balancing                        │
│  ┌────────────────────────────────────────┐               │
│  │  Connection Tracking → NAT → Forward   │               │
│  └────────────────────────────────────────┘               │
└────────────────────────────────────────────────────────────┘
```

### Data Structures

```c
// eBPF Map Key (SPI-indexed)
typedef struct ipsec_sa_key {
  __u32 spi;              // Security Parameter Index
} __attribute__((packed)) ipsec_sa_key_t;

// eBPF Map Value (SA Metadata)
typedef struct ipsec_sa_dat {
  __u32 tunnel_id;        // Internal tunnel ID
  __u32 mark;             // VTI mark (e.g., 100 for vti100)
  __u8  direction;        // 0 = inbound, 1 = outbound
  __u8  state;            // 0 = established, 1 = rekeying, 2 = expired
  __u8  encryption;       // Algorithm ID
  __u8  reserved;
  __u32 lifetime_hard;    // Hard lifetime (seconds)
  __u64 installed_time;   // ktime_get_ns() when SA installed
  __be32 src_ip;          // Local IP
  __be32 dst_ip;          // Remote IP
  __u16 src_port;         // UDP encap (4500) or 0
  __u16 dst_port;
  __u32 seq_num;          // Expected sequence number
  __u32 replay_window;    // Replay window size
} __attribute__((packed)) ipsec_sa_dat_t;

// Statistics (per-CPU for performance)
typedef struct ipsec_stats_dat {
  __u64 packets_in;
  __u64 packets_out;
  __u64 bytes_in;
  __u64 bytes_out;
  __u64 replay_errors;
  __u64 integrity_errors;
  __u64 seq_overflows;
  __u64 last_updated;     // ktime_get_ns()
} __attribute__((packed)) ipsec_stats_dat_t;
```

---

## Key Design Decisions

### Decision 1: XDP_PASS for All Unknown Cases

**Rationale:**
- SA not found? → XDP_PASS (could be IKE negotiation)
- SA expired? → XDP_PASS (kernel will send ICMP)
- SA rekeying? → XDP_PASS (kernel handles overlap)

**Result:**
- Zero packet loss during edge cases
- Kernel XFRM is fail-safe
- eBPF is pure optimization layer

---

### Decision 2: No Inline Crypto in Phase 2

**Rationale:**
- eBPF instruction limit (~4096 instructions)
- AES-GCM requires 10,000+ instructions
- Anti-replay window complex in eBPF
- Kernel XFRM already has hardware offload

**Result:**
- Phase 2: 20-30% improvement (lower risk)
- Phase 3: 10x improvement (higher complexity)

---

### Decision 3: VTI Mark-Based Routing

**Rationale:**
- VTI most common in production (Kubernetes, telco)
- Kernel routing policy requires mark
- eBPF sets mark → kernel routes via correct VTI

**Code:**
```c
// eBPF sets mark
xf->pm.dp_mark = sa->mark;  // e.g., 100

// Kernel routing rule (configured by loxilb)
// ip rule add fwmark 100 table 100
// ip route add default dev vti100 table 100
```

**Result:**
- Seamless VTI integration
- No changes to existing deployments
- Mark persistence across stack

---

### Decision 4: Periodic Map Audit

**Rationale:**
- Netlink events can be missed (overload, timing)
- SAs deleted in kernel → orphaned in eBPF
- Long-running instances risk memory leaks

**Solution:**
- Audit every 5 minutes
- Compare eBPF map vs. kernel XFRM
- Remove orphaned entries automatically

**Result:**
- Guaranteed memory leak prevention
- Self-healing system
- Production-grade reliability

---

## File Organization

### New Files (Phase 2)

```
loxilb-enterprise/
├── loxilb-ebpf/
│   ├── common/
│   │   └── llb_dpapi.h              [MODIFIED] +150 lines
│   └── kernel/
│       ├── llb_kern_cdefs.h         [MODIFIED] +50 lines
│       ├── llb_kern_entry.c         [MODIFIED] +20 lines
│       └── llb_kern_ipsec.c         [NEW] ~300 lines
├── pkg/loxinet/
│   ├── ipsec_xfrm.go                [NEW] ~600 lines
│   └── dpebpf_linux.go              [MODIFIED] +200 lines
├── common/
│   └── common.go                    [MODIFIED] +100 lines
└── cicd/secgw1/
    └── validation-phase2.sh         [NEW] ~400 lines
```

### Code Distribution

| Component | Lines | Language | Purpose |
|-----------|-------|----------|---------|
| eBPF data structures | 150 | C | Map definitions, SA structs |
| eBPF fast-path | 300 | C | ESP detection, SA lookup |
| XFRM monitor | 600 | Go | Netlink events, sync logic |
| CGO bindings | 200 | Go | eBPF map operations |
| CICD tests | 400 | Bash | Validation, benchmarks |
| **Total** | **1,650** | | |

---

## Implementation Timeline

### 6-Week Plan

```
Week 1-2: eBPF Data Structures
- Define SA map schema (llb_dpapi.h)
- Declare eBPF maps (llb_kern_cdefs.h)
- Verify compilation

Week 3-4: eBPF Fast-Path
- ESP packet detection (llb_kern_entry.c)
- SA lookup logic (llb_kern_ipsec.c)
- Statistics update

Week 5: Control Plane Integration
- XFRM netlink monitoring (ipsec_xfrm.go)
- SA synchronization with retry logic
- CGO map operations (dpebpf_linux.go)
- Periodic map audit

Week 6: Testing and Validation
- Extend CICD tests (secgw1/)
- Performance benchmarking
- Production readiness checklist
```

**Details:** See [Part 3: Implementation](PHASE2_DESIGN_3_IMPLEMENTATION.md)

---

## Success Criteria

### Functional Requirements
- ✅ All existing Phase 1 tunnels work with eBPF offload
- ✅ SA synchronization < 100ms lag (kernel → eBPF)
- ✅ Zero packet loss during rekeying
- ✅ Graceful fallback if eBPF map full
- ✅ Statistics match kernel XFRM counters (±1%)

### Performance Requirements
- ✅ Throughput: +20% minimum (10 Gbps → 12 Gbps)
- ✅ Latency: P50 < 45µs, P99 < 100µs
- ✅ CPU: -15% minimum (80% → 68%)
- ✅ Memory: Stable over 7 days (no leaks)

### Operational Requirements
- ✅ Feature flag enable/disable without restart
- ✅ Rollback in < 5 seconds (API call)
- ✅ Monitoring metrics available (Prometheus)
- ✅ CICD tests pass (100% success rate)

---

## Risk Assessment

### High Risk
- **XFRM netlink sync lag** → Mitigation: XDP_PASS fallback
- **eBPF map capacity** → Mitigation: Periodic audit, alerts

### Medium Risk
- **Kernel version compatibility** → Mitigation: Test on Ubuntu 20.04/22.04
- **VTI mark conflicts** → Mitigation: Validate in CICD

### Low Risk
- **Performance regression** → Mitigation: Feature flag instant rollback
- **Memory leaks** → Mitigation: Periodic audit, 7-day soak test

---

## Next Steps

1. **Read Part 2:** [eBPF Map Lifecycle Management](PHASE2_DESIGN_2_MAP_LIFECYCLE.md)
2. **Read Part 3:** [Week-by-Week Implementation Plan](PHASE2_DESIGN_3_IMPLEMENTATION.md)
3. **Review Phase 1:** [Phase 1 Completion Summary](IPSEC_PHASE1_COMPLETION_SUMMARY.md)
4. **Check CICD:** `cicd/secgw1/` existing tests

---

## References

- **Phase 1 Summary:** [IPSEC_PHASE1_COMPLETION_SUMMARY.md](IPSEC_PHASE1_COMPLETION_SUMMARY.md)
- **Original Plan:** [IPSEC_OFFLOAD_IMPLEMENTATION_PLAN.md](IPSEC_OFFLOAD_IMPLEMENTATION_PLAN.md)
- **Lessons Learned:** [IPSEC_IMPLEMENTATION_LESSONS_LEARNED.md](IPSEC_IMPLEMENTATION_LESSONS_LEARNED.md)
- **Architecture:** [IPSEC_OFFLOAD_ARCHITECTURE.md](IPSEC_OFFLOAD_ARCHITECTURE.md)
- **loxilb eBPF Guide:** `loxilb-ebpf/README.md`
- **strongSwan Docs:** https://docs.strongswan.org/

---

**Document Status:** ✅ Production-ready design  
**Approval Required:** Architecture team, Security team  
**Estimated Duration:** 6 weeks  
**Risk Level:** Low-Medium (with fallback mechanisms)
