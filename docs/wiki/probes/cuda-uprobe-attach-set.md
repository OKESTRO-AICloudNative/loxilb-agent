---
id: cuda-uprobe-attach-set
title: CUDA uprobe attach set
type: reference
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-20
related:
  - "[[cuda-uprobe-monitor]]"
tags: [probe, cuda, ebpf, driver-api]
sources:
  - pkg/drivers/nvidia/cuda_uprobe.go:283-327
  - pkg/drivers/nvidia/cuda_uprobe.go:660-725
  - gpu-ebpf/programs/cuda_runtime_trace.bpf.c
phase_introduced: "2.1"
phase_extended: "09.7"
---

## What it lists

The 38 CUDA functions the [[cuda-uprobe-monitor]] attaches uprobes to —
**35 Runtime API functions** in `libcudart.so` (Phase 2.1) plus **3 Driver
API functions** in `libcuda.so` (Phase 09.7 GAP-09.6-01). Runtime API entries
are declared in the `cudaFunctions` table at `pkg/drivers/nvidia/cuda_uprobe.go:283-327`;
Driver API entries are attached programmatically via `attachDriverAPIUprobes`
at `pkg/drivers/nvidia/cuda_uprobe.go:660-725` against SEC handlers declared
in `gpu-ebpf/programs/cuda_runtime_trace.bpf.c`. Each Runtime API entry
attaches both an entry uprobe and a return uprobe (`hasReturn: true`); the
Driver API set adds 5 SEC handlers (3 entry + 2 uretprobe — `cuMemFree_v2`
is entry-only because PARM1 is the value itself, not a pointer).

## Why it matters

The attach set is the cardinality bound on the agent's GPU
observability — every metric the agent emits for GPU activity
originates from one of these 38 entry points. PyTorch and vLLM
predominantly use the `_ptsz` (per-thread default stream) variants
on CUDA 11.2+; the legacy `cudaLaunchKernel` symbol may be absent
on stripped builds. Phase 2.1 D-07 made the legacy attach
unconditional and added per-variant attach counters
(`pkg/drivers/nvidia/cuda_uprobe.go:196-201`,
`pkg/drivers/nvidia/cuda_uprobe.go:244-249`) so missing symbols
don't bring the probe down — they just don't increment the variant
counter.

**Driver API rationale (Phase 09.7 / GAP-09.6-01).** PyTorch ≥2.0 and vLLM
route ALL GPU memory allocations through `cuMemAlloc_v2` in `libcuda.so`,
bypassing `cudaMalloc` in `libcudart.so` entirely. Before Phase 09.7 the
agent had no visibility into these allocations and `cuda_alloc_count`
stayed at 0 under real inference workloads. The 3 Driver API functions
close this gap; emitted events use the same `GPU_EVENT_MALLOC` /
`GPU_EVENT_FREE` types as Runtime API (with `flags=1` tagging the Driver
source) so the Go collector aggregates them into the same metrics (D-03).

## How it works

The `cudaFunctions` slice
(`pkg/drivers/nvidia/cuda_uprobe.go:283-327`) is iterated at
`AttachProbes` time. Each row attaches via
`link.OpenExecutable` + `Uprobe` and (when `hasReturn` is true) a
matching `Uretprobe`. Runtime API: 35 functions in 7 categories. Driver
API: 3 functions attached separately by `attachDriverAPIUprobes`
(`pkg/drivers/nvidia/cuda_uprobe.go:660-725`) which opens `libcuda.so`
via `link.OpenExecutable` and attaches the 5 SEC handlers individually.

### Memory allocation — Runtime API (7 functions)

- `cudaMalloc` — device memory allocation
- `cudaFree` — device memory release
- `cudaMallocAsync` — stream-ordered async device allocation
- `cudaFreeAsync` — stream-ordered async device release
- `cudaMallocHost` — pinned host memory allocation
- `cudaFreeHost` — pinned host memory release
- `cudaMallocManaged` — unified memory allocation

### Memory allocation — Driver API (3 functions, Phase 09.7)

Attached to `libcuda.so` (NOT `libcudart.so`) via `attachDriverAPIUprobes`
(`pkg/drivers/nvidia/cuda_uprobe.go:660-725`). Library discovered via
`findCUDADriverLibrary` (`:1248-1273`) — 2-tier scan: `/proc/<pid>/maps`
first, then fallback to `PathsConfig.CUDADriverLibSearchPaths` (default
6 entries starting at `/lib/x86_64-linux-gnu/libcuda.so.1`). Stub paths
(`/stubs/libcuda.so`) are rejected (D-07). All attach paths are non-fatal.

- `cuMemAlloc_v2` — Driver API device memory allocation; instrumented as
  uprobe (entry, saves PARM1=dptr_pp + PARM2=size) + uretprobe (reads
  `*dptr_pp` via `bpf_probe_read_user` to get the actual device address)
- `cuMemFree_v2` — Driver API device memory release; entry-only — PARM1
  is the `CUdeviceptr` value itself, not a pointer-to-pointer
- `cuMemAllocManaged` — Driver API unified memory allocation; same
  uprobe+uretprobe pattern as `cuMemAlloc_v2` (PARM3=flags ignored)

PyTorch ≥2.0 and vLLM route ALL GPU memory allocations through these
3 functions, bypassing the Runtime API entirely. See [[cuda-uprobe-monitor]]
for the discovery flow and non-fatal attach semantics. Events emit as
`GPU_EVENT_MALLOC` / `GPU_EVENT_FREE` with `flags=1` so they aggregate
into the same `cuda_alloc_count` / `cuda_active_alloc_bytes` metrics
(see [[apis/cuda-aggregate-metrics]]).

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
- [[apis/cuda-aggregate-metrics]] — `cuda_alloc_count` and `cuda_active_alloc_bytes` aggregate Driver + Runtime API events
