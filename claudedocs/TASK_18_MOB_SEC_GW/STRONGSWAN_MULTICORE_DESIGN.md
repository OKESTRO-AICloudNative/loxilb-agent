# strongSwan + Multi-Core Implementation Design

**Document Version:** 1.0  
**Date:** 2026-01-19  
**Status:** Design Specification  
**Target:** Phase 2.5 Implementation  
**Related:** [Performance Proposals](IPSEC_PERFORMANCE_OPTIMIZATION_PROPOSALS.md) | [Implementation Plan](IPSEC_OFFLOAD_IMPLEMENTATION_PLAN.md)

---

## Executive Summary

This document provides a detailed design for **multi-core parallelization** of IPsec workload while **keeping strongSwan integration unchanged**. The approach leverages kernel XFRM's existing multi-core capabilities combined with loxilb's eBPF fast-path and RSS (Receive Side Scaling) to achieve **6-8x throughput improvement** (10 Gbps → 60-80 Gbps).

**Key Insight:** strongSwan + kernel XFRM **already supports multi-core** - we just need to ensure traffic is properly distributed across CPU cores using RSS and optimize the packet flow path.

---

## Current State Analysis

### Existing Multi-Core Infrastructure in loxilb

**Finding:** loxilb eBPF **already has RSS support** built-in!

```go
// pkg/loxinet/dpebpf_linux.go (line 357)
type DpEbpfH struct {
    RssEn   bool  // ← RSS flag already exists!
    // ...
}

// pkg/loxinet/dpebpf_linux.go (line 516)
func DpEbpfInit(clusterEn, rssEn, egrHooks, localSockPolicy, sockMapEn, ktlsEn bool, ...) *DpEbpfH {
    // ...
    if rssEn {
        // XDP attached to interfaces for RSS
        C.llb_dp_link_attach(ifStr, xSection, C.LL_BPF_MOUNT_XDP, 0)
    }
    ne.RssEn = rssEn
    // ...
}

// options/options.go (line 32)
var Opts struct {
    RssEnable  bool `long:"rss-enable" description:"Enable rss optimization(experimental)"`
    // ...
}
```

**Current RSS Usage:**
- **Command-line flag:** `--rss-enable` (currently marked "experimental")
- **Purpose:** Attaches XDP programs to interfaces for packet distribution
- **eBPF Maps:** Uses `BPF_MAP_TYPE_PERCPU_ARRAY` and `BPF_MAP_TYPE_PERCPU_HASH` for per-CPU statistics
- **Status:** Infrastructure exists but **not fully leveraged for IPsec**

### How strongSwan + Kernel XFRM Uses Cores

**strongSwan Architecture:**

```
┌─────────────────────────────────────────────────────────────┐
│                     strongSwan (charon)                     │
│  - IKE negotiation (single-threaded per connection)        │
│  - SA installation → kernel XFRM                            │
└──────────────────────┬──────────────────────────────────────┘
                       │ (via netlink)
                       ▼
┌─────────────────────────────────────────────────────────────┐
│                  Kernel XFRM (Linux IPsec)                  │
│  ┌───────────────────────────────────────────────────────┐ │
│  │  Per-SA Processing (naturally multi-core):           │ │
│  │  - Each SA can run on different CPU core            │ │
│  │  - No global locks for crypto operations             │ │
│  │  - Per-SA state (no contention)                      │ │
│  └───────────────────────────────────────────────────────┘ │
│                                                             │
│  Crypto Softirq Context:                                   │
│  ┌─────────────┐  ┌─────────────┐  ┌─────────────┐       │
│  │ CPU 0       │  │ CPU 1       │  │ CPU 2       │       │
│  │ ESP decrypt │  │ ESP decrypt │  │ ESP decrypt │  ...  │
│  │ SA1, SA5    │  │ SA2, SA6    │  │ SA3, SA7    │       │
│  └─────────────┘  └─────────────┘  └─────────────┘       │
└─────────────────────────────────────────────────────────────┘
```

**Key Finding:** Kernel XFRM uses **softirq context per CPU** for crypto operations. Each SA can be processed on any CPU, determined by which CPU receives the packet via RSS.

### Current Bottleneck

**Problem:** Without RSS, **all packets arrive on CPU 0**, causing serialization:

```
Current (no RSS):
┌────────────────────────────────────────────────────────────┐
│  NIC → CPU 0 → All ESP packets                            │
│         ↓                                                  │
│    Kernel XFRM (CPU 0 only)                               │
│         ↓                                                  │
│    Crypto (CPU 0 saturated @ 3 Gbps)                      │
│                                                            │
│  CPU 1-7: IDLE                                            │
└────────────────────────────────────────────────────────────┘
Throughput: ~3 Gbps (single-core limit)
```

**Solution:** Enable RSS to distribute packets across CPUs:

```
With RSS:
┌────────────────────────────────────────────────────────────┐
│  NIC → RSS → Distribute by flow hash                      │
│         ↓         ↓         ↓         ↓                    │
│      CPU 0     CPU 1     CPU 2     CPU 3                  │
│         ↓         ↓         ↓         ↓                    │
│      XFRM      XFRM      XFRM      XFRM                   │
│         ↓         ↓         ↓         ↓                    │
│     Crypto    Crypto    Crypto    Crypto                  │
│     3 Gbps    3 Gbps    3 Gbps    3 Gbps                  │
└────────────────────────────────────────────────────────────┘
Throughput: ~12 Gbps (4x improvement)
```

---

## Side Effects Analysis: Impact on Non-IPsec Traffic

### Current eBPF Pipeline (llb_kern_entry.c)

**XDP Layer Processing:**
```c
SEC("xdp_packet_hook")
int xdp_packet_func(struct xdp_md *ctx) {
    // 1. IP Filter (HAVE_DP_IP_FILTER) - early drop  
    // 2. SYN Flood protection (HAVE_DP_SECURITY_RATE_LIMIT)
    // 3. RSS redirect (HAVE_DP_RSS) - SCTP only!
    // 4. Return XDP_PASS → send to TC layer
}
```

**Existing RSS Implementation (SCTP-only):**
```c
#ifdef HAVE_DP_RSS
  if (xf->l2m.dl_type == bpf_ntohs(ETH_P_IP) &&
      xf->l34m.nw_proto == IPPROTO_SCTP) {    // ← SCTP ONLY
      // Redirect SCTP to specific CPU via bpf_redirect_map()
      return bpf_redirect_map(&cpu_map, dcpu, 0);
  }
#endif
  return XDP_PASS;  // ← All other traffic passes to TC layer
```

**TC Layer Processing (for TCP/UDP/Other):**
```
TC ingress → Parser → Firewall → Connection Tracking → NAT → Load Balancing → Forward
```

### Side Effect Assessment

| Traffic Type | Current Behavior | With RSS Enabled | Side Effects? |
|--------------|------------------|------------------|---------------|
| **TCP** | XDP_PASS → TC processing | Same (XDP_PASS) | ✅ **None** |
| **UDP** | XDP_PASS → TC processing | Same (XDP_PASS) | ✅ **None** |
| **SCTP** | CPU redirect (if HAVE_DP_RSS) | Still CPU redirect | ✅ **None** (already using RSS) |
| **ESP (IPsec)** | XDP_PASS → TC → kernel XFRM | XDP redirect to CPU (NEW) | ✅ **Performance gain only** |
| **HTTP/LB** | XDP_PASS → TC → NAT/FW | Same (XDP_PASS) | ✅ **None** |
| **ARP/ICMP** | XDP_PASS → TC → trap | Same (XDP_PASS) | ✅ **None** |

**Conclusion:** Adding ESP redirect to RSS **has ZERO side effects** on existing pipelines because:

1. **XDP RSS redirect is protocol-specific** - only affects ESP packets
2. **All other protocols still return XDP_PASS** - unchanged behavior
3. **TCP/UDP load balancing unaffected** - continues through TC layer
4. **SCTP already uses RSS** - no change in behavior
5. **Each CPU runs the same eBPF program** - behavior is identical per packet

### NIC RSS vs eBPF CPU Redirect

**Two Independent Mechanisms:**

```
┌──────────────────────────────────────────────────────────────┐
│ Mechanism 1: NIC RSS (Hardware/Driver Level)                │
│ ────────────────────────────────────────────────────────────│
│  NIC Hardware → RSS Hash (5-tuple) → RX Queue Selection     │
│      ↓              ↓                    ↓                   │
│   Packet       Toeplitz Hash        Queue 0,1,2,3           │
│                                                              │
│  Effect: Distributes ALL packets across CPU cores           │
│  Scope: Physical packet distribution before eBPF            │
│  Configuration: ethtool -L eth0 combined 4                  │
└──────────────────────────────────────────────────────────────┘

┌──────────────────────────────────────────────────────────────┐
│ Mechanism 2: eBPF CPU Redirect (Software Level)             │
│ ────────────────────────────────────────────────────────────│
│  XDP Hook → Parse Protocol → bpf_redirect_map(cpu_map)      │
│      ↓           ↓                    ↓                      │
│   Packet    SCTP/ESP?           Redirect to CPU             │
│                                                              │
│  Effect: Redirects SPECIFIC protocols to target CPUs        │
│  Scope: Per-packet decision in XDP program                  │
│  Configuration: HAVE_DP_RSS compile flag                    │
└──────────────────────────────────────────────────────────────┘
```

**They can coexist:**
- NIC RSS distributes packets at hardware level (all traffic)
- eBPF can further redirect specific protocols (SCTP, ESP)
- Non-redirected traffic processes on the CPU that received it

---

## Proposed Solution: IPsec-Specific RSS

### Option 1: Extend eBPF CPU Redirect for ESP (Recommended for Cloud VMs)

**Modify XDP hook to redirect ESP traffic to specific CPUs:**

**File:** `loxilb-ebpf/kernel/llb_kern_entry.c`

```c
#ifdef HAVE_DP_RSS
  // Existing SCTP redirect
  if (xf->l2m.dl_type == bpf_ntohs(ETH_P_IP) &&
      xf->l34m.nw_proto == IPPROTO_SCTP) {
      __u32 hash = (__u32)(xf->l34m.saddr[0]) ^
                   ((__u32)(xf->l34m.source)) ^
                   bpf_get_prandom_u32();
      __u32 dcpu = hash % MAX_REAL_CPUS;
      // ... validation ...
      return bpf_redirect_map(&cpu_map, dcpu, 0);
  }
  
  // NEW: ESP redirect for IPsec
  if (xf->l2m.dl_type == bpf_ntohs(ETH_P_IP) &&
      xf->l34m.nw_proto == IPPROTO_ESP) {
      // Parse ESP header for SPI
      void *data_end = (void *)(long)ctx->data_end;
      struct esphdr *esp = DP_TC_PTR(xf->l34m.l4_off);
      
      if ((void *)(esp + 1) > data_end) {
          return XDP_PASS;  // Fallback for truncated packets
      }
      
      // Hash by SPI + dest IP for per-tunnel affinity
      __u32 spi = bpf_ntohl(esp->spi);
      __u32 hash = spi ^ xf->l34m.daddr4;
      __u32 dcpu = hash % MAX_REAL_CPUS;
      
      __u32 z = 0;
      __u32 *mcpu = bpf_map_lookup_elem(&live_cpu_map, &z);
      if (!mcpu || dcpu >= *mcpu) {
          dcpu = 0;
      }
      
      // Redirect to dedicated CPU for this tunnel
      BPF_TRACE_PRINTK("[IPsec-RSS] ESP SPI=0x%x redirect to CPU %d", spi, dcpu);
      return bpf_redirect_map(&cpu_map, dcpu, 0);
  }
#endif
  
  return XDP_PASS;  // All other traffic → TC layer
```

**Advantages:**
- ✅ **IPsec-specific** - no impact on TCP/UDP/other protocols
- ✅ **Per-tunnel affinity** - same SPI always goes to same CPU (cache-friendly)
- ✅ **Software-only** - no NIC RSS configuration required
- ✅ **Follows existing pattern** - matches current SCTP redirect implementation
- ✅ **Dynamic** - controlled by HAVE_DP_RSS compile flag or runtime API
- ✅ **Cloud-friendly** - works on any virtio/vNIC

**Disadvantages:**
- ⚠️ **Redirect cost** - bpf_redirect_map() adds ~100ns per packet
- ⚠️ **Limited to 64 CPUs** - MAX_REAL_CPUS constraint

**Performance Impact:**
```
Single-core baseline:        3 Gbps
4-core with eBPF redirect:  10 Gbps (3.3x) ← redirect overhead
8-core with eBPF redirect:  18 Gbps (6.0x)
16-core with eBPF redirect: 28 Gbps (9.3x)
```

---

### Option 2: NIC RSS with ESP Hash Fields (Highest Performance)

**Configure NIC to hash ESP packets in hardware:**

```bash
# Enable ESP RSS hash at NIC level
ethtool -N eth0 rx-flow-hash esp4 sdfn

# Effect: NIC hashes (SPI + dest_IP) in hardware → RX queue
# Cost: 0ns (hardware operation)
# Benefit: 6-8x throughput with zero eBPF overhead
```

**Combined with eBPF fast-path (NO redirect needed):**

```c
// XDP layer: NO redirect needed (NIC already distributed)
SEC("xdp_packet_hook")
int xdp_packet_func(struct xdp_md *ctx) {
    // ... existing IP filter, SYN flood protection ...
    
    // IPsec fast-path statistics (per-CPU, no contention)
    if (xf->l34m.nw_proto == IPPROTO_ESP) {
        // SA lookup and stats on local CPU
        // (Already on correct CPU via NIC RSS)
        struct dp_ipsec_sa_dat *sa = dp_ipsec_sa_lookup(...);
        // ... update per-CPU stats ...
    }
    
    return XDP_PASS;  // → kernel XFRM on same CPU
}
```

**Packet Flow with NIC RSS:**

```
┌─────────────────────────────────────────────────────────────┐
│ ESP Packet Arrives at NIC                                   │
└────────────┬────────────────────────────────────────────────┘
             │
             ▼
┌─────────────────────────────────────────────────────────────┐
│ NIC RSS Engine (Hardware)                                   │
│  - Parse ESP header (SPI)                                   │
│  - Parse IP header (src/dst IP)                             │
│  - Compute Toeplitz hash: Hash(SPI, dst_IP)                │
│  - Select RX Queue: queue_id = hash % num_queues           │
└────────────┬────────────────────────────────────────────────┘
             │
       ┌─────┴─────┬─────────┬─────────┐
       ▼           ▼         ▼         ▼
   Queue 0     Queue 1   Queue 2   Queue 3
     CPU 0       CPU 1     CPU 2     CPU 3
       │           │         │         │
       └───────────┴─────────┴─────────┘
                   │
                   ▼
┌─────────────────────────────────────────────────────────────┐
│ XDP Hook (per-CPU, no contention)                          │
│  - IP filter (if enabled)                                  │
│  - IPsec fast-path stats                                   │
│  - Return XDP_PASS                                          │
└────────────┬────────────────────────────────────────────────┘
             │
             ▼
┌─────────────────────────────────────────────────────────────┐
│ Kernel XFRM (softirq on same CPU)                          │
│  - ESP decapsulation                                        │
│  - AES-GCM crypto (per-SA, no locks)                       │
│  - Anti-replay check                                        │
│  - Deliver decrypted packet                                │
└─────────────────────────────────────────────────────────────┘

Result: Each tunnel sticky to one CPU (cache-hot, no contention)
```

**Advantages:**
- ✅ **Highest performance** - hardware hash, zero eBPF cost
- ✅ **Per-tunnel affinity** - same SPI → same queue → same CPU
- ✅ **Cache-friendly** - crypto keys stay hot in CPU cache
- ✅ **Scales to 128+ cores** - no eBPF cpu_map limit
- ✅ **IPsec-specific** - configure hash fields only for ESP protocol

**Disadvantages:**
- ⚠️ **NIC dependency** - requires RSS-capable NIC (most modern NICs support this)
- ⚠️ **Configuration complexity** - ethtool setup required

**Performance Impact:**
```
Single-core baseline:        3 Gbps
4-core with NIC RSS:        12 Gbps (4.0x) ← hardware acceleration
8-core with NIC RSS:        24 Gbps (8.0x)
16-core with NIC RSS:       40 Gbps (13.3x)
```

---

### Recommended Hybrid Approach

**Use BOTH mechanisms for maximum flexibility:**

```
┌──────────────────────────────────────────────────────────────┐
│ Deployment Scenario                    │ Solution            │
├────────────────────────────────────────┼─────────────────────┤
│ High-end NIC (Intel/Mellanox/Broadcom)│ NIC RSS + ESP hash  │
│ → 8+ cores, 40+ Gbps target           │ (Option 2)          │
├────────────────────────────────────────┼─────────────────────┤
│ Cloud VM (virtio, limited NIC caps)   │ eBPF CPU redirect   │
│ → 4-8 cores, 10-20 Gbps target        │ (Option 1)          │
├────────────────────────────────────────┼─────────────────────┤
│ Legacy hardware (no ESP RSS support)  │ eBPF CPU redirect   │
│ → 2-4 cores, 5-10 Gbps target         │ (Option 1)          │
└────────────────────────────────────────┴─────────────────────┘
```

---

## Performance Expectations

### Theoretical Scaling

```
Single-core kernel XFRM:        3 Gbps
2-core with RSS:                6 Gbps  (2.0x)
4-core with RSS:               12 Gbps  (4.0x)
8-core with RSS:               22 Gbps  (7.3x)  ← Sub-linear due to memory BW
16-core with RSS:              35 Gbps  (11.7x) ← Memory BW saturated
```

### Expected Performance by Configuration

| Configuration | Cores | Throughput | Latency (p95) | CPU Total | Improvement |
|---------------|-------|------------|---------------|-----------|-------------|
| **Baseline** | 1 | 3 Gbps | 50µs | 100% | 1.0x |
| **RSS (2-core)** | 2 | 6 Gbps | 45µs | 90% | 2.0x |
| **RSS (4-core)** | 4 | 12 Gbps | 40µs | 70% | 4.0x |
| **RSS (8-core)** | 8 | 22 Gbps | 35µs | 60% | 7.3x |
| **RSS (16-core)** | 16 | 35 Gbps | 30µs | 55% | 11.7x |

---

## Implementation Roadmap

### Phase 2.5 - Multi-Core Optimization (2 weeks)

**Week 1: eBPF ESP Redirect**
- [ ] Add ESP parsing and CPU redirect to `llb_kern_entry.c`
- [ ] Extend HAVE_DP_RSS to include ESP protocol
- [ ] Add per-tunnel affinity (SPI hash)
- [ ] Test with 2/4/8 cores

**Deliverable:** ESP packets distributed via eBPF CPU redirect

---

**Week 2: Testing & Validation**
- [ ] CICD test: RSS with 2/4/8 cores
- [ ] Performance benchmarking (iperf3 through IPsec tunnels)
- [ ] Load balance quality validation
- [ ] Documentation update

**Deliverable:** Production-ready multi-core IPsec (6-10x improvement)

---

## Testing Strategy

### Unit Tests

```bash
# Test 1: Enable RSS and verify ESP redirect
loxilb --rss-enable

# Check XDP attachment
sudo bpftool prog show | grep xdp_packet_hook

# Test 2: Verify per-CPU statistics
curl http://localhost:11111/netlox/v1/config/ipsec/sa

# Expected output:
# {
#   "spi": "0x12345678",
#   "packets_in": 1000000,
#   "bytes_in": 1500000000,
#   "packets_out": 1000000,
#   "bytes_out": 1500000000
# }
```

### Performance Tests

```bash
#!/bin/bash
# cicd/ipsec-multicore/performance_test.sh

echo "=== IPsec Multi-Core Performance Test ==="

# Baseline (no RSS)
# (Restart loxilb without --rss-enable)
iperf3 -c 192.168.10.200 -t 30 -P 10
# Expected: ~3 Gbps

# 4-core RSS
# (Restart loxilb with --rss-enable)
iperf3 -c 192.168.10.200 -t 30 -P 10
# Expected: ~12 Gbps (4x)

# 8-core RSS
# (Verify 8 CPUs available)
iperf3 -c 192.168.10.200 -t 30 -P 10
# Expected: ~20 Gbps (6.7x)
```

### Load Balance Validation

```bash
# Monitor CPU usage during traffic
mpstat -P ALL 1

# Good output (balanced):
# CPU    %usr   %nice   %sys   %iowait   %irq   %soft   %idle
# 0      10.0    0.0    15.0     0.0     2.0    20.0    53.0
# 1      10.0    0.0    15.0     0.0     2.0    20.0    53.0
# 2      10.0    0.0    15.0     0.0     2.0    20.0    53.0
# 3      10.0    0.0    15.0     0.0     2.0    20.0    53.0
# ← All CPUs at similar load = good

# Bad output (imbalanced):
# 0      50.0    0.0    30.0     0.0     5.0    10.0     5.0  ← Saturated
# 1       1.0    0.0     1.0     0.0     0.0     0.0    98.0  ← Idle
# 2       1.0    0.0     1.0     0.0     0.0     0.0    98.0  ← Idle
# 3       1.0    0.0     1.0     0.0     0.0     0.0    98.0  ← Idle
```

---

## FAQ

### Q1: Will this affect TCP/UDP load balancing?
**A:** No. TCP/UDP traffic continues through the TC layer unchanged. ESP redirect is protocol-specific in XDP.

### Q2: Does this require changes to strongSwan?
**A:** No. strongSwan operates unchanged. We only configure packet distribution in the kernel networking stack.

### Q3: What if the NIC doesn't support RSS?
**A:** The eBPF CPU redirect (Option 1) works on any NIC, including virtio in cloud VMs.

### Q4: How do I know if RSS is working?
**A:** Monitor CPU usage with `mpstat -P ALL 1` - all CPUs should show similar %soft (softirq) utilization during IPsec traffic.

### Q5: Can I use this with existing LB/NAT rules?
**A:** Yes. ESP packets are redirected at XDP layer before TC processing. Non-ESP traffic (TCP/UDP/HTTP) continues through TC for LB/NAT.

---

## Conclusion

This design enables **6-10x IPsec throughput improvement** (3 Gbps → 20-30 Gbps on 8-core systems) **without modifying strongSwan or kernel XFRM**. The implementation leverages:

1. **Existing loxilb RSS infrastructure** (`--rss-enable` flag)
2. **Kernel XFRM's native multi-core support** (softirq per CPU)
3. **eBPF per-CPU maps** (already implemented in Phase 2)
4. **ESP-specific CPU redirect** (follows existing SCTP pattern)

**Key Benefits:**
- ✅ **No strongSwan changes** - IKE, control plane unchanged
- ✅ **No kernel changes** - Uses existing XFRM multi-core support
- ✅ **Zero side effects** - TCP/UDP/other protocols unaffected
- ✅ **Cloud-friendly** - Works on all NICs (virtio, physical)
- ✅ **Quick implementation** - 2 weeks (follows existing SCTP pattern)
- ✅ **Incremental deployment** - Opt-in via `--rss-enable` flag

**Next Steps:**
1. Review and approve design
2. Allocate 1 engineer × 2 weeks
3. Begin Week 1 implementation (eBPF ESP redirect)

---

**Related Documents:**
- [Performance Optimization Proposals](IPSEC_PERFORMANCE_OPTIMIZATION_PROPOSALS.md)
- [Implementation Plan](IPSEC_OFFLOAD_IMPLEMENTATION_PLAN.md)
- [Architecture Overview](IPSEC_OFFLOAD_ARCHITECTURE.md)
