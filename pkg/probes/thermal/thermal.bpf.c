//go:build ignore

// SPDX-License-Identifier: (GPL-2.0 OR BSD-2-Clause)
// Copyright (c) 2024-2026 LoxiLB Authors
//
// The //go:build ignore line above keeps `go build` from treating this
// eBPF program source as a cgo C file — it is compiled to BPF bytecode
// by bpf2go (see the //go:generate directive in thermal_linux.go), not
// by the Go toolchain. To the C/clang preprocessor it is a comment.
//
// Phase 7 MON-03: thermal-pressure probe. Self-contained ProbeProvider
// program source (D-03). Reuses gpu-ebpf/headers/tier1_thermal.bpf.h for
// the thermal_zone_trip_event struct + tier1_event_header layout and the
// thermal_init_zone_trip_event helper; ships its own dedicated, bounded
// ringbuf so the probe owns its full data plane and does not contend
// with the shared common_probe_events ring.

#include "vmlinux.h"
#include <bpf/bpf_helpers.h>
#include <bpf/bpf_tracing.h>
#include <bpf/bpf_core_read.h>

#include "common_probe_events.h"
#include "tier1_thermal.bpf.h"

char LICENSE[] SEC("license") = "GPL";

// Dedicated thermal ringbuf. 256 KB is intentionally bounded — the
// userspace reader drains continuously and a saturated ring drops on
// the kernel side (events_dropped surfaced as a Prometheus counter on
// the Go side). Owned by this probe package per D-03.
struct {
	__uint(type, BPF_MAP_TYPE_RINGBUF);
	__uint(max_entries, 256 * 1024);
} thermal_events SEC(".maps");

// kprobe on thermal_zone_trip: fires when the kernel thermal core
// tracepoint on thermal/thermal_zone_trip: fires when the thermal core
// processes a thermal zone trip point (active/passive/hot/critical).
// Using tp/thermal/thermal_zone_trip instead of kprobe/thermal_zone_trip
// because thermal_zone_trip is a tracepoint hook, not a kprobeable function
// in the kernel call graph (the plain symbol doesn't exist as a kprobe target).
SEC("tp/thermal/thermal_zone_trip")
int thermal_zone_trip_probe(struct trace_event_raw_thermal_zone_trip *ctx)
{
	__u32 triggered_pid = bpf_get_current_pid_tgid() >> 32;

	struct thermal_zone_trip_event *e =
		bpf_ringbuf_reserve(&thermal_events, sizeof(*e), 0);
	if (!e) {
		// Ring full — drop. The kernel-side drop is reflected in the
		// userspace events_dropped_total counter when the reader falls
		// behind; no per-event accounting here keeps the hot path cheap.
		return 0;
	}

	__builtin_memset(e, 0, sizeof(*e));

	e->hdr.timestamp_ns   = bpf_ktime_get_ns();
	e->hdr.pid            = triggered_pid;
	e->hdr.tid            = triggered_pid;
	e->hdr.framework_type = AI_FRAMEWORK_THERMAL_PROBE;
	e->hdr.event_type     = TIER1_THERMAL_ZONE_TRIP;
	e->hdr.cpu_id         = (__u8)bpf_get_smp_processor_id();

	// Read trip data from the tracepoint context struct.
	// Kernel 6.17 thermal_zone_trip tracepoint fields:
	//   __data_loc char[] thermal_zone, int id, int trip, enum thermal_trip_type trip_type
	// NOTE: no temperature field — it was removed from this tracepoint in kernel ~6.x.
	// trip_temp and current_temp are set to 0; the userspace collector can query
	// NVML for live temperature if needed.
	e->zone_id      = (__u32)BPF_CORE_READ(ctx, id);
	e->trip_temp    = 0; // not available in this tracepoint
	e->current_temp = 0; // not available in this tracepoint — use NVML
	e->trip_type    = (__u8)BPF_CORE_READ(ctx, trip_type);

	// zone_name: __data_loc string named "thermal_zone" in this tracepoint.
	// Decode the __data_loc encoding: low 16 bits = offset from event start,
	// high 16 bits = length (including NUL).
	{
		__u32 data_loc = BPF_CORE_READ(ctx, __data_loc_thermal_zone);
		__u16 offset = (__u16)(data_loc & 0xFFFF);
		__u16 len    = (__u16)(data_loc >> 16);
		if (len > sizeof(e->zone_name) - 1)
			len = sizeof(e->zone_name) - 1;
		bpf_probe_read_kernel_str(e->zone_name, len, (void *)ctx + offset);
	}

	bpf_ringbuf_submit(e, 0);
	return 0;
}
