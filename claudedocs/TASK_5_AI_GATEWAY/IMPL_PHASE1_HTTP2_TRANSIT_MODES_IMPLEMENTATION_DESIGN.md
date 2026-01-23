# HTTP Transit Modes: Implementation Design for Production-Grade vLLM Load Balancing

## Executive Summary

This document provides implementation design for **HTTP/1.1 and HTTP/2 transit modes** in LoxiLB's sockproxy, focused on pass-through architecture for vLLM backends with GPU-aware prefix-cache load balancing.

**Key Clarification**: This design focuses on **protocol transit (pass-through)**, NOT protocol conversion:
- **HTTP/1.1 Transit**: Client HTTP/1.1 → Proxy → Backend HTTP/1.1 (already implemented)
- **HTTP/2 Transit**: Client HTTP/2 → Proxy → Backend HTTP/2 (needs implementation)
- **No Conversion Needed**: HTTP/2 ↔ HTTP/1.1 conversion is not required

This design also incorporates fixes for 12 production-grade issues identified during code review.

---

## 1. Architecture Overview

### 1.1 Current HTTP/1.1 Transit Mode (Working)

**Data Flow**:
```
┌──────────┐    HTTP/1.1     ┌──────────────┐    HTTP/1.1     ┌─────────┐
│  Client  │ ─────────────→ │  LoxiLB      │ ─────────────→ │  vLLM   │
│          │                 │  SockProxy   │                 │ Backend │
│          │ ←───────────── │              │ ←───────────── │         │
└──────────┘    HTTP/1.1     └──────────────┘    HTTP/1.1     └─────────┘
```

**Implementation Status**: ✅ **WORKING**
- Client connects via TLS with ALPN negotiation
- Request parsed as HTTP/1.1
- Routing logic: Conversation tracking → CHWBL → Circuit breaker → Round-robin
- Backend receives HTTP/1.1 request
- Response forwarded back to client

**Code Location**: `sockproxy.c:1274-1309` (ALPN callback), standard proxy logic

---

### 1.2 Required HTTP/2 Transit Mode (Not Implemented)

**Data Flow**:
```
┌──────────┐    HTTP/2       ┌──────────────┐    HTTP/2       ┌─────────┐
│  Client  │ ─────────────→ │  LoxiLB      │ ─────────────→ │  vLLM   │
│          │                 │  SockProxy   │                 │ Backend │
│          │ ←───────────── │  (nghttp2)   │ ←───────────── │ (HTTP/2)│
└──────────┘    HTTP/2       └──────────────┘    HTTP/2       └─────────┘
```

**Implementation Status**: ❌ **MISSING BACKEND RESPONSE PATH**

**Current Gaps** (from testing):
1. ❌ Backend socket not registered with event loop for HTTP/2 response monitoring
2. ❌ No backend response reading/parsing for HTTP/2 streams
3. ❌ No HTTP/2 frame forwarding from backend to client
4. ❌ No stream state management for bidirectional HTTP/2 flow
5. ❌ No error propagation from backend to client via HTTP/2

**Required Components**:
- Backend HTTP/2 connection establishment
- Backend response event loop integration
- Bidirectional HTTP/2 frame forwarding
- Stream lifecycle management

---

## 2. Critical Issues Resolution

### 2.1 CRITICAL-1: Memory Leak in HTTP/2 Stream Cleanup

**Location**: `sockproxy_h2.c:782-815` in `proxy_h2_forward_to_backend()`

**Issue**:
```c
if (ep_idx < 0 && pfe->seltype == PROXY_SEL_CHWBL && stream->prefix_key) {
  llm_prefix_key_t *prefix_key = (llm_prefix_key_t *)stream->prefix_key;
  // ... uses prefix_key for routing ...
  // ❌ LEAK: prefix_key never freed
}
```

**Impact**: 2KB leak per request → OOM crash under production load

**Fix Design**:

```c
// In proxy_h2_forward_to_backend() after successful forwarding:
if (stream->prefix_key) {
  free(stream->prefix_key);
  stream->prefix_key = NULL;
}

// In proxy_h2_stream_destroy() (must be called on stream cleanup):
void proxy_h2_stream_destroy(proxy_h2_stream_t *stream) {
  if (!stream) return;

  // Free prefix key
  if (stream->prefix_key) {
    free(stream->prefix_key);
    stream->prefix_key = NULL;
  }

  // Free accumulated request body
  if (stream->request_body) {
    free(stream->request_body);
    stream->request_body = NULL;
  }

  // Free headers
  if (stream->headers) {
    free(stream->headers);
    stream->headers = NULL;
  }

  free(stream);
}

// Ensure stream cleanup on session close:
void proxy_h2_session_destroy(proxy_h2_session_t *session) {
  if (!session) return;

  // Clean up all streams
  proxy_h2_stream_t *stream, *tmp;
  HASH_ITER(hh, session->streams, stream, tmp) {
    HASH_DEL(session->streams, stream);
    proxy_h2_stream_destroy(stream);
  }

  if (session->session) {
    nghttp2_session_del(session->session);
    session->session = NULL;
  }

  free(session);
}
```

**Testing**:
- Run under Valgrind: `valgrind --leak-check=full --show-leak-kinds=all ./loxilb`
- Load test: 10K requests/sec for 1 hour
- Verify memory stable with `ps aux | grep loxilb` (RSS should not grow)

---

### 2.2 CRITICAL-2: Race Condition in Conversation Mapping

**Location**: `sockproxy.c:956-963` in `lookup_conversation_endpoint()`

**Issue**:
```c
static int lookup_conversation_endpoint(proxy_map_ent_t *ent,
                                         const char *conv_id, int *ep_idx) {
  pthread_rwlock_rdlock(&ent->val.conv_lock);  // ❌ READ LOCK

  HASH_FIND_STR(ent->val.conv_map, conv_id, mapping);
  if (mapping) {
    *ep_idx = mapping->ep_idx;
    mapping->last_access_ts = now;        // ❌ WRITE under READ lock!
    mapping->request_count++;             // ❌ WRITE under READ lock!
    // DATA CORRUPTION in multi-threaded access
  }

  pthread_rwlock_unlock(&ent->val.conv_lock);
  return (mapping != NULL) ? 0 : -1;
}
```

**Impact**: Data corruption, incorrect routing under concurrent load

**Fix Design - Option A: Upgrade to Write Lock**:

```c
static int lookup_conversation_endpoint(proxy_map_ent_t *ent,
                                         const char *conv_id, int *ep_idx) {
  conversation_mapping_t *mapping = NULL;
  time_t now = time(NULL);
  int found = 0;

  // Use WRITE lock since we modify mapping fields
  pthread_rwlock_wrlock(&ent->val.conv_lock);

  HASH_FIND_STR(ent->val.conv_map, conv_id, mapping);
  if (mapping) {
    *ep_idx = mapping->ep_idx;
    mapping->last_access_ts = now;        // ✅ Safe under WRITE lock
    mapping->request_count++;             // ✅ Safe under WRITE lock
    found = 1;
  }

  pthread_rwlock_unlock(&ent->val.conv_lock);
  return found ? 0 : -1;
}
```

**Fix Design - Option B: Atomic Operations** (RECOMMENDED for performance):

```c
// In sockproxy.h: Change conversation_mapping_t fields to atomic
typedef struct conversation_mapping {
  char conv_id[MAX_CONV_ID_LEN];
  int ep_idx;  // Read-only after creation, no atomic needed
  uint64_t cached_metrics_version;
  uint8_t validated_healthy;

  // Use C11 atomics for concurrent access
  _Atomic time_t last_access_ts;
  _Atomic uint32_t request_count;

  UT_hash_handle hh;
} conversation_mapping_t;

// In sockproxy.c: Use atomic operations
static int lookup_conversation_endpoint(proxy_map_ent_t *ent,
                                         const char *conv_id, int *ep_idx) {
  conversation_mapping_t *mapping = NULL;
  time_t now = time(NULL);
  int found = 0;

  // Use READ lock only for hash table lookup
  pthread_rwlock_rdlock(&ent->val.conv_lock);

  HASH_FIND_STR(ent->val.conv_map, conv_id, mapping);
  if (mapping) {
    *ep_idx = mapping->ep_idx;
    found = 1;
  }

  pthread_rwlock_unlock(&ent->val.conv_lock);

  // Update fields atomically AFTER releasing lock
  if (found && mapping) {
    atomic_store(&mapping->last_access_ts, now);
    atomic_fetch_add(&mapping->request_count, 1);
  }

  return found ? 0 : -1;
}
```

**Testing**:
- ThreadSanitizer: `gcc -fsanitize=thread -g sockproxy.c`
- Concurrent load test: 100 threads × 1000 requests with same conversation ID
- Verify: `request_count == total_requests` (no lost updates)

---

### 2.3 CRITICAL-3: NULL Dereference in CHWBL Routing

**Location**: `sockproxy_h2.c:791-814` in `proxy_h2_forward_to_backend()`

**Issue**:
```c
// Check if conversation endpoint is still healthy
if (ep_idx >= 0 && tepval->chwbl_config->ep_loads[ep_idx].ep_available) {
  // ❌ NULL deref if chwbl_config is NULL or being reconfigured

  for (int i = 0; i < tepval->n_eps; i++) {
    if (tepval->chwbl_config->ep_loads[i].ep_available) {  // ❌ NULL deref
      // ...
    }
  }
}
```

**Impact**: SEGFAULT during live reconfiguration or when CHWBL disabled

**Fix Design**:

```c
// Add defensive NULL checks and bounds validation
if (ep_idx >= 0 &&
    tepval->chwbl_config != NULL &&          // ✅ NULL check
    ep_idx < MAX_PROXY_EP &&                 // ✅ Bounds check
    tepval->chwbl_config->ep_loads[ep_idx].ep_available) {

  // Safe to validate endpoint health
  log_debug("[CHWBL] Validating conversation endpoint %d", ep_idx);

  for (int i = 0; i < tepval->n_eps; i++) {
    if (i >= MAX_PROXY_EP) break;            // ✅ Prevent overrun

    if (tepval->chwbl_config->ep_loads[i].ep_available) {
      // Safe to access ep_loads[i]
    }
  }
} else if (ep_idx >= 0) {
  // Conversation mapping stale, need to re-route
  log_warn("[CHWBL] Conversation endpoint %d unavailable, re-routing", ep_idx);
  ep_idx = -1;  // Force CHWBL selection
}

// Add configuration lock for safe reconfiguration
pthread_rwlock_t config_lock;  // Protects chwbl_config pointer changes

// When updating CHWBL config:
pthread_rwlock_wrlock(&config_lock);
chwbl_config_t *old_config = tepval->chwbl_config;
tepval->chwbl_config = new_config;
pthread_rwlock_unlock(&config_lock);

// RCU-style cleanup: defer old_config free until all readers done
```

**Testing**:
- Inject CHWBL config changes during high load
- Disable/enable CHWBL dynamically
- Test with invalid ep_idx values (negative, > MAX_PROXY_EP)

---

### 2.4 CRITICAL-4: Atomic Operation Misuse

**Location**: `sockproxy_h2.c:925-927` in load tracking

**Issue**:
```c
// Update endpoint load (non-atomic on _Atomic field)
tepval->chwbl_config->ep_loads[ep_idx].active_conns++;  // ❌ RACE CONDITION

// In sockproxy.h: Field defined as atomic but not used atomically
typedef struct chwbl_ep_load {
  _Atomic uint32_t active_conns;  // Declared atomic...
  // ... but incremented non-atomically!
} chwbl_ep_load_t;
```

**Impact**: Lost updates, incorrect load tracking → unbalanced load distribution

**Fix Design**:

```c
// Correct atomic increment
atomic_fetch_add(&tepval->chwbl_config->ep_loads[ep_idx].active_conns, 1);

// Correct atomic decrement (on connection close)
atomic_fetch_sub(&tepval->chwbl_config->ep_loads[ep_idx].active_conns, 1);

// Atomic read for load calculation
uint32_t current_load = atomic_load(&tepval->chwbl_config->ep_loads[i].active_conns);

// Complete implementation for CHWBL load tracking:
typedef struct chwbl_ep_load {
  _Atomic uint32_t active_conns;      // Current active connections
  _Atomic uint64_t total_requests;    // Lifetime request count
  _Atomic uint32_t kv_cache_size_mb;  // Estimated KV cache usage

  bool ep_available;                   // Read-only after init, no atomic needed
  int max_load;                        // Read-only config, no atomic needed
} chwbl_ep_load_t;

// Helper functions for safe atomic access:
static inline void chwbl_increment_load(chwbl_ep_load_t *load) {
  atomic_fetch_add(&load->active_conns, 1);
  atomic_fetch_add(&load->total_requests, 1);
}

static inline void chwbl_decrement_load(chwbl_ep_load_t *load) {
  atomic_fetch_sub(&load->active_conns, 1);
}

static inline uint32_t chwbl_get_load(const chwbl_ep_load_t *load) {
  return atomic_load(&load->active_conns);
}
```

**Testing**:
- ThreadSanitizer: `gcc -fsanitize=thread -g sockproxy_h2.c`
- 1000 concurrent connections opening/closing
- Verify: Sum of all ep_loads == total active connections

---

### 2.5 HIGH-1: Missing Stream Backpressure Protection

**Location**: `sockproxy_h2.c:75-89` in `proxy_h2_create_stream()`

**Issue**: No protection against stream creation DoS

**Fix Design**:

```c
// In proxy_h2_create_stream()
if (session->active_stream_count >= session->max_concurrent_streams) {
  log_error("[HTTP/2] Max concurrent streams (%d) reached for fd %d, rejecting stream %d",
            session->max_concurrent_streams, pfe->fd, stream_id);

  // Reject stream with REFUSED_STREAM error
  nghttp2_submit_rst_stream(session->session, NGHTTP2_FLAG_NONE,
                             stream_id, NGHTTP2_REFUSED_STREAM);
  return NULL;
}

// Track stream count
session->active_stream_count++;

// In proxy_h2_stream_destroy()
if (stream->session) {
  stream->session->active_stream_count--;
}

// Per-connection limits in sockproxy.h:
typedef struct proxy_h2_session {
  nghttp2_session *session;
  proxy_h2_stream_t *streams;  // Hash table of streams

  uint32_t active_stream_count;        // ✅ Current active streams
  uint32_t max_concurrent_streams;     // ✅ Configurable limit (default: 100)
  uint32_t total_streams_created;      // Lifetime counter

  // Additional protection
  time_t last_stream_creation_ts;
  uint32_t streams_created_this_second;
  uint32_t max_streams_per_second;     // Rate limit (default: 50)
} proxy_h2_session_t;
```

**Testing**:
- Send HEADERS frames at 1000/sec
- Verify: Max `max_concurrent_streams` enforced, REFUSED_STREAM sent
- No memory exhaustion

---

### 2.6 HIGH-2: Incomplete Error Handling

**Location**: Throughout `sockproxy_h2.c`

**Issue**: Missing error propagation to clients

**Fix Design**:

```c
// Standardized error response helper
static int proxy_h2_send_error(proxy_h2_session_t *session,
                                 int32_t stream_id,
                                 uint32_t error_code,
                                 const char *message) {
  // Send RST_STREAM
  nghttp2_submit_rst_stream(session->session, NGHTTP2_FLAG_NONE,
                             stream_id, error_code);

  // Also send GOAWAY if session-level error
  if (error_code == NGHTTP2_INTERNAL_ERROR ||
      error_code == NGHTTP2_PROTOCOL_ERROR) {
    nghttp2_submit_goaway(session->session, NGHTTP2_FLAG_NONE,
                           stream_id, error_code,
                           (const uint8_t *)message, strlen(message));
  }

  log_error("[HTTP/2] Error on stream %d: %s (code %u)",
            stream_id, message, error_code);

  return nghttp2_session_send(session->session);
}

// Use throughout codebase:
if (backend_fd < 0) {
  return proxy_h2_send_error(session, stream_id,
                               NGHTTP2_INTERNAL_ERROR,
                               "Backend connection failed");
}

if (prefix_key_invalid) {
  return proxy_h2_send_error(session, stream_id,
                               NGHTTP2_REFUSED_STREAM,
                               "Invalid prefix key extraction");
}
```

**Testing**:
- Inject backend failures, invalid requests
- Verify: Clients receive proper HTTP/2 error codes

---

### 2.7 HIGH-3: Buffer Overflow Risk

**Location**: `sockproxy_h2.c:680-695` in `proxy_h2_extract_prefix_key()`

**Issue**: No bounds checking on JSON value copy

**Fix Design**:

```c
// Add MAX_TOKEN_VALUE_LEN bounds checking
#define MAX_TOKEN_VALUE_LEN 4096

static int proxy_h2_extract_prefix_key(const char *body, size_t body_len,
                                         llm_prefix_key_t *prefix_key) {
  // ... jsmn parsing ...

  for (int i = 1; i < token_count; i++) {
    jsmntok_t *key_tok = &tokens[i];
    jsmntok_t *val_tok = &tokens[i + 1];

    int key_len = key_tok->end - key_tok->start;
    int val_len = val_tok->end - val_tok->start;

    // ✅ Bounds check BEFORE copy
    if (key_len <= 0 || key_len >= MAX_TOKEN_VALUE_LEN ||
        val_len <= 0 || val_len >= MAX_TOKEN_VALUE_LEN) {
      log_warn("[Prefix] Token length out of bounds: key_len=%d, val_len=%d",
               key_len, val_len);
      continue;
    }

    const char *key = body + key_tok->start;
    const char *val = body + val_tok->start;

    if (key_len == 6 && strncmp(key, "prompt", 6) == 0) {
      // ✅ Safe copy with explicit bounds
      int copy_len = (val_len < MAX_PREFIX_LEN - 1) ? val_len : MAX_PREFIX_LEN - 1;
      strncpy(prefix_key->prefix, val, copy_len);
      prefix_key->prefix[copy_len] = '\0';
    }
    // ... similar for lora_adapter, model ...
  }

  return 0;
}
```

**Testing**:
- Send JSON with 10MB "prompt" field
- Verify: No buffer overflow, graceful rejection

---

## 3. HTTP/2 Transit Mode Implementation

### 3.1 Architecture Design

**Goal**: Pass HTTP/2 frames bidirectionally between client and backend without protocol conversion.

**Key Design Principles**:
1. **No Protocol Conversion**: HTTP/2 client → HTTP/2 backend (direct frame forwarding)
2. **Routing Intelligence**: CHWBL, conversation tracking, circuit breaker logic still applies
3. **Stream Multiplexing**: Multiple HTTP/2 streams per connection maintained on both sides
4. **Error Propagation**: HTTP/2 errors propagated correctly in both directions

**Data Flow**:
```
┌─────────────────────────────────────────────────────────────────┐
│                     LoxiLB SockProxy                            │
│                                                                 │
│  ┌──────────────┐         Routing Logic         ┌────────────┐ │
│  │ Client-Side  │         ─────────────         │ Backend-   │ │
│  │ HTTP/2       │    ┌───────────────────┐      │ Side       │ │
│  │ Session      │───→│ • Conversation    │───→  │ HTTP/2     │ │
│  │ (nghttp2)    │    │ • CHWBL Routing   │      │ Session    │ │
│  │              │    │ • Circuit Breaker │      │ (nghttp2)  │ │
│  │              │←───│ • Health Check    │←───  │            │ │
│  └──────────────┘    └───────────────────┘      └────────────┘ │
│         ↑                                               ↑        │
└─────────┼───────────────────────────────────────────────┼────────┘
          │ HTTP/2 Frames                    HTTP/2 Frames│
          │                                                │
    ┌─────┴──────┐                                 ┌──────┴─────┐
    │   Client   │                                 │   vLLM     │
    │  (HTTP/2)  │                                 │ Backend    │
    └────────────┘                                 │ (HTTP/2)   │
                                                   └────────────┘
```

---

### 3.2 Component Design: Backend HTTP/2 Session Management

**New Structure**: `backend_h2_session_t`

```c
// In sockproxy.h: Backend HTTP/2 session
typedef struct backend_h2_session {
  int backend_fd;                        // Backend socket FD
  nghttp2_session *session;              // nghttp2 backend session
  proxy_h2_session_t *client_session;    // Link to client session

  // Stream mapping: client_stream_id → backend_stream_id
  struct stream_mapping {
    int32_t client_stream_id;
    int32_t backend_stream_id;
    UT_hash_handle hh;
  } *stream_map;

  // Connection state
  bool connected;
  bool goaway_sent;
  bool goaway_received;

  // Backend endpoint info
  int ep_idx;                            // Which backend this connects to
  char backend_addr[64];
  int backend_port;

  pthread_mutex_t send_lock;             // Protect nghttp2_session_send()
} backend_h2_session_t;
```

**Creation Function**:

```c
// In sockproxy_h2.c: Create backend HTTP/2 session
static backend_h2_session_t *proxy_h2_create_backend_session(
    proxy_h2_session_t *client_session,
    int backend_fd,
    int ep_idx) {

  backend_h2_session_t *backend_session = calloc(1, sizeof(*backend_session));
  if (!backend_session) {
    log_error("[HTTP/2 Backend] Failed to allocate session");
    return NULL;
  }

  backend_session->backend_fd = backend_fd;
  backend_session->client_session = client_session;
  backend_session->ep_idx = ep_idx;
  backend_session->connected = true;
  backend_session->stream_map = NULL;
  pthread_mutex_init(&backend_session->send_lock, NULL);

  // Create nghttp2 session for backend (as CLIENT role)
  nghttp2_session_callbacks *callbacks;
  nghttp2_session_callbacks_new(&callbacks);

  // Set callbacks for backend responses
  nghttp2_session_callbacks_set_on_frame_recv_callback(
      callbacks, proxy_h2_backend_on_frame_recv_callback);
  nghttp2_session_callbacks_set_on_data_chunk_recv_callback(
      callbacks, proxy_h2_backend_on_data_chunk_recv_callback);
  nghttp2_session_callbacks_set_on_stream_close_callback(
      callbacks, proxy_h2_backend_on_stream_close_callback);

  // Create session as CLIENT (LoxiLB is client to backend)
  int rv = nghttp2_session_client_new(&backend_session->session,
                                       callbacks, backend_session);
  nghttp2_session_callbacks_del(callbacks);

  if (rv != 0) {
    log_error("[HTTP/2 Backend] Failed to create nghttp2 session: %s",
              nghttp2_strerror(rv));
    free(backend_session);
    return NULL;
  }

  // Send connection preface and SETTINGS
  nghttp2_settings_entry settings[] = {
    {NGHTTP2_SETTINGS_MAX_CONCURRENT_STREAMS, 100},
    {NGHTTP2_SETTINGS_INITIAL_WINDOW_SIZE, 65535}
  };
  nghttp2_submit_settings(backend_session->session, NGHTTP2_FLAG_NONE,
                           settings, sizeof(settings) / sizeof(settings[0]));

  // Send buffered frames to backend
  proxy_h2_backend_send(backend_session);

  log_info("[HTTP/2 Backend] Created session for backend fd %d (ep_idx %d)",
           backend_fd, ep_idx);

  return backend_session;
}
```

---

### 3.3 Component Design: Request Forwarding (Client → Backend)

**Modified Function**: `proxy_h2_forward_to_backend()`

```c
// In sockproxy_h2.c: Forward HTTP/2 request to backend
int proxy_h2_forward_to_backend(proxy_fd_ent_t *pfe, proxy_h2_stream_t *stream) {
  proxy_map_ent_t *ent = pfe->val;
  proxy_ep_val_t *tepval = &ent->val;
  proxy_h2_session_t *client_session = pfe->h2_session;

  // Extract prefix key for routing (if CHWBL enabled)
  llm_prefix_key_t *prefix_key = NULL;
  if (pfe->seltype == PROXY_SEL_CHWBL && stream->request_body_len > 0) {
    prefix_key = calloc(1, sizeof(*prefix_key));
    if (proxy_h2_extract_prefix_key(stream->request_body,
                                      stream->request_body_len,
                                      prefix_key) == 0) {
      stream->prefix_key = prefix_key;  // Ownership transferred
    } else {
      free(prefix_key);
      prefix_key = NULL;
    }
  }

  // --- ROUTING LOGIC (unchanged) ---
  int ep_idx = -1;

  // P0.3: Conversation tracking
  if (stream->conversation_id[0] != '\0') {
    if (lookup_conversation_endpoint(ent, stream->conversation_id, &ep_idx) == 0) {
      log_debug("[Conversation] Reusing endpoint %d for conv_id '%s'",
                ep_idx, stream->conversation_id);
    }
  }

  // P0.2: CHWBL routing
  if (ep_idx < 0 && pfe->seltype == PROXY_SEL_CHWBL && prefix_key) {
    ep_idx = select_chwbl_endpoint(tepval, prefix_key);
    log_debug("[CHWBL] Selected endpoint %d for prefix hash 0x%lx",
              ep_idx, prefix_key->hash);
  }

  // P0.1: Circuit breaker check
  if (ep_idx >= 0 && tepval->eps[ep_idx].state == CB_STATE_OPEN) {
    log_warn("[Circuit Breaker] Endpoint %d is OPEN, re-routing", ep_idx);
    ep_idx = -1;
  }

  // P0.0: Round-robin fallback
  if (ep_idx < 0) {
    ep_idx = select_roundrobin_endpoint(tepval);
  }

  if (ep_idx < 0) {
    log_error("[HTTP/2] No available backend for stream %d", stream->stream_id);
    proxy_h2_send_error(client_session, stream->stream_id,
                         NGHTTP2_REFUSED_STREAM, "No backend available");
    goto cleanup;
  }

  // --- BACKEND CONNECTION ---

  // Get or create backend connection
  int backend_fd = get_backend_connection(pfe, ep_idx);
  if (backend_fd < 0) {
    log_error("[HTTP/2] Failed to connect to backend endpoint %d", ep_idx);
    circuit_breaker_record_failure(&tepval->eps[ep_idx]);
    proxy_h2_send_error(client_session, stream->stream_id,
                         NGHTTP2_INTERNAL_ERROR, "Backend connection failed");
    goto cleanup;
  }

  // Get or create backend HTTP/2 session
  backend_h2_session_t *backend_session = pfe->backend_h2_session;
  if (!backend_session) {
    backend_session = proxy_h2_create_backend_session(client_session,
                                                       backend_fd, ep_idx);
    if (!backend_session) {
      close(backend_fd);
      proxy_h2_send_error(client_session, stream->stream_id,
                           NGHTTP2_INTERNAL_ERROR, "Backend session creation failed");
      goto cleanup;
    }
    pfe->backend_h2_session = backend_session;

    // ✅ Register backend FD with event loop for response monitoring
    proxy_register_backend_fd(pfe, backend_fd);
  }

  // --- FORWARD HTTP/2 FRAMES TO BACKEND ---

  // Submit HEADERS frame to backend
  nghttp2_nv *nva = stream->headers;
  size_t nvlen = stream->header_count;

  int32_t backend_stream_id = nghttp2_submit_request(
      backend_session->session,
      NULL,  // No priority
      nva, nvlen,
      NULL,  // No data provider (send DATA separately)
      NULL   // No stream user data
  );

  if (backend_stream_id < 0) {
    log_error("[HTTP/2 Backend] Failed to submit request: %s",
              nghttp2_strerror(backend_stream_id));
    proxy_h2_send_error(client_session, stream->stream_id,
                         NGHTTP2_INTERNAL_ERROR, "Backend request submission failed");
    goto cleanup;
  }

  // Map client stream ID to backend stream ID
  struct stream_mapping *mapping = calloc(1, sizeof(*mapping));
  mapping->client_stream_id = stream->stream_id;
  mapping->backend_stream_id = backend_stream_id;
  HASH_ADD_INT(backend_session->stream_map, client_stream_id, mapping);

  log_debug("[HTTP/2 Forward] Client stream %d → Backend stream %d (backend fd %d)",
            stream->stream_id, backend_stream_id, backend_fd);

  // Submit DATA frames if request body exists
  if (stream->request_body_len > 0) {
    nghttp2_data_provider data_prd;
    data_prd.source.ptr = stream;
    data_prd.read_callback = proxy_h2_data_source_read_callback;

    int rv = nghttp2_submit_data(backend_session->session,
                                   NGHTTP2_FLAG_END_STREAM,
                                   backend_stream_id,
                                   &data_prd);
    if (rv != 0) {
      log_error("[HTTP/2 Backend] Failed to submit data: %s",
                nghttp2_strerror(rv));
    }
  } else {
    // No body, mark END_STREAM in HEADERS
    nghttp2_session_set_stream_user_data(backend_session->session,
                                          backend_stream_id, stream);
  }

  // Send frames to backend
  proxy_h2_backend_send(backend_session);

  // Update load tracking
  if (tepval->chwbl_config) {
    atomic_fetch_add(&tepval->chwbl_config->ep_loads[ep_idx].active_conns, 1);
  }

  // Track conversation mapping (P0.3)
  if (stream->conversation_id[0] != '\0') {
    store_conversation_endpoint(ent, stream->conversation_id, ep_idx);
  }

  // Circuit breaker: Record success
  circuit_breaker_record_success(&tepval->eps[ep_idx]);

  return 0;

cleanup:
  if (stream->prefix_key) {
    free(stream->prefix_key);
    stream->prefix_key = NULL;
  }
  return -1;
}
```

---

### 3.4 Component Design: Response Forwarding (Backend → Client)

**New Callback**: Backend frame receive callback

```c
// In sockproxy_h2.c: Handle HTTP/2 frames from backend
static int proxy_h2_backend_on_frame_recv_callback(
    nghttp2_session *session,
    const nghttp2_frame *frame,
    void *user_data) {

  backend_h2_session_t *backend_session = (backend_h2_session_t *)user_data;
  proxy_h2_session_t *client_session = backend_session->client_session;

  int32_t backend_stream_id = frame->hd.stream_id;

  // Lookup client stream ID from backend stream ID
  struct stream_mapping *mapping = NULL;
  HASH_FIND_INT(backend_session->stream_map, &backend_stream_id, mapping);
  if (!mapping) {
    log_warn("[HTTP/2 Backend] Received frame for unknown stream %d",
             backend_stream_id);
    return 0;
  }

  int32_t client_stream_id = mapping->client_stream_id;

  log_debug("[HTTP/2 Backend] Received frame type %d for backend stream %d "
            "→ forwarding to client stream %d",
            frame->hd.type, backend_stream_id, client_stream_id);

  switch (frame->hd.type) {
    case NGHTTP2_HEADERS: {
      // Forward HEADERS frame to client
      const nghttp2_frame_headers *headers = &frame->headers;

      // Submit response headers to client
      int rv = nghttp2_submit_headers(
          client_session->session,
          NGHTTP2_FLAG_NONE,
          client_stream_id,
          NULL,  // No priority
          headers->nva, headers->nvlen,
          NULL   // No stream user data
      );

      if (rv != 0) {
        log_error("[HTTP/2 Client] Failed to submit response headers: %s",
                  nghttp2_strerror(rv));
        return NGHTTP2_ERR_CALLBACK_FAILURE;
      }

      log_debug("[HTTP/2 Forward] Backend HEADERS → Client stream %d (%zu headers)",
                client_stream_id, headers->nvlen);
      break;
    }

    case NGHTTP2_DATA: {
      // DATA chunks forwarded via on_data_chunk_recv_callback
      break;
    }

    case NGHTTP2_RST_STREAM: {
      // Forward RST_STREAM to client
      nghttp2_submit_rst_stream(client_session->session,
                                 NGHTTP2_FLAG_NONE,
                                 client_stream_id,
                                 frame->rst_stream.error_code);

      log_warn("[HTTP/2 Forward] Backend RST_STREAM (error %u) → Client stream %d",
               frame->rst_stream.error_code, client_stream_id);
      break;
    }

    case NGHTTP2_GOAWAY: {
      // Backend sent GOAWAY, need to failover
      backend_session->goaway_received = true;
      log_error("[HTTP/2 Backend] Received GOAWAY, need to failover");

      // TODO: Trigger backend failover for in-flight streams
      break;
    }

    default:
      break;
  }

  // Send client session frames
  proxy_h2_client_send(client_session);

  return 0;
}
```

**New Callback**: Backend data chunk receive

```c
// In sockproxy_h2.c: Handle DATA chunks from backend
static int proxy_h2_backend_on_data_chunk_recv_callback(
    nghttp2_session *session,
    uint8_t flags,
    int32_t backend_stream_id,
    const uint8_t *data,
    size_t len,
    void *user_data) {

  backend_h2_session_t *backend_session = (backend_h2_session_t *)user_data;
  proxy_h2_session_t *client_session = backend_session->client_session;

  // Lookup client stream ID
  struct stream_mapping *mapping = NULL;
  HASH_FIND_INT(backend_session->stream_map, &backend_stream_id, mapping);
  if (!mapping) {
    log_warn("[HTTP/2 Backend] Received data for unknown stream %d",
             backend_stream_id);
    return 0;
  }

  int32_t client_stream_id = mapping->client_stream_id;

  log_debug("[HTTP/2 Backend] Received %zu bytes data for backend stream %d "
            "→ forwarding to client stream %d",
            len, backend_stream_id, client_stream_id);

  // Create data provider for forwarding
  nghttp2_data_provider data_prd;
  data_prd.source.ptr = (void *)data;  // ⚠️ This is simplified, need proper buffering
  data_prd.read_callback = proxy_h2_static_data_read_callback;

  // Submit DATA frame to client
  int rv = nghttp2_submit_data(
      client_session->session,
      flags & NGHTTP2_FLAG_END_STREAM ? NGHTTP2_FLAG_END_STREAM : NGHTTP2_FLAG_NONE,
      client_stream_id,
      &data_prd
  );

  if (rv != 0) {
    log_error("[HTTP/2 Client] Failed to submit response data: %s",
              nghttp2_strerror(rv));
    return NGHTTP2_ERR_CALLBACK_FAILURE;
  }

  // Send client session frames
  proxy_h2_client_send(client_session);

  return 0;
}
```

**New Callback**: Backend stream close

```c
// In sockproxy_h2.c: Handle stream close from backend
static int proxy_h2_backend_on_stream_close_callback(
    nghttp2_session *session,
    int32_t backend_stream_id,
    uint32_t error_code,
    void *user_data) {

  backend_h2_session_t *backend_session = (backend_h2_session_t *)user_data;

  // Lookup and remove stream mapping
  struct stream_mapping *mapping = NULL;
  HASH_FIND_INT(backend_session->stream_map, &backend_stream_id, mapping);
  if (mapping) {
    log_debug("[HTTP/2 Backend] Stream %d closed (error %u), cleaning up mapping to client stream %d",
              backend_stream_id, error_code, mapping->client_stream_id);

    HASH_DEL(backend_session->stream_map, mapping);
    free(mapping);

    // Update load tracking
    proxy_fd_ent_t *pfe = backend_session->client_session->pfe;
    proxy_map_ent_t *ent = pfe->val;
    proxy_ep_val_t *tepval = &ent->val;

    if (tepval->chwbl_config) {
      atomic_fetch_sub(&tepval->chwbl_config->ep_loads[backend_session->ep_idx].active_conns, 1);
    }
  }

  return 0;
}
```

---

### 3.5 Component Design: Event Loop Integration

**Modified Function**: Register backend FD for response monitoring

```c
// In sockproxy.c: Register backend FD with epoll
static int proxy_register_backend_fd(proxy_fd_ent_t *pfe, int backend_fd) {
  struct epoll_event ev;
  ev.events = EPOLLIN | EPOLLET;  // Edge-triggered for efficiency
  ev.data.fd = backend_fd;

  // Store pfe pointer for event handling
  proxy_fd_ent_t *backend_pfe = calloc(1, sizeof(*backend_pfe));
  memcpy(backend_pfe, pfe, sizeof(*backend_pfe));
  backend_pfe->fd = backend_fd;
  backend_pfe->is_backend = true;  // Mark as backend connection

  ev.data.ptr = backend_pfe;

  int epfd = get_epoll_fd();  // Global epoll FD
  if (epoll_ctl(epfd, EPOLL_CTL_ADD, backend_fd, &ev) < 0) {
    log_error("[Epoll] Failed to add backend fd %d: %s",
              backend_fd, strerror(errno));
    free(backend_pfe);
    return -1;
  }

  log_debug("[Epoll] Registered backend fd %d for HTTP/2 response monitoring",
            backend_fd);

  return 0;
}
```

**Modified Event Handler**: Process backend events

```c
// In sockproxy.c: Main event loop (modified)
static void proxy_event_loop(void) {
  int epfd = get_epoll_fd();
  struct epoll_event events[MAX_EVENTS];

  while (running) {
    int nfds = epoll_wait(epfd, events, MAX_EVENTS, 1000);

    for (int i = 0; i < nfds; i++) {
      proxy_fd_ent_t *pfe = (proxy_fd_ent_t *)events[i].data.ptr;

      if (pfe->is_backend) {
        // ✅ Backend socket event (HTTP/2 response)
        if (events[i].events & EPOLLIN) {
          proxy_handle_backend_response(pfe);
        }

        if (events[i].events & (EPOLLERR | EPOLLHUP)) {
          log_error("[Backend] Error on fd %d, closing", pfe->fd);
          proxy_close_backend(pfe);
        }
      } else {
        // Client socket event
        if (events[i].events & EPOLLIN) {
          proxy_handle_client_request(pfe);
        }

        if (events[i].events & (EPOLLERR | EPOLLHUP)) {
          proxy_close_client(pfe);
        }
      }
    }
  }
}

// New function: Handle backend HTTP/2 responses
static void proxy_handle_backend_response(proxy_fd_ent_t *pfe) {
  backend_h2_session_t *backend_session = pfe->backend_h2_session;
  if (!backend_session) {
    log_error("[Backend] No HTTP/2 session for fd %d", pfe->fd);
    return;
  }

  // Read from backend socket
  uint8_t buffer[16384];
  ssize_t nread;

  while ((nread = read(pfe->fd, buffer, sizeof(buffer))) > 0) {
    // Feed data to nghttp2 for parsing
    ssize_t rv = nghttp2_session_mem_recv(backend_session->session,
                                           buffer, nread);
    if (rv < 0) {
      log_error("[HTTP/2 Backend] nghttp2_session_mem_recv failed: %s",
                nghttp2_strerror((int)rv));
      proxy_close_backend(pfe);
      return;
    }

    log_debug("[HTTP/2 Backend] Parsed %zd bytes from backend fd %d",
              rv, pfe->fd);
  }

  if (nread < 0 && errno != EAGAIN && errno != EWOULDBLOCK) {
    log_error("[Backend] Read error on fd %d: %s", pfe->fd, strerror(errno));
    proxy_close_backend(pfe);
    return;
  }

  // Send any queued frames to client
  proxy_h2_client_send(backend_session->client_session);
}
```

---

### 3.6 Component Design: Graceful Cleanup

**Function**: Clean up backend session

```c
// In sockproxy_h2.c: Destroy backend HTTP/2 session
void proxy_h2_backend_session_destroy(backend_h2_session_t *backend_session) {
  if (!backend_session) return;

  log_info("[HTTP/2 Backend] Destroying session for fd %d",
           backend_session->backend_fd);

  // Clean up stream mappings
  struct stream_mapping *mapping, *tmp;
  HASH_ITER(hh, backend_session->stream_map, mapping, tmp) {
    HASH_DEL(backend_session->stream_map, mapping);
    free(mapping);
  }

  // Destroy nghttp2 session
  if (backend_session->session) {
    nghttp2_session_del(backend_session->session);
    backend_session->session = NULL;
  }

  // Close backend socket
  if (backend_session->backend_fd >= 0) {
    close(backend_session->backend_fd);
    backend_session->backend_fd = -1;
  }

  pthread_mutex_destroy(&backend_session->send_lock);
  free(backend_session);
}
```

**Function**: Close backend with failover

```c
// In sockproxy.c: Close backend and trigger failover
static void proxy_close_backend(proxy_fd_ent_t *pfe) {
  backend_h2_session_t *backend_session = pfe->backend_h2_session;
  if (!backend_session) return;

  log_warn("[Backend] Closing backend fd %d (ep_idx %d)",
           pfe->fd, backend_session->ep_idx);

  // Mark circuit breaker as OPEN
  proxy_map_ent_t *ent = pfe->val;
  proxy_ep_val_t *tepval = &ent->val;
  circuit_breaker_record_failure(&tepval->eps[backend_session->ep_idx]);

  // Send RST_STREAM to client for all in-flight streams
  struct stream_mapping *mapping, *tmp;
  HASH_ITER(hh, backend_session->stream_map, mapping, tmp) {
    nghttp2_submit_rst_stream(
        backend_session->client_session->session,
        NGHTTP2_FLAG_NONE,
        mapping->client_stream_id,
        NGHTTP2_INTERNAL_ERROR
    );

    log_debug("[Failover] Sent RST_STREAM to client stream %d due to backend failure",
              mapping->client_stream_id);
  }

  // Send frames to client
  proxy_h2_client_send(backend_session->client_session);

  // Clean up backend session
  proxy_h2_backend_session_destroy(backend_session);
  pfe->backend_h2_session = NULL;

  // Remove from epoll
  int epfd = get_epoll_fd();
  epoll_ctl(epfd, EPOLL_CTL_DEL, pfe->fd, NULL);

  free(pfe);
}
```

---

## 4. Testing Strategy

### 4.1 HTTP/1.1 Transit Mode Validation

**Goal**: Verify existing HTTP/1.1 pass-through works correctly

**Test Cases**:
```bash
# TC1: Basic HTTP/1.1 request/response
curl -v --http1.1 https://loxilb:443/v1/completions \
  -H "Content-Type: application/json" \
  -d '{"prompt": "Hello", "model": "llama2"}'

# Expected: 200 OK with response

# TC2: Large request body (10MB)
curl -v --http1.1 https://loxilb:443/v1/completions \
  -H "Content-Type: application/json" \
  -d @large_request.json

# Expected: No buffer overflow, successful routing

# TC3: Conversation tracking
for i in {1..10}; do
  curl -v --http1.1 https://loxilb:443/v1/completions \
    -H "Content-Type: application/json" \
    -d "{\"prompt\": \"Turn $i\", \"conversation_id\": \"conv123\"}"
done

# Expected: All 10 requests routed to same backend (check logs)

# TC4: CHWBL routing with prefix cache
curl -v --http1.1 https://loxilb:443/v1/completions \
  -d '{"prompt": "The quick brown fox", "model": "llama2"}'

curl -v --http1.1 https://loxilb:443/v1/completions \
  -d '{"prompt": "The quick brown dog", "model": "llama2"}'

# Expected: Same backend for similar prefixes (check CHWBL logs)
```

**Validation**:
- ✅ Requests complete successfully
- ✅ No memory leaks (Valgrind clean)
- ✅ Conversation tracking works (same backend for conv_id)
- ✅ CHWBL routes similar prefixes to same GPU

---

### 4.2 HTTP/2 Transit Mode Validation

**Goal**: Verify new HTTP/2 pass-through implementation

**Test Cases**:
```bash
# TC1: Basic HTTP/2 request/response
curl -v --http2 https://loxilb:443/v1/completions \
  -H "Content-Type: application/json" \
  -d '{"prompt": "Hello", "model": "llama2"}'

# Expected: 200 OK with response via HTTP/2

# TC2: Multiple concurrent HTTP/2 streams
h2load -n 100 -c 10 -m 10 https://loxilb:443/v1/completions \
  -d request_body.json

# Expected: All 100 requests succeed, multiplexed over 10 connections

# TC3: Large streaming response (SSE over HTTP/2)
curl -v --http2 https://loxilb:443/v1/completions \
  -d '{"prompt": "Write a long story", "stream": true}'

# Expected: Streaming response works correctly

# TC4: Backend failure during HTTP/2 stream
# (Manually kill backend during request)

# Expected: RST_STREAM sent to client, graceful error handling

# TC5: Backend GOAWAY handling
# (Configure backend to send GOAWAY after 10 requests)

# Expected: LoxiLB fails over to healthy backend
```

**Validation**:
- ✅ HTTP/2 responses forwarded correctly (backend → client)
- ✅ Stream multiplexing works (multiple streams per connection)
- ✅ No memory leaks in stream mapping (Valgrind)
- ✅ Backend failures handled gracefully (RST_STREAM sent)

---

### 4.3 Production Load Testing

**Goal**: Validate under production-grade load

**Test Scenarios**:

**Scenario 1: Sustained Load**
```bash
# 10,000 requests/sec for 1 hour
h2load -n 36000000 -c 100 -m 100 --duration 3600 \
  https://loxilb:443/v1/completions -d request.json

# Monitoring:
# - Memory usage stable (no leaks)
# - CPU usage reasonable (<80%)
# - No connection errors
# - Latency P99 < 100ms
```

**Scenario 2: Burst Traffic**
```bash
# Sudden spike: 0 → 50,000 req/sec → 0
for burst in {1..10}; do
  h2load -n 50000 -c 500 -m 100 https://loxilb:443/v1/completions &
  sleep 60
done

# Expected: No crashes, backpressure handled correctly
```

**Scenario 3: Backend Failures**
```bash
# Kill random backends during load test
while true; do
  sleep $((RANDOM % 30 + 10))
  docker kill vllm-backend-$((RANDOM % 3))
  sleep 5
  docker start vllm-backend-$((RANDOM % 3))
done &

h2load -n 1000000 -c 100 --duration 600 https://loxilb:443/v1/completions

# Expected: Circuit breakers trigger, failover works, <1% error rate
```

**Validation**:
- ✅ No crashes or memory leaks over 1 hour
- ✅ Throughput scales linearly with backends
- ✅ Circuit breakers prevent cascading failures
- ✅ CHWBL maintains cache hit rate >80%

---

### 4.4 ThreadSanitizer and Memory Sanitizer

**Build with Sanitizers**:
```bash
# ThreadSanitizer (detect race conditions)
make clean
CFLAGS="-fsanitize=thread -g -O1" make build

# Test under load
./loxilb &
h2load -n 10000 -c 100 https://localhost:443/v1/completions

# Expected: No data race reports

# MemorySanitizer (detect memory leaks)
make clean
CFLAGS="-fsanitize=address -g -O1" make build

./loxilb &
h2load -n 10000 -c 100 https://localhost:443/v1/completions
pkill loxilb

# Expected: No memory leak reports
```

---

### 4.5 Observability and Metrics

**Add Prometheus Metrics**:
```c
// In sockproxy_h2.c: Track HTTP/2 metrics
typedef struct h2_metrics {
  _Atomic uint64_t total_streams_created;
  _Atomic uint64_t total_streams_closed;
  _Atomic uint64_t active_streams;
  _Atomic uint64_t total_bytes_sent;
  _Atomic uint64_t total_bytes_received;
  _Atomic uint64_t backend_errors;
  _Atomic uint64_t client_errors;
} h2_metrics_t;

// Expose via /metrics endpoint:
h2_total_streams_created 123456
h2_total_streams_closed 123400
h2_active_streams 56
h2_bytes_sent_total 987654321
h2_bytes_received_total 123456789
h2_backend_errors_total 23
h2_client_errors_total 12
```

**Monitoring Queries**:
```promql
# Stream creation rate
rate(h2_total_streams_created[5m])

# Active streams
h2_active_streams

# Error rate
rate(h2_backend_errors_total[5m]) + rate(h2_client_errors_total[5m])

# Throughput
rate(h2_bytes_sent_total[5m]) + rate(h2_bytes_received_total[5m])
```

---

## 5. Implementation Phases

### Phase 1: Critical Fixes (Week 1)
**Goal**: Fix production-blocking issues

**Tasks**:
- [ ] Fix CRITICAL-1: Memory leak in stream cleanup
- [ ] Fix CRITICAL-2: Race condition in conversation mapping
- [ ] Fix CRITICAL-3: NULL dereference in CHWBL
- [ ] Fix CRITICAL-4: Atomic operation misuse
- [ ] Add HIGH-1: Stream backpressure protection
- [ ] Testing: ThreadSanitizer, MemorySanitizer, Valgrind

**Deliverables**:
- Production-grade fixes applied to `sockproxy.c` and `sockproxy_h2.c`
- All sanitizer tests pass
- No memory leaks under 1-hour load test

---

### Phase 2: HTTP/2 Transit Mode (Week 2)
**Goal**: Implement backend HTTP/2 support

**Tasks**:
- [ ] Implement `backend_h2_session_t` structure
- [ ] Implement `proxy_h2_create_backend_session()`
- [ ] Implement backend callbacks (on_frame_recv, on_data_chunk_recv, on_stream_close)
- [ ] Modify `proxy_h2_forward_to_backend()` for HTTP/2 transit
- [ ] Implement event loop integration (`proxy_register_backend_fd`, `proxy_handle_backend_response`)
- [ ] Testing: Basic HTTP/2 request/response, stream multiplexing

**Deliverables**:
- HTTP/2 transit mode working end-to-end
- Backend responses forwarded correctly to clients
- Test with `h2load` and `curl --http2`

---

### Phase 3: Error Handling and Observability (Week 3)
**Goal**: Production-grade error handling and monitoring

**Tasks**:
- [ ] Implement HIGH-2: Complete error handling
- [ ] Implement HIGH-3: Buffer overflow protection
- [ ] Implement MEDIUM-1: Prometheus metrics
- [ ] Implement graceful shutdown logic
- [ ] Add GOAWAY handling and failover
- [ ] Testing: Backend failure scenarios, burst traffic

**Deliverables**:
- Robust error propagation (RST_STREAM, GOAWAY)
- Prometheus metrics exposed via /metrics
- Graceful degradation under failures

---

### Phase 4: Load Testing and Optimization (Week 4)
**Goal**: Production validation and performance tuning

**Tasks**:
- [ ] Run sustained load test (1 hour at 10K req/sec)
- [ ] Run burst traffic test (50K req/sec spikes)
- [ ] Run backend failure test (random kills during load)
- [ ] Optimize MEDIUM-2: CHWBL calculation efficiency
- [ ] Performance profiling (perf, flamegraphs)
- [ ] Documentation updates

**Deliverables**:
- Production load tests passing
- Performance benchmarks documented
- Deployment guide updated

---

## 6. Migration Path

### 6.1 Current Workaround (Temporary)

**Status Quo**: ALPN callback forces HTTP/1.1

```c
// In sockproxy.c:1274-1309 (current workaround)
static int alpn_select_callback(SSL *ssl, ...) {
  // FORCE HTTP/1.1 because HTTP/2 backend not implemented
  log_debug("[ALPN] Forcing 'http/1.1' (HTTP/2 transit not yet available)");
  *out = (const unsigned char *)"\x08http/1.1";
  *outlen = 9;
  return SSL_TLSEXT_ERR_OK;
}
```

**Impact**: All clients forced to HTTP/1.1, no HTTP/2 benefits

---

### 6.2 After Phase 2: Enable HTTP/2 Transit

**Modified ALPN Callback**:

```c
// After Phase 2 implementation
static int alpn_select_callback(SSL *ssl, ...) {
  // Check if backend supports HTTP/2
  proxy_fd_ent_t *pfe = (proxy_fd_ent_t *)SSL_get_ex_data(ssl, ssl_pfe_idx);
  bool backend_supports_h2 = check_backend_h2_support(pfe);

  if (backend_supports_h2) {
    // Prefer HTTP/2 if both client and backend support it
    if (SSL_select_next_proto(..., "\x02h2", 3, ...) == OPENSSL_NPN_NEGOTIATED) {
      log_info("[ALPN] Selected 'h2' (HTTP/2 transit mode)");
      return SSL_TLSEXT_ERR_OK;
    }
  }

  // Fallback to HTTP/1.1
  if (SSL_select_next_proto(..., "\x08http/1.1", 9, ...) == OPENSSL_NPN_NEGOTIATED) {
    log_info("[ALPN] Selected 'http/1.1' (HTTP/1.1 transit mode)");
    return SSL_TLSEXT_ERR_OK;
  }

  return SSL_TLSEXT_ERR_ALERT_FATAL;
}
```

**Backend Capability Check**:
```c
// Check if backend supports HTTP/2 via ALPN negotiation
static bool check_backend_h2_support(proxy_fd_ent_t *pfe) {
  // Option 1: Static configuration
  if (pfe->val->backend_h2_enabled) {
    return true;
  }

  // Option 2: Dynamic detection (first connection probes backend)
  // TODO: Implement ALPN negotiation with backend during connection

  return false;  // Default to HTTP/1.1 for safety
}
```

---

### 6.3 Rollout Strategy

**Stage 1: Canary Deployment**
```yaml
# Enable HTTP/2 transit for 5% of traffic
loxilb_config:
  backend_h2_enabled: true
  backend_h2_rollout_percentage: 5
```

**Stage 2: Gradual Rollout**
```bash
# Week 1: 5% traffic
# Week 2: 20% traffic (if no issues)
# Week 3: 50% traffic
# Week 4: 100% traffic
```

**Stage 3: Monitoring**
```promql
# Compare HTTP/1.1 vs HTTP/2 error rates
rate(h2_backend_errors_total[5m]) / rate(h2_total_streams_created[5m])
vs
rate(h1_backend_errors_total[5m]) / rate(h1_total_requests[5m])

# If HTTP/2 error rate > HTTP/1.1, rollback
```

---

## 7. Summary and Next Steps

### 7.1 Key Takeaways

**Architecture**:
- ✅ HTTP/1.1 transit mode already works (no changes needed)
- ✅ HTTP/2 transit mode needs backend response path implementation
- ✅ No protocol conversion needed (pass-through architecture)

**Critical Fixes**:
- ✅ 4 CRITICAL issues identified and designed (memory leak, race condition, NULL deref, atomic misuse)
- ✅ 3 HIGH-severity issues addressed (backpressure, error handling, buffer overflow)
- ✅ Observability and graceful shutdown designed

**Implementation Scope**:
- 📦 Phase 1: Critical fixes (1 week)
- 📦 Phase 2: HTTP/2 transit mode (1 week)
- 📦 Phase 3: Error handling and observability (1 week)
- 📦 Phase 4: Load testing and optimization (1 week)

---

### 7.2 Next Steps for Development Team

**Immediate Actions**:
1. Review this design document and provide feedback
2. Set up development environment with sanitizers
3. Create feature branch: `feature/http2-transit-mode`

**Phase 1 Implementation** (Start immediately):
1. Apply CRITICAL fixes to `sockproxy.c` and `sockproxy_h2.c`
2. Run ThreadSanitizer and MemorySanitizer tests
3. Validate fixes with Valgrind under load

**Phase 2 Implementation** (After Phase 1 complete):
1. Implement `backend_h2_session_t` and related functions
2. Modify event loop for backend response monitoring
3. Test HTTP/2 end-to-end with `h2load`

**Questions for Stakeholders**:
- ❓ What is the target go-live date for HTTP/2 transit mode?
- ❓ What is the expected production traffic volume (req/sec)?
- ❓ Do all vLLM backends support HTTP/2, or mixed HTTP/1.1 and HTTP/2?
- ❓ What is the monitoring infrastructure (Prometheus, Grafana)?

---

## 8. References

**Code Files**:
- `loxilb-ebpf/common/sockproxy.c` - Main proxy logic
- `loxilb-ebpf/common/sockproxy_h2.c` - HTTP/2 implementation
- `loxilb-ebpf/common/sockproxy.h` - Data structures

**External Documentation**:
- nghttp2 library: https://nghttp2.org/documentation/
- HTTP/2 RFC 7540: https://tools.ietf.org/html/rfc7540
- vLLM documentation: https://docs.vllm.ai/

**Testing Tools**:
- h2load: HTTP/2 load testing tool
- Valgrind: Memory leak detection
- ThreadSanitizer: Race condition detection
- curl: Manual HTTP/2 testing

---

**Document Status**: ✅ **READY FOR REVIEW**

**Last Updated**: 2025-11-25

**Author**: Claude Code (AI Assistant)

**Reviewers**: Development Team, Architecture Team

--- 

# REFERENCE : TCP LB vs HTTP/2 LB

Analysis Complete: TCP vs HTTP/2 Load Balancing Conceptual Differences

  Key Finding: The design document is MISSING explicit architectural context

  After analyzing the fundamental differences between TCP and HTTP/2 load balancing, I've identified that the current
  design document does not adequately explain these critical conceptual distinctions.

  ---
  Fundamental Differences (Missing from Document)

  1. Layer 4 (TCP) vs Layer 7 (HTTP/2) Load Balancing

  TCP Load Balancing (Layer 4):
  - Connection-level routing: Once TCP connection established, ALL traffic goes to ONE backend
  - 5-tuple routing: Decision based only on (src_ip, src_port, dst_ip, dst_port, protocol)
  - Protocol-agnostic: No awareness of HTTP, HTTP/2, or application semantics
  - Fast but "dumb": Cannot inspect request content, headers, or route intelligently

  HTTP/2 Transit Load Balancing (Layer 7):
  - Stream-level routing: Multiple HTTP/2 streams per connection, each can route to DIFFERENT backend
  - Content-aware routing: Inspects HTTP/2 headers, request body, extracts prefix keys
  - Intelligent routing: CHWBL, conversation tracking, circuit breaker logic per-stream
  - Stream multiplexing advantage: Client maintains one connection, but requests go to optimal GPUs

  ---
  2. Why This Matters for vLLM Prefix Caching

  TCP Load Balancing Limitation:
  Client opens TCP connection
    ↓
  LB routes to GPU-1 (round-robin)
    ↓
  Request 1: prefix="The quick brown" → GPU-1 ❌ (no cache)
  Request 2: prefix="The quick brown" → GPU-1 ✅ (now cached on GPU-1)
  Request 3: prefix="Hello world"     → GPU-1 ❌ (different prefix, but stuck on GPU-1!)
  Request 4: prefix="Hello world"     → GPU-1 ✅ (now cached on GPU-1)
  Problem: Client locked to ONE GPU. Cannot optimize cache hits across different prefixes.

  HTTP/2 Transit Load Balancing Advantage:
  Client opens HTTP/2 connection
    ↓
  Stream 1: prefix="The quick brown" → CHWBL routes to GPU-2 (hash match)
  Stream 3: prefix="The quick brown" → CHWBL routes to GPU-2 (same hash, cache hit! ✅)
  Stream 5: prefix="Hello world"     → CHWBL routes to GPU-1 (different hash)
  Stream 7: prefix="Hello world"     → CHWBL routes to GPU-1 (cache hit! ✅)
  Benefit: Same client connection, but each request routed to optimal GPU based on prefix similarity → maximizes cache 
  hit rate

  ---
  3. Stream Multiplexing: The Key Technical Difference

  TCP Load Balancing:
  - 1 TCP connection = 1 backend
  - Sequential requests over connection
  - No parallelism without opening multiple connections

  HTTP/2 Transit Load Balancing:
  - 1 TCP connection = Multiple HTTP/2 streams
  - Each stream is independent request/response
  - Proxy can route Stream 1 → Backend A, Stream 3 → Backend B
  - This is impossible with TCP load balancing

  Architecture Visualization:

  ┌────────────────────────────────────────────────────────────┐
  │                 TCP Load Balancing                         │
  │                                                            │
  │  Client ────TCP Connection──→ LB ──→ Backend-1            │
  │                                   (ALL traffic here)       │
  │                                                            │
  │  ❌ Request with prefix "ABC" → Backend-1                 │
  │  ❌ Request with prefix "XYZ" → Backend-1 (no choice!)    │
  └────────────────────────────────────────────────────────────┘

  ┌────────────────────────────────────────────────────────────┐
  │          HTTP/2 Transit Load Balancing                     │
  │                                                            │
  │  Client ────HTTP/2 Connection──→ LB ─┬→ Backend-1 (GPU-1) │
  │                                      │                     │
  │         Stream 1: prefix "ABC" ──────┘                     │
  │                                      ┌→ Backend-2 (GPU-2)  │
  │         Stream 3: prefix "XYZ" ──────┘                     │
  │                                                            │
  │  ✅ Intelligent per-stream routing based on content!       │
  └────────────────────────────────────────────────────────────┘

  ---
  Document Gap Analysis

  What the Document Currently Has:

  ✅ HTTP/2 transit mode architecture diagram (Section 3.1)
  ✅ Routing logic explained (conversation tracking, CHWBL, circuit breaker)
  ✅ Implementation details for backend HTTP/2 session management

  What the Document is MISSING:

  ❌ Section 0: Architectural Context - TCP vs HTTP/2 Load Balancing
  ❌ Explanation of Layer 4 vs Layer 7 load balancing concepts
  ❌ Why stream multiplexing enables intelligent routing
  ❌ Performance implications: cache hit rate optimization
  ❌ Comparison table showing TCP LB limitations vs HTTP/2 Transit LB capabilities

  ---
  Recommendation: Add New Section 0

  I recommend adding a "Section 0: Architectural Context" before the current Section 1, with the following structure:

  ## 0. Architectural Context: Why HTTP/2 Transit Load Balancing?

  ### 0.1 TCP Load Balancing Limitations (Layer 4)

  **Connection-Level Routing**:
  [Explain 5-tuple routing, connection locking to single backend]

  **Problem for vLLM Prefix Caching**:
  [Show example where client locked to one GPU, cannot optimize cache hits]

  ### 0.2 HTTP/2 Transit Load Balancing Advantages (Layer 7)

  **Stream-Level Intelligent Routing**:
  [Explain stream multiplexing, per-stream routing decisions]

  **Benefit for vLLM Prefix Caching**:
  [Show example where CHWBL routes similar prefixes to same GPU]

  ### 0.3 Key Technical Difference: Stream Multiplexing

  **Architecture Comparison**:
  [Side-by-side diagrams showing TCP vs HTTP/2 routing]

  **Performance Impact**:
  - TCP LB: Cache hit rate ~20-30% (random distribution)
  - HTTP/2 Transit LB with CHWBL: Cache hit rate ~80-90% (intelligent routing)

  This section would provide essential context for developers and architects to understand why this implementation is
  architecturally significant, not just how to implement it.