# Host + Path Prefix Routing - Practical Implementation Design

**Aligned with Current Codebase (2025-11-29)**

## Executive Summary

This document provides a practical implementation guide for HOST_NAME + URL_PREFIX based load balancing in LoxiLB sockproxy, based on analysis of the current codebase (`sockproxy.c`, `sockproxy_h2.c`, `sockproxy_ktls.c`).

**Current Limitation**: Endpoint lookup uses only hostname as the key:
- ❌ `api.example.com/users` → Same backend pool
- ❌ `api.example.com/orders` → Same backend pool
- ❌ `api.example.com/products` → Same backend pool

**Target Capability**: Route based on hostname + URL path prefix:
- ✅ `api.example.com/users` → User Service Backend
- ✅ `api.example.com/orders` → Order Service Backend
- ✅ `api.example.com/products` → Product Service Backend

---

## Code Flow Analysis

### HTTP/1.1 Request Processing (sockproxy.c)

**Current Flow**:
```c
1. Client sends HTTP → pfe->rcvbuf
2. llhttp_execute(&pfe->parser, pfe->rcvbuf, pfe->rcv_off)  // Line ~4520
3. Callbacks fired:
   - handle_url(parser, "/v1/users", 9)           // Line 3791 (DEBUG ONLY)
   - handle_header_name(parser, "Host", 4)        // Line 3709
   - handle_header_val(parser, "api.example.com", 15)  // Line 3742 → pfe->host_url
   - handle_on_message_complete()                 // Line 3691 → pfe->http_pok = 1
4. setup_proxy_path(&key, &rkey, pfe, pfe->host_url)  // Line 4561
5. proxy_setup_ep__(xip, xport, protocol, host_url, conv_id, prefix_hash, ...)  // Line 1106
6. HASH_FIND_STR(ent->val.ephash, host_only, tepval)  // Line 1140 - HOSTNAME ONLY
```

**Key Finding**:
- ✅ `handle_url()` callback exists (line 3791) but is **DEBUG-ONLY** (#ifdef HAVE_PROXY_EXTRA_DEBUG)
- ✅ URL path is already extracted by llhttp but **NOT STORED** in production
- ✅ Pattern established: Host header stored in `pfe->host_url` (line 3776)

### HTTP/2 Request Processing (sockproxy_h2.c)

**Current Flow**:
```c
1. nghttp2_session_mem_recv() parses HTTP/2 stream
2. proxy_h2_on_header_callback() stores (line 294):
   - stream->method (":method")      // Line 329
   - stream->path (":path")           // Line 331 - ALREADY EXTRACTED ✅
   - stream->authority (":authority") // Line 333
3. proxy_h2_forward_to_backend(pfe, stream)  // Line 1529
4. strip_port_from_hostname(stream->authority, lookup_host, ...)  // Line 1550
5. HASH_FIND_STR(ent->val.ephash, lookup_host, tepval)  // Line 1552 - HOSTNAME ONLY
```

**Key Finding**:
- ✅ HTTP/2 path already available in `stream->path` (no extraction needed)
- ❌ Path not used for endpoint lookup (hostname-only)

---

## Implementation Plan

### Phase 1: Data Structure Extensions

#### File: `loxilb-ebpf/common/sockproxy.h`

**1.1 Add request path storage to `proxy_fd_ent_t`** (around line 287):
```c
typedef struct proxy_fd_ent {
  // ... existing fields ...
  char host_url[256];            // Existing: Host header value
  char request_path[256];        // NEW: Request path ("/v1/users")
  int http_path_ok;              // NEW: Path extraction flag
  // ... rest of fields ...
} proxy_fd_ent_t;
```

**1.2 Extend `proxy_arg_t` for configuration** (around line 164):
```c
typedef struct proxy_arg {
  char host_url[256];            // Existing: "api.example.com"
  char path_prefix[256];         // NEW: "/v1/users" (optional)
  uint8_t path_match_mode;       // NEW: 0=disabled, 1=prefix, 2=exact
  // ... existing fields ...
} proxy_arg_t;
```

**Rationale**: Follows existing pattern (`host_url`, `http_hvok` flags)

---

### Phase 2: HTTP/1.1 Path Extraction

#### File: `loxilb-ebpf/common/sockproxy.c`

**2.1 Enable `handle_url()` in production** (line 3791-3799):

**Current (DEBUG-ONLY)**:
```c
#ifdef HAVE_PROXY_EXTRA_DEBUG
int
handle_url(llhttp_t *parser, const char *at, size_t length)
{
  char str[256];
  strncpy(str, at, length);
  str[length] = '\0';
  log_debug("url val rcvd %s!\n", str);
  return 0;
}
#endif
```

**Updated (PRODUCTION)**:
```c
int
handle_url(llhttp_t *parser, const char *at, size_t length)
{
  llhttp_settings_t *settings = parser->settings;
  proxy_fd_ent_t *pfe;

  pfe = settings->uarg;
  assert(pfe);

  // Store request path (pattern matches handle_header_val for Host)
  if (length < sizeof(pfe->request_path)) {
    strncpy(pfe->request_path, at, length);
    pfe->request_path[length] = '\0';
    pfe->http_path_ok = 1;  // Mark that we have the path

#ifdef HAVE_PROXY_EXTRA_DEBUG
    log_debug("Request path: %s\n", pfe->request_path);
#endif
  }

  return 0;
}
```

**2.2 Register callback unconditionally** (line 4368):

**Current**:
```c
#ifdef HAVE_PROXY_EXTRA_DEBUG
  npfe1->settings.on_url = handle_url;
#endif
```

**Updated**:
```c
  npfe1->settings.on_url = handle_url;  // Always register for path routing
```

**2.3 Update function signature of `proxy_setup_ep__()`** (line 1106):
```c
static int
proxy_setup_ep__(uint32_t xip, uint16_t xport, uint8_t protocol,
                 const char *host_str,
                 const char *request_path,  // NEW PARAMETER
                 const char *conv_id,
                 uint64_t prefix_hash,
                 proxy_ep_sel_t *ep_sel,
                 proxy_epval_t **epv, int *seltype, uint32_t *rid,
                 void *ssl_ctx, void **ssl, uint32_t client_ip)
```

**2.4 Update call sites** (line 4561, 4626, 4396):
```c
// Line 4561 example:
if (setup_proxy_path(&key, &rkey, pfe, phurl)) {
  goto restart;
}

// Updated to pass path:
const char *ppath = pfe->http_path_ok ? pfe->request_path : "/";
if (setup_proxy_path(&key, &rkey, pfe, phurl, ppath)) {
  goto restart;
}
```

**2.5 Update `setup_proxy_path()` signature** (line 3508):
```c
static int
setup_proxy_path(smap_key_t *key, smap_key_t *rkey, proxy_fd_ent_t *pfe,
                 const char *flt_url, const char *request_path)  // NEW
{
  // ... existing code ...
  if (proxy_setup_ep__(key->sip, key->sport >> 16, (uint8_t)(protocol),
                       flt_url,
                       request_path,  // NEW: Pass path to endpoint selector
                       pfe->has_conv_id ? pfe->conversation_id : NULL,
                       pfe->prefix_key.hash,
                       &ep_sel, &tepval, &seltype, &rid, ent->val.ssl_epctx, &ssl, key->dip)) {
    // ...
  }
}
```

---

### Phase 3: Longest Prefix Match (LPM) Implementation

#### File: `loxilb-ebpf/common/sockproxy.c`

**3.1 Create composite key builder** (new function, insert before `proxy_setup_ep__()`):

```c
/**
 * Build ephash lookup key from hostname and optional path prefix
 *
 * Format: "api.example.com|/v1/users" (with path)
 *         "api.example.com" (without path, backward compatible)
 *
 * @param key_buf Output buffer for composite key
 * @param buf_size Size of key_buf
 * @param host Hostname (e.g., "api.example.com")
 * @param path_prefix Path prefix (e.g., "/v1/users") or NULL/empty for hostname-only
 */
static void
build_ephash_key(char *key_buf, size_t buf_size,
                 const char *host, const char *path_prefix)
{
  if (path_prefix && path_prefix[0] != '\0') {
    // Composite key: "host|path"
    snprintf(key_buf, buf_size, "%s|%s", host, path_prefix);
  } else {
    // Backward compatibility: hostname-only
    snprintf(key_buf, buf_size, "%s", host);
  }
}
```

**3.2 Implement LPM endpoint finder** (new function):

```c
/**
 * Find endpoint using Longest Prefix Match (LPM)
 *
 * Example: Request "/v1/users/profile/settings" matches:
 *   1. Try "host|/v1/users/profile/settings" (exact, no match)
 *   2. Try "host|/v1/users/profile" (no match)
 *   3. Try "host|/v1/users" ✅ (longest match found)
 *   4. Would try "host|/v1" if step 3 failed
 *   5. Would try "host|/" if all prefix matches failed
 *   6. Fallback to "host" (hostname-only, backward compat)
 *
 * @param ent Proxy map entry containing ephash table
 * @param host Hostname without port (e.g., "api.example.com")
 * @param request_path Full request path (e.g., "/v1/users/profile/settings")
 * @return Endpoint value or NULL if not found
 */
static proxy_epval_t*
find_endpoint_lpm(proxy_map_ent_t *ent, const char *host, const char *request_path)
{
  proxy_epval_t *best_match = NULL;
  proxy_epval_t *tepval = NULL;
  char search_key[512];
  char path_copy[256];
  int best_match_len = -1;

  if (!ent || !host) {
    return NULL;
  }

  // Default to root path if not provided
  const char *path = (request_path && request_path[0] != '\0') ? request_path : "/";

  // Copy path for progressive shortening
  strncpy(path_copy, path, sizeof(path_copy) - 1);
  path_copy[sizeof(path_copy) - 1] = '\0';

  // Progressive prefix matching: "/v1/users/profile" → "/v1/users" → "/v1" → "/"
  while (strlen(path_copy) > 0) {
    // Build search key: "host|path"
    build_ephash_key(search_key, sizeof(search_key), host, path_copy);

    // Try to find this prefix
    HASH_FIND_STR(ent->val.ephash, search_key, tepval);

    if (tepval && (int)strlen(path_copy) > best_match_len) {
      best_match = tepval;
      best_match_len = strlen(path_copy);

#ifdef HAVE_PROXY_EXTRA_DEBUG
      log_debug("LPM match: %s (len=%d)\n", search_key, best_match_len);
#endif
    }

    // Shorten path by removing last segment
    // "/v1/users/profile" → "/v1/users"
    char *last_slash = strrchr(path_copy, '/');
    if (last_slash == path_copy) {
      // Reached root "/" - try it explicitly
      if (strcmp(path_copy, "/") == 0) {
        build_ephash_key(search_key, sizeof(search_key), host, "/");
        HASH_FIND_STR(ent->val.ephash, search_key, tepval);
        if (tepval) {
          best_match = tepval;
          best_match_len = 1;
        }
      }
      break;  // Done with path matching
    } else if (last_slash) {
      *last_slash = '\0';  // Truncate at last slash
    } else {
      break;  // No more slashes
    }
  }

  // Fallback: Try hostname-only (backward compatibility)
  if (!best_match) {
    build_ephash_key(search_key, sizeof(search_key), host, "");
    HASH_FIND_STR(ent->val.ephash, search_key, tepval);
    if (tepval) {
      best_match = tepval;
#ifdef HAVE_PROXY_EXTRA_DEBUG
      log_debug("LPM fallback: hostname-only match '%s'\n", search_key);
#endif
    }
  }

  return best_match;
}
```

**3.3 Update `proxy_setup_ep__()` to use LPM** (line 1126-1143):

**Current (hostname-only)**:
```c
while (node) {
  if (cmp_proxy_ent(&node->key, &ent)) {
    if (node->val.proxy_mode == PROXY_MODE_DFL) {
      if (host_str == NULL) {
        tepval = node->val.ephash;
      } else {
        char host_only[256];
        strip_port_from_hostname(host_str, host_only, sizeof(host_only));

        HASH_FIND_STR(node->val.ephash, host_only, tepval);  // HOSTNAME ONLY
      }

      if (tepval == NULL) break;
      // ... endpoint selection logic ...
    }
  }
  node = node->next;
}
```

**Updated (LPM with backward compatibility)**:
```c
while (node) {
  if (cmp_proxy_ent(&node->key, &ent)) {
    if (node->val.proxy_mode == PROXY_MODE_DFL) {
      if (host_str == NULL) {
        tepval = node->val.ephash;
      } else {
        // Strip port from hostname (e.g., "example.com:9090" → "example.com")
        char host_only[256];
        strip_port_from_hostname(host_str, host_only, sizeof(host_only));

        // Use LPM instead of simple hostname lookup
        tepval = find_endpoint_lpm(node, host_only, request_path);

        if (tepval) {
          log_debug("Endpoint selected for %s%s\n", host_only,
                    request_path ? request_path : "/");
        }
      }

      if (tepval == NULL) break;
      // ... rest of endpoint selection logic unchanged ...
    }
  }
  node = node->next;
}
```

---

### Phase 4: HTTP/2 Integration

#### File: `loxilb-ebpf/common/sockproxy_h2.c`

**4.1 Update `proxy_h2_forward_to_backend()`** (line 1544-1566):

**Current (hostname-only)**:
```c
// Line 1543-1552: HTTP/2 hostname-only lookup
const char *lookup_host_raw = stream->authority[0] ? stream->authority : "";
char lookup_host[256];
strip_port_from_hostname(lookup_host_raw, lookup_host, sizeof(lookup_host));

HASH_FIND_STR(ent->val.ephash, lookup_host, tepval);  // HOSTNAME ONLY
if (!tepval) {
  log_error("[HTTP/2] No endpoint configuration found for host: %s", lookup_host);
  return -1;
}
```

**Updated (LPM with path)**:
```c
// Extract hostname (strip port)
const char *lookup_host_raw = stream->authority[0] ? stream->authority : "";
char lookup_host[256];
strip_port_from_hostname(lookup_host_raw, lookup_host, sizeof(lookup_host));

// Extract path (already available in stream->path, line 331)
const char *request_path = stream->path[0] ? stream->path : "/";

// Use LPM for endpoint selection (same as HTTP/1.1)
tepval = find_endpoint_lpm(ent, lookup_host, request_path);

if (!tepval) {
  log_error("[HTTP/2] No endpoint found for host=%s path=%s",
            lookup_host, request_path);

  // Send RST_STREAM to client - no backends available
  if (pfe && pfe->h2_session && pfe->h2_session->session) {
    nghttp2_submit_rst_stream(pfe->h2_session->session, NGHTTP2_FLAG_NONE,
                              stream->stream_id, NGHTTP2_REFUSED_STREAM);
    nghttp2_session_send(pfe->h2_session->session);
  }

  return -1;
}

log_debug("[HTTP/2] stream %d: Selected endpoint for %s%s\n",
          stream->stream_id, lookup_host, request_path);
```

**Note**: `find_endpoint_lpm()` is defined in `sockproxy.c`, needs to be made accessible:

**In sockproxy.h** (add around line 450):
```c
// Path-based routing helper (implemented in sockproxy.c)
proxy_epval_t* find_endpoint_lpm(proxy_map_ent_t *ent,
                                  const char *host,
                                  const char *request_path);
```

**In sockproxy.c** (remove `static` from line 3.2 implementation):
```c
// Change from:
static proxy_epval_t*
find_endpoint_lpm(...)

// To:
proxy_epval_t*
find_endpoint_lpm(...)
```

---

### Phase 5: Configuration Storage

#### File: `loxilb-ebpf/common/sockproxy.c`

**5.1 Update `proxy_add_entry()` to store composite keys** (around line 1980-2100):

**Current ephash insertion**:
```c
// Simplified example of current pattern
HASH_ADD_STR(ent->val.ephash, host_url, tepval);  // hostname-only key
```

**Updated with composite key**:
```c
// Build composite key based on path_prefix configuration
char ephash_key[512];
build_ephash_key(ephash_key, sizeof(ephash_key),
                 arg->host_url,           // "api.example.com"
                 arg->path_prefix);       // "/v1/users" or "" for backward compat

// Store composite key in tepval for hash table
strncpy(tepval->ephash_key, ephash_key, sizeof(tepval->ephash_key) - 1);
tepval->ephash_key[sizeof(tepval->ephash_key) - 1] = '\0';

// Use stored key for hash table insertion
HASH_ADD_KEYPTR(hh, ent->val.ephash,
                tepval->ephash_key, strlen(tepval->ephash_key),
                tepval);

log_info("sockproxy: Added endpoint with key '%s'\n", ephash_key);
```

**Required struct change in sockproxy.h** (`proxy_epval` struct):
```c
typedef struct proxy_epval {
  // ... existing fields ...
  char ephash_key[512];  // NEW: Stored composite key for hash table
  UT_hash_handle hh;     // Existing: uthash handle
} proxy_epval_t;
```

---

### Phase 6: REST API Integration

#### File: `api/restapi/handler/loadbalancer.go`

**6.1 Extend LoadBalancerService struct**:
```go
type LoadBalancerService struct {
    ExternalIP   string `json:"externalIP"`
    Port         uint16 `json:"port"`
    Protocol     string `json:"protocol"`
    HostURL      string `json:"hostUrl"`      // Existing
    PathPrefix   string `json:"pathPrefix"`   // NEW
    PathMatchMode string `json:"pathMatchMode"` // NEW: "disabled", "prefix", "exact"
    // ... rest of fields
}
```

**6.2 Example REST API request**:
```json
{
  "serviceArguments": {
    "externalIP": "10.10.10.1",
    "port": 443,
    "protocol": "https",
    "hostUrl": "api.example.com",
    "pathPrefix": "/v1/users",
    "pathMatchMode": "prefix"
  },
  "endpoints": [
    {
      "endpointIP": "192.168.1.10",
      "targetPort": 8080,
      "weight": 1
    }
  ]
}
```

**6.3 Pass to C layer** (pseudo-code, actual implementation in Go):
```go
func (h *LoadBalancerHandler) CreateLoadBalancer(ctx context.Context, req LoadBalancerRequest) {
    // ... existing validation ...

    proxyArg := &ProxyArg{
        HostURL:       req.ServiceArguments.HostURL,
        PathPrefix:    req.ServiceArguments.PathPrefix,    // NEW
        PathMatchMode: parsePathMatchMode(req.ServiceArguments.PathMatchMode), // NEW
        // ... rest of fields
    }

    // Call C API via CGO
    ret := C.proxy_add_entry(&cEnt, proxyArg)
    // ...
}
```

---

## Testing Strategy

### Unit Tests

**Test File**: `loxilb-ebpf/common/test_sockproxy_path_routing.c`

```c
void test_build_ephash_key() {
    char key[512];

    // Test composite key
    build_ephash_key(key, sizeof(key), "api.example.com", "/v1/users");
    assert(strcmp(key, "api.example.com|/v1/users") == 0);

    // Test backward compatibility (no path)
    build_ephash_key(key, sizeof(key), "api.example.com", "");
    assert(strcmp(key, "api.example.com") == 0);

    // Test NULL path
    build_ephash_key(key, sizeof(key), "api.example.com", NULL);
    assert(strcmp(key, "api.example.com") == 0);
}

void test_find_endpoint_lpm() {
    // Setup: Create test ephash with multiple prefixes
    proxy_map_ent_t *ent = create_test_map_entry();
    add_endpoint(ent, "api.example.com|/v1/users", backend_users);
    add_endpoint(ent, "api.example.com|/v1", backend_v1);
    add_endpoint(ent, "api.example.com", backend_default);

    // Test longest match
    proxy_epval_t *result = find_endpoint_lpm(ent, "api.example.com", "/v1/users/profile");
    assert(result == backend_users);  // Matches "/v1/users"

    // Test shorter match
    result = find_endpoint_lpm(ent, "api.example.com", "/v1/orders");
    assert(result == backend_v1);  // Matches "/v1"

    // Test fallback to hostname-only
    result = find_endpoint_lpm(ent, "api.example.com", "/v2/new");
    assert(result == backend_default);  // Matches hostname only

    cleanup_test_map_entry(ent);
}
```

### Integration Tests

**Test Scenarios** (cicd/l7-path-routing/):

#### Scenario 1: Basic Path Routing
```yaml
config:
  - service: 10.10.10.1:443 (https)
    rules:
      - host: "api.example.com", prefix: "/users" → backend_pool_users
      - host: "api.example.com", prefix: "/orders" → backend_pool_orders
      - host: "api.example.com", prefix: "/products" → backend_pool_products

tests:
  - GET https://api.example.com/users/123 → expect backend_pool_users
  - GET https://api.example.com/orders/456 → expect backend_pool_orders
  - GET https://api.example.com/products/789 → expect backend_pool_products
```

#### Scenario 2: Longest Prefix Match
```yaml
config:
  - service: 10.10.10.1:443 (https)
    rules:
      - host: "api.example.com", prefix: "/v1" → backend_v1
      - host: "api.example.com", prefix: "/v1/users" → backend_v1_users
      - host: "api.example.com", prefix: "/v2" → backend_v2

tests:
  - GET /v1/users/profile → expect backend_v1_users (longest match)
  - GET /v1/orders → expect backend_v1 (shorter match)
  - GET /v2/users → expect backend_v2 (different prefix)
```

#### Scenario 3: Backward Compatibility
```yaml
config:
  - service: 10.10.10.1:443 (https)
    rules:
      - host: "legacy.example.com", prefix: "" → backend_legacy (hostname-only)
      - host: "api.example.com", prefix: "/v1" → backend_v1

tests:
  - GET legacy.example.com/any/path → expect backend_legacy (no path matching)
  - GET api.example.com/v1/test → expect backend_v1 (path matching enabled)
```

#### Scenario 4: HTTP/2 Path Routing
```yaml
config:
  - service: 10.10.10.1:443 (https, h2)
    rules:
      - host: "api.example.com", prefix: "/grpc" → backend_grpc
      - host: "api.example.com", prefix: "/rest" → backend_rest

tests:
  - HTTP/2 POST :authority=api.example.com :path=/grpc/service/method → backend_grpc
  - HTTP/2 GET :authority=api.example.com :path=/rest/users → backend_rest
```

---

## Performance Considerations

### Lookup Performance

**Complexity Analysis**:
- **Hostname-only lookup**: O(1) hash lookup
- **LPM with cache**: O(1) hash lookup (cached paths)
- **LPM cold miss**: O(d) where d = path depth (e.g., d=3 for `/v1/users/profile`)

**Worst Case Example**:
```
Request: /a/b/c/d/e/f  (depth = 6)
Lookups: host|/a/b/c/d/e/f → host|/a/b/c/d/e → host|/a/b/c/d → host|/a/b/c → host|/a/b → host|/a → host|/ → host
Total: 8 hash lookups maximum
```

**Optimization: Path Cache** (Optional Enhancement for Phase 7):

```c
typedef struct path_cache_entry {
  char full_path[256];        // "/v1/users/profile"
  proxy_epval_t *tepval;      // Cached result
  time_t last_access;         // LRU eviction
  UT_hash_handle hh;
} path_cache_entry_t;

// Add to proxy_epval_t:
path_cache_entry_t *path_cache;
pthread_rwlock_t cache_lock;
```

**Expected Performance Impact**:
- **Cached lookups**: ~5% overhead vs hostname-only (O(1) → O(1) with cache check)
- **Cold lookups**: ~20-30% overhead (O(1) → O(d) with d=2-4 typical)
- **Cache hit rate**: >90% in steady state for typical workloads

---

## Migration Path

### Backward Compatibility

**Guaranteed Compatibility**:
1. **Existing configs work unchanged**: Empty `path_prefix` → hostname-only matching (fallback logic)
2. **No schema changes required**: New fields optional in REST API
3. **Gradual adoption**: Enable path routing per-service basis

**Migration Example**:
```json
// Step 1: Existing config (works unchanged)
{
  "hostUrl": "api.example.com",
  "pathPrefix": "",  // or omit entirely
  "endpoints": [...]
}

// Step 2: Add path routing incrementally
{
  "hostUrl": "api.example.com",
  "pathPrefix": "/v1/users",
  "pathMatchMode": "prefix",
  "endpoints": [...]
}
```

---

## Summary of Changes

### Modified Files

| File | Changes | Lines Changed (Est.) |
|------|---------|----------------------|
| `sockproxy.h` | Add fields to structs | ~10 lines |
| `sockproxy.c` | Path extraction, LPM logic, ephash key | ~200 lines |
| `sockproxy_h2.c` | HTTP/2 LPM integration | ~30 lines |
| `loadbalancer.go` | REST API extension | ~50 lines |
| **Total** | | **~290 lines** |

### New Functions

| Function | File | Purpose |
|----------|------|---------|
| `build_ephash_key()` | sockproxy.c | Composite key builder |
| `find_endpoint_lpm()` | sockproxy.c | Longest prefix match |
| Updated `handle_url()` | sockproxy.c | Production path extraction |

### Modified Functions

| Function | File | Change |
|----------|------|--------|
| `proxy_setup_ep__()` | sockproxy.c | Add request_path parameter, use LPM |
| `setup_proxy_path()` | sockproxy.c | Pass request_path |
| `proxy_add_entry()` | sockproxy.c | Store composite keys |
| `proxy_h2_forward_to_backend()` | sockproxy_h2.c | Use LPM instead of hostname |

---

## Implementation Checklist

### Phase 1: Foundation (Week 1)
- [ ] Add `request_path`, `http_path_ok` to `proxy_fd_ent_t` (sockproxy.h)
- [ ] Add `path_prefix`, `path_match_mode` to `proxy_arg_t` (sockproxy.h)
- [ ] Add `ephash_key[512]` to `proxy_epval` (sockproxy.h)
- [ ] Implement `build_ephash_key()` helper (sockproxy.c)
- [ ] Write unit tests for `build_ephash_key()`

### Phase 2: HTTP/1.1 Integration (Week 1-2)
- [ ] Enable `handle_url()` callback in production (sockproxy.c)
- [ ] Store path in `pfe->request_path` (sockproxy.c)
- [ ] Update `proxy_setup_ep__()` signature (sockproxy.c)
- [ ] Update `setup_proxy_path()` signature (sockproxy.c)
- [ ] Update all call sites (3 locations in sockproxy.c)

### Phase 3: LPM Implementation (Week 2)
- [ ] Implement `find_endpoint_lpm()` (sockproxy.c)
- [ ] Update `proxy_setup_ep__()` to use LPM (sockproxy.c)
- [ ] Write unit tests for `find_endpoint_lpm()`
- [ ] Export function to sockproxy.h

### Phase 4: HTTP/2 Integration (Week 2)
- [ ] Update `proxy_h2_forward_to_backend()` to use LPM (sockproxy_h2.c)
- [ ] Test HTTP/2 path routing with nghttp2

### Phase 5: Configuration (Week 3)
- [ ] Update `proxy_add_entry()` for composite keys (sockproxy.c)
- [ ] Update REST API structs (loadbalancer.go)
- [ ] Add path_prefix/path_match_mode to Go handlers

### Phase 6: Testing (Week 3-4)
- [ ] Write unit tests (test_sockproxy_path_routing.c)
- [ ] Create integration test scenarios (cicd/l7-path-routing/)
- [ ] Test backward compatibility
- [ ] Performance benchmarking
- [ ] Load testing with wrk/ab

### Phase 7: Documentation & Cleanup (Week 4)
- [ ] Update REST API documentation
- [ ] Write migration guide
- [ ] Performance tuning guide
- [ ] Code review and cleanup

---

## Risk Assessment

### Low Risk
- ✅ Backward compatibility preserved (fallback to hostname-only)
- ✅ Existing behavior unchanged (empty path_prefix)
- ✅ Incremental deployment possible

### Medium Risk
- ⚠️ Performance impact of LPM cold lookups (~20-30% overhead)
  - **Mitigation**: Path caching (optional Phase 7 enhancement)
- ⚠️ Memory overhead of ephash_key storage (~500 bytes per endpoint)
  - **Mitigation**: Acceptable for modern servers (<1MB per 1000 endpoints)

### High Risk
- 🔴 **NONE IDENTIFIED** - Design follows existing patterns, no breaking changes

---

## References

### Code Locations (loxilb-enterprise)

- **HTTP/1.1 parsing**: `sockproxy.c:3691-3799` (llhttp callbacks)
- **HTTP/2 parsing**: `sockproxy_h2.c:294-393` (nghttp2 header callback)
- **Endpoint lookup**: `sockproxy.c:1126-1270` (proxy_setup_ep__)
- **Hash table**: `sockproxy.h:340-350` (proxy_epval_t with UT_hash_handle)
- **REST API**: `api/restapi/handler/loadbalancer.go`

### External Documentation

- llhttp: https://github.com/nodejs/llhttp
- nghttp2: https://nghttp2.org/documentation/
- uthash: https://troydhanson.github.io/uthash/

---

## Conclusion

This implementation design provides a **practical, backward-compatible** approach to host+path prefix routing in LoxiLB sockproxy.

**Key Advantages**:
1. ✅ **Minimal invasiveness**: ~290 lines changed across 4 files
2. ✅ **Zero breaking changes**: Existing configs work unchanged
3. ✅ **Protocol-agnostic**: Works for both HTTP/1.1 and HTTP/2
4. ✅ **Performance-conscious**: LPM with optional caching for optimization
5. ✅ **Production-ready**: Follows existing code patterns and conventions

**Next Steps**:
1. Review and approve implementation design
2. Begin Phase 1 (Foundation) implementation
3. Incremental development with continuous testing
4. Performance validation and optimization
