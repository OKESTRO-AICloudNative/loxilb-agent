---
id: decision-bug01-possible-cpu
title: Use ebpf.PossibleCPU() for per-CPU map aggregation
type: decision
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[per-cpu-map-aggregation]]"
tags: [decision, ebpf, phase-2]
sources:
  - .planning/phases/02-critical-bug-fixes/02-CONTEXT.md
phase_introduced: 2
---

## What was decided

Phase 2 BUG-01 replaced every use of Go's `runtime.NumCPU()` with the
cilium/ebpf library's `ebpf.PossibleCPU()` at the per-CPU-map aggregation
sites. The new helper returns the number of "possible" CPUs that the kernel
will allocate slots for in `BPF_MAP_TYPE_PERCPU_HASH` and
`BPF_MAP_TYPE_PERCPU_ARRAY` maps — a value driven by the host kernel's
`/sys/devices/system/cpu/possible` topology, not by the Go runtime's view of
schedulable CPUs.

## Why

The two counts disagree in practice. In containers with restricted CPU
cgroups, `runtime.NumCPU()` reports the cgroup quota (often a single-digit
fraction of the host); `ebpf.PossibleCPU()` reports the kernel's full
possible-CPU set (which the BPF subsystem actually uses to size per-CPU
maps). The agent must aggregate every per-CPU slot to compute correct
per-process totals — using `runtime.NumCPU()` truncated the read at the
container's quota, dropping events that the kernel had stored in slots above
that index. The bug manifested as systematically-undercount CUDA / kernel /
network metrics in containerized deployments, with the undercount fraction
matching the cgroup CPU quota. The fix was a global replacement at every
per-CPU-map read site (the canonical pattern documented in
[[per-cpu-map-aggregation]]).

## Consequences

Per-CPU aggregation is correct on any host regardless of container CPU
limits. BUG-01 is closed. Future code touching per-CPU maps must use
`ebpf.PossibleCPU()` — this is a project-wide invariant. `runtime.NumCPU()`
remains the right call for Go-runtime sizing (channel buffers, worker pools)
where the cgroup quota is what matters. See
`.planning/phases/02-critical-bug-fixes/02-CONTEXT.md` for the full
investigation log and the wider context of the Phase 2 critical-bug-fixes
batch.

## See also

- [[per-cpu-map-aggregation]] — the runtime pattern in implementation form
