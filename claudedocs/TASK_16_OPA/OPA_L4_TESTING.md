# OPA L4 Policy Watcher - Testing Strategy

**Document:** OPA_L4_TESTING.md
**Version:** 2.0
**Date:** 2026-01-13
**Audience:** QA Engineers, Test Engineers, Developers

---

## Table of Contents

1. [Testing Overview](#testing-overview)
2. [Unit Testing](#unit-testing)
3. [Integration Testing](#integration-testing)
4. [Performance Testing](#performance-testing)
5. [End-to-End Testing](#end-to-end-testing)
6. [Test Automation](#test-automation)

---

## Testing Overview

### Testing Pyramid

```
                    ┌─────────────┐
                    │     E2E     │  10% (Slow, Expensive)
                    │   Testing   │
                ┌───┴─────────────┴───┐
                │   Integration       │  30% (Medium Speed)
                │     Testing         │
            ┌───┴─────────────────────┴───┐
            │       Unit Testing          │  60% (Fast, Cheap)
            └─────────────────────────────┘
```

### Testing Objectives

**Functional Correctness:**
- Policy fetcher correctly queries OPA
- Rule normalizer validates and converts rules
- State differ calculates correct diffs
- Rule applier executes transactions atomically
- Rule cache persists and loads state correctly
- Circuit breaker state transitions work

**Performance Validation:**
- Sync cycle latency < 1 second (100 rules)
- CPU usage < 50 millicores (idle)
- Memory usage < 200 MB
- No memory leaks under sustained load

**Operational Reliability:**
- Graceful degradation on OPA failures
- State persistence survives restarts
- Circuit breaker prevents cascade failures
- Metrics accurately reflect activity

---

## Unit Testing

### Component 1: PolicyFetcher Tests

**Test File:** `pkg/opawatcher/fetcher_test.go`

#### Test Case 1.1: Successful OPA Query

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
                            "sourceIP":           "10.0.0.0/8",
                            "destinationIP":      "10.100.1.10",
                            "protocol":           0,
                            "minSourcePort":      0,
                            "maxSourcePort":      65535,
                            "minDestinationPort": 0,
                            "maxDestinationPort": 65535,
                            "action":             "allow",
                            "preference":         100,
                        },
                    },
                },
            },
        })
    }))
    defer mockOPA.Close()

    // Create fetcher
    cb := NewCircuitBreaker(CircuitBreakerConfig{Enabled: false})
    fetcher := NewPolicyFetcher(FetcherConfig{
        OPAURL:     mockOPA.URL,
        PolicyPath: "loxilb/l4",
        Timeout:    5 * time.Second,
    }, cb)

    // Execute
    resp, err := fetcher.Fetch(context.Background())

    // Assert
    assert.NoError(t, err)
    assert.NotNil(t, resp)
    assert.Len(t, resp.Result.L4.FirewallAccessRules, 1)
    assert.Equal(t, "10.0.0.0/8", resp.Result.L4.FirewallAccessRules[0].SourceIP)
}
```

#### Test Case 1.2: OPA Timeout

```go
func TestPolicyFetcher_Fetch_Timeout(t *testing.T) {
    // Setup mock OPA server with delay
    mockOPA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        time.Sleep(10 * time.Second)  // Exceed timeout
        w.WriteHeader(http.StatusOK)
    }))
    defer mockOPA.Close()

    // Create fetcher with short timeout
    cb := NewCircuitBreaker(CircuitBreakerConfig{Enabled: true})
    fetcher := NewPolicyFetcher(FetcherConfig{
        OPAURL:     mockOPA.URL,
        PolicyPath: "loxilb/l4",
        Timeout:    1 * time.Second,
    }, cb)

    // Execute
    _, err := fetcher.Fetch(context.Background())

    // Assert
    assert.Error(t, err)
    assert.Contains(t, err.Error(), "timeout")
}
```

---

### Component 2: RuleNormalizer Tests

**Test File:** `pkg/opawatcher/normalizer_test.go`

#### Test Case 2.1: Valid Rule Conversion

```go
func TestRuleNormalizer_Normalize_ValidRules(t *testing.T) {
    normalizer := NewRuleNormalizer()

    opaResp := &OPAPolicyResponse{
        Result: struct {
            L4 struct {
                FirewallAccessRules []OPARule `json:"firewall_access_rules"`
                DefaultDenyRules    []OPARule `json:"default_deny_rules"`
            } `json:"l4"`
        }{
            L4: struct {
                FirewallAccessRules []OPARule `json:"firewall_access_rules"`
                DefaultDenyRules    []OPARule `json:"default_deny_rules"`
            }{
                FirewallAccessRules: []OPARule{
                    {
                        SourceIP:           "10.0.0.0/8",
                        DestinationIP:      "10.100.1.10/32",
                        Protocol:           6,  // TCP
                        MinSourcePort:      0,
                        MaxSourcePort:      65535,
                        MinDestinationPort: 80,
                        MaxDestinationPort: 80,
                        Action:             "allow",
                        Preference:         100,
                    },
                },
            },
        },
    }

    // Execute
    rules, err := normalizer.Normalize(opaResp)

    // Assert
    assert.NoError(t, err)
    assert.Len(t, rules, 1)

    for _, rule := range rules {
        assert.Equal(t, "10.0.0.0/8", rule.Rule.SrcIP)
        assert.Equal(t, uint8(6), rule.Rule.Proto)
        assert.True(t, rule.Opts.Allow)
        assert.False(t, rule.Opts.Drop)
    }
}
```

#### Test Case 2.2: Invalid CIDR Rejection

```go
func TestRuleNormalizer_Normalize_InvalidCIDR(t *testing.T) {
    normalizer := NewRuleNormalizer()

    opaResp := &OPAPolicyResponse{
        Result: struct {
            L4 struct {
                FirewallAccessRules []OPARule `json:"firewall_access_rules"`
                DefaultDenyRules    []OPARule `json:"default_deny_rules"`
            } `json:"l4"`
        }{
            L4: struct {
                FirewallAccessRules []OPARule `json:"firewall_access_rules"`
                DefaultDenyRules    []OPARule `json:"default_deny_rules"`
            }{
                FirewallAccessRules: []OPARule{
                    {
                        SourceIP:      "10.0.0.0/99",  // Invalid CIDR
                        DestinationIP: "10.100.1.10",
                        Protocol:      0,
                        Action:        "allow",
                        Preference:    100,
                    },
                },
            },
        },
    }

    // Execute
    rules, err := normalizer.Normalize(opaResp)

    // Assert
    assert.NoError(t, err)  // Normalizer logs warning but continues
    assert.Len(t, rules, 0)  // Invalid rule skipped
}
```

---

### Component 3: StateDiffer Tests

**Test File:** `pkg/opawatcher/differ_test.go`

#### Test Case 3.1: Diff Calculation

```go
func TestStateDiffer_CalculateDiff(t *testing.T) {
    differ := NewStateDiffer()

    // Setup current and desired rules
    current := map[string]*FirewallRuleSet{
        "rule1": {Rule: cmn.FwRuleArg{SrcIP: "10.0.0.0/8"}},
        "rule2": {Rule: cmn.FwRuleArg{SrcIP: "192.168.0.0/16"}},
    }

    desired := map[string]*FirewallRuleSet{
        "rule2": {Rule: cmn.FwRuleArg{SrcIP: "192.168.0.0/16"}},
        "rule3": {Rule: cmn.FwRuleArg{SrcIP: "172.16.0.0/12"}},
    }

    // Execute
    diff := differ.CalculateDiff(current, desired)

    // Assert
    assert.Len(t, diff.ToAdd, 1)      // rule3
    assert.Len(t, diff.ToDelete, 1)   // rule1
    assert.Len(t, diff.Unchanged, 1)  // rule2

    _, hasRule3 := diff.ToAdd["rule3"]
    assert.True(t, hasRule3)

    _, hasRule1 := diff.ToDelete["rule1"]
    assert.True(t, hasRule1)
}
```

---

### Component 4: CircuitBreaker Tests

**Test File:** `pkg/opawatcher/circuitbreaker_test.go`

#### Test Case 4.1: State Transitions

```go
func TestCircuitBreaker_StateTransitions(t *testing.T) {
    cb := NewCircuitBreaker(CircuitBreakerConfig{
        Enabled:          true,
        FailureThreshold: 3,
        SuccessThreshold: 2,
        Timeout:          1 * time.Second,
    })

    // Initial state: CLOSED
    assert.Equal(t, StateClosed, cb.GetState())
    assert.True(t, cb.AllowRequest())

    // Record 3 failures → OPEN
    cb.RecordFailure()
    cb.RecordFailure()
    cb.RecordFailure()

    assert.Equal(t, StateOpen, cb.GetState())
    assert.False(t, cb.AllowRequest())

    // Wait for timeout → HALF_OPEN
    time.Sleep(1100 * time.Millisecond)
    assert.True(t, cb.AllowRequest())
    assert.Equal(t, StateHalfOpen, cb.GetState())

    // Record 2 successes → CLOSED
    cb.RecordSuccess()
    cb.RecordSuccess()

    assert.Equal(t, StateClosed, cb.GetState())
    assert.True(t, cb.AllowRequest())
}
```

---

## Integration Testing

### Test Environment Setup

**Docker Compose for Integration Tests** (`test/docker-compose.opa.yml`):

```yaml
version: '3.8'

services:
  opa:
    image: openpolicyagent/opa:latest-rootless
    ports:
      - "8181:8181"
    volumes:
      - ./test-policies:/policies:ro
    command:
      - "run"
      - "--server"
      - "--addr=0.0.0.0:8181"
      - "/policies"
    healthcheck:
      test: ["CMD", "curl", "-f", "http://localhost:8181/health"]
      interval: 5s
      timeout: 3s
      retries: 3

  loxilb:
    build:
      context: ..
      dockerfile: Dockerfile
    depends_on:
      opa:
        condition: service_healthy
    environment:
      - OPA_PASSIVE_MODE=true
      - OPA_URL=http://opa:8181
      - OPA_POLICY_PATH=loxilb/l4
      - OPA_TIMEOUT=5s
      - OPA_POLL_INTERVAL=10s
      - OPA_INITIAL_DELAY=5s
    ports:
      - "11111:11111"
    privileged: true
```

### Integration Test Cases

#### Test Case 5.1: End-to-End Sync Workflow

**Test File:** `pkg/opawatcher/integration_test.go`

```go
// +build integration

func TestIntegration_EndToEndSync(t *testing.T) {
    // Setup
    ctx := context.Background()

    // Start mock OPA server
    mockOPA := startMockOPAServer(t)
    defer mockOPA.Close()

    // Create watcher
    cfg := Config{
        OPAURL:        mockOPA.URL,
        OPAPolicyPath: "loxilb/l4",
        OPATimeout:    5 * time.Second,
        PollInterval:  10 * time.Second,
        InitialDelay:  1 * time.Second,
        StatePath:     "/tmp/opa_state_test.json",
        PersistState:  true,
    }

    mockAPI := &MockLoxiLBAPI{
        rules: make(map[string]*FirewallRuleSet),
    }

    watcher, err := New(cfg, mockAPI)
    require.NoError(t, err)

    // Execute sync once
    err = watcher.syncOnce(ctx)
    require.NoError(t, err)

    // Verify rules deployed
    assert.Len(t, mockAPI.rules, 2)  // 1 allow + 1 deny
}
```

---

## Performance Testing

### Performance Test Scenarios

#### Test Case 6.1: Sync Latency Benchmark

**Test File:** `pkg/opawatcher/performance_test.go`

```go
func BenchmarkWatcher_SyncCycle(b *testing.B) {
    // Setup
    mockOPA := setupBenchmarkOPA(b)
    defer mockOPA.Close()

    mockAPI := &MockLoxiLBAPI{rules: make(map[string]*FirewallRuleSet)}
    watcher := setupBenchmarkWatcher(b, mockOPA.URL, mockAPI)

    ctx := context.Background()

    // Benchmark
    b.ResetTimer()
    for i := 0; i < b.N; i++ {
        watcher.syncOnce(ctx)
    }
}

// Expected results:
// BenchmarkWatcher_SyncCycle-8    100    15.2 ms/op
```

#### Test Case 6.2: Memory Leak Detection

```go
func TestWatcher_NoMemoryLeak(t *testing.T) {
    // Setup
    watcher := setupTestWatcher(t)
    ctx := context.Background()

    // Measure initial memory
    var m1 runtime.MemStats
    runtime.ReadMemStats(&m1)

    // Run 1000 sync cycles
    for i := 0; i < 1000; i++ {
        watcher.syncOnce(ctx)
    }

    // Force GC
    runtime.GC()
    time.Sleep(100 * time.Millisecond)

    // Measure final memory
    var m2 runtime.MemStats
    runtime.ReadMemStats(&m2)

    // Assert memory growth < 10%
    growth := float64(m2.Alloc-m1.Alloc) / float64(m1.Alloc) * 100
    assert.Less(t, growth, 10.0, "Memory leak detected: %v%% growth", growth)
}
```

---

## End-to-End Testing

### E2E Test Scenarios

#### Test Case 7.1: Kubernetes Deployment Test

**Test Script:** `test/e2e/test-opa-watcher.sh`

```bash
#!/bin/bash
set -e

echo "Starting OPA Watcher E2E test..."

# 1. Deploy test environment
kubectl apply -f test/k8s/namespace.yaml
kubectl apply -f test/k8s/opa-deployment.yaml
kubectl apply -f test/k8s/loxilb-daemonset.yaml

# 2. Wait for pods ready
kubectl wait --for=condition=Ready pod -l app=opa -n loxilb-system --timeout=60s
kubectl wait --for=condition=Ready pod -l app=loxilb -n kube-system --timeout=60s

# 3. Wait for initial sync (30s + buffer)
sleep 40

# 4. Verify watcher health
HEALTH=$(kubectl exec -n kube-system loxilb-xxx -- \
  curl -s http://localhost:11111/health/opa-watcher | jq -r '.healthy')

if [ "$HEALTH" != "true" ]; then
    echo "FAIL: Watcher unhealthy"
    exit 1
fi

# 5. Verify rules deployed
RULE_COUNT=$(kubectl exec -n kube-system loxilb-xxx -- \
  loxicmd get firewall | grep -c "10.0.0.0/8" || true)

if [ "$RULE_COUNT" -lt "1" ]; then
    echo "FAIL: Expected rules not deployed"
    exit 1
fi

echo "PASS: All E2E tests passed"
```

---

## Test Automation

### CI/CD Integration

**GitHub Actions Workflow** (`.github/workflows/opa-watcher-tests.yml`):

```yaml
name: OPA Watcher Tests

on:
  push:
    branches: [ main, develop ]
  pull_request:
    branches: [ main ]

jobs:
  unit-tests:
    runs-on: ubuntu-22.04
    steps:
    - uses: actions/checkout@v3

    - name: Setup Go
      uses: actions/setup-go@v4
      with:
        go-version: '1.23'

    - name: Run unit tests
      run: |
        go test -v -race -coverprofile=coverage.out ./pkg/opawatcher/...

    - name: Upload coverage
      uses: codecov/codecov-action@v3
      with:
        files: ./coverage.out

  integration-tests:
    runs-on: ubuntu-22.04
    steps:
    - uses: actions/checkout@v3

    - name: Start test environment
      run: |
        docker-compose -f test/docker-compose.opa.yml up -d
        sleep 10

    - name: Run integration tests
      run: |
        go test -v -tags integration ./pkg/opawatcher/...

    - name: Collect logs
      if: failure()
      run: |
        docker-compose -f test/docker-compose.opa.yml logs > integration-logs.txt

    - name: Upload logs
      if: failure()
      uses: actions/upload-artifact@v3
      with:
        name: integration-logs
        path: integration-logs.txt

  e2e-tests:
    runs-on: ubuntu-22.04
    steps:
    - uses: actions/checkout@v3

    - name: Setup K3s
      run: |
        curl -sfL https://get.k3s.io | sh -
        mkdir -p ~/.kube
        sudo cp /etc/rancher/k3s/k3s.yaml ~/.kube/config
        sudo chown $USER ~/.kube/config

    - name: Run E2E tests
      run: |
        bash test/e2e/test-opa-watcher.sh
```

---

### Test Execution

**Running All Tests:**
```bash
# Unit tests
make test-opa

# Integration tests
make test-integration-opa

# E2E tests
make test-e2e-opa

# All tests
make test-all-opa
```

**Test Coverage:**
```bash
# Generate coverage report
go test -coverprofile=coverage.out ./pkg/opawatcher/...

# View coverage in browser
go tool cover -html=coverage.out
```

**Target Coverage Goals:**
- Unit test coverage: > 80%
- Integration test coverage: > 70%
- Critical path coverage: 100%

---

**Last Updated:** 2026-01-13
**Next Review:** 2026-04-13
