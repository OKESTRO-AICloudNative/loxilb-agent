# LoxiLB High Availability with Kubernetes, Calico CNI, and IPSec VPN - Part 1: Overview and Introduction

## Document Information

**Document Type**: Configuration Guide - Complex Scenario
**Version**: 1.0
**Last Updated**: 2026-01-07
**Complexity Level**: Advanced
**Target Audience**: Network Engineers, DevOps Engineers, Kubernetes Administrators
**Prerequisites**: Strong understanding of Kubernetes, BGP, IPSec VPN, Load Balancing, High Availability

---

## Executive Summary

This comprehensive guide demonstrates a **production-grade high-availability (HA) load balancing architecture** using LoxiLB deployed in an active-passive cluster configuration with IPSec VPN tunneling and BGP routing integration. The scenario showcases enterprise-level networking capabilities including:

- **High Availability**: Active-passive LoxiLB cluster with real-time connection state synchronization
- **Secure Connectivity**: IPSec VPN tunnels with Virtual Tunnel Interface (VTI) configuration
- **Dynamic Routing**: BGP-based VIP advertisement with external peer integration
- **CNI Coexistence**: Seamless integration with Calico CNI using custom BGP port configuration
- **Advanced Load Balancing**: Support for FULLNAT and default modes with health monitoring

### Architecture Highlights

```
┌─────────────────────────────────────────────────────────────────────┐
│                    Production Network Architecture                   │
└─────────────────────────────────────────────────────────────────────┘

Management Network (192.168.80.0/24)
┌──────────────────────────────────────────────────────────────────┐
│                                                                    │
│  ┌──────────┐    ┌──────────┐    ┌──────────┐                   │
│  │  LoxiLB1 │    │  LoxiLB2 │    │  Master  │                   │
│  │  .252    │◄───┤  .253    │    │  .250    │                   │
│  │ (MASTER) │ HA │ (BACKUP) │    │  (k8s)   │                   │
│  └─────┬────┘    └─────┬────┘    └─────┬────┘                   │
│        │               │               │                          │
│        └───────────────┴───────────────┴──────────┐              │
│                                                    │              │
│  ┌──────────┐    ┌──────────┐    ┌──────────┐   │              │
│  │ Worker1  │    │ Worker2  │    │   Host   │   │              │
│  │  .201    │    │  .202    │    │   .9     │   │              │
│  └──────────┘    └──────────┘    └─────┬────┘   │              │
│                                         │         │              │
└─────────────────────────────────────────┼─────────┼──────────────┘
                                          │         │
Data Plane Network (192.168.90.0/24)     │         │
┌─────────────────────────────────────────┼─────────┼──────────────┐
│                                         │         │              │
│  ┌──────────┐    ┌──────────┐         │         │              │
│  │  LoxiLB1 │    │  LoxiLB2 │         │         │              │
│  │  .252    │◄───┤  .253    │         │         │              │
│  └────┬─────┘    └──────────┘         │         │              │
│       │                                │         │              │
│       │  IPSec Tunnel (vti100)        │         │              │
│       │  77.77.100.254/24 ◄──────────►│─────────┘              │
│       │                           77.77.100.1/24               │
│       │                                                         │
│       └─────────────────────────────────────────────────────────┤
│                      BGP Peering                                │
│              AS 64511 ◄───────► AS 64512                        │
│         (kube-loxilb)        (External Peers)                   │
└─────────────────────────────────────────────────────────────────┘

Kubernetes Pod Network (172.16.1.0/16 - Calico CNI)
Service Network (172.17.1.0/18)
VIP Pool (20.20.20.1/32)
```

### Key Technical Innovations

1. **Dual-Network Separation**: Segregated management and data plane networks for security and performance
2. **VTI-Based IPSec**: Virtual Tunnel Interfaces providing routable IPsec connectivity
3. **BGP Port Coexistence**: Custom BGP port (1791) enabling LoxiLB and Calico BGP integration
4. **Connection State Sync**: Real-time synchronization of connection tracking state between HA instances
5. **Calico Integration**: MTU optimization (8900) and BGP peer coordination

---

## Use Cases and Applications

### 1. Multi-Site Kubernetes Deployments

**Scenario**: Organizations with geographically distributed Kubernetes clusters requiring secure, load-balanced connectivity.

**Solution Benefits**:
- IPSec VPN tunnels provide encrypted communication between sites
- BGP routing enables dynamic VIP advertisement across locations
- HA configuration ensures zero downtime during site failures
- FULLNAT mode supports asymmetric routing scenarios

**Example Application**:
```yaml
# Global service accessible from multiple sites
apiVersion: v1
kind: Service
metadata:
  name: global-api
  annotations:
    loxilb.io/lbmode: "fullnat"
    loxilb.io/liveness: "yes"
spec:
  type: LoadBalancer
  loadBalancerClass: loxilb.io/loxilb
  ports:
    - port: 443
      targetPort: 8443
  selector:
    app: global-api
```

### 2. Telecom/5G Core Networks

**Scenario**: 5G network functions requiring high-availability load balancing with SCTP protocol support.

**Solution Benefits**:
- SCTP multi-homing support (critical for 5G signaling)
- Sub-second failover times meeting 5G SLA requirements
- IPSec tunnel compatibility with telecom security standards
- Connection state synchronization preventing session loss

**Example Configuration**:
```yaml
# 5G NF service with SCTP protocol
apiVersion: v1
kind: Service
metadata:
  name: amf-service
  annotations:
    loxilb.io/lbmode: "fullnat"
    loxilb.io/probetype: "ping"
spec:
  type: LoadBalancer
  loadBalancerClass: loxilb.io/loxilb
  ports:
    - port: 38412
      protocol: SCTP
      targetPort: 38412
```

### 3. Hybrid Cloud Architectures

**Scenario**: Enterprise applications spanning on-premises Kubernetes and public cloud.

**Solution Benefits**:
- IPSec connectivity bridging on-premises and cloud networks
- BGP routing for seamless IP mobility
- HA ensuring business continuity during cloud provider outages
- Calico CNI providing consistent networking across environments

### 4. Zero-Downtime Maintenance

**Scenario**: Production environments requiring maintenance without service interruption.

**Solution Benefits**:
- Active-passive HA with automatic failover (< 5 seconds)
- Connection state synchronization preventing session loss
- Rolling upgrades of LoxiLB instances
- Health monitoring with automatic traffic redirection

**Failover Demonstration**:
```bash
# Before failover - LoxiLB1 is MASTER
$ curl -sX GET http://192.168.80.252:11111/netlox/v1/config/cistate/all
{"Attr":[{"state":"MASTER","vip":"20.20.20.1"}]}

# Restart master instance
$ vagrant ssh llb1 -c 'sudo docker restart loxilb'

# After failover - LoxiLB2 promoted to MASTER (< 5 seconds)
$ curl -sX GET http://192.168.80.253:11111/netlox/v1/config/cistate/all
{"Attr":[{"state":"MASTER","vip":"20.20.20.1"}]}

# Services remain available throughout failover
$ curl 20.20.20.1:56002
# Connection successful
```

---

## Key Features Demonstrated

### 1. High Availability Architecture

**Feature**: Active-passive LoxiLB cluster with automatic failover

**Technical Implementation**:
- **Cluster Mode**: Primary instance (self=0) connects to secondary (cluster=192.168.80.253)
- **State Detection**: REST API endpoints (/netlox/v1/config/cistate/all) expose HA role
- **Failover Trigger**: Heartbeat timeout or manual restart
- **Promotion Logic**: Backup automatically promotes to master when primary fails

**Configuration Example**:
```bash
# LoxiLB1 configuration
docker run -u root --cap-add SYS_ADMIN \
  --restart unless-stopped --privileged -dit \
  --net=host --name loxilb \
  ghcr.io/netlox-dev/loxilb-enterprise:latest \
  -b --cluster=192.168.80.253 --self=0

# LoxiLB2 configuration
docker run -u root --cap-add SYS_ADMIN \
  --restart unless-stopped --privileged -dit \
  --net=host --name loxilb \
  ghcr.io/netlox-dev/loxilb-enterprise:latest \
  -b --cluster=192.168.80.252 --self=1
```

**Verification**:
```bash
# Check HA state on both instances
$ curl http://192.168.80.252:11111/netlox/v1/config/cistate/all
{"Attr":[{"state":"MASTER","vip":"20.20.20.1"}]}

$ curl http://192.168.80.253:11111/netlox/v1/config/cistate/all
{"Attr":[{"state":"BACKUP","vip":"20.20.20.1"}]}
```

### 2. Connection State Synchronization

**Feature**: Real-time replication of connection tracking state between HA instances

**Technical Implementation**:
- **Sync Protocol**: REST API-based state exchange (port 11111)
- **Sync Frequency**: Continuous synchronization during active connections
- **State Granularity**: Full 5-tuple flow tracking (src IP, dst IP, src port, dst port, protocol)
- **Consistency Verification**: Connection count matching between instances

**Verification Script**:
```bash
#!/bin/bash
# Connection sync validation
while [[ $count -le 10 ]]; do
  # Query connection state from both LoxiLB instances
  nres1=$(curl -sX GET 'http://192.168.80.252:11111/netlox/v1/config/conntrack/all' \
    | grep -ow '"conntrackState":"est"' | wc -l)

  nres2=$(curl -sX GET 'http://192.168.80.253:11111/netlox/v1/config/conntrack/all' \
    | grep -ow '"conntrackState":"est"' | wc -l)

  echo "LoxiLB1 connections: $nres1, LoxiLB2 connections: $nres2"

  if [[ $nres1 == $nres2 ]]; then
    echo "✅ Connection state synchronized successfully!"
    break
  fi

  sleep 2
  ((count++))
done
```

**Expected Output**:
```
LoxiLB1 connections: 0, LoxiLB2 connections: 0
LoxiLB1 connections: 4, LoxiLB2 connections: 2
LoxiLB1 connections: 4, LoxiLB2 connections: 4
✅ Connection state synchronized successfully!
```

### 3. IPSec VPN with Virtual Tunnel Interface (VTI)

**Feature**: Routable IPsec tunnels using VTI for seamless integration with routing protocols

**Technical Implementation**:
- **VTI Interface**: vti100 with tunnel key 100
- **Tunnel Endpoints**: Local 192.168.90.252 ↔ Remote 192.168.90.9
- **VTI Addressing**: 77.77.100.254/24 ↔ 77.77.100.1/24
- **IPSec Backend**: StrongSwan with IKEv2
- **Policy Bypass**: Disabled IPsec policy on VTI interface for routing compatibility

**Configuration**:
```bash
# Create VTI interface
docker exec -dt loxilb ip link add vti100 type vti \
  key 100 \
  remote 192.168.90.9 \
  local 192.168.90.252

# Bring interface up
docker exec -dt loxilb ip link set vti100 up

# Configure VTI IP addressing
docker exec -dt loxilb ip addr add 77.77.100.254/24 \
  remote 77.77.100.1/24 dev vti100

# Disable IPsec policy on VTI (required for routing)
docker exec -dt loxilb sysctl -w "net.ipv4.conf.vti100.disable_policy=1"

# Add static route via VTI
docker exec -dt loxilb ip route add 20.20.20.1/32 \
  via 77.77.100.1 dev vti100
```

**StrongSwan Configuration** (/etc/ipsec.conf):
```
conn vti100
    left=192.168.90.252
    leftsubnet=0.0.0.0/0
    right=192.168.90.9
    rightsubnet=0.0.0.0/0
    ike=aes256-sha256-modp2048!
    esp=aes256-sha256!
    keyexchange=ikev2
    auto=start
    mark=100
    authby=secret
    type=tunnel
```

**Verification**:
```bash
# Check VTI interface status
$ docker exec loxilb ip addr show vti100
8: vti100@NONE: <POINTOPOINT,NOARP,UP,LOWER_UP> mtu 1480 qdisc noqueue state UNKNOWN
    link/ipip 192.168.90.252 peer 192.168.90.9
    inet 77.77.100.254 peer 77.77.100.1/24 scope global vti100

# Verify IPsec tunnel status
$ docker exec loxilb ipsec status
Security Associations (1 up, 0 connecting):
vti100[1]: ESTABLISHED 5 minutes ago, 192.168.90.252[192.168.90.252]...192.168.90.9[192.168.90.9]

# Test connectivity through VTI
$ docker exec loxilb ping -c 2 77.77.100.1
PING 77.77.100.1 (77.77.100.1) 56(84) bytes of data.
64 bytes from 77.77.100.1: icmp_seq=1 ttl=64 time=0.892 ms
64 bytes from 77.77.100.1: icmp_seq=2 ttl=64 time=0.654 ms
```

### 4. BGP Routing Integration

**Feature**: Dynamic VIP advertisement using BGP with external peer integration

**Technical Implementation**:
- **Local AS**: 64511 (kube-loxilb)
- **Peer AS**: 64512 (external BGP speakers)
- **Peer Endpoints**: 77.77.100.1:64512, 77.77.101.1:64512 (via VTI)
- **BGP Port**: 1791 (custom port to coexist with Calico CNI)
- **Advertisement**: VIP pool 20.20.20.1/32

**kube-loxilb Configuration**:
```yaml
apiVersion: apps/v1
kind: DaemonSet
metadata:
  name: kube-loxilb
  namespace: kube-system
spec:
  template:
    spec:
      containers:
      - name: kube-loxilb
        image: ghcr.io/loxilb-io/kube-loxilb:latest
        args:
        # BGP configuration
        - --setBGP=64511                    # Local AS number
        - --extBGPPeers=77.77.100.1:64512,77.77.101.1:64512
        - --listenBGPPort=1791              # Custom BGP port (mandatory)

        # VIP pool for load balancer services
        - --cidrPools=defaultPool=20.20.20.1/32

        # HA configuration
        - --setLBMode=2                     # High-availability mode
        - --loxiURL=http://192.168.80.252:11111,http://192.168.80.253:11111
```

**BGP Session Verification**:
```bash
# Check BGP neighbors from loxilb-peer pods
$ kubectl exec -n kube-system loxilb-peer-xxxxx -- \
  gobgp neighbor

Peer            AS  Up/Down State       |#Received  Accepted
77.77.100.1  64512 00:15:42 Establ      |        0         0
77.77.101.1  64512 00:15:40 Establ      |        0         0

# Verify VIP advertisement
$ kubectl exec -n kube-system loxilb-peer-xxxxx -- \
  gobgp global rib

   Network              Next Hop             AS_PATH              Age        Attrs
*> 20.20.20.1/32        0.0.0.0                                   00:10:22   [{Origin: i}]
```

**Why Custom BGP Port (1791)?**

Calico CNI runs its own BGP daemon on the default port 179. To avoid port conflicts:
- **kube-loxilb**: Uses port 1791 for BGP peering
- **Calico**: Uses port 179 for pod network routing
- **loxilb-peer**: DaemonSet pods act as BGP speakers on port 1791

Without this port separation, both Calico and LoxiLB would compete for port 179, causing BGP session failures.

### 5. Calico CNI Coexistence

**Feature**: Seamless integration with Calico CNI using custom configurations

**Technical Implementations**:

**A. Custom MTU Configuration**:
```bash
# Set Calico MTU to 8900 (jumbo frames) for performance
kubectl patch configmap/calico-config -n kube-system --type merge \
  -p '{"data":{"veth_mtu": "8900"}}'

# Restart Calico pods to apply changes
kubectl rollout restart daemonset calico-node -n kube-system
```

**B. loxilb-peer DaemonSet**:
```yaml
apiVersion: apps/v1
kind: DaemonSet
metadata:
  name: loxilb-peer
  namespace: kube-system
spec:
  template:
    spec:
      hostNetwork: true                    # Access host network
      containers:
      - name: loxilb-peer-app
        image: ghcr.io/netlox-dev/loxilb-enterprise:latest
        command: ["/root/loxilb-io/loxilb/loxilb", "--peer"]
        ports:
        - containerPort: 11111             # LoxiLB API
        - containerPort: 1791              # BGP port (custom)
        - containerPort: 50051             # gRPC for goBGP
        securityContext:
          privileged: true
          capabilities:
            add: ["SYS_ADMIN"]
```

**Network Flow**:
```
External Traffic → LoxiLB (20.20.20.1) → Calico Pod Network (172.16.1.0/16)
                      ↓
                BGP (port 1791)
                      ↓
         loxilb-peer DaemonSet (on each node)
                      ↓
              Direct to Pod IP
```

### 6. FULLNAT Load Balancing Mode

**Feature**: Source and destination NAT for HA compatibility and asymmetric routing

**Why FULLNAT for HA?**

In high-availability scenarios with connection state synchronization, FULLNAT mode is **mandatory** because:

1. **Return Traffic Symmetry**: Ensures responses flow through the same LoxiLB instance
2. **State Consistency**: Prevents connection tracking mismatches during failover
3. **Asymmetric Routing Prevention**: Backend pods always respond to LoxiLB, not directly to clients

**Configuration**:
```yaml
apiVersion: v1
kind: Service
metadata:
  name: tcp-lb-fullnat
  annotations:
    loxilb.io/lbmode: "fullnat"           # Enable FULLNAT mode
    loxilb.io/liveness: "yes"             # Enable health probes
    loxilb.io/probetype: "ping"           # Ping-based health checks
spec:
  externalTrafficPolicy: Local            # Direct routing to local endpoints
  loadBalancerClass: loxilb.io/loxilb
  type: LoadBalancer
  selector:
    app: backend
  ports:
    - port: 56002
      targetPort: 5001
```

**Traffic Flow with FULLNAT**:
```
Client (192.168.80.9) → VIP (20.20.20.1:56002)
         ↓
LoxiLB DNAT: 20.20.20.1:56002 → Pod IP (172.16.1.5:5001)
LoxiLB SNAT: Client IP → LoxiLB IP (192.168.80.252)
         ↓
Pod receives: Source=192.168.80.252, Dest=172.16.1.5:5001
         ↓
Pod responds to LoxiLB (not directly to client)
         ↓
LoxiLB reverse SNAT/DNAT
         ↓
Client receives: Source=20.20.20.1:56002
```

**Comparison with Default Mode**:
```yaml
# Default mode (NOT recommended for HA)
apiVersion: v1
kind: Service
metadata:
  name: tcp-lb-default
  annotations:
    loxilb.io/lbmode: "default"           # Default mode (DSR)
spec:
  externalTrafficPolicy: Local
  loadBalancerClass: loxilb.io/loxilb
  type: LoadBalancer
```

Default mode uses Direct Server Return (DSR), where backend pods respond directly to clients. This breaks HA connection state sync because:
- Backup LoxiLB never sees return traffic
- Connection state becomes incomplete
- Failover causes connection loss

### 7. Health Monitoring with Liveness Probes

**Feature**: Automatic endpoint health checking with multiple probe types

**Probe Types**:
- **ping**: ICMP echo requests (used in this scenario)
- **tcp**: TCP handshake verification
- **http**: HTTP GET requests with response code validation
- **https**: HTTPS GET requests with TLS validation

**Configuration**:
```yaml
apiVersion: v1
kind: Service
metadata:
  name: monitored-service
  annotations:
    loxilb.io/liveness: "yes"             # Enable health probes
    loxilb.io/probetype: "ping"           # Probe type
    loxilb.io/probeport: "3000"           # Port to probe (optional)
    loxilb.io/probereq: "health"          # HTTP path (for http/https probes)
    loxilb.io/proberesp: "ok"             # Expected response (for http/https)
    loxilb.io/proberetries: "3"           # Retry count before marking down
    loxilb.io/probetimeout: "5"           # Timeout in seconds
spec:
  type: LoadBalancer
  loadBalancerClass: loxilb.io/loxilb
```

**Monitoring Behavior**:
```bash
# Check endpoint health status
$ kubectl exec -n kube-system kube-loxilb-xxxxx -- \
  curl -sX GET http://192.168.80.252:11111/netlox/v1/config/endpoint/all

{
  "endpointAttr": [
    {
      "hostName": "tcp-fullnat-test",
      "name": "20.20.20.1:56002:tcp",
      "probeType": "ping",
      "probeReq": "",
      "probeResp": "",
      "period": 60,
      "retries": 3,
      "timeout": 5,
      "endpointIP": "172.16.1.5:5001",
      "state": "active"                    # Endpoint is healthy
    }
  ]
}

# Failed endpoint example (after pod deletion)
{
  "endpointIP": "172.16.1.5:5001",
  "state": "inactive",                     # Endpoint marked down
  "lastProbe": "2026-01-07T10:15:30Z",
  "failureReason": "probe timeout"
}
```

---

## Prerequisites

### Hardware Requirements

| Component | Specification | Purpose |
|-----------|--------------|---------|
| **Total VMs** | 6 virtual machines | Complete HA topology |
| **RAM per VM** | 3-4 GB | Kubernetes + LoxiLB workloads |
| **Total RAM** | 18-24 GB | Full environment |
| **CPU per VM** | 2 cores | Adequate performance |
| **Disk per VM** | 40 GB | OS + container images |
| **Network Adapters** | 2 per VM | Management + data plane separation |

### Software Requirements

| Software | Version | Notes |
|----------|---------|-------|
| **VirtualBox** | 6.1+ | With promiscuous mode support |
| **Vagrant** | 2.2+ | VM provisioning automation |
| **Host OS** | Ubuntu 22.04 | Tested configuration |
| **Guest OS** | Ubuntu 22.04 (bento/ubuntu-22.04) | All VMs |
| **Kubernetes** | 1.29.2 | Specific version required |
| **Calico CNI** | 3.26.0 | Specific version required |
| **Docker** | 20.10+ | LoxiLB container runtime |
| **StrongSwan** | 5.9+ | IPSec VPN implementation |

### Network Configuration

**VirtualBox Host-Only Networks**:
- **vboxnet1**: 192.168.80.0/24 (management network)
- **vboxnet2**: 192.168.90.0/24 (data plane network)

**Enable Promiscuous Mode**:
```bash
# Required for LoxiLB to receive traffic for VIPs
VBoxManage modifyvm <VM_NAME> --nicpromisc2 allow-all
```

### Knowledge Prerequisites

**Required Knowledge** (Advanced):
- ✅ **Kubernetes Architecture**: Pods, Services, DaemonSets, LoadBalancer type
- ✅ **Linux Networking**: IP routing, iptables, network namespaces, VTI interfaces
- ✅ **BGP Protocol**: AS numbers, BGP peering, route advertisement
- ✅ **IPSec VPN**: IKEv2, ESP, tunnel vs transport mode, VTI configuration
- ✅ **Load Balancing**: NAT, FULLNAT, DSR, connection tracking, health probes
- ✅ **High Availability**: Active-passive clustering, state synchronization, failover

**Recommended Knowledge**:
- 🔵 **eBPF**: Understanding of eBPF packet processing (LoxiLB uses eBPF)
- 🔵 **CNI Plugins**: Calico architecture, BGP integration, MTU tuning
- 🔵 **StrongSwan**: IPSec configuration files, charon daemon
- 🔵 **Docker Networking**: Host networking mode, privileged containers

**Learning Resources**:
- Kubernetes LoadBalancer Services: https://kubernetes.io/docs/concepts/services-networking/service/#loadbalancer
- Calico BGP: https://docs.tigera.io/calico/latest/networking/configuring/bgp
- VTI Interfaces: https://wiki.strongswan.org/projects/strongswan/wiki/RouteBasedVPN
- LoxiLB Documentation: https://www.loxilb.io/

---

## Deployment Architecture Summary

### Infrastructure Topology

```
┌─────────────────────────────────────────────────────────────────────┐
│                      6-Node Deployment Topology                      │
├─────────────────────────────────────────────────────────────────────┤
│                                                                       │
│  Management Network (192.168.80.0/24)                               │
│  ┌───────────────────────────────────────────────────────────────┐  │
│  │                                                                 │  │
│  │  ┌─────────────┐        ┌─────────────┐                       │  │
│  │  │   LoxiLB1   │        │   LoxiLB2   │                       │  │
│  │  │ .252:11111  │◄──────►│ .253:11111  │                       │  │
│  │  │  (MASTER)   │   HA   │  (BACKUP)   │                       │  │
│  │  └──────┬──────┘  Sync  └──────┬──────┘                       │  │
│  │         │                       │                               │  │
│  │         │      ┌────────────────┴─────────────┐               │  │
│  │         │      │                                │               │  │
│  │         │      │  ┌──────────────────────────┐ │               │  │
│  │         │      │  │  Kubernetes Master Node  │ │               │  │
│  │         │      │  │      192.168.80.250      │ │               │  │
│  │         │      │  │  - API Server            │ │               │  │
│  │         │      │  │  - etcd                  │ │               │  │
│  │         │      │  │  - Controller Manager    │ │               │  │
│  │         │      │  │  - Scheduler             │ │               │  │
│  │         │      │  │  - Calico Controller     │ │               │  │
│  │         │      │  │  - kube-loxilb           │ │               │  │
│  │         │      │  └──────────────────────────┘ │               │  │
│  │         │      │                                │               │  │
│  │         │      │  ┌─────────────┐  ┌─────────────┐           │  │
│  │         │      │  │   Worker1   │  │   Worker2   │           │  │
│  │         │      └─►│ .201        │  │ .202        │           │  │
│  │         │         │ - kubelet   │  │ - kubelet   │           │  │
│  │         │         │ - Calico    │  │ - Calico    │           │  │
│  │         │         │ - loxilb-   │  │ - loxilb-   │           │  │
│  │         │         │   peer      │  │   peer      │           │  │
│  │         │         └─────────────┘  └─────────────┘           │  │
│  │         │                                                       │  │
│  │         │         ┌─────────────┐                             │  │
│  │         └────────►│    Host     │                             │  │
│  │                   │  .9         │ ◄── Test Client             │  │
│  │                   └──────┬──────┘                             │  │
│  │                          │                                       │  │
│  └──────────────────────────┼───────────────────────────────────┘  │
│                             │                                        │
│  Data Plane Network (192.168.90.0/24)                              │
│  ┌──────────────────────────┼───────────────────────────────────┐  │
│  │                          │                                       │  │
│  │  ┌─────────────┐         │         ┌─────────────┐           │  │
│  │  │   LoxiLB1   │         │         │   LoxiLB2   │           │  │
│  │  │    .252     │         │         │    .253     │           │  │
│  │  └──────┬──────┘         │         └─────────────┘           │  │
│  │         │                │                                       │  │
│  │         │                │                                       │  │
│  │  ┌──────▼────────────────▼──────────────────────────┐         │  │
│  │  │         IPSec VPN Tunnel (vti100)                │         │  │
│  │  │  77.77.100.254/24 ◄────────────► 77.77.100.1/24 │         │  │
│  │  │                                                    │         │  │
│  │  │  Protocol: ESP                                    │         │  │
│  │  │  Encryption: AES-256                              │         │  │
│  │  │  Authentication: SHA-256                          │         │  │
│  │  │  Key Exchange: IKEv2                              │         │  │
│  │  └───────────────────────────────────────────────────┘         │  │
│  │                                                                   │  │
│  │  ┌─────────────────────────────────────────────────┐           │  │
│  │  │          BGP Peering Relationships               │           │  │
│  │  │                                                   │           │  │
│  │  │  loxilb-peer (AS 64511) ◄──────► Host (AS 64512)│           │  │
│  │  │  Port: 1791                Port: 179             │           │  │
│  │  │                                                   │           │  │
│  │  │  Advertised Routes:                              │           │  │
│  │  │  - 20.20.20.1/32 (VIP Pool)                      │           │  │
│  │  └─────────────────────────────────────────────────┘           │  │
│  │                                                                   │  │
│  └───────────────────────────────────────────────────────────────┘  │
│                                                                       │
│  Kubernetes Networks                                                 │
│  ┌───────────────────────────────────────────────────────────────┐  │
│  │  Pod Network (Calico):      172.16.1.0/16                     │  │
│  │  Service Network:            172.17.1.0/18                    │  │
│  │  LoadBalancer VIP Pool:      20.20.20.1/32                    │  │
│  │  Calico MTU:                 8900 (Jumbo Frames)              │  │
│  └───────────────────────────────────────────────────────────────┘  │
│                                                                       │
└─────────────────────────────────────────────────────────────────────┘
```

### Component Breakdown

#### 1. LoxiLB High Availability Cluster

**LoxiLB1 (Primary)**:
- **Management IP**: 192.168.80.252
- **Data Plane IP**: 192.168.90.252
- **API Port**: 11111
- **Cluster Role**: self=0 (primary instance)
- **HA Peer**: 192.168.80.253

**LoxiLB2 (Secondary)**:
- **Management IP**: 192.168.80.253
- **Data Plane IP**: 192.168.90.253
- **API Port**: 11111
- **Cluster Role**: cluster=192.168.80.252 (connects to primary)

**HA Heartbeat**:
```
LoxiLB1 ◄────── REST API (port 11111) ──────► LoxiLB2
        │                                       │
        ├─ State: MASTER/BACKUP                ├─ State: BACKUP/MASTER
        ├─ Connection Tracking Sync            ├─ Connection Tracking Sync
        └─ VIP Ownership                       └─ VIP Standby
```

#### 2. IPSec VPN Configuration

**Tunnel Endpoints**:
- **LoxiLB1 Outer IP**: 192.168.90.252
- **Host Outer IP**: 192.168.90.9
- **VTI Interface**: vti100 (key=100)
- **LoxiLB1 VTI IP**: 77.77.100.254/24
- **Host VTI IP**: 77.77.100.1/24

**IPSec Parameters**:
```
Encryption:      AES-256-CBC
Authentication:  HMAC-SHA-256
Key Exchange:    IKEv2
DH Group:        MODP-2048
Lifetime:        3600s (1 hour)
Rekey:           Auto
NAT Traversal:   Enabled
```

**Routing via VTI**:
```bash
# LoxiLB1 route to VIP via IPSec tunnel
ip route add 20.20.20.1/32 via 77.77.100.1 dev vti100

# Host route to VIP via IPSec tunnel
ip route add 20.20.20.1/32 via 77.77.100.254 dev vti100
```

#### 3. Kubernetes Cluster

**Master Node (192.168.80.250)**:
```
┌────────────────────────────────────────┐
│       Kubernetes Control Plane         │
├────────────────────────────────────────┤
│  - API Server (6443)                   │
│  - etcd (2379-2380)                    │
│  - Controller Manager                  │
│  - Scheduler                           │
│                                        │
│       Calico Components                │
│  - calico-kube-controllers             │
│  - calico-node (DaemonSet)             │
│                                        │
│       LoxiLB Integration               │
│  - kube-loxilb (DaemonSet)             │
│  - loxilb-peer (DaemonSet)             │
└────────────────────────────────────────┘
```

**Worker Nodes (192.168.80.201, 192.168.80.202)**:
```
┌────────────────────────────────────────┐
│         Kubernetes Worker Node         │
├────────────────────────────────────────┤
│  - kubelet                             │
│  - kube-proxy                          │
│  - Container Runtime (containerd)      │
│                                        │
│       Calico Components                │
│  - calico-node (DaemonSet pod)         │
│    * Felix (policy enforcement)        │
│    * BIRD (BGP daemon)                 │
│    * confd (config management)         │
│                                        │
│       LoxiLB Integration               │
│  - loxilb-peer (DaemonSet pod)         │
│    * BGP speaker (port 1791)           │
│    * goBGP server (port 50051)         │
│    * API server (port 11111)           │
│                                        │
│       Application Pods                 │
│  - Backend services                    │
│  - Test workloads                      │
└────────────────────────────────────────┘
```

#### 4. BGP Routing Topology

```
┌──────────────────────────────────────────────────────────────┐
│                    BGP Peering Topology                       │
├──────────────────────────────────────────────────────────────┤
│                                                                │
│                External BGP Peers (AS 64512)                  │
│                                                                │
│  ┌─────────────────┐            ┌─────────────────┐          │
│  │  Host BGP 1     │            │  Host BGP 2     │          │
│  │ 77.77.100.1:179 │            │ 77.77.101.1:179 │          │
│  └────────▲────────┘            └────────▲────────┘          │
│           │                              │                    │
│           │  eBGP Peering                │                    │
│           │  (AS 64511 ◄─► AS 64512)     │                    │
│           │                              │                    │
│  ┌────────┴──────────────────────────────┴────────┐          │
│  │                                                  │          │
│  │        kube-loxilb (AS 64511, Port 1791)        │          │
│  │                                                  │          │
│  │  Advertises:                                    │          │
│  │  - 20.20.20.1/32 (VIP for LoadBalancer svcs)   │          │
│  │                                                  │          │
│  └─────────────┬──────────────┬─────────────┘          │
│                │              │                          │
│       iBGP     │              │     iBGP                │
│                │              │                          │
│  ┌─────────────▼──┐    ┌──────▼──────────┐             │
│  │ loxilb-peer    │    │  loxilb-peer    │             │
│  │ (Worker1)      │    │  (Worker2)      │             │
│  │ Port 1791      │    │  Port 1791      │             │
│  └────────────────┘    └─────────────────┘             │
│                                                          │
│  Notes:                                                 │
│  - Port 1791 avoids conflict with Calico BGP (port 179)│
│  - kube-loxilb coordinates BGP advertisements           │
│  - loxilb-peer pods run goBGP speaker                   │
└──────────────────────────────────────────────────────────┘
```

#### 5. Traffic Flow Architecture

**External Client → Service Flow**:
```
┌─────────────────────────────────────────────────────────────┐
│                   End-to-End Traffic Flow                    │
├─────────────────────────────────────────────────────────────┤
│                                                               │
│  1. Client Request                                           │
│     Source: 192.168.80.9:54321                              │
│     Destination: 20.20.20.1:56002                           │
│     ↓                                                         │
│                                                               │
│  2. BGP Resolution (on Host)                                │
│     Next-hop: 77.77.100.254 (learned via BGP)               │
│     Interface: vti100 (IPSec tunnel)                        │
│     ↓                                                         │
│                                                               │
│  3. IPSec Encapsulation                                     │
│     Outer: 192.168.90.9 → 192.168.90.252                    │
│     Inner: 192.168.80.9 → 20.20.20.1                        │
│     Protocol: ESP (encrypted)                                │
│     ↓                                                         │
│                                                               │
│  4. LoxiLB1 Processing (MASTER)                             │
│     a. IPSec decapsulation                                   │
│     b. Load balancing decision (eBPF)                       │
│     c. FULLNAT transformation:                               │
│        DNAT: 20.20.20.1:56002 → 172.16.1.5:5001            │
│        SNAT: 192.168.80.9 → 192.168.80.252                  │
│     d. Connection tracking                                   │
│     e. State sync to LoxiLB2                                │
│     ↓                                                         │
│                                                               │
│  5. Pod Network Routing (Calico)                            │
│     Source: 192.168.80.252                                   │
│     Destination: 172.16.1.5:5001                            │
│     VXLAN tunnel to worker node                             │
│     ↓                                                         │
│                                                               │
│  6. Backend Pod Processing                                   │
│     Receives: 192.168.80.252 → 172.16.1.5:5001             │
│     Responds: 172.16.1.5:5001 → 192.168.80.252             │
│     ↓                                                         │
│                                                               │
│  7. Return Path through LoxiLB1                             │
│     a. Reverse SNAT/DNAT                                    │
│     b. IPSec encapsulation                                   │
│     c. Send to client via vti100                            │
│     ↓                                                         │
│                                                               │
│  8. Client Receives Response                                │
│     Source: 20.20.20.1:56002                                │
│     Destination: 192.168.80.9:54321                         │
│                                                               │
└─────────────────────────────────────────────────────────────┘
```

**Failover Scenario Flow**:
```
┌─────────────────────────────────────────────────────────────┐
│              HA Failover Traffic Flow                        │
├─────────────────────────────────────────────────────────────┤
│                                                               │
│  1. Normal State (LoxiLB1 = MASTER)                         │
│     Client → LoxiLB1 (MASTER) → Pod                         │
│     Connection state synced to LoxiLB2 (BACKUP)             │
│     ↓                                                         │
│                                                               │
│  2. Failure Detection                                        │
│     LoxiLB2 detects LoxiLB1 heartbeat timeout               │
│     Timeout: 5 seconds                                       │
│     ↓                                                         │
│                                                               │
│  3. Master Promotion                                         │
│     LoxiLB2 state: BACKUP → MASTER                          │
│     VIP ownership: LoxiLB2 takes 20.20.20.1                 │
│     Gratuitous ARP sent for VIP                             │
│     ↓                                                         │
│                                                               │
│  4. Traffic Redirection                                      │
│     New connections → LoxiLB2                                │
│     Existing connections: Continue using synced state        │
│     Zero packet loss for established flows                   │
│     ↓                                                         │
│                                                               │
│  5. LoxiLB1 Recovery                                        │
│     LoxiLB1 restarts → detects LoxiLB2 is MASTER            │
│     LoxiLB1 enters BACKUP mode                              │
│     State sync resumed: LoxiLB2 → LoxiLB1                   │
│     ↓                                                         │
│                                                               │
│  6. Steady State Restored                                    │
│     LoxiLB2 = MASTER (active)                                │
│     LoxiLB1 = BACKUP (standby)                              │
│     Full HA protection maintained                            │
│                                                               │
└─────────────────────────────────────────────────────────────┘
```

---

## What's Next

This Part 1 has provided a comprehensive overview of the k8s-calico-ipsec-ha scenario, covering:
- ✅ Executive summary and architecture highlights
- ✅ Use cases and real-world applications
- ✅ Detailed feature explanations with examples
- ✅ Prerequisites and knowledge requirements
- ✅ Complete deployment architecture breakdown

### Upcoming Documentation Parts

**Part 2: Network Topology and Design** (Coming Next)
- Detailed network diagrams with IP addressing
- VTI interface architecture deep dive
- BGP peering topology and route propagation
- Calico CNI integration patterns
- Troubleshooting network connectivity issues

**Part 3: Configuration Procedures**
- Step-by-step VM deployment with Vagrant
- LoxiLB container configuration
- IPSec VPN setup with StrongSwan
- Kubernetes cluster initialization
- Calico CNI installation and tuning
- kube-loxilb and loxilb-peer deployment

**Part 4: Service Deployment and Load Balancing**
- LoadBalancer service manifests
- FULLNAT vs Default mode selection
- Health probe configuration
- Multi-protocol support (TCP, SCTP)
- Traffic policy tuning

**Part 5: Validation and Testing**
- HA failover testing procedures
- Connection state sync verification
- BGP route advertisement validation
- IPSec tunnel health checks
- Performance benchmarking

**Part 6: Troubleshooting Guide**
- Common failure scenarios and resolutions
- HA state machine issues
- IPSec tunnel debugging
- BGP peering failures
- Calico integration problems
- Log analysis and debugging tools

**Part 7: Advanced Configuration and Optimization**
- Custom BGP policies
- Advanced IPSec parameters
- Performance tuning (MTU, eBPF)
- Security hardening
- Monitoring and metrics integration

**Part 8: Reference and Appendix**
- Complete configuration file reference
- API endpoint documentation
- CLI command reference
- Performance benchmarks and metrics
- Glossary of terms

---

## Document Metadata

```yaml
# WeKnora Knowledge Base Metadata
knowledge_base_id: "loxilb-cicd-kb"
document_id: "k8s-calico-ipsec-ha-part1"
category: "complex-scenarios"
complexity: "advanced"
deployment_mode: "external"
github_url: "https://github.com/loxilb-io/loxilb/tree/main/cicd/k8s-calico-ipsec-ha"
k8s_distribution: "Generic Kubernetes (kubeadm)"
protocols: ["TCP", "UDP", "SCTP", "BGP", "IPSec"]
kb_type: "User/Operator KB (Document)"
retrieval_threshold: "0.7"
chunk_size: "800"
tags:
  - "high-availability"
  - "ipsec-vpn"
  - "bgp-routing"
  - "calico-cni"
  - "kubernetes-loadbalancer"
  - "fullnat"
  - "connection-sync"
  - "strongswan"
search_keywords:
  - "loxilb high availability"
  - "kubernetes ipsec vpn"
  - "calico bgp integration"
  - "vti tunnel interface"
  - "fullnat load balancing"
  - "ha failover testing"
  - "strongswan kubernetes"
related_scenarios:
  - "k3s-calico-dual-stack"
  - "k8s-calico-ipsec-ha"
  - "k3s-flannel-multus"
estimated_reading_time: "45 minutes"
document_size: "~35KB"
code_examples: 25
diagrams: 7
```

---

## Quick Reference Card

### Essential Commands

```bash
# Check HA state
curl http://192.168.80.252:11111/netlox/v1/config/cistate/all

# Verify connection sync
curl http://192.168.80.252:11111/netlox/v1/config/conntrack/all | grep est
curl http://192.168.80.253:11111/netlox/v1/config/conntrack/all | grep est

# Check IPSec tunnel status
docker exec loxilb ipsec status

# Verify BGP peering
kubectl exec -n kube-system loxilb-peer-xxxxx -- gobgp neighbor

# Test service connectivity
curl 20.20.20.1:56002

# Trigger HA failover
vagrant ssh llb1 -c 'sudo docker restart loxilb'
```

### Key IP Addresses

| Component | Management IP | Data Plane IP | VTI IP |
|-----------|--------------|---------------|---------|
| LoxiLB1 | 192.168.80.252 | 192.168.90.252 | 77.77.100.254 |
| LoxiLB2 | 192.168.80.253 | 192.168.90.253 | - |
| Master | 192.168.80.250 | - | - |
| Worker1 | 192.168.80.201 | - | - |
| Worker2 | 192.168.80.202 | - | - |
| Host | 192.168.80.9 | 192.168.90.9 | 77.77.100.1 |
| VIP Pool | 20.20.20.1/32 | - | - |

### Critical Configuration Parameters

```yaml
BGP:
  local_as: 64511
  peer_as: 64512
  bgp_port: 1791          # MUST differ from Calico (179)

IPSec:
  tunnel_key: 100
  encryption: AES-256
  authentication: SHA-256

HA:
  mode: active-passive
  state_sync: enabled
  failover_time: < 5s

Calico:
  mtu: 8900               # Jumbo frames
  bgp_port: 179           # Default
  pod_cidr: 172.16.1.0/16
```

---

**Next**: [Part 2: Network Topology and Design →](k8s-calico-ipsec-ha_part2_network.md)
