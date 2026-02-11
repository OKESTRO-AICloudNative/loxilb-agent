# End-to-End AI Workload Analysis & Correlation Architecture

## Document Information

| Field | Value |
|-------|-------|
| Version | 1.0.0 |
| Status | Design & Analysis |
| Author | LoxiLB Team |
| Date | 2026-02-09 |
| Audience | Platform Engineers, SRE, AI/ML Ops |

---

## Executive Summary

This document describes how the loxilb-ebpf-agent integrates **three probe domains** (CUDA, vLLM, Common) to provide **comprehensive end-to-end visibility** into AI workload performance. The correlation engine uses **PID-based event correlation** to link system-level events with framework-level operations and GPU execution, enabling root cause analysis of performance bottlenecks.

### Key Correlation Mechanisms

1. **PID-based Event Linking**: All probe events include PID/TID for process correlation
2. **Request ID Tracking**: 128-bit request IDs (high/low) for distributed tracing
3. **Timestamp Synchronization**: Nanosecond timestamps from `bpf_ktime_get_ns()`
4. **Multi-Layer State Machines**: Track request state across 3 observation layers

### Probe Coverage Matrix

| Layer | Probe Type | Events/sec | Overhead | Correlation Key |
|-------|-----------|------------|----------|-----------------|
| **Tier 1: Common** | Kprobes (network, scheduler) | ~7K | 0.3% CPU | PID + Connection 4-tuple |
| **Tier 2: vLLM** | Uprobes (framework markers) | ~200 | <0.1% CPU | PID + Request ID (128-bit) |
| **Tier 3: CUDA** | Uprobes (CUDA Runtime API) | ~500 | 0.5% CPU | PID + CUDA context |

---

## 1. Unified Observability Architecture

### 1.1 Three-Layer Monitoring Stack

```
┌─────────────────────────────────────────────────────────────────────────────┐
│ LAYER 1: SYSTEM-LEVEL MONITORING (Common Probe - Tier 1)                    │
│ ──────────────────────────────────────────────────────────────────────────  │
│                                                                             │
│  Kprobes/Kretprobes on Kernel Functions                                     │
│  ┌─────────────┐  ┌─────────────┐  ┌─────────────┐  ┌─────────────┐         │
│  │  Network    │  │  Scheduler  │  │   Memory    │  │   Thermal   │         │
│  ├─────────────┤  ├─────────────┤  ├─────────────┤  ├─────────────┤         │
│  │tcp_sendmsg  │  │sched_switch │  │mm_page_alloc│  │cpufreq_set  │         │
│  │tcp_recvmsg  │  │sched_wakeup │  │oom_kill     │  │thermal_trip │         │
│  │tcp_close    │  │...          │  │...          │  │...          │         │
│  └──────┬──────┘  └──────┬──────┘  └──────┬──────┘  └──────┬──────┘         │
│         │                │                │                │                │
│         └────────────────┴────────────────┴────────────────┘                │
│                                   ↓                                         │
│                   BPF Ring Buffer: common_probe_events                      │
│                   Correlation Key: {PID, TID, Timestamp}                    │
└─────────────────────────────────────────────────────────────────────────────┘
                                    ↓
┌─────────────────────────────────────────────────────────────────────────────┐
│ LAYER 2: FRAMEWORK-LEVEL MONITORING (vLLM/TF/PyTorch Probes)                │
│ ──────────────────────────────────────────────────────────────────────────  │
│                                                                             │
│  Uprobes on Framework Marker Libraries (libvllm_markers.so)                 │
│  ┌─────────────┐  ┌─────────────┐  ┌─────────────┐  ┌─────────────┐         │
│  │  Request    │  │   Batch     │  │  Inference  │  │   Cache     │         │
│  │  Lifecycle  │  │  Processing │  │  Execution  │  │  Operations │         │
│  ├─────────────┤  ├─────────────┤  ├─────────────┤  ├─────────────┤         │
│  │request_     │  │batch_form   │  │prefill_start│  │cache_alloc  │         │
│  │arrive       │  │batch_process│  │decode_start │  │cache_evict  │         │
│  │request_     │  │schedule_end │  │inference_end│  │...          │         │
│  │complete     │  │...          │  │...          │  │             │         │
│  └──────┬──────┘  └──────┬──────┘  └──────┬──────┘  └──────┬──────┘         │
│         │                │                │                │                │
│         └────────────────┴────────────────┴────────────────┘                │
│                                   ↓                                         │
│                   BPF Ring Buffer: vllm_marker_events                       │
│                   Correlation Key: {PID, Request ID (128-bit), Timestamp}   │
└─────────────────────────────────────────────────────────────────────────────┘
                                    ↓
┌─────────────────────────────────────────────────────────────────────────────┐
│ LAYER 3: ACCELERATOR-LEVEL MONITORING (CUDA Probe)                          │
│ ──────────────────────────────────────────────────────────────────────────  │
│                                                                             │
│  Uprobes on CUDA Runtime API (libcudart.so.12)                              │
│  ┌─────────────┐  ┌─────────────┐  ┌─────────────┐  ┌─────────────┐         │
│  │  Memory     │  │  Transfer   │  │  Kernel     │  │  Sync       │         │
│  │  Management │  │  Operations │  │  Launch     │  │  Operations │         │
│  ├─────────────┤  ├─────────────┤  ├─────────────┤  ├─────────────┤         │
│  │cudaMalloc   │  │cudaMemcpy   │  │cudaLaunch   │  │cudaDevice   │         │
│  │cudaFree     │  │cudaMemcpy   │  │Kernel       │  │Synchronize  │         │
│  │cudaMalloc   │  │Async        │  │             │  │cudaStream   │         │
│  │Async        │  │...          │  │             │  │Synchronize  │         │
│  └──────┬──────┘  └──────┬──────┘  └──────┬──────┘  └──────┬──────┘         │
│         │                │                │                │                │
│         └────────────────┴────────────────┴────────────────┘                │
│                                   ↓                                         │
│                   BPF Ring Buffer: cuda_trace_events                        │
│                   Correlation Key: {PID, CUDA Stream, Device ID, Timestamp} │
└─────────────────────────────────────────────────────────────────────────────┘
                                    ↓
┌─────────────────────────────────────────────────────────────────────────────┐
│                      USERSPACE CORRELATION ENGINE                           │
│                      (loxilb-ebpf-agent - Go)                               │
│                                                                             │
│  ┌──────────────────────────────────────────────────────────────────────┐   │
│  │                    Multi-Layer Event Correlator                      │   │
│  ├──────────────────────────────────────────────────────────────────────┤   │
│  │                                                                      │   │
│  │  1. PID-based Request Tracking                                       │   │
│  │     Map: requests[PID][RequestID] → RequestState                     │   │
│  │                                                                      │   │
│  │  2. CUDA Context Linking                                             │   │
│  │     Map: cuda_ops[PID][Timestamp±100ms] → {alloc, memcpy, launch}    │   │
│  │                                                                      │   │
│  │  3. Network Connection Binding                                       │   │
│  │     Map: connections[PID][ConnKey] → {established_ts, bytes, rtt}    │   │
│  │                                                                      │   │
│  │  4. Scheduler Event Attribution                                      │   │
│  │     Map: threads[TID] → {ctx_switches, wait_time, cpu_time}          │   │
│  │                                                                      │   │
│  └──────────────────────────────────────────────────────────────────────┘   │
│                                   ↓                                         │
│  ┌──────────────────────────────────────────────────────────────────────┐   │
│  │                    Unified Request Timeline                          │   │
│  ├──────────────────────────────────────────────────────────────────────┤   │
│  │                                                                      │   │
│  │  Request ID: 0x1234abcd...                                           │   │
│  │  PID: 12345 (vllm-server)                                            │   │
│  │                                                                      │   │
│  │  ┌─────────────────────────────────────────────────────────────┐     │   │
│  │  │ Timeline (ms)                                               │     │   │
│  │  ├─────────────────────────────────────────────────────────────┤     │   │
│  │  │ 0ms   Network: Request arrives (tcp_recvmsg, 512 bytes)     │     │   │
│  │  │ 1ms   vLLM: request_arrive (50 tokens)                      │     │   │
│  │  │ 2ms   vLLM: batch_form (batch_size=8)                       │     │   │
│  │  │ 3ms   CUDA: cudaMalloc(8MB, device=0)                       │     │   │
│  │  │ 5ms   CUDA: cudaMemcpyAsync(H2D, 512KB, stream=7)           │     │   │
│  │  │ 8ms   vLLM: prefill_start (50 tokens)                       │     │   │
│  │  │ 10ms  CUDA: cudaLaunchKernel(attn_kernel, blocks=32)        │     │   │
│  │  │ 45ms  vLLM: prefill_end (45ms GPU time)                     │     │   │
│  │  │ 46ms  vLLM: decode_start (iteration 1)                      │     │   │
│  │  │ 50ms  CUDA: cudaLaunchKernel(decode_kernel, blocks=8)       │     │   │
│  │  │ 65ms  vLLM: decode_end (19ms GPU time)                      │     │   │
│  │  │ ...   (repeat decode 20 times)                              │     │   │
│  │  │ 450ms vLLM: request_complete (21 tokens generated)          │     │   │
│  │  │ 451ms CUDA: cudaFree(8MB)                                   │     │   │
│  │  │ 452ms Network: Response sent (tcp_sendmsg, 1024 bytes)      │     │   │
│  │  │ 453ms Scheduler: 12 context switches, 8ms wait time         │     │   │
│  │  └─────────────────────────────────────────────────────────────┘     │   │
│  │                                                                      │   │
│  │  Computed Metrics:                                                   │   │
│  │  • E2E Latency: 453ms (network to network)                           │   │
│  │  • Prefill Latency: 37ms (vLLM start to end)                         │   │
│  │  • Decode Latency: 19ms per token (average of 21 iterations)         │   │
│  │  • GPU Utilization: 82% (GPU active time / E2E time)                 │   │
│  │  • Network Overhead: 3ms (1ms receive + 2ms send)                    │   │
│  │  • Scheduler Overhead: 8ms wait time                                 │   │
│  │  • Memory Footprint: 8MB allocated, 0 leaks                          │   │
│  │  • CUDA API Overhead: 2ms (malloc + memcpy + free)                   │   │
│  └──────────────────────────────────────────────────────────────────────┘   │
│                                   ↓                                         │
│  ┌──────────────────────────────────────────────────────────────────────┐   │
│  │              Prometheus Metrics (Aggregated by PID)                  │   │
│  ├──────────────────────────────────────────────────────────────────────┤   │
│  │                                                                      │   │
│  │  loxilb_agent_request_e2e_latency_ms{pid="12345",phase="complete"}   │   │
│  │  loxilb_agent_gpu_utilization{pid="12345",device="0"}                │   │
│  │  loxilb_agent_network_throughput_bytes{pid="12345",direction="rx"}   │   │
│  │  loxilb_agent_cuda_memory_allocated_bytes{pid="12345",device="0"}    │   │
│  │  loxilb_agent_scheduler_context_switches{pid="12345"}                │   │
│  │  loxilb_agent_vllm_tokens_per_second{pid="12345",model="llama2-7b"}  │   │
│  └──────────────────────────────────────────────────────────────────────┘   │
└─────────────────────────────────────────────────────────────────────────────┘
```

---

## 2. Correlation Mechanisms

### 2.1 PID-Based Event Correlation

**Primary Correlation Key**: Process ID (PID) + Thread ID (TID)

All eBPF events capture `bpf_get_current_pid_tgid()`:
```c
__u64 pid_tgid = bpf_get_current_pid_tgid();
event.pid = pid_tgid >> 32;  // Upper 32 bits
event.tid = pid_tgid;         // Lower 32 bits (also full u64 contains TID)
```

**Correlation Flow**:

```go
// pkg/aimon/common/event_correlator.go

type RequestState struct {
    RequestIDHigh uint64  // Framework request ID (from vLLM/TF)
    RequestIDLow  uint64
    PID           uint32  // Process ID for correlation
    
    // Multi-layer timestamps
    SystemEvents  []SystemEvent  // From Common Probe
    FrameworkEvents []FrameworkEvent  // From vLLM Probe
    CUDAEvents    []CUDAEvent  // From CUDA Probe
}

// Link events by PID + temporal proximity
func (c *Correlator) LinkEvents(pid uint32, timeWindowMs int64) *RequestState {
    // 1. Find vLLM request events by PID
    reqEvents := c.getFrameworkEvents(pid)
    
    // 2. Find CUDA ops within ±timeWindowMs of request timestamps
    for _, reqEvent := range reqEvents {
        cudaOps := c.findCUDAOpsNearTimestamp(
            pid, 
            reqEvent.TimestampNs, 
            timeWindowMs * 1e6,  // Convert to ns
        )
        
        // 3. Find network events for same PID
        netEvents := c.getNetworkEvents(pid, reqEvent.TimestampNs)
        
        // 4. Aggregate into unified view
        state := &RequestState{
            PID: pid,
            FrameworkEvents: []FrameworkEvent{reqEvent},
            CUDAEvents: cudaOps,
            SystemEvents: netEvents,
        }
    }
}
```

### 2.2 Request ID Tracking (128-bit)

**Why 128 bits?** Support for distributed tracing standards (OpenTelemetry TraceID format)

**vLLM Event Structure**:
```c
// gpu-ebpf/programs/vllm_marker_uprobe.bpf.c

struct vllm_marker_event {
    u64 timestamp_ns;
    u32 pid;
    u32 tid;
    
    // 128-bit request ID
    u64 request_id_high;  // Upper 64 bits
    u64 request_id_low;   // Lower 64 bits
    
    u8 event_type;  // arrive, prefill_start, decode_end, etc.
    u32 tokens;
    u8 device_id;
};
```

**Go Correlation**:
```go
type requestKey struct {
    high uint64
    low  uint64
    pid  uint32
}

func (c *EventCorrelator) ProcessEvent(event *AIFrameworkEvent) *RequestState {
    key := requestKey{
        high: event.RequestIDHigh,
        low:  event.RequestIDLow,
        pid:  event.PID,
    }
    
    // Create or update request state
    state := c.requests[key]
    if state == nil {
        state = &RequestState{
            RequestIDHigh: event.RequestIDHigh,
            RequestIDLow:  event.RequestIDLow,
            PID: event.PID,
            ArriveTime: time.Now(),
        }
        c.requests[key] = state
    }
    
    // Update state based on event type
    switch event.EventType {
    case EventRequestArrive:
        state.PromptTokens = event.Tokens
    case EventPrefillStart:
        state.PrefillStartNs = event.TimestampNs
    case EventPrefillEnd:
        state.PrefillEndNs = event.TimestampNs
        // Calculate prefill latency
        latencyMs := float64(state.PrefillEndNs - state.PrefillStartNs) / 1e6
        metrics.RecordPrefillLatency(latencyMs)
    }
    
    return state
}
```

### 2.3 Timestamp Synchronization

**Challenge**: Events from 3 probes must be time-aligned for correlation.

**Solution**: All probes use `bpf_ktime_get_ns()` (monotonic clock)

```c
// Common timestamp function across all probes
static __always_inline u64 get_timestamp_ns() {
    return bpf_ktime_get_ns();  // Monotonic, never goes backwards
}

// Example: Network probe
SEC("kprobe/tcp_sendmsg")
int trace_tcp_send(struct pt_regs *ctx) {
    struct net_tcp_event evt = {0};
    evt.timestamp_ns = get_timestamp_ns();  // Same clock as vLLM/CUDA
    evt.pid = bpf_get_current_pid_tgid() >> 32;
    // ...
}
```

**Userspace Correlation Window**:
```go
const (
    // Correlation time window: events within ±100ms considered related
    CorrelationWindowNs = 100 * time.Millisecond.Nanoseconds()
)

func (c *Correlator) findCUDAOpsNearTimestamp(
    pid uint32, 
    targetTs uint64, 
    windowNs int64,
) []CUDAEvent {
    var matched []CUDAEvent
    
    for _, cudaEvent := range c.cudaEventsByPID[pid] {
        // Check if CUDA event falls within time window
        delta := int64(cudaEvent.TimestampNs) - int64(targetTs)
        if delta >= -windowNs && delta <= windowNs {
            matched = append(matched, cudaEvent)
        }
    }
    
    return matched
}
```

### 2.4 CUDA Stream Correlation

**Problem**: Multiple CUDA operations happen concurrently on different streams.

**Solution**: Track CUDA stream ID to separate parallel operations.

```c
// CUDA probe captures stream information
struct cuda_trace_event {
    u64 timestamp_ns;
    u32 pid;
    u8 event_type;  // cudaMalloc, cudaMemcpy, cudaLaunchKernel
    
    // Stream context
    u64 cuda_stream;  // cudaStream_t pointer
    u8 device_id;
    
    union {
        struct {
            u64 ptr;
            u64 size;
        } malloc_info;
        
        struct {
            u64 dst;
            u64 src;
            u64 count;
            u8 kind;  // H2D, D2H, D2D
        } memcpy_info;
        
        struct {
            u64 kernel_func;  // Function pointer
            u32 grid_dim_x;
            u32 block_dim_x;
        } launch_info;
    } data;
};
```

**Go Stream Aggregation**:
```go
type StreamState struct {
    StreamID   uint64
    DeviceID   uint8
    Operations []CUDAOperation
}

func (c *Correlator) AggregateByStream(pid uint32) map[uint64]*StreamState {
    streams := make(map[uint64]*StreamState)
    
    for _, cudaEvent := range c.cudaEventsByPID[pid] {
        streamID := cudaEvent.CudaStream
        
        if streams[streamID] == nil {
            streams[streamID] = &StreamState{
                StreamID: streamID,
                DeviceID: cudaEvent.DeviceID,
            }
        }
        
        streams[streamID].Operations = append(
            streams[streamID].Operations,
            CUDAOperation{
                Type:        cudaEvent.EventType,
                TimestampNs: cudaEvent.TimestampNs,
                Details:     cudaEvent.Data,
            },
        )
    }
    
    return streams
}
```

---

## 3. End-to-End Analysis Use Cases

### 3.1 Request Latency Breakdown

**Question**: Why is request latency 500ms instead of expected 200ms?

**Analysis Flow**:

```go
// Query: Get full request timeline for request ID
func (a *Analyzer) AnalyzeRequestLatency(
    pid uint32, 
    requestIDHigh, requestIDLow uint64,
) *LatencyBreakdown {
    
    // 1. Get all events for this request
    state := a.correlator.GetRequest(requestIDHigh, requestIDLow, pid)
    if state == nil {
        return nil
    }
    
    // 2. Build timeline
    breakdown := &LatencyBreakdown{}
    
    // Network ingress
    netIngress := a.findNetworkReceive(pid, state.ArriveTime)
    if netIngress != nil {
        breakdown.NetworkIngress = netIngress.Latency
    }
    
    // Framework processing
    breakdown.PrefillLatency = float64(state.PrefillEndNs - state.PrefillStartNs) / 1e6
    
    avgDecodeLatency := float64(state.LastDecodeEndNs - state.DecodeStartNs) / 
                        float64(state.DecodeIterations) / 1e6
    breakdown.DecodeLatency = avgDecodeLatency
    
    // CUDA operations
    cudaOps := a.findCUDAOpsBetween(
        pid, 
        state.PrefillStartNs, 
        state.LastDecodeEndNs,
    )
    breakdown.CUDAMemcpyTime = sumCUDAMemcpyTime(cudaOps)
    breakdown.CUDAKernelTime = sumCUDAKernelTime(cudaOps)
    
    // System overhead
    schedulerEvents := a.findSchedulerEvents(pid, state.ArriveTime)
    breakdown.SchedulerWaitTime = schedulerEvents.TotalWaitTime
    breakdown.ContextSwitches = schedulerEvents.ContextSwitchCount
    
    // Network egress
    netEgress := a.findNetworkSend(pid, state.CompleteTime)
    if netEgress != nil {
        breakdown.NetworkEgress = netEgress.Latency
    }
    
    // 3. Identify bottleneck
    breakdown.BottleneckPhase = findBottleneck(breakdown)
    
    return breakdown
}

type LatencyBreakdown struct {
    // Network
    NetworkIngress float64  // ms
    NetworkEgress  float64  // ms
    
    // Framework
    PrefillLatency float64  // ms
    DecodeLatency  float64  // ms (per token)
    
    // CUDA
    CUDAMemcpyTime float64  // ms
    CUDAKernelTime float64  // ms
    
    // System
    SchedulerWaitTime float64  // ms
    ContextSwitches   int
    
    // Analysis
    BottleneckPhase string  // "decode", "cuda_memcpy", "scheduler", etc.
}
```

**Example Output**:
```
Request ID: 0x1234abcd-5678ef00
PID: 12345 (vllm-server)

Latency Breakdown:
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
Phase                  Time (ms)    % of Total
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
Network Ingress        1.2          0.2%
Prefill (vLLM)         45.0         9.0%
  ├─ CUDA Memcpy       2.5          0.5%
  └─ GPU Kernel        40.0         8.0%
Decode (vLLM)          380.0        76.0%  ← BOTTLENECK
  ├─ CUDA Memcpy       10.0         2.0%
  └─ GPU Kernel        365.0        73.0%
Scheduler Wait         8.5          1.7%
Network Egress         1.8          0.4%
Context Switches       12           (overhead)
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
TOTAL E2E Latency      500.0 ms

🔴 BOTTLENECK: Decode phase (76% of E2E)
   Root Cause: GPU kernel execution (365ms for 21 tokens)
   Recommendation: Check batch size, model size, or GPU utilization
```

### 3.2 Memory Leak Detection

**Question**: Is there a memory leak in the vLLM process?

**Analysis Flow**:

```go
func (a *Analyzer) DetectMemoryLeaks(pid uint32) *MemoryLeakReport {
    // 1. Get all CUDA malloc/free events
    mallocs := a.getCUDAMallocs(pid)
    frees := a.getCUDAFrees(pid)
    
    // 2. Build allocation map
    allocMap := make(map[uint64]CUDAMallocEvent)  // Key: pointer address
    
    for _, alloc := range mallocs {
        allocMap[alloc.Ptr] = alloc
    }
    
    // 3. Remove freed allocations
    for _, free := range frees {
        delete(allocMap, free.Ptr)
    }
    
    // 4. Remaining entries are leaks
    leaks := make([]MemoryLeak, 0, len(allocMap))
    totalLeakedBytes := uint64(0)
    
    for ptr, alloc := range allocMap {
        leaks = append(leaks, MemoryLeak{
            Address:     ptr,
            SizeBytes:   alloc.Size,
            AllocTime:   alloc.TimestampNs,
            DeviceID:    alloc.DeviceID,
            Stacktrace:  alloc.Stacktrace,  // If captured
        })
        totalLeakedBytes += alloc.Size
    }
    
    // 5. Correlate with vLLM requests
    // Check if leaks correspond to incomplete requests
    for i := range leaks {
        reqState := a.findRequestNearTimestamp(pid, leaks[i].AllocTime)
        if reqState != nil && !reqState.Completed {
            leaks[i].SuspectedCause = "Incomplete request (preempted or errored)"
            leaks[i].RequestID = fmt.Sprintf("%x-%x", reqState.RequestIDHigh, reqState.RequestIDLow)
        }
    }
    
    return &MemoryLeakReport{
        PID:              pid,
        TotalLeakedBytes: totalLeakedBytes,
        LeakCount:        len(leaks),
        Leaks:            leaks,
    }
}
```

**Example Output**:
```
Memory Leak Report: PID 12345 (vllm-server)
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
Total Leaked: 256 MB (268,435,456 bytes)
Leak Count: 12

Leak Details:
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
Address         Size       Age     Device  Suspected Cause
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
0x7f8a4000000   16 MB      2h 15m  GPU 0   Incomplete request (req_id: 0xabcd1234)
0x7f8a5000000   32 MB      1h 45m  GPU 0   Incomplete request (req_id: 0xef567890)
0x7f8a6000000   64 MB      30m     GPU 1   Unknown (no matching request)
...
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

🔴 ACTION REQUIRED: 256 MB leaked memory detected
   Recommendation: Investigate incomplete requests and add cleanup logic
```

### 3.3 Network Bottleneck Analysis

**Question**: Is network latency impacting inference throughput?

**Analysis Flow**:

```go
func (a *Analyzer) AnalyzeNetworkImpact(pid uint32) *NetworkImpactReport {
    // 1. Get all request timelines
    requests := a.correlator.GetActiveRequests(pid)
    
    report := &NetworkImpactReport{
        PID: pid,
    }
    
    for _, req := range requests {
        // 2. Calculate network vs compute time
        netTime := a.calculateNetworkTime(pid, req)
        computeTime := req.PrefillEndNs - req.PrefillStartNs +
                       req.LastDecodeEndNs - req.DecodeStartNs
        
        totalTime := req.CompleteTime.Sub(req.ArriveTime).Nanoseconds()
        
        netPct := float64(netTime) / float64(totalTime) * 100
        computePct := float64(computeTime) / float64(totalTime) * 100
        
        report.NetworkTimePct = append(report.NetworkTimePct, netPct)
        report.ComputeTimePct = append(report.ComputeTimePct, computePct)
    }
    
    // 3. Get network metrics from Common Probe
    netMetrics := a.getNetworkMetrics(pid)
    report.AvgRTT = netMetrics.RTTAvg
    report.RetransmissionRate = netMetrics.RetransmitRate
    report.ThroughputMbps = netMetrics.ThroughputMbps
    
    // 4. Determine if network is bottleneck
    report.IsBottleneck = (avg(report.NetworkTimePct) > 20.0 ||
                           report.RetransmissionRate > 0.01 ||
                           report.AvgRTT > 10*time.Millisecond)
    
    return report
}
```

**Example Output**:
```
Network Impact Analysis: PID 12345 (vllm-server)
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
Network Time:         3.2% of E2E latency (avg)
Compute Time:         89.5% of E2E latency (avg)
Scheduler Overhead:   7.3%

Network Metrics (from Common Probe):
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
Average RTT:          0.018 ms  ✅ (excellent)
Retransmissions:      0.02%     ✅ (within threshold)
Throughput:           1.2 Gbps  ✅ (sufficient for workload)
Active Connections:   12        ✅

✅ CONCLUSION: Network is NOT a bottleneck
   Inference is compute-bound (GPU kernel execution)
```

### 3.4 GPU Utilization Analysis

**Question**: Is the GPU under-utilized?

**Analysis Flow**:

```go
func (a *Analyzer) AnalyzeGPUUtilization(pid uint32) *GPUUtilizationReport {
    // 1. Get all CUDA kernel launch events
    kernelLaunches := a.getCUDAKernelLaunches(pid)
    
    // 2. Calculate GPU active time
    var totalGPUActiveNs uint64
    for _, launch := range kernelLaunches {
        // Assume kernel duration is recorded (from kretprobe)
        totalGPUActiveNs += launch.DurationNs
    }
    
    // 3. Get wall clock time for process
    processStartTime := a.getProcessStartTime(pid)
    currentTime := time.Now()
    wallClockNs := currentTime.Sub(processStartTime).Nanoseconds()
    
    // 4. Calculate utilization
    utilization := float64(totalGPUActiveNs) / float64(wallClockNs) * 100
    
    // 5. Identify idle periods
    idlePeriods := a.findGPUIdlePeriods(pid, kernelLaunches)
    
    // 6. Correlate idle periods with framework events
    for i := range idlePeriods {
        // Check what vLLM was doing during idle
        vllmEvents := a.getVLLMEventsDuring(pid, idlePeriods[i].StartNs, idlePeriods[i].EndNs)
        idlePeriods[i].Reason = categorizeIdleReason(vllmEvents)
    }
    
    return &GPUUtilizationReport{
        PID:              pid,
        Utilization:      utilization,
        TotalActiveNs:    totalGPUActiveNs,
        WallClockNs:      wallClockNs,
        IdlePeriods:      idlePeriods,
    }
}

func categorizeIdleReason(events []VLLMEvent) string {
    // Analyze vLLM events during GPU idle
    for _, evt := range events {
        switch evt.EventType {
        case EventBatchFormation:
            return "Waiting for batch formation"
        case EventScheduling:
            return "Scheduler overhead"
        case EventCacheAllocation:
            return "KV cache allocation"
        }
    }
    return "Unknown (investigate further)"
}
```

**Example Output**:
```
GPU Utilization Report: PID 12345 (vllm-server), Device 0
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
Utilization:      67.3% (GPU active time / wall clock time)
Total Active:     2h 15m 30s
Wall Clock:       3h 21m 45s

Idle Periods (Top 10 longest):
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
Duration    Timestamp          Reason
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
125ms       14:32:15.234       Waiting for batch formation
98ms        14:35:42.981       Scheduler overhead
87ms        14:38:10.123       KV cache allocation
75ms        14:40:55.678       Waiting for batch formation
...
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

⚠️  RECOMMENDATION: GPU is under-utilized (67% vs target >85%)
   Root Cause: Frequent batch formation waits (45% of idle time)
   Action: Increase batch timeout or reduce batch size threshold
```

---

## 4. Implementation Roadmap

### 4.1 Current State (2026-02-09)

**Implemented**:
- ✅ Common Probe Phase 1-2 (Network + RTT tracking)
- ✅ vLLM Probe Phase 0-3 (Full marker instrumentation)
- ✅ CUDA Probe Phase 1 (CPU-side CUDA API tracing)
- ✅ Basic EventCorrelator (PID + RequestID tracking)

**Metrics Available**:
- ✅ 14 network metrics (latency, throughput, connections, RTT)
- ✅ 20+ vLLM metrics (request lifecycle, tokens/sec, batch size)
- ✅ 8 CUDA metrics (memory alloc/free, transfer bandwidth)

**Architecture Status**:
```
✅ Data Collection Layer    (3/3 probes operational)
✅ Ring Buffer Streaming    (libbpf integration complete)
✅ Prometheus Export        (42+ metrics exposed)
⚠️  Event Correlation       (Basic PID tracking - needs enhancement)
❌ Unified Analysis API     (Not implemented)
❌ Grafana Dashboards       (Not implemented)
```

---

### 4.2 Phase 4A: Unified Correlation Engine (2-3 weeks)

**Goal**: Implement cross-layer event correlation and unified timeline construction.

#### 4.2.1 Enhanced Correlator Implementation

**File**: `pkg/aimon/common/unified_correlator.go`

```go
package common

import (
    "context"
    "sync"
    "time"
    
    "github.com/prometheus/client_golang/prometheus"
)

// UnifiedCorrelator aggregates events from all probe layers
type UnifiedCorrelator struct {
    mu sync.RWMutex
    
    // Layer-specific correlators
    vllmCorrelator   *EventCorrelator      // Framework events
    cudaCorrelator   *CUDACorrelator       // GPU events
    commonCorrelator *CommonProbeCorrelator // System events
    
    // Unified view indexed by PID
    processStates map[uint32]*ProcessObservabilityState
    
    // Configuration
    correlationWindowNs int64  // ±100ms default
    maxProcesses        int    // LRU limit: 1000
    cleanupInterval     time.Duration
    
    // Metrics
    metrics *CorrelatorMetrics
}

// ProcessObservabilityState maintains complete observability for a single process
type ProcessObservabilityState struct {
    PID       uint32
    StartTime time.Time
    
    // Active request timelines (indexed by RequestKey)
    Requests map[RequestKey]*UnifiedTimeline
    
    // CUDA context tracking
    CUDAStreams      map[uint64]*CUDAStreamState  // Key: cuda_stream pointer
    CUDAAllocations  map[uint64]*CUDAAllocation   // Key: device pointer
    
    // Network connection tracking
    NetworkConns map[ConnKey]*NetworkConnection  // Key: 4-tuple
    
    // Scheduler tracking
    Threads map[uint32]*ThreadState  // Key: TID
    
    // Aggregated statistics
    Stats ProcessStats
}

// UnifiedTimeline represents a complete request lifecycle across all layers
type UnifiedTimeline struct {
    RequestKey RequestKey
    PID        uint32
    
    // Lifecycle timestamps (nanoseconds)
    NetworkIngressNs  uint64  // tcp_recvmsg timestamp
    FrameworkArriveNs uint64  // vLLM request_arrive
    PrefillStartNs    uint64
    PrefillEndNs      uint64
    DecodeStartNs     uint64
    LastDecodeEndNs   uint64
    NetworkEgressNs   uint64  // tcp_sendmsg timestamp
    
    // Event collections (sorted by timestamp)
    FrameworkEvents []FrameworkEvent
    CUDAEvents      []CUDAEvent
    NetworkEvents   []NetworkEvent
    SchedulerEvents []SchedulerEvent
    
    // Computed metrics
    Breakdown      *LatencyBreakdown
    MemoryProfile  *MemoryUsageProfile
    NetworkProfile *NetworkUsageProfile
    GPUProfile     *GPUUsageProfile
    
    // State flags
    Complete bool
    HasError bool
}

// LatencyBreakdown provides phase-level latency attribution
type LatencyBreakdown struct {
    // Network
    NetworkIngressMs float64  // Time from packet arrival to framework processing
    NetworkEgressMs  float64  // Time from framework completion to packet send
    NetworkRTTMs     float64  // Average RTT during request
    
    // Framework (vLLM)
    FrameworkQueueMs float64  // Time waiting in request queue
    BatchFormationMs float64  // Time forming batch
    PrefillMs        float64  // Prefill phase latency
    DecodeMs         float64  // Total decode latency
    DecodePerTokenMs float64  // Average per-token decode latency
    
    // GPU (CUDA)
    CUDAMemcpyH2DMs  float64  // Host-to-Device transfers
    CUDAMemcpyD2HMs  float64  // Device-to-Host transfers
    CUDAKernelMs     float64  // GPU kernel execution
    CUDASyncMs       float64  // Synchronization overhead
    
    // System
    SchedulerWaitMs  float64  // CPU scheduler wait time
    ContextSwitches  int      // Total context switches
    PageFaults       int      // Memory page faults
    
    // Totals
    E2ETotalMs       float64  // End-to-end from network in to network out
    ComputeMs        float64  // Pure compute time (GPU kernels)
    OverheadMs       float64  // Non-compute overhead
    
    // Analysis
    BottleneckPhase  string   // "decode", "cuda_memcpy", "network", etc.
    BottleneckPct    float64  // Percentage of E2E time
    Recommendation   string   // Human-readable recommendation
}

// MemoryUsageProfile tracks memory allocation patterns
type MemoryUsageProfile struct {
    // CUDA memory
    CUDAAllocatedBytes   uint64
    CUDAFreedBytes       uint64
    CUDANetBytes         uint64  // Allocated - Freed
    CUDALeakedBytes      uint64  // Allocations without matching frees
    CUDAPeakUsageBytes   uint64
    
    // Host memory (future)
    HostAllocatedBytes   uint64
    HostFreedBytes       uint64
    
    // Leak details
    LeakedAllocations []MemoryLeak
}

// NetworkUsageProfile captures network behavior
type NetworkUsageProfile struct {
    ConnectionsUsed    int
    BytesSent          uint64
    BytesReceived      uint64
    PacketsSent        uint64
    PacketsReceived    uint64
    AvgRTTMs           float64
    MinRTTMs           float64
    MaxRTTMs           float64
    Retransmissions    int
    RetransmitRate     float64
}

// GPUUsageProfile analyzes GPU efficiency
type GPUUsageProfile struct {
    KernelsLaunched      int
    TotalKernelTimeNs    uint64
    AvgKernelTimeNs      uint64
    GPUUtilizationPct    float64  // Kernel time / wall time
    
    // Idle analysis
    IdlePeriods          []GPUIdlePeriod
    TotalIdleTimeNs      uint64
    LongestIdleMs        float64
    
    // Stream analysis
    StreamsUsed          map[uint64]int  // stream_id -> kernel count
}

// NewUnifiedCorrelator creates a new correlator with all layer integrations
func NewUnifiedCorrelator(
    vllm *EventCorrelator,
    cuda *CUDACorrelator,
    common *CommonProbeCorrelator,
    config *CorrelatorConfig,
) *UnifiedCorrelator {
    return &UnifiedCorrelator{
        vllmCorrelator:      vllm,
        cudaCorrelator:      cuda,
        commonCorrelator:    common,
        processStates:       make(map[uint32]*ProcessObservabilityState),
        correlationWindowNs: config.CorrelationWindowNs,
        maxProcesses:        config.MaxProcesses,
        cleanupInterval:     config.CleanupInterval,
        metrics:             newCorrelatorMetrics(),
    }
}

// CorrelateLayers performs cross-layer event correlation
func (uc *UnifiedCorrelator) CorrelateLayers(ctx context.Context) {
    ticker := time.NewTicker(1 * time.Second)
    defer ticker.Stop()
    
    for {
        select {
        case <-ctx.Done():
            return
        case <-ticker.C:
            uc.performCorrelation()
        }
    }
}

func (uc *UnifiedCorrelator) performCorrelation() {
    uc.mu.Lock()
    defer uc.mu.Unlock()
    
    // For each active process
    for pid, procState := range uc.processStates {
        // Get events from all layers
        vllmEvents := uc.vllmCorrelator.GetEventsByPID(pid)
        cudaEvents := uc.cudaCorrelator.GetEventsByPID(pid)
        netEvents := uc.commonCorrelator.GetNetworkEvents(pid)
        schedEvents := uc.commonCorrelator.GetSchedulerEvents(pid)
        
        // Correlate by request ID
        for reqKey, timeline := range procState.Requests {
            uc.linkRequestEvents(timeline, vllmEvents, cudaEvents, netEvents, schedEvents)
            
            // Compute metrics if request is complete
            if timeline.Complete && timeline.Breakdown == nil {
                timeline.Breakdown = uc.computeLatencyBreakdown(timeline)
                timeline.MemoryProfile = uc.computeMemoryProfile(timeline, pid)
                timeline.NetworkProfile = uc.computeNetworkProfile(timeline, pid)
                timeline.GPUProfile = uc.computeGPUProfile(timeline)
                
                // Update Prometheus metrics
                uc.metrics.recordBreakdown(timeline.Breakdown)
            }
        }
    }
}

func (uc *UnifiedCorrelator) linkRequestEvents(
    timeline *UnifiedTimeline,
    vllmEvents []FrameworkEvent,
    cudaEvents []CUDAEvent,
    netEvents []NetworkEvent,
    schedEvents []SchedulerEvent,
) {
    // Find vLLM events matching request ID
    for _, evt := range vllmEvents {
        if evt.RequestIDHigh == timeline.RequestKey.High &&
           evt.RequestIDLow == timeline.RequestKey.Low {
            timeline.FrameworkEvents = append(timeline.FrameworkEvents, evt)
            
            // Update timestamps
            switch evt.EventType {
            case EventRequestArrive:
                timeline.FrameworkArriveNs = evt.TimestampNs
            case EventPrefillStart:
                timeline.PrefillStartNs = evt.TimestampNs
            case EventPrefillEnd:
                timeline.PrefillEndNs = evt.TimestampNs
            case EventDecodeStart:
                if timeline.DecodeStartNs == 0 {
                    timeline.DecodeStartNs = evt.TimestampNs
                }
            case EventDecodeEnd:
                timeline.LastDecodeEndNs = evt.TimestampNs
            case EventRequestComplete:
                timeline.Complete = true
            }
        }
    }
    
    // Find CUDA events within temporal correlation window
    if timeline.PrefillStartNs > 0 {
        windowStart := timeline.PrefillStartNs - uint64(uc.correlationWindowNs)
        windowEnd := timeline.LastDecodeEndNs + uint64(uc.correlationWindowNs)
        
        for _, cudaEvt := range cudaEvents {
            if cudaEvt.TimestampNs >= windowStart && cudaEvt.TimestampNs <= windowEnd {
                timeline.CUDAEvents = append(timeline.CUDAEvents, cudaEvt)
            }
        }
    }
    
    // Find network events near request boundaries
    if timeline.FrameworkArriveNs > 0 {
        for _, netEvt := range netEvents {
            // Network ingress: find tcp_recvmsg before framework arrive
            if netEvt.EventType == NetworkEventRecv &&
               netEvt.TimestampNs < timeline.FrameworkArriveNs &&
               timeline.FrameworkArriveNs-netEvt.TimestampNs < uint64(50*time.Millisecond) {
                timeline.NetworkIngressNs = netEvt.TimestampNs
                timeline.NetworkEvents = append(timeline.NetworkEvents, netEvt)
            }
            
            // Network egress: find tcp_sendmsg after request complete
            if netEvt.EventType == NetworkEventSend &&
               timeline.Complete &&
               netEvt.TimestampNs > timeline.LastDecodeEndNs &&
               netEvt.TimestampNs-timeline.LastDecodeEndNs < uint64(50*time.Millisecond) {
                timeline.NetworkEgressNs = netEvt.TimestampNs
                timeline.NetworkEvents = append(timeline.NetworkEvents, netEvt)
            }
        }
    }
    
    // Link scheduler events (all during request lifetime)
    if timeline.NetworkIngressNs > 0 && timeline.NetworkEgressNs > 0 {
        for _, schedEvt := range schedEvents {
            if schedEvt.TimestampNs >= timeline.NetworkIngressNs &&
               schedEvt.TimestampNs <= timeline.NetworkEgressNs {
                timeline.SchedulerEvents = append(timeline.SchedulerEvents, schedEvt)
            }
        }
    }
}

func (uc *UnifiedCorrelator) computeLatencyBreakdown(timeline *UnifiedTimeline) *LatencyBreakdown {
    bd := &LatencyBreakdown{}
    
    // Network ingress
    if timeline.NetworkIngressNs > 0 && timeline.FrameworkArriveNs > 0 {
        bd.NetworkIngressMs = float64(timeline.FrameworkArriveNs-timeline.NetworkIngressNs) / 1e6
    }
    
    // Network egress
    if timeline.LastDecodeEndNs > 0 && timeline.NetworkEgressNs > 0 {
        bd.NetworkEgressMs = float64(timeline.NetworkEgressNs-timeline.LastDecodeEndNs) / 1e6
    }
    
    // Prefill
    if timeline.PrefillStartNs > 0 && timeline.PrefillEndNs > 0 {
        bd.PrefillMs = float64(timeline.PrefillEndNs-timeline.PrefillStartNs) / 1e6
    }
    
    // Decode
    if timeline.DecodeStartNs > 0 && timeline.LastDecodeEndNs > 0 {
        bd.DecodeMs = float64(timeline.LastDecodeEndNs-timeline.DecodeStartNs) / 1e6
        
        // Per-token latency
        tokenCount := 0
        for _, evt := range timeline.FrameworkEvents {
            if evt.EventType == EventDecodeEnd {
                tokenCount++
            }
        }
        if tokenCount > 0 {
            bd.DecodePerTokenMs = bd.DecodeMs / float64(tokenCount)
        }
    }
    
    // CUDA operations
    for _, cudaEvt := range timeline.CUDAEvents {
        switch cudaEvt.EventType {
        case CUDAEventMemcpy:
            if cudaEvt.MemcpyKind == MemcpyH2D {
                bd.CUDAMemcpyH2DMs += float64(cudaEvt.DurationNs) / 1e6
            } else if cudaEvt.MemcpyKind == MemcpyD2H {
                bd.CUDAMemcpyD2HMs += float64(cudaEvt.DurationNs) / 1e6
            }
        case CUDAEventKernelLaunch:
            bd.CUDAKernelMs += float64(cudaEvt.DurationNs) / 1e6
        case CUDAEventSync:
            bd.CUDASyncMs += float64(cudaEvt.DurationNs) / 1e6
        }
    }
    
    // Scheduler overhead
    for _, schedEvt := range timeline.SchedulerEvents {
        if schedEvt.EventType == SchedulerEventSwitch {
            bd.ContextSwitches++
            bd.SchedulerWaitMs += float64(schedEvt.WaitTimeNs) / 1e6
        }
    }
    
    // E2E total
    if timeline.NetworkIngressNs > 0 && timeline.NetworkEgressNs > 0 {
        bd.E2ETotalMs = float64(timeline.NetworkEgressNs-timeline.NetworkIngressNs) / 1e6
    }
    
    // Compute vs overhead
    bd.ComputeMs = bd.CUDAKernelMs
    bd.OverheadMs = bd.E2ETotalMs - bd.ComputeMs
    
    // Identify bottleneck
    bd.identifyBottleneck()
    
    return bd
}

func (bd *LatencyBreakdown) identifyBottleneck() {
    phases := map[string]float64{
        "network_ingress":  bd.NetworkIngressMs,
        "network_egress":   bd.NetworkEgressMs,
        "prefill":          bd.PrefillMs,
        "decode":           bd.DecodeMs,
        "cuda_memcpy_h2d":  bd.CUDAMemcpyH2DMs,
        "cuda_memcpy_d2h":  bd.CUDAMemcpyD2HMs,
        "cuda_kernel":      bd.CUDAKernelMs,
        "cuda_sync":        bd.CUDASyncMs,
        "scheduler":        bd.SchedulerWaitMs,
    }
    
    maxPhase := ""
    maxTime := 0.0
    for phase, time := range phases {
        if time > maxTime {
            maxTime = time
            maxPhase = phase
        }
    }
    
    bd.BottleneckPhase = maxPhase
    if bd.E2ETotalMs > 0 {
        bd.BottleneckPct = (maxTime / bd.E2ETotalMs) * 100
    }
    
    // Generate recommendation
    bd.generateRecommendation()
}

func (bd *LatencyBreakdown) generateRecommendation() {
    switch bd.BottleneckPhase {
    case "decode":
        if bd.DecodePerTokenMs > 50 {
            bd.Recommendation = "High per-token decode latency. Consider reducing batch size or model size."
        } else {
            bd.Recommendation = "Decode phase is bottleneck but per-token latency is normal. Check total token count."
        }
    case "cuda_kernel":
        bd.Recommendation = "GPU kernel execution is bottleneck. Check GPU utilization and consider optimizing kernels."
    case "cuda_memcpy_h2d", "cuda_memcpy_d2h":
        bd.Recommendation = "Memory transfer is bottleneck. Consider pinned memory or reducing transfer sizes."
    case "prefill":
        bd.Recommendation = "Prefill phase is bottleneck. Check prompt length and consider prompt caching."
    case "scheduler":
        bd.Recommendation = "CPU scheduler overhead is high. Check CPU contention and core allocation."
    case "network_ingress", "network_egress":
        bd.Recommendation = "Network latency is high (rare for inference). Check network infrastructure."
    default:
        bd.Recommendation = "No clear bottleneck identified. Review overall system configuration."
    }
}

// GetProcessState returns the complete observability state for a process
func (uc *UnifiedCorrelator) GetProcessState(pid uint32) *ProcessObservabilityState {
    uc.mu.RLock()
    defer uc.mu.RUnlock()
    
    state, ok := uc.processStates[pid]
    if !ok {
        return nil
    }
    
    // Return a deep copy to avoid race conditions
    return state.DeepCopy()
}

// GetRequestTimeline returns the complete timeline for a specific request
func (uc *UnifiedCorrelator) GetRequestTimeline(pid uint32, reqKey RequestKey) *UnifiedTimeline {
    uc.mu.RLock()
    defer uc.mu.RUnlock()
    
    procState, ok := uc.processStates[pid]
    if !ok {
        return nil
    }
    
    timeline, ok := procState.Requests[reqKey]
    if !ok {
        return nil
    }
    
    return timeline.DeepCopy()
}
```

**Testing Requirements**:
- Unit tests with mock events from all 3 layers
- Integration test with real vLLM workload
- Benchmark correlation overhead (<1ms per request)
- Validation of latency breakdown accuracy (±5% vs ground truth)

---

#### 4.2.2 Analysis Query API

**File**: `pkg/aimon/analyzer/query_api.go`

```go
package analyzer

import (
    "context"
    "fmt"
    "time"
    
    "loxilb-ebpf-agent/pkg/aimon/common"
)

// Analyzer provides high-level analysis APIs over the unified correlator
type Analyzer struct {
    correlator *common.UnifiedCorrelator
    config     *AnalyzerConfig
}

type AnalyzerConfig struct {
    MemoryLeakThresholdBytes uint64        // Default: 100MB
    LeakDetectionWindowHours int           // Default: 1 hour
    GPUUtilizationTargetPct  float64       // Default: 85%
    NetworkBottleneckThresholdPct float64  // Default: 20%
}

// AnalyzeRequestLatency performs detailed latency breakdown analysis
func (a *Analyzer) AnalyzeRequestLatency(
    ctx context.Context,
    pid uint32,
    reqKey common.RequestKey,
) (*common.LatencyBreakdown, error) {
    timeline := a.correlator.GetRequestTimeline(pid, reqKey)
    if timeline == nil {
        return nil, fmt.Errorf("request not found: pid=%d, req=%v", pid, reqKey)
    }
    
    if !timeline.Complete {
        return nil, fmt.Errorf("request not complete yet")
    }
    
    if timeline.Breakdown == nil {
        return nil, fmt.Errorf("breakdown not computed (correlation pending)")
    }
    
    return timeline.Breakdown, nil
}

// DetectMemoryLeaks identifies potential memory leaks
func (a *Analyzer) DetectMemoryLeaks(
    ctx context.Context,
    pid uint32,
) (*MemoryLeakReport, error) {
    procState := a.correlator.GetProcessState(pid)
    if procState == nil {
        return nil, fmt.Errorf("process not found: %d", pid)
    }
    
    report := &MemoryLeakReport{
        PID:       pid,
        Timestamp: time.Now(),
    }
    
    // Analyze CUDA allocations
    for ptr, alloc := range procState.CUDAAllocations {
        age := time.Since(alloc.AllocTime)
        
        // If allocation is older than detection window, it's suspicious
        if age.Hours() > float64(a.config.LeakDetectionWindowHours) {
            leak := MemoryLeak{
                Address:        ptr,
                SizeBytes:      alloc.SizeBytes,
                AllocTime:      alloc.AllocTime,
                Age:            age,
                DeviceID:       alloc.DeviceID,
                SuspectedCause: "Long-lived allocation",
            }
            
            // Try to correlate with request
            if reqTimeline := a.findRequestNearTimestamp(pid, alloc.AllocTimeNs); reqTimeline != nil {
                leak.RequestID = reqTimeline.RequestKey.String()
                if !reqTimeline.Complete {
                    leak.SuspectedCause = "Incomplete request (preempted or errored)"
                }
            }
            
            report.Leaks = append(report.Leaks, leak)
            report.TotalLeakedBytes += alloc.SizeBytes
        }
    }
    
    report.LeakCount = len(report.Leaks)
    
    // Determine severity
    if report.TotalLeakedBytes > a.config.MemoryLeakThresholdBytes {
        report.Severity = "CRITICAL"
        report.Action = "Immediate investigation required - restart process if necessary"
    } else if report.TotalLeakedBytes > a.config.MemoryLeakThresholdBytes/2 {
        report.Severity = "WARNING"
        report.Action = "Monitor closely - leak trend forming"
    } else {
        report.Severity = "INFO"
        report.Action = "Normal operation - no action needed"
    }
    
    return report, nil
}

// AnalyzeNetworkImpact determines if network is a bottleneck
func (a *Analyzer) AnalyzeNetworkImpact(
    ctx context.Context,
    pid uint32,
) (*NetworkImpactReport, error) {
    procState := a.correlator.GetProcessState(pid)
    if procState == nil {
        return nil, fmt.Errorf("process not found: %d", pid)
    }
    
    report := &NetworkImpactReport{
        PID:       pid,
        Timestamp: time.Now(),
    }
    
    // Analyze completed requests
    completedCount := 0
    var totalNetworkTimeNs uint64
    var totalComputeTimeNs uint64
    var totalE2ETimeNs uint64
    
    for _, timeline := range procState.Requests {
        if !timeline.Complete || timeline.Breakdown == nil {
            continue
        }
        
        bd := timeline.Breakdown
        netTimeMs := bd.NetworkIngressMs + bd.NetworkEgressMs
        computeTimeMs := bd.ComputeMs
        e2eTimeMs := bd.E2ETotalMs
        
        totalNetworkTimeNs += uint64(netTimeMs * 1e6)
        totalComputeTimeNs += uint64(computeTimeMs * 1e6)
        totalE2ETimeNs += uint64(e2eTimeMs * 1e6)
        completedCount++
    }
    
    if completedCount == 0 {
        return nil, fmt.Errorf("no completed requests found")
    }
    
    // Calculate percentages
    report.NetworkTimePct = (float64(totalNetworkTimeNs) / float64(totalE2ETimeNs)) * 100
    report.ComputeTimePct = (float64(totalComputeTimeNs) / float64(totalE2ETimeNs)) * 100
    
    // Get network metrics from process state
    if len(procState.NetworkConns) > 0 {
        var rttSum float64
        for _, conn := range procState.NetworkConns {
            rttSum += conn.AvgRTTMs
        }
        report.AvgRTTMs = rttSum / float64(len(procState.NetworkConns))
    }
    
    report.ActiveConnections = len(procState.NetworkConns)
    report.RequestsAnalyzed = completedCount
    
    // Determine if network is bottleneck
    report.IsBottleneck = report.NetworkTimePct > a.config.NetworkBottleneckThresholdPct
    
    if report.IsBottleneck {
        report.Recommendation = fmt.Sprintf(
            "Network contributes %.1f%% of E2E latency (threshold: %.1f%%). Investigate network infrastructure.",
            report.NetworkTimePct, a.config.NetworkBottleneckThresholdPct,
        )
    } else {
        report.Recommendation = fmt.Sprintf(
            "Network impact is minimal (%.1f%%). Workload is compute-bound as expected.",
            report.NetworkTimePct,
        )
    }
    
    return report, nil
}

// AnalyzeGPUUtilization computes GPU efficiency metrics
func (a *Analyzer) AnalyzeGPUUtilization(
    ctx context.Context,
    pid uint32,
) (*GPUUtilizationReport, error) {
    procState := a.correlator.GetProcessState(pid)
    if procState == nil {
        return nil, fmt.Errorf("process not found: %d", pid)
    }
    
    report := &GPUUtilizationReport{
        PID:       pid,
        Timestamp: time.Now(),
    }
    
    // Calculate wall clock time
    wallClockNs := time.Since(procState.StartTime).Nanoseconds()
    
    // Sum GPU active time from all requests
    var totalGPUActiveNs uint64
    var kernelCount int
    
    for _, timeline := range procState.Requests {
        if timeline.GPUProfile != nil {
            totalGPUActiveNs += timeline.GPUProfile.TotalKernelTimeNs
            kernelCount += timeline.GPUProfile.KernelsLaunched
        }
    }
    
    // Calculate utilization
    if wallClockNs > 0 {
        report.Utilization = (float64(totalGPUActiveNs) / float64(wallClockNs)) * 100
    }
    
    report.TotalActiveNs = totalGPUActiveNs
    report.WallClockNs = uint64(wallClockNs)
    report.KernelsLaunched = kernelCount
    
    // Analyze idle periods (from most recent timeline)
    var mostRecentTimeline *common.UnifiedTimeline
    for _, timeline := range procState.Requests {
        if mostRecentTimeline == nil || timeline.LastDecodeEndNs > mostRecentTimeline.LastDecodeEndNs {
            mostRecentTimeline = timeline
        }
    }
    
    if mostRecentTimeline != nil && mostRecentTimeline.GPUProfile != nil {
        report.IdlePeriods = mostRecentTimeline.GPUProfile.IdlePeriods
        
        // Find top 10 longest idles
        if len(report.IdlePeriods) > 10 {
            sortIdlePeriodsByDuration(report.IdlePeriods)
            report.IdlePeriods = report.IdlePeriods[:10]
        }
    }
    
    // Generate recommendation
    if report.Utilization < a.config.GPUUtilizationTargetPct {
        report.IsUnderUtilized = true
        report.Recommendation = fmt.Sprintf(
            "GPU utilization is %.1f%% (target: %.1f%%). Analyze idle periods to identify bottlenecks.",
            report.Utilization, a.config.GPUUtilizationTargetPct,
        )
    } else {
        report.Recommendation = fmt.Sprintf(
            "GPU utilization is healthy at %.1f%%.",
            report.Utilization,
        )
    }
    
    return report, nil
}

// Helper: Find request near a timestamp
func (a *Analyzer) findRequestNearTimestamp(pid uint32, timestampNs uint64) *common.UnifiedTimeline {
    procState := a.correlator.GetProcessState(pid)
    if procState == nil {
        return nil
    }
    
    const windowNs = 10 * time.Millisecond.Nanoseconds()
    
    for _, timeline := range procState.Requests {
        if timeline.PrefillStartNs > 0 {
            delta := int64(timestampNs) - int64(timeline.PrefillStartNs)
            if delta >= -windowNs && delta <= windowNs {
                return timeline
            }
        }
    }
    
    return nil
}

type MemoryLeakReport struct {
    PID              uint32
    Timestamp        time.Time
    TotalLeakedBytes uint64
    LeakCount        int
    Leaks            []MemoryLeak
    Severity         string  // "INFO", "WARNING", "CRITICAL"
    Action           string
}

type MemoryLeak struct {
    Address        uint64
    SizeBytes      uint64
    AllocTime      time.Time
    Age            time.Duration
    DeviceID       uint8
    RequestID      string
    SuspectedCause string
}

type NetworkImpactReport struct {
    PID                uint32
    Timestamp          time.Time
    NetworkTimePct     float64
    ComputeTimePct     float64
    AvgRTTMs           float64
    ActiveConnections  int
    RequestsAnalyzed   int
    IsBottleneck       bool
    Recommendation     string
}

type GPUUtilizationReport struct {
    PID              uint32
    Timestamp        time.Time
    Utilization      float64
    TotalActiveNs    uint64
    WallClockNs      uint64
    KernelsLaunched  int
    IdlePeriods      []common.GPUIdlePeriod
    IsUnderUtilized  bool
    Recommendation   string
}
```

**Testing Requirements**:
- Unit tests for each analysis function
- Integration tests with synthetic workload
- Performance benchmark (<10ms per analysis query)

---

#### 4.2.3 REST API Implementation

**File**: `pkg/apiserver/handlers.go`

```go
package apiserver

import (
    "encoding/json"
    "net/http"
    "strconv"
    
    "loxilb-ebpf-agent/pkg/aimon/analyzer"
    "loxilb-ebpf-agent/pkg/aimon/common"
)

type APIServer struct {
    analyzer *analyzer.Analyzer
    mux      *http.ServeMux
}

func NewAPIServer(analyzer *analyzer.Analyzer) *APIServer {
    srv := &APIServer{
        analyzer: analyzer,
        mux:      http.NewServeMux(),
    }
    
    // Register handlers
    srv.mux.HandleFunc("/api/v1/analyze/latency", srv.handleLatencyAnalysis)
    srv.mux.HandleFunc("/api/v1/analyze/memory", srv.handleMemoryAnalysis)
    srv.mux.HandleFunc("/api/v1/analyze/network", srv.handleNetworkAnalysis)
    srv.mux.HandleFunc("/api/v1/analyze/gpu", srv.handleGPUAnalysis)
    srv.mux.HandleFunc("/api/v1/processes", srv.handleListProcesses)
    srv.mux.HandleFunc("/api/v1/health", srv.handleHealth)
    
    return srv
}

func (srv *APIServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
    srv.mux.ServeHTTP(w, r)
}

// GET /api/v1/analyze/latency?pid=12345&request_id_high=0xabcd&request_id_low=0x1234
func (srv *APIServer) handleLatencyAnalysis(w http.ResponseWriter, r *http.Request) {
    if r.Method != http.MethodGet {
        http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
        return
    }
    
    // Parse parameters
    pidStr := r.URL.Query().Get("pid")
    reqHighStr := r.URL.Query().Get("request_id_high")
    reqLowStr := r.URL.Query().Get("request_id_low")
    
    if pidStr == "" || reqHighStr == "" || reqLowStr == "" {
        http.Error(w, "Missing parameters: pid, request_id_high, request_id_low", http.StatusBadRequest)
        return
    }
    
    pid, err := strconv.ParseUint(pidStr, 10, 32)
    if err != nil {
        http.Error(w, "Invalid PID", http.StatusBadRequest)
        return
    }
    
    reqHigh, err := strconv.ParseUint(reqHighStr, 0, 64)
    if err != nil {
        http.Error(w, "Invalid request_id_high", http.StatusBadRequest)
        return
    }
    
    reqLow, err := strconv.ParseUint(reqLowStr, 0, 64)
    if err != nil {
        http.Error(w, "Invalid request_id_low", http.StatusBadRequest)
        return
    }
    
    // Perform analysis
    reqKey := common.RequestKey{High: reqHigh, Low: reqLow}
    breakdown, err := srv.analyzer.AnalyzeRequestLatency(r.Context(), uint32(pid), reqKey)
    if err != nil {
        http.Error(w, err.Error(), http.StatusNotFound)
        return
    }
    
    // Return JSON
    w.Header().Set("Content-Type", "application/json")
    json.NewEncoder(w).Encode(breakdown)
}

// GET /api/v1/analyze/memory?pid=12345
func (srv *APIServer) handleMemoryAnalysis(w http.ResponseWriter, r *http.Request) {
    if r.Method != http.MethodGet {
        http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
        return
    }
    
    pidStr := r.URL.Query().Get("pid")
    if pidStr == "" {
        http.Error(w, "Missing parameter: pid", http.StatusBadRequest)
        return
    }
    
    pid, err := strconv.ParseUint(pidStr, 10, 32)
    if err != nil {
        http.Error(w, "Invalid PID", http.StatusBadRequest)
        return
    }
    
    report, err := srv.analyzer.DetectMemoryLeaks(r.Context(), uint32(pid))
    if err != nil {
        http.Error(w, err.Error(), http.StatusInternalServerError)
        return
    }
    
    w.Header().Set("Content-Type", "application/json")
    json.NewEncoder(w).Encode(report)
}

// GET /api/v1/analyze/network?pid=12345
func (srv *APIServer) handleNetworkAnalysis(w http.ResponseWriter, r *http.Request) {
    if r.Method != http.MethodGet {
        http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
        return
    }
    
    pidStr := r.URL.Query().Get("pid")
    if pidStr == "" {
        http.Error(w, "Missing parameter: pid", http.StatusBadRequest)
        return
    }
    
    pid, err := strconv.ParseUint(pidStr, 10, 32)
    if err != nil {
        http.Error(w, "Invalid PID", http.StatusBadRequest)
        return
    }
    
    report, err := srv.analyzer.AnalyzeNetworkImpact(r.Context(), uint32(pid))
    if err != nil {
        http.Error(w, err.Error(), http.StatusInternalServerError)
        return
    }
    
    w.Header().Set("Content-Type", "application/json")
    json.NewEncoder(w).Encode(report)
}

// GET /api/v1/analyze/gpu?pid=12345
func (srv *APIServer) handleGPUAnalysis(w http.ResponseWriter, r *http.Request) {
    if r.Method != http.MethodGet {
        http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
        return
    }
    
    pidStr := r.URL.Query().Get("pid")
    if pidStr == "" {
        http.Error(w, "Missing parameter: pid", http.StatusBadRequest)
        return
    }
    
    pid, err := strconv.ParseUint(pidStr, 10, 32)
    if err != nil {
        http.Error(w, "Invalid PID", http.StatusBadRequest)
        return
    }
    
    report, err := srv.analyzer.AnalyzeGPUUtilization(r.Context(), uint32(pid))
    if err != nil {
        http.Error(w, err.Error(), http.StatusInternalServerError)
        return
    }
    
    w.Header().Set("Content-Type", "application/json")
    json.NewEncoder(w).Encode(report)
}

// GET /api/v1/processes
func (srv *APIServer) handleListProcesses(w http.ResponseWriter, r *http.Request) {
    // TODO: Implement process listing
    w.Header().Set("Content-Type", "application/json")
    json.NewEncoder(w).Encode(map[string]string{
        "status": "not implemented",
    })
}

// GET /api/v1/health
func (srv *APIServer) handleHealth(w http.ResponseWriter, r *http.Request) {
    w.Header().Set("Content-Type", "application/json")
    json.NewEncoder(w).Encode(map[string]string{
        "status": "healthy",
    })
}
```

**Integration in main.go**:
```go
// main.go additions

import (
    "loxilb-ebpf-agent/pkg/aimon/analyzer"
    "loxilb-ebpf-agent/pkg/apiserver"
)

func main() {
    // ... existing code ...
    
    // Create unified correlator (after probe initialization)
    unifiedCorrelator := common.NewUnifiedCorrelator(
        vllmCorrelator,
        cudaCorrelator,
        commonCorrelator,
        &common.CorrelatorConfig{
            CorrelationWindowNs: 100 * time.Millisecond.Nanoseconds(),
            MaxProcesses:        1000,
            CleanupInterval:     5 * time.Minute,
        },
    )
    
    // Start correlation engine
    go unifiedCorrelator.CorrelateLayers(ctx)
    
    // Create analyzer
    analyzer := analyzer.NewAnalyzer(unifiedCorrelator, &analyzer.AnalyzerConfig{
        MemoryLeakThresholdBytes:      100 * 1024 * 1024,  // 100MB
        LeakDetectionWindowHours:      1,
        GPUUtilizationTargetPct:       85.0,
        NetworkBottleneckThresholdPct: 20.0,
    })
    
    // Start API server
    apiServer := apiserver.NewAPIServer(analyzer)
    go func() {
        log.Printf("Starting API server on :11112")
        if err := http.ListenAndServe(":11112", apiServer); err != nil {
            log.Fatalf("API server failed: %v", err)
        }
    }()
    
    // ... rest of existing code ...
}
```

**Deliverables**:
- [ ] `unified_correlator.go` implementation (est. 1200 lines)
- [ ] `query_api.go` implementation (est. 800 lines)
- [ ] `handlers.go` REST API (est. 400 lines)
- [ ] Unit tests (est. 600 lines)
- [ ] Integration tests with vLLM
- [ ] API documentation (OpenAPI/Swagger spec)

**Timeline**: 2-3 weeks (1 developer)

---

### 4.3 Phase 4B: Grafana Dashboard Integration (1 week)

**Goal**: Provide pre-built Grafana dashboards for AI infrastructure operators.

See [GRAFANA_DASHBOARD_DESIGN.md](./GRAFANA_DASHBOARD_DESIGN.md) for complete implementation.

**Deliverables**:
- [ ] 5 pre-built Grafana dashboards (JSON)
- [ ] Dashboard provisioning automation
- [ ] Alert rule templates
- [ ] Dashboard documentation

**Timeline**: 1 week (1 developer)

---

### 4.4 Phase 4C: Real-Time Alerting (1-2 weeks)

**Goal**: Proactive alerting on performance regressions and anomalies.

#### 4.4.1 Prometheus Alerting Rules

**File**: `monitoring/prometheus/alerts/ai_workload_alerts.yml`

```yaml
groups:
  - name: ai_workload_performance
    interval: 30s
    rules:
      # High P99 Latency Alert
      - alert: HighP99Latency
        expr: |
          histogram_quantile(0.99, 
            rate(loxilb_agent_request_latency_ms_bucket[5m])
          ) > 1000
        for: 2m
        labels:
          severity: warning
        annotations:
          summary: "High P99 latency detected ({{ $value }}ms)"
          description: "Process {{ $labels.pid }} has P99 latency > 1000ms for 2+ minutes"
          
      # Memory Leak Detection
      - alert: MemoryLeakDetected
        expr: |
          (
            loxilb_agent_cuda_memory_allocated_bytes
            - loxilb_agent_cuda_memory_freed_bytes
          ) > 1073741824  # 1GB
        for: 1h
        labels:
          severity: critical
        annotations:
          summary: "Memory leak detected ({{ $value | humanize }}B leaked)"
          description: "Process {{ $labels.pid }} has >1GB net CUDA memory for 1+ hour"
      
      # GPU Under-Utilization
      - alert: GPUUnderUtilized
        expr: loxilb_agent_gpu_utilization < 70
        for: 10m
        labels:
          severity: info
        annotations:
          summary: "GPU utilization low ({{ $value }}%)"
          description: "GPU {{ $labels.device_id }} utilization <70% for 10+ minutes"
      
      # High Network Retransmissions
      - alert: HighNetworkRetransmissions
        expr: |
          rate(loxilb_agent_network_retransmissions_total[5m]) > 0.01
        for: 5m
        labels:
          severity: warning
        annotations:
          summary: "High network retransmission rate ({{ $value }})"
          description: "Process {{ $labels.pid }} has >1% retransmit rate"
      
      # Request Completion Rate Drop
      - alert: RequestCompletionRateDrop
        expr: |
          rate(loxilb_agent_vllm_requests_completed_total[5m])
          /
          rate(loxilb_agent_vllm_requests_total[5m])
          < 0.95
        for: 5m
        labels:
          severity: warning
        annotations:
          summary: "Request completion rate <95%"
          description: "Process {{ $labels.pid }} completion rate dropped significantly"
```

#### 4.4.2 Alertmanager Integration

**File**: `monitoring/alertmanager/config.yml`

```yaml
global:
  resolve_timeout: 5m

route:
  group_by: ['alertname', 'pid']
  group_wait: 10s
  group_interval: 10s
  repeat_interval: 12h
  receiver: 'slack-ai-ops'
  routes:
    - match:
        severity: critical
      receiver: 'pagerduty-on-call'
    - match:
        severity: warning
      receiver: 'slack-ai-ops'
    - match:
        severity: info
      receiver: 'slack-ai-ops-info'

receivers:
  - name: 'slack-ai-ops'
    slack_configs:
      - api_url: '<slack_webhook_url>'
        channel: '#ai-ops-alerts'
        title: '{{ .GroupLabels.alertname }}'
        text: '{{ range .Alerts }}{{ .Annotations.description }}{{ end }}'
  
  - name: 'pagerduty-on-call'
    pagerduty_configs:
      - service_key: '<pagerduty_key>'
        description: '{{ .GroupLabels.alertname }}: {{ .CommonAnnotations.summary }}'
  
  - name: 'slack-ai-ops-info'
    slack_configs:
      - api_url: '<slack_webhook_url>'
        channel: '#ai-ops-info'
        title: '[INFO] {{ .GroupLabels.alertname }}'
        text: '{{ range .Alerts }}{{ .Annotations.summary }}{{ end }}'
```

**Deliverables**:
- [ ] Alert rule definitions (5-10 rules)
- [ ] Alertmanager configuration
- [ ] Integration with Slack/PagerDuty
- [ ] Alert testing framework
- [ ] Runbook documentation

**Timeline**: 1-2 weeks (1 developer)

---

### 4.5 Implementation Timeline Summary

```
┌─────────────────────────────────────────────────────────────┐
│ Phase 4: Unified Correlation & Analysis (5-7 weeks)         │
├─────────────────────────────────────────────────────────────┤
│                                                             │
│ Week 1-3: Phase 4A - Unified Correlation Engine            │
│   ├─ UnifiedCorrelator implementation                       │
│   ├─ Query API development                                  │
│   ├─ REST API handlers                                      │
│   └─ Unit & integration tests                               │
│                                                             │
│ Week 4: Phase 4B - Grafana Dashboards                       │
│   ├─ Dashboard JSON creation                                │
│   ├─ Provisioning automation                                │
│   └─ Documentation                                          │
│                                                             │
│ Week 5-6: Phase 4C - Real-Time Alerting                     │
│   ├─ Alert rule definitions                                 │
│   ├─ Alertmanager setup                                     │
│   └─ Integration testing                                    │
│                                                             │
│ Week 7: Integration & QA                                    │
│   ├─ End-to-end testing                                     │
│   ├─ Performance benchmarking                               │
│   ├─ Documentation finalization                             │
│   └─ Production deployment preparation                      │
└─────────────────────────────────────────────────────────────┘
```

**Resource Requirements**:
- 2 Backend Engineers (Go/eBPF)
- 1 Frontend Engineer (Grafana dashboards)
- 1 QA Engineer (testing & validation)
- 1 Technical Writer (documentation)

---

## 5. Prometheus Queries for Correlation

This section provides comprehensive Prometheus queries for multi-layer correlation analysis. These queries power both the Grafana dashboards and REST API analytics.

---

### 5.1 E2E Latency Analysis

#### 5.1.1 Request Latency Breakdown (Stacked View)

**Goal**: Visualize latency contribution from each layer as a stacked area chart.

```promql
# Network ingress latency (Common Probe)
avg(
  loxilb_agent_network_latency_p50_ms{pid=~"$pid"}
) by (pid)

# vLLM prefill latency (vLLM Probe)
avg(
  loxilb_agent_vllm_prefill_latency_ms{pid=~"$pid"}
) by (pid)

# vLLM decode latency (vLLM Probe)
avg(
  loxilb_agent_vllm_decode_latency_ms{pid=~"$pid"}
) by (pid)

# CUDA memory copy latency (CUDA Probe)
avg(
  rate(loxilb_agent_cuda_memcpy_duration_seconds_sum{pid=~"$pid"}[5m])
  /
  rate(loxilb_agent_cuda_memcpy_duration_seconds_count{pid=~"$pid"}[5m])
) by (pid) * 1000  # Convert to ms

# CUDA kernel execution latency (CUDA Probe)
avg(
  rate(loxilb_agent_cuda_kernel_duration_seconds_sum{pid=~"$pid"}[5m])
  /
  rate(loxilb_agent_cuda_kernel_duration_seconds_count{pid=~"$pid"}[5m])
) by (pid) * 1000  # Convert to ms

# Network egress latency (Common Probe)
avg(
  loxilb_agent_network_latency_p95_ms{pid=~"$pid"}
) by (pid)
```

**Grafana Panel Config**:
```json
{
  "type": "timeseries",
  "title": "Request Latency Breakdown (ms)",
  "options": {
    "stacking": {
      "mode": "normal"
    },
    "legend": {
      "displayMode": "table",
      "placement": "bottom",
      "calcs": ["mean", "max"]
    }
  },
  "targets": [
    {
      "expr": "avg(loxilb_agent_network_latency_p50_ms{pid=~\"$pid\"}) by (pid)",
      "legendFormat": "Network Ingress"
    },
    {
      "expr": "avg(loxilb_agent_vllm_prefill_latency_ms{pid=~\"$pid\"}) by (pid)",
      "legendFormat": "Prefill"
    },
    {
      "expr": "avg(loxilb_agent_vllm_decode_latency_ms{pid=~\"$pid\"}) by (pid)",
      "legendFormat": "Decode"
    }
  ]
}
```

#### 5.1.2 Latency Percentiles Comparison

**Goal**: Compare P50/P95/P99 latencies to identify tail latency issues.

```promql
# P50 latency
histogram_quantile(0.50, 
  rate(loxilb_agent_request_latency_ms_bucket{pid=~"$pid"}[5m])
) by (pid)

# P95 latency
histogram_quantile(0.95, 
  rate(loxilb_agent_request_latency_ms_bucket{pid=~"$pid"}[5m])
) by (pid)

# P99 latency
histogram_quantile(0.99, 
  rate(loxilb_agent_request_latency_ms_bucket{pid=~"$pid"}[5m])
) by (pid)

# P99/P50 ratio (tail latency multiplier)
(
  histogram_quantile(0.99, 
    rate(loxilb_agent_request_latency_ms_bucket{pid=~"$pid"}[5m])
  )
  /
  histogram_quantile(0.50, 
    rate(loxilb_agent_request_latency_ms_bucket{pid=~"$pid"}[5m])
  )
) by (pid)
```

**Interpretation**:
- P99/P50 ratio < 2: Excellent consistency
- P99/P50 ratio 2-5: Good, minor tail latency
- P99/P50 ratio > 5: Poor, investigate stragglers

#### 5.1.3 Bottleneck Phase Identification

**Goal**: Automatically identify which phase is the bottleneck.

```promql
# Compute phase percentages
(
  sum(rate(loxilb_agent_vllm_prefill_latency_ms[5m])) by (pid)
  /
  sum(rate(loxilb_agent_request_latency_ms_sum[5m])) by (pid)
) * 100  # Prefill percentage

(
  sum(rate(loxilb_agent_vllm_decode_latency_ms[5m])) by (pid)
  /
  sum(rate(loxilb_agent_request_latency_ms_sum[5m])) by (pid)
) * 100  # Decode percentage

# Top bottleneck phase (using max_over_time)
max_over_time(
  (
    label_replace(
      loxilb_agent_vllm_decode_latency_ms{pid=~"$pid"},
      "phase", "decode", "", ""
    ) > 0
  )[5m:] or
  (
    label_replace(
      loxilb_agent_vllm_prefill_latency_ms{pid=~"$pid"},
      "phase", "prefill", "", ""
    ) > 0
  )[5m:]
) by (pid, phase)
```

---

### 5.2 Memory Leak Detection & Analysis

#### 5.2.1 Net CUDA Memory Trend

**Goal**: Detect memory leaks by tracking net allocated memory over time.

```promql
# Net CUDA memory (allocated - freed)
(
  loxilb_agent_cuda_memory_allocated_bytes{pid=~"$pid"}
  -
  loxilb_agent_cuda_memory_freed_bytes{pid=~"$pid"}
) by (pid, device_id)

# Net memory growth rate (bytes per minute)
rate(
  (
    loxilb_agent_cuda_memory_allocated_bytes{pid=~"$pid"}
    -
    loxilb_agent_cuda_memory_freed_bytes{pid=~"$pid"}
  )[5m:]
) by (pid, device_id) * 60

# Alert threshold (>100MB net memory for >1 hour)
(
  loxilb_agent_cuda_memory_allocated_bytes{pid=~"$pid"}
  -
  loxilb_agent_cuda_memory_freed_bytes{pid=~"$pid"}
) > 104857600  # 100MB in bytes
```

**Grafana Panel Config**:
```json
{
  "type": "timeseries",
  "title": "CUDA Memory Leak Detection",
  "options": {
    "thresholds": {
      "mode": "absolute",
      "steps": [
        {"value": null, "color": "green"},
        {"value": 104857600, "color": "yellow"},
        {"value": 1073741824, "color": "red"}
      ]
    }
  },
  "targets": [
    {
      "expr": "(loxilb_agent_cuda_memory_allocated_bytes{pid=~\"$pid\"} - loxilb_agent_cuda_memory_freed_bytes{pid=~\"$pid\"}) by (pid, device_id)",
      "legendFormat": "Net Memory - PID {{pid}} Device {{device_id}}"
    }
  ]
}
```

#### 5.2.2 Allocation vs Free Rate Comparison

**Goal**: Compare allocation and free rates to identify imbalance.

```promql
# Allocation rate (operations/sec)
rate(loxilb_agent_cuda_memory_allocations_total{pid=~"$pid"}[5m]) by (pid, device_id)

# Free rate (operations/sec)
rate(loxilb_agent_cuda_memory_frees_total{pid=~"$pid"}[5m]) by (pid, device_id)

# Imbalance ratio (should be close to 1.0)
(
  rate(loxilb_agent_cuda_memory_allocations_total{pid=~"$pid"}[5m])
  /
  rate(loxilb_agent_cuda_memory_frees_total{pid=~"$pid"}[5m])
) by (pid, device_id)

# Leaked allocation count estimate
(
  loxilb_agent_cuda_memory_allocations_total{pid=~"$pid"}
  -
  loxilb_agent_cuda_memory_frees_total{pid=~"$pid"}
) by (pid, device_id)
```

**Interpretation**:
- Ratio = 1.0: Healthy (all allocs eventually freed)
- Ratio > 1.1: Warning (10%+ more allocs than frees)
- Ratio > 1.5: Critical (likely memory leak)

#### 5.2.3 Memory Usage by Request State

**Goal**: Correlate memory usage with incomplete requests (from vLLM).

```promql
# Incomplete requests (still in flight)
(
  loxilb_agent_vllm_requests_total{pid=~"$pid"}
  -
  loxilb_agent_vllm_requests_completed_total{pid=~"$pid"}
) by (pid)

# Net memory per incomplete request
(
  (
    loxilb_agent_cuda_memory_allocated_bytes{pid=~"$pid"}
    -
    loxilb_agent_cuda_memory_freed_bytes{pid=~"$pid"}
  )
  /
  (
    loxilb_agent_vllm_requests_total{pid=~"$pid"}
    -
    loxilb_agent_vllm_requests_completed_total{pid=~"$pid"}
  )
) by (pid)
```

---

### 5.3 GPU Utilization & Efficiency Analysis

#### 5.3.1 GPU Utilization Over Time

**Goal**: Track GPU kernel execution time vs wall clock time.

```promql
# GPU utilization percentage
(
  rate(loxilb_agent_cuda_kernel_duration_seconds_sum{pid=~"$pid"}[5m])
  /
  rate(loxilb_agent_process_wall_clock_seconds[5m])
) * 100 by (pid, device_id)

# Alternative: Using kernel launch count
rate(loxilb_agent_cuda_kernel_launches_total{pid=~"$pid"}[5m]) by (pid, device_id)

# Average kernel duration
(
  rate(loxilb_agent_cuda_kernel_duration_seconds_sum{pid=~"$pid"}[5m])
  /
  rate(loxilb_agent_cuda_kernel_launches_total{pid=~"$pid"}[5m])
) by (pid, device_id) * 1000  # Convert to ms
```

#### 5.3.2 GPU Idle Time Analysis

**Goal**: Identify periods when GPU is idle and correlate with framework activity.

```promql
# GPU idle percentage (inverse of utilization)
(
  100 - 
  (
    rate(loxilb_agent_cuda_kernel_duration_seconds_sum{pid=~"$pid"}[5m])
    /
    rate(loxilb_agent_process_wall_clock_seconds[5m])
  ) * 100
) by (pid, device_id)

# Correlation with batch formation time
avg(loxilb_agent_vllm_batch_formation_duration_ms{pid=~"$pid"}) by (pid)

# Correlation with scheduling overhead
avg(loxilb_agent_vllm_scheduling_duration_ms{pid=~"$pid"}) by (pid)
```

#### 5.3.3 Throughput Efficiency (Tokens/sec per GPU)

**Goal**: Measure inference throughput efficiency.

```promql
# Tokens per second
rate(loxilb_agent_vllm_tokens_generated_total{pid=~"$pid"}[5m]) by (pid)

# Tokens per second per GPU
(
  rate(loxilb_agent_vllm_tokens_generated_total{pid=~"$pid"}[5m])
  /
  count(loxilb_agent_cuda_device_info{pid=~"$pid"}) by (pid)
) by (pid)

# GPU efficiency: tokens/sec per % GPU utilization
(
  rate(loxilb_agent_vllm_tokens_generated_total{pid=~"$pid"}[5m])
  /
  (
    rate(loxilb_agent_cuda_kernel_duration_seconds_sum{pid=~"$pid"}[5m])
    /
    rate(loxilb_agent_process_wall_clock_seconds[5m])
  ) * 100
) by (pid)
```

---

### 5.4 Network Impact & Correlation

#### 5.4.1 Network Latency Contribution

**Goal**: Measure network's contribution to E2E latency.

```promql
# Average network RTT
avg(loxilb_agent_network_rtt_avg_ms{pid=~"$pid"}) by (pid)

# Network latency as % of E2E latency
(
  avg(loxilb_agent_network_latency_p50_ms{pid=~"$pid"}) by (pid)
  /
  avg(
    rate(loxilb_agent_request_latency_ms_sum{pid=~"$pid"}[5m])
    /
    rate(loxilb_agent_request_latency_ms_count{pid=~"$pid"}[5m])
  ) by (pid)
) * 100

# Network throughput vs request rate correlation
rate(loxilb_agent_network_throughput_bytes{pid=~"$pid",direction="rx"}[5m]) by (pid)
/
rate(loxilb_agent_vllm_requests_total{pid=~"$pid"}[5m]) by (pid)
# Result: Average bytes per request
```

#### 5.4.2 Network Health Indicators

**Goal**: Detect network-related performance degradation.

```promql
# Retransmission rate (should be <0.1%)
(
  rate(loxilb_agent_network_retransmissions_total{pid=~"$pid"}[5m])
  /
  rate(loxilb_agent_network_throughput_packets{pid=~"$pid"}[5m])
) * 100 by (pid)

# Connection churn rate (connects + disconnects per minute)
(
  rate(loxilb_agent_network_connections_established_total{pid=~"$pid"}[5m])
  +
  rate(loxilb_agent_network_connections_closed_total{pid=~"$pid"}[5m])
) * 60 by (pid)

# Average connection lifetime
(
  loxilb_agent_network_connections_closed_total{pid=~"$pid"}
  /
  rate(loxilb_agent_network_connections_established_total{pid=~"$pid"}[5m])
) by (pid)
```

---

### 5.5 Cross-Layer Correlation Queries

#### 5.5.1 Compute vs I/O Time Ratio

**Goal**: Determine if workload is compute-bound or I/O-bound.

```promql
# Total compute time (GPU kernels)
sum(
  rate(loxilb_agent_cuda_kernel_duration_seconds_sum{pid=~"$pid"}[5m])
) by (pid)

# Total I/O time (memcpy + network)
sum(
  rate(loxilb_agent_cuda_memcpy_duration_seconds_sum{pid=~"$pid"}[5m])
  +
  rate(loxilb_agent_network_io_duration_seconds_sum{pid=~"$pid"}[5m])
) by (pid)

# Compute/IO ratio (>5.0 = compute-bound, <2.0 = I/O-bound)
(
  sum(rate(loxilb_agent_cuda_kernel_duration_seconds_sum{pid=~"$pid"}[5m])) by (pid)
  /
  sum(rate(loxilb_agent_cuda_memcpy_duration_seconds_sum{pid=~"$pid"}[5m])) by (pid)
)
```

#### 5.5.2 Request Lifecycle Completeness

**Goal**: Track requests through all lifecycle stages to detect stalls.

```promql
# Requests arrived (from vLLM)
rate(loxilb_agent_vllm_requests_arrive_total{pid=~"$pid"}[5m]) by (pid)

# Requests prefilled (from vLLM)
rate(loxilb_agent_vllm_prefill_completed_total{pid=~"$pid"}[5m]) by (pid)

# Requests decoded (from vLLM)
rate(loxilb_agent_vllm_decode_completed_total{pid=~"$pid"}[5m]) by (pid)

# Requests completed (from vLLM)
rate(loxilb_agent_vllm_requests_completed_total{pid=~"$pid"}[5m]) by (pid)

# Stage conversion rates
(
  rate(loxilb_agent_vllm_prefill_completed_total{pid=~"$pid"}[5m])
  /
  rate(loxilb_agent_vllm_requests_arrive_total{pid=~"$pid"}[5m])
) * 100 by (pid)  # % of arrived requests that start prefill
```

#### 5.5.3 Multi-Layer Event Rate Correlation

**Goal**: Visualize event flow across all layers.

```promql
# Network events (Common Probe)
rate(loxilb_agent_common_probe_events_total{category="network",pid=~"$pid"}[5m]) by (pid)

# vLLM framework events
rate(loxilb_agent_vllm_marker_events_total{pid=~"$pid"}[5m]) by (pid)

# CUDA API events
rate(loxilb_agent_cuda_trace_events_total{pid=~"$pid"}[5m]) by (pid)

# Total event rate
sum(
  rate(loxilb_agent_common_probe_events_total{pid=~"$pid"}[5m])
  +
  rate(loxilb_agent_vllm_marker_events_total{pid=~"$pid"}[5m])
  +
  rate(loxilb_agent_cuda_trace_events_total{pid=~"$pid"}[5m])
) by (pid)
```

---

### 5.6 Advanced Analysis Queries

#### 5.6.1 Batch Efficiency Analysis

**Goal**: Measure batch processing efficiency.

```promql
# Average batch size
avg(loxilb_agent_vllm_batch_size{pid=~"$pid"}) by (pid)

# Tokens per batch
(
  rate(loxilb_agent_vllm_tokens_generated_total{pid=~"$pid"}[5m])
  /
  rate(loxilb_agent_vllm_batches_processed_total{pid=~"$pid"}[5m])
) by (pid)

# Batch utilization (actual vs max batch size)
(
  avg(loxilb_agent_vllm_batch_size{pid=~"$pid"}) by (pid)
  /
  loxilb_agent_vllm_max_batch_size{pid=~"$pid"}
) * 100 by (pid)

# Batch formation wait time
avg(loxilb_agent_vllm_batch_formation_duration_ms{pid=~"$pid"}) by (pid)
```

#### 5.6.2 Cache Hit Rate & Performance

**Goal**: Analyze KV cache effectiveness.

```promql
# Cache hit rate
(
  rate(loxilb_agent_vllm_cache_hits_total{pid=~"$pid"}[5m])
  /
  (
    rate(loxilb_agent_vllm_cache_hits_total{pid=~"$pid"}[5m])
    +
    rate(loxilb_agent_vllm_cache_misses_total{pid=~"$pid"}[5m])
  )
) * 100 by (pid)

# Cache-related latency savings
(
  avg(loxilb_agent_vllm_prefill_latency_ms{cache_hit="false",pid=~"$pid"}) by (pid)
  -
  avg(loxilb_agent_vllm_prefill_latency_ms{cache_hit="true",pid=~"$pid"}) by (pid)
)

# Cache memory usage
loxilb_agent_vllm_cache_memory_usage_bytes{pid=~"$pid"} by (pid)
```

#### 5.6.3 Cost-Performance Analysis

**Goal**: Calculate inference cost metrics.

```promql
# Tokens per second (throughput)
rate(loxilb_agent_vllm_tokens_generated_total{pid=~"$pid"}[5m]) by (pid)

# GPU utilization (efficiency)
(
  rate(loxilb_agent_cuda_kernel_duration_seconds_sum{pid=~"$pid"}[5m])
  /
  rate(loxilb_agent_process_wall_clock_seconds[5m])
) * 100 by (pid, device_id)

# Cost efficiency: tokens/sec per % GPU utilization
(
  rate(loxilb_agent_vllm_tokens_generated_total{pid=~"$pid"}[5m])
  /
  (
    rate(loxilb_agent_cuda_kernel_duration_seconds_sum{pid=~"$pid"}[5m])
    /
    rate(loxilb_agent_process_wall_clock_seconds[5m])
  )
)

# Estimated cost (assuming $2/hour GPU, 3600 seconds/hour)
(
  2 / 3600  # $/second
  /
  rate(loxilb_agent_vllm_tokens_generated_total{pid=~"$pid"}[1h])  # tokens/sec
) * 1000  # $/1000 tokens
```

---

### 5.7 Query Templates for REST API

**Format**: `/api/v1/query?pid={pid}&metric={metric_name}&range={time_range}`

```yaml
query_templates:
  # Latency breakdown
  - name: "latency_breakdown"
    query: |
      {
        "network_ingress": "avg(loxilb_agent_network_latency_p50_ms{pid=\"{{.PID}}\"}) by (pid)",
        "prefill": "avg(loxilb_agent_vllm_prefill_latency_ms{pid=\"{{.PID}}\"}) by (pid)",
        "decode": "avg(loxilb_agent_vllm_decode_latency_ms{pid=\"{{.PID}}\"}) by (pid)",
        "cuda_kernel": "avg(rate(loxilb_agent_cuda_kernel_duration_seconds_sum{pid=\"{{.PID}}\"}[5m]) / rate(loxilb_agent_cuda_kernel_duration_seconds_count{pid=\"{{.PID}}\"}[5m])) by (pid) * 1000"
      }
  
  # Memory leak detection
  - name: "memory_leak"
    query: |
      (
        loxilb_agent_cuda_memory_allocated_bytes{pid=\"{{.PID}}\"}
        -
        loxilb_agent_cuda_memory_freed_bytes{pid=\"{{.PID}}\"}
      ) by (pid, device_id)
  
  # GPU utilization
  - name: "gpu_utilization"
    query: |
      (
        rate(loxilb_agent_cuda_kernel_duration_seconds_sum{pid=\"{{.PID}}\"}[{{.Range}}])
        /
        rate(loxilb_agent_process_wall_clock_seconds[{{.Range}}])
      ) * 100 by (pid, device_id)
```

---

## 6. Debugging Workflow

This section provides step-by-step debugging workflows for common AI workload performance issues, using both Prometheus queries and REST API analysis endpoints.

---

### 6.1 Scenario: High P99 Latency Investigation

**Problem Statement**: P99 latency has increased from 200ms to 500ms. Need to identify root cause.

#### Step 1: Identify Affected Time Window

**Query Prometheus** to find when latency increased:

```bash
# Check P99 latency trend over last 6 hours
curl -G 'http://localhost:9090/api/v1/query_range' \
  --data-urlencode 'query=histogram_quantile(0.99, rate(loxilb_agent_request_latency_ms_bucket{pid="12345"}[5m]))' \
  --data-urlencode 'start='$(date -u -d '6 hours ago' +%s) \
  --data-urlencode 'end='$(date -u +%s) \
  --data-urlencode 'step=60'
```

**Expected Output**:
```json
{
  "status": "success",
  "data": {
    "resultType": "matrix",
    "result": [
      {
        "metric": {"pid": "12345"},
        "values": [
          [1675900000, "198.5"],
          [1675900060, "205.2"],
          ...
          [1675920000, "495.8"],  // <-- Spike started here (14:00:00)
          [1675920060, "502.3"]
        ]
      }
    ]
  }
}
```

**Action**: Latency spike started at 14:00:00. Narrow down to this time window.

---

#### Step 2: Perform Latency Breakdown Analysis

**Use REST API** to get detailed breakdown for a representative request:

```bash
# First, get a list of recent requests from Prometheus
curl -G 'http://localhost:9090/api/v1/query' \
  --data-urlencode 'query=loxilb_agent_vllm_request_id_high{pid="12345",timestamp>1675920000}' \
  | jq '.data.result[] | {req_high: .metric.request_id_high, req_low: .metric.request_id_low}'

# Output:
# {"req_high": "0xabcd1234", "req_low": "0x5678ef00"}

# Now get detailed breakdown via REST API
curl 'http://localhost:11112/api/v1/analyze/latency?pid=12345&request_id_high=0xabcd1234&request_id_low=0x5678ef00'
```

**Expected Response**:
```json
{
  "request_id": "0xabcd1234-5678ef00",
  "pid": 12345,
  "breakdown": {
    "network_ingress_ms": 1.2,
    "network_egress_ms": 1.8,
    "network_rtt_ms": 0.018,
    "framework_queue_ms": 5.5,
    "batch_formation_ms": 42.0,      // <-- SPIKE! (was 8ms before)
    "prefill_ms": 45.0,
    "decode_ms": 380.0,
    "decode_per_token_ms": 18.1,
    "cuda_memcpy_h2d_ms": 2.5,
    "cuda_memcpy_d2h_ms": 1.2,
    "cuda_kernel_ms": 405.0,
    "cuda_sync_ms": 0.8,
    "scheduler_wait_ms": 8.5,
    "context_switches": 12,
    "page_faults": 0,
    "e2e_total_ms": 502.3,
    "compute_ms": 405.0,
    "overhead_ms": 97.3,
    "bottleneck_phase": "batch_formation",
    "bottleneck_pct": 8.4,
    "recommendation": "Batch formation taking 42ms (was ~8ms). Check if max_batch_size or batch_timeout changed."
  }
}
```

**Root Cause Identified**: Batch formation latency increased 5x (8ms → 42ms).

---

#### Step 3: Drill Down to Batch Formation

**Query vLLM-specific metrics**:

```bash
# Check batch size trend
curl -G 'http://localhost:9090/api/v1/query_range' \
  --data-urlencode 'query=avg(loxilb_agent_vllm_batch_size{pid="12345"}) by (pid)' \
  --data-urlencode 'start=1675920000' \
  --data-urlencode 'end='$(date -u +%s) \
  --data-urlencode 'step=60'

# Check batch formation duration
curl -G 'http://localhost:9090/api/v1/query_range' \
  --data-urlencode 'query=avg(loxilb_agent_vllm_batch_formation_duration_ms{pid="12345"}) by (pid)' \
  --data-urlencode 'start=1675920000' \
  --data-urlencode 'end='$(date -u +%s) \
  --data-urlencode 'step=60'

# Check queue depth (waiting requests)
curl -G 'http://localhost:9090/api/v1/query' \
  --data-urlencode 'query=(loxilb_agent_vllm_requests_total{pid="12345"} - loxilb_agent_vllm_requests_completed_total{pid="12345"})'
```

**Expected Findings**:
```json
{
  "avg_batch_size": 4.2,        // Was 8 before (batch size decreased!)
  "batch_formation_ms": 42.0,   // Increased 5x
  "queue_depth": 25              // High queue depth
}
```

**Analysis**: Batch size dropped from 8 to 4, causing more frequent batches and longer formation wait times.

---

#### Step 4: Check vLLM Configuration

**Verify vLLM configuration changes**:

```bash
# SSH into vLLM server
ssh gpu.loxilb.io

# Check vLLM launch parameters
ps aux | grep vllm | grep max-batch-size

# Output:
# python -m vllm.entrypoints.api_server --model llama-2-7b --max-batch-size 4  # <-- Changed from 8!
```

**Root Cause Confirmed**: Someone changed `--max-batch-size` from 8 to 4, causing smaller batches and longer queue wait times.

**Resolution**: Restore `--max-batch-size 8` and restart vLLM.

---

#### Step 5: Validate Fix

**After restoring batch size, verify metrics return to normal**:

```bash
# Wait 5 minutes for metrics to stabilize
sleep 300

# Check P99 latency
curl -G 'http://localhost:9090/api/v1/query' \
  --data-urlencode 'query=histogram_quantile(0.99, rate(loxilb_agent_request_latency_ms_bucket{pid="12345"}[5m]))'

# Expected: ~200ms (back to baseline)

# Check batch formation latency
curl -G 'http://localhost:9090/api/v1/query' \
  --data-urlencode 'query=avg(loxilb_agent_vllm_batch_formation_duration_ms{pid="12345"})'

# Expected: ~8ms (back to baseline)
```

**Incident Closed**: Latency restored to baseline after configuration fix.

---

### 6.2 Scenario: Memory Leak Detection & Remediation

**Problem Statement**: Process memory usage growing continuously, suspect GPU memory leak.

#### Step 1: Detect Leak via REST API

```bash
curl 'http://localhost:11112/api/v1/analyze/memory?pid=12345'
```

**Response**:
```json
{
  "pid": 12345,
  "timestamp": "2026-02-09T14:30:00Z",
  "total_leaked_bytes": 268435456,  // 256MB
  "leak_count": 12,
  "severity": "WARNING",
  "action": "Monitor closely - leak trend forming",
  "leaks": [
    {
      "address": "0x7f8a4000000",
      "size_bytes": 16777216,      // 16MB
      "alloc_time": "2026-02-09T12:15:30Z",
      "age": "2h15m",
      "device_id": 0,
      "request_id": "0xabcd1234-5678ef00",
      "suspected_cause": "Incomplete request (preempted or errored)"
    },
    {
      "address": "0x7f8a5000000",
      "size_bytes": 33554432,      // 32MB
      "alloc_time": "2026-02-09T12:45:10Z",
      "age": "1h45m",
      "device_id": 0,
      "request_id": "0xef123456-abcd7890",
      "suspected_cause": "Incomplete request (preempted or errored)"
    }
    // ... 10 more leaks
  ]
}
```

**Analysis**: 12 leaked allocations totaling 256MB, all tied to incomplete requests.

---

#### Step 2: Correlate with vLLM Request State

**Check if incomplete requests exist**:

```bash
# Query incomplete request count
curl -G 'http://localhost:9090/api/v1/query' \
  --data-urlencode 'query=(loxilb_agent_vllm_requests_total{pid="12345"} - loxilb_agent_vllm_requests_completed_total{pid="12345"})'

# Output: 3 incomplete requests

# Check preemption rate
curl -G 'http://localhost:9090/api/v1/query' \
  --data-urlencode 'query=rate(loxilb_agent_vllm_requests_preempted_total{pid="12345"}[1h])'

# Output: 0.008 preemptions/sec (high!)
```

**Finding**: High preemption rate suggests requests are being preempted but memory not cleaned up.

---

#### Step 3: Inspect Leaked Request Details

**Get timeline for a leaked request**:

```bash
curl 'http://localhost:11112/api/v1/analyze/latency?pid=12345&request_id_high=0xabcd1234&request_id_low=0x5678ef00'
```

**Response**:
```json
{
  "request_id": "0xabcd1234-5678ef00",
  "pid": 12345,
  "error": "request not complete yet",
  "state": {
    "arrived": true,
    "prefill_started": true,
    "prefill_completed": false,  // <-- Stuck in prefill!
    "decode_started": false,
    "completed": false,
    "preempted": true,
    "has_error": false
  },
  "timestamps": {
    "arrive_time": "2026-02-09T12:15:28Z",
    "prefill_start": "2026-02-09T12:15:30Z",
    "preempt_time": "2026-02-09T12:15:35Z"  // Preempted after 5 seconds
  }
}
```

**Root Cause**: Requests are being preempted during prefill, but CUDA memory allocated during prefill is not freed.

---

#### Step 4: Identify Code Path Issue

**Check vLLM code for cleanup logic**:

```bash
# SSH into vLLM server
ssh gpu.loxilb.io

# Search for preemption handler
cd /path/to/vllm
grep -r "def _preempt" --include="*.py"

# Output:
# vllm/core/scheduler.py:    def _preempt_request(self, request):
```

**Inspect preemption code**:
```python
# vllm/core/scheduler.py

def _preempt_request(self, request):
    """Preempt a request to free resources."""
    # Mark as preempted
    request.status = RequestStatus.PREEMPTED
    
    # BUG: No CUDA memory cleanup!
    # Missing: self._free_cuda_buffers(request)
    
    return request
```

**Bug Found**: Preemption handler doesn't free CUDA buffers.

---

#### Step 5: Apply Fix

**Add cleanup code**:
```python
def _preempt_request(self, request):
    """Preempt a request to free resources."""
    # Mark as preempted
    request.status = RequestStatus.PREEMPTED
    
    # FIX: Free CUDA memory
    if request.cuda_buffers:
        for buffer in request.cuda_buffers:
            torch.cuda.empty_cache()  # Or proper buffer.free()
        request.cuda_buffers.clear()
    
    return request
```

**Deploy fix and restart vLLM**.

---

#### Step 6: Validate Fix

**Monitor net memory trend after fix**:

```bash
# Check net memory growth rate (should approach 0)
curl -G 'http://localhost:9090/api/v1/query' \
  --data-urlencode 'query=rate((loxilb_agent_cuda_memory_allocated_bytes{pid="12345"} - loxilb_agent_cuda_memory_freed_bytes{pid="12345"})[30m:])'

# Expected: ~0 bytes/sec (no more leaks)

# Check allocation/free balance
curl -G 'http://localhost:9090/api/v1/query' \
  --data-urlencode 'query=(rate(loxilb_agent_cuda_memory_allocations_total{pid="12345"}[5m]) / rate(loxilb_agent_cuda_memory_frees_total{pid="12345"}[5m]))'

# Expected: ~1.0 (balanced)
```

**Incident Resolved**: Memory leak fixed, allocation/free balanced.

---

### 6.3 Scenario: GPU Under-Utilization Analysis

**Problem Statement**: GPU utilization is only 65% instead of target 85%+.

#### Step 1: Measure GPU Utilization

**Query REST API**:

```bash
curl 'http://localhost:11112/api/v1/analyze/gpu?pid=12345'
```

**Response**:
```json
{
  "pid": 12345,
  "timestamp": "2026-02-09T15:00:00Z",
  "utilization": 64.8,
  "total_active_ns": 8130000000000,  // 2h 15m 30s
  "wall_clock_ns": 12540000000000,   // 3h 29m
  "kernels_launched": 24567,
  "is_under_utilized": true,
  "recommendation": "GPU utilization is 64.8% (target: 85.0%). Analyze idle periods to identify bottlenecks.",
  "idle_periods": [
    {
      "start_ns": 1675923456789000000,
      "end_ns": 1675923456914000000,
      "duration_ms": 125.0,
      "reason": "Waiting for batch formation"
    },
    {
      "start_ns": 1675923459820000000,
      "end_ns": 1675923459918000000,
      "duration_ms": 98.0,
      "reason": "Scheduler overhead"
    },
    {
      "start_ns": 1675923462100000000,
      "end_ns": 1675923462187000000,
      "duration_ms": 87.0,
      "reason": "KV cache allocation"
    }
    // ... 7 more
  ]
}
```

**Analysis**: Top 3 idle reasons:
1. Batch formation: 125ms
2. Scheduler overhead: 98ms
3. Cache allocation: 87ms

---

#### Step 2: Analyze Batch Formation Delays

**Query batch metrics**:

```bash
# Average batch size
curl -G 'http://localhost:9090/api/v1/query' \
  --data-urlencode 'query=avg(loxilb_agent_vllm_batch_size{pid="12345"})'

# Output: 4.2 (low!)

# Batch timeout setting
curl -G 'http://localhost:9090/api/v1/query' \
  --data-urlencode 'query=loxilb_agent_vllm_batch_timeout_ms{pid="12345"}'

# Output: 100ms (high timeout = long waits)

# Batch formation duration
curl -G 'http://localhost:9090/api/v1/query' \
  --data-urlencode 'query=avg(loxilb_agent_vllm_batch_formation_duration_ms{pid="12345"})'

# Output: 85ms (close to timeout, waiting for more requests)
```

**Finding**: Batch timeout is 100ms, but average batch size is only 4.2. System is waiting too long to fill batches.

---

#### Step 3: Optimize Batch Configuration

**Recommendation**: Reduce batch timeout to 20ms to reduce idle waits.

**Apply change**:
```bash
# Update vLLM config
# Old: --batch-timeout 100
# New: --batch-timeout 20

# Restart vLLM
systemctl restart vllm-server
```

---

#### Step 4: Validate Improvement

**After 10 minutes, check GPU utilization**:

```bash
curl 'http://localhost:11112/api/v1/analyze/gpu?pid=12345'
```

**Response**:
```json
{
  "utilization": 82.5,  // Improved from 64.8%!
  "is_under_utilized": false,
  "recommendation": "GPU utilization is healthy at 82.5%.",
  "idle_periods": [
    {
      "duration_ms": 25.0,  // Reduced from 125ms
      "reason": "Waiting for batch formation"
    }
  ]
}
```

**Result**: GPU utilization improved from 65% to 82% by reducing batch timeout.

---

### 6.4 Scenario: Network Bottleneck Investigation

**Problem Statement**: Suspect network latency is impacting inference performance.

#### Step 1: Assess Network Impact

**Query REST API**:

```bash
curl 'http://localhost:11112/api/v1/analyze/network?pid=12345'
```

**Response**:
```json
{
  "pid": 12345,
  "timestamp": "2026-02-09T16:00:00Z",
  "network_time_pct": 2.8,
  "compute_time_pct": 89.5,
  "avg_rtt_ms": 0.018,
  "active_connections": 12,
  "requests_analyzed": 1543,
  "is_bottleneck": false,
  "recommendation": "Network impact is minimal (2.8%). Workload is compute-bound as expected."
}
```

**Conclusion**: Network is NOT a bottleneck (only 2.8% of E2E latency).

---

#### Step 2: Verify Network Health

**Check network metrics**:

```bash
# Retransmission rate
curl -G 'http://localhost:9090/api/v1/query' \
  --data-urlencode 'query=rate(loxilb_agent_network_retransmissions_total{pid="12345"}[5m]) / rate(loxilb_agent_network_throughput_packets{pid="12345"}[5m]) * 100'

# Output: 0.01% (excellent, <0.1% threshold)

# Average RTT
curl -G 'http://localhost:9090/api/v1/query' \
  --data-urlencode 'query=avg(loxilb_agent_network_rtt_avg_ms{pid="12345"})'

# Output: 0.018ms (18μs, excellent)

# Bandwidth utilization
curl -G 'http://localhost:9090/api/v1/query' \
  --data-urlencode 'query=rate(loxilb_agent_network_throughput_bytes{pid="12345"}[5m]) * 8 / 1000000000'

# Output: 1.2 Gbps (out of 10 Gbps link = 12% utilization, plenty of headroom)
```

**Conclusion**: Network is healthy. Focus optimization efforts on GPU compute.

---

### 6.5 Scenario: Tail Latency Analysis (P99 vs P50)

**Problem Statement**: P99 latency is 5x higher than P50 (250ms vs 50ms).

#### Step 1: Measure Tail Latency Ratio

**Query percentiles**:

```bash
# P50
curl -G 'http://localhost:9090/api/v1/query' \
  --data-urlencode 'query=histogram_quantile(0.50, rate(loxilb_agent_request_latency_ms_bucket{pid="12345"}[5m]))'
# Output: 48.5ms

# P95
curl -G 'http://localhost:9090/api/v1/query' \
  --data-urlencode 'query=histogram_quantile(0.95, rate(loxilb_agent_request_latency_ms_bucket{pid="12345"}[5m]))'
# Output: 125.3ms

# P99
curl -G 'http://localhost:9090/api/v1/query' \
  --data-urlencode 'query=histogram_quantile(0.99, rate(loxilb_agent_request_latency_ms_bucket{pid="12345"}[5m]))'
# Output: 245.8ms

# P99/P50 ratio
echo "scale=2; 245.8 / 48.5" | bc
# Output: 5.07 (Poor! Should be <2.0)
```

**Analysis**: High tail latency indicates some requests are experiencing 5x slower processing.

---

#### Step 2: Identify Tail Latency Causes

**Check for correlation with request characteristics**:

```bash
# Average latency by prompt length
curl -G 'http://localhost:9090/api/v1/query' \
  --data-urlencode 'query=avg(loxilb_agent_vllm_request_latency_ms{pid="12345"}) by (prompt_length_bucket)'

# Output:
# {prompt_length_bucket="0-100"}: 45ms
# {prompt_length_bucket="100-500"}: 52ms
# {prompt_length_bucket="500-1000"}: 89ms
# {prompt_length_bucket="1000+"}: 235ms  // <-- Tail latency source!

# Check long prompt frequency
curl -G 'http://localhost:9090/api/v1/query' \
  --data-urlencode 'query=rate(loxilb_agent_vllm_requests_total{pid="12345",prompt_length_bucket="1000+"}[5m])'

# Output: 0.05 requests/sec (5% of total = matches P95-P99 range)
```

**Root Cause**: Requests with >1000 token prompts take 235ms (5x longer), and they represent ~5% of requests (matching tail latency).

---

#### Step 3: Implement Mitigation

**Option 1: Separate queue for long prompts**
```python
# vLLM config change
--max-prompt-length-short 1000 \
--max-prompt-length-long 4096 \
--queue-strategy="separate"  # Route long prompts to separate queue
```

**Option 2: Prompt compression**
```python
# Enable prompt caching for long prompts
--enable-prompt-cache \
--prompt-cache-threshold 500
```

---

#### Step 4: Validate Improvement

**After applying mitigation, recheck tail latency**:

```bash
# P99
curl -G 'http://localhost:9090/api/v1/query' \
  --data-urlencode 'query=histogram_quantile(0.99, rate(loxilb_agent_request_latency_ms_bucket{pid="12345"}[5m]))'

# Output: 95.2ms (improved from 245.8ms!)

# P99/P50 ratio
echo "scale=2; 95.2 / 48.5" | bc
# Output: 1.96 (Good! <2.0 threshold)
```

**Result**: Tail latency improved by 60% through prompt caching.

---

### 6.6 Common Debugging Commands Reference

#### Quick Health Check

```bash
#!/bin/bash
# health_check.sh - Quick AI workload health assessment

PID=${1:-12345}

echo "=== AI Workload Health Check (PID: $PID) ==="
echo

# E2E Latency
echo "1. E2E Latency:"
echo -n "   P50: "
curl -s -G 'http://localhost:9090/api/v1/query' \
  --data-urlencode "query=histogram_quantile(0.50, rate(loxilb_agent_request_latency_ms_bucket{pid=\"$PID\"}[5m]))" \
  | jq -r '.data.result[0].value[1]' | xargs printf "%.2fms\n"

echo -n "   P99: "
curl -s -G 'http://localhost:9090/api/v1/query' \
  --data-urlencode "query=histogram_quantile(0.99, rate(loxilb_agent_request_latency_ms_bucket{pid=\"$PID\"}[5m]))" \
  | jq -r '.data.result[0].value[1]' | xargs printf "%.2fms\n"

# GPU Utilization
echo
echo "2. GPU Utilization:"
curl -s "http://localhost:11112/api/v1/analyze/gpu?pid=$PID" \
  | jq -r '"   GPU: \(.utilization)% (\(.recommendation | split(".")[0]))"'

# Memory Leak Check
echo
echo "3. Memory Leak Status:"
curl -s "http://localhost:11112/api/v1/analyze/memory?pid=$PID" \
  | jq -r '"   \(.severity): \(.total_leaked_bytes / 1048576 | floor)MB leaked (\(.leak_count) allocations)"'

# Network Health
echo
echo "4. Network Health:"
echo -n "   RTT: "
curl -s -G 'http://localhost:9090/api/v1/query' \
  --data-urlencode "query=avg(loxilb_agent_network_rtt_avg_ms{pid=\"$PID\"})" \
  | jq -r '.data.result[0].value[1]' | xargs printf "%.3fms\n"

echo -n "   Retransmit Rate: "
curl -s -G 'http://localhost:9090/api/v1/query' \
  --data-urlencode "query=rate(loxilb_agent_network_retransmissions_total{pid=\"$PID\"}[5m]) / rate(loxilb_agent_network_throughput_packets{pid=\"$PID\"}[5m]) * 100" \
  | jq -r '.data.result[0].value[1]' | xargs printf "%.3f%%\n"

echo
echo "=== Health Check Complete ==="
```

#### Deep Dive Analysis

```bash
#!/bin/bash
# deep_dive.sh - Comprehensive analysis script

PID=${1:-12345}
REQ_HIGH=${2:-"0xabcd1234"}
REQ_LOW=${3:-"0x5678ef00"}

echo "=== Deep Dive Analysis ==="
echo

# Full latency breakdown
echo "1. Latency Breakdown:"
curl -s "http://localhost:11112/api/v1/analyze/latency?pid=$PID&request_id_high=$REQ_HIGH&request_id_low=$REQ_LOW" \
  | jq '.breakdown | to_entries[] | "\(.key): \(.value)"'

echo
echo "2. Network Analysis:"
curl -s "http://localhost:11112/api/v1/analyze/network?pid=$PID" \
  | jq '{network_pct: .network_time_pct, compute_pct: .compute_time_pct, bottleneck: .is_bottleneck}'

echo
echo "3. GPU Analysis:"
curl -s "http://localhost:11112/api/v1/analyze/gpu?pid=$PID" \
  | jq '{utilization: .utilization, kernels: .kernels_launched, idle_periods: (.idle_periods | length)}'

echo
echo "=== Analysis Complete ==="
```

---

## 7. References

### Internal Documentation
- [PHASE1_2_COMPLETION_STATUS.md](./COMMON_PROBE/PHASE1_2_COMPLETION_STATUS.md) - Common Probe implementation
- [VLLM_MONITORING_IMPLEMENTATION_DEEPDIVE.md](./VLLM_PROBE/VLLM_MONITORING_IMPLEMENTATION_DEEPDIVE.md) - vLLM instrumentation
- [00_IMPLEMENTATION_OVERVIEW.md](./CUDA_PROBE/00_IMPLEMENTATION_OVERVIEW.md) - CUDA probe architecture
- [AI_FRAMEWORK_INSTRUMENTATION_GUIDE.md](./AI_FRAMEWORK_INSTRUMENTATION_GUIDE.md) - General framework guide

### Code References
- **Common Probe**: `pkg/commonmon/` (monitor.go, collectors.go, metrics.go)
- **vLLM Probe**: `pkg/aimon/vllm/` (vllm_marker_monitor.go)
- **CUDA Probe**: `pkg/gpumon/` (cuda_uprobe.go)
- **Correlator**: `pkg/aimon/common/event_correlator.go`
- **eBPF Programs**: `gpu-ebpf/programs/` (network_kprobe.bpf.c, vllm_marker_uprobe.bpf.c)

### External Resources
- [OpenTelemetry Specification](https://opentelemetry.io/docs/specs/otel/) - Distributed tracing standards
- [eBPF Ring Buffer](https://nakryiko.com/posts/bpf-ringbuf/) - Ring buffer usage patterns
- [Prometheus Best Practices](https://prometheus.io/docs/practices/) - Metrics design

---

**End of Document**
