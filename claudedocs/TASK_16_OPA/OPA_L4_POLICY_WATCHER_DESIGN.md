# OPA Policy Watcher: Implementation Design Document

**Version:** 1.0
**Date:** 2026-01-12
**Author:** LoxiLB Development Team
**Status:** Design Review

---

## Table of Contents

1. [Executive Summary](#executive-summary)
2. [System Architecture](#system-architecture)
3. [Component Design](#component-design)
4. [Data Flow](#data-flow)
5. [API Specifications](#api-specifications)
6. [Deployment Architecture](#deployment-architecture)
7. [Error Handling & Resilience](#error-handling--resilience)
8. [Performance Characteristics](#performance-characteristics)
9. [Security Considerations](#security-considerations)
10. [Operational Guide](#operational-guide)
11. [Testing Strategy](#testing-strategy)
12. [Migration Path](#migration-path)

---

## Executive Summary

### Purpose

The **OPA Policy Watcher** is a passive mode policy enforcement component that bridges Open Policy Agent (OPA) policy decisions with LoxiLB's eBPF firewall data plane. It enables declarative, centralized L4 network access control by automatically synchronizing OPA-generated firewall rules to LoxiLB's high-performance eBPF filtering engine.

### Key Benefits

| Benefit | Description | Business Value |
|---------|-------------|----------------|
| **Declarative Policy** | Define firewall rules in Rego, not imperative code | Reduced configuration errors |
| **Centralized Control** | Single source of truth for L4 policies | Simplified compliance auditing |
| **High Performance** | eBPF fast-path filtering (1-5μs latency) | Minimal performance impact |
| **Zero Trust** | Network-level enforcement before L7 | Defense-in-depth security |
| **GitOps Ready** | Policy-as-code with version control | Audit trail and rollback |

### Scope

**In Scope:**
- L4 firewall rule synchronization (IP, port, protocol)
- Pull-based polling architecture (30s interval)
- Circuit breaker pattern for OPA availability
- Persistent state management
- Prometheus metrics integration

**Out of Scope:**
- L7 request-time authorization (use active mode)
- Custom OPA policy compilation
- Multi-cluster policy federation
- Real-time (<1s) policy updates

---

## System Architecture

### High-Level Architecture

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
│           │ /v1/data/loxilb/l4                                      │
│           ▼                                                         │
│  ┌─────────────────────────────────────────────────────────────┐    │
│  │              OPA Policy Watcher (Go Service)                │    │
│  ├─────────────────────────────────────────────────────────────┤    │
│  │  Components:                                                │    │
│  │  • PolicyFetcher    - OPA HTTP client + circuit breaker     │    │
│  │  • RuleNormalizer   - JSON → LoxiLB type converter          │    │
│  │  • StateDiffer      - Rule diff calculator                  │    │
│  │  • RuleApplier      - Atomic transaction executor           │    │
│  │  • RuleCache        - In-memory + persistent state          │    │
│  └──────────────────────┬──────────────────────────────────────┘    │
│                         │ REST API                                  │
│                         │ POST /config/firewall                     │
│                         ▼                                           │
│  ┌─────────────────────────────────────────────────────────────┐    │
│  │           LoxiLB Control Plane (pkg/loxinet)                │    │
│  ├─────────────────────────────────────────────────────────────┤    │
│  │  • AddFwRule(FwRuleArg, FwOptArg)                           │    │
│  │  • DeleteFwRule(FwRuleArg)                                  │    │
│  │  • GetFwRules() []FwRule                                    │    │
│  └──────────────────────┬──────────────────────────────────────┘    │
│                         │ BPF Maps Update                           │
│                         ▼                                           │
│  ┌─────────────────────────────────────────────────────────────┐    │
│  │              eBPF Data Plane (Kernel Space)                 │    │
│  ├─────────────────────────────────────────────────────────────┤    │
│  │  BPF Maps:                                                  │    │
│  │  • fw_v4_map  - IPv4 firewall rules                         │    │
│  │  • fw_v6_map  - IPv6 firewall rules                         │    │
│  │  • fw_stats   - Per-rule statistics                         │    │
│  └─────────────────────────────────────────────────────────────┘    │
│                         ↓                                           │
│                    Packet Filtering (1-5μs)                         │
│                                                                     │
└─────────────────────────────────────────────────────────────────────┘
```

### Architecture Principles

1. **Pull-Based Synchronization**: Watcher polls OPA (not push-based webhooks)
   - **Rationale**: Simpler, works with standard OPA, predictable resource usage
   - **Trade-off**: 30s delay for policy changes (acceptable for L4 rules)

2. **Component Separation**: Each component has single responsibility
   - **Rationale**: Testability, clear failure boundaries, reusability
   - **Pattern**: Fetcher → Normalizer → Differ → Applier → Cache

3. **Fail-Safe Defaults**: System remains operational on failures
   - **OPA unavailable**: Keep existing rules (circuit breaker open)
   - **Partial sync failure**: Log errors, retry next cycle
   - **State corruption**: Restore from persistent state

4. **Atomic Transactions**: Rule changes are all-or-nothing
   - **Pattern**: Delete old rules → Add new rules → Update cache
   - **Rollback**: If add fails, log error but keep deletes (cleanup)

---

## Component Design

### 1. PolicyFetcher

**Responsibility:** Query OPA for firewall policy rules

**Interface:**
```go
type PolicyFetcher struct {
    opaURL         string
    policyPath     string
    httpClient     *http.Client
    circuitBreaker *CircuitBreaker
    metrics        *FetcherMetrics
}

func (pf *PolicyFetcher) Fetch(ctx context.Context) (*OPAPolicyResponse, error)
```

**Key Features:**
- HTTP client with configurable timeout (default: 5s)
- Circuit breaker for OPA unavailability
- Retry logic with exponential backoff
- Request/response metrics tracking

**Error Handling:**
- HTTP timeout → Circuit breaker records failure
- HTTP 4xx/5xx → Parse error message, record failure
- JSON parse error → Record failure, return error
- Circuit breaker open → Return error immediately

**Configuration:**
```go
type FetcherConfig struct {
    OPAURL     string        // http://opa:8181
    PolicyPath string        // loxilb/l4
    Timeout    time.Duration // 5s
}
```

---

### 2. RuleNormalizer

**Responsibility:** Convert OPA JSON to LoxiLB firewall rule types

**Interface:**
```go
type RuleNormalizer struct {
    metrics *NormalizerMetrics
}

func (rn *RuleNormalizer) Normalize(opaResp *OPAPolicyResponse) (map[string]*FirewallRuleSet, error)
```

**Validation Rules:**
- Source/Destination IP must be valid CIDR notation
- Protocol must be 0 (any), 6 (TCP), 17 (UDP), or 132 (SCTP)
- Port ranges: min ≤ max, both in [0, 65535]
- Action must be "allow" or "drop"
- Preference must be positive integer

**OPA Response Format:**
```json
{
  "result": {
    "l4": {
      "firewall_access_rules": [
        {
          "sourceIP": "10.0.0.0/8",
          "destinationIP": "10.100.1.10",
          "protocol": 0,
          "minSourcePort": 0,
          "maxSourcePort": 65535,
          "minDestinationPort": 0,
          "maxDestinationPort": 65535,
          "action": "allow",
          "preference": 100
        }
      ],
      "default_deny_rules": [
        {
          "sourceIP": "0.0.0.0/0",
          "destinationIP": "10.100.1.10",
          "protocol": 0,
          "action": "drop",
          "preference": 1000
        }
      ]
    }
  }
}
```

**LoxiLB Type Conversion:**
```go
// OPA JSON → LoxiLB FwRuleArg
type FirewallRuleSet struct {
    Rule cmn.FwRuleArg  // Source/Dest IP, ports, protocol
    Opts cmn.FwOptArg   // Allow/Drop, Mark, Record
}
```

**Error Handling:**
- Invalid CIDR → Skip rule, log warning, increment error counter
- Invalid port range → Skip rule, log warning
- Missing required field → Skip rule, log warning
- Unknown action → Skip rule, log warning

---

### 3. StateDiffer

**Responsibility:** Calculate minimal rule changes (diff)

**Interface:**
```go
type StateDiffer struct {
    metrics *DifferMetrics
}

type DiffResult struct {
    ToAdd    map[string]*FirewallRuleSet
    ToDelete map[string]*FirewallRuleSet
    Unchanged map[string]*FirewallRuleSet
}

func (sd *StateDiffer) CalculateDiff(current, desired map[string]*FirewallRuleSet) *DiffResult
```

**Algorithm:**
```
1. For each rule in desired:
     If NOT in current → Add to ToAdd

2. For each rule in current:
     If NOT in desired → Add to ToDelete

3. For each rule in both → Add to Unchanged
```

**Rule Key Generation:**
```
Key = "{srcIP}|{dstIP}|{proto}|{srcPortMin}-{srcPortMax}|{dstPortMin}-{dstPortMax}|{pref}"

Example: "10.0.0.0/8|10.100.1.10|0|0-65535|0-65535|100"
```

**Optimization:**
- Empty diff detection: Skip apply if ToAdd and ToDelete are empty
- Minimal change set: Only deploy actual differences

---

### 4. RuleApplier

**Responsibility:** Execute rule changes as atomic transaction

**Interface:**
```go
type RuleApplier struct {
    loxilbAPI LoxiLBAPI
    metrics   *ApplierMetrics
}

type LoxiLBAPI interface {
    AddFwRule(ctx context.Context, rule cmn.FwRuleArg, opts cmn.FwOptArg) error
    DeleteFwRule(ctx context.Context, rule cmn.FwRuleArg) error
}

func (ra *RuleApplier) Apply(ctx context.Context, diff *DiffResult) error
```

**Execution Order:**
```
Phase 1: DELETE old rules (cleanup)
  - Iterate ToDelete map
  - Call DeleteFwRule() for each
  - Log failures but continue

Phase 2: ADD new rules (deployment)
  - Iterate ToAdd map
  - Call AddFwRule() for each
  - Log failures but continue

Phase 3: Error aggregation
  - If any failures → Return aggregated error
  - Else → Return nil (success)
```

**Transaction Semantics:**
- **Best-effort atomic**: Try to apply all changes
- **No rollback**: Deletions are permanent (cleanup)
- **Idempotency**: Re-running apply is safe

**Error Handling:**
- AddFwRule failure → Log error, continue to next rule
- DeleteFwRule failure → Log error, continue to next rule
- Partial success → Return error with details

---

### 5. RuleCache

**Responsibility:** Manage in-memory and persistent rule state

**Interface:**
```go
type RuleCache struct {
    rules     map[string]*FirewallRuleSet
    statePath string
    mu        sync.RWMutex
    metrics   *CacheMetrics
}

func (rc *RuleCache) GetAll() map[string]*FirewallRuleSet
func (rc *RuleCache) Update(rules map[string]*FirewallRuleSet)
func (rc *RuleCache) Load() error
func (rc *RuleCache) Save() error
```

**Persistence Format (JSON):**
```json
{
  "10.0.0.0/8|10.100.1.10|0|0-65535|0-65535|100": {
    "rule": {
      "srcIP": "10.0.0.0/8",
      "dstIP": "10.100.1.10",
      "proto": 0,
      "srcPortMin": 0,
      "srcPortMax": 65535,
      "dstPortMin": 0,
      "dstPortMax": 65535,
      "pref": 100
    },
    "opts": {
      "allow": true,
      "drop": false,
      "record": false,
      "mark": 0
    }
  }
}
```

**File Operations:**
- **Load**: Read JSON from disk on startup
- **Save**: Write JSON to disk after successful apply
- **Path**: `/var/lib/loxilb/opa_state.json`

**Concurrency:**
- Read-write mutex for thread-safe access
- Copy-on-read to prevent race conditions

---

### 6. CircuitBreaker

**Responsibility:** Protect against OPA unavailability

**State Machine:**
```
CLOSED (normal) ─[failure_threshold]→ OPEN (failing)
     ↑                                      │
     │                                      │ [timeout]
     │                                      ▼
     └───[success_threshold]────── HALF_OPEN (testing)
```

**Configuration:**
```go
type CircuitBreakerConfig struct {
    Enabled          bool
    FailureThreshold int           // 5 consecutive failures → OPEN
    SuccessThreshold int           // 2 consecutive successes → CLOSED
    Timeout          time.Duration // 60s before HALF_OPEN
}
```

**Behavior:**
- **CLOSED**: Allow all requests, track failures
- **OPEN**: Reject all requests, wait for timeout
- **HALF_OPEN**: Allow test request, track success/failure

**Integration:**
- PolicyFetcher checks circuit breaker before HTTP request
- Success → RecordSuccess() → Decrement failure counter
- Failure → RecordFailure() → Increment failure counter

---

### 7. Main Watcher Orchestrator

**Responsibility:** Coordinate all components and manage lifecycle

**Interface:**
```go
type Watcher struct {
    config     Config
    fetcher    *PolicyFetcher
    normalizer *RuleNormalizer
    differ     *StateDiffer
    applier    *RuleApplier
    cache      *RuleCache
    metrics    *Metrics
    running    atomic.Bool
    stopCh     chan struct{}
}

func (w *Watcher) Start(ctx context.Context) error
func (w *Watcher) Stop()
func (w *Watcher) syncOnce(ctx context.Context) error
```

**Sync Cycle Flow:**
```
1. Fetch policies from OPA
   ↓
2. Normalize rules (OPA JSON → LoxiLB types)
   ↓
3. Calculate diff (current vs desired)
   ↓
4. Apply changes (delete → add)
   ↓
5. Update cache
   ↓
6. Persist state (if enabled)
```

**Lifecycle Management:**
```
Start() → Initial delay → Initial sync → Periodic sync (30s)
                                           ↓
                                      [ctx.Done() or stopCh]
                                           ↓
                                         Stop()
```

---

## Data Flow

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

## API Specifications

### OPA Data API (Input)

**Endpoint:** `GET /v1/data/loxilb/l4`

**Request:** None (query data endpoint)

**Response:**
```json
{
  "result": {
    "l4": {
      "firewall_access_rules": [
        {
          "sourceIP": "string (CIDR)",
          "destinationIP": "string (CIDR)",
          "protocol": "integer (0=any, 6=TCP, 17=UDP, 132=SCTP)",
          "minSourcePort": "integer [0-65535]",
          "maxSourcePort": "integer [0-65535]",
          "minDestinationPort": "integer [0-65535]",
          "maxDestinationPort": "integer [0-65535]",
          "action": "string (allow|drop)",
          "preference": "integer (priority, lower=higher priority)",
          "record": "boolean (enable logging, optional)",
          "mark": "integer (fwmark, optional)"
        }
      ],
      "default_deny_rules": [...]
    }
  }
}
```

---

### LoxiLB Firewall API (Output)

**Add Rule Endpoint:** `POST /config/firewall`

**Request:**
```json
{
  "ruleArguments": {
    "sourceIP": "10.0.0.0/8",
    "destinationIP": "10.100.1.10",
    "protocol": 0,
    "minSourcePort": 0,
    "maxSourcePort": 65535,
    "minDestinationPort": 0,
    "maxDestinationPort": 65535,
    "preference": 100
  },
  "opts": {
    "allow": true,
    "drop": false,
    "record": false,
    "mark": 0
  }
}
```

**Response:**
```json
{
  "status": "success"
}
```

---

**Delete Rule Endpoint:** `DELETE /config/firewall`

**Request:**
```json
{
  "ruleArguments": {
    "sourceIP": "10.0.0.0/8",
    "destinationIP": "10.100.1.10",
    "protocol": 0,
    "minSourcePort": 0,
    "maxSourcePort": 65535,
    "minDestinationPort": 0,
    "maxDestinationPort": 65535,
    "preference": 100
  }
}
```

**Response:**
```json
{
  "status": "success"
}
```

---

### Watcher Metrics API

**Endpoint:** `GET /metrics/opa-watcher`

**Response:**
```json
{
  "watcher": {
    "running": true,
    "total_syncs": 120,
    "successful_syncs": 118,
    "failed_syncs": 2,
    "success_rate": 98.33,
    "last_sync_time": "2026-01-12T14:30:00Z",
    "last_sync_duration": "1.2s"
  },
  "rules": {
    "current_count": 15,
    "total_added": 45,
    "total_deleted": 30
  },
  "circuit_breaker": {
    "state": "closed"
  }
}
```

---

**Health Check Endpoint:** `GET /health/opa-watcher`

**Response:**
```json
{
  "healthy": true,
  "running": true,
  "circuit_breaker": "closed"
}
```

**HTTP Status Codes:**
- `200 OK`: Healthy (running + circuit breaker closed)
- `503 Service Unavailable`: Unhealthy (stopped or circuit breaker open)

---

## Deployment Architecture

### Kubernetes Deployment

**Components:**
1. **OPA Server** (3 replicas for HA)
2. **LoxiLB** (DaemonSet with policy watcher enabled)
3. **ConfigMap** (OPA policies in Rego)

**Deployment Manifest:**
```yaml
apiVersion: apps/v1
kind: DaemonSet
metadata:
  name: loxilb
  namespace: kube-system
spec:
  selector:
    matchLabels:
      app: loxilb
  template:
    metadata:
      labels:
        app: loxilb
    spec:
      hostNetwork: true
      containers:
      - name: loxilb
        image: ghcr.io/loxilb-io/loxilb:latest
        env:
        # OPA Policy Watcher Configuration
        - name: OPA_PASSIVE_MODE
          value: "true"
        - name: OPA_URL
          value: "http://opa.loxilb-system.svc.cluster.local:8181"
        - name: OPA_POLICY_PATH
          value: "loxilb/l4"
        - name: OPA_TIMEOUT
          value: "5s"
        - name: OPA_POLL_INTERVAL
          value: "30s"
        - name: OPA_INITIAL_DELAY
          value: "10s"
        - name: OPA_PERSIST_STATE
          value: "true"
        - name: OPA_CIRCUIT_BREAKER_ENABLED
          value: "true"
        - name: OPA_CIRCUIT_BREAKER_FAILURE_THRESHOLD
          value: "5"
        - name: OPA_CIRCUIT_BREAKER_TIMEOUT
          value: "60s"

        volumeMounts:
        - name: loxilb-state
          mountPath: /var/lib/loxilb

        securityContext:
          privileged: true

      volumes:
      - name: loxilb-state
        hostPath:
          path: /var/lib/loxilb
          type: DirectoryOrCreate
```

---

### Configuration Parameters

| Environment Variable | Default | Description |
|---------------------|---------|-------------|
| `OPA_PASSIVE_MODE` | `false` | Enable policy watcher |
| `OPA_URL` | - | OPA server URL (required) |
| `OPA_POLICY_PATH` | `loxilb/l4` | OPA data path |
| `OPA_TIMEOUT` | `5s` | OPA request timeout |
| `OPA_POLL_INTERVAL` | `30s` | Sync interval |
| `OPA_INITIAL_DELAY` | `10s` | Initial delay before first sync |
| `OPA_PERSIST_STATE` | `true` | Enable state persistence |
| `OPA_CIRCUIT_BREAKER_ENABLED` | `true` | Enable circuit breaker |
| `OPA_CIRCUIT_BREAKER_FAILURE_THRESHOLD` | `5` | Failures before OPEN |
| `OPA_CIRCUIT_BREAKER_TIMEOUT` | `60s` | OPEN → HALF_OPEN timeout |

---

## Error Handling & Resilience

### Failure Scenarios

#### Scenario 1: OPA Server Unavailable

**Symptoms:**
- HTTP connection timeout
- DNS resolution failure
- HTTP 503 errors

**Behavior:**
```
1. PolicyFetcher detects failure
2. Circuit breaker records failure (count++)
3. If count >= threshold (5):
   → Circuit breaker state: CLOSED → OPEN
4. Subsequent requests rejected immediately
5. After timeout (60s):
   → Circuit breaker state: OPEN → HALF_OPEN
6. Test request allowed
7. If success:
   → Circuit breaker state: HALF_OPEN → CLOSED
```

**Impact:**
- ✅ Existing firewall rules remain active
- ✅ No cascade failures
- ✅ Auto-recovery when OPA returns

---

#### Scenario 2: Invalid OPA Policy Response

**Symptoms:**
- Malformed JSON
- Missing required fields
- Invalid CIDR notation

**Behavior:**
```
1. RuleNormalizer detects validation error
2. Skip invalid rule, log warning
3. Increment validation error counter
4. Continue processing remaining rules
5. If 0 valid rules:
   → Skip apply, keep existing rules
```

**Impact:**
- ⚠️ Partial policy deployment
- ✅ Invalid rules skipped (safe)
- ✅ Existing rules preserved

---

#### Scenario 3: LoxiLB API Failure

**Symptoms:**
- AddFwRule() returns error
- DeleteFwRule() returns error

**Behavior:**
```
1. RuleApplier logs error
2. Continue with remaining rules (best-effort)
3. Aggregate all errors
4. Return combined error at end
5. Next sync cycle will retry
```

**Impact:**
- ⚠️ Partial rule deployment
- ✅ Retried next cycle (30s)
- ✅ Idempotent operations

---

#### Scenario 4: State Persistence Failure

**Symptoms:**
- Disk full
- Permission denied
- I/O error

**Behavior:**
```
1. RuleCache.Save() returns error
2. Log warning (non-fatal)
3. Continue operation (in-memory state valid)
4. Retry save next cycle
```

**Impact:**
- ⚠️ State not persisted
- ✅ Runtime operation continues
- ✅ Will restore on next successful save

---

### Retry Strategy

**Exponential Backoff:**
```
Attempt 1: Immediate
Attempt 2: 1s delay
Attempt 3: 2s delay
Attempt 4: 4s delay
Max: 3 retries
```

**Applied to:**
- OPA HTTP requests (fetcher)
- LoxiLB API calls (applier)

---

### Graceful Degradation

| Component Failure | Degraded Functionality | User Impact |
|-------------------|------------------------|-------------|
| OPA unavailable | Keep existing rules | No new policies |
| LoxiLB API error | Retry next cycle | 30s delay |
| State persistence failure | In-memory only | Loss on restart |
| Circuit breaker open | No policy updates | Manual intervention |

---

## Performance Characteristics

### Latency Analysis

| Operation | Expected Latency | P95 Latency | P99 Latency |
|-----------|-----------------|-------------|-------------|
| OPA HTTP request | 5-20ms | 50ms | 100ms |
| Rule normalization | 1-5ms | 10ms | 20ms |
| Diff calculation | 1-5ms | 10ms | 20ms |
| LoxiLB API call (per rule) | 5-10ms | 20ms | 50ms |
| **Total sync cycle** | **50-200ms** | **500ms** | **1s** |

**Note:** For 100 rules:
- Add/Delete: 100 × 10ms = 1s
- Total: ~1.5s for full sync

---

### Throughput

| Metric | Value |
|--------|-------|
| Rules synced per cycle | Up to 1000 rules |
| Sync cycles per hour | 120 cycles (30s interval) |
| Rules processed per hour | Up to 120,000 rules |

---

### Resource Usage

| Resource | Typical | Peak |
|----------|---------|------|
| CPU | 10-50m | 200m |
| Memory | 50MB | 200MB |
| Disk I/O | <1MB/min | 10MB/min |
| Network | <10KB/s | 100KB/s |

---

### Scalability Limits

| Dimension | Limit | Rationale |
|-----------|-------|-----------|
| Max rules per sync | 1000 | LoxiLB eBPF map size |
| Max rule size | 256 bytes | BPF map value size |
| Max OPA response | 10MB | HTTP client limit |
| Max cache size | 100MB | Memory limit |

---

## Security Considerations

### Threat Model

| Threat | Mitigation |
|--------|-----------|
| **Malicious OPA policy** | Validate rules in normalizer |
| **OPA server compromise** | mTLS + RBAC on OPA API |
| **Man-in-the-middle** | HTTPS for OPA communication |
| **Privilege escalation** | LoxiLB API internal-only |
| **State tampering** | File permissions (0600) |
| **DoS via policy churn** | Rate limiting (30s interval) |

---

### Security Best Practices

1. **Network Isolation**
   - Deploy OPA in separate namespace (loxilb-system)
   - Use NetworkPolicy to restrict access
   - Internal ClusterIP service (not exposed externally)

2. **Authentication & Authorization**
   - OPA API: Token-based auth (optional)
   - LoxiLB API: Internal localhost-only
   - State file: Root-only permissions

3. **Policy Validation**
   - Rego policy unit tests
   - CI/CD pipeline validation
   - OPA policy linting (opa check)

4. **Audit Logging**
   - All sync operations logged
   - Policy changes tracked
   - Prometheus metrics for alerting

---

## Operational Guide

### Startup Procedure

```bash
1. Deploy OPA server
   kubectl apply -f opa-deployment.yaml

2. Deploy OPA policies (ConfigMap)
   kubectl apply -f opa-policies.yaml

3. Enable policy watcher in LoxiLB
   kubectl set env daemonset/loxilb -n kube-system \
     OPA_PASSIVE_MODE=true \
     OPA_URL=http://opa.loxilb-system.svc.cluster.local:8181

4. Verify watcher started
   kubectl logs -n kube-system -l app=loxilb | grep "OPA-Watcher"
   # Expected: [OPA-Watcher] Starting policy watcher (interval=30s)

5. Check health
   curl http://localhost:11111/health/opa-watcher
   # Expected: {"healthy":true,"running":true,"circuit_breaker":"closed"}
```

---

### Monitoring & Alerting

**Key Metrics (Prometheus):**
```
# Sync success rate
loxilb_opa_watcher_syncs_total{status="success"}
loxilb_opa_watcher_syncs_total{status="failure"}

# Sync duration
loxilb_opa_watcher_sync_duration_seconds

# Rule count
loxilb_opa_firewall_rules_total{source="opa"}

# Circuit breaker state
loxilb_opa_circuit_breaker_state{target="opa"}
```

**Alerting Rules:**
```yaml
- alert: OPAWatcherDown
  expr: loxilb_opa_watcher_syncs_total{status="failure"} > 5
  for: 5m
  annotations:
    summary: "OPA Policy Watcher failing"

- alert: OPACircuitBreakerOpen
  expr: loxilb_opa_circuit_breaker_state{target="opa"} == 2
  for: 2m
  annotations:
    summary: "OPA Circuit Breaker open (unavailable)"

- alert: OPASyncSlow
  expr: loxilb_opa_watcher_sync_duration_seconds > 5
  for: 5m
  annotations:
    summary: "OPA sync taking too long"
```

---

### Troubleshooting Guide

#### Problem: Watcher not starting

**Symptoms:**
```
No logs with "[OPA-Watcher]" prefix
```

**Diagnosis:**
```bash
1. Check environment variable
   kubectl get pod -n kube-system loxilb-xxx -o yaml | grep OPA_PASSIVE_MODE
   # Expected: OPA_PASSIVE_MODE=true

2. Check logs
   kubectl logs -n kube-system loxilb-xxx | grep -i opa
```

**Solution:**
```bash
# Ensure OPA_PASSIVE_MODE=true is set
kubectl set env daemonset/loxilb -n kube-system OPA_PASSIVE_MODE=true
```

---

#### Problem: OPA connection failing

**Symptoms:**
```
[OPA-Fetcher] HTTP request failed: connection refused
[CircuitBreaker] State: CLOSED → OPEN
```

**Diagnosis:**
```bash
1. Check OPA service
   kubectl get svc -n loxilb-system opa
   # Expected: ClusterIP with port 8181

2. Test OPA API
   kubectl run -it --rm debug --image=curlimages/curl --restart=Never -- \
     curl http://opa.loxilb-system.svc.cluster.local:8181/health
   # Expected: {"status":"ok"}

3. Check OPA logs
   kubectl logs -n loxilb-system -l app=opa
```

**Solution:**
```bash
# If OPA not responding, restart
kubectl rollout restart deployment/opa -n loxilb-system
```

---

#### Problem: Rules not being applied

**Symptoms:**
```
[Watcher] Sync complete (no errors)
But LoxiLB firewall rules not updated
```

**Diagnosis:**
```bash
1. Check OPA policy output
   kubectl exec -it -n loxilb-system opa-xxx -- \
     curl localhost:8181/v1/data/loxilb/l4
   # Expected: JSON with firewall_access_rules

2. Check watcher metrics
   curl http://localhost:11111/metrics/opa-watcher
   # Look at: rules.total_added, rules.total_deleted

3. Check LoxiLB firewall rules
   loxicmd get firewall
```

**Solution:**
```bash
# If OPA policy returns empty result, check Rego policy
kubectl get configmap opa-policies -n loxilb-system -o yaml

# Test policy in OPA playground
https://play.openpolicyagent.org
```

---

#### Problem: Circuit breaker stuck open

**Symptoms:**
```
[CircuitBreaker] State: OPEN
[OPA-Fetcher] circuit breaker open: OPA unavailable
```

**Diagnosis:**
```bash
1. Check circuit breaker state
   curl http://localhost:11111/metrics/opa-watcher
   # Look at: circuit_breaker.state

2. Check OPA health
   kubectl get pods -n loxilb-system -l app=opa
```

**Solution:**
```bash
# Wait for timeout (60s) or restart watcher
kubectl rollout restart daemonset/loxilb -n kube-system
```

---

### Policy Update Workflow

**Step 1: Update Rego Policy**
```bash
# Edit ConfigMap
kubectl edit configmap opa-policies -n loxilb-system

# Or replace from file
kubectl apply -f opa-policies.yaml
```

**Step 2: Verify OPA Reload**
```bash
# OPA auto-reloads ConfigMap within 30s
kubectl logs -n loxilb-system -l app=opa | grep "policy reloaded"
```

**Step 3: Wait for Sync**
```bash
# Watcher syncs every 30s
# Watch logs
kubectl logs -n kube-system -l app=loxilb -f | grep "OPA-Watcher"

# Expected:
# [OPA-Watcher] Starting sync cycle
# [OPA-Watcher] ✓ Sync complete: +5 -2 rules
```

**Step 4: Verify Rules**
```bash
# Check LoxiLB firewall rules
loxicmd get firewall

# Or via API
curl http://localhost:11111/config/firewall
```

---

## Testing Strategy

### Unit Tests

**Components to Test:**
1. **PolicyFetcher**: Mock OPA HTTP responses
2. **RuleNormalizer**: Test validation logic
3. **StateDiffer**: Test diff calculation
4. **RuleApplier**: Mock LoxiLB API calls
5. **RuleCache**: Test concurrent access
6. **CircuitBreaker**: Test state transitions

**Example Test:**
```go
func TestPolicyFetcher_Fetch_Success(t *testing.T) {
    // Setup mock OPA server
    mockOPA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        w.WriteHeader(http.StatusOK)
        json.NewEncoder(w).Encode(map[string]interface{}{
            "result": map[string]interface{}{
                "l4": map[string]interface{}{
                    "firewall_access_rules": []interface{}{
                        map[string]interface{}{
                            "sourceIP": "10.0.0.0/8",
                            "destinationIP": "10.100.1.10",
                            "protocol": 0,
                            "action": "allow",
                            "preference": 100,
                        },
                    },
                },
            },
        })
    }))
    defer mockOPA.Close()

    // Create fetcher
    fetcher := NewPolicyFetcher(mockOPA.URL, "loxilb/l4", 5*time.Second, CircuitBreakerConfig{})

    // Execute
    resp, err := fetcher.Fetch(context.Background())

    // Assert
    assert.NoError(t, err)
    assert.NotNil(t, resp)
    assert.Contains(t, resp.Result, "l4")
}
```

---

### Integration Tests

**Scenarios:**
1. **End-to-End Sync**: OPA → Watcher → LoxiLB
2. **Circuit Breaker**: OPA unavailable → OPEN → HALF_OPEN → CLOSED
3. **State Persistence**: Save → Restart → Load
4. **Rule Conflicts**: Duplicate rules, invalid rules

**Setup:**
```go
func TestIntegration_SyncWorkflow(t *testing.T) {
    // 1. Start mock OPA server
    opa := startMockOPA(t)
    defer opa.Close()

    // 2. Start mock LoxiLB API
    loxilb := startMockLoxiLB(t)
    defer loxilb.Close()

    // 3. Create watcher
    watcher := setupWatcher(t, opa.URL, loxilb)

    // 4. Run sync cycle
    err := watcher.syncOnce(context.Background())
    assert.NoError(t, err)

    // 5. Verify rules deployed
    rules := loxilb.GetDeployedRules()
    assert.Len(t, rules, 2) // Expected 2 rules
}
```

---

### Performance Tests

**Benchmarks:**
```go
func BenchmarkWatcher_SyncCycle(b *testing.B) {
    watcher := setupBenchmarkWatcher(b)
    ctx := context.Background()

    b.ResetTimer()
    for i := 0; i < b.N; i++ {
        watcher.syncOnce(ctx)
    }
}

// Expected results:
// BenchmarkWatcher_SyncCycle-8    100    15.2 ms/op
```

---

### End-to-End Tests (Kubernetes)

**Test Scenarios:**
1. Deploy OPA + LoxiLB in test cluster
2. Apply test policies
3. Verify firewall rules deployed
4. Test traffic filtering (curl + netcat)

**Script:**
```bash
#!/bin/bash
# e2e-test.sh

set -e

# 1. Deploy test environment
kubectl apply -f test/k8s/

# 2. Wait for pods ready
kubectl wait --for=condition=Ready pod -l app=opa -n loxilb-system --timeout=60s
kubectl wait --for=condition=Ready pod -l app=loxilb -n kube-system --timeout=60s

# 3. Apply test policy
kubectl apply -f test/policies/test-policy.yaml

# 4. Wait for sync (30s + buffer)
sleep 40

# 5. Verify rules deployed
RULES=$(loxicmd get firewall | grep -c "10.0.0.0/8")
if [ "$RULES" -ne "1" ]; then
    echo "FAIL: Expected 1 rule, got $RULES"
    exit 1
fi

# 6. Test traffic allowed
if ! curl -s --connect-timeout 5 http://10.100.1.10/; then
    echo "FAIL: Traffic should be allowed"
    exit 1
fi

# 7. Test traffic blocked
if curl -s --connect-timeout 5 http://10.100.1.11/ 2>/dev/null; then
    echo "FAIL: Traffic should be blocked"
    exit 1
fi

echo "PASS: All tests passed"
```

---

## Migration Path

### Phase 1: Development & Testing (Week 1-2)

**Deliverables:**
- [ ] Component implementation
- [ ] Unit tests (>80% coverage)
- [ ] Integration tests
- [ ] Documentation

**Tasks:**
```
1. Implement PolicyFetcher, CircuitBreaker
2. Implement RuleNormalizer, StateDiffer
3. Implement RuleApplier, RuleCache
4. Implement Watcher orchestrator
5. Write unit tests
6. Write integration tests
7. Create deployment manifests
```

---

### Phase 2: Staging Deployment (Week 3)

**Environment:** Non-production Kubernetes cluster

**Goals:**
- Validate end-to-end workflow
- Test OPA policy updates
- Measure performance
- Verify monitoring/alerting

**Tasks:**
```
1. Deploy OPA + LoxiLB in staging
2. Create test policies
3. Run traffic tests
4. Measure sync latency
5. Test failure scenarios (OPA down, invalid policies)
6. Configure Prometheus alerts
```

---

### Phase 3: Production Rollout (Week 4)

**Strategy:** Canary deployment

**Rollout Plan:**
```
Day 1: Enable on 10% of LoxiLB nodes
  - Monitor metrics (sync success rate, latency)
  - Verify no traffic impact

Day 3: Increase to 50% of nodes
  - Monitor for 48 hours
  - Check for any anomalies

Day 5: Full rollout (100% of nodes)
  - Continue monitoring
  - Document lessons learned
```

**Rollback Plan:**
```
If issues detected:
1. Set OPA_PASSIVE_MODE=false
2. Restart LoxiLB pods
3. Rules revert to pre-watcher state
```

---

### Phase 4: Operations & Maintenance

**Ongoing Tasks:**
```
Weekly:
- Review sync metrics
- Check for policy errors
- Validate alerting rules

Monthly:
- Update OPA policies as needed
- Review circuit breaker incidents
- Optimize performance (if needed)

Quarterly:
- Update dependencies (OPA, Go)
- Review security posture
- Performance benchmarking
```

---

## Appendix

### A. Configuration Examples

**Example 1: Office Network Allowlist**
```rego
package loxilb.l4

office_network := "10.0.0.0/8"
prod_api := "10.100.1.10"

firewall_access_rules[rule] {
    rule := {
        "sourceIP": office_network,
        "destinationIP": prod_api,
        "protocol": 0,
        "action": "allow",
        "preference": 100
    }
}

default_deny_rules[rule] {
    rule := {
        "sourceIP": "0.0.0.0/0",
        "destinationIP": prod_api,
        "protocol": 0,
        "action": "drop",
        "preference": 1000
    }
}
```

---

**Example 2: Port-Specific Access**
```rego
package loxilb.l4

app_pods := "10.200.0.0/16"
database_server := "10.100.2.10"
postgres_port := 5432

firewall_access_rules[rule] {
    rule := {
        "sourceIP": app_pods,
        "destinationIP": database_server,
        "protocol": 6,  # TCP
        "minDestinationPort": postgres_port,
        "maxDestinationPort": postgres_port,
        "action": "allow",
        "preference": 50
    }
}

default_deny_rules[rule] {
    rule := {
        "sourceIP": "0.0.0.0/0",
        "destinationIP": database_server,
        "protocol": 0,
        "action": "drop",
        "preference": 100
    }
}
```

---

**Example 3: Time-Based Access**
```rego
package loxilb.l4

import future.keywords.if

admin_ips := ["10.1.1.0/24"]
servers := ["10.100.3.10", "10.100.3.11"]

is_maintenance_window if {
    now := time.now_ns()
    day := time.weekday(now)
    hour := time.clock([now, "UTC"])[0]
    day == 6  # Saturday
    hour >= 2
    hour < 6  # 2 AM - 6 AM UTC
}

firewall_access_rules[rule] if {
    is_maintenance_window
    admin_ip := admin_ips[_]
    server := servers[_]
    rule := {
        "sourceIP": admin_ip,
        "destinationIP": server,
        "protocol": 6,  # TCP
        "minDestinationPort": 22,  # SSH
        "maxDestinationPort": 22,
        "action": "allow",
        "preference": 10
    }
}

default_deny_rules[rule] if {
    not is_maintenance_window
    server := servers[_]
    rule := {
        "sourceIP": "0.0.0.0/0",
        "destinationIP": server,
        "protocol": 6,
        "minDestinationPort": 22,
        "maxDestinationPort": 22,
        "action": "drop",
        "preference": 1
    }
}
```

---

### B. Glossary

| Term | Definition |
|------|------------|
| **OPA** | Open Policy Agent - CNCF policy engine |
| **Rego** | Policy language used by OPA |
| **eBPF** | Extended Berkeley Packet Filter - kernel technology |
| **Circuit Breaker** | Design pattern for handling failures gracefully |
| **Passive Mode** | Pre-deployed rules (vs active per-request evaluation) |
| **CIDR** | Classless Inter-Domain Routing notation (e.g., 10.0.0.0/8) |
| **Firewall Rule** | L4 access control entry (IP, port, protocol) |
| **Diff** | Difference between current and desired state |
| **Sync Cycle** | One iteration of policy synchronization |

---

### C. References

**External Documentation:**
- OPA Documentation: https://www.openpolicyagent.org/docs/
- OPA REST API: https://www.openpolicyagent.org/docs/latest/rest-api/
- LoxiLB Documentation: https://github.com/loxilb-io/loxilb
- Circuit Breaker Pattern: https://martinfowler.com/bliki/CircuitBreaker.html

**Internal Documentation:**
- LoxiLB Firewall API: `api/swagger.yml`
- LoxiLB Rules Implementation: `pkg/loxinet/rules.go`
- eBPF Data Plane: `loxilb-ebpf/kernel/`

---

### D. Change Log

| Version | Date | Author | Changes |
|---------|------|--------|---------|
| 1.0 | 2026-01-12 | LoxiLB Team | Initial design document |

---

## Document Approval

**Prepared By:** LoxiLB Development Team
**Reviewed By:** [Name], Senior Architect
**Approved By:** [Name], Engineering Manager
**Date:** 2026-01-12

**Next Review Date:** 2026-04-12 (Quarterly)

---

**END OF DOCUMENT**
