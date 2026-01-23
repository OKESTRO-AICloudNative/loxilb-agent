# MicroK8s In-Cluster LoxiLB Load Balancing Tutorial

## Overview

This scenario demonstrates **LoxiLB deployed as a DaemonSet within a MicroK8s cluster**, providing native Kubernetes LoadBalancer services without external infrastructure. This in-cluster deployment mode is ideal for development environments, edge deployments, and single-node clusters where external load balancers are impractical.

### Key Features

- **In-Cluster Architecture**: LoxiLB runs as DaemonSet pods within the cluster
- **MicroK8s Integration**: Lightweight Kubernetes optimized for development/IoT
- **One-Arm Mode**: Single-interface load balancing for simplified networking
- **Service Discovery**: Automatic integration with Kubernetes Services and Endpoints
- **Zero External Dependencies**: Complete load balancing without external hardware/VMs

### Deployment Architecture

```
┌─────────────────────────────────────────────────────────────┐
│ MicroK8s Node (192.168.82.2)                                │
│                                                              │
│  ┌──────────────────────────────────────────────────────┐  │
│  │ LoxiLB DaemonSet (kube-system)                       │  │
│  │ - eBPF Data Plane                                    │  │
│  │ - API Server: :11111                                 │  │
│  │ - BGP (optional): :179                               │  │
│  │ - hostNetwork: true                                  │  │
│  └──────────────────────────────────────────────────────┘  │
│                                                              │
│  ┌──────────────────────────────────────────────────────┐  │
│  │ kube-loxilb (kube-system)                            │  │
│  │ - Service Watcher                                    │  │
│  │ - IP Pool Manager: 192.168.82.100/32                │  │
│  │ - LB Configuration Sync                              │  │
│  └──────────────────────────────────────────────────────┘  │
│                                                              │
│  ┌──────────────────────────────────────────────────────┐  │
│  │ Application Workloads                                │  │
│  │ - tcp-onearm-test Pod (nginx:80)                     │  │
│  │ - Service: tcp-lb-onearm (External: 56002)           │  │
│  └──────────────────────────────────────────────────────┘  │
└─────────────────────────────────────────────────────────────┘
         │
         │ External Access: 192.168.82.100:56002
         ↓
    ┌──────────┐
    │  Client  │
    └──────────┘
```

---

## Network Architecture

### IP Addressing Scheme

| Component | IP Address | Interface | Purpose |
|-----------|-----------|-----------|---------|
| MicroK8s Node | 192.168.82.2 | eth1 | Private network interface |
| LoxiLB VIP Pool | 192.168.82.100/32 | N/A | LoadBalancer IP allocation |
| NAT Network | 10.0.2.15 | eth0 | Vagrant NAT (outbound only) |
| Service External IP | 192.168.82.100 | Virtual | Allocated from CIDR pool |
| Service Port | 56002 | TCP | External client access port |
| Pod Port | 80 | TCP | nginx container internal port |

### Network Flow Diagram

```
Client (192.168.82.0/24)
    │
    │ TCP SYN → 192.168.82.100:56002
    ↓
┌───────────────────────────────────────┐
│ LoxiLB eBPF Data Plane                │
│ - XDP/TC hooks on host interfaces     │
│ - Connection tracking                 │
│ - NAT/Load balancing decision         │
└───────────────────────────────────────┘
    │
    │ DNAT → Pod IP:80
    ↓
┌───────────────────────────────────────┐
│ tcp-onearm-test Pod                   │
│ - nginx:stable container              │
│ - Serving HTTP on :80                 │
└───────────────────────────────────────┘
    │
    │ HTTP Response
    ↓
┌───────────────────────────────────────┐
│ LoxiLB eBPF (Return Path)             │
│ - SNAT back to VIP                    │
│ - Connection state tracking           │
└───────────────────────────────────────┘
    │
    │ TCP Response ← 192.168.82.100:56002
    ↓
Client receives response
```

### One-Arm Mode Details

In **one-arm mode** (single-interface load balancing):

1. **Ingress Path**: Client → VIP:56002 → LoxiLB (DNAT) → Pod:80
2. **Egress Path**: Pod:80 → LoxiLB (SNAT to VIP) → Client
3. **Same Interface**: All traffic flows through the same network interface
4. **Source NAT**: LoxiLB performs SNAT to ensure return traffic passes through LB
5. **Session Affinity**: eBPF connection tracking maintains session state

---

## Component Configuration

### 1. LoxiLB DaemonSet (`loxilb.yml`)

```yaml
apiVersion: apps/v1
kind: DaemonSet
metadata:
  name: loxilb-lb
  namespace: kube-system
spec:
  selector:
    matchLabels:
      app: loxilb-app
  template:
    metadata:
      labels:
        app: loxilb-app
    spec:
      hostNetwork: true                    # Use host network namespace
      dnsPolicy: ClusterFirstWithHostNet   # DNS resolution for service discovery
      tolerations:
        - effect: NoSchedule
          operator: Exists                 # Run on all nodes including masters
      containers:
      - name: loxilb-app
        image: "ghcr.io/netlox-dev/loxilb-enterprise:latest"
        command:
          - /root/loxilb-io/loxilb/loxilb
          - --egr-hooks                    # Enable egress eBPF hooks
          - --blacklist=cni[0-9a-z]|veth.|flannel.|cali.|tunl.|vxlan[.]calico|kube[-]bridge
        ports:
        - containerPort: 11111             # REST API
        - containerPort: 179               # BGP
        - containerPort: 50051             # gRPC (goBGP)
        securityContext:
          privileged: true                 # Required for eBPF operations
          capabilities:
            add: ["SYS_ADMIN"]             # eBPF syscalls
```

**Key Configuration Details**:
- **hostNetwork: true**: Shares host network stack for direct packet processing
- **Blacklist Pattern**: Excludes CNI/overlay interfaces from eBPF attachment
- **Privileged Mode**: Required for BPF system calls and packet manipulation
- **DaemonSet**: Ensures LoxiLB runs on every node (scalable to multi-node)

### 2. kube-loxilb Controller (`kube-loxilb.yml`)

```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: kube-loxilb
  namespace: kube-system
spec:
  replicas: 1
  template:
    spec:
      hostNetwork: true
      serviceAccountName: kube-loxilb
      containers:
      - name: kube-loxilb
        image: ghcr.io/loxilb-io/kube-loxilb:latest
        args:
        - --cidrPools=defaultPool=192.168.82.100/32    # VIP pool
        - --setRoles=0.0.0.0                           # Auto-discover LoxiLB
```

**CIDR Pool Configuration**:
- **Single IP Pool**: `192.168.82.100/32` provides one LoadBalancer IP
- **Auto-Discovery**: `--setRoles=0.0.0.0` discovers LoxiLB pods via service DNS
- **Service Watching**: Monitors Services with `type: LoadBalancer`
- **Endpoint Tracking**: Syncs Endpoint changes to LoxiLB backend pools

### 3. Application Service (`tcp-svc-lb.yml`)

```yaml
apiVersion: v1
kind: Service
metadata:
  name: tcp-lb-onearm
  annotations:
    loxilb.io/liveness: "yes"              # Enable health checks
    loxilb.io/lbmode: "onearm"             # One-arm mode
spec:
  externalTrafficPolicy: Local             # Preserve source IP
  loadBalancerClass: loxilb.io/loxilb     # Use LoxiLB provider
  selector:
    what: tcp-onearm-test
  ports:
    - port: 56002                          # External port
      targetPort: 80                       # Pod port
  type: LoadBalancer

---
apiVersion: v1
kind: Pod
metadata:
  name: tcp-onearm-test
  labels:
    what: tcp-onearm-test
spec:
  containers:
    - name: tcp-onearm-test
      image: ghcr.io/loxilb-io/nginx:stable
      ports:
        - containerPort: 80
```

**Annotation Deep Dive**:

| Annotation | Value | Effect |
|------------|-------|--------|
| `loxilb.io/liveness` | "yes" | Enables active health checks (HTTP/TCP probes) |
| `loxilb.io/lbmode` | "onearm" | Single-interface load balancing with SNAT |
| `externalTrafficPolicy` | Local | Routes to local pods only (no extra hop) |
| `loadBalancerClass` | loxilb.io/loxilb | Explicitly selects LoxiLB (required K8s 1.24+) |

---

## Deployment Workflow

### Step 1: Environment Provisioning

```bash
# Clone repository
git clone https://github.com/loxilb-io/loxilb-enterprise.git
cd loxilb-enterprise/cicd/microk8s-incluster

# Start MicroK8s node with Vagrant
vagrant up

# Monitor provisioning logs
vagrant ssh mk8s-node1 -c 'sudo microk8s kubectl get pods -A --watch'
```

**Provisioning Steps** (`mk8s-install.sh`):
1. Install snapd and system dependencies
2. Install MicroK8s 1.28 via snap (stable channel)
3. Wait for cluster ready state (all system pods Running)
4. Apply LoxiLB DaemonSet (`loxilb.yml`)
5. Wait 60s for LoxiLB initialization
6. Apply kube-loxilb controller (`kube-loxilb.yml`)
7. Deploy test application (`tcp-svc-lb.yml`)

### Step 2: Verify LoxiLB Deployment

```bash
# Check LoxiLB pods
vagrant ssh mk8s-node1 -c 'sudo microk8s kubectl get pods -n kube-system -l app=loxilb-app'

# Expected output:
# NAME              READY   STATUS    RESTARTS   AGE
# loxilb-lb-xxxxx   1/1     Running   0          2m

# Check LoxiLB API accessibility
vagrant ssh mk8s-node1 -c 'curl -s http://localhost:11111/netlox/v1/config/loadbalancer/all'

# Verify eBPF programs loaded
vagrant ssh mk8s-node1 -c 'sudo microk8s kubectl exec -n kube-system loxilb-lb-xxxxx -- bpftool prog show'
```

### Step 3: Verify Service Configuration

```bash
# Check Service status
vagrant ssh mk8s-node1 -c 'sudo microk8s kubectl get svc tcp-lb-onearm'

# Expected output:
# NAME             TYPE           CLUSTER-IP      EXTERNAL-IP       PORT(S)
# tcp-lb-onearm    LoadBalancer   10.152.183.XX   192.168.82.100    56002:XXXXX/TCP

# Verify Endpoints
vagrant ssh mk8s-node1 -c 'sudo microk8s kubectl get endpoints tcp-lb-onearm'

# Expected output:
# NAME             ENDPOINTS          AGE
# tcp-lb-onearm    10.1.XX.XX:80      2m
```

### Step 4: Test External Connectivity

```bash
# From host machine (outside cluster)
curl -v http://192.168.82.100:56002

# Expected response:
# HTTP/1.1 200 OK
# Server: nginx/1.21.6
# ...
# <!DOCTYPE html>
# <html>
# <head><title>Welcome to nginx!</title></head>
# ...

# Monitor LoxiLB connections
vagrant ssh mk8s-node1 -c 'sudo microk8s kubectl exec -n kube-system loxilb-lb-xxxxx -- loxicmd get conntrack'
```

---

## Test Scenarios

### Test Scenario 1: Basic HTTP Service Validation

**Objective**: Verify end-to-end HTTP connectivity through LoxiLB

**Test Steps**:

```bash
# 1. Deploy test service
vagrant ssh mk8s-node1 -c 'sudo microk8s kubectl apply -f /vagrant/tcp-svc-lb.yml'

# 2. Wait for external IP allocation (max 120s)
./validation.sh

# 3. Perform HTTP request
extIP="192.168.82.100"
curl --connect-timeout 10 http://${extIP}:56002

# 4. Verify response contains nginx welcome page
if [[ "$response" == *"Welcome to nginx"* ]]; then
    echo "Test PASSED"
else
    echo "Test FAILED"
    exit 1
fi
```

**Expected Results**:
- External IP allocated within 120 seconds
- HTTP 200 response from nginx
- Response body contains "Welcome to nginx"
- Connection tracked in LoxiLB conntrack table

**Validation Script** (`validation.sh`):
- Polls for Service external IP every 1 second (max 120 attempts)
- Validates IP allocation from CIDR pool
- Tests HTTP connectivity with 10s timeout
- Verifies nginx response content

### Test Scenario 2: Service Scaling and Load Distribution

**Objective**: Validate load distribution across multiple pods

**Test Steps**:

```bash
# 1. Scale deployment to 3 replicas
vagrant ssh mk8s-node1 -c 'sudo microk8s kubectl scale deployment tcp-onearm-test --replicas=3'

# Wait for pods to be ready
vagrant ssh mk8s-node1 -c 'sudo microk8s kubectl wait --for=condition=ready pod -l what=tcp-onearm-test --timeout=60s'

# 2. Check endpoint distribution
vagrant ssh mk8s-node1 -c 'sudo microk8s kubectl get endpoints tcp-lb-onearm -o yaml'

# Expected: 3 endpoint addresses

# 3. Send multiple requests
extIP="192.168.82.100"
for i in {1..30}; do
    curl -s http://${extIP}:56002 | grep -o "Server address: [0-9.]*"
done | sort | uniq -c

# Expected: Requests distributed across all 3 pod IPs
```

**Verification Points**:
- All 3 pods registered as endpoints
- LoxiLB backend pool updated with 3 endpoints
- Requests distributed across pods (verify via pod logs or server headers)
- No connection drops during scaling

**Advanced Validation**:

```bash
# Check LoxiLB load balancer rule
vagrant ssh mk8s-node1 -c 'sudo microk8s kubectl exec -n kube-system loxilb-lb-xxxxx -- loxicmd get lb -o wide'

# Expected output:
# | EXTERNAL IP      | PORT  | PROTOCOL | ENDPOINTS (IP:PORT)              | SELECT |
# |------------------|-------|----------|----------------------------------|--------|
# | 192.168.82.100   | 56002 | tcp      | 10.1.X.1:80, 10.1.X.2:80, ...   | rr     |

# Verify connection distribution
vagrant ssh mk8s-node1 -c 'sudo microk8s kubectl exec -n kube-system loxilb-lb-xxxxx -- loxicmd get conntrack | grep 56002'
```

### Test Scenario 3: High Availability and Pod Failure Recovery

**Objective**: Validate automatic endpoint removal on pod failure

**Test Steps**:

```bash
# 1. Start with 3 replicas
vagrant ssh mk8s-node1 -c 'sudo microk8s kubectl scale deployment tcp-onearm-test --replicas=3'

# 2. Get initial endpoint list
initial_endpoints=$(vagrant ssh mk8s-node1 -c 'sudo microk8s kubectl get endpoints tcp-lb-onearm -o jsonpath="{.subsets[*].addresses[*].ip}"')
echo "Initial endpoints: $initial_endpoints"

# 3. Delete one pod
pod_to_delete=$(vagrant ssh mk8s-node1 -c 'sudo microk8s kubectl get pods -l what=tcp-onearm-test -o jsonpath="{.items[0].metadata.name}"')
vagrant ssh mk8s-node1 -c "sudo microk8s kubectl delete pod $pod_to_delete"

# 4. Wait for endpoint update (watch for 30 seconds)
sleep 5
updated_endpoints=$(vagrant ssh mk8s-node1 -c 'sudo microk8s kubectl get endpoints tcp-lb-onearm -o jsonpath="{.subsets[*].addresses[*].ip}"')
echo "Updated endpoints: $updated_endpoints"

# 5. Verify service availability during pod replacement
for i in {1..10}; do
    response=$(curl -s --connect-timeout 2 http://192.168.82.100:56002)
    if [[ "$response" != *"Welcome to nginx"* ]]; then
        echo "Request $i FAILED"
        exit 1
    fi
    echo "Request $i OK"
    sleep 1
done

# 6. Wait for new pod creation and endpoint re-registration
vagrant ssh mk8s-node1 -c 'sudo microk8s kubectl wait --for=condition=ready pod -l what=tcp-onearm-test --timeout=60s'

final_endpoints=$(vagrant ssh mk8s-node1 -c 'sudo microk8s kubectl get endpoints tcp-lb-onearm -o jsonpath="{.subsets[*].addresses[*].ip}"')
echo "Final endpoints: $final_endpoints"

# 7. Verify endpoint count restored to 3
endpoint_count=$(echo $final_endpoints | wc -w)
if [[ $endpoint_count -eq 3 ]]; then
    echo "HA Test PASSED: Endpoint count restored"
else
    echo "HA Test FAILED: Expected 3 endpoints, got $endpoint_count"
    exit 1
fi
```

**Verification Points**:
- Deleted pod removed from endpoints within 5 seconds
- Service remains available during pod replacement (0% downtime)
- New pod automatically added to LoxiLB backend pool
- Final endpoint count matches desired replicas

**Health Check Validation**:

```bash
# Check LoxiLB health check status
vagrant ssh mk8s-node1 -c 'sudo microk8s kubectl exec -n kube-system loxilb-lb-xxxxx -- loxicmd get lb -o wide'

# Look for endpoint health status (should show "active" for all endpoints)
# Failed/terminating endpoints should be marked "inactive"
```

---

## Troubleshooting Guide

### Issue 1: External IP Shows `<pending>`

**Symptoms**:
```bash
kubectl get svc tcp-lb-onearm
# EXTERNAL-IP shows <pending> indefinitely
```

**Diagnosis**:

```bash
# Check kube-loxilb controller logs
vagrant ssh mk8s-node1 -c 'sudo microk8s kubectl logs -n kube-system -l app=loxilb --tail=50'

# Check for common errors:
# - "No available IP in CIDR pool"
# - "Failed to connect to LoxiLB API"
# - "LoxiLB service not found"

# Verify LoxiLB service discovery
vagrant ssh mk8s-node1 -c 'sudo microk8s kubectl get svc -n kube-system loxilb-lb-service'

# Check CIDR pool configuration
vagrant ssh mk8s-node1 -c 'sudo microk8s kubectl describe deployment -n kube-system kube-loxilb | grep cidrPools'
```

**Solutions**:

1. **CIDR Pool Exhausted**:
   ```bash
   # Expand CIDR pool
   kubectl edit deployment -n kube-system kube-loxilb
   # Change: --cidrPools=defaultPool=192.168.82.100/32
   # To:     --cidrPools=defaultPool=192.168.82.100-192.168.82.110
   ```

2. **LoxiLB API Unreachable**:
   ```bash
   # Check LoxiLB pod status
   kubectl get pods -n kube-system -l app=loxilb-app

   # Verify API port
   kubectl exec -n kube-system loxilb-lb-xxxxx -- netstat -tlnp | grep 11111

   # Restart kube-loxilb to retry connection
   kubectl rollout restart deployment -n kube-system kube-loxilb
   ```

3. **Service Discovery Failure**:
   ```bash
   # Verify DNS resolution
   kubectl exec -n kube-system kube-loxilb-xxxxx -- nslookup loxilb-lb-service.kube-system.svc.cluster.local

   # Check service endpoints
   kubectl get endpoints -n kube-system loxilb-lb-service
   ```

### Issue 2: Service Returns `Connection Refused` or Timeout

**Symptoms**:
```bash
curl http://192.168.82.100:56002
# curl: (7) Failed to connect to 192.168.82.100 port 56002: Connection refused
```

**Diagnosis**:

```bash
# 1. Verify LoxiLB rule created
vagrant ssh mk8s-node1 -c 'sudo microk8s kubectl exec -n kube-system loxilb-lb-xxxxx -- loxicmd get lb'

# 2. Check if eBPF hooks are attached
vagrant ssh mk8s-node1 -c 'sudo microk8s kubectl exec -n kube-system loxilb-lb-xxxxx -- tc filter show dev eth0 ingress'
# Should show tc_packet_func hook

# 3. Verify pod is running and healthy
vagrant ssh mk8s-node1 -c 'sudo microk8s kubectl get pods -l what=tcp-onearm-test'

# 4. Test direct pod connectivity
pod_ip=$(vagrant ssh mk8s-node1 -c 'sudo microk8s kubectl get pod tcp-onearm-test -o jsonpath="{.status.podIP}"')
vagrant ssh mk8s-node1 -c "curl http://${pod_ip}:80"
```

**Solutions**:

1. **eBPF Hooks Not Attached**:
   ```bash
   # Restart LoxiLB pod to reattach hooks
   kubectl delete pod -n kube-system -l app=loxilb-app

   # Wait for pod restart
   kubectl wait --for=condition=ready pod -n kube-system -l app=loxilb-app --timeout=60s

   # Verify hooks
   kubectl exec -n kube-system loxilb-lb-xxxxx -- tc filter show dev eth0 ingress
   ```

2. **Firewall Blocking Traffic**:
   ```bash
   # Check iptables rules
   vagrant ssh mk8s-node1 -c 'sudo iptables -L -n -v | grep 56002'

   # Allow traffic if blocked
   vagrant ssh mk8s-node1 -c 'sudo iptables -I INPUT -p tcp --dport 56002 -j ACCEPT'
   ```

3. **Pod Not Ready**:
   ```bash
   # Check pod events
   kubectl describe pod tcp-onearm-test

   # Check pod logs
   kubectl logs tcp-onearm-test

   # Force pod restart
   kubectl delete pod tcp-onearm-test
   ```

### Issue 3: Uneven Load Distribution

**Symptoms**:
- All traffic going to single backend
- Some pods receiving no traffic

**Diagnosis**:

```bash
# Check LoxiLB selection algorithm
vagrant ssh mk8s-node1 -c 'sudo microk8s kubectl exec -n kube-system loxilb-lb-xxxxx -- loxicmd get lb -o wide'
# Look for SELECT column (should show "rr" for round-robin)

# Monitor connection distribution
vagrant ssh mk8s-node1 -c 'sudo microk8s kubectl exec -n kube-system loxilb-lb-xxxxx -- loxicmd get conntrack | grep 56002 | awk "{print \$5}" | sort | uniq -c'

# Check endpoint weights
vagrant ssh mk8s-node1 -c 'sudo microk8s kubectl get endpoints tcp-lb-onearm -o yaml'
```

**Solutions**:

1. **Session Affinity Enabled**:
   ```bash
   # Check Service configuration
   kubectl get svc tcp-lb-onearm -o yaml | grep sessionAffinity

   # Disable if set to ClientIP
   kubectl patch svc tcp-lb-onearm -p '{"spec":{"sessionAffinity":"None"}}'
   ```

2. **Endpoint Weight Imbalance**:
   ```bash
   # Force equal weights via LoxiLB API
   kubectl exec -n kube-system loxilb-lb-xxxxx -- loxicmd create lb 192.168.82.100 --tcp=56002:80 --endpoints=<pod1_ip>:1,<pod2_ip>:1,<pod3_ip>:1
   ```

### Issue 4: LoxiLB Pod CrashLoopBackOff

**Symptoms**:
```bash
kubectl get pods -n kube-system -l app=loxilb-app
# STATUS shows CrashLoopBackOff or Error
```

**Diagnosis**:

```bash
# Check pod logs
kubectl logs -n kube-system loxilb-lb-xxxxx

# Common errors:
# - "Failed to load eBPF program"
# - "Permission denied" (missing capabilities)
# - "Interface not found" (blacklist pattern too aggressive)

# Check kernel version (must be 4.19+)
vagrant ssh mk8s-node1 -c 'uname -r'

# Verify BPF filesystem mounted
vagrant ssh mk8s-node1 -c 'mount | grep bpf'
```

**Solutions**:

1. **Kernel Too Old**:
   ```bash
   # Upgrade to Ubuntu 22.04 or newer
   # Edit Vagrantfile:
   box_name = "ubuntu/jammy64"
   ```

2. **Missing Capabilities**:
   ```bash
   # Verify privileged mode and capabilities
   kubectl get pod -n kube-system loxilb-lb-xxxxx -o yaml | grep -A5 securityContext

   # Should show:
   # privileged: true
   # capabilities:
   #   add: ["SYS_ADMIN"]
   ```

3. **Interface Blacklist Issue**:
   ```bash
   # Check available interfaces
   vagrant ssh mk8s-node1 -c 'ip link show'

   # Adjust blacklist pattern in loxilb.yml if needed
   # Remove interfaces that should be included
   ```

---

## Advanced Configuration Examples

### Example 1: Multiple LoadBalancer Services

```yaml
# Deploy multiple services with different ports
apiVersion: v1
kind: Service
metadata:
  name: web-service
  annotations:
    loxilb.io/liveness: "yes"
    loxilb.io/lbmode: "onearm"
spec:
  loadBalancerClass: loxilb.io/loxilb
  type: LoadBalancer
  selector:
    app: web
  ports:
    - port: 80
      targetPort: 8080

---
apiVersion: v1
kind: Service
metadata:
  name: api-service
  annotations:
    loxilb.io/liveness: "yes"
    loxilb.io/lbmode: "onearm"
spec:
  loadBalancerClass: loxilb.io/loxilb
  type: LoadBalancer
  selector:
    app: api
  ports:
    - port: 443
      targetPort: 8443
```

**CIDR Pool Update**:
```bash
# Expand pool to support multiple services
kubectl edit deployment -n kube-system kube-loxilb

# Change args:
- --cidrPools=defaultPool=192.168.82.100-192.168.82.110
# Provides 11 available IPs for LoadBalancer services
```

### Example 2: Session Persistence

```yaml
apiVersion: v1
kind: Service
metadata:
  name: stateful-service
  annotations:
    loxilb.io/liveness: "yes"
    loxilb.io/lbmode: "onearm"
    loxilb.io/timeout: "3600"           # Session timeout (seconds)
spec:
  loadBalancerClass: loxilb.io/loxilb
  type: LoadBalancer
  sessionAffinity: ClientIP              # Enable session affinity
  sessionAffinityConfig:
    clientIP:
      timeoutSeconds: 3600               # Session timeout
  selector:
    app: stateful
  ports:
    - port: 8080
      targetPort: 8080
```

**Verification**:
```bash
# Test session persistence
client_ip="192.168.82.1"
for i in {1..10}; do
    curl -s http://192.168.82.100:8080 | grep "Server address"
done

# All requests should hit the same backend pod
```

### Example 3: UDP Service Load Balancing

```yaml
apiVersion: v1
kind: Service
metadata:
  name: dns-service
  annotations:
    loxilb.io/liveness: "no"             # Health checks not applicable for UDP
    loxilb.io/lbmode: "onearm"
spec:
  loadBalancerClass: loxilb.io/loxilb
  type: LoadBalancer
  selector:
    app: dns
  ports:
    - port: 53
      targetPort: 53
      protocol: UDP                      # UDP protocol

---
apiVersion: v1
kind: Pod
metadata:
  name: dns-server
  labels:
    app: dns
spec:
  containers:
    - name: coredns
      image: coredns/coredns:latest
      ports:
        - containerPort: 53
          protocol: UDP
```

**Testing UDP Service**:
```bash
# Install dig
vagrant ssh mk8s-node1 -c 'sudo apt-get install -y dnsutils'

# Test DNS query
dig @192.168.82.100 example.com

# Verify UDP conntrack
vagrant ssh mk8s-node1 -c 'sudo microk8s kubectl exec -n kube-system loxilb-lb-xxxxx -- loxicmd get conntrack | grep udp'
```

### Example 4: Health Check Customization

```yaml
apiVersion: v1
kind: Service
metadata:
  name: custom-health-service
  annotations:
    loxilb.io/liveness: "yes"
    loxilb.io/lbmode: "onearm"
    loxilb.io/liveness-probe-type: "http"        # HTTP health check
    loxilb.io/liveness-probe-path: "/health"    # Health endpoint
    loxilb.io/liveness-probe-port: "8080"       # Health check port
    loxilb.io/liveness-probe-timeout: "5"       # Timeout (seconds)
    loxilb.io/liveness-probe-interval: "10"     # Check interval (seconds)
spec:
  loadBalancerClass: loxilb.io/loxilb
  type: LoadBalancer
  selector:
    app: custom
  ports:
    - port: 80
      targetPort: 8080
```

**Health Check Monitoring**:
```bash
# Check endpoint health status
vagrant ssh mk8s-node1 -c 'sudo microk8s kubectl exec -n kube-system loxilb-lb-xxxxx -- loxicmd get lb -o wide'

# Monitor health check failures in logs
vagrant ssh mk8s-node1 -c 'sudo microk8s kubectl logs -n kube-system -l app=loxilb-app --tail=100 | grep health'
```

---

## Performance Considerations

### Resource Requirements

| Component | CPU | Memory | Disk | Notes |
|-----------|-----|--------|------|-------|
| MicroK8s Node | 8 cores | 16 GB | 50 GB | Defined in Vagrantfile |
| LoxiLB Pod | 100m | 200 MB | N/A | eBPF data plane overhead |
| kube-loxilb | 100m | 50 MB | N/A | Lightweight controller |

### Scaling Recommendations

**Single Node (Current Setup)**:
- Maximum concurrent connections: ~100K
- Throughput: ~10 Gbps (limited by single node NIC)
- Service limit: 10 LoadBalancer services (CIDR pool dependent)

**Multi-Node Cluster**:
```bash
# Expand to 3-node cluster
export K8SNodes=3
vagrant up

# LoxiLB DaemonSet will run on all nodes
# kube-loxilb will discover all LoxiLB instances
# BGP can be enabled for HA and ECMP routing
```

### Performance Tuning

```bash
# Increase connection tracking table size (on LoxiLB pod)
kubectl exec -n kube-system loxilb-lb-xxxxx -- sysctl -w net.netfilter.nf_conntrack_max=1000000

# Enable RSS (Receive Side Scaling) for multi-core
vagrant ssh mk8s-node1 -c 'sudo ethtool -L eth1 combined 4'

# Increase NIC ring buffer
vagrant ssh mk8s-node1 -c 'sudo ethtool -G eth1 rx 4096 tx 4096'
```

---

## Cleanup and Teardown

```bash
# Remove application resources
vagrant ssh mk8s-node1 -c 'sudo microk8s kubectl delete -f /vagrant/tcp-svc-lb.yml'

# Remove LoxiLB components (if needed)
vagrant ssh mk8s-node1 -c 'sudo microk8s kubectl delete -f /vagrant/kube-loxilb.yml'
vagrant ssh mk8s-node1 -c 'sudo microk8s kubectl delete -f /vagrant/loxilb.yml'

# Destroy Vagrant environment
vagrant destroy -f

# Clean up Vagrant global state
vagrant global-status --prune
```

---

## Comparison with Other Deployment Modes

| Feature | In-Cluster (This Scenario) | External Mode | Service Proxy Mode |
|---------|----------------------------|---------------|-------------------|
| **Deployment** | DaemonSet within cluster | Separate VMs/containers | kube-proxy replacement |
| **Network** | Host network, single interface | Dedicated network interfaces | Cluster network integration |
| **Use Case** | Dev/test, edge, single-node | Production, HA, multi-cluster | Full kube-proxy replacement |
| **Complexity** | Low | Medium | High |
| **Performance** | Good (single-node limited) | Excellent (dedicated hardware) | Excellent (no extra hop) |
| **HA** | Limited (single point failure) | Multi-instance with BGP/ECMP | Built-in via DaemonSet |

---

## References

- **MicroK8s Documentation**: https://microk8s.io/docs
- **LoxiLB Architecture**: https://loxilb-io.github.io/loxilbdocs/arch/
- **Kubernetes LoadBalancer**: https://kubernetes.io/docs/concepts/services-networking/service/#loadbalancer
- **eBPF Programming**: https://ebpf.io/what-is-ebpf
- **One-Arm Load Balancing**: https://www.loxilb.io/post/k8s-nuances-of-in-cluster-external-service-lb-with-loxilb

---

## Next Steps

1. **Enable BGP**: Add `--setBGP` to kube-loxilb for dynamic routing
2. **Multi-Node Cluster**: Scale to 3 nodes for production-like testing
3. **Prometheus Integration**: Deploy monitoring stack for metrics collection
4. **HTTPS/TLS**: Deploy cert-manager and configure TLS termination
5. **Advanced Policies**: Implement rate limiting, WAF rules via annotations
