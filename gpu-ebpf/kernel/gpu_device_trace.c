/*
 * gpu_device_trace.c: GPU Device-Side eBPF Instrumentation (Phase 1 MVP)
 * Copyright (c) 2024-2025 LoxiLB Authors
 *
 * SPDX-License-Identifier: (GPL-2.0 OR BSD-2-Clause)
 *
 * This eBPF program runs INSIDE GPU kernels to collect per-thread metrics.
 * Requires bpftime with CUDA attachment support.
 *
 * Phase 1 MVP Features:
 * - Per-thread exit timestamps (detect divergence)
 * - Thread execution counts (workload balance)
 * - Basic kernel entry/exit timing
 *
 * Attach Points:
 * - kprobe:  GPU kernel entry
 * - kretprobe: GPU kernel exit (per-thread)
 */

#include "vmlinux.h"
#include <bpf/bpf_helpers.h>
#include <bpf/bpf_tracing.h>

#include "gpu_kern_cdefs.h"

char LICENSE[] SEC("license") = "Dual BSD/GPL";

/*
 * GPU-side BPF Maps (Shared with Host)
 * 
 * These maps are accessible from both CPU-side uprobes and GPU-side kprobes
 * for unified CPU-GPU correlation.
 */

/* Map: kernel_launch_id -> cpu_timestamp
 * Written by CPU uprobe (cudaLaunchKernel), read by GPU kprobe
 */
struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __type(key, __u64);      /* launch_id */
    __type(value, __u64);    /* timestamp_ns from CPU */
    __uint(max_entries, 10000);
} gpu_launch_times SEC(".maps");

/* Map: thread_id -> execution_count
 * GPU-resident per-thread counter (Phase 1: use regular hash, Phase 2: BPF_MAP_TYPE_PERGPUTD_ARRAY_MAP)
 */
struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __type(key, __u64);      /* thread_id */
    __type(value, __u64);    /* execution count */
    __uint(max_entries, 10240);  /* Support up to 10K threads */
} gpu_thread_exec_counts SEC(".maps");

/* Map: kernel_id -> start_timestamp
 * Track kernel entry time for duration calculation
 */
struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __type(key, __u64);      /* kernel_id */
    __type(value, __u64);    /* start timestamp */
    __uint(max_entries, 1000);
} gpu_kernel_start_times SEC(".maps");

/* Ring buffer for streaming GPU events to host
 * Per-thread exit events, divergence alerts, etc.
 */
struct {
    __uint(type, BPF_MAP_TYPE_RINGBUF);
    __uint(max_entries, 256 * 1024);  /* 256KB buffer */
} gpu_events SEC(".maps");

/*
 * GPU Event Types
 */
enum gpu_device_event_type {
    GPU_DEV_EVENT_KERNEL_ENTRY = 1,
    GPU_DEV_EVENT_KERNEL_EXIT = 2,
    GPU_DEV_EVENT_THREAD_EXIT = 3,
    GPU_DEV_EVENT_DIVERGENCE_DETECTED = 4,
};

/*
 * GPU Event Structure (Streamed to Host)
 */
struct gpu_device_event {
    __u64 timestamp_ns;      /* GPU globaltimer */
    __u64 kernel_id;         /* Unique kernel invocation ID */
    __u32 thread_id_x;       /* threadIdx.x */
    __u32 thread_id_y;       /* threadIdx.y */
    __u32 thread_id_z;       /* threadIdx.z */
    __u32 block_id_x;        /* blockIdx.x */
    __u32 block_id_y;        /* blockIdx.y */
    __u32 block_id_z;        /* blockIdx.z */
    __u32 event_type;        /* gpu_device_event_type */
    __u64 value;             /* Event-specific value (duration, count, etc.) */
};

/*
 * Helper: Generate unique kernel ID
 * 
 * Simple approach for MVP: combine PID + kernel function pointer
 * Phase 2: Use proper kernel launch ID from cudaLaunchKernel
 */
static __always_inline __u64 gpu_generate_kernel_id(void *kernel_func)
{
    __u32 pid = bpf_get_current_pid_tgid() >> 32;
    
    /* Don't cast pointer directly - use bpf_get_func_ip() or hash the pointer address */
    __u64 func_addr = bpf_get_func_ip(kernel_func);
    
    /* Simple hash: PID in high 32 bits, function address in low 32 bits */
    return ((__u64)pid << 32) | (func_addr & 0xFFFFFFFF);
}

/*
 * Helper: Generate unique thread ID
 * Combines thread indices into single u64
 */
static __always_inline __u64 gpu_generate_thread_id(__u32 tid_x, __u32 tid_y, __u32 tid_z)
{
    /* Pack: tid_x (bits 0-20), tid_y (bits 21-41), tid_z (bits 42-62) */
    return ((__u64)tid_x) | ((__u64)tid_y << 21) | ((__u64)tid_z << 42);
}

/*
 * GPU Kernel Entry Probe (kprobe)
 * 
 * Runs once per kernel invocation (not per thread!)
 * Records kernel start time for duration calculation.
 * 
 * Attach: SEC("kprobe/KERNEL_FUNCTION_NAME")
 * Example: SEC("kprobe/_Z9vectorAddPKfS0_Pf") for vectorAdd kernel
 */
SEC("kprobe/gpu_kernel_entry")
int gpu_trace_kernel_entry(void *ctx)
{
    if (!gpu_is_enabled())
        return 0;

    __u64 kernel_id = gpu_generate_kernel_id(ctx);
    __u64 ts = GPU_GET_NS();

    /* Store kernel start time */
    bpf_map_update_elem(&gpu_kernel_start_times, &kernel_id, &ts, BPF_ANY);

    /* Submit kernel entry event */
    struct gpu_device_event *evt = bpf_ringbuf_reserve(&gpu_events, sizeof(*evt), 0);
    if (!evt)
        return 0;

    evt->timestamp_ns = ts;
    evt->kernel_id = kernel_id;
    evt->event_type = GPU_DEV_EVENT_KERNEL_ENTRY;
    evt->value = 0;

    /* Get thread/block indices if available (GPU helpers from bpftime) */
#ifdef GPU_DEVICE_HELPERS_AVAILABLE
    bpf_get_thread_idx(&evt->thread_id_x, &evt->thread_id_y, &evt->thread_id_z);
    bpf_get_block_idx(&evt->block_id_x, &evt->block_id_y, &evt->block_id_z);
#else
    evt->thread_id_x = 0;
    evt->thread_id_y = 0;
    evt->thread_id_z = 0;
    evt->block_id_x = 0;
    evt->block_id_y = 0;
    evt->block_id_z = 0;
#endif

    bpf_ringbuf_submit(evt, 0);

    return 0;
}

/*
 * GPU Kernel Exit Probe (kretprobe)
 * 
 * Runs ONCE PER THREAD when thread exits!
 * This is the key to detecting divergence and workload imbalance.
 * 
 * Attach: SEC("kretprobe/KERNEL_FUNCTION_NAME")
 * Example: SEC("kretprobe/_Z9vectorAddPKfS0_Pf") for vectorAdd kernel
 */
SEC("kretprobe/gpu_kernel_exit")
int gpu_trace_kernel_exit(void *ctx)
{
    if (!gpu_is_enabled())
        return 0;

    __u64 ts_exit = GPU_GET_NS();
    __u64 kernel_id = gpu_generate_kernel_id(ctx);

    /* Get thread indices (GPU-side helper from bpftime) */
    __u32 tid_x = 0, tid_y = 0, tid_z = 0;
#ifdef GPU_DEVICE_HELPERS_AVAILABLE
    bpf_get_thread_idx(&tid_x, &tid_y, &tid_z);
#endif

    __u64 thread_id = gpu_generate_thread_id(tid_x, tid_y, tid_z);

    /* Count thread execution (for workload balance analysis) */
    __u64 *exec_count = bpf_map_lookup_elem(&gpu_thread_exec_counts, &thread_id);
    if (exec_count) {
        __sync_fetch_and_add(exec_count, 1);
    } else {
        __u64 init_count = 1;
        bpf_map_update_elem(&gpu_thread_exec_counts, &thread_id, &init_count, BPF_ANY);
    }

    /* Calculate kernel duration if we have start time */
    __u64 duration_ns = 0;
    __u64 *ts_start = bpf_map_lookup_elem(&gpu_kernel_start_times, &kernel_id);
    if (ts_start) {
        duration_ns = ts_exit - *ts_start;
    }

    /* Submit per-thread exit event (for divergence detection) */
    struct gpu_device_event *evt = bpf_ringbuf_reserve(&gpu_events, sizeof(*evt), 0);
    if (!evt)
        return 0;

    evt->timestamp_ns = ts_exit;
    evt->kernel_id = kernel_id;
    evt->thread_id_x = tid_x;
    evt->thread_id_y = tid_y;
    evt->thread_id_z = tid_z;
    evt->event_type = GPU_DEV_EVENT_THREAD_EXIT;
    evt->value = duration_ns;

#ifdef GPU_DEVICE_HELPERS_AVAILABLE
    bpf_get_block_idx(&evt->block_id_x, &evt->block_id_y, &evt->block_id_z);
#else
    evt->block_id_x = 0;
    evt->block_id_y = 0;
    evt->block_id_z = 0;
#endif

    bpf_ringbuf_submit(evt, 0);

    return 0;
}

/*
 * Phase 1 MVP Note:
 * 
 * This eBPF program provides the foundation for GPU-internal monitoring:
 * 1. Per-thread exit timestamps → detect divergence (thread 31 exits 750ns late)
 * 2. Thread execution counts → workload balance (thread 4 only 75% utilization)
 * 3. Kernel duration → performance baseline
 * 
 * To use:
 * 1. Compile with bpftime: clang -target bpf -O2 -g -c gpu_device_trace.c
 * 2. Attach to target kernel: bpftool prog load gpu_device_trace.o ...
 * 3. Read events from gpu_events ringbuffer
 * 4. Export to Prometheus: gpu_agent_kernel_thread_exit_time_ns{thread_id="31"}
 * 
 * Phase 2 will add:
 * - Launch latency correlation (shared map with CPU uprobe)
 * - GPU-optimized maps (BPF_MAP_TYPE_PERGPUTD_ARRAY_MAP)
 * - Adaptive sampling based on runtime conditions
 */
