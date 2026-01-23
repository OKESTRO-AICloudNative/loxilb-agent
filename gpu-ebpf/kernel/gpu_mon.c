/*
 * gpu_mon.c: GPU Monitor eBPF program with CUDA function kprobes
 * Copyright (c) 2024-2025 LoxiLB Authors
 *
 * SPDX-License-Identifier: (GPL-2.0 OR BSD-2-Clause)
 *
 * This eBPF program attaches to CUDA runtime library functions to monitor
 * GPU memory allocations, kernel launches, and data transfers for
 * intelligent load balancing decisions.
 *
 * Hook points:
 * - cudaMalloc / cudaMallocManaged / cudaMallocHost
 * - cudaFree / cudaFreeHost
 * - cudaLaunchKernel
 * - cudaMemcpy / cudaMemcpyAsync
 * - cudaDeviceSynchronize
 */

#include "vmlinux.h"
#include <bpf/bpf_helpers.h>
#include <bpf/bpf_tracing.h>
#include <bpf/bpf_core_read.h>

#include "gpu_kern_cdefs.h"

char LICENSE[] SEC("license") = "Dual BSD/GPL";

/*
 * cudaMalloc kprobe
 * Tracks GPU memory allocation requests
 *
 * cudaError_t cudaMalloc(void **devPtr, size_t size)
 */
SEC("uprobe/cudaMalloc")
int BPF_UPROBE(uprobe_cuda_malloc, void **devPtr, size_t size)
{
    if (!gpu_is_enabled())
        return 0;

    __u32 pid = bpf_get_current_pid_tgid() >> 32;
    __u32 tid = bpf_get_current_pid_tgid() & 0xFFFFFFFF;
    __u64 ts = GPU_GET_NS();

    /* Get or lookup device ID for this process (default to 0) */
    __u32 device_id = 0;
    __u32 *dev = bpf_map_lookup_elem(&gpu_pid_device_map, &pid);
    if (dev)
        device_id = *dev;

    /* Update process stats */
    struct gpu_proc_stats *stats = gpu_get_or_create_proc_stats(pid, device_id);
    if (stats) {
        __sync_fetch_and_add(&stats->gpu_mem_allocated, size);
        stats->last_activity_ns = ts;
    }

    /* Update device stats */
    struct gpu_device_stats *dev_stats = bpf_map_lookup_elem(&gpu_device_stats_map, &device_id);
    if (dev_stats) {
        __sync_fetch_and_add(&dev_stats->total_allocs, 1);
        dev_stats->last_update_ns = ts;
    }

    /* Submit event to ring buffer if sampling passes */
    if (gpu_should_sample()) {
        struct gpu_event evt = {
            .timestamp_ns = ts,
            .pid = pid,
            .tid = tid,
            .device_id = device_id,
            .event_type = GPU_EVENT_MALLOC,
            .size = size,
            .ptr = 0,  /* Will be set on return */
        };
        gpu_submit_event(&evt);
    }

    return 0;
}

/*
 * cudaFree kprobe
 * Tracks GPU memory deallocation
 *
 * cudaError_t cudaFree(void *devPtr)
 */
SEC("uprobe/cudaFree")
int BPF_UPROBE(uprobe_cuda_free, void *devPtr)
{
    if (!gpu_is_enabled())
        return 0;

    __u32 pid = bpf_get_current_pid_tgid() >> 32;
    __u32 tid = bpf_get_current_pid_tgid() & 0xFFFFFFFF;
    __u64 ts = GPU_GET_NS();

    __u32 device_id = 0;
    __u32 *dev = bpf_map_lookup_elem(&gpu_pid_device_map, &pid);
    if (dev)
        device_id = *dev;

    /* Update process stats */
    struct gpu_proc_stats *stats = gpu_get_or_create_proc_stats(pid, device_id);
    if (stats) {
        /* Note: We don't know the exact size freed without tracking allocations */
        __sync_fetch_and_add(&stats->gpu_mem_freed, 1);  /* Count, not bytes */
        stats->last_activity_ns = ts;
    }

    /* Update device stats */
    struct gpu_device_stats *dev_stats = bpf_map_lookup_elem(&gpu_device_stats_map, &device_id);
    if (dev_stats) {
        __sync_fetch_and_add(&dev_stats->total_frees, 1);
        dev_stats->last_update_ns = ts;
    }

    /* Submit event */
    if (gpu_should_sample()) {
        struct gpu_event evt = {
            .timestamp_ns = ts,
            .pid = pid,
            .tid = tid,
            .device_id = device_id,
            .event_type = GPU_EVENT_FREE,
            .ptr = (__u64)devPtr,
        };
        gpu_submit_event(&evt);
    }

    return 0;
}

/*
 * cudaLaunchKernel kprobe
 * Tracks CUDA kernel launches - primary indicator of GPU compute activity
 *
 * cudaError_t cudaLaunchKernel(const void *func, dim3 gridDim, dim3 blockDim,
 *                              void **args, size_t sharedMem, cudaStream_t stream)
 */
SEC("uprobe/cudaLaunchKernel")
int BPF_UPROBE(uprobe_cuda_launch_kernel, const void *func)
{
    if (!gpu_is_enabled())
        return 0;

    __u32 pid = bpf_get_current_pid_tgid() >> 32;
    __u32 tid = bpf_get_current_pid_tgid() & 0xFFFFFFFF;
    __u64 ts = GPU_GET_NS();

    __u32 device_id = 0;
    __u32 *dev = bpf_map_lookup_elem(&gpu_pid_device_map, &pid);
    if (dev)
        device_id = *dev;

    /* Update process stats */
    struct gpu_proc_stats *stats = gpu_get_or_create_proc_stats(pid, device_id);
    if (stats) {
        __sync_fetch_and_add(&stats->kernel_launches, 1);
        stats->last_activity_ns = ts;
    }

    /* Update device stats */
    struct gpu_device_stats *dev_stats = bpf_map_lookup_elem(&gpu_device_stats_map, &device_id);
    if (dev_stats) {
        __sync_fetch_and_add(&dev_stats->total_kernel_launches, 1);
        dev_stats->last_update_ns = ts;
    }

    /* Submit event */
    if (gpu_should_sample()) {
        struct gpu_event evt = {
            .timestamp_ns = ts,
            .pid = pid,
            .tid = tid,
            .device_id = device_id,
            .event_type = GPU_EVENT_KERNEL_LAUNCH,
            .ptr = (__u64)func,
        };
        gpu_submit_event(&evt);
    }

    return 0;
}

/*
 * cudaMemcpy kprobe
 * Tracks data transfers between host and device
 *
 * cudaError_t cudaMemcpy(void *dst, const void *src, size_t count,
 *                        cudaMemcpyKind kind)
 */
SEC("uprobe/cudaMemcpy")
int BPF_UPROBE(uprobe_cuda_memcpy, void *dst, const void *src, size_t count, int kind)
{
    if (!gpu_is_enabled())
        return 0;

    __u32 pid = bpf_get_current_pid_tgid() >> 32;
    __u32 tid = bpf_get_current_pid_tgid() & 0xFFFFFFFF;
    __u64 ts = GPU_GET_NS();

    __u32 device_id = 0;
    __u32 *dev = bpf_map_lookup_elem(&gpu_pid_device_map, &pid);
    if (dev)
        device_id = *dev;

    /* Update process stats */
    struct gpu_proc_stats *stats = gpu_get_or_create_proc_stats(pid, device_id);
    if (stats) {
        __sync_fetch_and_add(&stats->memcpy_calls, 1);
        __sync_fetch_and_add(&stats->memcpy_bytes, count);
        stats->last_activity_ns = ts;
    }

    /* Update device stats */
    struct gpu_device_stats *dev_stats = bpf_map_lookup_elem(&gpu_device_stats_map, &device_id);
    if (dev_stats) {
        __sync_fetch_and_add(&dev_stats->total_memcpy_bytes, count);
        dev_stats->last_update_ns = ts;
    }

    /* Submit event */
    if (gpu_should_sample()) {
        struct gpu_event evt = {
            .timestamp_ns = ts,
            .pid = pid,
            .tid = tid,
            .device_id = device_id,
            .event_type = GPU_EVENT_MEMCPY,
            .size = count,
            .direction = kind,
        };
        gpu_submit_event(&evt);
    }

    return 0;
}

/*
 * cudaDeviceSynchronize kprobe
 * Tracks synchronization calls - useful for understanding workload patterns
 */
SEC("uprobe/cudaDeviceSynchronize")
int BPF_UPROBE(uprobe_cuda_device_sync)
{
    if (!gpu_is_enabled())
        return 0;

    __u32 pid = bpf_get_current_pid_tgid() >> 32;
    __u32 tid = bpf_get_current_pid_tgid() & 0xFFFFFFFF;
    __u64 ts = GPU_GET_NS();

    __u32 device_id = 0;
    __u32 *dev = bpf_map_lookup_elem(&gpu_pid_device_map, &pid);
    if (dev)
        device_id = *dev;

    /* Update process stats */
    struct gpu_proc_stats *stats = gpu_get_or_create_proc_stats(pid, device_id);
    if (stats) {
        __sync_fetch_and_add(&stats->sync_calls, 1);
        stats->last_activity_ns = ts;
    }

    /* Submit event */
    if (gpu_should_sample()) {
        struct gpu_event evt = {
            .timestamp_ns = ts,
            .pid = pid,
            .tid = tid,
            .device_id = device_id,
            .event_type = GPU_EVENT_SYNC,
        };
        gpu_submit_event(&evt);
    }

    return 0;
}

/*
 * cudaSetDevice kprobe
 * Tracks which GPU device a process is using
 *
 * cudaError_t cudaSetDevice(int device)
 */
SEC("uprobe/cudaSetDevice")
int BPF_UPROBE(uprobe_cuda_set_device, int device)
{
    if (!gpu_is_enabled())
        return 0;

    __u32 pid = bpf_get_current_pid_tgid() >> 32;
    __u32 device_id = (__u32)device;

    /* Update PID to device mapping */
    bpf_map_update_elem(&gpu_pid_device_map, &pid, &device_id, BPF_ANY);

    return 0;
}

/*
 * Process exit tracepoint
 * Clean up tracking when a GPU-using process exits
 */
SEC("tracepoint/sched/sched_process_exit")
int tracepoint_sched_process_exit(void *ctx)
{
    __u32 pid = bpf_get_current_pid_tgid() >> 32;

    /* Check if this process was using GPU */
    __u32 *device_id = bpf_map_lookup_elem(&gpu_pid_device_map, &pid);
    if (!device_id)
        return 0;

    /* Mark process as inactive in stats */
    struct gpu_proc_key key = {
        .pid = pid,
        .device_id = *device_id,
    };

    struct gpu_proc_stats *stats = bpf_map_lookup_elem(&gpu_proc_stats_map, &key);
    if (stats) {
        stats->active = 0;
        stats->last_activity_ns = GPU_GET_NS();
    }

    /* Submit process exit event */
    struct gpu_event evt = {
        .timestamp_ns = GPU_GET_NS(),
        .pid = pid,
        .device_id = *device_id,
        .event_type = GPU_EVENT_PROCESS_EXIT,
    };
    gpu_submit_event(&evt);

    /* Clean up PID mapping */
    bpf_map_delete_elem(&gpu_pid_device_map, &pid);

    return 0;
}
