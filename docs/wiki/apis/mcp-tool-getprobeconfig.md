---
id: mcp-tool-getprobeconfig
title: MCP tool — get_probe_config
type: api
audience: [developer]
status: experimental
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[mcp-server]]"
  - "[[mcp-bounds-protection]]"
  - "[[architecture/options-config-loading]]"
tags: [api, phase-1]
sources:
  - pkg/mcp/tools/config_tool.go:36-67
  - pkg/mcp/tools/config_tool.go:67-133
phase_introduced: 1
---

## What it is

`get_probe_config` is the MCP tool that returns the current
probe-configuration state for a target agent — which probes are
enabled, their categories, and the effective threshold values currently
in `options.Cfg()`. The factory `NewGetProbeConfigTool` declares the
schema; `HandleGetProbeConfig` resolves the agent and returns the
state.

## Why it matters

An MCP client diagnosing a "metric is missing" symptom often needs to
ask "is that probe enabled on the agent reporting this gap?" Rather
than pivoting between Helm values, configmaps, and CLI flags, the LLM
calls this tool and receives the effective configuration after CLI > env
> YAML > default merge — i.e., the same view as the startup
effective-configuration banner.

## How it works

Factory at `pkg/mcp/tools/config_tool.go:36-67`. The single required
`node` parameter selects the target agent.

Handler (`pkg/mcp/tools/config_tool.go:67-...`):

1. Resolve the target agent through `deps.Registry.GetAgent(node)`.
2. Fetch the probe configuration: which probes are enabled
   (`Probes.Scheduler.Enabled`, `Probes.Memory.Enabled`,
   `Probes.Thermal.Enabled`, `Probes.Network.Enabled`), the per-CLI
   knobs (`EnableCommonProbe`, `ProbeCategories`), and the resolved
   threshold values from `Thresholds`.
3. Return the structured snapshot via `mcp.NewToolResultText(<json>)`.

`ConfigToolDeps` is constructed via the `NewConfigToolDeps(registry)`
helper, which encapsulates the lazy lookup against the registered
agents without exposing internal types to the rest of the package.

Errors: missing `node` returns `mcp.NewToolResultError` with the
`invalid_argument` code prefix; missing agent returns `agent_unreachable`.

## See also

- [[mcp-server]] — registers this tool
- [[mcp-bounds-protection]] — shared error-code convention
- [[architecture/options-config-loading]] — schema being reported
