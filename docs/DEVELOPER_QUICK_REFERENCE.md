# loxilb-ebpf-agent: Developer Quick Reference

**Last Updated:** 2026-01-28  
**Target Audience:** Engineers enhancing/debugging the agent

## 🚀 Quick Start

```bash
# Build & run locally
make clean && make
sudo ./loxilb-ebpf-agent --log-level=debug

# Verify metrics
curl -s http://localhost:9090/metrics | grep cuda_sync_count

# Check eBPF attachment
sudo cat /sys/kernel/debug/tracing/uprobe_events | grep cuda | wc -l
# Expected: 26 uprobes
```

---

## 📂 Project Structure

```
loxilb-ebpf-agent/
├── gpu-ebpf/programs/              # eBPF C code
│   ├── cuda_runtime_trace.bpf.c    # Uprobe programs (26 functions)
│   ├── Makefile                    # Build eBPF → .bpf.o
│   └── .output/                    # Compiled eBPF objects
├── pkg/gpumon/                     # Go monitoring code
│   ├── cuda_uprobe.go              # Uprobe attachment & ring buffer consumer
│   ├── cuda_types.go               # Event structures (Go ↔ C)
│   ├── prometheus.go               # Metrics exporter (11 CUDA metrics)
│   ├── nvml_monitor.go             # NVML device metrics
│   ├── monitor.go                  # Main orchestrator
│   └── types.go                    # Common interfaces
├── docs/                           # Documentation
│   ├── IMPLEMENTATION_COMPLETE.md  # Complete technical guide ⭐
│   ├── TROUBLESHOOTING.md          # Common issues & fixes
│   └── CUDA_UPROBE_GO_INTEGRATION.md # Architecture design
├── manifests/                      # Kubernetes YAML
└── test-workloads/                 # Test CUDA applications
```

---

## 🔧 Build System

### Make Targets

| Command | Purpose |
|---------|---------|
| `make` | Build eBPF + Go (production) |
| `make clean` | Remove all build artifacts |
| `make -C gpu-ebpf` | Build only eBPF programs |
| `make test` | Run unit tests |
| `make docker` | Build container image |

### eBPF Build Chain

```bash
# eBPF Compilation: .c → .bpf.o
cd gpu-ebpf/programs
clang -O2 -g -target bpf -D__TARGET_ARCH_x86 \
  -I../../gpu-ebpf/headers \
  -c cuda_runtime_trace.bpf.c -o .output/cuda_runtime_trace.bpf.o

# Go loads .bpf.o at runtime via cilium/ebpf
# No code generation needed (unlike bpf2go approach in docs)
```

### Dependencies

```bash
# Ubuntu/Debian
sudo apt-get install clang llvm libbpf-dev linux-headers-$(uname -r) bpftool

# Verify
clang --version      # 11.0+
llvm-strip --version # 11.0+
bpftool version      # 5.8+
```

---

## 🐞 Debugging Workflow

### 1. Check eBPF Programs

```bash
# List loaded programs
sudo bpftool prog show | grep cuda
# Expected: 26+ programs with type "uprobe"

# Dump program info
sudo bpftool prog show id <ID>
# Check: type=uprobe, attach_type=entry/exit

# Dump program bytecode (verify compilation)
sudo bpftool prog dump xlated id <ID> > prog.dump
```

### 2. Check Uprobe Attachment

```bash
# List attached uprobes
sudo cat /sys/kernel/debug/tracing/uprobe_events | grep cuda
# Format: p:uprobes/cuda_malloc /path/to/libcudart.so.12.6.77:0xABCD

# Count attachments
sudo cat /sys/kernel/debug/tracing/uprobe_events | grep cuda | wc -l
# Expected: 26 (13 functions × 2 entry/exit)

# Check specific function
sudo cat /sys/kernel/debug/tracing/uprobe_events | grep -i sync
# p:uprobes/cuda_device_sync .../libcudart.so:0x123456
# r:uprobes/cuda_device_sync_ret .../libcudart.so:0x123456
```

### 3. Monitor Ring Buffer

```bash
# Check ring buffer map
sudo bpftool map show | grep events
# 123: ringbuf  name events  flags 0x0
#      key 0B  value 0B  max_entries 4194304  memlock 4198400B

# Live event stream (raw)
sudo bpftool map event <MAP_ID>
# Press Ctrl+C to stop

# Parse events with bpftrace
sudo bpftrace -e '
  tracepoint:uprobes:cuda_malloc {
    printf("cudaMalloc: PID=%d, size=%lu\n", pid, args->size);
  }
'
```

### 4. Check Agent Logs

```bash
# Startup logs (debug mode)
sudo ./loxilb-ebpf-agent --log-level=debug 2>&1 | tee agent.log

# Key log messages:
# ✅ "[CUDA-UPROBE] ✅ Attached entry uprobe function=cudaMalloc"
# ⚠️ "[CUDA-UPROBE] Entry program not found" → Fix: Check findProgramByName()
# ⚠️ "[CUDA-UPROBE] Failed to resolve symlink" → Fix: Check libcudart.so path

# Systemd logs
journalctl -u loxilb-ebpf-agent -f --since "5 minutes ago"

# Filter for errors
journalctl -u loxilb-ebpf-agent | grep -E "error|failed|warning"
```

### 5. Verify Metrics

```bash
# Check Prometheus endpoint
curl -s http://localhost:9090/metrics | head -20

# CUDA-specific metrics
curl -s http://localhost:9090/metrics | grep -E "cuda_(alloc|sync|memcpy)"

# Check specific PID
PID=216770
curl -s http://localhost:9090/metrics | grep "pid=\"$PID\""

# Expected output:
# gpu_agent_cuda_alloc_count{pid="216770",...} 3
# gpu_agent_cuda_sync_count{pid="216770",...} 18
```

---

## 🔍 Common Issues

### Issue: "Entry program not found in eBPF object"

**Log:**
```
[CUDA-UPROBE] Entry program not found in eBPF object program=uprobe/cudaDeviceSynchronize
```

**Cause:** bpf2go name abbreviation not handled (if using bpf2go, not applicable to current build)

**Fix:** Check `findProgramByName()` in [cuda_uprobe.go:71-143](../pkg/gpumon/cuda_uprobe.go#L71-L143)

**Verification:**
```bash
# Check program names in eBPF object
sudo bpftool prog show | grep -i sync
# Should show: TraceCudaDeviceSyncEntry (not TraceCudaDeviceSynchronizeEntry)
```

---

### Issue: No Events in Ring Buffer

**Symptoms:**
- Metrics show 0 for all processes
- No errors in logs

**Diagnosis:**
```bash
# Check if CUDA workload running
nvidia-smi
# Look for PIDs in "Processes" section

# Test with known CUDA app
cd test-workloads
make
./vec_add &

# Check if events captured
sleep 5
curl -s http://localhost:9090/metrics | grep cuda_alloc_count
```

**Possible Causes:**
1. **Application started before agent** → Restart app
2. **CUDA library path mismatch** → Check `ldd <app> | grep libcudart`
3. **Ring buffer full** → Check logs for "ring buffer full" warnings

---

### Issue: High CPU Usage

**Diagnosis:**
```bash
# Check ring buffer event rate
sudo bpftool map dump name events 2>&1 | head
# High event rate → Increase processing capacity

# Check Go processing goroutines
curl -s http://localhost:9090/debug/pprof/goroutine?debug=1 | grep -A5 ringBufferPollLoop
```

**Fixes:**
1. Reduce poll interval (trade latency for throughput)
2. Increase ring buffer size in `cuda_runtime_trace.bpf.c`:
   ```c
   #define GPU_TRACE_RINGBUF_SIZE (16 * 1024 * 1024)  // 16MB
   ```
3. Enable event sampling in eBPF (every Nth event)

---

## 📝 Code Modification Patterns

### Adding New CUDA Function

**1. Update eBPF program** (`gpu-ebpf/programs/cuda_runtime_trace.bpf.c`):

```c
// Entry probe
SEC("uprobe/cudaNewFunction")
int trace_cuda_new_function_entry(struct pt_regs *ctx) {
    u64 pid_tgid = bpf_get_current_pid_tgid();
    u32 pid = pid_tgid >> 32;
    
    // Extract arguments
    void *ptr = (void *)PT_REGS_PARM1(ctx);
    size_t size = (size_t)PT_REGS_PARM2(ctx);
    
    // Create event
    struct gpu_trace_event *event = bpf_ringbuf_reserve(&events, sizeof(*event), 0);
    if (!event) return 0;
    
    event->timestamp_ns = bpf_ktime_get_ns();
    event->event_type = GPU_EVENT_NEW_FUNCTION;
    event->pid = pid;
    // ... fill other fields
    
    bpf_ringbuf_submit(event, 0);
    return 0;
}

// Exit probe
SEC("uretprobe/cudaNewFunction")
int trace_cuda_new_function_exit(struct pt_regs *ctx) {
    // Similar structure
}
```

**2. Add Go event handler** (`pkg/gpumon/cuda_uprobe.go`):

```go
func (m *CUDAUprobeMonitor) processEvent(event *GPUTraceEvent) {
    stats := m.getOrCreateStats(event.PID)
    
    switch event.EventType {
    case GPUEventNewFunction:
        stats.NewFunctionCount++
        stats.NewFunctionTotalTime += event.Duration
    }
}
```

**3. Add Prometheus metric** (`pkg/gpumon/prometheus.go`):

```go
var (
    cudaNewFunctionCount = prometheus.NewGaugeVec(
        prometheus.GaugeOpts{
            Namespace: "gpu_agent",
            Name:      "cuda_new_function_count",
            Help:      "Number of cudaNewFunction calls",
        },
        []string{"pid", "device_id", "pod_name", "namespace"},
    )
)

func init() {
    prometheus.MustRegister(cudaNewFunctionCount)
}

func (p *PrometheusExporter) UpdateMetrics(cudaStats map[uint32]*CUDAProcessStats) {
    for pid, stats := range cudaStats {
        cudaNewFunctionCount.WithLabelValues(pidStr, deviceID, podName, namespace).Set(float64(stats.NewFunctionCount))
    }
}
```

**4. Rebuild and test:**

```bash
make clean && make
sudo ./loxilb-ebpf-agent --log-level=debug

# Verify
curl -s http://localhost:9090/metrics | grep cuda_new_function
```

---

### Modifying Ring Buffer Size

**File:** `gpu-ebpf/programs/cuda_runtime_trace.bpf.c`

```c
// Current: 4MB
#define GPU_TRACE_RINGBUF_SIZE (4 * 1024 * 1024)

// Increase to 16MB for high-frequency workloads
#define GPU_TRACE_RINGBUF_SIZE (16 * 1024 * 1024)
```

**Rebuild:**
```bash
cd gpu-ebpf/programs
make clean && make
```

**Trade-offs:**
- Larger buffer: More memory, better burst handling
- Smaller buffer: Less memory, risk of event loss during spikes

---

## 📚 Key Files Reference

### eBPF Side

| File | Purpose | Key Functions |
|------|---------|---------------|
| `cuda_runtime_trace.bpf.c` | Uprobe programs | `trace_cuda_malloc_entry/exit`, `trace_cuda_sync_entry/exit` |
| `gpu_trace_events.h` | Event structures | `struct gpu_trace_event`, `enum gpu_event_type` |

### Go Side

| File | Purpose | Key Functions |
|------|---------|---------------|
| `cuda_uprobe.go` | Uprobe manager | `NewCUDAUprobeMonitor()`, `attachUprobes()`, `ringBufferPollLoop()` |
| `cuda_types.go` | Go event types | `GPUTraceEvent`, `GPUEventType` |
| `prometheus.go` | Metrics | `UpdateMetrics()`, metric definitions |
| `monitor.go` | Orchestrator | `Run()`, `collectMetrics()` |

### Critical Functions

**findProgramByName()** - [cuda_uprobe.go:71-143](../pkg/gpumon/cuda_uprobe.go#L71-L143)
- **Purpose:** Locate eBPF program by function name
- **Critical:** Handles bpf2go name abbreviation for sync functions
- **Modify when:** Adding new function families with long names

**attachUprobes()** - [cuda_uprobe.go:265-398](../pkg/gpumon/cuda_uprobe.go#L265-L398)
- **Purpose:** Attach all uprobes to libcudart.so
- **Critical:** Symlink resolution, error handling
- **Modify when:** Adding new monitored CUDA functions

**ringBufferPollLoop()** - [cuda_uprobe.go:546-591](../pkg/gpumon/cuda_uprobe.go#L546-L591)
- **Purpose:** Poll ring buffer for events
- **Critical:** 10ms interval, error handling
- **Modify when:** Tuning performance or latency

---

## 🧪 Testing

### Unit Tests

```bash
make test

# Run specific test
go test -v ./pkg/gpumon -run TestCUDAUprobeMonitor
```

### Integration Tests

```bash
# Build test workload
cd test-workloads
make

# Run agent in one terminal
sudo ./loxilb-ebpf-agent --log-level=debug

# Run workload in another
./vec_add

# Verify metrics
curl -s http://localhost:9090/metrics | grep cuda
```

### Performance Testing

```bash
# Stress test with high-frequency CUDA calls
./test-workloads/stress_test --iterations=100000

# Monitor agent CPU usage
top -p $(pgrep loxilb-ebpf-agent)

# Check for event drops
journalctl -u loxilb-ebpf-agent | grep "ring buffer full"
```

---

## 📖 Documentation Map

| Document | Audience | Content |
|----------|----------|---------|
| [README.md](../README.md) | All | Overview, quick start, features |
| [IMPLEMENTATION_COMPLETE.md](IMPLEMENTATION_COMPLETE.md) | Engineers | Complete technical guide ⭐ |
| [TROUBLESHOOTING.md](TROUBLESHOOTING.md) | Operators | Common issues, diagnostics |
| [CUDA_UPROBE_GO_INTEGRATION.md](CUDA_UPROBE_GO_INTEGRATION.md) | Architects | Original design, rationale |
| [ARCHITECTURE_OVERVIEW.md](ARCHITECTURE_OVERVIEW.md) | Managers | High-level system design |
| **This file** | Developers | Quick reference, debug tips |

---

## 🆘 Getting Help

**Before asking:**
1. Check [TROUBLESHOOTING.md](TROUBLESHOOTING.md)
2. Review [Known Issues](IMPLEMENTATION_COMPLETE.md#issues-encountered--solutions)
3. Check GitHub Issues: https://github.com/netlox-dev/loxilb-agent/issues

**When reporting issues, include:**
```bash
# Environment
uname -a
cat /etc/os-release
nvidia-smi --query-gpu=driver_version --format=csv,noheader

# Agent version
./loxilb-ebpf-agent --version
git rev-parse HEAD

# eBPF state
sudo bpftool prog show | grep cuda > ebpf_progs.txt
sudo cat /sys/kernel/debug/tracing/uprobe_events > uprobes.txt

# Logs
journalctl -u loxilb-ebpf-agent --since "1 hour ago" > agent.log

# Metrics
curl -s http://localhost:9090/metrics > metrics.txt
```

---

**Last Updated:** 2026-01-28  
**Maintained by:** loxilb-ebpf-agent team
