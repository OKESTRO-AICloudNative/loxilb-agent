# LoxiLB with k0s and Weave Net CNI - Comprehensive Tutorial

## Overview

This tutorial demonstrates deploying LoxiLB as an external load balancer for a k0s Kubernetes cluster using Weave Net CNI with high availability configuration and BGP-based routing.

### What You'll Learn
- Deploy k0s with Weave Net CNI for pod networking
- Configure external LoxiLB instances in HA mode with keepalived
- Set up BGP routing between k0s, LoxiLB, and external networks
- Test TCP, UDP, and SCTP load balancing with fullNAT mode
- Understand Weave Net overlay networking integration

### Architecture Highlights
- **Kubernetes Distribution**: k0s (lightweight, single-binary distribution)
- **CNI**: Weave Net 2.8.1 (overlay networking with mesh architecture)
- **Load Balancer**: Dual LoxiLB instances with VRRP for high availability
- **Routing**: BGP peering via Bird2 for route advertisement
- **Network Mode**: FullNAT for backend connectivity
- **Test Protocols**: HTTP/TCP, UDP, SCTP (with multi-homing support)

## Network Topology

```
                        External User
                             |
                        1.1.1.1/24
                             |
                        [Router R1]
                        11.11.11.254
                             |
                  +----------+----------+
                  |                     |
            11.11.11.1            11.11.11.2
              [LLB1]                [LLB2]
         (12.12.12.1/24)       (14.14.14.1/24)
                  |                     |
                  |    10.10.10.0/24    |
                  +----------+----------+
                             |
                        10.10.10.254
                        [Router R2]
                             |
              +--------------+--------------+
              |              |              |
        31.31.31.1      32.32.32.1     33.33.33.1
          [EP1]           [EP2]          [EP3]
       (Test Pods)     (Test Pods)    (Test Pods)

    [k0s Cluster with Weave Net]
    Pod Network: 10.244.0.0/16
    Service Network: 10.96.0.0/12
    Weave Overlay: mesh architecture
```

### IP Addressing Scheme

| Component | Interface | IP Address | Purpose |
|-----------|-----------|------------|---------|
| User | eth-r1 | 1.1.1.1/24 | External client |
| Router R1 | eth-user | 1.1.1.254/24 | Client gateway |
| Router R1 | vlan11 (llb1) | 11.11.11.254/24 | LLB1 uplink |
| Router R1 | vlan11 (llb2) | 11.11.11.254/24 | LLB2 uplink |
| LLB1 | vlan11 | 11.11.11.1/24 | Uplink to R1 |
| LLB1 | vlan10 | 10.10.10.1/24 | Backend network |
| LLB1 | ellb1sys | 12.12.12.1/24 | k0s connectivity |
| LLB2 | vlan11 | 11.11.11.2/24 | Uplink to R1 |
| LLB2 | vlan10 | 10.10.10.2/24 | Backend network |
| LLB2 | ellb2sys | 14.14.14.1/24 | k0s connectivity |
| Router R2 | vlan10 | 10.10.10.254/24 | Backend gateway |
| Router R2 | vlan31 | 31.31.31.254/24 | EP1 gateway |
| Router R2 | vlan32 | 32.32.32.254/24 | EP2 gateway |
| Router R2 | vlan33 | 33.33.33.254/24 | EP3 gateway |
| EP1 | vlan31 | 31.31.31.1/24 | Test endpoint 1 |
| EP2 | vlan32 | 32.32.32.1/24 | Test endpoint 2 |
| EP3 | vlan33 | 33.33.33.1/24 | Test endpoint 3 |
| k0s Host | esysllb1 | 12.12.12.254/24 | LLB1 connection |
| k0s Host | esysllb2 | 14.14.14.254/24 | LLB2 connection |
| k0s API | lo | 192.169.20.59/32 | API server endpoint |
| VIP (HA) | - | 11.11.11.11/32 | Keepalived VIP |
| Service VIP | - | 20.20.20.1/32 | Load balanced service |

### VLAN Configuration

| VLAN ID | Networks | Purpose |
|---------|----------|---------|
| 11 | R1 ↔ LLB1, R1 ↔ LLB2 | Upstream routing |
| 10 | LLB1 ↔ R2, LLB2 ↔ R2 | Backend routing |
| 31 | R2 ↔ EP1 | Endpoint isolation |
| 32 | R2 ↔ EP2 | Endpoint isolation |
| 33 | R2 ↔ EP3 | Endpoint isolation |

## Prerequisites

### System Requirements
- Ubuntu 20.04/22.04 or compatible Linux distribution
- Minimum 4GB RAM, 2 CPU cores
- Root/sudo access
- Internet connectivity for package downloads

### Required Packages
```bash
# Install Docker for container networking
sudo apt-get update
sudo apt-get install -y docker.io

# Install k0s dependencies
sudo apt-get install -y curl git

# Install Bird2 for BGP routing
sudo apt-get install -y bird2

# Install CNI plugins
sudo apt-get install -y containernetworking-plugins
```

### Network Utilities
```bash
# For SCTP testing
sudo apt-get install -y lksctp-tools

# For network debugging
sudo apt-get install -y iproute2 iputils-ping tcpdump
```

## Component Details

### k0s Configuration

k0s is a lightweight Kubernetes distribution that bundles all required components into a single binary. This scenario uses k0s with custom networking.

**k0s.yaml Configuration:**
```yaml
apiVersion: k0s.k0sproject.io/v1beta1
kind: ClusterConfig
metadata:
  name: k0s
spec:
  api:
    address: 192.169.20.59      # Loopback API endpoint
    k0sApiPort: 9443
    port: 6443
  network:
    provider: custom             # Use custom CNI (Weave)
    podCIDR: 10.244.0.0/16      # Weave default pod network
    serviceCIDR: 10.96.0.0/12   # Service network range
  extensions:
    storage:
      type: external_storage
      create_default_storage_class: false
```

**Key Features:**
- **Single Binary**: All components in one executable
- **No Container Runtime**: Runs on host directly
- **Custom CNI**: Allows Weave Net integration
- **Loopback API**: API server on 192.169.20.59 for stability

### Weave Net CNI

Weave Net creates a mesh network overlay that connects all pods across nodes.

**Installation:**
```bash
sudo k0s kubectl apply -f \
  https://github.com/weaveworks/weave/releases/download/v2.8.1/weave-daemonset-k8s.yaml
```

**Features:**
- **Mesh Networking**: Automatic peer discovery and connection
- **Overlay Network**: VXLAN-based encapsulation (port 6783 UDP)
- **Automatic IPAM**: IP address management for pods
- **Network Policies**: Support for Kubernetes NetworkPolicy
- **Multicast**: Support for multicast traffic
- **Encryption**: Optional encryption for pod-to-pod traffic

**Weave Components:**
- `weave-net` DaemonSet: Runs on every node
- Network interface: `weave` on each host
- IP range: 10.244.0.0/16 (configurable)
- MTU: Typically 1376 bytes (for overlay overhead)

**Network Flow with Weave:**
```
Pod A (10.244.0.5) → Weave Interface → VXLAN Tunnel →
Weave Peer → Pod B (10.244.1.7)
```

### LoxiLB High Availability

**Keepalived Configuration:**
- **Virtual IP**: 11.11.11.11 (shared between LLB1 and LLB2)
- **Priority**: LLB1=100 (master), LLB2=90 (backup)
- **VRRP**: Virtual Router Redundancy Protocol for failover
- **Advertisement**: Multicast on 224.0.0.18

**BGP Configuration:**
Both LoxiLB instances peer with:
- Router R1 (11.11.11.254) - Upstream
- k0s host via Bird2 (12.12.12.254, 14.14.14.254)

**Route Advertisement:**
- Service VIP 20.20.20.1/32 advertised to R1
- Pod routes learned from k0s Bird2
- BGP ASN: 64512 (LoxiLB), 64511 (R1, R2)

### kube-loxilb Integration

kube-loxilb runs as a Deployment in the k0s cluster and manages LoxiLB instances.

**Key Configuration:**
```yaml
args:
  - --loxiURL=http://12.12.12.1:11111,http://14.14.14.1:11111
  - --cidrPools=defaultPool=123.123.123.1/24
```

**Features:**
- **Multi-Instance**: Manages both LLB1 and LLB2
- **IP Allocation**: From CIDR pool 123.123.123.1/24
- **Service Sync**: Watches Kubernetes Services
- **Endpoint Sync**: Tracks pod endpoints
- **Health Checking**: Liveness probes enabled

## Step-by-Step Deployment

### Step 1: Initialize Network Infrastructure

The `config.sh` script creates Docker containers simulating network components:

```bash
cd /path/to/loxilb-enterprise/cicd/k0s-weave
./config.sh
```

**What Happens:**
1. **Container Creation:**
   - 2 LoxiLB instances (llb1, llb2) with BGP and keepalived
   - 3 endpoint containers (ep1, ep2, ep3)
   - 2 router containers (r1, r2) with BGP
   - 1 user container for testing

2. **Network Connectivity:**
   - VLAN interfaces created between components
   - veth pairs for k0s connectivity (esysllb1, esysllb2)
   - IP addressing configured per topology

3. **Routing Setup:**
   - Static routes for pod network (20.20.20.1/32)
   - Default route changes in LoxiLB instances
   - Return routes to k0s host

4. **Initial LB Rules:**
   ```bash
   # Pre-configured service on both LoxiLBs
   Service: 20.20.20.1:2020
   Protocol: TCP
   Endpoints: 31.31.31.1:1, 32.32.32.1:1, 33.33.33.1:1
   Mode: fullnat
   BGP: enabled
   ```

### Step 2: Install k0s

The script automatically installs k0s if not present:

```bash
# Download and install k0s
sudo curl -sSLf https://get.k0s.sh | sudo sh

# Configure API server on loopback
sudo ip addr add 192.169.20.59/32 dev lo

# Install k0s with custom config
sudo k0s install controller --enable-worker -c k0s.yaml

# Start k0s
sudo k0s start
```

**Verification:**
```bash
# Check k0s status
sudo k0s status

# Expected output:
# Version: v1.x.x+k0s.x
# Process ID: <pid>
# Role: controller+worker
# Workloads: true
```

### Step 3: Deploy Weave Net CNI

```bash
# Apply Weave Net DaemonSet
sudo k0s kubectl apply -f \
  https://github.com/weaveworks/weave/releases/download/v2.8.1/weave-daemonset-k8s.yaml

# Wait for Weave to be ready
sudo k0s kubectl wait --for=condition=ready pod \
  -l name=weave-net -n kube-system --timeout=300s
```

**Install CNI Loopback Plugin:**
```bash
# Required for pod networking
if [ ! -f /opt/cni/bin/loopback ]; then
  git clone https://github.com/containernetworking/plugins.git
  cd plugins
  ./build_linux.sh
  sudo cp -f bin/* /opt/cni/bin/
  cd -
fi
```

**Verify Weave Installation:**
```bash
# Check Weave pods
sudo k0s kubectl get pods -n kube-system -l name=weave-net

# Expected output:
# NAME              READY   STATUS    RESTARTS   AGE
# weave-net-xxxxx   2/2     Running   0          2m

# Check Weave network
sudo k0s kubectl exec -n kube-system weave-net-xxxxx -c weave -- \
  /home/weave/weave --local status

# Expected: shows peer connections and IP allocation
```

### Step 4: Configure Bird2 BGP

Bird2 provides BGP routing between k0s and LoxiLB instances.

**bird.conf Configuration:**
```conf
# BGP protocol for LLB1
protocol bgp llb1 {
  local as 64512;
  neighbor 12.12.12.1 as 64512;
  import all;
  export where proto = "kernel1";
}

# BGP protocol for LLB2
protocol bgp llb2 {
  local as 64512;
  neighbor 14.14.14.1 as 64512;
  import all;
  export where proto = "kernel1";
}
```

**Start Bird2:**
```bash
sudo cp -f bird_config/bird.conf /etc/bird/bird.conf
sudo touch /var/log/bird.log
sudo chown bird:bird /var/log/bird.log
sudo systemctl restart bird
```

**Verify BGP:**
```bash
# Check Bird status
sudo birdc show protocols

# Expected output:
# llb1     BGP      ---        up     <timestamp>
# llb2     BGP      ---        up     <timestamp>

# Check BGP routes
sudo birdc show route
```

### Step 5: Deploy kube-loxilb

kube-loxilb acts as the control plane integration between k0s and LoxiLB.

```bash
# Deploy kube-loxilb
sudo k0s kubectl apply -f kube-loxilb.yml

# Wait for deployment
sudo k0s kubectl wait --for=condition=available deployment/kube-loxilb \
  -n kube-system --timeout=300s
```

**Verify kube-loxilb:**
```bash
# Check pod status
sudo k0s kubectl get pods -n kube-system -l app=loxilb

# Check logs
sudo k0s kubectl logs -n kube-system deployment/kube-loxilb

# Expected log entries:
# - Connected to LoxiLB instances
# - Service synchronization started
# - IP pool loaded
```

### Step 6: Deploy Test Services

The scenario includes five test services covering different protocols.

**1. HTTP/TCP Service (nginx-lb1):**
```bash
sudo k0s kubectl apply -f nginx-svc-lb1.yml

# Service configuration:
# - Port: 55002
# - Backend: nginx:stable on port 80
# - Traffic Policy: Local
# - Liveness: enabled
```

**2. UDP Service (udp-lb1):**
```bash
sudo k0s kubectl apply -f udp-svc-lb.yml

# Service configuration:
# - Port: 55003
# - Backend: UDP echo server on port 33333
# - Mode: fullnat
# - Protocol: UDP
```

**3. SCTP Service (sctp-lb1):**
```bash
sudo k0s kubectl apply -f sctp-svc-lb.yml

# Service configuration:
# - Port: 55004
# - Backend: SCTP server on port 9999
# - Mode: default
# - Protocol: SCTP
```

**4. Additional Services:**
```bash
# UDP service 2 (port 55006)
sudo k0s kubectl apply -f udp-svc-lb2.yml

# SCTP service 2 (port 55005)
sudo k0s kubectl apply -f sctp-svc-lb2.yml
```

**Verify Service Creation:**
```bash
# Check services
sudo k0s kubectl get svc

# Expected output:
# NAME         TYPE           CLUSTER-IP      EXTERNAL-IP       PORT(S)
# nginx-lb1    LoadBalancer   10.96.x.x       123.123.123.1     55002:xxxxx/TCP
# udp-lb1      LoadBalancer   10.96.x.x       123.123.123.2     55003:xxxxx/UDP
# sctp-lb1     LoadBalancer   10.96.x.x       123.123.123.3     55004:xxxxx/SCTP

# Check endpoints
sudo k0s kubectl get endpoints

# Check pod IPs (should be in Weave range 10.244.x.x)
sudo k0s kubectl get pods -o wide
```

## Test Scenarios

### Test Scenario 1: TCP Load Balancing with Nginx

**Objective:** Validate HTTP/TCP load balancing through LoxiLB to nginx pod in Weave network.

**Setup:**
- Service: nginx-lb1 on external IP (from pool)
- External port: 55002
- Backend: nginx pod on port 80
- Traffic policy: Local (preserves source IP)
- Pod network: Weave overlay (10.244.0.0/16)

**Network Flow:**
```
User (1.1.1.1) → R1 (1.1.1.254) →
VIP (11.11.11.11) → LLB1/LLB2 → R2 (10.10.10.254) →
Nginx Pod (10.244.x.x:80) via Weave overlay
```

**Test Execution:**
```bash
# Get external IP
EXTERNAL_IP=$(sudo k0s kubectl get svc nginx-lb1 -o jsonpath='{.status.loadBalancer.ingress[0].ip}')

# Test from user container
docker exec -it user curl -s --connect-timeout 10 http://$EXTERNAL_IP:55002

# Expected response:
# <!DOCTYPE html>
# <html>
# <head>
# <title>Welcome to nginx!</title>
# ...
```

**Verification Steps:**

1. **Check LoxiLB Load Balancer Rules:**
```bash
docker exec -it llb1 loxicmd get lb -o wide

# Expected output:
# EXTERNAL IP     PORT  PROTOCOL  ENDPOINTS
# 123.123.123.1   55002 tcp       10.244.x.x:80
```

2. **Verify BGP Route Advertisement:**
```bash
# On k0s host
sudo birdc show route all | grep 123.123.123.1

# Expected: Route learned via BGP from LLB1/LLB2
```

3. **Check Weave Network:**
```bash
# Get pod IP
POD_IP=$(sudo k0s kubectl get pod nginx-test -o jsonpath='{.status.podIP}')
echo "Pod IP: $POD_IP"

# Verify it's in Weave range
# Should be 10.244.x.x

# Test pod connectivity from host
ping -c 3 $POD_IP
```

4. **Monitor Traffic:**
```bash
# On LLB1
docker exec -it llb1 tcpdump -i vlan10 -n port 55002

# Make request from user
# Should see: TCP handshake and HTTP traffic
```

**Expected Results:**
- HTTP 200 OK response
- "Welcome to nginx!" in response body
- Traffic flows through active LoxiLB instance
- Pod accessible via Weave overlay network

**Troubleshooting:**

| Issue | Possible Cause | Solution |
|-------|---------------|----------|
| Connection timeout | BGP route not advertised | Check Bird status, verify BGP peering |
| No external IP | kube-loxilb not running | Check kube-loxilb pod logs |
| 502 Bad Gateway | Pod not ready | Verify pod status, check Weave network |
| Wrong source IP | externalTrafficPolicy not Local | Update service spec |

### Test Scenario 2: UDP Load Balancing with FullNAT

**Objective:** Test UDP protocol load balancing with fullNAT mode through Weave network.

**Setup:**
- Service: udp-lb1 on external IP
- External port: 55003
- Backend: UDP echo server on port 33333
- Mode: fullnat (source NAT enabled)
- Protocol: UDP

**Network Flow:**
```
User (1.1.1.1) → R1 → VIP → LLB (SNAT) →
R2 → UDP Pod (10.244.x.x:33333) via Weave
```

**FullNAT Behavior:**
- Source IP: Changed to LoxiLB backend interface IP (10.10.10.1/2)
- Destination: Pod IP in Weave network
- Return traffic: Goes back through same LoxiLB instance

**Test Execution:**
```bash
# Get external IP
EXTERNAL_IP=$(sudo k0s kubectl get svc udp-lb1 -o jsonpath='{.status.loadBalancer.ingress[0].ip}')

# Test UDP echo from user container
docker exec -it user /path/to/udp_client $EXTERNAL_IP 55003

# Expected response:
# Client: <timestamp>
# Server Echo: <timestamp>
```

**Verification Steps:**

1. **Check LoxiLB Configuration:**
```bash
docker exec -it llb1 loxicmd get lb -o wide

# Verify:
# - Mode: fullnat
# - Protocol: udp
# - Endpoint in Weave range
```

2. **Monitor UDP Traffic:**
```bash
# On LLB1
docker exec -it llb1 tcpdump -i vlan10 -n udp port 55003

# Should see:
# - Incoming: user IP → external IP
# - Outgoing: LLB IP → pod IP (SNAT applied)
```

3. **Test from Different Source:**
```bash
# Test from ep1 container (different source IP)
docker exec -it ep1 nc -u $EXTERNAL_IP 55003
```

4. **Verify Endpoint Sync:**
```bash
# Check if kube-loxilb synced endpoints
sudo k0s kubectl get endpoints udp-lb1 -o yaml

# Compare with LoxiLB
docker exec -it llb1 loxicmd get ep
```

**Expected Results:**
- UDP echo response received
- FullNAT applied (source IP changed)
- Traffic balanced across available pods
- Stateful UDP session maintained

**FullNAT vs Default Mode:**

| Aspect | FullNAT | Default (DSR) |
|--------|---------|---------------|
| Source IP | Changed to LB IP | Preserved |
| Return Path | Through LB | Direct to client |
| Use Case | Asymmetric routing | Source IP preservation |
| Performance | Moderate (double traversal) | High (single traversal) |

### Test Scenario 3: SCTP Multi-homing Load Balancing

**Objective:** Validate SCTP protocol support with multi-homing capabilities.

**Setup:**
- Service: sctp-lb1 on external IP
- External port: 55004
- Backend: SCTP server (socat) on port 9999
- Protocol: SCTP
- Multi-homing: Supported for SCTP associations

**SCTP Features Tested:**
- Multi-streaming capability
- Association establishment
- Data transfer
- Multi-homing (if configured)

**Test Execution:**
```bash
# Get external IP
EXTERNAL_IP=$(sudo k0s kubectl get svc sctp-lb1 -o jsonpath='{.status.loadBalancer.ingress[0].ip}')

# Test SCTP from user container
docker exec -it user /path/to/sctp_client 1.1.1.1 34951 $EXTERNAL_IP 55004

# Expected response:
# server1
# <connection established>
```

**SCTP Test with Multi-homing:**
```bash
# Second SCTP service (sctp-lb2) with different port binding
EXTERNAL_IP2=$(sudo k0s kubectl get svc sctp-lb2 -o jsonpath='{.status.loadBalancer.ingress[0].ip}')

# Test with source port 0 (automatic)
docker exec -it user /path/to/sctp_client 1.1.1.1 0 $EXTERNAL_IP2 55005

# Expected: Successful association with automatic port selection
```

**Verification Steps:**

1. **Check SCTP Module:**
```bash
# Verify SCTP kernel module loaded
lsmod | grep sctp

# If not loaded
sudo modprobe sctp
```

2. **Monitor SCTP Associations:**
```bash
# On pod
sudo k0s kubectl exec -it sctp-test -- cat /proc/net/sctp/assocs

# Shows active SCTP associations
```

3. **Test SCTP Streams:**
```bash
# SCTP supports multiple streams in single association
# Custom SCTP client can test multi-stream capability
docker exec -it user /path/to/sctp_multistream_client $EXTERNAL_IP 55004
```

4. **Verify Load Balancing:**
```bash
# Check connection distribution
docker exec -it llb1 loxicmd get ct | grep 55004

# Should show SCTP connection tracking entries
```

**Expected Results:**
- SCTP association established successfully
- Data transfer working (server1 response)
- Multi-homing supported (if multiple IPs configured)
- Connection tracking shows SCTP state

**SCTP-Specific Considerations:**

| Feature | k0s-Weave Support | Notes |
|---------|------------------|-------|
| Multi-homing | Yes | Requires multiple IPs on endpoints |
| Multi-streaming | Yes | Application-level support needed |
| Partial Reliability | Yes | Kernel SCTP support |
| Dynamic Address | Limited | Weave overlay constraints |

**Troubleshooting SCTP:**

| Issue | Solution |
|-------|----------|
| Connection refused | Ensure SCTP module loaded (`modprobe sctp`) |
| No route to host | Check firewall rules for SCTP (protocol 132) |
| Association timeout | Verify SCTP server running in pod |
| Multi-homing fails | Check secondary IP configuration |

## Weave Net Deep Dive

### Weave Architecture

Weave Net creates a virtual network overlay using the following components:

**1. Weave Router:**
- Runs on each node as part of weave-net pod
- Creates virtual network interface (`weave`)
- Manages routing between peers
- Default IP: First IP in node's subnet (e.g., 10.244.0.1)

**2. VXLAN Overlay:**
- Encapsulates pod traffic in VXLAN frames
- UDP port: 6783 (Weave control/data plane)
- TCP port: 6783 (Weave HTTP API)
- MTU: Calculated based on host MTU (typically 1376)

**3. IPAM (IP Address Management):**
- Automatic IP allocation from 10.244.0.0/16
- Distributed consensus for IP assignments
- Subnet allocation per node
- Prevents IP conflicts

**4. DNS:**
- Weave Net includes a DNS server
- Automatic service discovery
- Custom DNS entries supported

### Weave Network Flow

**Pod-to-Pod Communication (Same Node):**
```
Pod A (10.244.0.5) → weave bridge → Pod B (10.244.0.6)
[Direct bridge forwarding, no encapsulation]
```

**Pod-to-Pod Communication (Different Nodes):**
```
Pod A (10.244.0.5) → weave bridge →
Weave Router → VXLAN encapsulation →
UDP packet to peer (port 6783) →
Peer Weave Router → VXLAN decapsulation →
weave bridge → Pod B (10.244.1.7)
```

**Pod-to-External (via LoxiLB):**
```
Pod (10.244.0.5) → weave bridge →
Node default route → esysllb1 (12.12.12.254) →
LLB1 (12.12.12.1) → Service processing →
External network
```

### Weave Configuration Options

**Environment Variables (in DaemonSet):**
```yaml
env:
  - name: IPALLOC_RANGE
    value: 10.244.0.0/16        # Pod IP range
  - name: WEAVE_MTU
    value: "1376"               # Override MTU
  - name: CHECKPOINT_DISABLE
    value: "1"                  # Disable usage reporting
  - name: EXPECT_NPC
    value: "0"                  # Network Policy Controller
```

**Advanced Options:**
```bash
# View Weave configuration
sudo k0s kubectl exec -n kube-system weave-net-xxxxx -c weave -- \
  /home/weave/weave --local status

# Check allocated IPs
sudo k0s kubectl exec -n kube-system weave-net-xxxxx -c weave -- \
  /home/weave/weave --local ipam show

# View peer connections
sudo k0s kubectl exec -n kube-system weave-net-xxxxx -c weave -- \
  /home/weave/weave --local status connections
```

### Weave vs Other CNIs

| Feature | Weave Net | Calico | Flannel |
|---------|-----------|--------|---------|
| Overlay | VXLAN | IPIP/VXLAN | VXLAN/UDP |
| Network Policy | Yes (NPC) | Yes (native) | No |
| Encryption | Yes (optional) | Yes (WireGuard) | No |
| Multicast | Yes | No | No |
| IPv6 | Yes | Yes | Limited |
| Performance | Moderate | High | High |
| Simplicity | High | Moderate | High |

## High Availability Testing

### Keepalived Failover

**Test Active Instance:**
```bash
# Check which LLB is MASTER
docker exec -it llb1 ip addr show | grep 11.11.11.11
docker exec -it llb2 ip addr show | grep 11.11.11.11

# VIP should only appear on one instance
```

**Simulate Failure:**
```bash
# Stop keepalived on MASTER
docker exec -it llb1 killall keepalived

# Wait 5-10 seconds for VRRP failover

# Check new MASTER
docker exec -it llb2 ip addr show | grep 11.11.11.11

# VIP should now be on llb2
```

**Test Service Continuity:**
```bash
# During failover, test service
EXTERNAL_IP=$(sudo k0s kubectl get svc nginx-lb1 -o jsonpath='{.status.loadBalancer.ingress[0].ip}')

# Continuous curl
while true; do
  curl -s --connect-timeout 2 http://$EXTERNAL_IP:55002 | grep -o "Welcome to nginx" || echo "FAIL"
  sleep 1
done

# Expected: Brief interruption (1-2 requests) during failover
```

**Restore Primary:**
```bash
# Restart keepalived on llb1
docker exec -it llb1 /usr/sbin/keepalived -f /etc/keepalived/keepalived.conf

# VIP should return to llb1 (higher priority)
```

### BGP Failover

**Monitor BGP Routes:**
```bash
# On k0s host
watch -n 1 'sudo birdc show route | grep 123.123.123'

# Should see routes via both LLB1 and LLB2
```

**Test BGP Convergence:**
```bash
# Stop BGP on llb1
docker exec -it llb1 killall gobgp

# Bird should detect session down and prefer llb2 route
sudo birdc show protocols llb1
# Expected: state down

# Traffic should automatically route via llb2
```

**Restore BGP:**
```bash
# Restart gobgp on llb1
docker restart llb1

# BGP session re-establishes
# Bird shows both routes again
```

## Monitoring and Debugging

### k0s Cluster Health

```bash
# Overall cluster status
sudo k0s status

# Node status
sudo k0s kubectl get nodes -o wide

# System pods
sudo k0s kubectl get pods -n kube-system

# Weave Net status
sudo k0s kubectl get ds -n kube-system weave-net
```

### Weave Net Debugging

```bash
# Weave router status
sudo k0s kubectl exec -n kube-system weave-net-xxxxx -c weave -- \
  /home/weave/weave --local status

# Expected output:
#        Version: 2.8.1
#        Service: router
#     Encryption: disabled
#  PeerDiscovery: enabled
#        Targets: 0
#    Connections: 0 (0 established)
#          Peers: 1 (with 0 established connections)

# IPAM status
sudo k0s kubectl exec -n kube-system weave-net-xxxxx -c weave -- \
  /home/weave/weave --local ipam show

# Network connectivity test
sudo k0s kubectl run test --image=busybox --restart=Never -- \
  sleep 3600
sudo k0s kubectl exec -it test -- ping <another-pod-ip>
```

### LoxiLB Debugging

```bash
# Load balancer rules
docker exec -it llb1 loxicmd get lb -o wide

# Endpoints
docker exec -it llb1 loxicmd get ep -o wide

# Connection tracking
docker exec -it llb1 loxicmd get ct | head -20

# Session table
docker exec -it llb1 loxicmd get session

# eBPF maps (advanced)
docker exec -it llb1 bpftool map dump name loxilb_lb_v4
```

### BGP Debugging

```bash
# Bird status
sudo birdc show protocols

# BGP neighbors
sudo birdc show protocols all llb1
sudo birdc show protocols all llb2

# Learned routes
sudo birdc show route protocol llb1
sudo birdc show route protocol llb2

# Route details
sudo birdc show route all 123.123.123.1/32
```

### Service Debugging

```bash
# Service status
sudo k0s kubectl get svc -o wide

# Check external IP assignment
sudo k0s kubectl describe svc nginx-lb1

# Should show:
# Type:                     LoadBalancer
# IP:                       10.96.x.x
# LoadBalancer Ingress:     123.123.123.1
# External Traffic Policy:  Local

# Endpoint tracking
sudo k0s kubectl get endpoints nginx-lb1 -o yaml

# Pod IPs should match Weave range (10.244.x.x)
```

### Network Flow Tracing

```bash
# Trace packet path from user to pod
# 1. User container
docker exec -it user tcpdump -i any -n host $EXTERNAL_IP

# 2. Router R1
docker exec -it r1 tcpdump -i any -n host $EXTERNAL_IP

# 3. LoxiLB (active instance)
docker exec -it llb1 tcpdump -i any -n port 55002

# 4. k0s host
sudo tcpdump -i esysllb1 -n

# 5. Weave interface
sudo tcpdump -i weave -n

# 6. Pod (requires nsenter or kubectl exec)
POD_IP=$(sudo k0s kubectl get pod nginx-test -o jsonpath='{.status.podIP}')
sudo tcpdump -i weave -n host $POD_IP
```

### Common Issues and Solutions

| Issue | Symptoms | Solution |
|-------|----------|----------|
| Weave pods not ready | weave-net pods in CrashLoopBackOff | Check CNI plugin installation, verify kernel modules |
| Service no external IP | LoadBalancer shows `<pending>` | Check kube-loxilb logs, verify LoxiLB connectivity |
| Pod network unreachable | Pods can't communicate | Verify Weave status, check firewall rules (port 6783) |
| BGP routes not learned | birdc shows no routes | Check Bird config, verify BGP session state |
| Keepalived split-brain | Both LLBs claim VIP | Check VRRP multicast, verify network connectivity |
| SCTP connection fails | Timeout or connection refused | Load SCTP kernel module, check firewall |

## Performance Considerations

### Weave Net Performance

**Overhead:**
- VXLAN encapsulation: ~50 bytes per packet
- MTU reduction: Host MTU - 50 (typically 1450 → 1376)
- CPU overhead: Minimal (~2-5% for moderate traffic)

**Optimization:**
```bash
# Enable fast datapath (requires kernel support)
sudo k0s kubectl set env ds/weave-net -n kube-system \
  WEAVE_FASTDP=enabled

# Adjust MTU if needed
sudo k0s kubectl set env ds/weave-net -n kube-system \
  WEAVE_MTU=1376
```

### LoxiLB Performance

**eBPF Advantages:**
- Kernel-space processing (no userspace overhead)
- Direct packet forwarding
- Connection tracking in eBPF maps

**Tuning:**
```bash
# Increase connection tracking table size
docker exec -it llb1 sysctl -w net.netfilter.nf_conntrack_max=1000000

# Adjust session timeout
docker exec -it llb1 loxicmd set param sess-timeout 3600
```

### k0s Performance

**Resource Limits:**
```yaml
# Adjust kube-loxilb resources if needed
resources:
  requests:
    cpu: "200m"
    memory: "100Mi"
  limits:
    cpu: "500m"
    memory: "200Mi"
```

**Etcd Tuning:**
```yaml
# In k0s.yaml
spec:
  storage:
    etcd:
      extraArgs:
        quota-backend-bytes: "8589934592"  # 8GB
```

## Production Deployment Considerations

### Security

**1. Network Policies:**
```yaml
# Restrict pod-to-pod communication
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: deny-all
spec:
  podSelector: {}
  policyTypes:
  - Ingress
  - Egress
```

**2. Weave Encryption:**
```bash
# Enable Weave encryption (requires WEAVE_PASSWORD)
sudo k0s kubectl set env ds/weave-net -n kube-system \
  WEAVE_PASSWORD=$(kubectl create secret generic -n kube-system weave-passwd --from-literal=weave-passwd=$(hexdump -n 16 -e '4/4 "%08x" 1 "\n"' /dev/random) -o jsonpath='{.data.weave-passwd}' | base64 --decode)
```

**3. LoxiLB Security:**
- Enable authentication for LoxiLB API
- Use TLS for kube-loxilb communication
- Restrict BGP peering to trusted neighbors

### Scalability

**Multi-Node k0s:**
```bash
# On additional nodes
sudo k0s install worker --token-file /path/to/token

# Weave automatically discovers and meshes with new nodes
```

**LoxiLB Scaling:**
- Add more LoxiLB instances to HA pool
- Use BGP ECMP for load distribution
- Consider LoxiLB clustering for large deployments

### Monitoring

**Prometheus Integration:**
```yaml
# LoxiLB exposes metrics on :8080/metrics
apiVersion: v1
kind: Service
metadata:
  name: loxilb-metrics
  labels:
    app: loxilb
spec:
  ports:
  - name: metrics
    port: 8080
    targetPort: 8080
  selector:
    app: loxilb
```

**Weave Metrics:**
```bash
# Weave exposes metrics on :6782/metrics
curl http://localhost:6782/metrics
```

### Backup and Recovery

**k0s Backup:**
```bash
# Backup k0s configuration
sudo k0s backup --save-path /backup/k0s-backup.tar.gz

# Restore
sudo k0s restore /backup/k0s-backup.tar.gz
```

**LoxiLB State:**
- LoxiLB rules are ephemeral (recreated from Kubernetes state)
- Ensure kube-loxilb can reconnect after failure
- BGP routes will reconverge automatically

## Advanced Configuration

### Custom Weave Network Range

```bash
# Modify IPALLOC_RANGE in weave-daemonset
sudo k0s kubectl set env ds/weave-net -n kube-system \
  IPALLOC_RANGE=192.168.0.0/16

# Also update k0s.yaml podCIDR to match
```

### Multi-Pool IPAM for kube-loxilb

```yaml
args:
  - --cidrPools=default=123.123.123.1/24,pool2=124.124.124.1/24
```

**Service Annotation:**
```yaml
metadata:
  annotations:
    loxilb.io/ipam-pool: "pool2"
```

### Custom BGP Attributes

**LoxiLB BGP Communities:**
```bash
# Set BGP community for route advertisement
docker exec -it llb1 loxicmd set bgp community 64512:100
```

**Bird Import/Export Filters:**
```conf
# Filter routes based on community
filter export_filter {
  if (0,64512,100) ~ bgp_community then accept;
  reject;
}

protocol bgp llb1 {
  export filter export_filter;
}
```

## Cleanup

```bash
# Stop test services
sudo k0s kubectl delete -f sctp-svc-lb2.yml
sudo k0s kubectl delete -f udp-svc-lb2.yml
sudo k0s kubectl delete -f sctp-svc-lb.yml
sudo k0s kubectl delete -f udp-svc-lb.yml
sudo k0s kubectl delete -f nginx-svc-lb1.yml
sudo k0s kubectl delete -f kube-loxilb.yml

# Stop k0s (optional)
sudo k0s stop
sudo k0s reset

# Remove Docker containers
./rmconfig.sh

# Remove Weave
sudo k0s kubectl delete -f https://github.com/weaveworks/weave/releases/download/v2.8.1/weave-daemonset-k8s.yaml
```

## Summary

This tutorial demonstrated:

1. **k0s Deployment**: Lightweight Kubernetes with custom CNI support
2. **Weave Net Integration**: Overlay networking with mesh architecture and automatic IPAM
3. **LoxiLB HA**: Dual load balancers with keepalived and BGP
4. **Multi-Protocol Support**: TCP, UDP, and SCTP load balancing
5. **FullNAT Mode**: Source NAT for asymmetric routing scenarios
6. **BGP Routing**: Dynamic route advertisement via Bird2
7. **kube-loxilb**: Seamless Kubernetes service integration

### Key Takeaways

- **Weave Net** provides simple overlay networking with minimal configuration
- **k0s** offers lightweight Kubernetes ideal for edge and embedded scenarios
- **LoxiLB** delivers high-performance load balancing with eBPF
- **FullNAT mode** enables connectivity despite complex routing
- **BGP integration** allows dynamic service advertisement
- **SCTP support** meets telco/5G requirements

### Next Steps

- Explore multi-node k0s deployments
- Implement Weave network policies
- Test LoxiLB session persistence features
- Integrate with monitoring systems (Prometheus/Grafana)
- Scale LoxiLB cluster for production workloads

## References

- [k0s Documentation](https://docs.k0sproject.io/)
- [Weave Net Documentation](https://www.weave.works/docs/net/latest/overview/)
- [LoxiLB Documentation](https://loxilb-io.github.io/loxilbdocs/)
- [kube-loxilb Repository](https://github.com/loxilb-io/kube-loxilb)
- [Bird2 User's Guide](https://bird.network.cz/?get_doc)
- [SCTP RFC 4960](https://tools.ietf.org/html/rfc4960)
