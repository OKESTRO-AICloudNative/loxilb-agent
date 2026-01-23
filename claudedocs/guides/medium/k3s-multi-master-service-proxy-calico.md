# K3s Multi-Master Service Proxy with Calico - Hands-On Tutorial

## Overview

This comprehensive tutorial demonstrates a production-grade Kubernetes setup with high availability, featuring:

- **Multi-master K3s cluster** with 3 control plane nodes for HA
- **LoxiLB in-cluster mode** providing both service proxy (kube-proxy replacement) and LoadBalancer capabilities
- **Calico CNI** for network policy and pod networking with VXLAN encapsulation
- **IPVS-based service proxy** for high-performance connection handling
- **Shared VIP** (192.168.80.80) for API server load balancing across masters

### Architecture Highlights

- **Control Plane HA**: 3 master nodes with embedded etcd for distributed consensus
- **Service Proxy**: LoxiLB replaces kube-proxy with eBPF/IPVS acceleration
- **CNI Integration**: Calico provides overlay networking and network policies
- **LoadBalancer**: In-cluster LoxiLB instances provide external service access
- **Production Features**: Health monitoring, session persistence, multi-protocol support

## Network Topology

```
┌─────────────────────────────────────────────────────────────────┐
│                    External Network (192.168.80.0/24)           │
│                                                                  │
│  ┌──────────────┐                                               │
│  │ External Host│  192.168.80.9                                 │
│  │  (Testing)   │                                               │
│  └──────────────┘                                               │
│         │                                                        │
│         │ Access via VIP                                        │
│         ▼                                                        │
│   192.168.80.80/32 (Shared VIP - API Server LoadBalancer)       │
│         │                                                        │
│         ├──────────────┬──────────────┬──────────────────┐      │
│         │              │              │                  │      │
│  ┌──────▼─────┐ ┌─────▼──────┐ ┌─────▼──────┐  ┌──────▼─────┐ │
│  │  Master1   │ │  Master2   │ │  Master3   │  │  Worker1   │ │
│  │ Control +  │ │ Control +  │ │ Control +  │  │  Worker    │ │
│  │ LoxiLB Pod │ │ LoxiLB Pod │ │ LoxiLB Pod │  │  Node      │ │
│  │.80.10      │ │.80.11      │ │.80.12      │  │.80.101     │ │
│  └────────────┘ └────────────┘ └────────────┘  └────────────┘ │
│       │              │              │                │          │
│       │              │              │                │          │
│       └──────────────┴──────────────┴────────────────┘          │
│                          │                                      │
│                    Calico VXLAN                                 │
│                  10.42.0.0/16 Pod Network                       │
└─────────────────────────────────────────────────────────────────┘

┌─────────────────────────────────────────────────────────────────┐
│            Management Network (192.168.90.0/24)                  │
│                                                                  │
│    192.168.90.9      .90.10       .90.11       .90.12           │
│  ┌────────────┐  ┌──────────┐  ┌──────────┐  ┌──────────┐      │
│  │   Host     │  │ Master1  │  │ Master2  │  │ Master3  │      │
│  └────────────┘  └──────────┘  └──────────┘  └──────────┘      │
└─────────────────────────────────────────────────────────────────┘
```

### Component Distribution

**Master Nodes (Control Plane + LoxiLB):**
- Each runs K3s control plane components (API server, controller manager, scheduler)
- Embedded etcd for distributed state
- LoxiLB DaemonSet pod for service proxy functionality
- Tolerations allow scheduling on control plane nodes

**Worker Nodes:**
- Run application workloads
- Connect to API server via shared VIP (192.168.80.80)
- Use LoxiLB for service networking (IPVS mode)

## Prerequisites

### System Requirements

**Hardware:**
- Host machine with at least 32GB RAM
- 8+ CPU cores recommended
- 100GB free disk space

**Software:**
- VirtualBox 6.1+
- Vagrant 2.2+
- 20GB+ available memory for VMs

### VM Resource Allocation

| Node Type | Count | Memory | CPUs | Networks |
|-----------|-------|--------|------|----------|
| Host      | 1     | 4GB    | 4    | 2 (mgmt + external) |
| Master    | 3     | 8GB    | 3    | 2 (mgmt + external) |
| Worker    | 2     | 4GB    | 3    | 1 (external) |

**Total Resources:** 36GB RAM, 22 CPUs

## Quick Start

### 1. Clone and Navigate

```bash
cd loxilb-enterprise/cicd/k3s-multi-master-service-proxy-calico
```

### 2. Deploy Infrastructure

```bash
# Clean any existing VMs
./config.sh

# This will:
# - Destroy any existing VirtualBox VMs from this scenario
# - Create 6 VMs (1 host, 3 masters, 2 workers)
# - Bootstrap K3s multi-master cluster
# - Install Calico CNI
# - Deploy LoxiLB as DaemonSet
# - Configure service proxy functionality
```

**Expected deployment time:** 15-20 minutes

### 3. Verify Cluster

```bash
# Check cluster status
vagrant ssh master1 -c 'sudo kubectl get nodes'

# Expected output:
# NAME       STATUS   ROLES                       AGE   VERSION
# master1    Ready    control-plane,etcd,master   10m   v1.28.x+k3s1
# master2    Ready    control-plane,etcd,master   9m    v1.28.x+k3s1
# master3    Ready    control-plane,etcd,master   9m    v1.28.x+k3s1
# worker1    Ready    <none>                      8m    v1.28.x+k3s1
# worker2    Ready    <none>                      8m    v1.28.x+k3s1
```

### 4. Verify LoxiLB Pods

```bash
vagrant ssh master1 -c 'sudo kubectl get pods -n kube-system -l app=loxilb-app'

# Expected output:
# NAME              READY   STATUS    RESTARTS   AGE
# loxilb-lb-xxxxx   1/1     Running   0          8m
# loxilb-lb-yyyyy   1/1     Running   0          8m
# loxilb-lb-zzzzz   1/1     Running   0          8m
```

### 5. Run Validation Tests

```bash
./validation.sh

# Tests TCP, UDP, and SCTP service connectivity
# Expected: All tests pass [OK]
```

## Detailed Component Configuration

### 1. Multi-Master Setup

#### Master1 Bootstrap Configuration

The first master initializes the cluster:

```bash
# master1.sh key components:

# Bootstrap VIP on loopback for API server access
ip addr add 192.168.80.80/32 dev lo

# Install IPVS tools for service proxy
apt-get install ipvsadm ipset -y

# Initialize K3s with cluster-init for embedded etcd
curl -fL https://get.k3s.io | sh -s - server \
  --node-ip=192.168.80.10 \
  --cluster-init \                    # Enable embedded etcd HA
  --disable servicelb \                # LoxiLB replaces servicelb
  --disable traefik \                  # No default ingress
  --disable-cloud-controller \
  --flannel-backend=none \             # Calico handles CNI
  --kube-proxy-arg proxy-mode=ipvs \   # Use IPVS mode
  --disable-network-policy \           # Calico handles policies
  --cluster-cidr=10.42.0.0/16 \        # Pod CIDR for Calico
  --tls-san 192.168.80.80 \            # Add VIP to TLS cert
  --node-external-ip=192.168.80.10
```

**Key Features:**
- `--cluster-init`: Enables embedded etcd for HA without external etcd cluster
- `--tls-san`: Adds VIP to API server certificate for secure access
- `--kube-proxy-arg proxy-mode=ipvs`: Optimizes for LoxiLB's IPVS compatibility

#### Master2/Master3 Join Configuration

Additional masters join the existing cluster:

```bash
# master2.sh / master3.sh key components:

curl -fL https://get.k3s.io | K3S_TOKEN=${NODE_TOKEN} sh -s - server \
  --server https://192.168.80.10:6443 \  # Join via first master
  --node-ip=192.168.80.11 \               # Master2 IP (or .12 for master3)
  --node-external-ip=192.168.80.80 \      # Share VIP
  --disable traefik \
  --disable servicelb \
  --flannel-backend=none \
  --kube-proxy-arg proxy-mode=ipvs \
  --tls-san 192.168.80.80
```

#### API Server Load Balancing

The cluster uses a pre-configured load balancer for the Kubernetes API server:

**Configuration Files:**

`lbconfig.txt` - Defines the API server load balancer:
```json
{
   "lbAttr":[{
      "serviceArguments":{
         "externalIP":"192.168.80.80",    // Shared VIP
         "port":6443,                      // API server port
         "protocol":"tcp",
         "mode":1,                         // Fullnat mode
         "Monitor":true                    // Health checking enabled
      },
      "endpoints":[
         {"endpointIP":"192.168.80.10", "targetPort":6443},  // Master1
         {"endpointIP":"192.168.80.11", "targetPort":6443},  // Master2
         {"endpointIP":"192.168.80.12", "targetPort":6443}   // Master3
      ]
   }]
}
```

`EPconfig.txt` - Defines health probes for API servers:
```json
{
   "Attr":[
      {
         "hostName":"192.168.80.10",
         "probeType":"tcp",
         "probePort":6443,
         "probeDuration":5,
         "inactiveReTries":2
      }
      // Similar entries for .80.11 and .80.12
   ]
}
```

These files are copied to `/etc/loxilb/` on all nodes, allowing LoxiLB to automatically configure API server load balancing on startup.

### 2. Calico CNI Configuration

#### Installation

```bash
# Install Tigera operator
kubectl create -f https://raw.githubusercontent.com/projectcalico/calico/v3.26.1/manifests/tigera-operator.yaml

# Apply custom configuration
kubectl create -f custom-resources.yaml
```

#### Custom Resources Configuration

`custom-resources.yaml`:
```yaml
apiVersion: operator.tigera.io/v1
kind: Installation
metadata:
  name: default
spec:
  calicoNetwork:
    ipPools:
    - blockSize: 26                    # /26 blocks per node (64 IPs)
      cidr: 10.42.0.0/16               # Pod network CIDR
      encapsulation: VXLAN             # Overlay networking
      natOutgoing: Enabled             # NAT for external traffic
      nodeSelector: all()

---
apiVersion: projectcalico.org/v3
kind: FelixConfiguration
metadata:
  name: default
spec:
  vxlanPort: 8472                      # Standard VXLAN port
```

**Calico Features:**
- **VXLAN Encapsulation**: Overlay networking for pod communication across nodes
- **NAT Outgoing**: Automatic SNAT for pods accessing external networks
- **Network Policies**: Fine-grained pod-to-pod communication control
- **Felix Agent**: Handles routing, ACLs, and network policy enforcement

### 3. LoxiLB Service Proxy Configuration

#### DaemonSet Deployment

`loxilb.yml` deploys LoxiLB on all master nodes:

```yaml
apiVersion: apps/v1
kind: DaemonSet
metadata:
  name: loxilb-lb
  namespace: kube-system
spec:
  template:
    spec:
      hostNetwork: true                    # Access host network stack
      tolerations:
      - key: "node-role.kubernetes.io/master"
        operator: Exists                   # Run on masters
      - key: "node-role.kubernetes.io/control-plane"
        operator: Exists

      volumes:
      - name: hllb
        hostPath:
          path: /etc/loxilb              # Config directory
          type: DirectoryOrCreate

      containers:
      - name: loxilb-app
        image: "ghcr.io/netlox-dev/loxilb-enterprise:latest"
        command:
        - /root/loxilb-io/loxilb/loxilb
        args:
        - --egr-hooks                    # Enable egress processing
        - --ipvs-compat                  # IPVS compatibility mode
        - --blacklist=eth0               # Exclude management interface

        volumeMounts:
        - name: hllb
          mountPath: /etc/loxilb         # Mount config files

        securityContext:
          privileged: true                # Required for eBPF
          capabilities:
            add: ["SYS_ADMIN"]
```

**Key Arguments:**
- `--egr-hooks`: Enables egress traffic processing for stateful NAT
- `--ipvs-compat`: Provides compatibility with K3s IPVS kube-proxy mode
- `--blacklist=eth0`: Prevents LoxiLB from managing the management interface

#### Kube-loxilb Configuration

`kube-loxilb.yml` configures the Kubernetes integration:

```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: kube-loxilb
  namespace: kube-system
spec:
  template:
    spec:
      affinity:
        nodeAffinity:
          requiredDuringSchedulingIgnoredDuringExecution:
            nodeSelectorTerms:
            - matchExpressions:
              - key: "node-role.kubernetes.io/master"
                operator: Exists              # Schedule on masters

      containers:
      - name: kube-loxilb
        image: ghcr.io/loxilb-io/kube-loxilb:latest
        args:
        - --cidrPools=defaultPool=192.168.80.200/32     # LoadBalancer IP pool
        - --setRoles=0.0.0.0                            # All nodes can be LB
        - --excludeRoleList=192.168.80.101,192.168.80.102  # Exclude workers
```

**Configuration Details:**
- `--cidrPools`: Defines IP pool for LoadBalancer services
- `--setRoles=0.0.0.0`: Allows all nodes to participate in load balancing
- `--excludeRoleList`: Prevents worker nodes from advertising LB VIPs

### 4. Worker Node Configuration

Workers join as agents and use IPVS for service proxy:

```bash
# worker.sh key components:

curl -sfL https://get.k3s.io | K3S_URL='https://192.168.80.80:6443' \
  K3S_TOKEN=${NODE_TOKEN} sh -s - agent \
  --server https://192.168.80.80:6443 \      # API server via VIP
  --node-ip=${WORKER_ADDR} \
  --flannel-iface=eth1 \                     # Calico interface
  --kube-proxy-arg proxy-mode=ipvs \         # IPVS mode
  --disable-apiserver-lb                     # Use LoxiLB instead
```

## Test Scenarios

### Scenario 1: TCP LoadBalancer Service

Deploy and test an HTTP service with LoadBalancer type.

#### 1.1 Deploy TCP Service

```bash
vagrant ssh master1 -c 'sudo kubectl apply -f /vagrant/tcp-onearm.yml'
```

**Service Configuration:**
```yaml
apiVersion: v1
kind: Service
metadata:
  name: tcp-lb-onearm
  annotations:
    loxilb.io/liveness: "yes"              # Enable health checks
    loxilb.io/lbmode: "onearm"             # One-arm LB mode
spec:
  externalTrafficPolicy: Local             # Preserve source IP
  loadBalancerClass: loxilb.io/loxilb      # Use LoxiLB
  selector:
    what: tcp-onearm-pod
  ports:
    - port: 57002
      targetPort: 80
  type: LoadBalancer
```

#### 1.2 Verify Service Provisioning

```bash
vagrant ssh master1 -c 'sudo kubectl get svc tcp-lb-onearm'

# Expected output:
# NAME            TYPE           CLUSTER-IP      EXTERNAL-IP      PORT(S)
# tcp-lb-onearm   LoadBalancer   10.43.x.x       192.168.80.200   57002:xxxxx/TCP
```

#### 1.3 Test from External Host

```bash
vagrant ssh host -c 'curl -s http://192.168.80.200:57002'

# Expected response:
# <!DOCTYPE html>
# <html>
# <head>
# <title>Welcome to nginx!</title>
# ...
```

#### 1.4 Verify Load Balancing

```bash
# Check LoxiLB load balancer rules on any master
vagrant ssh master1 -c 'sudo loxicmd get lb -o wide'

# Expected output shows:
# EXT-IP          PORT  PROTO  NAME            ENDPOINTS
# 192.168.80.200  57002 tcp    tcp-lb-onearm   10.42.x.x:80
```

#### 1.5 Check IPVS Configuration

```bash
vagrant ssh master1 -c 'sudo ipvsadm -Ln'

# Shows IPVS rules for service proxy
# IP Virtual Server version 1.2.1 (size=4096)
# Prot LocalAddress:Port Scheduler Flags
#   -> RemoteAddress:Port           Forward Weight ActiveConn InActConn
# TCP  10.43.x.x:57002 rr
#   -> 10.42.x.x:80                 Masq    1      0          0
```

### Scenario 2: UDP Service with DaemonSet

Test UDP load balancing with multiple replicas.

#### 2.1 Deploy UDP Service

```bash
vagrant ssh master1 -c 'sudo kubectl apply -f /vagrant/udp-onearm-ds.yml'
```

**DaemonSet Configuration:**
```yaml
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
    - port: 55002
      targetPort: 9999
      protocol: UDP
  type: LoadBalancer
---
apiVersion: apps/v1
kind: DaemonSet
metadata:
  name: udp-onearm-ds
spec:
  selector:
    matchLabels:
      what: udp-onearm-test
  template:
    metadata:
      labels:
        what: udp-onearm-test
    spec:
      containers:
      - name: udp-onearm-test
        image: ghcr.io/loxilb-io/udp_server:latest
        ports:
        - containerPort: 9999
          protocol: UDP
```

#### 2.2 Verify DaemonSet Pods

```bash
vagrant ssh master1 -c 'sudo kubectl get pods -l what=udp-onearm-test -o wide'

# Expected output:
# NAME                 READY   STATUS    NODE      IP
# udp-onearm-ds-xxxxx  1/1     Running   master1   10.42.0.x
# udp-onearm-ds-yyyyy  1/1     Running   master2   10.42.1.x
# udp-onearm-ds-zzzzz  1/1     Running   master3   10.42.2.x
# udp-onearm-ds-aaaaa  1/1     Running   worker1   10.42.3.x
# udp-onearm-ds-bbbbb  1/1     Running   worker2   10.42.4.x
```

#### 2.3 Test UDP Connectivity

```bash
vagrant ssh host -c '/vagrant/udp_client 192.168.80.200 55002'

# Expected output:
# Client: Sending request to 192.168.80.200:55002
# Client: Received response: Hello from UDP server
```

#### 2.4 Verify Load Distribution

```bash
# Send multiple requests and observe distribution
for i in {1..10}; do
  vagrant ssh host -c '/vagrant/udp_client 192.168.80.200 55002' 2>/dev/null
done

# Check connection distribution on LoxiLB
vagrant ssh master1 -c 'sudo loxicmd get conntrack | grep 55002'
```

### Scenario 3: SCTP Multi-homing Service

Test SCTP protocol support for telco workloads.

#### 3.1 Deploy SCTP Service

```bash
vagrant ssh master1 -c 'sudo kubectl apply -f /vagrant/sctp-onearm-ds.yml'
```

**Service Configuration:**
```yaml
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
    - port: 55003
      targetPort: 9999
      protocol: SCTP
  type: LoadBalancer
```

#### 3.2 Test SCTP Connection

```bash
vagrant ssh host -c 'sctp_darn -H 192.168.80.9 -h 192.168.80.200 -p 55003 -s < /vagrant/input'

# Expected output:
# New connection, peer addresses
# 192.168.80.200:55003
# Sending data...
# Data sent successfully
```

#### 3.3 Verify SCTP Support

```bash
# Check SCTP modules loaded
vagrant ssh master1 -c 'lsmod | grep sctp'

# Verify LoxiLB handling SCTP
vagrant ssh master1 -c 'sudo loxicmd get lb | grep sctp'
```

## Advanced Operations

### Master Failover Testing

#### Test API Server HA

```bash
# 1. Check current API server connectivity
vagrant ssh worker1 -c 'sudo kubectl get nodes'

# 2. Simulate master1 failure
vagrant halt master1

# 3. Verify API server still accessible via VIP
vagrant ssh worker2 -c 'sudo kubectl get nodes'

# Expected: API continues to work via master2/master3

# 4. Check LoxiLB health probe marking master1 inactive
vagrant ssh master2 -c 'sudo loxicmd get lb -o wide'
# Should show master1 endpoint as inactive

# 5. Restore master1
vagrant up master1

# 6. Verify master1 rejoins cluster
vagrant ssh master1 -c 'sudo kubectl get nodes'
```

#### Test etcd Quorum

```bash
# K3s uses embedded etcd with 3 members
# Cluster tolerates 1 node failure (quorum: 2/3)

# Stop master1
vagrant halt master1

# Verify cluster operation
vagrant ssh master2 -c 'sudo kubectl get nodes'
# Should work (quorum maintained: 2/3)

# Stop master2 (now 2 nodes down)
vagrant halt master2

# Verify cluster fails
vagrant ssh master3 -c 'sudo kubectl get nodes'
# Should timeout (no quorum: 1/3)

# Restore nodes
vagrant up master1 master2
```

### Service Proxy Performance

#### Benchmark IPVS Performance

```bash
# Deploy high-performance test service
vagrant ssh master1 << 'EOF'
kubectl apply -f /vagrant/iperf-onearm-ds-all.yml
EOF

# Wait for pods to be ready
sleep 30

# Run iperf3 benchmark from host
vagrant ssh host -c 'iperf3 -c 192.168.80.200 -p 5201 -t 30 -P 4'

# Expected throughput: 5-10 Gbps (depends on hardware)
```

#### Monitor Connection Tracking

```bash
# Real-time connection tracking
vagrant ssh master1 -c 'watch -n 1 "sudo loxicmd get conntrack | wc -l"'

# Per-protocol statistics
vagrant ssh master1 -c 'sudo ipvsadm -Ln --stats'

# Connection rate
vagrant ssh master1 -c 'sudo ipvsadm -Ln --rate'
```

### Network Policy Testing

#### Deploy Network Policies with Calico

```bash
vagrant ssh master1 << 'EOF'
# Create test namespace
kubectl create namespace policy-test

# Deploy backend pods
kubectl run backend -n policy-test --image=nginx --labels="app=backend"

# Deploy frontend pods
kubectl run frontend -n policy-test --image=busybox --labels="app=frontend" -- sleep 3600

# Test connectivity before policy
kubectl exec -n policy-test frontend -- wget -O- --timeout=2 backend
# Should succeed

# Apply deny-all policy
kubectl apply -f - << 'POLICY'
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: deny-all
  namespace: policy-test
spec:
  podSelector: {}
  policyTypes:
  - Ingress
POLICY

# Test connectivity after policy
kubectl exec -n policy-test frontend -- wget -O- --timeout=2 backend
# Should timeout (policy blocks)

# Apply allow policy for frontend
kubectl apply -f - << 'POLICY'
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: allow-frontend
  namespace: policy-test
spec:
  podSelector:
    matchLabels:
      app: backend
  policyTypes:
  - Ingress
  ingress:
  - from:
    - podSelector:
        matchLabels:
          app: frontend
POLICY

# Test connectivity after allow policy
kubectl exec -n policy-test frontend -- wget -O- --timeout=2 backend
# Should succeed (policy allows)
EOF
```

### LoxiLB Configuration Management

#### Update Load Balancer Configuration

```bash
# SSH to master node
vagrant ssh master1

# Add new load balancer rule
sudo loxicmd create lb 192.168.80.201 --tcp=8080:80 \
  --endpoints=10.42.0.10:80,10.42.1.10:80

# Check configuration
sudo loxicmd get lb

# Enable session persistence
sudo loxicmd create session 192.168.80.201 --tcp=8080 \
  --mode=client-ip --timeout=3600

# Verify session configuration
sudo loxicmd get session
```

#### Health Probe Configuration

```bash
# Create custom health probe
vagrant ssh master1 << 'EOF'
sudo loxicmd create endpoint 10.42.0.10 \
  --probe-type=http \
  --probe-port=80 \
  --probe-path=/health \
  --probe-duration=10 \
  --inactive-retries=3
EOF

# Check endpoint health status
vagrant ssh master1 -c 'sudo loxicmd get endpoint -o wide'
```

## Troubleshooting Guide

### Issue 1: Cluster Nodes Not Ready

**Symptoms:**
```bash
vagrant ssh master1 -c 'sudo kubectl get nodes'
# Shows NotReady status
```

**Diagnosis:**
```bash
# Check Calico pod status
vagrant ssh master1 -c 'sudo kubectl get pods -n calico-system'

# Check CNI logs
vagrant ssh master1 -c 'sudo kubectl logs -n calico-system -l k8s-app=calico-node --tail=50'

# Verify VXLAN interface
vagrant ssh master1 -c 'ip link show vxlan.calico'
```

**Resolution:**
```bash
# Restart Calico pods
vagrant ssh master1 -c 'sudo kubectl delete pod -n calico-system -l k8s-app=calico-node'

# Wait for pods to restart
vagrant ssh master1 -c '/vagrant/wait_ready.sh'

# Verify nodes ready
vagrant ssh master1 -c 'sudo kubectl get nodes'
```

### Issue 2: LoadBalancer IP Not Assigned

**Symptoms:**
```bash
vagrant ssh master1 -c 'sudo kubectl get svc'
# Shows <pending> in EXTERNAL-IP column
```

**Diagnosis:**
```bash
# Check kube-loxilb logs
vagrant ssh master1 -c 'sudo kubectl logs -n kube-system -l app=loxilb --tail=50'

# Check LoxiLB pod status
vagrant ssh master1 -c 'sudo kubectl get pods -n kube-system -l app=loxilb-app'

# Verify IP pool configuration
vagrant ssh master1 -c 'sudo kubectl describe deploy -n kube-system kube-loxilb'
```

**Resolution:**
```bash
# Restart kube-loxilb
vagrant ssh master1 -c 'sudo kubectl rollout restart deployment -n kube-system kube-loxilb'

# Check IP pool availability
vagrant ssh master1 -c 'sudo loxicmd get ippool'

# Manually assign IP if needed
vagrant ssh master1 << 'EOF'
kubectl annotate svc <service-name> \
  loxilb.io/staticIP=192.168.80.200
EOF
```

### Issue 3: API Server Unreachable

**Symptoms:**
```bash
vagrant ssh worker1 -c 'sudo kubectl get nodes'
# Error: connection refused or timeout
```

**Diagnosis:**
```bash
# Check VIP on masters
vagrant ssh master1 -c 'ip addr show lo | grep 192.168.80.80'

# Check LoxiLB load balancer config
vagrant ssh master1 -c 'sudo loxicmd get lb | grep 6443'

# Check API server status on each master
for i in {10..12}; do
  vagrant ssh master$((i-9)) -c "curl -k https://192.168.80.$i:6443/healthz"
done

# Check health probes
vagrant ssh master1 -c 'sudo loxicmd get endpoint -o wide'
```

**Resolution:**
```bash
# Verify lbconfig.txt is present
vagrant ssh master1 -c 'cat /etc/loxilb/lbconfig.txt'

# Restart LoxiLB on all masters
vagrant ssh master1 -c 'sudo kubectl delete pod -n kube-system -l app=loxilb-app'

# Wait for LoxiLB to recreate load balancer
sleep 30

# Verify API server access
vagrant ssh worker1 -c 'sudo kubectl get nodes'
```

### Issue 4: Service Traffic Not Reaching Pods

**Symptoms:**
```bash
vagrant ssh host -c 'curl http://192.168.80.200:57002'
# Timeout or connection refused
```

**Diagnosis:**
```bash
# Check service endpoints
vagrant ssh master1 -c 'sudo kubectl get endpoints tcp-lb-onearm'

# Check pod status
vagrant ssh master1 -c 'sudo kubectl get pods -l what=tcp-onearm-pod -o wide'

# Check LoxiLB rules
vagrant ssh master1 -c 'sudo loxicmd get lb -o wide | grep 192.168.80.200'

# Check IPVS rules
vagrant ssh master1 -c 'sudo ipvsadm -Ln | grep -A 5 192.168.80.200'

# Test pod directly
POD_IP=$(vagrant ssh master1 -c 'sudo kubectl get pod tcp-onearm-pod -o jsonpath="{.status.podIP}"')
vagrant ssh host -c "curl http://$POD_IP:80"
```

**Resolution:**
```bash
# Ensure pod is running
vagrant ssh master1 -c 'sudo kubectl get pods -l what=tcp-onearm-pod'

# Recreate service
vagrant ssh master1 << 'EOF'
kubectl delete svc tcp-lb-onearm
kubectl apply -f /vagrant/tcp-onearm.yml
EOF

# Verify service recreation
vagrant ssh master1 -c 'sudo kubectl get svc tcp-lb-onearm'

# Check from host
sleep 10
vagrant ssh host -c 'curl http://192.168.80.200:57002'
```

### Issue 5: High Connection Failures

**Symptoms:**
- Intermittent connection failures
- High latency
- Connection timeouts

**Diagnosis:**
```bash
# Check connection tracking
vagrant ssh master1 -c 'sudo loxicmd get conntrack | wc -l'

# Check IPVS connection stats
vagrant ssh master1 -c 'sudo ipvsadm -Ln --stats'

# Check system limits
vagrant ssh master1 -c 'sysctl net.netfilter.nf_conntrack_max'
vagrant ssh master1 -c 'cat /proc/sys/net/core/netdev_max_backlog'

# Monitor dropped packets
vagrant ssh master1 -c 'watch -n 1 "cat /proc/net/softnet_stat"'
```

**Resolution:**
```bash
# Increase connection tracking limits
vagrant ssh master1 << 'EOF'
sudo sysctl -w net.netfilter.nf_conntrack_max=524288
sudo sysctl -w net.core.netdev_max_backlog=10000
sudo sysctl -w net.ipv4.tcp_max_syn_backlog=8192
EOF

# Tune IPVS timeouts
vagrant ssh master1 << 'EOF'
sudo ipvsadm --set 900 120 300
EOF

# Apply to all masters
for master in master1 master2 master3; do
  vagrant ssh $master -c 'sudo sysctl -w net.netfilter.nf_conntrack_max=524288'
done
```

### Issue 6: Pod Network Connectivity Issues

**Symptoms:**
- Pods cannot communicate across nodes
- DNS resolution failures
- Calico pods in CrashLoopBackOff

**Diagnosis:**
```bash
# Check Calico pod status
vagrant ssh master1 -c 'sudo kubectl get pods -n calico-system -o wide'

# Check Calico node status
vagrant ssh master1 -c 'sudo kubectl get caliconodestatus -o wide'

# Verify VXLAN tunnels
vagrant ssh master1 -c 'ip -d link show type vxlan'

# Check BGP peering (if enabled)
vagrant ssh master1 -c 'sudo calicoctl node status'

# Test cross-node pod connectivity
vagrant ssh master1 << 'EOF'
kubectl run test-pod-1 --image=busybox --command -- sleep 3600
kubectl run test-pod-2 --image=busybox --command -- sleep 3600
sleep 10
POD2_IP=$(kubectl get pod test-pod-2 -o jsonpath='{.status.podIP}')
kubectl exec test-pod-1 -- ping -c 3 $POD2_IP
EOF
```

**Resolution:**
```bash
# Restart Calico components
vagrant ssh master1 << 'EOF'
kubectl delete pod -n calico-system -l k8s-app=calico-node
kubectl delete pod -n calico-system -l k8s-app=calico-kube-controllers
EOF

# Wait for Calico to stabilize
sleep 60

# Verify VXLAN port
vagrant ssh master1 -c 'sudo ss -ulnp | grep 8472'

# Reapply Calico configuration
vagrant ssh master1 -c 'sudo kubectl apply -f /vagrant/custom-resources.yaml'
```

## Performance Tuning

### Kernel Parameters

```bash
# Apply on all nodes for production
cat << 'EOF' | sudo tee /etc/sysctl.d/99-loxilb.conf
# Connection tracking
net.netfilter.nf_conntrack_max = 1048576
net.netfilter.nf_conntrack_tcp_timeout_established = 86400

# Network performance
net.core.netdev_max_backlog = 50000
net.core.somaxconn = 32768
net.ipv4.tcp_max_syn_backlog = 8192

# IPVS
net.ipv4.vs.conn_reuse_mode = 1
net.ipv4.vs.expire_nodest_conn = 1
net.ipv4.vs.expire_quiescent_template = 1

# eBPF
kernel.unprivileged_bpf_disabled = 1
net.core.bpf_jit_enable = 1
EOF

sudo sysctl -p /etc/sysctl.d/99-loxilb.conf
```

### LoxiLB Performance Options

```bash
# High-performance configuration
vagrant ssh master1 << 'EOF'
# Enable connection reuse
sudo sysctl -w net.ipv4.vs.conn_reuse_mode=1

# Increase worker threads
sudo loxicmd set config --worker-threads=4

# Enable hardware offload (if supported)
sudo ethtool -K eth1 gso on tso on gro on
EOF
```

## Monitoring and Observability

### Metrics Collection

```bash
# Deploy Prometheus to scrape LoxiLB metrics
vagrant ssh master1 << 'EOF'
kubectl create namespace monitoring

# Add LoxiLB metrics endpoint to Prometheus config
cat << 'PROM' | kubectl apply -f -
apiVersion: v1
kind: ConfigMap
metadata:
  name: prometheus-config
  namespace: monitoring
data:
  prometheus.yml: |
    global:
      scrape_interval: 15s
    scrape_configs:
    - job_name: 'loxilb'
      kubernetes_sd_configs:
      - role: pod
        namespaces:
          names:
          - kube-system
      relabel_configs:
      - source_labels: [__meta_kubernetes_pod_label_app]
        regex: loxilb-app
        action: keep
      - source_labels: [__address__]
        target_label: __address__
        regex: '([^:]+):.*'
        replacement: '${1}:11111'
PROM
EOF
```

### Logging Configuration

```bash
# Increase LoxiLB log verbosity
vagrant ssh master1 << 'EOF'
kubectl set env daemonset/loxilb-lb -n kube-system LOGLEVEL=DEBUG
EOF

# View LoxiLB logs
vagrant ssh master1 -c 'sudo kubectl logs -n kube-system -l app=loxilb-app -f'

# Aggregate logs with labels
vagrant ssh master1 -c 'sudo kubectl logs -n kube-system -l app=loxilb-app --prefix=true'
```

## Security Considerations

### Network Policies

Calico provides pod-level network segmentation:

```bash
vagrant ssh master1 << 'EOF'
# Isolate kube-system namespace
kubectl apply -f - << 'POLICY'
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: deny-from-other-namespaces
  namespace: kube-system
spec:
  podSelector: {}
  policyTypes:
  - Ingress
  ingress:
  - from:
    - podSelector: {}
POLICY

# Allow only necessary traffic to LoxiLB
kubectl apply -f - << 'POLICY'
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: allow-loxilb-api
  namespace: kube-system
spec:
  podSelector:
    matchLabels:
      app: loxilb-app
  policyTypes:
  - Ingress
  ingress:
  - from:
    - podSelector:
        matchLabels:
          app: loxilb
    ports:
    - protocol: TCP
      port: 11111
POLICY
EOF
```

### RBAC Configuration

The kube-loxilb ServiceAccount has minimal required permissions:

- `nodes`: Read access for node discovery
- `pods`: Read access for endpoint detection
- `services`: Read/write for LoadBalancer provisioning
- `endpoints`: Read access for service endpoints

### TLS for API Server

The shared VIP (192.168.80.80) is included in the API server certificate:

```bash
# Verify TLS certificate includes VIP
vagrant ssh master1 -c 'sudo openssl s_client -connect 192.168.80.80:6443 </dev/null 2>/dev/null | openssl x509 -noout -text | grep -A 2 "Subject Alternative Name"'

# Expected output includes:
# DNS:192.168.80.80, IP Address:192.168.80.80
```

## Cleanup

### Remove Test Services

```bash
vagrant ssh master1 << 'EOF'
kubectl delete -f /vagrant/tcp-onearm.yml
kubectl delete -f /vagrant/udp-onearm-ds.yml
kubectl delete -f /vagrant/sctp-onearm-ds.yml
kubectl delete -f /vagrant/iperf-onearm-ds-all.yml
EOF
```

### Destroy Infrastructure

```bash
# Stop all VMs
vagrant halt

# Destroy all VMs and remove configurations
./config.sh

# Or manually destroy
vagrant destroy -f

# Clean Vagrant global state
vagrant global-status --prune
```

## Architecture Comparison

### vs. Standard K3s with Kube-proxy

| Feature | Standard K3s | This Setup |
|---------|-------------|------------|
| Service Proxy | iptables/IPVS | LoxiLB (eBPF/IPVS) |
| LoadBalancer | None/MetalLB | LoxiLB In-Cluster |
| Performance | Moderate | High (eBPF acceleration) |
| HA Control Plane | Manual setup | Built-in (embedded etcd) |
| CNI | Flannel | Calico (more features) |
| Session Persistence | Limited | Full support |

### vs. Single Master Setup

| Aspect | Single Master | Multi-Master |
|--------|---------------|--------------|
| Availability | No HA | HA (tolerates 1 failure) |
| API Server | Single point of failure | Load balanced VIP |
| etcd | Single instance | Distributed (3 nodes) |
| Scalability | Limited | Better horizontal scaling |
| Production Ready | Testing only | Production capable |

## References

### Documentation
- [LoxiLB Documentation](https://docs.loxilb.io/)
- [K3s Documentation](https://docs.k3s.io/)
- [Calico Documentation](https://docs.tigera.io/calico/latest/)
- [IPVS Documentation](http://www.linuxvirtualserver.org/software/ipvs.html)

### Related Scenarios
- `k3s-calico`: Single master with Calico
- `k3s-flannel-cluster`: Multi-node with Flannel
- `k3s-multi-master`: Multi-master without service proxy

### Community
- [LoxiLB GitHub](https://github.com/loxilb-io/loxilb)
- [LoxiLB Slack](https://loxilb.slack.com/)

## Appendix

### Complete Network Architecture

```
Layer 3 - Application Services
├── TCP LoadBalancer (Port 57002) → Nginx Pods
├── UDP LoadBalancer (Port 55002) → UDP Server Pods
└── SCTP LoadBalancer (Port 55003) → SCTP Server Pods
    ↓
Layer 2 - Kubernetes Service Layer
├── kube-loxilb (Service Controller)
│   ├── Watches Services with type: LoadBalancer
│   ├── Assigns IPs from pool (192.168.80.200/32)
│   └── Programs LoxiLB instances
└── LoxiLB DaemonSet (Service Proxy + LoadBalancer)
    ├── Runs on all master nodes
    ├── IPVS-based service proxy
    ├── eBPF packet processing
    └── API server load balancing (VIP: 192.168.80.80)
    ↓
Layer 1 - Pod Network (Calico CNI)
├── VXLAN overlay (10.42.0.0/16)
├── BGP routing (optional)
├── Network policies
└── IP pool management
    ↓
Layer 0 - Physical/VM Network
├── External network: 192.168.80.0/24
└── Management network: 192.168.90.0/24
```

### Resource Requirements Summary

| Component | Memory | CPU | Disk | Count |
|-----------|--------|-----|------|-------|
| K3s Master | 2GB | 1 | 20GB | 3 |
| LoxiLB Pod | 512MB | 0.5 | - | 3 |
| Calico Node | 256MB | 0.5 | - | 5 |
| kube-loxilb | 50MB | 0.1 | - | 1 |
| Worker Node | 2GB | 1 | 20GB | 2 |
| **Total** | **~20GB** | **~11** | **100GB** | - |

### Key Configuration Files

| File | Purpose |
|------|---------|
| `Vagrantfile` | VM definitions and networking |
| `master1.sh` | First master bootstrap script |
| `master2.sh`, `master3.sh` | Additional master join scripts |
| `worker.sh` | Worker node join script |
| `loxilb.yml` | LoxiLB DaemonSet deployment |
| `kube-loxilb.yml` | Kubernetes integration controller |
| `custom-resources.yaml` | Calico CNI configuration |
| `lbconfig.txt` | Pre-configured API server LB |
| `EPconfig.txt` | Health probe definitions |

### Command Quick Reference

```bash
# Cluster Management
vagrant ssh master1 -c 'sudo kubectl get nodes'
vagrant ssh master1 -c 'sudo kubectl get pods -A'
vagrant ssh master1 -c 'sudo kubectl get svc -A'

# LoxiLB Management
vagrant ssh master1 -c 'sudo loxicmd get lb'
vagrant ssh master1 -c 'sudo loxicmd get conntrack'
vagrant ssh master1 -c 'sudo loxicmd get endpoint'

# IPVS Management
vagrant ssh master1 -c 'sudo ipvsadm -Ln'
vagrant ssh master1 -c 'sudo ipvsadm -Ln --stats'
vagrant ssh master1 -c 'sudo ipvsadm -Ln --rate'

# Network Debugging
vagrant ssh master1 -c 'ip addr'
vagrant ssh master1 -c 'ip route'
vagrant ssh master1 -c 'iptables -L -n -v'
vagrant ssh master1 -c 'conntrack -L'

# Calico Management
vagrant ssh master1 -c 'sudo kubectl get pods -n calico-system'
vagrant ssh master1 -c 'sudo calicoctl node status'
vagrant ssh master1 -c 'sudo calicoctl get workloadendpoint'
```
