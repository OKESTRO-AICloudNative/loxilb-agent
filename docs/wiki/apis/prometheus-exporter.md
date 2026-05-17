---
id: prometheus-exporter
title: Prometheus exporter
type: api
audience: [developer, user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[architecture/metrics-registry]]"
  - "[[cardinality-guards]]"
  - "[[metrics-naming-convention]]"
  - "[[gpu-device-metrics]]"
  - "[[cuda-aggregate-metrics]]"
  - "[[kernel-uprobe-metrics]]"
  - "[[agent-self-metrics]]"
  - "[[plugin-health-gauge]]"
  - "[[vllm-lifecycle-metrics]]"
  - "[[vllm-phase-metrics]]"
  - "[[vllm-ingest-metrics]]"
  - "[[commonmon-network-metrics]]"
  - "[[commonmon-inference-latency-metrics]]"
  - "[[commonmon-scheduler-metrics]]"
  - "[[commonmon-memory-thermal-metrics]]"
  - "[[probe-events-metrics]]"
  - "[[troubleshooting/troubleshoot-double-prometheus-registration]]"
tags: [api, prometheus, phase-1]
sources:
  - pkg/gpumon/prometheus.go:74-176
  - pkg/gpumon/prometheus.go:251-669
  - pkg/gpumon/prometheus.go:627
phase_introduced: 1
---

## What it is

The agent's Prometheus exporter exposes the `:9090/metrics` endpoint
that Prometheus scrapes. `prometheusExporterImpl`
(`pkg/gpumon/prometheus.go:82-174`) owns every metric handle the agent
emits — GPU device metrics, CUDA aggregate metrics, kernel uprobe
metrics, agent self-metrics, plugin-health gauge, plus the BUG-02 API
decode-error counter. Registration happens at construction
(`initMetrics` at `pkg/gpumon/prometheus.go:251-669`); the single
`prometheus.MustRegister` site at `pkg/gpumon/prometheus.go:627`
guards the lifecycle invariant.

## Why it matters

Prometheus is the agent's primary observability surface. Every metric
defined elsewhere in the codebase — `pkg/aimon/common/metrics_registry.go`
(vLLM), `pkg/commonmon/metrics.go` (commonmon), per-probe collectors
in `pkg/probes/*/collector.go` — ultimately wires through this
exporter's registry. The exporter also hosts the `/healthz` and
`/readyz` endpoints (see [[healthz-endpoint]] and
[[readyz-endpoint]]). Co-located on `:9090` because operators expect
"one port, one HTTP surface".

## How it works

Construction (`pkg/gpumon/prometheus.go:177-238`):

1. `NewPrometheusExporter` accepts either `*options.Options` (real
   path) or `*PrometheusConfig` (direct) and forwards to
   `NewPrometheusExporterReal`.
2. `initMetrics()` (`pkg/gpumon/prometheus.go:251-669`) constructs
   every metric handle (GaugeVec, CounterVec, HistogramVec) with its
   final namespace + labels and registers the lot via
   `prometheus.MustRegister(...)` at
   `pkg/gpumon/prometheus.go:627-668`. This is the single-install
   discipline — see
   [[troubleshooting/troubleshoot-double-prometheus-registration]] for
   why double-registration panics.
3. `installSelfMetrics()` (Phase 6 PROD-03; see
   [[agent-self-metrics]]) registers `agent_build_info`,
   `agent_uptime_seconds`, `agent_errors_total{component}`, and the
   stdlib `collectors.NewBuildInfoCollector()` against
   `prometheus.DefaultRegisterer`.
4. Phase 6 PROD-04 cardinality guards (see [[cardinality-guards]]) are
   constructed at `pkg/gpumon/prometheus.go:230-235` — bounding the
   per-(pid, kernel_name) and per-(pid, pod_name) metric families.
5. Phase 2.1 (D-04) singleton wiring at
   `pkg/gpumon/prometheus.go:213` — `packagePrometheusExporter = e` so
   the relocated kernel-uprobe TTL-drop path can call
   `RecordCollectionError("cuda_exec_time")` without dependency
   injection.

The HTTP mux registration (not shown in `initMetrics`) wires
`promhttp.Handler()` on `/metrics` plus the healthz/readyz handlers.
`UseErrgroup` (Phase 6 PROD-01 D-14) is the parent-errgroup join point
so the Serve and ctx-watcher goroutines propagate errors through
`eg.Wait()`.

Naming convention is `loxilb_agent_` + snake_case family name (see
[[metrics-naming-convention]]). Family tables for each subsystem:
[[gpu-device-metrics]], [[cuda-aggregate-metrics]],
[[kernel-uprobe-metrics]], [[agent-self-metrics]],
[[plugin-health-gauge]], plus the vLLM families
([[vllm-lifecycle-metrics]], [[vllm-phase-metrics]],
[[vllm-ingest-metrics]]) and the commonmon families
([[commonmon-network-metrics]],
[[commonmon-inference-latency-metrics]],
[[commonmon-scheduler-metrics]],
[[commonmon-memory-thermal-metrics]]).

## See also

- [[architecture/metrics-registry]] — vLLM metrics registry counterpart
- [[cardinality-guards]] — Phase 6 PROD-04 bounded-label discipline
- [[metrics-naming-convention]] — naming and label discipline
- [[troubleshooting/troubleshoot-double-prometheus-registration]] —
  diagnosing MustRegister panics
