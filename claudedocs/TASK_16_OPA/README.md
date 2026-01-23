# OPA Integration with LoxiLB - Documentation Index

## Overview

This directory contains comprehensive documentation for integrating Open Policy Agent (OPA) with LoxiLB for both L4 (network layer) and L7 (application layer) policy enforcement.

---

## Document Structure

### 1. **OPA_INTEGRATION_ANALYSIS.md**
**Purpose:** Initial technical analysis of OPA integration options

**Contents:**
- OPA architecture overview
- REST API vs gRPC comparison
- Integration approach recommendations
- Technical feasibility assessment

**When to Read:** First document - understanding OPA capabilities and integration methods

---

### 2. **OPA_L7_INTEGRATION_SCENARIO.md**
**Purpose:** Active mode L7 request-time authorization

**Contents:**
- L7 active mode architecture (per-request policy evaluation)
- Zero Trust Network Access (ZTNA) scenarios
- Multi-tenant SaaS platform example
- Defense-in-depth security layers
- Complete request flow with code examples

**Use Case:** Request-time authorization for API endpoints, user authentication, attribute-based access control (ABAC)

**Key Pattern:**
```
HTTP Request → LlamaFirewall (AI scan) → OPA (authorize) → Presidio (PII) → Backend
```

---

### 3. **OPA_L4_INTEGRATION_SCENARIO.md**
**Purpose:** Passive mode L4 pre-deployed network policies

**Contents:**
- L4 passive mode architecture (pre-deployed eBPF rules)
- IP-based allowlist/blocklist scenarios
- Port-level access control
- Time-based network access
- Policy Watcher component design

**Use Case:** Network-level filtering before L7 processing, IP allowlists, office network restrictions, maintenance windows

**Key Pattern:**
```
OPA Policy → Policy Watcher (sync every 30s) → LoxiLB eBPF Firewall
```

---

### 4. **OPA_POLICY_WATCHER_DESIGN.md**
**Purpose:** Complete implementation design for Policy Watcher component

**Contents:**
- Component architecture (PolicyFetcher, RuleNormalizer, StateDiffer, RuleApplier, RuleCache, CircuitBreaker)
- Data flow and sequence diagrams
- API specifications (OPA input, LoxiLB output, metrics)
- Deployment architecture (Kubernetes manifests)
- Error handling and resilience patterns
- Performance characteristics (latency, throughput, resource usage)
- Security considerations and threat model
- Operational guide (startup, monitoring, troubleshooting)
- Testing strategy (unit, integration, e2e, performance)
- 4-phase migration plan

**When to Read:** Before implementing Policy Watcher - complete technical specification

**Key Sections:**
- Section 3: Component Design (7 components with full code)
- Section 7: Error Handling (4 failure scenarios)
- Section 11: Testing Strategy (comprehensive test plans)

---

### 5. **OPA_KUBERNETES_INTEGRATION.md** ⭐ NEW
**Purpose:** Kubernetes-native policy control using K8s abstractions

**Contents:**
- **Architecture Overview:** Why OPA does K8s → IP translation (Approach 2)
- **K8s → IP Translation Examples:**
  - Service-based policies (service=api → ClusterIP)
  - Namespace-based policies (namespace=prod → Pod IPs)
  - Label-based policies (app=frontend → Pod IPs)
  - Deployment-based policies (deployment=web → Pod IPs)
- **OPA Kubernetes Client Setup:**
  - RBAC configuration (ServiceAccount, ClusterRole, ClusterRoleBinding)
  - OPA deployment with K8s API access
  - OPA configuration for K8s client
- **Complete Policy Examples:**
  - Service-based access control (Rego code)
  - Namespace isolation (Rego code)
  - Label-based microservices (Rego code)
  - Deployment-based access control (Rego code)
- **5 Complete Test Cases:**
  - Test Case 1: Service-based policy (with bash script)
  - Test Case 2: Namespace isolation (with traffic tests)
  - Test Case 3: Label-based microservices (with verification)
  - Test Case 4: Dynamic Pod scaling (before/after scaling)
  - Test Case 5: Multi-namespace service mesh (complex topology)
- **Deployment Guide:** Step-by-step Kubernetes deployment
- **Troubleshooting:** Common issues and solutions
- **Best Practices:** Policy organization, performance optimization, testing strategy

**When to Read:** When you want to write policies using Kubernetes abstractions instead of raw IPs

**Key Insight:**
```
❌ OLD: Write policies with hardcoded IPs like "10.100.1.10"
✅ NEW: Write policies with K8s abstractions like "service=api in namespace=prod"

OPA queries K8s API → Resolves to IPs → Returns IP-based rules → Watcher deploys
```

---

## Quick Reference

### Which Document to Read?

| Your Question | Read This Document |
|---------------|-------------------|
| "Can we use OPA with LoxiLB?" | OPA_INTEGRATION_ANALYSIS.md |
| "How do I authorize API requests?" | OPA_L7_INTEGRATION_SCENARIO.md |
| "How do I block IPs at network layer?" | OPA_L4_INTEGRATION_SCENARIO.md |
| "How do I implement Policy Watcher?" | OPA_POLICY_WATCHER_DESIGN.md |
| "How do I use K8s Services/Namespaces in policies?" | **OPA_KUBERNETES_INTEGRATION.md** ⭐ |

---

## Architecture Decision: Approach 2 (Recommended)

### The Challenge
Kubernetes users want to write policies using familiar K8s abstractions:
- `allow traffic to service=api in namespace=prod`
- `block traffic from deployment=untrusted`
- `isolate namespace=finance`

But LoxiLB's eBPF firewall operates at **L4 (IP/Port level)**, not K8s abstractions.

### Two Approaches Compared

**Approach 1: Kubernetes-Aware Watcher ❌**
```
OPA (K8s labels) → Watcher queries K8s API → Resolves to IPs → LoxiLB
```
- ❌ Watcher becomes complex (needs K8s client)
- ❌ More failure points (K8s API dependency)
- ❌ Harder to test (requires K8s cluster)

**Approach 2: OPA Does Translation ✅ (RECOMMENDED)**
```
OPA (queries K8s API internally) → Returns IPs → Watcher → LoxiLB
```
- ✅ **Watcher stays simple** (no K8s knowledge)
- ✅ **Separation of concerns** (policy logic in OPA, enforcement in Watcher)
- ✅ **Easier testing** (Watcher just tests IP-based rules)
- ✅ **OPA is designed for this** (can query external APIs)

### Decision: Use Approach 2

**What This Means:**
1. ✅ **Policy Watcher does NOT need changes** (already IP-based)
2. ✅ **Write smarter OPA policies** that query K8s API
3. ✅ **OPA returns resolved IP-based rules** to Watcher
4. ✅ **Full K8s integration guide** in OPA_KUBERNETES_INTEGRATION.md

---

## Example: Service-Based Policy

### User Intent
```
"Allow traffic to service=api in namespace=prod"
```

### Kubernetes Resource
```yaml
apiVersion: v1
kind: Service
metadata:
  name: api
  namespace: prod
spec:
  clusterIP: 10.100.1.10
  ports:
  - port: 8080
```

### OPA Policy (Rego)
```rego
package loxilb.l4

# Query K8s API for service
service := kubernetes.services["prod"]["api"]

firewall_access_rules[rule] {
    rule := {
        "sourceIP": "0.0.0.0/0",
        "destinationIP": service.spec.clusterIP,  # Resolves to 10.100.1.10
        "minDestinationPort": 8080,
        "action": "allow"
    }
}
```

### OPA Output (What Watcher Receives)
```json
{
  "result": {
    "l4": {
      "firewall_access_rules": [
        {
          "sourceIP": "0.0.0.0/0",
          "destinationIP": "10.100.1.10",
          "minDestinationPort": 8080,
          "action": "allow"
        }
      ]
    }
  }
}
```

### LoxiLB Firewall Rule (eBPF)
```
Source: 0.0.0.0/0 → Destination: 10.100.1.10:8080 → Action: ALLOW
```

---

## Test Cases Overview

### OPA_POLICY_WATCHER_DESIGN.md Test Cases
1. **Unit Tests** - Component-level testing (PolicyFetcher, RuleNormalizer, etc.)
2. **Integration Tests** - End-to-end sync workflow
3. **Performance Tests** - Benchmarks for sync cycles
4. **E2E Tests (Kubernetes)** - Basic IP-based testing in K8s cluster

### OPA_KUBERNETES_INTEGRATION.md Test Cases ⭐ NEW
1. **Test Case 1: Service-Based Policy**
   - Verify OPA resolves Service → ClusterIP
   - Deploy service, query OPA, verify firewall rules

2. **Test Case 2: Namespace Isolation**
   - Verify namespace → Pod IP aggregation
   - Test internal traffic allowed, external blocked

3. **Test Case 3: Label-Based Microservices**
   - Verify label selector → Pod IP resolution
   - Test frontend → backend communication

4. **Test Case 4: Dynamic Pod Scaling**
   - Verify policies adapt when Pods scale up/down
   - Test before/after scaling (2 → 3 replicas)

5. **Test Case 5: Multi-Namespace Service Mesh**
   - Complex scenario with multiple namespaces
   - Test service mesh topology (frontend → backend → database)

**All test cases include:**
- ✅ Complete Kubernetes manifests
- ✅ OPA Rego policy code
- ✅ Bash test scripts
- ✅ Expected results and verification steps

---

## Deployment Steps

### Quick Start (Approach 2)

```bash
# 1. Deploy OPA with Kubernetes RBAC
kubectl apply -f opa-deployment.yaml  # See OPA_KUBERNETES_INTEGRATION.md

# 2. Deploy OPA policies (ConfigMap)
kubectl apply -f opa-policies.yaml

# 3. Enable LoxiLB Policy Watcher (no changes to code)
kubectl set env daemonset/loxilb -n kube-system \
  OPA_PASSIVE_MODE=true \
  OPA_URL=http://opa.loxilb-system.svc.cluster.local:8181

# 4. Verify
kubectl logs -n kube-system -l app=loxilb | grep "OPA-Watcher"
```

---

## Key Benefits

### For Developers
- ✅ Write policies in familiar Kubernetes terms (Service, Namespace, Labels)
- ✅ No need to track Pod IPs manually
- ✅ Policies adapt automatically when Pods scale

### For Operations
- ✅ GitOps-ready (policies in version control)
- ✅ Declarative policy management
- ✅ Centralized control (single source of truth)

### For Security
- ✅ Network-level enforcement (L4 eBPF fast-path)
- ✅ Defense-in-depth (L4 + L7 combined)
- ✅ Zero Trust architecture

---

## Performance Characteristics

| Metric | Value |
|--------|-------|
| OPA K8s API query | 5-20ms |
| Policy evaluation | 1-5ms |
| Watcher sync interval | 30s (configurable) |
| eBPF filtering latency | 1-5μs |
| Rules per sync | Up to 1000 |

---

## Support Matrix

### Kubernetes Abstractions Supported
- ✅ **Services** (ClusterIP, ExternalIP)
- ✅ **Namespaces** (Pod IP aggregation)
- ✅ **Labels** (Label selectors)
- ✅ **Deployments** (Pod selector matching)
- ✅ **StatefulSets** (Pod selector matching)
- ⚠️ **NetworkPolicies** (reference only, not direct translation)

### L4 Rule Types Supported
- ✅ Source/Destination IP (CIDR notation)
- ✅ Source/Destination Port (ranges)
- ✅ Protocol (TCP, UDP, SCTP, Any)
- ✅ Action (Allow, Drop)
- ✅ Preference (priority)

---

## Troubleshooting

### Common Issues

**Issue 1: OPA cannot access Kubernetes API**
```
Error: "Unauthorized" in OPA logs
Solution: Check RBAC (ServiceAccount, ClusterRoleBinding)
See: OPA_KUBERNETES_INTEGRATION.md § Troubleshooting
```

**Issue 2: Policies not resolving IPs**
```
Error: Empty result from OPA
Solution: Test policy syntax with `opa eval`
See: OPA_KUBERNETES_INTEGRATION.md § Troubleshooting
```

**Issue 3: Rules not adapting to Pod scaling**
```
Error: Scaled deployment, rules not updated
Solution: Wait for sync interval (30s) or restart watcher
See: OPA_KUBERNETES_INTEGRATION.md § Troubleshooting
```

---

## Next Steps

### For Implementation
1. ✅ Read **OPA_POLICY_WATCHER_DESIGN.md** (understand Watcher architecture)
2. ✅ Read **OPA_KUBERNETES_INTEGRATION.md** (understand K8s integration)
3. ✅ Deploy OPA with RBAC (follow Deployment Guide)
4. ✅ Write your first K8s-aware policy (use examples)
5. ✅ Run test cases (validate end-to-end)

### For Testing
1. ✅ Run Test Case 1 (Service-based policy)
2. ✅ Run Test Case 4 (Dynamic scaling)
3. ✅ Run Test Case 5 (Service mesh)
4. ✅ Write custom test for your use case

### For Production
1. ✅ Follow 4-phase migration plan (OPA_POLICY_WATCHER_DESIGN.md § Migration Path)
2. ✅ Set up monitoring (Prometheus metrics)
3. ✅ Configure alerting (circuit breaker, sync failures)
4. ✅ Create runbooks (operational guide)

---

## Document Metadata

| Document | Version | Last Updated | Lines |
|----------|---------|--------------|-------|
| OPA_INTEGRATION_ANALYSIS.md | 1.0 | 2026-01-12 | ~500 |
| OPA_L7_INTEGRATION_SCENARIO.md | 1.0 | 2026-01-12 | ~800 |
| OPA_L4_INTEGRATION_SCENARIO.md | 1.0 | 2026-01-12 | ~600 |
| OPA_POLICY_WATCHER_DESIGN.md | 1.0 | 2026-01-12 | ~1,619 |
| **OPA_KUBERNETES_INTEGRATION.md** | **1.0** | **2026-01-12** | **~1,800** ⭐ |

**Total Documentation:** ~5,319 lines of comprehensive technical specifications

---

## Contributors

- LoxiLB Development Team
- OPA Integration Workgroup

**Questions or Feedback:**
- Create issue in GitHub repository
- Contact: [team-email]

---

**Last Updated:** 2026-01-12
**Next Review:** 2026-04-12 (Quarterly)
