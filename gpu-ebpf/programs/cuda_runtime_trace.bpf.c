/*
 * cuda_runtime_trace.bpf.c: CPU-Side CUDA Runtime API Tracing
 * Copyright (c) 2024-2025 LoxiLB Authors
 *
 * SPDX-License-Identifier: (GPL-2.0 OR BSD-2-Clause)
 *
 * Phase 1: Production-grade CUDA Runtime API monitoring
 *
 * This eBPF program uses uprobes on libcudart.so to trace:
 * - Memory operations: cudaMalloc, cudaFree, cudaMallocAsync, etc.
 * - Transfer operations: cudaMemcpy, cudaMemcpyAsync, cudaMemset, etc.
 * - Kernel launches: cudaLaunchKernel
 * - Synchronization: cudaDeviceSynchronize, cudaStreamSynchronize, etc.
 */

#include "vmlinux.h"
#include <bpf/bpf_helpers.h>
#include <bpf/bpf_tracing.h>
#include <bpf/bpf_core_read.h>

#include "gpu_trace_events.h"

/* ============================================================
 * Compilation Configuration
 * ============================================================ */
/* Minimum allocation size to track (bytes) */
const volatile u64 min_alloc_size = 0;

/* ============================================================
 * BPF Maps
 * ============================================================ */

/* Ring buffer for streaming events to userspace */
struct {
    __uint(type, BPF_MAP_TYPE_RINGBUF);
    __uint(max_entries, GPU_TRACE_RINGBUF_SIZE);
} events SEC(".maps");

/* Active memory allocations (for leak detection)
 * Key: ptr address, Value: mem_alloc_info */
struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, GPU_TRACE_MAX_ALLOCS);
    __type(key, u64);
    __type(value, struct mem_alloc_info);
} mem_alloc_map SEC(".maps");

/* Pending malloc operations (entry → exit correlation)
 * Key: tid, Value: malloc context */
struct malloc_pending_ctx {
    u64 size;
    u64 timestamp_ns;
    u32 pid;
    u32 tid;
    u8  is_async;
    u8  is_host;
    u8  reserved[2];
    u64 stream;
};

struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, GPU_TRACE_MAX_PENDING);
    __type(key, u64);
    __type(value, struct malloc_pending_ctx);
} malloc_pending SEC(".maps");

/* Pending memcpy operations */
struct memcpy_pending_ctx {
    u64 dst;
    u64 src;
    u64 count;
    u32 kind;
    u32 reserved;
    u64 stream;
    u64 timestamp_ns;
    u32 pid;
    u32 tid;
    u8  is_async;
    u8  reserved2[3];
};

struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, GPU_TRACE_MAX_PENDING);
    __type(key, u64);
    __type(value, struct memcpy_pending_ctx);
} memcpy_pending SEC(".maps");

/* Pending memset operations */
struct memset_pending_ctx {
    u64 devPtr;
    u32 value;
    u32 reserved;
    u64 count;
    u64 stream;
    u64 timestamp_ns;
    u32 pid;
    u32 tid;
    u8  is_async;
    u8  reserved2[3];
};

struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, GPU_TRACE_MAX_PENDING);
    __type(key, u64);
    __type(value, struct memset_pending_ctx);
} memset_pending SEC(".maps");

/* Pending sync operations */
struct sync_pending_ctx {
    u64 timestamp_ns;
    u64 stream;
    u64 event;
    u32 pid;
    u32 tid;
};

struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, GPU_TRACE_MAX_PENDING);
    __type(key, u64);
    __type(value, struct sync_pending_ctx);
} sync_pending SEC(".maps");

/* Driver API pending allocation context (cuMemAlloc_v2, cuMemAllocManaged)
 * Saves PARM1 (dptr_pp = pointer to CUdeviceptr*) so the uretprobe can
 * bpf_probe_read_user(*dptr_pp) to recover the allocated device address. */
struct driver_malloc_ctx {
    u64 dptr_pp;        /* PARM1: address of CUdeviceptr* */
    u64 size;           /* PARM2: requested allocation size (bytes) */
    u64 timestamp_ns;
    u32 pid;
    u32 tid;
};

/* Pending Driver API malloc operations (cuMemAlloc_v2, cuMemAllocManaged)
 * Key: pid_tgid (u64), Value: driver_malloc_ctx */
struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, GPU_TRACE_MAX_PENDING);
    __type(key, u64);
    __type(value, struct driver_malloc_ctx);
} cu_malloc_pending SEC(".maps");

/* Active Driver API allocations for free-side size lookup
 * Key: CUdeviceptr value (u64), Value: allocation size (u64) */
struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, GPU_TRACE_MAX_ALLOCS);
    __type(key, u64);
    __type(value, u64);
} driver_alloc_map SEC(".maps");

/* Kernel launch correlation (for Phase 2 GPU-side linking)
 * Key: correlation_id, Value: kernel_launch_info */
struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, GPU_TRACE_MAX_CORRELATIONS);
    __type(key, u64);
    __type(value, struct kernel_launch_info);
} correlation_map SEC(".maps");

/* Per-thread current device ID (Multi-GPU support)
 * Key: tid, Value: device_id */
struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, GPU_TRACE_MAX_PENDING);
    __type(key, u32);
    __type(value, u32);
} device_context_map SEC(".maps");

/* Tracked PIDs (processes that have made CUDA calls)
 * Key: pid, Value: 1 (just a flag)
 * This allows us to filter process exit events to only GPU processes */
struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, GPU_TRACE_MAX_PENDING);
    __type(key, u32);
    __type(value, u8);
} tracked_pids SEC(".maps");

/* Phase 2.1 METRICS-01a: pending-launch queue for launch->sync pairing (D-03).
 * Key: (pid, tid, stream) -- tid-in-key disambiguates per-thread default stream
 * aliasing to 0 (RESEARCH.md Pitfall 3). Value: (func_ptr, ts_start).
 * max_entries = 4096 sized for ~32 vLLM workers * 128 in-flight launches. */
struct pending_launch_key {
    u32 pid;
    u32 tid;
    u64 stream;    /* 0 = default / per-thread default */
};

struct pending_launch_val {
    u64 func_ptr;
    u64 ts_start;
};

struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, 4096);
    __type(key, struct pending_launch_key);
    __type(value, struct pending_launch_val);
} pending_launches SEC(".maps");

/* Phase 2.1 METRICS-01a/b/c: kernel-level aggregate (D-05).
 * Key: (pid, func_ptr) -- userspace resolves func_ptr to demangled symbol at
 * scrape time via kernel_symbolizer (RESEARCH.md Open Question #1, landed in
 * Plan 03). Shared HASH (not per-CPU) because sync uprobes are low rate.
 * Value: {launch_count, total_exec_time_ns, last_exit_time_ns}. */
struct kernel_agg_key {
    u32 pid;
    u32 _pad;      /* align func_ptr to 8 */
    u64 func_ptr;
};

struct kernel_agg_val {
    u64 launch_count;
    u64 total_exec_time_ns;
    u64 last_exit_time_ns;
};

struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, 4096);
    __type(key, struct kernel_agg_key);
    __type(value, struct kernel_agg_val);
} kernel_agg SEC(".maps");

/* Statistics counters (per-CPU for performance) */
struct trace_stats {
    u64 events_total;
    u64 events_dropped;
    u64 malloc_count;
    u64 free_count;
    u64 memcpy_count;
    u64 kernel_launch_count;
    u64 sync_count;
};

struct {
    __uint(type, BPF_MAP_TYPE_PERCPU_ARRAY);
    __uint(max_entries, 1);
    __type(key, u32);
    __type(value, struct trace_stats);
} stats SEC(".maps");

/* ============================================================
 * Helper Functions
 * ============================================================ */

/* Get current device ID for a thread */
static __always_inline u32 get_current_device(u32 tid)
{
    u32 *device = bpf_map_lookup_elem(&device_context_map, &tid);
    return device ? *device : 0; /* Default device 0 */
}

/* Generate correlation ID from PID and timestamp */
static __always_inline u64 generate_correlation_id(u32 pid, u64 timestamp_ns)
{
    return ((u64)pid << 32) | (timestamp_ns & 0xFFFFFFFF);
}

/* Mark a PID as tracked (has made CUDA calls) */
static __always_inline void mark_pid_tracked(u32 pid)
{
    u8 tracked = 1;
    bpf_map_update_elem(&tracked_pids, &pid, &tracked, BPF_ANY);
}

/* Check if a PID is tracked */
static __always_inline bool is_pid_tracked(u32 pid)
{
    u8 *tracked = bpf_map_lookup_elem(&tracked_pids, &pid);
    return tracked != NULL;
}

/* ============================================================
 * Memory Operations: cudaMalloc / cudaFree
 * ============================================================ */

/*
 * cudaError_t cudaMalloc(void **devPtr, size_t size)
 *
 * Entry probe: Capture size and timestamp
 * Exit probe: Read allocated pointer and track allocation
 */
SEC("uprobe/cudaMalloc")
int trace_cuda_malloc_entry(struct pt_regs *ctx)
{
    u64 pid_tgid = bpf_get_current_pid_tgid();
    u32 pid = pid_tgid >> 32;
    u32 tid = pid_tgid & 0xFFFFFFFF;

    /* Mark this PID as tracked (making CUDA calls) */
    mark_pid_tracked(pid);

    /* Get size parameter (2nd argument) */
    u64 size = (u64)PT_REGS_PARM2(ctx);

    /* Filter small allocations if configured */
    if (min_alloc_size > 0 && size < min_alloc_size)
        return 0;

    struct malloc_pending_ctx mctx = {};
    mctx.size = size;
    mctx.timestamp_ns = bpf_ktime_get_ns();
    mctx.pid = pid;
    mctx.tid = tid;
    mctx.is_async = 0;
    mctx.is_host = 0;
    mctx.stream = 0;

    bpf_map_update_elem(&malloc_pending, &pid_tgid, &mctx, BPF_ANY);
    return 0;
}

SEC("uretprobe/cudaMalloc")
int trace_cuda_malloc_exit(struct pt_regs *ctx)
{
    u64 pid_tgid = bpf_get_current_pid_tgid();
    struct malloc_pending_ctx *mctx = bpf_map_lookup_elem(&malloc_pending, &pid_tgid);

    if (!mctx)
        return 0;

    /* Get return value (cudaError_t) */
    int ret = (int)PT_REGS_RC(ctx);
    u64 now = bpf_ktime_get_ns();

    /* Read devPtr from first parameter (passed by reference) */
    void *devPtr_addr;
    u64 devPtr = 0;

    /* Note: In uretprobe, we need to read from saved registers or use
     * bpf_get_func_arg if available. For simplicity, we use a workaround
     * by reading the value that should have been written */

    /* For cudaMalloc, on success (ret == 0), the pointer is valid */
    if (ret == 0) {
        /* Track allocation in mem_alloc_map */
        struct mem_alloc_info info = {};
        info.size = mctx->size;
        info.timestamp = mctx->timestamp_ns;
        info.pid = mctx->pid;
        info.tid = mctx->tid;
        info.correlation_id = generate_correlation_id(mctx->pid, mctx->timestamp_ns);
        info.device_id = get_current_device(mctx->tid);
        info.is_async = 0;
        info.is_host = 0;

        /* Note: We can't easily get devPtr in uretprobe.
         * For production, consider using bpf_get_func_arg or
         * reading from saved context. For now, we emit event
         * without tracking in map (userspace will correlate) */

        /* Emit event to ring buffer */
        struct gpu_trace_event *evt = bpf_ringbuf_reserve(&events, sizeof(*evt), 0);
        if (evt) {
            evt->timestamp_ns = now;
            evt->event_type = GPU_EVENT_MALLOC;
            evt->pid = mctx->pid;
            evt->tid = mctx->tid;
            evt->device_id = info.device_id;
            evt->error_code = ret;
            evt->correlation_id = info.correlation_id;
            evt->flags = 0;
            evt->data.memory.ptr = 0; /* To be filled by userspace via /proc */
            evt->data.memory.size = mctx->size;
            evt->data.memory.stream = 0;
            evt->data.memory.duration_ns = now - mctx->timestamp_ns;

            bpf_ringbuf_submit(evt, 0);
        }

        /* Update statistics */
        u32 key = 0;
        struct trace_stats *s = bpf_map_lookup_elem(&stats, &key);
        if (s) {
            __sync_fetch_and_add(&s->malloc_count, 1);
            __sync_fetch_and_add(&s->events_total, 1);
        }
    }

    bpf_map_delete_elem(&malloc_pending, &pid_tgid);
    return 0;
}

/*
 * cudaError_t cudaFree(void *devPtr)
 *
 * Entry probe only: Track deallocation to match with alloc
 */
SEC("uprobe/cudaFree")
int trace_cuda_free_entry(struct pt_regs *ctx)
{
    u64 pid_tgid = bpf_get_current_pid_tgid();
    u32 pid = pid_tgid >> 32;
    u32 tid = pid_tgid & 0xFFFFFFFF;

    /* Mark this PID as tracked */
    mark_pid_tracked(pid);

    /* Get devPtr parameter */
    u64 devPtr = (u64)PT_REGS_PARM1(ctx);

    if (devPtr == 0)
        return 0;

    u64 now = bpf_ktime_get_ns();

    /* Look up allocation info */
    struct mem_alloc_info *info = bpf_map_lookup_elem(&mem_alloc_map, &devPtr);
    u64 size = info ? info->size : 0;
    u64 correlation_id = info ? info->correlation_id : 0;

    /* Remove from allocation map */
    bpf_map_delete_elem(&mem_alloc_map, &devPtr);

    /* Emit event */
    struct gpu_trace_event *evt = bpf_ringbuf_reserve(&events, sizeof(*evt), 0);
    if (evt) {
        evt->timestamp_ns = now;
        evt->event_type = GPU_EVENT_FREE;
        evt->pid = pid;
        evt->tid = tid;
        evt->device_id = get_current_device(tid);
        evt->error_code = -1; /* Unknown until exit */
        evt->correlation_id = correlation_id;
        evt->flags = 0;
        evt->data.memory.ptr = devPtr;
        evt->data.memory.size = size;
        evt->data.memory.stream = 0;
        evt->data.memory.duration_ns = 0;

        bpf_ringbuf_submit(evt, 0);
    }

    /* Update statistics */
    u32 key = 0;
    struct trace_stats *s = bpf_map_lookup_elem(&stats, &key);
    if (s) {
        __sync_fetch_and_add(&s->free_count, 1);
        __sync_fetch_and_add(&s->events_total, 1);
    }

    return 0;
}

/* ============================================================
 * Async Memory Operations: cudaMallocAsync / cudaFreeAsync
 * ============================================================ */

/*
 * cudaError_t cudaMallocAsync(void **devPtr, size_t size, cudaStream_t stream)
 */
SEC("uprobe/cudaMallocAsync")
int trace_cuda_malloc_async_entry(struct pt_regs *ctx)
{
    u64 pid_tgid = bpf_get_current_pid_tgid();
    u32 pid = pid_tgid >> 32;
    u32 tid = pid_tgid & 0xFFFFFFFF;

    u64 size = (u64)PT_REGS_PARM2(ctx);
    u64 stream = (u64)PT_REGS_PARM3(ctx);

    if (min_alloc_size > 0 && size < min_alloc_size)
        return 0;

    struct malloc_pending_ctx mctx = {};
    mctx.size = size;
    mctx.timestamp_ns = bpf_ktime_get_ns();
    mctx.pid = pid;
    mctx.tid = tid;
    mctx.is_async = 1;
    mctx.is_host = 0;
    mctx.stream = stream;

    bpf_map_update_elem(&malloc_pending, &pid_tgid, &mctx, BPF_ANY);
    return 0;
}

SEC("uretprobe/cudaMallocAsync")
int trace_cuda_malloc_async_exit(struct pt_regs *ctx)
{
    u64 pid_tgid = bpf_get_current_pid_tgid();
    struct malloc_pending_ctx *mctx = bpf_map_lookup_elem(&malloc_pending, &pid_tgid);

    if (!mctx)
        return 0;

    int ret = (int)PT_REGS_RC(ctx);
    u64 now = bpf_ktime_get_ns();

    if (ret == 0) {
        struct gpu_trace_event *evt = bpf_ringbuf_reserve(&events, sizeof(*evt), 0);
        if (evt) {
            evt->timestamp_ns = now;
            evt->event_type = GPU_EVENT_MALLOC_ASYNC;
            evt->pid = mctx->pid;
            evt->tid = mctx->tid;
            evt->device_id = get_current_device(mctx->tid);
            evt->error_code = ret;
            evt->correlation_id = generate_correlation_id(mctx->pid, mctx->timestamp_ns);
            evt->flags = 0;
            evt->data.memory.ptr = 0;
            evt->data.memory.size = mctx->size;
            evt->data.memory.stream = mctx->stream;
            evt->data.memory.duration_ns = now - mctx->timestamp_ns;

            bpf_ringbuf_submit(evt, 0);
        }
    }

    bpf_map_delete_elem(&malloc_pending, &pid_tgid);
    return 0;
}

/*
 * cudaError_t cudaFreeAsync(void *devPtr, cudaStream_t stream)
 */
SEC("uprobe/cudaFreeAsync")
int trace_cuda_free_async_entry(struct pt_regs *ctx)
{
    u64 pid_tgid = bpf_get_current_pid_tgid();
    u32 pid = pid_tgid >> 32;
    u32 tid = pid_tgid & 0xFFFFFFFF;

    u64 devPtr = (u64)PT_REGS_PARM1(ctx);
    u64 stream = (u64)PT_REGS_PARM2(ctx);

    if (devPtr == 0)
        return 0;

    u64 now = bpf_ktime_get_ns();

    struct mem_alloc_info *info = bpf_map_lookup_elem(&mem_alloc_map, &devPtr);
    u64 size = info ? info->size : 0;
    u64 correlation_id = info ? info->correlation_id : 0;

    bpf_map_delete_elem(&mem_alloc_map, &devPtr);

    struct gpu_trace_event *evt = bpf_ringbuf_reserve(&events, sizeof(*evt), 0);
    if (evt) {
        evt->timestamp_ns = now;
        evt->event_type = GPU_EVENT_FREE_ASYNC;
        evt->pid = pid;
        evt->tid = tid;
        evt->device_id = get_current_device(tid);
        evt->error_code = -1;
        evt->correlation_id = correlation_id;
        evt->flags = 0;
        evt->data.memory.ptr = devPtr;
        evt->data.memory.size = size;
        evt->data.memory.stream = stream;
        evt->data.memory.duration_ns = 0;

        bpf_ringbuf_submit(evt, 0);
    }

    return 0;
}

/* ============================================================
 * Host Memory Operations: cudaMallocHost / cudaFreeHost
 * ============================================================ */

SEC("uprobe/cudaMallocHost")
int trace_cuda_malloc_host_entry(struct pt_regs *ctx)
{
    u64 pid_tgid = bpf_get_current_pid_tgid();
    u32 pid = pid_tgid >> 32;
    u32 tid = pid_tgid & 0xFFFFFFFF;

    u64 size = (u64)PT_REGS_PARM2(ctx);

    struct malloc_pending_ctx mctx = {};
    mctx.size = size;
    mctx.timestamp_ns = bpf_ktime_get_ns();
    mctx.pid = pid;
    mctx.tid = tid;
    mctx.is_async = 0;
    mctx.is_host = 1;
    mctx.stream = 0;

    bpf_map_update_elem(&malloc_pending, &pid_tgid, &mctx, BPF_ANY);
    return 0;
}

SEC("uretprobe/cudaMallocHost")
int trace_cuda_malloc_host_exit(struct pt_regs *ctx)
{
    u64 pid_tgid = bpf_get_current_pid_tgid();
    struct malloc_pending_ctx *mctx = bpf_map_lookup_elem(&malloc_pending, &pid_tgid);

    if (!mctx)
        return 0;

    int ret = (int)PT_REGS_RC(ctx);
    u64 now = bpf_ktime_get_ns();

    if (ret == 0) {
        struct gpu_trace_event *evt = bpf_ringbuf_reserve(&events, sizeof(*evt), 0);
        if (evt) {
            evt->timestamp_ns = now;
            evt->event_type = GPU_EVENT_MALLOC_HOST;
            evt->pid = mctx->pid;
            evt->tid = mctx->tid;
            evt->device_id = get_current_device(mctx->tid);
            evt->error_code = ret;
            evt->correlation_id = generate_correlation_id(mctx->pid, mctx->timestamp_ns);
            evt->flags = 0;
            evt->data.memory.ptr = 0;
            evt->data.memory.size = mctx->size;
            evt->data.memory.stream = 0;
            evt->data.memory.duration_ns = now - mctx->timestamp_ns;

            bpf_ringbuf_submit(evt, 0);
        }
    }

    bpf_map_delete_elem(&malloc_pending, &pid_tgid);
    return 0;
}

SEC("uprobe/cudaFreeHost")
int trace_cuda_free_host_entry(struct pt_regs *ctx)
{
    u64 pid_tgid = bpf_get_current_pid_tgid();
    u32 pid = pid_tgid >> 32;
    u32 tid = pid_tgid & 0xFFFFFFFF;

    u64 ptr = (u64)PT_REGS_PARM1(ctx);
    u64 now = bpf_ktime_get_ns();

    if (ptr == 0)
        return 0;

    struct gpu_trace_event *evt = bpf_ringbuf_reserve(&events, sizeof(*evt), 0);
    if (evt) {
        evt->timestamp_ns = now;
        evt->event_type = GPU_EVENT_FREE_HOST;
        evt->pid = pid;
        evt->tid = tid;
        evt->device_id = get_current_device(tid);
        evt->error_code = -1;
        evt->correlation_id = 0;
        evt->flags = 0;
        evt->data.memory.ptr = ptr;
        evt->data.memory.size = 0;
        evt->data.memory.stream = 0;
        evt->data.memory.duration_ns = 0;

        bpf_ringbuf_submit(evt, 0);
    }

    return 0;
}

/* ============================================================
 * Transfer Operations: cudaMemcpy / cudaMemcpyAsync
 * ============================================================ */

/*
 * cudaError_t cudaMemcpy(void *dst, const void *src, size_t count,
 *                        cudaMemcpyKind kind)
 */
SEC("uprobe/cudaMemcpy")
int trace_cuda_memcpy_entry(struct pt_regs *ctx)
{
    u64 pid_tgid = bpf_get_current_pid_tgid();
    u32 pid = pid_tgid >> 32;
    u32 tid = pid_tgid & 0xFFFFFFFF;

    /* Mark this PID as tracked */
    mark_pid_tracked(pid);

    struct memcpy_pending_ctx mctx = {};
    mctx.dst = (u64)PT_REGS_PARM1(ctx);
    mctx.src = (u64)PT_REGS_PARM2(ctx);
    mctx.count = (u64)PT_REGS_PARM3(ctx);
    mctx.kind = (u32)PT_REGS_PARM4(ctx);
    mctx.stream = 0;
    mctx.timestamp_ns = bpf_ktime_get_ns();
    mctx.pid = pid;
    mctx.tid = tid;
    mctx.is_async = 0;

    bpf_map_update_elem(&memcpy_pending, &pid_tgid, &mctx, BPF_ANY);
    return 0;
}

SEC("uretprobe/cudaMemcpy")
int trace_cuda_memcpy_exit(struct pt_regs *ctx)
{
    u64 pid_tgid = bpf_get_current_pid_tgid();
    struct memcpy_pending_ctx *mctx = bpf_map_lookup_elem(&memcpy_pending, &pid_tgid);

    if (!mctx)
        return 0;

    int ret = (int)PT_REGS_RC(ctx);
    u64 now = bpf_ktime_get_ns();
    u64 duration_ns = now - mctx->timestamp_ns;

    struct gpu_trace_event *evt = bpf_ringbuf_reserve(&events, sizeof(*evt), 0);
    if (evt) {
        evt->timestamp_ns = now;
        evt->event_type = GPU_EVENT_MEMCPY;
        evt->pid = mctx->pid;
        evt->tid = mctx->tid;
        evt->device_id = get_current_device(mctx->tid);
        evt->error_code = ret;
        evt->correlation_id = generate_correlation_id(mctx->pid, mctx->timestamp_ns);
        evt->flags = 0;
        evt->data.memcpy.dst = mctx->dst;
        evt->data.memcpy.src = mctx->src;
        evt->data.memcpy.count = mctx->count;
        evt->data.memcpy.kind = mctx->kind;
        evt->data.memcpy.stream = 0;
        evt->data.memcpy.duration_ns = duration_ns;

        bpf_ringbuf_submit(evt, 0);
    }

    /* Update statistics */
    u32 key = 0;
    struct trace_stats *s = bpf_map_lookup_elem(&stats, &key);
    if (s) {
        __sync_fetch_and_add(&s->memcpy_count, 1);
        __sync_fetch_and_add(&s->events_total, 1);
    }

    bpf_map_delete_elem(&memcpy_pending, &pid_tgid);
    return 0;
}

/*
 * cudaError_t cudaMemcpyAsync(void *dst, const void *src, size_t count,
 *                             cudaMemcpyKind kind, cudaStream_t stream)
 */
SEC("uprobe/cudaMemcpyAsync")
int trace_cuda_memcpy_async_entry(struct pt_regs *ctx)
{
    u64 pid_tgid = bpf_get_current_pid_tgid();
    u32 pid = pid_tgid >> 32;
    u32 tid = pid_tgid & 0xFFFFFFFF;

    struct memcpy_pending_ctx mctx = {};
    mctx.dst = (u64)PT_REGS_PARM1(ctx);
    mctx.src = (u64)PT_REGS_PARM2(ctx);
    mctx.count = (u64)PT_REGS_PARM3(ctx);
    mctx.kind = (u32)PT_REGS_PARM4(ctx);
    mctx.stream = (u64)PT_REGS_PARM5(ctx);
    mctx.timestamp_ns = bpf_ktime_get_ns();
    mctx.pid = pid;
    mctx.tid = tid;
    mctx.is_async = 1;

    bpf_map_update_elem(&memcpy_pending, &pid_tgid, &mctx, BPF_ANY);
    return 0;
}

SEC("uretprobe/cudaMemcpyAsync")
int trace_cuda_memcpy_async_exit(struct pt_regs *ctx)
{
    u64 pid_tgid = bpf_get_current_pid_tgid();
    struct memcpy_pending_ctx *mctx = bpf_map_lookup_elem(&memcpy_pending, &pid_tgid);

    if (!mctx)
        return 0;

    int ret = (int)PT_REGS_RC(ctx);
    u64 now = bpf_ktime_get_ns();
    u64 duration_ns = now - mctx->timestamp_ns;

    struct gpu_trace_event *evt = bpf_ringbuf_reserve(&events, sizeof(*evt), 0);
    if (evt) {
        evt->timestamp_ns = now;
        evt->event_type = GPU_EVENT_MEMCPY_ASYNC;
        evt->pid = mctx->pid;
        evt->tid = mctx->tid;
        evt->device_id = get_current_device(mctx->tid);
        evt->error_code = ret;
        evt->correlation_id = generate_correlation_id(mctx->pid, mctx->timestamp_ns);
        evt->flags = 0;
        evt->data.memcpy.dst = mctx->dst;
        evt->data.memcpy.src = mctx->src;
        evt->data.memcpy.count = mctx->count;
        evt->data.memcpy.kind = mctx->kind;
        evt->data.memcpy.stream = mctx->stream;
        evt->data.memcpy.duration_ns = duration_ns;

        bpf_ringbuf_submit(evt, 0);
    }

    bpf_map_delete_elem(&memcpy_pending, &pid_tgid);
    return 0;
}

/* ============================================================
 * Memset Operations: cudaMemset / cudaMemsetAsync
 * ============================================================ */

/*
 * cudaError_t cudaMemset(void *devPtr, int value, size_t count)
 */
SEC("uprobe/cudaMemset")
int trace_cuda_memset_entry(struct pt_regs *ctx)
{
    u64 pid_tgid = bpf_get_current_pid_tgid();
    u32 pid = pid_tgid >> 32;
    u32 tid = pid_tgid & 0xFFFFFFFF;

    struct memset_pending_ctx mctx = {};
    mctx.devPtr = (u64)PT_REGS_PARM1(ctx);
    mctx.value = (u32)PT_REGS_PARM2(ctx);
    mctx.count = (u64)PT_REGS_PARM3(ctx);
    mctx.stream = 0;
    mctx.timestamp_ns = bpf_ktime_get_ns();
    mctx.pid = pid;
    mctx.tid = tid;
    mctx.is_async = 0;

    bpf_map_update_elem(&memset_pending, &pid_tgid, &mctx, BPF_ANY);
    return 0;
}

SEC("uretprobe/cudaMemset")
int trace_cuda_memset_exit(struct pt_regs *ctx)
{
    u64 pid_tgid = bpf_get_current_pid_tgid();
    struct memset_pending_ctx *mctx = bpf_map_lookup_elem(&memset_pending, &pid_tgid);

    if (!mctx)
        return 0;

    int ret = (int)PT_REGS_RC(ctx);
    u64 now = bpf_ktime_get_ns();
    u64 duration_ns = now - mctx->timestamp_ns;

    struct gpu_trace_event *evt = bpf_ringbuf_reserve(&events, sizeof(*evt), 0);
    if (evt) {
        evt->timestamp_ns = now;
        evt->event_type = GPU_EVENT_MEMSET;
        evt->pid = mctx->pid;
        evt->tid = mctx->tid;
        evt->device_id = get_current_device(mctx->tid);
        evt->error_code = ret;
        evt->correlation_id = generate_correlation_id(mctx->pid, mctx->timestamp_ns);
        evt->flags = 0;
        evt->data.memset.devPtr = mctx->devPtr;
        evt->data.memset.value = mctx->value;
        evt->data.memset.count = mctx->count;
        evt->data.memset.stream = 0;
        evt->data.memset.duration_ns = duration_ns;

        bpf_ringbuf_submit(evt, 0);
    }

    bpf_map_delete_elem(&memset_pending, &pid_tgid);
    return 0;
}

/*
 * cudaError_t cudaMemsetAsync(void *devPtr, int value, size_t count,
 *                             cudaStream_t stream)
 */
SEC("uprobe/cudaMemsetAsync")
int trace_cuda_memset_async_entry(struct pt_regs *ctx)
{
    u64 pid_tgid = bpf_get_current_pid_tgid();
    u32 pid = pid_tgid >> 32;
    u32 tid = pid_tgid & 0xFFFFFFFF;

    struct memset_pending_ctx mctx = {};
    mctx.devPtr = (u64)PT_REGS_PARM1(ctx);
    mctx.value = (u32)PT_REGS_PARM2(ctx);
    mctx.count = (u64)PT_REGS_PARM3(ctx);
    mctx.stream = (u64)PT_REGS_PARM4(ctx);
    mctx.timestamp_ns = bpf_ktime_get_ns();
    mctx.pid = pid;
    mctx.tid = tid;
    mctx.is_async = 1;

    bpf_map_update_elem(&memset_pending, &pid_tgid, &mctx, BPF_ANY);
    return 0;
}

SEC("uretprobe/cudaMemsetAsync")
int trace_cuda_memset_async_exit(struct pt_regs *ctx)
{
    u64 pid_tgid = bpf_get_current_pid_tgid();
    struct memset_pending_ctx *mctx = bpf_map_lookup_elem(&memset_pending, &pid_tgid);

    if (!mctx)
        return 0;

    int ret = (int)PT_REGS_RC(ctx);
    u64 now = bpf_ktime_get_ns();
    u64 duration_ns = now - mctx->timestamp_ns;

    struct gpu_trace_event *evt = bpf_ringbuf_reserve(&events, sizeof(*evt), 0);
    if (evt) {
        evt->timestamp_ns = now;
        evt->event_type = GPU_EVENT_MEMSET_ASYNC;
        evt->pid = mctx->pid;
        evt->tid = mctx->tid;
        evt->device_id = get_current_device(mctx->tid);
        evt->error_code = ret;
        evt->correlation_id = generate_correlation_id(mctx->pid, mctx->timestamp_ns);
        evt->flags = 0;
        evt->data.memset.devPtr = mctx->devPtr;
        evt->data.memset.value = mctx->value;
        evt->data.memset.count = mctx->count;
        evt->data.memset.stream = mctx->stream;
        evt->data.memset.duration_ns = duration_ns;

        bpf_ringbuf_submit(evt, 0);
    }

    bpf_map_delete_elem(&memset_pending, &pid_tgid);
    return 0;
}

/* ============================================================
 * Kernel Launch: cudaLaunchKernel
 * ============================================================ */

/*
 * cudaError_t cudaLaunchKernel(const void *func, dim3 gridDim, dim3 blockDim,
 *                              void **args, size_t sharedMem, cudaStream_t stream)
 *
 * Note: dim3 is passed by value as 3 u32s on x86_64
 */
SEC("uprobe/cudaLaunchKernel")
int trace_cuda_launch_kernel_entry(struct pt_regs *ctx)
{
    u64 pid_tgid = bpf_get_current_pid_tgid();
    u32 pid = pid_tgid >> 32;
    u32 tid = pid_tgid & 0xFFFFFFFF;
    u64 timestamp_ns = bpf_ktime_get_ns();

    bpf_printk("[CUDA-KERNEL-DEBUG] cudaLaunchKernel called! PID=%d", pid);

    /* Mark this PID as tracked */
    mark_pid_tracked(pid);

    /* Get kernel function pointer */
    u64 func_ptr = (u64)PT_REGS_PARM1(ctx);

    /* Generate unique correlation ID */
    u64 correlation_id = generate_correlation_id(pid, timestamp_ns);

    /* Store correlation for Phase 2 GPU-side lookup */
    struct kernel_launch_info info = {};
    info.func_ptr = func_ptr;
    info.timestamp_ns = timestamp_ns;
    info.pid = pid;
    info.tid = tid;
    /* Note: Reading dim3 structs from registers is complex on different ABIs
     * For now, we leave grid/block dims as 0 and let userspace correlate */
    info.grid_x = info.grid_y = info.grid_z = 0;
    info.block_x = info.block_y = info.block_z = 0;
    info.shared_mem = 0;
    info.stream = 0;

    bpf_map_update_elem(&correlation_map, &correlation_id, &info, BPF_ANY);

    /* Phase 2.1 METRICS-01a: push to pending_launches for sync-side pairing.
     * Key uses (pid, tid, stream=0) because CUDA stream cannot be read from
     * this canonical wrapper (it's variant-specific: PARM6 for ptsz variants,
     * inside cudaKernelNodeParams struct for ExC variants). Keying on stream=0
     * here accepts one limitation: concurrent streams from the same thread
     * collide on the pending slot; the earlier launch's latency is lost and
     * surfaced via D-04 TTL drop. Per-variant stream extraction is a Phase 6
     * refinement (D-15 scope boundary). */
    struct pending_launch_key plk = { .pid = pid, .tid = tid, .stream = 0 };
    struct pending_launch_val plv = { .func_ptr = func_ptr, .ts_start = timestamp_ns };
    bpf_map_update_elem(&pending_launches, &plk, &plv, BPF_ANY);

    /* Emit launch event */
    struct gpu_trace_event *evt = bpf_ringbuf_reserve(&events, sizeof(*evt), 0);
    if (evt) {
        evt->timestamp_ns = timestamp_ns;
        evt->event_type = GPU_EVENT_KERNEL_LAUNCH;
        evt->pid = pid;
        evt->tid = tid;
        evt->device_id = get_current_device(tid);
        evt->error_code = -1; /* Not known until return */
        evt->correlation_id = correlation_id;
        evt->flags = 0;
        evt->data.kernel.func_ptr = func_ptr;
        evt->data.kernel.grid_x = 0;
        evt->data.kernel.grid_y = 0;
        evt->data.kernel.grid_z = 0;
        evt->data.kernel.block_x = 0;
        evt->data.kernel.block_y = 0;
        evt->data.kernel.block_z = 0;
        evt->data.kernel.shared_mem = 0;
        evt->data.kernel.stream = 0;

        bpf_ringbuf_submit(evt, 0);
    }

    /* Update statistics */
    u32 key = 0;
    struct trace_stats *s = bpf_map_lookup_elem(&stats, &key);
    if (s) {
        __sync_fetch_and_add(&s->kernel_launch_count, 1);
        __sync_fetch_and_add(&s->events_total, 1);
    }

    return 0;
}

/*
 * Modern CUDA variants (CUDA 11.2+)
 * PyTorch/vLLM primarily use these instead of cudaLaunchKernel
 */

/* cudaLaunchKernel_ptsz: Per-thread default stream variant */
SEC("uprobe/cudaLaunchKernel_ptsz")
int trace_cuda_launch_kernel_ptsz_entry(struct pt_regs *ctx)
{
    u64 pid_tgid = bpf_get_current_pid_tgid();
    u32 pid = pid_tgid >> 32;
    bpf_printk("[CUDA-KERNEL-DEBUG] cudaLaunchKernel_ptsz called! PID=%d", pid);
    return trace_cuda_launch_kernel_entry(ctx);
}

/* cudaLaunchKernelExC: Extended configuration variant */
SEC("uprobe/cudaLaunchKernelExC")
int trace_cuda_launch_kernel_exc_entry(struct pt_regs *ctx)
{
    u64 pid_tgid = bpf_get_current_pid_tgid();
    u32 pid = pid_tgid >> 32;
    bpf_printk("[CUDA-KERNEL-DEBUG] cudaLaunchKernelExC called! PID=%d", pid);
    return trace_cuda_launch_kernel_entry(ctx);
}

/* cudaLaunchKernelExC_ptsz: Extended config + per-thread stream */
SEC("uprobe/cudaLaunchKernelExC_ptsz")
int trace_cuda_launch_kernel_exc_ptsz_entry(struct pt_regs *ctx)
{
    return trace_cuda_launch_kernel_entry(ctx);
}

/* __cudaLaunchKernel: Internal variant (sometimes called directly) */
SEC("uprobe/__cudaLaunchKernel")
int trace_cuda_launch_kernel_internal_entry(struct pt_regs *ctx)
{
    u64 pid_tgid = bpf_get_current_pid_tgid();
    u32 pid = pid_tgid >> 32;
    bpf_printk("[CUDA-KERNEL-DEBUG] __cudaLaunchKernel called! PID=%d", pid);
    return trace_cuda_launch_kernel_entry(ctx);
}

/* __cudaLaunchKernel_ptsz: Internal + per-thread stream */
SEC("uprobe/__cudaLaunchKernel_ptsz")
int trace_cuda_launch_kernel_internal_ptsz_entry(struct pt_regs *ctx)
{
    return trace_cuda_launch_kernel_entry(ctx);
}

/* ============================================================
 * CUDA Graph Launch Tracking (vLLM uses this for performance)
 * ============================================================ */

/* cudaGraphLaunch: Launch captured CUDA graph */
SEC("uprobe/cudaGraphLaunch")
int trace_cuda_graph_launch_entry(struct pt_regs *ctx)
{
    u64 pid_tgid = bpf_get_current_pid_tgid();
    u32 pid = pid_tgid >> 32;
    bpf_printk("[CUDA-GRAPH-DEBUG] cudaGraphLaunch called! PID=%d", pid);
    
    // Treat graph launch as a kernel launch for metrics
    return trace_cuda_launch_kernel_entry(ctx);
}

/* cudaGraphLaunch_ptsz: Per-thread stream variant */
SEC("uprobe/cudaGraphLaunch_ptsz")
int trace_cuda_graph_launch_ptsz_entry(struct pt_regs *ctx)
{
    u64 pid_tgid = bpf_get_current_pid_tgid();
    u32 pid = pid_tgid >> 32;
    bpf_printk("[CUDA-GRAPH-DEBUG] cudaGraphLaunch_ptsz called! PID=%d", pid);
    
    // Treat graph launch as a kernel launch for metrics
    return trace_cuda_launch_kernel_entry(ctx);
}

/* ============================================================
 * Device Management: cudaSetDevice
 * ============================================================ */

/*
 * cudaError_t cudaSetDevice(int device)
 *
 * Update per-thread device context
 */
SEC("uprobe/cudaSetDevice")
int trace_cuda_set_device(struct pt_regs *ctx)
{
    u64 pid_tgid = bpf_get_current_pid_tgid();
    u32 pid = pid_tgid >> 32;
    u32 tid = pid_tgid & 0xFFFFFFFF;

    /* Mark this PID as tracked */
    mark_pid_tracked(pid);

    u32 device = (u32)PT_REGS_PARM1(ctx);

    /* Update device context map */
    bpf_map_update_elem(&device_context_map, &tid, &device, BPF_ANY);

    /* Emit event */
    struct gpu_trace_event *evt = bpf_ringbuf_reserve(&events, sizeof(*evt), 0);
    if (evt) {
        evt->timestamp_ns = bpf_ktime_get_ns();
        evt->event_type = GPU_EVENT_SET_DEVICE;
        evt->pid = pid;
        evt->tid = tid;
        evt->device_id = device;
        evt->error_code = -1;
        evt->correlation_id = 0;
        evt->flags = 0;
        evt->data.device.device = device;
        evt->data.device.free_bytes = 0;
        evt->data.device.total_bytes = 0;

        bpf_ringbuf_submit(evt, 0);
    }

    return 0;
}

/* ============================================================
 * Synchronization: cudaDeviceSynchronize / cudaStreamSynchronize
 * ============================================================ */

/* Phase 2.1 METRICS-01a/b/c: shared pair+aggregate helper called from each
 * sync entry uprobe. Looks up pending_launches by (pid, tid, stream), computes
 * delta, updates kernel_agg in place (creates on first observation).
 * Note: bpf_map_lookup_elem returns a pointer into the map; subsequent writes
 * use __sync_fetch_and_add for counters and plain assignment for last_exit_ns
 * (RESEARCH.md Pattern 1 last example). */
static __always_inline void cuda_pair_sync_to_launch(u32 pid, u32 tid, u64 stream)
{
    struct pending_launch_key plk = { .pid = pid, .tid = tid, .stream = stream };
    struct pending_launch_val *plv = bpf_map_lookup_elem(&pending_launches, &plk);
    if (!plv)
        return;

    u64 now = bpf_ktime_get_ns();
    u64 delta = (now >= plv->ts_start) ? (now - plv->ts_start) : 0;
    u64 func_ptr = plv->func_ptr;

    struct kernel_agg_key ak = { .pid = pid, ._pad = 0, .func_ptr = func_ptr };
    struct kernel_agg_val *av = bpf_map_lookup_elem(&kernel_agg, &ak);
    if (av) {
        __sync_fetch_and_add(&av->launch_count, 1);
        __sync_fetch_and_add(&av->total_exec_time_ns, delta);
        av->last_exit_time_ns = now;
    } else {
        struct kernel_agg_val new_av = {
            .launch_count = 1,
            .total_exec_time_ns = delta,
            .last_exit_time_ns = now,
        };
        bpf_map_update_elem(&kernel_agg, &ak, &new_av, BPF_NOEXIST);
    }

    bpf_map_delete_elem(&pending_launches, &plk);
}

/*
 * cudaError_t cudaDeviceSynchronize(void)
 */
SEC("uprobe/cudaDeviceSynchronize")
int trace_cuda_device_sync_entry(struct pt_regs *ctx)
{
    u64 pid_tgid = bpf_get_current_pid_tgid();
    u32 pid = pid_tgid >> 32;
    u32 tid = pid_tgid & 0xFFFFFFFF;

    struct sync_pending_ctx sctx = {};
    sctx.timestamp_ns = bpf_ktime_get_ns();
    sctx.stream = 0;
    sctx.event = 0;
    sctx.pid = pid;
    sctx.tid = tid;

    bpf_map_update_elem(&sync_pending, &pid_tgid, &sctx, BPF_ANY);
    /* Phase 2.1 METRICS-01a: pair against pending_launches (stream=0 for device-wide sync) */
    cuda_pair_sync_to_launch(pid, tid, 0);
    return 0;
}

SEC("uretprobe/cudaDeviceSynchronize")
int trace_cuda_device_sync_exit(struct pt_regs *ctx)
{
    u64 pid_tgid = bpf_get_current_pid_tgid();
    struct sync_pending_ctx *sctx = bpf_map_lookup_elem(&sync_pending, &pid_tgid);

    if (!sctx)
        return 0;

    int ret = (int)PT_REGS_RC(ctx);
    u64 now = bpf_ktime_get_ns();
    u64 duration_ns = now - sctx->timestamp_ns;

    struct gpu_trace_event *evt = bpf_ringbuf_reserve(&events, sizeof(*evt), 0);
    if (evt) {
        evt->timestamp_ns = now;
        evt->event_type = GPU_EVENT_DEVICE_SYNC;
        evt->pid = sctx->pid;
        evt->tid = sctx->tid;
        evt->device_id = get_current_device(sctx->tid);
        evt->error_code = ret;
        evt->correlation_id = generate_correlation_id(sctx->pid, sctx->timestamp_ns);
        evt->flags = 0;
        evt->data.sync.stream = 0;
        evt->data.sync.event = 0;
        evt->data.sync.duration_ns = duration_ns;

        bpf_ringbuf_submit(evt, 0);
    }

    /* Update statistics */
    u32 key = 0;
    struct trace_stats *s = bpf_map_lookup_elem(&stats, &key);
    if (s) {
        __sync_fetch_and_add(&s->sync_count, 1);
        __sync_fetch_and_add(&s->events_total, 1);
    }

    bpf_map_delete_elem(&sync_pending, &pid_tgid);
    return 0;
}

/*
 * cudaError_t cudaStreamSynchronize(cudaStream_t stream)
 */
SEC("uprobe/cudaStreamSynchronize")
int trace_cuda_stream_sync_entry(struct pt_regs *ctx)
{
    u64 pid_tgid = bpf_get_current_pid_tgid();
    u32 pid = pid_tgid >> 32;
    u32 tid = pid_tgid & 0xFFFFFFFF;

    struct sync_pending_ctx sctx = {};
    sctx.timestamp_ns = bpf_ktime_get_ns();
    sctx.stream = (u64)PT_REGS_PARM1(ctx);
    sctx.event = 0;
    sctx.pid = pid;
    sctx.tid = tid;

    bpf_map_update_elem(&sync_pending, &pid_tgid, &sctx, BPF_ANY);
    /* Phase 2.1 METRICS-01a: pair against pending_launches and aggregate */
    cuda_pair_sync_to_launch(pid, tid, (u64)PT_REGS_PARM1(ctx));
    return 0;
}

SEC("uretprobe/cudaStreamSynchronize")
int trace_cuda_stream_sync_exit(struct pt_regs *ctx)
{
    u64 pid_tgid = bpf_get_current_pid_tgid();
    struct sync_pending_ctx *sctx = bpf_map_lookup_elem(&sync_pending, &pid_tgid);

    if (!sctx)
        return 0;

    int ret = (int)PT_REGS_RC(ctx);
    u64 now = bpf_ktime_get_ns();
    u64 duration_ns = now - sctx->timestamp_ns;

    struct gpu_trace_event *evt = bpf_ringbuf_reserve(&events, sizeof(*evt), 0);
    if (evt) {
        evt->timestamp_ns = now;
        evt->event_type = GPU_EVENT_STREAM_SYNC;
        evt->pid = sctx->pid;
        evt->tid = sctx->tid;
        evt->device_id = get_current_device(sctx->tid);
        evt->error_code = ret;
        evt->correlation_id = generate_correlation_id(sctx->pid, sctx->timestamp_ns);
        evt->flags = 0;
        evt->data.sync.stream = sctx->stream;
        evt->data.sync.event = 0;
        evt->data.sync.duration_ns = duration_ns;

        bpf_ringbuf_submit(evt, 0);
    }

    bpf_map_delete_elem(&sync_pending, &pid_tgid);
    return 0;
}

/*
 * cudaError_t cudaEventSynchronize(cudaEvent_t event)
 */
SEC("uprobe/cudaEventSynchronize")
int trace_cuda_event_sync_entry(struct pt_regs *ctx)
{
    u64 pid_tgid = bpf_get_current_pid_tgid();
    u32 pid = pid_tgid >> 32;
    u32 tid = pid_tgid & 0xFFFFFFFF;

    struct sync_pending_ctx sctx = {};
    sctx.timestamp_ns = bpf_ktime_get_ns();
    sctx.stream = 0;
    sctx.event = (u64)PT_REGS_PARM1(ctx);
    sctx.pid = pid;
    sctx.tid = tid;

    bpf_map_update_elem(&sync_pending, &pid_tgid, &sctx, BPF_ANY);
    /* Phase 2.1 METRICS-01a: best-effort pairing for event sync (stream=0) */
    cuda_pair_sync_to_launch(pid, tid, 0);
    return 0;
}

SEC("uretprobe/cudaEventSynchronize")
int trace_cuda_event_sync_exit(struct pt_regs *ctx)
{
    u64 pid_tgid = bpf_get_current_pid_tgid();
    struct sync_pending_ctx *sctx = bpf_map_lookup_elem(&sync_pending, &pid_tgid);

    if (!sctx)
        return 0;

    int ret = (int)PT_REGS_RC(ctx);
    u64 now = bpf_ktime_get_ns();
    u64 duration_ns = now - sctx->timestamp_ns;

    struct gpu_trace_event *evt = bpf_ringbuf_reserve(&events, sizeof(*evt), 0);
    if (evt) {
        evt->timestamp_ns = now;
        evt->event_type = GPU_EVENT_EVENT_SYNC;
        evt->pid = sctx->pid;
        evt->tid = sctx->tid;
        evt->device_id = get_current_device(sctx->tid);
        evt->error_code = ret;
        evt->correlation_id = generate_correlation_id(sctx->pid, sctx->timestamp_ns);
        evt->flags = 0;
        evt->data.sync.stream = 0;
        evt->data.sync.event = sctx->event;
        evt->data.sync.duration_ns = duration_ns;

        bpf_ringbuf_submit(evt, 0);
    }

    bpf_map_delete_elem(&sync_pending, &pid_tgid);
    return 0;
}

/* ============================================================
 * Memory Info: cudaMemGetInfo
 * ============================================================ */

/* Pending context for cudaMemGetInfo */
struct meminfo_pending_ctx {
    u64 timestamp_ns;
    u32 pid;
    u32 tid;
};

struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, GPU_TRACE_MAX_PENDING);
    __type(key, u64);
    __type(value, struct meminfo_pending_ctx);
} meminfo_pending SEC(".maps");

/*
 * cudaError_t cudaMemGetInfo(size_t *free, size_t *total)
 */
SEC("uprobe/cudaMemGetInfo")
int trace_cuda_mem_get_info_entry(struct pt_regs *ctx)
{
    u64 pid_tgid = bpf_get_current_pid_tgid();
    u32 pid = pid_tgid >> 32;
    u32 tid = pid_tgid & 0xFFFFFFFF;

    struct meminfo_pending_ctx mctx = {};
    mctx.timestamp_ns = bpf_ktime_get_ns();
    mctx.pid = pid;
    mctx.tid = tid;

    bpf_map_update_elem(&meminfo_pending, &pid_tgid, &mctx, BPF_ANY);
    return 0;
}

SEC("uretprobe/cudaMemGetInfo")
int trace_cuda_mem_get_info_exit(struct pt_regs *ctx)
{
    u64 pid_tgid = bpf_get_current_pid_tgid();
    struct meminfo_pending_ctx *mctx = bpf_map_lookup_elem(&meminfo_pending, &pid_tgid);

    if (!mctx)
        return 0;

    int ret = (int)PT_REGS_RC(ctx);
    u64 now = bpf_ktime_get_ns();

    /* Note: We can't easily read the output pointers in uretprobe.
     * Emit event with zero values; userspace can correlate if needed */

    struct gpu_trace_event *evt = bpf_ringbuf_reserve(&events, sizeof(*evt), 0);
    if (evt) {
        evt->timestamp_ns = now;
        evt->event_type = GPU_EVENT_MEM_INFO;
        evt->pid = mctx->pid;
        evt->tid = mctx->tid;
        evt->device_id = get_current_device(mctx->tid);
        evt->error_code = ret;
        evt->correlation_id = 0;
        evt->flags = 0;
        evt->data.device.device = evt->device_id;
        evt->data.device.free_bytes = 0;  /* Would need to read from output param */
        evt->data.device.total_bytes = 0; /* Would need to read from output param */

        bpf_ringbuf_submit(evt, 0);
    }

    bpf_map_delete_elem(&meminfo_pending, &pid_tgid);
    return 0;
}

/* ============================================================
 * Process Lifecycle: sched_process_exit tracepoint
 * ============================================================ */

/*
 * Tracepoint: sched_process_exit
 * 
 * This hook fires when a process exits, allowing us to:
 * 1. Emit a cleanup event to userspace (only for GPU processes)
 * 2. Clean up per-process BPF maps (device_context_map, etc.)
 * 
 * This is much more efficient than polling /proc from userspace!
 * We filter to only track processes that have made CUDA calls.
 */
SEC("tp/sched/sched_process_exit")
int trace_sched_process_exit(void *ctx)
{
    u64 pid_tgid = bpf_get_current_pid_tgid();
    u32 pid = pid_tgid >> 32;
    u32 tid = pid_tgid & 0xFFFFFFFF;
    
    /* Only emit event for the main thread (pid == tid) to avoid spam */
    if (pid != tid)
        return 0;

    /* CRITICAL FILTER: Only process exits for PIDs we're tracking
     * This prevents spam from non-GPU processes on the system */
    if (!is_pid_tracked(pid))
        return 0;

    u64 now = bpf_ktime_get_ns();

    /* Emit process exit event to userspace for cleanup */
    struct gpu_trace_event *evt = bpf_ringbuf_reserve(&events, sizeof(*evt), 0);
    if (evt) {
        evt->timestamp_ns = now;
        evt->event_type = GPU_EVENT_PROCESS_EXIT;
        evt->pid = pid;
        evt->tid = tid;
        evt->device_id = get_current_device(tid);
        evt->error_code = 0;
        evt->correlation_id = 0;
        evt->flags = 0;
        /* Use data.device to pass any additional cleanup info if needed */
        evt->data.device.device = evt->device_id;
        evt->data.device.free_bytes = 0;
        evt->data.device.total_bytes = 0;

        bpf_ringbuf_submit(evt, 0);
    }

    /* Clean up per-thread/process BPF maps */
    bpf_map_delete_elem(&device_context_map, &tid);
    bpf_map_delete_elem(&malloc_pending, &pid_tgid);
    bpf_map_delete_elem(&memcpy_pending, &pid_tgid);
    bpf_map_delete_elem(&memset_pending, &pid_tgid);
    bpf_map_delete_elem(&sync_pending, &pid_tgid);
    bpf_map_delete_elem(&meminfo_pending, &pid_tgid);
    bpf_map_delete_elem(&tracked_pids, &pid);

    return 0;
}

/* ============================================================
 * CUDA Driver API: cuMemAlloc_v2 / cuMemFree_v2 / cuMemAllocManaged
 * These symbols live in libcuda.so (Driver API), NOT libcudart.so.
 * PyTorch/vLLM routes ALL GPU memory through these functions, bypassing
 * the Runtime API (cudaMalloc). Phase 09.7 — GAP-09.6-01 closure.
 * ============================================================ */

/*
 * CUresult cuMemAlloc_v2(CUdeviceptr *dptr, size_t bytesize)
 * PARM1 = dptr (CUdeviceptr*), PARM2 = bytesize
 * Entry: save dptr_pp + size in cu_malloc_pending[pid_tgid]
 * Exit:  bpf_probe_read_user(*dptr_pp) → actual device ptr; emit GPU_EVENT_MALLOC
 */
SEC("uprobe/cuMemAlloc_v2")
int trace_cu_mem_alloc_v2_entry(struct pt_regs *ctx)
{
    u64 pid_tgid = bpf_get_current_pid_tgid();
    u32 pid = pid_tgid >> 32;
    u32 tid = pid_tgid & 0xFFFFFFFF;

    mark_pid_tracked(pid);

    struct driver_malloc_ctx dctx = {};
    dctx.dptr_pp      = (u64)PT_REGS_PARM1(ctx);
    dctx.size         = (u64)PT_REGS_PARM2(ctx);
    dctx.timestamp_ns = bpf_ktime_get_ns();
    dctx.pid          = pid;
    dctx.tid          = tid;

    bpf_map_update_elem(&cu_malloc_pending, &pid_tgid, &dctx, BPF_ANY);
    return 0;
}

SEC("uretprobe/cuMemAlloc_v2")
int trace_cu_mem_alloc_v2_exit(struct pt_regs *ctx)
{
    u64 pid_tgid = bpf_get_current_pid_tgid();
    struct driver_malloc_ctx *dctx = bpf_map_lookup_elem(&cu_malloc_pending, &pid_tgid);
    if (!dctx)
        return 0;

    int ret = (int)PT_REGS_RC(ctx);
    u64 now = bpf_ktime_get_ns();

    if (ret == 0 && dctx->size > 0) {
        /* Read the allocated device pointer from *dptr_pp */
        u64 dev_ptr = 0;
        bpf_probe_read_user(&dev_ptr, sizeof(dev_ptr), (void *)dctx->dptr_pp);

        if (dev_ptr != 0)
            bpf_map_update_elem(&driver_alloc_map, &dev_ptr, &dctx->size, BPF_ANY);

        struct gpu_trace_event *evt = bpf_ringbuf_reserve(&events, sizeof(*evt), 0);
        if (evt) {
            evt->timestamp_ns    = now;
            evt->event_type      = GPU_EVENT_MALLOC;
            evt->pid             = dctx->pid;
            evt->tid             = dctx->tid;
            evt->device_id       = get_current_device(dctx->tid);
            evt->error_code      = ret;
            evt->correlation_id  = generate_correlation_id(dctx->pid, dctx->timestamp_ns);
            evt->flags           = 1; /* bit0 = driver API (vs runtime API) */
            evt->data.memory.ptr         = dev_ptr;
            evt->data.memory.size        = dctx->size;
            evt->data.memory.stream      = 0;
            evt->data.memory.duration_ns = now - dctx->timestamp_ns;
            bpf_ringbuf_submit(evt, 0);
        }

        u32 key = 0;
        struct trace_stats *s = bpf_map_lookup_elem(&stats, &key);
        if (s) {
            __sync_fetch_and_add(&s->malloc_count, 1);
            __sync_fetch_and_add(&s->events_total, 1);
        }
    }

    bpf_map_delete_elem(&cu_malloc_pending, &pid_tgid);
    return 0;
}

/*
 * CUresult cuMemFree_v2(CUdeviceptr dptr)
 * PARM1 = dptr value (u64) — the value itself, not a pointer to it.
 */
SEC("uprobe/cuMemFree_v2")
int trace_cu_mem_free_v2_entry(struct pt_regs *ctx)
{
    u64 pid_tgid = bpf_get_current_pid_tgid();
    u32 pid = pid_tgid >> 32;
    u32 tid = pid_tgid & 0xFFFFFFFF;

    mark_pid_tracked(pid);

    u64 dev_ptr = (u64)PT_REGS_PARM1(ctx);
    if (dev_ptr == 0)
        return 0;

    u64 now = bpf_ktime_get_ns();

    u64 *sizep = bpf_map_lookup_elem(&driver_alloc_map, &dev_ptr);
    u64 size = sizep ? *sizep : 0;

    bpf_map_delete_elem(&driver_alloc_map, &dev_ptr);

    struct gpu_trace_event *evt = bpf_ringbuf_reserve(&events, sizeof(*evt), 0);
    if (evt) {
        evt->timestamp_ns    = now;
        evt->event_type      = GPU_EVENT_FREE;
        evt->pid             = pid;
        evt->tid             = tid;
        evt->device_id       = get_current_device(tid);
        evt->error_code      = -1;
        evt->correlation_id  = 0;
        evt->flags           = 1; /* driver API */
        evt->data.memory.ptr         = dev_ptr;
        evt->data.memory.size        = size;
        evt->data.memory.stream      = 0;
        evt->data.memory.duration_ns = 0;
        bpf_ringbuf_submit(evt, 0);
    }

    u32 key = 0;
    struct trace_stats *s = bpf_map_lookup_elem(&stats, &key);
    if (s) {
        __sync_fetch_and_add(&s->free_count, 1);
        __sync_fetch_and_add(&s->events_total, 1);
    }

    return 0;
}

/*
 * CUresult cuMemAllocManaged(CUdeviceptr *dptr, size_t bytesize, unsigned int flags)
 * Same entry/exit pattern as cuMemAlloc_v2; flags (PARM3) are ignored.
 */
SEC("uprobe/cuMemAllocManaged")
int trace_cu_mem_alloc_managed_entry(struct pt_regs *ctx)
{
    u64 pid_tgid = bpf_get_current_pid_tgid();
    u32 pid = pid_tgid >> 32;
    u32 tid = pid_tgid & 0xFFFFFFFF;

    mark_pid_tracked(pid);

    struct driver_malloc_ctx dctx = {};
    dctx.dptr_pp      = (u64)PT_REGS_PARM1(ctx);
    dctx.size         = (u64)PT_REGS_PARM2(ctx);
    dctx.timestamp_ns = bpf_ktime_get_ns();
    dctx.pid          = pid;
    dctx.tid          = tid;

    bpf_map_update_elem(&cu_malloc_pending, &pid_tgid, &dctx, BPF_ANY);
    return 0;
}

SEC("uretprobe/cuMemAllocManaged")
int trace_cu_mem_alloc_managed_exit(struct pt_regs *ctx)
{
    u64 pid_tgid = bpf_get_current_pid_tgid();
    struct driver_malloc_ctx *dctx = bpf_map_lookup_elem(&cu_malloc_pending, &pid_tgid);
    if (!dctx)
        return 0;

    int ret = (int)PT_REGS_RC(ctx);
    u64 now = bpf_ktime_get_ns();

    if (ret == 0 && dctx->size > 0) {
        u64 dev_ptr = 0;
        bpf_probe_read_user(&dev_ptr, sizeof(dev_ptr), (void *)dctx->dptr_pp);

        if (dev_ptr != 0)
            bpf_map_update_elem(&driver_alloc_map, &dev_ptr, &dctx->size, BPF_ANY);

        struct gpu_trace_event *evt = bpf_ringbuf_reserve(&events, sizeof(*evt), 0);
        if (evt) {
            evt->timestamp_ns    = now;
            evt->event_type      = GPU_EVENT_MALLOC;
            evt->pid             = dctx->pid;
            evt->tid             = dctx->tid;
            evt->device_id       = get_current_device(dctx->tid);
            evt->error_code      = ret;
            evt->correlation_id  = generate_correlation_id(dctx->pid, dctx->timestamp_ns);
            evt->flags           = 1; /* driver API */
            evt->data.memory.ptr         = dev_ptr;
            evt->data.memory.size        = dctx->size;
            evt->data.memory.stream      = 0;
            evt->data.memory.duration_ns = now - dctx->timestamp_ns;
            bpf_ringbuf_submit(evt, 0);
        }

        u32 key = 0;
        struct trace_stats *s = bpf_map_lookup_elem(&stats, &key);
        if (s) {
            __sync_fetch_and_add(&s->malloc_count, 1);
            __sync_fetch_and_add(&s->events_total, 1);
        }
    }

    bpf_map_delete_elem(&cu_malloc_pending, &pid_tgid);
    return 0;
}

char LICENSE[] SEC("license") = "Dual BSD/GPL";
