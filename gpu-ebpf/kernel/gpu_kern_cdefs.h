/*
 * gpu_kern_cdefs.h: GPU Monitor eBPF map and structure definitions
 * Copyright (c) 2024-2025 LoxiLB Authors
 *
 * SPDX-License-Identifier: (GPL-2.0 OR BSD-2-Clause)
 */
#ifndef __GPU_KERN_CDEFS_H__
#define __GPU_KERN_CDEFS_H__

#include <bpf/bpf_helpers.h>
#include <bpf/bpf_endian.h>

/* Map size configurations */
#define GPU_MAX_PROCS           10240   /* Max tracked processes */
#define GPU_MAX_DEVICES         16      /* Max GPU devices */
#define GPU_RINGBUF_SIZE        (16 * 1024 * 1024)  /* 16MB ring buffer */
#define GPU_MAX_CPUS            256     /* Max CPUs for per-CPU maps */

/* Event types for ring buffer */
enum gpu_event_type {
    GPU_EVENT_NONE = 0,
    /* Kernel-level events (primary) */
    GPU_EVENT_KERNEL_ALLOC,     /* NVIDIA kernel driver allocation */
    GPU_EVENT_KERNEL_FREE,      /* NVIDIA kernel driver free */
    GPU_EVENT_PMM_ALLOC,        /* Physical Memory Manager allocation */
    GPU_EVENT_UVM_ALLOC,        /* Unified Virtual Memory allocation */
    /* CUDA API events (secondary) */
    GPU_EVENT_CUDA_MALLOC,      /* cudaMalloc API called */
    GPU_EVENT_CUDA_FREE,        /* cudaFree API called */
    GPU_EVENT_KERNEL_LAUNCH,    /* cudaLaunchKernel called */
    GPU_EVENT_MEMCPY,           /* cudaMemcpy called */
    GPU_EVENT_SYNC,             /* cudaDeviceSynchronize called */
    /* System events */
    GPU_EVENT_PROCESS_EXIT,     /* Process using GPU exited */
    GPU_EVENT_HEALTH_CHECK,     /* Health check probe */
    /* Legacy compatibility */
    GPU_EVENT_MALLOC = GPU_EVENT_CUDA_MALLOC,
    GPU_EVENT_FREE = GPU_EVENT_CUDA_FREE,
};

/* GPU process tracking key - identifies a process on a GPU device */
struct gpu_proc_key {
    __u32 pid;                  /* Process ID */
    __u32 device_id;            /* GPU device index */
} __attribute__((packed));

/* GPU process statistics - per-CPU values aggregated in userspace */
struct gpu_proc_stats {
    __u64 gpu_mem_allocated;    /* Total GPU memory allocated (bytes) */
    __u64 gpu_mem_freed;        /* Total GPU memory freed (count) */
    __u64 kernel_launches;      /* Number of CUDA kernel launches */
    __u64 memcpy_calls;         /* Number of cudaMemcpy calls */
    __u64 memcpy_bytes;         /* Total bytes transferred via cudaMemcpy */
    __u64 sync_calls;           /* Number of synchronization calls */
    __u64 last_activity_ns;     /* Last activity timestamp (nanoseconds) */
    __u64 first_seen_ns;        /* First seen timestamp */
    __u64 exit_timestamp_ns;    /* Process exit timestamp */

    /* Production tracking counters */
    __u64 kernel_allocs;        /* Kernel-level allocation calls */
    __u64 kernel_frees;         /* Kernel-level free calls */
    __u64 pmm_allocs;           /* PMM allocation calls */
    __u64 cuda_api_calls;       /* Total CUDA API calls */
    __u64 cuda_malloc_calls;    /* cudaMalloc calls */
    __u64 cuda_malloc_bytes;    /* cudaMalloc bytes */
    __u64 cuda_free_calls;      /* cudaFree calls */

    __u32 active;               /* Process still active */
    __u32 _pad;                 /* Padding for alignment */
} __attribute__((packed));

/* GPU event for ring buffer - streamed to userspace */
struct gpu_event {
    __u64 timestamp_ns;         /* Event timestamp */
    __u32 pid;                  /* Process ID */
    __u32 tid;                  /* Thread ID */
    __u32 device_id;            /* GPU device */
    __u32 event_type;           /* enum gpu_event_type */
    __u64 size;                 /* Size for malloc/memcpy operations */
    __u64 ptr;                  /* Pointer for malloc/free operations */
    __u32 direction;            /* Direction for memcpy (host<->device) */
    __u32 alloc_type;           /* Allocation type for kernel events */
    __u32 _pad;                 /* Padding */
} __attribute__((packed));

/* GPU device statistics - global device-level metrics */
struct gpu_device_stats {
    __u64 total_allocs;         /* Total allocation count */
    __u64 total_frees;          /* Total free count */
    __u64 total_kernel_launches;/* Total kernel launches */
    __u64 total_memcpy_bytes;   /* Total memcpy bytes */
    __u64 active_processes;     /* Number of active processes */
    __u64 last_update_ns;       /* Last update timestamp */

    /* Production tracking counters */
    __u64 kernel_allocs;        /* Kernel-level allocations */
    __u64 kernel_frees;         /* Kernel-level frees */
    __u64 pmm_allocs;           /* PMM allocations */
    __u64 cuda_api_calls;       /* CUDA API calls on this device */
} __attribute__((packed));

/* Configuration map value */
struct gpu_config {
    __u32 enabled;              /* Enable/disable monitoring */
    __u32 sampling_rate;        /* Sampling rate (1 = 100%, 100 = 1%) */
    __u32 ringbuf_enabled;      /* Enable ring buffer events */
    __u32 debug_level;          /* Debug logging level */

    /* Production features */
    __u32 trace_level;          /* Trace output level (1=ERROR, 2=WARN, 3=INFO, 4=DEBUG) */
    __u32 kprobe_enabled;       /* Enable kernel probes */
    __u32 uprobe_enabled;       /* Enable userspace probes */
    __u32 health_check_enabled; /* Enable health monitoring */

    /* Probe status tracking */
    __u32 kprobe_working;       /* Kprobes successfully attached */
    __u32 uprobe_working;       /* Uprobes successfully attached */
    __u32 fallback_mode;        /* Running in fallback mode */
    __u32 _pad;                 /* Padding for alignment */
} __attribute__((packed));

/*
 * eBPF Map Definitions
 * Using BTF-defined maps for CO-RE (Compile Once, Run Everywhere) support
 */

/* Process stats map - per-CPU hash for lock-free updates */
struct {
    __uint(type, BPF_MAP_TYPE_PERCPU_HASH);
    __uint(max_entries, GPU_MAX_PROCS);
    __type(key, struct gpu_proc_key);
    __type(value, struct gpu_proc_stats);
} gpu_proc_stats_map SEC(".maps");

/* Device stats map - per-CPU array for device-level aggregation */
struct {
    __uint(type, BPF_MAP_TYPE_PERCPU_ARRAY);
    __uint(max_entries, GPU_MAX_DEVICES);
    __type(key, __u32);
    __type(value, struct gpu_device_stats);
} gpu_device_stats_map SEC(".maps");

/* Ring buffer for streaming events to userspace */
struct {
    __uint(type, BPF_MAP_TYPE_RINGBUF);
    __uint(max_entries, GPU_RINGBUF_SIZE);
} gpu_events_ringbuf SEC(".maps");

/* Configuration map - single entry for runtime config */
struct {
    __uint(type, BPF_MAP_TYPE_ARRAY);
    __uint(max_entries, 1);
    __type(key, __u32);
    __type(value, struct gpu_config);
} gpu_config_map SEC(".maps");

/* PID to device mapping - tracks which device a process is using */
struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, GPU_MAX_PROCS);
    __type(key, __u32);  /* PID */
    __type(value, __u32); /* Device ID */
} gpu_pid_device_map SEC(".maps");

/*
 * Helper macros for eBPF programs
 */

/* Get current timestamp in nanoseconds */
#define GPU_GET_NS() bpf_ktime_get_ns()

/* Check if monitoring is enabled */
static __always_inline int gpu_is_enabled(void)
{
    __u32 key = 0;
    struct gpu_config *cfg;

    cfg = bpf_map_lookup_elem(&gpu_config_map, &key);
    if (!cfg)
        return 1;  /* Default enabled if no config */

    return cfg->enabled;
}

/* Check if we should sample this event (for high-throughput scenarios) */
static __always_inline int gpu_should_sample(void)
{
    __u32 key = 0;
    struct gpu_config *cfg;

    cfg = bpf_map_lookup_elem(&gpu_config_map, &key);
    if (!cfg || cfg->sampling_rate == 0 || cfg->sampling_rate == 1)
        return 1;  /* Always sample if no config or 100% rate */

    /* Simple sampling based on random value */
    return (bpf_get_prandom_u32() % cfg->sampling_rate) == 0;
}

/* Submit event to ring buffer if enabled */
static __always_inline int gpu_submit_event(struct gpu_event *evt)
{
    __u32 key = 0;
    struct gpu_config *cfg;

    cfg = bpf_map_lookup_elem(&gpu_config_map, &key);
    if (cfg && !cfg->ringbuf_enabled)
        return 0;

    return bpf_ringbuf_output(&gpu_events_ringbuf, evt, sizeof(*evt), 0);
}

/* Update process statistics */
static __always_inline struct gpu_proc_stats *
gpu_get_or_create_proc_stats(__u32 pid, __u32 device_id)
{
    struct gpu_proc_key key = {
        .pid = pid,
        .device_id = device_id,
    };
    struct gpu_proc_stats *stats;
    struct gpu_proc_stats new_stats = {0};

    stats = bpf_map_lookup_elem(&gpu_proc_stats_map, &key);
    if (stats)
        return stats;

    /* Create new entry */
    new_stats.first_seen_ns = GPU_GET_NS();
    new_stats.active = 1;

    bpf_map_update_elem(&gpu_proc_stats_map, &key, &new_stats, BPF_NOEXIST);
    
    /* CRITICAL: Register PID in device map for exit hook cleanup
     * Without this, tracepoint_sched_process_exit won't find the process! */
    bpf_map_update_elem(&gpu_pid_device_map, &pid, &device_id, BPF_ANY);
    
    return bpf_map_lookup_elem(&gpu_proc_stats_map, &key);
}

/*
 * GPU Device-Side Helpers (Phase 1 MVP with bpftime)
 * 
 * These helpers are provided by bpftime for GPU kernel instrumentation.
 * They execute INSIDE GPU kernels and provide access to GPU-specific context.
 * 
 * Define GPU_DEVICE_HELPERS_AVAILABLE when compiling with bpftime support.
 */

#ifdef GPU_DEVICE_HELPERS_AVAILABLE

/* Helper IDs for bpftime GPU helpers (from bpftime documentation) */
#define BPF_FUNC_ebpf_puts          501  /* Print from GPU kernel */
#define BPF_FUNC_bpf_get_globaltimer 502  /* GPU global timer (ns) */
#define BPF_FUNC_bpf_get_block_idx  503  /* CUDA blockIdx */
#define BPF_FUNC_bpf_get_block_dim  504  /* CUDA blockDim */
#define BPF_FUNC_bpf_get_thread_idx 505  /* CUDA threadIdx */
#define BPF_FUNC_bpf_gpu_membar     506  /* GPU memory barrier */

/* GPU Helper Function Declarations
 * These will be linked by bpftime at runtime when attaching to GPU kernels
 */

/* Print string from GPU kernel to host console
 * Usage: ebpf_puts("Thread 0 executing\n");
 */
static int (*ebpf_puts)(const char *str) = (void *)BPF_FUNC_ebpf_puts;

/* Read GPU global timer (nanosecond precision)
 * Returns: Current GPU timestamp in nanoseconds
 * Usage: u64 ts = bpf_get_globaltimer();
 */
static __u64 (*bpf_get_globaltimer)(void) = (void *)BPF_FUNC_bpf_get_globaltimer;

/* Get CUDA block indices (blockIdx.x, blockIdx.y, blockIdx.z)
 * Usage: 
 *   u64 bx, by, bz;
 *   bpf_get_block_idx(&bx, &by, &bz);
 */
static int (*bpf_get_block_idx)(__u64 *x, __u64 *y, __u64 *z) = (void *)BPF_FUNC_bpf_get_block_idx;

/* Get CUDA block dimensions (blockDim.x, blockDim.y, blockDim.z)
 * Usage:
 *   u64 dx, dy, dz;
 *   bpf_get_block_dim(&dx, &dy, &dz);
 */
static int (*bpf_get_block_dim)(__u64 *x, __u64 *y, __u64 *z) = (void *)BPF_FUNC_bpf_get_block_dim;

/* Get CUDA thread indices (threadIdx.x, threadIdx.y, threadIdx.z)
 * Usage:
 *   u64 tx, ty, tz;
 *   bpf_get_thread_idx(&tx, &ty, &tz);
 */
static int (*bpf_get_thread_idx)(__u64 *x, __u64 *y, __u64 *z) = (void *)BPF_FUNC_bpf_get_thread_idx;

/* Execute GPU memory barrier (membar.sys)
 * Ensures memory operations are visible across threads
 * Usage: bpf_gpu_membar();
 */
static void (*bpf_gpu_membar)(void) = (void *)BPF_FUNC_bpf_gpu_membar;

#endif /* GPU_DEVICE_HELPERS_AVAILABLE */

#endif /* __GPU_KERN_CDEFS_H__ */
