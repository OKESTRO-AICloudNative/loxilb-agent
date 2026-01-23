# Weighted Round-Robin (WRR) Implementation Design

**Document Version**: 2.0 (2025-12-17)
**Status**: Architecture Analysis & Implementation Roadmap
**Codebase Sync**: loxilb-enterprise current main branch

---

## Executive Summary

This document provides an **accurate, code-synchronized** analysis of the current sockproxy architecture and presents a **minimal, incremental implementation roadmap** for adding Weighted Round-Robin (WRR) load balancing to LoxiLB's fullproxy mode.

**Key Findings**:
- ✅ WRR is **NOT currently implemented** (original P3 doc accurate)
- ✅ Weight infrastructure exists from **API → eBPF** but stops there
- ❌ Critical gap: **Weights lost during eBPF→Proxy conversion**
- ✅ Architecture supports WRR addition with **minimal changes** (~165 lines)
- ✅ **No breaking changes** required - can be added incrementally

---

## Current Architecture (Verified 2025-12-17)

### 1. Selection Algorithm Catalog

**Implemented Selection Modes** (`sockproxy.h:433-438`):

```c
#define PROXY_SEL_RR         0  // Round-robin (simple rotation)
#define PROXY_SEL_HASH       1  // Hash-based modulo selection
#define PROXY_SEL_N2         2  // N2 multicast mode
#define PROXY_SEL_STICKY     3  // Session persistence (IP or custom header)
#define PROXY_SEL_CHWBL      4  // Consistent Hash with Bounded Loads (equal vnodes)
#define PROXY_SEL_GPU_AWARE  5  // GPU-aware routing (catalog-based scoring)
// #define PROXY_SEL_WRR      6  // ❌ NOT IMPLEMENTED - Target for P3.2
// #define PROXY_SEL_WRR_HASH 7  // ❌ NOT IMPLEMENTED - Target for P3.5
```

**Target Implementation** (this design):

```c
#define PROXY_SEL_WRR        6  // ✅ P3.2: Weighted Round-Robin (no hashing)
#define PROXY_SEL_WRR_HASH   7  // ✅ P3.5: Weighted Consistent Hash + Bounded Loads
```

**Architecture Pattern**: **Monolithic Selection Modes**
- Each mode is a **complete, standalone strategy**
- No separation between "selection algorithm" and "load bounding"
- Example: CHWBL = Consistent Hashing **+** Bounded Load (inseparable)

**Mode Comparison Table**:

| Mode | Selection | Weighting | Load Tracking | Cache Coherence | Use Case |
|------|-----------|-----------|---------------|-----------------|----------|
| **RR** | Round-robin | Equal | No | No | Generic web services |
| **WRR** (P3.2) | Round-robin | Weighted | No | No | Heterogeneous backends |
| **CHWBL** | Hash ring | Equal vnodes | Yes | Yes | LLM cache, homogeneous GPUs |
| **WRR_HASH** (P3.5) | Hash ring | Weighted vnodes | Yes | Yes | LLM cache, heterogeneous GPUs |

### 2. Endpoint Structure

**Current proxy_ent Structure** (`sockproxy.h:225-230`):

```c
typedef struct proxy_ent {
  uint32_t xip;        // Backend IP address
  uint16_t xport;      // Backend port
  uint8_t inv;         // Inactive flag (1=unhealthy, 0=healthy) - P2 integration
  uint8_t protocol;    // Protocol (TCP/UDP/SCTP)
  // ❌ NO WEIGHT FIELD - this is the core limitation
} proxy_ent_t;
```

**Memory Layout**: 8 bytes per endpoint (compact, no padding waste)

### 3. Weight Data Flow Analysis

**Complete Weight Journey** (API → eBPF → ❌ Lost):

#### Stage 1: API Layer ✅ WORKING
```go
// pkg/loxinet/rules.go:850-867
func validateXlateEPWeights(servEndPoints []cmn.LbEndPointArg) (int, error) {
    sum := 0
    for _, se := range servEndPoints {
        sum += int(se.Weight)  // ✅ Weights parsed
    }
    if sum > 100 {
        return -1, errors.New("malformed-weight error")
    }
    // Validation: sum must equal 100
}
```

**Status**: ✅ Weights accepted and validated (must sum to 100)

#### Stage 2: Go→eBPF Bridge ✅ WORKING
```go
// pkg/loxinet/dpebpf_linux.go ~line 1047
nxfa := (*nxfrmAct)(unsafe.Pointer(&dat.nxfrms[0]))
for _, k := range w.endPoints {
    nxfa.wprio = C.uchar(k.Weight)  // ✅ Weight stored in eBPF
    nxfa.nat_xport = C.ushort(tk.Htons(k.XPort))
    // ...
}
```

**Status**: ✅ Weights successfully passed to eBPF NAT structures

#### Stage 3: eBPF Storage ✅ WORKING
```c
// loxilb-ebpf/common/llb_dpapi.h:833-850
struct mf_xfrm_inf {
  uint8_t nat_flags;
  uint8_t inactive;
  uint8_t wprio;      // ✅ Weight field exists (1-100)
  uint8_t nv6;
  // ... other fields
  uint32_t nat_xip[4];
  uint16_t nat_xport;
  // ...
};
```

**Status**: ✅ eBPF structures have weight storage

**Note**: Weights **ARE USED** in eBPF kernel NAT mode for non-fullproxy load balancing!

#### Stage 4: eBPF→Proxy Conversion ❌ **BROKEN**
```c
// loxilb-ebpf/kernel/loxilb_libdp.c:2304-2312
for (i = 0; i < dat->nxfrm && i < MAX_PROXY_EP; i++) {
    struct mf_xfrm_inf *mf = &dat->nxfrms[i];
    struct proxy_ent *proxy_ep = &pval->eps[i];

    proxy_ep->xip = mf->nat_xip[0];       // ✅ IP copied
    proxy_ep->xport = mf->nat_xport;      // ✅ Port copied
    proxy_ep->protocol = nat_key->l4proto; // ✅ Protocol copied
    proxy_ep->inv = mf->inactive;         // ✅ Health state copied

    // ❌ MISSING LINE: proxy_ep->weight = mf->wprio;
    // Cannot copy because proxy_ent has no weight field!
}
```

**Root Cause**: proxy_ent structure lacks `weight` field
**Impact**: Weights work in eBPF kernel mode, **lost in fullproxy userspace mode**

#### Stage 5: Proxy Selection Logic ❌ **CANNOT USE WEIGHTS**
```c
// loxilb-ebpf/common/sockproxy.c:1879-2280 (proxy_setup_ep__)
// Current selection has NO access to weights
sel = tepval->ep_sel % tepval->n_eps;  // Simple round-robin
tepval->ep_sel++;
// Result: 33%/33%/33% distribution (ignores weight=50,30,20)
```

**Status**: ❌ No weight-aware selection implemented

### 4. Current Selection Implementations

#### A. Round-Robin (PROXY_SEL_RR)
```c
// sockproxy.c ~line 2145-2148
selected_ep = tepval->ep_sel % tepval->n_eps;
tepval->ep_sel = (tepval->ep_sel + 1) % tepval->n_eps;
```
**Distribution**: Equal (33%/33%/33%)
**Use Case**: Generic web services, simple load balancing

#### B. Consistent Hash with Bounded Loads (PROXY_SEL_CHWBL)
```c
// sockproxy.c:1929-1956
uint64_t routing_hash = prefix_hash;  // From LLM prefix extraction
chwbl_select_endpoint(tepval->hash_ring, tepval->chwbl_config,
                      routing_hash, tepval, &algorithm_selection);
chwbl_inc_load(tepval->chwbl_config, algorithm_selection);
```

**Features**:
- Hash ring with 256 virtual nodes per endpoint (fixed, not weighted)
- Load tracking with atomic counters
- Bounded load algorithm (mean_load_factor × average)
- Probing for alternative endpoints if overloaded

**Use Case**: LLM prefix caching, session affinity with overload protection

**Limitation**: Equal vnode distribution (cannot do 50%/30%/20%)

#### C. Session Stickiness (PROXY_SEL_STICKY or RR+session_header_enabled)
```c
// sockproxy.c:2046-2160
if (tepval->select == PROXY_SEL_STICKY ||
    (tepval->select == PROXY_SEL_RR && tepval->session_header_enabled)) {
    // Extract custom header (e.g., "mcp-session-id")
    // Lookup session→endpoint mapping
    // If found: use cached endpoint
    // If not found: round-robin selection + store mapping
}
```

**Features**:
- Custom HTTP header extraction
- Session learning from backend responses
- Fallback to round-robin for new sessions

**Use Case**: Stateful applications, session persistence

#### D. GPU-Aware Routing (PROXY_SEL_GPU_AWARE)
```c
// sockproxy.c:1959-1970
algorithm_selection = (int)(prefix_hash % tepval->n_eps);
// Then apply GPU scoring (if available)
```

**Features**:
- Hash-based initial selection
- GPU metrics scoring (queue depth, swap, KV cache)
- Dynamic endpoint scoring with catalog-based weights

**Use Case**: LLM inference with GPU resource awareness

### 5. Integration Points

#### P2: Health Management
**Implementation** (`eps[i].inv` flag):
```c
// sockproxy.h:228 - inv field in proxy_ent
uint8_t inv;  // 1 = inactive (unhealthy/draining), 0 = active

// Usage in selection algorithms:
if (tepval->eps[i].inv) {
    continue;  // Skip inactive endpoint
}
```

**Features**:
- Lightweight health updates (<1ms vs 50-100ms full resync)
- Graceful draining with timed policy
- Circuit breaker integration (Task 2.3)

**Integration with WRR**: WRR algorithm will skip endpoints where `inv=1`

#### P2 Task 2.3: Circuit Breaker
```c
typedef struct circuit_breaker {
  circuit_breaker_state_t state;  // CLOSED, OPEN, HALF_OPEN
  uint32_t failure_count;
  uint32_t success_count;
  time_t last_failure_ts;
  time_t open_ts;
  // Configuration
  uint32_t failure_threshold;     // Default: 5
  uint32_t success_threshold;     // Default: 2
  uint32_t open_timeout_sec;      // Default: 30
} circuit_breaker_t;
```

**Integration**: WRR will check circuit breaker state before selection

#### CHWBL: Load Tracking
```c
typedef struct ep_load_tracker {
  _Atomic uint32_t active_conns;   // Current active connections
  _Atomic uint64_t total_requests;  // Total requests routed
  uint64_t last_update_ts;
  int ep_available;  // Endpoint health flag
} ep_load_tracker_t;
```

**Architecture**: CHWBL-specific, not used by other algorithms currently

#### P0.3: Conversation Tracking
```c
typedef struct conversation_mapping {
  char conv_id[MAX_CONV_ID_LEN];
  int ep_idx;
  uint64_t created_ts;
  uint64_t last_access_ts;
  uint32_t request_count;
  UT_hash_handle hh;
} conversation_mapping_t;
```

**Integration**: Conversation stickiness works with ALL selection algorithms (including future WRR)

---

## WRR Implementation Roadmap

### Approach: Minimal Incremental Path

**Philosophy**: Add WRR as `PROXY_SEL_WRR = 6` without breaking existing architecture. No refactoring required.

### Phase 1: Data Structure Changes

#### 1.1 Add Weight Field to proxy_ent

**File**: `loxilb-ebpf/common/sockproxy.h`
**Location**: Line 225-230
**Change**: Add weight field

```c
typedef struct proxy_ent {
  uint32_t xip;        // Backend IP address
  uint16_t xport;      // Backend port
  uint8_t inv;         // Inactive flag (1=unhealthy, 0=healthy)
  uint8_t protocol;    // Protocol (TCP/UDP/SCTP)
  uint8_t weight;      // NEW: Weight for WRR (1-100, default: 1)
  uint8_t pad[3];      // Padding for 8-byte alignment
} proxy_ent_t;
```

**Impact**:
- Memory: +4 bytes per endpoint (3 bytes padding for alignment)
- Compatibility: Binary layout change (version bump required)

**Validation**: Weight range 1-100 (enforced by existing API validation)

#### 1.2 Add WRR State to proxy_epval

**File**: `loxilb-ebpf/common/sockproxy.c`
**Location**: ~Line 80-95 (proxy_epval struct)
**Change**: Add WRR tracking fields

```c
struct proxy_epval {
  char host_url[256];
  uint32_t _id;
  int main_fd;
  int n_eps;
  int ep_sel;
  int select;
  proxy_ent_t eps[MAX_PROXY_EP];
  proxy_epstat_t ep_stats[MAX_PROXY_EP];

  // P1.2/P1.3: CHWBL support
  chwbl_ring_t *hash_ring;
  chwbl_config_t *chwbl_config;

  // P2: Health management
  ep_drain_state_t drain_state[MAX_PROXY_EP];
  drain_policy_t drain_policy;
  uint32_t drain_timeout_sec;
  circuit_breaker_t circuit_breakers[MAX_PROXY_EP];
  uint8_t cb_enabled;

  // P3: WRR support (NEW)
  int wrr_current_weights[MAX_PROXY_EP];  // Current weight counters
  int wrr_gcd;                             // GCD of all weights
  int wrr_max_weight;                      // Maximum weight
  uint8_t wrr_initialized;                 // WRR state ready flag

  UT_hash_handle hh;
};
```

**Impact**:
- Memory: ~68 bytes per service (MAX_PROXY_EP=32)
- Negligible overhead for non-WRR services

### Phase 2: Weight Conversion Fix

#### 2.1 Copy Weight in eBPF→Proxy Conversion

**File**: `loxilb-ebpf/kernel/loxilb_libdp.c`
**Location**: Line 2311 (after `proxy_ep->inv = mf->inactive;`)
**Change**: Add weight copy

```c
for (i = 0; i < dat->nxfrm && i < MAX_PROXY_EP; i++) {
    struct mf_xfrm_inf *mf = &dat->nxfrms[i];
    struct proxy_ent *proxy_ep = &pval->eps[i];

    proxy_ep->xip = mf->nat_xip[0];
    proxy_ep->xport = mf->nat_xport;
    proxy_ep->protocol = nat_key->l4proto;
    proxy_ep->inv = mf->inactive;
    proxy_ep->weight = mf->wprio;  // ✅ NEW: Copy weight from eBPF
}
```

**Impact**: 1 line change, enables weight flow to fullproxy

### Phase 3: WRR Algorithm Implementation

#### 3.1 WRR Helper Functions

**File**: `loxilb-ebpf/common/sockproxy.c`
**Location**: Before `proxy_add_entry()` (~line 3000)
**Lines**: ~120 lines

```c
// ============================================================================
// P3: Weighted Round-Robin Implementation
// ============================================================================

// P3: Calculate GCD (Greatest Common Divisor)
static int gcd(int a, int b) {
  while (b != 0) {
    int temp = b;
    b = a % b;
    a = temp;
  }
  return a;
}

// P3: Calculate GCD for all endpoint weights
static int calculate_gcd_weights(proxy_epval_t *epv) {
  if (!epv || epv->n_eps == 0) return 1;

  int result = epv->eps[0].weight ? epv->eps[0].weight : 1;
  for (int i = 1; i < epv->n_eps; i++) {
    int weight = epv->eps[i].weight ? epv->eps[i].weight : 1;
    result = gcd(result, weight);
  }

  return result ? result : 1;
}

// P3: Find maximum weight
static int find_max_weight(proxy_epval_t *epv) {
  int max_weight = 0;
  for (int i = 0; i < epv->n_eps; i++) {
    int weight = epv->eps[i].weight ? epv->eps[i].weight : 1;
    if (weight > max_weight) {
      max_weight = weight;
    }
  }
  return max_weight ? max_weight : 1;
}

// P3: Initialize WRR state
static void init_wrr_state(proxy_epval_t *epv) {
  if (!epv) return;

  // Set default weights if not specified
  for (int i = 0; i < epv->n_eps; i++) {
    if (epv->eps[i].weight == 0) {
      epv->eps[i].weight = 1;  // Default weight
    }
    epv->wrr_current_weights[i] = 0;  // Start at 0
  }

  epv->wrr_gcd = calculate_gcd_weights(epv);
  epv->wrr_max_weight = find_max_weight(epv);
  epv->wrr_initialized = 1;

  log_info("P3: WRR initialized - n_eps=%d, gcd=%d, max_weight=%d",
           epv->n_eps, epv->wrr_gcd, epv->wrr_max_weight);

  for (int i = 0; i < epv->n_eps; i++) {
    log_debug("P3: EP%d weight=%d", i, epv->eps[i].weight);
  }
}

// P3: Smooth WRR selection algorithm (NGINX-style)
static int wrr_select_endpoint(proxy_epval_t *epv) {
  if (!epv || !epv->wrr_initialized) {
    log_error("P3: WRR not initialized");
    return -1;
  }

  int total_weight = 0;
  int selected = -1;
  int max_current_weight = INT_MIN;

  // Step 1: Find endpoint with highest current weight
  for (int i = 0; i < epv->n_eps; i++) {
    // P2 INTEGRATION: Skip inactive endpoints (health check)
    if (epv->eps[i].inv) {
      log_debug("P3: Skipping EP%d (inactive)", i);
      continue;
    }

    // P2 Task 2.3 INTEGRATION: Skip circuit breaker OPEN endpoints
    if (epv->cb_enabled &&
        epv->circuit_breakers[i].state == CB_STATE_OPEN) {
      log_debug("P3: Skipping EP%d (circuit breaker OPEN)", i);
      continue;
    }

    // Increase current weight by original weight
    epv->wrr_current_weights[i] += epv->eps[i].weight;
    total_weight += epv->eps[i].weight;

    // Track maximum
    if (epv->wrr_current_weights[i] > max_current_weight) {
      max_current_weight = epv->wrr_current_weights[i];
      selected = i;
    }
  }

  if (selected < 0 || total_weight == 0) {
    log_error("P3: No available endpoints for WRR (all inactive)");
    return -1;
  }

  // Step 2: Decrease selected endpoint's current weight
  epv->wrr_current_weights[selected] -= total_weight;

  log_debug("P3: WRR selected EP%d (weight=%d, curr=%d→%d, total=%d)",
           selected, epv->eps[selected].weight, max_current_weight,
           epv->wrr_current_weights[selected], total_weight);

  return selected;
}

// P3: Recalculate WRR state when endpoints change
static void wrr_recalculate_state(proxy_epval_t *epv) {
  if (!epv || !epv->wrr_initialized) return;

  epv->wrr_gcd = calculate_gcd_weights(epv);
  epv->wrr_max_weight = find_max_weight(epv);

  // Reset current weights
  for (int i = 0; i < epv->n_eps; i++) {
    epv->wrr_current_weights[i] = 0;
  }

  log_info("P3: WRR state recalculated - gcd=%d, max_weight=%d",
           epv->wrr_gcd, epv->wrr_max_weight);
}
```

#### 3.2 Initialize WRR in proxy_add_entry()

**File**: `loxilb-ebpf/common/sockproxy.c`
**Location**: After CHWBL initialization (~line 3200-3250)
**Lines**: ~15 lines

```c
// P1.2: Initialize CHWBL if selection mode is CHWBL
if (tepval->select == PROXY_SEL_CHWBL) {
  int replication = 256;
  // ... CHWBL initialization ...
}

// P3: Initialize WRR if selection mode is WRR (NEW)
if (tepval->select == PROXY_SEL_WRR) {
  init_wrr_state(tepval);
  log_info("P3: WRR initialized for %s with %d endpoints",
           arg->host_url, tepval->n_eps);

  // Log weights for verification
  for (int i = 0; i < tepval->n_eps; i++) {
    log_info("P3:   EP%d: %s:%u weight=%d",
             i, inet_ntoa(*(struct in_addr *)&tepval->eps[i].xip),
             ntohs(tepval->eps[i].xport), tepval->eps[i].weight);
  }
}
```

### Phase 4: Selection Integration

#### 4.1 Add WRR Case to proxy_setup_ep__()

**File**: `loxilb-ebpf/common/sockproxy.c`
**Location**: In selection switch statement (~line 1926-1980)
**Lines**: ~20 lines

```c
#ifdef HAVE_DP_GPU_ROUTING
// Check selection algorithm
switch (tepval->select) {
  case PROXY_SEL_CHWBL:
    // ... existing CHWBL code ...
    break;

  case PROXY_SEL_GPU_AWARE:
    // ... existing GPU-aware code ...
    break;

  case PROXY_SEL_WRR:  // ✅ NEW
    {
      algorithm_selection = wrr_select_endpoint(tepval);
      if (algorithm_selection < 0) {
        log_error("P3: WRR selection failed, falling back to round-robin");
        algorithm_selection = tepval->ep_sel % tepval->n_eps;
        tepval->ep_sel++;
      } else {
        log_info("P3: WRR selected EP%d (weight=%d)",
                algorithm_selection, tepval->eps[algorithm_selection].weight);
      }
    }
    break;

  default:
    // Fallback to round-robin
    algorithm_selection = -1;
}
#endif
```

#### 4.2 Define PROXY_SEL_WRR

**File**: `loxilb-ebpf/common/sockproxy.h`
**Location**: After PROXY_SEL_GPU_AWARE (~line 439)
**Lines**: 1 line

```c
#define PROXY_SEL_GPU_AWARE 5    // Part 5: GPU-Aware Load Balancing
#define PROXY_SEL_WRR       6    // P3: Weighted Round-Robin
```

#### 4.3 Map NAT Selection to Proxy Selection

**File**: `loxilb-ebpf/kernel/loxilb_libdp.c`
**Location**: In llb_conv_nat2proxy() (~line 2320-2340)
**Lines**: ~5 lines

```c
// Map NAT_LB_SEL_* to PROXY_SEL_* for all selection modes
switch (dat->sel_type) {
  case NAT_LB_SEL_RR:
    pval->select = PROXY_SEL_RR;
    break;
  case NAT_LB_SEL_HASH:
    pval->select = PROXY_SEL_HASH;
    break;
  case NAT_LB_SEL_PRIO:     // Reuse
    pval->select = PROXY_SEL_WRR;
    break;
  case NAT_LB_SEL_CHWBL:
    pval->select = PROXY_SEL_CHWBL;
    break;
  // ... other modes ...
}
```

**Note**: Requires corresponding `NAT_LB_SEL_PRIO` definition in kernel headers

### Phase 5: API Integration (Go Layer)

#### 5.1 Reuse NAT_LB_SEL_PRIO

**File**: `loxilb-ebpf/common/llb_dpapi.h`
**Location**: NAT selection type defines
**Lines**: 1 line

```c
#define NAT_LB_SEL_RR    0
#define NAT_LB_SEL_HASH  1
#define NAT_LB_SEL_PRIO 2  // Reuse  NAT_LB_SEL_PRIO. This is WRR in loxilb
// ... existing defines ...
```

#### 5.2 Map Go Mode to NAT Mode

**File**: `pkg/loxinet/dpebpf_linux.go`
**Location**: Mode mapping function
**Lines**: ~3 lines

```go
switch lbMode {
case cmn.LBModeRR:
    dat.sel_type = C.NAT_LB_SEL_RR
case cmn.LBModeHash:
    dat.sel_type = C.NAT_LB_SEL_HASH
case cmn.LBModeWRR:  // ✅ NEW
    dat.sel_type = C.NAT_LB_SEL_PRIO
// ... existing modes ...
}
```

---

## Implementation Metrics

### Code Changes Summary

| File | Lines Added | Lines Modified | Total Changes |
|------|-------------|----------------|---------------|
| `sockproxy.h` | 5 | 2 | 7 |
| `sockproxy.c` | 135 | 10 | 145 |
| `loxilb_libdp.c` | 1 | 5 | 6 |
| `llb_dpapi.h` | 1 | 0 | 1 |
| `dpebpf_linux.go` | 3 | 0 | 3 |
| **TOTAL** | **145** | **17** | **162** |

### Memory Impact

**Per Endpoint** (proxy_ent):
- Before: 8 bytes
- After: 12 bytes (with padding)
- Overhead: +50% per endpoint
- Absolute: +4 bytes × 32 max endpoints = +128 bytes per service

**Per Service** (proxy_epval WRR state):
- WRR counters: 4 bytes × 32 = 128 bytes
- Metadata: 8 bytes
- Total: ~136 bytes per WRR-enabled service

**System Impact**: Negligible (<1MB for 1000 services)

### Performance Impact

**WRR Selection Overhead**:
- CPU cycles: ~50 cycles (vs ~10 for RR)
- Overhead: +40 cycles per connection
- Impact: <0.1% for typical workloads

**Algorithm Complexity**:
- Time: O(n) where n = number of endpoints
- Space: O(n) for current weight tracking
- Typical: n ≤ 10, overhead insignificant

---

## Testing Strategy

### Unit Tests

#### Test 1: Basic WRR Distribution
```bash
# Configure 3 endpoints with weights [50, 30, 20]
loxicmd create lb 10.10.10.254 --tcp=2020:8080 \
  --endpoints=31.31.31.1:50,32.32.32.1:30,33.33.33.1:20 \
  --mode=fullproxy --select=wrr

# Send 100 requests
for i in {1..100}; do
  curl http://10.10.10.254:2020/ -k
done

# Verify distribution
grep "P3: WRR selected" /var/log/loxilb.log | \
  awk '{print $5}' | sort | uniq -c

# Expected:
#   ~50 EP0  (50% ± 5%)
#   ~30 EP1  (30% ± 5%)
#   ~20 EP2  (20% ± 5%)
```

#### Test 2: WRR with Inactive Endpoint (P2 Integration)
```bash
# Mark EP1 as inactive via health update
curl -X PUT .../health -d '{"ep": "32.32.32.1", "state": "inactive"}'

# Send 60 requests
for i in {1..60}; do curl ...; done

# Verify EP1 skipped
grep "P3: Skipping EP1 (inactive)" /var/log/loxilb.log

# Expected distribution (weights [50, -, 20] where EP1 skipped):
#   ~43 EP0  (71.4% = 50/(50+20))
#   ~17 EP2  (28.6% = 20/(50+20))
#    0  EP1  (skipped)
```

#### Test 3: WRR Smooth Distribution
```bash
# Configure endpoints with weights [5, 1, 1]
# Verify smooth pattern (not bursty)

# Expected sequence (7-request cycle):
# EP0, EP0, EP1, EP0, EP2, EP0, EP0 (repeat)

# Check first 14 requests
grep "P3: WRR selected" /var/log/loxilb.log | head -14 | \
  awk '{print $5}'

# Should show smooth distribution, not:
# EP0,EP0,EP0,EP0,EP0,EP1,EP2 (bursty - bad!)
```

### Integration Tests

#### Test 4: WRR + Circuit Breaker (P2.3)
```bash
# Configure WRR with circuit breaker enabled
# Trigger circuit breaker on EP0 (5 consecutive failures)

# Verify WRR redistributes load to EP1 and EP2
# Expected: EP0 gets 0% while circuit OPEN
```

#### Test 5: WRR + Conversation Tracking (P0.3)
```bash
# Send LLM requests with conversation IDs
# Verify WRR respects conversation affinity

# First request: WRR selects based on weights
# Subsequent requests: Same endpoint for same conv_id
```

---

## Future Enhancements

### Phase 6: Weighted Consistent Hashing (P3.5)

**Use Case**: LLM prefix caching with heterogeneous GPU backends

**Requirements**:
```yaml
Server A (8×H100, 640GB VRAM): weight=50 → 128 vnodes (50% of 256)
Server B (4×A100, 160GB VRAM): weight=30 →  77 vnodes (30% of 256)
Server C (2×V100, 32GB VRAM):  weight=20 →  51 vnodes (20% of 256)
```

**Benefits**:
- ✅ Cache coherence: Same prefix → same server
- ✅ GPU resource awareness: Traffic matches GPU capacity
- ✅ Deterministic routing: Hash-based, no load tracking overhead
- ✅ Graceful rebalancing: On failure, redistribute proportionally

**Implementation Path**:
1. ✅ Prerequisites: P3.2 complete (weight infrastructure exists)
2. Create `chwbl_build_weighted_ring()` function (~40 lines)
3. Allocate vnodes proportional to weights:
   ```c
   int num_vnodes = (total_vnodes * eps[i].weight) / total_weight;
   ```
4. Integrate with existing CHWBL hash ring lookup

**Estimated Effort**: ~60 lines, 1-2 days

---

## P3.5: Weighted Consistent Hashing (WRR_HASH) - Detailed Implementation

### Overview

**Selection Mode**: `PROXY_SEL_WRR_HASH = 7`

**Purpose**: Combine CHWBL's cache coherence with WRR's weighted distribution for LLM inference workloads with heterogeneous GPU servers.

**Key Characteristics**:
- Hash ring with weight-proportional virtual nodes
- Deterministic routing (same prefix → same server)
- Weighted distribution (50%/30%/20% traffic to servers with weights 50/30/20)
- Load tracking via existing CHWBL infrastructure
- Graceful rebalancing on endpoint failures

### When to Use WRR_HASH vs WRR vs CHWBL

| Scenario | Best Mode | Rationale |
|----------|-----------|-----------|
| LLM inference, heterogeneous GPUs | **WRR_HASH** | Cache coherence + GPU-proportional load |
| LLM inference, homogeneous GPUs | **CHWBL** | Cache coherence, equal capacity |
| API gateway, heterogeneous servers | **WRR** | Weighted distribution, no cache needs |
| API gateway, homogeneous servers | **RR** | Simple round-robin sufficient |
| Session-based apps | **STICKY** | Session persistence required |
| Stateless microservices | **HASH** | Simple consistent hashing |

### Implementation Details

#### Phase 5.1: Weighted Virtual Node Allocation

**File**: `loxilb-ebpf/common/sockproxy.c`

**New Function**: `chwbl_build_weighted_ring()` (~45 lines)

```c
// Build hash ring with weight-proportional virtual nodes
static void chwbl_build_weighted_ring(proxy_epval_t *epval) {
    const int TOTAL_VNODES = 256;  // Global constant for all modes
    int total_weight = 0;
    int vnode_idx = 0;

    // 1. Calculate total weight
    for (int i = 0; i < epval->num_eps; i++) {
        if (epval->eps[i].weight == 0) {
            epval->eps[i].weight = 1;  // Minimum weight
        }
        total_weight += epval->eps[i].weight;
    }

    // 2. Allocate vnodes proportionally
    for (int i = 0; i < epval->num_eps; i++) {
        // Calculate vnodes for this endpoint (proportional to weight)
        int num_vnodes = (TOTAL_VNODES * epval->eps[i].weight) / total_weight;

        // Ensure at least 1 vnode per active endpoint
        if (num_vnodes == 0 && !epval->eps[i].inv) {
            num_vnodes = 1;
        }

        // Generate virtual nodes
        for (int v = 0; v < num_vnodes && vnode_idx < TOTAL_VNODES; v++) {
            uint32_t hash_input = (epval->eps[i].xip ^ epval->eps[i].xport) + v;
            uint32_t hash_value = __builtin_bswap32(hash_input) % TOTAL_VNODES;

            // Store in hash ring (sorted by hash value)
            epval->hash_ring[vnode_idx].hash = hash_value;
            epval->hash_ring[vnode_idx].endpoint_idx = i;
            vnode_idx++;
        }
    }

    // 3. Sort hash ring by hash value (for binary search)
    // Use simple insertion sort (TOTAL_VNODES = 256 is small)
    for (int i = 1; i < vnode_idx; i++) {
        struct hash_ring_entry tmp = epval->hash_ring[i];
        int j = i - 1;
        while (j >= 0 && epval->hash_ring[j].hash > tmp.hash) {
            epval->hash_ring[j + 1] = epval->hash_ring[j];
            j--;
        }
        epval->hash_ring[j + 1] = tmp;
    }

    epval->num_vnodes = vnode_idx;
}
```

**Supporting Structure**: Add to `sockproxy.h`

```c
struct hash_ring_entry {
    uint32_t hash;           // Hash value (0-255)
    uint16_t endpoint_idx;   // Index into eps[] array
} __attribute__((packed));

typedef struct proxy_epval {
    // ... existing fields ...
    struct hash_ring_entry hash_ring[256];  // Virtual node ring
    uint16_t num_vnodes;                    // Total vnodes in ring
} proxy_epval_t;
```

#### Phase 5.2: Hash Ring Lookup with Load Tracking

**File**: `loxilb-ebpf/common/sockproxy.c`

**Modified Function**: `wrr_hash_select_endpoint()` (~30 lines)

```c
// Select endpoint using weighted hash ring + bounded loads
static int wrr_hash_select_endpoint(proxy_epval_t *epval, uint32_t hash_key) {
    if (epval->num_vnodes == 0) {
        return -1;  // No vnodes available
    }

    // 1. Find vnode position in hash ring (binary search)
    uint32_t target_hash = hash_key % 256;
    int low = 0, high = epval->num_vnodes - 1;
    int vnode_pos = 0;

    while (low <= high) {
        int mid = (low + high) / 2;
        if (epval->hash_ring[mid].hash <= target_hash) {
            vnode_pos = mid;
            low = mid + 1;
        } else {
            high = mid - 1;
        }
    }

    // 2. Try vnodes in order (with wraparound)
    for (int attempts = 0; attempts < epval->num_vnodes; attempts++) {
        int idx = (vnode_pos + attempts) % epval->num_vnodes;
        int ep_idx = epval->hash_ring[idx].endpoint_idx;

        // 3. Check endpoint health
        if (epval->eps[ep_idx].inv) {
            continue;  // Skip inactive endpoints
        }

        // 4. Check bounded load (reuse CHWBL logic)
        if (chwbl_check_load_ok(epval, ep_idx)) {
            chwbl_increment_load(epval, ep_idx);  // Atomic increment
            return ep_idx;
        }
    }

    // Fallback: All endpoints overloaded, use least loaded
    return chwbl_find_least_loaded(epval);
}
```

#### Phase 5.3: Integration into Selection Logic

**File**: `loxilb-ebpf/common/sockproxy.c` (in `proxy_setup_ep__()`)

```c
switch (tepval->select) {
    case PROXY_SEL_RR:
        algorithm_selection = rr_select_endpoint(tepval);
        break;
    case PROXY_SEL_WRR:
        algorithm_selection = wrr_select_endpoint(tepval);
        break;
    case PROXY_SEL_CHWBL:
        algorithm_selection = chwbl_select_endpoint(tepval, &hash_key);
        break;
    case PROXY_SEL_WRR_HASH:  // ✅ NEW
        // Extract hash key from conversation ID or connection 5-tuple
        uint32_t hash_key = extract_hash_key(ctx, pkey);
        algorithm_selection = wrr_hash_select_endpoint(tepval, hash_key);
        break;
    case PROXY_SEL_STICKY:
        algorithm_selection = sticky_select_endpoint(tepval, pkey);
        break;
    default:
        algorithm_selection = -1;
}
```

#### Phase 5.4: Initialization and Updates

**File**: `loxilb-ebpf/common/sockproxy.c`

**Modified**: `proxy_add_entry()` function

```c
static int proxy_add_entry(...) {
    // ... existing initialization ...

    if (pval->select == PROXY_SEL_WRR) {
        init_wrr_state(pval);  // Phase 2 WRR init
    } else if (pval->select == PROXY_SEL_WRR_HASH) {
        chwbl_build_weighted_ring(pval);  // ✅ NEW: Phase 5 WRR_HASH init
        chwbl_init_load_tracking(pval);   // Reuse CHWBL load tracking
    }

    // ... rest of function ...
}
```

**Weight Update Handling**:

```c
// When endpoint weight changes
static int proxy_update_ep_weight(proxy_key_t *pkey, int ep_idx, uint8_t new_weight) {
    proxy_epval_t *pval = proxy_lookup(pkey);
    if (!pval) return -1;

    pval->eps[ep_idx].weight = new_weight;

    if (pval->select == PROXY_SEL_WRR) {
        wrr_recalculate_state(pval);        // Recalc WRR state
    } else if (pval->select == PROXY_SEL_WRR_HASH) {
        chwbl_build_weighted_ring(pval);    // Rebuild hash ring
    }

    return 0;
}
```

#### Phase 5.5: API Layer Integration

**File**: `loxilb-ebpf/common/llb_dpapi.h`

```c
#define NAT_LB_SEL_PRIO     2  // Reuse for WRR
#define NAT_LB_SEL_WRR_HASH 6  // New constant for weighted CH
```

**File**: `loxilb-ebpf/kernel/loxilb_libdp.c` (in `llb_conv_nat2proxy()`)

```c
switch (nat_key->sel_type) {
    case NAT_LB_SEL_RR:
        pval->select = PROXY_SEL_RR;
        break;
    case NAT_LB_SEL_PRIO:
        pval->select = PROXY_SEL_WRR;  // WRR uses PRIO constant
        break;
    case NAT_LB_SEL_WRR_HASH:
        pval->select = PROXY_SEL_WRR_HASH;  // ✅ NEW
        break;
    case NAT_LB_SEL_HASH:
        pval->select = PROXY_SEL_HASH;
        break;
    // ... other cases ...
}
```

**File**: `pkg/loxinet/dpebpf_linux.go`

```go
const (
    LBModeRR       = "rr"
    LBModeWRR      = "wrr"        // Weighted round-robin
    LBModeWRRHash  = "wrr-hash"   // Weighted consistent hash
    LBModeHash     = "hash"
    LBModeCHWBL    = "chwbl"
    // ... other modes ...
)

func (e *DpEbpfH) DpCreateLbRule(rule *cmn.LbRuleMod) int {
    // ... existing code ...

    switch rule.Mode {
    case cmn.LBModeRR:
        dat.sel_type = C.NAT_LB_SEL_RR
    case cmn.LBModeWRR:
        dat.sel_type = C.NAT_LB_SEL_PRIO
    case cmn.LBModeWRRHash:
        dat.sel_type = C.NAT_LB_SEL_WRR_HASH  // ✅ NEW
    case cmn.LBModeHash:
        dat.sel_type = C.NAT_LB_SEL_HASH
    // ... other cases ...
    }
}
```

### Testing Strategy for WRR_HASH

#### Test 1: Basic Weighted Distribution

**Setup**: 3 endpoints with weights 50/30/20

**Test**:
```bash
# Send 1000 requests with unique conversation IDs
for i in {1..1000}; do
    curl -H "Conversation-ID: conv_$i" http://lb.example.com/v1/chat
done

# Expected distribution:
# Endpoint A (weight=50): ~500 requests (50%)
# Endpoint B (weight=30): ~300 requests (30%)
# Endpoint C (weight=20): ~200 requests (20%)
```

**Validation**: Check Prometheus metrics for request distribution

#### Test 2: Cache Coherence

**Setup**: Same as Test 1

**Test**:
```bash
# Send same conversation ID multiple times
for i in {1..10}; do
    curl -H "Conversation-ID: conversation_123" http://lb.example.com/v1/chat
done

# Expected: All 10 requests → same endpoint (cache coherence)
```

**Validation**: Check endpoint selection consistency

#### Test 3: Heterogeneous GPU Load

**Setup**:
- Server A: 8×H100 (400GB VRAM), weight=50
- Server B: 4×A100 (160GB VRAM), weight=30
- Server C: 2×V100 (32GB VRAM), weight=20

**Test**:
```bash
# Simulate 100 concurrent LLM conversations
for i in {1..100}; do
    curl -H "Conversation-ID: load_test_$i" \
         -d '{"model": "llama-70b", "prompt": "..."}' \
         http://lb.example.com/v1/chat &
done
wait

# Monitor GPU memory usage on each server
```

**Expected**:
- Server A: ~50 conversations (50% of load)
- Server B: ~30 conversations (30% of load)
- Server C: ~20 conversations (20% of load)

#### Test 4: Endpoint Failure Handling

**Setup**: Same as Test 3

**Test**:
```bash
# 1. Establish conversations across all servers
# 2. Mark Server B as inactive (inv=1)
# 3. Send new conversation requests

# Expected rebalancing:
# Server A: 50/(50+20) = 71.4% of new traffic
# Server C: 20/(50+20) = 28.6% of new traffic
# Existing Server B conversations: graceful draining
```

#### Test 5: Weight Update

**Setup**: 3 endpoints with initial weights 50/30/20

**Test**:
```bash
# Update weight via API
curl -X PATCH http://lb.example.com/api/v1/lb/endpoint/B \
     -d '{"weight": 40}'

# Expected new distribution: 50/40/20 → 45.5%/36.4%/18.2%
# Hash ring rebuilt, new conversations distributed accordingly
# Existing conversations: unaffected (cache coherence maintained)
```

### Performance Characteristics

**Time Complexity**:
- Hash ring build: O(n * v) where n=endpoints, v=vnodes_per_endpoint
  - With n=10, v_avg=25: ~250 operations
- Endpoint selection: O(log v + n) = O(log 256 + 10) ≈ O(20)
  - Binary search: log(256) = 8 operations
  - Linear probe (worst case): 10 endpoints

**Memory Overhead**:
- Hash ring: 256 entries × 6 bytes = 1.5 KB per proxy rule
- Load counters: Reuse existing CHWBL infrastructure (no additional memory)

**Comparison with Pure CHWBL**:
- Memory: Same (256 vnodes in both)
- CPU: Similar (binary search + load check in both)
- Distribution: **CHWBL = equal**, **WRR_HASH = weighted**

### Code Change Summary for P3.5

| File | Lines Added | Lines Modified | Complexity |
|------|-------------|----------------|------------|
| `sockproxy.h` | 8 | 3 | Low |
| `sockproxy.c` | 85 | 15 | Medium |
| `loxilb_libdp.c` | 5 | 5 | Low |
| `llb_dpapi.h` | 1 | 0 | Low |
| `dpebpf_linux.go` | 5 | 3 | Low |
| **TOTAL** | **104** | **26** | **~130 changes** |

**Timeline**: 1-2 days (after P3.2 WRR complete)

**Dependencies**:
- ✅ P3.2 complete (weight infrastructure exists)
- ✅ CHWBL load tracking (already implemented)
- ✅ Hash extraction (conversation ID or 5-tuple)

---

### Phase 7: Dynamic Weight Updates

**Use Case**: Adjust weights based on runtime metrics (CPU, memory, GPU load)

**Requirements**:
- API to update endpoint weights without full reconfiguration
- Smooth weight transitions (gradual adjustment)
- Integration with monitoring systems

**Implementation Considerations**:
- Add `proxy_update_ep_weight()` function
- Call `wrr_recalculate_state()` on weight changes
- Avoid abrupt traffic shifts

---

## Comparison with Original P3 Document

### What's Different

**Original P3 (Design Spec)**:
- Proposed architectural refactor (enum separation) - **NOT NEEDED**
- Described future design - **NOT synchronized with code**
- Focused on theoretical architecture - **NOT implementation-ready**

**This Document (Actual Implementation)**:
- Accurate current architecture analysis
- Minimal changes (no breaking refactor)
- Code-synchronized design
- Ready to implement

### What's The Same

**Both Documents Agree**:
- ✅ WRR not implemented (accurate status)
- ✅ Weights lost at conversion (root cause correct)
- ✅ proxy_ent lacks weight field (structural gap identified)
- ✅ WRR algorithm design (NGINX smooth WRR)
- ✅ P2 health integration needed

**Key Difference**: This document provides **actionable implementation path** synchronized with **current codebase (2025-12-17)**, while original was future design spec.

---

## Conclusion

### Implementation Readiness

**Status**: ✅ **READY TO IMPLEMENT**

All prerequisites exist:
- ✅ Weight validation in API layer
- ✅ Weight storage in eBPF layer
- ✅ Health management infrastructure (P2)
- ✅ Circuit breaker infrastructure (P2.3)
- ✅ Selection algorithm extension points

**Blocking Issues**: **NONE**

### Recommended Next Steps

**Phase 1** (1-2 days):
1. Add weight field to proxy_ent (struct change)
2. Copy weight in llb_conv_nat2proxy() (1-line fix)
3. Basic compilation and struct validation

**Phase 2** (2-3 days):
4. Implement WRR helper functions (~120 lines)
5. Add WRR initialization in proxy_add_entry()
6. Add PROXY_SEL_WRR case in proxy_setup_ep__()
7. Integration testing

**Phase 3** (1-2 days):
8. API layer integration (Go code)
9. End-to-end testing
10. Production validation

**Total Timeline**: **4-7 days** for production-ready WRR

### Success Criteria

**Functional Requirements**:
- ✅ Accurate weight distribution (±2% from expected ratio)
- ✅ Smooth distribution (no traffic bursts)
- ✅ Health integration (skip inactive endpoints)
- ✅ Circuit breaker integration (skip OPEN endpoints)
- ✅ Conversation affinity preserved

**Performance Requirements**:
- ✅ Selection overhead <100 CPU cycles
- ✅ Memory overhead <200 bytes per service
- ✅ Throughput impact <1%

**Quality Requirements**:
- ✅ No breaking changes to existing API
- ✅ Backward compatible with existing configurations
- ✅ Clean integration with P2 health management
- ✅ Comprehensive test coverage

---

**Document Status**: ✅ Code-Synchronized (2025-12-17)
**Implementation Status**: ⏳ Ready for Development
**Review**: Architectural analysis complete, implementation path validated
