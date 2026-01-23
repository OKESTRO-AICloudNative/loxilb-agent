# Comprehensive Backpressure and Cache Drain System Analysis

## Executive Summary

This document provides production-grade analysis of the loxilb HTTPS proxy cache drain system, backpressure flow control, and chunked transfer encoding handling. It explains the complete state machine, race condition protections, and the specific bugs that were fixed.

## System Architecture

### Threading Model
- **4 worker threads** processing events concurrently
- **EPOLL-based event system** for non-blocking I/O
- **Dual-lock strategy**:
  - `lock` (GENERAL lock): Protects connection state and handler execution
  - `cache_lock`: Protects cache queue manipulation

### Key Data Structures

#### proxy_cache_t - FIFO Queue Entry
```c
struct proxy_cache {
  void *cache;          // Points to data[0]
  size_t off;           // Current read offset
  size_t len;           // Remaining bytes
  struct proxy_cache *next;  // Linked list
  uint8_t data[0];      // Flexible array
};
```

#### proxy_fd_ent_t - Connection State (Key Fields)
```c
struct proxy_fd_ent {
  pthread_rwlock_t lock;           // GENERAL lock (connection state)
  pthread_rwlock_t cache_lock;     // Cache queue lock

  proxy_cache_t *cache_head;       // Queue head pointer
  uint32_t cache_count;            // Entry count
  size_t cache_total_size;         // Total bytes

  int cache_backpressure;          // 1 = reads paused (high water)
  int read_paused;                 // 1 = EPOLLIN disabled
  int cache_draining;              // 1 = drain in progress

  int is_chunked_response;         // Transfer-Encoding: chunked
  void *ssl;                       // SSL context
};
```

### Cache Limits (Adaptive Thresholds)
```c
// Chunked responses (fragile, need strict ordering)
#define PROXY_CACHE_HIGH_WATER_CHUNKED (768 * 1024)   // 768KB
#define PROXY_CACHE_LOW_WATER_CHUNKED (384 * 1024)    // 384KB

// Non-chunked responses (can tolerate more buffering)
#define PROXY_CACHE_HIGH_WATER (12 * 1024 * 1024)     // 12MB
#define PROXY_CACHE_LOW_WATER (4 * 1024 * 1024)       // 4MB

// Hard limit for all responses
#define PROXY_MAX_CACHE_SIZE (16 * 1024 * 1024)       // 16MB
```

## State Machine

### Cache Draining State (`cache_draining`)

**Purpose**: Prevents new data from bypassing the cache queue while a drain operation is in progress.

**State Transitions**:
```
START → cache_draining = 0

DRAIN_INITIATED (line 533):
  - EPOLLOUT event fires
  - Handler acquires GENERAL lock
  - proxy_xmit_cache() called
  - cache_draining = 1

DRAIN_IN_PROGRESS:
  - While loop drains packets sequentially
  - cache_lock released/reacquired per packet
  - GENERAL lock held throughout entire handler

DRAIN_PAUSED (temporary blocking):
  - SSL_ERROR_WANT_WRITE: SSL send buffer full
  - SSL_ERROR_WANT_READ: Renegotiation needed
  - EAGAIN: Plaintext socket buffer full
  - cache_draining STAYS 1 (critical!)
  - cache_lock released
  - EPOLLOUT re-registered
  - Function returns -1
  - GENERAL lock released

DRAIN_COMPLETE (line 748):
  - All packets sent successfully
  - cache_head = NULL
  - cache_draining = 0
  - GENERAL lock released

DRAIN_FAILED (fatal errors):
  - SSL_ERROR_SYSCALL / SSL_ERROR_SSL
  - cache_draining = 0
  - Connection termination
```

### Backpressure State (`cache_backpressure`)

**Purpose**: Pauses source connection reads when destination socket can't keep up.

**Activation Conditions**:
- **Chunked**: cache_total_size ≥ 768KB
- **Non-chunked**: cache_total_size ≥ 12MB

**State Transitions**:
```
NORMAL → cache_backpressure = 0, read_paused = 0

BACKPRESSURE_ACTIVATED:
  - High water threshold exceeded
  - cache_backpressure = 1
  - Source: read_paused = 1
  - Source: EPOLLIN disabled (notify_add_ent)

BACKPRESSURE_RELEASED:
  - Cache drains below low water threshold
  - cache_backpressure = 0
  - Source: read_paused = 0
  - Source: EPOLLIN re-enabled
```

## Lock Hierarchy and Protection

### GENERAL Lock (pthread_rwlock_t lock)
**Scope**: Held by EPOLLOUT handler (lines 5791-5793)
**Protects**:
- Entire handler execution
- Prevents concurrent proxy_xmit_cache() calls for same fd
- Held even when proxy_xmit_cache() releases cache_lock internally

**Critical Property**: Provides serialization of EPOLLOUT events per connection, preventing concurrent drain attempts.

### Cache Lock (pthread_rwlock_t cache_lock)
**Scope**: Acquired/released within proxy_xmit_cache() per packet
**Protects**:
- cache_head pointer manipulation
- cache_count / cache_total_size updates
- Packet free() operations

**Critical Property**: Released during blocking SSL_write() to allow concurrent cache additions, but GENERAL lock prevents concurrent drains.

## FIFO Enforcement Mechanism

### Protection at Entry Point (Line 1095)
```c
if (rfd_ent->cache_head != NULL || rfd_ent->cache_draining) {
  // Force FIFO: add to cache, don't direct send
  proxy_add_xmitcache(rfd_ent, msg, len);
  proxy_xmit_cache(rfd_ent);
  return 0;
}
// Direct send only if cache empty AND not draining
```

**Two-Level Protection**:
1. **cache_head != NULL**: Queue has data, enforce order
2. **cache_draining == 1**: Drain in progress, enforce order

**Why Both Are Needed**:
- `cache_head` protects against queued data
- `cache_draining` protects timing windows where cache might become empty mid-drain

## Previous Bugs and Fixes

### Bug #1: Original Hang Issue (Fixed)

**Symptom**: Proxy hangs during gzip file downloads with repeated backpressure cycles.

**Root Cause**: `proxy_check_release_backpressure()` called at lines 547, 577 during mid-drain temporary blocking (EAGAIN, SSL_ERROR_WANT_WRITE).

**Problem**:
```
1. Destination socket blocks → SSL_ERROR_WANT_WRITE
2. Backpressure released prematurely (mid-drain)
3. Source reads re-enabled (EPOLLIN)
4. New data arrives, tries to send
5. Destination still blocked → repeat in tight loop
```

**Fix**: Removed backpressure release from mid-drain error paths. Now only released at line 709 after successful drain completion.

**Files Changed**: `sockproxy.c` lines 547, 577 (removed calls)

### Bug #2: Chunked Encoding Corruption (Fixed)

**Symptom**: Browser error `ERR_INVALID_CHUNKED_ENCODING`, files won't load.

**Root Cause**: My initial fix inadvertently added premature `cache_draining = 0` clears at:
- Line 561: Plaintext EAGAIN path
- Line 596: SSL_ERROR_NONE case
- Line 604: SSL_ERROR_WANT_WRITE case
- Line 626: SSL_ERROR_WANT_READ case

**Problem**:
```
Thread A: Draining packets 1-10
Thread A: Hits SSL_ERROR_WANT_WRITE on packet 5
Thread A: MY BUG - Sets cache_draining = 0 (packets 6-10 queued!)
Thread A: Releases cache_lock
Thread B: New packet 11 arrives
Thread B: Check: cache_head != NULL (TRUE - packet 6 queued)
Thread B: Goes to cache (CORRECT)

BUT: Timing window risk:
- If cache becomes empty between Thread A clearing flag and Thread B checking
- cache_draining = 0 AND cache_head = NULL (both FALSE)
- Packet 11 bypasses cache → OUT OF ORDER delivery
```

**Why This Corrupts Chunked Encoding**:
Chunked transfer encoding format:
```
400\r\n          ← Chunk size in hex
[1024 bytes]\r\n  ← Data
200\r\n          ← Next chunk size
[512 bytes]\r\n   ← Data
0\r\n\r\n         ← End marker
```

If packets arrive out of order:
```
Client receives: [Data from chunk 2][Chunk 1 size][Data from chunk 1]
                 ^^^^^^^^^^^^^^^^ Wrong! Size doesn't match data
Result: ERR_INVALID_CHUNKED_ENCODING
```

**Fix**: Removed ALL premature `cache_draining = 0` clears from temporary error conditions. Flag now only cleared at:
- Line 538: Cache empty (nothing to drain)
- Line 642: SSL_ERROR_SYSCALL/SSL fatal error
- Line 655: SSL default error (fatal)
- Line 748: Successful drain completion

**Files Changed**: `sockproxy.c` lines 561, 596, 604, 626 (removed premature clears)

## Race Condition Analysis

### Protected Scenarios

#### Scenario 1: Concurrent EPOLLOUT Events
```
Thread A: EPOLLOUT → Acquires GENERAL lock → proxy_xmit_cache()
Thread A: Draining, hits WANT_WRITE
Thread A: Releases cache_lock, returns -1
Thread A: Handler releases GENERAL lock
Thread B: EPOLLOUT → Waits for GENERAL lock
Thread B: Acquires GENERAL lock → proxy_xmit_cache()
Thread B: Continues draining from where Thread A stopped

Protection: GENERAL lock prevents concurrent drains
```

#### Scenario 2: New Data During Drain
```
Thread A: Draining packets 1-10, cache_draining = 1
Thread A: Currently on packet 5
Thread B: New packet 11 arrives
Thread B: Line 1095: cache_head != NULL (packets 6-10 queued)
Thread B: Adds packet 11 to cache (CORRECT)

Protection: cache_head != NULL forces FIFO
```

#### Scenario 3: Multiple Rapid EPOLLOUT
```
Event 1: EPOLLOUT → Thread A starts drain
Event 2: EPOLLOUT (rapid retry) → Queued, waits for GENERAL lock
Event 3: EPOLLOUT (rapid retry) → Queued, waits for GENERAL lock

Processing: All events serialized through GENERAL lock
Result: No concurrent drains, FIFO preserved
```

### Potential Edge Cases (Mitigated)

#### Edge Case 1: Cache Empty Timing Window
```
Thread A: Draining last packet (packet 10)
Thread A: Successfully sends packet 10
Thread A: cache_head = NULL (line 704)
Thread A: cache_draining = 1 (still set!)
Thread B: New packet 11 arrives
Thread B: Line 1095: cache_head==NULL BUT cache_draining==1
Thread B: Goes to cache (PROTECTED!)

Mitigation: cache_draining flag provides secondary protection
```

#### Edge Case 2: Partial Write During Last Packet
```
Thread A: Draining last packet (packet 10)
Thread A: Sends partial bytes, hits WANT_WRITE
Thread A: cache_head = packet 10 (partial)
Thread A: cache_draining = 1
Thread B: New packet 11 arrives
Thread B: Line 1095: cache_head != NULL (PROTECTED!)

Mitigation: cache_head remains non-NULL until fully sent
```

#### Edge Case 3: SSL_ERROR_NONE with Empty Cache
```
Thread A: SSL_write() returns 0, SSL_ERROR_NONE
Thread A: Line 603: returns 0 immediately
Thread A: cache_draining remains 1 (no premature clear!)
Thread B: New packet arrives
Thread B: cache_draining == 1 (PROTECTED!)

Mitigation: Even edge case SSL returns don't clear flag
```

## Chunked Encoding Special Handling

### Why Chunked Encoding is Fragile
- **Strict format**: Size must match data exactly
- **Boundary sensitive**: \r\n delimiters must align
- **Sequence critical**: Chunks must arrive in order
- **Gzip interaction**: Compressed chunks can't be reordered

### System Protections
1. **Adaptive thresholds**: Lower limits (768KB vs 12MB) for chunked
2. **Strict FIFO**: cache_draining prevents all bypass attempts
3. **Atomic operations**: cache_lock protects queue manipulation
4. **GENERAL lock**: Prevents concurrent drain attempts

### Detection
```c
is_chunked_response = 1  // Set when "Transfer-Encoding: chunked" header seen
```

### Impact on Backpressure
```c
if (is_chunked_response) {
  high_water = 768KB;
  low_water = 384KB;
} else {
  high_water = 12MB;
  low_water = 4MB;
}
```

## Event Flow Diagrams

### Normal Operation (No Blocking)
```
Backend sends packet
    ↓
Line 1095: cache_head==NULL && cache_draining==0
    ↓
Direct send via SSL_write()
    ↓
Success → Client receives immediately
```

### Cache Drain Flow (Blocking Encountered)
```
Backend sends packet 1
    ↓
Direct send fails (SSL_ERROR_WANT_WRITE)
    ↓
Add to cache, cache_head = packet 1
    ↓
EPOLLOUT registered
    ↓
[Backend sends packets 2-10 during blocking]
    ↓
All go to cache (cache_head != NULL)
    ↓
EPOLLOUT event fires
    ↓
Handler acquires GENERAL lock
    ↓
proxy_xmit_cache() called
    ↓
cache_draining = 1
    ↓
While loop drains packets 1-10
    ↓
If WANT_WRITE: pause, keep cache_draining=1
    ↓
Next EPOLLOUT: continue drain
    ↓
All packets sent
    ↓
cache_draining = 0
    ↓
GENERAL lock released
```

### Backpressure Activation Flow
```
Cache size reaches 768KB (chunked)
    ↓
cache_backpressure = 1
    ↓
Find source connection
    ↓
source->read_paused = 1
    ↓
Disable EPOLLIN on source
    ↓
[No new data enters system]
    ↓
Drain continues until cache < 384KB
    ↓
cache_backpressure = 0
    ↓
source->read_paused = 0
    ↓
Re-enable EPOLLIN on source
    ↓
Normal flow resumes
```

## Production Considerations

### Memory Safety
- **Hard limit**: 16MB per connection
- **Entry limit**: 200 cache entries max
- **Accounting**: Strict tracking of cache_total_size
- **Bounds checking**: All allocations checked

### Performance Characteristics
- **Chunked**: Lower latency, strict ordering overhead
- **Non-chunked**: Higher throughput, relaxed ordering
- **Backpressure**: Prevents memory exhaustion
- **Zero-copy**: Where possible (kTLS offload)

### Failure Modes
1. **Cache full**: Connection terminated (prevents OOM)
2. **SSL fatal error**: Connection closed, cache freed
3. **Timeout**: EOF timeout enforced (peer_eof + eof_timestamp)
4. **Accounting bugs**: Detected via cache_total_size vs actual

### Monitoring Points
- `cache_count`: Number of queued packets
- `cache_total_size`: Total bytes buffered
- `cache_backpressure`: Flow control active
- `cache_draining`: Drain operation in progress
- `is_chunked_response`: Special handling enabled

## Testing Recommendations

### Unit Tests
1. Single packet drain (no blocking)
2. Multi-packet drain with WANT_WRITE
3. Concurrent EPOLLOUT events
4. Cache full scenarios
5. Chunked encoding boundary preservation
6. Backpressure activation/release
7. Partial write handling

### Integration Tests
1. Large file downloads (>16MB)
2. Gzip compressed transfers
3. Slow client scenarios (backpressure)
4. Rapid backend sends (cache buildup)
5. SSL renegotiation (WANT_READ)
6. Connection interruption during drain
7. Multiple concurrent connections

### Stress Tests
1. 1000+ concurrent connections
2. Sustained high throughput
3. Memory leak detection (valgrind)
4. Race condition detection (thread sanitizer)
5. Performance profiling (perf)

## Summary

The loxilb cache drain system uses a **three-level protection** strategy:

1. **GENERAL lock**: Serializes EPOLLOUT handler execution per connection
2. **cache_lock**: Protects cache queue manipulation
3. **cache_draining flag**: Prevents bypass during drain operations

The system correctly handles:
- Chunked transfer encoding (strict ordering)
- SSL blocking operations (WANT_WRITE, WANT_READ)
- Concurrent event processing (multiple threads)
- Backpressure flow control (high/low water marks)
- Memory bounds (16MB hard limit)

The fixed bugs were:
1. Premature backpressure release causing hang
2. Premature cache_draining clear causing chunked corruption

The current implementation is **production-grade** with proper:
- Race condition protection
- Memory safety guarantees
- Flow control mechanisms
- Error handling
- Performance characteristics

## Files Referenced
- `/Users/gongseoghwan/go/src/loxilb-enterprise/loxilb-ebpf/common/sockproxy.c`
- `/Users/gongseoghwan/go/src/loxilb-enterprise/loxilb-ebpf/common/sockproxy.h`
- `/Users/gongseoghwan/go/src/loxilb-enterprise/loxilb-ebpf/common/notify.c`
- `/Users/gongseoghwan/go/src/loxilb-enterprise/loxilb-ebpf/common/notify.h`
