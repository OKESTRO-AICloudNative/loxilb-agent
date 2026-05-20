
import os

content = r"""# MCP Server: Next Implementation TODO

**Status**: Phase 1 & 2 Complete | Phase 3-4 Pending
**Last Updated**: 2026-02-12
**Reference**: [AI_WORKLOAD_MCP_SERVER_DESIGN.md](./AI_WORKLOAD_MCP_SERVER_DESIGN.md)

---

## Phase 1 Completion Summary

### Implemented (5 tools, ~1,500 LOC)

| Tool | File | Status |
|------|------|--------|
| `get_current_metrics` | `pkg/mcp/tools/metrics.go` | Done |
| `health_check` | `pkg/mcp/tools/health.go` | Done |
| `get_probe_config` | `pkg/mcp/tools/config_tool.go` | Done |
| `list_agents` | `pkg/mcp/tools/agents.go` | Done |
| `get_agent_status` | `pkg/mcp/tools/agents.go` | Done |

### Infrastructure Delivered (Phase 1)

| Component | File | Description |
|-----------|------|-------------|
| MCP Server Core | `pkg/mcp/server.go` | mcp-go SDK integration, StreamableHTTP + stdio transport |
| Configuration | `pkg/mcp/config.go` | MCPConfig, discovery config, health check config |
| Agent Registry | `pkg/mcp/discovery/registry.go` | RWMutex-protected registry with background health checks |
| Static Discovery | `pkg/mcp/discovery/static.go` | YAML-based agent endpoint configuration |
| Prometheus SD | `pkg/mcp/discovery/prometheus.go` | /api/v1/targets auto-discovery |
| Prometheus Client | `pkg/mcp/clients/prometheus.go` | Instant + range query client |
| CLI Integration | `main.go` | `--enable-mcp-server`, `--mcp-addr`, `--mcp-transport` flags |

---

## Phase 2 Completion Summary

### Implemented (7 tools + NLP)

| Tool | File | Status |
|------|------|--------|
| `query_timeseries` | `pkg/mcp/tools/timeseries.go` | Done |
| `analyze_latency_breakdown` | `pkg/mcp/tools/analysis.go` | Done |
| `analyze_gpu_utilization` | `pkg/mcp/tools/analysis.go` | Done |
| `detect_memory_leaks` | `pkg/mcp/tools/analysis.go` | Done |
| `diagnose_issue` | `pkg/mcp/tools/diagnosis.go` | Done |
| `correlate_events` | `pkg/mcp/tools/diagnosis.go` | Done |
| `compare_agents` | `pkg/mcp/tools/agents.go` | Done |

### Infrastructure Delivered (Phase 2)

| Component | File | Description |
|-----------|------|-------------|
| Agent API Client | `pkg/mcp/clients/agent_api.go` | HTTP client for agent REST API analysis endpoints |
| NLP Query Parser | `pkg/mcp/nlp/query_parser.go` | Natural language → PromQL translation engine |
| Analysis Logic | `pkg/mcp/tools/analysis.go` | Bottleneck detection, GPU utilization analysis |
| Diagnosis Logic | `pkg/mcp/tools/diagnosis.go` | Root cause analysis engine |
| Timeseries Query Wrapper | `pkg/mcp/tools/timeseries.go` | Wraps Prometheus range queries with NLP support |
| Unit Tests | `pkg/mcp/tools/*_test.go` | Comprehensive test coverage for tools and NLP |

### Production Hardening Applied (Phase 2)

- **Input Validation**: Strict validation for time ranges, PIDs, and node identifiers.
- **Error Handling**: Graceful degradation when agent API is unavailable (fallback to Prometheus).
- **Timeouts**: Added configurable timeouts for long-running analysis queries.
- **Concurrency**: Parallel execution for `compare_agents` to improved performance.
- **NLP Resilience**: Robust parsing for various natural language query formats.

---

## Phase 3: Troubleshooting & Reporting (4 Tools)

**Priority**: MEDIUM - Operational convenience
**Dependencies**: Phase 2 analysis tools (troubleshooting guides reference analysis results)

### Tool 3.1: `get_troubleshooting_guide`

**File**: `pkg/mcp/tools/troubleshooting.go`
**Priority**: MEDIUM

**Scope**:
- Input: `issue_type` (enum: high_p99_latency, memory_leak, gpu_underutilization, network_bottleneck, request_failures, tail_latency), `node` (optional for contextualized steps)
- Returns: step-by-step diagnostic guide with commands, thresholds, interpretations, remediation actions

**Implementation Notes**:
- Static knowledge base of troubleshooting procedures (embed as Go structs or YAML)
- If `node` provided, contextualizes commands with actual agent address/port
- Each step includes: title, commands, expected output, interpretation, threshold
- Cross-references MCP tools (e.g., "Run `analyze_latency_breakdown` for detailed analysis")

### Tool 3.2: `recommend_optimizations`

**File**: `pkg/mcp/tools/troubleshooting.go` (same file)
**Priority**: MEDIUM

**Scope**:
- Input: `node`, `optimization_goals` (array: latency, throughput, cost, gpu_utilization), `time_range`
- Queries current metrics, analyzes against known optimization patterns
- Returns: ranked recommendations with expected impact, implementation effort, config changes

**Implementation Notes**:
- Rule-based recommendation engine (not ML in Phase 3)
- Optimization rules: batch_timeout thresholds, CUDA stream counts, memory limits
- Each recommendation includes: current config, recommended config, expected impact, rollback plan
- Ranks by expected impact descending

### Tool 3.3: `generate_performance_report`

**File**: `pkg/mcp/tools/reporting.go`
**Priority**: LOW

**Scope**:
- Input: `node`, `start_time`, `end_time`, `format` (json/markdown), `sections` (array)
- Generates comprehensive performance report combining multiple metric queries
- Sections: executive_summary, latency_analysis, gpu_utilization, memory_analysis, network_health, incidents, recommendations

**Implementation Notes**:
- Markdown generation with section templates
- Queries Prometheus for each section's data
- Executive summary: aggregate health score, total requests, avg throughput, P99 latency, active incidents
- Can reuse Phase 2 analysis tool results internally

### Tool 3.4: `update_probe_config`

**File**: `pkg/mcp/tools/config_tool.go` (extend existing)
**Priority**: LOW (requires agent-side config update API)

**Scope**:
- Input: `node`, `probe_type` (common/vllm/cuda), `config_updates` (object), `validate_before_apply` (bool)
- Sends PATCH to agent `/api/v1/config` endpoint
- Validates config schema before applying
- Returns: applied changes, validation result, rollback info

**Implementation Notes**:
- **Security**: This is a write operation - needs confirmation/validation
- Config schema validation before sending to agent
- Agent REST endpoint required: `PATCH /api/v1/config`
- Store previous config for rollback capability

---

## Phase 4: Alerts & Intelligence (3 Tools + ML)

**Priority**: LOW - Advanced features
**Dependencies**: AlertManager deployment, ML model training pipeline

### Tool 4.1: `get_active_alerts`

**File**: `pkg/mcp/tools/alerts.go`
**Priority**: MEDIUM (useful even without ML features)

**Scope**:
- Input: `node` (optional), `severity` (critical/warning/info)
- Queries AlertManager API: `GET {alertmanager_url}/api/v2/alerts`
- Returns: alerts with context (likely cause, affected requests, recommended action)

**New Client Required**:
```
pkg/mcp/clients/alertmanager.go  # AlertManager v2 API client
```

**Implementation Notes**:
- AlertManager URL configurable in MCPConfig
- Filter by labels: `node`, `severity`, `alertname`
- Enrich alerts with context from Prometheus metrics (current value vs threshold)
- Group by severity for summary

### Tool 4.2: `get_alert_history`

**File**: `pkg/mcp/tools/alerts.go` (same file)
**Priority**: LOW

**Scope**:
- Input: `node`, `alert_name` (optional), `time_range`
- Queries Prometheus `ALERTS` metric for historical alert firing data
- Returns: alert timeline, frequency, duration stats, trend analysis

### Tool 4.3: Anomaly Detection (ML-based)

**File**: `pkg/mcp/intelligence/anomaly_detector.go`
**Priority**: LOW (requires ML infrastructure)

**Scope**:
- LSTM-based anomaly detection on timeseries data
- Triggered automatically or via tool call
- Returns: anomaly score, deviation, affected metric, temporal context

**Implementation Notes**:
- Requires Go ML inference (ONNX Runtime or TorchScript via CGO)
- Model training pipeline: separate from agent (offline)
- Feature extraction: sliding window statistics on Prometheus data
- Threshold: configurable anomaly score cutoff
- **Consider**: Start with statistical anomaly detection (z-score, IQR) before ML

### Tool 4.4: NLP Query Parser (Advanced)

**File**: `pkg/mcp/intelligence/nlp_query.go`
**Priority**: LOW

**Scope**:
- Advanced Natural language → PromQL translation (LLM-based or more complex grammar)
- Builds upon Phase 2 regex/keyword parser

---

## Infrastructure TODO (Cross-Phase)

### Security & Authentication

| Task | Priority | Phase |
|------|----------|-------|
| API key authentication (`X-MCP-API-Key` header) | HIGH | 3 |
| CORS configuration for Claude Desktop / Grafana origins | MEDIUM | 3 |
| Rate limiting (requests per minute + burst) | MEDIUM | 3 |
| TLS support for MCP HTTP transport | LOW | 3 |

**Implementation**: Add middleware to `server.go` HTTP handler.

### Caching Layer

| Task | Priority | Phase |
|------|----------|-------|
| Agent registry cache with TTL (already has health check interval) | DONE | 1 |
| Prometheus query result cache (30s TTL) | MEDIUM | 3 |
| Analysis result cache (for expensive agent REST queries) | MEDIUM | 3 |

**Implementation**: In-memory cache with `sync.Map` or `map` + `RWMutex` + TTL expiry goroutine.

### Testing

| Task | Priority | Phase | Status |
|------|----------|-------|--------|
| Unit tests for all Phase 1 tools (metrics, health, agents) | HIGH | Done | Passed |
| Unit tests for Phase 2 tools (analysis, diagnosis, timeseries) | HIGH | Done | Passed |
| Integration test: MCP server start/stop lifecycle | HIGH | Done | Passed |
| Unit tests for NLP Parser | HIGH | Done | Passed |
| E2E test: Claude Desktop → MCP server → Prometheus | LOW | 3 | Pending |

### Observability

| Task | Priority | Phase |
|------|----------|-------|
| Prometheus metrics for MCP server itself (request count, latency, errors) | MEDIUM | 3 |
| Structured logging with request ID correlation | MEDIUM | 3 |
| Health endpoint for MCP server (`/health`) | HIGH | 3 |

### Configuration Enhancements

| Task | Priority | Phase |
|------|----------|-------|
| YAML config support for MCP section (currently CLI flags only) | MEDIUM | 3 |
| AlertManager URL in config | MEDIUM | 4 |
| Intelligence feature flags in config | LOW | 4 |
| Dynamic config reload (SIGHUP) | LOW | 3 |

---

## Current File Tree (Phase 2 Complete)

```
pkg/mcp/
├── config.go                      # MCPConfig, AgentDiscoveryConfig, HealthCheckConfig
├── server.go                      # MCPServer lifecycle, tool registration, transport
├── clients/
│   ├── prometheus.go              # PrometheusClient: instant + range queries
│   └── agent_api.go               # AgentAPIClient: analysis endpoints
├── discovery/
│   ├── registry.go                # AgentRegistry
│   ├── static.go                  # StaticServiceDiscovery
│   └── prometheus.go              # PrometheusServiceDiscovery
├── nlp/
│   └── query_parser.go            # NLP to PromQL parser
└── tools/
    ├── metrics.go                 # get_current_metrics
    ├── health.go                  # health_check
    ├── config_tool.go             # get_probe_config
    ├── agents.go                  # list_agents, get_agent_status, compare_agents
    ├── timeseries.go              # query_timeseries
    ├── analysis.go                # analyze_latency, analyze_gpu, detect_memory_leaks
    ├── diagnosis.go               # diagnose_issue, correlate_events
    └── tools_test.go              # Unit tests
```

## Target File Tree (All Phases Complete)

```
pkg/mcp/
├── config.go
├── server.go
├── middleware/
│   ├── auth.go                     # API key authentication
│   ├── ratelimit.go                # Rate limiting
│   └── cors.go                     # CORS headers
├── clients/
│   ├── prometheus.go
│   ├── agent_api.go
│   └── alertmanager.go             # Phase 4
├── discovery/
│   ├── registry.go
│   ├── static.go
│   └── prometheus.go
├── nlp/
│   └── query_parser.go
├── intelligence/
│   ├── anomaly_detector.go         # Phase 4 (ML)
│   └── recommender.go              # Phase 3 (rule-based)
└── tools/
    ├── metrics.go
    ├── health.go
    ├── config_tool.go
    ├── agents.go
    ├── timeseries.go
    ├── analysis.go
    ├── diagnosis.go
    ├── troubleshooting.go          # Phase 3
    ├── reporting.go                # Phase 3
    └── alerts.go                   # Phase 4
```
"""

with open("docs/MCP/MCP_NEXT_IMPLEMENTATION_TODO.md", "w") as f:
    f.write(content)

print("File updated successfully")
