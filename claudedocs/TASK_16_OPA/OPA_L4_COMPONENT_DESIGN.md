# OPA L4 Policy Watcher - Component Design

**Document:** OPA_L4_COMPONENT_DESIGN.md
**Version:** 2.0
**Date:** 2026-01-13
**Audience:** Engineers, Developers

---

## Table of Contents

1. [Component Overview](#component-overview)
2. [Component 1: PolicyFetcher](#component-1-policyfetcher)
3. [Component 2: RuleNormalizer](#component-2-rulenormalizer)
4. [Component 3: StateDiffer](#component-3-statediffer)
5. [Component 4: RuleApplier](#component-4-ruleapplier)
6. [Component 5: RuleCache](#component-5-rulecache)
7. [Component 6: CircuitBreaker](#component-6-circuitbreaker)
8. [Component 7: Watcher Orchestrator](#component-7-watcher-orchestrator)

---

## Component Overview

The OPA Policy Watcher consists of 7 components that form a processing pipeline:

```
PolicyFetcher → RuleNormalizer → StateDiffer → RuleApplier → RuleCache
                                                                  ↑
                CircuitBreaker ←─────────────────────────────────┘
                       ↑
                Watcher Orchestrator (Coordinates all components)
```

**Component Responsibilities:**

| Component | Responsibility | Input | Output |
|-----------|----------------|-------|--------|
| **PolicyFetcher** | Query OPA for policies | OPA URL | OPA JSON response |
| **RuleNormalizer** | Validate & convert rules | OPA JSON | LoxiLB FirewallRuleSet map |
| **StateDiffer** | Calculate rule changes | Current + Desired rules | DiffResult (add/delete) |
| **RuleApplier** | Execute rule changes | DiffResult | Success/Failure |
| **RuleCache** | Manage state persistence | FirewallRuleSet map | In-memory + disk state |
| **CircuitBreaker** | Fault tolerance | Success/Failure events | CLOSED/OPEN/HALF_OPEN |
| **Watcher** | Coordinate lifecycle | Config | Orchestrated sync cycle |

---

## Component 1: PolicyFetcher

**Responsibility:** Query OPA server for firewall policy rules

### Interface

```go
package watcher

import (
    "context"
    "net/http"
    "time"
)

type PolicyFetcher struct {
    opaURL         string
    policyPath     string
    httpClient     *http.Client
    circuitBreaker *CircuitBreaker
    metrics        *FetcherMetrics
}

type FetcherConfig struct {
    OPAURL     string        // http://opa:8181
    PolicyPath string        // loxilb/l4
    Timeout    time.Duration // 5s
}

type OPAPolicyResponse struct {
    Result struct {
        L4 struct {
            FirewallAccessRules []OPARule `json:"firewall_access_rules"`
            DefaultDenyRules    []OPARule `json:"default_deny_rules"`
        } `json:"l4"`
    } `json:"result"`
}

type OPARule struct {
    SourceIP           string `json:"sourceIP"`
    DestinationIP      string `json:"destinationIP"`
    Protocol           int    `json:"protocol"`
    MinSourcePort      int    `json:"minSourcePort"`
    MaxSourcePort      int    `json:"maxSourcePort"`
    MinDestinationPort int    `json:"minDestinationPort"`
    MaxDestinationPort int    `json:"maxDestinationPort"`
    Action             string `json:"action"`
    Preference         int    `json:"preference"`
    Record             bool   `json:"record,omitempty"`
    Mark               int    `json:"mark,omitempty"`
}

func NewPolicyFetcher(cfg FetcherConfig, cb *CircuitBreaker) *PolicyFetcher
func (pf *PolicyFetcher) Fetch(ctx context.Context) (*OPAPolicyResponse, error)
```

### Implementation

```go
func NewPolicyFetcher(cfg FetcherConfig, cb *CircuitBreaker) *PolicyFetcher {
    return &PolicyFetcher{
        opaURL:     cfg.OPAURL,
        policyPath: cfg.PolicyPath,
        httpClient: &http.Client{
            Timeout: cfg.Timeout,
            Transport: &http.Transport{
                MaxIdleConns:        10,
                MaxIdleConnsPerHost: 10,
                IdleConnTimeout:     30 * time.Second,
            },
        },
        circuitBreaker: cb,
        metrics:        &FetcherMetrics{},
    }
}

func (pf *PolicyFetcher) Fetch(ctx context.Context) (*OPAPolicyResponse, error) {
    // Check circuit breaker before making request
    if !pf.circuitBreaker.AllowRequest() {
        pf.metrics.CircuitBreakerRejections.Add(1)
        return nil, fmt.Errorf("circuit breaker open: OPA unavailable")
    }

    // Build OPA query URL
    url := fmt.Sprintf("%s/v1/data/%s", pf.opaURL, pf.policyPath)

    // Create HTTP request with context
    req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
    if err != nil {
        return nil, fmt.Errorf("failed to create request: %w", err)
    }
    req.Header.Set("Content-Type", "application/json")

    // Execute HTTP request
    start := time.Now()
    resp, err := pf.httpClient.Do(req)
    latency := time.Since(start)

    // Record metrics
    pf.metrics.RequestDuration.Observe(latency.Seconds())

    if err != nil {
        pf.circuitBreaker.RecordFailure()
        pf.metrics.RequestsTotal.WithLabelValues("error").Inc()
        return nil, fmt.Errorf("OPA request failed: %w", err)
    }
    defer resp.Body.Close()

    // Check HTTP status
    if resp.StatusCode != http.StatusOK {
        pf.circuitBreaker.RecordFailure()
        pf.metrics.RequestsTotal.WithLabelValues(fmt.Sprintf("http_%d", resp.StatusCode)).Inc()
        body, _ := io.ReadAll(resp.Body)
        return nil, fmt.Errorf("OPA returned status %d: %s", resp.StatusCode, string(body))
    }

    // Parse JSON response
    var opaResp OPAPolicyResponse
    if err := json.NewDecoder(resp.Body).Decode(&opaResp); err != nil {
        pf.circuitBreaker.RecordFailure()
        pf.metrics.RequestsTotal.WithLabelValues("parse_error").Inc()
        return nil, fmt.Errorf("failed to parse OPA response: %w", err)
    }

    // Success
    pf.circuitBreaker.RecordSuccess()
    pf.metrics.RequestsTotal.WithLabelValues("success").Inc()
    return &opaResp, nil
}
```

### Error Handling

| Error Type | Circuit Breaker | Retry | Fallback |
|------------|----------------|-------|----------|
| **Timeout** | Record failure | Yes (exponential backoff) | Keep existing rules |
| **HTTP 4xx** | Record failure | No | Log error, skip sync |
| **HTTP 5xx** | Record failure | Yes | Keep existing rules |
| **JSON parse error** | Record failure | No | Log error, skip sync |
| **Circuit breaker open** | N/A | No | Skip request immediately |

---

## Component 2: RuleNormalizer

**Responsibility:** Convert OPA JSON to LoxiLB firewall rule types

### Interface

```go
type RuleNormalizer struct {
    metrics *NormalizerMetrics
}

type FirewallRuleSet struct {
    Rule cmn.FwRuleArg  // LoxiLB firewall rule
    Opts cmn.FwOptArg   // Allow/Drop options
}

func NewRuleNormalizer() *RuleNormalizer
func (rn *RuleNormalizer) Normalize(opaResp *OPAPolicyResponse) (map[string]*FirewallRuleSet, error)
```

### Implementation

```go
func (rn *RuleNormalizer) Normalize(opaResp *OPAPolicyResponse) (map[string]*FirewallRuleSet, error) {
    result := make(map[string]*FirewallRuleSet)

    // Process access rules
    for _, opaRule := range opaResp.Result.L4.FirewallAccessRules {
        if ruleset, err := rn.convertRule(opaRule); err != nil {
            rn.metrics.ValidationErrors.Inc()
            log.Warnf("Skipping invalid rule: %v", err)
        } else {
            key := generateRuleKey(ruleset)
            result[key] = ruleset
        }
    }

    // Process deny rules
    for _, opaRule := range opaResp.Result.L4.DefaultDenyRules {
        if ruleset, err := rn.convertRule(opaRule); err != nil {
            rn.metrics.ValidationErrors.Inc()
            log.Warnf("Skipping invalid rule: %v", err)
        } else {
            key := generateRuleKey(ruleset)
            result[key] = ruleset
        }
    }

    rn.metrics.RulesNormalized.Set(float64(len(result)))
    return result, nil
}

func (rn *RuleNormalizer) convertRule(opaRule OPARule) (*FirewallRuleSet, error) {
    // Validate source IP (CIDR notation)
    if !isValidCIDR(opaRule.SourceIP) {
        return nil, fmt.Errorf("invalid source IP: %s", opaRule.SourceIP)
    }

    // Validate destination IP (CIDR notation)
    if !isValidCIDR(opaRule.DestinationIP) {
        return nil, fmt.Errorf("invalid destination IP: %s", opaRule.DestinationIP)
    }

    // Validate protocol (0=any, 6=TCP, 17=UDP, 132=SCTP)
    if opaRule.Protocol != 0 && opaRule.Protocol != 6 &&
       opaRule.Protocol != 17 && opaRule.Protocol != 132 {
        return nil, fmt.Errorf("invalid protocol: %d", opaRule.Protocol)
    }

    // Validate port ranges
    if err := validatePortRange(opaRule.MinSourcePort, opaRule.MaxSourcePort); err != nil {
        return nil, err
    }
    if err := validatePortRange(opaRule.MinDestinationPort, opaRule.MaxDestinationPort); err != nil {
        return nil, err
    }

    // Validate action
    if opaRule.Action != "allow" && opaRule.Action != "drop" {
        return nil, fmt.Errorf("invalid action: %s", opaRule.Action)
    }

    // Convert to LoxiLB types
    ruleset := &FirewallRuleSet{
        Rule: cmn.FwRuleArg{
            SrcIP:      opaRule.SourceIP,
            DstIP:      opaRule.DestinationIP,
            Proto:      uint8(opaRule.Protocol),
            SrcPortMin: uint16(opaRule.MinSourcePort),
            SrcPortMax: uint16(opaRule.MaxSourcePort),
            DstPortMin: uint16(opaRule.MinDestinationPort),
            DstPortMax: uint16(opaRule.MaxDestinationPort),
            Pref:       uint16(opaRule.Preference),
        },
        Opts: cmn.FwOptArg{
            Allow:  opaRule.Action == "allow",
            Drop:   opaRule.Action == "drop",
            Record: opaRule.Record,
            Mark:   uint32(opaRule.Mark),
        },
    }

    return ruleset, nil
}

func validatePortRange(min, max int) error {
    if min < 0 || min > 65535 {
        return fmt.Errorf("invalid port min: %d", min)
    }
    if max < 0 || max > 65535 {
        return fmt.Errorf("invalid port max: %d", max)
    }
    if min > max {
        return fmt.Errorf("port min > max: %d > %d", min, max)
    }
    return nil
}

func isValidCIDR(cidr string) bool {
    _, _, err := net.ParseCIDR(cidr)
    return err == nil
}
```

### Rule Key Generation

```go
func generateRuleKey(ruleset *FirewallRuleSet) string {
    r := ruleset.Rule
    return fmt.Sprintf("%s|%s|%d|%d-%d|%d-%d|%d",
        r.SrcIP, r.DstIP, r.Proto,
        r.SrcPortMin, r.SrcPortMax,
        r.DstPortMin, r.DstPortMax,
        r.Pref)
}

// Example: "10.0.0.0/8|10.100.1.10|0|0-65535|0-65535|100"
```

---

## Component 3: StateDiffer

**Responsibility:** Calculate minimal rule changes (diff)

### Interface

```go
type StateDiffer struct {
    metrics *DifferMetrics
}

type DiffResult struct {
    ToAdd     map[string]*FirewallRuleSet
    ToDelete  map[string]*FirewallRuleSet
    Unchanged map[string]*FirewallRuleSet
}

func NewStateDiffer() *StateDiffer
func (sd *StateDiffer) CalculateDiff(current, desired map[string]*FirewallRuleSet) *DiffResult
```

### Implementation

```go
func (sd *StateDiffer) CalculateDiff(current, desired map[string]*FirewallRuleSet) *DiffResult {
    diff := &DiffResult{
        ToAdd:     make(map[string]*FirewallRuleSet),
        ToDelete:  make(map[string]*FirewallRuleSet),
        Unchanged: make(map[string]*FirewallRuleSet),
    }

    // Find rules to add (in desired but not in current)
    for key, rule := range desired {
        if _, exists := current[key]; !exists {
            diff.ToAdd[key] = rule
        } else {
            diff.Unchanged[key] = rule
        }
    }

    // Find rules to delete (in current but not in desired)
    for key, rule := range current {
        if _, exists := desired[key]; !exists {
            diff.ToDelete[key] = rule
        }
    }

    // Record metrics
    sd.metrics.RulesToAdd.Set(float64(len(diff.ToAdd)))
    sd.metrics.RulesToDelete.Set(float64(len(diff.ToDelete)))
    sd.metrics.RulesUnchanged.Set(float64(len(diff.Unchanged)))

    return diff
}

func (sd *StateDiffer) IsEmpty(diff *DiffResult) bool {
    return len(diff.ToAdd) == 0 && len(diff.ToDelete) == 0
}
```

---

## Component 4: RuleApplier

**Responsibility:** Execute rule changes as atomic transaction

### Interface

```go
type RuleApplier struct {
    loxilbAPI LoxiLBAPI
    metrics   *ApplierMetrics
}

type LoxiLBAPI interface {
    AddFwRule(ctx context.Context, rule cmn.FwRuleArg, opts cmn.FwOptArg) error
    DeleteFwRule(ctx context.Context, rule cmn.FwRuleArg) error
}

func NewRuleApplier(api LoxiLBAPI) *RuleApplier
func (ra *RuleApplier) Apply(ctx context.Context, diff *DiffResult) error
```

### Implementation

```go
func (ra *RuleApplier) Apply(ctx context.Context, diff *DiffResult) error {
    var errors []error

    // Phase 1: DELETE old rules
    for key, ruleset := range diff.ToDelete {
        if err := ra.loxilbAPI.DeleteFwRule(ctx, ruleset.Rule); err != nil {
            log.Errorf("Failed to delete rule %s: %v", key, err)
            errors = append(errors, fmt.Errorf("delete %s: %w", key, err))
            ra.metrics.RulesDeleteFailed.Inc()
        } else {
            ra.metrics.RulesDeleteSuccess.Inc()
        }
    }

    // Phase 2: ADD new rules
    for key, ruleset := range diff.ToAdd {
        if err := ra.loxilbAPI.AddFwRule(ctx, ruleset.Rule, ruleset.Opts); err != nil {
            log.Errorf("Failed to add rule %s: %v", key, err)
            errors = append(errors, fmt.Errorf("add %s: %w", key, err))
            ra.metrics.RulesAddFailed.Inc()
        } else {
            ra.metrics.RulesAddSuccess.Inc()
        }
    }

    // Phase 3: Return aggregated errors
    if len(errors) > 0 {
        return fmt.Errorf("partial sync failure: %d errors", len(errors))
    }

    return nil
}
```

---

## Component 5: RuleCache

**Responsibility:** Manage in-memory and persistent rule state

### Interface

```go
type RuleCache struct {
    rules     map[string]*FirewallRuleSet
    statePath string
    mu        sync.RWMutex
    metrics   *CacheMetrics
}

func NewRuleCache(statePath string) *RuleCache
func (rc *RuleCache) GetAll() map[string]*FirewallRuleSet
func (rc *RuleCache) Update(rules map[string]*FirewallRuleSet)
func (rc *RuleCache) Load() error
func (rc *RuleCache) Save() error
```

### Implementation

```go
func NewRuleCache(statePath string) *RuleCache {
    return &RuleCache{
        rules:     make(map[string]*FirewallRuleSet),
        statePath: statePath,
        metrics:   &CacheMetrics{},
    }
}

func (rc *RuleCache) GetAll() map[string]*FirewallRuleSet {
    rc.mu.RLock()
    defer rc.mu.RUnlock()

    // Return copy to prevent race conditions
    result := make(map[string]*FirewallRuleSet, len(rc.rules))
    for k, v := range rc.rules {
        result[k] = v
    }

    return result
}

func (rc *RuleCache) Update(rules map[string]*FirewallRuleSet) {
    rc.mu.Lock()
    defer rc.mu.Unlock()

    rc.rules = rules
    rc.metrics.CachedRules.Set(float64(len(rules)))
}

func (rc *RuleCache) Load() error {
    rc.mu.Lock()
    defer rc.mu.Unlock()

    // Read state file
    data, err := os.ReadFile(rc.statePath)
    if err != nil {
        if os.IsNotExist(err) {
            log.Info("State file does not exist, starting with empty cache")
            return nil
        }
        return fmt.Errorf("failed to read state file: %w", err)
    }

    // Parse JSON
    if err := json.Unmarshal(data, &rc.rules); err != nil {
        return fmt.Errorf("failed to parse state file: %w", err)
    }

    log.Infof("Loaded %d rules from state file", len(rc.rules))
    rc.metrics.CachedRules.Set(float64(len(rc.rules)))
    return nil
}

func (rc *RuleCache) Save() error {
    rc.mu.RLock()
    defer rc.mu.RUnlock()

    // Serialize to JSON
    data, err := json.MarshalIndent(rc.rules, "", "  ")
    if err != nil {
        return fmt.Errorf("failed to marshal state: %w", err)
    }

    // Write to temp file first (atomic write)
    tempPath := rc.statePath + ".tmp"
    if err := os.WriteFile(tempPath, data, 0600); err != nil {
        return fmt.Errorf("failed to write temp file: %w", err)
    }

    // Rename temp to final (atomic operation)
    if err := os.Rename(tempPath, rc.statePath); err != nil {
        return fmt.Errorf("failed to rename temp file: %w", err)
    }

    log.Debugf("Saved %d rules to state file", len(rc.rules))
    return nil
}
```

---

## Component 6: CircuitBreaker

**Responsibility:** Protect against OPA unavailability

### Interface

```go
type CircuitBreaker struct {
    state            CircuitState
    config           CircuitBreakerConfig
    failureCount     int64
    successCount     int64
    lastStateChange  time.Time
    mu               sync.RWMutex
}

type CircuitState int

const (
    StateClosed   CircuitState = 0  // Normal operation
    StateHalfOpen CircuitState = 1  // Testing recovery
    StateOpen     CircuitState = 2  // Failing, reject requests
)

type CircuitBreakerConfig struct {
    Enabled          bool
    FailureThreshold int           // 5 consecutive failures → OPEN
    SuccessThreshold int           // 2 consecutive successes → CLOSED
    Timeout          time.Duration // 60s before HALF_OPEN
}

func NewCircuitBreaker(cfg CircuitBreakerConfig) *CircuitBreaker
func (cb *CircuitBreaker) AllowRequest() bool
func (cb *CircuitBreaker) RecordSuccess()
func (cb *CircuitBreaker) RecordFailure()
func (cb *CircuitBreaker) GetState() CircuitState
```

### Implementation

```go
func (cb *CircuitBreaker) AllowRequest() bool {
    if !cb.config.Enabled {
        return true
    }

    cb.mu.Lock()
    defer cb.mu.Unlock()

    switch cb.state {
    case StateClosed:
        return true

    case StateOpen:
        // Check if timeout expired → transition to HALF_OPEN
        if time.Since(cb.lastStateChange) >= cb.config.Timeout {
            cb.state = StateHalfOpen
            cb.lastStateChange = time.Now()
            log.Info("Circuit breaker: OPEN → HALF_OPEN")
            return true
        }
        return false

    case StateHalfOpen:
        return true

    default:
        return false
    }
}

func (cb *CircuitBreaker) RecordSuccess() {
    if !cb.config.Enabled {
        return
    }

    cb.mu.Lock()
    defer cb.mu.Unlock()

    cb.successCount++
    cb.failureCount = 0  // Reset failure count

    switch cb.state {
    case StateHalfOpen:
        if cb.successCount >= int64(cb.config.SuccessThreshold) {
            cb.state = StateClosed
            cb.successCount = 0
            cb.lastStateChange = time.Now()
            log.Info("Circuit breaker: HALF_OPEN → CLOSED")
        }

    case StateClosed:
        // Already closed, nothing to do
    }
}

func (cb *CircuitBreaker) RecordFailure() {
    if !cb.config.Enabled {
        return
    }

    cb.mu.Lock()
    defer cb.mu.Unlock()

    cb.failureCount++
    cb.successCount = 0  // Reset success count

    switch cb.state {
    case StateClosed:
        if cb.failureCount >= int64(cb.config.FailureThreshold) {
            cb.state = StateOpen
            cb.lastStateChange = time.Now()
            log.Warn("Circuit breaker: CLOSED → OPEN")
        }

    case StateHalfOpen:
        // Any failure in HALF_OPEN → back to OPEN
        cb.state = StateOpen
        cb.lastStateChange = time.Now()
        log.Warn("Circuit breaker: HALF_OPEN → OPEN")
    }
}
```

---

## Component 7: Watcher Orchestrator

**Responsibility:** Coordinate all components and manage lifecycle

### Interface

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

type Config struct {
    OPAURL         string
    OPAPolicyPath  string
    OPATimeout     time.Duration
    PollInterval   time.Duration
    InitialDelay   time.Duration
    StatePath      string
    PersistState   bool
    CircuitBreaker CircuitBreakerConfig
}

func New(cfg Config, loxilbAPI LoxiLBAPI) (*Watcher, error)
func (w *Watcher) Start(ctx context.Context) error
func (w *Watcher) Stop()
func (w *Watcher) syncOnce(ctx context.Context) error
```

### Implementation

```go
func New(cfg Config, loxilbAPI LoxiLBAPI) (*Watcher, error) {
    cb := NewCircuitBreaker(cfg.CircuitBreaker)
    cache := NewRuleCache(cfg.StatePath)

    // Load persisted state on startup
    if cfg.PersistState {
        if err := cache.Load(); err != nil {
            log.Warnf("Failed to load state: %v", err)
        }
    }

    return &Watcher{
        config:     cfg,
        fetcher:    NewPolicyFetcher(FetcherConfig{OPAURL: cfg.OPAURL, PolicyPath: cfg.OPAPolicyPath, Timeout: cfg.OPATimeout}, cb),
        normalizer: NewRuleNormalizer(),
        differ:     NewStateDiffer(),
        applier:    NewRuleApplier(loxilbAPI),
        cache:      cache,
        metrics:    NewMetrics(),
        stopCh:     make(chan struct{}),
    }, nil
}

func (w *Watcher) Start(ctx context.Context) error {
    if !w.running.CompareAndSwap(false, true) {
        return fmt.Errorf("watcher already running")
    }

    log.Info("[OPA-Watcher] Starting policy watcher")

    // Initial delay before first sync
    time.Sleep(w.config.InitialDelay)

    // First sync
    if err := w.syncOnce(ctx); err != nil {
        log.Errorf("[OPA-Watcher] Initial sync failed: %v", err)
    }

    // Periodic sync
    ticker := time.NewTicker(w.config.PollInterval)
    defer ticker.Stop()

    for {
        select {
        case <-ticker.C:
            if err := w.syncOnce(ctx); err != nil {
                log.Errorf("[OPA-Watcher] Sync failed: %v", err)
            }

        case <-ctx.Done():
            log.Info("[OPA-Watcher] Context cancelled, stopping")
            return nil

        case <-w.stopCh:
            log.Info("[OPA-Watcher] Stop requested")
            return nil
        }
    }
}

func (w *Watcher) syncOnce(ctx context.Context) error {
    start := time.Now()
    log.Debug("[OPA-Watcher] Starting sync cycle")

    // Step 1: Fetch policies from OPA
    opaResp, err := w.fetcher.Fetch(ctx)
    if err != nil {
        w.metrics.SyncsTotal.WithLabelValues("failure").Inc()
        return fmt.Errorf("fetch failed: %w", err)
    }

    // Step 2: Normalize rules
    desired, err := w.normalizer.Normalize(opaResp)
    if err != nil {
        w.metrics.SyncsTotal.WithLabelValues("failure").Inc()
        return fmt.Errorf("normalize failed: %w", err)
    }

    // Step 3: Calculate diff
    current := w.cache.GetAll()
    diff := w.differ.CalculateDiff(current, desired)

    // Skip apply if no changes
    if w.differ.IsEmpty(diff) {
        log.Debug("[OPA-Watcher] No rule changes, skipping apply")
        w.metrics.SyncsTotal.WithLabelValues("no_change").Inc()
        return nil
    }

    // Step 4: Apply changes
    if err := w.applier.Apply(ctx, diff); err != nil {
        w.metrics.SyncsTotal.WithLabelValues("partial").Inc()
        return fmt.Errorf("apply failed: %w", err)
    }

    // Step 5: Update cache
    w.cache.Update(desired)

    // Step 6: Persist state (if enabled)
    if w.config.PersistState {
        if err := w.cache.Save(); err != nil {
            log.Warnf("[OPA-Watcher] Failed to persist state: %v", err)
        }
    }

    // Success
    duration := time.Since(start)
    w.metrics.SyncDuration.Observe(duration.Seconds())
    w.metrics.SyncsTotal.WithLabelValues("success").Inc()
    log.Infof("[OPA-Watcher] ✓ Sync complete: +%d -%d rules (%v)",
        len(diff.ToAdd), len(diff.ToDelete), duration)

    return nil
}

func (w *Watcher) Stop() {
    if w.running.CompareAndSwap(true, false) {
        close(w.stopCh)
    }
}
```

---

**Last Updated:** 2026-01-13
**Next Review:** 2026-04-13
