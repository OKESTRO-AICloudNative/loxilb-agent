# Phased Implementation Plan: GPU Monitoring Agent

## Implementation Strategy

Build incrementally from **simple MVP → production-ready system** over 5 phases, validating each phase before moving forward.

---

## Prerequisites & System Requirements

### Kernel Version Requirements

| Feature                           | Minimum Kernel | Recommended | Notes                                                   |
| --------------------------------- | -------------- | ----------- | ------------------------------------------------------- |
| **Basic kprobes**                 | 4.1+           | 5.4+        | Basic eBPF kprobe support                               |
| **BPF_MAP_TYPE_HASH**             | 3.19+          | 5.4+        | Standard hash maps                                      |
| **BPF_MAP_TYPE_PERCPU_HASH**      | 4.6+           | 5.4+        | Lock-free per-CPU maps (critical for performance)       |
| **BPF_MAP_TYPE_RINGBUF**          | 5.8+           | 5.10+       | Efficient event streaming (preferred over perf buffers) |
| **BPF_MAP_TYPE_PERF_EVENT_ARRAY** | 4.4+           | 5.4+        | Alternative to RINGBUF for older kernels                |
| **BTF (BPF Type Format)**         | 5.2+           | 5.10+       | Required for CO-RE (Compile Once, Run Everywhere)       |
| **BPF_PROG_TYPE_TRACING**         | 5.5+           | 5.10+       | For fentry/fexit (more efficient than kprobes)          |
| **uprobe support**                | 3.5+           | 5.10+       | For Python/vLLM function tracing                        |
| **bpf_probe_read_kernel()**       | 5.5+           | 5.10+       | Safe kernel memory reads                                |
| **BPF ring buffer reserves**      | 5.8+           | 5.10+       | For zero-copy event submission                          |

### Recommended Kernel Versions by Phase

#### Phase 1-2 (MVP + Basic Routing)
**Minimum:** Kernel 5.4+  
**Recommended:** Kernel 5.10+ (Ubuntu 20.04 LTS, RHEL 8.4+)

**Features used:**
- kprobes on CUDA functions ✅
- PERCPU_HASH maps ✅
- Basic BTF support ✅

**Why 5.4+:**
- Stable kprobe infrastructure
- Per-CPU maps work reliably
- Most production K8s clusters use 5.4+

#### Phase 3-4 (Correlation + vLLM)
**Minimum:** Kernel 5.8+  
**Recommended:** Kernel 5.10+ (Ubuntu 20.04 LTS)

**Features used:**
- RINGBUF for efficient event streaming ✅
- uprobes for Python tracing ✅
- Enhanced BTF for CO-RE ✅

**Why 5.8+:**
- RINGBUF much more efficient than PERF_EVENT_ARRAY
- Better uprobe stability
- CO-RE works reliably

#### Phase 5 (Production)
**Minimum:** Kernel 5.10+  
**Recommended:** Kernel 5.15+ (Ubuntu 22.04 LTS)

**Why 5.10+:**
- LTS kernel with 6+ years support
- All eBPF features stable
- Production-tested in major cloud providers

### NVIDIA Driver & CUDA Requirements

| Component | Minimum Version | Recommended | Notes |
|-----------|-----------------|-------------|-------|
| **NVIDIA Driver** | 450+ | 525+ (R525) | For kprobe symbol stability |
| **CUDA Runtime** | 11.0+ | 12.0+ | API stability |
| **NVIDIA Container Toolkit** | 1.11+ | 1.14+ | For K8s GPU support |
| **NVML Library** | Bundled with driver | Latest | For device metrics |

**Important:** NVIDIA driver symbols can change between versions. Test kprobes on your target driver version.

### Distribution Recommendations

#### Tier 1 (Fully Supported)
- **Ubuntu 22.04 LTS** - Kernel 5.15, NVIDIA 525+, Best eBPF support
- **RHEL 9** - Kernel 5.14, Stable enterprise platform
- **Amazon Linux 2023** - Kernel 6.1, Optimized for AWS

#### Tier 2 (Supported with Fallbacks)
- **Ubuntu 20.04 LTS** - Kernel 5.4/5.15, May need PERF_EVENT_ARRAY instead of RINGBUF
- **RHEL 8** - Kernel 4.18 (backported features), Limited eBPF support
- **Debian 11** - Kernel 5.10, Good support

#### Not Recommended
- **Ubuntu 18.04** - Kernel 4.15 (too old for CO-RE)
- **CentOS 7** - Kernel 3.10 (no eBPF support)

### Fallback Strategy for Older Kernels

**If kernel < 5.8 (no RINGBUF):**
```c
// Use PERF_EVENT_ARRAY instead
struct {
    __uint(type, BPF_MAP_TYPE_PERF_EVENT_ARRAY);
    __uint(key_size, sizeof(int));
    __uint(value_size, sizeof(__u32));
} gpu_events_perf SEC(".maps");

// In code:
#if LINUX_VERSION_CODE >= KERNEL_VERSION(5, 8, 0)
    // Use ringbuf (preferred)
    bpf_ringbuf_submit(event, 0);
#else
    // Fallback to perf buffer
    bpf_perf_event_output(ctx, &gpu_events_perf, BPF_F_CURRENT_CPU, event, sizeof(*event));
#endif
```

**If kernel < 5.4 (no reliable PERCPU_HASH):**
```c
// Use regular HASH with spin locks (slower)
struct {
    __uint(type, BPF_MAP_TYPE_HASH);  // Not PERCPU
    // Add locking in update logic
} gpu_proc_map SEC(".maps");
```

### Checking Your Kernel Version

```bash
# Check kernel version
uname -r
# Example output: 5.15.0-91-generic

# Check eBPF features
grep BPF /boot/config-$(uname -r)
# Look for:
# CONFIG_BPF=y
# CONFIG_BPF_SYSCALL=y
# CONFIG_BPF_JIT=y
# CONFIG_HAVE_EBPF_JIT=y

# Check BTF support
ls /sys/kernel/btf/vmlinux
# If exists: BTF supported

# Check available eBPF program types
cat /sys/kernel/debug/tracing/available_filter_functions | grep "nv_"
# Should show NVIDIA driver functions

# Check NVIDIA driver version
nvidia-smi --query-gpu=driver_version --format=csv,noheader
```

### Development Environment Setup

**Required packages:**
```bash
# Ubuntu/Debian
sudo apt-get install -y \
    linux-headers-$(uname -r) \
    clang-14 \
    llvm-14 \
    libbpf-dev \
    bpftool \
    linux-tools-generic \
    linux-tools-$(uname -r)

# RHEL/Rocky
sudo dnf install -y \
    kernel-devel \
    clang \
    llvm \
    libbpf-devel \
    bpftool
```

**Verify eBPF toolchain:**
```bash
# Check clang version (need 10+)
clang --version

# Check bpftool
bpftool version

# Check libbpf
ldconfig -p | grep libbpf
```

---

## Phase 1: MVP - Basic GPU Monitoring (2-3 weeks)

### Goal
Prove eBPF + NVML monitoring works on GPU nodes. Export basic Prometheus metrics.

### Scope
**✅ Include:**
- Basic eBPF kprobes on CUDA memory allocation
- Per-process GPU memory tracking
- NVML integration for device metrics
- Simple Prometheus exporter
- DaemonSet deployment on K8s

**❌ Exclude:**
- No loxilb integration
- No request correlation
- No vLLM-specific metrics
- No routing logic

### Data Sources in Phase 1

**Phase 1 uses 2 data sources only:**

1. **Kernel eBPF** (built by GPU agent):
   - Per-process GPU memory tracking
   - CUDA kernel launch counting
   - Process-to-GPU mapping

2. **NVML** (vendor library):
   - Device temperature, power, utilization
   - Total memory statistics
   - ECC errors, throttling state

**NOT included in Phase 1:**
- ❌ bpftime (Phase 6)
- ❌ GPU-internal metrics (warp utilization, memory stalls)
- ❌ Per-request correlation (Phase 3)

### Metrics Supported

| Metric | Type | Description | Source |
|--------|------|-------------|--------|
| `gpu_process_memory_bytes` | Gauge | GPU memory per PID | Kernel eBPF |
| `gpu_process_kernel_launches_total` | Counter | CUDA kernels per PID | Kernel eBPF |
| `gpu_device_memory_used_bytes` | Gauge | Total GPU memory used | NVML |
| `gpu_device_temperature_celsius` | Gauge | GPU temperature | NVML |
| `gpu_device_power_watts` | Gauge | GPU power consumption | NVML |
| `gpu_device_utilization_percent` | Gauge | GPU utilization | NVML |

### Architecture

```
┌─────────────────────────────────────┐
│  GPU Worker Node                    │
│  ┌───────────────────────────────┐  │
│  │ vLLM (any GPU workload)       │  │
│  │ - Allocates GPU memory        │  │
│  │ - Launches CUDA kernels       │  │
│  └───────────┬───────────────────┘  │
│              │ cudaMalloc/cudaFree  │
│              ▼                      │
│  ┌───────────────────────────────┐  │
│  │ eBPF Program                  │  │
│  │ - kprobe/cudaMalloc           │  │
│  │ - kprobe/cudaLaunchKernel     │  │
│  │ - Store in maps: PID→GPU usage│  │
│  └───────────┬───────────────────┘  │
│              │ Poll every 5s        │
│              ▼                      │
│  ┌───────────────────────────────┐  │
│  │ Go Agent                      │  │
│  │ - Read eBPF maps              │  │
│  │ - Call NVML for device stats  │  │
│  │ - Expose :9090/metrics        │  │
│  └───────────┬───────────────────┘  │
└──────────────┼──────────────────────┘
               │ HTTP
               ▼
    ┌──────────────────────┐
    │ Prometheus           │
    │ - Scrape every 15s   │
    └──────────────────────┘
```

### Implementation Tasks

#### Week 1: eBPF Foundation

**Prerequisites Check:**
- [ ] Verify kernel version >= 5.4 (check with `uname -r`)
- [ ] Verify BTF support (`ls /sys/kernel/btf/vmlinux`)
- [ ] Verify NVIDIA driver loaded (`nvidia-smi`)
- [ ] Install eBPF development tools (clang, bpftool, libbpf)
- [ ] Verify CUDA symbols available for kprobes
  ```bash
  cat /sys/kernel/debug/tracing/available_filter_functions | grep cuda
  # Should show cudaMalloc, cudaLaunchKernel, etc.
  ```

**Implementation:**
- [ ] Set up repository structure (copy from loxilb)
- [ ] Write basic eBPF program (`gpu_mon.c`)
  - kprobe on `cudaMalloc` → track PID, size
  - kprobe on `cudaFree` → update PID tracking
  - kprobe on `cudaLaunchKernel` → count kernels
  - Add kernel version detection and fallbacks
- [ ] Define eBPF maps:
  ```c
  // Map: PID → GPU stats
  // Kernel requirement: 4.6+ for PERCPU_HASH, 3.19+ for basic HASH
  struct {
      #if LINUX_VERSION_CODE >= KERNEL_VERSION(4, 6, 0)
      __uint(type, BPF_MAP_TYPE_PERCPU_HASH);  // Preferred: lock-free
      #else
      __uint(type, BPF_MAP_TYPE_HASH);  // Fallback: needs locking
      #endif
      __type(key, __u32);  // PID
      __type(value, struct {
          __u64 memory_allocated;
          __u64 kernel_count;
          __u64 last_update_ts;
      });
      __uint(max_entries, 1000);
  } gpu_proc_map SEC(".maps");
  ```
- [ ] Build system (Makefile, CO-RE with BTF)
  - Requires kernel 5.2+ for CO-RE
  - Fallback: Compile for specific kernel if no BTF
- [ ] Test eBPF loading on GPU node
  - Verify kprobe attachment: `bpftool prog list`
  - Verify map creation: `bpftool map list`
  - Check for verifier errors: `dmesg | grep bpf`

#### Week 2: Go Agent + NVML
- [ ] Implement CGO bridge to eBPF maps
- [ ] Implement NVML integration
  ```go
  func CollectNVMLMetrics(gpuID int) DeviceMetrics {
      device, _ := nvml.NewDevice(gpuID)
      temp, _ := device.GetTemperature()
      power, _ := device.GetPowerUsage()
      util, _ := device.GetUtilizationRates()
      memory, _ := device.GetMemoryInfo()
      return DeviceMetrics{...}
  }
  ```
- [ ] Implement Prometheus exporter
- [ ] Add K8s metadata enrichment (PID → Pod name)

#### Week 3: Deployment + Validation
- [ ] Create Dockerfile
- [ ] Create K8s DaemonSet manifest
- [ ] Deploy on test cluster with vLLM
- [ ] Validate metrics in Prometheus
- [ ] Create Grafana dashboard (basic)

### Hardware & Driver Compatibility Matrix

**Supported GPU Hardware (Production-Ready):**

| Vendor | Hardware | Driver API | Library | Min Version | Status |
|--------|----------|------------|---------|-------------|--------|
| **NVIDIA** | A100, H100, L40S, RTX | NVML | libnvidia-ml.so | 450+ | ✅ Phase 1 |
| **AMD** | MI300X, MI250X, MI210 | ROCm SMI | librocm_smi64.so | 5.4+ | ✅ Phase 5 |
| **AWS** | Trainium, Inferentia | Neuron Runtime | libnrt.so | 2.0+ | ✅ Phase 5 |
| **Intel** | Gaudi2, Gaudi3 | Synapse AI | libsynapse.so | 1.10+ | 🟡 Phase 6 |
| **Google** | TPU v4, v5 | TPU Runtime | libtpu.so | N/A | 🟡 Phase 6 |

**Driver Detection Logic**:
```bash
#!/bin/bash
# detect_gpu_hardware.sh

detect_nvidia() {
    if command -v nvidia-smi &> /dev/null; then
        if ldconfig -p | grep -q libnvidia-ml.so; then
            echo "NVIDIA driver detected"
            nvidia-smi --query-gpu=name,driver_version --format=csv,noheader
            return 0
        fi
    fi
    return 1
}

detect_amd() {
    if command -v rocm-smi &> /dev/null; then
        if ldconfig -p | grep -q librocm_smi64.so; then
            echo "AMD ROCm driver detected"
            rocm-smi --showproductname --showdriverversion
            return 0
        fi
    fi
    return 1
}

detect_aws_neuron() {
    if command -v neuron-ls &> /dev/null; then
        if ldconfig -p | grep -q libnrt.so; then
            echo "AWS Neuron runtime detected"
            neuron-ls
            return 0
        fi
    fi
    return 1
}

detect_intel_gaudi() {
    if [ -d "/sys/class/accel" ]; then
        if ldconfig -p | grep -q libsynapse.so; then
            echo "Intel Gaudi driver detected"
            hl-smi -Q
            return 0
        fi
    fi
    return 1
}

# Auto-detect available hardware
if detect_nvidia; then
    export GPU_DRIVER="nvidia"
elif detect_amd; then
    export GPU_DRIVER="amd"
elif detect_aws_neuron; then
    export GPU_DRIVER="aws-neuron"
elif detect_intel_gaudi; then
    export GPU_DRIVER="intel-gaudi"
else
    echo "No GPU hardware detected, using mock driver"
    export GPU_DRIVER="mock"
fi
```

**Driver Configuration File** (`configs/drivers.yaml`):
```yaml
# GPU driver configuration
drivers:
  nvidia:
    enabled: true
    library_path: /usr/lib/x86_64-linux-gnu/libnvidia-ml.so
    min_driver_version: "450.0"
    max_devices: 16
    polling_interval: 5s
    
  amd:
    enabled: true
    library_path: /opt/rocm/lib/librocm_smi64.so
    min_rocm_version: "5.4.0"
    max_devices: 16
    polling_interval: 5s
    use_kfd_sysfs: true  # Use /sys/class/kfd for process tracking
    
  aws-neuron:
    enabled: true
    library_path: /opt/aws/neuron/lib/libnrt.so
    min_neuron_version: "2.0.0"
    max_devices: 32
    polling_interval: 5s
    use_neuron_monitor: true  # Use neuron-monitor CLI
    
  mock:
    enabled: true
    simulated_devices: 2
    simulated_memory_gb: 80
    simulated_processes: 5

# Auto-detection settings
auto_detect:
  enabled: true
  prefer_order:  # Try drivers in this order
    - nvidia
    - amd
    - aws-neuron
    - intel-gaudi
  fallback_to_mock: true  # Use mock if no hardware found
```
    return 1
}

# Auto-detect available hardware
if detect_nvidia; then
    export GPU_DRIVER="nvidia"
elif detect_amd; then
    export GPU_DRIVER="amd"
elif detect_aws_neuron; then
    export GPU_DRIVER="aws-neuron"
elif detect_intel_gaudi; then
    export GPU_DRIVER="intel-gaudi"
else
    echo "No GPU hardware detected, using mock driver"
    export GPU_DRIVER="mock"
fi
```

**Driver Configuration File** (`configs/drivers.yaml`):
```yaml
# GPU driver configuration
drivers:
  nvidia:
    enabled: true
    library_path: /usr/lib/x86_64-linux-gnu/libnvidia-ml.so
    min_driver_version: "450.0"
    max_devices: 16
    polling_interval: 5s
    
  amd:
    enabled: true
    library_path: /opt/rocm/lib/librocm_smi64.so
    min_rocm_version: "5.4.0"
    max_devices: 16
    polling_interval: 5s
    use_kfd_sysfs: true  # Use /sys/class/kfd for process tracking
    
  aws-neuron:
    enabled: true
    library_path: /opt/aws/neuron/lib/libnrt.so
    min_neuron_version: "2.0.0"
    max_devices: 32
    polling_interval: 5s
    use_neuron_monitor: true  # Use neuron-monitor CLI
    
  mock:
    enabled: true
    simulated_devices: 2
    simulated_memory_gb: 80
    simulated_processes: 5

# Auto-detection settings
auto_detect:
  enabled: true
  prefer_order:  # Try drivers in this order
    - nvidia
    - amd
    - aws-neuron
    - intel-gaudi
  fallback_to_mock: true  # Use mock if no hardware found
```

### Kernel Compatibility Testing

**Test matrix for Phase 1 (NVIDIA focus):**

| Distribution | Kernel | NVIDIA Driver | Expected Result |
|-------------|--------|---------------|-----------------|
| Ubuntu 22.04 | 5.15 | 525+ | ✅ Full support (RINGBUF, PERCPU) |
| Ubuntu 20.04 | 5.4 | 470+ | ✅ Full support (may need PERF_ARRAY) |
| Ubuntu 20.04 | 5.15 (HWE) | 525+ | ✅ Full support (recommended) |
| RHEL 9 | 5.14 | 525+ | ✅ Full support |
| RHEL 8 | 4.18 | 470+ | ⚠️ Partial (no RINGBUF, limited CO-RE) |
| Amazon Linux 2023 | 6.1 | 535+ | ✅ Full support |
| Ubuntu 18.04 | 4.15 | 450+ | ❌ Not supported (too old) |

**Test procedure:**
```bash
#!/bin/bash
# test_kernel_compat.sh

echo "=== Kernel Compatibility Test ==="
echo "Kernel: $(uname -r)"
echo "NVIDIA Driver: $(nvidia-smi --query-gpu=driver_version --format=csv,noheader | head -1)"

# Test 1: BTF support
if [ -f /sys/kernel/btf/vmlinux ]; then
    echo "✅ BTF supported (CO-RE available)"
else
    echo "❌ BTF not available (need kernel 5.2+)"
fi

# Test 2: RINGBUF support
if grep -q CONFIG_BPF_RINGBUF=y /boot/config-$(uname -r) 2>/dev/null; then
    echo "✅ RINGBUF supported (kernel 5.8+)"
else
    echo "⚠️  RINGBUF not available, will use PERF_EVENT_ARRAY"
fi

# Test 3: PERCPU maps
if grep -q CONFIG_BPF_SYSCALL=y /boot/config-$(uname -r); then
    echo "✅ PERCPU maps supported"
else
    echo "❌ eBPF not properly configured"
fi

# Test 4: CUDA symbols
CUDA_SYMS=$(cat /sys/kernel/debug/tracing/available_filter_functions 2>/dev/null | grep -c "cuda")
if [ "$CUDA_SYMS" -gt 0 ]; then
    echo "✅ CUDA symbols available ($CUDA_SYMS found)"
else
    echo "❌ CUDA symbols not found (NVIDIA driver issue?)"
fi

# Test 5: kprobe support
if [ -d /sys/kernel/debug/tracing/events/kprobes ]; then
    echo "✅ kprobes enabled"
else
    echo "❌ kprobes not available"
fi
```

### Success Criteria
- ✅ Agent runs on all GPU nodes (DaemonSet)
- ✅ Metrics visible in Prometheus
- ✅ Can identify which process (PID) is using GPU memory
- ✅ < 5% CPU overhead on GPU nodes
- ✅ Metrics update within 5 seconds
- ✅ Works on kernel 5.4+ (Ubuntu 20.04+)
- ✅ Graceful degradation on older kernels (fallback to PERF_ARRAY)

### Deliverables
- Working eBPF + Go agent
- Docker image + K8s manifests
- Basic Grafana dashboard
- README with deployment instructions
- Kernel compatibility matrix
- Compatibility test script

---

## Phase 2: Pod-Level GPU Correlation & LoxiLB Integration (3 weeks)

### Goal
1. Implement **pod-to-GPU mapping** using Kubelet Pod Resources API
2. Enable **endpoint-level** (not node-level) GPU health monitoring
3. Integrate with loxilb for **capacity-based routing**

### Scope
**✅ Include:**
- Kubelet Pod Resources API client
- Pod IP → Pod → GPU devices mapping
- Endpoint health API (pod/endpoint granularity)
- REST API for loxilb to query endpoint health
- Real-time GPU capacity calculation per endpoint
- K8s RBAC for pod discovery

**❌ Exclude:**
- No request correlation yet (Phase 3)
- No conversation tracking yet (Phase 3)
- No vLLM-specific metrics yet (Phase 4)

### Why Pod-Level Mapping is Critical
- LoxiLB routes to **pod IPs (endpoints)**, not node IPs
- Kubernetes pins **specific GPUs** to specific pods (e.g., Pod A → GPU 0, Pod B → GPU 1)
- A node with 8 GPUs may run 8 different vLLM pods
- Need accurate: **endpoint IP → pod → GPU devices → health metrics**

### New Metrics

| Metric | Type | Description |
|--------|------|-------------|
| `gpu_endpoint_memory_available_bytes{endpoint_ip}` | Gauge | Available GPU memory per endpoint |
| `gpu_endpoint_utilization_percent{endpoint_ip}` | Gauge | GPU utilization per endpoint |
| `gpu_endpoint_health_score{endpoint_ip}` | Gauge | Health score (0.0-1.0) per endpoint |
| `gpu_endpoint_gpu_count{endpoint_ip}` | Gauge | Number of GPUs assigned to endpoint |
| `gpu_pod_mapping_total` | Gauge | Total pod-GPU mappings discovered |
| `gpu_pod_mapping_errors_total` | Counter | Pod mapping discovery errors |

### Architecture

```
┌──────────────────────────────────────────────────────────────┐
│  GPU Node                                                    │
│                                                              │
│  ┌────────────┐  ┌────────────┐  ┌────────────┐           │
│  │ vLLM Pod A │  │ vLLM Pod B │  │ vLLM Pod C │           │
│  │ 10.244.1.5 │  │ 10.244.1.6 │  │ 10.244.1.7 │           │
│  │ GPU 0      │  │ GPU 1      │  │ GPU 2,3    │           │
│  └─────┬──────┘  └─────┬──────┘  └─────┬──────┘           │
│        │                │                │                   │
│        └────────────────┴────────────────┘                   │
│                         │                                    │
│  ┌──────────────────────▼──────────────────────────────┐   │
│  │ GPU Health Agent (DaemonSet)                        │   │
│  │                                                      │   │
│  │  ┌────────────────────────────────────────────┐    │   │
│  │  │ Kubelet Pod Resources API Client           │    │   │
│  │  │ - Query /var/lib/kubelet/pod-resources     │    │   │
│  │  │ - Discover: Pod → GPU device assignments   │    │   │
│  │  └────────────────────────────────────────────┘    │   │
│  │                                                      │   │
│  │  ┌────────────────────────────────────────────┐    │   │
│  │  │ K8s API Client                              │    │   │
│  │  │ - Get pod IPs from K8s API                  │    │   │
│  │  │ - Watch pod events (create/delete)          │    │   │
│  │  └────────────────────────────────────────────┘    │   │
│  │                                                      │   │
│  │  ┌────────────────────────────────────────────┐    │   │
│  │  │ Pod Correlator                              │    │   │
│  │  │ Mapping: 10.244.1.5 → Pod A → GPU 0        │    │   │
│  │  │ Mapping: 10.244.1.6 → Pod B → GPU 1        │    │   │
│  │  │ Mapping: 10.244.1.7 → Pod C → GPU 2,3      │    │   │
│  │  └────────────────────────────────────────────┘    │   │
│  │                                                      │   │
│  │  ┌────────────────────────────────────────────┐    │   │
│  │  │ Endpoint Tracker                            │    │   │
│  │  │ - Aggregate GPU metrics per endpoint        │    │   │
│  │  │ - Calculate health scores                   │    │   │
│  │  │ - Expose endpoint health API                │    │   │
│  │  └────────────────────────────────────────────┘    │   │
│  │                                                      │   │
│  │  Endpoints:                                          │   │
│  │  - GET /v1/gpu/endpoint/{ip}/health                 │   │
│  │  - GET /v1/gpu/endpoints (all endpoints)            │   │
│  └──────────────────────┬───────────────────────────────┘   │
└─────────────────────────┼───────────────────────────────────┘
                          │ gRPC/HTTP
                          ▼
           ┌──────────────────────────────┐
           │ LoxiLB Load Balancer         │
           │                              │
           │ Before routing to endpoint:  │
           │  1. Query endpoint health    │
           │     GET /endpoint/10.244.1.5 │
           │  2. Get health score         │
           │  3. Route to best endpoint   │
           └──────────────────────────────┘
```

### Implementation Tasks

#### Week 1: Kubelet Pod Resources API Integration

**Task 1.1: Implement Pod Resources Client** (`pkg/k8s/pod_resources.go`)
```go
package k8s

import (
    "context"
    "google.golang.org/grpc"
    podresourcesapi "k8s.io/kubelet/pkg/apis/podresources/v1"
)

const kubeletSocket = "/var/lib/kubelet/pod-resources/kubelet.sock"

type PodResourcesClient struct {
    conn   *grpc.ClientConn
    client podresourcesapi.PodResourcesListerClient
}

func NewPodResourcesClient() (*PodResourcesClient, error) {
    conn, err := grpc.Dial(
        fmt.Sprintf("unix://%s", kubeletSocket),
        grpc.WithInsecure(),
    )
    if err != nil {
        return nil, err
    }
    
    client := podresourcesapi.NewPodResourcesListerClient(conn)
    return &PodResourcesClient{conn: conn, client: client}, nil
}

func (c *PodResourcesClient) ListPodGPUs() ([]*PodGPUInfo, error) {
    resp, err := c.client.List(context.Background(), 
        &podresourcesapi.ListPodResourcesRequest{})
    if err != nil {
        return nil, err
    }
    
    var result []*PodGPUInfo
    for _, podResource := range resp.GetPodResources() {
        for _, container := range podResource.GetContainers() {
            for _, device := range container.GetDevices() {
                if device.ResourceName == "nvidia.com/gpu" {
                    info := &PodGPUInfo{
                        PodName:      podResource.Name,
                        PodNamespace: podResource.Namespace,
                        PodUID:       podResource.Uid,
                        GPUDeviceIDs: device.DeviceIds,  // ["0", "1"]
                    }
                    result = append(result, info)
                }
            }
        }
    }
    return result, nil
}
```

**Task 1.2: Test Pod Resources API**
```bash
# Deploy test pod with GPU
kubectl run test-gpu --image=nvidia/cuda:12.0-base --restart=Never \
  --limits=nvidia.com/gpu=1

# Verify agent can discover it
curl http://localhost:9090/v1/gpu/endpoints
# Should show the test pod's endpoint

# Check agent logs
kubectl logs -n monitoring -l app=gpu-agent | grep PodCorrelator
# Should show: "Mapped 10.244.1.X (test-gpu) -> GPUs [0]"
```

#### Week 2: Pod-to-Endpoint Correlation

**Task 2.1: Implement Pod Correlator** (`pkg/gpumon/pod_correlator.go`)
```go
type PodGPUMapping struct {
    PodIP       string
    PodName     string
    PodUID      string
    Namespace   string
    GPUDevices  []int      // [0, 1] for multi-GPU
    CgroupPath  string
    LastUpdate  time.Time
}

type PodCorrelator struct {
    k8sClient          kubernetes.Interface
    podResourcesClient *k8s.PodResourcesClient
    nodeName           string
    mappings           map[string]*PodGPUMapping  // podIP -> mapping
    mutex              sync.RWMutex
}

func (pc *PodCorrelator) discoverMappings() error {
    // 1. Get GPU assignments from Kubelet
    podGPUs, err := pc.podResourcesClient.ListPodGPUs()
    
    // 2. Get pod IPs from K8s API
    for _, podGPU := range podGPUs {
        pod, err := pc.k8sClient.CoreV1().Pods(podGPU.PodNamespace).Get(...)
        podIP := pod.Status.PodIP
        
        // 3. Build mapping
        mapping := &PodGPUMapping{
            PodIP:      podIP,
            PodName:    podGPU.PodName,
            GPUDevices: convertDeviceIDs(podGPU.GPUDeviceIDs),
        }
        newMappings[podIP] = mapping
    }
    
    // 4. Atomic update
    pc.mutex.Lock()
    pc.mappings = newMappings
    pc.mutex.Unlock()
    
    return nil
}
```

**Task 2.2: Add K8s RBAC**
```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: gpu-agent
rules:
- apiGroups: [""]
  resources: ["pods", "nodes"]
  verbs: ["get", "list", "watch"]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: gpu-agent
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: gpu-agent
subjects:
- kind: ServiceAccount
  name: gpu-agent
  namespace: monitoring
```

**Task 2.3: Update DaemonSet**
```yaml
spec:
  template:
    spec:
      serviceAccountName: gpu-agent  # NEW
      containers:
      - name: gpu-agent
        env:
        - name: NODE_NAME
          valueFrom:
            fieldRef:
              fieldPath: spec.nodeName
        volumeMounts:
        - name: kubelet-pod-resources  # NEW
          mountPath: /var/lib/kubelet/pod-resources
          readOnly: true
      volumes:
      - name: kubelet-pod-resources
        hostPath:
          path: /var/lib/kubelet/pod-resources
```

#### Week 3: Endpoint Health API & LoxiLB Integration

**Task 3.1: Implement Endpoint Tracker** (`pkg/gpumon/endpoint_tracker.go`)
```go
type GPUEndpointHealth struct {
    EndpointIP      string
    PodName         string
    GPUDevices      []int
    HealthScore     float32    // 0.0 to 1.0
    GPUMemoryFreeGB float32
    GPUUtilization  uint32
    ECCErrors       uint64
    Quarantined     bool
}

func (et *EndpointTracker) GetEndpointHealth(endpointIP string) (*GPUEndpointHealth, error) {
    // 1. Get pod-GPU mapping
    mapping := et.podCorrelator.GetMapping(endpointIP)
    
    // 2. Aggregate metrics from assigned GPUs
    health := &GPUEndpointHealth{EndpointIP: endpointIP}
    for _, gpuID := range mapping.GPUDevices {
        metrics := et.nvmlDriver.GetDeviceMetrics(gpuID)
        health.GPUMemoryFreeGB += metrics.MemoryFree
        health.GPUUtilization += metrics.Utilization
        health.ECCErrors += metrics.ECCErrors
    }
    
    // 3. Calculate health score
    health.HealthScore = et.calculateHealthScore(health)
    
    return health, nil
}
```

**Task 3.2: Add REST API Endpoints**
```go
// api/handler.go
func (h *APIHandler) GetEndpointHealth(w http.ResponseWriter, r *http.Request) {
    endpointIP := mux.Vars(r)["ip"]
    
    health, err := h.endpointTracker.GetEndpointHealth(endpointIP)
    if err != nil {
        http.Error(w, err.Error(), 404)
        return
    }
    
    json.NewEncoder(w).Encode(health)
}

// Routes:
// GET /v1/gpu/endpoint/{ip}/health
// GET /v1/gpu/endpoints
```

**Task 3.3: Update LoxiLB Integration**
See updated `09_LOXILB_INTEGRATION_DESIGN.md` for full integration details.

### Testing Strategy

**Test 1: Pod Discovery**
```bash
# Deploy 3 vLLM pods with GPUs
kubectl apply -f - <<EOF
apiVersion: v1
kind: Pod
metadata:
  name: vllm-0
spec:
  containers:
  - name: vllm
    image: vllm:latest
    resources:
      limits:
        nvidia.com/gpu: 1
---
# vllm-1, vllm-2 similar
EOF

# Verify agent discovered all 3
curl http://agent:9090/v1/gpu/endpoints
# Should show 3 endpoints with their GPU assignments
```

**Test 2: Endpoint Health Query**
```bash
# Get specific endpoint health
POD_IP=$(kubectl get pod vllm-0 -o jsonpath='{.status.podIP}')
curl http://agent:9090/v1/gpu/endpoint/$POD_IP/health

# Expected response:
{
  "endpoint_ip": "10.244.1.5",
  "pod_name": "vllm-0",
  "gpu_devices": [0],
  "health_score": 0.92,
  "gpu_memory_free_gb": 72.5,
  "gpu_utilization": 15,
  "ecc_errors": 0,
  "quarantined": false
}
```

**Test 3: Multi-GPU Pod**
```bash
# Deploy pod with 2 GPUs
kubectl run vllm-multi --image=vllm:latest --restart=Never \
  --limits=nvidia.com/gpu=2

# Verify mapping shows both GPUs
curl http://agent:9090/v1/gpu/endpoints | jq '.[] | select(.pod_name=="vllm-multi")'
# Should show: "gpu_devices": [0, 1]
```

**Test 4: Dynamic Pod Changes**
```bash
# Delete a pod
kubectl delete pod vllm-0

# Wait 10s for discovery cycle
sleep 10

# Verify mapping removed
curl http://agent:9090/v1/gpu/endpoints | jq 'length'
# Should show 2 endpoints (not 3)
```

### Success Criteria
- ✅ Accurate pod-to-GPU mapping via Kubelet API
- ✅ Endpoint health query returns pod-specific GPU metrics
- ✅ Multi-GPU pods correctly aggregate metrics
- ✅ Dynamic pod create/delete updates mappings within 10s
- ✅ LoxiLB can query endpoint health via REST API
- ✅ Health score correctly penalizes throttling/ECC errors
- ✅ < 2% CPU overhead for pod discovery

### Deliverables
- Pod Resources API client implementation
- Pod correlator with K8s integration
- Endpoint tracker with health scoring
- Updated REST API with endpoint endpoints
- RBAC manifests
- Updated DaemonSet with Pod Resources API access
- Integration tests for pod mapping
- Documentation update

---

## Phase 3: LoxiLB Routing Logic Integration (1 week)

### Goal
Update loxilb to use endpoint health for routing decisions

### Scope
**✅ Include:**
- REST API on agent for loxilb to query
- Real-time GPU capacity calculation
- Per-worker routing scores
- loxilb queries agent before routing

**❌ Exclude:**
- No request correlation yet
- No conversation tracking
- No vLLM-specific metrics

### New Metrics

| Metric | Type | Description |
|--------|------|-------------|
| `gpu_available_memory_bytes` | Gauge | Available GPU memory (not just used) |
| `gpu_active_processes` | Gauge | Count of processes using GPU |
| `gpu_routing_score` | Gauge | Recommended routing score (0.0-1.0) |
| `gpu_throttling_active` | Gauge | Boolean: GPU throttling? |

### Architecture Addition

```
┌─────────────────────────────────┐
│ loxilb Load Balancer            │
│                                 │
│ Routing Decision:               │
│  for each worker:               │
│    GET /gpu/capacity            │
│    score = calculate_score()    │
│  route_to(best_worker)          │
└─────────────┬───────────────────┘
              │ HTTP GET
              ▼
┌─────────────────────────────────┐
│ GPU Agent (on each worker)      │
│                                 │
│ GET /gpu/capacity:              │
│ {                               │
│   "available_memory_gb": 48,    │
│   "active_processes": 3,        │
│   "routing_score": 0.85,        │
│   "throttling": false           │
│ }                               │
└─────────────────────────────────┘
```

### Implementation Tasks

#### Week 1: Agent API
- [ ] Design REST API spec
  ```yaml
  /gpu/capacity:
    get:
      responses:
        200:
          schema:
            type: object
            properties:
              gpu_id: integer
              total_memory_gb: number
              used_memory_gb: number
              available_memory_gb: number  # Key for routing
              active_processes: integer
              queued_requests: integer  # Optional: from vLLM
              throttling: boolean
              temperature: number
              routing_score: number  # 0.0-1.0
  ```
- [ ] Implement capacity calculation
  ```go
  func CalculateRoutingScore(gpu GPUMetrics) float64 {
      memoryScore := gpu.AvailableMemory / gpu.TotalMemory
      processScore := 1.0 - (float64(gpu.ActiveProcesses) / 10.0)
      healthScore := gpu.Throttling ? 0.5 : 1.0
      return (memoryScore * 0.5) + (processScore * 0.3) + (healthScore * 0.2)
  }
  ```
- [ ] Add Swagger documentation

#### Week 2: loxilb Integration
- [ ] Update loxilb routing logic
  ```go
  // In loxilb
  func SelectWorker(workers []string) string {
      bestWorker := ""
      bestScore := 0.0
      
      for _, worker := range workers {
          resp := http.Get(worker + ":9090/gpu/capacity")
          var capacity GPUCapacity
          json.Unmarshal(resp.Body, &capacity)
          
          if capacity.RoutingScore > bestScore {
              bestScore = capacity.RoutingScore
              bestWorker = worker
          }
      }
      return bestWorker
  }
  ```
- [ ] Add caching (cache capacity for 1-5s)
- [ ] Test routing decisions
- [ ] Benchmark latency impact

### Success Criteria
- ✅ loxilb queries agent API successfully
- ✅ Routing decisions based on real GPU capacity
- ✅ Avoid routing to full/throttling GPUs
- ✅ API latency < 10ms
- ✅ Improved request distribution vs queue-only routing

### Deliverables
- Agent with REST API
- loxilb integration code
- Performance comparison (before/after)
- Updated documentation

---

## Phase 3: Request Correlation (3 weeks)

### Goal
Track individual requests from loxilb → vLLM → GPU, enabling per-request observability.

### Scope
**✅ Include:**
- Request ID propagation (loxilb → vLLM)
- eBPF correlation (request_id → PID → GPU)
- Request-level GPU usage tracking
- Conversation affinity routing

**❌ Exclude:**
- Still no vLLM-specific metrics (batch, KV cache)

### New Metrics

| Metric | Type | Description |
|--------|------|-------------|
| `gpu_request_memory_bytes` | Histogram | GPU memory per request |
| `gpu_request_duration_seconds` | Histogram | GPU execution time per request |
| `gpu_conversation_memory_bytes` | Gauge | GPU memory per conversation_id |
| `gpu_conversation_affinity_hits` | Counter | Requests routed to same GPU (session affinity) |

### Architecture Addition

```
┌─────────────────────────────────────────┐
│ loxilb                                  │
│  1. Generate request_id                 │
│  2. Add header: X-Request-ID            │
│  3. Route to worker                     │
│  4. Track conversation_id (sockproxy)   │
└───────────┬─────────────────────────────┘
            │ HTTP + X-Request-ID header
            ▼
┌─────────────────────────────────────────┐
│ vLLM Worker                             │
│  1. Extract X-Request-ID from header    │
│  2. Report to local agent:              │
│     POST /gpu/request/start             │
│     {"request_id": "...", "pid": ...}   │
│  3. Process request (GPU work)          │
│  4. Report completion:                  │
│     POST /gpu/request/end               │
└───────────┬─────────────────────────────┘
            │
            ▼
┌─────────────────────────────────────────┐
│ GPU Agent (eBPF correlation)            │
│  - Map: request_id → PID                │
│  - Map: PID → GPU usage (from eBPF)     │
│  - Correlate: request_id → GPU usage    │
│  - Report back to loxilb (optional)     │
└─────────────────────────────────────────┘
```

### Implementation Tasks

#### Week 1: Request ID Propagation
- [ ] Update loxilb to generate request_id
- [ ] Add X-Request-ID header to proxied requests
- [ ] Update loxilb to track conversation_id → request_id

#### Week 2: vLLM Instrumentation
**Option A: vLLM Middleware (Recommended for MVP)**
- [ ] Create vLLM middleware to report to agent
  ```python
  # In vLLM worker
  import requests
  
  class GPUAgentMiddleware:
      def __init__(self, agent_url="http://localhost:9090"):
          self.agent_url = agent_url
      
      def on_request_start(self, request_id):
          requests.post(f"{self.agent_url}/gpu/request/start", json={
              "request_id": request_id,
              "pid": os.getpid(),
              "timestamp": time.time()
          })
      
      def on_request_end(self, request_id):
          requests.post(f"{self.agent_url}/gpu/request/end", json={
              "request_id": request_id,
              "pid": os.getpid(),
              "timestamp": time.time()
          })
  ```
- [ ] Deploy modified vLLM

**Option B: eBPF-only (Future)**
- Hook vLLM Python functions with uprobes (more complex)

#### Week 3: Agent Correlation Logic
- [ ] Add correlation maps to eBPF
  ```c
  // Map: request_id → PID
  // Kernel requirement: 5.8+ for RINGBUF (used for events)
  //                     4.4+ for PERF_EVENT_ARRAY (fallback)
  struct {
      __uint(type, BPF_MAP_TYPE_HASH);
      __type(key, char[64]);  // request_id
      __type(value, struct {
          __u32 pid;
          __u64 start_ts;
          __u64 gpu_memory_snapshot;
      });
      __uint(max_entries, 10000);
  } request_correlation_map SEC(".maps");
  
  // Event streaming: use RINGBUF if kernel >= 5.8
  #if LINUX_VERSION_CODE >= KERNEL_VERSION(5, 8, 0)
  struct {
      __uint(type, BPF_MAP_TYPE_RINGBUF);
      __uint(max_entries, 1 << 24);  // 16MB
  } request_events SEC(".maps");
  #else
  struct {
      __uint(type, BPF_MAP_TYPE_PERF_EVENT_ARRAY);
  } request_events SEC(".maps");
  #endif
  ```
- [ ] Implement agent API:
  ```
  POST /gpu/request/start
  POST /gpu/request/end
  GET /gpu/request/{request_id}/stats
  ```
- [ ] Implement correlation logic in Go
- [ ] Export request-level Prometheus metrics

### Success Criteria
- ✅ Track request_id → GPU memory usage
- ✅ Report per-request GPU metrics
- ✅ Conversation affinity routing works
- ✅ Can troubleshoot slow requests (GPU vs queue)

### Deliverables
- vLLM middleware for request reporting
- Agent with correlation logic
- Request-level metrics in Prometheus
- End-to-end request tracing demo

---

## Phase 4: vLLM-Specific Metrics (3 weeks)

### Goal
Add AI-meaningful observability: batch efficiency, KV cache, scheduling insights.

### Scope
**✅ Include:**
- KV cache hit/miss tracking
- Batch formation efficiency
- vLLM scheduling insights
- Memory breakdown (weights vs KV cache vs activation)

### New Metrics

| Metric | Type | Description |
|--------|------|-------------|
| `vllm_batch_size` | Histogram | Batch size distribution |
| `vllm_batch_utilization` | Gauge | Batch efficiency (0.0-1.0) |
| `vllm_kv_cache_hits_total` | Counter | KV cache hits |
| `vllm_kv_cache_misses_total` | Counter | KV cache misses |
| `vllm_kv_cache_memory_bytes` | Gauge | KV cache memory usage |
| `vllm_prefill_duration_seconds` | Histogram | Prefill phase duration |
| `vllm_decode_duration_seconds` | Histogram | Decode phase duration |
| `vllm_preemption_total` | Counter | Requests preempted |

### Implementation Tasks

#### Week 1: vLLM Prometheus Polling (Quick Win)
- [ ] Poll vLLM's existing `/metrics` endpoint
- [ ] Parse and re-export metrics
- [ ] Combine with GPU metrics

#### Week 2: Enhanced vLLM Instrumentation
- [ ] Add detailed reporting to vLLM middleware
  ```python
  def on_batch_scheduled(self, batch_info):
      requests.post(f"{self.agent_url}/vllm/batch", json={
          "batch_id": batch_info.id,
          "batch_size": len(batch_info.requests),
          "prefill_count": batch_info.prefill_count,
          "decode_count": batch_info.decode_count,
          "total_tokens": batch_info.total_tokens,
      })
  ```
- [ ] Track KV cache operations
- [ ] Track preemption events

#### Week 3: Python uprobes (Advanced - Optional)

**Kernel Requirements:**
- **Minimum:** Kernel 3.5+ (basic uprobe support)
- **Recommended:** Kernel 5.10+ (stable uprobe infrastructure)
- **Note:** Python uprobes are complex and may break between Python versions

**Alternative:** Use USDT (User Statically-Defined Tracing) if available

- [ ] Implement uprobes on vLLM Python functions
  ```c
  // Kernel requirement: 3.5+ for uprobes
  // Note: Symbol resolution fragile across Python versions
  SEC("uprobe/python3/vllm.scheduler.Scheduler.schedule")
  int trace_vllm_schedule(struct pt_regs *ctx) {
      // Extract batch_size from Python object
      // WARNING: Requires Python internals knowledge
      // Store in eBPF map
  }
  ```
- [ ] Test uprobe stability across Python versions (3.8, 3.9, 3.10, 3.11)
- [ ] Consider USDT probes as more stable alternative
  ```bash
  # Check if vLLM has USDT probes
  readelf -n /path/to/vllm/binary | grep -A 10 stapsdt
  ```

### Success Criteria
- ✅ KV cache metrics visible
- ✅ Batch efficiency metrics available
- ✅ Can identify batching inefficiencies
- ✅ Can correlate vLLM metrics with GPU metrics

### Deliverables
- Enhanced vLLM instrumentation
- vLLM-specific metrics in Prometheus
- AI workload Grafana dashboard
- Optimization playbook (based on metrics)

---

## Phase 5: Multi-Vendor Production Support (3-4 weeks)

### Goal
Production-ready support for NVIDIA, AMD, AWS Trainium, and future accelerators.

### Scope
**✅ Include:**
- AMD ROCm driver implementation
- AWS Neuron/Trainium driver implementation
- Multi-tenant GPU accounting (all vendors)
- Per-namespace quotas (hardware-agnostic)
- Driver health monitoring
- Comprehensive alerting

### New Features

#### Week 1: AMD ROCm Driver Implementation

**AMD ROCm Driver** (`pkg/drivers/amd/rocm.go`):
```go
/*
#cgo LDFLAGS: -lrocm_smi64
#include <rocm_smi/rocm_smi.h>
*/
import "C"

type ROCmDriver struct {
    initialized bool
    deviceCount uint32
}

func (d *ROCmDriver) Init(config DriverConfig) error {
    ret := C.rsmi_init(0)
    if ret != C.RSMI_STATUS_SUCCESS {
        return fmt.Errorf("ROCm SMI init failed: %d", ret)
    }
    
    var count C.uint32_t
    C.rsmi_num_monitor_devices(&count)
    d.deviceCount = uint32(count)
    d.initialized = true
    return nil
}

func (d *ROCmDriver) GetDeviceMemory(deviceID int) (*MemoryInfo, error) {
    var memUsed, memTotal C.uint64_t
    
    // Get used memory
    ret := C.rsmi_dev_memory_usage_get(C.uint32_t(deviceID), 
                                        C.RSMI_MEM_TYPE_VRAM, 
                                        &memUsed)
    if ret != C.RSMI_STATUS_SUCCESS {
        return nil, fmt.Errorf("rsmi_dev_memory_usage_get failed")
    }
    
    // Get total memory
    ret = C.rsmi_dev_memory_total_get(C.uint32_t(deviceID), 
                                       C.RSMI_MEM_TYPE_VRAM, 
                                       &memTotal)
    if ret != C.RSMI_STATUS_SUCCESS {
        return nil, fmt.Errorf("rsmi_dev_memory_total_get failed")
    }
    
    return &MemoryInfo{
        Total: uint64(memTotal),
        Used:  uint64(memUsed),
        Free:  uint64(memTotal) - uint64(memUsed),
    }, nil
}

func (d *ROCmDriver) GetRunningProcesses(deviceID int) ([]*ProcessInfo, error) {
    // ROCm doesn't have direct process query API like NVML
    // Use /sys/class/kfd/kfd/proc for process tracking
    
    procDir := "/sys/class/kfd/kfd/proc"
    entries, err := os.ReadDir(procDir)
    if err != nil {
        return nil, err
    }
    
    result := []*ProcessInfo{}
    for _, entry := range entries {
        if !entry.IsDir() {
            continue
        }
        
        pid, err := strconv.Atoi(entry.Name())
        if err != nil {
            continue
        }
        
        // Check if process is using this GPU
        gpuFile := filepath.Join(procDir, entry.Name(), "gpu_id")
        data, _ := os.ReadFile(gpuFile)
        if strings.TrimSpace(string(data)) == fmt.Sprintf("%d", deviceID) {
            memFile := filepath.Join(procDir, entry.Name(), "vram")
            memData, _ := os.ReadFile(memFile)
            memUsed, _ := strconv.ParseUint(strings.TrimSpace(string(memData)), 10, 64)
            
            result = append(result, &ProcessInfo{
                PID:           uint32(pid),
                UsedGPUMemory: memUsed,
            })
        }
    }
    
    return result, nil
}
```

**Testing AMD Driver**:
- [ ] Test on AMD MI300X (Instinct)
- [ ] Test on AMD MI250X
- [ ] Verify process tracking via /sys/class/kfd
- [ ] Benchmark overhead vs rocm-smi

#### Week 2: AWS Neuron/Trainium Driver Implementation

**AWS Neuron Driver** (`pkg/drivers/aws/neuron.go`):
```go
/*
#cgo LDFLAGS: -lnrt
#include <nrt/nrt.h>
*/
import "C"

type NeuronDriver struct {
    initialized bool
    devices     []C.NRT_DEVICE
}

func (d *NeuronDriver) Init(config DriverConfig) error {
    ret := C.NRT_Initialize()
    if ret != C.NRT_SUCCESS {
        return fmt.Errorf("Neuron runtime init failed: %d", ret)
    }
    
    var count C.uint32_t
    C.NRT_GetDeviceCount(&count)
    
    d.devices = make([]C.NRT_DEVICE, count)
    for i := 0; i < int(count); i++ {
        C.NRT_GetDevice(C.uint32_t(i), &d.devices[i])
    }
    
    d.initialized = true
    return nil
}

func (d *NeuronDriver) GetDeviceMemory(deviceID int) (*MemoryInfo, error) {
    var memInfo C.NRT_MemoryInfo
    ret := C.NRT_GetDeviceMemoryInfo(d.devices[deviceID], &memInfo)
    if ret != C.NRT_SUCCESS {
        return nil, fmt.Errorf("NRT_GetDeviceMemoryInfo failed")
    }
    
    return &MemoryInfo{
        Total: uint64(memInfo.total),
        Used:  uint64(memInfo.used),
        Free:  uint64(memInfo.free),
    }, nil
}
```

**Note**: AWS Neuron API may differ - use neuron-monitor or neuron-top output parsing as fallback

#### Week 3: Multi-Tenant Support (Hardware-Agnostic)

**Namespace-based Quotas**:
```go
type NamespaceQuota struct {
    Namespace       string
    MaxGPUMemory    uint64  // Total GPU memory limit (bytes)
    MaxGPUs         int     // Max number of GPUs
    CurrentUsage    uint64  // Current GPU memory usage
    CurrentGPUCount int     // Current GPU count
}

func (gm *GPUMonitor) EnforceQuota(namespace string) error {
    quota := gm.quotas[namespace]
    if quota == nil {
        return nil // No quota set
    }
    
    if quota.CurrentUsage > quota.MaxGPUMemory {
        return fmt.Errorf("namespace %s exceeded GPU memory quota", namespace)
    }
    
    return nil
}
```

#### Week 4: Hardware Abstraction Testing
- [ ] Create unified test suite for all drivers
  ```go
  func TestDriverInterface(t *testing.T) {
      drivers := []GPUDriver{
          nvidia.NewNVMLDriver(),
          amd.NewROCmDriver(),
          aws.NewNeuronDriver(),
          mock.NewMockDriver(),
      }
      
      for _, driver := range drivers {
          t.Run(driver.Name(), func(t *testing.T) {
              testDriverBasicOps(t, driver)
              testDriverMemoryTracking(t, driver)
              testDriverProcessListing(t, driver)
          })
      }
  }
  ```
- [ ] Cross-platform testing (x86_64, ARM64)
- [ ] Performance benchmarks (overhead per driver)

#### Reliability
- [ ] Agent self-healing (restart on crash)
- [ ] eBPF program verification tests
- [ ] Graceful degradation (if eBPF fails, fall back to NVML)
- [ ] Metrics validation (sanity checks)

#### Alerting
- [ ] GPU OOM prediction alerts
- [ ] GPU throttling alerts
- [ ] Quota violation alerts
- [ ] Agent health alerts

### Implementation Tasks

#### Week 1: Multi-Tenancy
- [ ] Add namespace tracking to eBPF
- [ ] Implement quota enforcement
- [ ] Create billing reports API

#### Week 2: Hardware Abstraction
- [ ] Refactor to driver interface
- [ ] Implement AMD ROCm driver
- [ ] Test cross-platform

#### Week 3: Production Readiness
- [ ] Set up monitoring for agent itself
- [ ] Create runbooks
- [ ] Load testing (1000+ GPU nodes)
- [ ] Security review (eBPF safety)

### Success Criteria
- ✅ Multi-tenant quotas enforced
- ✅ Works on NVIDIA + AMD GPUs
- ✅ < 1% failure rate under load
- ✅ Complete observability + alerting
- ✅ Scales to 1000+ GPU nodes

### Deliverables
- Production-ready agent
- Multi-platform support
- Comprehensive documentation
- Incident response playbooks
- Performance benchmarks

---

## Phase 6: Advanced Features (Future)

### Potential Enhancements
- [ ] Predictive routing (ML-based capacity prediction)
- [ ] Auto-scaling based on GPU metrics
- [ ] GPU memory defragmentation recommendations
- [ ] Cross-datacenter GPU scheduling
- [ ] Support for MIG (Multi-Instance GPU)
- [ ] Support for GPU virtualization (vGPU)
- [ ] Integration with Kubernetes scheduler
- [ ] Cost optimization recommendations

---

## Phase 6: bpftime Integration - GPU-Internal Observability (4 weeks)

### Goal
Add **GPU-internal observability** by integrating bpftime as an optional, standalone data source for warp-level and SM-level metrics.

### Scope
**✅ Include:**
- bpftime as standalone sidecar container
- GPU agent reads bpftime eBPF maps (external data source)
- GPU-internal metrics (warp utilization, memory stalls, SM occupancy)
- Enhanced routing decisions with GPU-internal state
- Graceful degradation if bpftime unavailable

**❌ Exclude:**
- No bpftime development (use existing 3rdparty/bpftime)
- No custom GPU kernel instrumentation
- Not required for basic functionality (optional feature)

### Architecture: bpftime as Data Source

```
┌──────────────────────────────────────────────────────────────┐
│                     GPU Worker Node                          │
│                                                              │
│  Data Source 1: Kernel eBPF (managed by GPU agent)          │
│  ┌────────────────────────────────────────────────────┐     │
│  │ Maps: /sys/fs/bpf/gpu_*                            │     │
│  └────────────────────────────────────────────────────┘     │
│                                                              │
│  Data Source 2: bpftime (standalone container)              │
│  ┌────────────────────────────────────────────────────┐     │
│  │ bpftime Runtime                                    │     │
│  │ - Runs independently via LD_PRELOAD                │     │
│  │ - Injects eBPF into GPU kernels                    │     │
│  │ Maps: /sys/fs/bpf/bpftime/*                        │     │
│  └────────────────────────────────────────────────────┘     │
│                                                              │
│  Data Source 3: NVML (vendor library)                       │
│  ┌────────────────────────────────────────────────────┐     │
│  │ libnvidia-ml.so                                    │     │
│  └────────────────────────────────────────────────────┘     │
│                                                              │
│               ▲         ▲         ▲                          │
│               │         │         │                          │
│               └─────────┴─────────┘                          │
│                       │                                      │
│  ┌────────────────────────────────────────────────────┐     │
│  │  GPU Agent (Data Aggregator)                       │     │
│  │  • Reads kernel eBPF maps                          │     │
│  │  • Reads bpftime maps (if available)               │     │
│  │  • Polls NVML                                      │     │
│  │  • Exposes unified REST API                        │     │
│  └────────────────────────────────────────────────────┘     │
└──────────────────────────────────────────────────────────────┘
```

### New Metrics from bpftime

| Metric | Type | Description | Source |
|--------|------|-------------|--------|
| `gpu_warp_utilization_percent{endpoint_ip}` | Gauge | % of warps active | bpftime |
| `gpu_memory_stall_percent{endpoint_ip}` | Gauge | % time stalled on memory | bpftime |
| `gpu_sm_occupancy{endpoint_ip}` | Gauge | SM occupancy (0.0-1.0) | bpftime |
| `gpu_branch_divergence_total{endpoint_ip}` | Counter | Branch divergence events | bpftime |
| `gpu_kernel_execution_ns{endpoint_ip,kernel}` | Histogram | Per-kernel execution time | bpftime |
| `gpu_shared_memory_conflicts_total{endpoint_ip}` | Counter | Shared memory bank conflicts | bpftime |

### Implementation Tasks

#### Week 1: bpftime Setup & Map Access

**Prerequisites:**
- [ ] Build bpftime from `3rdparty/bpftime/`
- [ ] Test bpftime with CUDA sample programs
- [ ] Verify bpftime maps are pinned to `/sys/fs/bpf/bpftime/`
- [ ] Measure bpftime overhead (target < 2%)

**Task 1.1: Build bpftime**
```bash
cd 3rdparty/bpftime
mkdir build && cd build
cmake .. -DBUILD_GPU_SUPPORT=ON
make -j8
make install  # Installs to ~/.bpftime/
```

**Task 1.2: Test bpftime**
```bash
# Test with CUDA example
cd example/gpu/cuda-counter
make
bpftime load ./cuda-counter.bpf.o
bpftime start ./test-program

# Verify maps exist
ls -la /sys/fs/bpf/bpftime/
# Should see: gpu_warp_metrics_map, gpu_events_ringbuf, etc.
```

**Task 1.3: Implement bpftime Map Reader** (`pkg/gpumon/bpftime_reader.go`)
```go
package gpumon

import (
    "fmt"
    "os"
    "unsafe"
)

// #include "../gpu-ebpf/kernel/gpu_libdp.h"
import "C"

type BpftimeReader struct {
    enabled            bool
    warpMetricsMapFD   int
    kernelTimingMapFD  int
    eventsRingbufFD    int
}

func NewBpftimeReader() *BpftimeReader {
    return &BpftimeReader{enabled: false}
}

func (br *BpftimeReader) Init() error {
    // Check if bpftime is running
    if _, err := os.Stat("/sys/fs/bpf/bpftime/"); err != nil {
        tk.LogIt(tk.LogDebug, "[bpftime] Not available, skipping")
        return nil  // Not an error
    }
    
    // Open bpftime maps (read-only)
    warpMapPath := "/sys/fs/bpf/bpftime/gpu_warp_metrics_map"
    br.warpMetricsMapFD, err := unix.Open(warpMapPath, unix.O_RDONLY, 0)
    if err != nil {
        tk.LogIt(tk.LogWarning, "[bpftime] Failed to open warp metrics map: %v", err)
        return nil  // Graceful degradation
    }
    
    br.enabled = true
    tk.LogIt(tk.LogInfo, "[bpftime] Initialized successfully")
    return nil
}

func (br *BpftimeReader) GetWarpMetrics(pid uint32, gpuID uint32) (*WarpMetrics, error) {
    if !br.enabled {
        return nil, nil  // Return nil, not error
    }
    
    var key C.struct_bpftime_warp_key
    key.pid = C.__u32(pid)
    key.gpu_id = C.__u32(gpuID)
    
    var value C.struct_bpftime_warp_metrics
    ret := C.bpf_map_lookup_elem(C.int(br.warpMetricsMapFD),
                                  unsafe.Pointer(&key),
                                  unsafe.Pointer(&value))
    if ret != 0 {
        return nil, nil  // No data available
    }
    
    return &WarpMetrics{
        ActiveCycles:     uint64(value.active_cycles),
        StallCycles:      uint64(value.stall_cycles),
        ActiveThreads:    uint32(value.active_threads),
        MemoryStallPct:   float32(value.stall_cycles) / float32(value.active_cycles),
        WarpUtilization:  float32(value.active_threads) / 32.0,  // Warp size = 32
    }, nil
}

func (br *BpftimeReader) Close() error {
    if br.warpMetricsMapFD > 0 {
        unix.Close(br.warpMetricsMapFD)
    }
    return nil
}
```

**Task 1.4: Update Collector** (`pkg/gpumon/collector.go`)
```go
type Collector struct {
    kerneleBPF    *KerneleBPFReader  // Source 1
    bpftime       *BpftimeReader     // Source 2 (optional)
    nvml          *NVMLClient        // Source 3
}

func (c *Collector) Init() error {
    // Always initialize kernel eBPF and NVML
    c.kerneleBPF.Init()
    c.nvml.Init()
    
    // Try to initialize bpftime (optional)
    c.bpftime = NewBpftimeReader()
    if err := c.bpftime.Init(); err != nil {
        tk.LogIt(tk.LogWarning, "[Collector] bpftime unavailable: %v", err)
    }
    
    return nil
}

func (c *Collector) CollectMetrics(pid uint32, gpuID uint32) *GPUMetrics {
    // Read from all sources
    kernelStats := c.kerneleBPF.GetProcessStats(pid)
    bpftimeStats := c.bpftime.GetWarpMetrics(pid, gpuID)  // May be nil
    nvmlStats := c.nvml.GetDeviceStats(gpuID)
    
    metrics := &GPUMetrics{
        // From kernel eBPF (always available)
        PID:               pid,
        GPUID:             gpuID,
        MemoryAllocated:   kernelStats.MemAllocated,
        KernelLaunchCount: kernelStats.KernelCount,
        
        // From NVML (always available)
        Temperature:       nvmlStats.Temperature,
        PowerUsage:        nvmlStats.Power,
        DeviceUtilization: nvmlStats.Utilization,
        
        // From bpftime (optional)
        HasGPUInternalMetrics: (bpftimeStats != nil),
    }
    
    if bpftimeStats != nil {
        metrics.WarpUtilization = bpftimeStats.WarpUtilization
        metrics.MemoryStallPct = bpftimeStats.MemoryStallPct
        metrics.SMOccupancy = bpftimeStats.WarpUtilization * 0.85  // Approx
    }
    
    return metrics
}
```

#### Week 2: Sidecar Deployment

**Task 2.1: Create bpftime Sidecar DaemonSet**

```yaml
apiVersion: apps/v1
kind: DaemonSet
metadata:
  name: bpftime-agent
  namespace: monitoring
spec:
  selector:
    matchLabels:
      app: bpftime-agent
  template:
    metadata:
      labels:
        app: bpftime-agent
    spec:
      hostNetwork: true
      hostPID: true
      nodeSelector:
        nvidia.com/gpu: "true"
      
      volumes:
      - name: bpffs
        hostPath:
          path: /sys/fs/bpf
          
      containers:
      - name: bpftime
        image: ghcr.io/eunomia-bpf/bpftime:latest
        securityContext:
          privileged: true
          capabilities:
            add:
            - SYS_ADMIN
            - SYS_PTRACE
        
        volumeMounts:
        - name: bpffs
          mountPath: /sys/fs/bpf
          mountPropagation: Bidirectional
        
        env:
        - name: BPFTIME_BPF_PROGRAM
          value: "/etc/bpftime/gpu_monitor.bpf.o"
        
        command:
        - /bin/sh
        - -c
        - |
          # Load GPU monitoring eBPF program
          bpftime load $BPFTIME_BPF_PROGRAM
          
          # Pin maps to /sys/fs/bpf/bpftime/
          mkdir -p /sys/fs/bpf/bpftime
          bpftime pin-maps /sys/fs/bpf/bpftime/
          
          # Keep running
          sleep infinity
        
        livenessProbe:
          exec:
            command:
            - sh
            - -c
            - "test -e /sys/fs/bpf/bpftime/gpu_warp_metrics_map"
          initialDelaySeconds: 10
          periodSeconds: 30
```

**Task 2.2: Update GPU Agent DaemonSet**
```yaml
# No changes needed! GPU agent auto-detects bpftime
# Just ensure shared BPF filesystem
spec:
  template:
    spec:
      volumes:
      - name: bpffs
        hostPath:
          path: /sys/fs/bpf
      
      containers:
      - name: gpu-agent
        env:
        - name: BPFTIME_ENABLED
          value: "auto"  # Auto-detect if bpftime is running
        
        volumeMounts:
        - name: bpffs
          mountPath: /sys/fs/bpf
          mountPropagation: HostToContainer  # Read-only propagation
```

#### Week 3: Enhanced Routing with GPU-Internal Metrics

**Task 3.1: Update Routing Score Calculation**
```go
// pkg/api/routing.go
func (a *APIHandler) CalculateRoutingScore(endpointIP string) float32 {
    metrics := a.collector.GetEndpointMetrics(endpointIP)
    
    // Base score from kernel eBPF + NVML
    baseScore := calculateBaseScore(metrics)
    
    // Enhanced score with bpftime metrics (if available)
    if metrics.HasGPUInternalMetrics {
        // Penalize high memory stalls
        stallPenalty := metrics.MemoryStallPct * 0.3
        
        // Reward high warp utilization
        warpBonus := metrics.WarpUtilization * 0.2
        
        // Penalize low SM occupancy
        occupancyPenalty := (1.0 - metrics.SMOccupancy) * 0.2
        
        enhancedScore := baseScore - stallPenalty + warpBonus - occupancyPenalty
        
        tk.LogIt(tk.LogDebug, "[Routing] Enhanced score for %s: base=%.2f enhanced=%.2f",
                 endpointIP, baseScore, enhancedScore)
        
        return enhancedScore
    }
    
    return baseScore
}
```

**Task 3.2: Add GPU-Internal Metrics to API**
```yaml
# api/swagger.yml (add to GPUEndpointHealth)
GPUEndpointHealth:
  type: object
  properties:
    # ... existing fields ...
    
    # NEW: GPU-internal metrics (from bpftime)
    has_gpu_internal_metrics:
      type: boolean
      description: Whether GPU-internal metrics are available
    warp_utilization:
      type: number
      format: float
      description: Warp utilization (0.0-1.0)
    memory_stall_pct:
      type: number
      format: float
      description: Percentage of time stalled on memory
    sm_occupancy:
      type: number
      format: float
      description: SM occupancy (0.0-1.0)
```

#### Week 4: Testing & Documentation

**Task 4.1: Performance Testing**
```bash
# Test overhead with bpftime enabled vs disabled
# Scenario 1: Without bpftime
kubectl delete ds bpftime-agent -n monitoring
# Run benchmark
./benchmark_vllm.sh --duration 300s

# Scenario 2: With bpftime
kubectl apply -f manifests/bpftime-daemonset.yaml
# Wait for bpftime to start
sleep 30
# Run same benchmark
./benchmark_vllm.sh --duration 300s

# Compare:
# - Latency (p50, p99)
# - Throughput
# - GPU agent CPU usage
# - bpftime CPU usage
```

**Task 4.2: Validate Graceful Degradation**
```bash
# Test 1: Start GPU agent without bpftime
kubectl delete ds bpftime-agent -n monitoring
kubectl logs -n monitoring -l app=gpu-agent | grep bpftime
# Should see: "[bpftime] Not available, skipping"

# Verify metrics still work
curl http://gpu-agent:8080/gpu/worker/10.0.1.5/health
# Should have:
# - has_gpu_internal_metrics: false
# - warp_utilization: null
# - memory_stall_pct: null

# Test 2: Start bpftime after GPU agent
kubectl apply -f manifests/bpftime-daemonset.yaml
sleep 30
kubectl logs -n monitoring -l app=gpu-agent | grep bpftime
# Should see: "[bpftime] Initialized successfully"

# Verify enhanced metrics now available
curl http://gpu-agent:8080/gpu/worker/10.0.1.5/health
# Should have:
# - has_gpu_internal_metrics: true
# - warp_utilization: 0.85
# - memory_stall_pct: 0.12
```

**Task 4.3: Documentation**
- [ ] Update README with bpftime setup instructions
- [ ] Document bpftime deployment options (sidecar vs standalone)
- [ ] Add troubleshooting guide for bpftime issues
- [ ] Create Grafana dashboard with GPU-internal metrics
- [ ] Add alert rules for high memory stalls

### Success Criteria
- ✅ bpftime runs as standalone sidecar
- ✅ GPU agent reads bpftime maps successfully
- ✅ GPU-internal metrics visible in API/Prometheus
- ✅ Graceful degradation when bpftime unavailable
- ✅ Routing improved with GPU-internal metrics
- ✅ < 2% overhead from bpftime
- ✅ Documentation complete

### Deliverables
- bpftime DaemonSet manifest
- BpftimeReader implementation
- Enhanced routing with GPU-internal metrics
- Updated Swagger API
- Performance test results
- Documentation and troubleshooting guide

---

## Implementation Timeline Summary

| Phase | Duration | Cumulative | Key Milestone |
|-------|----------|------------|---------------|
| Phase 1: MVP | 2-3 weeks | 3 weeks | Basic monitoring works |
| Phase 2: loxilb Integration | 2 weeks | 5 weeks | Intelligent routing enabled |
| Phase 3: Request Correlation | 3 weeks | 8 weeks | Full request tracing |
| Phase 4: vLLM Metrics | 3 weeks | 11 weeks | AI-meaningful observability |
| Phase 5: Production | 2-3 weeks | 14 weeks | Production-ready |
| Phase 6: bpftime Integration | 4 weeks | 18 weeks | GPU-internal observability (optional) |

**Total MVP → Production: ~3.5 months**  
**Total MVP → Production + bpftime: ~4.5 months**

---

## Decision Points Between Phases

### After Phase 1:
**Go/No-Go Decision:**
- Can we successfully track per-process GPU memory?
- Is overhead acceptable (< 5% CPU)?
- Are metrics accurate?

**If NO:** Re-evaluate eBPF approach, consider alternatives

### After Phase 2:
**Go/No-Go Decision:**
- Does capacity-based routing improve performance?
- Is API latency acceptable (< 10ms)?
- Does loxilb integration work reliably?

**If NO:** Optimize or simplify routing logic

### After Phase 3:
**Go/No-Go Decision:**
- Can we correlate requests reliably?
- Is vLLM instrumentation maintainable?
- Do we see value in request-level tracing?

**If NO:** Consider alternative correlation methods

### After Phase 4:
**Go/No-Go Decision:**
- Are vLLM metrics useful for optimization?
- Is uprobe approach stable?
- Do we need more AI framework integrations?

**Decide:** Continue to production vs add more frameworks

---

## Risk Mitigation

### Technical Risks

| Risk | Mitigation |
|------|------------|
| eBPF kprobes unstable on some kernels | Test on multiple kernel versions, fall back to NVML |
| CUDA API changes break kprobes | Use stable kernel functions, add version detection |
| vLLM instrumentation fragile | Minimize changes, use middleware pattern |
| Overhead too high | Profile and optimize, adjust polling frequency |
| NVML not available | Graceful degradation to eBPF-only metrics |

### Operational Risks

| Risk | Mitigation |
|------|------------|
| Agent crashes take down monitoring | Self-healing, health checks, redundancy |
| Metrics overwhelm Prometheus | Sampling, aggregation, cardinality limits |
| loxilb routing loop | Circuit breakers, fallback to queue-based routing |
| Security concerns with eBPF | eBPF verifier, security review, audit logs |

---

## Success Metrics by Phase

### Phase 1 (MVP)
- Agent running on 100% of GPU nodes
- < 5% CPU overhead
- All target metrics collecting

### Phase 2 (Routing)
- 20% improvement in GPU utilization
- 30% reduction in OOM events
- < 10ms routing decision latency

### Phase 3 (Correlation)
- 100% request traceability
- < 1% correlation errors
- MTTR (mean time to resolution) reduced by 50%

### Phase 4 (vLLM)
- KV cache hit rate visibility
- 15% improvement in batch efficiency
- 10+ optimization insights

### Phase 5 (Production)
- 99.9% uptime
- Support for 3+ GPU vendors
- < 1 incident per month

---

## Getting Started

### Immediate Next Steps
1. Clone loxilb repository
2. Set up development environment (GPU node with NVIDIA drivers)
3. Start Phase 1, Week 1 tasks
4. Schedule weekly progress reviews
5. Plan Phase 1 Go/No-Go meeting (Week 3)

**Let's build incrementally and validate at each phase!** 🚀
