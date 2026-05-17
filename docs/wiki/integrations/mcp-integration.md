---
id: mcp-integration
title: MCP (Model Context Protocol) integration
type: concept
audience: [developer, integrator]
status: experimental
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[apis/mcp-server]]"
  - "[[apis/mcp-bounds-protection]]"
  - "[[apis/mcp-tool-getcurrentmetrics]]"
  - "[[apis/mcp-tool-healthcheck]]"
tags: [integration, phase-1]
sources:
  - pkg/mcp/server.go
  - pkg/mcp/server.go:33-105
  - pkg/mcp/server.go:107-179
  - pkg/mcp/server.go:181-243
  - docs/MCP/MCP_IMPLEMENTATION_PLAN.md
  - docs/MCP/README.md
phase_introduced: 1
---

## What it is

The MCP integration exposes the agent's metrics, configuration,
and analysis tooling to MCP-compatible AI clients (most notably
Claude). It is built on the `github.com/mark3labs/mcp-go` library
and registers 12 tools across two transports (`stdio` and `http`).
The HTTP transport listens on `:8888` by default and uses
`StreamableHTTPServer` for bidirectional streaming. The integration
is opt-in via `--enable-mcp-server` — disabled by default in the
standard DaemonSet config (`manifests/daemonset.yaml:67`).

The MCP integration is *read-only on the agent side*. AI clients
can query metrics, run analyses, and diagnose issues, but no MCP
tool mutates agent state.

## Why it matters

MCP is the canonical surface for AI-mediated agent inspection.
The 12 tools collapse multi-step operator workflows into a single
AI-callable invocation: instead of "open Grafana → find the GPU
panel → cross-reference the agent_errors_total chart → check
plugin health", an operator can ask Claude "is the agent healthy
right now?" and `health_check` returns the structured answer.

This integration is intentionally an *experimental* status flag.
The 12-tool surface is shipped, but the protocol itself is young
and the canonical tool taxonomy is still settling.

## How it works

### Server lifecycle (`pkg/mcp/server.go:33-105`)

`MCPServer` wraps the mcp-go `server.MCPServer` with agent-specific
configuration. `NewMCPServer(cfg)` constructs the server, sets up
the Prometheus client (`clients.NewPrometheusClient`), wires
either static or Prometheus-based service discovery, registers
the health checker, builds the agent registry, and registers all
12 tools.

### Tool registration (`pkg/mcp/server.go:107-179`)

`registerTools()` registers the 12 MCP tools in two phases:

**Phase 1 tools** (lines 108-136):

1. `get_current_metrics` — current metrics catalog (see
   `[[apis/mcp-tool-getcurrentmetrics]]`)
2. `health_check` — per-agent health summary (see
   `[[apis/mcp-tool-healthcheck]]`)
3. `get_probe_config` — effective probe configuration (see
   `[[apis/mcp-tool-getprobeconfig]]`)
4. `list_agents` — discover agents (see
   `[[apis/mcp-tool-listagents]]`)
5. `get_agent_status` — per-agent status

**Phase 2 tools** (lines 138-178):

6. `query_timeseries` — range query with bounds protection (see
   `[[apis/mcp-tool-querytimeseries]]` + `[[apis/mcp-bounds-protection]]`)
7. `analyze_latency_breakdown` — see `[[apis/mcp-tool-analysis]]`
8. `analyze_gpu_utilization`
9. `detect_memory_leaks`
10. `diagnose_issue` — see `[[apis/mcp-tool-diagnosis]]`
11. `correlate_events`
12. `compare_agents`

### Transport (`pkg/mcp/server.go:181-243`)

`Start(ctx)` dispatches by transport:

- `stdio` — `server.ServeStdio(s.mcpServer)` in a goroutine. Used
  for direct CLI invocations by Claude Desktop.
- `http` — `server.NewStreamableHTTPServer(s.mcpServer)` bound to
  `s.config.BindAddr` (default `:8888`).

`Stop()` performs an ordered shutdown (Phase 6 PROD-06 D-18
idempotent shutdown): cancel the registry context, then call
`Shutdown(10s)` on the HTTP server. The idempotency is important —
both the errgroup worker and the deferred cleanup may call
`Stop()` and the second call must be a no-op.

### Bounds protection

Phase 6 D-17/D-20 added bounds protection to time-range queries.
The `[[apis/mcp-bounds-protection]]` validator caps query span,
step count, and series cardinality to prevent an AI client from
inadvertently DOSing Prometheus. This is the security-relevant
component of the integration.

### Design references

- `docs/MCP/MCP_IMPLEMENTATION_PLAN.md` — original implementation
  plan covering tool taxonomy and transport tradeoffs.
- `docs/MCP/README.md` — operator-side quick-start.

## See also

- [[apis/mcp-server]] — the API surface deep-dive
- [[apis/mcp-bounds-protection]] — Phase 6 time-range validator
- [[apis/mcp-tool-getcurrentmetrics]] — metric catalog tool
- [[apis/mcp-tool-healthcheck]] — health summary tool
