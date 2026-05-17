---
id: metrics-naming-convention
title: Prometheus metrics naming convention
type: reference
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[prometheus-exporter]]"
  - "[[reference/all-metrics-table]]"
tags: [metric, prometheus, phase-1]
sources:
  - pkg/gpumon/prometheus.go:74-80
  - pkg/gpumon/prometheus.go:251-260
phase_introduced: 1
---

## What it lists

The naming and labelling rules every Prometheus metric the agent emits
follows: the `loxilb_agent_` namespace prefix, snake_case family group,
and the canonical label shapes used per family.

## Why it matters

Naming consistency is what lets operators write dashboards and alert
rules across families without memorizing each metric's labelling.
Cardinality discipline lives in this convention too: per-(pid,
kernel_name) families are documented as "guarded" so dashboard authors
do not write panels that fan out one row per PID.

## How it works

Namespace + path:

| Position    | Value             | Source                                       |
|-------------|-------------------|----------------------------------------------|
| Namespace   | `loxilb_agent`    | `pkg/gpumon/prometheus.go:74-80`             |
| Endpoint    | `:9090/metrics`   | `pkg/gpumon/prometheus.go:74-80`             |
| Suffix style| snake_case        | every `Name:` literal in `initMetrics`        |

Per-family conventions used across the codebase:

| Family prefix       | Label set                                          | Source file                                          |
|---------------------|----------------------------------------------------|------------------------------------------------------|
| `gpu_*`             | `instance, device_id, device_name`                 | `pkg/gpumon/prometheus.go:259-355`                   |
| `cuda_*`            | `instance, pid, device_id, pod_name, namespace`    | `pkg/gpumon/prometheus.go:421-514`                   |
| `kernel_*`          | `pid, kernel_name` (PROD-04 guarded)               | `pkg/gpumon/prometheus.go:561-603`                   |
| `process_*`         | `instance, pid, device_id, pod_name, namespace`    | `pkg/gpumon/prometheus.go:392-418`                   |
| `agent_*`           | `component` (typed enum) or label-free             | `pkg/gpumon/self_metrics.go:121-164`                 |
| `plugin_health`     | `name, kind, state` (D-13 carve-out)               | `pkg/gpumon/prometheus.go:614-624`                   |
| `vllm_*` lifecycle  | `instance, device_id` + status / phase / type      | `pkg/aimon/common/metrics_registry.go:54-160`        |
| `vllm_*` phase      | `instance, device_id` + phase-specific labels      | `pkg/aimon/common/metrics_registry.go:245-450`       |
| `vllm_*` ingest     | label-free (D-11 bounded counters)                 | `pkg/aimon/common/metrics_registry.go:481-571`       |
| `network_*` / `tcp_*` | `pid, comm`                                      | `pkg/commonmon/metrics.go:239-450`                   |
| `inference_*`       | `pid, comm[, error_type]`                          | `pkg/commonmon/metrics.go:155-206`                   |
| `sched_*`           | `pid, comm`                                        | `pkg/commonmon/metrics.go:460-540`                   |
| `memory_*` / `thermal_*` | `pid, comm` or `cpu_id`                       | `pkg/commonmon/metrics.go:508-547`                   |
| probe `events_total` (per-probe) | Subsystem-scoped, label-free          | `pkg/probes/{scheduler,memory,thermal}/collector.go` |

## See also

- [[prometheus-exporter]] — registration site for most families
- [[reference/all-metrics-table]] — exhaustive lookup
