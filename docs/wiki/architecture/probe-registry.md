---
id: probe-registry
title: Probe registry
type: concept
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[plugin-architecture]]"
  - "[[probe-provider-interface]]"
  - "[[driver-registry]]"
tags: [concept, probe, phase-7]
sources:
  - pkg/probes/registry.go:37-179
phase_introduced: 7
---

## What it is

The probe registry (`pkg/probes/registry.go`) is the structural
sibling of the driver registry: an `RWMutex`-guarded
`map[string]ProbeProvider` that holds every registered probe package
(scheduler, memory, thermal) and drives their load / attach / start /
detach lifecycle. The locking conventions and degrade-and-continue
posture mirror `pkg/drivers/registry.go`.

## Why it matters

The probe registry is what lets the agent ship self-contained probe
packages without leaking probe internals to the orchestrator. It also
splits the failure model into a SOFT path (Load/Attach failures are
degrade-and-continue per Phase 7 D-06) and a HARD path (a non-context-
cancel error returned from Start cancels sibling errgroup workers, per
Landmine 10).

## How it works

The struct (`pkg/probes/registry.go:47-50`) and lifecycle methods:

- `Register(name, p)` (`pkg/probes/registry.go:56-64`) takes a write
  lock; fails on duplicate name.
- `Get`, `GetAll`, `Names` take read locks (`pkg/probes/registry.go:67-100`).
- `LoadAndAttachAll(ctx, recordErr, health)`
  (`pkg/probes/registry.go:112-140`) — calls `LoadProbes` then
  `AttachProbes`. Failure at either step is a SOFT failure: slog.Warn,
  invoke `recordErr` callback with a wrapped error (`"load: %w"` /
  `"attach: %w"`), set `agent_plugin_health{state="failed"}`, and
  continue with the remaining probes.
- `StartAll(ctx, eg, sink)` (`pkg/probes/registry.go:155-170`) — spawns
  each probe's `Start(ctx, sink)` on the provided errgroup. A non-
  `context.Canceled` error from `Start` propagates as
  `fmt.Errorf("probe %s: %w", name, err)`, which is the HARD-failure
  path: `errgroup` cancels siblings and `main.go` falls through to the
  bounded shutdown.
- `DetachAll(ctx)` (`pkg/probes/registry.go:173-179`) — best-effort
  detach.

The `context.Canceled` masking at `pkg/probes/registry.go:162-164`
matches the canonical D-12 pattern documented at `main.go:259-268`
(gpu-monitor worker masking).

Like the driver registry, the probe registry uses callback-based
`recordErr` and interface-based `PluginHealthSink` injection
(`pkg/probes/registry.go:30-35`) so `pkg/probes` does not import
`pkg/gpumon`.

## See also

- [[plugin-architecture]] — the overall Phase 7 plugin model
- [[probe-provider-interface]] — the contract the registry holds
- [[driver-registry]] — sibling registry for drivers
