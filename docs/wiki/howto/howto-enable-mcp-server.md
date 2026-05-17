---
id: howto-enable-mcp-server
title: How to enable the MCP server
type: howto
audience: [user, developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[mcp-server]]"
  - "[[integrations/mcp-integration]]"
  - "[[mcp-bounds-protection]]"
  - "[[mcp-tool-getcurrentmetrics]]"
  - "[[mcp-tool-querytimeseries]]"
tags: [concept, phase-6]
sources:
  - main.go:107-110
  - manifests/configmap.yaml:57-61
phase_introduced: 6
---

## What you will do

Turn on the agent's embedded Model Context Protocol (MCP) server so an
MCP client (e.g., Claude Desktop, a custom MCP client, or another agent
acting as orchestrator) can issue read-only tools against the running
agent — `get_current_metrics`, `health_check`, `query_timeseries`, and
the other Phase 6 PROD-06 tools.

## Prerequisites

- The agent is running. See `[[howto-install-baremetal]]` or
  `[[howto-deploy-daemonset]]`.
- An MCP-capable client. Claude Desktop reads MCP servers from its
  configuration; other clients connect over the chosen transport.
- Decide on a transport ahead of time:
  - `stdio` — child-process pattern (the client spawns the agent and
    speaks JSON-RPC over its stdin/stdout). Rarely used in production
    but convenient for local development.
  - `http` — long-running HTTP server on the agent's `MCPAddr` (default
    `:8888`). This is the operational default.
  - The transport surface lives at `[[integrations/mcp-integration]]`.

## Steps

1. **Pick a transport + bind address.** Flags at `main.go:107-110`:

   - `--enable-mcp-server` (bool, default `false`).
   - `--mcp-addr` (string, default `:8888`).
   - `--mcp-transport` (string, default `http`; valid `http` or
     `stdio`).
   - `--mcp-prometheus-url` (string, default
     `http://localhost:9090`) — the URL the MCP server queries for
     time-series data.

   YAML equivalents at `manifests/configmap.yaml:57-61`.

2. **Enable via CLI.** Most common operational form:

   ```bash
   sudo /usr/local/bin/loxilb-agent \
     --enable-mcp-server \
     --mcp-transport=http \
     --mcp-addr=:8888 \
     --mcp-prometheus-url=http://localhost:9090
   ```

3. **Enable via YAML for a persistent deployment.** In `config.yaml`:

   ```yaml
   enable_mcp_server: true
   mcp_addr: ":8888"
   mcp_prometheus_url: "http://localhost:9090"
   mcp_transport: http
   ```

   Then restart the agent (the MCP enable + transport keys are not in
   the SIGHUP allow-list — see `[[howto-reload-config-sighup]]`).

4. **Confirm the MCP server is up.** Watch the log for the MCP
   server registration line and the listening-address banner.
   On a Kubernetes deployment, ensure the MCP port (`8888`) is
   exposed in the container — the DaemonSet manifest at
   `manifests/daemonset.yaml:78-81` opens it by default.

5. **Connect a client (Claude Desktop, http example).** Add to your
   client's MCP config:

   ```json
   {
     "mcpServers": {
       "loxilb-ebpf-agent": {
         "transport": "http",
         "url": "http://<agent-host>:8888"
       }
     }
   }
   ```

   On the client, the 12 tools described at `[[mcp-server]]` appear in
   the tool list once the connection completes. The Phase 6 D-17/D-20
   bounds protection at `[[mcp-bounds-protection]]` rejects
   pathological time-range queries.

## Verification

- `curl -fsS http://<agent-host>:8888/health || true` returns a
  non-error response after the transport comes up (HTTP transport
  exposes a JSON-RPC endpoint).
- An MCP client lists the 12 tools (`get_current_metrics`,
  `health_check`, `get_probe_config`, `list_agents`,
  `query_timeseries`, the analysis trio, the diagnosis pair, etc.).
- `get_current_metrics` returns the current metric catalog (see
  `[[mcp-tool-getcurrentmetrics]]`).
- `query_timeseries` with a small time range succeeds; a pathological
  range (too wide) is rejected with the bounds error
  (`[[mcp-bounds-protection]]`).

## See also

- [[mcp-server]] — the 12-tool MCP server overview (Phase 6 PROD-06)
- [[integrations/mcp-integration]] — full integration surface (stdio + http transports)
- [[mcp-bounds-protection]] — Phase 6 D-17/D-20 time-range validator
- [[mcp-tool-getcurrentmetrics]] — the canonical "list metrics" tool
- [[mcp-tool-querytimeseries]] — the bounds-protected range-query tool
