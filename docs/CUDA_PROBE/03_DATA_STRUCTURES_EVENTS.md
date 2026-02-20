# Data Structures & Events Reference

**Document Version:** 1.1  
**Last Updated:** 2026-01-27  
**Status:** ✅ **PHASE 1 IMPLEMENTED** (Phase 2 structures are design-only)  
**Prerequisites:** 
- Read [00_IMPLEMENTATION_OVERVIEW.md](./00_IMPLEMENTATION_OVERVIEW.md)
- Read [01_PHASE1_CPU_RUNTIME_TRACING.md](./01_PHASE1_CPU_RUNTIME_TRACING.md)
- Read [02_PHASE2_GPU_KERNEL_TRACING.md](./02_PHASE2_GPU_KERNEL_TRACING.md)

---

> **Implementation Note:** This document covers **both implemented (Phase 1) and planned (Phase 2) data structures**. Sections marked with ✅ reflect actual code in `gpu_trace_events.h` and `cuda_runtime_trace.bpf.c`. Sections marked with 📋 are design specifications for future implementation.

---

## 🎯 Objectives

Define the **unified data structures and event model** for the production GPU observability system, including:

1. ✅ **Unified Event Structure**: Single event format for CPU + GPU events
2. ✅ **BPF Map Schemas**: All kernel-space data structure definitions
3. ✅ **Shared Memory Protocol**: Enhanced `gpu_events_pubsub` integration
4. ✅ **Serialization Format**: Efficient encoding for network transmission
5. ✅ **Versioning Strategy**: Forward/backward compatibility

---

## 📦 Unified Event Structure

### Design Principles

1. **Single Event Type**: One `struct gpu_trace_event` for all event types
2. **Union for Payload**: Avoid wasted space, max efficiency
3. **Size Constraint**: ≤256 bytes for BPF ring buffer efficiency
4. **Alignment**: Natural alignment for performance (8-byte boundaries)
5. **Extensibility**: Reserved fields for future additions

---

### Header File: `gpu_trace_events.h`

**Location:** `gpu-ebpf/headers/gpu_trace_events.h`

```c
#ifndef __GPU_TRACE_EVENTS_H
#define __GPU_TRACE_EVENTS_H

#include <linux/types.h>

/* Version for compatibility checks */
#define GPU_TRACE_EVENT_VERSION 1

/*
 * Event Types
 * Organized by layer: CPU-side (1-99), GPU-side (100-199), Meta (200+)
 */
enum gpu_event_type {
    /* CPU-side CUDA Runtime API events (Phase 1) */
    GPU_EVENT_INVALID = 0,
    
    // Memory operations (1-9)
    GPU_EVENT_MALLOC = 1,
    GPU_EVENT_FREE = 2,
    GPU_EVENT_MALLOC_ASYNC = 3,
    GPU_EVENT_FREE_ASYNC = 4,
    GPU_EVENT_MALLOC_HOST = 5,
    GPU_EVENT_FREE_HOST = 6,
    GPU_EVENT_MEM_GET_INFO = 7,
    
    // Transfer operations (10-19)
    GPU_EVENT_MEMCPY = 10,
    GPU_EVENT_MEMCPY_ASYNC = 11,
    GPU_EVENT_MEMSET = 12,
    GPU_EVENT_MEMSET_ASYNC = 13,
    GPU_EVENT_MEMCPY_PEER = 14,
    
    // Kernel operations (20-29)
    GPU_EVENT_KERNEL_LAUNCH = 20,
    
    // Synchronization operations (30-39)
    GPU_EVENT_DEVICE_SYNC = 30,
    GPU_EVENT_STREAM_SYNC = 31,
    GPU_EVENT_EVENT_SYNC = 32,
    
    // Stream management (40-49)
    GPU_EVENT_STREAM_CREATE = 40,
    GPU_EVENT_STREAM_DESTROY = 41,
    GPU_EVENT_STREAM_QUERY = 42,
    GPU_EVENT_STREAM_WAIT_EVENT = 43,
    
    // Event management (50-59)
    GPU_EVENT_EVENT_CREATE = 50,
    GPU_EVENT_EVENT_DESTROY = 51,
    GPU_EVENT_EVENT_RECORD = 52,
    GPU_EVENT_EVENT_ELAPSED_TIME = 53,
    
    // Device management (60-69)
    GPU_EVENT_SET_DEVICE = 60,
    GPU_EVENT_GET_DEVICE = 61,
    GPU_EVENT_DEVICE_RESET = 62,
    
    /* GPU-side kernel execution events (Phase 2) */
    GPU_EVENT_KERNEL_ENTRY = 100,
    GPU_EVENT_KERNEL_EXIT = 101,
    GPU_EVENT_WARP_DIVERGENCE = 102,
    GPU_EVENT_SM_OCCUPANCY = 103,
    
    /* Meta events (200+) */
    GPU_EVENT_STATS_SNAPSHOT = 200,
    GPU_EVENT_HEALTH_UPDATE = 201,
    GPU_EVENT_ERROR_ALERT = 202,
};

/*
 * cudaMemcpyKind enum values
 * Matches CUDA Runtime API enum
 */
enum cuda_memcpy_kind {
    CUDA_MEMCPY_H2H = 0, // Host to Host
    CUDA_MEMCPY_H2D = 1, // Host to Device
    CUDA_MEMCPY_D2H = 2, // Device to Host
    CUDA_MEMCPY_D2D = 3, // Device to Device
    CUDA_MEMCPY_DEFAULT = 4, // Default (unified memory)
};

/*
 * cudaError_t subset (most common errors)
 * Full enum: https://docs.nvidia.com/cuda/cuda-runtime-api/group__CUDART__TYPES.html
 */
enum cuda_error {
    CUDA_SUCCESS = 0,
    CUDA_ERROR_INVALID_VALUE = 1,
    CUDA_ERROR_MEMORY_ALLOCATION = 2,
    CUDA_ERROR_INITIALIZATION_ERROR = 3,
    CUDA_ERROR_LAUNCH_FAILURE = 4,
    CUDA_ERROR_INVALID_DEVICE = 101,
    CUDA_ERROR_NO_DEVICE = 100,
    // Add more as needed
};

/*
 * Unified Event Structure
 * 
 * Size: 256 bytes (optimized for BPF ring buffer)
 * Layout:
 *   - Header: 40 bytes (fixed fields)
 *   - Union payload: 200 bytes (event-specific data)
 *   - Padding: 16 bytes (reserved for future)
 */
struct gpu_trace_event {
    /* Header: Fixed fields (40 bytes) */
    u64 timestamp_ns;      // Kernel: bpf_ktime_get_ns(), GPU: bpf_get_globaltimer()
    u32 version;           // Event structure version (GPU_TRACE_EVENT_VERSION)
    u32 event_type;        // enum gpu_event_type
    u32 pid;               // Process ID
    u32 tid;               // Thread ID
    u32 device_id;         // GPU device ID (0-based)
    s32 error_code;        // cudaError_t return value (-1 for N/A)
    u64 correlation_id;    // Links CPU API call → GPU kernel execution
    
    /* Event-specific payload (200 bytes union) */
    union {
        /* Memory operations (cudaMalloc, cudaFree, etc.) */
        struct {
            u64 ptr;       // Device/host pointer
            u64 size;      // Allocation size in bytes
            u64 stream;    // CUDA stream handle (0 for sync ops)
            u8  is_async;  // 1 for async operations
            u8  is_host;   // 1 for host memory
            u8  padding[6];
            // Total: 32 bytes
        } memory;
        
        /* Transfer operations (cudaMemcpy, cudaMemset) */
        struct {
            u64 dst;           // Destination pointer
            u64 src;           // Source pointer
            u64 count;         // Bytes transferred
            u32 kind;          // enum cuda_memcpy_kind
            u32 padding1;
            u64 stream;        // CUDA stream handle
            u64 duration_ns;   // Transfer duration (filled at exit probe)
            u64 bandwidth_bps; // Calculated bandwidth (bytes/sec)
            // Total: 56 bytes
        } memcpy;
        
        /* Kernel launch (cudaLaunchKernel) */
        struct {
            u64 func_ptr;      // Kernel function pointer
            char kernel_name[64]; // Resolved kernel name (from dladdr)
            u32 grid_xyz[3];   // Grid dimensions
            u32 block_xyz[3];  // Block dimensions
            u32 shared_mem;    // Shared memory per block (bytes)
            u32 padding1;
            u64 stream;        // CUDA stream handle
            // Total: 104 bytes
        } kernel;
        
        /* Synchronization operations */
        struct {
            u64 stream;        // CUDA stream (0 for device sync)
            u64 event;         // CUDA event handle (for event sync)
            u64 start_ts;      // Start timestamp
            u64 end_ts;        // End timestamp
            u64 duration_ns;   // Blocking duration
            u32 timeout_ms;    // Timeout value (if applicable)
            u32 padding1;
            // Total: 48 bytes
        } sync;
        
        /* Stream management */
        struct {
            u64 stream;        // CUDA stream handle
            u32 flags;         // Stream creation flags
            u32 priority;      // Stream priority
            u64 associated_event; // For cudaStreamWaitEvent
            // Total: 24 bytes
        } stream_mgmt;
        
        /* Event management */
        struct {
            u64 event;         // CUDA event handle
            u32 flags;         // Event creation flags
            u32 padding1;
            u64 stream;        // Stream for cudaEventRecord
            u64 start_event;   // For cudaEventElapsedTime
            u64 end_event;     // For cudaEventElapsedTime
            float elapsed_ms;  // Calculated elapsed time
            u32 padding2;
            // Total: 40 bytes
        } event_mgmt;
        
        /* Device management */
        struct {
            u32 old_device;    // Previous device ID
            u32 new_device;    // New device ID
            // Total: 8 bytes
        } device_mgmt;
        
        /* GPU kernel execution (Phase 2) */
        struct {
            u64 block_idx[3];  // Block indices (x, y, z)
            u64 thread_idx[3]; // Thread indices (x, y, z)
            u64 duration_cycles; // Execution duration in GPU cycles
            u32 warp_id;       // Warp ID
            u32 sm_id;         // Streaming Multiprocessor ID
            // Total: 64 bytes
        } gpu_kernel;
        
        /* Warp divergence (Phase 2) */
        struct {
            u64 block_idx[3];
            u64 divergent_mask; // Bitmask of divergent threads
            u32 branch_count;   // Number of branch divergences
            u32 padding1;
            // Total: 32 bytes
        } divergence;
        
        /* Statistics snapshot (aggregated data) */
        struct {
            u64 total_alloc_bytes;    // Total allocated memory
            u64 total_free_bytes;     // Total freed memory
            u64 leak_bytes;           // Unmatched allocations
            u64 total_h2d_bytes;      // Host-to-device transfers
            u64 total_d2h_bytes;      // Device-to-host transfers
            u64 total_kernels_launched;
            u64 total_sync_time_ns;   // Cumulative blocking time
            u32 active_streams;       // Number of active streams
            u32 pending_operations;   // Queued operations
            // Total: 72 bytes
        } stats;
        
        /* Health update (for loxilb) */
        struct {
            float health_score;       // 0.0-1.0 (1.0 = healthy)
            float memory_pressure;    // 0.0-1.0 (1.0 = full)
            float compute_utilization; // 0.0-1.0
            u32 error_count_1min;     // Errors in last minute
            u32 leak_count;           // Active leaks
            u64 avg_queue_latency_ns; // Average kernel queue time
            // Total: 32 bytes
        } health;
        
        /* Error alert */
        struct {
            char error_msg[128];      // Human-readable error message
            u64 context_ptr;          // Pointer to context (for debugging)
            u32 alert_severity;       // 0=info, 1=warn, 2=error, 3=critical
            u32 padding1;
            // Total: 144 bytes
        } error;
        
        /* Raw padding for future event types */
        u8 raw[200];
    } data;
    
    /* Reserved for future expansion (16 bytes) */
    u64 reserved[2];
} __attribute__((packed));

/* Compile-time size check */
_Static_assert(sizeof(struct gpu_trace_event) == 256, 
               "gpu_trace_event must be exactly 256 bytes");

#endif /* __GPU_TRACE_EVENTS_H */
```

---

## 🗺️ BPF Maps Schemas

### Overview

| Map Name | Type | Key | Value | Max Entries | Purpose |
|----------|------|-----|-------|-------------|---------|
| `mem_alloc_map` | HASH | `u64` (ptr) | `mem_alloc_info` | 10240 | Track active allocations (leak detection) |
| `correlation_map` | HASH | `u64` (corr_id) | `kernel_launch_info` | 1024 | Link API call → kernel execution |
| `device_context_map` | HASH | `u32` (tid) | `u32` (device_id) | 4096 | Per-thread current device |
| `sync_start_ts` | HASH | `u64` (tid) | `u64` (timestamp) | 4096 | Sync operation start times |
| `transfer_pending` | HASH | `u64` (tid) | `memcpy_ctx` | 10240 | Entry→exit correlation for memcpy |
| `kernel_entry_ts` | HASH | `u64` (block_key) | `u64` (timestamp) | 10240 | GPU kernel entry times |
| `warp_histograms` | HASH | `u64` (func_ptr) | `warp_timing_histogram` | 256 | Per-kernel timing distribution |
| `events` | RINGBUF | N/A | `gpu_trace_event` | 16MB | Event stream to userspace |

---

### Map 1: mem_alloc_map (Memory Leak Detection)

```c
/*
 * Memory Allocation Info
 * Stored for every active GPU/host memory allocation
 */
struct mem_alloc_info {
    u64 size;               // Allocation size in bytes
    u64 timestamp;          // When allocated (bpf_ktime_get_ns)
    u32 pid;                // Process that allocated
    u32 tid;                // Thread that allocated
    u64 correlation_id;     // Link to kernel using this memory
    u32 device_id;          // Which GPU device
    u8  is_async;           // 1 = cudaMallocAsync
    u8  is_host;            // 1 = cudaMallocHost
    u8  padding[2];
};

struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, 10240);
    __type(key, u64);       // ptr address
    __type(value, struct mem_alloc_info);
} mem_alloc_map SEC(".maps");
```

**Operations:**
- **Insert:** On `cudaMalloc` exit (successful allocation)
- **Delete:** On `cudaFree` entry (before deallocation)
- **Scan:** Periodically in userspace to detect leaks (age > threshold)

**Leak Detection Logic (Userspace):**
```c
void detect_leaks(int fd)
{
    u64 now = time_ns();
    u64 threshold = 60 * 1e9; // 60 seconds
    
    u64 key = 0, *prev_key = NULL;
    struct mem_alloc_info info;
    
    while (bpf_map_get_next_key(fd, prev_key, &key) == 0) {
        if (bpf_map_lookup_elem(fd, &key, &info) == 0) {
            u64 age_ns = now - info.timestamp;
            
            if (age_ns > threshold) {
                printf("LEAK: ptr=0x%lx size=%lu age=%.1fs pid=%u\n",
                       key, info.size, age_ns / 1e9, info.pid);
                       
                // Publish to shared memory for loxilb
                publish_leak_alert(key, &info);
            }
        }
        prev_key = &key;
    }
}
```

---

### Map 2: correlation_map (API↔Kernel Linkage)

```c
/*
 * Kernel Launch Info
 * Stored when cudaLaunchKernel is called (CPU-side)
 * Looked up when GPU kernel executes (Phase 2)
 */
struct kernel_launch_info {
    u64 func_ptr;           // Kernel function pointer
    u64 timestamp_ns;       // CPU-side launch timestamp
    u32 pid;
    u32 tid;
    u32 grid_xyz[3];        // Grid dimensions
    u32 block_xyz[3];       // Block dimensions
    u64 stream;             // CUDA stream handle
    u32 shared_mem;         // Shared memory per block
    u32 device_id;
};

struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, 1024);
    __type(key, u64);       // correlation_id
    __type(value, struct kernel_launch_info);
} correlation_map SEC(".maps");
```

**Correlation ID Generation:**
```c
// Ensure uniqueness: (pid << 32) | (timestamp_ns & 0xFFFFFFFF)
static inline u64 generate_correlation_id(u32 pid, u64 timestamp_ns)
{
    return ((u64)pid << 32) | (timestamp_ns & 0xFFFFFFFF);
}
```

**Lookup Pattern (Userspace Correlation Engine):**
```c
// On GPU kernel entry event:
void process_gpu_kernel_entry(struct gpu_trace_event *gpu_evt)
{
    // Search for pending launch with matching func_ptr
    u64 key = 0, *prev = NULL;
    struct kernel_launch_info launch;
    
    while (bpf_map_get_next_key(correlation_fd, prev, &key) == 0) {
        if (bpf_map_lookup_elem(correlation_fd, &key, &launch) == 0) {
            if (launch.func_ptr == gpu_evt->data.gpu_kernel.func_ptr) {
                // Match found!
                u64 queue_latency = gpu_evt->timestamp_ns - launch.timestamp_ns;
                printf("Correlation: corr_id=%lu queue_latency=%lu ns\n", 
                       key, queue_latency);
                
                // Remove from map (matched)
                bpf_map_delete_elem(correlation_fd, &key);
                break;
            }
        }
        prev = &key;
    }
}
```

---

### Map 3: device_context_map (Multi-GPU Support)

```c
/*
 * Per-thread current device ID
 * Updated on cudaSetDevice() calls
 */
struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, 4096);
    __type(key, u32);       // tid
    __type(value, u32);     // current_device_id
} device_context_map SEC(".maps");

/* Helper function used by all probes */
static inline u32 get_current_device(void)
{
    u32 tid = bpf_get_current_pid_tgid() & 0xFFFFFFFF;
    u32 *device = bpf_map_lookup_elem(&device_context_map, &tid);
    return device ? *device : 0; // Default to device 0
}
```

---

### Map 4: transfer_pending (Memcpy Entry→Exit Correlation)

```c
/*
 * Memcpy Context for entry→exit correlation
 * Stores entry parameters, filled with duration at exit
 */
struct memcpy_ctx {
    u64 dst;
    u64 src;
    u64 count;
    u32 kind;
    u32 padding;
    u64 stream;
    u64 start_ts;
};

struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, 10240);
    __type(key, u64);       // tid
    __type(value, struct memcpy_ctx);
} transfer_pending SEC(".maps");
```

**Usage Pattern:**
```c
// Entry probe:
SEC("uprobe/cudaMemcpy")
int trace_cuda_memcpy_entry(struct pt_regs *ctx)
{
    u64 tid = bpf_get_current_pid_tgid();
    struct memcpy_ctx mctx = {
        .dst = (u64)PT_REGS_PARM1(ctx),
        .src = (u64)PT_REGS_PARM2(ctx),
        .count = (u64)PT_REGS_PARM3(ctx),
        .kind = (u32)PT_REGS_PARM4(ctx),
        .stream = 0,
        .start_ts = bpf_ktime_get_ns(),
    };
    bpf_map_update_elem(&transfer_pending, &tid, &mctx, BPF_ANY);
    return 0;
}

// Exit probe:
SEC("uretprobe/cudaMemcpy")
int trace_cuda_memcpy_exit(struct pt_regs *ctx)
{
    u64 tid = bpf_get_current_pid_tgid();
    struct memcpy_ctx *mctx = bpf_map_lookup_elem(&transfer_pending, &tid);
    
    if (!mctx) return 0;
    
    u64 duration_ns = bpf_ktime_get_ns() - mctx->start_ts;
    u64 bandwidth_bps = (mctx->count * 1000000000ULL) / duration_ns;
    
    // Emit event
    struct gpu_trace_event *evt = bpf_ringbuf_reserve(&events, sizeof(*evt), 0);
    if (evt) {
        evt->event_type = GPU_EVENT_MEMCPY;
        evt->data.memcpy.dst = mctx->dst;
        evt->data.memcpy.src = mctx->src;
        evt->data.memcpy.count = mctx->count;
        evt->data.memcpy.kind = mctx->kind;
        evt->data.memcpy.duration_ns = duration_ns;
        evt->data.memcpy.bandwidth_bps = bandwidth_bps;
        bpf_ringbuf_submit(evt, 0);
    }
    
    bpf_map_delete_elem(&transfer_pending, &tid);
    return 0;
}
```

---

### Map 5: warp_histograms (GPU Timing Distribution)

```c
/*
 * Warp Timing Histogram
 * Per-kernel execution time distribution (Phase 2)
 */
#define HIST_BUCKETS 10

struct warp_timing_histogram {
    u64 buckets[HIST_BUCKETS]; // Distribution buckets
    u64 min_cycles;            // Fastest warp
    u64 max_cycles;            // Slowest warp
    u64 total_warps;           // Total samples
    u64 sum_cycles;            // For average calculation
};

struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, 256);
    __type(key, u64);          // kernel func_ptr
    __type(value, struct warp_timing_histogram);
} warp_histograms SEC(".maps");

/* Bucket boundaries (GPU cycles, assuming 1.5 GHz):
 * [0]:    0-10ms    (0-15M cycles)
 * [1]:   10-20ms    (15M-30M cycles)
 * [2]:   20-50ms    (30M-75M cycles)
 * [3]:  50-100ms    (75M-150M cycles)
 * [4]: 100-200ms    (150M-300M cycles)
 * [5]: 200-500ms    (300M-750M cycles)
 * [6]:  500ms-1s    (750M-1.5B cycles)
 * [7]:    1-2s      (1.5B-3B cycles)
 * [8]:    2-5s      (3B-7.5B cycles)
 * [9]:     >5s      (>7.5B cycles)
 */
static inline u32 cycles_to_bucket(u64 cycles)
{
    if (cycles < 15000000ULL) return 0;
    if (cycles < 30000000ULL) return 1;
    if (cycles < 75000000ULL) return 2;
    if (cycles < 150000000ULL) return 3;
    if (cycles < 300000000ULL) return 4;
    if (cycles < 750000000ULL) return 5;
    if (cycles < 1500000000ULL) return 6;
    if (cycles < 3000000000ULL) return 7;
    if (cycles < 7500000000ULL) return 8;
    return 9;
}
```

---

## 🔄 Shared Memory Protocol Enhancement

### Current Protocol (Phase 0)

**Location:** `gpu_events_pubsub.h/c`

**Existing Event Types:**
```c
typedef enum {
    GPU_EVENT_KERNEL_START = 1,
    GPU_EVENT_KERNEL_END = 2,
    GPU_EVENT_STATS_SNAPSHOT = 3,
} gpu_event_type_t;
```

### Enhanced Protocol (Phase 1+2)

**Extend `gpu_event_t` to include new event types:**

```c
// gpu_events_pubsub.h (enhanced)

typedef enum {
    // Keep existing
    GPU_EVENT_KERNEL_START = 1,
    GPU_EVENT_KERNEL_END = 2,
    GPU_EVENT_STATS_SNAPSHOT = 3,
    
    // Add new (Phase 1)
    GPU_EVENT_MEMORY_LEAK = 10,
    GPU_EVENT_LOW_BANDWIDTH = 11,
    GPU_EVENT_HIGH_SYNC_TIME = 12,
    GPU_EVENT_OOM_WARNING = 13,
    
    // Add new (Phase 2)
    GPU_EVENT_THREAD_DIVERGENCE = 20,
    GPU_EVENT_KERNEL_TIMEOUT = 21,
    
    // Health updates (for loxilb)
    GPU_EVENT_HEALTH_UPDATE = 100,
} gpu_event_type_t;

typedef struct {
    gpu_event_type_t event_type;
    uint32_t pid;
    uint32_t device_id;
    uint64_t timestamp_ns;
    
    union {
        // Existing kernel event
        struct {
            uint64_t duration_ns;
            uint64_t call_count;
            char kernel_name[64];
        } kernel;
        
        // New: Memory leak alert
        struct {
            uint64_t ptr;
            uint64_t size;
            uint64_t age_ns;
            uint32_t pid;
        } leak;
        
        // New: Bandwidth warning
        struct {
            uint64_t bytes;
            uint64_t duration_ns;
            float bandwidth_gbps;
            float expected_gbps;
            uint32_t direction; // H2D, D2H, etc.
        } bandwidth;
        
        // New: Health update (for loxilb)
        struct {
            float health_score;        // 0.0-1.0
            float memory_pressure;     // 0.0-1.0
            float compute_utilization; // 0.0-1.0
            uint32_t error_count;
            uint64_t avg_queue_latency_ns;
        } health;
    } data;
} gpu_event_t;
```

**Backward Compatibility:**
- Old subscribers only see `event_type` ≤ 3
- New subscribers handle all events
- Shared memory ring buffer size unchanged (4096 events)

---

## 📤 Serialization & Network Protocol

### Use Case: Remote Monitoring / Centralized Collection

**Requirements:**
1. Efficient binary encoding (not JSON for performance)
2. Self-describing format (include field names)
3. Forward/backward compatible

**Recommendation: Protocol Buffers**

**Proto Definition:** `gpu_trace_events.proto`

```protobuf
syntax = "proto3";

package gpu.observability;

enum EventType {
    EVENT_INVALID = 0;
    EVENT_MALLOC = 1;
    EVENT_FREE = 2;
    EVENT_MEMCPY = 10;
    EVENT_KERNEL_LAUNCH = 20;
    EVENT_DEVICE_SYNC = 30;
    EVENT_KERNEL_ENTRY = 100;
    EVENT_KERNEL_EXIT = 101;
    EVENT_HEALTH_UPDATE = 201;
    // Add more as needed
}

enum MemcpyKind {
    H2H = 0;
    H2D = 1;
    D2H = 2;
    D2D = 3;
}

message GpuTraceEvent {
    uint64 timestamp_ns = 1;
    uint32 version = 2;
    EventType event_type = 3;
    uint32 pid = 4;
    uint32 tid = 5;
    uint32 device_id = 6;
    sint32 error_code = 7;
    uint64 correlation_id = 8;
    
    oneof payload {
        MemoryEvent memory = 10;
        MemcpyEvent memcpy = 11;
        KernelLaunchEvent kernel_launch = 12;
        SyncEvent sync = 13;
        GpuKernelEvent gpu_kernel = 14;
        HealthEvent health = 15;
    }
}

message MemoryEvent {
    uint64 ptr = 1;
    uint64 size = 2;
    uint64 stream = 3;
    bool is_async = 4;
    bool is_host = 5;
}

message MemcpyEvent {
    uint64 dst = 1;
    uint64 src = 2;
    uint64 count = 3;
    MemcpyKind kind = 4;
    uint64 stream = 5;
    uint64 duration_ns = 6;
    uint64 bandwidth_bps = 7;
}

message KernelLaunchEvent {
    uint64 func_ptr = 1;
    string kernel_name = 2;
    repeated uint32 grid_dim = 3; // [x, y, z]
    repeated uint32 block_dim = 4; // [x, y, z]
    uint32 shared_mem = 5;
    uint64 stream = 6;
}

message SyncEvent {
    uint64 stream = 1;
    uint64 event = 2;
    uint64 duration_ns = 3;
}

message GpuKernelEvent {
    repeated uint64 block_idx = 1; // [x, y, z]
    repeated uint64 thread_idx = 2; // [x, y, z]
    uint64 duration_cycles = 3;
}

message HealthEvent {
    float health_score = 1;
    float memory_pressure = 2;
    float compute_utilization = 3;
    uint32 error_count = 4;
    uint64 avg_queue_latency_ns = 5;
}
```

**Conversion Function:**

```c
// gpu_trace_event_to_proto.c

#include "gpu_trace_events.pb-c.h" // Generated from .proto

Gpu__Observability__GpuTraceEvent* convert_to_proto(struct gpu_trace_event *evt)
{
    Gpu__Observability__GpuTraceEvent *proto = malloc(sizeof(*proto));
    gpu__observability__gpu_trace_event__init(proto);
    
    proto->timestamp_ns = evt->timestamp_ns;
    proto->version = evt->version;
    proto->event_type = evt->event_type;
    proto->pid = evt->pid;
    proto->tid = evt->tid;
    proto->device_id = evt->device_id;
    proto->error_code = evt->error_code;
    proto->correlation_id = evt->correlation_id;
    
    switch (evt->event_type) {
    case GPU_EVENT_MALLOC:
    case GPU_EVENT_FREE: {
        Gpu__Observability__MemoryEvent *mem = malloc(sizeof(*mem));
        gpu__observability__memory_event__init(mem);
        mem->ptr = evt->data.memory.ptr;
        mem->size = evt->data.memory.size;
        mem->stream = evt->data.memory.stream;
        mem->is_async = evt->data.memory.is_async;
        mem->is_host = evt->data.memory.is_host;
        proto->payload_case = GPU__OBSERVABILITY__GPU_TRACE_EVENT__PAYLOAD_MEMORY;
        proto->memory = mem;
        break;
    }
    // Add other cases...
    }
    
    return proto;
}
```

---

## 🔄 Versioning Strategy

### Event Structure Versioning

**Version Field:** `u32 version` in `struct gpu_trace_event`

**Rules:**
1. **Increment on incompatible changes** (field removed, type changed)
2. **Backward-compatible additions** don't require version bump (use reserved space)
3. **Userspace must check version** before parsing

**Parsing Logic:**

```c
void process_event(struct gpu_trace_event *evt)
{
    if (evt->version != GPU_TRACE_EVENT_VERSION) {
        if (evt->version < GPU_TRACE_EVENT_VERSION) {
            warn("Old event version %u (current: %u) - may be incomplete\n",
                 evt->version, GPU_TRACE_EVENT_VERSION);
            // Try to parse with fallback
        } else {
            warn("Future event version %u (current: %u) - skipping\n",
                 evt->version, GPU_TRACE_EVENT_VERSION);
            return; // Can't parse future events
        }
    }
    
    // Normal processing
    switch (evt->event_type) {
        // ...
    }
}
```

### BPF Program Versioning

**Use BPF map metadata:**

```c
struct {
    __uint(type, BPF_MAP_TYPE_ARRAY);
    __uint(max_entries, 1);
    __type(key, u32);
    __type(value, u64);
} bpf_version_map SEC(".maps");

// In BPF program init (called once):
u32 key = 0;
u64 version = 0x0001000000000000ULL; // Major.minor.patch
bpf_map_update_elem(&bpf_version_map, &key, &version, BPF_ANY);
```

**Userspace version check:**

```c
u32 key = 0;
u64 bpf_version;
bpf_map_lookup_elem(bpf_version_fd, &key, &bpf_version);

u16 major = (bpf_version >> 48) & 0xFFFF;
u16 minor = (bpf_version >> 32) & 0xFFFF;

if (major != EXPECTED_MAJOR) {
    fprintf(stderr, "BPF program major version mismatch: %u != %u\n",
            major, EXPECTED_MAJOR);
    exit(1);
}
```

---

## 📊 Summary

### Key Data Structures

1. **`struct gpu_trace_event`**: 256-byte unified event (CPU + GPU)
2. **`struct mem_alloc_info`**: Track active allocations
3. **`struct kernel_launch_info`**: CPU→GPU correlation
4. **`struct warp_timing_histogram`**: Per-kernel timing distribution

### BPF Maps (8 total)

| Map | Size | Purpose |
|-----|------|---------|
| mem_alloc_map | 10K entries | Leak detection |
| correlation_map | 1K entries | API↔Kernel linkage |
| device_context_map | 4K entries | Multi-GPU support |
| sync_start_ts | 4K entries | Sync timing |
| transfer_pending | 10K entries | Memcpy correlation |
| kernel_entry_ts | 10K entries | GPU kernel timing |
| warp_histograms | 256 entries | Timing distribution |
| events (ringbuf) | 16MB | Event stream |

### Shared Memory Protocol

- **Enhanced `gpu_event_t`**: Add 10+ new event types
- **Backward compatible**: Old subscribers still work
- **Ring buffer**: 4096 events (unchanged)

---

**Next Steps:** Proceed to [04_METRICS_INTEGRATION.md](./04_METRICS_INTEGRATION.md) for Prometheus metrics and loxilb health scoring specifications.
