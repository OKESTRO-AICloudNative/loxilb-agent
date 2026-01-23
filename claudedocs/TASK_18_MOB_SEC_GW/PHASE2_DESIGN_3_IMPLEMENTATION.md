# IPsec Phase 2 - Week-by-Week Implementation Plan

**Document Version:** 1.0  
**Date:** January 17, 2026  
**Series:** Phase 2 Implementation Design (Part 3/7)  
**Related:** [Part 1: Overview](PHASE2_DESIGN_1_OVERVIEW.md) | [Part 2: Map Lifecycle](PHASE2_DESIGN_2_MAP_LIFECYCLE.md) | [Part 4: Edge Cases](PHASE2_DESIGN_4_EDGE_CASES.md)

---

## Implementation Timeline

**Total Duration:** 6 weeks  
**Estimated LOC:** ~1,650 lines (eBPF C + Go + Bash)  
**Risk Level:** Low-Medium (with fallback mechanisms)

```
Week 1-2: eBPF Data Structures       [Foundation]
Week 3-4: eBPF Fast-Path Logic       [Core Feature]
Week 5:   Control Plane Integration  [Sync & Monitoring]
Week 6:   Testing & Validation       [Quality Assurance]
```

---

## Week 1-2: eBPF Data Structures

### Task 1.1: Define SA Map Schema

**File:** `loxilb-ebpf/common/llb_dpapi.h`  
**Duration:** 2 days  
**Lines:** ~150

#### Deliverables

```c
// Add to llb_dpapi.h after existing structures

// ====================================================================
// IPsec SA Map Structures (Phase 2)
// ====================================================================

// IPsec SA map key (SPI-indexed)
typedef struct ipsec_sa_key {
  __u32 spi;              // Security Parameter Index (32-bit)
} __attribute__((packed)) ipsec_sa_key_t;

// IPsec SA map data
typedef struct ipsec_sa_dat {
  __u32 tunnel_id;        // Internal tunnel ID (matches tunnel.Spec.Ident)
  __u32 mark;             // VTI mark (e.g., 100 for vti100)
  __u8  direction;        // 0 = inbound, 1 = outbound
  __u8  state;            // 0 = established, 1 = rekeying, 2 = expired
  __u8  encryption;       // Algorithm ID (1=AES-128-GCM, 2=AES-256-GCM, etc.)
  __u8  reserved;
  __u32 lifetime_hard;    // Hard lifetime (seconds)
  __u64 installed_time;   // ktime_get_ns() when SA was installed
  __be32 src_ip;          // Local IP address
  __be32 dst_ip;          // Remote IP address
  __u16 src_port;         // UDP encapsulation port (4500) or 0
  __u16 dst_port;
  __u32 seq_num;          // Expected sequence number (anti-replay)
  __u32 replay_window;    // Replay window size (64/256)
} __attribute__((packed)) ipsec_sa_dat_t;

// Statistics per SA (per-CPU for performance)
typedef struct ipsec_stats_key {
  __u32 spi;
} __attribute__((packed)) ipsec_stats_key_t;

typedef struct ipsec_stats_dat {
  __u64 packets_in;       // Inbound packets processed
  __u64 packets_out;      // Outbound packets (future)
  __u64 bytes_in;         // Inbound bytes processed
  __u64 bytes_out;        // Outbound bytes (future)
  __u64 replay_errors;    // Replay window violations
  __u64 integrity_errors; // ICV failures (future)
  __u64 seq_overflows;    // Sequence number overflows
  __u64 last_updated;     // ktime_get_ns() of last update
} __attribute__((packed)) ipsec_stats_dat_t;

// Map size constants
#define LLB_IPSEC_SA_MAP_ENTRIES     102400  // 100K SAs (production)
#define LLB_IPSEC_STATS_MAP_ENTRIES  102400

// Encryption algorithm IDs
#define IPSEC_ENC_AES_128_GCM  1
#define IPSEC_ENC_AES_256_GCM  2
#define IPSEC_ENC_AES_128_CBC  3
#define IPSEC_ENC_AES_256_CBC  4

// SA state values
#define IPSEC_SA_STATE_ESTABLISHED  0
#define IPSEC_SA_STATE_REKEYING     1
#define IPSEC_SA_STATE_EXPIRED      2

// Direction values
#define IPSEC_DIR_INBOUND   0
#define IPSEC_DIR_OUTBOUND  1
```

#### Testing
```bash
# Compile eBPF to verify struct definitions
cd loxilb-ebpf
make clean
make
# Should compile without errors
```

---

### Task 1.2: Define eBPF Maps

**File:** `loxilb-ebpf/kernel/llb_kern_cdefs.h`  
**Duration:** 1 day  
**Lines:** ~50

#### Deliverables

```c
// Add to llb_kern_cdefs.h after existing map definitions

#ifdef HAVE_LEGACY_BPF_MAPS

// ====================================================================
// IPsec Maps (Phase 2)
// ====================================================================

// IPsec SA map: SPI → SA metadata
// Type: HASH (fast lookup by SPI)
// Updater: Control plane (pkg/loxinet/ipsec_xfrm.go)
// Reader: Data plane (llb_kern_ipsec.c)
struct bpf_map_def SEC("maps") ipsec_sa_map = {
  .type = BPF_MAP_TYPE_HASH,
  .key_size = sizeof(struct ipsec_sa_key),
  .value_size = sizeof(struct ipsec_sa_dat),
  .max_entries = LLB_IPSEC_SA_MAP_ENTRIES,
};

// IPsec statistics map: SPI → per-SA statistics
// Type: PERCPU_HASH (per-CPU counters for performance)
// Updater: Data plane (llb_kern_ipsec.c)
// Reader: Control plane (pkg/loxinet/dpebpf_linux.go)
struct bpf_map_def SEC("maps") ipsec_stats_map = {
  .type = BPF_MAP_TYPE_PERCPU_HASH,
  .key_size = sizeof(struct ipsec_stats_key),
  .value_size = sizeof(struct ipsec_stats_dat),
  .max_entries = LLB_IPSEC_STATS_MAP_ENTRIES,
};

#endif // HAVE_LEGACY_BPF_MAPS
```

#### Testing
```bash
# Compile and check map definitions
make clean && make

# Load into kernel (test environment)
sudo ./loxilb-ebpf/utils/mkllb_bpffs.sh
sudo bpftool prog load llb_kern_main.o /sys/fs/bpf/loxilb

# Verify maps created
sudo bpftool map list | grep ipsec
# Expected output:
# 123: hash  name ipsec_sa_map  key 4B  value 48B  max_entries 102400  ...
# 124: percpu_hash  name ipsec_stats_map  key 4B  value 64B  max_entries 102400  ...
```

---

### Task 1.3: Add CGO Map Constants

**File:** `pkg/loxinet/dpebpf_linux.go`  
**Duration:** 1 day  
**Lines:** ~30

#### Deliverables

```go
// Add to dpebpf_linux.go constants section

// #define LL_DP_IPSEC_SA_MAP     31
// #define LL_DP_IPSEC_STATS_MAP  32
import "C"

const (
    // ... existing constants ...
    
    // IPsec maps (Phase 2)
    LLB_IPSEC_SA_MAP     = C.LL_DP_IPSEC_SA_MAP
    LLB_IPSEC_STATS_MAP  = C.LL_DP_IPSEC_STATS_MAP
)

// IPsec SA entry (Go representation)
type IPsecSAEntry struct {
    SPI           uint32
    TunnelID      uint32
    Mark          uint32
    Direction     uint8
    State         uint8
    Encryption    uint8
    LifetimeHard  uint32
    InstalledTime uint64
    SrcIP         uint32
    DstIP         uint32
    SrcPort       uint16
    DstPort       uint16
    SeqNum        uint32
    ReplayWindow  uint32
}

// IPsec statistics (Go representation)
type IPsecSAStats struct {
    PacketsIn       uint64
    PacketsOut      uint64
    BytesIn         uint64
    BytesOut        uint64
    ReplayErrors    uint64
    IntegrityErrors uint64
    SeqOverflows    uint64
    LastUpdated     uint64
}
```

---

## Week 3-4: eBPF Fast-Path Implementation

### Task 2.1: ESP Packet Detection

**File:** `loxilb-ebpf/kernel/llb_kern_entry.c`  
**Duration:** 1 day  
**Lines:** ~20 (modification)

#### Deliverables

```c
// Modify dp_ing_pass_main() in llb_kern_entry.c
// Add after IP header parsing, before existing protocol checks

// Check for ESP protocol (IPPROTO_ESP = 50)
if (iph->protocol == IPPROTO_ESP) {
    // Check if IPsec offload enabled (feature flag)
    // This allows instant enable/disable via control plane
    if (is_ipsec_offload_enabled()) {
        return dp_do_ipsec_esp_inbound(ctx, xf);
    }
    // Feature disabled: pass to kernel (Phase 1 behavior)
    LLBS_PPLN_TRAPC(xf, LLB_PIPE_RC_IPSEC_DISABLED);
    return XDP_PASS;
}

// ... existing code ...
```

#### Feature Flag Check

```c
// Add helper function to llb_kern_compose.h

static int __always_inline
is_ipsec_offload_enabled(void)
{
    // Option 1: Read from config map
    // struct ipsec_config *cfg = bpf_map_lookup_elem(&ipsec_config_map, &zero);
    // return (cfg && cfg->offload_enabled);
    
    // Option 2: Compile-time flag (simpler for Phase 2)
    #ifdef HAVE_IPSEC_OFFLOAD
        return 1;
    #else
        return 0;
    #endif
}
```

---

### Task 2.2: SA Lookup and Fast-Path

**File:** `loxilb-ebpf/kernel/llb_kern_ipsec.c` (new)  
**Duration:** 5 days  
**Lines:** ~300

#### Deliverables

```c
/*
 * Copyright (c) 2022 NetLOX Inc
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at:
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

// llb_kern_ipsec.c - IPsec ESP fast-path processing

#include "llb_kern_compose.h"

// ESP header structure (RFC 4303)
struct esp_hdr {
  __u32 spi;              // Security Parameters Index
  __u32 seq;              // Sequence Number
  // IV and encrypted payload follow
} __attribute__((packed));

/**
 * extract_esp_spi - Extract SPI from ESP packet
 * @ctx: XDP context
 * @xf: Packet metadata
 * 
 * Returns: SPI value (network byte order) or 0 on error
 */
static __u32 __always_inline
extract_esp_spi(void *ctx, struct xfi *xf)
{
  struct esp_hdr *esph;
  
  // ESP header starts right after IP header
  esph = DP_TC_PTR(DP_PDATA(ctx) + xf->pm.l3_off + xf->pm.l3_len);
  
  // Bounds check
  if (esph + 1 > DP_TC_PTR(DP_PDATA_END(ctx))) {
    return 0;
  }
  
  // Return SPI in host byte order
  return bpf_ntohl(esph->spi);
}

/**
 * update_ipsec_stats - Update per-SA statistics
 * @spi: Security Parameter Index
 * @xf: Packet metadata (for packet size)
 * 
 * Returns: 0 on success, -1 on error
 */
static int __always_inline
update_ipsec_stats(__u32 spi, struct xfi *xf)
{
  struct ipsec_stats_key stats_key = { .spi = spi };
  struct ipsec_stats_dat *stats;
  struct ipsec_stats_dat zero_stats = {0};
  __u64 now;
  
  // Lookup or create stats entry
  stats = bpf_map_lookup_elem(&ipsec_stats_map, &stats_key);
  if (!stats) {
    // First packet for this SA - create entry
    bpf_map_update_elem(&ipsec_stats_map, &stats_key, &zero_stats, BPF_NOEXIST);
    stats = bpf_map_lookup_elem(&ipsec_stats_map, &stats_key);
  }
  
  if (!stats) {
    // Map full or other error
    return -1;
  }
  
  // Update counters (atomic for per-CPU map)
  __sync_fetch_and_add(&stats->packets_in, 1);
  __sync_fetch_and_add(&stats->bytes_in, xf->pm.py_bytes);
  
  // Update timestamp
  now = bpf_ktime_get_ns();
  stats->last_updated = now;
  
  return 0;
}

/**
 * check_sa_lifetime - Verify SA is not expired
 * @sa: SA metadata
 * 
 * Returns: 1 if valid, 0 if expired
 */
static int __always_inline
check_sa_lifetime(struct ipsec_sa_dat *sa)
{
  __u64 now, lifetime_ns;
  
  now = bpf_ktime_get_ns();
  lifetime_ns = (__u64)sa->lifetime_hard * 1000000000ULL;
  
  // Check if hard lifetime exceeded
  if (now > sa->installed_time + lifetime_ns) {
    return 0;  // Expired
  }
  
  return 1;  // Valid
}

/**
 * dp_do_ipsec_esp_inbound - Fast-path processing for ESP packets
 * @ctx: XDP context
 * @xf: Packet metadata
 * 
 * Returns:
 *   XDP_PASS: Pass to kernel XFRM for decryption
 *   XDP_DROP: Invalid packet (malformed ESP)
 * 
 * Design: "Fail open, not closed"
 *   - SA not found? → XDP_PASS (could be IKE, new SA, etc.)
 *   - SA expired? → XDP_PASS (kernel will send ICMP)
 *   - SA rekeying? → XDP_PASS (kernel handles overlap)
 *   - SA established? → Set mark, update stats, XDP_PASS
 */
static int __always_inline
dp_do_ipsec_esp_inbound(void *ctx, struct xfi *xf)
{
  struct ipsec_sa_key key;
  struct ipsec_sa_dat *sa;
  __u32 spi;
  
  // 1. Extract SPI from ESP header
  spi = extract_esp_spi(ctx, xf);
  if (spi == 0) {
    // Invalid ESP packet (truncated, malformed)
    LLBS_PPLN_DROP(xf);
    return XDP_DROP;
  }
  
  // 2. Lookup SA in eBPF map
  key.spi = spi;
  sa = bpf_map_lookup_elem(&ipsec_sa_map, &key);
  
  if (!sa) {
    // SA not found in eBPF map
    // This is NORMAL for:
    // - IKE negotiation packets (ISAKMP, no SA yet)
    // - New SAs not yet synced from kernel
    // - Rekeying in progress (old SA deleted, new not synced)
    // - Manual strongSwan configs (not managed by loxilb)
    LLBS_PPLN_TRAPC(xf, LLB_PIPE_RC_IPSEC_NOENT);
    return XDP_PASS;  // ✅ Graceful: let kernel handle it
  }
  
  // 3. Check SA state
  if (sa->state == IPSEC_SA_STATE_EXPIRED) {
    // SA expired but not yet deleted from map
    // Kernel will drop with proper ICMP error
    LLBS_PPLN_TRAPC(xf, LLB_PIPE_RC_IPSEC_EXPIRED);
    return XDP_PASS;
  }
  
  if (sa->state == IPSEC_SA_STATE_REKEYING) {
    // SA in rekeying state
    // - New SA may already exist (different SPI)
    // - Old SA still valid for this packet
    // - Kernel knows about both SAs, let it decide
    LLBS_PPLN_TRAPC(xf, LLB_PIPE_RC_IPSEC_REKEY);
    return XDP_PASS;
  }
  
  // 4. Check lifetime (defense in depth)
  if (!check_sa_lifetime(sa)) {
    // Lifetime exceeded (control plane should have marked EXPIRED)
    LLBS_PPLN_TRAPC(xf, LLB_PIPE_RC_IPSEC_EXPIRED);
    return XDP_PASS;
  }
  
  // 5. Update per-SA statistics
  update_ipsec_stats(spi, xf);
  
  // 6. Set VTI mark for kernel routing
  // This associates the decrypted packet with correct VTI interface
  // Kernel routing rule: "ip rule add fwmark 100 table 100"
  xf->pm.dp_mark = sa->mark;
  
  // 7. Fast-path bypass: pass to kernel XFRM
  // Kernel will:
  //   a) Decrypt ESP using hardware offload (if available)
  //   b) Perform anti-replay check
  //   c) Remove ESP header/trailer
  //   d) Route via VTI interface (using mark)
  //   e) Pass back to loxilb for load balancing
  LLBS_PPLN_TRAPC(xf, LLB_PIPE_RC_IPSEC_FP);
  return XDP_PASS;
}
```

#### Trace Codes

Add to `llb_kern_compose.h`:
```c
// IPsec trace codes
#define LLB_PIPE_RC_IPSEC_DISABLED  100  // Feature disabled
#define LLB_PIPE_RC_IPSEC_NOENT     101  // SA not found (normal)
#define LLB_PIPE_RC_IPSEC_EXPIRED   102  // SA expired
#define LLB_PIPE_RC_IPSEC_REKEY     103  // SA rekeying
#define LLB_PIPE_RC_IPSEC_FP        104  // Fast-path success
```

---

## Week 5: Control Plane Integration

### Task 3.1: XFRM SA Synchronization

**File:** `pkg/loxinet/ipsec_xfrm.go` (new)  
**Duration:** 3 days  
**Lines:** ~600

#### Key Functions

See [Part 2: Map Lifecycle](PHASE2_DESIGN_2_MAP_LIFECYCLE.md) for complete implementation.

**Summary:**
- `Start()` - Start XFRM monitoring goroutines
- `monitorXFRMState()` - Listen for netlink SA events
- `handleXFRMUpdate()` - Process SA create/update/delete
- `syncSAToEBPF()` - Add/update SA in eBPF map
- `removeSAFromEBPF()` - Delete SA and archive stats
- `periodicMapAudit()` - Find and remove orphaned entries (every 5min)

---

### Task 3.2: CGO Map Operations

**File:** `pkg/loxinet/dpebpf_linux.go`  
**Duration:** 2 days  
**Lines:** ~200

#### Deliverables

```go
// Add to dpebpf_linux.go

// DpIPsecSAAdd - Add SA to eBPF map
func (dp *DpEbpfH) DpIPsecSAAdd(sa *IPsecSAEntry) error {
    var key C.struct_ipsec_sa_key
    var dat C.struct_ipsec_sa_dat
    
    // Populate key
    key.spi = C.__u32(sa.SPI)
    
    // Populate data
    dat.tunnel_id = C.__u32(sa.TunnelID)
    dat.mark = C.__u32(sa.Mark)
    dat.direction = C.__u8(sa.Direction)
    dat.state = C.__u8(sa.State)
    dat.encryption = C.__u8(sa.Encryption)
    dat.lifetime_hard = C.__u32(sa.LifetimeHard)
    dat.installed_time = C.__u64(sa.InstalledTime)
    dat.src_ip = C.__be32(htonl(sa.SrcIP))
    dat.dst_ip = C.__be32(htonl(sa.DstIP))
    dat.src_port = C.__u16(sa.SrcPort)
    dat.dst_port = C.__u16(sa.DstPort)
    dat.seq_num = C.__u32(sa.SeqNum)
    dat.replay_window = C.__u32(sa.ReplayWindow)
    
    // Add to eBPF map (BPF_ANY = update if exists)
    ret := C.llb_add_map_elem(C.LL_DP_IPSEC_SA_MAP, 
        unsafe.Pointer(&key), unsafe.Pointer(&dat))
    
    if ret != 0 {
        if ret == -C.E2BIG {
            return fmt.Errorf("map full")
        }
        return fmt.Errorf("SA add failed (ret=%d)", ret)
    }
    
    tk.LogIt(tk.LogDebug, "[DP] IPsec SA add[OK] SPI=0x%08x mark=%d\n", 
        sa.SPI, sa.Mark)
    return nil
}

// DpIPsecSADelete - Delete SA from eBPF map
func (dp *DpEbpfH) DpIPsecSADelete(spi uint32) error {
    var key C.struct_ipsec_sa_key
    key.spi = C.__u32(spi)
    
    ret := C.llb_del_map_elem(C.LL_DP_IPSEC_SA_MAP, unsafe.Pointer(&key))
    if ret != 0 && ret != -C.ENOENT {
        return fmt.Errorf("SA delete failed (ret=%d)", ret)
    }
    
    tk.LogIt(tk.LogDebug, "[DP] IPsec SA del[OK] SPI=0x%08x\n", spi)
    return nil
}

// DpIPsecSAGet - Get SA metadata
func (dp *DpEbpfH) DpIPsecSAGet(spi uint32) (*IPsecSAEntry, error) {
    var key C.struct_ipsec_sa_key
    var dat C.struct_ipsec_sa_dat
    
    key.spi = C.__u32(spi)
    
    ret := C.llb_get_map_elem(C.LL_DP_IPSEC_SA_MAP, 
        unsafe.Pointer(&key), unsafe.Pointer(&dat))
    
    if ret != 0 {
        return nil, fmt.Errorf("SA not found")
    }
    
    // Convert to Go struct
    sa := &IPsecSAEntry{
        SPI:           spi,
        TunnelID:      uint32(dat.tunnel_id),
        Mark:          uint32(dat.mark),
        Direction:     uint8(dat.direction),
        State:         uint8(dat.state),
        Encryption:    uint8(dat.encryption),
        LifetimeHard:  uint32(dat.lifetime_hard),
        InstalledTime: uint64(dat.installed_time),
        SrcIP:         ntohl(uint32(dat.src_ip)),
        DstIP:         ntohl(uint32(dat.dst_ip)),
        SrcPort:       uint16(dat.src_port),
        DstPort:       uint16(dat.dst_port),
        SeqNum:        uint32(dat.seq_num),
        ReplayWindow:  uint32(dat.replay_window),
    }
    
    return sa, nil
}

// DpIPsecSAGetAll - Get all SAs (for audit)
func (dp *DpEbpfH) DpIPsecSAGetAll() ([]*IPsecSAEntry, error) {
    var key C.struct_ipsec_sa_key
    var nextKey C.struct_ipsec_sa_key
    var dat C.struct_ipsec_sa_dat
    var sas []*IPsecSAEntry
    
    // Iterate map
    ret := C.llb_map_get_next_key(C.LL_DP_IPSEC_SA_MAP, nil, unsafe.Pointer(&key))
    
    for ret == 0 {
        // Get value
        C.llb_get_map_elem(C.LL_DP_IPSEC_SA_MAP, 
            unsafe.Pointer(&key), unsafe.Pointer(&dat))
        
        // Convert to Go struct
        sa := &IPsecSAEntry{
            SPI:           uint32(key.spi),
            TunnelID:      uint32(dat.tunnel_id),
            Mark:          uint32(dat.mark),
            // ... other fields ...
        }
        sas = append(sas, sa)
        
        // Get next key
        ret = C.llb_map_get_next_key(C.LL_DP_IPSEC_SA_MAP, 
            unsafe.Pointer(&key), unsafe.Pointer(&nextKey))
        key = nextKey
        
        // Safety: prevent infinite loop
        if len(sas) > 150000 {
            break
        }
    }
    
    return sas, nil
}

// DpIPsecStatsGet - Get statistics for specific SA
func (dp *DpEbpfH) DpIPsecStatsGet(spi uint32) (*IPsecSAStats, error) {
    var key C.struct_ipsec_stats_key
    var values []C.struct_ipsec_stats_dat
    
    key.spi = C.__u32(spi)
    
    // Per-CPU map: need to aggregate values from all CPUs
    numCPUs := runtime.NumCPU()
    values = make([]C.struct_ipsec_stats_dat, numCPUs)
    
    ret := C.llb_get_map_elem(C.LL_DP_IPSEC_STATS_MAP, 
        unsafe.Pointer(&key), unsafe.Pointer(&values[0]))
    
    if ret != 0 {
        return nil, fmt.Errorf("stats not found")
    }
    
    // Aggregate per-CPU values
    stats := &IPsecSAStats{}
    for i := 0; i < numCPUs; i++ {
        stats.PacketsIn += uint64(values[i].packets_in)
        stats.PacketsOut += uint64(values[i].packets_out)
        stats.BytesIn += uint64(values[i].bytes_in)
        stats.BytesOut += uint64(values[i].bytes_out)
        stats.ReplayErrors += uint64(values[i].replay_errors)
        stats.IntegrityErrors += uint64(values[i].integrity_errors)
        stats.SeqOverflows += uint64(values[i].seq_overflows)
    }
    
    return stats, nil
}

// DpIPsecStatsDelete - Delete statistics entry
func (dp *DpEbpfH) DpIPsecStatsDelete(spi uint32) error {
    var key C.struct_ipsec_stats_key
    key.spi = C.__u32(spi)
    
    ret := C.llb_del_map_elem(C.LL_DP_IPSEC_STATS_MAP, unsafe.Pointer(&key))
    if ret != 0 && ret != -C.ENOENT {
        return fmt.Errorf("stats delete failed (ret=%d)", ret)
    }
    
    return nil
}

// DpIPsecSACount - Get current SA count
func (dp *DpEbpfH) DpIPsecSACount() (int, error) {
    sas, err := dp.DpIPsecSAGetAll()
    if err != nil {
        return 0, err
    }
    return len(sas), nil
}
```

---

## Week 6: Testing and Validation

### Task 4.1: CICD Test Extension

**File:** `cicd/secgw1/validation-phase2.sh` (new)  
**Duration:** 3 days  
**Lines:** ~400

#### Test Suite

See [Part 6: Testing & Validation](PHASE2_DESIGN_6_TESTING.md) for comprehensive test plan.

**Summary Tests:**
1. SA synchronization (kernel → eBPF)
2. Statistics collection (packet/byte counters)
3. Rekeying handling (dual SA overlap)
4. Map audit (orphaned entry cleanup)
5. Feature flag rollback (instant disable)
6. Memory leak check (1000 tunnel churn)
7. Performance benchmark (10 Gbps → 12 Gbps)

---

### Task 4.2: Performance Benchmarking

**Duration:** 2 days

#### Benchmark Plan

```bash
#!/bin/bash
# cicd/secgw1/benchmark-phase2.sh

echo "IPsec Phase 2 Performance Benchmark"
echo "====================================="

# Test 1: Baseline (Phase 1 only, eBPF disabled)
echo "Test 1: Baseline (Phase 1)"
disable_ebpf_offload
docker exec lh1 iperf3 -c 20.20.20.1 -t 30 -P 4 -J > baseline.json
BASELINE_GBPS=$(jq '.end.sum_received.bits_per_second / 1e9' baseline.json)
echo "Baseline: $BASELINE_GBPS Gbps"

# Test 2: Phase 2 enabled (eBPF fast-path)
echo "Test 2: Phase 2 (eBPF enabled)"
enable_ebpf_offload
sleep 5  # Wait for SA sync
docker exec lh1 iperf3 -c 20.20.20.1 -t 30 -P 4 -J > phase2.json
PHASE2_GBPS=$(jq '.end.sum_received.bits_per_second / 1e9' phase2.json)
echo "Phase 2: $PHASE2_GBPS Gbps"

# Calculate improvement
IMPROVEMENT=$(echo "scale=2; ($PHASE2_GBPS - $BASELINE_GBPS) / $BASELINE_GBPS * 100" | bc)
echo "Improvement: $IMPROVEMENT%"

# Success criteria: +20% minimum
if (( $(echo "$IMPROVEMENT >= 20.0" | bc -l) )); then
    echo "PASS: Performance target met (+20% required, got +$IMPROVEMENT%)"
else
    echo "FAIL: Performance below target (+20% required, got +$IMPROVEMENT%)"
    exit 1
fi
```

---

## Implementation Checklist

### Week 1-2: Data Structures
- [ ] Define `ipsec_sa_key_t`, `ipsec_sa_dat_t`, `ipsec_stats_dat_t` (llb_dpapi.h)
- [ ] Declare `ipsec_sa_map`, `ipsec_stats_map` (llb_kern_cdefs.h)
- [ ] Add CGO constants and Go structs (dpebpf_linux.go)
- [ ] Compile eBPF without errors (`make clean && make`)
- [ ] Verify map creation (`bpftool map list`)

### Week 3-4: eBPF Fast-Path
- [ ] Add ESP protocol check in `dp_ing_pass_main()` (llb_kern_entry.c)
- [ ] Implement `dp_do_ipsec_esp_inbound()` (llb_kern_ipsec.c)
- [ ] Implement `extract_esp_spi()`, `check_sa_lifetime()`, `update_ipsec_stats()`
- [ ] Add trace codes (LLB_PIPE_RC_IPSEC_*)
- [ ] Test: Send ESP packet → verify XDP_PASS behavior
- [ ] Test: Add SA manually → verify fast-path triggered

### Week 5: Control Plane
- [ ] Implement XFRM netlink monitoring (ipsec_xfrm.go)
- [ ] Implement SA synchronization with retry logic
- [ ] Implement periodic map audit (every 5 minutes)
- [ ] Implement CGO map operations (dpebpf_linux.go)
- [ ] Test: Create tunnel via API → verify SA in eBPF map
- [ ] Test: Delete tunnel → verify SA removed
- [ ] Test: Audit finds orphaned entries

### Week 6: Testing
- [ ] Extend CICD validation (cicd/secgw1/)
- [ ] SA sync test (kernel events → eBPF updates)
- [ ] Rekeying test (dual SA overlap)
- [ ] Map audit test (orphan cleanup)
- [ ] Feature flag test (instant rollback)
- [ ] Memory leak test (1000 tunnel churn)
- [ ] Performance benchmark (+20% minimum)
- [ ] All tests passing (100% success rate)

---

## Code Review Checklist

### eBPF Code
- [ ] Bounds checks before all pointer dereferences
- [ ] All map lookups check for NULL return
- [ ] No unbounded loops (verifier will reject)
- [ ] Proper use of `__always_inline`
- [ ] Packed structs for network data
- [ ] Network byte order conversions (bpf_ntohl, bpf_htonl)

### Go Code
- [ ] Proper error handling (no panics in business logic)
- [ ] Logging with appropriate levels (LogDebug, LogInfo, LogError)
- [ ] Goroutine cleanup (close stopCh, ticker.Stop())
- [ ] CGO pointer safety (no Go pointers to C)
- [ ] Mutex protection for shared data
- [ ] Resource cleanup (defer close(), defer unlock())

### Integration
- [ ] XFRM netlink subscription error handling
- [ ] eBPF map full error handling (graceful degradation)
- [ ] Feature flag instant enable/disable
- [ ] Statistics export (Prometheus integration)
- [ ] Logging consistency ([IPsec-XFRM], [DP] tags)

---

## Deployment Steps

1. **Build new loxilb with Phase 2**
   ```bash
   make clean
   make build
   ```

2. **Deploy to test environment**
   ```bash
   docker build -t loxilb:phase2 .
   docker stop llb1 && docker rm llb1
   docker run -d --name llb1 ... loxilb:phase2
   ```

3. **Enable feature flag** (optional, may be compile-time)
   ```bash
   # If using runtime config
   curl -X POST http://localhost:11111/netlox/v1/config/ipsec \
     -d '{"ebpfOffloadEnabled": true}'
   ```

4. **Create tunnel and verify**
   ```bash
   # Create tunnel via API
   curl -X POST .../ipsec/tunnels -d '{...}'
   
   # Check SA in kernel
   docker exec llb1 ip xfrm state
   
   # Check SA in eBPF
   docker exec llb1 bpftool map dump name ipsec_sa_map
   ```

5. **Run tests**
   ```bash
   cd cicd/secgw1
   ./validation-phase2.sh
   ./benchmark-phase2.sh
   ```

---

## Next Steps

**After Implementation:**
1. **Read Part 4:** [Edge Cases & Error Handling](PHASE2_DESIGN_4_EDGE_CASES.md)
2. **Read Part 5:** [Release Strategy & Deployment](PHASE2_DESIGN_5_RELEASE.md)
3. **Read Part 6:** [Testing & Validation](PHASE2_DESIGN_6_TESTING.md)
4. **Read Part 7:** [Monitoring & Operations](PHASE2_DESIGN_7_MONITORING.md)

**Production Deployment:**
- Follow gradual rollout plan (10% → 100%)
- Monitor metrics continuously
- Be ready for instant rollback

---

**Document Status:** ✅ Implementation-ready  
**Estimated Duration:** 6 weeks  
**Dependencies:** Phase 1 completed, loxilb build environment setup  
**Risk Level:** Low (with comprehensive testing and fallback)
