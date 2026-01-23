# P1 Semantic Cache - Architecture Design

**Document Version:** 1.0  
**Date:** 2025-11-23  
**Parent:** `01_EXECUTIVE_SUMMARY.md`

---

## 1. System Architecture Overview

### High-Level Architecture

```
┌─────────────────────────────────────────────────────────────────┐
│                         Client Layer                            │
│  (Kong/Istio/Envoy or Direct vLLM Clients)                      │
└────────────────┬────────────────────────────────────────────────┘
                 │ HTTP/HTTPS
                 ↓
┌─────────────────────────────────────────────────────────────────┐
│                    loxilb-enterprise (L4 LB)                    │
│  ┌───────────────────────────────────────────────────────────┐  │
│  │ 1. TLS Termination (kTLS offload)                         │  │
│  │    - SSL_accept() with kernel TLS offload                 │  │
│  │    - Certificate validation                               │  │
│  └───────────────────────────────────────────────────────────┘  │
│  ┌───────────────────────────────────────────────────────────┐  │
│  │ 2. HTTP Parsing (llhttp)                                  │  │
│  │    - Extract headers (X-Conversation-ID, Host)            │  │
│  │    - Parse JSON body (messages[], model, lora_adapter)    │  │
│  │    - Compute prefix hash (xxHash64)                       │  │
│  └───────────────────────────────────────────────────────────┘  │
│  ┌───────────────────────────────────────────────────────────┐  │
│  │ 3. 🆕 P1 SEMANTIC CACHE LOOKUP                            │  │
│  │    ┌─────────────────────────────────────────────────┐    │  │
│  │    │ Redis GET(cache_key)                            │    │  │
│  │    │   cache_key = hash(prompt+model+temp+top_p)     │    │  │
│  │    │                                                 │    │  │
│  │    │ IF HIT:                                         │    │  │
│  │    │   ├─ Deserialize cached response                │    │  │
│  │    │   ├─ Send HTTP 200 + cached JSON to client      │    │  │
│  │    │   ├─ Update cache hit stats                     │    │  │
│  │    │   └─ DONE (skip steps 4-7) ✅ ~5ms              │    │  │
│  │    │                                                 │    │  │
│  │    │ IF MISS:                                        │    │  │
│  │    │   ├─ Continue to step 4 (CHWBL routing)         │    │  │
│  │    │   └─ Update cache miss stats                    │    │  │
│  │    └─────────────────────────────────────────────────┘    │  │
│  └───────────────────────────────────────────────────────────┘  │
│  ┌───────────────────────────────────────────────────────────┐  │
│  │ 4. Conversation Affinity (CHWBL Tier 1)                   │  │
│  │    - Hash table lookup: conv_id → endpoint                │  │
│  │    - IF found: route to cached endpoint (~500ns)          │  │
│  │    - IF not found: continue to Tier 2                     │  │
│  └───────────────────────────────────────────────────────────┘  │
│  ┌───────────────────────────────────────────────────────────┐  │
│  │ 5. GPU-Aware Selection (CHWBL Tier 2)                     │  │
│  │    - Fetch vLLM metrics (gpu_cache_usage_perc, queue)     │  │
│  │    - Score endpoints by GPU utilization                   │  │
│  │    - Select best endpoint (~2μs for 3 workers)            │  │
│  └───────────────────────────────────────────────────────────┘  │
│  ┌───────────────────────────────────────────────────────────┐  │
│  │ 6. Hash Ring Fallback (CHWBL Tier 3)                      │  │
│  │    - Binary search on consistent hash ring                │  │
│  │    - Map prefix_hash → virtual node → endpoint            │  │
│  │    - Bounded loads enforcement (~100ns)                   │  │
│  └───────────────────────────────────────────────────────────┘  │
│  ┌───────────────────────────────────────────────────────────┐  │
│  │ 7. Health Check & Circuit Breaker                         │  │
│  │    - Validate endpoint health (inv flag, circuit state)   │  │
│  │    - Fallback to next healthy endpoint if needed          │  │
│  └───────────────────────────────────────────────────────────┘  │
└────────────────┬────────────────────────────────────────────────┘
                 │ HTTP (proxy_multiplexor)
                 ↓
┌─────────────────────────────────────────────────────────────────┐
│                      vLLM Backend Cluster                       │
│  ┌──────────────┐  ┌──────────────┐  ┌──────────────┐           │
│  │ vLLM GPU 1   │  │ vLLM GPU 2   │  │ vLLM GPU 3   │           │
│  │ Cache: 75%   │  │ Cache: 82%   │  │ Cache: 68%   │           │
│  │ Queue: 2     │  │ Queue: 5     │  │ Queue: 1     │           │
│  └──────────────┘  └──────────────┘  └──────────────┘           │
└────────────────┬────────────────────────────────────────────────┘
                 │ LLM Response
                 ↓
┌─────────────────────────────────────────────────────────────────┐
│              🆕 P1 SEMANTIC CACHE WRITE-BACK                    │
│  ┌───────────────────────────────────────────────────────────┐  │
│  │ xSync Backend: Replicate to cluster nodes via gRPC       │  │
│  │      OR                                                │  │
│  │ Redis Cluster Backend: SET(cache_key, response, TTL)  │  │
│  │                                                        │  │
│  │   - Serialize vLLM response JSON                      │  │
│  │   - Store with per-model TTL (default: 1 hour)        │  │
│  │   - Non-blocking write (fire-and-forget)              │  │
│  │   - Update cache write stats                          │  │
│  └───────────────────────────────────────────────────────────┘  │
└────────────────┴─────────────────────────────────────────────────┘
                 │ HTTP Response
                 ↓
              Client
```

---

## 2. Component Architecture

### 2.1 Backend Abstraction Layer (Strategy Pattern)

**Files:** 
- `loxilb-ebpf/common/semantic_cache_backend.h` (NEW - abstract interface)
- `loxilb-ebpf/common/semantic_cache_backend_xsync.c` (NEW - xSync implementation)
- `loxilb-ebpf/common/semantic_cache_backend_redis.c` (NEW - Redis Cluster implementation)
- `loxilb-ebpf/common/semantic_cache.c` (NEW - frontend wrapper)
- `loxilb-ebpf/common/semantic_cache.h` (NEW - public API)

#### 2.1.1 Abstract Backend Interface

```c
// semantic_cache_backend.h

#ifndef __SEMANTIC_CACHE_BACKEND_H__
#define __SEMANTIC_CACHE_BACKEND_H__

#include <stdint.h>
#include <stdlib.h>

// ============================================================================
// Backend Types
// ============================================================================

typedef enum {
    CACHE_BACKEND_NONE = 0,
    CACHE_BACKEND_XSYNC = 1,      // In-memory + xSync cluster replication
    CACHE_BACKEND_REDIS_CLUSTER = 2,  // External Redis Cluster
} cache_backend_type_t;

// ============================================================================
// Common Data Structures
// ============================================================================

// Cache configuration (backend-agnostic)
typedef struct semantic_cache_config {
    cache_backend_type_t backend;  // Backend type
    
    // Common settings
    uint32_t default_ttl_sec;      // Default TTL in seconds
    uint32_t max_response_size;    // Max response size to cache (bytes)
    uint32_t timeout_ms;           // Operation timeout (ms)
    uint8_t enabled;               // 1 = caching enabled, 0 = disabled
    
    // xSync backend config (when backend = CACHE_BACKEND_XSYNC)
    struct {
        uint32_t hash_table_size;  // Local hash table size (entries)
        uint8_t replicate;         // 1 = replicate to cluster, 0 = local only
    } xsync;
    
    // Redis Cluster backend config (when backend = CACHE_BACKEND_REDIS_CLUSTER)
    struct {
        char cluster_nodes[1024];  // "host1:port1,host2:port2,..."
        char password[256];        // AUTH password (empty if none)
        int db;                    // Database number (0-15)
    } redis;
} semantic_cache_config_t;

// Cache statistics (backend-agnostic)
typedef struct semantic_cache_stats {
    _Atomic uint64_t lookups_total;
    _Atomic uint64_t hits_total;
    _Atomic uint64_t misses_total;
    _Atomic uint64_t writes_total;
    _Atomic uint64_t write_errors;
    _Atomic uint64_t lookup_errors;
    
    _Atomic uint64_t hit_latency_sum_us;
    _Atomic uint64_t miss_latency_sum_us;
    
    uint64_t last_reset_ts;
} semantic_cache_stats_t;

// ============================================================================
// Backend Interface (Virtual Function Table)
// ============================================================================

typedef struct cache_backend_ops {
    // Backend type identifier
    cache_backend_type_t type;
    
    // Initialize backend
    int (*init)(semantic_cache_config_t *config, void **ctx_out);
    
    // Shutdown backend
    void (*shutdown)(void *ctx);
    
    // Lookup cached response
    // Returns: 0 on HIT, -1 on MISS, -2 on ERROR
    int (*lookup)(void *ctx, const char *cache_key,
                  char *response_out, size_t *response_len_out,
                  size_t max_response_len);
    
    // Store response in cache
    // Returns: 0 on SUCCESS, -1 on ERROR
    int (*store)(void *ctx, const char *cache_key,
                 const char *response, size_t response_len,
                 uint32_t ttl_sec);
    
    // Health check
    // Returns: 0 on HEALTHY, -1 on UNHEALTHY
    int (*health_check)(void *ctx);
    
    // Get backend-specific stats (optional)
    void (*get_stats)(void *ctx, semantic_cache_stats_t *stats_out);
    
} cache_backend_ops_t;

// ============================================================================
// Backend Registration
// ============================================================================

// Get backend ops by type
const cache_backend_ops_t* get_cache_backend_ops(cache_backend_type_t type);

// Register backends (called during initialization)
extern const cache_backend_ops_t xsync_backend_ops;
extern const cache_backend_ops_t redis_cluster_backend_ops;

#endif /* __SEMANTIC_CACHE_BACKEND_H__ */
```

---

#### 2.1.2 xSync Backend Implementation

**File:** `loxilb-ebpf/common/semantic_cache_backend_xsync.c`

```c
// semantic_cache_backend_xsync.c

#include "semantic_cache_backend.h"
#include "xsync_client.h"  // LoxiLB's existing xSync infrastructure
#include <pthread.h>
#include <uthash.h>  // Hash table library

// ============================================================================
// xSync Backend Context
// ============================================================================

typedef struct cache_entry {
    char cache_key[256];        // Cache key (hash ID)
    char *response;             // Cached response
    size_t response_len;        // Response length
    uint64_t created_ts;        // Creation timestamp (seconds)
    uint32_t ttl_sec;           // TTL in seconds
    
    UT_hash_handle hh;          // uthash handle (for hash table)
} cache_entry_t;

typedef struct xsync_backend_ctx {
    cache_entry_t *cache_table;  // Hash table (uthash)
    pthread_rwlock_t table_lock; // RW lock for thread safety
    
    uint32_t max_entries;        // Max cache entries
    uint32_t default_ttl_sec;    // Default TTL
    uint8_t replicate_to_cluster;// 1 = replicate via xSync
    
    semantic_cache_stats_t stats;
} xsync_backend_ctx_t;

// ============================================================================
// Backend Operations
// ============================================================================

static int xsync_backend_init(semantic_cache_config_t *config, void **ctx_out)
{
    xsync_backend_ctx_t *ctx = calloc(1, sizeof(xsync_backend_ctx_t));
    if (!ctx) return -1;
    
    ctx->cache_table = NULL;  // uthash initializes to NULL
    pthread_rwlock_init(&ctx->table_lock, NULL);
    
    ctx->max_entries = config->xsync.hash_table_size;
    ctx->default_ttl_sec = config->default_ttl_sec;
    ctx->replicate_to_cluster = config->xsync.replicate;
    
    memset(&ctx->stats, 0, sizeof(ctx->stats));
    ctx->stats.last_reset_ts = time(NULL);
    
    *ctx_out = ctx;
    
    log_info("P1 Cache: xSync backend initialized (max_entries=%u, replicate=%d)",
             ctx->max_entries, ctx->replicate_to_cluster);
    
    return 0;
}

static void xsync_backend_shutdown(void *ctx)
{
    xsync_backend_ctx_t *xctx = (xsync_backend_ctx_t *)ctx;
    if (!xctx) return;
    
    pthread_rwlock_wrlock(&xctx->table_lock);
    
    // Free all cache entries
    cache_entry_t *entry, *tmp;
    HASH_ITER(hh, xctx->cache_table, entry, tmp) {
        HASH_DEL(xctx->cache_table, entry);
        free(entry->response);
        free(entry);
    }
    
    pthread_rwlock_unlock(&xctx->table_lock);
    pthread_rwlock_destroy(&xctx->table_lock);
    
    free(xctx);
    
    log_info("P1 Cache: xSync backend shutdown");
}

static int xsync_backend_lookup(void *ctx, const char *cache_key,
                                char *response_out, size_t *response_len_out,
                                size_t max_response_len)
{
    xsync_backend_ctx_t *xctx = (xsync_backend_ctx_t *)ctx;
    struct timeval start_tv, end_tv;
    gettimeofday(&start_tv, NULL);
    
    __atomic_fetch_add(&xctx->stats.lookups_total, 1, __ATOMIC_RELAXED);
    
    pthread_rwlock_rdlock(&xctx->table_lock);
    
    cache_entry_t *entry = NULL;
    HASH_FIND_STR(xctx->cache_table, cache_key, entry);
    
    if (!entry) {
        // MISS
        pthread_rwlock_unlock(&xctx->table_lock);
        __atomic_fetch_add(&xctx->stats.misses_total, 1, __ATOMIC_RELAXED);
        
        gettimeofday(&end_tv, NULL);
        uint64_t latency_us = (end_tv.tv_sec - start_tv.tv_sec) * 1000000 +
                              (end_tv.tv_usec - start_tv.tv_usec);
        __atomic_fetch_add(&xctx->stats.miss_latency_sum_us, latency_us, __ATOMIC_RELAXED);
        
        return -1;  // MISS
    }
    
    // Check TTL expiration
    uint64_t now = time(NULL);
    if (now > entry->created_ts + entry->ttl_sec) {
        // Expired - treat as MISS and remove entry
        pthread_rwlock_unlock(&xctx->table_lock);
        pthread_rwlock_wrlock(&xctx->table_lock);
        HASH_DEL(xctx->cache_table, entry);
        free(entry->response);
        free(entry);
        pthread_rwlock_unlock(&xctx->table_lock);
        
        __atomic_fetch_add(&xctx->stats.misses_total, 1, __ATOMIC_RELAXED);
        return -1;  // MISS (expired)
    }
    
    // HIT - copy response
    if (entry->response_len > max_response_len) {
        pthread_rwlock_unlock(&xctx->table_lock);
        log_warn("P1 Cache: Response too large (%zu > %zu)",
                 entry->response_len, max_response_len);
        return -2;  // ERROR
    }
    
    memcpy(response_out, entry->response, entry->response_len);
    *response_len_out = entry->response_len;
    
    pthread_rwlock_unlock(&xctx->table_lock);
    
    __atomic_fetch_add(&xctx->stats.hits_total, 1, __ATOMIC_RELAXED);
    
    gettimeofday(&end_tv, NULL);
    uint64_t latency_us = (end_tv.tv_sec - start_tv.tv_sec) * 1000000 +
                          (end_tv.tv_usec - start_tv.tv_usec);
    __atomic_fetch_add(&xctx->stats.hit_latency_sum_us, latency_us, __ATOMIC_RELAXED);
    
    return 0;  // HIT
}

static int xsync_backend_store(void *ctx, const char *cache_key,
                               const char *response, size_t response_len,
                               uint32_t ttl_sec)
{
    xsync_backend_ctx_t *xctx = (xsync_backend_ctx_t *)ctx;
    
    pthread_rwlock_wrlock(&xctx->table_lock);
    
    // Check if entry already exists (update)
    cache_entry_t *entry = NULL;
    HASH_FIND_STR(xctx->cache_table, cache_key, entry);
    
    if (entry) {
        // Update existing entry
        free(entry->response);
        entry->response = malloc(response_len);
        memcpy(entry->response, response, response_len);
        entry->response_len = response_len;
        entry->created_ts = time(NULL);
        entry->ttl_sec = ttl_sec;
    } else {
        // Add new entry
        entry = calloc(1, sizeof(cache_entry_t));
        strncpy(entry->cache_key, cache_key, sizeof(entry->cache_key) - 1);
        entry->response = malloc(response_len);
        memcpy(entry->response, response, response_len);
        entry->response_len = response_len;
        entry->created_ts = time(NULL);
        entry->ttl_sec = ttl_sec;
        
        HASH_ADD_STR(xctx->cache_table, cache_key, entry);
    }
    
    pthread_rwlock_unlock(&xctx->table_lock);
    
    // Replicate to cluster via xSync (if enabled)
    if (xctx->replicate_to_cluster) {
        // TODO: Extend xSync protocol with CacheAdd RPC
        // xsync_replicate_cache_entry(cache_key, response, response_len, ttl_sec);
    }
    
    __atomic_fetch_add(&xctx->stats.writes_total, 1, __ATOMIC_RELAXED);
    
    return 0;
}

static int xsync_backend_health_check(void *ctx)
{
    // xSync backend is always healthy if initialized
    return 0;
}

static void xsync_backend_get_stats(void *ctx, semantic_cache_stats_t *stats_out)
{
    xsync_backend_ctx_t *xctx = (xsync_backend_ctx_t *)ctx;
    if (!xctx || !stats_out) return;
    
    // Atomic reads
    stats_out->lookups_total = __atomic_load_n(&xctx->stats.lookups_total, __ATOMIC_RELAXED);
    stats_out->hits_total = __atomic_load_n(&xctx->stats.hits_total, __ATOMIC_RELAXED);
    stats_out->misses_total = __atomic_load_n(&xctx->stats.misses_total, __ATOMIC_RELAXED);
    stats_out->writes_total = __atomic_load_n(&xctx->stats.writes_total, __ATOMIC_RELAXED);
    stats_out->write_errors = __atomic_load_n(&xctx->stats.write_errors, __ATOMIC_RELAXED);
    stats_out->lookup_errors = __atomic_load_n(&xctx->stats.lookup_errors, __ATOMIC_RELAXED);
    stats_out->hit_latency_sum_us = __atomic_load_n(&xctx->stats.hit_latency_sum_us, __ATOMIC_RELAXED);
    stats_out->miss_latency_sum_us = __atomic_load_n(&xctx->stats.miss_latency_sum_us, __ATOMIC_RELAXED);
    stats_out->last_reset_ts = xctx->stats.last_reset_ts;
}

// ============================================================================
// Backend Registration
// ============================================================================

const cache_backend_ops_t xsync_backend_ops = {
    .type = CACHE_BACKEND_XSYNC,
    .init = xsync_backend_init,
    .shutdown = xsync_backend_shutdown,
    .lookup = xsync_backend_lookup,
    .store = xsync_backend_store,
    .health_check = xsync_backend_health_check,
    .get_stats = xsync_backend_get_stats,
};
```

---

### 2.2 Semantic Cache Manager (Frontend Wrapper)

**Note:** This section shows the abstract frontend API. Backend-specific implementations (xSync and Redis Cluster) are detailed in `04_BACKEND_INTEGRATION.md`.

**File:** `loxilb-ebpf/common/semantic_cache.h`

```c
// semantic_cache.h - Frontend API (backend-agnostic)

#ifndef __SEMANTIC_CACHE_H__
#define __SEMANTIC_CACHE_H__

#include <stdint.h>
#include <stdlib.h>
#include "semantic_cache_backend.h"  // Backend interface

// ============================================================================
// Cache Configuration (backend-agnostic)
// ============================================================================

typedef struct semantic_cache_config {
  cache_backend_type_t backend;    // CACHE_BACKEND_XSYNC or CACHE_BACKEND_REDIS_CLUSTER
  uint8_t enabled;                 // 1 = cache enabled
  uint32_t default_ttl_sec;        // Default TTL
  uint32_t max_response_size;      // Max cached response size
  uint32_t timeout_ms;             // Operation timeout
  
  // Backend-specific config (union based on backend type)
  union {
    struct {
      uint32_t hash_table_size;
      uint8_t replicate;
    } xsync;
    
    struct {
      char cluster_nodes[1024];
      char password[256];
      int db;
      uint32_t pool_size;
    } redis;
  } backend_config;
  
  // Per-model TTL

// ============================================================================
// Cache Statistics
// ============================================================================

typedef struct semantic_cache_stats {
  _Atomic uint64_t lookups_total;      // Total cache lookups
  _Atomic uint64_t hits_total;         // Total cache hits
  _Atomic uint64_t misses_total;       // Total cache misses
  _Atomic uint64_t writes_total;       // Total cache writes
  _Atomic uint64_t write_errors;       // Failed cache writes
  _Atomic uint64_t lookup_errors;      // Failed cache lookups
  _Atomic uint64_t evictions;          // LRU evictions (from Redis INFO)
  
  _Atomic uint64_t hit_latency_sum_us; // Sum of hit latencies (microseconds)
  _Atomic uint64_t miss_latency_sum_us;// Sum of miss latencies
  
  uint64_t last_reset_ts;              // Timestamp of last stats reset
} semantic_cache_stats_t;

// ============================================================================
// Redis Connection Pool
// ============================================================================

typedef struct redis_conn {
  redisContext *ctx;              // hiredis context
  pthread_mutex_t lock;           // Per-connection lock
  uint8_t in_use;                 // 1 = in use, 0 = available
  uint64_t last_used_ts;          // Timestamp of last use
  uint32_t error_count;           // Consecutive error count
} redis_conn_t;

#define REDIS_POOL_SIZE 8           // Connection pool size

typedef struct redis_pool {
  redis_conn_t conns[REDIS_POOL_SIZE];
  pthread_mutex_t pool_lock;      // Lock for pool management
  uint32_t conn_count;            // Active connections
  semantic_cache_config_t *config; // Pointer to config
} redis_pool_t;

// ============================================================================
// Global Cache Context
// ============================================================================

typedef struct semantic_cache_ctx {
  semantic_cache_config_t config;
  redis_pool_t *pool;
  semantic_cache_stats_t stats;
  pthread_rwlock_t lock;          // RW lock for config changes
  uint8_t initialized;            // 1 = initialized, 0 = not initialized
} semantic_cache_ctx_t;

// ============================================================================
// Public API
// ============================================================================

// Initialize semantic cache subsystem
int semantic_cache_init(semantic_cache_config_t *config);

// Shutdown semantic cache (close Redis connections)
void semantic_cache_shutdown(void);

// Lookup cached response
// Returns: 0 on HIT (response_out populated), -1 on MISS, -2 on ERROR
int semantic_cache_lookup(const char *cache_key, 
                          char *response_out, 
                          size_t *response_len_out,
                          size_t max_response_len);

// Store response in cache
// Returns: 0 on SUCCESS, -1 on ERROR
int semantic_cache_store(const char *cache_key,
                         const char *response,
                         size_t response_len,
                         uint32_t ttl_sec);

// Get current cache statistics
void semantic_cache_get_stats(semantic_cache_stats_t *stats_out);

// Reset cache statistics
void semantic_cache_reset_stats(void);

// Health check (test Redis connectivity)
int semantic_cache_health_check(void);

#endif /* __SEMANTIC_CACHE_H__ */
```

---

### 2.2 Integration Points

#### 2.2.1 sockproxy.c Modifications

**File:** `loxilb-ebpf/common/sockproxy.c`

**Integration Point 1: After HTTP Parsing, Before CHWBL**

```c
// Around line 4160 (after HTTP parsing complete)

if (pfe->http_pok && pfe->http_body_complete) {
  // ... existing prefix extraction code ...
  
  // 🆕 P1 SEMANTIC CACHE LOOKUP
  if (g_semantic_cache_enabled && pfe->prefix_key.valid) {
    char cache_key[SEMANTIC_CACHE_KEY_MAX_LEN];
    char cached_response[SEMANTIC_CACHE_RESPONSE_MAX];
    size_t cached_len = 0;
    
    // Generate cache key (see 03_CACHE_KEY_DESIGN.md)
    if (generate_cache_key(pfe, cache_key, sizeof(cache_key)) == 0) {
      
      // Attempt cache lookup
      int lookup_result = semantic_cache_lookup(cache_key, 
                                                cached_response,
                                                &cached_len,
                                                sizeof(cached_response));
      
      if (lookup_result == 0) {
        // 🎯 CACHE HIT - Return cached response immediately
        log_info("P1 Cache HIT: key=%s, size=%zu bytes", cache_key, cached_len);
        
        // Send cached response to client
        if (send_cached_response(pfe, cached_response, cached_len) == 0) {
          // Reset state for next request (keep-alive)
          reset_connection_state(pfe);
          
          // EARLY EXIT - skip CHWBL routing and vLLM inference
          break;
        }
      } else if (lookup_result == -1) {
        // Cache MISS - continue to CHWBL routing
        log_debug("P1 Cache MISS: key=%s", cache_key);
        
        // Store cache key in pfe for write-back later
        strncpy(pfe->cache_key, cache_key, sizeof(pfe->cache_key));
        pfe->cache_key_valid = 1;
      }
      // lookup_result == -2 (ERROR) - log and continue
    }
  }
  
  // ... existing CHWBL routing code ...
}
```

**Integration Point 2: After vLLM Response, Write to Cache**

```c
// Around line 4250 (backend → client forwarding)

if (pfe->rfd[0] > 0) {
  // ... existing forwarding code ...
  
  // 🆕 P1 SEMANTIC CACHE WRITE-BACK
  if (g_semantic_cache_enabled && 
      pfe->cache_key_valid && 
      is_complete_llm_response(pfe->rcvbuf, rc)) {
    
    // Extract TTL from model config (default: 1 hour)
    uint32_t ttl = get_model_ttl(pfe->prefix_key.model);
    
    // Store response in cache (async, non-blocking)
    semantic_cache_store(pfe->cache_key,
                        (const char *)pfe->rcvbuf,
                        rc,
                        ttl);
    
    // Clear cache key for next request
    pfe->cache_key_valid = 0;
  }
}
```

---

### 2.3 Data Flow Diagram

#### Request Flow with Cache HIT

```
Client
  │
  │ POST /v1/chat/completions
  │ {"model": "llama-2-7b", "messages": [...]}
  │
  ↓
loxilb (sockproxy.c)
  │
  ├─ TLS Termination (SSL_accept)
  ├─ HTTP Parse (llhttp)
  ├─ Extract prefix (messages[], model, lora)
  │
  ↓
Semantic Cache Lookup
  │
  ├─ Generate cache_key = hash(prompt + model + temp + top_p)
  ├─ Redis GET(cache_key)
  │
  ↓
Redis
  │ EXISTS? YES ✅
  │
  ├─ Return cached JSON response (64 bytes - 64KB)
  │
  ↓
loxilb
  │
  ├─ Send HTTP 200 + cached response to client
  ├─ Update stats (cache_hit++)
  │
  ↓
Client
  │ RESPONSE TIME: ~5ms ✅
```

#### Request Flow with Cache MISS

```
Client
  │
  │ POST /v1/chat/completions
  │ {"model": "gpt-4", "messages": [new unique query]}
  │
  ↓
loxilb
  │
  ├─ TLS Termination
  ├─ HTTP Parse
  ├─ Extract prefix
  │
  ↓
Semantic Cache Lookup
  │
  ├─ Generate cache_key
  ├─ Redis GET(cache_key)
  │
  ↓
Redis
  │ EXISTS? NO ❌
  │
  ↓
loxilb (Continue to CHWBL)
  │
  ├─ Tier 1: Conversation affinity check
  │   └─ MISS (new conversation)
  ├─ Tier 2: GPU-aware selection
  │   └─ SELECT: vLLM GPU 3 (68% cache, queue=1)
  ├─ Tier 3: Hash ring (not needed)
  │
  ↓
vLLM GPU 3
  │
  ├─ Prefix cache check (75% hit rate)
  ├─ GPU inference (~200ms)
  ├─ Generate response
  │
  ↓
loxilb
  │
  ├─ Receive response from vLLM
  ├─ Forward to client
  │
  ├─ 🆕 WRITE-BACK to cache:
  │   └─ Redis SET(cache_key, response, TTL=3600)
  │
  ↓
Client
  │ RESPONSE TIME: ~200ms
  │
  ↓
Redis
  │ Cached for future requests ✅
```

---

## 3. Cache Invalidation Strategy

### 3.1 Time-Based Expiration (TTL)

**Primary mechanism:** Redis TTL auto-expiration

```c
// Per-model TTL configuration
static const model_ttl_config_t model_ttls[] = {
  {"gpt-4",         7200},  // 2 hours (premium model, stable responses)
  {"gpt-3.5-turbo", 3600},  // 1 hour (default)
  {"llama-2-7b",    3600},  // 1 hour
  {"codellama",     1800},  // 30 minutes (code generation, less cacheable)
  {"mistral",       3600},  // 1 hour
  {"default",       3600},  // 1 hour (fallback)
};
```

**Rationale:**
- LLM responses are deterministic for same prompt + parameters
- No need for complex invalidation if TTL is reasonable
- 1-2 hour TTL balances freshness vs cache hit rate

### 3.2 Manual Invalidation (Future: P2)

**Use cases:**
- Model updated/redeployed → invalidate all cache entries for that model
- Configuration change → invalidate affected entries

**Implementation:**
```c
// Future API (defer to P2)
int semantic_cache_invalidate_model(const char *model_name);
int semantic_cache_invalidate_pattern(const char *key_pattern);
int semantic_cache_clear_all(void);
```

### 3.3 LRU Eviction

**Handled by Redis:**
- Configure Redis with `maxmemory-policy allkeys-lru`
- When memory limit reached, evict least recently used keys
- No application-level logic needed

---

## 4. Error Handling & Fallback

### 4.1 Redis Failure Scenarios

| Scenario | Detection | Fallback Behavior |
|----------|-----------|-------------------|
| **Redis unavailable** | Connection timeout (50ms) | Skip cache, continue to CHWBL |
| **Redis slow response** | Timeout exceeded | Skip cache, log warning |
| **Redis AUTH failure** | NOAUTH error | Disable cache, alert operator |
| **Network partition** | Connection refused | Circuit breaker: disable cache for 30s |
| **Memory exhausted** | OOM error from Redis | Continue (rely on LRU eviction) |

### 4.2 Circuit Breaker Pattern

```c
typedef struct cache_circuit_breaker {
  _Atomic uint32_t error_count;       // Consecutive errors
  _Atomic uint32_t success_count;     // Consecutive successes
  time_t last_error_ts;               // Last error timestamp
  time_t circuit_open_ts;             // When circuit opened
  
  uint8_t state;                      // CLOSED/OPEN/HALF_OPEN
  uint32_t error_threshold;           // Errors to open (default: 5)
  uint32_t open_timeout_sec;          // Timeout before HALF_OPEN (default: 30)
} cache_circuit_breaker_t;

// If 5 consecutive cache errors → OPEN circuit (disable cache for 30s)
// After 30s → HALF_OPEN (test with 1 request)
// If success → CLOSED (re-enable cache)
// If failure → OPEN again
```

### 4.3 Graceful Degradation

**Principle:** Cache failures MUST NOT impact vLLM availability

```c
int semantic_cache_lookup(...) {
  // Set aggressive timeout (50ms)
  struct timeval timeout = { 0, 50000 };  // 50ms
  redisSetTimeout(ctx, timeout);
  
  redisReply *reply = redisCommand(ctx, "GET %s", cache_key);
  
  if (!reply || reply->type == REDIS_REPLY_ERROR) {
    // ERROR: Log and return MISS (continue to vLLM)
    log_warn("P1 Cache error: %s", ctx->errstr);
    record_cache_error();
    return -1;  // MISS (safe fallback)
  }
  
  // ... normal processing ...
}
```

---

## 5. Performance Considerations

### 5.1 Redis Connection Pooling

**Why:** Avoid connection overhead (TCP handshake + AUTH)

```c
// Pool size: 8 connections (tunable based on load)
// Expected: 120K RPS × 30% cache rate = 36K cache ops/sec
// Per connection: 36K / 8 = 4.5K ops/sec (well within Redis capability)

redis_conn_t* acquire_redis_conn(redis_pool_t *pool) {
  pthread_mutex_lock(&pool->pool_lock);
  
  for (int i = 0; i < REDIS_POOL_SIZE; i++) {
    if (!pool->conns[i].in_use) {
      pool->conns[i].in_use = 1;
      pthread_mutex_unlock(&pool->pool_lock);
      return &pool->conns[i];
    }
  }
  
  pthread_mutex_unlock(&pool->pool_lock);
  return NULL;  // Pool exhausted (should never happen with proper sizing)
}
```

### 5.2 Async Write-Back

**Rationale:** Cache writes should NOT block request path

```c
// Option 1: Fire-and-forget (simplest, acceptable for P1)
int semantic_cache_store(...) {
  redis_conn_t *conn = acquire_redis_conn(pool);
  if (!conn) return -1;
  
  // Non-blocking Redis command (no wait for response)
  redisAppendCommand(conn->ctx, "SETEX %s %d %s", 
                     cache_key, ttl_sec, response);
  
  release_redis_conn(pool, conn);
  return 0;  // Assume success
}

// Option 2: Background thread (defer to P2 if needed)
// Use dedicated writer thread with queue for cache writes
```

### 5.3 Memory Management

**Challenge:** Avoid memory leaks with large cached responses

```c
// Use stack buffers for small responses, heap for large
#define STACK_BUFFER_SIZE 4096

int semantic_cache_lookup(...) {
  char stack_buf[STACK_BUFFER_SIZE];
  char *response_buf = stack_buf;
  
  if (max_response_len > STACK_BUFFER_SIZE) {
    response_buf = malloc(max_response_len);
    if (!response_buf) return -2;  // ERROR
  }
  
  // ... Redis GET ...
  
  if (response_buf != stack_buf) {
    free(response_buf);
  }
  
  return result;
}
```

---

## 6. Monitoring & Observability

### 6.1 Metrics to Expose

```c
// Via Prometheus /metrics endpoint (integrate with existing P0-2 metrics)

semantic_cache_lookups_total         // Counter: total cache lookups
semantic_cache_hits_total            // Counter: cache hits
semantic_cache_misses_total          // Counter: cache misses
semantic_cache_writes_total          // Counter: cache writes
semantic_cache_errors_total          // Counter: cache errors

semantic_cache_hit_rate              // Gauge: hits / (hits + misses)
semantic_cache_hit_latency_ms        // Histogram: latency for cache hits
semantic_cache_miss_latency_ms       // Histogram: latency for cache misses

redis_pool_connections_active        // Gauge: active Redis connections
redis_pool_connections_total         // Gauge: total pool size

semantic_cache_response_size_bytes   // Histogram: cached response sizes
semantic_cache_evictions_total       // Counter: LRU evictions (from Redis INFO)
```

### 6.2 Logging Strategy

```c
// Log levels:
// - ERROR: Redis unavailable, auth failure
// - WARN: Timeout, slow response (>20ms), circuit breaker triggered
// - INFO: Cache hit (debug builds only), configuration changes
// - DEBUG: Cache miss, key generation, write-back
```

---

## 7. Security Considerations

### 7.1 Cache Poisoning Prevention

**Threat:** Attacker crafts malicious prompt to poison cache

**Mitigation:**
- Cache keys are **cryptographic hashes** (xxHash64) → collision-resistant
- No user-controlled content in cache key string (only hash)
- TTL limits blast radius (max 24 hours)

### 7.2 Redis Authentication

```c
// Always use Redis AUTH if password configured
if (config->redis_password[0] != '\0') {
  redisReply *reply = redisCommand(ctx, "AUTH %s", config->redis_password);
  if (!reply || reply->type == REDIS_REPLY_ERROR) {
    log_error("Redis AUTH failed: %s", ctx->errstr);
    return -1;
  }
  freeReplyObject(reply);
}
```

### 7.3 TLS for Redis (Future: P2)

```c
// Use hiredis with SSL support (defer to P2 for production)
// redisContext *redisConnectWithSSL(...);
```

---

## 8. Configuration Management

### 8.1 Configuration File Format

**File:** `/etc/loxilb/semantic_cache.conf` (TOML format)

```toml
[semantic_cache]
enabled = true
redis_host = "localhost"
redis_port = 6379
redis_password = ""  # Empty for no auth
redis_db = 0         # Database 0

default_ttl_sec = 3600      # 1 hour
max_response_size = 65536   # 64KB
timeout_ms = 50             # 50ms

write_async = true

# Per-model TTL overrides
[semantic_cache.model_ttl]
"gpt-4" = 7200              # 2 hours
"gpt-3.5-turbo" = 3600      # 1 hour
"llama-2-7b" = 3600
"codellama" = 1800          # 30 minutes
```

### 8.2 Runtime Configuration Changes

```c
// Reload configuration without restart (future: P2)
// Send SIGHUP to loxilb process → reload config
// Gracefully update TTLs, Redis host, etc.
```

---

**Next Document:** `03_CACHE_KEY_DESIGN.md` - Cache key generation and hashing algorithm
