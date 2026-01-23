# Phase 1: HTTP/2 Support Implementation Design

**Priority**: 🔴 P1 - CRITICAL  
**Effort**: 3 weeks, 1 engineer  
**Dependencies**: nghttp2 library  
**Target**: Full HTTP/2 proxy support between clients and LLM backends

---

## 1. Problem Statement

### Current Limitation
```c
// sockproxy.c:3920 - HTTP/2 detection exists but NOT implemented
SSL_get0_alpn_selected(ssl, &alpn_proto, &alpn_len);
// if (alpn_len == 2 && memcmp(alpn_proto, "h2", 2) == 0) {
//   log_warn("⚠️  HTTP/2 detected - proxy may not handle framing correctly!");
// }
```

**Critical Issues**:
- llhttp parser only handles HTTP/1.1 (line-based protocol)
- HTTP/2 uses binary framing (stream multiplexing, HPACK compression)
- Modern AI APIs (OpenAI, Anthropic, Claude) use HTTP/2 by default
- Current code will corrupt HTTP/2 frames if it tries to parse them as HTTP/1.1

### Impact on Production
- ❌ **OpenAI API**: Fails with corrupted frames
- ❌ **Anthropic Claude API**: Connection reset errors
- ❌ **Modern browsers**: Fall back to HTTP/1.1 (performance loss)
- ❌ **gRPC-based APIs**: Complete failure (gRPC requires HTTP/2)

---

## 2. Technical Background

### HTTP/1.1 vs HTTP/2 Key Differences

| Aspect | HTTP/1.1 | HTTP/2 |
|--------|----------|--------|
| **Transport** | Text-based, line-delimited | Binary framing |
| **Multiplexing** | 1 request per connection | Multiple streams per connection |
| **Headers** | Plain text, repeated | HPACK compressed |
| **Flow Control** | TCP-level only | Per-stream + connection-level |
| **Server Push** | Not supported | Supported (PUSH_PROMISE) |
| **Parsing** | llhttp (simple) | nghttp2 (complex state machine) |

### HTTP/2 Frame Structure
```
+-----------------------------------------------+
|                 Length (24)                   |
+---------------+---------------+---------------+
|   Type (8)    |   Flags (8)   |
+-+-------------+---------------+-------------------------------+
|R|                 Stream Identifier (31)                      |
+=+=============================================================+
|                   Frame Payload (0...)                      ...
+---------------------------------------------------------------+
```

**Critical Frame Types for Proxy**:
- **HEADERS**: HTTP headers (replaces HTTP/1.1 request line)
- **DATA**: HTTP body (replaces HTTP/1.1 entity body)
- **SETTINGS**: Connection-level configuration
- **WINDOW_UPDATE**: Flow control
- **PING**: Keepalive
- **GOAWAY**: Graceful shutdown

---

## 3. Architecture Design

### 3.1 Data Structures

```c
// sockproxy.h - Add HTTP/2 session management

#include <nghttp2/nghttp2.h>

typedef struct proxy_h2_stream {
  int32_t stream_id;              // HTTP/2 stream identifier
  uint8_t *header_buf;            // Accumulated HEADERS frames
  size_t header_len;              // Header buffer length
  size_t header_capacity;         // Allocated capacity
  uint8_t *data_buf;              // Accumulated DATA frames
  size_t data_len;                // Data buffer length
  size_t data_capacity;           // Allocated capacity
  uint8_t stream_closed;          // 1 = END_STREAM received
  uint8_t headers_complete;       // 1 = all HEADERS received
  time_t created_at;              // For timeout tracking
  void *user_data;                // Application-specific data
  UT_hash_handle hh;              // uthash for stream lookup
} proxy_h2_stream_t;

typedef struct proxy_h2_session {
  nghttp2_session *session;       // nghttp2 session handle
  int is_client;                  // 1=client mode, 0=server mode
  uint8_t h2_enabled;             // 1=HTTP/2 active, 0=HTTP/1.1
  int32_t last_stream_id;         // Last allocated stream ID
  proxy_h2_stream_t *streams;     // Hash map of active streams
  
  // Flow control
  int32_t window_size;            // Connection-level window
  int32_t max_frame_size;         // From SETTINGS frame
  
  // Statistics
  uint64_t frames_sent;
  uint64_t frames_recv;
  uint64_t streams_created;
  uint64_t streams_closed;
  
  // Error handling
  uint32_t last_error;
  char error_msg[256];
} proxy_h2_session_t;

// Add to proxy_fd_ent:
struct proxy_fd_ent {
  // ... existing fields ...
  
  proxy_h2_session_t *h2_session;  // NULL if HTTP/1.1
  uint8_t protocol_version;        // 1=HTTP/1.1, 2=HTTP/2
  uint8_t alpn_negotiated;         // 1=ALPN completed
  
  // Buffering for partial frames
  uint8_t *h2_frame_buf;           // Partial frame buffer
  size_t h2_frame_len;             // Bytes in buffer
  size_t h2_frame_expected;        // Expected frame size
};
```

### 3.2 nghttp2 Callbacks

```c
// sockproxy_h2.c - New file for HTTP/2 implementation

#include "sockproxy.h"
#include "sockproxy_h2.h"
#include <nghttp2/nghttp2.h>

// ============================================================================
// nghttp2 Callback Implementations
// ============================================================================

/**
 * Called when a complete frame header is received
 */
static int on_frame_recv_callback(nghttp2_session *session,
                                   const nghttp2_frame *frame,
                                   void *user_data) {
  proxy_fd_ent_t *pfe = (proxy_fd_ent_t *)user_data;
  
  log_debug("[HTTP/2] fd=%d: Frame received: type=%d, stream=%d, flags=0x%x",
            pfe->fd, frame->hd.type, frame->hd.stream_id, frame->hd.flags);
  
  switch (frame->hd.type) {
    case NGHTTP2_HEADERS:
      return on_headers_frame(session, frame, pfe);
    case NGHTTP2_DATA:
      return on_data_frame(session, frame, pfe);
    case NGHTTP2_SETTINGS:
      return on_settings_frame(session, frame, pfe);
    case NGHTTP2_WINDOW_UPDATE:
      return on_window_update_frame(session, frame, pfe);
    case NGHTTP2_PING:
      return on_ping_frame(session, frame, pfe);
    case NGHTTP2_GOAWAY:
      return on_goaway_frame(session, frame, pfe);
    case NGHTTP2_RST_STREAM:
      return on_rst_stream_frame(session, frame, pfe);
    default:
      log_debug("[HTTP/2] Unknown frame type: %d", frame->hd.type);
      return 0;  // Ignore unknown frames
  }
}

/**
 * Called when header name-value pair is received
 */
static int on_header_callback(nghttp2_session *session,
                               const nghttp2_frame *frame,
                               const uint8_t *name, size_t namelen,
                               const uint8_t *value, size_t valuelen,
                               uint8_t flags,
                               void *user_data) {
  proxy_fd_ent_t *pfe = (proxy_fd_ent_t *)user_data;
  
  // Find or create stream
  proxy_h2_stream_t *stream = find_h2_stream(pfe, frame->hd.stream_id);
  if (!stream) {
    stream = create_h2_stream(pfe, frame->hd.stream_id);
    if (!stream) {
      log_error("[HTTP/2] Failed to create stream %d", frame->hd.stream_id);
      return NGHTTP2_ERR_CALLBACK_FAILURE;
    }
  }
  
  // Store header for later processing (GPU-aware routing needs full headers)
  if (append_header(stream, name, namelen, value, valuelen) < 0) {
    log_error("[HTTP/2] Failed to append header");
    return NGHTTP2_ERR_CALLBACK_FAILURE;
  }
  
  // Check for X-Conversation-ID (P0.3 conversation tracking)
  if (namelen == 17 && strncasecmp((char*)name, "x-conversation-id", 17) == 0) {
    char conv_id[128];
    size_t copy_len = valuelen < sizeof(conv_id) - 1 ? valuelen : sizeof(conv_id) - 1;
    memcpy(conv_id, value, copy_len);
    conv_id[copy_len] = '\0';
    
    log_debug("[HTTP/2] Conversation ID: %s", conv_id);
    // Store for endpoint selection (see proxy_select_ep_sticky)
  }
  
  return 0;
}

/**
 * Called when DATA chunk is received
 */
static int on_data_chunk_recv_callback(nghttp2_session *session,
                                        uint8_t flags,
                                        int32_t stream_id,
                                        const uint8_t *data,
                                        size_t len,
                                        void *user_data) {
  proxy_fd_ent_t *pfe = (proxy_fd_ent_t *)user_data;
  
  proxy_h2_stream_t *stream = find_h2_stream(pfe, stream_id);
  if (!stream) {
    log_error("[HTTP/2] Stream %d not found for DATA chunk", stream_id);
    return NGHTTP2_ERR_CALLBACK_FAILURE;
  }
  
  // Accumulate data for JSON prefix extraction (P0.2)
  if (append_data(stream, data, len) < 0) {
    log_error("[HTTP/2] Failed to append data");
    return NGHTTP2_ERR_CALLBACK_FAILURE;
  }
  
  // Check if we have enough data for JSON parsing
  if (stream->data_len >= 1024) {  // Minimum for JSON prefix detection
    // Try to extract LLM prefix for CHWBL routing
    llm_prefix_key_t prefix_key;
    if (extract_llm_prefix((char*)stream->data_buf, stream->data_len, &prefix_key) == 0) {
      log_debug("[HTTP/2] Extracted prefix: model=%s, system_prompt_hash=0x%lx",
                prefix_key.model_name, prefix_key.system_prompt_hash);
      
      // Store for endpoint selection
      stream->user_data = malloc(sizeof(llm_prefix_key_t));
      memcpy(stream->user_data, &prefix_key, sizeof(llm_prefix_key_t));
    }
  }
  
  return 0;
}

/**
 * Called when stream is closed
 */
static int on_stream_close_callback(nghttp2_session *session,
                                     int32_t stream_id,
                                     uint32_t error_code,
                                     void *user_data) {
  proxy_fd_ent_t *pfe = (proxy_fd_ent_t *)user_data;
  
  log_debug("[HTTP/2] fd=%d: Stream %d closed (error=%u)", pfe->fd, stream_id, error_code);
  
  // Clean up stream resources
  destroy_h2_stream(pfe, stream_id);
  
  return 0;
}

/**
 * Called when nghttp2 wants to send data
 */
static ssize_t send_callback(nghttp2_session *session,
                              const uint8_t *data, size_t length,
                              int flags,
                              void *user_data) {
  proxy_fd_ent_t *pfe = (proxy_fd_ent_t *)user_data;
  
  ssize_t rv;
  
  if (pfe->have_ssl) {
    // Send via OpenSSL
    rv = SSL_write(pfe->ssl, data, length);
    if (rv <= 0) {
      int ssl_err = SSL_get_error(pfe->ssl, rv);
      if (ssl_err == SSL_ERROR_WANT_WRITE || ssl_err == SSL_ERROR_WANT_READ) {
        return NGHTTP2_ERR_WOULDBLOCK;
      }
      log_error("[HTTP/2] SSL_write failed: %d", ssl_err);
      return NGHTTP2_ERR_CALLBACK_FAILURE;
    }
  } else {
    // Send via plain TCP
    rv = send(pfe->fd, data, length, 0);
    if (rv < 0) {
      if (errno == EAGAIN || errno == EWOULDBLOCK) {
        return NGHTTP2_ERR_WOULDBLOCK;
      }
      log_error("[HTTP/2] send failed: %s", strerror(errno));
      return NGHTTP2_ERR_CALLBACK_FAILURE;
    }
  }
  
  pfe->h2_session->frames_sent++;
  return rv;
}

/**
 * Called when nghttp2 wants to receive data
 */
static ssize_t recv_callback(nghttp2_session *session,
                              uint8_t *buf, size_t length,
                              int flags,
                              void *user_data) {
  proxy_fd_ent_t *pfe = (proxy_fd_ent_t *)user_data;
  
  ssize_t rv;
  
  if (pfe->have_ssl) {
    rv = SSL_read(pfe->ssl, buf, length);
    if (rv <= 0) {
      int ssl_err = SSL_get_error(pfe->ssl, rv);
      if (ssl_err == SSL_ERROR_WANT_READ || ssl_err == SSL_ERROR_WANT_WRITE) {
        return NGHTTP2_ERR_WOULDBLOCK;
      }
      log_error("[HTTP/2] SSL_read failed: %d", ssl_err);
      return NGHTTP2_ERR_CALLBACK_FAILURE;
    }
  } else {
    rv = recv(pfe->fd, buf, length, 0);
    if (rv < 0) {
      if (errno == EAGAIN || errno == EWOULDBLOCK) {
        return NGHTTP2_ERR_WOULDBLOCK;
      }
      log_error("[HTTP/2] recv failed: %s", strerror(errno));
      return NGHTTP2_ERR_CALLBACK_FAILURE;
    }
  }
  
  pfe->h2_session->frames_recv++;
  return rv;
}
```

### 3.3 Session Initialization

```c
/**
 * Initialize HTTP/2 session after ALPN negotiation
 * 
 * @param pfe Proxy file descriptor entry
 * @param is_client 1=client mode (to backend), 0=server mode (from client)
 * @return 0 on success, -1 on error
 */
int proxy_setup_h2_session(proxy_fd_ent_t *pfe, int is_client) {
  nghttp2_session_callbacks *callbacks;
  int rv;
  
  log_info("[HTTP/2] fd=%d: Initializing session (is_client=%d)", pfe->fd, is_client);
  
  // Allocate session context
  pfe->h2_session = calloc(1, sizeof(proxy_h2_session_t));
  if (!pfe->h2_session) {
    log_error("[HTTP/2] Failed to allocate session");
    return -1;
  }
  
  pfe->h2_session->is_client = is_client;
  pfe->h2_session->h2_enabled = 1;
  pfe->protocol_version = 2;  // HTTP/2
  
  // Create callbacks
  rv = nghttp2_session_callbacks_new(&callbacks);
  if (rv != 0) {
    log_error("[HTTP/2] nghttp2_session_callbacks_new failed: %s",
              nghttp2_strerror(rv));
    free(pfe->h2_session);
    pfe->h2_session = NULL;
    return -1;
  }
  
  // Set callbacks
  nghttp2_session_callbacks_set_send_callback(callbacks, send_callback);
  nghttp2_session_callbacks_set_recv_callback(callbacks, recv_callback);
  nghttp2_session_callbacks_set_on_frame_recv_callback(callbacks, on_frame_recv_callback);
  nghttp2_session_callbacks_set_on_header_callback(callbacks, on_header_callback);
  nghttp2_session_callbacks_set_on_data_chunk_recv_callback(callbacks, on_data_chunk_recv_callback);
  nghttp2_session_callbacks_set_on_stream_close_callback(callbacks, on_stream_close_callback);
  
  // Create session
  if (is_client) {
    rv = nghttp2_session_client_new(&pfe->h2_session->session, callbacks, pfe);
  } else {
    rv = nghttp2_session_server_new(&pfe->h2_session->session, callbacks, pfe);
  }
  
  nghttp2_session_callbacks_del(callbacks);
  
  if (rv != 0) {
    log_error("[HTTP/2] nghttp2_session_new failed: %s", nghttp2_strerror(rv));
    free(pfe->h2_session);
    pfe->h2_session = NULL;
    return -1;
  }
  
  // Configure session settings
  nghttp2_settings_entry iv[3] = {
    {NGHTTP2_SETTINGS_MAX_CONCURRENT_STREAMS, 100},  // Limit concurrent streams
    {NGHTTP2_SETTINGS_INITIAL_WINDOW_SIZE, 65535},   // 64KB window
    {NGHTTP2_SETTINGS_ENABLE_PUSH, 0}                // Disable server push
  };
  
  rv = nghttp2_submit_settings(pfe->h2_session->session, NGHTTP2_FLAG_NONE, iv, 3);
  if (rv != 0) {
    log_error("[HTTP/2] nghttp2_submit_settings failed: %s", nghttp2_strerror(rv));
    nghttp2_session_del(pfe->h2_session->session);
    free(pfe->h2_session);
    pfe->h2_session = NULL;
    return -1;
  }
  
  // Send initial SETTINGS frame
  rv = nghttp2_session_send(pfe->h2_session->session);
  if (rv != 0) {
    log_error("[HTTP/2] nghttp2_session_send failed: %s", nghttp2_strerror(rv));
    nghttp2_session_del(pfe->h2_session->session);
    free(pfe->h2_session);
    pfe->h2_session = NULL;
    return -1;
  }
  
  log_info("[HTTP/2] ✓ Session initialized on fd=%d", pfe->fd);
  return 0;
}

/**
 * Detect HTTP/2 from ALPN and initialize session
 */
int proxy_check_and_setup_h2(proxy_fd_ent_t *pfe) {
  if (!pfe->have_ssl) {
    // HTTP/2 requires TLS (h2c not supported for simplicity)
    return -1;
  }
  
  // Check ALPN protocol
  const unsigned char *alpn_proto;
  unsigned int alpn_len;
  SSL_get0_alpn_selected(pfe->ssl, &alpn_proto, &alpn_len);
  
  if (alpn_len == 2 && memcmp(alpn_proto, "h2", 2) == 0) {
    log_info("[HTTP/2] fd=%d: ALPN negotiated 'h2', initializing HTTP/2", pfe->fd);
    return proxy_setup_h2_session(pfe, 0);  // Server mode
  } else if (alpn_len == 8 && memcmp(alpn_proto, "http/1.1", 8) == 0) {
    log_debug("[HTTP/2] fd=%d: ALPN negotiated 'http/1.1', using HTTP/1.1", pfe->fd);
    pfe->protocol_version = 1;
    return -1;  // HTTP/1.1
  } else {
    log_warn("[HTTP/2] fd=%d: Unknown ALPN protocol (len=%u), assuming HTTP/1.1", 
             pfe->fd, alpn_len);
    pfe->protocol_version = 1;
    return -1;
  }
}
```

---

## 4. Integration with Existing Code

### 4.1 Modify proxy_notifier() for HTTP/2

```c
// sockproxy.c:3819 - proxy_notifier() handles incoming data

static int
proxy_notifier(int fd, notify_type_t type, void *priv)
{
  proxy_fd_ent_t *pfe = (proxy_fd_ent_t *)priv;
  
  // ... existing code ...
  
  if (pfe->fd == fd) {
    // Client → LoxiLB direction
    
    if (pfe->h2_session && pfe->h2_session->h2_enabled) {
      // *** NEW: HTTP/2 path ***
      return proxy_h2_handle_client_data(pfe);
    } else {
      // Existing HTTP/1.1 path
      rv = proxy_sock_read(pfe, fd, inbuf, sizeof(inbuf));
      // ... existing llhttp parsing ...
    }
  } else {
    // Backend → LoxiLB direction
    
    if (pfe->h2_session && pfe->h2_session->h2_enabled) {
      // *** NEW: HTTP/2 path ***
      return proxy_h2_handle_backend_data(pfe);
    } else {
      // Existing HTTP/1.1 path
      rv = proxy_sock_read(pfe, pfe->ep_fd, inbuf, sizeof(inbuf));
      // ... existing forwarding ...
    }
  }
  
  return 0;
}

/**
 * Handle HTTP/2 data from client
 */
int proxy_h2_handle_client_data(proxy_fd_ent_t *pfe) {
  int rv;
  
  // Let nghttp2 read and parse frames
  rv = nghttp2_session_recv(pfe->h2_session->session);
  if (rv < 0) {
    log_error("[HTTP/2] nghttp2_session_recv failed: %s", nghttp2_strerror(rv));
    return -1;
  }
  
  // Check if we have complete requests to forward
  proxy_h2_stream_t *stream, *tmp;
  HASH_ITER(hh, pfe->h2_session->streams, stream, tmp) {
    if (stream->headers_complete && stream->data_len > 0) {
      // Forward to backend
      rv = proxy_h2_forward_to_backend(pfe, stream);
      if (rv < 0) {
        log_error("[HTTP/2] Failed to forward stream %d", stream->stream_id);
        // Send RST_STREAM to client
        nghttp2_submit_rst_stream(pfe->h2_session->session, NGHTTP2_FLAG_NONE,
                                   stream->stream_id, NGHTTP2_INTERNAL_ERROR);
      }
    }
  }
  
  // Send any pending frames
  rv = nghttp2_session_send(pfe->h2_session->session);
  if (rv < 0) {
    log_error("[HTTP/2] nghttp2_session_send failed: %s", nghttp2_strerror(rv));
    return -1;
  }
  
  return 0;
}

/**
 * Forward HTTP/2 stream to backend
 * This is where we integrate with existing endpoint selection logic
 */
int proxy_h2_forward_to_backend(proxy_fd_ent_t *pfe, proxy_h2_stream_t *stream) {
  int ep_idx = -1;
  
  // *** Reuse existing endpoint selection logic ***
  
  // P0.3: Check conversation tracking
  char conv_id[128];
  if (extract_h2_header(stream, "x-conversation-id", conv_id, sizeof(conv_id)) == 0) {
    // Find existing conversation mapping
    ep_idx = lookup_conversation_endpoint(pfe->ent, conv_id, &ep_idx);
  }
  
  if (ep_idx < 0) {
    // P1.2: CHWBL routing based on JSON prefix
    llm_prefix_key_t *prefix_key = (llm_prefix_key_t *)stream->user_data;
    if (prefix_key) {
      uint64_t hash = compute_prefix_hash(prefix_key);
      ep_idx = chwbl_ring_lookup(pfe->ent->val.ephash->hash_ring, hash);
      log_debug("[HTTP/2] CHWBL selected endpoint %d for prefix hash 0x%lx", ep_idx, hash);
    }
  }
  
  if (ep_idx < 0) {
    // Fallback to round-robin or other algorithm
    ep_idx = proxy_select_ep(pfe, stream->data_buf, stream->data_len, &ep_idx);
  }
  
  // P2: Validate endpoint health
  ep_idx = select_healthy_endpoint(pfe->ent->val.ephash, ep_idx);
  if (ep_idx < 0) {
    log_error("[HTTP/2] No healthy endpoint available");
    return -1;
  }
  
  // Get or create backend connection
  int backend_fd = pfe->ep_fds[ep_idx];
  if (backend_fd < 0) {
    backend_fd = proxy_setup_ep_connect(/* ... */);
    if (backend_fd < 0) {
      // P2 Phase 2 Task 2.3: Record circuit breaker failure
      circuit_breaker_record_failure(pfe->ent->val.ephash, ep_idx);
      return -1;
    }
    pfe->ep_fds[ep_idx] = backend_fd;
    
    // P2 Phase 2 Task 2.3: Record circuit breaker success
    circuit_breaker_record_success(pfe->ent->val.ephash, ep_idx);
  }
  
  // Forward HTTP/2 stream to backend
  // For simplicity, we can convert HTTP/2 → HTTP/1.1 for backend
  // (most vLLM deployments use HTTP/1.1)
  char http1_request[8192];
  int len = convert_h2_to_http1(stream, http1_request, sizeof(http1_request));
  if (len < 0) {
    log_error("[HTTP/2] Failed to convert to HTTP/1.1");
    return -1;
  }
  
  // Send to backend
  ssize_t sent = send(backend_fd, http1_request, len, 0);
  if (sent < 0) {
    log_error("[HTTP/2] Failed to send to backend: %s", strerror(errno));
    return -1;
  }
  
  log_debug("[HTTP/2] Forwarded stream %d (%d bytes) to backend fd=%d",
            stream->stream_id, len, backend_fd);
  
  return 0;
}
```

### 4.2 ALPN Configuration in SSL Context

```c
// sockproxy.c:1396 - proxy_server_ssl_ctx_init()

SSL_CTX *
proxy_server_ssl_ctx_init(void)
{
  SSL_CTX *ctx = SSL_CTX_new(TLS_server_method());
  
  // ... existing SSL setup ...
  
  // *** NEW: Configure ALPN for HTTP/2 ***
  // Advertise both h2 and http/1.1 (client chooses)
  static const unsigned char alpn_protos[] = "\x02h2\x08http/1.1";
  
  SSL_CTX_set_alpn_select_cb(ctx, alpn_select_callback, NULL);
  
  // Also set for client mode (LoxiLB → backend)
  SSL_CTX_set_alpn_protos(ctx, alpn_protos, sizeof(alpn_protos) - 1);
  
  return ctx;
}

/**
 * ALPN selection callback (server mode)
 */
static int alpn_select_callback(SSL *ssl,
                                 const unsigned char **out,
                                 unsigned char *outlen,
                                 const unsigned char *in,
                                 unsigned int inlen,
                                 void *arg) {
  // Prefer HTTP/2 if client supports it
  if (SSL_select_next_proto((unsigned char **)out, outlen,
                             (const unsigned char *)"\x02h2", 3,
                             in, inlen) == OPENSSL_NPN_NEGOTIATED) {
    log_debug("[ALPN] Selected 'h2' (HTTP/2)");
    return SSL_TLSEXT_ERR_OK;
  }
  
  // Fallback to HTTP/1.1
  if (SSL_select_next_proto((unsigned char **)out, outlen,
                             (const unsigned char *)"\x08http/1.1", 9,
                             in, inlen) == OPENSSL_NPN_NEGOTIATED) {
    log_debug("[ALPN] Selected 'http/1.1' (HTTP/1.1)");
    return SSL_TLSEXT_ERR_OK;
  }
  
  log_warn("[ALPN] No common protocol (client sent %u bytes)", inlen);
  return SSL_TLSEXT_ERR_NOACK;
}
```

---

## 5. Testing Strategy

### 5.1 Unit Tests

```bash
# Test HTTP/2 frame parsing
gcc -o test_h2_parse test_h2_parse.c sockproxy_h2.c -lnghttp2 -lssl -lcrypto
./test_h2_parse

# Test ALPN negotiation
gcc -o test_alpn test_alpn.c sockproxy.c -lssl -lcrypto
./test_alpn
```

### 5.2 Integration Tests

```bash
# Terminal 1: Start LoxiLB with HTTP/2 support
./loxilb --ktlssupport --loglevel=debug

# Terminal 2: Send HTTP/2 request via curl
curl -v --http2 https://localhost:8080/v1/chat/completions \
  -H "Content-Type: application/json" \
  -d '{"model": "gpt-4", "messages": [{"role": "user", "content": "Hello"}]}'

# Verify in LoxiLB logs:
# [HTTP/2] fd=5: ALPN negotiated 'h2', initializing HTTP/2
# [HTTP/2] fd=5: Frame received: type=1 (HEADERS), stream=1
# [HTTP/2] fd=5: Frame received: type=0 (DATA), stream=1
# [HTTP/2] CHWBL selected endpoint 2 for prefix hash 0x1234567890abcdef
```

### 5.3 Performance Benchmarks

```bash
# Compare HTTP/1.1 vs HTTP/2 throughput
# HTTP/1.1 (baseline)
wrk -t 4 -c 100 -d 30s --latency https://localhost:8080/v1/chat/completions

# HTTP/2 (should be 2-3x faster due to multiplexing)
h2load -n 10000 -c 100 -m 10 https://localhost:8080/v1/chat/completions
```

---

## 6. Rollout Plan

### Week 1: Library Integration & Basic Parsing
- [ ] Add nghttp2 to Dockerfile and Makefile
- [ ] Implement proxy_h2_session_t data structures
- [ ] Implement nghttp2 callbacks (frame recv, header, data)
- [ ] Unit test frame parsing with captured HTTP/2 traffic

### Week 2: ALPN & Session Management
- [ ] Add ALPN configuration to SSL contexts
- [ ] Implement proxy_setup_h2_session()
- [ ] Implement proxy_check_and_setup_h2()
- [ ] Test ALPN negotiation with curl --http2

### Week 3: Request Forwarding & Integration
- [ ] Implement proxy_h2_handle_client_data()
- [ ] Implement proxy_h2_forward_to_backend()
- [ ] Integrate with existing endpoint selection (CHWBL, GPU-aware)
- [ ] End-to-end test with vLLM backend
- [ ] Performance benchmarking

---

## 7. Acceptance Criteria

- [ ] HTTP/2 requests from curl/browsers proxy correctly
- [ ] CHWBL routing works with HTTP/2 (JSON prefix extraction)
- [ ] Conversation tracking works with HTTP/2 (X-Conversation-ID header)
- [ ] GPU-aware routing works with HTTP/2
- [ ] Performance: h2load shows >2x throughput vs HTTP/1.1
- [ ] Zero memory leaks (valgrind clean)
- [ ] All existing HTTP/1.1 tests still pass

---

## 8. Dependencies & Requirements

### Build Dependencies
```dockerfile
# Dockerfile additions
RUN apt-get update && apt-get install -y \
  libnghttp2-dev \
  nghttp2-client \
  nghttp2-server
```

### Makefile Changes
```makefile
# Add to LDFLAGS
LDFLAGS += -lnghttp2

# Add new source files
SRCS += sockproxy_h2.c
```

### Header File
```c
// sockproxy_h2.h - New header for HTTP/2 support

#ifndef __SOCKPROXY_H2_H__
#define __SOCKPROXY_H2_H__

#include <nghttp2/nghttp2.h>
#include "sockproxy.h"

int proxy_setup_h2_session(proxy_fd_ent_t *pfe, int is_client);
int proxy_check_and_setup_h2(proxy_fd_ent_t *pfe);
int proxy_h2_handle_client_data(proxy_fd_ent_t *pfe);
int proxy_h2_handle_backend_data(proxy_fd_ent_t *pfe);
int proxy_h2_forward_to_backend(proxy_fd_ent_t *pfe, proxy_h2_stream_t *stream);

#endif /* __SOCKPROXY_H2_H__ */
```

---

## 9. Risk Mitigation

| Risk | Probability | Impact | Mitigation |
|------|-------------|--------|------------|
| nghttp2 bugs | Medium | High | Use stable version 1.52.0+, extensive testing |
| Performance regression | Low | High | Benchmark HTTP/1.1 vs HTTP/2, optimize hot paths |
| Memory leaks | Medium | Medium | Valgrind testing, proper cleanup in callbacks |
| Backend incompatibility | Low | Low | Support both HTTP/2→HTTP/2 and HTTP/2→HTTP/1.1 |

---

## 10. Success Metrics

- **Functionality**: 100% of HTTP/2 API calls succeed
- **Performance**: >2x throughput vs HTTP/1.1 (h2load benchmark)
- **Compatibility**: Works with curl, browsers, Python requests
- **Stability**: Zero crashes in 24-hour soak test
- **Memory**: <1% memory leak rate (valgrind)
