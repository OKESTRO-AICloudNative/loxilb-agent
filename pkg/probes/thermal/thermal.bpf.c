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
// processes a thermal zone trip point (active/passive/hot/critical). tz
// is the thermal_zone_device whose trip fired; current is the task
// running when the thermal interrupt/poll handler executed. Thermal
// trips are infrequent and operationally significant — no sampling.
SEC("kprobe/thermal_zone_trip")
int BPF_KPROBE(thermal_zone_trip_probe, struct thermal_zone_device *tz)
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
	e->hdr.tid            = (__u32)bpf_get_current_pid_tgid();
	e->hdr.framework_type = AI_FRAMEWORK_THERMAL_PROBE;
	e->hdr.event_type     = TIER1_THERMAL_ZONE_TRIP;
	e->hdr.cpu_id         = (__u8)bpf_get_smp_processor_id();

	e->zone_id      = 0;
	e->trip_temp    = 0;
	e->current_temp = 0;
	e->trip_type    = 0;

	if (tz) {
		// thermal_zone_device.id is the kernel's thermal zone index;
		// .temperature is the last-read zone temperature in mC.
		e->zone_id      = (__u32)BPF_CORE_READ(tz, id);
		e->current_temp = (__u32)BPF_CORE_READ(tz, temperature);
		BPF_CORE_READ_STR_INTO(&e->zone_name, tz, type);
	}

	bpf_ringbuf_submit(e, 0);
	return 0;
}
