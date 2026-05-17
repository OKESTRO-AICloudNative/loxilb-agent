---
id: agent-self-metrics
title: Agent self-metrics (agent_*)
type: reference
audience: [user, developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[prometheus-exporter]]"
  - "[[apis/rest-api-decode-errors]]"
  - "[[grpc-interceptors]]"
tags: [metric, prometheus, phase-6]
sources:
  - pkg/gpumon/self_metrics.go:108-173
  - pkg/gpumon/self_metrics.go:51-82
  - pkg/gpumon/prometheus.go:520-553
phase_introduced: 6
---

## What it lists

The four agent self-metrics — `agent_build_info`,
`agent_uptime_seconds`, `agent_errors_total{component}`, plus
`collection_duration_seconds` / `collection_errors_total` — and the
adjacent `api_decode_errors_total` Phase 2 surface. Phase 6 PROD-03
added the first three to give operators "is the agent itself healthy?"
signal independent of GPU device telemetry.

## Why it matters

When the agent reports zero GPUs, operators need to distinguish
"agent crashed" from "agent restarted recently" from "agent is healthy
but downstream NVML is broken". The three self-metrics decompose that
question: `build_info` carries the running version + commit;
`uptime_seconds` re-evaluates per scrape (no goroutine to manage);
`errors_total{component}` partitions failures by subsystem with a typed
enum so adding a 9th component is a deliberate, code-review-visible
event. Phase 7 D-06 amended the allow-list from 8 to 9 components by
adding `ComponentPlugin = "plugin"` to surface plugin failures.

## How it works

Three series declared in `pkg/gpumon/self_metrics.go:108-173`:

| Metric                                 | Type    | Labels                       | Declared at                                |
|----------------------------------------|---------|------------------------------|--------------------------------------------|
| `loxilb_agent_build_info`              | Gauge   | version, commit, go_version  | `pkg/gpumon/self_metrics.go:110-131`       |
| `loxilb_agent_uptime_seconds`          | GaugeFunc | (none)                     | `pkg/gpumon/self_metrics.go:138-147`       |
| `loxilb_agent_errors_total`            | Counter | component (typed enum, 9 values) | `pkg/gpumon/self_metrics.go:160-173`   |

Two additional series declared in `pkg/gpumon/prometheus.go:520-553`:

| Metric                                 | Type      | Labels                | Declared at                              |
|----------------------------------------|-----------|-----------------------|------------------------------------------|
| `loxilb_agent_collection_duration_seconds` | Histogram | collector         | `pkg/gpumon/prometheus.go:520-529`       |
| `loxilb_agent_collection_errors_total` | Counter   | collector             | `pkg/gpumon/prometheus.go:531-538`       |
| `loxilb_agent_api_decode_errors_total` | Counter   | endpoint, error_type  | `pkg/gpumon/prometheus.go:543-553`       |

The 9 valid `component` values are the typed-enum constants in
`pkg/gpumon/self_metrics.go:56-66`: `nvml`, `ebpf`, `grpc`, `mcp`,
`prometheus`, `kubernetes`, `config`, `cardinality`, `plugin`. All 9
label sets are pre-created at zero by
`registerErrorsTotal` so dashboards see "no errors" panels from the
first scrape (avoids the "no data" rendering gap).

`recordError(c componentName, err error)` at
`pkg/gpumon/self_metrics.go:99-104` is the single incrementer; the
typed-enum signature makes `recordError("foo", err)` a compile error
because `componentName` is unexported.

`collection_duration_seconds` is a histogram (default buckets) and
`collection_errors_total` is a counter — both labelled by `collector`
which is the name of the collection-cycle source (e.g., `nvml`,
`kernel_metrics`). See [[apis/rest-api-decode-errors]] for the API
decode counter call sites.

## See also

- [[prometheus-exporter]] — registration site
- [[apis/rest-api-decode-errors]] — paired Phase 2 counter
- [[grpc-interceptors]] — increments `agent_errors_total{component="grpc"}`
