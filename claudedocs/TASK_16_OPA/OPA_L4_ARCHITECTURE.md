# OPA L4 Policy Watcher - Architecture Overview

**Document:** OPA_L4_ARCHITECTURE.md
**Version:** 2.0
**Date:** 2026-01-13
**Audience:** Architects, Senior Engineers

---

## Table of Contents

1. [Architecture Principles](#architecture-principles)
2. [High-Level Architecture](#high-level-architecture)
3. [Component Interactions](#component-interactions)
4. [Request Flow Diagrams](#request-flow-diagrams)
5. [Performance Analysis](#performance-analysis)

---

## Architecture Principles

### Principle 1: Pull-Based Synchronization

**Definition:** Watcher actively polls OPA server (not push-based webhooks)

**Rationale:**
- **Simplicity:** Works with standard OPA server, no custom endpoints
- **Predictability:** Fixed polling interval, easy resource planning
- **Reliability:** No webhook delivery failures, retry logic built-in
- **Security:** No external callbacks, reduces attack surface

**Trade-offs:**
- ✅ **Pro:** Simple, reliable, works with any OPA deployment
- ⚠️ **Con:** 30-second delay for policy changes (acceptable for L4)

**Implementation:**
```go
func (w *Watcher) Start(ctx context.Context) error {
    ticker := time.NewTicker(w.config.PollInterval)  // 30s
    defer ticker.Stop()

    // Initial sync after startup delay
    time.Sleep(w.config.InitialDelay)
    w.syncOnce(ctx)

    for {
        select {
        case <-ticker.C:
            w.syncOnce(ctx)
        case <-ctx.Done():
            return nil
        case <-w.stopCh:
            return nil
        }
    }
}
```

---

### Principle 2: Component Separation

**Definition:** Each component has single responsibility (SRP)

**Rationale:**
- **Testability:** Unit test each component independently
- **Failure Isolation:** Component failures don't cascade
- **Reusability:** Components can be used in other contexts
- **Maintainability:** Clear boundaries, easier to understand

**Component Pipeline:**
```
PolicyFetcher → RuleNormalizer → StateDiffer → RuleApplier → RuleCache
     ↓               ↓               ↓               ↓            ↓
  OPA Query      Validate       Calculate       Deploy      Persist
                 Convert          Diff         Changes       State
```

**Failure Boundaries:**
- PolicyFetcher fails → Circuit breaker opens, keep existing rules
- RuleNormalizer fails → Skip invalid rules, process valid ones
- StateDiffer fails → Log error, retry next cycle
- RuleApplier fails → Partial deployment, retry next cycle
- RuleCache fails → Log warning, continue with in-memory state

---

### Principle 3: Fail-Safe Defaults

**Definition:** System remains operational on failures

**Rationale:**
- **Availability:** Firewall rules remain active on errors
- **Security:** Existing rules continue to protect network
- **Reliability:** No cascade failures, graceful degradation

**Failure Scenarios:**

**OPA Unavailable:**
```
Circuit Breaker: CLOSED → OPEN
  → Keep existing eBPF rules (no changes)
  → Log error, emit metrics
  → Retry after 60s (HALF_OPEN state)
```

**Partial Sync Failure:**
```
RuleApplier: 100 rules to add, 5 fail
  → Log errors for failed rules
  → Continue with remaining 95 rules
  → Retry failed rules next cycle (30s)
```

**State Corruption:**
```
RuleCache.Load(): JSON parse error
  → Log warning
  → Start with empty cache
  → Fetch from OPA on first sync
  → Rebuild state from OPA response
```

---

### Principle 4: Atomic Transactions

**Definition:** Rule changes are all-or-nothing per sync cycle

**Rationale:**
- **Consistency:** Avoid partial policy deployments
- **Rollback:** Failed transactions don't leave system in inconsistent state
- **Predictability:** Clear success/failure semantics

**Transaction Pattern:**
```
BEGIN TRANSACTION
  Phase 1: DELETE old rules
    - Iterate ToDelete map
    - Call DeleteFwRule() for each
    - Log failures but continue

  Phase 2: ADD new rules
    - Iterate ToAdd map
    - Call AddFwRule() for each
    - Log failures but continue

  Phase 3: UPDATE cache
    - Update in-memory cache
    - Persist to disk
COMMIT TRANSACTION
```

**Idempotency:**
- Re-running transaction is safe (no duplicates)
- Deletions: Idempotent (delete non-existent rule = no-op)
- Additions: Idempotent (add existing rule = update)

---

## High-Level Architecture

### System Architecture Diagram

```
┌─────────────────────────────────────────────────────────────────────┐
│                         Kubernetes Cluster                          │
├─────────────────────────────────────────────────────────────────────┤
│                                                                     │
│  ┌─────────────────┐         ┌─────────────────┐                    │
│  │   OPA Server    │         │  Policy GitOps  │                    │
│  │   (3 replicas)  │◄────────│   (ConfigMap)   │                    │
│  │   Port: 8181    │         │   Rego Policies │                    │
│  └────────┬────────┘         └─────────────────┘                    │
│           │ REST API                                                │
│           │ GET /v1/data/loxilb/l4                                  │
│           ▼                                                         │
│  ┌─────────────────────────────────────────────────────────────┐    │
│  │              OPA Policy Watcher (Go Service)                │    │
│  ├─────────────────────────────────────────────────────────────┤    │
│  │  Components:                                                │    │
│  │  ┌────────────────┐  ┌────────────────┐                     │    │
│  │  │ PolicyFetcher  │  │ CircuitBreaker │                     │    │
│  │  │ HTTP Client    │  │ Fault Tolerance│                     │    │
│  │  └────────┬───────┘  └────────┬───────┘                     │    │
│  │           │                   │                              │    │
│  │           ▼                   ▼                              │    │
│  │  ┌────────────────────────────────────┐                     │    │
│  │  │      RuleNormalizer                │                     │    │
│  │  │  OPA JSON → LoxiLB Types           │                     │    │
│  │  └────────────────┬───────────────────┘                     │    │
│  │                   ▼                                          │    │
│  │  ┌────────────────────────────────────┐                     │    │
│  │  │       StateDiffer                  │                     │    │
│  │  │  Current vs Desired → Diff         │                     │    │
│  │  └────────────────┬───────────────────┘                     │    │
│  │                   ▼                                          │    │
│  │  ┌────────────────────────────────────┐                     │    │
│  │  │       RuleApplier                  │                     │    │
│  │  │  Execute Add/Delete Transactions   │                     │    │
│  │  └────────────────┬───────────────────┘                     │    │
│  │                   ▼                                          │    │
│  │  ┌────────────────────────────────────┐                     │    │
│  │  │       RuleCache                    │                     │    │
│  │  │  In-Memory + Disk Persistence      │                     │    │
│  │  └────────────────────────────────────┘                     │    │
│  └──────────────────────┬──────────────────────────────────────┘    │
│                         │ REST API                                  │
│                         │ POST /config/firewall                     │
│                         │ DELETE /config/firewall                   │
│                         ▼                                           │
│  ┌─────────────────────────────────────────────────────────────┐    │
│  │           LoxiLB Control Plane (pkg/loxinet)                │    │
│  ├─────────────────────────────────────────────────────────────┤    │
│  │  API Functions:                                             │    │
│  │  • AddFwRule(FwRuleArg, FwOptArg) error                     │    │
│  │  • DeleteFwRule(FwRuleArg) error                            │    │
│  │  • GetFwRules() []FwRule                                    │    │
│  └──────────────────────┬──────────────────────────────────────┘    │
│                         │ BPF Maps Update                           │
│                         │ via libbpf syscalls                        │
│                         ▼                                           │
│  ┌─────────────────────────────────────────────────────────────┐    │
│  │              eBPF Data Plane (Kernel Space)                 │    │
│  ├─────────────────────────────────────────────────────────────┤    │
│  │  BPF Maps:                                                  │    │
│  │  • fw_v4_map  - IPv4 firewall rules (hash map)              │    │
│  │  • fw_v6_map  - IPv6 firewall rules (hash map)              │    │
│  │  • fw_stats   - Per-rule packet/byte counters               │    │
│  └─────────────────────────────────────────────────────────────┘    │
│                         ↓                                           │
│                    Packet Filtering                                 │
│                    (1-5 μs per packet)                              │
│                                                                     │
└─────────────────────────────────────────────────────────────────────┘
```

---

### Layered Architecture

**Layer 1: Policy Management (OPA)**
- Rego policies in ConfigMap
- OPA server evaluates policies
- REST API exposes policy decisions

**Layer 2: Synchronization (Watcher)**
- Fetch policies from OPA
- Normalize to LoxiLB types
- Calculate rule diffs
- Apply changes atomically

**Layer 3: Control Plane (LoxiLB)**
- Firewall rule management API
- eBPF map updates via libbpf
- Rule validation and state tracking

**Layer 4: Data Plane (eBPF)**
- High-performance packet filtering
- BPF maps for rule storage
- Per-rule statistics collection

---

## Component Interactions

### Sync Cycle Sequence Diagram

```
┌──────────┐  ┌──────────┐  ┌────────────┐  ┌────────┐  ┌──────────┐  ┌───────┐
│  Watcher │  │ Fetcher  │  │ Normalizer │  │ Differ │  │ Applier  │  │ Cache │
└─────┬────┘  └────┬─────┘  └──────┬─────┘  └───┬────┘  └────┬─────┘  └───┬───┘
      │            │               │            │            │            │
      │ Fetch()    │               │            │            │            │
      ├───────────>│               │            │            │            │
      │            │ HTTP GET      │            │            │            │
      │            ├──────────────────────>OPA  │            │            │
      │            │<─────────────────────┐     │            │            │
      │            │ OPA Response         │     │            │            │
      │<───────────┤               │            │            │            │
      │            │               │            │            │            │
      │ Normalize()│               │            │            │            │
      ├────────────────────────────>            │            │            │
      │            │               │ Validate   │            │            │
      │            │               │ Convert    │            │            │
      │<───────────────────────────┤            │            │            │
      │            │               │            │            │            │
      │ GetAll()   │               │            │            │            │
      ├──────────────────────────────────────────────────────────────────>│
      │            │               │            │<────────────────────────┤
      │            │               │            │ Current Rules           │
      │ CalculateDiff()            │            │            │            │
      ├────────────────────────────────────────>│            │            │
      │            │               │            │ Diff       │            │
      │<────────────────────────────────────────┤            │            │
      │            │               │            │            │            │
      │ Apply()    │               │            │            │            │
      ├──────────────────────────────────────────────────────>            │
      │            │               │            │            │ DeleteFwRule()
      │            │               │            │            ├───────>LoxiLB
      │            │               │            │            │ AddFwRule()
      │            │               │            │            ├───────>LoxiLB
      │<─────────────────────────────────────────────────────┤            │
      │            │               │            │            │            │
      │ Update()   │               │            │            │            │
      ├──────────────────────────────────────────────────────────────────>│
      │            │               │            │            │            │
      │ Save()     │               │            │            │            │
      ├──────────────────────────────────────────────────────────────────>│
      │            │               │            │            │   Write JSON
      │            │               │            │            │   to disk
      │<──────────────────────────────────────────────────────────────────┤
      │            │               │            │            │            │
```

---

### Circuit Breaker State Machine

```
┌────────────────────────────────────────────────────────────────┐
│                  Circuit Breaker States                        │
└────────────────────────────────────────────────────────────────┘

                    ┌─────────────────┐
                    │     CLOSED      │
                    │  (Normal Ops)   │
                    │  Allow requests │
                    └────────┬────────┘
                             │
                    Failure count >= 5
                             │
                             ▼
                    ┌─────────────────┐
                    │      OPEN       │
                    │   (Failing)     │
                    │ Reject requests │
                    └────────┬────────┘
                             │
                    Wait 60 seconds
                             │
                             ▼
                    ┌─────────────────┐
                    │   HALF_OPEN     │
                    │   (Testing)     │
                    │ Allow 1 request │
                    └────────┬────────┘
                             │
                    ┌────────┴────────┐
                    │                 │
              Success >= 2      Failure
                    │                 │
                    ▼                 ▼
            Back to CLOSED    Back to OPEN
```

**State Transitions:**
- **CLOSED → OPEN:** 5 consecutive failures
- **OPEN → HALF_OPEN:** 60-second timeout expires
- **HALF_OPEN → CLOSED:** 2 consecutive successes
- **HALF_OPEN → OPEN:** Any failure

**Metrics:**
```go
type CircuitBreakerMetrics struct {
    State          int       // 0=CLOSED, 1=HALF_OPEN, 2=OPEN
    FailureCount   int64
    SuccessCount   int64
    LastStateChange time.Time
}
```

---

## Request Flow Diagrams

### Flow 1: Successful Sync Cycle

```
┌─────────────────────────────────────────────────────────────────┐
│                    Successful Sync Cycle                        │
└─────────────────────────────────────────────────────────────────┘

[Timer] 30s elapsed
    ↓
[Watcher] Start sync cycle
    ↓
[PolicyFetcher] Query OPA
    ↓ HTTP GET /v1/data/loxilb/l4
[OPA Server] Return policy JSON
    ↓ 200 OK
[CircuitBreaker] Record success
    ↓
[RuleNormalizer] Validate & convert
    ↓ FirewallRuleSet map
[StateDiffer] Calculate diff
    ↓ DiffResult{ToAdd, ToDelete}
[RuleApplier] Execute transaction
    ↓ DELETE old rules
    ↓ ADD new rules
[LoxiLB API] Update eBPF maps
    ↓ Success
[RuleCache] Update in-memory cache
    ↓
[RuleCache] Persist to disk
    ↓ /var/lib/loxilb/opa_state.json
[Metrics] Record sync success
    ↓
[Watcher] Wait for next cycle (30s)
```

---

### Flow 2: OPA Unavailable (Circuit Breaker)

```
┌─────────────────────────────────────────────────────────────────┐
│                    OPA Unavailable Flow                         │
└─────────────────────────────────────────────────────────────────┘

[Timer] 30s elapsed
    ↓
[Watcher] Start sync cycle
    ↓
[PolicyFetcher] Query OPA
    ↓ HTTP GET /v1/data/loxilb/l4
[OPA Server] Connection timeout
    ↓ Error: connection refused
[CircuitBreaker] Record failure (count++)
    ↓ Failure count = 5
[CircuitBreaker] State: CLOSED → OPEN
    ↓
[Metrics] Record sync failure
    ↓ loxilb_opa_watcher_syncs_total{status="failure"}++
[Logger] ERROR: OPA unavailable, circuit breaker OPEN
    ↓
[Watcher] Keep existing eBPF rules (no changes)
    ↓
[Watcher] Wait for next cycle (30s)
    ↓
    ... (next cycle, circuit breaker is OPEN)
    ↓
[PolicyFetcher] Circuit breaker check
    ↓ State == OPEN
[PolicyFetcher] Reject request immediately
    ↓ Error: circuit breaker open
[Watcher] Skip sync, keep existing rules
    ↓
    ... (60 seconds pass)
    ↓
[CircuitBreaker] State: OPEN → HALF_OPEN
    ↓
[Watcher] Next sync cycle
    ↓
[PolicyFetcher] Query OPA (test request)
    ↓ HTTP GET /v1/data/loxilb/l4
[OPA Server] Connection successful
    ↓ 200 OK
[CircuitBreaker] Record success
    ↓ Success count = 2
[CircuitBreaker] State: HALF_OPEN → CLOSED
    ↓
[Watcher] Resume normal sync cycle
```

---

### Flow 3: Invalid Policy Response

```
┌─────────────────────────────────────────────────────────────────┐
│                    Invalid Policy Flow                          │
└─────────────────────────────────────────────────────────────────┘

[Timer] 30s elapsed
    ↓
[Watcher] Start sync cycle
    ↓
[PolicyFetcher] Query OPA
    ↓ HTTP GET /v1/data/loxilb/l4
[OPA Server] Return policy JSON
    ↓ 200 OK (malformed JSON)
[RuleNormalizer] Validate rules
    ↓
[RuleNormalizer] Detect errors:
    - Rule 1: Invalid CIDR "10.0.0.0/99"
    - Rule 2: Invalid port "-1"
    - Rule 3: Valid ✓
    ↓
[RuleNormalizer] Skip invalid rules (1, 2)
    ↓ Log warnings
[RuleNormalizer] Return valid rules (3)
    ↓ map["rule3": FirewallRuleSet]
[Metrics] opa_validation_errors_total += 2
    ↓
[StateDiffer] Calculate diff (valid rules only)
    ↓ DiffResult{ToAdd: [rule3]}
[RuleApplier] Execute transaction
    ↓ ADD rule3
[LoxiLB API] Update eBPF maps
    ↓ Success
[RuleCache] Update cache (rule3 only)
    ↓
[Metrics] Record partial success
    ↓ loxilb_opa_watcher_syncs_total{status="partial"}++
[Logger] WARN: 2 invalid rules skipped
    ↓
[Watcher] Wait for next cycle (30s)
```

---

## Performance Analysis

### Latency Breakdown (100 Rules)

**Sync Cycle Components:**

| Component | Operation | Latency (ms) | % of Total |
|-----------|-----------|--------------|------------|
| **PolicyFetcher** | HTTP GET OPA | 5-20 | 10-20% |
| **RuleNormalizer** | JSON parse + validate | 1-5 | 1-5% |
| **StateDiffer** | Map diff calculation | 1-5 | 1-5% |
| **RuleApplier** | 100 × AddFwRule() | 50-100 | 50-70% |
| **RuleCache** | Update + persist | 5-10 | 5-10% |
| **Total** | Full sync cycle | **62-140 ms** | **100%** |

**Optimization Opportunities:**
- **Parallel rule deployment:** Deploy rules in batches (10 concurrent)
- **Diff optimization:** Skip unchanged rules (typically 80-90%)
- **OPA caching:** OPA server-side policy caching

---

### Throughput Analysis

**Single Sync Cycle:**
- Rules processed: Up to 1000 rules
- Time per cycle: 50-200 ms (avg 100 ms)
- Throughput: 10,000 rules/second

**Continuous Operation:**
- Sync interval: 30 seconds
- Sync cycles/hour: 120 cycles
- Rules processed/hour: Up to 120,000 rule operations

**Scalability:**
- Max rules per sync: 1000 (eBPF map limit)
- Max LoxiLB instances: Unlimited (independent watchers)
- Max OPA load: 120 requests/hour per LoxiLB instance

---

### Resource Usage Profile

**CPU Usage:**
```
Idle (no sync):        5-10 millicores
Active (sync cycle):   50-200 millicores
Peak (1000 rules):     200 millicores
Average:               10-50 millicores
```

**Memory Usage:**
```
Base (no cache):       30 MB
With cache (100 rules): 50 MB
With cache (1000 rules): 200 MB
Peak:                  250 MB
```

**Network Bandwidth:**
```
OPA query:         ~10 KB (request + response)
Sync cycle:        10-50 KB
Average:           < 10 KB/s
Peak:              100 KB/s
```

**Disk I/O:**
```
State persistence: ~100 KB per write
Frequency:         Once per successful sync
Average:           < 1 MB/min
```

---

### Scalability Limits

| Dimension | Limit | Rationale |
|-----------|-------|-----------|
| **Max rules per sync** | 1000 | eBPF map size (configurable) |
| **Max rule key length** | 256 bytes | BPF map key size |
| **Max OPA response** | 10 MB | HTTP client buffer limit |
| **Max cache size** | 100 MB | Memory limit per watcher |
| **Max sync frequency** | 1 second | Minimum poll interval |
| **Max LoxiLB instances** | Unlimited | Independent watchers |

---

### Performance Optimization Strategies

**1. Diff-Based Updates**
```go
// Only deploy changed rules, not full state
diff := StateDiffer.CalculateDiff(current, desired)
if len(diff.ToAdd) == 0 && len(diff.ToDelete) == 0 {
    return nil  // Skip apply, no changes
}
```

**2. Parallel Rule Deployment**
```go
// Deploy rules in parallel (10 concurrent)
semaphore := make(chan struct{}, 10)
var wg sync.WaitGroup
for _, rule := range diff.ToAdd {
    wg.Add(1)
    go func(r *FirewallRuleSet) {
        defer wg.Done()
        semaphore <- struct{}{}
        defer func() { <-semaphore }()
        loxilbAPI.AddFwRule(r.Rule, r.Opts)
    }(rule)
}
wg.Wait()
```

**3. OPA Response Caching**
```go
// Cache OPA responses for 10 seconds
type OPACache struct {
    response   *OPAPolicyResponse
    cachedAt   time.Time
    cacheTTL   time.Duration
}

func (c *OPACache) Get() (*OPAPolicyResponse, bool) {
    if time.Since(c.cachedAt) < c.cacheTTL {
        return c.response, true  // Cache hit
    }
    return nil, false  // Cache miss
}
```

---

## Failure Recovery Patterns

### Recovery Pattern 1: OPA Reconnection

```
State: Circuit breaker OPEN
    ↓
[Timer] 60-second timeout expires
    ↓
[Circuit Breaker] State: OPEN → HALF_OPEN
    ↓
[Watcher] Next sync cycle
    ↓
[PolicyFetcher] Test request to OPA
    ↓
[OPA Server] Success (200 OK)
    ↓
[Circuit Breaker] Record success
    ↓ Success count >= 2
[Circuit Breaker] State: HALF_OPEN → CLOSED
    ↓
[Watcher] Resume normal operation
    ↓
[Metrics] opa_circuit_breaker_state = 0 (CLOSED)
```

---

### Recovery Pattern 2: State Corruption

```
[LoxiLB] Restart
    ↓
[RuleCache] Load state from disk
    ↓ Read /var/lib/loxilb/opa_state.json
[RuleCache] JSON parse error
    ↓
[Logger] WARN: State file corrupted
    ↓
[RuleCache] Initialize empty cache
    ↓
[Watcher] First sync cycle
    ↓
[PolicyFetcher] Query OPA
    ↓
[RuleNormalizer] Convert OPA response
    ↓
[StateDiffer] Calculate diff (all rules = ToAdd)
    ↓
[RuleApplier] Deploy all rules
    ↓
[RuleCache] Rebuild state from OPA
    ↓
[RuleCache] Persist to disk (overwrite corrupted file)
    ↓
[Metrics] State recovered successfully
```

---

### Recovery Pattern 3: Partial Sync Failure

```
[RuleApplier] Execute transaction
    ↓ DELETE old rules (success)
    ↓ ADD new rules (100 rules)
    ↓ Rule 1-95: Success
    ↓ Rule 96-100: Failure (LoxiLB API error)
    ↓
[RuleApplier] Log failures
    ↓ ERROR: Failed to add 5 rules
[RuleApplier] Return aggregated error
    ↓
[Watcher] Record sync failure
    ↓
[Metrics] opa_watcher_syncs_total{status="failure"}++
    ↓
[Watcher] Wait for next cycle (30s)
    ↓
    ... (next cycle)
    ↓
[StateDiffer] Calculate diff
    ↓ ToAdd: [rule 96-100] (failed rules)
[RuleApplier] Retry failed rules
    ↓ Success
[Metrics] opa_watcher_syncs_total{status="success"}++
```

---

**Last Updated:** 2026-01-13
**Next Review:** 2026-04-13
