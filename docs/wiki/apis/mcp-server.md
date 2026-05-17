---
id: mcp-server
title: MCP server
type: api
audience: [developer]
status: experimental
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[mcp-tool-getcurrentmetrics]]"
  - "[[mcp-tool-healthcheck]]"
  - "[[mcp-tool-getprobeconfig]]"
  - "[[mcp-tool-listagents]]"
  - "[[mcp-tool-querytimeseries]]"
  - "[[mcp-tool-analysis]]"
  - "[[mcp-tool-diagnosis]]"
  - "[[mcp-bounds-protection]]"
  - "[[integrations/mcp-integration]]"
tags: [api, phase-6]
sources:
  - pkg/mcp/server.go:44-179
  - pkg/mcp/server.go:181-243
phase_introduced: 1
---

## What it is

`MCPServer` is the agent's Model Context Protocol (MCP) endpoint —
opt-in via `--enable-mcp-server` and bound by default to `:8888`. It
wraps the `mark3labs/mcp-go` server with twelve registered tools that
let an MCP client (Claude, IDE plugins, automation scripts) query the
agent's metrics, diagnose issues, and correlate across multiple agent
nodes. Transport is selectable per `--mcp-transport`: `http`
(StreamableHTTP, default) or `stdio`.

## Why it matters

MCP exposes the agent's observability surface to LLM-driven workflows.
Rather than a human operator manually chaining curl calls and
Prometheus queries, an MCP client receives structured, validated tool
results and can compose them across nodes. Phase 6 PROD-06 added
explicit, idempotent registry shutdown so the server unwinds cleanly
when the agent receives SIGTERM — previously the `refreshAgents`
goroutine could outlive the parent context.

## How it works

`NewMCPServer` (`pkg/mcp/server.go:45-105`) constructs the underlying
`mcp-go` server, the Prometheus client, the service-discovery layer
(static or Prometheus-SD), and the agent registry, then calls
`registerTools` (`pkg/mcp/server.go:107-179`) which registers all 12
tools through `mcpServer.AddTool(...)`. Tool implementations and their
factories live in `pkg/mcp/tools/`:

| Tool                            | Factory                              | Handler                              |
|---------------------------------|--------------------------------------|--------------------------------------|
| `get_current_metrics`           | `NewGetCurrentMetricsTool`           | `HandleGetCurrentMetrics`            |
| `health_check`                  | `NewHealthCheckTool`                 | `HandleHealthCheck`                  |
| `get_probe_config`              | `NewGetProbeConfigTool`              | `HandleGetProbeConfig`               |
| `list_agents`                   | `NewListAgentsTool`                  | `HandleListAgents`                   |
| `get_agent_status`              | `NewGetAgentStatusTool`              | `HandleGetAgentStatus`               |
| `query_timeseries`              | `NewQueryTimeseriesTool`             | `HandleQueryTimeseries`              |
| `analyze_latency_breakdown`     | `NewAnalyzeLatencyBreakdownTool`     | `HandleAnalyzeLatencyBreakdown`      |
| `analyze_gpu_utilization`       | `NewAnalyzeGPUUtilizationTool`       | `HandleAnalyzeGPUUtilization`        |
| `detect_memory_leaks`           | `NewDetectMemoryLeaksTool`           | `HandleDetectMemoryLeaks`            |
| `diagnose_issue`                | `NewDiagnoseIssueTool`               | `HandleDiagnoseIssue`                |
| `correlate_events`              | `NewCorrelateEventsTool`             | `HandleCorrelateEvents`              |
| `compare_agents`                | `NewCompareAgentsTool`               | `HandleCompareAgents`                |

`Start` (`pkg/mcp/server.go:182-214`) launches the registry refresher,
then either serves stdio (one goroutine on `server.ServeStdio`) or
StreamableHTTP (one goroutine on `httpServer.Start`). `Stop`
(`pkg/mcp/server.go:225-243`) is idempotent per Phase 6 D-18 + Pitfall
7: it sets `cancelFn = nil` after first call so a second call is a safe
no-op. The agent registry has no explicit `Stop()` — its `refreshAgents`
loop exits when the parent context is cancelled by `s.cancelFn()`.

## See also

- [[mcp-tool-getcurrentmetrics]] — Phase 1 metrics tool
- [[mcp-tool-healthcheck]] — Phase 1 health tool
- [[mcp-tool-getprobeconfig]] — Phase 1 config tool
- [[mcp-tool-listagents]] — Phase 1 inventory tool
- [[mcp-tool-querytimeseries]] — Phase 2 timeseries query
- [[mcp-tool-analysis]] — Phase 2 latency/util/leak analysis tools
- [[mcp-tool-diagnosis]] — Phase 2 diagnose + correlate tools
- [[mcp-bounds-protection]] — shared time-range validator
- [[integrations/mcp-integration]] — client integration story
