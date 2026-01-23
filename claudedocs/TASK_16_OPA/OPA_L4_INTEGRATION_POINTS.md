# OPA L4 Policy Watcher - Integration Points

**Document:** OPA_L4_INTEGRATION_POINTS.md
**Version:** 2.0
**Date:** 2026-01-13
**Audience:** Engineers, Implementation Team

---

## Table of Contents

1. [Integration Overview](#integration-overview)
2. [Code Modifications](#code-modifications)
3. [Build System Changes](#build-system-changes)
4. [Configuration Management](#configuration-management)
5. [Implementation Steps](#implementation-steps)

---

## Integration Overview

The OPA Policy Watcher integrates with LoxiLB through minimal code changes:

**Files Modified:**
- `pkg/loxinet/dpebpf_linux.go` - Add watcher initialization
- `pkg/loxinet/rules.go` - Expose firewall API for watcher
- `go.mod` - Add OPA dependencies

**Files Created:**
- `pkg/opawatcher/watcher.go` - Main watcher orchestrator
- `pkg/opawatcher/fetcher.go` - Policy fetcher component
- `pkg/opawatcher/normalizer.go` - Rule normalizer component
- `pkg/opawatcher/differ.go` - State differ component
- `pkg/opawatcher/applier.go` - Rule applier component
- `pkg/opawatcher/cache.go` - Rule cache component
- `pkg/opawatcher/circuitbreaker.go` - Circuit breaker component
- `pkg/opawatcher/metrics.go` - Prometheus metrics

**Integration Points:**
1. **Initialization:** Start watcher during LoxiLB startup
2. **API Integration:** Use existing LoxiLB firewall API
3. **Metrics:** Export metrics via existing Prometheus endpoint
4. **Logging:** Use existing logrus logger

---

## Code Modifications

### Modification 1: Main Entry Point (`loxilb.go`)

**File:** `loxilb.go` (main package)

**Location:** Main function, after LoxiLB initialization

**Add:**
```go
package main

import (
    // ... existing imports ...
    "github.com/loxilb-io/loxilb/pkg/opawatcher"
)

func main() {
    // ... existing LoxiLB initialization ...

    // Initialize OPA Policy Watcher (if enabled)
    if opaPassiveMode := os.Getenv("OPA_PASSIVE_MODE"); opaPassiveMode == "true" {
        log.Info("[OPA-Watcher] Passive mode enabled, starting watcher")

        watcherCfg := opawatcher.Config{
            OPAURL:        getEnvOrDefault("OPA_URL", "http://opa:8181"),
            OPAPolicyPath: getEnvOrDefault("OPA_POLICY_PATH", "loxilb/l4"),
            OPATimeout:    parseDuration(getEnvOrDefault("OPA_TIMEOUT", "5s")),
            PollInterval:  parseDuration(getEnvOrDefault("OPA_POLL_INTERVAL", "30s")),
            InitialDelay:  parseDuration(getEnvOrDefault("OPA_INITIAL_DELAY", "10s")),
            StatePath:     getEnvOrDefault("OPA_STATE_PATH", "/var/lib/loxilb/opa_state.json"),
            PersistState:  getEnvOrDefault("OPA_PERSIST_STATE", "true") == "true",
            CircuitBreaker: opawatcher.CircuitBreakerConfig{
                Enabled:          getEnvOrDefault("OPA_CIRCUIT_BREAKER_ENABLED", "true") == "true",
                FailureThreshold: parseInt(getEnvOrDefault("OPA_CIRCUIT_BREAKER_FAILURE_THRESHOLD", "5")),
                SuccessThreshold: parseInt(getEnvOrDefault("OPA_CIRCUIT_BREAKER_SUCCESS_THRESHOLD", "2")),
                Timeout:          parseDuration(getEnvOrDefault("OPA_CIRCUIT_BREAKER_TIMEOUT", "60s")),
            },
        }

        // Create watcher with LoxiLB API
        loxilbAPI := &loxinet.FirewallAPI{}  // Implement LoxiLBAPI interface
        watcher, err := opawatcher.New(watcherCfg, loxilbAPI)
        if err != nil {
            log.Fatalf("[OPA-Watcher] Failed to create watcher: %v", err)
        }

        // Start watcher in background
        go func() {
            if err := watcher.Start(context.Background()); err != nil {
                log.Errorf("[OPA-Watcher] Watcher stopped with error: %v", err)
            }
        }()

        log.Info("[OPA-Watcher] Started successfully")
    }

    // ... rest of main function ...
}

// Helper functions
func getEnvOrDefault(key, defaultValue string) string {
    if value := os.Getenv(key); value != "" {
        return value
    }
    return defaultValue
}

func parseDuration(s string) time.Duration {
    d, err := time.ParseDuration(s)
    if err != nil {
        log.Warnf("Invalid duration %s, using default", s)
        return 30 * time.Second
    }
    return d
}

func parseInt(s string) int {
    i, err := strconv.Atoi(s)
    if err != nil {
        log.Warnf("Invalid integer %s, using default", s)
        return 5
    }
    return i
}
```

---

### Modification 2: Firewall API Wrapper (`pkg/loxinet/rules.go`)

**File:** `pkg/loxinet/rules.go`

**Add:** API wrapper for OPA watcher

```go
package loxinet

import (
    "context"
    cmn "github.com/loxilb-io/loxilb/common"
)

// FirewallAPI implements opawatcher.LoxiLBAPI interface
type FirewallAPI struct{}

func (api *FirewallAPI) AddFwRule(ctx context.Context, rule cmn.FwRuleArg, opts cmn.FwOptArg) error {
    // Call existing LoxiLB firewall rule add function
    return ApiHookAddFwRule(rule, opts)
}

func (api *FirewallAPI) DeleteFwRule(ctx context.Context, rule cmn.FwRuleArg) error {
    // Call existing LoxiLB firewall rule delete function
    return ApiHookDeleteFwRule(rule)
}

func (api *FirewallAPI) GetFwRules() ([]cmn.FwRule, error) {
    // Call existing LoxiLB firewall rule get function
    return ApiHookGetFwRules()
}
```

**Existing Functions (Reference):**
```go
// These functions already exist in pkg/loxinet/rules.go
func ApiHookAddFwRule(rule cmn.FwRuleArg, opts cmn.FwOptArg) error
func ApiHookDeleteFwRule(rule cmn.FwRuleArg) error
func ApiHookGetFwRules() ([]cmn.FwRule, error)
```

---

### Modification 3: Health Check Endpoint (`api/restapi/handler/firewall.go`)

**File:** `api/restapi/handler/firewall.go`

**Add:** OPA watcher health and metrics endpoints

```go
package handler

import (
    "net/http"
    "github.com/go-chi/chi/v5"
)

// Add to router initialization
func SetupOPAWatcherRoutes(r chi.Router, watcher *opawatcher.Watcher) {
    r.Get("/health/opa-watcher", getOPAWatcherHealth(watcher))
    r.Get("/metrics/opa-watcher", getOPAWatcherMetrics(watcher))
    r.Post("/config/opa/watcher/flush-cache", flushOPAWatcherCache(watcher))
}

func getOPAWatcherHealth(watcher *opawatcher.Watcher) http.HandlerFunc {
    return func(w http.ResponseWriter, r *http.Request) {
        health := watcher.GetHealth()

        if health.Healthy {
            w.WriteHeader(http.StatusOK)
        } else {
            w.WriteHeader(http.StatusServiceUnavailable)
        }

        json.NewEncoder(w).Encode(health)
    }
}

func getOPAWatcherMetrics(watcher *opawatcher.Watcher) http.HandlerFunc {
    return func(w http.ResponseWriter, r *http.Request) {
        metrics := watcher.GetMetrics()
        w.WriteHeader(http.StatusOK)
        json.NewEncoder(w).Encode(metrics)
    }
}

func flushOPAWatcherCache(watcher *opawatcher.Watcher) http.HandlerFunc {
    return func(w http.ResponseWriter, r *http.Request) {
        if err := watcher.FlushCache(); err != nil {
            w.WriteHeader(http.StatusInternalServerError)
            json.NewEncoder(w).Encode(map[string]string{
                "error": err.Error(),
            })
            return
        }

        w.WriteHeader(http.StatusOK)
        json.NewEncoder(w).Encode(map[string]string{
            "status": "cache flushed successfully",
        })
    }
}
```

---

## Build System Changes

### Go Module Dependencies (`go.mod`)

**File:** `go.mod`

**Add:**
```go
module github.com/loxilb-io/loxilb

go 1.23

require (
    // ... existing dependencies ...

    // OPA Policy Watcher dependencies
    github.com/prometheus/client_golang v1.17.0  // Metrics
    github.com/sirupsen/logrus v1.9.3            // Logging (already included)
)
```

---

### Makefile Targets

**File:** `Makefile`

**Add:** OPA watcher build targets

```makefile
# Existing targets
.PHONY: build test lint

# Add OPA watcher specific targets
.PHONY: build-with-opa test-opa lint-opa

build-with-opa: export OPA_ENABLED=1
build-with-opa:
	@echo "Building LoxiLB with OPA Policy Watcher..."
	go build -tags opa -o loxilb .

test-opa:
	@echo "Running OPA Policy Watcher tests..."
	go test -v ./pkg/opawatcher/...

lint-opa:
	@echo "Linting OPA Policy Watcher code..."
	golangci-lint run ./pkg/opawatcher/...

# Integration test
test-integration-opa:
	@echo "Running OPA integration tests..."
	go test -v -tags integration ./pkg/opawatcher/...
```

---

## Configuration Management

### Environment Variables

| Variable | Default | Description | Example |
|----------|---------|-------------|---------|
| `OPA_PASSIVE_MODE` | `false` | Enable policy watcher | `true` |
| `OPA_URL` | - | OPA server URL | `http://opa:8181` |
| `OPA_POLICY_PATH` | `loxilb/l4` | OPA data path | `loxilb/l4` |
| `OPA_TIMEOUT` | `5s` | OPA request timeout | `5s` |
| `OPA_POLL_INTERVAL` | `30s` | Sync interval | `30s` |
| `OPA_INITIAL_DELAY` | `10s` | Initial delay | `10s` |
| `OPA_STATE_PATH` | `/var/lib/loxilb/opa_state.json` | State file path | `/var/lib/loxilb/opa_state.json` |
| `OPA_PERSIST_STATE` | `true` | Enable persistence | `true` |
| `OPA_CIRCUIT_BREAKER_ENABLED` | `true` | Enable circuit breaker | `true` |
| `OPA_CIRCUIT_BREAKER_FAILURE_THRESHOLD` | `5` | Failures → OPEN | `5` |
| `OPA_CIRCUIT_BREAKER_SUCCESS_THRESHOLD` | `2` | Successes → CLOSED | `2` |
| `OPA_CIRCUIT_BREAKER_TIMEOUT` | `60s` | OPEN → HALF_OPEN timeout | `60s` |

### Configuration File (Optional)

**File:** `/etc/loxilb/opa-watcher.yaml`

```yaml
opa:
  passive_mode: true
  url: http://opa.loxilb-system.svc.cluster.local:8181
  policy_path: loxilb/l4
  timeout: 5s
  poll_interval: 30s
  initial_delay: 10s

state:
  path: /var/lib/loxilb/opa_state.json
  persist: true

circuit_breaker:
  enabled: true
  failure_threshold: 5
  success_threshold: 2
  timeout: 60s

logging:
  level: info  # debug, info, warn, error
  format: json  # json, text
```

---

## Implementation Steps

### Step 1: Create Package Structure

```bash
# Create opawatcher package directory
mkdir -p pkg/opawatcher

# Create component files
touch pkg/opawatcher/watcher.go
touch pkg/opawatcher/fetcher.go
touch pkg/opawatcher/normalizer.go
touch pkg/opawatcher/differ.go
touch pkg/opawatcher/applier.go
touch pkg/opawatcher/cache.go
touch pkg/opawatcher/circuitbreaker.go
touch pkg/opawatcher/metrics.go
touch pkg/opawatcher/types.go

# Create test files
touch pkg/opawatcher/watcher_test.go
touch pkg/opawatcher/fetcher_test.go
touch pkg/opawatcher/normalizer_test.go
touch pkg/opawatcher/differ_test.go
touch pkg/opawatcher/applier_test.go
touch pkg/opawatcher/cache_test.go
touch pkg/opawatcher/circuitbreaker_test.go
```

---

### Step 2: Implement Components

**Implementation Order:**
1. **types.go** - Define all types and interfaces first
2. **circuitbreaker.go** - Implement circuit breaker (no dependencies)
3. **fetcher.go** - Implement policy fetcher (depends on circuit breaker)
4. **normalizer.go** - Implement rule normalizer (no dependencies)
5. **differ.go** - Implement state differ (no dependencies)
6. **applier.go** - Implement rule applier (depends on LoxiLB API)
7. **cache.go** - Implement rule cache (no dependencies)
8. **metrics.go** - Implement Prometheus metrics
9. **watcher.go** - Implement main orchestrator (depends on all components)

---

### Step 3: Integration with LoxiLB Main

**File:** `loxilb.go`

**Steps:**
1. Import `pkg/opawatcher` package
2. Check `OPA_PASSIVE_MODE` environment variable
3. Create watcher configuration from environment variables
4. Create `FirewallAPI` wrapper
5. Initialize watcher with configuration
6. Start watcher in goroutine
7. Add graceful shutdown handling

---

### Step 4: Add REST API Endpoints

**File:** `api/restapi/handler/firewall.go`

**Steps:**
1. Add health check endpoint: `GET /health/opa-watcher`
2. Add metrics endpoint: `GET /metrics/opa-watcher`
3. Add cache flush endpoint: `POST /config/opa/watcher/flush-cache`
4. Update router configuration to include new routes

---

### Step 5: Update Build System

**Files Modified:**
- `go.mod` - Add dependencies
- `Makefile` - Add build targets
- `Dockerfile` - Add OPA watcher build tags

**Dockerfile Changes:**
```dockerfile
# Build stage
FROM golang:1.23-alpine AS builder

WORKDIR /app
COPY . .

# Build with OPA watcher enabled
RUN go build -tags opa -o loxilb .

# Runtime stage
FROM alpine:latest

COPY --from=builder /app/loxilb /usr/local/bin/loxilb

# Create state directory
RUN mkdir -p /var/lib/loxilb

ENTRYPOINT ["/usr/local/bin/loxilb"]
```

---

### Step 6: Testing

**Unit Tests:**
```bash
# Test individual components
go test -v ./pkg/opawatcher/fetcher_test.go
go test -v ./pkg/opawatcher/normalizer_test.go
go test -v ./pkg/opawatcher/differ_test.go
go test -v ./pkg/opawatcher/applier_test.go
go test -v ./pkg/opawatcher/cache_test.go
go test -v ./pkg/opawatcher/circuitbreaker_test.go

# Test all components
go test -v ./pkg/opawatcher/...
```

**Integration Tests:**
```bash
# Start test environment
docker-compose -f test/docker-compose.opa.yml up -d

# Run integration tests
go test -v -tags integration ./pkg/opawatcher/integration_test.go

# Cleanup
docker-compose -f test/docker-compose.opa.yml down
```

---

### Step 7: Documentation

**Files to Update:**
- `README.md` - Add OPA watcher feature description
- `docs/opa-watcher.md` - Comprehensive watcher documentation
- `api/swagger.yml` - Add OPA watcher endpoints

**Swagger API Updates:**
```yaml
paths:
  /health/opa-watcher:
    get:
      summary: Get OPA Watcher health status
      responses:
        200:
          description: Healthy
          schema:
            type: object
            properties:
              healthy:
                type: boolean
              running:
                type: boolean
              circuit_breaker:
                type: string

  /metrics/opa-watcher:
    get:
      summary: Get OPA Watcher metrics
      responses:
        200:
          description: Metrics
          schema:
            type: object

  /config/opa/watcher/flush-cache:
    post:
      summary: Flush OPA Watcher cache
      responses:
        200:
          description: Cache flushed successfully
```

---

### Step 8: Deployment

**Kubernetes Deployment:**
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
      containers:
      - name: loxilb
        image: ghcr.io/loxilb-io/loxilb:latest
        env:
        # Enable OPA Passive Mode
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

        volumeMounts:
        - name: loxilb-state
          mountPath: /var/lib/loxilb

      volumes:
      - name: loxilb-state
        hostPath:
          path: /var/lib/loxilb
          type: DirectoryOrCreate
```

---

## Verification Checklist

### Pre-Deployment Validation

- [ ] **Code Review**
  - [ ] All components implement interfaces correctly
  - [ ] Error handling follows best practices
  - [ ] Logging uses structured logging (logrus)
  - [ ] Metrics follow Prometheus naming conventions

- [ ] **Testing**
  - [ ] Unit tests pass (>80% coverage)
  - [ ] Integration tests pass
  - [ ] End-to-end tests in Kubernetes cluster

- [ ] **Build**
  - [ ] Clean build with no warnings
  - [ ] Docker image builds successfully
  - [ ] Binary size reasonable (<100MB)

### Post-Deployment Validation

- [ ] **Functionality**
  - [ ] Watcher starts successfully
  - [ ] First sync cycle completes
  - [ ] Rules deployed to eBPF maps
  - [ ] OPA unavailability handled gracefully

- [ ] **Monitoring**
  - [ ] Prometheus metrics exposed
  - [ ] Health check endpoint responds
  - [ ] Logs visible in Kubernetes

- [ ] **Performance**
  - [ ] Sync latency < 1 second
  - [ ] CPU usage < 50m
  - [ ] Memory usage < 200MB

---

**Last Updated:** 2026-01-13
**Next Review:** 2026-04-13
