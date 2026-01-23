  # 🎯 Current Limitation Analysis

  ## Problem Statement

  The current endpoint mapping uses only hostname (host_url) as the lookup key:

  ```c
  // sockproxy.c:1132-1141 - HTTP/1.1  
  HASH_FIND_STR(ent->val.ephash, host_only, tepval);

  // sockproxy_h2.c:1544-1552 - HTTP/2  
  HASH_FIND_STR(ent->val.ephash, lookup_host, tepval);
  ```

  This means you CANNOT distinguish:
  - api.example.com/users → User Service Backend ❌
  - api.example.com/orders → Order Service Backend ❌
  - api.example.com/products → Product Service Backend ❌

  All three would resolve to the SAME backend pool because the hash key is just "api.example.com".

  ---
  # 📋 Implementation Plan: Host + Path Prefix Routing

  ## Phase 1: Data Structure Foundation (Week 1)

  ### 1.1 Extend Configuration Schema

  File: loxilb-ebpf/common/sockproxy.h
  ```c
  typedef struct proxy_arg {
    char host_url[256];         // Existing: "api.example.com"
    char path_prefix[256];      // NEW: "/v1/users" (optional)
    uint8_t path_match_mode;    // NEW: 0=disabled, 1=prefix, 2=exact
    // ... existing fields
  } proxy_arg_t;
  ```

  ### 1.2 Update REST API

  File: api/restapi/handler/loadbalancer.go
  ```go
  {
    "serviceArguments": {
      "externalIP": "10.10.10.1",
      "port": 443,
      "protocol": "https",
      "hostUrl": "api.example.com",
      "pathPrefix": "/v1/users",     // NEW field
      "pathMatchMode": "prefix"       // NEW field: "prefix" | "exact"
    },
    "endpoints": [...]
  }
  ```

  ### 1.3 Storage Format Change

  File: loxilb-ebpf/common/sockproxy.c
  ```c

  Change ephash key from:
  "api.example.com"  // Old format

  To composite key:
  "api.example.com|/v1/users"  // New format: host|prefix

  Implementation:
  static void build_ephash_key(char *key_buf, size_t buf_size,
                                 const char *host, const char *path_prefix) {
    if (path_prefix && path_prefix[0] != '\0') {
      snprintf(key_buf, buf_size, "%s|%s", host, path_prefix);
    } else {
      // Backward compatibility: hostname-only
      snprintf(key_buf, buf_size, "%s", host);
    }
  }
  ```

  ---
  ## Phase 2: Longest Prefix Match (LPM) Logic (Week 2)

  ### 2.1 Implement Path Matching Function

  File: loxilb-ebpf/common/sockproxy.c (new function)
  ```c
  /**
   * Find endpoint using longest prefix match
   * Example: Request path "/v1/users/123" matches:
   *   - "/v1/users" ✅ (longest match)
   *   - "/v1" ❌ (shorter, lower priority)
   *   - "/" ❌ (default, lowest priority)
   */
  static proxy_epval_t* 
  find_endpoint_by_path_lpm(proxy_map_ent_t *ent, 
                            const char *host,
                            const char *request_path)
  {
    proxy_epval_t *best_match = NULL;
    proxy_epval_t *tepval;
    char search_key[512];
    char path_copy[256];
    int best_match_len = -1;

    // Try progressively shorter prefixes
    // "/v1/users/profile" → "/v1/users" → "/v1" → "/"
    strncpy(path_copy, request_path, sizeof(path_copy));

    while (strlen(path_copy) > 0) {
      // Build search key: "host|path"
      build_ephash_key(search_key, sizeof(search_key), host, path_copy);

      // Try to find this prefix
      HASH_FIND_STR(ent->val.ephash, search_key, tepval);

      if (tepval && strlen(path_copy) > best_match_len) {
        best_match = tepval;
        best_match_len = strlen(path_copy);
      }

      // Shorten path: "/v1/users" → "/v1"
      char *last_slash = strrchr(path_copy, '/');
      if (last_slash == path_copy) {
        // Reached root "/"
        break;
      } else if (last_slash) {
        *last_slash = '\0';
      } else {
        break;
      }
    }

    // Fallback: Try hostname-only (backward compatibility)
    if (!best_match) {
      build_ephash_key(search_key, sizeof(search_key), host, "");
      HASH_FIND_STR(ent->val.ephash, search_key, tepval);
      best_match = tepval;
    }

    return best_match;
  }
  ```

  ### 2.2 Integrate into HTTP/1.1 Flow

  File: loxilb-ebpf/common/sockproxy.c:1106 (proxy_setup_ep__ function)

  ```c
  // Extract path from HTTP request (already parsed in pfe->rcvbuf)
  char request_path[256] = "/";  // Default to root
  // TODO: Parse HTTP request line to extract path

  // Use LPM instead of simple hostname lookup
  tepval = find_endpoint_by_path_lpm(node, lookup_host, request_path);
  ```

  ### 2.3 Integrate into HTTP/2 Flow

  File: loxilb-ebpf/common/sockproxy_h2.c:1544 (proxy_h2_forward_to_backend)

  ```c
  // Path already available in stream->path (line 331)
  const char *request_path = stream->path[0] ? stream->path : "/";

  // Use LPM for endpoint selection
  tepval = find_endpoint_by_path_lpm(ent, lookup_host, request_path);
  ```

  ---
  ## Phase 3: Performance Optimization (Week 3)

  ### 3.1 Add Per-Host Path Cache

  File: loxilb-ebpf/common/sockproxy.h

  ```c
  #define PATH_CACHE_SIZE 128

  typedef struct path_cache_entry {
    char path[256];
    proxy_epval_t *tepval;
    time_t last_access;
    UT_hash_handle hh;
  } path_cache_entry_t;

  typedef struct proxy_epval {
    // ... existing fields
    path_cache_entry_t *path_cache;  // NEW: LRU cache
    pthread_rwlock_t cache_lock;      // NEW: Thread-safe access
  } proxy_epval_t;
  ```

  ### 3.2 Cache Lookup with LRU Eviction

  ```c
  static proxy_epval_t*
  find_endpoint_cached(proxy_map_ent_t *ent,
                       const char *host, 
                       const char *path)
  {
    path_cache_entry_t *cache_entry = NULL;
    char cache_key[512];
    snprintf(cache_key, sizeof(cache_key), "%s|%s", host, path);

    // Try cache first (O(1) lookup)
    pthread_rwlock_rdlock(&ent->val.cache_lock);
    HASH_FIND_STR(ent->val.path_cache, cache_key, cache_entry);
    pthread_rwlock_unlock(&ent->val.cache_lock);

    if (cache_entry) {
      cache_entry->last_access = time(NULL);
      return cache_entry->tepval;  // Cache hit!
    }

    // Cache miss - perform LPM
    proxy_epval_t *tepval = find_endpoint_by_path_lpm(ent, host, path);

    // Store in cache for future requests
    if (tepval) {
      cache_insert(ent, cache_key, tepval);
    }

    return tepval;
  }
  ```

  ---
  ## Phase 4: Testing & Documentation (Week 4)

  ### 4.1 Integration Tests

  Directory: cicd/l7-path-routing/
  
  ```yaml
  Test scenarios:
  test_1_basic_path_routing:
    config:
      - host: "api.example.com", prefix: "/users" → backend_pool_1
      - host: "api.example.com", prefix: "/orders" → backend_pool_2
    requests:
      - GET api.example.com/users/123 → expect backend_pool_1
      - GET api.example.com/orders/456 → expect backend_pool_2

  test_2_longest_prefix_match:
    config:
      - host: "api.example.com", prefix: "/v1" → backend_v1
      - host: "api.example.com", prefix: "/v1/users" → backend_v1_users
    requests:
      - GET /v1/users/profile → expect backend_v1_users (longest match)
      - GET /v1/orders → expect backend_v1 (fallback)

  test_3_backward_compatibility:
    config:
      - host: "legacy.example.com", prefix: "" → backend_legacy
    requests:
      - GET legacy.example.com/any/path → expect backend_legacy
  ```

  ### 4.2 Performance Benchmarks

  #### Measure QPS impact
  ```bash
  wrk -t 4 -c 100 -d 30s https://api.example.com/v1/users
  ```
  
  #### Compare: hostname-only vs path-based with cache

  ### 4.3 Documentation Updates

  - REST API documentation with path_prefix examples
  - Migration guide for existing deployments
  - Performance tuning guide (cache size configuration)

  ---
  # 🎯 Success Criteria

  ## ✅ Functional Requirements:
  - Multiple path prefixes on same hostname route correctly
  - Longest prefix match works (e.g., /v1/users beats /v1)
  - Backward compatibility: hostname-only configs work unchanged

  ## ✅ Performance Requirements:
  - Cached lookup overhead: <5% vs hostname-only
  - Uncached LPM overhead: <20% vs hostname-only
  - Cache hit rate: >90% in steady state

  ## ✅ Quality Requirements:
  - All integration tests pass
  - No memory leaks (Valgrind clean)
  - Thread-safe cache operations
  - Comprehensive error handling

  ---
  # 📊 Estimated Impact

  | Metric                   | Before        | After       | Notes                 |
  |--------------------------|---------------|-------------|-----------------------|
  | Routing Granularity      | Hostname-only | Host + Path | L7 feature parity     |
  | QPS (cached)             | 100K          | 95K         | ~5% overhead          |
  | QPS (uncached)           | 100K          | 80K         | ~20% overhead (rare)  |
  | Memory per rule          | 1KB           | 1.3KB       | +path_prefix field    |
  | Configuration complexity | Low           | Medium      | New path_prefix field |

  This plan provides full L7 path-based routing while maintaining backward compatibility and performance
  characteristics suitable for production deployment.