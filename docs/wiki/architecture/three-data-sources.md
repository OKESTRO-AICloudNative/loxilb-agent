---
id: three-data-sources
title: Three-source data fusion
type: concept
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[ebpf-data-plane]]"
  - "[[architecture-overview]]"
  - "[[health-score-algorithm]]"
tags: [concept, ebpf, nvml, kubernetes]
sources:
  - pkg/gpumon/CLAUDE.md
  - pkg/drivers/nvidia/nvml_linux.go
phase_introduced: 1
---

## What it is

The agent fuses three independent data sources into a single coherent
view of GPU node state: (1) eBPF kprobes and uprobes for real-time
per-process GPU usage, (2) NVML for device-level health (temperature,
ECC, throttling, clocks), and (3) the Kubernetes API for pod ↔ GPU ↔
endpoint correlation. Each source covers a layer the other two cannot:
eBPF is the only zero-overhead path for CUDA call attribution, NVML is
the only path to hardware reliability counters, K8s is the only path to
tenant and endpoint identity.

## Why it matters

A single source would be load-bearing for the wrong axis. eBPF alone
sees CUDA calls but not thermal state — routing decisions could send
traffic to a throttling GPU. NVML alone sees device health but not which
pod is using which device — multi-tenant attribution is impossible.
K8s alone sees pod metadata but not whether the GPU is actually busy.
The health-score algorithm and the gRPC capacity API both depend on the
three-way join being authoritative.

## How it works

The data sources land in the agent at different latencies:

- **eBPF** events stream from the kernel ring buffer at sub-millisecond
  latency. Programs live under `gpu-ebpf/programs/` (5 BPF programs;
  see [[ebpf-data-plane]]). The userspace ringbuf consumer reads them in
  the marker monitor at `pkg/aimon/vllm/vllm_marker_monitor.go:660`
  (readEvents).
- **NVML** is polled on a 1-second ticker by default
  (`options/options.go:255-257` NVMLConfig.PollingInterval). The NVIDIA
  driver implementation lives at `pkg/drivers/nvidia/nvml_linux.go` and
  exposes `DeviceDriver.GetDeviceStats`, plus the optional
  `DeviceThermals`, `DeviceECC`, and `DeviceProcessMetrics`
  sub-interfaces (`pkg/drivers/driver.go:88-116`).
- **Kubernetes** state is read in `pkg/gpumon/monitor.go` and
  `pkg/drivers/nvidia/nvml_linux.go` paths that map PIDs to pods via
  /proc inspection and Device Plugin annotations.

The fusion site is `CalculateHealthScoreFromDriver`
(`pkg/gpumon/health_score.go:129-197`): it reads the always-on terms
(temperature, memory, utilization) from `GetDeviceStats` and conditionally
adds throttling and ECC terms via the `DeviceThermals` / `DeviceECC`
type assertions. The renormalized weighted sum is the routing-decision
input loxilb consumes over gRPC. See [[health-score-algorithm]] for the
exact formula.

The post-Phase-7 inventory at `pkg/gpumon/CLAUDE.md` is the canonical
text-form description of where each data source lands (gpumon owns
fusion; drivers own NVML; commonmon and probes packages own kernel
events) after the Phase 7 PLUG-05 relocation.

## See also

- [[architecture-overview]] — the 3-layer system this fusion lives inside
- [[ebpf-data-plane]] — source 1 (in-kernel)
- [[health-score-algorithm]] — primary consumer of the fused state
