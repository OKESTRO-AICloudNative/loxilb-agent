# 05: Code Reference - File Locations & Dependencies (C-Based)

**⚠️ C-Based Implementation**: This document describes file locations for the C implementation integrated with `sockproxy.c`.

---

## File Structure

```
loxilb-enterprise/
├── loxilb-ebpf/
│   └── common/                      # C data plane (sockproxy)
│       ├── sockproxy.c              # MODIFY: Add token counting + rate limiting
│       ├── sockproxy.h              # MODIFY: Add tenant_id field to proxy_fd_ent
│       ├── sockproxy_token.h        # NEW: Token counting & rate limiting API (200 lines)
│       ├── sockproxy_ratelimit.c    # NEW: hiredis-based rate limiter (350 lines)
│       ├── token_counter_cgo.go     # NEW: CGo wrapper for tiktoken-go (150 lines)
│       ├── libtoken_counter.a       # NEW: Compiled static library (~5MB)
│       ├── libtoken_counter.h       # NEW: Auto-generated C header
│       └── Makefile                 # MODIFY: Add libtoken_counter.a + hiredis
│
├── api/
│   ├── restapi/
│   │   └── handler/
│   │       └── ratelimit.go         # NEW: Go API for configuration (200 lines)
│   └── prometheus/
│       └── prometheus.go            # MODIFY: Add rate limit metrics (50 lines)
│
├── /etc/loxilb/
│   └── rate-limits.yaml             # OPTIONAL: Configuration file (Redis is primary)
│
└── go.mod                           # MODIFY: Add go-redis dependency (Go API only)
```

---

## New C Files (Data Plane)

### 1. `loxilb-ebpf/common/sockproxy_token.h` (200 lines)

**Purpose**: C header defining token counting and rate limiting API

**Key Structures**:
```c
typedef struct token_count_result {
  int token_count;
  int error;
  char error_msg[128];
} token_count_result_t;

typedef struct rate_limit_result {
  int allowed;
  int tokens_consumed;
  int tokens_remaining;
  uint64_t retry_after_ms;
  int error;
  char error_msg[128];
} rate_limit_result_t;
```

**Key Functions**:
```c
// Token counting
int token_counter_init(void);
int token_count_openai(const char *text, size_t len, const char *model, 
                        token_count_result_t *result);
int token_count_estimate(const char *text, size_t len, token_count_result_t *result);
void token_counter_destroy(void);

// Rate limiting
int rate_limit_init(const char *redis_host, int redis_port);
int rate_limit_check(const char *tenant_id, int token_count, 
                     rate_limit_result_t *result);
int rate_limit_get_usage(const char *tenant_id, rate_limit_result_t *result);
void rate_limit_destroy(void);
```

**Location in Code**: New file (create from scratch)

**Dependencies**: None (pure C header)

---

### 2. `loxilb-ebpf/common/token_counter_cgo.go` (150 lines)

**Purpose**: CGo wrapper exposing tiktoken-go as C functions

**Key Exports** (C-callable Go functions):
```go
//export token_counter_init
func token_counter_init() C.int

//export token_count_openai
func token_count_openai(text *C.char, textLen C.size_t, model *C.char, 
                         result *C.token_count_result_t) C.int

//export token_count_estimate
func token_count_estimate(text *C.char, textLen C.size_t, 
                          result *C.token_count_result_t) C.int

//export token_counter_destroy
func token_counter_destroy()
```

**Compilation**:
```bash
go build -buildmode=c-archive -o libtoken_counter.a token_counter_cgo.go
# Produces:
#   - libtoken_counter.a (static library, ~5MB)
#   - libtoken_counter.h (auto-generated C header)
```

**Dependencies**:
- `github.com/pkoukk/tiktoken-go@v0.1.6` (tokenizer)

---

### 3. `loxilb-ebpf/common/sockproxy_ratelimit.c` (350 lines)

**Purpose**: Redis-backed rate limiter using hiredis C client

**Key Functions**:
```c
int rate_limit_init(const char *redis_host, int redis_port)
{
  // Initialize Redis connection with timeout
  // Connect to Redis server (localhost:6379 by default)
  // Test connection with PING
  // Return 0 on success, -1 on error
}

int rate_limit_check(const char *tenant_id, int token_count, 
                     rate_limit_result_t *result)
{
  // Build Redis key: "ratelimit:{tenant_id}"
  // Load tenant config from: "ratelimit:config:{tenant_id}"
  // Execute Lua script for atomic token bucket check
  // Parse result: allowed, tokens_remaining, tokens_consumed
  // Calculate retry_after_ms if rate limited
  // Return 0 on success, -1 on Redis error
}
```

**Redis Lua Script** (Embedded in C):
```c
static const char *RATE_LIMIT_LUA = 
  "local key = KEYS[1]\n"
  "local capacity = tonumber(ARGV[1])\n"
  "local refill_rate = tonumber(ARGV[2])\n"
  "local requested = tonumber(ARGV[3])\n"
  "local now = tonumber(ARGV[4])\n"
  "\n"
  "local bucket = redis.call('HMGET', key, 'tokens', 'last_update')\n"
  "local tokens = tonumber(bucket[1]) or capacity\n"
  "local last_update = tonumber(bucket[2]) or now\n"
  "\n"
  "local elapsed = now - last_update\n"
  "tokens = math.min(capacity, tokens + (elapsed * refill_rate))\n"
  "\n"
  "if tokens >= requested then\n"
  "  tokens = tokens - requested\n"
  "  redis.call('HMSET', key, 'tokens', tokens, 'last_update', now)\n"
  "  redis.call('EXPIRE', key, 3600)\n"
  "  return {1, tokens, requested}\n"
  "else\n"
  "  return {0, tokens, 0}\n"
  "end\n";
```

**Dependencies**:
- `libhiredis-dev` (Redis C client)

**Redis Schema**:
```
Configuration (Persistent):
  Key: "ratelimit:config:{tenant_id}"
  Value: JSON string, e.g., '{"tpm":100000,"burst":1.5}'
  TTL: None (persistent)

Runtime State (Auto-expiring):
  Key: "ratelimit:{tenant_id}"
  Value: Hash with fields:
    - tokens: Current token count in bucket (int)
    - last_update: Unix timestamp of last refill (int)
  TTL: 3600 seconds (1 hour idle timeout)

Metrics (Optional):
  Key: "ratelimit:metrics:{tenant_id}"
  Value: Hash with counters:
    - requests_allowed
    - requests_denied
    - tokens_consumed
  TTL: None (persistent)
```

---

## Modified C Files (Data Plane)

### 4. `loxilb-ebpf/common/sockproxy.c`

**Modifications** (~100 lines added):

#### 4.1 Add Include
```c
// Line ~40 (after existing includes)
#include "sockproxy_token.h"
```

#### 4.2 Initialize in proxy_main()
```c
// Line ~4321 (in proxy_main function)
int proxy_main(sockmap_cb_t sockmap_cb, int ktls_enabled)
{
  // ... existing code ...
  
  // NEW: Initialize token counter
  if (token_counter_init() != 0) {
    log_error("Failed to initialize token counter");
    return -1;
  }
  
  // NEW: Initialize rate limiter
  if (rate_limit_init("127.0.0.1", 6379) != 0) {
    log_warn("Failed to initialize rate limiter (Redis unavailable)");
  }
  
  // ... existing code ...
}
```

#### 4.3 Add Token Counting in extract_llm_prefix()
```c
// Line ~3400 (in extract_llm_prefix function)
static int extract_llm_prefix(const char *json_body, size_t len, 
                               llm_prefix_key_t *prefix_key)
{
  // ... existing JSON parsing code ...
  
  // NEW: Token counting
  token_count_result_t token_result;
  if (token_count_openai(json_body, len, model, &token_result) == 0) {
    log_debug("Request tokens: %d", token_result.token_count);
    
    // NEW: Rate limiting check
    rate_limit_result_t rl_result;
    if (rate_limit_check(tenant_id, token_result.token_count, &rl_result) == 0) {
      if (!rl_result.allowed) {
        send_rate_limit_error(pfe, tenant_id, &rl_result);
        return -1;
      }
    }
  }
  
  // ... existing CHWBL routing code ...
}
```

#### 4.4 Add HTTP 429 Response Function
```c
// NEW function (add after extract_llm_prefix)
static void
send_rate_limit_error(proxy_fd_ent_t *pfe, const char *tenant_id,
                       rate_limit_result_t *rl_result)
{
  char response[1024];
  int response_len;
  
  response_len = snprintf(response, sizeof(response),
    "HTTP/1.1 429 Too Many Requests\r\n"
    "Content-Type: application/json\r\n"
    "Retry-After: %lu\r\n"
    "X-RateLimit-Remaining: %d\r\n"
    "Connection: close\r\n"
    "Content-Length: 117\r\n"
    "\r\n"
    "{\"error\":{\"message\":\"Rate limit exceeded for tenant %s\","
    "\"type\":\"rate_limit_error\",\"code\":429}}",
    rl_result->retry_after_ms / 1000,
    rl_result->tokens_remaining,
    tenant_id);
  
  if (pfe->ssl) {
    SSL_write(pfe->ssl, response, response_len);
  } else {
    send(pfe->fd, response, response_len, 0);
  }
  
  proxy_release_fd_ctx(pfe, 1);
}
```

#### 4.5 Extract Tenant ID from Header
```c
// Line ~3309 (in handle_header_val function)
int handle_header_val(llhttp_t *parser, const char *at, size_t length)
{
  proxy_fd_ent_t *pfe = (proxy_fd_ent_t *)parser->data;
  
  // ... existing code ...
  
  // NEW: Extract X-Tenant-ID header
  if (strncasecmp(pfe->last_header_name, "X-Tenant-ID", 11) == 0) {
    int copy_len = (length < sizeof(pfe->tenant_id)-1) ? 
                   length : sizeof(pfe->tenant_id)-1;
    memcpy(pfe->tenant_id, at, copy_len);
    pfe->tenant_id[copy_len] = '\0';
    log_debug("Tenant ID extracted: %s", pfe->tenant_id);
  }
  
  // ... existing code ...
}
```

---

### 5. `loxilb-ebpf/common/sockproxy.h`

**Modifications** (~5 lines added):

```c
// Line ~200 (in struct proxy_fd_ent)
struct proxy_fd_ent {
  // ... existing fields ...
  
  char tenant_id[128];  // NEW: Tenant identifier from X-Tenant-ID header
  
  // ... existing fields ...
};
```

---

### 6. `loxilb-ebpf/common/Makefile`

**Modifications** (~10 lines added):

```makefile
# Add dependencies
LDFLAGS += -L. -lhiredis -lpthread

# Build libtoken_counter.a (CGo static library)
libtoken_counter.a: token_counter_cgo.go
	go build -buildmode=c-archive -o libtoken_counter.a token_counter_cgo.go

# Build rate limiter
sockproxy_ratelimit.o: sockproxy_ratelimit.c sockproxy_token.h
	$(CC) $(CFLAGS) -c sockproxy_ratelimit.c -o sockproxy_ratelimit.o

# Link sockproxy with token counter and rate limiter
sockproxy: sockproxy.o sockproxy_ratelimit.o libtoken_counter.a
	$(CC) $^ $(LDFLAGS) -lssl -lcrypto -o $@

# Clean
clean:
	rm -f *.o sockproxy libtoken_counter.a libtoken_counter.h
```

---

## New Go Files (Control Plane)

### 7. `api/restapi/handler/ratelimit.go` (200 lines)

**Purpose**: Go REST API for rate limit configuration (control plane only)

**Key Functions**:
```go
func InitRateLimitConfig()
func ConfigureRateLimit(params operations.PostConfigRatelimitParams) middleware.Responder
func GetRateLimit(params operations.GetConfigRatelimitTenantIDParams) middleware.Responder
func DeleteRateLimit(params operations.DeleteConfigRatelimitTenantIDParams) middleware.Responder
```

**REST Endpoints**:
```
POST   /config/ratelimit          # Create/update rate limit config
GET    /config/ratelimit/{id}     # Get tenant rate limit
DELETE /config/ratelimit/{id}     # Delete rate limit config
GET    /config/ratelimit          # List all configs
```

**Dependencies**:
- `github.com/go-redis/redis/v8` (Redis client for Go API)

**Note**: This is **configuration only** - not in data path. Go API writes config to Redis, sockproxy.c reads config from Redis.

---

### 8. `api/prometheus/prometheus.go`

**Modifications** (~50 lines added):

```go
// Add new metrics collectors
var (
    rateLimitRequestsTotal = promauto.NewCounterVec(
        prometheus.CounterOpts{
            Name: "loxilb_ratelimit_requests_total",
            Help: "Total rate limit checks by tenant and status",
        },
        []string{"tenant_id", "status"},  // status = "allowed" | "denied"
    )
    
    rateLimitTokensConsumed = promauto.NewCounterVec(
        prometheus.CounterOpts{
            Name: "loxilb_ratelimit_tokens_consumed_total",
            Help: "Total tokens consumed by tenant",
        },
        []string{"tenant_id"},
    )
    
    rateLimitCheckDuration = promauto.NewHistogram(
        prometheus.HistogramOpts{
            Name: "loxilb_ratelimit_check_duration_seconds",
            Help: "Rate limit check latency",
            Buckets: []float64{0.0001, 0.0005, 0.001, 0.002, 0.005, 0.01},
        },
    )
)

// Background goroutine reads rate limit metrics from shared memory
func readRateLimitMetricsFromShm() {
    // Read from shared memory ring buffer (written by sockproxy.c)
    // Update Prometheus counters/histograms
    // This avoids CGo calls in data path
}
```

**Note**: Metrics are collected via **shared memory** (not CGo) to avoid data path overhead.

---

## Dependencies

### System Dependencies (Ubuntu/Debian)

```bash
# Install hiredis (Redis C client)
apt-get install -y libhiredis-dev

# Install Redis server (for testing)
apt-get install -y redis-server

# Install Go 1.21+ (for CGo wrapper compilation)
apt-get install -y golang-1.21
```

### Go Dependencies (go.mod)

```go
require (
    github.com/pkoukk/tiktoken-go v0.1.6          // Tokenizer (CGo wrapper only)
    github.com/go-redis/redis/v8 v8.11.5          // Redis client (Go API only)
    github.com/prometheus/client_golang v1.17.0   // Metrics (Go API only)
)
```

**Note**: tiktoken-go is only used during **compilation** (compiled into libtoken_counter.a). It's **not** a runtime dependency for sockproxy.c.

---

## Compilation & Build

### 1. Build libtoken_counter.a (One-time)

```bash
cd loxilb-ebpf/common/

# Install Go dependency
go get github.com/pkoukk/tiktoken-go@v0.1.6

# Compile CGo wrapper as static library
go build -buildmode=c-archive -o libtoken_counter.a token_counter_cgo.go

# Verify library was created
ls -lh libtoken_counter.a
# Should be ~5MB
```

### 2. Build sockproxy with Rate Limiting

```bash
cd loxilb-ebpf/common/

# Build all (Makefile handles dependencies)
make clean
make

# This will:
# 1. Build libtoken_counter.a (if not already built)
# 2. Compile sockproxy_ratelimit.c
# 3. Link sockproxy with libtoken_counter.a + libhiredis
```

### 3. Build loxilb (Full System)

```bash
cd loxilb-enterprise/

# Build loxilb with new rate limiting support
make

# Run loxilb
./loxilb --loxilb-url=http://127.0.0.1:11111
```

---

## Runtime Configuration

### 1. Start Redis

```bash
# Start Redis server
redis-server --daemonize yes

# Verify Redis is running
redis-cli ping
# Should return: PONG
```

### 2. Configure Tenant Rate Limits (via Go API)

```bash
# Set rate limit for tenant "zone-1"
curl -X POST http://localhost:11111/config/ratelimit \
  -H "Content-Type: application/json" \
  -d '{
    "tenant_id": "zone-1",
    "tpm": 100000,
    "burst": 1.5
  }'

# Get tenant rate limit
curl http://localhost:11111/config/ratelimit/zone-1

# Delete rate limit
curl -X DELETE http://localhost:11111/config/ratelimit/zone-1
```

### 3. Test Rate Limiting

```bash
# Send AI request with tenant header
curl -X POST http://localhost:8080/v1/chat/completions \
  -H "Content-Type: application/json" \
  -H "X-Tenant-ID: zone-1" \
  -d '{
    "model": "gpt-4",
    "messages": [{"role": "user", "content": "Hello"}]
  }'

# If rate limit exceeded, you'll get:
# HTTP/1.1 429 Too Many Requests
# Retry-After: 15
# {"error":{"message":"Rate limit exceeded","type":"rate_limit_error","code":429}}
```

---

## Integration with Existing Features

### P0.3 Conversation Tracking
- **File**: `sockproxy.c` already has `conversation_mapping_t`
- **Integration**: Use `conversation_id` as part of rate limit key for per-conversation quotas

### P1.2 CHWBL Routing
- **File**: `sockproxy.c` already has `extract_llm_prefix()` and `chwbl_ring_lookup()`
- **Integration**: Token counting happens **before** CHWBL endpoint selection (same code path)

### P2 GPU-Aware Load Balancing
- **File**: `sockproxy.c` already has `is_endpoint_healthy()`
- **Integration**: Rate limiting happens **before** endpoint health checks (fail-fast)

---

## File Size Summary

| File | Lines | Size | Type |
|------|-------|------|------|
| `sockproxy_token.h` | 200 | 8 KB | C header |
| `token_counter_cgo.go` | 150 | 5 KB | Go (CGo wrapper) |
| `libtoken_counter.a` | - | 5 MB | Static library |
| `sockproxy_ratelimit.c` | 350 | 15 KB | C source |
| `sockproxy.c` (modified) | +100 | +5 KB | C source |
| `sockproxy.h` (modified) | +5 | +0.2 KB | C header |
| `Makefile` (modified) | +10 | +0.5 KB | Makefile |
| `api/restapi/handler/ratelimit.go` | 200 | 8 KB | Go (API) |
| `api/prometheus/prometheus.go` (modified) | +50 | +2 KB | Go (metrics) |
| **TOTAL NEW CODE** | **~1000** | **~50 KB** | Mixed |

**Static Library**: libtoken_counter.a is ~5MB but only linked once (not counted in "new code")

---

## Summary

This C-based implementation:

✅ **Zero-copy integration** - Token counting in existing HTTP parsing path  
✅ **Zero CGo overhead** - Static library linked at compile time  
✅ **Minimal code changes** - ~100 lines modified in sockproxy.c  
✅ **Redis-backed state** - Distributed, persistent, atomic operations  
✅ **Go API for config** - Control plane only (not in data path)  
✅ **Prometheus metrics** - Shared memory (no CGo in data path)  

**Next**: [06_TESTING.md](./06_TESTING.md) for C unit tests and integration tests.
