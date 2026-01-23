# Kubernetes with Calico CNI and In-Cluster LoxiLB - Hands-On Tutorial

## Overview

This tutorial demonstrates **LoxiLB running as a DaemonSet inside a Kubernetes cluster** with **Calico CNI**, providing high-performance L4 load balancing for both **OneArm** and **FullNAT** modes. This in-cluster deployment model is ideal for production Kubernetes environments requiring native load balancing without external dependencies.

**Key Features:**
- Full Kubernetes cluster (kubeadm-based) with Calico CNI
- LoxiLB deployed as DaemonSet on control-plane nodes
- kube-loxilb for Kubernetes Service integration
- Support for TCP, UDP, and SCTP protocols
- OneArm and FullNAT load balancing modes
- IPv4 networking with external access

**Architecture Highlights:**
- **In-Cluster LoxiLB**: Runs on master node with `hostNetwork: true`
- **CNI Integration**: Calico provides pod networking (172.16.1.0/16)
- **Service CIDR**: 172.17.1.0/18 for Kubernetes ClusterIP services
- **External VIP Pool**: 192.168.80.5/32 for LoadBalancer services
- **Worker Nodes**: 2 worker nodes for service endpoints

---

## Network Architecture

### IP Addressing Scheme

| Component | Interface | IP Address | Purpose |
|-----------|-----------|------------|---------|
| **Master Node** | eth1 | 192.168.80.250 | Kubernetes control plane |
| **Worker 1** | eth1 | 192.168.80.201 | Kubernetes worker node |
| **Worker 2** | eth1 | 192.168.80.202 | Kubernetes worker node |
| **Host (Client)** | eth1 | 192.168.80.9 | External client for testing |
| **Host (Client)** | eth2 | 192.168.90.9 | Secondary network |
| **Pod CIDR** | - | 172.16.1.0/16 | Calico pod network |
| **Service CIDR** | - | 172.17.1.0/18 | Kubernetes services |
| **VIP Pool** | - | 192.168.80.5/32 | LoadBalancer external IPs |

### Network Topology

```
┌─────────────────────────────────────────────────────────────────────┐
│                         VirtualBox Environment                       │
│                                                                       │
│  ┌────────────────────────────────────────────────────────────────┐ │
│  │                    Kubernetes Cluster                           │ │
│  │                    Network: 192.168.80.0/24                     │ │
│  │                                                                  │ │
│  │  ┌─────────────────────────────────────────────────────────┐   │ │
│  │  │ Master Node (192.168.80.250)                            │   │ │
│  │  │  - Kubernetes Control Plane                             │   │ │
│  │  │  - Calico CNI Controller                                │   │ │
│  │  │  - kube-loxilb (Deployment)                             │   │ │
│  │  │  - LoxiLB (DaemonSet, hostNetwork)                      │   │ │
│  │  │    ├─ API Server: 11111                                 │   │ │
│  │  │    ├─ BGP: 179                                          │   │ │
│  │  │    └─ gRPC: 50051                                       │   │ │
│  │  └─────────────────────────────────────────────────────────┘   │ │
│  │                              │                                   │ │
│  │                ┌─────────────┴──────────────┐                   │ │
│  │                │                             │                   │ │
│  │  ┌─────────────▼──────────┐  ┌─────────────▼──────────┐        │ │
│  │  │ Worker 1               │  │ Worker 2               │        │ │
│  │  │ 192.168.80.201         │  │ 192.168.80.202         │        │ │
│  │  │  - Calico Node         │  │  - Calico Node         │        │ │
│  │  │  - Service Pods        │  │  - Service Pods        │        │ │
│  │  │    ├─ nginx (onearm)   │  │    ├─ nginx (onearm)   │        │ │
│  │  │    ├─ nginx (fullnat)  │  │    ├─ nginx (fullnat)  │        │ │
│  │  │    ├─ udp-test         │  │    ├─ udp-test         │        │ │
│  │  │    └─ sctp-test        │  │    └─ sctp-test        │        │ │
│  │  └────────────────────────┘  └────────────────────────┘        │ │
│  │                                                                  │ │
│  └──────────────────────────────────────────────────────────────────┘ │
│                                                                       │
│  ┌──────────────────────────────────────────────────────────────┐   │
│  │ Host (Client): 192.168.80.9 / 192.168.90.9                   │   │
│  │  - Test Client for External Access                           │   │
│  │  - curl, udp_client, socat                                   │   │
│  └──────────────────────────────────────────────────────────────┘   │
│                                                                       │
└───────────────────────────────────────────────────────────────────────┘

External LoadBalancer VIP: 192.168.80.5/32
Managed by kube-loxilb, allocated from cidrPools
```

### Traffic Flow Diagrams

#### OneArm Mode Traffic Flow
```
Client (192.168.80.9)
    │
    │ Request to VIP:56002
    │
    ▼
LoxiLB (192.168.80.250) - Master Node
    │
    │ DNAT: VIP:56002 → Pod_IP:80
    │ Source IP: Preserved
    │
    ▼
Service Pod (172.16.x.x:80) - Worker Node
    │
    │ Response to Client IP
    │
    ▼
LoxiLB (Reverse DNAT)
    │
    │ Pod_IP:80 → VIP:56002
    │
    ▼
Client receives response
```

#### FullNAT Mode Traffic Flow
```
Client (192.168.80.9)
    │
    │ Request to VIP:57002
    │
    ▼
LoxiLB (192.168.80.250) - Master Node
    │
    │ DNAT: VIP:57002 → Pod_IP:80
    │ SNAT: Client_IP → LoxiLB_IP
    │
    ▼
Service Pod (172.16.x.x:80) - Worker Node
    │
    │ Response to LoxiLB IP
    │
    ▼
LoxiLB (Reverse SNAT/DNAT)
    │
    │ Pod_IP:80 → VIP:57002
    │ LoxiLB_IP → Client_IP
    │
    ▼
Client receives response
```

---

## Prerequisites

### System Requirements
- **VirtualBox**: 6.1 or later
- **Vagrant**: 2.3 or later
- **Host Resources**:
  - CPU: 8+ cores recommended
  - RAM: 12GB+ available
  - Disk: 40GB+ free space

### Software Versions (from settings.yaml)
- **Kubernetes**: 1.29.2
- **Calico CNI**: 3.26.0
- **Base OS**: Ubuntu 22.04 (Bento box)
- **Docker**: Latest from Ubuntu repositories
- **cri-dockerd**: Latest release

### Host Configuration
Ensure VirtualBox network configuration allows private networks:
```bash
# Create or edit /etc/vbox/networks.conf
sudo mkdir -p /etc/vbox
echo "* 192.168.0.0/16" | sudo tee -a /etc/vbox/networks.conf
```

---

## Environment Setup

### Step 1: Clone Repository
```bash
git clone https://github.com/loxilb-io/loxilb.git
cd loxilb/cicd/k8s-calico-incluster
```

### Step 2: Review Configuration
Inspect `yaml/settings.yaml` for network and software settings:
```bash
cat yaml/settings.yaml
```

**Key Configuration Parameters:**
```yaml
network:
  control_ip: 192.168.80.250      # Master node IP
  pod_cidr: 172.16.1.0/16         # Calico pod network
  service_cidr: 172.17.1.0/18     # Kubernetes service network

software:
  kubernetes: 1.29.2              # K8s version
  calico: 3.26.0                  # Calico version

nodes:
  workers:
    count: 2                       # Number of worker nodes
```

### Step 3: Deploy Environment
```bash
# Start all VMs and configure cluster
./config.sh

# This script performs:
# 1. Destroys existing VMs
# 2. Creates new VMs (master, 2 workers, host)
# 3. Initializes Kubernetes cluster
# 4. Installs Calico CNI
# 5. Deploys LoxiLB and kube-loxilb
# 6. Deploys test services
# 7. Waits for cluster readiness
```

**Deployment Progress:**
```
Expected deployment timeline:
- VM provisioning: 5-10 minutes
- Kubernetes initialization: 2-3 minutes
- Calico deployment: 1-2 minutes
- LoxiLB deployment: 1-2 minutes
- Service deployment: 1 minute
Total: ~15-20 minutes
```

### Step 4: Verify Cluster Status
```bash
# Access master node
vagrant ssh master

# Check node status
kubectl get nodes
# Expected output:
# NAME      STATUS   ROLES           AGE   VERSION
# master    Ready    control-plane   10m   v1.29.2
# worker1   Ready    <none>          9m    v1.29.2
# worker2   Ready    <none>          9m    v1.29.2

# Check all pods
kubectl get pods -A
# Expected output:
# NAMESPACE     NAME                             READY   STATUS
# kube-system   calico-kube-controllers-...      1/1     Running
# kube-system   calico-node-...                  1/1     Running  (3 instances)
# kube-system   kube-loxilb-...                  1/1     Running
# kube-system   loxilb-lb-...                    1/1     Running  (on master)
# default       tcp-onearm-test                  1/1     Running
# default       tcp-fullnat-test                 1/1     Running
# default       udp-onearm-test                  1/1     Running
# default       udp-fullnat-test                 1/1     Running
# default       sctp-onearm-test                 1/1     Running
# default       sctp-fullnat-test                1/1     Running
```

---

## Component Deep Dive

### kube-loxilb Configuration

**File:** `yaml/kube-loxilb.yaml`

**Key Features:**
```yaml
spec:
  containers:
  - name: kube-loxilb
    image: ghcr.io/loxilb-io/kube-loxilb:latest
    args:
    - --cidrPools=defaultPool=192.168.80.5/32  # VIP pool for LoadBalancer
    - --setRoles=0.0.0.0                       # Match all LoxiLB instances
```

**Role and Permissions:**
- **ServiceAccount**: `kube-loxilb` with cluster-wide permissions
- **ClusterRole**: Access to services, endpoints, nodes, pods
- **Gateway API**: Support for Kubernetes Gateway API resources
- **BGP CRDs**: Custom resources for BGP policy management

**CIDR Pool Configuration:**
- Pool name: `defaultPool`
- VIP range: `192.168.80.5/32` (single IP for this demo)
- Auto-allocation: Services with `type: LoadBalancer` get VIP from pool
- Extensible: Can configure multiple pools with different CIDRs

### LoxiLB DaemonSet Configuration

**File:** `yaml/loxilb.yaml`

**DaemonSet Specification:**
```yaml
spec:
  template:
    spec:
      hostNetwork: true                    # Use host network namespace
      dnsPolicy: ClusterFirstWithHostNet   # Resolve cluster DNS
      tolerations:
      - key: "node-role.kubernetes.io/control-plane"
        operator: Exists                   # Schedule on master
      affinity:
        nodeAffinity:
          requiredDuringSchedulingIgnoredDuringExecution:
            nodeSelectorTerms:
            - matchExpressions:
              - key: "node-role.kubernetes.io/control-plane"
                operator: Exists           # Only on control-plane nodes
```

**Container Configuration:**
```yaml
containers:
- name: loxilb-app
  image: "ghcr.io/netlox-dev/loxilb-enterprise:latest"
  command:
  - /root/loxilb-io/loxilb/loxilb
  - --egr-hooks                            # Enable egress hooks
  - --blacklist=cni[0-9a-z]|veth.|flannel.|cali.|tunl.|vxlan[.]calico
  securityContext:
    privileged: true                       # Required for eBPF
    capabilities:
      add: ["SYS_ADMIN"]                   # Required for eBPF maps
```

**Interface Blacklist Explained:**
- `cni[0-9a-z]`: Ignore CNI bridge interfaces
- `veth.`: Ignore virtual ethernet pairs
- `cali.`, `tunl.`, `vxlan[.]calico`: Ignore Calico overlay interfaces
- **Purpose**: Prevent LoxiLB from interfering with CNI networking

**Service Exposure:**
```yaml
apiVersion: v1
kind: Service
metadata:
  name: loxilb-lb-service
  namespace: kube-system
spec:
  clusterIP: None                          # Headless service
  selector:
    app: loxilb-app
  ports:
  - name: loxilb-app
    port: 11111                            # REST API
  - name: loxilb-app-bgp
    port: 179                              # BGP protocol
  - name: loxilb-app-gobgp
    port: 50051                            # goBGP gRPC
```

### Calico CNI Integration

**Installation:**
```bash
# Performed in node_scripts/master.sh
curl https://raw.githubusercontent.com/projectcalico/calico/v3.26.0/manifests/calico.yaml -O
kubectl apply -f calico.yaml
```

**Pod Network Configuration:**
- **CIDR**: 172.16.1.0/16
- **IPAM**: Calico manages pod IP allocation
- **Encapsulation**: VXLAN overlay for cross-node communication
- **Network Policy**: Supports Kubernetes NetworkPolicy resources

**Calico Components:**
```
calico-kube-controllers: Central controller for policy and configuration
calico-node: DaemonSet on each node for routing and policy enforcement
calico-typha: (Optional) Scalability layer for large clusters
```

---

## Service Deployment Modes

### OneArm Mode Configuration

**File:** `yaml/tcp_onearm.yml`

```yaml
apiVersion: v1
kind: Service
metadata:
  name: tcp-lb-onearm
  annotations:
    loxilb.io/liveness: "yes"              # Enable health checks
    loxilb.io/lbmode: "onearm"             # OneArm mode
spec:
  externalTrafficPolicy: Local             # Preserve source IP
  loadBalancerClass: loxilb.io/loxilb      # Use LoxiLB
  selector:
    what: tcp-onearm-test
  ports:
    - port: 56002                          # External port
      targetPort: 80                       # Pod port
  type: LoadBalancer
```

**OneArm Characteristics:**
- **Source IP Preservation**: Client IP visible to pods
- **No SNAT**: Only DNAT applied
- **Routing Requirement**: Pods must route responses through LoxiLB
- **Use Cases**: Logging, access control based on client IP
- **Performance**: Lower overhead (single NAT operation)

**Traffic Pattern:**
```
Client → LoxiLB (DNAT only) → Pod
Pod → LoxiLB (Reverse DNAT) → Client
```

### FullNAT Mode Configuration

**File:** `yaml/tcp_fullnat.yml`

```yaml
apiVersion: v1
kind: Service
metadata:
  name: tcp-lb-fullnat
  annotations:
    loxilb.io/liveness: "yes"              # Enable health checks
    loxilb.io/lbmode: "fullnat"            # FullNAT mode
spec:
  externalTrafficPolicy: Local             # Prefer local endpoints
  loadBalancerClass: loxilb.io/loxilb      # Use LoxiLB
  selector:
    what: tcp-fullnat-test
  ports:
    - port: 57002                          # External port
      targetPort: 80                       # Pod port
  type: LoadBalancer
```

**FullNAT Characteristics:**
- **Double NAT**: Both SNAT and DNAT applied
- **Source IP Masquerading**: Pod sees LoxiLB IP as source
- **No Routing Requirement**: Pod default gateway can be anywhere
- **Use Cases**: Complex network topologies, asymmetric routing
- **Performance**: Slightly higher overhead (double NAT)

**Traffic Pattern:**
```
Client → LoxiLB (DNAT + SNAT) → Pod
Pod → LoxiLB (Reverse SNAT + DNAT) → Client
```

### Mode Comparison Matrix

| Feature | OneArm | FullNAT |
|---------|--------|---------|
| **Source IP Preservation** | Yes | No |
| **NAT Operations** | DNAT only | DNAT + SNAT |
| **Routing Requirement** | Pods route via LoxiLB | No special routing |
| **Performance** | Better | Good |
| **Client IP Visibility** | Preserved | Lost (LoxiLB IP) |
| **Use Case** | IP-based policies | Complex networks |
| **Configuration Complexity** | Higher (routing) | Lower |

---

## Test Scenarios

### Scenario 1: TCP Load Balancing

**OneArm Mode Test:**
```bash
# From host machine
vagrant ssh host

# Test TCP OneArm service (port 56002)
curl -s --connect-timeout 10 http://192.168.80.5:56002

# Expected output:
<!DOCTYPE html>
<html>
<head>
<title>Welcome to nginx!</title>
...
```

**FullNAT Mode Test:**
```bash
# Test TCP FullNAT service (port 57002)
curl -s --connect-timeout 10 http://192.168.80.5:57002

# Expected output: Same nginx welcome page
```

**Verification Commands:**
```bash
# On master node
vagrant ssh master

# Check service allocation
kubectl get svc
# NAME               TYPE           CLUSTER-IP       EXTERNAL-IP     PORT(S)
# tcp-lb-onearm      LoadBalancer   172.17.1.x       192.168.80.5    56002:xxxxx/TCP
# tcp-lb-fullnat     LoadBalancer   172.17.1.y       192.168.80.5    57002:xxxxx/TCP

# Check endpoints
kubectl get endpoints tcp-lb-onearm
kubectl get endpoints tcp-lb-fullnat

# View pod distribution
kubectl get pods -o wide | grep tcp-
```

**Expected Behavior:**
- Both services share the same external IP (192.168.80.5)
- Different ports distinguish services (56002 vs 57002)
- Endpoints distributed across worker nodes
- Health checks keep only healthy endpoints

### Scenario 2: UDP Load Balancing

**UDP Test Client:**
```bash
# From host machine
vagrant ssh host

# Test UDP OneArm service (port 56003)
timeout 5 /vagrant/udp_client 192.168.80.5 56003

# Expected output:
Client: Sending UDP packet to 192.168.80.5:56003
Client: Received response from server

# Test UDP FullNAT service (port 57003)
timeout 5 /vagrant/udp_client 192.168.80.5 57003
```

**Service Configuration:**
```yaml
# yaml/udp_onearm.yml
apiVersion: v1
kind: Service
metadata:
  name: udp-lb-onearm
  annotations:
    loxilb.io/liveness: "yes"
    loxilb.io/lbmode: "onearm"
spec:
  externalTrafficPolicy: Local
  loadBalancerClass: loxilb.io/loxilb
  selector:
    what: udp-onearm-test
  ports:
    - port: 56003
      targetPort: 9999                     # UDP pod port
      protocol: UDP
  type: LoadBalancer
```

**UDP Pod Example:**
```yaml
apiVersion: v1
kind: Pod
metadata:
  name: udp-onearm-test
  labels:
    what: udp-onearm-test
spec:
  containers:
    - name: udp-onearm-test
      image: ghcr.io/loxilb-io/udp-echo:latest
      ports:
        - containerPort: 9999
          protocol: UDP
```

**Troubleshooting UDP:**
```bash
# Check UDP service status
kubectl get svc | grep udp

# Check UDP pod logs
kubectl logs udp-onearm-test
kubectl logs udp-fullnat-test

# Verify UDP connectivity from within cluster
kubectl run -it --rm debug --image=busybox --restart=Never -- sh
# Inside pod:
nc -u 172.17.1.x 56003
```

### Scenario 3: SCTP Multi-Homing Support

**SCTP Test:**
```bash
# From host machine
vagrant ssh host

# Test SCTP OneArm service (port 56004)
socat -T10 - SCTP:192.168.80.5:56004

# Expected output:
server
# (Type message and press Enter)

# Test SCTP FullNAT service (port 57004)
socat -T10 - SCTP:192.168.80.5:57004
```

**SCTP Service Configuration:**
```yaml
# yaml/sctp_onearm.yml
apiVersion: v1
kind: Service
metadata:
  name: sctp-lb-onearm
  annotations:
    loxilb.io/liveness: "yes"
    loxilb.io/lbmode: "onearm"
spec:
  externalTrafficPolicy: Local
  loadBalancerClass: loxilb.io/loxilb
  selector:
    what: sctp-onearm-test
  ports:
    - port: 56004
      targetPort: 9999
      protocol: SCTP                       # SCTP protocol
  type: LoadBalancer
```

**SCTP Pod Configuration:**
```yaml
apiVersion: v1
kind: Pod
metadata:
  name: sctp-onearm-test
  labels:
    what: sctp-onearm-test
spec:
  containers:
    - name: sctp-onearm-test
      image: ghcr.io/loxilb-io/sctp-server:latest
      ports:
        - containerPort: 9999
          protocol: SCTP
```

**SCTP Features:**
- **Multi-Homing**: Support for multiple IP addresses per endpoint
- **Ordered Delivery**: Stream-based message ordering
- **Message Boundaries**: Preserves message framing
- **Telco Use Cases**: Essential for 5G core (N2, N4, S6x interfaces)

**Verify SCTP Kernel Module:**
```bash
# On all nodes
vagrant ssh master
lsmod | grep sctp                          # Should show sctp module

# If not loaded
sudo modprobe sctp

# Verify SCTP support in kernel
cat /proc/net/sctp/eps                     # Should list SCTP endpoints
```

---

## Operational Procedures

### Check LoadBalancer Status

```bash
# List all LoadBalancer services
kubectl get svc -A | grep LoadBalancer

# Get detailed service information
kubectl describe svc tcp-lb-onearm
kubectl describe svc tcp-lb-fullnat

# Check external IP allocation
kubectl get svc -o jsonpath='{range .items[?(@.spec.type=="LoadBalancer")]}{.metadata.name}{"\t"}{.status.loadBalancer.ingress[0].ip}{"\n"}{end}'
```

### Monitor LoxiLB Status

```bash
# Check LoxiLB pod status
kubectl get pods -n kube-system -l app=loxilb-app

# View LoxiLB logs
kubectl logs -n kube-system -l app=loxilb-app --tail=100

# Check kube-loxilb logs
kubectl logs -n kube-system -l app=kube-loxilb-app --tail=100

# Access LoxiLB REST API
LOXILB_IP=$(kubectl get nodes master -o jsonpath='{.status.addresses[?(@.type=="InternalIP")].address}')
curl -s http://$LOXILB_IP:11111/netlox/v1/config/loadbalancer/all | jq .

# Example output:
{
  "lbAttr": [
    {
      "externalIP": "192.168.80.5",
      "port": 56002,
      "protocol": "tcp",
      "mode": "onearm",
      "endpoints": [
        {"endpointIP": "172.16.x.x", "port": 80, "weight": 1}
      ]
    }
  ]
}
```

### Health Check Configuration

**Liveness Probes:**
```yaml
# Enabled via annotation
metadata:
  annotations:
    loxilb.io/liveness: "yes"              # Enable health checks
    loxilb.io/liveness-probe: "tcp"        # Probe type (tcp/http/https)
    loxilb.io/liveness-interval: "10"      # Probe interval (seconds)
    loxilb.io/liveness-retries: "3"        # Failure threshold
```

**Check Active Health Checks:**
```bash
# Via LoxiLB API
curl -s http://$LOXILB_IP:11111/netlox/v1/config/liveness/all | jq .

# Check endpoint health status
kubectl get endpoints -o yaml | grep -A5 "ready"
```

### Scaling Services

**Horizontal Pod Scaling:**
```bash
# Scale up pods
kubectl scale deployment nginx-deployment --replicas=5

# Verify endpoint distribution
kubectl get endpoints tcp-lb-onearm -o yaml

# Watch LoxiLB update endpoints
kubectl logs -n kube-system -l app=loxilb-app --follow | grep -i endpoint
```

**Add More LoxiLB Instances:**
```yaml
# Edit loxilb.yaml to remove node affinity restriction
# (Allow scheduling on worker nodes too)
spec:
  template:
    spec:
      affinity:
        nodeAffinity:
          requiredDuringSchedulingIgnoredDuringExecution:
            nodeSelectorTerms:
            - matchExpressions:
              - key: "loxilb-enabled"      # Custom label
                operator: Exists

# Label nodes for LoxiLB
kubectl label nodes worker1 loxilb-enabled=true
kubectl label nodes worker2 loxilb-enabled=true
```

---

## Troubleshooting Guide

### Issue 1: Services Not Getting External IP

**Symptoms:**
```bash
kubectl get svc
# NAME               TYPE           EXTERNAL-IP   PORT(S)
# tcp-lb-onearm      LoadBalancer   <pending>     56002:xxxxx/TCP
```

**Diagnosis:**
```bash
# Check kube-loxilb logs
kubectl logs -n kube-system -l app=kube-loxilb-app --tail=50

# Common errors:
# "Failed to connect to LoxiLB API"
# "CIDR pool exhausted"
# "No LoxiLB instances found"

# Check LoxiLB service
kubectl get svc -n kube-system loxilb-lb-service
# Should be headless service (ClusterIP: None)

# Check LoxiLB endpoints
kubectl get endpoints -n kube-system loxilb-lb-service
# Should list master node IP on port 11111
```

**Resolution:**
```bash
# Verify LoxiLB pod is running
kubectl get pods -n kube-system -l app=loxilb-app

# Restart kube-loxilb if needed
kubectl delete pod -n kube-system -l app=kube-loxilb-app

# Check CIDR pool configuration
kubectl describe deployment -n kube-system kube-loxilb | grep cidrPools

# Manually test LoxiLB API connectivity
kubectl run -it --rm curl --image=curlimages/curl --restart=Never -- \
  curl -s http://loxilb-lb-service.kube-system:11111/netlox/v1/config/loadbalancer/all
```

### Issue 2: Traffic Not Reaching Pods

**Symptoms:**
```bash
# Curl times out
curl --connect-timeout 10 http://192.168.80.5:56002
# curl: (28) Connection timed out
```

**Diagnosis:**
```bash
# Check pod status
kubectl get pods -o wide | grep tcp-onearm-test
# Pod should be Running

# Check endpoints
kubectl get endpoints tcp-lb-onearm
# Should list pod IPs

# Check LoxiLB rules
vagrant ssh master
sudo loxicmd get lb -o wide

# Example output:
EXT-IP          PORT  PROTO  MODE     ENDPOINTS
192.168.80.5    56002 tcp    onearm   172.16.201.5:80

# Test from master node
curl -s http://192.168.80.5:56002
# If this works, issue is with external routing
```

**Resolution:**
```bash
# Check iptables on master
sudo iptables -t nat -L -n -v | grep 192.168.80.5

# Verify LoxiLB eBPF maps
sudo bpftool map dump name tx_intf_map

# Check Calico network policies
kubectl get networkpolicies -A

# Verify pod connectivity
kubectl exec -it tcp-onearm-test -- wget -qO- http://google.com
# Should succeed (pod has internet access)

# Test direct pod access
POD_IP=$(kubectl get pod tcp-onearm-test -o jsonpath='{.status.podIP}')
vagrant ssh worker1
curl -s http://$POD_IP:80
# Should work if pod is healthy
```

### Issue 3: SCTP Connections Fail

**Symptoms:**
```bash
socat -T10 - SCTP:192.168.80.5:56004
# socat: E connect: Connection refused
```

**Diagnosis:**
```bash
# Check SCTP kernel module on all nodes
vagrant ssh master
lsmod | grep sctp
# Should show: sctp, libcrc32c

# Check SCTP sysctl settings
sysctl net.sctp.* | grep -v "= 0$"

# Verify SCTP service
kubectl get svc sctp-lb-onearm -o yaml
# protocol should be SCTP

# Check pod SCTP listener
kubectl exec -it sctp-onearm-test -- netstat -nlp | grep 9999
# Should show sctp listening on 0.0.0.0:9999
```

**Resolution:**
```bash
# Load SCTP module on all nodes
vagrant ssh master
sudo modprobe sctp

vagrant ssh worker1
sudo modprobe sctp

vagrant ssh worker2
sudo modprobe sctp

# Enable sloppy SCTP in ipvs (already done in common.sh)
sudo sysctl net.ipv4.vs.sloppy_sctp=1

# Restart LoxiLB pod
kubectl delete pod -n kube-system -l app=loxilb-app

# Test SCTP from master node first
vagrant ssh master
sudo yum install -y socat  # or apt-get install socat
socat -T10 - SCTP:192.168.80.5:56004
```

### Issue 4: Calico Networking Issues

**Symptoms:**
```bash
# Pods stuck in ContainerCreating
kubectl get pods
# tcp-onearm-test   0/1   ContainerCreating   0   5m

# Or pods can't reach services
kubectl exec -it tcp-onearm-test -- ping 172.17.1.1
# ping: sendmsg: Network is unreachable
```

**Diagnosis:**
```bash
# Check Calico pod status
kubectl get pods -n kube-system -l k8s-app=calico-node

# Check Calico node logs
kubectl logs -n kube-system -l k8s-app=calico-node --tail=50

# Verify Calico configuration
kubectl get ippools -o yaml
kubectl get bgpconfigurations -o yaml

# Check pod networking
kubectl exec -it tcp-onearm-test -- ip addr
# Should have eth0 with 172.16.x.x address
```

**Resolution:**
```bash
# Restart Calico pods
kubectl delete pods -n kube-system -l k8s-app=calico-node

# Verify Calico installation
kubectl get pods -n kube-system | grep calico

# Check for IP pool exhaustion
calicoctl node status
calicoctl get workloadendpoints

# Recreate pod if needed
kubectl delete pod tcp-onearm-test
# ReplicaSet/Deployment will recreate it
```

### Issue 5: VirtualBox Network Problems

**Symptoms:**
```bash
# Host can't reach VMs
ping 192.168.80.250
# Request timeout

# Or VMs can't reach each other
vagrant ssh master
ping 192.168.80.201
# Network unreachable
```

**Diagnosis:**
```bash
# Check VirtualBox network configuration
VBoxManage list hostonlyifs

# Verify VM network adapters
vagrant ssh master
ip addr show eth1
# Should show 192.168.80.250

# Check routing on host
route -n | grep 192.168.80.0
```

**Resolution:**
```bash
# Recreate VirtualBox host-only networks
VBoxManage hostonlyif remove vboxnet0
VBoxManage hostonlyif remove vboxnet1
vagrant reload

# Or manually configure host-only network
VBoxManage hostonlyif create
VBoxManage hostonlyif ipconfig vboxnet0 --ip 192.168.80.1 --netmask 255.255.255.0

# Enable promiscuous mode for all VMs (for LoxiLB)
VBoxManage modifyvm master --nicpromisc2 allow-all
VBoxManage modifyvm worker1 --nicpromisc2 allow-all
VBoxManage modifyvm worker2 --nicpromisc2 allow-all

# Restart VMs
vagrant halt
vagrant up
```

---

## Configuration Examples

### Example 1: HTTP Service with Session Affinity

```yaml
apiVersion: v1
kind: Service
metadata:
  name: web-lb-sticky
  annotations:
    loxilb.io/liveness: "yes"
    loxilb.io/lbmode: "fullnat"
    loxilb.io/timeout: "3600"              # Session timeout (seconds)
    loxilb.io/sessionAffinity: "ClientIP"  # Source IP-based affinity
spec:
  externalTrafficPolicy: Local
  loadBalancerClass: loxilb.io/loxilb
  selector:
    app: web-app
  ports:
    - port: 80
      targetPort: 8080
  type: LoadBalancer
```

### Example 2: Multi-Port Service

```yaml
apiVersion: v1
kind: Service
metadata:
  name: multi-port-lb
  annotations:
    loxilb.io/liveness: "yes"
    loxilb.io/lbmode: "onearm"
spec:
  externalTrafficPolicy: Local
  loadBalancerClass: loxilb.io/loxilb
  selector:
    app: multi-service
  ports:
    - name: http
      port: 80
      targetPort: 8080
      protocol: TCP
    - name: https
      port: 443
      targetPort: 8443
      protocol: TCP
    - name: metrics
      port: 9090
      targetPort: 9090
      protocol: TCP
  type: LoadBalancer
```

### Example 3: Specific External IP

```yaml
apiVersion: v1
kind: Service
metadata:
  name: fixed-ip-lb
  annotations:
    loxilb.io/liveness: "yes"
    loxilb.io/lbmode: "fullnat"
    loxilb.io/staticIP: "192.168.80.5"     # Request specific IP from pool
spec:
  externalTrafficPolicy: Local
  loadBalancerClass: loxilb.io/loxilb
  selector:
    app: my-app
  ports:
    - port: 443
      targetPort: 8443
  type: LoadBalancer
```

### Example 4: Custom Health Check

```yaml
apiVersion: v1
kind: Service
metadata:
  name: custom-health-lb
  annotations:
    loxilb.io/liveness: "yes"
    loxilb.io/lbmode: "fullnat"
    loxilb.io/liveness-probe: "http"       # HTTP health check
    loxilb.io/liveness-path: "/healthz"    # Custom health endpoint
    loxilb.io/liveness-interval: "5"       # Check every 5 seconds
    loxilb.io/liveness-retries: "2"        # Fail after 2 failures
spec:
  externalTrafficPolicy: Local
  loadBalancerClass: loxilb.io/loxilb
  selector:
    app: web-app
  ports:
    - port: 80
      targetPort: 8080
  type: LoadBalancer
```

---

## Performance Tuning

### LoxiLB Resource Limits

```yaml
# Edit loxilb.yaml
containers:
- name: loxilb-app
  resources:
    requests:
      cpu: "500m"                          # 0.5 CPU core
      memory: "512Mi"
    limits:
      cpu: "2000m"                         # 2 CPU cores
      memory: "2Gi"
```

### Worker Node Resources

```ruby
# Edit Vagrantfile
worker.vm.provider :virtualbox do |vbox|
  vbox.customize ["modifyvm", :id, "--memory", 8192]  # 8GB RAM
  vbox.customize ["modifyvm", :id, "--cpus", 4]       # 4 CPU cores
end
```

### Calico Performance Settings

```yaml
# Customize calico.yaml
kind: ConfigMap
apiVersion: v1
metadata:
  name: calico-config
  namespace: kube-system
data:
  # Enable VXLAN checksum offload
  veth_mtu: "1410"
  # Increase Felix performance
  felix_log_severity_screen: "warning"
  felix_iptables_refresh_interval: "60"
```

### Connection Tracking Limits

```bash
# Increase conntrack table size on all nodes
vagrant ssh master
sudo sysctl -w net.netfilter.nf_conntrack_max=524288
sudo sysctl -w net.netfilter.nf_conntrack_buckets=131072

# Make persistent
echo "net.netfilter.nf_conntrack_max=524288" | sudo tee -a /etc/sysctl.conf
echo "net.netfilter.nf_conntrack_buckets=131072" | sudo tee -a /etc/sysctl.conf
```

---

## Cleanup

### Remove All Resources

```bash
# Stop and destroy all VMs
vagrant destroy -f

# Clean up Vagrant state
rm -rf .vagrant configs

# Remove VirtualBox networks (optional)
VBoxManage list hostonlyifs | grep vboxnet | awk '{print $2}' | while read net; do
  VBoxManage hostonlyif remove $net
done
```

### Selective Cleanup

```bash
# Remove only test services
vagrant ssh master
kubectl delete -f /vagrant/yaml/tcp_onearm.yml
kubectl delete -f /vagrant/yaml/tcp_fullnat.yml
kubectl delete -f /vagrant/yaml/udp_onearm.yml
kubectl delete -f /vagrant/yaml/udp_fullnat.yml
kubectl delete -f /vagrant/yaml/sctp_onearm.yml
kubectl delete -f /vagrant/yaml/sctp_fullnat.yml

# Remove LoxiLB
kubectl delete -f /vagrant/yaml/loxilb.yaml
kubectl delete -f /vagrant/yaml/kube-loxilb.yaml

# Keep cluster running for other tests
```

---

## Advanced Topics

### BGP Integration (Future Enhancement)

**Enable BGP in kube-loxilb:**
```yaml
# Edit kube-loxilb.yaml
args:
- --cidrPools=defaultPool=192.168.80.5/32
- --setBGP=64512                           # Local AS number
- --listenBGPPort=1791                     # BGP listen port
- --extBGPPeers=192.168.80.1:65001         # External BGP peer
```

**Configure BGP Peer:**
```bash
# Create BGP peer resource
kubectl apply -f - <<EOF
apiVersion: bgppeer.loxilb.io/v1
kind: BGPPeerService
metadata:
  name: external-router
spec:
  ipAddress: 192.168.80.1
  remoteAs: 65001
  remotePort: 179
EOF
```

### Multi-Cluster LoxiLB

**Scenario:** Federate multiple clusters with shared LoxiLB instances

```yaml
# Cluster A kube-loxilb
args:
- --setRoles=cluster-a                     # Cluster identifier
- --cidrPools=poolA=192.168.80.10-192.168.80.20

# Cluster B kube-loxilb
args:
- --setRoles=cluster-b
- --cidrPools=poolB=192.168.80.30-192.168.80.40
```

### IPv6 Support

**Enable IPv6 in Calico:**
```yaml
# Edit calico.yaml
kind: ConfigMap
apiVersion: v1
metadata:
  name: calico-config
data:
  cni_network_config: |-
    {
      "name": "k8s-pod-network",
      "cniVersion": "0.3.1",
      "plugins": [
        {
          "type": "calico",
          "ipam": {
            "type": "calico-ipam",
            "assign_ipv4": "true",
            "assign_ipv6": "true"            # Enable IPv6
          }
        }
      ]
    }
```

**Configure IPv6 VIP Pool:**
```yaml
# kube-loxilb with IPv6
args:
- --cidrPools=ipv6Pool=2001:db8::/64
```

---

## Validation Automation

### Automated Testing Script

**File:** `validation.sh`

```bash
#!/bin/bash
source ../common.sh
echo k8s-calico-incluster

# Wait for external IP allocation (up to 120 seconds)
for((i=0; i<120; i++)); do
  extLB=$(vagrant ssh master -c 'kubectl get svc' 2> /dev/null | grep "tcp-lb-fullnat")
  read -a strarr <<< "$extLB"
  if [[ ${strarr[3]} != *"none"* && ${strarr[3]} != *"pending"* ]]; then
    extIP="$(cut -d'-' -f2 <<<${strarr[3]})"
    break
  fi
  sleep 1
done

# Test all protocols in both modes
mode=( "onearm" "fullnat" )
tcp_port=( 56002 57002 )
udp_port=( 56003 57003 )
sctp_port=( 56004 57004 )

for ((i=0;i<=1;i++)); do
  # TCP test
  out=$(vagrant ssh host -c "curl -s --connect-timeout 10 http://$extIP:${tcp_port[i]}")
  if [[ ${out} == *"nginx"* ]]; then
    echo "TCP (${mode[i]}): OK"
  else
    echo "TCP (${mode[i]}): FAILED"
  fi

  # UDP test
  out=$(vagrant ssh host -c "timeout 5 /vagrant/udp_client $extIP ${udp_port[i]}")
  if [[ ${out} == *"Client"* ]]; then
    echo "UDP (${mode[i]}): OK"
  else
    echo "UDP (${mode[i]}): FAILED"
  fi

  # SCTP test
  out=$(vagrant ssh host -c "socat -T10 - SCTP:$extIP:${sctp_port[i]}")
  if [[ ${out} == *"server"* ]]; then
    echo "SCTP (${mode[i]}): OK"
  else
    echo "SCTP (${mode[i]}): FAILED"
  fi
done
```

**Run Validation:**
```bash
chmod +x validation.sh
./validation.sh

# Expected output:
# K8s-calico-incluster TCP  (onearm)  [OK]
# K8s-calico-incluster UDP  (onearm)  [OK]
# K8s-calico-incluster SCTP (onearm)  [OK]
# K8s-calico-incluster TCP  (fullnat) [OK]
# K8s-calico-incluster UDP  (fullnat) [OK]
# K8s-calico-incluster SCTP (fullnat) [OK]
```

---

## Comparison with Other Scenarios

| Feature | k8s-calico-incluster | k3s-flannel-incluster | minikube-incluster |
|---------|----------------------|------------------------|--------------------|
| **Kubernetes Distribution** | Full kubeadm | Lightweight K3s | Local development |
| **CNI** | Calico | Flannel | Calico/Flannel |
| **Production Ready** | Yes | Yes | No |
| **Resource Usage** | High | Medium | Low |
| **Network Policies** | Yes (Calico) | Limited | Yes |
| **Multi-Node** | Yes (3 nodes) | Yes | Single node |
| **LoxiLB Mode** | In-cluster | In-cluster | In-cluster |
| **Setup Complexity** | Medium | Low | Very Low |

---

## Reference

### Key Files
- **Vagrantfile**: VM definitions and provisioning
- **yaml/settings.yaml**: Cluster configuration parameters
- **yaml/kube-loxilb.yaml**: kube-loxilb deployment
- **yaml/loxilb.yaml**: LoxiLB DaemonSet
- **node_scripts/common.sh**: Common node setup
- **node_scripts/master.sh**: Master node initialization
- **config.sh**: Full cluster deployment script
- **validation.sh**: Automated test suite

### Important URLs
- LoxiLB Documentation: https://docs.loxilb.io
- Calico Documentation: https://docs.projectcalico.org
- Kubernetes Documentation: https://kubernetes.io/docs
- LoxiLB GitHub: https://github.com/loxilb-io/loxilb
- kube-loxilb GitHub: https://github.com/loxilb-io/kube-loxilb

### Default Credentials
- Kubernetes admin config: `/vagrant/configs/config`
- LoxiLB API: No authentication (port 11111)
- Vagrant SSH: `vagrant ssh <node>`

### Port Reference

| Service | Port | Protocol | Purpose |
|---------|------|----------|---------|
| LoxiLB API | 11111 | TCP | REST API |
| BGP | 179 | TCP | Routing protocol |
| goBGP gRPC | 50051 | TCP | BGP management |
| TCP OneArm | 56002 | TCP | Test service |
| TCP FullNAT | 57002 | TCP | Test service |
| UDP OneArm | 56003 | UDP | Test service |
| UDP FullNAT | 57003 | UDP | Test service |
| SCTP OneArm | 56004 | SCTP | Test service |
| SCTP FullNAT | 57004 | SCTP | Test service |

---

## Conclusion

This k8s-calico-incluster scenario demonstrates a **production-grade Kubernetes cluster** with **LoxiLB as an in-cluster load balancer**. The combination of:

- **Full Kubernetes** for production workloads
- **Calico CNI** for advanced networking and policies
- **In-cluster LoxiLB** for native load balancing
- **Multi-protocol support** (TCP, UDP, SCTP)
- **Flexible NAT modes** (OneArm, FullNAT)

...makes this configuration suitable for enterprise deployments requiring high performance, scalability, and feature richness.

**Next Steps:**
1. Explore BGP integration for external routing
2. Implement Kubernetes NetworkPolicies with Calico
3. Scale to more worker nodes and test performance
4. Integrate with monitoring (Prometheus/Grafana)
5. Configure SSL/TLS termination for HTTPS services

For production use, consider:
- High availability LoxiLB (multiple instances)
- External secret management (Vault, Sealed Secrets)
- CI/CD integration for automated deployments
- Backup and disaster recovery procedures
