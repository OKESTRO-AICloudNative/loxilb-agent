# Phase 2: GPU-Internal Kernel Tracing Enhancement Design

**Document Version:** 1.0  
**Last Updated:** 2026-01-27  
**Status:** 📋 **NOT YET IMPLEMENTED - DESIGN ONLY**  
**Prerequisites:** 
- Read [00_IMPLEMENTATION_OVERVIEW.md](./00_IMPLEMENTATION_OVERVIEW.md)
- Read [01_PHASE1_CPU_RUNTIME_TRACING.md](./01_PHASE1_CPU_RUNTIME_TRACING.md)

---

> ⚠️ **IMPORTANT:** Phase 2 is **NOT IMPLEMENTED**. This document describes planned future enhancements. Phase 1 (CPU-side tracing) provides 80% of production observability needs. GPU-internal tracing will be implemented in future releases if demand justifies the additional complexity.

---

## 🎯 Phase 2 Objectives

Enhance the existing **GPU-internal kernel monitoring** (currently Phase 0 prototype) with:

1. ✅ **Dynamic Kernel Discovery**: No hardcoded kernel symbols
2. ✅ **API↔Kernel Correlation**: Link CPU `cudaLaunchKernel` → GPU execution
3. ✅ **Per-Warp Visibility**: Thread divergence, execution time distribution
4. ✅ **Multi-Kernel Support**: Trace any CUDA kernel at runtime
5. ✅ **Shared Memory Analytics**: Per-SM shared memory usage patterns

**Value Proposition:** Deep GPU execution visibility for debugging performance anomalies (20% additional observability beyond Phase 1).

---

## 📐 Architecture: GPU-Internal Tracing Layer

```
┌─────────────────────────────────────────────────────────────────────────────┐
│                         GPU DEVICE (NVIDIA GPU)                             │
│                                                                             │
│  ┌─────────────────────────────────────────────────────────────────────┐    │
│  │  CUDA Kernel Execution (PTX/SASS code)                              │    │
│  │                                                                      │    │
│  │  __global__ void myKernel(...) {                                    │    │
│  │      // User kernel code                                            │    │
│  │      ...                                                             │    │
│  │  }                                                                   │    │
│  │                                                                      │    │
│  │  ◄── bpftime GPU probe ──┐                                          │    │
│  │                           │                                          │    │
│  │  Entry hook ──────────────┼─► [BPF GPU ENTRY HOOK]                  │    │
│  │  Exit hook ───────────────┼─► [BPF GPU EXIT HOOK]                   │    │
│  │                           │                                          │    │
│  └───────────────────────────┼──────────────────────────────────────────┘    │
│                              │                                               │
│                              │ GPU eBPF events                               │
│                              ▼                                               │
│  ┌─────────────────────────────────────────────────────────────────────┐    │
│  │  Shared Memory Event Queue (bpftime runtime)                        │    │
│  └─────────────────────────────────────────────────────────────────────┘    │
└────────────────────────────┬────────────────────────────────────────────────┘
                             │
                             │ Read via bpftime API
                             ▼
┌─────────────────────────────────────────────────────────────────────────────┐
│                        KERNEL SPACE (eBPF)                                  │
│                                                                             │
│  ┌─────────────────────────────────────────────────────────────────────┐    │
│  │  gpu_device_monitor.bpf.c (Enhanced from Phase 0)                   │    │
│  │                                                                      │    │
│  │  SEC("kprobe")  // Dynamic - no hardcoded symbol!                   │    │
│  │  int trace_gpu_kernel_entry(void *ctx) {                            │    │
│  │      u64 correlation_id = get_correlation_id();                     │    │
│  │      u64 block_idx_x, block_idx_y, block_idx_z;                     │    │
│  │      bpf_get_block_idx(&block_idx_x, &block_idx_y, &block_idx_z);   │    │
│  │                                                                      │    │
│  │      u64 ts = bpf_get_globaltimer();                                │    │
│  │      store_entry_timestamp(correlation_id, block_idx_x, ts);        │    │
│  │  }                                                                   │    │
│  │                                                                      │    │
│  │  SEC("kretprobe")                                                   │    │
│  │  int trace_gpu_kernel_exit(void *ctx) {                             │    │
│  │      u64 correlation_id = get_correlation_id();                     │    │
│  │      u64 duration = bpf_get_globaltimer() - lookup_entry_ts(...);   │    │
│  │                                                                      │    │
│  │      // Emit per-warp execution time                                │    │
│  │      emit_kernel_execution_event(correlation_id, duration, ...);    │    │
│  │  }                                                                   │    │
│  └──────────────────────────┬───────────────────────────────────────────┘    │
│                             │                                               │
│                             ▼                                               │
│  ┌─────────────────────────────────────────────────────────────────────┐    │
│  │  BPF Maps (GPU execution state)                                     │    │
│  │  • kernel_entry_ts: Per-block entry timestamps                      │    │
│  │  • warp_exec_histogram: Duration distribution                       │    │
│  │  • divergence_counter: Thread divergence events                     │    │
│  └──────────────────────────────────────────────────────────────────────┘    │
└────────────────────────────┬────────────────────────────────────────────────┘
                             │
                             │ Shared memory pub/sub
                             ▼
┌─────────────────────────────────────────────────────────────────────────────┐
│                        USER SPACE (Enhanced Monitor)                        │
│                                                                             │
│  ┌─────────────────────────────────────────────────────────────────────┐    │
│  │  gpu_device_monitor.c (Enhanced from Phase 0)                       │    │
│  │                                                                      │    │
│  │  • Dynamic kernel symbol discovery (cubin inspection)               │    │
│  │  • Correlation engine: Match CPU launch → GPU execution             │    │
│  │  • Per-warp timing analysis and histograms                          │    │
│  │  • Thread divergence detection and reporting                        │    │
│  │  • Integration with Phase 1 CPU-side events                         │    │
│  └─────────────────────────────────────────────────────────────────────┘    │
│                                                                             │
│  ┌─────────────────────────────────────────────────────────────────────┐    │
│  │  gpu_correlation.c (New Component)                                  │    │
│  │                                                                      │    │
│  │  • Merge CPU ring buffer events + GPU shared memory events          │    │
│  │  • Match correlation_id from cudaLaunchKernel → kernel execution    │    │
│  │  • Calculate queue latency (launch_ts → execution_start_ts)         │    │
│  │  • Detect missing correlations (launched but not executed)          │    │
│  └─────────────────────────────────────────────────────────────────────┘    │
└─────────────────────────────────────────────────────────────────────────────┘
```

---

## 🔧 Challenge 1: Dynamic Kernel Discovery

### Problem
Phase 0 hardcodes the kernel symbol `_Z9vectorAddPKfS0_Pf`. Production workloads have hundreds of kernels with mangled names.

### Solution: Runtime Symbol Discovery

#### Strategy 1: CUDA Binary (cubin) Inspection

```c
// gpu_kernel_discovery.c (new utility)

#include <cuda.h>
#include <stdio.h>
#include <string.h>

/**
 * Extract all kernel symbols from loaded CUDA modules
 * Returns: Array of kernel function pointers and names
 */
struct kernel_info {
    CUfunction func;
    char name[256];
    char mangled_name[512];
};

int discover_cuda_kernels(int pid, struct kernel_info **kernels_out, int *count_out)
{
    CUresult res;
    CUcontext ctx;
    int device_count;
    
    // Initialize CUDA driver API
    res = cuInit(0);
    if (res != CUDA_SUCCESS) {
        fprintf(stderr, "cuInit failed: %d\n", res);
        return -1;
    }
    
    // Get device count
    res = cuDeviceGetCount(&device_count);
    if (res != CUDA_SUCCESS) {
        fprintf(stderr, "cuDeviceGetCount failed: %d\n", res);
        return -1;
    }
    
    struct kernel_info *kernels = NULL;
    int kernel_count = 0;
    
    // For each device
    for (int dev = 0; dev < device_count; dev++) {
        CUdevice device;
        res = cuDeviceGet(&device, dev);
        if (res != CUDA_SUCCESS) continue;
        
        // Create context
        res = cuCtxCreate(&ctx, 0, device);
        if (res != CUDA_SUCCESS) continue;
        
        // Query loaded modules (requires CUDA 11.7+)
        // This is a simplified approach - production needs /proc/<pid>/maps parsing
        
        cuCtxDestroy(ctx);
    }
    
    *kernels_out = kernels;
    *count_out = kernel_count;
    return 0;
}
```

#### Strategy 2: Parse `/proc/<pid>/maps` for cubin Files

```c
/**
 * Alternative: Parse process memory maps for loaded .cubin files
 */
int find_cubin_files(int pid, char ***cubin_paths_out, int *count_out)
{
    char maps_path[256];
    snprintf(maps_path, sizeof(maps_path), "/proc/%d/maps", pid);
    
    FILE *f = fopen(maps_path, "r");
    if (!f) return -1;
    
    char **cubin_paths = NULL;
    int count = 0;
    char line[2048];
    
    while (fgets(line, sizeof(line), f)) {
        // Look for lines like:
        // 7f8a0000-7f8a1000 r--p 00000000 00:00 0  /tmp/.cuda_kernel_cache/mykernel.cubin
        
        if (strstr(line, ".cubin") || strstr(line, ".fatbin")) {
            char *path_start = strrchr(line, ' ');
            if (path_start) {
                path_start++;
                char *newline = strchr(path_start, '\n');
                if (newline) *newline = '\0';
                
                // Add to list (avoid duplicates)
                int duplicate = 0;
                for (int i = 0; i < count; i++) {
                    if (strcmp(cubin_paths[i], path_start) == 0) {
                        duplicate = 1;
                        break;
                    }
                }
                
                if (!duplicate) {
                    cubin_paths = realloc(cubin_paths, (count + 1) * sizeof(char*));
                    cubin_paths[count++] = strdup(path_start);
                }
            }
        }
    }
    
    fclose(f);
    
    *cubin_paths_out = cubin_paths;
    *count_out = count;
    return 0;
}

/**
 * Parse cubin file to extract kernel names using nvdisasm
 */
int extract_kernel_names_from_cubin(const char *cubin_path, 
                                    char ***kernel_names_out, 
                                    int *count_out)
{
    char cmd[1024];
    snprintf(cmd, sizeof(cmd), "cuobjdump -symbols %s | grep '.text.' | awk '{print $NF}'", 
             cubin_path);
    
    FILE *pipe = popen(cmd, "r");
    if (!pipe) return -1;
    
    char **kernel_names = NULL;
    int count = 0;
    char line[512];
    
    while (fgets(line, sizeof(line), pipe)) {
        char *newline = strchr(line, '\n');
        if (newline) *newline = '\0';
        
        // Filter for kernel functions (start with .text.)
        if (strncmp(line, ".text.", 6) == 0) {
            kernel_names = realloc(kernel_names, (count + 1) * sizeof(char*));
            kernel_names[count++] = strdup(line + 6); // Skip ".text."
        }
    }
    
    pclose(pipe);
    
    *kernel_names_out = kernel_names;
    *count_out = count;
    return 0;
}
```

#### Strategy 3: Hook cudaLaunchKernel and Extract Function Name

```c
// In Phase 1 CPU-side tracing, we already capture func pointer.
// Now resolve it to a name at runtime.

#include <dlfcn.h>

/**
 * Resolve kernel function pointer to symbol name
 * Uses dladdr() to get symbol information
 */
const char* resolve_kernel_name(void *func_ptr)
{
    Dl_info info;
    if (dladdr(func_ptr, &info) != 0) {
        return info.dli_sname; // Symbol name
    }
    return "unknown";
}

// Usage in event processing:
void process_kernel_launch_event(struct gpu_trace_event *evt)
{
    void *func_ptr = (void *)evt->data.kernel.func_ptr;
    const char *kernel_name = resolve_kernel_name(func_ptr);
    
    printf("Kernel launched: %s (func_ptr=0x%lx)\n", kernel_name, (u64)func_ptr);
    
    // Attach GPU probe dynamically if not already attached
    if (!is_probe_attached(kernel_name)) {
        attach_gpu_probe(kernel_name);
    }
}
```

---

### Implementation: Dynamic Probe Attachment

**New Function in `gpu_device_monitor.c`:**

```c
struct bpf_link *gpu_kernel_probes[256]; // Track attached probes
int gpu_probe_count = 0;

/**
 * Dynamically attach GPU probe to a discovered kernel
 */
int attach_gpu_kernel_probe(struct gpu_device_monitor_bpf *skel, 
                            const char *kernel_name)
{
    if (gpu_probe_count >= 256) {
        warn("Max GPU probes reached\n");
        return -1;
    }
    
    // Attach kprobe (entry)
    char probe_name[512];
    snprintf(probe_name, sizeof(probe_name), "kprobe/%s", kernel_name);
    
    struct bpf_link *link_entry = bpf_program__attach_kprobe(
        skel->progs.trace_gpu_kernel_entry,
        false, // not retprobe
        kernel_name
    );
    
    if (!link_entry) {
        warn("Failed to attach GPU kprobe to %s: %s\n", kernel_name, strerror(errno));
        return -1;
    }
    
    // Attach kretprobe (exit)
    struct bpf_link *link_exit = bpf_program__attach_kprobe(
        skel->progs.trace_gpu_kernel_exit,
        true, // retprobe
        kernel_name
    );
    
    if (!link_exit) {
        bpf_link__destroy(link_entry);
        warn("Failed to attach GPU kretprobe to %s: %s\n", kernel_name, strerror(errno));
        return -1;
    }
    
    info("Attached GPU probes to kernel: %s\n", kernel_name);
    
    // Store links for cleanup
    gpu_kernel_probes[gpu_probe_count++] = link_entry;
    gpu_kernel_probes[gpu_probe_count++] = link_exit;
    
    return 0;
}

/**
 * Discovery and attachment loop
 * Called periodically or triggered by cudaLaunchKernel events
 */
void discover_and_attach_kernels(struct gpu_device_monitor_bpf *skel, int target_pid)
{
    char **cubin_paths = NULL;
    int cubin_count = 0;
    
    if (find_cubin_files(target_pid, &cubin_paths, &cubin_count) != 0) {
        return;
    }
    
    for (int i = 0; i < cubin_count; i++) {
        char **kernel_names = NULL;
        int kernel_count = 0;
        
        if (extract_kernel_names_from_cubin(cubin_paths[i], &kernel_names, &kernel_count) == 0) {
            for (int j = 0; j < kernel_count; j++) {
                attach_gpu_kernel_probe(skel, kernel_names[j]);
                free(kernel_names[j]);
            }
            free(kernel_names);
        }
        
        free(cubin_paths[i]);
    }
    
    free(cubin_paths);
}
```

---

## 🔗 Challenge 2: API↔Kernel Correlation

### Problem
Link CPU-side `cudaLaunchKernel` call to actual GPU kernel execution. Critical for:
- Queue latency measurement (launch → start)
- Kernel duration accuracy (start → end)
- Resource attribution (which API call caused this GPU work?)

### Solution: Correlation ID Propagation

#### Phase 1 (CPU-side) Already Provides

From `01_PHASE1_CPU_RUNTIME_TRACING.md`:
```c
// CPU-side: Generate correlation_id in cudaLaunchKernel uprobe
u64 correlation_id = (pid << 32) | (timestamp_ns & 0xFFFFFFFF);

// Store in correlation_map:
struct kernel_launch_info info = {
    .func_ptr = (u64)func,
    .timestamp_ns = timestamp_ns,
    .pid = pid,
    // ... grid/block dims
};
bpf_map_update_elem(&correlation_map, &correlation_id, &info, BPF_ANY);
```

#### Phase 2 (GPU-side) Enhancement

**Challenge:** GPU eBPF programs can't directly access CPU-side BPF maps (different address spaces).

**Solution:** Pass correlation_id via shared memory or kernel launch parameters.

##### Option A: Use CUDA Stream as Correlation Key

```c
// GPU-side: gpu_device_monitor.bpf.c

SEC("kprobe")
int trace_gpu_kernel_entry(void *ctx)
{
    // Get current CUDA stream from GPU context
    // Note: This requires bpftime runtime support to expose stream info
    u64 stream_id = bpf_get_current_stream(); // Hypothetical helper
    
    // Lookup correlation_id from correlation_map using stream_id
    // This requires sharing the map between CPU and GPU eBPF programs
    
    u64 ts = bpf_get_globaltimer();
    
    // Store entry timestamp with correlation_id
    struct gpu_kernel_entry entry = {
        .correlation_id = stream_id, // Use stream as proxy
        .entry_ts = ts,
        .block_idx_x = ...,
    };
    
    bpf_map_update_elem(&kernel_entry_ts, &stream_id, &entry, BPF_ANY);
    return 0;
}
```

##### Option B: Userspace Correlation Engine (Recommended)

**Instead of in-kernel correlation, do it in userspace:**

```c
// gpu_correlation.c (new file)

#include <pthread.h>
#include <stdint.h>
#include <time.h>

/* Correlation state */
struct correlation_state {
    u64 correlation_id;
    u64 cpu_launch_ts;      // From cudaLaunchKernel
    u64 gpu_entry_ts;       // From GPU kernel entry
    u64 gpu_exit_ts;        // From GPU kernel exit
    void *func_ptr;
    u32 grid_xyz[3];
    u32 block_xyz[3];
    
    enum {
        CORR_STATE_LAUNCHED,     // CPU event received
        CORR_STATE_EXECUTING,    // GPU entry received
        CORR_STATE_COMPLETED     // GPU exit received
    } state;
};

#define MAX_CORRELATIONS 1024
struct correlation_state correlation_table[MAX_CORRELATIONS];
pthread_mutex_t corr_lock = PTHREAD_MUTEX_INITIALIZER;

/**
 * Record a kernel launch (from CPU-side event)
 */
void correlation_record_launch(u64 correlation_id, 
                               u64 timestamp_ns,
                               void *func_ptr,
                               u32 grid[3], 
                               u32 block[3])
{
    pthread_mutex_lock(&corr_lock);
    
    int slot = correlation_id % MAX_CORRELATIONS;
    
    correlation_table[slot].correlation_id = correlation_id;
    correlation_table[slot].cpu_launch_ts = timestamp_ns;
    correlation_table[slot].func_ptr = func_ptr;
    memcpy(correlation_table[slot].grid_xyz, grid, sizeof(u32) * 3);
    memcpy(correlation_table[slot].block_xyz, block, sizeof(u32) * 3);
    correlation_table[slot].state = CORR_STATE_LAUNCHED;
    
    pthread_mutex_unlock(&corr_lock);
}

/**
 * Record GPU kernel entry (from GPU-side event)
 * Match by func_ptr and approximate timestamp
 */
void correlation_record_gpu_entry(void *func_ptr, 
                                  u64 gpu_timestamp_cycles)
{
    pthread_mutex_lock(&corr_lock);
    
    // Find pending launch with matching func_ptr
    for (int i = 0; i < MAX_CORRELATIONS; i++) {
        if (correlation_table[i].state == CORR_STATE_LAUNCHED &&
            correlation_table[i].func_ptr == func_ptr) {
            
            correlation_table[i].gpu_entry_ts = gpu_timestamp_cycles;
            correlation_table[i].state = CORR_STATE_EXECUTING;
            
            // Calculate queue latency
            u64 queue_latency_ns = gpu_timestamp_cycles - correlation_table[i].cpu_launch_ts;
            
            info("Kernel correlation matched: corr_id=%lu queue_latency=%lu ns\n",
                 correlation_table[i].correlation_id, queue_latency_ns);
            
            break;
        }
    }
    
    pthread_mutex_unlock(&corr_lock);
}

/**
 * Record GPU kernel exit
 */
void correlation_record_gpu_exit(void *func_ptr, 
                                 u64 gpu_timestamp_cycles)
{
    pthread_mutex_lock(&corr_lock);
    
    for (int i = 0; i < MAX_CORRELATIONS; i++) {
        if (correlation_table[i].state == CORR_STATE_EXECUTING &&
            correlation_table[i].func_ptr == func_ptr) {
            
            correlation_table[i].gpu_exit_ts = gpu_timestamp_cycles;
            correlation_table[i].state = CORR_STATE_COMPLETED;
            
            // Calculate kernel duration
            u64 kernel_duration_cycles = gpu_timestamp_cycles - correlation_table[i].gpu_entry_ts;
            
            info("Kernel completed: corr_id=%lu duration=%lu GPU cycles\n",
                 correlation_table[i].correlation_id, kernel_duration_cycles);
            
            // Emit unified event
            emit_correlated_kernel_event(&correlation_table[i], kernel_duration_cycles);
            
            // Clear slot for reuse
            correlation_table[i].state = CORR_STATE_LAUNCHED; // Reset
            
            break;
        }
    }
    
    pthread_mutex_unlock(&corr_lock);
}
```

---

## 📊 Challenge 3: Per-Warp Timing Analysis

### Problem
GPU kernels execute thousands of warps in parallel. Understanding per-warp timing distribution reveals:
- Thread divergence (some warps much slower)
- Load imbalance across SMs
- Outlier detection (stuck warps)

### Solution: Timing Histograms

**BPF Map for Histogram:**

```c
// gpu_device_monitor.bpf.c

/* Histogram buckets: 0-1ms, 1-10ms, 10-100ms, 100ms+ */
#define HIST_BUCKETS 10

struct warp_timing_histogram {
    u64 buckets[HIST_BUCKETS];
    u64 min_cycles;
    u64 max_cycles;
    u64 total_warps;
};

struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, 256);
    __type(key, u64); // kernel func_ptr
    __type(value, struct warp_timing_histogram);
} warp_histograms SEC(".maps");

/* Helper: Convert GPU cycles to histogram bucket */
static inline u32 cycles_to_bucket(u64 cycles)
{
    // Assuming 1.5 GHz GPU clock: 1 cycle = 0.67 ns
    u64 ns = cycles * 2 / 3;
    
    if (ns < 1000000) return 0;        // <1ms
    if (ns < 10000000) return 1;       // 1-10ms
    if (ns < 100000000) return 2;      // 10-100ms
    if (ns < 1000000000) return 3;     // 100ms-1s
    return 4;                          // >1s
}

SEC("kretprobe")
int trace_gpu_kernel_exit(void *ctx)
{
    u64 block_x, block_y, block_z;
    bpf_get_block_idx(&block_x, &block_y, &block_z);
    
    u32 key = block_x; // Simplified: use block X as key
    u64 *entry_ts = bpf_map_lookup_elem(&kernel_entry_ts, &key);
    
    if (!entry_ts) return 0;
    
    u64 duration_cycles = bpf_get_globaltimer() - *entry_ts;
    
    // Update histogram
    void *func_ptr = get_current_kernel_func(); // Hypothetical helper
    struct warp_timing_histogram *hist = bpf_map_lookup_elem(&warp_histograms, &func_ptr);
    
    if (hist) {
        u32 bucket = cycles_to_bucket(duration_cycles);
        __atomic_add_fetch(&hist->buckets[bucket], 1, __ATOMIC_SEQ_CST);
        __atomic_add_fetch(&hist->total_warps, 1, __ATOMIC_SEQ_CST);
        
        // Update min/max
        if (duration_cycles < hist->min_cycles || hist->min_cycles == 0) {
            hist->min_cycles = duration_cycles;
        }
        if (duration_cycles > hist->max_cycles) {
            hist->max_cycles = duration_cycles;
        }
    }
    
    bpf_map_delete_elem(&kernel_entry_ts, &key);
    return 0;
}
```

**Userspace Analysis:**

```c
// gpu_device_monitor.c

void analyze_warp_timing_distribution(int histogram_fd)
{
    void *func_ptr = NULL;
    struct warp_timing_histogram hist;
    
    while (bpf_map_get_next_key(histogram_fd, &func_ptr, &func_ptr) == 0) {
        if (bpf_map_lookup_elem(histogram_fd, &func_ptr, &hist) == 0) {
            const char *kernel_name = resolve_kernel_name(func_ptr);
            
            printf("\nKernel: %s\n", kernel_name);
            printf("  Total warps: %lu\n", hist.total_warps);
            printf("  Min: %lu cycles, Max: %lu cycles\n", hist.min_cycles, hist.max_cycles);
            printf("  Distribution:\n");
            printf("    <1ms:     %lu (%.1f%%)\n", hist.buckets[0], 
                   100.0 * hist.buckets[0] / hist.total_warps);
            printf("    1-10ms:   %lu (%.1f%%)\n", hist.buckets[1],
                   100.0 * hist.buckets[1] / hist.total_warps);
            printf("    10-100ms: %lu (%.1f%%)\n", hist.buckets[2],
                   100.0 * hist.buckets[2] / hist.total_warps);
            
            // Detect anomalies
            if (hist.max_cycles > hist.min_cycles * 10) {
                warn("⚠️  High variance detected - potential thread divergence!\n");
            }
        }
    }
}
```

---

## 🧩 Enhanced BPF Program Structure

**Updated `gpu_device_monitor.bpf.c`:**

```c
// SPDX-License-Identifier: (GPL-2.0 OR BSD-2-Clause)
/*
 * gpu_device_monitor.bpf.c: Enhanced GPU Device-Internal Kernel Monitoring
 * Phase 2: Dynamic kernel discovery, correlation, per-warp analysis
 */

#define BPF_NO_GLOBAL_DATA
#include <vmlinux.h>
#include <bpf/bpf_helpers.h>
#include <bpf/bpf_tracing.h>

/* bpftime GPU-specific helpers */
static const void (*ebpf_puts)(const char *) = (void *)501;
static const u64 (*bpf_get_globaltimer)(void) = (void *)502;
static const u64 (*bpf_get_block_idx)(u64 *x, u64 *y, u64 *z) = (void *)503;
static const u64 (*bpf_get_block_dim)(u64 *x, u64 *y, u64 *z) = (void *)504;
static const u64 (*bpf_get_thread_idx)(u64 *x, u64 *y, u64 *z) = (void *)505;

/* Per-block entry timestamps */
struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, 10240);
    __type(key, u64); // block_idx_xyz combined
    __type(value, u64); // entry_timestamp
} kernel_entry_ts SEC(".maps");

/* Warp timing histograms */
struct warp_timing_histogram {
    u64 buckets[10];
    u64 min_cycles;
    u64 max_cycles;
    u64 total_warps;
};

struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, 256);
    __type(key, u64); // kernel func_ptr or name hash
    __type(value, struct warp_timing_histogram);
} warp_histograms SEC(".maps");

/* Thread divergence counter */
struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, 256);
    __type(key, u64); // kernel identifier
    __type(value, u64); // divergence event count
} divergence_counter SEC(".maps");

/* GPU kernel execution event for shared memory */
struct gpu_kernel_exec_event {
    u64 func_ptr;
    u64 entry_ts;
    u64 exit_ts;
    u64 duration_cycles;
    u64 block_idx[3];
    u64 thread_idx[3];
    u32 pid;
};

struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, 1024);
    __type(key, u32); // event_id
    __type(value, struct gpu_kernel_exec_event);
} gpu_exec_events SEC(".maps");

/* Helper: Combine block indices into single key */
static inline u64 make_block_key(u64 x, u64 y, u64 z)
{
    return (x & 0xFFFF) | ((y & 0xFFFF) << 16) | ((z & 0xFFFF) << 32);
}

/**
 * Generic GPU kernel entry probe (attached dynamically)
 */
SEC("kprobe")
int trace_gpu_kernel_entry(void *ctx)
{
    u64 x, y, z;
    bpf_get_block_idx(&x, &y, &z);
    
    u64 block_key = make_block_key(x, y, z);
    u64 ts = bpf_get_globaltimer();
    
    bpf_map_update_elem(&kernel_entry_ts, &block_key, &ts, BPF_ANY);
    
    return 0;
}

/**
 * Generic GPU kernel exit probe
 */
SEC("kretprobe")
int trace_gpu_kernel_exit(void *ctx)
{
    u64 x, y, z;
    bpf_get_block_idx(&x, &y, &z);
    
    u64 block_key = make_block_key(x, y, z);
    u64 *entry_ts = bpf_map_lookup_elem(&kernel_entry_ts, &block_key);
    
    if (!entry_ts) return 0;
    
    u64 duration_cycles = bpf_get_globaltimer() - *entry_ts;
    
    // TODO: Update histogram (simplified here)
    // TODO: Emit event to shared memory
    
    bpf_map_delete_elem(&kernel_entry_ts, &block_key);
    return 0;
}

char LICENSE[] SEC("license") = "GPL";
```

---

## 🚀 Implementation Tasks Breakdown

### Task 1: Dynamic Kernel Discovery Utility
**File:** `gpu-ebpf/userspace/gpu_kernel_discovery.c` (new)

- [ ] Implement cubin file discovery from `/proc/<pid>/maps`
- [ ] Parse cubin files with `cuobjdump` to extract kernel names
- [ ] Resolve kernel function pointers to names via `dladdr()`
- [ ] Export list of discovered kernels

**Estimated Time:** 3 days

---

### Task 2: Dynamic Probe Attachment
**File:** `gpu-ebpf/userspace/gpu_device_monitor.c` (enhance)

- [ ] Implement `attach_gpu_kernel_probe()` function
- [ ] Track attached probes and avoid duplicates
- [ ] Periodic discovery loop (every 5 seconds)
- [ ] Cleanup on shutdown

**Estimated Time:** 2 days

---

### Task 3: Correlation Engine
**File:** `gpu-ebpf/userspace/gpu_correlation.c` (new)

- [ ] Implement correlation state table
- [ ] `correlation_record_launch()` for CPU events
- [ ] `correlation_record_gpu_entry/exit()` for GPU events
- [ ] Matching algorithm (func_ptr + timestamp proximity)
- [ ] Queue latency calculation
- [ ] Missing correlation detection (timeout)

**Estimated Time:** 3 days

---

### Task 4: Warp Timing Histograms
**File:** `gpu-ebpf/programs/gpu_device_monitor.bpf.c` (enhance)

- [ ] Add `warp_histograms` BPF map
- [ ] Implement `cycles_to_bucket()` helper
- [ ] Update histogram on kernel exit
- [ ] Userspace histogram analysis and reporting

**Estimated Time:** 2 days

---

### Task 5: Thread Divergence Detection
**File:** `gpu-ebpf/programs/gpu_device_monitor.bpf.c` (enhance)

- [ ] Add divergence detection logic (identify outlier warps)
- [ ] Increment divergence counter
- [ ] Userspace alert generation

**Estimated Time:** 2 days

---

### Task 6: Integration Testing
**Files:** `test-workloads/*.cu`, test scripts

- [ ] Create multi-kernel test workload
- [ ] Validate correlation accuracy (100% match rate)
- [ ] Performance overhead measurement (<1% GPU impact)
- [ ] Histogram accuracy validation

**Estimated Time:** 3 days

---

## 📊 Success Metrics

### Functional Requirements
- ✅ Discover and trace any CUDA kernel at runtime (no hardcoded symbols)
- ✅ Correlate 99%+ of kernel launches with GPU execution
- ✅ Detect thread divergence events with <5% false positive rate

### Performance Requirements
- ✅ <1% GPU performance impact (measured via nsys)
- ✅ <10ms latency for dynamic probe attachment
- ✅ <100MB memory footprint for 1000+ active kernels

### Reliability Requirements
- ✅ Handle kernel discovery failures gracefully
- ✅ No crashes during dynamic attachment/detachment
- ✅ Proper synchronization in correlation engine (thread-safe)

---

**Next Steps:** Proceed to [03_DATA_STRUCTURES_EVENTS.md](./03_DATA_STRUCTURES_EVENTS.md) for unified event structure specifications.
