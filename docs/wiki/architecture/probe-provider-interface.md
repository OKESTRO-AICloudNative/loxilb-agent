---
id: probe-provider-interface
title: ProbeProvider interface
type: api
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[plugin-architecture]]"
  - "[[probe-registry]]"
  - "[[probes/scheduler-probe]]"
tags: [api, probe, phase-7]
sources:
  - pkg/probes/probe.go:71-118
phase_introduced: 7
---

## What it is

`ProbeProvider` is the Phase 7 contract every probe package
implements. It has 6 methods covering the load → attach → start →
detach lifecycle plus a `Collectors()` accessor that returns the
probe's Prometheus collectors. Probes push events through a `Sink`
(`pkg/probes/probe.go:67-69`); core implements `Sink` to fan out into
metrics updates.

## Why it matters

`ProbeProvider` is the contract that lets the agent ship self-
contained probe packages (`pkg/probes/scheduler`, `pkg/probes/memory`,
`pkg/probes/thermal`) without leaking probe-internal types into the
orchestrator. The split mirrors `DeviceDriver` for hardware: drivers
own device state, probes own kernel-event capture. The push model
(probe.Start → Sink.Emit) avoids the orchestrator polling probes; the
goroutine returns cleanly on `ctx.Done()` and integrates with the
Phase 3 errgroup-bounded shutdown.

## How it works

The 6 methods (`pkg/probes/probe.go:80-118`):

```go
type ProbeProvider interface {
    Name() string
    LoadProbes(ctx context.Context) error
    AttachProbes(ctx context.Context) error
    DetachProbes(ctx context.Context) error
    Start(ctx context.Context, sink Sink) error
    Collectors() []prometheus.Collector
}
```

- `Name()` returns a stable identifier used as a Prometheus label value
  (`agent_plugin_health{name=...}`) and as the `Event.ProbeName` field
  consumers downcast on.
- `LoadProbes` parses + loads the BPF object. Idempotent.
- `AttachProbes` attaches loaded programs to their hook points; safe
  to call after `DetachProbes`.
- `DetachProbes` releases attach handles but does not unload — call
  `LoadProbes` to fully tear down.
- `Start(ctx, sink)` spawns the ringbuf consumer goroutine. The
  goroutine reads the probe's ringbuf, decodes events, and calls
  `sink.Emit` per event. On `ctx.Done` it drains, calls
  `DetachProbes(ctx)`, and returns. Per Landmine 10 in the package
  doc, a non-context-cancel error returned from `Start` WILL cancel
  sibling errgroup workers — the hard-failure path.
- `Collectors()` returns the probe's Prometheus collectors; the
  registry calls this at registration time and the exporter wires them
  into the registry.

`Sink.Emit(ctx, evt)` (`pkg/probes/probe.go:67-69`) is the back-edge.
Implementations MUST return `ctx.Err()` on cancellation so the calling
probe goroutine can drain and return within the Phase 6 PROD-01 10s
shutdown bound. On saturation, Sink implementations MAY drop and
SHOULD increment a per-probe dropped-events counter; the canonical
example is `pkg/aimon/vllm/vllm_marker_monitor.go:1171-1177`.

The `Event` struct (`pkg/probes/probe.go:33-52`) carries `ProbeName`,
`TimestampNs` (CLOCK_MONOTONIC), `PID`, and a typed `Data any` payload
that consumers downcast keyed on `ProbeName`. Example data types:
`scheduler.SwitchEvent`, `memory.OOMEvent`, `thermal.TripEvent`.

## See also

- [[plugin-architecture]] — the overall Phase 7 plugin model
- [[probe-registry]] — registry that holds and drives ProbeProvider instances
- [[ringbuf-streaming]] — the kernel-to-userspace primitive probes use
- [[probes/scheduler-probe]] — concrete implementation of this contract (cross-cluster)
