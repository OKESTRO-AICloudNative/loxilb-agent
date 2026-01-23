# LoxiLB Metrics Implementation Pattern Analysis

## 📊 Pattern Discovery from prometheus.go (Lines 2518-2600)

### Key Pattern: **promauto Registration + Periodic Collection**

## Pattern 1: Security Metrics (Lines 2518-2600)

### Step 1: Global Variable Declaration with `promauto`
```go
// Lines 567-572 in prometheus.go
var (
    securitySYNBlocked = promauto.NewCounter(
        prometheus.CounterOpts{
            Name: storage.MetricSecuritySYNBlocked,
            Help: "Total number of SYN packets blocked by SYN flood protection",
        },
    )
    // ... more metrics ...
)
```

**Key Insights:**
- ✅ Uses `promauto.NewCounter()` instead of `prometheus.NewCounter()`
- ✅ **Auto-registration**: `promauto` automatically registers with `prometheus.DefaultRegisterer`
- ✅ No explicit `RegisterSockproxyMetrics()` call needed!
- ✅ Metrics are **global package variables** in `var ()` block

### Step 2: Periodic Collection Goroutine
```go
// Lines 2521-2599 in prometheus.go
func RunSecurityRateStats(ctx context.Context) {
    safeGoroutineOperation(func(ctx context.Context) error {
        // 1. Fetch raw data from hooks
        stats, err := hooks.NetSecurityRateStatsGet()
        if err != nil {
            return fmt.Errorf("security rate stats get failed: %v", err)
        }

        // 2. Calculate deltas (for cumulative eBPF counters)
        deltaSYNBlocked := stats.SYNBlocked - prevSecurityStats.SYNBlocked

        // 3. Update Prometheus metrics
        securitySYNBlocked.Add(float64(deltaSYNBlocked))  // Counter
        securityUniqueIPs.Set(float64(stats.UniqueIPs))   // Gauge

        // 4. Save state for next cycle
        prevSecurityStats = stats

        // 5. Sleep and loop
        time.Sleep(PromethusDefaultPeriod)
        return nil
    }, "security_rate_stats", ctx)
}
```

**Key Insights:**
- ✅ Uses `safeGoroutineOperation(func, name, ctx)` wrapper
- ✅ **Infinite loop** with `time.Sleep()` at end (not `ticker.C`)
- ✅ **Delta calculation** for cumulative eBPF counters
- ✅ **Overflow protection**: `if current >= previous`
- ✅ Updates metrics using `.Add()` (Counter) and `.Set()` (Gauge)
- ✅ **No ticker** - just `time.Sleep()` in loop

## Pattern 2: System Metrics (Lines 195-225)

### Alternative Pattern: Gauges with Active Updates
```go
// Lines 547-558 in prometheus.go
var (
    systemCPUUtilization = promauto.NewGauge(
        prometheus.GaugeOpts{
            Name: storage.MetricSystemCPUUtilization,
            Help: "Total system CPU utilization percentage [0-100]",
        },
    )
)

// Lines 195-225 in prometheus.go
func RunSystemUtilization(ctx context.Context) {
    ticker := time.NewTicker(PromethusDefaultPeriod)
    defer ticker.Stop()

    safeGoroutineOperation(func(ctx context.Context) error {
        select {
        case <-ctx.Done():
            return fmt.Errorf("context cancelled")
        case <-ticker.C:
            // Read current value
            if cpu, err := readCPUUtilization(); err == nil {
                // Update global cache for other uses
                lastSystemCPU = cpu
                // Update Prometheus gauge
                systemCPUUtilization.Set(cpu)
            } else {
                return fmt.Errorf("CPU util read error: %v", err)
            }
        }
        return nil
    }, "system_utilization", ctx)
}
```

**Key Insights:**
- ✅ Uses **ticker + select** pattern instead of sleep loop
- ✅ Gauges updated with `.Set()` method
- ✅ Also caches values in global variables (`lastSystemCPU`)
- ✅ Single iteration per ticker, then returns nil

## 🎯 Correct Implementation Pattern for Sockproxy Metrics

### Option A: **promauto Pattern** (Recommended - Matches LoxiLB Style)

#### Step 1: Replace prometheus.NewGaugeFunc with promauto.NewGauge

**Current (WRONG)**:
```go
// sockproxy_metrics.go - Uses prometheus.NewGaugeFunc
var (
    proxyCacheBackpressureRatio = prometheus.NewGaugeFunc(
        prometheus.GaugeOpts{
            Name: "proxy_cache_backpressure_ratio",
            Help: "...",
        },
        func() float64 {
            metrics := C.proxy_get_metrics()
            // ... calculation ...
        },
    )
)
```

**Correct (RIGHT)**:
```go
// sockproxy_metrics.go - Use promauto.NewGauge
var (
    proxyCacheBackpressureRatio = promauto.NewGauge(
        prometheus.GaugeOpts{
            Name: "proxy_cache_backpressure_ratio",
            Help: "Ratio of connections with active cache backpressure (0.0-1.0)",
        },
    )

    proxySessionAffinityHitRate = promauto.NewGauge(
        prometheus.GaugeOpts{
            Name: "proxy_session_affinity_hit_rate",
            Help: "Ratio of conversation mapping hits vs total lookups (0.0-1.0)",
        },
    )

    proxyCacheHighWaterEventsTotal = promauto.NewCounter(
        prometheus.CounterOpts{
            Name: "proxy_cache_high_water_events_total",
            Help: "Total cache backpressure activations",
        },
    )
    // ... all 12 metrics as promauto ...
)
```

#### Step 2: Implement Collection Goroutine (Security Pattern)

```go
// Previous state for delta calculation (like prevSecurityStats)
var prevSockproxyMetrics C.proxy_metrics_snapshot_t

func RunSockproxyMetrics(ctx context.Context) {
    safeGoroutineOperation(func(ctx context.Context) error {
        // 1. Fetch current metrics from C
        current := C.proxy_get_metrics()

        // 2. Update GAUGES (point-in-time values)
        proxyCacheBackpressureRatio.Set(calculateBackpressureRatio(current))
        proxySessionAffinityHitRate.Set(calculateAffinityHitRate(current))
        proxyHttp2ConnectionReuseAvg.Set(calculateHttp2ReuseAvg(current))
        proxyActiveConnections.Set(float64(current.active_connections))
        proxyActiveSslConnections.Set(float64(current.active_ssl_connections))
        proxyConversationSessions.Set(float64(current.conversation_sessions))
        proxyHttp2ActiveSessions.Set(float64(current.h2_sessions))

        // 3. Update COUNTERS (delta from cumulative C atomics)
        // Calculate deltas with overflow protection
        if current.cache_high_water_events >= prevSockproxyMetrics.cache_high_water_events {
            delta := current.cache_high_water_events - prevSockproxyMetrics.cache_high_water_events
            proxyCacheHighWaterEventsTotal.Add(float64(delta))
        }

        if current.cache_drain_partial >= prevSockproxyMetrics.cache_drain_partial {
            delta := current.cache_drain_partial - prevSockproxyMetrics.cache_drain_partial
            proxyCacheDrainPartialTotal.Add(float64(delta))
        }

        if current.peer_eof_graceful >= prevSockproxyMetrics.peer_eof_graceful {
            delta := current.peer_eof_graceful - prevSockproxyMetrics.peer_eof_graceful
            proxyGracefulCloseTotal.Add(float64(delta))
        }

        if current.conversation_ttl_expired >= prevSockproxyMetrics.conversation_ttl_expired {
            delta := current.conversation_ttl_expired - prevSockproxyMetrics.conversation_ttl_expired
            proxyConversationTtlExpiredTotal.Add(float64(delta))
        }

        // 4. Save state for next cycle
        prevSockproxyMetrics = current

        // 5. Sleep and loop (security pattern)
        time.Sleep(PromethusDefaultPeriod)  // 10 seconds
        return nil
    }, "sockproxy_metrics", ctx)
}
```

#### Step 3: NO Registration Needed!

**Because `promauto` auto-registers**, you **don't need** to call `RegisterSockproxyMetrics()` in `Init()`!

```go
// prometheus.go Init() - NO CHANGES NEEDED
func Init() {
    // ... existing code ...
    go RunSockproxyMetrics(prometheusCtx)  // Just start the goroutine
    // ... rest of Init ...
}
```

---

## 🔍 Why Current Implementation is Wrong

### Issue 1: Using `prometheus.NewGaugeFunc` Instead of `promauto.NewGauge`

**Current sockproxy_metrics.go**:
```go
var proxyCacheBackpressureRatio = prometheus.NewGaugeFunc(...)
```

**Problems:**
- ❌ Requires **manual registration** via `RegisterSockproxyMetrics()`
- ❌ **Not following loxilb pattern** (all other metrics use `promauto`)
- ❌ `GaugeFunc` evaluates **on every scrape** (inefficient for CGO calls)
- ❌ Mismatch with rest of prometheus.go architecture

**Should be:**
```go
var proxyCacheBackpressureRatio = promauto.NewGauge(...)
```

**Benefits:**
- ✅ **Auto-registers** with default registry
- ✅ **Matches loxilb pattern** (same as security/system metrics)
- ✅ **Efficient**: Values cached, updated periodically
- ✅ **Consistent** with codebase style

---

### Issue 2: `RunSockproxyMetrics()` Does Nothing

**Current implementation**:
```go
func RunSockproxyMetrics(ctx context.Context) {
    ticker := time.NewTicker(10 * time.Second)
    defer ticker.Stop()

    safeGoroutineOperation(func(ctx context.Context) error {
        select {
        case <-ctx.Done():
            return fmt.Errorf("context cancelled")
        case <-ticker.C:
            return nil  // BUG: Does nothing!
        }
    }, "sockproxy_metrics", ctx)
}
```

**Should be (Security Pattern)**:
```go
func RunSockproxyMetrics(ctx context.Context) {
    safeGoroutineOperation(func(ctx context.Context) error {
        current := C.proxy_get_metrics()

        // Update all gauges
        proxyCacheBackpressureRatio.Set(calculateBackpressureRatio(current))
        // ... update all metrics ...

        // Calculate and add counter deltas
        // ... delta calculations ...

        prevSockproxyMetrics = current
        time.Sleep(PromethusDefaultPeriod)
        return nil
    }, "sockproxy_metrics", ctx)
}
```

---

## 📋 Implementation Checklist

### Step 1: Modify sockproxy_metrics.go

- [ ] Change `prometheus.NewGaugeFunc` → `promauto.NewGauge`
- [ ] Change `prometheus.NewCounterFunc` → `promauto.NewCounter`
- [ ] Remove `RegisterSockproxyMetrics()` function (not needed)
- [ ] Remove `CollectSockproxyMetrics()` function (not needed)
- [ ] Keep helper functions (`calculateBackpressureRatio`, etc.)

### Step 2: Implement RunSockproxyMetrics()

- [ ] Add `var prevSockproxyMetrics C.proxy_metrics_snapshot_t`
- [ ] Implement collection logic (fetch → update gauges → delta counters → sleep)
- [ ] Use `time.Sleep(PromethusDefaultPeriod)` pattern (not ticker)
- [ ] Follow security metrics pattern exactly

### Step 3: Integration

- [ ] Verify `go RunSockproxyMetrics(prometheusCtx)` in Init() (already added)
- [ ] No registration call needed (promauto handles it)
- [ ] Test with `curl http://localhost:9000/metrics | grep proxy_`

---

## 🎯 Final Implementation Summary

### What to Keep:
- ✅ CGO bindings and C struct definition
- ✅ Helper calculation functions
- ✅ Metric names and help text

### What to Change:
- ❌ `prometheus.NewGaugeFunc` → ✅ `promauto.NewGauge`
- ❌ `prometheus.NewCounterFunc` → ✅ `promauto.NewCounter`
- ❌ Empty `RunSockproxyMetrics()` → ✅ Active collection with deltas

### What to Remove:
- ❌ `RegisterSockproxyMetrics()` function
- ❌ `CollectSockproxyMetrics()` function
- ❌ Any manual registration logic

---

## 🚀 Expected Result

After fixes:
```bash
$ curl http://localhost:9000/metrics | grep proxy_
proxy_cache_backpressure_ratio 0.08
proxy_session_affinity_hit_rate 0.97
proxy_http2_connection_reuse_avg 42.5
proxy_cache_high_water_events_total 1523
proxy_active_connections 1247
# ... all 12 metrics ...
```

**No registration needed** - `promauto` handles everything automatically!
