You're absolutely right! Let me analyze all proxy modes to understand if the issues are universal or mode-specific. 

Created 4 todos

Searched for text `pfe->ssl` (`**/sockproxy.c`), 18 results

Read [](file:///Users/gongseoghwan/go/src/loxilb-enterprise/loxilb-ebpf/common/sockproxy.c#4250-4250), lines 4250 to 4280

Read [](file:///Users/gongseoghwan/go/src/loxilb-enterprise/loxilb-ebpf/common/sockproxy.c#560-560), lines 560 to 630

Read [](file:///Users/gongseoghwan/go/src/loxilb-enterprise/loxilb-ebpf/common/sockproxy.c#1090-1090), lines 1090 to 1200

Now let me check SSL_ERROR_WANT_READ path which doesn't register EPOLLOUT: 

Searched for text `SSL_ERROR_WANT_READ` (`**/sockproxy.c`), 7 results

Now let me create a comprehensive analysis of all proxy modes: 

Starting: *Compare flow control paths across all proxy modes* (3/4)

## **Comprehensive Analysis: All Proxy Modes**

Great catch! After analyzing all code paths, I can confirm these issues affect **ALL proxy modes**, not just HTTPS→HTTP. Here's the complete breakdown:

---

## **1. PROXY MODE MATRIX**

### **Four Proxy Modes:**
```
┌─────────────────┬──────────────┬──────────────┐
│   Client Side   │ Backend Side │   I/O Path   │
├─────────────────┼──────────────┼──────────────┤
│ HTTP (plaintext)│ HTTP         │ send()/recv()│
│ HTTPS (SSL)     │ HTTP         │ SSL+send()   │
│ HTTP (plaintext)│ HTTPS (SSL)  │ send()+SSL   │
│ HTTPS (SSL)     │ HTTPS (SSL)  │ SSL+SSL      │
└─────────────────┴──────────────┴──────────────┘
```

### **Code Path Decision Points:**

**Cache Drainage (`proxy_xmit_cache()`):**
- Line 534-560: `if (!ent->ssl || ent->ktls_enabled)` → **Plaintext path**
- Line 569-630: `else` → **SSL path (userspace TLS)**

**Direct Send (`proxy_try_epxmit()`):**
- Line 1092-1108: `if (!rfd_ent->ssl || rfd_ent->ktls_enabled)` → **Plaintext path**
- Line 1109-1195: `else` → **SSL path**

---

## **2. BUG ANALYSIS BY MODE**

### **Bug #1: EAGAIN Without EPOLLOUT Re-Registration** ❌

#### **HTTP→HTTP Mode (Plaintext)**
**Location:** `proxy_xmit_cache()` line 541-558
```c
// Plaintext cache drainage
n = send(ent->fd, (uint8_t *)(curr->cache) + curr->off, curr->len, 
         MSG_DONTWAIT|MSG_NOSIGNAL);

if (n <= 0) {  // EAGAIN
  proxy_check_release_backpressure(ent);
  ent->cache_draining = 0;
  PROXY_ENT_CUNLOCK(ent);
  return -1;  // ❌ NO EPOLLOUT REGISTRATION
}
```
**Impact:** HTTP→HTTP proxying loses data when socket blocks.

---

#### **HTTPS→HTTP Mode (SSL→Plaintext)**
Same code path as HTTP→HTTP for the **backend** (plaintext) side.
- Client reads via `SSL_read()` ✅
- Backend sends via `send()` ❌ (same EAGAIN bug)

**Impact:** Backend cache stalls when sending to plaintext backend.

---

#### **HTTP→HTTPS Mode (Plaintext→SSL)**
**Location:** `proxy_xmit_cache()` line 602-608
```c
// SSL cache drainage
n = SSL_write(ent->ssl, ...);
if (n <= 0) {
  switch (SSL_get_error(ent->ssl, n)) {
    case SSL_ERROR_WANT_READ:
      ent->cache_draining = 0;
      PROXY_ENT_CUNLOCK(ent);
      return -1;  // ❌ NO EPOLLOUT REGISTRATION!
      
    case SSL_ERROR_WANT_WRITE:
      ent->cache_draining = 0;
      PROXY_ENT_CUNLOCK(ent);
      notify_add_ent(..., NOTI_TYPE_IN|OUT|HUP, ent);  // ✅ HAS EPOLLOUT
      return -1;
  }
}
```

**Problem:** `SSL_ERROR_WANT_READ` path doesn't register **ANY** event! When SSL needs to read before writing (renegotiation, handshake), cache drainage stops permanently.

**Impact:** HTTP→HTTPS can stall on SSL renegotiation.

---

#### **HTTPS→HTTPS Mode (SSL→SSL)**
Combines both issues:
- Client SSL read can hit `SSL_ERROR_WANT_READ`
- Backend SSL write can hit `SSL_ERROR_WANT_READ` (no event registration)

**Impact:** Worst case - double SSL buffering can cause complex stalls.

---

### **Bug #2: EOF Handler Ignores Peer Cache** ❌

**Location:** `proxy_sock_read_err()` line 4043-4055

This code is **mode-agnostic** - it handles EOF for all modes:
```c
if (rval == 0) {  // EOF from recv() or SSL_read()
  if (pfe->odir == 1 && pfe->n_rfd > 0 && pfe->rfd_ent[0]) {
    proxy_fd_ent_t *client_pfe = pfe->rfd_ent[0];
    log_info("Backend fd=%d closed, client_fd=%d has cache_count=%u...", ...);
    // ❌ LOGS BUT DOESN'T WAIT
  }
  shutdown(pfe->fd, SHUT_RDWR);  // ❌ IMMEDIATE CLOSE
  return -1;
}
```

**Impact:** Affects **ALL** modes:
- HTTP→HTTP: Backend EOF → client cache lost
- HTTPS→HTTP: Backend EOF → client cache lost
- HTTP→HTTPS: Client EOF → backend SSL cache lost
- HTTPS→HTTPS: Either side EOF → peer cache lost

---

### **Bug #3: Partial Write Without Caching** ⚠️

**Location:** `proxy_try_epxmit()` line 1196-1210

Affects both plaintext and SSL:
```c
if (n != len) {
  if (n > 0) {  // Partial write
    pfe_ent_accouting(rfd_ent, n, 1);
    if (!sel) {
      if (proxy_add_xmitcache(rfd_ent, (uint8_t *)(msg) + n, len - n) < 0) {
        log_error("Partial write cache full, closing connection (fd=%d)", rfd_ent->fd);
        PROXY_ENT_UNLOCK(rfd_ent);
        return -1;  // ❌ CONNECTION CLOSED ON CACHE FULL
      }
    }
    PROXY_ENT_UNLOCK(rfd_ent);
    return 0;  // ✅ Cached remainder, but what if cache was full?
  }
```

**Impact:** All modes can lose data if cache fills during partial write.

---

## **3. ADDITIONAL SSL-SPECIFIC ISSUES**

### **Issue #4: SSL_ERROR_WANT_READ Path Incomplete** ❌

**Location:** `proxy_try_epxmit()` line 1168-1177
```c
case SSL_ERROR_WANT_READ:
  if (!sel) {
    if (proxy_add_xmitcache(rfd_ent, msg, len) < 0) {
      log_error("SSL cache full, closing connection (fd=%d)", rfd_ent->fd);
      PROXY_ENT_UNLOCK(rfd_ent);
      return -1;
    }
  }
  PROXY_ENT_UNLOCK(rfd_ent);
  return 0;  // ❌ NO EVENT REGISTRATION AT ALL!
```

**Problem:** When `SSL_write()` returns `SSL_ERROR_WANT_READ` (needs to read data before writing, e.g., during renegotiation):
1. Data is cached ✅
2. Function returns ✅
3. **NO EPOLLIN or EPOLLOUT registered** ❌

Socket will **never wake up** to retry!

**Impact:** HTTPS→HTTPS and HTTP→HTTPS modes can deadlock during SSL renegotiation.

---

### **Issue #5: SSL Cache Drainage Incomplete** ⚠️

**Location:** `proxy_xmit_cache()` line 602-608 (same as Issue #4)

Same `SSL_ERROR_WANT_READ` problem in cache drainage path.

---

## **4. MODE-SPECIFIC IMPACT SUMMARY**

### **HTTP→HTTP (Plaintext Transit)**
```
✅ No SSL complexity
❌ Bug #1: EAGAIN without EPOLLOUT (line 541)
❌ Bug #2: EOF ignores peer cache
❌ Bug #3: Cache full closes connection
```
**Severity:** HIGH - Basic proxying broken

---

### **HTTPS→HTTP (TLS Termination - Your Test Case)**
```
✅ Client SSL handled correctly
❌ Bug #1: Backend EAGAIN without EPOLLOUT (line 541)
❌ Bug #2: Backend EOF ignores client cache (PRIMARY ISSUE)
❌ Bug #3: Cache full closes connection
```
**Severity:** CRITICAL - Production use case, data loss confirmed

---

### **HTTP→HTTPS (TLS Origination)**
```
✅ Client plaintext simple
❌ Bug #1: SSL_ERROR_WANT_READ without events (line 602, 1168)
❌ Bug #2: Client EOF ignores backend SSL cache
❌ Bug #3: Cache full closes connection
❌ Bug #4: SSL renegotiation deadlock
```
**Severity:** CRITICAL - SSL renegotiation can cause permanent stall

---

### **HTTPS→HTTPS (TLS Transit)**
```
❌ Bug #1: Both sides can hit SSL_ERROR_WANT_READ without events
❌ Bug #2: Either side EOF ignores peer SSL cache
❌ Bug #3: Cache full closes connection
❌ Bug #4: Double SSL buffering amplifies issues
❌ Bug #5: Complex SSL state machine interactions
```
**Severity:** CRITICAL - Most complex, highest risk

---

## **5. UPDATED COMPREHENSIVE FIX PLAN**

### **Fix #1: EPOLLOUT Re-Registration (ALL MODES)** ✅
**Priority:** P0

**Plaintext Path (line 541):**
```c
if (n <= 0) {
  proxy_check_release_backpressure(ent);
  ent->cache_draining = 0;
  PROXY_ENT_CUNLOCK(ent);
  
  // ✅ FIX: Re-register EPOLLOUT for plaintext
  notify_add_ent(proxy_struct->ns, ent->fd,
                 NOTI_TYPE_IN|NOTI_TYPE_OUT|NOTI_TYPE_HUP, ent);
  return -1;
}
```

**SSL Path SSL_ERROR_WANT_READ (line 602):**
```c
case SSL_ERROR_WANT_READ:
  ent->cache_draining = 0;
  PROXY_ENT_CUNLOCK(ent);
  
  // ✅ FIX: Register EPOLLIN to retry when data arrives
  notify_add_ent(proxy_struct->ns, ent->fd,
                 NOTI_TYPE_IN|NOTI_TYPE_HUP, ent);
  return -1;
```

**SSL Path SSL_ERROR_WANT_WRITE (line 593):**
Already has EPOLLOUT ✅ - keep as is.

---

### **Fix #2: SSL_ERROR_WANT_READ in Direct Send (HTTP→HTTPS, HTTPS→HTTPS)** ✅
**Priority:** P0
**Location:** `proxy_try_epxmit()` line 1168

```c
case SSL_ERROR_WANT_READ:
  if (!sel) {
    if (proxy_add_xmitcache(rfd_ent, msg, len) < 0) {
      log_error("SSL cache full, closing connection (fd=%d)", rfd_ent->fd);
      PROXY_ENT_UNLOCK(rfd_ent);
      return -1;
    }
  }
  
  // ✅ FIX: Register EPOLLIN to wake up when SSL can read
  notify_add_ent(proxy_struct->ns, rfd_ent->fd,
                 NOTI_TYPE_IN|NOTI_TYPE_HUP, rfd_ent);
  
  PROXY_ENT_UNLOCK(rfd_ent);
  return 0;
```

---

### **Fix #3: EOF Handler (ALL MODES)** ✅
Already documented in previous analysis - same fix applies to all modes.

---

### **Fix #4: Graceful Shutdown After Cache Drain (ALL MODES)** ✅
Already documented - works for both plaintext and SSL.

---

## **6. MODE-SPECIFIC TESTING PLAN**

### **Test 1: HTTP→HTTP**
```bash
# No SSL, pure plaintext
curl -v -o /tmp/test.bin http://proxy/large-file
md5sum /tmp/test.bin
```

### **Test 2: HTTPS→HTTP (Your Original Case)**
```bash
# TLS termination
curl -vk -o /tmp/test.bin https://proxy/large-file
md5sum /tmp/test.bin
```

### **Test 3: HTTP→HTTPS**
```bash
# TLS origination
curl -v -o /tmp/test.bin http://proxy-to-https-backend/large-file
md5sum /tmp/test.bin
```

### **Test 4: HTTPS→HTTPS**
```bash
# TLS transit (most complex)
curl -vk -o /tmp/test.bin https://proxy-to-https-backend/large-file
md5sum /tmp/test.bin
```

### **Test 5: SSL Renegotiation (HTTP→HTTPS, HTTPS→HTTPS)**
```bash
# Force SSL renegotiation mid-transfer
openssl s_client -connect proxy:443 \
  -reconnect -prexit < large-request.txt
```

---

## **7. CRITICAL FINDINGS SUMMARY**

### **Universal Bugs (All Modes):**
1. ❌ EAGAIN without EPOLLOUT (plaintext path)
2. ❌ EOF ignores peer cache
3. ❌ Partial write cache overflow closes connection

### **SSL-Specific Bugs (HTTPS modes):**
4. ❌ SSL_ERROR_WANT_READ without event registration (cache drain)
5. ❌ SSL_ERROR_WANT_READ without event registration (direct send)
6. ❌ SSL renegotiation can deadlock

### **Impact Matrix:**
```
Mode          │ Data Loss │ Stall Risk │ Severity
──────────────┼───────────┼────────────┼──────────
HTTP→HTTP     │    ✅     │     ✅     │   HIGH
HTTPS→HTTP    │    ✅✅   │     ✅     │ CRITICAL
HTTP→HTTPS    │    ✅     │    ✅✅    │ CRITICAL
HTTPS→HTTPS   │   ✅✅    │   ✅✅✅   │ CRITICAL
```

--- 

Completed: *Compare flow control paths across all proxy modes* (3/4)

## **COMPREHENSIVE CONCLUSION**

Yes, you're absolutely correct! **All proxy modes** suffer from these flow control issues:

### **The Problems Are Universal:**

1. **HTTP→HTTP**: Plaintext `send()` EAGAIN without EPOLLOUT
2. **HTTPS→HTTP**: Same as #1, plus your gzip issue (confirmed in logs)
3. **HTTP→HTTPS**: SSL write `WANT_READ` without **any** event registration
4. **HTTPS→HTTPS**: Combines all issues - double SSL complexity

### **Root Cause:**
The flow control logic was designed **mode-agnostic**, but the event registration paths were implemented **mode-specific** with gaps:
- Plaintext path: Missing EPOLLOUT on EAGAIN
- SSL path: Missing EPOLLIN on `SSL_ERROR_WANT_READ`
- EOF path: Mode-agnostic but broken for all

### **Why SSL Modes Are Worse:**
`SSL_ERROR_WANT_READ` is unique to TLS:
- During handshake/renegotiation, `SSL_write()` may need to **read** first
- Current code caches data but **registers NO events**
- Socket goes permanently silent → deadlock

### **The Fix Must Handle:**
✅ Plaintext EAGAIN → EPOLLOUT  
✅ SSL WANT_WRITE → EPOLLOUT  
✅ SSL WANT_READ → **EPOLLIN** ← **NEW REQUIREMENT**  
✅ EOF with peer cache → Graceful shutdown  
✅ All 4 proxy mode combinations

Ready to implement the comprehensive fix that works for **all modes**! 🎯