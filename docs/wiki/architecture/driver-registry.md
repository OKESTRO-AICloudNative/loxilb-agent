---
id: driver-registry
title: Driver registry
type: concept
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[plugin-architecture]]"
  - "[[driver-interface]]"
  - "[[degrade-and-continue]]"
  - "[[plugin-lifecycle]]"
tags: [concept, phase-7]
sources:
  - pkg/drivers/registry.go:39-156
phase_introduced: 7
---

## What it is

The driver registry (`pkg/drivers/registry.go`) is an `RWMutex`-guarded
`map[string]DeviceDriver` that holds every registered vendor driver and
drives their lifecycle. It is the canonical lookup site for the
orchestrator and the boundary every Phase 7 driver must pass through to
participate in the agent.

## Why it matters

The registry is the contract enforcement point that keeps the
orchestrator independent of any specific vendor. Without it, the
orchestrator would have to import `pkg/drivers/nvidia` directly and
extending to AMD or Intel would require touching the orchestrator on
every change. The registry also enforces the Phase 7 D-06 degrade-and-
continue policy: it is the single place that decides what happens when
a driver's `Initialize` fails.

## How it works

The struct (`pkg/drivers/registry.go:53-56`) and lock conventions
(documented at `pkg/drivers/registry.go:41-52`):

- `Register` takes `mu.Lock()` (write); fails with
  `"driver %q already registered"` on duplicate (`pkg/drivers/registry.go:66-74`).
- `Get`, `GetAll`, `Names` take `mu.RLock()` (read).
- `InitializeAll` and `ShutdownAll` take read locks for iteration; they
  do not modify the map, only call methods on the contained drivers.

`InitializeAll(ctx, recordErr, health)`
(`pkg/drivers/registry.go:127-145`) is the lifecycle entry that the
orchestrator calls. For each registered driver:

1. Call `d.Initialize(ctx)`.
2. On error: slog.Warn with `name`/`kind=driver`/`err`; invoke the
   injected `recordErr(name, err)` callback (which the orchestrator
   wires to `gpumon.MakePluginErrorRecorder`); call
   `health.SetPluginState(name, "driver", "failed")` on the injected
   `PluginHealthSink`.
3. On success: call `health.SetPluginState(name, "driver", "healthy")`.

`recordErr` and `health` are both nil-safe (`pkg/drivers/registry.go:133,136`)
so tests can construct a Registry without wiring those sinks.

The dependency-injection shape (recordErr as callback, PluginHealthSink
as interface) is intentional: `pkg/drivers` does NOT import
`pkg/gpumon` (revision iter-2 Option A — break the cycle).
`PluginHealthSink` (`pkg/drivers/registry.go:35-37`) is satisfied
structurally by `*gpumon.prometheusExporterImpl`.

`ShutdownAll(ctx)` (`pkg/drivers/registry.go:150-156`) calls
`Shutdown(ctx)` on each driver, ignoring errors (mirrors the
`MonitorRegistry.StopAll` semantics).

`Names()` (`pkg/drivers/registry.go:101-110`) returns a sorted slice;
`main.go` calls it after registration to pre-create the
`agent_plugin_health` gauge label tuples before the first /metrics
scrape (Phase 7 PLUG-04 Landmine 8).

## See also

- [[plugin-architecture]] — the overall Phase 7 plugin model
- [[driver-interface]] — the contract the registry holds
- [[degrade-and-continue]] — Phase 7 D-06 failure policy enforced here
- [[plugin-lifecycle]] — InitializeAll / Start / Stop semantics
