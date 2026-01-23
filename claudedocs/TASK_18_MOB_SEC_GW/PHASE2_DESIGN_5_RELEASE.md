# IPsec Phase 2 - Release Strategy & Deployment

**Document Version:** 1.0  
**Date:** January 17, 2026  
**Series:** Phase 2 Implementation Design (Part 5/7)  
**Related:** [Part 4: Edge Cases](PHASE2_DESIGN_4_EDGE_CASES.md) | [Part 6: Testing](PHASE2_DESIGN_6_TESTING.md)

---

## Overview

This document covers production deployment strategy, feature flags, gradual rollout, and rollback procedures for Phase 2 eBPF offload.

**Key Requirements:**
1. Zero-downtime deployment
2. Instant rollback capability (< 5 seconds)
3. Gradual rollout (10% → 100%)
4. Feature flag control (runtime enable/disable)
5. Backward compatibility (Phase 1 always works)

---

## 1. Feature Flag System

### 1.1 Configuration Structure

```go
// File: common/common.go

type IPsecConfig struct {
    // ... existing Phase 1 fields ...
    
    // Phase 2 Feature Flags
    EbpfOffloadEnabled    bool   `json:"ebpfOffloadEnabled"`    // Master switch
    EbpfFallbackEnabled   bool   `json:"ebpfFallbackEnabled"`   // Always XDP_PASS on error
    EbpfDebugMode         bool   `json:"ebpfDebugMode"`         // Verbose logging
    EbpfStatsInterval     uint32 `json:"ebpfStatsInterval"`     // Stats export (seconds)
    MaxSAEntries          uint32 `json:"maxSAEntries"`          // Map size limit
    MapAuditInterval      uint32 `json:"mapAuditInterval"`      // Audit frequency (minutes)
    SyncRetries           uint32 `json:"syncRetries"`           // XFRM sync retry count
    
    // Rollout Control
    RolloutPercentage     uint32 `json:"rolloutPercentage"`     // 0-100, gradual enable
}

// Default configuration
var DefaultIPsecConfig = IPsecConfig{
    EbpfOffloadEnabled:    false,  // Opt-in (safe default)
    EbpfFallbackEnabled:   true,   // Always fail open
    EbpfDebugMode:         false,
    EbpfStatsInterval:     60,
    MaxSAEntries:          102400,
    MapAuditInterval:      5,
    SyncRetries:           3,
    RolloutPercentage:     0,      // Start disabled
}
```

---

### 1.2 API Endpoints

#### Enable eBPF Offload

```bash
# Full enable (100% traffic)
curl -X POST http://localhost:11111/netlox/v1/config/ipsec \
  -H "Content-Type: application/json" \
  -d '{
    "ebpfOffloadEnabled": true,
    "rolloutPercentage": 100
  }'

# Response:
{
  "status": "success",
  "message": "IPsec eBPF offload enabled (100%)",
  "currentSACount": 42,
  "mapUtilization": 0.04
}
```

#### Instant Rollback

```bash
# Disable immediately (no restart needed)
curl -X POST http://localhost:11111/netlox/v1/config/ipsec \
  -H "Content-Type: application/json" \
  -d '{
    "ebpfOffloadEnabled": false
  }'

# Response:
{
  "status": "success",
  "message": "IPsec eBPF offload disabled",
  "note": "Existing tunnels continue via kernel XFRM (Phase 1)"
}
```

#### Gradual Rollout

```bash
# Start with 10% of traffic
curl -X POST http://localhost:11111/netlox/v1/config/ipsec \
  -d '{"ebpfOffloadEnabled": true, "rolloutPercentage": 10}'

# Increase to 25%
curl -X POST http://localhost:11111/netlox/v1/config/ipsec \
  -d '{"rolloutPercentage": 25}'

# Full rollout
curl -X POST http://localhost:11111/netlox/v1/config/ipsec \
  -d '{"rolloutPercentage": 100}'
```

---

### 1.3 Implementation

#### eBPF Feature Check

```c
// File: loxilb-ebpf/kernel/llb_kern_entry.c

// Global config (updated by control plane)
struct ipsec_config {
  __u8  offload_enabled;
  __u8  rollout_percentage;  // 0-100
  __u16 reserved;
} __attribute__((packed));

struct bpf_map_def SEC("maps") ipsec_config_map = {
  .type = BPF_MAP_TYPE_ARRAY,
  .key_size = sizeof(__u32),
  .value_size = sizeof(struct ipsec_config),
  .max_entries = 1,
};

// Check if eBPF offload enabled for this packet
static int __always_inline
should_use_ebpf_offload(struct xfi *xf)
{
  __u32 zero = 0;
  struct ipsec_config *cfg;
  __u32 hash;
  
  cfg = bpf_map_lookup_elem(&ipsec_config_map, &zero);
  if (!cfg || !cfg->offload_enabled) {
    return 0;  // Disabled
  }
  
  // Gradual rollout: use packet hash % 100
  if (cfg->rollout_percentage < 100) {
    hash = xf->pm.l3_hash % 100;
    if (hash >= cfg->rollout_percentage) {
      return 0;  // Not in rollout percentage
    }
  }
  
  return 1;  // Use eBPF offload
}

// Modified ESP entry point
if (iph->protocol == IPPROTO_ESP) {
    if (should_use_ebpf_offload(xf)) {
        return dp_do_ipsec_esp_inbound(ctx, xf);
    }
    // Feature disabled or not in rollout: pass to kernel (Phase 1)
    LLBS_PPLN_TRAPC(xf, LLB_PIPE_RC_IPSEC_DISABLED);
    return XDP_PASS;
}
```

#### Control Plane Config Update

```go
// File: pkg/loxinet/ipsec.go

// UpdateEBPFOffloadConfig - Update feature flag
func (h *IPsecH) UpdateEBPFOffloadConfig(cfg *cmn.IPsecConfig) error {
    h.mutex.Lock()
    defer h.mutex.Unlock()
    
    // Validate rollout percentage
    if cfg.RolloutPercentage > 100 {
        return fmt.Errorf("rolloutPercentage must be 0-100")
    }
    
    // Update eBPF config map
    if err := h.dp.UpdateIPsecConfigMap(cfg); err != nil {
        return fmt.Errorf("failed to update eBPF config: %w", err)
    }
    
    // Update in-memory config
    h.config.EbpfOffloadEnabled = cfg.EbpfOffloadEnabled
    h.config.RolloutPercentage = cfg.RolloutPercentage
    
    tk.LogIt(tk.LogInfo, "[IPsec] eBPF offload config updated: enabled=%v, rollout=%d%%\n",
        cfg.EbpfOffloadEnabled, cfg.RolloutPercentage)
    
    // Restart XFRM monitor if enabling
    if cfg.EbpfOffloadEnabled && h.xfrmMonitor == nil {
        h.xfrmMonitor = NewIPsecXFRMMonitor(h, h.dp)
        h.xfrmMonitor.Start()
    }
    
    // Stop XFRM monitor if disabling
    if !cfg.EbpfOffloadEnabled && h.xfrmMonitor != nil {
        h.xfrmMonitor.Stop()
        h.xfrmMonitor = nil
    }
    
    return nil
}
```

---

## 2. Gradual Rollout Plan

### 2.1 Rollout Timeline

```
┌────────────────────────────────────────────────────────────┐
│                   6-Week Rollout Plan                      │
└────────────────────────────────────────────────────────────┘

Week 1: Internal Testing (Dev/Staging)
  - Deploy to non-production environments
  - Enable 100% in staging
  - Validate all CICD tests pass
  - Performance benchmarking
  Decision: Proceed if no issues

Week 2: Canary Deployment (10% Production)
  - Deploy to production clusters
  - Enable 10% rollout via API
  - Monitor error rates, latency, CPU
  - 24-hour soak test
  Rollback trigger: >1% error increase

Week 3: Expansion (25% Production)
  - Increase rollout to 25%
  - Monitor for 48 hours
  - Check map utilization, orphaned entries
  Rollback trigger: >5% traffic to fallback path

Week 4: Majority (50% Production)
  - Increase rollout to 50%
  - Monitor for 72 hours
  - Validate performance gains (+20% throughput)
  Rollback trigger: Memory leak detected

Week 5: Near-Complete (75% Production)
  - Increase rollout to 75%
  - 7-day observation period
  - Check long-running stability
  Decision: Full rollout or hold

Week 6: Full Deployment (100% Production)
  - Increase rollout to 100%
  - Remove feature flag (make default)
  - Update documentation
  Status: Phase 2 complete ✅
```

---

### 2.2 Rollout Commands

```bash
#!/bin/bash
# scripts/phase2-rollout.sh

LOXILB_API="http://localhost:11111/netlox/v1/config/ipsec"

echo "IPsec Phase 2 Gradual Rollout"
echo "=============================="

# Function: Update rollout percentage
set_rollout() {
    local percent=$1
    echo "Setting rollout to ${percent}%..."
    
    curl -s -X POST "$LOXILB_API" \
        -H "Content-Type: application/json" \
        -d "{\"ebpfOffloadEnabled\": true, \"rolloutPercentage\": $percent}" | jq .
    
    echo "Waiting 60s for metrics..."
    sleep 60
    
    # Check error rate
    ERROR_RATE=$(curl -s http://localhost:9090/api/v1/query?query=rate(ipsec_ebpf_sa_not_found_total[1m]) | jq -r '.data.result[0].value[1]')
    echo "Current error rate: $ERROR_RATE"
}

# Week 2: 10% Canary
echo "Week 2: Canary deployment (10%)"
set_rollout 10
read -p "Check metrics. Continue to 25%? (y/n) " -n 1 -r
echo
if [[ ! $REPLY =~ ^[Yy]$ ]]; then
    echo "Rollback initiated"
    set_rollout 0
    exit 1
fi

# Week 3: 25%
echo "Week 3: Expansion (25%)"
set_rollout 25
sleep 3600  # Wait 1 hour

# Week 4: 50%
echo "Week 4: Majority (50%)"
set_rollout 50
sleep 7200  # Wait 2 hours

# Week 5: 75%
echo "Week 5: Near-complete (75%)"
set_rollout 75
sleep 14400  # Wait 4 hours

# Week 6: 100%
echo "Week 6: Full deployment (100%)"
set_rollout 100

echo "Phase 2 rollout complete! 🎉"
```

---

### 2.3 Automated Rollback Triggers

```go
// File: pkg/loxinet/ipsec_monitor.go

// AutomaticRollbackMonitor - Watch metrics and rollback if needed
type AutomaticRollbackMonitor struct {
    ipsec          *IPsecH
    checkInterval  time.Duration
    errorThreshold float64
    stopCh         chan struct{}
}

func (m *AutomaticRollbackMonitor) Start() {
    m.stopCh = make(chan struct{})
    go m.monitorMetrics()
}

func (m *AutomaticRollbackMonitor) monitorMetrics() {
    ticker := time.NewTicker(m.checkInterval)  // Every 1 minute
    defer ticker.Stop()
    
    consecutiveFailures := 0
    
    for {
        select {
        case <-ticker.C:
            // Check error rate
            errorRate := m.getErrorRate()
            
            if errorRate > m.errorThreshold {
                consecutiveFailures++
                tk.LogIt(tk.LogWarning, 
                    "[IPsec-Rollback] High error rate: %.2f%% (threshold=%.2f%%, failures=%d/3)\n",
                    errorRate*100, m.errorThreshold*100, consecutiveFailures)
                
                if consecutiveFailures >= 3 {
                    // Trigger automatic rollback
                    tk.LogIt(tk.LogCritical, 
                        "[IPsec-Rollback] AUTOMATIC ROLLBACK triggered (error rate too high)\n")
                    m.triggerRollback("high_error_rate")
                    return
                }
            } else {
                consecutiveFailures = 0  // Reset on success
            }
            
            // Check map utilization
            utilization := m.getMapUtilization()
            if utilization > 95.0 {
                tk.LogIt(tk.LogCritical, 
                    "[IPsec-Rollback] AUTOMATIC ROLLBACK triggered (map near full: %.1f%%)\n",
                    utilization)
                m.triggerRollback("map_capacity")
                return
            }
            
            // Check memory growth
            if m.detectMemoryLeak() {
                tk.LogIt(tk.LogCritical, 
                    "[IPsec-Rollback] AUTOMATIC ROLLBACK triggered (memory leak detected)\n")
                m.triggerRollback("memory_leak")
                return
            }
            
        case <-m.stopCh:
            return
        }
    }
}

func (m *AutomaticRollbackMonitor) triggerRollback(reason string) {
    // Disable eBPF offload
    cfg := &cmn.IPsecConfig{
        EbpfOffloadEnabled: false,
        RolloutPercentage:  0,
    }
    
    if err := m.ipsec.UpdateEBPFOffloadConfig(cfg); err != nil {
        tk.LogIt(tk.LogError, "[IPsec-Rollback] Rollback failed: %v\n", err)
        return
    }
    
    tk.LogIt(tk.LogCritical, "[IPsec-Rollback] Rollback complete (reason: %s)\n", reason)
    
    // Send alert
    m.sendAlert(reason)
    
    // Stop monitoring (rollback done)
    close(m.stopCh)
}

func (m *AutomaticRollbackMonitor) getErrorRate() float64 {
    // Query Prometheus or internal counters
    // Return: errors / total_packets
    return 0.0  // Placeholder
}

func (m *AutomaticRollbackMonitor) sendAlert(reason string) {
    // Integration examples:
    // - PagerDuty incident
    // - Slack notification
    // - Email to ops team
    
    tk.LogIt(tk.LogCritical, 
        "[IPsec-Rollback] ALERT: Automatic rollback triggered (reason: %s)\n", reason)
}
```

---

## 3. Rollback Procedures

### 3.1 Instant Rollback (API)

**Use Case:** Performance regression, errors detected

```bash
# Disable immediately (< 5 seconds)
curl -X POST http://localhost:11111/netlox/v1/config/ipsec \
  -d '{"ebpfOffloadEnabled": false}'

# Result:
# - New ESP packets bypass eBPF processing
# - Existing tunnels continue via kernel XFRM (Phase 1)
# - No service interruption
# - No tunnel recreation needed
```

**What Happens:**
1. eBPF config map updated (`offload_enabled = 0`)
2. Next ESP packet hits `should_use_ebpf_offload()` → returns 0
3. Packet goes to `XDP_PASS` (kernel XFRM handles it)
4. XFRM monitor stopped (no more eBPF map updates)
5. Existing SA entries remain in map (harmless, cleaned on restart)

**Downtime:** 0 seconds (seamless)

---

### 3.2 Partial Rollback (Percentage)

**Use Case:** Issue affects subset of traffic

```bash
# Reduce from 100% to 25% (keep most traffic on Phase 1)
curl -X POST http://localhost:11111/netlox/v1/config/ipsec \
  -d '{"rolloutPercentage": 25}'

# Monitor for 1 hour
# If still issues, reduce further
curl -X POST http://localhost:11111/netlox/v1/config/ipsec \
  -d '{"rolloutPercentage": 10}'

# Eventually disable completely
curl -X POST http://localhost:11111/netlox/v1/config/ipsec \
  -d '{"ebpfOffloadEnabled": false}'
```

---

### 3.3 Full Rollback (Restart)

**Use Case:** Complete feature removal, persistent issues

```bash
# 1. Disable via API (instant)
curl -X POST http://localhost:11111/netlox/v1/config/ipsec \
  -d '{"ebpfOffloadEnabled": false}'

# 2. Update persistent config (survives restart)
docker exec llb1 loxicmd config ipsec --ebpf-offload=false

# 3. Restart loxilb (clears eBPF maps)
systemctl restart loxilb

# Result:
# - Clean state (no eBPF maps populated)
# - Phase 1 behavior (only kernel XFRM)
# - All tunnels recreated automatically (strongSwan)
```

**Downtime:** ~30 seconds (restart time)

---

### 3.4 Emergency Rollback (Kernel Panic)

**Use Case:** Catastrophic eBPF issue (extremely rare)

```bash
# If eBPF program causes kernel instability:

# Option 1: Reboot server (eBPF programs don't persist)
reboot

# Option 2: Manually unload eBPF program
rm -f /sys/fs/bpf/loxilb/llb_kern_main
systemctl restart loxilb

# Option 3: Recompile without Phase 2
cd loxilb-enterprise
make clean
# Comment out HAVE_IPSEC_OFFLOAD in Makefile
make build
```

**Prevention:**
- Extensive testing in staging
- Canary deployment (10% first)
- Automatic rollback monitors

---

## 4. Deployment Checklist

### 4.1 Pre-Deployment

- [ ] All CICD tests passing (Phase 1 + Phase 2)
- [ ] Performance benchmarks meet target (+20% throughput)
- [ ] Feature flag tested (enable/disable without restart)
- [ ] Rollback procedure documented and tested
- [ ] Monitoring dashboards created (Grafana)
- [ ] Alert thresholds configured (PagerDuty)
- [ ] On-call team briefed
- [ ] Rollout plan approved

### 4.2 Deployment (Week 2: Canary)

- [ ] Deploy new loxilb binary to production
- [ ] Enable 10% rollout via API
- [ ] Monitor for 24 hours
  - [ ] Error rate stable (< 0.1%)
  - [ ] Latency P99 < 100µs
  - [ ] CPU usage -15% (improvement)
  - [ ] Memory stable (no leaks)
- [ ] No customer complaints
- [ ] Decision: Proceed to 25%

### 4.3 Post-Deployment

- [ ] Monitor map utilization daily
- [ ] Review orphaned entry count (should be 0)
- [ ] Check sync lag (< 10ms average)
- [ ] Performance validation (+20% confirmed)
- [ ] 7-day soak test (no memory growth)
- [ ] Customer feedback collected

---

## 5. Backward Compatibility

### 5.1 Phase 1 Always Works

**Guarantee:** Phase 1 functionality never breaks

```
┌──────────────────────────────────────────────────────┐
│                  Compatibility Matrix                │
├──────────────────────────────────────────────────────┤
│ Configuration        │ Phase 1 │ Phase 2 │ Result   │
├──────────────────────┼─────────┼─────────┼──────────┤
│ eBPF offload OFF     │   ✅    │   ❌    │ Works    │
│ eBPF offload ON      │   ✅    │   ✅    │ Enhanced │
│ eBPF map full        │   ✅    │   ⚠️    │ Degrades │
│ eBPF program crash   │   ✅    │   ❌    │ Fallback │
│ No eBPF compilation  │   ✅    │   ❌    │ Works    │
└──────────────────────────────────────────────────────┘
```

**Implementation:**
- eBPF offload disabled by default
- Phase 1 code paths preserved
- API backward compatible (new fields optional)
- Kernel XFRM always functional

---

### 5.2 Mixed Environment Support

**Scenario:** Some loxilb instances with Phase 2, some without

```
Cluster Configuration:
- llb1: Phase 2 enabled (latest binary)
- llb2: Phase 2 disabled (old binary)
- llb3: Phase 2 enabled (latest binary)

Result: ✅ Works correctly
- llb1: Uses eBPF fast-path
- llb2: Uses kernel XFRM only
- llb3: Uses eBPF fast-path
- All instances handle same tunnels consistently
```

**Why This Works:**
- Tunnels created via API (stored in data-store)
- strongSwan configs identical (generated from API)
- Kernel XFRM identical (strongSwan negotiation)
- eBPF is pure optimization layer (no state changes)

---

## 6. Upgrade Path

### 6.1 Zero-Downtime Upgrade

```bash
#!/bin/bash
# scripts/upgrade-to-phase2.sh

echo "Upgrading loxilb to Phase 2"
echo "==========================="

# Step 1: Build new binary
echo "Building Phase 2 binary..."
make clean && make build

# Step 2: Deploy to secondary instance (HA pair)
echo "Deploying to llb2 (secondary)..."
scp loxilb llb2:/usr/local/bin/loxilb-phase2
ssh llb2 "systemctl stop loxilb && \
          mv /usr/local/bin/loxilb /usr/local/bin/loxilb-phase1 && \
          mv /usr/local/bin/loxilb-phase2 /usr/local/bin/loxilb && \
          systemctl start loxilb"

# Step 3: Wait for llb2 to stabilize
echo "Waiting for llb2 to stabilize (60s)..."
sleep 60

# Step 4: Check llb2 health
HEALTH=$(curl -s http://llb2:11111/netlox/v1/config/ipsec/tunnels | jq -r '.status')
if [ "$HEALTH" != "success" ]; then
    echo "ERROR: llb2 unhealthy, rolling back"
    ssh llb2 "systemctl stop loxilb && \
              mv /usr/local/bin/loxilb-phase1 /usr/local/bin/loxilb && \
              systemctl start loxilb"
    exit 1
fi

# Step 5: Enable Phase 2 on llb2 (10% rollout)
echo "Enabling Phase 2 on llb2 (10% rollout)..."
curl -X POST http://llb2:11111/netlox/v1/config/ipsec \
  -d '{"ebpfOffloadEnabled": true, "rolloutPercentage": 10}'

# Step 6: Monitor llb2 for 1 hour
echo "Monitoring llb2 (1 hour)..."
# ... monitoring logic ...

# Step 7: If successful, upgrade llb1 (primary)
echo "Deploying to llb1 (primary)..."
# ... same steps as llb2 ...

echo "Upgrade complete!"
```

---

## 7. Operations Runbook

### Scenario 1: Performance Regression

**Symptoms:**
- Throughput decreased after Phase 2 enabled
- Latency increased
- CPU usage higher than expected

**Actions:**
```bash
# 1. Instant rollback
curl -X POST http://localhost:11111/netlox/v1/config/ipsec \
  -d '{"ebpfOffloadEnabled": false}'

# 2. Collect diagnostics
bpftool map dump name ipsec_sa_map > /tmp/sa_map_dump.txt
bpftool prog show > /tmp/ebpf_prog.txt
curl http://localhost:11111/netlox/v1/config/ipsec/stats > /tmp/stats.json

# 3. Report issue with diagnostics
# 4. Investigate in staging environment
```

---

### Scenario 2: Map Capacity Reached

**Symptoms:**
- Alert: "IPsec map at 95% capacity"
- New tunnels failing to create
- Logs: "map full" errors

**Actions:**
```bash
# 1. Check actual SA count
kubectl exec llb1 -- ip xfrm state | grep -c "spi"
kubectl exec llb1 -- bpftool map dump name ipsec_sa_map | grep -c "key:"

# 2. Trigger manual audit
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/audit

# 3. If still near capacity, increase map size
# Edit loxilb-ebpf/common/llb_dpapi.h:
# #define LLB_IPSEC_SA_MAP_ENTRIES 204800  // 200K
make clean && make build && restart

# 4. Or disable Phase 2 temporarily
curl -X POST http://localhost:11111/netlox/v1/config/ipsec \
  -d '{"ebpfOffloadEnabled": false}'
```

---

### Scenario 3: Memory Leak Detected

**Symptoms:**
- loxilb memory usage growing over days
- Map utilization increasing slowly
- No corresponding tunnel growth

**Actions:**
```bash
# 1. Enable debug mode
curl -X POST http://localhost:11111/netlox/v1/config/ipsec \
  -d '{"ebpfDebugMode": true}'

# 2. Increase audit frequency
curl -X POST http://localhost:11111/netlox/v1/config/ipsec \
  -d '{"mapAuditInterval": 1}'  # Every 1 minute

# 3. Monitor orphaned entry count
watch -n 60 'curl -s http://localhost:9090/api/v1/query?query=ipsec_xfrm_sync_orphaned_sas'

# 4. If confirmed leak, rollback
curl -X POST http://localhost:11111/netlox/v1/config/ipsec \
  -d '{"ebpfOffloadEnabled": false}'

# 5. Restart to clear maps
systemctl restart loxilb
```

---

## Summary

**Release Strategy:**

✅ **Feature Flag System** - Runtime enable/disable  
✅ **Gradual Rollout** - 10% → 25% → 50% → 75% → 100%  
✅ **Instant Rollback** - < 5 seconds via API  
✅ **Automatic Monitors** - Error rate, capacity, memory  
✅ **Backward Compatible** - Phase 1 always works  
✅ **Zero Downtime** - Seamless upgrades  

**Rollout Timeline:** 6 weeks (cautious, production-safe)  
**Rollback Time:** < 5 seconds (API) or ~30 seconds (restart)  
**Risk Level:** Low (with comprehensive monitoring and fallback)

**Next:** [Part 6: Testing & Validation](PHASE2_DESIGN_6_TESTING.md)
