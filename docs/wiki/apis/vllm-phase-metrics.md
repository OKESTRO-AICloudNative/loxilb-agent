---
id: vllm-phase-metrics
title: vLLM phase metrics
type: reference
audience: [user, developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[probes/vllm-marker-attach-set]]"
  - "[[vllm-lifecycle-metrics]]"
tags: [metric, prometheus, vllm, phase-1]
sources:
  - pkg/aimon/common/metrics_registry.go:240-420
phase_introduced: 1
---

## What it lists

The vLLM phase-resolved family covering schedule / prefill / decode /
forward / sample phases plus KV-cache state. Phase telemetry is what
separates "vLLM is slow" from "vLLM's prefill is slow" — these series
correspond 1:1 with vLLM's internal request lifecycle stages.

## Why it matters

The LLM serving SLO operators care about — TTFT (Time To First Token),
ITL (Inter-Token Latency), TPS (Tokens Per Second) — decomposes
cleanly onto these metrics. `vllm_schedule_*` captures queuing
behavior; `vllm_prefill_*` captures TTFT; `vllm_decode_*` captures
ITL and TPS; `vllm_kv_cache_*` captures memory headroom for additional
concurrent requests.

## How it works

All series declared in `pkg/aimon/common/metrics_registry.go:240-420`.

| Metric                            | Type      | Labels                  | Declared at                                          |
|-----------------------------------|-----------|-------------------------|------------------------------------------------------|
| `vllm_schedule_duration_seconds`  | Histogram | instance, device_id     | `pkg/aimon/common/metrics_registry.go:241-251`       |
| `vllm_schedule_batch_size`        | Gauge     | instance, device_id     | `pkg/aimon/common/metrics_registry.go:253-260`       |
| `vllm_schedule_tokens`            | Gauge     | instance, device_id     | `pkg/aimon/common/metrics_registry.go:262-269`       |
| `vllm_schedule_running_requests`  | Gauge     | instance, device_id     | `pkg/aimon/common/metrics_registry.go:271-278`       |
| `vllm_schedule_waiting_requests`  | Gauge     | instance, device_id     | `pkg/aimon/common/metrics_registry.go:280-287`       |
| `vllm_schedule_preemptions_total` | Counter   | instance, device_id     | `pkg/aimon/common/metrics_registry.go:289-296`       |
| `vllm_prefill_duration_seconds`   | Histogram | instance, device_id     | `pkg/aimon/common/metrics_registry.go:298-308`       |
| `vllm_prefill_tokens_total`       | Counter   | instance, device_id     | `pkg/aimon/common/metrics_registry.go:309-316`       |
| `vllm_prefill_requests_total`     | Counter   | instance, device_id     | `pkg/aimon/common/metrics_registry.go:318-325`       |
| `vllm_decode_duration_seconds`    | Histogram | instance, device_id     | `pkg/aimon/common/metrics_registry.go:327-337`       |
| `vllm_decode_iterations_total`    | Counter   | instance, device_id     | `pkg/aimon/common/metrics_registry.go:338-345`       |
| `vllm_decode_tokens_per_second`   | Gauge     | instance, device_id     | `pkg/aimon/common/metrics_registry.go:347-354`       |
| `vllm_forward_duration_seconds`   | Histogram | instance, device_id     | `pkg/aimon/common/metrics_registry.go:356-366`       |
| `vllm_forward_batch_size`         | Gauge     | instance, device_id     | `pkg/aimon/common/metrics_registry.go:367-374`       |
| `vllm_sample_duration_seconds`    | Histogram | instance, device_id     | `pkg/aimon/common/metrics_registry.go:376-386`       |
| `vllm_sample_tokens_total`        | Counter   | instance, device_id     | `pkg/aimon/common/metrics_registry.go:387-394`       |
| `vllm_kv_cache_blocks`            | Gauge     | instance, device_id     | `pkg/aimon/common/metrics_registry.go:395-402`       |
| `vllm_kv_cache_bytes`             | Gauge     | instance, device_id     | `pkg/aimon/common/metrics_registry.go:404-411`       |
| `vllm_kv_cache_hit_ratio`         | Gauge     | instance, device_id     | `pkg/aimon/common/metrics_registry.go:413-420`       |

`vllm_prefill_duration_seconds` and `vllm_decode_duration_seconds`
mirror the Prometheus convention for high-cardinality latency series
(use histogram quantiles via `histogram_quantile()` at query time).

## See also

- [[probes/vllm-marker-attach-set]] — the 21 attached vLLM markers
- [[vllm-lifecycle-metrics]] — sibling lifecycle family
