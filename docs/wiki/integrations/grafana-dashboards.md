---
id: grafana-dashboards
title: Grafana dashboards bundle
type: concept
audience: [user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[integrations/prometheus-scrape-integration]]"
  - "[[apis/prometheus-exporter]]"
  - "[[reference/all-metrics-table]]"
tags: [integration, prometheus, phase-1]
sources:
  - monitoring/grafana/dashboards/agent-health.json
  - monitoring/grafana/dashboards/cuda-monitoring.json
  - monitoring/grafana/dashboards/gpu-capacity-planning.json
  - monitoring/grafana/dashboards/gpu-overview.json
  - monitoring/grafana/dashboards/gpu-processes.json
  - monitoring/grafana/dashboards/gpu-slo.json
  - monitoring/grafana/dashboards/gpu-troubleshooting.json
  - monitoring/grafana/dashboards/network-monitoring.json
  - monitoring/grafana/dashboards/vllm-inference.json
  - monitoring/grafana/dashboards/vllm-markers.json
  - monitoring/grafana/provisioning
phase_introduced: 1
---

## What it is

The Grafana dashboard bundle is the set of 10 dashboard JSON files
shipped at `monitoring/grafana/dashboards/` plus Grafana
provisioning configuration at `monitoring/grafana/provisioning/`
(datasource + dashboard provider). Each dashboard targets a
specific operator persona: SRE on call (troubleshooting),
capacity planner (capacity-planning), platform owner (gpu-slo),
AI engineer (vllm-inference, vllm-markers).

The dashboards are *self-contained*: they reference only metrics
the agent emits (the `gpu_*`, `cuda_*`, `kernel_*`, `vllm_*`,
`commonmon_*`, `agent_*`, and `plugin_*` families documented in
`[[reference/all-metrics-table]]`). They do not assume any
custom recording rules.

## Why it matters

The dashboards are how operators *consume* the agent. A fresh
deployment is observable on day-one because the dashboards ship
with the agent — no separate provisioning step, no PromQL
authoring required. The 10-dashboard split also encodes the
project's mental model of who is looking at what:

- vLLM/AI workload owners care about request latency and KV
  cache.
- SREs care about agent health and SLOs.
- Capacity planners care about long-horizon GPU utilization.

Dashboards versioned alongside the agent code mean dashboard
queries and the metrics they query stay synchronized. Phase 1+
metric renames trigger dashboard updates in the same commit; the
`scripts/sync_dashboards_with_metrics.sh` script (visible in the
repo root) is part of that discipline.

## How it works

### The 10 dashboards

| Filename | Purpose |
|----------|---------|
| `agent-health.json` | Agent-side `agent_*` self-metrics: build_info, uptime_seconds, errors_total, plugin_health gauge. Where SREs answer "is the agent healthy?". |
| `cuda-monitoring.json` | CUDA uprobe surface: `kernel_*` execution-time histograms, per-PID allocation counters, launch/sync pairing health. |
| `gpu-capacity-planning.json` | Long-horizon `gpu_*` rollups: memory headroom over weeks, utilization percentiles, throttling cumulative time. The dashboard for "do we need more GPUs?". |
| `gpu-overview.json` | The default landing page: per-device `gpu_*` panels (memory, util, temp, power) tiled across all GPUs in the cluster. |
| `gpu-processes.json` | Per-PID GPU attribution: which process is using which device, how much memory, how many kernels. |
| `gpu-slo.json` | SLO panels: composite health score over time, endpoint inclusion ratio, loxilb routing health. |
| `gpu-troubleshooting.json` | The "something is wrong" dashboard: throttling events, ECC errors, ringbuf drops, uprobe attach failures. Cross-references the `[[troubleshooting/troubleshoot-probe-not-attaching]]` playbooks. |
| `network-monitoring.json` | commonmon network surface: per-PID TCP/socket-ops, bytes/sec, connection counts. |
| `vllm-inference.json` | vLLM end-user view: request latency P50/P99, TTFT/ITL histograms, prefill vs decode time, token throughput. |
| `vllm-markers.json` | vLLM internals: per-marker fire rate, marker-pipeline health, per-phase histograms by (`tp_rank`, `pp_rank`). |

### Provisioning

`monitoring/grafana/provisioning/` contains two subdirectories:

- `datasources/` — the Prometheus datasource definition. A fresh
  Grafana picks up this datasource on startup; operators do not
  configure the Prometheus URL by hand.
- `dashboards/` — the dashboard provider configuration that
  watches the dashboards directory and reloads on change.

This means the deployment workflow is `docker-compose up grafana`
(or `helm install grafana --values ...`) with the bundled
provisioning mounted; no manual import.

Operators who provision Grafana through their own pipeline can
copy the JSON files directly into their dashboard import process.
Each dashboard is a self-contained JSON file with embedded panel
queries — no inter-dashboard dependencies. See
`[[integrations/prometheus-scrape-integration]]` for the upstream
data path that feeds these panels.

## See also

- [[integrations/prometheus-scrape-integration]] — the scrape path feeding the dashboards
- [[apis/prometheus-exporter]] — the :9090/metrics endpoint
- [[reference/all-metrics-table]] — the metric series the dashboards query
