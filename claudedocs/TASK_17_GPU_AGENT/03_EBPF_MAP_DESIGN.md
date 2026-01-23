# GPU Monitoring eBPF Map Design

## Design Philosophy: Maximum Performance via eBPF

**Goal**: Push 90% of monitoring logic into eBPF kernel space to minimize:
- Context switches to userspace
- Memory copies
- Locking overhead
- CPU usage

## 1. eBPF Map Architecture

### 1.1 Per-Process GPU Metrics (Primary)

**Use Case**: Track GPU usage per process/thread in real-time

```c
// Key: Identify unique process/thread using GPU
struct gpu_proc_key {
    __u32 pid;           // Process ID
    __u32 tid;           // Thread ID (for multi-threaded apps)
    __u32 gpu_id;        // GPU device ID (0-15)
    __u32 _pad;
};

// Value: Aggregated GPU metrics (updated in kernel)
struct gpu_proc_stats {
    // Memory metrics
    __u64 gpu_mem_allocated;     // Current GPU memory allocated (bytes)
    __u64 gpu_mem_freed;         // Total GPU memory freed (bytes)
    __u64 gpu_mem_peak;          // Peak GPU memory usage (bytes)
    
    // Compute metrics
    __u64 cuda_kernel_count;     // Number of CUDA kernels launched
    __u64 cuda_kernel_duration;  // Total kernel execution time (ns)
    __u64 sm_active_cycles;      // SM active cycles (from perf counters)
    
    // Utilization (derived in kernel)
    __u32 gpu_utilization_pct;   // GPU utilization % (0-100)
    __u32 mem_utilization_pct;   // Memory utilization % (0-100)
    
    // Metadata
    __u64 first_seen_ts;         // First time process used GPU (ns)
    __u64 last_update_ts;        // Last metric update (ns)
    __u32 sample_count;          // Number of samples aggregated
    __u32 _pad;
    
    // Process info (cached in kernel)
    char comm[16];               // Process name (task->comm)
};

// Map definition (per-CPU for lock-free updates!)
struct {
    __uint(type, BPF_MAP_TYPE_PERCPU_HASH);
    __type(key, struct gpu_proc_key);
    __type(value, struct gpu_proc_stats);
    __uint(max_entries, 10000);  // Support 10k concurrent GPU processes
} gpu_proc_stats_map SEC(".maps");
```

**Why Per-CPU Hash?**
- ✅ **Lock-free**: No contention between CPUs
- ✅ **High performance**: Each CPU updates its own copy
- ✅ **Userspace aggregates**: Go sums across CPUs when reading

### 1.2 Per-GPU Device Metrics

**Use Case**: System-wide GPU statistics (complementary to NVML)

```c
// Key: GPU device ID
// Value: Aggregated device-level stats
struct gpu_device_stats {
    __u32 gpu_id;                // GPU device ID
    __u32 active_processes;      // Count of active processes
    
    // Aggregate metrics
    __u64 total_mem_allocated;   // Sum of all process allocations
    __u64 total_kernel_launches; // Sum of all kernel launches
    __u64 total_page_faults;     // GPU page faults
    __u64 total_dma_transfers;   // DMA transfer count
    
    // Device health
    __u32 error_count;           // Driver errors
    __u32 ecc_errors;            // ECC errors (if supported)
    
    __u64 last_update_ts;
};

// Array map (fixed size, per-CPU for lock-free)
struct {
    __uint(type, BPF_MAP_TYPE_PERCPU_ARRAY);
    __type(key, __u32);          // GPU ID (0-15)
    __type(value, struct gpu_device_stats);
    __uint(max_entries, 16);     // Max 16 GPUs per node
} gpu_device_stats_map SEC(".maps");
```

### 1.3 GPU Event Ring Buffer (High-Frequency Events)

**Use Case**: Stream high-frequency events to userspace

```c
// Event types
enum gpu_event_type {
    GPU_EVENT_ALLOC = 1,         // GPU memory allocation
    GPU_EVENT_FREE = 2,          // GPU memory free
    GPU_EVENT_KERNEL_START = 3,  // CUDA kernel launch
    GPU_EVENT_KERNEL_END = 4,    // CUDA kernel completion
    GPU_EVENT_PAGE_FAULT = 5,    // GPU page fault
    GPU_EVENT_OOM = 6,           // Out of GPU memory
};

// Event structure (compact for performance)
struct gpu_event {
    __u64 timestamp;             // Event timestamp (bpf_ktime_get_ns())
    __u32 event_type;            // enum gpu_event_type
    __u32 pid;                   // Process ID
    __u32 tid;                   // Thread ID
    __u32 gpu_id;                // GPU device ID
    
    // Event-specific data (union to save space)
    union {
        struct {
            __u64 size;          // Allocation size (bytes)
            __u64 ptr;           // GPU memory address
        } alloc;
        
        struct {
            __u32 grid_dim_x;    // CUDA grid dimensions
            __u32 grid_dim_y;
            __u32 grid_dim_z;
            __u32 block_dim_x;   // CUDA block dimensions
            __u32 block_dim_y;
            __u32 block_dim_z;
            __u64 kernel_ptr;    // Kernel function address
        } kernel;
        
        struct {
            __u64 fault_addr;    // Faulting address
            __u32 fault_type;    // Read/Write
        } fault;
    } data;
};

// Ring buffer (kernel 5.8+, more efficient than perf buffer)
struct {
    __uint(type, BPF_MAP_TYPE_RINGBUF);
    __uint(max_entries, 1 << 24);  // 16MB ring buffer
} gpu_events_ringbuf SEC(".maps");
```

**Why Ring Buffer?**
- ✅ **Lower overhead** than PERF_EVENT_ARRAY
- ✅ **Single shared buffer** (no per-CPU splitting)
- ✅ **Backpressure** handling (drop or block)
- ✅ **Efficient** for high-frequency events

### 1.4 GPU Process Metadata Cache

**Use Case**: Cache process information to avoid repeated lookups

```c
// Key: PID
struct gpu_proc_metadata {
    __u32 pid;
    __u32 uid;                   // User ID
    __u32 gid;                   // Group ID
    char comm[16];               // Process name
    char container_id[64];       // Container ID (if in K8s)
    char pod_name[64];           // Pod name (if in K8s)
    char namespace[64];          // K8s namespace
    __u64 start_time;            // Process start time
};

struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __type(key, __u32);          // PID
    __type(value, struct gpu_proc_metadata);
    __uint(max_entries, 10000);
} gpu_proc_metadata_map SEC(".maps");
```

### 1.5 Configuration Map (Runtime Config)

**Use Case**: Control eBPF behavior from userspace without reloading

```c
struct gpu_config {
    __u8 enable_events;          // Enable event streaming
    __u8 enable_kernel_tracing;  // Trace CUDA kernel execution
    __u8 enable_memory_tracing;  // Trace GPU memory ops
    __u8 _pad;
    
    __u32 sample_rate;           // Sample every Nth event (1 = all)
    __u32 ring_buf_size_kb;      // Ring buffer size hint
    
    __u64 filter_pid;            // Filter by PID (0 = all)
    __u64 filter_gpu_id;         // Filter by GPU (0xff = all)
};

struct {
    __uint(type, BPF_MAP_TYPE_ARRAY);
    __type(key, __u32);          // Index 0
    __type(value, struct gpu_config);
    __uint(max_entries, 1);
} gpu_config_map SEC(".maps");
```

## 2. Hook Points (kprobes/tracepoints)

### 2.1 NVIDIA Driver Hook Points

```c
// Hook: cudaMalloc / cuMemAlloc
SEC("kprobe/nv_mem_alloc")
int trace_gpu_mem_alloc(struct pt_regs *ctx) {
    __u64 size = PT_REGS_PARM1(ctx);
    
    struct gpu_proc_key key = {
        .pid = bpf_get_current_pid_tgid() >> 32,
        .tid = bpf_get_current_pid_tgid() & 0xFFFFFFFF,
        .gpu_id = get_current_gpu_id(),
    };
    
    struct gpu_proc_stats *stats = bpf_map_lookup_elem(&gpu_proc_stats_map, &key);
    if (!stats) {
        // Create new entry
        struct gpu_proc_stats new_stats = {0};
        bpf_get_current_comm(&new_stats.comm, sizeof(new_stats.comm));
        new_stats.first_seen_ts = bpf_ktime_get_ns();
        bpf_map_update_elem(&gpu_proc_stats_map, &key, &new_stats, BPF_NOEXIST);
        stats = bpf_map_lookup_elem(&gpu_proc_stats_map, &key);
    }
    
    if (stats) {
        // Update in kernel (lock-free per-CPU!)
        stats->gpu_mem_allocated += size;
        if (stats->gpu_mem_allocated > stats->gpu_mem_peak) {
            stats->gpu_mem_peak = stats->gpu_mem_allocated;
        }
        stats->last_update_ts = bpf_ktime_get_ns();
        stats->sample_count++;
    }
    
    // Send event to ring buffer (if enabled)
    struct gpu_config *cfg = bpf_map_lookup_elem(&gpu_config_map, &zero);
    if (cfg && cfg->enable_events) {
        struct gpu_event *event = bpf_ringbuf_reserve(&gpu_events_ringbuf, 
                                                       sizeof(*event), 0);
        if (event) {
            event->event_type = GPU_EVENT_ALLOC;
            event->timestamp = bpf_ktime_get_ns();
            event->pid = key.pid;
            event->tid = key.tid;
            event->gpu_id = key.gpu_id;
            event->data.alloc.size = size;
            bpf_ringbuf_submit(event, 0);
        }
    }
    
    return 0;
}

// Hook: cudaFree / cuMemFree
SEC("kprobe/nv_mem_free")
int trace_gpu_mem_free(struct pt_regs *ctx) {
    __u64 size = PT_REGS_PARM1(ctx);
    
    struct gpu_proc_key key = {...};
    struct gpu_proc_stats *stats = bpf_map_lookup_elem(&gpu_proc_stats_map, &key);
    
    if (stats) {
        stats->gpu_mem_allocated -= size;
        stats->gpu_mem_freed += size;
        stats->last_update_ts = bpf_ktime_get_ns();
    }
    
    return 0;
}

// Hook: CUDA kernel launch
SEC("kprobe/nv_kernel_launch")
int trace_cuda_kernel_launch(struct pt_regs *ctx) {
    struct gpu_proc_key key = {...};
    struct gpu_proc_stats *stats = bpf_map_lookup_elem(&gpu_proc_stats_map, &key);
    
    if (stats) {
        stats->cuda_kernel_count++;
        stats->last_update_ts = bpf_ktime_get_ns();
    }
    
    // Send kernel launch event
    struct gpu_event *event = bpf_ringbuf_reserve(&gpu_events_ringbuf, 
                                                   sizeof(*event), 0);
    if (event) {
        event->event_type = GPU_EVENT_KERNEL_START;
        // ... populate kernel dimensions
        bpf_ringbuf_submit(event, 0);
    }
    
    return 0;
}
```

### 2.2 Tracepoint Alternatives

```c
// Alternative: Use tracepoints if available
SEC("tracepoint/nvidia/gpu_mem_alloc")
int trace_gpu_alloc_tp(struct trace_event_raw_gpu_mem_alloc *ctx) {
    // Same logic as kprobe, but using tracepoint data
    __u64 size = ctx->size;
    __u32 gpu_id = ctx->gpu_id;
    // ...
}
```

## 3. Go-Side Map Interaction

### 3.1 Reading Per-CPU Map (Aggregation)

```go
// pkg/gpumon/gpuebpf_linux.go
func (gm *DpGpuMonH) GetProcessGPUStats() map[uint32]*GPUProcessStats {
    results := make(map[uint32]*GPUProcessStats)
    
    numCPUs := runtime.NumCPU()
    
    var key C.struct_gpu_proc_key
    var nextKey C.struct_gpu_proc_key
    
    // Iterate all keys
    for {
        ret := C.bpf_map_get_next_key(C.int(gm.procStatsMapFD),
                                      unsafe.Pointer(&key),
                                      unsafe.Pointer(&nextKey))
        if ret != 0 {
            break
        }
        
        // Allocate per-CPU buffer
        values := make([]C.struct_gpu_proc_stats, numCPUs)
        
        // Read per-CPU values
        C.bpf_map_lookup_elem(C.int(gm.procStatsMapFD),
                              unsafe.Pointer(&nextKey),
                              unsafe.Pointer(&values[0]))
        
        // Aggregate across CPUs
        var aggregated GPUProcessStats
        for i := 0; i < numCPUs; i++ {
            aggregated.MemAllocated += uint64(values[i].gpu_mem_allocated)
            aggregated.MemFreed += uint64(values[i].gpu_mem_freed)
            aggregated.KernelCount += uint64(values[i].cuda_kernel_count)
            // Take max for peak
            if uint64(values[i].gpu_mem_peak) > aggregated.MemPeak {
                aggregated.MemPeak = uint64(values[i].gpu_mem_peak)
            }
        }
        
        results[uint32(nextKey.pid)] = &aggregated
        key = nextKey
    }
    
    return results
}
```

### 3.2 Ring Buffer Consumer

```go
// pkg/gpumon/gpuebpf_linux.go
func (gm *DpGpuMonH) StartEventConsumer() {
    // Open ring buffer
    rb, err := ringbuf.NewReader(gm.ringBufMapFD)
    if err != nil {
        panic(err)
    }
    defer rb.Close()
    
    go func() {
        for {
            record, err := rb.Read()
            if err != nil {
                continue
            }
            
            // Parse event
            var event C.struct_gpu_event
            if err := binary.Read(bytes.NewReader(record.RawSample),
                                  binary.LittleEndian, &event); err != nil {
                continue
            }
            
            // Process event
            gm.handleGPUEvent(&event)
        }
    }()
}

func (gm *DpGpuMonH) handleGPUEvent(event *C.struct_gpu_event) {
    switch event.event_type {
    case C.GPU_EVENT_ALLOC:
        tk.LogIt(tk.LogDebug, "GPU alloc: pid=%d size=%d",
                 event.pid, event.data.alloc.size)
        // Update Prometheus metrics, send to OTLP, etc.
        
    case C.GPU_EVENT_KERNEL_START:
        tk.LogIt(tk.LogDebug, "CUDA kernel: pid=%d grid=(%d,%d,%d)",
                 event.pid, event.data.kernel.grid_dim_x, ...)
        // Track kernel execution
    }
}
```

## 4. Performance Characteristics

### 4.1 Map Access Patterns

| Map | Type | Access Pattern | Overhead |
|-----|------|----------------|----------|
| `gpu_proc_stats_map` | PERCPU_HASH | Write-heavy (eBPF), Read occasionally (Go) | **Minimal** (lock-free) |
| `gpu_device_stats_map` | PERCPU_ARRAY | Write-heavy (eBPF), Read occasionally (Go) | **Minimal** (no locks, direct index) |
| `gpu_events_ringbuf` | RINGBUF | Write-heavy (eBPF), Stream read (Go) | **Low** (efficient ring buffer) |
| `gpu_proc_metadata_map` | HASH | Read-heavy (eBPF), Write rare (Go) | **Low** (cached lookups) |
| `gpu_config_map` | ARRAY | Read-heavy (eBPF), Write rare (Go) | **Minimal** (single entry, cached) |

### 4.2 Estimated Performance

**Assumptions**:
- 1000 GPU processes active
- 100,000 CUDA kernel launches/sec
- 10,000 GPU memory operations/sec

**Per-CPU Hash Map Updates**:
- Cost: ~100-200ns per update (no locks!)
- Throughput: ~5-10M updates/sec per CPU core

**Ring Buffer Events**:
- With 1% sampling: 1,000 events/sec
- Ring buffer overhead: ~500ns per event
- Go consumer: Can handle 100K+ events/sec

**Total eBPF Overhead**: < 5% CPU on busy GPU node

## 5. Comparison: eBPF vs Pure NVML

| Metric | eBPF | NVML | Winner |
|--------|------|------|--------|
| **Per-process memory** | ✅ Real-time, exact | ❌ Not available | **eBPF** |
| **CUDA kernel count** | ✅ Real-time | ❌ Not available | **eBPF** |
| **GPU utilization** | ⚠️ Estimated | ✅ Exact (from hw) | **Hybrid** |
| **Temperature** | ❌ Not available | ✅ Direct hw access | **NVML** |
| **Power consumption** | ❌ Not available | ✅ Direct hw access | **NVML** |
| **Memory bandwidth** | ❌ Not available | ✅ Perf counters | **NVML** |
| **Overhead** | < 5% CPU | < 1% CPU | **NVML** |
| **Latency** | Real-time (ns) | Polling (ms) | **eBPF** |

**Conclusion**: **Hybrid approach** - eBPF for process-level metrics, NVML for device-level metrics.

## 6. bpftime eBPF Maps (External Data Source)

**Important**: bpftime runs as a **separate process** and pins its own eBPF maps. GPU agent reads these maps via standard BPF syscalls, just like reading kernel eBPF maps.

### 6.1 bpftime Map Locations

```bash
/sys/fs/bpf/
├── gpu_proc_stats_map          # Kernel eBPF (managed by GPU agent)
├── gpu_device_stats_map        # Kernel eBPF (managed by GPU agent)
├── request_correlation_map     # Kernel eBPF (managed by GPU agent)
└── bpftime/                    # bpftime maps (managed by bpftime)
    ├── gpu_warp_metrics_map    # Per-warp GPU-internal metrics
    ├── gpu_kernel_timing_map   # Kernel execution timing
    └── gpu_events_ringbuf      # GPU-internal events
```

### 6.2 bpftime Map Structures (Read-Only from GPU Agent)

```c
// These maps are created and populated by bpftime
// GPU agent reads them as external data sources

// Key: Warp identifier
struct bpftime_warp_key {
    __u32 pid;           // Host process ID
    __u32 gpu_id;        // GPU device ID
    __u32 kernel_id;     // Kernel launch ID
    __u32 warp_id;       // Warp ID within kernel
};

// Value: GPU-internal warp metrics
struct bpftime_warp_metrics {
    __u64 active_cycles;         // Cycles warp was active
    __u64 stall_cycles;          // Cycles stalled on memory
    __u64 branch_divergence;     // Branch divergence events
    __u32 active_threads;        // Active threads in warp
    __u32 sm_id;                 // SM (streaming multiprocessor) ID
    __u64 memory_transactions;   // Memory transactions
    __u64 shared_memory_conflicts; // Shared memory bank conflicts
};

// Map definition (in bpftime, not GPU agent)
struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __type(key, struct bpftime_warp_key);
    __type(value, struct bpftime_warp_metrics);
    __uint(max_entries, 100000);
} gpu_warp_metrics_map SEC(".maps");
```

### 6.3 GPU Agent Reading bpftime Maps

```go
// pkg/gpumon/bpftime_reader.go
type BpftimeReader struct {
    enabled       bool
    warpMetricsMapFD  int
    kernelTimingMapFD int
    eventsRingbufFD   int
}

func (br *BpftimeReader) Init() error {
    // Check if bpftime is running
    _, err := os.Stat("/sys/fs/bpf/bpftime/")
    if err != nil {
        br.enabled = false
        return nil  // Not an error, just unavailable
    }
    
    // Open bpftime maps (read-only)
    br.warpMetricsMapFD, err = bpf.ObjGet("/sys/fs/bpf/bpftime/gpu_warp_metrics_map")
    if err != nil {
        br.enabled = false
        return nil  // Graceful degradation
    }
    
    br.enabled = true
    return nil
}

func (br *BpftimeReader) GetWarpMetrics(pid uint32) (*WarpMetrics, error) {
    if !br.enabled {
        return nil, nil  // Return nil, not error
    }
    
    var key C.struct_bpftime_warp_key
    key.pid = C.__u32(pid)
    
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
    }, nil
}
```

### 6.4 Aggregated Metrics Collection

```go
// pkg/gpumon/collector.go
type Collector struct {
    kerneleBPF    *KerneleBPFReader  // Source 1: Kernel eBPF
    bpftime       *BpftimeReader     // Source 2: bpftime maps
    nvml          *NVMLClient        // Source 3: NVML
}

func (c *Collector) CollectMetrics() *GPUMetrics {
    // Read from all 3 sources
    kernelStats := c.kerneleBPF.GetProcessStats()
    bpftimeStats := c.bpftime.GetWarpMetrics(pid)  // May be nil
    nvmlStats := c.nvml.GetDeviceStats()
    
    // Merge into unified structure
    return &GPUMetrics{
        // From kernel eBPF (always available)
        PID:               pid,
        MemoryAllocated:   kernelStats.MemAllocated,
        KernelLaunchCount: kernelStats.KernelCount,
        
        // From NVML (always available)
        Temperature:       nvmlStats.Temperature,
        PowerUsage:        nvmlStats.Power,
        
        // From bpftime (optional)
        WarpUtilization:   bpftimeStats.GetOrDefault(0.0),
        MemoryStallPct:    bpftimeStats.GetOrDefault(0.0),
        SMOccupancy:       bpftimeStats.GetOrDefault(0.0),
    }
}
```

**Key Design Decisions**:
- ✅ **Graceful degradation**: If bpftime unavailable, return nil (not error)
- ✅ **Read-only**: GPU agent never writes to bpftime maps
- ✅ **Standard BPF API**: Use same `bpf_map_lookup_elem()` for both sources
- ✅ **Independent lifecycle**: bpftime can restart without affecting GPU agent

## 7. Map Size Tuning

```c
// Tunable via config (or #define)
#define GPU_MAX_PROCESSES   10000  // Max concurrent GPU processes
#define GPU_MAX_DEVICES     16     // Max GPUs per node
#define GPU_RINGBUF_SIZE    (1 << 24)  // 16MB ring buffer
```

**Memory Usage (Kernel eBPF only)**:
- `gpu_proc_stats_map`: 10K entries × 160 bytes × 64 CPUs = ~100MB
- `gpu_device_stats_map`: 16 entries × 64 bytes × 64 CPUs = ~64KB
- `gpu_events_ringbuf`: 16MB (fixed)
- **Total**: ~120MB per node

**Additional Memory (if bpftime enabled)**:
- `gpu_warp_metrics_map`: ~200MB (managed by bpftime)
- `gpu_kernel_timing_map`: ~50MB (managed by bpftime)
- **Total with bpftime**: ~370MB per node

For production: Tune based on node GPU count and process density.
