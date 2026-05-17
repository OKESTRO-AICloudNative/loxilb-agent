---
id: probe-events-metrics
title: Phase 7 per-probe events metrics
type: reference
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[probes/scheduler-probe]]"
  - "[[probes/memory-probe]]"
  - "[[probes/thermal-probe]]"
  - "[[architecture/probe-provider-interface]]"
tags: [metric, prometheus, probe, phase-7]
sources:
  - pkg/probes/scheduler/collector.go:45-78
  - pkg/probes/memory/collector.go:45-78
  - pkg/probes/thermal/collector.go:45-78
phase_introduced: 7
---

## What it lists

The Phase 7 ProbeProvider per-probe event counters: each probe package
(`scheduler`, `memory`, `thermal`) exposes three subsystem-scoped
label-free counters — `events_total`, `events_dropped_total`,
`parse_errors_total`. Naming is `loxilb_agent_<probe>_<counter>`
(e.g., `loxilb_agent_scheduler_events_total`).

## Why it matters

Phase 7 PLUG-04 D-10 codified the per-probe observability contract:
every ProbeProvider must expose these three counters at minimum so the
orchestrator can answer "is the probe ingest pipeline healthy?" without
peeking into per-probe internals. Phase 6 PROD-04 D-13 explicitly keeps
the labels off these counters because per-probe labels (PID, comm,
zone, etc.) belong on the workload-attributed series in
[[commonmon-network-metrics]] / [[commonmon-scheduler-metrics]] / etc.,
not on the pipeline-health surface.

## How it works

Each probe collector implements the same three series. Subsystem scope
is provided via the Prometheus `Subsystem:` field.

### scheduler probe

| Metric                                          | Type    | Labels   | Declared at                                          |
|-------------------------------------------------|---------|----------|------------------------------------------------------|
| `loxilb_agent_scheduler_events_total`           | Counter | (none)   | `pkg/probes/scheduler/collector.go:47-52`            |
| `loxilb_agent_scheduler_events_dropped_total`   | Counter | (none)   | `pkg/probes/scheduler/collector.go:53-58`            |
| `loxilb_agent_scheduler_parse_errors_total`     | Counter | (none)   | `pkg/probes/scheduler/collector.go:59-64`            |

### memory probe

| Metric                                          | Type    | Labels   | Declared at                                          |
|-------------------------------------------------|---------|----------|------------------------------------------------------|
| `loxilb_agent_memory_events_total`              | Counter | (none)   | `pkg/probes/memory/collector.go:47-52`               |
| `loxilb_agent_memory_events_dropped_total`      | Counter | (none)   | `pkg/probes/memory/collector.go:53-58`               |
| `loxilb_agent_memory_parse_errors_total`        | Counter | (none)   | `pkg/probes/memory/collector.go:59-64`               |

### thermal probe

| Metric                                          | Type    | Labels   | Declared at                                          |
|-------------------------------------------------|---------|----------|------------------------------------------------------|
| `loxilb_agent_thermal_events_total`             | Counter | (none)   | `pkg/probes/thermal/collector.go:47-52`              |
| `loxilb_agent_thermal_events_dropped_total`     | Counter | (none)   | `pkg/probes/thermal/collector.go:53-58`              |
| `loxilb_agent_thermal_parse_errors_total`       | Counter | (none)   | `pkg/probes/thermal/collector.go:59-64`              |

`events_dropped_total` indicates a saturated Sink — the Phase 7 D-10
non-blocking-emit contract drops events rather than blocking the
producer. A rising drop rate suggests the consumer cannot keep up;
operators should investigate downstream backpressure.

`parse_errors_total` indicates ring-buffer records that failed to decode
into the expected event struct shape. A non-zero parse-error rate
indicates a schema drift between the BPF program and the Go decoder —
typically requires a re-compile.

## See also

- [[probes/scheduler-probe]] — `scheduler` series source
- [[probes/memory-probe]] — `memory` series source
- [[probes/thermal-probe]] — `thermal` series source
- [[architecture/probe-provider-interface]] — the contract these
  implement
