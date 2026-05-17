---
id: plugin-health-gauge
title: Plugin health gauge (plugin_health)
type: reference
audience: [user, developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[architecture/plugin-lifecycle]]"
  - "[[architecture/degrade-and-continue]]"
  - "[[decisions/decision-degrade-and-continue]]"
  - "[[cardinality-guards]]"
tags: [metric, prometheus, phase-7]
sources:
  - pkg/gpumon/prometheus.go:608-624
  - pkg/gpumon/prometheus.go:679-720
phase_introduced: 7
---

## What it lists

The single Phase 7 PLUG-04 D-07 gauge `loxilb_agent_plugin_health`,
labelled by `{name, kind, state}` and explicitly bounded by
construction. The label space is `|plugins| × {driver, probe} ×
{healthy, degraded, failed}` — no workload-driven explosion, so this
family is NOT routed through the Phase 6 PROD-04 cardinality LRU
(D-13 explicit carve-out).

## Why it matters

Phase 7 introduced the plugin architecture (DeviceDriver + ProbeProvider)
with the degrade-and-continue failure policy. The `plugin_health` gauge
is the per-plugin lifecycle observability hook: operators see which
plugins booted healthy, which downgraded to degraded, and which failed
outright — all without needing log access. The `Pre-create-at-zero`
discipline (ApplyPluginHealth, see below) means dashboards see the full
label space from the first scrape, avoiding the "no data" panel
rendering gap when a plugin has not yet errored.

## How it works

Declaration at `pkg/gpumon/prometheus.go:608-624`:

| Metric                       | Type     | Labels                | Declared at                              |
|------------------------------|----------|-----------------------|------------------------------------------|
| `loxilb_agent_plugin_health` | GaugeVec | name, kind, state     | `pkg/gpumon/prometheus.go:614-624`       |

Label semantics:

- `name` — the registered plugin name (e.g., `nvidia`, `scheduler`,
  `memory`, `thermal`).
- `kind` — `driver` or `probe`.
- `state` — `healthy`, `degraded`, or `failed`. States are mutually
  exclusive per plugin.

Two helpers on `prometheusExporterImpl` manage the surface:

`ApplyPluginHealth(driverNames, probeNames)` at
`pkg/gpumon/prometheus.go:679-691` pre-creates every (name, kind,
state) tuple at zero. Called from the orchestrator AFTER the registries
are populated and BEFORE the first scrape so the first scrape sees a
complete label space (avoids Phase 7 Landmine 8: gauge label
observability gap).

`SetPluginState(name, kind, newState)` at
`pkg/gpumon/prometheus.go:693-720` updates the gauge for one plugin —
setting the named state to `1` and the other two states to `0`. This
preserves the mutual-exclusion invariant. The driver and probe
registries call this through the orchestrator's `PluginHealthSink`
interface (narrow interface, no gpumon import).

Cardinality budget: `|plugins|` is finite and known at startup
(currently 1 driver + 3 probe types); `kind` is enum of 2; `state` is
enum of 3. Total ≤ `4 × 2 × 3 = 24` series. Bypasses
[[cardinality-guards]] explicitly per D-13.

## See also

- [[architecture/plugin-lifecycle]] — when `SetPluginState` is invoked
- [[architecture/degrade-and-continue]] — failure policy this surfaces
- [[decisions/decision-degrade-and-continue]] — Phase 7 D-06 rationale
- [[cardinality-guards]] — the LRU this family is explicitly OUT of
