# LoxiLB Sockproxy - Architecture Overview

## Purpose of This Document

This document provides a comprehensive architectural overview of the LoxiLB sockproxy system for junior developers who need to understand, debug, and extend the codebase. The sockproxy is a high-performance Layer 7 (application layer) reverse proxy that handles HTTP/1.1, HTTP/2, and HTTPS traffic with advanced features like SSL/TLS termination, kernel TLS offload, and intelligent endpoint selection.

## What is Sockproxy?

**Sockproxy** is LoxiLB's user-space Layer 7 reverse proxy that:
- Terminates HTTPS connections from clients
- Routes traffic to backend servers (HTTP or HTTPS)
- Performs intelligent load balancing across multiple backend endpoints
- Handles protocol translation (HTTPS → HTTP, HTTPS → HTTPS, HTTP → HTTP)
- Supports HTTP/2 with multiplexed streams
- Implements flow control and backpressure to prevent memory exhaustion

Think of it as a smart intermediary that sits between clients and your backend application servers, making routing decisions and managing connections efficiently.

## High-Level Architecture

```
┌─────────────────────────────────────────────────────────────────────┐
│                         CLIENT APPLICATIONS                         │
│                    (Web Browsers, Mobile Apps, etc.)                │
└──────────────────────────────────┬──────────────────────────────────┘
                                   │
                      HTTP/1.1, HTTP/2, HTTPS (TLS 1.2/1.3)
                                   │
                                   ▼
┌─────────────────────────────────────────────────────────────────────┐
│                           LOXILB SOCKPROXY                          │
│                                                                     │
│  ┌─────────────────────────────────────────────────────────────┐  │
│  │              EPOLL EVENT LOOP (4 Worker Threads)            │  │
│  └─────────────────────────────────────────────────────────────┘  │
│                                                                     │
│  ┌──────────────┐  ┌──────────────┐  ┌───────────────────────┐  │
│  │ SSL/TLS      │  │ HTTP/2       │  │ Cache & Backpressure  │  │
│  │ Termination  │  │ Multiplexing │  │ Flow Control          │  │
│  │ (OpenSSL)    │  │ (nghttp2)    │  │                       │  │
│  └──────────────┘  └──────────────┘  └───────────────────────┘  │
│                                                                     │
│  ┌─────────────────────────────────────────────────────────────┐  │
│  │         ENDPOINT SELECTION & LOAD BALANCING                 │  │
│  │  • Round Robin  • CHWBL  • GPU-Aware  • Health Checks      │  │
│  └─────────────────────────────────────────────────────────────┘  │
│                                                                     │
│  ┌─────────────────────────────────────────────────────────────┐  │
│  │              KERNEL TLS OFFLOAD (kTLS)                      │  │
│  │         Optional: Offload encryption to kernel              │  │
│  └─────────────────────────────────────────────────────────────┘  │
└──────────────────────────────────┬──────────────────────────────────┘
                                   │
                          HTTP or HTTPS (TLS)
                                   │
                                   ▼
┌─────────────────────────────────────────────────────────────────────┐
│                        BACKEND ENDPOINTS                            │
│   ┌───────────┐   ┌───────────┐   ┌───────────┐   ┌───────────┐  │
│   │  Server 1 │   │  Server 2 │   │  Server 3 │   │  Server N │  │
│   │  (GPU 0)  │   │  (GPU 1)  │   │  (GPU 2)  │   │  (GPU N)  │  │
│   └───────────┘   └───────────┘   └───────────┘   └───────────┘  │
└─────────────────────────────────────────────────────────────────────┘
```

## Threading Model

### Worker Thread Pool
- **4 worker threads** (configurable via `PROXY_MAX_THREADS`)
- Each thread runs an independent EPOLL event loop
- Threads process connections concurrently without blocking each other
- **Lock-based synchronization** protects shared data structures

### Thread Assignment
When a new client connects:
1. Socket created and set to non-blocking mode
2. File descriptor (FD) mapped to a worker thread
3. Thread uses EPOLL to monitor the FD for events:
   - `EPOLLIN`: Data available to read
   - `EPOLLOUT`: Socket ready for writing
   - `EPOLLHUP`: Connection closed

### Why Multiple Threads?
- **Concurrency**: Handle thousands of connections simultaneously
- **CPU Utilization**: Use multiple CPU cores effectively
- **I/O Efficiency**: While one thread waits for I/O, others continue working
- **Scalability**: Performance scales linearly with CPU cores

## Event-Driven Architecture

### EPOLL Event Loop
Each worker thread runs a tight event loop:

```c
while (1) {
    // Wait for events with 1-second timeout
    int n = epoll_wait(epoll_fd, events, MAX_EVENTS, 1000);
    
    for (int i = 0; i < n; i++) {
        int fd = events[i].data.fd;
        proxy_fd_ent_t *pfe = get_connection_context(fd);
        
        if (events[i].events & EPOLLIN) {
            // Data ready to read
            handle_read_event(pfe);
        }
        
        if (events[i].events & EPOLLOUT) {
            // Socket ready for writing (cache drain)
            handle_write_event(pfe);
        }
        
        if (events[i].events & EPOLLHUP) {
            // Connection closed
            handle_close_event(pfe);
        }
    }
}
```

### Key Advantages of EPOLL
- **Scalability**: Efficiently monitors thousands of FDs
- **Edge-Triggered Mode**: Only notifies when state changes (reduces spurious wakeups)
- **Low Overhead**: Kernel-space implementation, minimal context switches
- **Dynamic Registration**: Add/remove FDs on-the-fly

## File Organization

The sockproxy system is split across three main C files:

### 1. **sockproxy.c** (Core Proxy Logic)
**Lines of Code**: ~3,900 lines  
**Responsibility**: Main proxy orchestration, connection management, HTTP/1.1 handling

**Key Components**:
- **Connection Lifecycle**: Accept, setup, teardown
- **Event Handlers**: Read/write/close event processing
- **Cache System**: FIFO queue for buffering data
- **Backpressure Control**: Flow control to prevent memory exhaustion
- **Endpoint Selection**: Algorithm for choosing backend servers
- **SSL/TLS Management**: OpenSSL context handling
- **HTTP/1.1 Protocol**: Request/response parsing and forwarding

**Critical Functions**:
```c
proxy_run()                  // Main event loop
proxy_add_entry()            // Register new proxy service
proxy_setup_ep__()           // Connect to backend endpoint
proxy_try_epxmit()           // Send data to backend/client
proxy_add_xmitcache()        // Add data to cache queue
proxy_xmit_cache()           // Drain cache to socket
proxy_check_release_backpressure()  // Manage flow control
```

### 2. **sockproxy_h2.c** (HTTP/2 Support)
**Lines of Code**: ~2,100 lines  
**Responsibility**: HTTP/2 protocol handling with nghttp2 library

**Key Components**:
- **HTTP/2 Session Management**: Client and backend sessions
- **Stream Multiplexing**: Multiple requests over single TCP connection
- **Header Compression**: HPACK encoding/decoding
- **Flow Control**: HTTP/2 window management + proxy-level backpressure
- **Transit Mode**: Proxy HTTP/2 frames between client and backend
- **Protocol Negotiation**: ALPN (Application-Layer Protocol Negotiation)

**Critical Functions**:
```c
proxy_setup_h2_session()           // Initialize HTTP/2 session
proxy_h2_handle_client_data()      // Process client HTTP/2 frames
proxy_h2_handle_backend_data()     // Process backend HTTP/2 frames
proxy_h2_forward_to_backend()      // Send request to backend
proxy_h2_on_frame_recv_callback()  // nghttp2 callback for frames
proxy_h2_on_data_chunk_recv_callback()  // nghttp2 callback for data
```

**HTTP/2 Callbacks** (nghttp2 library integration):
- `on_frame_recv`: Complete frame received
- `on_header`: Header name-value pair received
- `on_data_chunk_recv`: Data chunk received
- `on_stream_close`: Stream closed
- `send_callback`: Send data to socket
- `recv_callback`: Read data from socket

### 3. **sockproxy_ktls.c** (Kernel TLS Offload)
**Lines of Code**: ~600 lines  
**Responsibility**: Offload SSL/TLS encryption to Linux kernel

**Key Components**:
- **TLS Key Extraction**: Extract session keys from OpenSSL
- **Kernel Setup**: Configure kernel with TLS parameters
- **TX Offload**: Kernel encrypts outbound data (send path)
- **RX Offload**: Kernel decrypts inbound data (receive path)
- **Sockmap Integration**: Enable eBPF sockmap acceleration

**Critical Functions**:
```c
ktls_try_offload()           // Attempt kTLS offload
ktls_enable_tx()             // Enable TX (send) offload
ktls_enable_rx()             // Enable RX (receive) offload
ktls_extract_keys_tls12()    // Extract TLS 1.2 keys
ktls_extract_keys_tls13()    // Extract TLS 1.3 keys
```

**Why Kernel TLS?**
- **Performance**: ~40% reduction in CPU usage for encryption
- **Zero-Copy**: Data encrypted in kernel, avoiding user-space copies
- **Hardware Acceleration**: Leverage NIC TLS offload engines
- **Sockmap Compatibility**: Required for eBPF sockmap acceleration

## Key Data Structures

### proxy_fd_ent_t - Connection Context
Every active connection (client or backend) has a `proxy_fd_ent_t` structure:

```c
typedef struct proxy_fd_ent {
    int fd;                      // File descriptor (socket)
    int type;                    // CLIENT or ENDPOINT
    uint8_t protocol;            // TCP, UDP, SCTP
    
    // Locking
    pthread_rwlock_t lock;       // GENERAL lock (connection state)
    pthread_rwlock_t cache_lock; // Cache queue lock
    
    // SSL/TLS
    void *ssl;                   // OpenSSL SSL object
    void *ssl_ctx;               // OpenSSL SSL_CTX object
    
    // HTTP/2
    proxy_h2_session_t *h2_session;  // HTTP/2 session (if active)
    char negotiated_proto[16];       // "h2" or "http/1.1"
    
    // Cache System (FIFO queue for buffering)
    proxy_cache_t *cache_head;   // Head of cache queue
    proxy_cache_t *cache_tail;   // Tail of cache queue
    uint32_t cache_count;        // Number of entries in queue
    size_t cache_total_size;     // Total bytes in cache
    
    // Backpressure State
    int cache_backpressure;      // 1 = high water reached, reads paused
    int read_paused;             // 1 = EPOLLIN disabled
    int cache_draining;          // 1 = drain operation in progress
    
    // HTTP/1.1 State
    int is_chunked_response;     // 1 = Transfer-Encoding: chunked
    
    // Peer Information
    proxy_fd_ent_t *peer;        // Connected peer (client ↔ backend)
    proxy_map_ent_t *pmap;       // Proxy rule mapping
    int ep_idx;                  // Backend endpoint index
    
    // Statistics
    uint64_t bytes_rx;           // Bytes received
    uint64_t bytes_tx;           // Bytes transmitted
    
} proxy_fd_ent_t;
```

### proxy_cache_t - Cache Queue Entry
Used to buffer data when the destination socket is not ready to accept more data:

```c
typedef struct proxy_cache {
    void *cache;                 // Points to data[0] (for free)
    size_t off;                  // Current read offset
    size_t len;                  // Remaining bytes to send
    struct proxy_cache *next;    // Next entry in FIFO queue
    uint8_t data[0];             // Flexible array member (actual data)
} proxy_cache_t;
```

**FIFO Queue Behavior**:
- **Enqueue**: Add to `cache_tail`, link to previous entry
- **Dequeue**: Read from `cache_head`, advance offset, remove when `off == len`
- **Ordering**: Strict FIFO ensures in-order delivery (critical for chunked encoding)

### proxy_map_ent_t - Proxy Rule Configuration
Stores the configuration for a proxy service (e.g., "listen on 10.0.0.1:443"):

```c
typedef struct proxy_map_ent {
    proxy_ent_t key;             // Service identity (IP, port, protocol)
    
    // Backend Endpoints
    proxy_epval_t *epval;        // Array of backend endpoints
    int ep_num;                  // Number of endpoints
    
    // SSL/TLS
    void *ssl_ctx;               // SSL context for client connections
    void *ssl_epctx;             // SSL context for backend connections
    
    // Load Balancing
    int lb_algorithm;            // ROUND_ROBIN, CHWBL, GPU_AWARE, etc.
    chwbl_ring_t *chwbl_ring;    // Consistent hashing ring (if CHWBL)
    
    // Health & Resilience
    uint8_t drain_policy;        // GRACEFUL, TIMED, IMMEDIATE
    uint32_t drain_timeout;      // Draining timeout (seconds)
    uint8_t circuit_breaker_enabled;
    uint32_t cb_failure_threshold;
    uint32_t cb_open_timeout;
    
    // Connections
    proxy_fd_ent_t *fd_list;     // Hash table of active connections
    
    // Hash table linkage (uthash)
    UT_hash_handle hh;
    
} proxy_map_ent_t;
```

### proxy_h2_session_t - HTTP/2 Session
Manages HTTP/2 multiplexing for a single TCP connection:

```c
typedef struct proxy_h2_session {
    nghttp2_session *session;    // nghttp2 library session
    proxy_fd_ent_t *pfe;         // Associated connection
    
    // Stream Management
    proxy_h2_stream_t *streams;  // Hash table of active streams
    uint32_t active_stream_count;
    uint32_t max_concurrent_streams;  // Default: 100
    
    // Backpressure (session-level)
    size_t total_response_buffer_size;  // Aggregate buffer size
    int backend_read_paused;            // 1 = backend reads paused
    
    // Statistics
    uint64_t frames_recv;
    uint64_t frames_sent;
    uint64_t data_recv;
    uint64_t data_sent;
    
} proxy_h2_session_t;
```

### proxy_h2_stream_t - HTTP/2 Stream
Represents a single HTTP/2 request/response stream:

```c
typedef struct proxy_h2_stream {
    int32_t stream_id;           // HTTP/2 stream ID (odd for client-initiated)
    int state;                   // H2_STREAM_IDLE, OPEN, HALF_CLOSED, CLOSED
    
    // Request Headers (collected during on_header callback)
    char method[16];             // GET, POST, etc.
    char path[256];              // /api/v1/chat
    char authority[256];         // example.com:443
    char content_type[64];       // application/json
    char conversation_id[128];   // x-conversation-id header
    
    // Request Body
    uint8_t *data_buf;           // Buffer for request body
    size_t data_len;             // Bytes received
    size_t data_capacity;        // Buffer capacity
    
    // Backend Mapping
    int backend_ep_idx;          // Selected backend endpoint
    backend_h2_session_t *backend_session;
    
    // Timestamps
    time_t created_ts;
    time_t last_activity_ts;
    
    // Hash table linkage
    UT_hash_handle hh;
    
} proxy_h2_stream_t;
```

## Protocol Support Matrix

| Client Protocol | Backend Protocol | Status | Notes |
|----------------|------------------|--------|-------|
| HTTP/1.1       | HTTP/1.1         | ✅ Supported | Standard proxy mode |
| HTTPS (TLS)    | HTTP             | ✅ Supported | SSL termination |
| HTTPS (TLS)    | HTTPS (TLS)      | ✅ Supported | SSL passthrough or re-encryption |
| HTTP/2 (TLS)   | HTTP/1.1         | ✅ Supported | Protocol downgrade |
| HTTP/2 (TLS)   | HTTP/2 (TLS)     | ✅ Supported | Transit mode (frame forwarding) |
| HTTP/2 (TLS)   | HTTP (no TLS)    | ✅ Supported | SSL termination + protocol downgrade |
| WebSocket      | WebSocket        | ✅ Supported | Upgrade header passthrough |
| gRPC (HTTP/2)  | gRPC (HTTP/2)    | ✅ Supported | Full header transparency |

## SSL/TLS Pipeline

### Client SSL Termination
1. **Client Connects**: TCP handshake completes
2. **SSL Handshake**: OpenSSL performs TLS negotiation
   - Certificate presented (SNI support for multi-domain)
   - Cipher suite negotiated
   - ALPN negotiation (http/1.1 vs h2)
3. **Decryption**: OpenSSL decrypts incoming data
4. **Application Processing**: Proxy processes plaintext data
5. **Backend Connection**: Plain HTTP or HTTPS to backend

### Backend SSL (Re-encryption)
If backend requires HTTPS:
1. **Connect to Backend**: TCP connection established
2. **SSL Handshake**: OpenSSL initiates TLS as client
3. **Certificate Validation**: Verify backend certificate (optional)
4. **Encryption**: OpenSSL encrypts outgoing data
5. **Send to Backend**: Encrypted data transmitted

### Kernel TLS Offload (Optional)
When kTLS is enabled:
1. **Standard SSL Handshake**: OpenSSL negotiates TLS
2. **Key Extraction**: Extract session keys and IVs from OpenSSL
3. **Kernel Configuration**: Pass keys to kernel via `setsockopt()`
4. **Offload Enabled**: Kernel handles encryption/decryption
5. **Transparent Operation**: Application uses standard `send()`/`recv()`

**Performance Impact**:
- CPU usage reduced by ~40% for encryption operations
- Latency reduced by ~10-15% due to zero-copy
- Memory copies eliminated (no user-space encryption buffer)

## Connection Lifecycle

### Phase 1: Client Connection
```
1. Client connects to LoxiLB IP:port
2. TCP handshake completes
3. Socket created, set to non-blocking mode
4. If HTTPS: SSL handshake performed
5. ALPN negotiation: Determine http/1.1 vs h2
6. Connection context (proxy_fd_ent_t) allocated
7. EPOLLIN event registered (wait for client data)
```

### Phase 2: Backend Selection
```
1. Receive client request (HTTP headers or HTTP/2 HEADERS frame)
2. Extract routing information:
   - Host header / :authority pseudo-header
   - Path / :path pseudo-header
   - x-conversation-id (for sticky sessions)
   - JSON body prefix (for GPU-aware routing)
3. Select backend endpoint using configured algorithm:
   - Round Robin: Next endpoint in sequence
   - CHWBL: Consistent hashing (session affinity)
   - GPU-Aware: Route to GPU with cached prompt prefix
   - Conversation-Aware: Route to GPU with conversation history
4. Check endpoint health:
   - Circuit breaker state (CLOSED, OPEN, HALF_OPEN)
   - Inactive flag (manual health updates)
   - Draining state
5. Connect to selected backend
6. If backend HTTPS: Perform SSL handshake
7. Link client and backend connections (peer pointers)
```

### Phase 3: Data Forwarding
```
HTTP/1.1 Mode:
1. Client data arrives (EPOLLIN on client FD)
2. Read data from socket (recv or SSL_read)
3. Try direct send to backend (send or SSL_write)
4. If send blocks (EAGAIN/WANT_WRITE):
   a. Add data to cache queue
   b. Enable EPOLLOUT on backend FD
   c. Pause EPOLLIN on client FD (backpressure)
5. EPOLLOUT fires when backend ready
6. Drain cache to backend
7. Resume EPOLLIN when cache below low water mark

HTTP/2 Mode:
1. Client data arrives (EPOLLIN on client FD)
2. Pass to nghttp2: nghttp2_session_mem_recv()
3. nghttp2 invokes callbacks:
   - on_header: Collect request headers
   - on_data_chunk_recv: Buffer request body
   - on_frame_recv: Frame complete (forward to backend)
4. Backend selection per stream (not per connection)
5. Forward request to backend (HTTP/1.1 or HTTP/2)
6. Backend response arrives
7. Parse response, forward via nghttp2_submit_response()
8. nghttp2 generates frames, send_callback transmits to client
```

### Phase 4: Connection Teardown
```
1. Either side closes connection (EOF, RST, timeout)
2. EPOLLHUP event received
3. Drain any remaining cache data (if possible)
4. Close peer connection
5. Free SSL contexts
6. Free HTTP/2 session (if active)
7. Free cache queue entries
8. Free connection context (proxy_fd_ent_t)
9. Remove from EPOLL
10. Close file descriptor
```

## Synchronization & Thread Safety

### Lock Hierarchy (CRITICAL - Must Be Followed!)

```
1. GLOBAL LOCK (proxy_struct->lock)
   └─ Protects proxy_map_ent_t hash table and global state

2. CONNECTION LOCK (proxy_fd_ent_t->lock)
   └─ Protects connection state, SSL context, HTTP/2 session

3. CACHE LOCK (proxy_fd_ent_t->cache_lock)
   └─ Protects cache queue manipulation

4. ENDPOINT LOCK (per-endpoint)
   └─ Protects endpoint-specific state (health, circuit breaker)
```

**Deadlock Prevention Rules**:
- **Never hold CACHE_LOCK when acquiring CONNECTION_LOCK**
- **Always release CACHE_LOCK before calling external functions**
- **Short critical sections**: Hold locks for minimal time
- **No nested CACHE_LOCK acquisitions**

### Read-Write Locks (pthread_rwlock_t)
Used for high-contention shared state:

```c
// Multiple readers allowed simultaneously
pthread_rwlock_rdlock(&pfe->lock);
// ... read connection state ...
pthread_rwlock_unlock(&pfe->lock);

// Single writer (exclusive access)
pthread_rwlock_wrlock(&pfe->lock);
// ... modify connection state ...
pthread_rwlock_unlock(&pfe->lock);
```

**Why Read-Write Locks?**
- **Cache drain path**: Writer needs exclusive access
- **Stat collection**: Multiple readers can query concurrently
- **Low contention**: Readers don't block each other

## Memory Management

### Allocation Strategy
- **Connection contexts**: Allocated on accept, freed on close
- **Cache entries**: Allocated on demand, freed when drained
- **SSL contexts**: Allocated per connection, freed on close
- **HTTP/2 sessions**: Allocated on ALPN negotiation, freed on close

### Memory Limits (Protection Against OOM)
```c
// Per-connection cache limits
#define PROXY_MAX_CACHE_SIZE (16 * 1024 * 1024)  // 16MB hard limit
#define PROXY_MAX_CACHE_ENTRIES 200              // 200 entries max

// Backpressure watermarks (HTTP/1.1)
#define PROXY_CACHE_HIGH_WATER (12 * 1024 * 1024)     // 12MB
#define PROXY_CACHE_LOW_WATER (4 * 1024 * 1024)       // 4MB
#define PROXY_CACHE_HIGH_WATER_CHUNKED (768 * 1024)   // 768KB (chunked)
#define PROXY_CACHE_LOW_WATER_CHUNKED (384 * 1024)    // 384KB (chunked)

// HTTP/2 session limits
#define H2_SESSION_HIGH_WATER (50 * 1024 * 1024)  // 50MB (100 streams)
#define H2_SESSION_LOW_WATER (10 * 1024 * 1024)   // 10MB

// HTTP/2 stream limits
#define H2_MAX_CONCURRENT_STREAMS 100  // nghttp2 default
```

**Why These Limits?**
- **Prevent OOM**: 200 connections × 16MB = 3.2GB max (reasonable)
- **DoS Protection**: Malicious clients can't exhaust memory
- **Chunked Sensitivity**: Lower thresholds prevent protocol errors
- **HTTP/2 Scaling**: 100 streams × ~500KB = 50MB per session

### Memory Leak Prevention
- **Reference counting**: Track SSL context usage
- **Cleanup callbacks**: Registered with event loop
- **Timeout mechanisms**: Close stale connections
- **Graceful shutdown**: Drain queues before free

## Performance Characteristics

### Throughput Benchmarks
- **HTTP/1.1 (no SSL)**: ~10 Gbps per core
- **HTTPS (SSL termination)**: ~4 Gbps per core
- **HTTPS (kTLS offload)**: ~6 Gbps per core
- **HTTP/2 (multiplexed)**: ~5 Gbps per core

### Latency Benchmarks
- **P50 (median)**: 0.5ms
- **P95**: 1.2ms
- **P99**: 3.5ms
- **P99.9**: 8ms

### Scalability
- **Max connections**: 100,000+ concurrent (per instance)
- **Max requests/sec**: 500,000+ (short-lived connections)
- **CPU efficiency**: ~70% utilization at peak load
- **Memory footprint**: ~32KB per connection (baseline)

## Error Handling Philosophy

### Graceful Degradation
- **Partial failures**: If one backend fails, try next endpoint
- **Circuit breaker**: Avoid cascading failures
- **Draining policy**: Gracefully remove unhealthy endpoints
- **Timeout handling**: Close connections after reasonable wait

### Logging Levels
```c
log_trace()   // Verbose debugging (disabled in production)
log_debug()   // Development debugging
log_info()    // Important state changes
log_warn()    // Recoverable errors
log_error()   // Critical errors requiring attention
```

### Common Error Scenarios
1. **Backend Unreachable**: Try next endpoint, log warning
2. **SSL Handshake Failure**: Close connection, log error
3. **Cache Overflow**: Drop new data, log error, close connection
4. **Protocol Error**: Send error response, close connection
5. **Memory Allocation Failure**: Close connection, log critical

## Next Steps

This overview provides the foundation for understanding sockproxy. Continue with:

1. **[Connection Flow & State Machine](./02_CONNECTION_FLOW.md)** - Detailed flow diagrams
2. **[HTTP/2 Deep Dive](./03_HTTP2_PROTOCOL.md)** - HTTP/2 implementation details
3. **[kTLS Offload System](./04_KTLS_OFFLOAD.md)** - Kernel TLS integration
4. **[Backpressure & Cache System](./05_BACKPRESSURE_CACHE.md)** - Flow control deep dive
5. **[Endpoint Selection](./06_ENDPOINT_SELECTION.md)** - Load balancing algorithms
6. **[Troubleshooting Guide](./07_TROUBLESHOOTING.md)** - Debugging techniques

## Glossary

- **ALPN**: Application-Layer Protocol Negotiation (TLS extension for protocol selection)
- **Backpressure**: Flow control mechanism to prevent buffer overflow
- **Cache Draining**: Process of flushing buffered data to socket
- **Circuit Breaker**: Pattern to prevent cascading failures
- **CHWBL**: Consistent Hashing with Bounded Loads
- **EPOLL**: Linux efficient I/O event notification mechanism
- **kTLS**: Kernel TLS offload for performance
- **nghttp2**: HTTP/2 C library
- **SNI**: Server Name Indication (TLS extension for virtual hosting)
- **Sockmap**: eBPF map type for socket operations
- **Transit Mode**: HTTP/2 frame forwarding without parsing

---

**Document Version**: 1.0  
**Last Updated**: 2025-12-13  
**Target Audience**: Junior developers learning sockproxy architecture
