# OPA Integration for LoxiLB External LoadBalancer

**Version:** 1.0
**Date:** 2026-01-12
**Purpose:** OPA policy control for LoxiLB running as external Kubernetes LoadBalancer
**Deployment Mode:** LoxiLB External LoadBalancer Class

---

## Table of Contents

1. [LoxiLB External LoadBalancer Overview](#loxilb-external-loadbalancer-overview)
2. [OPA Integration Architecture](#opa-integration-architecture)
3. [Use Case 1: LoadBalancer Service IP Protection](#use-case-1-loadbalancer-service-ip-protection)
4. [Use Case 2: Multi-Tenant LoadBalancer Isolation](#use-case-2-multi-tenant-loadbalancer-isolation)
5. [Use Case 3: Geographic Access Control](#use-case-3-geographic-access-control)
6. [Use Case 4: LoadBalancer Health Check Protection](#use-case-4-loadbalancer-health-check-protection)
7. [Use Case 5: DDoS Protection at LoadBalancer](#use-case-5-ddos-protection-at-loadbalancer)
8. [Complete Test Cases](#complete-test-cases)
9. [Deployment Architecture](#deployment-architecture)
10. [Best Practices](#best-practices)

---

## LoxiLB External LoadBalancer Overview

### What is LoxiLB External LoadBalancer?

LoxiLB operates as an **external LoadBalancer** for Kubernetes, providing:
- **LoadBalancer IPs** for Services (type: LoadBalancer)
- **High-performance L4 load balancing** via eBPF
- **External access** to Kubernetes services from outside the cluster
- **Integration with kube-loxilb** (CCM for K8s LoadBalancer provisioning)

### Deployment Topology

```
┌─────────────────────────────────────────────────────────────────┐
│                         External Network                        │
│                     (Internet / Corporate Network)              │
└──────────────────────────┬──────────────────────────────────────┘
                           │
                           │ External Clients
                           │ (source IPs: various)
                           ▼
┌─────────────────────────────────────────────────────────────────┐
│                    LoxiLB External LoadBalancer                 │
│  • LoadBalancer IP: 192.168.1.100 (ExternalIP)                  │
│  • eBPF Firewall: Filter traffic BEFORE load balancing          │
│  • Policy Watcher: Syncs OPA rules to eBPF firewall             │
└──────────────────────────┬──────────────────────────────────────┘
                           │ Load balanced to backend pods
                           │ (After firewall filtering)
                           ▼
┌─────────────────────────────────────────────────────────────────┐
│                     Kubernetes Cluster                          │
│  ┌──────────────────────────────────────────────────────────┐   │
│  │  Service (type: LoadBalancer)                            │   │
│  │  • Name: api                                             │   │
│  │  • Namespace: prod                                       │   │
│  │  • LoadBalancer IP: 192.168.1.100 (provisioned by LoxiLB)│   │
│  │  • Port: 8080                                            │   │
│  └──────────────────────┬───────────────────────────────────┘   │
│                         │                                       │
│                         ▼                                       │
│  ┌──────────────────────────────────────────────────────────┐   │
│  │  Backend Pods                                            │   │
│  │  • app=api (3 replicas)                                  │   │
│  │  • Pod IPs: 10.200.1.10, 10.200.1.11, 10.200.1.12        │   │
│  └──────────────────────────────────────────────────────────┘   │
└─────────────────────────────────────────────────────────────────┘
```

### Key Difference: External vs In-Cluster

| Aspect | In-Cluster Mode | External LoadBalancer Mode |
|--------|-----------------|----------------------------|
| **Deployment** | DaemonSet inside K8s | VM/Bare-metal outside K8s |
| **Traffic** | Pod-to-Pod (internal) | External → K8s Services |
| **IPs to Protect** | Pod IPs, ClusterIPs | LoadBalancer IPs (ExternalIPs) |
| **Primary Use** | Internal micro-segmentation | External access control |
| **OPA Policy Focus** | Pod/Service/Namespace isolation | Client IP allowlists, geographic control |

---

## OPA Integration Architecture

### Architecture for External LoadBalancer

```
┌─────────────────────────────────────────────────────────────────┐
│                     Kubernetes Cluster                          │
├─────────────────────────────────────────────────────────────────┤
│                                                                 │
│  ┌─────────────────┐         ┌─────────────────┐                │
│  │   OPA Server    │         │  kube-apiserver │                │
│  │   (in-cluster)  │◄────────│  (K8s API)      │                │
│  │   Port: 8181    │  Query  │                 │                │
│  └────────┬────────┘         └─────────────────┘                │
│           │ REST API                                            │
│           │ /v1/data/loxilb/external_lb                         │
└───────────┼─────────────────────────────────────────────────────┘
            │ HTTP (can cross network boundary)
            ▼
┌─────────────────────────────────────────────────────────────────┐
│              LoxiLB External LoadBalancer (Outside K8s)         │
├─────────────────────────────────────────────────────────────────┤
│                                                                 │
│  ┌──────────────────────────────────────────────────────────┐   │
│  │              OPA Policy Watcher (Go Service)             │   │
│  ├──────────────────────────────────────────────────────────┤   │
│  │  • Polls OPA server (inside K8s cluster)                 │   │
│  │  • Receives rules: LoadBalancer IP + allowed client IPs  │   │
│  │  • Deploys to LoxiLB eBPF firewall                       │   │
│  └──────────────────────┬───────────────────────────────────┘   │
│                         │ LoxiLB API                            │
│                         ▼                                       │
│  ┌──────────────────────────────────────────────────────────┐   │
│  │           LoxiLB Control Plane (pkg/loxinet)             │   │
│  ├──────────────────────────────────────────────────────────┤   │
│  │  AddFwRule(sourceIP, destinationIP=LoadBalancer IP)      │   │
│  └──────────────────────┬───────────────────────────────────┘   │
│                         │ BPF Maps Update                       │
│                         ▼                                       │
│  ┌──────────────────────────────────────────────────────────┐   │
│  │              eBPF Firewall (Kernel Space)                │   │
│  ├──────────────────────────────────────────────────────────┤   │
│  │  Filter traffic BEFORE load balancing:                   │   │
│  │  • Check: source IP allowed for this LoadBalancer IP?    │   │
│  │  • Action: Allow → Load balance to backends              │   │
│  │  •         Drop → Reject at L4 (no backend load)         │   │
│  └──────────────────────────────────────────────────────────┘   │
└─────────────────────────────────────────────────────────────────┘
```

### Key Insight for External LoadBalancer

**OPA Policy Focuses On:**
1. ✅ **LoadBalancer IPs** (ExternalIPs assigned to Services)
2. ✅ **Client source IPs** (who can access each LoadBalancer IP)
3. ✅ **Service metadata** (namespace, labels, annotations)

**NOT:**
- ❌ Pod-to-Pod internal traffic (not relevant for external LB)
- ❌ ClusterIP protection (external clients don't see ClusterIPs)

---

## Use Case 1: LoadBalancer Service IP Protection

### Scenario: Office Network Allowlist

**Business Requirement:**
- Production API service exposed via LoadBalancer IP: `192.168.1.100`
- Only allow access from office network: `10.0.0.0/8`
- Block all other external traffic

### Kubernetes Setup

```yaml
# Production API Service
apiVersion: v1
kind: Service
metadata:
  name: api
  namespace: prod
  annotations:
    loxilb.io/lbmode: "external"
spec:
  type: LoadBalancer
  selector:
    app: api
  ports:
  - port: 8080
    targetPort: 8080
    protocol: TCP
  loadBalancerIP: 192.168.1.100  # Requested IP (assigned by LoxiLB)

---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: api
  namespace: prod
spec:
  replicas: 3
  selector:
    matchLabels:
      app: api
  template:
    metadata:
      labels:
        app: api
    spec:
      containers:
      - name: api
        image: myapp:latest
        ports:
        - containerPort: 8080
```

### OPA Policy (Rego)

```rego
package loxilb.external_lb

import future.keywords.if

# Office network CIDR
office_network := "10.0.0.0/8"

# Query K8s API for LoadBalancer Services
get_loadbalancer_services := services if {
    services := [svc |
        namespace := data.kubernetes.namespaces[_];
        svc := data.kubernetes.services[namespace.metadata.name][_];
        svc.spec.type == "LoadBalancer";
        svc.status.loadBalancer.ingress[_].ip  # Has assigned LoadBalancer IP
    ]
}

# Rule: Allow office network → Production API LoadBalancer IP
firewall_access_rules[rule] if {
    services := get_loadbalancer_services
    service := services[_]

    # Filter: Only prod namespace
    service.metadata.namespace == "prod"
    service.metadata.name == "api"

    # Get LoadBalancer IP
    lb_ip := service.status.loadBalancer.ingress[0].ip
    lb_port := service.spec.ports[0].port

    rule := {
        "sourceIP": office_network,
        "destinationIP": lb_ip,
        "protocol": 6,  # TCP
        "minDestinationPort": lb_port,
        "maxDestinationPort": lb_port,
        "action": "allow",
        "preference": 100
    }
}

# Default deny for LoadBalancer IPs
default_deny_rules[rule] if {
    services := get_loadbalancer_services
    service := services[_]

    service.metadata.namespace == "prod"
    service.metadata.name == "api"

    lb_ip := service.status.loadBalancer.ingress[0].ip

    rule := {
        "sourceIP": "0.0.0.0/0",
        "destinationIP": lb_ip,
        "protocol": 0,
        "action": "drop",
        "preference": 1000
    }
}
```

### Expected OPA Output

```json
{
  "result": {
    "external_lb": {
      "firewall_access_rules": [
        {
          "sourceIP": "10.0.0.0/8",
          "destinationIP": "192.168.1.100",
          "protocol": 6,
          "minDestinationPort": 8080,
          "maxDestinationPort": 8080,
          "action": "allow",
          "preference": 100
        }
      ],
      "default_deny_rules": [
        {
          "sourceIP": "0.0.0.0/0",
          "destinationIP": "192.168.1.100",
          "protocol": 0,
          "action": "drop",
          "preference": 1000
        }
      ]
    }
  }
}
```

### LoxiLB Firewall Rules (Deployed)

```
Rule 1: Source: 10.0.0.0/8 → Destination: 192.168.1.100:8080 → Action: ALLOW (Priority: 100)
Rule 2: Source: 0.0.0.0/0 → Destination: 192.168.1.100 → Action: DROP (Priority: 1000)
```

### Traffic Behavior

**Allowed:**
- ✅ Office client `10.1.2.3` → `192.168.1.100:8080` → Load balanced to backend pods

**Blocked:**
- ❌ Internet client `203.0.113.45` → `192.168.1.100:8080` → Dropped at eBPF firewall (no backend load)

---

## Use Case 2: Multi-Tenant LoadBalancer Isolation

### Scenario: SaaS Platform with Tenant Isolation

**Business Requirement:**
- Multiple tenants, each with dedicated LoadBalancer IP
- Tenant A clients can ONLY access Tenant A's LoadBalancer IP
- Tenant B clients can ONLY access Tenant B's LoadBalancer IP
- Cross-tenant access blocked at LoadBalancer

### Kubernetes Setup

```yaml
# Tenant A - Service
apiVersion: v1
kind: Service
metadata:
  name: tenant-a-api
  namespace: tenant-a
  labels:
    tenant: tenant-a
spec:
  type: LoadBalancer
  selector:
    app: api
    tenant: tenant-a
  ports:
  - port: 443
    targetPort: 8443
  loadBalancerIP: 192.168.1.10  # Tenant A LoadBalancer IP

---
# Tenant B - Service
apiVersion: v1
kind: Service
metadata:
  name: tenant-b-api
  namespace: tenant-b
  labels:
    tenant: tenant-b
spec:
  type: LoadBalancer
  selector:
    app: api
    tenant: tenant-b
  ports:
  - port: 443
    targetPort: 8443
  loadBalancerIP: 192.168.1.20  # Tenant B LoadBalancer IP
```

### OPA Policy (Rego)

```rego
package loxilb.external_lb

import future.keywords.if

# Tenant IP allowlists (could be fetched from external database)
tenant_allowlists := {
    "tenant-a": ["203.0.113.0/24", "198.51.100.0/24"],  # Tenant A client networks
    "tenant-b": ["192.0.2.0/24"]                        # Tenant B client networks
}

# Get LoadBalancer Services with tenant label
get_tenant_services := services if {
    services := [svc |
        namespace := data.kubernetes.namespaces[_];
        svc := data.kubernetes.services[namespace.metadata.name][_];
        svc.spec.type == "LoadBalancer";
        svc.metadata.labels.tenant  # Has tenant label
    ]
}

# Rule: Allow tenant-specific client IPs → their LoadBalancer IP
firewall_access_rules[rule] if {
    services := get_tenant_services
    service := services[_]

    tenant_id := service.metadata.labels.tenant
    allowed_cidrs := tenant_allowlists[tenant_id]

    lb_ip := service.status.loadBalancer.ingress[0].ip
    lb_port := service.spec.ports[0].port

    # Create rule for each allowed CIDR
    client_cidr := allowed_cidrs[_]

    rule := {
        "sourceIP": client_cidr,
        "destinationIP": lb_ip,
        "protocol": 6,  # TCP
        "minDestinationPort": lb_port,
        "maxDestinationPort": lb_port,
        "action": "allow",
        "preference": 100
    }
}

# Default deny for all LoadBalancer IPs
default_deny_rules[rule] if {
    services := get_tenant_services
    service := services[_]

    lb_ip := service.status.loadBalancer.ingress[0].ip

    rule := {
        "sourceIP": "0.0.0.0/0",
        "destinationIP": lb_ip,
        "protocol": 0,
        "action": "drop",
        "preference": 1000
    }
}
```

### Expected OPA Output

```json
{
  "result": {
    "external_lb": {
      "firewall_access_rules": [
        {
          "sourceIP": "203.0.113.0/24",
          "destinationIP": "192.168.1.10",
          "protocol": 6,
          "minDestinationPort": 443,
          "maxDestinationPort": 443,
          "action": "allow",
          "preference": 100
        },
        {
          "sourceIP": "198.51.100.0/24",
          "destinationIP": "192.168.1.10",
          "protocol": 6,
          "minDestinationPort": 443,
          "maxDestinationPort": 443,
          "action": "allow",
          "preference": 100
        },
        {
          "sourceIP": "192.0.2.0/24",
          "destinationIP": "192.168.1.20",
          "protocol": 6,
          "minDestinationPort": 443,
          "maxDestinationPort": 443,
          "action": "allow",
          "preference": 100
        }
      ],
      "default_deny_rules": [
        {
          "sourceIP": "0.0.0.0/0",
          "destinationIP": "192.168.1.10",
          "protocol": 0,
          "action": "drop",
          "preference": 1000
        },
        {
          "sourceIP": "0.0.0.0/0",
          "destinationIP": "192.168.1.20",
          "protocol": 0,
          "action": "drop",
          "preference": 1000
        }
      ]
    }
  }
}
```

### Traffic Behavior

**Tenant A Allowed:**
- ✅ Client `203.0.113.45` → `192.168.1.10:443` (Tenant A LB) → Allowed

**Tenant A Blocked:**
- ❌ Client `203.0.113.45` → `192.168.1.20:443` (Tenant B LB) → Blocked

**Tenant B Allowed:**
- ✅ Client `192.0.2.100` → `192.168.1.20:443` (Tenant B LB) → Allowed

**Tenant B Blocked:**
- ❌ Client `192.0.2.100` → `192.168.1.10:443` (Tenant A LB) → Blocked

---

## Use Case 3: Geographic Access Control

### Scenario: Region-Specific Services

**Business Requirement:**
- US service (LoadBalancer IP: `192.168.1.30`) only accessible from US IPs
- EU service (LoadBalancer IP: `192.168.1.40`) only accessible from EU IPs
- Compliance requirement: GDPR data residency

### Kubernetes Setup

```yaml
# US Service
apiVersion: v1
kind: Service
metadata:
  name: us-api
  namespace: prod
  annotations:
    loxilb.io/region: "us"
spec:
  type: LoadBalancer
  selector:
    app: api
    region: us
  ports:
  - port: 443
  loadBalancerIP: 192.168.1.30

---
# EU Service
apiVersion: v1
kind: Service
metadata:
  name: eu-api
  namespace: prod
  annotations:
    loxilb.io/region: "eu"
spec:
  type: LoadBalancer
  selector:
    app: api
    region: eu
  ports:
  - port: 443
  loadBalancerIP: 192.168.1.40
```

### OPA Policy (Rego)

```rego
package loxilb.external_lb

import future.keywords.if

# GeoIP CIDR blocks (simplified - in production, use MaxMind GeoIP2)
geo_ip_blocks := {
    "us": ["198.51.100.0/24", "203.0.113.0/24"],  # US IP ranges
    "eu": ["192.0.2.0/24", "198.18.0.0/15"]       # EU IP ranges
}

# Get LoadBalancer Services with region annotation
get_regional_services := services if {
    services := [svc |
        namespace := data.kubernetes.namespaces[_];
        svc := data.kubernetes.services[namespace.metadata.name][_];
        svc.spec.type == "LoadBalancer";
        svc.metadata.annotations["loxilb.io/region"]  # Has region annotation
    ]
}

# Rule: Allow region-specific IPs → their LoadBalancer IP
firewall_access_rules[rule] if {
    services := get_regional_services
    service := services[_]

    region := service.metadata.annotations["loxilb.io/region"]
    allowed_cidrs := geo_ip_blocks[region]

    lb_ip := service.status.loadBalancer.ingress[0].ip
    lb_port := service.spec.ports[0].port

    # Create rule for each regional CIDR
    client_cidr := allowed_cidrs[_]

    rule := {
        "sourceIP": client_cidr,
        "destinationIP": lb_ip,
        "protocol": 6,
        "minDestinationPort": lb_port,
        "maxDestinationPort": lb_port,
        "action": "allow",
        "preference": 100
    }
}

# Default deny cross-region access
default_deny_rules[rule] if {
    services := get_regional_services
    service := services[_]

    lb_ip := service.status.loadBalancer.ingress[0].ip

    rule := {
        "sourceIP": "0.0.0.0/0",
        "destinationIP": lb_ip,
        "protocol": 0,
        "action": "drop",
        "preference": 1000
    }
}
```

### Traffic Behavior

**US Service Access:**
- ✅ US client `198.51.100.10` → `192.168.1.30:443` → Allowed
- ❌ EU client `192.0.2.50` → `192.168.1.30:443` → Blocked (GDPR compliance)

**EU Service Access:**
- ✅ EU client `192.0.2.50` → `192.168.1.40:443` → Allowed
- ❌ US client `198.51.100.10` → `192.168.1.40:443` → Blocked

---

## Use Case 4: LoadBalancer Health Check Protection

### Scenario: Health Check Endpoint Security

**Business Requirement:**
- Health check endpoint exposed via LoadBalancer (port 8888)
- Only allow health checks from monitoring system: `10.10.10.0/24`
- Block public access to health check endpoint

### Kubernetes Setup

```yaml
# Service with health check port
apiVersion: v1
kind: Service
metadata:
  name: app-with-healthcheck
  namespace: prod
spec:
  type: LoadBalancer
  selector:
    app: myapp
  ports:
  - name: http
    port: 80
    targetPort: 8080
  - name: healthcheck
    port: 8888
    targetPort: 8888
  loadBalancerIP: 192.168.1.50
```

### OPA Policy (Rego)

```rego
package loxilb.external_lb

import future.keywords.if

# Monitoring system network
monitoring_network := "10.10.10.0/24"

# Get LoadBalancer Services
get_services_with_healthcheck := services if {
    services := [svc |
        namespace := data.kubernetes.namespaces[_];
        svc := data.kubernetes.services[namespace.metadata.name][_];
        svc.spec.type == "LoadBalancer";
        port := svc.spec.ports[_];
        port.name == "healthcheck"  # Has healthcheck port
    ]
}

# Rule 1: Allow public access to HTTP port
firewall_access_rules[rule] if {
    services := get_services_with_healthcheck
    service := services[_]

    lb_ip := service.status.loadBalancer.ingress[0].ip

    # Find HTTP port
    http_port := [port.port |
        port := service.spec.ports[_];
        port.name == "http"
    ][0]

    rule := {
        "sourceIP": "0.0.0.0/0",
        "destinationIP": lb_ip,
        "protocol": 6,
        "minDestinationPort": http_port,
        "maxDestinationPort": http_port,
        "action": "allow",
        "preference": 50
    }
}

# Rule 2: Allow monitoring network → healthcheck port
firewall_access_rules[rule] if {
    services := get_services_with_healthcheck
    service := services[_]

    lb_ip := service.status.loadBalancer.ingress[0].ip

    # Find healthcheck port
    hc_port := [port.port |
        port := service.spec.ports[_];
        port.name == "healthcheck"
    ][0]

    rule := {
        "sourceIP": monitoring_network,
        "destinationIP": lb_ip,
        "protocol": 6,
        "minDestinationPort": hc_port,
        "maxDestinationPort": hc_port,
        "action": "allow",
        "preference": 100
    }
}

# Deny public access to healthcheck port
default_deny_rules[rule] if {
    services := get_services_with_healthcheck
    service := services[_]

    lb_ip := service.status.loadBalancer.ingress[0].ip

    hc_port := [port.port |
        port := service.spec.ports[_];
        port.name == "healthcheck"
    ][0]

    rule := {
        "sourceIP": "0.0.0.0/0",
        "destinationIP": lb_ip,
        "protocol": 6,
        "minDestinationPort": hc_port,
        "maxDestinationPort": hc_port,
        "action": "drop",
        "preference": 1000
    }
}
```

### Traffic Behavior

**HTTP Port (80):**
- ✅ Any client → `192.168.1.50:80` → Allowed (public access)

**Health Check Port (8888):**
- ✅ Monitoring `10.10.10.5` → `192.168.1.50:8888` → Allowed
- ❌ Public client `203.0.113.45` → `192.168.1.50:8888` → Blocked

---

## Use Case 5: DDoS Protection at LoadBalancer

### Scenario: Rate Limiting by Source IP

**Business Requirement:**
- Protect LoadBalancer from DDoS attacks
- Use OPA to dynamically block abusive source IPs
- Integrate with external threat intelligence

### Kubernetes Setup

```yaml
apiVersion: v1
kind: Service
metadata:
  name: public-api
  namespace: prod
  annotations:
    loxilb.io/ddos-protection: "enabled"
spec:
  type: LoadBalancer
  selector:
    app: api
  ports:
  - port: 443
  loadBalancerIP: 192.168.1.60
```

### OPA Policy (Rego) - with External Threat Intel

```rego
package loxilb.external_lb

import future.keywords.if
import data.threat_intel  # External data from threat intelligence feed

# Get LoadBalancer Services with DDoS protection annotation
get_protected_services := services if {
    services := [svc |
        namespace := data.kubernetes.namespaces[_];
        svc := data.kubernetes.services[namespace.metadata.name][_];
        svc.spec.type == "LoadBalancer";
        svc.metadata.annotations["loxilb.io/ddos-protection"] == "enabled"
    ]
}

# Get blocked IPs from threat intel (mock - in production, query external API)
blocked_ips := threat_intel.blocked_cidrs  # e.g., ["45.33.32.0/24", "185.220.101.0/24"]

# Default allow all (except blocked IPs)
firewall_access_rules[rule] if {
    services := get_protected_services
    service := services[_]

    lb_ip := service.status.loadBalancer.ingress[0].ip
    lb_port := service.spec.ports[0].port

    rule := {
        "sourceIP": "0.0.0.0/0",
        "destinationIP": lb_ip,
        "protocol": 6,
        "minDestinationPort": lb_port,
        "maxDestinationPort": lb_port,
        "action": "allow",
        "preference": 1000  # Lower priority (higher number)
    }
}

# Block known malicious IPs (higher priority)
default_deny_rules[rule] if {
    services := get_protected_services
    service := services[_]

    lb_ip := service.status.loadBalancer.ingress[0].ip

    # Create deny rule for each blocked CIDR
    blocked_cidr := blocked_ips[_]

    rule := {
        "sourceIP": blocked_cidr,
        "destinationIP": lb_ip,
        "protocol": 0,
        "action": "drop",
        "preference": 100  # Higher priority (lower number)
    }
}
```

### Integration with External Threat Intel

**External Data Push to OPA:**
```bash
# Periodically update OPA with threat intelligence
curl -X PUT http://opa.loxilb-system.svc.cluster.local:8181/v1/data/threat_intel -d '{
  "blocked_cidrs": ["45.33.32.0/24", "185.220.101.0/24", "203.0.113.100"]
}'
```

### Traffic Behavior

**Blocked IPs:**
- ❌ Malicious IP `45.33.32.50` → `192.168.1.60:443` → Dropped (threat intel block)
- ❌ Malicious IP `185.220.101.5` → `192.168.1.60:443` → Dropped

**Allowed IPs:**
- ✅ Legitimate client `198.51.100.10` → `192.168.1.60:443` → Allowed

---

## Complete Test Cases

### Test Case 1: LoadBalancer Service IP Protection

**Objective:** Verify office network allowlist for LoadBalancer IP.

**Setup:**
```bash
# Deploy test service
kubectl apply -f - <<EOF
apiVersion: v1
kind: Namespace
metadata:
  name: test-lb
---
apiVersion: v1
kind: Service
metadata:
  name: test-api
  namespace: test-lb
spec:
  type: LoadBalancer
  selector:
    app: test-api
  ports:
  - port: 8080
  loadBalancerIP: 192.168.1.100
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: test-api
  namespace: test-lb
spec:
  replicas: 2
  selector:
    matchLabels:
      app: test-api
  template:
    metadata:
      labels:
        app: test-api
    spec:
      containers:
      - name: api
        image: nginx:alpine
        ports:
        - containerPort: 8080
EOF
```

**OPA Policy:**
```rego
# Deploy policy (see Use Case 1 above)
kubectl apply -f test-policies/office-network-allowlist.rego
```

**Test Script:**
```bash
#!/bin/bash
# test/lb-service-protection-test.sh

set -e

echo "=== Test Case 1: LoadBalancer Service IP Protection ==="

# 1. Wait for LoadBalancer IP assigned
LB_IP=$(kubectl get svc test-api -n test-lb -o jsonpath='{.status.loadBalancer.ingress[0].ip}')
echo "LoadBalancer IP: $LB_IP"

# 2. Wait for OPA policy sync + watcher sync
sleep 35

# 3. Test from office network (should succeed)
# Assume test client is in 10.0.0.0/8 range
curl -s --connect-timeout 5 http://$LB_IP:8080/

if [ $? -eq 0 ]; then
    echo "✅ PASS: Office network client allowed"
else
    echo "❌ FAIL: Office network client blocked"
    exit 1
fi

# 4. Verify LoxiLB firewall rule deployed
loxicmd get firewall | grep "$LB_IP" | grep "10.0.0.0/8"

if [ $? -eq 0 ]; then
    echo "✅ PASS: Firewall rule deployed for LoadBalancer IP"
else
    echo "❌ FAIL: Firewall rule not deployed"
    exit 1
fi

echo "✅ Test Case 1: PASSED"
```

---

### Test Case 2: Multi-Tenant LoadBalancer Isolation

**Objective:** Verify tenant isolation at LoadBalancer layer.

**Setup:**
```bash
# Deploy tenant services (see Use Case 2 YAML above)
kubectl apply -f test/k8s/multi-tenant-test.yaml
```

**Test Script:**
```bash
#!/bin/bash
# test/multi-tenant-isolation-test.sh

set -e

echo "=== Test Case 2: Multi-Tenant Isolation ==="

# Get LoadBalancer IPs
TENANT_A_LB=$(kubectl get svc tenant-a-api -n tenant-a -o jsonpath='{.status.loadBalancer.ingress[0].ip}')
TENANT_B_LB=$(kubectl get svc tenant-b-api -n tenant-b -o jsonpath='{.status.loadBalancer.ingress[0].ip}')

echo "Tenant A LB: $TENANT_A_LB"
echo "Tenant B LB: $TENANT_B_LB"

# Wait for policy sync
sleep 35

# Test 1: Tenant A client → Tenant A LB (should succeed)
# Simulate from Tenant A client IP (203.0.113.45)
curl -s --connect-timeout 5 --interface eth0:203.0.113.45 https://$TENANT_A_LB/

if [ $? -eq 0 ]; then
    echo "✅ PASS: Tenant A client can access Tenant A LB"
else
    echo "❌ FAIL: Tenant A client blocked from Tenant A LB"
    exit 1
fi

# Test 2: Tenant A client → Tenant B LB (should fail)
curl -s --connect-timeout 5 --interface eth0:203.0.113.45 https://$TENANT_B_LB/ 2>/dev/null

if [ $? -ne 0 ]; then
    echo "✅ PASS: Tenant A client blocked from Tenant B LB"
else
    echo "❌ FAIL: Tenant A client can access Tenant B LB (should be blocked)"
    exit 1
fi

echo "✅ Test Case 2: PASSED"
```

---

### Test Case 3: Dynamic LoadBalancer IP Updates

**Objective:** Verify policies adapt when new LoadBalancer IPs are assigned.

**Test Script:**
```bash
#!/bin/bash
# test/dynamic-lb-update-test.sh

set -e

echo "=== Test Case 3: Dynamic LoadBalancer IP Updates ==="

# 1. Initial state: 2 LoadBalancer Services
INITIAL_LB_COUNT=$(kubectl get svc --all-namespaces -o json | jq '[.items[] | select(.spec.type=="LoadBalancer")] | length')
echo "Initial LoadBalancer count: $INITIAL_LB_COUNT"

# 2. Query OPA (should have rules for 2 LoadBalancer IPs)
OPA_RULES=$(curl -s http://opa.loxilb-system.svc.cluster.local:8181/v1/data/loxilb/external_lb | jq '.result.external_lb.firewall_access_rules | length')
echo "Initial OPA rules count: $OPA_RULES"

# 3. Create new LoadBalancer Service
kubectl apply -f - <<EOF
apiVersion: v1
kind: Service
metadata:
  name: new-api
  namespace: prod
spec:
  type: LoadBalancer
  selector:
    app: new-api
  ports:
  - port: 8080
  loadBalancerIP: 192.168.1.200
EOF

# 4. Wait for LoadBalancer IP assignment + policy sync
sleep 40

# 5. Query OPA again (should have rules for 3 LoadBalancer IPs)
NEW_OPA_RULES=$(curl -s http://opa.loxilb-system.svc.cluster.local:8181/v1/data/loxilb/external_lb | jq '.result.external_lb.firewall_access_rules | length')
echo "After adding service, OPA rules count: $NEW_OPA_RULES"

if [ "$NEW_OPA_RULES" -gt "$OPA_RULES" ]; then
    echo "✅ PASS: OPA policies updated for new LoadBalancer IP"
else
    echo "❌ FAIL: OPA policies not updated"
    exit 1
fi

# 6. Verify LoxiLB firewall deployed new rule
loxicmd get firewall | grep "192.168.1.200"

if [ $? -eq 0 ]; then
    echo "✅ PASS: LoxiLB firewall updated with new rule"
else
    echo "❌ FAIL: LoxiLB firewall not updated"
    exit 1
fi

echo "✅ Test Case 3: PASSED"
```

---

## Deployment Architecture

### Network Topology

```
┌─────────────────────────────────────────────────────────────────┐
│                         External Network                        │
│  • Internet clients                                             │
│  • Corporate networks                                           │
│  • Partner networks                                             │
└──────────────────────────┬──────────────────────────────────────┘
                           │
                           │ External traffic
                           │ (source IPs: various)
                           ▼
┌─────────────────────────────────────────────────────────────────┐
│               LoxiLB External LoadBalancer                      │
│  Deployment: VM or Bare-metal (outside K8s cluster)             │
│                                                                 │
│  ┌───────────────────────────────────────────────────────────┐  │
│  │  Network Interfaces                                       │  │
│  │  • eth0: External interface (192.168.1.0/24)              │  │
│  │  • eth1: Internal interface (to K8s cluster)              │  │
│  └───────────────────────────────────────────────────────────┘  │
│                                                                 │
│  ┌───────────────────────────────────────────────────────────┐  │
│  │  LoxiLB Components                                        │  │
│  │  • eBPF Firewall: Filters based on OPA policies           │  │
│  │  • Load Balancer: Distributes to backend pods             │  │
│  │  • Policy Watcher: Syncs rules from OPA (in K8s)          │  │
│  └───────────────────────────────────────────────────────────┘  │
│                                                                 │
│  ┌───────────────────────────────────────────────────────────┐  │
│  │  LoadBalancer IP Pool (VIPs)                              │  │
│  │  • 192.168.1.100 → Service: prod/api                      │  │
│  │  • 192.168.1.10  → Service: tenant-a/api                  │  │
│  │  • 192.168.1.20  → Service: tenant-b/api                  │  │
│  └───────────────────────────────────────────────────────────┘  │
└──────────────────────────┬──────────────────────────────────────┘
                           │
                           │ Load balanced traffic
                           │ (to backend pods)
                           ▼
┌─────────────────────────────────────────────────────────────────┐
│                     Kubernetes Cluster                          │
│  ┌───────────────────────────────────────────────────────────┐  │
│  │  kube-apiserver (API Server)                              │  │
│  │  • Endpoint: https://kubernetes.default.svc:443           │  │
│  └───────────────────────────────────────────────────────────┘  │
│                                                                 │
│  ┌───────────────────────────────────────────────────────────┐  │
│  │  OPA Server (Deployment)                                  │  │
│  │  • Namespace: loxilb-system                               │  │
│  │  • Queries K8s API for Services                           │  │
│  │  • Returns firewall rules to Policy Watcher               │  │
│  │  • Accessible from external LoxiLB                        │  │
│  └───────────────────────────────────────────────────────────┘  │
│                                                                 │
│  ┌───────────────────────────────────────────────────────────┐  │
│  │  Backend Pods (LoadBalancer targets)                      │  │
│  │  • prod/api: 3 replicas                                   │  │
│  │  • tenant-a/api: 2 replicas                               │  │
│  │  • tenant-b/api: 2 replicas                               │  │
│  └───────────────────────────────────────────────────────────┘  │
└─────────────────────────────────────────────────────────────────┘
```

### Component Communication

**LoxiLB → OPA (Policy Fetch):**
```
LoxiLB Policy Watcher → HTTP GET → OPA Service (in K8s)
URL: http://opa.loxilb-system.svc.cluster.local:8181/v1/data/loxilb/external_lb
Interval: 30s
```

**OPA → K8s API (Service Discovery):**
```
OPA Server → HTTPS GET → kube-apiserver
URL: https://kubernetes.default.svc:443/api/v1/services
Auth: ServiceAccount token
```

**LoxiLB → K8s Backend Pods (Load Balancing):**
```
LoxiLB → DNAT → Backend Pods
Example: 192.168.1.100:8080 → 10.200.1.10:8080 (Pod IP)
```

---

## Deployment Steps

### Step 1: Deploy OPA in Kubernetes Cluster

```bash
# Create namespace
kubectl create namespace loxilb-system

# Deploy OPA (same as internal mode)
kubectl apply -f - <<EOF
apiVersion: v1
kind: ServiceAccount
metadata:
  name: opa
  namespace: loxilb-system
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: opa-kubernetes-reader
rules:
- apiGroups: [""]
  resources: ["services", "namespaces"]
  verbs: ["get", "list", "watch"]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: opa-kubernetes-reader
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: opa-kubernetes-reader
subjects:
- kind: ServiceAccount
  name: opa
  namespace: loxilb-system
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: opa
  namespace: loxilb-system
spec:
  replicas: 3
  selector:
    matchLabels:
      app: opa
  template:
    metadata:
      labels:
        app: opa
    spec:
      serviceAccountName: opa
      containers:
      - name: opa
        image: openpolicyagent/opa:0.60.0
        args:
        - "run"
        - "--server"
        - "--addr=0.0.0.0:8181"
        ports:
        - containerPort: 8181
        volumeMounts:
        - name: opa-policies
          mountPath: /policies
      volumes:
      - name: opa-policies
        configMap:
          name: opa-policies
---
apiVersion: v1
kind: Service
metadata:
  name: opa
  namespace: loxilb-system
spec:
  type: ClusterIP  # Accessible from within cluster
  selector:
    app: opa
  ports:
  - port: 8181
    targetPort: 8181
EOF
```

---

### Step 2: Deploy OPA Policies (ConfigMap)

```bash
kubectl apply -f - <<EOF
apiVersion: v1
kind: ConfigMap
metadata:
  name: opa-policies
  namespace: loxilb-system
data:
  external-lb.rego: |
    package loxilb.external_lb

    import future.keywords.if

    # Your LoadBalancer-focused policies here
    # (Use examples from Use Case 1-5 above)
EOF
```

---

### Step 3: Configure LoxiLB External LoadBalancer

**On LoxiLB VM/Bare-metal:**

```bash
# Enable OPA Policy Watcher
export OPA_PASSIVE_MODE=true
export OPA_URL=http://opa.loxilb-system.svc.cluster.local:8181
export OPA_POLICY_PATH=loxilb/external_lb
export OPA_POLL_INTERVAL=30s

# Start LoxiLB
./loxilb
```

**Or via systemd service:**

```ini
# /etc/systemd/system/loxilb.service
[Unit]
Description=LoxiLB External LoadBalancer
After=network.target

[Service]
Type=simple
User=root
ExecStart=/usr/local/bin/loxilb
Environment="OPA_PASSIVE_MODE=true"
Environment="OPA_URL=http://opa.loxilb-system.svc.cluster.local:8181"
Environment="OPA_POLICY_PATH=loxilb/external_lb"
Environment="OPA_POLL_INTERVAL=30s"
Restart=always

[Install]
WantedBy=multi-user.target
```

```bash
systemctl daemon-reload
systemctl enable loxilb
systemctl start loxilb
```

---

### Step 4: Verify End-to-End

```bash
# 1. Check OPA is running (in K8s cluster)
kubectl get pods -n loxilb-system -l app=opa

# 2. Test OPA API (from LoxiLB host)
curl http://opa.loxilb-system.svc.cluster.local:8181/v1/data/loxilb/external_lb

# 3. Check LoxiLB Policy Watcher logs
journalctl -u loxilb | grep "OPA-Watcher"

# 4. Verify firewall rules deployed (on LoxiLB host)
loxicmd get firewall

# 5. Test LoadBalancer access
curl http://<LoadBalancer-IP>:<Port>/
```

---

## Best Practices

### 1. LoadBalancer IP Management

**✅ DO:**
- Use consistent IP pool for LoadBalancer IPs
- Document IP allocations (Service → IP mapping)
- Use annotations for policy metadata
- Version control IP pool configurations

**❌ DON'T:**
- Overlap LoadBalancer IP ranges with internal IPs
- Reassign LoadBalancer IPs without policy updates
- Hardcode IPs in policies (use K8s API queries)

---

### 2. Policy Organization

**✅ DO:**
- Separate policies by environment (prod, staging, dev)
- Use annotations for policy metadata (region, tenant, etc.)
- Version control all policies (GitOps)
- Test policies in staging before production

**❌ DON'T:**
- Mix internal and external policies in same file
- Duplicate IP allowlists across policies

---

### 3. Network Configuration

**Network Connectivity Requirements:**
1. ✅ LoxiLB can reach OPA Service in K8s cluster
2. ✅ OPA can query kube-apiserver (via ServiceAccount)
3. ✅ LoxiLB can reach backend Pods (load balancing)

**Firewall Rules (on LoxiLB host):**
```bash
# Allow LoxiLB → OPA (policy fetch)
iptables -A OUTPUT -d <K8s-Cluster-IP-Range> -p tcp --dport 8181 -j ACCEPT

# Allow LoxiLB → K8s API (for kube-loxilb CCM)
iptables -A OUTPUT -d <K8s-API-Server-IP> -p tcp --dport 6443 -j ACCEPT

# Allow LoxiLB → Backend Pods (load balancing)
iptables -A OUTPUT -d <K8s-Pod-CIDR> -j ACCEPT
```

---

### 4. Monitoring & Alerting

**Key Metrics:**
```yaml
metrics:
  - loxilb_loadbalancer_ips_total: "Total LoadBalancer IPs"
  - loxilb_firewall_rules_by_lb_ip{lb_ip}: "Rules per LoadBalancer IP"
  - loxilb_opa_watcher_syncs_total{status}: "Policy sync success/failure"
  - loxilb_traffic_filtered_by_lb_ip{lb_ip,action}: "Traffic allowed/dropped per LB IP"
```

**Alerting Rules:**
```yaml
- alert: LoadBalancerIPUnprotected
  expr: loxilb_firewall_rules_by_lb_ip == 0
  for: 5m
  annotations:
    summary: "LoadBalancer IP has no firewall rules"

- alert: LoadBalancerTrafficDropped
  expr: rate(loxilb_traffic_filtered_by_lb_ip{action="drop"}[5m]) > 100
  annotations:
    summary: "High rate of dropped traffic for LoadBalancer IP"
```

---

### 5. High Availability

**LoxiLB HA Setup:**
```
┌─────────────────┐         ┌─────────────────┐
│  LoxiLB Node 1  │         │  LoxiLB Node 2  │
│  (Active)       │◄───────►│  (Standby)      │
│  VIP: 192.168.1.│         │                 │
└─────────────────┘  VRRP   └─────────────────┘
        │                            │
        └────────────┬───────────────┘
                     │
                     ▼
          Kubernetes Cluster (Backend)
```

**Policy Watcher in HA:**
- Both nodes run Policy Watcher independently
- Both sync policies from OPA (eventually consistent)
- VRRP handles VIP failover
- eBPF firewall rules on both nodes (active-active)

---

## Summary

### Key Takeaways for External LoadBalancer

1. ✅ **Same OPA architecture applies** - OPA queries K8s API, returns IP-based rules
2. ✅ **Focus on LoadBalancer IPs** - Not Pod IPs or ClusterIPs
3. ✅ **Client IP filtering** - Primary use case is source IP allowlists
4. ✅ **External deployment** - LoxiLB runs outside K8s, connects to OPA inside
5. ✅ **5 practical use cases provided** - Office network, multi-tenant, geo-access, health checks, DDoS

### Use Cases Covered

| Use Case | LoadBalancer IP Protection | Policy Focus |
|----------|----------------------------|--------------|
| **Office Network Allowlist** | ✅ Yes | Source IP allowlist for production API |
| **Multi-Tenant Isolation** | ✅ Yes | Per-tenant IP allowlists |
| **Geographic Access Control** | ✅ Yes | Region-based IP filtering (GDPR compliance) |
| **Health Check Protection** | ✅ Yes | Restrict health check port to monitoring network |
| **DDoS Protection** | ✅ Yes | Dynamic IP blocklists from threat intel |

### Architecture Benefits

| Benefit | External LoadBalancer | Internal Mode |
|---------|----------------------|---------------|
| **Separation of Concerns** | ✅ Yes | ✅ Yes |
| **Simple Watcher** | ✅ Yes (no K8s client) | ✅ Yes |
| **K8s-Aware Policies** | ✅ Yes (via OPA) | ✅ Yes |
| **External Traffic Control** | ✅ Primary Use Case | ❌ Not applicable |
| **Internal Micro-segmentation** | ❌ Not applicable | ✅ Primary Use Case |

---

**END OF DOCUMENT**
