# Driver Plugin Architecture for Multi-Vendor GPU Support

## Overview

The GPU Monitoring Agent uses a **plugin-based architecture** to support multiple GPU/accelerator vendors without code changes. This document details the driver abstraction layer, plugin loading mechanism, and vendor-specific implementations.

## Design Goals

1. **Hardware Agnostic**: Common interface works for NVIDIA, AMD, AWS, Intel, Google TPUs
2. **Runtime Detection**: Auto-detect available hardware at startup
3. **Extensible**: Add new vendors without modifying core code
4. **Zero-Copy**: Efficient CGO bindings to vendor libraries
5. **Testable**: Mock driver for CI/CD without hardware

---

## Driver Interface Definition

### Core Interface

```go
// pkg/gpumon/driver.go
package gpumon

import "time"

// GPUDriver is the hardware abstraction interface
// All vendor-specific drivers must implement this interface
type GPUDriver interface {
    // Lifecycle
    Init(config DriverConfig) error
    Close() error
    Name() string  // "nvidia", "amd", "aws-neuron", etc.
    
    // Device Discovery
    GetDeviceCount() (int, error)
    GetDeviceInfo(deviceID int) (*DeviceInfo, error)
    
    // Metrics Collection (called every polling interval)
    GetDeviceMemory(deviceID int) (*MemoryInfo, error)
    GetDeviceUtilization(deviceID int) (*UtilizationInfo, error)
    GetDeviceTemperature(deviceID int) (*TemperatureInfo, error)
    GetDevicePower(deviceID int) (*PowerInfo, error)
    GetRunningProcesses(deviceID int) ([]*ProcessInfo, error)
    
    // Health Monitoring
    GetDeviceHealth(deviceID int) (*HealthInfo, error)
    
    // Optional: eBPF Integration (vendor-specific)
    SupportseBPF() bool
    GeteBPFHookPoints() []eBPFHook  // nil if not supported
    LoadeBPFPrograms() error         // no-op if not supported
}

// DriverConfig - per-driver configuration
type DriverConfig struct {
    LibraryPath     string        // Path to vendor library
    PollingInterval time.Duration // Metrics collection frequency
    MaxDevices      int           // Max devices to monitor
    CustomConfig    map[string]interface{} // Vendor-specific options
}

// Common data structures (vendor-agnostic)
type DeviceInfo struct {
    DeviceID     int
    Name         string    // "NVIDIA A100", "AMD MI300X", "AWS Trainium"
    UUID         string    // Unique device identifier
    Vendor       string    // "NVIDIA", "AMD", "AWS", "Intel", "Google"
    Architecture string    // "Ampere", "RDNA3", "Trainium", etc.
    MemoryTotal  uint64    // Total memory in bytes
    ClockSpeed   uint32    // MHz
    BusID        string    // PCIe bus ID
}

type MemoryInfo struct {
    Total uint64  // Total GPU memory (bytes)
    Used  uint64  // Used GPU memory (bytes)
    Free  uint64  // Free GPU memory (bytes)
}

type UtilizationInfo struct {
    GPU    uint32  // GPU utilization % (0-100)
    Memory uint32  // Memory utilization % (0-100)
    Encoder uint32 // Video encoder utilization (if applicable)
    Decoder uint32 // Video decoder utilization (if applicable)
}

type TemperatureInfo struct {
    Current uint32  // Current temperature (Celsius)
    Max     uint32  // Max safe temperature
}

type PowerInfo struct {
    Current  uint32  // Current power draw (watts)
    Limit    uint32  // Power limit (watts)
    Default  uint32  // Default power limit
}

type ProcessInfo struct {
    PID             uint32  // Process ID
    UsedGPUMemory   uint64  // GPU memory used (bytes)
    ProcessName     string  // Process name (from /proc)
    UID             uint32  // User ID
    ComputeInstance uint32  // MIG instance (NVIDIA only)
}

type HealthInfo struct {
    Status        string  // "Healthy", "Degraded", "Failed"
    ErrorCount    uint64  // Number of errors since boot
    ECCErrors     uint64  // ECC errors (if supported)
    ThrottleCount uint64  // Times throttled
}

type eBPFHook struct {
    Type     string  // "kprobe", "uprobe", "tracepoint"
    Target   string  // Function/symbol name
    Library  string  // Library path (for uprobes)
    Callback string  // eBPF program section name
}
```

---

## Driver Registry & Auto-Detection

### Registry Implementation

```go
// pkg/gpumon/registry.go
package gpumon

import (
    "fmt"
    "os"
    "sync"
)

type DriverRegistry struct {
    drivers map[string]GPUDriver
    mu      sync.RWMutex
}

func NewDriverRegistry() *DriverRegistry {
    return &DriverRegistry{
        drivers: make(map[string]GPUDriver),
    }
}

// Register adds a driver to the registry
func (r *DriverRegistry) Register(name string, driver GPUDriver) {
    r.mu.Lock()
    defer r.mu.Unlock()
    r.drivers[name] = driver
}

// Get retrieves a driver by name
func (r *DriverRegistry) Get(name string) (GPUDriver, error) {
    r.mu.RLock()
    defer r.mu.RUnlock()
    
    driver, ok := r.drivers[name]
    if !ok {
        return nil, fmt.Errorf("driver %s not found", name)
    }
    return driver, nil
}

// AutoDetect tries to detect available GPU hardware
func (r *DriverRegistry) AutoDetect() (GPUDriver, error) {
    // Priority order: NVIDIA → AMD → AWS → Intel → Mock
    detectFuncs := []struct {
        name   string
        detect func() bool
    }{
        {"nvidia", detectNVIDIA},
        {"amd", detectAMD},
        {"aws-neuron", detectAWSNeuron},
        {"intel-gaudi", detectIntelGaudi},
    }
    
    for _, d := range detectFuncs {
        if d.detect() {
            driver, err := r.Get(d.name)
            if err != nil {
                continue
            }
            
            // Try to initialize
            if err := driver.Init(DriverConfig{}); err != nil {
                continue
            }
            
            return driver, nil
        }
    }
    
    // Fallback to mock driver for testing
    return r.Get("mock")
}

// Hardware detection functions
func detectNVIDIA() bool {
    // Check for nvidia-smi binary
    if _, err := os.Stat("/usr/bin/nvidia-smi"); err == nil {
        return true
    }
    
    // Check for NVML library
    if _, err := os.Stat("/usr/lib/x86_64-linux-gnu/libnvidia-ml.so"); err == nil {
        return true
    }
    
    return false
}

func detectAMD() bool {
    // Check for rocm-smi binary
    if _, err := os.Stat("/opt/rocm/bin/rocm-smi"); err == nil {
        return true
    }
    
    // Check for ROCm SMI library
    if _, err := os.Stat("/opt/rocm/lib/librocm_smi64.so"); err == nil {
        return true
    }
    
    return false
}

func detectAWSNeuron() bool {
    // Check for neuron-ls binary
    if _, err := os.Stat("/opt/aws/neuron/bin/neuron-ls"); err == nil {
        return true
    }
    
    // Check for Neuron runtime library
    if _, err := os.Stat("/opt/aws/neuron/lib/libnrt.so"); err == nil {
        return true
    }
    
    return false
}

func detectIntelGaudi() bool {
    // Check for Intel Gaudi accelerators in sysfs
    if _, err := os.Stat("/sys/class/accel"); err == nil {
        return true
    }
    
    // Check for Synapse AI library
    if _, err := os.Stat("/usr/lib/habanalabs/libsynapse.so"); err == nil {
        return true
    }
    
    return false
}
```

---

## Vendor Implementations

### 1. NVIDIA Driver (NVML)

**File**: `pkg/drivers/nvidia/nvml.go`

```go
package nvidia

/*
#cgo LDFLAGS: -lnvidia-ml
#include <nvml.h>
*/
import "C"
import (
    "fmt"
    "unsafe"
    
    "loxilb-gpu-mon/pkg/gpumon"
)

type NVMLDriver struct {
    initialized bool
    devices     []C.nvmlDevice_t
}

func NewNVMLDriver() gpumon.GPUDriver {
    return &NVMLDriver{}
}

func (d *NVMLDriver) Name() string {
    return "nvidia"
}

func (d *NVMLDriver) Init(config gpumon.DriverConfig) error {
    ret := C.nvmlInit()
    if ret != C.NVML_SUCCESS {
        return fmt.Errorf("NVML init failed: %d", ret)
    }
    
    var count C.uint
    C.nvmlDeviceGetCount(&count)
    
    d.devices = make([]C.nvmlDevice_t, count)
    for i := 0; i < int(count); i++ {
        C.nvmlDeviceGetHandleByIndex(C.uint(i), &d.devices[i])
    }
    
    d.initialized = true
    return nil
}

func (d *NVMLDriver) GetDeviceCount() (int, error) {
    return len(d.devices), nil
}

func (d *NVMLDriver) GetDeviceMemory(deviceID int) (*gpumon.MemoryInfo, error) {
    var memInfo C.nvmlMemory_t
    ret := C.nvmlDeviceGetMemoryInfo(d.devices[deviceID], &memInfo)
    if ret != C.NVML_SUCCESS {
        return nil, fmt.Errorf("nvmlDeviceGetMemoryInfo failed")
    }
    
    return &gpumon.MemoryInfo{
        Total: uint64(memInfo.total),
        Used:  uint64(memInfo.used),
        Free:  uint64(memInfo.free),
    }, nil
}

func (d *NVMLDriver) GetRunningProcesses(deviceID int) ([]*gpumon.ProcessInfo, error) {
    var count C.uint = 1024
    procs := make([]C.nvmlProcessInfo_t, count)
    
    ret := C.nvmlDeviceGetComputeRunningProcesses(d.devices[deviceID], &count, &procs[0])
    if ret != C.NVML_SUCCESS {
        return nil, fmt.Errorf("nvmlDeviceGetComputeRunningProcesses failed")
    }
    
    result := make([]*gpumon.ProcessInfo, 0, count)
    for i := 0; i < int(count); i++ {
        result = append(result, &gpumon.ProcessInfo{
            PID:           uint32(procs[i].pid),
            UsedGPUMemory: uint64(procs[i].usedGpuMemory),
        })
    }
    
    return result, nil
}

func (d *NVMLDriver) SupportseBPF() bool {
    return true  // NVIDIA supports uprobes on libcuda.so
}

func (d *NVMLDriver) GeteBPFHookPoints() []gpumon.eBPFHook {
    return []gpumon.eBPFHook{
        {
            Type:    "uprobe",
            Target:  "cuMemAlloc",
            Library: "/usr/lib/x86_64-linux-gnu/libcuda.so",
        },
        {
            Type:    "uprobe",
            Target:  "cuMemFree",
            Library: "/usr/lib/x86_64-linux-gnu/libcuda.so",
        },
        {
            Type:    "uprobe",
            Target:  "cuLaunchKernel",
            Library: "/usr/lib/x86_64-linux-gnu/libcuda.so",
        },
    }
}

func (d *NVMLDriver) Close() error {
    if d.initialized {
        C.nvmlShutdown()
    }
    return nil
}
```

### 2. AMD Driver (ROCm SMI)

**File**: `pkg/drivers/amd/rocm.go`

```go
package amd

/*
#cgo LDFLAGS: -lrocm_smi64
#include <rocm_smi/rocm_smi.h>
*/
import "C"
import (
    "fmt"
    "os"
    "path/filepath"
    "strconv"
    "strings"
    
    "loxilb-gpu-mon/pkg/gpumon"
)

type ROCmDriver struct {
    initialized bool
    deviceCount uint32
}

func NewROCmDriver() gpumon.GPUDriver {
    return &ROCmDriver{}
}

func (d *ROCmDriver) Name() string {
    return "amd"
}

func (d *ROCmDriver) Init(config gpumon.DriverConfig) error {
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

func (d *ROCmDriver) GetDeviceCount() (int, error) {
    return int(d.deviceCount), nil
}

func (d *ROCmDriver) GetDeviceMemory(deviceID int) (*gpumon.MemoryInfo, error) {
    var memUsed, memTotal C.uint64_t
    
    ret := C.rsmi_dev_memory_usage_get(C.uint32_t(deviceID), 
                                        C.RSMI_MEM_TYPE_VRAM, 
                                        &memUsed)
    if ret != C.RSMI_STATUS_SUCCESS {
        return nil, fmt.Errorf("rsmi_dev_memory_usage_get failed")
    }
    
    ret = C.rsmi_dev_memory_total_get(C.uint32_t(deviceID), 
                                       C.RSMI_MEM_TYPE_VRAM, 
                                       &memTotal)
    if ret != C.RSMI_STATUS_SUCCESS {
        return nil, fmt.Errorf("rsmi_dev_memory_total_get failed")
    }
    
    return &gpumon.MemoryInfo{
        Total: uint64(memTotal),
        Used:  uint64(memUsed),
        Free:  uint64(memTotal - memUsed),
    }, nil
}

func (d *ROCmDriver) GetRunningProcesses(deviceID int) ([]*gpumon.ProcessInfo, error) {
    // ROCm uses /sys/class/kfd/kfd/proc for process tracking
    procDir := "/sys/class/kfd/kfd/proc"
    entries, err := os.ReadDir(procDir)
    if err != nil {
        return nil, err
    }
    
    result := []*gpumon.ProcessInfo{}
    for _, entry := range entries {
        if !entry.IsDir() {
            continue
        }
        
        pid, err := strconv.Atoi(entry.Name())
        if err != nil {
            continue
        }
        
        // Check if process uses this GPU
        gpuFile := filepath.Join(procDir, entry.Name(), "gpu_id")
        data, _ := os.ReadFile(gpuFile)
        if strings.TrimSpace(string(data)) != fmt.Sprintf("%d", deviceID) {
            continue
        }
        
        // Get memory usage
        memFile := filepath.Join(procDir, entry.Name(), "vram")
        memData, _ := os.ReadFile(memFile)
        memUsed, _ := strconv.ParseUint(strings.TrimSpace(string(memData)), 10, 64)
        
        result = append(result, &gpumon.ProcessInfo{
            PID:           uint32(pid),
            UsedGPUMemory: memUsed,
        })
    }
    
    return result, nil
}

func (d *ROCmDriver) SupportseBPF() bool {
    return true  // AMD supports uprobes on libhip.so
}

func (d *ROCmDriver) GeteBPFHookPoints() []gpumon.eBPFHook {
    return []gpumon.eBPFHook{
        {
            Type:    "uprobe",
            Target:  "hipMalloc",
            Library: "/opt/rocm/lib/libamdhip64.so",
        },
        {
            Type:    "uprobe",
            Target:  "hipFree",
            Library: "/opt/rocm/lib/libamdhip64.so",
        },
    }
}

func (d *ROCmDriver) Close() error {
    if d.initialized {
        C.rsmi_shut_down()
    }
    return nil
}
```

### 3. Mock Driver (Testing)

**File**: `pkg/drivers/mock/mock.go`

```go
package mock

import (
    "math/rand"
    "time"
    
    "loxilb-gpu-mon/pkg/gpumon"
)

type MockDriver struct {
    devices []MockDevice
}

type MockDevice struct {
    id          int
    memoryTotal uint64
    memoryUsed  uint64
    processes   []*gpumon.ProcessInfo
}

func NewMockDriver() gpumon.GPUDriver {
    return &MockDriver{}
}

func (d *MockDriver) Name() string {
    return "mock"
}

func (d *MockDriver) Init(config gpumon.DriverConfig) error {
    // Create 2 mock GPUs
    d.devices = []MockDevice{
        {
            id:          0,
            memoryTotal: 80 * 1024 * 1024 * 1024,  // 80GB
            memoryUsed:  40 * 1024 * 1024 * 1024,  // 40GB used
        },
        {
            id:          1,
            memoryTotal: 80 * 1024 * 1024 * 1024,
            memoryUsed:  20 * 1024 * 1024 * 1024,  // 20GB used
        },
    }
    
    return nil
}

func (d *MockDriver) GetDeviceMemory(deviceID int) (*gpumon.MemoryInfo, error) {
    dev := d.devices[deviceID]
    
    // Simulate changing memory usage
    dev.memoryUsed += uint64(rand.Intn(1024 * 1024 * 1024))  // ±1GB
    if dev.memoryUsed > dev.memoryTotal {
        dev.memoryUsed = dev.memoryTotal
    }
    
    return &gpumon.MemoryInfo{
        Total: dev.memoryTotal,
        Used:  dev.memoryUsed,
        Free:  dev.memoryTotal - dev.memoryUsed,
    }, nil
}

func (d *MockDriver) GetRunningProcesses(deviceID int) ([]*gpumon.ProcessInfo, error) {
    // Return mock processes
    return []*gpumon.ProcessInfo{
        {PID: 1234, UsedGPUMemory: 10 * 1024 * 1024 * 1024, ProcessName: "vllm"},
        {PID: 5678, UsedGPUMemory: 5 * 1024 * 1024 * 1024, ProcessName: "python3"},
    }, nil
}

func (d *MockDriver) SupportseBPF() bool {
    return false  // Mock doesn't support eBPF
}

func (d *MockDriver) Close() error {
    return nil
}
```

---

## Usage in Main Application

```go
// main.go
package main

import (
    "log"
    
    "loxilb-gpu-mon/pkg/gpumon"
    "loxilb-gpu-mon/pkg/drivers/nvidia"
    "loxilb-gpu-mon/pkg/drivers/amd"
    "loxilb-gpu-mon/pkg/drivers/mock"
)

func main() {
    // Create driver registry
    registry := gpumon.NewDriverRegistry()
    
    // Register available drivers
    registry.Register("nvidia", nvidia.NewNVMLDriver())
    registry.Register("amd", amd.NewROCmDriver())
    registry.Register("mock", mock.NewMockDriver())
    
    // Auto-detect hardware
    driver, err := registry.AutoDetect()
    if err != nil {
        log.Fatalf("Failed to detect GPU hardware: %v", err)
    }
    
    log.Printf("Using GPU driver: %s", driver.Name())
    
    // Get device count
    count, _ := driver.GetDeviceCount()
    log.Printf("Found %d GPU device(s)", count)
    
    // Collect metrics for each device
    for i := 0; i < count; i++ {
        mem, _ := driver.GetDeviceMemory(i)
        log.Printf("Device %d: %.2f GB used / %.2f GB total", 
                   i,
                   float64(mem.Used)/1024/1024/1024,
                   float64(mem.Total)/1024/1024/1024)
        
        procs, _ := driver.GetRunningProcesses(i)
        log.Printf("Device %d: %d running processes", i, len(procs))
    }
    
    // Clean up
    driver.Close()
}
```

---

## Testing Strategy

### Unit Tests

```go
// pkg/gpumon/driver_test.go
func TestDriverInterface(t *testing.T) {
    drivers := []gpumon.GPUDriver{
        mock.NewMockDriver(),
        // Add real drivers if hardware available
    }
    
    for _, driver := range drivers {
        t.Run(driver.Name(), func(t *testing.T) {
            // Test lifecycle
            err := driver.Init(gpumon.DriverConfig{})
            assert.NoError(t, err)
            defer driver.Close()
            
            // Test device count
            count, err := driver.GetDeviceCount()
            assert.NoError(t, err)
            assert.Greater(t, count, 0)
            
            // Test metrics
            mem, err := driver.GetDeviceMemory(0)
            assert.NoError(t, err)
            assert.Greater(t, mem.Total, uint64(0))
        })
    }
}
```

---

## Summary

**Benefits of Plugin Architecture**:
- ✅ **Vendor-agnostic**: Single codebase supports all GPU vendors
- ✅ **Runtime detection**: No recompilation needed for different hardware
- ✅ **Extensible**: Add new vendors without touching core code
- ✅ **Testable**: Mock driver enables CI/CD without GPU hardware
- ✅ **Performance**: Direct CGO bindings to vendor libraries (zero-copy)

**Supported Vendors** (by Phase):
- **Phase 1**: NVIDIA (NVML), Mock
- **Phase 5**: AMD (ROCm SMI), AWS (Neuron)
- **Phase 6**: Intel (Gaudi), Google (TPU)
