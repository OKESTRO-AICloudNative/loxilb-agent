# Implementation Summary & Next Steps

## Documentation Created

This GPU monitoring agent documentation is based on comprehensive analysis of loxilb's eBPF + Go architecture:

1. **[01_ARCHITECTURE_OVERVIEW.md](./01_ARCHITECTURE_OVERVIEW.md)**
   - Project goals and design principles
   - High-level architecture
   - Data flow diagrams
   - Performance optimization strategy
   - Deployment model

2. **[02_LOXILB_EBPF_ARCHITECTURE.md](./02_LOXILB_EBPF_ARCHITECTURE.md)**
   - Deep dive into loxilb's eBPF-Go integration
   - Build system flow
   - eBPF map architecture and types
   - CGO binding patterns
   - Initialization and event notification flows
   - What to copy vs. what to remove

3. **[03_EBPF_MAP_DESIGN.md](./03_EBPF_MAP_DESIGN.md)**
   - Detailed eBPF map structures for GPU monitoring
   - kprobe/tracepoint hook points
   - Performance-optimized map types (per-CPU, ring buffers)
   - Go-side map interaction code
   - Performance characteristics and tuning
   - Hybrid eBPF + NVML strategy

4. **[04_PROJECT_STRUCTURE.md](./04_PROJECT_STRUCTURE.md)**
   - Complete repository structure
   - File-by-file implementation guide
   - Code templates for each component
   - Sprint-by-sprint implementation plan
   - 6-week timeline to production

5. **[05_PHASED_IMPLEMENTATION.md](./05_PHASED_IMPLEMENTATION.md)** ⭐ **START HERE**
   - **Phase 1 (MVP):** Basic eBPF + NVML monitoring (2-3 weeks)
   - **Phase 2:** loxilb integration for intelligent routing (2 weeks)
   - **Phase 3:** Request correlation and tracing (3 weeks)
   - **Phase 4:** vLLM-specific metrics (3 weeks)
   - **Phase 5:** Production hardening (2-3 weeks)
   - Decision points, success criteria, risk mitigation
   - **Total: MVP → Production in ~3.5 months**

6. **[06_DRIVER_PLUGIN_ARCHITECTURE.md](./06_DRIVER_PLUGIN_ARCHITECTURE.md)**
   - Multi-vendor GPU support architecture
   - Plugin-based driver abstraction
   - Support for NVIDIA, AMD, AWS, Intel GPUs
   - Runtime hardware detection
   - Extensible framework for future accelerators

7. **[07_COMPREHENSIVE_REVIEW.md](./07_COMPREHENSIVE_REVIEW.md)** 🆕 **REVIEW FINDINGS**
   - Architecture alignment analysis
   - Kernel 5.15+ compatibility verification
   - Critical gaps and required enhancements
   - Priority enhancement recommendations
   - Integration with loxilb load balancer

8. **[08_FAILURE_SCENARIOS.md](./08_FAILURE_SCENARIOS.md)** 🆕 **CRITICAL USE CASES**
   - Silent GPU degradation scenarios
   - Detection strategies for each failure type
   - Thermal throttling, ECC errors, PCIe issues
   - Memory fragmentation and CUDA corruption
   - LoxiLB response actions for each scenario

9. **[09_LOXILB_INTEGRATION_DESIGN.md](./09_LOXILB_INTEGRATION_DESIGN.md)** 🆕 **INTEGRATION GUIDE**
   - Direct integration with loxilb endpoint manager
   - GPU-aware load balancing algorithms
   - Health score calculation and routing policies
   - gRPC API for real-time health queries
   - Configuration and deployment guidelines

## Key Design Decisions

### 1. Maximum eBPF Performance

**Problem**: Need lightweight, high-performance monitoring with minimal overhead

**Solution**: Push 90% of logic into eBPF kernel space
- ✅ Per-CPU hash maps for lock-free statistics updates
- ✅ Ring buffers for efficient event streaming
- ✅ In-kernel aggregation to reduce data transfer
- ✅ Estimated < 5% CPU overhead on busy GPU nodes

### 2. Hybrid eBPF + NVML Approach

**Problem**: eBPF can't access all GPU metrics (temperature, power, etc.)

**Solution**: Combine eBPF and NVML strengths
- **eBPF**: Real-time per-process metrics (memory, kernel launches)
- **NVML**: Device-level metrics (temperature, power, bandwidth)
- **Go**: Merge both sources and export unified API

### 3. Reuse loxilb Infrastructure

**Problem**: Don't reinvent the wheel, leverage proven architecture

**Solution**: Copy patterns, remove network logic
- ✅ Keep: Build system, CGO bindings, API framework, map patterns
- ❌ Remove: XDP/TC programs, NAT, routing, connection tracking
- ✅ Add: GPU kprobes, NVML integration, new Swagger spec

## Architecture Summary

```
┌─────────────────────────────────────────┐
│      NVIDIA Driver / CUDA Runtime       │
└─────────────┬───────────────────────────┘
              │ kprobes/tracepoints
              ▼
┌─────────────────────────────────────────┐
│    eBPF Programs (Kernel Space)         │
│  - Hook nv_mem_alloc/free               │
│  - Hook CUDA kernel launches            │
│  - Per-CPU maps (lock-free!)            │
│  - Ring buffer (efficient events)       │
│  - In-kernel aggregation                │
└─────────────┬───────────────────────────┘
              │ read (low frequency)
              ▼
┌─────────────────────────────────────────┐
│     Go Control Plane (Userspace)        │
│  - Poll eBPF maps every 1-5s            │
│  - Aggregate per-CPU stats              │
│  - NVML integration (temp, power)       │
│  - Correlate with loxilb requests       │
│  - Prometheus exporter                  │
│  - REST API (Swagger)                   │
└─────────────┬───────────────────────────┘
              │ HTTP/Prometheus
              ▼
┌─────────────────────────────────────────┐
│   loxilb Load Balancer (routing)        │
│   + Observability (Prometheus/Grafana)  │
└─────────────────────────────────────────┘
```

## Supported Metrics by Collection Method

### ✅ Via eBPF Kprobes (Core Capability - Monitoring Only)

**1. Correlation Metrics** (enables intelligent routing)
- Request ID → GPU usage mapping
- Conversation ID → GPU affinity
- PID → GPU device mapping
- Per-request GPU memory allocation

**2. Real-Time GPU Capacity** (for routing decisions)
- Per-GPU available memory (not just "used")
- Per-GPU queue depth (process-level)
- Per-GPU active request count
- Memory fragmentation level

**3. Per-Process GPU Usage**
- GPU memory allocated/freed per PID
- CUDA kernel launches per PID
- GPU execution time per PID
- GPU page faults per PID

**4. Multi-Tenant Accounting**
- Per-pod GPU usage (via K8s metadata)
- Per-namespace GPU consumption
- Per-conversation GPU memory
- Fair-share quota tracking

**5. Performance Troubleshooting**
- Per-request latency breakdown (queue vs GPU vs CPU)
- GPU memory allocation timeline
- Kernel execution duration
- PCIe transfer latency (H2D/D2H)

### ✅ Via NVML Polling (Device-Level)
- GPU temperature, power consumption
- Throttling state, ECC errors
- Clock frequencies, PCIe bandwidth
- Overall device utilization

### ⚠️ Via vLLM Integration (Optional - Requires Additional Work)

**Option A: Poll vLLM Prometheus endpoint (easy, limited)**
- vLLM queue depth, throughput
- Time to first token, time per output token
- **Limitation:** No correlation with GPU-level data

**Option B: vLLM uprobes (advanced, high value)**
- Batch formation efficiency
- KV cache hit/miss rate
- Scheduling decisions (preemption, admission)
- **Requires:** Python function hooking via uprobes

**Option C: Modify vLLM (best correlation, requires code changes)**
- vLLM reports `request_id` to agent
- Agent correlates with eBPF GPU data
- Perfect request-level tracking

### ✅ Via loxilb Integration (Unique Differentiator)
- Request correlation across network → GPU
- Session affinity routing (conversation → GPU)
- Unified observability (HTTP + GPU metrics)
- Real-time routing decisions based on GPU state

## Why Not Just Use vLLM + NVIDIA Metrics Directly?

### The Correlation Problem

**Scenario:** loxilb needs to route incoming request to best GPU worker.

**Using vLLM metrics only:**
```
Worker 1: GET http://worker1:8000/metrics
  vllm:num_requests_waiting = 3
  vllm:avg_latency = 150ms

Worker 2: GET http://worker2:8000/metrics
  vllm:num_requests_waiting = 2  ← Route here?
  vllm:avg_latency = 140ms
```

**Problem:** vLLM metrics are **lagging indicators**:
- Queue depth = requests already queued (not capacity)
- Latency = past performance (not current state)
- No GPU memory availability info
- No GPU health state (throttling, OOM risk)
- **By the time loxilb polls (1-15s), state changed!**

**Using NVML metrics only:**
```
GPU 0 (worker1): nvidia-smi
  GPU utilization: 85%
  Memory: 32GB/80GB used

GPU 1 (worker2): nvidia-smi
  GPU utilization: 75%  ← Route here?
  Memory: 28GB/80GB used
```

**Problem:** NVML metrics are **device-level only**:
- Can't tell which vLLM process owns that memory
- Can't tell if memory is model weights vs KV cache
- Can't tell if GPU is about to OOM (48GB available, but next request needs 50GB)
- No queue state, no request-level info

### What Our eBPF Agent Provides

**Combined real-time view:**
```
GET http://worker2:9090/gpu/capacity

{
  "gpu_id": 1,
  "available_memory_gb": 48,        # eBPF: actual free, not used
  "kv_cache_utilization": 0.65,     # eBPF: per-process tracking
  "active_requests": 2,              # eBPF: count PIDs using GPU
  "queued_requests": 2,              # From vLLM (optional)
  "gpu_throttling": false,           # NVML: health check
  "gpu_temperature": 72,             # NVML: device state
  "estimated_capacity_score": 0.85,  # Computed: routing score
  "last_update_ms": 50               # Sub-second freshness
}
```

**Why this enables intelligent routing:**

1. **Real-time capacity** (not historical usage)
   - eBPF tracks every `cudaMalloc/cudaFree` → know **available** memory
   - vLLM metrics only show queue depth (past)
   - NVML only shows total used (no breakdown)

2. **Request-level correlation** (the killer feature)
   ```
   Request #12345 arrives at loxilb
   ↓
   loxilb queries: "Which worker has capacity?"
   ↓
   Agent reports: "Worker2 has 48GB free + KV cache 65% + no throttling"
   ↓
   loxilb routes to Worker2
   ↓
   Agent tracks: "Request #12345 allocated 10GB on GPU1, PID 5678"
   ↓
   Agent reports back to loxilb: "Request #12345 consuming 10GB, latency 120ms"
   ```
   
   **This loop is impossible with vLLM/NVML alone!**

3. **Multi-tenant fairness**
   - eBPF correlates PID → Pod → Namespace → Tenant
   - Track GPU usage per tenant in real-time
   - Enforce quotas, detect abuse
   - vLLM has no concept of tenants

4. **Proactive decisions** (not reactive)
   - Detect GPU about to OOM → reroute **before** failure
   - Detect throttling → avoid worker **before** latency spike
   - Predict capacity → route long-context requests correctly
   - vLLM/NVML only tell you what **happened**, not what **will happen**

### Example: Why vLLM Queue Depth is Misleading

**Real scenario:**
```
Worker A:
  vllm:num_requests_waiting = 2  ← Looks good!
  BUT: Both requests have 100K context → need 30GB each → will OOM
  
Worker B:
  vllm:num_requests_waiting = 5  ← Looks bad!
  BUT: All short requests, only using 20GB total → has capacity
```

**Our agent provides:**
```
Worker A:
  queued_requests: 2
  available_memory: 10GB  ← Will OOM on next request!
  recommendation: DO_NOT_ROUTE
  
Worker B:
  queued_requests: 5
  available_memory: 55GB  ← Has plenty of space!
  recommendation: ROUTE_HERE
```

### Summary: Differentiation Table

| Capability | vLLM Metrics | NVML | **Our eBPF Agent** |
|------------|--------------|------|---------------------|
| Real-time GPU memory availability | ❌ | ⚠️ Total only | ✅ Per-process breakdown |
| Request-level correlation | ❌ | ❌ | ✅ Request → GPU mapping |
| Per-tenant GPU accounting | ❌ | ❌ | ✅ Pod/namespace tracking |
| KV cache state per request | ❌ | ❌ | ✅ Per-process KV cache |
| Routing recommendation | ❌ | ❌ | ✅ Capacity score |
| Proactive OOM detection | ❌ | ❌ | ✅ Available memory prediction |
| Sub-second latency | ⚠️ Poll | ⚠️ Poll | ✅ Real-time eBPF hooks |
| GPU health + capacity | ❌ No health | ✅ Health only | ✅ Both combined |
| Integration with loxilb | ❌ | ❌ | ✅ Native integration |

**Bottom line:** vLLM + NVML provide **monitoring**, our agent provides **intelligent routing data**.

## Performance Characteristics

### eBPF Maps (Per Node)

| Map | Type | Entries | Per-CPU | Total Size |
|-----|------|---------|---------|------------|
| `gpu_proc_stats_map` | PERCPU_HASH | 10K | Yes | ~100MB |
| `gpu_device_stats_map` | PERCPU_ARRAY | 16 | Yes | ~64KB |
| `gpu_events_ringbuf` | RINGBUF | N/A | No | 16MB |
| `gpu_config_map` | ARRAY | 1 | No | <1KB |
| **Total** | | | | **~120MB** |

### Overhead Estimates

- **eBPF CPU**: < 5% on busy GPU node (100K ops/sec)
- **Go CPU**: < 2% for aggregation and export
- **Memory**: ~150MB (120MB maps + 30MB Go runtime)
- **Network**: ~100KB/sec (Prometheus scrapes every 15s)

### Scalability

- **Processes**: 10,000 concurrent GPU processes per node
- **GPUs**: Up to 16 GPUs per node
- **Events**: 100K+ events/sec (with 1% sampling)
- **Nodes**: Horizontally scalable (DaemonSet, one agent per GPU node)

## What We Learned from loxilb

### 1. Build System Pattern (Makefile + common.mk)

```makefile
# Root Makefile calls eBPF Makefile
subsys:
	cd gpu-ebpf && $(MAKE)

build: subsys
	@go build -o gpu-mon

# gpu-ebpf/common/common.mk has all the magic:
# - Clang compilation to BPF bytecode
# - BTF generation with bpftool
# - BPF skeleton generation for CO-RE
# - Static library creation for CGO
```

### 2. CGO Bridge Pattern

```go
/*
#cgo LDFLAGS: -L../../gpu-ebpf/kernel -lgpudp -lelf -lz
#include "gpu_libdp.h"
*/
import "C"

// C functions callable from Go
func DpGpuMonInit() {
    C.gpu_dp_init(&cfg)
}
```

### 3. Per-CPU Map Aggregation

```go
// Read per-CPU values, aggregate in Go
numCPUs := runtime.NumCPU()
values := make([]C.struct_gpu_proc_stats, numCPUs)
C.bpf_map_lookup_elem(fd, &key, &values[0])

// Sum across CPUs
for i := 0; i < numCPUs; i++ {
    total += uint64(values[i].gpu_mem_allocated)
}
```

### 4. Map Iteration Pattern

```go
var key, nextKey C.struct_gpu_proc_key
for {
    ret := C.bpf_map_get_next_key(fd, &key, &nextKey)
    if ret != 0 { break }
    // Process entry...
    key = nextKey
}
```

## Repository Creation Checklist

When creating the new `loxilb-gpu-mon` repository:

### Copy from loxilb
- [ ] `loxilb-ebpf/common/common.mk` → `gpu-ebpf/common/common.mk`
- [ ] `loxilb-ebpf/common/parsing_helpers.h` → `gpu-ebpf/common/` (minimal)
- [ ] `loxilb-ebpf/libbpf/` → `gpu-ebpf/libbpf/` (git submodule)
- [ ] Build system patterns (Makefiles)
- [ ] CGO patterns from `pkg/loxinet/dpebpf_linux.go`
- [ ] API framework structure (Swagger, REST handlers)

### Create New
- [ ] `gpu-ebpf/kernel/gpu_mon.c` (kprobes for GPU)
- [ ] `gpu-ebpf/kernel/gpu_kern_cdefs.h` (GPU map definitions)
- [ ] `gpu-ebpf/kernel/gpu_libdp.c` (C library wrapper)
- [ ] `gpu-ebpf/common/gpu_common.h` (shared structures)
- [ ] `pkg/gpumon/gpuebpf_linux.go` (CGO bindings)
- [ ] `pkg/gpumon/collector.go` (metric collection)
- [ ] `pkg/gpumon/nvml.go` (NVML integration)
- [ ] `pkg/gpumon/exporter.go` (Prometheus exporter)
- [ ] `api/swagger.yml` (GPU metrics API spec)
- [ ] `manifests/daemonset.yaml` (K8s deployment)

### Remove from loxilb
- [ ] All network-specific code (XDP, TC, NAT, routing, CT)
- [ ] Network map definitions (nat_map, ct_map, rt_v4_map, etc.)
- [ ] Packet parsing logic
- [ ] Flow caching, session tracking

## Implementation Timeline

### Week 1-2: eBPF Foundation
- Set up repository structure
- Copy loxilb build system
- Implement GPU kprobes (nv_mem_alloc, nv_kernel_launch)
- Define eBPF maps (PERCPU_HASH, RINGBUF)
- Test eBPF loading and basic map operations

### Week 3: Go Bridge
- Implement CGO bindings
- Test map read/write from Go
- Implement per-CPU aggregation
- Add NVML integration for device metrics

### Week 4: Metrics & API
- Implement Prometheus exporter
- Design Swagger API spec
- Generate and implement REST API handlers
- Add OTLP exporter (optional)

### Week 5: Deployment
- Create Dockerfile with NVIDIA driver support
- Create K8s manifests (DaemonSet, ServiceMonitor)
- Create Helm chart
- Test on real GPU cluster

### Week 6+: Production Hardening
- Add comprehensive logging and error handling
- Performance tuning (map sizes, sampling rates)
- Documentation (README, API docs, runbooks)
- CI/CD pipeline
- Load testing and optimization

## References

### loxilb Files Studied
- [loxilb-ebpf/common/common.mk](../loxilb-ebpf/common/common.mk) - Build system
- [loxilb-ebpf/kernel/llb_kern_cdefs.h](../loxilb-ebpf/kernel/llb_kern_cdefs.h) - Map definitions
- [loxilb-ebpf/kernel/loxilb_libdp.c](../loxilb-ebpf/kernel/loxilb_libdp.c) - C library
- [pkg/loxinet/dpebpf_linux.go](../pkg/loxinet/dpebpf_linux.go) - Go-eBPF bridge
- [main.go](../main.go) - Initialization flow
- [Makefile](../Makefile) - Top-level build

### External References
- [libbpf Documentation](https://libbpf.readthedocs.io/)
- [eBPF Developer Tutorial](https://ebpf.io/what-is-ebpf/)
- [NVML Documentation](https://docs.nvidia.com/deploy/nvml-api/)
- [BPF CO-RE (Compile Once - Run Everywhere)](https://nakryiko.com/posts/bpf-portability-and-co-re/)

## Critical Enhancements After Review

Based on comprehensive review (see [07_COMPREHENSIVE_REVIEW.md](./07_COMPREHENSIVE_REVIEW.md)), the following enhancements are **required**:

### 🔴 High Priority Enhancements

1. **Direct LoxiLB Integration API**
   - Replace Prometheus-only approach with gRPC service
   - Real-time endpoint health queries
   - Streaming health updates
   - See [09_LOXILB_INTEGRATION_DESIGN.md](./09_LOXILB_INTEGRATION_DESIGN.md)

2. **GPU Health Scoring Algorithm**
   - Composite scoring considering multiple factors
   - Handles silent degradation scenarios
   - Predictive failure detection
   - See [08_FAILURE_SCENARIOS.md](./08_FAILURE_SCENARIOS.md)

3. **Userspace uprobe Hooks (Instead of kprobes)**
   ```c
   // More stable across driver versions
   SEC("uprobe/libcuda.so:cudaMalloc")
   SEC("uprobe/libcudart.so:cudaLaunchKernel")
   ```

4. **Pod → Endpoint IP Mapping**
   - Correlate K8s pods with loxilb endpoints
   - Enable per-tenant GPU tracking
   - Support for conversation-based routing

### 🟡 Medium Priority Enhancements

1. **Failure Detection for Running Pods**
   - ECC error monitoring
   - Thermal throttle detection
   - PCIe bandwidth degradation
   - Memory fragmentation tracking

2. **Canary Computations**
   - Periodic GPU correctness validation
   - Detect silent computation errors
   - Automatic quarantine on failure

3. **Cascade Failure Prevention**
   - Detect failure patterns early
   - Gradual traffic reduction
   - Prevent cluster-wide impact

## Questions for Review

Before starting implementation, confirm:

1. ✅ **Separate repository**: `netlox-dev/loxilb-gpu-mon` or under loxilb org?
2. ✅ **License**: Same as loxilb (Apache 2.0)?
3. ✅ **Target GPU vendors**: NVIDIA only, or AMD ROCm too?
4. ✅ **Minimum kernel version**: 5.8+ (for RINGBUF) or 5.4+ (for PERF_ARRAY)?
5. ✅ **Container base image**: Ubuntu 22.04 with NVIDIA drivers?
6. ✅ **API authentication**: None, basic auth, or token-based?
7. ✅ **Data retention**: Real-time only, or store history?
8. 🆕 **Integration protocol**: gRPC (recommended) or REST API?
9. 🆕 **Health check frequency**: 100ms for critical, 1s for normal?
10. 🆕 **Quarantine policy**: Automatic or require manual approval?

---

**Status**: Architecture validated with critical enhancements identified. Implementation should prioritize direct loxilb integration and health scoring. Follow the enhanced sprint plan incorporating review findings.
