# vLLM Monitor: Ring Buffer Resilience & Self-Health Metrics

## Document Information

| Field | Value |
|-------|-------|
| Version | 1.0.0 |
| Status | Implementation Ready |
| Audience | Backend / Platform Engineers |
| Related | [Bug Fixes](VLLM_BUG_FIXES_AND_STABILITY.md), [Cross-Layer Correlation](VLLM_CROSS_LAYER_CORRELATION.md) |

---

## Overview

This document covers two production-operation concerns:

1. **Ring Buffer Resilience** — what happens when the BPF ring buffer fails, fills up, or the kernel-side connection is severed, and how the agent recovers automatically.
2. **Self-Health Metrics** — how the agent exposes its own operational state as Prometheus metrics so operators can distinguish "vLLM is idle" from "the agent is broken."

---

## Part 1: Ring Buffer Resilience

### Current Behavior (Broken)

**File:** [pkg/aimon/vllm/vllm_marker_monitor.go](../../pkg/aimon/vllm/vllm_marker_monitor.go) — `readEvents()`

```go
// Current error handling in readEvents():
record, err := m.ringBuf.Read()
if err != nil {
    if err == ringbuf.ErrClosed {
        return  // clean exit — correct
    }
    // ALL other errors: just log and keep looping
    atomic.AddUint64(&m.parseErrors, 1)
    log.Printf("Ring buffer read error: %v", err)
    continue  // ← will loop forever, incrementing error counter with no recovery
}
```

**Failure modes this misses:**

| Failure | Current Behavior | Correct Behavior |
|---|---|---|
| Kernel BPF map FD invalidated (OOM, admin unload) | Loops indefinitely, burns CPU | Detect, attempt reload and reattach |
| Ring buffer poll returns repeated `EAGAIN` | Silent success (returns empty) | Already OK — `Read()` blocks |
| Ring buffer overflowed (producer dropped events) | Not detectable from Go side | Count via BPF map stats; expose metric |
| Process restart without agent restart | New PID not discovered for 10s | Already handled by `periodicProcessDiscovery` |
| eBPF collection unloaded externally | Next `Read()` returns error | Trigger reconnect sequence |

### Implementation

#### 1a — Error Classification and Backoff

Replace the `continue` loop in `readEvents` with a classified error handler:

```go
func (m *VLLMMarkerMonitor) readEvents(ctx context.Context) {
    log.Printf("[vllm-marker-monitor] Ring buffer reader started")

    consecutiveErrors := uint32(0)
    const maxConsecutiveErrors = 10
    const reconnectCooldown = 5 * time.Second

    for {
        select {
        case <-ctx.Done():
            return
        case <-m.stopCh:
            return
        default:
        }

        record, err := m.ringBuf.Read()

        if err != nil {
            if err == ringbuf.ErrClosed {
                log.Printf("[vllm-marker-monitor] Ring buffer closed — exiting reader")
                return
            }

            consecutiveErrors++
            atomic.AddUint64(&m.parseErrors, 1)
            log.Printf("[vllm-marker-monitor] Ring buffer error #%d: %v", consecutiveErrors, err)

            if consecutiveErrors >= maxConsecutiveErrors {
                log.Printf("[vllm-marker-monitor] %d consecutive errors — attempting ring buffer reconnect",
                    consecutiveErrors)

                if reconnected := m.reconnectRingBuffer(ctx, reconnectCooldown); reconnected {
                    consecutiveErrors = 0
                    log.Printf("[vllm-marker-monitor] Ring buffer reconnected successfully")
                } else {
                    log.Printf("[vllm-marker-monitor] Ring buffer reconnect failed — will retry in %v",
                        reconnectCooldown)
                    select {
                    case <-time.After(reconnectCooldown):
                    case <-ctx.Done():
                        return
                    case <-m.stopCh:
                        return
                    }
                }
            }
            continue
        }

        // Successful read: reset error counter
        consecutiveErrors = 0
        atomic.AddUint64(&m.eventsReceived, 1)

        event, err := m.parseEvent(record.RawSample)
        if err != nil {
            atomic.AddUint64(&m.parseErrors, 1)
            log.Printf("[vllm-marker-monitor] Parse error: %v", err)
            continue
        }

        select {
        case m.eventCh <- event:
        default:
            atomic.AddUint64(&m.eventsDropped, 1)
        }
    }
}
```

#### 1b — `reconnectRingBuffer()` implementation

This attempts to recreate the ring buffer reader from the existing `ebpf.Collection` without reloading the BPF object from disk. This is the lower-cost path that works when the BPF map still exists but the reader FD was invalidated.

```go
// reconnectRingBuffer attempts to close the existing ring buffer reader and create a new one
// from the already-loaded ebpf.Collection. Returns true on success.
// If the collection itself is invalid, it falls back to a full eBPF reload.
func (m *VLLMMarkerMonitor) reconnectRingBuffer(ctx context.Context, cooldown time.Duration) bool {
    m.mu.Lock()
    defer m.mu.Unlock()

    atomic.AddUint64(&m.ringbufReconnects, 1)

    // Close the existing reader
    if m.ringBuf != nil {
        m.ringBuf.Close()
        m.ringBuf = nil
    }

    // Wait before attempting to reopen
    select {
    case <-time.After(cooldown):
    case <-ctx.Done():
        return false
    }

    // Attempt fast path: recreate reader from existing collection
    if m.collection != nil {
        rbMap := m.collection.Maps["vllm_marker_events"]
        if rbMap != nil {
            rb, err := ringbuf.NewReader(rbMap)
            if err == nil {
                m.ringBuf = rb
                log.Printf("[vllm-marker-monitor] Ring buffer reader recreated from existing collection")
                return true
            }
            log.Printf("[vllm-marker-monitor] Fast-path reconnect failed: %v — trying full reload", err)
        }

        // Fast path failed: close the collection too
        m.collection.Close()
        m.collection = nil
    }

    // Full reload path: reload eBPF from disk and reattach uprobes
    log.Printf("[vllm-marker-monitor] Performing full eBPF reload from %s", m.bpfObjPath)

    if err := m.loadEBPFProgramsLocked(ctx); err != nil {
        log.Printf("[vllm-marker-monitor] Full reload failed: %v", err)
        return false
    }

    // Reattach uprobes to all previously attached PIDs
    pids := make([]int, 0, len(m.attachedPIDs))
    for pid := range m.attachedPIDs {
        pids = append(pids, pid)
    }
    m.attachedPIDs = make(map[int]struct{})
    m.links = make(map[int][]link.Link)

    for _, pid := range pids {
        if err := m.attachProbesLocked(ctx, pid); err != nil {
            log.Printf("[vllm-marker-monitor] Failed to reattach to PID %d: %v", pid, err)
        } else {
            log.Printf("[vllm-marker-monitor] Reattached to PID %d after reload", pid)
        }
    }

    return true
}
```

**Note:** `loadEBPFProgramsLocked` and `attachProbesLocked` are the lock-already-held versions of existing methods. Refactor `LoadEBPFPrograms` and `AttachProbes` to separate the lock acquisition from the body, so the reconnect path can call the body without double-locking.

#### 1c — Add `ringbufReconnects` atomic counter to `VLLMMarkerMonitor`

```go
type VLLMMarkerMonitor struct {
    // ...
    eventsReceived    uint64  // existing
    eventsDropped     uint64  // existing
    parseErrors       uint64  // existing
    ringbufReconnects uint64  // NEW
}
```

---

#### 1d — Backpressure Detection

Ring buffer overflow (producer dropping events because the consumer is too slow) is not detectable via the Go `ringbuf.Read()` API directly. BPF-side drops are counted in the ring buffer map's internal state.

**Option A: BPF map stats via `bpftool`**

Parse `/sys/kernel/debug/bpf` stats. This is fragile and not recommended.

**Option B: Expose drop counter in BPF and read from map**

Add a `BPF_MAP_TYPE_ARRAY` counter in the BPF program that the producer increments on `bpf_ringbuf_submit` failure:

```c
// In vllm_marker_uprobe.bpf.c
struct {
    __uint(type, BPF_MAP_TYPE_ARRAY);
    __uint(max_entries, 2);
    __type(key, __u32);
    __type(value, __u64);
} agent_stats SEC(".maps");

// key=0: events submitted; key=1: events dropped (ring full)

// On submit:
if (bpf_ringbuf_submit(event, 0) != 0) {
    __u32 key = 1;
    __u64 *val = bpf_map_lookup_elem(&agent_stats, &key);
    if (val) __sync_fetch_and_add(val, 1);
}
```

In Go, poll this map in `periodicCleanup()` and expose as a metric:

```go
// In periodicCleanup() tick:
dropped := m.readBPFDropCounter()
if dropped > m.lastBPFDropCount {
    delta := dropped - m.lastBPFDropCount
    m.metrics.RingbufBPFDropsTotal.WithLabelValues(m.instance, m.deviceID).Add(float64(delta))
    log.Printf("[vllm-marker-monitor] BPF ring buffer dropped %d events (producer side)", delta)
    m.lastBPFDropCount = dropped
}
```

**Option C (simpler short-term): Go-side drop rate alarm**

Track `eventsDropped` delta per minute. If delta > 100/min, log a warning:

```go
// In periodicCleanup():
dropped := atomic.LoadUint64(&m.eventsDropped)
if dropped-m.lastDropSnapshot > 100 {
    log.Printf("[vllm-marker-monitor] WARNING: %d events dropped in last interval — "+
        "consider increasing EventChanSize (current=%d) or ring buffer size",
        dropped-m.lastDropSnapshot, cap(m.eventCh))
}
m.lastDropSnapshot = dropped
```

---

## Part 2: Self-Health Metrics

### Why They Are Needed

Without self-health metrics, an operator seeing zero values in a Grafana panel cannot distinguish:
- **"vLLM is idle"** — no requests, correct behavior
- **"The agent crashed"** — ring buffer dead, metrics frozen
- **"eBPF uprobe detached"** — vLLM is processing but events aren't reaching Go at all
- **"Event channel full"** — events flowing from BPF but dropped in Go

### Metric Definitions

All new metrics use namespace `loxilb_agent` and name prefix `vllm_monitor_`.

---

#### Add `AgentSelfMetrics` struct

**File:** [pkg/aimon/common/metrics_registry.go](../../pkg/aimon/common/metrics_registry.go)

Add a new top-level struct (separate from `VLLMMetrics` so it can be reused for Triton etc.):

```go
// AgentSelfMetrics tracks the operational health of a framework monitor.
// Exposed at :9090/metrics alongside inference metrics.
type AgentSelfMetrics struct {
    // Event throughput
    EventsReceivedTotal *prometheus.CounterVec  // labels: instance, framework
    EventsDroppedTotal  *prometheus.CounterVec  // labels: instance, framework
    ParseErrorsTotal    *prometheus.CounterVec  // labels: instance, framework

    // Ring buffer health
    RingbufReconnectsTotal *prometheus.CounterVec  // labels: instance, framework
    RingbufBPFDropsTotal   *prometheus.CounterVec  // labels: instance, framework (from BPF map)

    // Process attachment
    ActivePIDs     *prometheus.GaugeVec   // labels: instance, framework — PIDs with uprobes attached
    UprobeAttachErrors *prometheus.CounterVec // labels: instance, framework

    // Correlation health
    ActiveRequests      *prometheus.GaugeVec   // labels: instance, framework — requests in correlator
    CorrelatorEvictions *prometheus.CounterVec  // labels: instance, framework — LRU evictions
    StaleRequestsRemoved *prometheus.CounterVec // labels: instance, framework — CleanupStale count

    // Cross-layer attribution (if enabled)
    CUDAAttributionMissTotal *prometheus.CounterVec  // labels: instance, framework
    NetAttributionMissTotal  *prometheus.CounterVec  // labels: instance, framework

    // Agent uptime
    LastEventTimestamp *prometheus.GaugeVec   // labels: instance, framework — Unix ns of last event
}
```

```go
func NewAgentSelfMetrics() *AgentSelfMetrics {
    labels := []string{"instance", "framework"}

    return &AgentSelfMetrics{
        EventsReceivedTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
            Namespace: "loxilb_agent",
            Name:      "monitor_events_received_total",
            Help:      "Total events read from BPF ring buffer by framework monitor",
        }, labels),

        EventsDroppedTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
            Namespace: "loxilb_agent",
            Name:      "monitor_events_dropped_total",
            Help:      "Events dropped (Go-side event channel full)",
        }, labels),

        ParseErrorsTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
            Namespace: "loxilb_agent",
            Name:      "monitor_parse_errors_total",
            Help:      "Binary event parse failures",
        }, labels),

        RingbufReconnectsTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
            Namespace: "loxilb_agent",
            Name:      "monitor_ringbuf_reconnects_total",
            Help:      "Ring buffer reconnect attempts triggered by consecutive errors",
        }, labels),

        RingbufBPFDropsTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
            Namespace: "loxilb_agent",
            Name:      "monitor_ringbuf_bpf_drops_total",
            Help:      "Events dropped by BPF producer (ring buffer full on kernel side)",
        }, labels),

        ActivePIDs: prometheus.NewGaugeVec(prometheus.GaugeOpts{
            Namespace: "loxilb_agent",
            Name:      "monitor_active_pids",
            Help:      "Number of processes with uprobes currently attached",
        }, labels),

        UprobeAttachErrors: prometheus.NewCounterVec(prometheus.CounterOpts{
            Namespace: "loxilb_agent",
            Name:      "monitor_uprobe_attach_errors_total",
            Help:      "Uprobe attachment failures during process discovery",
        }, labels),

        ActiveRequests: prometheus.NewGaugeVec(prometheus.GaugeOpts{
            Namespace: "loxilb_agent",
            Name:      "monitor_active_requests",
            Help:      "Number of in-flight requests tracked in the event correlator",
        }, labels),

        CorrelatorEvictions: prometheus.NewCounterVec(prometheus.CounterOpts{
            Namespace: "loxilb_agent",
            Name:      "monitor_correlator_evictions_total",
            Help:      "Requests evicted from correlator due to capacity overflow (requestTimeout ok, this is LRU eviction)",
        }, labels),

        StaleRequestsRemoved: prometheus.NewCounterVec(prometheus.CounterOpts{
            Namespace: "loxilb_agent",
            Name:      "monitor_stale_requests_removed_total",
            Help:      "Requests removed by CleanupStale (incomplete requests that timed out)",
        }, labels),

        LastEventTimestamp: prometheus.NewGaugeVec(prometheus.GaugeOpts{
            Namespace: "loxilb_agent",
            Name:      "monitor_last_event_timestamp_ns",
            Help:      "Unix nanoseconds of the last successfully parsed event. Use to detect monitor deadlock.",
        }, labels),
    }
}
```

---

#### Add `selfMetrics` field to `VLLMMarkerMonitor`

```go
type VLLMMarkerMonitor struct {
    // ...
    selfMetrics *common.AgentSelfMetrics  // NEW
}
```

Initialize in `Initialize()`:

```go
m.selfMetrics = common.NewAgentSelfMetrics()
// Initialize all label combinations to 0
m.selfMetrics.EventsReceivedTotal.WithLabelValues(m.instance, "vllm").Add(0)
m.selfMetrics.EventsDroppedTotal.WithLabelValues(m.instance, "vllm").Add(0)
// ... etc for all counters
m.selfMetrics.ActivePIDs.WithLabelValues(m.instance, "vllm").Set(0)
m.selfMetrics.ActiveRequests.WithLabelValues(m.instance, "vllm").Set(0)
```

---

#### Update existing atomic counters to also update `selfMetrics`

Update `readEvents()` to feed `selfMetrics`:

```go
// On successful read:
atomic.AddUint64(&m.eventsReceived, 1)
m.selfMetrics.EventsReceivedTotal.WithLabelValues(m.instance, "vllm").Inc()
m.selfMetrics.LastEventTimestamp.WithLabelValues(m.instance, "vllm").
    Set(float64(time.Now().UnixNano()))

// On dropped event:
atomic.AddUint64(&m.eventsDropped, 1)
m.selfMetrics.EventsDroppedTotal.WithLabelValues(m.instance, "vllm").Inc()

// On parse error:
atomic.AddUint64(&m.parseErrors, 1)
m.selfMetrics.ParseErrorsTotal.WithLabelValues(m.instance, "vllm").Inc()

// On reconnect attempt:
atomic.AddUint64(&m.ringbufReconnects, 1)
m.selfMetrics.RingbufReconnectsTotal.WithLabelValues(m.instance, "vllm").Inc()
```

Expose `selfMetrics` in `GetMetrics()`:

```go
func (m *VLLMMarkerMonitor) GetMetrics() []prometheus.Collector {
    collectors := m.metrics.AllCollectors()
    if m.selfMetrics != nil {
        collectors = append(collectors, m.selfMetrics.AllCollectors()...)
    }
    return collectors
}
```

---

#### Update `periodicCleanup()` to refresh gauge-type self-metrics

In the cleanup goroutine tick (from [Bug Fix Item 6](VLLM_BUG_FIXES_AND_STABILITY.md)):

```go
func (m *VLLMMarkerMonitor) periodicCleanup(ctx context.Context) {
    ticker := time.NewTicker(m.cleanupInterval)
    defer ticker.Stop()

    for {
        select {
        case <-ctx.Done():
            return
        case <-m.stopCh:
            return
        case <-ticker.C:
            // CleanupStale
            removed := m.correlator.CleanupStale()
            if removed > 0 {
                m.selfMetrics.StaleRequestsRemoved.WithLabelValues(m.instance, "vllm").
                    Add(float64(removed))
                log.Printf("[vllm-marker-monitor] Cleaned %d stale requests", removed)
            }

            // Refresh gauge metrics (cannot be set on each event without lock overhead)
            active := m.correlator.GetActiveRequests()
            m.selfMetrics.ActiveRequests.WithLabelValues(m.instance, "vllm").Set(float64(active))

            m.mu.RLock()
            pidCount := len(m.attachedPIDs)
            m.mu.RUnlock()
            m.selfMetrics.ActivePIDs.WithLabelValues(m.instance, "vllm").Set(float64(pidCount))

            // Eviction counter from correlator (new method needed on EventCorrelator)
            _, _, _, timedOut := m.correlator.GetStatistics()
            m.selfMetrics.CorrelatorEvictions.WithLabelValues(m.instance, "vllm").
                // Use a snapshot approach: GetStatistics returns cumulative total
                // Only track delta with a local counter
                Add(0)  // see note below

            // PID reap
            m.reapExitedPIDs(ctx)
        }
    }
}
```

**Note on `CorrelatorEvictions`:** `GetStatistics()` returns `timedOutRequests`, which is cumulative. To emit a delta as a counter, store `lastTimedOutSnapshot uint64` in `VLLMMarkerMonitor` and compute:

```go
_, _, _, newTimedOut := m.correlator.GetStatistics()
delta := newTimedOut - m.lastTimedOutSnapshot
if delta > 0 {
    m.selfMetrics.CorrelatorEvictions.WithLabelValues(m.instance, "vllm").Add(float64(delta))
}
m.lastTimedOutSnapshot = newTimedOut
```

---

#### Uprobe attach error tracking

In `AttachProbes()`, count failures per symbol:

```go
for _, target := range probeTargets {
    l, err := ex.Uprobe(target.funcName, prog, &link.UprobeOptions{PID: pid})
    if err != nil {
        log.Printf("[vllm-marker-monitor] Warning: failed to attach uprobe %s: %v", target.funcName, err)
        if m.selfMetrics != nil {
            m.selfMetrics.UprobeAttachErrors.WithLabelValues(m.instance, "vllm").Inc()
        }
        continue
    }
    pidLinks = append(pidLinks, l)
}
```

---

### Grafana: Agent Health Dashboard

Create a new dashboard `agent-health.json` (or add a row to existing dashboards).

#### Key panels and their queries:

**Event throughput:**
```promql
rate(loxilb_agent_monitor_events_received_total{instance=~"$instance",framework="vllm"}[1m])
```

**Drop rate — Go-side (channel full):**
```promql
rate(loxilb_agent_monitor_events_dropped_total{instance=~"$instance",framework="vllm"}[1m])
```
> Alert threshold: > 10/min

**Drop rate — BPF-side (ring buffer overflow):**
```promql
rate(loxilb_agent_monitor_ringbuf_bpf_drops_total{instance=~"$instance",framework="vllm"}[1m])
```
> Alert threshold: > 0/min (any BPF-side drop should be investigated)

**Parse error rate:**
```promql
rate(loxilb_agent_monitor_parse_errors_total{instance=~"$instance",framework="vllm"}[1m])
```
> Alert threshold: > 0/min consistently (indicates BPF/Go struct mismatch)

**Reconnect events:**
```promql
increase(loxilb_agent_monitor_ringbuf_reconnects_total{instance=~"$instance"}[5m])
```
> Alert threshold: > 0 in any 5-min window

**Monitor liveness (last event age):**
```promql
(time() - loxilb_agent_monitor_last_event_timestamp_ns{instance=~"$instance",framework="vllm"} / 1e9)
```
> Alert threshold: > 300s (5 minutes since last event while vLLM is expected to be running)

**Active PIDs:**
```promql
loxilb_agent_monitor_active_pids{instance=~"$instance",framework="vllm"}
```

**Correlator backlog:**
```promql
loxilb_agent_monitor_active_requests{instance=~"$instance",framework="vllm"}
```
> Alert threshold: > 5000 (approaching 10k limit — indicates large number of stuck/incomplete requests)

**Stale request cleanup rate:**
```promql
rate(loxilb_agent_monitor_stale_requests_removed_total{instance=~"$instance"}[5m])
```
> Persistent high rate = vLLM requests not completing properly (aborts, vLLM restarts)

---

### Alerting Rules

Add to `monitoring/prometheus/alert_rules.yml`:

```yaml
groups:
  - name: loxilb_agent_vllm_monitor_health
    rules:
      - alert: VLLMMonitorStale
        expr: |
          (time() - loxilb_agent_monitor_last_event_timestamp_ns{framework="vllm"} / 1e9) > 300
          and loxilb_agent_monitor_active_pids{framework="vllm"} > 0
        for: 1m
        labels:
          severity: warning
        annotations:
          summary: "vLLM monitor has not received events for >5 minutes despite attached PIDs"
          description: "Instance {{ $labels.instance }} last event was {{ $value }}s ago"

      - alert: VLLMMonitorHighDropRate
        expr: |
          rate(loxilb_agent_monitor_events_dropped_total{framework="vllm"}[5m]) > 10
        for: 2m
        labels:
          severity: warning
        annotations:
          summary: "vLLM monitor is dropping >10 events/s (Go event channel full)"
          description: "Increase EventChanSize in VLLMMarkerMonitorConfig (current default 10000)"

      - alert: VLLMMonitorBPFDrops
        expr: |
          increase(loxilb_agent_monitor_ringbuf_bpf_drops_total{framework="vllm"}[5m]) > 0
        for: 0m
        labels:
          severity: warning
        annotations:
          summary: "vLLM monitor BPF ring buffer is dropping events on kernel side"
          description: "Increase AI_FRAMEWORK_RINGBUF_SIZE in ai_framework_common.bpf.h"

      - alert: VLLMMonitorParseErrors
        expr: |
          rate(loxilb_agent_monitor_parse_errors_total{framework="vllm"}[5m]) > 0
        for: 5m
        labels:
          severity: critical
        annotations:
          summary: "vLLM monitor has persistent binary parse errors — BPF/Go struct mismatch"
          description: "Check aiEventHeaderSize constant matches sizeof(ai_event_header) in BPF header"

      - alert: VLLMMonitorRingbufReconnect
        expr: |
          increase(loxilb_agent_monitor_ringbuf_reconnects_total{framework="vllm"}[15m]) > 0
        for: 0m
        labels:
          severity: warning
        annotations:
          summary: "vLLM monitor ring buffer reconnected"
          description: "BPF ring buffer was disrupted and agent attempted reconnect"

      - alert: VLLMCorrelatorNearCapacity
        expr: |
          loxilb_agent_monitor_active_requests{framework="vllm"} > 8000
        for: 5m
        labels:
          severity: warning
        annotations:
          summary: "vLLM event correlator is near capacity ({{ $value }}/10000)"
          description: "Many in-flight or incomplete requests. Check for vLLM aborts or dropped request_complete events."
```

---

## File Change Checklist

| File | Change |
|---|---|
| `pkg/aimon/vllm/vllm_marker_monitor.go` | Replace `continue` error loop with classified handler; add `reconnectRingBuffer()`; add `ringbufReconnects` atomic; add `lastBPFDropCount`/`lastDropSnapshot` snapshot fields; update `readEvents` to set `LastEventTimestamp`; add `GetMetrics()` to include `selfMetrics` |
| `pkg/aimon/common/metrics_registry.go` | Add `AgentSelfMetrics` struct and `NewAgentSelfMetrics()` |
| `gpu-ebpf/programs/vllm_marker_uprobe.bpf.c` | Add `agent_stats` BPF array map; increment key=1 on `bpf_ringbuf_submit` failure |
| `monitoring/grafana/dashboards/agent-health.json` | **New file** — agent self-monitoring dashboard |
| `monitoring/prometheus/alert_rules.yml` | Add `loxilb_agent_vllm_monitor_health` alert group |

---

## Testing Strategy

### Unit Tests

**`readEvents` error recovery:**
```go
func TestReadEventsReconnectsOnConsecutiveErrors(t *testing.T) {
    // inject a mock ring buffer that returns errors maxConsecutiveErrors times
    // then succeeds — verify reconnect was called once
}
```

**`reconnectRingBuffer` fast path:**
```go
func TestReconnectFastPath_RecreatesReaderFromExistingCollection(t *testing.T) {
    // inject a collection with a ring buffer map
    // simulate m.ringBuf.Read() returning io.ErrUnexpectedEOF
    // verify m.ringBuf is replaced with a new reader
    // verify m.collection is unchanged
}
```

### Integration Tests

**Ring buffer overflow simulation:**
```
1. Pause the Go consumer (stop the readEvents goroutine)
2. Generate 1000+ vLLM events rapidly
3. Resume consumer
4. Verify loxilb_agent_monitor_ringbuf_bpf_drops_total increments
```

**Full reload scenario:**
```
1. Unload the BPF programs using bpftool: bpftool prog unload id <ID>
2. Verify agent logs show reconnect attempt and full reload
3. Verify agent resumes consuming events after reload
4. Verify loxilb_agent_monitor_ringbuf_reconnects_total == 1
```

**Monitor liveness across vLLM restart:**
```
1. Kill vLLM process
2. Verify loxilb_agent_monitor_active_pids drops to 0 within 70s (1 cleanup tick)
3. Restart vLLM
4. Verify loxilb_agent_monitor_active_pids rises back to > 0 within 10s (discovery tick)
5. Verify events flow and LastEventTimestamp updates
```
