---
id: mcp-tool-listagents
title: MCP tool — list_agents
type: api
audience: [developer]
status: experimental
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[mcp-server]]"
  - "[[mcp-bounds-protection]]"
  - "[[mcp-tool-healthcheck]]"
tags: [api, phase-1]
sources:
  - pkg/mcp/tools/agents.go:34-71
  - pkg/mcp/tools/agents.go:71-230
phase_introduced: 1
---

## What it is

`list_agents` is the MCP tool that returns the registered agent set
known to the MCP server (one row per discovered agent). The sibling
`get_agent_status` returns the same row shape for a single named agent.
A third tool, `compare_agents`, fans out across the registered set and
compares metrics between nodes.

## Why it matters

An LLM driving an MCP session frequently needs to discover the set of
addressable agents before it can call any per-node tool. This is the
discovery entry point — it abstracts away whether the MCP server is
running with static targets (`MCPConfig.Discovery.StaticTargets`) or
Prometheus service discovery (`MCPConfig.Discovery.PrometheusSD`). The
tool also includes per-agent `healthy` flags so the LLM can skip
known-unhealthy nodes when fanning out follow-up calls.

## How it works

Factory at `pkg/mcp/tools/agents.go:34-50`. The tool accepts no
required parameters; an optional `filter` lets the caller narrow by
namespace or label.

Handler `HandleListAgents` (`pkg/mcp/tools/agents.go:71-...`):

1. Call `deps.Registry.GetAllAgents()` to fetch the current discovered
   set.
2. Apply the optional filter.
3. Build a per-agent row: `node`, `address`, `healthy`,
   `last_seen`, plus tag/label metadata from the discovery source.
4. Marshal the slice as JSON via `mcp.NewToolResultText`.

Sibling `HandleGetAgentStatus` (`pkg/mcp/tools/agents.go:137-...`)
follows the same flow but for a single agent — `RequireString("node")`
narrows to one row.

`HandleCompareAgents` (`pkg/mcp/tools/agents.go:274-...`) is the
fan-out variant: it iterates the agent set, runs the same Prometheus
queries against each, and pivots the result into per-agent columns so
the LLM can diff per-metric values across nodes.

## See also

- [[mcp-server]] — registers this tool
- [[mcp-bounds-protection]] — shared error-code convention
- [[mcp-tool-healthcheck]] — agent-level health summary
