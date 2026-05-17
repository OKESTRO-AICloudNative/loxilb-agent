---
id: commonmon-inference-latency-metrics
title: commonmon inference-latency metrics
type: reference
audience: [user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[probes/vllm-marker-monitor]]"
  - "[[commonmon-network-metrics]]"
tags: [metric, prometheus, phase-1]
sources:
  - pkg/commonmon/metrics.go:152-227
phase_introduced: 1
---

## What it lists

The commonmon inference-latency family — request-level P99 / P95 / P50
latency, error and timeout counters, requests-per-second throughput
gauge, and the two host-side environment gauges
(`cpu_utilization_percent`, `memory_available_mb`). These are
framework-agnostic counterparts to the vLLM-specific lifecycle metrics
in [[vllm-lifecycle-metrics]].

## Why it matters

Operators tracking inference SLOs use these gauges as the canonical
"is latency degrading?" surface. Because the values are derived from
the network-latency probe rather than from vLLM-specific markers, they
work even when the agent is monitoring a framework the marker probe
does not yet support — Triton, custom servers, llama.cpp.

## How it works

All series declared in `pkg/commonmon/metrics.go:152-227`.

| Metric                                          | Type    | Labels                            | Declared at                              |
|-------------------------------------------------|---------|-----------------------------------|------------------------------------------|
| `loxilb_agent_inference_latency_p99_ms`         | Gauge   | pid, comm                         | `pkg/commonmon/metrics.go:152-160`       |
| `loxilb_agent_inference_latency_p95_ms`         | Gauge   | pid, comm                         | `pkg/commonmon/metrics.go:161-169`       |
| `loxilb_agent_inference_latency_p50_ms`         | Gauge   | pid, comm                         | `pkg/commonmon/metrics.go:170-178`       |
| `loxilb_agent_inference_errors_total`           | Counter | pid, comm, error_type             | `pkg/commonmon/metrics.go:182-190`       |
| `loxilb_agent_inference_timeout_total`          | Counter | pid, comm                         | `pkg/commonmon/metrics.go:191-199`       |
| `loxilb_agent_inference_requests_per_sec`       | Gauge   | pid, comm                         | `pkg/commonmon/metrics.go:204-212`       |
| `loxilb_agent_cpu_utilization_percent`          | Gauge   | (none)                            | `pkg/commonmon/metrics.go:215-222`       |
| `loxilb_agent_memory_available_mb`              | Gauge   | (none)                            | `pkg/commonmon/metrics.go:224-231`       |

The P99 / P95 / P50 gauges are derived (per the `Help:` text) from
network-latency observations — they treat the TCP-level latency as a
correlated proxy for inference latency on inference workloads that
satisfy a request through a single TCP turnaround.

`cpu_utilization_percent` and `memory_available_mb` are label-free
host-level gauges sampled from `/proc/stat` and `/proc/meminfo`. They
correlate inference-latency spikes with host-side resource pressure.

## See also

- [[probes/vllm-marker-monitor]] — vLLM-specific marker source
- [[commonmon-network-metrics]] — upstream RTT/latency source
