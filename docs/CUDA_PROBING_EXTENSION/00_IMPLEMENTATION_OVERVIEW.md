# Implementation Design Overview: Production-Grade GPU/CUDA Observability

**Document Version:** 1.0  
**Last Updated:** 2026-01-27  
**Status:** Design Phase

---

## 📋 Document Suite Structure

Due to the complexity and scope of this project, the implementation design is split into multiple focused documents:

| Document | Focus | Audience |
|----------|-------|----------|
| **00_IMPLEMENTATION_OVERVIEW.md** (this) | Project scope, architecture, roadmap | All stakeholders |
| **01_PHASE1_CPU_RUNTIME_TRACING.md** | CPU-side CUDA Runtime API instrumentation | eBPF developers |
| **02_PHASE2_GPU_KERNEL_TRACING.md** | GPU-internal kernel monitoring enhancement | bpftime/GPU developers |
| **03_DATA_STRUCTURES_EVENTS.md** | Unified event model, maps, correlation | Backend developers |
| **04_METRICS_INTEGRATION.md** | Prometheus metrics, loxilb integration | SRE/Platform teams |
| **05_TESTING_VALIDATION.md** | Test strategy, benchmarks, validation | QA/Test engineers |

---

## 🎯 Project Goals

Transform **loxilb-gpu-monitor** from a Phase 0 prototype (single hardcoded kernel) into a **production-grade GPU/CUDA workload end-to-end observability system** capable of:

1. ✅ **Comprehensive CUDA API Coverage**: Memory, transfer, kernel launch, synchronization
2. ✅ **Resource Leak Detection**: Track unmatched allocations, identify memory leaks
3. ✅ **Performance Bottleneck Identification**: Bandwidth utilization, queue latency, blocking time
4. ✅ **Multi-GPU Support**: Per-device tracking with context switching awareness
5. ✅ **Production Metrics**: Prometheus-compatible metrics for Grafana dashboards
6. ✅ **loxilb Integration**: Health scoring for intelligent load balancing
7. ✅ **Low Overhead**: <5% CPU overhead, <1% GPU performance impact

---

## 📐 High-Level Architecture

```
┌─────────────────────────────────────────────────────────────────────────────┐
│                   PRODUCTION GPU OBSERVABILITY STACK                        │
└─────────────────────────────────────────────────────────────────────────────┘

┌─────────────────────────────────────────────────────────────────────────────┐
│ LAYER 1: CPU-Side CUDA Runtime API Tracing (Standard eBPF)                  │
│ ─────────────────────────────────────────────────────────────────────────── │
│                                                                             │
│  Target: libcudart.so.12 (auto-discovered via /proc/<pid>/maps)             │
│                                                                             │
│  ┌─────────────┐  ┌─────────────┐  ┌─────────────┐  ┌─────────────┐         │
│  │ Memory Ops  │  │ Transfer Ops│  │ Kernel Ops  │  │ Sync Ops    │         │
│  ├─────────────┤  ├─────────────┤  ├─────────────┤  ├─────────────┤         │
│  │cudaMalloc   │  │cudaMemcpy   │  │cudaLaunch   │  │DeviceSync   │         │
│  │cudaFree     │  │cudaMemcpy   │  │Kernel       │  │StreamSync   │         │
│  │cudaMalloc   │  │Async        │  │             │  │EventSync    │         │
│  │Async        │  │cudaMemset   │  │             │  │             │         │
│  │cudaFreeAsync│  │cudaMemset   │  │             │  │             │         │
│  │             │  │Async        │  │             │  │             │         │
│  └──────┬──────┘  └──────┬──────┘  └──────┬──────┘  └──────┬──────┘         │
│         └────────────────┴────────────────┴────────────────┘                │
│                                   │                                         │
│                                   ▼                                         │
│              ┌──────────────────────────────────────┐                       │
│              │   BPF Ring Buffer (16MB)             │                       │
│              │   gpu_trace_event (unified format)   │                       │
│              └──────────────────────────────────────┘                       │
└─────────────────────────────────────────────────────────────────────────────┘

┌─────────────────────────────────────────────────────────────────────────────┐
│ LAYER 2: GPU-Internal Kernel Tracing (bpftime GPU Probes)                   │
│ ─────────────────────────────────────────────────────────────────────────── │
│                                                                             │
│  Target: GPU CUDA Kernels (PTX/SASS instrumentation)                        │
│                                                                             │
│  ┌────────────────────────────────────────────────────────────────────┐     │
│  │ Dynamic Kernel Discovery (no hardcoded symbols)                    │     │
│  │ • Per-warp execution timing (bpf_get_globaltimer)                  │     │
│  │ • Thread divergence detection                                      │     │
│  │ • Block/thread index tracking                                      │     │
│  │ • Shared memory usage per SM                                       │     │
│  └────────────────────────────────────────────────────────────────────┘     │
│                                   │                                         │
│                                   ▼                                         │
│              ┌──────────────────────────────────────┐                       │
│              │   Shared Memory Event Queue          │                       │
│              │   (existing gpu_events_pubsub)       │                       │
│              └──────────────────────────────────────┘                       │
└─────────────────────────────────────────────────────────────────────────────┘

┌─────────────────────────────────────────────────────────────────────────────┐
│ USERSPACE CONTROL PLANE                                                     │
│ ─────────────────────────────────────────────────────────────────────────── │
│                                                                             │
│  ┌─────────────┐  ┌─────────────┐  ┌─────────────┐  ┌─────────────┐         │
│  │ Event       │  │ Correlation │  │ Metrics     │  │ loxilb      │         │
│  │ Aggregator  │  │ Engine      │  │ Exporter    │  │ Publisher   │         │
│  │             │  │             │  │             │  │             │         │
│  │ CPU+GPU     │  │ API↔Kernel  │  │ Prometheus  │  │ Health      │         │
│  │ Merge       │  │ Link        │  │ :9090       │  │ Scores      │         │
│  └──────┬──────┘  └──────┬──────┘  └──────┬──────┘  └──────┬──────┘         │
│         └────────────────┴────────────────┴────────────────┘                │
│                                   │                                         │
│                                   ▼                                         │
│         ┌───────────────────────────────────────────────────────┐           │
│         │         Unified Time-Series Store (Optional)          │           │
│         │         SQLite / Prometheus TSDB                      │           │
│         └───────────────────────────────────────────────────────┘           │
└─────────────────────────────────────────────────────────────────────────────┘
```

---

## 🏗️ Current Baseline (Phase 0)

### What We Have Today

**Location:** `3rdparty/bpftime/example/gpu/loxilb-gpu-monitor/`

**Capabilities:**
- ✅ Single hardcoded kernel (`_Z9vectorAddPKfS0_Pf`) tracing
- ✅ bpftime GPU probe hooks (kprobe/kretprobe on GPU kernel)
- ✅ Per-block execution timing via `bpf_get_globaltimer()`
- ✅ Basic shared memory pub/sub (`gpu_events_pubsub.h/c`)
- ✅ Hash maps for state: `start_ts`, `kernel_exec_time`, `call_count`, `latest_events`

**Limitations:**
- ❌ No CUDA Runtime API coverage (cudaMalloc, cudaMemcpy, etc.)
- ❌ No memory leak detection
- ❌ No bandwidth/transfer monitoring
- ❌ No synchronization blocking time measurement
- ❌ Hardcoded single kernel symbol
- ❌ No multi-GPU support
- ❌ No Prometheus metrics
- ❌ No correlation between CPU API calls and GPU execution

### Files to Extend

| File | Current Purpose | Extension Needed |
|------|----------------|------------------|
| `gpu_device_monitor.bpf.c` | GPU kernel probes (Phase 0) | Add dynamic kernel discovery |
| `gpu_device_monitor.c` | Userspace loader | Add CPU-side eBPF program loading |
| `gpu_events_pubsub.h/c` | Shared memory IPC | Extend event types |
| `vec_add.cu` | Test workload | Add comprehensive test suite |

### New Files Required

| File | Purpose | Phase | Status |
|------|---------|-------|--------|
| `cuda_runtime_trace.bpf.c` | CPU-side CUDA API uprobes | Phase 1 | ✅ Created |
| `cuda_runtime_monitor.c` | Userspace event processor | Phase 1 | ✅ Created |
| `gpu_trace_events.h` | Unified event structures | Phase 1 | ✅ Created |
| `gpu_correlation.c` | API↔Kernel correlation engine | Phase 2 | Pending |
| `gpu_metrics_exporter.c` | Prometheus metrics HTTP server | Phase 3 | Pending |
| `gpu_health_scorer.c` | loxilb health score calculator | Phase 3 | Pending |

---

## 📊 Implementation Phases

### Phase 1: CPU-Side CUDA Runtime Tracing (Foundation)
**Timeline:** 2-3 weeks  
**Value:** 80% of production visibility with standard eBPF

#### Deliverables
1. ✅ `cuda_runtime_trace.bpf.c` with uprobes on:
   - Memory ops: `cudaMalloc`, `cudaFree`, `cudaMallocAsync`, `cudaFreeAsync`
   - Transfer ops: `cudaMemcpy`, `cudaMemcpyAsync`, `cudaMemset`, `cudaMemsetAsync`
   - Kernel ops: `cudaLaunchKernel`
   - Sync ops: `cudaDeviceSynchronize`, `cudaStreamSynchronize`

2. ✅ Memory leak detection subsystem
3. ✅ Bandwidth utilization calculator
4. ✅ Unified event stream (BPF ring buffer → userspace)
5. ✅ Auto-detection of `libcudart.so` path

**Success Criteria:**
- Detect 100% of memory leaks in test workloads
- <3% CPU overhead on vLLM inference workload
- Capture all CUDA API calls with <10ms latency

---

### Phase 2: GPU-Internal Tracing Enhancement
**Timeline:** 1-2 weeks  
**Value:** Deep per-warp visibility for debugging

#### Deliverables
1. ✅ Dynamic kernel symbol discovery (no hardcoded symbols)
2. ✅ Correlation engine linking `cudaLaunchKernel` → GPU execution
3. ✅ Per-warp timing histograms
4. ✅ Thread divergence metrics

**Success Criteria:**
- Auto-discover and trace any CUDA kernel at runtime
- Correlate 99%+ of kernel launches with GPU execution events
- <1% GPU performance impact

---

### Phase 3: Production Integration
**Timeline:** 1-2 weeks  
**Value:** Production-ready metrics and health scoring

#### Deliverables
1. ✅ Prometheus metrics HTTP endpoint (`:9090`)
2. ✅ Enhanced `gpu_events_pubsub` for loxilb integration
3. ✅ Health score algorithm (memory pressure, queue latency, error rate)
4. ✅ Grafana dashboard JSON template
5. ✅ Comprehensive test suite

**Success Criteria:**
- All metrics queryable via PromQL
- Health scores update every 1s with <5ms compute time
- Pass 100% of test scenarios in `test-workloads/`

---

## 🔧 Technical Challenges & Solutions

### Challenge 1: Library Path Resolution
**Problem:** CUDA installations vary across distros/versions

**Solution:**
```c
// Check in priority order:
1. LD_LIBRARY_PATH environment variable
2. /proc/<pid>/maps for loaded libcudart.so
3. Standard paths: /usr/local/cuda/lib64, /usr/lib/x86_64-linux-gnu
4. Fallback: Use `ldconfig -p | grep libcudart`
```

---

### Challenge 2: High-Frequency Call Overhead
**Problem:** vLLM can make 10K+ CUDA calls/sec

**Solution:**
- Configurable sampling rate (default: 100%)
- Min-size thresholds (ignore allocations <4KB)
- Aggregated metrics (update every 100ms, not per-call)
- Use BPF ring buffer, not perf buffer (better performance)

---

### Challenge 3: API↔Kernel Correlation
**Problem:** Link `cudaLaunchKernel` → GPU kernel execution

**Solution:**
```c
// Generate correlation_id in CPU-side uprobe:
correlation_id = (pid << 32) | (timestamp_ns & 0xFFFFFFFF)

// Store in BPF map: correlation_map[correlation_id] = kernel_func_ptr
// GPU-side: Lookup by func_ptr on kernel entry
```

---

### Challenge 4: Multi-GPU Context Switching
**Problem:** Track which device is active per-thread

**Solution:**
```c
// BPF map: device_context[tid] = current_device_id
// Update on every cudaSetDevice() call
// All subsequent operations inherit this device_id
```

---

## 📈 Performance Targets

| Metric | Target | Rationale |
|--------|--------|-----------|
| CPU Overhead | <5% | Acceptable for production monitoring |
| GPU Performance Impact | <1% | Critical for inference latency SLAs |
| Event Processing Latency | <10ms | Real-time health score updates |
| Memory Footprint | <50MB | Ring buffer + maps + userspace |
| Max Tracked Allocations | 10,000 | Sufficient for vLLM scenarios |

---

## 🧪 Testing Strategy

### Unit Tests
- Individual uprobe/kprobe correctness
- Event serialization/deserialization
- Correlation ID generation uniqueness

### Integration Tests
- Memory leak detection on intentional leaks
- Bandwidth calculation accuracy (compare with nvidia-smi)
- Multi-GPU workload tracking

### Performance Tests
- Overhead measurement on vLLM inference
- Stress test with 100K allocations/sec
- Latency percentiles (p50, p95, p99)

### Reference Workloads
Located in `test-workloads/`:
- `simple_gpu_load.cu`: Basic kernel execution
- `memory_stress_test.cu`: Allocation/free patterns
- `vllm_simulator.cu`: Realistic LLM inference pattern

---

## 📚 Dependencies & Prerequisites

### Build Dependencies
- Linux kernel 5.15+ (for BPF features)
- libbpf 1.0+
- CUDA Toolkit 12.0+ (for test workloads)
- bpftime (for GPU probe support)
- clang/LLVM 14+ (for BPF compilation)

### Runtime Dependencies
- NVIDIA GPU with CUDA capability 7.0+ (Volta or newer)
- CUDA driver 525+ (for CUDA 12 runtime)
- Kernel BTF enabled (`CONFIG_DEBUG_INFO_BTF=y`)

### Optional
- Prometheus (for metrics scraping)
- Grafana (for visualization)

---

## 🚀 Getting Started for Developers

### 1. Review Architecture Documents
Read in order:
1. This document (00_IMPLEMENTATION_OVERVIEW.md)
2. Phase 1 design (01_PHASE1_CPU_RUNTIME_TRACING.md)
3. Data structures (03_DATA_STRUCTURES_EVENTS.md)

### 2. Set Up Development Environment
```bash
# Install dependencies (see scripts/setup_bpftime.sh)
cd /Users/gongseoghwan/go/src/loxilb-ebpf-agent
./scripts/setup_bpftime.sh

# Build current Phase 0 baseline
cd 3rdparty/bpftime/example/gpu/loxilb-gpu-monitor
make

# Run simple test
make test
```

### 3. Contribute to Phase 1
- Pick a task from 01_PHASE1_CPU_RUNTIME_TRACING.md
- Follow coding standards in CONTRIBUTING.md
- Submit PR with tests

---

## 📞 Contact & Resources

### Documentation
- **Architecture Deep Dive:** `docs/GPU_MONITOR_DEEP_DIVE.md`
- **Advanced CUDA Tracing:** `docs/ADVANCED_CUDA_TRACING.md`
- **Troubleshooting:** `docs/TROUBLESHOOTING_GUIDE.md`

### References
- NVIDIA CUDA Runtime API: https://docs.nvidia.com/cuda/cuda-runtime-api/
- bpftime GPU Probes: https://eunomia.dev/bpftime/documents/gpu/
- eBPF Tutorial: https://github.com/libbpf/libbpf-bootstrap

### Maintainers
- Primary: loxilb-ebpf-agent team
- GPU/CUDA: See MAINTAINERS.md

---

## 🗓️ Revision History

| Version | Date | Changes |
|---------|------|---------|
| 1.0 | 2026-01-27 | Initial design document created |

---

**Next Steps:** Proceed to [01_PHASE1_CPU_RUNTIME_TRACING.md](./01_PHASE1_CPU_RUNTIME_TRACING.md) for detailed Phase 1 implementation specifications.
