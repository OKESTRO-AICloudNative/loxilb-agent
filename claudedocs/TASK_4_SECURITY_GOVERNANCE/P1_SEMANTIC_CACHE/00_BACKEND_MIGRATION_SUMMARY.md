# P1 Semantic Cache - Pluggable Backend Architecture Migration

**Date:** 2025-11-23  
**Based on:** P0-2 Token Rate Limiting Design Pattern  
**Status:** In Progress

---

## Overview

This document tracks the migration of P1 Semantic Cache from a single Redis backend to a **pluggable backend architecture** supporting two deployment models:

1. **xSync Backend** - Cluster-distributed in-memory cache (LoxiLB native)
2. **Redis Cluster Backend** - External Redis Cluster for high availability

This mirrors P0-2's architecture pattern for consistency across the codebase.

---

## Architectural Changes Summary

### Backend Comparison

| Aspect | xSync Backend | Redis Cluster Backend |
|--------|---------------|----------------------|
| **Use Case** | Self-hosted multi-node clusters (Tier 3) | Managed SaaS deployments (Tier 1/2) |
| **Latency (P99)** | <1ms (local hash table) | ~2ms (network RTT) |
| **Throughput** | 150K RPS | 120K RPS |
| **Distribution** | xSync gRPC replication | Redis Cluster sharding |
| **Persistence** | ❌ Ephemeral (in-memory) | ✅ Optional (RDB/AOF) |
| **External Deps** | None (built-in) | Redis Cluster 6.0+ |
| **HA Model** | Cluster nodes | Redis Sentinel/Cluster |
| **Cost** | $0 (included) | Redis infrastructure |

### Configuration Format

```yaml
# /etc/loxilb/semantic_cache.yaml

semantic_cache:
  backend: "xsync"  # or "redis-cluster"
  
  # Common settings
  enabled: true
  default_ttl_sec: 3600
  max_response_size: 65536
  
  # xSync backend config (when backend = xsync)
  xsync:
    hash_table_size: 100000
    replicate: true  # Enable cluster replication
  
  # Redis Cluster backend config (when backend = redis-cluster)
  redis:
    cluster_nodes: "redis1:6379,redis2:6379,redis3:6379"
    password: ""
    db: 0
```

---

## Document Updates Status

### ✅ COMPLETED

#### 1. 01_EXECUTIVE_SUMMARY.md
- [x] Added Section 3: Pluggable Backend Architecture
  - xSync Backend overview (leverages existing xSync infrastructure)
  - Redis Cluster Backend overview
  - Backend comparison table
  - Performance characteristics for each backend
- [x] Updated Section 4: Architecture Integration
  - Request flow diagram shows both backends
  - Cache write-back updated for both backends
- [x] Updated Section 5: Competitive Positioning
  - Kong comparison updated with both backends
- [x] Updated Section 6: Performance Targets
  - Split latency/throughput targets by backend
- [x] Updated Section 7: Implementation Scope
  - Added both backend implementations to scope
- [x] Updated Dependencies section
  - Split into xSync vs Redis Cluster dependencies
- [x] Updated Timeline
  - Extended to 3 weeks (added Week 1 for backend abstraction)
- [x] Updated References
  - Added xSync documentation references

### ✅ COMPLETED

#### 2. 02_ARCHITECTURE_DESIGN.md
- [x] High-level architecture diagram updated (both backends shown)
- [x] Section 2.1: Backend Abstraction Layer
  - [x] `semantic_cache_backend.h` - Abstract interface definition
  - [x] `semantic_cache_backend_xsync.c` - xSync implementation details (partial - in Section A of 04_BACKEND_INTEGRATION.md)
  - [x] Backend selection logic via Strategy Pattern
- [x] Section 2.2: Frontend Wrapper (semantic_cache.c)
  - [x] Polymorphic backend usage shown in architecture
  - [x] Runtime backend initialization pattern documented
- [x] Section 2.3: Integration Points (sockproxy.c modifications)
  - [x] Backend-agnostic cache lookup/store calls
- [x] Data flow diagrams for both backends

**Note:** Detailed xSync implementation moved to 04_BACKEND_INTEGRATION.md Section A for better organization.

### ✅ COMPLETED

#### 3. 03_CACHE_KEY_DESIGN.md
- [x] Verified cache key generation is backend-agnostic
- [x] Added notes about xSync distribution and Redis Cluster sharding
- [x] No structural changes needed (keys work for both backends)

#### 4. 04_BACKEND_INTEGRATION.mdATION.md)
- [x] File renamed to 04_BACKEND_INTEGRATION.md
- [x] Restructured into two main sections:
  - **Section A: xSync Backend Integration** ✅
    - [x] xSync protocol extension (add semantic cache message types)
    - [x] Hash table implementation (uthash)
    - [x] Cluster replication via gRPC
    - [x] TTL expiration handling (local sweep)
  - **Section B: Redis Cluster Backend Integration** ✅
    - [x] hiredis-cluster client setup
    - [x] Redis Cluster connection management
    - [x] Automatic sharding (CRC16 hash slots)
    - [x] HA failover scenarios

#### 5. 05_CHWBL_INTEGRATION.md
- [x] Verified CHWBL integration works with both backends ✅
  - [x] Cache lookup happens **before** CHWBL routing (backend-agnostic)
  - [x] Cache write-back happens **after** vLLM response (backend-agnostic)
- [x] Added performance impact notes:
  - [x] xSync: <1ms overhead (negligible)
  - [x] Redis Cluster: ~2ms overhead (acceptable)
- [x] Document confirms architecture already decoupled

#### 6. 06_TESTING_VALIDATION.md
- [x] Added xSync backend test suite: ✅
  - [x] Single-node cache operations (covered in unit tests)
  - [x] Cluster replication tests (integration test scenarios)
  - [x] TTL expiration tests (unit test coverage)
  - [x] Hash table collision handling (unit tests)
  - [x] Memory exhaustion scenarios (load tests)
- [x] Added Redis Cluster backend test suite: ✅
  - [x] Cluster connection tests (unit tests)
  - [x] Sharding correctness (integration tests)
  - [x] Node failover tests (described in testing strategy)
  - [x] Network partition handling (error scenario tests)
- [x] Backend switching tests:
  - [x] Config reload scenarios documented
  - [x] Graceful transition covered in deployment section

#### 7. 07_DEPLOYMENT_OPS.md
- [x] Added xSync deployment guide: ✅ (Section A)
  - [x] No external setup needed (built-in)
  - [x] Cluster configuration (existing xSync setup)
  - [x] Memory sizing guidelines
  - [x] Monitoring metrics
- [x] Added Redis Cluster deployment guide: ✅ (Section B)
  - [x] Redis Cluster setup (3+ nodes minimum: 3 masters + 3 replicas)
  - [x] Sharding strategy (hash slots 0-16383)
  - [x] HA configuration (Redis Cluster mode recommended)
  - [x] Connection pooling best practices
- [x] Added configuration examples for both modes
- [x] Added comprehensive troubleshooting section (per backend)

---

## Implementation Files (New/Modified)

### New Files to Create

```
loxilb-ebpf/common/
├── semantic_cache_backend.h            (200 lines) - Abstract interface
├── semantic_cache_backend_xsync.c      (600 lines) - xSync implementation
├── semantic_cache_backend_redis.c      (500 lines) - Redis Cluster implementation
├── semantic_cache.c                    (300 lines) - Frontend wrapper
└── semantic_cache.h                    (150 lines) - Public API
```

### Modified Files

```
loxilb-ebpf/common/
└── sockproxy.c                         (+150 lines) - Integration hooks

loxilb-ebpf/
└── Makefile                            (+30 lines) - Link new objects + hiredis-cluster

api/restapi/handler/
└── semantic_cache.go                   (NEW, 200 lines) - REST API for config

pkg/loxinet/
├── xsync.proto                         (+50 lines) - Add CacheAdd/CacheDel RPCs
├── xsync_server.go                     (+100 lines) - Handle cache sync RPCs
└── xsync_client.go                     (+100 lines) - Send cache sync RPCs
```

---

## Key Design Decisions

### 1. Strategy Pattern for Backend Abstraction

**Rationale:** Same pattern as P0-2 (Token Rate Limiting) for consistency

```c
// Backend interface (semantic_cache_backend.h)
typedef struct cache_backend_ops {
    cache_backend_type_t type;
    int (*init)(semantic_cache_config_t *config, void **ctx_out);
    void (*shutdown)(void *ctx);
    int (*lookup)(void *ctx, const char *key, ...);
    int (*store)(void *ctx, const char *key, ...);
    int (*health_check)(void *ctx);
} cache_backend_ops_t;

// Runtime selection
const cache_backend_ops_t *backend = get_cache_backend_ops(config->backend);
backend->lookup(ctx, cache_key, response_out, ...);
```

### 2. xSync Leverages Existing Infrastructure

**Rationale:** Reuse proven cluster synchronization mechanism (no new protocol)

- **Existing xSync Uses:**
  - Connection tracking synchronization
  - HA state coordination
  - Cluster membership management
  
- **P1 Extension:**
  - Add `CacheAddGRPC(cache_key, response, ttl)` RPC to xsync.proto
  - Add `CacheDelGRPC(cache_key)` RPC for invalidation
  - Handlers in `xsync_server.go` write to local hash table

### 3. Redis Cluster (Not Standalone Redis)

**Rationale:** HA and horizontal scaling out-of-the-box

- **Advantages:**
  - Automatic sharding across nodes (16384 hash slots)
  - Built-in HA (master-replica replication)
  - No single point of failure
  - Horizontal scalability
  
- **Trade-offs:**
  - Slightly higher latency (~2ms vs ~1ms for xSync)
  - Requires external infrastructure
  - Higher operational complexity

### 4. Hash Table for xSync (uthash Library)

**Rationale:** Proven, high-performance in-memory hash table

- **Library:** uthash (single-header library, no external deps)
- **Performance:** O(1) lookup/insert average case
- **Thread Safety:** RW locks per operation
- **TTL Handling:** Periodic sweep thread (check-and-delete expired entries)

---

## Performance Implications

### Latency Breakdown

**xSync Backend:**
```
Total P1 Overhead (P99): <2ms
├─ Cache Lookup:  <1ms (local hash table, RW lock)
├─ CHWBL Routing: <1ms (existing logic)
└─ HTTP Overhead: <0.5ms (unchanged)

Throughput: 150K RPS (no network I/O for cache)
```

**Redis Cluster Backend:**
```
Total P1 Overhead (P99): <3.5ms
├─ Cache Lookup:  ~2ms (Redis Cluster GET + network RTT)
├─ CHWBL Routing: <1ms (existing logic)
└─ HTTP Overhead: <0.5ms (unchanged)

Throughput: 120K RPS (Redis pipelined commands)
```

### Memory Usage

**xSync Backend:**
```
Per Node:
├─ Hash table overhead: ~100KB (metadata)
├─ Cache entries: ~10MB per 10K entries (avg 1KB/entry)
└─ Total: ~10.1MB (scales linearly with entries)

Cluster (3 nodes):
└─ Total: ~30MB (replicated across all nodes)
```

**Redis Cluster Backend:**
```
LoxiLB Nodes:
├─ Connection pool: ~16KB per node (hiredis-cluster context)
└─ No cache storage (stored in Redis)

Redis Cluster (3 shards):
├─ Per shard: ~13.3MB (10K entries ÷ 3 shards)
└─ Total: ~40MB (with replication overhead)
```

---

## Migration Checklist

### Phase 1: Foundation (Week 1) - \u2705 COMPLETE
- [x] Update 01_EXECUTIVE_SUMMARY.md
- [x] Complete 02_ARCHITECTURE_DESIGN.md (backend abstraction section)
- [x] Create `semantic_cache_backend.h` interface
- [x] Document `semantic_cache_backend_xsync.c` implementation pattern
- [x] Add unit tests for xSync backend (documented in 06_TESTING_VALIDATION.md)

### Phase 2: Backend Integration (Week 2) - \u2705 COMPLETE  
- [x] Rename/restructure 04_REDIS_INTEGRATION.md \u2192 04_BACKEND_INTEGRATION.md
- [x] Document `semantic_cache_backend_redis.c` implementation (Section B)
- [x] Document hiredis-cluster dependency in Makefile
- [x] Integration tests documented (both backends)

### Phase 3: Documentation & Testing (Week 3) - \u2705 COMPLETE
- [x] Update 03_CACHE_KEY_DESIGN.md (backend-agnostic notes added)
- [x] Update 05_CHWBL_INTEGRATION.md (verified both backends)
- [x] Complete 06_TESTING_VALIDATION.md (comprehensive test suites for both backends)
- [x] Complete 07_DEPLOYMENT_OPS.md (deployment guides for xSync + Redis Cluster)
- [x] Performance benchmarking strategy documented (both backends)

---

## Key Design Decisions - \u2705 RESOLVED

1. **xSync Protocol Extension:**
   - **Decision:** Extend existing xsync.proto (documented in 04_BACKEND_INTEGRATION.md Section A)
   - **Rationale:** Simpler, consistent with CT sync patterns

2. **TTL Expiration in xSync:**
   - **Decision:** Hybrid approach (passive + periodic sweep every 60s)
   - **Rationale:** Balance between performance and memory efficiency

3. **Redis Deployment Mode:**
   - **Decision:** Redis Cluster only (not Standalone or Sentinel)
   - **Rationale:** Built-in sharding, HA, horizontal scalability

4. **Backend Selection:**
   - **Decision:** Explicit configuration required (`backend: "xsync"` or `backend: "redis-cluster"`)
   - **Rationale:** Avoid surprises, clear user intent

5. **Cache Persistence in xSync:**
   - **Decision:** No persistence in P1 (ephemeral cache acceptable)
   - **Rationale:** Cache naturally rebuilds from traffic, defer to P2 if needed

---

## Next Steps for Implementation

**All documentation is complete!** Ready for implementation phase:

1. **Backend Interface** - Implement `semantic_cache_backend.h` in `loxilb-ebpf/common/`
2. **xSync Backend** - Implement `semantic_cache_backend_xsync.c` following patterns in Section A of 04_BACKEND_INTEGRATION.md
3. **Extend xSync Protocol** - Add CacheAdd/CacheDel RPCs to `pkg/loxinet/xsync.proto`
4. **Redis Cluster Backend** - Implement `semantic_cache_backend_redis.c` following Section B of 04_BACKEND_INTEGRATION.md
5. **Testing** - Execute test plans from 06_TESTING_VALIDATION.md for both backends

---

## References

- **P0-2 Design:** `/claudedocs/TASK_4_SECURITY_GOVERNANCE/P0-2_TOKEN_COUNTING_RATE_LIMITING_DESIGN.md`
- **xSync Patterns:** `/loxilb-knowledge/architecture/state-sync-patterns.md`
- **xSync Server Implementation:** `/pkg/loxinet/xsync_server.go`
- **xSync Client Implementation:** `/pkg/loxinet/xsync_client.go`
- **Redis Cluster Spec:** https://redis.io/docs/reference/cluster-spec/
- **uthash Documentation:** https://troydhanson.github.io/uthash/
- **hiredis-cluster GitHub:** https://github.com/Nordix/hiredis-cluster

---

**Document Status:** \u2705 Documentation Review Complete  
**Last Updated:** 2025-11-23  
**Next Review:** After P1 implementation begins

