/*
 * gpu_trace_events.h: Unified GPU Event Structures
 * Copyright (c) 2024-2025 LoxiLB Authors
 *
 * SPDX-License-Identifier: (GPL-2.0 OR BSD-2-Clause)
 *
 * Phase 1: CPU-side CUDA Runtime API tracing event structures
 * Shared between BPF programs and userspace
 */

#ifndef __GPU_TRACE_EVENTS_H
#define __GPU_TRACE_EVENTS_H

/*
 * Type definitions for different compilation contexts:
 * 1. BPF programs: vmlinux.h provides types (check __bpf__ or __BPF__)
 * 2. Kernel modules: linux/types.h provides types
 * 3. Userspace: stdint.h provides types
 */
#if defined(__BPF__) || defined(__bpf__)
/* BPF context: vmlinux.h already included, types defined */
#elif defined(__KERNEL__)
#include <linux/types.h>
#else
/* Userspace context */
#include <stdint.h>
typedef uint64_t u64;
typedef uint32_t u32;
typedef int32_t  s32;
typedef uint8_t  u8;
#endif

/* ============================================================
 * Event Types (CPU-side and GPU-side)
 * ============================================================ */
enum gpu_event_type {
    /* CPU-side CUDA Runtime API events (Phase 1) */
    GPU_EVENT_MALLOC        = 1,
    GPU_EVENT_FREE          = 2,
    GPU_EVENT_MALLOC_ASYNC  = 3,
    GPU_EVENT_FREE_ASYNC    = 4,
    GPU_EVENT_MALLOC_HOST   = 5,
    GPU_EVENT_FREE_HOST     = 6,
    GPU_EVENT_MEM_INFO      = 7,

    /* Transfer operations */
    GPU_EVENT_MEMCPY        = 10,
    GPU_EVENT_MEMCPY_ASYNC  = 11,
    GPU_EVENT_MEMSET        = 12,
    GPU_EVENT_MEMSET_ASYNC  = 13,

    /* Kernel operations */
    GPU_EVENT_KERNEL_LAUNCH = 20,
    GPU_EVENT_SET_DEVICE    = 21,

    /* Synchronization operations */
    GPU_EVENT_DEVICE_SYNC   = 30,
    GPU_EVENT_STREAM_SYNC   = 31,
    GPU_EVENT_EVENT_SYNC    = 32,

    /* Process lifecycle events */
    GPU_EVENT_PROCESS_EXIT  = 40,

    /* GPU-side kernel execution events (Phase 2) */
    GPU_EVENT_KERNEL_ENTRY     = 100,
    GPU_EVENT_KERNEL_EXIT      = 101,
    GPU_EVENT_WARP_DIVERGENCE  = 102,

    /* Diagnostic events */
    GPU_EVENT_LEAK_DETECTED    = 200,
    GPU_EVENT_ERROR            = 201,
};

/* cudaMemcpyKind enum values (from CUDA) */
enum cuda_memcpy_kind {
    CUDA_MEMCPY_H2H = 0, /* Host to Host */
    CUDA_MEMCPY_H2D = 1, /* Host to Device */
    CUDA_MEMCPY_D2H = 2, /* Device to Host */
    CUDA_MEMCPY_D2D = 3, /* Device to Device */
    CUDA_MEMCPY_DEFAULT = 4, /* Unified memory */
};

/* ============================================================
 * Memory Allocation Tracking Structure
 * Key: ptr address, used for leak detection
 * ============================================================ */
struct mem_alloc_info {
    u64 size;           /* Allocation size in bytes */
    u64 timestamp;      /* When allocated (ns) */
    u32 pid;            /* Process that allocated */
    u32 tid;            /* Thread that allocated */
    u64 correlation_id; /* Link to operations using this memory */
    u32 device_id;      /* Which GPU device */
    u8  is_async;       /* cudaMallocAsync flag */
    u8  is_host;        /* cudaMallocHost flag */
    u8  reserved[2];
};

/* ============================================================
 * Kernel Launch Correlation Structure
 * Used to link cudaLaunchKernel → GPU kernel execution
 * ============================================================ */
struct kernel_launch_info {
    u64 func_ptr;       /* Kernel function pointer */
    u64 timestamp_ns;   /* CPU-side launch timestamp */
    u32 pid;
    u32 tid;
    u32 grid_x, grid_y, grid_z;    /* Grid dimensions */
    u32 block_x, block_y, block_z; /* Block dimensions */
    u32 shared_mem;     /* Shared memory size */
    u64 stream;         /* CUDA stream */
};

/* ============================================================
 * Unified Event Structure (256 bytes max)
 * Used for ring buffer events
 * ============================================================ */
struct gpu_trace_event {
    /* Header (40 bytes) */
    u64 timestamp_ns;     /* bpf_ktime_get_ns() */
    u32 event_type;       /* enum gpu_event_type */
    u32 pid;
    u32 tid;
    u32 device_id;
    s32 error_code;       /* cudaError_t return value (-1 for N/A) */
    u32 flags;            /* Event-specific flags */
    u64 correlation_id;   /* Links API call → kernel execution */

    /* Payload (216 bytes max) */
    union {
        /* Memory operations (malloc/free) */
        struct {
            u64 ptr;       /* Device pointer */
            u64 size;      /* Allocation size */
            u64 stream;    /* For async operations (0 = sync) */
            u64 duration_ns; /* Duration for exit probes */
        } memory;

        /* Transfer operations (memcpy/memset) */
        struct {
            u64 dst;
            u64 src;
            u64 count;     /* Bytes transferred */
            u32 kind;      /* enum cuda_memcpy_kind */
            u32 reserved;
            u64 stream;
            u64 duration_ns; /* Filled at exit probe */
        } memcpy;

        /* Memset operations */
        struct {
            u64 devPtr;
            u32 value;
            u32 reserved;
            u64 count;     /* Bytes to set */
            u64 stream;
            u64 duration_ns;
        } memset;

        /* Kernel launch */
        struct {
            u64 func_ptr;  /* Kernel function pointer */
            u32 grid_x, grid_y, grid_z;
            u32 block_x, block_y, block_z;
            u32 shared_mem;
            u32 reserved;
            u64 stream;
        } kernel;

        /* Synchronization */
        struct {
            u64 stream;    /* 0 for device sync */
            u64 event;     /* For event sync (0 for stream/device sync) */
            u64 duration_ns;
        } sync;

        /* Device info (cudaSetDevice, cudaMemGetInfo) */
        struct {
            u32 device;
            u32 reserved;
            u64 free_bytes;  /* For MemGetInfo */
            u64 total_bytes; /* For MemGetInfo */
        } device;

        /* GPU kernel execution (Phase 2) */
        struct {
            u64 block_idx_x, block_idx_y, block_idx_z;
            u64 thread_idx_x, thread_idx_y, thread_idx_z;
            u64 duration_cycles; /* GPU cycles */
        } gpu_kernel;

        /* Leak detection event */
        struct {
            u64 ptr;
            u64 size;
            u64 alloc_timestamp;
            u64 age_ns;
        } leak;

        /* Raw data for extensibility */
        u8 raw_data[216];
    } data;
};

/* Ring buffer size */
/*
 * Ring buffer size - reduced for bpftime compatibility.
 * bpftime has limited shared memory by default (BPFTIME_SHM_MEMORY_MB).
 * For production kernel eBPF, increase to 16MB.
 */
#define GPU_TRACE_RINGBUF_SIZE (256 * 1024) /* 256KB for bpftime, increase for kernel */

/* Map sizes */
/* Map sizes - reduced for bpftime compatibility */
#define GPU_TRACE_MAX_ALLOCS       1024  /* Was 10240 */
#define GPU_TRACE_MAX_PENDING      512   /* Was 4096 */
#define GPU_TRACE_MAX_CORRELATIONS 256   /* Was 1024 */
#define GPU_TRACE_MAX_DEVICES      16

#endif /* __GPU_TRACE_EVENTS_H */
