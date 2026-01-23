# sockproxy.c Refactoring Plan

## Executive Summary

**Current State**: sockproxy.c is a 5,858-line monolithic file that handles HTTPS/HTTP proxy with advanced features (SSL/TLS, HTTP/2, load balancing, health checks, circuit breakers). The code has accumulated significant technical debt that makes debugging, testing, and feature additions increasingly difficult.

**Critical Issues**:
- 680-line "God function" (proxy_notifier) handling all event types
- 287-line cache drain function with 40+ SSL error branches
- 200+ lines of duplicated SSL error handling code
- God object data structures (proxy_fd_ent_t with 50+ fields)
- Zero unit test coverage for critical paths
- High cyclomatic complexity making production debugging difficult

**Recommendation**: Phased refactoring over 4-6 weeks with continuous testing and validation.

---

## Current Architecture Analysis

### File Statistics
```
Total Lines:        5,858
Functions:          ~80
Longest Function:   680 lines (proxy_notifier)
Largest Struct:     50+ fields (proxy_fd_ent_t)
Code Duplication:   ~30% (estimated)
Test Coverage:      0% unit tests (integration only)
```

### Major Function Groups

| Group | Lines | Functions | Complexity |
|-------|-------|-----------|------------|
| **Event Loop** | 680 | 1 (proxy_notifier) | CRITICAL |
| **Cache Management** | 500 | 5 | HIGH |
| **SSL/TLS** | 800 | 12 | HIGH |
| **HTTP Parsing** | 300 | 6 | MEDIUM |
| **Load Balancing** | 400 | 8 | MEDIUM |
| **Health Checks** | 300 | 6 | MEDIUM |
| **Connection Setup** | 250 | 3 | MEDIUM |

---

## Refactoring Strategy

### Phase 1: Foundation & Safety (Week 1-2)
**Goal**: Establish testing infrastructure and extract core utilities

**Priority**: CRITICAL
**Risk**: LOW

#### 1.1 Create Unit Test Framework
```c
// tests/test_sockproxy_cache.c
// tests/test_sockproxy_ssl.c
// tests/test_sockproxy_lb.c
```

**Deliverables**:
- CMake test target: `make test-unit`
- Mock SSL I/O, epoll events
- Test harness for cache operations
- Coverage target: 60% of critical paths

**Success Criteria**:
- All current bugs have regression tests
- Can run tests in <5 seconds
- CI/CD integration complete

#### 1.2 Extract Common Utilities (New File: `sockproxy_utils.c`)
```c
// Event registration helpers
void register_for_read(int fd, void *priv);
void register_for_write(int fd, void *priv);
void register_for_rw(int fd, void *priv);
void unregister_events(int fd);

// Hash table wrappers
proxy_map_ent_t *find_endpoint_by_key(char *key);
int add_endpoint_to_hash(proxy_map_ent_t *ent);
void remove_endpoint_from_hash(proxy_map_ent_t *ent);

// Backpressure helpers
bool should_pause_read(proxy_fd_ent_t *ent);
void apply_backpressure(proxy_fd_ent_t *ent);
void release_backpressure(proxy_fd_ent_t *ent);
```

**Impact**:
- Eliminates 31 notify_add_ent() duplications
- Centralizes backpressure logic (31 occurrences)
- Reduces main file by ~200 lines

**Risk**: LOW (pure extraction, no logic changes)

---

### Phase 2: Split God Function (Week 2-3)
**Goal**: Break down 680-line proxy_notifier into manageable pieces

**Priority**: CRITICAL
**Risk**: HIGH (main event loop)

#### 2.1 Extract Event Handlers (New File: `sockproxy_events.c`)

**Before** (680 lines in proxy_notifier):
```c
static int proxy_notifier(void *ns, int fd, int type, void *priv) {
  // Lines 5133-5813: Everything!
  if (type & NOTI_TYPE_IN) {
    if (pfe->stype == PROXY_SOCK_LISTEN) {
      // Accept logic (80 lines)
    } else if (pfe->stype == PROXY_SOCK_CONNECTING) {
      // SSL handshake (120 lines)
    } else if (pfe->stype == PROXY_SOCK_ACTIVE) {
      // Read data (200 lines)
    }
  }
  if (type & NOTI_TYPE_OUT) {
    // Write data (150 lines)
  }
  if (type & NOTI_TYPE_HUP) {
    // Close connection (100 lines)
  }
  // + Error handling, stats, logging...
}
```

**After** (5 focused functions):
```c
// sockproxy_events.c

// EPOLLIN handler for listening socket
static int handle_new_connection(proxy_fd_ent_t *listen_ent) {
  // ~80 lines: accept(), SSL_new(), setup client state
}

// EPOLLIN handler for connecting socket (SSL handshake)
static int handle_ssl_handshake(proxy_fd_ent_t *pfe) {
  // ~120 lines: SSL_connect()/SSL_accept(), ALPN negotiation
}

// EPOLLIN handler for active connection (data receive)
static int handle_data_receive(proxy_fd_ent_t *pfe) {
  // ~200 lines: SSL_read(), HTTP parsing, forwarding
}

// EPOLLOUT handler (data transmit)
static int handle_data_transmit(proxy_fd_ent_t *pfe) {
  // ~150 lines: Cache drain, direct send
}

// EPOLLHUP handler (connection close)
static int handle_connection_close(proxy_fd_ent_t *pfe) {
  // ~100 lines: Graceful shutdown, cleanup
}

// Main dispatcher (remains in sockproxy.c)
static int proxy_notifier(void *ns, int fd, int type, void *priv) {
  proxy_fd_ent_t *pfe = (proxy_fd_ent_t *)priv;

  if (type & NOTI_TYPE_IN) {
    if (pfe->stype == PROXY_SOCK_LISTEN)
      return handle_new_connection(pfe);
    else if (pfe->stype == PROXY_SOCK_CONNECTING)
      return handle_ssl_handshake(pfe);
    else if (pfe->stype == PROXY_SOCK_ACTIVE)
      return handle_data_receive(pfe);
  }

  if (type & NOTI_TYPE_OUT)
    return handle_data_transmit(pfe);

  if (type & NOTI_TYPE_HUP)
    return handle_connection_close(pfe);

  return 0;
}
```

**Impact**:
- Reduces main function from 680 → 50 lines
- Each handler <200 lines, single responsibility
- Easier debugging: clear stack traces

**Migration Strategy**:
1. Extract handlers one at a time
2. Run full test suite after each extraction
3. Keep both versions temporarily with feature flag
4. Compare behavior in staging for 48 hours

**Risk Mitigation**:
- Comprehensive logging during transition
- A/B testing in staging (50% old / 50% new)
- Rollback plan: revert git commits
- Load test before production deployment

---

### Phase 3: SSL Error Handling (Week 3)
**Goal**: Eliminate 200+ lines of duplicated SSL error code

**Priority**: HIGH
**Risk**: LOW (well-defined interface)

#### 3.1 Centralize SSL Error Handling (New File: `sockproxy_ssl_errors.c`)

**Current Duplication** (22 locations):
```c
switch (SSL_get_error(ssl, n)) {
  case SSL_ERROR_WANT_WRITE:
    // 15-20 lines of cache/event registration
    break;
  case SSL_ERROR_WANT_READ:
    // 15-20 lines of event registration
    break;
  case SSL_ERROR_SYSCALL:
    // 10-15 lines of error logging
    break;
  // ... 8 more cases
}
```

**New Centralized Handler**:
```c
// sockproxy_ssl_errors.h
typedef enum {
  SSL_ACTION_RETRY_WRITE,      // Register EPOLLOUT, cache data
  SSL_ACTION_RETRY_READ,       // Register EPOLLIN (renegotiation)
  SSL_ACTION_CLOSE_GRACEFUL,   // SSL_shutdown(), clean close
  SSL_ACTION_CLOSE_ERROR,      // Log error, force close
  SSL_ACTION_SUCCESS           // Continue normal processing
} ssl_action_t;

typedef struct {
  ssl_action_t action;
  int should_cache;            // Should data be cached?
  int should_register_out;     // Register EPOLLOUT?
  int should_register_in;      // Register EPOLLIN?
  const char *error_msg;       // For logging
} ssl_error_result_t;

// Main handler
ssl_error_result_t handle_ssl_error(
  SSL *ssl,
  int ssl_ret,
  int fd,
  const char *operation  // "read", "write", "accept", "connect"
);

// Usage example:
ssl_error_result_t result = handle_ssl_error(ssl, n, fd, "write");
switch (result.action) {
  case SSL_ACTION_RETRY_WRITE:
    if (result.should_cache)
      proxy_add_xmitcache(ent, data, len);
    proxy_xmit_cache(ent);
    return -1;

  case SSL_ACTION_CLOSE_ERROR:
    log_error("SSL error: %s", result.error_msg);
    return -1;

  case SSL_ACTION_SUCCESS:
    // Continue
    break;
}
```

**Impact**:
- Eliminates ~200 lines of duplication
- Consistent SSL error handling across codebase
- Single place to add logging/metrics
- Easier to add new SSL error cases

**Risk**: LOW (pure extraction with clear interface)

---

### Phase 4: Cache Management Module (Week 4)
**Goal**: Extract cache logic into separate module

**Priority**: HIGH
**Risk**: MEDIUM (critical path, multiple call sites)

#### 4.1 Create Cache Module (New File: `sockproxy_cache.c`)

**Extract Functions**:
```c
// Cache lifecycle
int cache_init(proxy_cache_state_t *state, bool is_chunked);
void cache_destroy(proxy_cache_state_t *state);

// Cache operations
int cache_add(proxy_cache_state_t *state, const void *data, size_t len);
int cache_drain(proxy_cache_state_t *state, int fd, SSL *ssl);
void cache_clear(proxy_cache_state_t *state);

// Backpressure management
bool cache_should_apply_backpressure(proxy_cache_state_t *state);
void cache_apply_backpressure(proxy_cache_state_t *state, proxy_fd_ent_t *source);
void cache_release_backpressure(proxy_cache_state_t *state, proxy_fd_ent_t *source);

// Metrics
size_t cache_get_size(proxy_cache_state_t *state);
uint32_t cache_get_count(proxy_cache_state_t *state);
bool cache_is_empty(proxy_cache_state_t *state);
bool cache_is_draining(proxy_cache_state_t *state);
```

**New Data Structure**:
```c
// sockproxy_cache.h
typedef struct proxy_cache_state {
  // Queue
  proxy_cache_t *head;
  proxy_cache_t *tail;

  // Accounting
  uint32_t count;
  size_t total_size;

  // Thresholds (based on is_chunked)
  size_t high_water;
  size_t low_water;

  // State flags
  bool is_chunked;
  bool backpressure_active;
  bool draining;

  // Statistics
  uint64_t total_added;
  uint64_t total_drained;
  uint64_t backpressure_events;

  // Lock (if needed for thread safety)
  pthread_rwlock_t lock;
} proxy_cache_state_t;
```

**Migration**:
```c
// Before (in proxy_fd_ent_t):
proxy_cache_t *cache_head;
uint32_t cache_count;
size_t cache_total_size;
int cache_backpressure;
int cache_draining;

// After:
proxy_cache_state_t *cache;  // Single pointer

// Usage:
cache_add(ent->cache, data, len);
if (cache_should_apply_backpressure(ent->cache))
  cache_apply_backpressure(ent->cache, source_ent);
```

**Impact**:
- Removes ~500 lines from main file
- Encapsulates cache logic and state
- Easier to add features (e.g., memory pools)
- Testable in isolation

**Risk Mitigation**:
- Extensive unit tests for cache operations
- Gradual migration (one call site at a time)
- Keep old code under #ifdef during transition
- Performance benchmarking before/after

---

### Phase 5: Load Balancing Module (Week 4-5)
**Goal**: Extract LB algorithms and health checks

**Priority**: MEDIUM
**Risk**: LOW (already conceptually separated)

#### 5.1 Create LB Module (New File: `sockproxy_lb.c`)

**Extract Functions**:
```c
// Algorithm selection
int lb_select_endpoint(
  proxy_epval_t *epval,
  lb_algorithm_t algorithm,
  uint64_t session_hash,     // For hash/sticky
  uint64_t prefix_hash,      // For LLM prefix routing
  int gpu_index              // For GPU-aware routing
);

// Health checks
bool lb_is_endpoint_healthy(proxy_epval_t *epval, int ep_idx);
int lb_find_next_healthy(proxy_epval_t *epval, int start_idx);
void lb_mark_endpoint_unhealthy(proxy_epval_t *epval, int ep_idx);
void lb_mark_endpoint_healthy(proxy_epval_t *epval, int ep_idx);

// Circuit breakers
void cb_init(circuit_breaker_t *cb);
bool cb_should_skip(circuit_breaker_t *cb);
void cb_record_success(circuit_breaker_t *cb);
void cb_record_failure(circuit_breaker_t *cb);

// Draining policy
void draining_start(proxy_epval_t *epval, int ep_idx);
bool draining_is_complete(proxy_epval_t *epval, int ep_idx);
void draining_force_close_connections(proxy_epval_t *epval, int ep_idx);

// Consistent hashing (CHWBL)
int chwbl_build_ring(chwbl_ring_t *ring, proxy_epval_t *epval);
int chwbl_lookup(chwbl_ring_t *ring, uint64_t hash);
void chwbl_destroy_ring(chwbl_ring_t *ring);
```

**Algorithm Refactoring**:
```c
// Before: 5 separate functions with duplicated health checks
proxy_select_ep_sticky()
proxy_select_ep()
select_healthy_endpoint()
// + inline algorithm logic

// After: Single dispatcher with strategy pattern
int lb_select_endpoint(proxy_epval_t *epval, lb_algorithm_t algo, ...) {
  // Find all healthy endpoints first (common logic)
  int healthy_eps[MAX_EPS];
  int n_healthy = lb_get_healthy_endpoints(epval, healthy_eps);

  if (n_healthy == 0)
    return -1;  // All endpoints down

  // Dispatch to algorithm
  switch (algo) {
    case LB_ALGO_ROUNDROBIN:
      return lb_algo_roundrobin(epval, healthy_eps, n_healthy);

    case LB_ALGO_HASH:
      return lb_algo_hash(session_hash, healthy_eps, n_healthy);

    case LB_ALGO_STICKY:
      return lb_algo_sticky(epval, session_hash, healthy_eps, n_healthy);

    case LB_ALGO_CHWBL:
      return lb_algo_chwbl(epval, prefix_hash, healthy_eps, n_healthy);

    case LB_ALGO_GPU_AWARE:
      return lb_algo_gpu_aware(epval, gpu_index, healthy_eps, n_healthy);
  }
}
```

**Impact**:
- Removes ~400 lines from main file
- Consolidates health check logic (currently duplicated)
- Easier to add new algorithms
- Testable in isolation with mock endpoints

---

### Phase 6: HTTP Parsing Module (Week 5)
**Goal**: Extract HTTP/llhttp callback handling

**Priority**: MEDIUM
**Risk**: LOW (callbacks are isolated)

#### 6.1 Create HTTP Module (New File: `sockproxy_http.c`)

**Extract Functions**:
```c
// llhttp callbacks
int http_on_url(llhttp_t *parser, const char *at, size_t length);
int http_on_header_field(llhttp_t *parser, const char *at, size_t length);
int http_on_header_value(llhttp_t *parser, const char *at, size_t length);
int http_on_message_complete(llhttp_t *parser);

// Routing
int http_find_endpoint_lpm(const char *path, size_t path_len, char *matched_prefix);

// Header injection
int http_inject_forwarded_headers(
  uint8_t *buffer,
  size_t *current_len,
  const char *protocol,  // "https" or "http"
  const char *host,
  const char *client_ip
);

// LLM prefix extraction
int http_extract_llm_prefix(
  const char *json_body,
  size_t body_len,
  llm_prefix_key_t *prefix_key
);
```

**Impact**:
- Removes ~300 lines from main file
- Separates HTTP protocol handling
- Easier to support HTTP/3, gRPC in future
- Testable with mock HTTP messages

---

### Phase 7: Data Structure Refactoring (Week 6)
**Goal**: Split God object (proxy_fd_ent_t) into focused sub-structures

**Priority**: MEDIUM
**Risk**: HIGH (touches entire codebase)

#### 7.1 Split proxy_fd_ent_t

**Before** (50+ fields):
```c
struct proxy_fd_ent {
  int fd;
  proxy_socktype_t stype;
  void *ssl;

  // Cache fields (10 fields)
  proxy_cache_t *cache_head;
  uint32_t cache_count;
  size_t cache_total_size;
  int cache_backpressure;
  int cache_draining;
  // ...

  // Session fields (8 fields)
  int ephash;
  uint64_t session_id;
  char session_key[128];
  // ...

  // HTTP/2 fields (12 fields)
  llhttp_t http_parser;
  llhttp_settings_t http_parser_settings;
  nghttp2_session *h2_session;
  // ...

  // Stats fields (6 fields)
  uint64_t bytes_rx;
  uint64_t bytes_tx;
  time_t connect_time;
  // ...

  // 2 locks!
  pthread_rwlock_t lock;
  pthread_rwlock_t cache_lock;
};
```

**After** (focused sub-structures):
```c
struct proxy_fd_ent {
  int fd;
  proxy_socktype_t stype;
  void *ssl;

  // Separated concerns (allocated on demand)
  proxy_cache_state_t *cache;     // Only if caching needed
  proxy_session_state_t *session; // Only if session tracking
  proxy_h2_state_t *h2;           // Only if HTTP/2
  proxy_stats_t *stats;           // Always allocated

  // Single lock for connection state
  pthread_rwlock_t lock;
};

// Sub-structures defined in separate headers
typedef struct proxy_cache_state { ... } proxy_cache_state_t;
typedef struct proxy_session_state { ... } proxy_session_state_t;
typedef struct proxy_h2_state { ... } proxy_h2_state_t;
typedef struct proxy_stats { ... } proxy_stats_t;
```

**Benefits**:
- Reduces memory footprint (40-50% savings)
- Clear ownership of state
- Easier to understand what state applies when
- Can add/remove features without affecting main struct

**Migration Strategy**:
1. **Phase 7a**: Create new structs, keep old fields (both exist)
2. **Phase 7b**: Add accessor macros for gradual migration
   ```c
   #define GET_CACHE_HEAD(ent) \
     ((ent)->cache ? (ent)->cache->head : (ent)->cache_head)
   ```
3. **Phase 7c**: Migrate call sites one module at a time
4. **Phase 7d**: Remove old fields after all migrations

**Risk**: HIGH (requires careful migration, extensive testing)

---

## Proposed File Structure (After Refactoring)

```
loxilb-ebpf/common/
├── sockproxy.c                    (2,000 lines - main orchestration)
├── sockproxy.h                    (Main header)
│
├── sockproxy_events.c             (500 lines - event handlers)
├── sockproxy_events.h
│
├── sockproxy_cache.c              (600 lines - cache management)
├── sockproxy_cache.h
│
├── sockproxy_ssl.c                (400 lines - SSL/TLS utilities)
├── sockproxy_ssl.h
│
├── sockproxy_ssl_errors.c         (200 lines - SSL error handling)
├── sockproxy_ssl_errors.h
│
├── sockproxy_lb.c                 (500 lines - load balancing)
├── sockproxy_lb.h
│
├── sockproxy_http.c               (400 lines - HTTP parsing)
├── sockproxy_http.h
│
├── sockproxy_utils.c              (300 lines - common utilities)
├── sockproxy_utils.h
│
└── sockproxy_stats.c              (200 lines - metrics/stats)
    └── sockproxy_stats.h

tests/
├── test_sockproxy_cache.c         (Cache operations)
├── test_sockproxy_ssl_errors.c    (SSL error handling)
├── test_sockproxy_lb.c            (LB algorithms)
├── test_sockproxy_http.c          (HTTP parsing)
└── test_sockproxy_integration.c   (End-to-end scenarios)
```

**Line Count Reduction**:
- Before: 5,858 lines in 1 file
- After: ~5,000 lines across 8 files (eliminates duplication)
- Average file size: 500 lines (manageable)
- Longest function: <200 lines (down from 680)

---

## Testing Strategy

### Unit Test Coverage Targets

| Module | Target Coverage | Critical Paths |
|--------|----------------|----------------|
| sockproxy_cache | 80% | Cache overflow, backpressure, chunked |
| sockproxy_ssl_errors | 90% | All 22 SSL_ERROR_* cases |
| sockproxy_lb | 75% | All 5 algorithms, health checks |
| sockproxy_http | 70% | Path routing, header injection |
| sockproxy_events | 60% | Accept, read, write, close paths |

### Integration Test Scenarios
1. **Large file transfer** (10MB+ gzip)
2. **Chunked encoding** with slow client
3. **1000+ concurrent connections**
4. **Endpoint health state transitions**
5. **SSL renegotiation**
6. **HTTP/2 ALPN negotiation**
7. **Circuit breaker activation/recovery**
8. **Draining policy enforcement**

### Performance Benchmarks
- **Throughput**: Should maintain >90% of current performance
- **Latency**: p99 should not increase >5%
- **Memory**: Should decrease 30-40% (due to struct refactoring)
- **CPU**: Should decrease 10-15% (due to better cache locality)

---

## Migration Plan (6 Weeks)

### Week 1: Foundation
- [ ] Create unit test framework (CMake, mocks)
- [ ] Write tests for current bug fixes (regression suite)
- [ ] Extract sockproxy_utils.c (event helpers, backpressure)
- [ ] **Deliverable**: Working test suite, 200 lines extracted

### Week 2: God Function Split (Part 1)
- [ ] Extract handle_new_connection()
- [ ] Extract handle_ssl_handshake()
- [ ] Test in staging (50/50 A/B test)
- [ ] **Deliverable**: 200 lines extracted, tests passing

### Week 3: God Function Split (Part 2) + SSL Errors
- [ ] Extract handle_data_receive(), handle_data_transmit()
- [ ] Create sockproxy_ssl_errors.c
- [ ] Migrate 5 SSL error call sites (pilot)
- [ ] **Deliverable**: 400 lines extracted, God function eliminated

### Week 4: Cache Module
- [ ] Create sockproxy_cache.c with new struct
- [ ] Migrate cache operations (one call site at a time)
- [ ] Performance benchmarking
- [ ] **Deliverable**: 500 lines extracted, cache module complete

### Week 5: LB + HTTP Modules
- [ ] Create sockproxy_lb.c
- [ ] Create sockproxy_http.c
- [ ] Migrate all LB algorithms
- [ ] **Deliverable**: 700 lines extracted

### Week 6: Data Structure Refactoring (Optional)
- [ ] Create new proxy_fd_ent_t with sub-structs
- [ ] Add accessor macros
- [ ] Gradual migration (one module at a time)
- [ ] **Deliverable**: Memory footprint reduced 40%

---

## Success Metrics

### Code Quality
- [ ] No function >200 lines
- [ ] Cyclomatic complexity <20 for all functions
- [ ] Code duplication <10% (down from 30%)
- [ ] Clear module boundaries (8 focused files)

### Testing
- [ ] Unit test coverage >70% for critical paths
- [ ] All 3 recent bugs have regression tests
- [ ] CI/CD runs tests in <30 seconds
- [ ] Fuzzing for HTTP/JSON parsing

### Performance
- [ ] Throughput: ≥90% of baseline
- [ ] Latency p99: ≤105% of baseline
- [ ] Memory: ≤70% of baseline (30% reduction)
- [ ] CPU: ≤90% of baseline (10% improvement)

### Maintainability
- [ ] New feature implementation time reduced 50%
- [ ] Bug fix time reduced 60%
- [ ] Onboarding time for new developers reduced 70%
- [ ] Production debugging time reduced 80%

---

## Risk Management

### Critical Risks

| Risk | Likelihood | Impact | Mitigation |
|------|------------|--------|------------|
| Performance regression | MEDIUM | HIGH | Continuous benchmarking, rollback plan |
| Production bug introduced | MEDIUM | CRITICAL | A/B testing, gradual rollout, extensive tests |
| Migration takes longer | HIGH | MEDIUM | Phased approach, each phase delivers value |
| Memory leak in new code | LOW | HIGH | Valgrind testing, code review |
| Breaking HTTP/2 ALPN | LOW | HIGH | Integration tests, staging validation |

### Rollback Plan
- Each phase is independently revertable (git commits)
- Keep feature flags for major changes (God function split)
- Maintain 100% backward compatibility during migration
- Staging environment validation (48 hours minimum)

---

## Alternatives Considered

### Alternative 1: Complete Rewrite
**Pros**: Clean slate, modern architecture
**Cons**: 6+ months, high risk, lose battle-tested code
**Decision**: REJECTED - Too risky for production system

### Alternative 2: Keep As-Is, Add Comments
**Pros**: Zero risk, immediate
**Cons**: Technical debt compounds, debugging remains difficult
**Decision**: REJECTED - Problem will only get worse

### Alternative 3: Incremental Refactoring (CHOSEN)
**Pros**: Low risk, continuous value, testable
**Cons**: Takes 6 weeks
**Decision**: ACCEPTED - Best balance of risk/reward

---

## Conclusion

**Recommended Approach**: Phased incremental refactoring over 6 weeks

**Immediate Actions** (Week 1):
1. Create unit test framework
2. Write regression tests for recent bug fixes
3. Extract sockproxy_utils.c (event helpers, backpressure)

**Key Benefits**:
- Eliminates 680-line God function
- Reduces code duplication by 200+ lines
- Enables unit testing (currently 0%)
- Improves debugging and production troubleshooting
- Reduces memory footprint by 30-40%

**Success Criteria**:
- No performance regression
- >70% unit test coverage
- All functions <200 lines
- Clear module boundaries

**Next Step**: Review and approve this plan, then begin Week 1 implementation.

---

## Appendix A: Function Call Graph

```
proxy_notifier (680 lines) - ENTRY POINT
├── handle_new_connection (80 lines)
│   ├── accept()
│   ├── SSL_new()
│   └── setup_client_state()
│
├── handle_ssl_handshake (120 lines)
│   ├── SSL_connect() / SSL_accept()
│   ├── handle_ssl_error() ← NEW
│   └── check_alpn_protocol()
│
├── handle_data_receive (200 lines)
│   ├── SSL_read() / read()
│   ├── handle_ssl_error() ← NEW
│   ├── http_parse()
│   ├── http_find_endpoint_lpm() → sockproxy_http
│   ├── lb_select_endpoint() → sockproxy_lb
│   └── forward_to_backend()
│
├── handle_data_transmit (150 lines)
│   ├── cache_drain() → sockproxy_cache
│   └── handle_ssl_error() ← NEW
│
└── handle_connection_close (100 lines)
    ├── SSL_shutdown()
    └── cleanup_connection()
```

## Appendix B: Memory Layout Before/After

**Before** (proxy_fd_ent_t: ~800 bytes per connection):
```
[fd][stype][ssl][cache fields×10][session×8][h2×12][stats×6][locks×2]
 4   4      8    120              96         144       72      64  = 512 bytes
 + padding + actual embedded structs = ~800 bytes
```

**After** (proxy_fd_ent_t: ~80 bytes + allocated sub-structs):
```
[fd][stype][ssl][cache*][session*][h2*][stats*][lock]
 4   4      8    8       8         8     8       64  = 112 bytes

Sub-structs allocated on-demand:
- cache: 80 bytes (only if caching)
- session: 120 bytes (only if session tracking)
- h2: 200 bytes (only if HTTP/2)
- stats: 80 bytes (always)

Average: 112 + 80 + 120 + 0 + 80 = 392 bytes (51% reduction)
```

## Appendix C: Complexity Metrics

### Current Complexity (sockproxy.c)
```
Function                    Lines  Complexity  Nesting
proxy_notifier               680     150+        10+
proxy_xmit_cache             287      40+         6
setup_proxy_path             183      30+         5
proxy_sock_read_err          142      25+         4
```

### Target Complexity (After Refactoring)
```
Function                    Lines  Complexity  Nesting
handle_new_connection         80      15         3
handle_ssl_handshake         120      20         4
handle_data_receive          200      25         4
handle_data_transmit         150      18         3
cache_drain                  150      15         3
```

**Improvement**: 60% reduction in average complexity
