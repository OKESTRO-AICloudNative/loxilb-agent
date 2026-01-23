# HTTP/2 Module (sockproxy_h2.c)

## Purpose

Complete HTTP/2 proxy implementation using the nghttp2 library. Provides dual-mode operation:

1. **HTTP/2 → HTTP/1.1 Proxy** (default mode) - Terminates HTTP/2, forwards HTTP/1.1
2. **HTTP/2 → HTTP/2 Transit** (with `h2_transit_mode` flag) - End-to-end HTTP/2 proxying

## Features

- ✅ **Stream Multiplexing** - Multiple requests over single connection
- ✅ **Flow Control** - Per-stream and connection-level backpressure
- ✅ **Server Push** - Proactive resource delivery
- ✅ **ALPN Negotiation** - Automatic protocol selection via TLS ALPN
- ✅ **Plaintext HTTP/2** - Prior knowledge mode (no TLS)
- ✅ **LLM-aware Routing** - Prefix-based load balancing for AI workloads

## Architecture

```
┌──────────────────────────────────────────────────────────────┐
│  Client (HTTP/2)                                             │
└────────────────┬─────────────────────────────────────────────┘
                 │ h2 frames
                 ↓
┌──────────────────────────────────────────────────────────────┐
│  sockproxy_h2.c (HTTP/2 Termination)                         │
│  ┌────────────────────────────────────────────────────────┐  │
│  │  proxy_setup_h2_session()                              │  │
│  │  ├─ nghttp2_session_server_new()                       │  │
│  │  ├─ Register callbacks                                 │  │
│  │  └─ Initialize stream tracking                         │  │
│  └────────────────────────────────────────────────────────┘  │
│  ┌────────────────────────────────────────────────────────┐  │
│  │  proxy_h2_handle_client_data()                         │  │
│  │  ├─ nghttp2_session_mem_recv()                         │  │
│  │  ├─ on_frame_recv_callback()   ← Process HEADERS      │  │
│  │  ├─ on_data_chunk_recv()        ← Process DATA        │  │
│  │  └─ on_stream_close_callback()  ← Cleanup             │  │
│  └────────────────────────────────────────────────────────┘  │
└────────────────┬─────────────────────────────────────────────┘
                 │ Mode-dependent
                 ↓
      ┌──────────┴──────────┐
      │                     │
      ↓ Default Mode        ↓ Transit Mode
┌─────────────────┐   ┌─────────────────┐
│  HTTP/1.1       │   │  HTTP/2         │
│  (plain text)   │   │  (h2 frames)    │
└────────┬────────┘   └────────┬────────┘
         │                     │
         ↓                     ↓
    Backend (HTTP/1.1)    Backend (HTTP/2)
```

## Key Functions

### Session Management

#### `proxy_setup_h2_session(proxy_fd_ent_t *pfe, int is_client)`

Initializes nghttp2 session for client or server side.

**Parameters:**
- `pfe`: Proxy file descriptor entry
- `is_client`: 1 for client-side session, 0 for server-side

**Responsibilities:**
- Allocate `proxy_h2_session_t` structure
- Register nghttp2 callbacks
- Send initial settings frame
- Initialize stream tracking hash table

**Returns:** 0 on success, -1 on failure

#### `proxy_check_and_setup_h2(proxy_fd_ent_t *pfe)`

Detects HTTP/2 and initializes session if needed.

**Detection Methods:**
1. **TLS ALPN**: Check `SSL_get0_alpn_selected()` for "h2"
2. **Prior Knowledge**: Detect plaintext preface "PRI * HTTP/2.0\r\n\r\nSM\r\n\r\n"

#### `proxy_h2_cleanup_session(proxy_fd_ent_t *pfe)`

Destroys HTTP/2 session and frees resources.

**Cleanup Steps:**
- Delete all active streams
- Free stream hash table
- Call `nghttp2_session_del()`
- Clear session pointer

### Data Handling

#### `proxy_h2_handle_client_data(proxy_fd_ent_t *pfe)`

Processes HTTP/2 frames from client.

**Flow:**
```c
1. Read data into pfe->rcvbuf
2. Call nghttp2_session_mem_recv()
3. Triggers callbacks:
   - on_frame_recv_callback (HEADERS, DATA, RST_STREAM)
   - on_data_chunk_recv_callback (request body)
   - on_stream_close_callback (end of stream)
4. Send responses via nghttp2_session_send()
```

#### `proxy_h2_handle_backend_data(proxy_fd_ent_t *pfe)`

Processes HTTP/2 frames from backend (transit mode only).

**Transit Mode Flow:**
```
Backend HTTP/2 → nghttp2_session_mem_recv() → Forward to client stream
```

#### `proxy_h2_forward_to_backend(proxy_fd_ent_t *pfe, proxy_h2_stream_t *stream)`

Forwards HTTP/2 request to HTTP/1.1 backend (default mode).

**Conversion:**
- HEADERS frame → HTTP/1.1 request line + headers
- DATA frames → Raw body (chunked or content-length)
- END_STREAM flag → Close body

### nghttp2 Callbacks

#### `proxy_h2_on_frame_recv_callback()`

Called when a complete HTTP/2 frame is received.

**Handled Frames:**
- `HEADERS`: Parse request method, path, headers
- `DATA`: Accumulate request body
- `RST_STREAM`: Abort stream
- `SETTINGS`: Update connection parameters

#### `proxy_h2_on_stream_close_callback()`

Called when stream reaches END_STREAM state.

**Responsibilities:**
- Free stream resources
- Remove from hash table
- Close backend connection (if exclusive)

#### `proxy_h2_on_header_callback()`

Called for each HTTP/2 pseudo-header and header field.

**Special Handling:**
- `:method` → HTTP verb (GET, POST, etc.)
- `:path` → URL path (for routing)
- `:authority` → Host header
- Custom headers → Pass through to backend

#### `proxy_h2_on_data_chunk_recv_callback()`

Called for each DATA frame chunk.

**Buffering Strategy:**
- Small chunks (<8KB): Buffer and batch
- Large chunks (>8KB): Forward immediately
- Backpressure: Pause stream if backend cache full

### Backend Session Management (Transit Mode)

#### `proxy_h2_get_backend_session(proxy_h2_session_t *client_session, const char *backend_host)`

Retrieves or creates HTTP/2 session to backend server.

**Connection Pooling:**
- Reuse existing connections to same backend
- Multiplexes multiple streams over single TCP connection
- Lazy initialization (create on first use)

#### `proxy_h2_backend_session_destroy(backend_h2_session_t *backend)`

Destroys backend HTTP/2 session.

**Cleanup:**
- Close all streams
- Send GOAWAY frame
- Free nghttp2 session

#### `proxy_h2_client_send(proxy_h2_session_t *client_session)`

Flushes pending frames to client.

**When Called:**
- After processing request (send response)
- After receiving backend data (transit mode)
- On stream close (send RST_STREAM)

### Header Utilities

#### `proxy_h2_get_header(proxy_h2_stream_t *stream, const char *name, char *value, size_t value_len)`

Retrieves HTTP/2 header by name from stream.

**Common Headers:**
- `:method` - HTTP method
- `:path` - Request path
- `:authority` - Host
- `content-type` - MIME type
- `x-conversation-id` - LLM conversation tracking

**Returns:** 0 if found, -1 if not found

## LLM Support

### Prefix-Based Routing

The HTTP/2 module integrates with LLM prefix extraction for GPU-aware load balancing:

```c
// Extract prefix from JSON body
if (extract_llm_prefix(body, body_len, &stream->prefix_key) == 0) {
  // Compute hash for consistent hashing
  uint64_t hash = compute_prefix_hash(&stream->prefix_key);
  
  // Route to GPU with matching cache
  select_backend_by_prefix(hash, &stream->selected_backend);
}
```

### Conversation Tracking

Auto-generates conversation IDs for stateful LLM interactions:

```c
if (!stream->has_conv_id && stream->prefix_key.valid) {
  snprintf(stream->conversation_id, sizeof(stream->conversation_id),
           "auto-%016lx", prefix_hash);
  stream->has_conv_id = 1;
}
```

### GPU-Aware Load Balancing

- **CHWBL (Consistent Hash with Bounded Loads)**: Routes similar prompts to same GPU
- **Prefix Caching**: Maximizes GPU cache hit rate
- **Conversation Affinity**: Keeps multi-turn conversations on same backend

## Performance Considerations

### Memory Pooling

Streams are allocated from a pre-allocated pool to avoid malloc() overhead:

```c
#define STREAM_POOL_SIZE 1024
static proxy_h2_stream_t stream_pool[STREAM_POOL_SIZE];
```

### Zero-Copy Forwarding

DATA frames are forwarded without intermediate buffering when possible:

```c
// Direct forward to backend without copy
ssize_t n = proxy_sock_write(backend_pfe, data, len);
```

### Flow Control Tuning

```c
// Initial window size (per-stream)
#define H2_INITIAL_WINDOW_SIZE (64 * 1024)  // 64 KB

// Connection window size
#define H2_CONNECTION_WINDOW_SIZE (1 * 1024 * 1024)  // 1 MB
```

## Debugging

### Enable HTTP/2 Debug Logging

```c
#define HAVE_H2_DEBUG 1
```

### nghttp2 Verbose Mode

```c
nghttp2_session_callbacks_set_error_callback2(callbacks, on_error_callback);
```

### Inspect Frames

```bash
# Use nghttp to test
nghttp -v https://localhost:8443/

# tcpdump with h2 dissector
tcpdump -i any -s 0 -X 'tcp port 443'
```

### Common Issues

1. **"Stream ID mismatch" error**
   - Cause: Client reused stream ID
   - Fix: Check `on_stream_close_callback()` properly frees streams

2. **Flow control deadlock**
   - Cause: Window exhausted without WINDOW_UPDATE
   - Fix: Verify backpressure logic sends updates

3. **GOAWAY with PROTOCOL_ERROR**
   - Cause: Invalid frame sequence
   - Fix: Check frame ordering in callbacks

## Integration Points

### Called From
- `sockproxy.c:proxy_notifier()` - Line ~5380 (client data path)
- `sockproxy.c:proxy_notifier()` - Line ~5605 (backend data path)

### Calls To
- `nghttp2` library: All `nghttp2_*()` functions
- `sockproxy.c:setup_proxy_path()` - Backend selection
- `sockproxy.c:proxy_multiplexor()` - Default mode forwarding

## Configuration

### Enable Transit Mode

```c
pfe->h2_session->h2_transit_mode = 1;
```

### Disable Server Push

```c
nghttp2_submit_settings(session, NGHTTP2_FLAG_NONE,
                        (nghttp2_settings_entry[]){
                          {NGHTTP2_SETTINGS_ENABLE_PUSH, 0}
                        }, 1);
```

## Future Enhancements

- [ ] HTTP/2 connection coalescing (Q1 2026)
- [ ] QUIC/HTTP/3 support (Q3 2026)
- [ ] Dynamic table size negotiation (Q2 2026)
- [ ] Priority-based scheduling (Q4 2026)

## References

- nghttp2 documentation: https://nghttp2.org/documentation/
- HTTP/2 RFC 7540: https://datatracker.ietf.org/doc/html/rfc7540
- ALPN RFC 7301: https://datatracker.ietf.org/doc/html/rfc7301

---

**Last Updated:** December 2025  
**Module Size:** 2,118 lines  
**Status:** ✅ Production-ready
