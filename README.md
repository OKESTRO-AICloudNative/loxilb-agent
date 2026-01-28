# loxilb eBPF GPU Agent

[![License](https://img.shields.io/badge/License-Apache%202.0-blue.svg)](https://opensource.org/licenses/Apache-2.0)
[![Platform](https://img.shields.io/badge/platform-linux-lightgrey.svg)](https://www.linux.org/)
[![Go Version](https://img.shields.io/badge/go-1.21+-blue.svg)](https://golang.org/)
[![Status](https://img.shields.io/badge/status-production--ready-green.svg)]()

**Production-ready GPU observability agent for intelligent load balancing of AI/ML workloads.**

Enables [loxilb](https://github.com/loxilb-io/loxilb) to make GPU-aware routing decisions by monitoring CUDA API calls, device metrics, and process-level resource usage in real-time.

## 🎯 Overview

### What It Does

The loxilb eBPF GPU agent provides **three-layer observability** for GPU-accelerated applications:

1. **CUDA Runtime Monitoring** (eBPF Uprobes) ✅ Production Ready
   - Tracks cudaMalloc/Free, cudaMemcpy, cudaLaunchKernel, cudaDeviceSynchronize
   - Per-process memory allocation tracking (active vs. freed)
   - Kernel launch counters and synchronization metrics
   - Memory transfer bandwidth (H2D, D2H, D2D)

2. **Device-Level Metrics** (NVML) ✅ Production Ready
   - GPU utilization, memory usage, temperature
   - Power consumption, clock speeds
   - ECC errors, thermal throttling detection
   - Hardware health monitoring

3. **Kernel-Level Instrumentation** (Optional) ⚠️ Experimental
   - GPU kernel execution tracing via bpftime
   - Warp divergence, shared memory usage
   - Requires application cooperation

### Why It Matters

- **Intelligent Routing**: loxilb uses GPU capacity data for traffic distribution
- **Multi-tenant Attribution**: Links GPU usage to Kubernetes pods/namespaces
- **Proactive Health**: Detects OOM risks, throttling, and degradation before failures
- **Real-time Correlation**: Maps HTTP requests → processes → GPU allocations → device state

## 🚀 Quick Start

### Prerequisites

**Required:**
- Linux kernel 5.8+ (for eBPF RINGBUF support)
- NVIDIA GPUs with drivers installed
- CUDA Toolkit 11.0+ (libcudart.so)
- Root/sudo access (for eBPF program loading)

**Build Dependencies:**
```bash
# Ubuntu/Debian
sudo apt-get install -y clang llvm libbpf-dev linux-headers-$(uname -r) \
  bpftool gcc make golang-go

# RHEL/CentOS
sudo yum install -y clang llvm libbpf-devel kernel-devel bpftool gcc make golang
```

### Build & Run

```bash
# Clone repository
git clone https://github.com/netlox-dev/loxilb-agent.git
cd loxilb-agent

# Build eBPF programs and Go agent
make clean && make

# Run with default settings
sudo ./loxilb-ebpf-agent --log-level=info

# Or with custom configuration
sudo ./loxilb-ebpf-agent --config=/etc/gpu-agent/config.yaml
```

**Verify it's working:**
```bash
# Check Prometheus metrics
curl -s http://localhost:9090/metrics | grep cuda

# Expected output shows metrics like:
# gpu_agent_cuda_alloc_count{pid="12345",...} 3
# gpu_agent_cuda_sync_count{pid="12345",...} 18

# Check gRPC health
grpcurl -plaintext localhost:50051 list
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

## 📚 Documentation

### For Users

- **[Quick Start Guide](#-quick-start)** - Get up and running in 5 minutes
- **[Troubleshooting Guide](docs/TROUBLESHOOTING.md)** - Common issues and solutions
- **[Configuration Reference](#configuration)** - All configuration options
- **[Metrics Reference](docs/IMPLEMENTATION_COMPLETE.md#appendix-metric-reference)** - Complete Prometheus metrics list

### For Developers

- **[Implementation Guide](docs/IMPLEMENTATION_COMPLETE.md)** - Complete technical documentation
  - System architecture and data flow
  - Critical design decisions explained
  - Issues encountered and solutions
  - Performance characteristics
  - Future enhancements roadmap
- **[CUDA Uprobe Integration](docs/CUDA_UPROBE_GO_INTEGRATION.md)** - eBPF uprobe architecture
- **[Architecture Overview](docs/ARCHITECTURE_OVERVIEW.md)** - High-level system design

### Quick Reference

| Topic | Document |
|-------|----------|
| How do I fix missing metrics? | [Troubleshooting Guide](docs/TROUBLESHOOTING.md#no-metrics-appearing) |
| Why are sync metrics zero? | [Implementation Guide - Issue #1](docs/IMPLEMENTATION_COMPLETE.md#issue-1-synchronization-metrics-always-zero) |
| How does uprobe attachment work? | [Implementation Guide - Component #2](docs/IMPLEMENTATION_COMPLETE.md#2-go-cuda-monitor-pkggpumoncuda_uprobego) |
| What metrics are available? | [Metrics Reference](docs/IMPLEMENTATION_COMPLETE.md#complete-prometheus-metric-list) |
| How to deploy in Kubernetes? | [Deployment Guide](docs/IMPLEMENTATION_COMPLETE.md#deployment-guide) |

## 🏗️ Architecture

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

**See Also:**
- **[Complete Architecture Diagram](docs/IMPLEMENTATION_COMPLETE.md#system-architecture)** with detailed data flow
- **[Design Decisions](docs/IMPLEMENTATION_COMPLETE.md#critical-design-decisions)** - Why we chose uprobes, ring buffers, etc.

---

## 📊 Available Metrics

### CUDA Runtime API (11 Metrics)

```promql
# Memory Allocation
gpu_agent_cuda_total_alloc_bytes      # Cumulative bytes allocated
gpu_agent_cuda_active_alloc_bytes     # Currently allocated (not freed)
gpu_agent_cuda_alloc_count            # Number of cudaMalloc calls
gpu_agent_cuda_free_count             # Number of cudaFree calls
gpu_agent_cuda_active_allocations     # Active allocations count

# Memory Transfers  
gpu_agent_cuda_memcpy_h2d_bytes       # Host-to-Device transfer bytes
gpu_agent_cuda_memcpy_d2h_bytes       # Device-to-Host transfer bytes
gpu_agent_cuda_memcpy_d2d_bytes       # Device-to-Device transfer bytes

# Synchronization
gpu_agent_cuda_sync_count             # Number of sync calls
gpu_agent_cuda_sync_duration_total_ns # Total sync duration (nanoseconds)
```

**All metrics include labels:**  `pid`, `device_id`, `pod_name`, `namespace`

### Example PromQL Queries

```promql
# Top 5 memory consumers
topk(5, gpu_agent_cuda_active_alloc_bytes)

# Detect potential memory leaks (allocations without frees)
(gpu_agent_cuda_alloc_count - gpu_agent_cuda_free_count) > 100

# Average synchronization latency per call
gpu_agent_cuda_sync_duration_total_ns / gpu_agent_cuda_sync_count

# Memory transfer bandwidth (bytes/sec over 5 minutes)
rate(gpu_agent_cuda_memcpy_h2d_bytes[5m]) + rate(gpu_agent_cuda_memcpy_d2h_bytes[5m])
```

[Complete metrics reference →](docs/IMPLEMENTATION_COMPLETE.md#appendix-metric-reference)

---

## 🔧 Development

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

---

## 🐛 Known Issues & Solutions

### Issue: Synchronization Metrics Show Zero

**Symptom:** `gpu_agent_cuda_sync_count=0` despite calling `cudaDeviceSynchronize()`

**Root Cause:** bpf2go abbreviates long function names:
- Expected: `TraceCudaDeviceSynchronizeEntry`
- Actual: `TraceCudaDeviceSyncEntry`

**Solution:** Implemented automatic fallback matching. **Fixed in v1.0+**

[See full analysis →](docs/IMPLEMENTATION_COMPLETE.md#issue-1-synchronization-metrics-always-zero)

---

### Issue: Memory Allocation Events Missing

**Symptom:** `gpu_agent_cuda_alloc_count=0` for running processes

**Root Cause:** Application allocated memory **before** agent started. Uprobes only capture events after attachment.

**Solution:**
- **Production:** Deploy agent as init container or DaemonSet before workloads
- **Testing:** Restart application after agent initialization

[See full analysis →](docs/IMPLEMENTATION_COMPLETE.md#issue-2-memory-allocation-events-missing)

---

### Issue: Uprobes Not Attached

**Symptom:** Empty `/sys/kernel/debug/tracing/uprobe_events`

**Root Causes:**
1. **Symlink not resolved** - Must attach to versioned lib (`libcudart.so.12.6.77`), not symlink
2. **CUDA library not found** - Agent can't locate libcudart.so
3. **Permission denied** - Need CAP_SYS_ADMIN for eBPF

**Solutions:**
```bash
# Check symlink resolution
readlink -f /usr/local/cuda/lib64/libcudart.so

# Verify permissions
sudo getcap ./loxilb-ebpf-agent
# Should show: cap_sys_admin,cap_sys_resource+ep

# Check agent logs
journalctl -u loxilb-ebpf-agent | grep "Attached.*uprobe"
# Should show 26 "✅ Attached" messages
```

[Complete troubleshooting guide →](docs/TROUBLESHOOTING.md)

---

## ⚙️ Configuration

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

---

## 📈 Production Status

### ✅ Production Ready (v1.0)

| Component | Status | Coverage |
|-----------|--------|----------|
| **CUDA Runtime Monitoring** | ✅ Production | 26 functions (malloc, memcpy, sync, launch) |
| **NVML Device Metrics** | ✅ Production | GPU utilization, temp, power, ECC |
| **Prometheus Exporter** | ✅ Production | 11 CUDA metrics + NVML metrics |
| **Multi-Process Tracking** | ✅ Production | Automatic PID registration & cleanup |
| **Ring Buffer Events** | ✅ Production | 4MB kernel ring buffer, 10ms polling |
| **Kubernetes Integration** | ✅ Production | DaemonSet manifests, pod/namespace labels |
| **Uprobe Attachment** | ✅ Production | Automatic symlink resolution, name matching |

### 🚧 In Development

- gRPC API for loxilb integration (health queries)
- Automatic CUDA version detection (eliminate manual offsets)
- Stream-level tracking (cudaStreamCreate/Destroy)
- Memory leak detection alerts

### 📋 Future Enhancements

See [Implementation Guide - Future Enhancements](docs/IMPLEMENTATION_COMPLETE.md#future-enhancements) for detailed roadmap.

---

## 🤝 Contributing

We welcome contributions! See [CONTRIBUTING.md](CONTRIBUTING.md) for guidelines.

**Key Areas for Contribution:**
- Additional CUDA API coverage (CUPTI, NVTX markers)
- Multi-GPU per-process attribution improvements  
- Grafana dashboard templates
- Performance optimizations for high-frequency events

---

## 📄 License

Apache License 2.0 - see [LICENSE](LICENSE) for details.

---

## 🙏 Acknowledgments

- **cilium/ebpf** - Pure Go eBPF library
- **NVIDIA NVML** - GPU management and monitoring
- **Prometheus** - Metrics collection and alerting
- **loxilb** - GPU-aware load balancing

---

## 📞 Support

- **Documentation:** [docs/](docs/)
- **Issues:** [GitHub Issues](https://github.com/netlox-dev/loxilb-agent/issues)
- **Discussions:** [GitHub Discussions](https://github.com/netlox-dev/loxilb-agent/discussions)
- **Email:** support@loxilb.io

**Quick Links:**
- [Troubleshooting Guide](docs/TROUBLESHOOTING.md)
- [Implementation Details](docs/IMPLEMENTATION_COMPLETE.md)
- [Architecture Overview](docs/ARCHITECTURE_OVERVIEW.md)