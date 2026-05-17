---
id: cuda-runtime-integration
title: CUDA runtime library integration
type: concept
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[probes/cuda-uprobe-monitor]]"
  - "[[probes/cuda-uprobe-attach-set]]"
  - "[[probes/cuda-launch-sync-pairing]]"
  - "[[hardware/cuda-lib-discovery]]"
tags: [integration, cuda, ebpf, phase-1]
sources:
  - gpu-ebpf/programs/cuda_runtime_trace.bpf.c
  - pkg/drivers/nvidia/cuda_uprobe.go
  - pkg/drivers/nvidia/cuda_uprobe.go:1275-1346
  - pkg/drivers/nvidia/cuda_uprobe.go:495-620
phase_introduced: 1
---

## What it is

The CUDA runtime integration attaches eBPF uprobes to `libcudart.so`
so the agent can observe every CUDA runtime API call without
modifying the GPU application. This is the surface for kernel-
launch / sync pairing (the backing for the
`kernel_execution_time_seconds` histogram), CUDA memory allocation
tracking (the `cuda_*` per-PID metric family), and `cudaGraphLaunch`
observation for vLLM's warmed-graph replay path.

The integration is framework-agnostic: any process linked against
`libcudart.so` is observable. This is what lets the agent observe
inference engines that don't expose markers (or pre-vLLM workloads
that pre-date the marker library).

## Why it matters

`libcudart.so` is the universal shim every CUDA workload calls
through. By attaching uprobes there instead of inside a specific
framework, the agent gets:

- **Coverage** — vLLM, Triton, PyTorch, TensorRT, any homegrown
  CUDA C++ — they all flow through `libcudart.so`.
- **Stability** — the CUDA runtime ABI changes slowly compared to
  framework internals. A uprobe attached to `cudaMalloc` keeps
  working across PyTorch upgrades.
- **Pairing primitives** — `cudaLaunchKernel` / `cudaDeviceSynchronize`
  pairs collapse into per-kernel execution times (see
  `[[probes/cuda-launch-sync-pairing]]`).

This integration is also what makes the eBPF data plane *useful*
rather than purely observability-of-eBPF-itself. The kprobe-based
GPU memory tracking from earlier designs (`gpu_mon.c`) was
deprecated in favor of this uprobe-based approach because
`libcudart.so` is the right abstraction layer: it sees user-space
intent (kernel launches, allocations) rather than just driver-side
side effects.

## How it works

The integration has three layers:

### 1. The BPF program

`gpu-ebpf/programs/cuda_runtime_trace.bpf.c` defines 35 SEC handlers
— see `[[probes/cuda-uprobe-attach-set]]` for the enumerated set.
Each handler records the call (function name, args, PID, timestamp)
into a per-PID hash map; the userspace side periodically aggregates
and drains. The set covers four categories:

- Memory allocation: `cudaMalloc`, `cudaFree`, `cudaMallocAsync`,
  `cudaFreeAsync`, `cudaMallocManaged`, `cudaMallocHost`.
- Memory copy: `cudaMemcpy`, `cudaMemcpyAsync`, `cudaMemset`.
- Kernel launch + sync: `cudaLaunchKernel`, `cudaLaunchKernelExC`,
  `cudaDeviceSynchronize`, `cudaStreamSynchronize`.
- CUDA Graph: `cudaGraphLaunch`, `cudaGraphInstantiate`,
  `cudaGraphExecDestroy` (Phase 2.1 refinement for vLLM's warmed-
  graph replay path).

### 2. The userspace orchestrator

`pkg/drivers/nvidia/cuda_uprobe.go` is the Go side of the
integration. The `CUDAUprobeMonitor` struct (declared near
`pkg/drivers/nvidia/cuda_uprobe.go:200-270`) tracks:

- `allCudartPaths` (`cuda_uprobe.go:209`) — every discovered
  `libcudart.so` path on the host.
- BPF program references and per-symbol link handles.

The attach lifecycle is at
`pkg/drivers/nvidia/cuda_uprobe.go:495-620` in `attachUprobes`. It
walks `allCudartPaths` and calls
`link.OpenExecutable(path).Uprobe(symbol, prog, nil)` for each of
the 35 symbols.

### 3. CUDA library discovery

The integration only works if the agent knows where `libcudart.so`
lives — which is non-trivial because CUDA libraries can come from
the host driver, the host CUDA toolkit, or pip-bundled PyTorch/vLLM
wheels (each at a different path). Discovery logic lives in
`discoverAllCUDARuntimeLibraries` at
`pkg/drivers/nvidia/cuda_uprobe.go:1275-1346`, with the search-path
configuration at `pkg/drivers/nvidia/cuda_uprobe.go:1107-1120` and
the per-PID `/proc/<pid>/maps` fallback. See
`[[hardware/cuda-lib-discovery]]` for the 3-tier search +
`/proc/<pid>/maps` fallback in detail.

Phase 2.1 refined this integration with the launch/sync pairing
protocol (see `[[probes/cuda-launch-sync-pairing]]`), which turns
the raw stream of `cudaLaunchKernel` events into per-kernel
execution-time histograms via launch-side timestamp recording and
sync-side delta computation.

## See also

- [[probes/cuda-uprobe-monitor]] — the userspace orchestrator deep-dive
- [[probes/cuda-uprobe-attach-set]] — the 35 attached CUDA functions
- [[probes/cuda-launch-sync-pairing]] — Phase 2.1 pairing protocol producing `kernel_execution_time_seconds`
- [[hardware/cuda-lib-discovery]] — 3-tier `libcudart.so` search path
