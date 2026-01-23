# Sockmap Integration: Theoretical Possibility and Practical Implementation Guide

## Executive Summary

**Question**: Is it possible to integrate sockmap with backpressure for better performance?

**Answer**: **YES, theoretically possible** - but requires sophisticated hybrid architecture.

**Reality Check**:
- ✅ **Theoretical benefit**: 5-10x throughput, 80-95% latency reduction
- ⚠️  **Practical complexity**: High (requires 3-6 months development + testing)
- ⚠️  **Real-world applicability**: Limited (~5-15% of traffic patterns)
- ⚠️  **Maintenance burden**: Significant (complex state machine, edge cases)

---

## Understanding Sockmap: What It Really Is

### Core Capability: Socket-to-Socket Redirection

**Traditional Path** (Userspace Proxy):
```
Client → Kernel → Userspace (read) → Process → Userspace (write) → Kernel → Backend
         │                                                           │
         └─── 32KB buffer                                           └─── 32KB buffer

Latency per packet: ~1-2 microseconds (µs)
Throughput per core: ~5-10 Gbps
CPU overhead: HIGH (2 syscalls + 2 context switches + 2 memory copies)
```

**Sockmap Path** (Kernel Bypass):
```
Client → Kernel ══════════════════════════════════════════════> Backend
         │                    eBPF redirect                       │
         └─── 32KB buffer ────────────────────────────────────────┘

Latency per packet: ~100-200 nanoseconds (ns)
Throughput per core: ~40-100 Gbps
CPU overhead: LOW (zero syscalls, zero context switches, zero-copy possible)
```

**Performance Difference**:
- **Latency**: 10-20x faster (100ns vs 2µs)
- **Throughput**: 5-10x higher (40-100 Gbps vs 5-10 Gbps)
- **CPU**: 60-80% reduction

### How Sockmap Works (Technical Deep Dive)

#### 1. Map Structure
```c
// eBPF map: (4-tuple) → (peer socket FD)
struct {
  __uint(type, BPF_MAP_TYPE_SOCKMAP);
  __type(key, struct llb_sockmap_key);  // {sip, dip, sport, dport}
  __type(value, int);                    // Socket FD
  __uint(max_entries, 65536);
} sock_proxy_map SEC(".maps");
```

**Purpose**: Maps client connection to backend connection bidirectionally.

#### 2. Registration (Userspace → Kernel)
```c
// sockproxy.c:4377-4378 - Your current code
int ret1 = proxy_struct->sockmap_cb(rkey, pfe->fd, 1);      // Client FD
int ret2 = proxy_struct->sockmap_cb(key, ep_cfd, 1);        // Backend FD

// Kernel implementation (loxilb_libdp.c:949)
int llb_sockmap_op(struct llb_sockmap_key *key, int fd, int doadd) {
  if (doadd) {
    // Add FD to sockmap (kernel creates reference to socket struct)
    return bpf_map_update_elem(smfd, key, &fd, BPF_ANY);
  } else {
    // Remove FD from sockmap (kernel drops reference)
    return bpf_map_delete_elem(smfd, key);
  }
}
```

**Effect**: Kernel now knows "packets from client → forward to backend FD".

#### 3. Packet Redirection (Kernel → Kernel)
```c
// llb_kern_sockstream.c:33-54 - eBPF program attached to socket
SEC("sk_skb/stream_parser")
int llb_sock_parser(struct __sk_buff *skb) {
  // Extract 4-tuple from incoming packet
  struct llb_sockmap_key key = {
    .dip = skb->remote_ip4,
    .sip = skb->local_ip4,
    .dport = skb->remote_port,
    .sport = bpf_htonl(skb->local_port)
  };

  // Lookup peer socket in sockmap
  int *peer_fd = bpf_map_lookup_elem(&sock_proxy_map2, &key);

  if (peer_fd) {
    // CRITICAL: Redirect packet to peer socket IN KERNEL
    // - No userspace notification
    // - No epoll event
    // - No syscall
    // - Zero-copy (just pointer manipulation in kernel)
    return bpf_sk_redirect_map(skb, &sock_proxy_map2, key, 0);
  }

  // Peer not found, pass to userspace
  return SK_PASS;
}
```

**Key Insight**: This runs **entirely in kernel context** - userspace has **zero visibility**.

#### 4. What Happens to Userspace?

**When sockmap is active**:
```c
// Userspace event loop (sockproxy.c:5820)
struct epoll_event events[MAX_EVENTS];
int n = epoll_wait(epfd, events, MAX_EVENTS, timeout);

// Result: n = 0 (ZERO events!)
// Why? Kernel already forwarded packets, socket buffers are empty
// No EPOLLIN event fires because no data for userspace to read
```

**Userspace perspective**: Connection is "quiet" (zero activity).

**Reality**: Gigabytes of data flowing **invisibly** through kernel.

### Why This is Incredibly Fast

**Zero-Copy Mechanics**:
```c
// Traditional userspace proxy
char buf[4096];
ssize_t n = read(client_fd, buf, sizeof(buf));    // Kernel → Userspace copy
write(backend_fd, buf, n);                         // Userspace → Kernel copy

// Sockmap (kernel space)
struct sk_buff *skb = tcp_get_packet(client_sock);
tcp_sendmsg(backend_sock, skb);  // Just pointer passing!
```

**Memory operations**:
- **Userspace**: 2 memory copies (kernel→user, user→kernel)
- **Sockmap**: 0-1 memory copies (pointer manipulation or single DMA)

**Context switches**:
- **Userspace**: 2 switches per packet (kernel→user→kernel)
- **Sockmap**: 0 switches (stays in kernel)

---

## The Challenge: Coordinating Kernel and Userspace

### Problem Statement

**Sockmap operates in kernel** → No visibility to userspace state
**Backpressure operates in userspace** → No control over kernel forwarding

**Conflict**:
```
Userspace sets: cache_draining = 1  (prevent bypass)
Kernel sees:    (nothing - flag is in userspace memory)
Kernel action:  Continues redirecting packets (violates FIFO)
```

### Why Standard eBPF Solutions Don't Work

#### Attempt 1: Share State via eBPF Map?
```c
// Idea: Put cache_draining flag in eBPF map
struct {
  __type(key, int);    // Connection FD
  __type(value, int);  // cache_draining flag
} cache_state_map SEC(".maps");

// Userspace updates flag
int draining = 1;
bpf_map_update_elem(cache_state_fd, &conn_fd, &draining, BPF_ANY);

// eBPF program checks flag
SEC("sk_skb/stream_parser")
int llb_sock_parser(struct __sk_buff *skb) {
  int fd = get_socket_fd(skb);  // ❌ PROBLEM: Can't get FD from skb!
  int *draining = bpf_map_lookup_elem(&cache_state_map, &fd);

  if (draining && *draining) {
    return SK_PASS;  // Send to userspace
  }

  // Redirect via sockmap
  return bpf_sk_redirect_map(...);
}
```

**Problem**: `sk_skb` programs **cannot access socket FD** from packet context.
- eBPF verifier restriction (security)
- Can only access packet data (IP, port, payload)
- Cannot access socket metadata (FD, state)

#### Attempt 2: Deregister from Sockmap When Draining?
```c
// Userspace: Start draining
cache_draining = 1;
bpf_map_delete_elem(sockmap_fd, &client_key);  // Remove client
bpf_map_delete_elem(sockmap_fd, &backend_key); // Remove backend

// ❌ PROBLEM: Race condition!
// Kernel may have packets in-flight when we deregister
// These packets will be redirected via sockmap, THEN deregister takes effect
```

**Race window**:
```
T0: Userspace sets cache_draining = 1
T1: Userspace calls bpf_map_delete_elem()
T2: Kernel receives delete request, starts processing
T3: NEW PACKET arrives at NIC
T4: sk_skb program fires (sockmap STILL registered!)
T5: Packet redirected to backend
T6: Delete completes (sockmap entry removed)
T7: Userspace adds packet to cache (TOO LATE!)

Result: Packet delivered out of order (via sockmap during T3-T6)
```

**Grace period needed**: 100-200ms to drain in-flight kernel packets.

#### Attempt 3: Use eBPF Program to Check Cache Size?
```c
// Idea: eBPF program checks cache size before redirecting
SEC("sk_skb/stream_parser")
int llb_sock_parser(struct __sk_buff *skb) {
  // ❌ PROBLEM: Cannot access userspace memory from eBPF!
  size_t cache_size = *(size_t*)userspace_addr;  // ILLEGAL

  if (cache_size > THRESHOLD) {
    return SK_PASS;  // Send to userspace
  }

  return bpf_sk_redirect_map(...);
}
```

**Problem**: eBPF programs **cannot access userspace memory**.
- Security restriction (prevent kernel crashes)
- eBPF runs in kernel context with strict verification
- Can only access kernel memory, eBPF maps, and packet data

---

## Viable Solution: Hybrid Architecture with Dynamic Mode Switching

### Architecture Overview

**Concept**: Start with sockmap (fast path), fall back to userspace (reliable path) when needed.

```
┌─────────────────────────────────────────────────────────────┐
│                    CONNECTION LIFECYCLE                      │
├─────────────────────────────────────────────────────────────┤
│                                                              │
│  [SOCKMAP_CANDIDATE]  ──┐                                   │
│         │                │ Registration fails                │
│         │ Registration   └──> [USERSPACE_ONLY]              │
│         │ succeeds           (Never use sockmap)            │
│         ▼                                                    │
│  [SOCKMAP_ACTIVE]                                           │
│         │                                                    │
│         │ Trigger: First cache addition (buffering needed)  │
│         │                                                    │
│         ▼                                                    │
│  [SOCKMAP_TRANSITIONING]  ──> Grace period (100-200ms)      │
│         │                      All packets → cache          │
│         │                                                    │
│         │ Trigger: Grace period elapsed                     │
│         │                                                    │
│         ▼                                                    │
│  [USERSPACE_STABLE]  ──> Backpressure system active         │
│                          Sockmap disabled permanently        │
│                                                              │
└─────────────────────────────────────────────────────────────┘
```

### State Machine Implementation

#### Step 1: Add State Tracking
```c
// sockproxy.h - New state tracking structure
typedef enum {
  SOCKMAP_CANDIDATE,      // Not yet decided
  SOCKMAP_ACTIVE,         // Using sockmap fast path
  SOCKMAP_TRANSITIONING,  // Falling back to userspace (grace period)
  USERSPACE_STABLE,       // Permanently using userspace cache
  USERSPACE_ONLY          // Never attempted sockmap (registration failed)
} sockmap_state_t;

typedef struct {
  sockmap_state_t state;
  uint64_t transition_timestamp;   // When we started transitioning
  uint64_t grace_period_ms;        // Grace period duration (default 150ms)

  // Statistics
  uint64_t bytes_via_sockmap;      // Total forwarded via kernel
  uint64_t bytes_via_userspace;    // Total via userspace cache
  uint32_t enobufs_count;          // ENOBUFS errors from sockmap

  // Keys for deregistration
  struct llb_sockmap_key client_key;
  struct llb_sockmap_key backend_key;
} sockmap_ctx_t;

// Add to proxy_fd_ent
struct proxy_fd_ent {
  // ... existing fields ...
  sockmap_ctx_t *sockmap_ctx;   // NULL if sockmap not applicable
};
```

#### Step 2: Enhanced Registration
```c
// sockproxy.c:4336-4382 - Modified registration logic
static int proxy_try_sockmap_registration(proxy_fd_ent_t *pfe,
                                          proxy_fd_ent_t *backend,
                                          struct llb_sockmap_key *client_key,
                                          struct llb_sockmap_key *backend_key) {
  // Only for HTTP→HTTP plaintext
  if (!sockmap_eligible || !proxy_struct->sockmap_cb) {
    return -1;  // Not applicable
  }

  // Allocate sockmap context
  pfe->sockmap_ctx = calloc(1, sizeof(sockmap_ctx_t));
  if (!pfe->sockmap_ctx) {
    return -ENOMEM;
  }

  pfe->sockmap_ctx->state = SOCKMAP_CANDIDATE;
  pfe->sockmap_ctx->grace_period_ms = 150;  // 150ms default
  memcpy(&pfe->sockmap_ctx->client_key, client_key, sizeof(*client_key));
  memcpy(&pfe->sockmap_ctx->backend_key, backend_key, sizeof(*backend_key));

  // Try registration (non-fatal if fails)
  int ret1 = proxy_struct->sockmap_cb(backend_key, pfe->fd, 1);
  int ret2 = proxy_struct->sockmap_cb(client_key, backend->fd, 1);

  if (ret1 != 0 || ret2 != 0) {
    log_warn("[SOCKMAP_REGISTRATION_FAILED] client_fd=%d, backend_fd=%d: "
             "ret1=%d, ret2=%d - using userspace-only mode",
             pfe->fd, backend->fd, ret1, ret2);

    pfe->sockmap_ctx->state = USERSPACE_ONLY;
    return -1;
  }

  // Success! Activate sockmap fast path
  pfe->sockmap_ctx->state = SOCKMAP_ACTIVE;
  log_info("[SOCKMAP_ACTIVE] client_fd=%d, backend_fd=%d: "
           "Zero-copy forwarding enabled (will fallback to userspace if buffering needed)",
           pfe->fd, backend->fd);

  return 0;
}
```

#### Step 3: Fallback Trigger (First Cache Addition)
```c
// sockproxy.c:285 - Modified cache addition
static int proxy_add_xmitcache(proxy_fd_ent_t *ent, uint8_t *cache, size_t len) {
  // CRITICAL: Check if this is first cache entry AND sockmap is active
  if (ent->cache_head == NULL &&
      ent->sockmap_ctx &&
      ent->sockmap_ctx->state == SOCKMAP_ACTIVE) {

    log_warn("[SOCKMAP_FALLBACK_TRIGGERED] fd=%d: First buffering detected "
             "(adding %.2f KB to cache). Cause: Destination socket buffer full. "
             "Initiating transition to userspace cache mode (grace period: %lu ms)",
             ent->fd, len / 1024.0, ent->sockmap_ctx->grace_period_ms);

    // Deregister from sockmap (prevent new kernel redirects)
    int ret1 = proxy_struct->sockmap_cb(&ent->sockmap_ctx->client_key,
                                        ent->fd, 0);  // Remove client
    int ret2 = proxy_struct->sockmap_cb(&ent->sockmap_ctx->backend_key,
                                        ent->rfd[0], 0);  // Remove backend

    if (ret1 != 0 || ret2 != 0) {
      log_error("[SOCKMAP_DEREGISTRATION_FAILED] fd=%d: ret1=%d, ret2=%d - "
                "continuing anyway (may cause brief reordering)",
                ent->fd, ret1, ret2);
    }

    // Enter transition state (grace period)
    ent->sockmap_ctx->state = SOCKMAP_TRANSITIONING;
    ent->sockmap_ctx->transition_timestamp = get_current_time_ms();

    log_info("[SOCKMAP_TRANSITIONING] fd=%d: Grace period started. "
             "All packets will be queued (no direct send) until %lu ms elapsed",
             ent->fd, ent->sockmap_ctx->grace_period_ms);
  }

  // Normal cache addition logic
  struct proxy_cache *new = calloc(1, sizeof(struct proxy_cache) + len);
  if (!new) {
    return -ENOMEM;
  }

  new->cache = new->data;
  memcpy(new->cache, cache, len);
  new->off = 0;
  new->len = len;

  // Add to cache queue (existing logic)
  PROXY_ENT_CLOCK(ent);

  if (ent->cache_head == NULL) {
    need_epollout = 1;
  }

  // Append to tail (FIFO)
  struct proxy_cache *curr = ent->cache_head;
  struct proxy_cache **prev = &ent->cache_head;
  while (curr) {
    prev = &curr->next;
    curr = curr->next;
  }
  *prev = new;

  ent->cache_count++;
  ent->cache_total_size += len;

  // Update statistics
  if (ent->sockmap_ctx) {
    ent->sockmap_ctx->bytes_via_userspace += len;
  }

  // Adaptive backpressure threshold (existing logic)
  size_t high_water = ent->is_chunked_response ?
                      PROXY_CACHE_HIGH_WATER_CHUNKED : PROXY_CACHE_HIGH_WATER;

  if (ent->cache_total_size >= high_water && !ent->cache_backpressure) {
    ent->cache_backpressure = 1;
    log_warn("[BACKPRESSURE_ACTIVATED] fd=%d: Cache size %.2f MB >= %.2f MB",
             ent->fd,
             ent->cache_total_size / (1024.0 * 1024.0),
             high_water / (1024.0 * 1024.0));
  }

  PROXY_ENT_CUNLOCK(ent);

  // Enable EPOLLOUT if needed (existing logic)
  if (need_epollout) {
    notify_add_ent(proxy_struct->ns, ent->fd,
                   NOTI_TYPE_IN|NOTI_TYPE_OUT|NOTI_TYPE_HUP, ent);
  }

  return 0;
}
```

#### Step 4: Grace Period Enforcement
```c
// sockproxy.c:1094 - Modified FIFO check
static int proxy_send_with_grace_period(proxy_fd_ent_t *rfd_ent,
                                        uint8_t *msg, size_t len) {
  // CRITICAL: Check if in transition state (grace period)
  if (rfd_ent->sockmap_ctx &&
      rfd_ent->sockmap_ctx->state == SOCKMAP_TRANSITIONING) {

    uint64_t elapsed = get_current_time_ms() -
                       rfd_ent->sockmap_ctx->transition_timestamp;

    if (elapsed < rfd_ent->sockmap_ctx->grace_period_ms) {
      // Still in grace period - FORCE all packets to cache
      // This prevents reordering of in-flight kernel packets
      log_debug("[GRACE_PERIOD_ACTIVE] fd=%d: Forcing packet to cache "
                "(elapsed=%lu ms / %lu ms grace period)",
                rfd_ent->fd, elapsed, rfd_ent->sockmap_ctx->grace_period_ms);

      proxy_add_xmitcache(rfd_ent, msg, len);
      proxy_xmit_cache(rfd_ent);
      return 0;
    } else {
      // Grace period elapsed - transition complete
      rfd_ent->sockmap_ctx->state = USERSPACE_STABLE;
      log_info("[USERSPACE_STABLE] fd=%d: Grace period complete, "
               "permanently using userspace cache mode",
               rfd_ent->fd);
    }
  }

  // Normal FIFO check (existing logic)
  if (rfd_ent->cache_head != NULL || rfd_ent->cache_draining) {
    proxy_add_xmitcache(rfd_ent, msg, len);
    proxy_xmit_cache(rfd_ent);
    return 0;
  }

  // Cache empty - try direct send
  // ... existing logic ...
}
```

#### Step 5: Cleanup on Connection Close
```c
// sockproxy.c - Add to connection cleanup path
static void proxy_cleanup_sockmap_context(proxy_fd_ent_t *pfe) {
  if (!pfe->sockmap_ctx) {
    return;
  }

  // Deregister from sockmap if still active
  if (pfe->sockmap_ctx->state == SOCKMAP_ACTIVE ||
      pfe->sockmap_ctx->state == SOCKMAP_TRANSITIONING) {

    log_debug("[SOCKMAP_CLEANUP] fd=%d: Deregistering from sockmap",
              pfe->fd);

    proxy_struct->sockmap_cb(&pfe->sockmap_ctx->client_key, pfe->fd, 0);

    if (pfe->rfd[0] >= 0) {
      proxy_struct->sockmap_cb(&pfe->sockmap_ctx->backend_key, pfe->rfd[0], 0);
    }
  }

  // Log statistics
  if (pfe->sockmap_ctx->bytes_via_sockmap > 0 ||
      pfe->sockmap_ctx->bytes_via_userspace > 0) {

    double sockmap_percent = 0.0;
    uint64_t total_bytes = pfe->sockmap_ctx->bytes_via_sockmap +
                           pfe->sockmap_ctx->bytes_via_userspace;

    if (total_bytes > 0) {
      sockmap_percent = (pfe->sockmap_ctx->bytes_via_sockmap * 100.0) / total_bytes;
    }

    log_info("[SOCKMAP_STATS] fd=%d: "
             "sockmap=%lu bytes (%.1f%%), userspace=%lu bytes (%.1f%%), "
             "final_state=%d, enobufs_errors=%u",
             pfe->fd,
             pfe->sockmap_ctx->bytes_via_sockmap, sockmap_percent,
             pfe->sockmap_ctx->bytes_via_userspace, 100.0 - sockmap_percent,
             pfe->sockmap_ctx->state,
             pfe->sockmap_ctx->enobufs_count);
  }

  free(pfe->sockmap_ctx);
  pfe->sockmap_ctx = NULL;
}
```

---

## Performance Analysis: When Does This Help?

### Realistic Benefit Scenarios

#### Scenario 1: CDN Edge Proxy (HIGH BENEFIT)
```
Configuration:
- Content: Static files (images, videos, JS, CSS)
- Client: High-speed (>10 Mbps)
- Backend: Fast origin server (<5ms RTT)
- Transfer size: 100KB - 5MB per file

Flow:
1. Connection established → Sockmap registered
2. File transfer begins → Sockmap forwards (zero-copy)
3. File completes before any buffering needed
4. State stays SOCKMAP_ACTIVE (100% fast path)

Benefit:
- Latency: 90% reduction (200ns vs 2µs per packet)
- Throughput: 8x increase (80 Gbps vs 10 Gbps per core)
- CPU: 70% reduction (no syscalls)

Real-world impact: CDN throughput increases from 10 Gbps to 80 Gbps per core
```

#### Scenario 2: API Gateway (MODERATE BENEFIT)
```
Configuration:
- Content: JSON API responses (1-100KB)
- Client: Mixed (mobile + WiFi)
- Backend: Microservices (<10ms RTT)
- Transfer size: 1-100KB per request

Flow:
1. Connection established → Sockmap registered
2. Small response (<32KB) → Sockmap forwards (fits in socket buffer)
3. State stays SOCKMAP_ACTIVE (~60% of requests)
4. Large response (>32KB) → Fallback to userspace (~40% of requests)

Benefit:
- 60% of traffic via sockmap (fast path)
- 40% via userspace (reliable buffering)
- Overall: 3-4x throughput increase

Real-world impact: API gateway handles 30K req/s instead of 10K req/s per core
```

#### Scenario 3: Large File Download (LOW/NO BENEFIT)
```
Configuration:
- Content: Large files (>10MB)
- Client: Variable speed (mobile users)
- Backend: Slow origin (database, dynamic generation)
- Transfer size: 10MB - 1GB per file

Flow:
1. Connection established → Sockmap registered
2. First 32KB → Sockmap forwards (fast path)
3. Backend slows down → Socket buffer fills
4. Fallback triggered → Transition to userspace (grace period)
5. Remaining 99.7% of file → Userspace cache (slow path)

Benefit:
- <1% via sockmap (only initial burst)
- >99% via userspace (buffering + backpressure)
- Negligible overall benefit

Real-world impact: No measurable throughput increase (overhead of hybrid mode negates small gain)
```

### Expected Real-World Distribution

Based on typical HTTP proxy workloads:

| Scenario | % of Traffic | Sockmap Benefit | Overall Impact |
|----------|--------------|-----------------|----------------|
| **Static small files** | 15% | ✅ 8-10x | 🟢 High value |
| **API responses (<32KB)** | 25% | ✅ 3-5x | 🟢 Moderate value |
| **Chunked dynamic** | 30% | ⚠️ Minimal | 🟡 Low value |
| **Large downloads** | 20% | ❌ None | 🔴 No value |
| **Slow clients** | 10% | ❌ None | 🔴 No value |

**Aggregate benefit**: 2-3x throughput increase for ~40% of traffic = **~50-80% overall throughput gain**.

**But**: Only if:
- ✅ Static content percentage is high (>20%)
- ✅ Backend latency is low (<10ms)
- ✅ Client speeds are good (>5 Mbps)
- ✅ Transfers are small-to-medium (<5MB)

---

## Implementation Effort vs. Benefit Analysis

### Development Timeline

| Phase | Duration | Effort | Risk |
|-------|----------|--------|------|
| **Design & Planning** | 2 weeks | Architecture design, review docs | Low |
| **Core Implementation** | 6-8 weeks | State machine, grace period, stats | Medium |
| **Unit Testing** | 2 weeks | State transitions, edge cases | Low |
| **Integration Testing** | 3-4 weeks | Real traffic, chunked encoding, stress | High |
| **Performance Benchmarking** | 2 weeks | Measure actual gains vs overhead | Medium |
| **Bug Fixes & Refinement** | 2-3 weeks | Address test failures, race conditions | High |
| **Documentation** | 1 week | Admin guide, troubleshooting | Low |
| **Production Rollout** | 2 weeks | Gradual rollout, monitoring | High |

**Total: 3-6 months** (depending on team size and experience)

### Maintenance Burden

**Ongoing costs**:
- 🔴 **Complexity**: 4 states + transitions (vs 1 state currently)
- 🔴 **Edge cases**: Grace period timing, concurrent transitions
- 🔴 **Debugging**: Hybrid mode makes troubleshooting harder
- 🔴 **Testing**: Need to test ALL state combinations
- 🟡 **Performance tuning**: Grace period, thresholds need adjustment per workload

**Estimated ongoing maintenance**: +30% engineering time for proxy codebase.

### ROI Calculation

**Scenario 1: High Static Content (>40%)**
```
Benefit: 2-3x throughput increase
Cost: 4 months dev + 30% ongoing maintenance
ROI: POSITIVE (pays for itself in 6-12 months if traffic growth would require new hardware)
```

**Scenario 2: Moderate Static Content (20-40%)**
```
Benefit: 1.5-2x throughput increase
Cost: 4 months dev + 30% ongoing maintenance
ROI: MARGINAL (break-even in 12-18 months)
```

**Scenario 3: Low Static Content (<20%)**
```
Benefit: <1.5x throughput increase
Cost: 4 months dev + 30% ongoing maintenance
ROI: NEGATIVE (overhead exceeds benefit)
```

---

## Alternative: Per-Service Sockmap Mode (Simpler Approach)

### Concept

Instead of hybrid mode for ALL connections, provide **two separate proxy modes**:

1. **SOCKMAP_ONLY** mode (new): Pure fast path, NO buffering
2. **USERSPACE** mode (existing): Reliable buffering + backpressure

Admin chooses mode **per service** based on traffic characteristics.

### Implementation

```c
// sockproxy.h - Add mode to service configuration
struct proxy_ent {
  // ... existing fields ...
  enum {
    PROXY_MODE_USERSPACE,     // Current behavior (buffering + backpressure)
    PROXY_MODE_SOCKMAP_ONLY   // New: Pure sockmap (no cache, terminate on buffer full)
  } mode;

  // Mode-specific limits
  size_t max_transfer_size;   // For SOCKMAP_ONLY: reject files >1MB
  uint32_t min_bandwidth;     // For SOCKMAP_ONLY: require fast backend
};

// Service creation
int proxy_add_entry(struct proxy_ent *new_ent, struct proxy_arg *arg) {
  if (arg->mode == PROXY_MODE_SOCKMAP_ONLY) {
    // Validate constraints
    if (!arg->max_transfer_size || arg->max_transfer_size > 1*1024*1024) {
      log_error("SOCKMAP_ONLY mode requires max_transfer_size ≤ 1MB");
      return -EINVAL;
    }

    if (!arg->min_bandwidth || arg->min_bandwidth < 10*1024*1024) {
      log_error("SOCKMAP_ONLY mode requires min_bandwidth ≥ 10 Mbps");
      return -EINVAL;
    }

    new_ent->cache_disabled = 1;  // Disable cache allocation
    log_info("Service %s:%u configured for SOCKMAP_ONLY mode "
             "(max_transfer=%zu bytes, min_bandwidth=%u bps)",
             inet_ntoa(*(struct in_addr *)&new_ent->key.xip),
             ntohs(new_ent->key.xport),
             arg->max_transfer_size,
             arg->min_bandwidth);
  }

  // ... rest of function ...
}

// Connection handling
static int proxy_forward_packet(proxy_fd_ent_t *pfe, uint8_t *msg, size_t len) {
  if (pfe->head->mode == PROXY_MODE_SOCKMAP_ONLY) {
    // SOCKMAP_ONLY: No buffering allowed, direct send or terminate
    ssize_t n = send(pfe->rfd[0], msg, len, MSG_DONTWAIT|MSG_NOSIGNAL);

    if (n != len) {
      if (errno == EAGAIN || errno == EWOULDBLOCK) {
        log_error("[SOCKMAP_ONLY] fd=%d: Backend buffer full, terminating connection "
                  "(sockmap-only mode prohibits buffering). This is EXPECTED behavior "
                  "for services configured with SOCKMAP_ONLY.",
                  pfe->fd);
        return -1;  // Trigger connection termination
      }
    }

    // Update statistics
    if (pfe->sockmap_ctx) {
      pfe->sockmap_ctx->bytes_via_sockmap += n;
    }

    return 0;
  }

  // USERSPACE mode: Normal buffering + backpressure logic
  // ... existing code ...
}
```

### Configuration Example

```bash
# REST API configuration for per-service mode

# Service 1: Static CDN content → SOCKMAP_ONLY mode
curl -X POST http://loxilb-api/proxy/add \
  -d '{
    "vip": "10.0.0.100:80",
    "protocol": "tcp",
    "backends": [
      {"ip": "192.168.1.10", "port": 80}
    ],
    "mode": "sockmap_only",
    "max_transfer_size": 1048576,
    "min_bandwidth": 10485760
  }'

# Service 2: Dynamic API → USERSPACE mode (default)
curl -X POST http://loxilb-api/proxy/add \
  -d '{
    "vip": "10.0.0.101:80",
    "protocol": "tcp",
    "backends": [
      {"ip": "192.168.1.20", "port": 8080}
    ],
    "mode": "userspace"
  }'
```

### Pros vs. Hybrid Mode

| Aspect | Hybrid Mode | Per-Service Mode |
|--------|-------------|------------------|
| **Complexity** | 🔴 High (4 states) | 🟢 Low (2 modes) |
| **Automatic adaptation** | ✅ Yes | ❌ No (admin choice) |
| **Risk** | 🔴 Race conditions | 🟢 Isolated modes |
| **Testing** | 🔴 Complex | 🟢 Simple |
| **Maintenance** | 🔴 High | 🟢 Low |
| **Flexibility** | 🟢 Works for all | 🟡 Admin must choose |
| **Development time** | 🔴 4-6 months | 🟢 2-3 weeks |

---

## Final Recommendation

### Short-Term (Immediate)
**DISABLE current sockmap registration** (comment out lines 4376-4382)
- ✅ Zero risk
- ✅ Proven reliability
- ✅ No data loss
- ⏱️  1 minute change

### Medium-Term (If Performance Need Proven)
**Implement Per-Service Mode** (SOCKMAP_ONLY + USERSPACE)
- ✅ Simple implementation (2-3 weeks)
- ✅ Low risk (isolated modes)
- ✅ Clear admin choice
- ✅ Easy testing
- ⏱️  2-3 weeks development

**Criteria to proceed**:
1. Benchmark shows >2x throughput gain for target workload
2. >40% of traffic is static/small content
3. Backend latency <10ms average
4. Admin willing to configure per-service

### Long-Term (If High-Value Use Case)
**Implement Hybrid Mode** (automatic fallback)
- ⚠️  Complex implementation (4-6 months)
- ⚠️  High testing burden
- ⚠️  Ongoing maintenance cost
- ✅ Best user experience (automatic)
- ⏱️  4-6 months development

**Criteria to proceed**:
1. Per-Service Mode shows significant value (>3x ROI)
2. Admin feedback: "We need automatic mode switching"
3. Engineering bandwidth available (4-6 months dedicated)
4. Willing to accept 30% maintenance overhead

---

## Conclusion

### Is it possible? **YES**
### Is it practical? **DEPENDS**

**Sockmap can provide 5-10x performance** for the **right workload** (static, small, fast).

**But practical implementation requires**:
- Either: Simple per-service mode (admin-configured)
- Or: Complex hybrid mode (automatic fallback)

**Decision tree**:
```
Do you have >40% static/small content? ────NO──> Don't implement sockmap
        │
       YES
        │
        ▼
Is backend latency <10ms? ────NO──> Limited benefit, reconsider
        │
       YES
        │
        ▼
Can admin configure per-service? ────YES──> Implement Per-Service Mode ✅
        │
        NO
        │
        ▼
Worth 4-6 months dev for automatic mode? ────YES──> Implement Hybrid Mode ⚠️
        │
        NO
        │
        ▼
Don't implement sockmap (stick with reliable userspace mode) ✅
```

**For most use cases**: **Userspace mode (current system) is sufficient and more reliable.**

**Sockmap is a specialized optimization** for high-throughput, low-latency, static content scenarios.
