/*
 * vllm_hello_trace.bpf.c: Hello World eBPF Program for vLLM Markers
 * Copyright (c) 2024-2026 LoxiLB Authors
 *
 * SPDX-License-Identifier: (GPL-2.0 OR BSD-2-Clause)
 *
 * Minimal eBPF program for end-to-end pipeline verification.
 * Attaches a uprobe to vllm_mark_hello() in libvllm_markers.so.
 *
 * Purpose:
 *   Verify the full pipeline works:
 *   Python → libvllm_markers.so → eBPF uprobe → Ring buffer → Go agent
 *
 * Usage:
 *   1. Build and install libvllm_markers.so
 *   2. Load this eBPF program with uprobe attached to vllm_mark_hello
 *   3. Run Python test script that calls vllm_mark_hello()
 *   4. Verify events appear in Go agent output
 *
 * See: docs/VLLM_EBPF_MONITORING_DESIGN.md
 */

#include "vmlinux.h"
#include <bpf/bpf_helpers.h>
#include <bpf/bpf_tracing.h>
#include <bpf/bpf_core_read.h>

/* Include shared event structure */
#include "../headers/vllm_hello_event.h"

/* ============================================================
 * BPF Maps
 * ============================================================ */

/*
 * Ring buffer for streaming hello events to userspace.
 * Size: 256KB (small for testing, increase for production)
 */
struct {
    __uint(type, BPF_MAP_TYPE_RINGBUF);
    __uint(max_entries, VLLM_HELLO_RINGBUF_SIZE);
} vllm_hello_events SEC(".maps");

/*
 * Statistics counter (per-CPU for performance)
 */
struct hello_stats {
    u64 events_total;
    u64 events_dropped;
};

struct {
    __uint(type, BPF_MAP_TYPE_PERCPU_ARRAY);
    __uint(max_entries, 1);
    __type(key, u32);
    __type(value, struct hello_stats);
} hello_stats SEC(".maps");

/* ============================================================
 * Uprobe Handler: vllm_mark_hello
 * ============================================================ */

/*
 * Trace vllm_mark_hello(uint64_t magic_number, uint32_t sequence)
 *
 * This uprobe fires when any process calls vllm_mark_hello()
 * from libvllm_markers.so.
 *
 * Arguments (x86_64 ABI):
 *   - arg1 (RDI): magic_number (uint64_t)
 *   - arg2 (RSI): sequence (uint32_t)
 */
SEC("uprobe/vllm_mark_hello")
int trace_vllm_hello(struct pt_regs *ctx)
{
    /* Read function arguments */
    u64 magic = (u64)PT_REGS_PARM1(ctx);
    u32 sequence = (u32)PT_REGS_PARM2(ctx);

    /* Get process identification */
    u64 pid_tgid = bpf_get_current_pid_tgid();
    u32 pid = pid_tgid >> 32;
    u32 tid = pid_tgid & 0xFFFFFFFF;

    /* Reserve space in ring buffer */
    struct vllm_hello_event *evt;
    evt = bpf_ringbuf_reserve(&vllm_hello_events, sizeof(*evt), 0);

    if (!evt) {
        /* Ring buffer full - update drop counter */
        u32 key = 0;
        struct hello_stats *stats = bpf_map_lookup_elem(&hello_stats, &key);
        if (stats) {
            __sync_fetch_and_add(&stats->events_dropped, 1);
        }
        return 0;
    }

    /* Fill event structure */
    evt->timestamp_ns = bpf_ktime_get_ns();
    evt->event_type = VLLM_EVENT_TYPE_HELLO;
    evt->pid = pid;
    evt->tid = tid;
    evt->reserved = 0;
    evt->magic = magic;
    evt->sequence = sequence;
    evt->padding = 0;

    /* Submit event to ring buffer */
    bpf_ringbuf_submit(evt, 0);

    /* Update statistics */
    u32 key = 0;
    struct hello_stats *stats = bpf_map_lookup_elem(&hello_stats, &key);
    if (stats) {
        __sync_fetch_and_add(&stats->events_total, 1);
    }

    return 0;
}

/* ============================================================
 * License
 * ============================================================ */

char LICENSE[] SEC("license") = "Dual BSD/GPL";
