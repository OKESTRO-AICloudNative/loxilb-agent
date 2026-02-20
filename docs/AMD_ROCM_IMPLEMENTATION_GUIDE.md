# AMD ROCm Implementation Guide

## Document Information

| Field | Value |
|-------|-------|
| Version | 1.0.0 |
| Status | Implementation Ready |
| Date | 2026-02-19 |
| Prerequisite | [UNIFIED_ACCELERATOR_DESIGN.md](UNIFIED_ACCELERATOR_DESIGN.md) |
| Audience | Developers implementing AMD ROCm support |

---

## 1. Scope

This guide provides step-by-step implementation instructions for adding AMD ROCm GPU support to the loxilb-ebpf-agent. It covers the practical details that complement the architectural decisions in [UNIFIED_ACCELERATOR_DESIGN.md](UNIFIED_ACCELERATOR_DESIGN.md).

**What this guide covers:**
- Development environment setup for AMD ROCm
- Implementation order with file-by-file instructions
- AMD-specific gotchas and differences from NVIDIA
- Testing on AMD hardware and in CI (without AMD GPUs)
- Container deployment with ROCm runtime

**What this guide does NOT cover:**
- High-level architecture decisions (see design doc)
- Intel Level Zero or Huawei Ascend support
- AI framework marker changes (markers are hardware-agnostic)

---

## 2. Development Environment

### 2.1 AMD ROCm SDK Installation

```bash
# Ubuntu 22.04 (recommended)
wget https://repo.radeon.com/amdgpu-install/6.0/ubuntu/jammy/amdgpu-install_6.0.60000-1_all.deb
sudo apt install ./amdgpu-install_6.0.60000-1_all.deb
sudo amdgpu-install --usecase=rocm

# Verify installation
rocminfo          # Should list AMD GPUs
rocm-smi          # Should show GPU status
hipcc --version   # HIP compiler

# Development libraries (for CGO)
sudo apt install rocm-smi-lib-dev  # provides librocm_smi64.so + headers
sudo apt install hip-dev            # provides libamdhip64.so + headers
```

### 2.2 Library Locations

After ROCm installation, libraries are at:

```
/opt/rocm/lib/
├── libamdhip64.so      → HIP runtime (equivalent of libcudart.so)
├── libamdhip64.so.6    → versioned
├── librocm_smi64.so    → Device management (equivalent of libnvidia-ml.so)
├── librocm_smi64.so.7  → versioned
├── libhsa-runtime64.so → Low-level HSA runtime
└── librocblas.so       → BLAS library (loaded by AI frameworks)

/opt/rocm/include/
├── hip/hip_runtime.h       → HIP API declarations
├── rocm_smi/rocm_smi.h     → ROCm SMI API declarations
└── hsa/hsa.h               → HSA API declarations
```

### 2.3 Verifying AMD GPU Access

```bash
# Check GPU devices
ls /dev/kfd            # AMD kernel fusion driver
ls /dev/dri/renderD*   # DRI render nodes (one per GPU)

# In /proc/PID/maps of a HIP application:
# 7f1234560000-7f12345a0000 r-xp ... /opt/rocm/lib/libamdhip64.so.6
# This is what the agent scans for auto-detection
```

---

## 3. Implementation Order

Follow these phases. Each phase is independently testable.

### Phase 1: AcceleratorDriver Interface (`pkg/accelmon/`)

Create the shared interface and types first. These have no vendor dependencies.

**Files to create:**

```
pkg/accelmon/
├── driver.go            # AcceleratorDriver interface
├── types.go             # DeviceMetrics, RuntimeProcessStats, UprobeTarget
├── registry.go          # AcceleratorRegistry
├── probe_selector.go    # ProbeSet selection logic
└── detect.go            # Hardware auto-detection (/proc/PID/maps scanner)
```

**Implementation notes:**

`driver.go` — Copy the interface exactly from design doc section 3.1. The interface is vendor-neutral.

`types.go` — Copy types from design doc section 3.2. Important: `DeviceMetrics` must be a **superset** of the existing `GPUMetrics` fields so the NVIDIA wrapper conversion is lossless.

`detect.go` — The `/proc/PID/maps` scanner:

```go
package accelmon

import (
    "bufio"
    "fmt"
    "os"
    "strings"
)

// RuntimeSignature maps library filename patterns to vendor types
var RuntimeSignature = map[string]AcceleratorType{
    "libcudart.so":    AccelNVIDIA,
    "libamdhip64.so":  AccelAMD,
    "libze_loader.so": AccelIntel,
    "libascendcl.so":  AccelHuawei,
}

// DetectVendorForPID scans /proc/PID/maps for runtime library signatures
func DetectVendorForPID(pid int) (AcceleratorType, string, error) {
    path := fmt.Sprintf("/proc/%d/maps", pid)
    f, err := os.Open(path)
    if err != nil {
        return AccelUnknown, "", err
    }
    defer f.Close()

    scanner := bufio.NewScanner(f)
    for scanner.Scan() {
        line := scanner.Text()
        for sig, vendor := range RuntimeSignature {
            if strings.Contains(line, sig) {
                // Extract full library path from the maps line
                // Format: addr-addr perms offset dev inode pathname
                fields := strings.Fields(line)
                if len(fields) >= 6 {
                    return vendor, fields[len(fields)-1], nil
                }
            }
        }
    }
    return AccelUnknown, "", nil
}
```

`registry.go` — Copy from design doc section 3.3. The `DetectAndRegister` method uses `detect.go` to find hardware.

### Phase 2: NVIDIA Driver Wrapper (`pkg/accelmon/nvidia/`)

Wrap existing code — **no functionality changes**.

**Files to create:**

```
pkg/accelmon/nvidia/
├── driver.go        # NVIDIADriver struct implementing AcceleratorDriver
└── convert.go       # GPUMetrics → DeviceMetrics, CUDAProcessStats → RuntimeProcessStats
```

**Build constraint:**

```go
//go:build linux && cgo

package nvidia
```

The NVIDIA driver imports existing packages:

```go
import (
    "github.com/loxilb-io/loxilb-ebpf-agent/pkg/accelmon"
    "github.com/loxilb-io/loxilb-ebpf-agent/pkg/gpumon"
)
```

**Key conversion in `convert.go`:**

```go
func convertDeviceMetrics(nvml *gpumon.GPUMetrics) *accelmon.DeviceMetrics {
    return &accelmon.DeviceMetrics{
        DeviceID:           nvml.DeviceID,
        DeviceName:         nvml.DeviceName,
        Vendor:             "nvidia",
        Temperature:        nvml.Temperature,
        PowerUsage:         nvml.PowerUsage,
        MemoryTotal:        nvml.MemoryTotal,
        MemoryUsed:         nvml.MemoryUsed,
        MemoryFree:         nvml.MemoryFree,
        ComputeUtilization: nvml.GPUUtilization,  // Field rename
        MemoryUtilization:  nvml.MemoryUtilization,
        IsThrottling:       nvml.IsThrottling,
        ECCErrors:          nvml.ECCErrors,
        ClockCompute:       nvml.ClockSM,          // Field rename
        ClockMemory:        nvml.ClockMemory,
        LastUpdate:         nvml.LastUpdate,
    }
}
```

**Validation:** All existing tests must pass unchanged. The wrapper is purely additive.

### Phase 3: AMD ROCm SMI Device Management (`pkg/accelmon/amd/`)

New CGO bridge for AMD device metrics.

**Files to create:**

```
pkg/accelmon/amd/
├── driver.go       # AMDDriver struct implementing AcceleratorDriver
├── rocm_smi.go     # CGO bridge to librocm_smi64.so
└── convert.go      # ROCm types → DeviceMetrics
```

**Build constraint:**

```go
//go:build linux && cgo && amd

package amd
```

This ensures the AMD driver is only compiled when explicitly requested: `go build -tags amd`.

**CGO bridge (`rocm_smi.go`):**

```go
/*
#cgo LDFLAGS: -lrocm_smi64
#cgo CFLAGS: -I/opt/rocm/include
#include <rocm_smi/rocm_smi.h>
#include <stdlib.h>

// Wrapper functions to avoid complex CGO parameter passing
static int rsmi_init_wrapper() {
    return (int)rsmi_init(0);
}

static int rsmi_num_devices_wrapper(unsigned int *count) {
    return (int)rsmi_num_monitor_devices(count);
}

static int rsmi_temp_get_wrapper(unsigned int dev, long long *temp) {
    int64_t t;
    rsmi_status_t ret = rsmi_dev_temp_metric_get(
        dev, RSMI_TEMP_TYPE_EDGE, RSMI_TEMP_CURRENT, &t);
    *temp = (long long)t;
    return (int)ret;
}

static int rsmi_power_get_wrapper(unsigned int dev, unsigned long long *power) {
    uint64_t p;
    rsmi_status_t ret = rsmi_dev_power_ave_get(dev, 0, &p);
    *power = (unsigned long long)p;
    return (int)ret;
}

static int rsmi_memory_total_wrapper(unsigned int dev, unsigned long long *total) {
    uint64_t t;
    rsmi_status_t ret = rsmi_dev_memory_total_get(dev, RSMI_MEM_TYPE_VRAM, &t);
    *total = (unsigned long long)t;
    return (int)ret;
}

static int rsmi_memory_used_wrapper(unsigned int dev, unsigned long long *used) {
    uint64_t u;
    rsmi_status_t ret = rsmi_dev_memory_usage_get(dev, RSMI_MEM_TYPE_VRAM, &u);
    *used = (unsigned long long)u;
    return (int)ret;
}

static int rsmi_busy_percent_wrapper(unsigned int dev, unsigned int *busy) {
    uint32_t b;
    rsmi_status_t ret = rsmi_dev_busy_percent_get(dev, &b);
    *busy = (unsigned int)b;
    return (int)ret;
}

static int rsmi_device_name_wrapper(unsigned int dev, char *name, int len) {
    return (int)rsmi_dev_name_get(dev, name, (size_t)len);
}
*/
import "C"
```

**ROCm SMI vs NVML API mapping:**

| Operation | NVML | ROCm SMI |
|-----------|------|----------|
| Initialize | `nvmlInit()` | `rsmi_init(0)` |
| Device count | `nvmlDeviceGetCount()` | `rsmi_num_monitor_devices()` |
| Temperature | `nvmlDeviceGetTemperature()` → mC | `rsmi_dev_temp_metric_get()` → **millidegrees** (divide by 1000) |
| Power | `nvmlDeviceGetPowerUsage()` → mW | `rsmi_dev_power_ave_get()` → **microwatts** (divide by 1000) |
| Memory total | `nvmlDeviceGetMemoryInfo()` → bytes | `rsmi_dev_memory_total_get(VRAM)` → bytes |
| Memory used | `nvmlDeviceGetMemoryInfo()` → bytes | `rsmi_dev_memory_usage_get(VRAM)` → bytes |
| GPU util | `nvmlDeviceGetUtilizationRates()` → 0-100 | `rsmi_dev_busy_percent_get()` → 0-100 |
| ECC errors | `nvmlDeviceGetTotalEccErrors()` | `rsmi_dev_ecc_count_get()` |
| Shutdown | `nvmlShutdown()` | `rsmi_shut_down()` |

**Gotcha: Unit differences.** ROCm SMI returns temperature in millidegrees and power in microwatts, while NVML returns millidegrees and milliwatts. The conversion layer must normalize these to the common `DeviceMetrics` units (degrees Celsius and milliwatts).

### Phase 4: AMD HIP eBPF Program

**File to create:**

```
gpu-ebpf/headers/accel_trace_common.h   # Shared event header
gpu-ebpf/programs/hip_runtime_trace.bpf.c  # HIP runtime uprobes
```

Copy `accel_trace_common.h` from design doc section 5.3. This header defines the vendor-neutral event structure used by all accelerator eBPF programs.

**HIP vs CUDA eBPF differences:**

| Aspect | CUDA eBPF | HIP eBPF |
|--------|-----------|----------|
| Library target | `libcudart.so` | `libamdhip64.so` |
| Ring buffer name | `cuda_trace_events` | `hip_trace_events` |
| Vendor field | `ACCEL_VENDOR_NVIDIA` | `ACCEL_VENDOR_AMD` |
| Function names | `cudaMalloc` | `hipMalloc` |
| `dim3` passing | By value in regs (RDX, RCX) | **Same x86_64 ABI** |
| `MemcpyKind` enum | `cudaMemcpyHostToDevice=1` | `hipMemcpyHostToDevice=1` (**identical values**) |
| Error codes | CUDA-specific | HIP-specific (different numbers) |

**Key insight:** Because HIP was designed as a CUDA compatibility layer, the parameter layouts, enum values, and calling conventions are nearly identical on x86_64. The eBPF program for HIP is structurally identical to the CUDA program — only symbol names and the vendor tag differ.

**Build integration:**

```makefile
# gpu-ebpf/Makefile addition
ifdef ENABLE_AMD
BPF_PROGS += hip_runtime_trace.bpf.o
CFLAGS += -DENABLE_AMD
endif
```

### Phase 5: HIP Uprobe Monitor (`pkg/accelmon/amd/hip_uprobe.go`)

This mirrors `pkg/gpumon/cuda_uprobe.go` for HIP functions.

**Key differences from CUDA uprobe monitor:**

1. **Library discovery:** Scan for `libamdhip64.so` instead of `libcudart.so`
2. **Function names:** `hipMalloc`, `hipFree`, etc.
3. **BPF object path:** `hip_runtime_trace.bpf.o` instead of `cuda_runtime_trace.bpf.o`
4. **Ring buffer map name:** `hip_trace_events` instead of `cuda_trace_events`
5. **Event vendor field:** Always `ACCEL_VENDOR_AMD`

The event processing pipeline (ring buffer reader, per-process aggregation, statistics) is identical to the CUDA implementation since both use the shared `accel_trace_event` structure.

### Phase 6: Wire into GPUMonitor

Update `pkg/gpumon/monitor.go` to use `AcceleratorRegistry`:

```go
// In NewGPUMonitor():
registry := accelmon.NewAcceleratorRegistry()
if err := registry.DetectAndRegister(ctx, configFromOpts(opts)); err != nil {
    logrus.Warnf("accelerator detection: %v", err)
}
monitor.accelRegistry = registry

// In collectAndProcess():
deviceMetrics := monitor.accelRegistry.GetAllDeviceMetrics()
processStats := monitor.accelRegistry.GetAllProcessStats()
```

### Phase 7: Prometheus Metrics

Add `vendor` label to accelerator-related metrics:

```go
// Before (NVIDIA-only):
gpuTemperature = prometheus.NewGaugeVec(
    prometheus.GaugeOpts{Name: "loxilb_agent_gpu_temperature_celsius"},
    []string{"device", "device_name"},
)

// After (multi-vendor):
accelTemperature = prometheus.NewGaugeVec(
    prometheus.GaugeOpts{Name: "loxilb_agent_accel_temperature_celsius"},
    []string{"device", "device_name", "vendor"},
)
```

Backward compatibility: keep old `loxilb_agent_cuda_*` metrics as aliases for `vendor="nvidia"` until v3.0.

---

## 4. AMD-Specific Gotchas

### 4.1 ROCm Version Compatibility

| ROCm Version | `libamdhip64.so` ABI | `librocm_smi64.so` ABI | Notes |
|-------------|---------------------|------------------------|-------|
| 5.x | `.so.5` | `.so.5` | Legacy, avoid |
| 6.0-6.2 | `.so.6` | `.so.7` | Recommended minimum |
| 6.3+ | `.so.6` | `.so.7` | Latest stable |

The CGO bridge should link against the unversioned `.so` (which symlinks to the versioned one), not a specific version.

### 4.2 HIP on NVIDIA (hipcc -platform nvidia)

AMD HIP can target NVIDIA GPUs via the CUDA backend. In this case, the process loads **both** `libamdhip64.so` and `libcudart.so`. The auto-detection logic should:

1. Check for `libamdhip64.so` first (preferred — the application chose HIP)
2. If both are present, use HIP as the runtime probe target
3. For device management, use whichever management library matches the physical hardware (NVML for NVIDIA GPUs, ROCm SMI for AMD GPUs)

### 4.3 Multi-GPU Mixed Vendor

On rare systems with both NVIDIA and AMD GPUs:
- `AcceleratorRegistry` creates **both** drivers
- Each driver manages its own GPU devices (no ID collision thanks to per-vendor device enumeration)
- The `GetAllDeviceMetrics()` method offsets device IDs to create a global namespace
- Prometheus metrics include `vendor` label for disambiguation

### 4.4 Container Runtime Differences

| Aspect | NVIDIA | AMD |
|--------|--------|-----|
| Container runtime | nvidia-container-runtime | Native (no special runtime needed) |
| Device access | `--gpus all` or `NVIDIA_VISIBLE_DEVICES` | `--device /dev/kfd --device /dev/dri` |
| Library injection | nvidia-container-runtime injects NVML + CUDA | User must mount `/opt/rocm/lib` |
| K8s device plugin | `nvidia.com/gpu` | `amd.com/gpu` |

**DaemonSet update for AMD:**

```yaml
volumes:
  - name: rocm-libs
    hostPath:
      path: /opt/rocm/lib
      type: DirectoryOrCreate
containers:
  - name: gpu-agent
    volumeMounts:
      - name: rocm-libs
        mountPath: /opt/rocm/lib
        readOnly: true
    env:
      - name: LD_LIBRARY_PATH
        value: "/opt/rocm/lib:$(LD_LIBRARY_PATH)"
```

### 4.5 Process Discovery Edge Cases

AMD processes may load HIP lazily (not at startup). The agent should:
- Re-scan `/proc/PID/maps` periodically (every 30s by default)
- Handle the case where a process starts without HIP and loads it later
- Not detach probes when a process unloads a library temporarily (e.g., during dlclose/dlopen cycles)

---

## 5. Testing Without AMD Hardware

### 5.1 Mock Testing Strategy

For CI environments without AMD GPUs, use interface-level mocking:

```go
// pkg/accelmon/amd/driver_test.go
//go:build !amd

package amd

// TestAMDDriverInterface verifies the driver compiles and
// satisfies AcceleratorDriver interface (no CGO needed)
func TestAMDDriverInterface(t *testing.T) {
    var _ accelmon.AcceleratorDriver = (*AMDDriver)(nil)
}
```

For the eBPF program, test compilation only (no loading):

```bash
# CI: compile HIP BPF program to verify correctness
clang -O2 -target bpf -c gpu-ebpf/programs/hip_runtime_trace.bpf.c \
    -I gpu-ebpf/headers/ -o /dev/null
```

### 5.2 Integration Testing on AMD Hardware

For labs with AMD GPUs:

```bash
# Build with AMD support
go build -tags amd -o loxilb-agent .

# Run with AMD auto-detection
sudo ./loxilb-agent --log-level=debug --accel-auto-detect=true

# Verify AMD detected in logs:
# INFO[0001] Accelerator detected: amd-rocm (2 devices)
# INFO[0001] HIP runtime library: /opt/rocm/lib/libamdhip64.so.6

# Verify metrics:
curl localhost:9090/metrics | grep 'vendor="amd"'
```

### 5.3 Probe Selection Testing

Test the probe selection matrix without hardware:

```go
func TestProbeSelection(t *testing.T) {
    // Mock /proc/PID/maps content
    mapsContent := `
7f1234560000-7f12345a0000 r-xp 00000000 08:01 12345 /opt/rocm/lib/libamdhip64.so.6
7f12346b0000-7f12346c0000 r-xp 00000000 08:01 12346 /usr/local/lib/libvllm_markers.so
`
    ps := SelectProbesFromMaps(mapsContent)
    assert.Equal(t, AccelAMD, ps.Accelerator)
    assert.Equal(t, "hip_runtime_trace.bpf.o", ps.RuntimeProbe)
    assert.Equal(t, FrameworkVLLM, ps.Framework)
    assert.Equal(t, "vllm_marker_uprobe.bpf.o", ps.MarkerProbe)
}
```

---

## 6. Checklist

### Phase 1: Interface (no vendor deps)
- [ ] Create `pkg/accelmon/driver.go` with `AcceleratorDriver` interface
- [ ] Create `pkg/accelmon/types.go` with vendor-neutral types
- [ ] Create `pkg/accelmon/registry.go` with `AcceleratorRegistry`
- [ ] Create `pkg/accelmon/detect.go` with `/proc/PID/maps` scanner
- [ ] Create `pkg/accelmon/probe_selector.go` with `ProbeSet` logic
- [ ] Unit tests for `detect.go` and `probe_selector.go`

### Phase 2: NVIDIA wrapper (existing code)
- [ ] Create `pkg/accelmon/nvidia/driver.go` wrapping existing NVML + CUDA uprobe
- [ ] Create `pkg/accelmon/nvidia/convert.go` for type conversion
- [ ] Verify all existing tests still pass

### Phase 3: AMD device management (new CGO)
- [ ] Create `pkg/accelmon/amd/rocm_smi.go` with CGO bridge
- [ ] Create `pkg/accelmon/amd/driver.go` with `AMDDriver`
- [ ] Create `pkg/accelmon/amd/convert.go` for ROCm → DeviceMetrics
- [ ] Unit tests with mock (build tag: `!amd`)
- [ ] Integration test on AMD hardware (build tag: `amd`)

### Phase 4: AMD HIP eBPF program
- [ ] Create `gpu-ebpf/headers/accel_trace_common.h`
- [ ] Create `gpu-ebpf/programs/hip_runtime_trace.bpf.c`
- [ ] Update `gpu-ebpf/Makefile` with `ENABLE_AMD` conditional
- [ ] Verify BPF compilation in CI

### Phase 5: HIP uprobe monitor
- [ ] Create `pkg/accelmon/amd/hip_uprobe.go` mirroring `cuda_uprobe.go`
- [ ] Ring buffer reader for `hip_trace_events`
- [ ] Per-process HIP stats aggregation

### Phase 6: GPUMonitor integration
- [ ] Update `pkg/gpumon/monitor.go` to use `AcceleratorRegistry`
- [ ] Update `options/options.go` with `AcceleratorConfig`
- [ ] Update `main.go` CLI flags

### Phase 7: Prometheus + Grafana
- [ ] Add `vendor` label to accelerator metrics
- [ ] Backward-compatible `loxilb_agent_cuda_*` aliases
- [ ] Update Grafana dashboards with vendor filter
- [ ] Update alert rules for multi-vendor

---

## 7. References

- [Unified Accelerator Design](UNIFIED_ACCELERATOR_DESIGN.md) — Architecture and interface definitions
- [CUDA Probe Implementation](CUDA_PROBE/README.md) — Reference implementation (NVIDIA)
- [AMD ROCm SMI API Reference](https://rocm.docs.amd.com/projects/rocm_smi_lib/en/latest/)
- [AMD HIP Programming Guide](https://rocm.docs.amd.com/projects/HIP/en/latest/)
- [ROCm Container Support](https://rocm.docs.amd.com/projects/install-on-linux/en/latest/how-to/docker.html)
- [AMD GPU Device Plugin for K8s](https://github.com/ROCm/k8s-device-plugin)
