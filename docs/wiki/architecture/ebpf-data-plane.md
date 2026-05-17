---
id: ebpf-data-plane
title: eBPF data plane
type: concept
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[cgo-bridge-pattern]]"
  - "[[ringbuf-streaming]]"
  - "[[per-cpu-map-aggregation]]"
  - "[[decision-remove-bpftime]]"
tags: [concept, ebpf, linux-kernel]
sources:
  - gpu-ebpf/programs/cuda_runtime_trace.bpf.c
  - gpu-ebpf/programs/vllm_marker_uprobe.bpf.c
  - gpu-ebpf/headers/common_probe_events.h
phase_introduced: 1
---

## What it is

The eBPF data plane is the in-kernel half of the agent: a fixed set of
BPF programs that attach to CUDA library uprobes, vLLM marker uprobes,
the kernel scheduler, the kernel memory subsystem, the kernel thermal
subsystem, and the kernel TCP/sockops layer. They write events into per-
CPU eBPF maps and a ring buffer that the userspace control plane reads.

## Why it matters

This is the only execution context that can observe CUDA call rate,
kernel-launch rate, and ring-buffer event throughput without paying a
per-call syscall round-trip or measurement overhead that would itself
distort the workload. Every metric the agent exposes about per-PID GPU
usage, vLLM request lifecycle, scheduler context-switch rate, OOM
events, and thermal transitions originates here. If a probe fails to
attach, the corresponding metric goes dark; the rest of the agent keeps
running (degrade-and-continue).

## How it works

Five BPF programs live under `gpu-ebpf/programs/`:

1. **`cuda_runtime_trace.bpf.c`** — the CUDA Runtime API uprobe surface
   that attaches to 35 cuda* functions (cudaMalloc, cudaFree,
   cudaLaunchKernel, cudaMemcpy, cudaGraphLaunch, etc.) and pairs entry
   uprobes with exit uretprobes via a pending-launches map. See
   [[probes/cuda-uprobe-monitor]] for the userspace consumer.
2. **`vllm_marker_uprobe.bpf.c`** — 21 SEC handlers that attach to the
   exported markers in `ai-framework-markers/vllm/` for vLLM lifecycle
   tracking (request arrive / schedule / prefill / decode / sample /
   complete / preempt).
3. **`vllm_hello_trace.bpf.c`** — a minimal verification uprobe for the
   vLLM hello-world marker; used to confirm the marker-library load and
   uprobe path before enabling full vLLM monitoring.
4. **`network_kprobe.bpf.c`** — 8 TCP kprobes (tcp_v4_connect,
   inet_csk_accept, tcp_close, etc.) for inference-latency correlation.
5. **`network_sockops.bpf.c`** — a BPF cgroup sockops program for L7
   connection tracking (sock_create, established).

Shared headers live in `gpu-ebpf/headers/`:

- `common_probe_events.h` — the ring-buffer event types every probe
  uses to push records to userspace.
- `common_probe_maps.h` — the per-CPU stats map and ringbuf
  declarations.
- `gpu_trace_events.h` — CUDA-specific event types (kernel launch,
  memcpy, allocation).
- `ai_framework_common.bpf.h` — vLLM marker event encoding.
- `tier1_*.bpf.h` — header families per common-probe category
  (memory, network, scheduler, thermal).

The programs are compiled with clang to BPF bytecode (`gpu-ebpf/programs/Makefile`),
loaded by `pkg/drivers/nvidia/gpuebpf_linux.go` (CUDA) and per-probe
packages under `pkg/probes/{scheduler,memory,thermal}/`, and consumed
either by reading per-CPU maps (see [[per-cpu-map-aggregation]]) or by
reading the ring buffer (see [[ringbuf-streaming]]).

## See also

- [[cgo-bridge-pattern]] — how Go calls into the loader-side C code
- [[per-cpu-map-aggregation]] — how userspace reads per-CPU stats maps
- [[ringbuf-streaming]] — how userspace consumes streamed events
