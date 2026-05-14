//go:build ignore

// SPDX-License-Identifier: (GPL-2.0 OR BSD-2-Clause)
// Copyright (c) 2024-2026 LoxiLB Authors
//
// The //go:build ignore line above keeps `go build` from treating this
// eBPF program source as a cgo C file — it is compiled to BPF bytecode
// by bpf2go (see the //go:generate directive in memory_linux.go), not
// by the Go toolchain. To the C/clang preprocessor it is a comment.
//
// Phase 7 MON-02: memory-pressure probe. Self-contained ProbeProvider
// program source (D-03). Reuses gpu-ebpf/headers/tier1_memory.bpf.h for
// the mem_oom_event struct + tier1_event_header layout and the
// mem_init_oom_event helper; ships its own dedicated, bounded ringbuf so
// the probe owns its full data plane and does not contend with the
// shared common_probe_events ring.

#include "vmlinux.h"
#include <bpf/bpf_helpers.h>
#include <bpf/bpf_tracing.h>
#include <bpf/bpf_core_read.h>

#include "common_probe_events.h"
#include "tier1_memory.bpf.h"

char LICENSE[] SEC("license") = "GPL";

// Dedicated memory ringbuf. 256 KB is intentionally bounded — the
// userspace reader drains continuously and a saturated ring drops on
// the kernel side (events_dropped surfaced as a Prometheus counter on
// the Go side). Owned by this probe package per D-03.
struct {
	__uint(type, BPF_MAP_TYPE_RINGBUF);
	__uint(max_entries, 256 * 1024);
} memory_events SEC(".maps");

// kprobe on oom_kill_process: fires when the kernel OOM killer selects a
// victim task. oc->chosen is the task_struct chosen for termination;
// current is the task that triggered the allocation that drove the
// system OOM. OOM kills are rare and critical — no sampling.
SEC("kprobe/oom_kill_process")
int BPF_KPROBE(memory_oom_kill, struct oom_control *oc)
{
	__u32 triggered_pid = bpf_get_current_pid_tgid() >> 32;
	__u32 killed_pid = 0;

	struct task_struct *victim = NULL;
	if (oc) {
		victim = BPF_CORE_READ(oc, chosen);
	}
	if (victim) {
		killed_pid = BPF_CORE_READ(victim, tgid);
	}

	struct mem_oom_event *e =
		bpf_ringbuf_reserve(&memory_events, sizeof(*e), 0);
	if (!e) {
		// Ring full — drop. The kernel-side drop is reflected in the
		// userspace events_dropped_total counter when the reader falls
		// behind; no per-event accounting here keeps the hot path cheap.
		return 0;
	}

	__builtin_memset(e, 0, sizeof(*e));

	e->hdr.timestamp_ns   = bpf_ktime_get_ns();
	e->hdr.pid            = triggered_pid;
	e->hdr.tid            = (__u32)bpf_get_current_pid_tgid();
	e->hdr.framework_type = AI_FRAMEWORK_MEMORY_PROBE;
	e->hdr.event_type     = TIER1_MEM_OOM_KILL;
	e->hdr.cpu_id         = (__u8)bpf_get_smp_processor_id();

	e->killed_pid    = killed_pid;
	e->triggered_pid = triggered_pid;
	e->total_vm_kb   = 0;
	e->rss_kb        = 0;
	e->oom_score_adj = 0;
	e->pages_freed   = 0;

	if (victim) {
		BPF_CORE_READ_STR_INTO(&e->comm, victim, comm);
	}

	bpf_ringbuf_submit(e, 0);
	return 0;
}
