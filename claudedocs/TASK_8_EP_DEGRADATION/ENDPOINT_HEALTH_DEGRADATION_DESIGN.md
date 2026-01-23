# Endpoint Health State Degradation - Implementation Design

**Document Version:** 1.0
**Date:** 2025-01-08
**Authors:** LoxiLB Engineering Team
**Status:** Design Proposal

---

## Table of Contents

1. [Executive Summary](#1-executive-summary)
2. [Background and Motivation](#2-background-and-motivation)
3. [Current State Analysis](#3-current-state-analysis)
4. [Proposed Architecture](#4-proposed-architecture)
5. [Implementation Details](#5-implementation-details)
6. [API and Configuration](#6-api-and-configuration)
7. [Monitoring and Observability](#7-monitoring-and-observability)
8. [Migration and Compatibility](#8-migration-and-compatibility)

---

## 1. Executive Summary

### 1.1 Problem Statement

Currently, LoxiLB uses a binary endpoint health model (active/inactive) which causes **complete service outages** when all endpoints are marked as unhealthy. This creates operational challenges in production environments, particularly for:

- **GPU inference workloads** requiring gradual warm-up periods
- **Kubernetes services** where pod readiness doesn't always reflect true health
- **Telco/5G applications** where service continuity is critical
- **Transient network failures** that shouldn't cause complete outages

### 1.2 Proposed Solution

Implement a **three-state health model** with **panic mode emergency fallback**:

1. **🟢 GREEN State**: Fully healthy endpoints (100% traffic)
2. **🟡 YELLOW State**: Degraded endpoints (25% traffic for WRR, treated as GREEN for others)
3. **🔴 RED State**: Unhealthy endpoints (backup only, used in emergency)
4. **Emergency Panic Mode**: When all endpoints are RED, activate graceful degradation

### 1.3 Key Benefits

- ✅ **Zero Complete Outages**: Graceful degradation instead of total failure
- ✅ **Gradual Warm-up Support**: YELLOW state for GPU/cache warming scenarios
- ✅ **Industry Alignment**: Matches Envoy, HAProxy, Cilium behavior patterns
- ✅ **Algorithm Preservation**: Respects semantic meaning of each LB algorithm
- ✅ **Configurable Policy**: Per-service control over failure handling

### 1.4 Scope

**In Scope:**
- Three-state health model (GREEN/YELLOW/RED)
- Panic mode for all load balancing algorithms
- Weighted degradation for WRR algorithm
- Control plane API and configuration
- eBPF data plane implementation
- Metrics and observability

**Out of Scope:**
- Automated health state transitions (handled by external monitoring)
- Health check implementation changes
- Circuit breaker modifications
- Test implementation and validation

---

## 2. Background and Motivation

### 2.1 Current System Behavior

#### 2.1.1 Binary Health Model

LoxiLB currently uses a simple binary model:

```c
struct mf_xfrm_inf {
  uint8_t inactive;  // 0 = active, 1 = inactive
  // ... other fields
};
```

**Selection Logic:**
```c
if (act->nxfrms[sel].inactive == 0) {
  // Use endpoint
} else {
  // Skip endpoint, find another
}
```

#### 2.1.2 All-Endpoints-Down Scenario

**Current Behavior:**

| Component | Behavior | Impact |
|-----------|----------|--------|
| **FullProxy (sockproxy.c:1374-1378)** | Return -1, log error | New connections rejected |
| **L4 LB (llb_kern_natlbfwd.c:357-359)** | Clear NAT flag (`xf->pm.nf = 0`) | Packet processing fails |
| **Control Plane** | Continue accepting connections | Mismatched expectations |
| **Client Experience** | Connection errors (timeout/reset) | Service unavailable |

**Code Evidence:**

```c
// sockproxy.c:1374-1378
if (!found_active) {
  log_error("proxy_find_ep: All endpoints inactive for service %s:%u",
            inet_ntoa(*(struct in_addr *)(&xip)), ntohs(xport));
  return -1;  // ❌ Complete failure
}

// llb_kern_natlbfwd.c:357-359
} else {
  xf->pm.nf = 0;  // ❌ Clear NAT flag - packet dropped
}
```

### 2.2 Industry Comparison

| Load Balancer | All-Down Behavior | Default Policy | Rationale |
|---------------|-------------------|----------------|-----------|
| **Envoy** | Panic threshold (use all) | Enabled | "Prefer degraded over nothing" |
| **HAProxy** | Use all backends | `option allbackups` | "Service continuity critical" |
| **Cilium** | Panic mode | Enabled | "Kubernetes pod recovery support" |
| **NGINX** | Reject (502) | Fail-fast | "Clear monitoring signal" |
| **AWS ALB** | Reject (503) | Fail-fast | "Explicit failure for alerts" |

**Conclusion:** Industry consensus favors **panic mode** for cloud-native workloads.

### 2.3 Use Case Requirements

#### GPU Inference Workload
```
Time 0s:   GPU cold start → RED (0% traffic)
Time 30s:  GPU warming   → YELLOW (25% traffic, degraded)
Time 60s:  GPU ready     → GREEN (100% traffic, full performance)
```

**Requirements:**
- Support gradual traffic increase during warm-up
- Allow degraded service instead of complete rejection
- Maintain fairness across warming endpoints

#### Kubernetes Pod Lifecycle
```
Pod Status: Not Ready, But Functional (readinessProbe fails)
Health State: YELLOW (degraded but usable)
Behavior: Accept reduced traffic instead of complete skip
```

**Requirements:**
- Handle pod readiness vs liveness distinction
- Support rolling updates without service interruption
- Allow pods to self-heal under controlled load

---

## 3. Current State Analysis

### 3.1 Codebase Architecture

#### 3.1.1 Control Plane (Go)

**File:** `pkg/loxinet/rules.go`

**Key Function:**
```go
// SetEPHostState - Set endpoint health state
func (R *RuleH) SetEPHostState(hostName string, epPort uint16, epProto string, state string) (int, error)
```

**Current State Handling:**
```go
// Line 2762-2764
if state != cmn.HostStateGreen && state != cmn.HostStateYellow && state != cmn.HostStateRed {
    return RuleEpHostUnkErr, errors.New("unknown ep-host-state")
}
```

**Issue:** YELLOW state accepted but **not meaningfully used** (treated same as GREEN).

**Immediate Update Mechanism (P2 GPU-Aware):**
```go
// Lines 2790-2792
if oldState != state && mh.dp != nil && mh.dp.DpHooks != nil {
    R.applyHostStateToRules(ep.hostName, epPort, epProto, state)
}
```

#### 3.1.2 Data Plane (eBPF/C)

**FullProxy Path:** `loxilb-ebpf/common/sockproxy.c`

**Endpoint Selection (Round-Robin):**
```c
// Lines 1362-1378
for (attempts = 0; attempts < tepval->n_eps; attempts++) {
  int candidate = (tepval->ep_sel + attempts) % tepval->n_eps;

  if (tepval->eps[candidate].inv == 0) {  // Check if active
    sel = candidate;
    found_active = 1;
    break;
  }
}

if (!found_active) {
  log_error("All endpoints inactive");
  return -1;  // ❌ PROBLEM: Complete failure
}
```

**L4 Load Balancing Path:** `loxilb-ebpf/kernel/llb_kern_natlbfwd.c`

**Algorithm Implementations:**

| Algorithm | Lines | Health Check Location |
|-----------|-------|----------------------|
| Round-Robin | 30-48 | Line 38: `if (nxfrm_act->inactive == 0)` |
| Hash | 49-61 | Line 53: `if (act->nxfrms[sel].inactive)` |
| QUIC DCID Hash | 63-175 | Lines 96, 116, 165, 182 |
| RR Persist | 192-236 | Line 217, 226 |
| Least Connection | 237-260 | Line 247 |

**Common Pattern:**
```c
// Fallback logic when selected endpoint is inactive
if (act->nxfrms[sel].inactive) {
  for (i = 0; i < LLB_MAX_NXFRMS; i++) {
    if (act->nxfrms[i].inactive == 0) {
      sel = i;
      break;
    }
  }
}
// ❌ PROBLEM: No handling when loop finds nothing
```

### 3.2 Data Structures

#### 3.2.1 Endpoint Transform Structure

**File:** `loxilb-ebpf/common/llb_dpapi.h:833-849`

```c
struct mf_xfrm_inf {
  uint8_t nat_flags;
  uint8_t inactive;      // Current: 0=active, 1=inactive (binary)
  uint8_t wprio;         // Weight priority (0-255) - EXISTS but UNUSED for health
  uint8_t nv6;
  uint8_t dsr;
  uint8_t mhon;
  uint8_t mhs;
  uint8_t pad1;
  uint32_t nat_xip[4];
  uint32_t nat_rip[4];
  uint16_t nat_xport;
  uint16_t osp;
  uint16_t odp;
  uint8_t pad2[2];
};
```

**Observation:** `wprio` field exists but is **not currently used** for health-based degradation.

#### 3.2.2 FullProxy Endpoint Structure

**File:** `loxilb-ebpf/common/sockproxy.h`

```c
typedef struct proxy_ep {
  uint32_t xip;
  uint16_t xport;
  uint8_t protocol;
  uint8_t inv;           // Inactive flag (mirrors mf_xfrm_inf.inactive)
  // ... other fields
} proxy_ep_t;
```

### 3.3 Load Balancing Algorithms

**Supported Algorithms:** `loxilb-ebpf/common/llb_dpapi.h:959-968`

```c
#define NAT_LB_SEL_RR   0          // Round-Robin
#define NAT_LB_SEL_HASH 1          // Hash-based
#define NAT_LB_SEL_PRIO 2          // Weighted Round-Robin (WRR)
#define NAT_LB_SEL_RR_PERSIST 3    // Persistent RR (client IP)
#define NAT_LB_SEL_LC 4            // Least Connection
#define NAT_LB_SEL_N2 5            // Telco N2 interface
#define NAT_LB_SEL_N3 6            // Telco N3 interface (GTP)
#define NAT_LB_SEL_DCID_HASH 7     // QUIC DCID hash
#define NAT_LB_SEL_CHWBL 8         // Consistent Hash with Bounded Loads
#define NAT_LB_SEL_GPU_AWARE 9     // GPU-Aware (catalog-based)
```

**Algorithm Characteristics:**

| Algorithm | Weight Support | Sticky Sessions | Health-Aware | Panic Compatible |
|-----------|---------------|-----------------|--------------|------------------|
| RR | ❌ No | ❌ No | ✅ Yes | ✅ Yes |
| Hash | ❌ No | ✅ Yes | ✅ Yes | ✅ Yes |
| WRR (PRIO) | ✅ Yes (`wprio`) | ❌ No | ✅ Yes | ✅ Yes |
| RR Persist | ❌ No | ✅ Yes (IP-based) | ✅ Yes | ✅ Yes |
| LC | ❌ No | ❌ No | ✅ Yes | ✅ Yes |
| DCID Hash | ❌ No | ✅ Yes (QUIC) | ✅ Yes | ✅ Yes |
| CHWBL | ✅ Yes (bounded) | ✅ Yes | ⚠️ Partial | ✅ Yes |
| GPU-Aware | ⚠️ Catalog | ⚠️ Catalog | ⚠️ Catalog | ✅ Yes |

---

## 4. Proposed Architecture

### 4.1 Three-State Health Model

#### 4.1.1 State Definitions

| State | Symbol | `inactive` Flag | `health_state` | Effective Weight | Use Case |
|-------|--------|----------------|----------------|------------------|----------|
| **GREEN** | 🟢 | 0 (active) | 0 | 100% (or `wprio`) | Fully healthy endpoint |
| **YELLOW** | 🟡 | 0 (active) | 1 | 25% (or `wprio*0.25`) | Degraded, warming up |
| **RED** | 🔴 | 1 (inactive) | 2 | 0% (emergency: 10%) | Unhealthy, backup only |

#### 4.1.2 State Transition Logic

```
┌─────────────────────────────────────────────────────┐
│                 Health State Machine                │
└─────────────────────────────────────────────────────┘

     External Trigger               External Trigger
     (health monitor)               (health monitor)
            │                              │
            │                              │
            ▼                              ▼
         ┌───────┐     Recovery       ┌────────┐     Full Health      ┌───────┐
         │  RED  │ ─────────────────> │ YELLOW │ ──────────────────> │ GREEN │
         │  🔴   │                     │  🟡    │                     │  🟢   │
         │       │ <───────────────── │        │ <────────────────── │       │
         └───────┘     Degradation    └────────┘     Degradation     └───────┘
            ▲                              │                              │
            │                              │                              │
            │          Critical Failure    │                              │
            └──────────────────────────────┴──────────────────────────────┘
```

**State Semantics:**

- **GREEN → YELLOW**: Detected degradation (slow responses, high latency)
- **YELLOW → RED**: Critical failure (connection refused, timeout)
- **RED → YELLOW**: Partial recovery (occasional success)
- **YELLOW → GREEN**: Full recovery (consistent good health)
- **GREEN → RED**: Catastrophic failure (immediate critical state)

### 4.2 Panic Mode Architecture

#### 4.2.1 Panic Mode Decision Flow

```
┌─────────────────────────────────────────────────────┐
│            Endpoint Selection Flow                  │
└─────────────────────────────────────────────────────┘

                    New Connection Request
                             │
                             ▼
                  ┌──────────────────────┐
                  │ Count Healthy EPs    │
                  │ (GREEN + YELLOW)     │
                  └──────────┬───────────┘
                             │
                             ▼
                  ┌──────────────────────┐
                  │ healthy_count > 0?   │
                  └──────┬───────┬───────┘
                         │       │
                     YES │       │ NO
                         │       │
                         ▼       ▼
              ┌──────────────┐ ┌──────────────────┐
              │ NORMAL MODE  │ │  PANIC MODE      │
              │              │ │                  │
              │ Use GREEN/   │ │ Use ALL endpoints│
              │ YELLOW only  │ │ (including RED)  │
              └──────────────┘ └──────────────────┘
                     │                   │
                     │                   │
                     ▼                   ▼
              ┌──────────────┐  ┌──────────────────┐
              │ Algorithm-   │  │ Algorithm-       │
              │ specific     │  │ specific         │
              │ selection    │  │ selection        │
              │ (skip RED)   │  │ (ignore health)  │
              └──────────────┘  └──────────────────┘
```

#### 4.2.2 Algorithm-Specific Behavior

**Weighted Algorithms (WRR, CHWBL):**

```
NORMAL MODE:
  GREEN  (weight=100) → 80% traffic
  YELLOW (weight=25)  → 20% traffic
  RED    (weight=0)   → 0% traffic (skipped)

PANIC MODE:
  RED1 (weight=10) → 33% traffic
  RED2 (weight=10) → 33% traffic
  RED3 (weight=10) → 33% traffic
```

**Non-Weighted Algorithms (RR, Hash, LC):**

```
NORMAL MODE:
  GREEN  → Sequential/hash selection
  YELLOW → Treated as GREEN (included in pool)
  RED    → Skipped

PANIC MODE:
  RED1 → Sequential/hash selection
  RED2 → Treated as GREEN (all included)
  RED3 → Emergency rotation
```

### 4.3 Configuration Model

#### 4.3.1 Per-Service Failure Policy

```yaml
service:
  name: "gpu-inference"
  endpoints:
    - ip: "10.0.0.1"
      state: "green"
    - ip: "10.0.0.2"
      state: "yellow"
    - ip: "10.0.0.3"
      state: "red"

  failure_policy:
    mode: "panic"              # "panic" | "reject" | "auto"
    panic_threshold: 0         # % healthy before panic (0-100)
    panic_max_duration: 300    # Max seconds in panic mode
    health_check_boost: true   # Increase HC frequency in panic
```

**Policy Modes:**

| Mode | Behavior | Use Case |
|------|----------|----------|
| **panic** | Use all endpoints when below threshold | GPU, Telco, Kubernetes |
| **reject** | Reject connections when below threshold | Stateless APIs, Multi-region |
| **auto** | Algorithm-specific intelligent decision | Mixed workloads |

---

## 5. Implementation Details

### 5.1 Data Structure Changes

#### 5.1.1 Enhanced Endpoint Transform

**File:** `loxilb-ebpf/common/llb_dpapi.h`

```c
struct mf_xfrm_inf {
  uint8_t nat_flags;
  uint8_t inactive;          // Keep for backward compatibility (0=active, 1=inactive)
  uint8_t wprio;             // Weight priority (0-255)
  uint8_t health_state;      // 🆕 NEW: 0=GREEN, 1=YELLOW, 2=RED
  uint8_t nv6;
  uint8_t dsr;
  uint8_t mhon;
  uint8_t mhs;
  // pad1 removed, replaced by health_state
  uint32_t nat_xip[4];
  uint32_t nat_rip[4];
  uint16_t nat_xport;
  uint16_t osp;
  uint16_t odp;
  uint8_t pad2[2];
};
```

**Backward Compatibility Mapping:**
```c
// During state update
ep->inactive = (health_state == 2) ? 1 : 0;  // RED → inactive=1, else inactive=0
ep->health_state = health_state;             // 0/1/2 for GREEN/YELLOW/RED
```

#### 5.1.2 Failure Policy Configuration

**File:** `loxilb-ebpf/common/llb_dpapi.h`

```c
struct dp_proxy_tacts {
  // ... existing fields ...

  // 🆕 NEW: Panic mode configuration
  uint8_t failure_policy;      // 0=reject, 1=panic, 2=auto
  uint8_t panic_threshold;     // % healthy before panic (0-100)
  uint8_t in_panic_mode;       // Runtime state: 0=normal, 1=panic
  uint8_t pad_policy;          // Alignment
  uint32_t panic_enter_ts;     // Timestamp when entered panic (seconds)
  uint32_t panic_max_duration; // Max panic duration (seconds)
};
```

### 5.2 eBPF Implementation

#### 5.2.1 Universal Health Check Helper

**File:** `loxilb-ebpf/kernel/llb_kern_natlbfwd.c`

```c
// Helper: Check if endpoint is healthy (GREEN or YELLOW)
static __always_inline int
dp_is_endpoint_healthy(struct mf_xfrm_inf *ep)
{
  // health_state: 0=GREEN, 1=YELLOW, 2=RED
  // Return 1 for GREEN/YELLOW, 0 for RED
  return (ep->health_state < 2);
}

// Helper: Count healthy endpoints
static __always_inline int
dp_count_healthy_endpoints(struct dp_proxy_tacts *act)
{
  int healthy_count = 0;
  int i;

  #pragma unroll
  for (i = 0; i < LLB_MAX_NXFRMS; i++) {
    if (i >= act->nxfrm) break;

    if (dp_is_endpoint_healthy(&act->nxfrms[i])) {
      healthy_count++;
    }
  }

  return healthy_count;
}
```

#### 5.2.2 Panic Mode State Management

```c
// Update panic mode state based on current health
static __always_inline void
dp_update_panic_mode(struct dp_proxy_tacts *act, int healthy_count)
{
  int total_count = act->nxfrm;
  int healthy_percent = (healthy_count * 100) / total_count;
  int should_panic = (healthy_percent <= act->panic_threshold);
  uint32_t now_sec;

  // Check panic timeout
  if (act->in_panic_mode && act->panic_max_duration > 0) {
    now_sec = bpf_ktime_get_ns() / 1000000000;

    if (now_sec - act->panic_enter_ts > act->panic_max_duration) {
      bpf_printk("[LB] Panic timeout reached (%u sec), forcing normal mode",
                 act->panic_max_duration);
      should_panic = 0;
      act->in_panic_mode = 0;
    }
  }

  // State transitions
  if (should_panic && !act->in_panic_mode) {
    // Enter panic mode
    now_sec = bpf_ktime_get_ns() / 1000000000;
    act->panic_enter_ts = now_sec;
    act->in_panic_mode = 1;

    bpf_printk("[LB-PANIC] Entering panic mode: %d/%d healthy (%d%%), policy=%d",
               healthy_count, total_count, healthy_percent, act->failure_policy);

  } else if (!should_panic && act->in_panic_mode) {
    // Exit panic mode
    act->in_panic_mode = 0;

    bpf_printk("[LB-PANIC] Exiting panic mode: %d/%d healthy (%d%%)",
               healthy_count, total_count, healthy_percent);
  }
}
```

#### 5.2.3 Emergency Selection (All Algorithms)

```c
// Emergency selection: temporarily treat all endpoints as healthy
static __always_inline int
dp_sel_nat_ep_emergency(void *ctx, struct xfi *xf, struct dp_proxy_tacts *act)
{
  int i, sel = -1;
  uint8_t saved_health[LLB_MAX_NXFRMS];
  uint8_t saved_inactive[LLB_MAX_NXFRMS];

  bpf_printk("[LB-EMERGENCY] All endpoints unhealthy, activating emergency mode");

  // Save and clear health state flags
  #pragma unroll
  for (i = 0; i < LLB_MAX_NXFRMS; i++) {
    if (i < act->nxfrm) {
      saved_health[i] = act->nxfrms[i].health_state;
      saved_inactive[i] = act->nxfrms[i].inactive;

      // Temporarily mark as GREEN
      act->nxfrms[i].health_state = 0;
      act->nxfrms[i].inactive = 0;
    }
  }

  // Retry selection with all endpoints "healthy"
  // This reuses existing algorithm logic (RR, Hash, LC, etc.)
  sel = dp_sel_nat_ep_normal(ctx, xf, act);

  // Restore original health state
  #pragma unroll
  for (i = 0; i < LLB_MAX_NXFRMS; i++) {
    if (i < act->nxfrm) {
      act->nxfrms[i].health_state = saved_health[i];
      act->nxfrms[i].inactive = saved_inactive[i];
    }
  }

  return sel;
}
```

#### 5.2.4 Master Selection Function

```c
// Main endpoint selection with panic mode support
static int __always_inline
dp_sel_nat_ep(void *ctx, struct xfi *xf, struct dp_proxy_tacts *act)
{
  int sel = -1;
  int healthy_count;

  // Phase 1: Count healthy endpoints and update panic state
  healthy_count = dp_count_healthy_endpoints(act);
  dp_update_panic_mode(act, healthy_count);

  // Phase 2: Select endpoint based on policy
  if (act->failure_policy == 0) {
    // REJECT mode: never enter panic, return -1 if no healthy
    sel = dp_sel_nat_ep_normal(ctx, xf, act);
    // sel < 0 → caller will reject connection

  } else if (act->failure_policy == 1) {
    // PANIC mode: use emergency selection when in panic
    if (act->in_panic_mode) {
      sel = dp_sel_nat_ep_emergency(ctx, xf, act);
    } else {
      sel = dp_sel_nat_ep_normal(ctx, xf, act);
    }

  } else {
    // AUTO mode: intelligent decision based on context
    sel = dp_sel_nat_ep_normal(ctx, xf, act);

    if (sel < 0 && healthy_count == 0) {
      // No healthy endpoints found, try emergency
      sel = dp_sel_nat_ep_emergency(ctx, xf, act);
    }
  }

  return sel;
}
```

#### 5.2.5 Normal Selection (Modified for Health States)

```c
// Normal selection: existing algorithms with health awareness
static int __always_inline
dp_sel_nat_ep_normal(void *ctx, struct xfi *xf, struct dp_proxy_tacts *act)
{
  uint16_t sel = -1;
  uint16_t n = 0, i = 0;
  struct mf_xfrm_inf *nxfrm_act;
  __u16 rule_num = act->ca.cidx;

  if (act->sel_type == NAT_LB_SEL_RR) {
    // Round-Robin: skip RED endpoints
    bpf_spin_lock(&act->lock);
    i = act->sel_hint;

    while (n < LLB_MAX_NXFRMS) {
      if (i >= 0 && i < LLB_MAX_NXFRMS && i < act->nxfrm) {
        nxfrm_act = &act->nxfrms[i];

        // ✅ Modified: Check health_state instead of just inactive
        if (dp_is_endpoint_healthy(nxfrm_act)) {
          act->sel_hint = (i + 1) % act->nxfrm;
          sel = i;
          break;
        }
      }
      i = (i + 1) % act->nxfrm;
      n++;
    }
    bpf_spin_unlock(&act->lock);

  } else if (act->sel_type == NAT_LB_SEL_HASH) {
    // Hash: fallback if selected is unhealthy
    sel = dp_get_pkt_hash(ctx) % act->nxfrm;

    if (sel >= 0 && sel < LLB_MAX_NXFRMS) {
      // ✅ Modified: Check health_state
      if (!dp_is_endpoint_healthy(&act->nxfrms[sel])) {
        // Primary is unhealthy, find first healthy
        for (i = 0; i < LLB_MAX_NXFRMS && i < act->nxfrm; i++) {
          if (dp_is_endpoint_healthy(&act->nxfrms[i])) {
            sel = i;
            break;
          }
        }
      }
    }

  } else if (act->sel_type == NAT_LB_SEL_LC) {
    // Least Connection: find least loaded healthy endpoint
    struct dp_nat_epacts *epa;
    __u32 key = rule_num;
    __u32 lc = 0;

    epa = bpf_map_lookup_elem(&nat_ep_map, &key);
    if (epa != NULL) {
      epa->ca.act_type = DP_SET_NACT_SESS;
      bpf_spin_lock(&epa->lock);

      for (i = 0; i < LLB_MAX_NXFRMS/2 && i < act->nxfrm; i++) {
        nxfrm_act = &act->nxfrms[i];

        // ✅ Modified: Check health_state
        if (dp_is_endpoint_healthy(nxfrm_act)) {
          __u32 as = epa->active_sess[i];

          if (lc > as || sel == (uint16_t)(-1)) {
            sel = i;
            lc = as;
          }
        }
      }

      if (sel >= 0 && sel < LLB_MAX_NXFRMS/2) {
        epa->active_sess[sel]++;
      }
      bpf_spin_unlock(&epa->lock);
    }
  }
  // ... other algorithms follow same pattern

  return sel;
}
```

### 5.3 FullProxy (sockproxy) Implementation

#### 5.3.1 Endpoint Selection with Panic Mode

**File:** `loxilb-ebpf/common/sockproxy.c`

```c
// Modified proxy_find_ep with panic mode support
static int
proxy_find_ep(/* ... parameters ... */)
{
  // ... existing logic ...

  // Phase 1: Normal selection (skip RED endpoints)
  int attempts = 0;
  int found_active = 0;
  sel = -1;

  for (attempts = 0; attempts < tepval->n_eps; attempts++) {
    int candidate = (tepval->ep_sel + attempts) % tepval->n_eps;

    // Check if endpoint is GREEN or YELLOW (health_state < 2)
    // Note: For FullProxy, we map health_state to inv flag
    if (tepval->eps[candidate].inv == 0) {
      sel = candidate;
      found_active = 1;
      tepval->ep_sel = candidate + 1;
      break;
    }
  }

  // Phase 2: Emergency panic mode if configured
  if (!found_active && node->panic_mode_enabled) {
    log_info("PANIC MODE: All endpoints inactive, using emergency selection");

    // In panic mode, select ANY endpoint (ignore health)
    sel = tepval->ep_sel % tepval->n_eps;
    tepval->ep_sel = sel + 1;
    found_active = 1;
  }

  if (!found_active) {
    log_error("proxy_find_ep: All endpoints inactive, no panic mode configured");
    return -1;
  }

  // ... rest of connection setup ...
}
```

#### 5.3.2 Panic Mode Configuration

```c
// Add to proxy_map_ent_t structure
typedef struct proxy_val {
  // ... existing fields ...

  uint8_t panic_mode_enabled;    // 0=reject, 1=panic
  uint8_t panic_threshold;       // % healthy before panic
  uint8_t in_panic_state;        // Runtime flag
  uint32_t panic_enter_time;     // Timestamp
  uint32_t panic_max_duration;   // Max seconds
} proxy_val_t;
```

### 5.4 Control Plane Implementation

#### 5.4.1 State Update Function

**File:** `pkg/loxinet/rules.go`

```go
func (R *RuleH) SetEPHostState(hostName string, epPort uint16, epProto string, state string) (int, error) {
    // Validate state
    if state != cmn.HostStateGreen && state != cmn.HostStateYellow && state != cmn.HostStateRed {
        return RuleEpHostUnkErr, errors.New("unknown ep-host-state")
    }

    // Map state to health_state value
    var healthState uint8
    switch state {
    case cmn.HostStateGreen:
        healthState = 0
    case cmn.HostStateYellow:
        healthState = 1
    case cmn.HostStateRed:
        healthState = 2
    }

    // ... existing endpoint lookup logic ...

    // Update endpoint state
    oldState := ep.hostState
    ep.hostState = state
    ep.healthState = healthState  // 🆕 NEW field

    tk.LogIt(tk.LogDebug, "ep %s - state:%s health:%d\n",
             ep.epKey, ep.hostState, ep.healthState)

    // Immediate update to data plane (P2 GPU-Aware)
    if oldState != state && mh.dp != nil && mh.dp.DpHooks != nil {
        R.applyHostStateToRules(ep.hostName, epPort, epProto, healthState)
    }

    return 0, nil
}
```

#### 5.4.2 Data Plane Hook Interface

**File:** `pkg/loxinet/dpbroker.go`

```go
type DpHookInterface interface {
    // ... existing hooks ...

    // 🆕 NEW: Enhanced health state update
    DpLBEndpointHealthStateUpdate(
        svcIP net.IP,
        svcPort uint16,
        proto uint8,
        epIP net.IP,
        healthState uint8,  // 0=GREEN, 1=YELLOW, 2=RED
    ) int

    // 🆕 NEW: Configure failure policy
    DpLBSetFailurePolicy(
        svcIP net.IP,
        svcPort uint16,
        proto uint8,
        policy string,      // "panic" | "reject" | "auto"
        threshold int,      // 0-100
        maxDuration int,    // seconds
    ) int
}
```

#### 5.4.3 eBPF Implementation

**File:** `pkg/loxinet/dpebpf_linux.go`

```go
func (e *DpEbpfH) DpLBEndpointHealthStateUpdate(
    svcIP net.IP,
    svcPort uint16,
    proto uint8,
    epIP net.IP,
    healthState uint8,
) int {
    // Build proxy key
    var proxyKey C.struct_proxy_ent

    if svcIP.To4() != nil {
        proxyKey.xip = C.uint(tk.IPtonl(svcIP))
    } else {
        tk.LogIt(tk.LogError, "[DP] Health state update: IPv6 not yet supported\n")
        return -1
    }

    proxyKey.xport = C.ushort(tk.Htons(svcPort))
    proxyKey.protocol = C.uchar(proto)

    epIP4 := epIP.To4()
    if epIP4 == nil {
        tk.LogIt(tk.LogError, "[DP] Health state update: IPv6 endpoint not supported\n")
        return -1
    }

    epIPUint := C.uint(tk.IPtonl(epIP))

    // Map health_state to inactive flag for backward compatibility
    var inactFlag C.uchar
    if healthState == 2 {  // RED
        inactFlag = 1
    } else {  // GREEN or YELLOW
        inactFlag = 0
    }

    // Call C helper to update both health_state and inactive flag
    ret := C.proxy_update_ep_health_state_by_ip(&proxyKey, epIPUint, C.uchar(healthState), inactFlag)

    if ret < 0 {
        tk.LogIt(tk.LogError, "[DP] Failed to update health state - VIP=%v, port=%v, epIP=%v, state=%d\n",
            svcIP, svcPort, epIP, healthState)
        return -1
    }

    tk.LogIt(tk.LogInfo, "[DP] Health state updated - VIP=%v, port=%v, epIP=%v, state=%d (GREEN=0, YELLOW=1, RED=2)\n",
        svcIP, svcPort, epIP, healthState)

    return 0
}
```

---

## 6. API and Configuration

### 6.1 REST API Extensions

#### 6.1.1 Endpoint Health State Update

**Endpoint:** `POST /config/endpoint/{ip}/health`

**Request:**
```json
{
  "service_ip": "10.0.1.100",
  "service_port": 80,
  "protocol": "tcp",
  "endpoint_ip": "192.168.1.10",
  "endpoint_port": 8080,
  "health_state": "yellow"
}
```

**Response:**
```json
{
  "status": "success",
  "message": "Endpoint health state updated to YELLOW",
  "previous_state": "green",
  "current_state": "yellow",
  "effective_weight": 25
}
```

#### 6.1.2 Failure Policy Configuration

**Endpoint:** `POST /config/loadbalancer/{service_name}/failure-policy`

**Request:**
```json
{
  "mode": "panic",
  "panic_threshold": 0,
  "panic_max_duration": 300,
  "health_check_boost": true
}
```

**Response:**
```json
{
  "status": "success",
  "service": "gpu-inference",
  "policy": {
    "mode": "panic",
    "panic_threshold": 0,
    "panic_max_duration": 300,
    "health_check_boost": true
  }
}
```

### 6.2 Kubernetes Integration

#### 6.2.1 Service Annotations

```yaml
apiVersion: v1
kind: Service
metadata:
  name: gpu-inference
  annotations:
    # Health state degradation
    loxilb.io/health-degradation: "enabled"
    loxilb.io/yellow-weight: "25"

    # Failure policy
    loxilb.io/failure-policy: "panic"
    loxilb.io/panic-threshold: "0"
    loxilb.io/panic-max-duration: "300"
    loxilb.io/health-check-boost: "true"

spec:
  type: LoadBalancer
  selector:
    app: gpu-inference
  ports:
    - protocol: TCP
      port: 80
      targetPort: 8080
```

#### 6.2.2 Custom Resource Definition (CRD)

```yaml
apiVersion: loxilb.io/v1
kind: LoadBalancerPolicy
metadata:
  name: gpu-inference-policy
spec:
  serviceSelector:
    matchLabels:
      app: gpu-inference

  healthDegradation:
    enabled: true
    states:
      green:
        weight: 100
      yellow:
        weight: 25
      red:
        weight: 0

  failurePolicy:
    mode: panic
    panicThreshold: 0
    panicMaxDuration: 300
    healthCheckBoost: true
```

### 6.3 Configuration File Format

#### 6.3.1 YAML Configuration

**File:** `/etc/loxilb/lb_policy.yaml`

```yaml
load_balancers:
  - name: gpu-inference
    service_ip: 10.0.1.100
    service_port: 80
    protocol: tcp
    algorithm: wrr

    endpoints:
      - ip: 192.168.1.10
        port: 8080
        weight: 100
        health_state: green

      - ip: 192.168.1.11
        port: 8080
        weight: 100
        health_state: yellow

      - ip: 192.168.1.12
        port: 8080
        weight: 100
        health_state: red

    failure_policy:
      mode: panic
      panic_threshold: 0
      panic_max_duration: 300
      health_check_boost: true
```

### 6.4 CLI Commands

#### 6.4.1 Health State Management

```bash
# Set endpoint health state
loxilbctl set endpoint health \
  --service 10.0.1.100:80 \
  --endpoint 192.168.1.10:8080 \
  --state yellow

# Get endpoint health status
loxilbctl get endpoint health \
  --service 10.0.1.100:80

# Output:
# ENDPOINT          STATE   WEIGHT  CONNECTIONS
# 192.168.1.10:8080 GREEN   100     42
# 192.168.1.11:8080 YELLOW  25      8
# 192.168.1.12:8080 RED     0       0 (backup)
```

#### 6.4.2 Failure Policy Management

```bash
# Configure failure policy
loxilbctl set lb failure-policy \
  --service gpu-inference \
  --mode panic \
  --threshold 0 \
  --max-duration 300

# Get current policy
loxilbctl get lb failure-policy \
  --service gpu-inference

# Output:
# SERVICE          MODE   THRESHOLD  MAX_DURATION  IN_PANIC
# gpu-inference    panic  0%         300s          false
```

---

## 7. Monitoring and Observability

### 7.1 Metrics

#### 7.1.1 Health State Metrics

```prometheus
# Endpoint count by health state
loxilb_endpoint_health_state{service="gpu-inference",state="green"} 2
loxilb_endpoint_health_state{service="gpu-inference",state="yellow"} 1
loxilb_endpoint_health_state{service="gpu-inference",state="red"} 1

# Health state transitions
loxilb_endpoint_state_transitions_total{service="gpu-inference",from="green",to="yellow"} 5
loxilb_endpoint_state_transitions_total{service="gpu-inference",from="yellow",to="red"} 2

# Effective weights (for WRR)
loxilb_endpoint_effective_weight{service="gpu-inference",endpoint="192.168.1.10",state="green"} 100
loxilb_endpoint_effective_weight{service="gpu-inference",endpoint="192.168.1.11",state="yellow"} 25
```

#### 7.1.2 Panic Mode Metrics

```prometheus
# Panic mode state
loxilb_panic_mode_active{service="gpu-inference"} 0

# Panic mode events
loxilb_panic_mode_enters_total{service="gpu-inference"} 3
loxilb_panic_mode_exits_total{service="gpu-inference"} 3
loxilb_panic_mode_timeouts_total{service="gpu-inference"} 0

# Panic mode duration
loxilb_panic_mode_duration_seconds{service="gpu-inference"} 45.3

# Connections during panic
loxilb_panic_mode_connections_total{service="gpu-inference"} 127
```

#### 7.1.3 Connection Metrics

```prometheus
# Connections by endpoint health state
loxilb_connections_to_endpoint_total{service="gpu-inference",endpoint="192.168.1.10",state="green"} 1042
loxilb_connections_to_endpoint_total{service="gpu-inference",endpoint="192.168.1.11",state="yellow"} 234
loxilb_connections_to_endpoint_total{service="gpu-inference",endpoint="192.168.1.12",state="red"} 12

# Connection outcomes
loxilb_connection_outcome_total{service="gpu-inference",mode="normal",result="success"} 10520
loxilb_connection_outcome_total{service="gpu-inference",mode="panic",result="success"} 127
loxilb_connection_outcome_total{service="gpu-inference",mode="reject",result="failure"} 0
```

### 7.2 Logging

#### 7.2.1 Log Levels and Messages

**INFO Level:**
```
[LB] Health state updated - service=10.0.1.100:80 ep=192.168.1.10 state=YELLOW→GREEN
[LB-PANIC] Entering panic mode: 0/4 healthy (0%), policy=panic
[LB-PANIC] Exiting panic mode: 2/4 healthy (50%)
```

**DEBUG Level:**
```
[LB] Endpoint selection - service=10.0.1.100:80 algorithm=RR selected=192.168.1.10 state=GREEN
[LB] Weight calculation - endpoint=192.168.1.11 base_weight=100 health_state=YELLOW effective_weight=25
```

**ERROR Level:**
```
[LB-EMERGENCY] All endpoints unhealthy, no panic mode configured - service=10.0.1.100:80
[LB] Failed to update health state - VIP=10.0.1.100, port=80, epIP=192.168.1.10
```

### 7.3 Alerting Rules

#### 7.3.1 Critical Alerts

```yaml
groups:
  - name: loxilb_health_alerts
    rules:
      - alert: AllEndpointsDown
        expr: loxilb_endpoint_health_state{state="green"} == 0 and loxilb_endpoint_health_state{state="yellow"} == 0
        for: 1m
        severity: critical
        annotations:
          summary: "All endpoints unhealthy for {{ $labels.service }}"
          description: "Service {{ $labels.service }} has no healthy (GREEN/YELLOW) endpoints"

      - alert: PanicModeActive
        expr: loxilb_panic_mode_active == 1
        for: 2m
        severity: warning
        annotations:
          summary: "Panic mode active for {{ $labels.service }}"
          description: "Service {{ $labels.service }} in panic mode for {{ $value }}s"

      - alert: PanicModeStuck
        expr: loxilb_panic_mode_duration_seconds > 300
        severity: critical
        annotations:
          summary: "Panic mode timeout exceeded for {{ $labels.service }}"
          description: "Service {{ $labels.service }} stuck in panic mode ({{ $value }}s > 300s)"
```

### 7.4 Grafana Dashboard

#### 7.4.1 Dashboard Panels

**Panel 1: Endpoint Health Distribution**
```json
{
  "title": "Endpoint Health States",
  "type": "pie",
  "targets": [
    {
      "expr": "sum(loxilb_endpoint_health_state) by (state)",
      "legendFormat": "{{ state }}"
    }
  ]
}
```

**Panel 2: Panic Mode Timeline**
```json
{
  "title": "Panic Mode Events",
  "type": "graph",
  "targets": [
    {
      "expr": "loxilb_panic_mode_active",
      "legendFormat": "{{ service }}"
    }
  ]
}
```

**Panel 3: Traffic Distribution**
```json
{
  "title": "Connections by Health State",
  "type": "graph",
  "targets": [
    {
      "expr": "rate(loxilb_connections_to_endpoint_total[5m])",
      "legendFormat": "{{ endpoint }} ({{ state }})"
    }
  ]
}
```

---

## 8. Migration and Compatibility

### 8.1 Backward Compatibility

#### 8.1.1 Data Structure Compatibility

**Binary Layout:**
```c
// OLD structure (before)
struct mf_xfrm_inf {
  uint8_t nat_flags;
  uint8_t inactive;      // Offset: 1
  uint8_t wprio;         // Offset: 2
  uint8_t nv6;           // Offset: 3
  // ... rest at offset 4+
};

// NEW structure (after)
struct mf_xfrm_inf {
  uint8_t nat_flags;
  uint8_t inactive;      // Offset: 1 (SAME)
  uint8_t wprio;         // Offset: 2 (SAME)
  uint8_t health_state;  // Offset: 3 (was nv6)
  uint8_t nv6;           // Offset: 4 (MOVED)
  // ... rest at offset 5+
};
```

**Migration Strategy:**
```c
// During upgrade, map old structure to new
void migrate_endpoint_structure(struct mf_xfrm_inf *old_ep, struct mf_xfrm_inf *new_ep) {
  // Copy all fields
  memcpy(new_ep, old_ep, sizeof(struct mf_xfrm_inf));

  // Initialize health_state based on inactive flag
  if (old_ep->inactive == 1) {
    new_ep->health_state = 2;  // RED
  } else {
    new_ep->health_state = 0;  // GREEN
  }

  // Ensure backward compatibility
  new_ep->inactive = (new_ep->health_state == 2) ? 1 : 0;
}
```

#### 8.1.2 API Compatibility

**Old API (still supported):**
```bash
# Old style - sets health_state based on inactive flag
curl -X POST /config/endpoint/192.168.1.10/inactive \
  -d '{"inactive": 1}'

# Internally maps to: health_state = 2 (RED)
```

**New API (recommended):**
```bash
# New style - explicit health state
curl -X POST /config/endpoint/192.168.1.10/health \
  -d '{"health_state": "yellow"}'

# Sets: health_state = 1, inactive = 0
```

### 8.2 Feature Flags

#### 8.2.1 Gradual Rollout

```go
// Global feature flag
var HealthDegradationEnabled = false

func init() {
  // Read from environment or config
  HealthDegradationEnabled = os.Getenv("LOXILB_HEALTH_DEGRADATION") == "true"
}

// In endpoint update logic
func (R *RuleH) SetEPHostState(...) {
  if HealthDegradationEnabled {
    // Use new three-state model
    ep.healthState = mapStateToHealthValue(state)
  } else {
    // Use legacy binary model
    ep.inactive = (state == cmn.HostStateRed) ? 1 : 0
  }
}
```

#### 8.2.2 Per-Service Feature Control

```yaml
# Service-level feature flag
services:
  - name: gpu-inference
    features:
      health_degradation: enabled
      panic_mode: enabled

  - name: legacy-api
    features:
      health_degradation: disabled  # Use binary model
      panic_mode: disabled
```

### 8.3 Upgrade Path

#### 8.3.1 Rolling Upgrade Procedure

**Phase 1: Control Plane Upgrade**
1. Deploy new control plane with feature flag **disabled**
2. Verify existing functionality unchanged
3. Gradual feature enablement per service

**Phase 2: Data Plane Upgrade**
1. Load new eBPF programs with backward-compatible structures
2. Maintain dual code paths (old + new selection logic)
3. Feature flag controls which path is active

**Phase 3: Full Activation**
1. Enable health degradation for non-critical services
2. Monitor metrics and logs
3. Gradual rollout to all services
4. Remove legacy code paths after stabilization

### 8.4 Rollback Plan

**Rollback Trigger:**
- Critical bugs in new selection logic
- Performance regression >10%
- Unexpected panic mode activations

**Rollback Procedure:**
```bash
# Emergency rollback
loxilbctl set global-config \
  --feature health-degradation=disabled \
  --feature panic-mode=disabled

# Verify legacy behavior restored
loxilbctl get lb status --verbose
```

**Data Preservation:**
```go
// During rollback, map new states to old binary model
func rollbackHealthState(healthState uint8) uint8 {
  // YELLOW → active (0)
  // RED → inactive (1)
  return (healthState == 2) ? 1 : 0
}
```

---

## Appendix A: Code File Changes Summary

### A.1 Modified Files

| File | Changes | Lines Added | Lines Modified |
|------|---------|-------------|----------------|
| `loxilb-ebpf/common/llb_dpapi.h` | Add `health_state`, `failure_policy` fields | ~20 | ~5 |
| `loxilb-ebpf/kernel/llb_kern_natlbfwd.c` | Panic mode logic, health helpers | ~150 | ~30 |
| `loxilb-ebpf/common/sockproxy.c` | Panic mode for FullProxy | ~80 | ~20 |
| `loxilb-ebpf/common/sockproxy.h` | Panic config structures | ~15 | ~5 |
| `pkg/loxinet/rules.go` | Three-state health update | ~50 | ~15 |
| `pkg/loxinet/dpbroker.go` | New DP hook interface | ~20 | ~5 |
| `pkg/loxinet/dpebpf_linux.go` | Health state update implementation | ~80 | ~20 |

**Total:** ~415 lines added, ~100 lines modified

### A.2 New Files

| File | Purpose | Lines |
|------|---------|-------|
| `pkg/loxinet/health_degradation.go` | Health state management logic | ~200 |
| `pkg/loxinet/panic_mode.go` | Panic mode policy implementation | ~150 |
| `api/models/health_state.go` | API models for health states | ~80 |
| `api/handlers/health_handler.go` | REST API handlers | ~120 |

**Total:** ~550 lines new code

---

## Appendix B: References

### B.1 Industry Standards

- **Envoy Proxy Documentation:** [Panic Threshold](https://www.envoyproxy.io/docs/envoy/latest/intro/arch_overview/upstream/load_balancing/panic_threshold)
- **HAProxy Configuration Manual:** [option allbackups](https://www.haproxy.org/download/2.8/doc/configuration.txt)
- **Cilium Load Balancing:** [Health-aware LB](https://docs.cilium.io/en/stable/network/kubernetes/kubeproxy-free/)
- **Google Cloud Load Balancing:** [Failover Policies](https://cloud.google.com/load-balancing/docs/backend-service#failover)

### B.2 Related LoxiLB Documentation

- `PERSIST_Plan.md` - Session persistence implementation
- `PERSIST_SUMMARY.md` - Persistence architecture overview
- `pkg/loxinet/rules.go#L2760` - Current health state function

### B.3 External Dependencies

- eBPF kernel version: 4.19+
- libbpf version: 0.8+
- Go version: 1.23.0+

---

**Document End**
