---
id: mcp-tool-healthcheck
title: MCP tool — health_check
type: api
audience: [developer]
status: experimental
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[mcp-server]]"
  - "[[mcp-bounds-protection]]"
  - "[[healthz-endpoint]]"
tags: [api, phase-1]
sources:
  - pkg/mcp/tools/health.go:31-63
  - pkg/mcp/tools/health.go:63-311
phase_introduced: 1
---

## What it is

`health_check` is the MCP tool that returns a structured health summary
for one agent or, when `node` is omitted, every registered agent in the
MCP server's registry. The factory `NewHealthCheckTool` declares the
parameter schema; `HandleHealthCheck` queries the registry for agent
health state and folds in Prometheus probe data for each target.

## Why it matters

An MCP client (LLM, IDE plugin, automation script) frequently wants a
one-call "are my agents healthy?" answer that does NOT require knowing
each `/healthz` URL or each agent's Prometheus instance label. This
tool resolves the agent set through service discovery (configured at
the MCP server level — static or Prometheus-SD) and produces a
structured JSON view; the LLM can then make follow-up tool calls
against unhealthy nodes.

## How it works

Factory at `pkg/mcp/tools/health.go:31-63`. The single optional
`node` parameter narrows the scope to one agent; omitting it returns
all registered agents.

Handler (`pkg/mcp/tools/health.go:63-...`) responsibilities:

1. Look up the agent set: a single agent via
   `deps.Registry.GetAgent(node)`, or `deps.Registry.GetAllAgents()`
   for the all-agents case.
2. For each agent: read the registry-cached health status (HTTP probe
   plus configured `UnhealthyThreshold` from `MCPConfig.HealthCheck`),
   pair it with the most recent Prometheus probe of agent
   self-metrics (`agent_uptime_seconds`, `agent_errors_total`).
3. Aggregate per-agent results into a JSON envelope, including a
   top-level summary count of healthy vs unhealthy nodes.

Errors are non-fatal per-agent: when a single agent's Prometheus query
fails, the response still includes the registry-cached status with an
`error` field for that node.

Returns `mcp.NewToolResultText(<json>)` on success;
`mcp.NewToolResultError` with a stable code prefix on parameter or
registry failure.

## See also

- [[mcp-server]] — registers this tool
- [[mcp-bounds-protection]] — shared error-code convention
- [[healthz-endpoint]] — the agent-side liveness endpoint
