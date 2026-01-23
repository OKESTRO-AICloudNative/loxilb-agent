# MCP Protocol Analyzer - Metrics & Observability

## Overview

Comprehensive observability for MCP protocol analysis through **Jaeger distributed tracing** and **Prometheus metrics**, providing deep insights into tool invocations, resource access patterns, and backend performance.

---

## 1. Jaeger Trace Visualization

### Span Hierarchy Example

```
loxilb.mcp.request (root)                      [200ms]
├─ loxilb.tls.handshake                        [45ms]
│  └─ TLS 1.3, cipher=0x1301, SNI=api.example.com
├─ loxilb.upstream                             [150ms]
│  ├─ backend_id=3, retry_count=0
│  ├─ ttfb=85ms, ttlb=150ms
│  └─ connection_reused=true
└─ attributes:
   ├─ mcp.method=tools/call
   ├─ mcp.tool_name=query_database
   ├─ mcp.session_key=a3f4e8b2
   ├─ http.status_code=200
   ├─ http.request.body.size=512
   └─ http.response.body.size=2048
```

### Key MCP Spans

| Span Name | Kind | Purpose | Attributes |
|-----------|------|---------|------------|
| `loxilb.mcp.request` | Server | Root span for MCP request | mcp.method, mcp.tool_name, mcp.session_key, http.status_code |
| `loxilb.tls.handshake` | Internal | TLS handshake latency | tls.version, tls.cipher_id, tls.sni_hash |
| `loxilb.upstream` | Client | Backend connection | backend.id, upstream.ttfb_ns, upstream.retry_count |
| `loxilb.stream` | Internal | SSE streaming milestones | stream.ttfe_ns, stream.event_count, stream.bytes |

---

## 2. Prometheus Metrics

### File: `pkg/loxinet/lxb_prometheus.go`

```go
package loxinet

import (
    "github.com/prometheus/client_golang/prometheus"
    "github.com/prometheus/client_golang/prometheus/promauto"
)

var (
    // Request metrics
    mcpRequestsTotal = promauto.NewCounterVec(
        prometheus.CounterOpts{
            Name: "loxilb_mcp_requests_total",
            Help: "Total MCP requests by method, backend, and status",
        },
        []string{"method", "backend_id", "status"},
    )
    
    mcpRequestDuration = promauto.NewHistogramVec(
        prometheus.HistogramOpts{
            Name: "loxilb_mcp_request_duration_seconds",
            Help: "MCP request duration histogram",
            Buckets: []float64{0.001, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10},
        },
        []string{"method", "backend_id"},
    )
    
    // Tool-specific metrics
    mcpToolInvocations = promauto.NewCounterVec(
        prometheus.CounterOpts{
            Name: "loxilb_mcp_tool_invocations_total",
            Help: "Total tool invocations by tool name",
        },
        []string{"tool_name", "status"},
    )
    
    mcpToolLatency = promauto.NewHistogramVec(
        prometheus.HistogramOpts{
            Name: "loxilb_mcp_tool_latency_seconds",
            Help: "Tool invocation latency histogram",
            Buckets: prometheus.DefBuckets,
        },
        []string{"tool_name"},
    )
    
    // Sticky session metrics
    mcpStickyHitRatio = promauto.NewGaugeVec(
        prometheus.GaugeOpts{
            Name: "loxilb_mcp_sticky_hit_ratio",
            Help: "Session sticky routing hit ratio",
        },
        []string{"session_key"},
    )
    
    // Backend migration metrics
    mcpBackendMigrations = promauto.NewCounterVec(
        prometheus.CounterOpts{
            Name: "loxilb_mcp_backend_migrations_total",
            Help: "Total backend migrations by reason",
        },
        []string{"reason"},
    )
    
    // Upstream metrics
    mcpUpstreamTTFB = promauto.NewHistogramVec(
        prometheus.HistogramOpts{
            Name: "loxilb_mcp_upstream_ttfb_seconds",
            Help: "Upstream time-to-first-byte histogram",
            Buckets: []float64{0.001, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25},
        },
        []string{"backend_id"},
    )
    
    mcpUpstreamRetries = promauto.NewCounterVec(
        prometheus.CounterOpts{
            Name: "loxilb_mcp_upstream_retries_total",
            Help: "Total upstream retries by backend",
        },
        []string{"backend_id"},
    )
    
    // TLS metrics
    mcpTLSHandshakes = promauto.NewCounterVec(
        prometheus.CounterOpts{
            Name: "loxilb_mcp_tls_handshakes_total",
            Help: "Total TLS handshakes by version and result",
        },
        []string{"tls_version", "result"},
    )
    
    // Streaming metrics
    mcpStreamTTFE = promauto.NewHistogramVec(
        prometheus.HistogramOpts{
            Name: "loxilb_mcp_stream_ttfe_seconds",
            Help: "SSE stream time-to-first-event histogram",
            Buckets: prometheus.DefBuckets,
        },
        []string{"backend_id"},
    )
    
    mcpStreamEventCount = promauto.NewHistogramVec(
        prometheus.HistogramOpts{
            Name: "loxilb_mcp_stream_events",
            Help: "SSE stream event count histogram",
            Buckets: []float64{1, 5, 10, 25, 50, 100, 250, 500, 1000},
        },
        []string{"backend_id"},
    )
    
    // Error metrics
    mcpErrors = promauto.NewCounterVec(
        prometheus.CounterOpts{
            Name: "loxilb_mcp_errors_total",
            Help: "Total errors by class and reason",
        },
        []string{"error_class", "reason"},
    )
)

// RecordRequestMetrics updates Prometheus metrics from trace event
func RecordRequestMetrics(evt *C.lxb_trace_event_t) {
    method := mcpMethodName(uint16(evt.mcp_method))
    backend := fmt.Sprintf("%d", evt.backend_id)
    status := fmt.Sprintf("%d", evt.http_status)
    
    // Request count
    mcpRequestsTotal.WithLabelValues(method, backend, status).Inc()
    
    // Request duration
    durationSec := float64(evt.dur_ns) / 1e9
    mcpRequestDuration.WithLabelValues(method, backend).Observe(durationSec)
    
    // Tool-specific metrics
    if evt.mcp_method == LXB_MCP_TOOLS_CALL && evt.tool_id != 0 {
        toolName := toolIDToName(evt.tool_id)
        result := "success"
        if evt.http_status >= 400 {
            result = "error"
        }
        mcpToolInvocations.WithLabelValues(toolName, result).Inc()
        mcpToolLatency.WithLabelValues(toolName).Observe(durationSec)
    }
    
    // Extract metrics from tags
    for i := 0; i < 8; i++ {
        tag := evt.tags[i]
        if tag.key == 0 {
            break
        }
        
        switch tag.key {
        case TAG_UP_TTFB_NS:
            ttfbSec := float64(tag.val) / 1e9
            mcpUpstreamTTFB.WithLabelValues(backend).Observe(ttfbSec)
        case TAG_UP_RETRY_COUNT:
            if tag.val > 0 {
                mcpUpstreamRetries.WithLabelValues(backend).Add(float64(tag.val))
            }
        case TAG_STREAM_TTFE_NS:
            ttfeSec := float64(tag.val) / 1e9
            mcpStreamTTFE.WithLabelValues(backend).Observe(ttfeSec)
        case TAG_STREAM_EVENT_COUNT:
            mcpStreamEventCount.WithLabelValues(backend).Observe(float64(tag.val))
        case TAG_ERR_CLASS:
            if evt.http_status >= 400 {
                mcpErrors.WithLabelValues(status, reasonCodeName(uint16(evt.reason))).Inc()
            }
        }
    }
    
    // Backend migration tracking
    if evt.reason == LXB_R_BACKEND_MIGRATE {
        mcpBackendMigrations.WithLabelValues("sticky_session_fail").Inc()
    }
}
```

---

## 3. Grafana Dashboards

### MCP Overview Dashboard

**Panels:**
1. **Request Rate** (Graph)
   - Query: `rate(loxilb_mcp_requests_total[5m])`
   - Group by: method, status
   
2. **Request Latency Heatmap** (Heatmap)
   - Query: `rate(loxilb_mcp_request_duration_seconds_bucket[5m])`
   
3. **Top 10 Tools** (Bar gauge)
   - Query: `topk(10, rate(loxilb_mcp_tool_invocations_total[5m]))`
   
4. **Error Rate** (Graph)
   - Query: `rate(loxilb_mcp_requests_total{status=~"4..|5.."}[5m])`
   
5. **Sticky Session Hit Ratio** (Gauge)
   - Query: `loxilb_mcp_sticky_hit_ratio`
   
6. **Backend TTFB p95** (Graph)
   - Query: `histogram_quantile(0.95, rate(loxilb_mcp_upstream_ttfb_seconds_bucket[5m]))`
   
7. **TLS Handshake Rate** (Stat)
   - Query: `sum(rate(loxilb_mcp_tls_handshakes_total[5m]))`

### MCP Tool Analytics Dashboard

**Panels:**
1. **Tool Invocation Heatmap** (Heatmap)
2. **Tool Error Rates** (Table)
3. **Tool Latency Comparison** (Graph)
4. **Tool Usage Over Time** (Stacked graph)

---

## 4. Jaeger Query Examples

### Find Slow Tool Invocations

```
Service: loxilb
Operation: loxilb.mcp.request
Tags: mcp.method=tools/call
Duration: > 1s
Limit: 100
```

### Find Failed Requests

```
Service: loxilb
Operation: loxilb.mcp.request
Tags: http.status_code>=400
```

### Trace Session Sticky Routing

```
Service: loxilb
Tags: mcp.session_key=a3f4e8b2
```

### Analyze Backend Retries

```
Service: loxilb
Operation: loxilb.upstream
Tags: upstream.retry_count>0
```

---

## 5. Alert Rules (Prometheus)

```yaml
# File: config/prometheus/mcp_alerts.yml

groups:
  - name: mcp_alerts
    interval: 30s
    rules:
      - alert: HighMCPErrorRate
        expr: rate(loxilb_mcp_errors_total[5m]) > 0.1
        for: 5m
        labels:
          severity: warning
        annotations:
          summary: "High MCP error rate detected"
          description: "MCP error rate is {{ $value }} errors/sec"
      
      - alert: SlowToolInvocation
        expr: histogram_quantile(0.95, rate(loxilb_mcp_tool_latency_seconds_bucket[5m])) > 5
        for: 10m
        labels:
          severity: warning
        annotations:
          summary: "Tool invocation latency p95 > 5s"
      
      - alert: BackendMigrationSpike
        expr: rate(loxilb_mcp_backend_migrations_total[5m]) > 1
        for: 5m
        labels:
          severity: info
        annotations:
          summary: "High backend migration rate"
      
      - alert: RingBufferDrops
        expr: rate(loxilb_trace_ring_dropped_events_total[5m]) > 0
        for: 2m
        labels:
          severity: critical
        annotations:
          summary: "Ring buffer dropping events"
          description: "Worker {{ $labels.worker_id }} dropping {{ $value }} events/sec"
```

---

## 6. OpenTelemetry Semantic Conventions

### MCP-Specific Attributes

| Attribute | Type | Description | Example |
|-----------|------|-------------|---------|
| `mcp.method` | string | MCP JSON-RPC method | "tools/call", "resources/read" |
| `mcp.tool_name` | string | Tool name (for tools/call) | "query_database" |
| `mcp.tool_id` | string | Numeric tool ID (hash) | "a3f4e8b2" |
| `mcp.session_key` | string | Session key (hash) | "1f2e3d4c" |
| `mcp.resource_uri` | string | Resource URI (hash) | "file://data.json" |
| `mcp.prompt_name` | string | Prompt name | "code_review" |
| `mcp.result_size` | int | Result size in bytes | 2048 |
| `backend.id` | int | Backend endpoint ID | 3 |
| `upstream.ttfb_ns` | int64 | Time to first byte (ns) | 85000000 |
| `upstream.retry_count` | int | Retry attempts | 1 |
| `stream.ttfe_ns` | int64 | Time to first event (ns) | 120000000 |
| `stream.event_count` | int | Total stream events | 42 |
| `tls.version` | string | TLS version | "TLS 1.3" |
| `tls.cipher_id` | int | OpenSSL cipher ID | 0x1301 |
| `tls.sni_hash` | string | SNI hostname hash | "5a6b7c8d" |
| `error.class` | int | HTTP status or errno | 504 |
| `error.reason` | string | Error reason code | "timeout", "connection_failed" |

---

## 7. Log Correlation

### Structured Logging with Trace Context

```go
// File: pkg/loxinet/lxb_logging.go

import (
    "log/slog"
    "go.opentelemetry.io/otel/trace"
)

func LogWithTraceContext(span trace.Span, level slog.Level, msg string, args ...any) {
    ctx := span.SpanContext()
    
    logger := slog.Default().With(
        "trace_id", ctx.TraceID().String(),
        "span_id", ctx.SpanID().String(),
    )
    
    logger.Log(context.Background(), level, msg, args...)
}

// Usage:
LogWithTraceContext(span, slog.LevelInfo, "Tool invocation completed",
    "tool_name", "query_database",
    "duration_ms", 150,
)

// Output:
// {"time":"2025-12-17T10:30:45Z","level":"INFO","msg":"Tool invocation completed",
//  "trace_id":"0af7651916cd43dd8448eb211c80319c","span_id":"b7ad6b7169203331",
//  "tool_name":"query_database","duration_ms":150}
```

---

## Next Steps

1. ✅ **Metrics & observability designed** (Prometheus + Jaeger + Grafana)
2. ➡️ **Deployment guide** (final: MCP_6_DEPLOYMENT_OPERATIONS.md)
