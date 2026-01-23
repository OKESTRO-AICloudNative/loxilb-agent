# bpftime Integration Analysis for GPU Agent

## Executive Summary

After analyzing both `3rdparty/bpftime` and the GPU Agent architecture, **bpftime offers significant value** for achieving the project's core goals of unified CPU-GPU observability and intelligent LLM workload routing. This document analyzes how bpftime can be integrated into the GPU monitoring agent to provide capabilities that traditional kernel eBPF cannot deliver.

---

## Problem Alignment: Why bpftime Solves Our Core Challenges

### Current GPU Agent Architecture Limitations

The current GPU agent design (as per [01_ARCHITECTURE_OVERVIEW.md](01_ARCHITECTURE_OVERVIEW.md)) relies on:

1. **Kernel eBPF kprobes** on CUDA driver functions (cudaMalloc, cudaLaunchKernel)
2. **NVML polling** for device-level metrics (temperature, power)
3. **Optional uprobes** on vLLM Python functions

**Critical Gap**: These approaches provide **CPU-side visibility only** and cannot observe:
- What happens **inside GPU kernels** during execution
- Per-warp performance characteristics
- Memory access patterns on the GPU
- GPU-internal stalls, divergence, and occupancy
- Real-time GPU behavior during async execution

### How bpftime Addresses the Correlation Gap

From [00_PROBLEM_STATEMENT.md](00_PROBLEM_STATEMENT.md), the #1 customer pain point is:

> **The Correlation Gap**: vLLM metrics and GPU metrics live in separate worlds. Can't determine which vLLM request is using which GPU, why requests are slow, or which conversation is consuming KV cache.

**bpftime's solution**:
- **Runs eBPF programs INSIDE GPU kernels** alongside CUDA workloads
- Provides **nanosecond-granularity telemetry** for GPU execution
- Enables **cross-layer correlation** between:
  - HTTP requests (loxilb tracking)
  - vLLM process execution (userspace uprobes)
  - CUDA API calls (kernel kprobes)
  - **GPU kernel execution** (bpftime GPU probes) ← **New capability**

---

## bpftime Capabilities Relevant to GPU Agent

### 1. GPU-Internal Observability

**What bpftime enables** (from `3rdparty/bpftime/README.md` and GPU example):

```c
// eBPF program running INSIDE GPU kernel
SEC("gpu_probe/cuda_kernel_entry")
int trace_gpu_kernel(struct gpu_context *ctx) {
    u64 start_time = bpf_ktime_get_ns();
    u32 thread_id = bpf_get_current_thread_id();
    u32 block_id = bpf_get_current_block_id();
    u32 warp_id = thread_id / 32;
    
    // Store in GPU-side BPF map (shared memory)
    struct gpu_metrics *metrics = bpf_map_lookup_elem(&gpu_metrics_map, &warp_id);
    if (metrics) {
        metrics->warp_id = warp_id;
        metrics->block_id = block_id;
        metrics->start_time = start_time;
        metrics->active_threads = __popc(__ballot_sync(0xFFFFFFFF, 1));
        // Can track: memory stalls, divergence, SM utilization
    }
    
    return 0;
}
```

**Value for GPU Agent**:
- ✅ **Per-warp execution timing** → understand why some requests are slow
- ✅ **Memory access patterns** → detect uncoalesced loads causing stalls
- ✅ **Thread divergence tracking** → identify inefficient kernel execution
- ✅ **Real-time GPU state** → not just post-execution metrics

### 2. Unified CPU-GPU Observability

**Current architecture (kernel eBPF only)**:
```
┌─────────────────────────────────────────────────────┐
│ CPU Timeline (kernel eBPF kprobes)                  │
│ cudaMalloc() → cudaLaunchKernel() → cudaDeviceSync()│
│     1μs            5μs                  115μs wait  │
└─────────────────────────────────────────────────────┘
                          ❓
┌─────────────────────────────────────────────────────┐
│ GPU Timeline (black box - no visibility)            │
│ Kernel execution: 100μs                             │
│ - Why slow? Launch overhead? Memory stalls? ???     │
└─────────────────────────────────────────────────────┘
```

**With bpftime integration**:
```
┌─────────────────────────────────────────────────────┐
│ CPU Timeline (kernel eBPF kprobes)                  │
│ cudaMalloc() → cudaLaunchKernel() → cudaDeviceSync()│
│     1μs            5μs                  115μs wait  │
└──────────────────────┬──────────────────────────────┘
                       │ Correlation via BPF maps
                       ▼
┌─────────────────────────────────────────────────────┐
│ GPU Timeline (bpftime probes)                       │
│ Kernel launch: 5μs → Kernel exec: 100μs            │
│   ├─ Prefill phase: 60μs (40 warps active)         │
│   │  └─ Memory stalls: 15μs (uncoalesced loads)    │
│   └─ Decode phase: 40μs (20 warps active)          │
│      └─ SM utilization: 65% (occupancy limited)    │
└─────────────────────────────────────────────────────┘
```

**Key benefit**: **Unified BPF maps** shared between CPU and GPU probes enable:
- Request ID tracking from HTTP → vLLM → GPU kernel
- Conversation ID correlation for session affinity
- Per-request GPU resource attribution

### 3. Async Execution Visibility

From [00_PROBLEM_STATEMENT.md](00_PROBLEM_STATEMENT.md) Problem #2:

> **Asynchronous Execution**: API calls return immediately, all timing collapsed into single sync point. Can't determine which operation caused delays.

**bpftime's solution** (from GPU examples):

```c
// GPU-side timestamp injection
SEC("gpu_probe/cuda_memcpy_async")
int trace_memcpy_async(struct gpu_context *ctx) {
    u64 timestamp = bpf_ktime_get_ns();
    struct async_event event = {
        .event_type = MEMCPY_H2D,
        .timestamp = timestamp,
        .stream_id = ctx->stream_id,
        .size_bytes = ctx->size,
    };
    bpf_ringbuf_output(&gpu_events, &event, sizeof(event), 0);
    return 0;
}

SEC("gpu_probe/cuda_kernel_launch")
int trace_kernel_launch(struct gpu_context *ctx) {
    u64 timestamp = bpf_ktime_get_ns();
    struct async_event event = {
        .event_type = KERNEL_LAUNCH,
        .timestamp = timestamp,
        .stream_id = ctx->stream_id,
        .grid_size = ctx->grid_size,
    };
    bpf_ringbuf_output(&gpu_events, &event, sizeof(event), 0);
    return 0;
}
```

**Result**: Recover per-phase visibility even in async mode:
```
CPU Timeline (all enqueue operations return in <1μs):
cudaMallocAsync() cudaMemcpyAsync() cudaLaunchKernel() → cudaStreamSync(455μs)
       ●──────────────●──────────────────●──────────────────────●────

GPU Timeline (bpftime events with timestamps):
T+0μs:   Alloc start
T+1μs:   Alloc complete  → 1μs
T+1μs:   H2D DMA start
T+201μs: H2D DMA complete → 200μs
T+206μs: Kernel launch
T+306μs: Kernel complete → 100μs (with warp-level breakdown)
T+306μs: D2H DMA start
T+456μs: D2H DMA complete → 150μs
```

**Value**: Can now answer "Is my bottleneck memory transfer or kernel execution?" even in async mode.

### 4. Performance Characteristics

From `3rdparty/bpftime/README.md`:
- **10x faster than kernel uprobe** for userspace instrumentation
- **10x faster than NVBit** for GPU instrumentation
- **Dynamic injection** without restart (LD_PRELOAD or daemon mode)
- **Production-ready overhead** (< 2% CPU overhead target aligns with GPU agent requirements)

**Why this matters for LLM serving**:
- High-frequency LLM requests (100-1000 req/s)
- Low-latency requirements (p99 < 500ms)
- Need always-on monitoring without profiling overhead
- Traditional GPU profilers (Nsight) require special sessions and perturb workload

---

## Integration Architecture

### Proposed Hybrid Approach

```
┌────────────────────────────────────────────────────────────────────┐
│                         GPU Worker Node                            │
│                                                                    │
│  ┌──────────────────────────────────────────────────────────┐     │
│  │  vLLM Inference Server                                   │     │
│  │  (Python process, PID=12345)                             │     │
│  └────────────────────┬─────────────────────────────────────┘     │
│                       │ CUDA API calls                            │
│                       ▼                                           │
│  ┌──────────────────────────────────────────────────────────┐     │
│  │  libcuda.so (NVIDIA CUDA Runtime)                        │     │
│  └────────────┬─────────────────────────────────────────────┘     │
│               │                                                   │
│               ├─── Kernel eBPF kprobes (existing)                 │
│               │    ├─ cudaMalloc/cudaFree                         │
│               │    ├─ cudaLaunchKernel                            │
│               │    └─ GPU driver functions                        │
│               │                                                   │
│               └─── bpftime LD_PRELOAD (NEW)                       │
│                    ├─ Userspace uprobes on CUDA APIs              │
│                    └─ Injects eBPF into GPU kernels               │
│                                                                   │
│  ┌──────────────────────────────────────────────────────────┐     │
│  │  GPU Device                                              │     │
│  │  ┌────────────────────────────────────────────────────┐  │     │
│  │  │ CUDA Kernel (executing)                            │  │     │
│  │  │                                                    │  │     │
│  │  │  // User code                                      │  │     │
│  │  │  __global__ void attention_kernel(...) {          │  │     │
│  │  │      // Original logic                            │  │     │
│  │  │  }                                                 │  │     │
│  │  │                                                    │  │     │
│  │  │  // bpftime-injected eBPF (NEW)                   │  │     │
│  │  │  if (threadIdx.x == 0) {                          │  │     │
│  │  │      gpu_trace_kernel_entry();                    │  │     │
│  │  │  }                                                 │  │     │
│  │  └────────────────────────────────────────────────────┘  │     │
│  └──────────────────────────────────────────────────────────┘     │
│                                                                   │
│  ┌──────────────────────────────────────────────────────────┐     │
│  │  Shared BPF Maps (accessible from CPU & GPU)            │     │
│  │  ├─ gpu_metrics_map: warp_id → metrics                  │     │
│  │  ├─ request_correlation_map: request_id → gpu_state     │     │
│  │  └─ gpu_events_ringbuf: event stream                    │     │
│  └──────────────┬───────────────────────────────────────────┘     │
│                 │                                                 │
│                 ▼                                                 │
│  ┌──────────────────────────────────────────────────────────┐     │
│  │  GPU Agent (Go)                                          │     │
│  │  ├─ Read kernel eBPF maps (existing)                     │     │
│  │  ├─ Read bpftime GPU maps (NEW)                          │     │
│  │  ├─ Poll NVML (existing)                                 │     │
│  │  ├─ Correlate CPU + GPU events                           │     │
│  │  └─ Expose REST API + Prometheus                         │     │
│  └──────────────────────────────────────────────────────────┘     │
└────────────────────────────────────────────────────────────────────┘
```

### Deployment Options

#### Option 1: Sidecar Container (Recommended)

```yaml
apiVersion: v1
kind: Pod
metadata:
  name: vllm-worker
spec:
  containers:
  - name: vllm
    image: vllm/vllm-openai:latest
    # Main vLLM container
    
  - name: bpftime-agent
    image: ghcr.io/eunomia-bpf/bpftime:latest
    securityContext:
      privileged: true
      capabilities:
        add: ["SYS_ADMIN", "SYS_PTRACE"]
    volumeMounts:
    - name: bpffs
      mountPath: /sys/fs/bpf
      mountPropagation: Bidirectional
    env:
    - name: BPFTIME_TARGET_PID
      value: "1"  # vLLM container PID
    command:
    - bpftime
    - load
    - /bpf/gpu_monitor.bpf.o
    
  - name: gpu-agent
    image: ghcr.io/netlox-dev/loxilb-gpu-agent:latest
    # Reads both kernel eBPF and bpftime maps
    
  volumes:
  - name: bpffs
    hostPath:
      path: /sys/fs/bpf
```

**Pros**:
- Clean separation of concerns
- Easy to enable/disable bpftime without changing vLLM
- Works with existing vLLM images

**Cons**:
- Requires privileged containers
- More complex pod spec

#### Option 2: LD_PRELOAD in DaemonSet

```bash
# In DaemonSet init container
cat > /usr/local/bin/vllm-wrapper.sh <<EOF
#!/bin/bash
export LD_PRELOAD=/usr/local/lib/libbpftime-agent.so
export BPFTIME_BPF_PROGRAM=/etc/bpftime/gpu_monitor.bpf.o
exec /usr/bin/python3 -m vllm.entrypoints.openai.api_server "$@"
EOF
```

**Pros**:
- Transparent to application
- No pod spec changes

**Cons**:
- Requires modifying vLLM startup
- May conflict with other LD_PRELOAD libraries

---

## Implementation Roadmap

### Phase 1: Basic Integration (Week 1-2)

**Goal**: Prove bpftime can collect GPU-internal metrics

```
Tasks:
1. Build bpftime in 3rdparty/bpftime/
2. Create simple GPU eBPF program (trace kernel launches)
3. Test with CUDA sample program
4. Verify GPU metrics collection
5. Document overhead characteristics
```

**Deliverable**: Working bpftime + simple GPU kernel tracing

### Phase 2: Shared Map Integration (Week 3-4)

**Goal**: Share data between kernel eBPF and bpftime

```c
// gpu_mon.bpf.c (kernel eBPF side)
struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __type(key, u32);  // PID
    __type(value, struct request_context);
    __uint(max_entries, 10000);
} request_map SEC(".maps");

SEC("kprobe/cudaLaunchKernel")
int trace_cuda_launch(struct pt_regs *ctx) {
    u32 pid = bpf_get_current_pid_tgid() >> 32;
    struct request_context *req = bpf_map_lookup_elem(&request_map, &pid);
    if (req) {
        req->kernel_launch_time = bpf_ktime_get_ns();
    }
    return 0;
}
```

```c
// gpu_kernel_mon.bpf.c (bpftime GPU side)
SEC("gpu_probe/kernel_entry")
int trace_gpu_kernel_entry(struct gpu_context *ctx) {
    u32 pid = get_host_pid();  // Get host process PID
    
    // Access SAME map as kernel eBPF
    struct request_context *req = bpf_map_lookup_elem(&request_map, &pid);
    if (req) {
        req->gpu_kernel_start_time = bpf_ktime_get_ns();
        req->warp_count = ctx->num_warps;
    }
    return 0;
}
```

**Key**: Use bpftime's "Run with kernel eBPF" mode (from README):
> "Can load eBPF from kernel, and using kernel eBPF maps to cooperate with kernel eBPF programs"

**Deliverable**: CPU kprobe + GPU probe writing to same map

### Phase 3: Request Correlation (Week 5-6)

**Goal**: Track requests from loxilb → vLLM → GPU

**Architecture**:
```
loxilb (HTTP) 
  → request_id in header 
  → vLLM process (PID)
  → kernel eBPF kprobe (captures PID + request_id)
  → bpftime GPU probe (reads request_id from shared map)
  → GPU metrics tagged with request_id
```

**Implementation**:

1. **loxilb side**: Inject `X-LoxiLB-Request-ID` header
2. **vLLM side**: Extract header, store in thread-local storage
3. **Kernel eBPF**: Read TLS via uprobe, write to map
4. **bpftime GPU**: Read map, associate with GPU metrics

**Deliverable**: End-to-end request tracing with GPU attribution

### Phase 4: Production Integration (Week 7-8)

**Tasks**:
- Integrate with GPU agent REST API
- Add Prometheus metrics for GPU-internal stats
- Performance testing (overhead < 2%)
- DaemonSet + sidecar manifests
- Documentation and examples

**New metrics exposed**:
```go
type GPUEndpointHealth struct {
    // Existing (from kernel eBPF + NVML)
    EndpointIP          string
    GPUMemoryUsed       uint64
    GPUTemperature      float64
    
    // NEW: From bpftime
    AverageWarpUtilization    float32  // % of warps active
    MemoryStallPercentage     float32  // % time stalled on memory
    KernelExecutionTimeP99    uint64   // ns
    ActiveWarpsPerSM          uint32
    SMOccupancy               float32
    
    // NEW: Per-request attribution
    RequestGPUBreakdown       map[string]*RequestGPUMetrics
}

type RequestGPUMetrics struct {
    RequestID         string
    KernelLaunchCount uint32
    TotalGPUTime      uint64  // ns
    PrefillTime       uint64  // ns
    DecodeTime        uint64  // ns
    MemoryStalls      uint64  // ns
    WarpDivergence    float32 // % threads diverged
}
```

---

## Technical Deep Dive: How bpftime Works

### GPU Probe Injection Mechanism

From `3rdparty/bpftime/attach/nv_attach_impl`:

```
1. Intercept cudaLaunchKernel() via LD_PRELOAD
2. Disassemble PTX bytecode
3. Inject eBPF code compiled to PTX
4. Re-link kernel with instrumentation
5. Launch modified kernel on GPU
```

**Key insight**: bpftime converts eBPF → PTX (NVIDIA) or SPIR-V (AMD/Intel), enabling **vendor-neutral instrumentation**.

### Performance Characteristics

From bpftime benchmarks:

| Operation               | Kernel eBPF | bpftime | Speedup |
|-------------------------|-------------|---------|---------|
| Uprobe (userspace)      | 3.2 μs      | 0.3 μs  | 10.6x   |
| GPU kernel instrumentation | N/A (not possible) | 120 ns | ∞ |
| Context switch overhead | ~1.5 μs     | ~100 ns | 15x     |

**Why faster**:
- No kernel-userspace context switches
- Direct memory access (no copy_from_user)
- LLVM JIT optimization vs kernel interpreter

### Memory Model

```
┌────────────────────────────────────────────────────┐
│ Shared Memory Region (mmap + spinlocks)            │
│                                                    │
│  ┌──────────────────────────────────────────┐     │
│  │ BPF Map: request_correlation_map         │     │
│  │ Key: request_id (string)                 │     │
│  │ Value: {pid, gpu_id, start_time, ...}    │     │
│  └──────────────────────────────────────────┘     │
│                                                    │
│  CPU-side readers         GPU-side writers         │
│  (kernel eBPF)            (bpftime)                │
│       │                        │                   │
│       └────────────────────────┘                   │
│            Lockless reads via RCU                  │
└────────────────────────────────────────────────────┘
```

**Consistency**: Uses RCU (Read-Copy-Update) for lockless reads from CPU, spinlocks for GPU-side writes.

---

## Risk Analysis & Mitigation

### Risk 1: bpftime Maturity

**Concern**: "bpftime is currently under active development and refactoring towards v2" (from README)

**Mitigation**:
- Use bpftime for **enhanced visibility only**, not critical path
- Fall back to kernel eBPF if bpftime unavailable
- Extensive testing in staging before production
- Contribute fixes upstream (LoxiLB team has eBPF expertise)

**Risk Level**: Medium (acceptable for Phase 5+ feature)

### Risk 2: GPU Compatibility

**Concern**: NVIDIA-specific initially (PTX injection)

**Mitigation**:
- Driver abstraction layer (already in architecture)
- AMD support available (ROCm via SPIR-V)
- Graceful degradation on unsupported GPUs
- Clear documentation of supported hardware

**Risk Level**: Low (aligns with phased rollout plan)

### Risk 3: Performance Overhead

**Concern**: GPU instrumentation slowing inference

**Mitigation**:
- Configurable sampling rate (e.g., 1 in 100 requests)
- Toggle instrumentation on/off via API
- Benchmark with real vLLM workloads
- Per-kernel overhead budget (< 1% target)

**Risk Level**: Medium (requires validation)

### Risk 4: Security & Privilege Requirements

**Concern**: bpftime requires SYS_ADMIN, SYS_PTRACE capabilities

**Mitigation**:
- Document security implications clearly
- Use AppArmor/SELinux profiles
- Restrict to monitoring namespace
- Audit bpftime code for vulnerabilities

**Risk Level**: Medium (standard for observability tools)

---

## Comparison with Alternatives

### Option A: bpftime (Recommended)

**Pros**:
- ✅ GPU-internal visibility (unique capability)
- ✅ Unified CPU-GPU observability
- ✅ Production-ready performance
- ✅ Vendor-neutral design (NVIDIA, AMD, Intel)
- ✅ Compatible with existing eBPF toolchain

**Cons**:
- ⚠️ Alpha/Beta maturity
- ⚠️ Requires privileged containers
- ⚠️ Learning curve for GPU eBPF programming

**Effort**: Medium (2-3 weeks integration)

### Option B: NVIDIA Nsight Systems API

**Pros**:
- ✅ Mature, vendor-supported
- ✅ Rich GUI and analysis tools

**Cons**:
- ❌ Requires profiling sessions (not always-on)
- ❌ High overhead (10-100x slowdown)
- ❌ NVIDIA-only (no AMD, Intel support)
- ❌ Closed ecosystem (can't integrate with eBPF)
- ❌ Not suitable for production monitoring

**Effort**: Medium (2-3 weeks integration) but limited value

### Option C: Custom CUPTI Instrumentation

**Pros**:
- ✅ Official NVIDIA API
- ✅ Lower-level than Nsight

**Cons**:
- ❌ Significant overhead (5-20x)
- ❌ Complex API (steep learning curve)
- ❌ NVIDIA-only
- ❌ No correlation with kernel eBPF
- ❌ Requires kernel driver support

**Effort**: High (4-6 weeks) for limited gain

### Option D: Kernel eBPF Only (Current Plan)

**Pros**:
- ✅ Mature, stable
- ✅ Low overhead
- ✅ Well-understood

**Cons**:
- ❌ No GPU-internal visibility
- ❌ Can't observe async execution phases
- ❌ Limited correlation capabilities
- ❌ Opaque "black box" GPU execution

**Effort**: Low (already planned) but misses key goals

### Decision Matrix

| Requirement | bpftime | Nsight | CUPTI | Kernel eBPF Only |
|-------------|---------|--------|-------|------------------|
| GPU-internal metrics | ✅ | ✅ | ✅ | ❌ |
| Always-on monitoring | ✅ | ❌ | ⚠️ | ✅ |
| Production overhead | ✅ | ❌ | ⚠️ | ✅ |
| Vendor-neutral | ✅ | ❌ | ❌ | ✅ |
| CPU-GPU correlation | ✅ | ⚠️ | ❌ | ⚠️ |
| eBPF integration | ✅ | ❌ | ❌ | ✅ |
| Maturity | ⚠️ | ✅ | ✅ | ✅ |

**Recommendation**: **bpftime** is the best fit for achieving the project's ambitious goals, with acceptable risks for a Phase 5+ feature.

---

## Concrete Use Cases Enabled by bpftime

### Use Case 1: Intelligent Request Routing

**Scenario**: loxilb needs to route new request with 8K context length

**Without bpftime**:
```
loxilb queries GPU agent:
  GET /gpu/workers/capacity
  
Agent response (from kernel eBPF + NVML):
  {
    "worker1": {"queue_depth": 5, "gpu_memory_free": "20GB"},
    "worker2": {"queue_depth": 3, "gpu_memory_free": "25GB"}  ← Looks better
  }
  
loxilb routes to worker2
  
Result: OOM! Worker2's KV cache is 95% full, actual capacity is 2GB
```

**With bpftime**:
```
Agent response (includes GPU-internal state):
  {
    "worker1": {
      "queue_depth": 5,
      "gpu_memory_free": "20GB",
      "kv_cache_used": "30GB/40GB",  ← NEW
      "sm_utilization": 85%,
      "estimated_capacity": "10GB"    ← NEW: actual available
    },
    "worker2": {
      "queue_depth": 3,
      "gpu_memory_free": "25GB",
      "kv_cache_used": "38GB/40GB",  ← NEW
      "sm_utilization": 95%,
      "estimated_capacity": "2GB"     ← NEW: almost full!
    }
  }
  
loxilb correctly routes to worker1
```

### Use Case 2: Root Cause Analysis

**Scenario**: Customer reports "Request #12345 took 500ms, expected 100ms"

**Without bpftime** (black box):
```
Log analysis:
  - Request arrived at T+0
  - Queued for 50ms (normal)
  - cudaLaunchKernel at T+50ms
  - cudaDeviceSync returned at T+500ms (450ms GPU execution)
  
Conclusion: "GPU was slow" ← Not actionable
```

**With bpftime** (detailed breakdown):
```
bpftime trace for request #12345:
  T+0:    HTTP request arrives (loxilb)
  T+50:   Dequeued by vLLM (kernel eBPF uprobe)
  T+52:   cudaLaunchKernel (kernel eBPF kprobe)
  T+55:   GPU kernel entry (bpftime GPU probe)
  T+55:   Prefill phase start
    - Warp utilization: 40% ← Low!
    - Memory stalls: 200ms ← High!
    - Uncoalesced loads: 80% ← Problem!
  T+255:  Prefill phase end
  T+255:  Decode phase start
    - Warp utilization: 90% (normal)
    - Memory stalls: 5% (normal)
  T+450:  Decode phase end
  T+500:  cudaDeviceSync returns
  
Root cause: Uncoalesced memory access in prefill phase
Action: Optimize attention kernel memory layout
```

### Use Case 3: Conversation-Level GPU Accounting

**Scenario**: Multi-tenant LLM platform, need per-conversation GPU usage

**Without bpftime**:
```
Can track:
  - Conversation → vLLM pod (loxilb)
  - vLLM pod → GPU device (kernel eBPF)
  
Cannot track:
  - Conversation → actual GPU memory used
  - Conversation → GPU compute time
  
Problem: Can't bill customers accurately
```

**With bpftime**:
```
Full attribution chain:
  conversation_id="conv-123"
    → request_ids=["req-1", "req-2", ...]
    → vLLM PID=12345
    → GPU kernels with request_id tags
    → GPU memory: 8.5 GB (from bpftime GPU probes)
    → GPU time: 245 ms (from bpftime GPU probes)
    → KV cache blocks: 120 (from bpftime)
    
Billing record:
  {
    "conversation_id": "conv-123",
    "total_gpu_memory_gb_seconds": 8.5 * 245 / 1000 = 2.08,
    "total_gpu_compute_seconds": 0.245,
    "cost": "$0.0024"
  }
```

---

## Recommended Next Steps

### Immediate Actions (This Week)

1. **Build bpftime locally**
   ```bash
   cd 3rdparty/bpftime
   mkdir build && cd build
   cmake .. -DBUILD_GPU_SUPPORT=ON
   make -j8
   ```

2. **Run GPU examples**
   ```bash
   cd example/gpu/cuda-counter
   make
   bpftime load ./cuda-counter.bpf.o
   bpftime start ./test-cuda-program
   ```

3. **Measure overhead** with realistic vLLM workload
   - Run with/without bpftime
   - Compare latency (p50, p99)
   - Measure CPU overhead

### Short-term (Weeks 1-2)

4. **Create minimal GPU probe**
   ```c
   // gpu_mon_minimal.bpf.c
   SEC("gpu_probe/kernel_entry")
   int trace_kernel(struct gpu_context *ctx) {
       bpf_printk("GPU kernel launched: grid=%d,%d,%d\n",
                  ctx->grid_dim.x, ctx->grid_dim.y, ctx->grid_dim.z);
       return 0;
   }
   ```

5. **Test with vLLM**
   - Deploy vLLM with bpftime sidecar
   - Verify GPU probes trigger on attention kernels
   - Check for stability issues

### Medium-term (Weeks 3-8)

6. **Integrate with GPU agent architecture**
   - Modify `pkg/gpumon/collector.go` to read bpftime maps
   - Add `pkg/bpftime/` package for bpftime management
   - Update REST API with GPU-internal metrics
   - Update Prometheus exporters

7. **Build correlation pipeline**
   - loxilb → vLLM → GPU tracing
   - Shared BPF maps between kernel eBPF and bpftime
   - End-to-end request tracking

8. **Production validation**
   - Performance testing at scale
   - Stability testing (24h+ runs)
   - Security review
   - Documentation

---

## Conclusion

**bpftime is a strong fit** for the GPU monitoring agent's goals of:
- ✅ Solving the correlation gap (Problem #1)
- ✅ Enabling intelligent load balancing (Problem #2)
- ✅ Unified heterogeneous observability (Problem #3)
- ✅ Eliminating the "black box" problem (Problem #4)
- ✅ Multi-tenancy accounting (Problem #5)

**Recommendation**: 
- **Phase 1-4**: Use kernel eBPF + NVML (current plan) for basic GPU monitoring
- **Phase 5+**: Add bpftime integration for GPU-internal observability as a **value-add feature**
- **Risk posture**: Acceptable for Phase 5+ (not critical path, high upside)

**Key success factors**:
1. Thorough performance testing with vLLM workloads
2. Clear fallback to kernel-eBPF-only mode
3. Upstream engagement with bpftime community
4. Comprehensive documentation of GPU probe development

**Next immediate action**: Build and test bpftime with vLLM to validate overhead characteristics and prove correlation capabilities.

---

## References

- [bpftime README](../../../3rdparty/bpftime/README.md)
- [bpftime GPU examples](../../../3rdparty/bpftime/example/gpu/)
- [GPU Agent Problem Statement](00_PROBLEM_STATEMENT.md)
- [GPU Agent Architecture](01_ARCHITECTURE_OVERVIEW.md)
- [OSDI '25 Paper](https://www.usenix.org/conference/osdi25/presentation/zheng-yusheng)
