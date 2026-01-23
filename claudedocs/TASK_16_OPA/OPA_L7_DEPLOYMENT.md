# OPA L7 Active Mode - Deployment Guide

**Document:** OPA_L7_DEPLOYMENT.md
**Version:** 1.0
**Date:** 2026-01-12
**Audience:** DevOps Engineers, Platform Engineers, SREs

---

## Table of Contents

1. [Deployment Overview](#deployment-overview)
2. [Prerequisites](#prerequisites)
3. [In-Cluster Deployment](#in-cluster-deployment)
4. [External LoadBalancer Deployment](#external-loadbalancer-deployment)
5. [Configuration Reference](#configuration-reference)
6. [Health Checks and Monitoring](#health-checks-and-monitoring)
7. [Troubleshooting](#troubleshooting)
8. [Production Checklist](#production-checklist)

---

## Deployment Overview

OPA L7 Active Mode can be deployed in two primary configurations:

### Deployment Model 1: In-Cluster (Recommended)
**Architecture:** LoxiLB + OPA both running inside Kubernetes cluster
- **Latency:** < 10 ms (localhost communication)
- **Use Case:** Kubernetes LoadBalancer services, microservices
- **Complexity:** Low to Medium

### Deployment Model 2: External LoadBalancer
**Architecture:** LoxiLB outside cluster, OPA as remote service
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
- OPA L7 enabled build: `HAVE_OPA_L7=1`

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
  name: opa-policy
  namespace: kube-system
data:
  policy.rego: |
    package loxilb.l7

    default allow = false

    # Public endpoints - allow all
    allow {
        startswith(input.request.path, "/api/v1/public")
    }

    # Protected endpoints - require authentication
    allow {
        startswith(input.request.path, "/api/v1/protected")
        input.request.headers["Authorization"]
        is_valid_jwt(input.request.headers["Authorization"])
    }

    # Admin endpoints - require admin role
    allow {
        startswith(input.request.path, "/api/v1/admin")
        token := input.request.headers["Authorization"]
        payload := io.jwt.decode(token)[1]
        payload.role == "admin"
    }

    # Helper function: validate JWT signature
    is_valid_jwt(token) {
        # JWT signature validation logic
        io.jwt.verify_hs256(token, "your-secret-key")
    }

---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: opa
  namespace: kube-system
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
        - "/policies/policy.rego"
        volumeMounts:
        - name: opa-policy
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
      - name: opa-policy
        configMap:
          name: opa-policy

---
apiVersion: v1
kind: Service
metadata:
  name: opa
  namespace: kube-system
spec:
  selector:
    app: opa
  ports:
  - protocol: TCP
    port: 8181
    targetPort: 8181
  type: ClusterIP
```

**Deploy OPA Server:**

```bash
kubectl apply -f opa-deployment.yaml

# Verify OPA is running
kubectl get pods -n kube-system -l app=opa

# Test OPA health endpoint
kubectl port-forward -n kube-system svc/opa 8181:8181
curl http://localhost:8181/health
```

---

### Step 2: Deploy LoxiLB with OPA L7 Enabled

**LoxiLB DaemonSet Manifest** (`loxilb-daemonset.yaml`):

```yaml
apiVersion: v1
kind: ConfigMap
metadata:
  name: loxilb-config
  namespace: kube-system
data:
  opa-config.json: |
    {
      "enabled": true,
      "opa_url": "http://opa.kube-system.svc.cluster.local:8181",
      "timeout_ms": 5000,
      "cache_size": 10000,
      "cache_ttl": 30,
      "fail_open": false
    }

---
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
        # OPA L7 Configuration
        - name: OPA_ACTIVE_MODE
          value: "true"
        - name: OPA_URL
          value: "http://opa.kube-system.svc.cluster.local:8181"
        - name: OPA_TIMEOUT_MS
          value: "5000"
        - name: OPA_CACHE_SIZE
          value: "10000"
        - name: OPA_CACHE_TTL
          value: "30"
        - name: OPA_FAIL_OPEN
          value: "false"
        # General LoxiLB Configuration
        - name: LOXILB_PROMETHEUS
          value: "true"
        - name: LOXILB_PROMETHEUS_PORT
          value: "8080"
        volumeMounts:
        - name: sys-fs-bpf
          mountPath: /sys/fs/bpf
          mountPropagation: Bidirectional
        - name: config
          mountPath: /etc/loxilb
          readOnly: true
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
      - name: config
        configMap:
          name: loxilb-config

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

# Check OPA L7 initialization in logs
kubectl logs -n kube-system -l app=loxilb | grep OPA
```

---

### Step 3: Configure OPA Policies via REST API

**Example: Update OPA Policy Bundle**

```bash
# Define policy in Rego
cat > policy.rego <<'EOF'
package loxilb.l7

default allow = false

# Public endpoints
allow {
    startswith(input.request.path, "/api/v1/public")
}

# Admin endpoints
allow {
    startswith(input.request.path, "/api/v1/admin")
    token := input.request.headers["Authorization"]
    payload := io.jwt.decode(token)[1]
    payload.role == "admin"
}
EOF

# Upload policy to OPA
curl -X PUT http://localhost:8181/v1/policies/loxilb \
  --data-binary @policy.rego
```

**Example: Configure OPA L7 via LoxiLB REST API**

```bash
# Enable OPA L7
curl -X POST http://localhost:11111/config/opa/l7 \
  -H "Content-Type: application/json" \
  -d '{
    "enabled": true,
    "opa_url": "http://opa.kube-system.svc.cluster.local:8181",
    "timeout_ms": 5000,
    "cache_size": 10000,
    "cache_ttl": 30,
    "fail_open": false
  }'

# Get current OPA L7 configuration
curl http://localhost:11111/config/opa/l7

# Flush policy cache
curl -X POST http://localhost:11111/config/opa/l7/cache/flush
```

---

## External LoadBalancer Deployment

### Architecture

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

### Deployment Steps

**1. Deploy OPA Server (External)**

```bash
# Run OPA as Docker container
docker run -d \
  --name opa \
  -p 8181:8181 \
  -v $(pwd)/policies:/policies \
  openpolicyagent/opa:latest \
  run --server --addr=0.0.0.0:8181 /policies/policy.rego
```

**2. Deploy LoxiLB (External)**

```bash
# Run LoxiLB with OPA L7 enabled
docker run -d \
  --name loxilb \
  --privileged \
  --net=host \
  -v /sys/fs/bpf:/sys/fs/bpf \
  -e OPA_ACTIVE_MODE=true \
  -e OPA_URL=http://<OPA_SERVER_IP>:8181 \
  -e OPA_TIMEOUT_MS=5000 \
  -e OPA_CACHE_SIZE=10000 \
  -e OPA_CACHE_TTL=30 \
  -e OPA_FAIL_OPEN=false \
  ghcr.io/loxilb-io/loxilb:latest
```

**3. Configure External IP**

```bash
# Create LoadBalancer service in Kubernetes
kubectl apply -f - <<EOF
apiVersion: v1
kind: Service
metadata:
  name: nginx-lb
spec:
  type: LoadBalancer
  externalTrafficPolicy: Local
  selector:
    app: nginx
  ports:
  - port: 80
    targetPort: 80
EOF

# Configure external IP in LoxiLB
curl -X POST http://<LOXILB_IP>:11111/config/loadbalancer \
  -H "Content-Type: application/json" \
  -d '{
    "service_ip": "<EXTERNAL_IP>",
    "service_port": 80,
    "protocol": "tcp",
    "endpoints": [
      {"ip": "<NODE1_IP>", "port": 30080},
      {"ip": "<NODE2_IP>", "port": 30080}
    ]
  }'
```

---

## Configuration Reference

### Environment Variables

| Variable | Default | Description |
|----------|---------|-------------|
| `OPA_ACTIVE_MODE` | `false` | Enable OPA L7 active mode |
| `OPA_URL` | `http://localhost:8181` | OPA server URL |
| `OPA_TIMEOUT_MS` | `5000` | OPA query timeout (milliseconds) |
| `OPA_CACHE_SIZE` | `10000` | Policy cache size (entries) |
| `OPA_CACHE_TTL` | `30` | Cache TTL (seconds) |
| `OPA_FAIL_OPEN` | `false` | Fail-open on OPA unavailability |
| `OPA_QUERY_PATH` | `/v1/data/loxilb/l7/allow` | OPA query API path |
| `OPA_LOG_LEVEL` | `info` | Logging level (debug, info, warn, error) |

### OPA Configuration File

**Location:** `/etc/loxilb/opa-config.json`

```json
{
  "enabled": true,
  "opa_url": "http://opa.kube-system.svc.cluster.local:8181",
  "timeout_ms": 5000,
  "cache_size": 10000,
  "cache_ttl": 30,
  "fail_open": false,
  "query_path": "/v1/data/loxilb/l7/allow",
  "log_decisions": true,
  "metrics_enabled": true
}
```

---

## Health Checks and Monitoring

### Health Check Endpoints

**LoxiLB Health Endpoints:**

```bash
# Liveness probe
curl http://localhost:11111/healthz
# Response: {"status": "ok"}

# Readiness probe
curl http://localhost:11111/readyz
# Response: {"status": "ready", "opa_connected": true}

# OPA L7 status
curl http://localhost:11111/status/opa/l7
# Response: {
#   "enabled": true,
#   "opa_url": "http://opa:8181",
#   "opa_reachable": true,
#   "cache_hit_rate": 0.85,
#   "last_error": null
# }
```

**OPA Health Endpoints:**

```bash
# OPA health check
curl http://localhost:8181/health
# Response: {"status": "ok"}

# OPA metrics
curl http://localhost:8181/metrics
```

### Prometheus Metrics

**LoxiLB OPA L7 Metrics:**

```prometheus
# Authorization metrics
opa_requests_total{decision="allow"} 15234
opa_requests_total{decision="deny"} 892
opa_requests_total{decision="error"} 15

# Cache metrics
opa_cache_hits_total 12850
opa_cache_misses_total 3291
opa_cache_hit_rate 0.796

# Latency histogram (microseconds)
opa_authorization_duration_us_bucket{le="1000"} 12850   # < 1 ms
opa_authorization_duration_us_bucket{le="5000"} 15234   # < 5 ms
opa_authorization_duration_us_bucket{le="10000"} 16091  # < 10 ms
```

**Prometheus Scrape Configuration:**

```yaml
scrape_configs:
- job_name: 'loxilb'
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

- job_name: 'opa'
  static_configs:
  - targets: ['opa.kube-system.svc.cluster.local:8181']
```

### Grafana Dashboard

**Example Dashboard Queries:**

```promql
# Authorization rate (requests/second)
rate(opa_requests_total[5m])

# Denial rate
rate(opa_requests_total{decision="deny"}[5m])

# Cache hit rate
opa_cache_hits_total / (opa_cache_hits_total + opa_cache_misses_total)

# P99 authorization latency
histogram_quantile(0.99, rate(opa_authorization_duration_us_bucket[5m]))
```

---

## Troubleshooting

### Common Issues

#### Issue 1: OPA Connection Failures

**Symptoms:**
```
ERROR: Failed to connect to OPA server at http://opa:8181
ERROR: Authorization denied due to OPA unavailability (fail-closed)
```

**Diagnosis:**

```bash
# Check OPA pod status
kubectl get pods -n kube-system -l app=opa

# Test OPA connectivity from LoxiLB pod
kubectl exec -n kube-system -it loxilb-xxxxx -- curl http://opa.kube-system.svc.cluster.local:8181/health

# Check OPA logs
kubectl logs -n kube-system -l app=opa
```

**Resolution:**
1. Verify OPA service is running: `kubectl get svc -n kube-system opa`
2. Check OPA service endpoints: `kubectl get endpoints -n kube-system opa`
3. Verify DNS resolution: `nslookup opa.kube-system.svc.cluster.local`
4. Check network policies allowing LoxiLB → OPA traffic

---

#### Issue 2: High Authorization Latency

**Symptoms:**
```
WARN: OPA authorization took 250ms (threshold: 50ms)
```

**Diagnosis:**

```bash
# Check OPA latency metrics
curl http://localhost:8181/metrics | grep http_request_duration

# Check cache hit rate
curl http://localhost:11111/status/opa/l7 | jq '.cache_hit_rate'
```

**Resolution:**
1. Increase cache size: `OPA_CACHE_SIZE=50000`
2. Increase cache TTL: `OPA_CACHE_TTL=60`
3. Scale OPA deployment: `kubectl scale deployment opa --replicas=5 -n kube-system`
4. Enable OPA bundle caching for faster policy evaluation

---

#### Issue 3: Policy Evaluation Errors

**Symptoms:**
```
ERROR: OPA policy evaluation failed: undefined ref: data.jwt
```

**Diagnosis:**

```bash
# Test policy directly with OPA
curl -X POST http://localhost:8181/v1/data/loxilb/l7/allow \
  -H "Content-Type: application/json" \
  -d '{
    "input": {
      "request": {
        "method": "GET",
        "path": "/api/v1/test"
      }
    }
  }'
```

**Resolution:**
1. Validate Rego policy syntax: `opa test policy.rego`
2. Check OPA server logs for detailed errors
3. Ensure JWT decoding functions are available: `import data.jwt`
4. Update policy and reload: `curl -X PUT http://localhost:8181/v1/policies/loxilb --data-binary @policy.rego`

---

#### Issue 4: Cache Inconsistency

**Symptoms:**
```
INFO: Policy updated but old decisions still cached
```

**Resolution:**

```bash
# Flush policy cache via REST API
curl -X POST http://localhost:11111/config/opa/l7/cache/flush

# Or restart LoxiLB pods
kubectl rollout restart daemonset/loxilb -n kube-system
```

---

## Production Checklist

### Pre-Deployment Validation

- [ ] **OPA Policy Testing**
  - [ ] Validate Rego policies with `opa test`
  - [ ] Test policies with sample input documents
  - [ ] Verify JWT validation logic with actual tokens
  - [ ] Test edge cases (missing headers, invalid tokens)

- [ ] **Resource Allocation**
  - [ ] OPA pods have sufficient memory (>256Mi)
  - [ ] LoxiLB pods have sufficient CPU (>500m)
  - [ ] Node resources can support DaemonSet on all nodes

- [ ] **Network Connectivity**
  - [ ] LoxiLB can reach OPA service
  - [ ] DNS resolution works from LoxiLB pods
  - [ ] No network policies blocking traffic

### Security Hardening

- [ ] **Fail-Closed Configuration**
  - [ ] `OPA_FAIL_OPEN=false` in production
  - [ ] Test behavior when OPA is unavailable

- [ ] **TLS Configuration**
  - [ ] Enable TLS for OPA server (if remote)
  - [ ] Configure client certificates for authentication
  - [ ] Rotate secrets regularly

- [ ] **Policy Security**
  - [ ] JWT secret keys stored in Kubernetes Secrets
  - [ ] Policies deny by default
  - [ ] Admin endpoints require strong authentication

### Monitoring Setup

- [ ] **Prometheus Metrics**
  - [ ] LoxiLB metrics endpoint exposed
  - [ ] OPA metrics endpoint exposed
  - [ ] Prometheus scraping configured

- [ ] **Alerting Rules**
  - [ ] Alert on high denial rate (>10%)
  - [ ] Alert on OPA connection failures
  - [ ] Alert on high authorization latency (>50ms p99)
  - [ ] Alert on low cache hit rate (<70%)

- [ ] **Logging**
  - [ ] Authorization decisions logged
  - [ ] Denial reasons logged for auditing
  - [ ] Logs exported to centralized logging (ELK, Loki)

### Performance Optimization

- [ ] **Cache Configuration**
  - [ ] Cache size appropriate for traffic (10K-50K entries)
  - [ ] Cache TTL balances freshness vs performance (30-60s)
  - [ ] Cache hit rate monitored (target >80%)

- [ ] **OPA Scaling**
  - [ ] Multiple OPA replicas (3+ for production)
  - [ ] OPA service has proper load balancing
  - [ ] Consider OPA sidecar pattern for ultra-low latency

### High Availability

- [ ] **Redundancy**
  - [ ] Multiple OPA replicas across availability zones
  - [ ] LoxiLB DaemonSet on multiple nodes
  - [ ] No single points of failure

- [ ] **Disaster Recovery**
  - [ ] Policy backup and version control (Git)
  - [ ] Configuration backup (ConfigMaps/Secrets)
  - [ ] Rollback plan documented

---

**Last Updated:** 2026-01-12
**Next Review:** 2026-04-12
