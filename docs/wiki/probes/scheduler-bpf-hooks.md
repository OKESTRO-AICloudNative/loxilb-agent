---
id: scheduler-bpf-hooks
title: Scheduler BPF hooks
type: reference
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[scheduler-probe]]"
  - "[[ebpf-data-plane]]"
tags: [probe, ebpf, linux-kernel]
sources:
  - pkg/probes/scheduler/scheduler.bpf.c
phase_introduced: 7
---

## What it lists

The complete set of BPF `SEC` handlers compiled into
`pkg/probes/scheduler/scheduler.bpf.c`. The scheduler probe attaches
exactly one kprobe; this reference exists so future probe additions
have a single page to update when the SEC count changes.

## Why it matters

Reference notes are how the wiki keeps attach-surface drift honest.
When a new context-switch hook lands (e.g. `try_to_wake_up` for
runqueue-enqueue latency), the diff is one row added here plus a
corresponding bullet in [[scheduler-probe]]. The Phase 9.5-09 lint
pass cites this file's `sources:` path to verify the row count still
matches reality.

## How it works

Handlers in `pkg/probes/scheduler/scheduler.bpf.c`:

| Handler | Section | Kernel function | Purpose |
|---------|---------|-----------------|---------|
| `scheduler_switch` | `kprobe/finish_task_switch` | `finish_task_switch` | Fires after every context switch, in the context of the next task; reads `prev` task's tgid and `__state`, filters idle/kernel pairs via `sched_should_trace_switch`, emits `sched_switch_event` to `sched_events` ringbuf (`pkg/probes/scheduler/scheduler.bpf.c:39-92`). |

Maps declared in the same file:

- `sched_events` — `BPF_MAP_TYPE_RINGBUF`, 256 KB capacity, dedicated
  to the scheduler probe (`pkg/probes/scheduler/scheduler.bpf.c:31-34`).
- `license` SEC tag set to "GPL" so the verifier accepts BPF helpers
  reserved for GPL-licensed programs (`pkg/probes/scheduler/scheduler.bpf.c:25`).

Header-level helpers used by the handler:

- `sched_should_trace_switch(prev_pid, next_pid, prev_state)` — noise-
  reduction filter; defined in `gpu-ebpf/headers/tier1_sched.bpf.h`.
- `sched_is_voluntary_switch(prev_state)` — sets the voluntary vs
  preempted flag on the emitted event.

## See also

- [[scheduler-probe]] — the Go-side ProbeProvider that consumes these events
- [[ebpf-data-plane]] — overview of the agent's BPF program surface
