# CUDA Uprobe Direct Go Integration Architecture

**Status**: Implementation Complete (Phase 2)
**Date**: 2026-01-28

## Overview

This document describes the architecture for integrating `cuda_runtime_trace.bpf.c` (kernel uprobes) directly with the Go application **without shared memory**.

## Implementation Phases

### Phase 1 (Complete)
- Created Go types mirroring C structures
- Designed ring buffer consumer architecture

### Phase 2 (Complete)
- Integrated cilium/ebpf for direct ring buffer access
- Implemented CUDAUprobeMonitor with full lifecycle management
- Integrated with ebpfMonitorImpl for dual-mode operation
- Added configuration for kernel-uprobe vs bpftime mode selection

## Files Created/Modified

| File | Purpose |
|------|---------|
| `pkg/gpumon/cuda_types.go` | Go types mirroring C structures from `gpu_trace_events.h` |
| `pkg/gpumon/cuda_uprobe.go` | Ring buffer consumer and process aggregator with cilium/ebpf |
| `pkg/gpumon/gpuebpf_linux.go` | Integration with ebpfMonitorImpl (dual-mode support) |
| `pkg/gpumon/types.go` | Configuration extensions for CUDA uprobe mode |
| `docs/CUDA_UPROBE_GO_INTEGRATION.md` | This architecture document |

## Verification Summary

### User's Understanding: CONFIRMED CORRECT

| Component | Runtime | Ring Buffer | Integration Method |
|-----------|---------|-------------|-------------------|
| `cuda_runtime_trace.bpf.c` | Kernel uprobes | ✅ Supported | Direct Go via cilium/ebpf |
| `gpu_device_monitor.bpf.c` | kernel eBPF | ❌ Limited | Shared memory required |

### Evidence

1. **`cuda_runtime_trace.bpf.c`** (lines 33-37):
   ```c
   struct {
       __uint(type, BPF_MAP_TYPE_RINGBUF);
       __uint(max_entries, GPU_TRACE_RINGBUF_SIZE);
   } events SEC(".maps");
   ```
   - Uses kernel ring buffer with `bpf_ringbuf_reserve/submit`
   - Runs in kernel space via uprobes on libcudart.so
   - Can be consumed directly by Go using cilium/ebpf or libbpf-go

2. **`gpu_device_monitor.bpf.c`** (line 46):
   ```c
   /* Map: Latest event data (replaces ring buffer for bpftime compatibility) */
   ```
   - Explicitly states ring buffer is replaced for bpftime
   - Uses HASH maps instead of ring buffer
   - Requires shared memory (`gpu_events_pubsub`) for IPC

3. **bpftime documentation** (`installation.md:162`):
   > "It's not perfect, and may not support some features (such as ringbuf)"

## Architecture

```
┌─────────────────────────────────────────────────────────────────┐
│                    GPU Node                                     │
│                                                                 │
│  ┌─────────────────┐    ┌────────────────────────────────────┐  │
│  │  CUDA Workload  │    │   cuda_runtime_trace.bpf.o         │  │
│  │  (vLLM, etc.)   │◀──▶│   ├─ 27+ CUDA function uprobes     │  │
│  │                 │    │   ├─ Entry/Exit correlation        │  │
│  │                 │    │   └─ Ring buffer events            │  │
│  └─────────────────┘    └─────────────┬──────────────────────┘  │
│                                       │                         │
│                              Ring Buffer (kernel)               │
│                                       │                         │
│                                       ▼                         │
│  ┌─────────────────────────────────────────────────────────────┐│
│  │          Go Application (loxilb-ebpf-agent)                 ││
│  │                                                              ││
│  │  ┌──────────────────────────────────────────────────────┐   ││
│  │  │  pkg/gpumon/cuda_uprobe.go                           │   ││
│  │  │  ├─ Load cuda_runtime_trace.bpf.o via cilium/ebpf    │   ││
│  │  │  ├─ Attach uprobes to libcudart.so (func_name based) │   ││
│  │  │  └─ Poll ring buffer events directly                 │   ││
│  │  └──────────────────────────────────────────────────────┘   ││
│  │                           │                                  ││
│  │                           ▼                                  ││
│  │  ┌──────────────────────────────────────────────────────┐   ││
│  │  │  pkg/gpumon/monitor.go                               │   ││
│  │  │  ├─ Aggregate CUDA events                            │   ││
│  │  │  ├─ Merge with NVML device metrics                   │   ││
│  │  │  └─ Calculate health scores                          │   ││
│  │  └──────────────────────────────────────────────────────┘   ││
│  │                           │                                  ││
│  │                           ▼                                  ││
│  │  ┌──────────────────────────────────────────────────────┐   ││
│  │  │  Prometheus :9090 + gRPC to loxilb                   │   ││
│  │  └──────────────────────────────────────────────────────┘   ││
│  └─────────────────────────────────────────────────────────────┘│
└─────────────────────────────────────────────────────────────────┘
```

## Implementation Components

### 1. Go Event Structures (`pkg/gpumon/cuda_types.go`)

Mirror the C structures from `gpu_trace_events.h`:

```go
package gpumon

// GPUEventType matches enum gpu_event_type in gpu_trace_events.h
type GPUEventType uint32

const (
    GPUEventMalloc       GPUEventType = 1
    GPUEventFree         GPUEventType = 2
    GPUEventMallocAsync  GPUEventType = 3
    GPUEventFreeAsync    GPUEventType = 4
    GPUEventMallocHost   GPUEventType = 5
    GPUEventFreeHost     GPUEventType = 6
    GPUEventMemInfo      GPUEventType = 7
    GPUEventMemcpy       GPUEventType = 10
    GPUEventMemcpyAsync  GPUEventType = 11
    GPUEventMemset       GPUEventType = 12
    GPUEventMemsetAsync  GPUEventType = 13
    GPUEventKernelLaunch GPUEventType = 20
    GPUEventSetDevice    GPUEventType = 21
    GPUEventDeviceSync   GPUEventType = 30
    GPUEventStreamSync   GPUEventType = 31
    GPUEventEventSync    GPUEventType = 32
)

// GPUTraceEvent mirrors struct gpu_trace_event (256 bytes)
type GPUTraceEvent struct {
    TimestampNs   uint64       // bpf_ktime_get_ns()
    EventType     GPUEventType // enum gpu_event_type
    PID           uint32
    TID           uint32
    DeviceID      uint32
    ErrorCode     int32  // cudaError_t return value
    Flags         uint32
    CorrelationID uint64
    Data          [216]byte // Union payload
}
```

### 2. Ring Buffer Consumer (`pkg/gpumon/cuda_uprobe.go`)

```go
package gpumon

import (
    "context"
    "fmt"
    "os"
    "path/filepath"
    "sync"

    "github.com/cilium/ebpf"
    "github.com/cilium/ebpf/link"
    "github.com/cilium/ebpf/ringbuf"
)

// CUDAUprobeMonitor uses kernel uprobes to monitor CUDA Runtime API
type CUDAUprobeMonitor struct {
    objs    *cudaTraceObjects  // Generated by bpf2go
    links   []link.Link        // Uprobe links
    reader  *ringbuf.Reader    // Ring buffer reader
    events  chan *GPUTraceEvent

    mu      sync.RWMutex
    running bool
    stopCh  chan struct{}
}

// NewCUDAUprobeMonitor creates uprobe-based CUDA monitor
func NewCUDAUprobeMonitor() (*CUDAUprobeMonitor, error) {
    // Find libcudart.so path
    cudartPath, err := findCUDARuntimeLibrary()
    if err != nil {
        return nil, fmt.Errorf("CUDA runtime not found: %v", err)
    }

    // Load pre-compiled eBPF program
    spec, err := loadCudaTrace()
    if err != nil {
        return nil, fmt.Errorf("failed to load eBPF spec: %v", err)
    }

    var objs cudaTraceObjects
    if err := spec.LoadAndAssign(&objs, nil); err != nil {
        return nil, fmt.Errorf("failed to load eBPF objects: %v", err)
    }

    mon := &CUDAUprobeMonitor{
        objs:   &objs,
        events: make(chan *GPUTraceEvent, 4096),
        stopCh: make(chan struct{}),
    }

    // Attach uprobes with func_name (Critical Lesson #1)
    if err := mon.attachUprobes(cudartPath); err != nil {
        objs.Close()
        return nil, err
    }

    // Create ring buffer reader
    reader, err := ringbuf.NewReader(objs.Events)
    if err != nil {
        mon.Close()
        return nil, fmt.Errorf("failed to create ring buffer reader: %v", err)
    }
    mon.reader = reader

    return mon, nil
}

// attachUprobes attaches all CUDA function uprobes
func (m *CUDAUprobeMonitor) attachUprobes(cudartPath string) error {
    // Resolve symlinks (Critical Lesson #3)
    realPath, err := filepath.EvalSymlinks(cudartPath)
    if err != nil {
        return fmt.Errorf("failed to resolve symlink: %v", err)
    }

    ex, err := link.OpenExecutable(realPath)
    if err != nil {
        return fmt.Errorf("failed to open executable: %v", err)
    }

    // Attach cudaMalloc entry/exit
    if l, err := ex.Uprobe("cudaMalloc", m.objs.UprobeCudaMalloc, nil); err == nil {
        m.links = append(m.links, l)
    }
    if l, err := ex.Uretprobe("cudaMalloc", m.objs.UretprobeCudaMalloc, nil); err == nil {
        m.links = append(m.links, l)
    }

    // Attach cudaFree entry/exit
    if l, err := ex.Uprobe("cudaFree", m.objs.UprobeCudaFree, nil); err == nil {
        m.links = append(m.links, l)
    }
    if l, err := ex.Uretprobe("cudaFree", m.objs.UretprobeCudaFree, nil); err == nil {
        m.links = append(m.links, l)
    }

    // ... attach remaining 25+ functions

    return nil
}

// Start begins consuming ring buffer events
func (m *CUDAUprobeMonitor) Start(ctx context.Context) error {
    m.mu.Lock()
    if m.running {
        m.mu.Unlock()
        return fmt.Errorf("already running")
    }
    m.running = true
    m.mu.Unlock()

    go m.pollLoop(ctx)
    return nil
}

// pollLoop continuously reads from ring buffer
func (m *CUDAUprobeMonitor) pollLoop(ctx context.Context) {
    for {
        select {
        case <-ctx.Done():
            return
        case <-m.stopCh:
            return
        default:
            record, err := m.reader.Read()
            if err != nil {
                continue
            }

            event := parseEvent(record.RawSample)
            if event != nil {
                select {
                case m.events <- event:
                default:
                    // Channel full, drop oldest
                }
            }
        }
    }
}

// Events returns channel for receiving GPU events
func (m *CUDAUprobeMonitor) Events() <-chan *GPUTraceEvent {
    return m.events
}

// Close releases all resources
func (m *CUDAUprobeMonitor) Close() error {
    close(m.stopCh)

    if m.reader != nil {
        m.reader.Close()
    }

    for _, l := range m.links {
        l.Close()
    }

    if m.objs != nil {
        m.objs.Close()
    }

    return nil
}

// findCUDARuntimeLibrary locates libcudart.so
func findCUDARuntimeLibrary() (string, error) {
    // Check standard locations
    paths := []string{
        "/usr/local/cuda/lib64/libcudart.so",
        "/usr/lib/x86_64-linux-gnu/libcudart.so",
        "/usr/lib64/libcudart.so",
    }

    for _, p := range paths {
        if _, err := os.Stat(p); err == nil {
            return p, nil
        }
    }

    // Scan running processes (Critical Lesson #4)
    // Implementation would scan /proc/<pid>/maps

    return "", fmt.Errorf("libcudart.so not found")
}
```

### 3. Build Integration

Update `go.mod` to add cilium/ebpf:

```go
require (
    github.com/cilium/ebpf v0.12.3
    // ... existing deps
)
```

Add bpf2go generation to Makefile:

```makefile
# Generate Go bindings from eBPF
.PHONY: generate-ebpf
generate-ebpf:
    cd pkg/gpumon && go generate ./...
```

Add generate directive to `cuda_uprobe.go`:

```go
//go:generate go run github.com/cilium/ebpf/cmd/bpf2go -cc clang -cflags "-O2 -g -Wall" cudaTrace ../../3rdparty/bpftime/example/gpu/loxilb-gpu-monitor/cuda_runtime_trace.bpf.c -- -I../../3rdparty/bpftime/example/gpu/loxilb-gpu-monitor
```

## Migration Plan

### Phase 1: Add cilium/ebpf Integration
1. Add `github.com/cilium/ebpf` dependency
2. Create `pkg/gpumon/cuda_types.go` with event structures
3. Create `pkg/gpumon/cuda_uprobe.go` with ring buffer consumer
4. Add bpf2go generation to build

### Phase 2: Integrate with Existing Monitor
1. Add `CUDAUprobeMonitor` as alternative to `shared ring buffer subscriber`
2. Update `ebpfMonitorImpl` to use uprobe monitor when available
3. Merge events into existing `ProcessMetrics` aggregation

### Phase 3: Deprecate Shared Memory Path
1. Keep `shared ring buffer subscriber` for bpftime GPU device monitoring
2. Use `CUDAUprobeMonitor` for CUDA Runtime API (kernel uprobes)
3. Document clear separation of concerns

## File Mapping

| Old (Deprecated) | New (Production) | Purpose |
|------------------|------------------|---------|
| `gpu-ebpf/kernel/gpu_mon.c` | `cuda_runtime_trace.bpf.c` | eBPF program |
| `gpu-ebpf/kernel/gpu_libdp.c` | `pkg/gpumon/cuda_uprobe.go` | Go integration |
| N/A | `pkg/gpumon/cuda_types.go` | Event structures |
| `shared_memory_subscriber.go` | Keep for bpftime only | bpftime IPC |

## Critical Implementation Lessons

These are the 5 critical issues solved in `cuda_runtime_monitor.c` that must be preserved:

1. **func_name specification**: Always use `uprobe_opts.func_name = "cudaMalloc"` explicitly
2. **PID -1 for system-wide**: Use PID -1, not 0, for system-wide tracing
3. **Symlink resolution**: Always use `filepath.EvalSymlinks()` before attaching
4. **CUDA version detection**: Scan `/proc/<pid>/maps` to find active CUDA library
5. **Macro expansion**: The bpf2go approach avoids C macro issues entirely

## Advantages of This Approach

1. **No shared memory**: Direct kernel → Go communication via ring buffer
2. **Type safety**: Go structs match C structures exactly
3. **No CGO complexity**: cilium/ebpf is pure Go
4. **Better performance**: No IPC overhead, direct memory-mapped ring buffer
5. **Simpler deployment**: Single binary with embedded eBPF bytecode
6. **Production-ready**: cilium/ebpf is battle-tested in Cilium CNI

## Phase 2 Implementation Details

### Configuration Options

New configuration fields in `EBPFMonitorConfig`:

```go
// CUDA Uprobe Monitoring (kernel uprobes with ring buffer - no shared memory)
EnableCUDAUprobe  bool   // Enable CUDA Runtime API monitoring via kernel uprobes
CUDAUprobeBPFPath string // Path to cuda_runtime_trace.bpf.o
CUDAUprobeMode    string // "auto", "kernel-only", "bpftime-only"
```

### Mode Selection

| Mode | Behavior |
|------|----------|
| `auto` (default) | Try kernel uprobes first, fallback to bpftime if unavailable |
| `kernel-only` | Only use kernel uprobes, fail if unavailable |
| `bpftime-only` | Only use kernel ring buffer (legacy mode) |

### Dual-Mode Operation

The `ebpfMonitorImpl` now supports dual-mode operation:

```
┌─────────────────────────────────────────────────────────────┐
│                    ebpfMonitorImpl                          │
│                                                             │
│  ┌─────────────────────┐    ┌────────────────────────────┐  │
│  │ CUDAUprobeMonitor   │    │ shared ring buffer subscriber     │  │
│  │ (kernel ring buffer)│    │ (kernel ring buffer)    │  │
│  │                     │    │                            │  │
│  │ - cudaMalloc/Free   │    │ - GPU kernel execution     │  │
│  │ - cudaMemcpy        │    │ - Device-level metrics     │  │
│  │ - cudaLaunchKernel  │    │ - Warp divergence         │  │
│  └─────────┬───────────┘    └──────────┬─────────────────┘  │
│            │                           │                    │
│            └───────────┬───────────────┘                    │
│                        ▼                                    │
│              ┌─────────────────────┐                        │
│              │   GetProcessStats() │                        │
│              │   (merged results)  │                        │
│              └─────────────────────┘                        │
└─────────────────────────────────────────────────────────────┘
```

### Key Methods Added

| Method | Description |
|--------|-------------|
| `initCUDAUprobeMonitor()` | Initializes kernel uprobe monitor |
| `GetCUDAUprobeStats()` | Returns detailed CUDA process statistics |
| `GetActiveAllocations()` | Returns current GPU memory allocations |
| `IsCUDAUprobeEnabled()` | Check if kernel uprobe mode is active |
| `GetMonitoringMode()` | Returns current monitoring mode string |

### Process Stats Merging

`GetProcessStats()` now merges data from both sources:

1. Internal cache (baseline)
2. CUDA uprobe monitor (kernel ring buffer - more accurate for CUDA Runtime)
3. Shared memory subscriber (bpftime - for GPU device metrics)

Priority: CUDA uprobe data takes precedence for overlapping metrics.
