---
id: gpu-device-metrics
title: GPU device metrics (gpu_*)
type: reference
audience: [user, developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[hardware/nvml-throttle-decode]]"
  - "[[hardware/nvml-ecc-decode]]"
  - "[[prometheus-exporter]]"
  - "[[metrics-naming-convention]]"
tags: [metric, prometheus, nvml, phase-1]
sources:
  - pkg/gpumon/prometheus.go:255-393
phase_introduced: 1
---

## What it lists

The 15 `loxilb_agent_gpu_*` series populated from NVML, covering per-
device temperature, power, memory totals, utilization, throttling
state, ECC errors, clock frequencies, and the four composite health
scores (overall + per-component temperature / memory / utilization).
All gauges share the same `instance, device_id, device_name` label
shape so dashboards can join across them.

## Why it matters

These series are the "what is the GPU itself doing" surface. Operators
use them to feed loxilb routing through [[grpc-getendpointhealth]] (the
composite health score backs the routing recommendation) and to fill
Grafana dashboards for capacity / thermal / reliability views.
[[hardware/nvml-throttle-decode]] and [[hardware/nvml-ecc-decode]]
explain how the upstream NVML constants map into the throttling and
ECC series.

## How it works

All series declared in `pkg/gpumon/prometheus.go:255-393`. Label shape
for every series: `{instance, device_id, device_name}` unless noted.

| Metric                                          | Type    | Labels                                       | Declared at                              |
|-------------------------------------------------|---------|----------------------------------------------|------------------------------------------|
| `loxilb_agent_gpu_temperature_celsius`          | Gauge   | instance, device_id, device_name             | `pkg/gpumon/prometheus.go:255-263`       |
| `loxilb_agent_gpu_power_usage_milliwatts`       | Gauge   | instance, device_id, device_name             | `pkg/gpumon/prometheus.go:265-272`       |
| `loxilb_agent_gpu_memory_total_bytes`           | Gauge   | instance, device_id, device_name             | `pkg/gpumon/prometheus.go:274-281`       |
| `loxilb_agent_gpu_memory_used_bytes`            | Gauge   | instance, device_id, device_name             | `pkg/gpumon/prometheus.go:283-290`       |
| `loxilb_agent_gpu_memory_free_bytes`            | Gauge   | instance, device_id, device_name             | `pkg/gpumon/prometheus.go:292-299`       |
| `loxilb_agent_gpu_utilization_percent`          | Gauge   | instance, device_id, device_name             | `pkg/gpumon/prometheus.go:301-308`       |
| `loxilb_agent_gpu_memory_utilization_percent`   | Gauge   | instance, device_id, device_name             | `pkg/gpumon/prometheus.go:310-317`       |
| `loxilb_agent_gpu_throttling`                   | Gauge   | instance, device_id, device_name             | `pkg/gpumon/prometheus.go:319-326`       |
| `loxilb_agent_gpu_ecc_errors_total`             | Counter | instance, device_id, device_name             | `pkg/gpumon/prometheus.go:328-335`       |
| `loxilb_agent_gpu_clock_sm_mhz`                 | Gauge   | instance, device_id, device_name             | `pkg/gpumon/prometheus.go:337-344`       |
| `loxilb_agent_gpu_clock_memory_mhz`             | Gauge   | instance, device_id, device_name             | `pkg/gpumon/prometheus.go:346-353`       |
| `loxilb_agent_gpu_health_score_overall`         | Gauge   | instance, device_id, device_name, recommendation | `pkg/gpumon/prometheus.go:355-363`   |
| `loxilb_agent_gpu_health_score_temperature`     | Gauge   | instance, device_id, device_name             | `pkg/gpumon/prometheus.go:365-372`       |
| `loxilb_agent_gpu_health_score_memory`          | Gauge   | instance, device_id, device_name             | `pkg/gpumon/prometheus.go:374-381`       |
| `loxilb_agent_gpu_health_score_utilization`     | Gauge   | instance, device_id, device_name             | `pkg/gpumon/prometheus.go:383-390`       |

Cardinality is bounded by the physical device count × instance — Phase
6 PROD-04 explicitly carves this family OUT of the cardinality LRU
(D-13 bypass list) because there is no workload-driven label explosion.

The `gpu_throttling` gauge is binary (`1`/`0`); see
[[hardware/nvml-throttle-decode]] for which NVML reason bits flip it.
The `gpu_ecc_errors_total` counter is backed by NVML VOLATILE ECC —
[[hardware/nvml-ecc-decode]] documents the field semantics.

## See also

- [[hardware/nvml-throttle-decode]] — throttling reason bits
- [[hardware/nvml-ecc-decode]] — ECC field semantics
- [[prometheus-exporter]] — registration site
- [[metrics-naming-convention]] — labels convention
