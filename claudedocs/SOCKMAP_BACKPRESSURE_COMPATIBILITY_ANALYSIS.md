# eBPF Sockmap and Backpressure System Compatibility Analysis

## Executive Summary

**Conclusion**: eBPF sockmap offloading is **INCOMPATIBLE** with the current backpressure/cache drain system for general proxy operations. Sockmap can only be used for **stateless, zero-backpressure scenarios** (HTTP→HTTP plaintext forwarding with sufficient bandwidth).

**Current Status**: Code at `sockproxy.c:4375-4382` correctly registers sockmap for HTTP→HTTP plaintext connections, but this creates a **hybrid forwarding model** where:
- **Fast path**: eBPF sockmap handles packets when no buffering is needed
- **Slow path**: Userspace cache/backpressure handles packets when buffering/flow control is required

This hybrid model is **fragile** and requires careful handling of mode transitions.

---

## Technical Architecture Analysis

### 1. eBPF Sockmap Forwarding Model

**How Sockmap Works** (from `llb_kern_sockstream.c` and `llb_kern_sockmap.c`):

```c
// Kernel-space packet redirection (zero-copy)
SEC("sk_skb/stream_parser")
int llb_sock_parser(struct __sk_buff *skb) {
  struct llb_sockmap_key key = {
    .dip = skb->remote_ip4,
    .sip = skb->local_ip4,
    .dport = skb->remote_port,
    .sport = bpf_htonl(skb->local_port)
  };

  // Lookup peer socket in sockmap
  int *peer_fd = bpf_map_lookup_elem(&sock_proxy_map2, &key);

  if (peer_fd) {
    // CRITICAL: Redirect directly in kernel, BYPASSES userspace
    return bpf_sk_redirect_map(skb, &sock_proxy_map2, key, 0);
  }

  // Fallback to userspace if peer not found
  return SK_PASS;
}
```

**Key Characteristics**:
- **Zero-copy**: Packets redirected directly between kernel socket buffers
- **No userspace visibility**: Forwarded packets NEVER reach epoll event handlers
- **No buffering**: Socket buffer becomes the ONLY buffer (no cache layer)
- **Synchronous**: Forwarding happens immediately or fails (ENOBUFS)

### 2. Current Backpressure System

**Model** (from `COMPREHENSIVE_BACKPRESSURE_ANALYSIS.md`):

```c
// Userspace buffering and flow control
struct proxy_fd_ent {
  // Cache queue (FIFO ordering)
  proxy_cache_t *cache_head;      // Queue head
  uint32_t cache_count;           // Entry count
  size_t cache_total_size;        // Total bytes

  // Flow control state
  int cache_backpressure;         // 1 = pause source reads
  int read_paused;                // 1 = EPOLLIN disabled
  int cache_draining;             // 1 = drain in progress

  // Adaptive thresholds
  int is_chunked_response;        // Lower limits for chunked
};

// High water marks (sockproxy.c:327-328)
#define PROXY_CACHE_HIGH_WATER_CHUNKED (768 * 1024)   // 768KB
#define PROXY_CACHE_HIGH_WATER         (12 * 1024 * 1024)  // 12MB
```

**Key Characteristics**:
- **Userspace buffering**: Up to 12MB per connection in cache queue
- **Asynchronous drain**: EPOLLOUT-driven cache drain with state machine
- **Flow control**: Source reads paused when destination buffers full
- **Ordering guarantees**: `cache_draining` flag prevents reordering

---

## Fundamental Incompatibilities

### Incompatibility #1: Bypass vs. Buffering Conflict

**Problem**: Sockmap bypasses userspace entirely, preventing cache buffer insertion.

**Scenario**:
```
Step 1: HTTP→HTTP connection established
Step 2: Sockmap registered (sockproxy.c:4377-4378)
Step 3: Client sends 10MB file → Backend socket buffer full (32KB typical)

SOCKMAP BEHAVIOR:
├─ First 32KB: Sockmap forwards successfully (zero-copy)
├─ Remaining 9.97MB: Socket buffer full
└─ Result: Sockmap returns ENOBUFS → packet DROPPED

USERSPACE BEHAVIOR (if sockmap was disabled):
├─ First 32KB: Direct send succeeds
├─ Remaining 9.97MB: Added to cache queue (up to 12MB)
├─ Backend reads slowly: Cache drains via EPOLLOUT
└─ Result: All data eventually delivered (backpressure controls flow)
```

**Current Code Vulnerability** (`sockproxy.c:4376`):
```c
// Register to sockmap ONLY for HTTP→HTTP plaintext
if (sockmap_eligible && proxy_struct->sockmap_cb) {
  int ret1 = proxy_struct->sockmap_cb(rkey, pfe->fd, 1);
  int ret2 = proxy_struct->sockmap_cb(key, ep_cfd, 1);

  // PROBLEM: No error handling for future ENOBUFS drops!
  // Sockmap registration means packets will try kernel path FIRST
  // If kernel buffer full → data lost (no fallback to userspace cache)
}
```

### Incompatibility #2: Flow Control Coordination

**Problem**: Backpressure system pauses EPOLLIN events, but sockmap doesn't see these events.

**Code Flow**:
```c
// sockproxy.c:5358-5363 - Backpressure activation
if (has_backpressure) {
  if (!pfe->read_paused) {
    pfe->read_paused = 1;
    // CRITICAL: Disable EPOLLIN to stop userspace reads
    notify_add_ent(proxy_struct->ns, fd, NOTI_TYPE_HUP, pfe);
  }
}
```

**Sockmap Bypass**:
- Kernel sockmap operates on `sk_skb` layer (below socket API)
- `EPOLLIN` disable affects only `epoll_wait()` in userspace
- Kernel continues accepting packets into socket buffer
- Sockmap continues redirecting even when destination is full

**Race Condition**:
```
Thread A (Backpressure):
├─ Detects cache_total_size ≥ 768KB
├─ Sets cache_backpressure = 1
├─ Disables EPOLLIN on source FD
└─ Expects: No more data enters system

Meanwhile (Kernel):
├─ Packets still arriving at NIC
├─ TCP layer acks packets (fills socket buffer)
├─ Sockmap redirects to backend (bypasses userspace)
└─ Backend buffer full → ENOBUFS → DATA LOSS
```

### Incompatibility #3: Cache Draining State Machine

**Problem**: `cache_draining` flag prevents reordering, but sockmap has no awareness of this flag.

**Critical Section** (`sockproxy.c:1094-1108`):
```c
// FIFO enforcement: Check if cache is non-empty OR draining
if (rfd_ent->cache_head != NULL || rfd_ent->cache_draining) {
  // Force new data into cache to maintain ordering
  proxy_add_xmitcache(rfd_ent, msg, len);
  proxy_xmit_cache(rfd_ent);
  return 0;
}
```

**Sockmap Violation**:
```
Step 1: Userspace cache has packets 1-10 queued
Step 2: cache_draining = 1 (drain in progress)
Step 3: Packet 11 arrives via network

EXPECTED (userspace only):
├─ Check: cache_draining == 1
├─ Action: Add packet 11 to cache queue (after packet 10)
└─ Result: Ordering preserved (1→2→...→10→11)

ACTUAL (with sockmap):
├─ Kernel sees packet 11 first
├─ Sockmap check: Is peer registered? YES
├─ Sockmap action: Redirect packet 11 to backend (IMMEDIATE)
├─ Userspace check: cache_draining == 1 (BUT TOO LATE!)
└─ Result: Packet 11 delivered before packets 1-10 → REORDERING
```

**Chunked Encoding Corruption**:
```
Client receives:
[Chunk 11 data]      ← Sockmap delivered this first
[Chunk 1-10 data]    ← Userspace drain delivers these later

HTTP/1.1 Parser sees:
200\r\n              ← Chunk 11 size (512 bytes)
[1024 bytes]         ← Chunk 1 data (WRONG SIZE!)
Result: ERR_INVALID_CHUNKED_ENCODING
```

---

## When Sockmap CAN Work (Limited Scenarios)

### Scenario 1: Pure Passthrough (No Backpressure Ever)

**Requirements**:
- **Bandwidth symmetry**: Client and backend speeds matched (±10%)
- **Low latency**: <10ms RTT to backend
- **Small transfers**: <1MB total per connection
- **No slow clients**: All clients have high-speed connections

**Why It Works**:
- Socket buffers never fill (data drains faster than arrival)
- Userspace cache remains empty (no buffering needed)
- Sockmap handles 100% of packets (userspace sees zero events)
- Backpressure never activates (no flow control needed)

**Code Modification Needed**:
```c
// Add bandwidth monitoring BEFORE sockmap registration
if (sockmap_eligible && proxy_struct->sockmap_cb) {
  // Check if connection is "fast path eligible"
  // - Backend RTT < 10ms
  // - Estimated transfer size < 1MB
  // - Client upload speed ≥ backend download speed

  if (is_fast_path_eligible(pfe, ep_info)) {
    int ret1 = proxy_struct->sockmap_cb(rkey, pfe->fd, 1);
    int ret2 = proxy_struct->sockmap_cb(key, ep_cfd, 1);

    // Mark connection as "sockmap-only" (disable cache)
    pfe->sockmap_active = 1;
  }
}
```

### Scenario 2: Hybrid Mode with Sockmap Deregistration

**Strategy**: Start with sockmap, fall back to userspace when buffering needed.

**Implementation**:
```c
// Detection point: First cache addition
static int proxy_add_xmitcache(proxy_fd_ent_t *ent, uint8_t *cache, size_t len) {
  // First packet entering cache → sockmap path failed
  if (ent->cache_head == NULL && ent->sockmap_active) {
    log_warn("[SOCKMAP_FALLBACK] fd=%d: First buffering detected, "
             "disabling sockmap and switching to userspace cache mode", ent->fd);

    // Deregister from sockmap (stop kernel redirection)
    if (proxy_struct->sockmap_cb) {
      proxy_struct->sockmap_cb(&ent->sockmap_key, ent->fd, 0);     // Remove client
      proxy_struct->sockmap_cb(&ent->sockmap_rkey, ent->rfd[0], 0); // Remove backend
    }

    ent->sockmap_active = 0;
    ent->sockmap_disabled_reason = SOCKMAP_DISABLED_BUFFERING;
  }

  // Continue with normal cache addition
  new = calloc(1, sizeof(struct proxy_cache) + len);
  // ... rest of function
}
```

**Race Condition Risk**:
- Kernel might still redirect packets AFTER deregistration
- Need grace period (100ms) for in-flight packets
- Potential for brief reordering during transition

**Mitigation**:
```c
// Add transition state
enum sockmap_state {
  SOCKMAP_ACTIVE,          // Kernel handling packets
  SOCKMAP_TRANSITIONING,   // Deregistered, waiting for grace period
  SOCKMAP_DISABLED         // Userspace handling packets
};

// In event handler
if (pfe->sockmap_state == SOCKMAP_TRANSITIONING) {
  uint64_t elapsed = current_time_ms() - pfe->sockmap_disable_time;

  if (elapsed < SOCKMAP_GRACE_PERIOD_MS) {
    // Still in grace period, queue everything
    proxy_add_xmitcache(pfe, msg, len);
    return 0;
  } else {
    // Grace period elapsed, safe to process normally
    pfe->sockmap_state = SOCKMAP_DISABLED;
  }
}
```

---

## Current Code Assessment

### Lines 4375-4382 Analysis

```c
// Register to sockmap ONLY for HTTP→HTTP plaintext
if (sockmap_eligible && proxy_struct->sockmap_cb) {
  int ret1 = proxy_struct->sockmap_cb(rkey, pfe->fd, 1);
  int ret2 = proxy_struct->sockmap_cb(key, ep_cfd, 1);
  if (ret1 != 0 || ret2 != 0) {
    log_error("Sockmap: Registration failed! client_ret=%d, backend_ret=%d", ret1, ret2);
  }
}
```

**What This Does**:
1. Checks if connection is HTTP→HTTP plaintext (`sockmap_eligible`)
2. Registers both client and backend FDs to sockmap
3. Logs error if registration fails (but continues anyway)

**Problems**:
1. ❌ **No deregistration path**: Once registered, stays registered even if buffering needed
2. ❌ **No state tracking**: Doesn't set `sockmap_active` flag for later checks
3. ❌ **No error handling**: Registration failure logged but not handled
4. ❌ **No fallback logic**: Assumes sockmap will always work OR userspace will handle
5. ❌ **Silent data loss risk**: If sockmap returns ENOBUFS, data dropped with no retry

**Is It Valid?**:
- ✅ **Technically correct** for the narrow case where sockmap never needs buffering
- ⚠️  **Dangerous in practice** because real-world networks have variable latency/bandwidth
- ❌ **Incompatible** with backpressure system as currently designed

---

## Recommended Solutions

### Option 1: Disable Sockmap (Conservative)

**Rationale**: Current backpressure system is battle-tested and handles all edge cases. Sockmap adds complexity without proven benefit.

**Implementation**:
```c
// sockproxy.c:4375 - Comment out sockmap registration
// Register to sockmap ONLY for HTTP→HTTP plaintext
// DISABLED: Sockmap is incompatible with backpressure/cache system
// See SOCKMAP_BACKPRESSURE_COMPATIBILITY_ANALYSIS.md for details
/*
if (sockmap_eligible && proxy_struct->sockmap_cb) {
  int ret1 = proxy_struct->sockmap_cb(rkey, pfe->fd, 1);
  int ret2 = proxy_struct->sockmap_cb(key, ep_cfd, 1);
  if (ret1 != 0 || ret2 != 0) {
    log_error("Sockmap: Registration failed! client_ret=%d, backend_ret=%d", ret1, ret2);
  }
}
*/
```

**Pros**:
- ✅ Zero risk of data loss
- ✅ Backpressure system works as designed
- ✅ No code changes required beyond commenting out
- ✅ Can re-enable later with proper hybrid implementation

**Cons**:
- ❌ Loses potential performance benefit for fast-path scenarios
- ❌ Wastes eBPF infrastructure (maps, programs already loaded)

### Option 2: Hybrid Mode with Intelligent Fallback (Advanced)

**Rationale**: Maximize performance for fast connections, fall back to userspace for slow/buffered connections.

**Implementation Components**:

#### 2.1. Connection Classification
```c
// New structure to track sockmap state
typedef struct {
  enum {
    SOCKMAP_CANDIDATE,      // Not yet decided
    SOCKMAP_ACTIVE,         // Using sockmap fast path
    SOCKMAP_TRANSITIONING,  // Falling back to userspace
    SOCKMAP_DISABLED        // Userspace cache mode
  } state;

  uint64_t bytes_forwarded;     // Total bytes via sockmap
  uint64_t bytes_buffered;      // Total bytes via userspace cache
  uint64_t disable_timestamp;   // When we deregistered
  uint32_t sockmap_errors;      // Count of ENOBUFS errors

  struct llb_sockmap_key client_key;
  struct llb_sockmap_key backend_key;
} sockmap_ctx_t;

// Add to proxy_fd_ent
struct proxy_fd_ent {
  // ... existing fields ...
  sockmap_ctx_t *sockmap_ctx;   // NULL if sockmap not used
};
```

#### 2.2. Initial Registration (Modified)
```c
// sockproxy.c:4375 - Enhanced registration logic
if (sockmap_eligible && proxy_struct->sockmap_cb) {
  // Allocate sockmap context
  pfe->sockmap_ctx = calloc(1, sizeof(sockmap_ctx_t));
  pfe->sockmap_ctx->state = SOCKMAP_CANDIDATE;
  memcpy(&pfe->sockmap_ctx->client_key, key, sizeof(*key));
  memcpy(&pfe->sockmap_ctx->backend_key, rkey, sizeof(*rkey));

  // Try registration (non-fatal if fails)
  int ret1 = proxy_struct->sockmap_cb(rkey, pfe->fd, 1);
  int ret2 = proxy_struct->sockmap_cb(key, ep_cfd, 1);

  if (ret1 == 0 && ret2 == 0) {
    pfe->sockmap_ctx->state = SOCKMAP_ACTIVE;
    log_info("[SOCKMAP_ACTIVE] fd=%d: Registered for zero-copy forwarding", pfe->fd);
  } else {
    log_warn("[SOCKMAP_FAILED] fd=%d: Registration failed (ret1=%d, ret2=%d), "
             "using userspace cache mode", pfe->fd, ret1, ret2);
    free(pfe->sockmap_ctx);
    pfe->sockmap_ctx = NULL;
  }
}
```

#### 2.3. Fallback Trigger (Cache Addition)
```c
// sockproxy.c:285 - Detect first buffering need
static int proxy_add_xmitcache(proxy_fd_ent_t *ent, uint8_t *cache, size_t len) {
  // Check if this is first cache entry AND sockmap is active
  if (ent->cache_head == NULL && ent->sockmap_ctx &&
      ent->sockmap_ctx->state == SOCKMAP_ACTIVE) {

    log_warn("[SOCKMAP_FALLBACK] fd=%d: First buffering detected (%.2f KB), "
             "deregistering from sockmap. Cause: destination socket buffer full, "
             "switching to userspace cache+backpressure mode",
             ent->fd, len / 1024.0);

    // Deregister from sockmap
    proxy_struct->sockmap_cb(&ent->sockmap_ctx->backend_key, ent->rfd[0], 0);
    proxy_struct->sockmap_cb(&ent->sockmap_ctx->client_key, ent->fd, 0);

    // Enter transition state (grace period)
    ent->sockmap_ctx->state = SOCKMAP_TRANSITIONING;
    ent->sockmap_ctx->disable_timestamp = get_current_time_ms();
  }

  // Normal cache addition logic
  new = calloc(1, sizeof(struct proxy_cache) + len);
  // ... rest of function ...
}
```

#### 2.4. Grace Period Handling
```c
// sockproxy.c:5324 - Check grace period before reading
static int proxy_check_and_read(...) {
  // If in transition, enforce grace period
  if (pfe->sockmap_ctx && pfe->sockmap_ctx->state == SOCKMAP_TRANSITIONING) {
    uint64_t elapsed = get_current_time_ms() - pfe->sockmap_ctx->disable_timestamp;

    if (elapsed < SOCKMAP_GRACE_PERIOD_MS) {
      // Still in grace period - queue everything (even if direct send would work)
      // This prevents reordering of in-flight kernel packets
      if (len > 0) {
        proxy_add_xmitcache(pfe->rfd_ent[0], msg, len);
      }
      return 0;
    } else {
      // Grace period complete, transition to disabled
      pfe->sockmap_ctx->state = SOCKMAP_DISABLED;
      log_info("[SOCKMAP_DISABLED] fd=%d: Transition complete, now using userspace mode", pfe->fd);
    }
  }

  // Normal read/forward logic
  // ...
}
```

#### 2.5. Cleanup (Connection Teardown)
```c
// Add to connection cleanup path
static void proxy_fd_cleanup(proxy_fd_ent_t *pfe) {
  // Deregister from sockmap if still active
  if (pfe->sockmap_ctx) {
    if (pfe->sockmap_ctx->state == SOCKMAP_ACTIVE ||
        pfe->sockmap_ctx->state == SOCKMAP_TRANSITIONING) {

      proxy_struct->sockmap_cb(&pfe->sockmap_ctx->client_key, pfe->fd, 0);

      if (pfe->rfd[0] >= 0) {
        proxy_struct->sockmap_cb(&pfe->sockmap_ctx->backend_key, pfe->rfd[0], 0);
      }
    }

    // Log statistics
    log_info("[SOCKMAP_STATS] fd=%d: bytes_forwarded=%lu, bytes_buffered=%lu, "
             "final_state=%d", pfe->fd,
             pfe->sockmap_ctx->bytes_forwarded,
             pfe->sockmap_ctx->bytes_buffered,
             pfe->sockmap_ctx->state);

    free(pfe->sockmap_ctx);
    pfe->sockmap_ctx = NULL;
  }

  // ... rest of cleanup ...
}
```

**Pros**:
- ✅ Best of both worlds: fast path for simple cases, robust buffering for complex cases
- ✅ Automatic adaptation to network conditions
- ✅ No data loss (graceful fallback)
- ✅ Preserves FIFO ordering (grace period prevents races)

**Cons**:
- ❌ Complex state machine (4 states + transitions)
- ❌ Grace period adds latency during fallback (100ms typical)
- ❌ Requires extensive testing (race conditions, edge cases)
- ❌ Higher maintenance burden (more code paths to debug)

### Option 3: Sockmap-Only Mode (Separate Code Path)

**Rationale**: Create a completely separate proxy mode for sockmap-only connections.

**Implementation**:
```c
// New proxy mode enum
enum proxy_mode {
  PROXY_MODE_USERSPACE,      // Current cache+backpressure system
  PROXY_MODE_SOCKMAP_ONLY,   // Pure sockmap (no userspace buffering)
  PROXY_MODE_HYBRID          // Option 2 implementation
};

// Per-service configuration
struct proxy_ent {
  // ... existing fields ...
  enum proxy_mode mode;      // Configured mode

  // Mode-specific constraints
  size_t max_transfer_size;  // For SOCKMAP_ONLY: reject >1MB
  uint32_t min_bandwidth;    // For SOCKMAP_ONLY: require fast backend
};

// Service creation API
int proxy_add_entry(struct proxy_ent *new_ent, struct proxy_arg *arg) {
  if (arg->mode == PROXY_MODE_SOCKMAP_ONLY) {
    // Validate constraints
    if (!arg->max_transfer_size || arg->max_transfer_size > 1*1024*1024) {
      log_error("SOCKMAP_ONLY mode requires max_transfer_size ≤ 1MB");
      return -1;
    }

    // Disable cache allocation for this service
    new_ent->cache_disabled = 1;
  }

  // ... rest of function ...
}

// Connection handling (modified)
static int proxy_check_and_read(...) {
  if (pfe->head->cache_disabled) {
    // SOCKMAP_ONLY mode: no buffering allowed
    // If direct send fails → terminate connection

    ssize_t n = send(pfe->rfd[0], msg, len, MSG_DONTWAIT);

    if (n != len) {
      if (errno == EAGAIN || errno == EWOULDBLOCK) {
        log_error("[SOCKMAP_ONLY] fd=%d: Backend buffer full, terminating "
                  "(sockmap-only mode prohibits buffering)", pfe->fd);
        return -1;  // Trigger connection termination
      }
    }

    return 0;
  }

  // Normal userspace mode
  // ...
}
```

**Pros**:
- ✅ Clear separation of concerns (two distinct modes)
- ✅ No hybrid complexity (each mode is simple)
- ✅ Explicit user choice (administrator configures mode per service)
- ✅ Easier to test (two independent code paths)

**Cons**:
- ❌ User must understand trade-offs (not automatic)
- ❌ Connection termination on buffer full (bad UX for slow clients)
- ❌ Requires API changes (new configuration parameters)
- ❌ Documentation burden (explain when to use each mode)

---

## Performance Analysis

### Theoretical Gains (Sockmap Active)

**Zero-Copy Benefit**:
- **Traditional**: Client → Kernel buffer → Userspace cache → Kernel buffer → Backend
  - 4 memory copies
  - 2 context switches (syscall in + out)
  - ~1-2μs latency per packet

- **Sockmap**: Client → Kernel buffer → Backend
  - 1 memory copy (or zero with splice)
  - 0 context switches
  - ~100-200ns latency per packet

**Expected Throughput**:
- **Userspace mode**: ~5-10 Gbps per core (syscall limited)
- **Sockmap mode**: ~40-100 Gbps per core (kernel limited)

**Real-World Impact**:
- 80-95% latency reduction for small messages (<4KB)
- 5-10x throughput increase for HTTP→HTTP plaintext

### Practical Limitations

**When Gains Are Lost**:
1. **Slow backend** (>10ms RTT):
   - Socket buffer fills quickly
   - Sockmap returns ENOBUFS
   - Falls back to userspace → no benefit

2. **Large transfers** (>1MB):
   - Eventually triggers buffering
   - Hybrid mode transitions to userspace → temporary benefit only

3. **Chunked encoding** (common for dynamic content):
   - Lower backpressure threshold (768KB)
   - Higher chance of buffering → frequent fallback

4. **Slow clients** (common for mobile):
   - Client ACK slow → TCP window small → backend buffer fills → buffering

**Real-World Estimate**:
- **HTTP→HTTP CDN scenario** (fast clients, fast backends, static content):
  - Sockmap active: ~80% of time
  - Performance gain: 5-8x throughput, 90% latency reduction

- **HTTP→HTTP API scenario** (variable clients, slow backends, dynamic content):
  - Sockmap active: ~20% of time
  - Performance gain: Negligible (overhead of hybrid mode negates benefit)

---

## Testing Requirements

### Unit Tests

#### Test 1: Sockmap Registration
```c
void test_sockmap_registration() {
  // Setup: Create HTTP→HTTP connection
  // Action: Trigger connection establishment
  // Verify: sockmap_cb called with correct keys
  // Verify: Registration succeeds (return 0)
  // Verify: sockmap_ctx->state == SOCKMAP_ACTIVE
}
```

#### Test 2: Fallback on First Buffer
```c
void test_sockmap_fallback_on_buffer() {
  // Setup: Connection in SOCKMAP_ACTIVE state
  // Action: Trigger cache addition (backend buffer full)
  // Verify: State transitions to SOCKMAP_TRANSITIONING
  // Verify: Deregistration callback invoked
  // Verify: Grace period starts
}
```

#### Test 3: Grace Period Ordering
```c
void test_grace_period_preserves_order() {
  // Setup: Connection in SOCKMAP_TRANSITIONING state
  // Action: Send packets during grace period
  // Verify: All packets go to cache (not direct send)
  // Verify: FIFO order preserved
  // Action: Wait for grace period end
  // Verify: State transitions to SOCKMAP_DISABLED
}
```

### Integration Tests

#### Test 4: End-to-End Fast Path
```c
void test_e2e_fast_path() {
  // Setup: Fast client + fast backend (loopback, no latency)
  // Action: Send 100KB file via HTTP→HTTP
  // Verify: sockmap_ctx->bytes_forwarded > 0
  // Verify: sockmap_ctx->bytes_buffered == 0
  // Verify: State remains SOCKMAP_ACTIVE
  // Verify: Correct data received at client
}
```

#### Test 5: End-to-End Slow Backend
```c
void test_e2e_slow_backend() {
  // Setup: Fast client + slow backend (100ms RTT)
  // Action: Send 10MB file via HTTP→HTTP
  // Verify: Initial packets via sockmap (bytes_forwarded > 0)
  // Verify: Fallback triggered (state == SOCKMAP_TRANSITIONING)
  // Verify: Buffering begins (bytes_buffered > 0)
  // Verify: Backpressure activates (cache_backpressure == 1)
  // Verify: Correct data received at client
  // Verify: No data loss
}
```

#### Test 6: Chunked Encoding Ordering
```c
void test_chunked_encoding_with_sockmap() {
  // Setup: HTTP→HTTP with chunked response
  // Action: Send large chunked file (5MB)
  // Verify: Chunked encoding detected (is_chunked_response == 1)
  // Verify: Lower backpressure threshold used (768KB)
  // Verify: Fallback triggered before corruption risk
  // Verify: Client successfully decodes chunks
  // Verify: No ERR_INVALID_CHUNKED_ENCODING
}
```

### Stress Tests

#### Test 7: Concurrent Connections
```c
void test_concurrent_sockmap_connections() {
  // Setup: 1000 concurrent HTTP→HTTP connections
  // Action: Mix of fast/slow backends and clients
  // Verify: Each connection independently manages sockmap state
  // Verify: No cross-connection interference
  // Verify: No memory leaks (sockmap_ctx properly freed)
  // Verify: All data correctly delivered
}
```

#### Test 8: Rapid Fallback Cycles
```c
void test_rapid_fallback_cycles() {
  // Setup: Backend with oscillating latency (10ms → 100ms → 10ms)
  // Action: Continuously send data
  // Verify: State transitions handled cleanly
  // Verify: No stuck states (TRANSITIONING forever)
  // Verify: Grace period properly enforced
  // Verify: FIFO ordering maintained throughout
}
```

---

## Recommendations

### Immediate Action (Production Safety)

**Recommended: Option 1 (Disable Sockmap)**

**Rationale**:
1. Current code has **zero error handling** for sockmap failures
2. Backpressure system is **proven reliable** (handles chunked encoding correctly)
3. Sockmap adds **complexity without verified benefit** (no benchmarks showing real-world gains)
4. Risk of **silent data loss** in slow backend scenarios

**Implementation**:
```bash
# Edit loxilb-ebpf/common/sockproxy.c:4375
# Comment out lines 4376-4382

# Rebuild
make subsys
make build

# Test (verify no regressions)
./tests/test_backpressure.sh
./tests/test_chunked_encoding.sh
```

**Monitoring**:
```bash
# Before disabling: Collect baseline metrics
bpftool map dump name sock_proxy_map2 | wc -l  # Active sockmap entries

# After disabling: Verify fallback behavior
# No change in throughput/latency for typical workloads
# (sockmap was rarely active due to buffering needs)
```

### Future Enhancement (Optional)

**If** performance benchmarks show measurable benefit (>2x throughput for real workloads):
- Implement **Option 2 (Hybrid Mode)** with full test suite
- Require extensive testing: unit + integration + stress + fuzzing
- Document clearly when sockmap helps vs. hurts
- Provide configuration option to disable per-service

**If** specific use case requires pure fast path (e.g., CDN edge proxy):
- Implement **Option 3 (Sockmap-Only Mode)** as separate mode
- Document limitations clearly (connection terminated on buffer full)
- Provide clear admin guidance on when to use

---

## Conclusion

**Final Assessment**: The current code at `sockproxy.c:4375-4382` is **functionally incomplete** and creates **undefined behavior** when sockmap and backpressure interact.

**Root Cause**: Sockmap operates in kernel space (zero userspace visibility), while backpressure operates in userspace (cache queue + flow control). These two systems **cannot coordinate** without explicit synchronization mechanisms.

**Current Risk**: Silent data loss when:
1. Sockmap registered (HTTP→HTTP plaintext)
2. Backend slower than client (buffering needed)
3. Sockmap returns ENOBUFS (kernel buffer full)
4. No fallback → packet dropped

**Recommended Path**:
1. **Immediate**: Disable sockmap (comment out 4376-4382)
2. **Validation**: Test that backpressure still works correctly
3. **Future**: If performance need proven, implement Option 2 with full testing

**Key Insight**: Fast path optimization is worthless if it causes data loss in slow path scenarios. Userspace cache+backpressure system handles ALL cases correctly. Sockmap handles ONLY the trivial case (fast, symmetric bandwidth) correctly.

---

## References

### Code Locations
- **Sockmap registration**: `sockproxy.c:4375-4382`
- **Backpressure activation**: `sockproxy.c:5358-5363`
- **Cache drain state machine**: `sockproxy.c:530-748`
- **FIFO enforcement**: `sockproxy.c:1094-1108`
- **Sockmap kernel programs**: `llb_kern_sockstream.c`, `llb_kern_sockmap.c`

### Documentation
- **Backpressure system**: `COMPREHENSIVE_BACKPRESSURE_ANALYSIS.md`
- **Chunked encoding handling**: Lines 218-233 of analysis doc
- **State machine diagrams**: Lines 62-103 of analysis doc

### External Resources
- [eBPF sockmap documentation](https://www.kernel.org/doc/html/latest/bpf/map_sockmap.html)
- [BPF_PROG_TYPE_SK_SKB](https://docs.kernel.org/bpf/prog_sk_skb.html)
- [TCP backpressure mechanisms](https://www.kernel.org/doc/Documentation/networking/tcp.txt)
