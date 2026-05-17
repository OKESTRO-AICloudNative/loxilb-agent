---
id: cuda-aggregate-metrics
title: CUDA aggregate metrics (cuda_*)
type: reference
audience: [user, developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[probes/cuda-uprobe-monitor]]"
  - "[[probes/cuda-uprobe-attach-set]]"
  - "[[prometheus-exporter]]"
  - "[[cardinality-guards]]"
tags: [metric, prometheus, cuda, phase-1]
sources:
  - pkg/gpumon/prometheus.go:420-518
phase_introduced: 1
---

## What it lists

The 11 `loxilb_agent_cuda_*` per-PID series populated by the CUDA
uprobe path: cumulative bytes allocated / freed, currently active
allocation bytes, alloc / free call counts, H2D / D2H / D2D copy bytes,
synchronization call count + duration total, and the currently active
allocation count.

## Why it matters

These series turn the CUDA runtime into observable behavior per
process. Operators investigating "why is this pod's GPU memory not
shrinking?" use `cuda_active_alloc_bytes` and `cuda_active_allocations`
to identify which PID is holding allocations open. Operators tracking
H2D / D2H bandwidth use the three `cuda_memcpy_*_bytes` counters to
identify data-movement bottlenecks. All series carry per-PID labels
and are routed through [[cardinality-guards]] so a flapping PID set
cannot explode the series count.

## How it works

All series declared in `pkg/gpumon/prometheus.go:420-518`. Label shape:
`{instance, pid, device_id, pod_name, namespace}` — these are guarded
by the Phase 6 PROD-04 `processGuard` cap-with-counter.

| Metric                                          | Type  | Labels                                            | Declared at                              |
|-------------------------------------------------|-------|---------------------------------------------------|------------------------------------------|
| `loxilb_agent_cuda_total_alloc_bytes`           | Gauge | instance, pid, device_id, pod_name, namespace     | `pkg/gpumon/prometheus.go:421-428`       |
| `loxilb_agent_cuda_total_free_bytes`            | Gauge | instance, pid, device_id, pod_name, namespace     | `pkg/gpumon/prometheus.go:430-437`       |
| `loxilb_agent_cuda_active_alloc_bytes`          | Gauge | instance, pid, device_id, pod_name, namespace     | `pkg/gpumon/prometheus.go:439-446`       |
| `loxilb_agent_cuda_alloc_count`                 | Gauge | instance, pid, device_id, pod_name, namespace     | `pkg/gpumon/prometheus.go:448-455`       |
| `loxilb_agent_cuda_free_count`                  | Gauge | instance, pid, device_id, pod_name, namespace     | `pkg/gpumon/prometheus.go:457-464`       |
| `loxilb_agent_cuda_memcpy_h2d_bytes`            | Gauge | instance, pid, device_id, pod_name, namespace     | `pkg/gpumon/prometheus.go:466-473`       |
| `loxilb_agent_cuda_memcpy_d2h_bytes`            | Gauge | instance, pid, device_id, pod_name, namespace     | `pkg/gpumon/prometheus.go:475-482`       |
| `loxilb_agent_cuda_memcpy_d2d_bytes`            | Gauge | instance, pid, device_id, pod_name, namespace     | `pkg/gpumon/prometheus.go:484-491`       |
| `loxilb_agent_cuda_sync_count`                  | Gauge | instance, pid, device_id, pod_name, namespace     | `pkg/gpumon/prometheus.go:493-500`       |
| `loxilb_agent_cuda_sync_duration_total_ns`      | Gauge | instance, pid, device_id, pod_name, namespace     | `pkg/gpumon/prometheus.go:502-509`       |
| `loxilb_agent_cuda_active_allocations`          | Gauge | instance, pid, device_id, pod_name, namespace     | `pkg/gpumon/prometheus.go:511-518`       |

All eleven gauges hold cumulative values reported by the CUDA uprobe
path; they are NOT Counters because the eBPF/uprobe side exports
per-process snapshots that can decrease when a process exits. The
underlying probe implementation lives in
[[probes/cuda-uprobe-monitor]]; the 35 attached CUDA functions are
catalogued in [[probes/cuda-uprobe-attach-set]].

Cardinality discipline: per-PID, per-pod labels are workload-driven, so
this family routes through [[cardinality-guards]] (the `processGuard`
at `pkg/gpumon/prometheus.go:233-235`) — once 1024 distinct tuples
have been seen, the (N+1)-th is dropped and accounted via
`loxilb_agent_errors_total{component="cardinality"}`.

## See also

- [[probes/cuda-uprobe-monitor]] — upstream probe
- [[probes/cuda-uprobe-attach-set]] — 35 attached CUDA functions
- [[prometheus-exporter]] — registration site
- [[cardinality-guards]] — the LRU that bounds this family
