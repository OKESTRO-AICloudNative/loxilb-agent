---
id: plugin-architecture
title: Plugin architecture
type: concept
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[driver-interface]]"
  - "[[probe-provider-interface]]"
  - "[[driver-registry]]"
  - "[[probe-registry]]"
  - "[[plugin-lifecycle]]"
  - "[[degrade-and-continue]]"
  - "[[decision-plugin-architecture-tier-a-b]]"
tags: [concept, phase-7]
sources:
  - pkg/drivers/driver.go:76-116
  - pkg/probes/probe.go:71-118
  - pkg/drivers/registry.go:39-145
phase_introduced: 7
---

## What it is

The plugin architecture is the Phase 7 PLUG-01..06 redesign that pulls
vendor-specific (NVIDIA) and probe-specific (scheduler, memory,
thermal) code out of the orchestrator and behind two narrow contracts:
`DeviceDriver` (`pkg/drivers/driver.go`) and `ProbeProvider`
(`pkg/probes/probe.go`). Two sibling registries (`pkg/drivers/registry.go`
and `pkg/probes/registry.go`) hold registered plugins and drive their
lifecycle. The orchestrator interacts only with the contracts; nothing
in `pkg/gpumon` imports `pkg/drivers/nvidia` or any
`pkg/probes/<name>` package.

## Why it matters

Before Phase 7, NVIDIA-specific code lived in `pkg/gpumon` and adding
AMD or Intel support would have required surgery on the orchestrator.
The plugin model inverts that: vendors implement `DeviceDriver` (plus
optional capability sub-interfaces), probes implement `ProbeProvider`,
and the orchestrator iterates the registries. This is also where the
agent's degrade-and-continue posture is enforced — see
[[degrade-and-continue]] — so a failed plugin marks itself "failed" in
`agent_plugin_health` and the agent keeps running with the survivors.

## How it works

Two interface files anchor the model:

- **`pkg/drivers/driver.go:76-116`** declares `DeviceDriver` (5 core
  methods: `Initialize`, `GetDeviceCount`, `GetDeviceInfo`,
  `GetDeviceStats`, `Shutdown`) plus three optional capability
  sub-interfaces — `DeviceThermals`, `DeviceECC`,
  `DeviceProcessMetrics` — that drivers MAY satisfy. The health-score
  algorithm type-asserts on the optionals at runtime
  (`pkg/gpumon/health_score.go:154,168`); see
  [[health-score-renormalization]].
- **`pkg/probes/probe.go:71-118`** declares `ProbeProvider` (6 methods:
  `Name`, `LoadProbes`, `AttachProbes`, `DetachProbes`, `Start`,
  `Collectors`) plus the `Sink` and `Event` types for the push model.

Two registries implement the lifecycle:

- **`pkg/drivers/registry.go:39-145`** holds an `RWMutex`-guarded
  `map[string]DeviceDriver`. `Register` (write lock) adds a driver and
  fails on duplicates. `InitializeAll` (read lock for iteration) calls
  `Initialize(ctx)` on each registered driver and degrades-and-
  continues on failure: it logs via slog.Warn, records the error via
  the injected `recordErr` callback, and sets
  `agent_plugin_health{state="failed"}` via the injected
  `PluginHealthSink` (see [[plugin-lifecycle]]).
- **`pkg/probes/registry.go`** is the structural sibling; it adds
  `LoadAndAttachAll` (load then attach, soft-failure path) and
  `StartAll` (spawn ringbuf goroutines on the parent errgroup, hard-
  failure path). See [[probe-registry]].

Construction lives in `main.go:244-286`: per-plugin enable flags
(`opts.Drivers.NVIDIA.Enabled`, `opts.Probes.{Scheduler,Memory,Thermal}.Enabled`)
gate registration. The orchestrator receives both registries via
`monitor.UseDriversRegistry` and `monitor.UseProbesRegistry`
(`main.go:292-293`).

## See also

- [[driver-interface]] — the `DeviceDriver` contract
- [[probe-provider-interface]] — the `ProbeProvider` contract
- [[driver-registry]] — RWMutex-guarded driver lifecycle
- [[probe-registry]] — sibling registry for probes
- [[plugin-lifecycle]] — Initialize / Start / Stop / health-state semantics
- [[degrade-and-continue]] — Phase 7 D-06 failure policy
