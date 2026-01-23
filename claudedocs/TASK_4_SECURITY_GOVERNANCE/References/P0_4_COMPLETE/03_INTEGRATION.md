# P0-4: Control Plane Rate Limiting - Integration Guide

**Version**: 1.0  
**Date**: 2025-11-16  
**Status**: Implementation Ready

---

## 📋 Table of Contents

1. [HTTP Middleware Setup](#1-http-middleware-setup)
2. [API Server Integration](#2-api-server-integration)
3. [IP Extraction Logic](#3-ip-extraction-logic)
4. [Configuration Loading](#4-configuration-loading)
5. [Metrics Integration](#5-metrics-integration)
6. [Logging & Audit Trail](#6-logging--audit-trail)
7. [Error Handling Patterns](#7-error-handling-patterns)

---

## 1. HTTP Middleware Setup

### 1.1 Middleware Pattern in Go

**Concept**: Middleware wraps HTTP handlers to add cross-cutting functionality

```go
// Middleware signature
type Middleware func(http.Handler) http.Handler

// Example: Logging middleware
func LoggingMiddleware(next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        log.Printf("Request: %s %s", r.Method, r.URL.Path)
        next.ServeHTTP(w, r)  // Call next handler
    })
}

// Usage: Wrap handler
handler := LoggingMiddleware(myHandler)
```

### 1.2 Rate Limiter Middleware Implementation

**File**: `pkg/api/ratelimit.go`

```go
package api

import (
    "encoding/json"
    "fmt"
    "net"
    "net/http"
    "strings"
    "sync"
    "time"

    "golang.org/x/time/rate"
    "github.com/prometheus/client_golang/prometheus"
)

// Middleware returns HTTP middleware for rate limiting
func (rl *ControlPlaneRateLimiter) Middleware(next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        // Step 1: Extract client IP
        clientIP := getClientIP(r)
        
        // Step 2: Check whitelist
        if rl.isWhitelisted(clientIP) {
            // Bypass rate limiting for whitelisted IPs
            next.ServeHTTP(w, r)
            return
        }
        
        // Step 3: Build endpoint identifier
        endpoint := fmt.Sprintf("%s:%s", r.Method, r.URL.Path)
        
        // Step 4: Check rate limit
        if !rl.allow(clientIP, endpoint) {
            // ❌ Rate limit exceeded
            rl.metrics.BlockedTotal.WithLabelValues(clientIP, endpoint).Inc()
            
            // Calculate retry time
            limiter := rl.getLimiter(clientIP, endpoint)
            retryAfter := limiter.Reserve().Delay() / time.Second
            
            // Return HTTP 429
            w.Header().Set("Content-Type", "application/json")
            w.Header().Set("Retry-After", fmt.Sprintf("%d", retryAfter))
            w.WriteHeader(http.StatusTooManyRequests)
            
            json.NewEncoder(w).Encode(map[string]interface{}{
                "error": map[string]interface{}{
                    "code":    429,
                    "message": "Too many requests. Please retry after " + 
                               fmt.Sprintf("%d", retryAfter) + " second(s).",
                    "type":    "rate_limit_exceeded",
                    "details": map[string]interface{}{
                        "endpoint":    endpoint,
                        "retry_after": retryAfter,
                    },
                },
            })
            return
        }
        
        // ✅ Rate limit not exceeded, allow request
        rl.metrics.RequestsTotal.WithLabelValues(endpoint, "allowed").Inc()
        
        // Measure request duration
        start := time.Now()
        next.ServeHTTP(w, r)
        duration := time.Since(start).Seconds()
        
        rl.metrics.RequestDuration.WithLabelValues(endpoint).Observe(duration)
    })
}
```

### 1.3 Middleware Chaining

**Pattern**: Stack multiple middlewares

```go
// api/api.go

func SetupAPIServer() *http.Server {
    // Create rate limiter
    rateLimiter := NewControlPlaneRateLimiter()
    
    // Create router
    router := mux.NewRouter()
    
    // Register endpoints
    router.HandleFunc("/config/loadbalancer", handleLoadBalancer)
    router.HandleFunc("/auth/login", handleLogin)
    
    // Chain middlewares (execution order: top to bottom)
    handler := LoggingMiddleware(     // 1. Log request
        CORSMiddleware(               // 2. Add CORS headers
            JWTAuthMiddleware(        // 3. Verify JWT token (P0-3)
                rateLimiter.Middleware(  // 4. Rate limiting
                    router,           // 5. Route to handler
                ),
            ),
        ),
    )
    
    // Start server
    server := &http.Server{
        Addr:    ":11111",
        Handler: handler,
    }
    
    return server
}
```

---

## 2. API Server Integration

### 2.1 loxilb API Server Structure

**File**: `api/api.go`

**Current State** (Simplified):
```go
package api

import (
    "net/http"
    "github.com/gorilla/mux"
)

func SetupAPIServer() error {
    router := mux.NewRouter()
    
    // Register endpoints
    router.HandleFunc("/config/loadbalancer", handleLoadBalancer).Methods("GET", "POST", "DELETE")
    router.HandleFunc("/config/firewall", handleFirewall).Methods("GET", "POST", "DELETE")
    router.HandleFunc("/auth/login", handleLogin).Methods("POST")
    
    // Start server
    server := &http.Server{
        Addr:    ":11111",
        Handler: router,
    }
    
    return server.ListenAndServe()
}
```

### 2.2 Integration Patch

**Changes Required**:
1. Import rate limiter package
2. Create rate limiter instance
3. Wrap router with middleware

**Modified Code**:
```go
package api

import (
    "net/http"
    "github.com/gorilla/mux"
    
    // +++ NEW: Import rate limiter
    apiutils "github.com/loxilb-io/loxilb-enterprise/pkg/api"
)

func SetupAPIServer() error {
    // +++ NEW: Create rate limiter
    rateLimiter, err := apiutils.NewControlPlaneRateLimiter(
        "/etc/loxilb/api-rate-limits.yaml",  // Config file path
    )
    if err != nil {
        return fmt.Errorf("failed to create rate limiter: %w", err)
    }
    
    // +++ NEW: Start cleanup goroutine
    go rateLimiter.StartCleanup()
    
    router := mux.NewRouter()
    
    // Register endpoints (unchanged)
    router.HandleFunc("/config/loadbalancer", handleLoadBalancer).Methods("GET", "POST", "DELETE")
    router.HandleFunc("/config/firewall", handleFirewall).Methods("GET", "POST", "DELETE")
    router.HandleFunc("/auth/login", handleLogin).Methods("POST")
    
    // +++ MODIFIED: Wrap router with rate limiter middleware
    handler := rateLimiter.Middleware(router)
    
    // Start server
    server := &http.Server{
        Addr:    ":11111",
        Handler: handler,  // +++ CHANGED: Use wrapped handler
    }
    
    return server.ListenAndServe()
}
```

**Diff Summary**:
```diff
+ import apiutils "github.com/loxilb-io/loxilb-enterprise/pkg/api"

+ rateLimiter, err := apiutils.NewControlPlaneRateLimiter("/etc/loxilb/api-rate-limits.yaml")
+ go rateLimiter.StartCleanup()

- Handler: router,
+ Handler: rateLimiter.Middleware(router),
```

---

## 3. IP Extraction Logic

### 3.1 IP Extraction Function

**File**: `pkg/api/ratelimit.go`

```go
// getClientIP extracts the real client IP from HTTP request headers
func getClientIP(r *http.Request) string {
    // Priority 1: X-Forwarded-For (if behind proxy/load balancer)
    xff := r.Header.Get("X-Forwarded-For")
    if xff != "" {
        // Format: "client, proxy1, proxy2"
        // Example: "192.168.1.100, 104.16.0.1, 10.0.1.20"
        ips := strings.Split(xff, ",")
        clientIP := strings.TrimSpace(ips[0])  // Leftmost = client
        return clientIP
    }
    
    // Priority 2: X-Real-IP (alternative header used by Nginx)
    xRealIP := r.Header.Get("X-Real-IP")
    if xRealIP != "" {
        return xRealIP
    }
    
    // Priority 3: RemoteAddr (direct connection, no proxy)
    // Format: "192.168.1.100:54321" (IP:port)
    host, _, err := net.SplitHostPort(r.RemoteAddr)
    if err != nil {
        // Fallback: Return raw RemoteAddr if parsing fails
        return r.RemoteAddr
    }
    
    return host  // "192.168.1.100"
}
```

### 3.2 Header Parsing Examples

**Scenario 1: Direct Connection**
```go
Request:
  RemoteAddr: "192.168.1.100:54321"
  X-Forwarded-For: (empty)
  X-Real-IP: (empty)

Result: getClientIP(r) → "192.168.1.100"
```

**Scenario 2: Behind Nginx**
```go
Request:
  RemoteAddr: "10.0.0.50:45678" (Nginx internal IP)
  X-Forwarded-For: "192.168.1.100"
  X-Real-IP: "192.168.1.100"

Result: getClientIP(r) → "192.168.1.100" (client's real IP)
```

**Scenario 3: Behind Cloudflare + AWS ALB**
```go
Request:
  RemoteAddr: "10.0.1.20:33333" (ALB internal IP)
  X-Forwarded-For: "192.168.1.100, 104.16.0.1, 10.0.1.20"
                    ^^^^^^^^^^^^^^  ^^^^^^^^^^  ^^^^^^^^^
                    Client          Cloudflare  AWS ALB

Result: getClientIP(r) → "192.168.1.100" (leftmost = client)
```

### 3.3 Security Considerations

**Problem**: X-Forwarded-For can be spoofed by client

**Attack**:
```bash
# Attacker sends fake header to bypass rate limiting
curl -H "X-Forwarded-For: 127.0.0.1" http://loxilb:11111/auth/login
```

**Current Mitigation**:
- In single-instance deployment, loxilb is directly exposed → Use `RemoteAddr` (cannot be spoofed)
- If behind trusted proxy → Configure proxy to override X-Forwarded-For

**Future Enhancement** (Trusted Proxy List):
```go
var trustedProxies = []string{"10.0.0.50", "10.0.1.20"}  // Nginx, ALB

func getClientIP(r *http.Request) string {
    proxyIP, _, _ := net.SplitHostPort(r.RemoteAddr)
    
    // Only trust X-Forwarded-For from trusted proxies
    if isTrustedProxy(proxyIP) {
        xff := r.Header.Get("X-Forwarded-For")
        if xff != "" {
            ips := strings.Split(xff, ",")
            return strings.TrimSpace(ips[0])
        }
    }
    
    // Otherwise use RemoteAddr (cannot be spoofed)
    return proxyIP
}
```

---

## 4. Configuration Loading

### 4.1 Configuration File Structure

**File**: `/etc/loxilb/api-rate-limits.yaml`

```yaml
enabled: true
default_per_ip_limit:
  rate: 100
  burst: 200

endpoint_limits:
  "POST:/auth/login":
    rate: 5
    burst: 10

whitelist_ips:
  - "127.0.0.1"
  - "10.0.0.0/8"
```

### 4.2 Configuration Struct

**File**: `pkg/api/ratelimit.go`

```go
package api

type RateLimitConfig struct {
    Enabled            bool                       `yaml:"enabled"`
    DefaultPerIPLimit  LimitConfig                `yaml:"default_per_ip_limit"`
    EndpointLimits     map[string]LimitConfig     `yaml:"endpoint_limits"`
    WhitelistIPs       []string                   `yaml:"whitelist_ips"`
    CleanupInterval    int                        `yaml:"cleanup_interval"`  // seconds
    IdleTimeout        int                        `yaml:"idle_timeout"`      // seconds
}

type LimitConfig struct {
    Rate  float64 `yaml:"rate"`   // Requests per second
    Burst int     `yaml:"burst"`  // Burst capacity
}
```

### 4.3 Configuration Loading Function

```go
package api

import (
    "fmt"
    "os"
    "gopkg.in/yaml.v3"
)

// LoadConfig loads rate limiting configuration from YAML file
func LoadConfig(filePath string) (*RateLimitConfig, error) {
    // Read file
    data, err := os.ReadFile(filePath)
    if err != nil {
        // If config file not found, use defaults
        if os.IsNotExist(err) {
            return defaultConfig(), nil
        }
        return nil, fmt.Errorf("failed to read config: %w", err)
    }
    
    // Parse YAML
    var config RateLimitConfig
    if err := yaml.Unmarshal(data, &config); err != nil {
        return nil, fmt.Errorf("failed to parse config: %w", err)
    }
    
    // Validate configuration
    if err := validateConfig(&config); err != nil {
        return nil, fmt.Errorf("invalid config: %w", err)
    }
    
    return &config, nil
}

// defaultConfig returns default configuration
func defaultConfig() *RateLimitConfig {
    return &RateLimitConfig{
        Enabled: true,
        DefaultPerIPLimit: LimitConfig{
            Rate:  100,
            Burst: 200,
        },
        EndpointLimits: make(map[string]LimitConfig),
        WhitelistIPs:   []string{"127.0.0.1", "::1"},
        CleanupInterval: 300,   // 5 minutes
        IdleTimeout:     3600,  // 1 hour
    }
}

// validateConfig validates configuration values
func validateConfig(config *RateLimitConfig) error {
    // Check default rate is positive
    if config.DefaultPerIPLimit.Rate <= 0 {
        return fmt.Errorf("default rate must be positive")
    }
    
    // Check burst >= rate
    if config.DefaultPerIPLimit.Burst < int(config.DefaultPerIPLimit.Rate) {
        return fmt.Errorf("default burst must be >= rate")
    }
    
    // Check endpoint limits
    for endpoint, limit := range config.EndpointLimits {
        if limit.Rate <= 0 {
            return fmt.Errorf("rate for %s must be positive", endpoint)
        }
        if limit.Burst < int(limit.Rate) {
            return fmt.Errorf("burst for %s must be >= rate", endpoint)
        }
    }
    
    return nil
}
```

### 4.4 Configuration Reload (Hot Reload)

**Future Enhancement**: Reload config without restarting loxilb

```go
// ReloadConfig reloads configuration from file
func (rl *ControlPlaneRateLimiter) ReloadConfig(filePath string) error {
    newConfig, err := LoadConfig(filePath)
    if err != nil {
        return err
    }
    
    rl.mu.Lock()
    defer rl.mu.Unlock()
    
    // Update configuration
    rl.config = newConfig
    
    // Clear existing limiters (they will be recreated with new limits)
    rl.limiters = make(map[string]*rateLimiterEntry)
    
    log.Printf("Rate limiting configuration reloaded")
    return nil
}

// Usage: Send SIGHUP signal to reload config
signal.Notify(sigChan, syscall.SIGHUP)
go func() {
    for range sigChan {
        rateLimiter.ReloadConfig("/etc/loxilb/api-rate-limits.yaml")
    }
}()
```

---

## 5. Metrics Integration

### 5.1 Prometheus Metrics Registration

**File**: `pkg/api/ratelimit.go`

```go
package api

import (
    "github.com/prometheus/client_golang/prometheus"
    "github.com/prometheus/client_golang/prometheus/promauto"
)

type RateLimitMetrics struct {
    RequestsTotal   *prometheus.CounterVec
    BlockedTotal    *prometheus.CounterVec
    RequestDuration *prometheus.HistogramVec
    ActiveLimiters  prometheus.Gauge
}

// NewRateLimitMetrics creates and registers Prometheus metrics
func NewRateLimitMetrics() *RateLimitMetrics {
    return &RateLimitMetrics{
        // Total requests (allowed + blocked)
        RequestsTotal: promauto.NewCounterVec(
            prometheus.CounterOpts{
                Name: "loxilb_api_requests_total",
                Help: "Total API requests by endpoint and result",
            },
            []string{"endpoint", "result"},  // Labels
        ),
        
        // Blocked requests
        BlockedTotal: promauto.NewCounterVec(
            prometheus.CounterOpts{
                Name: "loxilb_api_ratelimit_blocked_total",
                Help: "Total rate-limited requests by IP and endpoint",
            },
            []string{"ip", "endpoint"},
        ),
        
        // Request duration histogram
        RequestDuration: promauto.NewHistogramVec(
            prometheus.HistogramOpts{
                Name:    "loxilb_api_request_duration_seconds",
                Help:    "API request duration in seconds",
                Buckets: prometheus.DefBuckets,  // [0.005, 0.01, 0.025, ..., 10]
            },
            []string{"endpoint"},
        ),
        
        // Active rate limiters (memory usage indicator)
        ActiveLimiters: promauto.NewGauge(
            prometheus.GaugeOpts{
                Name: "loxilb_api_active_limiters",
                Help: "Number of active rate limiters in memory",
            },
        ),
    }
}
```

### 5.2 Metrics Recording

**Recording Allowed Requests**:
```go
// In Middleware function
rl.metrics.RequestsTotal.WithLabelValues(endpoint, "allowed").Inc()
```

**Recording Blocked Requests**:
```go
// In Middleware function
rl.metrics.RequestsTotal.WithLabelValues(endpoint, "blocked").Inc()
rl.metrics.BlockedTotal.WithLabelValues(clientIP, endpoint).Inc()
```

**Recording Request Duration**:
```go
start := time.Now()
next.ServeHTTP(w, r)
duration := time.Since(start).Seconds()

rl.metrics.RequestDuration.WithLabelValues(endpoint).Observe(duration)
```

**Updating Active Limiters**:
```go
// In cleanup goroutine
rl.metrics.ActiveLimiters.Set(float64(len(rl.limiters)))
```

### 5.3 Metrics Endpoint

**File**: `api/api.go`

```go
import (
    "github.com/prometheus/client_golang/prometheus/promhttp"
)

func SetupAPIServer() error {
    router := mux.NewRouter()
    
    // Existing endpoints
    router.HandleFunc("/config/loadbalancer", handleLoadBalancer)
    
    // +++ NEW: Prometheus metrics endpoint
    router.Handle("/metrics", promhttp.Handler())
    
    // ...
}
```

**Scraping Metrics**:
```bash
# Prometheus scrape config
scrape_configs:
  - job_name: 'loxilb'
    static_configs:
      - targets: ['localhost:11111']
    metrics_path: '/metrics'
```

---

## 6. Logging & Audit Trail

### 6.1 Structured Logging

**Library**: `log/slog` (Go 1.21+) or `github.com/sirupsen/logrus`

```go
import "log/slog"

// Log rate limit exceeded
slog.Warn("Rate limit exceeded",
    "client_ip", clientIP,
    "endpoint", endpoint,
    "limit", fmt.Sprintf("%.0f req/sec", limit.Rate),
)

// Log configuration reload
slog.Info("Rate limiting configuration reloaded",
    "config_file", "/etc/loxilb/api-rate-limits.yaml",
)

// Log cleanup
slog.Debug("Cleaned up idle rate limiters",
    "removed", removedCount,
    "remaining", len(rl.limiters),
)
```

### 6.2 Audit Logging

**Purpose**: Compliance, security investigation

**Log Format** (JSON):
```json
{
  "timestamp": "2025-11-16T10:30:45Z",
  "event": "rate_limit_exceeded",
  "client_ip": "192.168.1.100",
  "endpoint": "POST:/auth/login",
  "limit": "5 req/sec",
  "user_agent": "curl/7.68.0",
  "request_id": "a3f7e2b1-4c5d-6789-abcd-ef1234567890"
}
```

**Implementation**:
```go
// Middleware logging
func (rl *ControlPlaneRateLimiter) Middleware(next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        clientIP := getClientIP(r)
        endpoint := fmt.Sprintf("%s:%s", r.Method, r.URL.Path)
        
        if !rl.allow(clientIP, endpoint) {
            // Audit log
            auditLog := map[string]interface{}{
                "timestamp":  time.Now().UTC(),
                "event":      "rate_limit_exceeded",
                "client_ip":  clientIP,
                "endpoint":   endpoint,
                "limit":      rl.getLimitString(endpoint),
                "user_agent": r.UserAgent(),
                "request_id": r.Header.Get("X-Request-ID"),
            }
            
            // Write to audit log file
            logJSON, _ := json.Marshal(auditLog)
            auditLogger.Println(string(logJSON))
            
            // Return 429
            w.WriteHeader(http.StatusTooManyRequests)
            return
        }
        
        next.ServeHTTP(w, r)
    })
}
```

### 6.3 Log Rotation

**Configuration** (using `logrotate`):
```bash
# /etc/logrotate.d/loxilb-ratelimit
/var/log/loxilb/ratelimit-audit.log {
    daily
    rotate 30
    compress
    delaycompress
    notifempty
    create 0640 loxilb loxilb
    postrotate
        systemctl reload loxilb
    endscript
}
```

---

## 7. Error Handling Patterns

### 7.1 Configuration Errors

**Problem**: Invalid configuration file

**Handling**:
```go
func SetupAPIServer() error {
    rateLimiter, err := apiutils.NewControlPlaneRateLimiter("/etc/loxilb/api-rate-limits.yaml")
    if err != nil {
        // Log error
        slog.Error("Failed to load rate limiting config", "error", err)
        
        // Option 1: Fail-safe (use default config)
        slog.Warn("Using default rate limiting configuration")
        rateLimiter = apiutils.NewControlPlaneRateLimiterWithDefaults()
        
        // Option 2: Fail-closed (refuse to start)
        // return fmt.Errorf("cannot start API server: %w", err)
    }
    
    // Continue setup...
}
```

### 7.2 Runtime Errors

**Problem**: Panic in middleware

**Handling**:
```go
func (rl *ControlPlaneRateLimiter) Middleware(next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        // Recover from panics
        defer func() {
            if err := recover(); err != nil {
                slog.Error("Panic in rate limiter middleware",
                    "error", err,
                    "endpoint", r.URL.Path,
                )
                
                // Return 500 Internal Server Error
                http.Error(w, "Internal Server Error", http.StatusInternalServerError)
            }
        }()
        
        // Normal middleware logic...
        clientIP := getClientIP(r)
        endpoint := fmt.Sprintf("%s:%s", r.Method, r.URL.Path)
        
        if !rl.allow(clientIP, endpoint) {
            w.WriteHeader(http.StatusTooManyRequests)
            return
        }
        
        next.ServeHTTP(w, r)
    })
}
```

### 7.3 Memory Errors

**Problem**: Unbounded memory growth (limiter map)

**Handling**: Cleanup goroutine (see [02_ARCHITECTURE.md](./02_ARCHITECTURE.md))

```go
func (rl *ControlPlaneRateLimiter) StartCleanup() {
    ticker := time.NewTicker(time.Duration(rl.config.CleanupInterval) * time.Second)
    defer ticker.Stop()
    
    for range ticker.C {
        rl.cleanupIdleLimiters()
    }
}

func (rl *ControlPlaneRateLimiter) cleanupIdleLimiters() {
    rl.mu.Lock()
    defer rl.mu.Unlock()
    
    now := time.Now()
    idleTimeout := time.Duration(rl.config.IdleTimeout) * time.Second
    removedCount := 0
    
    for key, entry := range rl.limiters {
        if now.Sub(entry.lastUsed) > idleTimeout {
            delete(rl.limiters, key)
            removedCount++
        }
    }
    
    rl.metrics.ActiveLimiters.Set(float64(len(rl.limiters)))
    
    if removedCount > 0 {
        slog.Debug("Cleaned up idle rate limiters",
            "removed", removedCount,
            "remaining", len(rl.limiters),
        )
    }
}
```

---

## 8. Integration Checklist

### Pre-Deployment
- [ ] Configuration file created at `/etc/loxilb/api-rate-limits.yaml`
- [ ] Configuration validated (`validateConfig()`)
- [ ] Whitelist IPs configured (localhost, monitoring)
- [ ] Endpoint limits reviewed (auth endpoints = 5/sec, others = 10/sec)

### Code Integration
- [ ] `pkg/api/ratelimit.go` created
- [ ] `api/api.go` modified to wrap router with middleware
- [ ] Prometheus metrics registered
- [ ] Cleanup goroutine started

### Testing
- [ ] Unit tests pass (`go test ./pkg/api/...`)
- [ ] Integration tests pass (`bash test_api_rate_limiting.sh`)
- [ ] Manual testing: `curl` burst requests
- [ ] Metrics visible at `http://localhost:11111/metrics`

### Deployment
- [ ] Deploy to staging environment
- [ ] Monitor Prometheus metrics (block rate, false positives)
- [ ] Gradual rollout (log-only mode → enforce mode)
- [ ] Production deployment

### Post-Deployment
- [ ] Set up Grafana dashboard (request rate, block rate, latency)
- [ ] Set up Prometheus alerts (high block rate, memory leak)
- [ ] Document runbook for false positive handling
- [ ] Audit logs reviewed monthly

---

**Status**: ✅ Integration Complete  
**Next**: [04_IMPLEMENTATION.md](./04_IMPLEMENTATION.md) - Complete Code Implementation

Fighting! 💪🛡️
