# OPA L7 Active Mode - Architecture Overview

**Document:** OPA_L7_ARCHITECTURE.md
**Version:** 1.0
**Date:** 2026-01-12
**Audience:** System Architects, Senior Engineers

---

## Table of Contents

1. [Architecture Principles](#architecture-principles)
2. [System Architecture](#system-architecture)
3. [Request Flow](#request-flow)
4. [Component Interactions](#component-interactions)
5. [Performance Characteristics](#performance-characteristics)
6. [Scalability Considerations](#scalability-considerations)
7. [Security Architecture](#security-architecture)

---

## Architecture Principles

### Principle 1: Minimal Invasiveness
**Goal:** Integrate OPA authorization with minimal changes to existing LoxiLB codebase

**Implementation:**
- Single hook point in `sockproxy.c::handle_on_message_complete()`
- New authorization logic in separate files (`opa_handler.c`, `opa_client.c`)
- Existing HTTP parsing, SSL, session persistence unchanged

**Benefit:** Low risk, easy to maintain, simple rollback

---

### Principle 2: Fail-Safe Defaults
**Goal:** Security-first approach with safe failure modes

**Implementation:**
- **Default:** Fail-closed (deny on OPA unavailable)
- Circuit breaker pattern for graceful degradation
- Comprehensive error logging for debugging

**Benefit:** Production-ready security posture

---

### Principle 3: Performance-First Caching
**Goal:** Sub-millisecond authorization for high-throughput scenarios

**Implementation:**
- In-memory policy cache with TTL (default: 30s)
- Cache key: Hash(Client IP, URL, Method, Auth Token)
- Cache invalidation on policy updates

**Benefit:** < 1 ms latency for cached decisions, > 80% cache hit rate

---

### Principle 4: Observable and Debuggable
**Goal:** Full visibility into authorization decisions

**Implementation:**
- Prometheus metrics (allow/deny/error counts, latency histograms)
- Structured logging (JSON logs with trace context)
- W3C trace context propagation

**Benefit:** Easy troubleshooting and monitoring

---

### Principle 5: Defense-in-Depth
**Goal:** Multi-layer security architecture

**Implementation:**
- **L4 eBPF Firewall:** Network-level filtering (IP/Port)
- **LlamaFirewall:** AI security scanning (prompt injection)
- **OPA L7:** Application authorization (URL/User/Attribute)
- **Presidio:** PII detection and masking

**Benefit:** Threats filtered at most efficient layer

---

## System Architecture

### High-Level Architecture

```
┌────────────────────────────────────────────────────────────────┐
│                         External Client                        │
│                    (Browser, API Client, etc.)                 │
└────────────────────────────────────────────────────────────────┘
                              │
                              │ HTTPS Request
                              ▼
┌────────────────────────────────────────────────────────────────┐
│                          LoxiLB Proxy                          │
│                     (sockproxy.c - L7 Proxy)                   │
│                                                                │
│  ┌──────────────────────────────────────────────────────────┐  │
│  │ 1. SSL/TLS Termination                                   │  │
│  │    - kTLS or OpenSSL                                     │  │
│  │    - SNI-based certificate selection                     │  │
│  └──────────────────────────────────────────────────────────┘  │
│                             │                                  │
│  ┌──────────────────────────▼───────────────────────────────┐  │
│  │ 2. HTTP Parsing                                          │  │
│  │    - llhttp parser (HTTP/1.1)                            │  │
│  │    - nghttp2 (HTTP/2)                                    │  │
│  │    - Extract: URL, headers, method, body                 │  │
│  └──────────────────────────────────────────────────────────┘  │
│                             │                                  │
│  ┌──────────────────────────▼───────────────────────────────┐  │
│  │ 3. Presidio PII Detection (Optional)                     │  │
│  │    - Detect and mask sensitive data                      │  │
│  └──────────────────────────────────────────────────────────┘  │
│                             │                                  │
│  ┌──────────────────────────▼───────────────────────────────┐  │
│  │ 4. OPA Authorization (NEW - THIS DESIGN)                 │  │
│  │    ┌─────────────────────────────────────────────────┐   │  │
│  │    │ Authorization Handler                           │   │  │
│  │    │  - Build OPA input document                     │   │  │
│  │    │  - Check policy cache                           │   │  │
│  │    │  - Query OPA if cache miss                      │   │  │
│  │    │  - Apply authorization decision                 │   │  │
│  │    └─────────────────────────────────────────────────┘   │  │
│  │                                                          │  │
│  │    ┌─────────────┐  ┌─────────────┐  ┌─────────────┐     │  │
│  │    │ OPA Client  │  │ Policy Cache│  │ Metrics     │     │  │
│  │    │ (HTTP/gRPC) │  │ (In-Memory) │  │ (Prometheus)│     │  │
│  │    └─────────────┘  └─────────────┘  └─────────────┘     │  │
│  └──────────────────────────────────────────────────────────┘  │
│                             │                                  │
│                        (If Authorized)                         │
│                             │                                  │
│  ┌──────────────────────────▼───────────────────────────────┐  │
│  │ 5. LlamaFirewall (Optional)                              │  │
│  │    - AI security scan                                    │  │
│  │    - Prompt injection detection                          │  │
│  └──────────────────────────────────────────────────────────┘  │
│                             │                                  │
│  ┌──────────────────────────▼───────────────────────────────┐  │
│  │ 6. Backend Selection & Forwarding                        │  │
│  │    - Load balancing algorithm (RR, Hash, CHWBL, WRR)     │  │
│  │    - Health checks                                       │  │
│  │    - Connection pooling                                  │  │
│  └──────────────────────────────────────────────────────────┘  │
└────────────────────────────────────────────────────────────────┘
                              │
                              ▼
┌────────────────────────────────────────────────────────────────┐
│                       Backend Services                         │
│              (Microservices, API Servers, etc.)                │
└────────────────────────────────────────────────────────────────┘


┌────────────────────────────────────────────────────────────────┐
│                      OPA Policy Server                         │
│                   (External/Sidecar/Remote)                    │
│                                                                │
│  ┌──────────────────────────────────────────────────────────┐  │
│  │ OPA Server                                               │  │
│  │  - Policy evaluation (Rego)                              │  │
│  │  - Data API (external data sources)                      │  │
│  │  - Bundle API (policy updates)                           │  │
│  └──────────────────────────────────────────────────────────┘  │
└────────────────────────────────────────────────────────────────┘
         ▲
         │ HTTP/gRPC
         │ (Authorization Query)
         │
    (From OPA Client)
```

---

## Request Flow

### Successful Authorization Flow

```
┌──────────┐
│  Client  │
└────┬─────┘
     │
     │ 1. HTTPS Request
     │    GET /api/v1/users
     │    Authorization: Bearer <JWT>
     ▼
┌─────────────────────────────────────────────────────────────┐
│ LoxiLB sockproxy.c                                          │
│                                                             │
│ ┌─────────────────────────────────────────────────────────┐ │
│ │ SSL/TLS Termination (kTLS)                              │ │
│ │  ✅ Certificate validated                               │ │
│ │  ✅ Connection decrypted                                │ │
│ └─────────────────────────────────────────────────────────┘ │
│         │                                                   │
│         ▼                                                   │
│ ┌─────────────────────────────────────────────────────────┐ │
│ │ HTTP Parsing (llhttp)                                   │ │
│ │  ✅ Method: GET                                         │ │
│ │  ✅ Path: /api/v1/users                                 │ │
│ │  ✅ Headers: Authorization, Host, etc.                  │ │
│ └─────────────────────────────────────────────────────────┘ │
│         │                                                   │
│         ▼                                                   │
│ ┌─────────────────────────────────────────────────────────┐ │
│ │ handle_on_message_complete()                            │ │
│ │  ⚡ HTTP request parsing complete                        │ │
│ │  📞 Call: opa_authorize_request(pfe, &auth_result)      │ │
│ └─────────────────────────────────────────────────────────┘ │
│         │                                                   │
│         ▼                                                   │
│ ┌─────────────────────────────────────────────────────────┐ │
│ │ opa_authorize_request() - Authorization Handler         │ │
│ │                                                         │ │
│ │ Step 1: Build OPA Input Document                        │ │
│ │  {                                                      │ │
│ │    "request": {                                         │ │
│ │      "method": "GET",                                   │ │
│ │      "path": "/api/v1/users",                           │ │
│ │      "headers": {                                       │ │
│ │        "Authorization": "Bearer eyJhbG...",             │ │
│ │        "Host": "api.example.com"                        │ │
│ │      }                                                  │ │
│ │    },                                                   │ │
│ │    "client": {                                          │ │
│ │      "ip": "192.168.1.100"                              │ │
│ │    }                                                    │ │
│ │  }                                                      │ │
│ │                                                         │ │
│ │ Step 2: Generate Cache Key                              │ │
│ │  cache_key = hash(192.168.1.100 + /api/v1/users +       │ │
│ │                   GET + Bearer_token_hash)              │ │
│ │                                                         │ │
│ │ Step 3: Check Policy Cache                              │ │
│ │  result = policy_cache_get(cache_key)                   │ │
│ │  ✅ Cache HIT: {"allow": true, "ttl": 25s remaining}    │ │
│ │                                                         │ │
│ │ Step 4: Return Authorization Decision                   │ │
│ │  auth_result.allowed = true                             │ │
│ │  auth_result.reason = "cache_hit"                       │ │
│ └─────────────────────────────────────────────────────────┘ │
│         │                                                   │
│         │ ✅ Authorized (< 1 ms)                            │
│         ▼                                                   │
│ ┌─────────────────────────────────────────────────────────┐ │
│ │ proxy_select_ep() - Backend Selection                   │ │
│ │  ✅ Select backend: 10.0.1.50:8080                      │ │
│ └─────────────────────────────────────────────────────────┘ │
│         │                                                   │
│         ▼                                                   │
│ ┌─────────────────────────────────────────────────────────┐ │
│ │ Forward Request to Backend                              │ │
│ │  → TCP connection to 10.0.1.50:8080                     │ │
│ │  → Send HTTP request                                    │ │
│ └─────────────────────────────────────────────────────────┘ │
└─────────────────────────────────────────────────────────────┘
         │
         ▼
┌─────────────────┐
│ Backend Service │  → Process request → Return response
└─────────────────┘
```

**Timeline:**
- **0-5 ms:** SSL termination + HTTP parsing
- **< 1 ms:** OPA authorization (cache hit)
- **5-10 ms:** Backend selection + forwarding
- **Total:** < 15 ms overhead (vs no authorization)

---

### Cache Miss Flow (OPA Query Required)

```
┌─────────────────────────────────────────────────────────────┐
│ opa_authorize_request() - Authorization Handler             │
│                                                             │
│ Step 3: Check Policy Cache                                  │
│  result = policy_cache_get(cache_key)                       │
│  ❌ Cache MISS: No cached decision                          │
│                                                             │
│ Step 4: Query OPA Server                                    │
│  ┌───────────────────────────────────────────────────────┐  │
│  │ opa_client_query()                                    │  │
│  │                                                       │  │
│  │ HTTP POST to OPA:                                     │  │
│  │   http://opa-server:8181/v1/data/loxilb/l7/allow      │  │
│  │                                                       │  │
│  │ Body: {input document from Step 1}                    │  │
│  │                                                       │  │
│  │ Response (from OPA):                                  │  │
│  │   {                                                   │  │
│  │     "result": {                                       │  │
│  │       "allow": true,                                  │  │
│  │       "user": {                                       │  │
│  │         "id": "user123",                              │  │
│  │         "role": "admin"                               │  │
│  │       }                                               │  │
│  │     }                                                 │  │
│  │   }                                                   │  │
│  └───────────────────────────────────────────────────────┘  │
│         │                                                   │
│         │ ✅ OPA Response: allow=true (5-10 ms)             │
│         ▼                                                   │
│ Step 5: Store in Cache                                      │
│  policy_cache_set(cache_key, {                              │
│    allow: true,                                             │
│    user: {id: "user123", role: "admin"},                    │
│    ttl: 30s                                                 │
│  })                                                         │
│                                                             │
│ Step 6: Return Authorization Decision                       │
│  auth_result.allowed = true                                 │
│  auth_result.reason = "opa_allow"                           │
│  auth_result.user_id = "user123"                            │
└─────────────────────────────────────────────────────────────┘
```

**Timeline:**
- **0-5 ms:** SSL termination + HTTP parsing
- **5-10 ms:** OPA query (localhost)
- **< 1 ms:** Cache storage
- **5-10 ms:** Backend selection + forwarding
- **Total:** < 25 ms overhead (first request only)
- **Subsequent requests:** < 1 ms (cached)

---

### Authorization Denied Flow

```
┌─────────────────────────────────────────────────────────────┐
│ opa_authorize_request() - Authorization Handler             │
│                                                             │
│ Step 4: Query OPA Server                                    │
│  Response (from OPA):                                       │
│   {                                                         │
│     "result": {                                             │
│       "allow": false,                                       │
│       "reason": "insufficient_permissions",                 │
│       "required_role": "admin",                             │
│       "user_role": "viewer"                                 │
│     }                                                       │
│   }                                                         │
│         │                                                   │
│         │ ❌ OPA Response: allow=false                      │
│         ▼                                                   │
│ Step 5: Return Authorization Decision                       │
│  auth_result.allowed = false                                │
│  auth_result.reason = "insufficient_permissions"            │
│  auth_result.http_status = 403                              │
└─────────────────────────────────────────────────────────────┘
         │
         ▼
┌─────────────────────────────────────────────────────────────┐
│ handle_on_message_complete() - Main Handler                 │
│                                                             │
│ if (!auth_result.allowed) {                                 │
│   // Send 403 Forbidden to client                           │
│   send_http_error(pfe, 403,                                 │
│     "Forbidden: insufficient_permissions");                 │
│                                                             │
│   // Log authorization denial                               │
│   log_auth_denial(client_ip, url, method,                   │
│     auth_result.reason);                                    │
│                                                             │
│   // Update Prometheus metrics                              │
│   metrics_increment(opa_denied_total);                      │
│                                                             │
│   // Close connection                                       │
│   return -1;                                                │
│ }                                                           │
└─────────────────────────────────────────────────────────────┘
         │
         ▼
┌──────────┐
│  Client  │ ← 403 Forbidden
│          │   {"error": "insufficient_permissions"}
└──────────┘
```

**Response to Client:**
```http
HTTP/1.1 403 Forbidden
Content-Type: application/json
Content-Length: 52

{"error": "Forbidden: insufficient_permissions"}
```

---

## Component Interactions

### Component Diagram

```
┌─────────────────────────────────────────────────────────────┐
│                    sockproxy.c (Main Loop)                  │
│                                                             │
│  ┌─────────────────────────────────────────────────────┐    │
│  │ handle_on_message_complete()                        │    │
│  │  - HTTP parsing complete                            │    │
│  │  - Call authorization handler                       │    │
│  └─────────────────────────────────────────────────────┘    │
└──────────────────────┬──────────────────────────────────────┘
                       │
                       │ opa_authorize_request(pfe, result)
                       ▼
┌─────────────────────────────────────────────────────────────┐
│              opa_handler.c (Authorization Handler)          │
│                                                             │
│  ┌─────────────────────────────────────────────────────┐    │
│  │ opa_authorize_request()                             │    │
│  │  1. Extract request attributes                      │    │
│  │  2. Build OPA input document                        │    │
│  │  3. Check cache                                     │    │
│  │  4. Query OPA (if cache miss)                       │    │
│  │  5. Store result in cache                           │    │
│  │  6. Return authorization decision                   │    │
│  └─────────────────────────────────────────────────────┘    │
└────────┬──────────────────────────┬─────────────────────────┘
         │                          │
         │ (Cache Miss)             │ (Cache Operations)
         ▼                          ▼
┌──────────────────────┐   ┌──────────────────────────────────┐
│   opa_client.c       │   │     opa_cache.c                  │
│   (OPA Client)       │   │     (Policy Cache)               │
│                      │   │                                  │
│ opa_client_query()   │   │ policy_cache_get()               │
│  - Build HTTP req    │   │ policy_cache_set()               │
│  - Send to OPA       │   │ policy_cache_invalidate()        │
│  - Parse response    │   │                                  │
│  - Handle errors     │   │ Implementation:                  │
│                      │   │  - Hash map (uthash)             │
│ Endpoints:           │   │  - TTL-based expiration          │
│  POST /v1/data/...   │   │  - LRU eviction                  │
└──────────────────────┘   └──────────────────────────────────┘
         │
         │ HTTP/gRPC
         ▼
┌─────────────────────────────────────────────────────────────┐
│                    OPA Server (External)                    │
│                                                             │
│  Policy Evaluation:                                         │
│   - Load policies (Rego)                                    │
│   - Evaluate input against policies                         │
│   - Return decision                                         │
└─────────────────────────────────────────────────────────────┘
```

---

## Performance Characteristics

### Latency Breakdown

| Stage | Latency | Cumulative | Notes |
|-------|---------|------------|-------|
| **SSL Termination** | 2-5 ms | 2-5 ms | kTLS or OpenSSL |
| **HTTP Parsing** | < 1 ms | 3-6 ms | llhttp parser |
| **Authorization (Cache Hit)** | < 1 ms | 4-7 ms | In-memory lookup |
| **Authorization (Cache Miss - Local OPA)** | 5-10 ms | 9-16 ms | HTTP query to localhost |
| **Authorization (Cache Miss - Remote OPA)** | 20-50 ms | 24-56 ms | Network latency |
| **Backend Selection** | < 1 ms | 5-8 ms | Load balancing algorithm |
| **Backend Connection** | 1-5 ms | 6-13 ms | TCP handshake |

**Total Overhead (Typical):**
- **Cache Hit:** 4-7 ms (< 1 ms auth)
- **Cache Miss (Local OPA):** 9-16 ms (5-10 ms auth)
- **Cache Miss (Remote OPA):** 24-56 ms (20-50 ms auth)

---

### Throughput Impact

**Baseline (No Authorization):**
- **Requests/sec:** 50,000 rps (single LoxiLB instance)
- **Latency p50:** 5 ms
- **Latency p99:** 15 ms

**With OPA Authorization (80% Cache Hit Rate):**
- **Requests/sec:** 47,500 rps (5% reduction)
- **Latency p50:** 6 ms (+1 ms)
- **Latency p99:** 20 ms (+5 ms)

**Impact:**
- **Throughput:** 5% reduction (acceptable)
- **Latency:** +1 ms p50, +5 ms p99 (acceptable)

---

### Cache Performance

**Cache Hit Rate Analysis:**

| Workload Type | Cache Hit Rate | Notes |
|---------------|----------------|-------|
| **Session-Based (JWT tokens)** | 85-95% | Same user, same endpoints |
| **Public API (No Auth)** | 70-80% | Same endpoints, different IPs |
| **Dynamic Policies (Frequent Changes)** | 40-60% | Cache invalidation |
| **Single-Request Bursts** | 0-20% | No repeated requests |

**Optimal Configuration:**
- **Cache TTL:** 30 seconds (balance freshness vs performance)
- **Cache Size:** 10,000 entries (~100 MB)
- **Eviction:** LRU (Least Recently Used)

---

## Scalability Considerations

### Horizontal Scaling

**LoxiLB Scaling:**
- Deploy multiple LoxiLB instances (DaemonSet, Deployment)
- Each instance has independent policy cache
- No shared state between instances

**OPA Scaling:**
- Deploy OPA as Deployment with multiple replicas
- Use Kubernetes Service for load balancing
- Share policies via OPA Bundle API

```
┌─────────────┐  ┌─────────────┐  ┌─────────────┐
│  LoxiLB-1   │  │  LoxiLB-2   │  │  LoxiLB-3   │
│  (Cache)    │  │  (Cache)    │  │  (Cache)    │
└──────┬──────┘  └──────┬──────┘  └──────┬──────┘
       │                │                │
       └────────────────┼────────────────┘
                        │
                        ▼
               ┌─────────────────┐
               │ OPA Service     │
               │ (LoadBalancer)  │
               └─────────────────┘
                        │
       ┌────────────────┼────────────────┐
       ▼                ▼                ▼
┌─────────────┐  ┌─────────────┐  ┌─────────────┐
│  OPA-1      │  │  OPA-2      │  │  OPA-3      │
└─────────────┘  └─────────────┘  └─────────────┘
```

**Scaling Limits:**
- **LoxiLB:** 100+ instances (Kubernetes cluster size)
- **OPA:** 10-50 replicas (sufficient for 1M rps)

---

### Policy Distribution

**OPA Bundle API:**
- Policies stored in Git repository
- OPA polls bundle server for updates
- Zero-downtime policy updates

```
┌─────────────────┐
│  Git Repository │
│  (Policies)     │
└────────┬────────┘
         │
         │ Push
         ▼
┌─────────────────┐
│  Bundle Server  │
│  (HTTP Server)  │
└────────┬────────┘
         │
         │ Poll (every 30s)
         ▼
┌─────────────────┐
│  OPA Instances  │
│  (Auto-reload)  │
└─────────────────┘
```

---

## Security Architecture

### Defense-in-Depth Layers

**Layer 1: Network (L4 eBPF Firewall)**
- **Function:** IP/Port filtering, DDoS protection
- **Latency:** 1-5 μs
- **Threats Mitigated:** Network floods, port scans, IP blocklists

**Layer 2: AI Security (LlamaFirewall)**
- **Function:** Prompt injection detection, jailbreak prevention
- **Latency:** ~50 ms
- **Threats Mitigated:** AI-specific attacks

**Layer 3: Authorization (OPA L7 - THIS DESIGN)**
- **Function:** Application-level access control
- **Latency:** < 10 ms
- **Threats Mitigated:** Unauthorized API access, privilege escalation

**Layer 4: Data Protection (Presidio)**
- **Function:** PII detection and masking
- **Latency:** ~20 ms
- **Threats Mitigated:** Sensitive data leakage

---

### Threat Model

**Threat 1: Unauthorized API Access**
- **Attack:** User attempts to access admin endpoint without admin role
- **Mitigation:** OPA policy checks JWT role claim
- **Result:** 403 Forbidden

**Threat 2: Token Theft**
- **Attack:** Stolen JWT token used by attacker
- **Mitigation:** OPA validates token signature, expiration, revocation list
- **Result:** 401 Unauthorized

**Threat 3: Policy Bypass**
- **Attack:** Attacker crafts request to bypass authorization
- **Mitigation:** Fail-closed behavior (deny on error), comprehensive logging
- **Result:** 403 Forbidden or 500 Internal Error

**Threat 4: OPA Server Compromise**
- **Attack:** Attacker gains access to OPA server
- **Mitigation:** Network isolation, authentication, audit logging
- **Result:** Incident detection and response

---

## Next Steps

### For Implementation Details
- Review **OPA_L7_COMPONENTS.md** for component specifications
- Review **OPA_L7_INTEGRATION_POINTS.md** for code modifications

### For API Specifications
- Review **OPA_L7_API_SPECIFICATIONS.md** for OPA input/output formats

### For Deployment
- Review **OPA_L7_DEPLOYMENT.md** for Kubernetes manifests

---

**Last Updated:** 2026-01-12
**Next Review:** 2026-04-12
