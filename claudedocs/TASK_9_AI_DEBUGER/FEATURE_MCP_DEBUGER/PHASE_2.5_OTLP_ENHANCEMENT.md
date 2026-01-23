# Phase 2.5 Enhancement: OTLP Endpoint Management

**Date**: 2025-12-19  
**Status**: ✅ COMPLETE  
**Enhancement**: Dynamic OTLP endpoint configuration

---

## Overview

Enhanced Phase 2.5 to support dynamic management of OpenTelemetry Protocol (OTLP) endpoints, allowing runtime configuration of the trace export destination without restarting loxilb.

---

## What Changed

### 1. Enhanced Types in configure_trace.go

**New OtlpConfig type:**
```go
type OtlpConfig struct {
    Endpoint  string `json:"endpoint"`   // e.g., "localhost:4317"
    Protocol  string `json:"protocol"`   // "grpc" or "http"
    Connected bool   `json:"connected"`  // Connection status
}
```

**Enhanced TraceStatusResponse:**
```go
type TraceStatusResponse struct {
    Enabled          bool                `json:"enabled"`
    TotalEvents      int64               `json:"total_events,omitempty"`
    DroppedEvents    int64               `json:"dropped_events,omitempty"`
    RingUtilization  []int32             `json:"ring_utilization,omitempty"`
    OtlpEndpoint     string              `json:"otlp_endpoint,omitempty"`      // NEW
    OtlpProtocol     string              `json:"otlp_protocol,omitempty"`      // NEW
    OtlpConnected    bool                `json:"otlp_connected,omitempty"`     // NEW
}
```

### 2. New REST API Endpoints

#### POST /config/trace/otlp - Configure OTLP Endpoint
```bash
curl -X POST http://localhost:11111/netlox/v1/config/trace/otlp \
  -H "Content-Type: application/json" \
  -d '{
    "endpoint": "jaeger.example.com:4317",
    "protocol": "grpc"
  }'
```

**Supported Protocols:**
- `"grpc"`: OTLP over gRPC (default, port 4317)
- `"http"`: OTLP over HTTP (port 4318)

#### GET /config/trace/otlp - Get OTLP Configuration
```bash
curl http://localhost:11111/netlox/v1/config/trace/otlp
```

**Response:**
```json
{
  "endpoint": "jaeger.example.com:4317",
  "protocol": "grpc",
  "connected": true
}
```

### 3. Configuration Storage

**Thread-safe global configuration:**
```go
var (
    otlpConfig = OtlpConfig{
        Endpoint: "localhost:4317",  // Default
        Protocol: "grpc",             // Default
        Connected: false,
    }
    otlpMutex sync.RWMutex
)
```

**Access Functions (for Phase 3):**
```go
// Get current OTLP configuration
func GetOtlpConfig() OtlpConfig

// Update connection status (called by Go consumer)
func SetOtlpConnected(connected bool)
```

---

## Use Cases

### 1. Production Jaeger Endpoint
```bash
curl -X POST http://localhost:11111/netlox/v1/config/trace/otlp \
  -H "Content-Type: application/json" \
  -d '{
    "endpoint": "jaeger.prod.example.com:4317",
    "protocol": "grpc"
  }'
```

### 2. Grafana Tempo
```bash
curl -X POST http://localhost:11111/netlox/v1/config/trace/otlp \
  -H "Content-Type: application/json" \
  -d '{
    "endpoint": "tempo.example.com:4317",
    "protocol": "grpc"
  }'
```

### 3. OpenTelemetry Collector (HTTP)
```bash
curl -X POST http://localhost:11111/netlox/v1/config/trace/otlp \
  -H "Content-Type: application/json" \
  -d '{
    "endpoint": "otel-collector:4318",
    "protocol": "http"
  }'
```

### 4. Local Testing
```bash
# Default configuration (no need to set)
curl http://localhost:11111/netlox/v1/config/trace/otlp
# {"endpoint":"localhost:4317","protocol":"grpc","connected":false}
```

---

## Phase 3 Integration Pattern

### Consumer Reads OTLP Config on Startup

```go
// pkg/loxinet/loxinet.go

func (mh *loxiNetH) startProtocolAnalyzer() error {
    // 1. Get OTLP configuration from REST API handler
    otlpCfg := handler.GetOtlpConfig()
    
    // 2. Initialize OTLP exporter with configured endpoint
    exporter, err := NewOTLPExporter(otlpCfg.Endpoint, otlpCfg.Protocol)
    if err != nil {
        return fmt.Errorf("failed to create OTLP exporter: %w", err)
    }
    mh.otlpExporter = exporter
    
    // 3. Update connection status
    handler.SetOtlpConnected(true)
    
    // ... rest of consumer startup
}
```

### Consumer Updates Connection Status

```go
// pkg/loxinet/lxb_otlp_exporter.go

func NewOTLPExporter(endpoint, protocol string) (*sdktrace.TracerProvider, error) {
    var exporter sdktrace.SpanExporter
    var err error
    
    switch protocol {
    case "grpc":
        exporter, err = otlptracegrpc.New(context.Background(),
            otlptracegrpc.WithEndpoint(endpoint),
            otlptracegrpc.WithInsecure(),
        )
    case "http":
        exporter, err = otlptracehttp.New(context.Background(),
            otlptracehttp.WithEndpoint(endpoint),
            otlptracehttp.WithInsecure(),
        )
    default:
        return nil, fmt.Errorf("unsupported protocol: %s", protocol)
    }
    
    if err != nil {
        // Connection failed
        handler.SetOtlpConnected(false)
        return nil, err
    }
    
    // Connection successful
    handler.SetOtlpConnected(true)
    
    tp := sdktrace.NewTracerProvider(
        sdktrace.WithBatcher(exporter, ...),
        sdktrace.WithResource(...),
    )
    
    return tp, nil
}
```

### Dynamic Endpoint Changes

```go
// api/restapi/handler/configure_trace.go (Phase 3 enhancement)

func ConfigSetOtlpEndpoint(params operations.PostConfigTraceOtlpParams) middleware.Responder {
    // ... validation ...
    
    // Update configuration
    otlpMutex.Lock()
    otlpConfig.Endpoint = endpoint
    otlpConfig.Protocol = protocol
    otlpConfig.Connected = false  // Reset until reconnection succeeds
    otlpMutex.Unlock()
    
    // Phase 3: If consumer is running, trigger reconnection
    if mh.ringConsumer != nil {
        go func() {
            err := mh.reconnectOtlpExporter(endpoint, protocol)
            if err != nil {
                log.Warn("OTLP reconnection failed: %v", err)
                // Config is saved, will retry on next enable
            }
        }()
    }
    
    return &ResultResponse{Result: "OTLP endpoint configured successfully"}
}
```

---

## Benefits

### 1. **Operational Flexibility**
- Switch between Jaeger instances without restart
- Support multiple environments (dev/staging/prod)
- A/B testing of different trace backends

### 2. **Protocol Flexibility**
- Support both gRPC (high performance) and HTTP (firewall-friendly)
- Easy migration between protocols

### 3. **Status Visibility**
- Real-time connection status via `GET /config/trace/status`
- Troubleshoot connectivity issues

### 4. **Configuration Persistence**
- OTLP config survives tracing enable/disable cycles
- No need to reconfigure after temporary disable

---

## Testing

### Test Sequence

```bash
# 1. Check default configuration
curl http://localhost:11111/netlox/v1/config/trace/otlp
# {"endpoint":"localhost:4317","protocol":"grpc","connected":false}

# 2. Configure custom Jaeger endpoint
curl -X POST http://localhost:11111/netlox/v1/config/trace/otlp \
  -H "Content-Type: application/json" \
  -d '{"endpoint":"jaeger.example.com:4317","protocol":"grpc"}'

# 3. Verify configuration updated
curl http://localhost:11111/netlox/v1/config/trace/otlp
# {"endpoint":"jaeger.example.com:4317","protocol":"grpc","connected":false}

# 4. Enable tracing (Phase 3: will connect to jaeger.example.com)
curl -X POST http://localhost:11111/netlox/v1/config/trace/enable

# 5. Check status (should show OTLP config)
curl http://localhost:11111/netlox/v1/config/trace/status
# {
#   "enabled": true,
#   "otlp_endpoint": "jaeger.example.com:4317",
#   "otlp_protocol": "grpc",
#   "otlp_connected": true  # Phase 3: true when consumer connects
# }

# 6. Switch to HTTP protocol (Phase 3: triggers reconnection)
curl -X POST http://localhost:11111/netlox/v1/config/trace/otlp \
  -H "Content-Type: application/json" \
  -d '{"endpoint":"collector:4318","protocol":"http"}'

# 7. Verify protocol switched
curl http://localhost:11111/netlox/v1/config/trace/status
# {"enabled":true, "otlp_endpoint":"collector:4318", "otlp_protocol":"http", ...}

# 8. Test invalid protocol (should fail)
curl -X POST http://localhost:11111/netlox/v1/config/trace/otlp \
  -H "Content-Type: application/json" \
  -d '{"endpoint":"test:4317","protocol":"invalid"}'
# {"result":"invalid protocol: must be 'grpc' or 'http'"}
```

---

## Summary

### Enhancement Scope
- **Files Modified**: 2 files
  - [configure_trace.go](api/restapi/handler/configure_trace.go): +64 lines (OtlpConfig type, 2 new handlers, config storage)
  - [swagger.yml](api/swagger.yml): +119 lines (2 new endpoints with full docs)

### New Capabilities
- ✅ Dynamic OTLP endpoint configuration
- ✅ Protocol switching (gRPC ↔ HTTP)
- ✅ Connection status tracking
- ✅ Thread-safe configuration storage
- ✅ Phase 3 integration-ready

### Next Steps
- Phase 3 will use `GetOtlpConfig()` to read configuration
- Phase 3 will use `SetOtlpConnected()` to report status
- Phase 3 will implement reconnection logic on endpoint changes

---

**Status**: ✅ **READY FOR SWAGGER REGENERATION**

After regenerating Swagger, wire up the new handlers:
```go
api.PostConfigTraceOtlpHandler = operations.PostConfigTraceOtlpHandlerFunc(handler.ConfigSetOtlpEndpoint)
api.GetConfigTraceOtlpHandler = operations.GetConfigTraceOtlpHandlerFunc(handler.ConfigGetOtlpEndpoint)
```
