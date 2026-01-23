# OPA L4 Policy Watcher - Deployment Guide

**Document:** OPA_L4_DEPLOYMENT.md
**Version:** 2.0
**Date:** 2026-01-13
**Audience:** DevOps Engineers, Platform Engineers, SREs

---

## Table of Contents

1. [Deployment Overview](#deployment-overview)
2. [Prerequisites](#prerequisites)
3. [In-Cluster Deployment](#in-cluster-deployment)
4. [External Deployment](#external-deployment)
5. [Configuration Reference](#configuration-reference)
6. [Health Checks and Monitoring](#health-checks-and-monitoring)
7. [Troubleshooting](#troubleshooting)
8. [Production Checklist](#production-checklist)

---

## Deployment Overview

OPA L4 Policy Watcher can be deployed in two primary configurations:

### Deployment Model 1: In-Cluster (Recommended)
**Architecture:** OPA + LoxiLB both running inside Kubernetes cluster

```
┌─────────────────────────────────────┐
│         Kubernetes Cluster          │
│  ┌─────────────┐  ┌──────────────┐ │
│  │   LoxiLB    │→ │ OPA Server   │ │
│  │  (DaemonSet)│  │ (Deployment) │ │
│  └─────────────┘  └──────────────┘ │
└─────────────────────────────────────┘
```

- **Latency:** < 10 ms (localhost communication)
- **Use Case:** Kubernetes LoadBalancer services
- **Complexity:** Low to Medium

### Deployment Model 2: External LoadBalancer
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
└─────────────────────────────────────┘
```

- **Latency:** < 50 ms (network communication)
- **Use Case:** External load balancer with centralized OPA
- **Complexity:** Medium to High

---

## Prerequisites

### Infrastructure Requirements

**Kubernetes Cluster:**
- Kubernetes 1.19+ (for LoadBalancer service support)
- CNI plugin: Calico, Flannel, Cilium, or Weave
- Node operating system: Ubuntu 20.04+, RedHat 9+

**Node Requirements:**
- Linux kernel 4.19+ (for eBPF support)
- Privileged container support or `CAP_SYS_ADMIN` capability
- BPF filesystem mounted at `/sys/fs/bpf`

**Resource Requirements (per LoxiLB pod):**
```yaml
resources:
  requests:
    memory: "512Mi"
    cpu: "500m"
  limits:
    memory: "2Gi"
    cpu: "2000m"
```

**OPA Server Requirements (per OPA pod):**
```yaml
resources:
  requests:
    memory: "256Mi"
    cpu: "250m"
  limits:
    memory: "1Gi"
    cpu: "1000m"
```

### Software Dependencies

**LoxiLB:**
- Docker image: `ghcr.io/loxilb-io/loxilb:latest`
- OPA watcher enabled build: `OPA_ENABLED=1`

**OPA Server:**
- Docker image: `openpolicyagent/opa:latest-rootless`
- Minimum version: 0.45.0

---

## In-Cluster Deployment

### Step 1: Deploy OPA Server

**OPA Deployment Manifest** (`opa-deployment.yaml`):

```yaml
apiVersion: v1
kind: ConfigMap
metadata:
  name: opa-policies
  namespace: loxilb-system
data:
  firewall-policy.rego: |
    package loxilb.l4

    # Office network allowlist
    office_network := "10.0.0.0/8"
    prod_api := "10.100.1.10"

    firewall_access_rules[rule] {
        rule := {
            "sourceIP": office_network,
            "destinationIP": prod_api,
            "protocol": 0,
            "minSourcePort": 0,
            "maxSourcePort": 65535,
            "minDestinationPort": 0,
            "maxDestinationPort": 65535,
            "action": "allow",
            "preference": 100
        }
    }

    default_deny_rules[rule] {
        rule := {
            "sourceIP": "0.0.0.0/0",
            "destinationIP": prod_api,
            "protocol": 0,
            "minSourcePort": 0,
            "maxSourcePort": 65535,
            "minDestinationPort": 0,
            "maxDestinationPort": 65535,
            "action": "drop",
            "preference": 1000
        }
    }

---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: opa
  namespace: loxilb-system
  labels:
    app: opa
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
      containers:
      - name: opa
        image: openpolicyagent/opa:latest-rootless
        ports:
        - containerPort: 8181
          name: http
        args:
        - "run"
        - "--server"
        - "--addr=0.0.0.0:8181"
        - "--log-level=info"
        - "--log-format=json"
        - "/policies"
        volumeMounts:
        - name: opa-policies
          mountPath: /policies
          readOnly: true
        livenessProbe:
          httpGet:
            path: /health
            port: 8181
          initialDelaySeconds: 10
          periodSeconds: 5
        readinessProbe:
          httpGet:
            path: /health?bundle=true
            port: 8181
          initialDelaySeconds: 10
          periodSeconds: 5
        resources:
          requests:
            memory: "256Mi"
            cpu: "250m"
          limits:
            memory: "1Gi"
            cpu: "1000m"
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
  - protocol: TCP
    port: 8181
    targetPort: 8181
  type: ClusterIP
```

**Deploy OPA:**
```bash
# Create namespace
kubectl create namespace loxilb-system

# Apply manifests
kubectl apply -f opa-deployment.yaml

# Verify OPA is running
kubectl get pods -n loxilb-system -l app=opa

# Test OPA health
kubectl port-forward -n loxilb-system svc/opa 8181:8181 &
curl http://localhost:8181/health
```

---

### Step 2: Deploy LoxiLB with OPA Watcher Enabled

**LoxiLB DaemonSet Manifest** (`loxilb-daemonset.yaml`):

```yaml
apiVersion: apps/v1
kind: DaemonSet
metadata:
  name: loxilb
  namespace: kube-system
spec:
  selector:
    matchLabels:
      app: loxilb
  template:
    metadata:
      labels:
        app: loxilb
    spec:
      hostNetwork: true
      dnsPolicy: ClusterFirstWithHostNet
      tolerations:
      - key: node-role.kubernetes.io/master
        operator: Exists
        effect: NoSchedule
      - key: node-role.kubernetes.io/control-plane
        operator: Exists
        effect: NoSchedule
      serviceAccountName: loxilb
      containers:
      - name: loxilb
        image: ghcr.io/loxilb-io/loxilb:latest
        imagePullPolicy: Always
        command: [ "/root/loxilb-io/loxilb/loxilb" ]
        ports:
        - containerPort: 11111
          name: api
          protocol: TCP
        - containerPort: 179
          name: bgp
          protocol: TCP
        securityContext:
          privileged: true
          capabilities:
            add:
            - SYS_ADMIN
        env:
        # OPA Policy Watcher Configuration
        - name: OPA_PASSIVE_MODE
          value: "true"
        - name: OPA_URL
          value: "http://opa.loxilb-system.svc.cluster.local:8181"
        - name: OPA_POLICY_PATH
          value: "loxilb/l4"
        - name: OPA_TIMEOUT
          value: "5s"
        - name: OPA_POLL_INTERVAL
          value: "30s"
        - name: OPA_INITIAL_DELAY
          value: "10s"
        - name: OPA_STATE_PATH
          value: "/var/lib/loxilb/opa_state.json"
        - name: OPA_PERSIST_STATE
          value: "true"
        - name: OPA_CIRCUIT_BREAKER_ENABLED
          value: "true"
        - name: OPA_CIRCUIT_BREAKER_FAILURE_THRESHOLD
          value: "5"
        - name: OPA_CIRCUIT_BREAKER_SUCCESS_THRESHOLD
          value: "2"
        - name: OPA_CIRCUIT_BREAKER_TIMEOUT
          value: "60s"

        # General LoxiLB Configuration
        - name: LOXILB_PROMETHEUS
          value: "true"
        - name: LOXILB_PROMETHEUS_PORT
          value: "8080"

        volumeMounts:
        - name: sys-fs-bpf
          mountPath: /sys/fs/bpf
          mountPropagation: Bidirectional
        - name: loxilb-state
          mountPath: /var/lib/loxilb

        livenessProbe:
          httpGet:
            path: /healthz
            port: 11111
          initialDelaySeconds: 30
          periodSeconds: 10
        readinessProbe:
          httpGet:
            path: /readyz
            port: 11111
          initialDelaySeconds: 10
          periodSeconds: 5
        resources:
          requests:
            memory: "512Mi"
            cpu: "500m"
          limits:
            memory: "2Gi"
            cpu: "2000m"
      volumes:
      - name: sys-fs-bpf
        hostPath:
          path: /sys/fs/bpf
          type: Directory
      - name: loxilb-state
        hostPath:
          path: /var/lib/loxilb
          type: DirectoryOrCreate

---
apiVersion: v1
kind: ServiceAccount
metadata:
  name: loxilb
  namespace: kube-system

---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: loxilb
rules:
- apiGroups: [""]
  resources: ["services", "endpoints", "nodes"]
  verbs: ["get", "list", "watch"]
- apiGroups: [""]
  resources: ["services/status"]
  verbs: ["update", "patch"]

---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: loxilb
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: loxilb
subjects:
- kind: ServiceAccount
  name: loxilb
  namespace: kube-system
```

**Deploy LoxiLB:**
```bash
kubectl apply -f loxilb-daemonset.yaml

# Verify LoxiLB is running
kubectl get pods -n kube-system -l app=loxilb

# Check OPA watcher logs
kubectl logs -n kube-system -l app=loxilb | grep OPA-Watcher
```

---

### Step 3: Verify Integration

**Test OPA Query:**
```bash
# Query OPA directly
kubectl exec -it -n loxilb-system opa-xxx -- \
  curl localhost:8181/v1/data/loxilb/l4

# Expected output:
{
  "result": {
    "l4": {
      "firewall_access_rules": [
        {
          "sourceIP": "10.0.0.0/8",
          "destinationIP": "10.100.1.10",
          ...
        }
      ],
      "default_deny_rules": [...]
    }
  }
}
```

**Check Watcher Health:**
```bash
# Port forward to LoxiLB API
kubectl port-forward -n kube-system loxilb-xxx 11111:11111 &

# Check watcher health
curl http://localhost:11111/health/opa-watcher

# Expected output:
{
  "healthy": true,
  "running": true,
  "circuit_breaker": "closed"
}
```

**Verify Firewall Rules:**
```bash
# Check deployed rules
loxicmd get firewall

# Or via API
curl http://localhost:11111/config/firewall
```

---

## External Deployment

### Docker Compose Deployment

**File:** `docker-compose.yml`

```yaml
version: '3.8'

services:
  opa:
    image: openpolicyagent/opa:latest-rootless
    ports:
      - "8181:8181"
    volumes:
      - ./policies:/policies:ro
    command:
      - "run"
      - "--server"
      - "--addr=0.0.0.0:8181"
      - "/policies"
    healthcheck:
      test: ["CMD", "curl", "-f", "http://localhost:8181/health"]
      interval: 5s
      timeout: 3s
      retries: 3

  loxilb:
    image: ghcr.io/loxilb-io/loxilb:latest
    depends_on:
      opa:
        condition: service_healthy
    environment:
      - OPA_PASSIVE_MODE=true
      - OPA_URL=http://opa:8181
      - OPA_POLICY_PATH=loxilb/l4
      - OPA_TIMEOUT=5s
      - OPA_POLL_INTERVAL=30s
      - OPA_INITIAL_DELAY=10s
      - OPA_PERSIST_STATE=true
      - OPA_STATE_PATH=/var/lib/loxilb/opa_state.json
    ports:
      - "11111:11111"
      - "8080:8080"
    privileged: true
    network_mode: "host"
    volumes:
      - /sys/fs/bpf:/sys/fs/bpf
      - loxilb-state:/var/lib/loxilb

volumes:
  loxilb-state:
```

**Deploy:**
```bash
# Start services
docker-compose up -d

# Check logs
docker-compose logs -f loxilb | grep OPA-Watcher

# Health check
curl http://localhost:11111/health/opa-watcher
```

---

## Configuration Reference

### Environment Variables

| Variable | Default | Type | Description |
|----------|---------|------|-------------|
| `OPA_PASSIVE_MODE` | `false` | boolean | Enable policy watcher |
| `OPA_URL` | - | string | OPA server URL (required) |
| `OPA_POLICY_PATH` | `loxilb/l4` | string | OPA data path |
| `OPA_TIMEOUT` | `5s` | duration | OPA request timeout |
| `OPA_POLL_INTERVAL` | `30s` | duration | Sync interval |
| `OPA_INITIAL_DELAY` | `10s` | duration | Initial delay before first sync |
| `OPA_STATE_PATH` | `/var/lib/loxilb/opa_state.json` | string | State file path |
| `OPA_PERSIST_STATE` | `true` | boolean | Enable state persistence |
| `OPA_CIRCUIT_BREAKER_ENABLED` | `true` | boolean | Enable circuit breaker |
| `OPA_CIRCUIT_BREAKER_FAILURE_THRESHOLD` | `5` | int | Failures before OPEN |
| `OPA_CIRCUIT_BREAKER_SUCCESS_THRESHOLD` | `2` | int | Successes before CLOSED |
| `OPA_CIRCUIT_BREAKER_TIMEOUT` | `60s` | duration | OPEN → HALF_OPEN timeout |

---

## Health Checks and Monitoring

### Health Check Endpoints

**LoxiLB Health:**
```bash
# Liveness probe
curl http://localhost:11111/healthz

# Readiness probe
curl http://localhost:11111/readyz

# OPA Watcher health
curl http://localhost:11111/health/opa-watcher
```

**OPA Health:**
```bash
curl http://localhost:8181/health
curl http://localhost:8181/health?bundle=true
```

### Prometheus Metrics

**LoxiLB OPA Watcher Metrics:**
```prometheus
# Sync metrics
loxilb_opa_watcher_syncs_total{status="success"}
loxilb_opa_watcher_syncs_total{status="failure"}
loxilb_opa_watcher_syncs_total{status="no_change"}
loxilb_opa_watcher_syncs_total{status="partial"}

# Sync duration (seconds)
loxilb_opa_watcher_sync_duration_seconds

# Rule metrics
loxilb_opa_firewall_rules_total{source="opa"}
loxilb_opa_rules_add_success_total
loxilb_opa_rules_add_failed_total
loxilb_opa_rules_delete_success_total
loxilb_opa_rules_delete_failed_total

# Circuit breaker state (0=CLOSED, 1=HALF_OPEN, 2=OPEN)
loxilb_opa_circuit_breaker_state{target="opa"}
```

**Prometheus Scrape Configuration:**
```yaml
scrape_configs:
- job_name: 'loxilb-opa-watcher'
  kubernetes_sd_configs:
  - role: pod
    namespaces:
      names:
      - kube-system
  relabel_configs:
  - source_labels: [__meta_kubernetes_pod_label_app]
    action: keep
    regex: loxilb
  - source_labels: [__meta_kubernetes_pod_ip]
    target_label: __address__
    replacement: ${1}:8080
```

### Grafana Dashboard

**Example Queries:**
```promql
# Sync success rate
rate(loxilb_opa_watcher_syncs_total{status="success"}[5m])

# Sync failure rate
rate(loxilb_opa_watcher_syncs_total{status="failure"}[5m])

# Average sync duration
avg(rate(loxilb_opa_watcher_sync_duration_seconds[5m]))

# Current rule count
loxilb_opa_firewall_rules_total{source="opa"}

# Circuit breaker state
loxilb_opa_circuit_breaker_state{target="opa"}
```

---

## Troubleshooting

### Issue 1: Watcher Not Starting

**Symptoms:**
```
No logs with "[OPA-Watcher]" prefix
```

**Diagnosis:**
```bash
# Check environment variable
kubectl get pod -n kube-system loxilb-xxx -o yaml | grep OPA_PASSIVE_MODE

# Check logs
kubectl logs -n kube-system loxilb-xxx | grep -i opa
```

**Solution:**
```bash
# Ensure OPA_PASSIVE_MODE=true
kubectl set env daemonset/loxilb -n kube-system OPA_PASSIVE_MODE=true
```

---

### Issue 2: OPA Connection Failing

**Symptoms:**
```
[OPA-Fetcher] HTTP request failed: connection refused
[CircuitBreaker] State: CLOSED → OPEN
```

**Diagnosis:**
```bash
# Check OPA service
kubectl get svc -n loxilb-system opa

# Test OPA API
kubectl run -it --rm debug --image=curlimages/curl --restart=Never -- \
  curl http://opa.loxilb-system.svc.cluster.local:8181/health

# Check OPA logs
kubectl logs -n loxilb-system -l app=opa
```

**Solution:**
```bash
# Restart OPA
kubectl rollout restart deployment/opa -n loxilb-system
```

---

### Issue 3: Rules Not Being Applied

**Symptoms:**
```
[Watcher] Sync complete (no errors)
But firewall rules not updated
```

**Diagnosis:**
```bash
# Check OPA policy output
kubectl exec -it -n loxilb-system opa-xxx -- \
  curl localhost:8181/v1/data/loxilb/l4

# Check watcher metrics
curl http://localhost:11111/metrics/opa-watcher

# Check firewall rules
loxicmd get firewall
```

**Solution:**
```bash
# Verify OPA policy syntax
kubectl get configmap opa-policies -n loxilb-system -o yaml

# Test policy in OPA playground
# https://play.openpolicyagent.org
```

---

### Issue 4: Circuit Breaker Stuck Open

**Symptoms:**
```
[CircuitBreaker] State: OPEN
[OPA-Fetcher] circuit breaker open: OPA unavailable
```

**Solution:**
```bash
# Wait for timeout (60s) or restart watcher
kubectl rollout restart daemonset/loxilb -n kube-system
```

---

## Production Checklist

### Pre-Deployment

- [ ] **OPA Policy Testing**
  - [ ] Validate Rego policies with `opa test`
  - [ ] Test policies with sample inputs
  - [ ] Verify edge cases

- [ ] **Resource Allocation**
  - [ ] OPA pods: memory >256Mi, CPU >250m
  - [ ] LoxiLB pods: memory >512Mi, CPU >500m

- [ ] **Network Connectivity**
  - [ ] LoxiLB can reach OPA service
  - [ ] DNS resolution works
  - [ ] No network policies blocking traffic

### Security Hardening

- [ ] **OPA Security**
  - [ ] Enable TLS for OPA (if remote)
  - [ ] Configure authentication tokens
  - [ ] Restrict OPA service to ClusterIP

- [ ] **State File Security**
  - [ ] File permissions: 0600
  - [ ] Host path: /var/lib/loxilb (not /tmp)

### Monitoring Setup

- [ ] **Prometheus Metrics**
  - [ ] Scrape configuration deployed
  - [ ] Metrics visible in Prometheus

- [ ] **Alerting Rules**
  - [ ] Alert on sync failures (>5 consecutive)
  - [ ] Alert on circuit breaker open
  - [ ] Alert on high sync latency (>1s)

### High Availability

- [ ] **OPA HA**
  - [ ] 3+ OPA replicas
  - [ ] Spread across nodes
  - [ ] Load balancing configured

- [ ] **LoxiLB HA**
  - [ ] DaemonSet on multiple nodes
  - [ ] State persistence enabled

---

**Last Updated:** 2026-01-13
**Next Review:** 2026-04-13
