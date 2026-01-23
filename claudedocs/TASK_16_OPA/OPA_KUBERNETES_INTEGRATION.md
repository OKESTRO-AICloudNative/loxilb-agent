# OPA Kubernetes Integration Guide

**Version:** 1.0
**Date:** 2026-01-12
**Purpose:** Kubernetes-native policy control using OPA with LoxiLB Policy Watcher
**Architecture:** Approach 2 (OPA does K8s → IP translation)

---

## Table of Contents

1. [Executive Summary](#executive-summary)
2. [Architecture Overview](#architecture-overview)
3. [Understanding K8s → IP Translation](#understanding-k8s--ip-translation)
4. [OPA Kubernetes Client Setup](#opa-kubernetes-client-setup)
5. [Policy Examples](#policy-examples)
6. [Complete Test Cases](#complete-test-cases)
7. [Deployment Guide](#deployment-guide)
8. [Troubleshooting](#troubleshooting)
9. [Best Practices](#best-practices)

---

## Executive Summary

### The Challenge

Kubernetes users want to write policies using familiar K8s abstractions:
- **Services**: `allow traffic to service=api in namespace=prod`
- **Deployments**: `block traffic from deployment=untrusted`
- **Namespaces**: `isolate namespace=finance`
- **Labels**: `allow app=frontend to communicate with app=backend`

But LoxiLB's eBPF firewall operates at **L4 (IP/Port level)**, not K8s abstractions.

### The Solution: OPA as Translation Layer

```
┌─────────────────────────────────────────────────────────────────┐
│  OPA Policy (Rego)                                              │
│  • Queries Kubernetes API for Pod IPs, Service ClusterIPs       │
│  • Resolves labels → Pod IPs                                    │
│  • Resolves Services → ClusterIP/ExternalIP                     │
│  • Returns pure L4 rules (IP + Port + Protocol)                 │
└─────────────────────────┬───────────────────────────────────────┘
                          │ REST API: /v1/data/loxilb/l4
                          ▼
┌─────────────────────────────────────────────────────────────────┐
│  Policy Watcher (No K8s Knowledge)                              │
│  • Fetches resolved IP-based rules from OPA                     │
│  • Deploys to LoxiLB firewall                                   │
│  • No Kubernetes client needed                                  │
└─────────────────────────┬───────────────────────────────────────┘
                          │ LoxiLB API
                          ▼
┌─────────────────────────────────────────────────────────────────┐
│  LoxiLB eBPF Firewall                                           │
│  • Filters packets by IP/Port/Protocol                          │
│  • 1-5μs latency                                                │
└─────────────────────────────────────────────────────────────────┘
```

### Key Benefits

| Benefit | Description |
|---------|-------------|
| **Simple Watcher** | No K8s dependencies, easier testing |
| **Flexible Policies** | OPA can query any API (K8s, cloud, DB) |
| **Clear Separation** | Policy logic (OPA) vs Enforcement (Watcher) |
| **Dynamic Updates** | Policies adapt as Pods scale up/down |

---

## Architecture Overview

### Component Responsibilities

**OPA Server:**
- ✅ Queries Kubernetes API Server
- ✅ Resolves K8s abstractions (Service/Deployment/Namespace) → IPs
- ✅ Returns resolved L4 firewall rules (IP-based)
- ✅ Handles dynamic Pod IP changes

**Policy Watcher:**
- ✅ Polls OPA every 30s
- ✅ Receives IP-based rules
- ✅ Deploys to LoxiLB
- ❌ **NO Kubernetes knowledge**

**LoxiLB:**
- ✅ Enforces L4 firewall rules via eBPF
- ❌ NO Kubernetes knowledge

### Data Flow

```
┌──────────────┐
│ K8s API      │◄─────────────┐
│ Server       │              │
└──────────────┘              │
                              │ Query
┌──────────────┐              │ (GET /api/v1/pods)
│ OPA Policy   │──────────────┘
│ (Rego)       │
└──────┬───────┘
       │ Resolves: service=api → 10.100.1.10
       │          namespace=prod pods → 10.200.0.0/16
       │
       │ Returns:
       │ {
       │   "firewall_access_rules": [
       │     {"sourceIP": "10.200.0.0/16", "destinationIP": "10.100.1.10", ...}
       │   ]
       │ }
       ▼
┌──────────────┐
│ Watcher      │
│ (pulls every │
│  30s)        │
└──────┬───────┘
       │ Deploys IP-based rules
       ▼
┌──────────────┐
│ LoxiLB       │
│ eBPF         │
└──────────────┘
```

---

## Understanding K8s → IP Translation

### Case 1: Service-Based Policy

**User Intent:**
```
"Allow traffic TO service=api in namespace=prod"
```

**K8s Resources:**
```yaml
apiVersion: v1
kind: Service
metadata:
  name: api
  namespace: prod
spec:
  clusterIP: 10.100.1.10
  selector:
    app: api
  ports:
  - port: 8080
    protocol: TCP
```

**OPA Resolution:**
```
1. Query K8s API: GET /api/v1/namespaces/prod/services/api
2. Extract: ClusterIP = 10.100.1.10
3. Return L4 rule: destinationIP = "10.100.1.10", destinationPort = 8080
```

**LoxiLB Firewall Rule:**
```json
{
  "sourceIP": "0.0.0.0/0",
  "destinationIP": "10.100.1.10",
  "minDestinationPort": 8080,
  "maxDestinationPort": 8080,
  "protocol": 6,
  "action": "allow"
}
```

---

### Case 2: Namespace-Based Policy

**User Intent:**
```
"Allow traffic FROM namespace=prod TO namespace=database"
```

**K8s Resources:**
```yaml
# Namespace: prod
# Pods: 10.200.1.5, 10.200.1.6, 10.200.1.7 (Pod IPs)

# Namespace: database
# Pods: 10.200.2.10, 10.200.2.11 (Pod IPs)
```

**OPA Resolution:**
```
1. Query K8s API: GET /api/v1/namespaces/prod/pods
2. Extract Pod IPs: [10.200.1.5, 10.200.1.6, 10.200.1.7]
3. Calculate CIDR: 10.200.1.0/24 (aggregate)

4. Query K8s API: GET /api/v1/namespaces/database/pods
5. Extract Pod IPs: [10.200.2.10, 10.200.2.11]
6. Calculate CIDR: 10.200.2.0/24 (aggregate)

7. Return L4 rules for each combination
```

**LoxiLB Firewall Rules:**
```json
[
  {
    "sourceIP": "10.200.1.0/24",
    "destinationIP": "10.200.2.10",
    "protocol": 0,
    "action": "allow"
  },
  {
    "sourceIP": "10.200.1.0/24",
    "destinationIP": "10.200.2.11",
    "protocol": 0,
    "action": "allow"
  }
]
```

---

### Case 3: Label-Based Policy

**User Intent:**
```
"Allow traffic FROM app=frontend TO app=backend"
```

**K8s Resources:**
```yaml
# Pods with label app=frontend
apiVersion: v1
kind: Pod
metadata:
  name: frontend-1
  labels:
    app: frontend
status:
  podIP: 10.200.3.5
---
apiVersion: v1
kind: Pod
metadata:
  name: frontend-2
  labels:
    app: frontend
status:
  podIP: 10.200.3.6

# Pods with label app=backend
apiVersion: v1
kind: Pod
metadata:
  name: backend-1
  labels:
    app: backend
status:
  podIP: 10.200.4.10
```

**OPA Resolution:**
```
1. Query K8s API: GET /api/v1/pods?labelSelector=app=frontend
2. Extract Pod IPs: [10.200.3.5, 10.200.3.6]

3. Query K8s API: GET /api/v1/pods?labelSelector=app=backend
4. Extract Pod IPs: [10.200.4.10]

5. Return L4 rules for each source → destination combination
```

**LoxiLB Firewall Rules:**
```json
[
  {
    "sourceIP": "10.200.3.5",
    "destinationIP": "10.200.4.10",
    "protocol": 0,
    "action": "allow"
  },
  {
    "sourceIP": "10.200.3.6",
    "destinationIP": "10.200.4.10",
    "protocol": 0,
    "action": "allow"
  }
]
```

---

## OPA Kubernetes Client Setup

### RBAC Configuration

OPA needs permissions to read Kubernetes resources.

**ServiceAccount + ClusterRole:**
```yaml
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
  resources:
  - pods
  - services
  - namespaces
  - endpoints
  verbs: ["get", "list", "watch"]
- apiGroups: ["apps"]
  resources:
  - deployments
  - replicasets
  - statefulsets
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
```

---

### OPA Deployment with K8s Access

```yaml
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
      serviceAccountName: opa  # Important: uses ServiceAccount with RBAC
      containers:
      - name: opa
        image: openpolicyagent/opa:0.60.0
        args:
        - "run"
        - "--server"
        - "--addr=0.0.0.0:8181"
        - "--config-file=/config/opa-config.yaml"
        ports:
        - containerPort: 8181
        volumeMounts:
        - name: opa-config
          mountPath: /config
        - name: opa-policies
          mountPath: /policies
        env:
        - name: KUBERNETES_SERVICE_HOST
          value: "kubernetes.default.svc"
        - name: KUBERNETES_SERVICE_PORT
          value: "443"
      volumes:
      - name: opa-config
        configMap:
          name: opa-config
      - name: opa-policies
        configMap:
          name: opa-policies
```

---

### OPA Configuration (Kubernetes Client)

**ConfigMap: opa-config**
```yaml
apiVersion: v1
kind: ConfigMap
metadata:
  name: opa-config
  namespace: loxilb-system
data:
  opa-config.yaml: |
    services:
      kubernetes:
        url: https://kubernetes.default.svc
        credentials:
          bearer:
            token_path: /var/run/secrets/kubernetes.io/serviceaccount/token

    bundles:
      loxilb:
        service: kubernetes
        resource: /api/v1/namespaces/loxilb-system/configmaps/opa-policies
        polling:
          min_delay_seconds: 10
          max_delay_seconds: 30
```

---

## Policy Examples

### Example 1: Service-Based Access Control

**Scenario:** Allow traffic to `api` service in `prod` namespace from anywhere.

**OPA Policy (Rego):**
```rego
package loxilb.l4

import future.keywords.if
import data.kubernetes

# Helper: Get Service ClusterIP
get_service_ip(namespace, service_name) := ip if {
    service := kubernetes.services[namespace][service_name]
    ip := service.spec.clusterIP
}

# Helper: Get Service Port
get_service_port(namespace, service_name) := port if {
    service := kubernetes.services[namespace][service_name]
    port := service.spec.ports[0].port
}

# Rule: Allow traffic to prod/api service
firewall_access_rules[rule] if {
    service_ip := get_service_ip("prod", "api")
    service_port := get_service_port("prod", "api")

    rule := {
        "sourceIP": "0.0.0.0/0",
        "destinationIP": service_ip,
        "protocol": 6,  # TCP
        "minDestinationPort": service_port,
        "maxDestinationPort": service_port,
        "action": "allow",
        "preference": 100
    }
}

# Default deny
default_deny_rules[rule] if {
    service_ip := get_service_ip("prod", "api")

    rule := {
        "sourceIP": "0.0.0.0/0",
        "destinationIP": service_ip,
        "protocol": 0,
        "action": "drop",
        "preference": 1000
    }
}
```

**Expected OPA Output:**
```json
{
  "result": {
    "l4": {
      "firewall_access_rules": [
        {
          "sourceIP": "0.0.0.0/0",
          "destinationIP": "10.100.1.10",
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
          "destinationIP": "10.100.1.10",
          "protocol": 0,
          "action": "drop",
          "preference": 1000
        }
      ]
    }
  }
}
```

---

### Example 2: Namespace Isolation

**Scenario:** Isolate `finance` namespace - only allow internal traffic.

**OPA Policy (Rego):**
```rego
package loxilb.l4

import future.keywords.if
import data.kubernetes

# Helper: Get all Pod IPs in namespace
get_namespace_pod_ips(namespace) := ips if {
    pods := kubernetes.pods[namespace]
    ips := [pod.status.podIP | pod := pods[_]]
}

# Helper: Calculate CIDR from Pod IPs (simplified - assumes same subnet)
get_namespace_cidr(namespace) := cidr if {
    ips := get_namespace_pod_ips(namespace)
    count(ips) > 0
    # Simplified: assume /24 subnet for demo
    first_ip := ips[0]
    cidr := concat(".", [split(first_ip, ".")[0], split(first_ip, ".")[1], split(first_ip, ".")[2], "0/24"])
}

# Rule: Allow internal finance namespace traffic
firewall_access_rules[rule] if {
    finance_cidr := get_namespace_cidr("finance")

    rule := {
        "sourceIP": finance_cidr,
        "destinationIP": finance_cidr,
        "protocol": 0,  # All protocols
        "action": "allow",
        "preference": 50
    }
}

# Rule: Block external traffic to finance namespace
default_deny_rules[rule] if {
    finance_cidr := get_namespace_cidr("finance")

    rule := {
        "sourceIP": "0.0.0.0/0",
        "destinationIP": finance_cidr,
        "protocol": 0,
        "action": "drop",
        "preference": 100
    }
}
```

**Expected OPA Output:**
```json
{
  "result": {
    "l4": {
      "firewall_access_rules": [
        {
          "sourceIP": "10.200.5.0/24",
          "destinationIP": "10.200.5.0/24",
          "protocol": 0,
          "action": "allow",
          "preference": 50
        }
      ],
      "default_deny_rules": [
        {
          "sourceIP": "0.0.0.0/0",
          "destinationIP": "10.200.5.0/24",
          "protocol": 0,
          "action": "drop",
          "preference": 100
        }
      ]
    }
  }
}
```

---

### Example 3: Label-Based Microservices Access

**Scenario:** Allow `app=frontend` to access `app=backend` on port 8080.

**OPA Policy (Rego):**
```rego
package loxilb.l4

import future.keywords.if
import data.kubernetes

# Helper: Get Pod IPs by label selector
get_pods_by_label(label_key, label_value) := ips if {
    pods := [pod |
        namespace := kubernetes.namespaces[_];
        pod := kubernetes.pods[namespace.metadata.name][_];
        pod.metadata.labels[label_key] == label_value
    ]
    ips := [pod.status.podIP | pod := pods[_]]
}

# Rule: Allow frontend → backend communication
firewall_access_rules[rule] if {
    frontend_ips := get_pods_by_label("app", "frontend")
    backend_ips := get_pods_by_label("app", "backend")

    frontend_ip := frontend_ips[_]
    backend_ip := backend_ips[_]

    rule := {
        "sourceIP": frontend_ip,
        "destinationIP": backend_ip,
        "protocol": 6,  # TCP
        "minDestinationPort": 8080,
        "maxDestinationPort": 8080,
        "action": "allow",
        "preference": 100
    }
}

# Default deny for backend
default_deny_rules[rule] if {
    backend_ips := get_pods_by_label("app", "backend")
    backend_ip := backend_ips[_]

    rule := {
        "sourceIP": "0.0.0.0/0",
        "destinationIP": backend_ip,
        "protocol": 0,
        "action": "drop",
        "preference": 1000
    }
}
```

**Expected OPA Output:**
```json
{
  "result": {
    "l4": {
      "firewall_access_rules": [
        {
          "sourceIP": "10.200.3.5",
          "destinationIP": "10.200.4.10",
          "protocol": 6,
          "minDestinationPort": 8080,
          "maxDestinationPort": 8080,
          "action": "allow",
          "preference": 100
        },
        {
          "sourceIP": "10.200.3.6",
          "destinationIP": "10.200.4.10",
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
          "destinationIP": "10.200.4.10",
          "protocol": 0,
          "action": "drop",
          "preference": 1000
        }
      ]
    }
  }
}
```

---

### Example 4: Deployment-Based Access Control

**Scenario:** Allow traffic FROM `web-deployment` TO `db-deployment` on port 5432.

**OPA Policy (Rego):**
```rego
package loxilb.l4

import future.keywords.if
import data.kubernetes

# Helper: Get Pod IPs for a Deployment
get_deployment_pod_ips(namespace, deployment_name) := ips if {
    deployment := kubernetes.deployments[namespace][deployment_name]
    selector_labels := deployment.spec.selector.matchLabels

    # Find all pods matching the deployment's label selector
    pods := [pod |
        pod := kubernetes.pods[namespace][_];
        matches_selector(pod.metadata.labels, selector_labels)
    ]

    ips := [pod.status.podIP | pod := pods[_]]
}

# Helper: Check if pod labels match selector
matches_selector(pod_labels, selector) if {
    label_key := object.keys(selector)[_]
    pod_labels[label_key] == selector[label_key]
}

# Rule: Allow web-deployment → db-deployment
firewall_access_rules[rule] if {
    web_ips := get_deployment_pod_ips("prod", "web-deployment")
    db_ips := get_deployment_pod_ips("prod", "db-deployment")

    web_ip := web_ips[_]
    db_ip := db_ips[_]

    rule := {
        "sourceIP": web_ip,
        "destinationIP": db_ip,
        "protocol": 6,  # TCP
        "minDestinationPort": 5432,  # PostgreSQL
        "maxDestinationPort": 5432,
        "action": "allow",
        "preference": 50
    }
}

# Default deny for database
default_deny_rules[rule] if {
    db_ips := get_deployment_pod_ips("prod", "db-deployment")
    db_ip := db_ips[_]

    rule := {
        "sourceIP": "0.0.0.0/0",
        "destinationIP": db_ip,
        "protocol": 0,
        "action": "drop",
        "preference": 100
    }
}
```

**Expected OPA Output:**
```json
{
  "result": {
    "l4": {
      "firewall_access_rules": [
        {
          "sourceIP": "10.200.1.10",
          "destinationIP": "10.200.2.20",
          "protocol": 6,
          "minDestinationPort": 5432,
          "maxDestinationPort": 5432,
          "action": "allow",
          "preference": 50
        },
        {
          "sourceIP": "10.200.1.11",
          "destinationIP": "10.200.2.20",
          "protocol": 6,
          "minDestinationPort": 5432,
          "maxDestinationPort": 5432,
          "action": "allow",
          "preference": 50
        }
      ],
      "default_deny_rules": [
        {
          "sourceIP": "0.0.0.0/0",
          "destinationIP": "10.200.2.20",
          "protocol": 0,
          "action": "drop",
          "preference": 100
        }
      ]
    }
  }
}
```

---

## Complete Test Cases

### Test Case 1: Service-Based Policy

**Objective:** Verify OPA resolves Service to ClusterIP and generates correct firewall rules.

**Setup:**
```yaml
# test/k8s/service-test.yaml
apiVersion: v1
kind: Namespace
metadata:
  name: test-service
---
apiVersion: v1
kind: Service
metadata:
  name: api
  namespace: test-service
spec:
  clusterIP: 10.100.1.10
  selector:
    app: api
  ports:
  - port: 8080
    protocol: TCP
---
apiVersion: v1
kind: Pod
metadata:
  name: api-pod
  namespace: test-service
  labels:
    app: api
spec:
  containers:
  - name: api
    image: nginx:alpine
    ports:
    - containerPort: 8080
```

**OPA Policy:**
```rego
# test/policies/service-policy.rego
package loxilb.l4

import future.keywords.if

# Mock data for testing (replace with real K8s query in production)
mock_kubernetes_data := {
    "services": {
        "test-service": {
            "api": {
                "spec": {
                    "clusterIP": "10.100.1.10",
                    "ports": [{"port": 8080}]
                }
            }
        }
    }
}

firewall_access_rules[rule] if {
    service := mock_kubernetes_data.services["test-service"]["api"]

    rule := {
        "sourceIP": "0.0.0.0/0",
        "destinationIP": service.spec.clusterIP,
        "protocol": 6,
        "minDestinationPort": service.spec.ports[0].port,
        "maxDestinationPort": service.spec.ports[0].port,
        "action": "allow",
        "preference": 100
    }
}
```

**Test Script:**
```bash
#!/bin/bash
# test/service-policy-test.sh

set -e

echo "=== Test Case 1: Service-Based Policy ==="

# 1. Deploy test resources
kubectl apply -f test/k8s/service-test.yaml

# 2. Wait for service ready
kubectl wait --for=condition=Ready pod/api-pod -n test-service --timeout=60s

# 3. Query OPA for policy
OPA_RESPONSE=$(curl -s http://opa.loxilb-system.svc.cluster.local:8181/v1/data/loxilb/l4)

# 4. Verify response contains expected rule
echo "$OPA_RESPONSE" | jq -e '.result.l4.firewall_access_rules[] |
    select(.destinationIP == "10.100.1.10" and
           .minDestinationPort == 8080 and
           .action == "allow")'

if [ $? -eq 0 ]; then
    echo "✅ PASS: Service-based policy resolved correctly"
else
    echo "❌ FAIL: Service-based policy not found"
    exit 1
fi

# 5. Wait for watcher sync (30s + buffer)
sleep 35

# 6. Verify LoxiLB firewall rule deployed
loxicmd get firewall | grep "10.100.1.10" | grep "8080"

if [ $? -eq 0 ]; then
    echo "✅ PASS: Firewall rule deployed to LoxiLB"
else
    echo "❌ FAIL: Firewall rule not deployed"
    exit 1
fi

echo "✅ Test Case 1: PASSED"
```

**Expected Results:**
1. ✅ OPA resolves `service=api` → `10.100.1.10:8080`
2. ✅ Watcher fetches rule and deploys to LoxiLB
3. ✅ Traffic to `10.100.1.10:8080` is allowed

---

### Test Case 2: Namespace Isolation

**Objective:** Verify namespace-based Pod IP aggregation and isolation.

**Setup:**
```yaml
# test/k8s/namespace-test.yaml
apiVersion: v1
kind: Namespace
metadata:
  name: finance
---
apiVersion: v1
kind: Pod
metadata:
  name: finance-app-1
  namespace: finance
spec:
  containers:
  - name: app
    image: nginx:alpine
---
apiVersion: v1
kind: Pod
metadata:
  name: finance-app-2
  namespace: finance
spec:
  containers:
  - name: app
    image: nginx:alpine
---
apiVersion: v1
kind: Namespace
metadata:
  name: external
---
apiVersion: v1
kind: Pod
metadata:
  name: external-client
  namespace: external
spec:
  containers:
  - name: client
    image: curlimages/curl:latest
    command: ["sleep", "3600"]
```

**OPA Policy:**
```rego
# test/policies/namespace-isolation.rego
package loxilb.l4

import future.keywords.if

# Mock K8s data
mock_kubernetes_data := {
    "pods": {
        "finance": [
            {"status": {"podIP": "10.200.5.10"}},
            {"status": {"podIP": "10.200.5.11"}}
        ]
    }
}

# Calculate namespace CIDR (simplified)
finance_cidr := "10.200.5.0/24"

# Allow internal finance traffic
firewall_access_rules[rule] if {
    rule := {
        "sourceIP": finance_cidr,
        "destinationIP": finance_cidr,
        "protocol": 0,
        "action": "allow",
        "preference": 50
    }
}

# Block external traffic to finance
default_deny_rules[rule] if {
    rule := {
        "sourceIP": "0.0.0.0/0",
        "destinationIP": finance_cidr,
        "protocol": 0,
        "action": "drop",
        "preference": 100
    }
}
```

**Test Script:**
```bash
#!/bin/bash
# test/namespace-isolation-test.sh

set -e

echo "=== Test Case 2: Namespace Isolation ==="

# 1. Deploy test resources
kubectl apply -f test/k8s/namespace-test.yaml

# 2. Wait for pods ready
kubectl wait --for=condition=Ready pod/finance-app-1 -n finance --timeout=60s
kubectl wait --for=condition=Ready pod/finance-app-2 -n finance --timeout=60s
kubectl wait --for=condition=Ready pod/external-client -n external --timeout=60s

# 3. Get Pod IPs
FINANCE_IP_1=$(kubectl get pod finance-app-1 -n finance -o jsonpath='{.status.podIP}')
FINANCE_IP_2=$(kubectl get pod finance-app-2 -n finance -o jsonpath='{.status.podIP}')
EXTERNAL_IP=$(kubectl get pod external-client -n external -o jsonpath='{.status.podIP}')

echo "Finance Pod 1: $FINANCE_IP_1"
echo "Finance Pod 2: $FINANCE_IP_2"
echo "External Pod: $EXTERNAL_IP"

# 4. Wait for watcher sync
sleep 35

# 5. Test internal finance communication (should succeed)
kubectl exec -n finance finance-app-1 -- curl -s --connect-timeout 5 http://$FINANCE_IP_2/

if [ $? -eq 0 ]; then
    echo "✅ PASS: Internal finance communication allowed"
else
    echo "❌ FAIL: Internal finance communication blocked"
    exit 1
fi

# 6. Test external → finance communication (should fail)
kubectl exec -n external external-client -- curl -s --connect-timeout 5 http://$FINANCE_IP_1/ 2>/dev/null

if [ $? -ne 0 ]; then
    echo "✅ PASS: External → finance communication blocked"
else
    echo "❌ FAIL: External → finance communication allowed (should be blocked)"
    exit 1
fi

echo "✅ Test Case 2: PASSED"
```

**Expected Results:**
1. ✅ OPA resolves `namespace=finance` → `10.200.5.0/24`
2. ✅ Internal traffic within finance namespace is allowed
3. ✅ External traffic to finance namespace is blocked

---

### Test Case 3: Label-Based Microservices

**Objective:** Verify label-selector based Pod IP resolution.

**Setup:**
```yaml
# test/k8s/label-test.yaml
apiVersion: v1
kind: Namespace
metadata:
  name: microservices
---
apiVersion: v1
kind: Pod
metadata:
  name: frontend-1
  namespace: microservices
  labels:
    app: frontend
    tier: web
spec:
  containers:
  - name: frontend
    image: nginx:alpine
---
apiVersion: v1
kind: Pod
metadata:
  name: frontend-2
  namespace: microservices
  labels:
    app: frontend
    tier: web
spec:
  containers:
  - name: frontend
    image: nginx:alpine
---
apiVersion: v1
kind: Pod
metadata:
  name: backend-1
  namespace: microservices
  labels:
    app: backend
    tier: api
spec:
  containers:
  - name: backend
    image: nginx:alpine
    ports:
    - containerPort: 8080
```

**OPA Policy:**
```rego
# test/policies/label-policy.rego
package loxilb.l4

import future.keywords.if

# Mock K8s data
mock_kubernetes_data := {
    "pods": {
        "microservices": [
            {
                "metadata": {"labels": {"app": "frontend"}},
                "status": {"podIP": "10.200.3.5"}
            },
            {
                "metadata": {"labels": {"app": "frontend"}},
                "status": {"podIP": "10.200.3.6"}
            },
            {
                "metadata": {"labels": {"app": "backend"}},
                "status": {"podIP": "10.200.4.10"}
            }
        ]
    }
}

# Get frontend Pod IPs
frontend_ips := [pod.status.podIP |
    pod := mock_kubernetes_data.pods.microservices[_];
    pod.metadata.labels.app == "frontend"
]

# Get backend Pod IPs
backend_ips := [pod.status.podIP |
    pod := mock_kubernetes_data.pods.microservices[_];
    pod.metadata.labels.app == "backend"
]

# Allow frontend → backend
firewall_access_rules[rule] if {
    frontend_ip := frontend_ips[_]
    backend_ip := backend_ips[_]

    rule := {
        "sourceIP": frontend_ip,
        "destinationIP": backend_ip,
        "protocol": 6,
        "minDestinationPort": 8080,
        "maxDestinationPort": 8080,
        "action": "allow",
        "preference": 100
    }
}

# Block all other traffic to backend
default_deny_rules[rule] if {
    backend_ip := backend_ips[_]

    rule := {
        "sourceIP": "0.0.0.0/0",
        "destinationIP": backend_ip,
        "protocol": 0,
        "action": "drop",
        "preference": 1000
    }
}
```

**Test Script:**
```bash
#!/bin/bash
# test/label-policy-test.sh

set -e

echo "=== Test Case 3: Label-Based Policy ==="

# 1. Deploy test resources
kubectl apply -f test/k8s/label-test.yaml

# 2. Wait for pods ready
kubectl wait --for=condition=Ready pod -l app=frontend -n microservices --timeout=60s
kubectl wait --for=condition=Ready pod -l app=backend -n microservices --timeout=60s

# 3. Get Pod IPs
FRONTEND_1_IP=$(kubectl get pod frontend-1 -n microservices -o jsonpath='{.status.podIP}')
FRONTEND_2_IP=$(kubectl get pod frontend-2 -n microservices -o jsonpath='{.status.podIP}')
BACKEND_IP=$(kubectl get pod backend-1 -n microservices -o jsonpath='{.status.podIP}')

echo "Frontend-1: $FRONTEND_1_IP"
echo "Frontend-2: $FRONTEND_2_IP"
echo "Backend: $BACKEND_IP"

# 4. Query OPA policy
OPA_RESPONSE=$(curl -s http://opa.loxilb-system.svc.cluster.local:8181/v1/data/loxilb/l4)

# 5. Verify rules exist for both frontend pods → backend
echo "$OPA_RESPONSE" | jq -e ".result.l4.firewall_access_rules[] |
    select(.sourceIP == \"$FRONTEND_1_IP\" and
           .destinationIP == \"$BACKEND_IP\" and
           .minDestinationPort == 8080)"

echo "$OPA_RESPONSE" | jq -e ".result.l4.firewall_access_rules[] |
    select(.sourceIP == \"$FRONTEND_2_IP\" and
           .destinationIP == \"$BACKEND_IP\" and
           .minDestinationPort == 8080)"

if [ $? -eq 0 ]; then
    echo "✅ PASS: Label-based policy resolved correctly"
else
    echo "❌ FAIL: Label-based policy missing rules"
    exit 1
fi

# 6. Wait for watcher sync
sleep 35

# 7. Test frontend → backend (should succeed)
kubectl exec -n microservices frontend-1 -- curl -s --connect-timeout 5 http://$BACKEND_IP:8080/

if [ $? -eq 0 ]; then
    echo "✅ PASS: Frontend → Backend communication allowed"
else
    echo "❌ FAIL: Frontend → Backend communication blocked"
    exit 1
fi

echo "✅ Test Case 3: PASSED"
```

**Expected Results:**
1. ✅ OPA resolves `app=frontend` → `[10.200.3.5, 10.200.3.6]`
2. ✅ OPA resolves `app=backend` → `[10.200.4.10]`
3. ✅ Rules created for both frontend pods → backend
4. ✅ Frontend pods can reach backend on port 8080

---

### Test Case 4: Dynamic Pod Scaling

**Objective:** Verify policies adapt when Pods scale up/down.

**Setup:**
```yaml
# test/k8s/scaling-test.yaml
apiVersion: v1
kind: Namespace
metadata:
  name: scaling
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: web
  namespace: scaling
spec:
  replicas: 2
  selector:
    matchLabels:
      app: web
  template:
    metadata:
      labels:
        app: web
    spec:
      containers:
      - name: web
        image: nginx:alpine
---
apiVersion: v1
kind: Service
metadata:
  name: api
  namespace: scaling
spec:
  clusterIP: 10.100.2.20
  selector:
    app: api
  ports:
  - port: 8080
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: api
  namespace: scaling
spec:
  replicas: 1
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
        image: nginx:alpine
        ports:
        - containerPort: 8080
```

**OPA Policy (Dynamic):**
```rego
# test/policies/scaling-policy.rego
package loxilb.l4

import future.keywords.if

# In production, this queries real K8s API
# For demo, mock data that changes based on scaling
web_pods_count := 2  # Will be 3 after scaling

# Get web pod IPs (dynamically)
get_web_pod_ips := ips if {
    # Query K8s API: GET /api/v1/namespaces/scaling/pods?labelSelector=app=web
    # Returns different IPs based on current replica count
    ips := ["10.200.6.10", "10.200.6.11"]  # 2 replicas
    # After scaling: ["10.200.6.10", "10.200.6.11", "10.200.6.12"]  # 3 replicas
}

# Get API service IP
api_service_ip := "10.100.2.20"

# Allow web → api
firewall_access_rules[rule] if {
    web_ips := get_web_pod_ips
    web_ip := web_ips[_]

    rule := {
        "sourceIP": web_ip,
        "destinationIP": api_service_ip,
        "protocol": 6,
        "minDestinationPort": 8080,
        "maxDestinationPort": 8080,
        "action": "allow",
        "preference": 100
    }
}
```

**Test Script:**
```bash
#!/bin/bash
# test/scaling-test.sh

set -e

echo "=== Test Case 4: Dynamic Pod Scaling ==="

# 1. Deploy test resources (replicas=2)
kubectl apply -f test/k8s/scaling-test.yaml

# 2. Wait for pods ready
kubectl wait --for=condition=Ready pod -l app=web -n scaling --timeout=60s

# 3. Query OPA (should have 2 web pod rules)
OPA_RESPONSE=$(curl -s http://opa.loxilb-system.svc.cluster.local:8181/v1/data/loxilb/l4)
WEB_RULES_COUNT=$(echo "$OPA_RESPONSE" | jq '[.result.l4.firewall_access_rules[] | select(.destinationIP == "10.100.2.20")] | length')

echo "Initial web rules count: $WEB_RULES_COUNT"

if [ "$WEB_RULES_COUNT" -eq 2 ]; then
    echo "✅ PASS: Initial state has 2 web pod rules"
else
    echo "❌ FAIL: Expected 2 rules, got $WEB_RULES_COUNT"
    exit 1
fi

# 4. Scale up to 3 replicas
kubectl scale deployment/web -n scaling --replicas=3

# 5. Wait for new pod ready
kubectl wait --for=condition=Ready pod -l app=web -n scaling --timeout=60s

# 6. Wait for OPA to detect change + watcher sync (30s polling)
sleep 35

# 7. Query OPA again (should now have 3 web pod rules)
OPA_RESPONSE=$(curl -s http://opa.loxilb-system.svc.cluster.local:8181/v1/data/loxilb/l4)
WEB_RULES_COUNT=$(echo "$OPA_RESPONSE" | jq '[.result.l4.firewall_access_rules[] | select(.destinationIP == "10.100.2.20")] | length')

echo "After scaling web rules count: $WEB_RULES_COUNT"

if [ "$WEB_RULES_COUNT" -eq 3 ]; then
    echo "✅ PASS: After scaling has 3 web pod rules"
else
    echo "❌ FAIL: Expected 3 rules after scaling, got $WEB_RULES_COUNT"
    exit 1
fi

# 8. Verify LoxiLB has 3 rules deployed
LOXILB_RULES=$(loxicmd get firewall | grep "10.100.2.20" | wc -l)

if [ "$LOXILB_RULES" -eq 3 ]; then
    echo "✅ PASS: LoxiLB firewall updated with 3 rules"
else
    echo "❌ FAIL: LoxiLB has $LOXILB_RULES rules, expected 3"
    exit 1
fi

echo "✅ Test Case 4: PASSED"
```

**Expected Results:**
1. ✅ Initial state: 2 web pods → 2 firewall rules
2. ✅ Scale to 3 replicas
3. ✅ OPA detects new pod, returns 3 rules
4. ✅ Watcher syncs and deploys 3 rules to LoxiLB
5. ✅ All 3 web pods can reach API service

---

### Test Case 5: Multi-Namespace Service Mesh

**Objective:** Complex scenario with multiple namespaces and services.

**Setup:**
```yaml
# test/k8s/mesh-test.yaml
# Namespace: frontend
apiVersion: v1
kind: Namespace
metadata:
  name: frontend
---
apiVersion: v1
kind: Service
metadata:
  name: web
  namespace: frontend
spec:
  clusterIP: 10.100.3.10
  selector:
    app: web
  ports:
  - port: 80

---
# Namespace: backend
apiVersion: v1
kind: Namespace
metadata:
  name: backend
---
apiVersion: v1
kind: Service
metadata:
  name: api
  namespace: backend
spec:
  clusterIP: 10.100.3.20
  selector:
    app: api
  ports:
  - port: 8080

---
# Namespace: data
apiVersion: v1
kind: Namespace
metadata:
  name: data
---
apiVersion: v1
kind: Service
metadata:
  name: database
  namespace: data
spec:
  clusterIP: 10.100.3.30
  selector:
    app: postgres
  ports:
  - port: 5432
```

**OPA Policy (Service Mesh):**
```rego
# test/policies/mesh-policy.rego
package loxilb.l4

import future.keywords.if

# Service mesh topology
services := {
    "frontend": {"web": {"ip": "10.100.3.10", "port": 80}},
    "backend": {"api": {"ip": "10.100.3.20", "port": 8080}},
    "data": {"database": {"ip": "10.100.3.30", "port": 5432}}
}

# Get namespace CIDR (mock)
namespace_cidrs := {
    "frontend": "10.200.10.0/24",
    "backend": "10.200.11.0/24",
    "data": "10.200.12.0/24"
}

# Rule 1: Frontend namespace → Backend API service
firewall_access_rules[rule] if {
    rule := {
        "sourceIP": namespace_cidrs.frontend,
        "destinationIP": services.backend.api.ip,
        "protocol": 6,
        "minDestinationPort": services.backend.api.port,
        "maxDestinationPort": services.backend.api.port,
        "action": "allow",
        "preference": 100
    }
}

# Rule 2: Backend namespace → Data database service
firewall_access_rules[rule] if {
    rule := {
        "sourceIP": namespace_cidrs.backend,
        "destinationIP": services.data.database.ip,
        "protocol": 6,
        "minDestinationPort": services.data.database.port,
        "maxDestinationPort": services.data.database.port,
        "action": "allow",
        "preference": 100
    }
}

# Rule 3: Block frontend → database (no direct access)
default_deny_rules[rule] if {
    rule := {
        "sourceIP": namespace_cidrs.frontend,
        "destinationIP": services.data.database.ip,
        "protocol": 0,
        "action": "drop",
        "preference": 50
    }
}

# Rule 4: Default deny all cross-namespace traffic
default_deny_rules[rule] if {
    ns_cidr := namespace_cidrs[_]

    rule := {
        "sourceIP": ns_cidr,
        "destinationIP": "0.0.0.0/0",
        "protocol": 0,
        "action": "drop",
        "preference": 1000
    }
}
```

**Test Script:**
```bash
#!/bin/bash
# test/mesh-test.sh

set -e

echo "=== Test Case 5: Multi-Namespace Service Mesh ==="

# 1. Deploy test resources
kubectl apply -f test/k8s/mesh-test.yaml

# 2. Wait for services
sleep 10

# 3. Query OPA policy
OPA_RESPONSE=$(curl -s http://opa.loxilb-system.svc.cluster.local:8181/v1/data/loxilb/l4)

# 4. Verify Rule 1: frontend → backend API
echo "Checking Rule 1: frontend → backend API"
echo "$OPA_RESPONSE" | jq -e '.result.l4.firewall_access_rules[] |
    select(.sourceIP == "10.200.10.0/24" and
           .destinationIP == "10.100.3.20" and
           .minDestinationPort == 8080 and
           .action == "allow")'

# 5. Verify Rule 2: backend → data database
echo "Checking Rule 2: backend → data database"
echo "$OPA_RESPONSE" | jq -e '.result.l4.firewall_access_rules[] |
    select(.sourceIP == "10.200.11.0/24" and
           .destinationIP == "10.100.3.30" and
           .minDestinationPort == 5432 and
           .action == "allow")'

# 6. Verify Rule 3: frontend → database is BLOCKED
echo "Checking Rule 3: frontend → database is blocked"
echo "$OPA_RESPONSE" | jq -e '.result.l4.default_deny_rules[] |
    select(.sourceIP == "10.200.10.0/24" and
           .destinationIP == "10.100.3.30" and
           .action == "drop")'

if [ $? -eq 0 ]; then
    echo "✅ PASS: Service mesh topology correctly configured"
else
    echo "❌ FAIL: Service mesh topology missing rules"
    exit 1
fi

# 7. Wait for watcher sync
sleep 35

# 8. Verify all rules deployed to LoxiLB
ALLOW_RULES=$(loxicmd get firewall | grep "allow" | wc -l)
DENY_RULES=$(loxicmd get firewall | grep "drop" | wc -l)

echo "LoxiLB Allow Rules: $ALLOW_RULES"
echo "LoxiLB Deny Rules: $DENY_RULES"

if [ "$ALLOW_RULES" -ge 2 ] && [ "$DENY_RULES" -ge 2 ]; then
    echo "✅ PASS: Service mesh rules deployed to LoxiLB"
else
    echo "❌ FAIL: Incomplete rule deployment"
    exit 1
fi

echo "✅ Test Case 5: PASSED"
```

**Expected Results:**
1. ✅ Frontend can access Backend API
2. ✅ Backend can access Database
3. ✅ Frontend CANNOT access Database directly
4. ✅ All cross-namespace traffic is controlled

---

## Deployment Guide

### Step 1: Deploy OPA with Kubernetes RBAC

```bash
# Create namespace
kubectl create namespace loxilb-system

# Deploy OPA with K8s client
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
  resources: ["pods", "services", "namespaces", "endpoints"]
  verbs: ["get", "list", "watch"]
- apiGroups: ["apps"]
  resources: ["deployments", "replicasets", "statefulsets"]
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
  loxilb-l4.rego: |
    package loxilb.l4

    import future.keywords.if

    # Your K8s-aware policies here
    # (Use examples from Policy Examples section)
EOF
```

---

### Step 3: Enable LoxiLB Policy Watcher

```bash
# LoxiLB DaemonSet is already deployed
# Just enable OPA passive mode

kubectl set env daemonset/loxilb -n kube-system \
  OPA_PASSIVE_MODE=true \
  OPA_URL=http://opa.loxilb-system.svc.cluster.local:8181 \
  OPA_POLICY_PATH=loxilb/l4 \
  OPA_POLL_INTERVAL=30s
```

---

### Step 4: Verify End-to-End

```bash
# 1. Check OPA is running
kubectl get pods -n loxilb-system -l app=opa

# 2. Test OPA API
kubectl run -it --rm debug --image=curlimages/curl --restart=Never -- \
  curl http://opa.loxilb-system.svc.cluster.local:8181/v1/data/loxilb/l4

# 3. Check Watcher logs
kubectl logs -n kube-system -l app=loxilb | grep "OPA-Watcher"

# 4. Verify firewall rules deployed
loxicmd get firewall
```

---

## Troubleshooting

### Problem 1: OPA Cannot Access Kubernetes API

**Symptoms:**
```
OPA logs: "error querying Kubernetes API: Unauthorized"
```

**Diagnosis:**
```bash
# Check ServiceAccount
kubectl get sa opa -n loxilb-system

# Check ClusterRoleBinding
kubectl get clusterrolebinding opa-kubernetes-reader -o yaml

# Test API access from OPA pod
kubectl exec -it -n loxilb-system opa-xxx -- \
  curl -k -H "Authorization: Bearer $(cat /var/run/secrets/kubernetes.io/serviceaccount/token)" \
  https://kubernetes.default.svc/api/v1/pods
```

**Solution:**
```bash
# Recreate RBAC
kubectl delete clusterrolebinding opa-kubernetes-reader
kubectl apply -f rbac.yaml
```

---

### Problem 2: OPA Policies Not Resolving IPs

**Symptoms:**
```
OPA returns empty result or no firewall_access_rules
```

**Diagnosis:**
```bash
# Test OPA policy directly
kubectl exec -it -n loxilb-system opa-xxx -- opa eval \
  --data /policies/loxilb-l4.rego \
  --input <(echo '{}') \
  'data.loxilb.l4'

# Check OPA policy syntax
kubectl exec -it -n loxilb-system opa-xxx -- opa check /policies/loxilb-l4.rego
```

**Solution:**
```bash
# Fix policy syntax errors
kubectl edit configmap opa-policies -n loxilb-system

# Restart OPA to reload policies
kubectl rollout restart deployment/opa -n loxilb-system
```

---

### Problem 3: Rules Not Adapting to Pod Scaling

**Symptoms:**
```
Scaled deployment, but firewall rules don't update
```

**Diagnosis:**
```bash
# Check if OPA sees new pods
kubectl exec -it -n loxilb-system opa-xxx -- \
  curl -k -H "Authorization: Bearer $(cat /var/run/secrets/kubernetes.io/serviceaccount/token)" \
  https://kubernetes.default.svc/api/v1/pods?labelSelector=app=web

# Check watcher sync interval
kubectl get pods -n kube-system loxilb-xxx -o yaml | grep OPA_POLL_INTERVAL
```

**Solution:**
```bash
# Wait for next sync cycle (default 30s)
# Or force restart to trigger immediate sync
kubectl rollout restart daemonset/loxilb -n kube-system
```

---

## Best Practices

### 1. Policy Organization

**✅ DO:**
- Separate policies by namespace or service
- Use helper functions for K8s queries
- Comment complex logic
- Version control policies (GitOps)

**❌ DON'T:**
- Mix IP-based and K8s-based rules in same policy
- Hardcode IP addresses (use dynamic queries)
- Create overly complex policies

---

### 2. Performance Optimization

**CIDR Aggregation:**
```rego
# Good: Aggregate Pod IPs into CIDR
namespace_cidr := "10.200.5.0/24"

# Bad: Create rule for every Pod IP
firewall_access_rules[rule] if {
    pod_ip := ["10.200.5.10", "10.200.5.11", "10.200.5.12"][_]
    # ... creates 3 rules
}
```

**Rule Minimization:**
```rego
# Good: Single rule with port range
rule := {
    "minDestinationPort": 8080,
    "maxDestinationPort": 8090
}

# Bad: Multiple rules for each port
# ... creates 11 rules (8080-8090)
```

---

### 3. Testing Strategy

1. **Unit Test OPA Policies:**
   - Use `opa test` for policy logic
   - Mock Kubernetes data

2. **Integration Test:**
   - Deploy in staging cluster
   - Verify rule resolution

3. **E2E Test:**
   - Test actual traffic filtering
   - Verify scaling scenarios

---

### 4. Monitoring

**Key Metrics:**
- OPA query latency
- Number of resolved rules
- Watcher sync success rate
- Firewall rule count

**Alerting:**
```yaml
- alert: OPAKubernetesQueryFailed
  expr: opa_kubernetes_api_errors_total > 10
  for: 5m
  annotations:
    summary: "OPA cannot query Kubernetes API"

- alert: FirewallRuleCountAnomaly
  expr: abs(delta(loxilb_firewall_rules_total[5m])) > 100
  annotations:
    summary: "Unusual firewall rule changes"
```

---

## Summary

### Architecture Recap

```
┌─────────────────────────────────────────────────────────┐
│ OPA Policy (Rego)                                       │
│ • Queries K8s API Server                                │
│ • Resolves Service/Deployment/Namespace → IPs           │
│ • Returns pure L4 rules (IP + Port + Protocol)          │
└──────────────────────┬──────────────────────────────────┘
                       │ REST API
                       ▼
┌─────────────────────────────────────────────────────────┐
│ Policy Watcher (Simple, No K8s Knowledge)               │
│ • Polls OPA every 30s                                   │
│ • Deploys IP-based rules to LoxiLB                      │
└──────────────────────┬──────────────────────────────────┘
                       │ LoxiLB API
                       ▼
┌─────────────────────────────────────────────────────────┐
│ LoxiLB eBPF Firewall                                    │
│ • Enforces L4 filtering (IP/Port/Protocol)              │
└─────────────────────────────────────────────────────────┘
```

### Key Takeaways

1. ✅ **Watcher stays simple** (no K8s dependencies)
2. ✅ **OPA does translation** (K8s abstractions → IPs)
3. ✅ **Policies are flexible** (Service/Namespace/Label-based)
4. ✅ **Dynamic updates** (adapts to Pod scaling)
5. ✅ **Testable** (clear separation of concerns)

### What We Covered

- ✅ How K8s abstractions map to L4 IPs
- ✅ OPA Kubernetes client setup (RBAC, ServiceAccount)
- ✅ 4 detailed policy examples (Service, Namespace, Label, Deployment)
- ✅ 5 complete test cases with scripts
- ✅ Deployment guide
- ✅ Troubleshooting and best practices

---

**END OF DOCUMENT**
