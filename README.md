# loxilb eBPF GPU Agent

[![License](https://img.shields.io/badge/License-Apache%202.0-blue.svg)](https://opensource.org/licenses/Apache-2.0)
[![Platform](https://img.shields.io/badge/platform-linux-lightgrey.svg)](https://www.linux.org/)
[![Go Version](https://img.shields.io/badge/go-1.21+-blue.svg)](https://golang.org/)

GPU-aware observability agent for [loxilb](https://github.com/loxilb-io/loxilb) load balancer. Provides real-time GPU resource monitoring and intelligent endpoint health management for AI/ML workloads.

## Overview

The loxilb eBPF GPU agent enables intelligent load balancing for GPU-accelerated applications by:

- **Real-time Correlation**: Links HTTP requests → processes → GPU allocations → device state
- **Intelligent Routing**: Provides GPU capacity data for loxilb routing decisions
- **Multi-tenant Tracking**: Per-pod, per-namespace GPU usage attribution
- **Proactive Health Management**: Detects GPU throttling, OOM risks, and hardware degradation

## Quick Start

### Prerequisites

- Linux kernel 5.8+ (for eBPF RINGBUF support)
- NVIDIA GPUs with CUDA drivers installed
- eBPF toolchain: `clang`, `llvm`, `libbpf-dev`, `bpftool`

```bash
# Install dependencies
make deps

# Build
make build

# Run (requires sudo for eBPF)
sudo ./gpu-agent --config=/etc/gpu-agent/config.yaml
```

### Docker Deployment

```bash
# Build container
make docker

# Run with GPU access
docker run --rm --gpus all --privileged --network host \
  --mount type=bind,source=/sys/kernel/debug,target=/sys/kernel/debug \
  loxilb-ebpf-agent:latest
```

### Kubernetes Deployment

```bash
# Deploy as DaemonSet on GPU nodes
kubectl apply -f manifests/

# Check status
kubectl logs -l app=loxilb-ebpf-agent -f
```

## Architecture

### Monitoring Layers

The agent provides three layers of GPU observability:

**Layer 1: Host-Side eBPF (Production Ready)**
- ✅ CUDA API uprobes (cudaMalloc, cudaLaunchKernel, cudaMemcpy, etc.)
- ✅ Works for ALL GPU processes without modification
- ✅ Per-process tracking with PID/namespace attribution
- ✅ Lock-free per-CPU maps for high performance

**Layer 2: NVML Device Metrics (Production Ready)**
- ✅ GPU utilization, memory usage, temperature
- ✅ Power consumption, clock speeds
- ✅ ECC errors, throttling detection
- ✅ Hardware-level observability

**Layer 3: GPU Kernel Device Hooks (Experimental/POC)**
- ⚠️ Requires bpftime integration (experimental)
- ⚠️ Processes must be launched with bpftime cooperation
- ⚠️ Not suitable for arbitrary process monitoring
- 📊 Proof-of-concept for device-side instrumentation
- 📖 See [PHASE3_NV_ATTACH_INTEGRATION.md](PHASE3_NV_ATTACH_INTEGRATION.md) for details

**Recommendation:** Use Layers 1 & 2 for production deployments. They provide comprehensive GPU monitoring without requiring application modifications.

### System Diagram

```
┌─────────────────────────────────────────────────────────────────┐
│                    GPU Node (Target Deployment)                 │
│  ┌─────────────────┐    ┌────────────────────────────────────┐  │
│  │  vLLM Workload  │    │   Layer 1: eBPF Programs (Kernel)  │  │
│  │  └─ CUDA calls  │◀──▶│  ├─ GPU uprobes (cudaMalloc/Free)  │  │
│  └─────────────────┘    │  └─ Per-CPU maps (lock-free)       │  │
│                         └─────────────┬──────────────────────┘  │
│                                       │ CGO bridge              │
│  ┌─────────────────────────────────┐  │                         │
│  │    Layer 2: NVML Device APIs    │  │                         │
│  │  ├─ Temperature, power          │  │                         │
│  │  └─ ECC errors, throttling      │  │                         │
│  └─────────────────┬───────────────┘  │                         │
│                    │                  │                         │
│                    ▼                  ▼                         │
│  ┌───────────────────────────────────────────────────────────┐  │
│  │          Go Control Plane (Agent)                         │  │
│  │  ├─ Health score calculation                              │  │
│  │  ├─ Prometheus exporter (:9090/metrics)                   │  │
│  │  └─ gRPC API for loxilb integration                       │  │
│  └─────────────────┬─────────────────────────────────────────┘  │
└────────────────────┼────────────────────────────────────────────┘
                     │ gRPC + Prometheus
                     ▼
    ┌─────────────────────────────────────────┐
    │        loxilb Load Balancer             │
    │  └─ GPU-aware routing decisions         │
    └─────────────────────────────────────────┘
```

## Development

### Build Commands

```bash
# Standard build (Layers 1 & 2 only, recommended for production)
make build

# Build with experimental GPU device hooks (Layer 3)
# Requires bpftime installation: ./scripts/setup_bpftime.sh
make ENABLE_GPU_DEVICE=1

# eBPF only (Layers 1 & 2)
make -C gpu-ebpf

# Clean
make clean

# Run tests
make test
```

### Disabling Layer 3 (bpftime GPU Device Hooks)

By default, Layer 3 is **disabled**. To explicitly build without it:

```bash
# Build without ENABLE_GPU_DEVICE flag
make clean
make

# Or explicitly disable in Makefile
# Comment out or remove: ENABLE_GPU_DEVICE=1
```

This gives you production-ready monitoring with Layers 1 & 2 only.

### Testing

```bash
# Unit tests
make test

# eBPF loading test
sudo make test-ebpf

# NVML integration test
make test-nvml
```

## Configuration

Example configuration file (`/etc/gpu-agent/config.yaml`):

```yaml
log_level: info
gpu_ids: ["0", "1", "2", "3"]  # or ["all"]
metrics_interval: 5s
prometheus_addr: ":9090"
grpc_addr: ":50051"

ebpf:
  map_size_proc_stats: 10240
  ringbuf_size_mb: 16
  sampling_rate: 0.01  # 1% sampling

nvml:
  enabled: true
  polling_interval: 1s

loxilb:
  grpc_endpoint: "loxilb.kube-system.svc.cluster.local:50051"
  health_check_interval: 100ms
```

## Metrics

The agent exposes Prometheus metrics on `:9090/metrics`:

- GPU device metrics (utilization, memory, temperature, power)
- Per-process GPU usage (memory allocation, kernel launches)
- Health scores for routing decisions
- eBPF performance metrics

## API

gRPC API for loxilb integration:

```proto
service GPUHealthService {
  rpc GetEndpointHealth(EndpointHealthRequest) returns (EndpointHealthResponse);
  rpc StreamHealthUpdates(HealthStreamRequest) returns (stream HealthUpdate);
  rpc QueryCapacity(CapacityRequest) returns (CapacityResponse);
}
```

## Implementation Status

### Core Features ✅
- ✅ **eBPF Data Plane**: CUDA uprobe tracking (cudaMalloc, cudaFree, cudaLaunchKernel, cudaMemcpy, cudaDeviceSynchronize)
- ✅ **Modern Exit Hook Cleanup**: Kernel-driven instant cleanup via sched_process_exit tracepoint (<200ms)
- ✅ **Per-Process GPU Tracking**: Automatic PID registration, per-CPU maps, lock-free aggregation
- ✅ **Prometheus Metrics**: Real-time GPU device and process metrics (:9090/metrics)
- ✅ **NVML Integration**: Temperature, power, memory, utilization, throttling detection
- ✅ **Health Score Calculation**: Multi-factor health assessment for routing decisions
- ✅ **Go-eBPF Bridge**: CGO integration with libbpf, safe memory management
- ✅ **Build System**: Multi-architecture support, Docker containerization

### In Progress 🚧
- 🚧 **Automatic CUDA Symbol Resolution**: Dynamic version detection (currently manual offsets)
- 🚧 **gRPC API**: loxilb integration endpoints for health queries
- 🚧 **Kubernetes Enrichment**: Automatic pod/namespace labeling from cgroups
- 🚧 **Multi-GPU Support**: Concurrent device tracking per process

### Planned 📋
- 📋 **Security & Access Control**: JWT/OAuth authentication for metrics endpoint
- 📋 **Alerting System**: Rule-based notifications (Slack, PagerDuty)
- 📋 **Historical Data**: Time-series storage and anomaly detection
- 📋 **Advanced CUDA Profiling**: Stream tracking, async operations, kernel latency

See [PRODUCTION_READINESS_ROADMAP.md](PRODUCTION_READINESS_ROADMAP.md) for detailed roadmap and architecture documentation.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) for development guidelines.

## License

Apache License 2.0 - see [LICENSE](LICENSE) for details.