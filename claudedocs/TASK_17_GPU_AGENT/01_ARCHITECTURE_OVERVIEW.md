# GPU Monitoring Agent - Architecture Overview

## Project Goal
Create a **lightweight, high-performance GPU monitoring agent** that enables **intelligent LLM workload routing** by providing:

1. **Real-time GPU capacity metrics** for routing decisions (not just queue depth)
2. **Request-level GPU correlation** (HTTP request → vLLM process → GPU execution)
3. **vLLM-aware observability** (KV cache, batching, scheduling insights)
4. **Multi-tenant GPU accounting** (per-pod, per-conversation resource tracking)
5. **Cross-layer troubleshooting** (network → application → GPU correlation)

**NOTE**: This is a **monitoring agent only** - no data plane functions (no packet forwarding, NAT, routing). It collects metrics via eBPF and exports them to the **loxilb load balancer** for intelligent routing decisions.

## Key Requirements
1. **Lightweight**: < 2% CPU overhead, ~150MB memory footprint
2. **High-Performance**: eBPF-first design, sub-millisecond metric collection
3. **Correlation-Ready**: Integration with loxilb conversation tracking
4. **K8s Native**: Deploy as DaemonSet on GPU nodes
5. **AI-Meaningful Metrics**: vLLM batch efficiency, KV cache state, per-request GPU usage

## Design Principles

### 1. Plugin-Based Hardware Abstraction (Multi-Vendor Support)

**Goal**: Support NVIDIA, AMD, Intel, AWS Trainium/Inferentia, and future accelerators without code changes

**Architecture Pattern**:
```go
// Hardware abstraction interface
type GPUDriver interface {
    // Lifecycle
    Init(config DriverConfig) error
    Close() error
    
    // Device discovery
    GetDeviceCount() (int, error)
    GetDeviceInfo(deviceID int) (*DeviceInfo, error)
    
    // Metrics collection
    GetDeviceMemory(deviceID int) (*MemoryInfo, error)
    GetDeviceUtilization(deviceID int) (*UtilizationInfo, error)
    GetRunningProcesses(deviceID int) ([]*ProcessInfo, error)
    
    // eBPF integration (optional - driver-specific)
    GeteBPFHookPoints() []eBPFHook
    LoadeBPFPrograms() error
}

// Plugin registry
type DriverRegistry struct {
    drivers map[string]GPUDriver
}

func (r *DriverRegistry) Register(name string, driver GPUDriver) {
    r.drivers[name] = driver
}

func (r *DriverRegistry) Auto() GPUDriver {
    // Auto-detect available hardware
    if nvmlAvailable() { return r.drivers["nvidia"] }
    if rocmAvailable() { return r.drivers["amd"] }
    if neuronAvailable() { return r.drivers["aws-trainium"] }
    return r.drivers["mock"] // For testing
}
```

**Supported Drivers** (Phase 5+):

| Driver           | API                         | eBPF Hooks            | Status              |
| ---------------- | --------------------------- | --------------------- | ------------------- |
| **NVIDIA**       | NVML (libnvidia-ml.so)      | uprobes on libcuda.so | ✅ Phase 1           |
| **AMD**          | ROCm SMI (librocm_smi64.so) | uprobes on libhip.so  | 🟡 Phase 5          |
| **Intel Gaudi**  | Synapse AI (libsynapse.so)  | Driver ioctl tracing  | 🟡 Phase 5          |
| **AWS Trainium** | Neuron Runtime (libnrt.so)  | Neuron profiler API   | 🟡 Phase 6          |
| **Google TPU**   | TPU Runtime (libtpu.so)     | XLA profiler hooks    | 🟡 Phase 6          |
| **Mock Driver**  | No hardware required        | Memory simulator      | ✅ Phase 1 (testing) |

**Plugin Loading Strategy**:
```go
// main.go
func main() {
    registry := NewDriverRegistry()
    
    // Register available drivers (compile-time or dynamic loading)
    registry.Register("nvidia", nvidia.NewNVMLDriver())
    registry.Register("amd", amd.NewROCmDriver())
    registry.Register("aws-trainium", aws.NewNeuronDriver())
    registry.Register("mock", mock.NewMockDriver())
    
    // Auto-detect or use config
    driver := registry.Auto()
    if driver == nil {
        log.Fatal("No GPU hardware detected")
    }
    
    monitor := NewGPUMonitor(driver)
    monitor.Start()
}
```

### 2. Pod-Level GPU Monitoring (Endpoint Granularity)

**Critical Architectural Principle**: Monitor at **pod/endpoint level**, not node level

**Why Pod-Level Monitoring:**
- LoxiLB routes to **pod IPs (endpoints)**, not node IPs
- Kubernetes pins **specific GPUs to specific pods** (e.g., Pod A → GPU 0, Pod B → GPU 1)
- A node with 8 GPUs may run 8 different vLLM pods
- Need accurate mapping: **endpoint IP → pod → GPU devices → health metrics**

**Implementation Strategy**: **Hybrid DaemonSet + Kubelet Pod Resources API**

```go
// Pod-to-GPU mapping via Kubelet Pod Resources API
import (
    podresourcesapi "k8s.io/kubelet/pkg/apis/podresources/v1"
)

type PodGPUMapping struct {
    PodIP       string        // LoxiLB endpoint IP
    PodName     string
    PodUID      string
    Namespace   string
    GPUDevices  []int         // Which GPUs this pod uses (e.g., [0, 1])
    CgroupPath  string        // For process correlation
}

type GPUAgent struct {
    // One agent per node (DaemonSet)
    nodeName       string
    podMappings    map[string]*PodGPUMapping  // podIP -> mapping
    gpuMetrics     map[int]*GPUMetrics        // gpuID -> device metrics
    
    // Kubelet Pod Resources API client
    podResourcesClient podresourcesapi.PodResourcesListerClient
    k8sClient          kubernetes.Interface
}

func (a *GPUAgent) DiscoverPodGPUMappings() error {
    // Query Kubelet's Pod Resources API for GPU assignments
    resp, err := a.podResourcesClient.List(context.Background(), 
        &podresourcesapi.ListPodResourcesRequest{})
    
    for _, podResource := range resp.GetPodResources() {
        for _, container := range podResource.GetContainers() {
            for _, device := range container.GetDevices() {
                if device.ResourceName == "nvidia.com/gpu" {
                    // device.DeviceIds contains actual GPU device IDs
                    podIP := a.getPodIP(podResource.Name, podResource.Namespace)
                    
                    a.podMappings[podIP] = &PodGPUMapping{
                        PodIP:      podIP,
                        PodName:    podResource.Name,
                        PodUID:     podResource.Uid,
                        Namespace:  podResource.Namespace,
                        GPUDevices: convertDeviceIDs(device.DeviceIds),
                        CgroupPath: getPodCgroupPath(podResource),
                    }
                }
            }
        }
    }
    return nil
}

// LoxiLB queries for specific endpoint health
func (a *GPUAgent) GetEndpointHealth(endpointIP string) (*GPUEndpointHealth, error) {
    // Find which GPU(s) this endpoint uses
    mapping, exists := a.podMappings[endpointIP]
    if !exists {
        return nil, fmt.Errorf("unknown endpoint: %s", endpointIP)
    }
    
    // Aggregate health from pod's assigned GPUs
    health := &GPUEndpointHealth{
        EndpointIP: endpointIP,
        PodName:    mapping.PodName,
        GPUDevices: mapping.GPUDevices,
    }
    
    for _, gpuID := range mapping.GPUDevices {
        metrics := a.gpuMetrics[gpuID]
        health.aggregate(metrics)
    }
    
    // Add pod-specific metrics (process-level from eBPF)
    podMetrics := a.getProcessMetricsForPod(mapping.CgroupPath)
    health.ActiveRequests = podMetrics.ActiveRequests
    health.GPUMemoryUsed = podMetrics.GPUMemoryAllocated
    
    return health, nil
}
```

**Benefits of Hybrid Approach:**
- ✅ **Accurate endpoint mapping**: Kubelet API gives authoritative pod→GPU assignments
- ✅ **Resource efficient**: One agent per node, not one per pod
- ✅ **Multi-GPU support**: Handles pods using multiple GPUs (e.g., tensor parallelism)
- ✅ **Standard Kubernetes**: Uses official Pod Resources API, not heuristics
- ✅ **Comprehensive monitoring**: Correlates pod-level + GPU-level + node-level metrics

**DaemonSet Deployment Strategy:**
```yaml
apiVersion: apps/v1
kind: DaemonSet
metadata:
  name: gpu-health-agent
spec:
  selector:
    matchLabels:
      app: gpu-health-agent
  template:
    spec:
      hostNetwork: true
      hostPID: true
      nodeSelector:
        nvidia.com/gpu: "true"  # Only GPU nodes
      containers:
      - name: agent
        volumeMounts:
        - name: kubelet-pod-resources
          mountPath: /var/lib/kubelet/pod-resources
          readOnly: true
      volumes:
      - name: kubelet-pod-resources
        hostPath:
          path: /var/lib/kubelet/pod-resources
      serviceAccountName: gpu-agent
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: gpu-agent
rules:
- apiGroups: [""]
  resources: ["pods", "nodes"]
  verbs: ["get", "list", "watch"]
```

### 3. eBPF-First Architecture (Maximum Performance)
- **Push logic into kernel space**: All metric collection, filtering, and aggregation in eBPF
- **Minimize context switches**: Reduce userspace transitions
- **Per-CPU maps**: Lock-free statistics for high concurrency
- **Ring buffers**: Efficient event streaming to userspace
- **In-kernel aggregation**: Process-level metrics aggregated in eBPF before export
- **Driver-agnostic eBPF maps**: Common schema works across NVIDIA/AMD/NPU
- **Pod-cgroup correlation**: eBPF traces processes by cgroup for pod attribution

### 4. Reuse loxilb Framework
```
loxilb-gpu-mon/
├── gpu-ebpf/           # NEW: GPU monitoring BPF programs
│   ├── kernel/
│   │   ├── gpu_mon.c        # Main GPU monitoring eBPF program (driver-agnostic)
│   │   ├── gpu_kern_cdefs.h # GPU-specific map definitions
│   │   ├── gpu_libdp.c      # GPU datapath library (C wrapper)
│   │   └── cgroup_tracker.c # Pod cgroup correlation (NEW)
│   ├── drivers/        # NEW: Driver-specific eBPF hooks
│   │   ├── nvidia/
│   │   │   ├── cuda_hooks.c      # uprobes for libcuda.so
│   │   │   └── nvidia_common.h   # NVIDIA-specific structures
│   │   ├── amd/
│   │   │   ├── hip_hooks.c       # uprobes for libhip.so
│   │   │   └── rocm_common.h     # AMD-specific structures
│   │   └── aws/
│   │       ├── neuron_hooks.c    # AWS Neuron runtime hooks
│   │       └── neuron_common.h   # Trainium-specific structures
│   ├── common/
│   │   ├── gpu_common.h     # Shared structures (kernel-userspace)
│   │   ├── driver_api.h     # Driver abstraction layer
│   │   └── pod_types.h      # Pod-GPU mapping types (NEW)
│   └── libbpf/         # KEEP: libbpf library (submodule)
│
├── pkg/
│   ├── gpumon/         # NEW: GPU monitoring logic
│   │   ├── gpuebpf_linux.go    # eBPF map interaction (CGO)
│   │   ├── collector.go        # Metric collection orchestration
│   │   ├── driver.go           # Driver interface definition
│   │   ├── registry.go         # Driver plugin registry
│   │   ├── pod_correlator.go   # Pod-GPU mapping logic (NEW)
│   │   └── endpoint_tracker.go # Endpoint health tracking (NEW)
│   ├── k8s/            # NEW: Kubernetes integration
│   │   ├── pod_resources.go    # Kubelet Pod Resources API client (NEW)
│   │   ├── client.go           # K8s API client
│   │   └── watcher.go          # Pod/endpoint event watcher
│   ├── drivers/        # NEW: Driver implementations
│   │   ├── nvidia/
│   │   │   ├── nvml.go       # NVIDIA NVML driver
│   │   │   ├── nvml_test.go
│   │   │   └── cuda_uprobe.go # CUDA userspace hooks
│   │   ├── amd/
│   │   │   ├── rocm.go       # AMD ROCm driver
│   │   │   └── hip_uprobe.go # HIP userspace hooks
│   │   ├── aws/
│   │   │   └── neuron.go     # AWS Neuron runtime driver
│   │   ├── mock/
│   │   │   └── mock.go       # Mock driver for testing
│   │   └── common/
│   │       └── types.go      # Common types across drivers
│   └── loxinet/        # MINIMAL: Only base infrastructure
│       └── dpbroker.go       # Interface for datapath
│
├── api/                # KEEP & MODIFY: REST API framework
│   ├── swagger.yml     # NEW: GPU metrics API spec with endpoint APIs
│   └── restapi/
│
├── manifests/          # K8s DaemonSet YAML
│   ├── daemonset-nvidia.yaml     # NVIDIA GPU nodes
│   ├── daemonset-amd.yaml        # AMD GPU nodes
│   ├── daemonset-aws.yaml        # AWS Trainium nodes
│   ├── configmap.yaml            # Driver configuration
│   ├── rbac.yaml                 # RBAC for Pod Resources API (NEW)
│   └── service.yaml              # Service for agent endpoints (NEW)
│
├── configs/            # NEW: Driver configurations
│   ├── nvidia.yaml     # NVIDIA driver config
│   ├── amd.yaml        # AMD driver config
│   └── aws.yaml        # AWS driver config
│
└── Makefile           # KEEP & MODIFY: Build system with driver targets
```

### 3. What to Remove from loxilb
**Network Data Plane Components** (NOT NEEDED):
- Connection tracking (CT maps)
- NAT/Load balancing (nat_map, nat_ep_map)
- Routing tables (rt_v4_map, rt_v6_map)
- Firewall rules (fw_v4_map, fw_v6_map)
- MAC/TMAC learning (smac_map, dmac_map, tmac_map)
- Flow caching (fc_v4_map)
- Session tracking (sess_v4_map)
- XDP packet forwarding logic

**Keep Only**:
- eBPF infrastructure (map handling, loading, BPF skeleton generation)
- Build system (Makefile, common.mk)
- Go-C interop patterns (CGO bindings)
- API framework (Swagger, REST handlers)
- Logging and error handling

## Performance Optimization Strategy

### eBPF Side (Maximum Performance)
```c
// Use per-CPU maps for lock-free statistics
struct {
    __uint(type, BPF_MAP_TYPE_PERCPU_HASH);
    __type(key, struct gpu_proc_key);
    __type(value, struct gpu_proc_stats);
    __uint(max_entries, 10000);
} gpu_proc_stats_map SEC(".maps");

// Ring buffer for efficient event streaming (kernel 5.8+)
struct {
    __uint(type, BPF_MAP_TYPE_RINGBUF);
    __uint(max_entries, 1 << 24); // 16MB ring buffer
} gpu_events_ringbuf SEC(".maps");

// In-kernel aggregation to reduce data transfer
BPF_PROG(gpu_metric_collector, struct trace_event_raw_nvme_sq *ctx)
{
    struct gpu_proc_stats *stats = bpf_map_lookup_elem(&gpu_proc_stats_map, &key);
    if (stats) {
        // Aggregate in kernel - no userspace trip needed
        stats->gpu_utilization_sum += gpu_util;
        stats->sample_count++;
    }
}
```

### Go Side (Minimal Overhead)
```go
// Poll eBPF maps only when needed
type DpGpuMonH struct {
    ticker *time.Ticker
    ringBufReader *ringbuf.Reader
    gpuStatsMapFD int
    gpuProcMapFD  int
    gpuEventMapFD int
}

// Use bulk map operations to reduce syscalls
func (dp *DpGpuMonH) CollectMetrics() {
    // Read per-CPU maps and aggregate in Go
    var key C.struct_gpu_proc_key
    var values []*C.struct_gpu_proc_stats
    C.bpf_map_lookup_batch(dp.gpuProcMapFD, &key, values)
}
```

## Data Sources Architecture

**Critical Design Principle**: GPU agent is a **data aggregator**, not a monolithic monitoring system. It reads from **3 independent data sources**:

### Data Source 1: Kernel eBPF (Built-in)
- **What**: kprobes/uprobes on CUDA/driver functions
- **Provides**: Per-process GPU memory, kernel launch counts, process-level metrics
- **Implementation**: eBPF programs loaded by GPU agent itself
- **Maps location**: `/sys/fs/bpf/gpu_*`

### Data Source 2: bpftime (Optional, Standalone)
- **What**: GPU-internal observability (runs inside GPU kernels)
- **Provides**: Warp utilization, memory stalls, SM occupancy, per-request GPU metrics
- **Implementation**: **Separate process/container**, runs independently
- **Maps location**: `/sys/fs/bpf/bpftime/*`
- **Integration**: GPU agent reads bpftime's pinned eBPF maps via standard BPF syscalls
- **Deployment**: Sidecar container or separate DaemonSet

### Data Source 3: NVML (Vendor Library)
- **What**: Device-level hardware metrics
- **Provides**: Temperature, power, throttling, total memory, utilization
- **Implementation**: Direct library calls via CGO
- **API**: libnvidia-ml.so (NVIDIA), librocm_smi64.so (AMD), etc.

### Aggregation Flow

```
┌──────────────────────────────────────────────────────────┐
│                  GPU Worker Node                         │
│                                                          │
│  Data Source 1: Kernel eBPF (managed by GPU agent)      │
│  ┌────────────────────────────────────────────────┐     │
│  │ eBPF Programs                                  │     │
│  │ - kprobe/cudaMalloc → track memory per PID     │     │
│  │ - kprobe/cudaLaunchKernel → track launches     │     │
│  │ Maps: /sys/fs/bpf/gpu_proc_stats_map, etc.    │     │
│  └────────────────────────────────────────────────┘     │
│                                                          │
│  Data Source 2: bpftime (standalone process)            │
│  ┌────────────────────────────────────────────────┐     │
│  │ bpftime Runtime (runs independently)           │     │
│  │ - Injects eBPF into GPU kernels via LD_PRELOAD│     │
│  │ - Collects warp-level, SM-level metrics       │     │
│  │ Maps: /sys/fs/bpf/bpftime/gpu_metrics_map, etc│     │
│  │ Lifecycle: Managed separately (sidecar/pod)   │     │
│  └────────────────────────────────────────────────┘     │
│                                                          │
│  Data Source 3: NVML Library                            │
│  ┌────────────────────────────────────────────────┐     │
│  │ libnvidia-ml.so (vendor library)               │     │
│  │ - Polled every 1-5s by GPU agent              │     │
│  │ - Temperature, power, ECC errors               │     │
│  └────────────────────────────────────────────────┘     │
│                                                          │
│           ▲           ▲           ▲                     │
│           │           │           │                     │
│           └───────────┴───────────┘                     │
│                       │                                 │
│  ┌─────────────────────────────────────────────────┐    │
│  │  GPU Agent (Data Aggregator)                   │    │
│  │                                                 │    │
│  │  • Reads kernel eBPF maps (/sys/fs/bpf/gpu_*)  │    │
│  │  • Reads bpftime maps (/sys/fs/bpf/bpftime/*)  │    │
│  │    (if bpftime is running)                     │    │
│  │  • Polls NVML every 1-5s                       │    │
│  │  • Correlates all 3 sources by PID, timestamp  │    │
│  │  • Exposes unified REST API                    │    │
│  │                                                 │    │
│  │  GET /gpu/worker/{ip}/health                   │    │
│  │  {                                              │    │
│  │    // From kernel eBPF                         │    │
│  │    "pid": 12345,                               │    │
│  │    "gpu_memory_allocated": "8.5 GB",          │    │
│  │                                                 │    │
│  │    // From NVML                                │    │
│  │    "gpu_temperature": 78.5,                   │    │
│  │    "gpu_power": 320,                          │    │
│  │                                                 │    │
│  │    // From bpftime (if available)              │    │
│  │    "warp_utilization": 0.85,                  │    │
│  │    "memory_stall_pct": 0.12,                  │    │
│  │    "sm_occupancy": 0.75                       │    │
│  │  }                                              │    │
│  └─────────────────────────────────────────────────┘    │
└──────────────────────────────────────────────────────────┘
```

**Key Benefits of This Architecture**:
- ✅ **Loose coupling**: bpftime can be disabled without breaking GPU agent
- ✅ **Independent lifecycle**: bpftime can be updated/restarted independently
- ✅ **Graceful degradation**: If bpftime fails, agent still works with kernel eBPF + NVML
- ✅ **Standard interfaces**: All data sources use BPF maps or standard APIs
- ✅ **Single API endpoint**: loxilb only talks to GPU agent, not multiple services

## Data Flow: Intelligent Routing Architecture

```
┌─────────────────────────────────────────────────────────────────────┐
│                        Client Requests                              │
└────────────────────────────┬────────────────────────────────────────┘
                             │ HTTP/QUIC
                             ▼
┌─────────────────────────────────────────────────────────────────────┐
│                    loxilb Load Balancer                             │
│  - Receives incoming LLM requests                                   │
│  - Tracks conversation_id (from sockproxy)                          │
│  - Queries GPU agent for routing decision                           │
│  - Routes to best GPU worker based on:                              │
│    * Available GPU memory                                           │
│    * KV cache capacity                                              │
│    * Queue depth + GPU health                                       │
│    * Session affinity (conversation → GPU)                          │
└────────────────────────────┬────────────────────────────────────────┘
                             │ Routes to selected worker
                             ▼
┌─────────────────────────────────────────────────────────────────────┐
│                      GPU Worker Node                                │
│  ┌──────────────────────────────────────────────────────────────┐   │
│  │  vLLM Inference Server (userspace)                           │   │
│  │  - Receives request                                          │   │
│  │  - Queues request                                            │   │
│  │  - Allocates GPU memory                                      │   │
│  │  - Launches CUDA kernels                                     │   │
│  └──────────────┬───────────────────────────────────────────────┘   │
│                 │ cudaMalloc, cudaLaunchKernel, etc.                │
│                 ▼                                                   │
│  ┌──────────────────────────────────────────────────────────────┐   │
│  │  GPU Driver & CUDA Runtime (kernel space)                    │   │
│  └──────────────┬───────────────────────────────────────────────┘   │
│                 │ kprobes/uprobes                                   │
│                 ▼                                                   │
│  ┌──────────────────────────────────────────────────────────────┐   │
│  │  eBPF Programs (our monitoring agent)                        │   │
│  │  ┌────────────────────────────────────────────────────────┐  │   │
│  │  │ GPU Hooks (kprobes):                                   │  │   │
│  │  │ - cudaMalloc/cudaFree → track memory per PID           │  │   │
│  │  │ - cudaLaunchKernel → track GPU execution per PID       │  │   │
│  │  │ - nv_* driver functions → GPU-level events             │  │   │
│  │  └────────────────────────────────────────────────────────┘  │   │
│  │  ┌────────────────────────────────────────────────────────┐  │   │
│  │  │ vLLM Hooks (uprobes - OPTIONAL):                       │  │   │
│  │  │ - vllm.scheduler.schedule() → batch formation          │  │   │
│  │  │ - vllm.cache.get_block() → KV cache access             │  │   │
│  │  │ - vllm.executor.execute_model() → execution timing     │  │   │
│  │  └────────────────────────────────────────────────────────┘  │   │
│  │                                                              │   │
│  │  ┌────────────────────────────────────────────────────────┐  │   │
│  │  │ eBPF Maps (kernel space storage):                      │  │   │
│  │  │ - gpu_proc_stats_map: PID → GPU usage                  │  │   │
│  │  │ - gpu_routing_capacity_map: GPU_ID → capacity          │  │   │
│  │  │ - request_correlation_map: request_id → GPU state      │  │   │
│  │  │ - conversation_gpu_map: conversation_id → GPU affinity │  │   │
│  │  └────────────────────────────────────────────────────────┘  │   │
│  └──────────────┬───────────────────────────────────────────────┘   │
│                 │ read maps (every 1-5s)                            │
│                 ▼                                                   │
│  ┌──────────────────────────────────────────────────────────────┐   │
│  │  Go Userspace Agent                                          │   │
│  │  - Poll eBPF maps                                            │   │
│  │  - Aggregate per-CPU stats                                   │   │
│  │  - Query NVML (temperature, power, throttling)               │   │
│  │  - Correlate with K8s metadata (pod, namespace)              │   │
│  │  - Calculate routing scores                                  │   │
│  │  - Expose REST API + Prometheus metrics                      │   │
│  └──────────────┬───────────────────────────────────────────────┘   │
└─────────────────┼───────────────────────────────────────────────────┘
                  │ HTTP/Prometheus
                  ▼
┌─────────────────────────────────────────────────────────────────────┐
│  loxilb Load Balancer (routing logic)                               │
│  - GET /gpu/capacity → real-time GPU availability                   │
│  - GET /gpu/worker/{ip}/stats → per-worker metrics                  │
│  - POST /gpu/correlation → report request→GPU mapping               │
│  - Prometheus metrics for observability                             │
└─────────────────────────────────────────────────────────────────────┘
```

**Key Integration Points:**
1. **loxilb queries GPU agent** before routing decisions
2. **GPU agent reports correlation** (request_id → GPU usage) back to loxilb
3. **Shared conversation_id** from loxilb sockproxy enables session affinity
4. **No data plane in agent** - purely monitoring/collection

## Metrics Collection Strategy

### Three-Layer Approach: eBPF + NVML + vLLM Integration

#### Layer 1: eBPF Kernel Hooks (Core Capability)
**What eBPF CAN collect via kprobes:**
- ✅ Per-process GPU memory allocation/free (PID → GPU memory)
- ✅ CUDA kernel launches per process (PID → kernel count)
- ✅ GPU execution time per process (kernel start → kernel end)
- ✅ GPU page faults and DMA transfers
- ✅ PCIe data transfer volume (H2D/D2H)
- ✅ Process-to-GPU device mapping (PID → GPU_ID)

**What eBPF CANNOT collect:**
- ❌ vLLM-specific metrics (batch size, KV cache - needs uprobes)
- ❌ GPU temperature, power (needs NVML)
- ❌ Request-level correlation (needs integration with loxilb)

#### Layer 2: NVML Polling (Device-Level Metrics)
**Collected via NVIDIA Management Library:**
- GPU temperature, power consumption, clock frequencies
- Overall GPU utilization (not per-process)
- ECC errors, throttling state
- Total memory info (total/free/used)
- PCIe bandwidth utilization

**Polling frequency:** Every 1-5 seconds (low overhead)

#### Layer 3: vLLM Integration (OPTIONAL - Higher Value)
**Option A: Parse vLLM Prometheus metrics (easiest)**
- Poll vLLM's `/metrics` endpoint
- Get: queue depth, throughput, latency (p50/p99)
- **Limitation:** Still no per-request correlation

**Option B: Python uprobes on vLLM (advanced)**
```c
// Hook vLLM Python functions via uprobes
SEC("uprobe/python3/vllm.scheduler.Scheduler.schedule")
int trace_vllm_schedule(struct pt_regs *ctx) {
    // Extract batch_size, num_requests from Python objects
    // Requires USDT probes or manual symbol resolution
}
```
- ✅ Capture batch formation, KV cache ops, scheduling decisions
- ⚠️ More complex: requires vLLM instrumentation

**Option C: Modify vLLM to report to agent (best correlation)**
- Add instrumentation to vLLM to call agent API
- Report: `request_id, batch_id, kv_cache_blocks, etc.`
- Enables perfect correlation

#### Layer 4: Correlation with loxilb (The Differentiator)
**How correlation works:**
1. loxilb assigns `request_id` to incoming request
2. loxilb passes `request_id` in HTTP header to vLLM worker
3. vLLM worker reports `request_id` to local GPU agent
4. GPU agent correlates `request_id` → PID → GPU usage via eBPF
5. GPU agent reports back to loxilb: "request_id X used Y GB on GPU Z"

**This enables:**
- ✅ Request-level GPU usage tracking
- ✅ Per-conversation GPU memory accounting
- ✅ Intelligent routing based on actual GPU state
- ✅ Full request tracing: HTTP → vLLM → GPU → response

### Combined Metrics Output

```go
// What the agent exposes via API
type GPUWorkerMetrics struct {
    // From eBPF (real-time, per-process)
    ProcessGPUUsage map[int]ProcessGPUStats  // PID → GPU usage
    
    // From NVML (device-level)
    GPUTemperature  float64
    GPUPower        float64
    Throttling      bool
    
    // From vLLM (application-level)
    QueueDepth      int32
    ActiveRequests  int32
    
    // Computed (for routing)
    AvailableGPUMemory    uint64  // Total - allocated
    EstimatedCapacity     float32 // Routing score (0.0-1.0)
    RecommendedForRouting bool
}
```

## Deployment Model

### K8s DaemonSet
```yaml
apiVersion: apps/v1
kind: DaemonSet
metadata:
  name: loxilb-gpu-mon
  namespace: monitoring
spec:
  selector:
    matchLabels:
      app: loxilb-gpu-mon
  template:
    spec:
      hostNetwork: true
      hostPID: true
      nodeSelector:
        nvidia.com/gpu: "true"  # Only on GPU nodes
      containers:
      - name: gpu-mon
        image: ghcr.io/netlox-dev/loxilb-gpu-mon:latest
        securityContext:
          privileged: true  # Required for eBPF
          capabilities:
            add: ["SYS_ADMIN", "SYS_RESOURCE"]
        volumeMounts:
        - name: bpffs
          mountPath: /sys/fs/bpf
        - name: debugfs
          mountPath: /sys/kernel/debug
        - name: nvidia
          mountPath: /usr/local/nvidia
      volumes:
      - name: bpffs
        hostPath:
          path: /sys/fs/bpf
      - name: debugfs
        hostPath:
          path: /sys/kernel/debug
      - name: nvidia
        hostPath:
          path: /usr/local/nvidia
```

## Build System Modifications

### What Stays from loxilb
```makefile
# From loxilb-ebpf/common/common.mk
CLANG := clang-14
BPFTOOL := bpftool
LIBBPF_DIR := ../libbpf/src/

# Compilation flags
BPF_CFLAGS := -target bpf -D__TARGET_ARCH_x86 -O2 -g

# Keep BTF generation, skeleton generation
%.skel.h: %.o
	$(BPFTOOL) gen skeleton $< > $@
```

### New GPU-Specific Flags
```makefile
# GPU monitoring flags
GPU_CFLAGS := -DHAVE_GPU_MON=1 -DHAVE_NVML=1

# No need for network features
# Removed: -DHAVE_DP_FC=1 -DHAVE_DP_CT_SYNC=1 etc.
```

## Next Steps
1. Define eBPF map structures for GPU metrics
2. Design kprobe attachment points for NVIDIA driver
3. Create Swagger API spec for GPU metrics
4. Implement Go collector with NVML integration
5. Build DaemonSet manifest and Helm chart
