---
id: commonmon-memory-thermal-metrics
title: commonmon memory and thermal metrics
type: reference
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[probes/memory-probe]]"
  - "[[probes/thermal-probe]]"
tags: [metric, prometheus, phase-1]
sources:
  - pkg/commonmon/metrics.go:505-577
phase_introduced: 1
---

## What it lists

The Phase 1 commonmon memory family (`memory_*`, including OOM kill
attribution) and the thermal family (`thermal_*`, including CPU
frequency, throttle count, per-zone temperature, and trip count).
Phase 7 added separate label-free per-probe counters via the ProbeProvider
collectors (see [[probe-events-metrics]]); the series listed here are
the workload-attributed precursors.

## Why it matters

OOM kill attribution is the canonical "why did my workload die?"
forensic surface. `memory_oom_kills_total{pid, comm}` plus
`memory_oom_killed_pages_freed_total` capture which PID was killed and
how much memory the OOM killer reclaimed. Operators investigating
thermal events use `thermal_cpu_frequency_mhz` and
`thermal_zone_temperature_celsius` to identify whether CPU clock
throttling is impacting inference latency.

## How it works

All series declared in `pkg/commonmon/metrics.go:505-577`.

### Memory

| Metric                                            | Type    | Labels                | Declared at                              |
|---------------------------------------------------|---------|-----------------------|------------------------------------------|
| `loxilb_agent_memory_oom_kills_total`             | Counter | pid, comm             | `pkg/commonmon/metrics.go:320-328`       |
| `loxilb_agent_memory_page_faults_total`           | Counter | pid, comm             | `pkg/commonmon/metrics.go:505-513`       |
| `loxilb_agent_memory_alloc_failures_total`        | Counter | pid, comm             | `pkg/commonmon/metrics.go:514-522`       |
| `loxilb_agent_memory_oom_killed_pid`              | Gauge   | (none)                | `pkg/commonmon/metrics.go:523-530`       |
| `loxilb_agent_memory_oom_killed_pages_freed_total`| Counter | comm                  | `pkg/commonmon/metrics.go:532-540`       |

### Thermal

| Metric                                            | Type    | Labels                | Declared at                              |
|---------------------------------------------------|---------|-----------------------|------------------------------------------|
| `loxilb_agent_thermal_cpu_frequency_mhz`          | Gauge   | cpu_id                | `pkg/commonmon/metrics.go:544-552`       |
| `loxilb_agent_thermal_cpu_throttle_count_total`   | Counter | cpu_id                | `pkg/commonmon/metrics.go:553-561`       |
| `loxilb_agent_thermal_zone_temperature_celsius`   | Gauge   | zone                  | `pkg/commonmon/metrics.go:562-570`       |
| `loxilb_agent_thermal_zone_trip_count_total`      | Counter | zone, trip            | `pkg/commonmon/metrics.go:571-579`       |
| `loxilb_agent_common_probe_events_total`          | Counter | (none)                | `pkg/commonmon/metrics.go:583-590`       |
| `loxilb_agent_common_probe_events_dropped_total`  | Counter | (none)                | `pkg/commonmon/metrics.go:592-599`       |
| `loxilb_agent_common_probe_events_filtered_total` | Counter | (none)                | `pkg/commonmon/metrics.go:601-608`       |
| `loxilb_agent_common_probe_bytes_submitted_total` | Counter | (none)                | `pkg/commonmon/metrics.go:610-617`       |
| `loxilb_agent_common_probe_errors_total`          | Counter | (none)                | `pkg/commonmon/metrics.go:619-626`       |

`memory_oom_killed_pid` is a single global gauge holding the PID of
the most recent OOM kill — useful as a heartbeat signal that the OOM
kill kprobe is firing.

The `zone` label on thermal series enumerates kernel thermal zones
(per `/sys/class/thermal/thermal_zone*`); the `trip` label enumerates
per-zone trip points (passive / active / critical).

## See also

- [[probes/memory-probe]] — Phase 7 plugin counterpart
- [[probes/thermal-probe]] — Phase 7 plugin counterpart
