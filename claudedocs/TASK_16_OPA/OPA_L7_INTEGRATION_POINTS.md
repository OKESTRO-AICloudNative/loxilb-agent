# OPA L7 Active Mode - Integration Points

**Document:** OPA_L7_INTEGRATION_POINTS.md
**Version:** 1.0
**Date:** 2026-01-12
**Audience:** Core Developers, Integration Engineers

---

## Table of Contents

1. [Integration Overview](#integration-overview)
2. [sockproxy.c Modifications](#sockproxyc-modifications)
3. [sockproxy.h Additions](#sockproxyh-additions)
4. [Build System Changes](#build-system-changes)
5. [Go Integration](#go-integration)
6. [Configuration Integration](#configuration-integration)

---

## Integration Overview

### Files to Modify

```
loxilb-enterprise/
├── loxilb-ebpf/common/
│   ├── sockproxy.c          ✏️  MODIFY (1 hook point)
│   ├── sockproxy.h          ✏️  MODIFY (add OPA types)
│   ├── opa_handler.c        ➕  NEW
│   ├── opa_handler.h        ➕  NEW
│   ├── opa_client.c         ➕  NEW
│   ├── opa_client.h         ➕  NEW
│   ├── opa_cache.c          ➕  NEW
│   ├── opa_cache.h          ➕  NEW
│   ├── opa_metrics.c        ➕  NEW
│   └── opa_metrics.h        ➕  NEW
│
├── pkg/loxinet/
│   ├── dpebpf_linux.go      ✏️  MODIFY (add OPA config)
│   └── prometheus.go        ✏️  MODIFY (add OPA metrics)
│
└── api/
    └── swagger.yml          ✏️  MODIFY (add OPA endpoints)
```

**Summary:**
- **Modified:** 4 files (sockproxy.c, sockproxy.h, dpebpf_linux.go, prometheus.go, swagger.yml)
- **New:** 8 files (OPA module: handler, client, cache, metrics)

---

## sockproxy.c Modifications

### Location: `loxilb-ebpf/common/sockproxy.c`

### Step 1: Add Include at Top of File

```c
// File: loxilb-ebpf/common/sockproxy.c
// Line: ~60 (after existing includes)

#ifdef HAVE_OPA_L7
#include "opa_handler.h"
#endif
```

### Step 2: Add Global OPA Flag

```c
// File: loxilb-ebpf/common/sockproxy.c
// Line: ~200 (after global variables)

#ifdef HAVE_OPA_L7
// Global flag: OPA L7 authorization enabled (0=disabled, 1=enabled)
static _Atomic int g_opa_l7_enabled = 0;

static inline int opa_l7_is_enabled(void) {
    return atomic_load(&g_opa_l7_enabled);
}

static inline void opa_l7_set_enabled(int enabled) {
    atomic_store(&g_opa_l7_enabled, enabled);
}
#endif
```

### Step 3: Integration Hook in `handle_on_message_complete()`

**Current Code (Before):**
```c
// File: loxilb-ebpf/common/sockproxy.c
// Function: handle_on_message_complete()
// Line: ~5500

static int handle_on_message_complete(llhttp_t *parser) {
  proxy_fd_ent_t *pfe = (proxy_fd_ent_t *)parser->data;

  // ... existing HTTP parsing logic ...

  // Existing code: HTTP headers extracted, body parsed

  // *** INTEGRATION POINT: INSERT OPA AUTHORIZATION HERE ***

  // Select backend endpoint
  int ep = -1;
  ret = proxy_select_ep(pfe, NULL, 0, &ep);
  if (ret < 0) {
    log_error("Failed to select endpoint");
    return -1;
  }

  // Forward request to backend
  // ...
}
```

**Modified Code (After):**
```c
// File: loxilb-ebpf/common/sockproxy.c
// Function: handle_on_message_complete()
// Line: ~5500

static int handle_on_message_complete(llhttp_t *parser) {
  proxy_fd_ent_t *pfe = (proxy_fd_ent_t *)parser->data;

  // ... existing HTTP parsing logic ...

  // Existing code: HTTP headers extracted, body parsed

#ifdef HAVE_OPA_L7
  // *** NEW: OPA L7 Authorization ***
  if (opa_l7_is_enabled()) {
    opa_auth_result_t auth_result;
    uint64_t auth_start = get_timestamp_us();

    int ret = opa_authorize_request(pfe, &auth_result);

    uint64_t auth_latency = get_timestamp_us() - auth_start;

    // Record latency in histogram
    if (auth_latency < 100) {
      atomic_fetch_add(&global_opa_metrics.opa_latency_us_bucket_100, 1);
    } else if (auth_latency < 1000) {
      atomic_fetch_add(&global_opa_metrics.opa_latency_us_bucket_1000, 1);
    } else if (auth_latency < 10000) {
      atomic_fetch_add(&global_opa_metrics.opa_latency_us_bucket_10000, 1);
    } else if (auth_latency < 50000) {
      atomic_fetch_add(&global_opa_metrics.opa_latency_us_bucket_50000, 1);
    } else {
      atomic_fetch_add(&global_opa_metrics.opa_latency_us_bucket_inf, 1);
    }

    if (ret < 0 || !auth_result.allowed) {
      // Authorization denied or error
      log_info("[OPA] Authorization denied: client=%08x path=%s reason=%s",
               pfe->client_ip, pfe->request_path, auth_result.reason);

      // Send 403 Forbidden to client
      int status = auth_result.http_status ? auth_result.http_status : 403;
      send_http_error(pfe, status, auth_result.reason);

      // Log for audit trail
      log_audit("[OPA_DENY] client=%08x:%d path=%s method=%s reason=%s",
                pfe->client_ip, pfe->client_port,
                pfe->request_path, llhttp_method_name(llhttp_get_method(&pfe->parser)),
                auth_result.reason);

      return -1;  // Close connection
    }

    // Authorization succeeded
    log_debug("[OPA] Authorization allowed: client=%08x path=%s user=%s latency=%luus",
              pfe->client_ip, pfe->request_path, auth_result.user_id, auth_latency);

#ifdef HAVE_HTTP_TRACE
    // Add authorization decision to trace context
    if (is_tracing_enabled() && pfe->has_traceparent) {
      // Store authorization metadata for trace event
      strncpy(pfe->trace_user_id, auth_result.user_id, sizeof(pfe->trace_user_id) - 1);
      pfe->trace_authorized = 1;
    }
#endif
  }
#endif /* HAVE_OPA_L7 */

  // *** EXISTING CODE: Select backend endpoint ***
  int ep = -1;
  ret = proxy_select_ep(pfe, NULL, 0, &ep);
  if (ret < 0) {
    log_error("Failed to select endpoint");
    return -1;
  }

  // Forward request to backend
  // ...
}
```

**Code Impact:**
- **Lines Added:** ~50 lines
- **Logic Flow:** HTTP parsing → OPA authorization → Backend selection → Forward
- **Error Handling:** 403 Forbidden response sent to client on denial
- **Observability:** Audit logging, trace integration, latency metrics

---

### Step 4: Add OPA Initialization in `proxy_main()`

```c
// File: loxilb-ebpf/common/sockproxy.c
// Function: proxy_main()
// Line: ~8000 (near end of initialization)

int proxy_main(sockmap_cb_t cb, int ktls_enabled) {
  // ... existing initialization ...

#ifdef HAVE_OPA_L7
  // Initialize OPA authorization module (if enabled)
  const char *opa_enabled_env = getenv("OPA_ACTIVE_MODE");
  if (opa_enabled_env && strcmp(opa_enabled_env, "true") == 0) {
    opa_config_t opa_config;
    memset(&opa_config, 0, sizeof(opa_config));

    // Parse OPA configuration from environment
    const char *opa_url = getenv("OPA_URL");
    if (!opa_url) {
      opa_url = "http://localhost:8181";  // Default
    }
    strncpy(opa_config.opa_url, opa_url, sizeof(opa_config.opa_url) - 1);

    // Parse URL to extract host and port
    parse_opa_url(opa_url, opa_config.opa_host, &opa_config.opa_port);

    // Timeout
    const char *timeout_env = getenv("OPA_TIMEOUT_MS");
    opa_config.timeout_ms = timeout_env ? atoi(timeout_env) : 5000;

    // Cache settings
    const char *cache_size_env = getenv("OPA_CACHE_SIZE");
    opa_config.cache_size = cache_size_env ? atoi(cache_size_env) : 10000;

    const char *cache_ttl_env = getenv("OPA_CACHE_TTL");
    opa_config.cache_ttl = cache_ttl_env ? atoi(cache_ttl_env) : 30;

    // Fail-open/fail-closed
    const char *fail_open_env = getenv("OPA_FAIL_OPEN");
    opa_config.fail_open = (fail_open_env && strcmp(fail_open_env, "true") == 0) ? 1 : 0;

    // Initialize OPA module
    if (opa_init(&opa_config) < 0) {
      log_error("[OPA] Failed to initialize OPA module");
      return -1;
    }

    opa_l7_set_enabled(1);
    log_info("[OPA] L7 Active Mode enabled: url=%s cache_ttl=%ds fail_open=%d",
             opa_config.opa_url, opa_config.cache_ttl, opa_config.fail_open);
  } else {
    log_info("[OPA] L7 Active Mode disabled");
  }
#endif

  // ... existing proxy loop ...
}
```

---

### Step 5: Add OPA Cleanup in `proxy_cleanup()`

```c
// File: loxilb-ebpf/common/sockproxy.c
// Function: proxy_cleanup() or signal handler
// Line: ~9000

void proxy_cleanup(void) {
  // ... existing cleanup ...

#ifdef HAVE_OPA_L7
  if (opa_l7_is_enabled()) {
    opa_cleanup();
    log_info("[OPA] L7 Active Mode cleaned up");
  }
#endif
}
```

---

## sockproxy.h Additions

### Location: `loxilb-ebpf/common/sockproxy.h`

### Step 1: Add Forward Declarations

```c
// File: loxilb-ebpf/common/sockproxy.h
// Line: ~90 (after existing forward declarations)

#ifdef HAVE_OPA_L7
// Forward declarations for OPA L7 types
typedef struct opa_auth_result opa_auth_result_t;
typedef struct opa_config opa_config_t;
#endif
```

### Step 2: Add OPA Metrics to Global Stats

```c
// File: loxilb-ebpf/common/sockproxy.h
// Line: ~90 (in proxy_global_stats_t structure)

typedef struct proxy_global_stats {
    // ... existing metrics ...

#ifdef HAVE_OPA_L7
    // OPA L7 Authorization metrics (atomic for thread-safety)
    _Atomic uint64_t opa_requests_total;
    _Atomic uint64_t opa_requests_allowed;
    _Atomic uint64_t opa_requests_denied;
    _Atomic uint64_t opa_requests_errors;
    _Atomic uint64_t opa_cache_hits;
    _Atomic uint64_t opa_cache_misses;

    // OPA latency histogram buckets (microseconds)
    _Atomic uint64_t opa_latency_us_bucket_100;    // < 100 μs
    _Atomic uint64_t opa_latency_us_bucket_1000;   // < 1 ms
    _Atomic uint64_t opa_latency_us_bucket_10000;  // < 10 ms
    _Atomic uint64_t opa_latency_us_bucket_50000;  // < 50 ms
    _Atomic uint64_t opa_latency_us_bucket_inf;    // > 50 ms
#endif
} proxy_global_stats_t;
```

### Step 3: Add OPA Fields to `proxy_fd_ent_t`

```c
// File: loxilb-ebpf/common/sockproxy.h
// Line: ~450 (in proxy_fd_ent_t structure)

struct proxy_fd_ent {
    // ... existing fields ...

#ifdef HAVE_OPA_L7
    // OPA L7 Authorization context
    char trace_user_id[64];            // Authenticated user ID (for tracing)
    uint8_t trace_authorized;          // 1 = authorized, 0 = not authorized
#endif
};
```

---

## Build System Changes

### Location: `loxilb-ebpf/common/Makefile`

### Add Compilation Flags

```makefile
# File: loxilb-ebpf/common/Makefile
# Line: ~20 (compilation flags)

# OPA L7 Support (enabled by default)
OPA_L7_ENABLED ?= 1

ifeq ($(OPA_L7_ENABLED),1)
  CFLAGS += -DHAVE_OPA_L7
  OPA_SOURCES = opa_handler.c opa_client.c opa_cache.c opa_metrics.c
  OPA_OBJECTS = $(OPA_SOURCES:.c=.o)
else
  OPA_SOURCES =
  OPA_OBJECTS =
endif

# Add OPA objects to build
OBJECTS += $(OPA_OBJECTS)
```

### Add Dependencies

```makefile
# File: loxilb-ebpf/common/Makefile
# Line: ~50 (dependencies)

# OPA module dependencies
opa_handler.o: opa_handler.c opa_handler.h opa_client.h opa_cache.h
opa_client.o: opa_client.c opa_client.h
opa_cache.o: opa_cache.c opa_cache.h
opa_metrics.o: opa_metrics.c opa_metrics.h
```

---

## Go Integration

### Location: `pkg/loxinet/dpebpf_linux.go`

### Step 1: Add OPA Configuration Structure

```go
// File: pkg/loxinet/dpebpf_linux.go
// Line: ~100 (after existing types)

// #ifdef HAVE_OPA_L7
// typedef struct {
//     char opa_url[256];
//     char opa_host[256];
//     uint16_t opa_port;
//     uint32_t timeout_ms;
//     uint32_t cache_size;
//     uint32_t cache_ttl;
//     uint8_t fail_open;
// } opa_config_t;
// #endif
import "C"

// OPAConfig represents OPA L7 authorization configuration
type OPAConfig struct {
    Enabled    bool
    URL        string
    TimeoutMS  int
    CacheSize  int
    CacheTTL   int
    FailOpen   bool
}

// Global OPA configuration
var globalOPAConfig OPAConfig
```

### Step 2: Add OPA Initialization Function

```go
// File: pkg/loxinet/dpebpf_linux.go
// Line: ~500 (after existing initialization functions)

// InitOPAL7 initializes OPA L7 authorization module
func InitOPAL7(config OPAConfig) error {
    if !config.Enabled {
        tk.LogIt(tk.LogInfo, "[OPA] L7 Active Mode disabled\n")
        return nil
    }

    // Set environment variables for C code
    os.Setenv("OPA_ACTIVE_MODE", "true")
    os.Setenv("OPA_URL", config.URL)
    os.Setenv("OPA_TIMEOUT_MS", fmt.Sprintf("%d", config.TimeoutMS))
    os.Setenv("OPA_CACHE_SIZE", fmt.Sprintf("%d", config.CacheSize))
    os.Setenv("OPA_CACHE_TTL", fmt.Sprintf("%d", config.CacheTTL))

    if config.FailOpen {
        os.Setenv("OPA_FAIL_OPEN", "true")
    } else {
        os.Setenv("OPA_FAIL_OPEN", "false")
    }

    globalOPAConfig = config

    tk.LogIt(tk.LogInfo, "[OPA] L7 Active Mode enabled: url=%s cache_ttl=%ds\n",
             config.URL, config.CacheTTL)

    return nil
}

// GetOPAConfig returns current OPA configuration
func GetOPAConfig() OPAConfig {
    return globalOPAConfig
}
```

### Step 3: Add OPA Metrics Export

```go
// File: pkg/loxinet/prometheus.go
// Line: ~200 (add new metrics)

var (
    // OPA L7 Authorization metrics
    opaRequestsTotal = prometheus.NewCounterVec(
        prometheus.CounterOpts{
            Name: "loxilb_opa_requests_total",
            Help: "Total number of OPA authorization requests",
        },
        []string{"result"}, // result: allowed, denied, error
    )

    opaRequestsLatency = prometheus.NewHistogramVec(
        prometheus.HistogramOpts{
            Name:    "loxilb_opa_requests_latency_microseconds",
            Help:    "OPA authorization request latency in microseconds",
            Buckets: []float64{100, 1000, 10000, 50000, 100000},
        },
        []string{"cache"}, // cache: hit, miss
    )

    opaCacheHitRate = prometheus.NewGaugeVec(
        prometheus.GaugeOpts{
            Name: "loxilb_opa_cache_hit_rate",
            Help: "OPA policy cache hit rate (percentage)",
        },
        []string{},
    )
)

func init() {
    // Register OPA metrics
    prometheus.MustRegister(opaRequestsTotal)
    prometheus.MustRegister(opaRequestsLatency)
    prometheus.MustRegister(opaCacheHitRate)
}
```

### Step 4: Add CGO Export Function

```go
// File: pkg/loxinet/dpebpf_linux.go
// Line: ~800 (after existing CGO exports)

// UpdateOPAMetrics updates Prometheus metrics from C global stats
func UpdateOPAMetrics() {
    // #ifdef HAVE_OPA_L7
    // extern opa_metrics_t opa_get_metrics(void);
    // #endif

    if !globalOPAConfig.Enabled {
        return
    }

    // Get metrics snapshot from C
    metrics := C.opa_get_metrics()

    // Update counters
    opaRequestsTotal.WithLabelValues("allowed").Add(float64(metrics.opa_requests_allowed))
    opaRequestsTotal.WithLabelValues("denied").Add(float64(metrics.opa_requests_denied))
    opaRequestsTotal.WithLabelValues("error").Add(float64(metrics.opa_requests_errors))

    // Update latency histogram
    opaRequestsLatency.WithLabelValues("hit").Observe(float64(metrics.opa_latency_us_bucket_100))
    opaRequestsLatency.WithLabelValues("miss").Observe(float64(metrics.opa_latency_us_bucket_1000))

    // Calculate cache hit rate
    totalRequests := float64(metrics.opa_cache_hits + metrics.opa_cache_misses)
    if totalRequests > 0 {
        hitRate := (float64(metrics.opa_cache_hits) / totalRequests) * 100.0
        opaCacheHitRate.WithLabelValues().Set(hitRate)
    }
}
```

---

## Configuration Integration

### Environment Variables

```bash
# Enable OPA L7 Active Mode
OPA_ACTIVE_MODE=true

# OPA Server URL
OPA_URL=http://opa-server:8181

# Query timeout (milliseconds)
OPA_TIMEOUT_MS=5000

# Policy cache settings
OPA_CACHE_SIZE=10000
OPA_CACHE_TTL=30

# Fail-open vs fail-closed
OPA_FAIL_OPEN=false  # Fail-closed (deny on OPA error) - RECOMMENDED for production
```

### Kubernetes ConfigMap

```yaml
apiVersion: v1
kind: ConfigMap
metadata:
  name: loxilb-opa-config
  namespace: kube-system
data:
  OPA_ACTIVE_MODE: "true"
  OPA_URL: "http://opa.loxilb-system.svc.cluster.local:8181"
  OPA_TIMEOUT_MS: "5000"
  OPA_CACHE_SIZE: "10000"
  OPA_CACHE_TTL: "30"
  OPA_FAIL_OPEN: "false"
```

### LoxiLB DaemonSet Integration

```yaml
apiVersion: apps/v1
kind: DaemonSet
metadata:
  name: loxilb
  namespace: kube-system
spec:
  template:
    spec:
      containers:
      - name: loxilb
        image: ghcr.io/loxilb-io/loxilb:latest
        envFrom:
        - configMapRef:
            name: loxilb-opa-config  # Load OPA config from ConfigMap
```

---

## Integration Testing Checklist

### Build Verification
- [ ] Clean build with `HAVE_OPA_L7` defined
- [ ] Clean build without `HAVE_OPA_L7` (backward compatibility)
- [ ] No compiler warnings or errors
- [ ] Linker resolves all OPA symbols

### Runtime Verification
- [ ] LoxiLB starts without OPA (default behavior unchanged)
- [ ] LoxiLB starts with OPA enabled (`OPA_ACTIVE_MODE=true`)
- [ ] Authorization hook executes on HTTP requests
- [ ] Cache hit/miss counters increment correctly
- [ ] Prometheus metrics exported successfully

### Functional Testing
- [ ] Authorized requests forwarded to backend
- [ ] Denied requests receive 403 Forbidden
- [ ] OPA unreachable: fail-closed denies requests
- [ ] OPA unreachable: fail-open allows requests
- [ ] Policy cache reduces OPA query latency

---

## Rollback Plan

### Disable at Runtime
```bash
# Restart LoxiLB without OPA
kubectl set env daemonset/loxilb -n kube-system OPA_ACTIVE_MODE=false
kubectl rollout restart daemonset/loxilb -n kube-system
```

### Disable at Compile Time
```bash
# Rebuild without OPA support
make clean
OPA_L7_ENABLED=0 make build
```

### Remove Code Changes
```bash
# Revert Git commits
git revert <commit-hash>
```

---

## Next Steps

### For API Details
- Review **OPA_L7_API_SPECIFICATIONS.md** for OPA input/output formats and REST API changes

### For Deployment
- Review **OPA_L7_DEPLOYMENT.md** for Kubernetes deployment manifests

### For Testing
- Review **OPA_L7_TESTING.md** for comprehensive test strategy

---

**Last Updated:** 2026-01-12
**Next Review:** 2026-04-12
