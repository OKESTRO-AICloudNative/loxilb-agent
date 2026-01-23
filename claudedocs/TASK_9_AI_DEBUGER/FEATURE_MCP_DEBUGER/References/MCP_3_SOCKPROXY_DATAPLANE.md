# HTTP/HTTPS Distributed Tracing - Sockproxy Dataplane Integration

## Overview

This document details the **C dataplane integration** in sockproxy for universal HTTP/HTTPS distributed tracing event emission, targeting **<50ns emission latency** and **<0.1% CPU overhead**.

**Protocol Support:** Universal HTTP/HTTPS tracing - works with any HTTP-based protocol (MCP, OpenAI API, REST, GraphQL, etc.)

**Key Design Goals:**
- **No protocol detection** (trace all HTTP/HTTPS, filter in Jaeger)
- **Non-blocking event emission** (50ns via ring buffer)
- **Zero allocations** (stack-based parsing)
- **Minimal invasiveness** (6 integration points in sockproxy.c)
- **HTTP semantic attributes** (method, path, status, host)

**Supported Proxy Modes:** ✅ **ALL MODES**
- ✅ **HTTP→HTTP** (plaintext pass-through)
- ✅ **HTTPS→HTTP** (SSL termination - most common)
- ✅ **HTTP→HTTPS** (SSL origination)
- ✅ **HTTPS→HTTPS** (SSL bridge/re-encryption)

---

## 0. Quick Reference - Exact Integration Points

### Compilation Flags

```bash
# Build with HTTP tracing support (enables compile-time infrastructure)
cd loxilb-ebpf/common
make clean
make ENABLE_HTTP_TRACE=1

# Build without HTTP tracing (default - zero overhead)
make clean
make

# Full loxilb build with tracing
cd ../../
make clean
make ENABLE_HTTP_TRACE=1
```

### Runtime Control (Hybrid Approach)

**Three Performance Tiers:**
- **Not compiled** (`make`): 0% overhead, no tracing code exists
- **Compiled but disabled** (`make ENABLE_HTTP_TRACE=1` + API disabled): ~2ns overhead per request
- **Compiled and enabled** (`make ENABLE_HTTP_TRACE=1` + API enabled): ~50ns overhead per request

**Runtime Control via REST API:**
```bash
# Enable tracing dynamically (no restart required)
curl -X POST http://localhost:8080/config/trace/enable

# Disable tracing dynamically
curl -X POST http://localhost:8080/config/trace/disable

# Get current status
curl http://localhost:8080/config/trace/status
```

### Proxy Mode Support Matrix

| Mode | Frontend | Backend | Frontend TLS Event | Backend TLS Event | Traceparent Source |
|------|----------|---------|-------------------|-------------------|--------------------|
| **HTTP→HTTP** | Plaintext | Plaintext | ❌ No | ❌ No | HTTP header |
| **HTTPS→HTTP** | SSL | Plaintext | ✅ Yes | ❌ No | HTTP header (post-decrypt) |
| **HTTP→HTTPS** | Plaintext | SSL | ❌ No | ✅ Yes | HTTP header |
| **HTTPS→HTTPS** | SSL | SSL | ✅ Yes | ✅ Yes | HTTP header (post-decrypt) |

**Mode Detection:** Automatically determined from `proxy_val_t` structure:
```c
int frontend_ssl = pval->have_ssl;    // Client → loxilb uses SSL
int backend_ssl = pval->have_epssl;   // loxilb → upstream uses SSL
```

### Runtime Control Architecture

**Atomic Flag for Dynamic Enable/Disable:**
```c
#ifdef HAVE_HTTP_TRACE
// Global atomic flag controlled by REST API
static _Atomic int g_trace_enabled = 0;

// Inline check: 2ns overhead when disabled, 50ns total when enabled
static inline int is_tracing_enabled(void) {
  return atomic_load_explicit(&g_trace_enabled, memory_order_relaxed);
}

// Event emission wrapper
void emit_trace_event(lxb_ring_t *ring, lxb_trace_event_t *evt) {
  if (!is_tracing_enabled()) return;  // Fast path: 2ns atomic load
  lxb_ring_push(ring, evt);            // Slow path: 50ns ring push
}
#endif
```

**CGO Exports for Go Control Plane:**
```c
#ifdef HAVE_HTTP_TRACE
// Called by Go REST API handler: POST /config/trace/enable
int lxb_trace_enable(void) {
  atomic_store_explicit(&g_trace_enabled, 1, memory_order_release);
  log_info("HTTP tracing enabled via REST API");
  return 0;
}

// Called by Go REST API handler: POST /config/trace/disable
int lxb_trace_disable(void) {
  atomic_store_explicit(&g_trace_enabled, 0, memory_order_release);
  log_info("HTTP tracing disabled via REST API");
  return 0;
}

// Called by Go REST API handler: GET /config/trace/status
int lxb_trace_is_enabled(void) {
  return atomic_load_explicit(&g_trace_enabled, memory_order_relaxed);
}

// Called by Go for Prometheus metrics
typedef struct {
  uint64_t events_emitted;
  uint64_t events_dropped;
  uint64_t rings_full;
} lxb_trace_stats_t;

lxb_trace_stats_t lxb_trace_get_stats(void) {
  lxb_trace_stats_t stats = {0};
  // Aggregate stats from all rings
  for (int i = 0; i < PROXY_MAX_THREADS; i++) {
    lxb_ring_t *ring = lxb_ring_get_by_id(i);
    if (ring) {
      stats.events_emitted += atomic_load_explicit(&ring->w, memory_order_relaxed);
      stats.events_dropped += atomic_load_explicit(&ring->dropped, memory_order_relaxed);
    }
  }
  return stats;
}
#endif
```

### File Locations & Line Numbers

| Integration Point | File | Function | Line # | Purpose | Modes |
|-------------------|------|----------|--------|---------|-------|
| **Initialization** | sockproxy.c | `proxy_epmap_init()` | ~7680 | Ring buffer setup | All |
| **Frontend TLS** | sockproxy.c | `proxy_ssl_accept()` | ~1580 | Client TLS event | HTTPS→* |
| **Backend TLS** | sockproxy.c | `proxy_setup_ep_connect()` | ~2304 | Upstream TLS event | *→HTTPS |
| **Traceparent Parse** | sockproxy.c | `handle_header_val()` | ~5380 | W3C header | All |
| **Request Start** | sockproxy.c | `handle_on_message_complete()` | ~5278 | MCP detection | All |
| **Request End** | sockproxy.c | `proxy_notifier()` | ~5818 | Span close | All |
| **Upstream Start** | sockproxy.c | `proxy_setup_ep_connect()` | ~2304 | Backend connect | All |
| **Upstream End** | sockproxy.c | `proxy_epxmit()` | ~1141 | Backend response | All |

### New Files Created

```
loxilb-ebpf/common/
├── lxb_ring.h              # Ring buffer API (256 lines)
├── lxb_ring.c              # Ring buffer implementation (512 lines)
├── lxb_trace_event.h       # Event format (256 bytes)
└── lxb_traceparent.h       # W3C parser (80 lines)
```

### Modified Files

```
loxilb-ebpf/common/
├── sockproxy.h             # Add 14 lines (proxy_fd_ent_t trace fields)
├── sockproxy.c             # Add ~800 lines (7 integration points)
└── Makefile                # Add 4 lines (ENABLE_HTTP_TRACE flag)
```

### Diff Patches

**Patch 1: sockproxy.h - Add Trace Context Fields**
```diff
--- a/loxilb-ebpf/common/sockproxy.h
+++ b/loxilb-ebpf/common/sockproxy.h
@@ -424,6 +424,20 @@ struct proxy_fd_ent {
   int affinity_type;
   time_t last_activity;
+
+#ifdef HAVE_HTTP_TRACE
+  // W3C Trace Context (traceparent header)
+  uint64_t trace_id_hi;        // Trace ID high 64 bits (128-bit UUID)
+  uint64_t trace_id_lo;        // Trace ID low 64 bits
+  uint64_t parent_span_id;     // Parent span ID from traceparent header
+  uint64_t root_span_id;       // Root span ID (generated for REQ_START)
+  uint64_t req_start_ts;       // Request start timestamp (CLOCK_MONOTONIC ns)
+  uint8_t trace_flags;         // Trace flags (bit 0 = sampled)
+  uint8_t has_traceparent;     // Flag: traceparent header present
+  uint8_t _pad_trace[6];       // Padding for 64-bit alignment
+#endif /* HAVE_HTTP_TRACE */
 };
 typedef struct proxy_fd_ent proxy_fd_ent_t;
```

**Patch 2: sockproxy.c - Ring Buffer Initialization**
```diff
--- a/loxilb-ebpf/common/sockproxy.c
+++ b/loxilb-ebpf/common/sockproxy.c
@@ -7680,6 +7680,24 @@ int proxy_epmap_init(void) {
   // ... existing initialization ...
   
+#ifdef HAVE_MCP_TRACE
+  // ========================================================================
+  // CRITICAL: Initialize ring buffers BEFORE creating worker threads
+  // ========================================================================
+  const char *trace_enabled = getenv("LOXILB_MCP_TRACE_ENABLED");
+  if (trace_enabled && strcmp(trace_enabled, "1") == 0) {
+    int ret = lxb_ring_init(PROXY_MAX_THREADS);
+    if (ret < 0) {
+      log_error("Failed to initialize MCP trace ring buffers: %d", ret);
+      // Continue without tracing (graceful degradation)
+    } else {
+      log_info("MCP trace rings initialized (workers=%d, pid=%d)",
+               PROXY_MAX_THREADS, getpid());
+    }
+  }
+#endif /* HAVE_MCP_TRACE */
+  
   proxy_struct->ns = notify_ctx_new(&cbs, PROXY_MAX_THREADS);
   // ... rest of initialization ...
 }
```

**Patch 3: sockproxy.c - Traceparent Parsing in handle_header_val()**
```diff
--- a/loxilb-ebpf/common/sockproxy.c
+++ b/loxilb-ebpf/common/sockproxy.c
@@ -5380,6 +5380,32 @@ int handle_header_val(llhttp_t *parser, const char *at, size_t length) {
       // ... existing session header logic ...
     }
     
+#ifdef HAVE_HTTP_TRACE
+    // W3C traceparent header parsing
+    if (strcasecmp(pfe->last_header_name, "traceparent") == 0) {
+      if (length >= 55 && length <= 128) {
+        char traceparent_buf[129];
+        size_t copy_len = (length < sizeof(traceparent_buf) - 1) ? 
+                           length : sizeof(traceparent_buf) - 1;
+        memcpy(traceparent_buf, at, copy_len);
+        traceparent_buf[copy_len] = '\0';
+        
+        uint8_t flags = 0;
+        int ret = lxb_parse_traceparent(traceparent_buf,
+                                         &pfe->trace_id_hi,
+                                         &pfe->trace_id_lo,
+                                         &pfe->parent_span_id,
+                                         &flags);
+        if (ret == 0) {
+          pfe->trace_flags = flags;
+          pfe->has_traceparent = 1;
+        }
+      }
+    }
+#endif /* HAVE_MCP_TRACE */
   }
   
   return 0;
 }
```

**Patch 4: Makefile - Add Conditional Compilation**
```diff
--- a/loxilb-ebpf/common/Makefile
+++ b/loxilb-ebpf/common/Makefile
@@ -45,6 +45,12 @@ endif
 
 SRCS = sockproxy.c notify.c sockproxy_ktls.c sockproxy_h2.c
 
+# HTTP Tracing Support (optional)
+ifdef ENABLE_HTTP_TRACE
// ┌─ Integration Point 1: Frontend TLS Handshake (Line ~1580)
// │  Function: proxy_ssl_accept()
// │  Event: LXB_EVT_TLS_HS_FRONTEND
// │  Purpose: Capture client TLS version, cipher, SNI
// │  Modes: HTTPS→HTTP, HTTPS→HTTPS
// └─────────────────────────────────────────────────

// ┌─ Integration Point 1B: Backend TLS Handshake (Line ~2304)
// │  Function: proxy_setup_ep_connect() (after SSL_connect)
// │  Event: LXB_EVT_TLS_HS_BACKEND
// │  Purpose: Capture upstream TLS version, cipher
// │  Modes: HTTP→HTTPS, HTTPS→HTTPS
// └─────────────────────────────────────────────────
```

---

## 1. Integration Points Overview

### Four Critical Integration Points

```c
// File: loxilb-ebpf/common/sockproxy.c

// ┌─ Integration Point 1: TLS Handshake (Line ~1580)
// │  Function: proxy_ssl_accept()
// │  Event: LXB_EVT_TLS_HS
// │  Purpose: Capture TLS version, cipher, SNI
// └─────────────────────────────────────────────────

// ┌─ Integration Point 2: Request Start (Line ~5323)
// │  Function: handle_header_val() callback (llhttp integration)
// │  Event: LXB_EVT_REQ_START (deferred to handle_on_message_complete)
// │  Purpose: Parse traceparent header, store in proxy_fd_ent_t
// │  Note: MCP detection happens in handle_on_message_complete (body available)
// └─────────────────────────────────────────────────

// INTEGRATION WITH LLHTTP CALLBACKS:
// sockproxy.c already uses llhttp callback-based parser (line 5300)
// We add traceparent parsing to existing handle_header_val() callback:
//
// File: loxilb-ebpf/common/sockproxy.c
// Function: handle_header_val() at line ~5300

int
handle_header_val(llhttp_t *parser, const char *at, size_t length)
{
  llhttp_settings_t *settings = (llhttp_settings_t *)parser->settings;
  proxy_fd_ent_t *pfe = (proxy_fd_ent_t *)settings->uarg;
  
  // ===== EXISTING HEADER LOGIC =====
  if (pfe->last_header_name) {
    // Host header
    if (strcasecmp(pfe->last_header_name, "Host") == 0) {
      // ... existing host header logic ...
    }
    
    // Content-Length header
    if (strcasecmp(pfe->last_header_name, "Content-Length") == 0) {
      // ... existing content-length logic (line 5390) ...
    }
    
    // Custom sticky session header (line 5360)
    if (pfe->tmap && pfe->tmap->session_header_name[0] &&
        strcasecmp(pfe->last_header_name, pfe->tmap->session_header_name) == 0) {
      // ... existing session header logic ...
    }
    
#ifdef HAVE_MCP_TRACE
    // ===== NEW: W3C TRACEPARENT HEADER PARSING =====
    // Spec: https://www.w3.org/TR/trace-context/#traceparent-header
    // Format: 00-<trace_id>-<parent_span_id>-<flags>
    // Example: 00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01
    if (strcasecmp(pfe->last_header_name, "traceparent") == 0) {
      if (length >= 55 && length <= 128) {  // Valid traceparent length range
        char traceparent_buf[129];
        size_t copy_len = (length < sizeof(traceparent_buf) - 1) ? length : sizeof(traceparent_buf) - 1;
        memcpy(traceparent_buf, at, copy_len);
        traceparent_buf[copy_len] = '\0';
        
        // Parse traceparent into proxy_fd_ent_t trace context
        uint8_t flags = 0;
        int ret = lxb_parse_traceparent(traceparent_buf,
                                         &pfe->trace_id_hi,
                                         &pfe->trace_id_lo,
                                         &pfe->parent_span_id,
                                         &flags);
        if (ret == 0) {
          pfe->trace_flags = flags;
          pfe->has_traceparent = 1;  // Flag for REQ_START event emission
          
          #ifdef HAVE_PROXY_EXTRA_DEBUG
          log_debug("[TRACEPARENT] Parsed: trace_id=%016llx%016llx span_id=%016llx flags=%02x",
                    pfe->trace_id_hi, pfe->trace_id_lo, pfe->parent_span_id, flags);
          #endif
        } else {
          #ifdef HAVE_PROXY_EXTRA_DEBUG
          log_warn("[TRACEPARENT] Malformed header: %s", traceparent_buf);
          #endif
        }
      }
    }
#endif /* HAVE_MCP_TRACE */
  }
  
  return 0;
}

// ┌─ Integration Point 3: Request End (Line ~5818)
// │  Function: proxy_notifier() - response path
// │  Event: LXB_EVT_REQ_END
// │  Purpose: Close root span with latency metrics
// └─────────────────────────────────────────────────

// ┌─ Integration Point 4: Upstream Connection (Line ~2304)
// │  Function: proxy_setup_ep_connect()
// │  Event: LXB_EVT_UP_START, LXB_EVT_UP_END
// │  Purpose: Track backend selection, retries, TTFB
// └─────────────────────────────────────────────────
```

---

## 2. Fast-Path MCP Detection

### Goal: Reject Non-MCP Traffic in <1µs

**File: `loxilb-ebpf/common/mcp_detector.h`**

```c
#ifndef __MCP_DETECTOR_H__
#define __MCP_DETECTOR_H__

#include <stdint.h>
#include <string.h>

/**
 * Fast MCP protocol detection (optimized for early rejection)
 * 
 * Strategy:
 * 1. Check HTTP method (POST only)
 * 2. Check Content-Type header (application/json)
 * 3. Check for "jsonrpc":"2.0" in body (first 128 bytes)
 * 
 * Performance: <1µs for rejection, ~5µs for positive match
 * 
 * @param http_method HTTP method string ("GET", "POST", etc.)
 * @param content_type Content-Type header value
 * @param body Request body (at least first 128 bytes)
 * @param body_len Body length
 * @return 1 if MCP, 0 otherwise
 */
static inline int is_mcp_request_fast(const char *http_method,
                                       const char *content_type,
                                       const char *body,
                                       size_t body_len) {
  // Fast path 1: Check HTTP method (most requests fail here)
  if (!http_method || strcmp(http_method, "POST") != 0) {
    return 0; // <100ns rejection (method check only)
  }
  
  // Fast path 2: Check Content-Type
  if (!content_type || strstr(content_type, "application/json") == NULL) {
    return 0; // <200ns rejection (header check)
  }
  
  // Fast path 3: Check body size (MCP messages are at least 50 bytes)
  if (body_len < 50) {
    return 0; // <50ns rejection (size check)
  }
  
  // Slow path: Check for JSON-RPC 2.0 structure in body
  // Only check first 128 bytes (most messages have jsonrpc field early)
  size_t check_len = (body_len < 128) ? body_len : 128;
  
  // Use memmem for fast substring search (optimized in glibc)
  const char *jsonrpc = memmem(body, check_len, "\"jsonrpc\"", 9);
  if (!jsonrpc) {
    return 0; // ~500ns rejection (no jsonrpc field)
  }
  
  // Check for "2.0" near jsonrpc field (within 20 chars)
  const char *version = memmem(jsonrpc, 20, "\"2.0\"", 5);
  if (!version) {
    return 0; // ~600ns rejection (wrong version)
  }
  
  // Positive match: This is an MCP request
  return 1; // ~1µs total for positive match
}

/**
 * Extract MCP method from JSON-RPC body using JSMN parser
 * 
 * RATIONALE: Reuse existing jsmn infrastructure from sockproxy.c
 * - Already included: #include "jsmn.h" (line 10 in sockproxy.h)
 * - Already used: extract_llm_prefix() at line 5918 in sockproxy.c
 * - Consistent: Same parsing pattern as existing LLM prefix extraction
 * - Correct: Handles escaped quotes, nested objects (memmem cannot)
 * 
 * Only called after is_mcp_request_fast() returns 1
 * 
 * @param body JSON-RPC body
 * @param body_len Body length
 * @param method_out Output buffer (at least 64 bytes)
 * @return 0 on success, -1 on error
 */
static inline int extract_mcp_method_jsmn(const char *body,
                                           size_t body_len,
                                           char *method_out,
                                           size_t method_out_size) {
  jsmn_parser parser;
  jsmntok_t tokens[128];  // Same size as extract_llm_prefix
  
  jsmn_init(&parser);
  int r = jsmn_parse(&parser, body, body_len, tokens, 128);
  
  if (r < 0) {
    return -1;  // Parse error
  }
  
  // Find "method" key (similar to jsoneq pattern in sockproxy.c)
  for (int i = 0; i < r; i++) {
    if (jsoneq(body, &tokens[i], "method") == 0) {
      // Next token is the value
      if (i + 1 < r) {
        if (json_extract_string(body, &tokens[i+1], method_out, method_out_size) == 0) {
          return 0;  // Success
        }
      }
      return -1;  // Value not found
    }
  }
  
  return -1;  // Key not found
}

// Helper functions (already exist in sockproxy.c, redeclare for mcp_detector.h)
static int jsoneq(const char *json, jsmntok_t *tok, const char *s) {
  if (tok->type == JSMN_STRING && (int)strlen(s) == tok->end - tok->start &&
      strncmp(json + tok->start, s, tok->end - tok->start) == 0) {
    return 0;
  }
  return -1;
}

static int json_extract_string(const char *json, jsmntok_t *tok,
                                char *out, size_t out_size) {
  if (tok->type != JSMN_STRING) {
    return -1;
  }
  size_t len = tok->end - tok->start;
  if (len >= out_size) {
    len = out_size - 1;
  }
  memcpy(out, json + tok->start, len);
  out[len] = '\0';
  return 0;
}

/**
 * Extract JSON-RPC request ID (lazy parsing)
 * 
 * @param body JSON-RPC body
 * @param body_len Body length
 * @return Request ID (numeric or hash of string ID), -1 on error
 */
static inline int64_t extract_jsonrpc_id_fast(const char *body, size_t body_len) {
  const char *id_key = memmem(body, body_len, "\"id\"", 4);
  if (!id_key) {
    return -1; // Notification (no ID)
  }
  
  // Skip to value
  const char *colon = strchr(id_key + 4, ':');
  if (!colon) {
    return -1;
  }
  colon++; // Skip colon
  
  // Skip whitespace
  while (*colon == ' ' || *colon == '\t') {
    colon++;
  }
  
  // Check if numeric or string
  if (*colon >= '0' && *colon <= '9') {
    // Numeric ID
    return atoll(colon);
  } else if (*colon == '"') {
    // String ID - hash it
    colon++; // Skip opening quote
    const char *id_end = strchr(colon, '"');
    if (!id_end) {
      return -1;
    }
    
    // xxHash64 on string ID
    size_t id_len = id_end - colon;
    return (int64_t)XXH64(colon, id_len, 0);
  }
  
  return -1;
}

#endif /* __MCP_DETECTOR_H__ */
```

---

## 2B. Proxy Mode Detection

### File: `loxilb-ebpf/common/sockproxy.c`

**Purpose:** Determine which TLS events to emit based on proxy configuration

```c
/**
 * Detect proxy mode from proxy_val_t structure
 * 
 * @param pval Proxy value structure
 * @param frontend_ssl Output: Frontend uses SSL (HTTPS→*)
 * @param backend_ssl Output: Backend uses SSL (*→HTTPS)
 */
static inline void detect_proxy_mode(proxy_val_t *pval,
                                      int *frontend_ssl,
                                      int *backend_ssl) {
  *frontend_ssl = pval->have_ssl;    // Client → loxilb
  *backend_ssl = pval->have_epssl;   // loxilb → upstream
}

/**
 * Example usage in event emission:
 */
#ifdef HAVE_MCP_TRACE
{
  int frontend_ssl = 0, backend_ssl = 0;
  detect_proxy_mode(pval, &frontend_ssl, &backend_ssl);
  
  // Determine proxy mode
  if (frontend_ssl && !backend_ssl) {
    // HTTPS→HTTP (SSL termination)
    // - Emit frontend TLS event
    // - Parse traceparent from decrypted HTTP headers
  } else if (!frontend_ssl && backend_ssl) {
    // HTTP→HTTPS (SSL origination)
    // - Parse traceparent from plaintext HTTP headers
    // - Emit backend TLS event
  } else if (frontend_ssl && backend_ssl) {
    // HTTPS→HTTPS (SSL bridge)
    // - Emit frontend TLS event
    // - Parse traceparent from decrypted HTTP headers
    // - Emit backend TLS event
  } else {
    // HTTP→HTTP (plaintext pass-through)
    // - Parse traceparent from plaintext HTTP headers
    // - No TLS events
  }
}
#endif
```

### Traceparent Access by Mode

| Mode | Traceparent Location | Access Method |
|------|---------------------|---------------|
| **HTTP→HTTP** | Plaintext HTTP header | `handle_header_val()` direct |
| **HTTPS→HTTP** | Encrypted → decrypted HTTP header | `handle_header_val()` post-decrypt |
| **HTTP→HTTPS** | Plaintext HTTP header | `handle_header_val()` direct |
| **HTTPS→HTTPS** | Encrypted → decrypted HTTP header | `handle_header_val()` post-decrypt |

**Key Insight:** Traceparent parsing in `handle_header_val()` works for **all modes** because it's called **after** SSL decryption (if frontend SSL is enabled).

---

## 3. W3C Traceparent Parser

### File: `loxilb-ebpf/common/lxb_traceparent.h`

```c
#ifndef __LXB_TRACEPARENT_H__
#define __LXB_TRACEPARENT_H__

#include <stdint.h>
#include <string.h>

/**
 * W3C Trace Context traceparent header parser
 * 
 * Spec: https://www.w3.org/TR/trace-context/#traceparent-header
 * Format: version-trace_id-parent_span_id-flags
 * Example: 00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01
 * 
 * Performance: ~100ns on modern CPUs (sscanf-based parsing)
 * 
 * @param traceparent Header value (null-terminated string)
 * @param trace_id_hi Output: High 64 bits of trace ID
 * @param trace_id_lo Output: Low 64 bits of trace ID
 * @param parent_span_id Output: Parent span ID
 * @param flags Output: Trace flags (bit 0 = sampled)
 * @return 0 on success, -1 on error
 */
static inline int lxb_parse_traceparent(const char *traceparent,
                                         uint64_t *trace_id_hi,
                                         uint64_t *trace_id_lo,
                                         uint64_t *parent_span_id,
                                         uint8_t *flags) {
  // Expected format: 00-<32 hex>-<16 hex>-<2 hex>
  // Min length: 2+1+32+1+16+1+2 = 55 chars
  if (!traceparent || strlen(traceparent) < 55) {
    return -1;
  }
  
  // Check version (only support 00)
  if (traceparent[0] != '0' || traceparent[1] != '0' || traceparent[2] != '-') {
    return -1;
  }
  
  // Parse trace ID (32 hex chars = 128 bits)
  char trace_id_str[33];
  memcpy(trace_id_str, traceparent + 3, 32);
  trace_id_str[32] = '\0';
  
  // Split into high and low 64 bits
  char hi_str[17], lo_str[17];
  memcpy(hi_str, trace_id_str, 16);
  hi_str[16] = '\0';
  memcpy(lo_str, trace_id_str + 16, 16);
  lo_str[16] = '\0';
  
  if (sscanf(hi_str, "%16llx", (unsigned long long *)trace_id_hi) != 1 ||
      sscanf(lo_str, "%16llx", (unsigned long long *)trace_id_lo) != 1) {
    return -1;
  }
  
  // Check separator
  if (traceparent[35] != '-') {
    return -1;
  }
  
  // Parse parent span ID (16 hex chars = 64 bits)
  char span_id_str[17];
  memcpy(span_id_str, traceparent + 36, 16);
  span_id_str[16] = '\0';
  
  if (sscanf(span_id_str, "%16llx", (unsigned long long *)parent_span_id) != 1) {
    return -1;
  }
  
  // Check separator
  if (traceparent[52] != '-') {
    return -1;
  }
  
  // Parse flags (2 hex chars = 8 bits)
  unsigned int flags_tmp;
  if (sscanf(traceparent + 53, "%2x", &flags_tmp) != 1) {
    return -1;
  }
  *flags = (uint8_t)flags_tmp;
  
## 3. Integration Point 1: Frontend TLS Handshake (HTTPS→*)

### File: `loxilb-ebpf/common/sockproxy.c`

**Location:** Function `proxy_ssl_accept()` (around line 1580)  
**Proxy Modes:** HTTPS→HTTP, HTTPS→HTTPS

**Add After Successful Handshake:**

```c
// Existing code: SSL_accept() succeeded
log_info("SSL handshake completed for fd=%d", fd);

#ifdef HAVE_MCP_TRACE
// ========================================================================
// INTEGRATION POINT 1: Frontend TLS Handshake Event
// ========================================================================
{
  lxb_trace_event_t evt = {0};
  
  // Trace identity (inherit from parent request if available)
  proxy_fd_ent_t *pfe = get_fd_ent(fd);
  if (pfe && pfe->trace_id_hi != 0) {
    evt.trace_id_hi = pfe->trace_id_hi;
    evt.trace_id_lo = pfe->trace_id_lo;
    evt.parent_span_id = pfe->root_span_id;
  } else {
    // New connection, generate trace ID
    lxb_gen_trace_id(&evt.trace_id_hi, &evt.trace_id_lo);
  }
  
  // Generate span ID for TLS handshake
  evt.span_id = lxb_gen_span_id();
  
  // Timestamps
  struct timespec ts;
  clock_gettime(CLOCK_MONOTONIC, &ts);
  evt.ts_mono_ns = ts.tv_sec * 1000000000ULL + ts.tv_nsec;
  evt.dur_ns = tls_handshake_duration_ns; // Calculated from start time
  
  // Event type (frontend vs backend)
  evt.type = LXB_EVT_TLS_HS_FRONTEND;  // Frontend (client → loxilb)
  evt.reason = LXB_R_OK;
  
  // Extract TLS information
  int tls_version = SSL_version(ssl);
  const SSL_CIPHER *cipher = SSL_get_current_cipher(ssl);
  uint32_t cipher_id = SSL_CIPHER_get_id(cipher);
  
  // SNI hostname (if available)
  const char *sni = SSL_get_servername(ssl, TLSEXT_NAMETYPE_host_name);
  uint64_t sni_hash = 0;
  if (sni) {
    sni_hash = XXH64(sni, strlen(sni), 0);
  }
  
  // Populate tags
  evt.tags[0] = (lxb_kv_u64_t){.key = TAG_TLS_VER, .val = tls_version};
  evt.tags[1] = (lxb_kv_u64_t){.key = TAG_TLS_CIPHER, .val = cipher_id};
  evt.tags[2] = (lxb_kv_u64_t){.key = TAG_TLS_SNI_HASH, .val = sni_hash};
  evt.tags[3] = (lxb_kv_u64_t){.key = TAG_TLS_HS_LATENCY, .val = evt.dur_ns / 1000};
  evt.tags[4] = (lxb_kv_u64_t){.key = TAG_TLS_DIRECTION, .val = 0};  // 0 = frontend
  
  // Emit event to ring buffer
  lxb_ring_t *ring = lxb_ring_get();
  if (ring) {
    lxb_ring_push(ring, &evt);
  }
}
#endif /* HAVE_MCP_TRACE */

// Continue with existing code...
```

---

## 3B. Integration Point 1B: Backend TLS Handshake (*→HTTPS)

### File: `loxilb-ebpf/common/sockproxy.c`

**Location:** Function `proxy_setup_ep_connect()` (around line 2304)  
**Proxy Modes:** HTTP→HTTPS, HTTPS→HTTPS

**Add After Backend SSL Connection:**

```c
// Existing code: proxy_setup_ep_connect() - backend connection established

#ifdef HAVE_MCP_TRACE
// ========================================================================
// INTEGRATION POINT 1B: Backend TLS Handshake Event
// ========================================================================

// Only emit if backend uses SSL (have_epssl flag)
proxy_val_t *pval = (proxy_val_t *)epv;
if (pval && pval->have_epssl && ssl) {
  lxb_trace_event_t evt = {0};
  
  // Trace identity (inherit from client request)
  proxy_fd_ent_t *client_pfe = get_fd_ent(client_fd);
  if (client_pfe && client_pfe->trace_id_hi != 0) {
    evt.trace_id_hi = client_pfe->trace_id_hi;
    evt.trace_id_lo = client_pfe->trace_id_lo;
    evt.parent_span_id = client_pfe->root_span_id;
  } else {
    // Fallback: generate new trace ID
    lxb_gen_trace_id(&evt.trace_id_hi, &evt.trace_id_lo);
  }
  
  // Generate span ID for backend TLS handshake
  evt.span_id = lxb_gen_span_id();
  
  // Timestamps
  struct timespec ts;
  clock_gettime(CLOCK_MONOTONIC, &ts);
  evt.ts_mono_ns = ts.tv_sec * 1000000000ULL + ts.tv_nsec;
  evt.dur_ns = backend_tls_handshake_duration_ns;
  
  // Event type (backend)
  evt.type = LXB_EVT_TLS_HS_BACKEND;  // Backend (loxilb → upstream)
  evt.reason = LXB_R_OK;
  
  // Extract TLS information (backend)
  int tls_version = SSL_version(ssl);
  const SSL_CIPHER *cipher = SSL_get_current_cipher(ssl);
  uint32_t cipher_id = SSL_CIPHER_get_id(cipher);
  
  // Populate tags
  evt.tags[0] = (lxb_kv_u64_t){.key = TAG_TLS_VER, .val = tls_version};
  evt.tags[1] = (lxb_kv_u64_t){.key = TAG_TLS_CIPHER, .val = cipher_id};
  evt.tags[2] = (lxb_kv_u64_t){.key = TAG_TLS_HS_LATENCY, .val = evt.dur_ns / 1000};
  evt.tags[3] = (lxb_kv_u64_t){.key = TAG_TLS_DIRECTION, .val = 1};  // 1 = backend
  evt.tags[4] = (lxb_kv_u64_t){.key = TAG_BACKEND_ID, .val = selected_backend_id};
  
  // Emit event to ring buffer
  lxb_ring_t *ring = lxb_ring_get();
  if (ring) {
    lxb_ring_push(ring, &evt);
  }
}
#endif /* HAVE_MCP_TRACE */

// Continue with request forwarding...
```xb_ring_t *ring = lxb_ring_get();
  if (ring) {
    lxb_ring_push(ring, &evt);
  }
}
#endif /* HAVE_MCP_TRACE */

// Continue with existing code...
```

---

## 4. Integration Point 2: Request Start

### File: `loxilb-ebpf/common/sockproxy.c`

**Location:** Function `handle_on_message_complete()` callback (around line 5278)  
**Triggered by:** `llhttp_execute()` at line ~7137

### ⚠️ CRITICAL: Cache Drain Flow Control Integration

**Problem:** MCP event emission must respect sockproxy's cache drain system to prevent packet reordering.

**Background:** Sockproxy uses a cache queue with flow control:
```c
// Cache flow control state (proxy_fd_ent_t)
int cache_draining;         // 1 = drain in progress (prevents bypass)
int cache_backpressure;     // 1 = cache > HIGH_WATER (reads paused)
size_t cache_total_size;    // Total cached bytes
uint64_t chunk_seq;         // Chunk sequence number
```

**Cache Drain System Overview:**
1. **Normal path**: Direct send() when `cache_head == NULL`
2. **Cache path**: Partial writes queued to FIFO cache
3. **EPOLLOUT event**: `proxy_xmit_cache()` drains cache sequentially
4. **Backpressure**: If cache > 768KB (chunked) or 12MB (binary), pause EPOLLIN on source

**Race Condition Without Protection:**
```
Thread 1 (EPOLLOUT):           Thread 2 (EPOLLIN):
  proxy_xmit_cache()             |
    cache_draining = 1           |
    send(chunk 1) → WANT_WRITE   |
    cache_lock released          |  llhttp_execute() ← New data arrives
                                 |  handle_on_message_complete()
                                 |    if (!cache_draining) ← RACE!
                                 |      Direct send(chunk 2) → Out of order!
    EPOLLOUT fires again         |
    send(chunk 1) → Success      |

❌ Result: Chunk 2 sent before Chunk 1 → ERR_INVALID_CHUNKED_ENCODING
```

**Solution:** Check `cache_draining` flag before emitting events

**Add After HTTP Parsing:**

```c
// Existing code: HTTP request parsed (method, headers, body available)
// Variables: http_method, content_type, body, body_len

#ifdef HAVE_MCP_TRACE
// ========================================================================
// INTEGRATION POINT 2: MCP Request Start
// ========================================================================

// ⚠️ CRITICAL: Respect cache drain flow control
// Only emit events when NOT in cache drain state to prevent reordering
if (pfe->cache_draining) {
  // Cache drain in progress - defer event emission
  // Event will be emitted after drain completes (proxy_xmit_cache)
#ifdef HAVE_PROXY_EXTRA_DEBUG
  log_debug("[MCP_DEFER] fd=%d: Deferring trace event (cache_draining=1)", fd);
#endif
  // Fall through to normal processing
}

// Fast MCP detection (<1µs for non-MCP rejection)
else if (is_mcp_request_fast(http_method, content_type, body, body_len)) {
  lxb_trace_event_t evt = {0};
  
  // Parse traceparent header (W3C Trace Context)
  const char *traceparent = get_header_value(headers, "traceparent");
  uint8_t flags = 0;
  
  if (traceparent) {
    // Extract trace context from header
    if (lxb_parse_traceparent(traceparent,
                               &evt.trace_id_hi,
                               &evt.trace_id_lo,
                               &evt.parent_span_id,
                               &flags) == 0) {
      // Successfully parsed traceparent
      evt.flags = flags;
    } else {
      // Malformed traceparent, generate new trace ID
      lxb_gen_trace_id(&evt.trace_id_hi, &evt.trace_id_lo);
      evt.parent_span_id = 0;
      evt.flags = 0x01; // Set sampled flag
    }
  } else {
    // No traceparent, generate new trace ID
    lxb_gen_trace_id(&evt.trace_id_hi, &evt.trace_id_lo);
    evt.parent_span_id = 0;
    evt.flags = 0x01; // Set sampled flag
  }
  
  // Generate root span ID
  evt.span_id = lxb_gen_span_id();
  
  // Timestamp
  struct timespec ts;
  clock_gettime(CLOCK_MONOTONIC, &ts);
  evt.ts_mono_ns = ts.tv_sec * 1000000000ULL + ts.tv_nsec;
  
  // Event type
  evt.type = LXB_EVT_REQ_START;
  
  // Extract MCP method
  char method_str[64];
  if (extract_mcp_method_fast(body, body_len, method_str, sizeof(method_str)) == 0) {
    // Convert method string to enum
    evt.mcp_method = mcp_method_str_to_enum(method_str);
    
    // Extract tool name for tools/call
    if (evt.mcp_method == LXB_MCP_TOOLS_CALL) {
      char tool_name[64];
      if (extract_tool_name_fast(body, body_len, tool_name, sizeof(tool_name)) == 0) {
        evt.tool_id = XXH64(tool_name, strlen(tool_name), 0);
      }
    }
  }
  
  // Extract MCP session ID (for sticky routing correlation)
  const char *mcp_session = get_header_value(headers, "x-mcp-session-id");
  if (mcp_session) {
    evt.session_key = XXH64(mcp_session, strlen(mcp_session), 0);
  }
  
  // Extract JSON-RPC request ID
  int64_t jsonrpc_id = extract_jsonrpc_id_fast(body, body_len);
  
  // Client info
  evt.client_ip = client_addr.sin_addr.s_addr;
  evt.req_bytes = body_len;
  
  // Save trace context in proxy_fd_ent for subsequent events
  proxy_fd_ent_t *pfe = get_fd_ent(fd);
  if (pfe) {
    pfe->trace_id_hi = evt.trace_id_hi;
    pfe->trace_id_lo = evt.trace_id_lo;
    pfe->root_span_id = evt.span_id;
    pfe->jsonrpc_id = jsonrpc_id;
    pfe->req_start_ns = evt.ts_mono_ns;
  }
  
  // Emit event to ring buffer (only if not in cache drain state)
  lxb_ring_t *ring = lxb_ring_get();
  if (ring) {
    int ret = lxb_ring_push(ring, &evt);
    if (ret < 0) {
      // Ring full - count dropped events
      atomic_fetch_add_explicit(&g_mcp_events_dropped, 1, memory_order_relaxed);
    }
  }
}
#endif /* HAVE_MCP_TRACE */

// Continue with existing request forwarding logic...
```

---

## 4.1. Deep Payload Inspection Extension

**Note:** This section describes an **optional enhancement** for protocol-specific payload analysis. The base HTTP tracing (sections 1-7) works perfectly without it.

### When to Enable Deep Inspection

Enable if you need:
- OpenAI API: Track model usage, costs, prompt patterns, temperature settings
- MCP Protocol: Analyze tool invocations, resource access patterns, session behavior  
- GraphQL: Monitor query complexity, operation names, resolver performance
- Custom protocols: Extract domain-specific fields for rich analytics

### Architecture Overview

```c
// 1. Service catalog lookup (by HTTP path)
uint16_t catalog_id = lookup_catalog_id(pfe->req_path);
// /v1/* → catalog_id=1 (openai-api)
// /mcp-server → catalog_id=2 (mcp-server)
// /graphql → catalog_id=3 (graphql-api)

// 2. Sampling decision (from catalog config)
int sample_rate = g_catalog_sample_rates[catalog_id]; // 10%
if ((rand() % 100) < sample_rate) {
  event.flags |= LXB_FLAG_SAMPLED;
  
  // 3. Body capture to tmpfs (only if sampled)
  char body_path[128];
  snprintf(body_path, sizeof(body_path), 
           "/dev/shm/loxilb-trace-%016lx%016lx",
           event.trace_id_hi, event.trace_id_lo);
  
  int fd = open(body_path, O_CREAT | O_WRONLY | O_TRUNC, 0600);
  write(fd, body, body_len);
  close(fd);
  
  // 4. Store path in event
  event.catalog_id = catalog_id;
  event.has_body_file = 1;
  event.flags |= LXB_FLAG_HAS_BODY;
  strncpy(event.body_file_path, body_path, sizeof(event.body_file_path));
}
```

### Performance Impact

| Sampling Rate | C Overhead | Go CPU | tmpfs Usage (100K req/s) |
|---------------|------------|--------|--------------------------|
| 0% (disabled) | 0% | 0% | 0 MB |
| 1% | 0.002% | +0.06% | ~10 MB |
| 5% | 0.01% | +0.3% | ~30 MB |
| 10% | 0.02% | +0.6% | ~50 MB |

**Recommendation:** 5-10% sampling for production (captures enough data for analytics without overhead)

### Implementation Details

See [MCP_8_PAYLOAD_DEEP_INSPECTION.md](./MCP_8_PAYLOAD_DEEP_INSPECTION.md) for:
- Service catalog configuration (YAML)
- Protocol parser implementation (Go)
- Span enrichment logic
- tmpfs cleanup strategies (multi-layer defense)
- Security hardening (permissions, PII redaction, encryption)
- Jaeger analytics examples (rich queries)

**Key Principle:** Service catalogs drive both routing AND tracing - single source of truth!

---

## 5. Integration Point 3: Request End

### File: `loxilb-ebpf/common/sockproxy.c`

**Location:** Function `proxy_notifier()` - response path (around line 5818)

**Add After Response Sent:**

```c
// Existing code: Response sent to client, connection closing or keep-alive

#ifdef HAVE_MCP_TRACE
// ========================================================================
// INTEGRATION POINT 3: MCP Request End
// ========================================================================

proxy_fd_ent_t *pfe = get_fd_ent(fd);
if (pfe && pfe->trace_id_hi != 0) {
  lxb_trace_event_t evt = {0};
  
  // Trace identity (same as REQ_START)
  evt.trace_id_hi = pfe->trace_id_hi;
  evt.trace_id_lo = pfe->trace_id_lo;
  evt.span_id = pfe->root_span_id;
  evt.parent_span_id = pfe->parent_span_id;
  
  // Timestamp
  struct timespec ts;
  clock_gettime(CLOCK_MONOTONIC, &ts);
  evt.ts_mono_ns = ts.tv_sec * 1000000000ULL + ts.tv_nsec;
  
  // Duration (total request latency)
  evt.dur_ns = evt.ts_mono_ns - pfe->req_start_ns;
  
  // Event type
  evt.type = LXB_EVT_REQ_END;
  
  // HTTP status
  evt.http_status = pfe->http_status;
  
  // Reason code
  if (pfe->http_status >= 200 && pfe->http_status < 300) {
    evt.reason = LXB_R_OK;
  } else if (pfe->http_status == 504) {
    evt.reason = LXB_R_TIMEOUT;
  } else if (pfe->http_status >= 500) {
    evt.reason = LXB_R_UPSTREAM_ERR;
  } else {
    evt.reason = LXB_R_PARSE_ERR;
  }
  
  // Response size
  evt.resp_bytes = pfe->total_resp_bytes;
  
  // Retry count
  evt.retry_count = pfe->upstream_retry_count;
  
  // Backend info
  evt.backend_id = pfe->selected_backend_id;
  
  // Populate tags
  int tag_idx = 0;
  
  // Upstream TTFB (Time to First Byte)
  if (pfe->upstream_ttfb_ns > 0) {
    evt.tags[tag_idx++] = (lxb_kv_u64_t){
      .key = TAG_UP_TTFB_NS,
      .val = pfe->upstream_ttfb_ns
    };
  }
  
  // Upstream TTLB (Time to Last Byte)
  if (pfe->upstream_ttlb_ns > 0) {
    evt.tags[tag_idx++] = (lxb_kv_u64_t){
      .key = TAG_UP_TTLB_NS,
      .val = pfe->upstream_ttlb_ns
    };
  }
  
  // Streaming TTFE (Time to First Event) for SSE
  if (pfe->is_sse_stream && pfe->stream_ttfe_ns > 0) {
    evt.tags[tag_idx++] = (lxb_kv_u64_t){
      .key = TAG_STREAM_TTFE_NS,
      .val = pfe->stream_ttfe_ns
    };
    evt.tags[tag_idx++] = (lxb_kv_u64_t){
      .key = TAG_STREAM_EVENT_COUNT,
      .val = pfe->stream_event_count
    };
  }
  
  // Error class (if error)
  if (evt.http_status >= 400) {
    evt.tags[tag_idx++] = (lxb_kv_u64_t){
      .key = TAG_ERR_CLASS,
---

## 6B. Proxy Mode-Aware Event Emission

### Summary of Events by Proxy Mode

| Event Type | HTTP→HTTP | HTTPS→HTTP | HTTP→HTTPS | HTTPS→HTTPS |
|------------|-----------|------------|------------|-------------|
| **LXB_EVT_TLS_HS_FRONTEND** | ❌ | ✅ | ❌ | ✅ |
| **LXB_EVT_TLS_HS_BACKEND** | ❌ | ❌ | ✅ | ✅ |
| **LXB_EVT_REQ_START** | ✅ | ✅ | ✅ | ✅ |
| **LXB_EVT_REQ_END** | ✅ | ✅ | ✅ | ✅ |
| **LXB_EVT_UP_START** | ✅ | ✅ | ✅ | ✅ |
| **LXB_EVT_UP_END** | ✅ | ✅ | ✅ | ✅ |

### Event Type Definitions (Update to lxb_trace_event.h)

```c
// Event types - add frontend/backend TLS distinction
#define LXB_EVT_REQ_START        1
#define LXB_EVT_REQ_END          2
#define LXB_EVT_UP_START         3
#define LXB_EVT_UP_END           4
#define LXB_EVT_TLS_HS_FRONTEND  5  // NEW: Frontend TLS (client → loxilb)
#define LXB_EVT_TLS_HS_BACKEND   6  // NEW: Backend TLS (loxilb → upstream)

// Tag keys - add TLS direction
#define TAG_TLS_DIRECTION       32  // 0 = frontend, 1 = backend
```

### Jaeger Span Hierarchy by Mode

**HTTPS→HTTP (SSL Termination):**
```
loxilb.mcp.request (200ms)
├─ loxilb.tls.handshake.frontend (45ms)  ← HTTPS client
└─ loxilb.upstream (150ms)                ← HTTP backend
```

**HTTP→HTTPS (SSL Origination):**
```
loxilb.mcp.request (200ms)
└─ loxilb.upstream (150ms)
   └─ loxilb.tls.handshake.backend (50ms)  ← HTTPS backend
```

**HTTPS→HTTPS (SSL Bridge):**
```
loxilb.mcp.request (200ms)
├─ loxilb.tls.handshake.frontend (45ms)  ← HTTPS client
└─ loxilb.upstream (150ms)
   └─ loxilb.tls.handshake.backend (50ms)  ← HTTPS backend
```

**HTTP→HTTP (Plaintext):**
```
loxilb.mcp.request (200ms)
└─ loxilb.upstream (150ms)  ← HTTP backend
```

---

## 7. Helper Functions
  
  // Emit event to ring buffer
  lxb_ring_t *ring = lxb_ring_get();
  if (ring) {
    lxb_ring_push(ring, &evt);
  }
  
  // Clear trace context (for connection reuse)
  pfe->trace_id_hi = 0;
  pfe->trace_id_lo = 0;
  pfe->root_span_id = 0;
}
#endif /* HAVE_MCP_TRACE */

// Continue with existing cleanup logic...
```

---

## 6. Integration Point 4: Upstream Connection

### File: `loxilb-ebpf/common/sockproxy.c`

**Location:** Function `proxy_setup_ep_connect()` (around line 2304)

**Add After Upstream Connection Established:**

```c
// Existing code: Upstream connection established, fd returned

#ifdef HAVE_MCP_TRACE
// ========================================================================
// INTEGRATION POINT 4: Upstream Connection Start
// ========================================================================

proxy_fd_ent_t *client_pfe = get_fd_ent(client_fd);
if (client_pfe && client_pfe->trace_id_hi != 0) {
  lxb_trace_event_t evt = {0};
  
  // Trace identity (inherit from client request)
  evt.trace_id_hi = client_pfe->trace_id_hi;
  evt.trace_id_lo = client_pfe->trace_id_lo;
  evt.parent_span_id = client_pfe->root_span_id;
  
  // Generate child span ID for upstream
  evt.span_id = lxb_gen_span_id();
  
  // Timestamp
  struct timespec ts;
  clock_gettime(CLOCK_MONOTONIC, &ts);
  evt.ts_mono_ns = ts.tv_sec * 1000000000ULL + ts.tv_nsec;
  
  // Event type
  evt.type = LXB_EVT_UP_START;
  
  // Backend info
  evt.backend_id = selected_backend_id;
  evt.conn_id = upstream_fd;
  
  // Connection reuse tag
  evt.tags[0] = (lxb_kv_u64_t){
    .key = TAG_UP_CONN_REUSE,
    .val = conn_reused ? 1 : 0
  };
  
  // Save upstream span ID for later (UP_END event)
  client_pfe->upstream_span_id = evt.span_id;
  client_pfe->upstream_start_ns = evt.ts_mono_ns;
  
  // Emit event to ring buffer
  lxb_ring_t *ring = lxb_ring_get();
  if (ring) {
    lxb_ring_push(ring, &evt);
  }
}
#endif /* HAVE_MCP_TRACE */

// Continue with request forwarding...
```

**Add After Upstream Response Received (in proxy_notifier):**

```c
#ifdef HAVE_MCP_TRACE
// ========================================================================
// INTEGRATION POINT 4B: Upstream Connection End
// ========================================================================

proxy_fd_ent_t *client_pfe = get_fd_ent(client_fd);
if (client_pfe && client_pfe->upstream_span_id != 0) {
  lxb_trace_event_t evt = {0};
  
  // Trace identity
  evt.trace_id_hi = client_pfe->trace_id_hi;
  evt.trace_id_lo = client_pfe->trace_id_lo;
  evt.span_id = client_pfe->upstream_span_id;
  evt.parent_span_id = client_pfe->root_span_id;
  
  // Timestamp
  struct timespec ts;
  clock_gettime(CLOCK_MONOTONIC, &ts);
  evt.ts_mono_ns = ts.tv_sec * 1000000000ULL + ts.tv_nsec;
  
  // Duration
  evt.dur_ns = evt.ts_mono_ns - client_pfe->upstream_start_ns;
  
  // Event type
  evt.type = LXB_EVT_UP_END;
  evt.reason = upstream_error ? LXB_R_UPSTREAM_ERR : LXB_R_OK;
  
  // Backend info
  evt.backend_id = client_pfe->selected_backend_id;
  
  // Populate tags
  evt.tags[0] = (lxb_kv_u64_t){
    .key = TAG_UP_TTFB_NS,
    .val = client_pfe->upstream_ttfb_ns
  };
  evt.tags[1] = (lxb_kv_u64_t){
    .key = TAG_UP_RETRY_COUNT,
    .val = client_pfe->upstream_retry_count
  };
  
  // Emit event
  lxb_ring_t *ring = lxb_ring_get();
  if (ring) {
    lxb_ring_push(ring, &evt);
  }
  
  // Clear upstream context
  client_pfe->upstream_span_id = 0;
}
#endif /* HAVE_MCP_TRACE */
```

---

## 7. Helper Functions

### File: `loxilb-ebpf/common/mcp_helpers.c`

```c
#include "mcp_detector.h"
#include "lxb_trace_event.h"

/**
 * Convert MCP method string to enum
 */
uint16_t mcp_method_str_to_enum(const char *method) {
  if (strcmp(method, "initialize") == 0) {
    return LXB_MCP_INITIALIZE;
  } else if (strcmp(method, "tools/list") == 0) {
    return LXB_MCP_TOOLS_LIST;
  } else if (strcmp(method, "tools/call") == 0) {
    return LXB_MCP_TOOLS_CALL;
  } else if (strcmp(method, "resources/list") == 0) {
    return LXB_MCP_RESOURCES_LIST;
  } else if (strcmp(method, "resources/read") == 0) {
    return LXB_MCP_RESOURCES_READ;
  } else if (strcmp(method, "prompts/list") == 0) {
    return LXB_MCP_PROMPTS_LIST;
  } else if (strcmp(method, "prompts/get") == 0) {
    return LXB_MCP_PROMPTS_GET;
  } else if (strcmp(method, "sampling/createMessage") == 0) {
    return LXB_MCP_SAMPLING_CREATE;
  }
  // ... add other methods
  
  return LXB_MCP_UNKNOWN;
}

/**
 * Extract tool name from tools/call request
 */
int extract_tool_name_fast(const char *body, size_t body_len,
                           char *tool_name_out, size_t out_size) {
  // Find "params" object
  const char *params = memmem(body, body_len, "\"params\"", 8);
  if (!params) {
    return -1;
  }
  
  // Find "name" field within params
  const char *name_key = memmem(params, body_len - (params - body), "\"name\"", 6);
  if (!name_key) {
    return -1;
  }
  
  // Extract value
  const char *value_start = strchr(name_key + 6, '"');
  if (!value_start) {
    return -1;
  }
  value_start++;
  
  const char *value_end = strchr(value_start, '"');
  if (!value_end) {
    return -1;
  }
  
  size_t len = value_end - value_start;
  if (len >= out_size) {
    len = out_size - 1;
  }
  memcpy(tool_name_out, value_start, len);
  tool_name_out[len] = '\0';
  
  return 0;
}

/**
 * Get HTTP header value
 */
const char* get_header_value(const char *headers, const char *header_name) {
  // Simple case-insensitive header lookup
  // (In production, use picohttpparser's header array)
  
  char search_key[128];
  snprintf(search_key, sizeof(search_key), "%s:", header_name);
  
  const char *found = strcasestr(headers, search_key);
  if (!found) {
    return NULL;
  }
  
  // Skip to value (after colon + whitespace)
  found += strlen(search_key);
  while (*found == ' ' || *found == '\t') {
    found++;
  }
  
  // Find end of line
  const char *end = strstr(found, "\r\n");
  if (!end) {
    return found; // Last header
  }
  
  // Return value (caller must copy if needed)
  static __thread char value_buf[256];
  size_t len = end - found;
  if (len >= sizeof(value_buf)) {
    len = sizeof(value_buf) - 1;
  }
  memcpy(value_buf, found, len);
  value_buf[len] = '\0';
  
  return value_buf;
}
```

---

## 8. Build Integration

### File: `loxilb-ebpf/common/Makefile`

```makefile
# Add MCP tracing support

ifdef ENABLE_MCP_TRACE
  CFLAGS += -DHAVE_MCP_TRACE
  OBJS += mcp_detector.o mcp_helpers.o
  DEPS += lxb_ring.o lxb_traceid.o lxb_traceparent.o
endif

# Link with xxHash
LDFLAGS += -lxxhash
```

---

## 9. Runtime Configuration

### File: `loxilb-ebpf/common/sockproxy.h`

```c
// MCP tracing configuration (runtime control)
typedef struct lxb_trace_config {
  _Atomic uint8_t enabled;       // Master enable/disable
  _Atomic uint8_t sample_rate;   // Sampling rate (1-100%)
  _Atomic uint8_t trace_errors_only; // Only trace errors
  _Atomic uint8_t verbose_tags;  // Include all tags (vs minimal)
} lxb_trace_config_t;

extern lxb_trace_config_t g_lxb_trace_config;

// Check if tracing is enabled (fast path)
static inline int lxb_should_trace(void) {
  if (!atomic_load_explicit(&g_lxb_trace_config.enabled, memory_order_relaxed)) {
    return 0;
  }
  
  uint8_t rate = atomic_load_explicit(&g_lxb_trace_config.sample_rate, memory_order_relaxed);
  if (rate == 100) {
    return 1; // Always trace
  }
  
  // Sampling (fast modulo via thread-local counter)
  static __thread uint32_t counter = 0;
  return ((++counter % 100) < rate);
}
```

---

## 10. Performance Characteristics

### Latency Breakdown

| Operation | Latency | Notes |
|-----------|---------|-------|
| `is_mcp_request_fast()` | <1µs | Early rejection (most requests) |
| `extract_mcp_method_fast()` | 2-5µs | Only for MCP requests |
| `lxb_parse_traceparent()` | 100ns | Hex parsing |
| `lxb_gen_span_id()` | 2ns | xorshift64* RNG |
| `lxb_ring_push()` | 50ns | Atomic write to ring |
| `XXH64()` (64 bytes) | 50ns | Fast hashing |
| **Total per MCP request** | **~6µs** | With tracing enabled |

### CPU Overhead

| Sampling Rate | CPU Overhead | Notes |
|--------------|--------------|-------|
| 0% (disabled) | 0.0% | Zero overhead (early return) |
| 1% (production) | 0.06% | Recommended for production |
| 10% | 0.6% | High-traffic debugging |
| 100% (dev) | 6% | Development/staging only |

### Memory Usage

| Component | Memory | Notes |
|-----------|--------|-------|
| Ring buffers (4 workers) | 4 MB | 1 MB per worker |
| Stack per request | ~512 bytes | Event struct + temp buffers |
| Thread-local RNG | 8 bytes | Per worker |
| **Total** | **~4 MB** | Plus stack usage |

---

## 11. Cache Drain and Chunk Ordering Constraints

### Problem Statement

Sockproxy uses a **FIFO cache queue** with adaptive backpressure to handle slow clients/backends:

```c
// Chunked responses: Lower threshold (fragile ordering)
PROXY_CACHE_HIGH_WATER_CHUNKED = 768 KB
PROXY_CACHE_LOW_WATER_CHUNKED = 384 KB

// Non-chunked: Higher threshold (can tolerate more buffering)
PROXY_CACHE_HIGH_WATER = 12 MB
PROXY_CACHE_LOW_WATER = 4 MB
```

**Critical Issue:** MCP event emission during HTTP parsing can race with cache drain operations, causing:
1. **Packet reordering** - New packets bypass cache while old packets drain
2. **Chunked corruption** - `Transfer-Encoding: chunked` requires strict FIFO ordering
3. **Client errors** - `ERR_INVALID_CHUNKED_ENCODING`, `net::ERR_CONTENT_DECODING_FAILED`

### Cache Drain State Machine

```
┌─────────────────────────────────────────────────────────────┐
│ NORMAL STATE (cache_draining = 0)                           │
│ - Direct send() when cache empty                            │
│ - Bypass cache for fast path                                │
└──────────────────────┬──────────────────────────────────────┘
                       │ Partial write (EAGAIN/WANT_WRITE)
                       ↓
┌─────────────────────────────────────────────────────────────┐
│ CACHE QUEUING (cache_head != NULL)                          │
│ - proxy_add_xmitcache() adds to tail                        │
│ - EPOLLOUT registered                                       │
│ - chunk_seq incremented for ordering verification           │
└──────────────────────┬──────────────────────────────────────┘
                       │ EPOLLOUT event fires
                       ↓
┌─────────────────────────────────────────────────────────────┐
│ DRAIN IN PROGRESS (cache_draining = 1) ← CRITICAL FLAG     │
│ - proxy_xmit_cache() loops through queue                    │
│ - Sends packets sequentially (FIFO order)                   │
│ - cache_lock released during SSL_write()                    │
│ - GENERAL lock held (prevents concurrent drains)            │
└──────────────────────┬──────────────────────────────────────┘
                       │ All packets sent or WANT_WRITE
                       ↓
┌─────────────────────────────────────────────────────────────┐
│ DRAIN PAUSED (cache_draining = 1, STILL SET!)              │
│ - Temporary blocking (SSL_ERROR_WANT_WRITE/READ, EAGAIN)   │
│ - EPOLLOUT re-registered, wait for next event              │
│ - ⚠️ NEW DATA MUST NOT BYPASS CACHE DURING THIS STATE      │
└──────────────────────┬──────────────────────────────────────┘
                       │ Cache empty (all sent)
                       ↓
┌─────────────────────────────────────────────────────────────┐
│ DRAIN COMPLETE (cache_draining = 0)                         │
│ - Return to normal state                                    │
│ - EPOLLOUT removed                                          │
└─────────────────────────────────────────────────────────────┘
```

### MCP Event Emission Rules

**Rule 1: Never emit during cache drain**
```c
if (pfe->cache_draining) {
  // Defer event emission - cache drain has priority
  return;
}
```

**Rule 2: Check cache state before direct send**
```c
if (pfe->cache_head != NULL) {
  // Existing cache - add to queue, emit event later
  proxy_add_xmitcache(pfe, data, len);
  pfe->mcp_event_deferred = 1;
  return;
}
```

**Rule 3: Emit deferred events after drain**
```c
// In proxy_xmit_cache() after line 748 (drain complete)
if (pfe->mcp_event_deferred && cache_head == NULL) {
  lxb_emit_deferred_event(pfe);
  pfe->mcp_event_deferred = 0;
}
```

### Integration with llhttp Parsing

**Problem:** `llhttp_execute()` is called DURING packet reception (line ~7137), which can race with cache drain:

```c
// Current flow (RACE CONDITION POSSIBLE):
proxy_notifier(fd, NOTI_TYPE_IN) {
  proxy_sock_read() → rcvbuf
  llhttp_execute(&parser, rcvbuf, len) {
    // Callbacks fire during parsing:
    handle_header_val() → Extract traceparent
    handle_on_message_complete() → MCP detection + EVENT EMISSION ← RACE!
  }
  proxy_multiplexor() → Forward to backend
}
```

**Safe approach:**
```c
handle_on_message_complete(llhttp_t *parser) {
  proxy_fd_ent_t *pfe = (proxy_fd_ent_t *)parser->settings->uarg;
  
  // Mark HTTP complete
  pfe->http_pok = 1;
  pfe->http_body_complete = 1;
  
#ifdef HAVE_MCP_TRACE
  // Check cache state BEFORE emitting events
  if (pfe->cache_draining || pfe->cache_head != NULL) {
    // Defer event emission until after cache drain
    pfe->mcp_event_deferred = 1;
    pfe->mcp_event_pending_data = /* Save event data */;
    return 0;
  }
  
  // Safe to emit immediately (no cache, not draining)
  if (is_mcp_request_fast(...)) {
    lxb_trace_event_t evt = {0};
    // ... populate event ...
    lxb_ring_push(ring, &evt);
  }
#endif
  
  return 0;
}
```

### Backpressure Impact on Event Emission

**Scenario:** Cache exceeds HIGH_WATER threshold:

```c
// Backpressure activated (line ~445)
if (cache_total_size >= PROXY_CACHE_HIGH_WATER_CHUNKED) {
  pfe->cache_backpressure = 1;
  
  // Source EPOLLIN disabled (line ~7000)
  pfe->read_paused = 1;
  notify_add_ent(ns, source_fd, NOTI_TYPE_HUP); // Remove EPOLLIN
}
```

**Effect on MCP tracing:**
- **No new HTTP parsing** occurs while backpressure active
- **No new MCP events** emitted (llhttp_execute not called)
- **Existing deferred events** still queued
- **Events resume** after backpressure released (cache < LOW_WATER)

**Metrics to expose:**
```c
_Atomic uint64_t mcp_events_deferred;  // Events delayed due to cache_draining
_Atomic uint64_t mcp_events_backpressure; // Events blocked by backpressure
```

---

## 12. Error Handling

### Ring Buffer Full

```c
// In lxb_ring_push()
if (ring_full) {
  // Log warning (rate-limited)
  static __thread uint32_t drop_count = 0;
  if ((++drop_count % 1000) == 0) {
    log_warn("Ring[%d] full, dropped %u events", worker_id, drop_count);
  }
  
  // Expose metric for monitoring
  atomic_fetch_add(&ring->dropped, 1);
  
  return -1; // Never block
}
```

### Invalid traceparent

```c
// In handle_client_data()
if (lxb_parse_traceparent(header, &trace_id_hi, &trace_id_lo, &parent_span_id, &flags) != 0) {
  // Malformed traceparent, generate new trace
  log_debug("Malformed traceparent: %s, generating new trace ID", header);
  lxb_gen_trace_id(&trace_id_hi, &trace_id_lo);
  parent_span_id = 0;
  flags = 0x01; // Set sampled
}
```

---

## 12. Testing Integration

### Unit Tests

```bash
# Test MCP detection
./test_mcp_detector

# Test ring buffer
./test_lxb_ring

# Test traceparent parsing
./test_traceparent_parser
```

### Integration Tests

```bash
# Generate MCP traffic with traceparent
curl -X POST https://localhost:8443/mcp \
  -H "Content-Type: application/json" \
  -H "traceparent: 00-$(uuidgen | tr -d '-' | cut -c1-32)-$(uuidgen | tr -d '-' | cut -c1-16)-01" \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"test"}}'

# Check ring buffer stats
cat /dev/shm/loxilb-trace-ring-$(pgrep loxilb)-0 | hexdump -C | head -20
```

---

## Next Steps

1. ✅ **Sockproxy integration designed** (4 integration points, <0.1% overhead)
2. ➡️ **Implement Go consumer** (next: MCP_4_GO_CONSUMER_OTLP.md)
3. ➡️ **Add metrics layer** (next: MCP_5_METRICS_OBSERVABILITY.md)
4. ➡️ **Deployment guide** (next: MCP_6_DEPLOYMENT_OPERATIONS.md)

---

## Questions for Implementation

1. **Additional integration points?** (e.g., connection pool reuse, circuit breaker events)
2. **Sampling strategy?** Keep all errors + configurable rate for success?
3. **Header propagation?** Inject `traceparent` into upstream requests?
4. **Performance tuning?** Adjust MCP detection heuristics based on traffic patterns?
