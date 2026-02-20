# loxilb-ebpf-agent MCP Service

This directory contains documentation for the Model Context Protocol (MCP) server integration within the `loxilb-ebpf-agent`.

## Overview

The MCP server provides a standardized interface for AI models (like Claude) to inspect, diagnose, and manage the `loxilb-ebpf-agent` and the workloads it monitors (vLLM, GPU). It exposes tools for metric retrieval, health checking, and root cause analysis.

## Build

The MCP server is integrated directly into the main `loxilb-agent` binary. Build the project using the standard Makefile:

```bash
# Build binary (outputs to ./loxilb-agent)
make build

# Build with debug logging enabled
make build DEBUG=1
```

## Running the MCP Server

The MCP server is disabled by default. You can enable it using command-line flags.

### 1. HTTP Transport (SSE)
Best for testing with `curl` or connecting to remote MCP clients.

```bash
sudo ./loxilb-agent \
  --enable-mcp-server \
  --mcp-transport=http \
  --mcp-addr=:8888 \
  --mcp-prometheus-url=http://localhost:9090
```

*   **Endpoint:** `http://localhost:8888/mcp`

### 2. Stdio Transport
Best for local integration with Claude Desktop App.

```bash
sudo ./loxilb-agent \
  --enable-mcp-server \
  --mcp-transport=stdio \
  --mcp-prometheus-url=http://localhost:9090
```

> **Note:** The agent typically requires `sudo` (root privileges) to load eBPF programs.

## Testing

### Manual Testing with HTTP (SSE)

1.  Start the agent in HTTP mode (see above).
2.  Use `curl` to verify the endpoint is active.

```bash
# Check if server accepts connection (MCP protocol handshake)
curl -v http://localhost:8888/mcp
```

*Note: The actual MCP protocol (JSON-RPC 2.0) requires a persistent connection (SSE), so simple curl requests might just hang or return headers, which confirms the port is open.*

### Unit Tests

Run the Go unit tests for the MCP package:

```bash
go test -v ./pkg/mcp/...
```

### End-to-End Test with Claude Desktop

To test with the **Claude Desktop App**:

1.  Edit your `~/Library/Application Support/Claude/claude_desktop_config.json` (macOS) or `%APPDATA%\Claude\claude_desktop_config.json` (Windows).
2.  Add the agent configuration:

```json
{
  "mcpServers": {
    "loxilb-agent": {
      "command": "/absolute/path/to/loxilb-agent",
      "args": [
        "--enable-mcp-server",
        "--mcp-transport=stdio",
        "--mcp-prometheus-url=http://localhost:9090",
        "--log-level=error" 
      ]
    }
  }
}
```

*   **Tip:** Set `--log-level=error` for stdio transport to prevent info logs from corrupting the JSON-RPC communication on stdout.

## Available Tools

The following tools are available to the LLM:

*   `get_current_metrics`: Fetch real-time GPU/network metrics.
*   `health_check`: Get a health score and routing recommendation.
*   `get_probe_config`: View active eBPF probe configuration.
*   `list_agents` / `get_agent_status`: Discovery and status across the cluster.
*   `query_timeseries`: Natural language or PromQL queries with stats.
*   `analyze_latency_breakdown`: Detailed latency analysis.
*   `detect_memory_leaks`: CUDA memory leak detection.
*   `diagnose_issue`: Root cause analysis for common symptoms.
