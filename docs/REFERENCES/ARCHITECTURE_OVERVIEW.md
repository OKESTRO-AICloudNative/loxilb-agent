# loxilb-ebpf-agent: Architecture Overview

**Version:** 1.0  
**Date:** January 27, 2026  
**Status:** Production-Ready Core + Experimental Extensions

## Table of Contents

1. [System Overview](#system-overview)
2. [Architecture Layers](#architecture-layers)
3. [Component Interactions](#component-interactions)
4. [Data Flow](#data-flow)
5. [Technology Stack](#technology-stack)
6. [Deployment Models](#deployment-models)
7. [Performance Characteristics](#performance-characteristics)
8. [Future Roadmap](#future-roadmap)

---

## System Overview

### Purpose

The **loxilb-ebpf-agent** is a GPU-aware observability agent designed to provide intelligent load balancing for GPU-accelerated applications in the loxilb ecosystem. It bridges the gap between high-level application behavior and low-level GPU resource utilization, enabling:

- **Real-time correlation** between HTTP requests, processes, GPU allocations, and device state
- **Intelligent routing** by providing GPU capacity data for loxilb routing decisions
- **Multi-tenant tracking** with per-pod, per-namespace GPU usage attribution
- **Proactive health management** detecting GPU throttling, OOM risks, and hardware degradation

### Key Innovations

1. **Hybrid Monitoring**: Combines eBPF kernel-side probes, NVML device metrics, and optional bpftime GPU kernel instrumentation
2. **Zero-Copy IPC**: Shared memory pub/sub system for high-performance event delivery
3. **Production-Ready Fallback**: Multiple probe strategies (kprobe, uprobe, hybrid) with automatic failover
4. **Kubernetes-Native**: Designed for containerized GPU workloads with namespace attribution

---

## Architecture Layers

The agent implements a **three-layer monitoring architecture**, each providing different levels of observability and deployment trade-offs:

### Layer 1: Host-Side eBPF (Production Ready ✅)

**Technology:** Linux eBPF with libbpf  
**Status:** Production-ready, recommended for all deployments  
**Attachment Point:** User-space CUDA Runtime API (libcudart.so)

**Capabilities:**
- Monitors CUDA API calls: `cudaMalloc`, `cudaFree`, `cudaLaunchKernel`, `cudaMemcpy`, etc.
- Per-process tracking with PID/namespace attribution
- Works for **all GPU processes** without modification
- Lock-free per-CPU maps for high throughput

**Implementation:**
```
┌─────────────────────────────────────────────────────────┐
│           GPU-Accelerated Application (vLLM)            │
│                                                         │
│  ┌────────────────────────────────────────────────┐     │
│  │           CUDA Runtime (libcudart.so)          │     │
│  │  ┌───────────────────────────────────────────┐ │     │
│  │  │ cudaMalloc() ←─── eBPF uprobe             │ │     │
│  │  │ cudaFree()   ←─── eBPF uprobe             │ │     │
│  │  │ cudaLaunchKernel() ←─── eBPF uprobe       │ │     │
│  │  └───────────────────────────────────────────┘ │     │
│  └────────────────────────────────────────────────┘     │
└─────────────────────────────────────────────────────────┘
                        │
                        │ BPF Ringbuffer
                        ↓
┌─────────────────────────────────────────────────────────┐
│           eBPF Programs (Kernel Space)                  │
│  ┌────────────────────────────────────────────────┐     │
│  │  BPF Maps (Per-CPU Hash Maps)                  │     │
│  │  • process_gpu_stats[PID] → GPUMetrics         │     │
│  │  • memory_allocations[PID][Addr] → Size        │     │
│  │  • kernel_executions[PID] → Count              │     │
│  └────────────────────────────────────────────────┘     │
└─────────────────────────────────────────────────────────┘
                        │
                        │ bpf() syscall
                        ↓
┌─────────────────────────────────────────────────────────┐
│          loxilb-ebpf-agent (User Space - Go)            │
└─────────────────────────────────────────────────────────┘
```

**Key Files:**
- [gpu-ebpf/programs/gpu_device_trace.bpf.c](../gpu-ebpf/programs/gpu_device_trace.bpf.c) - eBPF program
- [pkg/gpumon/gpuebpf_linux.go](../pkg/gpumon/gpuebpf_linux.go) - Go integration
- [pkg/gpumon/types_linux.go](../pkg/gpumon/types_linux.go) - Type definitions

### Layer 2: NVML Device Metrics (Production Ready ✅)

**Technology:** NVIDIA Management Library (NVML)  
**Status:** Production-ready, recommended for all deployments  
**Attachment Point:** GPU hardware via NVIDIA driver

**Capabilities:**
- Device-level metrics: temperature, power consumption, clock speeds
- Memory usage: total, used, free
- GPU utilization percentage
- ECC errors, throttling events
- PCIe throughput
- Process-to-GPU attribution

**Implementation:**
```
┌─────────────────────────────────────────────────────────┐
│              NVIDIA GPU Hardware                        │
│  ┌────────────────────────────────────────────────┐     │
│  │  GPU 0: RTX 4090                               │     │
│  │  • Temperature: 65°C                           │     │
│  │  • Power: 320W / 450W                          │     │
│  │  • Memory: 18GB / 24GB                         │     │
│  │  • Utilization: 87%                            │     │
│  └────────────────────────────────────────────────┘     │
└─────────────────────────────────────────────────────────┘
                        │
                        │ NVML API
                        ↓
┌─────────────────────────────────────────────────────────┐
│          NVIDIA Driver (libnvidia-ml.so)                │
└─────────────────────────────────────────────────────────┘
                        │
                        │ CGO bindings
                        ↓
┌─────────────────────────────────────────────────────────┐
│          loxilb-ebpf-agent (User Space - Go)            │
│  ┌────────────────────────────────────────────────┐     │
│  │  NVML Monitor (pkg/gpumon/nvml_linux.go)       │     │
│  │  • nvmlDeviceGetUtilizationRates()             │     │
│  │  • nvmlDeviceGetMemoryInfo()                   │     │
│  │  • nvmlDeviceGetTemperature()                  │     │
│  │  • nvmlDeviceGetComputeRunningProcesses()      │     │
│  └────────────────────────────────────────────────┘     │
└─────────────────────────────────────────────────────────┘
```

**Key Files:**
- [pkg/gpumon/nvml_linux.go](../pkg/gpumon/nvml_linux.go) - NVML integration
- [pkg/gpumon/types.go](../pkg/gpumon/types.go) - Metrics structures

### Layer 3: GPU Kernel Device Hooks (Experimental ⚠️)

**Technology:** bpftime GPU kernel instrumentation  
**Status:** Proof-of-concept, not production-ready  
**Attachment Point:** Inside GPU kernel execution (PTX/SASS level)

**⚠️ Important Limitations:**
- **Cooperative launching required**: Applications must be started with `LD_PRELOAD=libbpftime-agent.so`
- **Not suitable for arbitrary process monitoring**: Cannot attach to already-running processes
- **Experimental bpftime dependency**: Requires custom-patched bpftime with GPU support
- **Use case**: Research, POC demonstrations, deep kernel introspection

**Capabilities (when applicable):**
- Per-kernel execution time tracking
- Block/thread index visibility
- Kernel-specific call counts
- Device-internal state access

**Implementation:**
```
┌─────────────────────────────────────────────────────────┐
│         GPU-Accelerated Application (CUDA)              │
│  (Must launch with LD_PRELOAD=libbpftime-agent.so)     │
│                                                          │
│  ┌────────────────────────────────────────────────┐     │
│  │          CUDA Kernel: vectorAdd()              │     │
│  │  ┌───────────────────────────────────────────┐ │     │
│  │  │  __global__ void vectorAdd(...) {         │ │     │
│  │  │    int idx = blockIdx.x * blockDim.x;    │ │     │
│  │  │    // ← bpftime hooks here (kprobe)      │ │     │
│  │  │    c[idx] = a[idx] + b[idx];             │ │     │
│  │  │    // ← bpftime hooks here (kretprobe)   │ │     │
│  │  │  }                                         │ │     │
│  │  └───────────────────────────────────────────┘ │     │
│  └────────────────────────────────────────────────┘     │
└─────────────────────────────────────────────────────────┘
                        │
                        │ /dev/shm/bpftime_maps_shm
                        ↓
┌─────────────────────────────────────────────────────────┐
│        bpftime GPU Monitor (Standalone C Program)       │
│  File: 3rdparty/bpftime/example/gpu/loxilb-gpu-monitor │
│                                                          │
│  ┌────────────────────────────────────────────────┐     │
│  │  GPU Device Monitor (gpu_device_monitor.c)     │     │
│  │  • Reads from bpftime BPF maps                 │     │
│  │  • Publishes to shared memory                  │     │
│  │    (/dev/shm/gpu_events_pubsub)                │     │
│  └────────────────────────────────────────────────┘     │
└─────────────────────────────────────────────────────────┘
                        │
                        │ Shared memory subscription
                        ↓
┌─────────────────────────────────────────────────────────┐
│          loxilb-ebpf-agent (User Space - Go)            │
│  ┌────────────────────────────────────────────────┐     │
│  │  Shared Memory Subscriber                       │     │
│  │  (pkg/gpumon/shared_memory_subscriber.go)      │     │
│  └────────────────────────────────────────────────┘     │
└─────────────────────────────────────────────────────────┘
```

**Key Files:**
- [3rdparty/bpftime/example/gpu/loxilb-gpu-monitor/gpu_device_monitor.bpf.c](../3rdparty/bpftime/example/gpu/loxilb-gpu-monitor/gpu_device_monitor.bpf.c) - eBPF program
- [3rdparty/bpftime/example/gpu/loxilb-gpu-monitor/gpu_device_monitor.c](../3rdparty/bpftime/example/gpu/loxilb-gpu-monitor/gpu_device_monitor.c) - Standalone monitor
- [3rdparty/bpftime/example/gpu/loxilb-gpu-monitor/gpu_events_pubsub.h](../3rdparty/bpftime/example/gpu/loxilb-gpu-monitor/gpu_events_pubsub.h) - Shared memory protocol
- [pkg/gpumon/shared_memory_subscriber.go](../pkg/gpumon/shared_memory_subscriber.go) - Go subscriber

**Recommendation:** Use Layers 1 & 2 for production deployments. Layer 3 is valuable for research and understanding GPU kernel behavior but not suitable for production monitoring.

---

## Component Interactions

### Main Agent Architecture

```
┌─────────────────────────────────────────────────────────────────┐
│                  loxilb-ebpf-agent (main.go)                    │
│                                                                 │
│  ┌────────────────────────────────────────────────────────┐     │
│  │              Configuration Layer                       │     │
│  │  • CLI flags (Cobra)                                   │     │
│  │  • YAML config file (options/options.go)               │     │
│  │  • Environment variables                               │     │
│  └────────────────────────────────────────────────────────┘     │
│                           │                                     │
│                           ↓                                     │
│  ┌────────────────────────────────────────────────────────┐     │
│  │         GPU Monitor (pkg/gpumon/monitor.go)            │     │
│  │                                                        │     │
│  │  ┌──────────────┐  ┌──────────────┐  ┌──────────────┐  │     │
│  │  │ eBPF Monitor │  │ NVML Monitor │  │  SharedMem   │  │     │
│  │  │  (Layer 1)   │  │  (Layer 2)   │  │  Subscriber  │  │     │
│  │  │              │  │              │  │  (Layer 3)   │  │     │
│  │  └──────┬───────┘  └──────┬───────┘  └──────┬───────┘  │     │
│  │         │                 │                 │          │     │
│  │         └─────────────────┴─────────────────┘          │     │
│  │                           │                            │     │
│  │                  ┌────────▼────────┐                   │     │
│  │                  │ Metrics Fusion  │                   │     │
│  │                  │  & Correlation  │                   │     │
│  │                  └────────┬────────┘                   │     │
│  └───────────────────────────┼────────────────────────────┘     │
│                              │                                  │
│         ┌────────────────────┴──────────────────────┐           │
│         │                                           │           │
│  ┌──────▼───────┐  ┌──────────────┐  ┌─────────────▼──────┐     │
│  │ Prometheus   │  │ gRPC API     │  │ Health Score       │     │
│  │ Exporter     │  │ Server       │  │ Calculator         │     │
│  │ (:9090)      │  │ (:50051)     │  │ (for loxilb)       │     │
│  └──────────────┘  └──────────────┘  └────────────────────┘     │
└─────────────────────────────────────────────────────────────────┘
           │                  │                       │
           ↓                  ↓                       ↓
    ┌───────────┐      ┌───────────┐         ┌──────────────┐
    │ Prometheus│      │  Client   │         │  loxilb LB   │
    │  Server   │      │   Apps    │         │  (routing)   │
    └───────────┘      └───────────┘         └──────────────┘
```

### Component Responsibilities

| Component                       | Responsibility                         | Technology            | Status          |
| ------------------------------- | -------------------------------------- | --------------------- | --------------- |
| **main.go**                     | Entry point, CLI, lifecycle management | Go, Cobra             | ✅ Production    |
| **options.go**                  | Configuration parsing, validation      | Go, YAML              | ✅ Production    |
| **monitor.go**                  | Main monitoring loop, metrics fusion   | Go                    | ✅ Production    |
| **gpuebpf_linux.go**            | eBPF program loading, map reading      | Go, libbpf-go         | ✅ Production    |
| **nvml_linux.go**               | NVML API integration                   | Go, CGO               | ✅ Production    |
| **shared_memory_subscriber.go** | Layer 3 event consumption              | Go, CGO               | ⚠️ Experimental |
| **prometheus.go**               | Metrics export                         | Go, Prometheus client | ✅ Production    |
| **grpc.go**                     | API server                             | Go, gRPC              | ✅ Production    |
| **health_score.go**             | Health calculation for loxilb          | Go                    | ✅ Production    |

---

## Data Flow

### Monitoring Data Flow (Layers 1 & 2)

```
┌─────────────────────────────────────────────────────────────────┐
│                    GPU Workload (vLLM)                          │
└────────────┬────────────────────────────────────────────────────┘
             │
             │ CUDA API calls
             ↓
┌─────────────────────────────────────────────────────────────────┐
│              eBPF Probes (uprobe on libcudart)                  │
│  • cudaMalloc(size) → record allocation                         │
│  • cudaFree(ptr) → record deallocation                          │
│  • cudaLaunchKernel(...) → record kernel execution              │
└────────────┬────────────────────────────────────────────────────┘
             │
             │ BPF Ringbuffer / Map updates
             ↓
┌─────────────────────────────────────────────────────────────────┐
│            eBPF Monitor (gpuebpf_linux.go)                      │
│  • Poll BPF ringbuffer for events                               │
│  • Read process_gpu_stats map                                   │
│  • Aggregate per-process metrics                                │
└────────────┬────────────────────────────────────────────────────┘
             │
             │ Metrics update (5s interval)
             ↓
┌─────────────────────────────────────────────────────────────────┐
│               GPU Monitor (monitor.go)                          │
│  ┌──────────────────────────────────────────────────────┐       │
│  │  collectAndProcess():                                │       │
│  │  1. Fetch eBPF metrics (Layer 1)                     │       │
│  │  2. Fetch NVML metrics (Layer 2)                     │       │
│  │  3. Correlate by PID                                 │       │
│  │  4. Calculate health scores                          │       │
│  │  5. Update Prometheus metrics                        │       │
│  └──────────────────────────────────────────────────────┘       │
└────────────┬────────────────────────────────────────────────────┘
             │
             ├──────────────────┬────────────────────┐
             │                  │                    │
             ↓                  ↓                    ↓
   ┌─────────────────┐  ┌──────────────┐  ┌─────────────────┐
   │ Prometheus      │  │ gRPC API     │  │ loxilb          │
   │ /metrics        │  │ GetGPUStats()│  │ Health Update   │
   └─────────────────┘  └──────────────┘  └─────────────────┘
```

### Event Types

**eBPF Events (Layer 1):**
```c
struct gpu_event {
    u32 pid;
    u32 event_type;  // ALLOC, FREE, KERNEL_LAUNCH
    u64 timestamp_ns;
    u64 size_bytes;  // for ALLOC/FREE
    u64 kernel_id;   // for KERNEL_LAUNCH
    char comm[16];   // process name
};
```

**NVML Metrics (Layer 2):**
```go
type GPUMetrics struct {
    DeviceID        int
    DeviceName      string
    Temperature     uint32  // Celsius
    PowerUsage      uint32  // Watts
    MemoryTotal     uint64  // Bytes
    MemoryUsed      uint64  // Bytes
    GPUUtilization  uint32  // Percentage
    MemUtilization  uint32  // Percentage
    ComputeProcesses []ProcessInfo
}
```

**Fused Metrics (Output):**
```go
type ProcessGPUMetrics struct {
    PID             uint32
    ProcessName     string
    Namespace       string  // Kubernetes namespace
    PodName         string  // Kubernetes pod
    
    // From Layer 1 (eBPF)
    MemoryAllocated uint64
    KernelLaunches  uint64
    LastActivity    time.Time
    
    // From Layer 2 (NVML)
    GPUUtilization  uint32
    DeviceID        int
    DeviceName      string
    
    // Computed
    HealthScore     float64  // 0.0 - 1.0
}
```

---

## Technology Stack

### Core Technologies

| Layer | Technology | Version | Purpose |
|-------|-----------|---------|---------|
| **Application** | Go | 1.21+ | Main agent runtime |
| **eBPF** | libbpf | 1.0+ | Kernel probes |
| **eBPF Compiler** | clang/llvm | 15+ | Compile .bpf.c → .bpf.o |
| **GPU Metrics** | NVML | Latest | Device-level metrics |
| **Container** | Docker | 20.10+ | Containerization |
| **Orchestration** | Kubernetes | 1.24+ | DaemonSet deployment |
| **Metrics** | Prometheus | 2.40+ | Time-series storage |
| **API** | gRPC | v1.50+ | Control plane API |

### Go Dependencies

```go
// Core
github.com/sirupsen/logrus          // Logging
github.com/spf13/cobra              // CLI framework
gopkg.in/yaml.v3                    // Config parsing

// eBPF
github.com/cilium/ebpf              // eBPF library (alternative)
libbpf-go                           // libbpf Go bindings

// Metrics
github.com/prometheus/client_golang // Prometheus exporter

// gRPC
google.golang.org/grpc              // gRPC server
google.golang.org/protobuf          // Protocol buffers

// Kubernetes
k8s.io/client-go                    // Kubernetes API client
```

### C/C++ Dependencies (Layer 3)

```bash
# bpftime GPU monitor
libbpf          # BPF CO-RE (Compile Once, Run Everywhere)
libelf          # ELF parsing
zlib            # Compression
CUDA Toolkit    # CUDA compiler (nvcc)
```

---

## Deployment Models

### 1. Kubernetes DaemonSet (Recommended)

**Use Case:** Production GPU clusters

```yaml
apiVersion: apps/v1
kind: DaemonSet
metadata:
  name: loxilb-ebpf-agent
  namespace: loxilb-system
spec:
  selector:
    matchLabels:
      app: loxilb-ebpf-agent
  template:
    spec:
      hostNetwork: true
      hostPID: true
      nodeSelector:
        accelerator: nvidia-gpu
      containers:
      - name: agent
        image: loxilb-ebpf-agent:latest
        securityContext:
          privileged: true
          capabilities:
            add: ["SYS_ADMIN", "BPF"]
        volumeMounts:
        - name: bpffs
          mountPath: /sys/fs/bpf
        - name: debugfs
          mountPath: /sys/kernel/debug
        resources:
          limits:
            memory: 512Mi
          requests:
            cpu: 100m
            memory: 256Mi
```

**Advantages:**
- Automatic deployment to all GPU nodes
- Lifecycle managed by Kubernetes
- Resource limits enforced
- Prometheus service discovery

### 2. Standalone Systemd Service

**Use Case:** Bare-metal GPU servers, testing

```ini
[Unit]
Description=loxilb eBPF GPU Agent
After=network.target

[Service]
Type=simple
ExecStart=/usr/local/bin/loxilb-agent \
  --config=/etc/loxilb-agent/config.yaml \
  --log-level=info
Restart=always
RestartSec=10s

[Install]
WantedBy=multi-user.target
```

### 3. Docker Compose

**Use Case:** Development, local testing

```yaml
version: '3.8'
services:
  loxilb-agent:
    image: loxilb-ebpf-agent:latest
    privileged: true
    network_mode: host
    volumes:
      - /sys/fs/bpf:/sys/fs/bpf
      - /sys/kernel/debug:/sys/kernel/debug
      - ./config.yaml:/etc/loxilb-agent/config.yaml
    deploy:
      resources:
        reservations:
          devices:
          - driver: nvidia
            count: all
            capabilities: [gpu]
```

---

## Performance Characteristics

### Resource Utilization

| Metric | Typical Value | Peak Value | Notes |
|--------|---------------|------------|-------|
| **CPU Usage** | 2-5% | 10% | Per-core, during metric collection |
| **Memory Usage** | 50-100 MB | 200 MB | Baseline + BPF maps |
| **BPF Map Memory** | 10-50 MB | 100 MB | Depends on # of processes |
| **Network I/O** | < 1 KB/s | 10 KB/s | Prometheus scrapes only |
| **Disk I/O** | Negligible | Negligible | Logs only |

### Latency Impact

| Layer | Application Impact | Measurement |
|-------|-------------------|-------------|
| **Layer 1 (eBPF)** | < 1 μs per CUDA call | uprobe overhead |
| **Layer 2 (NVML)** | 0 (async polling) | No application impact |
| **Layer 3 (bpftime)** | 5-10 μs per kernel | Experimental only |

### Scalability Limits

| Dimension              | Limit      | Mitigation                   |
| ---------------------- | ---------- | ---------------------------- |
| **# of GPUs per node** | 16         | Tested with 8x A100          |
| **# of processes**     | 1000       | BPF map size: configurable   |
| **Events per second**  | 100K       | Ringbuffer size: 4MB default |
| **Metric cardinality** | 10K series | Prometheus federation        |
|                        |            |                              |

---

## Multi-Vendor Accelerator Support

> **Design Document:** [UNIFIED_ACCELERATOR_DESIGN.md](../UNIFIED_ACCELERATOR_DESIGN.md)

The agent is evolving from NVIDIA-only to a unified multi-vendor architecture supporting NVIDIA, AMD, and future accelerators through a hardware abstraction layer.

### Abstraction Architecture

```
GPUMonitor (orchestrator)
    │
    ▼
AcceleratorRegistry  ←── auto-detects hardware at startup
    ├── NVIDIADriver  (NVML + CUDA uprobes)     ── existing code, wrapped
    ├── AMDDriver     (ROCm SMI + HIP uprobes)   ── new implementation
    └── IntelDriver   (Level Zero)                ── future
```

### Key Design Principles

1. **Three independent layers**: Only the Accelerator layer is vendor-specific. Common Probe (kprobes) and AI Framework Probe (marker uprobes) are hardware-agnostic.
2. **`AcceleratorDriver` interface**: Each vendor implements device management + runtime probing behind a single interface (`pkg/accelmon/driver.go`).
3. **Vendor-neutral types**: `DeviceMetrics` and `RuntimeProcessStats` replace CUDA-specific types while maintaining wire compatibility.
4. **Auto-detection via `/proc/PID/maps`**: Runtime library signatures (`libcudart.so`, `libamdhip64.so`, `libze_loader.so`) identify hardware per process.
5. **Vendor-specific eBPF programs**: Separate `.bpf.c` per vendor with a shared event header (`accel_trace_common.h`).

### Current Vendor Support

| Vendor | Runtime Library | Mgmt Library | Status |
|--------|----------------|--------------|--------|
| NVIDIA | `libcudart.so` | `libnvidia-ml.so` (NVML) | Production |
| AMD | `libamdhip64.so` | `librocm_smi64.so` | Design Complete |
| Intel | `libze_loader.so` | (integrated) | Future |
| Huawei | `libascendcl.so` | `libdcmi.so` | Future |

---

## Future Roadmap

### Phase 0: Core Infrastructure (Complete)
- [x] eBPF uprobe monitoring (Layer 1)
- [x] NVML device metrics (Layer 2)
- [x] Prometheus exporter
- [x] Basic Kubernetes integration

### Phase 1: Production CUDA Probing (Complete)
- [x] CUDA Runtime API uprobes (20+ functions)
- [x] Ring buffer event streaming
- [x] Automatic libcudart.so discovery
- [x] Memory leak detection

See [CUDA Probe Documentation](../CUDA_PROBE/README.md) for details.

### Phase 2: AI Framework Monitoring (Complete)
- [x] vLLM marker instrumentation (LD_PRELOAD)
- [x] vLLM phase detection (prefill vs decode)
- [x] Common Probe kprobes (network, scheduler)
- [x] Framework-agnostic marker interface

See [AI Framework Instrumentation Guide](../AI_FRAMEWORK_INSTRUMENTATION_GUIDE.md) for details.

### Phase 3: Multi-Vendor Accelerator Support (In Progress)
- [ ] `AcceleratorDriver` interface and `AcceleratorRegistry`
- [ ] NVIDIA driver wrapper (wraps existing code)
- [ ] AMD ROCm SMI device management
- [ ] AMD HIP runtime uprobe program
- [ ] Unified Prometheus metrics with `vendor` label
- [ ] Probe selection based on hardware + framework combination

See [UNIFIED_ACCELERATOR_DESIGN.md](../UNIFIED_ACCELERATOR_DESIGN.md) for the complete design.

### Phase 4: Advanced Features (Future)
- [ ] Intel Level Zero support
- [ ] Multi-GPU affinity tracking
- [ ] NCCL collective operation monitoring
- [ ] Predictive health scoring (ML-based)
- [ ] Triton Inference Server production instrumentation

---

## References

### Key Documentation Files

- [GPU Monitor Deep Dive](./GPU_MONITOR_DEEP_DIVE.md) - Detailed component analysis
- [CUDA Probing Extension Guide](./CUDA_PROBING_EXTENSION_GUIDE.md) - Layer 3 advanced usage
- [Advanced State Tracing Design](./ADVANCED_STATE_TRACING_DESIGN.md) - Future enhancements
- [Troubleshooting Guide](./TROUBLESHOOTING_GUIDE.md) - Common issues and solutions
- [Developer Extension Guide](./DEVELOPER_EXTENSION_GUIDE.md) - How to extend the agent
- [Unified Accelerator Design](../UNIFIED_ACCELERATOR_DESIGN.md) - Multi-vendor abstraction layer
- [Triton E2E Analysis](../TRITON_WORKLOAD_E2E_ANALYSIS.md) - Triton Inference Server workload analysis

### External Resources

- [loxilb Project](https://github.com/loxilb-io/loxilb) - Load balancer integration
- [bpftime](https://github.com/eunomia-bpf/bpftime) - Userspace eBPF runtime
- [eBPF Documentation](https://ebpf.io/) - eBPF fundamentals
- [NVML API Reference](https://docs.nvidia.com/deploy/nvml-api/) - NVIDIA Management Library
- [AMD ROCm SMI API](https://rocm.docs.amd.com/projects/rocm_smi_lib/en/latest/) - AMD device management
- [AMD HIP API](https://rocm.docs.amd.com/projects/HIP/en/latest/) - AMD runtime API

---

**Next Steps:**
1. Review [UNIFIED_ACCELERATOR_DESIGN.md](../UNIFIED_ACCELERATOR_DESIGN.md) for multi-vendor implementation plan
2. Review [GPU_MONITOR_DEEP_DIVE.md](./GPU_MONITOR_DEEP_DIVE.md) for current implementation details
3. Follow [DEVELOPER_EXTENSION_GUIDE.md](./DEVELOPER_EXTENSION_GUIDE.md) to add custom features
