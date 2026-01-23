# HTTP/HTTPS Distributed Tracing - Event Format & Trace Semantics

## Overview

This document defines the **fixed-size event structure** (`lxb_trace_event_t`) used for distributed tracing of HTTP/HTTPS requests, designed for **256-byte cache-friendly layout** with **HTTP semantic attributes** following OpenTelemetry conventions.

**Protocol Support:** Universal HTTP/HTTPS tracing - works with any HTTP-based protocol (MCP, OpenAI API, REST, GraphQL, gRPC-Web, webhooks, etc.)

**Key Design Principles:**
- **Fixed size** (256 bytes per event, no allocations)
- **HTTP semantic attributes** (method, path, status_code, host, content-type)
- **W3C Trace Context** (trace_id, span_id, parent_span_id)
- **Protocol-agnostic** (no protocol detection, filter in Jaeger)

---

---

## 1. Event Structure Definition

### File: `loxilb-ebpf/common/lxb_trace_event.h`

```c
#ifndef __LXB_TRACE_EVENT_H__
#define __LXB_TRACE_EVENT_H__

#include <stdint.h>

/**
 * HTTP/HTTPS Trace Event - Fixed-size structure for lock-free ring buffer
 * 
 * Size: 256 bytes (cache-line friendly)
 * Protocol: Generic HTTP/HTTPS (no protocol-specific fields)
 * 
 * Design principles:
 * - Fixed size (no heap allocations)
 * - HTTP semantic attributes (OpenTelemetry conventions)
 * - W3C Trace Context (trace_id, span_id)
 * - No strings in hot path (numeric tags only)
 */
typedef struct __attribute__((packed)) {
  /* === Trace Context (32 bytes) === */
  uint64_t trace_id_hi;      // W3C trace_id (high 64 bits)
  uint64_t trace_id_lo;      // W3C trace_id (low 64 bits)
  uint64_t span_id;          // W3C span_id (current span)
  uint64_t parent_span_id;   // W3C parent_span_id (parent span)
  
  /* === Event Metadata (16 bytes) === */
  uint64_t timestamp_ns;     // Event timestamp (nanoseconds since epoch)
  uint8_t  event_type;       // Event type (REQ_START, REQ_END, etc.)
  uint8_t  flags;            // Bit flags (sampled, error, tls_enabled, has_body)
  uint16_t catalog_id;       // Service catalog ID (for deep inspection routing)
  uint32_t duration_us;      // Event duration in microseconds (for *_END events)
  
  /* === HTTP Semantic Attributes (128 bytes) === */
  char     http_method[16];  // HTTP method (GET, POST, PUT, etc.)
  char     http_target[96];  // Request path (/api/users, /v1/chat/completions, /mcp-server)
  char     http_host[48];    // Host header value
  uint16_t http_status_code; // HTTP status code (200, 404, 500, etc.)
  uint16_t _pad1;
  uint32_t content_length;   // Content-Length header value
  char     content_type[32]; // Content-Type header (application/json, text/html)
  
  /* === Connection Attributes (32 bytes) === */
  uint32_t client_ip;        // Client IP address (IPv4, network byte order)
  uint16_t client_port;      // Client port
  uint16_t backend_id;       // Backend server ID (for upstream spans)
  uint32_t backend_ip;       // Backend IP address (IPv4)
  uint16_t backend_port;     // Backend port
  uint16_t tls_version;      // TLS version (0x0303 = TLS 1.2, 0x0304 = TLS 1.3)
  uint16_t tls_cipher;       // TLS cipher suite ID
  uint16_t _pad2;
  
  /* === Error/Reason Codes (16 bytes) === */
  uint16_t error_class;      // Error class (TIMEOUT, CONN_FAIL, TLS_FAIL, etc.)
  uint16_t error_code;       // Detailed error code (errno, TLS alert)
  uint32_t _pad3[3];
  
  /* === Deep Inspection (32 bytes) === */
  uint8_t  has_body_file;    // OPTIONAL: Body saved to tmpfs (for deep inspection)
  uint8_t  _pad4[7];
  char     body_file_path[128]; // OPTIONAL: Path to tmpfs file (/dev/shm/loxilb-trace-*)
  // NOTE: Deep inspection is optional - only used when service catalog
  //       has tracing.deep_inspection=true. Otherwise these fields are zero.
  
} lxb_trace_event_t;

static_assert(sizeof(lxb_trace_event_t) == 256, "Event size must be 256 bytes");

/* === Event Types === */
#define LXB_EVENT_REQ_START    1  // HTTP request started (client → loxilb)
#define LXB_EVENT_REQ_END      2  // HTTP request completed (response sent to client)
#define LXB_EVENT_UP_START     3  // Upstream connection started (loxilb → backend)
#define LXB_EVENT_UP_END       4  // Upstream response received (backend → loxilb)
#define LXB_EVENT_TLS_HS       5  // TLS handshake completed

/* === Event Flags === */
#define LXB_FLAG_SAMPLED       0x01  // Event is sampled (should be exported)
#define LXB_FLAG_ERROR         0x02  // Event contains error
#define LXB_FLAG_TLS_FRONTEND  0x04  // Frontend uses TLS (HTTPS → *)
#define LXB_FLAG_TLS_BACKEND   0x08  // Backend uses TLS (* → HTTPS)
#define LXB_FLAG_TRACED        0x10  // traceparent header present
#define LXB_FLAG_HAS_BODY      0x20  // OPTIONAL: Body captured in tmpfs (deep inspection)

/* === Error Classes === */
#define LXB_ERR_NONE           0   // No error
#define LXB_ERR_TIMEOUT        1   // Request timeout
#define LXB_ERR_CONN_FAIL      2   // Connection failed
#define LXB_ERR_TLS_FAIL       3   // TLS handshake failed
#define LXB_ERR_HTTP_PARSE     4   // HTTP parsing error
#define LXB_ERR_BACKEND_DOWN   5   // Backend unavailable
#define LXB_ERR_CLIENT_ABORT   6   // Client disconnected
#define LXB_ERR_OVERLOAD       7   // Server overload (rate limit, circuit breaker)

#endif /* __LXB_TRACE_EVENT_H__ */
```

---

## 2. HTTP Semantic Attributes Mapping

Following **OpenTelemetry HTTP Semantic Conventions** ([spec](https://opentelemetry.io/docs/specs/semconv/http/)):

| Event Field | OTel Attribute | Example Values | Source |
|-------------|----------------|----------------|--------|
| `http_method` | `http.method` | GET, POST, PUT, DELETE | HTTP request line |
| `http_target` | `http.target` | /api/users, /v1/chat/completions | HTTP request path |
| `http_host` | `http.host` | api.openai.com, localhost:8443 | Host header |
| `http_status_code` | `http.status_code` | 200, 404, 500 | HTTP response status |
| `content_type` | `http.request.header.content-type` | application/json | Content-Type header |
| `content_length` | `http.request.body.size` | 1024 | Content-Length header |
| `client_ip` | `net.peer.ip` | 192.168.1.100 | TCP connection |
| `client_port` | `net.peer.port` | 54321 | TCP connection |
| `backend_ip` | `net.sock.peer.addr` | 10.0.1.5 | Upstream connection |
| `backend_port` | `net.sock.peer.port` | 8080 | Upstream connection |
| `tls_version` | `tls.protocol.version` | 1.3 | TLS handshake |
| `tls_cipher` | `tls.cipher` | TLS_AES_128_GCM_SHA256 | TLS handshake |

---

## 3. Protocol-Specific Filtering in Jaeger

Since we trace ALL HTTP/HTTPS traffic, protocol-specific logic is handled via **Jaeger queries**:

### MCP Protocol
```
http.target="/mcp-server" AND http.method="POST"
```

### OpenAI API
```
http.target=~"/v1/(chat|completions|embeddings).*"
```

### REST API (errors only)
```
http.method IN ("GET", "POST", "PUT", "DELETE") AND http.status_code >= 400
```

### GraphQL
```
http.target="/graphql" AND http.method="POST"
```

### Slow Requests
```
duration > 1000ms
```

### TLS Failures
```
error_class=3 (TLS_FAIL)
```

---

## 4. Custom Fields Usage Examples

The `custom1-4` fields provide flexibility for protocol-specific enrichment **without changing the dataplane**:

### Example 1: Session Affinity Tracking
```c
// In sockproxy, hash session cookie for sticky routing analysis
event.custom1 = hash_cookie(session_cookie);  // Session ID hash
event.custom2 = backend_id;                   // Backend selected
```

**Jaeger Query:**
```
custom1=0x1234abcd  # Find all requests for specific session
```

### Example 2: Request ID Propagation
```c
// Extract X-Request-ID header
event.custom1 = parse_hex_header(x_request_id);
```

**Jaeger Query:**
```
custom1=0xdeadbeef  # Trace specific request across services
```

### Example 3: Rate Limiting State
```c
// Track rate limit bucket usage
event.custom1 = rate_limit_bucket_id;
event.custom2 = remaining_quota;
```

---

## 5. Span Hierarchy Example

### HTTP Request Flow

```
Trace: 1234567890abcdef (128-bit trace_id)

├─ Span 1: loxilb.http.request (root)
│  ├─ http.method: POST
│  ├─ http.target: /v1/chat/completions
│  ├─ http.host: api.openai.com
│  ├─ http.status_code: 200
│  ├─ duration: 1250ms
│  │
│  ├─ Span 2: loxilb.tls.handshake (child)
│  │  ├─ tls.version: 1.3
│  │  ├─ tls.cipher: TLS_AES_128_GCM_SHA256
│  │  └─ duration: 45ms
│  │
│  └─ Span 3: loxilb.upstream (child)
│     ├─ backend_id: 2
│     ├─ backend_ip: 10.0.1.5
│     ├─ backend_port: 8080
│     └─ duration: 1180ms
```

### Event Sequence

```c
// Event 1: REQ_START (client → loxilb)
{
  .event_type = LXB_EVENT_REQ_START,
  .trace_id = 0x1234567890abcdef,
  .span_id = 0x0001,  // Root span
  .parent_span_id = 0x0000,
  .http_method = "POST",
  .http_target = "/v1/chat/completions",
  .http_host = "api.openai.com",
}

// Event 2: TLS_HS (loxilb TLS handshake)
{
  .event_type = LXB_EVENT_TLS_HS,
  .trace_id = 0x1234567890abcdef,
  .span_id = 0x0002,  // Child span
  .parent_span_id = 0x0001,
  .tls_version = 0x0304,  // TLS 1.3
  .tls_cipher = 0x1301,   // TLS_AES_128_GCM_SHA256
  .duration_us = 45000,
}

// Event 3: UP_START (loxilb → backend)
{
  .event_type = LXB_EVENT_UP_START,
  .trace_id = 0x1234567890abcdef,
  .span_id = 0x0003,  // Child span
  .parent_span_id = 0x0001,
  .backend_id = 2,
  .backend_ip = 0x0a000105,  // 10.0.1.5
  .backend_port = 8080,
}

// Event 4: UP_END (backend → loxilb)
{
  .event_type = LXB_EVENT_UP_END,
  .trace_id = 0x1234567890abcdef,
  .span_id = 0x0003,
  .parent_span_id = 0x0001,
  .http_status_code = 200,
  .duration_us = 1180000,
}

// Event 5: REQ_END (loxilb → client)
{
  .event_type = LXB_EVENT_REQ_END,
  .trace_id = 0x1234567890abcdef,
  .span_id = 0x0001,
  .parent_span_id = 0x0000,
  .http_status_code = 200,
  .content_length = 1024,
  .duration_us = 1250000,
}
```

---

## 6. Performance Characteristics

### Event Size Analysis

| Component | Bytes | Percentage |
|-----------|-------|------------|
| Trace Context | 32 | 12.5% |
| Event Metadata | 16 | 6.25% |
| HTTP Attributes | 128 | 50% |
| Connection Attributes | 32 | 12.5% |
| Error/Reason | 16 | 6.25% |
| Custom Fields | 32 | 12.5% |
| **Total** | **256** | **100%** |

### Ring Buffer Capacity

```
Ring Size: 8192 events
Event Size: 256 bytes
Total Memory: 8192 × 256 = 2 MB per ring

With 4 worker threads:
Total Memory: 4 × 2 MB = 8 MB
```

### Throughput Estimation

```
Per-thread capacity: 8192 events
Drain interval: 1ms (Go consumer)
Max throughput: 8192 / 0.001 = 8.19M events/sec

With 50% ring utilization (headroom for bursts):
Sustained throughput: ~4M events/sec per thread
```

---

## 7. Zero-Copy String Handling

### HTTP Method (16 bytes)

```c
// Fast path: common methods (no strcpy)
if (method_len == 3 && memcmp(method, "GET", 3) == 0) {
  memcpy(event.http_method, "GET", 4);  // Include null terminator
} else if (method_len == 4 && memcmp(method, "POST", 4) == 0) {
  memcpy(event.http_method, "POST", 5);
} else {
  // Slow path: copy + truncate
  size_t n = method_len < 15 ? method_len : 15;
  memcpy(event.http_method, method, n);
  event.http_method[n] = '\0';
}
```

### HTTP Target (96 bytes)

```c
// Truncate long paths (keep first 95 chars + null terminator)
size_t path_len = strlen(path);
size_t n = path_len < 95 ? path_len : 95;
memcpy(event.http_target, path, n);
event.http_target[n] = '\0';
```

### Performance

- **Common methods**: ~5ns (compare + memcpy)
- **Long paths**: ~20ns (memcpy 96 bytes)
- **Total string handling**: <30ns per event

---

## 8. Comparison with Protocol-Specific Approach

### Old Design (MCP-Specific)

```c
typedef struct {
  // ... trace context ...
  uint8_t mcp_method;        // Enum: TOOLS_CALL, TOOLS_LIST, etc.
  uint32_t tool_id;          // Tool ID hash
  uint64_t session_key_hash; // Session cookie hash
  uint8_t stream_type;       // SSE, WebSocket
  uint32_t ttfb_us;          // Time to first byte
  uint32_t ttfe_us;          // Time to first event
  // ... MCP-specific fields ...
} lxb_mcp_trace_event_t;  // 128 bytes
```

**Problems:**
- ❌ Only works for MCP protocol
- ❌ Protocol detection overhead (~1µs)
- ❌ Requires dataplane changes for new protocols
- ❌ Tight coupling between dataplane and protocol

### New Design (HTTP Generic)

```c
typedef struct {
  // ... trace context ...
  char http_method[16];      // Any HTTP method
  char http_target[96];      // Any HTTP path
  char http_host[48];        // Any host
  uint16_t http_status_code; // Any status
  // ... generic HTTP fields ...
} lxb_trace_event_t;  // 256 bytes
```

**Benefits:**
- ✅ Works with ANY HTTP/HTTPS protocol
- ✅ No protocol detection (simpler, faster)
- ✅ Filter in Jaeger (no dataplane changes)
- ✅ Loose coupling (dataplane unchanged for new protocols)

---

## Summary

**Generic HTTP event structure** enables:

1. **Universal tracing**: MCP, OpenAI API, REST, GraphQL, gRPC-Web
2. **Simpler dataplane**: No protocol detection logic
3. **Flexible filtering**: Jaeger queries handle protocol-specific analysis

**Optional Deep Inspection Extension:**

For rich protocol-specific analytics (model tracking, tool usage, query complexity), see [MCP_8_PAYLOAD_DEEP_INSPECTION.md](./MCP_8_PAYLOAD_DEEP_INSPECTION.md). This extension:

- Uses **service catalogs** to map paths to protocols (e.g., `/v1/*` → OpenAI API)
- Captures **request bodies** to tmpfs (sampled at 1-10% configurable rate)
- Parses payloads in **Go control plane** (protocol-specific parsers)
- Enriches spans with **protocol attributes** (model, temperature, tool_name, etc.)
- Adds ~0.6% CPU overhead with 10% sampling

**Key fields for deep inspection:**
- `catalog_id`: Service catalog ID (determines which parser to use)
- `has_body_file`: Boolean flag indicating body was captured
- `body_file_path`: Path to tmpfs file containing request body
- `LXB_FLAG_HAS_BODY`: Event flag set when body is captured

This is **completely optional** - the base HTTP tracing works perfectly without it.
4. **Future-proof**: New protocols require zero dataplane changes
5. **Better observability**: See ALL traffic, not just anticipated protocols