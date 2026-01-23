# IPsec Phase 2 - eBPF Map Lifecycle Management

**Document Version:** 1.0  
**Date:** January 17, 2026  
**Series:** Phase 2 Implementation Design (Part 2/7)  
**Related:** [Part 1: Overview](PHASE2_DESIGN_1_OVERVIEW.md) | [Part 3: Implementation](PHASE2_DESIGN_3_IMPLEMENTATION.md)

---

## Overview

This document covers **production-grade eBPF map lifecycle management**, including initialization, SA entry lifecycle, memory leak prevention, and capacity management. These are critical for long-running production deployments.

**Key Concerns Addressed:**
1. Map initialization and verification
2. SA entry lifecycle (create → rekey → delete)
3. Memory leak prevention (orphaned entries)
4. Map capacity management (100K entry limit)
5. Stale entry cleanup across restarts

---

## 1. Map Initialization

### 1.1 Initialization Sequence

**Challenge:** Maps must be initialized and verified before first packet arrives

```go
// File: pkg/loxinet/dpebpf_linux.go

// DpEbpfInit - Initialize eBPF subsystem (existing function)
func DpEbpfInit(clusterEn, rssEn bool) *DpEbpfH {
    // ... existing initialization ...
    
    // Initialize IPsec maps (NEW - Phase 2)
    if err := dp.initIPsecMaps(); err != nil {
        tk.LogIt(tk.LogError, "[DP] IPsec map init failed: %v\n", err)
        // Decision: Continue without IPsec offload (graceful degradation)
        dp.ipsecOffloadEnabled = false
    } else {
        tk.LogIt(tk.LogInfo, "[DP] IPsec maps initialized\n")
        dp.ipsecOffloadEnabled = true
    }
    
    return dp
}

// initIPsecMaps - Verify eBPF maps are loaded and accessible
func (dp *DpEbpfH) initIPsecMaps() error {
    // 1. Check if maps exist
    saMapFd := C.llb_map_get_fd(C.LL_DP_IPSEC_SA_MAP)
    if saMapFd < 0 {
        return fmt.Errorf("ipsec_sa_map not found (fd=%d)", saMapFd)
    }
    
    statsMapFd := C.llb_map_get_fd(C.LL_DP_IPSEC_STATS_MAP)
    if statsMapFd < 0 {
        return fmt.Errorf("ipsec_stats_map not found (fd=%d)", statsMapFd)
    }
    
    tk.LogIt(tk.LogDebug, "[DP] IPsec maps found: sa_fd=%d, stats_fd=%d\n", 
        saMapFd, statsMapFd)
    
    // 2. Clear any stale entries from previous runs
    if err := dp.clearIPsecMaps(); err != nil {
        tk.LogIt(tk.LogWarning, "[DP] Failed to clear IPsec maps: %v\n", err)
        // Non-fatal: maps will be populated from XFRM
    }
    
    // 3. Verify map parameters
    if err := dp.verifyIPsecMapParams(); err != nil {
        return fmt.Errorf("map parameter mismatch: %w", err)
    }
    
    tk.LogIt(tk.LogInfo, "[DP] IPsec maps verified and cleared\n")
    
    return nil
}
```

**Key Points:**
- ✅ Non-blocking initialization (doesn't fail loxilb startup)
- ✅ Graceful degradation if maps unavailable
- ✅ Clear stale entries on startup
- ✅ Verify map schema matches code

---

### 1.2 Stale Entry Cleanup

**Challenge:** Previous loxilb instance may have left entries in maps

```go
// clearIPsecMaps - Remove all entries on startup
func (dp *DpEbpfH) clearIPsecMaps() error {
    // Iterate and delete all SA entries
    var key C.struct_ipsec_sa_key
    var nextKey C.struct_ipsec_sa_key
    
    ret := C.llb_map_get_next_key(C.LL_DP_IPSEC_SA_MAP, nil, unsafe.Pointer(&key))
    
    deletedCount := 0
    for ret == 0 {
        // Delete current key
        C.llb_del_map_elem(C.LL_DP_IPSEC_SA_MAP, unsafe.Pointer(&key))
        deletedCount++
        
        // Get next key
        ret = C.llb_map_get_next_key(C.LL_DP_IPSEC_SA_MAP, 
            unsafe.Pointer(&key), unsafe.Pointer(&nextKey))
        key = nextKey
        
        // Safety: prevent infinite loop
        if deletedCount > 150000 {
            tk.LogIt(tk.LogError, "[DP] Too many stale entries (%d), aborting\n", deletedCount)
            break
        }
    }
    
    tk.LogIt(tk.LogInfo, "[DP] Cleared %d stale SA entries\n", deletedCount)
    
    // Also clear stats map
    ret = C.llb_map_get_next_key(C.LL_DP_IPSEC_STATS_MAP, nil, unsafe.Pointer(&key))
    statsDeleted := 0
    for ret == 0 {
        C.llb_del_map_elem(C.LL_DP_IPSEC_STATS_MAP, unsafe.Pointer(&key))
        statsDeleted++
        ret = C.llb_map_get_next_key(C.LL_DP_IPSEC_STATS_MAP, 
            unsafe.Pointer(&key), unsafe.Pointer(&nextKey))
        key = nextKey
        
        if statsDeleted > 150000 {
            break
        }
    }
    
    tk.LogIt(tk.LogInfo, "[DP] Cleared %d stale stats entries\n", statsDeleted)
    
    return nil
}
```

**Why This Matters:**
- eBPF maps persist across process restarts
- Stale entries cause memory leaks
- Wrong SA metadata leads to packet drops
- Clean slate ensures consistency

---

### 1.3 Schema Verification

**Challenge:** eBPF recompilation can change struct sizes

```go
// verifyIPsecMapParams - Sanity check map configuration
func (dp *DpEbpfH) verifyIPsecMapParams() error {
    // Use bpf_obj_get_info_by_fd to query map metadata
    var info C.struct_bpf_map_info
    var infoLen C.__u32 = C.__u32(unsafe.Sizeof(info))
    
    saMapFd := C.llb_map_get_fd(C.LL_DP_IPSEC_SA_MAP)
    ret := C.bpf_obj_get_info_by_fd(C.int(saMapFd), unsafe.Pointer(&info), &infoLen)
    
    if ret != 0 {
        return fmt.Errorf("failed to get map info (ret=%d)", ret)
    }
    
    // Check key_size
    expectedKeySize := uint32(unsafe.Sizeof(C.struct_ipsec_sa_key{}))
    if uint32(info.key_size) != expectedKeySize {
        return fmt.Errorf("sa_map key_size mismatch: expected %d, got %d",
            expectedKeySize, info.key_size)
    }
    
    // Check value_size
    expectedValSize := uint32(unsafe.Sizeof(C.struct_ipsec_sa_dat{}))
    if uint32(info.value_size) != expectedValSize {
        return fmt.Errorf("sa_map value_size mismatch: expected %d, got %d",
            expectedValSize, info.value_size)
    }
    
    // Check max_entries
    if uint32(info.max_entries) < 10000 {
        return fmt.Errorf("sa_map too small: %d entries (need 100K+)", info.max_entries)
    }
    
    tk.LogIt(tk.LogDebug, "[DP] IPsec map params: key=%d, val=%d, max=%d\n",
        info.key_size, info.value_size, info.max_entries)
    
    return nil
}
```

**Catches:**
- Struct size changes after eBPF recompilation
- Go/C struct size mismatches
- Map configuration errors (too small, wrong type)

---

## 2. SA Entry Lifecycle

### 2.1 State Machine

```
[State: NONE]
    ↓
[Event: IKE negotiation complete]
    ↓
[State: ESTABLISHED]
    - eBPF fast-path enabled
    - Statistics collecting
    - Mark routing active
    ↓ (T = lifetime_soft - 300s)
[Event: Soft lifetime reached]
    ↓
[State: REKEYING]
    - New SA being negotiated
    - Old SA still valid
    - Both SAs coexist temporarily
    - eBPF passes to kernel (safe handling)
    ↓
[Event: New SA established]
    ↓
[State: New SA ESTABLISHED, Old SA REKEYING]
    - Outbound: Use new SA
    - Inbound: Accept both SAs
    ↓ (T = old SA lifetime_hard)
[Event: Hard lifetime reached]
    ↓
[State: Old SA EXPIRED, New SA ESTABLISHED]
    - Old SA deleted from kernel
    - Old SA removed from eBPF
    - Statistics archived
    ↓
[State: Only New SA ESTABLISHED]
    - Cycle continues...
```

---

### 2.2 SA Creation

**Trigger:** Kernel XFRM netlink event (SA_NEWSA)

```go
// File: pkg/loxinet/ipsec_xfrm.go

// handleXFRMUpdate - Process XFRM state change
func (m *IPsecXFRMMonitor) handleXFRMUpdate(update netlink.XfrmStateUpdate) {
    state := update.XfrmState
    spi := uint32(state.Spi)
    
    switch update.Type {
    case netlink.XfrmStateAdd:
        // New SA created by strongSwan
        tk.LogIt(tk.LogInfo, "[IPsec-XFRM] SA created: SPI=0x%08x, src=%s, dst=%s\n",
            spi, state.Src, state.Dst)
        
        // Sync to eBPF map
        m.syncSAToEBPF(&state, SAStateEstablished)
        
    case netlink.XfrmStateUpdate:
        // SA state changed (approaching expiration)
        tk.LogIt(tk.LogInfo, "[IPsec-XFRM] SA updated: SPI=0x%08x\n", spi)
        m.updateSAInEBPF(&state)
        
    case netlink.XfrmStateDelete, netlink.XfrmStateExpired:
        // SA deleted or expired
        tk.LogIt(tk.LogInfo, "[IPsec-XFRM] SA deleted: SPI=0x%08x\n", spi)
        m.removeSAFromEBPF(spi)
    }
}

// SA State Constants
const (
    SAStateEstablished = uint8(0)  // Normal operation
    SAStateRekeying    = uint8(1)  // Soft limit reached, new SA negotiating
    SAStateExpired     = uint8(2)  // Hard limit reached, should be deleted
)
```

---

### 2.3 SA Synchronization

**Challenge:** Kernel → eBPF sync must be fast and reliable

```go
// syncSAToEBPF - Sync SA from kernel XFRM to eBPF map
func (m *IPsecXFRMMonitor) syncSAToEBPF(state *netlink.XfrmState, saState uint8) {
    spi := uint32(state.Spi)
    
    // 1. Match SA with our tunnel
    tunnel := m.findTunnelBySrcDst(state.Src, state.Dst)
    if tunnel == nil {
        // SA not managed by us (manual strongSwan config?)
        tk.LogIt(tk.LogDebug, "[IPsec-XFRM] SA 0x%08x: no matching tunnel\n", spi)
        return
    }
    
    // 2. Check for SPI collision (reuse)
    existingSA, err := m.dp.DpIPsecSAGet(spi)
    if err == nil && existingSA != nil {
        if existingSA.TunnelID != tunnel.ID {
            // Different tunnel! SPI reused
            tk.LogIt(tk.LogWarning, "[IPsec-XFRM] SPI collision: 0x%08x (old_tunnel=%d, new_tunnel=%d)\n",
                spi, existingSA.TunnelID, tunnel.ID)
            
            // Archive old stats before overwriting
            stats, _ := m.dp.DpIPsecStatsGet(spi)
            if stats != nil {
                m.exportFinalStats(spi, existingSA.TunnelID, stats)
            }
        }
    }
    
    // 3. Build eBPF SA entry
    sa := &IPsecSAEntry{
        SPI:           spi,
        TunnelID:      tunnel.ID,
        Mark:          tunnel.Mark,
        Direction:     getDirection(state, tunnel),
        State:         saState,
        Encryption:    getEncryptionID(state.Crypt.Name),
        LifetimeHard:  uint32(state.Limits.TimeHard),
        InstalledTime: uint64(time.Now().UnixNano()),
        SrcIP:         ipToU32(state.Src),
        DstIP:         ipToU32(state.Dst),
        SeqNum:        state.Seq,
        ReplayWindow:  state.ReplayWindow,
    }
    
    // 4. Add to eBPF map with retry logic
    if err := m.addSAWithRetry(sa); err != nil {
        tk.LogIt(tk.LogError, "[IPsec-XFRM] SA sync failed (SPI 0x%08x): %v\n", spi, err)
        // Non-fatal: packets will still work via kernel XFRM
        return
    }
    
    tk.LogIt(tk.LogDebug, "[DP] IPsec SA synced: SPI=0x%08x, mark=%d, tunnel=%d\n",
        spi, tunnel.Mark, tunnel.ID)
}
```

---

### 2.4 SA Update (Rekeying)

**Scenario:** SA approaching expiration, new SA being negotiated

```go
// updateSAInEBPF - Update SA state (rekeying, etc.)
func (m *IPsecXFRMMonitor) updateSAInEBPF(state *netlink.XfrmState) {
    spi := uint32(state.Spi)
    
    // Determine new state based on lifetime
    now := time.Now().Unix()
    saState := SAStateEstablished
    
    if state.Limits.TimeSoft > 0 && now >= state.Limits.TimeSoft {
        // Soft lifetime reached (approaching expiration)
        // Usually: hard_lifetime - 300s
        saState = SAStateRekeying
        tk.LogIt(tk.LogDebug, "[IPsec-XFRM] SA 0x%08x entering REKEYING state (age=%ds)\n",
            spi, now - state.Limits.TimeUse)
    }
    
    if state.Limits.TimeHard > 0 && now >= state.Limits.TimeHard {
        // Hard lifetime reached (should be deleted)
        saState = SAStateExpired
        tk.LogIt(tk.LogWarning, "[IPsec-XFRM] SA 0x%08x EXPIRED (age=%ds)\n",
            spi, now - state.Limits.TimeUse)
    }
    
    // Update in eBPF map (overwrites existing entry)
    m.syncSAToEBPF(state, saState)
}
```

**eBPF Behavior During Rekeying:**
```c
// File: loxilb-ebpf/kernel/llb_kern_ipsec.c

if (sa->state == 1) {  // SAStateRekeying
    // SA in rekeying state
    // - New SA may already exist (different SPI)
    // - Old SA still valid for current packet
    // - Let kernel handle gracefully (it knows about both)
    LLBS_PPLN_TRAPC(xf, LLB_PIPE_RC_IPSEC_REKEY);
    return XDP_PASS;
}
```

---

### 2.5 SA Deletion

**Challenge:** Must archive statistics before deletion

```go
// removeSAFromEBPF - Delete SA from eBPF map
func (m *IPsecXFRMMonitor) removeSAFromEBPF(spi uint32) {
    // 1. Get final statistics before deletion
    stats, err := m.dp.DpIPsecStatsGet(spi)
    if err == nil && stats != nil {
        tk.LogIt(tk.LogInfo, "[IPsec-XFRM] SA 0x%08x final stats: "+
            "pkts_in=%d, pkts_out=%d, bytes_in=%d, bytes_out=%d\n",
            spi, stats.PacketsIn, stats.PacketsOut, stats.BytesIn, stats.BytesOut)
        
        // Export to Prometheus, log to file, etc.
        m.exportFinalStats(spi, 0, stats)
    }
    
    // 2. Remove from SA map
    if err := m.dp.DpIPsecSADelete(spi); err != nil {
        tk.LogIt(tk.LogError, "[IPsec-XFRM] SA delete failed (SPI 0x%08x): %v\n", spi, err)
        // Continue anyway (best effort)
    }
    
    // 3. Remove from stats map
    if err := m.dp.DpIPsecStatsDelete(spi); err != nil {
        tk.LogIt(tk.LogError, "[IPsec-XFRM] Stats delete failed (SPI 0x%08x): %v\n", spi, err)
    }
    
    tk.LogIt(tk.LogDebug, "[DP] IPsec SA 0x%08x removed from eBPF\n", spi)
}

// exportFinalStats - Archive statistics before deletion
func (m *IPsecXFRMMonitor) exportFinalStats(spi, tunnelID uint32, stats *IPsecSAStats) {
    // Option 1: Prometheus counter (cumulative)
    prometheus.CounterAdd("ipsec_sa_lifetime_packets_total",
        float64(stats.PacketsIn + stats.PacketsOut),
        map[string]string{
            "spi":       fmt.Sprintf("0x%08x", spi),
            "tunnel_id": fmt.Sprintf("%d", tunnelID),
        })
    
    // Option 2: Structured log for analytics
    tk.LogIt(tk.LogInfo, "[IPsec-Stats] SA_DELETED spi=0x%08x tunnel=%d "+
        "duration=%ds pkts=%d bytes=%d\n",
        spi, tunnelID,
        time.Since(time.Unix(0, int64(stats.FirstSeen))).Seconds(),
        stats.PacketsIn + stats.PacketsOut,
        stats.BytesIn + stats.BytesOut)
    
    // Option 3: Export to external system (TSDB, S3, etc.)
    // ... custom integration ...
}
```

---

## 3. Memory Leak Prevention

### 3.1 Periodic Map Audit

**Challenge:** Netlink events can be missed → orphaned entries

```go
// File: pkg/loxinet/ipsec_xfrm.go

// periodicMapAudit - Check for orphaned entries (every 5 minutes)
func (m *IPsecXFRMMonitor) periodicMapAudit() {
    ticker := time.NewTicker(5 * time.Minute)
    defer ticker.Stop()
    
    tk.LogIt(tk.LogInfo, "[IPsec-XFRM] Starting periodic audit (interval=5m)\n")
    
    for {
        select {
        case <-ticker.C:
            m.auditIPsecMaps()
        case <-m.stopCh:
            tk.LogIt(tk.LogInfo, "[IPsec-XFRM] Stopping periodic audit\n")
            return
        }
    }
}

// auditIPsecMaps - Find and remove orphaned SA entries
func (m *IPsecXFRMMonitor) auditIPsecMaps() {
    startTime := time.Now()
    tk.LogIt(tk.LogDebug, "[IPsec-XFRM] Starting map audit...\n")
    
    // 1. Get all SAs from eBPF maps
    ebpfSAs, err := m.dp.DpIPsecSAGetAll()
    if err != nil {
        tk.LogIt(tk.LogError, "[IPsec-XFRM] Map audit failed (eBPF read): %v\n", err)
        return
    }
    
    // 2. Get all SAs from kernel XFRM (source of truth)
    kernelStates, err := netlink.XfrmStateList(netlink.FAMILY_ALL)
    if err != nil {
        tk.LogIt(tk.LogError, "[IPsec-XFRM] Map audit failed (XFRM read): %v\n", err)
        return
    }
    
    // 3. Build kernel SPI set for fast lookup
    kernelSPIs := make(map[uint32]bool, len(kernelStates))
    for _, state := range kernelStates {
        kernelSPIs[uint32(state.Spi)] = true
    }
    
    // 4. Find orphaned entries (in eBPF but not in kernel)
    orphanCount := 0
    for _, sa := range ebpfSAs {
        if !kernelSPIs[sa.SPI] {
            // Orphaned entry: kernel SA deleted but eBPF not updated
            age := time.Since(time.Unix(0, int64(sa.InstalledTime)))
            tk.LogIt(tk.LogWarning, "[IPsec-XFRM] Orphaned SA: 0x%08x (tunnel=%d, age=%s)\n",
                sa.SPI, sa.TunnelID, age)
            
            // Remove from eBPF (will archive stats)
            m.removeSAFromEBPF(sa.SPI)
            orphanCount++
        }
    }
    
    auditDuration := time.Since(startTime)
    
    if orphanCount > 0 {
        tk.LogIt(tk.LogWarning, "[IPsec-XFRM] Map audit: removed %d orphaned entries (duration=%s)\n",
            orphanCount, auditDuration)
    } else {
        tk.LogIt(tk.LogDebug, "[IPsec-XFRM] Map audit: clean (eBPF=%d, kernel=%d, duration=%s)\n",
            len(ebpfSAs), len(kernelStates), auditDuration)
    }
    
    // 5. Check for capacity issues
    m.checkMapCapacity(len(ebpfSAs))
}
```

---

### 3.2 Capacity Monitoring

**Challenge:** Map has fixed size (102,400 entries)

```go
// checkMapCapacity - Alert when map is near full
func (m *IPsecXFRMMonitor) checkMapCapacity(currentCount int) {
    maxEntries := 102400
    utilizationPercent := float64(currentCount) * 100.0 / float64(maxEntries)
    
    // Update Prometheus gauge
    prometheus.GaugeSet("ipsec_ebpf_map_utilization_percent", utilizationPercent)
    prometheus.GaugeSet("ipsec_ebpf_sa_count", float64(currentCount))
    
    // Alert thresholds
    if utilizationPercent > 90.0 {
        tk.LogIt(tk.LogCritical, "[IPsec-XFRM] Map near capacity: %.1f%% (%d/%d entries)\n",
            utilizationPercent, currentCount, maxEntries)
        m.alertMapCapacity(currentCount, "critical")
        
    } else if utilizationPercent > 80.0 {
        tk.LogIt(tk.LogWarning, "[IPsec-XFRM] Map high utilization: %.1f%% (%d/%d entries)\n",
            utilizationPercent, currentCount, maxEntries)
        m.alertMapCapacity(currentCount, "warning")
        
    } else if utilizationPercent > 70.0 {
        tk.LogIt(tk.LogNotice, "[IPsec-XFRM] Map moderate utilization: %.1f%% (%d/%d entries)\n",
            utilizationPercent, currentCount, maxEntries)
    }
}

// alertMapCapacity - Send alert via configured channels
func (m *IPsecXFRMMonitor) alertMapCapacity(count int, severity string) {
    // Integration examples:
    
    // 1. Webhook (PagerDuty, Slack, etc.)
    alertPayload := map[string]interface{}{
        "severity": severity,
        "message":  fmt.Sprintf("IPsec eBPF map at %d entries", count),
        "service":  "loxilb-ipsec",
        "timestamp": time.Now().Unix(),
    }
    // sendWebhook(alertPayload)
    
    // 2. SNMP trap
    // sendSNMPTrap(...)
    
    // 3. Email (for critical only)
    if severity == "critical" {
        // sendEmail("ops@example.com", "IPsec Map Full", ...)
    }
}
```

---

### 3.3 Emergency Cleanup

**Challenge:** What if map fills up during operation?

```go
// handleMapFull - Emergency cleanup when map full
func (m *IPsecXFRMMonitor) handleMapFull() error {
    tk.LogIt(tk.LogCritical, "[IPsec-XFRM] EMERGENCY: Map full, removing oldest SAs\n")
    
    // 1. Get all SAs sorted by age (oldest first)
    sas, err := m.dp.DpIPsecSAGetAll()
    if err != nil {
        return fmt.Errorf("failed to read map: %w", err)
    }
    
    sort.Slice(sas, func(i, j int) bool {
        return sas[i].InstalledTime < sas[j].InstalledTime  // Oldest first
    })
    
    // 2. Calculate how many to remove (10% or 1000, whichever is larger)
    removeCount := len(sas) / 10
    if removeCount < 1000 {
        removeCount = 1000
    }
    if removeCount > len(sas) {
        removeCount = len(sas)
    }
    
    // 3. Remove oldest entries
    removed := 0
    for i := 0; i < removeCount && i < len(sas); i++ {
        sa := sas[i]
        age := time.Since(time.Unix(0, int64(sa.InstalledTime)))
        
        tk.LogIt(tk.LogWarning, "[IPsec-XFRM] Emergency cleanup: removing SA 0x%08x (age=%s)\n",
            sa.SPI, age)
        
        m.removeSAFromEBPF(sa.SPI)
        removed++
    }
    
    tk.LogIt(tk.LogCritical, "[IPsec-XFRM] Emergency cleanup complete: removed %d oldest SAs\n", removed)
    
    // 4. Alert operations team
    m.alertMapCapacity(len(sas) - removed, "emergency")
    
    return nil
}

// addSAWithRetry - Add SA with retry and emergency handling
func (m *IPsecXFRMMonitor) addSAWithRetry(sa *IPsecSAEntry) error {
    maxRetries := 3
    backoff := 100 * time.Millisecond
    
    for retry := 0; retry < maxRetries; retry++ {
        err := m.dp.DpIPsecSAAdd(sa)
        
        if err == nil {
            // Success
            return nil
        }
        
        // Check error type
        if strings.Contains(err.Error(), "map full") ||
           strings.Contains(err.Error(), "E2BIG") {
            // Map at capacity - trigger emergency cleanup
            tk.LogIt(tk.LogCritical, "[IPsec-XFRM] Map full, attempting emergency cleanup\n")
            
            if cleanupErr := m.handleMapFull(); cleanupErr != nil {
                return fmt.Errorf("map full and cleanup failed: %w", cleanupErr)
            }
            
            // Retry after cleanup
            time.Sleep(backoff)
            continue
        }
        
        // Transient error - retry with backoff
        tk.LogIt(tk.LogWarning, "[IPsec-XFRM] SA add failed (retry %d/%d): %v\n",
            retry+1, maxRetries, err)
        
        time.Sleep(backoff)
        backoff *= 2  // Exponential backoff
    }
    
    return fmt.Errorf("SA add failed after %d retries", maxRetries)
}
```

---

## 4. Production Best Practices

### 4.1 Monitoring Checklist

- [ ] **Map utilization gauge** - Alert at 80%, critical at 90%
- [ ] **Orphaned entry counter** - Should be 0 after each audit
- [ ] **Audit duration histogram** - Should be < 100ms
- [ ] **SA sync lag** - Time from kernel event to eBPF update
- [ ] **Failed sync counter** - Should be near 0

### 4.2 Operational Runbook

**Scenario 1: Map utilization > 90%**
```
1. Check: Are all SAs legitimate?
   - Query kernel: `ip xfrm state`
   - Query eBPF: `bpftool map dump name ipsec_sa_map`

2. Investigate: Why so many tunnels?
   - Normal: Large deployment (10K+ tunnels)
   - Abnormal: Memory leak (orphaned entries)

3. Action:
   - If legitimate: Increase max_entries and recompile eBPF
   - If leak: Trigger manual audit via API
   - Emergency: Manually delete oldest SAs
```

**Scenario 2: Orphaned entries detected**
```
1. Check audit logs:
   - How many orphaned? (<10 = normal, >100 = issue)
   - Age of orphaned entries? (old = missed event, new = sync lag)

2. Investigate:
   - Netlink event buffer overflow? (check dmesg)
   - XFRM monitor crashed? (check process list)

3. Action:
   - Automatic: Audit will clean up
   - If recurring: Investigate netlink subscription
```

**Scenario 3: Map initialization fails**
```
1. Check eBPF loading:
   - `bpftool prog list | grep ipsec`
   - `dmesg | grep bpf`

2. Verify map existence:
   - `bpftool map list | grep ipsec`

3. Action:
   - loxilb will continue without eBPF offload (Phase 1 only)
   - Fix eBPF loading issue and restart
```

---

## 5. Configuration Options

```go
// File: common/common.go

type IPsecConfig struct {
    // Map lifecycle configuration
    MapAuditInterval      uint32 `json:"mapAuditInterval"`      // Minutes (default: 5)
    MapUtilizationWarning uint32 `json:"mapUtilizationWarning"` // Percent (default: 80)
    MapUtilizationCritical uint32 `json:"mapUtilizationCritical"` // Percent (default: 90)
    EmergencyCleanupPercent uint32 `json:"emergencyCleanupPercent"` // Percent (default: 10)
    
    // Sync configuration
    SyncRetries           uint32 `json:"syncRetries"`           // Default: 3
    SyncRetryBackoffMs    uint32 `json:"syncRetryBackoffMs"`    // Default: 100
    
    // Statistics
    StatsExportInterval   uint32 `json:"statsExportInterval"`   // Seconds (default: 60)
    StatsArchiveOnDelete  bool   `json:"statsArchiveOnDelete"`  // Default: true
}
```

**API Configuration:**
```bash
curl -X POST http://localhost:11111/netlox/v1/config/ipsec \
  -d '{
    "mapAuditInterval": 5,
    "mapUtilizationWarning": 80,
    "mapUtilizationCritical": 90,
    "syncRetries": 3
  }'
```

---

## Summary

**Production-Ready Lifecycle Management:**

✅ **Initialization** - Verify maps, clear stale entries, check schema  
✅ **SA Lifecycle** - Handle create, update, delete with retry logic  
✅ **Memory Leaks** - Periodic audit (5min), automatic orphan cleanup  
✅ **Capacity** - Monitor utilization, emergency cleanup at 90%  
✅ **Monitoring** - Prometheus metrics, alerts, operational runbook  

**Key Metrics:**
- `ipsec_ebpf_sa_count` - Current SA entries
- `ipsec_ebpf_map_utilization_percent` - Capacity usage
- `ipsec_ebpf_orphaned_entries_total` - Leak detection
- `ipsec_ebpf_audit_duration_seconds` - Performance monitoring

**Next:** [Part 3: Implementation Plan](PHASE2_DESIGN_3_IMPLEMENTATION.md)
