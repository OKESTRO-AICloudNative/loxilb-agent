# vLLM Multi-Layer Cross-Layer Correlation: Implementation Plan

## Document Information

| Field | Value |
|-------|-------|
| Version | 1.0.0 |
| Status | Implementation Ready |
| Audience | Backend / eBPF Engineers |
| Related | [Bug Fixes](VLLM_BUG_FIXES_AND_STABILITY.md), [Ring Buffer Resilience](VLLM_RINGBUF_RESILIENCE.md) |

---

## Overview

This document describes how to implement **cross-layer event attribution** — linking CUDA GPU events and TCP network events to individual vLLM inference requests tracked by the existing `EventCorrelator`.

### What Exists Today

```
Layer 1 (kprobes → commonmon):   TCP bytes, RTT, scheduler context switches  ─┐
Layer 2 (uprobes → aimon/vllm):  request_arrive → prefill → decode → complete  ├─ ISOLATED SILOS
Layer 3 (uprobes → gpumon):      cudaMalloc, cudaMemcpy, cudaLaunchKernel      ─┘
```

Each layer reads its own BPF ring buffer, maintains its own metrics, and nothing joins them. A developer asking "how much GPU memory did this specific inference request allocate during prefill?" gets no answer from the current system.

### What This Feature Adds

```
Layer 2 (vLLM Markers) is the anchor:
  ┌─ RequestState carries phase windows: {PrefillStartNs, PrefillEndNs, DecodeWindows[]}
  │
  ├── CUDA event (cudaMalloc, PID=54321, ts=5.001s)
  │     → lookup RequestState for PID=54321 at ts=5.001s
  │     → ts falls within PrefillStartNs=5.000s..PrefillEndNs=5.010s
  │     → attribute allocation to THIS request's prefill phase
  │
  └── TCP event (tcp_recvmsg, PID=54321, ts=4.999s)
        → lookup RequestState for PID=54321 at ts=4.999s
        → ts is within 500ms before request_arrive=5.000s
        → bind TCP 4-tuple to THIS request (network ingress attribution)
```

---

## Architecture

### Data Flow

```
┌──────────────────────────────────────────────────────────────────────┐
│ pkg/aimon/vllm/VLLMMarkerMonitor                                     │
│                                                                      │
│  processEvents() goroutine                                           │
│    │                                                                 │
│    ├── aimon event from eventCh                                      │
│    │     → ProcessEvent() → correlator.ProcessEvent()               │
│    │                                                                 │
│    ├── CUDA event from cudaEventCh    ◄── injected by gpumon        │
│    │     → crossCorrelator.AttributeCUDAEvent()                     │
│    │                                                                 │
│    └── TCP event from netEventCh     ◄── injected by commonmon      │
│          → crossCorrelator.AttributeNetworkEvent()                  │
│                                                                      │
│  On RequestComplete: emit cross-layer histograms from RequestState   │
└──────────────────────────────────────────────────────────────────────┘
         │                         │
         ▼                         ▼
  pkg/gpumon/cuda_uprobe.go   pkg/commonmon/monitor.go
  (unchanged — new channel     (unchanged — new channel
   output only)                 output only)
```

### Key Design Decisions

| Decision | Choice | Rationale |
|---|---|---|
| Correlation key for CUDA | PID + timestamp window | CUDA events have no vLLM request ID |
| Attribution granularity | Per-request cumulative stats | Per-operation is too fine-grained for Prometheus |
| Where attribution runs | `VLLMMarkerMonitor.processEvents()` | Single goroutine, no additional lock needed |
| When metrics are emitted | At `RequestComplete` | Aggregates full lifecycle, matches Prometheus histogram model |
| CUDA event channel buffer | 1,000 items | Back-pressure protection; CUDA events not critical path |
| Network event channel buffer | 500 items | TCP events less frequent than CUDA |

---

## Step 1: Extend `RequestState` with Phase Windows and CUDA Stats

**File:** [pkg/aimon/common/event_correlator.go](../../pkg/aimon/common/event_correlator.go)

### 1a — Add `TimeWindow` type and `CUDAPhaseStats` struct

Add to the top of the file (before `RequestState`):

```go
// TimeWindow represents a [StartNs, EndNs] interval in nanoseconds.
// Used to correlate CUDA events to a vLLM inference phase.
type TimeWindow struct {
    StartNs uint64
    EndNs   uint64
}

// ContainsNs returns true if the given timestamp falls within the window.
// An open window (EndNs == 0) is never matched — the window must be closed first.
func (w TimeWindow) ContainsNs(tsNs uint64) bool {
    return w.EndNs > 0 && tsNs >= w.StartNs && tsNs <= w.EndNs
}

// CUDAPhaseStats holds accumulated CUDA events attributed to one vLLM request.
// Fields are updated by CrossLayerCorrelator.AttributeCUDAEvent().
type CUDAPhaseStats struct {
    // Memory
    PeakAllocBytes  uint64 // highest cudaMalloc-tracked bytes during request
    TotalAllocBytes uint64 // sum of all cudaMalloc sizes
    TotalFreeBytes  uint64 // sum of all cudaFree sizes

    // Transfers
    H2DBytes uint64 // host→device bytes (cudaMemcpyHostToDevice)
    D2HBytes uint64 // device→host bytes (cudaMemcpyDeviceToHost)

    // Kernels
    KernelLaunchCount uint32
    // DurationNs is the wall-time sum from KernelEntry→KernelExit (Phase 2 bpftime).
    // Set to 0 if bpftime events are not available (Phase 1 only).
    KernelDurationNs uint64

    // Per-phase attribution
    PrefillKernelCount  uint32
    PrefillKernelNs     uint64
    DecodeKernelCount   uint32
    DecodeKernelNs      uint64
}

// NetworkStats holds TCP-level attributes for one vLLM request.
type NetworkStats struct {
    SrcAddr      string
    DstAddr      string
    SrcPort      uint16
    DstPort      uint16
    RequestBytes uint64 // bytes received (prompt payload)
    ResponseBytes uint64 // bytes sent (completion payload)
    RTTUs         uint32 // last measured RTT in microseconds
    Retransmits   uint32
}
```

### 1b — Add new fields to `RequestState`

```go
type RequestState struct {
    // ... existing fields (do not change) ...
    RequestIDHigh uint64
    RequestIDLow  uint64
    PID           uint32
    DeviceID      uint8
    FrameworkType FrameworkType
    ArriveTime    time.Time
    PrefillStartNs  uint64
    PrefillEndNs    uint64
    DecodeStartNs   uint64
    LastDecodeEndNs uint64
    PromptTokens     uint32
    GeneratedTokens  uint32
    DecodeIterations uint32
    InPrefill  bool
    InDecode   bool
    Completed  bool
    Preempted  bool
    HasError   bool
    ErrorCode  uint32
    heapItem   *requestHeapItem  // from bug-fix Item 6

    // NEW: phase windows for cross-layer CUDA attribution
    DecodeWindows []TimeWindow  // one entry per decode iteration; Open={StartNs>0, EndNs=0}

    // NEW: accumulated cross-layer stats (updated by CrossLayerCorrelator)
    CUDA    CUDAPhaseStats
    Network NetworkStats

    // NEW: current phase label for CUDA attribution
    currentPhase string  // "prefill" | "decode" | ""
}
```

### 1c — Update phase handlers to open/close windows

In `handlePrefillStart`:
```go
state.currentPhase = "prefill"
```

In `handlePrefillEnd`:
```go
state.currentPhase = ""
```

In `handleDecodeStart`:
```go
state.currentPhase = "decode"
state.DecodeWindows = append(state.DecodeWindows, TimeWindow{StartNs: event.TimestampNs})
```

In `handleDecodeEnd`:
```go
state.currentPhase = ""
// Close the last open decode window
if len(state.DecodeWindows) > 0 {
    last := &state.DecodeWindows[len(state.DecodeWindows)-1]
    if last.EndNs == 0 {
        last.EndNs = event.TimestampNs
    }
}
```

### 1d — Add a `CurrentPhaseAt` lookup method to `EventCorrelator`

This is the core lookup used by `CrossLayerCorrelator`:

```go
// LookupActiveRequestForPID returns the RequestState for a given PID whose phase
// window contains tsNs, or the most recently active request if no window matches
// but a request is in-flight.
//
// Returns nil if no request for this PID is currently tracked.
// The caller must hold at most an RLock on the EventCorrelator.
func (c *EventCorrelator) LookupActiveRequestForPID(pid uint32, tsNs uint64) *RequestState {
    c.mu.RLock()
    defer c.mu.RUnlock()

    var best *RequestState
    var bestTime time.Time

    for _, state := range c.requests {
        if state.PID != pid {
            continue
        }

        // Check prefill window
        if state.PrefillEndNs > 0 {
            w := TimeWindow{StartNs: state.PrefillStartNs, EndNs: state.PrefillEndNs}
            if w.ContainsNs(tsNs) {
                return state  // exact prefill match
            }
        }

        // Check decode windows
        for i := range state.DecodeWindows {
            if state.DecodeWindows[i].ContainsNs(tsNs) {
                return state  // exact decode iteration match
            }
        }

        // No window match — fallback: most recent request for this PID
        if best == nil || state.ArriveTime.After(bestTime) {
            best = state
            bestTime = state.ArriveTime
        }
    }

    return best  // may be nil
}
```

**Performance note:** This iterates all active requests. With typical vLLM deployments (1–50 concurrent requests per PID), this is fast. For >1000 concurrent requests, add a secondary `pidIndex map[uint32][]*RequestState` maintained alongside the main `requests` map.

---

## Step 2: New `CrossLayerCorrelator` in `pkg/aimon/common/`

**New file:** `pkg/aimon/common/cross_layer_correlator.go`

```go
//go:build linux

package common

import (
    "log"

    "github.com/loxilb-io/loxilb-ebpf-agent/pkg/gpumon"
    "github.com/loxilb-io/loxilb-ebpf-agent/pkg/commonmon"
)

// CrossLayerCorrelator attributes CUDA and network events to vLLM RequestStates.
// It holds a reference to the EventCorrelator (read-only lookups) and updates
// RequestState.CUDA and RequestState.Network in place under EventCorrelator's lock.
type CrossLayerCorrelator struct {
    correlator *EventCorrelator

    // Statistics
    cudaAttributed uint64
    cudaMissed      uint64
    netAttributed  uint64
    netMissed       uint64
}

// NewCrossLayerCorrelator creates a correlator backed by the given EventCorrelator.
func NewCrossLayerCorrelator(ec *EventCorrelator) *CrossLayerCorrelator {
    return &CrossLayerCorrelator{correlator: ec}
}

// AttributeCUDAEvent attempts to attribute a CUDA event to an active vLLM request.
// Called from VLLMMarkerMonitor.processEvents() when a CUDA event is received.
//
// Returns the matched RequestState, or nil if no match.
func (cc *CrossLayerCorrelator) AttributeCUDAEvent(ev gpumon.CUDATraceEvent) *RequestState {
    state := cc.correlator.LookupActiveRequestForPID(ev.Header.PID, ev.Header.TimestampNs)
    if state == nil {
        cc.cudaMissed++
        return nil
    }

    // Determine current phase from the matched state
    phase := state.currentPhase

    // Update CUDA stats under write lock
    cc.correlator.mu.Lock()
    defer cc.correlator.mu.Unlock()

    switch gpumon.CUDATraceEventType(ev.Header.EventType) {
    case gpumon.CUDAEventMalloc, gpumon.CUDAEventMallocAsync:
        state.CUDA.TotalAllocBytes += ev.Memory.Size
        if state.CUDA.TotalAllocBytes-state.CUDA.TotalFreeBytes > state.CUDA.PeakAllocBytes {
            state.CUDA.PeakAllocBytes = state.CUDA.TotalAllocBytes - state.CUDA.TotalFreeBytes
        }

    case gpumon.CUDAEventFree, gpumon.CUDAEventFreeAsync:
        state.CUDA.TotalFreeBytes += ev.Memory.Size

    case gpumon.CUDAEventMemcpy, gpumon.CUDAEventMemcpyAsync:
        switch ev.Memcpy.Kind {
        case gpumon.CUDAMemcpyHostToDevice:
            state.CUDA.H2DBytes += ev.Memcpy.Count
        case gpumon.CUDAMemcpyDeviceToHost:
            state.CUDA.D2HBytes += ev.Memcpy.Count
        }

    case gpumon.CUDAEventKernelLaunch:
        state.CUDA.KernelLaunchCount++
        switch phase {
        case "prefill":
            state.CUDA.PrefillKernelCount++
        case "decode":
            state.CUDA.DecodeKernelCount++
        }

    case gpumon.CUDAEventKernelExit:
        // Phase 2 bpftime: KernelEntry→KernelExit duration
        state.CUDA.KernelDurationNs += ev.Sync.DurationNs
        switch phase {
        case "prefill":
            state.CUDA.PrefillKernelNs += ev.Sync.DurationNs
        case "decode":
            state.CUDA.DecodeKernelNs += ev.Sync.DurationNs
        }
    }

    cc.cudaAttributed++
    return state
}

// AttributeNetworkEvent attributes a TCP receive event to an active vLLM request.
// Binds the TCP connection 4-tuple and byte counts to the request's NetworkStats.
//
// For vLLM, the TCP receive event (tcp_recvmsg) for the incoming prompt arrives
// within ~500ms before request_arrive. The send event for the response arrives
// ~equal to request_complete.
func (cc *CrossLayerCorrelator) AttributeNetworkEvent(ev commonmon.NetTCPEvent) *RequestState {
    state := cc.correlator.LookupActiveRequestForPID(uint32(ev.Header.PID), ev.Header.TimestampNs)
    if state == nil {
        cc.netMissed++
        return nil
    }

    cc.correlator.mu.Lock()
    defer cc.correlator.mu.Unlock()

    switch commonmon.EventType(ev.Header.EventType) {
    case commonmon.EventTypeTCPRecvMsg:
        // Bind 4-tuple on first receive event for this request
        if state.Network.DstAddr == "" {
            state.Network.SrcAddr = ev.SrcAddr
            state.Network.DstAddr = ev.DstAddr
            state.Network.SrcPort = ev.SrcPort
            state.Network.DstPort = ev.DstPort
        }
        state.Network.RequestBytes += ev.Bytes
        state.Network.RTTUs = ev.LastRTTUs

    case commonmon.EventTypeTCPSendMsg:
        state.Network.ResponseBytes += ev.Bytes

    case commonmon.EventTypeTCPRetransmit:
        state.Network.Retransmits++
    }

    cc.netAttributed++
    return state
}

// GetStatistics returns attribution hit/miss counts.
func (cc *CrossLayerCorrelator) GetStatistics() (cudaHit, cudaMiss, netHit, netMiss uint64) {
    return cc.cudaAttributed, cc.cudaMissed, cc.netAttributed, cc.netMissed
}
```

**Important:** `CrossLayerCorrelator.AttributeCUDAEvent` calls `LookupActiveRequestForPID` (which takes `RLock`) and then takes a full write Lock for the stats update. These must not be nested — the implementation above releases `RLock` before acquiring write lock by design. Verify this is correct: `LookupActiveRequestForPID` takes `RLock`, returns the pointer, releases `RLock`. Then `AttributeCUDAEvent` takes the write lock. This is correct; the pointer remains valid because deletion only happens under the write lock.

---

## Step 3: Channel Bridge in `VLLMMarkerMonitor`

**File:** [pkg/aimon/vllm/vllm_marker_monitor.go](../../pkg/aimon/vllm/vllm_marker_monitor.go)

### 3a — Add new fields to `VLLMMarkerMonitor`

```go
type VLLMMarkerMonitor struct {
    // ... existing fields ...

    // Cross-layer correlation (NEW)
    crossCorrelator *common.CrossLayerCorrelator
    cudaEventCh     <-chan gpumon.CUDATraceEvent    // injected; nil = disabled
    netEventCh      <-chan commonmon.NetTCPEvent     // injected; nil = disabled
}
```

### 3b — Initialize `crossCorrelator` in `Initialize()`

```go
func (m *VLLMMarkerMonitor) Initialize(ctx context.Context) error {
    // ... existing init ...
    m.crossCorrelator = common.NewCrossLayerCorrelator(m.correlator)
    // ...
}
```

### 3c — Add setter methods for channel injection

These are called by the wiring layer (gpumon) after both monitors are started:

```go
// SetCUDAEventChannel injects a read-only CUDA event channel.
// Must be called before Start(). Passing nil disables CUDA attribution.
func (m *VLLMMarkerMonitor) SetCUDAEventChannel(ch <-chan gpumon.CUDATraceEvent) {
    m.mu.Lock()
    defer m.mu.Unlock()
    m.cudaEventCh = ch
}

// SetNetworkEventChannel injects a read-only TCP event channel.
// Must be called before Start(). Passing nil disables network attribution.
func (m *VLLMMarkerMonitor) SetNetworkEventChannel(ch <-chan commonmon.NetTCPEvent) {
    m.mu.Lock()
    defer m.mu.Unlock()
    m.netEventCh = ch
}
```

### 3d — Extend `processEvents()` to drain cross-layer channels

```go
func (m *VLLMMarkerMonitor) processEvents(ctx context.Context) {
    log.Printf("[vllm-marker-monitor] Event processor started")

    for {
        // Use a select that covers all three input sources.
        // CUDA and network channels are nil-safe: select on nil channel blocks forever,
        // so they are effectively excluded when not injected.
        select {
        case <-ctx.Done():
            return
        case <-m.stopCh:
            return

        case event, ok := <-m.eventCh:
            if !ok {
                return
            }
            m.ProcessEvent(ctx, event)

        case cudaEv, ok := <-m.cudaEventCh:
            if !ok {
                m.cudaEventCh = nil  // closed; stop selecting on it
                continue
            }
            if m.crossCorrelator != nil {
                m.crossCorrelator.AttributeCUDAEvent(cudaEv)
            }

        case netEv, ok := <-m.netEventCh:
            if !ok {
                m.netEventCh = nil
                continue
            }
            if m.crossCorrelator != nil {
                m.crossCorrelator.AttributeNetworkEvent(netEv)
            }
        }
    }
}
```

**Note on channel selection fairness:** Go's `select` chooses uniformly at random when multiple cases are ready. This means a burst of CUDA events could delay vLLM marker events. To prevent this, the vLLM `eventCh` case can be prioritized by adding an inner non-blocking drain before the outer select — but this is an optimization, not a correctness requirement.

---

## Step 4: Emit Cross-Layer Metrics at RequestComplete

The `RequestState.CUDA` and `RequestState.Network` fields are accumulated throughout the request's lifetime. When `requestComplete` fires, all accumulated data is available. This is the correct point to observe Prometheus histograms.

**File:** [pkg/aimon/vllm/vllm_marker_monitor.go](../../pkg/aimon/vllm/vllm_marker_monitor.go) — `ProcessEvent()` case `AIEventRequestComplete`:

```go
case common.EventType(AIEventRequestComplete):
    m.metrics.RequestsActive.WithLabelValues(m.instance, m.deviceID).Dec()
    // ... existing status handling ...

    // Emit cross-layer metrics from correlated RequestState
    if m.correlator != nil {
        state := m.correlator.GetRequest(event.RequestIDHigh, event.RequestIDLow, event.PID)
        if state != nil {
            m.emitCrossLayerMetrics(state)
        }
    }
```

**New `emitCrossLayerMetrics` method:**

```go
func (m *VLLMMarkerMonitor) emitCrossLayerMetrics(state *common.RequestState) {
    labels := []string{m.instance, m.deviceID}

    // CUDA: peak memory allocation
    if state.CUDA.PeakAllocBytes > 0 {
        m.metrics.CUDAMemoryPerRequest.WithLabelValues(labels...).
            Observe(float64(state.CUDA.PeakAllocBytes))
    }

    // CUDA: H2D / D2H transfer bytes
    if state.CUDA.H2DBytes > 0 {
        m.metrics.CUDAH2DPerRequest.WithLabelValues(labels...).
            Observe(float64(state.CUDA.H2DBytes))
    }
    if state.CUDA.D2HBytes > 0 {
        m.metrics.CUDAD2HPerRequest.WithLabelValues(labels...).
            Observe(float64(state.CUDA.D2HBytes))
    }

    // CUDA: kernel counts and durations per phase
    if state.CUDA.PrefillKernelNs > 0 {
        m.metrics.CUDAPrefillGPUDuration.WithLabelValues(labels...).
            Observe(float64(state.CUDA.PrefillKernelNs) / 1e9)
    }
    if state.CUDA.DecodeKernelNs > 0 {
        m.metrics.CUDADecodeGPUDuration.WithLabelValues(labels...).
            Observe(float64(state.CUDA.DecodeKernelNs) / 1e9)
    }

    // Network: E2E latency (roughly: request bytes arrival → response bytes sent)
    if state.Network.RequestBytes > 0 && state.Network.ResponseBytes > 0 {
        e2eNs := state.LastDecodeEndNs - state.PrefillStartNs
        if e2eNs > 0 {
            m.metrics.NetworkE2ELatency.WithLabelValues(labels...).
                Observe(float64(e2eNs) / 1e9)
        }
    }
    if state.Network.Retransmits > 0 {
        m.metrics.NetworkRetransmits.WithLabelValues(labels...).
            Add(float64(state.Network.Retransmits))
    }

    // Attribution miss rate
    _, cudaMiss, _, netMiss := m.crossCorrelator.GetStatistics()
    m.metrics.CUDAAttributionMissTotal.WithLabelValues(labels...).
        // Use a delta approach: this is approximate — use a counter not a gauge
        Add(0)  // see note below
    _ = cudaMiss
    _ = netMiss
}
```

**Note on attribution miss counter:** The miss counters in `CrossLayerCorrelator` are cumulative. To expose them as Prometheus counters, implement `prometheus.Collector` directly on `CrossLayerCorrelator` or reset and export deltas in the cleanup goroutine tick (see [Bug Fix Item 6](VLLM_BUG_FIXES_AND_STABILITY.md#6-cleanupstale-periodic-goroutine--olog-n-eviction)).

---

## Step 5: New Prometheus Metrics in `VLLMMetrics`

**File:** [pkg/aimon/common/metrics_registry.go](../../pkg/aimon/common/metrics_registry.go)

Add to `VLLMMetrics` struct and `NewVLLMMetrics()`:

```go
type VLLMMetrics struct {
    // ... existing fields ...

    // Cross-layer CUDA attribution metrics
    CUDAMemoryPerRequest   *prometheus.HistogramVec  // peak GPU bytes per request
    CUDAH2DPerRequest      *prometheus.HistogramVec  // host→device bytes per request
    CUDAD2HPerRequest      *prometheus.HistogramVec  // device→host bytes per request
    CUDAPrefillGPUDuration *prometheus.HistogramVec  // GPU kernel time during prefill
    CUDADecodeGPUDuration  *prometheus.HistogramVec  // GPU kernel time during decode
    CUDAAttributionMissTotal *prometheus.CounterVec  // CUDA events not attributed to any request

    // Cross-layer network attribution metrics
    NetworkE2ELatency   *prometheus.HistogramVec  // TCP receive → decode end latency
    NetworkRetransmits  *prometheus.CounterVec    // TCP retransmits attributed to requests
}
```

In `NewVLLMMetrics()`:

```go
CUDAMemoryPerRequest: prometheus.NewHistogramVec(
    prometheus.HistogramOpts{
        Namespace: "loxilb_agent",
        Name:      "vllm_cuda_peak_memory_bytes",
        Help:      "Peak CUDA device memory allocated per vLLM request",
        Buckets:   []float64{1<<20, 16<<20, 64<<20, 256<<20, 1<<30, 4<<30, 16<<30},
    },
    []string{"instance", "device_id"},
),

CUDAH2DPerRequest: prometheus.NewHistogramVec(
    prometheus.HistogramOpts{
        Namespace: "loxilb_agent",
        Name:      "vllm_cuda_h2d_bytes",
        Help:      "Host-to-device transfer bytes per vLLM request",
        Buckets:   prometheus.ExponentialBuckets(1024, 4, 12), // 1KB to 4GB
    },
    []string{"instance", "device_id"},
),

CUDAD2HPerRequest: prometheus.NewHistogramVec(
    prometheus.HistogramOpts{
        Namespace: "loxilb_agent",
        Name:      "vllm_cuda_d2h_bytes",
        Help:      "Device-to-host transfer bytes per vLLM request",
        Buckets:   prometheus.ExponentialBuckets(1024, 4, 12),
    },
    []string{"instance", "device_id"},
),

CUDAPrefillGPUDuration: prometheus.NewHistogramVec(
    prometheus.HistogramOpts{
        Namespace: "loxilb_agent",
        Name:      "vllm_prefill_gpu_seconds",
        Help:      "GPU kernel execution time attributed to the prefill phase",
        Buckets:   prometheus.ExponentialBuckets(0.001, 2, 14), // 1ms to ~16s
    },
    []string{"instance", "device_id"},
),

CUDADecodeGPUDuration: prometheus.NewHistogramVec(
    prometheus.HistogramOpts{
        Namespace: "loxilb_agent",
        Name:      "vllm_decode_gpu_seconds",
        Help:      "GPU kernel execution time attributed to all decode iterations",
        Buckets:   prometheus.ExponentialBuckets(0.0001, 2, 16), // 100µs to ~6.5s
    },
    []string{"instance", "device_id"},
),

CUDAAttributionMissTotal: prometheus.NewCounterVec(
    prometheus.CounterOpts{
        Namespace: "loxilb_agent",
        Name:      "vllm_cuda_attribution_miss_total",
        Help:      "CUDA events that could not be attributed to any active vLLM request (by PID + timestamp)",
    },
    []string{"instance", "device_id"},
),

NetworkE2ELatency: prometheus.NewHistogramVec(
    prometheus.HistogramOpts{
        Namespace: "loxilb_agent",
        Name:      "vllm_network_e2e_latency_seconds",
        Help:      "End-to-end latency measured from TCP receive to decode completion",
        Buckets:   prometheus.ExponentialBuckets(0.001, 2, 15), // 1ms to ~30s
    },
    []string{"instance", "device_id"},
),

NetworkRetransmits: prometheus.NewCounterVec(
    prometheus.CounterOpts{
        Namespace: "loxilb_agent",
        Name:      "vllm_network_retransmits_total",
        Help:      "TCP retransmits attributed to active vLLM requests",
    },
    []string{"instance", "device_id"},
),
```

Remember to add all new metrics to `AllCollectors()`.

---

## Step 6: Wire Up in `pkg/gpumon/monitor.go`

**File:** [pkg/gpumon/monitor.go](../../pkg/gpumon/monitor.go)

### 6a — Add output channel to `CUDAUprobeMonitor`

In [pkg/gpumon/cuda_uprobe.go](../../pkg/gpumon/cuda_uprobe.go) (or wherever the CUDA ring buffer is read), add an optional fanout channel:

```go
type CUDAUprobeMonitor struct {
    // ... existing fields ...
    eventFanout chan<- CUDATraceEvent  // nil = disabled
}

// SetEventFanout enables forwarding of CUDA events to an external consumer.
// Only KernelLaunch, Malloc, Free, Memcpy, KernelEntry, KernelExit events are forwarded
// to avoid flooding. Must be called before Start().
func (c *CUDAUprobeMonitor) SetEventFanout(ch chan<- CUDATraceEvent) {
    c.eventFanout = ch
}
```

In the CUDA event processing loop, after existing metric updates:

```go
// Forward selected events to cross-layer correlator (non-blocking)
if c.eventFanout != nil {
    switch CUDATraceEventType(ev.Header.EventType) {
    case CUDAEventMalloc, CUDAEventFree, CUDAEventMallocAsync, CUDAEventFreeAsync,
         CUDAEventMemcpy, CUDAEventMemcpyAsync,
         CUDAEventKernelLaunch, CUDAEventKernelEntry, CUDAEventKernelExit:
        select {
        case c.eventFanout <- ev:
        default:
            // Drop rather than block — cross-layer attribution is best-effort
        }
    }
}
```

### 6b — Similarly add output channel to `CommonMonitor`

In [pkg/commonmon/monitor.go](../../pkg/commonmon/monitor.go), the `NetworkCollector` processes TCP events. Add a fanout channel for `TCPRecvMsg`, `TCPSendMsg`, and `TCPRetransmit` events:

```go
type NetworkCollector struct {
    // ... existing fields ...
    eventFanout chan<- NetTCPEvent  // nil = disabled
}

func (nc *NetworkCollector) SetEventFanout(ch chan<- NetTCPEvent) {
    nc.eventFanout = ch
}
```

In `NetworkCollector.ProcessEvent()` after existing logic:

```go
if nc.eventFanout != nil {
    if tcpEv, ok := evt.(*NetTCPEvent); ok {
        select {
        case nc.eventFanout <- *tcpEv:
        default:
        }
    }
}
```

### 6c — Wire in `GPUMonitor.Start()`

In [pkg/gpumon/monitor.go](../../pkg/gpumon/monitor.go):

```go
func (g *GPUMonitor) Start(ctx context.Context) error {
    // ... existing start logic ...

    // Wire cross-layer channels after both monitors are started
    if g.vllmMarkerMon != nil && g.cudaMon != nil {
        cudaCh := make(chan gpumon.CUDATraceEvent, 1000)
        g.cudaMon.SetEventFanout(cudaCh)
        g.vllmMarkerMon.SetCUDAEventChannel(cudaCh)
        log.Printf("[gpu-monitor] Cross-layer CUDA→vLLM channel wired (buffer=1000)")
    }

    if g.vllmMarkerMon != nil && g.commonMon != nil {
        netCh := make(chan commonmon.NetTCPEvent, 500)
        g.commonMon.GetNetworkCollector().SetEventFanout(netCh)
        g.vllmMarkerMon.SetNetworkEventChannel(netCh)
        log.Printf("[gpu-monitor] Cross-layer Network→vLLM channel wired (buffer=500)")
    }

    return nil
}
```

---

## Step 7: Grafana Dashboard Additions

The existing `vllm-markers.json` and `vllm-inference.json` dashboards need a new **Cross-Layer Insights** row.

### New PromQL queries to add:

**Prefill GPU time (P95):**
```promql
histogram_quantile(0.95,
  rate(loxilb_agent_vllm_prefill_gpu_seconds_bucket{instance=~"$instance"}[5m])
) by (instance, device_id)
```

**GPU efficiency ratio (prefill GPU time / prefill wall time):**
```promql
histogram_quantile(0.50, rate(loxilb_agent_vllm_prefill_gpu_seconds_bucket[5m]) by (le))
/
histogram_quantile(0.50, rate(loxilb_agent_prefill_duration_seconds_bucket[5m]) by (le))
```
> Values < 0.7 indicate GPU is underutilized during prefill (CPU overhead, serialization).

**H2D transfer bytes per request:**
```promql
histogram_quantile(0.95,
  rate(loxilb_agent_vllm_cuda_h2d_bytes_bucket{instance=~"$instance"}[5m])
) by (instance)
```

**CUDA attribution miss rate:**
```promql
rate(loxilb_agent_vllm_cuda_attribution_miss_total{instance=~"$instance"}[5m])
```
> High miss rate indicates CUDA process is not the same PID as the vLLM Python process (e.g., separate CUDA worker process). See [Troubleshooting](#troubleshooting) below.

---

---

## Step 8: `UnifiedCorrelator` — Process-Level Observability State

**New file:** `pkg/aimon/common/unified_correlator.go`

The `CrossLayerCorrelator` (Step 2) attributes individual events to `RequestState`. The `UnifiedCorrelator` builds on that to maintain a **per-PID summary** across all completed requests, enabling higher-level analysis queries.

### Key Types

```go
// UnifiedCorrelator aggregates events from all probe layers into per-PID state.
type UnifiedCorrelator struct {
    mu            sync.RWMutex
    vllmEC        *EventCorrelator      // tracks in-flight requests
    crossLayer    *CrossLayerCorrelator // CUDA+net attribution
    processStates map[uint32]*ProcessObservabilityState // pid → state
    // Sliding window: keep last N completed timelines per PID
    maxTimelinesPerPID int // default 200
}

// ProcessObservabilityState is the complete observability record for one PID.
type ProcessObservabilityState struct {
    PID              uint32
    RecentTimelines  []*UnifiedTimeline // ring buffer of last N completed requests
    MemoryProfile    *MemoryUsageProfile
    NetworkProfile   *NetworkUsageProfile
    GPUProfile       *GPUUsageProfile
    Stats            ProcessStats
}

// UnifiedTimeline is a fully attributed record for one completed request.
type UnifiedTimeline struct {
    RequestKey        requestKey
    ArriveNs          uint64
    CompleteNs        uint64
    CUDA              *CUDAPhaseStats
    Network           *NetworkStats
    Breakdown         *LatencyBreakdown
    HasError          bool
}

// LatencyBreakdown is the phase-level attribution computed at request completion.
type LatencyBreakdown struct {
    NetworkIngressMs  float64
    PrefillMs         float64
    PrefillCUDAMs     float64 // GPU kernel active time during prefill
    DecodeMs          float64 // total across all decode iterations
    DecodeCUDAMs      float64
    SchedulerWaitMs   float64
    NetworkEgressMs   float64
    TotalE2EMs        float64
    BottleneckPhase   string  // "decode", "prefill", "scheduler", etc.
    Recommendation    string  // human-readable action
}

// MemoryUsageProfile tracks CUDA memory allocation patterns.
type MemoryUsageProfile struct {
    PeakAllocatedBytes   uint64
    CurrentAllocated     uint64
    UnfreedAllocations   map[uint64]AllocationRecord // addr → record for leak detection
}

// NetworkUsageProfile captures aggregate TCP behavior across requests.
type NetworkUsageProfile struct {
    AvgRTTMs         float64
    RetransmitRate   float64 // retransmits / total_segments
    TotalRxBytes     uint64
    TotalTxBytes     uint64
    ActiveConns      int
}

// GPUUsageProfile tracks GPU efficiency for one PID.
type GPUUsageProfile struct {
    KernelsLaunched     int64
    TotalGPUActiveNs    uint64
    TotalWallClockNs    uint64
    UtilizationPct      float64 // TotalGPUActiveNs / TotalWallClockNs * 100
    StreamsUsed         map[uint64]int64 // stream_id → kernel count
}

type ProcessStats struct {
    RequestsCompleted uint64
    RequestsEvicted   uint64
    AvgE2EMs          float64
}
```

### `CorrelateLayers` goroutine

Called once after all monitors are started. Ticks every 1s and drains requests that have been completed in `EventCorrelator` into `processStates`:

```go
func (uc *UnifiedCorrelator) CorrelateLayers(ctx context.Context) {
    ticker := time.NewTicker(1 * time.Second)
    defer ticker.Stop()
    for {
        select {
        case <-ctx.Done():
            return
        case <-ticker.C:
            uc.flushCompletedRequests()
        }
    }
}

func (uc *UnifiedCorrelator) flushCompletedRequests() {
    // EventCorrelator.DrainCompleted() — new method (see below) — returns all
    // RequestStates with CompletedAt set that haven't been flushed yet.
    completed := uc.vllmEC.DrainCompleted()
    uc.mu.Lock()
    defer uc.mu.Unlock()
    for _, state := range completed {
        pid := state.PID
        ps := uc.getOrCreateProcessState(pid)
        tl := buildTimeline(state)
        // Append to ring buffer (evict oldest if at capacity)
        if len(ps.RecentTimelines) >= uc.maxTimelinesPerPID {
            ps.RecentTimelines = ps.RecentTimelines[1:]
        }
        ps.RecentTimelines = append(ps.RecentTimelines, tl)
        ps.Stats.RequestsCompleted++
        updateRunningAvg(&ps.Stats.AvgE2EMs, tl.Breakdown.TotalE2EMs, ps.Stats.RequestsCompleted)
        // Update profiles
        updateMemoryProfile(ps.MemoryProfile, state.CUDA)
        updateNetworkProfile(ps.NetworkProfile, state.Network)
        updateGPUProfile(ps.GPUProfile, state.CUDA)
    }
}
```

**Required addition to `EventCorrelator`:** Add `DrainCompleted() []*RequestState` — under write lock, removes and returns all entries where `CompletedAt.IsZero() == false` and `flushed == false`, then marks them `flushed = true`. This avoids re-scanning the same completed requests every tick.

```go
// In RequestState:
CompletedAt time.Time
flushed     bool  // set after DrainCompleted() picks it up

// In EventCorrelator:
func (c *EventCorrelator) DrainCompleted() []*RequestState {
    c.mu.Lock()
    defer c.mu.Unlock()
    var out []*RequestState
    for _, state := range c.requests {
        if !state.CompletedAt.IsZero() && !state.flushed {
            state.flushed = true
            out = append(out, state)
        }
    }
    return out
}
```

### Read API

```go
// GetProcessState returns a deep copy of the current state for the given PID.
// Returns nil if the PID is not being tracked.
func (uc *UnifiedCorrelator) GetProcessState(pid uint32) *ProcessObservabilityState

// GetRequestTimeline returns the completed timeline for a specific request key.
// Returns nil if not found (e.g., request is still in-flight or was evicted).
func (uc *UnifiedCorrelator) GetRequestTimeline(pid uint32, high, low uint64) *UnifiedTimeline

// ListTrackedPIDs returns all currently tracked PIDs in sorted order.
func (uc *UnifiedCorrelator) ListTrackedPIDs() []uint32
```

**File change:** New file `pkg/aimon/common/unified_correlator.go`. Also add `DrainCompleted()` and `CompletedAt`/`flushed` fields to `pkg/aimon/common/event_correlator.go` — the `handleRequestComplete` handler should set `state.CompletedAt = time.Now()` instead of immediately deleting the entry.

---

## Step 9: `Analyzer` Package — High-Level Query API

**New directory:** `pkg/aimon/analyzer/`
**New file:** `pkg/aimon/analyzer/query_api.go`

The `Analyzer` wraps `UnifiedCorrelator` and provides four analysis functions whose output maps directly to the example tables in `VLLM_WORKLOAD_E2E_ANALYSIS.md` sections 3.1–3.4.

```go
package analyzer

import (
    "context"
    "errors"
    "fmt"
    "sort"
    "time"

    "github.com/loxilb-io/loxilb-ebpf-agent/pkg/aimon/common"
)

var ErrTimelineNotFound = errors.New("timeline not found")
var ErrProcessNotFound  = errors.New("process not found")

type Analyzer struct {
    correlator *common.UnifiedCorrelator
    config     *Config
}

type Config struct {
    MemoryLeakThresholdBytes     uint64        // default 100 MB
    MemoryLeakAgeThreshold       time.Duration // default 30s after request complete
    GPUUnderutilizedThresholdPct float64       // default 85% — below = under-utilized
    NetworkBottleneckThresholdPct float64      // default 20% — above = network bottleneck
    AnalysisWindowRequests       int           // last N requests per PID to analyze, default 100
}

func DefaultConfig() *Config {
    return &Config{
        MemoryLeakThresholdBytes:     100 * 1024 * 1024,
        MemoryLeakAgeThreshold:       30 * time.Second,
        GPUUnderutilizedThresholdPct: 85.0,
        NetworkBottleneckThresholdPct: 20.0,
        AnalysisWindowRequests:       100,
    }
}

func NewAnalyzer(uc *common.UnifiedCorrelator, cfg *Config) *Analyzer {
    if cfg == nil {
        cfg = DefaultConfig()
    }
    return &Analyzer{correlator: uc, config: cfg}
}
```

#### `AnalyzeRequestLatency`

```go
// AnalyzeRequestLatency returns the complete latency breakdown for one request.
// requestIDHigh and requestIDLow are the 128-bit vLLM request ID split into two uint64s.
func (a *Analyzer) AnalyzeRequestLatency(
    ctx context.Context,
    pid uint32,
    requestIDHigh, requestIDLow uint64,
) (*common.LatencyBreakdown, error) {
    tl := a.correlator.GetRequestTimeline(pid, requestIDHigh, requestIDLow)
    if tl == nil {
        return nil, fmt.Errorf("%w: pid=%d high=0x%x low=0x%x", ErrTimelineNotFound, pid, requestIDHigh, requestIDLow)
    }
    return tl.Breakdown, nil
}
```

#### `DetectMemoryLeaks`

```go
type MemoryLeakReport struct {
    PID           uint32
    TotalLeakedBytes uint64
    LeakCount     int
    Leaks         []MemoryLeak
    Action        string
}

type MemoryLeak struct {
    Address        uint64
    SizeBytes      uint64
    Age            time.Duration
    DeviceID       int
    SuspectedCause string // "incomplete request", "no matching request", etc.
}

// DetectMemoryLeaks inspects the memory profile for allocations older than
// Config.MemoryLeakAgeThreshold, treating them as likely leaks.
func (a *Analyzer) DetectMemoryLeaks(ctx context.Context, pid uint32) (*MemoryLeakReport, error) {
    ps := a.correlator.GetProcessState(pid)
    if ps == nil {
        return nil, fmt.Errorf("%w: pid=%d", ErrProcessNotFound, pid)
    }
    report := &MemoryLeakReport{PID: pid}
    now := time.Now()
    for addr, rec := range ps.MemoryProfile.UnfreedAllocations {
        age := now.Sub(rec.AllocTime)
        if age > a.config.MemoryLeakAgeThreshold && rec.SizeBytes > 0 {
            cause := "Unknown (no matching request)"
            if rec.RequestKey != (common.RequestKeyZero) {
                cause = fmt.Sprintf("Incomplete request (req_id: 0x%x%x)", rec.RequestKey.High, rec.RequestKey.Low)
            }
            report.Leaks = append(report.Leaks, MemoryLeak{
                Address:        addr,
                SizeBytes:      rec.SizeBytes,
                Age:            age,
                DeviceID:       rec.DeviceID,
                SuspectedCause: cause,
            })
            report.TotalLeakedBytes += rec.SizeBytes
        }
    }
    report.LeakCount = len(report.Leaks)
    // Sort by size descending for readability
    sort.Slice(report.Leaks, func(i, j int) bool {
        return report.Leaks[i].SizeBytes > report.Leaks[j].SizeBytes
    })
    if report.TotalLeakedBytes > a.config.MemoryLeakThresholdBytes {
        report.Action = fmt.Sprintf("ACTION REQUIRED: %.0f MB leaked — investigate incomplete requests",
            float64(report.TotalLeakedBytes)/1024/1024)
    }
    return report, nil
}
```

#### `AnalyzeNetworkImpact`

```go
type NetworkImpactReport struct {
    PID                   uint32
    AvgNetworkTimePct     float64  // (ingress+egress) / e2e * 100
    AvgRTTMs              float64
    RetransmitRate        float64
    ThroughputMbps        float64
    IsBottleneck          bool
    Conclusion            string
    Recommendation        string
}

func (a *Analyzer) AnalyzeNetworkImpact(ctx context.Context, pid uint32) (*NetworkImpactReport, error) {
    ps := a.correlator.GetProcessState(pid)
    if ps == nil {
        return nil, fmt.Errorf("%w: pid=%d", ErrProcessNotFound, pid)
    }
    // Average over last N timelines
    timelines := ps.RecentTimelines
    if len(timelines) > a.config.AnalysisWindowRequests {
        timelines = timelines[len(timelines)-a.config.AnalysisWindowRequests:]
    }
    var sumNetPct, sumE2E float64
    for _, tl := range timelines {
        netMs := tl.Breakdown.NetworkIngressMs + tl.Breakdown.NetworkEgressMs
        if tl.Breakdown.TotalE2EMs > 0 {
            sumNetPct += netMs / tl.Breakdown.TotalE2EMs * 100
        }
        sumE2E += tl.Breakdown.TotalE2EMs
    }
    n := float64(len(timelines))
    report := &NetworkImpactReport{
        PID:               pid,
        AvgNetworkTimePct: sumNetPct / n,
        AvgRTTMs:          ps.NetworkProfile.AvgRTTMs,
        RetransmitRate:    ps.NetworkProfile.RetransmitRate,
    }
    report.IsBottleneck = report.AvgNetworkTimePct > a.config.NetworkBottleneckThresholdPct
    if report.IsBottleneck {
        report.Conclusion = "BOTTLENECK DETECTED: Network exceeds threshold"
        report.Recommendation = "Check NIC bandwidth, TCP settings, and connection pooling"
    } else {
        report.Conclusion = "Network is NOT a bottleneck — inference is compute-bound"
    }
    return report, nil
}
```

#### `AnalyzeGPUUtilization`

```go
type GPUUtilizationReport struct {
    PID              uint32
    UtilizationPct   float64
    IsUnderutilized  bool
    IdlePeriods      []IdlePeriod // longest idle periods for diagnosis
    Recommendation   string
}

type IdlePeriod struct {
    DurationMs uint64
    Reason     string // "batch formation", "KV cache alloc", "scheduler", etc.
}

func (a *Analyzer) AnalyzeGPUUtilization(ctx context.Context, pid uint32) (*GPUUtilizationReport, error) {
    ps := a.correlator.GetProcessState(pid)
    if ps == nil {
        return nil, fmt.Errorf("%w: pid=%d", ErrProcessNotFound, pid)
    }
    report := &GPUUtilizationReport{
        PID:             pid,
        UtilizationPct:  ps.GPUProfile.UtilizationPct,
        IsUnderutilized: ps.GPUProfile.UtilizationPct < a.config.GPUUnderutilizedThresholdPct,
    }
    if report.IsUnderutilized {
        report.Recommendation = fmt.Sprintf(
            "GPU is under-utilized (%.1f%% vs target >%.0f%%) — "+
                "check batch formation wait time and KV cache allocation patterns",
            report.UtilizationPct, a.config.GPUUnderutilizedThresholdPct)
    }
    return report, nil
}
```

---

## Step 10: REST API Server

**New directory:** `pkg/apiserver/`
**New files:** `pkg/apiserver/server.go`, `pkg/apiserver/handlers.go`

### Endpoints

| Method | Path | Query params | Response |
|---|---|---|---|
| GET | `/api/v1/analyze/latency` | `pid`, `request_id_high`, `request_id_low` | `LatencyBreakdown` JSON |
| GET | `/api/v1/analyze/memory` | `pid` | `MemoryLeakReport` JSON |
| GET | `/api/v1/analyze/network` | `pid` | `NetworkImpactReport` JSON |
| GET | `/api/v1/analyze/gpu` | `pid` | `GPUUtilizationReport` JSON |
| GET | `/api/v1/processes` | — | `[]uint32` (tracked PIDs) |
| GET | `/api/v1/health` | — | `{"status":"ok","version":"..."}` |

### Implementation sketch

```go
package apiserver

import (
    "encoding/json"
    "fmt"
    "net/http"
    "strconv"

    "github.com/loxilb-io/loxilb-ebpf-agent/pkg/aimon/analyzer"
)

type Server struct {
    addr     string
    analyzer *analyzer.Analyzer
    mux      *http.ServeMux
    srv      *http.Server
}

func NewServer(addr string, a *analyzer.Analyzer) *Server {
    s := &Server{addr: addr, analyzer: a, mux: http.NewServeMux()}
    s.mux.HandleFunc("/api/v1/analyze/latency", s.handleLatency)
    s.mux.HandleFunc("/api/v1/analyze/memory",  s.handleMemory)
    s.mux.HandleFunc("/api/v1/analyze/network", s.handleNetwork)
    s.mux.HandleFunc("/api/v1/analyze/gpu",     s.handleGPU)
    s.mux.HandleFunc("/api/v1/processes",       s.handleProcesses)
    s.mux.HandleFunc("/api/v1/health",          s.handleHealth)
    s.srv = &http.Server{Addr: addr, Handler: s.mux}
    return s
}

func (s *Server) Start() error { return s.srv.ListenAndServe() }
func (s *Server) Shutdown(ctx context.Context) error { return s.srv.Shutdown(ctx) }

func (s *Server) handleLatency(w http.ResponseWriter, r *http.Request) {
    if r.Method != http.MethodGet { http.Error(w, "method not allowed", 405); return }
    pid, err := parsePID(r)
    if err != nil { http.Error(w, err.Error(), 400); return }
    high, _ := strconv.ParseUint(r.URL.Query().Get("request_id_high"), 0, 64)
    low,  _ := strconv.ParseUint(r.URL.Query().Get("request_id_low"),  0, 64)
    result, err := s.analyzer.AnalyzeRequestLatency(r.Context(), pid, high, low)
    writeResult(w, result, err)
}

func (s *Server) handleMemory(w http.ResponseWriter, r *http.Request) {
    if r.Method != http.MethodGet { http.Error(w, "method not allowed", 405); return }
    pid, err := parsePID(r)
    if err != nil { http.Error(w, err.Error(), 400); return }
    result, err := s.analyzer.DetectMemoryLeaks(r.Context(), pid)
    writeResult(w, result, err)
}

func (s *Server) handleNetwork(w http.ResponseWriter, r *http.Request) {
    if r.Method != http.MethodGet { http.Error(w, "method not allowed", 405); return }
    pid, err := parsePID(r)
    if err != nil { http.Error(w, err.Error(), 400); return }
    result, err := s.analyzer.AnalyzeNetworkImpact(r.Context(), pid)
    writeResult(w, result, err)
}

func (s *Server) handleGPU(w http.ResponseWriter, r *http.Request) {
    if r.Method != http.MethodGet { http.Error(w, "method not allowed", 405); return }
    pid, err := parsePID(r)
    if err != nil { http.Error(w, err.Error(), 400); return }
    result, err := s.analyzer.AnalyzeGPUUtilization(r.Context(), pid)
    writeResult(w, result, err)
}

func (s *Server) handleProcesses(w http.ResponseWriter, r *http.Request) {
    w.Header().Set("Content-Type", "application/json")
    json.NewEncoder(w).Encode(s.analyzer.Correlator().ListTrackedPIDs())
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
    w.Header().Set("Content-Type", "application/json")
    json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

// parsePID extracts and validates the ?pid= query parameter.
func parsePID(r *http.Request) (uint32, error) {
    v := r.URL.Query().Get("pid")
    if v == "" {
        return 0, fmt.Errorf("missing required query parameter: pid")
    }
    n, err := strconv.ParseUint(v, 10, 32)
    if err != nil {
        return 0, fmt.Errorf("invalid pid %q: %w", v, err)
    }
    return uint32(n), nil
}

// writeResult encodes result as JSON; maps ErrTimelineNotFound/ErrProcessNotFound to 404.
func writeResult(w http.ResponseWriter, result interface{}, err error) {
    if err != nil {
        if errors.Is(err, analyzer.ErrTimelineNotFound) || errors.Is(err, analyzer.ErrProcessNotFound) {
            http.Error(w, err.Error(), 404)
        } else {
            http.Error(w, err.Error(), 500)
        }
        return
    }
    w.Header().Set("Content-Type", "application/json")
    json.NewEncoder(w).Encode(result)
}
```

---

## Step 11: Wire Into `main.go`

**File:** [main.go](../../main.go)

After the existing monitor initialization code, add:

```go
import (
    // ... existing imports ...
    "github.com/loxilb-io/loxilb-ebpf-agent/pkg/aimon/analyzer"
    "github.com/loxilb-io/loxilb-ebpf-agent/pkg/apiserver"
)

func main() {
    // ... existing monitor setup (gpuMon, etc.) ...

    // Step 11a — Build UnifiedCorrelator if vLLM monitoring is enabled
    var uc *common.UnifiedCorrelator
    if opts.EnableVLLMMonitoring {
        uc = common.NewUnifiedCorrelator(
            vllmMarkerMonitor.GetEventCorrelator(),
            vllmMarkerMonitor.GetCrossLayerCorrelator(),
            common.UnifiedCorrelatorConfig{MaxTimelinesPerPID: 200},
        )
        go uc.CorrelateLayers(ctx)
    }

    // Step 11b — Build Analyzer
    var apiSrv *apiserver.Server
    if uc != nil && opts.APIEnabled {
        a := analyzer.NewAnalyzer(uc, analyzer.DefaultConfig())
        apiSrv = apiserver.NewServer(opts.APIAddr, a)
        go func() {
            log.Printf("API server listening on %s", opts.APIAddr)
            if err := apiSrv.Start(); err != nil && !errors.Is(err, http.ErrServerClosed) {
                log.Printf("API server error: %v", err)
            }
        }()
    }

    // ... existing signal/wait logic ...

    // Step 11c — Shutdown
    if apiSrv != nil {
        shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
        defer cancel()
        apiSrv.Shutdown(shutdownCtx)
    }
}
```

**Add to `options/options.go`:**

```go
type Options struct {
    // ... existing fields ...
    APIEnabled bool   // --api-enabled  (default: true)
    APIAddr    string // --api-addr      (default: ":8080")
}

// In ParseFlags():
flag.BoolVar(&o.APIEnabled, "api-enabled", true, "Enable REST analysis API server")
flag.StringVar(&o.APIAddr, "api-addr", ":8080", "Listen address for REST analysis API")
```

---

## Step 12: AI Workload Performance Alert Rules

**New file:** `monitoring/prometheus/alerts/ai_workload_alerts.yml`

These rules fire on cross-layer E2E performance degradation — distinct from the existing `vllm-alerts.yml` (which covers vLLM phase-level latency) and `gpu-alerts.yml` (device-level hardware).

```yaml
groups:
  - name: ai_workload_performance
    rules:
      - alert: HighE2ELatency
        expr: |
          histogram_quantile(0.95,
            rate(loxilb_agent_vllm_e2e_latency_ms_bucket[5m])
          ) > 1000
        for: 2m
        labels:
          severity: warning
        annotations:
          summary: "vLLM E2E p95 latency > 1000ms"
          description: "Instance {{ $labels.instance }} p95 E2E latency is {{ $value }}ms (threshold 1000ms)"

      - alert: GPUUnderutilized
        expr: |
          loxilb_agent_gpu_utilization_pct{job="loxilb-ebpf-agent"} < 50
        for: 5m
        labels:
          severity: warning
        annotations:
          summary: "GPU utilization below 50%"
          description: "Instance {{ $labels.instance }} GPU {{ $labels.device_id }} utilization: {{ $value }}%"

      - alert: CUDAMemoryLeakSuspected
        expr: |
          loxilb_agent_cuda_memory_allocated_bytes{job="loxilb-ebpf-agent"} > 5e8
        for: 10m
        labels:
          severity: warning
        annotations:
          summary: "CUDA memory allocation > 500MB sustained for 10 min"
          description: "Check /api/v1/analyze/memory?pid=<pid> for leak details"

      - alert: HighSchedulerOverhead
        expr: |
          histogram_quantile(0.95,
            rate(loxilb_agent_vllm_scheduler_wait_ms_bucket[5m])
          )
          /
          histogram_quantile(0.95,
            rate(loxilb_agent_vllm_e2e_latency_ms_bucket[5m])
          ) > 0.30
        for: 5m
        labels:
          severity: warning
        annotations:
          summary: "Scheduler wait time > 30% of E2E latency"
          description: "Instance {{ $labels.instance }} — consider CPU affinity tuning or reducing Python GIL contention"

      - alert: CrossLayerAttributionMissHigh
        expr: |
          rate(loxilb_agent_vllm_cuda_attribution_miss_total[5m]) > 0
        for: 5m
        labels:
          severity: info
        annotations:
          summary: "CUDA events are not being attributed to vLLM requests"
          description: "Likely cause: CUDA ops run in a subprocess (different PID). See VLLM_CROSS_LAYER_CORRELATION.md Troubleshooting section."
```

---

## Troubleshooting

### High `cuda_attribution_miss_total`

vLLM can run CUDA operations in a separate worker subprocess. In that case, `cudaMalloc` events come from `PID=5678` but `request_arrive` was recorded against `PID=1234`.

**Detection:**
```bash
# Find all PIDs in a vLLM group:
pgrep -a python | grep vllm
ls /proc/<main-pid>/task/   # threads share PID, fine
cat /proc/<main-pid>/status | grep PPid  # check parent
```

**Fix options:**
1. **Subprocess link**: If CUDA worker is a subprocess, the PPID chain from `cudaMalloc`'s PID leads back to the vLLM main PID. Add a `ppid` lookup in `LookupActiveRequestForPID` — if `pid` has no active request, look up active requests for PPID.
2. **Shared memory IPC**: If bpftime Phase 2 is active, use the bpftime shared memory `GPUEventType` events which carry the parent CUDA context (see [bpftime reader](../../pkg/gpumon/bpftime_reader.go)) — these may carry a correlation ID that can be linked back.

### Zero cross-layer metrics

Check `m.cudaEventCh != nil` by adding a log line in `processEvents` at startup confirming channel injection. Common causes:
- `SetCUDAEventChannel` called after `Start()` (race condition — must be called before `Start()`)
- `CUDAUprobeMonitor` not enabled (verify `--enable-cuda-tracing` flag or equivalent)
- vLLM process uses a CUDA device that the uprobe monitor is not attached to

---

## File Change Checklist

| File | Change |
|---|---|
**Steps 1–7: Event-level cross-layer wiring**

| File | Change |
|---|---|
| `pkg/aimon/common/event_correlator.go` | Add `TimeWindow`, `CUDAPhaseStats`, `NetworkStats`; extend `RequestState` with `CompletedAt`, `flushed`, `heapItem`; add `LookupActiveRequestForPID`, `DrainCompleted`; update phase handlers |
| `pkg/aimon/common/cross_layer_correlator.go` | **New file** — `CrossLayerCorrelator` |
| `pkg/aimon/common/metrics_registry.go` | Add 8 new metric fields to `VLLMMetrics` |
| `pkg/aimon/vllm/vllm_marker_monitor.go` | Add `crossCorrelator`, `cudaEventCh`, `netEventCh`; extend `processEvents`; add `emitCrossLayerMetrics`; add setter methods |
| `pkg/gpumon/cuda_uprobe.go` | Add `eventFanout` channel + `SetEventFanout()` |
| `pkg/commonmon/monitor.go` | Add `eventFanout` to `NetworkCollector` + setter |
| `pkg/gpumon/monitor.go` | Wire channels in `Start()` |
| `monitoring/grafana/dashboards/vllm-inference.json` | Add "Cross-Layer Insights" row |

**Steps 8–12: Unified observability layer (Phase 4A/4C from VLLM_WORKLOAD_E2E_ANALYSIS.md)**

| File | Change |
|---|---|
| `pkg/aimon/common/unified_correlator.go` | **New file** — `UnifiedCorrelator`, `ProcessObservabilityState`, `UnifiedTimeline`, `LatencyBreakdown`, `MemoryUsageProfile`, `NetworkUsageProfile`, `GPUUsageProfile` |
| `pkg/aimon/analyzer/query_api.go` | **New file** — `Analyzer` with `AnalyzeRequestLatency`, `DetectMemoryLeaks`, `AnalyzeNetworkImpact`, `AnalyzeGPUUtilization`; report types |
| `pkg/apiserver/server.go` | **New file** — `Server`, `NewServer`, `Start`, `Shutdown` |
| `pkg/apiserver/handlers.go` | **New file** — 6 HTTP handlers; `parsePID`, `writeResult` helpers |
| `options/options.go` | Add `APIEnabled bool`, `APIAddr string` fields + flags |
| `main.go` | Construct `UnifiedCorrelator`, `Analyzer`, `apiserver.Server`; start `CorrelateLayers` goroutine; shutdown API in cleanup |
| `monitoring/prometheus/alerts/ai_workload_alerts.yml` | **New file** — 5 alert rules: `HighE2ELatency`, `GPUUnderutilized`, `CUDAMemoryLeakSuspected`, `HighSchedulerOverhead`, `CrossLayerAttributionMissHigh` |
