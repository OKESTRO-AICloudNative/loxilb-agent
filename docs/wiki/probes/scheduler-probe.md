---
id: scheduler-probe
title: Scheduler probe
type: concept
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[probe-provider-interface]]"
  - "[[scheduler-bpf-hooks]]"
  - "[[ringbuf-streaming]]"
  - "[[howto-enable-probes]]"
tags: [probe, ebpf, phase-7]
sources:
  - pkg/probes/scheduler/scheduler_linux.go
  - pkg/probes/scheduler/scheduler.bpf.c
phase_introduced: 7
---

## What it is

The scheduler probe is the Phase 7 MON-01 reference `ProbeProvider`
implementation living at `pkg/probes/scheduler/`. It attaches a single
kprobe to `finish_task_switch` and emits a `SwitchEvent` per
non-idle context switch into a dedicated 256 KB ringbuf owned by the
probe package. Downstream Sink consumers (`pkg/probes/probe.go:67-69`)
downcast the typed payload by `ProbeName == "scheduler"`.

This is one of the three reference probes (alongside the memory and
thermal probes) that Phase 7 used to validate the `ProbeProvider`
contract — every method on `schedulerProbe` (`Name`, `LoadProbes`,
`AttachProbes`, `DetachProbes`, `Start`, `Collectors`) is the
single-package model future probes follow.

## Why it matters

Context-switch visibility is the foundation of runqueue-latency
signals: by counting voluntary versus preempted switches per task and
recording the previous task's `__state`, the userspace collector can
compute downstream metrics (run-queue depth proxies, contention
heatmaps) without polling `/proc/sched_debug`. The probe is the
canonical example agents follow when adding new kernel-event sources:
self-contained package, dedicated ringbuf, push-model reader, no
shared global state with other probes (D-03 isolation).

The probe also exercises the canonical test-seam pattern (Phase 9.1):
`ringbufNewReader`, `bpfLoadObjects`, and `linkKprobe` are package-
private factory `var`s replaced by tests for hermetic execution
(`pkg/probes/scheduler/scheduler_linux.go:60-78`).

## How it works

`LoadProbes` (`pkg/probes/scheduler/scheduler_linux.go:146-167`)
calls the bpf2go-generated `loadSchedTraceObjects` and opens a
`ringbuf.Reader` against the `SchedEvents` map. `AttachProbes`
(`pkg/probes/scheduler/scheduler_linux.go:172-187`) attaches the
single kprobe via `linkKprobe(kprobeTarget, ...)` where
`kprobeTarget == "finish_task_switch"`
(`pkg/probes/scheduler/scheduler_linux.go:83`).

In kernel space, `BPF_KPROBE(scheduler_switch, struct task_struct *prev)`
runs after every completed context switch
(`pkg/probes/scheduler/scheduler.bpf.c:39-92`). It filters out
idle/kernel-only switches via the `sched_should_trace_switch` helper,
reserves a `struct sched_switch_event` from the dedicated ringbuf,
populates the 32-byte `tier1_event_header` plus the 32-byte payload
(prev_pid, next_pid, prev_state, runqueue_latency_ns, prev_comm), and
submits. Ringbuf saturation drops on the kernel side and surfaces as
the userspace `events_dropped_total` counter.

`Start` invokes `readEvents`
(`pkg/probes/scheduler/scheduler_linux.go:222-315`) which loops on
`rb.Read()`, decodes a 64-byte wire-format `SwitchEvent` via
`decodeEvent` (`pkg/probes/scheduler/scheduler_linux.go:335-355`), and
calls `sink.Emit` with a 50 ms timeout. On saturation Emit returns,
the probe increments `eventsDropped`, and the loop continues — the
non-blocking drop pattern mirrors
`pkg/aimon/vllm/vllm_marker_monitor.go:1171-1177`. Transient ringbuf
errors are tolerated up to 10 consecutive failures before the reader
returns a hard error that fails the parent errgroup.

## See also

- [[probe-provider-interface]] — the contract this probe implements
- [[scheduler-bpf-hooks]] — the kprobe handler enumeration
- [[ringbuf-streaming]] — the kernel-to-userspace push primitive
- [[plugin-architecture]] — Phase 7 plugin model the probe ships under
