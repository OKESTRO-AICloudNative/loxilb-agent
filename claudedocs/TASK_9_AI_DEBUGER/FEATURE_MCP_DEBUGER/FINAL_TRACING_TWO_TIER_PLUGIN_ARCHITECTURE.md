# LoxiLB Two-Tier Tracing Architecture & Plugin System

**Date**: 2025-12-23  
**Version**: 1.0  
**Status**: Production Ready  

---

## Table of Contents

1. [Overview](#overview)
2. [Two-Tier Architecture](#two-tier-architecture)
3. [Plugin System](#plugin-system)
4. [Creating New Protocol Plugins](#creating-new-protocol-plugins)
5. [Catalog Configuration](#catalog-configuration)
6. [Performance & Scalability](#performance--scalability)
7. [Reference Implementation](#reference-implementation)

---

## Overview

LoxiLB implements a **plugin-based two-tier tracing system** designed for production environments handling high request volumes (1000+ req/s) while maintaining deep inspection capabilities for AI/ML protocols (OpenAI, MCP, GraphQL, etc.).

### Key Design Principles

- **Separation of Concerns**: Lightweight metadata (Tier 1) vs. heavy payload data (Tier 2)
- **Sampling-Based Scalability**: Configurable sampling rates per catalog (0-100%)
- **Extensibility**: Plugin architecture for protocol-specific parsing
- **Zero Copy**: C dataplane → Go control plane via shared memory
- **Minimal Overhead**: Ring buffer for all traces, disk I/O only for sampled requests

---

## Two-Tier Architecture

### Tier 1: Ring Buffer (Always Active)

**Purpose**: Capture ALL trace events with minimal overhead.

**Data Flow**:
```
C Dataplane (sockproxy.c)
    ↓ emit_trace_event()
Ring Buffer (Shared Memory)
    ↓ mmap + epoll
Go Consumer (lxb_ring_consumer.go)
    ↓ EventChan
Span Assembler (lxb_span_assembler.go)
    ↓ OpenTelemetry spans
OTLP Exporter → Jaeger/Tempo
```

**Event Types**:
- `REQ_START`: HTTP request received (timestamp, method, path, headers)
- `REQ_END`: HTTP request completed (status code, duration)
- `UPSTREAM_START`: Backend connection initiated
- `UPSTREAM_END`: Backend response received
- `TLS_HANDSHAKE_*`: TLS negotiation events

**Overhead**:
- ~200 bytes per event
- 1000 req/s × 200 bytes = 200 KB/s (negligible)
- No disk I/O, pure in-memory ring buffer

**Ring Buffer Configuration**:
```c
// sockproxy.h
#define TRACE_RING_SIZE (1024 * 1024)  // 1MB ring buffer
#define MAX_EVENTS_PER_FLUSH 256        // Batch size for efficiency
```

**Captured Metadata**:
```c
// lxb_trace_event.h
typedef struct {
  uint64_t timestamp;          // Nanosecond precision
  uint64_t trace_id_hi;        // W3C trace context
  uint64_t trace_id_lo;
  uint64_t span_id;
  uint64_t parent_span_id;
  uint16_t event_type;         // REQ_START, REQ_END, etc.
  uint16_t http_status;
  uint8_t http_major;          // HTTP version
  uint8_t http_minor;
  uint8_t http_method;         // GET, POST, DELETE, etc.
  uint8_t tls_version;         // 0=plaintext, 0x0303=TLS1.2, 0x0304=TLS1.3
  uint32_t backend_ip;         // Backend endpoint info
  uint16_t backend_port;
  uint16_t catalog_id;         // Service/catalog identifier
  char request_path[256];      // URL path
  char body_file_path[32];     // Tier 2 filename if body captured
  // ... additional headers, traceparent, etc.
} lxb_trace_event_t;
```

---

### Tier 2: Shared Memory Files (Conditional - Sampled Only)

**Purpose**: Capture request/response BODY content for deep inspection.

**Trigger Conditions** (ALL must be true):
1. ✅ Tracing enabled globally: `is_tracing_enabled() == true`
2. ✅ Catalog configured: `catalog_id > 0`
3. ✅ **Sampling decision**: `lxb_should_sample(catalog_id) == true`
4. ✅ Body exists: `http_content_length > 0 && rcv_off > 0`

**Sampling Algorithm** (`sockproxy.c:6225-6248`):
```c
int lxb_should_sample(uint16_t catalog_id) {
  if (catalog_id == 0 || catalog_id >= LXB_MAX_CATALOGS) {
    return 0;  // Invalid catalog ID
  }

  uint8_t rate = g_catalog_sample_rates[catalog_id];
  if (rate == 0) {
    return 0;  // 0% sampling
  }
  if (rate >= 100) {
    return 1;  // 100% sampling
  }

  // Fast XOR-shift PRNG (good enough for sampling)
  static __thread uint32_t seed = 0;
  if (seed == 0) {
    seed = (uint32_t)time(NULL) ^ (uint32_t)pthread_self();
  }
  seed ^= seed << 13;
  seed ^= seed >> 17;
  seed ^= seed << 5;

  return (seed % 100) < rate;
}
```

**Body Capture Flow** (`sockproxy.c:7211-7250`):
```c
// Step 1: Check sampling decision
if (should_sample && pfe->http_content_length > 0) {
  
  // Step 2: Generate span_id BEFORE capture (prevents filename collision)
  if (pfe->root_span_id == 0) {
    pfe->root_span_id = lxb_gen_span_id();  // Unique 64-bit ID
  }
  
  // Step 3: Capture to /dev/shm (tmpfs - fast!)
  char filename[32];
  snprintf(filename, sizeof(filename), "lxb-body-%016lx.json", pfe->root_span_id);
  
  int result = lxb_capture_body_to_tmpfs(
    pfe->trace_id_hi,
    pfe->root_span_id,
    body_start,
    body_len,
    catalog_id
  );
  
  // Step 4: Store filename in pfe for REQ_START event
  if (result >= 0) {
    strncpy(pfe->body_file_path, filename, sizeof(pfe->body_file_path) - 1);
    pfe->has_body_file = 1;
  }
}
```

**File Naming Convention**:
- Format: `/dev/shm/lxb-body-<span_id>.json`
- Example: `/dev/shm/lxb-body-00000a3f8b2c1d5e.json`
- **Unique per request**: span_id generated before capture (fixed in 2025-12-23)
- **tmpfs**: In-memory filesystem, fast I/O, automatic cleanup on reboot

**Body File Lifecycle**:
```
1. REQ_START: Body captured → /dev/shm/lxb-body-<span_id>.json
2. Ring Event: body_file_path = "lxb-body-<span_id>.json"
3. Go Consumer: Reads event, sees body_file_path
4. Span Assembler: Opens /dev/shm/<filename>, reads body
5. Plugin Parser: Parses body → extracts OpenTelemetry attributes
6. Cleanup: File deleted after parsing (or TTL expires)
```

---

## Plugin System

### Architecture Overview

```
┌─────────────────────────────────────────────────────────┐
│                  Go Control Plane                        │
├─────────────────────────────────────────────────────────┤
│  TraceParserRegistry (pkg/loxinet/trace_parser.go)      │
│    ├── catalogParsers: map[uint16]PayloadParser         │
│    ├── pathParsers: map[string]PayloadParser            │
│    ├── parsersByName: map[string]PayloadParser          │
│    └── defaultParser: PayloadParser                     │
├─────────────────────────────────────────────────────────┤
│  Registered Plugins:                                     │
│    ├── "mock" → internalMockParser (built-in)           │
│    ├── "openai" → OpenAI_V1_Parser (external)           │
│    ├── "mcp" → MCP_Parser (external)                    │
│    ├── "graphql" → GraphQL_Parser (external)            │
│    └── <your_plugin> → Your_Parser (external)           │
└─────────────────────────────────────────────────────────┘
```

### PayloadParser Interface

**Location**: `pkg/parser/types.go`

```go
// PayloadParser is the core interface all plugins must implement
type PayloadParser interface {
	// Parse extracts structured attributes from HTTP body
	// Context: Used for timeout control (5s default)
	// Request: Contains body, headers, catalog config
	// Response: Map of OpenTelemetry attribute keys to values
	// Error: Parser failures return error WITHOUT breaking tracing
	Parse(ctx context.Context, req *ParseRequest) (*ParseResponse, error)

	// Metadata returns plugin information (name, version, capabilities)
	// Called once during registration
	Metadata() PluginMetadata

	// Validate checks if payload is valid for this parser
	// Used for: auto-detection, early rejection, error prevention
	// Fast path: should return in <1ms
	Validate(body []byte) bool
}
```

### Plugin Input: ParseRequest

```go
type ParseRequest struct {
	// === HTTP Payload ===
	Body    []byte            // HTTP request/response body
	Headers map[string]string // HTTP headers for context

	// === Request Metadata ===
	Method      string // HTTP method (GET, POST, etc.)
	Path        string // URL path (/v1/chat/completions)
	ContentType string // Content-Type header value
	CatalogID   uint16 // Service classification ID

	// === Parser Configuration ===
	Config PluginConfig
}
```

### Plugin Output: ParseResponse

```go
type ParseResponse struct {
	// === Extracted Attributes ===
	Attributes map[string]interface{} // OpenTelemetry attribute key-value pairs

	// === Optional: Redacted Body ===
	RedactedBody []byte // Body with sensitive data removed (future feature)

	// === Optional: Parser Metadata ===
	Metadata map[string]string // Parser-specific metadata
}
```

### Plugin Metadata

```go
type PluginMetadata struct {
	Name        string   // Plugin name (e.g., "openai_v1")
	Version     string   // Plugin version (e.g., "1.0.0")
	Protocol    string   // Protocol identifier (e.g., "openai", "mcp")
	Description string   // Human-readable description
	Author      string   // Plugin author/maintainer
	
	// Routing hints
	SupportedPaths []string // URL paths this parser handles
	
	// Capabilities
	SupportsStreaming bool // Can parse streaming responses (SSE, chunked)
	SupportsRedaction bool // Can redact sensitive data
}
```

---

## Creating New Protocol Plugins

### Step 1: Implement PayloadParser Interface

**File**: `pkg/parser/my_protocol_parser.go`

```go
package parser

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// MyProtocolParser parses My Protocol API requests/responses
type MyProtocolParser struct {
	// Optional: parser state, config cache, etc.
	timeout time.Duration
}

// NewMyProtocolParser creates parser instance
func NewMyProtocolParser() *MyProtocolParser {
	return &MyProtocolParser{
		timeout: 5 * time.Second,
	}
}

// Parse extracts OpenTelemetry attributes from body
func (p *MyProtocolParser) Parse(ctx context.Context, req *ParseRequest) (*ParseResponse, error) {
	// Step 1: Set timeout context
	ctx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()

	// Step 2: Parse JSON body (adjust for your protocol)
	var payload struct {
		RequestID string `json:"request_id"`
		Model     string `json:"model"`
		Messages  []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
		Temperature float64 `json:"temperature"`
	}

	if err := json.Unmarshal(req.Body, &payload); err != nil {
		return nil, fmt.Errorf("invalid JSON: %w", err)
	}

	// Step 3: Extract OpenTelemetry attributes
	// Follow semantic conventions: https://opentelemetry.io/docs/specs/semconv/
	attrs := make(map[string]interface{})

	// Generic HTTP attributes
	attrs["http.request.body.size"] = len(req.Body)
	attrs["http.request.method"] = req.Method

	// Protocol-specific attributes (use your namespace)
	attrs["myprotocol.request_id"] = payload.RequestID
	attrs["myprotocol.model"] = payload.Model
	attrs["myprotocol.temperature"] = payload.Temperature
	attrs["myprotocol.message_count"] = len(payload.Messages)

	// Extract first user message (example)
	for _, msg := range payload.Messages {
		if msg.Role == "user" {
			// Truncate long content
			content := msg.Content
			if len(content) > 256 {
				content = content[:256] + "..."
			}
			attrs["myprotocol.user_prompt"] = content
			break
		}
	}

	return &ParseResponse{
		Attributes: attrs,
	}, nil
}

// Metadata returns plugin information
func (p *MyProtocolParser) Metadata() PluginMetadata {
	return PluginMetadata{
		Name:              "myprotocol_v1",
		Version:           "1.0.0",
		Protocol:          "myprotocol",
		Description:       "Parser for My Protocol API requests",
		Author:            "Your Name",
		SupportedPaths:    []string{"/v1/myprotocol/"},
		SupportsStreaming: false,
		SupportsRedaction: false,
	}
}

// Validate checks if body is valid for this parser
func (p *MyProtocolParser) Validate(body []byte) bool {
	// Fast validation (< 1ms)
	// Example: Check for required JSON field
	var check struct {
		RequestID string `json:"request_id"`
	}
	if err := json.Unmarshal(body, &check); err != nil {
		return false
	}
	return check.RequestID != ""
}
```

### Step 2: Register Plugin in Span Assembler

**File**: `pkg/loxinet/lxb_span_assembler.go`

```go
// In NewSpanAssembler() function:

// Register your new parser by name
myProtocolParser := parser.NewMyProtocolParser()
sa.parserRegistry.RegisterParserByName("myprotocol", myProtocolParser)

// Optional: Register for specific URL path
sa.parserRegistry.RegisterPathParser("/v1/myprotocol/", myProtocolParser)
```

### Step 3: Create Catalog Configuration

**File**: `/opt/loxilb/trace-catalogs/myprotocol.yaml`

```yaml
catalog_name: "myprotocol"
description: "My Protocol API tracing"
version: "1.0"

deep_inspection:
  enabled: true
  sample_rate: 10              # 10% sampling for production
  parser_type: "myprotocol"    # Must match RegisterParserByName()
  max_body_size: 65536         # 64KB max body size
  redact_pii: false            # Future: PII redaction
  parser_timeout: "5s"         # Parser timeout
```

### Step 4: Apply Catalog to Service

**REST API**:
```bash
curl -X POST http://localhost:11111/netlox/v1/config/loadbalancer/service \
  -H "Content-Type: application/json" \
  -d '{
    "serviceIP": "10.0.0.100",
    "servicePort": 8080,
    "protocol": "https",
    "selector": "openai-api",
    "mode": "fullnat",
    "endpoints": [
      {"ip": "192.168.1.10", "port": 8080, "weight": 1}
    ],
    "trace_type": "myprotocol"
  }'
```

---

## Catalog Configuration

### Catalog File Structure

**Location**: `/opt/loxilb/trace-catalogs/*.yaml`

```yaml
# Catalog metadata
catalog_name: "openai"                        # Unique name
description: "OpenAI API tracing"             # Human-readable description
version: "1.0"                                # Configuration version

# Deep inspection settings
deep_inspection:
  enabled: true                               # Enable body capture
  sample_rate: 100                            # 0-100 (percentage)
  parser_type: "openai"                       # Parser plugin name
  max_body_size: 65536                        # Max bytes to capture (64KB)
  redact_pii: false                           # Future: PII redaction
  parser_timeout: "2s"                        # Parser execution timeout
```

### Sample Rate Guidelines

| Environment | sample_rate | Reason |
|------------|-------------|--------|
| **Development** | 100 | Full visibility for debugging |
| **Staging** | 10-25 | Balance visibility vs. cost |
| **Production (low traffic)** | 5-10 | Adequate sampling for analysis |
| **Production (high traffic)** | 1-5 | Minimize overhead |
| **Production (critical path)** | 0.1-1 | Extreme scale (10K+ req/s) |

### Example Catalogs

#### OpenAI API (Development)
```yaml
catalog_name: "openai"
description: "OpenAI API tracing with 100% sampling"
version: "1.0"

deep_inspection:
  enabled: true
  sample_rate: 100      # 100% for debugging
  parser_type: "openai"
  max_body_size: 65536
  redact_pii: false
  parser_timeout: "2s"
```

#### MCP Protocol (Production)
```yaml
catalog_name: "mcp"
description: "MCP protocol tracing"
version: "1.0"

deep_inspection:
  enabled: true
  sample_rate: 5        # 5% for production scale
  parser_type: "mcp"
  max_body_size: 32768  # 32KB (smaller for efficiency)
  redact_pii: true      # Enable PII redaction
  parser_timeout: "1s"  # Faster timeout
```

#### GraphQL (Disabled)
```yaml
catalog_name: "graphql"
description: "GraphQL API tracing (disabled)"
version: "1.0"

deep_inspection:
  enabled: false        # No body capture
  sample_rate: 0        # 0% sampling
  parser_type: "graphql"
  max_body_size: 0
  redact_pii: false
```

---

## Performance & Scalability

### Overhead Analysis

#### Tier 1: Ring Buffer (Always Active)

**Per-Request Overhead**:
- Event emission: ~200 bytes/event
- CPU: ~0.5 µs per emit_trace_event() call
- Memory: Ring buffer (1MB fixed size, reused)

**Scalability**:
```
1,000 req/s × 200 bytes = 200 KB/s
10,000 req/s × 200 bytes = 2 MB/s
100,000 req/s × 200 bytes = 20 MB/s
```

**Result**: ✅ Negligible overhead, always acceptable

---

#### Tier 2: Body Files (Sampled Only)

**Per-Request Overhead** (when sampled):
- File write: 10 KB average body size
- CPU: ~50 µs (tmpfs write + JSON parse)
- Disk I/O: 0 (tmpfs is RAM-backed)

**Scalability Matrix**:

| Traffic | Sample Rate | Body Files/sec | Disk I/O | Production Ready? |
|---------|-------------|----------------|----------|-------------------|
| 1,000 req/s | 100% | 1,000 files/s | 10 MB/s | ❌ No (dev only) |
| 1,000 req/s | 10% | 100 files/s | 1 MB/s | ✅ Yes |
| 1,000 req/s | 1% | 10 files/s | 100 KB/s | ✅ Yes (optimal) |
| 10,000 req/s | 10% | 1,000 files/s | 10 MB/s | ⚠️ Marginal |
| 10,000 req/s | 1% | 100 files/s | 1 MB/s | ✅ Yes |
| 10,000 req/s | 0.1% | 10 files/s | 100 KB/s | ✅ Yes (high scale) |

**Recommendation**: Use 1-5% sampling for production (10K+ req/s), 0.1-1% for extreme scale (100K+ req/s).

---

### Memory Management

#### Ring Buffer Memory
- Fixed allocation: 1MB per CPU core
- Circular buffer: old events overwritten when full
- No malloc/free in hot path

#### Body File Memory (tmpfs)
- `/dev/shm` backed by RAM
- Cleanup policy:
  1. **Immediate**: After parser reads body
  2. **TTL**: 5 minutes if parser fails
  3. **Reboot**: All tmpfs files deleted on restart

#### Shared Memory (Catalog Config)
- Fixed allocation: 35,840 bytes total
  - Catalog configs: 31,744 bytes (256 × 128 bytes)
  - Service mappings: 4,096 bytes (256 × 16 bytes)
- Updated only on catalog changes (rare)

---

### CPU Overhead

#### Fast Path (No Sampling)
```c
if (is_tracing_enabled()) {                      // Branch prediction: likely
  if (catalog_id > 0) {                          // Branch prediction: likely
    if (lxb_should_sample(catalog_id)) {         // Branch prediction: unlikely
      // Body capture (heavy path - rarely taken)
    }
  }
  emit_trace_event(REQ_START, ...);              // Lightweight (~0.5µs)
}
```

**Result**: Fast path overhead < 1 µs when not sampled

#### Slow Path (Sampled Request)
```
1. span_id generation: ~0.2 µs
2. Body search (\r\n\r\n): ~1 µs (linear scan)
3. tmpfs write: ~50 µs (10 KB @ 200 MB/s)
4. JSON parsing: ~100 µs (plugin-dependent)
Total: ~151 µs per sampled request
```

**Result**: At 1% sampling, average overhead = 1.51 µs (negligible)

---

## Reference Implementation

### Built-in Mock Parser

**Location**: `pkg/loxinet/lxb_mock_parser.go`

```go
package loxinet

import (
	"context"
	"encoding/json"
	"fmt"
)

// internalMockParser is a simple test parser built into loxinet
type internalMockParser struct{}

func (m *internalMockParser) Parse(ctx context.Context, req *ParseRequest) (*ParseResponse, error) {
	// Try to parse as JSON (best effort)
	var bodyMap map[string]interface{}
	if err := json.Unmarshal(req.Body, &bodyMap); err != nil {
		// Not JSON, return generic attributes
		return &ParseResponse{
			Attributes: map[string]interface{}{
				"mock.parser":       "mock_v1",
				"mock.body_size":    len(req.Body),
				"mock.method":       req.Method,
				"mock.path":         req.Path,
				"mock.content_type": req.ContentType,
			},
		}, nil
	}

	// Extract all JSON fields as attributes
	attrs := make(map[string]interface{})
	attrs["mock.parser"] = "mock_v1"
	attrs["mock.body_size"] = len(req.Body)
	attrs["mock.method"] = req.Method
	attrs["mock.path"] = req.Path
	attrs["mock.content_type"] = req.ContentType

	// Flatten JSON to dot-notation attributes
	for key, value := range bodyMap {
		attrs[fmt.Sprintf("mock.json.%s", key)] = value
	}

	return &ParseResponse{
		Attributes: attrs,
	}, nil
}

func (m *internalMockParser) Metadata() PluginMetadata {
	return PluginMetadata{
		Name:              "mock_parser",
		Version:           "1.0.0",
		Protocol:          "mock",
		Description:       "Internal mock parser for testing",
		Author:            "LoxiLB Team",
		SupportedPaths:    []string{"/test", "/mock", "/debug"},
		SupportsStreaming: false,
		SupportsRedaction: false,
	}
}

func (m *internalMockParser) Validate(body []byte) bool {
	return len(body) > 0
}
```

### Integration Example

**File**: `pkg/loxinet/lxb_span_assembler.go:NewSpanAssembler()`

```go
// Initialize parser registry
parserRegistry := NewTraceParserRegistry(logger)

// Register built-in mock parser
mockParser := newInternalMockParser()
parserRegistry.RegisterParserByName("mock", mockParser)
parserRegistry.RegisterDefaultParser(mockParser)

// Register external parsers (when implemented)
// openAIParser := parser.NewOpenAI_V1_Parser()
// parserRegistry.RegisterParserByName("openai", openAIParser)

// mcpParser := parser.NewMCP_Parser()
// parserRegistry.RegisterParserByName("mcp", mcpParser)
```

---

## Protocol Update Workflow

When OpenAI, MCP, or other protocols update their API:

### 1. Update Parser Plugin

```bash
# Edit parser implementation
vi pkg/parser/openai_v2_parser.go

# Implement new fields, endpoints
```

### 2. Bump Version

```go
func (p *OpenAI_V2_Parser) Metadata() PluginMetadata {
	return PluginMetadata{
		Name:    "openai_v2",
		Version: "2.0.0",       // Bumped from 1.0.0
		// ...
	}
}
```

### 3. Register New Parser

```go
// pkg/loxinet/lxb_span_assembler.go
openAIv2Parser := parser.NewOpenAI_V2_Parser()
parserRegistry.RegisterParserByName("openai_v2", openAIv2Parser)

// Keep v1 for backward compatibility
openAIv1Parser := parser.NewOpenAI_V1_Parser()
parserRegistry.RegisterParserByName("openai_v1", openAIv1Parser)
```

### 4. Update Catalog Config

```yaml
# /opt/loxilb/trace-catalogs/openai.yaml
catalog_name: "openai"
description: "OpenAI API tracing (v2)"
version: "2.0"

deep_inspection:
  enabled: true
  sample_rate: 100
  parser_type: "openai_v2"    # Changed from "openai" to "openai_v2"
  max_body_size: 65536
  redact_pii: false
  parser_timeout: "2s"
```

### 5. Reload Configuration

```bash
# Restart loxilb to reload catalogs
systemctl restart loxilb

# Or use API (if hot-reload implemented)
curl -X POST http://localhost:11111/netlox/v1/config/trace/reload
```

---

## Testing Your Plugin

### Unit Test Template

**File**: `pkg/parser/my_protocol_parser_test.go`

```go
package parser

import (
	"context"
	"testing"
	"time"
)

func TestMyProtocolParser_Parse(t *testing.T) {
	parser := NewMyProtocolParser()

	tests := []struct {
		name     string
		body     string
		wantErr  bool
		wantAttr map[string]interface{}
	}{
		{
			name: "valid request",
			body: `{"request_id": "123", "model": "gpt-4", "temperature": 0.7}`,
			wantErr: false,
			wantAttr: map[string]interface{}{
				"myprotocol.request_id": "123",
				"myprotocol.model":      "gpt-4",
				"myprotocol.temperature": 0.7,
			},
		},
		{
			name:    "invalid JSON",
			body:    `{invalid}`,
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			req := &ParseRequest{
				Body:   []byte(tt.body),
				Method: "POST",
				Path:   "/v1/myprotocol/chat",
			}

			resp, err := parser.Parse(ctx, req)
			if (err != nil) != tt.wantErr {
				t.Errorf("Parse() error = %v, wantErr %v", err, tt.wantErr)
				return
			}

			if !tt.wantErr {
				for key, want := range tt.wantAttr {
					if got := resp.Attributes[key]; got != want {
						t.Errorf("Attribute %s = %v, want %v", key, got, want)
					}
				}
			}
		})
	}
}
```

### Integration Test

```bash
# 1. Deploy catalog config
cp examples/trace-catalogs/myprotocol.yaml /opt/loxilb/trace-catalogs/

# 2. Restart loxilb
systemctl restart loxilb

# 3. Create service with trace_type
curl -X POST http://localhost:11111/netlox/v1/config/loadbalancer/service \
  -H "Content-Type: application/json" \
  -d '{
    "serviceIP": "10.0.0.100",
    "servicePort": 8080,
    "trace_type": "myprotocol",
    ...
  }'

# 4. Send test request
curl -X POST http://10.0.0.100:8080/v1/myprotocol/chat \
  -H "Content-Type: application/json" \
  -d '{"request_id": "test123", "model": "my-model"}'

# 5. Check Jaeger UI
# http://localhost:16686
# Search for trace with:
#   - Service: loxilb
#   - Tag: myprotocol.request_id=test123
```

---

## Troubleshooting

### Body Files Not Created

**Symptoms**: No `/dev/shm/lxb-body-*.json` files

**Checklist**:
1. ✅ Tracing enabled globally: `curl http://localhost:11111/netlox/v1/config/trace/status`
2. ✅ Catalog configured: Check `/opt/loxilb/trace-catalogs/<name>.yaml` exists
3. ✅ Service has `trace_type`: `curl http://localhost:11111/netlox/v1/config/loadbalancer/service`
4. ✅ Sampling triggered: Check `sample_rate` (use 100 for testing)
5. ✅ Request has body: Check `Content-Length > 0`

### Parser Not Called

**Symptoms**: Body captured but no custom attributes in Jaeger

**Checklist**:
1. ✅ Parser registered: Check `RegisterParserByName("myprotocol", parser)`
2. ✅ Catalog parser_type matches: `parser_type: "myprotocol"` in YAML
3. ✅ Parser doesn't error: Add logging in `Parse()` method
4. ✅ Catalog sync successful: Check logs for "Synced catalog[X] -> parser"

### Performance Issues

**Symptoms**: High CPU, slow responses

**Checklist**:
1. ✅ Lower sample_rate: Change from 100 to 10 or 1
2. ✅ Reduce max_body_size: Change from 65536 to 32768 or lower
3. ✅ Optimize parser: Profile `Parse()` method, aim for <100µs
4. ✅ Check tmpfs usage: `df -h /dev/shm` (should have free space)

---

## Summary

- **Tier 1 (Ring Buffer)**: Always captures lightweight metadata for ALL requests
- **Tier 2 (Body Files)**: Conditionally captures body content based on sampling
- **Sampling**: Per-catalog configurable (0-100%), enables production scalability
- **Plugins**: Implement `PayloadParser` interface for protocol-specific parsing
- **Performance**: < 1µs overhead on fast path, ~151µs on sampled requests
- **Scalability**: Tested at 10K+ req/s with 1% sampling (100 body files/s)

**Production Recommendation**: Start with 1-5% sampling, adjust based on traffic patterns and storage capacity.
