---
id: thermal-probe
title: Thermal probe
type: concept
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[probe-provider-interface]]"
  - "[[thermal-bpf-hooks]]"
  - "[[ringbuf-streaming]]"
tags: [probe, ebpf, phase-7]
sources:
  - pkg/probes/thermal/thermal_linux.go
  - pkg/probes/thermal/thermal.bpf.c
phase_introduced: 7
---

## What it is

The thermal probe is the Phase 7 MON-03 reference `ProbeProvider`
implementation living at `pkg/probes/thermal/`. It attaches a single
kprobe to the kernel thermal core's `thermal_zone_trip` function and
emits a `thermal_zone_trip_event` per active / passive / hot /
critical trip into a dedicated 256 KB ringbuf.

Thermal trips are infrequent but operationally significant — there
is no sampling and a single saturated event would mask a meaningful
hardware signal, so the userspace reader prioritises drop accounting
over throughput.

## Why it matters

GPU throttling is the cross-stack pathology this probe addresses:
the NVML side ([[hardware/nvml-throttle-decode]]) tells you a card
is throttling now; the thermal probe tells you which kernel-side
trip points the system has crossed and when. Correlating the two
lets the agent attribute an inference-latency regression to thermal
events on a specific zone rather than guessing from per-card
telemetry alone.

The probe is also the cleanest example of a low-frequency, high-
signal kprobe — `thermal_zone_trip` fires at most a few times per
minute on a thermally-stressed host, so the entire `Start` path
runs at near-zero CPU cost and the userspace transient-backoff
threshold (10 consecutive ringbuf errors) never trips under normal
operation.

## How it works

`LoadProbes` opens a ringbuf reader against the `thermal_events`
map and `AttachProbes` attaches the kprobe to the kernel symbol
`thermal_zone_trip`. The kernel-side handler
`BPF_KPROBE(thermal_zone_trip_probe, struct thermal_zone_device *tz)`
runs whenever the thermal core processes a trip
(`pkg/probes/thermal/thermal.bpf.c:42-80`). It captures the current
PID as the triggering context, reads the `tz->id` zone index and
`tz->temperature` last-read zone temperature in milliCelsius via
`BPF_CORE_READ`, and copies the zone's `type` string into
`e->zone_name`.

Wire-format payload fields not yet populated (`trip_temp`,
`trip_type`) are reserved for a follow-up plan that walks the trip
point array on the `thermal_zone_device`; they zero-fill today
(`pkg/probes/thermal/thermal.bpf.c:65-68`). Userspace consumers
treat zero `trip_type` as "unspecified" and rely on `zone_name` +
`current_temp` for primary attribution.

The `Start` ringbuf reader follows the same shape as the scheduler
and memory probes: bounded transient-error backoff, 50 ms emit
timeout, drop-and-count on Sink saturation. The
`pkg/probes/thermal/thermal_linux.go` Provider implements the Phase 7
`ProbeProvider` contract end-to-end, including the test seam vars
(`ringbufNewReader`, `bpfLoadObjects`, `linkKprobe`) used by the
Phase 9.1 hermetic tests.

## See also

- [[probe-provider-interface]] — the Phase 7 contract this probe implements
- [[thermal-bpf-hooks]] — handler enumeration for this probe
- [[hardware/nvml-throttle-decode]] — userspace NVML throttle-reason decoding (cross-cluster)
- [[plugin-architecture]] — Phase 7 plugin registry the probe ships under
