---
id: cuda-uprobe-monitor
title: CUDA uprobe monitor
type: concept
audience: [developer, integrator]
status: stable
created: 2026-05-17
updated: 2026-05-18
related:
  - "[[cuda-uprobe-attach-set]]"
  - "[[cuda-launch-sync-pairing]]"
  - "[[cuda-graph-launch-tracking]]"
  - "[[kernel-symbolizer-lru]]"
  - "[[per-pid-topk-lru]]"
  - "[[probe-provider-interface]]"
  - "[[cuda-runtime-integration]]"
  - "[[vllm-marker-monitor]]"
  - "[[gpu-device-metrics]]"
tags: [probe, cuda, ebpf, phase-2.1]
sources:
  - pkg/drivers/nvidia/cuda_uprobe.go
  - gpu-ebpf/programs/cuda_runtime_trace.bpf.c
phase_introduced: "2.1"
---

## What it is

The CUDA uprobe monitor is the agent's primary CUDA Runtime API
observability surface. It lives in
`pkg/drivers/nvidia/cuda_uprobe.go` (1446 LoC) and ships
`gpu-ebpf/programs/cuda_runtime_trace.bpf.c` as its kernel-side
counterpart. The monitor attaches uprobes to 35 functions in
`libcudart.so` (memory, copy, sync, kernel-launch, graph-launch,
device-management) and consumes a single ringbuf carrying
`cuda_trace_event` records.

Originally shipped in Phase 1 with the GPU process tracker, the
monitor was refined in Phase 2.1 (METRICS-01a/b) to add the
launch-sync pairing model that produces the
`kernel_execution_time_seconds` histogram, plus the per-PID
kernel-name symbolizer and top-K LRU helpers that bound the metric
cardinality.

## Why it matters

Every GPU-side metric the wiki documents traces back to one of
this probe's handlers. Memory allocation events feed
`gpu_process_memory_*` gauges via `mem_alloc_map`; copy events
contribute to per-process traffic counters; kernel-launch + sync
events pair to produce the per-kernel execution-time histogram;
graph-launch events keep vLLM warmed-graph replay visible. The
monitor is the single most important probe on a GPU node — losing
it blinds the agent to everything happening inside vLLM workers
between the network probe (request-in) and NVML (device-level
metrics).

The monitor is also the source of truth for the `tracked_pids` map
that other CUDA-side handlers filter against, so PID-set churn
(pod restarts, vLLM worker exits) must be reflected here for the
rest of the GPU probe surface to stay accurate.

## How it works

The Go-side orchestrator (`pkg/drivers/nvidia/cuda_uprobe.go`) loads
the bpf2go-generated `cudaTraceObjects` via `ebpfLoadObjects`
(`pkg/drivers/nvidia/cuda_uprobe.go:86-91` declares the test-seam
factory vars), discovers the active `libcudart.so` path via
`/proc/<pid>/maps` scanning, and attaches uprobes / uretprobes to
each function listed in the `cudaFunctions` table
(`pkg/drivers/nvidia/cuda_uprobe.go:283-327`). The 35-function set
covers seven categories — memory alloc/free, host-pinned alloc,
copy/memset, sync, launch, graph launch, and device management —
documented row-by-row in [[cuda-uprobe-attach-set]].

In the kernel, `gpu-ebpf/programs/cuda_runtime_trace.bpf.c` declares
11 BPF maps backing the probe's state machine:

- `events` — the main ringbuf delivered to userspace
  (`gpu-ebpf/programs/cuda_runtime_trace.bpf.c:35-37`).
- `mem_alloc_map`, `malloc_pending`, `memcpy_pending`,
  `memset_pending`, `sync_pending` — per-handler pending-state
  hashes for entry/exit pairing.
- `correlation_map`, `device_context_map` — per-PID/per-stream
  correlation state.
- `tracked_pids` — the userspace-managed allowlist; non-tracked
  PIDs short-circuit out of every handler.
- `pending_launches` — keyed by `(pid, tid, stream)`; populated
  by the kernel-launch entry uprobes
  (`gpu-ebpf/programs/cuda_runtime_trace.bpf.c:171-175`).
- `kernel_agg` — per-PID kernel-name aggregation buffer fed by
  the sync-side pairing helper.

Launch-sync pairing (Phase 2.1 METRICS-01a) is the model that
produces `kernel_execution_time_seconds`. The entry-side uprobe
for `cudaLaunchKernel` (and its 5 variants) pushes the launch
timestamp + kernel function pointer into `pending_launches`
(`gpu-ebpf/programs/cuda_runtime_trace.bpf.c:942-952`). The
`cuda_pair_sync_to_launch` helper
(`gpu-ebpf/programs/cuda_runtime_trace.bpf.c:1121-1147`), invoked
from the three sync-entry uprobes, looks the launch back up,
computes the elapsed time, and aggregates into `kernel_agg`. See
[[cuda-launch-sync-pairing]] for the full pairing protocol.

Userspace consumes the ringbuf and dispatches events into
`processStats` and `allocations` maps under the monitor's mutex
(`pkg/drivers/nvidia/cuda_uprobe.go:221-223`). Kernel-name
resolution and cardinality control are owned by the
`kernelSymbolizer` and `kernelTopK` helpers
([[kernel-symbolizer-lru]], [[per-pid-topk-lru]]) referenced at
`pkg/drivers/nvidia/cuda_uprobe.go:237-242`.

## When to use

Three observation surfaces sit side-by-side on a GPU node; pick the
one whose granularity matches the question you are asking:

- **CUDA uprobe monitor (this note)** — framework-agnostic attach to
  `libcudart.so` with per-PID kernel-launch granularity; observes any
  CUDA workload, not just vLLM. Prefer this when the workload uses
  CUDA but does not (or cannot) load `libvllm_markers.so`.
- **vLLM marker monitor** (see [[vllm-marker-monitor]] —
  `pkg/aimon/vllm/vllm_marker_monitor.go`) — precise inference-
  lifecycle phases (prefill, decode, sample); vLLM-specific; requires
  the marker library injected via `LD_PRELOAD`. Prefer this when the
  workload is vLLM and request-lifecycle phase resolution matters
  more than CUDA-call granularity.
- **NVML device polling** (see [[gpu-device-metrics]]) — device-level
  health (temperature, power, ECC, throttling) at coarse poll
  cadence with no per-PID granularity. Prefer this when the question
  is about the device, not the workload.

These three surfaces compose — most production deployments enable all three.

## See also

- [[cuda-uprobe-attach-set]] — reference table of the 35 attached CUDA functions
- [[cuda-launch-sync-pairing]] — the launch/sync pairing protocol that produces kernel-time metrics
- [[cuda-graph-launch-tracking]] — `cudaGraphLaunch` handler model used by vLLM warmed-graph replay
- [[kernel-symbolizer-lru]] — per-PID func_ptr → demangled-name LRU
- [[per-pid-topk-lru]] — per-PID kernel-name top-K cardinality control
- [[vllm-marker-monitor]] — peer observation surface for vLLM request-lifecycle phases
- [[gpu-device-metrics]] — peer observation surface for device-level health via NVML polling
- [[architecture/probe-provider-interface]] — the Phase 7 contract future-relocated CUDA probes will adopt
- [[troubleshooting/troubleshoot-cuda-lib-not-found]] — diagnostic flow when uprobe attach fails (cross-cluster)
