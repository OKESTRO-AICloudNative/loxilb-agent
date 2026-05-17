---
id: degrade-and-continue
title: Degrade-and-continue policy
type: concept
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[plugin-lifecycle]]"
  - "[[driver-registry]]"
  - "[[decisions/decision-degrade-and-continue]]"
tags: [concept, phase-7]
sources:
  - pkg/drivers/registry.go:127-145
phase_introduced: 7
---

## What it is

Degrade-and-continue is the Phase 7 D-06 failure policy that the
plugin lifecycle implements: a plugin (driver or probe) that fails
during Initialize / Load / Attach marks itself `failed` in
`agent_plugin_health` and the agent keeps running with the surviving
plugins. The agent does NOT crash, does NOT panic, and does NOT
restart.

## Why it matters

The policy inverts the `MonitorRegistry.StartAll` fail-fast pattern
that existed before Phase 7 (see `pkg/aimon/common/monitor_interface.go:250-259`
for the legacy fail-fast contrast). Fail-fast is the wrong default for
an observability agent because the cost of going dark — losing every
metric because one driver could not initialize — is much higher than
the cost of running with reduced coverage. Operators can observe the
degraded state via the `agent_plugin_health` gauge and decide whether
to investigate or roll back. The policy also is the reason the
health-score algorithm has a deterministic renormalization formula
(see [[health-score-renormalization]]): if NVIDIA's `DeviceECC`
sub-interface goes dark, the ECC weight drops out and the remaining
weights renormalize so the score stays well-defined.

## How it works

The canonical site is `pkg/drivers/registry.go:127-145`
(`InitializeAll`):

```go
for name, d := range r.drivers {
    if err := d.Initialize(ctx); err != nil {
        slog.Warn("plugin disabled", "name", name, "kind", "driver", "err", err)
        if recordErr != nil {
            recordErr(name, err)
        }
        if health != nil {
            health.SetPluginState(name, "driver", "failed")
        }
        continue
    }
    if health != nil {
        health.SetPluginState(name, "driver", "healthy")
    }
}
```

Three observable side effects of a failure:

1. A `slog.Warn` line with `name`, `kind`, `err` lets operators see the
   failure in logs.
2. The `recordErr` callback (wired to
   `gpumon.MakePluginErrorRecorder`) increments
   `loxilb_agent_errors_total{component="plugin"}` so the failure shows
   up as a counted-error.
3. `agent_plugin_health{name, kind, state="failed"}` flips to 0; the
   `healthy` tuple is unset. Operators alert on this gauge.

The probe-registry sibling (`pkg/probes/registry.go:112-140`) extends
the policy to the two-phase Load+Attach lifecycle: a failure at either
phase records a wrapped error (`"load: %w"` or `"attach: %w"`) so
operators see which phase failed.

The policy applies ONLY to the soft-failure path (Initialize /
LoadProbes / AttachProbes). The hard-failure path — a probe's
`Start(ctx, sink)` returning a non-context-cancel error — DOES cancel
sibling errgroup workers (Landmine 10): a runtime ringbuf read error
is treated as a fatal probe failure that operators must investigate.
The dichotomy is documented at `pkg/probes/probe.go:106-110` and the
upstream registry call site at `pkg/probes/registry.go:155-170`.

## See also

- [[plugin-lifecycle]] — the full state machine the policy participates in
- [[driver-registry]] — the canonical implementation site
- [[health-score-renormalization]] — downstream consequence: weight renormalization
- [[decisions/decision-degrade-and-continue]] — Phase 7 D-06 ADR (cross-cluster)
