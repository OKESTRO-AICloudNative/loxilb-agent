---
id: cuda-uprobe-attach-set
title: CUDA uprobe attach set
type: reference
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[cuda-uprobe-monitor]]"
tags: [probe, cuda, ebpf]
sources:
  - pkg/drivers/nvidia/cuda_uprobe.go:283-327
  - gpu-ebpf/programs/cuda_runtime_trace.bpf.c
phase_introduced: "2.1"
---

## What it lists

The 35 CUDA Runtime API functions the
[[cuda-uprobe-monitor]] attaches uprobes to. The canonical
declaration is the `cudaFunctions` table at
`pkg/drivers/nvidia/cuda_uprobe.go:283-327`. Each entry attaches
both an entry uprobe and a return uprobe (`hasReturn: true`) so the
kernel side can pair entry timestamps with return-side payload data
(allocated pointer, byte count, success/failure).

## Why it matters

The attach set is the cardinality bound on the agent's GPU
observability — every metric the agent emits for GPU activity
originates from one of these 35 entry points. PyTorch and vLLM
predominantly use the `_ptsz` (per-thread default stream) variants
on CUDA 11.2+; the legacy `cudaLaunchKernel` symbol may be absent
on stripped builds. Phase 2.1 D-07 made the legacy attach
unconditional and added per-variant attach counters
(`pkg/drivers/nvidia/cuda_uprobe.go:196-201`,
`pkg/drivers/nvidia/cuda_uprobe.go:244-249`) so missing symbols
don't bring the probe down — they just don't increment the variant
counter.

## How it works

The `cudaFunctions` slice
(`pkg/drivers/nvidia/cuda_uprobe.go:283-327`) is iterated at
`AttachProbes` time. Each row attaches via
`link.OpenExecutable` + `Uprobe` and (when `hasReturn` is true) a
matching `Uretprobe`. The 35 functions group into seven categories:

### Memory allocation (7 functions)

- `cudaMalloc` — device memory allocation
- `cudaFree` — device memory release
- `cudaMallocAsync` — stream-ordered async device allocation
- `cudaFreeAsync` — stream-ordered async device release
- `cudaMallocHost` — pinned host memory allocation
- `cudaFreeHost` — pinned host memory release
- `cudaMallocManaged` — unified memory allocation

### Memory operations (5 functions)

- `cudaMemcpy` — synchronous host↔device copy
- `cudaMemcpyAsync` — stream-ordered async copy
- `cudaMemset` — synchronous device memset
- `cudaMemsetAsync` — stream-ordered async memset
- `cudaMemGetInfo` — query device free/total memory

### Kernel launch — legacy + modern + internal variants (6 functions)

- `cudaLaunchKernel` — legacy public API (Phase 2.1 D-07: re-enabled unconditionally)
- `cudaLaunchKernel_ptsz` — per-thread default stream (PyTorch's primary launch)
- `cudaLaunchKernelExC` — extended-config launch (CUDA 11.2+)
- `cudaLaunchKernelExC_ptsz` — extended-config + per-thread stream
- `__cudaLaunchKernel` — internal launch variant
- `__cudaLaunchKernel_ptsz` — internal + per-thread stream

### CUDA Graph launch (2 functions)

- `cudaGraphLaunch` — replay a captured graph (vLLM warmup pattern)
- `cudaGraphLaunch_ptsz` — graph launch with per-thread stream

See [[cuda-graph-launch-tracking]] for the graph-handler model.

### Synchronization (3 functions)

- `cudaDeviceSynchronize` — device-wide barrier
- `cudaStreamSynchronize` — per-stream barrier
- `cudaEventSynchronize` — wait on event

The three sync-entry uprobes invoke
`cuda_pair_sync_to_launch`
(`gpu-ebpf/programs/cuda_runtime_trace.bpf.c:1121-1147`) to look
up the matching launch in `pending_launches`. See
[[cuda-launch-sync-pairing]] for the pairing protocol.

### Device management (2 functions)

- `cudaSetDevice` — bind calling thread to a device
- `cudaGetDevice` — query the bound device

## See also

- [[cuda-uprobe-monitor]] — the monitor that owns this attach set
- [[cuda-launch-sync-pairing]] — how the launch + sync entries pair to produce kernel-time metrics
- [[cuda-graph-launch-tracking]] — how `cudaGraphLaunch` handlers map to vLLM warmed-graph replay
