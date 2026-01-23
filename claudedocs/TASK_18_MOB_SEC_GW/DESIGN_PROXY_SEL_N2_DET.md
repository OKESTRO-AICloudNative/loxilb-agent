# Implementation Design: PROXY_SEL_N2_DET - Deterministic Single-Backend Selection

## Overview

**Feature**: Add deterministic single-backend selection mode for N2 SCTP proxy  
**Mode**: `PROXY_SEL_N2_DET` (value: 12)  
**Purpose**: Route all UE traffic to a single active AMF endpoint instead of hash-based distribution

---

## Current Behavior (PROXY_SEL_N2)

```
gNB Message → Parse RAN_UE_NGAP_ID → Hash(ID) % n_eps → Select AMF[hash_result]
```

**Characteristics:**
- Distributes UE sessions across multiple AMF endpoints
- Hash-based: `hash = (id >> 16 ^ id) % max_ep`
- Each UE consistently routed to same AMF (session affinity)
- Load balanced across all active endpoints

---

## New Behavior (PROXY_SEL_N2_DET)

```
gNB Message → Select Primary AMF (first active) → Route to AMF[0]
                    ↓ (if AMF[0] fails)
              Select Next Active AMF → Route to AMF[next]
```

**Characteristics:**
- **All** UE traffic goes to **single active AMF**
- Deterministic: Always pick first active endpoint (active-primary model)
- Failover: Automatically switch to next available AMF when primary fails
- Failback: When primary recovers, traffic returns to primary

---

## Design Goals

1. ✅ **Simplicity**: Single active backend for all traffic
2. ✅ **Deterministic**: Predictable routing (no hash randomness)
3. ✅ **High Availability**: Automatic failover to backup AMFs
4. ✅ **Minimal Code Changes**: Reuse existing failover infrastructure
5. ✅ **Protocol Compatibility**: Maintain NGAP message handling (broadcast, etc.)

---

## All Endpoints Inactive - Critical Bug Fix

### Current Problem (PROXY_SEL_N2)

**Bug discovered**: When all endpoints are inactive (`n_rfd_active = 0`), the existing PROXY_SEL_N2 code has undefined behavior:

```c
// In ngap_helper.c line 122:
return hash % max_ep;  // If max_ep (n_rfd_active) = 0 → DIVISION BY ZERO! 💥
```

**Impact:**
- Application crash
- Undefined behavior
- No graceful degradation

### Solution (Both Modes)

**Add safety check at the beginning of both cases:**

```c
if (n_rfd_active == 0) {
  log_error("n2: no active endpoints available");
  return PROXY_SEL_EP_DROP;
}
```

**Result:**
- ✅ Graceful connection drop
- ✅ Clear error logging
- ✅ Consistent behavior across modes
- ✅ No crashes

### Behavior When All Endpoints Inactive

Both `PROXY_SEL_N2` and `PROXY_SEL_N2_DET` now have **identical behavior**:

1. **Check**: `n_rfd_active == 0`
2. **Log**: Error message indicating no endpoints
3. **Return**: `PROXY_SEL_EP_DROP`
4. **Effect**: `proxy_multiplexor()` returns `-1` → triggers `proxy_pdestroy()` → client connection closed

**Timeline:**
```
All AMF endpoints fail
    ↓
n_rfd_active = 0
    ↓
proxy_select_ep() returns PROXY_SEL_EP_DROP
    ↓
proxy_multiplexor() returns -1
    ↓
proxy_notifier() goto restart
    ↓
proxy_pdestroy() called
    ↓
Client connection gracefully closed
    ↓
Cleanup: Release resources, remove from fdlist
```

---

## Implementation Details

### 1. Data Structure Changes

**File**: `loxilb-ebpf/common/sockproxy.h`

Already defined:
```c
#define PROXY_SEL_N2_DET    12
```

**New field in `proxy_fd_ent_t`**:
```c
struct proxy_fd_ent {
  // ... existing fields ...
  int primary_ep_idx;     // Index of current primary endpoint (-1 = not set)
  // ... existing fields ...
};
```

**Purpose**: Track which endpoint is currently the active primary.

---

### 2. Endpoint Selection Logic

**File**: `loxilb-ebpf/common/sockproxy.c`

**Function**: `proxy_select_ep()` - Lines 1720-1773

#### Current Code (PROXY_SEL_N2) - Needs Bug Fix:
```c
case PROXY_SEL_N2:
    // ⚠️ BUG: Missing safety check - will crash if n_rfd_active == 0
    *ep = ngap_proto_epsel_helper(inbuf, insz, n_rfd_active, &do_buf);
    if (do_buf) {
      if (pfe->setup_msg != NULL) free(pfe->setup_msg);
      pfe->setup_msg = malloc(insz);
      assert(pfe->setup_msg);
      memcpy(pfe->setup_msg, inbuf, insz);
      pfe->setup_msg_len = insz;
    }
    if (*ep < 0 || *ep > n_rfd_active) {
      if (*ep == -2 && pfe->odir && pfe->ep_num > 0) {
        log_trace("drop n2 ep(%d)", pfe->ep_num);
        return PROXY_SEL_EP_DROP;
      }
      return PROXY_SEL_EP_BC;
    }

    int real_ep = -1;
    for (int i = 0; i < pfe->n_rfd; i++) {
      if (pfe->rfd_ent[i] == NULL) {
        continue;
      }
      real_ep++;
      if (real_ep == *ep) {
        *ep = i;
        break;
      }
    }
    break;
```

#### Fixed Code (PROXY_SEL_N2) - Add Safety Check:
```c
case PROXY_SEL_N2:
    // Safety check: No active endpoints
    if (n_rfd_active == 0) {
      log_error("n2: no active endpoints available");
      return PROXY_SEL_EP_DROP;
    }
    
    *ep = ngap_proto_epsel_helper(inbuf, insz, n_rfd_active, &do_buf);
    if (do_buf) {
      if (pfe->setup_msg != NULL) free(pfe->setup_msg);
      pfe->setup_msg = malloc(insz);
      assert(pfe->setup_msg);
      memcpy(pfe->setup_msg, inbuf, insz);
      pfe->setup_msg_len = insz;
    }
    if (*ep < 0 || *ep > n_rfd_active) {
      if (*ep == -2 && pfe->odir && pfe->ep_num > 0) {
        log_trace("drop n2 ep(%d)", pfe->ep_num);
        return PROXY_SEL_EP_DROP;
      }
      return PROXY_SEL_EP_BC;
    }

    int real_ep = -1;
    for (int i = 0; i < pfe->n_rfd; i++) {
      if (pfe->rfd_ent[i] == NULL) {
        continue;
      }
      real_ep++;
      if (real_ep == *ep) {
        *ep = i;
        break;
      }
    }
    break;
```

#### New Code (PROXY_SEL_N2_DET):
```c
case PROXY_SEL_N2_DET:
    // Safety check: No active endpoints (same as PROXY_SEL_N2)
    if (n_rfd_active == 0) {
      log_error("n2-det: no active endpoints available");
      return PROXY_SEL_EP_DROP;
    }
    
    // Parse message for broadcast detection and setup buffering
    {
      int sel_result = ngap_proto_epsel_helper(inbuf, insz, n_rfd_active, &do_buf);
      
      // Buffer setup messages for replay during failover
      if (do_buf) {
        if (pfe->setup_msg != NULL) free(pfe->setup_msg);
        pfe->setup_msg = malloc(insz);
        assert(pfe->setup_msg);
        memcpy(pfe->setup_msg, inbuf, insz);
        pfe->setup_msg_len = insz;
      }
      
      // Check for broadcast messages (NG Setup, NG Reset, etc.)
      if (sel_result < 0) {
        if (sel_result == -2 && pfe->odir && pfe->ep_num > 0) {
          log_trace("drop n2-det ep(%d)", pfe->ep_num);
          return PROXY_SEL_EP_DROP;
        }
        // Broadcast to all active endpoints
        return PROXY_SEL_EP_BC;
      }
    }
    
    // Deterministic single-backend selection
    {
      int primary_idx = -1;
      int first_active = -1;
      
      // Find first active endpoint
      for (int i = 0; i < pfe->n_rfd; i++) {
        if (pfe->rfd_ent[i] != NULL) {
          if (first_active < 0) {
            first_active = i;
          }
          // Check if current primary is still active
          if (pfe->primary_ep_idx == i) {
            primary_idx = i;
            break;
          }
        }
      }
      
      // Primary selection logic:
      // 1. If primary is set and still active, use it
      // 2. Otherwise, select first active endpoint as new primary
      if (primary_idx >= 0) {
        *ep = primary_idx;
        log_trace("n2-det: using existing primary ep[%d]", *ep);
      } else if (first_active >= 0) {
        pfe->primary_ep_idx = first_active;
        *ep = first_active;
        log_debug("n2-det: selected new primary ep[%d] (total active: %d)", 
                  *ep, n_rfd_active);
      } else {
        // This should never happen due to early check, but keep for safety
        log_error("n2-det: unexpected - no active endpoints found");
        return PROXY_SEL_EP_DROP;
      }
    }
    break;
```

**Key Logic:**
1. **Parse message**: Still use `ngap_proto_epsel_helper()` for broadcast detection and setup buffering
2. **Check broadcast**: If result is `-2`, broadcast to all AMFs (NG Setup, NG Reset)
3. **Primary selection**:
   - If `primary_ep_idx` is set and active → use it
   - Else, select first active endpoint as new primary
   - Update `primary_ep_idx`
4. **Result**: Single endpoint index returned

---

### 3. Initialization

**File**: `loxilb-ebpf/common/sockproxy.c`

**Function**: `proxy_notifier()` - Line 2243 (new connection setup)

```c
npfe1 = calloc(1, sizeof(*npfe1));
assert(npfe1);
npfe1->stype = PROXY_SOCK_ACTIVE;
npfe1->fd = new_sd;
npfe1->seltype = pfe->seltype;
npfe1->ep_num = -1;
npfe1->primary_ep_idx = -1;  // NEW: Initialize primary index
npfe1->head = ent;
npfe1->ssl = ssl;
```

---

### 4. Failover Handling

**File**: `loxilb-ebpf/common/sockproxy.c`

**Function**: `proxy_release_rfd_ctx()` - Lines 1588-1641

#### Add Primary Invalidation:

```c
static void
proxy_release_rfd_ctx(proxy_fd_ent_t *pfe)
{
  proxy_fd_ent_t *fd_ent;
  int n = 0;

  if (pfe->seltype == PROXY_SEL_N2 || pfe->seltype == PROXY_SEL_N2_DET) {
    if (pfe->odir) {
      for (int i = 0; n < pfe->n_rfd && i < MAX_PROXY_EP; i++) {
        fd_ent = pfe->rfd_ent[i];
        if (fd_ent) {
          PROXY_ENT_LOCK(fd_ent);
          for (int j = 0; j < fd_ent->n_rfd; j++) {
            if (fd_ent->rfd_ent[j] == pfe) {
              fd_ent->rfd_ent[j] = NULL;
              
              // NEW: Invalidate primary if this was the primary endpoint
              if (fd_ent->seltype == PROXY_SEL_N2_DET && 
                  fd_ent->primary_ep_idx == j) {
                fd_ent->primary_ep_idx = -1;
                log_debug("n2-det: primary ep[%d] failed, will failover", j);
              }
            }
          }
          PROXY_ENT_UNLOCK(fd_ent);
        }
        pfe->rfd[i] = -1;
        n++;
      }
      pfe->n_rfd = 0;
      return;
    }
  }
  
  // ... rest of function unchanged ...
}
```

**Effect**: When primary AMF fails, `primary_ep_idx` is cleared. Next message will select new primary (first active).

---

### 5. Failback Behavior (Optional Enhancement)

**Scenario**: Primary AMF recovers after being down

**Current behavior**: 
- `try_setup_inactive_ep()` reconnects failed endpoints
- Once reconnected, endpoint becomes available
- **PROXY_SEL_N2_DET**: Will automatically use it if it's endpoint[0]

**Failback options:**

#### Option A: Natural Failback (Recommended)
- No code changes needed
- When primary (ep[0]) recovers, it becomes active again
- Next message selection will pick ep[0] as new primary
- Simple, automatic failback

#### Option B: Explicit Failback Trigger
```c
// In try_setup_inactive_ep() after successful reconnection:
if (pfe->seltype == PROXY_SEL_N2_DET && i == 0) {
  // Endpoint 0 is the preferred primary
  pfe->primary_ep_idx = -1;  // Reset to trigger re-selection
  log_info("n2-det: primary endpoint recovered, will failback");
}
```

**Recommendation**: Use Option A for simplicity.

---

### 6. Send Logic

**File**: `loxilb-ebpf/common/sockproxy.c`

**Function**: `proxy_send()` - Lines 333-343

**No changes needed** - already handles SCTP correctly:

```c
static int
proxy_send(proxy_fd_ent_t *pfe, uint8_t *sbuf, size_t len)
{
  if (pfe->seltype == PROXY_SEL_N2 || pfe->seltype == PROXY_SEL_N2_DET) {
    return sctp_sendmsg(pfe->fd,
                (uint8_t *)(sbuf), len,
                 NULL, 0,
                 pfe->ppid,
                 0, 0, 0, 0);
  } else {
    return send(pfe->fd, sbuf, len, MSG_DONTWAIT|MSG_NOSIGNAL);
  }
}
```

Just update condition to include `PROXY_SEL_N2_DET`.

---

### 7. Setup and Initialization

**File**: `loxilb-ebpf/common/sockproxy.c`

**Function**: `proxy_notifier()` - Line 2289

```c
if (pfe->seltype == PROXY_SEL_N2 || 
    pfe->seltype == PROXY_SEL_N2_DET || 
    protocol == IPPROTO_SCTP) {
  if (setup_proxy_path(&key, &rkey, npfe1, NULL)) {
    log_error("proxy setup failed %d - proto %d(sel %d)", 
              fd, protocol, pfe->seltype);
    goto restart;
  }
}
```

Update condition to include `PROXY_SEL_N2_DET`.

---

### 8. PPID Setting

**File**: `loxilb-ebpf/common/sockproxy.c`

**Function**: `proxy_notifier()` - Line 2252

```c
if (npfe1->seltype == PROXY_SEL_N2 || 
    npfe1->seltype == PROXY_SEL_N2_DET) {
  npfe1->ppid = htonl(60);  // NGAP PPID
}
```

Also in `setup_proxy_path()` - Line 1986:
```c
if (npfe1->seltype == PROXY_SEL_N2 || 
    npfe1->seltype == PROXY_SEL_N2_DET) {
  npfe2->ppid = htonl(60);
}
```

---

## Complete File Changes Summary

### File: `loxilb-ebpf/common/sockproxy.h`

```diff
struct proxy_fd_ent {
  pthread_rwlock_t lock;
  int used;
  int fd;
#define MAX_PROXY_EP LLB_MAX_NXFRMS
  int rfd[MAX_PROXY_EP];
  struct proxy_fd_ent *rfd_ent[MAX_PROXY_EP];
  proxy_ep_val_t epinfo[MAX_PROXY_EP];
  int n_rfd;
  int mode;
  int ep_num;
  int lsel;
  int protocol;
  int seltype;
  int odir;
  int ssl_err;
+ int primary_ep_idx;     // Primary endpoint index for PROXY_SEL_N2_DET
  uint32_t _id;
  proxy_socktype_t stype;
  // ... rest unchanged
};
```

### File: `loxilb-ebpf/common/sockproxy.c`

**Changes required in 7 locations:**

1. ✅ `proxy_send()` - Line 334 (add PROXY_SEL_N2_DET to condition)
2. ✅ `proxy_select_ep()` - Line 1732 (⚠️ **BUG FIX**: Add safety check to existing PROXY_SEL_N2)
3. ✅ `proxy_select_ep()` - Line 1732+ (**NEW CASE** for PROXY_SEL_N2_DET)
4. ✅ `proxy_release_rfd_ctx()` - Line 1590 (add PROXY_SEL_N2_DET to condition + primary invalidation)
5. ✅ `setup_proxy_path()` - Line 1986 (add PROXY_SEL_N2_DET PPID setting)
6. ✅ `proxy_notifier()` - Line 2252 (add PROXY_SEL_N2_DET PPID setting)
7. ✅ `proxy_notifier()` - Line 2289 (add PROXY_SEL_N2_DET to condition)

---

## Behavior Comparison

### Scenario: 3 AMF Endpoints (ep0, ep1, ep2)

| Event | PROXY_SEL_N2 (Hash) | PROXY_SEL_N2_DET (Deterministic) |
|-------|---------------------|----------------------------------|
| Initial state | All 3 active | All 3 active, **ep0 is primary** |
| UE-1 connects | Hash → ep0 | **ep0** (primary) |
| UE-2 connects | Hash → ep1 | **ep0** (primary) |
| UE-3 connects | Hash → ep2 | **ep0** (primary) |
| NG Setup | Broadcast → all 3 | Broadcast → all 3 |
| ep0 fails | UE-1 fails, others OK | **All UEs failover → ep1** becomes primary |
| New UE-4 | Hash → ep1 | **ep1** (current primary) |
| **All endpoints fail** | **Drop connection** ⚠️ | **Drop connection** ⚠️ |
| ep0 recovers | Available for new UEs | **Failback → ep0** becomes primary again |

---

## Testing Plan

### 1. Basic Functionality
```bash
# Configure proxy with PROXY_SEL_N2_DET mode
# Setup: 1 gNB, 3 AMF endpoints

Test 1: Single backend selection
- Send 10 UE registration messages
- Verify: All go to ep[0]

Test 2: Broadcast messages
- Send NG Setup Request
- Verify: Message sent to all 3 AMFs
```

### 2. Failover Testing
```bash
Test 3: Primary failure
- Kill ep[0] AMF process
- Send new UE message
- Verify: Traffic switches to ep[1]
- Verify: Setup message replayed to ep[1]

Test 4: Secondary failure
- ep[0] already down, ep[1] active
- Kill ep[1]
- Verify: Traffic switches to ep[2]

Test 5: All endpoints fail
- Kill all AMFs
- Send UE message
- Verify: Connection closed gracefully
```

### 3. Failback Testing
```bash
Test 6: Primary recovery
- ep[0] down, traffic on ep[1]
- Restart ep[0]
- Wait for reconnection (try_setup_inactive_ep)
- Send new UE message
- Verify: Traffic returns to ep[0]
```

### 4. Stress Testing
```bash
Test 7: Rapid failover
- Repeatedly kill/restart AMFs
- Continuously send UE traffic
- Verify: No message loss, clean failovers

Test 8: Setup message replay
- Kill primary AMF
- Verify: Setup message replayed to new primary
- Verify: New primary accepts connection
```

---

## Logging Enhancements

Add debug logging for observability:

```c
// On primary selection
log_debug("n2-det: primary_ep_idx=%d, selected ep[%d], active_count=%d",
          pfe->primary_ep_idx, *ep, n_rfd_active);

// On failover
log_info("n2-det: primary ep[%d] failed, invalidating", 
         fd_ent->primary_ep_idx);

// On reconnection
log_info("n2-det: ep[%d] reconnected, available for selection", i);
```

---

## Performance Considerations

**PROXY_SEL_N2_DET advantages:**
- ✅ **Lower latency**: Single AMF connection (no hash computation)
- ✅ **Better caching**: All state in one AMF (better memory locality)
- ✅ **Easier debugging**: All traffic to one endpoint

**PROXY_SEL_N2_DET disadvantages:**
- ❌ **No load distribution**: Single AMF handles all traffic
- ❌ **Underutilized resources**: Backup AMFs idle until failover
- ❌ **Failover disruption**: All UEs affected when primary fails

**Use case recommendation:**
- **PROXY_SEL_N2**: High-traffic deployments, horizontal scaling needed
- **PROXY_SEL_N2_DET**: Testing, small deployments, active-standby preferred

---

## API/Configuration Changes

### Go API (pkg/loxinlp/dpbroker_linux.go)

Need to expose `PROXY_SEL_N2_DET` mode:

```go
const (
    ProxySelectRR    = 0
    ProxySelectHash  = 1
    ProxySelectN2    = 2
    ProxySelectN2Det = 12  // NEW
)
```

### Configuration Example

```bash
# REST API
curl -X POST http://loxilb:11111/config/loadbalancer \
  -d '{
    "serviceIP": "10.0.0.1",
    "servicePort": 38412,
    "protocol": "sctp",
    "endpoints": [
      {"ip": "192.168.1.10", "port": 38412},
      {"ip": "192.168.1.11", "port": 38412},
      {"ip": "192.168.1.12", "port": 38412}
    ],
    "proxyMode": "full",
    "selectMode": "n2-det"
  }'
```

---

## Migration Path

### From PROXY_SEL_N2 → PROXY_SEL_N2_DET

1. **No data loss**: Both modes handle same protocol
2. **Configuration change**: Update `select` parameter
3. **Behavior change**: Traffic consolidates to single AMF
4. **Monitoring**: Watch AMF resource utilization

### Rollback

Simply change `select` back to `PROXY_SEL_N2` (value: 2).

---

## Future Enhancements

1. **Priority-based selection**: Use endpoint priority instead of index
2. **Health-based selection**: Select based on endpoint health score
3. **Manual failover**: API to force primary change
4. **Affinity groups**: Different primaries for different gNB groups

---

## Implementation Checklist

- [ ] **Add safety check for `n_rfd_active == 0` in existing PROXY_SEL_N2** (bug fix!)
- [ ] Implement `PROXY_SEL_N2_DET` case in `proxy_select_ep()`
- [ ] Update `proxy_send()` condition
- [ ] Update `proxy_release_rfd_ctx()` for primary invalidation
- [ ] Update `setup_proxy_path()` PPID setting
- [ ] Update `proxy_notifier()` conditions (2 places)
- [ ] Add initialization (`primary_ep_idx = -1`)
- [ ] Add logging statements
- [ ] Write unit tests
- [ ] Update Go API
- [ ] Update documentation
- [ ] Test failover scenarios
- [ ] Validate NG Setup replay
- [ ] Test "all endpoints inactive" scenario for both modes
- [ ] Validate NG Setup replay

---

## Conclusion

**PROXY_SEL_N2_DET** provides a simple, deterministic routing strategy:
- ✅ Single active backend (active-primary model)
- ✅ Automatic failover with setup replay
- ✅ Minimal code changes (reuse existing infrastructure)
- ✅ Easy to understand and debug
- ✅ Suitable for testing and small-scale deployments

The implementation leverages existing failover mechanisms while simplifying the selection logic to always use a single primary endpoint.
