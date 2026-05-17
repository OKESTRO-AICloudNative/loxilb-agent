---
id: mcp-tool-querytimeseries
title: MCP tool — query_timeseries
type: api
audience: [developer]
status: experimental
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[mcp-server]]"
  - "[[mcp-bounds-protection]]"
  - "[[prometheus-exporter]]"
tags: [api, phase-6]
sources:
  - pkg/mcp/tools/timeseries.go:34-59
  - pkg/mcp/tools/timeseries.go:68-245
phase_introduced: 1
---

## What it is

`query_timeseries` is the MCP tool that runs a Prometheus range query
with natural-language or raw PromQL input, returns the timeseries
points plus summary statistics (min, max, avg, stddev), and enforces
Phase 6 PROD-06 bounds on the time window. The factory
`NewQueryTimeseriesTool` declares the schema; `HandleQueryTimeseries`
parses the request, validates the time range via
[[mcp-bounds-protection]], and dispatches the range query.

## Why it matters

Historical trend queries are the LLM's lever for diagnosis — "show me
GPU utilization over the last hour" or "did the error rate jump 5
minutes ago?" This tool resolves natural-language phrases to PromQL via
`pkg/mcp/nlp.ParseQuery`, applies an optional `node` filter, and
enforces Phase 6 PROD-06 D-17 bounds so a single inbound request cannot
ask for 6 months of 1-second resolution and pin the upstream Prometheus.

## How it works

Parameters declared at `pkg/mcp/tools/timeseries.go:34-58`:

| Param        | Type   | Required | Default | Description                                |
|--------------|--------|----------|---------|--------------------------------------------|
| `query`      | string | yes      | —       | PromQL or natural language                 |
| `start_time` | string | no       | `-1h`   | ISO 8601 or relative (e.g., `-1h`, `-24h`) |
| `end_time`   | string | no       | `now`   | ISO 8601 or relative                       |
| `step`       | string | no       | `15s`   | Query resolution                           |
| `node`       | string | no       | —       | Narrow by instance label                   |

Handler flow (`pkg/mcp/tools/timeseries.go:68-...`):

1. `RequireString("query")` — missing returns
   `[invalid_argument] 'query' parameter is required`.
2. `nlp.ParseQuery(queryInput)` — accepts natural language ("average
   gpu utilization", "max latency") and passes through PromQL
   unchanged.
3. Optional `node` filter: resolve via the agent registry, escape the
   address with `escapePromQLLabel`, and add as `instance="..."` to the
   query.
4. Parse `start_time`, `end_time`, `step` — each parse failure returns
   `[invalid_argument]` with the offending field name.
5. **Phase 6 PROD-06 D-17 bounds check** via `validateTimeRange` (see
   [[mcp-bounds-protection]]) — enforces `max_range=30d` inclusive,
   `min_step=1s`, `max_points=10000`. Violations return
   `[range_too_wide]` or `[invalid_argument]`.
6. Run `deps.PromClient.QueryRange(ctx, query, start, end, step)`.
7. Compute min / max / avg / stddev across returned points and return
   the structured envelope through `mcp.NewToolResultText`.

The `[code]` error-prefix convention is the D-20 stable envelope:
clients can switch on `invalid_argument`, `range_too_wide`,
`agent_unreachable`, `prometheus_error`, or `internal` without parsing
the human-readable message.

## See also

- [[mcp-server]] — registers this tool
- [[mcp-bounds-protection]] — `validateTimeRange` lives here
- [[prometheus-exporter]] — upstream source of the timeseries
