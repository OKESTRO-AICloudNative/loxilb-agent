---
id: decision-kernel-metrics-cpu-side-approximation
title: Kernel metrics ship as CPU-side approximations
type: decision
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[cuda-launch-sync-pairing]]"
  - "[[kernel-uprobe-metrics]]"
tags: [decision, cuda, phase-2.1]
sources:
  - .planning/phases/02.1-kernel-metrics-recovery-inserted/02.1-CONTEXT.md
phase_introduced: "2.1"
---

## What was decided

Phase 2.1 (the inserted "kernel-metrics-recovery" phase) shipped four kernel
metrics — METRICS-01a/b/c/d — under an explicit honesty discipline: each
metric is documented as a **CPU-side approximation** rather than as an
on-device measurement. The canonical example is
`loxilb_agent_kernel_execution_time_seconds`, populated as the time delta
between `cudaLaunchKernel` and the next observed stream-sync event on the
same CUDA stream (Phase 2.1 D-01 / D-02), with labels `{pid, kernel_name}`
per D-10. The metric documentation, dashboard panels, and the CONVENTIONS.md
note all use the phrase "CPU-side approximation"; no metric is labelled or
described as on-device kernel time.

## Why

SASS-level on-device kernel timing requires CUPTI (the NVIDIA profiler
toolkit) or a bpftime-style userspace eBPF runtime; neither was available
once bpftime was removed (see [[decision-remove-bpftime]]) and CUPTI was
deferred. The uprobe path can observe launch and sync calls, which means it
can compute launch→sync time deltas — these are correlated with on-device
execution time but include CPU-side scheduling, driver queueing, and stream
serialization overhead. Shipping the metric labelled as on-device would have
misled operators into using it as a kernel-tuning signal; shipping nothing
would have left the kernel-timing axis empty until v2 brought CUPTI online.
The compromise — ship the approximation under an honest name — gave
operators a useful proxy with the caveat made explicit.

## Consequences

METRICS-01a/b/c/d are stable user-facing metrics. METRICS-02 sits in the
backlog tracking the on-device fidelity uplift (CUPTI integration is its
canonical implementation path). The `kernel_*` family's documentation
(see [[kernel-uprobe-metrics]]) and the launch/sync pairing protocol (see
[[cuda-launch-sync-pairing]]) both call out the approximation. Future
hardware probes that produce kernel-timing data must follow the same
discipline: name the measurement honestly, document what it is and isn't,
and let operators decide whether the proxy is good enough for their use.

## See also

- [[cuda-launch-sync-pairing]] — the launch/sync correlation protocol
- [[kernel-uprobe-metrics]] — the `kernel_*` family reference
