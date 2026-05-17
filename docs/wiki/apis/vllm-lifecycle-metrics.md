---
id: vllm-lifecycle-metrics
title: vLLM lifecycle metrics
type: reference
audience: [user, developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[probes/vllm-marker-monitor]]"
  - "[[architecture/metrics-registry]]"
  - "[[architecture/event-correlator-slim]]"
tags: [metric, prometheus, vllm, phase-1]
sources:
  - pkg/aimon/common/metrics_registry.go:53-162
phase_introduced: 1
---

## What it lists

The `CommonMetrics` lifecycle family declared in
`pkg/aimon/common/metrics_registry.go:53-162`. Namespace is the AI
framework name passed at construction (currently `vllm`); future
PyTorch / TensorFlow probes will reuse the same shape with their own
namespace. Eleven metrics span request lifecycle, batching, inference
duration / tokens, memory allocation, and a framework-scoped error
counter.

## Why it matters

These are the per-request lifecycle counters operators wire into vLLM
SLO dashboards (`vllm_requests_total`, `vllm_request_duration_seconds`,
`vllm_inference_tokens_total`). The Phase 8.5 simplification documented
in [[architecture/event-correlator-slim]] reduced the upstream
event-correlator down to ~100 LOC by treating these counters as the
canonical lifecycle interface. `vllm_ai_framework_errors_total` was
renamed (F-06 fix) to avoid collision with the canonical
`loxilb_agent_errors_total` counter which has a different label shape.

## How it works

All series declared in `pkg/aimon/common/metrics_registry.go:53-162`.
Common labels: `{instance, device_id}` unless noted.

| Metric                                | Type      | Labels                                   | Declared at                                          |
|---------------------------------------|-----------|------------------------------------------|------------------------------------------------------|
| `vllm_info`                           | Gauge     | version, instance, cluster               | `pkg/aimon/common/metrics_registry.go:54-61`         |
| `vllm_requests_total`                 | Counter   | instance, device_id, status              | `pkg/aimon/common/metrics_registry.go:63-70`         |
| `vllm_requests_active`                | Gauge     | instance, device_id                      | `pkg/aimon/common/metrics_registry.go:72-79`         |
| `vllm_request_duration_seconds`       | Histogram | instance, device_id, phase               | `pkg/aimon/common/metrics_registry.go:81-89`         |
| `vllm_batch_size`                     | Gauge     | instance, device_id                      | `pkg/aimon/common/metrics_registry.go:91-98`         |
| `vllm_batch_duration_seconds`         | Histogram | instance, device_id                      | `pkg/aimon/common/metrics_registry.go:100-107`       |
| `vllm_inference_duration_seconds`     | Histogram | instance, device_id, phase               | `pkg/aimon/common/metrics_registry.go:109-117`       |
| `vllm_inference_tokens_total`         | Counter   | instance, device_id, phase               | `pkg/aimon/common/metrics_registry.go:119-126`       |
| `vllm_memory_allocated_bytes`         | Gauge     | instance, device_id, type                | `pkg/aimon/common/metrics_registry.go:128-135`       |
| `vllm_memory_freed_bytes_total`       | Counter   | instance, device_id, type                | `pkg/aimon/common/metrics_registry.go:137-144`       |
| `vllm_ai_framework_errors_total`      | Counter   | instance, device_id, type                | `pkg/aimon/common/metrics_registry.go:154-161`       |

Histogram bucket layouts:

- `vllm_request_duration_seconds`: exponential, base 2, 15 buckets
  starting at `0.001` (1 ms to ~30 s).
- `vllm_inference_duration_seconds`: exponential, base 2, 20 buckets
  starting at `0.0001` (100 µs to ~100 s).

The `_total` Counter suffix follows Prometheus naming convention.

## See also

- [[probes/vllm-marker-monitor]] — upstream probe (21 markers)
- [[architecture/metrics-registry]] — central registration
- [[architecture/event-correlator-slim]] — Phase 8.5 simplification
