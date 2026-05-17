---
id: vllm-ingest-metrics
title: vLLM ingest metrics
type: reference
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[probes/vllm-marker-reconnect]]"
  - "[[vllm-lifecycle-metrics]]"
tags: [metric, prometheus, vllm, phase-1]
sources:
  - pkg/aimon/common/metrics_registry.go:480-571
phase_introduced: 1
---

## What it lists

The vLLM ingest counters that surface the marker-monitor's
event-pipeline health: ring buffer receive / drop / parse rates,
ring-buffer reconnect counter (Phase 9.1 reconnect-logic redesign),
in-flight PIDs and requests, uprobe attach errors, correlator
evictions, and the timestamp of the most recent event.

## Why it matters

These series are the "is the vLLM telemetry pipeline healthy?" signals
that complement the lifecycle ([[vllm-lifecycle-metrics]]) and phase
([[vllm-phase-metrics]]) families. A drop-rate spike, a parse-error
spike, or a ring-buffer reconnect counter that flips are all symptoms
of producer-consumer or environment-level problems that lifecycle
counters can't surface on their own. Phase 9.1 reworked the reconnect
logic with a factory pattern that increments
`vllm_ringbuf_reconnects_total` on every recovery cycle so the operator
can distinguish "transient blip" from "marker-side instability".

## How it works

All series declared in `pkg/aimon/common/metrics_registry.go:480-571`.
Most are label-free counters / gauges — bounded by construction (D-11)
because their cardinality is intrinsic, not workload-driven.

| Metric                                  | Type    | Labels   | Declared at                                          |
|-----------------------------------------|---------|----------|------------------------------------------------------|
| `vllm_events_received_total`            | Counter | (none)   | `pkg/aimon/common/metrics_registry.go:481-488`       |
| `vllm_events_dropped_total`             | Counter | (none)   | `pkg/aimon/common/metrics_registry.go:491-498`       |
| `vllm_parse_errors_total`               | Counter | (none)   | `pkg/aimon/common/metrics_registry.go:501-508`       |
| `vllm_ringbuf_reconnects_total`         | Counter | (none)   | `pkg/aimon/common/metrics_registry.go:511-518`       |
| `vllm_ringbuf_bpf_drops_total`          | Counter | (none)   | `pkg/aimon/common/metrics_registry.go:521-528`       |
| `vllm_active_pids`                      | Gauge   | (none)   | `pkg/aimon/common/metrics_registry.go:531-538`       |
| `vllm_active_requests`                  | Gauge   | (none)   | `pkg/aimon/common/metrics_registry.go:541-548`       |
| `vllm_uprobe_attach_errors_total`       | Counter | (none)   | `pkg/aimon/common/metrics_registry.go:551-558`       |
| `vllm_correlator_evictions_total`       | Counter | (none)   | `pkg/aimon/common/metrics_registry.go:561-568`       |
| `vllm_last_event_timestamp_ns`          | Gauge   | (none)   | `pkg/aimon/common/metrics_registry.go:571-578`       |

`vllm_last_event_timestamp_ns` is a heartbeat — its lag from "now"
indicates how stale the most recent marker event is. A flat (no-update)
value plus a rising `vllm_ringbuf_reconnects_total` is the canonical
"vLLM stopped emitting markers" signature.

## See also

- [[probes/vllm-marker-reconnect]] — Phase 9.1 factory pattern
- [[vllm-lifecycle-metrics]] — paired lifecycle counters
