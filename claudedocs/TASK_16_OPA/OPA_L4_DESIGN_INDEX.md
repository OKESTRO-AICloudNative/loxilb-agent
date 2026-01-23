# OPA L4 Policy Watcher - Design Documentation Index

**Version:** 2.0
**Date:** 2026-01-13
**Status:** Updated Design

---

## Document Purpose

This index organizes the **OPA L4 Policy Watcher** (Passive Mode) implementation design into focused, manageable documents. The L4 Policy Watcher bridges Open Policy Agent (OPA) with LoxiLB's eBPF firewall, enabling declarative L4 network access control through automatic rule synchronization.

---

## Document Structure

The design is organized into 7 focused documents to avoid token overflow and improve readability:

### 1. **OPA_L4_EXECUTIVE_SUMMARY.md**
**Audience:** Stakeholders, Architects, Product Managers
**Content:**
- Business value and problem statement
- Key benefits (Declarative Policy, Centralized Control, High Performance)
- Use cases (Network segmentation, compliance, zero-trust)
- Performance characteristics
- Comparison: L4 Passive Mode vs L7 Active Mode

### 2. **OPA_L4_ARCHITECTURE.md**
**Audience:** Architects, Senior Engineers
**Content:**
- High-level system architecture
- 4 architecture principles (Pull-based sync, Component separation, Fail-safe defaults, Atomic transactions)
- Request flow diagrams (Sync cycle, OPA query, eBPF update)
- Component interaction patterns
- Performance analysis with latency breakdown

### 3. **OPA_L4_COMPONENT_DESIGN.md**
**Audience:** Engineers, Developers
**Content:**
- 7 component specifications with Go code:
  - PolicyFetcher (OPA HTTP client + circuit breaker)
  - RuleNormalizer (JSON → LoxiLB type converter)
  - StateDiffer (Rule diff calculator)
  - RuleApplier (Atomic transaction executor)
  - RuleCache (In-memory + persistent state)
  - CircuitBreaker (Fault tolerance)
  - Watcher Orchestrator (Lifecycle manager)
- Data structures and interfaces
- Error handling patterns

### 4. **OPA_L4_INTEGRATION_POINTS.md**
**Audience:** Engineers, Implementation Team
**Content:**
- Exact code modifications needed
- Integration with `pkg/loxinet/rules.go`
- Build system changes (Makefile, Go modules)
- Environment variable configuration
- LoxiLB REST API integration (`/config/firewall`)
- Step-by-step implementation guide

### 5. **OPA_L4_API_SPECIFICATIONS.md**
**Audience:** Engineers, DevOps, Policy Authors
**Content:**
- OPA Data API specification (`/v1/data/loxilb/l4`)
- OPA input/output JSON formats
- LoxiLB Firewall API (`POST /config/firewall`, `DELETE /config/firewall`)
- Rego policy examples (5 complete policies):
  - Office network allowlist
  - Port-specific access
  - Time-based access control
  - Multi-region firewall
  - Dynamic deny rules
- Metrics API specification
- Health check endpoints

### 6. **OPA_L4_DEPLOYMENT.md**
**Audience:** DevOps Engineers, Platform Engineers, SREs
**Content:**
- Kubernetes deployment (DaemonSet + OPA Deployment)
- Complete deployment manifests (YAML)
- Configuration reference (all environment variables)
- External deployment model (Docker, systemd)
- Health checks and monitoring
- Troubleshooting guide (4 common issues)
- Production checklist

### 7. **OPA_L4_TESTING.md**
**Audience:** QA Engineers, Test Engineers, Developers
**Content:**
- Testing pyramid (60% unit, 30% integration, 10% E2E)
- Unit test specifications for all 7 components
- Integration test scenarios (End-to-end sync, Circuit breaker, State persistence)
- Performance benchmarks (Sync latency, throughput, resource usage)
- E2E test scripts (Kubernetes test environment)
- CI/CD integration (GitHub Actions workflow)
- Test data fixtures (Mock OPA responses, test policies)

---

## Document Relationships

```
OPA_L4_DESIGN_INDEX.md (this file)
    │
    ├─→ OPA_L4_EXECUTIVE_SUMMARY.md
    │   └─→ Business case, Use cases, Performance overview
    │
    ├─→ OPA_L4_ARCHITECTURE.md
    │   └─→ System design, Principles, Request flows
    │
    ├─→ OPA_L4_COMPONENT_DESIGN.md
    │   └─→ 7 component specifications with Go code
    │
    ├─→ OPA_L4_INTEGRATION_POINTS.md
    │   └─→ Code modifications, Build system, Implementation guide
    │
    ├─→ OPA_L4_API_SPECIFICATIONS.md
    │   └─→ OPA API, LoxiLB API, Rego policies, Metrics
    │
    ├─→ OPA_L4_DEPLOYMENT.md
    │   └─→ Kubernetes deployment, Configuration, Troubleshooting
    │
    └─→ OPA_L4_TESTING.md
        └─→ Test strategy, Unit/Integration/E2E tests, CI/CD
```

---

## Reading Guide

### For Quick Overview
1. **OPA_L4_EXECUTIVE_SUMMARY.md** - Understand business value and features

### For Architecture Understanding
1. **OPA_L4_EXECUTIVE_SUMMARY.md** - Business context
2. **OPA_L4_ARCHITECTURE.md** - System design and principles

### For Implementation
1. **OPA_L4_ARCHITECTURE.md** - System design
2. **OPA_L4_COMPONENT_DESIGN.md** - Component specifications
3. **OPA_L4_INTEGRATION_POINTS.md** - Code modifications
4. **OPA_L4_API_SPECIFICATIONS.md** - API contracts
5. **OPA_L4_TESTING.md** - Test requirements

### For Deployment
1. **OPA_L4_DEPLOYMENT.md** - Deployment guide
2. **OPA_L4_API_SPECIFICATIONS.md** - Configuration reference

### For Policy Authors
1. **OPA_L4_API_SPECIFICATIONS.md** - Rego policy examples and API formats

### For QA/Testing
1. **OPA_L4_TESTING.md** - Complete testing strategy

---

## Key Concepts

### OPA L4 Policy Watcher (Passive Mode)
**Definition:** A pull-based synchronization service that queries OPA for L4 firewall policies and automatically deploys them to LoxiLB's eBPF data plane.

**Key Characteristics:**
- **Passive Mode:** Pre-deployed eBPF rules (vs active per-request evaluation)
- **Pull-Based:** Watcher polls OPA every 30s (vs push-based webhooks)
- **Declarative:** Define firewall rules in Rego policy language
- **High Performance:** eBPF fast-path filtering (1-5μs latency)

### Architecture Patterns

**Component Separation:**
```
PolicyFetcher → RuleNormalizer → StateDiffer → RuleApplier → RuleCache
```

**Sync Cycle Flow:**
```
Fetch OPA → Normalize Rules → Calculate Diff → Apply Changes → Update Cache → Persist State
```

**Error Handling:**
- Circuit breaker for OPA unavailability
- Fail-safe: Keep existing rules on errors
- Atomic transactions: All-or-nothing rule changes

---

## Comparison: L4 vs L7 Modes

| Aspect | L4 Passive Mode | L7 Active Mode |
|--------|-----------------|----------------|
| **Authorization Point** | Pre-deployed eBPF rules | Per-request evaluation |
| **Latency** | 1-5 μs (eBPF) | < 10 ms (OPA query) |
| **Update Frequency** | 30s polling | Real-time |
| **Policy Language** | Rego (OPA) | Rego (OPA) |
| **Use Case** | Network segmentation | API authorization |
| **Integration** | LoxiLB Control Plane | sockproxy.c (L7 proxy) |
| **State** | eBPF maps | Policy cache + OPA |

**Complementary Design:** L4 provides network-level filtering (first defense layer), L7 provides application-level authorization (second defense layer).

---

## Prerequisites

**Knowledge Requirements:**
- Go programming (component implementation)
- Rego policy language (OPA policies)
- Kubernetes concepts (deployment)
- eBPF fundamentals (data plane)
- REST API design (integration)

**System Requirements:**
- Kubernetes 1.19+ or standalone Linux
- OPA 0.45.0+
- LoxiLB with eBPF firewall support
- Go 1.23.0+ (for building)

---

## Related Documentation

### External References
- **OPA Documentation:** https://www.openpolicyagent.org/docs/
- **OPA REST API:** https://www.openpolicyagent.org/docs/latest/rest-api/
- **Circuit Breaker Pattern:** https://martinfowler.com/bliki/CircuitBreaker.html

### LoxiLB Internal Documentation
- **OPA L7 Active Mode:** See `OPA_L7_DESIGN_INDEX.md` for complementary L7 authorization
- **LoxiLB Firewall API:** `api/swagger.yml`
- **LoxiLB Rules Implementation:** `pkg/loxinet/rules.go`
- **eBPF Data Plane:** `loxilb-ebpf/kernel/`

---

## Document Evolution

### Version History

| Version | Date | Changes |
|---------|------|---------|
| 1.0 | 2026-01-12 | Initial monolithic design document |
| 2.0 | 2026-01-13 | Restructured into 7 focused documents |

### Maintenance Schedule
- **Monthly Review:** Update implementation status and lessons learned
- **Quarterly Review:** Revise architecture based on production feedback
- **Version Updates:** Follow semantic versioning for major design changes

---

## Quick Navigation

**Start Here:**
- New to OPA L4? → [OPA_L4_EXECUTIVE_SUMMARY.md](OPA_L4_EXECUTIVE_SUMMARY.md)
- Ready to implement? → [OPA_L4_COMPONENT_DESIGN.md](OPA_L4_COMPONENT_DESIGN.md)
- Need to deploy? → [OPA_L4_DEPLOYMENT.md](OPA_L4_DEPLOYMENT.md)
- Writing policies? → [OPA_L4_API_SPECIFICATIONS.md](OPA_L4_API_SPECIFICATIONS.md)

**Feedback:**
- Technical questions: Contact LoxiLB development team
- Documentation improvements: Submit PR with updates
- Bug reports: File issue in LoxiLB repository

---

**Last Updated:** 2026-01-13
**Next Review:** 2026-04-13
