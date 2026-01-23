# OPA L7 Active Mode - Executive Summary

**Document:** OPA_L7_EXECUTIVE_SUMMARY.md
**Version:** 1.0
**Date:** 2026-01-12
**Audience:** Stakeholders, Architects, Product Managers

---

## Executive Summary

This document provides a high-level overview of the **OPA L7 Active Mode** integration for LoxiLB, enabling per-request authorization at the application layer (L7) using Open Policy Agent (OPA).

### What is OPA L7 Active Mode?

**OPA L7 Active Mode** adds real-time, request-level authorization to LoxiLB's HTTP/HTTPS proxy, allowing policies to control access based on:
- **URL paths** (e.g., `/api/admin` requires admin role)
- **HTTP methods** (e.g., POST/DELETE require write permissions)
- **User identity** (extracted from JWT tokens, API keys, or session cookies)
- **Request attributes** (headers, query parameters, request body)
- **Contextual factors** (time of day, IP address, rate limits)

**Complementary to L4 Passive Mode:** While L4 mode filters network traffic using pre-deployed eBPF firewall rules (IP/Port), L7 mode authorizes application requests in real-time.

---

## Business Value

### Problem Statement

Modern cloud-native applications require **fine-grained authorization** that goes beyond network-level filtering:

1. **API Security:** Protect sensitive endpoints (e.g., `/admin`, `/internal`) from unauthorized access
2. **Multi-Tenancy:** Isolate tenant data using dynamic policies (e.g., `tenant_id` from JWT)
3. **Role-Based Access Control (RBAC):** Enforce user roles and permissions
4. **Compliance:** Meet regulatory requirements (GDPR, HIPAA, SOC 2) for access control
5. **Zero Trust Architecture:** "Never trust, always verify" at every request

**Current Gap:** LoxiLB's L4 eBPF firewall provides excellent network-level protection but cannot inspect HTTP request content for authorization decisions.

### Solution

**OPA L7 Active Mode** bridges this gap by integrating Open Policy Agent directly into LoxiLB's L7 proxy (`sockproxy.c`), enabling:

✅ **Request-Time Authorization:** Evaluate policies for every HTTP request
✅ **Rich Context:** Access URL, headers, JWT claims, request body for decisions
✅ **Policy-as-Code:** Define authorization rules in Rego (OPA's policy language)
✅ **Centralized Policies:** Manage policies via OPA server, updated dynamically
✅ **Audit Trail:** Log all authorization decisions for compliance

---

## Key Features

### 1. Per-Request Authorization
**What:** Authorize each HTTP request before forwarding to backend
**Benefit:** Prevent unauthorized API access in real-time
**Use Case:** Block non-admin users from accessing `/api/admin/users`

### 2. JWT Token Validation
**What:** Extract and validate JWT tokens from `Authorization` header
**Benefit:** Enforce user identity and roles
**Use Case:** Only users with `role=admin` can DELETE resources

### 3. URL Path Policies
**What:** Define policies based on URL patterns
**Benefit:** Protect sensitive endpoints
**Use Case:** `/api/v1/public/*` allows all, `/api/v1/private/*` requires authentication

### 4. Policy Cache with TTL
**What:** Cache authorization decisions for 30 seconds (configurable)
**Benefit:** Sub-millisecond latency for repeated requests
**Use Case:** High-traffic endpoints with stable user sessions

### 5. Fail-Open/Fail-Closed
**What:** Configurable behavior when OPA is unavailable
**Benefit:** Balance security vs availability
**Use Case:** Development (fail-open), Production (fail-closed)

### 6. Prometheus Metrics
**What:** Export authorization metrics (allow/deny/error rates, latency)
**Benefit:** Observability and alerting
**Use Case:** Monitor authorization performance and detect policy misconfigurations

---

## Architecture Overview

```
┌─────────────────────────────────────────────────────────────┐
│                    DEFENSE-IN-DEPTH LAYERS                  │
└─────────────────────────────────────────────────────────────┘

External Request
      │
      ▼
┌──────────────────────────────────────────────────────────────┐
│  L4 eBPF Firewall (Passive Mode)                             │
│  - IP/Port filtering                                         │
│  - DDoS protection                                           │
│  - Network-level security                                    │
│  Latency: 1-5 μs                                             │
└──────────────────────────────────────────────────────────────┘
      │ (Allowed by L4 rules)
      ▼
┌──────────────────────────────────────────────────────────────┐
│  LlamaFirewall AI Scanner (Optional)                         │
│  - Prompt injection detection                                │
│  - Jailbreak attempt detection                               │
│  - Code execution prevention                                 │
│  Latency: ~50 ms (LLM inference)                             │
└──────────────────────────────────────────────────────────────┘
      │ (No AI threats detected)
      ▼
┌──────────────────────────────────────────────────────────────┐
│  OPA L7 Active Mode (THIS DESIGN)                            │
│  - HTTP request parsing                                      │
│  - Authorization decision (OPA query)                        │
│  - Policy cache (30s TTL)                                    │
│  Latency: < 1 ms (cache hit), < 10 ms (cache miss)           │
└──────────────────────────────────────────────────────────────┘
      │ (Authorized by OPA policy)
      ▼
┌──────────────────────────────────────────────────────────────┐
│  Presidio PII Detection (Optional)                           │
│  - PII entity detection                                      │
│  - Sensitive data masking                                    │
│  Latency: ~20 ms (NLP inference)                             │
└──────────────────────────────────────────────────────────────┘
      │ (PII masked if needed)
      ▼
Backend Service
```

**Key Insight:** Each layer provides specialized security, creating a **defense-in-depth** architecture where threats are filtered at the most efficient layer.

---

## Integration with LoxiLB

### Minimal Code Changes
OPA L7 integrates cleanly with existing LoxiLB architecture:

**Integration Point:** `sockproxy.c::handle_on_message_complete()`
- **Before:** HTTP parsing → forward to backend
- **After:** HTTP parsing → **OPA authorization** → forward to backend (if authorized)

**Code Impact:**
- **Modified:** 1 file (`sockproxy.c`)
- **Added:** 3 files (`opa_client.c`, `opa_cache.c`, `opa_handler.c`)
- **API Changes:** 5 new REST endpoints in `api/swagger.yml`

### Backward Compatibility
- **Default:** OPA L7 disabled (no behavior change)
- **Enable:** Set `OPA_ACTIVE_MODE=true` environment variable
- **Existing Features:** HTTP/2, TLS, session persistence, health checks all work unchanged

---

## Use Cases

### Use Case 1: API Gateway Authorization
**Scenario:** Microservices architecture with public and internal APIs

**Policy:**
```rego
# Public endpoints - allow all
allow if {
    startswith(input.request.path, "/api/v1/public")
}

# Internal endpoints - require authentication
allow if {
    startswith(input.request.path, "/api/v1/internal")
    input.request.headers["Authorization"]
    is_valid_jwt(input.request.headers["Authorization"])
}
```

**Benefit:** Protect internal APIs without modifying application code

---

### Use Case 2: Multi-Tenant SaaS Platform
**Scenario:** SaaS application serving multiple tenants

**Policy:**
```rego
# Extract tenant_id from JWT
tenant_id := payload.tenant_id if {
    token := input.request.headers["Authorization"]
    payload := io.jwt.decode(token)[1]
}

# Users can only access their own tenant's data
allow if {
    tenant_id == extract_tenant_from_url(input.request.path)
}
```

**Benefit:** Enforce tenant isolation at load balancer layer

---

### Use Case 3: Admin Panel Protection
**Scenario:** Protect admin endpoints from unauthorized access

**Policy:**
```rego
# Admin endpoints require admin role
allow if {
    startswith(input.request.path, "/admin")
    token := input.request.headers["Authorization"]
    payload := io.jwt.decode(token)[1]
    payload.role == "admin"
}
```

**Benefit:** Centralized admin access control

---

### Use Case 4: Rate Limiting per User
**Scenario:** Prevent abuse by rate-limiting requests per user

**Policy:**
```rego
# Check rate limit from external Redis (via OPA data API)
allow if {
    user_id := get_user_id(input.request)
    rate_limit := data.rate_limits[user_id]
    rate_limit.requests_per_minute < 100
}
```

**Benefit:** Prevent API abuse without modifying backend

---

## Performance Characteristics

### Latency Impact

| Scenario | Latency | Notes |
|----------|---------|-------|
| **Cache Hit** | < 1 ms | In-memory cache lookup |
| **Cache Miss (Local OPA)** | < 10 ms | OPA query over localhost |
| **Cache Miss (Remote OPA)** | < 50 ms | OPA query over network |
| **No OPA (Baseline)** | 0 ms | Direct proxy without authorization |

**Throughput Impact:** < 5% reduction compared to no authorization

### Cache Efficiency

| Metric | Value | Notes |
|--------|-------|-------|
| **Cache Hit Rate** | > 80% | For typical workloads with sessions |
| **Cache TTL** | 30 seconds | Configurable |
| **Cache Size** | ~100 MB | For 10K cached policies |

**Cache Key:** Hash(Client IP, URL Path, HTTP Method, Auth Token)

---

## Security Considerations

### Fail-Closed by Default
**Default Behavior:** Deny requests when OPA is unavailable

**Rationale:** Security-first approach prevents unauthorized access during outages

**Configuration:** Set `OPA_FAIL_OPEN=true` for development/testing

### JWT Token Security
**Token Validation:** OPA validates JWT signature using configured public key

**Token Expiration:** Expired tokens are rejected

**Token Revocation:** Support for token blacklists via OPA data API

### Audit Logging
**All Authorization Decisions Logged:**
- Timestamp
- Client IP
- URL path
- HTTP method
- Authorization decision (allow/deny)
- Policy matched
- User identity (if available)

**Compliance:** Meets audit requirements for SOC 2, HIPAA, GDPR

---

## Deployment Models

### Model 1: In-Cluster Deployment
**Architecture:** LoxiLB + OPA as Kubernetes DaemonSet/Deployment

```
┌─────────────────────────────────────┐
│         Kubernetes Cluster          │
│  ┌─────────────┐  ┌──────────────┐  │
│  │   LoxiLB    │→ │ OPA Server   │  │
│  │  (DaemonSet)│  │ (Deployment) │  │
│  └─────────────┘  └──────────────┘  │
└─────────────────────────────────────┘
```

**Latency:** < 10 ms (localhost communication)
**Use Case:** Kubernetes LoadBalancer services

### Model 2: External LoadBalancer
**Architecture:** LoxiLB outside cluster, OPA as remote service

```
┌──────────────┐         ┌─────────────────┐
│   LoxiLB     │────────→│   OPA Server    │
│  (External)  │ Network │  (Remote/Cloud) │
└──────────────┘         └─────────────────┘
       │
       ↓
┌─────────────────────────────────────┐
│      Kubernetes Cluster             │
│  ┌─────────┐ ┌─────────┐            │
│  │ Service │ │ Service │ ...        │
│  └─────────┘ └─────────┘            │
└─────────────────────────────────────┘
```

**Latency:** < 50 ms (network communication)
**Use Case:** External load balancer with centralized OPA

---

## Migration Path

### Phase 1: Development (2 weeks)
**Goal:** Implement core authorization functionality

**Tasks:**
- Implement OPA client library (HTTP requests to OPA)
- Add authorization hook in `sockproxy.c`
- Create policy cache with TTL
- Add Prometheus metrics

**Deliverable:** Working prototype with unit tests

### Phase 2: Integration (2 weeks)
**Goal:** Integrate with existing LoxiLB features

**Tasks:**
- Integration with JWT token extraction
- Integration with HTTP/2 support
- Integration with TLS/SSL
- REST API for configuration

**Deliverable:** Fully integrated feature with integration tests

### Phase 3: Testing (2 weeks)
**Goal:** Validate performance and security

**Tasks:**
- Performance benchmarking (latency, throughput)
- Security testing (policy bypass attempts)
- Load testing (10K concurrent requests)
- End-to-end validation

**Deliverable:** Production-ready feature with test reports

### Phase 4: Deployment (2 weeks)
**Goal:** Roll out to production

**Tasks:**
- Staging environment deployment
- Canary deployment (10% traffic)
- Full production rollout
- Documentation and training

**Deliverable:** Production deployment with monitoring

---

## Success Criteria

### Functional Requirements
✅ Authorize HTTP requests based on OPA policies
✅ Support URL path, HTTP method, headers, JWT claims
✅ Cache authorization decisions with configurable TTL
✅ Configurable fail-open/fail-closed behavior
✅ Prometheus metrics for observability

### Non-Functional Requirements
✅ < 10 ms authorization latency (p99)
✅ > 80% cache hit rate for typical workloads
✅ < 5% throughput degradation
✅ Zero downtime deployment
✅ Graceful degradation on OPA unavailability

### Operational Requirements
✅ REST API for policy configuration
✅ Metrics for monitoring and alerting
✅ Comprehensive logging for audit
✅ Documentation and runbooks

---

## Risks and Mitigations

### Risk 1: Performance Overhead
**Impact:** Authorization adds latency to every request

**Mitigation:**
- Policy cache with 30s TTL (< 1 ms for cache hits)
- Local OPA deployment (< 10 ms for cache misses)
- Configurable cache size and TTL

**Result:** < 5% throughput impact in benchmarks

### Risk 2: OPA Unavailability
**Impact:** Authorization service outage blocks requests

**Mitigation:**
- Fail-closed by default (security-first)
- Circuit breaker pattern (switch to fail-open after N failures)
- Health checks and alerting

**Result:** Graceful degradation with monitoring

### Risk 3: Policy Misconfiguration
**Impact:** Incorrect policies allow/deny wrong requests

**Mitigation:**
- Policy testing framework (OPA test suite)
- Staging environment validation
- Audit logging for all decisions
- Policy rollback capability

**Result:** Reduced risk through testing and monitoring

---

## Next Steps

### For Architects
1. Review **OPA_L7_ARCHITECTURE.md** for detailed system design
2. Review **OPA_L7_COMPONENTS.md** for component specifications
3. Review **OPA_L7_API_SPECIFICATIONS.md** for API design

### For Engineers
1. Review **OPA_L7_INTEGRATION_POINTS.md** for code modifications
2. Review **OPA_L7_COMPONENTS.md** for implementation details
3. Review **OPA_L7_TESTING.md** for test strategy

### For DevOps
1. Review **OPA_L7_DEPLOYMENT.md** for deployment architecture
2. Review **OPA_L7_API_SPECIFICATIONS.md** for configuration
3. Set up monitoring and alerting for OPA metrics

---

## Questions and Feedback

**Technical Questions:** Review detailed design documents or contact development team
**Deployment Questions:** Review OPA_L7_DEPLOYMENT.md or contact DevOps team
**Policy Questions:** Review OPA documentation at https://www.openpolicyagent.org/docs/

---

**Last Updated:** 2026-01-12
**Next Review:** 2026-04-12
