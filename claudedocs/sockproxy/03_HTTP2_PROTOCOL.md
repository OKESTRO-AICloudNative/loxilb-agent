# LoxiLB Sockproxy - HTTP/2 Protocol Deep Dive

## Purpose of This Document

This document explains the HTTP/2 implementation in sockproxy, including multiplexing, stream management, transit mode, and backpressure. HTTP/2 is fundamentally different from HTTP/1.1 - it uses binary framing, stream multiplexing, and complex flow control. Understanding these concepts is critical for debugging and extending HTTP/2 features.

## HTTP/2 vs HTTP/1.1: Key Differences

| Feature | HTTP/1.1 | HTTP/2 |
|---------|----------|---------|
| **Protocol** | Text-based | Binary framing |
| **Multiplexing** | No (1 request per connection) | Yes (100+ concurrent streams) |
| **Header Compression** | No | Yes (HPACK) |
| **Server Push** | No | Yes (not used in sockproxy) |
| **Flow Control** | TCP only | TCP + HTTP/2 window updates |
| **Prioritization** | No | Yes (stream dependencies) |
| **Upgrade** | Via HTTP Upgrade header | Via ALPN (TLS extension) |

**Why HTTP/2 Matters for LoxiLB**:
- **AI/LLM Workloads**: Streaming responses benefit from multiplexing
- **gRPC Support**: gRPC requires HTTP/2 (mandatory)
- **Performance**: Reduced latency for API gateways
- **Modern Clients**: All browsers default to HTTP/2 over TLS

## High-Level Architecture

```
┌─────────────────────────────────────────────────────────────────┐
│                   CLIENT (HTTP/2 Client)                        │
│               (Browser, gRPC client, mobile app)                │
└────────────────────────────┬────────────────────────────────────┘
                             │
                  TLS + ALPN Negotiation
                  → Protocol: "h2" selected
                             │
                             ▼
┌─────────────────────────────────────────────────────────────────┐
│                    LOXILB SOCKPROXY (HTTP/2)                    │
│                                                                 │
│  ┌────────────────────────────────────────────────────────┐   │
│  │              Client HTTP/2 Session                     │   │
│  │  • nghttp2_session (server mode)                       │   │
│  │  • Stream hash table (active requests)                 │   │
│  │  • Session-level backpressure (50MB watermark)         │   │
│  └────────────────────────────────────────────────────────┘   │
│                              │                                  │
│                              │ Stream Routing                   │
│                              │ (per-stream endpoint selection)  │
│                              ▼                                  │
│  ┌────────────────────────────────────────────────────────┐   │
│  │           Backend HTTP/2 Sessions (Transit Mode)       │   │
│  │  • Multiple backend sessions (one per endpoint)        │   │
│  │  • nghttp2_session (client mode)                       │   │
│  │  • Stream ID mapping (client → backend)                │   │
│  │  • Frame forwarding (minimal parsing)                  │   │
│  └────────────────────────────────────────────────────────┘   │
└────────────────────────────┬────────────────────────────────────┘
                             │
                  HTTP/2 over TLS (or HTTP)
                             │
                             ▼
┌─────────────────────────────────────────────────────────────────┐
│                    BACKEND ENDPOINTS                            │
│   ┌─────────────┐   ┌─────────────┐   ┌─────────────┐         │
│   │ Backend 1   │   │ Backend 2   │   │ Backend N   │         │
│   │ (HTTP/2)    │   │ (HTTP/2)    │   │ (HTTP/2)    │         │
│   └─────────────┘   └─────────────┘   └─────────────┘         │
└─────────────────────────────────────────────────────────────────┘
```

## HTTP/2 Binary Framing

### Frame Structure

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

**Frame Types** (used in sockproxy):
- **HEADERS (0x01)**: HTTP headers (request/response)
- **DATA (0x00)**: Payload data (body)
- **SETTINGS (0x04)**: Connection settings
- **GOAWAY (0x07)**: Graceful shutdown
- **RST_STREAM (0x03)**: Abort individual stream
- **WINDOW_UPDATE (0x08)**: Flow control

### Frame Flags
- **END_STREAM (0x01)**: Last frame in stream
- **END_HEADERS (0x04)**: Header block complete
- **PADDED (0x08)**: Payload is padded
- **PRIORITY (0x20)**: Stream priority included

## Stream Lifecycle

### Stream States (RFC 7540)

```
                        +--------+
                send PP |        | recv PP
               ,--------|  idle  |--------.
              /         |        |         \
             v          +--------+          v
      +----------+          |           +----------+
      |          |          | send H /  |          |
 ,----| reserved |          | recv H    | reserved |----.
 |    | (local)  |          |           | (remote) |    |
 |    +----------+          v           +----------+    |
 |         |             +--------+             |       |
 |         |     recv ES |        | send ES     |       |
 |  send H |     ,-------|  open  |-------.     | recv H|
 |         |    /        |        |        \    |       |
 |         v   v         +--------+         v   v       |
 |    +----------+          |           +----------+    |
 |    |   half   |          |           |   half   |    |
 |    |  closed  |          | send R /  |  closed  |    |
 |    | (remote) |          | recv R    | (local)  |    |
 |    +----------+          |           +----------+    |
 |         |                |                 |         |
 |         |   send ES /    |    recv ES /    |         |
 |         |   send R /     v     send R /    |         |
 |         |   recv R     +--------+   recv R |         |
 | send R /`------------->|        |<---------'\ recv R |
 | recv R                 | closed |           send R / |
 `----------------------->|        |<--------------------'
                          +--------+
```

**State Definitions**:
- **idle**: Stream not yet used
- **open**: Bidirectional communication active
- **half closed (local)**: Local endpoint sent END_STREAM
- **half closed (remote)**: Remote endpoint sent END_STREAM
- **closed**: Stream complete or reset

### Stream in Sockproxy

```c
// File: sockproxy_h2.c, Line ~91
typedef struct proxy_h2_stream {
    int32_t stream_id;           // HTTP/2 stream ID (client-initiated = odd)
    int state;                   // H2_STREAM_IDLE, OPEN, HALF_CLOSED, CLOSED
    
    // Request Headers (collected via on_header callback)
    char method[16];             // GET, POST, PUT, etc.
    char path[256];              // /api/v1/chat/completions
    char authority[256];         // api.example.com:443
    char content_type[64];       // application/json, application/grpc
    char conversation_id[128];   // x-conversation-id (sticky sessions)
    int has_conv_id;             // 1 if conversation_id present
    
    // Request Body (buffered until complete)
    uint8_t *data_buf;           // Buffer for request body
    size_t data_len;             // Bytes received
    size_t data_capacity;        // Buffer capacity
    
    // State Flags
    int headers_complete;        // 1 if all headers received
    int data_complete;           // 1 if END_STREAM received
    
    // Backend Mapping
    int backend_ep_idx;          // Selected backend endpoint
    backend_h2_session_t *backend_session;  // Backend HTTP/2 session
    
    // Generic Header Storage (for gRPC transparency)
    nghttp2_nv *request_headers; // ALL request headers (name-value pairs)
    size_t request_headers_count;
    size_t request_headers_capacity;
    
    // GPU-Aware Routing (AI/LLM workloads)
    llm_prefix_key_t *prefix_key;  // Extracted prompt prefix
    
    // Timestamps
    time_t created_ts;
    time_t last_activity_ts;
    
    // Hash table linkage (uthash)
    UT_hash_handle hh;
    
} proxy_h2_stream_t;
```

## Stream Multiplexing

### Client Session Management

```c
// File: sockproxy_h2.c, Line ~42
typedef struct proxy_h2_session {
    nghttp2_session *session;    // nghttp2 library session object
    proxy_fd_ent_t *pfe;         // Associated connection (client FD)
    int is_server;               // 1 = server mode, 0 = client mode
    
    // Stream Management
    proxy_h2_stream_t *streams;  // Hash table of active streams (uthash)
    uint32_t active_stream_count;
    uint32_t max_concurrent_streams;  // Default: 100 (SETTINGS)
    
    // Session-Level Backpressure (aggregate across all streams)
    size_t total_response_buffer_size;  // Sum of all buffered data
    int backend_read_paused;            // 1 = pause backend reads
    
    // State Flags
    int goaway_sent;             // 1 if GOAWAY sent to client
    int goaway_recv;             // 1 if GOAWAY received from client
    
    // Statistics
    uint64_t frames_recv;        // Total frames received
    uint64_t frames_sent;        // Total frames sent
    uint64_t data_recv;          // Total data bytes received
    uint64_t data_sent;          // Total data bytes sent
    
} proxy_h2_session_t;
```

### Why Separate Stream and Session Structures?

```
Session (1 TCP connection)
  ├─ Stream 1 (GET /api/health)
  ├─ Stream 3 (POST /api/chat)
  ├─ Stream 5 (POST /api/completions)
  └─ Stream 7 (GET /api/models)

Each stream is independent:
  • Separate request/response
  • Separate flow control
  • Separate endpoint selection
  • Separate error handling
```

**Concurrency Benefits**:
- 100 concurrent API requests on single connection
- No head-of-line blocking (unlike HTTP/1.1 pipelining)
- Efficient for AI/LLM streaming (multiple users, single connection)

## nghttp2 Library Integration

### Initialization

```c
// File: sockproxy_h2.c, Line ~1233
int proxy_setup_h2_session(proxy_fd_ent_t *pfe, int is_client)
{
    proxy_h2_session_t *h2_sess = calloc(1, sizeof(proxy_h2_session_t));
    if (!h2_sess) {
        log_error("[HTTP/2] Failed to allocate session");
        return -1;
    }
    
    h2_sess->pfe = pfe;
    h2_sess->is_server = !is_client;  // Inverted: 0=client, 1=server
    h2_sess->max_concurrent_streams = 100;
    
    // Create nghttp2 session
    nghttp2_session_callbacks *callbacks;
    nghttp2_session_callbacks_new(&callbacks);
    
    // Register callbacks
    nghttp2_session_callbacks_set_send_callback(callbacks, proxy_h2_send_callback);
    nghttp2_session_callbacks_set_recv_callback(callbacks, proxy_h2_recv_callback);
    nghttp2_session_callbacks_set_on_frame_recv_callback(callbacks, proxy_h2_on_frame_recv_callback);
    nghttp2_session_callbacks_set_on_stream_close_callback(callbacks, proxy_h2_on_stream_close_callback);
    nghttp2_session_callbacks_set_on_header_callback(callbacks, proxy_h2_on_header_callback);
    nghttp2_session_callbacks_set_on_data_chunk_recv_callback(callbacks, proxy_h2_on_data_chunk_recv_callback);
    
    if (is_client) {
        // Client mode (sockproxy → backend)
        nghttp2_session_client_new(&h2_sess->session, callbacks, h2_sess);
    } else {
        // Server mode (client → sockproxy)
        nghttp2_session_server_new(&h2_sess->session, callbacks, pfe);
        
        // Send SETTINGS frame to client
        nghttp2_settings_entry iv[] = {
            {NGHTTP2_SETTINGS_MAX_CONCURRENT_STREAMS, 100},
            {NGHTTP2_SETTINGS_INITIAL_WINDOW_SIZE, 65535}
        };
        nghttp2_submit_settings(h2_sess->session, NGHTTP2_FLAG_NONE, iv, 2);
    }
    
    nghttp2_session_callbacks_del(callbacks);
    
    pfe->h2_session = h2_sess;
    return 0;
}
```

### Key Callbacks

#### 1. on_frame_recv_callback

**Purpose**: Notified when a complete frame is received.

```c
// File: sockproxy_h2.c, Line ~232
int proxy_h2_on_frame_recv_callback(nghttp2_session *session,
                                     const nghttp2_frame *frame,
                                     void *user_data)
{
    proxy_fd_ent_t *pfe = (proxy_fd_ent_t *)user_data;
    proxy_h2_session_t *h2_sess = pfe->h2_session;
    
    h2_sess->frames_recv++;
    
    switch (frame->hd.type) {
    case NGHTTP2_HEADERS:
        // Headers received
        if (frame->hd.flags & NGHTTP2_FLAG_END_HEADERS) {
            proxy_h2_stream_t *stream = find_stream(h2_sess, frame->hd.stream_id);
            if (stream) {
                stream->headers_complete = 1;
                stream->state = H2_STREAM_OPEN;
                
                // If END_STREAM also set, request has no body
                if (frame->hd.flags & NGHTTP2_FLAG_END_STREAM) {
                    stream->data_complete = 1;
                    stream->state = H2_STREAM_HALF_CLOSED;
                    
                    // Forward request to backend immediately
                    proxy_h2_forward_to_backend(pfe, stream);
                }
            }
        }
        break;
        
    case NGHTTP2_DATA:
        // Data frame received
        if (frame->hd.flags & NGHTTP2_FLAG_END_STREAM) {
            proxy_h2_stream_t *stream = find_stream(h2_sess, frame->hd.stream_id);
            if (stream) {
                stream->data_complete = 1;
                stream->state = H2_STREAM_HALF_CLOSED;
                
                // All data received, forward to backend
                proxy_h2_forward_to_backend(pfe, stream);
            }
        }
        break;
        
    case NGHTTP2_GOAWAY:
        log_warn("[HTTP/2] GOAWAY received: last_stream=%d, error=0x%x",
                 frame->goaway.last_stream_id, frame->goaway.error_code);
        h2_sess->goaway_recv = 1;
        break;
    }
    
    return 0;
}
```

#### 2. on_header_callback

**Purpose**: Called for each header name-value pair.

**CRITICAL**: When using `nghttp2_session_mem_recv()`, this is the ONLY way to access headers. The `frame->headers.nva` array is NOT populated.

```c
// File: sockproxy_h2.c, Line ~295
int proxy_h2_on_header_callback(nghttp2_session *session,
                                 const nghttp2_frame *frame,
                                 const uint8_t *name, size_t namelen,
                                 const uint8_t *value, size_t valuelen,
                                 uint8_t flags,
                                 void *user_data)
{
    proxy_fd_ent_t *pfe = (proxy_fd_ent_t *)user_data;
    proxy_h2_session_t *h2_sess = pfe->h2_session;
    
    // Only process HEADERS frames
    if (frame->hd.type != NGHTTP2_HEADERS) {
        return 0;
    }
    
    // Find or create stream
    proxy_h2_stream_t *stream = find_stream(h2_sess, frame->hd.stream_id);
    if (!stream) {
        stream = create_stream(h2_sess, frame->hd.stream_id);
    }
    
    // Parse important headers (for quick access)
    if (namelen == 7 && memcmp(name, ":method", 7) == 0) {
        snprintf(stream->method, sizeof(stream->method), "%.*s", (int)valuelen, value);
    } else if (namelen == 5 && memcmp(name, ":path", 5) == 0) {
        snprintf(stream->path, sizeof(stream->path), "%.*s", (int)valuelen, value);
    } else if (namelen == 10 && memcmp(name, ":authority", 10) == 0) {
        snprintf(stream->authority, sizeof(stream->authority), "%.*s", (int)valuelen, value);
    } else if (namelen == 17 && memcmp(name, "x-conversation-id", 17) == 0) {
        snprintf(stream->conversation_id, sizeof(stream->conversation_id), "%.*s", (int)valuelen, value);
        stream->has_conv_id = 1;
    }
    
    // ========================================================================
    // GENERIC HEADER STORAGE: Store ALL headers for gRPC transparency
    // Pattern: Allocate dynamic array of nghttp2_nv, copy name/value
    // ========================================================================
    
    // Allocate header storage if needed
    if (!stream->request_headers) {
        stream->request_headers_capacity = 16;
        stream->request_headers = calloc(16, sizeof(nghttp2_nv));
        stream->request_headers_count = 0;
    }
    
    // Grow if needed
    if (stream->request_headers_count >= stream->request_headers_capacity) {
        size_t new_capacity = stream->request_headers_capacity * 2;
        nghttp2_nv *new_headers = realloc(stream->request_headers,
                                           new_capacity * sizeof(nghttp2_nv));
        if (!new_headers) {
            return NGHTTP2_ERR_NOMEM;
        }
        stream->request_headers = new_headers;
        stream->request_headers_capacity = new_capacity;
    }
    
    // Store header (MUST copy since nghttp2 may reuse buffers!)
    nghttp2_nv *nv = &stream->request_headers[stream->request_headers_count];
    
    nv->name = malloc(namelen);
    memcpy(nv->name, name, namelen);
    nv->namelen = namelen;
    
    nv->value = malloc(valuelen);
    memcpy(nv->value, value, valuelen);
    nv->valuelen = valuelen;
    
    nv->flags = NGHTTP2_NV_FLAG_NONE;
    stream->request_headers_count++;
    
    return 0;
}
```

#### 3. on_data_chunk_recv_callback

**Purpose**: Called when DATA frame payload is received.

```c
// File: sockproxy_h2.c, Line ~399
int proxy_h2_on_data_chunk_recv_callback(nghttp2_session *session,
                                          uint8_t flags,
                                          int32_t stream_id,
                                          const uint8_t *data,
                                          size_t len,
                                          void *user_data)
{
    proxy_fd_ent_t *pfe = (proxy_fd_ent_t *)user_data;
    proxy_h2_session_t *h2_sess = pfe->h2_session;
    
    // Find stream
    proxy_h2_stream_t *stream = find_stream(h2_sess, stream_id);
    if (!stream) {
        log_warn("[HTTP/2] Data chunk for unknown stream %d", stream_id);
        return NGHTTP2_ERR_CALLBACK_FAILURE;
    }
    
    // Append data to stream buffer
    if (append_stream_data(stream, data, len) < 0) {
        log_error("[HTTP/2] Failed to buffer data for stream %d", stream_id);
        return NGHTTP2_ERR_CALLBACK_FAILURE;
    }
    
    h2_sess->data_recv += len;
    
    return 0;
}
```

#### 4. send_callback & recv_callback

**Purpose**: nghttp2 asks these callbacks to perform actual I/O.

```c
// File: sockproxy_h2.c, Line ~464
ssize_t proxy_h2_send_callback(nghttp2_session *session,
                                const uint8_t *data, size_t length,
                                int flags,
                                void *user_data)
{
    proxy_fd_ent_t *pfe = (proxy_fd_ent_t *)user_data;
    ssize_t rv;
    
    if (pfe->ssl) {
        // HTTPS: Use SSL_write()
        rv = SSL_write((SSL *)pfe->ssl, data, length);
        
        if (rv <= 0) {
            int err = SSL_get_error((SSL *)pfe->ssl, rv);
            if (err == SSL_ERROR_WANT_WRITE || err == SSL_ERROR_WANT_READ) {
                return NGHTTP2_ERR_WOULDBLOCK;
            }
            return NGHTTP2_ERR_CALLBACK_FAILURE;
        }
    } else {
        // Plain HTTP/2 (rare, but supported)
        rv = send(pfe->fd, data, length, MSG_DONTWAIT | MSG_NOSIGNAL);
        
        if (rv < 0) {
            if (errno == EAGAIN || errno == EWOULDBLOCK) {
                return NGHTTP2_ERR_WOULDBLOCK;
            }
            return NGHTTP2_ERR_CALLBACK_FAILURE;
        }
    }
    
    // Update statistics (transmit direction)
    pfe_ent_accouting(pfe, rv, 1);
    
    return rv;
}

ssize_t proxy_h2_recv_callback(nghttp2_session *session,
                                uint8_t *buf, size_t length,
                                int flags,
                                void *user_data)
{
    proxy_fd_ent_t *pfe = (proxy_fd_ent_t *)user_data;
    ssize_t rv;
    
    if (pfe->ssl) {
        rv = SSL_read((SSL *)pfe->ssl, buf, length);
        
        if (rv == 0) {
            return NGHTTP2_ERR_EOF;  // Connection closed
        }
        
        if (rv < 0) {
            int err = SSL_get_error((SSL *)pfe->ssl, rv);
            if (err == SSL_ERROR_WANT_READ || err == SSL_ERROR_WANT_WRITE) {
                return NGHTTP2_ERR_WOULDBLOCK;
            }
            return NGHTTP2_ERR_CALLBACK_FAILURE;
        }
    } else {
        rv = recv(pfe->fd, buf, length, MSG_DONTWAIT);
        
        if (rv == 0) {
            return NGHTTP2_ERR_EOF;
        }
        
        if (rv < 0) {
            if (errno == EAGAIN || errno == EWOULDBLOCK) {
                return NGHTTP2_ERR_WOULDBLOCK;
            }
            return NGHTTP2_ERR_CALLBACK_FAILURE;
        }
    }
    
    return rv;
}
```

## Request Forwarding to Backend

### Flow: Client → Proxy → Backend

```
1. Client sends HTTP/2 request (stream 1):
   HEADERS frame:
     :method: POST
     :path: /api/chat
     :authority: api.example.com
     content-type: application/json
   DATA frame (END_STREAM):
     {"prompt": "Hello", "model": "gpt-4"}

2. Proxy receives via nghttp2:
   - on_header_callback: Store all headers
   - on_data_chunk_recv_callback: Buffer body
   - on_frame_recv_callback: Detect END_STREAM

3. Proxy selects backend endpoint:
   - Call proxy_select_ep() (Round Robin, CHWBL, GPU-Aware)
   - Check endpoint health (circuit breaker, inactive flag)

4. Proxy creates backend HTTP/2 session (if not exists):
   - Connect to backend (TCP + TLS)
   - nghttp2_session_client_new()
   - Send HTTP/2 connection preface + SETTINGS

5. Proxy forwards request to backend:
   - nghttp2_submit_request() with collected headers
   - nghttp2_data_provider for body
   - Backend stream ID assigned (e.g., 1)

6. Stream mapping stored:
   client_stream_id=1 → backend_stream_id=1, backend_session_ptr
```

### Code: proxy_h2_forward_to_backend()

```c
// File: sockproxy_h2.c, Line ~1612
int proxy_h2_forward_to_backend(proxy_fd_ent_t *pfe, proxy_h2_stream_t *stream)
{
    // 1. Select backend endpoint (if not already selected)
    if (stream->backend_ep_idx < 0) {
        proxy_map_ent_t *pmap = pfe->pmap;
        
        // Build routing key (authority + path)
        char ephash_key[512];
        build_ephash_key(ephash_key, sizeof(ephash_key),
                         stream->authority, stream->path);
        
        // Select endpoint using configured algorithm
        int ep_idx = proxy_select_ep(pfe, (void *)ephash_key,
                                      strlen(ephash_key), &stream->backend_ep_idx);
        
        if (ep_idx < 0) {
            log_error("[HTTP/2] Failed to select backend for stream %d", stream->stream_id);
            // Send 503 Service Unavailable to client
            nghttp2_submit_response(pfe->h2_session->session, stream->stream_id,
                                     /* error response */);
            return -1;
        }
        
        stream->backend_ep_idx = ep_idx;
    }
    
    // 2. Get or create backend HTTP/2 session
    proxy_map_ent_t *pmap = pfe->pmap;
    proxy_epval_t *tepval = pmap->epval;
    
    uint32_t backend_ip = tepval->eps[stream->backend_ep_idx].xip;
    uint16_t backend_port = tepval->eps[stream->backend_ep_idx].xport;
    
    backend_h2_session_t *backend_session =
        proxy_h2_get_backend_session(pfe->h2_session,
                                      backend_ip, backend_port,
                                      pmap->ssl_epctx, NULL);
    
    if (!backend_session) {
        log_error("[HTTP/2] Failed to get backend session for stream %d", stream->stream_id);
        return -1;
    }
    
    stream->backend_session = backend_session;
    
    // 3. Forward request headers to backend
    // CRITICAL: Use stored request_headers (not frame->headers.nva which is empty!)
    int32_t backend_stream_id = nghttp2_submit_request(
        backend_session->session,
        NULL,  // No priority
        stream->request_headers,  // Collected in on_header_callback
        stream->request_headers_count,
        NULL,  // No data provider yet (body follows)
        stream  // User data (for callbacks)
    );
    
    if (backend_stream_id < 0) {
        log_error("[HTTP/2] nghttp2_submit_request failed: %s",
                  nghttp2_strerror(backend_stream_id));
        return -1;
    }
    
    // 4. Create stream mapping (client stream → backend stream)
    stream_mapping_t *mapping = calloc(1, sizeof(stream_mapping_t));
    mapping->client_stream_id = stream->stream_id;
    mapping->backend_stream_id = backend_stream_id;
    HASH_ADD_INT(backend_session->stream_map, client_stream_id, mapping);
    
    // 5. Forward request body (if present)
    if (stream->data_len > 0) {
        // Use data provider callback for body
        h2_data_source_t *data_src = malloc(sizeof(h2_data_source_t));
        data_src->data = stream->data_buf;
        data_src->len = stream->data_len;
        data_src->offset = 0;
        
        nghttp2_data_provider prd;
        prd.source.ptr = data_src;
        prd.read_callback = proxy_h2_data_read_callback;
        
        nghttp2_submit_data(backend_session->session, NGHTTP2_FLAG_END_STREAM,
                            backend_stream_id, &prd);
    } else {
        // No body, send END_STREAM immediately
        nghttp2_submit_data(backend_session->session, NGHTTP2_FLAG_END_STREAM,
                            backend_stream_id, NULL);
    }
    
    // 6. Trigger send (flush frames to backend)
    proxy_h2_client_send(pfe->h2_session);
    
    return 0;
}
```

## Transit Mode: Backend → Client Response Forwarding

### Architecture: Minimal Parsing, Maximum Performance

```
Backend Response:
  HEADERS frame (stream 1):
    :status: 200
    content-type: application/json
  DATA frame (chunk 1): {...}
  DATA frame (chunk 2): {...}
  DATA frame (END_STREAM): {...}

Proxy Processing:
  1. Backend callbacks invoked by nghttp2_session_mem_recv()
  2. on_header_callback: Collect response headers
  3. on_data_chunk_recv_callback: Capture data chunks
  4. on_frame_recv_callback: Detect frame completion

Proxy Forwarding:
  1. Map backend_stream_id → client_stream_id
  2. Forward headers: nghttp2_submit_response()
  3. Forward data: nghttp2_submit_data()
  4. Maintain END_STREAM flag
  5. Send to client: nghttp2_session_send()

Result: Proxy is transparent, preserves frame boundaries
```

### Code: Backend Frame Receive Callback

```c
// File: sockproxy_h2.c, Line ~786
static int proxy_h2_backend_on_frame_recv_callback(nghttp2_session *session,
                                                     const nghttp2_frame *frame,
                                                     void *user_data)
{
    backend_h2_session_t *backend_session = (backend_h2_session_t *)user_data;
    proxy_h2_session_t *client_session = backend_session->client_session;
    
    backend_session->frames_recv++;
    
    // Find stream mapping (backend_stream_id → client_stream_id)
    stream_mapping_t *mapping = NULL;
    stream_mapping_t *tmp;
    HASH_ITER(hh, backend_session->stream_map, mapping, tmp) {
        if (mapping->backend_stream_id == frame->hd.stream_id) {
            break;
        }
    }
    
    if (!mapping) {
        log_warn("[HTTP/2] Frame for unmapped backend stream %d", frame->hd.stream_id);
        return 0;
    }
    
    int32_t client_stream_id = mapping->client_stream_id;
    
    // Forward frame to client based on type
    switch (frame->hd.type) {
    case NGHTTP2_HEADERS: {
        // ====================================================================
        // HEADERS Frame: Forward response headers to client
        // CRITICAL: Use mapping->response_headers (collected in header callback)
        // ====================================================================
        
        if (!mapping->response_headers) {
            log_error("[HTTP/2] No response headers collected for stream %d", client_stream_id);
            return NGHTTP2_ERR_CALLBACK_FAILURE;
        }
        
        // Submit response to client session
        int rv = nghttp2_submit_response(client_session->session,
                                          client_stream_id,
                                          mapping->response_headers,
                                          mapping->response_headers_count,
                                          NULL);  // Data will follow in DATA frames
        
        if (rv != 0) {
            log_error("[HTTP/2] nghttp2_submit_response failed: %s", nghttp2_strerror(rv));
            return NGHTTP2_ERR_CALLBACK_FAILURE;
        }
        
        // Trigger send to client
        proxy_h2_client_send(client_session);
        
        break;
    }
    
    case NGHTTP2_DATA:
        // Data frame forwarding handled in on_data_chunk_recv_callback
        break;
        
    case NGHTTP2_RST_STREAM:
        // Forward RST_STREAM to client
        nghttp2_submit_rst_stream(client_session->session, NGHTTP2_FLAG_NONE,
                                   client_stream_id, frame->rst_stream.error_code);
        proxy_h2_client_send(client_session);
        break;
        
    case NGHTTP2_GOAWAY:
        // Backend sent GOAWAY, propagate to client
        nghttp2_submit_goaway(client_session->session, NGHTTP2_FLAG_NONE,
                               nghttp2_session_get_last_proc_stream_id(client_session->session),
                               frame->goaway.error_code, NULL, 0);
        proxy_h2_client_send(client_session);
        break;
    }
    
    return 0;
}
```

### Code: Backend Data Chunk Receive Callback

```c
// File: sockproxy_h2.c, Line ~883
static int proxy_h2_backend_on_data_chunk_recv_callback(nghttp2_session *session,
                                                          uint8_t flags,
                                                          int32_t stream_id,
                                                          const uint8_t *data,
                                                          size_t len,
                                                          void *user_data)
{
    backend_h2_session_t *backend_session = (backend_h2_session_t *)user_data;
    proxy_h2_session_t *client_session = backend_session->client_session;
    
    // Find stream mapping
    stream_mapping_t *mapping = NULL;
    stream_mapping_t *tmp;
    HASH_ITER(hh, backend_session->stream_map, mapping, tmp) {
        if (mapping->backend_stream_id == stream_id) {
            break;
        }
    }
    
    if (!mapping) {
        log_warn("[HTTP/2] Data chunk for unmapped stream %d", stream_id);
        return NGHTTP2_ERR_CALLBACK_FAILURE;
    }
    
    int32_t client_stream_id = mapping->client_stream_id;
    
    // ========================================================================
    // HTTP/2 BACKPRESSURE: Apply watermark-based flow control
    // Pattern mirrors HTTP/1.1 cache system (sockproxy.c)
    // ========================================================================
    
    // 1. Allocate copy of data (will be freed after send)
    uint8_t *data_copy = malloc(len);
    if (!data_copy) {
        log_error("[HTTP/2] Failed to allocate data copy (%zu bytes)", len);
        return NGHTTP2_ERR_CALLBACK_FAILURE;
    }
    memcpy(data_copy, data, len);
    
    // 2. Track total buffered data across all streams (session-level accounting)
    client_session->total_response_buffer_size += len;
    
    // 3. Check HIGH_WATER threshold (50MB for 100 streams)
    if (!client_session->backend_read_paused &&
        client_session->total_response_buffer_size >= H2_SESSION_HIGH_WATER) {
        
        // Apply backpressure: Pause backend reads
        client_session->backend_read_paused = 1;
        
        log_warn("[HTTP/2] Backpressure applied: buffer=%zu MB, streams=%u",
                 client_session->total_response_buffer_size / (1024*1024),
                 client_session->active_stream_count);
        
        // Disable EPOLLIN on backend connection
        notify_add_ent(proxy_struct->ns, backend_session->pfe->fd,
                      NOTI_TYPE_OUT|NOTI_TYPE_HUP, backend_session->pfe);
    }
    
    // 4. Forward data to client using data provider
    data_forward_ctx_t *ctx = malloc(sizeof(data_forward_ctx_t));
    ctx->data = data_copy;
    ctx->len = len;
    ctx->offset = 0;
    ctx->client_session = client_session;         // For backpressure release
    ctx->backend_session = backend_session;       // For nghttp2_session_resume_data()
    ctx->stream_id = client_stream_id;
    
    nghttp2_data_provider prd;
    prd.source.ptr = ctx;
    prd.read_callback = data_forward_read_callback;
    
    // Submit data to client
    nghttp2_submit_data(client_session->session, NGHTTP2_FLAG_NONE,
                        client_stream_id, &prd);
    
    // Trigger send to client
    proxy_h2_client_send(client_session);
    
    return 0;
}
```

### Code: Data Forward Read Callback (Backpressure Release)

```c
// File: sockproxy_h2.c, Line ~613
static ssize_t data_forward_read_callback(nghttp2_session *session, int32_t stream_id,
                                           uint8_t *buf, size_t length, uint32_t *data_flags,
                                           nghttp2_data_source *source, void *user_data)
{
    data_forward_ctx_t *ctx = (data_forward_ctx_t *)source->ptr;
    size_t remaining = ctx->len - ctx->offset;
    size_t to_copy = (remaining < length) ? remaining : length;
    
    if (to_copy > 0) {
        memcpy(buf, ctx->data + ctx->offset, to_copy);
        ctx->offset += to_copy;
    }
    
    if (ctx->offset >= ctx->len) {
        // All data sent, mark END_OF_FRAME
        *data_flags |= NGHTTP2_DATA_FLAG_EOF;
        
        // ====================================================================
        // BACKPRESSURE RELEASE: Decrease buffer size, check LOW_WATER
        // ====================================================================
        
        ctx->client_session->total_response_buffer_size -= ctx->len;
        
        // Check if we can release backpressure
        if (ctx->client_session->backend_read_paused &&
            ctx->client_session->total_response_buffer_size < H2_SESSION_LOW_WATER) {
            
            // Release backpressure: Resume backend reads
            ctx->client_session->backend_read_paused = 0;
            
            log_info("[HTTP/2] Backpressure released: buffer=%zu KB",
                     ctx->client_session->total_response_buffer_size / 1024);
            
            // Re-enable EPOLLIN on backend connection
            notify_add_ent(proxy_struct->ns, ctx->backend_session->pfe->fd,
                          NOTI_TYPE_IN|NOTI_TYPE_OUT|NOTI_TYPE_HUP,
                          ctx->backend_session->pfe);
        }
        
        // Free allocated data
        free(ctx->data);
        free(ctx);
    }
    
    return to_copy;
}
```

## HTTP/2 Backpressure System

### Design Rationale

```
HTTP/1.1:
  • Single stream per connection
  • Cache limits: 12MB HIGH / 4MB LOW
  • Backpressure per connection

HTTP/2:
  • 100 concurrent streams per connection
  • Session limits: 50MB HIGH / 10MB LOW (aggregate)
  • Backpressure per session (not per stream)

Why 50MB/10MB?
  • 100 streams × 500KB avg = 50MB theoretical
  • Prevents OOM on AI/LLM workloads (100MB responses × 100 streams)
  • Same pattern as HTTP/1.1 (scaled for multiplexing)
```

### State Machine

```
[NORMAL]
  total_response_buffer_size < 50MB
  backend_read_paused = 0
  EPOLLIN enabled on backend
       │
       │ Data arrives, total_response_buffer_size >= 50MB
       ▼
[BACKPRESSURE_APPLIED]
  total_response_buffer_size >= 50MB
  backend_read_paused = 1
  EPOLLIN disabled on backend
       │
       │ Client drains data, total_response_buffer_size < 10MB
       ▼
[BACKPRESSURE_RELEASED]
  total_response_buffer_size < 10MB
  backend_read_paused = 0
  EPOLLIN enabled on backend
       │
       └───────────────────────────┘
```

### Memory Accounting

```c
// On data arrival (backend → proxy):
client_session->total_response_buffer_size += len;

// On data transmission (proxy → client):
client_session->total_response_buffer_size -= len;

// Threshold checks:
if (total_response_buffer_size >= H2_SESSION_HIGH_WATER) {
    // Apply backpressure
    backend_read_paused = 1;
    disable_EPOLLIN(backend_fd);
}

if (total_response_buffer_size < H2_SESSION_LOW_WATER) {
    // Release backpressure
    backend_read_paused = 0;
    enable_EPOLLIN(backend_fd);
}
```

## Stream Limits & DoS Protection

### SETTINGS_MAX_CONCURRENT_STREAMS

```c
// File: sockproxy_h2.c, Line ~108
if (session->active_stream_count >= session->max_concurrent_streams) {
    log_warn("[HTTP/2] Max concurrent streams reached (%u), rejecting stream %d",
             session->max_concurrent_streams, stream_id);
    
    // Send RST_STREAM to client (REFUSED_STREAM error)
    nghttp2_submit_rst_stream(session->session, NGHTTP2_FLAG_NONE,
                               stream_id, NGHTTP2_REFUSED_STREAM);
    
    return NULL;
}
```

**Why Enforce Limits?**
- **DoS Protection**: Malicious clients can't open 10,000 streams
- **Memory Bounds**: Each stream consumes ~32KB (headers + body)
- **Fair Sharing**: Prevents single client monopolizing resources

### Per-Stream Data Limits

```c
// File: sockproxy_h2.c, Line ~199
#define MAX_STREAM_DATA_SIZE (16 * 1024 * 1024)  // 16MB per stream

if (new_capacity > MAX_STREAM_DATA_SIZE) {
    log_error("[HTTP/2] Stream %d buffer overflow (requested %zu bytes, max %d)",
              stream->stream_id, new_capacity, MAX_STREAM_DATA_SIZE);
    
    // Send RST_STREAM (INTERNAL_ERROR)
    nghttp2_submit_rst_stream(session->session, NGHTTP2_FLAG_NONE,
                               stream->stream_id, NGHTTP2_INTERNAL_ERROR);
    
    return -1;
}
```

**Why 16MB Per Stream?**
- **AI/LLM Payloads**: Prompts + responses can be 10MB+
- **Reasonable Upper Bound**: Prevents single stream exhausting memory
- **Matches Cache Limit**: Same as HTTP/1.1 max cache (16MB)

## gRPC Support (Protocol Transparency)

### Why gRPC Requires Special Handling

```
gRPC Requirements:
1. HTTP/2 mandatory (no HTTP/1.1 support)
2. Content-Type: application/grpc (not application/json)
3. Custom headers (grpc-status, grpc-message, grpc-encoding)
4. Trailers (headers sent after body)
5. Strict header preservation (no modification)

Sockproxy Strategy:
• Store ALL headers (request + response)
• Forward headers verbatim (no injection/rewrite)
• Preserve trailer headers
• Maintain stream multiplexing
```

### Generic Header Storage

```c
// File: sockproxy_h2.c, Line ~350
// Allocate header storage if needed
if (!stream->request_headers) {
    stream->request_headers_capacity = 16;  // Initial capacity
    stream->request_headers = calloc(16, sizeof(nghttp2_nv));
    stream->request_headers_count = 0;
}

// Store header (copy name and value since nghttp2 may reuse buffers)
nghttp2_nv *nv = &stream->request_headers[stream->request_headers_count];

nv->name = malloc(namelen);
memcpy(nv->name, name, namelen);
nv->namelen = namelen;

nv->value = malloc(valuelen);
memcpy(nv->value, value, valuelen);
nv->valuelen = valuelen;

nv->flags = NGHTTP2_NV_FLAG_NONE;
stream->request_headers_count++;
```

**Pattern Used Everywhere**:
- Request headers: Stored in `proxy_h2_stream_t->request_headers`
- Response headers: Stored in `stream_mapping_t->response_headers`
- Forwarding: Use stored headers with `nghttp2_submit_request()` / `nghttp2_submit_response()`

### Example gRPC Request/Response

```
Client gRPC Request:
  :method: POST
  :path: /grpc.example.Service/Method
  :authority: backend.example.com
  content-type: application/grpc
  grpc-encoding: gzip
  user-agent: grpc-go/1.50.0

Proxy Forwarding:
  • ALL headers forwarded verbatim
  • No X-Forwarded-* injection (would break gRPC)
  • content-type preserved (application/grpc)
  
Backend gRPC Response:
  :status: 200
  content-type: application/grpc
  grpc-encoding: gzip
  grpc-status: 0
  grpc-message: OK

Proxy Forwarding:
  • ALL headers forwarded verbatim
  • grpc-status/grpc-message preserved
  • Client receives exact backend response ✅
```

## Debugging HTTP/2 Issues

### Enable Verbose Logging

```c
// File: sockproxy_h2.c, Line ~1 (add at top)
#define HAVE_PROXY_EXTRA_DEBUG

// Enables detailed logs:
// - Stream creation/destruction
// - Frame send/receive
// - Header parsing
// - Backpressure state changes
```

### Common Log Messages

```
[HTTP/2] Session created: fd=X, mode=server
→ New HTTP/2 session initialized

[HTTP/2] Stream created: stream_id=1, active_count=5
→ New stream (request) received

[HTTP/2] Backpressure applied: buffer=52 MB, streams=100
→ HIGH_WATER reached, backend reads paused

[HTTP/2] Backpressure released: buffer=8 KB
→ LOW_WATER reached, backend reads resumed

[HTTP/2] GOAWAY received: last_stream=123, error=0x0
→ Backend gracefully closing connection

[HTTP/2] Frame for unmapped stream 5
→ Bug: Stream mapping missing (backend → client)

[HTTP/2] nghttp2_submit_request failed: Stream closed
→ Tried to send on closed stream (timing issue)
```

### Common Issues

#### 1. "ERR_HTTP2_PROTOCOL_ERROR" in Browser

**Symptom**: Chrome/Firefox shows HTTP/2 protocol error.

**Causes**:
- Invalid headers (e.g., uppercase header names)
- Missing mandatory pseudo-headers (:method, :path, :authority)
- Stream ID collision (proxy reuses stream IDs)
- SETTINGS frame not sent

**Fix**:
- Ensure `nghttp2_submit_settings()` called after session creation
- Validate all header names are lowercase
- Use backend-assigned stream IDs (don't reuse client stream IDs)

#### 2. "Stream Closed" Errors

**Symptom**: nghttp2 returns "Stream closed" error when submitting data.

**Causes**:
- Client closed stream (RST_STREAM or END_STREAM)
- Timeout (stream idle too long)
- Response sent before request complete

**Fix**:
- Check `stream->state` before submitting data
- Handle `NGHTTP2_ERR_STREAM_CLOSED` gracefully (cleanup, don't crash)

#### 3. Memory Leak (Growing RSS)

**Symptom**: Proxy memory grows unbounded under load.

**Causes**:
- Stream objects not freed (missing `destroy_stream()` call)
- Header storage not freed (request_headers, response_headers)
- data_copy allocations not freed (backpressure system)

**Fix**:
- Call `destroy_stream()` in `on_stream_close_callback`
- Free all dynamically allocated headers (name, value pointers)
- Ensure `data_forward_read_callback` frees `ctx->data` after EOF

#### 4. Backpressure Not Working (OOM)

**Symptom**: Proxy crashes with OOM despite backpressure.

**Causes**:
- `total_response_buffer_size` not decremented after send
- EPOLLIN not disabled on backend FD
- HIGH_WATER threshold too high

**Fix**:
- Ensure `total_response_buffer_size -= len` in `data_forward_read_callback`
- Verify `notify_add_ent()` removes NOTI_TYPE_IN flag
- Lower H2_SESSION_HIGH_WATER if needed (default 50MB)

## Performance Tuning

### Recommended nghttp2 Settings

```c
nghttp2_settings_entry iv[] = {
    // Max concurrent streams per connection
    {NGHTTP2_SETTINGS_MAX_CONCURRENT_STREAMS, 100},
    
    // Initial window size (flow control)
    {NGHTTP2_SETTINGS_INITIAL_WINDOW_SIZE, 65535},
    
    // Max frame size (16KB default, can increase to 16MB)
    {NGHTTP2_SETTINGS_MAX_FRAME_SIZE, 16384},
    
    // Header table size (HPACK compression)
    {NGHTTP2_SETTINGS_HEADER_TABLE_SIZE, 4096}
};

nghttp2_submit_settings(session, NGHTTP2_FLAG_NONE, iv, 4);
```

### Tuning for AI/LLM Workloads

```c
// Increase window sizes for large responses
nghttp2_settings_entry iv[] = {
    {NGHTTP2_SETTINGS_INITIAL_WINDOW_SIZE, 1048576},  // 1MB
    {NGHTTP2_SETTINGS_MAX_FRAME_SIZE, 262144}         // 256KB
};

// Increase backpressure thresholds
#define H2_SESSION_HIGH_WATER (100 * 1024 * 1024)  // 100MB
#define H2_SESSION_LOW_WATER  (25 * 1024 * 1024)   // 25MB
```

### Benchmarking Tips

```bash
# Test HTTP/2 performance with h2load
h2load -n 10000 -c 100 -m 10 https://loxilb-ip:443/api/test

# Options:
# -n: Total requests
# -c: Concurrent clients
# -m: Max concurrent streams per client
```

## Future Improvements

### Planned Features
1. **HTTP/2 Server Push**: Proactive resource delivery
2. **Stream Prioritization**: Weighted fair queuing
3. **Dynamic SETTINGS**: Adjust based on load
4. **Trailer Support**: Complete gRPC compatibility
5. **QUIC/HTTP/3**: Next-generation multiplexing

### Known Limitations
1. **No HTTP/2 Cleartext**: Requires TLS (h2c not supported)
2. **No Server Push**: Not implemented (rarely used)
3. **Limited Priority**: Stream dependencies not enforced
4. **Fixed Settings**: Cannot adjust SETTINGS dynamically

---

**Document Version**: 1.0  
**Last Updated**: 2025-12-13  
**Target Audience**: Junior developers learning HTTP/2 internals

## Next Steps

Continue with:
- **[kTLS Offload System](./04_KTLS_OFFLOAD.md)** - Kernel TLS optimization
- **[Backpressure Deep Dive](./05_BACKPRESSURE_CACHE.md)** - The three critical bugs
