# MCP Server: Next Implementation TODO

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

### Infrastructure Delivered

| Component | File | Description |
|-----------|------|-------------|
| MCP Server Core | `pkg/mcp/server.go` | mcp-go SDK integration, StreamableHTTP + stdio transport |
| Configuration | `pkg/mcp/config.go` | MCPConfig, discovery config, health check config |
| Agent Registry | `pkg/mcp/discovery/registry.go` | RWMutex-protected registry with background health checks |
| Static Discovery | `pkg/mcp/discovery/static.go` | YAML-based agent endpoint configuration |
| Prometheus SD | `pkg/mcp/discovery/prometheus.go` | /api/v1/targets auto-discovery |
| Prometheus Client | `pkg/mcp/clients/prometheus.go` | Instant + range query client |
| CLI Integration | `main.go` | `--enable-mcp-server`, `--mcp-addr`, `--mcp-transport` flags |

### Production Hardening Applied

- PromQL injection prevention via `escapePromQLLabel()` (exact match `=` instead of regex `=~`)
- HTTP server graceful shutdown with 10s timeout
- `http.ErrServerClosed` filtered from error logs on clean shutdown
- Shared `http.Client` in config tool (no per-request allocation)
- `io.LimitReader` (1MB cap) on agent config endpoint responses
- `url.QueryEscape` for query parameters
- Zero-value config panic prevention (`DefaultMCPConfig()`)

---

## Phase 2: Analysis & Diagnosis (7 Tools)

**Priority**: HIGH - Core production debugging capability
**Estimated Files**: 5 new files + 2 new client files
**Dependencies**: Agent REST API endpoints (see Prerequisites below)

### Phase 2 Prerequisites

Before implementing Phase 2 tools, the agent needs REST API analysis endpoints. These are queried by the MCP tools to perform deeper analysis beyond what Prometheus provides.

**Required Agent REST Endpoints** (add to `pkg/gpumon/` HTTP handler):

| Endpoint | Purpose | Used By |
|----------|---------|---------|
| `GET /api/v1/analyze/latency?pid=<PID>&time_range=<RANGE>` | Per-layer latency breakdown | `analyze_latency_breakdown` |
| `GET /api/v1/analyze/gpu?pid=<PID>&device_id=<ID>` | GPU idle period + kernel stats | `analyze_gpu_utilization` |
| `GET /api/v1/analyze/memory?pid=<PID>&threshold_mb=<N>` | CUDA alloc/free imbalance | `detect_memory_leaks` |
| `GET /api/v1/events?pid=<PID>&request_id=<HEX>` | Ring buffer event correlation | `correlate_events` |

**Required Client** (new file):

```
pkg/mcp/clients/agent_api.go   # HTTP client for agent REST API analysis endpoints
```

- `AgentAPIClient` struct with shared `*http.Client`
- Methods: `AnalyzeLatency()`, `AnalyzeGPU()`, `DetectMemoryLeaks()`, `GetEvents()`
- Target: `http://{agent.Address}/api/v1/...`
- Timeout: 30s (analysis queries can be slow)
- Response size limit: 5MB

---

### Tool 2.1: `query_timeseries`

**File**: `pkg/mcp/tools/timeseries.go`
**Priority**: HIGH (enhances existing `get_current_metrics` with historical queries)

**Scope**:
- Input: `query` (PromQL or natural language), `start_time`, `end_time`, `step`
- Natural language → PromQL translation via keyword mapping (not ML)
- Prometheus range query with configurable step resolution
- Returns structured timeseries data with optional summary statistics

**Implementation Notes**:
- Reuse `clients.PrometheusClient.QueryRange()`
- NLP translation: build keyword→PromQL map (e.g., "latency" → `loxilb_agent_inference_latency_p99_ms`)
- Support ISO 8601 and relative time formats (`-1h`, `-24h`, `now`)
- Compute summary stats: min, max, avg, stddev from timeseries result

**Input Schema**:
```json
{
  "query": "string (PromQL or natural language)",
  "start_time": "string (ISO 8601 or relative: '-1h')",
  "end_time": "string (default: 'now')",
  "step": "string (default: '15s')",
  "node": "string (optional node filter)"
}
```

---

### Tool 2.2: `analyze_latency_breakdown`

**File**: `pkg/mcp/tools/analysis.go`
**Priority**: HIGH (most requested for production debugging per design doc)

**Scope**:
- Input: `node`, `pid` (optional), `time_range`, `percentile`
- Queries agent REST endpoint `/api/v1/analyze/latency`
- Returns per-layer breakdown: network_ingress → framework_queue → batch_formation → prefill → decode → cuda_kernel → network_egress
- Identifies bottleneck phase and provides remediation recommendations

**Implementation Notes**:
- Requires `clients/agent_api.go` client
- Bottleneck detection: phase with highest percentage AND above threshold
- Recommendations: static mapping of bottleneck phase → remediation steps
- Falls back to Prometheus-only analysis if agent REST API unavailable

**Input Schema**:
```json
{
  "node": "string (required)",
  "pid": "integer (optional, for PID-specific breakdown)",
  "time_range": "string (default: '15m')",
  "percentile": "number (50, 95, 99; default: 99)"
}
```

---

### Tool 2.3: `analyze_gpu_utilization`

**File**: `pkg/mcp/tools/analysis.go` (same file as 2.2)
**Priority**: MEDIUM

**Scope**:
- Input: `node`, `pid`, `device_id`, `time_range`
- Queries agent REST endpoint `/api/v1/analyze/gpu`
- Returns: utilization stats, kernel statistics, idle period analysis, optimization opportunities

**Implementation Notes**:
- Can partially work with Prometheus-only data (utilization trends)
- Full idle analysis requires agent REST API (eBPF ring buffer events)
- Optimization recommendations: batch size, CUDA streams, memory management

---

### Tool 2.4: `detect_memory_leaks`

**File**: `pkg/mcp/tools/analysis.go` (same file)
**Priority**: HIGH (critical for identifying CUDA memory issues)

**Scope**:
- Input: `node`, `pid`, `time_range`, `threshold_mb`
- Queries agent REST endpoint `/api/v1/analyze/memory`
- Returns: leak detected (bool), severity, net leak MB, leak rate, leaked allocations list
- Correlation: suspected root cause with confidence score

**Implementation Notes**:
- Can detect trends via Prometheus `loxilb_agent_gpu_memory_used_bytes` (growth over time)
- Detailed allocation tracking requires agent REST API (eBPF CUDA alloc/free maps)
- Prometheus-only fallback: compute memory growth rate via `rate()` or `deriv()`

---

### Tool 2.5: `diagnose_issue`

**File**: `pkg/mcp/tools/diagnosis.go`
**Priority**: MEDIUM

**Scope**:
- Input: `node`, `pid`, `symptom` (enum: high_latency, memory_leak, low_throughput, gpu_underutilization, connection_errors, request_failures), `time_range`
- Root cause analysis engine combining multiple data sources
- Returns: root cause, confidence, evidence list, contributing factors, timeline, remediation

**Implementation Notes**:
- Orchestrates multiple internal queries (Prometheus + agent API)
- Per-symptom diagnostic decision tree:
  - `high_latency` → latency breakdown → batch config check → GPU util check → network check
  - `memory_leak` → memory trend → CUDA alloc/free ratio → KV cache check
  - `low_throughput` → GPU util → batch size → request rate → scheduling check
  - `gpu_underutilization` → kernel stats → idle analysis → batch config → stream count
- Evidence collection with severity scoring
- Confidence: proportion of evidence that supports the diagnosis

---

### Tool 2.6: `correlate_events`

**File**: `pkg/mcp/tools/diagnosis.go` (same file as 2.5)
**Priority**: LOW (requires full eBPF ring buffer event pipeline)

**Scope**:
- Input: `node`, `pid`, `request_id` (hex), `time_window_ms`
- Queries agent REST endpoint `/api/v1/events`
- Returns: correlated event timeline across common_probe → vllm_probe → cuda_probe layers
- E2E latency breakdown per request

**Implementation Notes**:
- Requires agent-side event correlation (from `pkg/aimon/common/event_correlator.go`)
- Event timeline ordered by timestamp_ns
- Completeness check: expected events vs actual events per layer
- Falls back to "not available" if agent doesn't support event correlation

---

### Tool 2.7: `compare_agents`

**File**: `pkg/mcp/tools/agents.go` (extend existing file)
**Priority**: MEDIUM

**Scope**:
- Input: `nodes` (array, or omit for all), `metrics` (array), `time_range`
- Queries Prometheus for each node and computes comparative statistics
- Returns: rankings, per-metric best/worst, variance, outlier detection, recommendations

**Implementation Notes**:
- Reuse existing `escapePromQLLabel()` and Prometheus client
- Parallel queries across all nodes (goroutines + WaitGroup)
- Statistical analysis: mean, variance, coefficient of variation
- Outlier detection: values > 2 standard deviations from mean
- Rankings: best/worst per metric category

**Input Schema**:
```json
{
  "nodes": "array of strings (optional, default: all healthy nodes)",
  "metrics": "array of strings (default: ['latency', 'gpu_utilization', 'throughput'])",
  "time_range": "string (default: '15m')"
}
```

---

### Phase 2 File Structure

```
pkg/mcp/
├── clients/
│   ├── prometheus.go          # (existing)
│   └── agent_api.go           # NEW: Agent REST API client
├── tools/
│   ├── metrics.go             # (existing)
│   ├── health.go              # (existing)
│   ├── config_tool.go         # (existing)
│   ├── agents.go              # (existing, extend with compare_agents)
│   ├── timeseries.go          # NEW: query_timeseries
│   ├── analysis.go            # NEW: analyze_latency_breakdown, analyze_gpu_utilization, detect_memory_leaks
│   └── diagnosis.go           # NEW: diagnose_issue, correlate_events
└── nlp/
    └── query_parser.go        # NEW: keyword→PromQL translation
```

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

### Tool 4.4: NLP Query Parser

**File**: `pkg/mcp/intelligence/nlp_query.go`
**Priority**: LOW

**Scope**:
- Natural language → PromQL translation
- Pattern matching + keyword extraction (not LLM-based)
- Used by `query_timeseries` tool

**Implementation Notes**:
- Keyword→metric mapping: "latency" → `loxilb_agent_inference_latency_p99_ms`
- Aggregation detection: "average", "max", "sum" → PromQL functions
- Time range parsing: "last hour" → `[1h]`, "today" → start_of_day
- Node resolution: "all nodes" → `{instance=~".*"}`, "node-gpu-1" → `{instance="node-gpu-1:9090"}`

---

## Infrastructure TODO (Cross-Phase)

### Security & Authentication

| Task | Priority | Phase |
|------|----------|-------|
| API key authentication (`X-MCP-API-Key` header) | HIGH | 2 |
| CORS configuration for Claude Desktop / Grafana origins | MEDIUM | 2 |
| Rate limiting (requests per minute + burst) | MEDIUM | 2 |
| TLS support for MCP HTTP transport | LOW | 3 |

**Implementation**: Add middleware to `server.go` HTTP handler.

### Caching Layer

| Task | Priority | Phase |
|------|----------|-------|
| Agent registry cache with TTL (already has health check interval) | DONE | 1 |
| Prometheus query result cache (30s TTL) | MEDIUM | 2 |
| Analysis result cache (for expensive agent REST queries) | MEDIUM | 2 |

**Implementation**: In-memory cache with `sync.Map` or `map` + `RWMutex` + TTL expiry goroutine.

### Testing

| Task | Priority | Phase |
|------|----------|-------|
| Unit tests for all Phase 1 tools (mock Prometheus client) | HIGH | Now |
| Integration test: MCP server start/stop lifecycle | HIGH | Now |
| Integration test: Static discovery + health checking | MEDIUM | Now |
| Unit tests for `escapePromQLLabel` edge cases | HIGH | Now |
| Unit tests for Phase 2 analysis tools | HIGH | 2 |
| E2E test: Claude Desktop → MCP server → Prometheus | LOW | 3 |

**File**: `pkg/mcp/tools/*_test.go`, `pkg/mcp/discovery/*_test.go`

### Observability

| Task | Priority | Phase |
|------|----------|-------|
| Prometheus metrics for MCP server itself (request count, latency, errors) | MEDIUM | 2 |
| Structured logging with request ID correlation | MEDIUM | 2 |
| Health endpoint for MCP server (`/health`) | HIGH | 2 |

### Configuration Enhancements

| Task | Priority | Phase |
|------|----------|-------|
| YAML config support for MCP section (currently CLI flags only) | MEDIUM | 2 |
| AlertManager URL in config | MEDIUM | 4 |
| Intelligence feature flags in config | LOW | 4 |
| Dynamic config reload (SIGHUP) | LOW | 3 |

---

## Implementation Order Recommendation

### Immediate (This Sprint)

1. **Unit tests for Phase 1** - Validate existing tools before building on them
2. **`pkg/mcp/clients/agent_api.go`** - Required by all Phase 2 analysis tools
3. **`query_timeseries`** - Natural extension of existing `get_current_metrics`
4. **`compare_agents`** - Extends existing `agents.go`, no new dependencies

### Next Sprint

5. **`analyze_latency_breakdown`** - Most impactful debugging tool
6. **`detect_memory_leaks`** - Critical for CUDA workloads
7. **`analyze_gpu_utilization`** - Important for capacity planning
8. **API key authentication middleware** - Required before any external access

### Following Sprint

9. **`diagnose_issue`** - Orchestrates analysis tools for automated root cause analysis
10. **`get_active_alerts`** + AlertManager client - Alerts integration
11. **`recommend_optimizations`** - Builds on analysis results
12. **`get_troubleshooting_guide`** - Static knowledge base

### Future Sprints

13. **`correlate_events`** - Requires full ring buffer event pipeline
14. **`generate_performance_report`** - Convenience feature
15. **`update_probe_config`** - Write operation, needs careful security review
16. **`get_alert_history`** - Historical analysis
17. **Anomaly detection** - ML infrastructure dependency
18. **NLP query parser** - Enhancement for `query_timeseries`

---

## Current File Tree (Phase 1)

```
pkg/mcp/
├── config.go                      # MCPConfig, AgentDiscoveryConfig, HealthCheckConfig
├── server.go                      # MCPServer lifecycle, tool registration, transport
├── clients/
│   └── prometheus.go              # PrometheusClient: instant + range queries
├── discovery/
│   ├── registry.go                # AgentRegistry: RWMutex map, health checks, discovery
│   ├── static.go                  # StaticServiceDiscovery, HTTPHealthChecker
│   └── prometheus.go              # PrometheusServiceDiscovery: /api/v1/targets
└── tools/
    ├── metrics.go                 # get_current_metrics (13 metric categories)
    ├── health.go                  # health_check (probes, metrics, performance, resources)
    ├── config_tool.go             # get_probe_config (agent REST API fallback)
    └── agents.go                  # list_agents, get_agent_status
```

## Target File Tree (Phase 2 Complete)

```
pkg/mcp/
├── config.go
├── server.go
├── clients/
│   ├── prometheus.go
│   └── agent_api.go               # NEW
├── discovery/
│   ├── registry.go
│   ├── static.go
│   └── prometheus.go
├── nlp/
│   └── query_parser.go            # NEW
└── tools/
    ├── metrics.go
    ├── health.go
    ├── config_tool.go
    ├── agents.go                   # EXTENDED with compare_agents
    ├── timeseries.go               # NEW
    ├── analysis.go                 # NEW
    └── diagnosis.go                # NEW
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
