# LoxiLB Sockproxy - Connection Flow & State Machine

## Purpose of This Document

This document provides detailed flow diagrams and state machine explanations for proxy connections. You'll learn how connections are established, how data flows through the system, and how the cache/backpressure mechanism maintains stability under load.

## Connection Types

Sockproxy manages two types of file descriptors:

1. **Client Connections** (`type = NOTI_TYPE_CLIENT`)
   - Initiated by external clients (browsers, apps, etc.)
   - Receives client requests
   - Sends backend responses

2. **Backend Connections** (`type = NOTI_TYPE_ENDPOINT`)
   - Initiated by sockproxy to backend servers
   - Sends client requests
   - Receives backend responses

Each connection has a `proxy_fd_ent_t` context and they are linked via `peer` pointers.

## Connection Lifecycle States

```
┌─────────────────────────────────────────────────────────────────┐
│                    CONNECTION STATE MACHINE                     │
└─────────────────────────────────────────────────────────────────┘

    [UNINITIALIZED]
         │
         │ accept() / connect()
         ▼
    [CONNECTED] ────────────┐
         │                  │
         │ SSL handshake    │ Plain HTTP
         ▼                  │
    [SSL_HANDSHAKE]        │
         │                  │
         │ success          │
         ▼                  │
    [ESTABLISHED] ◄─────────┘
         │
         │ ALPN negotiation (if HTTPS)
         ├─────────────┬──────────────┐
         │             │              │
         ▼             ▼              ▼
    [HTTP/1.1]    [HTTP/2]      [WEBSOCKET]
         │             │              │
         │             │              │
         │ Data flowing...            │
         │ ┌────────────────────┐    │
         │ │ Cache & Backpressure│   │
         │ └────────────────────┘    │
         │             │              │
         ▼             ▼              ▼
    [DRAINING] ◄──────┴──────────────┘
         │
         │ FIN/RST/Timeout
         ▼
    [CLOSED]
         │
         │ cleanup
         ▼
    [FREED]
```

## Phase 1: Connection Establishment

### Client Connection (Inbound)

```c
// File: sockproxy.c, Line ~1900
// Function: proxy_sock_init()

static int proxy_sock_init(uint32_t IP, uint16_t port, uint8_t protocol)
{
    // 1. Create listening socket
    int listen_fd = socket(AF_INET, SOCK_STREAM, 0);
    
    // 2. Set socket options
    setsockopt(listen_fd, SOL_SOCKET, SO_REUSEADDR, ...);
    setsockopt(listen_fd, SOL_SOCKET, SO_REUSEPORT, ...);
    
    // 3. Bind to IP:port
    bind(listen_fd, (struct sockaddr *)&addr, sizeof(addr));
    
    // 4. Listen for connections
    listen(listen_fd, 1024);  // Backlog = 1024
    
    // 5. Register with event loop
    notify_add_ent(proxy_struct->ns, listen_fd, NOTI_TYPE_LISTEN, NULL);
    
    return listen_fd;
}
```

**Event Flow**:
```
1. Client initiates TCP connection
2. Kernel completes 3-way handshake
3. EPOLLIN event on listen_fd
4. Event handler calls accept()
5. New client_fd created
6. Set client_fd to non-blocking mode
7. Allocate proxy_fd_ent_t context
8. Register client_fd with EPOLLIN
```

### SSL/TLS Handshake (If HTTPS)

```c
// File: sockproxy.c, Line ~1436
// Function: proxy_ssl_connect()

static int proxy_ssl_connect(int fd, void *ssl)
{
    SSL_set_fd((SSL *)ssl, fd);
    SSL_set_accept_state((SSL *)ssl);  // Server mode
    
    while (1) {
        int ret = SSL_do_handshake((SSL *)ssl);
        
        if (ret == 1) {
            // Handshake complete
            return 0;
        }
        
        int err = SSL_get_error((SSL *)ssl, ret);
        
        if (err == SSL_ERROR_WANT_READ) {
            // Need more data, register EPOLLIN
            return -EAGAIN;
        } else if (err == SSL_ERROR_WANT_WRITE) {
            // Need to send data, register EPOLLOUT
            return -EAGAIN;
        } else {
            // Fatal error
            log_error("SSL handshake failed: err=%d", err);
            return -1;
        }
    }
}
```

**ALPN Negotiation** (Determines HTTP/1.1 vs HTTP/2):
```c
// File: sockproxy.c, Line ~2006
// Callback: alpn_select_callback()

static int alpn_select_callback(SSL *ssl,
                                 const unsigned char **out,
                                 unsigned char *outlen,
                                 const unsigned char *in,
                                 unsigned int inlen,
                                 void *arg)
{
    // Client advertises: "h2", "http/1.1"
    // Server selects based on priority:
    
    if (has_h2_support && client_advertises_h2) {
        *out = "h2";
        *outlen = 2;
        return SSL_TLSEXT_ERR_OK;
    }
    
    // Fallback to HTTP/1.1
    *out = "http/1.1";
    *outlen = 8;
    return SSL_TLSEXT_ERR_OK;
}
```

### Backend Connection (Outbound)

```c
// File: sockproxy.c, Line ~1504
// Function: proxy_setup_ep_connect()

int proxy_setup_ep_connect(uint32_t epip, uint16_t epport, uint8_t protocol,
                            void *ssl_ctx, void **ssl)
{
    // 1. Create socket
    int backend_fd = socket(AF_INET, SOCK_STREAM, 0);
    
    // 2. Set non-blocking
    fcntl(backend_fd, F_SETFL, O_NONBLOCK);
    
    // 3. Set TCP_NODELAY (disable Nagle)
    int flag = 1;
    setsockopt(backend_fd, IPPROTO_TCP, TCP_NODELAY, &flag, sizeof(flag));
    
    // 4. Connect to backend (non-blocking)
    struct sockaddr_in backend_addr;
    backend_addr.sin_family = AF_INET;
    backend_addr.sin_addr.s_addr = epip;
    backend_addr.sin_port = htons(epport);
    
    int ret = connect(backend_fd, (struct sockaddr *)&backend_addr,
                      sizeof(backend_addr));
    
    if (ret < 0 && errno != EINPROGRESS) {
        close(backend_fd);
        return -1;
    }
    
    // 5. If backend requires SSL, initiate handshake
    if (ssl_ctx) {
        *ssl = SSL_new((SSL_CTX *)ssl_ctx);
        SSL_set_fd((SSL *)*ssl, backend_fd);
        SSL_set_connect_state((SSL *)*ssl);  // Client mode
        
        // SSL handshake will complete asynchronously
    }
    
    return backend_fd;
}
```

## Phase 2: Data Forwarding (HTTP/1.1 Mode)

### Read Path: Client → Proxy

```
┌──────────────────────────────────────────────────────────────────┐
│                    CLIENT → PROXY READ PATH                      │
└──────────────────────────────────────────────────────────────────┘

1. EPOLLIN event on client_fd
   │
   ▼
2. Event handler acquires CONNECTION_LOCK
   │
   ▼
3. Read data from socket:
   │
   ├─ If plain HTTP: recv(client_fd, buf, len, 0)
   │
   └─ If HTTPS: SSL_read(ssl, buf, len)
   │
   ▼
4. Parse HTTP headers (first request only):
   │
   ├─ Host header extraction
   ├─ Path extraction
   ├─ Content-Length / Transfer-Encoding detection
   └─ x-conversation-id (sticky session)
   │
   ▼
5. Backend selection (if not yet connected):
   │
   ├─ Call proxy_select_ep()
   ├─ Algorithm: Round Robin, CHWBL, GPU-Aware, etc.
   ├─ Health checks: Circuit breaker, inactive flag
   └─ Connect to selected backend
   │
   ▼
6. Forward data to backend:
   │
   ├─ Call proxy_try_epxmit(backend_pfe, buf, len)
   │   │
   │   ├─ Try direct send: send() or SSL_write()
   │   │
   │   ├─ If success: Done! ✅
   │   │
   │   └─ If EAGAIN/WANT_WRITE:
   │       │
   │       ├─ Add data to cache queue
   │       ├─ Enable EPOLLOUT on backend_fd
   │       └─ Apply backpressure (pause client EPOLLIN)
   │
   └─ Release CONNECTION_LOCK
```

### Code Reference: proxy_try_epxmit()

```c
// File: sockproxy.c, Line ~1023
static int proxy_try_epxmit(proxy_fd_ent_t *ent, void *msg, size_t len, int sel)
{
    PROXY_ENT_LOCK(ent);
    
    // Check if cache has data OR drain in progress
    if (ent->cache_head != NULL || ent->cache_draining) {
        // Add to cache (maintain ordering)
        if (proxy_add_xmitcache(ent, msg, len) < 0) {
            PROXY_ENT_UNLOCK(ent);
            return -1;
        }
        
        // CRITICAL: Immediately try to drain cache
        proxy_xmit_cache(ent);
        
        PROXY_ENT_UNLOCK(ent);
        return 0;
    }
    
    // Cache empty - try direct send
    ssize_t n;
    
    if (ent->ssl) {
        // HTTPS: Use SSL_write()
        n = SSL_write((SSL *)ent->ssl, msg, len);
        
        if (n > 0) {
            // Success! ✅
            pfe_ent_accouting(ent, n, 1);  // Update stats
            PROXY_ENT_UNLOCK(ent);
            return 0;
        }
        
        int err = SSL_get_error((SSL *)ent->ssl, n);
        
        if (err == SSL_ERROR_WANT_WRITE || err == SSL_ERROR_WANT_READ) {
            // Temporary blocking - add to cache
            if (proxy_add_xmitcache(ent, msg, len) < 0) {
                PROXY_ENT_UNLOCK(ent);
                return -1;
            }
            
            // CRITICAL: Immediately try to drain cache
            proxy_xmit_cache(ent);
            
            // Enable EPOLLOUT for when socket is writable
            notify_add_ent(proxy_struct->ns, ent->fd,
                          NOTI_TYPE_IN|NOTI_TYPE_OUT|NOTI_TYPE_HUP, ent);
            
            PROXY_ENT_UNLOCK(ent);
            return 0;
        }
        
        // Fatal SSL error
        log_error("SSL_write failed: err=%d", err);
        PROXY_ENT_UNLOCK(ent);
        return -1;
        
    } else {
        // Plain HTTP: Use send()
        n = send(ent->fd, msg, len, MSG_DONTWAIT | MSG_NOSIGNAL);
        
        if (n > 0) {
            // Success! ✅
            pfe_ent_accouting(ent, n, 1);
            PROXY_ENT_UNLOCK(ent);
            return 0;
        }
        
        if (errno == EAGAIN || errno == EWOULDBLOCK) {
            // Socket buffer full - add to cache
            if (proxy_add_xmitcache(ent, msg, len) < 0) {
                PROXY_ENT_UNLOCK(ent);
                return -1;
            }
            
            // CRITICAL: Immediately try to drain cache
            proxy_xmit_cache(ent);
            
            // Enable EPOLLOUT
            notify_add_ent(proxy_struct->ns, ent->fd,
                          NOTI_TYPE_IN|NOTI_TYPE_OUT|NOTI_TYPE_HUP, ent);
            
            PROXY_ENT_UNLOCK(ent);
            return 0;
        }
        
        // Fatal error
        log_error("send() failed: errno=%d", errno);
        PROXY_ENT_UNLOCK(ent);
        return -1;
    }
}
```

### Write Path: Cache Drain (EPOLLOUT Event)

```
┌──────────────────────────────────────────────────────────────────┐
│                      CACHE DRAIN FLOW                            │
└──────────────────────────────────────────────────────────────────┘

1. EPOLLOUT event fires (socket writable)
   │
   ▼
2. Event handler acquires CONNECTION_LOCK
   │
   ▼
3. Call proxy_xmit_cache(ent)
   │
   ▼
4. Set cache_draining = 1 (prevent races)
   │
   ▼
5. While (cache_head != NULL):
   │
   ├─ Acquire CACHE_LOCK
   ├─ Get head entry
   ├─ Release CACHE_LOCK (minimize lock time)
   │
   ├─ Try to send data:
   │  │
   │  ├─ If SSL: SSL_write(ssl, data + off, remaining)
   │  └─ If plain: send(fd, data + off, remaining, MSG_NOSIGNAL)
   │
   ├─ Handle result:
   │  │
   │  ├─ If n > 0 (partial or full send):
   │  │  │
   │  │  ├─ Update offset: cache->off += n
   │  │  ├─ Update stats: cache_total_size -= n
   │  │  │
   │  │  └─ If offset == len (entry complete):
   │  │     │
   │  │     ├─ Acquire CACHE_LOCK
   │  │     ├─ Remove entry from queue
   │  │     ├─ Free memory
   │  │     ├─ Decrement cache_count
   │  │     └─ Release CACHE_LOCK
   │  │
   │  ├─ If EAGAIN / WANT_WRITE (temporary block):
   │  │  │
   │  │  ├─ Keep EPOLLOUT enabled
   │  │  ├─ cache_draining stays 1 (CRITICAL!)
   │  │  └─ Return -1 (retry later)
   │  │
   │  └─ If fatal error:
   │     │
   │     ├─ Set cache_draining = 0
   │     └─ Close connection
   │
   └─ Continue to next entry
   │
   ▼
6. All entries drained successfully
   │
   ├─ Set cache_draining = 0
   ├─ Disable EPOLLOUT (no longer needed)
   └─ Check and release backpressure
   │
   ▼
7. Release CONNECTION_LOCK
```

### Code Reference: proxy_xmit_cache()

```c
// File: sockproxy.c, Line ~499
static int proxy_xmit_cache(proxy_fd_ent_t *ent)
{
    // Connection lock MUST be held by caller!
    
    if (!ent->cache_head) {
        // Cache empty - nothing to do
        ent->cache_draining = 0;
        return 0;
    }
    
    // Mark draining in progress (prevents races)
    ent->cache_draining = 1;
    
    while (1) {
        // Get head entry (short lock)
        PROXY_ENT_CLOCK(ent);
        proxy_cache_t *cache = ent->cache_head;
        PROXY_ENT_CUNLOCK(ent);
        
        if (!cache) {
            // Queue drained completely ✅
            break;
        }
        
        // Calculate remaining bytes
        size_t remaining = cache->len - cache->off;
        uint8_t *data = (uint8_t *)cache->cache + cache->off;
        
        ssize_t n;
        
        if (ent->ssl) {
            // HTTPS: SSL_write()
            n = SSL_write((SSL *)ent->ssl, data, remaining);
            
            if (n > 0) {
                // Update offset and stats
                cache->off += n;
                ent->cache_total_size -= n;
                pfe_ent_accouting(ent, n, 1);
                
                if (cache->off >= cache->len) {
                    // Entry complete - remove from queue
                    PROXY_ENT_CLOCK(ent);
                    ent->cache_head = cache->next;
                    if (!ent->cache_head) {
                        ent->cache_tail = NULL;
                    }
                    ent->cache_count--;
                    PROXY_ENT_CUNLOCK(ent);
                    
                    free(cache);
                }
                
                // Continue to next entry
                continue;
            }
            
            int err = SSL_get_error((SSL *)ent->ssl, n);
            
            if (err == SSL_ERROR_WANT_WRITE || err == SSL_ERROR_WANT_READ) {
                // Temporary blocking - keep EPOLLOUT, retry later
                // CRITICAL: DON'T set cache_draining = 0 here!
                return -1;
            }
            
            // Fatal error
            log_error("SSL_write failed during drain: err=%d", err);
            ent->cache_draining = 0;
            return -1;
            
        } else {
            // Plain HTTP: send()
            n = send(ent->fd, data, remaining, MSG_DONTWAIT | MSG_NOSIGNAL);
            
            if (n > 0) {
                // Same logic as SSL path above
                cache->off += n;
                ent->cache_total_size -= n;
                pfe_ent_accouting(ent, n, 1);
                
                if (cache->off >= cache->len) {
                    PROXY_ENT_CLOCK(ent);
                    ent->cache_head = cache->next;
                    if (!ent->cache_head) {
                        ent->cache_tail = NULL;
                    }
                    ent->cache_count--;
                    PROXY_ENT_CUNLOCK(ent);
                    
                    free(cache);
                }
                
                continue;
            }
            
            if (errno == EAGAIN || errno == EWOULDBLOCK) {
                // Temporary blocking
                return -1;
            }
            
            // Fatal error
            log_error("send() failed during drain: errno=%d", errno);
            ent->cache_draining = 0;
            return -1;
        }
    }
    
    // All entries drained successfully ✅
    ent->cache_draining = 0;
    
    // Disable EPOLLOUT (no longer needed)
    notify_add_ent(proxy_struct->ns, ent->fd,
                  NOTI_TYPE_IN|NOTI_TYPE_HUP, ent);
    
    // Check if we can release backpressure
    proxy_check_release_backpressure(ent);
    
    return 0;
}
```

## Phase 3: Backpressure State Machine

### State Diagram

```
┌─────────────────────────────────────────────────────────────────┐
│               BACKPRESSURE STATE MACHINE                        │
└─────────────────────────────────────────────────────────────────┘

                    [NORMAL]
                     cache_backpressure = 0
                     read_paused = 0
                     EPOLLIN enabled
                        │
                        │ cache_total_size > HIGH_WATER
                        ▼
                 [BACKPRESSURE_APPLIED]
                     cache_backpressure = 1
                     read_paused = 1
                     EPOLLIN disabled
                        │
                        │ cache_total_size < LOW_WATER
                        ▼
                 [BACKPRESSURE_RELEASED]
                     cache_backpressure = 0
                     read_paused = 0
                     EPOLLIN enabled
                        │
                        └──────────────────────────┘
```

### Applying Backpressure

```c
// File: sockproxy.c, Line ~289
static int proxy_add_xmitcache(proxy_fd_ent_t *ent, uint8_t *cache, size_t len)
{
    // Check if we're approaching memory limits
    if (ent->cache_total_size >= PROXY_MAX_CACHE_SIZE) {
        log_error("Cache full (16MB limit), cannot add more data");
        return -1;
    }
    
    // Allocate new cache entry
    proxy_cache_t *new_cache = malloc(sizeof(proxy_cache_t) + len);
    if (!new_cache) {
        log_error("Failed to allocate cache entry");
        return -1;
    }
    
    // Initialize entry
    new_cache->cache = new_cache->data;
    new_cache->off = 0;
    new_cache->len = len;
    new_cache->next = NULL;
    memcpy(new_cache->data, cache, len);
    
    // Add to tail (FIFO ordering)
    PROXY_ENT_CLOCK(ent);
    if (ent->cache_tail) {
        ent->cache_tail->next = new_cache;
    } else {
        ent->cache_head = new_cache;
    }
    ent->cache_tail = new_cache;
    ent->cache_count++;
    ent->cache_total_size += len;
    PROXY_ENT_CUNLOCK(ent);
    
    // Check if we need to apply backpressure
    size_t high_water = ent->is_chunked_response ?
                       PROXY_CACHE_HIGH_WATER_CHUNKED :
                       PROXY_CACHE_HIGH_WATER;
    
    if (!ent->cache_backpressure && ent->cache_total_size >= high_water) {
        // Apply backpressure: Pause reads on source connection
        ent->cache_backpressure = 1;
        
        // Find source connection (peer of this connection)
        proxy_fd_ent_t *source_pfe = ent->peer;
        if (source_pfe && !source_pfe->read_paused) {
            source_pfe->read_paused = 1;
            
            // Disable EPOLLIN on source
            notify_add_ent(proxy_struct->ns, source_pfe->fd,
                          NOTI_TYPE_OUT|NOTI_TYPE_HUP, source_pfe);
            
            log_warn("[BACKPRESSURE_PAUSE_READ] fd=%d: DISABLED EPOLLIN (cache=%zu MB)",
                     source_pfe->fd, ent->cache_total_size / (1024*1024));
        }
    }
    
    return 0;
}
```

### Releasing Backpressure

```c
// File: sockproxy.c, Line ~425
static void proxy_check_release_backpressure(proxy_fd_ent_t *ent)
{
    // Connection lock MUST be held by caller!
    
    if (!ent->cache_backpressure) {
        // Not in backpressure state
        return;
    }
    
    // Check if cache has drained below low water mark
    size_t low_water = ent->is_chunked_response ?
                      PROXY_CACHE_LOW_WATER_CHUNKED :
                      PROXY_CACHE_LOW_WATER;
    
    if (ent->cache_total_size < low_water) {
        // Clear backpressure flag
        ent->cache_backpressure = 0;
        
        // Find source connection
        proxy_fd_ent_t *source_pfe = ent->peer;
        if (source_pfe && source_pfe->read_paused) {
            source_pfe->read_paused = 0;
            
            // Re-enable EPOLLIN on source
            notify_add_ent(proxy_struct->ns, source_pfe->fd,
                          NOTI_TYPE_IN|NOTI_TYPE_OUT|NOTI_TYPE_HUP, source_pfe);
            
            log_info("[BACKPRESSURE_RESUME_READ] fd=%d: ENABLED EPOLLIN (cache=%zu KB)",
                     source_pfe->fd, ent->cache_total_size / 1024);
        }
    }
}
```

### Why Different Thresholds for Chunked?

```c
// Non-chunked (binary files, large responses):
#define PROXY_CACHE_HIGH_WATER (12 * 1024 * 1024)     // 12MB
#define PROXY_CACHE_LOW_WATER (4 * 1024 * 1024)       // 4MB

// Chunked (text, JSON, streaming responses):
#define PROXY_CACHE_HIGH_WATER_CHUNKED (768 * 1024)   // 768KB
#define PROXY_CACHE_LOW_WATER_CHUNKED (384 * 1024)    // 384KB
```

**Rationale**:
- **Chunked encoding is fragile**: Out-of-order delivery causes `ERR_INVALID_CHUNKED_ENCODING`
- **Lower thresholds**: Reduce time spent in backpressure (less buffering)
- **Faster drain cycles**: More responsive to client read rate
- **Lower SSL timeout risk**: Prevents corruption during SSL_ERROR_WANT_WRITE

## Phase 4: Connection Teardown

### Graceful Close

```
┌──────────────────────────────────────────────────────────────────┐
│                    GRACEFUL CLOSE FLOW                           │
└──────────────────────────────────────────────────────────────────┘

1. EOF received on connection (recv returns 0)
   │
   ▼
2. Acquire CONNECTION_LOCK
   │
   ▼
3. Try to drain remaining cache data:
   │
   ├─ If cache empty: Proceed to close
   │
   └─ If cache has data:
      │
      ├─ Call proxy_xmit_cache()
      ├─ If successful: Cache drained ✅
      └─ If failed: Force close (data loss)
   │
   ▼
4. SSL shutdown (if HTTPS):
   │
   ├─ SSL_shutdown(ssl)  // Send close_notify
   └─ Wait for peer close_notify (or timeout)
   │
   ▼
5. Close peer connection:
   │
   ├─ Find peer connection (ent->peer)
   ├─ Drain peer cache (if any)
   └─ Close peer socket
   │
   ▼
6. Free resources:
   │
   ├─ Free SSL contexts (SSL_free, SSL_CTX_free)
   ├─ Free HTTP/2 session (if active)
   ├─ Free cache entries
   ├─ Free connection context (proxy_fd_ent_t)
   │
   ▼
7. Remove from EPOLL:
   │
   └─ notify_delete_fd(fd)
   │
   ▼
8. Close file descriptor:
   │
   └─ close(fd)
   │
   ▼
9. Release CONNECTION_LOCK
```

### Forced Close (Timeout or Error)

```
1. Error detected (SSL error, protocol error, timeout)
   │
   ▼
2. Acquire CONNECTION_LOCK
   │
   ▼
3. Skip cache draining (immediate close)
   │
   ▼
4. Send RST to both sides:
   │
   ├─ setsockopt(SOL_SOCKET, SO_LINGER, 0)
   └─ close(fd)  // Sends RST instead of FIN
   │
   ▼
5. Free resources (same as graceful close)
   │
   ▼
6. Release CONNECTION_LOCK
```

## Common Flow Scenarios

### Scenario 1: Small Request/Response (No Caching)

```
Client → Proxy:
  1. Client sends HTTP request (2KB)
  2. Proxy receives via SSL_read()
  3. Proxy selects backend endpoint
  4. Proxy directly sends to backend (SSL_write succeeds immediately)
  
Backend → Proxy:
  1. Backend sends HTTP response (5KB)
  2. Proxy receives via SSL_read()
  3. Proxy directly sends to client (SSL_write succeeds immediately)
  
Result: Zero caching, optimal performance ✅
```

### Scenario 2: Large Response (Cache + Backpressure)

```
Backend → Proxy → Client (100MB file):

1. Backend sends first chunk (1MB)
   - Proxy receives, tries direct send to client
   - Client socket accepts 64KB, returns WANT_WRITE
   - Proxy adds 936KB to cache
   
2. Backend sends more chunks (continue until cache reaches 12MB)
   - Each chunk added to cache
   - Direct send attempts fail (client still slow)
   
3. Cache hits HIGH_WATER (12MB)
   - Backpressure applied
   - EPOLLIN disabled on backend connection
   - Backend stops sending (TCP flow control)
   
4. Client drains data slowly (EPOLLOUT events on client FD)
   - proxy_xmit_cache() drains cache to client
   - Cache size decreases: 12MB → 11MB → 10MB → ...
   
5. Cache drops below LOW_WATER (4MB)
   - Backpressure released
   - EPOLLIN re-enabled on backend connection
   - Backend resumes sending
   
6. Process repeats until all 100MB transferred
   
Result: Controlled memory usage, no OOM ✅
```

### Scenario 3: Chunked Transfer Encoding

```
Backend → Proxy → Client (chunked response):

1. Backend sends chunked response:
   Transfer-Encoding: chunked
   
   1A\r\n
   <26 bytes of data>\r\n
   FF\r\n
   <255 bytes of data>\r\n
   0\r\n
   \r\n
   
2. Proxy detects chunked encoding (is_chunked_response = 1)
   - Uses lower thresholds: 768KB HIGH / 384KB LOW
   - CRITICAL: Maintains strict FIFO ordering
   
3. Client reads slowly (cache accumulates)
   - Proxy buffers chunks in cache
   - Hits 768KB threshold quickly
   - Backpressure applied early (prevents out-of-order)
   
4. Cache drains to 384KB
   - Backpressure released
   - Backend resumes sending
   
5. All chunks delivered in exact order
   - Client successfully decodes chunked response ✅
   
Result: No ERR_INVALID_CHUNKED_ENCODING ✅
```

### Scenario 4: WebSocket Upgrade

```
Client → Proxy:
  GET /ws HTTP/1.1
  Host: example.com
  Upgrade: websocket
  Connection: Upgrade
  Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==
  
Proxy → Backend:
  (Forward upgrade request verbatim)
  
Backend → Proxy:
  HTTP/1.1 101 Switching Protocols
  Upgrade: websocket
  Connection: Upgrade
  Sec-WebSocket-Accept: s3pPLMBiTxaQ9kYGzzhZRbK+xOo=
  
Proxy → Client:
  (Forward upgrade response verbatim)
  
WebSocket Mode Activated:
  - Proxy becomes transparent tunnel
  - No HTTP parsing
  - Binary frame forwarding
  - Bidirectional data flow
  
Result: WebSocket connection established ✅
```

## State Machine Summary Table

| State | cache_backpressure | read_paused | cache_draining | EPOLLIN (source) | EPOLLOUT (dest) |
|-------|-------------------|-------------|----------------|------------------|-----------------|
| **NORMAL** | 0 | 0 | 0 | Enabled | Disabled |
| **CACHE_ACCUMULATING** | 0 | 0 | 0 | Enabled | Disabled |
| **HIGH_WATER_REACHED** | 1 | 1 | 0 | **Disabled** | Disabled |
| **DRAINING** | 1 | 1 | 1 | **Disabled** | **Enabled** |
| **DRAINING_PAUSED** | 1 | 1 | 1 | **Disabled** | **Enabled** |
| **LOW_WATER_REACHED** | 0 | 0 | 0 | **Enabled** | Disabled |

**State Transitions**:
- NORMAL → CACHE_ACCUMULATING: First data added to cache
- CACHE_ACCUMULATING → HIGH_WATER_REACHED: `cache_total_size >= HIGH_WATER`
- HIGH_WATER_REACHED → DRAINING: EPOLLOUT event fires
- DRAINING → DRAINING_PAUSED: SSL_ERROR_WANT_WRITE or EAGAIN
- DRAINING_PAUSED → DRAINING: EPOLLOUT event fires again
- DRAINING → LOW_WATER_REACHED: `cache_total_size < LOW_WATER` and `cache_head == NULL`
- LOW_WATER_REACHED → NORMAL: Backpressure released

## Critical Timing Considerations

### Race Condition #1: cache_draining Flag

**Problem**: If `cache_draining = 0` is set prematurely during temporary blocking:
```
Thread 1 (drain):                Thread 2 (read):
cache_draining = 0 (BUG!)        EPOLLIN fires
CACHE_LOCK released              Read new packet
                                 cache_head == NULL? (yes, temporarily)
                                 Direct send (bypasses cache!)
CACHE_LOCK acquired              → Out-of-order delivery!
cache_head = new_entry
```

**Solution**: Only clear `cache_draining` after successful completion or fatal error.

### Race Condition #2: Premature Backpressure Release

**Problem**: If `proxy_check_release_backpressure()` called during mid-drain temporary blocking:
```
SSL_write() → WANT_WRITE
proxy_check_release_backpressure() (BUG!)
→ EPOLLIN re-enabled on source
→ New data arrives
→ Cache grows again
→ Tight loop (no progress)
```

**Solution**: Only call `proxy_check_release_backpressure()` after successful drain completion.

### Race Condition #3: Cache Modification During Drain

**Problem**: If CACHE_LOCK held during SSL_write() (blocking call):
```
Thread 1: CACHE_LOCK held, SSL_write() blocks...
Thread 2: Tries to add to cache, blocks on CACHE_LOCK
→ Head-of-line blocking
→ Reduced throughput
```

**Solution**: Release CACHE_LOCK before SSL_write(), reacquire only for queue manipulation.

## Performance Optimization Techniques

### 1. Lock Granularity
- **GENERAL lock**: Coarse-grained (connection state)
- **CACHE lock**: Fine-grained (queue operations only)
- **Minimize lock hold time**: Release before blocking I/O

### 2. Zero-Copy Paths
- **Direct send**: Avoid caching when possible
- **Kernel TLS**: Eliminate user-space encryption copies
- **sendfile()**: Kernel-to-kernel transfer (future optimization)

### 3. Adaptive Thresholds
- **Chunked responses**: Lower thresholds (768KB)
- **Binary transfers**: Higher thresholds (12MB)
- **Dynamic adjustment**: Based on connection type

### 4. Event Coalescing
- **Batch processing**: Process multiple events per iteration
- **Delayed EPOLLOUT**: Only register when needed
- **Edge-triggered mode**: Reduce spurious wakeups

## Debugging Tips

### Enable Debug Logging
```c
#define HAVE_PROXY_EXTRA_DEBUG  // Verbose logging
```

### Key Log Messages
```
[BACKPRESSURE_PAUSE_READ] fd=X: DISABLED EPOLLIN
→ Backpressure applied on connection X

[BACKPRESSURE_RESUME_READ] fd=X: ENABLED EPOLLIN
→ Backpressure released on connection X

[CACHE_EMPTY] fd=X: Cache fully drained
→ Drain operation completed successfully

[DRAIN_FLAG_CLEAR] fd=X: cache_draining=0
→ Drain state machine reset

ssl-write-fail fd=X: err=3 (WANT_WRITE)
→ Temporary blocking, data will be cached
```

### Common Issues
1. **Hang during large transfer**: Check for missing `proxy_xmit_cache()` calls
2. **ERR_INVALID_CHUNKED_ENCODING**: Out-of-order delivery, check `cache_draining` logic
3. **Connection closes prematurely**: Check for premature backpressure release
4. **Memory exhaustion**: Check cache limits and backpressure thresholds

## Next Steps

Continue with:
- **[HTTP/2 Protocol Deep Dive](./03_HTTP2_PROTOCOL.md)** - Multiplexing and stream management
- **[Backpressure System](./05_BACKPRESSURE_CACHE.md)** - Detailed analysis of the three critical bugs

---

**Document Version**: 1.0  
**Last Updated**: 2025-12-13  
**Target Audience**: Junior developers learning connection flow and state management
