---
id: metrics-registry
title: vLLM metrics registry
type: concept
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[ringbuf-streaming]]"
  - "[[event-correlator-slim]]"
  - "[[apis/prometheus-exporter]]"
tags: [concept, prometheus, vllm, phase-7]
sources:
  - pkg/aimon/common/metrics_registry.go:23-198
  - pkg/aimon/common/metrics_registry.go:235-450
phase_introduced: 1
---

## What it is

The vLLM metrics registry (`pkg/aimon/common/metrics_registry.go`) is
the central Prometheus collector registration for AI-framework
monitoring. It owns three families:

- `CommonMetrics` (`:23-47`) — framework-agnostic counters / gauges /
  histograms (RequestsTotal, RequestsActive, BatchSize, etc.).
- `VLLMMetrics` (`:199-450`) — vLLM-specific phase metrics
  (schedule_*, prefill_*, decode_*, forward_*, sample_*, kv_cache_*).
- `AgentSelfMetrics` (`:455-578`) — agent-side operational metrics
  (events_received_total, events_dropped_total, parse_errors_total,
  ringbuf_reconnects_total, active_pids, active_requests).

## Why it matters

Without a central registry, every probe and monitor package would
hand-roll its own `prometheus.NewCounter` calls, label sets would
drift, and the cardinality bound the operators rely on (Phase 6
PROD-04) would be impossible to enforce. The registry is the
contract for `loxilb_aimon_vllm_*` naming and the source of truth
for histogram bucket choices. It also encodes the framework-namespace
convention via the `namespace` parameter to `NewCommonMetrics` and
`NewVLLMMetrics`.

## How it works

`CommonMetrics` is created via `NewCommonMetrics(namespace string)`
(`pkg/aimon/common/metrics_registry.go:50-160`). It builds 11 metric
families with the `[instance, device_id]` base label set and adds
`status` for RequestsTotal and ErrorsTotal. The accessor methods
`Collectors()` (`:165-180`), `Register(r)` (`:182-189`), and
`MustRegister(r)` (`:192-196`) let callers attach the metrics to a
custom registry — the Prometheus exporter
([[apis/prometheus-exporter]]) calls these to plug the AI metrics
into the agent's main registry.

`VLLMMetrics` (`pkg/aimon/common/metrics_registry.go:199-450`)
extends `CommonMetrics` with the per-phase histograms that the
vLLM marker monitor emits as it consumes ringbuf events. Each phase
(schedule, prefill, decode, forward, sample) gets its own duration
histogram with bucket boundaries tuned for inference latency
(microseconds → seconds).

`AgentSelfMetrics` (`pkg/aimon/common/metrics_registry.go:455-578`)
exposes the monitor's own operational state. The lifecycle counters
(events_received_total, events_dropped_total, parse_errors_total,
ringbuf_reconnects_total) are incremented at the ringbuf consumer
site (`pkg/aimon/vllm/vllm_marker_monitor.go:680-720`). Operators use
these to distinguish "vLLM idle" from "agent broken": active_requests
zero with events_dropped_total climbing means the agent is losing
events.

The metrics registry pre-dates Phase 7 but was incrementally extended
through Phase 7+ as new vLLM markers landed. See
[[probes/vllm-marker-monitor]] for the upstream producer of these
metrics.

## See also

- [[ringbuf-streaming]] — how the events that drive these metrics arrive
- [[event-correlator-slim]] — the slim consumer that feeds active_requests
- [[apis/prometheus-exporter]] — the registry that exposes these metrics (cross-cluster)
