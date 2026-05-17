---
id: go-control-plane
title: Go control plane
type: concept
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[architecture-overview]]"
  - "[[graceful-shutdown-errgroup]]"
  - "[[plugin-architecture]]"
tags: [concept, phase-1]
sources:
  - pkg/gpumon/monitor.go:75-178
  - main.go:128-456
phase_introduced: 1
---

## What it is

The Go control plane is the userspace half of the agent. It comprises
`main.go` (cobra entry point, flag wiring, registry construction,
errgroup-coordinated shutdown) and the `pkg/gpumon` orchestrator
(`GPUMonitor`) plus a set of subordinate packages — `pkg/drivers/`,
`pkg/probes/`, `pkg/aimon/`, `pkg/commonmon/`, `pkg/healthz/`,
`pkg/mcp/`, and `options/`. The control plane reads from the eBPF data
plane and NVML, aggregates per-poll snapshots, scores GPU health, and
serves the results via Prometheus, gRPC, and MCP.

## Why it matters

Every operational behavior the agent exposes lives here: configuration
loading, signal handling, structured logging, graceful shutdown,
Prometheus scraping, gRPC contract enforcement, MCP tool dispatch,
health scoring, and plugin lifecycle. The control plane is what the
operator interacts with; if it has a bug, the eBPF data plane is
irrelevant because no one can read from it.

## How it works

Boot ordering in `main.go runAgent` (`main.go:128-456`):

1. Parse CLI flags (`main.go:74-121`) — 30+ flags for log level, GPU
   IDs, metrics interval, Prometheus / gRPC addrs, vLLM and common-probe
   toggles, MCP, and per-plugin enable flags.
2. `opts.LoadConfigWithOverrides(cliOverrides)` (`main.go:156`) merges
   CLI > env > YAML > default per Phase 5 CONF-03.
3. `installSlogHandler(opts)` (`main.go:166`, `main.go:464-475`) sets
   the global slog handler from `opts.LogLevel` and `opts.LogFormat`.
4. `options.SetLive(opts)` + `opts.LogEffectiveConfig(slog.Default())`
   (`main.go:178-179`) — single-install banner emit; see
   [[startup-banner]] and [[atomic-pointer-options-snapshot]].
5. `gpumon.NewGPUMonitor(opts)` (`main.go:190`) constructs the
   orchestrator.
6. Register drivers and probes (`main.go:244-286`) — Phase 7 plugin
   architecture; see [[plugin-architecture]].
7. Inject NVIDIA-internal monitors via the local structural interfaces
   `ebpfKernelMonitor` and `auxMonitors` (`main.go:305-322`).
8. `eg, gctx := errgroup.WithContext(ctx)` (`main.go:333`) — the
   parent errgroup for top-level workers. See
   [[graceful-shutdown-errgroup]].
9. Spawn worker 1 (GPU monitor) and worker 2 (MCP server, if enabled)
   on `eg` (`main.go:372-399`).
10. Two-select loop (`main.go:411-452`) handles SIGHUP (reload),
    SIGINT/SIGTERM (lame-duck flip + cancel), and worker errors with a
    10-second bounded shutdown wait.

The orchestrator (`GPUMonitor` at `pkg/gpumon/monitor.go:75-135`) holds
references to the injected eBPF monitor, the aux monitors, the
exporter, the gRPC server, the lame-duck flag, the parent errgroup,
and the two plugin registries. Every cross-package boundary uses narrow
local structural interfaces (`ebpfKernelMonitor`, `auxMonitors`,
`nvmlPollingTuner`) to keep the orchestrator independent of
`pkg/drivers/nvidia/` — Phase 7 PLUG-05 D-13.

## See also

- [[architecture-overview]] — the 3-layer split this is the middle of
- [[graceful-shutdown-errgroup]] — Phase 3 DEP-03 bounded-shutdown wiring
- [[plugin-architecture]] — the Phase 7 registry model the orchestrator consumes
