//go:build ignore

// SPDX-License-Identifier: (GPL-2.0 OR BSD-2-Clause)
// Copyright (c) 2024-2026 LoxiLB Authors
//
// The //go:build ignore line above keeps `go build` from treating this
// eBPF program source as a cgo C file — it is compiled to BPF bytecode
// by bpf2go (see the //go:generate directive in scheduler_linux.go),
// not by the Go toolchain. To the C/clang preprocessor it is a comment.
//
// Phase 7 MON-01: scheduler probe. Self-contained ProbeProvider program
// source (D-03). Reuses gpu-ebpf/headers/tier1_sched.bpf.h for the
// sched_switch_event struct + tier1_event_header layout; ships its own
// dedicated, bounded ringbuf so the probe owns its full data plane and
// does not contend with the shared common_probe_events ring.

#include "vmlinux.h"
#include <bpf/bpf_helpers.h>
#include <bpf/bpf_tracing.h>
#include <bpf/bpf_core_read.h>

#include "common_probe_events.h"
#include "tier1_sched.bpf.h"

char LICENSE[] SEC("license") = "GPL";

// Dedicated scheduler ringbuf. 256 KB is intentionally bounded — the
// userspace reader drains continuously and a saturated ring drops on
// the kernel side (events_dropped surfaced as a Prometheus counter on
// the Go side). Owned by this probe package per D-03.
struct {
	__uint(type, BPF_MAP_TYPE_RINGBUF);
	__uint(max_entries, 256 * 1024);
} sched_events SEC(".maps");

// tracepoint on sched/sched_switch: fires on every context switch.
// Using tp/sched/sched_switch instead of kprobe/finish_task_switch because
// finish_task_switch was renamed to finish_task_switch.isra.0 by GCC IPA-SRA
// optimisation in kernel >=5.14 and is not kprobeable by its plain name.
// The tracepoint is stable across all kernel versions.
SEC("tp/sched/sched_switch")
int scheduler_switch(struct trace_event_raw_sched_switch *ctx)
{
	__u32 prev_pid = (__u32)BPF_CORE_READ(ctx, prev_pid);
	__u32 next_pid = (__u32)BPF_CORE_READ(ctx, next_pid);
	__u64 prev_state = (__u64)BPF_CORE_READ(ctx, prev_state);

	// Noise reduction: skip switches where both sides are kernel/idle
	// threads. Keeps the event rate (and the ringbuf pressure) bounded.
	if (!sched_should_trace_switch(prev_pid, next_pid, prev_state)) {
		return 0;
	}

	struct sched_switch_event *e =
		bpf_ringbuf_reserve(&sched_events, sizeof(*e), 0);
	if (!e) {
		// Ring full — drop. The kernel-side drop is reflected in the
		// userspace events_dropped_total counter when the reader falls
		// behind; no per-event accounting here keeps the hot path cheap.
		return 0;
	}

	__builtin_memset(e, 0, sizeof(*e));

	e->hdr.timestamp_ns   = bpf_ktime_get_ns();
	e->hdr.pid            = next_pid;
	e->hdr.tid            = next_pid;
	e->hdr.framework_type = AI_FRAMEWORK_SCHED_PROBE;
	e->hdr.event_type     = TIER1_SCHED_SWITCH;
	e->hdr.cpu_id         = (__u8)bpf_get_smp_processor_id();

	e->prev_pid    = prev_pid;
	e->next_pid    = next_pid;
	e->prev_state  = prev_state;
	e->runqueue_latency_ns = 0;

	BPF_CORE_READ_STR_INTO(&e->prev_comm, ctx, prev_comm);

	if (sched_is_voluntary_switch(prev_state)) {
		e->hdr.event_flags |= SCHED_FLAG_VOLUNTARY;
	} else {
		e->hdr.event_flags |= SCHED_FLAG_PREEMPTED;
	}

	bpf_ringbuf_submit(e, 0);
	return 0;
}
