# OPA L7 Active Mode Implementation Design - Document Index

**Version:** 1.0
**Date:** 2026-01-12
**Status:** Design Phase

---

## Overview

This directory contains the complete implementation design for OPA L7 Active Mode integration with LoxiLB. The design has been split into multiple focused documents to ensure clarity and maintainability.

**Integration Mode:** L7 Active Mode (Per-Request Authorization)
**Complementary to:** L4 Passive Mode (OPA_L4_POLICY_WATCHER_DESIGN.md)

---

## Document Structure

### 1. **OPA_L7_EXECUTIVE_SUMMARY.md**
**Purpose:** High-level overview and strategic context

**Contents:**
- Business case for L7 authorization
- Key features and benefits
- Integration with existing architecture
- Success criteria and KPIs

**Audience:** Stakeholders, architects, product managers

---

### 2. **OPA_L7_ARCHITECTURE.md**
**Purpose:** System architecture and design principles

**Contents:**
- Active mode architecture overview
- Request/response flow diagrams
- Defense-in-depth security layers
- Performance characteristics
- Scalability considerations

**Audience:** System architects, senior engineers

---

### 3. **OPA_L7_COMPONENTS.md**
**Purpose:** Detailed component design and interfaces

**Contents:**
- Authorization Handler (sockproxy.c integration)
- OPA Client Library (HTTP client for OPA queries)
- Policy Cache (low-latency caching layer)
- Metrics Collector (Prometheus integration)
- Complete component interfaces and data structures

**Audience:** Implementation engineers

---

### 4. **OPA_L7_INTEGRATION_POINTS.md**
**Purpose:** Integration with existing LoxiLB codebase

**Contents:**
- sockproxy.c hook points
- HTTP request parsing integration
- SSL/TLS context integration
- Error handling integration
- Tracing and observability integration

**Audience:** Core developers, integration engineers

---

### 5. **OPA_L7_API_SPECIFICATIONS.md**
**Purpose:** REST API and data format specifications

**Contents:**
- OPA Input Document specification (with examples)
- OPA Policy examples (Rego code)
- LoxiLB REST API extensions (swagger.yml additions)
- Configuration API
- Metrics API

**Audience:** API developers, DevOps engineers

---

### 6. **OPA_L7_DEPLOYMENT.md**
**Purpose:** Deployment architecture and operational guide

**Contents:**
- Kubernetes deployment manifests
- External LoadBalancer deployment
- Environment variable configuration
- Health checks and monitoring
- Troubleshooting guide

**Audience:** DevOps engineers, SREs

---

### 7. **OPA_L7_TESTING.md**
**Purpose:** Comprehensive testing strategy

**Contents:**
- Unit test specifications
- Integration test scenarios
- Performance test methodology
- Security test cases
- End-to-end test scripts

**Audience:** QA engineers, test automation engineers

---

## Reading Guide

### For Quick Understanding
1. Start with **OPA_L7_EXECUTIVE_SUMMARY.md** (5 min read)
2. Review **OPA_L7_ARCHITECTURE.md** for system design (10 min read)
3. Check **OPA_L7_DEPLOYMENT.md** for deployment options (5 min read)

### For Implementation
1. Read **OPA_L7_COMPONENTS.md** for detailed component design
2. Study **OPA_L7_INTEGRATION_POINTS.md** for code modifications
3. Reference **OPA_L7_API_SPECIFICATIONS.md** for data formats
4. Follow **OPA_L7_TESTING.md** for validation

### For Operations
1. Start with **OPA_L7_DEPLOYMENT.md** for deployment architecture
2. Review **OPA_L7_ARCHITECTURE.md** for system behavior
3. Reference **OPA_L7_API_SPECIFICATIONS.md** for configuration

---

## Key Design Decisions

### Decision 1: Active Mode (Per-Request Authorization)
**Rationale:** L7 authorization requires request-time context (URL, headers, JWT claims) that cannot be pre-computed like L4 rules.

**Trade-offs:**
- ✅ Dynamic authorization based on request attributes
- ✅ Support for user authentication and RBAC
- ⚠️ Latency overhead per request (mitigated by caching)

---

### Decision 2: Integration Point in sockproxy.c
**Location:** After HTTP parsing, before backend forwarding

**Rationale:**
- Full HTTP context available (URL, headers, body)
- Clean integration point with existing request flow
- Minimal code changes to core logic

**Hook Point:** `handle_on_message_complete()` → new `opa_authorize_request()`

---

### Decision 3: Policy Cache with TTL
**Design:** In-memory cache with 30-second TTL

**Rationale:**
- Reduce OPA query latency (sub-millisecond cache hits)
- Balance freshness vs performance
- Simple TTL-based invalidation

**Cache Key:** Hash(IP, URL, Method, Auth Token)

---

### Decision 4: Fail-Open vs Fail-Closed
**Default:** Fail-Closed (deny on OPA unavailable)

**Rationale:** Security-first approach for production systems

**Configuration:** Configurable via `OPA_FAIL_OPEN` environment variable

---

### Decision 5: Defense-in-Depth Integration
**Layering:** L4 eBPF Firewall → L7 OPA → Presidio PII → Backend

**Rationale:**
- Multi-layer security reduces attack surface
- L4 filters network-level threats fast
- L7 OPA handles application-level authorization
- Presidio protects sensitive data

---

## Performance Targets

| Metric | Target | Notes |
|--------|--------|-------|
| Authorization Latency (Cache Hit) | < 1 ms | In-memory cache lookup |
| Authorization Latency (Cache Miss) | < 10 ms | OPA query over localhost |
| Authorization Latency (Remote OPA) | < 50 ms | OPA query over network |
| Cache Hit Rate | > 80% | For typical workloads |
| Throughput Impact | < 5% | Compared to no authorization |
| Memory Overhead | < 100 MB | For 10K cached policies |

---

## Integration with Existing Features

### Complementary to L4 Passive Mode
- **L4 Mode:** Pre-deployed eBPF firewall rules (IP/Port filtering)
- **L7 Mode:** Request-time authorization (URL/User/Attribute-based)
- **Together:** Defense-in-depth security architecture

### Integration with LlamaFirewall
- **LlamaFirewall:** AI security scanning (prompt injection, jailbreak)
- **OPA L7:** Authorization and access control
- **Sequence:** LlamaFirewall → OPA L7 → Backend

### Integration with HTTP Tracing
- **Tracing:** W3C trace context propagation
- **OPA L7:** Authorization decision as trace annotation
- **Benefit:** End-to-end visibility including auth decisions

---

## Migration Path

### Phase 1: Development (Weeks 1-2)
- Implement core components (Authorization Handler, OPA Client)
- Add REST API extensions
- Write unit tests

### Phase 2: Integration (Weeks 3-4)
- Integrate with sockproxy.c HTTP parsing
- Add policy cache and metrics
- Integration testing

### Phase 3: Testing (Weeks 5-6)
- Performance benchmarking
- Security testing
- End-to-end validation

### Phase 4: Deployment (Weeks 7-8)
- Staging environment deployment
- Production rollout (canary → full)
- Documentation and training

---

## Success Criteria

### Functional Requirements
- ✅ Authorize HTTP requests based on OPA policies
- ✅ Support URL path, HTTP method, headers, JWT claims
- ✅ Cache authorization decisions with TTL
- ✅ Configurable fail-open/fail-closed behavior
- ✅ Prometheus metrics for authorization operations

### Non-Functional Requirements
- ✅ < 10 ms authorization latency (p99)
- ✅ > 80% cache hit rate
- ✅ < 5% throughput degradation
- ✅ Zero downtime deployment
- ✅ Graceful degradation on OPA unavailability

---

## Related Documentation

### Existing OPA Documentation
- `OPA_L4_POLICY_WATCHER_DESIGN.md` - L4 passive mode design
- `OPA_KUBERNETES_INTEGRATION.md` - K8s abstraction support
- `OPA_EXTERNAL_LB_USE_CASES.md` - External LoadBalancer scenarios

### LoxiLB Core Documentation
- `api/swagger.yml` - REST API specifications
- `loxilb-ebpf/common/sockproxy.c` - L7 proxy implementation
- `pkg/loxinet/rules.go` - Load balancer rules management

---

## Document Maintenance

**Review Cycle:** Quarterly or on major architecture changes

**Ownership:**
- **Architecture:** System Architects
- **Implementation:** Core Development Team
- **Operations:** DevOps/SRE Team

**Change Process:**
1. Propose changes via GitHub issue
2. Review by architecture team
3. Update documents and increment version
4. Communicate changes to stakeholders

---

**Last Updated:** 2026-01-12
**Next Review:** 2026-04-12
