---
id: mcp-bounds-protection
title: MCP bounds protection
type: concept
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[mcp-server]]"
  - "[[mcp-tool-querytimeseries]]"
  - "[[mcp-tool-analysis]]"
tags: [api, phase-6]
sources:
  - pkg/mcp/tools/bounds.go:46-113
phase_introduced: 6
---

## What it is

`validateTimeRange` is the shared MCP input-bounds validator declared
in `pkg/mcp/tools/bounds.go`. Every MCP tool that accepts a
`(start, end, step)` triple — `query_timeseries`, the three
`analyze_*` tools, and `correlate_events` — runs this validator before
dispatching to the Prometheus client. The accompanying `boundsError`
type carries a stable `Code` field that handlers surface as
`[<code>] <message>` in `mcp.NewToolResultError`.

## Why it matters

Phase 6 PROD-06 D-17 added hardcoded time-range bounds so a single
inbound MCP request cannot trigger a Prometheus query covering 90 days
at 1-second resolution. Without the bounds, an automated LLM client
making a sloppy call could saturate the upstream Prometheus, blow up
the agent's memory, or both. The validator enforces a 30-day maximum
window (inclusive), a 1-second minimum step, and a 10,000-point
maximum across the resolved (range / step) calculation. Phase 6 D-20
formalized the structured error envelope so MCP clients can switch on
a stable code set: `invalid_argument`, `range_too_wide`,
`agent_unreachable`, `prometheus_error`, `internal`.

## How it works

The constants at `pkg/mcp/tools/bounds.go:46-57` are the v1 hardcoded
limits:

| Constant       | Value          | Purpose                                       |
|----------------|----------------|-----------------------------------------------|
| `mcpMaxRange`  | `30 * 24h`     | Maximum allowed `(end - start)`, inclusive    |
| `mcpMinStep`   | `1 * time.Second` | Floor for step resolution                  |
| `mcpMaxPoints` | `10000`        | Maximum total points = `(range / step)`        |

`validateTimeRange` (`pkg/mcp/tools/bounds.go:87-113`) returns nil on
accept; on rejection it returns a `*boundsError` with Code one of
`invalid_argument` or `range_too_wide`. The handler at every call site
wraps the boundsError as
`mcp.NewToolResultError(fmt.Sprintf("[%s] %s", be.Code, be.Message))`.

Checks performed:

1. `end.After(start)` — false → `invalid_argument:
   end_time must be after start_time`.
2. `range > mcpMaxRange` → `range_too_wide:
   max_range=30d (inclusive), requested=<dur>`.
3. `step < mcpMinStep` — silently raise to 1s (NOT an error). This
   guards against division by zero in the points budget.
4. `(range / step) > mcpMaxPoints` → `range_too_wide:
   max_points=10000, requested=<n> (range=<dur>, step=<step>)`.

`mcpMaxRange` is **inclusive** per Pitfall 8 — exactly 30 days is
accepted. The error message names the inclusivity explicitly so
off-by-one rejections don't surface mysteriously.

Promotion path: v1 hardcodes; D-17 says promote to `ThresholdsConfig`
in a 6.x amendment if real deployments hit the bounds.

## See also

- [[mcp-server]] — registers tools that depend on this validator
- [[mcp-tool-querytimeseries]] — primary consumer
- [[mcp-tool-analysis]] — three analyzers that also go through this
