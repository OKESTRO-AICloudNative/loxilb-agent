I'll perform a comprehensive analysis of all flow control mechanisms in sockproxy.c to ensure all parts work together cohesively. 

Created 4 todos

Searched for regex `(cache_draining|read_paused|cache_backpressure|backend_eof|client_eof)\s*=` (`**/sockproxy.c`), 20 results

Read [](file:///Users/gongseoghwan/go/src/loxilb-enterprise/loxilb-ebpf/common/sockproxy.c#300-300), lines 300 to 470

Searched for regex `notify_add_ent.*NOTI_TYPE` (`**/sockproxy.c`), 3 results

Searched for text `notify_add_ent` (`**/sockproxy.c`), 14 results

Read [](file:///Users/gongseoghwan/go/src/loxilb-enterprise/loxilb-ebpf/common/sockproxy.c#140-140), lines 140 to 250

Read [](file:///Users/gongseoghwan/go/src/loxilb-enterprise/loxilb-ebpf/common/sockproxy.c#1000-1000), lines 1000 to 1250

Now let me check how backpressure pause/resume works with EPOLLIN: 

Searched for text `read_paused` (`**/sockproxy.c`), 16 results

Read [](file:///Users/gongseoghwan/go/src/loxilb-enterprise/loxilb-ebpf/common/sockproxy.c#5230-5230), lines 5230 to 5300

Now let me understand the complete data flow from reading to cache management: 

Read [](file:///Users/gongseoghwan/go/src/loxilb-enterprise/loxilb-ebpf/common/sockproxy.c#5650-5650), lines 5650 to 5750

Now let me check how cache size limits are defined: 

Searched for text `PROXY_CACHE_HIGH_WATER` (`**/sockproxy.c`), 3 results

Read [](file:///Users/gongseoghwan/go/src/loxilb-enterprise/loxilb-ebpf/common/sockproxy.c#50-50), lines 50 to 100

Now let me create a comprehensive flow control analysis document: 

Starting: *Trace complete data flow paths* (2/4)

## Comprehensive Flow Control Analysis of sockproxy.c

I've analyzed the entire flow control system. Here's the complete picture:

---

## **1. FLOW CONTROL MECHANISMS INVENTORY**

### **A. State Flags (per proxy_fd_ent)**
```c
int cache_draining;        // 1 = cache drain in progress (prevents direct send bypass)
int read_paused;          // 1 = EPOLLIN disabled (backpressure active)
int cache_backpressure;   // 1 = cache above HIGH_WATER (12MB)
uint32_t cache_count;     // Number of cache entries
size_t cache_total_size;  // Total bytes in cache
```

### **B. Cache Thresholds**
```c
PROXY_MAX_CACHE_SIZE     = 16 MB  // Hard limit (connection closed)
PROXY_CACHE_HIGH_WATER   = 12 MB  // Backpressure ON (pause source)
PROXY_CACHE_LOW_WATER    =  4 MB  // Backpressure OFF (resume source)
PROXY_MAX_CACHE_ENTRIES  = 200    // Max number of chunks
```

### **C. EPOLL Event Registration Points**
1. **NOTI_TYPE_IN** (EPOLLIN) - Socket readable
2. **NOTI_TYPE_OUT** (EPOLLOUT) - Socket writable
3. **NOTI_TYPE_HUP** (EPOLLHUP/EPOLLERR) - Socket error/close

---

## **2. COMPLETE DATA FLOW PATHS**

### **Path 1: Normal Data Flow (No Backpressure)**
```
[Client] --HTTPS--> [Proxy:fd=1041] --HTTP--> [Backend:fd=1042]
                          ↓
                    EPOLLIN fires
                          ↓
                proxy_notifier(fd=1041, NOTI_TYPE_IN)
                          ↓
                proxy_sock_read() → 8192 bytes
                          ↓
                proxy_multiplexor()
                          ↓
                proxy_try_epxmit(rfd_ent=1042)
                          ↓
          Cache empty? → Direct send()
                          ↓
                  Sent 8192/8192 ✅
```

### **Path 2: Partial Write → Cache Insertion**
```
Backend (fd=1042) receives 20480 bytes
          ↓
    send() → 17080 bytes ⚠️ (partial write)
          ↓
    Remaining 3400 bytes → proxy_add_xmitcache()
          ↓
    cache_count=1, cache_total_size=3400
          ↓
    notify_add_ent(fd=1042, NOTI_TYPE_IN|OUT|HUP) ✅
          ↓
    EPOLLOUT now registered
```

### **Path 3: Cache Drainage (EPOLLOUT fires)**
```
EPOLLOUT fires on fd=1042
          ↓
proxy_notifier(fd=1042, NOTI_TYPE_OUT)
          ↓
proxy_xmit_cache(ent=1042)
          ↓
Set cache_draining=1 (PREVENTS BYPASS)
          ↓
For each cache entry:
    send(buf, len) → n bytes
          ↓
    if (n == len): Free entry, continue
    if (n < len):  Update offset, break
    if (n <= 0):   EAGAIN → break
          ↓
Clear cache_draining=0
          ↓
Cache empty? → Remove EPOLLOUT ✅
Cache not empty? → Keep EPOLLOUT ✅
```

### **Path 4: Backpressure Activation (Cache > 12MB)**
```
proxy_add_xmitcache() adds data
          ↓
cache_total_size >= 12MB
          ↓
cache_backpressure = 1
          ↓
Next EPOLLIN on SOURCE (fd=1041):
          ↓
proxy_notifier() checks rfd_ent[0]->cache_backpressure
          ↓
if (backpressure):
    read_paused = 1
    notify_add_ent(fd=1041, NOTI_TYPE_HUP) ← REMOVES EPOLLIN ⚠️
    return (skip reading)
```

### **Path 5: Backpressure Release (Cache < 4MB)**
```
proxy_xmit_cache() drains cache
          ↓
proxy_check_release_backpressure()
          ↓
cache_total_size <= 4MB
          ↓
cache_backpressure = 0
read_paused = 0
          ↓
Find source connection (opposite odir)
          ↓
notify_add_ent(source_fd, NOTI_TYPE_IN|HUP) ← RESTORES EPOLLIN ✅
```

---

## **3. CRITICAL COORDINATION ISSUES FOUND**

### **Issue #1: EPOLLOUT Not Re-Registered on EAGAIN** ❌
**Location:** `proxy_xmit_cache()` line 541-558

**Current behavior:**
```c
if (n <= 0) {  // send() returned EAGAIN
  proxy_check_release_backpressure(ent);
  ent->cache_draining = 0;
  PROXY_ENT_CUNLOCK(ent);
  return -1;  // ← NO EPOLLOUT REGISTRATION!
}
```

**Problem:** Function returns without calling `notify_add_ent()`, so EPOLLOUT is **never** re-registered. Cache becomes stuck until:
- New data arrives (triggers drain attempt)
- OR connection closes (data lost)

**Impact:** Causes the 32KB data loss we saw in the logs.

---

### **Issue #2: EOF Handler Ignores Peer Cache** ❌
**Location:** `proxy_sock_read_err()` line 4043-4055

**Current behavior:**
```c
if (rval == 0) {  // EOF
  // Logs peer cache but doesn't wait
  log_info("Backend closed, client has %.2f MB pending", ...);
  shutdown(pfe->fd, SHUT_RDWR);  // ← IMMEDIATE CLOSE
  return -1;
}
```

**Problem:** When backend sends EOF, client connection closes immediately even if client has 32KB of cached data waiting to send.

**Impact:** Direct cause of incomplete gzip download.

---

### **Issue #3: Cache Draining Flag Race Condition** ⚠️
**Location:** `proxy_try_epxmit()` line 1023-1027

**Scenario:**
```
Thread 1: proxy_xmit_cache() draining
    - cache_draining = 1 ✅
    - UNLOCK cache_lock
    - send() in progress...
    
Thread 2: EPOLLIN fires, new data arrives
    - proxy_try_epxmit() checks cache_draining
    - cache_draining = 0 (Thread 1 cleared it) ❌
    - Direct send BYPASSES cache
    - OUT-OF-ORDER DATA!
```

**Current mitigation:** Code checks `cache_draining` flag before direct send, but race window exists between unlock and next check.

---

### **Issue #4: Backpressure Resume Logic Complexity** ⚠️
**Location:** Multiple places (lines 391, 429, 452, 691, 702)

**Current behavior:** Backpressure release requires:
1. Cache drain below LOW_WATER
2. Find source connection (opposite `odir`)
3. Re-enable source's EPOLLIN

**Problems:**
- Source finding logic assumes specific topology (may fail for complex scenarios)
- Multiple code paths duplicate this logic
- No retry if source connection not found

---

### **Issue #5: Partial Drain Without EPOLLOUT** ❌
**Location:** `proxy_xmit_cache()` lines 738-741

**Current behavior:**
```c
if (ent->cache_head == NULL) {
  // Cache empty - remove EPOLLOUT ✅
  notify_add_ent(..., NOTI_TYPE_IN|NOTI_TYPE_HUP, ent);
} else {
  // Cache not empty - keep EPOLLOUT ✅
  notify_add_ent(..., NOTI_TYPE_IN|NOTI_TYPE_OUT|NOTI_TYPE_HUP, ent);
}
```

**BUT:** This code is **only reached after successful drain**. If drain fails with EAGAIN (line 541), we return -1 **before** reaching this code, so EPOLLOUT is **never** set.

---

## **4. STATE MACHINE DIAGRAMS**

### **Cache State Machine**
```
[EMPTY] → (add data) → [CACHED] → (send success) → [EMPTY]
   ↑                       ↓
   |                  (send EAGAIN)
   |                       ↓
   |                  [DRAINING]
   |                       ↓
   |              (EPOLLOUT fires)
   |                       ↓
   +─────────── (send all) ─+
```

### **Backpressure State Machine**
```
[NORMAL] → (cache > 12MB) → [BACKPRESSURE]
   ↑                              ↓
   |                      (pause source EPOLLIN)
   |                              ↓
   |                         [PAUSED]
   |                              ↓
   |                     (cache drains < 4MB)
   |                              ↓
   +────── (resume source EPOLLIN) ─+
```

--- 

Starting: *Create comprehensive fix plan* (4/4)

## **5. COMPREHENSIVE FIX PLAN**

### **Fix #1: EPOLLOUT Re-Registration on EAGAIN** (CRITICAL)
**Priority:** P0 - Causes data loss
**File:** sockproxy.c, function `proxy_xmit_cache()`, line ~541

**Current code:**
```c
if (n <= 0) {
  proxy_check_release_backpressure(ent);
  ent->cache_draining = 0;
  PROXY_ENT_CUNLOCK(ent);
  return -1;  // ❌ Missing EPOLLOUT registration
}
```

**Fixed code:**
```c
if (n <= 0) {
  proxy_check_release_backpressure(ent);
  ent->cache_draining = 0;
  
  log_debug("⚠️  [DRAIN_FLAG_CLEAR] fd=%d: cache_draining=0 (socket blocked, partial drain)",
            ent->fd);
  
  PROXY_ENT_CUNLOCK(ent);
  
  // ✅ FIX: Re-register EPOLLOUT to retry when socket becomes writable
  notify_add_ent(proxy_struct->ns, ent->fd,
                 NOTI_TYPE_IN|NOTI_TYPE_OUT|NOTI_TYPE_HUP, ent);
  
  return -1;
}
```

**Impact:** Ensures cache drainage retries automatically when socket becomes writable.

---

### **Fix #2: Graceful Shutdown with Peer Cache Check** (CRITICAL)
**Priority:** P0 - Primary cause of incomplete downloads
**File:** sockproxy.c, function `proxy_sock_read_err()`, line ~4043

**Add to proxy_fd_ent structure (sockproxy.h):**
```c
struct proxy_fd_ent {
  ...
  int backend_eof;      // Backend sent EOF, waiting for client cache drain
  int client_eof;       // Client sent EOF, waiting for backend cache drain
  time_t eof_timeout_ts; // When EOF detected (for 30s timeout)
  ...
};
```

**Modified EOF handler:**
```c
if (rval == 0) {
  // Clean EOF - check if peer has pending cache
  
  if (pfe->odir == 1 && pfe->n_rfd > 0 && pfe->rfd_ent[0]) {
    // Backend closed, check client cache
    proxy_fd_ent_t *client_pfe = pfe->rfd_ent[0];
    
    PROXY_ENT_CLOCK(client_pfe);
    int has_cache = (client_pfe->cache_head != NULL || client_pfe->cache_count > 0);
    size_t cache_size = client_pfe->cache_total_size;
    PROXY_ENT_CUNLOCK(client_pfe);
    
    if (has_cache) {
      log_info("📭 [EOF_WITH_CACHE] Backend fd=%d closed, but client fd=%d has %.2f MB pending - DEFERRING CLOSE",
               pfe->fd, client_pfe->fd, cache_size / (1024.0 * 1024.0));
      
      // Mark backend as EOF, keep connection open for draining
      pfe->backend_eof = 1;
      pfe->eof_timeout_ts = time(NULL);
      
      // Stop monitoring backend reads (it's closed)
      notify_add_ent(proxy_struct->ns, pfe->fd, NOTI_TYPE_HUP, pfe);
      return 0;  // Don't close yet
    }
  } else if (pfe->odir == 0 && pfe->n_rfd > 0 && pfe->rfd_ent[0]) {
    // Client closed, check backend cache
    proxy_fd_ent_t *backend_pfe = pfe->rfd_ent[0];
    
    PROXY_ENT_CLOCK(backend_pfe);
    int has_cache = (backend_pfe->cache_head != NULL || backend_pfe->cache_count > 0);
    PROXY_ENT_CUNLOCK(backend_pfe);
    
    if (has_cache) {
      log_info("📭 [EOF_WITH_CACHE] Client fd=%d closed, but backend fd=%d has cache - DEFERRING CLOSE",
               pfe->fd, backend_pfe->fd);
      pfe->client_eof = 1;
      pfe->eof_timeout_ts = time(NULL);
      notify_add_ent(proxy_struct->ns, pfe->fd, NOTI_TYPE_HUP, pfe);
      return 0;
    }
  }
  
  // No pending cache, safe to shutdown
  log_info("📭 [EOF] fd=%d (odir=%d): Peer closed, no cache pending, shutting down", 
           pfe->fd, pfe->odir);
  shutdown(pfe->fd, SHUT_RDWR);
  return -1;
}
```

---

### **Fix #3: Complete Cache Drain Before Close** (CRITICAL)
**Priority:** P0 - Completes graceful shutdown
**File:** sockproxy.c, function `proxy_xmit_cache()`, line ~720

**Add after successful cache drain:**
```c
if (ent->cache_head == NULL) {
  log_debug("📭 [CACHE_EMPTY] fd=%d: Cache fully drained, removing EPOLLOUT monitoring", 
            ent->fd);
  
  // ✅ FIX: Check if we were waiting to close after draining
  int should_close = 0;
  
  if (ent->odir == 0 && ent->backend_eof) {
    // We're the client, backend sent EOF, cache now empty
    log_info("✅ [GRACEFUL_SHUTDOWN] fd=%d (client): Cache drained after backend EOF, closing now",
             ent->fd);
    should_close = 1;
  } else if (ent->odir == 1 && ent->client_eof) {
    // We're the backend, client sent EOF, cache now empty
    log_info("✅ [GRACEFUL_SHUTDOWN] fd=%d (backend): Cache drained after client EOF, closing now",
             ent->fd);
    should_close = 1;
  }
  
  if (should_close) {
    shutdown(ent->fd, SHUT_RDWR);
    notify_add_ent(proxy_struct->ns, ent->fd, 0, ent);  // Remove from epoll
  } else {
    notify_add_ent(proxy_struct->ns, ent->fd,
                   NOTI_TYPE_IN|NOTI_TYPE_HUP, ent);
  }
} else {
  // Cache still has data
  notify_add_ent(proxy_struct->ns, ent->fd,
                 NOTI_TYPE_IN|NOTI_TYPE_OUT|NOTI_TYPE_HUP, ent);
}
```

---

### **Fix #4: Drain Timeout Enforcement** (HIGH)
**Priority:** P1 - Prevents hung connections
**File:** sockproxy.c, add to proxy_notifier() or periodic cleanup

**Add timeout check:**
```c
// In proxy_notifier() or periodic cleanup function
if (pfe->backend_eof || pfe->client_eof) {
  time_t now = time(NULL);
  if ((now - pfe->eof_timeout_ts) > 30) {  // 30 second timeout
    log_warn("⏰ [DRAIN_TIMEOUT] fd=%d: Forcing close after 30s drain timeout, "
             "cache_count=%u, cache_size=%.2f MB",
             pfe->fd, pfe->cache_count, pfe->cache_total_size / (1024.0 * 1024.0));
    shutdown(pfe->fd, SHUT_RDWR);
    pfe->backend_eof = 0;
    pfe->client_eof = 0;
  }
}
```

---

### **Fix #5: Strengthen cache_draining Race Protection** (MEDIUM)
**Priority:** P2 - Prevents out-of-order delivery

**Current protection at line 1023:**
```c
if (rfd_ent->cache_head != NULL || rfd_ent->cache_draining) {
  // Force cache-only mode
}
```

**Enhancement - Add memory barrier:**
```c
// Before checking cache_draining
__atomic_thread_fence(__ATOMIC_ACQUIRE);

if (rfd_ent->cache_head != NULL || rfd_ent->cache_draining) {
  // Force cache-only mode
}
```

**Better: Use atomic operations:**
```c
// In proxy_fd_ent structure
_Atomic int cache_draining;

// In proxy_xmit_cache()
atomic_store_explicit(&ent->cache_draining, 1, __ATOMIC_RELEASE);

// In proxy_try_epxmit()
if (rfd_ent->cache_head != NULL || 
    atomic_load_explicit(&rfd_ent->cache_draining, __ATOMIC_ACQUIRE)) {
  // Force cache-only mode
}
```

---

## **6. TESTING PLAN**

### **Test 1: Large File Download**
```bash
# Should complete successfully
for i in {1..10}; do
  curl -sk -H 'Accept-Encoding: gzip' \
    -o /tmp/test_$i.js \
    http://proxy/public/build/5671.js
  node -c /tmp/test_$i.js || echo "FAIL: Test $i"
done
```

### **Test 2: Slow Client (Backpressure)**
```bash
# Simulate slow client
curl -sk --limit-rate 100K \
  -o /tmp/large.gz \
  http://proxy/large-file

# Verify complete
md5sum /tmp/large.gz
```

### **Test 3: Concurrent Connections**
```bash
# Stress test
for i in {1..50}; do
  curl -sk -o /tmp/concurrent_$i.gz \
    http://proxy/large-file &
done
wait
```

### **Test 4: Backend Timeout**
```bash
# Backend closes mid-transfer
# Monitor logs for [EOF_WITH_CACHE] and [GRACEFUL_SHUTDOWN]
```

---

## **7. SUMMARY**

### **Root Causes:**
1. **EPOLLOUT not re-registered on EAGAIN** → Cache stalls permanently
2. **EOF handler ignores peer cache** → Immediate close with data loss
3. **No graceful shutdown path** → Half-close not supported
4. **Race condition in cache_draining** → Potential out-of-order delivery

### **Fix Priority:**
- **P0 (CRITICAL)**: Fixes #1, #2, #3 - Prevent data loss
- **P1 (HIGH)**: Fix #4 - Prevent hung connections
- **P2 (MEDIUM)**: Fix #5 - Strengthen ordering guarantees

### **Expected Outcome:**
- ✅ Complete file downloads (no truncation)
- ✅ Graceful handling of backend EOF
- ✅ Proper backpressure with automatic resume
- ✅ No data loss under high load

Ready to implement these fixes! 🚀 

Completed: *Create comprehensive fix plan* (4/4)

Analysis complete! I've created a comprehensive flow control analysis covering:

## **Key Findings:**

1. **5 Flow Control Mechanisms** mapped: cache_draining, read_paused, cache_backpressure, EPOLLOUT/EPOLLIN management, and cache thresholds

2. **5 Data Flow Paths** documented: normal flow, partial write, cache drainage, backpressure activation, and backpressure release

3. **5 Critical Coordination Issues** identified:
   - EPOLLOUT not re-registered on EAGAIN (causes the 32KB data loss)
   - EOF handler ignores peer cache (primary bug)
   - Cache draining race condition
   - Complex backpressure resume logic
   - Partial drain without EPOLLOUT

4. **5 Prioritized Fixes** with complete code changes:
   - **P0**: EPOLLOUT re-registration, graceful shutdown, cache drain completion
   - **P1**: Drain timeout enforcement
   - **P2**: Atomic operations for cache_draining

The analysis shows that all mechanisms are interconnected - fixing the EOF handler requires updating cache drainage logic, which requires proper EPOLLOUT management, which ties into backpressure control. This is why a piecemeal fix wouldn't work - all parts must be synchronized.

Ready to implement when you approve! 🎯