# IPsec Phase 2 - Monitoring & Operations

**Document Version:** 1.0  
**Date:** January 17, 2026  
**Series:** Phase 2 Implementation Design (Part 7/7)  
**Related:** [Part 6: Testing](PHASE2_DESIGN_6_TESTING.md) | [Part 1: Overview](PHASE2_DESIGN_1_OVERVIEW.md)

---

## Overview

This document covers production monitoring, alerting, dashboards, and operational runbooks for Phase 2 eBPF offload. Essential for 24/7 operations and troubleshooting.

**Monitoring Goals:**
1. Real-time visibility into eBPF offload health
2. Early detection of issues (capacity, leaks, errors)
3. Performance tracking (throughput, latency, CPU)
4. Operational troubleshooting support

---

## 1. Metrics Collection

### 1.1 Prometheus Metrics

**File:** `pkg/loxinet/ipsec_metrics.go` (new)

```go
package loxinet

import (
    "time"
    
    "github.com/prometheus/client_golang/prometheus"
    "github.com/prometheus/client_golang/prometheus/promauto"
)

var (
    // Map Statistics
    ipsecEbpfSACount = promauto.NewGauge(prometheus.GaugeOpts{
        Name: "ipsec_ebpf_sa_count",
        Help: "Current number of SAs in eBPF map",
    })
    
    ipsecEbpfMapUtilization = promauto.NewGauge(prometheus.GaugeOpts{
        Name: "ipsec_ebpf_map_utilization_percent",
        Help: "eBPF map capacity utilization (0-100%)",
    })
    
    // Traffic Statistics
    ipsecEbpfPacketsTotal = promauto.NewCounterVec(prometheus.CounterOpts{
        Name: "ipsec_ebpf_packets_total",
        Help: "Total ESP packets processed",
    }, []string{"direction"})  // inbound, outbound
    
    ipsecEbpfBytesTotal = promauto.NewCounterVec(prometheus.CounterOpts{
        Name: "ipsec_ebpf_bytes_total",
        Help: "Total ESP bytes processed",
    }, []string{"direction"})
    
    ipsecEbpfThroughputMbps = promauto.NewGaugeVec(prometheus.GaugeOpts{
        Name: "ipsec_ebpf_throughput_mbps",
        Help: "Current throughput in Mbps",
    }, []string{"direction"})
    
    // Error Counters
    ipsecEbpfSANotFoundTotal = promauto.NewCounter(prometheus.CounterOpts{
        Name: "ipsec_ebpf_sa_not_found_total",
        Help: "Total SA lookup misses (normal for IKE, etc.)",
    })
    
    ipsecEbpfSAExpiredTotal = promauto.NewCounter(prometheus.CounterOpts{
        Name: "ipsec_ebpf_sa_expired_total",
        Help: "Total expired SA hits",
    })
    
    ipsecEbpfSARekeyingTotal = promauto.NewCounter(prometheus.CounterOpts{
        Name: "ipsec_ebpf_sa_rekeying_total",
        Help: "Total packets during SA rekeying",
    })
    
    ipsecEbpfMapFullErrors = promauto.NewCounter(prometheus.CounterOpts{
        Name: "ipsec_ebpf_map_full_errors_total",
        Help: "Total map insertion failures due to capacity",
    })
    
    // Lifecycle Events
    ipsecXfrmSACreated = promauto.NewCounter(prometheus.CounterOpts{
        Name: "ipsec_xfrm_sa_created_total",
        Help: "Total SAs created by XFRM",
    })
    
    ipsecXfrmSADeleted = promauto.NewCounter(prometheus.CounterOpts{
        Name: "ipsec_xfrm_sa_deleted_total",
        Help: "Total SAs deleted from XFRM",
    })
    
    ipsecXfrmSPICollisions = promauto.NewCounter(prometheus.CounterOpts{
        Name: "ipsec_xfrm_spi_collisions_total",
        Help: "Total SPI reuse detections",
    })
    
    // Sync Health
    ipsecXfrmSyncLag = promauto.NewHistogram(prometheus.HistogramOpts{
        Name: "ipsec_xfrm_sync_lag_ms",
        Help: "Time from XFRM event to eBPF update (ms)",
        Buckets: []float64{1, 5, 10, 25, 50, 100, 250, 500, 1000},
    })
    
    ipsecXfrmSyncFailures = promauto.NewCounter(prometheus.CounterOpts{
        Name: "ipsec_xfrm_sync_failures_total",
        Help: "Total SA sync failures (before retry)",
    })
    
    ipsecXfrmOrphanedSAs = promauto.NewGauge(prometheus.GaugeOpts{
        Name: "ipsec_xfrm_orphaned_sas",
        Help: "Number of orphaned SAs found in last audit",
    })
    
    ipsecXfrmMissingSAs = promauto.NewGauge(prometheus.GaugeOpts{
        Name: "ipsec_xfrm_missing_sas",
        Help: "Number of missing SAs found in last full sync",
    })
    
    // Audit Metrics
    ipsecXfrmAuditDuration = promauto.NewHistogram(prometheus.HistogramOpts{
        Name: "ipsec_xfrm_audit_duration_seconds",
        Help: "Duration of map audit operation",
        Buckets: []float64{0.01, 0.05, 0.1, 0.5, 1, 2, 5, 10},
    })
    
    // Performance
    ipsecEbpfLookupLatency = promauto.NewHistogram(prometheus.HistogramOpts{
        Name: "ipsec_ebpf_lookup_latency_us",
        Help: "SA lookup latency in microseconds",
        Buckets: []float64{1, 5, 10, 25, 50, 100, 250, 500},
    })
)

// ExportMetrics - Goroutine to periodically export metrics
func (m *IPsecXFRMMonitor) ExportMetrics() {
    ticker := time.NewTicker(60 * time.Second)
    defer ticker.Stop()
    
    for {
        select {
        case <-ticker.C:
            m.collectAndExportMetrics()
        case <-m.stopCh:
            return
        }
    }
}

// collectAndExportMetrics - Gather and export current metrics
func (m *IPsecXFRMMonitor) collectAndExportMetrics() {
    // 1. Map statistics
    saCount, _ := m.dp.DpIPsecSACount()
    ipsecEbpfSACount.Set(float64(saCount))
    
    maxEntries := 102400
    utilization := float64(saCount) * 100.0 / float64(maxEntries)
    ipsecEbpfMapUtilization.Set(utilization)
    
    // 2. Per-SA statistics
    stats, _ := m.dp.DpIPsecStatsGetAll()
    
    totalPktsIn := uint64(0)
    totalPktsOut := uint64(0)
    totalBytesIn := uint64(0)
    totalBytesOut := uint64(0)
    
    for _, s := range stats {
        totalPktsIn += s.PacketsIn
        totalPktsOut += s.PacketsOut
        totalBytesIn += s.BytesIn
        totalBytesOut += s.BytesOut
    }
    
    ipsecEbpfPacketsTotal.WithLabelValues("inbound").Add(float64(totalPktsIn))
    ipsecEbpfPacketsTotal.WithLabelValues("outbound").Add(float64(totalPktsOut))
    ipsecEbpfBytesTotal.WithLabelValues("inbound").Add(float64(totalBytesIn))
    ipsecEbpfBytesTotal.WithLabelValues("outbound").Add(float64(totalBytesOut))
    
    // 3. Calculate throughput (bytes/sec → Mbps)
    if m.lastBytesIn > 0 {
        bytesDelta := totalBytesIn - m.lastBytesIn
        mbps := float64(bytesDelta) * 8 / 1000000 / 60  // 60s interval
        ipsecEbpfThroughputMbps.WithLabelValues("inbound").Set(mbps)
    }
    m.lastBytesIn = totalBytesIn
    
    // 4. Error counters (read from eBPF trace codes)
    // These are incremented in handleXFRMUpdate() and eBPF code
    
    tk.LogIt(tk.LogDebug, "[IPsec-Metrics] Exported: SA=%d, util=%.1f%%, pkts=%d, bytes=%d\n",
        saCount, utilization, totalPktsIn, totalBytesIn)
}
```

---

### 1.2 Metric Collection Points

```go
// File: pkg/loxinet/ipsec_xfrm.go

// Instrument SA creation
func (m *IPsecXFRMMonitor) handleXFRMUpdate(update netlink.XfrmStateUpdate) {
    startTime := time.Now()
    
    switch update.Type {
    case netlink.XfrmStateAdd:
        ipsecXfrmSACreated.Inc()  // ← Metric
        m.syncSAToEBPF(&update.XfrmState, SAStateEstablished)
        
    case netlink.XfrmStateDelete:
        ipsecXfrmSADeleted.Inc()  // ← Metric
        m.removeSAFromEBPF(uint32(update.XfrmState.Spi))
    }
    
    // Measure sync lag
    syncLag := time.Since(startTime)
    ipsecXfrmSyncLag.Observe(float64(syncLag.Milliseconds()))  // ← Metric
}

// Instrument SPI collision detection
func (m *IPsecXFRMMonitor) syncSAToEBPF(state *netlink.XfrmState, saState uint8) {
    spi := uint32(state.Spi)
    
    existingSA, err := m.dp.DpIPsecSAGet(spi)
    if err == nil && existingSA != nil {
        if existingSA.TunnelID != tunnel.ID {
            ipsecXfrmSPICollisions.Inc()  // ← Metric
        }
    }
    
    // ... rest of sync logic ...
}

// Instrument map full errors
func (m *IPsecXFRMMonitor) addSAWithRetry(sa *IPsecSAEntry) error {
    err := m.dp.DpIPsecSAAdd(sa)
    
    if strings.Contains(err.Error(), "map full") {
        ipsecEbpfMapFullErrors.Inc()  // ← Metric
        m.handleMapFull()
    }
    
    // ... retry logic ...
}

// Instrument audit results
func (m *IPsecXFRMMonitor) auditIPsecMaps() {
    startTime := time.Now()
    
    // ... audit logic ...
    
    // Export results
    ipsecXfrmOrphanedSAs.Set(float64(orphanCount))  // ← Metric
    
    duration := time.Since(startTime)
    ipsecXfrmAuditDuration.Observe(duration.Seconds())  // ← Metric
}
```

---

## 2. Grafana Dashboards

### 2.1 Main Dashboard

**File:** `monitoring/grafana/ipsec-phase2-dashboard.json`

```json
{
  "dashboard": {
    "title": "IPsec Phase 2 - eBPF Offload",
    "panels": [
      {
        "title": "SA Count",
        "targets": [{
          "expr": "ipsec_ebpf_sa_count"
        }],
        "type": "graph"
      },
      {
        "title": "Map Utilization",
        "targets": [{
          "expr": "ipsec_ebpf_map_utilization_percent"
        }],
        "alert": {
          "conditions": [
            {"threshold": 80, "severity": "warning"},
            {"threshold": 90, "severity": "critical"}
          ]
        },
        "type": "gauge"
      },
      {
        "title": "Throughput (Mbps)",
        "targets": [{
          "expr": "rate(ipsec_ebpf_bytes_total[1m]) * 8 / 1000000"
        }],
        "type": "graph"
      },
      {
        "title": "Packet Rate",
        "targets": [{
          "expr": "rate(ipsec_ebpf_packets_total[1m])"
        }],
        "type": "graph"
      },
      {
        "title": "SA Lookup Misses",
        "targets": [{
          "expr": "rate(ipsec_ebpf_sa_not_found_total[5m])"
        }],
        "type": "graph"
      },
      {
        "title": "Sync Lag (P50/P95/P99)",
        "targets": [
          {"expr": "histogram_quantile(0.50, ipsec_xfrm_sync_lag_ms)"},
          {"expr": "histogram_quantile(0.95, ipsec_xfrm_sync_lag_ms)"},
          {"expr": "histogram_quantile(0.99, ipsec_xfrm_sync_lag_ms)"}
        ],
        "type": "graph"
      },
      {
        "title": "Orphaned SAs",
        "targets": [{
          "expr": "ipsec_xfrm_orphaned_sas"
        }],
        "alert": {
          "conditions": [{"threshold": 10, "severity": "warning"}]
        },
        "type": "singlestat"
      },
      {
        "title": "SPI Collisions",
        "targets": [{
          "expr": "rate(ipsec_xfrm_spi_collisions_total[1h])"
        }],
        "type": "singlestat"
      }
    ]
  }
}
```

**Dashboard URL:** `http://grafana:3000/d/ipsec-phase2`

---

### 2.2 Performance Dashboard

```
┌────────────────────────────────────────────────────────────┐
│                 IPsec Phase 2 Performance                  │
├────────────────────────────────────────────────────────────┤
│                                                            │
│  Throughput (Mbps)                Map Utilization         │
│  ┌───────────────────┐            ┌────────────┐          │
│  │       12,543      │            │    42%     │          │
│  │   ▲ +23% vs P1    │            │            │          │
│  └───────────────────┘            └────────────┘          │
│                                                            │
│  Latency P99 (ms)                 SA Count                │
│  ┌───────────────────┐            ┌────────────┐          │
│  │       0.087       │            │    4,234   │          │
│  │   ▼ -18% vs P1    │            │            │          │
│  └───────────────────┘            └────────────┘          │
│                                                            │
│  CPU Usage                        Memory Usage            │
│  ┌───────────────────┐            ┌────────────┐          │
│  │       67%         │            │    2.3GB   │          │
│  │   ▼ -13% vs P1    │            │    Stable  │          │
│  └───────────────────┘            └────────────┘          │
│                                                            │
└────────────────────────────────────────────────────────────┘
```

---

## 3. Alerting Rules

### 3.1 Prometheus Alert Rules

**File:** `monitoring/prometheus/ipsec-phase2-alerts.yml`

```yaml
groups:
  - name: ipsec_phase2
    interval: 30s
    rules:
      # Critical Alerts
      - alert: IPsecMapNearFull
        expr: ipsec_ebpf_map_utilization_percent > 90
        for: 5m
        labels:
          severity: critical
        annotations:
          summary: "IPsec eBPF map near capacity"
          description: "Map utilization at {{ $value }}% (>90% for 5min)"
          
      - alert: IPsecMapFull
        expr: ipsec_ebpf_map_full_errors_total > 0
        for: 1m
        labels:
          severity: critical
        annotations:
          summary: "IPsec eBPF map insertion failures"
          description: "{{ $value }} map full errors detected"
          
      - alert: IPsecHighSyncLag
        expr: histogram_quantile(0.95, ipsec_xfrm_sync_lag_ms) > 100
        for: 5m
        labels:
          severity: critical
        annotations:
          summary: "IPsec XFRM sync lag too high"
          description: "P95 sync lag {{ $value }}ms (>100ms for 5min)"
          
      # Warning Alerts
      - alert: IPsecMapHighUtilization
        expr: ipsec_ebpf_map_utilization_percent > 80
        for: 10m
        labels:
          severity: warning
        annotations:
          summary: "IPsec eBPF map high utilization"
          description: "Map utilization at {{ $value }}% (>80% for 10min)"
          
      - alert: IPsecOrphanedSAs
        expr: ipsec_xfrm_orphaned_sas > 10
        for: 5m
        labels:
          severity: warning
        annotations:
          summary: "IPsec orphaned SAs detected"
          description: "{{ $value }} orphaned SAs found in last audit"
          
      - alert: IPsecHighErrorRate
        expr: rate(ipsec_ebpf_sa_not_found_total[5m]) > 100
        for: 5m
        labels:
          severity: warning
        annotations:
          summary: "IPsec high SA lookup miss rate"
          description: "{{ $value }} SA misses/sec (could indicate sync issues)"
          
      - alert: IPsecSPICollisions
        expr: rate(ipsec_xfrm_spi_collisions_total[1h]) > 1
        for: 15m
        labels:
          severity: warning
        annotations:
          summary: "IPsec SPI collisions detected"
          description: "{{ $value }} SPI reuses per hour"
          
      # Info Alerts
      - alert: IPsecAuditSlow
        expr: ipsec_xfrm_audit_duration_seconds > 1
        for: 5m
        labels:
          severity: info
        annotations:
          summary: "IPsec map audit taking long"
          description: "Audit duration {{ $value }}s (>1s for 5min)"
```

---

### 3.2 Alert Routing

**File:** `monitoring/prometheus/alertmanager.yml`

```yaml
route:
  receiver: 'default'
  routes:
    - match:
        alertname: IPsecMapFull
      receiver: 'pagerduty-critical'
      continue: true
      
    - match:
        severity: critical
      receiver: 'pagerduty-critical'
      
    - match:
        severity: warning
      receiver: 'slack-ops'
      
    - match:
        severity: info
      receiver: 'email-ops'

receivers:
  - name: 'pagerduty-critical'
    pagerduty_configs:
      - service_key: '<PAGERDUTY_KEY>'
        
  - name: 'slack-ops'
    slack_configs:
      - api_url: '<SLACK_WEBHOOK>'
        channel: '#loxilb-alerts'
        
  - name: 'email-ops'
    email_configs:
      - to: 'ops@example.com'
        from: 'alerts@loxilb.io'
```

---

## 4. Operational Runbooks

### 4.1 High Map Utilization

**Alert:** `IPsecMapHighUtilization` (>80%)

**Symptoms:**
- Prometheus alert fired
- Grafana dashboard shows 80-90% utilization
- Not yet causing failures

**Investigation:**
```bash
# 1. Check actual SA count
kubectl exec llb1 -- curl -s http://localhost:11111/netlox/v1/config/ipsec/stats \
  | jq '.totalSAs'

# 2. Compare with kernel
kubectl exec llb1 -- ip xfrm state | grep -c "spi"

# 3. Check for orphaned entries
kubectl exec llb1 -- curl -s http://localhost:9090/api/v1/query?query=ipsec_xfrm_orphaned_sas

# 4. Check tunnel count
kubectl exec llb1 -- curl -s http://localhost:11111/netlox/v1/config/ipsec/tunnels \
  | jq '.tunnels | length'
```

**Actions:**
```bash
# Option 1: Trigger manual audit (may free up orphaned entries)
kubectl exec llb1 -- curl -X POST http://localhost:11111/netlox/v1/config/ipsec/audit

# Option 2: Increase map size (requires recompilation + restart)
# Edit loxilb-ebpf/common/llb_dpapi.h:
# #define LLB_IPSEC_SA_MAP_ENTRIES 204800  // 200K
kubectl exec llb1 -- make clean && make build
kubectl rollout restart deployment/loxilb

# Option 3: Reduce tunnel count (business decision)
# Identify and remove unused tunnels
```

---

### 4.2 Map Full (Critical)

**Alert:** `IPsecMapFull` (insertion failures)

**Symptoms:**
- New tunnels failing to create
- Logs: "map full" errors
- Emergency cleanup may have triggered

**Investigation:**
```bash
# 1. Check emergency cleanup logs
kubectl logs llb1 | grep -i "emergency cleanup"

# 2. Verify current SA count
kubectl exec llb1 -- bpftool map dump name ipsec_sa_map | grep -c "key:"

# 3. Check map capacity
kubectl exec llb1 -- bpftool map show name ipsec_sa_map | grep max_entries
```

**Immediate Actions:**
```bash
# 1. Disable Phase 2 (instant rollback to Phase 1)
kubectl exec llb1 -- curl -X POST http://localhost:11111/netlox/v1/config/ipsec \
  -d '{"ebpfOffloadEnabled": false}'

# 2. Trigger aggressive audit
kubectl exec llb1 -- curl -X POST http://localhost:11111/netlox/v1/config/ipsec/audit

# 3. Restart loxilb (clears eBPF maps)
kubectl rollout restart deployment/loxilb
```

**Root Cause Analysis:**
```bash
# Check for memory leak indicators
kubectl exec llb1 -- curl -s http://localhost:9090/api/v1/query?query=ipsec_xfrm_orphaned_sas[24h]

# Check tunnel churn rate
kubectl exec llb1 -- curl -s http://localhost:9090/api/v1/query?query=rate(ipsec_xfrm_sa_created_total[1h])
```

---

### 4.3 High Sync Lag

**Alert:** `IPsecHighSyncLag` (>100ms P95)

**Symptoms:**
- Slow XFRM event processing
- Increased SA lookup misses (during lag window)
- Possible system overload

**Investigation:**
```bash
# 1. Check system load
kubectl exec llb1 -- uptime
kubectl exec llb1 -- vmstat 1 5

# 2. Check CPU usage
kubectl top pod llb1

# 3. Check netlink buffer
kubectl exec llb1 -- dmesg | grep -i netlink

# 4. Check XFRM monitor goroutine
kubectl exec llb1 -- curl -s http://localhost:11111/debug/pprof/goroutine?debug=1 \
  | grep -A 5 "ipsec_xfrm"
```

**Actions:**
```bash
# Option 1: Increase audit frequency (compensate for missed events)
kubectl exec llb1 -- curl -X POST http://localhost:11111/netlox/v1/config/ipsec \
  -d '{"mapAuditInterval": 1}'  # Every 1 minute

# Option 2: Reduce tunnel churn (business decision)
# Increase tunnel lifetime to reduce rekeying frequency

# Option 3: Scale resources (if system overload)
kubectl scale deployment loxilb --replicas=3
```

---

### 4.4 Orphaned SAs

**Alert:** `IPsecOrphanedSAs` (>10 entries)

**Symptoms:**
- Periodic audit finding stale entries
- Map utilization slowly growing
- No corresponding kernel SAs

**Investigation:**
```bash
# 1. List orphaned SAs (from audit logs)
kubectl logs llb1 | grep "Orphaned SA"

# 2. Check if netlink events being missed
kubectl logs llb1 | grep "XFRM.*failed"

# 3. Verify XFRM monitor running
kubectl exec llb1 -- ps aux | grep xfrm
```

**Actions:**
```bash
# Orphaned entries are automatically cleaned by audit
# This alert is informational - indicates health of sync process

# If recurring, investigate netlink subscription
kubectl logs llb1 | grep -i "netlink subscribe"

# If frequent, increase audit frequency temporarily
kubectl exec llb1 -- curl -X POST http://localhost:11111/netlox/v1/config/ipsec \
  -d '{"mapAuditInterval": 2}'  # Every 2 minutes
```

---

## 5. Logging Strategy

### 5.1 Log Levels

```go
// DEBUG: Normal operations, high frequency
tk.LogIt(tk.LogDebug, "[IPsec-XFRM] SA synced: SPI=0x%08x, mark=%d\n", spi, mark)
tk.LogIt(tk.LogDebug, "[DP] IPsec SA lookup: SPI=0x%08x found\n", spi)

// INFO: Important events, low frequency
tk.LogIt(tk.LogInfo, "[IPsec-XFRM] SA created: SPI=0x%08x, tunnel=%d\n", spi, tunnelID)
tk.LogIt(tk.LogInfo, "[IPsec-XFRM] SA deleted: SPI=0x%08x (final_pkts=%d)\n", spi, pkts)
tk.LogIt(tk.LogInfo, "[IPsec-XFRM] Map audit complete: removed %d orphaned entries\n", count)

// WARNING: Recoverable issues, needs attention
tk.LogIt(tk.LogWarning, "[IPsec-XFRM] SPI collision: 0x%08x (old_tunnel=%d, new_tunnel=%d)\n", 
    spi, oldTunnel, newTunnel)
tk.LogIt(tk.LogWarning, "[IPsec-XFRM] High sync lag: %v (SPI=0x%08x)\n", lag, spi)
tk.LogIt(tk.LogWarning, "[IPsec-XFRM] Map utilization: %.1f%% (warning threshold)\n", util)

// ERROR: Failed operations, non-fatal
tk.LogIt(tk.LogError, "[IPsec-XFRM] SA sync failed (retry %d/%d): %v\n", retry, maxRetries, err)
tk.LogIt(tk.LogError, "[IPsec-XFRM] XFRM query failed: %v\n", err)

// CRITICAL: System-level issues, requires immediate action
tk.LogIt(tk.LogCritical, "[IPsec-XFRM] Map near capacity: %.1f%% (%d entries)\n", util, count)
tk.LogIt(tk.LogCritical, "[IPsec-XFRM] EMERGENCY: Removing oldest SAs to free space\n")
tk.LogIt(tk.LogCritical, "[IPsec-Rollback] AUTOMATIC ROLLBACK triggered (reason: %s)\n", reason)
```

---

### 5.2 Structured Logging

```go
// For analytics and parsing, use structured logs
type IPsecLogEntry struct {
    Timestamp   time.Time `json:"timestamp"`
    Level       string    `json:"level"`
    Component   string    `json:"component"`
    Event       string    `json:"event"`
    SPI         uint32    `json:"spi,omitempty"`
    TunnelID    uint32    `json:"tunnel_id,omitempty"`
    Packets     uint64    `json:"packets,omitempty"`
    Bytes       uint64    `json:"bytes,omitempty"`
    Error       string    `json:"error,omitempty"`
}

// Example usage
logEntry := IPsecLogEntry{
    Timestamp: time.Now(),
    Level:     "INFO",
    Component: "ipsec-xfrm",
    Event:     "sa_created",
    SPI:       0x12345678,
    TunnelID:  1,
}
tk.LogItJSON(tk.LogInfo, logEntry)
```

---

## 6. Health Checks

### 6.1 API Health Endpoint

```go
// File: api/restapi/handler/ipsec_handler.go

// GET /netlox/v1/config/ipsec/health
func (h *IPsecHandler) GetHealth(params operations.GetIPsecHealthParams) middleware.Responder {
    health := &models.IPsecHealth{
        Status: "healthy",
        Checks: make([]*models.HealthCheck, 0),
    }
    
    // Check 1: eBPF offload enabled
    if h.ipsec.config.EbpfOffloadEnabled {
        health.Checks = append(health.Checks, &models.HealthCheck{
            Name:   "ebpf_offload",
            Status: "enabled",
        })
    }
    
    // Check 2: XFRM monitor running
    if h.ipsec.xfrmMonitor != nil {
        health.Checks = append(health.Checks, &models.HealthCheck{
            Name:   "xfrm_monitor",
            Status: "running",
        })
    } else {
        health.Status = "degraded"
        health.Checks = append(health.Checks, &models.HealthCheck{
            Name:   "xfrm_monitor",
            Status: "stopped",
        })
    }
    
    // Check 3: Map utilization
    saCount, _ := h.dp.DpIPsecSACount()
    utilization := float64(saCount) * 100.0 / 102400
    
    check := &models.HealthCheck{
        Name:   "map_utilization",
        Status: "ok",
        Value:  utilization,
    }
    
    if utilization > 90 {
        health.Status = "degraded"
        check.Status = "critical"
    } else if utilization > 80 {
        check.Status = "warning"
    }
    
    health.Checks = append(health.Checks, check)
    
    // Check 4: Orphaned SA count
    orphaned := getOrphanedSACount()
    if orphaned > 10 {
        health.Status = "degraded"
        health.Checks = append(health.Checks, &models.HealthCheck{
            Name:   "orphaned_sas",
            Status: "warning",
            Value:  float64(orphaned),
        })
    }
    
    return operations.NewGetIPsecHealthOK().WithPayload(health)
}
```

**Usage:**
```bash
# Check health
curl http://localhost:11111/netlox/v1/config/ipsec/health

# Response:
{
  "status": "healthy",
  "checks": [
    {"name": "ebpf_offload", "status": "enabled"},
    {"name": "xfrm_monitor", "status": "running"},
    {"name": "map_utilization", "status": "ok", "value": 42.3},
    {"name": "orphaned_sas", "status": "ok", "value": 0}
  ]
}
```

---

## 7. Troubleshooting Guide

### Common Issues

| Issue | Symptoms | Investigation | Resolution |
|-------|----------|---------------|------------|
| **No eBPF fast-path** | All packets to kernel | Check feature flag, eBPF program loaded | Enable via API, reload eBPF |
| **SA not syncing** | Kernel has SA, eBPF doesn't | Check XFRM monitor running, netlink events | Restart loxilb, check logs |
| **Performance regression** | Throughput lower than baseline | Compare Phase 1 vs Phase 2 benchmarks | Rollback via API, investigate |
| **Map full errors** | New tunnels failing | Check SA count, orphaned entries | Trigger audit, increase capacity |
| **High memory usage** | loxilb using excessive RAM | Check for memory leaks, orphaned SAs | Audit maps, restart if needed |
| **SPI collisions frequent** | Multiple collisions per hour | Check tunnel churn rate, SPI randomness | Increase audit frequency |

---

## Summary

**Monitoring Stack:**

✅ **Prometheus Metrics** - 20+ metrics covering health, performance, errors  
✅ **Grafana Dashboards** - Main + performance dashboards  
✅ **Alerting Rules** - Critical, warning, info levels  
✅ **PagerDuty Integration** - 24/7 on-call for critical alerts  
✅ **Operational Runbooks** - Step-by-step troubleshooting  
✅ **Health Checks** - API endpoint for automated monitoring  
✅ **Structured Logging** - JSON logs for analytics  

**Key Metrics to Watch:**
- `ipsec_ebpf_map_utilization_percent` - Alert at 80%/90%
- `ipsec_xfrm_orphaned_sas` - Should be 0 after audit
- `ipsec_xfrm_sync_lag_ms` - P95 should be < 10ms
- `ipsec_ebpf_sa_not_found_total` - Rate should be low

**Alert Response Time:**
- Critical: < 5 minutes (PagerDuty)
- Warning: < 30 minutes (Slack)
- Info: Next business day (Email)

**Production Ready:** ✅ Comprehensive monitoring and operations support

---

## Phase 2 Design Series Complete

**All Documents:**
1. [Overview & Architecture](PHASE2_DESIGN_1_OVERVIEW.md)
2. [eBPF Map Lifecycle](PHASE2_DESIGN_2_MAP_LIFECYCLE.md)
3. [Implementation Plan](PHASE2_DESIGN_3_IMPLEMENTATION.md)
4. [Edge Cases & Errors](PHASE2_DESIGN_4_EDGE_CASES.md)
5. [Release Strategy](PHASE2_DESIGN_5_RELEASE.md)
6. [Testing & Validation](PHASE2_DESIGN_6_TESTING.md)
7. **[Monitoring & Operations](PHASE2_DESIGN_7_MONITORING.md)** (this document)

**Next Steps:**
1. Review all 7 design documents
2. Approve architecture and implementation plan
3. Begin 6-week implementation
4. Deploy to production using gradual rollout strategy

**Estimated Timeline:** 6 weeks implementation + 6 weeks rollout = **12 weeks total**
