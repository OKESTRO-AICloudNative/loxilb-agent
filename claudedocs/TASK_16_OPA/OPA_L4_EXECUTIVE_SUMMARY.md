# OPA L4 Policy Watcher - Executive Summary

**Document:** OPA_L4_EXECUTIVE_SUMMARY.md
**Version:** 2.0
**Date:** 2026-01-13
**Audience:** Stakeholders, Architects, Product Managers

---

## Executive Summary

This document provides a high-level overview of the **OPA L4 Policy Watcher** (Passive Mode) for LoxiLB, enabling declarative, centralized L4 network access control through automatic synchronization of Open Policy Agent (OPA) policies to eBPF firewall rules.

---

## What is OPA L4 Policy Watcher?

**OPA L4 Policy Watcher** is a passive mode policy enforcement component that automatically translates OPA policy decisions into LoxiLB's eBPF firewall rules, providing:

- **L4 Network Filtering** (IP, Port, Protocol-based access control)
- **Declarative Policy-as-Code** (Define rules in Rego, not imperative scripts)
- **Pull-Based Synchronization** (Watcher polls OPA every 30 seconds)
- **High-Performance eBPF** (1-5 μs latency for packet filtering)
- **Centralized Policy Management** (Single source of truth for network rules)

**Complementary to L7 Active Mode:** While L7 mode authorizes individual HTTP requests in real-time, L4 mode provides network-level filtering as the first line of defense before traffic reaches the application layer.

---

## Business Value

### Problem Statement

Modern cloud-native applications require **fine-grained network access control** that goes beyond traditional firewall management:

1. **Complex Rule Management:** Manual firewall rules are error-prone and difficult to audit
2. **Lack of Centralization:** Firewall rules scattered across multiple systems and configurations
3. **Compliance Requirements:** Need auditable, version-controlled security policies (SOC 2, HIPAA, PCI-DSS)
4. **Zero Trust Architecture:** "Never trust, always verify" requires network segmentation enforcement
5. **GitOps Workflows:** Security policies should be managed as code alongside application deployments

**Current Gap:** Traditional firewall configuration requires manual rule management, lacks centralized policy enforcement, and doesn't integrate with modern GitOps workflows.

### Solution

**OPA L4 Policy Watcher** bridges this gap by:

✅ **Declarative Policy Management:** Define firewall rules in Rego policy language
✅ **Centralized Control:** Single OPA server manages policies for all LoxiLB instances
✅ **High Performance:** eBPF fast-path filtering (1-5 μs latency)
✅ **GitOps Integration:** Policies stored in Git, managed via CI/CD pipelines
✅ **Audit Trail:** All policy changes tracked in version control
✅ **Zero Trust Enforcement:** Network segmentation rules automatically deployed

---

## Key Benefits

| Benefit | Description | Business Value |
|---------|-------------|----------------|
| **Declarative Policy** | Define firewall rules in Rego, not imperative code | Reduced configuration errors, easier policy review |
| **Centralized Control** | Single source of truth for L4 policies | Simplified compliance auditing, consistent enforcement |
| **High Performance** | eBPF fast-path filtering (1-5 μs latency) | No throughput impact, production-ready performance |
| **Zero Trust** | Network-level enforcement before L7 | Defense-in-depth security architecture |
| **GitOps Ready** | Policy-as-code with version control | Audit trail, rollback capability, CI/CD integration |
| **Fail-Safe** | Circuit breaker keeps existing rules on errors | Graceful degradation, no outage from OPA failures |

---

## Key Features

### 1. Pull-Based Policy Synchronization

**What:** Watcher polls OPA every 30 seconds for updated firewall policies

**Benefit:** Simple, reliable, works with standard OPA server (no webhooks required)

**Use Case:** Network policies updated via Git → OPA reloads → Watcher syncs → eBPF rules deployed

**Configuration:**
```yaml
OPA_POLL_INTERVAL: "30s"
OPA_INITIAL_DELAY: "10s"
```

---

### 2. Circuit Breaker for OPA Unavailability

**What:** Fault tolerance pattern that prevents cascade failures when OPA is down

**Benefit:** Existing firewall rules remain active even when OPA is unavailable

**Use Case:** OPA server maintenance, network partition, OPA crashes

**Behavior:**
```
Normal (CLOSED) → 5 failures → OPEN (reject requests)
    ↑                              ↓
    └── 2 successes ← HALF_OPEN ← 60s timeout
```

---

### 3. Atomic Rule Transactions

**What:** All rule changes applied as all-or-nothing transactions

**Benefit:** Prevents partial policy deployments that could create security gaps

**Use Case:** Policy update with 100 rules → Either all 100 deployed or none

**Transaction Flow:**
```
Phase 1: DELETE old rules (cleanup)
Phase 2: ADD new rules (deployment)
Phase 3: UPDATE cache and persist state
```

---

### 4. State Persistence

**What:** Firewall rule state persisted to disk (`/var/lib/loxilb/opa_state.json`)

**Benefit:** Rules survive LoxiLB restarts without re-querying OPA

**Use Case:** Node restart, LoxiLB upgrade, OPA unavailable at startup

**Format:**
```json
{
  "10.0.0.0/8|10.100.1.10|0|0-65535|0-65535|100": {
    "rule": {...},
    "opts": {...}
  }
}
```

---

### 5. Diff-Based Synchronization

**What:** Only deploy actual rule changes (added/deleted), skip unchanged rules

**Benefit:** Minimal eBPF map updates, reduced control plane load

**Use Case:** Policy with 100 rules, 2 changed → Only 2 rules updated

**Algorithm:**
```
Current Rules: [A, B, C, D]
Desired Rules: [A, B, E, F]
Diff Result:
  - ToAdd: [E, F]
  - ToDelete: [C, D]
  - Unchanged: [A, B] (skip)
```

---

### 6. Prometheus Metrics Integration

**What:** Export policy sync metrics for monitoring and alerting

**Benefit:** Observability into policy enforcement health

**Use Case:** Alert on sync failures, monitor rule count, track latency

**Key Metrics:**
```prometheus
loxilb_opa_watcher_syncs_total{status="success|failure"}
loxilb_opa_watcher_sync_duration_seconds
loxilb_opa_firewall_rules_total{source="opa"}
loxilb_opa_circuit_breaker_state{target="opa"}
```

---

## Architecture Overview

```
┌─────────────────────────────────────────────────────────────────────┐
│                         Kubernetes Cluster                          │
├─────────────────────────────────────────────────────────────────────┤
│                                                                     │
│  ┌─────────────────┐         ┌─────────────────┐                    │
│  │   OPA Server    │         │  Policy GitOps  │                    │
│  │   (3 replicas)  │◄────────│   (ConfigMap)   │                    │
│  │   Port: 8181    │         │   Rego Policies │                    │
│  └────────┬────────┘         └─────────────────┘                    │
│           │ REST API /v1/data/loxilb/l4                             │
│           ▼                                                         │
│  ┌─────────────────────────────────────────────────────────────┐    │
│  │              OPA Policy Watcher (Go Service)                │    │
│  ├─────────────────────────────────────────────────────────────┤    │
│  │  • PolicyFetcher    - OPA HTTP client + circuit breaker     │    │
│  │  • RuleNormalizer   - JSON → LoxiLB type converter          │    │
│  │  • StateDiffer      - Rule diff calculator                  │    │
│  │  • RuleApplier      - Atomic transaction executor           │    │
│  │  • RuleCache        - In-memory + persistent state          │    │
│  └──────────────────────┬──────────────────────────────────────┘    │
│                         │ REST API POST /config/firewall            │
│                         ▼                                           │
│  ┌─────────────────────────────────────────────────────────────┐    │
│  │           LoxiLB Control Plane (pkg/loxinet)                │    │
│  │  • AddFwRule()  • DeleteFwRule()  • GetFwRules()            │    │
│  └──────────────────────┬──────────────────────────────────────┘    │
│                         │ BPF Maps Update                           │
│                         ▼                                           │
│  ┌─────────────────────────────────────────────────────────────┐    │
│  │              eBPF Data Plane (Kernel Space)                 │    │
│  │  • fw_v4_map  • fw_v6_map  • fw_stats                       │    │
│  └─────────────────────────────────────────────────────────────┘    │
│                         ↓                                           │
│                    Packet Filtering (1-5μs)                         │
└─────────────────────────────────────────────────────────────────────┘
```

**Key Insight:** Declarative policies (Rego) → Automated synchronization → High-performance eBPF enforcement.

---

## Use Cases

### Use Case 1: Office Network Allowlist

**Scenario:** Allow only office network IPs to access production API servers

**Policy:**
```rego
package loxilb.l4

office_network := "10.0.0.0/8"
prod_api := "10.100.1.10"

firewall_access_rules[rule] {
    rule := {
        "sourceIP": office_network,
        "destinationIP": prod_api,
        "protocol": 0,  # All protocols
        "action": "allow",
        "preference": 100
    }
}

default_deny_rules[rule] {
    rule := {
        "sourceIP": "0.0.0.0/0",
        "destinationIP": prod_api,
        "protocol": 0,
        "action": "drop",
        "preference": 1000
    }
}
```

**Benefit:** Centralized network access policy for all production APIs

---

### Use Case 2: Database Port Restriction

**Scenario:** Allow only application pods to access database on port 5432

**Policy:**
```rego
package loxilb.l4

app_pods := "10.200.0.0/16"
database_server := "10.100.2.10"
postgres_port := 5432

firewall_access_rules[rule] {
    rule := {
        "sourceIP": app_pods,
        "destinationIP": database_server,
        "protocol": 6,  # TCP
        "minDestinationPort": postgres_port,
        "maxDestinationPort": postgres_port,
        "action": "allow",
        "preference": 50
    }
}

default_deny_rules[rule] {
    rule := {
        "sourceIP": "0.0.0.0/0",
        "destinationIP": database_server,
        "protocol": 0,
        "action": "drop",
        "preference": 100
    }
}
```

**Benefit:** Enforce database access control at network layer

---

### Use Case 3: Time-Based SSH Access

**Scenario:** Allow admin SSH access only during Saturday maintenance windows (2-6 AM UTC)

**Policy:**
```rego
package loxilb.l4

import future.keywords.if

admin_ips := ["10.1.1.0/24"]
servers := ["10.100.3.10", "10.100.3.11"]

is_maintenance_window if {
    now := time.now_ns()
    day := time.weekday(now)
    hour := time.clock([now, "UTC"])[0]
    day == 6  # Saturday
    hour >= 2
    hour < 6  # 2 AM - 6 AM UTC
}

firewall_access_rules[rule] if {
    is_maintenance_window
    admin_ip := admin_ips[_]
    server := servers[_]
    rule := {
        "sourceIP": admin_ip,
        "destinationIP": server,
        "protocol": 6,  # TCP
        "minDestinationPort": 22,  # SSH
        "maxDestinationPort": 22,
        "action": "allow",
        "preference": 10
    }
}

default_deny_rules[rule] if {
    not is_maintenance_window
    server := servers[_]
    rule := {
        "sourceIP": "0.0.0.0/0",
        "destinationIP": server,
        "protocol": 6,
        "minDestinationPort": 22,
        "maxDestinationPort": 22,
        "action": "drop",
        "preference": 1
    }
}
```

**Benefit:** Automated time-based access control without manual rule changes

---

### Use Case 4: Multi-Region Network Segmentation

**Scenario:** Allow cross-region communication only for specific service IPs

**Policy:**
```rego
package loxilb.l4

region_us := "10.1.0.0/16"
region_eu := "10.2.0.0/16"
cross_region_services := ["10.1.5.10", "10.2.5.10"]

firewall_access_rules[rule] {
    service := cross_region_services[_]
    rule := {
        "sourceIP": region_us,
        "destinationIP": service,
        "protocol": 0,
        "action": "allow",
        "preference": 50
    }
}

firewall_access_rules[rule] {
    service := cross_region_services[_]
    rule := {
        "sourceIP": region_eu,
        "destinationIP": service,
        "protocol": 0,
        "action": "allow",
        "preference": 50
    }
}

default_deny_rules[rule] {
    rule := {
        "sourceIP": region_us,
        "destinationIP": region_eu,
        "protocol": 0,
        "action": "drop",
        "preference": 100
    }
}
```

**Benefit:** Enforce network segmentation across multiple regions

---

## Performance Characteristics

### Latency Impact

| Operation | Expected Latency | P95 Latency | P99 Latency |
|-----------|-----------------|-------------|-------------|
| **OPA HTTP request** | 5-20 ms | 50 ms | 100 ms |
| **Rule normalization** | 1-5 ms | 10 ms | 20 ms |
| **Diff calculation** | 1-5 ms | 10 ms | 20 ms |
| **LoxiLB API call (per rule)** | 5-10 ms | 20 ms | 50 ms |
| **eBPF packet filtering** | **1-5 μs** | **5 μs** | **10 μs** |
| **Total sync cycle (100 rules)** | 50-200 ms | 500 ms | 1 s |

**Key Insight:** Sync overhead only affects control plane (30s intervals). Data plane filtering remains sub-10 μs.

---

### Throughput Impact

| Metric | Value |
|--------|-------|
| **Rules synced per cycle** | Up to 1000 rules |
| **Sync cycles per hour** | 120 cycles (30s interval) |
| **Rules processed per hour** | Up to 120,000 rule operations |
| **eBPF packet throughput** | No degradation (line-rate forwarding) |

---

### Resource Usage

| Resource | Typical (Idle) | Peak (Sync) |
|----------|----------------|-------------|
| **CPU** | 10-50 m | 200 m |
| **Memory** | 50 MB | 200 MB |
| **Disk I/O** | < 1 MB/min | 10 MB/min |
| **Network** | < 10 KB/s | 100 KB/s |

---

## Security Considerations

### Threat Model

| Threat | Mitigation |
|--------|------------|
| **Malicious OPA policy** | Validate rules in RuleNormalizer (CIDR, port ranges) |
| **OPA server compromise** | mTLS + RBAC on OPA API, network policies |
| **Man-in-the-middle** | HTTPS for OPA communication (TLS certificates) |
| **Privilege escalation** | LoxiLB API internal-only (localhost/cluster) |
| **State tampering** | File permissions 0600, root-only access |
| **DoS via policy churn** | Rate limiting (30s interval minimum) |

---

### Security Best Practices

1. **Network Isolation**
   - Deploy OPA in separate namespace (`loxilb-system`)
   - Use Kubernetes NetworkPolicy to restrict access
   - Internal ClusterIP service (not exposed externally)

2. **Authentication & Authorization**
   - OPA API: Token-based auth (optional but recommended)
   - LoxiLB API: Internal localhost-only
   - State file: Root-only permissions (`chmod 600`)

3. **Policy Validation**
   - Rego policy unit tests before deployment
   - CI/CD pipeline validation (OPA test suite)
   - OPA policy linting (`opa check`)

4. **Audit Logging**
   - All sync operations logged with timestamps
   - Policy changes tracked in Git (version control)
   - Prometheus metrics for alerting on failures

---

## Comparison: L4 Passive vs L7 Active

| Aspect | L4 Passive Mode | L7 Active Mode |
|--------|-----------------|----------------|
| **Authorization Point** | Pre-deployed eBPF rules | Per-request evaluation |
| **Latency** | 1-5 μs (eBPF) | < 10 ms (OPA query + cache) |
| **Update Frequency** | 30s polling | Real-time (cache with TTL) |
| **Policy Scope** | IP, Port, Protocol | URL, Headers, JWT claims |
| **Policy Language** | Rego (OPA) | Rego (OPA) |
| **Use Case** | Network segmentation | API authorization |
| **Integration** | LoxiLB Control Plane | sockproxy.c (L7 proxy) |
| **State Storage** | eBPF maps + disk | Policy cache + disk |
| **Fail Behavior** | Keep existing rules | Fail-closed (deny) |

**Complementary Design:** Use both L4 and L7 for defense-in-depth:
1. **L4 eBPF Firewall** (1-5 μs) - Block unauthorized networks
2. **L7 OPA Authorization** (< 10 ms) - Authorize specific API requests

---

## Deployment Models

### Model 1: In-Cluster Deployment (Recommended)

**Architecture:** OPA + LoxiLB both in Kubernetes cluster

```
┌─────────────────────────────────────┐
│         Kubernetes Cluster          │
│  ┌─────────────┐  ┌──────────────┐ │
│  │   LoxiLB    │→ │ OPA Server   │ │
│  │  (DaemonSet)│  │ (Deployment) │ │
│  └─────────────┘  └──────────────┘ │
└─────────────────────────────────────┘
```

**Latency:** < 10 ms (localhost communication)
**Use Case:** Kubernetes LoadBalancer services

---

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
│  ┌─────────┐ ┌─────────┐           │
│  │ Service │ │ Service │ ...       │
│  └─────────┘ └─────────┘           │
└─────────────────────────────────────┘
```

**Latency:** < 50 ms (network communication)
**Use Case:** External load balancer with centralized OPA

---

## Migration Path

### Phase 1: Development (2 weeks)
**Goal:** Implement core watcher functionality

**Tasks:**
- Implement PolicyFetcher, CircuitBreaker
- Implement RuleNormalizer, StateDiffer
- Implement RuleApplier, RuleCache
- Implement Watcher orchestrator
- Unit tests (>80% coverage)

**Deliverable:** Working prototype with tests

---

### Phase 2: Integration (2 weeks)
**Goal:** Integrate with LoxiLB and OPA

**Tasks:**
- Integration with `pkg/loxinet/rules.go`
- REST API configuration endpoints
- Prometheus metrics integration
- Kubernetes deployment manifests
- Integration tests

**Deliverable:** Fully integrated feature

---

### Phase 3: Testing (2 weeks)
**Goal:** Validate performance and security

**Tasks:**
- Performance benchmarking (latency, throughput)
- Security testing (policy validation)
- End-to-end validation (Kubernetes cluster)
- Load testing (1000 rules, 100 sync cycles)

**Deliverable:** Production-ready feature with test reports

---

### Phase 4: Deployment (2 weeks)
**Goal:** Roll out to production

**Tasks:**
- Staging environment deployment
- Canary deployment (10% → 50% → 100%)
- Monitoring and alerting setup
- Documentation and runbooks

**Deliverable:** Production deployment with monitoring

---

## Success Criteria

### Functional Requirements
✅ Fetch firewall policies from OPA every 30 seconds
✅ Normalize OPA JSON to LoxiLB firewall rules
✅ Calculate minimal rule diffs (add/delete)
✅ Apply rule changes atomically
✅ Persist state to disk for recovery
✅ Circuit breaker for OPA unavailability

### Non-Functional Requirements
✅ < 1 second sync cycle latency (p99)
✅ < 5% CPU usage during sync
✅ < 200 MB memory footprint
✅ Zero packet loss during rule updates
✅ Graceful degradation on OPA failures

### Operational Requirements
✅ Prometheus metrics for observability
✅ Health check endpoint
✅ Comprehensive logging for debugging
✅ Documentation and deployment guides

---

## Risks and Mitigations

### Risk 1: OPA Unavailability
**Impact:** Policy updates stop, new rules not deployed

**Mitigation:**
- Circuit breaker keeps existing rules active
- High availability OPA deployment (3 replicas)
- Health checks and alerting
- State persistence for recovery

**Result:** Graceful degradation with monitoring

---

### Risk 2: Policy Misconfiguration
**Impact:** Invalid rules cause firewall failures

**Mitigation:**
- RuleNormalizer validates all rules (CIDR, ports, protocols)
- OPA policy unit tests in CI/CD
- Staging environment validation
- Audit logging for all changes

**Result:** Reduced risk through testing and validation

---

### Risk 3: State Corruption
**Impact:** Persistent state file corrupted, rules lost

**Mitigation:**
- JSON schema validation on load
- Atomic file writes (write to temp, then rename)
- Backup to previous state file
- Restore from OPA on corruption

**Result:** Automatic recovery with minimal downtime

---

## Next Steps

### For Architects
1. Review **OPA_L4_ARCHITECTURE.md** for detailed system design
2. Review **OPA_L4_COMPONENT_DESIGN.md** for component specifications
3. Review **OPA_L4_API_SPECIFICATIONS.md** for API contracts

### For Engineers
1. Review **OPA_L4_COMPONENT_DESIGN.md** for implementation details
2. Review **OPA_L4_INTEGRATION_POINTS.md** for code modifications
3. Review **OPA_L4_TESTING.md** for test strategy

### For DevOps
1. Review **OPA_L4_DEPLOYMENT.md** for deployment architecture
2. Review **OPA_L4_API_SPECIFICATIONS.md** for Rego policy examples
3. Set up monitoring and alerting for OPA metrics

---

## Questions and Feedback

**Technical Questions:** Review detailed design documents or contact development team
**Deployment Questions:** Review OPA_L4_DEPLOYMENT.md or contact DevOps team
**Policy Questions:** Review OPA documentation at https://www.openpolicyagent.org/docs/

---

**Last Updated:** 2026-01-13
**Next Review:** 2026-04-13
