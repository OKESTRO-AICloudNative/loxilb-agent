# MCP Server Implementation Plan

**SDK**: `github.com/mark3labs/mcp-go` v0.43.2
**Transport**: StreamableHTTP (`:8888/mcp`) + stdio
**Architecture**: Centralized MCP server → discovers and queries distributed loxilb-agents
**Detailed TODO**: See [MCP_NEXT_IMPLEMENTATION_TODO.md](./MCP_NEXT_IMPLEMENTATION_TODO.md)

## Phase 1: Foundation (5 Tools) - COMPLETE

### Core Infrastructure
```
pkg/mcp/
├── server.go              # MCPServer: mcp-go server + transport setup
├── config.go              # MCP-specific configuration
├── discovery/
│   ├── registry.go        # AgentRegistry: agent tracking + health
│   ├── static.go          # Static config-based discovery
│   └── prometheus.go      # Prometheus targets API discovery
├── clients/
│   └── prometheus.go      # Prometheus query client (instant + range)
└── tools/
    ├── metrics.go         # get_current_metrics
    ├── health.go          # health_check
    ├── config_tool.go     # get_probe_config
    └── agents.go          # list_agents, get_agent_status
```

### Tools
| Tool | Purpose | Backend | Status |
|------|---------|---------|--------|
| `get_current_metrics` | Real-time metrics for node | Prometheus query API | Done |
| `health_check` | Comprehensive health status | Prometheus + registry | Done |
| `get_probe_config` | Current probe configuration | Agent REST API | Done |
| `list_agents` | List all discovered agents | Agent registry | Done |
| `get_agent_status` | Detailed status for one agent | Registry + Prometheus | Done |

### Integration
- [x] `--enable-mcp-server`, `--mcp-addr`, `--mcp-transport` flags in main.go
- [x] MCP config via `DefaultMCPConfig()` with CLI override
- [x] Graceful start/stop in agent lifecycle (10s shutdown timeout)
- [x] PromQL injection prevention (`escapePromQLLabel()`)
- [x] `http.ErrServerClosed` filtered on clean shutdown

---

## Phase 2: Analysis & Diagnosis (7 Tools) - NEXT

**Prerequisite**: Agent REST API analysis endpoints (`/api/v1/analyze/*`)

| Tool | Priority | New File |
|------|----------|----------|
| `query_timeseries` | HIGH | `tools/timeseries.go` |
| `analyze_latency_breakdown` | HIGH | `tools/analysis.go` |
| `detect_memory_leaks` | HIGH | `tools/analysis.go` |
| `analyze_gpu_utilization` | MEDIUM | `tools/analysis.go` |
| `diagnose_issue` | MEDIUM | `tools/diagnosis.go` |
| `compare_agents` | MEDIUM | `tools/agents.go` (extend) |
| `correlate_events` | LOW | `tools/diagnosis.go` |

New infrastructure: `clients/agent_api.go`, `nlp/query_parser.go`

## Phase 3: Troubleshooting & Reporting (4 Tools)

| Tool | Priority |
|------|----------|
| `get_troubleshooting_guide` | MEDIUM |
| `recommend_optimizations` | MEDIUM |
| `generate_performance_report` | LOW |
| `update_probe_config` | LOW |

## Phase 4: Alerts & Intelligence (3 Tools + ML)

| Tool | Priority |
|------|----------|
| `get_active_alerts` | MEDIUM |
| `get_alert_history` | LOW |
| Anomaly detection (ML) | LOW |
| NLP query parser | LOW |

New infrastructure: `clients/alertmanager.go`, `intelligence/anomaly_detector.go`, `middleware/auth.go`
