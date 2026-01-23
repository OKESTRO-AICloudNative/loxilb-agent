# LoxiLB Tracing Quick Reference: L4 vs L7

## Overview

LoxiLB supports two levels of distributed tracing:

| Feature | **L4 Tracing** | **L7 Tracing** |
|---------|---------------|---------------|
| **Scope** | Connection-level (TCP/SCTP/UDP) | Application-level (HTTP/HTTPS) |
| **Protocols** | TCP, SCTP, UDP | HTTP/1.1, HTTP/2, HTTPS, WebSocket |
| **What's Traced** | Connection lifecycle, state changes | HTTP requests, responses, protocol details |
| **Parser Support** | N/A (raw L4 events) | OpenAI API, MCP, GraphQL, Mock |
| **Use Cases** | Network debugging, connection tracking | API monitoring, AI workload observability |
| **Overhead** | ~0.1-3% CPU | ~1-5% CPU (depends on body capture) |

---

## L4 Tracing (TCP/SCTP/UDP)

### Commands

```bash
# Enable with sampling rate
loxicmd create l4trace --sampling 100

# Get status and statistics
loxicmd get l4trace

# Update sampling rate
loxicmd set l4trace-sampling --rate 50

# Reset statistics
loxicmd reset l4trace-stats

# Disable tracing
loxicmd delete l4trace
```

### What Gets Traced

- **Connection Events**:
  - NEW: First packet seen
  - ESTABLISHED: 3-way handshake complete (TCP) or bidirectional traffic (UDP)
  - CLOSED: Clean FIN or l4fin received
  - TIMEOUT: Inactivity timeout
  - RESET: RST (TCP) or ABORT (SCTP)
  - ERROR: Malformed packets

- **Statistics by Protocol**:
  - `tcp_events`: TCP SYN/ACK/FIN/RST
  - `sctp_events`: SCTP INIT/ESTABLISHED/SHUTDOWN
  - `udp_events`: UDP pseudo-connection state changes

- **Metadata**:
  - Source/destination IP:port
  - Protocol (TCP=6, UDP=17, SCTP=132)
  - Bytes sent/received
  - Connection duration
  - Span ID and Trace ID

### Example Output

```
=== L4 Connection Tracing Status ===
Enabled:         true
Sampling Rate:   100%
Config Version:  3

=== Statistics ===
Total Events:    15234
Sampled Events:  15234
Dropped Events:  12
TCP Events:      12500
SCTP Events:     2734
UDP Events:      5678

=== Connection Lifecycle ===
New:             1523
Established:     1520
Closed (Clean):  1450
Closed (Timeout):45
Closed (Reset):  28
Errors:          2
```

### Jaeger Traces

- **Service**: `loxilb`
- **Operations**: `tcp_connection`, `udp_connection`, `sctp_connection`
- **Tags**: 
  - `protocol`: TCP/UDP/SCTP
  - `src_ip`, `src_port`
  - `dst_ip`, `dst_port`
  - `state`: NEW/ESTABLISHED/CLOSED
  - `bytes_sent`, `bytes_received`

---

## L7 Tracing (HTTP/HTTPS/MCP/AI)

### Commands

```bash
# Configure OTLP endpoint
loxicmd set trace otlp --endpoint=localhost:4318 --protocol=http --use-tls=false

# Enable HTTP/HTTPS tracing
loxicmd set trace enable

# Get trace status
loxicmd get trace status

# List available parsers
loxicmd get trace parsers

# List loaded catalogs
loxicmd get trace catalogs

# Get OTLP configuration
loxicmd get trace otlp

# Assign parser to catalog
loxicmd set trace catalog-parser --catalog-id=1 --parser=openai

# Get catalog parser mapping
loxicmd get trace catalog-parser --catalog-id=1

# Disable tracing
loxicmd set trace disable
```

### What Gets Traced

- **HTTP Request/Response**:
  - Method (GET, POST, PUT, DELETE)
  - URL path and query parameters
  - Headers (selected, PII-redacted if enabled)
  - Status code
  - Request/response body (up to max_body_size)
  - Duration (backend latency, total time)

- **Protocol-Specific (via Parsers)**:
  - **OpenAI**: Model name, tokens (prompt/completion/total), streaming, function calls
  - **MCP**: JSON-RPC method, tool calls, prompt requests, resource access
  - **Mock**: Generic JSON field extraction for testing

- **Metadata**:
  - Catalog ID and name
  - Parser type used
  - Sampling decision
  - Client IP, VIP, backend IP
  - Connection reuse, HTTP/2 stream ID

### Example Output

```
=== HTTP/HTTPS Tracing Status ===
Enabled:         true
Ring Buffer:     16384 slots, 1234 events, 12 overflows
OTLP Endpoint:   localhost:4318 (http)
OTLP Connected:  true

=== Statistics ===
Total Requests:  5678
Traced Requests: 5678 (100% sampling)
Parsed Requests: 4567
Parser Errors:   23
OTLP Exports:    5655 (99.5% success rate)
```

### Jaeger Traces

- **Service**: `loxilb`
- **Operations**: `http_request`, `openai_completion`, `mcp_request`
- **Spans**:
  - `proxy_request` (parent span)
  - `backend_call` (child span)
  - `parser_analysis` (child span, if deep inspection enabled)

- **Tags**:
  - `http.method`: GET/POST/etc
  - `http.url`: Request path
  - `http.status_code`: 200/404/etc
  - `catalog`: Catalog name (e.g., "openai")
  - `parser`: Parser used (e.g., "openai")
  - `protocol`: "HTTP/1.1" or "HTTP/2"
  - Protocol-specific tags:
    - **OpenAI**: `ai.model`, `ai.tokens.prompt`, `ai.tokens.completion`, `ai.streaming`
    - **MCP**: `mcp.method`, `mcp.tool`, `mcp.prompt_id`

### Catalog Configuration

Trace catalogs are YAML files in `/etc/loxilb/trace-catalogs/`:

```yaml
catalog_name: "openai"
description: "OpenAI API tracing with 100% sampling"
version: "1.0"

deep_inspection:
  enabled: true
  sample_rate: 100           # 0-100 percent
  parser_type: "openai"      # openai, mcp, mock
  max_body_size: 65536       # Bytes
  redact_pii: false          # PII redaction
  parser_timeout: "2s"       # Parser execution timeout
```

---

## Combined Usage

You can enable **both L4 and L7 tracing simultaneously** for complete visibility:

```bash
# Enable L4 tracing (connection-level)
loxicmd create l4trace --sampling 100

# Configure OTLP endpoint
loxicmd set trace otlp --endpoint=localhost:4318 --protocol=http

# Enable L7 tracing (application-level)
loxicmd set trace enable

# Check both statuses
loxicmd get l4trace
loxicmd get trace status
```

### Why Use Both?

| Scenario | L4 Tracing | L7 Tracing | Use Case |
|----------|-----------|-----------|----------|
| **Network Issues** | ✅ | ❌ | TCP resets, timeouts, connection drops |
| **API Debugging** | ❌ | ✅ | HTTP errors, slow endpoints, payload inspection |
| **Full Visibility** | ✅ | ✅ | Correlate connection issues with application errors |
| **Production** | ✅ (5% sampling) | ✅ (10% sampling) | Low-overhead monitoring |

---

## Test Scripts

### L4 Tracing Test
```bash
./test_l4trace_quick.sh
```

**Features**:
- Enables L4 tracing
- Shows TCP/UDP/SCTP statistics
- Demonstrates sampling rate changes
- Resets and checks statistics
- Disables tracing

### L7 Tracing Test
```bash
./test_l7trace_quick.sh
```

**Features**:
- Configures OTLP endpoint
- Enables HTTP/HTTPS tracing
- Lists available parsers (OpenAI, MCP, Mock)
- Shows loaded trace catalogs
- Demonstrates trace export to Jaeger
- Disables tracing

---

## Performance Comparison

| Metric | L4 Tracing | L7 Tracing |
|--------|-----------|-----------|
| **CPU Overhead** | 0.5-3% | 1-5% |
| **Memory** | 2-5 MB | 10-50 MB |
| **Events/sec** | 50,000+ | 5,000-10,000 |
| **Latency Impact** | < 1 µs | 10-100 µs |
| **Body Capture** | No | Yes (configurable) |
| **Parser Execution** | No | Yes (async) |

---

## Production Recommendations

### L4 Tracing
```bash
# Enable with 5% sampling for production
loxicmd create l4trace --sampling 5

# Monitor dropped events (should be < 1%)
loxicmd get l4trace | grep "Dropped Events"

# Increase sampling during incidents
loxicmd set l4trace-sampling --rate 100
```

### L7 Tracing
```bash
# Configure OTLP with TLS
loxicmd set trace otlp \
  --endpoint=jaeger.example.com:4317 \
  --protocol=grpc \
  --use-tls=true \
  --header="Authorization=Bearer <token>"

# Enable tracing
loxicmd set trace enable

# Set per-catalog sampling in YAML
# /etc/loxilb/trace-catalogs/openai.yaml:
#   deep_inspection:
#     sample_rate: 10  # 10% sampling for production
```

---

## Troubleshooting

### L4 Tracing

| Issue | Check | Fix |
|-------|-------|-----|
| No events | `loxicmd get l4trace` | Ensure sampling > 0 and traffic exists |
| High dropped events | Check ring buffer size | Reduce sampling rate |
| Not in Jaeger | Check OTLP config | Verify Jaeger is running |

### L7 Tracing

| Issue | Check | Fix |
|-------|-------|-----|
| No traces | `loxicmd get trace status` | Enable tracing, check OTLP endpoint |
| Parser errors | `loxicmd get trace catalogs` | Verify parser_type matches traffic |
| High CPU | Check body capture size | Reduce max_body_size in catalog |
| TLS errors | `loxicmd get trace otlp` | Check TLS settings, certificates |

---

## Example Workflows

### Debugging Slow API
```bash
# 1. Enable both L4 and L7 tracing
loxicmd create l4trace --sampling 100
loxicmd set trace enable

# 2. Generate problematic traffic
curl -X POST http://loxilb-vip:8080/v1/chat/completions ...

# 3. Check L4 connection stats
loxicmd get l4trace  # Look for timeouts, resets

# 4. Check L7 request details
# View in Jaeger UI: http://localhost:16686
# - Find slow spans (backend_call > 1s)
# - Check http.status_code tags
# - Inspect request/response payloads

# 5. Disable tracing
loxicmd delete l4trace
loxicmd set trace disable
```

### Production Monitoring
```bash
# 1. Enable with low sampling
loxicmd create l4trace --sampling 5
loxicmd set trace enable  # Uses catalog sample_rate

# 2. Monitor periodically
watch -n 30 "loxicmd get l4trace && loxicmd get trace status"

# 3. Adjust dynamically during incidents
loxicmd set l4trace-sampling --rate 100  # Full L4 tracing
# L7 sampling controlled per-catalog in YAML
```

---

## See Also

- [L4_TRACE_LOXICMD_REFERENCE.md](L4_TRACE_LOXICMD_REFERENCE.md) - L4 command details
- [L4_TRACING_TEST_GUIDE.md](L4_TRACING_TEST_GUIDE.md) - Comprehensive L4 testing
- [UDP_L4_TRACING_QUICK_REFERENCE.md](UDP_L4_TRACING_QUICK_REFERENCE.md) - UDP-specific details
- API Documentation: `/config/l4trace/*` and `/config/trace/*` endpoints
