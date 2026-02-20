# End-to-End NVIDIA Triton Workload Analysis & Correlation Architecture

## Document Information

| Field | Value |
|-------|-------|
| Version | 1.0.0 |
| Status | Design & Analysis |
| Author | LoxiLB Team |
| Date | 2026-02-19 |
| Audience | Platform Engineers, SRE, AI/ML Ops |
| Related | [vLLM E2E Analysis](AI_WORKLOAD_E2E_ANALYSIS.md), [Triton Instrumentation Plan](TRITON_PROBE/TRITON_PRODUCTION_INSTRUMENTATION_PLAN.md) |

---

## Executive Summary

This document describes how the loxilb-ebpf-agent monitors **NVIDIA Triton Inference Server** workloads using the same three-layer probe architecture used for vLLM, adapted for Triton's C++ multi-model serving platform. Triton differs fundamentally from vLLM in language (C++ vs Python), request model (callback-based async vs synchronous), and scheduling (per-model schedulers vs single global scheduler).

### Key Differences from vLLM

| Aspect | vLLM | Triton |
|--------|------|--------|
| Language | Python | C++ |
| Marker Library | `libvllm_markers.so` via `LD_PRELOAD` | `libtriton_markers.so` via `dlopen` + weak symbols |
| Scheduler | Single global continuous batching | Per-model (default/dynamic/sequence) |
| Protocols | HTTP only | HTTP + gRPC |
| Request Model | Synchronous iteration | Callback-based async |
| Core Visibility | Full (Python instrumented) | Partial (opaque `libtritonserver.so`) |
| Backends | Single (vLLM engine) | Multi (TensorRT, PyTorch, ONNX, TF, Python) |

### Probe Coverage Matrix

| Layer | Probe Type | Events/sec | Overhead | Correlation Key |
|-------|-----------|------------|----------|-----------------|
| **Tier 1: Common** | Kprobes (network, scheduler) | ~7K | 0.3% CPU | PID + Connection 4-tuple |
| **Tier 2: Triton** | Uprobes (framework markers) | ~500 | <0.1% CPU | PID + Request ID (hash) |
| **Tier 3: CUDA** | Uprobes (CUDA Runtime API) | ~1K | 0.5% CPU | PID + CUDA context |

> **Note**: Triton typically handles more concurrent models than vLLM, leading to higher event rates at the framework layer.

---

## 1. Three-Layer Monitoring Stack for Triton

```
┌─────────────────────────────────────────────────────────────────────────────┐
│ LAYER 1: SYSTEM-LEVEL MONITORING (Common Probe - Tier 1)                    │
│ ──────────────────────────────────────────────────────────────────────────  │
│  Kprobes/Kretprobes on Kernel Functions                                     │
│  ┌─────────────┐  ┌─────────────┐  ┌─────────────┐  ┌─────────────┐         │
│  │  Network    │  │  Scheduler  │  │   Memory    │  │   Thermal   │         │
│  ├─────────────┤  ├─────────────┤  ├─────────────┤  ├─────────────┤         │
│  │tcp_sendmsg  │  │sched_switch │  │mm_page_alloc│  │cpufreq_set  │         │
│  │tcp_recvmsg  │  │sched_wakeup │  │oom_kill     │  │thermal_trip │         │
│  │tcp_close    │  │...          │  │...          │  │...          │         │
│  └──────┬──────┘  └──────┬──────┘  └──────┬──────┘  └──────┬──────┘         │
│         └────────────────┴────────────────┴────────────────┘                │
│                                ↓                                            │
│                BPF Ring Buffer: common_probe_events                         │
│                Correlation Key: {PID, TID, Timestamp}                       │
└─────────────────────────────────────────────────────────────────────────────┘
                                 ↓
┌─────────────────────────────────────────────────────────────────────────────┐
│ LAYER 2: FRAMEWORK-LEVEL MONITORING (Triton Probe)                          │
│ ──────────────────────────────────────────────────────────────────────────  │
│                                                                             │
│  Uprobes on Triton Marker Library (libtriton_markers.so)                    │
│  ┌─────────────┐  ┌─────────────┐  ┌─────────────┐  ┌─────────────┐         │
│  │  Request    │  │   Infer     │  │  Response   │  │   Memory    │         │
│  │  Lifecycle  │  │  Submission │  │  Handling   │  │  Tracking   │         │
│  ├─────────────┤  ├─────────────┤  ├─────────────┤  ├─────────────┤         │
│  │request_     │  │infer_submit │  │request_     │  │memory_alloc │         │
│  │arrive       │  │(model,batch)│  │complete     │  │memory_free  │         │
│  │(HTTP/gRPC)  │  │             │  │(status,lat) │  │             │         │
│  └──────┬──────┘  └──────┬──────┘  └──────┬──────┘  └──────┬──────┘         │
│         └────────────────┴────────────────┴────────────────┘                │
│                                ↓                                            │
│                BPF Ring Buffer: triton_marker_events                        │
│                Correlation Key: {PID, Request ID (hash), Model, Timestamp}  │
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
│  │             │  │Async        │  │             │  │             │         │
│  └──────┬──────┘  └──────┬──────┘  └──────┬──────┘  └──────┬──────┘         │
│         └────────────────┴────────────────┴────────────────┘                │
│                                ↓                                            │
│                BPF Ring Buffer: cuda_trace_events                           │
│                Correlation Key: {PID, CUDA Stream, Device ID, Timestamp}    │
└─────────────────────────────────────────────────────────────────────────────┘
                                 ↓
┌─────────────────────────────────────────────────────────────────────────────┐
│                      USERSPACE CORRELATION ENGINE                           │
│                      (loxilb-ebpf-agent - Go)                               │
│                                                                             │
│  ┌──────────────────────────────────────────────────────────────────────┐   │
│  │                    Multi-Layer Event Correlator                      │   │
│  ├──────────────────────────────────────────────────────────────────────┤   │
│  │  1. PID-based Request Tracking (all Triton threads share PID)        │   │
│  │  2. CUDA Context Linking (PID + Timestamp ±100ms window)             │   │
│  │  3. Network Connection Binding (PID + 4-tuple)                       │   │
│  │  4. Model-Level Attribution (model_name from marker events)          │   │
│  └──────────────────────────────────────────────────────────────────────┘   │
│                                ↓                                            │
│  ┌──────────────────────────────────────────────────────────────────────┐   │
│  │              Prometheus Metrics (Aggregated by PID + Model)          │   │
│  ├──────────────────────────────────────────────────────────────────────┤   │
│  │  loxilb_agent_triton_request_latency_ms{model="resnet50",proto="http"}│  │
│  │  loxilb_agent_triton_infer_count{model="llama2",backend="tensorrt"}  │   │
│  │  loxilb_agent_gpu_utilization{pid="12345",device="0"}                │   │
│  │  loxilb_agent_network_throughput_bytes{pid="12345",direction="rx"}   │   │
│  │  loxilb_agent_cuda_memory_allocated_bytes{pid="12345",device="0"}    │   │
│  └──────────────────────────────────────────────────────────────────────┘   │
└─────────────────────────────────────────────────────────────────────────────┘
```

---

## 2. Triton-Specific Correlation Mechanisms

### 2.1 Marker Library Linkage: Weak Symbols + dlopen

Unlike vLLM which uses `LD_PRELOAD` to inject a Python ctypes-compatible shared library, Triton uses a **C++ weak symbol pattern** that enables graceful degradation:

```cpp
// triton_markers_shim.h (header-only, included in Triton source patches)
#pragma once
#include <dlfcn.h>

// Weak symbols - resolve to NULL if libtriton_markers.so not loaded
extern "C" __attribute__((weak)) void triton_mark_request_arrive(
    uint64_t request_id, const char* model_name, int64_t model_version, uint8_t protocol);

extern "C" __attribute__((weak)) void triton_mark_infer_submit(
    uint64_t request_id, const char* model_name, uint32_t batch_size, uint32_t input_count);

extern "C" __attribute__((weak)) void triton_mark_request_complete(
    uint64_t request_id, const char* model_name, uint32_t status,
    uint64_t compute_start_ns, uint64_t compute_end_ns);

extern "C" __attribute__((weak)) void triton_mark_memory_alloc(
    uint64_t request_id, const char* model_name, uint64_t size_bytes);

extern "C" __attribute__((weak)) void triton_mark_memory_free(
    uint64_t request_id, const char* model_name, uint64_t size_bytes);

// Runtime initialization (called once at Triton startup)
static inline void triton_markers_init() {
    dlopen("libtriton_markers.so", RTLD_LAZY | RTLD_GLOBAL);
    // If dlopen fails, weak symbols remain NULL (no-op)
    // If dlopen succeeds, weak symbols resolve to real implementations
}
```

**Key properties:**
- Same Triton binary works with/without instrumentation
- Zero runtime overhead when library not present (~2ns NULL check per call)
- No CMakeLists.txt modifications required
- The agent's `triton_marker_monitor.go` scans `/proc/<pid>/maps` for `libtriton_markers.so` to attach uprobes

### 2.2 Dual-Protocol Request Tracking

Triton serves both HTTP and gRPC, requiring protocol-aware correlation:

```
HTTP Path:                              gRPC Path:
POST /v2/models/{model}/infer          ModelInfer RPC
       │                                      │
       ▼                                      ▼
HTTPAPIServer::HandleInfer()           InferHandler::Process()
  ├── MARKER: request_arrive              ├── MARKER: request_arrive
  │   (proto=HTTP)                        │   (proto=gRPC)
  ▼                                       ▼
TRITONSERVER_ServerInferAsync()  ←── Same async API
  ├── MARKER: infer_submit
  │
  ▼ (enters opaque libtritonserver.so)
  Per-Model Scheduler ──── [NO VISIBILITY]
  Backend Execution   ──── [NO VISIBILITY]
  │
  ▼
InferResponseComplete() callback
  └── MARKER: request_complete
```

The `protocol` field (0=HTTP, 1=gRPC) is captured in every `request_arrive` marker, enabling per-protocol latency analysis.

### 2.3 Model-Level Attribution

Unlike vLLM (single model), Triton serves multiple models concurrently. Every marker event includes `model_name`, enabling per-model metrics:

```go
// Go correlation key includes model name
type tritonRequestKey struct {
    requestIDHash uint64  // std::hash of Triton request_id string
    pid           uint32
    modelName     string
}
```

### 2.4 Opaque Core Limitation

Triton's core scheduler lives inside `libtritonserver.so`, which is a pre-compiled shared library. This means:

- **Visible**: Request arrive, infer submit, request complete (HTTP/gRPC server code)
- **Not visible**: Internal scheduling decisions, dynamic batching, sequence correlation, backend dispatch

The agent compensates by:
1. Measuring **queuing time** = `infer_submit_ts - request_arrive_ts`
2. Measuring **internal time** = `request_complete_ts - infer_submit_ts` (includes scheduling + backend)
3. Correlating CUDA events within the internal time window to estimate GPU execution time
4. Deriving **scheduling overhead** = internal_time - GPU_execution_time

---

## 3. Triton Request Timeline

### 3.1 Unified Timeline Example

```
Request ID: 0xa1b2c3d4 (hash of "req-001")
PID: 54321 (tritonserver)
Model: resnet50 (TensorRT backend)
Protocol: HTTP

┌─────────────────────────────────────────────────────────────────┐
│ Timeline (ms)                                                   │
├─────────────────────────────────────────────────────────────────┤
│ 0ms    Network: Request arrives (tcp_recvmsg, 2048 bytes)       │
│ 0.5ms  Triton: request_arrive (model=resnet50, proto=HTTP)      │
│ 1ms    Triton: infer_submit (batch=1, inputs=1)                 │
│        ┌──── OPAQUE ZONE (libtritonserver.so) ────┐             │
│        │ Dynamic Batcher waits for batch...        │            │
│        │ Batch formed (size=4)                     │            │
│        │ Dispatched to TensorRT backend            │            │
│        └───────────────────────────────────────────┘            │
│ 5ms    CUDA: cudaMalloc(16MB, device=0)                         │
│ 5.5ms  CUDA: cudaMemcpyAsync(H2D, 2MB, stream=3)                │
│ 6ms    CUDA: cudaLaunchKernel(trt_engine, blocks=128)           │
│ 12ms   CUDA: cudaMemcpyAsync(D2H, 128KB, stream=3)              │
│ 12.5ms CUDA: cudaFree(16MB)                                     │
│ 13ms   Triton: request_complete (status=OK, compute=7ms)        │
│ 13.5ms Network: Response sent (tcp_sendmsg, 512 bytes)          │
│ 14ms   Scheduler: 3 context switches, 0.5ms wait time           │
└─────────────────────────────────────────────────────────────────┘

Computed Metrics:
• E2E Latency:       14ms (network to network)
• Queue Time:        0.5ms (arrive to submit)
• Internal Time:     12ms (submit to complete, includes batch wait)
• GPU Execution:     6ms (CUDA kernel launch to completion)
• Batch Wait:        ~4ms (internal_time - gpu_time - overhead)
• Network Overhead:  1.5ms (0.5ms receive + 1ms send)
• CUDA API Overhead: 1ms (malloc + memcpy + free)
```

### 3.2 Multi-Model Concurrent Timeline

```
PID: 54321 (tritonserver)

Model A (resnet50): ──[arrive]──[submit]──────[CUDA]──────[complete]──
Model B (llama2):   ────[arrive]──[submit]──────────[CUDA]──────────────[complete]──
Model C (bert):     ──────[arrive]──[submit]──[CUDA]──[complete]──

                    0ms   1ms    5ms   10ms   15ms   20ms   25ms   30ms

GPU Device 0:       ███resnet50███           ███bert███
GPU Device 1:                    ██████████llama2██████████

Correlation links CUDA events to the correct model via:
  PID + Timestamp window → overlapping Triton marker events → model_name
```

---

## 4. End-to-End Analysis Use Cases

### 4.1 Request Latency Breakdown

**Question**: Why is inference latency 50ms instead of expected 15ms?

```
Latency Breakdown: Model=resnet50, Protocol=HTTP
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
Phase                  Time (ms)    % of Total
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
Network Ingress        0.5          1.0%
Queue (arrive→submit)  1.0          2.0%
Batch Wait (opaque)    28.0         56.0%  ← BOTTLENECK
GPU Execution          8.0          16.0%
  ├─ CUDA Memcpy       1.5          3.0%
  └─ GPU Kernel        6.5          13.0%
Response Serialize     2.0          4.0%
Network Egress         0.5          1.0%
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
TOTAL E2E Latency      50.0 ms

BOTTLENECK: Batch wait in dynamic batcher (56% of E2E)
  Root Cause: Dynamic batcher timeout too high for current QPS
  Recommendation: Reduce max_queue_delay_microseconds or increase traffic
```

### 4.2 Per-Model GPU Utilization

**Question**: Which models consume the most GPU time?

```
GPU Utilization by Model: PID 54321
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
Model           Backend    GPU Dev  Util%   Reqs/s  Avg Lat(ms)
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
llama2-7b       TensorRT   GPU 0    72%     50      85.2
resnet50        TensorRT   GPU 1    45%     500     8.5
bert-base       PyTorch    GPU 0    15%     200     12.3
whisper-small   ONNX       GPU 1    8%      30      45.6
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

GPU 0: 87% utilized (llama2-7b + bert-base)
GPU 1: 53% utilized (resnet50 + whisper-small)

RECOMMENDATION: GPU 0 near saturation, consider rebalancing llama2-7b
```

### 4.3 Protocol Comparison

**Question**: Is gRPC faster than HTTP for our workload?

```
Protocol Comparison: Model=resnet50
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
Metric                HTTP        gRPC        Delta
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
P50 Latency           8.2ms       6.1ms       -25.6%
P99 Latency           22.5ms      15.8ms      -29.8%
Request Parse         0.8ms       0.2ms       -75.0%
Response Serialize    1.2ms       0.3ms       -75.0%
Network Bytes/req     2048        512         -75.0%
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

CONCLUSION: gRPC is 25-30% faster due to protobuf serialization
  Visible in Triton markers: lower arrive→submit time for gRPC
  Visible in Common Probe: lower bytes/request on network layer
```

### 4.4 Memory Leak Detection (Shared with vLLM)

The CUDA memory leak detection mechanism is identical to vLLM — track `cudaMalloc`/`cudaFree` pairs by PID, identify orphaned allocations. See [vLLM E2E Analysis §3.2](AI_WORKLOAD_E2E_ANALYSIS.md#32-memory-leak-detection) for the implementation details.

The Triton-specific enhancement: correlate leaks with `model_name` from the nearest Triton marker event to identify which model's backend is leaking.

---

## 5. Prometheus Metrics & Queries

### 5.1 Triton-Specific Metrics

```
# Request lifecycle
loxilb_agent_triton_request_total{model, protocol, status}
loxilb_agent_triton_request_latency_ms{model, protocol, quantile}
loxilb_agent_triton_queue_time_ms{model, protocol}
loxilb_agent_triton_internal_time_ms{model}  # submit→complete (includes batch wait)

# Per-model GPU attribution
loxilb_agent_triton_gpu_time_ms{model, device}
loxilb_agent_triton_batch_size{model, quantile}

# Shared (same as vLLM, by PID)
loxilb_agent_cuda_memory_allocated_bytes{pid, device}
loxilb_agent_network_rtt_ms{pid}
loxilb_agent_scheduler_context_switches{pid}
```

### 5.2 Key PromQL Queries

**Per-model request rate:**
```promql
rate(loxilb_agent_triton_request_total{status="OK"}[5m])
```

**P99 latency by model and protocol:**
```promql
histogram_quantile(0.99,
  rate(loxilb_agent_triton_request_latency_ms_bucket[5m])
) by (model, protocol)
```

**Batch wait time as percentage of E2E:**
```promql
loxilb_agent_triton_internal_time_ms{quantile="0.5"}
  - loxilb_agent_triton_gpu_time_ms{quantile="0.5"}
/ loxilb_agent_triton_request_latency_ms{quantile="0.5"} * 100
```

**GPU utilization per model:**
```promql
rate(loxilb_agent_triton_gpu_time_ms_sum[5m])
/ 1000 * 100  # ms→s, then percentage of wall time
```

---

## 6. Kubernetes Deployment

### 6.1 Agent DaemonSet (Shared Infrastructure)

The loxilb-ebpf-agent DaemonSet is identical for Triton and vLLM workloads — it monitors all AI processes on the node. The agent auto-discovers Triton processes by scanning `/proc/<pid>/maps` for `libtriton_markers.so`.

### 6.2 Triton Deployment with Markers

```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: triton-inference-server
spec:
  template:
    spec:
      initContainers:
        # Load marker library via dlopen at startup
        - name: init-markers
          image: busybox
          command: ['sh', '-c', 'ls /opt/loxilb-markers/libtriton_markers.so && echo "Markers available" || echo "No markers"']
          volumeMounts:
            - name: loxilb-markers
              mountPath: /opt/loxilb-markers
      containers:
        - name: triton
          image: nvcr.io/nvidia/tritonserver:24.01-py3
          # No LD_PRELOAD needed! Triton uses dlopen internally
          env:
            - name: LD_LIBRARY_PATH
              value: "/opt/loxilb-markers:$(LD_LIBRARY_PATH)"
          ports:
            - containerPort: 8000  # HTTP
            - containerPort: 8001  # gRPC
            - containerPort: 8002  # Metrics
          resources:
            limits:
              nvidia.com/gpu: "2"
          volumeMounts:
            - name: loxilb-markers
              mountPath: /opt/loxilb-markers
              readOnly: true
            - name: model-repository
              mountPath: /models
      volumes:
        - name: loxilb-markers
          hostPath:
            path: /opt/loxilb-markers  # Shared with agent DaemonSet
            type: DirectoryOrCreate
        - name: model-repository
          persistentVolumeClaim:
            claimName: triton-models
```

**Key difference from vLLM**: No `LD_PRELOAD` is needed. Triton's patched source code calls `dlopen("libtriton_markers.so")` at startup. Adding the markers directory to `LD_LIBRARY_PATH` is sufficient for `dlopen` to find the library.

### 6.3 CUDA Library Discovery

Same as vLLM — the agent scans `/proc/<pid>/maps` to find `libcudart.so` loaded by the Triton process. In Triton's case, CUDA libraries come from:

1. **nvidia-container-runtime injection**: Driver libraries (`libcuda.so`, `libnvidia-ml.so`)
2. **Container image**: The `nvcr.io/nvidia/tritonserver` image includes `libcudart.so` and backend-specific CUDA libraries
3. **TensorRT**: Additional CUDA libraries from the TensorRT backend (`libnvinfer.so`)

---

## 7. Triton vs vLLM: Monitoring Strategy Comparison

| Monitoring Aspect | vLLM Approach | Triton Approach |
|-------------------|---------------|-----------------|
| **Marker injection** | `LD_PRELOAD=libvllm_markers.so` | `dlopen` + weak symbols in patched source |
| **Agent discovery** | Scan `/proc/*/maps` for `libvllm_markers.so` | Scan `/proc/*/maps` for `libtriton_markers.so` |
| **Uprobe targets** | 21 marker functions (hello through draft_end) | 5-7 marker functions (arrive, submit, complete, alloc, free) |
| **Request ID format** | 128-bit (high/low) from Python | 64-bit hash of string request_id from C++ |
| **Model attribution** | Single model per process | Multi-model per process (model_name in every event) |
| **Scheduler visibility** | Full (instrumented Python scheduler) | None (opaque libtritonserver.so) |
| **Inference phases** | Prefill + Decode (separate markers) | Single opaque block (submit→complete) |
| **Batching visibility** | Batch formation + size visible | Batch size at submit only; internal batching opaque |
| **eBPF header constant** | `AI_FRAMEWORK_VLLM = 2` | `AI_FRAMEWORK_TRITON = 4` |
| **Go monitor interface** | `FrameworkVLLM` | `FrameworkTriton` |

---

## 8. Implementation Status & Roadmap

### Current State

```
✅ Framework Infrastructure   (Phase 0 - ai_framework_common.bpf.h, FrameworkMonitor interface)
✅ FrameworkTriton constant    (AI_FRAMEWORK_TRITON = 4 defined)
✅ Triton architecture analysis (3rdparty/triton/ source analyzed)
✅ Instrumentation plan        (TRITON_PRODUCTION_INSTRUMENTATION_PLAN.md)
⚠️  Marker library             (Design complete, implementation pending)
⚠️  eBPF uprobe program        (triton_marker_uprobe.bpf.c - pending)
⚠️  Go monitor                 (pkg/aimon/triton/ - pending)
❌ Triton source patches       (triton_patch.diff - pending)
❌ Integration tests           (pending)
```

### Implementation Phases

| Phase | Description | Status |
|-------|-------------|--------|
| Phase 0 | Framework infrastructure (shared with vLLM) | Complete |
| Phase 1 | `ai-framework-markers/triton/` - marker library + shim header | Planned |
| Phase 2 | `gpu-ebpf/programs/triton_marker_uprobe.bpf.c` - eBPF program | Planned |
| Phase 3 | `pkg/aimon/triton/` - Go monitor + metrics | Planned |
| Phase 4 | Triton source patches + integration testing | Planned |
| Phase 5 | Grafana dashboard + alerting rules | Planned |

---

## 9. References

- [Triton Instrumentation Plan](TRITON_PROBE/TRITON_PRODUCTION_INSTRUMENTATION_PLAN.md) — Detailed implementation plan
- [vLLM E2E Analysis](AI_WORKLOAD_E2E_ANALYSIS.md) — vLLM-focused E2E analysis (shared infrastructure)
- [Architecture Overview](REFERENCES/ARCHITECTURE_OVERVIEW.md) — Agent architecture
- [Triton Architecture](../3rdparty/triton/docs/user_guide/architecture.md) — NVIDIA Triton docs
- [eBPF Header](../gpu-ebpf/headers/ai_framework_common.bpf.h) — Shared event structures
- [Monitor Interface](../pkg/aimon/common/monitor_interface.go) — Go framework monitor interface
