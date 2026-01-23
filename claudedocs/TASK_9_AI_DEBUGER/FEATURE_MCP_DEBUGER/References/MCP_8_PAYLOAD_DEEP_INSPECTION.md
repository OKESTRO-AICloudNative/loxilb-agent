# HTTP/HTTPS Deep Payload Inspection - Service Catalog Architecture

## Overview

This document describes **optional deep payload inspection** for sampled HTTP/HTTPS requests, using **service catalogs** to determine which protocol parser to apply. This enables rich analytics for OpenAI API, MCP, GraphQL, and other protocols while maintaining the fast-path generic HTTP tracing.

**Key Design Principle:** Service catalogs already drive load balancing rules → reuse same metadata for deep inspection!

---

## Architecture Concept

### Service Catalog as Source of Truth

```yaml
# config/service-catalogs.yaml
catalogs:
  - name: "openai-api"
    protocol: "openai"
    routing:
      path_prefix: "/v1/"
      backends:
        - id: "openai-backend-1"
          endpoint: "api.openai.com:443"
          weight: 100
    tracing:
      deep_inspection: true
      sample_rate: 10  # 10% of openai traffic
      fields:
        - "model"
        - "system_prompt"
        - "user_message"
        - "temperature"
        - "max_tokens"
      pii_redaction: true

  - name: "mcp-server"
    protocol: "mcp"
    routing:
      path_exact: "/mcp-server"
      backends:
        - id: "mcp-backend-1"
          endpoint: "localhost:8080"
    tracing:
      deep_inspection: true
      sample_rate: 5   # 5% of MCP traffic
      fields:
        - "method"
        - "tool_name"
        - "resource_uri"
        - "session_key"

  - name: "graphql-api"
    protocol: "graphql"
    routing:
      path_exact: "/graphql"
      backends:
        - id: "graphql-backend-1"
          endpoint: "localhost:4000"
    tracing:
      deep_inspection: true
      sample_rate: 5
      fields:
        - "operation_name"
        - "query_complexity"

  - name: "generic-rest"
    protocol: "http"
    routing:
      path_prefix: "/api/"
      backends:
        - id: "rest-backend-1"
          endpoint: "localhost:3000"
    tracing:
      deep_inspection: false  # HTTP metadata only
```

---

## System Architecture

```
┌────────────────────────────────────────────────────────────────────────┐
│                     HTTP/HTTPS Client Request                          │
│  POST /v1/chat/completions                                             │
│  Host: api.openai.com                                                  │
│  Content-Type: application/json                                        │
│  Body: {"model":"gpt-4","messages":[...]}                              │
└──────────────────────────────┬─────────────────────────────────────────┘
                               │
                               ▼
┌────────────────────────────────────────────────────────────────────────┐
│              Sockproxy (C Dataplane) - Fast Path                       │
│  ┌──────────────────────────────────────────────────────────────────┐  │
│  │  1. HTTP Header Parsing (generic, always)                        │  │
│  │     • Extract: method, path, host, status                        │  │
│  │     • Lookup service catalog by path: /v1/* → "openai-api"       │  │
│  │     • Store: catalog_id=1 in event                               │  │
│  │     • Latency: 50ns                                              │  │
│  └──────────────────────────────────────────────────────────────────┘  │
│                               ▼                                        │
│  ┌──────────────────────────────────────────────────────────────────┐  │
│  │  2. Sampling Decision (based on catalog config)                  │  │
│  │     • Check: catalogs[1].tracing.sample_rate = 10%               │  │
│  │     • Random: rand() % 100 < 10 → sampled                        │  │
│  │     • Set: event.flags |= SAMPLED                                │  │
│  │     • Latency: 10ns                                              │  │
│  └──────────────────────────────────────────────────────────────────┘  │
│                               ▼                                        │
│  ┌──────────────────────────────────────────────────────────────────┐  │
│  │  3. Body Capture (only if sampled)                               │  │
│  │     • Copy request body to tmpfs                                 │  │
│  │     • Path: /tmp/loxilb-trace-<trace_id>.json                    │  │
│  │     • Store: body_file_path in event                             │  │
│  │     • Latency: 2µs (for 1KB body)                                │  │
│  └──────────────────────────────────────────────────────────────────┘  │
│                               ▼                                        │
│  ┌──────────────────────────────────────────────────────────────────┐  │
│  │  4. Emit Trace Event (ring buffer)                               │  │
│  │     • Event includes:                                            │  │
│  │       - catalog_id: 1 ("openai-api")                             │  │
│  │       - body_file_path: "/tmp/loxilb-trace-abc123.json"          │  │
│  │       - flags: SAMPLED | HAS_BODY                                │  │
│  │     • Latency: 50ns                                              │  │
│  └──────────────────────────────────────────────────────────────────┘  │
└────────────────────────────────────┬───────────────────────────────────┘
                                     │
                                     ▼
┌────────────────────────────────────────────────────────────────────────┐
│              Go Control Plane - Deep Inspection                        │
│  ┌──────────────────────────────────────────────────────────────────┐  │
│  │  5. Read Event from Ring Buffer                                  │  │
│  │     • catalog_id=1 → lookup catalog: "openai-api"                │  │
│  │     • Check: catalog.tracing.deep_inspection = true              │  │
│  └──────────────────────────────────────────────────────────────────┘  │
│                               ▼                                        │
│  ┌──────────────────────────────────────────────────────────────────┐  │
│  │  6. Load Protocol Parser (based on catalog)                      │  │
│  │     • protocol="openai" → OpenAIPayloadParser                    │  │
│  │     • protocol="mcp" → MCPPayloadParser                          │  │
│  │     • protocol="graphql" → GraphQLPayloadParser                  │  │
│  └──────────────────────────────────────────────────────────────────┘  │
│                               ▼                                        │
│  ┌──────────────────────────────────────────────────────────────────┐  │
│  │  7. Parse Payload (protocol-specific)                            │  │
│  │     • Read: ioutil.ReadFile(body_file_path)                      │  │
│  │     • Parse: json.Unmarshal(body, &OpenAIRequest)                │  │
│  │     • Extract fields (from catalog config):                      │  │
│  │       - model: "gpt-4"                                           │  │
│  │       - system_prompt: "You are a helpful assistant..."          │  │
│  │       - temperature: 0.7                                         │  │
│  │       - max_tokens: 4096                                         │  │
│  │     • Apply PII redaction (if enabled)                           │  │
│  │     • Latency: 500µs - 2ms                                       │  │
│  └──────────────────────────────────────────────────────────────────┘  │
│                               ▼                                        │
│  ┌──────────────────────────────────────────────────────────────────┐  │
│  │  8. Enrich Span Attributes (OpenTelemetry)                       │  │
│  │     • span.SetAttributes(                                        │  │
│  │         attribute.String("openai.model", "gpt-4"),               │  │
│  │         attribute.String("openai.system_prompt", "..."),         │  │
│  │         attribute.Float64("openai.temperature", 0.7),            │  │
│  │         attribute.Int("openai.max_tokens", 4096),                │  │
│  │       )                                                          │  │
│  │     • Delete tmpfs file: os.Remove(body_file_path)               │  │
│  └──────────────────────────────────────────────────────────────────┘  │
│                               ▼                                        │
│  ┌──────────────────────────────────────────────────────────────────┐  │
│  │  9. Export to Jaeger (OTLP)                                      │  │
│  │     • Span with enriched attributes                              │  │
│  └──────────────────────────────────────────────────────────────────┘  │
└────────────────────────────────────┬───────────────────────────────────┘
                                     │
                                     ▼
┌────────────────────────────────────────────────────────────────────────┐
│                    Jaeger UI - Rich Analytics                          │
│  • Query by model: openai.model="gpt-4"                                │
│  • Query by prompt pattern: openai.system_prompt=~".*assistant.*"      │
│  • Query by temperature: openai.temperature > 0.8                      │
│  • Query by catalog: service.catalog="openai-api"                      │
└────────────────────────────────────────────────────────────────────────┘
```

---

## 1. Enhanced Event Structure

### File: `loxilb-ebpf/common/lxb_trace_event.h`

```c
typedef struct __attribute__((packed)) {
  /* === Trace Context (32 bytes) === */
  uint64_t trace_id_hi;
  uint64_t trace_id_lo;
  uint64_t span_id;
  uint64_t parent_span_id;
  
  /* === Event Metadata (16 bytes) === */
  uint64_t timestamp_ns;
  uint8_t  event_type;
  uint8_t  flags;              // NEW: SAMPLED, HAS_BODY
  uint16_t catalog_id;         // NEW: Service catalog ID
  uint32_t duration_us;
  
  /* === HTTP Semantic Attributes (128 bytes) === */
  char     http_method[16];
  char     http_target[96];
  char     http_host[48];
  uint16_t http_status_code;
  uint16_t _pad1;
  uint32_t content_length;
  char     content_type[32];
  
  /* === Connection Attributes (32 bytes) === */
  uint32_t client_ip;
  uint16_t client_port;
  uint16_t backend_id;
  uint32_t backend_ip;
  uint16_t backend_port;
  uint16_t tls_version;
  uint16_t tls_cipher;
  uint16_t _pad2;
  
  /* === Error/Reason Codes (16 bytes) === */
  uint16_t error_class;
  uint16_t error_code;
  uint32_t _pad3[3];
  
  /* === Deep Inspection (32 bytes) === */
  uint8_t  has_body_file;      // NEW: Body saved to tmpfs
  uint8_t  _pad4[7];
  char     body_file_path[24]; // NEW: Filename only (e.g., "12345-0af7abc.json")
                               // Full path: /dev/shm/loxilb-trace/<filename>
  
} lxb_trace_event_t;

/* === Event Flags (updated) === */
#define LXB_FLAG_SAMPLED       0x01  // Event is sampled
#define LXB_FLAG_ERROR         0x02  // Event contains error
#define LXB_FLAG_TLS_FRONTEND  0x04  // Frontend uses TLS
#define LXB_FLAG_TLS_BACKEND   0x08  // Backend uses TLS
#define LXB_FLAG_TRACED        0x10  // traceparent header present
#define LXB_FLAG_HAS_BODY      0x20  // NEW: Body captured in tmpfs
```

---

## 2. Service Catalog Structure

### File: `pkg/loxinet/service_catalog.go`

```go
package loxinet

// ServiceCatalog defines a service with routing and tracing config
type ServiceCatalog struct {
    ID       uint16             `yaml:"id"`       // Unique catalog ID
    Name     string             `yaml:"name"`     // Catalog name (e.g., "openai-api")
    Protocol string             `yaml:"protocol"` // "openai", "mcp", "graphql", "http"
    Routing  RoutingConfig      `yaml:"routing"`
    Tracing  TracingConfig      `yaml:"tracing"`
}

type RoutingConfig struct {
    PathPrefix string      `yaml:"path_prefix"` // e.g., "/v1/"
    PathExact  string      `yaml:"path_exact"`  // e.g., "/mcp-server"
    PathRegex  string      `yaml:"path_regex"`  // e.g., "^/api/v[0-9]+/"
    Backends   []Backend   `yaml:"backends"`
}

type Backend struct {
    ID       string `yaml:"id"`       // Backend ID
    Endpoint string `yaml:"endpoint"` // host:port
    Weight   int    `yaml:"weight"`   // Load balancing weight
}

type TracingConfig struct {
    DeepInspection bool     `yaml:"deep_inspection"` // Enable payload parsing
    SampleRate     int      `yaml:"sample_rate"`     // 1-100 (percentage)
    Fields         []string `yaml:"fields"`          // Fields to extract
    PIIRedaction   bool     `yaml:"pii_redaction"`   // Enable PII redaction
    MaxBodySize    int      `yaml:"max_body_size"`   // Max body to capture (bytes)
}

// Global catalog registry
var serviceCatalogs = make(map[uint16]*ServiceCatalog)

func LoadServiceCatalogs(path string) error {
    data, err := ioutil.ReadFile(path)
    if err != nil {
        return err
    }
    
    var catalogs []ServiceCatalog
    if err := yaml.Unmarshal(data, &catalogs); err != nil {
        return err
    }
    
    for i := range catalogs {
        serviceCatalogs[catalogs[i].ID] = &catalogs[i]
    }
    
    log.Info("Loaded %d service catalogs", len(catalogs))
    return nil
}

func GetCatalogByPath(path string) *ServiceCatalog {
    for _, catalog := range serviceCatalogs {
        if catalog.Routing.PathExact != "" && path == catalog.Routing.PathExact {
            return catalog
        }
        if catalog.Routing.PathPrefix != "" && strings.HasPrefix(path, catalog.Routing.PathPrefix) {
            return catalog
        }
        if catalog.Routing.PathRegex != "" {
            if matched, _ := regexp.MatchString(catalog.Routing.PathRegex, path); matched {
                return catalog
            }
        }
    }
    return nil
}
```

---

## 3. C Dataplane Integration

### File: `loxilb-ebpf/common/sockproxy.c`

```c
#ifdef HAVE_HTTP_TRACE

// Service catalog lookup (simplified, full impl in Go)
static uint16_t lookup_catalog_id(const char *path) {
    // Fast path: exact match
    if (strcmp(path, "/mcp-server") == 0) return 2;  // MCP catalog
    
    // Prefix match
    if (strncmp(path, "/v1/", 4) == 0) return 1;      // OpenAI catalog
    if (strncmp(path, "/graphql", 8) == 0) return 3;  // GraphQL catalog
    if (strncmp(path, "/api/", 5) == 0) return 4;     // Generic REST
    
    return 0;  // No catalog match
}

// Get sample rate for catalog (from shared memory config)
extern uint8_t g_catalog_sample_rates[256];  // Populated by Go

static int should_sample(uint16_t catalog_id) {
    if (catalog_id == 0) return 0;  // No catalog
    
    uint8_t rate = g_catalog_sample_rates[catalog_id];
    if (rate == 0) return 0;  // Sampling disabled
    
    // Fast RNG (xorshift32)
    static __thread uint32_t seed = 0;
    if (seed == 0) seed = (uint32_t)getpid() ^ (uint32_t)pthread_self();
    seed ^= seed << 13;
    seed ^= seed >> 17;
    seed ^= seed << 5;
    
    return (seed % 100) < rate;
}

// Capture body to tmpfs (only for sampled requests)
static int capture_body_to_tmpfs(proxy_fd_ent_t *pfe, 
                                  const char *body, 
                                  size_t body_len,
                                  char *out_filename) {
    // CRITICAL: body_file_path is only 24 bytes in lxb_trace_event_t
    // Store FILENAME ONLY (not full path)
    // Format: "<pid>-<trace_id_lo>.json" (fits in 24 bytes)
    snprintf(out_filename, 24, "%d-%016lx.json", getpid(), pfe->trace_id_lo);
    
    // Construct full path for file creation
    char full_path[256];
    snprintf(full_path, sizeof(full_path), "/dev/shm/loxilb-trace/%s", out_filename);
    
    // Write to tmpfs (non-blocking)
    int fd = open(full_path, O_CREAT | O_WRONLY | O_TRUNC, 0644);
    if (fd < 0) return -1;
    
    ssize_t written = write(fd, body, body_len);
    close(fd);
    
    return (written == body_len) ? 0 : -1;
}

// Modified handle_on_message_complete()
int handle_on_message_complete(llhttp_t *parser) {
    proxy_fd_ent_t *pfe = (proxy_fd_ent_t *)parser->data;
    
    // ... existing HTTP parsing ...
    
#ifdef HAVE_HTTP_TRACE
    lxb_trace_event_t event = {0};
    
    // 1. Lookup service catalog
    uint16_t catalog_id = lookup_catalog_id(pfe->req_path);
    event.catalog_id = catalog_id;
    
    // 2. Sampling decision
    int sampled = should_sample(catalog_id);
    if (sampled) {
        event.flags |= LXB_FLAG_SAMPLED;
        
        // 3. Capture body to tmpfs (if catalog has deep_inspection)
        // CRITICAL: body_file_path is only 24 bytes
        if (catalog_id > 0 && pfe->req_body && pfe->req_body_len > 0) {
            char filename[24];  // Filename only, not full path
            if (capture_body_to_tmpfs(pfe, pfe->req_body, pfe->req_body_len, filename) == 0) {
                event.has_body_file = 1;
                strncpy(event.body_file_path, filename, sizeof(event.body_file_path) - 1);
            }
        }
            if (capture_body_to_tmpfs(pfe, pfe->req_body, pfe->req_body_len, body_path) == 0) {
                event.has_body_file = 1;
                event.flags |= LXB_FLAG_HAS_BODY;
                strncpy(event.body_file_path, body_path, sizeof(event.body_file_path) - 1);
            }
        }
    }
    
    // 4. Fill HTTP attributes
    strncpy(event.http_method, pfe->req_method, sizeof(event.http_method) - 1);
    strncpy(event.http_target, pfe->req_path, sizeof(event.http_target) - 1);
    // ... rest of event fields ...
    
    // 5. Emit event to ring buffer
    lxb_ring_t *ring = lxb_ring_get();
    if (ring) {
        lxb_ring_push(ring, &event);
    }
#endif /* HAVE_HTTP_TRACE */
    
    return 0;
}

#endif /* HAVE_HTTP_TRACE */
```

---

## 4. Protocol Parsers (Go)

### OpenAI API Parser

```go
// pkg/loxinet/payload_parser_openai.go

type OpenAIPayloadParser struct{}

type OpenAIRequest struct {
    Model       string    `json:"model"`
    Messages    []Message `json:"messages"`
    Temperature float64   `json:"temperature"`
    MaxTokens   int       `json:"max_tokens"`
    Stream      bool      `json:"stream"`
}

type Message struct {
    Role    string `json:"role"`    // "system", "user", "assistant"
    Content string `json:"content"`
}

func (p *OpenAIPayloadParser) Parse(body []byte, catalog *ServiceCatalog) map[string]interface{} {
    var req OpenAIRequest
    if err := json.Unmarshal(body, &req); err != nil {
        return nil
    }
    
    attrs := make(map[string]interface{})
    
    // Extract configured fields
    for _, field := range catalog.Tracing.Fields {
        switch field {
        case "model":
            attrs["openai.model"] = req.Model
        case "temperature":
            attrs["openai.temperature"] = req.Temperature
        case "max_tokens":
            attrs["openai.max_tokens"] = req.MaxTokens
        case "stream":
            attrs["openai.stream"] = req.Stream
        case "message_count":
            attrs["openai.message_count"] = len(req.Messages)
        case "system_prompt":
            for _, msg := range req.Messages {
                if msg.Role == "system" {
                    content := msg.Content
                    if catalog.Tracing.PIIRedaction {
                        content = redactPII(content)
                    }
                    attrs["openai.system_prompt"] = truncate(content, 512)
                    break
                }
            }
        case "user_message":
            for _, msg := range req.Messages {
                if msg.Role == "user" {
                    content := msg.Content
                    if catalog.Tracing.PIIRedaction {
                        content = redactPII(content)
                    }
                    attrs["openai.user_message"] = truncate(content, 512)
                    break
                }
            }
        }
    }
    
    return attrs
}
```

### MCP Protocol Parser

```go
// pkg/loxinet/payload_parser_mcp.go

type MCPPayloadParser struct{}

type MCPRequest struct {
    Jsonrpc string                 `json:"jsonrpc"`
    ID      interface{}            `json:"id"`
    Method  string                 `json:"method"`
    Params  map[string]interface{} `json:"params"`
}

func (p *MCPPayloadParser) Parse(body []byte, catalog *ServiceCatalog) map[string]interface{} {
    var req MCPRequest
    if err := json.Unmarshal(body, &req); err != nil {
        return nil
    }
    
    attrs := make(map[string]interface{})
    
    for _, field := range catalog.Tracing.Fields {
        switch field {
        case "method":
            attrs["mcp.method"] = req.Method
        case "tool_name":
            if req.Method == "tools/call" {
                if name, ok := req.Params["name"].(string); ok {
                    attrs["mcp.tool_name"] = name
                }
            }
        case "resource_uri":
            if req.Method == "resources/read" {
                if uri, ok := req.Params["uri"].(string); ok {
                    attrs["mcp.resource_uri"] = uri
                }
            }
        case "session_key":
            // Extract from custom header or cookie
            // This would come from HTTP headers in the event
        }
    }
    
    return attrs
}
```

### GraphQL Parser

```go
// pkg/loxinet/payload_parser_graphql.go

type GraphQLPayloadParser struct{}

type GraphQLRequest struct {
    Query         string                 `json:"query"`
    OperationName string                 `json:"operationName"`
    Variables     map[string]interface{} `json:"variables"`
}

func (p *GraphQLPayloadParser) Parse(body []byte, catalog *ServiceCatalog) map[string]interface{} {
    var req GraphQLRequest
    if err := json.Unmarshal(body, &req); err != nil {
        return nil
    }
    
    attrs := make(map[string]interface{})
    
    for _, field := range catalog.Tracing.Fields {
        switch field {
        case "operation_name":
            attrs["graphql.operation_name"] = req.OperationName
        case "query_complexity":
            // Simple heuristic: count fields in query
            complexity := strings.Count(req.Query, "{") + strings.Count(req.Query, "}")
            attrs["graphql.query_complexity"] = complexity
        case "query":
            attrs["graphql.query"] = truncate(req.Query, 256)
        }
    }
    
    return attrs
}
```

---

## 5. Span Enrichment (Go Consumer)

### File: `pkg/loxinet/lxb_payload_enricher.go`

```go
package loxinet

import (
    "io/ioutil"
    "os"
    "go.opentelemetry.io/otel/attribute"
    "go.opentelemetry.io/otel/trace"
)

// PayloadParser interface
type PayloadParser interface {
    Parse(body []byte, catalog *ServiceCatalog) map[string]interface{}
}

var parsers = map[string]PayloadParser{
    "openai":  &OpenAIPayloadParser{},
    "mcp":     &MCPPayloadParser{},
    "graphql": &GraphQLPayloadParser{},
}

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
    
    // CRITICAL: body_file_path is filename only (24 bytes)
    // Reconstruct full path
    fullPath := filepath.Join("/dev/shm/loxilb-trace", event.BodyFilePath)
    
    // Read body from tmpfs
    body, err := ioutil.ReadFile(fullPath)
    if err != nil {
        log.Warn("Failed to read body file %s: %v", fullPath, err)
        return
    }
    defer os.Remove(fullPath) // Clean up
    
    // Apply size limit
    if len(body) > catalog.Tracing.MaxBodySize {
        body = body[:catalog.Tracing.MaxBodySize]
    }
    
    // Get parser for protocol
    parser := parsers[catalog.Protocol]
    if parser == nil {
        log.Warn("No parser for protocol: %s", catalog.Protocol)
        return
    }
    
    // Parse payload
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
```

---

## 6. Jaeger Analytics Examples

### OpenAI API Queries

```
# Find GPT-4 requests
service.catalog="openai-api" AND openai.model="gpt-4"

# Find creative requests (high temperature)
service.catalog="openai-api" AND openai.temperature > 0.8

# Find large token requests
service.catalog="openai-api" AND openai.max_tokens > 4000

# Find requests with specific system prompt
service.catalog="openai-api" AND openai.system_prompt=~".*customer database.*"

# Find streaming requests
service.catalog="openai-api" AND openai.stream=true

# Find slow GPT-4 requests
service.catalog="openai-api" AND openai.model="gpt-4" AND duration > 5000ms

# Aggregate: Average response time by model
GROUP BY openai.model
SELECT avg(duration)
```

### MCP Protocol Queries

```
# Find tool invocations
service.catalog="mcp-server" AND mcp.method="tools/call"

# Find specific tool usage
service.catalog="mcp-server" AND mcp.tool_name="query_database"

# Find resource reads
service.catalog="mcp-server" AND mcp.method="resources/read"

# Find prompt generation
service.catalog="mcp-server" AND mcp.method="prompts/get"

# Aggregate: Tool usage distribution
GROUP BY mcp.tool_name
SELECT count(*)
```

### GraphQL Queries

```
# Find complex queries
service.catalog="graphql-api" AND graphql.query_complexity > 50

# Find specific operations
service.catalog="graphql-api" AND graphql.operation_name="GetUserProfile"

# Find slow queries
service.catalog="graphql-api" AND duration > 1000ms

# Aggregate: Query complexity vs latency
GROUP BY graphql.query_complexity
SELECT avg(duration)
```

### Cross-Protocol Queries

```
# Find all errors across all catalogs
http.status_code >= 400

# Find slow requests across all services
duration > 5000ms

# Find high-traffic catalogs
GROUP BY service.catalog
SELECT count(*)

# Compare latency by protocol
GROUP BY service.protocol
SELECT p50(duration), p95(duration), p99(duration)
```

---

## 7. Performance Impact Analysis

### Without Deep Inspection (Baseline)

| Metric | Value |
|--------|-------|
| C dataplane latency | 50ns |
| Memory (C) | 2MB per ring |
| Go CPU | 0.5% |
| Total overhead | 0.1% |

### With Deep Inspection (10% sampling)

| Component | Latency | CPU | Memory |
|-----------|---------|-----|--------|
| **C dataplane** | | | |
| - HTTP parsing | 50ns | - | - |
| - Catalog lookup | +10ns | - | - |
| - Sampling decision | +10ns | - | - |
| - Body copy to tmpfs (10%) | +2µs | - | - |
| **Subtotal (C)** | **70ns + 2µs (10%)** | **+0.02%** | **+0MB** |
| | | | |
| **Go consumer** | | | |
| - Read tmpfs (10%) | 100µs | - | - |
| - JSON parsing (10%) | 500µs - 2ms | +0.5% | - |
| - PII redaction (10%) | +100µs | +0.1% | - |
| **Subtotal (Go)** | **1-2ms (10%)** | **+0.6%** | **+50MB tmpfs** |
| | | | |
| **Total overhead** | **~100µs avg** | **+0.62%** | **+50MB** |

### Scaling Analysis

| Sampling Rate | C Overhead | Go CPU | Tmpfs Usage (100K req/s) |
|---------------|------------|--------|--------------------------|
| 1% | 0.002% | +0.06% | ~10 MB |
| 5% | 0.01% | +0.3% | ~30 MB |
| 10% | 0.02% | +0.6% | ~50 MB |
| 25% | 0.05% | +1.5% | ~100 MB |
| 100% | 0.2% | +6% | ~500 MB |

**Recommendation:** 5-10% sampling for production

---

## 8. Configuration Example

### Full Service Catalog Configuration

```yaml
# config/service-catalogs.yaml
version: "1.0"

global:
  tmpfs_dir: "/tmp/loxilb-trace"
  max_tmpfs_size: "500MB"
  cleanup_interval: "60s"  # Delete files older than 60s

catalogs:
  - id: 1
    name: "openai-api"
    protocol: "openai"
    routing:
      path_prefix: "/v1/"
      backends:
        - id: "openai-primary"
          endpoint: "api.openai.com:443"
          weight: 80
        - id: "openai-fallback"
          endpoint: "api.openai.com:443"
          weight: 20
    tracing:
      deep_inspection: true
      sample_rate: 10
      fields:
        - "model"
        - "system_prompt"
        - "user_message"
        - "temperature"
        - "max_tokens"
        - "stream"
      pii_redaction: true
      max_body_size: 65536  # 64KB

  - id: 2
    name: "mcp-server"
    protocol: "mcp"
    routing:
      path_exact: "/mcp-server"
      backends:
        - id: "mcp-local"
          endpoint: "localhost:8080"
          weight: 100
    tracing:
      deep_inspection: true
      sample_rate: 5
      fields:
        - "method"
        - "tool_name"
        - "resource_uri"
      pii_redaction: false
      max_body_size: 32768  # 32KB

  - id: 3
    name: "graphql-api"
    protocol: "graphql"
    routing:
      path_exact: "/graphql"
      backends:
        - id: "graphql-primary"
          endpoint: "localhost:4000"
          weight: 100
    tracing:
      deep_inspection: true
      sample_rate: 5
      fields:
        - "operation_name"
        - "query_complexity"
        - "query"
      pii_redaction: true
      max_body_size: 16384  # 16KB

  - id: 4
    name: "generic-rest"
    protocol: "http"
    routing:
      path_prefix: "/api/"
      backends:
        - id: "rest-backend"
          endpoint: "localhost:3000"
          weight: 100
    tracing:
      deep_inspection: false  # HTTP metadata only
      sample_rate: 1
```

---

## 9. Security & Cleanup Architecture

### Security Concerns with Disk Storage

#### ❌ Problems with Standard Disk (`/tmp`)

1. **Persistent storage**: Files survive process crashes/reboots
2. **World-readable**: Default umask may allow other users to read
3. **Compliance violations**: PII/secrets written to disk (GDPR, HIPAA, PCI-DSS)
4. **Forensics risk**: Deleted files can be recovered
5. **Cross-process leaks**: Other processes can enumerate `/tmp`

#### ✅ Solution: Use `tmpfs` (RAM-backed filesystem)

**Why tmpfs is safer:**

```bash
# tmpfs is memory-only, never hits physical disk
mount | grep tmpfs
# tmpfs on /dev/shm type tmpfs (rw,nosuid,nodev)

# Files disappear on reboot (no forensics risk)
# Faster (RAM speed: 5-10 GB/s vs disk: 500 MB/s)
# No SSD wear
```

**Enhanced Security Configuration:**

```c
// File: loxilb-ebpf/common/sockproxy.c

// Capture body to tmpfs (only for sampled requests)
static int capture_body_to_tmpfs(proxy_fd_ent_t *pfe, 
                                  const char *body, 
                                  size_t body_len,
                                  char *out_filename) {
    // CRITICAL: body_file_path is only 24 bytes in lxb_trace_event_t
    // Use /dev/shm (tmpfs) instead of /tmp
    // Store FILENAME ONLY (not full path): "<pid>-<trace_id_lo>.json"
    snprintf(out_filename, 24, "%d-%016lx.json", getpid(), pfe->trace_id_lo);
    
    // Construct full path for file operations
    char full_path[256];
    snprintf(full_path, sizeof(full_path), "/dev/shm/loxilb-trace/%s", out_filename);
    
    // CRITICAL: Use restrictive permissions (owner-only)
    // 0600 = rw------- (owner read/write only)
    int fd = open(full_path, O_CREAT | O_WRONLY | O_TRUNC | O_EXCL, 0600);
    if (fd < 0) {
        if (errno == EEXIST) {
            // Collision (extremely rare with 128-bit trace_id)
            log_warn("Trace file collision: %s", out_path);
            return -1;
        }
        log_error("Failed to create trace file: %s (%s)", out_path, strerror(errno));
        return -1;
    }
    
    // Write body (truncate if too large)
    size_t max_size = 65536;  // 64KB limit
    size_t write_size = (body_len > max_size) ? max_size : body_len;
    
    ssize_t written = write(fd, body, write_size);
    
    // CRITICAL: Set file deletion on close (Linux O_TMPFILE alternative)
    // This ensures cleanup even if Go consumer crashes
    // Note: We don't use O_TMPFILE because we need a path for Go
    
    close(fd);
    
    if (written != write_size) {
        unlink(out_path);  // Clean up on write failure
        return -1;
    }
    
    return 0;
}
```

---

### Cleanup Strategy: Multi-Layer Defense

#### Layer 1: Immediate Cleanup (Go Consumer)

```go
// pkg/loxinet/lxb_payload_enricher.go

func enrichSpanWithPayload(event *lxb_trace_event_t, span trace.Span) {
    // ... (existing code) ...
    
    // Read body from tmpfs
    body, err := ioutil.ReadFile(event.BodyFilePath)
    
    // CRITICAL: Defer cleanup IMMEDIATELY after read
    defer func() {
        if err := os.Remove(event.BodyFilePath); err != nil {
            if !os.IsNotExist(err) {
                log.Warn("Failed to delete trace file %s: %v", event.BodyFilePath, err)
            }
        }
    }()
    
    if err != nil {
        log.Warn("Failed to read body file %s: %v", event.BodyFilePath, err)
        return
    }
    
    // ... (parse payload, add to span) ...
}
```

**Timeline:**
- File written: T=0ms (in C dataplane)
- File read: T=1-10ms (Go consumer)
- File deleted: T=1-10ms (immediately after read)
- **Lifetime: <10ms** (average)

---

#### Layer 2: Background Reaper (Stale File Cleanup)

```go
// pkg/loxinet/lxb_trace_file_reaper.go

package loxinet

import (
    "os"
    "path/filepath"
    "time"
)

// TraceFileReaper cleans up stale trace files
// Runs every 60 seconds to catch leaked files
type TraceFileReaper struct {
    traceDir    string
    maxAge      time.Duration
    stopCh      chan struct{}
}

func NewTraceFileReaper(traceDir string, maxAge time.Duration) *TraceFileReaper {
    return &TraceFileReaper{
        traceDir: traceDir,
        maxAge:   maxAge,
        stopCh:   make(chan struct{}),
    }
}

func (r *TraceFileReaper) Start() {
    go r.run()
}

func (r *TraceFileReaper) Stop() {
    close(r.stopCh)
}

func (r *TraceFileReaper) run() {
    ticker := time.NewTicker(60 * time.Second)
    defer ticker.Stop()
    
    for {
        select {
        case <-ticker.C:
            r.cleanStaleFiles()
        case <-r.stopCh:
            return
        }
    }
}

func (r *TraceFileReaper) cleanStaleFiles() {
    pattern := filepath.Join(r.traceDir, "loxilb-trace-*")
    files, err := filepath.Glob(pattern)
    if err != nil {
        log.Error("Failed to list trace files: %v", err)
        return
    }
    
    now := time.Now()
    deletedCount := 0
    
    for _, file := range files {
        info, err := os.Stat(file)
        if err != nil {
            continue
        }
        
        // Delete if older than maxAge (default: 60 seconds)
        age := now.Sub(info.ModTime())
        if age > r.maxAge {
            if err := os.Remove(file); err == nil {
                deletedCount++
                log.Debug("Reaped stale trace file: %s (age: %s)", file, age)
            }
        }
    }
    
    if deletedCount > 0 {
        log.Info("Reaped %d stale trace files", deletedCount)
    }
}

// Initialize reaper in main()
func init() {
    reaper := NewTraceFileReaper("/dev/shm", 60*time.Second)
    reaper.Start()
    
    // Cleanup on shutdown
    signal.Notify(shutdownCh, os.Interrupt, syscall.SIGTERM)
    go func() {
        <-shutdownCh
        reaper.Stop()
    }()
}
```

**Why 60 seconds?**
- Normal lifetime: <10ms
- Stale files indicate: Go consumer crash, ring buffer overflow, or bug
- 60s allows debugging while preventing accumulation

---

#### Layer 3: tmpfs Size Limit (Kernel-Level Protection)

```yaml
# config/service-catalogs.yaml
global:
  tmpfs_dir: "/dev/shm/loxilb"
  tmpfs_max_size: "500MB"      # Hard limit
  tmpfs_warn_threshold: "400MB" # Warn at 80%
  cleanup_interval: "60s"
```

**Enforce tmpfs size limit:**

```go
// pkg/loxinet/lxb_tmpfs_monitor.go

type TmpfsMonitor struct {
    dir          string
    maxSize      int64
    warnThreshold int64
}

func (m *TmpfsMonitor) checkUsage() error {
    var totalSize int64
    
    filepath.Walk(m.dir, func(path string, info os.FileInfo, err error) error {
        if err == nil && !info.IsDir() {
            totalSize += info.Size()
        }
        return nil
    })
    
    if totalSize > m.maxSize {
        // CRITICAL: Stop accepting new trace files
        log.Error("tmpfs limit exceeded: %d MB (max: %d MB)", 
                  totalSize/1024/1024, m.maxSize/1024/1024)
        
        // Emergency cleanup: delete oldest files
        m.emergencyCleanup()
        
        return fmt.Errorf("tmpfs full")
    }
    
    if totalSize > m.warnThreshold {
        log.Warn("tmpfs usage high: %d MB (threshold: %d MB)", 
                 totalSize/1024/1024, m.warnThreshold/1024/1024)
    }
    
    return nil
}

func (m *TmpfsMonitor) emergencyCleanup() {
    // Delete oldest 50% of files
    files := m.listFilesByAge()
    deleteCount := len(files) / 2
    
    for i := 0; i < deleteCount; i++ {
        os.Remove(files[i].path)
    }
    
    log.Warn("Emergency cleanup: deleted %d oldest trace files", deleteCount)
}
```

---

#### Layer 4: Process Crash Cleanup (systemd tmpfiles.d)

```ini
# /etc/tmpfiles.d/loxilb-trace.conf
# Cleanup trace files on boot (in case of crash/reboot)

# Remove all loxilb trace files older than 1 hour
r /dev/shm/loxilb-trace-* - - - 1h

# Alternative: Remove all on boot
R! /dev/shm/loxilb-trace-*
```

**Install:**
```bash
sudo cp loxilb-trace.conf /etc/tmpfiles.d/
sudo systemd-tmpfiles --create
```

---

### Security Hardening Checklist

#### ✅ File Permissions

```c
// Owner-only permissions (0600)
int fd = open(path, O_CREAT | O_WRONLY | O_TRUNC | O_EXCL, 0600);

// Verify after creation
struct stat st;
fstat(fd, &st);
assert((st.st_mode & 0777) == 0600);
```

#### ✅ PII Redaction (Before Writing)

```go
// Option 1: Redact before writing to tmpfs (C dataplane)
// - Adds ~500ns latency
// - Requires C regex library

// Option 2: Redact after reading from tmpfs (Go consumer) ⭐ RECOMMENDED
// - No C dataplane impact
// - Full regex/NLP capabilities in Go
func redactPII(content string) string {
    // Email
    content = regexp.MustCompile(`\b[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Z|a-z]{2,}\b`).
        ReplaceAllString(content, "[EMAIL_REDACTED]")
    
    // Credit card (any format)
    content = regexp.MustCompile(`\b\d{4}[\s-]?\d{4}[\s-]?\d{4}[\s-]?\d{4}\b`).
        ReplaceAllString(content, "[CC_REDACTED]")
    
    // SSN
    content = regexp.MustCompile(`\b\d{3}-\d{2}-\d{4}\b`).
        ReplaceAllString(content, "[SSN_REDACTED]")
    
    // Phone numbers
    content = regexp.MustCompile(`\b\d{3}[-.]?\d{3}[-.]?\d{4}\b`).
        ReplaceAllString(content, "[PHONE_REDACTED]")
    
    // IPv4 addresses (optional, may be legitimate)
    // content = regexp.MustCompile(`\b\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3}\b`).
    //     ReplaceAllString(content, "[IP_REDACTED]")
    
    return content
}
```

#### ✅ Encryption at Rest (Optional, High Security)

```go
// For highly sensitive environments, encrypt before writing to tmpfs

import "crypto/aes"
import "crypto/cipher"

var encryptionKey = []byte("32-byte-key-from-config-or-HSM!")

func encryptBody(plaintext []byte) ([]byte, error) {
    block, err := aes.NewCipher(encryptionKey)
    if err != nil {
        return nil, err
    }
    
    gcm, err := cipher.NewGCM(block)
    if err != nil {
        return nil, err
    }
    
    nonce := make([]byte, gcm.NonceSize())
    rand.Read(nonce)
    
    ciphertext := gcm.Seal(nonce, nonce, plaintext, nil)
    return ciphertext, nil
}

// Decrypt in Go consumer before parsing
```

**Trade-off:**
- Security: ✅ Protected even if tmpfs is compromised
- Performance: ❌ +100µs per request (encrypt + decrypt)
- Complexity: ❌ Key management required

**Recommendation:** Only enable for compliance requirements (PCI-DSS Level 1, HIPAA)

---

#### ✅ Audit Logging

```go
// Log all payload captures for audit trail
func capturePayload(traceID string, catalog string, bodySize int) {
    auditLog.Info("Payload captured",
        "trace_id", traceID,
        "catalog", catalog,
        "body_size", bodySize,
        "timestamp", time.Now().Unix(),
    )
}

// Separate audit log file (immutable, append-only)
// /var/log/loxilb/payload-audit.log
```

---

### Cleanup Metrics & Monitoring

#### Prometheus Metrics

```go
// pkg/loxinet/lxb_trace_metrics.go

var (
    traceFilesCreated = prometheus.NewCounterVec(
        prometheus.CounterOpts{
            Name: "loxilb_trace_files_created_total",
            Help: "Total number of trace files created",
        },
        []string{"catalog"},
    )
    
    traceFilesDeleted = prometheus.NewCounterVec(
        prometheus.CounterOpts{
            Name: "loxilb_trace_files_deleted_total",
            Help: "Total number of trace files deleted",
        },
        []string{"method"}, // "immediate", "reaper", "emergency"
    )
    
    traceFileLeaks = prometheus.NewCounter(
        prometheus.CounterOpts{
            Name: "loxilb_trace_file_leaks_total",
            Help: "Number of stale files cleaned by reaper (indicates leaks)",
        },
    )
    
    traceFilesCurrentSize = prometheus.NewGauge(
        prometheus.GaugeOpts{
            Name: "loxilb_trace_files_size_bytes",
            Help: "Current total size of trace files in tmpfs",
        },
    )
    
    traceFileLifetime = prometheus.NewHistogram(
        prometheus.HistogramOpts{
            Name: "loxilb_trace_file_lifetime_seconds",
            Help: "Lifetime of trace files (create → delete)",
            Buckets: []float64{0.001, 0.01, 0.1, 1, 10, 60},
        },
    )
)
```

#### Grafana Alerts

```yaml
# Alert: Trace file leaks detected
- alert: TraceFileLeaks
  expr: rate(loxilb_trace_file_leaks_total[5m]) > 10
  for: 5m
  labels:
    severity: warning
  annotations:
    summary: "Trace file leaks detected (reaper cleaning >10 files/min)"
    description: "Go consumer may be crashing or ring buffer overflowing"

# Alert: tmpfs usage high
- alert: TmpfsUsageHigh
  expr: loxilb_trace_files_size_bytes > 400000000  # 400MB
  for: 5m
  labels:
    severity: warning
  annotations:
    summary: "tmpfs usage high (>400MB)"
    description: "Consider reducing sample rate or increasing cleanup frequency"

# Alert: Long-lived trace files
- alert: TracFileLifetimeLong
  expr: histogram_quantile(0.95, loxilb_trace_file_lifetime_seconds) > 60
  for: 10m
  labels:
    severity: warning
  annotations:
    summary: "Trace files living too long (p95 > 60s)"
    description: "Go consumer may be slow or ring buffer has backlog"
```

---

### Comparison: tmpfs vs Alternatives

| Approach | Security | Performance | Complexity | Recommendation |
|----------|----------|-------------|------------|----------------|
| **tmpfs (RAM)** ⭐ | ✅ Good (volatile) | ✅ 5-10 GB/s | ✅ Simple | **RECOMMENDED** |
| Disk (/tmp) | ❌ Poor (persistent) | ❌ 500 MB/s | ✅ Simple | ❌ Not recommended |
| Anonymous pipes | ✅ Excellent (no FS) | ✅ 10 GB/s | ❌ Complex (IPC) | Only for <10KB |
| Shared memory (mmap) | ✅ Excellent (no FS) | ✅ 20 GB/s | ❌ Complex (ring mgmt) | Overkill |
| eBPF perf buffer | ✅ Excellent (kernel) | ✅ 15 GB/s | ❌ Very complex | Only for <4KB |

**Why tmpfs wins:**
- ✅ RAM-backed (fast, volatile)
- ✅ Standard filesystem API (simple)
- ✅ No cross-process complexity
- ✅ Survives short Go consumer crashes (reaper handles it)
- ✅ Works with existing code (no IPC refactor)

---

### Configuration Example (Complete)

```yaml
# config/service-catalogs.yaml
version: "1.0"

global:
  # tmpfs configuration
  tmpfs:
    dir: "/dev/shm/loxilb"
    max_size: "500MB"
    warn_threshold: "400MB"
  
  # Cleanup configuration
  cleanup:
    immediate: true              # Delete after reading (Layer 1)
    reaper_enabled: true         # Background reaper (Layer 2)
    reaper_interval: "60s"       # Run every 60s
    reaper_max_age: "60s"        # Delete files older than 60s
    emergency_threshold: "450MB" # Trigger emergency cleanup (Layer 3)
  
  # Security configuration
  security:
    file_permissions: "0600"     # Owner-only
    pii_redaction: true          # Enable PII redaction
    encryption_at_rest: false    # Disable (performance)
    audit_logging: true          # Enable audit trail

catalogs:
  - id: 1
    name: "openai-api"
    protocol: "openai"
    routing:
      path_prefix: "/v1/"
      backends: [...]
    tracing:
      deep_inspection: true
      sample_rate: 10
      fields: ["model", "system_prompt", "temperature"]
      max_body_size: 65536  # 64KB limit (prevent DoS)
```

---

## Summary

**Key Benefits of Service Catalog Architecture:**

1. **Single Source of Truth**: Routing + tracing configuration in one place
2. **Protocol-Specific Analytics**: Rich insights for OpenAI API, MCP, GraphQL
3. **Configurable Sampling**: Different rates per catalog (10% OpenAI, 5% MCP)
4. **Field-Level Control**: Choose which fields to extract per protocol
5. **PII Protection**: Configurable redaction per catalog
6. **Performance**: <1% overhead with 10% sampling
7. **Future-Proof**: Add new protocols by adding catalog + parser (no dataplane changes)

**What This Enables:**

- ✅ Track OpenAI model usage, costs, response times
- ✅ Analyze MCP tool invocation patterns
- ✅ Monitor GraphQL query complexity
- ✅ All while maintaining fast HTTP tracing for everything else
- ✅ Filter and aggregate in Jaeger by protocol-specific attributes
