# P0-4: Control Plane Rate Limiting - Implementation

**Version**: 1.0  
**Date**: 2025-11-16  
**Status**: Production Ready

---

## 📋 Table of Contents

1. [Complete Code: ratelimit.go](#1-complete-code-ratelimitgo)
2. [API Server Integration](#2-api-server-integration)
3. [Configuration File Examples](#3-configuration-file-examples)
4. [Build & Deployment](#4-build--deployment)

---

## 1. Complete Code: ratelimit.go

**File**: `pkg/api/ratelimit.go` (~450 lines)

```go
package api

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

// ============================================================================
// Configuration Structs
// ============================================================================

// RateLimitConfig holds the rate limiting configuration
type RateLimitConfig struct {
	Enabled           bool                   `yaml:"enabled"`
	DefaultPerIPLimit LimitConfig            `yaml:"default_per_ip_limit"`
	EndpointLimits    map[string]LimitConfig `yaml:"endpoint_limits"`
	WhitelistIPs      []string               `yaml:"whitelist_ips"`
	CleanupInterval   int                    `yaml:"cleanup_interval"` // seconds
	IdleTimeout       int                    `yaml:"idle_timeout"`     // seconds
}

// LimitConfig defines rate limit parameters
type LimitConfig struct {
	Rate  float64 `yaml:"rate"`  // Requests per second
	Burst int     `yaml:"burst"` // Burst capacity
}

// ============================================================================
// Metrics
// ============================================================================

// RateLimitMetrics holds Prometheus metrics
type RateLimitMetrics struct {
	RequestsTotal   *prometheus.CounterVec
	BlockedTotal    *prometheus.CounterVec
	RequestDuration *prometheus.HistogramVec
	ActiveLimiters  prometheus.Gauge
}

// NewRateLimitMetrics creates and registers Prometheus metrics
func NewRateLimitMetrics() *RateLimitMetrics {
	return &RateLimitMetrics{
		RequestsTotal: promauto.NewCounterVec(
			prometheus.CounterOpts{
				Name: "loxilb_api_requests_total",
				Help: "Total API requests by endpoint and result",
			},
			[]string{"endpoint", "result"},
		),
		BlockedTotal: promauto.NewCounterVec(
			prometheus.CounterOpts{
				Name: "loxilb_api_ratelimit_blocked_total",
				Help: "Total rate-limited requests by IP and endpoint",
			},
			[]string{"ip", "endpoint"},
		),
		RequestDuration: promauto.NewHistogramVec(
			prometheus.HistogramOpts{
				Name:    "loxilb_api_request_duration_seconds",
				Help:    "API request duration in seconds",
				Buckets: prometheus.DefBuckets,
			},
			[]string{"endpoint"},
		),
		ActiveLimiters: promauto.NewGauge(
			prometheus.GaugeOpts{
				Name: "loxilb_api_active_limiters",
				Help: "Number of active rate limiters in memory",
			},
		),
	}
}

// ============================================================================
// Rate Limiter
// ============================================================================

// rateLimiterEntry wraps rate.Limiter with last used timestamp
type rateLimiterEntry struct {
	limiter  *rate.Limiter
	lastUsed time.Time
}

// ControlPlaneRateLimiter manages rate limiting for control plane API
type ControlPlaneRateLimiter struct {
	limiters map[string]*rateLimiterEntry // "IP:endpoint" → limiter
	config   *RateLimitConfig
	mu       sync.RWMutex
	metrics  *RateLimitMetrics
}

// NewControlPlaneRateLimiter creates a new rate limiter with configuration from file
func NewControlPlaneRateLimiter(configPath string) (*ControlPlaneRateLimiter, error) {
	config, err := LoadConfig(configPath)
	if err != nil {
		return nil, err
	}

	return &ControlPlaneRateLimiter{
		limiters: make(map[string]*rateLimiterEntry),
		config:   config,
		metrics:  NewRateLimitMetrics(),
	}, nil
}

// NewControlPlaneRateLimiterWithDefaults creates rate limiter with default config
func NewControlPlaneRateLimiterWithDefaults() *ControlPlaneRateLimiter {
	return &ControlPlaneRateLimiter{
		limiters: make(map[string]*rateLimiterEntry),
		config:   defaultConfig(),
		metrics:  NewRateLimitMetrics(),
	}
}

// ============================================================================
// Middleware
// ============================================================================

// Middleware returns HTTP middleware for rate limiting
func (rl *ControlPlaneRateLimiter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Check if rate limiting is enabled
		if !rl.config.Enabled {
			next.ServeHTTP(w, r)
			return
		}

		// Recover from panics
		defer func() {
			if err := recover(); err != nil {
				slog.Error("Panic in rate limiter middleware",
					"error", err,
					"endpoint", r.URL.Path,
				)
				http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			}
		}()

		// Extract client IP
		clientIP := getClientIP(r)

		// Check whitelist
		if rl.isWhitelisted(clientIP) {
			next.ServeHTTP(w, r)
			return
		}

		// Build endpoint identifier
		endpoint := fmt.Sprintf("%s:%s", r.Method, r.URL.Path)

		// Check rate limit
		if !rl.allow(clientIP, endpoint) {
			// Rate limit exceeded
			rl.metrics.RequestsTotal.WithLabelValues(endpoint, "blocked").Inc()
			rl.metrics.BlockedTotal.WithLabelValues(clientIP, endpoint).Inc()

			// Log event
			slog.Warn("Rate limit exceeded",
				"client_ip", clientIP,
				"endpoint", endpoint,
				"limit", rl.getLimitString(endpoint),
			)

			// Calculate retry time
			limiter := rl.getLimiter(clientIP, endpoint)
			reservation := limiter.Reserve()
			defer reservation.Cancel()

			retryAfter := int(reservation.Delay().Seconds())
			if retryAfter < 1 {
				retryAfter = 1
			}

			// Return HTTP 429
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Retry-After", fmt.Sprintf("%d", retryAfter))
			w.WriteHeader(http.StatusTooManyRequests)

			json.NewEncoder(w).Encode(map[string]interface{}{
				"error": map[string]interface{}{
					"code":    429,
					"message": fmt.Sprintf("Too many requests. Please retry after %d second(s).", retryAfter),
					"type":    "rate_limit_exceeded",
					"details": map[string]interface{}{
						"endpoint":    endpoint,
						"retry_after": retryAfter,
					},
				},
			})
			return
		}

		// Rate limit not exceeded
		rl.metrics.RequestsTotal.WithLabelValues(endpoint, "allowed").Inc()

		// Measure request duration
		start := time.Now()
		next.ServeHTTP(w, r)
		duration := time.Since(start).Seconds()

		rl.metrics.RequestDuration.WithLabelValues(endpoint).Observe(duration)
	})
}

// ============================================================================
// Core Logic
// ============================================================================

// allow checks if request is allowed based on rate limit
func (rl *ControlPlaneRateLimiter) allow(clientIP, endpoint string) bool {
	limiter := rl.getLimiter(clientIP, endpoint)
	return limiter.Allow()
}

// getLimiter retrieves or creates rate limiter for IP+endpoint
func (rl *ControlPlaneRateLimiter) getLimiter(clientIP, endpoint string) *rate.Limiter {
	key := fmt.Sprintf("%s:%s", clientIP, endpoint)

	// Try read lock first (fast path)
	rl.mu.RLock()
	entry, exists := rl.limiters[key]
	rl.mu.RUnlock()

	if exists {
		// Update last used time
		rl.mu.Lock()
		entry.lastUsed = time.Now()
		rl.mu.Unlock()
		return entry.limiter
	}

	// Create new limiter (slow path)
	rl.mu.Lock()
	defer rl.mu.Unlock()

	// Double-check (another goroutine may have created it)
	if entry, exists := rl.limiters[key]; exists {
		entry.lastUsed = time.Now()
		return entry.limiter
	}

	// Get limit configuration for endpoint
	limitConfig := rl.getLimitConfig(endpoint)

	// Create new rate limiter
	limiter := rate.NewLimiter(rate.Limit(limitConfig.Rate), limitConfig.Burst)

	// Store in map
	rl.limiters[key] = &rateLimiterEntry{
		limiter:  limiter,
		lastUsed: time.Now(),
	}

	// Update metrics
	rl.metrics.ActiveLimiters.Set(float64(len(rl.limiters)))

	return limiter
}

// getLimitConfig returns rate limit config for endpoint
func (rl *ControlPlaneRateLimiter) getLimitConfig(endpoint string) LimitConfig {
	// Check endpoint-specific limit
	if limit, exists := rl.config.EndpointLimits[endpoint]; exists {
		return limit
	}

	// Use default per-IP limit
	return rl.config.DefaultPerIPLimit
}

// getLimitString returns human-readable limit string
func (rl *ControlPlaneRateLimiter) getLimitString(endpoint string) string {
	config := rl.getLimitConfig(endpoint)
	return fmt.Sprintf("%.0f req/sec (burst %d)", config.Rate, config.Burst)
}

// isWhitelisted checks if IP is in whitelist
func (rl *ControlPlaneRateLimiter) isWhitelisted(ip string) bool {
	for _, whiteIP := range rl.config.WhitelistIPs {
		// Exact match
		if ip == whiteIP {
			return true
		}

		// CIDR match
		if strings.Contains(whiteIP, "/") {
			_, network, err := net.ParseCIDR(whiteIP)
			if err != nil {
				continue
			}
			parsedIP := net.ParseIP(ip)
			if parsedIP != nil && network.Contains(parsedIP) {
				return true
			}
		}
	}

	return false
}

// ============================================================================
// Cleanup
// ============================================================================

// StartCleanup starts background goroutine to cleanup idle limiters
func (rl *ControlPlaneRateLimiter) StartCleanup() {
	ticker := time.NewTicker(time.Duration(rl.config.CleanupInterval) * time.Second)
	defer ticker.Stop()

	for range ticker.C {
		rl.cleanupIdleLimiters()
	}
}

// cleanupIdleLimiters removes limiters unused for IdleTimeout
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

// ============================================================================
// Utilities
// ============================================================================

// getClientIP extracts real client IP from HTTP request
func getClientIP(r *http.Request) string {
	// Priority 1: X-Forwarded-For
	xff := r.Header.Get("X-Forwarded-For")
	if xff != "" {
		ips := strings.Split(xff, ",")
		return strings.TrimSpace(ips[0])
	}

	// Priority 2: X-Real-IP
	xRealIP := r.Header.Get("X-Real-IP")
	if xRealIP != "" {
		return xRealIP
	}

	// Priority 3: RemoteAddr
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}

	return host
}

// ============================================================================
// Configuration Loading
// ============================================================================

// LoadConfig loads rate limiting configuration from YAML file
func LoadConfig(filePath string) (*RateLimitConfig, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		if os.IsNotExist(err) {
			slog.Warn("Rate limiting config file not found, using defaults",
				"config_path", filePath,
			)
			return defaultConfig(), nil
		}
		return nil, fmt.Errorf("failed to read config: %w", err)
	}

	var config RateLimitConfig
	if err := yaml.Unmarshal(data, &config); err != nil {
		return nil, fmt.Errorf("failed to parse config: %w", err)
	}

	if err := validateConfig(&config); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}

	slog.Info("Loaded rate limiting configuration",
		"config_path", filePath,
		"default_rate", config.DefaultPerIPLimit.Rate,
		"endpoints", len(config.EndpointLimits),
	)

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
		EndpointLimits:  make(map[string]LimitConfig),
		WhitelistIPs:    []string{"127.0.0.1", "::1"},
		CleanupInterval: 300,  // 5 minutes
		IdleTimeout:     3600, // 1 hour
	}
}

// validateConfig validates configuration values
func validateConfig(config *RateLimitConfig) error {
	if config.DefaultPerIPLimit.Rate <= 0 {
		return fmt.Errorf("default rate must be positive")
	}

	if config.DefaultPerIPLimit.Burst < int(config.DefaultPerIPLimit.Rate) {
		return fmt.Errorf("default burst must be >= rate")
	}

	for endpoint, limit := range config.EndpointLimits {
		if limit.Rate <= 0 {
			return fmt.Errorf("rate for %s must be positive", endpoint)
		}
		if limit.Burst < int(limit.Rate) {
			return fmt.Errorf("burst for %s must be >= rate", endpoint)
		}
	}

	if config.CleanupInterval <= 0 {
		config.CleanupInterval = 300 // Default: 5 minutes
	}

	if config.IdleTimeout <= 0 {
		config.IdleTimeout = 3600 // Default: 1 hour
	}

	return nil
}
```

---

## 2. API Server Integration

**File**: `api/api.go` (Modification)

### 2.1 Import Statement

```go
package api

import (
	"net/http"
	
	"github.com/gorilla/mux"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	
	// +++ NEW: Import rate limiter
	apiutils "github.com/loxilb-io/loxilb-enterprise/pkg/api"
)
```

### 2.2 SetupAPIServer Modification

```go
// SetupAPIServer initializes and starts the loxilb API server
func SetupAPIServer() error {
	// +++ NEW: Create rate limiter
	rateLimiter, err := apiutils.NewControlPlaneRateLimiter("/etc/loxilb/api-rate-limits.yaml")
	if err != nil {
		slog.Error("Failed to create rate limiter", "error", err)
		slog.Warn("Using default rate limiting configuration")
		rateLimiter = apiutils.NewControlPlaneRateLimiterWithDefaults()
	}

	// +++ NEW: Start cleanup goroutine
	go rateLimiter.StartCleanup()

	// Create router
	router := mux.NewRouter()

	// Register existing endpoints
	router.HandleFunc("/config/loadbalancer", handleLoadBalancer).Methods("GET", "POST", "DELETE")
	router.HandleFunc("/config/firewall", handleFirewall).Methods("GET", "POST", "DELETE")
	router.HandleFunc("/config/tenant", handleTenant).Methods("GET", "POST", "DELETE")
	router.HandleFunc("/auth/login", handleLogin).Methods("POST")
	router.HandleFunc("/auth/refresh", handleRefresh).Methods("POST")
	router.HandleFunc("/auth/revoke", handleRevoke).Methods("POST")

	// +++ NEW: Prometheus metrics endpoint
	router.Handle("/metrics", promhttp.Handler())

	// +++ MODIFIED: Wrap router with rate limiter middleware
	handler := rateLimiter.Middleware(router)

	// Start server
	server := &http.Server{
		Addr:    ":11111",
		Handler: handler,  // +++ CHANGED: Use wrapped handler
	}

	slog.Info("Starting API server with rate limiting", "port", 11111)

	return server.ListenAndServe()
}
```

---

## 3. Configuration File Examples

### 3.1 Production Configuration

**File**: `/etc/loxilb/api-rate-limits.yaml`

```yaml
# Production Rate Limiting Configuration

enabled: true

# Default per-IP limit (applies to unconfigured endpoints)
default_per_ip_limit:
  rate: 100      # 100 req/sec per IP
  burst: 200     # Allow burst of 200 requests

# Per-endpoint limits (override default)
endpoint_limits:
  # Authentication endpoints (brute force targets)
  "POST:/auth/login":
    rate: 5      # Strict: 5 req/sec
    burst: 10
  "POST:/auth/refresh":
    rate: 10
    burst: 20
  "POST:/auth/revoke":
    rate: 10
    burst: 20

  # Load balancer endpoints
  "POST:/config/loadbalancer":
    rate: 10     # Moderate: 10 req/sec (expensive operation)
    burst: 20
  "DELETE:/config/loadbalancer":
    rate: 5      # Strict: 5 req/sec (dangerous)
    burst: 10
  "GET:/config/loadbalancer":
    rate: 100    # Lenient: 100 req/sec (read-only)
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

  # Tenant management
  "POST:/config/tenant":
    rate: 5
    burst: 10
  "DELETE:/config/tenant":
    rate: 5
    burst: 10

# IP whitelist (bypass rate limiting)
whitelist_ips:
  - "127.0.0.1"              # Localhost
  - "::1"                    # IPv6 localhost
  - "10.0.0.0/8"             # Internal network
  - "192.168.50.10"          # Prometheus monitoring
  - "192.168.50.11"          # CI/CD server

# Cleanup settings
cleanup_interval: 300        # Cleanup every 5 minutes
idle_timeout: 3600           # Remove limiters unused for 1 hour
```

### 3.2 Development/Testing Configuration

**File**: `/etc/loxilb/api-rate-limits-dev.yaml`

```yaml
# Development Configuration (lenient limits for testing)

enabled: true

default_per_ip_limit:
  rate: 1000    # High limit for testing
  burst: 2000

endpoint_limits:
  "POST:/auth/login":
    rate: 50    # Lenient for testing
    burst: 100

whitelist_ips:
  - "127.0.0.1"
  - "::1"
  - "192.168.0.0/16"   # Entire dev network

cleanup_interval: 60    # Cleanup every 1 minute
idle_timeout: 600       # 10 minutes
```

### 3.3 Disabled Configuration (Emergency)

**File**: `/etc/loxilb/api-rate-limits-disabled.yaml`

```yaml
# Emergency configuration (rate limiting disabled)

enabled: false   # ⚠️ WARNING: Rate limiting disabled

default_per_ip_limit:
  rate: 100
  burst: 200

whitelist_ips:
  - "127.0.0.1"
```

---

## 4. Build & Deployment

### 4.1 Build Instructions

**Prerequisites**:
```bash
# Install Go dependencies
go get golang.org/x/time/rate
go get gopkg.in/yaml.v3
go get github.com/prometheus/client_golang/prometheus
```

**Build**:
```bash
# From loxilb-enterprise root directory
cd /Users/gongseoghwan/go/src/loxilb-enterprise

# Build loxilb binary
make build

# Or use go build directly
go build -o loxilb ./cmd/loxilb
```

**Verify**:
```bash
# Check binary
./loxilb --version

# Check rate limiter compilation
go build ./pkg/api/...
```

### 4.2 Installation

```bash
# Install loxilb binary
sudo cp loxilb /usr/local/bin/

# Create config directory
sudo mkdir -p /etc/loxilb

# Install configuration file
sudo cp config/api-rate-limits.yaml /etc/loxilb/

# Verify permissions
sudo chown -R loxilb:loxilb /etc/loxilb
sudo chmod 644 /etc/loxilb/api-rate-limits.yaml
```

### 4.3 Systemd Service

**File**: `/etc/systemd/system/loxilb.service`

```ini
[Unit]
Description=loxilb Load Balancer
After=network.target

[Service]
Type=simple
User=loxilb
Group=loxilb
ExecStart=/usr/local/bin/loxilb
Restart=on-failure
RestartSec=5s

# Environment
Environment="LOXILB_CONFIG=/etc/loxilb/api-rate-limits.yaml"

# Security
NoNewPrivileges=true
PrivateTmp=true

[Install]
WantedBy=multi-user.target
```

**Enable & Start**:
```bash
# Reload systemd
sudo systemctl daemon-reload

# Enable on boot
sudo systemctl enable loxilb

# Start service
sudo systemctl start loxilb

# Check status
sudo systemctl status loxilb
```

### 4.4 Docker Deployment

**Dockerfile**:
```dockerfile
FROM golang:1.21-alpine AS builder

# Install dependencies
RUN apk add --no-cache git make

# Build loxilb
WORKDIR /workspace
COPY . .
RUN go mod download
RUN go build -o /loxilb ./cmd/loxilb

FROM alpine:latest
RUN apk add --no-cache ca-certificates

# Copy binary and config
COPY --from=builder /loxilb /usr/local/bin/loxilb
COPY config/api-rate-limits.yaml /etc/loxilb/

# Expose API port
EXPOSE 11111

# Run loxilb
ENTRYPOINT ["/usr/local/bin/loxilb"]
```

**Build & Run**:
```bash
# Build Docker image
docker build -t loxilb-enterprise:ingress-v1 .

# Run container
docker run -d \
  --name loxilb \
  -p 11111:11111 \
  -v /etc/loxilb:/etc/loxilb \
  loxilb-enterprise:ingress-v1
```

### 4.5 Kubernetes Deployment

**ConfigMap**:
```yaml
apiVersion: v1
kind: ConfigMap
metadata:
  name: loxilb-ratelimit-config
  namespace: loxilb-system
data:
  api-rate-limits.yaml: |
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

**Deployment**:
```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: loxilb
  namespace: loxilb-system
spec:
  replicas: 1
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
        image: loxilb-enterprise:ingress-v1
        ports:
        - containerPort: 11111
        volumeMounts:
        - name: config
          mountPath: /etc/loxilb
      volumes:
      - name: config
        configMap:
          name: loxilb-ratelimit-config
```

---

**Status**: ✅ Implementation Complete  
**Next**: [05_CODE_REFERENCE.md](./05_CODE_REFERENCE.md) - Dependencies & File Structure

Fighting! 💪🛡️
