# N2 Interface IPsec Offload - Overview

**Document Version:** 1.0  
**Date:** 2026-01-16  
**Status:** Design Phase  
**Priority:** P0 (Critical for 5G/6G Mobile Secure Gateway)  
**Related:** [Architecture](IPSEC_OFFLOAD_ARCHITECTURE.md) | [Implementation Plan](IPSEC_OFFLOAD_IMPLEMENTATION_PLAN.md) | [API Spec](IPSEC_OFFLOAD_API.md) | [Deployment](IPSEC_DEPLOYMENT_PROCESS.md)

---

## Executive Summary

This document outlines the design for implementing high-performance IPsec offload for LoxiLB's N2 Interface to support 5G/6G Mobile Secure Gateway deployments. The goal is to move IPsec processing from the kernel XFRM stack to an eBPF fast-path, achieving 10x throughput improvement and sub-10µs latency.

### Problem Statement

**Current Bottlenecks:**
- IPsec processing in kernel XFRM stack creates performance bottleneck
- 5G N2 interface requires sub-10ms latency for NGAP signaling over SCTP
- Current strongSwan integration has ~50µs overhead per packet
- Configuration complexity with manual VTI setup and routing
- Cannot leverage hardware crypto offload efficiently

**Business Impact:**
- Cannot meet 5G carrier-grade performance requirements
- Higher infrastructure costs due to inefficiency
- Complex deployment procedures reduce market adoption
- Missing competitive advantage in telco market

### Solution Overview

We will implement **Option B: Kernel IPsec with eBPF Bypass** as the initial approach:

```
┌─────────────────────────────────────────────────────────┐
│                    5G gNodeB/RAN                        │
└────────────────────┬────────────────────────────────────┘
                     │ N2 Interface (SCTP/NGAP)
                     │ IPsec ESP Encrypted
                     ▼
┌─────────────────────────────────────────────────────────┐
│                  LoxiLB XDP Layer                       │
│  ┌───────────────────────────────────────────────────┐  │
│  │ 1. ESP Packet Detection (XDP)                     │  │
│  │    - Check IP protocol == 50 (ESP)                │  │
│  │    - Lookup Security Association (SA)             │  │
│  │    - Decision: Fast-path or Kernel                │  │
│  └───────────────┬───────────────────────────────────┘  │
│                  │                                      │
│     ┌────────────┴──────────────┐                       │
│     ▼                            ▼                      │
│  ┌──────────────────┐    ┌──────────────────┐           │
│  │ Fast-Path (eBPF) │    │ Kernel XFRM      │           │
│  │ Established SAs  │    │ New SAs/Control  │           │
│  │ - Decrypt inline │    │ - Full IKE/ESP   │           │
│  │ - Hardware offld │    │ - strongSwan     │           │
│  └────────┬─────────┘    └────────┬─────────┘           │
│           │                       │                     │
│           └───────┬───────────────┘                     │
│                   ▼                                     │
│  ┌─────────────────────────────────────────────────┐    │
│  │ 2. Decrypted SCTP/NGAP Processing               │    │
│  │    - SCTP load balancing                        │    │
│  │    - NGAP message inspection (future)           │    │
│  └─────────────────────────────────────────────────┘    │
└─────────────────────────────────────────────────────────┘
                     │
                     ▼
┌─────────────────────────────────────────────────────────┐
│              AMF Pool (Backend Servers)                 │
└─────────────────────────────────────────────────────────┘
```

### Key Design Decisions

1. **Hybrid Approach (Option B):**
   - Keep strongSwan for IKE negotiation and SA setup (control plane)
   - Implement eBPF fast-path for established SAs (data plane)
   - Gradual migration: Start with bypass, evolve to full inline crypto

2. **Performance Targets:**
   - 10x throughput improvement (10 Gbps → 100 Gbps)
   - Sub-10µs latency for ESP processing
   - Support 100K concurrent SAs
   - Zero packet loss during SA rekey

3. **Hardware Offload Strategy:**
   - Phase 1: CPU-based eBPF crypto (AES-NI, AVX-512)
   - Phase 2: Intel QAT offload (PCIe accelerator)
   - Phase 3: NXP DPAA2 support (ARM platforms)
   - Phase 4: SmartNIC offload (future)

4. **Backward Compatibility:**
   - Existing strongSwan configurations remain functional
   - Automatic detection and fast-path activation
   - Fallback to kernel XFRM if eBPF unavailable

### Success Metrics

| Metric | Current (Kernel XFRM) | Target (eBPF Bypass) | Measurement Method |
|--------|----------------------|----------------------|-------------------|
| **Throughput** | 10 Gbps | 100 Gbps | iperf3 over IPsec |
| **Latency (P50)** | 50 µs | 5 µs | BPF histogram |
| **Latency (P99)** | 200 µs | 15 µs | BPF histogram |
| **CPU Utilization** | 80% @ 10Gbps | 40% @ 100Gbps | mpstat |
| **SAs Supported** | 10K | 100K | SA map capacity |
| **Rekey Packet Loss** | 5-10 packets | 0 packets | tcpdump analysis |
| **Config Complexity** | 50+ lines | 10 lines | LOC comparison |

### Out of Scope (Future Work)

- Full inline crypto in XDP (Option A) - deferred to Phase 2
- NGAP deep packet inspection - separate project
- GTP-U encryption (N3 interface) - separate project
- IKEv2 in eBPF - keep strongSwan for now

---

## Related Documents

- [Technical Architecture](IPSEC_OFFLOAD_ARCHITECTURE.md) - Detailed design and data structures
- [Implementation Plan](IPSEC_OFFLOAD_IMPLEMENTATION.md) - Step-by-step development plan
- [Performance Analysis](IPSEC_OFFLOAD_PERFORMANCE.md) - Benchmarks and optimization
- [API Specification](IPSEC_OFFLOAD_API.md) - REST API and configuration
- [Testing Strategy](IPSEC_OFFLOAD_TESTING.md) - Test cases and validation

---

## Risks and Mitigations

| Risk | Impact | Probability | Mitigation |
|------|--------|-------------|------------|
| **eBPF verifier limitations** | High | Medium | Use kernel 5.10+ with relaxed verifier |
| **Hardware crypto unavailable** | Medium | Low | CPU-based crypto fallback |
| **SA synchronization issues** | High | Medium | Use BPF spinlocks and atomic ops |
| **Packet fragmentation** | Medium | Medium | Handle fragments in slow-path initially |
| **Performance regression** | High | Low | Extensive benchmarking before merge |
| **strongSwan compatibility** | Medium | Medium | Version pinning and integration tests |

---

## Timeline Estimate

**Total Duration:** 8-10 weeks (2 engineers)

- **Week 1-2:** Architecture finalization and eBPF skeleton
- **Week 3-4:** SA map implementation and strongSwan integration
- **Week 5-6:** Fast-path decrypt and packet processing
- **Week 7-8:** Performance optimization and hardware offload
- **Week 9-10:** Testing, documentation, and release

**Milestones:**
- M1 (Week 2): ESP detection and SA lookup working
- M2 (Week 4): First packet decrypted in eBPF
- M3 (Week 6): Full SCTP/NGAP flow working
- M4 (Week 8): Performance targets met
- M5 (Week 10): Production-ready release

---

## Approval and Sign-off

| Role | Name | Date | Signature |
|------|------|------|-----------|
| **Technical Lead** | | | |
| **Security Architect** | | | |
| **Product Manager** | | | |
| **Engineering Manager** | | | |

---

*Next Document: [Technical Architecture →](IPSEC_OFFLOAD_ARCHITECTURE.md)*
