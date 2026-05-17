---
id: cuda-graph-launch-tracking
title: CUDA Graph launch tracking
type: concept
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[cuda-uprobe-attach-set]]"
  - "[[cuda-launch-sync-pairing]]"
  - "[[cuda-uprobe-monitor]]"
tags: [probe, cuda, ebpf, phase-2.1]
sources:
  - pkg/drivers/nvidia/cuda_uprobe.go:317-318
  - gpu-ebpf/programs/cuda_runtime_trace.bpf.c
phase_introduced: "2.1"
---

## What it is

CUDA Graph launch tracking covers the two `cudaGraphLaunch*` entry
points the monitor attaches uprobes to:

- `cudaGraphLaunch` — replay a previously-captured graph against
  a stream.
- `cudaGraphLaunch_ptsz` — same, but with the per-thread default
  stream variant used on CUDA 11.2+.

Both are declared in the `cudaFunctions` table at
`pkg/drivers/nvidia/cuda_uprobe.go:317-318` and attached together
with the regular launch / sync set.

## Why it matters

vLLM uses CUDA Graphs aggressively. During the model-warmup phase,
vLLM captures the entire forward pass (attention + MLP + sampling
fused into a single graph) and replays it via `cudaGraphLaunch` for
every subsequent inference step. Without graph-launch handlers, the
agent would miss the bulk of vLLM's per-token GPU activity: legacy
`cudaLaunchKernel` events would stop appearing once warmup
completes, and the agent would falsely conclude the GPU is idle.

Distinguishing graph-launch from legacy-launch in metrics also
helps operators identify whether a deployment is taking advantage of
graph capture (the modern, faster path) or falling back to per-kernel
launches (a regression signal).

## How it works

Both `cudaGraphLaunch` and `cudaGraphLaunch_ptsz` are attached as
entry-and-return uprobe pairs (`hasReturn: true` in the
`cudaFunctions` table at
`pkg/drivers/nvidia/cuda_uprobe.go:317-318`). The kernel-side BPF
program flow lives in
`gpu-ebpf/programs/cuda_runtime_trace.bpf.c` and follows the same
pattern as the regular launch handlers: capture the launch
timestamp on entry, populate the launch event payload on return.

Unlike per-kernel launches, a graph replay does not have a single
kernel function pointer — it represents an opaque, captured DAG of
work. The handlers therefore record the graph handle (the
`PT_REGS_PARM1(ctx)` argument to `cudaGraphLaunch`) rather than a
kernel name, and the userspace side reports the activity under a
synthetic kernel-name placeholder so the metric stays consistent
with the launch / sync pairing model.

Phase 2.1 D-07 enabled both graph handlers unconditionally and
folded their attach success into the per-variant
`launchVariants` counter
(`pkg/drivers/nvidia/cuda_uprobe.go:200-201`): a deployment that
attaches `cudaGraphLaunch_ptsz` but not `cudaLaunchKernel` still
reports healthy state, because at least one launch variant
attached.

## See also

- [[cuda-uprobe-attach-set]] — the full 35-function attach set including these two graph handlers
- [[cuda-launch-sync-pairing]] — the pairing protocol the graph handlers participate in via `pending_launches`
- [[cuda-uprobe-monitor]] — the monitor that owns the attach + ringbuf consumer loop
