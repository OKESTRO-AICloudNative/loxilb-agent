# OPA L7 Active Mode - Component Design

**Document:** OPA_L7_COMPONENTS.md
**Version:** 1.0
**Date:** 2026-01-12
**Audience:** Implementation Engineers

---

## Table of Contents

1. [Component Overview](#component-overview)
2. [Authorization Handler](#authorization-handler)
3. [OPA Client Library](#opa-client-library)
4. [Policy Cache](#policy-cache)
5. [Metrics Collector](#metrics-collector)
6. [Data Structures](#data-structures)
7. [Error Handling](#error-handling)

---

## Component Overview

### Architecture

```
┌─────────────────────────────────────────────────────────────┐
│                  OPA L7 Authorization Module                │
│                   (loxilb-ebpf/common/)                     │
│                                                             │
│  ┌───────────────────────────────────────────────────────┐  │
│  │  opa_handler.c - Authorization Handler                │  │
│  │   • Request context extraction                        │  │
│  │   • OPA input document builder                        │  │
│  │   • Decision enforcement                              │  │
│  │   • Integration with sockproxy.c                      │  │
│  └───────────────────────────────────────────────────────┘  │
│                          ▲                                  │
│                          │                                  │
│  ┌───────────────────────┴───────────────────────────────┐  │
│  │  opa_client.c - OPA HTTP Client                       │  │
│  │   • HTTP request builder                              │  │
│  │   • JSON serialization/deserialization                │  │
│  │   • Connection pooling                                │  │
│  │   • Error handling and retries                        │  │
│  └───────────────────────────────────────────────────────┘  │
│                          ▲                                  │
│                          │                                  │
│  ┌───────────────────────┴───────────────────────────────┐  │
│  │  opa_cache.c - Policy Cache                           │  │
│  │   • In-memory hash map (uthash)                       │  │
│  │   • TTL-based expiration                              │  │
│  │   • LRU eviction                                      │  │
│  │   • Thread-safe operations                            │  │
│  └───────────────────────────────────────────────────────┘  │
│                                                             │
│  ┌───────────────────────────────────────────────────────┐  │
│  │  opa_metrics.c - Prometheus Metrics                   │  │
│  │   • Authorization counters                            │  │
│  │   • Latency histograms                                │  │
│  │   • Cache hit/miss rates                              │  │
│  └───────────────────────────────────────────────────────┘  │
└─────────────────────────────────────────────────────────────┘
```

---

## Authorization Handler

### File: `loxilb-ebpf/common/opa_handler.c`

**Purpose:** Main entry point for OPA authorization, called from sockproxy.c

### Functions

#### `opa_authorize_request()`

```c
/**
 * Authorize HTTP request using OPA policy
 *
 * @param pfe       Proxy file descriptor entry (contains request context)
 * @param result    Output: authorization result
 * @return          0 on success, -1 on error
 */
int opa_authorize_request(proxy_fd_ent_t *pfe, opa_auth_result_t *result);
```

**Implementation Steps:**

1. **Extract Request Context**
   ```c
   // Extract from pfe structure
   const char *method = llhttp_method_name(llhttp_get_method(&pfe->parser));
   const char *path = pfe->request_path;
   const char *host = pfe->host_url;

   // Extract headers (Authorization, X-Forwarded-For, etc.)
   opa_headers_t headers;
   extract_http_headers(pfe, &headers);

   // Extract client IP
   uint32_t client_ip = pfe->client_ip;
   ```

2. **Build OPA Input Document**
   ```c
   opa_input_t input;
   memset(&input, 0, sizeof(input));

   // Request attributes
   strncpy(input.request.method, method, sizeof(input.request.method) - 1);
   strncpy(input.request.path, path, sizeof(input.request.path) - 1);
   strncpy(input.request.host, host, sizeof(input.request.host) - 1);

   // Headers
   input.request.headers = &headers;

   // Client info
   input.client.ip = client_ip;

   // JWT token (if present)
   if (headers.authorization) {
       extract_jwt_token(headers.authorization, &input.jwt);
   }
   ```

3. **Generate Cache Key**
   ```c
   uint64_t cache_key = generate_cache_key(client_ip, path, method,
                                            headers.authorization);
   ```

4. **Check Policy Cache**
   ```c
   opa_cache_entry_t *cached = policy_cache_get(cache_key);
   if (cached && !is_expired(cached)) {
       // Cache hit
       result->allowed = cached->allowed;
       result->reason = "cache_hit";
       atomic_fetch_add(&global_stats.opa_cache_hits, 1);
       return 0;
   }

   atomic_fetch_add(&global_stats.opa_cache_misses, 1);
   ```

5. **Query OPA Server**
   ```c
   opa_decision_t decision;
   int ret = opa_client_query(&input, &decision);
   if (ret < 0) {
       // Handle OPA error
       return handle_opa_error(pfe, result);
   }
   ```

6. **Store Result in Cache**
   ```c
   policy_cache_set(cache_key, &decision, g_opa_config.cache_ttl);
   ```

7. **Return Authorization Decision**
   ```c
   result->allowed = decision.allow;
   result->reason = decision.reason;
   result->http_status = decision.allow ? 0 : 403;

   // Update metrics
   if (decision.allow) {
       atomic_fetch_add(&global_stats.opa_requests_allowed, 1);
   } else {
       atomic_fetch_add(&global_stats.opa_requests_denied, 1);
   }

   return 0;
   ```

---

#### `opa_init()`

```c
/**
 * Initialize OPA authorization module
 *
 * @param config    OPA configuration (URL, timeout, cache TTL)
 * @return          0 on success, -1 on error
 */
int opa_init(opa_config_t *config);
```

**Implementation:**
```c
int opa_init(opa_config_t *config) {
    if (!config) {
        log_error("[OPA] Invalid configuration");
        return -1;
    }

    // Save global configuration
    memcpy(&g_opa_config, config, sizeof(opa_config_t));

    // Initialize OPA client
    if (opa_client_init(config->opa_url, config->timeout_ms) < 0) {
        log_error("[OPA] Failed to initialize OPA client");
        return -1;
    }

    // Initialize policy cache
    if (policy_cache_init(config->cache_size, config->cache_ttl) < 0) {
        log_error("[OPA] Failed to initialize policy cache");
        return -1;
    }

    // Initialize metrics
    opa_metrics_init();

    log_info("[OPA] Authorization module initialized: url=%s cache_ttl=%ds",
             config->opa_url, config->cache_ttl);

    return 0;
}
```

---

#### `opa_cleanup()`

```c
/**
 * Cleanup OPA authorization module
 */
void opa_cleanup(void);
```

**Implementation:**
```c
void opa_cleanup(void) {
    policy_cache_cleanup();
    opa_client_cleanup();
    log_info("[OPA] Authorization module cleaned up");
}
```

---

## OPA Client Library

### File: `loxilb-ebpf/common/opa_client.c`

**Purpose:** HTTP client for querying OPA server

### Functions

#### `opa_client_query()`

```c
/**
 * Query OPA server for authorization decision
 *
 * @param input     OPA input document
 * @param decision  Output: OPA decision
 * @return          0 on success, -1 on error
 */
int opa_client_query(const opa_input_t *input, opa_decision_t *decision);
```

**Implementation:**

1. **Build JSON Request Body**
   ```c
   char json_buf[8192];
   int json_len = build_opa_input_json(input, json_buf, sizeof(json_buf));
   if (json_len < 0) {
       log_error("[OPA] Failed to build JSON request");
       return -1;
   }
   ```

2. **Create HTTP Request**
   ```c
   char http_request[16384];
   snprintf(http_request, sizeof(http_request),
            "POST /v1/data/loxilb/l7/allow HTTP/1.1\r\n"
            "Host: %s\r\n"
            "Content-Type: application/json\r\n"
            "Content-Length: %d\r\n"
            "Connection: keep-alive\r\n"
            "\r\n"
            "%s",
            g_opa_config.opa_host, json_len, json_buf);
   ```

3. **Send Request to OPA**
   ```c
   int sock = get_opa_connection();  // Connection pooling
   if (sock < 0) {
       log_error("[OPA] Failed to get OPA connection");
       return -1;
   }

   ssize_t sent = send(sock, http_request, strlen(http_request), 0);
   if (sent < 0) {
       log_error("[OPA] Failed to send request: %s", strerror(errno));
       release_opa_connection(sock, 1);  // Mark connection as broken
       return -1;
   }
   ```

4. **Receive Response**
   ```c
   char response[16384];
   ssize_t received = recv(sock, response, sizeof(response) - 1, 0);
   if (received <= 0) {
       log_error("[OPA] Failed to receive response");
       release_opa_connection(sock, 1);
       return -1;
   }
   response[received] = '\0';

   release_opa_connection(sock, 0);  // Return connection to pool
   ```

5. **Parse HTTP Response**
   ```c
   // Parse HTTP status line
   int status_code = parse_http_status(response);
   if (status_code != 200) {
       log_error("[OPA] OPA returned status %d", status_code);
       return -1;
   }

   // Extract JSON body
   const char *body = strstr(response, "\r\n\r\n");
   if (!body) {
       log_error("[OPA] Invalid HTTP response");
       return -1;
   }
   body += 4;
   ```

6. **Parse JSON Decision**
   ```c
   if (parse_opa_decision_json(body, decision) < 0) {
       log_error("[OPA] Failed to parse OPA decision");
       return -1;
   }
   ```

7. **Return Decision**
   ```c
   log_debug("[OPA] Decision: allow=%d reason=%s",
             decision->allow, decision->reason);
   return 0;
   ```

---

#### Connection Pooling

```c
/**
 * Connection pool for OPA HTTP requests
 * Reuses TCP connections to reduce latency
 */
#define OPA_CONN_POOL_SIZE 10

typedef struct {
    int sock;
    time_t last_used;
    int in_use;
} opa_conn_t;

static opa_conn_t g_conn_pool[OPA_CONN_POOL_SIZE];
static pthread_mutex_t g_conn_pool_lock = PTHREAD_MUTEX_INITIALIZER;

int get_opa_connection(void) {
    pthread_mutex_lock(&g_conn_pool_lock);

    // Find available connection
    for (int i = 0; i < OPA_CONN_POOL_SIZE; i++) {
        if (!g_conn_pool[i].in_use && g_conn_pool[i].sock > 0) {
            // Check if connection is still alive
            if (time(NULL) - g_conn_pool[i].last_used < 60) {
                g_conn_pool[i].in_use = 1;
                pthread_mutex_unlock(&g_conn_pool_lock);
                return g_conn_pool[i].sock;
            } else {
                // Connection expired, close it
                close(g_conn_pool[i].sock);
                g_conn_pool[i].sock = -1;
            }
        }
    }

    pthread_mutex_unlock(&g_conn_pool_lock);

    // Create new connection
    int sock = connect_to_opa();
    if (sock < 0) {
        return -1;
    }

    // Add to pool
    pthread_mutex_lock(&g_conn_pool_lock);
    for (int i = 0; i < OPA_CONN_POOL_SIZE; i++) {
        if (g_conn_pool[i].sock < 0) {
            g_conn_pool[i].sock = sock;
            g_conn_pool[i].last_used = time(NULL);
            g_conn_pool[i].in_use = 1;
            pthread_mutex_unlock(&g_conn_pool_lock);
            return sock;
        }
    }
    pthread_mutex_unlock(&g_conn_pool_lock);

    // Pool full, return standalone connection
    return sock;
}

void release_opa_connection(int sock, int broken) {
    pthread_mutex_lock(&g_conn_pool_lock);

    for (int i = 0; i < OPA_CONN_POOL_SIZE; i++) {
        if (g_conn_pool[i].sock == sock) {
            if (broken) {
                close(sock);
                g_conn_pool[i].sock = -1;
            } else {
                g_conn_pool[i].last_used = time(NULL);
                g_conn_pool[i].in_use = 0;
            }
            break;
        }
    }

    pthread_mutex_unlock(&g_conn_pool_lock);
}
```

---

## Policy Cache

### File: `loxilb-ebpf/common/opa_cache.c`

**Purpose:** In-memory cache for authorization decisions

### Data Structure

```c
typedef struct opa_cache_entry {
    uint64_t key;              // Cache key (hash)
    uint8_t allowed;           // Authorization decision
    char reason[128];          // Reason for decision
    time_t created_at;         // Creation timestamp
    time_t expires_at;         // Expiration timestamp
    uint32_t hit_count;        // Cache hit counter
    UT_hash_handle hh;         // uthash handle
} opa_cache_entry_t;

static opa_cache_entry_t *g_policy_cache = NULL;
static pthread_rwlock_t g_cache_lock = PTHREAD_RWLOCK_INITIALIZER;
static uint32_t g_cache_size = 0;
static uint32_t g_cache_max_size = 10000;
static uint32_t g_cache_ttl = 30;  // seconds
```

### Functions

#### `policy_cache_get()`

```c
/**
 * Get cached authorization decision
 *
 * @param key       Cache key
 * @return          Cached entry or NULL if not found/expired
 */
opa_cache_entry_t* policy_cache_get(uint64_t key) {
    pthread_rwlock_rdlock(&g_cache_lock);

    opa_cache_entry_t *entry = NULL;
    HASH_FIND(hh, g_policy_cache, &key, sizeof(uint64_t), entry);

    if (entry) {
        // Check expiration
        if (time(NULL) > entry->expires_at) {
            pthread_rwlock_unlock(&g_cache_lock);

            // Delete expired entry
            pthread_rwlock_wrlock(&g_cache_lock);
            HASH_DEL(g_policy_cache, entry);
            free(entry);
            g_cache_size--;
            pthread_rwlock_unlock(&g_cache_lock);

            return NULL;
        }

        // Update hit count
        __sync_fetch_and_add(&entry->hit_count, 1);
    }

    pthread_rwlock_unlock(&g_cache_lock);
    return entry;
}
```

#### `policy_cache_set()`

```c
/**
 * Store authorization decision in cache
 *
 * @param key       Cache key
 * @param decision  OPA decision
 * @param ttl       Time-to-live in seconds
 * @return          0 on success, -1 on error
 */
int policy_cache_set(uint64_t key, const opa_decision_t *decision, uint32_t ttl) {
    // Check if cache is full
    if (g_cache_size >= g_cache_max_size) {
        // Evict LRU entry
        evict_lru_entry();
    }

    // Create new entry
    opa_cache_entry_t *entry = malloc(sizeof(opa_cache_entry_t));
    if (!entry) {
        log_error("[OPA_CACHE] Out of memory");
        return -1;
    }

    entry->key = key;
    entry->allowed = decision->allow;
    strncpy(entry->reason, decision->reason, sizeof(entry->reason) - 1);
    entry->created_at = time(NULL);
    entry->expires_at = entry->created_at + ttl;
    entry->hit_count = 0;

    pthread_rwlock_wrlock(&g_cache_lock);
    HASH_ADD(hh, g_policy_cache, key, sizeof(uint64_t), entry);
    g_cache_size++;
    pthread_rwlock_unlock(&g_cache_lock);

    return 0;
}
```

#### `evict_lru_entry()`

```c
/**
 * Evict least recently used entry from cache
 */
static void evict_lru_entry(void) {
    pthread_rwlock_wrlock(&g_cache_lock);

    if (!g_policy_cache) {
        pthread_rwlock_unlock(&g_cache_lock);
        return;
    }

    // Find entry with lowest hit count and oldest creation time
    opa_cache_entry_t *lru = NULL, *entry, *tmp;
    HASH_ITER(hh, g_policy_cache, entry, tmp) {
        if (!lru || entry->hit_count < lru->hit_count) {
            lru = entry;
        }
    }

    if (lru) {
        HASH_DEL(g_policy_cache, lru);
        free(lru);
        g_cache_size--;
    }

    pthread_rwlock_unlock(&g_cache_lock);
}
```

---

## Metrics Collector

### File: `loxilb-ebpf/common/opa_metrics.c`

**Purpose:** Prometheus metrics for OPA authorization

### Global Metrics

```c
typedef struct {
    // Counters
    _Atomic uint64_t opa_requests_total;
    _Atomic uint64_t opa_requests_allowed;
    _Atomic uint64_t opa_requests_denied;
    _Atomic uint64_t opa_requests_errors;
    _Atomic uint64_t opa_cache_hits;
    _Atomic uint64_t opa_cache_misses;

    // Latency histogram buckets (microseconds)
    _Atomic uint64_t opa_latency_us_bucket_100;    // < 100 μs
    _Atomic uint64_t opa_latency_us_bucket_1000;   // < 1 ms
    _Atomic uint64_t opa_latency_us_bucket_10000;  // < 10 ms
    _Atomic uint64_t opa_latency_us_bucket_50000;  // < 50 ms
    _Atomic uint64_t opa_latency_us_bucket_inf;    // > 50 ms
} opa_metrics_t;

extern opa_metrics_t global_opa_metrics;
```

### Export Function

```c
/**
 * Get OPA metrics snapshot for Prometheus
 * Called by Go prometheus.go via CGO
 */
opa_metrics_t opa_get_metrics(void) {
    opa_metrics_t snapshot;

    snapshot.opa_requests_total = atomic_load(&global_opa_metrics.opa_requests_total);
    snapshot.opa_requests_allowed = atomic_load(&global_opa_metrics.opa_requests_allowed);
    snapshot.opa_requests_denied = atomic_load(&global_opa_metrics.opa_requests_denied);
    snapshot.opa_requests_errors = atomic_load(&global_opa_metrics.opa_requests_errors);
    snapshot.opa_cache_hits = atomic_load(&global_opa_metrics.opa_cache_hits);
    snapshot.opa_cache_misses = atomic_load(&global_opa_metrics.opa_cache_misses);

    // Histogram buckets
    snapshot.opa_latency_us_bucket_100 = atomic_load(&global_opa_metrics.opa_latency_us_bucket_100);
    snapshot.opa_latency_us_bucket_1000 = atomic_load(&global_opa_metrics.opa_latency_us_bucket_1000);
    snapshot.opa_latency_us_bucket_10000 = atomic_load(&global_opa_metrics.opa_latency_us_bucket_10000);
    snapshot.opa_latency_us_bucket_50000 = atomic_load(&global_opa_metrics.opa_latency_us_bucket_50000);
    snapshot.opa_latency_us_bucket_inf = atomic_load(&global_opa_metrics.opa_latency_us_bucket_inf);

    return snapshot;
}
```

---

## Data Structures

### OPA Input Document

```c
typedef struct {
    struct {
        char method[16];           // HTTP method (GET, POST, etc.)
        char path[512];            // URL path
        char host[256];            // Host header
        opa_headers_t *headers;    // HTTP headers
    } request;

    struct {
        uint32_t ip;               // Client IP address (network byte order)
    } client;

    struct {
        char raw_token[2048];      // Raw JWT token
        char subject[256];         // JWT sub claim
        char issuer[256];          // JWT iss claim
        time_t expiration;         // JWT exp claim
        char role[64];             // JWT role claim (custom)
        char tenant_id[64];        // JWT tenant_id claim (custom)
    } jwt;
} opa_input_t;
```

### OPA Decision

```c
typedef struct {
    uint8_t allow;                 // 1 = allow, 0 = deny
    char reason[128];              // Human-readable reason
    char user_id[64];              // Authenticated user ID (if available)
    char user_role[64];            // User role (if available)
} opa_decision_t;
```

### OPA Configuration

```c
typedef struct {
    char opa_url[256];             // OPA server URL
    char opa_host[256];            // OPA server hostname (for HTTP Host header)
    uint16_t opa_port;             // OPA server port
    uint32_t timeout_ms;           // Query timeout in milliseconds
    uint32_t cache_size;           // Max cache entries
    uint32_t cache_ttl;            // Cache TTL in seconds
    uint8_t fail_open;             // 1 = fail open, 0 = fail closed
} opa_config_t;
```

### Authorization Result

```c
typedef struct {
    uint8_t allowed;               // 1 = allowed, 0 = denied
    char reason[128];              // Reason for decision
    int http_status;               // HTTP status code to return (0 if allowed)
    char user_id[64];              // Authenticated user ID
} opa_auth_result_t;
```

---

## Error Handling

### Error Codes

```c
#define OPA_SUCCESS           0
#define OPA_ERR_INVALID_ARGS  -1
#define OPA_ERR_NETWORK       -2
#define OPA_ERR_TIMEOUT       -3
#define OPA_ERR_PARSE         -4
#define OPA_ERR_OPA_ERROR     -5
#define OPA_ERR_CACHE_FULL    -6
```

### Error Handling Strategy

**OPA Server Unreachable:**
```c
if (opa_client_query(&input, &decision) < 0) {
    if (g_opa_config.fail_open) {
        // Fail open: allow request
        log_warn("[OPA] OPA unreachable, failing open");
        result->allowed = 1;
        result->reason = "opa_unavailable_fail_open";
        atomic_fetch_add(&global_opa_metrics.opa_requests_errors, 1);
        return 0;
    } else {
        // Fail closed: deny request
        log_error("[OPA] OPA unreachable, failing closed");
        result->allowed = 0;
        result->reason = "opa_unavailable_fail_closed";
        result->http_status = 503;
        atomic_fetch_add(&global_opa_metrics.opa_requests_errors, 1);
        return 0;
    }
}
```

**JSON Parsing Error:**
```c
if (parse_opa_decision_json(body, decision) < 0) {
    log_error("[OPA] Invalid JSON response from OPA");
    result->allowed = 0;
    result->reason = "opa_invalid_response";
    result->http_status = 500;
    atomic_fetch_add(&global_opa_metrics.opa_requests_errors, 1);
    return 0;
}
```

---

## Next Steps

### For Integration
- Review **OPA_L7_INTEGRATION_POINTS.md** for sockproxy.c modifications

### For API Details
- Review **OPA_L7_API_SPECIFICATIONS.md** for JSON formats and OPA policies

### For Deployment
- Review **OPA_L7_DEPLOYMENT.md** for compilation flags and configuration

---

**Last Updated:** 2026-01-12
**Next Review:** 2026-04-12
