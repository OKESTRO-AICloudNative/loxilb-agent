---
id: commonmon-network-metrics
title: commonmon network metrics
type: reference
audience: [user, developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[probes/network-probe]]"
  - "[[probes/network-tcp-hooks]]"
tags: [metric, prometheus, linux-kernel, phase-1]
sources:
  - pkg/commonmon/metrics.go:239-450
phase_introduced: 1
---

## What it lists

The Phase 1 commonmon TCP / socket-ops monitor's per-process network
series — latencies (P99 / P95 / P50), error / timeout counters,
connection counters (active / total / established / closed), throughput
bytes (sent / received), retransmissions, RTT (avg / min / max), and
the four label-free `safety_breaker_*` health hooks. All series carry
`{pid, comm}` labels.

## Why it matters

Inference workloads on shared cluster networks fail in characteristic
ways — TCP retransmits explode under fabric congestion, RTT spikes
during cross-rack scheduling, throughput drops when a switch port
flaps. These series are the agent's TCP/socket-side telemetry to
correlate inference-latency regressions ([[commonmon-inference-latency-metrics]])
against network root causes.

## How it works

All series declared in `pkg/commonmon/metrics.go:239-450`. Label shape:
`{pid, comm}` unless noted.

| Metric                                            | Type    | Labels                            | Declared at                              |
|---------------------------------------------------|---------|-----------------------------------|------------------------------------------|
| `loxilb_agent_network_latency_p99_ms`             | Gauge   | pid, comm                         | `pkg/commonmon/metrics.go:236-244`       |
| `loxilb_agent_network_latency_seconds`            | Histogram | pid, comm                       | `pkg/commonmon/metrics.go:246-256`       |
| `loxilb_agent_network_latency_p95_ms`             | Gauge   | pid, comm                         | `pkg/commonmon/metrics.go:263-271`       |
| `loxilb_agent_network_latency_p50_ms`             | Gauge   | pid, comm                         | `pkg/commonmon/metrics.go:272-280`       |
| `loxilb_agent_network_errors_total`               | Counter | pid, comm, error_type             | `pkg/commonmon/metrics.go:281-289`       |
| `loxilb_agent_network_timeouts_total`             | Counter | pid, comm                         | `pkg/commonmon/metrics.go:290-298`       |
| `loxilb_agent_network_connections_active`         | Gauge   | pid, comm                         | `pkg/commonmon/metrics.go:299-307`       |
| `loxilb_agent_network_bytes_sent_total`           | Counter | pid, comm                         | `pkg/commonmon/metrics.go:332-340`       |
| `loxilb_agent_network_bytes_received_total`       | Counter | pid, comm                         | `pkg/commonmon/metrics.go:341-349`       |
| `loxilb_agent_network_retransmissions_total`      | Counter | pid, comm                         | `pkg/commonmon/metrics.go:350-358`       |
| `loxilb_agent_network_rtt_microseconds`           | Histogram | pid, comm                       | `pkg/commonmon/metrics.go:359-367`       |
| `loxilb_agent_network_connections_total`          | Counter | pid, comm                         | `pkg/commonmon/metrics.go:370-378`       |
| `loxilb_agent_network_connections_established_total` | Counter | pid, comm                      | `pkg/commonmon/metrics.go:379-387`       |
| `loxilb_agent_network_connections_closed_total`   | Counter | pid, comm                         | `pkg/commonmon/metrics.go:388-396`       |
| `loxilb_agent_network_throughput_bytes_sent`      | Gauge   | pid, comm                         | `pkg/commonmon/metrics.go:398-406`       |
| `loxilb_agent_network_throughput_bytes_received`  | Gauge   | pid, comm                         | `pkg/commonmon/metrics.go:407-415`       |
| `loxilb_agent_network_retransmission_rate`        | Gauge   | pid, comm                         | `pkg/commonmon/metrics.go:417-425`       |
| `loxilb_agent_network_rtt_avg_ms`                 | Gauge   | pid, comm                         | `pkg/commonmon/metrics.go:427-435`       |
| `loxilb_agent_network_rtt_min_ms`                 | Gauge   | pid, comm                         | `pkg/commonmon/metrics.go:436-444`       |
| `loxilb_agent_network_rtt_max_ms`                 | Gauge   | pid, comm                         | `pkg/commonmon/metrics.go:445-453`       |
| `loxilb_agent_safety_breaker_triggered_total`     | Counter | breaker_name                      | `pkg/commonmon/metrics.go:628-636`       |

The `error_type` label on `network_errors_total` carries
TCP-level error classifications (e.g., `econnrefused`, `econnreset`).

## See also

- [[probes/network-probe]] — upstream TCP / socket-ops monitor
- [[probes/network-tcp-hooks]] — kprobe enumeration
