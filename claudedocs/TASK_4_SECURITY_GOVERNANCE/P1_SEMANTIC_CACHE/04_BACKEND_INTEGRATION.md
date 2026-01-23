# P1 Semantic Cache - Backend Integration

**Document Version:** 2.0  
**Date:** 2025-11-23  
**Parent:** `03_CACHE_KEY_DESIGN.md`  
**Architecture:** Pluggable Backends (xSync + Redis Cluster)

---

## Overview

This document covers integration of **two backend implementations**:

1. **Section A: xSync Backend** - Cluster-distributed in-memory cache (LoxiLB native)
2. **Section B: Redis Cluster Backend** - External Redis Cluster for HA

Both backends implement the same abstract interface (`semantic_cache_backend.h`) for seamless interchangeability.

---

# SECTION A: xSync Backend Integration

## 1. xSync Architecture

### 1.1 Leveraging Existing xSync Infrastructure

**xSync** is LoxiLB's existing cluster state synchronization mechanism (gRPC-based) used for:
- Connection tracking synchronization
- HA state coordination  
- Cluster membership management

**P1 Extension:** Add semantic cache state to xSync protocol without creating new infrastructure.

```
┌─────────────────────────────────────────────────────────────┐
│         LoxiLB Cluster (3 Nodes)                            │
│                                                             │
│  Node A (Master)     Node B (Backup)     Node C (Backup)   │
│  ┌──────────────┐   ┌──────────────┐   ┌──────────────┐    │
│  │ In-Memory    │   │ In-Memory    │   │ In-Memory    │    │
│  │ Hash Table   │   │ Hash Table   │   │ Hash Table   │    │
│  │              │   │              │   │              │    │
│  │ 10K entries  │   │ 10K entries  │   │ 10K entries  │    │
│  └──────┬───────┘   └──────▲───────┘   └──────▲───────┘    │
│         │                  │                  │             │
│         │  xSync gRPC      │   xSync gRPC     │             │
│         │  CacheAddGRPC()  │   CacheAddGRPC() │             │
│         └──────────────────┴──────────────────┘             │
│                                                             │
│  Cache Write → Replicate to all nodes → <1ms propagation   │
└─────────────────────────────────────────────────────────────┘
```

### 1.2 xSync Backend Configuration

```yaml
# /etc/loxilb/semantic_cache.yaml

semantic_cache:
  backend: "xsync"
  enabled: true
  
  # Common settings
  default_ttl_sec: 3600         # 1 hour
  max_response_size: 65536      # 64KB
  
  # xSync-specific settings
  xsync:
    hash_table_size: 100000     # Max cache entries per node
    replicate: true             # Enable cluster replication
```

---

## 2. xSync Protocol Extension

### 2.1 Extending xsync.proto

**File:** `pkg/loxinet/xsync.proto` (add new RPC methods)

```protobuf
service XSync {
    // Existing RPCs
    rpc DpWorkOnCtGetGRPC (ConnGet) returns (XSyncReply) {}
    rpc DpWorkOnCtModGRPC (CtInfoMod) returns (XSyncReply) {}
    rpc DpWorkOnBlockCtModGRPC (BlockCtInfoMod) returns (XSyncReply) {}
    
    // 🆕 P1: Semantic Cache RPCs
    rpc DpWorkOnCacheAddGRPC (CacheEntryMod) returns (XSyncReply) {}
    rpc DpWorkOnCacheDelGRPC (CacheEntryMod) returns (XSyncReply) {}
    rpc DpWorkOnCacheGetGRPC (CacheKeyGet) returns (CacheEntryReply) {}
}

// 🆕 Cache entry message
message CacheEntry {
    string cache_key = 1;         // Cache key (e.g., "sc:v1:llama-2:abc123")
    bytes response = 2;           // Cached LLM response
    uint32 ttl_sec = 3;           // TTL in seconds
    uint64 created_ts = 4;        // Creation timestamp
    string cluster_instance = 5;  // Cluster instance ("default")
}

message CacheEntryMod {
    CacheEntry entry = 1;
    bool add = 2;                 // true = add, false = delete
}

message CacheKeyGet {
    string cache_key = 1;
}

message CacheEntryReply {
    int32 response = 1;           // 0 = success, -1 = not found
    CacheEntry entry = 2;         // Returned entry (if found)
}
```

### 2.2 xSync Server Implementation

**File:** `pkg/loxinet/xsync_server.go` (add cache handlers)

```go
// DpWorkOnCacheAddGRPC - Add cache entry from remote gRPC client
func (xs *XSync) DpWorkOnCacheAddGRPC(ctx context.Context, m *CacheEntryMod) (*XSyncReply, error) {
    if !mh.ready {
        return &XSyncReply{Response: -1}, errors.New("Not-Ready")
    }
    
    entry := m.Entry
    
    // Add to local in-memory cache (C backend)
    ret := semantic_cache_store_from_xsync(
        entry.CacheKey,
        entry.Response,
        len(entry.Response),
        entry.TtlSec,
    )
    
    tk.LogIt(tk.LogDebug, "RPC - Cache Add: key=%s, size=%d, ttl=%d",
             entry.CacheKey, len(entry.Response), entry.TtlSec)
    
    return &XSyncReply{Response: int32(ret)}, nil
}

// DpWorkOnCacheDelGRPC - Delete cache entry from remote gRPC client
func (xs *XSync) DpWorkOnCacheDelGRPC(ctx context.Context, m *CacheEntryMod) (*XSyncReply, error) {
    if !mh.ready {
        return &XSyncReply{Response: -1}, errors.New("Not-Ready")
    }
    
    ret := semantic_cache_delete_from_xsync(m.Entry.CacheKey)
    
    tk.LogIt(tk.LogDebug, "RPC - Cache Del: key=%s", m.Entry.CacheKey)
    
    return &XSyncReply{Response: int32(ret)}, nil
}
```

### 2.3 xSync Client Implementation

**File:** `pkg/loxinet/xsync_client.go` (add cache replication)

```go
// ReplicateCacheAdd - Replicate cache entry to all cluster peers
func ReplicateCacheAdd(cacheKey string, response []byte, ttlSec uint32) int {
    dp := mh.dp
    dp.SyncMtx.Lock()
    defer dp.SyncMtx.Unlock()
    
    // Check if we're master (only master replicates)
    cIState, _ := mh.has.CIStateGetInst("default")
    if cIState != cmn.CIMasterStateString {
        return 0  // Not master, skip replication
    }
    
    entry := &CacheEntry{
        CacheKey:  cacheKey,
        Response:  response,
        TtlSec:    ttlSec,
        CreatedTs: uint64(time.Now().Unix()),
        ClusterInstance: "default",
    }
    
    // Send to all peers
    for idx := range dp.Peers {
        pe := &dp.Peers[idx]
        
        if pe.Client == nil {
            continue  // No connection
        }
        
        ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
        defer cancel()
        
        client := pe.Client.(gRPCClient).xclient
        _, err := client.DpWorkOnCacheAddGRPC(ctx, &CacheEntryMod{
            Entry: entry,
            Add:   true,
        })
        
        if err != nil {
            tk.LogIt(tk.LogError, "xSync Cache replication failed to peer %s: %v",
                     pe.Peer.String(), err)
        } else {
            tk.LogIt(tk.LogDebug, "xSync Cache replicated to peer %s: key=%s",
                     pe.Peer.String(), cacheKey)
        }
    }
    
    return 0
}
```

---

## 3. In-Memory Hash Table Implementation

### 3.1 uthash Library Integration

**Why uthash:**
- Single-header library (no external dependencies)
- High performance O(1) average case lookup/insert
- Widely used (millions of projects)
- Thread-safe with external locking (RW locks)

**File:** `loxilb-ebpf/common/semantic_cache_backend_xsync.c`

```c
#include <uthash.h>

typedef struct cache_entry {
    char cache_key[256];        // Key (uthash requires char array, not pointer)
    char *response;             // Dynamically allocated response
    size_t response_len;
    uint64_t created_ts;        // Unix timestamp (seconds)
    uint32_t ttl_sec;
    
    UT_hash_handle hh;          // uthash handle (required macro)
} cache_entry_t;

typedef struct xsync_backend_ctx {
    cache_entry_t *cache_table;  // Hash table root (uthash manages this)
    pthread_rwlock_t table_lock; // Read-write lock
    uint32_t max_entries;
    uint32_t current_entries;    // Atomic counter
} xsync_backend_ctx_t;

// Lookup operation (read lock)
static int xsync_backend_lookup(void *ctx, const char *cache_key,
                                char *response_out, size_t *response_len_out,
                                size_t max_response_len)
{
    xsync_backend_ctx_t *xctx = (xsync_backend_ctx_t *)ctx;
    
    pthread_rwlock_rdlock(&xctx->table_lock);
    
    cache_entry_t *entry = NULL;
    HASH_FIND_STR(xctx->cache_table, cache_key, entry);  // uthash macro
    
    if (!entry) {
        pthread_rwlock_unlock(&xctx->table_lock);
        return -1;  // MISS
    }
    
    // Check TTL expiration
    uint64_t now = time(NULL);
    if (now > entry->created_ts + entry->ttl_sec) {
        pthread_rwlock_unlock(&xctx->table_lock);
        // Expired - remove entry (requires write lock)
        pthread_rwlock_wrlock(&xctx->table_lock);
        HASH_DEL(xctx->cache_table, entry);
        free(entry->response);
        free(entry);
        __atomic_fetch_sub(&xctx->current_entries, 1, __ATOMIC_RELAXED);
        pthread_rwlock_unlock(&xctx->table_lock);
        return -1;  // MISS (expired)
    }
    
    // Copy response
    if (entry->response_len > max_response_len) {
        pthread_rwlock_unlock(&xctx->table_lock);
        return -2;  // ERROR (too large)
    }
    
    memcpy(response_out, entry->response, entry->response_len);
    *response_len_out = entry->response_len;
    
    pthread_rwlock_unlock(&xctx->table_lock);
    
    return 0;  // HIT
}

// Store operation (write lock)
static int xsync_backend_store(void *ctx, const char *cache_key,
                               const char *response, size_t response_len,
                               uint32_t ttl_sec)
{
    xsync_backend_ctx_t *xctx = (xsync_backend_ctx_t *)ctx;
    
    pthread_rwlock_wrlock(&xctx->table_lock);
    
    // Check if entry exists (update vs insert)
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
        // Insert new entry
        if (xctx->current_entries >= xctx->max_entries) {
            pthread_rwlock_unlock(&xctx->table_lock);
            // TODO: Implement LRU eviction (P2 enhancement)
            return -1;  // Cache full
        }
        
        entry = calloc(1, sizeof(cache_entry_t));
        strncpy(entry->cache_key, cache_key, sizeof(entry->cache_key) - 1);
        entry->response = malloc(response_len);
        memcpy(entry->response, response, response_len);
        entry->response_len = response_len;
        entry->created_ts = time(NULL);
        entry->ttl_sec = ttl_sec;
        
        HASH_ADD_STR(xctx->cache_table, cache_key, entry);  // uthash macro
        __atomic_fetch_add(&xctx->current_entries, 1, __ATOMIC_RELAXED);
    }
    
    pthread_rwlock_unlock(&xctx->table_lock);
    
    // Replicate to cluster (if enabled)
    if (xctx->replicate_to_cluster) {
        ReplicateCacheAdd(cache_key, (uint8_t*)response, response_len, ttl_sec);
    }
    
    return 0;
}
```

### 3.2 TTL Expiration Handling

**Strategy:** Hybrid (passive + active)

1. **Passive Expiration:** Check TTL on lookup (already implemented above)
2. **Active Expiration:** Periodic sweep thread (remove expired entries)

```c
// Sweep thread (runs every 60 seconds)
static void* ttl_sweep_thread(void *arg)
{
    xsync_backend_ctx_t *xctx = (xsync_backend_ctx_t *)arg;
    
    while (1) {
        sleep(60);  // Sweep every 60 seconds
        
        uint64_t now = time(NULL);
        uint32_t removed_count = 0;
        
        pthread_rwlock_wrlock(&xctx->table_lock);
        
        cache_entry_t *entry, *tmp;
        HASH_ITER(hh, xctx->cache_table, entry, tmp) {
            if (now > entry->created_ts + entry->ttl_sec) {
                HASH_DEL(xctx->cache_table, entry);
                free(entry->response);
                free(entry);
                removed_count++;
                __atomic_fetch_sub(&xctx->current_entries, 1, __ATOMIC_RELAXED);
            }
        }
        
        pthread_rwlock_unlock(&xctx->table_lock);
        
        if (removed_count > 0) {
            log_debug("P1 Cache: TTL sweep removed %u expired entries", removed_count);
        }
    }
    
    return NULL;
}

// Start sweep thread in xsync_backend_init()
static int xsync_backend_init(semantic_cache_config_t *config, void **ctx_out)
{
    // ... (existing init code) ...
    
    // Start TTL sweep thread
    pthread_t sweep_tid;
    pthread_create(&sweep_tid, NULL, ttl_sweep_thread, ctx);
    pthread_detach(sweep_tid);
    
    return 0;
}
```

---

## 4. xSync Backend Performance

### 4.1 Latency Breakdown

```
Cache Lookup (HIT):
├─ Acquire read lock:       ~100ns
├─ uthash lookup (O(1)):    ~200ns
├─ TTL check:               ~50ns
├─ memcpy response:         ~300ns (for 1KB response)
├─ Release read lock:       ~100ns
└─ TOTAL:                   ~750ns (<1μs) ✅

Cache Store:
├─ Acquire write lock:      ~100ns
├─ uthash insert/update:    ~300ns
├─ memcpy response:         ~300ns
├─ Release write lock:      ~100ns
├─ xSync gRPC replication:  ~500μs (asynchronous, non-blocking)
└─ TOTAL (local):           ~800ns (<1μs) ✅
```

### 4.2 Memory Usage

```
Per Node:
├─ Hash table metadata:     ~100KB (uthash overhead)
├─ Cache entries (10K):     ~10MB (avg 1KB/entry)
│  ├─ cache_entry_t:        280 bytes per entry
│  └─ response data:        ~720 bytes avg
└─ TOTAL:                   ~10.1MB per node

Cluster (3 nodes):
└─ Total memory:            ~30MB (fully replicated)
```

### 4.3 Throughput

```
Single Node:
├─ Lookup ops/sec:          ~1.3M (limited by RW lock contention)
├─ Store ops/sec:           ~500K (write lock + replication overhead)
└─ Mixed (70% read):        ~1M ops/sec

With 3 Nodes (load balanced):
└─ Aggregate throughput:    ~3M ops/sec ✅
```

---

## 5. xSync Backend Advantages

| Aspect | xSync Backend | Benefit |
|--------|---------------|---------|
| **Zero External Dependencies** | Built-in (no Redis) | \u2705 Simplified deployment |
| **Ultra-Low Latency** | <1μs (local memory) | \u2705 3x faster than Redis |
| **No Network I/O for Reads** | Direct hash table access | \u2705 Consistent performance |
| **Cluster-Wide Availability** | xSync replication | \u2705 Cache survives node failures |
| **Proven Infrastructure** | Reuses existing xSync | \u2705 Lower risk (battle-tested) |
| **No Licensing Costs** | Open-source (included) | \u2705 $0 operational cost |

---

# SECTION B: Redis Cluster Backend Integration

## 1. Redis Cluster Architecture

### 1.1 Deployment Topologies

**P1 Phase: Standalone Redis**
```
┌─────────────────────┐
│   loxilb-enterprise │
│   (8 connections)   │
└──────────┬──────────┘
           │
           ↓
   ┌───────────────┐
   │ Redis 6.2+    │
   │ Standalone    │
   │ Port: 6379    │
   └───────────────┘
```

**Future P2: Redis Sentinel (HA)**
```
┌─────────────────────┐
│   loxilb-enterprise │
└──────────┬──────────┘
           │
           ↓
   ┌───────────────┐
   │ Redis Sentinel│ (monitors health)
   │   Port: 26379 │
   └───────┬───────┘
           │
     ┌─────┴─────┐
     ↓           ↓
┌─────────┐  ┌─────────┐
│ Redis   │  │ Redis   │
│ Master  │→ │ Replica │
└─────────┘  └─────────┘
```

**Future P2: Redis Cluster (Sharding)**
```
┌─────────────────────┐
│   loxilb-enterprise │
└──────────┬──────────┘
           │
    ┌──────┴──────┬──────┬──────┐
    ↓             ↓      ↓      ↓
┌────────┐  ┌────────┐  ...  ┌────────┐
│ Shard 0│  │ Shard 1│       │ Shard N│
│ 0-5460 │  │5461-... │       │...-16383│
└────────┘  └────────┘       └────────┘
```

### 1.2 Redis Configuration

**File:** `/etc/redis/redis.conf`

```conf
# Memory configuration
maxmemory 8gb
maxmemory-policy allkeys-lru  # LRU eviction when memory full

# Persistence (optional for cache)
# Option 1: No persistence (fastest, cache-only)
save ""

# Option 2: RDB snapshots (periodic backups)
# save 900 1      # Save after 900s if 1 key changed
# save 300 10     # Save after 300s if 10 keys changed
# save 60 10000   # Save after 60s if 10000 keys changed

# Option 3: AOF (append-only file, most durable)
# appendonly yes
# appendfsync everysec

# Network
bind 0.0.0.0
port 6379
protected-mode yes
requirepass YourStrongPasswordHere  # REQUIRED for production

# Performance
tcp-backlog 511
timeout 300
tcp-keepalive 300

# Limits
maxclients 10000
```

---

## 2. hiredis Client Integration

### 2.1 Library Setup

**Dependency:** hiredis (C client for Redis)

```bash
# Install hiredis
sudo apt-get install libhiredis-dev  # Debian/Ubuntu
# OR
sudo yum install hiredis-devel       # RHEL/CentOS
# OR build from source
git clone https://github.com/redis/hiredis.git
cd hiredis && make && sudo make install
```

**Makefile Integration:**

```makefile
# loxilb-enterprise/Makefile

REDIS_CFLAGS := $(shell pkg-config --cflags hiredis)
REDIS_LDFLAGS := $(shell pkg-config --libs hiredis)

CFLAGS += $(REDIS_CFLAGS)
LDFLAGS += $(REDIS_LDFLAGS)

# Add new source files
SOURCES += loxilb-ebpf/common/semantic_cache.c
```

### 2.2 Connection Management

**File:** `loxilb-ebpf/common/semantic_cache.c`

```c
#include <hiredis/hiredis.h>
#include <pthread.h>
#include <sys/time.h>
#include "semantic_cache.h"

// Global cache context (singleton)
static semantic_cache_ctx_t g_cache_ctx = {0};

// ============================================================================
// Initialization
// ============================================================================

int semantic_cache_init(semantic_cache_config_t *config)
{
  if (!config) {
    return -1;
  }
  
  if (g_cache_ctx.initialized) {
    log_warn("P1 Cache: Already initialized, skipping");
    return 0;
  }
  
  // Copy configuration
  memcpy(&g_cache_ctx.config, config, sizeof(semantic_cache_config_t));
  
  // Initialize statistics
  memset(&g_cache_ctx.stats, 0, sizeof(semantic_cache_stats_t));
  g_cache_ctx.stats.last_reset_ts = time(NULL);
  
  // Initialize RW lock
  pthread_rwlock_init(&g_cache_ctx.lock, NULL);
  
  // Create Redis connection pool
  g_cache_ctx.pool = create_redis_pool(&g_cache_ctx.config);
  if (!g_cache_ctx.pool) {
    log_error("P1 Cache: Failed to create Redis connection pool");
    return -1;
  }
  
  g_cache_ctx.initialized = 1;
  
  log_info("P1 Cache: Initialized with Redis at %s:%u (pool_size=%d, ttl=%us)",
           config->redis_host, config->redis_port,
           REDIS_POOL_SIZE, config->default_ttl_sec);
  
  return 0;
}

void semantic_cache_shutdown(void)
{
  if (!g_cache_ctx.initialized) {
    return;
  }
  
  pthread_rwlock_wrlock(&g_cache_ctx.lock);
  
  destroy_redis_pool(g_cache_ctx.pool);
  g_cache_ctx.pool = NULL;
  g_cache_ctx.initialized = 0;
  
  pthread_rwlock_unlock(&g_cache_ctx.lock);
  pthread_rwlock_destroy(&g_cache_ctx.lock);
  
  log_info("P1 Cache: Shutdown complete");
}

// ============================================================================
// Connection Pool Implementation
// ============================================================================

static redis_pool_t* create_redis_pool(semantic_cache_config_t *config)
{
  redis_pool_t *pool = calloc(1, sizeof(redis_pool_t));
  if (!pool) {
    return NULL;
  }
  
  pool->config = config;
  pthread_mutex_init(&pool->pool_lock, NULL);
  
  // Pre-create all connections
  for (int i = 0; i < REDIS_POOL_SIZE; i++) {
    pool->conns[i].ctx = NULL;
    pool->conns[i].in_use = 0;
    pool->conns[i].error_count = 0;
    pthread_mutex_init(&pool->conns[i].lock, NULL);
    
    // Connect to Redis
    if (redis_connect(&pool->conns[i], config) != 0) {
      log_warn("P1 Cache: Failed to create connection %d/%d (will retry on demand)",
               i + 1, REDIS_POOL_SIZE);
      continue;
    }
    
    pool->conn_count++;
  }
  
  if (pool->conn_count == 0) {
    log_error("P1 Cache: All Redis connections failed!");
    free(pool);
    return NULL;
  }
  
  log_info("P1 Cache: Created Redis pool with %d/%d connections",
           pool->conn_count, REDIS_POOL_SIZE);
  
  return pool;
}

static int redis_connect(redis_conn_t *conn, semantic_cache_config_t *config)
{
  struct timeval timeout = { 0, config->timeout_ms * 1000 };  // Convert ms to μs
  
  // Connect to Redis
  conn->ctx = redisConnectWithTimeout(config->redis_host, config->redis_port, timeout);
  
  if (!conn->ctx || conn->ctx->err) {
    if (conn->ctx) {
      log_error("P1 Cache: Redis connection error: %s", conn->ctx->errstr);
      redisFree(conn->ctx);
      conn->ctx = NULL;
    } else {
      log_error("P1 Cache: Redis connection failed (out of memory?)");
    }
    return -1;
  }
  
  // Set read/write timeout
  redisSetTimeout(conn->ctx, timeout);
  
  // Authenticate if password is set
  if (config->redis_password[0] != '\0') {
    redisReply *reply = redisCommand(conn->ctx, "AUTH %s", config->redis_password);
    
    if (!reply || reply->type == REDIS_REPLY_ERROR) {
      log_error("P1 Cache: Redis AUTH failed: %s",
                reply ? reply->str : "no reply");
      if (reply) freeReplyObject(reply);
      redisFree(conn->ctx);
      conn->ctx = NULL;
      return -1;
    }
    
    freeReplyObject(reply);
  }
  
  // Select database
  if (config->redis_db != 0) {
    redisReply *reply = redisCommand(conn->ctx, "SELECT %d", config->redis_db);
    
    if (!reply || reply->type == REDIS_REPLY_ERROR) {
      log_error("P1 Cache: Redis SELECT %d failed: %s",
                config->redis_db, reply ? reply->str : "no reply");
      if (reply) freeReplyObject(reply);
      redisFree(conn->ctx);
      conn->ctx = NULL;
      return -1;
    }
    
    freeReplyObject(reply);
  }
  
  conn->last_used_ts = time(NULL);
  conn->error_count = 0;
  
  return 0;
}

static void destroy_redis_pool(redis_pool_t *pool)
{
  if (!pool) {
    return;
  }
  
  pthread_mutex_lock(&pool->pool_lock);
  
  for (int i = 0; i < REDIS_POOL_SIZE; i++) {
    if (pool->conns[i].ctx) {
      redisFree(pool->conns[i].ctx);
      pool->conns[i].ctx = NULL;
    }
    pthread_mutex_destroy(&pool->conns[i].lock);
  }
  
  pthread_mutex_unlock(&pool->pool_lock);
  pthread_mutex_destroy(&pool->pool_lock);
  
  free(pool);
}

// ============================================================================
// Connection Acquisition & Release
// ============================================================================

static redis_conn_t* acquire_redis_conn(redis_pool_t *pool)
{
  if (!pool) {
    return NULL;
  }
  
  pthread_mutex_lock(&pool->pool_lock);
  
  // Find available connection
  for (int i = 0; i < REDIS_POOL_SIZE; i++) {
    if (!pool->conns[i].in_use && pool->conns[i].ctx) {
      pool->conns[i].in_use = 1;
      pool->conns[i].last_used_ts = time(NULL);
      pthread_mutex_unlock(&pool->pool_lock);
      return &pool->conns[i];
    }
  }
  
  pthread_mutex_unlock(&pool->pool_lock);
  
  // No available connections (pool exhausted)
  log_warn("P1 Cache: Redis pool exhausted (all %d connections in use)", REDIS_POOL_SIZE);
  return NULL;
}

static void release_redis_conn(redis_pool_t *pool, redis_conn_t *conn)
{
  if (!pool || !conn) {
    return;
  }
  
  pthread_mutex_lock(&pool->pool_lock);
  conn->in_use = 0;
  pthread_mutex_unlock(&pool->pool_lock);
}

// ============================================================================
// Error Handling & Reconnection
// ============================================================================

static int check_redis_error(redis_conn_t *conn, redisReply *reply)
{
  if (!reply) {
    conn->error_count++;
    log_error("P1 Cache: Redis command failed: %s", conn->ctx->errstr);
    
    // Reconnect if too many errors
    if (conn->error_count >= 3) {
      log_warn("P1 Cache: Too many errors (%d), reconnecting...", conn->error_count);
      redisFree(conn->ctx);
      conn->ctx = NULL;
      
      // Try to reconnect
      redis_connect(conn, g_cache_ctx.pool->config);
    }
    
    return -1;
  }
  
  if (reply->type == REDIS_REPLY_ERROR) {
    conn->error_count++;
    log_error("P1 Cache: Redis error: %s", reply->str);
    freeReplyObject(reply);
    return -1;
  }
  
  // Reset error count on success
  conn->error_count = 0;
  return 0;
}
```

---

## 3. Cache Operations

### 3.1 Cache Lookup (GET)

```c
int semantic_cache_lookup(const char *cache_key,
                          char *response_out,
                          size_t *response_len_out,
                          size_t max_response_len)
{
  if (!g_cache_ctx.initialized || !g_cache_ctx.config.enabled) {
    return -1;  // Cache disabled
  }
  
  if (!cache_key || !response_out || !response_len_out) {
    return -2;  // Invalid arguments
  }
  
  struct timeval start_tv, end_tv;
  gettimeofday(&start_tv, NULL);
  
  __atomic_fetch_add(&g_cache_ctx.stats.lookups_total, 1, __ATOMIC_RELAXED);
  
  // Acquire connection from pool
  redis_conn_t *conn = acquire_redis_conn(g_cache_ctx.pool);
  if (!conn) {
    __atomic_fetch_add(&g_cache_ctx.stats.lookup_errors, 1, __ATOMIC_RELAXED);
    return -2;  // Pool exhausted
  }
  
  // Execute GET command
  redisReply *reply = redisCommand(conn->ctx, "GET %s", cache_key);
  
  if (check_redis_error(conn, reply) != 0) {
    release_redis_conn(g_cache_ctx.pool, conn);
    __atomic_fetch_add(&g_cache_ctx.stats.lookup_errors, 1, __ATOMIC_RELAXED);
    return -2;  // Error
  }
  
  int result = -1;  // Default: MISS
  
  if (reply->type == REDIS_REPLY_STRING) {
    // Cache HIT
    size_t response_len = reply->len;
    
    if (response_len <= max_response_len) {
      memcpy(response_out, reply->str, response_len);
      *response_len_out = response_len;
      
      __atomic_fetch_add(&g_cache_ctx.stats.hits_total, 1, __ATOMIC_RELAXED);
      
      gettimeofday(&end_tv, NULL);
      uint64_t latency_us = (end_tv.tv_sec - start_tv.tv_sec) * 1000000 +
                            (end_tv.tv_usec - start_tv.tv_usec);
      __atomic_fetch_add(&g_cache_ctx.stats.hit_latency_sum_us, latency_us, __ATOMIC_RELAXED);
      
      result = 0;  // HIT
    } else {
      log_warn("P1 Cache: Response too large (%zu bytes, max %zu)", 
               response_len, max_response_len);
      result = -2;  // Error (response too large)
    }
  } else if (reply->type == REDIS_REPLY_NIL) {
    // Cache MISS
    __atomic_fetch_add(&g_cache_ctx.stats.misses_total, 1, __ATOMIC_RELAXED);
    
    gettimeofday(&end_tv, NULL);
    uint64_t latency_us = (end_tv.tv_sec - start_tv.tv_sec) * 1000000 +
                          (end_tv.tv_usec - start_tv.tv_usec);
    __atomic_fetch_add(&g_cache_ctx.stats.miss_latency_sum_us, latency_us, __ATOMIC_RELAXED);
    
    result = -1;  // MISS
  }
  
  freeReplyObject(reply);
  release_redis_conn(g_cache_ctx.pool, conn);
  
  return result;
}
```

### 3.2 Cache Store (SETEX)

```c
int semantic_cache_store(const char *cache_key,
                         const char *response,
                         size_t response_len,
                         uint32_t ttl_sec)
{
  if (!g_cache_ctx.initialized || !g_cache_ctx.config.enabled) {
    return 0;  // Cache disabled (not an error)
  }
  
  if (!cache_key || !response || response_len == 0) {
    return -1;
  }
  
  // Don't cache responses larger than max size
  if (response_len > g_cache_ctx.config.max_response_size) {
    log_debug("P1 Cache: Response too large to cache (%zu > %u bytes)",
              response_len, g_cache_ctx.config.max_response_size);
    return 0;  // Not an error, just skip caching
  }
  
  // Acquire connection
  redis_conn_t *conn = acquire_redis_conn(g_cache_ctx.pool);
  if (!conn) {
    __atomic_fetch_add(&g_cache_ctx.stats.write_errors, 1, __ATOMIC_RELAXED);
    return -1;
  }
  
  // Execute SETEX command (SET with expiration)
  // SETEX key ttl value
  redisReply *reply = redisCommand(conn->ctx, "SETEX %s %u %b",
                                   cache_key, ttl_sec, response, response_len);
  
  if (check_redis_error(conn, reply) != 0) {
    release_redis_conn(g_cache_ctx.pool, conn);
    __atomic_fetch_add(&g_cache_ctx.stats.write_errors, 1, __ATOMIC_RELAXED);
    return -1;
  }
  
  __atomic_fetch_add(&g_cache_ctx.stats.writes_total, 1, __ATOMIC_RELAXED);
  
  freeReplyObject(reply);
  release_redis_conn(g_cache_ctx.pool, conn);
  
  return 0;
}
```

### 3.3 Async Write-Back (Optional Optimization)

**P1: Synchronous writes** (simpler, acceptable performance)

**P2: Async writes** (better performance, more complex)

```c
// Future optimization: Background writer thread

typedef struct cache_write_job {
  char cache_key[SEMANTIC_CACHE_KEY_MAX_LEN];
  char *response;
  size_t response_len;
  uint32_t ttl_sec;
  struct cache_write_job *next;
} cache_write_job_t;

typedef struct write_queue {
  cache_write_job_t *head;
  cache_write_job_t *tail;
  pthread_mutex_t lock;
  pthread_cond_t cond;
  uint32_t count;
  uint8_t shutdown;
} write_queue_t;

static void* cache_writer_thread(void *arg) {
  write_queue_t *queue = (write_queue_t *)arg;
  
  while (1) {
    pthread_mutex_lock(&queue->lock);
    
    while (!queue->head && !queue->shutdown) {
      pthread_cond_wait(&queue->cond, &queue->lock);
    }
    
    if (queue->shutdown && !queue->head) {
      pthread_mutex_unlock(&queue->lock);
      break;
    }
    
    cache_write_job_t *job = queue->head;
    queue->head = job->next;
    if (!queue->head) {
      queue->tail = NULL;
    }
    queue->count--;
    
    pthread_mutex_unlock(&queue->lock);
    
    // Perform write (non-blocking)
    semantic_cache_store(job->cache_key, job->response, 
                        job->response_len, job->ttl_sec);
    
    free(job->response);
    free(job);
  }
  
  return NULL;
}
```

---

## 4. Health Check & Monitoring

### 4.1 Redis Health Check

```c
int semantic_cache_health_check(void)
{
  if (!g_cache_ctx.initialized) {
    return -1;
  }
  
  redis_conn_t *conn = acquire_redis_conn(g_cache_ctx.pool);
  if (!conn) {
    return -1;
  }
  
  // Send PING command
  redisReply *reply = redisCommand(conn->ctx, "PING");
  
  if (!reply || reply->type != REDIS_REPLY_STATUS ||
      strcmp(reply->str, "PONG") != 0) {
    if (reply) freeReplyObject(reply);
    release_redis_conn(g_cache_ctx.pool, conn);
    return -1;
  }
  
  freeReplyObject(reply);
  release_redis_conn(g_cache_ctx.pool, conn);
  
  return 0;  // Healthy
}
```

### 4.2 Get Cache Statistics

```c
void semantic_cache_get_stats(semantic_cache_stats_t *stats_out)
{
  if (!stats_out) {
    return;
  }
  
  // Atomic reads
  stats_out->lookups_total = __atomic_load_n(&g_cache_ctx.stats.lookups_total, __ATOMIC_RELAXED);
  stats_out->hits_total = __atomic_load_n(&g_cache_ctx.stats.hits_total, __ATOMIC_RELAXED);
  stats_out->misses_total = __atomic_load_n(&g_cache_ctx.stats.misses_total, __ATOMIC_RELAXED);
  stats_out->writes_total = __atomic_load_n(&g_cache_ctx.stats.writes_total, __ATOMIC_RELAXED);
  stats_out->write_errors = __atomic_load_n(&g_cache_ctx.stats.write_errors, __ATOMIC_RELAXED);
  stats_out->lookup_errors = __atomic_load_n(&g_cache_ctx.stats.lookup_errors, __ATOMIC_RELAXED);
  
  stats_out->hit_latency_sum_us = __atomic_load_n(&g_cache_ctx.stats.hit_latency_sum_us, __ATOMIC_RELAXED);
  stats_out->miss_latency_sum_us = __atomic_load_n(&g_cache_ctx.stats.miss_latency_sum_us, __ATOMIC_RELAXED);
  
  stats_out->last_reset_ts = g_cache_ctx.stats.last_reset_ts;
}

void semantic_cache_reset_stats(void)
{
  memset(&g_cache_ctx.stats, 0, sizeof(semantic_cache_stats_t));
  g_cache_ctx.stats.last_reset_ts = time(NULL);
}
```

### 4.3 Redis INFO Parsing (Eviction Stats)

```c
int semantic_cache_get_redis_info(char *info_out, size_t info_len)
{
  if (!g_cache_ctx.initialized) {
    return -1;
  }
  
  redis_conn_t *conn = acquire_redis_conn(g_cache_ctx.pool);
  if (!conn) {
    return -1;
  }
  
  // Get Redis INFO stats
  redisReply *reply = redisCommand(conn->ctx, "INFO stats");
  
  if (check_redis_error(conn, reply) != 0) {
    release_redis_conn(g_cache_ctx.pool, conn);
    return -1;
  }
  
  if (reply->type == REDIS_REPLY_STRING) {
    strncpy(info_out, reply->str, info_len - 1);
    info_out[info_len - 1] = '\0';
  }
  
  freeReplyObject(reply);
  release_redis_conn(g_cache_ctx.pool, conn);
  
  return 0;
}

// Parse evicted_keys from INFO output
uint64_t semantic_cache_get_evictions(void)
{
  char info[8192];
  if (semantic_cache_get_redis_info(info, sizeof(info)) != 0) {
    return 0;
  }
  
  // Parse: evicted_keys:12345
  char *line = strstr(info, "evicted_keys:");
  if (!line) {
    return 0;
  }
  
  return strtoull(line + 13, NULL, 10);
}
```

---

## 5. Error Scenarios & Recovery

### 5.1 Connection Timeout

**Scenario:** Redis slow response (network latency spike)

**Detection:** `redisSetTimeout()` triggers REDIS_ERR_TIMEOUT

**Recovery:**
```c
if (conn->ctx->err == REDIS_ERR_TIMEOUT) {
  log_warn("P1 Cache: Redis timeout (%dms), treating as MISS",
           g_cache_ctx.config.timeout_ms);
  
  // Treat as cache MISS (continue to vLLM)
  return -1;
}
```

### 5.2 Connection Refused

**Scenario:** Redis server down or unreachable

**Detection:** `redisConnect()` fails with REDIS_ERR_IO

**Recovery:**
```c
// Circuit breaker: After 5 consecutive failures, disable cache for 30s
if (g_cache_ctx.circuit_breaker.error_count >= 5) {
  g_cache_ctx.config.enabled = 0;  // Disable cache
  g_cache_ctx.circuit_breaker.circuit_open_ts = time(NULL);
  
  log_error("P1 Cache: Circuit breaker OPEN (5 failures), disabling cache for 30s");
}
```

### 5.3 Memory Exhaustion

**Scenario:** Redis maxmemory limit reached

**Detection:** Redis returns `(error) OOM command not allowed when used memory > 'maxmemory'`

**Recovery:**
```c
if (reply->type == REDIS_REPLY_ERROR && strstr(reply->str, "OOM")) {
  log_warn("P1 Cache: Redis out of memory, relying on LRU eviction");
  
  // Not a critical error - Redis will evict LRU keys
  // Continue operation (writes may fail, reads still work)
  return 0;
}
```

---

## 6. Performance Tuning

### 6.1 Connection Pool Sizing

**Formula:** `pool_size = (target_QPS × cache_rate) / (1000 / latency_ms)`

**Example:**
- Target: 120K RPS
- Cache rate: 30% (36K cache ops/sec)
- Redis latency: 1ms average

```
pool_size = 36000 / (1000 / 1) = 36 connections
```

**But:** hiredis connections are lightweight, and pipelining helps

**Recommendation:** Start with **8 connections**, monitor contention, scale up if needed

### 6.2 Pipelining (Future Optimization)

**Concept:** Batch multiple Redis commands in one network roundtrip

```c
// Example: Batch 10 GET commands
redisAppendCommand(ctx, "GET key1");
redisAppendCommand(ctx, "GET key2");
// ... (8 more)

for (int i = 0; i < 10; i++) {
  redisReply *reply;
  redisGetReply(ctx, (void**)&reply);
  // Process reply
  freeReplyObject(reply);
}
```

**Benefit:** Reduce network overhead (10 ops in 1 RTT vs 10 RTTs)

**Trade-off:** Increased complexity (defer to P2 if needed)

### 6.3 Redis Persistence Trade-offs

| Mode | Durability | Performance | Use Case |
|------|------------|-------------|----------|
| **No persistence** | ❌ Lost on restart | 🚀 Fastest | Cache-only (acceptable for P1) |
| **RDB snapshots** | ⚠️ Lose recent writes | ⚡ Fast | Warm cache on restart |
| **AOF** | ✅ Full durability | 🐌 Slower | Mission-critical data |

**Recommendation for P1:** No persistence (cache is ephemeral, can rebuild)

---

**Next Document:** `05_CHWBL_INTEGRATION.md` - Integration with existing CHWBL routing
