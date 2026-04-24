# Developer Extension Guide

**Version:** 1.0  
**Date:** January 27, 2026  
**Target Audience:** Developers extending loxilb-ebpf-agent with custom features

## Table of Contents

1. [Development Environment Setup](#development-environment-setup)
2. [Code Organization](#code-organization)
3. [Adding New Metrics](#adding-new-metrics)
4. [Creating Custom eBPF Programs](#creating-custom-ebpf-programs)
5. [Extending the Go Agent](#extending-the-go-agent)
6. [Adding New Event Types](#adding-new-event-types)
7. [Testing Guidelines](#testing-guidelines)
8. [Performance Profiling](#performance-profiling)
9. [Contributing](#contributing)

---

## Development Environment Setup

### Prerequisites

```bash
# System dependencies
sudo apt update
sudo apt install -y \
    build-essential \
    clang llvm \
    libbpf-dev \
    linux-headers-$(uname -r) \
    bpftool \
    golang-1.21 \
    cuda-toolkit-12-0 \
    nvidia-driver-525

# Go tools
go install github.com/golangci/golangci-lint/cmd/golangci-lint@latest
go install golang.org/x/tools/cmd/goimports@latest
go install github.com/go-delve/delve/cmd/dlv@latest
```

### Repository Setup

```bash
# Clone repository
git clone https://github.com/loxilb-io/loxilb-ebpf-agent.git
cd loxilb-ebpf-agent

# Initialize submodules
git submodule update --init --recursive

# Install Go dependencies
go mod download

# Build eBPF programs
cd gpu-ebpf
make

# Build agent
cd ..
make build

# Run tests
make test
```

### IDE Setup (VS Code)

**File:** `.vscode/settings.json`

```json
{
    "go.useLanguageServer": true,
    "go.lintTool": "golangci-lint",
    "go.lintFlags": ["--fast"],
    "go.buildTags": "linux",
    "C_Cpp.default.includePath": [
        "${workspaceFolder}/gpu-ebpf/headers",
        "/usr/include/bpf",
        "/usr/src/linux-headers-$(uname -r)/include"
    ],
    "files.associations": {
        "*.bpf.c": "c"
    }
}
```

**File:** `.vscode/launch.json`

```json
{
    "version": "0.2.0",
    "configurations": [
        {
            "name": "Debug Agent",
            "type": "go",
            "request": "launch",
            "mode": "debug",
            "program": "${workspaceFolder}/main.go",
            "args": [
                "--config=${workspaceFolder}/configs/dev-config.yaml",
                "--log-level=debug",
                "--dev-mode"
            ],
            "asRoot": true,
            "console": "integratedTerminal"
        }
    ]
}
```

---

## Code Organization

### Directory Structure

```
loxilb-ebpf-agent/
├── main.go                    # Entry point
├── options/                   # Configuration
│   └── options.go
├── pkg/                       # Core packages
│   └── gpumon/
│       ├── monitor.go         # Main monitoring loop
│       ├── gpuebpf_linux.go   # Layer 1: eBPF integration
│       ├── nvml_linux.go      # Layer 2: NVML integration
│       ├── shared_memory_subscriber.go  # Layer 3: bpftime
│       ├── prometheus.go      # Metrics export
│       ├── grpc.go            # API server
│       ├── health_score.go    # Health calculation
│       └── types.go           # Data structures
├── gpu-ebpf/                  # eBPF programs
│   ├── programs/
│   │   └── gpu_device_trace.bpf.c
│   ├── headers/               # BPF headers
│   └── userspace/             # C userspace code
├── 3rdparty/bpftime/example/gpu/loxilb-gpu-monitor/
│   ├── gpu_device_monitor.bpf.c   # Layer 3 BPF program
│   ├── gpu_device_monitor.c       # Layer 3 monitor
│   └── gpu_events_pubsub.h        # Shared memory protocol
├── scripts/                   # Helper scripts
├── manifests/                 # Kubernetes manifests
├── docs/                      # Documentation
└── test/                      # Integration tests
```

### Package Dependencies

```
main.go
  ├─ options.Options
  └─ gpumon.GPUMonitor
       ├─ gpumon.EBPFMonitor      (Layer 1)
       ├─ gpumon.NVMLMonitor      (Layer 2)
       ├─ gpumon.shared ring buffer subscriber  (Layer 3)
       ├─ gpumon.PrometheusExporter
       ├─ gpumon.GRPCServer
       └─ gpumon.HealthScoreCalculator
```

---

## Adding New Metrics

### Example: Add "GPU Memory Fragmentation" Metric

#### Step 1: Define Prometheus Metric

**File:** `pkg/gpumon/prometheus.go`

```go
// Add to PrometheusExporter struct
type PrometheusExporter struct {
    // ... existing metrics ...
    
    // NEW: Memory fragmentation metric
    gpuMemoryFragmentation *prometheus.GaugeVec
}

// Add to NewPrometheusExporter()
func NewPrometheusExporter(opts *options.Options) (*PrometheusExporter, error) {
    // ... existing code ...
    
    // NEW: Register fragmentation metric
    gpuMemoryFragmentation := prometheus.NewGaugeVec(
        prometheus.GaugeOpts{
            Namespace: "gpu",
            Subsystem: "memory",
            Name:      "fragmentation_ratio",
            Help:      "GPU memory fragmentation ratio (0.0 - 1.0)",
        },
        []string{"device_id", "node"},
    )
    prometheus.MustRegister(gpuMemoryFragmentation)
    
    return &PrometheusExporter{
        // ... existing fields ...
        gpuMemoryFragmentation: gpuMemoryFragmentation,
    }, nil
}
```

#### Step 2: Calculate Metric

**File:** `pkg/gpumon/memory_analyzer.go` (new file)

```go
package gpumon

import (
    "sort"
)

type MemoryFragmentationAnalyzer struct {
    allocations []MemorySegment
}

type MemorySegment struct {
    Address uint64
    Size    uint64
}

func (a *MemoryFragmentationAnalyzer) CalculateFragmentation() float64 {
    if len(a.allocations) < 2 {
        return 0.0
    }
    
    // Sort by address
    sort.Slice(a.allocations, func(i, j int) bool {
        return a.allocations[i].Address < a.allocations[j].Address
    })
    
    // Calculate gaps
    var totalGaps uint64
    for i := 1; i < len(a.allocations); i++ {
        prevEnd := a.allocations[i-1].Address + a.allocations[i-1].Size
        gap := a.allocations[i].Address - prevEnd
        if gap > 0 {
            totalGaps += gap
        }
    }
    
    // Fragmentation ratio
    totalRange := a.allocations[len(a.allocations)-1].Address - 
                 a.allocations[0].Address
    
    return float64(totalGaps) / float64(totalRange)
}
```

#### Step 3: Update Metrics in Monitor Loop

**File:** `pkg/gpumon/monitor.go`

```go
func (g *GPUMonitor) collectAndProcess() {
    // ... existing collection code ...
    
    // NEW: Calculate fragmentation
    for deviceID, allocations := range g.memoryAllocations {
        analyzer := &MemoryFragmentationAnalyzer{
            allocations: allocations,
        }
        fragmentation := analyzer.CalculateFragmentation()
        
        // Update Prometheus metric
        g.exporter.gpuMemoryFragmentation.WithLabelValues(
            strconv.Itoa(deviceID),
            g.opts.NodeName,
        ).Set(fragmentation)
    }
}
```

#### Step 4: Test

```bash
# Build and run
make build
sudo ./loxilb-agent --dev-mode &

# Check metric
curl -s http://localhost:9090/metrics | grep fragmentation
# Expected:
# gpu_memory_fragmentation_ratio{device_id="0",node="gpu-node-1"} 0.12
```

---

## Creating Custom eBPF Programs

### Example: Track CUDA Stream Synchronization

#### Step 1: Define BPF Program

**File:** `gpu-ebpf/programs/cuda_stream_trace.bpf.c`

```c
// SPDX-License-Identifier: GPL-2.0
#include <vmlinux.h>
#include <bpf/bpf_helpers.h>
#include <bpf/bpf_tracing.h>
#include "gpu_common.h"

/* Map: Track stream sync events */
struct stream_sync_event {
    u32 pid;
    u64 stream_id;
    u64 wait_time_ns;
    u64 timestamp;
};

struct {
    __uint(type, BPF_MAP_TYPE_RINGBUF);
    __uint(max_entries, 256 * 1024);
} stream_events SEC(".maps");

/* Map: Pending sync operations (start time) */
struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, 4096);
    __type(key, u64);   // stream_id
    __type(value, u64); // start_timestamp
} pending_syncs SEC(".maps");

SEC("uprobe:cudaStreamSynchronize")
int probe_stream_sync_entry(struct pt_regs *ctx)
{
    void *stream = (void *)PT_REGS_PARM1(ctx);
    u64 stream_id = (u64)stream;
    u64 ts = bpf_ktime_get_ns();
    
    // Record start time
    bpf_map_update_elem(&pending_syncs, &stream_id, &ts, BPF_ANY);
    
    return 0;
}

SEC("uretprobe:cudaStreamSynchronize")
int probe_stream_sync_exit(struct pt_regs *ctx)
{
    void *stream = (void *)PT_REGS_PARM1(ctx);
    u64 stream_id = (u64)stream;
    u32 pid = bpf_get_current_pid_tgid() >> 32;
    
    // Get start time
    u64 *start_ts = bpf_map_lookup_elem(&pending_syncs, &stream_id);
    if (!start_ts) {
        return 0;
    }
    
    u64 wait_time = bpf_ktime_get_ns() - *start_ts;
    bpf_map_delete_elem(&pending_syncs, &stream_id);
    
    // Publish event via ringbuffer
    struct stream_sync_event *evt;
    evt = bpf_ringbuf_reserve(&stream_events, sizeof(*evt), 0);
    if (!evt) {
        return 0;
    }
    
    evt->pid = pid;
    evt->stream_id = stream_id;
    evt->wait_time_ns = wait_time;
    evt->timestamp = bpf_ktime_get_ns();
    
    bpf_ringbuf_submit(evt, 0);
    
    return 0;
}

char LICENSE[] SEC("license") = "GPL";
```

#### Step 2: Update Makefile

**File:** `gpu-ebpf/programs/Makefile`

```makefile
# Add new target
PROGS += cuda_stream_trace.bpf.o

cuda_stream_trace.bpf.o: cuda_stream_trace.bpf.c
	$(CLANG) $(CFLAGS) -c $< -o $@
```

#### Step 3: Create Go Loader

**File:** `pkg/gpumon/stream_monitor.go`

```go
//go:generate go run github.com/cilium/ebpf/cmd/bpf2go -type stream_sync_event cudastream ../../gpu-ebpf/programs/cuda_stream_trace.bpf.c -- -I../../gpu-ebpf/headers

package gpumon

import (
    "github.com/cilium/ebpf/link"
    "github.com/cilium/ebpf/ringbuf"
)

type StreamMonitor struct {
    objs   cudastreamObjects
    reader *ringbuf.Reader
}

func NewStreamMonitor() (*StreamMonitor, error) {
    // Load BPF program
    objs := cudastreamObjects{}
    if err := loadCudastreamObjects(&objs, nil); err != nil {
        return nil, err
    }
    
    // Attach uprobes
    cudartPath := "/usr/lib/x86_64-linux-gnu/libcudart.so.11.0"
    
    entryLink, err := link.Uprobe(link.UprobeOptions{
        Executable: cudartPath,
        Symbol:     "cudaStreamSynchronize",
        Program:    objs.ProbeStreamSyncEntry,
    })
    if err != nil {
        return nil, err
    }
    
    exitLink, err := link.Uretprobe(link.UretprobeOptions{
        Executable: cudartPath,
        Symbol:     "cudaStreamSynchronize",
        Program:    objs.ProbeStreamSyncExit,
    })
    if err != nil {
        return nil, err
    }
    
    // Open ringbuffer reader
    reader, err := ringbuf.NewReader(objs.StreamEvents)
    if err != nil {
        return nil, err
    }
    
    return &StreamMonitor{
        objs:   objs,
        reader: reader,
    }, nil
}

func (m *StreamMonitor) ReadEvents(maxEvents int) ([]*StreamSyncEvent, error) {
    events := make([]*StreamSyncEvent, 0, maxEvents)
    
    for i := 0; i < maxEvents; i++ {
        record, err := m.reader.Read()
        if err != nil {
            if err == ringbuf.ErrClosed {
                break
            }
            return nil, err
        }
        
        var rawEvent cudastreamStreamSyncEvent
        if err := binary.Read(bytes.NewReader(record.RawSample), 
                             binary.LittleEndian, &rawEvent); err != nil {
            continue
        }
        
        evt := &StreamSyncEvent{
            PID:        rawEvent.Pid,
            StreamID:   rawEvent.StreamId,
            WaitTimeNs: rawEvent.WaitTimeNs,
            Timestamp:  time.Unix(0, int64(rawEvent.Timestamp)),
        }
        
        events = append(events, evt)
    }
    
    return events, nil
}
```

#### Step 4: Integrate with Main Monitor

**File:** `pkg/gpumon/monitor.go`

```go
type GPUMonitor struct {
    // ... existing fields ...
    streamMon *StreamMonitor  // NEW
}

func NewGPUMonitor(opts *options.Options) (*GPUMonitor, error) {
    // ... existing code ...
    
    // NEW: Initialize stream monitor
    streamMon, err := NewStreamMonitor()
    if err != nil {
        logrus.WithError(err).Warn("Failed to create stream monitor")
        streamMon = nil  // Continue without stream monitoring
    }
    
    return &GPUMonitor{
        // ... existing fields ...
        streamMon: streamMon,
    }, nil
}

func (g *GPUMonitor) collectAndProcess() {
    // ... existing code ...
    
    // NEW: Process stream sync events
    if g.streamMon != nil {
        events, err := g.streamMon.ReadEvents(100)
        if err == nil {
            for _, evt := range events {
                // Update metrics
                streamSyncDuration.WithLabelValues(
                    strconv.FormatUint(uint64(evt.PID), 10),
                ).Observe(float64(evt.WaitTimeNs) / 1e9)
            }
        }
    }
}
```

---

## Extending the Go Agent

### Pattern: Adding a New Monitor Type

**Interface:** All monitors implement `Monitor` interface

```go
// pkg/gpumon/types.go

type Monitor interface {
    Start(ctx context.Context) error
    Stop() error
    GetMetrics() interface{}
}
```

**Example:** Create a PCIe bandwidth monitor

**File:** `pkg/gpumon/pcie_monitor.go`

```go
package gpumon

type PCIeMonitor struct {
    devices    []int
    bandwidths map[int]*PCIeBandwidth
    stopCh     chan struct{}
}

type PCIeBandwidth struct {
    DeviceID   int
    TxBytes    uint64
    RxBytes    uint64
    Timestamp  time.Time
}

func NewPCIeMonitor(deviceIDs []int) *PCIeMonitor {
    return &PCIeMonitor{
        devices:    deviceIDs,
        bandwidths: make(map[int]*PCIeBandwidth),
        stopCh:     make(chan struct{}),
    }
}

func (m *PCIeMonitor) Start(ctx context.Context) error {
    go m.monitorLoop(ctx)
    return nil
}

func (m *PCIeMonitor) Stop() error {
    close(m.stopCh)
    return nil
}

func (m *PCIeMonitor) GetMetrics() interface{} {
    return m.bandwidths
}

func (m *PCIeMonitor) monitorLoop(ctx context.Context) {
    ticker := time.NewTicker(1 * time.Second)
    defer ticker.Stop()
    
    for {
        select {
        case <-ctx.Done():
            return
        case <-m.stopCh:
            return
        case <-ticker.C:
            m.collectBandwidth()
        }
    }
}

func (m *PCIeMonitor) collectBandwidth() {
    for _, devID := range m.devices {
        // Read PCIe counters from sysfs
        txPath := fmt.Sprintf("/sys/class/drm/card%d/device/pcie_tx_throughput", devID)
        rxPath := fmt.Sprintf("/sys/class/drm/card%d/device/pcie_rx_throughput", devID)
        
        txBytes, _ := readUint64FromFile(txPath)
        rxBytes, _ := readUint64FromFile(rxPath)
        
        m.bandwidths[devID] = &PCIeBandwidth{
            DeviceID:  devID,
            TxBytes:   txBytes,
            RxBytes:   rxBytes,
            Timestamp: time.Now(),
        }
    }
}
```

---

## Adding New Event Types

### Example: Add "GPU Memory Leak Detection" Event

#### Step 1: Define Event Structure

**File:** `pkg/gpumon/types.go`

```go
type GPUEventType int

const (
    // ... existing event types ...
    EventMemoryLeak GPUEventType = 11  // NEW
)

type MemoryLeakEvent struct {
    PID           uint32
    Address       uint64
    Size          uint64
    AllocationAge time.Duration
    LastAccess    time.Time
}
```

#### Step 2: Implement Leak Detection

**File:** `pkg/gpumon/leak_detector.go`

```go
package gpumon

type MemoryLeakDetector struct {
    allocations map[uint64]*AllocationInfo
    threshold   time.Duration  // e.g., 1 hour
    mu          sync.RWMutex
}

type AllocationInfo struct {
    Address    uint64
    Size       uint64
    PID        uint32
    AllocTime  time.Time
    LastAccess time.Time
}

func NewMemoryLeakDetector(threshold time.Duration) *MemoryLeakDetector {
    return &MemoryLeakDetector{
        allocations: make(map[uint64]*AllocationInfo),
        threshold:   threshold,
    }
}

func (d *MemoryLeakDetector) TrackAllocation(addr uint64, size uint64, pid uint32) {
    d.mu.Lock()
    defer d.mu.Unlock()
    
    d.allocations[addr] = &AllocationInfo{
        Address:    addr,
        Size:       size,
        PID:        pid,
        AllocTime:  time.Now(),
        LastAccess: time.Now(),
    }
}

func (d *MemoryLeakDetector) UpdateAccess(addr uint64) {
    d.mu.Lock()
    defer d.mu.Unlock()
    
    if info, ok := d.allocations[addr]; ok {
        info.LastAccess = time.Now()
    }
}

func (d *MemoryLeakDetector) DetectLeaks() []MemoryLeakEvent {
    d.mu.RLock()
    defer d.mu.RUnlock()
    
    leaks := []MemoryLeakEvent{}
    now := time.Now()
    
    for _, info := range d.allocations {
        age := now.Sub(info.AllocTime)
        timeSinceAccess := now.Sub(info.LastAccess)
        
        // Leak criteria: allocated > 1 hour ago, not accessed in 30 min
        if age > d.threshold && timeSinceAccess > 30*time.Minute {
            leaks = append(leaks, MemoryLeakEvent{
                PID:           info.PID,
                Address:       info.Address,
                Size:          info.Size,
                AllocationAge: age,
                LastAccess:    info.LastAccess,
            })
        }
    }
    
    return leaks
}
```

---

## Testing Guidelines

### Unit Tests

**File:** `pkg/gpumon/leak_detector_test.go`

```go
package gpumon

import (
    "testing"
    "time"
)

func TestMemoryLeakDetector(t *testing.T) {
    detector := NewMemoryLeakDetector(1 * time.Hour)
    
    // Track allocation
    detector.TrackAllocation(0x1000, 1024, 12345)
    
    // Verify no leak immediately
    leaks := detector.DetectLeaks()
    if len(leaks) != 0 {
        t.Errorf("Expected no leaks, got %d", len(leaks))
    }
    
    // Simulate time passing (mock time.Now in production code)
    time.Sleep(2 * time.Second)
    
    // Update leak detection threshold for testing
    detector.threshold = 1 * time.Second
    
    leaks = detector.DetectLeaks()
    if len(leaks) != 1 {
        t.Errorf("Expected 1 leak, got %d", len(leaks))
    }
}
```

### Integration Tests

**File:** `test/integration_test.go`

```go
//go:build integration
// +build integration

package test

import (
    "testing"
    "time"
)

func TestAgentStartStop(t *testing.T) {
    // Start agent
    opts := options.DefaultOptions()
    opts.TestMode = true
    
    monitor, err := gpumon.NewGPUMonitor(opts)
    if err != nil {
        t.Fatalf("Failed to create monitor: %v", err)
    }
    
    ctx := context.Background()
    if err := monitor.Start(ctx); err != nil {
        t.Fatalf("Failed to start monitor: %v", err)
    }
    
    // Wait for metrics
    time.Sleep(10 * time.Second)
    
    // Stop agent
    if err := monitor.Close(); err != nil {
        t.Errorf("Failed to close monitor: %v", err)
    }
}
```

Run integration tests:

```bash
# Requires GPU hardware
make test-integration
```

---

## Performance Profiling

### CPU Profiling

```bash
# Build with profiling
go build -o loxilb-agent-prof main.go

# Run with pprof
./loxilb-agent-prof --pprof-addr=:6060 &

# Profile CPU for 30 seconds
go tool pprof -http=:8080 http://localhost:6060/debug/pprof/profile?seconds=30

# Open browser to http://localhost:8080
# View flamegraph, top functions, call graph
```

### Memory Profiling

```bash
# Profile heap
go tool pprof -http=:8080 http://localhost:6060/debug/pprof/heap

# Check for memory leaks
go tool pprof -base=heap_before.pb.gz heap_after.pb.gz
```

### eBPF Profiling

```bash
# Count BPF map operations
sudo bpftrace -e 'kprobe:bpf_map_* { @ops[probe] = count(); }'

# Measure BPF program execution time
sudo bpftrace -e 'kprobe:bpf_prog_run { @start[tid] = nsecs; }
                   kretprobe:bpf_prog_run /@start[tid]/ {
                       @exec_ns = hist(nsecs - @start[tid]);
                       delete(@start[tid]);
                   }'
```

---

## Contributing

### Git Workflow

```bash
# Create feature branch
git checkout -b feature/add-pcie-monitor

# Make changes
git add .
git commit -m "feat: add PCIe bandwidth monitoring"

# Push and create pull request
git push origin feature/add-pcie-monitor
```

### Commit Message Convention

```
<type>(<scope>): <subject>

<body>

<footer>
```

**Types:**
- `feat`: New feature
- `fix`: Bug fix
- `docs`: Documentation
- `refactor`: Code refactoring
- `test`: Adding tests
- `perf`: Performance improvement

**Example:**

```
feat(gpumon): add memory leak detection

Implements automatic detection of GPU memory leaks by tracking
allocations that remain unreferenced for > 1 hour.

- Add MemoryLeakDetector with configurable threshold
- Integrate with main monitoring loop
- Add Prometheus alert for detected leaks

Closes #123
```

### Code Review Checklist

- [ ] Tests pass: `make test`
- [ ] Linter passes: `golangci-lint run`
- [ ] Documentation updated
- [ ] Performance impact measured (< 1% overhead)
- [ ] eBPF verifier accepts BPF programs
- [ ] Backward compatibility maintained

---

## Summary

This guide provides practical examples for extending loxilb-ebpf-agent:

1. **Adding metrics:** Define in Prometheus exporter, calculate in monitor
2. **Custom eBPF programs:** Write BPF C code, create Go loader
3. **New monitors:** Implement Monitor interface, integrate with main loop
4. **New event types:** Define structure, implement detection logic
5. **Testing:** Unit tests for logic, integration tests for E2E

**Key Principles:**
- Minimize overhead (< 1% CPU, < 100MB memory)
- Fail gracefully (continue if Layer 3 unavailable)
- Use interfaces for extensibility
- Profile before optimizing
- Document all public APIs

**Resources:**
- [eBPF Tutorial](https://ebpf.io/get-started/)
- [libbpf Examples](https://github.com/libbpf/libbpf-bootstrap)
- [Prometheus Go Client](https://github.com/prometheus/client_golang)
- [CUDA Runtime API](https://docs.nvidia.com/cuda/cuda-runtime-api/)

---

**Next Steps:**
- Review [ARCHITECTURE_OVERVIEW.md](./ARCHITECTURE_OVERVIEW.md) for system design
- See [GPU_MONITOR_DEEP_DIVE.md](./GPU_MONITOR_DEEP_DIVE.md) for implementation details
- Consult [CUDA_PROBING_EXTENSION_GUIDE.md](./CUDA_PROBING_EXTENSION_GUIDE.md) for advanced features
- Read [TROUBLESHOOTING_GUIDE.md](./TROUBLESHOOTING_GUIDE.md) for debugging help
