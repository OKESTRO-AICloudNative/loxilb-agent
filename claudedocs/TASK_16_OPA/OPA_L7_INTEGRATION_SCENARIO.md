# ⏺ Zero Trust Network Access (ZTNA) with OPA + LoxiLB in Kubernetes

Let me explain a comprehensive scenario-based integration showing how OPA and LoxiLB work together to implement Zero Trust Network Access in Kubernetes environments.

---

## 🎯 Scenario: Multi-Tenant SaaS Platform on Kubernetes

### Business Context

You're running a multi-tenant SaaS platform on Kubernetes where:

* Multiple customers (tenants) share the same infrastructure
* Different roles within each tenant (admin, developer, viewer)
* Sensitive microservices require fine-grained access control
* Compliance requirements (SOC2, GDPR) mandate access auditing
* Zero Trust principle: Never trust, always verify - even internal traffic

---

## 🏗️ Architecture Overview

```text
┌─────────────────────────────────────────────────────────────────┐
│                    Kubernetes Cluster                           │
├─────────────────────────────────────────────────────────────────┤
│                                                                 │
│  ┌─────────────────┐                                            │
│  │   External      │                                            │
│  │   Client        │                                            │
│  │   (User/App)    │                                            │
│  └────────┬────────┘                                            │
│           │ HTTPS                                               │
│           ▼                                                     │
│  ┌─────────────────────────────────────┐                        │
│  │         LoxiLB (Load Balancer)      │                        │
│  │  eBPF Data Plane + Go Control Plane │                        │
│  ├─────────────────────────────────────┤                        │
│  │  • L4/L7 Load Balancing             │                        │
│  │  • High-Performance Routing         │                        │
│  │  • Security Scanning (Presidio/LFW) │◄─── Defense Layer 1    │
│  │  • JWT/OAuth2 Token Extraction      │                        │
│  └───────────┬─────────────────────────┘                        │
│              │ Policy Decision Request                          │
│              │ (HTTP/JSON)                                      │
│              ▼                                                  │
│  ┌─────────────────────────────────────┐                        │
│  │      OPA (Policy Engine)            │                        │
│  │   Running as K8s Deployment         │                        │
│  ├─────────────────────────────────────┤                        │
│  │  • Identity-based Authorization     │◄─── Defense Layer 2    │
│  │  • Context-aware Policy Evaluation  │                        │
│  │  • Rego Policy Rules                │                        │
│  │  • Tenant Isolation Logic           │                        │
│  └───────────┬─────────────────────────┘                        │
│              │ Allow/Deny Decision                              │
│              ▼                                                  │
│  ┌─────────────────────────────────────┐                        │
│  │    Backend Microservices            │                        │
│  │  • Order Service (tenant-scoped)    │                        │
│  │  • Payment Service (PCI-DSS)        │                        │
│  │  • Analytics Service (role-based)   │                        │
│  │  • Admin API (privileged access)    │                        │
│  └─────────────────────────────────────┘                        │
│                                                                 │
└─────────────────────────────────────────────────────────────────┘
```

---

## 🔐 Defense-in-Depth Layers

### Layer 1: LoxiLB Security Scanning

```
Request → Presidio (PII masking) → LlamaFirewall (threat detection)
```

* Purpose: First-line defense against attacks and data leaks
* Checks: SQL injection, XSS, PII exposure, jailbreak attempts
* Action: Block malicious requests BEFORE they reach OPA

---

### Layer 2: OPA Authorization

```
Sanitized Request → OPA Policy Evaluation → Allow/Deny
```

* Purpose: Fine-grained authorization based on identity and context
* Checks: Tenant isolation, RBAC, resource permissions, time-based rules
* Action: Enforce Zero Trust - verify every request

---

### Layer 3: Backend Service Logic

```
Authorized Request → Service Execution → Response
```

* Purpose: Business logic execution
* Assumption: Request already sanitized and authorized

---

## 📋 Example Use Cases

---

## ⏺ Use Case 1: Tenant Isolation

### Scenario

Customer A should NEVER access Customer B's data

### Request Flow

1. **Request arrives**

   ```
   GET /api/orders/12345
   Authorization: Bearer eyJhbGc...
   ```

2. **LoxiLB extracts JWT token**

   ```json
   {
     "sub": "user@customerA.com",
     "tenant_id": "customer-a",
     "role": "developer"
   }
   ```

3. **LoxiLB queries OPA**

   ```http
   POST http://opa:8181/v1/data/loxilb/orders/allow
   ```

   ```json
   {
     "input": {
       "method": "GET",
       "path": ["api", "orders", "12345"],
       "user": {
         "email": "user@customerA.com",
         "tenant_id": "customer-a",
         "role": "developer"
       },
       "resource": {
         "order_id": "12345",
         "owner_tenant": "customer-a"
       }
     }
   }
   ```

4. **OPA evaluates policy (Rego)**

   ```rego
   package loxilb.orders

   default allow = false

   allow {
     input.user.tenant_id == input.resource.owner_tenant
     input.user.role in ["developer", "admin"]
   }
   ```

5. **Forwarded to backend**

   ```
   GET /api/orders/12345 → Order Service
   ```

### Tenant Mismatch Case

```
OPA Response: {"result": false}
LoxiLB Response: 403 Forbidden
```

---

## ⏺ Use Case 2: Role-Based Access Control (RBAC)

### Rego Policy

```rego
package loxilb.rbac

import future.keywords.if
import future.keywords.in

default allow = false

allow if {
    input.user.role == "viewer"
    input.method == "GET"
    input.user.tenant_id == input.resource.owner_tenant
}

allow if {
    input.user.role == "developer"
    input.method in ["GET", "POST", "PUT"]
    input.user.tenant_id == input.resource.owner_tenant
}

allow if {
    input.user.role == "admin"
    input.user.tenant_id == input.resource.owner_tenant
}

allow if {
    input.user.role == "super-admin"
}
```

### Example Requests

| User Role | Method                 | Result  | Reason               |
| --------- | ---------------------- | ------- | -------------------- |
| viewer    | GET /api/orders/123    | ✅ Allow | Read-only access     |
| viewer    | DELETE /api/orders/123 | ❌ Deny  | No delete permission |
| developer | POST /api/orders       | ✅ Allow | Create permission    |
| developer | DELETE /api/orders/123 | ❌ Deny  | No delete permission |
| admin     | DELETE /api/orders/123 | ✅ Allow | Full access          |

---

## ⏺ Use Case 3: Time-Based Access Control

### Scenario

Developers can only access production during business hours

### Rego Policy

```rego
package loxilb.timebased

import future.keywords.if

default allow = false

allow if {
    input.user.role == "developer"
    input.environment == "production"
    is_business_hours
}

allow if {
    input.user.role == "admin"
}
```

---

## ⏺ Use Case 4: PCI-DSS Compliance for Payment Service

### Security Layers

1. LoxiLB Layer: Blocks SQL injection in payment data (LlamaFirewall)
2. OPA Layer: Verifies PCI certification, IP whitelist, mTLS
3. Backend Layer: Processes payment with tokenization

---

## 🚫 Denial Scenarios

### Scenario A: Cross-Tenant Attack

**Result:** 403 Forbidden – Tenant isolation policy violation

### Scenario B: Insufficient Permissions

**Result:** 403 Forbidden – Role 'viewer' cannot DELETE resources

### Scenario C: Security Threat Detected

**Result:** Blocked at Layer 1 (LlamaFirewall)

---

## 📊 Observability & Auditing

### Prometheus Metrics

```text
loxilb_opa_requests_total{decision="allow|deny"} 1234
loxilb_opa_latency_seconds{quantile="0.95"} 0.012
loxilb_llamafirewall_blocks_total{reason="sql_injection"} 5
```

---

## 🎯 Benefits of OPA + LoxiLB Integration

| Benefit                | Description             | Business Value      |
| ---------------------- | ----------------------- | ------------------- |
| Zero Trust by Default  | Every request verified  | Reduced breach risk |
| Centralized Policy     | Single source of truth  | Easier audits       |
| Fine-Grained Control   | Context-aware decisions | Precise access      |
| Performance            | OPA <10ms               | UX preserved        |
| Auditability           | Full decision logs      | SOC2/GDPR           |
| Dynamic Policies       | No code changes         | Agile security      |
| Multi-Tenant Isolation | Infra-level enforcement | Customer trust      |

---

## 🎓 Summary

This scenario demonstrates how OPA + LoxiLB implement Zero Trust Network Access in Kubernetes:

1. LoxiLB provides high-performance L4/L7 load balancing with security scanning
2. OPA provides centralized, declarative authorization
3. Integration via REST API
4. Defense-in-depth with three layers
5. Kubernetes-native deployment

---
