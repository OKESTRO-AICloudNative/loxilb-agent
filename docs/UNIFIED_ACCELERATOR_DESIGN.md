# Unified GPU/NPU Accelerator Abstraction Layer Design

## Document Information

| Field | Value |
|-------|-------|
| Version | 1.0.0 |
| Status | Design Phase |
| Author | LoxiLB Team |
| Date | 2026-02-19 |
| Audience | Core Developers, Architecture Review |
| Scope | NVIDIA (existing) + AMD ROCm (new), extensible to Intel/Huawei |

---

## 1. Motivation

The loxilb-ebpf-agent currently has **deep NVIDIA coupling** at every layer:

| Layer | Current State | Problem |
|-------|---------------|---------|
| eBPF Programs | `cuda_runtime_trace.bpf.c` hardcodes `cudaMalloc`, `cudaFree`, etc. | Cannot trace AMD HIP or Intel L0 functions |
| Go Types | `CUDAProcessStats`, `CUDATraceEvent`, `CUDAMemcpyKind` | Type names and constants are CUDA-specific |
| Device Management | `nvml_linux.go` with `#cgo LDFLAGS: -lnvidia-ml` | Cannot query AMD ROCm SMI or Intel devices |
| Prometheus Metrics | `loxilb_agent_cuda_*` metric names | Labels and names assume CUDA |
| Options | `CUDALibPaths`, `EnableCUDAUprobe` | Config assumes single runtime vendor |
| Interfaces | `EBPFMonitor.GetCUDAUprobeStats()` | Method signatures leak CUDA abstraction |

**Goal**: Introduce an abstraction layer that:
1. Preserves 100% of existing NVIDIA functionality
2. Adds AMD ROCm/HIP support with minimal new code
3. Auto-detects hardware at startup via `/proc/<pid>/maps` and device enumeration
4. Selects optimal probe sets based on detected hardware + AI framework combination
5. Remains extensible for Intel Level Zero and Huawei Ascend without refactoring

---

## 2. Architecture Overview

```
┌──────────────────────────────────────────────────────────────────────────┐
│                        loxilb-ebpf-agent                                 │
│                                                                          │
│  ┌────────────────────────────────────────────────────────────────────┐  │
│  │                      GPUMonitor (orchestrator)                     │  │
│  │  Unchanged: Start/Stop lifecycle, collection loop, gRPC/Prometheus │  │
│  └─────────────────────────────┬──────────────────────────────────────┘  │
│                                │                                         │
│  ┌─────────────────────────────▼──────────────────────────────────────┐  │
│  │                   AcceleratorRegistry (NEW)                        │  │
│  │                                                                    │  │
│  │  • Auto-detects hardware at startup                                │  │
│  │  • Registers appropriate driver + probe combinations               │  │
│  │  • Routes metrics to unified Prometheus exporter                   │  │
│  └──────┬──────────────────┬──────────────────┬───────────────────────┘  │
│         │                  │                  │                          │
│  ┌──────▼──────┐  ┌───────▼───────┐  ┌───────▼───────┐                   │
│  │ NVIDIA      │  │  AMD          │  │  Intel        │ (future)          │
│  │ Accelerator │  │  Accelerator  │  │  Accelerator  │                   │
│  │             │  │               │  │               │                   │
│  │ DeviceMgr:  │  │ DeviceMgr:    │  │ DeviceMgr:    │                   │
│  │  NVML       │  │  ROCm SMI     │  │  Level Zero   │                   │
│  │             │  │               │  │               │                   │
│  │ RuntimeProbe│  │ RuntimeProbe: │  │ RuntimeProbe: │                   │
│  │  libcudart  │  │  libamdhip64  │  │  libze_loader │                   │
│  │             │  │               │  │               │                   │
│  │ eBPF Prog:  │  │ eBPF Prog:    │  │ eBPF Prog:    │                   │
│  │  cuda_*.bpf │  │  hip_*.bpf    │  │  l0_*.bpf     │                   │
│  └─────────────┘  └───────────────┘  └───────────────┘                   │
│                                                                          │
│  ┌────────────────────────────────────────────────────────────────────┐  │
│  │              AI Framework Layer (unchanged)                        │  │
│  │  FrameworkMonitor: vLLM | Triton | TorchServe | ...                │  │
│  │  Works with ANY accelerator — linked by PID correlation            │  │
│  └────────────────────────────────────────────────────────────────────┘  │
│                                                                          │
│  ┌────────────────────────────────────────────────────────────────────┐  │
│  │              Common Probe Layer (unchanged)                        │  │
│  │  Kprobes: network, scheduler, memory, thermal                      │  │
│  │  Hardware-agnostic — Linux kernel only                             │  │
│  └────────────────────────────────────────────────────────────────────┘  │
└──────────────────────────────────────────────────────────────────────────┘
```

### Key Design Principle: Three Independent Layers

The agent's monitoring architecture consists of three layers that are **independently hardware-aware**:

| Layer | Hardware Dependency | Abstraction Needed? |
|-------|--------------------|--------------------|
| **Common Probe** (kprobes) | None — pure Linux kernel | No |
| **AI Framework Probe** (uprobes on markers) | None — PID-correlated only | No |
| **Accelerator Probe** (uprobes on runtime + device mgmt) | **Yes — vendor-specific** | **Yes** |

Only the Accelerator layer needs the abstraction. The Common Probe and AI Framework layers are already hardware-agnostic.

---

## 3. Core Interfaces

### 3.1 AcceleratorDriver Interface

This is the primary abstraction. Each hardware vendor implements this interface.

```go
// pkg/accelmon/driver.go

package accelmon

import (
    "context"
    "github.com/prometheus/client_golang/prometheus"
)

// AcceleratorType identifies the hardware vendor
type AcceleratorType uint8

const (
    AccelUnknown AcceleratorType = 0
    AccelNVIDIA  AcceleratorType = 1
    AccelAMD     AcceleratorType = 2
    AccelIntel   AcceleratorType = 3
    AccelHuawei  AcceleratorType = 4
)

func (t AcceleratorType) String() string {
    switch t {
    case AccelNVIDIA:
        return "nvidia"
    case AccelAMD:
        return "amd"
    case AccelIntel:
        return "intel"
    case AccelHuawei:
        return "huawei"
    default:
        return "unknown"
    }
}

// AcceleratorDriver is the interface every hardware vendor must implement.
// It covers two responsibilities:
//   1. Device management (temperature, memory, power, ECC)
//   2. Runtime API probing (memory alloc/free, kernel launch, memcpy, sync)
type AcceleratorDriver interface {
    // Identity
    Type() AcceleratorType
    Name() string  // "nvidia-cuda", "amd-rocm", "intel-l0"

    // Lifecycle
    Initialize(ctx context.Context, config *DriverConfig) error
    Shutdown(ctx context.Context) error

    // Device Management (replaces NVMLMonitor)
    GetDeviceCount() (int, error)
    GetDeviceMetrics(deviceID int) (*DeviceMetrics, error)
    GetAllDeviceMetrics() (map[int]*DeviceMetrics, error)

    // Runtime Library Discovery
    RuntimeLibraryName() string            // "libcudart.so", "libamdhip64.so"
    MgmtLibraryName() string               // "libnvidia-ml.so", "librocm_smi64.so"
    DiscoverRuntimePaths() ([]string, error) // Scan /proc/*/maps

    // eBPF Uprobe Integration
    UprobeTargets() []UprobeTarget        // Functions to instrument
    LoadEBPFProgram(ctx context.Context) error
    AttachProbes(ctx context.Context, pid int, libraryPath string) error
    DetachProbes(ctx context.Context, pid int) error

    // Process-Level Metrics (replaces GetCUDAUprobeStats)
    GetProcessStats() map[uint32]*RuntimeProcessStats

    // Prometheus Metrics
    RegisterMetrics(registry *prometheus.Registry)
    GetCollectors() []prometheus.Collector
}
```

### 3.2 Vendor-Neutral Types

These types replace the current CUDA-specific types while remaining wire-compatible.

```go
// pkg/accelmon/types.go

// DeviceMetrics replaces GPUMetrics — vendor-neutral device-level metrics.
// Field semantics are identical across vendors.
type DeviceMetrics struct {
    DeviceID          int       `json:"device_id"`
    DeviceName        string    `json:"device_name"`
    Vendor            string    `json:"vendor"`             // "nvidia", "amd", "intel"
    Temperature       int32     `json:"temperature_c"`
    PowerUsage        uint32    `json:"power_usage_mw"`
    MemoryTotal       uint64    `json:"memory_total_bytes"`
    MemoryUsed        uint64    `json:"memory_used_bytes"`
    MemoryFree        uint64    `json:"memory_free_bytes"`
    ComputeUtilization uint32   `json:"compute_utilization_pct"` // renamed from GPUUtilization
    MemoryUtilization uint32    `json:"memory_utilization_pct"`
    IsThrottling      bool      `json:"is_throttling"`
    ECCErrors         uint64    `json:"ecc_errors"`
    ClockCompute      uint32    `json:"clock_compute_mhz"`      // renamed from ClockSM
    ClockMemory       uint32    `json:"clock_memory_mhz"`
    LastUpdate        time.Time `json:"last_update"`
}

// RuntimeProcessStats replaces CUDAProcessStats — vendor-neutral per-process stats.
// The operations (alloc, free, memcpy, kernel launch, sync) are common
// across CUDA, HIP, Level Zero, and AscendCL.
type RuntimeProcessStats struct {
    PID                 uint32 `json:"pid"`
    Vendor              string `json:"vendor"`
    TotalAllocBytes     uint64 `json:"total_alloc_bytes"`
    TotalFreeBytes      uint64 `json:"total_free_bytes"`
    ActiveAllocBytes    uint64 `json:"active_alloc_bytes"`
    AllocCount          uint64 `json:"alloc_count"`
    FreeCount           uint64 `json:"free_count"`
    MemcpyH2DBytes      uint64 `json:"memcpy_h2d_bytes"`
    MemcpyD2HBytes      uint64 `json:"memcpy_d2h_bytes"`
    MemcpyD2DBytes      uint64 `json:"memcpy_d2d_bytes"`
    KernelLaunchCount   uint64 `json:"kernel_launch_count"`
    SyncCount           uint64 `json:"sync_count"`
    TotalSyncDurationNs uint64 `json:"total_sync_duration_ns"`
    LastUpdateNs        uint64 `json:"last_update_ns"`
    DeviceID            uint32 `json:"device_id"`
}

// MemcpyDirection is vendor-neutral transfer direction
type MemcpyDirection uint32

const (
    MemcpyHostToHost     MemcpyDirection = 0
    MemcpyHostToDevice   MemcpyDirection = 1
    MemcpyDeviceToHost   MemcpyDirection = 2
    MemcpyDeviceToDevice MemcpyDirection = 3
)

// UprobeTarget defines a function to instrument in the runtime library
type UprobeTarget struct {
    Symbol       string           // "cudaMalloc", "hipMalloc", etc.
    Category     UprobeCategory   // MemoryAlloc, MemoryFree, KernelLaunch, etc.
    IsReturnProbe bool            // true for kretprobe/uretprobe
}

type UprobeCategory uint8

const (
    CategoryMemoryAlloc   UprobeCategory = 1
    CategoryMemoryFree    UprobeCategory = 2
    CategoryMemcpy        UprobeCategory = 3
    CategoryKernelLaunch  UprobeCategory = 4
    CategorySync          UprobeCategory = 5
    CategoryDeviceQuery   UprobeCategory = 6
    CategoryStreamOp      UprobeCategory = 7
)

// DriverConfig holds vendor-specific configuration
type DriverConfig struct {
    // Common fields
    RuntimeLibPaths []string      // Override paths for runtime library
    PollInterval    time.Duration
    SamplingRate    float64
    DebugLevel      int

    // eBPF configuration
    BPFObjectPath   string // Path to compiled .bpf.o
    ProbeStrategy   string // "auto", "uprobe-only", "kprobe-only"

    // Vendor-specific opaque config (cast by driver implementation)
    VendorConfig    interface{}
}
```

### 3.3 AcceleratorRegistry

The registry manages driver lifecycle and auto-detection.

```go
// pkg/accelmon/registry.go

// AcceleratorRegistry discovers hardware and manages driver instances
type AcceleratorRegistry struct {
    mu       sync.RWMutex
    drivers  map[AcceleratorType]AcceleratorDriver
    detected []AcceleratorType // Order of detection
}

func NewAcceleratorRegistry() *AcceleratorRegistry {
    return &AcceleratorRegistry{
        drivers: make(map[AcceleratorType]AcceleratorDriver),
    }
}

// DetectAndRegister scans the system for available accelerators
// and initializes the appropriate drivers
func (r *AcceleratorRegistry) DetectAndRegister(ctx context.Context, config *DriverConfig) error {
    // 1. Check for NVIDIA: try loading libnvidia-ml.so
    if nvidiaAvailable() {
        driver := nvidia.NewDriver()
        if err := driver.Initialize(ctx, config); err == nil {
            r.Register(AccelNVIDIA, driver)
        }
    }

    // 2. Check for AMD: try loading librocm_smi64.so
    if amdAvailable() {
        driver := amd.NewDriver()
        if err := driver.Initialize(ctx, config); err == nil {
            r.Register(AccelAMD, driver)
        }
    }

    // 3. Future: Intel, Huawei

    if len(r.drivers) == 0 {
        return fmt.Errorf("no accelerator hardware detected")
    }
    return nil
}

// GetAll returns all active drivers
func (r *AcceleratorRegistry) GetAll() map[AcceleratorType]AcceleratorDriver {
    r.mu.RLock()
    defer r.mu.RUnlock()
    return r.drivers
}

// GetAllDeviceMetrics aggregates device metrics across all vendors
func (r *AcceleratorRegistry) GetAllDeviceMetrics() map[int]*DeviceMetrics {
    result := make(map[int]*DeviceMetrics)
    offset := 0
    for _, driver := range r.drivers {
        metrics, _ := driver.GetAllDeviceMetrics()
        for id, m := range metrics {
            // Offset device IDs to avoid collision between vendors
            result[offset+id] = m
        }
        count, _ := driver.GetDeviceCount()
        offset += count
    }
    return result
}

// GetAllProcessStats aggregates runtime stats across all vendors
func (r *AcceleratorRegistry) GetAllProcessStats() map[uint32]*RuntimeProcessStats {
    result := make(map[uint32]*RuntimeProcessStats)
    for _, driver := range r.drivers {
        for pid, stats := range driver.GetProcessStats() {
            result[pid] = stats
        }
    }
    return result
}

// ShutdownAll gracefully shuts down all drivers
func (r *AcceleratorRegistry) ShutdownAll(ctx context.Context) {
    for _, driver := range r.drivers {
        driver.Shutdown(ctx)
    }
}
```

---

## 4. Vendor Implementations

### 4.1 NVIDIA Driver (Wrap Existing Code)

The NVIDIA driver wraps the existing `nvml_linux.go` and `cuda_uprobe.go` behind the new interface. **No functionality changes — only interface adaptation.**

```go
// pkg/accelmon/nvidia/driver.go

package nvidia

type NVIDIADriver struct {
    nvmlMon     *gpumon.NVMLMonitorImpl  // Existing NVML code
    cudaUprobe  *gpumon.CUDAUprobeMonitor // Existing uprobe code
    initialized bool
}

func NewDriver() *NVIDIADriver {
    return &NVIDIADriver{}
}

func (d *NVIDIADriver) Type() accelmon.AcceleratorType {
    return accelmon.AccelNVIDIA
}

func (d *NVIDIADriver) Name() string {
    return "nvidia-cuda"
}

func (d *NVIDIADriver) RuntimeLibraryName() string {
    return "libcudart.so"
}

func (d *NVIDIADriver) MgmtLibraryName() string {
    return "libnvidia-ml.so"
}

func (d *NVIDIADriver) UprobeTargets() []accelmon.UprobeTarget {
    return []accelmon.UprobeTarget{
        {Symbol: "cudaMalloc",             Category: accelmon.CategoryMemoryAlloc},
        {Symbol: "cudaFree",               Category: accelmon.CategoryMemoryFree},
        {Symbol: "cudaMallocAsync",        Category: accelmon.CategoryMemoryAlloc},
        {Symbol: "cudaFreeAsync",          Category: accelmon.CategoryMemoryFree},
        {Symbol: "cudaMemcpy",             Category: accelmon.CategoryMemcpy},
        {Symbol: "cudaMemcpyAsync",        Category: accelmon.CategoryMemcpy},
        {Symbol: "cudaLaunchKernel",       Category: accelmon.CategoryKernelLaunch},
        {Symbol: "cudaDeviceSynchronize",  Category: accelmon.CategorySync},
        {Symbol: "cudaStreamSynchronize",  Category: accelmon.CategorySync},
    }
}

// GetDeviceMetrics delegates to existing NVML implementation
func (d *NVIDIADriver) GetDeviceMetrics(deviceID int) (*accelmon.DeviceMetrics, error) {
    nvmlMetrics := d.nvmlMon.GetDeviceStats()[deviceID]
    if nvmlMetrics == nil {
        return nil, fmt.Errorf("device %d not found", deviceID)
    }
    // Convert GPUMetrics → DeviceMetrics (field rename only)
    return &accelmon.DeviceMetrics{
        DeviceID:           nvmlMetrics.DeviceID,
        DeviceName:         nvmlMetrics.DeviceName,
        Vendor:             "nvidia",
        Temperature:        nvmlMetrics.Temperature,
        PowerUsage:         nvmlMetrics.PowerUsage,
        MemoryTotal:        nvmlMetrics.MemoryTotal,
        MemoryUsed:         nvmlMetrics.MemoryUsed,
        MemoryFree:         nvmlMetrics.MemoryFree,
        ComputeUtilization: nvmlMetrics.GPUUtilization,
        MemoryUtilization:  nvmlMetrics.MemoryUtilization,
        IsThrottling:       nvmlMetrics.IsThrottling,
        ECCErrors:          nvmlMetrics.ECCErrors,
        ClockCompute:       nvmlMetrics.ClockSM,
        ClockMemory:        nvmlMetrics.ClockMemory,
        LastUpdate:         nvmlMetrics.LastUpdate,
    }, nil
}

// GetProcessStats delegates to existing CUDA uprobe implementation
func (d *NVIDIADriver) GetProcessStats() map[uint32]*accelmon.RuntimeProcessStats {
    cudaStats := d.cudaUprobe.GetCUDAUprobeStats()
    result := make(map[uint32]*accelmon.RuntimeProcessStats, len(cudaStats))
    for pid, cs := range cudaStats {
        result[pid] = &accelmon.RuntimeProcessStats{
            PID: cs.PID, Vendor: "nvidia",
            TotalAllocBytes: cs.TotalAllocBytes, TotalFreeBytes: cs.TotalFreeBytes,
            ActiveAllocBytes: cs.ActiveAllocBytes, AllocCount: cs.AllocCount,
            FreeCount: cs.FreeCount, MemcpyH2DBytes: cs.MemcpyH2DBytes,
            MemcpyD2HBytes: cs.MemcpyD2HBytes, MemcpyD2DBytes: cs.MemcpyD2DBytes,
            KernelLaunchCount: cs.KernelLaunchCount, SyncCount: cs.SyncCount,
            TotalSyncDurationNs: cs.TotalSyncDurationNs,
            LastUpdateNs: cs.LastUpdateNs, DeviceID: cs.DeviceID,
        }
    }
    return result
}
```

### 4.2 AMD ROCm Driver (New Implementation)

The AMD driver follows the same pattern but uses HIP runtime and ROCm SMI.

```go
// pkg/accelmon/amd/driver.go

package amd

type AMDDriver struct {
    rocmSMI     *ROCmSMIClient   // New: wraps librocm_smi64.so via CGO
    hipUprobe   *HIPUprobeMonitor // New: mirrors cuda_uprobe.go for HIP
    initialized bool
}

func (d *AMDDriver) Type() accelmon.AcceleratorType {
    return accelmon.AccelAMD
}

func (d *AMDDriver) Name() string {
    return "amd-rocm"
}

func (d *AMDDriver) RuntimeLibraryName() string {
    return "libamdhip64.so"
}

func (d *AMDDriver) MgmtLibraryName() string {
    return "librocm_smi64.so"
}

func (d *AMDDriver) UprobeTargets() []accelmon.UprobeTarget {
    // HIP API mirrors CUDA almost 1:1
    return []accelmon.UprobeTarget{
        {Symbol: "hipMalloc",             Category: accelmon.CategoryMemoryAlloc},
        {Symbol: "hipFree",               Category: accelmon.CategoryMemoryFree},
        {Symbol: "hipMallocAsync",        Category: accelmon.CategoryMemoryAlloc},
        {Symbol: "hipFreeAsync",          Category: accelmon.CategoryMemoryFree},
        {Symbol: "hipMemcpy",             Category: accelmon.CategoryMemcpy},
        {Symbol: "hipMemcpyAsync",        Category: accelmon.CategoryMemcpy},
        {Symbol: "hipLaunchKernel",       Category: accelmon.CategoryKernelLaunch},
        {Symbol: "hipDeviceSynchronize",  Category: accelmon.CategorySync},
        {Symbol: "hipStreamSynchronize",  Category: accelmon.CategorySync},
    }
}
```

**AMD Device Management via ROCm SMI:**

```go
// pkg/accelmon/amd/rocm_smi.go

/*
#cgo LDFLAGS: -lrocm_smi64
#include <rocm_smi/rocm_smi.h>
*/
import "C"

type ROCmSMIClient struct {
    deviceCount int
}

func (c *ROCmSMIClient) Initialize() error {
    ret := C.rsmi_init(0)
    if ret != C.RSMI_STATUS_SUCCESS {
        return fmt.Errorf("rsmi_init failed: %d", ret)
    }
    var count C.uint32_t
    C.rsmi_num_monitor_devices(&count)
    c.deviceCount = int(count)
    return nil
}

func (c *ROCmSMIClient) GetDeviceMetrics(deviceID int) (*accelmon.DeviceMetrics, error) {
    dev := C.uint32_t(deviceID)
    metrics := &accelmon.DeviceMetrics{
        DeviceID: deviceID,
        Vendor:   "amd",
    }

    // Temperature
    var temp C.int64_t
    C.rsmi_dev_temp_metric_get(dev, C.RSMI_TEMP_TYPE_EDGE, C.RSMI_TEMP_CURRENT, &temp)
    metrics.Temperature = int32(temp / 1000) // millidegrees → degrees

    // Power
    var power C.uint64_t
    C.rsmi_dev_power_ave_get(dev, 0, &power)
    metrics.PowerUsage = uint32(power / 1000) // microwatts → milliwatts

    // Memory
    var total, used C.uint64_t
    C.rsmi_dev_memory_total_get(dev, C.RSMI_MEM_TYPE_VRAM, &total)
    C.rsmi_dev_memory_usage_get(dev, C.RSMI_MEM_TYPE_VRAM, &used)
    metrics.MemoryTotal = uint64(total)
    metrics.MemoryUsed = uint64(used)
    metrics.MemoryFree = uint64(total - used)

    // GPU Utilization
    var busy C.uint32_t
    C.rsmi_dev_busy_percent_get(dev, &busy)
    metrics.ComputeUtilization = uint32(busy)

    return metrics, nil
}
```

---

## 5. eBPF Program Strategy

### 5.1 Shared vs Vendor-Specific eBPF Programs

Two approaches are possible for the eBPF uprobe programs:

| Approach | Pros | Cons |
|----------|------|------|
| **A: Shared program with parameterized symbols** | One .bpf.c file, less maintenance | Complex BPF code, harder to debug |
| **B: Vendor-specific programs** | Simple per-vendor BPF code, clear separation | More files, potential duplication |

**Decision: Approach B (vendor-specific)** — because:
- eBPF programs are small (~300 lines each)
- Function signatures differ slightly between vendors
- Easier to test and debug independently
- Event structures can share the common header via `gpu_trace_events.h`

### 5.2 File Layout

```
gpu-ebpf/
├── headers/
│   ├── ai_framework_common.bpf.h        # Existing: AI framework events
│   ├── gpu_trace_events.h                # Existing: CUDA event structures
│   └── accel_trace_common.h              # NEW: Shared accelerator event header
│
├── programs/
│   ├── cuda_runtime_trace.bpf.c          # Existing: NVIDIA CUDA uprobes
│   ├── hip_runtime_trace.bpf.c           # NEW: AMD HIP uprobes
│   ├── l0_runtime_trace.bpf.c            # FUTURE: Intel Level Zero uprobes
│   ├── vllm_marker_uprobe.bpf.c          # Existing: unchanged
│   ├── vllm_phase_detector.bpf.c         # Existing: unchanged
│   ├── network_kprobe.bpf.c              # Existing: unchanged
│   └── ...
```

### 5.3 Shared Event Header

All accelerator runtime probes emit events with a common header, enabling the Go correlator to process them uniformly:

```c
// gpu-ebpf/headers/accel_trace_common.h

#ifndef ACCEL_TRACE_COMMON_H
#define ACCEL_TRACE_COMMON_H

// Accelerator vendor types
#define ACCEL_VENDOR_NVIDIA  1
#define ACCEL_VENDOR_AMD     2
#define ACCEL_VENDOR_INTEL   3
#define ACCEL_VENDOR_HUAWEI  4

// Unified operation categories (same across all vendors)
#define ACCEL_OP_MEMORY_ALLOC     1
#define ACCEL_OP_MEMORY_FREE      2
#define ACCEL_OP_MEMORY_ALLOC_ASYNC 3
#define ACCEL_OP_MEMORY_FREE_ASYNC  4
#define ACCEL_OP_MEMCPY           10
#define ACCEL_OP_MEMCPY_ASYNC     11
#define ACCEL_OP_MEMSET           12
#define ACCEL_OP_KERNEL_LAUNCH    20
#define ACCEL_OP_DEVICE_SYNC      30
#define ACCEL_OP_STREAM_SYNC      31
#define ACCEL_OP_SET_DEVICE       40
#define ACCEL_OP_PROCESS_EXIT     50

// Transfer directions (universal)
#define ACCEL_MEMCPY_H2H  0
#define ACCEL_MEMCPY_H2D  1
#define ACCEL_MEMCPY_D2H  2
#define ACCEL_MEMCPY_D2D  3

// Unified accelerator trace event (matches across all vendors)
struct accel_trace_event {
    // Header (40 bytes) - same as existing CUDATraceEventHeader
    __u64 timestamp_ns;
    __u32 event_type;       // ACCEL_OP_*
    __u32 pid;
    __u32 tid;
    __u32 device_id;
    __s32 error_code;       // Vendor-specific error code
    __u32 flags;
    __u64 correlation_id;
    __u8  vendor;           // ACCEL_VENDOR_*  (NEW field)
    __u8  reserved[7];

    // Payload (same union as existing gpu_trace_events.h)
    union {
        struct { __u64 ptr; __u64 size; __u64 stream; __u64 duration_ns; } memory;
        struct { __u64 dst; __u64 src; __u64 count; __u32 direction; __u32 pad;
                 __u64 stream; __u64 duration_ns; } memcpy;
        struct { __u64 func_ptr; __u32 grid[3]; __u32 block[3];
                 __u32 shared_mem; __u32 pad; __u64 stream; } kernel;
        struct { __u64 stream; __u64 event; __u64 duration_ns; } sync;
        __u8 raw[64];
    };
} __attribute__((packed));

#endif
```

### 5.4 AMD HIP eBPF Program

Since HIP mirrors CUDA's API, the eBPF program is structurally identical:

```c
// gpu-ebpf/programs/hip_runtime_trace.bpf.c

#include "vmlinux.h"
#include <bpf/bpf_helpers.h>
#include <bpf/bpf_tracing.h>
#include "accel_trace_common.h"

// Ring buffer for events
struct {
    __uint(type, BPF_MAP_TYPE_RINGBUF);
    __uint(max_entries, 256 * 1024);
} hip_trace_events SEC(".maps");

// Active allocations for leak detection
struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, 1024);
    __type(key, __u64);    // pointer
    __type(value, struct accel_trace_event);
} hip_active_allocs SEC(".maps");

// Helper: emit event to ring buffer
static __always_inline void emit_event(struct accel_trace_event *evt) {
    evt->vendor = ACCEL_VENDOR_AMD;
    __u64 pid_tgid = bpf_get_current_pid_tgid();
    evt->pid = pid_tgid >> 32;
    evt->tid = (u32)pid_tgid;
    evt->timestamp_ns = bpf_ktime_get_ns();
    bpf_ringbuf_output(&hip_trace_events, evt, sizeof(*evt), 0);
}

// hipMalloc(void **devPtr, size_t size)
SEC("uprobe/hipMalloc")
int trace_hip_malloc(struct pt_regs *ctx) {
    struct accel_trace_event evt = {};
    evt.event_type = ACCEL_OP_MEMORY_ALLOC;
    evt.memory.size = PT_REGS_PARM2(ctx);
    emit_event(&evt);
    return 0;
}

// hipFree(void *devPtr)
SEC("uprobe/hipFree")
int trace_hip_free(struct pt_regs *ctx) {
    struct accel_trace_event evt = {};
    evt.event_type = ACCEL_OP_MEMORY_FREE;
    evt.memory.ptr = PT_REGS_PARM1(ctx);
    emit_event(&evt);
    return 0;
}

// hipMemcpy(void *dst, const void *src, size_t sizeBytes, hipMemcpyKind kind)
SEC("uprobe/hipMemcpy")
int trace_hip_memcpy(struct pt_regs *ctx) {
    struct accel_trace_event evt = {};
    evt.event_type = ACCEL_OP_MEMCPY;
    evt.memcpy.dst = PT_REGS_PARM1(ctx);
    evt.memcpy.src = PT_REGS_PARM2(ctx);
    evt.memcpy.count = PT_REGS_PARM3(ctx);
    evt.memcpy.direction = PT_REGS_PARM4(ctx); // hipMemcpyKind == cudaMemcpyKind
    emit_event(&evt);
    return 0;
}

// hipLaunchKernel(const void *func, dim3 gridDim, dim3 blockDim,
//                 void **args, size_t sharedMem, hipStream_t stream)
SEC("uprobe/hipLaunchKernel")
int trace_hip_kernel_launch(struct pt_regs *ctx) {
    struct accel_trace_event evt = {};
    evt.event_type = ACCEL_OP_KERNEL_LAUNCH;
    evt.kernel.func_ptr = PT_REGS_PARM1(ctx);
    // Note: dim3 is passed by value, register layout differs from CUDA
    // AMD HIP on x86_64: gridDim in RDX (packed), blockDim in RCX (packed)
    emit_event(&evt);
    return 0;
}

// hipDeviceSynchronize()
SEC("uprobe/hipDeviceSynchronize")
int trace_hip_device_sync(struct pt_regs *ctx) {
    struct accel_trace_event evt = {};
    evt.event_type = ACCEL_OP_DEVICE_SYNC;
    emit_event(&evt);
    return 0;
}

char LICENSE[] SEC("license") = "Dual BSD/GPL";
```

---

## 6. Optimal Probe Selection Matrix

The agent selects probe sets based on **hardware + AI framework** combination:

### 6.1 Hardware × Framework Probe Matrix

```
                   ┌─────────────┬──────────────┬──────────────┐
                   │   NVIDIA    │     AMD      │    Intel     │
┌──────────────────┼─────────────┼──────────────┼──────────────┤
│                  │ Common: ✅  │ Common: ✅   │ Common: ✅   │
│  vLLM            │ vLLM:   ✅  │ vLLM:   ✅   │ vLLM:   ✅   │
│  (Python)        │ CUDA:   ✅  │ HIP:    ✅   │ L0:     ✅   │
│                  │ Marker: LD  │ Marker: LD   │ Marker: LD   │
├──────────────────┼─────────────┼──────────────┼──────────────┤
│                  │ Common: ✅  │ Common: ✅   │ Common:  ✅  │
│  Triton          │ Triton: ✅  │ Triton: ✅   │ Triton:  ✅  │
│  (C++)           │ CUDA:   ✅  │ HIP:    ✅   │ L0:      ✅  │
│                  │ Marker: DL  │ Marker: DL   │ Marker:  DL  │
├──────────────────┼─────────────┼──────────────┼──────────────┤
│                  │ Common: ✅  │ Common: ✅   │ Common: ✅   │
│  TorchServe      │ FW:     ⚠️  │ FW:     ⚠️   │ FW:     ⚠️   │
│  (Java/Python)   │ CUDA:   ✅  │ HIP:    ✅   │ L0:     ✅   │
│                  │ Marker:  TBD│ Marker: TBD  │ Marker: TBD  │
└──────────────────┴─────────────┴──────────────┴──────────────┘

Legend:
  ✅  = Fully supported     ⚠️  = Planned/Partial
  LD = LD_PRELOAD injection (Python frameworks)
  DL = dlopen + weak symbols (C++ frameworks)
```

### 6.2 Auto-Detection Logic

```go
// pkg/accelmon/probe_selector.go

// ProbeSet describes the complete set of probes for a detected workload
type ProbeSet struct {
    Accelerator  AcceleratorType
    Framework    common.FrameworkType
    CommonProbes []string          // ["network", "scheduler"]
    RuntimeProbe string            // "cuda_runtime_trace.bpf.o" or "hip_runtime_trace.bpf.o"
    MarkerProbe  string            // "vllm_marker_uprobe.bpf.o" or "triton_marker_uprobe.bpf.o"
    MarkerLib    string            // Path to marker .so found in process
    RuntimeLib   string            // Path to runtime .so found in process
}

// SelectProbesForProcess determines the optimal probe set for a discovered process
func SelectProbesForProcess(pid int) (*ProbeSet, error) {
    maps := readProcMaps(pid)

    ps := &ProbeSet{
        CommonProbes: []string{"network", "scheduler"}, // Always enabled
    }

    // 1. Detect accelerator runtime
    switch {
    case containsLib(maps, "libcudart.so"):
        ps.Accelerator = AccelNVIDIA
        ps.RuntimeProbe = "cuda_runtime_trace.bpf.o"
        ps.RuntimeLib = extractPath(maps, "libcudart.so")
    case containsLib(maps, "libamdhip64.so"):
        ps.Accelerator = AccelAMD
        ps.RuntimeProbe = "hip_runtime_trace.bpf.o"
        ps.RuntimeLib = extractPath(maps, "libamdhip64.so")
    case containsLib(maps, "libze_loader.so"):
        ps.Accelerator = AccelIntel
        ps.RuntimeProbe = "l0_runtime_trace.bpf.o"
        ps.RuntimeLib = extractPath(maps, "libze_loader.so")
    }

    // 2. Detect AI framework marker library
    switch {
    case containsLib(maps, "libvllm_markers.so"):
        ps.Framework = common.FrameworkVLLM
        ps.MarkerProbe = "vllm_marker_uprobe.bpf.o"
        ps.MarkerLib = extractPath(maps, "libvllm_markers.so")
    case containsLib(maps, "libtriton_markers.so"):
        ps.Framework = common.FrameworkTriton
        ps.MarkerProbe = "triton_marker_uprobe.bpf.o"
        ps.MarkerLib = extractPath(maps, "libtriton_markers.so")
    }

    return ps, nil
}
```

---

## 7. Migration Strategy

### 7.1 Phase 1: Introduce Abstraction (Non-Breaking)

**Goal**: Add the `pkg/accelmon/` package alongside existing code. No changes to existing files.

```
New files:
  pkg/accelmon/driver.go          ← AcceleratorDriver interface
  pkg/accelmon/types.go           ← DeviceMetrics, RuntimeProcessStats
  pkg/accelmon/registry.go        ← AcceleratorRegistry
  pkg/accelmon/probe_selector.go  ← ProbeSet selection logic
  pkg/accelmon/nvidia/driver.go   ← NVIDIADriver (wraps existing code)
```

**Changes to existing files**: None. The NVIDIA driver wraps `gpumon.NVMLMonitorImpl` and `gpumon.CUDAUprobeMonitor` by importing them.

### 7.2 Phase 2: Add AMD ROCm Support

**Goal**: Implement the AMD driver and HIP eBPF program.

```
New files:
  pkg/accelmon/amd/driver.go       ← AMDDriver implementation
  pkg/accelmon/amd/rocm_smi.go     ← ROCm SMI CGO bridge
  pkg/accelmon/amd/hip_uprobe.go   ← HIP uprobe monitor (mirrors cuda_uprobe.go)
  gpu-ebpf/headers/accel_trace_common.h ← Shared event header
  gpu-ebpf/programs/hip_runtime_trace.bpf.c ← HIP eBPF program
```

**Changes to existing files**:
- `options/options.go`: Add `AcceleratorConfig` section
- `pkg/gpumon/monitor.go`: Replace direct NVML/CUDA calls with `AcceleratorRegistry`

### 7.3 Phase 3: Wire into GPUMonitor

**Goal**: `GPUMonitor` uses `AcceleratorRegistry` instead of direct NVML/CUDA references.

```go
// Updated GPUMonitor initialization
func NewGPUMonitor(opts *options.Options) (*GPUMonitor, error) {
    monitor := &GPUMonitor{opts: opts}

    // NEW: Auto-detect and register accelerators
    registry := accelmon.NewAcceleratorRegistry()
    if err := registry.DetectAndRegister(ctx, driverConfigFromOpts(opts)); err != nil {
        logrus.Warnf("No accelerators detected: %v", err)
    }
    monitor.accelRegistry = registry

    // Existing: AI framework monitors (unchanged)
    if opts.EnableVLLMMonitoring {
        monitor.vllmMarkerMon = ...
    }

    // Existing: Common probe (unchanged)
    if opts.EnableCommonProbe {
        monitor.commonProbeMon = ...
    }

    return monitor, nil
}

// Updated collection loop
func (m *GPUMonitor) collectAndProcess() {
    // Unified device metrics (NVIDIA + AMD + ...)
    deviceMetrics := m.accelRegistry.GetAllDeviceMetrics()

    // Unified process stats (CUDA + HIP + ...)
    processStats := m.accelRegistry.GetAllProcessStats()

    // Export to Prometheus with vendor label
    m.exporter.UpdateMetrics(deviceMetrics, processStats, ...)
}
```

### 7.4 Phase 4: Unified Prometheus Metrics

```
# Current (NVIDIA-only):
loxilb_agent_cuda_memory_allocated_bytes{pid="123",device="0"}

# New (vendor-neutral with backward compatibility):
loxilb_agent_accel_memory_allocated_bytes{pid="123",device="0",vendor="nvidia"}
loxilb_agent_accel_memory_allocated_bytes{pid="456",device="0",vendor="amd"}

# Backward compat aliases (deprecated, will be removed in v3.0):
loxilb_agent_cuda_memory_allocated_bytes → alias of vendor="nvidia"
```

---

## 8. Configuration Changes

### 8.1 Updated Options

```yaml
# /etc/loxilb-agent/config.yaml

# NEW: Accelerator configuration (replaces cuda_lib_paths)
accelerator:
  auto_detect: true            # Scan for available hardware at startup
  vendors:
    nvidia:
      enabled: true
      runtime_lib_paths: []    # Override: paths to libcudart.so
      mgmt_lib_paths: []       # Override: paths to libnvidia-ml.so
    amd:
      enabled: true
      runtime_lib_paths: []    # Override: paths to libamdhip64.so
      mgmt_lib_paths: []       # Override: paths to librocm_smi64.so

# DEPRECATED (still works, mapped to accelerator.vendors.nvidia.runtime_lib_paths)
cuda_lib_paths: []
```

### 8.2 Updated CLI Flags

```bash
# Existing (still works):
--cuda-lib-paths=/usr/local/cuda/lib64/libcudart.so

# New:
--accel-vendor=nvidia,amd           # Restrict to specific vendors
--accel-runtime-paths=libamdhip64.so:/opt/rocm/lib/libamdhip64.so
--accel-auto-detect=true            # Default: true
```

---

## 9. Package Layout

```
pkg/
├── accelmon/                           # NEW: Unified accelerator abstraction
│   ├── driver.go                       # AcceleratorDriver interface
│   ├── types.go                        # DeviceMetrics, RuntimeProcessStats
│   ├── registry.go                     # AcceleratorRegistry
│   ├── probe_selector.go              # Optimal probe selection
│   ├── detect.go                       # Hardware auto-detection
│   │
│   ├── nvidia/                         # NVIDIA implementation
│   │   ├── driver.go                   # NVIDIADriver (wraps existing)
│   │   ├── nvml.go                     # NVML CGO bridge (moved from gpumon/)
│   │   └── cuda_uprobe.go             # CUDA uprobe (moved from gpumon/)
│   │
│   └── amd/                            # AMD implementation
│       ├── driver.go                   # AMDDriver
│       ├── rocm_smi.go                # ROCm SMI CGO bridge
│       └── hip_uprobe.go             # HIP uprobe monitor
│
├── gpumon/                             # EXISTING: Orchestrator (uses accelmon)
│   ├── monitor.go                      # GPUMonitor (updated to use registry)
│   ├── prometheus.go                   # Prometheus exporter (updated labels)
│   ├── types.go                        # Existing types (kept for backward compat)
│   └── ...
│
├── aimon/                              # EXISTING: Unchanged
│   ├── common/                         # Framework-agnostic interfaces
│   ├── vllm/                           # vLLM marker monitor
│   └── triton/                         # Triton marker monitor (future)
│
└── commonmon/                          # EXISTING: Unchanged (kprobes)
```

---

## 10. API Function Mapping Reference

Complete mapping of equivalent API functions for uprobe instrumentation:

| Category | Operation | NVIDIA CUDA | AMD HIP | Intel Level Zero | Huawei AscendCL |
|----------|-----------|-------------|---------|-----------------|-----------------|
| **Memory** | Allocate | `cudaMalloc` | `hipMalloc` | `zeMemAllocDevice` | `aclrtMalloc` |
| | Free | `cudaFree` | `hipFree` | `zeMemFree` | `aclrtFree` |
| | Alloc Async | `cudaMallocAsync` | `hipMallocAsync` | `zeMemAllocDevice`+cmd | `aclrtMallocAsync` |
| | Free Async | `cudaFreeAsync` | `hipFreeAsync` | `zeMemFree`+cmd | `aclrtFreeAsync` |
| | Host Alloc | `cudaMallocHost` | `hipHostMalloc` | `zeMemAllocHost` | `aclrtMallocHost` |
| | Host Free | `cudaFreeHost` | `hipHostFree` | `zeMemFree` | `aclrtFreeHost` |
| **Transfer** | Memcpy | `cudaMemcpy` | `hipMemcpy` | `zeCommandListAppendMemoryCopy` | `aclrtMemcpy` |
| | Memcpy Async | `cudaMemcpyAsync` | `hipMemcpyAsync` | `zeCommandListAppendMemoryCopy` | `aclrtMemcpyAsync` |
| | Memset | `cudaMemset` | `hipMemset` | `zeCommandListAppendMemoryFill` | `aclrtMemset` |
| **Compute** | Kernel Launch | `cudaLaunchKernel` | `hipLaunchKernel` | `zeCommandListAppendLaunchKernel` | `aclrtLaunchKernel` |
| | Set Device | `cudaSetDevice` | `hipSetDevice` | `zeContextCreate` | `aclrtSetDevice` |
| **Sync** | Device Sync | `cudaDeviceSynchronize` | `hipDeviceSynchronize` | `zeEventHostSynchronize` | `aclrtSynchronizeDevice` |
| | Stream Sync | `cudaStreamSynchronize` | `hipStreamSynchronize` | `zeCommandQueueSynchronize` | `aclrtSynchronizeStream` |
| **Stream** | Create | `cudaStreamCreate` | `hipStreamCreate` | `zeCommandQueueCreate` | `aclrtCreateStream` |
| | Destroy | `cudaStreamDestroy` | `hipStreamDestroy` | `zeCommandQueueDestroy` | `aclrtDestroyStream` |
| **Device** | Get Count | `cudaGetDeviceCount` | `hipGetDeviceCount` | `zeDeviceGet` | `aclrtGetDeviceCount` |
| | Mem Info | `cudaMemGetInfo` | `hipMemGetInfo` | `zeDeviceGetMemoryProperties` | `aclrtGetMemInfo` |
| **Runtime** | Library | `libcudart.so.12` | `libamdhip64.so.6` | `libze_loader.so.1` | `libascendcl.so` |
| **Mgmt** | Library | `libnvidia-ml.so` | `librocm_smi64.so` | `libze_loader.so` | `libdcmi.so` |
| **K8s Plugin** | Device Plugin | `nvidia.com/gpu` | `amd.com/gpu` | `gpu.intel.com/i915` | `huawei.com/Ascend310` |
| **Container** | Runtime | nvidia-container-runtime | ROCm docker runtime | Intel GPU plugin | Ascend docker runtime |
| **Marker Inject** | Method | `LD_PRELOAD` | `LD_PRELOAD` | `LD_PRELOAD` | `LD_PRELOAD` |

---

## 11. Build System Changes

### 11.1 Conditional Compilation

The agent binary should build on systems without all vendor SDKs installed:

```makefile
# gpu-ebpf/Makefile

# Always build
BPF_PROGS += cuda_runtime_trace.bpf.o
BPF_PROGS += network_kprobe.bpf.o
BPF_PROGS += vllm_marker_uprobe.bpf.o

# Conditionally build AMD HIP program
ifdef ENABLE_AMD
BPF_PROGS += hip_runtime_trace.bpf.o
endif
```

```go
// pkg/accelmon/nvidia/driver.go
//go:build linux && cgo
// +build linux,cgo

// Build tag: requires -lnvidia-ml at link time
// Skip on systems without NVIDIA SDK

// pkg/accelmon/amd/driver.go
//go:build linux && cgo && amd
// +build linux,cgo,amd

// Build tag: requires -lrocm_smi64 at link time
// Only included when building with: go build -tags amd
```

### 11.2 Docker Multi-Stage Build

```dockerfile
# Stage: AMD ROCm support (optional)
FROM rocm/dev-ubuntu-22.04:6.0 AS rocm-builder
RUN apt-get update && apt-get install -y rocm-smi-lib
COPY . /build
WORKDIR /build
RUN make ebpf-amd  # Builds hip_runtime_trace.bpf.o

# Stage: Final image
FROM ubuntu:22.04 AS final
# NVIDIA libraries (injected by nvidia-container-runtime)
# AMD libraries (injected by ROCm container runtime, if present)
COPY --from=nvidia-builder /build/gpu-ebpf/programs/.output/*.bpf.o /opt/loxilb/bpf/
COPY --from=rocm-builder /build/gpu-ebpf/programs/.output/hip_*.bpf.o /opt/loxilb/bpf/
```

---

## 12. Testing Strategy

| Test Type | Coverage | Details |
|-----------|----------|---------|
| **Unit: Interface compliance** | All drivers | Verify each driver implements `AcceleratorDriver` correctly |
| **Unit: Probe selection** | `probe_selector.go` | Feed mock `/proc/PID/maps` content, verify correct ProbeSet |
| **Unit: Type conversion** | nvidia/driver.go | `GPUMetrics` → `DeviceMetrics` round-trip accuracy |
| **Integration: NVIDIA** | Existing tests | All existing CUDA tests must pass unchanged |
| **Integration: AMD** | New tests | HIP uprobe with mock `libamdhip64.so` |
| **E2E: Multi-vendor** | Mixed node | Node with both NVIDIA and AMD GPUs detected correctly |
| **E2E: Prometheus** | Metrics | Verify `vendor` label on all accelerator metrics |

---

## 13. References

- [Current CUDA Uprobe Implementation](../pkg/gpumon/cuda_uprobe.go) — Reference for uprobe pattern
- [Current NVML Implementation](../pkg/gpumon/nvml_linux.go) — Reference for CGO device management
- [Current Types](../pkg/gpumon/types.go) — Types to be abstracted
- [Framework Monitor Interface](../pkg/aimon/common/monitor_interface.go) — Existing framework abstraction (unchanged)
- [eBPF Event Header](../gpu-ebpf/headers/ai_framework_common.bpf.h) — Shared event structures
- [AMD ROCm SMI API](https://rocm.docs.amd.com/projects/rocm_smi_lib/en/latest/) — AMD device management API
- [AMD HIP API](https://rocm.docs.amd.com/projects/HIP/en/latest/) — AMD runtime API reference
- [Intel Level Zero Spec](https://github.com/oneapi-src/level-zero) — Intel low-level API
- [Huawei AscendCL API](https://support.huawei.com/enterprise/en/doc/EDOC1100192462) — Huawei NPU runtime
