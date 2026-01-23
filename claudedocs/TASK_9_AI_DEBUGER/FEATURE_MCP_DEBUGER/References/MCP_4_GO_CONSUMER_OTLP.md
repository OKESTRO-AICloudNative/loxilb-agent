# MCP Protocol Analyzer - Go Consumer & OTLP Export

## Overview

This document details the **Go control-plane consumer** that reads events from per-thread ring buffers, assembles distributed traces, and exports them to Jaeger via **OpenTelemetry OTLP**.

**Key Components:**
- **Ring buffer consumer** (mmap + epoll for efficient multi-ring monitoring)
- **Span assembler** (correlate REQ_START/END, UP_START/END, TLS_HS)
- **OTLP exporter** (go.opentelemetry.io/otel)
- **MCP semantic conventions** (mcp.method, mcp.tool_name, etc.)

---

## 1. Architecture Overview

**Phase 2.5 Integration**: This consumer retrieves OTLP endpoint configuration (including TLS and authentication settings) from the REST API handler via `handler.GetOtlpConfig()`. See [Phase 2.5 Security Implementation](#7-phase-25-integration-secure-otlp-configuration).

```
┌────────────────────────────────────────────────────────────┐
│  REST API Configuration (Phase 2.5) ✅ IMPLEMENTED         │
│  • POST /config/trace/otlp → Configure endpoint/TLS/auth   │
│  • GET /config/trace/otlp → Query configuration            │
│  • handler.GetOtlpConfig() → Returns secure config         │
└───────────────┬────────────────────────────────────────────┘
                │ OtlpConfig{Endpoint, UseTLS, Headers}
                ▼
┌────────────────────────────────────────────────────────────┐
│  Shared Memory Ring Buffers (C Dataplane)                  │
│  /dev/shm/loxilb-trace-ring-<pid>-0                        │
│  /dev/shm/loxilb-trace-ring-<pid>-1                        │
│  /dev/shm/loxilb-trace-ring-<pid>-2                        │
│  /dev/shm/loxilb-trace-ring-<pid>-3                        │
└───────────────┬────────────────────────────────────────────┘
                │ eventfd notifications
                ▼
┌────────────────────────────────────────────────────────────┐
│  Go Ring Buffer Consumer (pkg/loxinet/lxb_ring_consumer.go)│
│  • Discover ring files (/dev/shm/loxilb-trace-ring-*)      │
│  • mmap each ring (CGo syscall.Mmap)                       │
│  • epoll on eventfd array (golang.org/x/sys/unix)          │
│  • Drain events with atomic read index increment           │
└───────────────┬────────────────────────────────────────────┘
                │ lxb_trace_event_t stream
                ▼
┌────────────────────────────────────────────────────────────┐
│  Span Assembler (pkg/loxinet/lxb_span_assembler.go)        │
│  • openSpans map: (trace_id, span_id) → SpanBuilder        │
│  • REQ_START → Create root span (loxilb.mcp.request)       │
│  • UP_START → Create child span (loxilb.upstream)          │
│  • TLS_HS → Create child span (loxilb.tls.handshake)       │
│  • REQ_END → Finalize and export root span                 │
│  • Timeout cleanup (5 min TTL for incomplete spans)        │
└───────────────┬────────────────────────────────────────────┘
                │ OpenTelemetry Span stream
                ▼
┌────────────────────────────────────────────────────────────┐
│  OTLP Exporter (pkg/loxinet/lxb_otlp_exporter.go)          │
│  • go.opentelemetry.io/otel/exporters/otlp/otlptrace       │
│  • Batch spans (max 512 spans, max 5 sec)                  │
│  • Export via gRPC (localhost:4317) or HTTP/HTTPS (localhost:4318)│
│  • Retry logic (exponential backoff)                       │
│  • MCP semantic conventions mapping                        │
└───────────────┬────────────────────────────────────────────┘
                │ OTLP/gRPC
                ▼
┌────────────────────────────────────────────────────────────┐
│  OpenTelemetry Collector (Optional)                        │
│  • Batching, filtering, enrichment                         │
│  • Exporters: Jaeger, Zipkin, Tempo                        │
└───────────────┬────────────────────────────────────────────┘
                │
                ▼
┌────────────────────────────────────────────────────────────┐
│  Jaeger (Distributed Tracing UI)                           │
└────────────────────────────────────────────────────────────┘
```

---

## 2. Phase 2.5 Integration: Secure OTLP Configuration

### Overview

Phase 2.5 (✅ IMPLEMENTED) provides REST API handlers for OTLP endpoint management with production-grade security. The Go consumer retrieves this configuration using `handler.GetOtlpConfig()`.

### Configuration Retrieval

```go
// File: pkg/loxinet/lxb_otlp_exporter.go

import (
    "github.com/loxilb-io/loxilb/api/restapi/handler"
    "crypto/tls"
    "google.golang.org/grpc/credentials"
)

// NewOTLPExporter creates OTLP exporter with secure configuration from Phase 2.5
func NewOTLPExporter() (*sdktrace.TracerProvider, error) {
    // Get configuration from REST API handler (Phase 2.5)
    config := handler.GetOtlpConfig()
    
    tk.LogIt(tk.LogInfo, "[OTLP] Initializing exporter: endpoint=%s, protocol=%s, tls=%v\n",
        config.Endpoint, config.Protocol, config.UseTLS)
    
    var exporter sdktrace.SpanExporter
    var err error
    
    // Prepare TLS configuration
    var tlsConfig *tls.Config
    if config.UseTLS {
        tlsConfig = &tls.Config{
            InsecureSkipVerify: config.TLSSkipVerify,
        }
        
        // Log security warnings
        if config.TLSSkipVerify {
            tk.LogIt(tk.LogWarning, "[OTLP] TLS verification disabled - INSECURE\n")
        }
    }
    
    // Prepare authentication headers
    headers := make(map[string]string)
    for k, v := range config.Headers {
        headers[k] = v
    }
    
    // Create exporter based on protocol
    switch config.Protocol {
    case "grpc":
        opts := []otlptracegrpc.Option{
            otlptracegrpc.WithEndpoint(config.Endpoint),
            otlptracegrpc.WithHeaders(headers),
        }
        
        if config.UseTLS {
            opts = append(opts, otlptracegrpc.WithTLSCredentials(
                credentials.NewTLS(tlsConfig),
            ))
        } else {
            opts = append(opts, otlptracegrpc.WithInsecure())
            tk.LogIt(tk.LogWarning, "[OTLP] gRPC connection without TLS - INSECURE\n")
        }
        
        exporter, err = otlptracegrpc.New(context.Background(), opts...)
        
    case "http":
        opts := []otlptracehttp.Option{
            otlptracehttp.WithEndpoint(config.Endpoint),
            otlptracehttp.WithHeaders(headers),
        }
        
        if config.UseTLS {
            opts = append(opts, otlptracehttp.WithTLSClientConfig(tlsConfig))
        } else {
            opts = append(opts, otlptracehttp.WithInsecure())
            tk.LogIt(tk.LogWarning, "[OTLP] HTTP connection without TLS - INSECURE\n")
        }
        
        exporter, err = otlptracehttp.New(context.Background(), opts...)
        
    default:
        return nil, fmt.Errorf("unsupported protocol: %s", config.Protocol)
    }
    
    if err != nil {
        handler.SetOtlpConnected(false)
        return nil, fmt.Errorf("failed to create OTLP exporter: %w", err)
    }
    
    // Connection successful, update status
    handler.SetOtlpConnected(true)
    tk.LogIt(tk.LogInfo, "[OTLP] Connected to %s (TLS=%v)\n", config.Endpoint, config.UseTLS)
    
    // Load configuration (supports environment variables)
    traceCfg := LoadTraceConfig()
    
    // Create tracer provider with configurable batch settings
    tp := sdktrace.NewTracerProvider(
        sdktrace.WithBatcher(exporter,
            sdktrace.WithMaxExportBatchSize(traceCfg.BatchSize),        // Default: 512 (env: LOXILB_TRACE_BATCH_SIZE)
            sdktrace.WithBatchTimeout(traceCfg.BatchTimeout),            // Default: 5s (env: LOXILB_TRACE_BATCH_TIMEOUT_MS)
            sdktrace.WithExportTimeout(30*time.Second),                 // Hard timeout for export
        ),
        sdktrace.WithResource(resource.NewWithAttributes(
            semconv.SchemaURL,
            semconv.ServiceName("loxilb"),
            attribute.String("service.instance.id", traceCfg.InstanceID), // Multi-instance support
        )),
    )
    
    otel.SetTracerProvider(tp)
    
    tk.LogIt(tk.LogInfo, "[OTLP] TracerProvider initialized: batch_size=%d batch_timeout=%dms\n",
        traceCfg.BatchSize, traceCfg.BatchTimeout.Milliseconds())
    
    return tp, nil
}
```

### Security Features

| Feature | Implementation | Default | Notes |
|---------|----------------|---------|-------|
| **TLS Encryption** | `config.UseTLS` | `true` | Encrypts all trace data in transit |
| **Certificate Verification** | `!config.TLSSkipVerify` | `true` | Prevents man-in-the-middle attacks |
| **Authentication** | `config.Headers` | `{}` | API keys, bearer tokens |
| **Connection Status** | `handler.SetOtlpConnected()` | `false` | Updated on success/failure |
| **Audit Logging** | Security warnings | - | Logs insecure configurations |

### Production Configuration Example

```bash
# Configure secure OTLP endpoint via REST API
curl -X POST http://localhost:11111/netlox/v1/config/trace/otlp \
  -H "Content-Type: application/json" \
  -d '{
    "endpoint": "jaeger.prod.example.com:4317",
    "protocol": "grpc",
    "use_tls": true,
    "tls_skip_verify": false,
    "headers": {
      "X-API-Key": "prod-api-key-12345",
      "X-Environment": "production"
    }
  }'

# Enable tracing (starts OTLP exporter with above config)
curl -X POST http://localhost:11111/netlox/v1/config/trace/enable

# Verify connection status
curl http://localhost:11111/netlox/v1/config/trace/status
# {
#   "enabled": true,
#   "otlp_endpoint": "jaeger.prod.example.com:4317",
#   "otlp_protocol": "grpc",
#   "otlp_connected": true
# }
```

### Error Handling

```go
// Connection failure handling
if err != nil {
    handler.SetOtlpConnected(false)
    tk.LogIt(tk.LogError, "[OTLP] Connection failed: %v\n", err)
    
    // Retry logic (exponential backoff)
    go func() {
        retries := 0
        backoff := 1 * time.Second
        
        for retries < 5 {
            time.Sleep(backoff)
            if tp, err := NewOTLPExporter(); err == nil {
                tk.LogIt(tk.LogInfo, "[OTLP] Reconnected successfully\n")
                return
            }
            retries++
            backoff *= 2
        }
        
        tk.LogIt(tk.LogError, "[OTLP] Failed to reconnect after %d attempts\n", retries)
    }()
    
    return nil, err
}
```

---

## 3. Configuration Management

### Environment Variables

All Phase 3 configuration values support **environment variables with default fallbacks** for production flexibility.

```go
// File: pkg/loxinet/lxb_trace_config.go

package loxinet

import (
    "os"
    "strconv"
    "time"
    tk "github.com/loxilb-io/loxilib"
)

// TraceConfig holds all configurable parameters for Protocol Analyzer
type TraceConfig struct {
    // Ring Buffer Consumer
    EventChannelSize   int           // Event channel buffer size
    ConsumerPollMs     int           // epoll timeout for graceful shutdown
    DrainLogInterval   int           // Log every N drained events
    
    // Span Assembler
    SpanTTL            time.Duration // Incomplete span timeout
    CleanupInterval    time.Duration // Cleanup goroutine interval
    MaxPendingSpans    int           // Memory limit for openSpans map
    
    // OTLP Exporter
    BatchSize          int           // Max spans per batch
    BatchTimeout       time.Duration // Max wait time before flush
    ExportRetries      int           // Retry attempts on export failure
    RetryBackoffMs     int           // Initial retry backoff
    
    // Instance ID (multi-instance support)
    InstanceID         string        // Unique identifier for this loxilb instance
}

// DefaultTraceConfig returns default configuration
func DefaultTraceConfig() TraceConfig {
    return TraceConfig{
        // Ring Buffer Consumer defaults
        EventChannelSize:   10000,
        ConsumerPollMs:     1,
        DrainLogInterval:   100,
        
        // Span Assembler defaults
        SpanTTL:            5 * time.Minute,
        CleanupInterval:    1 * time.Minute,
        MaxPendingSpans:    100000,
        
        // OTLP Exporter defaults
        BatchSize:          512,
        BatchTimeout:       5 * time.Second,
        ExportRetries:      5,
        RetryBackoffMs:     1000,
        
        // Instance ID
        InstanceID:         "loxilb-default",
    }
}

// LoadTraceConfig loads configuration from environment variables with defaults
func LoadTraceConfig() TraceConfig {
    cfg := DefaultTraceConfig()
    
    // Ring Buffer Consumer
    if v := os.Getenv("LOXILB_TRACE_EVENT_CHANNEL_SIZE"); v != "" {
        if n, err := strconv.Atoi(v); err == nil && n > 0 {
            cfg.EventChannelSize = n
            tk.LogIt(tk.LogInfo, "[TraceConfig] EventChannelSize=%d (from env)\n", n)
        }
    }
    
    if v := os.Getenv("LOXILB_TRACE_CONSUMER_POLL_MS"); v != "" {
        if n, err := strconv.Atoi(v); err == nil && n > 0 {
            cfg.ConsumerPollMs = n
            tk.LogIt(tk.LogInfo, "[TraceConfig] ConsumerPollMs=%d (from env)\n", n)
        }
    }
    
    if v := os.Getenv("LOXILB_TRACE_DRAIN_LOG_INTERVAL"); v != "" {
        if n, err := strconv.Atoi(v); err == nil && n > 0 {
            cfg.DrainLogInterval = n
        }
    }
    
    // Span Assembler
    if v := os.Getenv("LOXILB_TRACE_SPAN_TTL_SEC"); v != "" {
        if n, err := strconv.Atoi(v); err == nil && n > 0 {
            cfg.SpanTTL = time.Duration(n) * time.Second
            tk.LogIt(tk.LogInfo, "[TraceConfig] SpanTTL=%ds (from env)\n", n)
        }
    }
    
    if v := os.Getenv("LOXILB_TRACE_CLEANUP_INTERVAL_SEC"); v != "" {
        if n, err := strconv.Atoi(v); err == nil && n > 0 {
            cfg.CleanupInterval = time.Duration(n) * time.Second
        }
    }
    
    if v := os.Getenv("LOXILB_TRACE_MAX_PENDING_SPANS"); v != "" {
        if n, err := strconv.Atoi(v); err == nil && n > 0 {
            cfg.MaxPendingSpans = n
            tk.LogIt(tk.LogInfo, "[TraceConfig] MaxPendingSpans=%d (from env)\n", n)
        }
    }
    
    // OTLP Exporter
    if v := os.Getenv("LOXILB_TRACE_BATCH_SIZE"); v != "" {
        if n, err := strconv.Atoi(v); err == nil && n > 0 {
            cfg.BatchSize = n
            tk.LogIt(tk.LogInfo, "[TraceConfig] BatchSize=%d (from env)\n", n)
        }
    }
    
    if v := os.Getenv("LOXILB_TRACE_BATCH_TIMEOUT_MS"); v != "" {
        if n, err := strconv.Atoi(v); err == nil && n > 0 {
            cfg.BatchTimeout = time.Duration(n) * time.Millisecond
            tk.LogIt(tk.LogInfo, "[TraceConfig] BatchTimeout=%dms (from env)\n", n)
        }
    }
    
    if v := os.Getenv("LOXILB_TRACE_EXPORT_RETRIES"); v != "" {
        if n, err := strconv.Atoi(v); err == nil && n >= 0 {
            cfg.ExportRetries = n
        }
    }
    
    if v := os.Getenv("LOXILB_TRACE_RETRY_BACKOFF_MS"); v != "" {
        if n, err := strconv.Atoi(v); err == nil && n > 0 {
            cfg.RetryBackoffMs = n
        }
    }
    
    // Instance ID (for multi-instance deployments)
    if v := os.Getenv("LOXILB_INSTANCE_ID"); v != "" {
        cfg.InstanceID = v
        tk.LogIt(tk.LogInfo, "[TraceConfig] InstanceID=%s (from env)\n", v)
    }
    
    // Log final configuration
    tk.LogIt(tk.LogInfo, "[TraceConfig] Loaded: BatchSize=%d BatchTimeout=%dms SpanTTL=%ds\n",
        cfg.BatchSize, cfg.BatchTimeout.Milliseconds(), int(cfg.SpanTTL.Seconds()))
    
    return cfg
}
```

### Environment Variable Reference

| Environment Variable | Type | Default | Description | Tuning Guide |
|----------------------|------|---------|-------------|-------------|
| **Ring Buffer Consumer** | | | | |
| `LOXILB_TRACE_EVENT_CHANNEL_SIZE` | int | 10000 | Event channel buffer size | ↑ for high throughput (50K req/s: 20000) |
| `LOXILB_TRACE_CONSUMER_POLL_MS` | int | 1 | epoll timeout (ms) | ↓ for faster shutdown, ↑ for lower CPU |
| `LOXILB_TRACE_DRAIN_LOG_INTERVAL` | int | 100 | Log every N events | ↑ to reduce log spam |
| **Span Assembler** | | | | |
| `LOXILB_TRACE_SPAN_TTL_SEC` | int | 300 | Incomplete span timeout (sec) | ↑ for slow backends, ↓ for memory |
| `LOXILB_TRACE_CLEANUP_INTERVAL_SEC` | int | 60 | Cleanup goroutine interval (sec) | ↑ to reduce CPU overhead |
| `LOXILB_TRACE_MAX_PENDING_SPANS` | int | 100000 | Max open spans (memory limit) | ↑ for high concurrency |
| **OTLP Exporter** | | | | |
| `LOXILB_TRACE_BATCH_SIZE` | int | 512 | Max spans per batch | See [Batch Size Tuning](#batch-size-tuning) |
| `LOXILB_TRACE_BATCH_TIMEOUT_MS` | int | 5000 | Max wait before flush (ms) | ↓ for real-time, ↑ for efficiency |
| `LOXILB_TRACE_EXPORT_RETRIES` | int | 5 | Retry attempts on failure | ↑ for unreliable networks |
| `LOXILB_TRACE_RETRY_BACKOFF_MS` | int | 1000 | Initial retry backoff (ms) | ↑ for rate-limited backends |
| **Multi-Instance** | | | | |
| `LOXILB_INSTANCE_ID` | string | loxilb-default | Unique instance identifier | Use hostname or pod name |

### Batch Size Tuning

#### Overview

The **batch size** (`LOXILB_TRACE_BATCH_SIZE`) controls how many spans are accumulated before sending to Jaeger/OTLP endpoint. This is a critical performance tuning parameter.

#### Trade-offs

| Batch Size | Latency (Span → Jaeger) | Network Efficiency | Memory Usage | Recommendations |
|------------|-------------------------|-------------------|--------------|------------------|
| **64** | ~1-2 sec | Low (many small requests) | Low | Development, real-time debugging |
| **256** | ~2-3 sec | Medium | Medium | Default for most use cases |
| **512** | ~5 sec | High | Medium | **Production default** (balanced) |
| **1024** | ~10 sec | Very high | High | High-throughput (>50K req/s) |
| **2048** | ~20 sec | Maximum | High | Extreme throughput (>100K req/s) |

#### Formula for Batch Size

```
Batch Size = (Requests/sec × Batch Timeout) / Worker Threads

Example:
- Traffic: 10,000 requests/sec
- Workers: 4 threads
- Desired latency: 5 seconds
- Batch size = (10000 × 5) / 4 = 12,500 spans
  → Set LOXILB_TRACE_BATCH_SIZE=2048 (next power of 2)
```

#### Tuning Scenarios

**1. Low-Traffic Development (< 100 req/s)**
```bash
export LOXILB_TRACE_BATCH_SIZE=64
export LOXILB_TRACE_BATCH_TIMEOUT_MS=1000  # 1 second
# Result: Spans visible in Jaeger within 1-2 seconds
```

**2. Production Medium Traffic (1K-10K req/s)**
```bash
export LOXILB_TRACE_BATCH_SIZE=512
export LOXILB_TRACE_BATCH_TIMEOUT_MS=5000  # 5 seconds (default)
# Result: Balanced latency/efficiency
```

**3. High-Traffic Production (>50K req/s)**
```bash
export LOXILB_TRACE_BATCH_SIZE=2048
export LOXILB_TRACE_BATCH_TIMEOUT_MS=10000  # 10 seconds
export LOXILB_TRACE_MAX_PENDING_SPANS=200000  # Increase memory
# Result: Maximum network efficiency, higher latency
```

**4. Real-Time Debugging (Immediate visibility)**
```bash
export LOXILB_TRACE_BATCH_SIZE=32
export LOXILB_TRACE_BATCH_TIMEOUT_MS=500  # 500ms
# Result: Near real-time traces (500ms-1s latency)
# Warning: High network overhead, use temporarily
```

#### Monitoring Batch Performance

```bash
# Check OTLP exporter metrics
curl http://localhost:11111/netlox/v1/config/trace/status
# {
#   "enabled": true,
#   "stats": {
#     "batches_exported": 1234,
#     "spans_exported": 631296,  # 1234 × 512
#     "avg_batch_size": 512,
#     "export_failures": 0
#   }
# }

# Calculate actual batch efficiency
Avg Batch Size = spans_exported / batches_exported
# If avg_batch_size < configured batch_size:
#   → Traffic is low, consider reducing batch_size or timeout
# If avg_batch_size ≈ configured batch_size:
#   → Optimal configuration
```

#### Advanced: Adaptive Batch Sizing

```go
// File: pkg/loxinet/lxb_otlp_exporter.go

// Adaptive batch sizing based on throughput
func (exp *OTLPExporter) AdaptiveBatchSize() int {
    recentThroughput := exp.getRecentSpansPerSecond()
    
    switch {
    case recentThroughput < 100:
        return 64   // Low traffic: prioritize latency
    case recentThroughput < 1000:
        return 256  // Medium traffic
    case recentThroughput < 10000:
        return 512  // High traffic (default)
    case recentThroughput < 50000:
        return 1024 // Very high traffic
    default:
        return 2048 // Extreme traffic
    }
}

// Use adaptive batch size if not overridden by env var
func NewOTLPExporter() (*sdktrace.TracerProvider, error) {
    cfg := LoadTraceConfig()
    
    batchSize := cfg.BatchSize
    if os.Getenv("LOXILB_TRACE_ADAPTIVE_BATCH") == "true" {
        // Adaptive mode: adjust batch size dynamically
        batchSize = 0  // Signals use of adaptive sizing
        tk.LogIt(tk.LogInfo, "[OTLP] Adaptive batch sizing enabled\n")
    }
    
    // ... rest of exporter creation
}
```

#### Best Practices

1. **Start with defaults** (512 spans, 5 sec) in production
2. **Monitor** `avg_batch_size` metric for 24 hours
3. **Adjust** based on observed traffic patterns:
   - `avg_batch_size` consistently low (<50%) → Reduce batch_size or timeout
   - `export_failures` > 0 → Increase retry_backoff or reduce batch_size
   - High memory usage → Reduce max_pending_spans or span_ttl
4. **Test changes** in staging before production deployment
5. **Document** final values in deployment configuration

---

## 3a. Fault Tolerance & Fallback Mechanisms

### Overview

The Protocol Analyzer implements **multi-tier degradation** to ensure loxilb remains operational even when tracing components fail. The system prioritizes **dataplane availability** over trace completeness.

### Fallback Hierarchy

```
┌─────────────────────────────────────────────────────────┐
│  Tier 0: Normal Operation (100% tracing)                │
│  • All events captured and exported to Jaeger           │
└───────────────┬─────────────────────────────────────────┘
                ↓ (OTLP endpoint unreachable)
┌─────────────────────────────────────────────────────────┐
│  Tier 1: Buffered Mode (99% tracing)                    │
│  • Events stored in ring buffers (2-3 min capacity)     │
│  • Go consumer retries export with backoff              │
│  • Circuit breaker opens if 5 consecutive failures      │
└───────────────┬─────────────────────────────────────────┘
                ↓ (Ring buffers full)
┌─────────────────────────────────────────────────────────┐
│  Tier 2: Adaptive Sampling (50% tracing)                │
│  • C dataplane auto-reduces sampling rate               │
│  • Drop every Nth event (deterministic)                 │
│  • Dropped event counter incremented                    │
└───────────────┬─────────────────────────────────────────┘
                ↓ (Critical: Go consumer crashed)
┌─────────────────────────────────────────────────────────┐
│  Tier 3: Ring Overflow (10% tracing)                    │
│  • Ring buffers discard oldest events (FIFO)            │
│  • dataplane remains unaffected (<0.1% CPU)             │
│  • Monitoring alert: ring_dropped > threshold           │
└───────────────┬─────────────────────────────────────────┘
                ↓ (Emergency: disable tracing)
┌─────────────────────────────────────────────────────────┐
│  Tier 4: Tracing Disabled (0% overhead)                 │
│  • REST API: POST /config/trace/disable                 │
│  • Atomic flag check bypassed (2ns → 0ns overhead)      │
│  • loxilb dataplane fully operational                   │
└─────────────────────────────────────────────────────────┘
```

### 1. Configuration Fallback

**Invalid Environment Variables → Default Values**

```go
// File: pkg/loxinet/lxb_trace_config.go

func LoadTraceConfig() TraceConfig {
    cfg := DefaultTraceConfig()
    
    // Robust parsing with validation and fallback
    if v := os.Getenv("LOXILB_TRACE_BATCH_SIZE"); v != "" {
        if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 10000 {
            cfg.BatchSize = n
            tk.LogIt(tk.LogInfo, "[TraceConfig] BatchSize=%d (from env)\n", n)
        } else {
            // Fallback: Use default on invalid value
            tk.LogIt(tk.LogWarning, "[TraceConfig] Invalid LOXILB_TRACE_BATCH_SIZE='%s', using default %d\n",
                v, cfg.BatchSize)
        }
    }
    
    // Validate final configuration
    if err := cfg.Validate(); err != nil {
        tk.LogIt(tk.LogError, "[TraceConfig] Invalid configuration: %v, using defaults\n", err)
        return DefaultTraceConfig()
    }
    
    return cfg
}

// Validate checks configuration constraints
func (cfg *TraceConfig) Validate() error {
    if cfg.BatchSize < 1 || cfg.BatchSize > 10000 {
        return fmt.Errorf("BatchSize must be 1-10000, got %d", cfg.BatchSize)
    }
    if cfg.BatchTimeout < 100*time.Millisecond || cfg.BatchTimeout > 60*time.Second {
        return fmt.Errorf("BatchTimeout must be 100ms-60s, got %v", cfg.BatchTimeout)
    }
    if cfg.SpanTTL < 10*time.Second || cfg.SpanTTL > 1*time.Hour {
        return fmt.Errorf("SpanTTL must be 10s-1h, got %v", cfg.SpanTTL)
    }
    return nil
}
```

**Fallback Matrix**:

| Failure | Detection | Fallback | User Impact |
|---------|-----------|----------|-------------|
| Invalid env var | Parse error | Use default value | None (logged warning) |
| Out-of-range value | Validation | Use default value | None (logged warning) |
| Conflicting config | Validation | Reset to defaults | None (logged error) |

---

### 2. OTLP Export Fallback

**Circuit Breaker Pattern with Exponential Backoff**

```go
// File: pkg/loxinet/lxb_otlp_exporter.go

type OTLPExporter struct {
    exporter        sdktrace.SpanExporter
    circuitBreaker  *CircuitBreaker
    retryConfig     RetryConfig
    stats           ExportStats
    mu              sync.RWMutex
}

type CircuitBreaker struct {
    state           CircuitState    // Closed, Open, HalfOpen
    failureCount    int
    lastFailureTime time.Time
    threshold       int             // Open circuit after N failures
    timeout         time.Duration   // Try again after timeout
    mu              sync.RWMutex
}

type CircuitState int

const (
    CircuitClosed   CircuitState = 0  // Normal: allow all exports
    CircuitOpen     CircuitState = 1  // Failed: drop all exports
    CircuitHalfOpen CircuitState = 2  // Testing: allow 1 export
)

// ExportSpans with circuit breaker and retry logic
func (exp *OTLPExporter) ExportSpans(ctx context.Context, spans []sdktrace.ReadOnlySpan) error {
    // Check circuit breaker state
    if exp.circuitBreaker.IsOpen() {
        exp.stats.IncrementDropped(len(spans))
        tk.LogIt(tk.LogWarning, "[OTLP] Circuit breaker OPEN, dropping %d spans\n", len(spans))
        return fmt.Errorf("circuit breaker open")
    }
    
    // Attempt export with retry
    err := exp.exportWithRetry(ctx, spans)
    
    if err != nil {
        // Record failure
        exp.circuitBreaker.RecordFailure()
        exp.stats.IncrementFailed(len(spans))
        
        // Update connection status
        handler.SetOtlpConnected(false)
        
        // Log error with context
        tk.LogIt(tk.LogError, "[OTLP] Export failed: %v (failures: %d/%d)\n",
            err, exp.circuitBreaker.GetFailureCount(), exp.circuitBreaker.threshold)
        
        return err
    }
    
    // Success: reset circuit breaker
    exp.circuitBreaker.RecordSuccess()
    exp.stats.IncrementExported(len(spans))
    handler.SetOtlpConnected(true)
    
    return nil
}

// exportWithRetry implements exponential backoff
func (exp *OTLPExporter) exportWithRetry(ctx context.Context, spans []sdktrace.ReadOnlySpan) error {
    cfg := LoadTraceConfig()
    backoff := time.Duration(cfg.RetryBackoffMs) * time.Millisecond
    
    for attempt := 0; attempt <= cfg.ExportRetries; attempt++ {
        if attempt > 0 {
            tk.LogIt(tk.LogInfo, "[OTLP] Retry %d/%d after %v\n",
                attempt, cfg.ExportRetries, backoff)
            time.Sleep(backoff)
            backoff *= 2  // Exponential backoff
        }
        
        // Create timeout context
        timeoutCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
        err := exp.exporter.ExportSpans(timeoutCtx, spans)
        cancel()
        
        if err == nil {
            if attempt > 0 {
                tk.LogIt(tk.LogInfo, "[OTLP] Export succeeded after %d retries\n", attempt)
            }
            return nil
        }
        
        // Check if error is retryable
        if !isRetryableError(err) {
            tk.LogIt(tk.LogError, "[OTLP] Non-retryable error: %v\n", err)
            return err
        }
    }
    
    return fmt.Errorf("export failed after %d retries", cfg.ExportRetries)
}

// Circuit breaker implementation
func (cb *CircuitBreaker) RecordFailure() {
    cb.mu.Lock()
    defer cb.mu.Unlock()
    
    cb.failureCount++
    cb.lastFailureTime = time.Now()
    
    if cb.failureCount >= cb.threshold {
        cb.state = CircuitOpen
        tk.LogIt(tk.LogError, "[CircuitBreaker] State: OPEN (failures: %d)\n", cb.failureCount)
    }
}

func (cb *CircuitBreaker) RecordSuccess() {
    cb.mu.Lock()
    defer cb.mu.Unlock()
    
    if cb.state == CircuitHalfOpen {
        // Half-open test succeeded, close circuit
        cb.state = CircuitClosed
        tk.LogIt(tk.LogInfo, "[CircuitBreaker] State: CLOSED (recovered)\n")
    }
    
    cb.failureCount = 0
}

func (cb *CircuitBreaker) IsOpen() bool {
    cb.mu.Lock()
    defer cb.mu.Unlock()
    
    if cb.state == CircuitClosed {
        return false
    }
    
    // Try half-open after timeout
    if cb.state == CircuitOpen && time.Since(cb.lastFailureTime) > cb.timeout {
        cb.state = CircuitHalfOpen
        tk.LogIt(tk.LogInfo, "[CircuitBreaker] State: HALF_OPEN (testing)\n")
        return false  // Allow one test export
    }
    
    return cb.state == CircuitOpen
}

// Helper: Check if error is retryable
func isRetryableError(err error) bool {
    if err == nil {
        return false
    }
    
    errMsg := err.Error()
    
    // Network errors (retryable)
    retryablePatterns := []string{
        "connection refused",
        "connection reset",
        "timeout",
        "temporary failure",
        "503 Service Unavailable",
        "502 Bad Gateway",
        "429 Too Many Requests",
    }
    
    for _, pattern := range retryablePatterns {
        if strings.Contains(errMsg, pattern) {
            return true
        }
    }
    
    // Non-retryable errors
    nonRetryablePatterns := []string{
        "401 Unauthorized",
        "403 Forbidden",
        "400 Bad Request",
        "invalid argument",
    }
    
    for _, pattern := range nonRetryablePatterns {
        if strings.Contains(errMsg, pattern) {
            return false
        }
    }
    
    // Default: retry unknown errors
    return true
}
```

**Circuit Breaker Configuration**:

```go
// Default circuit breaker settings
circuitBreaker := &CircuitBreaker{
    state:     CircuitClosed,
    threshold: 5,              // Open after 5 consecutive failures
    timeout:   30 * time.Second, // Retry after 30 seconds
}
```

**Fallback Behavior**:

| State | Behavior | Recovery |
|-------|----------|----------|
| **Closed** (Normal) | All exports attempted | N/A |
| **Open** (Failed) | All exports dropped | Wait 30s → HalfOpen |
| **HalfOpen** (Testing) | Allow 1 export | Success → Closed, Failure → Open |

---

### 3. Ring Buffer Overflow Fallback

**Adaptive Sampling + Event Dropping**

```c
// File: loxilb-ebpf/common/lxb_ring.c

// Check ring buffer pressure before emitting event
static inline int lxb_ring_should_sample(lxb_ring_t *ring) {
    uint32_t w = atomic_load_explicit(&ring->w, memory_order_relaxed);
    uint32_t r = atomic_load_explicit(&ring->r, memory_order_acquire);
    
    uint32_t pending = (w >= r) ? (w - r) : (LXB_RING_CAP - r + w);
    uint32_t utilization = (pending * 100) / LXB_RING_CAP;
    
    // Adaptive sampling based on ring pressure
    if (utilization < 50) {
        return 1;  // 100% sampling (normal)
    } else if (utilization < 75) {
        return (w & 1) == 0;  // 50% sampling (every 2nd event)
    } else if (utilization < 90) {
        return (w & 3) == 0;  // 25% sampling (every 4th event)
    } else {
        return (w & 7) == 0;  // 12.5% sampling (every 8th event)
    }
}

// Emit event with overflow handling
int lxb_ring_push(lxb_ring_t *ring, lxb_trace_event_t *evt) {
    // Check if tracing is enabled
    if (!is_tracing_enabled()) {
        return 0;  // Fast path: tracing disabled
    }
    
    // Adaptive sampling check
    if (!lxb_ring_should_sample(ring)) {
        return 0;  // Event sampled out due to backpressure
    }
    
    // Try to push event
    uint32_t w = atomic_load_explicit(&ring->w, memory_order_relaxed);
    uint32_t r = atomic_load_explicit(&ring->r, memory_order_acquire);
    
    // Check if ring is full
    uint32_t next_w = (w + 1) & (LXB_RING_CAP - 1);
    if (next_w == r) {
        // Ring full: drop event and increment counter
        atomic_fetch_add_explicit(&ring->dropped, 1, memory_order_relaxed);
        return -1;  // ENOSPC
    }
    
    // Write event to ring slot
    memcpy(&ring->ev[w], evt, sizeof(lxb_trace_event_t));
    
    // Advance write index with release barrier
    atomic_store_explicit(&ring->w, next_w, memory_order_release);
    
    // Notify consumer via eventfd (non-blocking)
    if (ring->eventfd >= 0) {
        uint64_t val = 1;
        write(ring->eventfd, &val, sizeof(val));  // Ignore errors
    }
    
    return 0;
}
```

**Overflow Statistics**:

```bash
# Monitor ring buffer health
curl http://localhost:11111/netlox/v1/config/trace/status
# {
#   "enabled": true,
#   "stats": {
#     "total_events": 1234567,
#     "dropped_events": 123,        # Dropped due to ring full
#     "sampled_out_events": 456,    # Dropped due to adaptive sampling
#     "ring_utilization": [45, 52, 38, 41]  # Per-worker utilization %
#   }
# }
```

---

### 4. Event Channel Backpressure

**Non-Blocking Send with Drop Counter**

```go
// File: pkg/loxinet/lxb_ring_consumer.go

func (rc *RingConsumer) drainRing(rb *RingBuffer) {
    cfg := LoadTraceConfig()
    drained := 0
    dropped := 0
    
    for {
        r := uint32(C.atomic_load_explicit(&rb.Ring.r, C.memory_order_relaxed))
        w := uint32(C.atomic_load_explicit(&rb.Ring.w, C.memory_order_acquire))
        
        if r == w {
            break  // Ring empty
        }
        
        evt := &rb.Ring.ev[r]
        
        // Non-blocking send with timeout
        select {
        case rc.EventChan <- evt:
            // Event sent successfully
            drained++
        case <-time.After(1 * time.Millisecond):
            // Channel full: drop event and log
            dropped++
            
            // Throttled logging (every 100 drops)
            if dropped % 100 == 1 {
                tk.LogIt(tk.LogWarning, "[RingConsumer] Event channel full, dropped %d events from ring[%d]\n",
                    dropped, rb.WorkerID)
            }
        }
        
        // Always advance read index to prevent ring deadlock
        r = (r + 1) & (LXB_RING_CAP - 1)
        C.atomic_store_explicit(&rb.Ring.r, C.uint(r), C.memory_order_release)
    }
    
    // Alert if drop rate is high
    if dropped > 0 && dropped > drained/10 {
        tk.LogIt(tk.LogError, "[RingConsumer] High drop rate: %d/%d (%.1f%%) in ring[%d]\n",
            dropped, drained+dropped, float64(dropped)*100/float64(drained+dropped), rb.WorkerID)
    }
}
```

**Channel Sizing Guidance**:

| Traffic | Event Channel Size | Rationale |
|---------|-------------------|-----------|
| < 1K req/s | 10,000 (default) | 10 seconds of buffering |
| 1K-10K req/s | 20,000 | 2-20 seconds of buffering |
| > 10K req/s | 50,000 | Handle bursts |

---

### 5. Span Assembly Timeout

**Incomplete Span Cleanup**

```go
// File: pkg/loxinet/lxb_span_assembler.go

func (sa *SpanAssembler) startCleanupLoop() {
    cfg := LoadTraceConfig()
    
    ticker := time.NewTicker(cfg.CleanupInterval)
    defer ticker.Stop()
    
    for {
        select {
        case <-ticker.C:
            sa.cleanupStaleSpans(cfg.SpanTTL)
        case <-sa.stopChan:
            return
        }
    }
}

func (sa *SpanAssembler) cleanupStaleSpans(ttl time.Duration) {
    sa.mu.Lock()
    defer sa.mu.Unlock()
    
    now := time.Now()
    cleaned := 0
    
    for key, pending := range sa.openSpans {
        age := now.Sub(pending.StartTime)
        
        if age > ttl {
            // Span incomplete after TTL: force close with error
            pending.Span.SetStatus(codes.Error, "span_timeout")
            pending.Span.SetAttributes(
                attribute.Bool("span.incomplete", true),
                attribute.Int64("span.age_ms", age.Milliseconds()),
            )
            pending.Span.End()
            
            delete(sa.openSpans, key)
            cleaned++
            
            // Throttled logging
            if cleaned % 10 == 1 {
                tk.LogIt(tk.LogWarning, "[SpanAssembler] Cleaned %d stale spans (TTL=%v)\n",
                    cleaned, ttl)
            }
        }
    }
    
    // Memory pressure check
    if len(sa.openSpans) > cfg.MaxPendingSpans {
        tk.LogIt(tk.LogError, "[SpanAssembler] Memory pressure: %d open spans (max=%d), forcing cleanup\n",
            len(sa.openSpans), cfg.MaxPendingSpans)
        
        // Emergency: close oldest 10% of spans
        sa.forceCloseOldestSpans(len(sa.openSpans) / 10)
    }
}

func (sa *SpanAssembler) forceCloseOldestSpans(count int) {
    // Sort spans by age and close oldest N
    type spanAge struct {
        key SpanKey
        age time.Duration
    }
    
    ages := make([]spanAge, 0, len(sa.openSpans))
    now := time.Now()
    
    for key, pending := range sa.openSpans {
        ages = append(ages, spanAge{key, now.Sub(pending.StartTime)})
    }
    
    sort.Slice(ages, func(i, j int) bool {
        return ages[i].age > ages[j].age  // Oldest first
    })
    
    for i := 0; i < count && i < len(ages); i++ {
        pending := sa.openSpans[ages[i].key]
        pending.Span.SetStatus(codes.Error, "memory_pressure")
        pending.Span.End()
        delete(sa.openSpans, ages[i].key)
    }
    
    tk.LogIt(tk.LogWarning, "[SpanAssembler] Force closed %d oldest spans\n", count)
}
```

---

### 6. Monitoring & Alerts

**Health Check Endpoint**

```go
// File: api/restapi/handler/configure_trace.go

type TraceHealthStatus struct {
    Healthy            bool              `json:"healthy"`
    Issues             []string          `json:"issues,omitempty"`
    RingBufferHealth   RingHealth        `json:"ring_buffer_health"`
    OTLPExporterHealth ExporterHealth    `json:"otlp_exporter_health"`
    SpanAssemblerHealth AssemblerHealth   `json:"span_assembler_health"`
}

func ConfigGetTraceHealth(params operations.GetConfigTraceHealthParams) middleware.Responder {
    health := TraceHealthStatus{Healthy: true, Issues: []string{}}
    
    // Check ring buffer utilization
    for _, stats := range ringConsumer.GetStats() {
        if stats.FillRatio > 0.9 {
            health.Healthy = false
            health.Issues = append(health.Issues,
                fmt.Sprintf("Ring[%d] utilization high: %.1f%%", stats.WorkerID, stats.FillRatio*100))
        }
        if stats.Dropped > 1000 {
            health.Healthy = false
            health.Issues = append(health.Issues,
                fmt.Sprintf("Ring[%d] dropped %d events", stats.WorkerID, stats.Dropped))
        }
    }
    
    // Check OTLP connection
    if !otlpConfig.Connected {
        health.Healthy = false
        health.Issues = append(health.Issues, "OTLP endpoint disconnected")
    }
    
    // Check circuit breaker state
    if otlpExporter.circuitBreaker.IsOpen() {
        health.Healthy = false
        health.Issues = append(health.Issues, "Circuit breaker OPEN")
    }
    
    // Check span assembler memory
    pendingSpans := spanAssembler.GetPendingCount()
    if pendingSpans > cfg.MaxPendingSpans * 80 / 100 {
        health.Healthy = false
        health.Issues = append(health.Issues,
            fmt.Sprintf("High pending spans: %d (max=%d)", pendingSpans, cfg.MaxPendingSpans))
    }
    
    return CustomResponder(func(rw http.ResponseWriter, producer runtime.Producer) {
        if health.Healthy {
            rw.WriteHeader(200)
        } else {
            rw.WriteHeader(503)  // Service Degraded
        }
        producer.Produce(rw, health)
    })
}
```

**Prometheus Metrics** (Optional):

```go
// Expose metrics for monitoring
var (
    traceEventsTotal = promauto.NewCounterVec(
        prometheus.CounterOpts{
            Name: "loxilb_trace_events_total",
            Help: "Total trace events emitted",
        },
        []string{"worker_id"},
    )
    
    traceEventsDropped = promauto.NewCounterVec(
        prometheus.CounterOpts{
            Name: "loxilb_trace_events_dropped_total",
            Help: "Total trace events dropped",
        },
        []string{"worker_id", "reason"},
    )
    
    traceSpansExported = promauto.NewCounter(
        prometheus.CounterOpts{
            Name: "loxilb_trace_spans_exported_total",
            Help: "Total spans exported to OTLP",
        },
    )
    
    traceCircuitBreakerState = promauto.NewGauge(
        prometheus.GaugeOpts{
            Name: "loxilb_trace_circuit_breaker_state",
            Help: "Circuit breaker state (0=closed, 1=open, 2=half-open)",
        },
    )
)
```

---

### 7. Emergency Recovery Procedures

**Scenario: Tracing is impacting dataplane performance**

```bash
# 1. Disable tracing immediately (no restart required)
curl -X POST http://localhost:11111/netlox/v1/config/trace/disable

# 2. Check dataplane CPU/memory
top -p $(pgrep loxilb)

# 3. Verify tracing is disabled
curl http://localhost:11111/netlox/v1/config/trace/status
# {"enabled": false}

# 4. Clear ring buffers (optional)
rm -f /dev/shm/loxilb-trace-ring-*

# 5. Re-enable with reduced sampling (if needed)
curl -X POST http://localhost:11111/netlox/v1/config/trace/enable
export LOXILB_TRACE_BATCH_SIZE=2048  # Larger batches
export LOXILB_TRACE_BATCH_TIMEOUT_MS=10000  # Less frequent
```

**Scenario: OTLP endpoint is down**

```bash
# 1. Check circuit breaker status
curl http://localhost:11111/netlox/v1/config/trace/status
# {"otlp_connected": false, "circuit_breaker": "open"}

# 2. Wait for automatic recovery (30 seconds)
# Or manually update endpoint
curl -X POST http://localhost:11111/netlox/v1/config/trace/otlp \
  -d '{"endpoint": "jaeger-backup.local:4317", "protocol": "grpc"}'

# 3. Check if connection restored
curl http://localhost:11111/netlox/v1/config/trace/status
# {"otlp_connected": true}
```

---

### Summary: Fallback Guarantees

| Component | Failure Mode | Fallback | Dataplane Impact |
|-----------|--------------|----------|------------------|
| **Configuration** | Invalid env var | Use defaults | None |
| **OTLP Export** | Endpoint down | Circuit breaker → drop spans | None |
| **Ring Buffer** | Full | Adaptive sampling + drop oldest | <0.1% CPU |
| **Event Channel** | Backpressure | Drop events with counter | None |
| **Span Assembly** | Memory pressure | Force close oldest spans | None |
| **Go Consumer** | Crash | Ring buffers continue (2-3 min) | None |
| **Emergency** | Critical failure | Disable tracing via API | 0% overhead |

**Key Principle**: **Dataplane never blocks waiting for tracing components**. All operations are asynchronous and degraded gracefully.

---

## 4. Ring Buffer Consumer

### File: `pkg/loxinet/lxb_ring_consumer.go`

```go
package loxinet

import (
    "fmt"
    "log"
    "os"
    "path/filepath"
    "syscall"
    "time"
    "unsafe"
    
    "golang.org/x/sys/unix"
)

/*
#include <stdint.h>
#include <stdatomic.h>

// C struct definitions (must match lxb_trace_event.h)
typedef struct {
    uint16_t key;
    uint16_t _pad;
    uint32_t _pad2;
    uint64_t val;
} lxb_kv_u64_t;

typedef struct {
    uint64_t trace_id_hi;
    uint64_t trace_id_lo;
    uint64_t span_id;
    uint64_t parent_span_id;
    uint64_t ts_mono_ns;
    uint64_t dur_ns;
    uint8_t  type;
    uint8_t  flags;
    uint16_t reason;
    uint16_t http_status;
    uint16_t mcp_method;
    uint32_t tool_id;
    uint32_t session_key;
    uint32_t backend_id;
    uint32_t conn_id;
    uint32_t client_ip;
    uint32_t req_bytes;
    uint32_t resp_bytes;
    uint16_t retry_count;
    uint16_t stream_event_count;
    lxb_kv_u64_t tags[8];
} lxb_trace_event_t;

typedef struct {
    _Atomic uint32_t w;
    uint32_t cap;
    _Atomic uint32_t dropped;
    int32_t  eventfd;
    uint32_t _pad1[12];
    _Atomic uint32_t r;
    uint32_t _pad2[15];
    lxb_trace_event_t ev[8192];
} lxb_ring_t;
*/
import "C"

const (
    LXB_RING_CAP = 8192
    LXB_EVENT_SIZE = 128
    LXB_RING_SIZE = int(unsafe.Sizeof(C.lxb_ring_t{}))
)

// RingBuffer represents a memory-mapped ring buffer
type RingBuffer struct {
    WorkerID int
    Path     string
    Data     []byte        // mmap'd memory
    Ring     *C.lxb_ring_t // Pointer to C struct
    EventFD  int           // eventfd for notifications
}

// RingConsumer manages multiple ring buffers
type RingConsumer struct {
    Rings    []*RingBuffer
    EventChan chan *C.lxb_trace_event_t
    StopChan chan struct{}
}

// NewRingConsumer discovers and mmaps all ring buffers
func NewRingConsumer() (*RingConsumer, error) {
    rc := &RingConsumer{
        EventChan: make(chan *C.lxb_trace_event_t, 10000), // Buffer for bursts
        StopChan:  make(chan struct{}),
    }
    
    // Discover ring files
    pattern := "/dev/shm/loxilb-trace-ring-*"
    files, err := filepath.Glob(pattern)
    if err != nil {
        return nil, fmt.Errorf("failed to discover ring files: %w", err)
    }
    
    if len(files) == 0 {
        return nil, fmt.Errorf("no ring files found (pattern: %s)", pattern)
    }
    
    log.Printf("[RingConsumer] Found %d ring buffer(s)", len(files))
    
    // Open and mmap each ring
    for _, path := range files {
        rb, err := openRingBuffer(path)
        if err != nil {
            log.Printf("[RingConsumer] Warning: failed to open %s: %v", path, err)
            continue
        }
        rc.Rings = append(rc.Rings, rb)
    }
    
    if len(rc.Rings) == 0 {
        return nil, fmt.Errorf("failed to open any ring buffers")
    }
    
    return rc, nil
}

// openRingBuffer mmaps a single ring buffer file
func openRingBuffer(path string) (*RingBuffer, error) {
    // Open shared memory file
    fd, err := unix.Open(path, unix.O_RDWR, 0)
    if err != nil {
        return nil, fmt.Errorf("open failed: %w", err)
    }
    
    // Get file size
    stat, err := os.Stat(path)
    if err != nil {
        unix.Close(fd)
        return nil, fmt.Errorf("stat failed: %w", err)
    }
    
    // mmap the file
    data, err := unix.Mmap(fd, 0, int(stat.Size()),
        unix.PROT_READ|unix.PROT_WRITE, unix.MAP_SHARED)
    unix.Close(fd) // fd no longer needed after mmap
    
    if err != nil {
        return nil, fmt.Errorf("mmap failed: %w", err)
    }
    
    // Cast to C struct
    ring := (*C.lxb_ring_t)(unsafe.Pointer(&data[0]))
    
    // Extract eventfd
    eventfd := int(ring.eventfd)
    
    // Parse worker ID from filename
    var workerID int
    fmt.Sscanf(filepath.Base(path), "loxilb-trace-ring-%*d-%d", &workerID)
    
    log.Printf("[RingConsumer] Opened ring[%d]: path=%s eventfd=%d cap=%d",
        workerID, path, eventfd, ring.cap)
    
    return &RingBuffer{
        WorkerID: workerID,
        Path:     path,
        Data:     data,
        Ring:     ring,
        EventFD:  eventfd,
    }, nil
}

// Start begins consuming events from all rings
func (rc *RingConsumer) Start() {
    // Create epoll instance for monitoring all eventfds
    epfd, err := unix.EpollCreate1(0)
    if err != nil {
        log.Fatalf("[RingConsumer] Failed to create epoll: %v", err)
    }
    defer unix.Close(epfd)
    
    // Add all eventfds to epoll
    for _, rb := range rc.Rings {
        if rb.EventFD >= 0 {
            event := unix.EpollEvent{
                Events: unix.EPOLLIN,
                Fd:     int32(rb.EventFD),
            }
            if err := unix.EpollCtl(epfd, unix.EPOLL_CTL_ADD, rb.EventFD, &event); err != nil {
                log.Printf("[RingConsumer] Warning: failed to add eventfd %d to epoll: %v",
                    rb.EventFD, err)
            }
        }
    }
    
    // Start consumer goroutine
    go rc.consumerLoop(epfd)
}

// consumerLoop polls eventfds and drains rings
func (rc *RingConsumer) consumerLoop(epfd int) {
    events := make([]unix.EpollEvent, len(rc.Rings))
    
    for {
        select {
        case <-rc.StopChan:
            log.Println("[RingConsumer] Stopping consumer loop")
            return
        default:
        }
        
        // Wait for events with 1ms timeout (for graceful shutdown)
        n, err := unix.EpollWait(epfd, events, 1)
        if err != nil {
            if err == unix.EINTR {
                continue
            }
            log.Printf("[RingConsumer] epoll_wait error: %v", err)
            time.Sleep(10 * time.Millisecond)
            continue
        }
        
        // If no events, periodically drain all rings (fallback to polling)
        if n == 0 {
            for _, rb := range rc.Rings {
                rc.drainRing(rb)
            }
            continue
        }
        
        // Drain rings that have events
        for i := 0; i < n; i++ {
            eventfd := int(events[i].Fd)
            
            // Consume eventfd counter (to reset edge trigger)
            var val uint64
            unix.Read(eventfd, (*(*[8]byte)(unsafe.Pointer(&val)))[:])
            
            // Find corresponding ring and drain it
            for _, rb := range rc.Rings {
                if rb.EventFD == eventfd {
                    rc.drainRing(rb)
                    break
                }
            }
        }
    }
}

// drainRing reads all available events from a ring buffer
func (rc *RingConsumer) drainRing(rb *RingBuffer) {
    drained := 0
    
    for {
        // Atomic load of read and write indices
        r := uint32(C.atomic_load_explicit(
            &rb.Ring.r,
            C.memory_order_relaxed))
        w := uint32(C.atomic_load_explicit(
            &rb.Ring.w,
            C.memory_order_acquire))
        
        // Ring empty?
        if r == w {
            break
        }
        
        // Read event from ring slot
        evt := &rb.Ring.ev[r]
        
        // Send to event channel (non-blocking with backpressure)
        select {
        case rc.EventChan <- evt:
            // Event sent successfully
        default:
            // Channel full, drop event and log warning
            log.Printf("[RingConsumer] Warning: event channel full, dropping event")
            // Still advance read index to prevent ring from filling up
        }
        
        // Advance read index with release barrier
        r = (r + 1) & (LXB_RING_CAP - 1)
        C.atomic_store_explicit(
            &rb.Ring.r,
            C.uint(r),
            C.memory_order_release)
        
        drained++
    }
    
    if drained > 0 && drained % 100 == 0 {
        log.Printf("[RingConsumer] Drained %d events from ring[%d]", drained, rb.WorkerID)
    }
}

// Stop gracefully shuts down the consumer
func (rc *RingConsumer) Stop() {
    close(rc.StopChan)
    
    // Drain remaining events
    for _, rb := range rc.Rings {
        rc.drainRing(rb)
    }
    
    // Unmap memory
    for _, rb := range rc.Rings {
        unix.Munmap(rb.Data)
    }
    
    close(rc.EventChan)
}

// GetStats returns statistics for all rings
func (rc *RingConsumer) GetStats() map[int]*RingStats {
    stats := make(map[int]*RingStats)
    
    for _, rb := range rc.Rings {
        r := uint32(C.atomic_load(&rb.Ring.r))
        w := uint32(C.atomic_load(&rb.Ring.w))
        dropped := uint32(C.atomic_load(&rb.Ring.dropped))
        
        pending := uint32(0)
        if w >= r {
            pending = w - r
        } else {
            pending = LXB_RING_CAP - r + w
        }
        
        stats[rb.WorkerID] = &RingStats{
            WorkerID:   rb.WorkerID,
            Pending:    pending,
            Dropped:    dropped,
            FillRatio:  float64(pending) / float64(LXB_RING_CAP),
        }
    }
    
    return stats
}

type RingStats struct {
    WorkerID  int
    Pending   uint32
    Dropped   uint32
    FillRatio float64
}
```

---

## 3. Span Assembler

### File: `pkg/loxinet/lxb_span_assembler.go`

```go
package loxinet

import (
    "context"
    "encoding/binary"
    "fmt"
    "log"
    "net"
    "sync"
    "time"
    
    "go.opentelemetry.io/otel"
    "go.opentelemetry.io/otel/attribute"
    "go.opentelemetry.io/otel/codes"
    "go.opentelemetry.io/otel/trace"
)

/*
#include "lxb_trace_event.h" // Reuse C definitions
*/
import "C"

const (
    // Event types
    LXB_EVT_REQ_START   = 1
    LXB_EVT_REQ_END     = 2
    LXB_EVT_UP_START    = 3
    LXB_EVT_UP_END      = 4
    LXB_EVT_TLS_HS      = 5
    LXB_EVT_STREAM_MARK = 6
    
    // Tag keys
    TAG_TLS_VER        = 100
    TAG_TLS_CIPHER     = 101
    TAG_TLS_SNI_HASH   = 102
    TAG_UP_TTFB_NS     = 200
    TAG_UP_TTLB_NS     = 201
    TAG_UP_RETRY_COUNT = 202
    TAG_STREAM_TTFE_NS = 300
    TAG_MCP_TOOL_ID    = 400
    TAG_ERR_CLASS      = 500
)

// SpanKey uniquely identifies a span
type SpanKey struct {
    TraceIDHi uint64
    TraceIDLo uint64
    SpanID    uint64
}

// PendingSpan holds state for incomplete spans
type PendingSpan struct {
    Span      trace.Span
    StartTime time.Time
    Context   context.Context
    Event     *C.lxb_trace_event_t // Original event for reference
}

// SpanAssembler correlates events and builds OpenTelemetry spans
type SpanAssembler struct {
    tracer       trace.Tracer
    openSpans    map[SpanKey]*PendingSpan
    mu           sync.RWMutex
    cleanupTimer *time.Ticker
}

// NewSpanAssembler creates a new span assembler
func NewSpanAssembler(tracerName string) *SpanAssembler {
    sa := &SpanAssembler{
        tracer:       otel.Tracer(tracerName),
        openSpans:    make(map[SpanKey]*PendingSpan),
        cleanupTimer: time.NewTicker(60 * time.Second),
    }
    
    // Start cleanup goroutine for stale spans
    go sa.cleanupLoop()
    
    return sa
}

// HandleEvent processes a trace event and builds spans
func (sa *SpanAssembler) HandleEvent(evt *C.lxb_trace_event_t) {
    switch evt._type {
    case LXB_EVT_REQ_START:
        sa.handleReqStart(evt)
    case LXB_EVT_REQ_END:
        sa.handleReqEnd(evt)
    case LXB_EVT_UP_START:
        sa.handleUpStart(evt)
    case LXB_EVT_UP_END:
        sa.handleUpEnd(evt)
    case LXB_EVT_TLS_HS:
        sa.handleTLSHandshake(evt)
    case LXB_EVT_STREAM_MARK:
        sa.handleStreamMark(evt)
    default:
        log.Printf("[SpanAssembler] Unknown event type: %d", evt._type)
    }
}

// handleReqStart creates root span for MCP request
func (sa *SpanAssembler) handleReqStart(evt *C.lxb_trace_event_t) {
    // Build trace context
    traceID := traceIDFromEvent(evt)
    spanID := spanIDFromEvent(evt)
    parentSpanID := parentSpanIDFromEvent(evt)
    
    // Create span context
    var parentSpanCtx trace.SpanContext
    if parentSpanID != [8]byte{} {
        parentSpanCtx = trace.NewSpanContext(trace.SpanContextConfig{
            TraceID:    traceID,
            SpanID:     parentSpanID,
            TraceFlags: trace.FlagsSampled,
            Remote:     true,
        })
    }
    
    // Create context with parent span
    var ctx context.Context
    if parentSpanCtx.IsValid() {
        ctx = trace.ContextWithSpanContext(context.Background(), parentSpanCtx)
    } else {
        ctx = context.Background()
    }
    
    // Start root span
    startTime := time.Unix(0, int64(evt.ts_mono_ns))
    
    span := sa.tracer.Start(ctx, "loxilb.mcp.request",
        trace.WithTimestamp(startTime),
        trace.WithSpanKind(trace.SpanKindServer),
        trace.WithAttributes(
            attribute.String("mcp.method", mcpMethodName(uint16(evt.mcp_method))),
            attribute.Int64("mcp.tool_id", int64(evt.tool_id)),
            attribute.String("mcp.session_key", fmt.Sprintf("%08x", evt.session_key)),
            attribute.String("net.peer.ip", ipToString(evt.client_ip)),
            attribute.Int64("http.request.body.size", int64(evt.req_bytes)),
        ),
    )
    
    // Store pending span
    key := SpanKey{
        TraceIDHi: uint64(evt.trace_id_hi),
        TraceIDLo: uint64(evt.trace_id_lo),
        SpanID:    uint64(evt.span_id),
    }
    
    sa.mu.Lock()
    sa.openSpans[key] = &PendingSpan{
        Span:      span,
        StartTime: startTime,
        Context:   trace.ContextWithSpan(ctx, span),
        Event:     evt,
    }
    sa.mu.Unlock()
    
    log.Printf("[SpanAssembler] Started root span: trace=%s span=%s method=%s",
        traceID, spanID, mcpMethodName(uint16(evt.mcp_method)))
}

// handleReqEnd closes root span with metrics
func (sa *SpanAssembler) handleReqEnd(evt *C.lxb_trace_event_t) {
    key := SpanKey{
        TraceIDHi: uint64(evt.trace_id_hi),
        TraceIDLo: uint64(evt.trace_id_lo),
        SpanID:    uint64(evt.span_id),
    }
    
    sa.mu.Lock()
    pending := sa.openSpans[key]
    delete(sa.openSpans, key)
    sa.mu.Unlock()
    
    if pending == nil {
        log.Printf("[SpanAssembler] Warning: REQ_END without REQ_START (span=%016x)", evt.span_id)
        return
    }
    
    // Add response attributes
    pending.Span.SetAttributes(
        attribute.Int("http.status_code", int(evt.http_status)),
        attribute.Int64("http.response.body.size", int64(evt.resp_bytes)),
        attribute.Int("retry.count", int(evt.retry_count)),
        attribute.Int("backend.id", int(evt.backend_id)),
    )
    
    // Add tags
    for i := 0; i < 8; i++ {
        tag := evt.tags[i]
        if tag.key == 0 {
            break
        }
        pending.Span.SetAttributes(tagToAttribute(&tag))
    }
    
    // Set span status
    if evt.http_status >= 400 {
        pending.Span.SetStatus(codes.Error, reasonCodeName(uint16(evt.reason)))
    } else {
        pending.Span.SetStatus(codes.Ok, "")
    }
    
    // End span
    endTime := time.Unix(0, int64(evt.ts_mono_ns))
    pending.Span.End(trace.WithTimestamp(endTime))
    
    log.Printf("[SpanAssembler] Closed root span: trace=%016x%016x duration=%dus status=%d",
        evt.trace_id_hi, evt.trace_id_lo, evt.dur_ns/1000, evt.http_status)
}

// handleUpStart creates upstream connection span
func (sa *SpanAssembler) handleUpStart(evt *C.lxb_trace_event_t) {
    // Find parent span (root span)
    parentKey := SpanKey{
        TraceIDHi: uint64(evt.trace_id_hi),
        TraceIDLo: uint64(evt.trace_id_lo),
        SpanID:    uint64(evt.parent_span_id),
    }
    
    sa.mu.RLock()
    parent := sa.openSpans[parentKey]
    sa.mu.RUnlock()
    
    if parent == nil {
        log.Printf("[SpanAssembler] Warning: UP_START without parent span")
        return
    }
    
    // Start upstream span
    startTime := time.Unix(0, int64(evt.ts_mono_ns))
    
    span := sa.tracer.Start(parent.Context, "loxilb.upstream",
        trace.WithTimestamp(startTime),
        trace.WithSpanKind(trace.SpanKindClient),
        trace.WithAttributes(
            attribute.Int("backend.id", int(evt.backend_id)),
            attribute.Int("connection.id", int(evt.conn_id)),
        ),
    )
    
    // Store pending span
    key := SpanKey{
        TraceIDHi: uint64(evt.trace_id_hi),
        TraceIDLo: uint64(evt.trace_id_lo),
        SpanID:    uint64(evt.span_id),
    }
    
    sa.mu.Lock()
    sa.openSpans[key] = &PendingSpan{
        Span:      span,
        StartTime: startTime,
        Context:   trace.ContextWithSpan(parent.Context, span),
        Event:     evt,
    }
    sa.mu.Unlock()
}

// handleUpEnd closes upstream span
func (sa *SpanAssembler) handleUpEnd(evt *C.lxb_trace_event_t) {
    key := SpanKey{
        TraceIDHi: uint64(evt.trace_id_hi),
        TraceIDLo: uint64(evt.trace_id_lo),
        SpanID:    uint64(evt.span_id),
    }
    
    sa.mu.Lock()
    pending := sa.openSpans[key]
    delete(sa.openSpans, key)
    sa.mu.Unlock()
    
    if pending == nil {
        return
    }
    
    // Add tags
    for i := 0; i < 8; i++ {
        tag := evt.tags[i]
        if tag.key == 0 {
            break
        }
        pending.Span.SetAttributes(tagToAttribute(&tag))
    }
    
    // Set status
    if evt.reason != 0 {
        pending.Span.SetStatus(codes.Error, reasonCodeName(uint16(evt.reason)))
    } else {
        pending.Span.SetStatus(codes.Ok, "")
    }
    
    // End span
    endTime := time.Unix(0, int64(evt.ts_mono_ns))
    pending.Span.End(trace.WithTimestamp(endTime))
}

// handleTLSHandshake creates TLS handshake span
func (sa *SpanAssembler) handleTLSHandshake(evt *C.lxb_trace_event_t) {
    // Find parent span
    parentKey := SpanKey{
        TraceIDHi: uint64(evt.trace_id_hi),
        TraceIDLo: uint64(evt.trace_id_lo),
        SpanID:    uint64(evt.parent_span_id),
    }
    
    sa.mu.RLock()
    parent := sa.openSpans[parentKey]
    sa.mu.RUnlock()
    
    if parent == nil {
        // TLS handshake might happen before REQ_START, use background context
        parent = &PendingSpan{Context: context.Background()}
    }
    
    // Create completed span (TLS_HS is a single event with duration)
    startTime := time.Unix(0, int64(evt.ts_mono_ns-evt.dur_ns))
    endTime := time.Unix(0, int64(evt.ts_mono_ns))
    
    span := sa.tracer.Start(parent.Context, "loxilb.tls.handshake",
        trace.WithTimestamp(startTime),
        trace.WithSpanKind(trace.SpanKindInternal),
    )
    
    // Add TLS attributes from tags
    for i := 0; i < 8; i++ {
        tag := evt.tags[i]
        if tag.key == 0 {
            break
        }
        span.SetAttributes(tagToAttribute(&tag))
    }
    
    // Set status
    if evt.reason != 0 {
        span.SetStatus(codes.Error, reasonCodeName(uint16(evt.reason)))
    } else {
        span.SetStatus(codes.Ok, "")
    }
    
    // End span immediately
    span.End(trace.WithTimestamp(endTime))
}

// handleStreamMark adds streaming metrics to root span
func (sa *SpanAssembler) handleStreamMark(evt *C.lxb_trace_event_t) {
    // Find root span
    key := SpanKey{
        TraceIDHi: uint64(evt.trace_id_hi),
        TraceIDLo: uint64(evt.trace_id_lo),
        SpanID:    uint64(evt.span_id),
    }
    
    sa.mu.RLock()
    pending := sa.openSpans[key]
    sa.mu.RUnlock()
    
    if pending == nil {
        return
    }
    
    // Add streaming tags
    for i := 0; i < 8; i++ {
        tag := evt.tags[i]
        if tag.key == 0 {
            break
        }
        pending.Span.SetAttributes(tagToAttribute(&tag))
    }
}

// cleanupLoop removes stale spans (timeout: 5 minutes)
func (sa *SpanAssembler) cleanupLoop() {
    for range sa.cleanupTimer.C {
        sa.mu.Lock()
        now := time.Now()
        
        for key, pending := range sa.openSpans {
            if now.Sub(pending.StartTime) > 5*time.Minute {
                // Span incomplete after 5 minutes, force close with error
                pending.Span.SetStatus(codes.Error, "span_timeout")
                pending.Span.End()
                delete(sa.openSpans, key)
                log.Printf("[SpanAssembler] Cleaned up stale span: %v", key)
            }
        }
        
        sa.mu.Unlock()
    }
}

---

## 4. OTLP Exporter with Circuit Breaker

### File: `pkg/loxinet/lxb_otlp_exporter.go`

**CRITICAL FIX #5: Circuit Breaker for OTLP Export Failures**

This implementation prevents cascading failures when Jaeger/OTLP endpoint is unavailable.

```go
package loxinet

import (
    "context"
    "fmt"
    "sync/atomic"
    "time"
    
    "go.opentelemetry.io/otel/exporters/otlp/otlptrace"
    "go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
    "go.opentelemetry.io/otel/sdk/trace"
    "google.golang.org/grpc"
    "google.golang.org/grpc/codes"
    "google.golang.org/grpc/status"
)

// ============================================================================
// CIRCUIT BREAKER: Graceful Degradation Pattern (Same as sockproxy.c:3947)
// ============================================================================

type CircuitBreakerState int32

const (
    CB_CLOSED    CircuitBreakerState = iota  // Normal operation
    CB_OPEN                                   // Failing, drop exports
    CB_HALF_OPEN                              // Testing recovery
)

type OTLPCircuitBreaker struct {
    state               atomic.Int32
    consecutiveFailures atomic.Int32
    lastFailureTime     atomic.Int64
    failureThreshold    int32
    openTimeout         time.Duration
}

func NewOTLPCircuitBreaker() *OTLPCircuitBreaker {
    cb := &OTLPCircuitBreaker{
        failureThreshold: 5,
        openTimeout:      30 * time.Second,
    }
    cb.state.Store(int32(CB_CLOSED))
    return cb
}

func (cb *OTLPCircuitBreaker) AllowExport() bool {
    state := CircuitBreakerState(cb.state.Load())
    
    switch state {
    case CB_CLOSED:
        return true
    case CB_OPEN:
        lastFailure := time.Unix(cb.lastFailureTime.Load(), 0)
        if time.Since(lastFailure) > cb.openTimeout {
            cb.state.Store(int32(CB_HALF_OPEN))
            return true
        }
        return false
    case CB_HALF_OPEN:
        return true
    default:
        return false
    }
}

func (cb *OTLPCircuitBreaker) RecordSuccess() {
    state := CircuitBreakerState(cb.state.Load())
    if state == CB_HALF_OPEN {
        cb.state.Store(int32(CB_CLOSED))
        cb.consecutiveFailures.Store(0)
    } else if state == CB_CLOSED {
        cb.consecutiveFailures.Store(0)
    }
}

func (cb *OTLPCircuitBreaker) RecordFailure(err error) {
    state := CircuitBreakerState(cb.state.Load())
    
    if isTransientError(err) {
        return  // Don't penalize
    }
    
    failures := cb.consecutiveFailures.Add(1)
    cb.lastFailureTime.Store(time.Now().Unix())
    
    if state == CB_HALF_OPEN {
        cb.state.Store(int32(CB_OPEN))
    } else if state == CB_CLOSED && failures >= cb.failureThreshold {
        cb.state.Store(int32(CB_OPEN))
    }
}

func isTransientError(err error) bool {
    if st, ok := status.FromError(err); ok {
        switch st.Code() {
        case codes.Canceled, codes.Aborted:
            return true  // Retry without penalizing
        case codes.Unavailable, codes.DeadlineExceeded, codes.ResourceExhausted:
            return false  // Open circuit breaker
        }
    }
    return false
}

// ============================================================================
// OTLP EXPORTER WITH CIRCUIT BREAKER
// ============================================================================

type MCPOTLPExporter struct {
    exporter       *otlptrace.Exporter
    circuitBreaker *OTLPCircuitBreaker
}

func NewMCPOTLPExporter(ctx context.Context, endpoint string) (*MCPOTLPExporter, error) {
    client := otlptracegrpc.NewClient(
        otlptracegrpc.WithEndpoint(endpoint),
        otlptracegrpc.WithInsecure(),  // Use TLS in production
        otlptracegrpc.WithDialOption(grpc.WithBlock()),
        otlptracegrpc.WithTimeout(10*time.Second),
    )
    
    exporter, err := otlptrace.New(ctx, client)
    if err != nil {
        return nil, fmt.Errorf("failed to create OTLP exporter: %w", err)
    }
    
    return &MCPOTLPExporter{
        exporter:       exporter,
        circuitBreaker: NewOTLPCircuitBreaker(),
    }, nil
}

func (e *MCPOTLPExporter) ExportSpans(ctx context.Context, spans []trace.ReadOnlySpan) error {
    // Check circuit breaker before attempting export
    if !e.circuitBreaker.AllowExport() {
        return fmt.Errorf("circuit breaker OPEN, dropping %d spans", len(spans))
    }
    
    // Attempt export with timeout
    ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
    defer cancel()
    
    err := e.exporter.ExportSpans(ctx, spans)
    
    if err != nil {
        e.circuitBreaker.RecordFailure(err)
        return err
    }
    
    e.circuitBreaker.RecordSuccess()
    return nil
}

func (e *MCPOTLPExporter) Shutdown(ctx context.Context) error {
    return e.exporter.Shutdown(ctx)
}
        staleCount := 0
        
        for key, pending := range sa.openSpans {
            if now.Sub(pending.StartTime) > 5*time.Minute {
                // Stale span, force close with timeout status
                pending.Span.SetStatus(codes.Error, "span_timeout")
                pending.Span.End()
                delete(sa.openSpans, key)
                staleCount++
            }
        }
        
        sa.mu.Unlock()
        
        if staleCount > 0 {
            log.Printf("[SpanAssembler] Cleaned up %d stale spans", staleCount)
        }
    }
}

// Helper functions

func traceIDFromEvent(evt *C.lxb_trace_event_t) trace.TraceID {
    var tid trace.TraceID
    binary.BigEndian.PutUint64(tid[0:8], uint64(evt.trace_id_hi))
    binary.BigEndian.PutUint64(tid[8:16], uint64(evt.trace_id_lo))
    return tid
}

func spanIDFromEvent(evt *C.lxb_trace_event_t) trace.SpanID {
    var sid trace.SpanID
    binary.BigEndian.PutUint64(sid[:], uint64(evt.span_id))
    return sid
}

func parentSpanIDFromEvent(evt *C.lxb_trace_event_t) trace.SpanID {
    if evt.parent_span_id == 0 {
        return trace.SpanID{}
    }
    var sid trace.SpanID
    binary.BigEndian.PutUint64(sid[:], uint64(evt.parent_span_id))
    return sid
}

func tagToAttribute(tag *C.lxb_kv_u64_t) attribute.KeyValue {
    switch tag.key {
    case TAG_TLS_VER:
        return attribute.String("tls.version", tlsVersionString(uint64(tag.val)))
    case TAG_TLS_CIPHER:
        return attribute.Int("tls.cipher_id", int(tag.val))
    case TAG_UP_TTFB_NS:
        return attribute.Int64("upstream.ttfb_ns", int64(tag.val))
    case TAG_UP_TTLB_NS:
        return attribute.Int64("upstream.ttlb_ns", int64(tag.val))
    case TAG_UP_RETRY_COUNT:
        return attribute.Int("upstream.retry_count", int(tag.val))
    case TAG_STREAM_TTFE_NS:
        return attribute.Int64("stream.ttfe_ns", int64(tag.val))
    case TAG_MCP_TOOL_ID:
        return attribute.String("mcp.tool_id", fmt.Sprintf("%08x", tag.val))
    case TAG_ERR_CLASS:
        return attribute.Int("error.class", int(tag.val))
    default:
        return attribute.Int64(fmt.Sprintf("tag_%d", tag.key), int64(tag.val))
    }
}

func mcpMethodName(method uint16) string {
    names := map[uint16]string{
        100: "initialize",
        101: "initialized",
        200: "tools/list",
        201: "tools/call",
        300: "resources/list",
        301: "resources/read",
        400: "prompts/list",
        401: "prompts/get",
        500: "sampling/createMessage",
    }
    
    if name, ok := names[method]; ok {
        return name
    }
    return fmt.Sprintf("unknown_%d", method)
}

func reasonCodeName(reason uint16) string {
    names := map[uint16]string{
        0: "ok",
        1: "timeout",
        2: "connection_failed",
        3: "tls_failed",
        4: "backend_migrate",
        5: "client_abort",
        6: "parse_error",
        7: "upstream_error",
    }
    
    if name, ok := names[reason]; ok {
        return name
    }
    return fmt.Sprintf("unknown_%d", reason)
}

func tlsVersionString(ver uint64) string {
    switch ver {
    case 0x0301:
        return "TLS 1.0"
    case 0x0302:
        return "TLS 1.1"
    case 0x0303:
        return "TLS 1.2"
    case 0x0304:
        return "TLS 1.3"
    default:
        return fmt.Sprintf("0x%04x", ver)
    }
}

func ipToString(ip uint32) string {
    return net.IPv4(byte(ip>>24), byte(ip>>16), byte(ip>>8), byte(ip)).String()
}
```

---

## 4. OTLP Exporter

### File: `pkg/loxinet/lxb_otlp_exporter.go`

```go
package loxinet

import (
    "context"
    "log"
    "time"
    
    "go.opentelemetry.io/otel"
    "go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
    "go.opentelemetry.io/otel/sdk/resource"
    "go.opentelemetry.io/otel/sdk/trace"
    semconv "go.opentelemetry.io/otel/semconv/v1.17.0"
    "google.golang.org/grpc"
    "google.golang.org/grpc/credentials/insecure"
)

// OTLPExporterConfig holds OTLP exporter configuration
type OTLPExporterConfig struct {
    Endpoint       string        // OTLP endpoint (e.g., "localhost:4317")
    ServiceName    string        // Service name for traces
    ServiceVersion string        // Service version
    Insecure       bool          // Use insecure connection (no TLS)
    BatchTimeout   time.Duration // Batch timeout (default: 5s)
    MaxBatchSize   int           // Max batch size (default: 512)
}

// InitOTLPExporter initializes OpenTelemetry with OTLP exporter
func InitOTLPExporter(cfg *OTLPExporterConfig) (func(context.Context) error, error) {
    ctx := context.Background()
    
    // Set defaults
    if cfg.BatchTimeout == 0 {
        cfg.BatchTimeout = 5 * time.Second
    }
    if cfg.MaxBatchSize == 0 {
        cfg.MaxBatchSize = 512
    }
    
    // Create OTLP trace exporter
    opts := []otlptracegrpc.Option{
        otlptracegrpc.WithEndpoint(cfg.Endpoint),
    }
    
    if cfg.Insecure {
        opts = append(opts,
            otlptracegrpc.WithInsecure(),
            otlptracegrpc.WithDialOption(grpc.WithTransportCredentials(insecure.NewCredentials())),
        )
    }
    
    exporter, err := otlptracegrpc.New(ctx, opts...)
    if err != nil {
        return nil, err
    }
    
    // Create resource with service information
    res, err := resource.Merge(
        resource.Default(),
        resource.NewWithAttributes(
            semconv.SchemaURL,
            semconv.ServiceName(cfg.ServiceName),
            semconv.ServiceVersion(cfg.ServiceVersion),
        ),
    )
    if err != nil {
        return nil, err
    }
    
    // Create trace provider with batch span processor
    tp := trace.NewTracerProvider(
        trace.WithBatcher(exporter,
            trace.WithBatchTimeout(cfg.BatchTimeout),
            trace.WithMaxExportBatchSize(cfg.MaxBatchSize),
        ),
        trace.WithResource(res),
        trace.WithSampler(trace.AlwaysSample()), // Trust dataplane sampling
    )
    
    // Set global trace provider
    otel.SetTracerProvider(tp)
    
    log.Printf("[OTLP] Initialized exporter: endpoint=%s service=%s",
        cfg.Endpoint, cfg.ServiceName)
    
    // Return shutdown function
    return tp.Shutdown, nil
}
```

---

## 4.1. Payload Enrichment for Deep Inspection

**Note:** This section describes an **optional enhancement** that adds protocol-specific payload parsing. The base HTTP tracing (sections 1-4) works perfectly without it.

### Payload Enrichment Architecture

```go
// File: pkg/loxinet/lxb_payload_enricher.go

package loxinet

import (
    "io/ioutil"
    "os"
    "go.opentelemetry.io/otel/attribute"
    "go.opentelemetry.io/otel/trace"
)

// PayloadParser interface for protocol-specific parsers
type PayloadParser interface {
    Parse(body []byte, catalog *ServiceCatalog) map[string]interface{}
}

// Global parser registry
var parsers = map[string]PayloadParser{
    "openai":  &OpenAIPayloadParser{},
    "mcp":     &MCPPayloadParser{},
    "graphql": &GraphQLPayloadParser{},
}

// Enrich span with payload-parsed attributes
func enrichSpanWithPayload(event *lxb_trace_event_t, span trace.Span) {
    // Skip if not sampled or no body
    if (event.Flags & LXB_FLAG_SAMPLED) == 0 {
        return
    }
    if (event.Flags & LXB_FLAG_HAS_BODY) == 0 {
        return
    }
    
    // Lookup service catalog
    catalog := serviceCatalogs[event.CatalogID]
    if catalog == nil {
        return
    }
    
    // Skip if deep inspection disabled
    if !catalog.Tracing.DeepInspection {
        return
    }
    
    // Read body from tmpfs
    body, err := ioutil.ReadFile(event.BodyFilePath)
    if err != nil {
        log.Warn("Failed to read body file %s: %v", event.BodyFilePath, err)
        return
    }
    defer os.Remove(event.BodyFilePath) // Clean up immediately
    
    // Get parser for protocol
    parser := parsers[catalog.Protocol]
    if parser == nil {
        return
    }
    
    // Parse payload and extract fields
    attrs := parser.Parse(body, catalog)
    if attrs == nil {
        return
    }
    
    // Add catalog metadata
    span.SetAttributes(
        attribute.String("service.catalog", catalog.Name),
        attribute.String("service.protocol", catalog.Protocol),
    )
    
    // Add extracted attributes
    for key, value := range attrs {
        switch v := value.(type) {
        case string:
            span.SetAttributes(attribute.String(key, v))
        case int:
            span.SetAttributes(attribute.Int(key, v))
        case float64:
            span.SetAttributes(attribute.Float64(key, v))
        case bool:
            span.SetAttributes(attribute.Bool(key, v))
        }
    }
}

// Integrate into span assembly (section 3)
func (sa *SpanAssembler) processEvent(event *C.lxb_trace_event_t) {
    // ... existing span assembly logic ...
    
    // OPTIONAL: Enrich with payload data
    enrichSpanWithPayload(event, span)
    
    // ... export span ...
}
```

### Example Protocol Parsers

**OpenAI API Parser:**
```go
// File: pkg/loxinet/payload_parser_openai.go

type OpenAIPayloadParser struct{}

type OpenAIRequest struct {
    Model       string    `json:"model"`
    Messages    []Message `json:"messages"`
    Temperature float64   `json:"temperature"`
    MaxTokens   int       `json:"max_tokens"`
}

func (p *OpenAIPayloadParser) Parse(body []byte, catalog *ServiceCatalog) map[string]interface{} {
    var req OpenAIRequest
    if err := json.Unmarshal(body, &req); err != nil {
        return nil
    }
    
    attrs := make(map[string]interface{})
    for _, field := range catalog.Tracing.Fields {
        switch field {
        case "model":
            attrs["openai.model"] = req.Model
        case "temperature":
            attrs["openai.temperature"] = req.Temperature
        case "max_tokens":
            attrs["openai.max_tokens"] = req.MaxTokens
        }
    }
    return attrs
}
```

**MCP Protocol Parser:**
```go
// File: pkg/loxinet/payload_parser_mcp.go

type MCPPayloadParser struct{}

type MCPRequest struct {
    Method  string                 `json:"method"`
    Params  map[string]interface{} `json:"params"`
}

func (p *MCPPayloadParser) Parse(body []byte, catalog *ServiceCatalog) map[string]interface{} {
    var req MCPRequest
    if err := json.Unmarshal(body, &req); err != nil {
        return nil
    }
    
    attrs := make(map[string]interface{})
    attrs["mcp.method"] = req.Method
    
    if req.Method == "tools/call" {
        if name, ok := req.Params["name"].(string); ok {
            attrs["mcp.tool_name"] = name
        }
    }
    return attrs
}
```

### When to Use

Enable deep inspection for:
- **Cost tracking**: OpenAI model usage, token consumption
- **Analytics**: MCP tool invocation patterns, GraphQL query complexity
- **Debugging**: Full request/response payloads for error investigation
- **Compliance**: Audit trails for sensitive operations

### Performance Impact

See [MCP_8_PAYLOAD_DEEP_INSPECTION.md](./MCP_8_PAYLOAD_DEEP_INSPECTION.md) for detailed performance analysis and configuration examples.

**Typical overhead with 10% sampling:** +0.6% CPU, +50MB tmpfs

---

## 5. Main Integration

### File: `pkg/loxinet/dpebpf_linux.go`

**Add to DpH struct:**

```go
type DpH struct {
    // ... existing fields ...
    
    // MCP tracing
    RingConsumer  *RingConsumer
    SpanAssembler *SpanAssembler
    OTLPShutdown  func(context.Context) error
}
```

**Add initialization:**

```go
func (d *DpH) InitMCPTracing(cfg *OTLPExporterConfig) error {
    // Initialize OTLP exporter
    shutdown, err := InitOTLPExporter(cfg)
    if err != nil {
        return fmt.Errorf("failed to init OTLP exporter: %w", err)
    }
    d.OTLPShutdown = shutdown
    
    // Initialize ring consumer
    rc, err := NewRingConsumer()
    if err != nil {
        return fmt.Errorf("failed to init ring consumer: %w", err)
    }
    d.RingConsumer = rc
    
    // Initialize span assembler
    d.SpanAssembler = NewSpanAssembler("loxilb")
    
    // Start consuming events
    rc.Start()
    
    // Start event processing goroutine
    go d.processTraceEvents()
    
    log.Println("[MCP Tracing] Initialized successfully")
    return nil
}

func (d *DpH) processTraceEvents() {
    for evt := range d.RingConsumer.EventChan {
        d.SpanAssembler.HandleEvent(evt)
    }
}

func (d *DpH) ShutdownMCPTracing() {
    if d.RingConsumer != nil {
        d.RingConsumer.Stop()
    }
    
    if d.OTLPShutdown != nil {
        ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
        defer cancel()
        d.OTLPShutdown(ctx)
    }
}
```

---

## 6. Performance Monitoring

### Expose Ring Buffer Stats via Prometheus

```go
// File: pkg/loxinet/lxb_metrics.go

import (
    "github.com/prometheus/client_golang/prometheus"
    "github.com/prometheus/client_golang/prometheus/promauto"
)

var (
    ringBufferPending = promauto.NewGaugeVec(
        prometheus.GaugeOpts{
            Name: "loxilb_trace_ring_pending_events",
            Help: "Number of pending events in ring buffer",
        },
        []string{"worker_id"},
    )
    
    ringBufferDropped = promauto.NewCounterVec(
        prometheus.CounterOpts{
            Name: "loxilb_trace_ring_dropped_events_total",
            Help: "Total number of dropped events (ring full)",
        },
        []string{"worker_id"},
    )
    
    spanAssemblerOpen = promauto.NewGauge(
        prometheus.GaugeOpts{
            Name: "loxilb_trace_open_spans",
            Help: "Number of currently open spans",
        },
    )
)

func (d *DpH) UpdateTraceMetrics() {
    if d.RingConsumer == nil {
        return
    }
    
    stats := d.RingConsumer.GetStats()
    for workerID, stat := range stats {
        ringBufferPending.WithLabelValues(fmt.Sprintf("%d", workerID)).Set(float64(stat.Pending))
        ringBufferDropped.WithLabelValues(fmt.Sprintf("%d", workerID)).Add(float64(stat.Dropped))
    }
    
    d.SpanAssembler.mu.RLock()
    spanCount := len(d.SpanAssembler.openSpans)
    d.SpanAssembler.mu.RUnlock()
    
    spanAssemblerOpen.Set(float64(spanCount))
}
```

---

## Next Steps

1. ✅ **Go consumer completed** (ring reader, span assembler, OTLP export)
2. ➡️ **Add metrics layer** (next: MCP_5_METRICS_OBSERVABILITY.md)
3. ➡️ **Deployment guide** (next: MCP_6_DEPLOYMENT_OPERATIONS.md)

---

## Questions for Implementation

1. **OTLP endpoint configuration?** Support both gRPC (4317) and HTTP (4318)?
2. **Batch size tuning?** 512 spans per batch, 5 sec timeout?
3. **Error handling?** Retry logic for OTLP export failures?
4. **Trace sampling?** Trust dataplane sampling or add Go-side sampling?
