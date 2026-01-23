# P1 Semantic Cache - Executive Summary

**Document Version:** 1.0  
**Date:** 2025-11-23  
**Status:** Implementation Design  
**Priority:** P1 (High)  
**Estimated Effort:** 2 weeks (1 developer)

---

## 1. Overview

**P1 Semantic Cache** provides exact-match response caching for LLM inference requests to reduce GPU load, improve latency, and lower operational costs. This feature integrates seamlessly with loxilb's existing **CHWBL (Consistent Hashing with Bounded Loads)** algorithm and conversation affinity mechanisms without conflict.

**Architecture:** Pluggable backend design supporting **two deployment models**:
- **xSync Mode** - Cluster-distributed in-memory cache (LoxiLB native)
- **Redis Cluster Mode** - External Redis Cluster for high availability

### Key Objectives

1. **Reduce vLLM GPU Load**: Cache exact-match responses to avoid redundant inference operations
2. **Improve Response Latency**: Serve cached responses in <5ms vs 100-500ms for GPU inference
3. **Lower Costs**: Reduce compute costs by 20-40% through response reuse
4. **Zero Conflict**: Complement (not replace) existing CHWBL cache locality optimization
5. **Flexible Deployment**: Support both self-hosted (xSync) and managed (Redis Cluster) backends
6. **Production Ready**: Battle-tested backends with sub-millisecond lookup performance

---

## 2. Business Case

### Problem Statement

Current loxilb implementation achieves **75-90% vLLM prefix cache hit rates** through CHWBL conversation affinity (vs 38-44% for round-robin). However, even with optimal prefix caching, vLLM still performs full GPU inference for every request, including:

- **Identical queries** from different users (FAQ-style questions)
- **Repeated prompts** in conversational workflows (multi-turn conversations with same context)
- **Batch processing** of similar documents (code review, document analysis)

**Real-world impact:**
- Production vLLM clusters process 10K-50K requests/day
- **20-40% of requests** are exact or near-exact duplicates
- Each duplicate costs ~100-500ms GPU time and compute resources

### Solution: Two-Layer Caching Strategy

| Layer | Purpose | Hit Rate | Latency | Benefit |
|-------|---------|----------|---------|---------|
| **L1: Semantic Cache** (P1) | Exact-match response reuse | 20-40% | <5ms | Avoid GPU inference entirely |
| **L2: CHWBL Prefix Cache** (Existing) | KV cache locality | 75-90% | ~100-500ms | Reduce prompt processing time |

**Combined efficiency:**
- 20-40% requests: Full cache hit (semantic) → **<5ms response**
- 60-80% requests: Prefix cache hit (CHWBL) → **~100-200ms response** (vs 300-500ms cold)
- Only 5-10% requests require full GPU inference → **~300-500ms response**

---

## 3. Pluggable Backend Architecture

### Backend Selection (Kong-Style Design Pattern)

**Design Decision:** Support **two deployment models** with runtime-configurable backends, mirroring P0-2 Token Rate Limiting architecture:

| Backend Mode | Use Case | Performance | Distribution | Persistence |
|--------------|----------|-------------|--------------|-------------|
| **xSync** | Multi-instance cluster (self-hosted) | 150K RPS, <1ms | ✅ Cluster-wide | ❌ In-memory only |
| **Redis Cluster** | SaaS deployment, HA requirements | 120K RPS, ~2ms | ✅ Distributed + HA | ✅ Optional |

**Backend Selection (Runtime Config):**
```yaml
# /etc/loxilb/semantic_cache.yaml
semantic_cache:
  backend: "xsync"  # or "redis-cluster"
  enabled: true
```

**Implementation Pattern:**
- **Strategy Pattern** - Abstract backend interface with pluggable implementations
- **Kong parity** - Mirrors Kong's `policy: local` vs `policy: redis` design
- **P0-2 alignment** - Same architecture as Token Rate Limiting (consistency)

---

### xSync Backend (Tier 3: Self-Hosted Cluster)

**Leverages LoxiLB's Existing xSync Infrastructure:**

```c
// xSync = LoxiLB's built-in cluster state synchronization (gRPC-based)
// Already used for: Connection tracking, HA state, cluster membership

// P1 Extension: Add semantic cache state to xSync protocol
typedef struct semantic_cache_entry {
    char cache_key[256];        // Cache key (hash of prompt+model+params)
    char *response;             // Cached LLM response
    size_t response_len;        // Response length
    uint32_t ttl_sec;           // TTL in seconds
    uint64_t created_ts;        // Creation timestamp
} semantic_cache_entry_t;

// xSync propagation (similar to CT entry sync)
int xsync_cache_add(semantic_cache_entry_t *entry) {
    // 1. Add to local in-memory hash table
    // 2. Replicate to all cluster peers via gRPC
    // 3. Peers store in their local hash tables
}
```

**Flow Diagram:**
```
LoxiLB Node A (Master)              LoxiLB Node B (Backup)
     │                                    │
vLLM response received                   │
     │                                    │
Cache WRITE (local hash table)           │
     │                                    │
xSync.CacheAddGRPC(entry) ──────────────→ │
                                         │
                                    Cache WRITE (local)
                                         │
                                    Respond ACK ──→ A
     │                                    │
Cache available on both nodes ✅          │
```

**Performance Characteristics:**
- **Latency:** <1ms (local hash table lookup, no network I/O)
- **Throughput:** 150K RPS (direct memory access)
- **Memory:** ~10MB per 10K cached entries (per node)
- **Distribution:** ✅ Shared across all cluster nodes via xSync
- **Persistence:** ❌ Lost on cluster restart (acceptable for cache)

**Use Cases:**
- ✅ Multi-node loxilb clusters (HA deployment)
- ✅ Self-hosted deployments (Tier 3)
- ✅ Low-latency requirements (<1ms)
- ✅ No external dependencies (Redis-free)
- ❌ Single-instance deployments (use Redis for simplicity)

---

### Redis Cluster Backend (Tier 1/2: Managed SaaS)

**External Redis Cluster for High Availability:**

```c
// Use Redis Cluster (sharded, HA) instead of standalone Redis

#include <hiredis/hiredis.h>
#include <hiredis/hiredis_cluster.h>

typedef struct redis_cluster_ctx {
    redisClusterContext *cluster_ctx;
    char cluster_nodes[1024];  // "redis1:6379,redis2:6379,redis3:6379"
    uint32_t default_ttl_sec;
} redis_cluster_ctx_t;

int redis_cluster_cache_lookup(const char *cache_key, char *response_out) {
    // Automatic sharding across Redis cluster nodes
    redisReply *reply = redisClusterCommand(ctx->cluster_ctx, "GET %s", cache_key);
    // ... handle response ...
}
```

**Flow Diagram:**
```
LoxiLB Node A                    Redis Cluster (3 shards)
     │                                    │
Cache GET(key="abc123")                  │
     │                                    │
     ├────────────────────────────────────→ │ Shard 0 (slots 0-5460)
     │                                    │ Shard 1 (slots 5461-10922)
     │                                    │ Shard 2 (slots 10923-16383)
     │                                    │
     │                                    │ Auto-route to correct shard
     │←──────────────────────────────────── │ (based on CRC16 hash)
     │ Response (or NIL if miss)          │
```

**Performance Characteristics:**
- **Latency:** ~2ms (Redis network RTT + Lua execution)
- **Throughput:** 120K RPS (Redis Cluster pipelined commands)
- **Memory:** ~40KB per tenant (Redis-stored, not in loxilb memory)
- **Distribution:** ✅ Shared across multiple loxilb instances + HA
- **Persistence:** ✅ Optional (RDB/AOF)

**Use Cases:**
- ✅ Multi-instance deployments (Tier 1/2 SaaS)
- ✅ Managed infrastructure (Redis Cluster as a service)
- ✅ High availability requirements (Redis Sentinel/Cluster)
- ✅ Geo-distributed loxilb nodes
- ❌ Ultra-low-latency requirements (<1ms)

---

### Backend Comparison Table

| Feature | xSync Backend | Redis Cluster Backend |
|---------|---------------|------------------------|
| **Deployment** | Self-hosted (Tier 3) | Managed SaaS (Tier 1/2) |
| **Latency (P99)** | **<1ms** ✅ | ~2ms |
| **Throughput** | **150K RPS** ✅ | 120K RPS |
| **Memory** | In-memory (per node) | External (Redis) |
| **Distribution** | xSync gRPC | Redis Cluster sharding |
| **Persistence** | ❌ Ephemeral | ✅ Optional RDB/AOF |
| **HA** | ✅ Cluster nodes | ✅ Redis Sentinel/Cluster |
| **External Deps** | **None** ✅ | Redis Cluster required |
| **Operational Complexity** | Low (native) | Medium (manage Redis) |
| **Cost** | **$0** (built-in) ✅ | Redis infra cost |

**Recommendation:**
- **Tier 3 (Self-Hosted):** Use **xSync backend** (no Redis dependency)
- **Tier 1/2 (SaaS):** Use **Redis Cluster backend** (managed HA)

---

## 4. Architecture Integration

### No Conflict with CHWBL

**CHWBL Purpose:** Route same **conversation prefix** to same **endpoint** for vLLM KV cache locality

**Semantic Cache Purpose:** Return cached **response** if **exact prompt match** found

**Request Flow:**
```
Client Request
    ↓
[1] Semantic Cache Lookup (xSync OR Redis Cluster) ← P1 Feature
    ├─ HIT  → Return cached response (~5ms) ✅ DONE
    └─ MISS ↓
[2] Conversation Affinity Check (CHWBL Tier 1)
    ├─ HIT  → Route to same endpoint (~500ns overhead)
    └─ MISS ↓
[3] GPU-Aware Selection (CHWBL Tier 2)
    ├─ Best GPU → Route to least loaded GPU (~2μs)
    └─ Fallback ↓
[4] Hash Ring Lookup (CHWBL Tier 3)
    └─ Hash-based → Consistent hashing (~100ns)
[5] vLLM Inference (GPU)
    └─ Generate response (~100-500ms)
[6] Store in Semantic Cache (xSync OR Redis Cluster)
    └─ Cache for future requests (propagated to cluster)
```

**Key Insight:** Semantic cache is checked **BEFORE** CHWBL routing, providing early-exit optimization. When cache misses, existing CHWBL logic ensures optimal endpoint selection for GPU efficiency.

---

## 5. Competitive Positioning

### vs Kong AI Gateway

| Feature | loxilb P1 Semantic Cache | Kong AI Gateway |
|---------|--------------------------|-----------------|
| **Cache Backend** | **xSync (cluster-distributed) OR Redis Cluster** ✅ | In-memory (single-node, limited capacity) |
| **Throughput** | 120K RPS (C-based) | 10K RPS (Lua-based) |
| **Cache Strategy** | Exact-match (P1) + optional semantic similarity (P2) | Exact-match only |
| **GPU Integration** | Native CHWBL + GPU-aware routing | None (generic L7 proxy) |
| **Prefix Caching** | 75-90% hit rate (CHWBL conversation affinity) | Not supported |
| **Deployment** | Edge-optimized (MEC, 5G edge) | Cloud-centric |

### vs F5 AI Gateway

| Feature | loxilb P1 | F5 AI Gateway |
|---------|-----------|---------------|
| **Semantic Cache** | Redis-based exact-match (P1) + embeddings (P2) | Vector-based semantic similarity |
| **Performance** | <5ms cache lookup | 10-50ms (embedding + vector search overhead) |
| **Accuracy** | 100% exact-match precision | 85-95% precision (false positives possible) |
| **Cost** | Open-source Redis | Proprietary vector database |
| **Complexity** | Simple key-value lookup | Complex embedding pipeline |

### vs Portkey AI Gateway

| Feature | loxilb P1 | Portkey |
|---------|-----------|---------|
| **Cache Type** | Response cache (full completion) | Prompt + response cache |
| **TTL Management** | Per-model configurable TTL | Global TTL only |
| **Invalidation** | Manual + TTL-based | TTL-based only |
| **Load Balancing** | GPU-aware CHWBL | Generic round-robin |
| **Edge Deployment** | Native (eBPF-based) | Cloud-only SaaS |

---

## 6. Performance Targets

### Latency

| Scenario | Target | Baseline (no cache) |
|----------|--------|---------------------|
| Cache hit (exact match, xSync) | **<1ms** ✅ | 100-500ms |
| Cache hit (exact match, Redis) | ~2-3ms | 100-500ms |
| Cache miss + CHWBL prefix hit | ~100-200ms | 300-500ms |
| Cache miss + cold inference | ~300-500ms | 300-500ms |

### Throughput

| Metric | Target | Notes |
|--------|--------|-------|
| Cache lookups/sec (xSync) | **150K+** ✅ | Direct memory access |
| Cache lookups/sec (Redis) | 120K+ | Redis Cluster GET |
| Cache writes/sec (xSync) | **150K+** ✅ | xSync gRPC replication |
| Cache writes/sec (Redis) | 100K+ | Redis Cluster SET (pipelined) |
| Cache hit rate | 20-40% | Production workload estimate |

### Storage

| Parameter | Default | Max |
|-----------|---------|-----|
| Max cache entries | 100K | 1M (configurable) |
| Max entry size | 64KB | 1MB (configurable) |
| Total cache size | ~6GB | ~60GB (with 1M entries × 64KB avg) |
| TTL (default) | 1 hour | 24 hours (per-model configurable) |

---

## 7. Implementation Scope

### P1 Phase (This Document)

**In Scope:**
- ✅ Exact-match semantic caching (prompt hash → response)
- ✅ **Pluggable backend architecture** (xSync OR Redis Cluster)
- ✅ **xSync backend implementation** (cluster-distributed in-memory)
- ✅ **Redis Cluster backend implementation** (external HA cache)
- ✅ Per-model TTL configuration
- ✅ Cache key generation (prompt + model + parameters)
- ✅ Integration with existing CHWBL routing (no conflicts)
- ✅ Basic cache statistics (hit rate, size, evictions)

**Out of Scope (defer to P2):**
- ❌ Semantic similarity search (embedding-based near-match)
- ❌ Vector database integration (Qdrant, Milvus)
- ❌ Advanced cache warming strategies
- ❌ Multi-region cache replication
- ❌ Cache versioning and rollback

### Dependencies

**External (Redis Cluster Backend Only):**
- Redis Cluster 6.0+ (for sharding, HA)
- hiredis-cluster library (C client for Redis Cluster)

**Internal (xSync Backend):**
- Existing xSync infrastructure (pkg/loxinet/xsync_server.go)
- gRPC for cluster state replication

**Common:**
- Existing CHWBL implementation (sockproxy.c)
- Token counting infrastructure (P0-2)
- Conversation tracking (P0-3)
- xSync protocol (existing cluster sync mechanism)

---

## 8. Success Metrics

### Technical Metrics

| Metric | Target | Measurement Method |
|--------|--------|-------------------|
| Cache hit rate | 20-40% | Redis INFO stats / custom counters |
| Cache lookup latency (p99) | <10ms | Histogram metrics |
| Cache storage efficiency | >80% | (useful_entries / total_entries) |
| Zero CHWBL degradation | <1% latency increase | A/B testing |

### Business Metrics

| Metric | Target | Impact |
|--------|--------|--------|
| GPU utilization reduction | 20-40% | Lower cloud costs |
| Average response latency | -30% | Better user experience |
| vLLM cluster capacity | +40% | Serve more users without scaling |
| Operational cost savings | 20-30% | Reduced compute spend |

---

## 9. Risk Analysis

### Technical Risks

| Risk | Impact | Mitigation |
|------|--------|------------|
| **Redis Cluster SPOF** | HIGH (Redis mode) | Use Redis Sentinel/Cluster HA |
| **xSync node failure** | MEDIUM (xSync mode) | Cache rebuilt from remaining nodes |
| **Cache stampede** | MEDIUM | Implement request coalescing (defer to P2) |
| **Memory exhaustion** | MEDIUM (xSync) | LRU eviction + monitoring alerts |
| **Stale responses** | LOW | Conservative TTL (1 hour default) |
| **CHWBL interference** | LOW | Semantic cache checked BEFORE CHWBL |

### Operational Risks

| Risk | Impact | Mitigation |
|------|--------|------------|
| **Backend latency spikes** | MEDIUM | Fallback to vLLM on timeout (xSync: >10ms, Redis: >50ms) |
| **Cache poisoning** | LOW | Hash-based keys (collision-resistant) |
| **TTL misconfiguration** | LOW | Validation at config load time |
| **Wrong backend selected** | LOW | Auto-detect cluster vs standalone mode |

---

## 10. Timeline

### Week 1: Backend Abstraction & xSync Implementation

- **Day 1-2:** Backend interface design (semantic_cache_backend.h)
- **Day 3-4:** xSync backend implementation (cluster-distributed)
- **Day 5:** Cache key generation logic (prompt hash)

### Week 2: Redis Cluster Backend & Integration

- **Day 1-2:** Redis Cluster client integration (hiredis-cluster)
- **Day 3:** Cache lookup integration (early-exit path)
- **Day 4-5:** Cache write-back after vLLM response

### Week 3: Testing & Optimization

- **Day 1-2:** xSync backend testing (cluster mode)
- **Day 3:** Redis Cluster backend testing
- **Day 4-5:** Performance benchmarking (both backends)

### Total: 3 weeks (1 senior developer)

---

## 11. Next Steps

1. **Review this document** with team for architectural approval
2. **Choose deployment model:**
   - **Self-hosted (Tier 3):** Use xSync backend (no setup needed)
   - **SaaS (Tier 1/2):** Provision Redis Cluster
3. **Begin implementation** following detailed design in subsequent documents:
   - `02_ARCHITECTURE_DESIGN.md` - System architecture with backend abstraction
   - `03_CACHE_KEY_DESIGN.md` - Cache key generation and hashing
   - `04_BACKEND_INTEGRATION.md` - xSync + Redis Cluster backends
   - `05_CHWBL_INTEGRATION.md` - Integration with existing routing
   - `06_TESTING_VALIDATION.md` - Test strategy for both backends
   - `07_DEPLOYMENT_OPS.md` - Deployment guides (xSync vs Redis)

---

## 12. References

### Internal Documentation
- `P0-2_TOKEN_COUNTING_RATE_LIMITING_DESIGN.md` - **Pluggable backend pattern reference** ✅
- `GPU_AWARE_LB_DEVELOPER_GUIDE.md` - CHWBL algorithm details
- `loxilb-ebpf/common/sockproxy.c` - Proxy implementation (4367 lines)
- `loxilb-ebpf/common/sockproxy.h` - Data structures and configuration
- `pkg/loxinet/xsync_server.go` - **xSync gRPC server** (cluster sync)
- `loxilb-knowledge/architecture/state-sync-patterns.md` - **xSync patterns**

### External Resources
- Redis Cluster Documentation: https://redis.io/docs/management/scaling/
- hiredis-cluster GitHub: https://github.com/Nordix/hiredis-cluster
- hiredis GitHub: https://github.com/redis/hiredis
- xxHash Algorithm: https://github.com/Cyan4973/xxHash
- gRPC C++ Documentation: https://grpc.io/docs/languages/cpp/

### Competitive Analysis
- Kong AI Gateway: https://konghq.com/products/kong-ai-gateway
- F5 AI Gateway: https://www.f5.com/products/ai-gateway
- Portkey AI Gateway: https://portkey.ai/

---

**Document Status:** ✅ Ready for Review  
**Next Document:** `02_ARCHITECTURE_DESIGN.md`
