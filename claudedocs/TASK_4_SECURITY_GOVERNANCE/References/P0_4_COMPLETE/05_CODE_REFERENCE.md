# P0-4: Control Plane Rate Limiting - Code Reference

**Version**: 1.0  
**Date**: 2025-11-16  
**Status**: Production Ready

---

## 📋 Table of Contents

1. [File Structure](#1-file-structure)
2. [Dependencies](#2-dependencies)
3. [Configuration Reference](#3-configuration-reference)
4. [API Endpoints](#4-api-endpoints)
5. [Error Codes](#5-error-codes)
6. [Build System](#6-build-system)

---

## 1. File Structure

### 1.1 Directory Overview

```
loxilb-enterprise/
├── pkg/
│   └── api/
│       ├── ratelimit.go            # +++ NEW: Rate limiter implementation (450 lines)
│       └── ratelimit_test.go       # +++ NEW: Unit tests (300 lines)
├── api/
│   └── api.go                      # ~~~ MODIFIED: Middleware integration (30 lines added)
├── config/
│   └── api-rate-limits.yaml        # +++ NEW: Default configuration
└── tests/
    └── test_api_rate_limiting.sh   # +++ NEW: Integration tests (150 lines)
```

### 1.2 File Details

#### pkg/api/ratelimit.go (~450 lines)

**Purpose**: Control plane rate limiting implementation

**Key Components**:
- `RateLimitConfig` - Configuration struct
- `ControlPlaneRateLimiter` - Main rate limiter
- `RateLimitMetrics` - Prometheus metrics
- `Middleware()` - HTTP middleware function
- `allow()` - Rate limit enforcement
- `getLimiter()` - Limiter management
- `StartCleanup()` - Memory cleanup goroutine

**Exports** (Public API):
```go
type ControlPlaneRateLimiter struct { /* ... */ }
func NewControlPlaneRateLimiter(configPath string) (*ControlPlaneRateLimiter, error)
func NewControlPlaneRateLimiterWithDefaults() *ControlPlaneRateLimiter
func (rl *ControlPlaneRateLimiter) Middleware(next http.Handler) http.Handler
func (rl *ControlPlaneRateLimiter) StartCleanup()
```

**Imports**:
```go
import (
    "encoding/json"
    "fmt"
    "log/slog"
    "net"
    "net/http"
    "os"
    "strings"
    "sync"
    "time"

    "github.com/prometheus/client_golang/prometheus"
    "github.com/prometheus/client_golang/prometheus/promauto"
    "golang.org/x/time/rate"
    "gopkg.in/yaml.v3"
)
```

#### api/api.go (Modified - 30 lines added)

**Purpose**: API server initialization

**Changes**:
```diff
+ import apiutils "github.com/loxilb-io/loxilb-enterprise/pkg/api"

func SetupAPIServer() error {
+   rateLimiter, err := apiutils.NewControlPlaneRateLimiter("/etc/loxilb/api-rate-limits.yaml")
+   go rateLimiter.StartCleanup()
    
    router := mux.NewRouter()
    // ... endpoint registration ...
    
-   Handler: router,
+   Handler: rateLimiter.Middleware(router),
}
```

#### config/api-rate-limits.yaml (~80 lines)

**Purpose**: Rate limiting configuration

**Content**: See [Configuration Reference](#3-configuration-reference)

#### pkg/api/ratelimit_test.go (~300 lines)

**Purpose**: Unit tests

**Test Cases**:
- `TestRateLimiterAllow` - Token consumption
- `TestRateLimiterMiddleware` - HTTP middleware
- `TestWhitelist` - IP whitelist
- `TestEndpointLimits` - Per-endpoint limits
- `TestCleanup` - Memory cleanup

#### tests/test_api_rate_limiting.sh (~150 lines)

**Purpose**: Integration tests

**Test Scenarios**:
- Normal traffic (allowed)
- Burst traffic (allowed)
- Rate limit exceeded (blocked)
- Whitelist bypass
- Per-endpoint isolation

---

## 2. Dependencies

### 2.1 Go Module Dependencies

**File**: `go.mod`

```go
module github.com/loxilb-io/loxilb-enterprise

go 1.21

require (
    // +++ NEW: Rate limiting
    golang.org/x/time v0.5.0

    // +++ NEW: Configuration parsing
    gopkg.in/yaml.v3 v3.0.1

    // +++ NEW: Prometheus metrics
    github.com/prometheus/client_golang v1.17.0

    // Existing dependencies
    github.com/gorilla/mux v1.8.0
    // ...
)
```

### 2.2 Dependency Installation

```bash
# Install all dependencies
go mod download

# Install specific dependencies
go get golang.org/x/time/rate@v0.5.0
go get gopkg.in/yaml.v3@v3.0.1
go get github.com/prometheus/client_golang/prometheus@v1.17.0

# Verify dependencies
go mod verify
go mod tidy
```

### 2.3 Dependency Details

#### golang.org/x/time/rate

**Version**: v0.5.0  
**License**: BSD-3-Clause  
**Purpose**: Token bucket rate limiting

**Key Types**:
- `rate.Limiter` - Token bucket implementation
- `rate.Limit` - Rate limit (tokens/sec)

**Usage**:
```go
import "golang.org/x/time/rate"

limiter := rate.NewLimiter(rate.Limit(10), 20)  // 10/sec, 20 burst
if limiter.Allow() {
    // Request allowed
}
```

#### gopkg.in/yaml.v3

**Version**: v3.0.1  
**License**: MIT  
**Purpose**: YAML configuration parsing

**Usage**:
```go
import "gopkg.in/yaml.v3"

var config RateLimitConfig
yaml.Unmarshal(data, &config)
```

#### github.com/prometheus/client_golang

**Version**: v1.17.0  
**License**: Apache-2.0  
**Purpose**: Prometheus metrics

**Usage**:
```go
import (
    "github.com/prometheus/client_golang/prometheus"
    "github.com/prometheus/client_golang/prometheus/promauto"
)

counter := promauto.NewCounterVec(
    prometheus.CounterOpts{Name: "loxilb_api_requests_total"},
    []string{"endpoint", "result"},
)
```

---

## 3. Configuration Reference

### 3.1 Configuration Schema

**File**: `/etc/loxilb/api-rate-limits.yaml`

```yaml
# Global settings
enabled: true                    # Type: bool, Required: Yes, Default: true

# Default per-IP limit
default_per_ip_limit:
  rate: 100                      # Type: float64, Required: Yes, Default: 100
  burst: 200                     # Type: int, Required: Yes, Default: 200

# Per-endpoint limits
endpoint_limits:                 # Type: map[string]LimitConfig, Required: No
  "<METHOD>:<PATH>":             # Example: "POST:/auth/login"
    rate: 5
    burst: 10

# IP whitelist
whitelist_ips:                   # Type: []string, Required: No
  - "127.0.0.1"                  # IP address
  - "10.0.0.0/8"                 # CIDR notation

# Cleanup settings
cleanup_interval: 300            # Type: int (seconds), Required: No, Default: 300
idle_timeout: 3600               # Type: int (seconds), Required: No, Default: 3600
```

### 3.2 Field Reference

#### enabled

- **Type**: `bool`
- **Required**: Yes
- **Default**: `true`
- **Description**: Master switch for rate limiting
- **Values**:
  - `true` - Rate limiting enabled
  - `false` - Rate limiting disabled (bypass all checks)

#### default_per_ip_limit

- **Type**: `LimitConfig`
- **Required**: Yes
- **Description**: Default rate limit applied to all endpoints without specific limits

**Sub-fields**:
- `rate` (float64) - Sustained rate in requests/sec
- `burst` (int) - Burst capacity (must be >= rate)

**Example**:
```yaml
default_per_ip_limit:
  rate: 100    # 100 req/sec sustained
  burst: 200   # Allow burst of 200 requests
```

#### endpoint_limits

- **Type**: `map[string]LimitConfig`
- **Required**: No
- **Description**: Per-endpoint rate limits (override default)

**Key Format**: `"<METHOD>:<PATH>"`
- Method: HTTP method (GET, POST, DELETE, etc.)
- Path: URL path (e.g., /auth/login)

**Example**:
```yaml
endpoint_limits:
  "POST:/auth/login":      # Login endpoint (brute force target)
    rate: 5
    burst: 10
  "GET:/config/loadbalancer":  # Read endpoint (safe)
    rate: 100
    burst: 200
```

#### whitelist_ips

- **Type**: `[]string`
- **Required**: No
- **Default**: `["127.0.0.1", "::1"]`
- **Description**: IPs that bypass rate limiting

**Formats**:
- Single IP: `"192.168.1.100"`
- IPv6: `"::1"`
- CIDR: `"10.0.0.0/8"`

**Example**:
```yaml
whitelist_ips:
  - "127.0.0.1"              # Localhost
  - "::1"                    # IPv6 localhost
  - "10.0.0.0/8"             # Internal network
  - "192.168.50.10"          # Monitoring server
```

#### cleanup_interval

- **Type**: `int` (seconds)
- **Required**: No
- **Default**: `300` (5 minutes)
- **Description**: Frequency of cleanup goroutine execution

**Example**:
```yaml
cleanup_interval: 300  # Cleanup every 5 minutes
```

#### idle_timeout

- **Type**: `int` (seconds)
- **Required**: No
- **Default**: `3600` (1 hour)
- **Description**: Time before idle limiters are removed from memory

**Example**:
```yaml
idle_timeout: 3600  # Remove limiters unused for 1 hour
```

### 3.3 Validation Rules

**Applied by `validateConfig()`**:

1. **Rate must be positive**:
   ```go
   if config.DefaultPerIPLimit.Rate <= 0 {
       return error
   }
   ```

2. **Burst must be >= rate**:
   ```go
   if config.DefaultPerIPLimit.Burst < int(config.DefaultPerIPLimit.Rate) {
       return error
   }
   ```

3. **Endpoint limits must be valid**:
   ```go
   for endpoint, limit := range config.EndpointLimits {
       if limit.Rate <= 0 || limit.Burst < int(limit.Rate) {
           return error
       }
   }
   ```

4. **Whitelist IPs must be valid**:
   - Must be valid IP address or CIDR notation
   - Invalid IPs are skipped (not fatal)

---

## 4. API Endpoints

### 4.1 Protected Endpoints

All loxilb API endpoints are protected by rate limiting:

| Endpoint | Method | Default Limit | Recommended Limit | Rationale |
|----------|--------|---------------|-------------------|-----------|
| `/auth/login` | POST | 100/sec | 5/sec | Brute force target |
| `/auth/refresh` | POST | 100/sec | 10/sec | Moderate usage |
| `/auth/revoke` | POST | 100/sec | 10/sec | Low risk |
| `/config/loadbalancer` | POST | 100/sec | 10/sec | Expensive (eBPF) |
| `/config/loadbalancer` | DELETE | 100/sec | 5/sec | Dangerous |
| `/config/loadbalancer` | GET | 100/sec | 100/sec | Read-only |
| `/config/firewall` | POST | 100/sec | 10/sec | Expensive |
| `/config/firewall` | DELETE | 100/sec | 5/sec | Dangerous |
| `/config/firewall` | GET | 100/sec | 100/sec | Read-only |
| `/config/tenant` | POST | 100/sec | 5/sec | Admin-only |
| `/config/tenant` | DELETE | 100/sec | 5/sec | Dangerous |
| `/metrics` | GET | 100/sec | 100/sec | Monitoring (whitelist recommended) |

### 4.2 Metrics Endpoint

**Path**: `/metrics`  
**Method**: `GET`  
**Rate Limit**: Bypassed (if localhost) or 100/sec

**Exposed Metrics**:

```prometheus
# Total API requests
loxilb_api_requests_total{endpoint="POST:/auth/login", result="allowed"} 1234
loxilb_api_requests_total{endpoint="POST:/auth/login", result="blocked"} 56

# Blocked requests
loxilb_api_ratelimit_blocked_total{ip="192.168.1.100", endpoint="POST:/auth/login"} 56

# Request duration
loxilb_api_request_duration_seconds{endpoint="POST:/config/loadbalancer", quantile="0.5"} 0.015
loxilb_api_request_duration_seconds{endpoint="POST:/config/loadbalancer", quantile="0.95"} 0.045
loxilb_api_request_duration_seconds{endpoint="POST:/config/loadbalancer", quantile="0.99"} 0.120

# Active limiters
loxilb_api_active_limiters 142
```

---

## 5. Error Codes

### 5.1 HTTP Status Codes

#### 429 Too Many Requests

**Returned When**: Rate limit exceeded

**Response Format**:
```json
HTTP/1.1 429 Too Many Requests
Content-Type: application/json
Retry-After: 1

{
  "error": {
    "code": 429,
    "message": "Too many requests. Please retry after 1 second(s).",
    "type": "rate_limit_exceeded",
    "details": {
      "endpoint": "POST:/auth/login",
      "retry_after": 1
    }
  }
}
```

**Headers**:
- `Retry-After` - Seconds until next request allowed
- `Content-Type: application/json`

#### 500 Internal Server Error

**Returned When**: Panic in rate limiter middleware

**Response**:
```
HTTP/1.1 500 Internal Server Error
Internal Server Error
```

**Logged Error**:
```go
slog.Error("Panic in rate limiter middleware", "error", err, "endpoint", r.URL.Path)
```

### 5.2 Configuration Errors

#### Invalid Configuration File

**Error**: Configuration file parsing failed

**Behavior**:
- **Option 1** (Fail-safe): Use default configuration, log warning
- **Option 2** (Fail-closed): Refuse to start API server

**Log**:
```go
slog.Warn("Rate limiting config file not found, using defaults", "config_path", filePath)
```

#### Validation Errors

**Error**: Configuration validation failed

**Examples**:
- "default rate must be positive"
- "default burst must be >= rate"
- "rate for POST:/auth/login must be positive"

**Behavior**: Return error, API server fails to start

---

## 6. Build System

### 6.1 Makefile Targets

**File**: `Makefile`

```makefile
# Build loxilb binary
build:
	go build -o loxilb ./cmd/loxilb

# Run unit tests
test:
	go test -v ./pkg/api/...

# Run integration tests
test-integration:
	bash tests/test_api_rate_limiting.sh

# Build with race detector
build-race:
	go build -race -o loxilb ./cmd/loxilb

# Install dependencies
deps:
	go mod download
	go mod verify

# Clean build artifacts
clean:
	rm -f loxilb
	go clean

# Format code
fmt:
	go fmt ./...

# Lint code
lint:
	golangci-lint run ./...
```

**Usage**:
```bash
# Build
make build

# Test
make test
make test-integration

# Install dependencies
make deps

# Clean
make clean
```

### 6.2 Go Build Commands

**Standard Build**:
```bash
go build -o loxilb ./cmd/loxilb
```

**Build with Race Detector** (Development):
```bash
go build -race -o loxilb ./cmd/loxilb
```

**Build with Debug Symbols**:
```bash
go build -gcflags="all=-N -l" -o loxilb ./cmd/loxilb
```

**Cross-Compilation** (Linux ARM64):
```bash
GOOS=linux GOARCH=arm64 go build -o loxilb-arm64 ./cmd/loxilb
```

### 6.3 Testing Commands

**Unit Tests**:
```bash
# Run all tests
go test ./pkg/api/...

# Verbose output
go test -v ./pkg/api/...

# Run specific test
go test -v -run TestRateLimiterAllow ./pkg/api/

# Coverage report
go test -cover ./pkg/api/...
go test -coverprofile=coverage.out ./pkg/api/...
go tool cover -html=coverage.out
```

**Benchmarks**:
```bash
go test -bench=. ./pkg/api/...
```

**Integration Tests**:
```bash
bash tests/test_api_rate_limiting.sh
```

---

## 7. File Locations Summary

### Production Deployment

```
/usr/local/bin/loxilb                     # Binary
/etc/loxilb/api-rate-limits.yaml          # Configuration
/var/log/loxilb/ratelimit-audit.log       # Audit log
/etc/systemd/system/loxilb.service        # Systemd service
```

### Development

```
pkg/api/ratelimit.go                      # Implementation
pkg/api/ratelimit_test.go                 # Unit tests
api/api.go                                # Integration point
config/api-rate-limits.yaml               # Default config
tests/test_api_rate_limiting.sh           # Integration tests
```

---

**Status**: ✅ Code Reference Complete  
**Next**: [06_TESTING.md](./06_TESTING.md) - Test Strategy & Implementation

Fighting! 💪🛡️
