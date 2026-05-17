---
id: cuda-launch-sync-pairing
title: CUDA launch / sync pairing
type: concept
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[cuda-uprobe-monitor]]"
  - "[[per-pid-topk-lru]]"
  - "[[kernel-symbolizer-lru]]"
tags: [probe, cuda, ebpf, phase-2.1]
sources:
  - gpu-ebpf/programs/cuda_runtime_trace.bpf.c
  - pkg/drivers/nvidia/cuda_uprobe.go
phase_introduced: "2.1"
---

## What it is

Launch-sync pairing is the kernel-side protocol that converts paired
`cudaLaunchKernel*` + `cuda*Synchronize` uprobe events into the
`kernel_execution_time_seconds` histogram. Phase 2.1 METRICS-01a
introduced the `pending_launches` map and the
`cuda_pair_sync_to_launch` helper; METRICS-01b added the per-PID
top-K + symbolizer that bound the `kernel_name` label cardinality.

The pairing happens entirely in BPF — userspace receives already-
paired aggregates via the `kernel_agg` map rather than reconstructing
launches from raw event streams. This bounds the userspace event
rate to the kernel-side aggregation tick instead of the raw
launch-and-sync rate, which can exceed 100K ops/sec on a busy node.

## Why it matters

GPU kernel-execution time is the load-bearing signal for diagnosing
inference slowdowns. Without pairing, the agent would see launch
events (a kernel function pointer + timestamp) and sync events
(a stream id + timestamp) as independent streams and would have to
reconstruct the pairing in userspace — at the price of holding all
pending launches in Go-side state, plus the cardinality of doing so
across thousands of pending kernels.

The kernel-side approach also lets the probe emit aggregated
samples (count + sum of elapsed times) per `(pid, kernel_name)`
key rather than one event per pairing, which is the cardinality
break that makes the metric tractable.

## How it works

The pairing protocol has three phases:

**1. Launch entry — push to `pending_launches`**

The entry-side uprobe for `cudaLaunchKernel` (and its 5 variants in
[[cuda-uprobe-attach-set]]) captures `(pid, tid, stream, function
pointer, launch_ts)` and stores the launch under a 3-tuple key:

- Key: `struct pending_launch_key { u32 pid; u32 tid; u64 stream; }`
- Value: `struct pending_launch_val { u64 ts; u64 func_ptr; }`

The map is declared at
`gpu-ebpf/programs/cuda_runtime_trace.bpf.c:171-175`. The launch
entry uprobe pushes at
`gpu-ebpf/programs/cuda_runtime_trace.bpf.c:942-952`.

**2. Sync entry — pop and pair**

`cuda_pair_sync_to_launch`
(`gpu-ebpf/programs/cuda_runtime_trace.bpf.c:1121-1147`) is invoked
from each of the three sync-entry uprobes:

- `cudaDeviceSynchronize` (entry at
  `gpu-ebpf/programs/cuda_runtime_trace.bpf.c:1153`) calls with
  `stream=0` because device-wide sync drains all streams.
- `cudaStreamSynchronize` (entry at
  `gpu-ebpf/programs/cuda_runtime_trace.bpf.c:1218`) calls with
  the explicit stream argument from `PT_REGS_PARM1(ctx)`.
- `cudaEventSynchronize` (entry at
  `gpu-ebpf/programs/cuda_runtime_trace.bpf.c:1275`) calls with
  `stream=0` for the simpler event-wait case.

The helper looks up `pending_launches` with the matching key,
computes `elapsed = now - plv->ts`, aggregates into `kernel_agg`
keyed by `(pid, kernel_name_hash)`, and deletes the
`pending_launches` entry.

**3. Userspace aggregation**

The Go side drains `kernel_agg` periodically (the userspace tick),
resolves `func_ptr → demangled name` via [[kernel-symbolizer-lru]],
applies [[per-pid-topk-lru]] to bound the label cardinality, and
emits the `kernel_execution_time_seconds` histogram observation.
The per-variant attach counters
(`pkg/drivers/nvidia/cuda_uprobe.go:200-201`) determine whether the
monitor reports healthy state: any launch variant + at least one
sync variant must be attached for the pairing path to produce
metrics.

The pairing is also the Phase 2.1 D-12 decision boundary: the
`tracked_pids` map filters non-traced PIDs out before they hit any
of these handlers
(`gpu-ebpf/programs/cuda_runtime_trace.bpf.c:149-153`), keeping
both the BPF map memory and the `kernel_agg` cardinality bounded
to the actively-tracked PID set.

## See also

- [[cuda-uprobe-monitor]] — the monitor that drives this pairing
- [[cuda-uprobe-attach-set]] — the 35 functions, including the launch + sync attach points
- [[per-pid-topk-lru]] — the userspace cardinality control applied on top of the pairing output
- [[kernel-symbolizer-lru]] — the func_ptr → demangled-name resolver used during userspace aggregation
- [[decisions/decision-kernel-metrics-cpu-side-approximation]] — Phase 2.1 decision motivating the CPU-side pairing approach (cross-cluster)
