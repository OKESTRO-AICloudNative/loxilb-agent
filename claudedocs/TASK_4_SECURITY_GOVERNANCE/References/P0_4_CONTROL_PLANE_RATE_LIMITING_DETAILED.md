# P0-4: Control Plane Rate Limiting (Detailed Implementation)

**Priority:** 🔴 CRITICAL  
**Sprint:** Sprint 2 (Weeks 3-4)  
**Effort:** 1 week  
**Dependencies:** None (parallel with P0-3)  
**Status:** READY FOR IMPLEMENTATION

---

## ✅ Architecture Note: Control Plane (Go) Implementation

**This feature is CORRECTLY implemented in Go** because:
1. **Control plane protection** - Protects loxilb's management API (not data plane)
2. **Not in proxy path** - Rate limits API calls (POST /config/loadbalancer), not proxied HTTP traffic
3. **Management operation** - DDoS protection for configuration API is a control plane concern

**Data plane (C)** - P0-2 handles data plane rate limiting (token-based, per inference request)  
**Control plane (Go)** - This document handles API rate limiting (request-based, per API call)

**Key Distinction**:
- **P0-2 (C)**: Rate limits AI inference requests (100K+ RPS requirement)
- **P0-4 (Go)**: Rate limits loxilb API calls (~100 RPS typical)

**See**: [COMPREHENSIVE_SECURITY_ENHANCEMENT_PLAN.md](./COMPREHENSIVE_SECURITY_ENHANCEMENT_PLAN.md) for architecture clarification.

---

## 📋 Overview

### Objective

Protect loxilb **control plane APIs** from DDoS attacks and abuse. Enforce per-IP and per-endpoint rate limits to ensure API availability.

### Attack Scenarios

**Scenario 1: DDoS Attack**
```bash
# Attacker floods API with 10,000 requests/second
for i in {1..10000}; do
  curl -X POST http://loxilb:11111/netlox/v1/config/loadbalancer \
    -d '{"serviceArguments": {...}}'
done

# WITHOUT rate limiting:
# ❌ loxilb CPU saturated
# ❌ Legitimate users cannot access API
# ❌ Database locked (SQLite)

# WITH rate limiting:
# ✅ Excess requests blocked (HTTP 429)
# ✅ Legitimate users unaffected
# ✅ API remains responsive
```

**Scenario 2: Brute Force Login**
```bash
# Attacker tries 1000 passwords
for password in $(cat passwords.txt); do
  curl -X POST http://loxilb:11111/auth/login \
    -d "{\"username\": \"admin\", \"password\": \"$password\"}"
done

# WITHOUT rate limiting:
# ❌ Attacker can try unlimited passwords
# ❌ Account compromise likely

# WITH rate limiting:
# ✅ Blocked after 10 attempts
# ✅ Account safe
```

### Business Value

- **API Availability** - Prevent DDoS from disrupting service
- **Security** - Prevent brute force attacks
- **Fair Usage** - Prevent single user monopolizing API

---

## 🏗️ Architecture

### Component Diagram

```
┌─────────────────────────────────────────────────────────────┐
│           Control Plane Rate Limiting Architecture          │
└─────────────────────────────────────────────────────────────┘

Layer 1: Rate Limiter (Core Logic)
┌──────────────────────────────────────────────────────────────┐
│  ControlPlaneRateLimiter (pkg/api/ratelimit.go)             │
│  ├─ Middleware(next http.Handler) → http.Handler            │
│  ├─ Allow(clientIP, endpoint) → bool                        │
│  ├─ Algorithm: Token bucket (golang.org/x/time/rate)        │
│  └─ Storage: In-memory (per loxilb instance)                │
│                                                               │
│  Per-IP Limits:                                              │
│  ├─ Default: 100 req/sec                                     │
│  └─ Burst: 200 requests (allow temporary spikes)            │
│                                                               │
│  Per-Endpoint Limits:                                        │
│  ├─ POST /config/loadbalancer: 10 req/sec                   │
│  ├─ DELETE /config/loadbalancer: 5 req/sec                  │
│  ├─ GET /config/loadbalancer: 100 req/sec (read-heavy)      │
│  └─ POST /auth/login: 5 req/sec (prevent brute force)       │
└──────────────────────────────────────────────────────────────┘

Layer 2: IP Extraction
┌──────────────────────────────────────────────────────────────┐
│  getClientIP(r *http.Request) → string                       │
│  ├─ X-Forwarded-For header (if behind proxy)                │
│  ├─ X-Real-IP header                                         │
│  └─ Fallback: r.RemoteAddr                                   │
└──────────────────────────────────────────────────────────────┘

Layer 3: Metrics
┌──────────────────────────────────────────────────────────────┐
│  Prometheus Metrics                                          │
│  ├─ loxilb_api_requests_total{endpoint, result}             │
│  ├─ loxilb_api_ratelimit_blocked_total{endpoint, ip}        │
│  └─ loxilb_api_request_duration_seconds{endpoint}           │
└──────────────────────────────────────────────────────────────┘

Layer 4: Configuration
┌──────────────────────────────────────────────────────────────┐
│  Config File (/etc/loxilb/api-rate-limits.yaml)             │
│  ├─ Per-endpoint limits                                      │
│  ├─ Global per-IP limit                                      │
│  └─ Whitelist IPs (no rate limiting)                         │
└──────────────────────────────────────────────────────────────┘
```

### Request Flow

```
Incoming API Request
  ↓
┌────────────────────────────────────────────────────┐
│ 1. Extract Client IP                               │
│    - Check X-Forwarded-For header                  │
│    - Fallback to RemoteAddr                        │
│    - Result: 192.168.1.100                         │
└────────────────────────────────────────────────────┘
  ↓
┌────────────────────────────────────────────────────┐
│ 2. Check IP Whitelist                              │
│    - Is IP in whitelist? NO                        │
│    - Proceed to rate limiting                      │
└────────────────────────────────────────────────────┘
  ↓
┌────────────────────────────────────────────────────┐
│ 3. Get Rate Limiter for IP+Endpoint                │
│    - Key: "192.168.1.100:POST:/config/loadbalancer"│
│    - Limit: 10 req/sec                             │
│    - Burst: 20 requests                            │
│    - Create if not exists                          │
└────────────────────────────────────────────────────┘
  ↓
┌────────────────────────────────────────────────────┐
│ 4. Check Token Bucket                              │
│    - Available tokens: 5                           │
│    - Requested: 1 token                            │
│    - Result: ✅ ALLOWED (4 tokens remaining)       │
│    - Latency: ~10μs (in-memory)                    │
└────────────────────────────────────────────────────┘
  ↓
┌────────────────────────────────────────────────────┐
│ 5. Record Metrics                                   │
│    - loxilb_api_requests_total{result="allowed"}++  │
└────────────────────────────────────────────────────┘
  ↓
┌────────────────────────────────────────────────────┐
│ 6. Forward to API Handler                          │
│    - Process LB rule creation                      │
└────────────────────────────────────────────────────┘
```

### Over-Limit Flow

```
Incoming API Request (11th request in 1 second)
  ↓
Extract Client IP: 192.168.1.100
  ↓
Get Rate Limiter: "192.168.1.100:POST:/config/loadbalancer"
  - Limit: 10 req/sec
  - Burst: 20
  - Used in last second: 10 requests
  ↓
Check Token Bucket:
  - Available tokens: 0
  - Requested: 1 token
  - Result: ❌ RATE LIMIT EXCEEDED
  ↓
Record Metrics:
  - loxilb_api_ratelimit_blocked_total{endpoint="POST:/config/loadbalancer", ip="192.168.1.100"}++
  ↓
Return HTTP 429 Too Many Requests
{
  "error": {
    "message": "Too many requests. Please try again later.",
    "type": "rate_limit_error",
    "code": "rate_limit_exceeded"
  },
  "rate_limit": {
    "limit": 10,
    "remaining": 0,
    "reset": 1699123457
  }
}
  ↓
Add Retry-After header: "1" (retry in 1 second)
```

---

## 💻 Implementation Details

### 1. Rate Limiter (`pkg/api/ratelimit.go`)

```go
// pkg/api/ratelimit.go (NEW FILE - 450 lines)

package api

import (
    "fmt"
    "net"
    "net/http"
    "strings"
    "sync"
    "time"
    
    "golang.org/x/time/rate"
    "github.com/prometheus/client_golang/prometheus"
    "github.com/prometheus/client_golang/prometheus/promauto"
    tk "github.com/loxilb-io/loxilbdoc/pkg/tk"
)

// ControlPlaneRateLimiter protects API from DDoS
type ControlPlaneRateLimiter struct {
    // Per-IP per-endpoint rate limiters
    limiters map[string]*rate.Limiter
    mu       sync.RWMutex
    
    // Configuration
    config   *RateLimitConfig
    
    // Metrics
    metrics  *RateLimitMetrics
}

type RateLimitConfig struct {
    // Per-endpoint limits (requests/sec)
    EndpointLimits map[string]float64
    
    // Burst capacity (allow temporary spikes)
    BurstMultiplier float64
    
    // Global per-IP limit (fallback for unconfigured endpoints)
    DefaultPerIPLimit float64
    
    // IP whitelist (no rate limiting)
    WhitelistIPs []string
}

type RateLimitMetrics struct {
    requestsTotal    *prometheus.CounterVec
    blockedTotal     *prometheus.CounterVec
    activeLimiters   prometheus.Gauge
}

// DefaultRateLimitConfig provides sensible defaults
var DefaultRateLimitConfig = &RateLimitConfig{
    EndpointLimits: map[string]float64{
        // Write operations (expensive, low limit)
        "POST:/netlox/v1/config/loadbalancer":   10.0,
        "PUT:/netlox/v1/config/loadbalancer":    10.0,
        "DELETE:/netlox/v1/config/loadbalancer": 5.0,
        "POST:/netlox/v1/config/firewall":       20.0,
        "DELETE:/netlox/v1/config/firewall":     10.0,
        
        // Read operations (cheap, high limit)
        "GET:/netlox/v1/config/loadbalancer":    100.0,
        "GET:/netlox/v1/config/firewall":        100.0,
        "GET:/netlox/v1/config/status":          200.0,
        
        // Authentication (prevent brute force)
        "POST:/auth/login":                      5.0,
        "POST:/auth/refresh":                    20.0,
        
        // Tenant management (admin only, rare)
        "POST:/netlox/v1/config/tenant":         2.0,
        "DELETE:/netlox/v1/config/tenant":       1.0,
    },
    BurstMultiplier:   2.0,   // Allow 2x burst
    DefaultPerIPLimit: 100.0, // 100 req/sec default
    WhitelistIPs:      []string{
        "127.0.0.1",    // Localhost
        "::1",          // IPv6 localhost
    },
}

// NewControlPlaneRateLimiter creates rate limiter
func NewControlPlaneRateLimiter(config *RateLimitConfig) *ControlPlaneRateLimiter {
    if config == nil {
        config = DefaultRateLimitConfig
    }
    
    metrics := &RateLimitMetrics{
        requestsTotal: promauto.NewCounterVec(
            prometheus.CounterOpts{
                Name: "loxilb_api_requests_total",
                Help: "Total API requests",
            },
            []string{"endpoint", "method", "result"},
        ),
        blockedTotal: promauto.NewCounterVec(
            prometheus.CounterOpts{
                Name: "loxilb_api_ratelimit_blocked_total",
                Help: "Total requests blocked by rate limiting",
            },
            []string{"endpoint", "method", "client_ip"},
        ),
        activeLimiters: promauto.NewGauge(
            prometheus.GaugeOpts{
                Name: "loxilb_api_ratelimit_active_limiters",
                Help: "Number of active rate limiters",
            },
        ),
    }
    
    return &ControlPlaneRateLimiter{
        limiters: make(map[string]*rate.Limiter),
        config:   config,
        metrics:  metrics,
    }
}

// Middleware wraps HTTP handler with rate limiting
func (rl *ControlPlaneRateLimiter) Middleware(next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        // Extract client IP
        clientIP := getClientIP(r)
        
        // Check whitelist
        if rl.isWhitelisted(clientIP) {
            next.ServeHTTP(w, r)
            return
        }
        
        // Get endpoint key
        endpoint := rl.getEndpointKey(r)
        
        // Check rate limit
        if !rl.allow(clientIP, endpoint) {
            // Record metrics
            rl.metrics.blockedTotal.WithLabelValues(
                endpoint, r.Method, clientIP,
            ).Inc()
            
            tk.LogIt(tk.LogWarning, "[API-RateLimit] Blocked %s %s from %s\n", 
                r.Method, r.URL.Path, clientIP)
            
            // Return 429 Too Many Requests
            w.Header().Set("Content-Type", "application/json")
            w.Header().Set("Retry-After", "1")  // Retry after 1 second
            w.WriteHeader(http.StatusTooManyRequests)
            
            w.Write([]byte(`{
                "error": {
                    "message": "Too many requests. Please try again later.",
                    "type": "rate_limit_error",
                    "code": "rate_limit_exceeded"
                }
            }`))
            return
        }
        
        // Record metrics
        rl.metrics.requestsTotal.WithLabelValues(
            endpoint, r.Method, "allowed",
        ).Inc()
        
        // Forward to handler
        next.ServeHTTP(w, r)
    })
}

// allow checks if request is allowed (token bucket algorithm)
func (rl *ControlPlaneRateLimiter) allow(clientIP, endpoint string) bool {
    limiter := rl.getLimiter(clientIP, endpoint)
    return limiter.Allow()
}

// getLimiter gets or creates rate limiter for IP+endpoint
func (rl *ControlPlaneRateLimiter) getLimiter(clientIP, endpoint string) *rate.Limiter {
    key := fmt.Sprintf("%s:%s", clientIP, endpoint)
    
    // Fast path: read lock
    rl.mu.RLock()
    limiter, exists := rl.limiters[key]
    rl.mu.RUnlock()
    
    if exists {
        return limiter
    }
    
    // Slow path: write lock
    rl.mu.Lock()
    defer rl.mu.Unlock()
    
    // Double-check (another goroutine may have created it)
    limiter, exists = rl.limiters[key]
    if exists {
        return limiter
    }
    
    // Get limit for endpoint
    limit := rl.getEndpointLimit(endpoint)
    
    // Calculate burst capacity
    burst := int(limit * rl.config.BurstMultiplier)
    if burst < 1 {
        burst = 1
    }
    
    // Create new limiter
    limiter = rate.NewLimiter(rate.Limit(limit), burst)
    rl.limiters[key] = limiter
    
    // Update metrics
    rl.metrics.activeLimiters.Set(float64(len(rl.limiters)))
    
    tk.LogIt(tk.LogDebug, "[API-RateLimit] Created limiter for %s: %.1f req/sec, burst=%d\n", 
        key, limit, burst)
    
    return limiter
}

// getEndpointLimit returns rate limit for endpoint
func (rl *ControlPlaneRateLimiter) getEndpointLimit(endpoint string) float64 {
    if limit, exists := rl.config.EndpointLimits[endpoint]; exists {
        return limit
    }
    return rl.config.DefaultPerIPLimit
}

// getEndpointKey creates unique key for endpoint
func (rl *ControlPlaneRateLimiter) getEndpointKey(r *http.Request) string {
    return fmt.Sprintf("%s:%s", r.Method, r.URL.Path)
}

// isWhitelisted checks if IP is whitelisted
func (rl *ControlPlaneRateLimiter) isWhitelisted(ip string) bool {
    for _, whiteIP := range rl.config.WhitelistIPs {
        if ip == whiteIP {
            return true
        }
    }
    return false
}

// CleanupIdleLimiters removes inactive limiters (memory optimization)
func (rl *ControlPlaneRateLimiter) CleanupIdleLimiters(maxAge time.Duration) {
    ticker := time.NewTicker(5 * time.Minute)
    defer ticker.Stop()
    
    for range ticker.C {
        rl.mu.Lock()
        
        // Count limiters to remove
        removed := 0
        
        for key, limiter := range rl.limiters {
            // If limiter has full tokens (not used recently), remove it
            if limiter.Tokens() >= float64(limiter.Burst()) {
                delete(rl.limiters, key)
                removed++
            }
        }
        
        if removed > 0 {
            tk.LogIt(tk.LogDebug, "[API-RateLimit] Cleaned up %d idle limiters\n", removed)
            rl.metrics.activeLimiters.Set(float64(len(rl.limiters)))
        }
        
        rl.mu.Unlock()
    }
}

// getClientIP extracts client IP from request
func getClientIP(r *http.Request) string {
    // Try X-Forwarded-For (if behind proxy/load balancer)
    xff := r.Header.Get("X-Forwarded-For")
    if xff != "" {
        // X-Forwarded-For can be "client, proxy1, proxy2"
        // Take first IP (original client)
        ips := strings.Split(xff, ",")
        if len(ips) > 0 {
            return strings.TrimSpace(ips[0])
        }
    }
    
    // Try X-Real-IP (alternative header)
    xri := r.Header.Get("X-Real-IP")
    if xri != "" {
        return xri
    }
    
    // Fallback to RemoteAddr
    // RemoteAddr format: "IP:port" or "[IPv6]:port"
    host, _, err := net.SplitHostPort(r.RemoteAddr)
    if err != nil {
        return r.RemoteAddr
    }
    
    return host
}
```

### 2. Integration with API Server (`api/api.go`)

```go
// api/api.go (MODIFY EXISTING)

package api

import (
    "net/http"
    
    "github.com/loxilb-io/loxilb/pkg/api"
    "github.com/loxilb-io/loxilb/api/restapi"
)

func StartAPIServer(addr string) error {
    // Initialize rate limiter
    rateLimiter := api.NewControlPlaneRateLimiter(nil)  // Use defaults
    
    // Start cleanup goroutine
    go rateLimiter.CleanupIdleLimiters(10 * time.Minute)
    
    // Setup Swagger API
    swaggerAPI := restapi.NewLoxilbAPI(swaggerSpec)
    
    // Configure API handlers
    configureAPI(swaggerAPI)
    
    // Get base handler
    handler := swaggerAPI.Serve(nil)
    
    // Wrap with rate limiting middleware
    rateLimitedHandler := rateLimiter.Middleware(handler)
    
    // Start server
    tk.LogIt(tk.LogInfo, "[API] Starting API server on %s (rate limiting enabled)\n", addr)
    
    return http.ListenAndServe(addr, rateLimitedHandler)
}
```

### 3. Configuration File (`/etc/loxilb/api-rate-limits.yaml`)

```yaml
api_rate_limiting:
  enabled: true
  
  # Per-endpoint limits (requests per second)
  endpoint_limits:
    # Write operations (create/update/delete)
    "POST:/netlox/v1/config/loadbalancer": 10.0
    "PUT:/netlox/v1/config/loadbalancer": 10.0
    "DELETE:/netlox/v1/config/loadbalancer": 5.0
    
    "POST:/netlox/v1/config/firewall": 20.0
    "DELETE:/netlox/v1/config/firewall": 10.0
    
    # Read operations (list/get)
    "GET:/netlox/v1/config/loadbalancer": 100.0
    "GET:/netlox/v1/config/firewall": 100.0
    "GET:/netlox/v1/config/status": 200.0
    
    # Authentication (prevent brute force)
    "POST:/auth/login": 5.0
    "POST:/auth/refresh": 20.0
    
    # Admin operations
    "POST:/netlox/v1/config/tenant": 2.0
    "DELETE:/netlox/v1/config/tenant": 1.0
  
  # Burst capacity (multiplier of rate limit)
  burst_multiplier: 2.0
  
  # Default limit for unconfigured endpoints
  default_per_ip_limit: 100.0
  
  # IP whitelist (no rate limiting)
  whitelist_ips:
    - "127.0.0.1"
    - "::1"
    - "10.0.0.0/8"  # Internal network (trusted)
```

---

## 🧪 Testing Strategy

### Unit Tests

```go
// pkg/api/ratelimit_test.go

package api

import (
    "net/http"
    "net/http/httptest"
    "testing"
    "time"
    
    "github.com/stretchr/testify/assert"
)

func TestControlPlaneRateLimiter_Allow(t *testing.T) {
    config := &RateLimitConfig{
        EndpointLimits: map[string]float64{
            "POST:/test": 10.0,  // 10 req/sec
        },
        BurstMultiplier:   2.0,
        DefaultPerIPLimit: 100.0,
    }
    
    rl := NewControlPlaneRateLimiter(config)
    
    // Test: First 20 requests should succeed (burst=20)
    for i := 0; i < 20; i++ {
        allowed := rl.allow("192.168.1.1", "POST:/test")
        assert.True(t, allowed, "Request %d should be allowed", i+1)
    }
    
    // Test: 21st request should be blocked
    allowed := rl.allow("192.168.1.1", "POST:/test")
    assert.False(t, allowed, "Request 21 should be blocked")
}

func TestControlPlaneRateLimiter_Middleware(t *testing.T) {
    config := &RateLimitConfig{
        EndpointLimits: map[string]float64{
            "POST:/test": 1.0,  // 1 req/sec
        },
        BurstMultiplier:   1.0,
        DefaultPerIPLimit: 100.0,
    }
    
    rl := NewControlPlaneRateLimiter(config)
    
    handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        w.WriteHeader(http.StatusOK)
    })
    
    middleware := rl.Middleware(handler)
    
    // Test: First request succeeds
    req1 := httptest.NewRequest("POST", "/test", nil)
    req1.RemoteAddr = "192.168.1.1:12345"
    w1 := httptest.NewRecorder()
    
    middleware.ServeHTTP(w1, req1)
    assert.Equal(t, http.StatusOK, w1.Code)
    
    // Test: Second request (immediate) should be blocked
    req2 := httptest.NewRequest("POST", "/test", nil)
    req2.RemoteAddr = "192.168.1.1:12346"
    w2 := httptest.NewRecorder()
    
    middleware.ServeHTTP(w2, req2)
    assert.Equal(t, http.StatusTooManyRequests, w2.Code)
}

func TestControlPlaneRateLimiter_Whitelist(t *testing.T) {
    config := &RateLimitConfig{
        EndpointLimits: map[string]float64{
            "POST:/test": 1.0,
        },
        BurstMultiplier:   1.0,
        DefaultPerIPLimit: 100.0,
        WhitelistIPs:      []string{"127.0.0.1"},
    }
    
    rl := NewControlPlaneRateLimiter(config)
    
    handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        w.WriteHeader(http.StatusOK)
    })
    
    middleware := rl.Middleware(handler)
    
    // Test: Whitelisted IP bypasses rate limiting
    for i := 0; i < 100; i++ {
        req := httptest.NewRequest("POST", "/test", nil)
        req.RemoteAddr = "127.0.0.1:12345"
        w := httptest.NewRecorder()
        
        middleware.ServeHTTP(w, req)
        assert.Equal(t, http.StatusOK, w.Code)
    }
}
```

### Integration Tests

```bash
#!/bin/bash
# test_api_rate_limiting.sh

set -e

LOXILB_URL="http://localhost:11111"

echo "=== API Rate Limiting Test ==="

# 1. Test: Normal traffic (should succeed)
echo "[TEST 1] Normal traffic (5 req/sec)..."
for i in {1..5}; do
  HTTP_CODE=$(curl -s -o /dev/null -w "%{http_code}" \
    -X GET $LOXILB_URL/netlox/v1/config/status)
  
  if [ "$HTTP_CODE" -ne 200 ]; then
    echo "❌ FAIL: Normal request blocked (HTTP $HTTP_CODE)"
    exit 1
  fi
  
  sleep 0.2  # 200ms between requests = 5 req/sec
done
echo "✅ PASS: Normal traffic allowed"

# 2. Test: Burst traffic (should allow burst, then block)
echo "[TEST 2] Burst traffic (100 requests immediately)..."
BLOCKED=0
ALLOWED=0

for i in {1..100}; do
  HTTP_CODE=$(curl -s -o /dev/null -w "%{http_code}" \
    -X POST $LOXILB_URL/auth/login \
    -d '{"username": "test", "password": "wrong"}')
  
  if [ "$HTTP_CODE" -eq 429 ]; then
    ((BLOCKED++))
  else
    ((ALLOWED++))
  fi
done

echo "Allowed: $ALLOWED, Blocked: $BLOCKED"

if [ "$BLOCKED" -lt 80 ]; then
  echo "❌ FAIL: Rate limiting too lenient (only $BLOCKED/100 blocked)"
  exit 1
fi

echo "✅ PASS: Burst blocked ($BLOCKED/100 requests)"

# 3. Test: Different IPs (should be independent)
echo "[TEST 3] Multiple IPs (independent rate limits)..."

# IP 1: Exceed limit
for i in {1..20}; do
  curl -s -o /dev/null -X POST $LOXILB_URL/auth/login \
    -H "X-Forwarded-For: 192.168.1.1" \
    -d '{"username": "test", "password": "wrong"}'
done

# IP 2: Should still work
HTTP_CODE=$(curl -s -o /dev/null -w "%{http_code}" \
  -X POST $LOXILB_URL/auth/login \
  -H "X-Forwarded-For: 192.168.1.2" \
  -d '{"username": "test", "password": "wrong"}')

if [ "$HTTP_CODE" -eq 429 ]; then
  echo "❌ FAIL: IP 2 blocked when only IP 1 exceeded quota"
  exit 1
fi

echo "✅ PASS: Per-IP isolation works"

# 4. Test: Rate limit reset after 1 second
echo "[TEST 4] Rate limit reset (wait 1 second)..."

# Exceed limit
for i in {1..10}; do
  curl -s -o /dev/null -X POST $LOXILB_URL/auth/login \
    -d '{"username": "test", "password": "wrong"}'
done

# Verify blocked
HTTP_CODE=$(curl -s -o /dev/null -w "%{http_code}" \
  -X POST $LOXILB_URL/auth/login \
  -d '{"username": "test", "password": "wrong"}')

if [ "$HTTP_CODE" -ne 429 ]; then
  echo "❌ FAIL: Should be blocked after 10 requests"
  exit 1
fi

# Wait for reset
sleep 1

# Should work again
HTTP_CODE=$(curl -s -o /dev/null -w "%{http_code}" \
  -X POST $LOXILB_URL/auth/login \
  -d '{"username": "test", "password": "wrong"}')

if [ "$HTTP_CODE" -eq 429 ]; then
  echo "❌ FAIL: Still blocked after 1 second"
  exit 1
fi

echo "✅ PASS: Rate limit reset works"

echo ""
echo "=== ✅ ALL TESTS PASSED ==="
```

### Load Tests

```bash
# DDoS simulation: 1000 req/sec for 30 seconds
wrk -t12 -c400 -d30s \
  --latency \
  http://localhost:11111/netlox/v1/config/status

# Expected results:
# - Non-2xx responses: >90% (blocked by rate limiting)
# - API remains responsive (P99 latency <100ms)
# - Legitimate traffic (from different IP) unaffected
```

---

## 📊 Success Metrics

| Metric | Target | Measurement |
|--------|--------|-------------|
| **DDoS Protection** | Block >90% of flood | Load testing |
| **Legitimate Traffic Impact** | <1% false positives | Monitor metrics |
| **Latency Overhead** | <100μs | Benchmark |
| **Memory Usage** | <10MB for 10K IPs | Profile |

---

## 📚 Documentation Deliverables

1. **Operator Guide:** "API Rate Limiting Configuration" (`docs/security/api-rate-limiting.md`)
2. **Troubleshooting:** "Rate Limiting Issues" (`docs/troubleshooting/rate-limiting.md`)

---

## 🚀 Deployment Checklist

- [ ] `pkg/api/ratelimit.go` implemented
- [ ] Middleware integrated with API server
- [ ] Configuration file deployed (`/etc/loxilb/api-rate-limits.yaml`)
- [ ] Prometheus metrics exposed
- [ ] Unit tests passing
- [ ] Integration tests passing
- [ ] Load tests passing (DDoS simulation)
- [ ] Documentation completed

---

**Status:** ✅ READY FOR IMPLEMENTATION  
**Phase 0 Complete!** All 4 critical features documented.

Fighting! 💪🚀
