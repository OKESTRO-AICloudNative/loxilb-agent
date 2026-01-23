# P1 Semantic Cache - CHWBL Integration

**Document Version:** 2.0  
**Date:** 2025-11-23  
**Parent:** `04_BACKEND_INTEGRATION.md`  
**Backend Compatibility:** ✅ Works with both xSync and Redis Cluster backends

---

## 1. Integration Overview

### 1.1 No Architectural Conflict

**Key Principle:** Semantic cache and CHWBL serve **complementary** purposes:

| Layer | Purpose | Optimization Target | Success Metric |
|-------|---------|---------------------|----------------|
| **Semantic Cache (P1)** | Response reuse | Avoid GPU inference entirely | 20-40% requests served from cache |
| **CHWBL Routing (Existing)** | Cache locality | Maximize vLLM prefix cache hits | 75-90% prefix cache hit rate |

**Request Flow (Backend-Agnostic):**
```
1. Client Request
   ↓
2. 🆕 Semantic Cache Check (xSync OR Redis Cluster)
   ├─ HIT  → Return cached response (<1-3ms) ✅ DONE
   └─ MISS → Continue to step 3
   ↓
3. CHWBL Tier 1: Conversation Affinity
   ├─ Check conv_map hash table
   ├─ IF found: route to cached endpoint
   └─ ELSE: Continue to Tier 2
   ↓
4. CHWBL Tier 2: GPU-Aware Selection
   ├─ Fetch vLLM metrics (gpu_cache_usage_perc, queue_depth)
   ├─ Score endpoints by utilization
   └─ Select best GPU
   ↓
5. CHWBL Tier 3: Hash Ring Fallback
   ├─ Binary search: prefix_hash → virtual node → endpoint
   └─ Bounded loads enforcement
   ↓
6. Health Check & Circuit Breaker
   ├─ Validate endpoint health
   └─ Fallback if unhealthy
   ↓
7. Forward to vLLM Backend
   ↓
8. 🆕 Cache Write-Back (Backend-Specific)
   └─ xSync: Replicate to cluster / Redis: SET with TTL
```

### 1.2 Backend Performance Impact on CHWBL

**xSync Backend:**
- Cache lookup overhead: <1ms (local hash table)
- Impact on CHWBL routing: **Negligible** (<0.1% latency increase)
- Benefit: 30-40% requests bypass CHWBL entirely (cache hit)

**Redis Cluster Backend:**
- Cache lookup overhead: ~2ms (network RTT)
- Impact on CHWBL routing: **Minimal** (~0.5% latency increase on cache miss)
- Benefit: 30-40% requests bypass CHWBL entirely (cache hit)

**Why This Works:**

**Semantic Cache Early-Exit:**
- Checked **BEFORE** CHWBL routing
- On cache HIT: Skip all routing logic (save ~2-6μs + vLLM latency)
- On cache MISS: Existing CHWBL logic unchanged

**CHWBL Prefix Optimization:**
- When semantic cache misses, CHWBL ensures same conversation → same endpoint
- vLLM prefix cache hit (75-90%) reduces inference time by 50-70%
- Combined: 30% semantic hits + 60% prefix hits = 90% requests optimized

---

## 2. Code Integration Points

### 2.1 Location in sockproxy.c

**Current flow (before P1):**

```c
// sockproxy.c, around line 4100-4170

if (pfe->http_pok && pfe->http_body_complete) {
  // HTTP parsing complete
  
  // P0.2: Extract LLM prefix from JSON body
  if (extract_llm_prefix(body_start, body_len, &pfe->prefix_key) == 0) {
    // P1.1: Compute prefix hash for CHWBL
    uint64_t prefix_hash = compute_prefix_hash(&pfe->prefix_key);
    pfe->prefix_key.hash = prefix_hash;
    
    // P0.3: Generate conversation ID
    if (!pfe->has_conv_id && pfe->prefix_key.valid) {
      snprintf(pfe->conversation_id, sizeof(pfe->conversation_id),
               "auto-%016lx-%08lx", prefix_hash, ...);
      pfe->has_conv_id = 1;
    }
  }
  
  // Setup backend connection (CHWBL routing happens here)
  if (setup_proxy_path(&key, &rkey, pfe, phurl)) {
    goto restart;
  }
  
  // Forward to backend
  if (pfe->rfd[0] > 0) {
    proxy_multiplexor(pfe, pfe->rcvbuf, pfe->rcv_off);
  }
}
```

**New flow (with P1 Semantic Cache):**

```c
// sockproxy.c, around line 4100-4170

if (pfe->http_pok && pfe->http_body_complete) {
  // HTTP parsing complete
  
  // P0.2: Extract LLM prefix from JSON body
  if (extract_llm_prefix(body_start, body_len, &pfe->prefix_key) == 0) {
    // P1.1: Compute prefix hash for CHWBL
    uint64_t prefix_hash = compute_prefix_hash(&pfe->prefix_key);
    pfe->prefix_key.hash = prefix_hash;
    
    // P0.3: Generate conversation ID
    if (!pfe->has_conv_id && pfe->prefix_key.valid) {
      snprintf(pfe->conversation_id, sizeof(pfe->conversation_id),
               "auto-%016lx-%08lx", prefix_hash, ...);
      pfe->has_conv_id = 1;
    }
    
    // ========================================================
    // 🆕 P1 SEMANTIC CACHE INTEGRATION POINT #1: LOOKUP
    // ========================================================
    if (g_semantic_cache_enabled && pfe->prefix_key.valid) {
      char cache_key[SEMANTIC_CACHE_KEY_MAX_LEN];
      char cached_response[SEMANTIC_CACHE_RESPONSE_MAX];
      size_t cached_len = 0;
      
      // Generate cache key from prompt + model + params
      if (generate_cache_key(pfe, cache_key, sizeof(cache_key)) == 0) {
        
        // Attempt cache lookup
        int lookup_result = semantic_cache_lookup(cache_key, 
                                                  cached_response,
                                                  &cached_len,
                                                  sizeof(cached_response));
        
        if (lookup_result == 0) {
          // ✅ CACHE HIT - Return cached response immediately
          log_info("P1 Cache HIT: key=%s, size=%zu bytes", cache_key, cached_len);
          
          // Send cached response to client
          if (send_cached_response(pfe, cached_response, cached_len) == 0) {
            // Reset state for next request (keep-alive)
            reset_connection_state(pfe);
            
            // EARLY EXIT - skip CHWBL routing and vLLM inference
            // This is the critical optimization: avoid all downstream processing
            break;
          }
        } else if (lookup_result == -1) {
          // ❌ Cache MISS - continue to CHWBL routing
          log_debug("P1 Cache MISS: key=%s, routing to vLLM", cache_key);
          
          // Store cache key in pfe for write-back after vLLM response
          strncpy(pfe->cache_key, cache_key, sizeof(pfe->cache_key));
          pfe->cache_key_valid = 1;
        }
        // lookup_result == -2 (ERROR) - log and continue to vLLM
      }
    }
    // ========================================================
    // END SEMANTIC CACHE LOOKUP
    // ========================================================
  }
  
  // Setup backend connection (CHWBL routing - UNCHANGED)
  if (setup_proxy_path(&key, &rkey, pfe, phurl)) {
    goto restart;
  }
  
  // Forward to backend
  if (pfe->rfd[0] > 0) {
    proxy_multiplexor(pfe, pfe->rcvbuf, pfe->rcv_off);
  }
}
```

### 2.2 CHWBL Routing (Unchanged)

**File:** `sockproxy.c`, function `proxy_setup_ep__()`

**Current implementation (lines 1100-1220):**

```c
static int
proxy_setup_ep__(uint32_t xip, uint16_t xport, uint8_t protocol,
                 const char *host_str, 
                 const char *conv_id,  // P0.3: Conversation ID
                 uint64_t prefix_hash, // P1.3: Prefix hash for CHWBL
                 proxy_ep_sel_t *ep_sel,
                 proxy_epval_t **epv, int *seltype, uint32_t *rid,
                 void *ssl_ctx, void **ssl, uint32_t client_ip)
{
  // ... find proxy_map_ent_t node ...
  
  if (node->val.proxy_mode == PROXY_MODE_ALL) {
    // ... handle PROXY_MODE_ALL ...
    
    // TIER 1: Conversation Affinity (CHWBL)
    // Check if conversation ID exists in conv_map hash table
    conversation_mapping_t *mapping = get_conversation_mapping(&node->val, conv_id);
    
    if (mapping) {
      // Conversation found → route to cached endpoint
      int ep_idx = mapping->ep_idx;
      
      // Validate endpoint health
      if (is_endpoint_healthy(tepval, ep_idx)) {
        log_debug("P0.3: Conversation affinity HIT - conv_id=%s → EP%d", 
                  conv_id, ep_idx);
        
        // Connect to affinity endpoint
        epip = tepval->eps[ep_idx].xip;
        epport = tepval->eps[ep_idx].xport;
        epprotocol = tepval->eps[ep_idx].protocol;
        
        ep_sel->ep_cfds[0].ep_cfd = proxy_setup_ep_connect(epip, epport, ...);
        ep_sel->ep_cfds[0].ep_num = ep_idx;
        ep_sel->n_eps = 1;
        
        *seltype = tepval->select;  // PROXY_SEL_CHWBL or PROXY_SEL_GPU_AWARE
        *rid = tepval->_id;
        *epv = tepval;
        
        return 0;  // Success
      }
    }
    
    // TIER 2: GPU-Aware Selection (if PROXY_SEL_GPU_AWARE)
    if (tepval->select == PROXY_SEL_GPU_AWARE) {
      int ep_idx = select_best_gpu_endpoint(tepval);
      
      if (ep_idx >= 0) {
        // ... connect to selected GPU ...
        
        // Store conversation mapping for future requests
        store_conversation_mapping(&node->val, conv_id, ep_idx);
        
        return 0;
      }
    }
    
    // TIER 3: Hash Ring Fallback (if PROXY_SEL_CHWBL)
    if (tepval->select == PROXY_SEL_CHWBL && tepval->hash_ring) {
      int ep_idx = chwbl_ring_lookup(tepval->hash_ring, prefix_hash);
      
      if (ep_idx >= 0) {
        // ... connect to hash ring endpoint ...
        
        // Store conversation mapping
        store_conversation_mapping(&node->val, conv_id, ep_idx);
        
        return 0;
      }
    }
    
    // Fallback: Round-robin or sticky session
    // ... existing selection logic ...
  }
  
  return -1;
}
```

**🔑 Key Observation:** CHWBL routing is **ONLY INVOKED** on semantic cache MISS. On cache HIT, `proxy_setup_ep__()` is never called.

---

## 3. Cache Write-Back Integration

### 3.1 Response Detection

**Challenge:** Detect when complete vLLM response is received

**Solution:** Check for JSON completion markers

```c
// Helper function to detect complete LLM response
static int is_complete_llm_response(const uint8_t *buf, size_t len)
{
  // LLM responses are JSON objects or SSE streams
  
  // For non-streaming (JSON):
  // Check for closing brace and newline: "}\n" or "}\r\n"
  if (len >= 2) {
    if (buf[len-1] == '\n' && buf[len-2] == '}') {
      return 1;  // Complete JSON response
    }
    if (len >= 3 && buf[len-1] == '\n' && buf[len-2] == '\r' && buf[len-3] == '}') {
      return 1;  // Complete JSON response with CRLF
    }
  }
  
  // For streaming (SSE):
  // Check for "data: [DONE]\n\n"
  if (len >= 14) {
    if (strstr((const char*)buf + (len - 20 > 0 ? len - 20 : 0), "data: [DONE]") != NULL) {
      return 1;  // Complete SSE stream
    }
  }
  
  return 0;  // Incomplete response
}
```

### 3.2 Write-Back Location

**File:** `sockproxy.c`, around line 4250 (backend → client forwarding)

```c
// Backend → Proxy direction (odir=1) - response forwarding

if (pfe->odir) {
  // ... existing response forwarding code ...
  
  if (pfe->rfd[0] > 0) {
    PROXY_ENT_LOCK(pfe);
    pfe_ent_accouting(pfe, rc, 0);
    PROXY_ENT_UNLOCK(pfe);
    
    // Forward to client
    if (proxy_multiplexor(pfe, pfe->rcvbuf, rc)) {
      goto restart;
    }
    
    // ========================================================
    // 🆕 P1 SEMANTIC CACHE INTEGRATION POINT #2: WRITE-BACK
    // ========================================================
    if (g_semantic_cache_enabled && 
        pfe->cache_key_valid && 
        is_complete_llm_response(pfe->rcvbuf, rc)) {
      
      // Extract TTL from model config (default: 1 hour)
      uint32_t ttl = get_model_ttl(pfe->prefix_key.model);
      
      // Store response in cache (async, non-blocking)
      int store_result = semantic_cache_store(pfe->cache_key,
                                              (const char *)pfe->rcvbuf,
                                              rc,
                                              ttl);
      
      if (store_result == 0) {
        log_debug("P1 Cache WRITE: key=%s, size=%zu bytes, ttl=%us", 
                  pfe->cache_key, rc, ttl);
      } else {
        log_warn("P1 Cache WRITE failed: key=%s (non-critical, continuing)",
                 pfe->cache_key);
      }
      
      // Clear cache key for next request
      pfe->cache_key_valid = 0;
    }
    // ========================================================
    // END SEMANTIC CACHE WRITE-BACK
    // ========================================================
  }
}
```

---

## 4. Per-Model TTL Configuration

### 4.1 TTL Mapping

```c
// semantic_cache.c

typedef struct model_ttl_config {
  const char *model_pattern;  // Model name (glob pattern support)
  uint32_t ttl_sec;           // TTL in seconds
} model_ttl_config_t;

static const model_ttl_config_t g_model_ttls[] = {
  // OpenAI models
  {"gpt-4",         7200},  // 2 hours (premium, stable responses)
  {"gpt-4-turbo",   7200},
  {"gpt-3.5-turbo", 3600},  // 1 hour
  
  // Open-source models
  {"llama-2-*",     3600},  // Llama family (1 hour)
  {"llama-3-*",     3600},
  {"mistral-*",     3600},  // Mistral family
  {"mixtral-*",     3600},
  
  // Code models (shorter TTL - more variability)
  {"codellama-*",   1800},  // 30 minutes
  {"starcoder-*",   1800},
  
  // Embedding models (very stable, longer TTL)
  {"*-embedding-*", 14400}, // 4 hours
  
  // Default fallback
  {"*",             3600},  // 1 hour (catch-all)
};

// Get TTL for model (with pattern matching)
uint32_t get_model_ttl(const char *model_name)
{
  if (!model_name || model_name[0] == '\0') {
    return SEMANTIC_CACHE_DEFAULT_TTL;
  }
  
  // Iterate through model TTL config
  for (size_t i = 0; i < sizeof(g_model_ttls) / sizeof(g_model_ttls[0]); i++) {
    if (pattern_match(g_model_ttls[i].model_pattern, model_name)) {
      return g_model_ttls[i].ttl_sec;
    }
  }
  
  // Fallback to default
  return SEMANTIC_CACHE_DEFAULT_TTL;
}

// Simple glob pattern matching (* wildcard only)
static int pattern_match(const char *pattern, const char *str)
{
  if (strcmp(pattern, "*") == 0) {
    return 1;  // Match all
  }
  
  const char *star = strchr(pattern, '*');
  
  if (!star) {
    // No wildcard - exact match
    return strcmp(pattern, str) == 0;
  }
  
  // Prefix match before *
  size_t prefix_len = star - pattern;
  if (strncmp(pattern, str, prefix_len) != 0) {
    return 0;
  }
  
  // Suffix match after *
  const char *suffix = star + 1;
  if (*suffix == '\0') {
    return 1;  // Pattern ends with *, prefix matched
  }
  
  size_t suffix_len = strlen(suffix);
  size_t str_len = strlen(str);
  
  if (str_len < prefix_len + suffix_len) {
    return 0;  // String too short
  }
  
  return strcmp(str + str_len - suffix_len, suffix) == 0;
}
```

---

## 5. Conversation Tracking Integration

### 5.1 Conversation ID Usage

**Existing CHWBL:**
- Uses `conversation_id` to maintain endpoint affinity (same conv → same GPU)
- Stored in hash table: `conv_map[conversation_id] → endpoint_idx`

**Semantic Cache:**
- Does NOT use `conversation_id` in cache key (by design)
- Cache key uses `messages[]` array (full conversation history)

**Why this works:**

```
Example: 3-turn conversation

Turn 1:
  messages: [{"role":"user","content":"Hello"}]
  cache_key: hash("user:Hello|model|...")
  → Cache MISS → vLLM inference → Store in cache
  → CHWBL: Store conv_id="conv123" → endpoint=GPU1

Turn 2:
  messages: [
    {"role":"user","content":"Hello"},
    {"role":"assistant","content":"Hi!"},
    {"role":"user","content":"What's 2+2?"}
  ]
  cache_key: hash("user:Hello|assistant:Hi!|user:What's 2+2?|model|...")
  → Cache MISS (different prompt) → vLLM inference → Store in cache
  → CHWBL: Lookup conv_id="conv123" → route to GPU1 (affinity preserved!)

Turn 3 (repeat query):
  messages: [same as Turn 2]
  cache_key: hash("user:Hello|assistant:Hi!|user:What's 2+2?|model|...")
  → Cache HIT! → Return cached response (skip CHWBL entirely)
```

**Key Insight:** 
- Semantic cache optimizes for **exact query repetition** (across users)
- CHWBL optimizes for **conversation locality** (same user, different turns)
- They work together: Cache HIT = skip CHWBL, Cache MISS = CHWBL ensures affinity

---

## 6. Data Structure Extensions

### 6.1 proxy_fd_ent_t Updates

**File:** `sockproxy.h`, struct `proxy_fd_ent`

```c
struct proxy_fd_ent {
  // ... existing fields ...
  
  llm_prefix_key_t prefix_key;  // P0.2: LLM prefix extraction
  char conversation_id[MAX_CONV_ID_LEN];  // P0.3: Conversation ID
  int has_conv_id;  // P0.3: Flag indicating conversation ID present
  
  // 🆕 P1 SEMANTIC CACHE ADDITIONS
  char cache_key[SEMANTIC_CACHE_KEY_MAX_LEN];  // Generated cache key
  uint8_t cache_key_valid;  // 1 = cache key set (write-back pending)
  
  // ... existing fields ...
};
```

**Initialization:**

```c
// In proxy_notifier(), when accepting new connection:

npfe1 = calloc(1, sizeof(*npfe1));
// ... existing initialization ...

// 🆕 Initialize cache fields
npfe1->cache_key[0] = '\0';
npfe1->cache_key_valid = 0;
```

### 6.2 Global Cache Enable Flag

**File:** `sockproxy.c`

```c
// Global cache enable flag (controlled by config or CLI arg)
static uint8_t g_semantic_cache_enabled = 0;

// Initialize during proxy_main()
int proxy_main(sockmap_cb_t cb, int ktls_enabled, int cache_enabled)
{
  // ... existing initialization ...
  
  // 🆕 Initialize semantic cache
  if (cache_enabled) {
    semantic_cache_config_t cache_config = {
      .redis_host = "localhost",  // TODO: Load from config file
      .redis_port = 6379,
      .redis_password = "",
      .redis_db = 0,
      .default_ttl_sec = 3600,
      .max_response_size = 65536,
      .timeout_ms = 50,
      .enabled = 1,
      .write_async = 0,  // P1: Sync writes (simplest)
    };
    
    if (semantic_cache_init(&cache_config) == 0) {
      g_semantic_cache_enabled = 1;
      log_info("P1 Cache: Enabled (Redis: %s:%u)", 
               cache_config.redis_host, cache_config.redis_port);
    } else {
      log_warn("P1 Cache: Initialization failed, cache disabled");
      g_semantic_cache_enabled = 0;
    }
  }
  
  // ... rest of initialization ...
}
```

---

## 7. Performance Impact Analysis

### 7.1 Latency Breakdown

**Without Semantic Cache:**
```
Client Request
  → TLS Handshake (~5-20ms, only first request)
  → HTTP Parse (~0.5ms)
  → CHWBL Tier 1: Conversation lookup (~0.5μs)
  → CHWBL Tier 2: GPU selection (~2μs)
  → CHWBL Tier 3: Hash ring (~0.1μs)
  → vLLM Inference (~100-500ms) ← BOTTLENECK
  → Response forward (~1ms)
Total: ~100-520ms
```

**With Semantic Cache (HIT):**
```
Client Request
  → TLS Handshake (~5-20ms, only first request)
  → HTTP Parse (~0.5ms)
  → Cache Lookup (~2-5ms) ← Redis GET
  → Response forward (~1ms)
Total: ~3-26ms (95% reduction!) ✅
```

**With Semantic Cache (MISS):**
```
Client Request
  → TLS Handshake (~5-20ms, only first request)
  → HTTP Parse (~0.5ms)
  → Cache Lookup (~2-5ms) ← Redis GET (miss)
  → CHWBL routing (~2-3μs) ← UNCHANGED
  → vLLM Inference (~100-500ms)
  → Response forward (~1ms)
  → Cache Write (~2-5ms) ← Redis SETEX (async)
Total: ~103-526ms (~3ms overhead, acceptable)
```

### 7.2 Throughput Impact

**Scenario:** 120K RPS, 30% cache hit rate

**Cache Operations:**
- Lookups: 120K RPS (all requests)
- Hits: 36K RPS (30%)
- Misses: 84K RPS (70%)
- Writes: 84K RPS (cache misses)

**Redis Load:**
- Total ops: 120K GET + 84K SET = 204K ops/sec
- Per connection (8 pool): 204K / 8 = 25.5K ops/sec/conn
- Well within Redis capacity (100K+ ops/sec single-threaded)

**vLLM Load Reduction:**
- Before cache: 120K requests → vLLM
- After cache: 84K requests → vLLM (30% reduction)
- Frees up GPU capacity for more users or higher quality models

---

## 8. Testing Integration

### 8.1 Unit Tests

```c
// test_semantic_cache_integration.c

void test_cache_hit_skips_chwbl()
{
  // Setup: Populate cache with response
  semantic_cache_store("sc:v1:llama-2-7b:abc123", 
                       "{\"choices\":[...]}", 100, 3600);
  
  // Simulate HTTP request with matching prompt
  proxy_fd_ent_t pfe = {0};
  strcpy(pfe.prefix_key.model, "llama-2-7b");
  // ... set messages to match cache key ...
  
  // Generate cache key
  char cache_key[256];
  generate_cache_key(&pfe, cache_key, sizeof(cache_key));
  
  // Should get cache HIT
  char response[1024];
  size_t response_len;
  int result = semantic_cache_lookup(cache_key, response, &response_len, sizeof(response));
  
  assert(result == 0);  // HIT
  assert(response_len > 0);
  
  // Verify CHWBL routing was NOT called
  // (In real implementation, mock proxy_setup_ep__() and verify call count == 0)
}

void test_cache_miss_invokes_chwbl()
{
  // Setup: Empty cache
  
  // Simulate HTTP request
  proxy_fd_ent_t pfe = {0};
  strcpy(pfe.prefix_key.model, "llama-2-7b");
  // ... set unique messages ...
  
  // Generate cache key
  char cache_key[256];
  generate_cache_key(&pfe, cache_key, sizeof(cache_key));
  
  // Should get cache MISS
  char response[1024];
  size_t response_len;
  int result = semantic_cache_lookup(cache_key, response, &response_len, sizeof(response));
  
  assert(result == -1);  // MISS
  
  // Verify CHWBL routing WAS called
  // (Mock proxy_setup_ep__() and verify call count == 1)
}
```

### 8.2 Integration Tests

**Test Scenario 1: Cache HIT → No vLLM Call**

```bash
# Start loxilb with cache enabled
./loxilb --cache --redis localhost:6379

# Populate cache
curl -X POST http://localhost:8080/v1/chat/completions \
  -H "Content-Type: application/json" \
  -d '{"model":"llama-2-7b","messages":[{"role":"user","content":"Hello"}]}'

# Repeat request (should hit cache)
time curl -X POST http://localhost:8080/v1/chat/completions \
  -H "Content-Type: application/json" \
  -d '{"model":"llama-2-7b","messages":[{"role":"user","content":"Hello"}]}'

# Expected: <10ms response (vs 200ms without cache)
# Check logs: Should see "P1 Cache HIT"
# Check metrics: semantic_cache_hits_total should increment
```

**Test Scenario 2: Cache MISS → CHWBL Routing**

```bash
# New unique request
curl -X POST http://localhost:8080/v1/chat/completions \
  -H "Content-Type: application/json" \
  -d '{"model":"llama-2-7b","messages":[{"role":"user","content":"Unique query 123"}]}'

# Expected: ~200ms response (vLLM inference)
# Check logs: Should see "P1 Cache MISS" → CHWBL routing → vLLM call
# Check Redis: New key should be stored
```

---

## 9. Rollback & Feature Toggle

### 9.1 Runtime Disable

```c
// Disable cache at runtime (without restart)

// Option 1: Signal handler (e.g., SIGUSR1)
void handle_sigusr1(int sig)
{
  g_semantic_cache_enabled = !g_semantic_cache_enabled;
  log_info("P1 Cache: %s", g_semantic_cache_enabled ? "ENABLED" : "DISABLED");
}

// Option 2: Admin API endpoint
int admin_toggle_cache(int enable)
{
  if (enable && !g_semantic_cache_enabled) {
    // Re-enable cache
    if (semantic_cache_health_check() == 0) {
      g_semantic_cache_enabled = 1;
      log_info("P1 Cache: Re-enabled via admin API");
      return 0;
    } else {
      log_error("P1 Cache: Health check failed, cannot enable");
      return -1;
    }
  } else if (!enable && g_semantic_cache_enabled) {
    // Disable cache
    g_semantic_cache_enabled = 0;
    log_info("P1 Cache: Disabled via admin API");
    return 0;
  }
  
  return 0;  // Already in desired state
}
```

### 9.2 Gradual Rollout

```c
// Feature flag: Enable cache for N% of requests

static uint8_t g_cache_rollout_percent = 100;  // 0-100

int should_use_cache()
{
  if (!g_semantic_cache_enabled) {
    return 0;
  }
  
  if (g_cache_rollout_percent >= 100) {
    return 1;  // Fully enabled
  }
  
  // Use request hash for deterministic sampling
  uint32_t rand = random();
  return (rand % 100) < g_cache_rollout_percent;
}

// Usage in sockproxy.c:
if (should_use_cache() && pfe->prefix_key.valid) {
  // ... cache lookup ...
}
```

---

## 10. Migration Path

### 10.1 Phase 1: Dark Launch (Week 1)

**Goal:** Validate cache integration without affecting production

```c
// Enable cache in read-only mode (lookups only, no writes)
g_semantic_cache_enabled = 1;
g_cache_write_enabled = 0;  // NEW FLAG

// Cache lookup happens, but on MISS:
// - Continue to vLLM (as normal)
// - Do NOT write response to cache

// Monitor:
// - Cache hit rate (should be 0% initially)
// - Redis latency
// - No CHWBL degradation
```

### 10.2 Phase 2: Write-Back Enabled (Week 1-2)

**Goal:** Start building cache, validate write performance

```c
g_cache_write_enabled = 1;

// Now cache writes happen after vLLM responses
// Monitor:
// - Cache growth rate
// - Write latency
// - No vLLM latency increase
```

### 10.3 Phase 3: Full Production (Week 2)

**Goal:** Leverage cache for performance gains

```c
// Cache fully operational (reads + writes)
// Monitor:
// - Cache hit rate (target: 20-40%)
// - vLLM load reduction
// - P99 latency improvement
```

---

**Next Document:** `06_TESTING_VALIDATION.md` - Test strategy, benchmarks, load testing
