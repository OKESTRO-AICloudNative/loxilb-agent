---
id: kernel-uprobe-metrics
title: Kernel uprobe metrics (kernel_*)
type: reference
audience: [user, developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[probes/cuda-launch-sync-pairing]]"
  - "[[probes/per-pid-topk-lru]]"
  - "[[decisions/decision-kernel-metrics-cpu-side-approximation]]"
  - "[[cardinality-guards]]"
tags: [metric, prometheus, cuda, phase-2.1]
sources:
  - pkg/gpumon/prometheus.go:558-606
phase_introduced: "2.1"
---

## What it lists

The four `loxilb_agent_kernel_*` series populated by the Phase 2.1
kernel-uprobe path: histogram of CUDA kernel execution time, per-(pid,
kernel_name) launch count, per-(pid, kernel_name) last-observed sync
close timestamp, and a label-free `device_monitoring_enabled` gauge.
Phase 2.1 METRICS-01a/b/c/d resurrected these series after Phase 1
DEAD-01 removed the original SASS-level data source; the current
implementation is honest about being a CPU-side approximation rather
than on-device measurement.

## Why it matters

Operators need a per-kernel view to identify pathological kernels —
"which kernel is dominating GPU time?" — without the labels exploding
across PID × kernel_name space. The Phase 2.1 D-10 / D-11 contract is
that thread-level labels (`thread_id`, `block_id`) are intentionally
absent because CPU-side uprobes cannot observe them; see
[[decisions/decision-kernel-metrics-cpu-side-approximation]] for the
"refuse to fake what we cannot see" stance.

## How it works

All series declared in `pkg/gpumon/prometheus.go:558-606`.

| Metric                                          | Type     | Labels             | Declared at                              |
|-------------------------------------------------|----------|--------------------|------------------------------------------|
| `loxilb_agent_kernel_execution_time_seconds`    | Histogram| pid, kernel_name   | `pkg/gpumon/prometheus.go:584-597`       |
| `loxilb_agent_kernel_thread_execution_count`    | Gauge    | pid, kernel_name   | `pkg/gpumon/prometheus.go:572-582`       |
| `loxilb_agent_kernel_thread_exit_time_ns`       | Gauge    | pid, kernel_name   | `pkg/gpumon/prometheus.go:561-570`       |
| `loxilb_agent_device_monitoring_enabled`        | Gauge    | (none)             | `pkg/gpumon/prometheus.go:599-606`       |

`kernel_execution_time_seconds` histogram buckets:
`{1e-6, 1e-5, 1e-4, 1e-3, 1e-2, 1e-1, 1}` (1 µs to 1 s). Per
Phase 2.1 RESEARCH.md §Histogram Bucket Analysis, retune is Phase 6
PROD-04 scope and was not done.

`kernel_thread_execution_count` is a per-(pid, kernel_name) cumulative
count of launches observed via uprobe — naming is historical (kept for
contract stability) but the value semantics are "launches", not
"threads". The `Help:` text spells the approximation out.

`kernel_thread_exit_time_ns` captures the timestamp (nanoseconds since
boot) of the most recent observed sync-close for the (pid, kernel_name)
pair. It is an approximation derived from CPU-side uprobe pairing —
not on-device kernel exit.

`device_monitoring_enabled` is the boolean kill-switch surface: `1`
when the device-side instrumentation pipeline is enabled, `0`
otherwise. No labels — single global gauge.

Cardinality discipline: the three labelled series route through the
Phase 6 PROD-04 `kernelGuard` cap-with-counter (see
[[cardinality-guards]]), defaulting to 1024 distinct (pid, kernel_name)
tuples; [[probes/per-pid-topk-lru]] complements the guard at the upstream
ingest path.

## See also

- [[probes/cuda-launch-sync-pairing]] — pairing producing the histogram
- [[probes/per-pid-topk-lru]] — ingest-side per-PID K-slot top-K
- [[decisions/decision-kernel-metrics-cpu-side-approximation]] —
  "refuse to fake what we cannot see"
- [[cardinality-guards]] — the LRU that bounds this family
