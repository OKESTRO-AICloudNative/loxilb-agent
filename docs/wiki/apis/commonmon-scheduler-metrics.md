---
id: commonmon-scheduler-metrics
title: commonmon scheduler metrics
type: reference
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[probes/scheduler-probe]]"
  - "[[commonmon-memory-thermal-metrics]]"
tags: [metric, prometheus, phase-1]
sources:
  - pkg/commonmon/metrics.go:457-500
phase_introduced: 1
---

## What it lists

The five Phase 1 commonmon scheduler series — context-switch count,
runqueue latency P99 / P95, and voluntary vs preempted switches — plus
the related `cpu_throttle_events_total` counter. Series carry
`{pid, comm}` labels and are produced by the pre-plugin (Phase 1)
commonmon monitor. The Phase 7 scheduler ProbeProvider produces the
separate label-free `loxilb_agent_scheduler_*` series (see
[[probe-events-metrics]]).

## Why it matters

Scheduler-pressure symptoms — long runqueue waits, frequent preemption,
high context-switch rates — are correlated with inference-latency
regressions, especially on bursty multi-tenant nodes. Operators
investigating "why are p99 latencies climbing without GPU utilization
moving?" use these series to identify CPU-side scheduling contention.

## How it works

All series declared in `pkg/commonmon/metrics.go:457-500`.

| Metric                                            | Type    | Labels                | Declared at                              |
|---------------------------------------------------|---------|-----------------------|------------------------------------------|
| `loxilb_agent_sched_context_switches_total`       | Counter | pid, comm             | `pkg/commonmon/metrics.go:457-465`       |
| `loxilb_agent_sched_runqueue_latency_p99_ms`      | Gauge   | pid, comm             | `pkg/commonmon/metrics.go:466-474`       |
| `loxilb_agent_sched_runqueue_latency_p95_ms`      | Gauge   | pid, comm             | `pkg/commonmon/metrics.go:475-483`       |
| `loxilb_agent_sched_voluntary_switches_total`     | Counter | pid, comm             | `pkg/commonmon/metrics.go:484-492`       |
| `loxilb_agent_sched_preempted_switches_total`     | Counter | pid, comm             | `pkg/commonmon/metrics.go:493-501`       |
| `loxilb_agent_cpu_throttle_events_total`          | Counter | pid, comm             | `pkg/commonmon/metrics.go:311-319`       |

Voluntary vs preempted decomposition is the canonical distinction for
diagnosing scheduling pressure: voluntary switches are the workload
choosing to yield (typically because it is waiting on I/O); preempted
switches are the scheduler taking the CPU back. A rising preempted/
voluntary ratio is the signature of CPU contention.

## See also

- [[probes/scheduler-probe]] — Phase 7 plugin counterpart
- [[commonmon-memory-thermal-metrics]] — sibling commonmon families
