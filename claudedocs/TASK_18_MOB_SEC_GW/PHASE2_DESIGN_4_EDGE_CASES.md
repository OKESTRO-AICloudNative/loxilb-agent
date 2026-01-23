# IPsec Phase 2 - Edge Cases & Error Handling

**Document Version:** 1.0  
**Date:** January 17, 2026  
**Series:** Phase 2 Implementation Design (Part 4/7)  
**Related:** [Part 3: Implementation](PHASE2_DESIGN_3_IMPLEMENTATION.md) | [Part 5: Release Strategy](PHASE2_DESIGN_5_RELEASE.md)

---

## Overview

This document covers production edge cases and error handling strategies for Phase 2 eBPF offload, specifically addressing "closed ESP cases" mentioned in production readiness requirements.

**Key Scenarios:**
1. SA deletion during active traffic
2. Rekeying overlap (old + new SA coexistence)
3. SPI collision/reuse
4. XFRM sync lag
5. Map capacity exhaustion
6. Netlink event loss

---

## 1. SA Deletion During Traffic

### Scenario

```
Timeline:
T=0     ESP packet in flight (SPI=0x1234)
T=1ms   Admin deletes tunnel → SA deleted from kernel
T=2ms   XFRM delete event processed → SA removed from eBPF
T=3ms   Packet arrives at XDP (SA lookup fails)
```

### Challenge
**Packet arrives after SA deleted but before eBPF map updated**

### Solution: Graceful Fallback

```c
// File: loxilb-ebpf/kernel/llb_kern_ipsec.c

static int __always_inline
dp_do_ipsec_esp_inbound(void *ctx, struct xfi *xf)
{
    struct ipsec_sa_key key;
    struct ipsec_sa_dat *sa;
    __u32 spi;
    
    // Extract SPI
    spi = extract_esp_spi(ctx, xf);
    if (spi == 0) {
        LLBS_PPLN_DROP(xf);
        return XDP_DROP;  // Malformed ESP
    }
    
    // Lookup SA
    key.spi = spi;
    sa = bpf_map_lookup_elem(&ipsec_sa_map, &key);
    
    if (!sa) {
        // SA not found - NORMAL CASES:
        // 1. Deleted during traffic (this scenario)
        // 2. IKE negotiation (no SA exists yet)
        // 3. New SA not yet synced from kernel
        // 4. Manual strongSwan config (not managed by us)
        
        LLBS_PPLN_TRAPC(xf, LLB_PIPE_RC_IPSEC_NOENT);
        
        // ✅ GRACEFUL: Pass to kernel (NOT DROP)
        // Kernel will:
        // - Handle IKE negotiation packets
        // - Process packets with just-created SA
        // - Send ICMP "SA not found" if truly deleted
        return XDP_PASS;
    }
    
    // Continue fast-path...
}
```

### Why XDP_PASS, Not XDP_DROP?

**Reasons:**
1. **IKE negotiation** - ESP packets during negotiation have no SA yet (normal)
2. **Sync lag** - Kernel created SA, eBPF not updated yet (100ms window)
3. **Race condition** - SA deleted while packets in flight (this scenario)
4. **Manual config** - strongSwan tunnels not created via loxilb API

**Result:**
- ✅ Zero packet loss during SA deletion
- ✅ No false positives (IKE packets work)
- ✅ Kernel is fail-safe (authoritative source of truth)

---

## 2. Rekeying Overlap

### Scenario

```
Timeline:
T=0s      Old SA (SPI=0x1234) ESTABLISHED
T=3300s   Old SA soft lifetime → start rekey
T=3301s   New SA (SPI=0x5678) negotiated
T=3301s-3600s:  OVERLAP PERIOD
          - Outbound: Use new SA (0x5678)
          - Inbound: Accept BOTH old (0x1234) and new (0x5678)
T=3600s   Old SA hard lifetime → deleted
```

### Challenge
**Two SAs with different SPIs exist simultaneously for same tunnel**

### Solution: Dual SA Support

#### eBPF Map State

```
ipsec_sa_map contents during overlap:

Entry 1:
  key:   { spi: 0x1234 }
  value: { tunnel_id: 1, mark: 100, state: 1 (REKEYING), ... }

Entry 2:
  key:   { spi: 0x5678 }
  value: { tunnel_id: 1, mark: 100, state: 0 (ESTABLISHED), ... }
```

**Note:** Same `tunnel_id` and `mark`, but different SPIs.

#### eBPF Handling

```c
// Old SA (0x1234) - marked REKEYING
if (sa->state == IPSEC_SA_STATE_REKEYING) {
    // Still valid for this packet, but being replaced
    // Let kernel handle (it knows about both SAs)
    LLBS_PPLN_TRAPC(xf, LLB_PIPE_RC_IPSEC_REKEY);
    return XDP_PASS;
}

// New SA (0x5678) - fully established
if (sa->state == IPSEC_SA_STATE_ESTABLISHED) {
    // Fast-path enabled
    xf->pm.dp_mark = sa->mark;
    update_ipsec_stats(spi, xf);
    return XDP_PASS;
}
```

#### Control Plane Handling

```go
// File: pkg/loxinet/ipsec_xfrm.go

// updateSAInEBPF - Mark old SA as REKEYING
func (m *IPsecXFRMMonitor) updateSAInEBPF(state *netlink.XfrmState) {
    spi := uint32(state.Spi)
    now := time.Now().Unix()
    
    // Check if approaching expiration
    if state.Limits.TimeSoft > 0 && now >= state.Limits.TimeSoft {
        // Soft lifetime reached (usually hard - 300s)
        tk.LogIt(tk.LogInfo, "[IPsec-XFRM] SA 0x%08x entering REKEYING state\n", spi)
        
        // Update state in eBPF map
        m.syncSAToEBPF(state, SAStateRekeying)
        
        // ✅ DO NOT DELETE old SA yet
        // Kernel may still use it for:
        // - Inbound packets with old SPI (in flight)
        // - Retransmissions from peer (didn't receive new SA yet)
    }
}

// handleXFRMUpdate - Handle new SA creation during rekey
func (m *IPsecXFRMMonitor) handleXFRMUpdate(update netlink.XfrmStateUpdate) {
    state := update.XfrmState
    spi := uint32(state.Spi)
    
    if update.Type == netlink.XfrmStateAdd {
        // New SA created
        tunnel := m.findTunnelBySrcDst(state.Src, state.Dst)
        if tunnel == nil {
            return
        }
        
        // Check if this is a rekey (another SA exists for same tunnel)
        existingSAs := m.findSAsByTunnel(tunnel.ID)
        if len(existingSAs) > 0 {
            tk.LogIt(tk.LogInfo, "[IPsec-XFRM] Rekey detected: tunnel=%d, old_spis=%v, new_spi=0x%08x\n",
                tunnel.ID, existingSAs, spi)
        }
        
        // Add new SA (will coexist with old SA temporarily)
        m.syncSAToEBPF(&state, SAStateEstablished)
    }
}

// Cleanup happens automatically when old SA expires
func (m *IPsecXFRMMonitor) handleXFRMUpdate(update netlink.XfrmStateUpdate) {
    if update.Type == netlink.XfrmStateExpired {
        spi := uint32(update.XfrmState.Spi)
        tk.LogIt(tk.LogInfo, "[IPsec-XFRM] Old SA expired: 0x%08x (rekeying complete)\n", spi)
        
        // Remove from eBPF (archives statistics first)
        m.removeSAFromEBPF(spi)
    }
}
```

### Key Points

- ✅ Two SAs can coexist (different SPIs, same tunnel)
- ✅ Old SA marked REKEYING (eBPF passes to kernel)
- ✅ New SA fully functional (eBPF fast-path enabled)
- ✅ Automatic cleanup when old SA expires
- ✅ Statistics preserved separately for each SA

---

## 3. SPI Collision/Reuse

### Scenario

```
Timeline:
T=0      Tunnel A created: SA with SPI=0x1234
T=3600s  Tunnel A deleted: SA removed
T=7200s  Tunnel B created: NEW SA also has SPI=0x1234 (collision!)
```

### Challenge
**SPI is 32-bit random number, collisions possible after deletion**

### Detection

```go
// File: pkg/loxinet/ipsec_xfrm.go

// syncSAToEBPF - Detect SPI reuse
func (m *IPsecXFRMMonitor) syncSAToEBPF(state *netlink.XfrmState, saState uint8) {
    spi := uint32(state.Spi)
    tunnel := m.findTunnelBySrcDst(state.Src, state.Dst)
    if tunnel == nil {
        return
    }
    
    // Check if SPI already exists
    existingSA, err := m.dp.DpIPsecSAGet(spi)
    if err == nil && existingSA != nil {
        if existingSA.TunnelID != tunnel.ID {
            // ⚠️ SPI COLLISION DETECTED
            // Same SPI, different tunnel!
            tk.LogIt(tk.LogWarning, 
                "[IPsec-XFRM] SPI collision: 0x%08x "+
                "(old_tunnel=%d %s→%s, new_tunnel=%d %s→%s)\n",
                spi, 
                existingSA.TunnelID, 
                ipToString(existingSA.SrcIP), ipToString(existingSA.DstIP),
                tunnel.ID,
                state.Src.String(), state.Dst.String())
            
            // Archive old SA statistics before overwriting
            oldStats, _ := m.dp.DpIPsecStatsGet(spi)
            if oldStats != nil {
                m.exportFinalStats(spi, existingSA.TunnelID, oldStats)
                tk.LogIt(tk.LogInfo, 
                    "[IPsec-Stats] Archived stats for overwritten SA: "+
                    "SPI=0x%08x, tunnel=%d, pkts=%d, bytes=%d\n",
                    spi, existingSA.TunnelID, 
                    oldStats.PacketsIn + oldStats.PacketsOut,
                    oldStats.BytesIn + oldStats.BytesOut)
            }
            
            // Clear old statistics entry
            m.dp.DpIPsecStatsDelete(spi)
        }
    }
    
    // ✅ Always overwrite (new SA takes precedence)
    // This is safe because:
    // 1. Old SA should have been deleted (kernel source of truth)
    // 2. If it wasn't deleted, kernel doesn't have it either
    // 3. New SA is authoritative
    
    sa := buildSAEntry(state, tunnel, saState)
    m.addSAWithRetry(sa)
}
```

### Mitigation

**Strategy:** Always overwrite existing entry
- ✅ Archive old statistics (no data loss)
- ✅ Log collision for audit trail
- ✅ New SA wins (kernel is authoritative)

**Why This Works:**
1. If old SA properly deleted → no collision, normal sync
2. If old SA orphaned → periodic audit will clean it up eventually
3. If true collision → new SA is correct (kernel source of truth)

---

## 4. XFRM Sync Lag

### Scenario

```
Timeline:
T=0ms   IKE negotiation completes
T=1ms   Kernel creates SA (SPI=0x5678)
T=2ms   First ESP packet arrives at XDP
T=3ms   XFRM netlink event processed
T=4ms   SA synced to eBPF map
```

**Gap:** 2ms window where kernel has SA but eBPF doesn't

### Challenge
**Packet arrives before SA synced to eBPF map**

### Solution: XDP_PASS Fallback

```c
// eBPF code (llb_kern_ipsec.c)

if (!sa) {
    // SA not found - could be sync lag
    // Packet will be processed by kernel XFRM
    // Next packet (4ms+) will hit fast-path
    LLBS_PPLN_TRAPC(xf, LLB_PIPE_RC_IPSEC_NOENT);
    return XDP_PASS;  // ✅ Graceful
}
```

### Monitoring

```go
// Track sync lag metric
func (m *IPsecXFRMMonitor) handleXFRMUpdate(update netlink.XfrmStateUpdate) {
    eventTime := time.Now()
    
    // ... sync SA to eBPF ...
    
    syncTime := time.Now()
    syncLag := syncTime.Sub(eventTime)
    
    // Export to Prometheus
    prometheus.HistogramObserve("ipsec_xfrm_sync_lag_ms", float64(syncLag.Milliseconds()))
    
    if syncLag > 100*time.Millisecond {
        tk.LogIt(tk.LogWarning, "[IPsec-XFRM] High sync lag: %v (SPI=0x%08x)\n",
            syncLag, uint32(update.XfrmState.Spi))
    }
}
```

**Expected Lag:** < 10ms (normal)  
**Alert Threshold:** > 100ms (may indicate system overload)

---

## 5. Map Capacity Exhaustion

### Scenario

```
Map size: 102,400 entries
Current: 102,399 entries (99.999% full)
Action:  Try to add new SA → fails with E2BIG
```

### Challenge
**New tunnel creation fails when map full**

### Solution: Emergency Cleanup

See [Part 2: Map Lifecycle](PHASE2_DESIGN_2_MAP_LIFECYCLE.md) for complete implementation.

**Summary Strategy:**
1. Detect `E2BIG` error on map insertion
2. Remove oldest 10% of entries (10,000 SAs)
3. Retry SA insertion
4. Alert operations team
5. Statistics archived before deletion (no data loss)

#### When This Happens

**Root Causes:**
1. **Massive deployment** - 100K+ tunnels (rare but possible)
2. **Memory leak** - Orphaned entries not cleaned up
3. **Rapid churn** - Tunnels created/deleted faster than audit interval

**Prevention:**
- Periodic audit (every 5 minutes)
- Alert at 80% capacity (warning)
- Alert at 90% capacity (critical)
- Emergency cleanup at 95%+ (automatic)

---

## 6. Netlink Event Loss

### Scenario

```
System under heavy load:
- 1000 tunnels created simultaneously
- Netlink socket buffer overflows
- Some XFRM events dropped
Result: eBPF map missing SAs
```

### Challenge
**Missed netlink events → stale eBPF map**

### Solution: Periodic Full Sync

```go
// File: pkg/loxinet/ipsec_xfrm.go

// periodicFullSync - Refresh all SAs every 30 seconds
func (m *IPsecXFRMMonitor) periodicFullSync() {
    ticker := time.NewTicker(30 * time.Second)
    defer ticker.Stop()
    
    tk.LogIt(tk.LogInfo, "[IPsec-XFRM] Starting periodic full sync (interval=30s)\n")
    
    for {
        select {
        case <-ticker.C:
            m.fullSyncKernelToEBPF()
        case <-m.stopCh:
            return
        }
    }
}

// fullSyncKernelToEBPF - Query all SAs from kernel and sync
func (m *IPsecXFRMMonitor) fullSyncKernelToEBPF() {
    startTime := time.Now()
    
    // 1. Get all SAs from kernel XFRM (source of truth)
    kernelStates, err := netlink.XfrmStateList(netlink.FAMILY_ALL)
    if err != nil {
        tk.LogIt(tk.LogError, "[IPsec-XFRM] Full sync failed (kernel read): %v\n", err)
        return
    }
    
    // 2. Get all SAs from eBPF map
    ebpfSAs, err := m.dp.DpIPsecSAGetAll()
    if err != nil {
        tk.LogIt(tk.LogError, "[IPsec-XFRM] Full sync failed (eBPF read): %v\n", err)
        return
    }
    
    // 3. Build kernel SPI set
    kernelSPIs := make(map[uint32]bool, len(kernelStates))
    for _, state := range kernelStates {
        kernelSPIs[uint32(state.Spi)] = true
    }
    
    // 4. Sync missing SAs (in kernel but not in eBPF)
    missingSAs := 0
    for _, state := range kernelStates {
        spi := uint32(state.Spi)
        
        // Check if already in eBPF
        found := false
        for _, ebpfSA := range ebpfSAs {
            if ebpfSA.SPI == spi {
                found = true
                break
            }
        }
        
        if !found {
            // Missing from eBPF - sync it
            tk.LogIt(tk.LogWarning, "[IPsec-XFRM] Missing SA detected: 0x%08x\n", spi)
            m.syncSAToEBPF(&state, SAStateEstablished)
            missingSAs++
        }
    }
    
    // 5. Remove orphaned SAs (in eBPF but not in kernel)
    orphanedSAs := 0
    for _, ebpfSA := range ebpfSAs {
        if !kernelSPIs[ebpfSA.SPI] {
            // Orphaned entry
            tk.LogIt(tk.LogWarning, "[IPsec-XFRM] Orphaned SA detected: 0x%08x\n", ebpfSA.SPI)
            m.removeSAFromEBPF(ebpfSA.SPI)
            orphanedSAs++
        }
    }
    
    duration := time.Since(startTime)
    
    tk.LogIt(tk.LogDebug, "[IPsec-XFRM] Full sync complete: "+
        "kernel=%d, ebpf=%d, added=%d, removed=%d, duration=%v\n",
        len(kernelStates), len(ebpfSAs), missingSAs, orphanedSAs, duration)
    
    // Export metrics
    prometheus.GaugeSet("ipsec_xfrm_sync_missing_sas", float64(missingSAs))
    prometheus.GaugeSet("ipsec_xfrm_sync_orphaned_sas", float64(orphanedSAs))
    prometheus.HistogramObserve("ipsec_xfrm_sync_duration_ms", float64(duration.Milliseconds()))
}
```

**Benefits:**
- ✅ Recovers from missed netlink events
- ✅ Detects netlink buffer overflows
- ✅ Self-healing system
- ✅ Low overhead (every 30s)

---

## 7. Error Handling Best Practices

### Principle: Fail Open, Not Closed

**Always prefer XDP_PASS over XDP_DROP when uncertain**

#### Examples

```c
// ✅ GOOD: Pass to kernel when unsure
if (!sa) {
    return XDP_PASS;  // Let kernel handle
}

if (sa->state == IPSEC_SA_STATE_REKEYING) {
    return XDP_PASS;  // Kernel knows about both SAs
}

if (!check_sa_lifetime(sa)) {
    return XDP_PASS;  // Kernel will send ICMP
}

// ❌ BAD: Drop when unsure (causes packet loss)
if (!sa) {
    return XDP_DROP;  // ⚠️ Breaks IKE negotiation!
}
```

### Logging Strategy

```go
// Control plane logging guidelines

// DEBUG: Normal operations, high frequency
tk.LogIt(tk.LogDebug, "[IPsec-XFRM] SA synced: SPI=0x%08x\n", spi)

// INFO: Important events, low frequency
tk.LogIt(tk.LogInfo, "[IPsec-XFRM] SA created: SPI=0x%08x, tunnel=%d\n", spi, tunnelID)

// WARNING: Recoverable issues
tk.LogIt(tk.LogWarning, "[IPsec-XFRM] SPI collision: 0x%08x\n", spi)
tk.LogIt(tk.LogWarning, "[IPsec-XFRM] High sync lag: %v\n", lag)

// ERROR: Failed operations (non-fatal)
tk.LogIt(tk.LogError, "[IPsec-XFRM] SA sync failed (retry): %v\n", err)

// CRITICAL: System-level issues
tk.LogIt(tk.LogCritical, "[IPsec-XFRM] Map near capacity: %d%%\n", utilization)
tk.LogIt(tk.LogCritical, "[IPsec-XFRM] Netlink subscription failed: %v\n", err)
```

### Metrics for Monitoring

```
# Error counters (should be near zero)
ipsec_ebpf_sa_not_found_total       # SA lookup misses
ipsec_ebpf_sa_expired_total         # Expired SA hits
ipsec_ebpf_sa_rekeying_total        # Packets during rekey
ipsec_ebpf_sync_failures_total      # Failed eBPF map updates
ipsec_ebpf_map_full_errors_total    # Map insertion failures

# Edge case detection
ipsec_xfrm_spi_collisions_total     # SPI reuse detected
ipsec_xfrm_sync_missing_sas         # Missing SAs found in full sync
ipsec_xfrm_sync_orphaned_sas        # Orphaned SAs cleaned up

# Performance monitoring
ipsec_xfrm_sync_lag_ms              # Netlink event → eBPF update time
ipsec_xfrm_sync_duration_ms         # Full sync duration
```

---

## 8. Production Scenarios

### Scenario A: High Tunnel Churn

**Problem:** 1000 tunnels/minute created and deleted

**Symptoms:**
- Periodic audit finds many orphaned entries
- Map utilization fluctuates rapidly
- Sync lag increases

**Solution:**
```go
// Increase audit frequency during churn
if detectedChurnRate > 100 {
    auditInterval = 1 * time.Minute  // Default: 5 minutes
}

// More aggressive emergency cleanup threshold
if utilizationPercent > 85.0 {  // Default: 95%
    handleMapFull()
}
```

---

### Scenario B: Kernel Overload

**Problem:** System under heavy load, netlink events delayed

**Symptoms:**
- High sync lag (> 100ms)
- Missing SA errors in logs
- Full sync finds many missing SAs

**Solution:**
```go
// Increase full sync frequency during overload
if avgSyncLag > 100*time.Millisecond {
    fullSyncInterval = 10 * time.Second  // Default: 30 seconds
    tk.LogIt(tk.LogWarning, "[IPsec-XFRM] High load detected, increasing sync frequency\n")
}
```

---

### Scenario C: Long-Running Instance

**Problem:** loxilb running for 30+ days, memory leaks accumulate

**Symptoms:**
- Slow map utilization growth (0.1%/day)
- Periodic audit finds some orphaned entries
- No obvious leak source

**Solution:**
```go
// Daily comprehensive audit (more thorough than periodic)
func (m *IPsecXFRMMonitor) dailyComprehensiveAudit() {
    ticker := time.NewTicker(24 * time.Hour)
    defer ticker.Stop()
    
    for {
        select {
        case <-ticker.C:
            tk.LogIt(tk.LogInfo, "[IPsec-XFRM] Starting daily comprehensive audit\n")
            
            // 1. Full sync (kernel → eBPF)
            m.fullSyncKernelToEBPF()
            
            // 2. Check for very old SAs (> 7 days)
            m.auditStaleSAs(7 * 24 * time.Hour)
            
            // 3. Verify statistics consistency
            m.auditStatsConsistency()
            
            // 4. Report health metrics
            m.reportHealthMetrics()
            
        case <-m.stopCh:
            return
        }
    }
}
```

---

## Summary

**Edge Cases Covered:**

✅ **SA deletion during traffic** - XDP_PASS fallback  
✅ **Rekeying overlap** - Dual SA support, state machine  
✅ **SPI collision** - Detection, statistics archival, overwrite  
✅ **XFRM sync lag** - XDP_PASS during window, monitoring  
✅ **Map capacity** - Emergency cleanup, alerts, prevention  
✅ **Netlink event loss** - Periodic full sync, self-healing  

**Design Principle:** "Fail open, not closed"
- Always prefer XDP_PASS over XDP_DROP
- Kernel XFRM is authoritative source of truth
- eBPF is optimization layer, not security layer
- Log everything, alert on anomalies

**Production Readiness:**
- All edge cases have fallback mechanisms
- Comprehensive monitoring and alerting
- Self-healing via periodic audits
- Zero packet loss guarantee

**Next:** [Part 5: Release Strategy & Deployment](PHASE2_DESIGN_5_RELEASE.md)
