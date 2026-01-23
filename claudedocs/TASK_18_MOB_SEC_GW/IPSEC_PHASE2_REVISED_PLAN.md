# IPsec Phase 2 - eBPF Offload Implementation Plan (Revised)

**Document Version:** 2.1  
**Date:** January 17, 2026  
**Related:** [Phase 1 Summary](IPSEC_PHASE1_COMPLETION_SUMMARY.md) | [Architecture](IPSEC_OFFLOAD_ARCHITECTURE.md) | [Original Plan](IPSEC_OFFLOAD_IMPLEMENTATION_PLAN.md) | **[Production Ready Guide](IPSEC_PHASE2_PRODUCTION_READY.md)** ⭐

---

## Revision Overview

This document revises the original Phase 2 plan based on:
1. **Completed Phase 1 implementation** - Real strongSwan integration patterns
2. **loxilb eBPF architecture** - Actual data plane design (llb_kern_entry.c, llb_kern_cdefs.h)
3. **Practical constraints** - VTI usage, kernel XFRM reliance, deployment realities

**Key Changes:**
- ✅ No user-space crypto plugins initially (keep kernel XFRM)
- ✅ Focus on ESP fast-path bypass with SA lookup
- ✅ Leverage existing loxilb eBPF infrastructure (maps, helper functions)
- ✅ Integrate with current connection tracking (CT) system
- ✅ Support VTI-based deployments (most common in production)

---

## Phase 2 Goals (Revised)

### Primary Objective
**Add eBPF fast-path bypass for ESP packets to reduce kernel overhead**

### Specific Deliverables
1. ✅ **ESP packet detection** in XDP/TC entry point
2. ✅ **SA lookup** via eBPF hash map (SPI-indexed)
3. ✅ **XFRM SA synchronization** from kernel → eBPF maps
4. ✅ **Fast-path bypass** for established SAs (redirect to kernel XFRM bypass)
5. ✅ **Statistics collection** (bytes, packets per SA)
6. ✅ **CICD validation** with performance benchmarks

### Non-Goals (Deferred to Phase 3)
- ❌ User-space crypto (AES-GCM, etc.)
- ❌ Hardware offload plugins (QAT, DPAA2)
- ❌ Full inline ESP decryption in eBPF

---

## Technical Approach

### Architecture: SA Lookup + Kernel Bypass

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
       __u32 spi;
       __u32 seq;
       __u8  iv[...];
   };
   ↓
4. Lookup SA in ipsec_sa_map (BPF_MAP_TYPE_HASH)
   struct ipsec_sa_key key = { .spi = spi };
   sa = bpf_map_lookup_elem(&ipsec_sa_map, &key);
   ↓
5. Decision:
   - SA not found → pass to kernel (XDP_PASS)
   - SA state == REKEYING → pass to kernel
   - SA state == ESTABLISHED → fast-path bypass
   ↓
6. Fast-path bypass options:
   
   Option A: XDP_PASS with mark (current Phase 2 scope)
   - Set skb mark = sa->mark (e.g., 100 for vti100)
   - Update per-SA statistics
   - Pass to kernel XFRM (XDP_PASS)
   - Kernel decrypts, routes via VTI
   - Benefit: Avoid CT table lookup overhead in eBPF
   
   Option B: Inline decryption (Phase 3)
   - Decrypt ESP in eBPF (AES-GCM)
   - Remove ESP header/trailer
   - Pass inner packet to llb_kern_compose.c
   - Benefit: Full kernel bypass

7. Continue to existing loxilb pipeline
   ↓
   Connection Tracking (CT) → NAT → Load Balancing → Forward
```

### Why Not Inline Crypto in Phase 2?

**Reasons:**
1. **eBPF instruction limit** - AES-GCM too complex for eBPF verifier
2. **Kernel XFRM works well** - Hardware offload (NIC-based) already available
3. **VTI integration** - Most deployments use VTI interfaces (requires kernel)
4. **Reduced risk** - SA lookup + bypass is low-risk, high-value improvement

**Phase 2 Performance Gain:**
- Estimated: **20-30% throughput improvement**
- Reason: Avoid eBPF CT lookup for ESP packets (bypass directly to kernel XFRM)
- Phase 3 (inline crypto): **10x improvement** (full kernel bypass)

---

## Implementation Plan

### Week 1-2: eBPF Data Structures

#### Task 1.1: Define SA Map Schema

**File:** `loxilb-ebpf/common/llb_dpapi.h`

**Tasks:**
- [ ] Define `ipsec_sa_key_t` structure (SPI-based key)
- [ ] Define `ipsec_sa_dat_t` structure (SA metadata)
- [ ] Define `ipsec_stats_key_t` / `ipsec_stats_dat_t`
- [ ] Add map size constants

**Code:**
```c
// IPsec SA map key (SPI-indexed)
typedef struct ipsec_sa_key {
  __u32 spi;              // Security Parameter Index (32-bit)
} __attribute__((packed)) ipsec_sa_key_t;

// IPsec SA map data
typedef struct ipsec_sa_dat {
  __u32 tunnel_id;        // Internal tunnel ID
  __u32 mark;             // VTI mark (e.g., 100 for vti100)
  __u8  direction;        // 0 = inbound, 1 = outbound
  __u8  state;            // 0 = established, 1 = rekeying, 2 = expired
  __u8  encryption;       // Algorithm ID (AES-128-GCM = 1, etc.)
  __u8  reserved;
  __u32 lifetime_hard;    // Hard lifetime (seconds)
  __u64 installed_time;   // ktime_get_ns() when SA was installed
  __be32 src_ip;          // Local IP
  __be32 dst_ip;          // Remote IP
  __u16 src_port;         // UDP encap (4500) or 0
  __u16 dst_port;
  __u32 seq_num;          // Expected sequence number (anti-replay)
  __u32 replay_window;    // Replay window size (64/256)
} __attribute__((packed)) ipsec_sa_dat_t;

// Statistics per SA
typedef struct ipsec_stats_key {
  __u32 spi;
} __attribute__((packed)) ipsec_stats_key_t;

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

// Map size constants
#define LLB_IPSEC_SA_MAP_ENTRIES     102400  // 100K SAs
#define LLB_IPSEC_STATS_MAP_ENTRIES  102400
```

**Deliverable:** Header file with SA data structures

---

#### Task 1.2: Define eBPF Maps

**File:** `loxilb-ebpf/kernel/llb_kern_cdefs.h`

**Tasks:**
- [ ] Add `ipsec_sa_map` declaration (BPF_MAP_TYPE_HASH)
- [ ] Add `ipsec_stats_map` declaration (BPF_MAP_TYPE_PERCPU_HASH)
- [ ] Follow existing loxilb map pattern

**Code:**
```c
// Follow existing pattern in llb_kern_cdefs.h
#ifdef HAVE_LEGACY_BPF_MAPS

// IPsec SA map (SPI → SA metadata)
struct bpf_map_def SEC("maps") ipsec_sa_map = {
  .type = BPF_MAP_TYPE_HASH,
  .key_size = sizeof(struct ipsec_sa_key),
  .value_size = sizeof(struct ipsec_sa_dat),
  .max_entries = LLB_IPSEC_SA_MAP_ENTRIES,
};

// IPsec statistics (per-CPU for performance)
struct bpf_map_def SEC("maps") ipsec_stats_map = {
  .type = BPF_MAP_TYPE_PERCPU_HASH,
  .key_size = sizeof(struct ipsec_stats_key),
  .value_size = sizeof(struct ipsec_stats_dat),
  .max_entries = LLB_IPSEC_STATS_MAP_ENTRIES,
};

#endif // HAVE_LEGACY_BPF_MAPS
```

**Note:** loxilb uses legacy BPF map definitions (not BTF). Follow existing patterns in `llb_kern_cdefs.h`.

**Deliverable:** eBPF map declarations

---

### Week 3-4: eBPF Fast-Path Implementation

#### Task 2.1: ESP Packet Detection

**File:** `loxilb-ebpf/kernel/llb_kern_entry.c` (modify existing)

**Tasks:**
- [ ] Add ESP protocol check in `dp_ing_pass_main()`
- [ ] Extract SPI from ESP header
- [ ] Call SA lookup function
- [ ] Integrate with existing packet flow

**Code:**
```c
// In dp_ing_pass_main() after IP header parsing

// Check for ESP protocol (IPPROTO_ESP = 50)
if (iph->protocol == IPPROTO_ESP) {
  return dp_do_ipsec_esp_inbound(ctx, xf);
}
```

**Deliverable:** ESP detection in main XDP entry point

---

#### Task 2.2: SA Lookup and Fast-Path

**File:** `loxilb-ebpf/kernel/llb_kern_ipsec.c` (new file)

**Tasks:**
- [ ] Create new file following loxilb patterns
- [ ] Implement `dp_do_ipsec_esp_inbound()`
- [ ] SA lookup logic
- [ ] Statistics update
- [ ] Fast-path bypass decision

**Code:**
```c
/*
 * Copyright (c) 2022 NetLOX Inc
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * ...
 */

#include "llb_kern_compose.h"

// ESP header structure (RFC 4303)
struct esp_hdr {
  __u32 spi;              // Security Parameters Index
  __u32 seq;              // Sequence Number
  // IV and encrypted payload follow
} __attribute__((packed));

/**
 * dp_do_ipsec_esp_inbound - Fast-path processing for ESP packets
 * @ctx: XDP context
 * @xf: Packet metadata
 * 
 * Returns:
 *   XDP_PASS: Pass to kernel XFRM for decryption
 *   XDP_DROP: Invalid packet
 */
static int __always_inline
dp_do_ipsec_esp_inbound(void *ctx, struct xfi *xf)
{
  struct esp_hdr *esph;
  struct ipsec_sa_key key;
  struct ipsec_sa_dat *sa;
  struct ipsec_stats_key stats_key;
  struct ipsec_stats_dat *stats, zero_stats = {0};
  __u32 spi;
  __u64 now;
  
  // Parse ESP header (right after IP header)
  esph = DP_TC_PTR(DP_PDATA(ctx) + xf->pm.l3_off + xf->pm.l3_len);
  if (esph + 1 > DP_TC_PTR(DP_PDATA_END(ctx))) {
    LLBS_PPLN_DROP(xf);
    return XDP_DROP;
  }
  
  // Extract SPI (network byte order)
  spi = bpf_ntohl(esph->spi);
  
  // Lookup SA in eBPF map
  key.spi = spi;
  sa = bpf_map_lookup_elem(&ipsec_sa_map, &key);
  
  if (!sa) {
    // SA not found in eBPF map
    // This is normal for:
    // - IKE negotiation packets
    // - New SAs not yet synced from kernel
    // - Rekeying in progress
    LLBS_PPLN_TRAPC(xf, LLB_PIPE_RC_IPSEC_NOENT);
    return XDP_PASS;  // Let kernel handle it
  }
  
  // Check SA state
  if (sa->state != 0) {  // 0 = ESTABLISHED
    // SA in rekeying or expired state
    LLBS_PPLN_TRAPC(xf, LLB_PIPE_RC_IPSEC_REKEY);
    return XDP_PASS;
  }
  
  // Check lifetime
  now = bpf_ktime_get_ns();
  if (now > sa->installed_time + (sa->lifetime_hard * 1000000000ULL)) {
    // SA expired (hard lifetime exceeded)
    LLBS_PPLN_TRAPC(xf, LLB_PIPE_RC_IPSEC_EXPIRED);
    return XDP_PASS;
  }
  
  // Update per-SA statistics
  stats_key.spi = spi;
  stats = bpf_map_lookup_elem(&ipsec_stats_map, &stats_key);
  if (!stats) {
    bpf_map_update_elem(&ipsec_stats_map, &stats_key, &zero_stats, BPF_NOEXIST);
    stats = bpf_map_lookup_elem(&ipsec_stats_map, &stats_key);
  }
  
  if (stats) {
    __sync_fetch_and_add(&stats->packets_in, 1);
    __sync_fetch_and_add(&stats->bytes_in, xf->pm.py_bytes);
    stats->last_updated = now;
  }
  
  // Set skb mark for VTI routing (kernel will use this)
  // This associates the packet with the correct VTI interface
  xf->pm.dp_mark = sa->mark;
  
  // Fast-path bypass: pass to kernel XFRM
  // Kernel will:
  // 1. Decrypt ESP using hardware offload (if available)
  // 2. Route via VTI interface (using mark)
  // 3. Pass to loxilb for load balancing
  LLBS_PPLN_TRAPC(xf, LLB_PIPE_RC_IPSEC_FP);
  return XDP_PASS;
}
```

**Deliverable:** ESP fast-path implementation

---

### Week 5: Control Plane Integration

#### Task 3.1: XFRM SA Synchronization

**File:** `pkg/loxinet/ipsec_xfrm.go` (new)

**Tasks:**
- [ ] Implement XFRM netlink monitoring
- [ ] Sync SAs to eBPF map when created/deleted
- [ ] Handle SA state changes (rekeying)
- [ ] Monitor SA expiration

**Code:**
```go
package loxinet

import (
	"fmt"
	"time"
	
	"github.com/vishvananda/netlink"
	nlp "github.com/vishvananda/netlink"
	
	cmn "github.com/loxilb-io/loxilb/common"
	tk "github.com/loxilb-io/loxilib"
)

// IPsecXFRMMonitor - Monitor kernel XFRM state and sync to eBPF
type IPsecXFRMMonitor struct {
	ipsec *IPsecH
	dp    *DpEbpfH
	stopCh chan struct{}
}

// Start - Start XFRM monitoring goroutine
func (m *IPsecXFRMMonitor) Start() {
	m.stopCh = make(chan struct{})
	
	go m.monitorXFRMState()
	go m.periodicSARefresh()
	
	tk.LogIt(tk.LogInfo, "[IPsec-XFRM] Monitor started\n")
}

// Stop - Stop monitoring
func (m *IPsecXFRMMonitor) Stop() {
	close(m.stopCh)
}

// monitorXFRMState - Listen for XFRM netlink events
func (m *IPsecXFRMMonitor) monitorXFRMState() {
	// Subscribe to XFRM state updates
	ch := make(chan netlink.XfrmStateUpdate)
	done := make(chan struct{})
	defer close(done)
	
	if err := netlink.XfrmStateSubscribe(ch, done); err != nil {
		tk.LogIt(tk.LogError, "[IPsec-XFRM] Subscribe failed: %v\n", err)
		return
	}
	
	tk.LogIt(tk.LogInfo, "[IPsec-XFRM] Subscribed to kernel XFRM events\n")
	
	for {
		select {
		case update := <-ch:
			m.handleXFRMUpdate(update)
		case <-m.stopCh:
			return
		}
	}
}

// handleXFRMUpdate - Process XFRM state change
func (m *IPsecXFRMMonitor) handleXFRMUpdate(update netlink.XfrmStateUpdate) {
	state := update.XfrmState
	
	switch update.Type {
	case netlink.XfrmStateAdd, netlink.XfrmStateUpdate:
		// New SA or SA update
		m.syncSAToEBPF(state)
		
	case netlink.XfrmStateDelete:
		// SA deleted
		m.removeSAFromEBPF(state.Spi)
	}
}

// syncSAToEBPF - Sync SA from kernel XFRM to eBPF map
func (m *IPsecXFRMMonitor) syncSAToEBPF(state *netlink.XfrmState) {
	// Match SA with our tunnel
	tunnel := m.findTunnelBySPI(state.Spi)
	if tunnel == nil {
		// SA not managed by us
		return
	}
	
	// Determine SA state
	saState := uint8(0)  // ESTABLISHED
	now := time.Now().Unix()
	if state.Limits.TimeSoft > 0 && now > state.Limits.TimeSoft {
		saState = 1  // REKEYING
	}
	if state.Limits.TimeHard > 0 && now > state.Limits.TimeHard {
		saState = 2  // EXPIRED
	}
	
	// Build eBPF SA entry
	sa := &IPsecSAEntry{
		SPI:           state.Spi,
		TunnelID:      tunnel.ID,
		Mark:          tunnel.Mark,
		Direction:     getDirection(state),
		State:         saState,
		Encryption:    getEncryptionID(state.Crypt.Name),
		LifetimeHard:  uint32(state.Limits.TimeHard),
		InstalledTime: uint64(state.Limits.TimeUse * 1000000000),
		SrcIP:         ipToU32(state.Src),
		DstIP:         ipToU32(state.Dst),
		SeqNum:        state.Seq,
		ReplayWindow:  state.ReplayWindow,
	}
	
	// Add to eBPF map via CGO
	if err := m.dp.DpIPsecSAAdd(sa); err != nil {
		tk.LogIt(tk.LogError, "[IPsec-XFRM] SA sync failed (SPI 0x%08x): %v\n", state.Spi, err)
	} else {
		tk.LogIt(tk.LogDebug, "[IPsec-XFRM] SA synced (SPI 0x%08x, mark %d)\n", state.Spi, tunnel.Mark)
	}
}

// removeSAFromEBPF - Remove SA from eBPF map
func (m *IPsecXFRMMonitor) removeSAFromEBPF(spi int) {
	if err := m.dp.DpIPsecSADelete(uint32(spi)); err != nil {
		tk.LogIt(tk.LogError, "[IPsec-XFRM] SA delete failed (SPI 0x%08x): %v\n", spi, err)
	} else {
		tk.LogIt(tk.LogDebug, "[IPsec-XFRM] SA removed (SPI 0x%08x)\n", spi)
	}
}

// periodicSARefresh - Refresh all SAs every 30 seconds
func (m *IPsecXFRMMonitor) periodicSARefresh() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	
	for {
		select {
		case <-ticker.C:
			m.refreshAllSAs()
		case <-m.stopCh:
			return
		}
	}
}

// refreshAllSAs - Query all SAs from kernel and sync
func (m *IPsecXFRMMonitor) refreshAllSAs() {
	states, err := netlink.XfrmStateList(netlink.FAMILY_ALL)
	if err != nil {
		tk.LogIt(tk.LogError, "[IPsec-XFRM] SA list failed: %v\n", err)
		return
	}
	
	tk.LogIt(tk.LogDebug, "[IPsec-XFRM] Refreshing %d SAs\n", len(states))
	
	for _, state := range states {
		m.syncSAToEBPF(&state)
	}
}

// findTunnelBySPI - Find tunnel matching SPI
func (m *IPsecXFRMMonitor) findTunnelBySPI(spi int) *cmn.IPsecTunnel {
	m.ipsec.mutex.RLock()
	defer m.ipsec.mutex.RUnlock()
	
	// Match by IP addresses (kernel doesn't track tunnel names)
	for _, tunnel := range m.ipsec.tunnels {
		// This is simplified; real implementation needs better matching
		// Options:
		// 1. Track SPI → tunnel mapping when tunnel created
		// 2. Match by (src_ip, dst_ip) pair
		// 3. Use XFRM marks
		return tunnel  // Placeholder
	}
	
	return nil
}

// Helper functions
func getDirection(state *netlink.XfrmState) uint8 {
	// Determine direction from state flags or addresses
	return 0  // Placeholder
}

func getEncryptionID(name string) uint8 {
	// Map algorithm name to ID
	switch name {
	case "aes-gcm(aes)":
		return 1
	case "cbc(aes)":
		return 2
	default:
		return 0
	}
}

func ipToU32(ip net.IP) uint32 {
	ip4 := ip.To4()
	return binary.BigEndian.Uint32(ip4)
}
```

**Deliverable:** XFRM → eBPF synchronization

---

#### Task 3.2: eBPF Map Operations (CGO)

**File:** `pkg/loxinet/dpebpf_linux.go` (modify existing)

**Tasks:**
- [ ] Add `DpIPsecSAAdd()` function (CGO wrapper)
- [ ] Add `DpIPsecSADelete()` function
- [ ] Add `DpIPsecStatsGet()` function
- [ ] Follow existing pattern (e.g., `DpCtAdd()`)

**Code:**
```go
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
	dat.seq_num = C.__u32(sa.SeqNum)
	dat.replay_window = C.__u32(sa.ReplayWindow)
	
	// Add to eBPF map
	ret := C.llb_add_map_elem(C.LL_DP_IPSEC_SA_MAP, unsafe.Pointer(&key), unsafe.Pointer(&dat))
	if ret != 0 {
		tk.LogIt(tk.LogDebug, "[DP] IPsec SA add[NOK] SPI 0x%08x\n", sa.SPI)
		return EbpfErrIPsecSAAdd
	}
	
	tk.LogIt(tk.LogDebug, "[DP] IPsec SA add[OK] SPI 0x%08x mark %d\n", sa.SPI, sa.Mark)
	return nil
}

// DpIPsecSADelete - Delete SA from eBPF map
func (dp *DpEbpfH) DpIPsecSADelete(spi uint32) error {
	var key C.struct_ipsec_sa_key
	key.spi = C.__u32(spi)
	
	ret := C.llb_del_map_elem(C.LL_DP_IPSEC_SA_MAP, unsafe.Pointer(&key))
	if ret != 0 {
		return EbpfErrIPsecSADel
	}
	
	tk.LogIt(tk.LogDebug, "[DP] IPsec SA del[OK] SPI 0x%08x\n", spi)
	return nil
}

// DpIPsecStatsGet - Get statistics for all SAs
func (dp *DpEbpfH) DpIPsecStatsGet() (map[uint32]*IPsecSAStats, error) {
	// Iterate eBPF map (per-CPU map aggregation)
	// This is complex; see existing dp_stats_get_map() for pattern
	// Return map[SPI]Stats
	return nil, nil  // Placeholder
}
```

**Deliverable:** CGO bindings for eBPF maps

---

### Week 6: Testing and Validation

#### Task 4.1: CICD Test Extension

**Directory:** `cicd/secgw1/` (extend existing)

**Tasks:**
- [ ] Extend `validation.sh` with eBPF checks
- [ ] Verify SA synchronization to eBPF maps
- [ ] Test statistics collection
- [ ] Performance benchmarking

**Test Additions:**
```bash
#!/bin/bash
# cicd/secgw1/validation-phase2.sh

echo "========================================="
echo "IPsec Phase 2 eBPF Fast-Path Validation"
echo "========================================="

# 1. Verify eBPF maps loaded
echo "Checking eBPF map presence..."
if ! docker exec llb1 bpftool map list | grep -q "ipsec_sa_map"; then
  echo "FAIL: ipsec_sa_map not found"
  exit 1
fi
echo "PASS: eBPF maps loaded"

# 2. Create tunnel via API
docker exec llb1 curl -X POST http://localhost:11111/netlox/v1/config/ipsec/tunnels -d '{...}'
sleep 10

# 3. Check SA synced to eBPF
echo "Checking eBPF SA synchronization..."
SA_COUNT=$(docker exec llb1 bpftool map dump name ipsec_sa_map | grep -c "key:")
if [ "$SA_COUNT" -lt 2 ]; then
  echo "FAIL: Expected 2+ SAs in eBPF map, got $SA_COUNT"
  exit 1
fi
echo "PASS: $SA_COUNT SAs synced to eBPF"

# 4. Send traffic and verify statistics
echo "Sending test traffic..."
docker exec lh1 curl http://20.20.20.1:2020

# Check eBPF stats
STATS=$(docker exec llb1 curl -s http://localhost:11111/netlox/v1/config/ipsec/stats)
PACKETS=$(echo "$STATS" | jq '.totalPacketsIn')
if [ "$PACKETS" -gt 0 ]; then
  echo "PASS: eBPF statistics updated ($PACKETS packets)"
else
  echo "FAIL: No statistics collected"
  exit 1
fi

# 5. Performance benchmark
echo "Running performance benchmark..."
docker exec lh1 iperf3 -c 20.20.20.1 -t 10 -P 4
```

**Deliverable:** Extended CICD validation

---

## Performance Targets (Phase 2)

**Expected Improvements:**
- **Throughput:** 10 Gbps → **12 Gbps** (+20%)
- **Latency:** 50µs → **40µs** (-20%)
- **CPU:** 80% → **65%** (-19%)

**Measurement Method:**
- Use iperf3 over IPsec tunnel
- Measure before/after eBPF bypass
- Compare with secgw1 baseline tests

---

## Rollout Plan

### Step 1: Feature Flag
Add config option to enable/disable eBPF offload:
```bash
POST /config/ipsec
{
  "fastPathEnabled": true  // Enable eBPF bypass (Phase 2)
}
```

### Step 2: Phased Deployment
1. Week 1-2: Data structures + compilation
2. Week 3-4: eBPF fast-path implementation
3. Week 5: Control plane integration
4. Week 6: Validation and performance testing

### Step 3: Production Rollout
- Enable in test environments first
- Monitor SA synchronization logs
- Validate throughput improvements
- Roll out to production with feature flag

---

## Risks and Mitigation

### Risk 1: SA Sync Lag
**Problem:** eBPF map not updated before first packet arrives  
**Mitigation:** XDP_PASS to kernel if SA not found (graceful fallback)

### Risk 2: XFRM Netlink Compatibility
**Problem:** Kernel version differences in XFRM netlink API  
**Mitigation:** Test on Ubuntu 20.04/22.04 (most common)

### Risk 3: VTI Mark Mismatch
**Problem:** VTI mark not set correctly, routing fails  
**Mitigation:** Validate mark in CICD tests, log mismatches

---

## Phase 3 Preview

**After Phase 2 completion, Phase 3 will add:**
1. Inline ESP decryption in eBPF (AES-GCM)
2. Hardware offload plugin architecture (QAT, DPAA2)
3. Full kernel bypass (10x performance)
4. Advanced features: UDP encapsulation (NAT-T), IPv6

**Estimated Phase 3 Duration:** 8 weeks

---

## Production Readiness Considerations

**⭐ See:** **[IPSEC_PHASE2_PRODUCTION_READY.md](IPSEC_PHASE2_PRODUCTION_READY.md)** for comprehensive production deployment guide.

**Key Topics Covered:**
1. **eBPF Map Lifecycle Management**
   - Initialization and verification
   - SA entry lifecycle (create, update, delete)
   - Memory leak prevention (periodic audits)
   - Orphaned entry cleanup

2. **Closed ESP Cases - Edge Case Handling**
   - SA deletion during traffic (graceful XDP_PASS)
   - Rekeying overlap (both SAs coexist)
   - Stale SPI reuse detection
   - "Fail open, not closed" principle

3. **Release Strategy**
   - Feature flag system (instant enable/disable)
   - Gradual rollout plan (10% → 100%)
   - Instant rollback procedure (no restart)
   - Monitoring integration (Prometheus)

4. **Error Handling & Recovery**
   - Sync failure retry logic
   - Map full emergency cleanup
   - Transient error handling

5. **Testing Strategy**
   - Unit tests (lifecycle, collisions, capacity)
   - Integration tests (sync, rekey, audit, rollback)
   - Memory leak detection
   - Performance validation

6. **Production Checklist**
   - Pre-deployment verification
   - Deployment steps
   - Post-deployment monitoring

---

## Conclusion

Phase 2 focuses on **practical, low-risk improvements** by adding eBPF SA lookup and fast-path bypass without complex crypto operations. This aligns with loxilb's architecture and provides measurable performance gains while maintaining kernel XFRM reliability.

**Key Principles:**
- ✅ Leverage existing eBPF infrastructure
- ✅ Minimize code complexity
- ✅ Graceful fallback to kernel (XDP_PASS)
- ✅ Incremental delivery with validation
- ✅ Production-ready by Week 6

**Production Ready:** See [IPSEC_PHASE2_PRODUCTION_READY.md](IPSEC_PHASE2_PRODUCTION_READY.md) for:
- eBPF map lifecycle management
- Closed ESP case handling
- Release and rollback strategy
- Comprehensive testing plan
