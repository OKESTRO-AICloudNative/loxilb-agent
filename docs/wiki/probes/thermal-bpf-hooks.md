---
id: thermal-bpf-hooks
title: Thermal BPF hooks
type: reference
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[thermal-probe]]"
  - "[[ebpf-data-plane]]"
tags: [probe, ebpf, linux-kernel]
sources:
  - pkg/probes/thermal/thermal.bpf.c
phase_introduced: 7
---

## What it lists

The BPF `SEC` handlers compiled into
`pkg/probes/thermal/thermal.bpf.c`. The thermal probe currently
attaches one kprobe to the kernel thermal core; vendor-specific
hooks (GPU thermal IRQ paths, NVML driver thermal callbacks) are
reserved for follow-up plans.

## Why it matters

The kernel thermal core's API surface is small and stable across
recent kernels, but the `thermal_zone_device` layout has changed
between LTS releases (`tz->id` and `tz->type` are CO-RE-stable; the
trip-point array layout is not). When future trip-array enrichment
lands, this reference is the index for updating the kernel-side
struct reads.

## How it works

Handlers in `pkg/probes/thermal/thermal.bpf.c`:

| Handler | Section | Kernel function | Purpose |
|---------|---------|-----------------|---------|
| `thermal_zone_trip_probe` | `kprobe/thermal_zone_trip` | `thermal_zone_trip` | Fires when the kernel thermal core processes a trip point on a thermal zone; reads `tz->id` and `tz->temperature` via `BPF_CORE_READ`, captures `tz->type` as zone_name, emits `thermal_zone_trip_event` to `thermal_events` ringbuf (`pkg/probes/thermal/thermal.bpf.c:42-80`). |

Maps declared in the same file:

- `thermal_events` — `BPF_MAP_TYPE_RINGBUF`, 256 KB capacity,
  dedicated to the thermal probe (`pkg/probes/thermal/thermal.bpf.c:32-35`).
- `license` SEC tag set to "GPL" so the verifier accepts the BPF
  helpers used (`pkg/probes/thermal/thermal.bpf.c:26`).

Wire format payload (`struct thermal_zone_trip_event`, declared in
`gpu-ebpf/headers/tier1_thermal.bpf.h`):

- `zone_id` — kernel thermal zone index from `tz->id`.
- `zone_name[]` — string copy of `tz->type` (e.g.
  `acpitz`, `x86_pkg_temp`, vendor GPU zone names).
- `current_temp` — last-read zone temperature in milliCelsius.
- Reserved-for-trip-walk fields (`trip_temp`, `trip_type`) — zero
  today per `pkg/probes/thermal/thermal.bpf.c:65-68`.

## See also

- [[thermal-probe]] — the Go-side ProbeProvider that consumes these events
- [[ebpf-data-plane]] — overview of the agent's BPF program surface
