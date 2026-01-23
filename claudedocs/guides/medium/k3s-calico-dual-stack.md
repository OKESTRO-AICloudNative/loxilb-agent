# K3s with Calico CNI - Dual-Stack (IPv4/IPv6) Integration Tutorial

## Overview

This tutorial demonstrates LoxiLB integration with K3s using Calico CNI in a **dual-stack networking environment** supporting both IPv4 and IPv6. The scenario showcases LoxiLB's capability to handle dual-stack load balancing, NAT64/NAT66 translation, and multi-protocol service exposure (TCP, UDP, SCTP) across both IP protocol families.

**Key Features:**
- **Dual-Stack Networking**: Full IPv4 and IPv6 support throughout the stack
- **Calico CNI**: Production-grade network plugin with dual-stack pod networking
- **Multi-Protocol Support**: TCP, UDP, and SCTP load balancing
- **NAT Translation**: NAT64 (IPv6 to IPv4) and NAT66 (IPv6 to IPv6) services
- **BGP Integration**: Dynamic route advertisement for both IPv4 and IPv6
- **External LoxiLB**: Out-of-cluster load balancer deployment pattern

## Architecture

### Network Topology

```
                    ┌──────────────────────────────────────────┐
                    │   Client (user)                          │
                    │   IPv4: 1.1.1.1/24                       │
                    │   IPv6: 3ffe::1/64                       │
                    └─────────────┬────────────────────────────┘
                                  │
                                  │ IPv4: 1.1.1.0/24
                                  │ IPv6: 3ffe::/64
                    ┌─────────────▼────────────────────────────┐
                    │   Router (r1)                            │
                    │   IPv4: 1.1.1.254/24, 11.11.11.254/24    │
                    │   IPv6: 3ffe::10/64, 4ffe::10/64         │
                    └─────────────┬────────────────────────────┘
                                  │
                                  │ IPv4: 11.11.11.0/24
                                  │ IPv6: 4ffe::/64
                    ┌─────────────▼────────────────────────────┐
                    │   LoxiLB (llb1) - External LB            │
                    │   IPv4: 11.11.11.1, 10.10.10.1           │
                    │   IPv6: 4ffe::1, 5ffe::1                 │
                    │   K3s Connect: 12.12.12.1, 8ffe::1       │
                    │   Services: 20.20.20.1, 2001::1          │
                    └─────────────┬────────────────────────────┘
                                  │
                                  │ IPv4: 10.10.10.0/24
                                  │ IPv6: 5ffe::/64
                    ┌─────────────▼────────────────────────────┐
                    │   Router (r2)                            │
                    │   IPv4: 10.10.10.254/24                  │
                    │   IPv6: 5ffe::10/64                      │
                    │   Endpoints: 31.31.31.254, 32.32.32.254  │
                    │   IPv6 EPs: 6ffa::10, 6ffb::10, 6ffc::10 │
                    └─────┬───────┬───────┬────────────────────┘
                          │       │       │
           ┌──────────────┘       │       └──────────────────┐
           │                      │                          │
           │ IPv4: 31.31.31.0/24  │ IPv4: 32.32.32.0/24     │ IPv4: 33.33.33.0/24
           │ IPv6: 6ffa::/64      │ IPv6: 6ffb::/64         │ IPv6: 6ffc::/64
    ┌──────▼──────┐        ┌──────▼──────┐         ┌────────▼────────┐
    │   ep1       │        │   ep2       │         │   ep3           │
    │ 31.31.31.1  │        │ 32.32.32.1  │         │ 33.33.33.1      │
    │ 6ffa::1     │        │ 6ffb::1     │         │ 6ffc::1         │
    └─────────────┘        └─────────────┘         └─────────────────┘

                    ┌──────────────────────────────────────────┐
                    │   K3s Cluster (Host)                     │
                    │   Node IP: 12.12.12.254, 8ffe::2         │
                    │   Cluster CIDR: 10.42.0.0/16, 4dde::/64  │
                    │   Service CIDR: 10.43.0.0/16, 5dde::/108 │
                    │   ┌──────────────────────────────────┐   │
                    │   │ Calico CNI Pods                  │   │
                    │   │ IPv4: 192.168.0.0/16 (VXLAN)     │   │
                    │   │ IPv6: 2002::/64                  │   │
                    │   └──────────────────────────────────┘   │
                    └──────────────────────────────────────────┘
```

### Component Details

**External Components (Docker Containers):**
- **user**: Test client with dual-stack connectivity
- **r1**: Router providing client-to-LB connectivity
- **llb1**: External LoxiLB instance (out-of-cluster)
- **r2**: Router connecting LB to backend endpoints
- **ep1, ep2, ep3**: Simulated backend endpoints (for fullnat testing)

**K3s Cluster:**
- **K3s Version**: v1.22.9+k3s1
- **CNI**: Calico v3.26.0 with dual-stack configuration
- **Pod Network**: IPv4 (192.168.0.0/16), IPv6 (2002::/64)
- **Service Network**: IPv4 (10.43.0.0/16), IPv6 (5dde::/108)
- **Cluster Network**: IPv4 (10.42.0.0/16), IPv6 (4dde::/64)

**Key Services:**
- **loxi-ccm**: Cloud controller manager for K3s
- **kube-loxilb**: K8s operator managing LoxiLB configuration
- **Bird BGP**: Route advertisement daemon (AS 64512)

## IP Address Allocation

### IPv4 Address Space

| Network Segment        | CIDR            | Purpose                           |
|-----------------------|-----------------|-----------------------------------|
| Client Network        | 1.1.1.0/24      | User-to-Router connectivity       |
| LB External Network   | 11.11.11.0/24   | Router-to-LoxiLB                  |
| K3s Node Network      | 12.12.12.0/24   | K3s-to-LoxiLB control plane       |
| LB Backend Network    | 10.10.10.0/24   | LoxiLB-to-Router                  |
| Endpoint Networks     | 31.31.31.0/24   | Backend endpoint ep1              |
|                       | 32.32.32.0/24   | Backend endpoint ep2              |
|                       | 33.33.33.0/24   | Backend endpoint ep3              |
| VIP Pool              | 20.20.20.1/32   | Static LB service VIP             |
| IPAM Pool (kube-loxilb)| 123.123.123.0/24 | Dynamic service allocation       |
| K3s Pod Network       | 192.168.0.0/16  | Calico pod CIDR (VXLAN)           |
| K3s Service Network   | 10.43.0.0/16    | Kubernetes service CIDR           |
| K3s Cluster Network   | 10.42.0.0/16    | K3s internal cluster network      |

### IPv6 Address Space

| Network Segment        | CIDR            | Purpose                           |
|-----------------------|-----------------|-----------------------------------|
| Client Network        | 3ffe::/64       | User-to-Router connectivity       |
| LB External Network   | 4ffe::/64       | Router-to-LoxiLB                  |
| K3s Node Network      | 8ffe::/96       | K3s-to-LoxiLB control plane       |
| LB Backend Network    | 5ffe::/64       | LoxiLB-to-Router                  |
| Endpoint Networks     | 6ffa::/64       | Backend endpoint ep1              |
|                       | 6ffb::/64       | Backend endpoint ep2              |
|                       | 6ffc::/64       | Backend endpoint ep3              |
| VIP Pool              | 2001::1/128     | Static LB service VIP             |
| IPAM Pool (kube-loxilb)| 2001::1/128    | Dynamic IPv6 service allocation   |
| K3s Pod Network       | 2002::/64       | Calico IPv6 pod CIDR              |
| K3s Service Network   | 5dde::/108      | Kubernetes IPv6 service CIDR      |
| K3s Cluster Network   | 4dde::/64       | K3s IPv6 internal cluster network |

### Service Endpoints

**IPv4 Endpoints:**
- ep1: `31.31.31.1:8080`
- ep2: `32.32.32.1:8080`
- ep3: `33.33.33.1:8080`

**IPv6 Endpoints:**
- ep1: `6ffa::1:8080`
- ep2: `6ffb::1:8080`
- ep3: `6ffc::1:8080`

## Prerequisites

### System Requirements
- **Host OS**: Ubuntu 20.04/22.04/24.04 or compatible Linux distribution
- **Kernel**: Linux 5.4+ with eBPF and IPv6 support
- **Memory**: 8GB+ RAM recommended
- **CPU**: 4+ cores recommended
- **Disk**: 20GB+ free space

### Required Software
```bash
# Docker for container-based components
curl -fsSL https://get.docker.com -o get-docker.sh
sudo sh get-docker.sh

# Enable IPv6 in Docker daemon
sudo tee /etc/docker/daemon.json <<EOF
{
  "ipv6": true,
  "fixed-cidr-v6": "2001:db8:1::/64"
}
EOF
sudo systemctl restart docker

# Bird2 for BGP routing
sudo apt-get update
sudo apt-get install -y bird2

# Kubectl for K3s interaction
curl -LO "https://dl.k8s.io/release/$(curl -L -s https://dl.k8s.io/release/stable.txt)/bin/linux/amd64/kubectl"
sudo install -o root -g root -m 0755 kubectl /usr/local/bin/kubectl
```

### Enable IPv6 on Host
```bash
# Enable IPv6 forwarding
sudo sysctl -w net.ipv6.conf.all.disable_ipv6=0
sudo sysctl -w net.ipv6.conf.default.disable_ipv6=0
sudo sysctl -w net.ipv6.conf.all.forwarding=1

# Make persistent
sudo tee -a /etc/sysctl.conf <<EOF
net.ipv6.conf.all.disable_ipv6=0
net.ipv6.conf.default.disable_ipv6=0
net.ipv6.conf.all.forwarding=1
EOF
```

## Setup Instructions

### Step 1: Clone Repository and Navigate
```bash
cd /path/to/loxilb-enterprise
cd cicd/k3s-calico-dual-stack
```

### Step 2: Deploy Infrastructure
```bash
# Deploy all components (containers, K3s, networking)
sudo ./config.sh

# This script performs:
# 1. Creates Docker containers (llb1, ep1-3, r1-2, user)
# 2. Configures dual-stack networking (IPv4 + IPv6)
# 3. Installs K3s with dual-stack support
# 4. Deploys Calico CNI with dual-stack configuration
# 5. Installs loxi-ccm and kube-loxilb
# 6. Configures Bird BGP for route advertisement
# 7. Deploys test services (nginx, UDP, SCTP)
```

**Deployment Timeline:**
- Container creation: ~30 seconds
- K3s installation: ~2 minutes
- Calico deployment: ~3 minutes
- Service stabilization: ~1 minute
- **Total**: ~6-7 minutes

### Step 3: Verify Deployment

**Check Docker Containers:**
```bash
docker ps --format "table {{.Names}}\t{{.Status}}\t{{.Ports}}"

# Expected output:
# llb1     Up X minutes
# ep1      Up X minutes
# ep2      Up X minutes
# ep3      Up X minutes
# r1       Up X minutes
# r2       Up X minutes
# user     Up X minutes
```

**Check K3s Cluster:**
```bash
sudo kubectl get nodes -o wide

# Expected output:
# NAME        STATUS   ROLES                  AGE   VERSION         INTERNAL-IP      EXTERNAL-IP   OS-IMAGE
# <hostname>  Ready    control-plane,master   Xm    v1.22.9+k3s1    12.12.12.254     <none>        Ubuntu 22.04
```

**Check Calico Pods:**
```bash
sudo kubectl get pods -n calico-system

# Expected output:
# NAME                                       READY   STATUS    RESTARTS   AGE
# calico-kube-controllers-xxxxxxxxxx-xxxxx   1/1     Running   0          Xm
# calico-node-xxxxx                          1/1     Running   0          Xm
# calico-typha-xxxxxxxxxx-xxxxx              1/1     Running   0          Xm
```

**Check kube-loxilb:**
```bash
sudo kubectl get pods -n kube-system | grep kube-loxilb

# Expected output:
# kube-loxilb-xxxxxxxxxx-xxxxx   1/1     Running   0          Xm
```

**Check LoadBalancer Services:**
```bash
sudo kubectl get svc

# Expected output showing external IPs allocated:
# NAME              TYPE           CLUSTER-IP      EXTERNAL-IP       PORT(S)
# nginx-lb          LoadBalancer   10.43.x.x       123.123.123.x     80:xxxxx/TCP
# nginx-lb1         LoadBalancer   10.43.x.x       123.123.123.x     55002:xxxxx/TCP
# nginx-lb1-ipv6    LoadBalancer   5dde::x         2001::1           55002:xxxxx/TCP
# udp-lb1           LoadBalancer   10.43.x.x       123.123.123.x     55003:xxxxx/UDP
# sctp-lb1          LoadBalancer   10.43.x.x       123.123.123.x     55004:xxxxx/SCTP
```

### Step 4: Verify Dual-Stack Configuration

**Check IPv4 and IPv6 Addresses:**
```bash
# K3s node dual-stack addresses
ip addr show esysllb1
# Should show: 12.12.12.254/24 and 8ffe::2/96

# LoxiLB dual-stack addresses
docker exec llb1 ip addr show ellb1sys
# Should show: 12.12.12.1/24 and 8ffe::1/96
```

**Check Routing Tables:**
```bash
# IPv4 routes
ip route | grep -E "12.12.12|123.123.123"

# IPv6 routes
ip -6 route | grep -E "8ffe|2001"
```

**Check BGP Sessions:**
```bash
sudo birdc show protocols

# Expected output:
# llb1   BGP      ---        up     HH:MM:SS.SSS  Established
```

### Step 5: Run Validation Tests
```bash
sudo ./validation.sh

# Expected output:
# calico-k3s-dual-cluster (ccm) [OK]
# calico-k3s-dual-cluster (kube-loxilb) tcp [OK]
# calico-k3s-dual-cluster (kube-loxillb) udp [OK]
# calico-k3s-dual-cluster (kube-loxillb) sctp [OK]
```

## Configuration Details

### K3s Dual-Stack Configuration

**K3s Server Arguments:**
```bash
--disable traefik                    # Disable built-in ingress
--disable servicelb                  # Disable built-in load balancer
--disable-cloud-controller           # Use external CCM (loxi-ccm)
--kubelet-arg cloud-provider=external
--flannel-backend=none               # Disable Flannel, use Calico
--disable-network-policy             # Calico provides network policy
--cluster-cidr=10.42.0.0/16,4dde::/64      # Dual-stack pod CIDR
--service-cidr=10.43.0.0/16,5dde::/108     # Dual-stack service CIDR
--node-ip=12.12.12.254,8ffe::2             # Dual-stack node IP
```

### Calico Dual-Stack Configuration

**Custom Resources (custom-resources.yaml):**
```yaml
apiVersion: operator.tigera.io/v1
kind: Installation
metadata:
  name: default
spec:
  calicoNetwork:
    ipPools:
    # IPv4 pool with VXLAN encapsulation
    - blockSize: 26
      cidr: 192.168.0.0/16
      encapsulation: VXLANCrossSubnet
      natOutgoing: Enabled
      nodeSelector: all()
    # IPv6 pool without encapsulation
    - blockSize: 122
      cidr: 2002::0/64
      encapsulation: None
      natOutgoing: Enabled
      nodeSelector: all()
```

**Key Configuration Points:**
- **IPv4 Pool**: 192.168.0.0/16 with /26 blocks per node, VXLAN encapsulation
- **IPv6 Pool**: 2002::/64 with /122 blocks per node, no encapsulation
- **NAT Outgoing**: Enabled for both pools (SNAT for external traffic)
- **Node Selector**: All nodes participate in both pools

### kube-loxilb Configuration

**Deployment Arguments:**
```yaml
args:
  - --loxiURL=http://12.12.12.1:11111    # LoxiLB API endpoint
  - --cidrPools=defaultPool=123.123.123.1/24   # IPv4 IPAM pool
  - --cidr6Pools=defaultPool==2001::1/128      # IPv6 IPAM pool
```

**IP Address Management:**
- **IPv4 Pool**: 123.123.123.0/24 for LoadBalancer service allocation
- **IPv6 Pool**: 2001::1/128 for IPv6 LoadBalancer services
- **Pool Assignment**: Services automatically get IPs from appropriate pool
- **Family Selection**: Determined by service `ipFamilies` field

### BGP Configuration (Bird)

**BGP Session to LoxiLB:**
```
protocol bgp llb1 {
  local as 64512;                    # Local ASN
  neighbor 12.12.12.1 as 64512;      # LoxiLB peer (iBGP)

  ipv4 {
    import all;                      # Accept all IPv4 routes
    export all;                      # Advertise all IPv4 routes
  };
}
```

**Route Advertisement:**
- LoxiLB advertises service VIPs (123.123.123.x/32, 2001::1/128)
- K3s node advertises reachability to client networks
- iBGP session ensures symmetric routing

## Service Definitions

### 1. CCM-Managed Service (nginx-lb)

**Service Manifest:**
```yaml
apiVersion: v1
kind: Service
metadata:
  name: nginx-lb
spec:
  selector:
    app.kubernetes.io/name: proxy
  ports:
    - protocol: TCP
      port: 80
  type: LoadBalancer
```

**Characteristics:**
- **Management**: Loxi-CCM (Cloud Controller Manager)
- **IP Assignment**: Automatic from IPAM pool (123.123.123.x)
- **Endpoint Discovery**: K8s service endpoints
- **Load Balancing**: Round-robin across pod endpoints
- **Traffic Policy**: Default (cluster-wide load balancing)

**Access:**
```bash
EXTERNAL_IP=$(sudo kubectl get svc nginx-lb -o jsonpath='{.status.loadBalancer.ingress[0].ip}')
curl http://$EXTERNAL_IP:80
```

### 2. kube-loxilb Managed TCP Service (nginx-lb1)

**Service Manifest:**
```yaml
apiVersion: v1
kind: Service
metadata:
  name: nginx-lb1
spec:
  externalTrafficPolicy: Local
  loadBalancerClass: loxilb.io/loxilb
  selector:
    what: nginx-test
  ports:
    - port: 55002
      targetPort: 80
  type: LoadBalancer
```

**Characteristics:**
- **Management**: kube-loxilb operator
- **LoadBalancer Class**: `loxilb.io/loxilb` (explicit selection)
- **Traffic Policy**: `Local` (preserves source IP, node-local endpoints)
- **IP Assignment**: From IPv4 IPAM pool
- **Port Mapping**: 55002 (external) → 80 (pod)

**Access:**
```bash
EXTERNAL_IP=$(sudo kubectl get svc nginx-lb1 -o jsonpath='{.status.loadBalancer.ingress[0].ip}')
curl http://$EXTERNAL_IP:55002
```

### 3. IPv6-Only Service (nginx-lb1-ipv6)

**Service Manifest:**
```yaml
apiVersion: v1
kind: Service
metadata:
  name: nginx-lb1-ipv6
  annotations:
    loxilb.io/liveness: "no"
    loxilb.io/lbmode: "default"
    loxilb.io/ipam: "ipv6"
spec:
  externalTrafficPolicy: Local
  loadBalancerClass: loxilb.io/loxilb
  selector:
    what: nginx-test-ipv6
  ports:
    - port: 55002
      targetPort: 80
  type: LoadBalancer
  ipFamilies:
    - IPv6
```

**Characteristics:**
- **IP Family**: IPv6-only (ipFamilies: [IPv6])
- **IPAM Mode**: IPv6 pool (loxilb.io/ipam: "ipv6")
- **Assignment**: 2001::1 (from IPv6 IPAM pool)
- **Liveness Probes**: Disabled (loxilb.io/liveness: "no")
- **LB Mode**: Default (DSR-like mode)

**Access:**
```bash
# From IPv6-enabled client
curl -g http://[2001::1]:55002
```

### 4. UDP Service (udp-lb1)

**Service Manifest:**
```yaml
apiVersion: v1
kind: Service
metadata:
  name: udp-lb1
  annotations:
    loxilb.io/liveness: "yes"
    loxilb.io/lbmode: "default"
spec:
  loadBalancerClass: loxilb.io/loxilb
  externalTrafficPolicy: Local
  selector:
    what: udp-test
  ports:
    - port: 55003
      protocol: UDP
      targetPort: 33333
  type: LoadBalancer
```

**Characteristics:**
- **Protocol**: UDP
- **Liveness Probes**: Enabled (loxilb.io/liveness: "yes")
- **Pod**: loxilbio/udp-echo (UDP echo server)
- **Port Mapping**: 55003 (external) → 33333 (pod)

**Testing:**
```bash
# From test client
docker exec user /path/to/udp_client <EXTERNAL_IP> 55003
```

### 5. SCTP Service (sctp-lb1)

**Service Manifest:**
```yaml
apiVersion: v1
kind: Service
metadata:
  name: sctp-lb1
  annotations:
    loxilb.io/liveness: "yes"
    loxilb.io/lbmode: "default"
spec:
  loadBalancerClass: loxilb.io/loxilb
  externalTrafficPolicy: Local
  selector:
    what: sctp-test
  ports:
    - port: 55004
      protocol: SCTP
      targetPort: 9999
  type: LoadBalancer
```

**Characteristics:**
- **Protocol**: SCTP (Stream Control Transmission Protocol)
- **Pod**: alpine/socat with SCTP server
- **Port Mapping**: 55004 (external) → 9999 (pod)
- **Use Case**: Telco/5G signaling protocols

**Testing:**
```bash
# From test client with SCTP support
docker exec user /path/to/sctp_client 1.1.1.1 41291 <EXTERNAL_IP> 55004
```

## Dual-Stack Features

### NAT64 Service (IPv6 to IPv4 Translation)

**Static Configuration (in config.sh):**
```bash
docker exec llb1 loxicmd create lb 2001::1 --tcp=1064:8080 \
  --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1
```

**Functionality:**
- **VIP**: 2001::1:1064 (IPv6)
- **Backends**: 31.31.31.1, 32.32.32.1, 33.33.33.1 (IPv4)
- **Translation**: NAT64 performed by LoxiLB
- **Use Case**: IPv6 clients accessing IPv4 services

**Testing:**
```bash
# From IPv6 client
docker exec user curl -g http://[2001::1]:1064
```

### NAT66 Service (IPv6 to IPv6)

**Static Configuration:**
```bash
docker exec llb1 loxicmd create lb 2001::1 --tcp=1066:8080 \
  --endpoints=6ffa::1:1,6ffb::1:1,6ffc::1:1
```

**Functionality:**
- **VIP**: 2001::1:1066 (IPv6)
- **Backends**: 6ffa::1, 6ffb::1, 6ffc::1 (IPv6)
- **Translation**: NAT66 (IPv6-to-IPv6)
- **Use Case**: Pure IPv6 environments

**Testing:**
```bash
# From IPv6 client
docker exec user curl -g http://[2001::1]:1066
```

### Dual-Stack Service Access Patterns

**Pattern 1: IPv4 Client → IPv4 Service**
```
Client (1.1.1.1) → VIP (123.123.123.x) → Pod (192.168.x.x)
```

**Pattern 2: IPv6 Client → IPv6 Service**
```
Client (3ffe::1) → VIP (2001::1) → Pod (2002::x)
```

**Pattern 3: IPv6 Client → IPv4 Service (NAT64)**
```
Client (3ffe::1) → VIP (2001::1) → [NAT64] → Pod (192.168.x.x)
```

**Pattern 4: IPv4 Client → IPv6 Service (NAT46)**
```
Client (1.1.1.1) → VIP (123.123.123.x) → [NAT46] → Pod (2002::x)
```

## Test Scenarios

### Scenario 1: Dual-Stack TCP Load Balancing

**Objective:** Validate TCP load balancing across both IPv4 and IPv6

**Test Steps:**

1. **Deploy Dual-Stack Service:**
```bash
cat <<EOF | sudo kubectl apply -f -
apiVersion: v1
kind: Service
metadata:
  name: test-dual-tcp
  annotations:
    loxilb.io/lbmode: "default"
spec:
  loadBalancerClass: loxilb.io/loxilb
  ipFamilies:
    - IPv4
    - IPv6
  ipFamilyPolicy: PreferDualStack
  selector:
    app: test-dual
  ports:
    - port: 8080
      targetPort: 80
  type: LoadBalancer
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: test-dual
spec:
  replicas: 3
  selector:
    matchLabels:
      app: test-dual
  template:
    metadata:
      labels:
        app: test-dual
    spec:
      containers:
      - name: nginx
        image: nginx:stable
        ports:
        - containerPort: 80
EOF
```

2. **Wait for External IP Assignment:**
```bash
sudo kubectl get svc test-dual-tcp --watch
# Wait until EXTERNAL-IP shows both IPv4 and IPv6 addresses
```

3. **Test IPv4 Connectivity:**
```bash
IPV4_VIP=$(sudo kubectl get svc test-dual-tcp -o jsonpath='{.status.loadBalancer.ingress[0].ip}')

# From client container
docker exec user curl -s http://$IPV4_VIP:8080 | grep "Welcome to nginx"

# Multiple requests to verify load balancing
for i in {1..10}; do
  docker exec user curl -s http://$IPV4_VIP:8080 -o /dev/null -w "Request $i: %{http_code}\n"
done
```

4. **Test IPv6 Connectivity:**
```bash
IPV6_VIP=$(sudo kubectl get svc test-dual-tcp -o jsonpath='{.status.loadBalancer.ingress[1].ip}')

# From IPv6-enabled client
docker exec user curl -g -s http://[$IPV6_VIP]:8080 | grep "Welcome to nginx"

# Multiple requests to verify load balancing
for i in {1..10}; do
  docker exec user curl -g -s http://[$IPV6_VIP]:8080 -o /dev/null -w "Request $i: %{http_code}\n"
done
```

5. **Verify Load Distribution:**
```bash
# Check LoxiLB statistics
docker exec llb1 loxicmd get lb -o wide

# Expected output showing connection distribution across backends
```

**Expected Results:**
- ✅ Service receives both IPv4 and IPv6 external IPs
- ✅ HTTP requests succeed on both IP families
- ✅ Load is distributed across all 3 pod replicas
- ✅ Response time < 100ms for both protocols
- ✅ No connection failures across 10 requests

**Troubleshooting:**
```bash
# Check pod status
sudo kubectl get pods -l app=test-dual -o wide

# Check service endpoints
sudo kubectl get endpoints test-dual-tcp

# Check LoxiLB configuration
docker exec llb1 loxicmd get lb
docker exec llb1 loxicmd get ep

# Check routing
docker exec llb1 ip route
docker exec llb1 ip -6 route
```

### Scenario 2: NAT64 Translation Service

**Objective:** Validate IPv6 clients accessing IPv4-only backends

**Test Steps:**

1. **Verify NAT64 Service (Pre-configured):**
```bash
docker exec llb1 loxicmd get lb | grep 2001::1
# Should show: 2001::1 tcp 1064 endpoints: 31.31.31.1:8080, ...
```

2. **Test from IPv6-only Client:**
```bash
# Access IPv4 backends via IPv6 VIP
docker exec user curl -g -s http://[2001::1]:1064 | grep "Response from"

# Verify translation is working
docker exec user curl -g -v http://[2001::1]:1064 2>&1 | grep "Connected to"
```

3. **Monitor NAT64 Statistics:**
```bash
# Check connection tracking
docker exec llb1 loxicmd get ct | grep 2001::1

# Verify backend health
docker exec llb1 loxicmd get ep -o wide
```

4. **Test Load Distribution:**
```bash
# Multiple requests to different IPv4 backends
for i in {1..30}; do
  docker exec user curl -g -s http://[2001::1]:1064 -w " - Request $i\n"
  sleep 0.5
done
```

5. **Verify Endpoint Health:**
```bash
# Check IPv4 endpoint reachability
for ep in 31.31.31.1 32.32.32.1 33.33.33.1; do
  docker exec llb1 ping -c 3 $ep
done
```

**Expected Results:**
- ✅ IPv6 client successfully connects to IPv4 backends
- ✅ NAT64 translation transparent to client
- ✅ Load distributed evenly across 3 IPv4 endpoints
- ✅ Connection tracking shows IPv6→IPv4 mappings
- ✅ No packet loss or translation errors

**Troubleshooting:**
```bash
# Check NAT64 configuration
docker exec llb1 loxicmd get lb -o wide | grep 1064

# Verify IPv6 routing
docker exec user ip -6 route get 2001::1

# Check endpoint health
docker exec llb1 loxicmd get ep

# Packet capture on LoxiLB
docker exec llb1 tcpdump -i any -n "host 2001::1" -c 20
```

### Scenario 3: Multi-Protocol Dual-Stack Services

**Objective:** Validate TCP, UDP, and SCTP services across dual-stack

**Test Steps:**

1. **Verify All Services Running:**
```bash
sudo kubectl get svc -o wide

# Expected services:
# - nginx-lb1 (TCP/IPv4)
# - nginx-lb1-ipv6 (TCP/IPv6)
# - udp-lb1 (UDP/IPv4)
# - sctp-lb1 (SCTP/IPv4)
```

2. **Test TCP Service (IPv4):**
```bash
TCP_VIP=$(sudo kubectl get svc nginx-lb1 -o jsonpath='{.status.loadBalancer.ingress[0].ip}')

# HTTP request
docker exec user curl -s http://$TCP_VIP:55002 | grep "Welcome to nginx"

# Connection test
docker exec user timeout 5 bash -c "echo 'TEST' | nc $TCP_VIP 55002"
```

3. **Test TCP Service (IPv6):**
```bash
# HTTP request over IPv6
docker exec user curl -g -s http://[2001::1]:55002 | grep "Welcome to nginx"

# Multiple concurrent connections
for i in {1..5}; do
  docker exec user curl -g -s http://[2001::1]:55002 &
done
wait
```

4. **Test UDP Service:**
```bash
UDP_VIP=$(sudo kubectl get svc udp-lb1 -o jsonpath='{.status.loadBalancer.ingress[0].ip}')

# UDP echo test
docker exec user timeout 10 /root/udp_client $UDP_VIP 55003

# Expected: Echo response from UDP server
```

5. **Test SCTP Service:**
```bash
SCTP_VIP=$(sudo kubectl get svc sctp-lb1 -o jsonpath='{.status.loadBalancer.ingress[0].ip}')

# SCTP connection test
docker exec user timeout 10 /root/sctp_client 1.1.1.1 41291 $SCTP_VIP 55004

# Expected: "server1" response
```

6. **Concurrent Multi-Protocol Test:**
```bash
# Run all protocols simultaneously
(docker exec user curl -s http://$TCP_VIP:55002 > /tmp/tcp_result.txt &)
(docker exec user curl -g -s http://[2001::1]:55002 > /tmp/tcp6_result.txt &)
(docker exec user timeout 10 /root/udp_client $UDP_VIP 55003 > /tmp/udp_result.txt &)
(docker exec user timeout 10 /root/sctp_client 1.1.1.1 41291 $SCTP_VIP 55004 > /tmp/sctp_result.txt &)

wait

# Verify all succeeded
grep -q "Welcome" /tmp/tcp_result.txt && echo "TCP IPv4: ✓"
grep -q "Welcome" /tmp/tcp6_result.txt && echo "TCP IPv6: ✓"
grep -q "Client" /tmp/udp_result.txt && echo "UDP: ✓"
grep -q "server1" /tmp/sctp_result.txt && echo "SCTP: ✓"
```

7. **Verify LoxiLB Statistics:**
```bash
# Check all service statistics
docker exec llb1 loxicmd get lb -o wide

# Check connection tracking per protocol
docker exec llb1 loxicmd get ct | grep -E "(TCP|UDP|SCTP)"
```

**Expected Results:**
- ✅ All 4 protocol/IP family combinations work simultaneously
- ✅ TCP IPv4 and IPv6 both responsive
- ✅ UDP echo returns client message
- ✅ SCTP connection established and receives "server1"
- ✅ No protocol interference or resource contention
- ✅ LoxiLB connection tracking shows all active sessions

**Performance Benchmarks:**
- TCP Connection Time: < 50ms
- UDP Round-Trip Time: < 100ms
- SCTP Association Time: < 200ms
- Concurrent Connection Capacity: 1000+ connections/sec

**Troubleshooting:**
```bash
# TCP issues
sudo kubectl logs -l what=nginx-test
sudo kubectl logs -l what=nginx-test-ipv6

# UDP issues
sudo kubectl logs -l what=udp-test

# SCTP issues
sudo kubectl logs -l what=sctp-test

# LoxiLB protocol support
docker exec llb1 loxicmd get lb | grep -E "tcp|udp|sctp"

# Check endpoint health per protocol
docker exec llb1 loxicmd get ep -o wide
```

## Troubleshooting Guide

### Common Issues

#### 1. Services Not Getting External IP

**Symptoms:**
```bash
sudo kubectl get svc
# nginx-lb   LoadBalancer   10.43.x.x   <pending>   80:xxxxx/TCP
```

**Diagnosis:**
```bash
# Check kube-loxilb pod status
sudo kubectl get pods -n kube-system | grep kube-loxilb

# Check kube-loxilb logs
sudo kubectl logs -n kube-system -l app=loxilb --tail=50

# Check LoxiLB API connectivity
docker exec llb1 curl -s http://12.12.12.1:11111/netlox/v1/config/loadbalancer/all
```

**Solutions:**
```bash
# Restart kube-loxilb
sudo kubectl rollout restart -n kube-system deployment/kube-loxilb

# Verify LoxiLB is running
docker ps | grep llb1

# Check IPAM pool configuration
sudo kubectl get deployment -n kube-system kube-loxilb -o yaml | grep cidrPools

# Verify network connectivity
ping 12.12.12.1
```

#### 2. IPv6 Services Not Accessible

**Symptoms:**
```bash
docker exec user curl -g http://[2001::1]:55002
# curl: (7) Failed to connect to 2001::1 port 55002: No route to host
```

**Diagnosis:**
```bash
# Check IPv6 is enabled
docker exec user sysctl net.ipv6.conf.all.disable_ipv6
# Should be: 0

# Check IPv6 routing
docker exec user ip -6 route
# Should show route to 2001::1

# Verify LoxiLB IPv6 interface
docker exec llb1 ip -6 addr show
# Should show 8ffe::1, 4ffe::1, 5ffe::1
```

**Solutions:**
```bash
# Enable IPv6 in client
docker exec user sysctl -w net.ipv6.conf.all.disable_ipv6=0

# Add IPv6 route on host
sudo ip -6 route add 2001::1/128 via 8ffe::1

# Restart LoxiLB container
docker restart llb1
sleep 10
```

#### 3. BGP Routes Not Advertised

**Symptoms:**
```bash
sudo birdc show route
# Empty or missing expected routes
```

**Diagnosis:**
```bash
# Check Bird status
sudo birdc show status

# Check BGP protocols
sudo birdc show protocols all llb1

# Check BGP session state
sudo birdc show protocols | grep llb1
# Should show: llb1   BGP   ---   up
```

**Solutions:**
```bash
# Restart Bird daemon
sudo systemctl restart bird

# Check Bird configuration
sudo cat /etc/bird/bird.conf | grep -A 10 "protocol bgp llb1"

# Verify BGP peer reachability
ping 12.12.12.1

# Check LoxiLB BGP status
docker exec llb1 loxicmd get bgp
```

#### 4. Pod Network Connectivity Issues

**Symptoms:**
```bash
sudo kubectl get pods
# Pods stuck in ContainerCreating or CrashLoopBackOff
```

**Diagnosis:**
```bash
# Check Calico node status
sudo kubectl get pods -n calico-system

# Check CNI configuration
sudo kubectl describe pod <pod-name> | grep -A 10 Events

# Verify IP pool allocation
sudo kubectl get ippools -o wide
```

**Solutions:**
```bash
# Restart Calico pods
sudo kubectl rollout restart -n calico-system daemonset/calico-node

# Re-apply Calico custom resources
sudo kubectl apply -f custom-resources.yaml

# Check Calico logs
sudo kubectl logs -n calico-system -l k8s-app=calico-node --tail=100
```

#### 5. NAT64/NAT66 Translation Failures

**Symptoms:**
```bash
docker exec user curl -g http://[2001::1]:1064
# curl: (28) Connection timed out
```

**Diagnosis:**
```bash
# Check NAT64 rule exists
docker exec llb1 loxicmd get lb | grep "2001::1.*1064"

# Check endpoint health
docker exec llb1 loxicmd get ep

# Verify IPv4 endpoint reachability
docker exec llb1 ping -c 3 31.31.31.1
```

**Solutions:**
```bash
# Re-create NAT64 service
docker exec llb1 loxicmd delete lb 2001::1 --tcp=1064:8080
docker exec llb1 loxicmd create lb 2001::1 --tcp=1064:8080 \
  --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1

# Check connection tracking
docker exec llb1 loxicmd get ct

# Restart LoxiLB
docker restart llb1
```

### Diagnostic Commands

**System-Wide Diagnostics:**
```bash
# Full system status check
./validation.sh --debug

# Docker container status
docker ps -a --format "table {{.Names}}\t{{.Status}}\t{{.Networks}}"

# K3s cluster health
sudo kubectl get nodes -o wide
sudo kubectl get pods --all-namespaces -o wide
sudo kubectl get svc --all-namespaces -o wide

# Network connectivity matrix
for host in user r1 llb1 r2 ep1 ep2 ep3; do
  echo "=== $host ==="
  docker exec $host ip addr show | grep -E "inet |inet6 "
  docker exec $host ip route
  docker exec $host ip -6 route
done
```

**LoxiLB-Specific Diagnostics:**
```bash
# LoxiLB configuration dump
docker exec llb1 loxicmd get lb -o wide
docker exec llb1 loxicmd get ep -o wide
docker exec llb1 loxicmd get ct
docker exec llb1 loxicmd get bgp

# LoxiLB interface status
docker exec llb1 ip link show
docker exec llb1 ip addr show

# LoxiLB routing tables
docker exec llb1 ip route show table all
docker exec llb1 ip -6 route show table all

# eBPF program status
docker exec llb1 bpftool prog show
docker exec llb1 bpftool map dump name lb_map
```

**Network Troubleshooting:**
```bash
# Packet capture on LoxiLB
docker exec llb1 tcpdump -i any -n "port 55002" -c 20

# Trace route to service VIP
docker exec user traceroute -n <EXTERNAL_IP>
docker exec user traceroute -6 -n 2001::1

# MTU path discovery
docker exec user ping -M do -s 1400 <EXTERNAL_IP>

# Connection testing
docker exec user nc -zv <EXTERNAL_IP> 55002
docker exec user nc -6 -zv 2001::1 55002
```

### Log Collection

**Collect All Relevant Logs:**
```bash
#!/bin/bash
LOGDIR="/tmp/loxilb-dual-stack-logs-$(date +%Y%m%d-%H%M%S)"
mkdir -p $LOGDIR

# K3s and Kubernetes logs
sudo kubectl get all --all-namespaces -o wide > $LOGDIR/k8s-resources.txt
sudo kubectl describe nodes > $LOGDIR/k8s-nodes.txt
sudo kubectl logs -n kube-system -l app=loxilb --tail=500 > $LOGDIR/kube-loxilb.log
sudo kubectl logs -n calico-system -l k8s-app=calico-node --tail=500 > $LOGDIR/calico.log

# LoxiLB logs and configuration
docker logs llb1 > $LOGDIR/loxilb-container.log 2>&1
docker exec llb1 loxicmd get lb -o wide > $LOGDIR/loxilb-lb.txt
docker exec llb1 loxicmd get ep -o wide > $LOGDIR/loxilb-ep.txt
docker exec llb1 loxicmd get ct > $LOGDIR/loxilb-ct.txt

# Network configuration
ip addr > $LOGDIR/host-ip-addr.txt
ip route > $LOGDIR/host-ip-route.txt
ip -6 route > $LOGDIR/host-ip6-route.txt
sudo birdc show route all > $LOGDIR/bird-routes.txt
sudo birdc show protocols all > $LOGDIR/bird-protocols.txt

# Container network details
for host in user r1 llb1 r2 ep1 ep2 ep3; do
  docker exec $host ip addr > $LOGDIR/${host}-ip-addr.txt
  docker exec $host ip route > $LOGDIR/${host}-ip-route.txt
  docker exec $host ip -6 route > $LOGDIR/${host}-ip6-route.txt
done

echo "Logs collected in: $LOGDIR"
tar czf ${LOGDIR}.tar.gz $LOGDIR
echo "Archive created: ${LOGDIR}.tar.gz"
```

## Cleanup

### Remove Services
```bash
# Delete K8s services
sudo kubectl delete -f nginx-svc-lb1-ipv6.yml
sudo kubectl delete -f sctp-svc-lb.yml
sudo kubectl delete -f udp-svc-lb.yml
sudo kubectl delete -f nginx-svc-lb1.yml
sudo kubectl delete -f nginx-svc-lb.yml
sudo kubectl delete -f nginx.yml

# Remove kube-loxilb
sudo kubectl delete -f kube-loxilb.yml
```

### Complete Cleanup
```bash
# Run cleanup script
sudo ./rmconfig.sh

# This removes:
# - K3s cluster
# - All Docker containers
# - Network interfaces
# - Bird BGP daemon configuration
```

### Manual Cleanup (if script fails)
```bash
# Uninstall K3s
sudo /usr/local/bin/k3s-uninstall.sh

# Stop Bird
sudo systemctl stop bird

# Remove containers
for container in llb1 ep1 ep2 ep3 r1 r2 user; do
  docker rm -f $container 2>/dev/null
done

# Clean network interfaces
sudo ip link delete esysllb1 2>/dev/null

# Remove IPv6 routes
sudo ip -6 route flush table all 2>/dev/null
```

## Performance Considerations

### Expected Throughput

**TCP Performance:**
- Single Connection: 1-5 Gbps (depending on hardware)
- Concurrent Connections: 10K+ connections
- Latency: < 1ms additional overhead

**UDP Performance:**
- Packet Rate: 500K+ pps
- Throughput: 5+ Gbps
- Packet Loss: < 0.01%

**SCTP Performance:**
- Association Rate: 1K+ assoc/sec
- Multi-streaming: Up to 64 streams per association
- Multi-homing: 2+ IP addresses per endpoint

### Optimization Tips

**For High Throughput:**
```bash
# Increase connection tracking table size
docker exec llb1 sysctl -w net.netfilter.nf_conntrack_max=1000000

# Optimize TCP settings
docker exec llb1 sysctl -w net.ipv4.tcp_max_syn_backlog=8192
docker exec llb1 sysctl -w net.core.somaxconn=8192

# Increase network buffer sizes
docker exec llb1 sysctl -w net.core.rmem_max=134217728
docker exec llb1 sysctl -w net.core.wmem_max=134217728
```

**For Low Latency:**
```bash
# Disable offload features (for testing)
docker exec llb1 ethtool -K eth0 gso off
docker exec llb1 ethtool -K eth0 tso off

# Use direct mode LB (lowest latency)
# Add annotation: loxilb.io/lbmode: "default"
```

## Additional Resources

### Official Documentation
- **LoxiLB**: https://www.loxilb.io/
- **K3s**: https://k3s.io/
- **Calico**: https://projectcalico.docs.tigera.io/
- **Bird BGP**: https://bird.network.cz/

### Related Scenarios
- `/cicd/k3s-calico/` - Single-stack Calico setup
- `/cicd/k3s-flannel-incluster/` - In-cluster LoxiLB with Flannel
- `/cicd/k3s-cilium/` - Cilium CNI integration
- `/cicd/k3s-sctpmh/` - SCTP multi-homing configuration

### Support
- GitHub Issues: https://github.com/loxilb-io/loxilb/issues
- Slack Community: https://loxilb.slack.com
- Documentation: https://loxilb-io.github.io/loxilbdocs/

## Summary

This tutorial demonstrated a comprehensive dual-stack LoxiLB deployment with:

✅ **Full IPv4/IPv6 dual-stack support** throughout infrastructure and services
✅ **Calico CNI** with dual-stack pod networking (VXLAN for IPv4, native for IPv6)
✅ **Multi-protocol load balancing** (TCP, UDP, SCTP) across both IP families
✅ **NAT64/NAT66** translation services for protocol interoperability
✅ **BGP route advertisement** for dynamic service reachability
✅ **kube-loxilb operator** for Kubernetes-native service management
✅ **External LoxiLB pattern** for out-of-cluster load balancer deployment

The scenario provides a production-ready template for deploying dual-stack Kubernetes clusters with advanced load balancing capabilities, suitable for modern cloud-native and telco/5G environments requiring full IPv6 support.
