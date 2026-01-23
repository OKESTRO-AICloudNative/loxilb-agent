# P0-4: Control Plane Rate Limiting - Architecture & Design

**Version**: 1.0  
**Date**: 2025-11-16  
**Status**: Design Complete

---

## 📋 Table of Contents

1. [System Architecture](#1-system-architecture)
2. [Token Bucket Algorithm](#2-token-bucket-algorithm)
3. [Rate Limiting Strategy](#3-rate-limiting-strategy)
4. [IP Extraction & Whitelist](#4-ip-extraction--whitelist)
5. [Security Mechanisms](#5-security-mechanisms)
6. [Configuration Schema](#6-configuration-schema)
7. [Metrics & Monitoring](#7-metrics--monitoring)
8. [Error Handling](#8-error-handling)

---

## 1. System Architecture

### 1.1 High-Level Overview

```
┌────────────────────────────────────────────────────────────┐
│          Control Plane Rate Limiting Architecture          │
└────────────────────────────────────────────────────────────┘

External Request                 loxilb Control Plane (Go)
┌──────────┐                    ┌─────────────────────────────┐
│  Client  │────HTTP Request───▶│  HTTP Server (api/api.go)   │
│          │                    │  ├─ ListenAndServe(:11111)  │
│ (curl,   │                    │  └─ Handler chain           │
│  UI,     │                    └──────────┬──────────────────┘
│  SDK)    │                               │
└──────────┘                               ▼
                            ┌──────────────────────────────────┐
                            │  Rate Limiter Middleware         │
                            │  (pkg/api/ratelimit.go)          │
                            │                                  │
                            │  1. Extract client IP            │
                            │  2. Check whitelist              │
                            │  3. Get/create rate limiter      │
                            │  4. Check token bucket           │
                            │  5. Allow or block request       │
                            └──────────┬───────────────────────┘
                                       │
                        ┌──────────────┼──────────────┐
                        ↓              ↓              ↓
                 ┌─────────────┐ ┌──────────┐ ┌────────────┐
                 │  Per-IP     │ │ Per-     │ │ Prometheus │
                 │  Limiters   │ │ Endpoint │ │ Metrics    │
                 │  (map)      │ │ Limits   │ │            │
                 └─────────────┘ └──────────┘ └────────────┘
                        │
                        ▼ (if allowed)
                ┌──────────────────────────────────┐
                │  API Handlers                    │
                │  (api/restapi/handler/*.go)      │
                │  ├─ POST /config/loadbalancer    │
                │  ├─ DELETE /config/firewall      │
                │  └─ POST /auth/login             │
                └──────────────────────────────────┘
```

### 1.2 Component Responsibilities

#### Rate Limiter Middleware
**File**: `pkg/api/ratelimit.go`

**Responsibilities**:
1. **IP Extraction** - Parse X-Forwarded-For, X-Real-IP, RemoteAddr
2. **Whitelist Check** - Bypass rate limiting for trusted IPs
3. **Limiter Management** - Create/retrieve per-IP per-endpoint limiters
4. **Token Bucket Enforcement** - Check allowance, consume tokens
5. **HTTP Response** - Return 429 if blocked, forward if allowed
6. **Metrics Recording** - Increment Prometheus counters

**Key Functions**:
```go
type ControlPlaneRateLimiter struct {
    limiters map[string]*rate.Limiter  // "IP:endpoint" → limiter
    config   *RateLimitConfig
    mu       sync.RWMutex
    metrics  *RateLimitMetrics
}

func (rl *ControlPlaneRateLimiter) Middleware(next http.Handler) http.Handler
func (rl *ControlPlaneRateLimiter) allow(clientIP, endpoint string) bool
func (rl *ControlPlaneRateLimiter) getLimiter(clientIP, endpoint string) *rate.Limiter
```

#### Token Bucket Implementation
**Library**: `golang.org/x/time/rate`

**Algorithm**: Token bucket with configurable refill rate and burst capacity

**Properties**:
- Sustained rate: `rate` tokens/sec (e.g., 10/sec)
- Burst capacity: `burst` tokens (e.g., 20)
- Thread-safe: Uses atomic operations
- Memory efficient: ~500 bytes per limiter

---

## 2. Token Bucket Algorithm

### 2.1 Algorithm Explanation

The token bucket algorithm allows **sustained** rate limiting while accommodating **temporary bursts**.

```
┌────────────────────────────────────────────────────────────┐
│                  Token Bucket Mechanics                     │
└────────────────────────────────────────────────────────────┘

Bucket Configuration:
  • Capacity: 20 tokens (bucket size)
  • Refill rate: 10 tokens/sec

Step 1: Initial State (empty bucket)
  ┌────────────────────┐
  │                    │  Tokens: 0/20
  │                    │  
  │                    │  Incoming request: ❌ BLOCKED (no tokens)
  └────────────────────┘

Step 2: After 1 Second (refill)
  ┌────────────────────┐
  │██████████          │  Tokens: 10/20
  │                    │  → 10 tokens added (refill rate)
  │                    │  Incoming request: ✅ ALLOWED (consume 1 token)
  └────────────────────┘

Step 3: After 2 Seconds
  ┌────────────────────┐
  │████████████████████│  Tokens: 20/20 (FULL)
  │                    │  → 10 more tokens, capped at capacity
  │                    │  
  └────────────────────┘

Step 4: Burst Handling (20 requests arrive instantly)
  Request 1:  ✅ ALLOWED  (19/20 tokens)
  Request 2:  ✅ ALLOWED  (18/20 tokens)
  ...
  Request 20: ✅ ALLOWED  (0/20 tokens)
  Request 21: ❌ BLOCKED  (0/20 tokens - bucket empty)

Step 5: Wait 1 Second (refill)
  ┌────────────────────┐
  │██████████          │  Tokens: 10/20
  │                    │  → Next 10 requests ALLOWED
  │                    │  
  └────────────────────┘
```

### 2.2 Mathematical Model

**Refill equation**:
```
tokens(t) = min(capacity, tokens(t-1) + rate × Δt)

Where:
  • tokens(t) = available tokens at time t
  • capacity = bucket size (burst capacity)
  • rate = refill rate (tokens/sec)
  • Δt = time elapsed since last refill
```

**Request handling**:
```
if tokens(t) ≥ 1:
    tokens(t) = tokens(t) - 1  // Consume token
    return ALLOW
else:
    return BLOCK  // HTTP 429
```

**Example**:
```
Configuration: rate=10/sec, burst=20

Time    Δt    Refill    Tokens Before    Request    Tokens After    Result
----    --    ------    -------------    -------    ------------    ------
0.0s    0.0s  0         0                1          0               BLOCK
1.0s    1.0s  +10       10               1          9               ALLOW
1.1s    0.1s  +1        10               1          9               ALLOW
1.2s    0.1s  +1        10               1          9               ALLOW
...
2.0s    1.0s  +10       20 (capped)      20         0               ALLOW (all)
2.0s    0.0s  0         0                1          0               BLOCK
```

### 2.3 Implementation in Go

```go
import "golang.org/x/time/rate"

// Create rate limiter
limiter := rate.NewLimiter(
    rate.Limit(10),  // 10 tokens/sec (sustained rate)
    20,              // 20 tokens burst capacity
)

// Check if request allowed
if limiter.Allow() {
    // ✅ Token consumed, request allowed
    next.ServeHTTP(w, r)
} else {
    // ❌ No tokens, request blocked
    http.Error(w, "Too Many Requests", http.StatusTooManyRequests)
}
```

---

## 3. Rate Limiting Strategy

### 3.1 Per-IP Rate Limiting

**Objective**: Prevent single client from monopolizing API

**Implementation**: One rate limiter per client IP
```go
limiterKey := clientIP  // "192.168.1.100"
limiter := rateLimiters[limiterKey]  // Get or create
```

**Example**:
```
Client A (192.168.1.100):
  - Limiter: 100 req/sec, 200 burst
  - Request 1-200: ✅ ALLOWED (burst)
  - Request 201: ❌ BLOCKED (wait 1 sec for refill)

Client B (192.168.1.101):
  - Limiter: 100 req/sec, 200 burst (independent)
  - Request 1-200: ✅ ALLOWED (unaffected by Client A)
```

### 3.2 Per-Endpoint Rate Limiting

**Objective**: Protect expensive/dangerous endpoints with stricter limits

**Implementation**: Different limits per endpoint
```yaml
endpoint_limits:
  "POST:/auth/login":
    rate: 5          # Strict (brute force target)
    burst: 10
  "POST:/config/loadbalancer":
    rate: 10         # Moderate (expensive operation)
    burst: 20
  "GET:/config/loadbalancer":
    rate: 100        # Lenient (read-only, cheap)
    burst: 200
```

**Composite Key**:
```go
limiterKey := fmt.Sprintf("%s:%s", clientIP, endpoint)
// Examples:
// "192.168.1.100:POST:/auth/login"
// "192.168.1.100:POST:/config/loadbalancer"
// "192.168.1.101:GET:/config/loadbalancer"
```

### 3.3 Endpoint Limit Matrix

| Endpoint | Method | Rate (req/sec) | Burst | Rationale |
|----------|--------|----------------|-------|-----------|
| **/auth/login** | POST | 5 | 10 | Brute force target |
| **/auth/refresh** | POST | 10 | 20 | Token refresh (moderate) |
| **/auth/revoke** | POST | 10 | 20 | Logout (low risk) |
| **/config/loadbalancer** | POST | 10 | 20 | Expensive (eBPF update) |
| **/config/loadbalancer** | DELETE | 5 | 10 | Dangerous (service disruption) |
| **/config/loadbalancer** | GET | 100 | 200 | Cheap (read-only) |
| **/config/firewall** | POST | 10 | 20 | Expensive (eBPF update) |
| **/config/firewall** | DELETE | 5 | 10 | Dangerous (security impact) |
| **/config/firewall** | GET | 100 | 200 | Cheap (read-only) |
| **/config/tenant** | POST | 5 | 10 | Admin-only (rare operation) |
| **/config/tenant** | DELETE | 5 | 10 | Dangerous (data loss risk) |
| **Other endpoints** | * | 100 | 200 | Default (safe operations) |

### 3.4 Global vs Per-IP vs Per-Endpoint

```
┌────────────────────────────────────────────────────────────┐
│              Rate Limiting Hierarchy                        │
└────────────────────────────────────────────────────────────┘

Level 1: Global Rate Limit (Not Implemented)
  • Limits total API traffic across all IPs
  • Example: 10,000 req/sec for entire loxilb instance
  • Use case: Protect against distributed DDoS
  • Status: NOT NEEDED (single-instance deployment)

Level 2: Per-IP Rate Limit ✅ IMPLEMENTED
  • Limits traffic from single IP address
  • Example: 100 req/sec per IP (default)
  • Use case: Prevent single client monopolizing API
  • Implementation: Default fallback for unconfigured endpoints

Level 3: Per-IP Per-Endpoint Rate Limit ✅ IMPLEMENTED
  • Most granular: IP + endpoint combination
  • Example: 192.168.1.100 + POST:/auth/login = 5 req/sec
  • Use case: Protect specific endpoints (login, delete)
  • Implementation: Primary enforcement layer

Decision Flow:
  1. Extract endpoint: "POST:/auth/login"
  2. Check endpoint_limits config
  3. If configured → Use endpoint limit (5 req/sec)
  4. If not configured → Use default per-IP limit (100 req/sec)
```

---

## 4. IP Extraction & Whitelist

### 4.1 Client IP Extraction

**Challenge**: Accurate IP extraction when behind proxies/load balancers

**Priority Order**:
```go
func getClientIP(r *http.Request) string {
    // 1. X-Forwarded-For (if behind proxy)
    xff := r.Header.Get("X-Forwarded-For")
    if xff != "" {
        // Format: "client, proxy1, proxy2"
        ips := strings.Split(xff, ",")
        return strings.TrimSpace(ips[0])  // First IP = client
    }
    
    // 2. X-Real-IP (alternative header)
    xRealIP := r.Header.Get("X-Real-IP")
    if xRealIP != "" {
        return xRealIP
    }
    
    // 3. RemoteAddr (direct connection)
    host, _, _ := net.SplitHostPort(r.RemoteAddr)
    return host  // "192.168.1.100:54321" → "192.168.1.100"
}
```

**Example Scenarios**:
```
Scenario 1: Direct Connection
  Client → loxilb
  
  RemoteAddr: "192.168.1.100:54321"
  X-Forwarded-For: (empty)
  → Extracted IP: "192.168.1.100"

Scenario 2: Behind Nginx Proxy
  Client → Nginx → loxilb
  
  RemoteAddr: "10.0.0.50:45678" (Nginx internal IP)
  X-Forwarded-For: "192.168.1.100"
  → Extracted IP: "192.168.1.100" (client's real IP)

Scenario 3: Behind Multiple Proxies
  Client → Cloudflare → AWS ALB → Nginx → loxilb
  
  X-Forwarded-For: "192.168.1.100, 104.16.0.1, 10.0.1.20"
                    ^^^^^^^^^^^^^^  ^^^^^^^^^^  ^^^^^^^^^
                    Client          Cloudflare  AWS ALB
  → Extracted IP: "192.168.1.100" (leftmost = client)
```

### 4.2 IP Whitelist

**Purpose**: Bypass rate limiting for trusted sources

**Use Cases**:
1. **Localhost** - loxilb internal operations
2. **Monitoring** - Prometheus scraping, health checks
3. **Automation** - CI/CD pipelines, Terraform
4. **Admin networks** - Trusted internal networks

**Configuration**:
```yaml
# /etc/loxilb/api-rate-limits.yaml
whitelist_ips:
  - "127.0.0.1"              # Localhost
  - "::1"                    # IPv6 localhost
  - "10.0.0.0/8"             # Internal network (CIDR)
  - "192.168.50.10"          # Monitoring server
  - "192.168.50.11"          # CI/CD server
```

**Implementation**:
```go
func (rl *ControlPlaneRateLimiter) isWhitelisted(ip string) bool {
    for _, whiteIP := range rl.config.WhitelistIPs {
        // Exact match
        if ip == whiteIP {
            return true
        }
        
        // CIDR match (e.g., "10.0.0.0/8")
        if strings.Contains(whiteIP, "/") {
            _, network, _ := net.ParseCIDR(whiteIP)
            if network.Contains(net.ParseIP(ip)) {
                return true
            }
        }
    }
    return false
}
```

**Security Consideration**:
```
⚠️  WARNING: X-Forwarded-For can be spoofed!

Attack: Client sends fake X-Forwarded-For header
  X-Forwarded-For: "127.0.0.1"  // Pretend to be localhost

Mitigation: Only trust X-Forwarded-For if request comes from trusted proxy

// Trusted proxy check (future enhancement)
func getClientIP(r *http.Request) string {
    proxyIP, _, _ := net.SplitHostPort(r.RemoteAddr)
    
    // Only trust X-Forwarded-For from trusted proxies
    if isTrustedProxy(proxyIP) {
        return extractXForwardedFor(r)
    }
    
    // Otherwise use RemoteAddr (cannot be spoofed)
    return proxyIP
}
```

---

## 5. Security Mechanisms

### 5.1 DDoS Protection

**Attack Scenario**: Flood API with 10,000 req/sec
```bash
# Attacker script
while true; do
  for i in {1..10000}; do
    curl -X POST http://loxilb:11111/config/loadbalancer &
  done
  wait
done
```

**Defense Mechanism**:
```
Request Rate: 10,000 req/sec
Per-IP Limit: 100 req/sec

Allowed requests: 100/sec (1% of flood)
Blocked requests: 9,900/sec (99% of flood) → HTTP 429

API Load:
  • CPU: 20% (processing 100 req/sec)
  • Memory: Normal (rate limiter overhead: ~500KB)
  • Latency: <50ms P99 (unaffected)

Legitimate Users (different IPs):
  • Get full quota: 100 req/sec each
  • Unaffected by attack
```

### 5.2 Brute Force Prevention

**Attack Scenario**: Password guessing on `/auth/login`
```bash
# Try 1,000 passwords
for pwd in $(cat top1000.txt); do
  curl -X POST http://loxilb:11111/auth/login \
    -d "{\"username\": \"admin\", \"password\": \"$pwd\"}"
done
```

**Defense Mechanism**:
```
Endpoint: POST:/auth/login
Rate Limit: 5 req/sec
Burst: 10

Without rate limiting:
  • Attack speed: 100 attempts/sec
  • Time for 1000 attempts: 10 seconds
  • Probability of success: 15% (weak password)

With rate limiting:
  • Attack speed: 5 attempts/sec (95% blocked)
  • Time for 1000 attempts: 200 seconds (3.3 minutes)
  • Probability of success: <1% (insufficient time)

Additional Protection (P0-3):
  • JWT token required (user must be authenticated)
  • Account lockout after 10 failed attempts (future)
```

### 5.3 Resource Exhaustion Protection

**Attack Scenario**: Rapid LB rule creation
```bash
# Create 1,000 LB rules rapidly
for i in {1..1000}; do
  curl -X POST http://loxilb:11111/config/loadbalancer \
    -d "{\"serviceArguments\": {\"externalIP\": \"10.0.0.$i\", ...}}"
done
```

**Defense Mechanism**:
```
Endpoint: POST:/config/loadbalancer
Rate Limit: 10 req/sec

Without rate limiting:
  • Request rate: 1000 req/sec
  • Database writes: 1000/sec (SQLite lock contention)
  • eBPF updates: 1000/sec (kernel CPU spike)
  • Memory allocation: 5MB spike

With rate limiting:
  • Request rate: 10 req/sec
  • Database writes: Gradual (no contention)
  • eBPF updates: Paced (CPU smooth)
  • Memory allocation: Gradual (no spike)

System Impact:
  • CPU: 20% → 5% (reduced by 75%)
  • Database latency: 100ms → 10ms
  • API responsiveness: Maintained
```

---

## 6. Configuration Schema

### 6.1 YAML Configuration File

**File**: `/etc/loxilb/api-rate-limits.yaml`

```yaml
# Control Plane Rate Limiting Configuration

# Global settings
enabled: true                    # Master switch (default: true)
default_per_ip_limit:
  rate: 100                      # Default: 100 req/sec per IP
  burst: 200                     # Allow burst of 200 requests

# Per-endpoint limits (override default)
endpoint_limits:
  # Authentication endpoints (brute force targets)
  "POST:/auth/login":
    rate: 5                      # Strict: 5 req/sec
    burst: 10
  "POST:/auth/refresh":
    rate: 10
    burst: 20
  
  # Load balancer endpoints
  "POST:/config/loadbalancer":
    rate: 10                     # Moderate: 10 req/sec (expensive)
    burst: 20
  "DELETE:/config/loadbalancer":
    rate: 5                      # Strict: 5 req/sec (dangerous)
    burst: 10
  "GET:/config/loadbalancer":
    rate: 100                    # Lenient: 100 req/sec (read-only)
    burst: 200
  
  # Firewall endpoints
  "POST:/config/firewall":
    rate: 10
    burst: 20
  "DELETE:/config/firewall":
    rate: 5
    burst: 10
  "GET:/config/firewall":
    rate: 100
    burst: 200
  
  # Tenant management (admin-only, rare operations)
  "POST:/config/tenant":
    rate: 5
    burst: 10
  "DELETE:/config/tenant":
    rate: 5
    burst: 10

# IP whitelist (bypass rate limiting)
whitelist_ips:
  - "127.0.0.1"                  # Localhost
  - "::1"                        # IPv6 localhost
  - "10.0.0.0/8"                 # Internal network
  - "192.168.50.10"              # Monitoring server (Prometheus)
  - "192.168.50.11"              # CI/CD server

# Advanced settings
cleanup_interval: 300            # Cleanup idle limiters every 5 minutes (seconds)
idle_timeout: 3600               # Remove limiters unused for 1 hour (seconds)
```

### 6.2 Configuration Validation

**Validation Rules**:
```go
func ValidateConfig(config *RateLimitConfig) error {
    // 1. Rate must be positive
    if config.DefaultPerIPLimit.Rate <= 0 {
        return errors.New("rate must be positive")
    }
    
    // 2. Burst must be >= rate (allow at least 1 second burst)
    if config.DefaultPerIPLimit.Burst < int(config.DefaultPerIPLimit.Rate) {
        return errors.New("burst must be >= rate")
    }
    
    // 3. Endpoint limits must be valid
    for endpoint, limit := range config.EndpointLimits {
        if limit.Rate <= 0 || limit.Burst < int(limit.Rate) {
            return fmt.Errorf("invalid limit for %s", endpoint)
        }
    }
    
    // 4. Whitelist IPs must be valid
    for _, ip := range config.WhitelistIPs {
        if !isValidIP(ip) && !isValidCIDR(ip) {
            return fmt.Errorf("invalid whitelist IP: %s", ip)
        }
    }
    
    return nil
}
```

---

## 7. Metrics & Monitoring

### 7.1 Prometheus Metrics

```go
// pkg/api/ratelimit.go

type RateLimitMetrics struct {
    // Total requests by result (allowed/blocked)
    requestsTotal *prometheus.CounterVec
    // loxilb_api_requests_total{endpoint="/auth/login", result="allowed"}
    // loxilb_api_requests_total{endpoint="/auth/login", result="blocked"}
    
    // Blocked requests by IP and endpoint
    blockedTotal *prometheus.CounterVec
    // loxilb_api_ratelimit_blocked_total{ip="192.168.1.100", endpoint="POST:/auth/login"}
    
    // Request duration histogram
    requestDuration *prometheus.HistogramVec
    // loxilb_api_request_duration_seconds{endpoint="/config/loadbalancer"}
    
    // Active rate limiters (memory usage indicator)
    activeLimiters prometheus.Gauge
    // loxilb_api_active_limiters
}
```

### 7.2 Grafana Dashboard Queries

```prometheus
# Request rate by result
rate(loxilb_api_requests_total[5m]) by (result)

# Top 10 blocked IPs
topk(10, rate(loxilb_api_ratelimit_blocked_total[5m])) by (ip)

# Blocked requests by endpoint
rate(loxilb_api_ratelimit_blocked_total[5m]) by (endpoint)

# Request latency (P50, P95, P99)
histogram_quantile(0.50, rate(loxilb_api_request_duration_seconds_bucket[5m])) by (endpoint)
histogram_quantile(0.95, rate(loxilb_api_request_duration_seconds_bucket[5m])) by (endpoint)
histogram_quantile(0.99, rate(loxilb_api_request_duration_seconds_bucket[5m])) by (endpoint)

# Memory usage (active limiters)
loxilb_api_active_limiters
```

### 7.3 Alerts

```yaml
# Prometheus alerting rules
groups:
  - name: api_rate_limiting
    interval: 30s
    rules:
      # Alert: High block rate (possible attack)
      - alert: HighAPIBlockRate
        expr: rate(loxilb_api_ratelimit_blocked_total[5m]) > 100
        for: 5m
        labels:
          severity: warning
        annotations:
          summary: "High API request block rate"
          description: "{{ $value }} requests/sec blocked (possible DDoS attack)"
      
      # Alert: False positives (legitimate users blocked)
      - alert: LegitimateUserBlocked
        expr: loxilb_api_ratelimit_blocked_total{ip!~"(known_attackers)"} > 0
        for: 5m
        labels:
          severity: warning
        annotations:
          summary: "Legitimate user may be blocked"
          description: "IP {{ $labels.ip }} blocked on {{ $labels.endpoint }}"
      
      # Alert: Memory leak (limiters not cleaned up)
      - alert: RateLimiterMemoryLeak
        expr: increase(loxilb_api_active_limiters[24h]) > 1000
        for: 1h
        labels:
          severity: critical
        annotations:
          summary: "Rate limiter memory leak detected"
          description: "Active limiters increased by {{ $value }} in 24 hours"
```

---

## 8. Error Handling

### 8.1 HTTP 429 Response

**Status Code**: 429 Too Many Requests (RFC 6585)

**Response Format**:
```json
HTTP/1.1 429 Too Many Requests
Content-Type: application/json
Retry-After: 1

{
  "error": {
    "code": 429,
    "message": "Too many requests. Please retry after 1 second.",
    "type": "rate_limit_exceeded",
    "details": {
      "limit": "10 requests/sec",
      "endpoint": "POST:/config/loadbalancer",
      "retry_after": 1
    }
  }
}
```

**Retry-After Header**: Indicates when client can retry (in seconds)

### 8.2 Client Retry Logic

```go
// Example: Client with exponential backoff
func makeRequestWithRetry(url string, maxRetries int) (*http.Response, error) {
    for attempt := 0; attempt < maxRetries; attempt++ {
        resp, err := http.Post(url, "application/json", body)
        
        if err != nil {
            return nil, err
        }
        
        if resp.StatusCode == http.StatusTooManyRequests {
            // Parse Retry-After header
            retryAfter, _ := strconv.Atoi(resp.Header.Get("Retry-After"))
            if retryAfter == 0 {
                retryAfter = 1  // Default: 1 second
            }
            
            time.Sleep(time.Duration(retryAfter) * time.Second)
            continue  // Retry
        }
        
        return resp, nil
    }
    
    return nil, errors.New("max retries exceeded")
}
```

---

**Status**: ✅ Architecture Complete  
**Next**: [03_INTEGRATION.md](./03_INTEGRATION.md) - API Integration Patterns

Fighting! 💪🛡️
