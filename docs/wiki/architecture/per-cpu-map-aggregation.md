---
id: per-cpu-map-aggregation
title: Per-CPU map aggregation
type: concept
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[ebpf-data-plane]]"
  - "[[decisions/decision-bug01-possible-cpu]]"
tags: [concept, ebpf, phase-2]
sources:
  - pkg/commonmon/collectors.go:50-79
  - pkg/commonmon/bpf_reader.go:47-87
phase_introduced: 1
---

## What it is

Per-CPU map aggregation is the pattern the agent uses to read
`BPF_MAP_TYPE_PERCPU_HASH` and `BPF_MAP_TYPE_PERCPU_ARRAY` maps. Each
kernel CPU holds an independent slot for each key, so the userspace
read returns N values (one per kernel-possible CPU) that must be summed
to recover the logical total. The userspace MUST size its read buffer
using `ebpf.PossibleCPU()` from the cilium/ebpf library, NOT
`runtime.NumCPU()`.

## Why it matters

`runtime.NumCPU()` returns the number of CPUs available to the Go
runtime (respecting CPU affinity and cgroups), which can be SMALLER
than the kernel's possible-CPU count. A read buffer sized to
`runtime.NumCPU()` is too small for the kernel write side, which writes
to all `possible` slots regardless of cgroup affinity. The result is
silent truncation: the BPF map_lookup_elem call writes past the buffer
or reports partial values, causing per-PID counter drift. Phase 2
BUG-01 made this a hard invariant after the codebase was caught
literal-hardcoding `8` for the CPU count
(`pkg/commonmon/collectors.go:54` documents the prior literal-`8`
regression that BUG-01 fixed).

## How it works

`NewNetworkCollector` (`pkg/commonmon/collectors.go:59-79`) is the
canonical site that caches the possible-CPU count at construction time:

```go
n, err := ebpf.PossibleCPU()
if err != nil || n <= 0 {
    slog.Warn("failed to determine possible CPU count, falling back to 1",
        "err", err)
    n = 1
}
```

`ebpf.PossibleCPU()` reads `/sys/devices/system/cpu/possible` from the
kernel and returns the count of slots the kernel will write to. The
fallback to 1 on procfs-not-mounted (extremely rare) means the
aggregation loop still runs over at least one slot rather than zero,
preserving the invariant that "the loop ran" stays separable from
"the loop produced zero".

The read-side primitive lives at `pkg/commonmon/bpf_reader.go:47-87`
(`ReadPerCPUArray`). It accepts the cached `numCPUs` and returns a
`[][]byte` of length `numCPUs`. The caller (`NetworkCollector.collect`
and siblings) iterates the slices and sums per-counter fields into the
logical total.

The same pattern recurs in `pkg/probes/{scheduler,memory,thermal}/`
collector packages; each owns a similar `numCPUs` field set at
collector construction time, never re-computed per read.

## See also

- [[ebpf-data-plane]] — the source of the per-CPU maps
- [[decisions/decision-bug01-possible-cpu]] — Phase 2 BUG-01 ADR (cross-cluster)
