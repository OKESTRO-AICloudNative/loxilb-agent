# Phase 1: CPU-Side CUDA Runtime API Tracing Implementation Design

**Document Version:** 1.0  
**Last Updated:** 2026-01-27  
**Status:** Design Phase  
**Prerequisite:** Read [00_IMPLEMENTATION_OVERVIEW.md](./00_IMPLEMENTATION_OVERVIEW.md)

---

## 🎯 Phase 1 Objectives

Implement comprehensive **CPU-side CUDA Runtime API tracing** using standard eBPF uprobes on `libcudart.so`. This provides the foundation layer for:

1. ✅ Memory allocation/deallocation tracking (leak detection)
2. ✅ Data transfer monitoring (bandwidth utilization)
3. ✅ Kernel launch parameter capture
4. ✅ Synchronization operation timing (blocking analysis)
5. ✅ Multi-device context tracking

**Value Proposition:** 80% of production GPU observability needs with standard eBPF (no bpftime required for this layer).

---

## 📐 Architecture: CPU-Side Tracing Layer

```
┌─────────────────────────────────────────────────────────────────────────────┐
│                         APPLICATION PROCESS                                 │
│                                                                             │
│  ┌─────────────────────────────────────────────────────────────────────┐    │
│  │  User Code (Python/C++)                                             │    │
│  │    torch.cuda.empty(...)                                            │    │
│  │    model.forward(input)                                             │    │
│  └──────────────────────────┬──────────────────────────────────────────┘    │
│                             │                                               │
│                             ▼                                               │
│  ┌─────────────────────────────────────────────────────────────────────┐    │
│  │  libcudart.so.12 (CUDA Runtime Library)                             │    │
│  │                                                                     │    │
│  │  ◄── uprobe/uretprobe   ──┐                                         │    │
│  │                           │                                         │    │
│  │  cudaMalloc() ────────────┼─► [BPF ENTRY HOOK]                      │    │
│  │  cudaFree() ──────────────┼─► [BPF ENTRY HOOK]                      │    │
│  │  cudaMemcpy() ────────────┼─► [BPF ENTRY+EXIT HOOKS]                │    │
│  │  cudaLaunchKernel() ──────┼─► [BPF ENTRY HOOK]                      │    │
│  │  cudaDeviceSynchronize() ─┼─► [BPF ENTRY+EXIT HOOKS]                │    │
│  │                           │                                         │    │
│  └───────────────────────────┼─────────────────────────────────────────┘    │
└──────────────────────────────┼──────────────────────────────────────────────┘
                               │
                               │ BPF Uprobes
                               ▼
┌─────────────────────────────────────────────────────────────────────────────┐
│                        KERNEL SPACE (eBPF)                                  │
│                                                                             │
│  ┌─────────────────────────────────────────────────────────────────────┐    │
│  │  cuda_runtime_trace.bpf.c (New File)                                │    │
│  │                                                                     │    │
│  │  SEC("uprobe/cudaMalloc")                                           │    │
│  │  int trace_cuda_malloc_entry(struct pt_regs *ctx) {                 │    │
│  │      void **devPtr = (void **)PT_REGS_PARM1(ctx);                   │    │
│  │      size_t size = PT_REGS_PARM2(ctx);                              │    │
│  │      // Create event, store correlation_id                          │    │
│  │  }                                                                  │    │
│  │                                                                     │    │
│  │  SEC("uretprobe/cudaMalloc")                                        │    │
│  │  int trace_cuda_malloc_exit(struct pt_regs *ctx) {                  │    │
│  │      cudaError_t ret = PT_REGS_RC(ctx);                             │    │
│  │      // Record allocation in mem_alloc_map                          │    │
│  │      // Emit event to ring buffer                                   │    │
│  │  }                                                                  │    │
│  │                                                                     │    │
│  │  [Similar probes for all Tier 1 CUDA functions]                     │    │
│  └──────────────────────────┬──────────────────────────────────────────┘    │
│                             │                                               │
│                             ▼                                               │
│  ┌─────────────────────────────────────────────────────────────────────┐    │
│  │  BPF Maps                                                           │    │
│  │  • mem_alloc_map: Track active allocations (leak detection)         │    │
│  │  • correlation_map: Link API call → kernel execution                │    │
│  │  • device_context_map: Per-thread current device_id                 │    │
│  │  • sync_start_ts: Synchronization operation start times             │    │
│  └──────────────────────────┬──────────────────────────────────────────┘    │
│                             │                                               │
│                             ▼                                               │
│  ┌─────────────────────────────────────────────────────────────────────┐    │
│  │  BPF Ring Buffer (16MB)                                             │    │
│  │  • Unified gpu_trace_event structure                                │    │
│  │  • Shared with GPU-internal events (Phase 2)                        │    │
│  └─────────────────────────────────────────────────────────────────────┘    │
└────────────────────────────┬────────────────────────────────────────────────┘
                             │
                             │ Ring buffer read
                             ▼
┌─────────────────────────────────────────────────────────────────────────────┐
│                        USER SPACE (New Components)                          │
│                                                                             │
│  ┌─────────────────────────────────────────────────────────────────────┐    │
│  │  gpu_runtime_monitor.c (New File)                                   │    │
│  │  • Load cuda_runtime_trace.bpf.o                                    │    │
│  │  • Auto-discover libcudart.so path                                  │    │
│  │  • Attach uprobes to CUDA functions                                 │    │
│  │  • Process ring buffer events                                       │    │
│  │  • Detect memory leaks (unmatched alloc/free)                       │    │
│  │  • Calculate bandwidth from memcpy events                           │    │
│  │  • Publish to shared memory (existing gpu_events_pubsub)            │    │
│  └─────────────────────────────────────────────────────────────────────┘    │
└─────────────────────────────────────────────────────────────────────────────┘
```

---

## 🎣 CUDA Functions to Hook (Tier 1 - Critical)

### Memory Management Operations

| Function | Hook Type | Key Data to Capture | Purpose |
|----------|-----------|---------------------|---------|
| `cudaMalloc` | Entry + Exit | `size`, `devPtr`, `error` | Allocation tracking, leak detection |
| `cudaFree` | Entry | `devPtr` | Match with allocation, detect double-free |
| `cudaMallocAsync` | Entry + Exit | `size`, `stream`, `devPtr`, `error` | Async allocation tracking |
| `cudaFreeAsync` | Entry | `devPtr`, `stream` | Async deallocation |
| `cudaMallocHost` | Entry + Exit | `size`, `ptr`, `error` | Host pinned memory |
| `cudaFreeHost` | Entry | `ptr` | Host memory deallocation |
| `cudaMemGetInfo` | Exit | `free`, `total` | Memory pressure monitoring |

#### Implementation Example: cudaMalloc

```c
// cuda_runtime_trace.bpf.c

/* Temporary storage for entry → exit correlation */
struct malloc_ctx {
    u64 size;
    u64 timestamp_ns;
    u32 pid;
    u32 tid;
};

struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, 10240);
    __type(key, u64); // tid
    __type(value, struct malloc_ctx);
} malloc_pending SEC(".maps");

/* Storage for active allocations (leak detection) */
struct mem_alloc_info {
    u64 size;
    u64 timestamp;
    u32 pid;
    u64 correlation_id;
    u32 device_id;
};

struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, 10240);
    __type(key, u64); // ptr address
    __type(value, struct mem_alloc_info);
} mem_alloc_map SEC(".maps");

SEC("uprobe/cudaMalloc")
int trace_cuda_malloc_entry(struct pt_regs *ctx)
{
    u64 tid = bpf_get_current_pid_tgid();
    
    struct malloc_ctx mctx = {};
    mctx.size = (u64)PT_REGS_PARM2(ctx); // size_t size
    mctx.timestamp_ns = bpf_ktime_get_ns();
    mctx.pid = tid >> 32;
    mctx.tid = tid & 0xFFFFFFFF;
    
    bpf_map_update_elem(&malloc_pending, &tid, &mctx, BPF_ANY);
    
    return 0;
}

SEC("uretprobe/cudaMalloc")
int trace_cuda_malloc_exit(struct pt_regs *ctx)
{
    u64 tid = bpf_get_current_pid_tgid();
    struct malloc_ctx *mctx = bpf_map_lookup_elem(&malloc_pending, &tid);
    
    if (!mctx) {
        return 0; // Entry hook didn't fire
    }
    
    cudaError_t ret = (cudaError_t)PT_REGS_RC(ctx);
    
    // Read devPtr from first parameter (passed by reference)
    void **devPtr_addr = (void **)PT_REGS_PARM1(ctx);
    u64 devPtr = 0;
    bpf_probe_read_user(&devPtr, sizeof(devPtr), devPtr_addr);
    
    if (ret == 0 && devPtr != 0) { // cudaSuccess
        // Track allocation
        struct mem_alloc_info info = {};
        info.size = mctx->size;
        info.timestamp = mctx->timestamp_ns;
        info.pid = mctx->pid;
        info.correlation_id = (mctx->pid << 32) | (mctx->timestamp_ns & 0xFFFFFFFF);
        info.device_id = get_current_device(mctx->tid); // Helper function
        
        bpf_map_update_elem(&mem_alloc_map, &devPtr, &info, BPF_ANY);
        
        // Emit event to ring buffer
        struct gpu_trace_event *evt = bpf_ringbuf_reserve(&events, sizeof(*evt), 0);
        if (evt) {
            evt->timestamp_ns = bpf_ktime_get_ns();
            evt->event_type = GPU_EVENT_MALLOC;
            evt->pid = mctx->pid;
            evt->tid = mctx->tid;
            evt->device_id = info.device_id;
            evt->error_code = ret;
            evt->data.memory.ptr = devPtr;
            evt->data.memory.size = mctx->size;
            evt->data.memory.stream = 0; // Sync operation
            
            bpf_ringbuf_submit(evt, 0);
        }
    }
    
    bpf_map_delete_elem(&malloc_pending, &tid);
    return 0;
}
```

---

### Data Transfer Operations

| Function | Hook Type | Key Data to Capture | Purpose |
|----------|-----------|---------------------|---------|
| `cudaMemcpy` | Entry + Exit | `dst`, `src`, `count`, `kind` | Bandwidth calc, H2D/D2H ratio |
| `cudaMemcpyAsync` | Entry + Exit | `dst`, `src`, `count`, `kind`, `stream` | Async transfer tracking |
| `cudaMemset` | Entry + Exit | `devPtr`, `count` | Memory init patterns |
| `cudaMemsetAsync` | Entry + Exit | `devPtr`, `count`, `stream` | Async memset |

#### Bandwidth Calculation Logic

```c
// Userspace processing (gpu_runtime_monitor.c)

void process_memcpy_event(struct gpu_trace_event *evt)
{
    if (evt->event_type != GPU_EVENT_MEMCPY)
        return;
    
    u64 duration_ns = evt->data.memcpy.duration_ns;
    u64 bytes = evt->data.memcpy.count;
    
    // Calculate bandwidth: GB/s
    double bandwidth_gbps = (double)bytes / (double)duration_ns; // GB/s
    
    // Update metrics
    update_prometheus_metric("gpu_memcpy_bandwidth_bytes_per_second",
                            bandwidth_gbps * 1e9,
                            evt->device_id,
                            memcpy_kind_str(evt->data.memcpy.kind));
    
    // Detect bottlenecks
    if (bandwidth_gbps < expected_bandwidth(evt->device_id) * 0.5) {
        log_warning("Low bandwidth detected: %.2f GB/s (expected >%.2f)",
                   bandwidth_gbps, expected_bandwidth(evt->device_id));
    }
}
```

---

### Kernel Launch Operations

| Function | Hook Type | Key Data to Capture | Purpose |
|----------|-----------|---------------------|---------|
| `cudaLaunchKernel` | Entry | `func`, `gridDim`, `blockDim`, `sharedMem`, `stream` | Correlation with GPU execution |

#### Correlation ID Generation

```c
SEC("uprobe/cudaLaunchKernel")
int trace_cuda_launch_kernel_entry(struct pt_regs *ctx)
{
    u64 pid_tgid = bpf_get_current_pid_tgid();
    u32 pid = pid_tgid >> 32;
    u64 timestamp_ns = bpf_ktime_get_ns();
    
    // Generate unique correlation ID
    u64 correlation_id = (pid << 32) | (timestamp_ns & 0xFFFFFFFF);
    
    // Get kernel function pointer
    void *func = (void *)PT_REGS_PARM1(ctx);
    
    // Store correlation for Phase 2 GPU-side lookup
    struct kernel_launch_info info = {};
    info.func_ptr = (u64)func;
    info.timestamp_ns = timestamp_ns;
    info.pid = pid;
    bpf_map_update_elem(&correlation_map, &correlation_id, &info, BPF_ANY);
    
    // Emit launch event
    struct gpu_trace_event *evt = bpf_ringbuf_reserve(&events, sizeof(*evt), 0);
    if (evt) {
        evt->event_type = GPU_EVENT_KERNEL_LAUNCH;
        evt->correlation_id = correlation_id;
        evt->data.kernel.func_ptr = (u64)func;
        // Read grid/block dimensions from struct dim3 parameters
        // PT_REGS_PARM2/3/4 ...
        bpf_ringbuf_submit(evt, 0);
    }
    
    return 0;
}
```

---

### Synchronization Operations

| Function | Hook Type | Key Data to Capture | Purpose |
|----------|-----------|---------------------|---------|
| `cudaDeviceSynchronize` | Entry + Exit | `duration_ns`, `device_id` | Total blocking time |
| `cudaStreamSynchronize` | Entry + Exit | `stream`, `duration_ns` | Per-stream blocking |
| `cudaEventSynchronize` | Entry + Exit | `event`, `duration_ns` | Event-based sync |

#### Blocking Time Measurement

```c
SEC("uprobe/cudaDeviceSynchronize")
int trace_cuda_device_sync_entry(struct pt_regs *ctx)
{
    u64 tid = bpf_get_current_pid_tgid();
    u64 ts = bpf_ktime_get_ns();
    
    bpf_map_update_elem(&sync_start_ts, &tid, &ts, BPF_ANY);
    return 0;
}

SEC("uretprobe/cudaDeviceSynchronize")
int trace_cuda_device_sync_exit(struct pt_regs *ctx)
{
    u64 tid = bpf_get_current_pid_tgid();
    u64 *start_ts = bpf_map_lookup_elem(&sync_start_ts, &tid);
    
    if (!start_ts)
        return 0;
    
    u64 duration_ns = bpf_ktime_get_ns() - *start_ts;
    
    // Emit sync event
    struct gpu_trace_event *evt = bpf_ringbuf_reserve(&events, sizeof(*evt), 0);
    if (evt) {
        evt->event_type = GPU_EVENT_DEVICE_SYNC;
        evt->timestamp_ns = bpf_ktime_get_ns();
        evt->pid = tid >> 32;
        evt->tid = tid & 0xFFFFFFFF;
        evt->device_id = get_current_device(evt->tid);
        evt->data.sync.duration_ns = duration_ns;
        
        bpf_ringbuf_submit(evt, 0);
    }
    
    bpf_map_delete_elem(&sync_start_ts, &tid);
    return 0;
}
```

---

## 🗂️ BPF Maps Design

### mem_alloc_map (Leak Detection)

**Purpose:** Track all active GPU memory allocations

```c
struct mem_alloc_info {
    u64 size;           // Allocation size in bytes
    u64 timestamp;      // When allocated (for age tracking)
    u32 pid;            // Process that allocated
    u64 correlation_id; // Link to kernel that uses this memory
    u32 device_id;      // Which GPU device
    u8  is_async;       // cudaMallocAsync flag
    u8  is_host;        // cudaMallocHost flag
};

// Map: key=ptr_address, value=mem_alloc_info
struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, 10240);
    __type(key, u64);
    __type(value, struct mem_alloc_info);
} mem_alloc_map SEC(".maps");
```

**Leak Detection Logic (Userspace):**
```c
// Periodically scan mem_alloc_map for stale allocations
void detect_memory_leaks(void)
{
    u64 now = time_ns();
    u64 threshold = 60 * 1e9; // 60 seconds
    
    for_each_entry_in_map(mem_alloc_map) {
        if (now - entry->timestamp > threshold) {
            log_leak("Memory leak detected: ptr=0x%lx size=%lu age=%lus pid=%u",
                    entry_key, entry->size, 
                    (now - entry->timestamp) / 1e9, entry->pid);
        }
    }
}
```

---

### correlation_map (API↔Kernel Linkage)

**Purpose:** Link CPU `cudaLaunchKernel` calls with GPU kernel execution (Phase 2)

```c
struct kernel_launch_info {
    u64 func_ptr;      // Kernel function pointer
    u64 timestamp_ns;  // CPU-side launch timestamp
    u32 pid;
    u32 grid_xyz[3];   // Launch configuration
    u32 block_xyz[3];
    u64 stream;
};

struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, 1024);
    __type(key, u64);   // correlation_id
    __type(value, struct kernel_launch_info);
} correlation_map SEC(".maps");
```

---

### device_context_map (Multi-GPU Support)

**Purpose:** Track current device per-thread

```c
struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, 4096);
    __type(key, u32);   // tid
    __type(value, u32); // current_device_id
} device_context_map SEC(".maps");

// Update on cudaSetDevice()
SEC("uprobe/cudaSetDevice")
int trace_cuda_set_device(struct pt_regs *ctx)
{
    u32 tid = bpf_get_current_pid_tgid() & 0xFFFFFFFF;
    u32 device = (u32)PT_REGS_PARM1(ctx);
    
    bpf_map_update_elem(&device_context_map, &tid, &device, BPF_ANY);
    return 0;
}

// Helper function used by all probes
static inline u32 get_current_device(u32 tid)
{
    u32 *device = bpf_map_lookup_elem(&device_context_map, &tid);
    return device ? *device : 0; // Default device 0
}
```

---

## 📦 Unified Event Structure

**Location:** `gpu-ebpf/headers/gpu_trace_events.h` (new file)

```c
#ifndef __GPU_TRACE_EVENTS_H
#define __GPU_TRACE_EVENTS_H

#include <linux/types.h>

/* Event types (both CPU-side and GPU-side) */
enum gpu_event_type {
    // CPU-side CUDA Runtime API events (Phase 1)
    GPU_EVENT_MALLOC = 1,
    GPU_EVENT_FREE = 2,
    GPU_EVENT_MALLOC_ASYNC = 3,
    GPU_EVENT_FREE_ASYNC = 4,
    GPU_EVENT_MALLOC_HOST = 5,
    GPU_EVENT_FREE_HOST = 6,
    GPU_EVENT_MEMCPY = 10,
    GPU_EVENT_MEMCPY_ASYNC = 11,
    GPU_EVENT_MEMSET = 12,
    GPU_EVENT_MEMSET_ASYNC = 13,
    GPU_EVENT_KERNEL_LAUNCH = 20,
    GPU_EVENT_DEVICE_SYNC = 30,
    GPU_EVENT_STREAM_SYNC = 31,
    GPU_EVENT_EVENT_SYNC = 32,
    
    // GPU-side kernel execution events (Phase 2)
    GPU_EVENT_KERNEL_ENTRY = 100,
    GPU_EVENT_KERNEL_EXIT = 101,
    GPU_EVENT_WARP_DIVERGENCE = 102,
};

/* cudaMemcpyKind enum values */
enum cuda_memcpy_kind {
    CUDA_MEMCPY_H2H = 0, // Host to Host
    CUDA_MEMCPY_H2D = 1, // Host to Device
    CUDA_MEMCPY_D2H = 2, // Device to Host
    CUDA_MEMCPY_D2D = 3, // Device to Device
};

/* Unified event structure (max 256 bytes for ring buffer efficiency) */
struct gpu_trace_event {
    u64 timestamp_ns;      // bpf_ktime_get_ns() or bpf_get_globaltimer()
    u32 event_type;        // enum gpu_event_type
    u32 pid;
    u32 tid;
    u32 device_id;
    s32 error_code;        // cudaError_t return value (-1 for N/A)
    u64 correlation_id;    // Links API call → kernel execution
    
    union {
        // Memory operations
        struct {
            u64 ptr;       // Device pointer
            u64 size;      // Allocation size
            u64 stream;    // For async operations
        } memory;
        
        // Transfer operations
        struct {
            u64 dst;
            u64 src;
            u64 count;     // Bytes transferred
            u32 kind;      // enum cuda_memcpy_kind
            u64 stream;
            u64 duration_ns; // Filled at exit probe
        } memcpy;
        
        // Kernel launch
        struct {
            u64 func_ptr;  // Kernel function pointer
            u32 grid_xyz[3];
            u32 block_xyz[3];
            u32 shared_mem;
            u64 stream;
        } kernel;
        
        // Synchronization
        struct {
            u64 stream;    // 0 for device sync
            u64 event;     // For event sync
            u64 duration_ns;
        } sync;
        
        // GPU kernel execution (Phase 2)
        struct {
            u64 block_idx[3];
            u64 thread_idx[3];
            u64 duration_cycles; // GPU cycles
        } gpu_kernel;
    } data;
};

#endif /* __GPU_TRACE_EVENTS_H */
```

---

## 🔍 Library Auto-Discovery

**Challenge:** `libcudart.so` location varies across systems

**Solution:** Multi-strategy discovery in `gpu_runtime_monitor.c`

```c
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

/* Strategy 1: Check /proc/<pid>/maps */
char* find_libcudart_in_proc_maps(pid_t pid)
{
    char path[256];
    snprintf(path, sizeof(path), "/proc/%d/maps", pid);
    
    FILE *f = fopen(path, "r");
    if (!f) return NULL;
    
    char line[1024];
    while (fgets(line, sizeof(line), f)) {
        if (strstr(line, "libcudart.so")) {
            // Parse: 7f1234000-7f1235000 r-xp ... /path/to/libcudart.so.12
            char *path_start = strrchr(line, ' ');
            if (path_start) {
                path_start++; // Skip space
                char *newline = strchr(path_start, '\n');
                if (newline) *newline = '\0';
                
                fclose(f);
                return strdup(path_start);
            }
        }
    }
    
    fclose(f);
    return NULL;
}

/* Strategy 2: Standard paths */
const char* standard_libcudart_paths[] = {
    "/usr/local/cuda/lib64/libcudart.so.12",
    "/usr/local/cuda/lib64/libcudart.so",
    "/usr/lib/x86_64-linux-gnu/libcudart.so.12",
    "/usr/lib/x86_64-linux-gnu/libcudart.so",
    NULL
};

char* find_libcudart_standard_paths(void)
{
    for (int i = 0; standard_libcudart_paths[i]; i++) {
        if (access(standard_libcudart_paths[i], F_OK) == 0) {
            return strdup(standard_libcudart_paths[i]);
        }
    }
    return NULL;
}

/* Strategy 3: LD_LIBRARY_PATH */
char* find_libcudart_ld_path(void)
{
    const char *ld_path = getenv("LD_LIBRARY_PATH");
    if (!ld_path) return NULL;
    
    char *ld_copy = strdup(ld_path);
    char *dir = strtok(ld_copy, ":");
    
    while (dir) {
        char fullpath[1024];
        snprintf(fullpath, sizeof(fullpath), "%s/libcudart.so", dir);
        
        if (access(fullpath, F_OK) == 0) {
            free(ld_copy);
            return strdup(fullpath);
        }
        
        dir = strtok(NULL, ":");
    }
    
    free(ld_copy);
    return NULL;
}

/* Main discovery function */
char* auto_discover_libcudart(pid_t target_pid)
{
    char *path = NULL;
    
    // Try in order of reliability
    if (!path && target_pid > 0) {
        path = find_libcudart_in_proc_maps(target_pid);
        if (path) info("Found libcudart via /proc/%d/maps: %s\n", target_pid, path);
    }
    
    if (!path) {
        path = find_libcudart_ld_path();
        if (path) info("Found libcudart via LD_LIBRARY_PATH: %s\n", path);
    }
    
    if (!path) {
        path = find_libcudart_standard_paths();
        if (path) info("Found libcudart in standard path: %s\n", path);
    }
    
    if (!path) {
        warn("Could not auto-discover libcudart.so path\n");
    }
    
    return path;
}
```

---

## 🚀 Implementation Tasks Breakdown

### Task 1: Create BPF Program Skeleton
**File:** `gpu-ebpf/programs/cuda_runtime_trace.bpf.c`

- [ ] Define all BPF maps (mem_alloc_map, correlation_map, etc.)
- [ ] Define ring buffer for events
- [ ] Implement helper functions (get_current_device, etc.)
- [ ] Add GPL license and includes

**Estimated Time:** 2 days

---

### Task 2: Implement Memory Operation Probes
**File:** `gpu-ebpf/programs/cuda_runtime_trace.bpf.c`

- [ ] cudaMalloc entry/exit probes
- [ ] cudaFree entry probe
- [ ] cudaMallocAsync entry/exit probes
- [ ] cudaFreeAsync entry probe
- [ ] cudaMallocHost entry/exit probes
- [ ] cudaFreeHost entry probe
- [ ] cudaMemGetInfo exit probe

**Estimated Time:** 3 days

---

### Task 3: Implement Transfer Operation Probes
**File:** `gpu-ebpf/programs/cuda_runtime_trace.bpf.c`

- [ ] cudaMemcpy entry/exit probes
- [ ] cudaMemcpyAsync entry/exit probes
- [ ] cudaMemset entry/exit probes
- [ ] cudaMemsetAsync entry/exit probes

**Estimated Time:** 2 days

---

### Task 4: Implement Kernel Launch Probes
**File:** `gpu-ebpf/programs/cuda_runtime_trace.bpf.c`

- [ ] cudaLaunchKernel entry probe
- [ ] Correlation ID generation
- [ ] Grid/block dimension extraction

**Estimated Time:** 2 days

---

### Task 5: Implement Synchronization Probes
**File:** `gpu-ebpf/programs/cuda_runtime_trace.bpf.c`

- [ ] cudaDeviceSynchronize entry/exit probes
- [ ] cudaStreamSynchronize entry/exit probes
- [ ] cudaEventSynchronize entry/exit probes

**Estimated Time:** 2 days

---

### Task 6: Create Userspace Monitor
**File:** `gpu-ebpf/userspace/gpu_runtime_monitor.c`

- [ ] Library auto-discovery implementation
- [ ] BPF program loading and uprobe attachment
- [ ] Ring buffer event processing loop
- [ ] Memory leak detection logic
- [ ] Bandwidth calculation logic
- [ ] Integration with existing gpu_events_pubsub

**Estimated Time:** 4 days

---

### Task 7: Testing & Validation
**Files:** `test-workloads/*.cu`, `test-workloads/test_scenarios.sh`

- [ ] Create memory leak test case
- [ ] Create bandwidth measurement test case
- [ ] Create multi-GPU test case
- [ ] Validate against nvidia-smi metrics
- [ ] Performance overhead measurement

**Estimated Time:** 3 days

---

### Task 8: Documentation
**Files:** `docs/`, `README.md` updates

- [ ] Usage guide for new monitor
- [ ] Configuration options
- [ ] Troubleshooting section
- [ ] Example output interpretation

**Estimated Time:** 2 days

---

## 📊 Success Metrics

### Functional Requirements
- ✅ Detect 100% of intentional memory leaks in test workloads
- ✅ Capture all CUDA API calls with correlation IDs
- ✅ Calculate bandwidth within 5% of nvidia-smi measurements
- ✅ Track multi-GPU workloads correctly (device context switching)

### Performance Requirements
- ✅ <5% CPU overhead during vLLM inference workload
- ✅ <10ms P99 latency for event processing
- ✅ <50MB memory footprint for 1000+ tracked allocations
- ✅ Ring buffer never fills up during normal operation (monitor drops)

### Reliability Requirements
- ✅ No crashes during 24-hour stress test
- ✅ Graceful handling of CUDA errors (don't crash on cudaMalloc failures)
- ✅ Proper cleanup on SIGINT/SIGTERM

---

## 🔗 Integration Points

### With Existing Components

1. **gpu_events_pubsub (Shared Memory)**
   - Extend `gpu_event_t` structure to include CPU-side events
   - Publish memory leak alerts
   - Publish bandwidth warnings

2. **GPU Device Monitor (Phase 0)**
   - Co-exist with GPU-internal tracing (gpu_device_monitor.bpf.c)
   - Share event types and correlation IDs

3. **Go Integration (pkg/gpumon/)**
   - Extend `gpuebpf_linux.go` to launch new monitor
   - Update gRPC schema for new metrics

---

## 📚 References

- **CUDA Runtime API Docs:** https://docs.nvidia.com/cuda/cuda-runtime-api/
- **eBPF Uprobe Examples:** https://github.com/libbpf/libbpf-bootstrap/tree/master/examples/c
- **BPF Ring Buffer:** https://nakryiko.com/posts/bpf-ringbuf/
- **PT_REGS Macros:** https://github.com/iovisor/bcc/blob/master/docs/reference_guide.md#1-kprobes

---

**Next Steps:** Proceed to [03_DATA_STRUCTURES_EVENTS.md](./03_DATA_STRUCTURES_EVENTS.md) for detailed event structure specifications and map schemas.
