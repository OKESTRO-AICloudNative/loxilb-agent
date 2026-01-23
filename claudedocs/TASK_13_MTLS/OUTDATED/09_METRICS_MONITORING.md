# mTLS Metrics & Monitoring

**Part 9 of 15** | [← Backend mTLS](08_BACKEND_MTLS.md) | [Index](00_INDEX.md) | [Next: API Integration →](10_API_INTEGRATION.md)

---

## Overview

Metrics and monitoring for mTLS operations, integrated with existing Prometheus endpoint.

---

## Metrics Structure

### 1. Go Metrics Types (pkg/loxinet/dpebpf_mtls.go)

```go
// MTLSMetrics - mTLS metrics for Prometheus export
type MTLSMetrics struct {
	// Frontend metrics
	FrontendVerifySuccess   uint64
	FrontendVerifyFailures  uint64
	FrontendRateLimited     uint64
	
	// Backend metrics
	BackendVerifySuccess    uint64
	BackendVerifyFailures   uint64
	
	// Certificate metrics
	CertReloads             uint64
	CertErrors              uint64
	
	// Configuration metrics
	ServicesWithMTLS        uint64
	SNIMTLSConfigs          uint64
}

// DpMTLSGetMetrics - Get all mTLS metrics
func (e *DpEbpfH) DpMTLSGetMetrics() (*MTLSMetrics, error) {
	stats, err := e.DpMTLSGetStats()
	if err != nil {
		return nil, err
	}
	
	return &MTLSMetrics{
		FrontendVerifySuccess:  stats.FrontendVerifySuccess,
		FrontendVerifyFailures: stats.FrontendVerifyFailures,
		FrontendRateLimited:    stats.RateLimitedConnections,
		BackendVerifySuccess:   stats.BackendVerifySuccess,
		BackendVerifyFailures:  stats.BackendVerifyFailures,
		// Other fields populated from service counts
	}, nil
}
```

---

## Prometheus Integration

### 2. Prometheus Metrics (api/prometheus/prometheus.go)

**Add to existing Prometheus metrics**:

```go
// Existing imports and collector...

// Add mTLS metrics to collector
var (
	mtlsFrontendVerifySuccess = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "loxilb_mtls_frontend_verify_success",
		Help: "Total successful frontend client certificate verifications",
	})
	
	mtlsFrontendVerifyFailures = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "loxilb_mtls_frontend_verify_failures",
		Help: "Total failed frontend client certificate verifications",
	})
	
	mtlsBackendVerifySuccess = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "loxilb_mtls_backend_verify_success",
		Help: "Total successful backend server certificate verifications",
	})
	
	mtlsBackendVerifyFailures = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "loxilb_mtls_backend_verify_failures",
		Help: "Total failed backend server certificate verifications",
	})
	
	mtlsRateLimited = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "loxilb_mtls_rate_limited_connections",
		Help: "Total connections blocked by mTLS rate limiting",
	})
)

func init() {
	// Register metrics
	prometheus.MustRegister(mtlsFrontendVerifySuccess)
	prometheus.MustRegister(mtlsFrontendVerifyFailures)
	prometheus.MustRegister(mtlsBackendVerifySuccess)
	prometheus.MustRegister(mtlsBackendVerifyFailures)
	prometheus.MustRegister(mtlsRateLimited)
}

// Update metrics collection (called by Prometheus scraper)
func UpdateMTLSMetrics(mh *loxinet.DpEbpfH) {
	metrics, err := mh.DpMTLSGetMetrics()
	if err != nil {
		return
	}
	
	mtlsFrontendVerifySuccess.Set(float64(metrics.FrontendVerifySuccess))
	mtlsFrontendVerifyFailures.Set(float64(metrics.FrontendVerifyFailures))
	mtlsBackendVerifySuccess.Set(float64(metrics.BackendVerifySuccess))
	mtlsBackendVerifyFailures.Set(float64(metrics.BackendVerifyFailures))
	mtlsRateLimited.Set(float64(metrics.FrontendRateLimited))
}
```

---

## Logging

### 3. Structured Logging (pkg/loxinet/rules.go)

**mTLS-specific logging tags**:

```go
// Add mTLS event logging
func (R *RuleH) logMTLSEvent(serviceID uint32, event string, details string) {
	tk.LogIt(tk.LogInfo, "[mTLS][Service:%d] %s: %s\n", serviceID, event, details)
}

// Usage in AddLbRule:
if serv.MTLSFrontend != nil {
	R.logMTLSEvent(ruleID, "FrontendConfigured", 
	              fmt.Sprintf("mode=%s ca=%s", 
	                         serv.MTLSFrontend.ClientCertMode,
	                         serv.MTLSFrontend.ClientCAPath))
}
```

---

## Health Checks

### 4. mTLS Health Status (pkg/loxinet/dpebpf_mtls.go)

```go
// MTLSHealthStatus - Overall mTLS subsystem health
type MTLSHealthStatus struct {
	Healthy              bool
	FrontendErrorRate    float64  // Errors per minute
	BackendErrorRate     float64
	RateLimitActiveCount uint64
}

// DpMTLSGetHealth - Get mTLS health status
func (e *DpEbpfH) DpMTLSGetHealth() (*MTLSHealthStatus, error) {
	metrics, err := e.DpMTLSGetMetrics()
	if err != nil {
		return nil, err
	}
	
	// Calculate error rates (simplified)
	totalFrontend := metrics.FrontendVerifySuccess + metrics.FrontendVerifyFailures
	frontendErrorRate := 0.0
	if totalFrontend > 0 {
		frontendErrorRate = float64(metrics.FrontendVerifyFailures) / float64(totalFrontend) * 100
	}
	
	totalBackend := metrics.BackendVerifySuccess + metrics.BackendVerifyFailures
	backendErrorRate := 0.0
	if totalBackend > 0 {
		backendErrorRate = float64(metrics.BackendVerifyFailures) / float64(totalBackend) * 100
	}
	
	// Healthy if error rate < 10%
	healthy := frontendErrorRate < 10.0 && backendErrorRate < 10.0
	
	return &MTLSHealthStatus{
		Healthy:              healthy,
		FrontendErrorRate:    frontendErrorRate,
		BackendErrorRate:     backendErrorRate,
		RateLimitActiveCount: metrics.FrontendRateLimited,
	}, nil
}
```

---

## Alert Thresholds

### 5. Alerting Rules (Prometheus)

**Example Prometheus alerting rules** (deploy separately):

```yaml
# /etc/prometheus/loxilb-mtls-alerts.yml
groups:
  - name: loxilb_mtls
    interval: 30s
    rules:
      - alert: MTLSFrontendFailureRateHigh
        expr: |
          rate(loxilb_mtls_frontend_verify_failures[5m]) > 10
        for: 2m
        labels:
          severity: warning
        annotations:
          summary: "High mTLS frontend verification failure rate"
          description: "Frontend mTLS failures > 10/sec for 2 minutes"
      
      - alert: MTLSBackendFailureRateHigh
        expr: |
          rate(loxilb_mtls_backend_verify_failures[5m]) > 5
        for: 2m
        labels:
          severity: warning
        annotations:
          summary: "High mTLS backend verification failure rate"
          description: "Backend mTLS failures > 5/sec for 2 minutes"
      
      - alert: MTLSRateLimitExceeded
        expr: |
          increase(loxilb_mtls_rate_limited_connections[5m]) > 100
        for: 1m
        labels:
          severity: info
        annotations:
          summary: "mTLS rate limiting active"
          description: "{{ $value }} connections rate-limited in last 5 minutes"
```

---

**[← Backend mTLS](08_BACKEND_MTLS.md)** | **[Index](00_INDEX.md)** | **[Next: API Integration →](10_API_INTEGRATION.md)**
