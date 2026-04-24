## 🔍 Advanced GPU/CUDA Workload Tracing Analysis

---

## Executive Summary

Your current **loxilb-gpu-monitor** is a Phase 0 prototype that only traces a single hardcoded CUDA kernel (`_Z9vectorAddPKfS0_Pf`). For production-grade GPU/CUDA workload tracing, you need a two-layer architecture that combines:

1. **CPU-side CUDA Runtime API tracing** (standard eBPF uprobes on `libcudart.so`)
2. **GPU-internal kernel tracing** (bpftime GPU probes)

---

## Current State Analysis

### What the existing monitor does

* Traces only `vectorAdd` kernel entry/exit using kernel eBPF GPU probes
* Uses `bpf_get_globaltimer()` for GPU-internal timing
* Tracks per-block execution via `bpf_get_block_idx()`
* Has shared memory pub/sub for event communication

---

### What's missing for production

| Capability                 | Status      | Impact                               |
| -------------------------- | ----------- | ------------------------------------ |
| Memory allocation tracking | ❌ Missing   | Can't detect leaks or OOM risks      |
| Data transfer monitoring   | ❌ Missing   | Can't identify bandwidth bottlenecks |
| Kernel launch correlation  | ❌ Missing   | Can't measure queue latency          |
| Synchronization visibility | ❌ Missing   | Can't detect blocking operations     |
| Multi-kernel support       | ❌ Hardcoded | Only traces vectorAdd                |
| Stream management          | ❌ Missing   | No concurrency visibility            |

---

## Complete CUDA Functions to Hook

---

### Tier 1: Critical for LLM Inference (Must Have)

#### Memory Management

```c
// Track allocations for leak detection and OOM prediction
cudaMalloc          // entry: capture size; exit: capture ptr, error
cudaFree            // entry: capture ptr; correlate with allocation
cudaMallocAsync     // entry: size, stream; exit: ptr
cudaFreeAsync       // entry: ptr, stream
cudaMallocHost      // Host pinned memory
cudaFreeHost
cudaMemGetInfo      // exit: free, total (for memory pressure)
```

---

#### Data Transfer (Bandwidth Utilization)

```c
// Calculate bandwidth: bytes / duration
cudaMemcpy          // dst, src, count, kind (H2D/D2H/D2D/H2H)
cudaMemcpyAsync     // + stream for async correlation
cudaMemset          // For memory initialization patterns
cudaMemsetAsync
```

---

#### Kernel Execution

```c
// Capture launch parameters for performance analysis
cudaLaunchKernel    // func, gridDim, blockDim, sharedMem, stream
```

---

#### Synchronization (Blocking Detection)

```c
// Measure blocking duration - critical for latency analysis
cudaDeviceSynchronize   // Global sync - captures total GPU busy time
cudaStreamSynchronize   // Per-stream sync
cudaEventSynchronize    // Event-based sync
```

---

### Tier 2: Important for Production (Should Have)

#### Stream Management

```c
cudaStreamCreate / cudaStreamCreateWithFlags / cudaStreamCreateWithPriority
cudaStreamDestroy
cudaStreamQuery         // Non-blocking status check
cudaStreamWaitEvent     // Stream dependency tracking
```

---

#### Event Management

```c
cudaEventCreate / cudaEventCreateWithFlags
cudaEventDestroy
cudaEventRecord         // Timestamp insertion
cudaEventQuery          // Non-blocking status
cudaEventElapsedTime    // Duration calculation
```

---

#### Device Management

```c
cudaGetDevice / cudaSetDevice   // Multi-GPU context tracking
cudaGetDeviceCount
cudaDeviceReset
```

---

### Tier 3: Advanced Profiling (Nice to Have)

#### Unified Memory

```c
cudaMallocManaged       // Managed memory with automatic migration
cudaMemPrefetchAsync    // Explicit migration hints
cudaMemAdvise           // Memory location hints
```

---

#### Multi-GPU

```c
cudaDeviceCanAccessPeer / cudaDeviceEnablePeerAccess
cudaMemcpyPeer          // Direct GPU-to-GPU transfer
```

---

## Recommended Two-Layer Architecture

```
┌─────────────────────────────────────────────────────────────────────────────┐
│                    Production GPU Monitor Architecture                      │
├─────────────────────────────────────────────────────────────────────────────┤
│                                                                             │
│  ┌────────────────────────────────────────────────────────────────────────┐ │
│  │ LAYER 1: CPU-Side CUDA Runtime API Tracing                             │ │
│  │ (Standard eBPF uprobes on libcudart.so - works without bpftime)        │ │
│  │                                                                        │ │
│  │  ┌─────────────┐  ┌─────────────┐  ┌─────────────┐  ┌─────────────┐    │ │
│  │  │ Memory Ops  │  │ Transfer Ops│  │ Kernel Ops  │  │ Sync Ops    │    │ │
│  │  │ cudaMalloc  │  │ cudaMemcpy  │  │ cudaLaunch  │  │ DeviceSync  │    │ │
│  │  │ cudaFree    │  │ cudaMemset  │  │ Kernel      │  │ StreamSync  │    │ │
│  │  └──────┬──────┘  └──────┬──────┘  └──────┬──────┘  └──────┬──────┘    │ │
│  │         └─────────────────┴─────────────────┴─────────────────┘        │ │
│  │                                   │                                    │ │
│  │                                   ▼                                    │ │
│  │         ┌────────────────────────────────────────────────────┐         │ │
│  │         │        BPF Ring Buffer (16MB)                      │         │ │
│  │         │  Events: timestamp, pid, tid, op, params, error    │         │ │
│  │         └────────────────────────────────────────────────────┘         │ │
│  └────────────────────────────────────────────────────────────────────────┘ │
│                                                                             │
│  ┌────────────────────────────────────────────────────────────────────────┐ │
│  │ LAYER 2: GPU-Internal Kernel Tracing (bpftime GPU probes)              │ │
│  │ (For per-warp visibility - requires bpftime runtime)                   │ │
│  │                                                                        │ │
│  │  ┌─────────────────────────────────────────────────────────────────┐   │ │
│  │  │ Dynamic Kernel Attachment (discover symbols at runtime)         │   │ │
│  │  │ • Per-warp execution timing (bpf_get_globaltimer)               │   │ │
│  │  │ • Thread divergence detection                                   │   │ │
│  │  │ • Block/thread index tracking (bpf_get_block_idx/thread_idx)    │   │ │
│  │  └─────────────────────────────────────────────────────────────────┘   │ │
│  └────────────────────────────────────────────────────────────────────────┘ │
│                                                                             │
│  ┌────────────────────────────────────────────────────────────────────────┐ │
│  │ USERSPACE CONTROL PLANE                                                │ │
│  │                                                                        │ │
│  │  ┌───────────────┐  ┌───────────────┐  ┌───────────────┐               │ │
│  │  │ Event         │  │ Correlation   │  │ Prometheus    │               │ │
│  │  │ Aggregator    │  │ Engine        │  │ Exporter      │               │ │
│  │  │ (CPU+GPU)     │  │ (API↔Kernel)  │  │ (:9090)       │               │ │
│  │  └───────┬───────┘  └───────┬───────┘  └───────┬───────┘               │ │
│  │          └──────────────────┴──────────────────┘                       │ │
│  │                             │                                          │ │
│  │                             ▼                                          │ │
│  │         ┌────────────────────────────────────────────────────┐         │ │
│  │         │        Shared Memory Pub/Sub (loxilb)              │         │ │
│  │         │  Health scores, endpoint state, real-time updates  │         │ │
│  │         └────────────────────────────────────────────────────┘         │ │
│  └────────────────────────────────────────────────────────────────────────┘ │
└─────────────────────────────────────────────────────────────────────────────┘
```

---

## Key Data Structures

---

### Unified Event Structure

```c
struct gpu_trace_event {
    u64 timestamp_ns;      // bpf_ktime_get_ns() or globaltimer
    u32 event_type;        // GPU_EVENT_MALLOC, GPU_EVENT_MEMCPY, etc.
    u32 pid;
    u32 tid;
    u32 device_id;
    s32 error_code;        // cudaError_t return value
    u64 correlation_id;    // Links cudaLaunchKernel → kernel execution

    union {
        struct { u64 ptr; u64 size; u64 stream; } memory;
        struct { u64 dst; u64 src; u64 count; u32 kind; u64 stream; } memcpy;
        struct { u64 func_ptr; u32 grid_xyz[3]; u32 block_xyz[3]; } kernel;
        struct { u64 stream; u64 duration_ns; } sync;
    } data;
};
```

---

### Memory Tracking Map

```c
// For leak detection: track all allocations
struct mem_alloc_info {
    u64 size;
    u64 timestamp;
    u32 pid;
    u64 stream;
    u8  is_async;
    u8  is_host;
};
// BPF_MAP_TYPE_HASH: key=ptr_address, value=mem_alloc_info
```

---

## Prometheus Metrics to Export

---

### Memory Metrics

```
gpu_memory_allocated_bytes{device, pid}
gpu_memory_free_bytes{device}
gpu_memory_leak_bytes{device, pid}   # Unmatched allocations
```

---

### Transfer Metrics

```
gpu_memcpy_bytes_total{device, direction}   # H2D, D2H, D2D
gpu_memcpy_bandwidth_bytes_per_second{device, direction}
```

---

### Kernel Execution

```
gpu_kernel_launch_total{device}
gpu_kernel_queue_time_seconds{device}
gpu_kernel_duration_seconds{device}
```

---

### Synchronization

```
gpu_sync_duration_seconds{device, type}
gpu_blocking_time_ratio{device}
```

---

### Health (for loxilb)

```
gpu_health_score{device}
gpu_memory_pressure{device}
```

---

## Implementation Phases

---

### Phase 1: CPU-Side CUDA Runtime Tracing (Foundation)

**Value:** 80% of production visibility with standard eBPF

1. Create `cuda_runtime_trace.bpf.c` with uprobes on:

   * `cudaMalloc`, `cudaFree`, `cudaMallocAsync`, `cudaFreeAsync`
   * `cudaMemcpy`, `cudaMemcpyAsync`, `cudaMemset`
   * `cudaLaunchKernel`
   * `cudaDeviceSynchronize`, `cudaStreamSynchronize`

2. Auto-detect `libcudart.so` path at runtime

3. Implement memory leak detection via allocation tracking

---

### Phase 2: GPU-Internal Tracing Enhancement

**Value:** Per-warp, per-kernel deep visibility

1. Dynamic kernel symbol discovery (not hardcoded `vectorAdd`)
2. Correlation engine linking `cudaLaunchKernel` → GPU execution
3. Per-warp timing histograms

---

### Phase 3: Production Integration

1. Unified event stream merging CPU + GPU events
2. Prometheus metrics exporter
3. Enhanced pub/sub for loxilb health scoring

---

## Technical Challenges to Address

---

### 1. Library Path Resolution

CUDA installations vary:

* `/usr/local/cuda/lib64/libcudart.so.12`
* `/usr/lib/x86_64-linux-gnu/libcudart.so.12`

**Solution:** Check `/proc/<pid>/maps` or environment variables

---

### 2. High-Frequency Calls

CUDA can make 10K+ calls/sec

**Solution:** Configurable sampling, min-size thresholds

---

### 3. Correlation

Link CPU API calls to GPU kernel execution

**Solution:**

```
correlation_id = (pid << 32) | (timestamp & 0xFFFFFFFF)
```

---

### 4. Multi-GPU

Track device context switching

**Solution:** Capture `cudaSetDevice` calls, store current device per-thread

---

## Sources

* [https://docs.nvidia.com/cuda/cuda-runtime-api/index.html](https://docs.nvidia.com/cuda/cuda-runtime-api/index.html)
* [https://eunomia.dev/tutorials/47-cuda-events/](https://eunomia.dev/tutorials/47-cuda-events/)
* [https://medium.com/@kcl17/inside-cuda-building-ebpf-uprobes-for-gpu-monitoring-449519b236ed](https://medium.com/@kcl17/inside-cuda-building-ebpf-uprobes-for-gpu-monitoring-449519b236ed)
* [https://github.com/GPUprobe/gpuprobe-daemon](https://github.com/GPUprobe/gpuprobe-daemon)
* [https://rocm.docs.amd.com/projects/HIPIFY/en/latest/reference/tables/CUDA_Runtime_API_functions_supported_by_HIP.html](https://rocm.docs.amd.com/projects/HIPIFY/en/latest/reference/tables/CUDA_Runtime_API_functions_supported_by_HIP.html)
* [https://dl.acm.org/doi/10.1145/3723851.3726984](https://dl.acm.org/doi/10.1145/3723851.3726984)
* [https://eunomia.dev/bpftime/documents/gpu/](https://eunomia.dev/bpftime/documents/gpu/)
