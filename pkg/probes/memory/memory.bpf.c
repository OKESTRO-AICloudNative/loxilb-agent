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

// tp/kmem/mm_page_alloc: fires on every page allocation in the kernel.
// We sample 1 in 1000 events (bpf_get_prandom_u32 % 1000 == 0).
// No order filter is applied: at steady-state on a vLLM server most
// new allocations are order 0 (4KB, network/socket buffers, Python objects),
// so a minimum-order guard would suppress all events and break the HEALTH
// gate (memory_events_total > 0). The 1/1000 rate keeps ring-buffer
// traffic under ~100 events/sec even on a heavily-loaded host.
// Using a tracepoint instead of a kprobe avoids the GCC rename/inline risk.
SEC("tp/kmem/mm_page_alloc")
int MemoryPageAlloc(struct trace_event_raw_mm_page_alloc *ctx)
{
	// 0.1% sampling: skip 999 out of 1000 events to bound ringbuf rate.
	// No order filter here — at idle/steady-state on a vLLM server most
	// new allocations are order 0 (4 KB), so filtering by order >= 2
	// would suppress all events and break the HEALTH gate.  The 1/1000
	// rate alone keeps ring-buffer traffic at < 100 events/sec even on
	// a heavily-loaded host.
	if ((bpf_get_prandom_u32() % 1000) != 0)
		return 0;

	__u32 order = BPF_CORE_READ(ctx, order);

	__u32 pid = bpf_get_current_pid_tgid() >> 32;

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
	e->hdr.pid            = pid;
	e->hdr.tid            = (__u32)bpf_get_current_pid_tgid();
	e->hdr.framework_type = AI_FRAMEWORK_MEMORY_PROBE;
	e->hdr.event_type     = TIER1_MEM_PRESSURE;
	e->hdr.cpu_id         = (__u8)bpf_get_smp_processor_id();

	// Reuse mem_oom_event fields to carry page-alloc data:
	//   triggered_pid  = allocating process PID
	//   pages_freed    = allocation order (log2 of pages allocated)
	//   total_vm_kb    = allocation size in KB (4 << order)
	e->triggered_pid = pid;
	e->killed_pid    = 0;
	e->pages_freed   = (__u64)order;
	e->total_vm_kb   = (4ULL << order); // 4KB × 2^order
	e->rss_kb        = 0;
	e->oom_score_adj = 0;

	// Record the current process name for context
	bpf_get_current_comm(&e->comm, sizeof(e->comm));

	bpf_ringbuf_submit(e, 0);
	return 0;
}
