---
id: architecture-overview
title: Architecture overview
type: concept
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[three-data-sources]]"
  - "[[ebpf-data-plane]]"
  - "[[go-control-plane]]"
  - "[[plugin-architecture]]"
tags: [concept, ebpf, phase-1]
sources:
  - pkg/gpumon/CLAUDE.md
  - pkg/gpumon/monitor.go:75-135
phase_introduced: 1
---

## What it is

`loxilb-ebpf-agent` is a three-layer GPU and AI observability agent. The
top layer is the eBPF data plane in kernel space; the middle layer is the
Go control plane in userspace; the bottom layer integrates the agent's
outputs (Prometheus, gRPC, MCP) with external consumers (loxilb, Grafana,
operators). Boundaries: kernel-side eBPF programs own per-event capture
and per-CPU map updates; userspace owns aggregation, NVML polling,
Kubernetes correlation, scoring, and serving; consumers own routing and
display.

## Why it matters

The 3-layer split is the load-bearing invariant for performance and
maintainability. Anything that needs to run cheaply at kernel rate
(CUDA call rate, kernel-launch rate, ring-buffer event rate) belongs in
the eBPF data plane. Anything that needs Go ergonomics (config, gRPC,
Prometheus, error handling) belongs in the control plane. Anything that
needs to be replaced or operationally controlled (the loxilb load balancer,
Grafana dashboards) is an integration consumer. Cross-cutting changes
that violate the split (e.g. blocking CGO calls from kernel probes) are
the failure mode this architecture exists to prevent.

## How it works

The `GPUMonitor` struct (`pkg/gpumon/monitor.go:75-135`) is the central
orchestrator that owns the lifecycle of every other userspace component.
It composes:

- an injected `ebpfKernelMonitor` (the NVIDIA CUDA-uprobe monitor;
  `pkg/gpumon/monitor.go:51-58` declares the local structural interface),
- an injected `auxMonitors` aggregate for vLLM marker / hello / common
  probe monitors (`pkg/gpumon/monitor.go:70-73`),
- a `drivers.Registry` and `probes.Registry` (`pkg/gpumon/monitor.go:133-134`)
  populated by `main.go`,
- a `PrometheusExporter` and `GRPCServer` for the integration layer
  (`pkg/gpumon/monitor.go:79-80`).

The three-layer data flow is canonical: BPF kprobes/uprobes write
per-CPU map entries and ringbuf events → the control plane reads +
aggregates them, correlates with NVML (`pkg/drivers/nvidia/nvml_linux.go`)
and Kubernetes state, runs health scoring, and serves the results over
gRPC (50051), Prometheus (9090), and the MCP transport (8888). The
post-Phase-7 file inventory at `pkg/gpumon/CLAUDE.md` enumerates the
orchestrator + exporter + gRPC + health-scoring surfaces that the
control plane now owns after the NVIDIA-specific code relocated to
`pkg/drivers/nvidia/`.

The orchestrator does NOT import `pkg/drivers/nvidia` directly — that
would be a circular import. Instead, `main.go` constructs concrete
NVIDIA components and injects them through narrow local structural
interfaces (`pkg/gpumon/monitor.go:39-73`). Phase 7 PLUG-05 D-13
documents this inversion.

## See also

- [[three-data-sources]] — eBPF + NVML + Kubernetes fusion that feeds the control plane
- [[ebpf-data-plane]] — the 5 BPF programs and shared headers
- [[go-control-plane]] — `GPUMonitor` orchestrator + `main.go` `runAgent`
- [[plugin-architecture]] — Phase 7 plugin model that decouples drivers and probes from the orchestrator
