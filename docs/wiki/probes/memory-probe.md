---
id: memory-probe
title: Memory probe
type: concept
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[probe-provider-interface]]"
  - "[[memory-bpf-hooks]]"
  - "[[ringbuf-streaming]]"
tags: [probe, ebpf, phase-7]
sources:
  - pkg/probes/memory/memory_linux.go
  - pkg/probes/memory/memory.bpf.c
phase_introduced: 7
---

## What it is

The memory probe is the Phase 7 MON-02 reference `ProbeProvider`
implementation under `pkg/probes/memory/`. It attaches a kprobe to
`oom_kill_process` and emits a `mem_oom_event` per OOM kill into a
dedicated 256 KB ringbuf. The probe owns its full data plane (D-03);
no sharing with other probes' ringbufs.

Where the scheduler probe handles a high-frequency hook
(`finish_task_switch` fires on every context switch), the memory
probe handles a low-frequency, operationally-critical hook: every
event is significant, so there is no sampling.

## Why it matters

OOM kills are a load-bearing signal for GPU workloads: a kernel-side
OOM that terminates a vLLM worker is the difference between a
silent restart and a measurable SLO breach in front of loxilb's
routing tier. The probe captures both the triggered PID (the task
whose allocation drove the system into OOM) and the killed PID (the
task the kernel selected as the victim), giving the userspace
collector enough context to attribute the kill back to a Kubernetes
pod via `pkg/drivers/nvidia` pod-to-PID maps.

The probe is also the canonical low-rate-hook example for new
contributors: a single `oom_kill_process` kprobe with a fixed
`mem_oom_event` payload is the simplest possible `ProbeProvider`
implementation and slots cleanly into the Phase 7 registry without
any tuning knobs.

## How it works

`AttachProbes` attaches the kprobe to `oom_kill_process`. In kernel
space, `BPF_KPROBE(memory_oom_kill, struct oom_control *oc)` runs
when the OOM killer selects a victim
(`pkg/probes/memory/memory.bpf.c:41-86`). It reads `oc->chosen`
(the victim `task_struct *`), captures the victim's `tgid`, reserves
a `struct mem_oom_event` from `memory_events`
(`pkg/probes/memory/memory.bpf.c:32-35`), populates the
`tier1_event_header` plus the OOM payload (killed_pid,
triggered_pid, victim's comm), and submits to the ringbuf.

The userspace `Start` path follows the same `readEvents` shape as
the scheduler probe: bounded transient-error backoff, 50 ms emit
timeout, drop-and-count on Sink saturation. Phase 7 D-03 isolation
means the userspace reader contends only with its own producer — a
saturated common-probe ringbuf elsewhere in the agent has no effect
on OOM-event throughput.

Per-event fields not yet populated by the BPF program
(`total_vm_kb`, `rss_kb`, `oom_score_adj`, `pages_freed`) are set
to zero (`pkg/probes/memory/memory.bpf.c:75-78`); the userspace
side surfaces them as the wire-format reserves for future
enrichment.

## See also

- [[probe-provider-interface]] — the Phase 7 contract this probe implements
- [[memory-bpf-hooks]] — handler enumeration for this probe
- [[ringbuf-streaming]] — the kernel-to-userspace push primitive
- [[plugin-architecture]] — Phase 7 plugin registry the probe ships under
