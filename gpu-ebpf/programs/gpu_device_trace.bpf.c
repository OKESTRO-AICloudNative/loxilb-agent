/*
 * gpu_device_trace.bpf.c: GPU Device-Internal Kernel Monitoring
 * Copyright (c) 2024-2025 LoxiLB Authors
 *
 * SPDX-License-Identifier: (GPL-2.0 OR BSD-2-Clause)
 *
 * Phase 0: Simple CUDA kernel monitoring (cuda-counter adaptation)
 * 
 * This eBPF program runs INSIDE GPU kernels via bpftime to collect
 * per-kernel execution metrics.
 * 
 * Based on: 3rdparty/bpftime/example/gpu/cuda-counter/cuda_probe.bpf.c
 */

#define BPF_NO_GLOBAL_DATA
#include "vmlinux.h"
#include <bpf/bpf_helpers.h>
#include <bpf/bpf_tracing.h>

/* bpftime GPU-specific helpers (provided by bpftime runtime) */
static const void (*ebpf_puts)(const char *) = (void *)501;
static const u64 (*bpf_get_globaltimer)(void) = (void *)502;
static const u64 (*bpf_get_block_idx)(u64 *x, u64 *y, u64 *z) = (void *)503;
static const u64 (*bpf_get_block_dim)(u64 *x, u64 *y, u64 *z) = (void *)504;
static const u64 (*bpf_get_thread_idx)(u64 *x, u64 *y, u64 *z) = (void *)505;

/* Map: Per-kernel entry timestamps (for latency calculation) */
struct {
	__uint(type, BPF_MAP_TYPE_HASH);
	__uint(max_entries, 1024);
	__type(key, u32);   /* PID or block ID */
	__type(value, u64); /* Entry timestamp (ns) */
} start_ts SEC(".maps");

/* Map: Total execution time per kernel */
struct {
	__uint(type, BPF_MAP_TYPE_HASH);
	__uint(max_entries, 1024);
	__type(key, u32);   /* PID */
	__type(value, u64); /* Total execution time (ns) */
} kernel_exec_time SEC(".maps");

/* Map: Kernel call count */
struct {
	__uint(type, BPF_MAP_TYPE_HASH);
	__uint(max_entries, 1024);
	__type(key, u32);   /* PID */
	__type(value, u64); /* Call count */
} call_count SEC(".maps");

/*
 * Generic GPU kernel entry hook
 * 
 * Phase 0: Attach to vectorAdd kernel as example
 * Phase 1: Will support dynamic kernel attachment
 * 
 * To find your kernel name:
 *   $ cuobjdump --dump-elf app | grep FUNC
 *   $ nm app | grep vectorAdd
 */
SEC("kprobe/_Z9vectorAddPKfS0_Pf")
int probe_gpu_kernel_entry()
{
	u32 pid = bpf_get_current_pid_tgid() >> 32;
	u64 ts = bpf_get_globaltimer();  /* GPU global timer */
	u64 x, y, z;
	
	bpf_get_block_idx(&x, &y, &z);
	
	/* Store entry timestamp (use block x as key for now) */
	bpf_map_update_elem(&start_ts, &x, &ts, BPF_ANY);
	
	/* Increment call count */
	u64 one = 1;
	u64 *cnt = bpf_map_lookup_elem(&call_count, &pid);
	if (cnt) {
		__atomic_add_fetch(cnt, 1, __ATOMIC_SEQ_CST);
	} else {
		bpf_map_update_elem(&call_count, &pid, &one, BPF_NOEXIST);
	}
	
	return 0;
}

/*
 * Generic GPU kernel exit hook
 * Records execution time
 */
SEC("kretprobe/_Z9vectorAddPKfS0_Pf")
int probe_gpu_kernel_exit()
{
	u64 x, y, z;
	bpf_get_block_idx(&x, &y, &z);
	
	u32 pid = bpf_get_current_pid_tgid() >> 32;
	u64 *tsp = bpf_map_lookup_elem(&start_ts, &x);
	
	if (tsp) {
		u64 delta = bpf_get_globaltimer() - *tsp;
		bpf_map_delete_elem(&start_ts, &x);
		
		/* Update total execution time */
		u64 *total = bpf_map_lookup_elem(&kernel_exec_time, &pid);
		if (total) {
			__atomic_add_fetch(total, delta, __ATOMIC_SEQ_CST);
		} else {
			bpf_map_update_elem(&kernel_exec_time, &pid, &delta, BPF_NOEXIST);
		}
	}
	
	return 0;
}

char LICENSE[] SEC("license") = "GPL";
