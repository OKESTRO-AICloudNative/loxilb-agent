---
id: plugin-lifecycle
title: Plugin lifecycle
type: concept
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[driver-registry]]"
  - "[[probe-registry]]"
  - "[[degrade-and-continue]]"
  - "[[apis/plugin-health-gauge]]"
tags: [concept, phase-7]
sources:
  - pkg/drivers/registry.go:127-156
  - pkg/probes/registry.go:112-179
phase_introduced: 7
---

## What it is

The plugin lifecycle is the ordered sequence of state transitions
every Phase 7 plugin (driver or probe) goes through from registration
to shutdown, mirrored by transitions on the `agent_plugin_health`
Prometheus gauge. The states are: registered → healthy / failed →
running → stopped.

## Why it matters

The lifecycle is the place degrade-and-continue is enforced and the
place operators see the agent's plugin posture at runtime. The
`agent_plugin_health{name, kind, state}` gauge is the single observable
that tells an operator which plugins are alive; if the lifecycle
transitions are wrong, the operator's mental model of the agent is
wrong. The lifecycle also defines what cancellation modes look like —
soft (Initialize/Load/Attach fail) versus hard (Start returns non-
context error) — which is critical for understanding shutdown ordering.

## How it works

The driver path (`pkg/drivers/registry.go:127-145`):

1. **Register** — `Registry.Register(name, d)`. Duplicate names are
   rejected at registration time. The state at this point is not yet
   reflected in `agent_plugin_health`; main.go pre-creates the label
   tuples via `Registry.Names()` so the gauge has the right shape on
   the first scrape.
2. **Initialize** — `Registry.InitializeAll(ctx, recordErr, health)`.
   On success the gauge flips to `state="healthy"`
   (`pkg/drivers/registry.go:141-143`); on error the gauge flips to
   `state="failed"`, `recordErr` records via
   `gpumon.MakePluginErrorRecorder`, and the agent keeps running.
3. **Run** — there is no explicit "run" method for drivers; the
   orchestrator iterates `Registry.GetAll()` on each metrics-collection
   tick and calls `GetDeviceStats`.
4. **Shutdown** — `Registry.ShutdownAll(ctx)` calls `Shutdown` on every
   driver, best-effort. Errors are not propagated.

The probe path (`pkg/probes/registry.go:112-179`):

1. **Register** — `Registry.Register(name, p)`. Same duplicate-fail
   semantics as drivers.
2. **Load + Attach** — `Registry.LoadAndAttachAll`. Two-phase soft
   failure: a failure at LoadProbes records `recordErr(name,
   "load: %w")`; a failure at AttachProbes records `"attach: %w"`. The
   gauge flips to `state="failed"` and the agent keeps running. On
   success: `state="healthy"`.
3. **Start** — `Registry.StartAll(ctx, eg, sink)`. Each probe's
   `Start(ctx, sink)` is spawned on the parent errgroup. The goroutine
   reads the ringbuf, decodes events, calls `sink.Emit`. A non-
   `context.Canceled` error here is the HARD-failure path: errgroup
   cancels siblings and main.go falls through to the 10s bounded
   shutdown.
4. **Detach + Shutdown** — `Registry.DetachAll(ctx)` releases attach
   handles. The probe goroutine itself drives the kernel-side detach
   on `ctx.Done()` (per the `ProbeProvider.Start` contract docs at
   `pkg/probes/probe.go:96-110`).

The `agent_plugin_health` gauge lives in the Prometheus exporter
(referenced by [[apis/plugin-health-gauge]]). Both registries write
to it through the injected `PluginHealthSink` interface so neither
imports `pkg/gpumon`.

## See also

- [[driver-registry]] — driver lifecycle implementation
- [[probe-registry]] — probe lifecycle implementation
- [[degrade-and-continue]] — Phase 7 D-06 failure policy
- [[apis/plugin-health-gauge]] — the Prometheus gauge observable (cross-cluster)
