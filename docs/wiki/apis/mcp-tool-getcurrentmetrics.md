---
id: mcp-tool-getcurrentmetrics
title: MCP tool — get_current_metrics
type: api
audience: [developer]
status: experimental
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[mcp-server]]"
  - "[[mcp-bounds-protection]]"
  - "[[prometheus-exporter]]"
tags: [api, phase-1]
sources:
  - pkg/mcp/tools/metrics.go:71-91
  - pkg/mcp/tools/metrics.go:100-179
  - pkg/mcp/tools/metrics.go:41-68
phase_introduced: 1
---

## What it is

`get_current_metrics` is the MCP tool that queries a single agent's
current monitoring metrics (GPU, network, AI inference). The tool
factory `NewGetCurrentMetricsTool` declares the parameter schema; the
handler `HandleGetCurrentMetrics` resolves the target node via the
agent registry, escapes it for safe PromQL injection, and dispatches
either instant or range queries against Prometheus depending on the
optional `time_range` parameter.

## Why it matters

This is the "what is happening right now on agent X" entry point an
MCP client uses. Rather than the client knowing the PromQL metric
names directly, it picks from a curated map of categories
(`gpu_temperature`, `gpu_utilization`, `inference_latency`, ...) that
the tool translates into the canonical
`loxilb_agent_*{instance="<addr>"}` PromQL surface. The query map at
`pkg/mcp/tools/metrics.go:41-68` is the version-pinned catalog: when a
new metric needs MCP exposure, it is added here.

## How it works

Parameters declared at `pkg/mcp/tools/metrics.go:72-90`:

| Param        | Type     | Required | Description                                         |
|--------------|----------|----------|-----------------------------------------------------|
| `node`       | string   | yes      | Target agent node name                              |
| `metrics`    | array    | no       | List of metric categories (defaults to all)         |
| `time_range` | string   | no       | Prometheus-style duration; empty = instant query    |

Handler flow (`pkg/mcp/tools/metrics.go:100-179`):

1. `RequireString("node")` — missing returns
   `mcp.NewToolResultError("'node' parameter is required")`.
2. `deps.Registry.GetAgent(node)` — missing node returns
   `agent node '%s' not found in registry`.
3. For each requested metric: look up the template in `metricQueries`,
   substitute `escapePromQLLabel(agent.Address)`, and run either
   `QueryRange` or `QueryInstant` against the Prometheus client.
4. Aggregate results into `map[string]any{node, address, healthy,
   metrics, errors?}` and JSON-marshal as the tool response.

Available metric categories (`pkg/mcp/tools/metrics.go:63-67`):
`gpu_temperature`, `gpu_utilization`, `gpu_memory_used`,
`gpu_memory_total`, `gpu_power`, `gpu_health`, `network_rtt`,
`inference_latency`, `inference_throughput`, `network_errors`,
`request_duration`, `batch_size`, `kv_cache_usage`.

Errors are aggregated per-metric (not fatal) — an unknown metric or a
single Prometheus failure surfaces in the response `errors` slice
without breaking the rest of the query.

## See also

- [[mcp-server]] — registers this tool
- [[mcp-bounds-protection]] — siblings use the shared validator
- [[prometheus-exporter]] — source of the underlying metric series
