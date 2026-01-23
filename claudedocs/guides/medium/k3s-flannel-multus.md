# K3s with Multus CNI and LoxiLB - Part 1: Overview and Introduction

**Document Series**: K3s-Flannel-Multus Complete Configuration Guide
**Part**: 1 of 7 - Overview and Introduction
**Complexity Level**: Medium
**Last Updated**: 2025-01-07

---

## Executive Summary

This comprehensive guide provides detailed configuration procedures for deploying a Kubernetes K3s cluster with Multus CNI and external LoxiLB load balancer. The implementation demonstrates advanced multi-network attachment capabilities, enabling pods to connect to multiple networks simultaneously—a critical requirement for telecommunications, 5G, and enterprise applications requiring network segmentation.

The architecture showcases enterprise-grade multi-homing patterns suitable for modern cloud-native applications requiring:

- **Telecommunications Infrastructure**: 5G networks requiring SCTP multi-homing for signaling reliability
- **Network Function Virtualization (NFV)**: Virtual network functions requiring dedicated management and data plane networks
- **Edge Computing**: Applications requiring separate networks for control, data, and management traffic
- **Multi-Tenant Environments**: Workloads requiring network isolation and dedicated connectivity

### Key Deployment Characteristics

| Characteristic | Value | Description |
|---|---|---|
| **Kubernetes Distribution** | K3s v1.22.9+k3s1 | Lightweight Kubernetes optimized for edge and IoT |
| **Primary CNI** | Flannel | Default pod networking with VXLAN overlay |
| **Secondary CNI** | Multus v3.6 | Meta-CNI enabling multiple network attachments |
| **Additional Networks** | MACVLAN | Layer 2 network attachment for secondary interfaces |
| **Load Balancer** | LoxiLB Enterprise (External) | eBPF-based L4 load balancer with multi-network support |
| **Key Feature** | SCTP Multi-Homing | Multiple IP addresses per SCTP association for high availability |
| **Load Balancing Modes** | One-Arm, FULLNAT | Client IP preservation and SCTP multi-homing support |
| **Orchestration** | Vagrant Multi-VM | Automated infrastructure provisioning |

### Architecture Highlights

- **Multi-Network Pod Attachment**: Pods can attach to both Flannel (default) and MACVLAN (secondary) networks simultaneously
- **SCTP Multi-Homing Load Balancing**: LoxiLB exposes SCTP services with multiple VIPs across different networks for redundancy
- **Multiple IP Pool Selection**: kube-loxilb allocates VIPs from different IP pools (defaultPool, pool2, pool3) based on service annotations
- **Flexible Network Segmentation**: Primary network (Flannel) for Kubernetes traffic, secondary networks (MACVLAN) for application-specific connectivity
- **Production-Ready NFV**: Demonstrates patterns used in real-world telecommunications and NFV deployments

---

## 1. Introduction

### 1.1 Purpose and Scope

This document provides comprehensive configuration guidance for implementing a Kubernetes environment with Multus CNI multi-network capabilities and external LoxiLB load balancer. The guide covers:

- Multi-VM infrastructure provisioning with Vagrant
- K3s cluster installation with Flannel CNI
- Multus CNI deployment for multi-network attachment
- MACVLAN network configuration for secondary interfaces
- External LoxiLB load balancer deployment with multi-network awareness
- Service exposure via multiple VIPs for SCTP multi-homing
- Validation procedures for multi-network connectivity
- Troubleshooting techniques for Multus and multi-homing scenarios

### 1.2 Target Audience

This guide is intended for:

- **Network Engineers**: Designing multi-network Kubernetes architectures
- **Kubernetes Administrators**: Managing K3s clusters with Multus CNI
- **NFV Engineers**: Deploying virtual network functions requiring multiple network planes
- **Telecommunications Engineers**: Implementing 5G infrastructure with SCTP multi-homing requirements
- **DevOps Engineers**: Operating cloud-native applications with network segmentation needs
- **System Architects**: Evaluating LoxiLB for multi-network load balancing use cases

### 1.3 What is Multus CNI?

**Multus CNI** is a meta-CNI plugin that enables attaching multiple network interfaces to Kubernetes pods. While Kubernetes natively supports only a single network interface per pod (managed by a single CNI plugin), Multus allows pods to have multiple interfaces attached to different networks.

**Key Multus Concepts**:

- **Default Network**: Primary network (Flannel in this deployment) for Kubernetes cluster communication
- **Additional Networks**: Secondary networks (MACVLAN in this deployment) for application-specific connectivity
- **NetworkAttachmentDefinition (NAD)**: Custom Resource Definition (CRD) specifying secondary network configurations
- **Pod Annotations**: `k8s.v1.cni.cncf.io/networks` annotation specifies which additional networks to attach

**Why Multus?**

Traditional Kubernetes networking assumes a single, flat network for all pod communication. However, many enterprise and telco applications require:

1. **Network Segmentation**: Separate networks for management, control plane, and data plane traffic
2. **Performance**: Direct hardware access via SR-IOV or MACVLAN for high-throughput workloads
3. **Compliance**: Regulatory requirements mandating network isolation
4. **Multi-Homing**: Multiple network paths for redundancy (critical for SCTP signaling)

**Multus Architecture**:
```
┌─────────────────────────────────────────────────────────────┐
│                        Kubernetes Pod                        │
│                                                              │
│  ┌────────────┐  ┌────────────┐  ┌────────────┐           │
│  │  eth0      │  │  net1      │  │  net2      │           │
│  │  (Flannel) │  │  (MACVLAN) │  │  (MACVLAN) │           │
│  │  10.42.x.x │  │  4.0.6.x   │  │  4.0.7.x   │           │
│  └─────┬──────┘  └─────┬──────┘  └─────┬──────┘           │
└────────┼───────────────┼───────────────┼──────────────────┘
         │               │               │
         │               │               │
    ┌────▼─────┐    ┌───▼────┐     ┌───▼────┐
    │ Flannel  │    │MACVLAN1│     │MACVLAN2│
    │  CNI     │    │  CNI   │     │  CNI   │
    └──────────┘    └────────┘     └────────┘
         │               │               │
    Kubernetes      Secondary      Secondary
    Cluster         Network 1      Network 2
    Network         (4.0.6.0/24)   (4.0.7.0/24)
```

### 1.4 SCTP Multi-Homing Overview

**Stream Control Transmission Protocol (SCTP)** is a transport-layer protocol (like TCP and UDP) with built-in multi-homing support. Multi-homing allows a single SCTP association to use multiple IP addresses, providing path redundancy and failover capabilities.

**Why SCTP Multi-Homing Matters**:

In telecommunications networks (especially 5G), signaling protocols use SCTP for:
- **High Availability**: Automatic failover if one network path fails
- **Load Distribution**: Traffic can be distributed across multiple paths
- **Network Resilience**: Critical signaling remains operational even during network failures

**SCTP Multi-Homing with LoxiLB**:

This deployment demonstrates LoxiLB's unique capability to expose SCTP services with multiple VIPs from different IP pools:

```
Client initiates SCTP association to service:

Primary Path:    Client ←→ VIP1 (4.0.5.2)  ←→ LoxiLB ←→ Pod (4.0.6.x)
Secondary Path:  Client ←→ VIP2 (4.0.4.1)  ←→ LoxiLB ←→ Pod (4.0.6.x)
Tertiary Path:   Client ←→ VIP3 (4.0.3.1)  ←→ LoxiLB ←→ Pod (4.0.6.x)

All three VIPs point to the same backend pod, providing path diversity.
SCTP protocol handles failover automatically if any path becomes unavailable.
```

**Key Configuration**:
```yaml
# Service annotation for multi-homing
annotations:
  loxilb.io/poolSelectSecondary: "pool2,pool3"
  loxilb.io/multus-nets: macvlan1,macvlan2

# This instructs kube-loxilb to allocate VIPs from:
# - defaultPool (4.0.5.2/32) - Primary VIP
# - pool2 (4.0.4.1/24) - Secondary VIP
# - pool3 (4.0.3.1/24) - Tertiary VIP
```

### 1.5 Prerequisites

Before proceeding with this deployment, ensure the following prerequisites are met:

#### Software Requirements

| Software | Minimum Version | Recommended | Purpose |
|---|---|---|---|
| **Vagrant** | 2.2.0 | 2.3.0+ | VM orchestration |
| **VirtualBox** | 6.0 | 7.0+ | Virtualization provider |
| **Host OS** | Ubuntu 20.04, macOS 11+ | Ubuntu 22.04 | Development environment |
| **Available RAM** | 12 GB | 16 GB+ | VM resource allocation |
| **Available Disk** | 30 GB | 50 GB+ | VM storage |
| **Git** | 2.0+ | Latest | Repository access |

**VM Resource Allocation**:
- **Bastion VM**: 2 GB RAM, 2 vCPUs (test client)
- **LoxiLB VM**: 6 GB RAM, 4 vCPUs (load balancer, highest resource requirements)
- **Master VM**: 4 GB RAM, 4 vCPUs (K3s control plane + worker)

**Total Requirements**: 12 GB RAM, 10 vCPUs

#### Knowledge Requirements

**Essential**:
- Kubernetes concepts (pods, services, deployments)
- Basic CNI understanding (how pods get IP addresses)
- Linux networking fundamentals (interfaces, routing, bridges)
- Container concepts (Docker, namespaces)

**Recommended**:
- Multus CNI architecture and NetworkAttachmentDefinitions
- MACVLAN networking mode
- SCTP protocol basics and multi-homing concepts
- Load balancing concepts (L4, NAT modes)

**Advanced** (helpful but not required):
- eBPF programming concepts
- Kubernetes operator patterns
- Vagrant and VirtualBox internals

#### Network Requirements

**No External Network Required**: This deployment is fully self-contained within Vagrant private networks. No internet-accessible IP addresses or external routing configuration needed.

**Private Network Allocations**:
- `192.168.80.0/24` - K3s management network
- `4.0.5.0/24` - External network for bastion and default VIP pool
- `4.0.6.0/24` - MACVLAN network (macvlan1) for pod secondary interfaces
- `4.0.3.0/24` - Secondary VIP pool (pool3) for SCTP multi-homing
- `4.0.4.0/24` - Secondary VIP pool (pool2) for SCTP multi-homing

**Port Requirements**:
- TCP 6443 - K3s API server
- TCP 11111 - LoxiLB API
- TCP 55002 - Example service port (HTTP)
- SCTP 55002 - Example SCTP service port
- UDP 8472 - Flannel VXLAN overlay

---

## 2. Use Cases and Applications

### 2.1 Telecommunications / 5G Networks

**Scenario**: 5G Core Network Functions (NFs) requiring SCTP signaling with multi-homing

**Requirements**:
- SCTP protocol support for 3GPP signaling interfaces (N2, N4, S6a)
- Multi-homing for signaling path redundancy
- Separate networks for management plane and user plane
- High availability with automatic failover

**How This Deployment Addresses It**:
```yaml
# 5G AMF (Access and Mobility Management Function) pod
apiVersion: v1
kind: Pod
metadata:
  name: amf-nf
  annotations:
    k8s.v1.cni.cncf.io/networks: macvlan-n2-network  # N2 interface
spec:
  containers:
  - name: amf
    image: 5g-amf:latest

---
# Service with SCTP multi-homing for N2 interface
apiVersion: v1
kind: Service
metadata:
  name: amf-n2-service
  annotations:
    loxilb.io/poolSelectSecondary: "n2-pool-site1,n2-pool-site2"
    loxilb.io/multus-nets: macvlan-n2-network
spec:
  type: LoadBalancer
  ports:
  - port: 38412
    protocol: SCTP  # N2 uses SCTP
```

**Benefits**:
- Automatic SCTP failover if one signaling path fails
- Network isolation between control plane (Flannel) and user plane (MACVLAN)
- Standards-compliant 3GPP deployment patterns

### 2.2 Network Function Virtualization (NFV)

**Scenario**: Virtual Network Functions (VNFs) requiring dedicated management and data plane networks

**Requirements**:
- Management network for orchestration and monitoring (Flannel)
- Data plane network for high-throughput traffic processing (MACVLAN with SR-IOV)
- Network isolation for security and performance
- Flexibility to attach VNFs to multiple customer networks

**How This Deployment Addresses It**:
```yaml
# VNF pod with management and data plane interfaces
apiVersion: v1
kind: Pod
metadata:
  name: vnf-firewall
  annotations:
    k8s.v1.cni.cncf.io/networks: '[
      {"name": "macvlan-dataplane1", "interface": "datanet0"},
      {"name": "macvlan-dataplane2", "interface": "datanet1"}
    ]'
spec:
  containers:
  - name: firewall
    image: vnf-firewall:latest
    # eth0 = management (Flannel)
    # datanet0 = customer A traffic (MACVLAN)
    # datanet1 = customer B traffic (MACVLAN)
```

**Benefits**:
- Clear separation of management and data plane traffic
- High performance data plane with MACVLAN (no encapsulation overhead)
- Multi-tenancy support with network isolation

### 2.3 Edge Computing and IoT

**Scenario**: Edge applications requiring local network connectivity and cloud management

**Requirements**:
- Cloud management network for Kubernetes orchestration
- Local edge network for IoT device communication
- Low latency for edge processing
- Secure isolation between management and device networks

**How This Deployment Addresses It**:
```yaml
# Edge AI inference service
apiVersion: v1
kind: Pod
metadata:
  name: edge-ai-inference
  annotations:
    k8s.v1.cni.cncf.io/networks: macvlan-iot-network
spec:
  containers:
  - name: inference
    image: edge-ai:latest
    # eth0 = cloud management (Flannel, internet-routable)
    # net1 = local IoT devices (MACVLAN, edge network 192.168.1.0/24)
```

**Benefits**:
- IoT traffic stays on local network (low latency, no cloud routing)
- Management traffic isolated from device traffic
- Scalable edge deployment pattern

### 2.4 Multi-Tenant Enterprise Environments

**Scenario**: Shared Kubernetes cluster serving multiple tenants with network isolation requirements

**Requirements**:
- Tenant A and Tenant B must have isolated networks
- Shared Kubernetes management plane
- Compliance requirements for network segmentation
- Flexible network policies per tenant

**How This Deployment Addresses It**:
```yaml
# Tenant A workload
apiVersion: v1
kind: Pod
metadata:
  name: tenant-a-app
  namespace: tenant-a
  annotations:
    k8s.v1.cni.cncf.io/networks: macvlan-tenant-a
spec:
  containers:
  - name: app
    image: tenant-a-app:latest

---
# Tenant B workload (separate MACVLAN network)
apiVersion: v1
kind: Pod
metadata:
  name: tenant-b-app
  namespace: tenant-b
  annotations:
    k8s.v1.cni.cncf.io/networks: macvlan-tenant-b
spec:
  containers:
  - name: app
    image: tenant-b-app:latest
```

**Benefits**:
- Layer 2 isolation between tenants
- Shared Kubernetes infrastructure (cost-effective)
- Compliance-friendly network segmentation

---

## 3. Key Features Demonstrated

### 3.1 Multi-Network Pod Attachment

**Feature**: Pods simultaneously connected to multiple networks via Multus CNI

**Technical Implementation**:
- **Primary Network** (eth0): Flannel overlay network (10.42.0.0/16) for Kubernetes cluster communication
- **Secondary Network** (net1): MACVLAN bridge mode (4.0.6.0/24) attached to host eth2

**Configuration**:
```yaml
# NetworkAttachmentDefinition (NAD) for MACVLAN
apiVersion: "k8s.cni.cncf.io/v1"
kind: NetworkAttachmentDefinition
metadata:
  name: macvlan1
spec:
  config: '{
    "cniVersion": "0.3.1",
    "type": "macvlan",
    "master": "eth2",         # Host interface to attach
    "mode": "bridge",         # MACVLAN bridge mode
    "ipam": {
      "type": "host-local",
      "ranges": [
        [{
          "subnet": "4.0.6.0/24",
          "rangeStart": "4.0.6.3",
          "rangeEnd": "4.0.6.100",
          "gateway": "4.0.6.149"  # LoxiLB's IP on this network
        }]
      ]
    }
  }'

---
# Pod using both networks
apiVersion: v1
kind: Pod
metadata:
  name: pod-01
  annotations:
    k8s.v1.cni.cncf.io/networks: macvlan1  # Attach to secondary network
spec:
  containers:
  - name: nginx
    image: ghcr.io/loxilb-io/nginx:stable
```

**Pod Network Interfaces After Deployment**:
```bash
# Inside pod-01
ip addr show

# eth0: Flannel network (default Kubernetes networking)
2: eth0@if5: <BROADCAST,MULTICAST,UP,LOWER_UP> mtu 1450
    inet 10.42.0.5/24 brd 10.42.0.255 scope global eth0

# net1: MACVLAN network (secondary interface)
3: net1@if2: <BROADCAST,MULTICAST,UP,LOWER_UP> mtu 1500
    inet 4.0.6.10/24 brd 4.0.6.255 scope global net1
```

**Traffic Routing**:
- **Kubernetes Services**: Use eth0 (Flannel network)
- **Application-Specific Traffic**: Use net1 (MACVLAN network)
- **Default Gateway**: Depends on pod route configuration

### 3.2 SCTP Multi-Homing Load Balancing

**Feature**: SCTP service exposed via multiple VIPs from different IP pools for path redundancy

**Technical Implementation**:
- **Primary VIP**: Allocated from defaultPool (4.0.5.2/32)
- **Secondary VIP**: Allocated from pool2 (4.0.4.1/24)
- **Tertiary VIP**: Allocated from pool3 (4.0.3.1/24)
- **Backend**: Single pod with MACVLAN interface (4.0.6.x)

**Configuration**:
```yaml
# kube-loxilb deployment with multiple IP pools
args:
- --loxiURL=http://4.0.6.149:11111
- --cidrPools=defaultPool=4.0.5.2/32,pool2=4.0.4.1/24,pool3=4.0.3.1/24

---
# SCTP service with multi-homing annotation
apiVersion: v1
kind: Service
metadata:
  name: multus-sctp-service
  annotations:
    loxilb.io/poolSelectSecondary: "pool2,pool3"  # Allocate from multiple pools
    loxilb.io/multus-nets: macvlan1,macvlan2
    loxilb.io/lbmode: "fullnat"
spec:
  externalTrafficPolicy: Local
  loadBalancerClass: loxilb.io/loxilb
  selector:
    app: sctp-pod-01
  ports:
  - port: 55002
    protocol: SCTP
    targetPort: 9999
  type: LoadBalancer
```

**Service Status After Deployment**:
```bash
kubectl get svc multus-sctp-service

NAME                   TYPE           CLUSTER-IP      EXTERNAL-IP                           PORT(S)
multus-sctp-service    LoadBalancer   10.43.123.45    4.0.5.2,4.0.4.1,4.0.3.1              55002:31234/SCTP
```

**Client SCTP Association**:
```bash
# Client connects to SCTP service with multi-homing
sctp_darn -H 0.0.0.0 -h 4.0.5.2 -p 55002 -s

# SCTP stack receives multiple peer addresses:
New connection, peer addresses:
4.0.5.2:55002   # Primary path
4.0.4.1:55002   # Secondary path (automatic failover)
4.0.3.1:55002   # Tertiary path (additional redundancy)
```

**Why This Matters**:
- If primary path (4.0.5.2) fails, SCTP automatically switches to secondary (4.0.4.1)
- No manual intervention required
- Transparent to application layer
- Critical for telecommunications signaling reliability

### 3.3 Multus-Aware Load Balancing

**Feature**: LoxiLB intelligently selects backend pod IPs from correct network based on service annotations

**Technical Implementation**:
- **Service Annotation**: `loxilb.io/multus-nets: macvlan1,macvlan2` instructs kube-loxilb which networks to use for backend selection
- **Backend Selection Logic**: kube-loxilb queries pod's MACVLAN IPs (not Flannel IPs) and programs LoxiLB accordingly
- **Traffic Path**: VIP → LoxiLB → Pod's MACVLAN IP (4.0.6.x), not Flannel IP (10.42.x.x)

**Without Multus-Aware Load Balancing** (incorrect):
```
Client → VIP (4.0.5.2) → LoxiLB → Pod Flannel IP (10.42.0.5)
                                      ↓
                                   UNREACHABLE from 4.0.x.x networks
```

**With Multus-Aware Load Balancing** (correct):
```
Client → VIP (4.0.5.2) → LoxiLB → Pod MACVLAN IP (4.0.6.10)
                                      ↓
                                   REACHABLE on 4.0.6.0/24 network
```

**Verification**:
```bash
# Check LoxiLB endpoint programming
docker exec -i loxilb loxicmd get ep -o wide

# Expected output shows MACVLAN IPs, not Flannel IPs:
| EXTERNAL-IP | PORT  | PROTOCOL | ENDPOINT-IP | TARGET-PORT | STATE  |
|-------------|-------|----------|-------------|-------------|--------|
| 4.0.5.2     | 55002 | TCP      | 4.0.6.10    | 80          | active |
```

### 3.4 Flexible Load Balancing Modes

**Feature**: Support for both one-arm (client IP preservation) and FULLNAT (multi-homing) modes

**One-Arm Mode** (TCP service):
```yaml
annotations:
  loxilb.io/lbmode: "onearm"
  loxilb.io/multus-nets: macvlan1,macvlan2
spec:
  externalTrafficPolicy: Local  # Required for one-arm mode
```

**Characteristics**:
- Client source IP preserved
- Pod sees real client IP in logs/metrics
- Useful for authentication, logging, rate limiting
- Lower performance than FULLNAT (asymmetric routing)

**FULLNAT Mode** (SCTP service):
```yaml
annotations:
  loxilb.io/lbmode: "fullnat"
  loxilb.io/poolSelectSecondary: "pool2,pool3"
```

**Characteristics**:
- Client source IP replaced with LoxiLB IP
- Pod sees LoxiLB as client
- Higher performance (symmetric routing)
- Required for SCTP multi-homing (multiple VIPs need consistent NAT)

---

## 4. Deployment Architecture Summary

### 4.1 Three-VM Topology

```
┌──────────────┐         ┌───────────────┐         ┌──────────────┐
│  Bastion VM  │         │   LoxiLB VM   │         │  Master VM   │
│  (Client)    │◄────────┤(Load Balancer)│◄────────┤  (K3s Node)  │
│              │         │               │         │              │
│ 4.0.5.3      │         │ 4.0.5.2       │         │ 192.168.80.10│
│              │         │ 4.0.6.149     │         │ 4.0.6.150    │
│ SCTP Tools   │         │ LoxiLB        │         │ K3s + Multus │
│ curl         │         │ Container     │         │ + Flannel    │
└──────────────┘         └───────────────┘         └──────────────┘
       │                         │                         │
       │                         │                         │
       └─────────────────────────┴─────────────────────────┘
                4.0.5.0/24 (External Network)
                4.0.6.0/24 (MACVLAN Network)
                192.168.80.0/24 (Management Network)
```

### 4.2 Network Planes

**Management Plane** (192.168.80.0/24):
- K3s API server communication
- kube-loxilb ↔ LoxiLB API communication
- Cluster orchestration traffic

**Service Plane** (4.0.5.0/24):
- Default VIP pool for LoadBalancer services
- Bastion client connectivity
- Primary SCTP path

**Data Plane** (4.0.6.0/24):
- Pod secondary interfaces via MACVLAN
- Backend endpoints for load balancing
- Direct L2 connectivity (no overlay)

**Additional Pools** (4.0.3.0/24, 4.0.4.0/24):
- Secondary and tertiary VIP pools
- SCTP multi-homing paths
- Redundancy and failover

### 4.3 Component Responsibilities

| Component | VM | Primary Function | Key Software |
|---|---|---|---|
| **Test Client** | Bastion | Service validation and SCTP testing | curl, sctp_darn |
| **Load Balancer** | LoxiLB | L4 load balancing with multi-network support | LoxiLB container, Docker |
| **K3s Control Plane** | Master | Kubernetes API, controller manager, scheduler | K3s server |
| **K3s Worker** | Master | Run application workloads (pods) | K3s agent, Flannel, Multus |
| **CNI Primary** | Master | Default pod networking (overlay) | Flannel VXLAN |
| **CNI Secondary** | Master | Additional pod interfaces | Multus + MACVLAN |
| **LB Operator** | Master | Sync K8s services → LoxiLB rules | kube-loxilb |

---

# K3s with Multus CNI and LoxiLB - Part 2: Network Topology and Architecture

**Document Series**: K3s-Flannel-Multus Complete Configuration Guide
**Part**: 2 of 7 - Network Topology and Architecture
**Complexity Level**: Medium
**Last Updated**: 2025-01-07

---

## 1. Physical and Logical Topology

### 1.1 High-Level Architecture

```
┌─────────────────────────────────────────────────────────────────────────────────┐
│                    K3s-Flannel-Multus Multi-Network Environment                  │
│                                                                                  │
│  ┌──────────────┐         ┌────────────────┐         ┌────────────────────────┐│
│  │ Bastion VM   │         │   LoxiLB VM    │         │    Master VM           ││
│  │ (Test Client)│         │ (Load Balancer)│         │ (K3s Control + Worker) ││
│  ├──────────────┤         ├────────────────┤         ├────────────────────────┤│
│  │ Ubuntu 20.04 │         │  Ubuntu 20.04  │         │    Ubuntu 20.04        ││
│  │ 2GB RAM      │         │  6GB RAM       │         │    4GB RAM             ││
│  │ 2 vCPU       │         │  4 vCPU        │         │    4 vCPU              ││
│  │              │         │                │         │                        ││
│  │ Networks:    │         │ Networks:      │         │ Networks:              ││
│  │ eth1: 4.0.5.3│◄────┐   │ eth1: 4.0.5.2  │   ┌────▶│ eth1: 192.168.80.10    ││
│  │              │     │   │ eth2: 4.0.6.149│◄──┤     │ eth2: 4.0.6.150        ││
│  │              │     │   │                │   │     │                        ││
│  │ Tools:       │     │   │ Software:      │   │     │ K3s Components:        ││
│  │ - curl       │     │   │ - Docker       │   │     │ - API Server           ││
│  │ - sctp_darn  │     │   │ - LoxiLB       │   │     │ - Controller Manager   ││
│  │ - lksctp     │     │   │   Container    │   │     │ - Scheduler            ││
│  │              │     │   │                │   │     │ - Flannel CNI          ││
│  │              │     │   │                │   │     │ - Multus CNI           ││
│  │              │     │   │                │   │     │ - kube-loxilb          ││
│  └──────────────┘     │   └────────────────┘   │     └────────────────────────┘│
│         │             │           │            │                │               │
│         │             │           ▼            │                ▼               │
│         │             │  ┌────────────────┐   │      ┌─────────────────────┐  │
│         │             │  │ LoxiLB Rules:  │   │      │ Pods with Multus:   │  │
│         │             │  │ - TCP: 55002   │   │      │                     │  │
│         │             │  │ - SCTP: 55002  │   │      │ ┌─────────────────┐ │  │
│         │             │  │ Multi-homing:  │   │      │ │  pod-01         │ │  │
│         │             │  │ - 4.0.5.2      │   │      │ │  eth0: 10.42.x.x│ │  │
│         │             │  │ - 4.0.4.1      │   │      │ │  net1: 4.0.6.10 │ │  │
│         │             │  │ - 4.0.3.1      │   │      │ └─────────────────┘ │  │
│         │             │  └────────────────┘   │      │                     │  │
│         │             │                       │      │ ┌─────────────────┐ │  │
│         │             └───────────────────────┘      │ │  sctp-pod-01    │ │  │
│         │                                            │ │  eth0: 10.42.x.x│ │  │
│         │                                            │ │  net1: 4.0.6.11 │ │  │
│         │                                            │ └─────────────────┘ │  │
│         │                                            └─────────────────────┘  │
│         │                                                                     │
│  Network Segments:                                                            │
│  ╔══════════════════════════════════════════════════════════════════════════╗│
│  ║ Management Network (eth1 on Master): 192.168.80.0/24                     ║│
│  ║ - Purpose: K3s API, kube-loxilb communication, cluster management        ║│
│  ║ - Master: 192.168.80.10                                                  ║│
│  ╚══════════════════════════════════════════════════════════════════════════╝│
│                                                                               │
│  ╔══════════════════════════════════════════════════════════════════════════╗│
│  ║ External/Service Network (eth1 on Bastion, LoxiLB): 4.0.5.0/24          ║│
│  ║ - Purpose: Default VIP pool, client connectivity, primary SCTP path      ║│
│  ║ - Bastion: 4.0.5.3                                                       ║│
│  ║ - LoxiLB: 4.0.5.2                                                        ║│
│  ║ - Default VIP Pool: 4.0.5.2/32                                           ║│
│  ╚══════════════════════════════════════════════════════════════════════════╝│
│                                                                               │
│  ╔══════════════════════════════════════════════════════════════════════════╗│
│  ║ MACVLAN Network (eth2 on LoxiLB, Master): 4.0.6.0/24                    ║│
│  ║ - Purpose: Pod secondary interfaces, backend endpoints, data plane       ║│
│  ║ - LoxiLB: 4.0.6.149 (gateway for pods)                                   ║│
│  ║ - Master: 4.0.6.150                                                      ║│
│  ║ - Pod Range: 4.0.6.3 - 4.0.6.100                                         ║│
│  ║ - MACVLAN Mode: Bridge, attached to eth2                                 ║│
│  ╚══════════════════════════════════════════════════════════════════════════╝│
│                                                                               │
│  ╔══════════════════════════════════════════════════════════════════════════╗│
│  ║ Secondary VIP Pools (SCTP Multi-Homing):                                 ║│
│  ║ - pool2: 4.0.4.1/24 (secondary SCTP path)                                ║│
│  ║ - pool3: 4.0.3.1/24 (tertiary SCTP path)                                 ║│
│  ║ - Purpose: Multiple VIPs for SCTP association redundancy                 ║│
│  ╚══════════════════════════════════════════════════════════════════════════╝│
│                                                                               │
│  ╔══════════════════════════════════════════════════════════════════════════╗│
│  ║ Flannel Pod Network (Overlay): 10.42.0.0/16                              ║│
│  ║ - Purpose: Default Kubernetes pod networking, cluster communication      ║│
│  ║ - Encapsulation: VXLAN                                                   ║│
│  ║ - CNI: Flannel                                                           ║│
│  ╚══════════════════════════════════════════════════════════════════════════╝│
└─────────────────────────────────────────────────────────────────────────────────┘
```

### 1.2 VM Specifications and Roles

#### Bastion VM (Test Client)

**Role**: External test client for service validation and SCTP multi-homing testing

**Network Configuration**:
- **eth0**: NAT interface (Vagrant management, 10.0.2.15)
- **eth1**: External network (4.0.5.3/24)
  - Purpose: Service VIP connectivity, SCTP client
  - Promiscuous mode: Enabled

**Software Stack**:
- Ubuntu 20.04 LTS (sysnet4admin/Ubuntu-k8s box)
- lksctp-tools (SCTP utilities: sctp_darn, sctp_test)
- curl, wget (HTTP testing)
- Software-properties-common (package management)

**Resource Allocation**:
- RAM: 2 GB
- vCPUs: 2

**Key Characteristics**:
- Simplified client for focused testing
- SCTP multi-homing validation capabilities
- No Kubernetes components

#### LoxiLB VM (Load Balancer)

**Role**: External eBPF-based L4 load balancer with multi-network and SCTP multi-homing support

**Network Configuration**:
- **eth0**: NAT interface (Vagrant management, 10.0.2.15)
- **eth1**: External network (4.0.5.2/24)
  - Purpose: Default VIP pool, kube-loxilb API communication
  - Promiscuous mode: Enabled
- **eth2**: MACVLAN network (4.0.6.149/24)
  - Purpose: Pod backend connectivity, gateway for MACVLAN pods
  - Promiscuous mode: Enabled

**Software Stack**:
- Ubuntu 20.04 LTS
- Docker Engine 24.0+
- LoxiLB Enterprise container:
  - eBPF dataplane for high-performance packet processing
  - Full SCTP multi-homing support
  - Multi-network awareness
  - REST API on port 11111

**Resource Allocation**:
- RAM: 6 GB (highest in topology, for eBPF map storage)
- vCPUs: 4 (for parallel packet processing)

**Key Characteristics**:
- Acts as gateway (4.0.6.149) for pods on MACVLAN network
- Manages multiple VIP pools for multi-homing
- Critical path for all service traffic

#### Master VM (K3s Control Plane + Worker)

**Role**: Kubernetes control plane and single-node worker running application pods

**Network Configuration**:
- **eth0**: NAT interface (Vagrant management, 10.0.2.15)
- **eth1**: Management network (192.168.80.10/24)
  - Purpose: K3s API server, kube-loxilb communication
  - Promiscuous mode: Enabled
- **eth2**: MACVLAN network (4.0.6.150/24)
  - Purpose: Host interface for MACVLAN pod attachments
  - Promiscuous mode: Enabled (critical for MACVLAN bridge mode)

**K3s Configuration**:
- **Version**: v1.22.9+k3s1
- **Mode**: Server (control plane + worker on single node)
- **Disabled Components**:
  - Traefik ingress (not needed for L4 load balancing)
  - ServiceLB (replaced by LoxiLB)
  - Cloud controller (external environment)
- **Node IPs**: 192.168.80.10 (management network)

**CNI Configuration**:
- **Primary CNI**: Flannel
  - Mode: VXLAN overlay
  - Pod CIDR: 10.42.0.0/16
  - Service CIDR: 10.43.0.0/16
- **Secondary CNI**: Multus v3.6
  - Meta-CNI for multi-network attachment
  - Delegates to Flannel (default) and MACVLAN (additional)
- **MACVLAN Plugin**: Built from source (containernetworking/plugins)
  - Installed to: /var/lib/rancher/k3s/data/current/bin/macvlan
  - Mode: Bridge
  - Master interface: eth2

**Deployed Components**:
- kube-loxilb operator (LoadBalancer service integration)
- Multus DaemonSet (multi-network CNI)
- MACVLAN NetworkAttachmentDefinition (macvlan1)
- Application pods (nginx, SCTP test server)

**Resource Allocation**:
- RAM: 4 GB
- vCPUs: 4

**Key Characteristics**:
- Single-node cluster (control plane + worker combined)
- eth2 in promiscuous mode enables MACVLAN bridge mode
- MACVLAN plugin manually built and installed (K3s doesn't include it by default)

---

## 2. IP Addressing Scheme

### 2.1 Management Network (192.168.80.0/24)

| Host | Interface | IP Address | Gateway | Purpose |
|---|---|---|---|---|
| Master | eth1 | 192.168.80.10 | - | K3s API server, kube-loxilb source |
| (Future Workers) | eth1 | 192.168.80.11-20 | - | Worker node communication |

**Network Characteristics**:
- **Purpose**: Kubernetes cluster management and orchestration
- **CIDR**: 192.168.80.0/24 (254 usable IPs)
- **Services**:
  - K3s API Server: `https://192.168.80.10:6443`
  - kube-loxilb → LoxiLB API: `http://4.0.6.149:11111` (via routing)
- **Routing**: Isolated management plane, no direct access from bastion

### 2.2 External/Service Network (4.0.5.0/24)

| Host | Interface | IP Address | Purpose |
|---|---|---|---|
| Bastion | eth1 | 4.0.5.3 | Test client for service connectivity |
| LoxiLB | eth1 | 4.0.5.2 | Default VIP pool endpoint |
| **Default VIP Pool** | - | 4.0.5.2/32 | Single VIP for TCP services |

**Network Characteristics**:
- **Purpose**: Client connectivity and default service VIP allocation
- **CIDR**: 4.0.5.0/24
- **Default Pool**: Single IP (4.0.5.2) - typically used for TCP services
- **Layer 2 Connectivity**: Bastion and LoxiLB directly connected (same broadcast domain)

**VIP Allocation Strategy**:
```yaml
# kube-loxilb configuration
args:
- --cidrPools=defaultPool=4.0.5.2/32,pool2=4.0.4.1/24,pool3=4.0.3.1/24

# Service without specific annotation gets VIP from defaultPool
apiVersion: v1
kind: Service
metadata:
  name: tcp-service
spec:
  type: LoadBalancer
  # Gets 4.0.5.2 automatically
```

### 2.3 MACVLAN Network (4.0.6.0/24)

| Host | Interface | IP Address | Role |
|---|---|---|---|
| LoxiLB | eth2 | 4.0.6.149 | Gateway for MACVLAN pods |
| Master (host) | eth2 | 4.0.6.150 | MACVLAN parent interface |
| Pods | net1 (virtual) | 4.0.6.3 - 4.0.6.100 | Secondary pod interfaces |

**Network Characteristics**:
- **Purpose**: Pod secondary interfaces via MACVLAN, backend endpoint connectivity
- **CIDR**: 4.0.6.0/24
- **Pod IP Range**: 4.0.6.3 - 4.0.6.100 (98 available IPs)
- **Gateway**: 4.0.6.149 (LoxiLB)
- **MACVLAN Mode**: Bridge
- **Parent Interface**: eth2 on Master VM

**MACVLAN NetworkAttachmentDefinition**:
```yaml
apiVersion: "k8s.cni.cncf.io/v1"
kind: NetworkAttachmentDefinition
metadata:
  name: macvlan1
spec:
  config: '{
    "cniVersion": "0.3.1",
    "type": "macvlan",
    "master": "eth2",                # Host interface
    "mode": "bridge",                # MACVLAN mode
    "ipam": {
      "type": "host-local",          # IP allocation method
      "ranges": [
        [{
          "subnet": "4.0.6.0/24",
          "rangeStart": "4.0.6.3",   # First pod IP
          "rangeEnd": "4.0.6.100",   # Last pod IP
          "routes": [
            {"dst": "0.0.0.0/0"}     # Default route via gateway
          ],
          "gateway": "4.0.6.149"     # LoxiLB as gateway
        }]
      ]
    }
  }'
```

**Pod Interface Configuration Example**:
```bash
# Inside pod with MACVLAN attachment
ip addr show net1

3: net1@if2: <BROADCAST,MULTICAST,UP,LOWER_UP> mtu 1500
    inet 4.0.6.10/24 brd 4.0.6.255 scope global net1

ip route show
default via 4.0.6.149 dev net1  # Traffic to external networks via LoxiLB
4.0.6.0/24 dev net1 scope link   # Local MACVLAN network traffic
```

### 2.4 Secondary VIP Pools (SCTP Multi-Homing)

| Pool Name | CIDR | Purpose | Usage |
|---|---|---|---|
| **pool2** | 4.0.4.1/24 | Secondary SCTP path | SCTP multi-homing VIPs |
| **pool3** | 4.0.3.1/24 | Tertiary SCTP path | SCTP multi-homing VIPs |

**Network Characteristics**:
- **Purpose**: Multiple VIP allocation for SCTP multi-homing associations
- **Allocation**: Per-service via `loxilb.io/poolSelectSecondary` annotation
- **Routing**: Advertised by LoxiLB (not directly attached to any interface)

**Multi-Homing Service Configuration**:
```yaml
apiVersion: v1
kind: Service
metadata:
  name: multus-sctp-service
  annotations:
    loxilb.io/poolSelectSecondary: "pool2,pool3"  # Request VIPs from multiple pools
    loxilb.io/multus-nets: macvlan1,macvlan2
    loxilb.io/lbmode: "fullnat"
spec:
  type: LoadBalancer
  ports:
  - port: 55002
    protocol: SCTP
```

**Service Status After Allocation**:
```bash
kubectl get svc multus-sctp-service -o wide

NAME                   EXTERNAL-IP                              PORT(S)
multus-sctp-service    4.0.5.2,4.0.4.1,4.0.3.1                 55002:31234/SCTP
                       ↑       ↑       ↑
                  defaultPool pool2  pool3
```

**SCTP Client Perspective**:
```bash
# Client initiates SCTP association
sctp_darn -H 0.0.0.0 -h 4.0.5.2 -p 55002 -s

# SCTP stack receives ALL peer addresses (multi-homing):
New connection, peer addresses:
4.0.5.2:55002   # Primary path (defaultPool)
4.0.4.1:55002   # Secondary path (pool2) - automatic failover
4.0.3.1:55002   # Tertiary path (pool3) - additional redundancy
```

### 2.5 Flannel Pod Network (Overlay)

| Component | CIDR | Managed By |
|---|---|---|
| **Pod Network** | 10.42.0.0/16 | Flannel CNI |
| **Service Network** | 10.43.0.0/16 | K3s API Server |

**Network Characteristics**:
- **Purpose**: Default Kubernetes pod networking (eth0 in pods)
- **Encapsulation**: VXLAN (UDP port 8472)
- **Overlay**: Layer 3 overlay on top of underlay network
- **Scope**: All pods get IP from this range by default
- **Service IPs**: ClusterIP services allocated from 10.43.0.0/16

**Pod IP Allocation**:
```bash
# Pod with only Flannel network (no Multus annotation)
kubectl get pod simple-pod -o wide
NAME         READY   STATUS    IP
simple-pod   1/1     Running   10.42.0.5

# Pod with Multus annotation (has both Flannel and MACVLAN)
kubectl get pod multus-pod -o wide
NAME         READY   STATUS    IP (primary)
multus-pod   1/1     Running   10.42.0.8

# Inside multus-pod - TWO interfaces
ip addr show
2: eth0@if5:  inet 10.42.0.8/24      # Flannel (default)
3: net1@if2:  inet 4.0.6.10/24       # MACVLAN (additional)
```

### 2.6 Complete IP Allocation Table

| Network Segment | CIDR | Gateway | VLAN/Encap | Key IPs |
|---|---|---|---|---|
| **Management** | 192.168.80.0/24 | - | Untagged | Master: 192.168.80.10 |
| **External** | 4.0.5.0/24 | - | Untagged | Bastion: 4.0.5.3, LoxiLB: 4.0.5.2 |
| **MACVLAN** | 4.0.6.0/24 | 4.0.6.149 | Untagged (Bridge) | LoxiLB: 4.0.6.149, Pods: 4.0.6.3-100 |
| **Pool2** | 4.0.4.0/24 | 4.0.6.149 | Virtual (LB managed) | VIPs for multi-homing |
| **Pool3** | 4.0.3.0/24 | 4.0.6.149 | Virtual (LB managed) | VIPs for multi-homing |
| **Flannel** | 10.42.0.0/16 | - | VXLAN (UDP 8472) | Pod default IPs |
| **Services** | 10.43.0.0/16 | - | Virtual (iptables) | ClusterIP services |

---

## 3. Traffic Flow Analysis

### 3.1 TCP Service Request Flow (One-Arm Mode)

**Scenario**: Client (Bastion) accesses HTTP service via VIP 4.0.5.2:55002

```
┌────────────┐                                             ┌─────────────────┐
│  Bastion   │                                             │   Master VM     │
│  (Client)  │                                             │   (K3s Node)    │
│            │                                             │                 │
│ Source:    │         ┌───────────────────────┐          │  ┌───────────┐  │
│ 4.0.5.3    │────────▶│     LoxiLB VM         │          │  │ pod-01    │  │
│            │         │  (Load Balancer)      │          │  │           │  │
│ Dest:      │         │                       │          │  │ eth0:     │  │
│ 4.0.5.2    │         │ 1. Receive on VIP     │          │  │ 10.42.0.5 │  │
│ :55002     │         │    eth1: 4.0.5.2      │          │  │           │  │
│            │         │                       │          │  │ net1:     │  │
│            │         │ 2. eBPF Load Balance: │──────────┼─▶│ 4.0.6.10  │  │
│            │         │    - Check multus-nets│          │  │           │  │
│            │         │    - Select MACVLAN IP│          │  │ Container:│  │
│            │         │    - DNAT to 4.0.6.10 │          │  │ nginx:80  │  │
│            │         │                       │          │  │           │  │
│            │         │ 3. One-Arm Mode:      │          │  │ Sees:     │  │
│            │         │    - Preserve src IP  │          │  │ Src:      │  │
│            │         │    - Forward via eth2 │          │  │ 4.0.5.3   │  │
│            │         │      (4.0.6.149)      │          │  │ Dst:      │  │
│            │         │                       │          │  │ 4.0.6.10  │  │
│            │         │                       │          │  │ :80       │  │
│            │◀────────┤ 4. Response Path:     │◀─────────┼──│           │  │
│            │         │    - Pod sends to GW  │          │  │ (Returns  │  │
│            │         │      (4.0.6.149)      │          │  │  to GW)   │  │
│            │         │    - LoxiLB performs  │          │  └───────────┘  │
│            │         │      reverse DNAT     │          │                 │
│            │         │    - SNAT back to VIP │          │                 │
└────────────┘         └───────────────────────┘          └─────────────────┘

Packet Details at Each Hop:

1. Client → LoxiLB (eth1, 4.0.5.x network):
   Src: 4.0.5.3:34567 (ephemeral port)
   Dst: 4.0.5.2:55002
   Interface: eth1 on LoxiLB

2. LoxiLB → Pod (eth2, 4.0.6.x network, MACVLAN):
   Src: 4.0.5.3:34567 (PRESERVED - one-arm mode)
   Dst: 4.0.6.10:80 (DNAT to pod's MACVLAN IP)
   Interface: eth2 on LoxiLB → net1 on pod

3. Pod → LoxiLB (response, via gateway 4.0.6.149):
   Src: 4.0.6.10:80
   Dst: 4.0.5.3:34567 (response to client)
   Default route in pod: via 4.0.6.149

4. LoxiLB → Client (reverse NAT):
   Src: 4.0.5.2:55002 (SNAT to VIP)
   Dst: 4.0.5.3:34567
   Interface: eth1 on LoxiLB
```

**Key Observations**:
- **Client IP Preserved**: Pod sees original source (4.0.5.3), not LoxiLB IP
- **Backend IP Selection**: LoxiLB uses pod's MACVLAN IP (4.0.6.10), not Flannel IP (10.42.0.5)
- **Return Path Dependency**: Pod MUST route responses via LoxiLB (4.0.6.149) for reverse NAT
- **externalTrafficPolicy: Local**: Required for one-arm mode to work correctly

**Service Configuration**:
```yaml
apiVersion: v1
kind: Service
metadata:
  name: multus-service
  annotations:
    loxilb.io/lbmode: "onearm"
    loxilb.io/multus-nets: macvlan1,macvlan2  # Use MACVLAN IPs
spec:
  externalTrafficPolicy: Local  # Critical for one-arm mode
  loadBalancerClass: loxilb.io/loxilb
  selector:
    app: pod-01
  ports:
  - port: 55002
    targetPort: 80
  type: LoadBalancer
```

### 3.2 SCTP Multi-Homing Traffic Flow (FULLNAT Mode)

**Scenario**: Client (Bastion) initiates SCTP association to service with multi-homing

```
┌────────────┐                                                ┌──────────────────┐
│  Bastion   │                                                │    Master VM     │
│  (SCTP     │                                                │    (K3s Node)    │
│   Client)  │                                                │                  │
│            │         ┌──────────────────────────┐           │  ┌────────────┐  │
│ SCTP       │         │      LoxiLB VM           │           │  │sctp-pod-01 │  │
│ Init to:   │         │   (Load Balancer)        │           │  │            │  │
│ 4.0.5.2    │────────▶│                          │           │  │ eth0:      │  │
│ :55002     │         │ 1. SCTP INIT received:   │           │  │ 10.42.0.8  │  │
│            │         │    Primary: 4.0.5.2      │           │  │            │  │
│            │         │                          │           │  │ net1:      │  │
│ SCTP       │         │ 2. SCTP INIT-ACK sent:   │           │  │ 4.0.6.11   │  │
│ receives   │◀────────┤    Peer addresses:       │           │  │            │  │
│ peer IPs:  │         │    - 4.0.5.2 (default)   │           │  │ Container: │  │
│            │         │    - 4.0.4.1 (pool2)     │           │  │ sctp_darn  │  │
│ 4.0.5.2    │         │    - 4.0.3.1 (pool3)     │           │  │ -P 9999    │  │
│ 4.0.4.1    │         │                          │           │  │            │  │
│ 4.0.3.1    │         │ 3. Load Balancing:       │──────────▶│  │ Sees:      │  │
│            │         │    - Hash: src IP + port │           │  │ Src:       │  │
│            │         │    - Select backend:     │           │  │ 4.0.6.149  │  │
│            │         │      4.0.6.11:9999       │           │  │ (LoxiLB)   │  │
│ All 3      │         │    - DNAT to pod         │           │  │ Dst:       │  │
│ paths      │         │                          │           │  │ 4.0.6.11   │  │
│ go to      │         │ 4. FULLNAT Mode:         │           │  │ :9999      │  │
│ same pod!  │         │    - SNAT: src = 4.0.6.149│          │  └────────────┘  │
│            │         │    - DNAT: dst = 4.0.6.11│           │                  │
│            │         │                          │           │                  │
│            │         │ 5. Multi-homing active:  │           │                  │
│ Primary:   │═══════▶ │    Primary path active   │══════════▶│                  │
│ 4.0.5.2    │         │                          │           │                  │
│            │         │                          │           │                  │
│ Secondary: │- - - -▶ │    Secondary path        │- - - - - ▶│                  │
│ 4.0.4.1    │         │    (standby, failover)   │           │                  │
│            │         │                          │           │                  │
│ Tertiary:  │· · · ·▶ │    Tertiary path         │· · · · · ▶│                  │
│ 4.0.3.1    │         │    (standby, failover)   │           │                  │
└────────────┘         └──────────────────────────┘           └──────────────────┘

Legend:
═══▶  Active data path
- - ▶  Standby path (heartbeat)
· · ▶  Standby path (heartbeat)
```

**SCTP Multi-Homing Behavior**:

1. **Association Establishment**:
   ```
   Client → SCTP INIT → 4.0.5.2:55002
   LoxiLB → SCTP INIT-ACK → Client
            Contains peer addresses: [4.0.5.2, 4.0.4.1, 4.0.3.1]
   Client → SCTP COOKIE-ECHO → Any peer address
   LoxiLB → SCTP COOKIE-ACK → Client
   Association established with 3 paths
   ```

2. **Normal Operation**:
   - Primary path (4.0.5.2) carries all data traffic
   - Secondary (4.0.4.1) and tertiary (4.0.3.1) send periodic heartbeats
   - All paths monitored for reachability

3. **Failover Scenario** (Primary path fails):
   ```
   Time T: Primary path 4.0.5.2 becomes unreachable
   Time T+RTO: SCTP client detects timeout
   Time T+RTO+1ms: Client switches to secondary path 4.0.4.1
   Time T+RTO+2ms: Data transmission resumes on 4.0.4.1

   NO application disruption - automatic SCTP layer failover
   ```

4. **Packet Details** (FULLNAT mode):
   ```
   # Client → LoxiLB (primary path)
   Src: Bastion_IP:ephemeral
   Dst: 4.0.5.2:55002

   # LoxiLB → Pod (after FULLNAT)
   Src: 4.0.6.149:ephemeral (SNAT to LoxiLB)
   Dst: 4.0.6.11:9999 (DNAT to pod)

   # Pod → LoxiLB (response)
   Src: 4.0.6.11:9999
   Dst: 4.0.6.149:ephemeral

   # LoxiLB → Client (reverse FULLNAT)
   Src: 4.0.5.2:55002 (reverse SNAT to VIP)
   Dst: Bastion_IP:ephemeral
   ```

**Service Configuration for SCTP Multi-Homing**:
```yaml
apiVersion: v1
kind: Service
metadata:
  name: multus-sctp-service
  annotations:
    loxilb.io/poolSelectSecondary: "pool2,pool3"  # Allocate from 3 pools
    loxilb.io/multus-nets: macvlan1,macvlan2
    loxilb.io/lbmode: "fullnat"  # Required for multi-homing
spec:
  externalTrafficPolicy: Local
  loadBalancerClass: loxilb.io/loxilb
  selector:
    app: sctp-pod-01
  ports:
  - port: 55002
    protocol: SCTP
    targetPort: 9999
  type: LoadBalancer
```

**Why FULLNAT for Multi-Homing**:
- SCTP association requires consistent NAT behavior across all paths
- One-arm mode doesn't support multiple source VIPs correctly
- FULLNAT ensures all paths (4.0.5.2, 4.0.4.1, 4.0.3.1) map to same backend consistently

### 3.3 MACVLAN Bridge Mode Architecture

**MACVLAN Overview**:

MACVLAN creates virtual network interfaces with their own MAC addresses, allowing containers/pods to appear as separate physical devices on the network.

**Bridge Mode** (used in this deployment):
```
┌───────────────────────────────────────────────────────────────────┐
│                          Master VM (Host)                          │
│                                                                    │
│  ┌────────────────────────────────────────────────────────────┐  │
│  │  Host Network Stack                                         │  │
│  │                                                             │  │
│  │  eth2 (Physical Interface): 4.0.6.150/24                   │  │
│  │  Mode: Promiscuous (allows MACVLAN)                        │  │
│  └────────┬────────────────────────────────────────────────────┘  │
│           │                                                        │
│           │ MACVLAN "master" relationship                         │
│           │                                                        │
│  ┌────────▼────────────────────────────────────────────────────┐  │
│  │  MACVLAN Bridge (Internal Linux Bridge)                     │  │
│  │  - Automatically created by MACVLAN CNI                     │  │
│  │  - Isolated from host IP stack                              │  │
│  │  - Provides L2 switching between MACVLAN interfaces         │  │
│  └───┬─────────────┬─────────────┬──────────────┬──────────────┘  │
│      │             │             │              │                  │
│      │             │             │              │                  │
│  ┌───▼──────┐  ┌──▼───────┐  ┌──▼────────┐  ┌─▼──────────┐       │
│  │ pod-01   │  │ pod-02   │  │ sctp-pod  │  │ pod-N      │       │
│  │ net1:    │  │ net1:    │  │ net1:     │  │ net1:      │       │
│  │ 4.0.6.10 │  │ 4.0.6.11 │  │ 4.0.6.12  │  │ 4.0.6.N    │       │
│  │ MAC: A1  │  │ MAC: A2  │  │ MAC: A3   │  │ MAC: AN    │       │
│  └──────────┘  └──────────┘  └───────────┘  └────────────┘       │
└───────────────────────────────────────────────────────────────────┘
         │              │              │              │
         └──────────────┴──────────────┴──────────────┘
                          │
                          ▼
           ┌──────────────────────────────┐
           │  Physical Network (4.0.6.0/24)│
           │  - LoxiLB: 4.0.6.149         │
           │  - Master eth2: 4.0.6.150    │
           └──────────────────────────────┘
```

**Key MACVLAN Characteristics**:

1. **Separate MAC Addresses**: Each pod gets unique MAC (A1, A2, A3, ...)
2. **L2 Isolation**: Pods communicate via L2 switching, not host routing
3. **No Host IP Stack**: Host (4.0.6.150) CANNOT communicate with pods on same interface
4. **Gateway Required**: Pods need external gateway (LoxiLB at 4.0.6.149) for routing
5. **Promiscuous Mode**: Host eth2 must be in promiscuous mode to accept frames with different MACs

**Traffic Between Pods on Same MACVLAN**:
```
pod-01 (4.0.6.10) → pod-02 (4.0.6.11)

1. pod-01 sends ARP for 4.0.6.11
2. MACVLAN bridge forwards ARP to pod-02
3. pod-02 responds with its MAC (A2)
4. pod-01 sends Ethernet frame:
   Src MAC: A1
   Dst MAC: A2
   Src IP: 4.0.6.10
   Dst IP: 4.0.6.11
5. MACVLAN bridge forwards to pod-02 (L2 switching)

NO host involvement - pure L2 communication
```

**Traffic From Pod to External Network**:
```
pod-01 (4.0.6.10) → External (e.g., 8.8.8.8)

1. pod-01 checks routing table:
   default via 4.0.6.149 dev net1
2. pod-01 sends ARP for gateway (4.0.6.149)
3. LoxiLB responds with its MAC
4. pod-01 sends IP packet:
   Src MAC: A1 (pod-01 MAC)
   Dst MAC: <LoxiLB MAC>
   Src IP: 4.0.6.10
   Dst IP: 8.8.8.8
5. Frame egresses via eth2 (promiscuous mode)
6. LoxiLB receives and routes
```

**Why Promiscuous Mode is Critical**:
```bash
# Without promiscuous mode on eth2:
# - Physical NIC drops frames with MAC != eth2's MAC
# - Pod frames (MAC A1, A2, A3) get dropped
# - MACVLAN doesn't work

# With promiscuous mode:
# - Physical NIC accepts all frames
# - Kernel routes frames to MACVLAN subsystem
# - Frames delivered to correct pod based on MAC
```

**Configuration Commands**:
```bash
# Enable promiscuous mode (done in master.sh)
sudo ifconfig eth2 promisc

# Verify
ip link show eth2
# Expected output includes: <...,PROMISC,...>

# Check MACVLAN interfaces in pod
kubectl exec pod-01 -- ip link show
# 2: eth0@if5: <BROADCAST,MULTICAST,UP,LOWER_UP> mtu 1450
# 3: net1@if2: <BROADCAST,MULTICAST,UP,LOWER_UP> mtu 1500
```

---

## 4. Multus CNI Architecture Deep-Dive

### 4.1 Multus as Meta-CNI

**Architecture**:
```
┌─────────────────────────────────────────────────────────────────┐
│                      Kubernetes Kubelet                          │
│                                                                  │
│  Pod Creation Request:                                          │
│  "Create pod-01 with annotation k8s.v1.cni.cncf.io/networks"   │
└────────────────────────────┬────────────────────────────────────┘
                             │
                             ▼
┌─────────────────────────────────────────────────────────────────┐
│                       Multus CNI                                 │
│  (Meta-CNI Coordinator)                                         │
│                                                                  │
│  Step 1: Read pod annotations                                   │
│  Step 2: Invoke default CNI (Flannel)                          │
│  Step 3: Invoke additional CNIs based on annotation            │
│  Step 4: Return combined result to kubelet                     │
└────┬──────────────────────────────────────┬───────────────────────┘
     │                                      │
     │ Default Network                     │ Additional Networks
     │ (Always invoked)                    │ (Based on annotation)
     ▼                                      ▼
┌────────────────┐              ┌──────────────────────────┐
│  Flannel CNI   │              │  MACVLAN CNI             │
│                │              │                          │
│  Creates:      │              │  Creates:                │
│  - eth0        │              │  - net1, net2, ...       │
│  - IP: 10.42.x │              │  - IPs from NAD config   │
│  - Routes      │              │  - Routes                │
│  - VXLAN       │              │  - Directly on host if   │
└────────────────┘              └──────────────────────────┘
```

**Multus Configuration** (from multus-daemonset.yml):
```yaml
apiVersion: v1
kind: ConfigMap
metadata:
  name: multus-cni-config
  namespace: kube-system
data:
  cni-conf.json: |
    {
      "name": "multus-cni-network",
      "type": "multus",
      "delegates": [
        {
          "cniVersion": "0.3.1",
          "name": "default-cni-network",
          "plugins": [
            {
              "type": "flannel",           # Default CNI
              "delegate": {
                "isDefaultGateway": true,
                "hairpinMode": true
              }
            },
            {
              "type": "portmap",           # Port mapping support
              "capabilities": {
                "portMappings": true
              }
            }
          ]
        }
      ],
      "kubeconfig": "/etc/cni/net.d/multus.d/multus.kubeconfig"
    }
```

**Key Multus Components**:

1. **NetworkAttachmentDefinition (NAD) CRD**:
   - Custom Resource for defining additional networks
   - Stored in Kubernetes API
   - Referenced by pod annotations

2. **Multus DaemonSet**:
   - Runs on every node
   - Installs Multus binary to CNI plugin directory
   - Manages CNI configuration

3. **CNI Plugin Chain**:
   - Primary: Flannel (always runs)
   - Additional: MACVLAN, SR-IOV, etc. (runs if annotated)

### 4.2 NetworkAttachmentDefinition (NAD) Lifecycle

**NAD Creation**:
```bash
kubectl apply -f macvlan.yml

# NAD resource created
kubectl get network-attachment-definitions
NAME        AGE
macvlan1    5m

# NAD details
kubectl describe network-attachment-definition macvlan1
Name:         macvlan1
Namespace:    default
API Version:  k8s.cni.cncf.io/v1
Kind:         NetworkAttachmentDefinition
Spec:
  Config:  {
    "cniVersion": "0.3.1",
    "type": "macvlan",
    "master": "eth2",
    "mode": "bridge",
    "ipam": { ... }
  }
```

**Pod Annotation Syntax**:
```yaml
# Simple annotation (single network)
metadata:
  annotations:
    k8s.v1.cni.cncf.io/networks: macvlan1

# Advanced annotation (JSON array for multiple networks)
metadata:
  annotations:
    k8s.v1.cni.cncf.io/networks: '[
      {
        "name": "macvlan1",
        "interface": "datanet0",          # Custom interface name
        "default-route": ["4.0.6.149"]    # Custom default route
      },
      {
        "name": "macvlan2",
        "interface": "datanet1"
      }
    ]'
```

**Multus Network Addition Process**:
```
1. Kubelet: "Create pod-01"
   ↓
2. Multus: Read annotation "macvlan1"
   ↓
3. Multus: Query NAD "macvlan1" from API
   ↓
4. Multus: Parse NAD config (MACVLAN, eth2, 4.0.6.0/24)
   ↓
5. Multus: Invoke MACVLAN CNI plugin
   ↓
6. MACVLAN CNI:
   - Create MACVLAN interface on eth2
   - Allocate IP from range (4.0.6.3-4.0.6.100)
   - Configure routes (default via 4.0.6.149)
   - Return interface info to Multus
   ↓
7. Multus: Attach net1 to pod network namespace
   ↓
8. Multus: Return success to kubelet
```

### 4.3 Pod Network Namespace Inspection

**View Pod Interfaces from Host**:
```bash
# Find pod's network namespace
POD_ID=$(sudo crictl pods --name pod-01 -q)
POD_NS=$(sudo crictl inspectp $POD_ID | jq -r '.info.runtimeSpec.linux.namespaces[] | select(.type=="network") | .path')

# Enter pod's network namespace
sudo nsenter --net=$POD_NS ip addr show

# Output:
1: lo: <LOOPBACK,UP,LOWER_UP> mtu 65536
    inet 127.0.0.1/8 scope host lo

2: eth0@if5: <BROADCAST,MULTICAST,UP,LOWER_UP> mtu 1450
    inet 10.42.0.10/24 brd 10.42.0.255 scope global eth0
    # Flannel interface

3: net1@if2: <BROADCAST,MULTICAST,UP,LOWER_UP> mtu 1500
    inet 4.0.6.10/24 brd 4.0.6.255 scope global net1
    # MACVLAN interface
```

**View Pod Routes**:
```bash
sudo nsenter --net=$POD_NS ip route show

# Output:
default via 10.42.0.1 dev eth0           # Flannel default route
10.42.0.0/24 dev eth0 scope link          # Flannel pod network

# If pod has custom default route annotation:
default via 4.0.6.149 dev net1           # MACVLAN default route
4.0.6.0/24 dev net1 scope link            # MACVLAN local network
```

---

## 5. Component Interaction Patterns

### 5.1 kube-loxilb ↔ LoxiLB API Flow

**Service Creation Sequence**:
```
1. User: kubectl apply -f multus-service.yml
   ↓
2. K3s API: Create Service object (type: LoadBalancer)
   ↓
3. kube-loxilb (watching Services):
   - Event: Service created
   - Read annotations:
     * loxilb.io/multus-nets: macvlan1,macvlan2
     * loxilb.io/poolSelectSecondary: pool2,pool3
     * loxilb.io/lbmode: fullnat
   - Query pod endpoints
   - Extract pod IPs from MACVLAN networks (4.0.6.x)
   ↓
4. kube-loxilb → LoxiLB API:
   POST http://4.0.6.149:11111/netlox/v1/config/loadbalancer
   {
     "serviceArguments": {
       "externalIP": ["4.0.5.2", "4.0.4.1", "4.0.3.1"],
       "port": 55002,
       "protocol": "sctp",
       "mode": "fullnat"
     },
     "endpoints": [
       {
         "endpointIP": "4.0.6.11",
         "targetPort": 9999
       }
     ]
   }
   ↓
5. LoxiLB:
   - Program eBPF maps with LB rules
   - Start health checks to 4.0.6.11:9999
   - Return success
   ↓
6. kube-loxilb:
   - Update Service status with allocated VIPs
   - Patch Service: status.loadBalancer.ingress = [4.0.5.2, 4.0.4.1, 4.0.3.1]
   ↓
7. User: kubectl get svc
   NAME                  EXTERNAL-IP                    PORT(S)
   multus-sctp-service   4.0.5.2,4.0.4.1,4.0.3.1       55002:31234/SCTP
```

**Health Check Flow**:
```
LoxiLB (every 5 seconds):
   ↓
   Health Check: Connect to 4.0.6.11:9999 (SCTP)
   ↓
   Success? → Mark endpoint as "active"
   Failure? → Mark endpoint as "inactive", remove from load balancing
   ↓
kube-loxilb (every 30 seconds):
   ↓
   Query LoxiLB API: GET /netlox/v1/config/endpoint/all
   ↓
   Check endpoint states
   ↓
   If inactive: Log event, investigate pod health
```

### 5.2 Multi-Network Endpoint Selection Logic

**kube-loxilb Decision Tree**:
```
Service created with annotations:
loxilb.io/multus-nets: macvlan1,macvlan2

Step 1: Query pod endpoints (kubectl get endpoints)
Endpoints:
  - pod-01 (pod IP: 10.42.0.10)

Step 2: Check pod for Multus networks
Query pod: kubectl get pod pod-01 -o jsonpath='{.metadata.annotations.k8s\.v1\.cni\.cncf\.io/networks-status}'

Response:
[
  {
    "name": "default",
    "interface": "eth0",
    "ips": ["10.42.0.10"]
  },
  {
    "name": "macvlan1",
    "interface": "net1",
    "ips": ["4.0.6.10"]
  }
]

Step 3: Match requested networks with pod networks
Requested: macvlan1,macvlan2
Pod has: macvlan1
Match found: macvlan1

Step 4: Extract IP from matching network
Selected backend IP: 4.0.6.10 (from macvlan1)

Step 5: Program LoxiLB with MACVLAN IP (NOT Flannel IP)
LoxiLB Rule:
  VIP: 4.0.5.2:55002
  Backend: 4.0.6.10:80  ← MACVLAN IP
```

**Why This Matters**:
```
WITHOUT loxilb.io/multus-nets annotation:
  kube-loxilb uses: 10.42.0.10 (Flannel IP)
  Client → 4.0.5.2 → LoxiLB → 10.42.0.10
                                   ↓
                                UNREACHABLE from 4.0.x.x networks
                                (different network segment)

WITH loxilb.io/multus-nets: macvlan1:
  kube-loxilb uses: 4.0.6.10 (MACVLAN IP)
  Client → 4.0.5.2 → LoxiLB → 4.0.6.10
                                   ↓
                                REACHABLE on 4.0.6.0/24 network
                                (same L2 segment as LoxiLB eth2)
```

---

# K3s with Flannel and Multus CNI - Part 3: Configuration Procedures

---

## Table of Contents
1. [Pre-Deployment Checklist](#1-pre-deployment-checklist)
2. [Infrastructure Provisioning](#2-infrastructure-provisioning)
3. [LoxiLB VM Configuration](#3-loxilb-vm-configuration)
4. [Master VM Configuration](#4-master-vm-configuration)
5. [Multus CNI Deployment](#5-multus-cni-deployment)
6. [MACVLAN Network Configuration](#6-macvlan-network-configuration)
7. [Service Deployment Procedures](#7-service-deployment-procedures)
8. [Post-Deployment Verification](#8-post-deployment-verification)

---

## 1. Pre-Deployment Checklist

### 1.1 Host System Requirements

Before beginning the deployment, verify the following prerequisites on your host system:

**Software Requirements:**
```bash
# VirtualBox 6.1 or higher
VBoxManage --version
# Expected: 6.1.x or higher

# Vagrant 2.2.19 or higher
vagrant --version
# Expected: Vagrant 2.2.19 or higher

# Git for repository access
git --version
# Expected: git version 2.x or higher
```

**Hardware Requirements:**
- **CPU**: Minimum 8 cores (4 cores dedicated to VMs)
  - Bastion: 2 cores
  - LoxiLB: 4 cores
  - Master: 2 cores
- **Memory**: Minimum 12GB RAM available
  - Bastion: 2GB
  - LoxiLB: 6GB
  - Master: 4GB
- **Disk Space**: 30GB free space minimum
- **Network**: Bridged networking capability for external access

**VirtualBox Configuration:**
```bash
# Verify VirtualBox networking
VBoxManage list hostonlyifs | grep -E "Name|IPAddress"

# Verify CPU virtualization (VT-x/AMD-V) is enabled
VBoxManage list hostinfo | grep -i "vt-x\|amd-v"
# Expected: Hardware virtualization: yes
```

### 1.2 Repository Preparation

Clone the LoxiLB repository and navigate to the scenario directory:

```bash
# Clone repository
git clone https://github.com/loxilb-io/loxilb-enterprise.git
cd loxilb-enterprise/cicd/k3s-flannel-multus

# Verify required files exist
ls -la
# Expected files:
# - Vagrantfile
# - config.sh
# - validation.sh
# - loxilb.sh
# - master.sh
# - worker.sh
# - multus/ directory
# - kube-loxilb.yml
# - loxilb.yml
```

### 1.3 Network Connectivity Check

Ensure your host system can access the required external resources:

```bash
# Docker Hub access (for LoxiLB container)
curl -I https://ghcr.io
# Expected: HTTP/2 200

# K3s installation script
curl -I https://get.k3s.io
# Expected: HTTP/2 200

# Docker installation repository
curl -I https://download.docker.com
# Expected: HTTP/2 200

# GitHub (for Multus and CNI plugins)
curl -I https://github.com
# Expected: HTTP/2 200
```

---

## 2. Infrastructure Provisioning

### 2.1 Environment Cleanup (Optional)

If you have previously deployed this scenario, clean up the environment:

```bash
# Navigate to scenario directory
cd /path/to/loxilb-enterprise/cicd/k3s-flannel-multus

# Run cleanup script (destroys all VirtualBox VMs)
./config.sh

# Expected output:
# ==> bastion: Forcing shutdown of VM...
# ==> bastion: Destroying VM and associated drives...
# ==> loxilb: Forcing shutdown of VM...
# ==> loxilb: Destroying VM and associated drives...
# ==> master: Forcing shutdown of VM...
# ==> master: Destroying VM and associated drives...
```

**Note:** The `config.sh` script performs a global cleanup of all VirtualBox VMs. Use with caution.

### 2.2 Vagrant Deployment

Deploy all three VMs using Vagrant:

```bash
# From k3s-flannel-multus directory
vagrant up

# This will sequentially provision:
# 1. bastion VM
# 2. loxilb VM
# 3. master VM
```

**Expected Output Timeline:**

**Phase 1: Bastion VM (2-3 minutes)**
```
Bringing machine 'bastion' up with 'virtualbox' provider...
==> bastion: Importing base box 'ubuntu/focal64'...
==> bastion: Matching MAC address for NAT networking...
==> bastion: Setting the name of the VM: k3s-flannel-multus_bastion
==> bastion: Configuring and enabling network interfaces...
==> bastion: Running 'pre-boot' VM customizations...
==> bastion: Booting VM...
==> bastion: Waiting for machine to boot...
==> bastion: Machine booted and ready!
==> bastion: Setting hostname...
==> bastion: Configuring and enabling network interfaces...
==> bastion: Mounting shared folders...
```

**Phase 2: LoxiLB VM (5-7 minutes)**
```
Bringing machine 'loxilb' up with 'virtualbox' provider...
==> loxilb: Importing base box 'ubuntu/focal64'...
==> loxilb: Running provisioner: shell...
    loxilb: Running: /tmp/vagrant-shell20230615-12345-abc123.sh
    loxilb: Installing Docker...
    loxilb: Deploying LoxiLB container...
    loxilb: LoxiLB container started successfully
```

**Phase 3: Master VM (10-15 minutes)**
```
Bringing machine 'master' up with 'virtualbox' provider...
==> master: Running provisioner: shell...
    master: Installing K3s v1.22.9+k3s1...
    master: Deploying Multus DaemonSet...
    master: Building MACVLAN CNI plugin...
    master: Deploying application pods...
```

### 2.3 VM Access Verification

After successful provisioning, verify VM accessibility:

```bash
# SSH to bastion
vagrant ssh bastion
# Expected: ubuntu@bastion:~$
exit

# SSH to loxilb
vagrant ssh loxilb
# Expected: ubuntu@llb1:~$
exit

# SSH to master
vagrant ssh master
# Expected: ubuntu@master-1:~$
exit
```

### 2.4 Network Interface Verification

Verify that all VMs have the correct network interfaces configured:

**Bastion VM:**
```bash
vagrant ssh bastion -c "ip addr show | grep -E 'inet.*192\.168\.80'"
# Expected: inet 192.168.80.252/24 brd 192.168.80.255 scope global eth1
```

**LoxiLB VM:**
```bash
vagrant ssh loxilb -c "ip addr show | grep -E 'inet.*(4\.0\.5|4\.0\.6)'"
# Expected:
# inet 4.0.5.2/24 brd 4.0.5.255 scope global eth1
# inet 4.0.6.149/24 brd 4.0.6.255 scope global eth2
```

**Master VM:**
```bash
vagrant ssh master -c "ip addr show | grep -E 'inet.*(192\.168\.80|4\.0\.6)'"
# Expected:
# inet 192.168.80.10/24 brd 192.168.80.255 scope global eth1
# inet 4.0.6.1/24 brd 4.0.6.255 scope global eth2
```

---

## 3. LoxiLB VM Configuration

The LoxiLB VM is automatically configured during Vagrant provisioning via the `loxilb.sh` script. This section explains the configuration steps and verification procedures.

### 3.1 Automatic Configuration Flow

The `loxilb.sh` provisioning script performs the following steps:

**Step 1: Extract LoxiLB IP Address**
```bash
# Executed automatically during provisioning
export LOXILB_IP=$(ip a | grep global | grep -v '10.0.2.15' | grep -v '192.168.80' | awk '{print $2}' | cut -f1 -d '/')
# Result: LOXILB_IP=4.0.5.2 (external network IP)
```

**Step 2: Docker Installation**
```bash
# Update package repositories
apt-get update

# Install prerequisites
apt-get install -y software-properties-common

# Add Docker GPG key
curl -fsSL https://download.docker.com/linux/ubuntu/gpg | sudo apt-key add -

# Add Docker repository
add-apt-repository -y "deb [arch=amd64] https://download.docker.com/linux/ubuntu $(lsb_release -cs) stable"

# Install Docker
apt-get update
apt-get install -y docker-ce
```

**Step 3: LoxiLB Container Deployment**
```bash
# Deploy LoxiLB Enterprise container with required capabilities
docker run -u root \
  --cap-add SYS_ADMIN \
  --restart unless-stopped \
  --privileged \
  -dit \
  -v /dev/log:/dev/log \
  --net=host \
  --name loxilb \
  ghcr.io/netlox-dev/loxilb-enterprise:latest
```

**Container Configuration Breakdown:**
- `--cap-add SYS_ADMIN`: Grants eBPF loading capabilities
- `--privileged`: Allows access to host kernel features
- `--net=host`: Uses host network namespace for direct packet access
- `-v /dev/log:/dev/log`: Maps syslog for centralized logging
- `--restart unless-stopped`: Auto-restart on failure

**Step 4: CLI Alias Configuration**
```bash
# Create aliases for easy LoxiLB management
echo 'alias loxicmd="sudo docker exec -it loxilb loxicmd"' >> ~/.bashrc
echo 'alias loxilb="sudo docker exec -it loxilb "' >> ~/.bashrc

# Save LoxiLB IP for other VMs to consume
echo $LOXILB_IP > /vagrant/loxilb-ip
```

### 3.2 LoxiLB Configuration Verification

After provisioning, verify the LoxiLB container status:

**Container Status Check:**
```bash
vagrant ssh loxilb -c "sudo docker ps | grep loxilb"

# Expected output:
# CONTAINER ID   IMAGE                                          COMMAND            CREATED         STATUS         PORTS     NAMES
# a1b2c3d4e5f6   ghcr.io/netlox-dev/loxilb-enterprise:latest   "/root/loxilb-io"  2 minutes ago   Up 2 minutes             loxilb
```

**Container Health Check:**
```bash
vagrant ssh loxilb -c "sudo docker exec -it loxilb loxicmd get status"

# Expected output:
# LoxiLB Status:
#   Version: v0.9.x
#   State: Running
#   eBPF Maps Loaded: Yes
#   API Server: Active (port 11111)
```

**API Endpoint Verification:**
```bash
vagrant ssh loxilb -c "curl -s http://localhost:11111/netlox/v1/config/loadbalancer/all | jq"

# Expected output (initially empty):
# {
#   "lbAttr": []
# }
```

**eBPF Subsystem Verification:**
```bash
vagrant ssh loxilb -c "sudo docker exec -it loxilb bpftool prog show | head -20"

# Expected output (partial):
# 45: xdp  name loxilb_xdp  tag abc123def456  gpl
#     loaded_at 2024-01-15T10:30:00+0000  uid 0
#     xlated 2048B  jited 1234B  memlock 4096B  map_ids 12,13,14
# 46: sched_cls  name loxilb_tc  tag def456abc123  gpl
#     loaded_at 2024-01-15T10:30:01+0000  uid 0
#     xlated 4096B  jited 2345B  memlock 8192B  map_ids 15,16,17
```

### 3.3 LoxiLB Network Connectivity Verification

Verify that LoxiLB can reach the Kubernetes master:

```bash
# From LoxiLB VM, test connectivity to master node
vagrant ssh loxilb -c "ping -c 3 4.0.6.1"

# Expected output:
# PING 4.0.6.1 (4.0.6.1) 56(84) bytes of data.
# 64 bytes from 4.0.6.1: icmp_seq=1 ttl=64 time=0.5 ms
# 64 bytes from 4.0.6.1: icmp_seq=2 ttl=64 time=0.3 ms
# 64 bytes from 4.0.6.1: icmp_seq=3 ttl=64 time=0.4 ms
```

---

## 4. Master VM Configuration

The Master VM is configured during provisioning via the `master.sh` script. This section details the K3s installation, Multus deployment, and MACVLAN plugin setup.

### 4.1 K3s Installation

**Step 1: IP Address Detection**
```bash
# Automatically executed during provisioning
export MASTER_IP=$(ip a | grep global | grep -v '10.0.2.15' | grep '192.168.80' | awk '{print $2}' | cut -f1 -d '/')
# Result: MASTER_IP=192.168.80.10
```

**Step 2: K3s Deployment**
```bash
# Install K3s v1.22.9+k3s1 with custom configuration
curl -sfL https://get.k3s.io | \
  INSTALL_K3s_VERSION=v1.22.9+k3s1 \
  INSTALL_K3S_EXEC="--disable traefik \
                    --disable servicelb \
                    --disable-cloud-controller \
                    --node-ip=${MASTER_IP} \
                    --node-external-ip=${MASTER_IP} \
                    --bind-address=${MASTER_IP}" sh -
```

**K3s Installation Parameters Explained:**
- `--disable traefik`: Removes default Traefik ingress controller
- `--disable servicelb`: Disables built-in load balancer (replaced by LoxiLB)
- `--disable-cloud-controller`: Prevents cloud provider integration attempts
- `--node-ip`: Sets internal cluster communication IP
- `--node-external-ip`: Exposes node on management network
- `--bind-address`: Binds Kubernetes API to management network

**Step 3: Cluster Configuration Export**
```bash
# Save cluster join information for worker nodes
echo $MASTER_IP > /vagrant/master-ip
sudo cp /var/lib/rancher/k3s/server/node-token /vagrant/node-token
sudo cp /etc/rancher/k3s/k3s.yaml /vagrant/k3s.yaml

# Update kubeconfig with correct API server address
sudo sed -i -e "s/127.0.0.1/${MASTER_IP}/g" /vagrant/k3s.yaml
```

### 4.2 K3s Verification

After K3s installation, verify cluster status:

**Cluster Node Status:**
```bash
vagrant ssh master -c "sudo kubectl get nodes -o wide"

# Expected output:
# NAME       STATUS   ROLES                  AGE   VERSION        INTERNAL-IP      EXTERNAL-IP
# master-1   Ready    control-plane,master   2m    v1.22.9+k3s1   192.168.80.10    192.168.80.10
```

**Cluster Component Status:**
```bash
vagrant ssh master -c "sudo kubectl get pods -A"

# Expected output (partial):
# NAMESPACE     NAME                                     READY   STATUS    RESTARTS   AGE
# kube-system   coredns-85cb69466-xyz12                  1/1     Running   0          2m
# kube-system   local-path-provisioner-64ffb68fd-abc34   1/1     Running   0          2m
# kube-system   metrics-server-9cf544f65-def56           1/1     Running   0          2m
```

**Flannel CNI Verification:**
```bash
vagrant ssh master -c "sudo kubectl get pods -n kube-system | grep flannel"

# Expected output:
# kube-flannel-ds-xyz12   1/1     Running   0          2m

vagrant ssh master -c "ip addr show flannel.1"

# Expected output:
# 4: flannel.1: <BROADCAST,MULTICAST,UP,LOWER_UP> mtu 1450 qdisc noqueue state UNKNOWN
#     link/ether aa:bb:cc:dd:ee:ff brd ff:ff:ff:ff:ff:ff
#     inet 10.42.0.0/32 scope global flannel.1
```

### 4.3 Kube-LoxiLB Deployment

**Step 1: Deploy Kube-LoxiLB Controller**
```bash
# Automatically executed during provisioning
sudo kubectl apply -f /vagrant/kube-loxilb.yml
```

**kube-loxilb.yml Configuration:**
```yaml
apiVersion: v1
kind: ServiceAccount
metadata:
  name: kube-loxilb
  namespace: kube-system
---
kind: ClusterRole
apiVersion: rbac.authorization.k8s.io/v1
metadata:
  name: kube-loxilb
rules:
  - apiGroups: [""]
    resources: ["services", "endpoints", "nodes"]
    verbs: ["get", "watch", "list", "patch"]
---
kind: ClusterRoleBinding
apiVersion: rbac.authorization.k8s.io/v1
metadata:
  name: kube-loxilb
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: kube-loxilb
subjects:
  - kind: ServiceAccount
    name: kube-loxilb
    namespace: kube-system
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: kube-loxilb
  namespace: kube-system
  labels:
    app: kube-loxilb-app
spec:
  replicas: 1
  selector:
    matchLabels:
      app: kube-loxilb-app
  template:
    metadata:
      labels:
        app: kube-loxilb-app
    spec:
      hostNetwork: true
      tolerations:
        - effect: NoSchedule
          operator: Exists
      priorityClassName: system-node-critical
      serviceAccountName: kube-loxilb
      containers:
      - name: kube-loxilb
        image: ghcr.io/loxilb-io/kube-loxilb:latest
        imagePullPolicy: Always
        command:
        - /bin/kube-loxilb
        args:
        - --loxiURL=http://4.0.6.149:11111
        - --cidrPools=defaultPool=4.0.5.2/32,pool2=4.0.4.1/24,pool3=4.0.3.1/24
        - --setRoles=0.0.0.0
```

**Key Configuration Parameters:**
- `--loxiURL`: LoxiLB API endpoint (eth2 interface of LoxiLB VM)
- `--cidrPools`: Multi-pool configuration for SCTP multi-homing
  - `defaultPool`: 4.0.5.2/32 (eth1 interface of LoxiLB)
  - `pool2`: 4.0.4.1/24 (secondary VIP pool)
  - `pool3`: 4.0.3.1/24 (secondary VIP pool)
- `--setRoles`: Master node role assignment

**Step 2: Verify Kube-LoxiLB Deployment**
```bash
vagrant ssh master -c "sudo kubectl get pods -n kube-system | grep kube-loxilb"

# Expected output:
# kube-loxilb-xyz123   1/1     Running   0          1m

vagrant ssh master -c "sudo kubectl logs -n kube-system deployment/kube-loxilb --tail=20"

# Expected output:
# time="2024-01-15T10:35:00Z" level=info msg="Starting kube-loxilb"
# time="2024-01-15T10:35:00Z" level=info msg="LoxiLB URL: http://4.0.6.149:11111"
# time="2024-01-15T10:35:00Z" level=info msg="CIDR pools: defaultPool=4.0.5.2/32,pool2=4.0.4.1/24,pool3=4.0.3.1/24"
# time="2024-01-15T10:35:01Z" level=info msg="Successfully connected to LoxiLB API"
```

---

## 5. Multus CNI Deployment

### 5.1 Multus DaemonSet Installation

**Step 1: Deploy Multus CNI**
```bash
# Automatically executed during provisioning
sudo kubectl apply -f /vagrant/multus/multus-daemonset.yml
```

The Multus DaemonSet is deployed from the official upstream repository. It installs:
- Multus CNI binary to `/opt/cni/bin/multus`
- Multus configuration to `/etc/cni/net.d/00-multus.conf`
- Multus service account and RBAC permissions

**Step 2: Verify Multus Installation**
```bash
vagrant ssh master -c "sudo kubectl get pods -n kube-system | grep multus"

# Expected output:
# kube-multus-ds-xyz12   1/1     Running   0          1m

vagrant ssh master -c "sudo kubectl get ds -n kube-system kube-multus-ds"

# Expected output:
# NAME              DESIRED   CURRENT   READY   UP-TO-DATE   AVAILABLE   NODE SELECTOR
# kube-multus-ds    1         1         1       1            1           <none>
```

**Step 3: Verify Multus CNI Binary**
```bash
vagrant ssh master -c "ls -lh /opt/cni/bin/multus"

# Expected output:
# -rwxr-xr-x 1 root root 45M Jan 15 10:36 /opt/cni/bin/multus

vagrant ssh master -c "cat /etc/cni/net.d/00-multus.conf | jq"

# Expected output:
# {
#   "cniVersion": "0.3.1",
#   "name": "multus-cni-network",
#   "type": "multus",
#   "delegates": [
#     {
#       "cniVersion": "0.3.1",
#       "name": "default-cni-network",
#       "plugins": [
#         {
#           "type": "flannel",
#           "delegate": {
#             "hairpinMode": true,
#             "isDefaultGateway": true
#           }
#         }
#       ]
#     }
#   ]
# }
```

**Configuration Explanation:**
- `"type": "multus"`: Declares Multus as meta-CNI
- `"delegates"`: Flannel is configured as the default/primary CNI
- Secondary networks are added via NetworkAttachmentDefinition CRDs

### 5.2 Multus Configuration Verification

**Step 1: Check Multus Logs**
```bash
vagrant ssh master -c "sudo kubectl logs -n kube-system daemonset/kube-multus-ds --tail=30"

# Expected output:
# time="2024-01-15T10:36:00Z" level=info msg="Multus config file found: /etc/cni/net.d/00-multus.conf"
# time="2024-01-15T10:36:00Z" level=info msg="Loaded Multus CNI configuration successfully"
# time="2024-01-15T10:36:01Z" level=info msg="Starting server on /run/multus/socket"
```

**Step 2: Verify Multus CRD Installation**
```bash
vagrant ssh master -c "sudo kubectl get crd | grep network-attachment-definitions"

# Expected output:
# network-attachment-definitions.k8s.cni.cncf.io   2024-01-15T10:36:00Z
```

**Step 3: Test Multus Functionality (Dry Run)**
```bash
vagrant ssh master -c "sudo kubectl create -f /vagrant/multus/macvlan.yml --dry-run=client -o yaml"

# Expected: YAML output without errors (actual deployment in next section)
```

---

## 6. MACVLAN Network Configuration

### 6.1 MACVLAN CNI Plugin Compilation

K3s does not include the MACVLAN CNI plugin by default. The `master.sh` script compiles it from source:

**Step 1: Install Go Compiler**
```bash
# Automatically executed during provisioning
sudo apt update
sudo apt install -y snapd
sudo snap install go --classic

# Verify Go installation
go version
# Expected: go version go1.21.x linux/amd64
```

**Step 2: Clone and Build CNI Plugins**
```bash
# Clone upstream CNI plugins repository
git clone https://github.com/containernetworking/plugins.git
cd plugins

# Build all plugins (including macvlan)
./build_linux.sh

# Verify macvlan binary exists
ls bin/macvlan
# Expected: bin/macvlan
```

**Step 3: Install MACVLAN Plugin**
```bash
# Copy macvlan binary to K3s CNI directory
sudo cp -f ./bin/macvlan /var/lib/rancher/k3s/data/current/bin/

# Verify installation
ls -lh /var/lib/rancher/k3s/data/current/bin/macvlan
# Expected: -rwxr-xr-x 1 root root 3.5M Jan 15 10:38 macvlan
```

**Step 4: Enable Promiscuous Mode**
```bash
# Required for MACVLAN bridge mode to work
sudo ifconfig eth2 promisc

# Verify promiscuous mode enabled
ip link show eth2 | grep PROMISC
# Expected: <BROADCAST,MULTICAST,PROMISC,UP,LOWER_UP>
```

**Why Promiscuous Mode?**
MACVLAN in bridge mode requires the parent interface (eth2) to accept all packets, not just those destined for its MAC address. This allows MACVLAN sub-interfaces to receive traffic.

### 6.2 NetworkAttachmentDefinition Deployment

**Step 1: Deploy MACVLAN NetworkAttachmentDefinition**
```bash
# Automatically executed during provisioning
sudo kubectl apply -f /vagrant/multus/macvlan.yml
```

**macvlan.yml Content:**
```yaml
apiVersion: "k8s.cni.cncf.io/v1"
kind: NetworkAttachmentDefinition
metadata:
  name: macvlan1
spec:
  config: '{
    "cniVersion": "0.3.1",
    "type": "macvlan",
    "master": "eth2",
    "mode": "bridge",
    "ipam": {
      "type": "host-local",
      "ranges": [
        [{
          "subnet": "4.0.6.0/24",
          "rangeStart": "4.0.6.3",
          "rangeEnd": "4.0.6.100",
          "routes": [{"dst": "0.0.0.0/0"}],
          "gateway": "4.0.6.149"
        }]
      ]
    }
  }'
```

**Configuration Parameters:**
- **name**: `macvlan1` (referenced in pod annotations)
- **type**: `macvlan` (uses compiled plugin)
- **master**: `eth2` (parent host interface on 4.0.6.0/24 network)
- **mode**: `bridge` (L2 bridging within same subnet)
- **IPAM**:
  - **subnet**: 4.0.6.0/24 (MACVLAN network range)
  - **rangeStart/rangeEnd**: 4.0.6.3-4.0.6.100 (pod IP allocation range)
  - **gateway**: 4.0.6.149 (LoxiLB VM eth2 interface)

**Step 2: Verify NAD Creation**
```bash
vagrant ssh master -c "sudo kubectl get network-attachment-definitions"

# Expected output:
# NAME        AGE
# macvlan1    30s

vagrant ssh master -c "sudo kubectl describe network-attachment-definitions macvlan1"

# Expected output:
# Name:         macvlan1
# Namespace:    default
# Labels:       <none>
# Annotations:  <none>
# API Version:  k8s.cni.cncf.io/v1
# Kind:         NetworkAttachmentDefinition
# Spec:
#   Config:  {"cniVersion":"0.3.1","type":"macvlan",...}
```

**Step 3: Test NAD with Sample Pod (Optional)**
```bash
# Create test pod with Multus annotation
cat <<EOF | vagrant ssh master -c "sudo kubectl apply -f -"
apiVersion: v1
kind: Pod
metadata:
  name: test-multus-pod
  annotations:
    k8s.v1.cni.cncf.io/networks: macvlan1
spec:
  containers:
  - name: test
    image: alpine
    command: ["sleep", "3600"]
EOF

# Wait for pod to be ready
vagrant ssh master -c "sudo kubectl wait --for=condition=Ready pod/test-multus-pod --timeout=60s"

# Verify secondary interface created
vagrant ssh master -c "sudo kubectl exec -it test-multus-pod -- ip addr show"

# Expected output:
# 1: lo: <LOOPBACK,UP,LOWER_UP> mtu 65536
#     inet 127.0.0.1/8 scope host lo
# 3: eth0@if12: <BROADCAST,MULTICAST,UP,LOWER_UP> mtu 1450  # Flannel interface
#     inet 10.42.0.5/24 brd 10.42.0.255 scope global eth0
# 4: net1@if2: <BROADCAST,MULTICAST,UP,LOWER_UP> mtu 1500  # MACVLAN interface
#     inet 4.0.6.3/24 brd 4.0.6.255 scope global net1

# Clean up test pod
vagrant ssh master -c "sudo kubectl delete pod test-multus-pod"
```

---

## 7. Service Deployment Procedures

### 7.1 TCP Service with One-Arm Mode

**Step 1: Deploy Application Pod**
```bash
# Automatically executed during provisioning
sudo kubectl apply -f /vagrant/multus/multus-pod.yml
```

**multus-pod.yml Content:**
```yaml
apiVersion: v1
kind: Pod
metadata:
  name: multus-pod-01
  labels:
    app: pod-01
  annotations:
    k8s.v1.cni.cncf.io/networks: macvlan1
spec:
  containers:
  - name: multus-pod-01
    image: nginx:stable-alpine
    ports:
    - containerPort: 80
```

**Annotations Explained:**
- `k8s.v1.cni.cncf.io/networks: macvlan1`: Requests secondary interface from `macvlan1` NAD
- Pod will have two interfaces:
  - `eth0`: Flannel (10.42.0.0/16) - default route
  - `net1`: MACVLAN (4.0.6.0/24) - secondary network

**Step 2: Verify Pod Deployment**
```bash
vagrant ssh master -c "sudo kubectl get pods -o wide"

# Expected output:
# NAME              READY   STATUS    RESTARTS   AGE   IP           NODE
# multus-pod-01     1/1     Running   0          1m    10.42.0.10   master-1

vagrant ssh master -c "sudo kubectl exec -it multus-pod-01 -- ip addr show"

# Expected output:
# 1: lo: <LOOPBACK,UP,LOWER_UP>
#     inet 127.0.0.1/8 scope host lo
# 3: eth0@if15: <BROADCAST,MULTICAST,UP,LOWER_UP> mtu 1450
#     inet 10.42.0.10/24 brd 10.42.0.255 scope global eth0  # Flannel
# 4: net1@if2: <BROADCAST,MULTICAST,UP,LOWER_UP> mtu 1500
#     inet 4.0.6.10/24 brd 4.0.6.255 scope global net1      # MACVLAN
```

**Step 3: Deploy LoadBalancer Service**
```bash
# Automatically executed during provisioning
sudo kubectl apply -f /vagrant/multus/multus-service.yml
```

**multus-service.yml Content:**
```yaml
apiVersion: v1
kind: Service
metadata:
  name: multus-service
  annotations:
    loxilb.io/multus-nets: macvlan1
    loxilb.io/lbmode: "onearm"
spec:
  externalTrafficPolicy: Local
  loadBalancerClass: loxilb.io/loxilb
  selector:
    app: pod-01
  ports:
    - port: 55002
      targetPort: 80
      protocol: TCP
  type: LoadBalancer
```

**Service Configuration Breakdown:**
- **loxilb.io/multus-nets**: Instructs kube-loxilb to select endpoint from `macvlan1` network
- **loxilb.io/lbmode**: `onearm` mode preserves client source IP
- **externalTrafficPolicy: Local**: Routes traffic only to local node endpoints
- **loadBalancerClass**: Routes service to LoxiLB controller
- **Port mapping**: External 55002 → Pod 80

**Step 4: Verify Service and External IP Allocation**
```bash
vagrant ssh master -c "sudo kubectl get svc multus-service"

# Expected output (after ~30 seconds):
# NAME              TYPE           CLUSTER-IP      EXTERNAL-IP   PORT(S)          AGE
# multus-service    LoadBalancer   10.43.123.45    4.0.5.2       55002:30123/TCP  1m
```

**External IP Assignment Logic:**
1. Kube-loxilb watches for LoadBalancer services
2. Detects `loxilb.io/multus-nets: macvlan1` annotation
3. Selects pod endpoint IP from `net1` interface (4.0.6.10)
4. Allocates VIP from `defaultPool` (4.0.5.2/32)
5. Configures LoxiLB with:
   - VIP: 4.0.5.2:55002
   - Endpoint: 4.0.6.10:80
   - Mode: One-arm (Direct Server Return - DSR)

**Step 5: Verify LoxiLB Configuration**
```bash
vagrant ssh loxilb -c "sudo docker exec -it loxilb loxicmd get lb -o wide"

# Expected output:
# | EXTERNAL IP | PORT  | PROTO | SELECT | #ENDPOINTS | MODE    | ENDPOINT IP | ENDPOINT PORT | WEIGHT |
# |-------------|-------|-------|--------|------------|---------|-------------|---------------|--------|
# | 4.0.5.2     | 55002 | tcp   | rr     | 1          | onearm  | 4.0.6.10    | 80            | 1      |
```

### 7.2 SCTP Service with Multi-Homing

**Step 1: Deploy SCTP Application Pod**
```bash
# Automatically executed during provisioning
sudo kubectl apply -f /vagrant/multus/multus-sctp-pod.yml
```

**multus-sctp-pod.yml Content:**
```yaml
apiVersion: v1
kind: Pod
metadata:
  name: sctp-pod-01
  labels:
    app: sctp-pod-01
  annotations:
    k8s.v1.cni.cncf.io/networks: macvlan1
spec:
  containers:
  - name: sctp-server
    image: ghcr.io/loxilb-io/sctp-darn:latest
    command: ["sctp_darn"]
    args: ["-H", "0.0.0.0", "-P", "9999", "-l"]
    ports:
    - containerPort: 9999
      protocol: SCTP
```

**SCTP Server Configuration:**
- **Image**: Custom SCTP test server (sctp_darn utility)
- **Listen Address**: 0.0.0.0:9999 (all interfaces)
- **Protocol**: SCTP with multi-homing support

**Step 2: Verify SCTP Pod**
```bash
vagrant ssh master -c "sudo kubectl get pods sctp-pod-01 -o wide"

# Expected output:
# NAME           READY   STATUS    RESTARTS   AGE   IP           NODE
# sctp-pod-01    1/1     Running   0          1m    10.42.0.20   master-1

vagrant ssh master -c "sudo kubectl exec -it sctp-pod-01 -- ip addr show"

# Expected output:
# 1: lo: <LOOPBACK,UP,LOWER_UP>
#     inet 127.0.0.1/8 scope host lo
# 3: eth0@if18: <BROADCAST,MULTICAST,UP,LOWER_UP> mtu 1450
#     inet 10.42.0.20/24 brd 10.42.0.255 scope global eth0  # Flannel
# 4: net1@if2: <BROADCAST,MULTICAST,UP,LOWER_UP> mtu 1500
#     inet 4.0.6.20/24 brd 4.0.6.255 scope global net1      # MACVLAN
```

**Step 3: Deploy SCTP LoadBalancer Service**
```bash
# Automatically executed during provisioning
sudo kubectl apply -f /vagrant/multus/multus-sctp-service.yml
```

**multus-sctp-service.yml Content:**
```yaml
apiVersion: v1
kind: Service
metadata:
  name: multus-sctp-service
  annotations:
    loxilb.io/poolSelectSecondary: "pool2,pool3"
    loxilb.io/multus-nets: macvlan1
    loxilb.io/lbmode: "fullnat"
spec:
  externalTrafficPolicy: Local
  loadBalancerClass: loxilb.io/loxilb
  selector:
    app: sctp-pod-01
  ports:
    - port: 55002
      protocol: SCTP
      targetPort: 9999
  type: LoadBalancer
```

**SCTP Service Configuration Breakdown:**
- **loxilb.io/poolSelectSecondary**: Allocates additional VIPs from pool2 and pool3
- **loxilb.io/lbmode**: `fullnat` mode required for multi-homing
- **Protocol**: SCTP
- **Port mapping**: External 55002 → Pod 9999

**Multi-Homing VIP Allocation:**
1. Primary VIP from `defaultPool`: 4.0.5.2
2. Secondary VIP from `pool2`: 4.0.4.1
3. Secondary VIP from `pool3`: 4.0.3.1

**Step 4: Verify SCTP Service**
```bash
vagrant ssh master -c "sudo kubectl get svc multus-sctp-service"

# Expected output:
# NAME                   TYPE           CLUSTER-IP      EXTERNAL-IP   PORT(S)            AGE
# multus-sctp-service    LoadBalancer   10.43.234.56    4.0.5.2       55002:31234/SCTP   1m
```

**Step 5: Verify LoxiLB Multi-Homing Configuration**
```bash
vagrant ssh loxilb -c "sudo docker exec -it loxilb loxicmd get lb -o wide"

# Expected output (3 VIP entries for multi-homing):
# | EXTERNAL IP | PORT  | PROTO | SELECT | #ENDPOINTS | MODE    | ENDPOINT IP | ENDPOINT PORT | WEIGHT |
# |-------------|-------|-------|--------|------------|---------|-------------|---------------|--------|
# | 4.0.5.2     | 55002 | sctp  | rr     | 1          | fullnat | 4.0.6.20    | 9999          | 1      |
# | 4.0.4.1     | 55002 | sctp  | rr     | 1          | fullnat | 4.0.6.20    | 9999          | 1      |
# | 4.0.3.1     | 55002 | sctp  | rr     | 1          | fullnat | 4.0.6.20    | 9999          | 1      |
```

**Multi-Homing Verification:**
All three VIPs point to the same endpoint (4.0.6.20:9999) but provide independent SCTP paths for redundancy.

---

## 8. Post-Deployment Verification

### 8.1 Service Connectivity Testing

**TCP Service Test (from Bastion VM):**
```bash
# Get the external IP
vagrant ssh master -c "sudo kubectl get svc multus-service -o jsonpath='{.status.loadBalancer.ingress[0].ip}'"
# Expected: 4.0.5.2

# Test HTTP connectivity
vagrant ssh bastion -c "curl -s http://4.0.5.2:55002 | head -5"

# Expected output:
# <!DOCTYPE html>
# <html>
# <head>
# <title>Welcome to nginx!</title>
# <style>
```

**SCTP Service Test (from Bastion VM):**
```bash
# Bastion VM should have sctp_darn client installed during provisioning

# Test SCTP multi-homing
vagrant ssh bastion -c "sctp_darn -H 0.0.0.0 -h 4.0.5.2 -p 55002 -s < /vagrant/input"

# Expected output:
# New connection, peer addresses
# 4.0.5.2:55002
# 4.0.3.1:55002
# 4.0.4.1:55002
```

**Multi-Homing Verification Explanation:**
The SCTP client establishes an association with primary VIP `4.0.5.2:55002`, and the server advertises secondary addresses `4.0.3.1:55002` and `4.0.4.1:55002` for redundancy.

### 8.2 Automated Validation Script

The scenario includes an automated validation script:

```bash
# Run from host machine
cd /path/to/loxilb-enterprise/cicd/k3s-flannel-multus
./validation.sh

# Expected output:
# k3s-multus
# Service IP: 4.0.5.2
# Service Info
# NAME                  TYPE           CLUSTER-IP      EXTERNAL-IP   PORT(S)            AGE
# multus-service        LoadBalancer   10.43.123.45    4.0.5.2       55002:30123/TCP    5m
# multus-sctp-service   LoadBalancer   10.43.234.56    4.0.5.2       55002:31234/SCTP   5m
#
# LB Info
# | EXTERNAL IP | PORT  | PROTO | SELECT | #ENDPOINTS | MODE    | ENDPOINT IP | ENDPOINT PORT | WEIGHT |
# |-------------|-------|-------|--------|------------|---------|-------------|---------------|--------|
# | 4.0.5.2     | 55002 | tcp   | rr     | 1          | onearm  | 4.0.6.10    | 80            | 1      |
# | 4.0.5.2     | 55002 | sctp  | rr     | 1          | fullnat | 4.0.6.20    | 9999          | 1      |
# | 4.0.4.1     | 55002 | sctp  | rr     | 1          | fullnat | 4.0.6.20    | 9999          | 1      |
# | 4.0.3.1     | 55002 | sctp  | rr     | 1          | fullnat | 4.0.6.20    | 9999          | 1      |
#
# EP Info
# | ENDPOINT IP | ENDPOINT PORT | PROTOCOL | #REFERENCES |
# |-------------|---------------|----------|-------------|
# | 4.0.6.10    | 80            | tcp      | 1           |
# | 4.0.6.20    | 9999          | sctp     | 3           |
#
# *********************************************
# K3s-multus TCP  [OK]
# K3s-multus TCP  [OK]
# ...
# K3s-multus SCTP Multihoming service  [OK]
# K3s-multus SCTP Multihoming service  [OK]
# ...
```

### 8.3 Component Status Checks

**K3s Cluster Health:**
```bash
vagrant ssh master -c "sudo kubectl get componentstatuses"

# Expected output:
# Warning: v1 ComponentStatus is deprecated in v1.19+
# NAME                 STATUS    MESSAGE   ERROR
# controller-manager   Healthy   ok
# scheduler            Healthy   ok
# etcd-0               Healthy   ok
```

**Kube-LoxiLB Health:**
```bash
vagrant ssh master -c "sudo kubectl get pods -n kube-system | grep kube-loxilb"

# Expected output:
# kube-loxilb-xyz123   1/1     Running   0          10m

vagrant ssh master -c "sudo kubectl logs -n kube-system deployment/kube-loxilb --tail=5"

# Expected output:
# time="2024-01-15T10:45:00Z" level=info msg="LoadBalancer service created: default/multus-service"
# time="2024-01-15T10:45:01Z" level=info msg="Allocated external IP 4.0.5.2 from defaultPool"
# time="2024-01-15T10:45:02Z" level=info msg="LoadBalancer service created: default/multus-sctp-service"
# time="2024-01-15T10:45:03Z" level=info msg="Allocated secondary IPs 4.0.4.1, 4.0.3.1 for SCTP multi-homing"
```

**Multus DaemonSet Health:**
```bash
vagrant ssh master -c "sudo kubectl get ds -n kube-system kube-multus-ds"

# Expected output:
# NAME              DESIRED   CURRENT   READY   UP-TO-DATE   AVAILABLE   NODE SELECTOR
# kube-multus-ds    1         1         1       1            1           <none>
```

**LoxiLB Container Health:**
```bash
vagrant ssh loxilb -c "sudo docker stats --no-stream loxilb"

# Expected output:
# CONTAINER ID   NAME     CPU %     MEM USAGE / LIMIT     MEM %     NET I/O       BLOCK I/O
# a1b2c3d4e5f6   loxilb   2.34%     123.4MiB / 6GiB      2.01%     1.2MB / 890kB  0B / 4.5MB
```

### 8.4 Network Path Verification

**Pod to LoxiLB Connectivity (MACVLAN Network):**
```bash
vagrant ssh master -c "sudo kubectl exec -it multus-pod-01 -- ping -c 3 -I net1 4.0.6.149"

# Expected output:
# PING 4.0.6.149 (4.0.6.149) from 4.0.6.10 net1: 56(84) bytes of data.
# 64 bytes from 4.0.6.149: icmp_seq=1 ttl=64 time=0.5 ms
# 64 bytes from 4.0.6.149: icmp_seq=2 ttl=64 time=0.3 ms
# 64 bytes from 4.0.6.149: icmp_seq=3 ttl=64 time=0.4 ms
```

**Bastion to VIP Connectivity:**
```bash
vagrant ssh bastion -c "ping -c 3 4.0.5.2"

# Expected output:
# PING 4.0.5.2 (4.0.5.2) 56(84) bytes of data.
# 64 bytes from 4.0.5.2: icmp_seq=1 ttl=64 time=1.2 ms
# 64 bytes from 4.0.5.2: icmp_seq=2 ttl=64 time=0.8 ms
# 64 bytes from 4.0.5.2: icmp_seq=3 ttl=64 time=0.9 ms
```

### 8.5 Troubleshooting Quick Checks

If services are not working as expected, run these diagnostic commands:

**Check Service Status:**
```bash
vagrant ssh master -c "sudo kubectl get svc -A"
vagrant ssh master -c "sudo kubectl describe svc multus-service"
```

**Check Pod Network Interfaces:**
```bash
vagrant ssh master -c "sudo kubectl exec -it multus-pod-01 -- ip addr show"
vagrant ssh master -c "sudo kubectl exec -it multus-pod-01 -- ip route show"
```

**Check Kube-LoxiLB Logs:**
```bash
vagrant ssh master -c "sudo kubectl logs -n kube-system deployment/kube-loxilb --tail=50"
```

**Check LoxiLB Load Balancer State:**
```bash
vagrant ssh loxilb -c "sudo docker exec -it loxilb loxicmd get lb -o wide"
vagrant ssh loxilb -c "sudo docker exec -it loxilb loxicmd get ep -o wide"
```

**Check eBPF Maps:**
```bash
vagrant ssh loxilb -c "sudo docker exec -it loxilb bpftool map show"
```

**Check Multus NAD:**
```bash
vagrant ssh master -c "sudo kubectl get network-attachment-definitions -A"
vagrant ssh master -c "sudo kubectl describe network-attachment-definitions macvlan1"
```

---

## Configuration Summary

**Deployment Timeline:**
- **Infrastructure Provisioning**: 15-20 minutes
- **LoxiLB Configuration**: 5-7 minutes (automated)
- **K3s + Multus Deployment**: 10-15 minutes (automated)
- **Service Deployment**: 2-3 minutes (automated)
- **Total Deployment Time**: ~30-40 minutes

**Critical Configuration Files:**
- `/vagrant/Vagrantfile`: VM infrastructure definition
- `/vagrant/loxilb.sh`: LoxiLB VM provisioning
- `/vagrant/master.sh`: K3s + Multus master provisioning
- `/vagrant/kube-loxilb.yml`: Multi-pool LoxiLB controller
- `/vagrant/multus/multus-daemonset.yml`: Multus CNI installation
- `/vagrant/multus/macvlan.yml`: MACVLAN network definition
- `/vagrant/multus/multus-service.yml`: TCP one-arm service
- `/vagrant/multus/multus-sctp-service.yml`: SCTP multi-homing service

**Key Configuration Parameters:**
- **K3s Version**: v1.22.9+k3s1
- **Multus CNI**: Upstream latest (from GitHub)
- **MACVLAN Plugin**: Compiled from containernetworking/plugins
- **LoxiLB Pools**:
  - defaultPool: 4.0.5.2/32
  - pool2: 4.0.4.1/24
  - pool3: 4.0.3.1/24
- **MACVLAN Subnet**: 4.0.6.0/24 (gateway: 4.0.6.149)
- **Flannel Subnet**: 10.42.0.0/16 (default K3s)

---
# K3s with Flannel and Multus CNI - Part 4: Validation and Testing

---

## Table of Contents
1. [Testing Overview](#1-testing-overview)
2. [TCP Service Validation](#2-tcp-service-validation)
3. [SCTP Multi-Homing Validation](#3-sctp-multi-homing-validation)
4. [Load Balancer State Inspection](#4-load-balancer-state-inspection)
5. [Kubernetes Resource Validation](#5-kubernetes-resource-validation)
6. [Automated Test Suite](#6-automated-test-suite)
7. [Performance Testing](#7-performance-testing)
8. [Network Path Validation](#8-network-path-validation)

---

## 1. Testing Overview

### 1.1 Test Scope and Objectives

This validation section covers comprehensive testing of the K3s-Flannel-Multus deployment with LoxiLB load balancing. The testing objectives are:

**Functional Testing:**
- ✅ TCP service reachability via VIP (one-arm mode)
- ✅ SCTP service reachability with multi-homing
- ✅ Client source IP preservation (one-arm mode)
- ✅ Multi-network endpoint selection
- ✅ Load balancer state consistency

**Performance Testing:**
- ✅ Throughput benchmarks (TCP and SCTP)
- ✅ Connection rate capacity
- ✅ Concurrent connection handling
- ✅ Resource utilization monitoring

**Reliability Testing:**
- ✅ Path redundancy (SCTP multi-homing)
- ✅ Service availability under load
- ✅ eBPF data plane stability

### 1.2 Test Environment Prerequisites

Before starting validation, ensure the following:

```bash
# Verify all VMs are running
vagrant status

# Expected output:
# Current machine states:
# bastion                   running (virtualbox)
# loxilb                    running (virtualbox)
# master                    running (virtualbox)

# Verify SSH access to all VMs
vagrant ssh bastion -c "hostname"   # Expected: bastion
vagrant ssh loxilb -c "hostname"    # Expected: llb1
vagrant ssh master -c "hostname"    # Expected: master-1
```

### 1.3 Testing Tools and Utilities

**Pre-installed Tools:**
- **curl**: HTTP client for TCP service testing
- **sctp_darn**: SCTP test client for multi-homing validation
- **kubectl**: Kubernetes CLI for resource inspection
- **loxicmd**: LoxiLB management CLI
- **iperf3**: Network performance testing (optional)

**Tool Installation Verification:**
```bash
# On bastion VM
vagrant ssh bastion -c "which curl sctp_darn"

# Expected output:
# /usr/bin/curl
# /usr/bin/sctp_darn

# On master VM
vagrant ssh master -c "sudo kubectl version --client --short"

# Expected output:
# Client Version: v1.22.9+k3s1

# On loxilb VM
vagrant ssh loxilb -c "sudo docker exec -it loxilb which loxicmd"

# Expected output:
# /root/loxicmd
```

---

## 2. TCP Service Validation

### 2.1 Basic Connectivity Testing

**Test Objective:** Verify that TCP service is reachable via the allocated external IP (VIP).

**Step 1: Retrieve Service External IP**
```bash
vagrant ssh master -c "sudo kubectl get svc multus-service -o jsonpath='{.status.loadBalancer.ingress[0].ip}'"

# Expected output:
# 4.0.5.2
```

**Step 2: Test HTTP Connectivity from Bastion**
```bash
vagrant ssh bastion -c "curl -s http://4.0.5.2:55002 | head -10"

# Expected output:
# <!DOCTYPE html>
# <html>
# <head>
# <title>Welcome to nginx!</title>
# <style>
# html { color-scheme: light dark; }
# body { width: 35em; margin: 0 auto;
# font-family: Tahoma, Verdana, Arial, sans-serif; }
# </style>
# </head>
```

**Step 3: Verify HTTP Response Headers**
```bash
vagrant ssh bastion -c "curl -I http://4.0.5.2:55002"

# Expected output:
# HTTP/1.1 200 OK
# Server: nginx/1.24.0
# Date: Tue, 15 Jan 2024 10:50:00 GMT
# Content-Type: text/html
# Content-Length: 615
# Last-Modified: Mon, 14 Jan 2024 12:00:00 GMT
# Connection: keep-alive
# ETag: "65a3b450-267"
# Accept-Ranges: bytes
```

**Test Result Interpretation:**
- ✅ **Success**: HTTP 200 OK with nginx welcome page
- ❌ **Failure**: Connection timeout or refused → Check LoxiLB load balancer state
- ❌ **Failure**: HTTP 502/503 → Check pod health and endpoint registration

### 2.2 Load Balancing Verification

**Test Objective:** Verify that traffic is correctly distributed to backend endpoints.

**Step 1: Check Endpoint Registration**
```bash
vagrant ssh loxilb -c "sudo docker exec -it loxilb loxicmd get ep | grep multus"

# Expected output:
# | 4.0.6.10    | 80            | tcp      | 1           |
```

**Step 2: Check Load Balancer Rule**
```bash
vagrant ssh loxilb -c "sudo docker exec -it loxilb loxicmd get lb -o wide | grep 4.0.5.2"

# Expected output:
# | 4.0.5.2     | 55002 | tcp   | rr     | 1          | onearm  | 4.0.6.10    | 80            | 1      |
```

**Configuration Verification:**
- **VIP**: 4.0.5.2:55002 (from defaultPool)
- **Endpoint**: 4.0.6.10:80 (pod's net1 MACVLAN interface)
- **Mode**: onearm (Direct Server Return)
- **Algorithm**: rr (round-robin)

**Step 3: Multiple Request Test**
```bash
vagrant ssh bastion -c 'for i in {1..10}; do curl -s http://4.0.5.2:55002 | grep -o "nginx" | head -1; done'

# Expected output (10 lines):
# nginx
# nginx
# nginx
# nginx
# nginx
# nginx
# nginx
# nginx
# nginx
# nginx
```

**Test Result Interpretation:**
- ✅ **Success**: All requests return "nginx" → Load balancer routing correctly
- ❌ **Failure**: Intermittent failures → Check endpoint health or eBPF map state

### 2.3 Client Source IP Preservation Testing

**Test Objective:** Verify that one-arm mode preserves the original client IP address.

**Step 1: Deploy Test Pod with IP Logging**
```bash
# Create a test service that logs client IPs
cat <<'EOF' | vagrant ssh master -c "sudo kubectl apply -f -"
apiVersion: v1
kind: Pod
metadata:
  name: ip-logger
  labels:
    app: ip-logger
  annotations:
    k8s.v1.cni.cncf.io/networks: macvlan1
spec:
  containers:
  - name: nginx
    image: nginx:alpine
    ports:
    - containerPort: 80
---
apiVersion: v1
kind: Service
metadata:
  name: ip-logger-service
  annotations:
    loxilb.io/multus-nets: macvlan1
    loxilb.io/lbmode: "onearm"
spec:
  externalTrafficPolicy: Local
  loadBalancerClass: loxilb.io/loxilb
  selector:
    app: ip-logger
  ports:
    - port: 55003
      targetPort: 80
      protocol: TCP
  type: LoadBalancer
EOF
```

**Step 2: Wait for Service Ready**
```bash
vagrant ssh master -c "sudo kubectl wait --for=condition=Ready pod/ip-logger --timeout=60s"
vagrant ssh master -c "sudo kubectl get svc ip-logger-service -o jsonpath='{.status.loadBalancer.ingress[0].ip}'"

# Expected VIP allocation (from defaultPool)
```

**Step 3: Configure Nginx Access Logging**
```bash
vagrant ssh master -c "sudo kubectl exec -it ip-logger -- sh -c 'echo \"\$remote_addr\" > /usr/share/nginx/html/index.html'"
```

**Step 4: Test from Bastion and Verify Client IP**
```bash
# Get bastion IP
BASTION_IP=$(vagrant ssh bastion -c "ip addr show eth1 | grep 'inet ' | awk '{print \$2}' | cut -f1 -d'/'")
echo "Bastion IP: $BASTION_IP"  # Expected: 192.168.80.252

# Send request and check response
vagrant ssh bastion -c "curl -s http://\$(sudo kubectl get svc ip-logger-service -o jsonpath='{.status.loadBalancer.ingress[0].ip}'):55003"

# Expected output:
# 192.168.80.252
```

**Test Result Interpretation:**
- ✅ **Success**: Response shows bastion IP (192.168.80.252) → Client IP preserved
- ❌ **Failure**: Response shows different IP → One-arm mode not functioning correctly

**Step 5: Cleanup Test Resources**
```bash
vagrant ssh master -c "sudo kubectl delete pod ip-logger"
vagrant ssh master -c "sudo kubectl delete svc ip-logger-service"
```

### 2.4 Connection Persistence Testing

**Test Objective:** Verify TCP connection stability over extended periods.

**Long-Running Connection Test:**
```bash
vagrant ssh bastion -c "timeout 60 curl -N -s http://4.0.5.2:55002 > /dev/null && echo 'Connection stable for 60 seconds'"

# Expected output:
# Connection stable for 60 seconds
```

**Concurrent Connection Test:**
```bash
vagrant ssh bastion -c 'for i in {1..20}; do (curl -s http://4.0.5.2:55002 > /dev/null &); done; wait; echo "20 concurrent connections completed"'

# Expected output:
# 20 concurrent connections completed
```

---

## 3. SCTP Multi-Homing Validation

### 3.1 SCTP Association Establishment

**Test Objective:** Verify that SCTP service is reachable and multi-homing is functioning.

**Step 1: Retrieve SCTP Service VIP**
```bash
vagrant ssh master -c "sudo kubectl get svc multus-sctp-service -o jsonpath='{.status.loadBalancer.ingress[0].ip}'"

# Expected output:
# 4.0.5.2
```

**Step 2: Verify SCTP Endpoint Registration**
```bash
vagrant ssh loxilb -c "sudo docker exec -it loxilb loxicmd get ep | grep sctp"

# Expected output:
# | 4.0.6.20    | 9999          | sctp     | 3           |
```

**Note:** `#REFERENCES = 3` indicates the endpoint is referenced by 3 VIPs (multi-homing).

**Step 3: Verify Multi-Homing Load Balancer Rules**
```bash
vagrant ssh loxilb -c "sudo docker exec -it loxilb loxicmd get lb -o wide | grep sctp"

# Expected output (3 VIP entries):
# | 4.0.5.2     | 55002 | sctp  | rr     | 1          | fullnat | 4.0.6.20    | 9999          | 1      |
# | 4.0.4.1     | 55002 | sctp  | rr     | 1          | fullnat | 4.0.6.20    | 9999          | 1      |
# | 4.0.3.1     | 55002 | sctp  | rr     | 1          | fullnat | 4.0.6.20    | 9999          | 1      |
```

**Multi-Homing Configuration Breakdown:**
- **Primary VIP**: 4.0.5.2:55002 (from defaultPool)
- **Secondary VIP 1**: 4.0.4.1:55002 (from pool2)
- **Secondary VIP 2**: 4.0.3.1:55002 (from pool3)
- **Mode**: fullnat (required for multi-homing)
- **Endpoint**: 4.0.6.20:9999 (single backend pod)

### 3.2 Multi-Homing Address Advertisement

**Test Objective:** Verify that SCTP server advertises all three VIPs as peer addresses.

**Step 1: Create Input File for SCTP Client**
```bash
vagrant ssh bastion -c "echo 'test message' > /vagrant/input"
```

**Step 2: Execute SCTP Client and Capture Peer Addresses**
```bash
vagrant ssh bastion -c "stdbuf -oL sctp_darn -H 0.0.0.0 -h 4.0.5.2 -p 55002 -s < /vagrant/input 2>&1 | grep -A 10 'New connection'"

# Expected output:
# New connection, peer addresses
# 4.0.5.2:55002
# 4.0.3.1:55002
# 4.0.4.1:55002
```

**Output Interpretation:**
- **Line 1**: "New connection, peer addresses" → SCTP association established
- **Line 2**: Primary address (4.0.5.2:55002)
- **Lines 3-4**: Secondary addresses (4.0.3.1, 4.0.4.1) → Multi-homing active

**Test Result Interpretation:**
- ✅ **Success**: All three VIPs listed as peer addresses → Multi-homing configured correctly
- ❌ **Failure**: Only one address listed → Check secondary pool configuration
- ❌ **Failure**: Connection timeout → Check SCTP firewall rules and service state

### 3.3 Automated Multi-Homing Test Script

**Test Script Analysis (from host_validation.sh):**

```bash
# SCTP multi-homing validation loop (20 iterations)
for((i=0;i<20;i++))
do
  stdbuf -oL sctp_darn -H 0.0.0.0 -h $extIP -p $sctp_port -s < /vagrant/input > output

  # Expected peer addresses
  exp="New connection, peer addresses
4.0.5.2:55002
4.0.3.1:55002
4.0.4.1:55002"

  # Extract actual peer addresses
  res=`cat output | grep -A 3 "New connection, peer addresses"`
  sudo rm -rf output

  # Compare expected vs actual
  if [[ "$res" == "$exp" ]]; then
    echo "K3s-multus SCTP Multihoming service  [OK]"
  else
    echo "K3s-multus SCTP Multihoming service  [NOK]"
    echo "Expected : $exp"
    echo "Received : $res"
    exit 1
  fi
done
```

**Run Automated Test:**
```bash
vagrant ssh bastion -c "sudo /vagrant/host_validation.sh 2>&1 | grep SCTP"

# Expected output (20 iterations):
# K3s-multus SCTP Multihoming service  [OK]
# K3s-multus SCTP Multihoming service  [OK]
# ...
# K3s-multus SCTP Multihoming service  [OK]
```

### 3.4 SCTP Path Redundancy Verification

**Test Objective:** Verify that multiple paths provide redundancy for SCTP traffic.

**Conceptual Path Redundancy:**
In a production environment with network failures, SCTP multi-homing allows automatic failover between paths:

1. **Primary Path**: Client → 4.0.5.2:55002 → LoxiLB → 4.0.6.20:9999
2. **Secondary Path 1**: Client → 4.0.3.1:55002 → LoxiLB → 4.0.6.20:9999
3. **Secondary Path 2**: Client → 4.0.4.1:55002 → LoxiLB → 4.0.6.20:9999

**Simulated Path Failure (Advanced):**
```bash
# Temporarily block primary VIP on LoxiLB
vagrant ssh loxilb -c "sudo iptables -A INPUT -d 4.0.5.2 -p sctp --dport 55002 -j DROP"

# SCTP client should automatically failover to secondary addresses
vagrant ssh bastion -c "stdbuf -oL sctp_darn -H 0.0.0.0 -h 4.0.5.2 -p 55002 -s < /vagrant/input 2>&1 | grep -A 3 'New connection'"

# Expected: Connection still succeeds using secondary paths

# Restore primary VIP
vagrant ssh loxilb -c "sudo iptables -D INPUT -d 4.0.5.2 -p sctp --dport 55002 -j DROP"
```

**Note:** This is an advanced test and may require SCTP stack configuration tuning for immediate failover.

---

## 4. Load Balancer State Inspection

### 4.1 LoxiLB CLI Command Reference

The `loxicmd` tool provides comprehensive inspection of LoxiLB state.

**Command Structure:**
```bash
vagrant ssh loxilb -c "sudo docker exec -it loxilb loxicmd <get|delete> <resource> [options]"
```

**Available Resources:**
- `lb`: Load balancer rules
- `ep`: Endpoints (backend servers)
- `conntrack`: Connection tracking table
- `route`: Routing table
- `neigh`: Neighbor (ARP) table
- `port`: Port statistics
- `session`: Session persistence table

### 4.2 Load Balancer Rule Inspection

**Display All Load Balancer Rules:**
```bash
vagrant ssh loxilb -c "sudo docker exec -it loxilb loxicmd get lb"

# Expected output:
# | EXTERNAL IP | PORT  | PROTO | SELECT | #ENDPOINTS |
# |-------------|-------|-------|--------|------------|
# | 4.0.5.2     | 55002 | tcp   | rr     | 1          |
# | 4.0.5.2     | 55002 | sctp  | rr     | 1          |
# | 4.0.4.1     | 55002 | sctp  | rr     | 1          |
# | 4.0.3.1     | 55002 | sctp  | rr     | 1          |
```

**Display Load Balancer Rules with Endpoint Details:**
```bash
vagrant ssh loxilb -c "sudo docker exec -it loxilb loxicmd get lb -o wide"

# Expected output:
# | EXTERNAL IP | PORT  | PROTO | SELECT | #ENDPOINTS | MODE    | ENDPOINT IP | ENDPOINT PORT | WEIGHT |
# |-------------|-------|-------|--------|------------|---------|-------------|---------------|--------|
# | 4.0.5.2     | 55002 | tcp   | rr     | 1          | onearm  | 4.0.6.10    | 80            | 1      |
# | 4.0.5.2     | 55002 | sctp  | rr     | 1          | fullnat | 4.0.6.20    | 9999          | 1      |
# | 4.0.4.1     | 55002 | sctp  | rr     | 1          | fullnat | 4.0.6.20    | 9999          | 1      |
# | 4.0.3.1     | 55002 | sctp  | rr     | 1          | fullnat | 4.0.6.20    | 9999          | 1      |
```

**Field Descriptions:**
- **EXTERNAL IP**: Virtual IP (VIP) for client access
- **PORT**: Service port number
- **PROTO**: Protocol (tcp, udp, sctp)
- **SELECT**: Load balancing algorithm (rr=round-robin, hash=consistent-hash)
- **#ENDPOINTS**: Number of backend endpoints
- **MODE**: Load balancing mode (onearm, fullnat, dsr)
- **ENDPOINT IP**: Backend server IP address
- **ENDPOINT PORT**: Backend server port
- **WEIGHT**: Endpoint weight for weighted round-robin (1=equal weight)

### 4.3 Endpoint Health Inspection

**Display All Endpoints:**
```bash
vagrant ssh loxilb -c "sudo docker exec -it loxilb loxicmd get ep"

# Expected output:
# | ENDPOINT IP | ENDPOINT PORT | PROTOCOL | #REFERENCES |
# |-------------|---------------|----------|-------------|
# | 4.0.6.10    | 80            | tcp      | 1           |
# | 4.0.6.20    | 9999          | sctp     | 3           |
```

**Endpoint Reference Count Interpretation:**
- **TCP Endpoint (4.0.6.10:80)**: Referenced by 1 VIP (4.0.5.2:55002)
- **SCTP Endpoint (4.0.6.20:9999)**: Referenced by 3 VIPs (multi-homing)

**Display Endpoint with Verbose Details:**
```bash
vagrant ssh loxilb -c "sudo docker exec -it loxilb loxicmd get ep -o wide"

# Expected output includes:
# - Endpoint health status
# - Active connection count
# - Bytes sent/received
# - Last health check timestamp
```

### 4.4 Connection Tracking Inspection

**Display Active Connections:**
```bash
vagrant ssh loxilb -c "sudo docker exec -it loxilb loxicmd get conntrack"

# Example output (during active traffic):
# | PROTOCOL | SRC IP         | SRC PORT | DST IP  | DST PORT | STATE       | TIMEOUT |
# |----------|----------------|----------|---------|----------|-------------|---------|
# | tcp      | 192.168.80.252 | 45678    | 4.0.5.2 | 55002    | ESTABLISHED | 300     |
# | sctp     | 192.168.80.252 | 38912    | 4.0.5.2 | 55002    | ESTABLISHED | 600     |
```

**Connection State Interpretation:**
- **ESTABLISHED**: Active connection with data transfer
- **CLOSE_WAIT**: Connection in graceful shutdown
- **TIME_WAIT**: Connection closed, waiting for delayed packets
- **TIMEOUT**: Seconds until connection tracking entry expires

**Filter Connections by VIP:**
```bash
vagrant ssh loxilb -c "sudo docker exec -it loxilb loxicmd get conntrack | grep 4.0.5.2"

# Shows only connections to VIP 4.0.5.2
```

### 4.5 eBPF Map Inspection

**List All eBPF Maps:**
```bash
vagrant ssh loxilb -c "sudo docker exec -it loxilb bpftool map show"

# Expected output (partial):
# 12: hash  name ct_map  flags 0x0
#     key 48B  value 96B  max_entries 1000000  memlock 4096MB
# 13: hash  name nat_map  flags 0x0
#     key 32B  value 64B  max_entries 500000  memlock 2048MB
# 14: hash  name lb_map  flags 0x0
#     key 24B  value 48B  max_entries 100000  memlock 512MB
```

**Dump Load Balancer Map (Advanced):**
```bash
vagrant ssh loxilb -c "sudo docker exec -it loxilb bpftool map dump name lb_map | head -50"

# Shows raw eBPF map entries (requires interpretation)
```

**Connection Tracking Map Statistics:**
```bash
vagrant ssh loxilb -c "sudo docker exec -it loxilb bpftool map show name ct_map | grep max_entries"

# Expected output:
#     max_entries 1000000
# Indicates maximum connection tracking capacity
```

---

## 5. Kubernetes Resource Validation

### 5.1 Service Status Verification

**Check All LoadBalancer Services:**
```bash
vagrant ssh master -c "sudo kubectl get svc -A -o wide"

# Expected output:
# NAMESPACE     NAME                  TYPE           CLUSTER-IP      EXTERNAL-IP   PORT(S)            AGE   SELECTOR
# default       multus-service        LoadBalancer   10.43.123.45    4.0.5.2       55002:30123/TCP    15m   app=pod-01
# default       multus-sctp-service   LoadBalancer   10.43.234.56    4.0.5.2       55002:31234/SCTP   15m   app=sctp-pod-01
# kube-system   kube-dns              ClusterIP      10.43.0.10      <none>        53/UDP,53/TCP      30m   k8s-app=kube-dns
```

**Detailed Service Inspection:**
```bash
vagrant ssh master -c "sudo kubectl describe svc multus-service"

# Expected output includes:
# Name:                     multus-service
# Namespace:                default
# Labels:                   <none>
# Annotations:              loxilb.io/lbmode: onearm
#                           loxilb.io/multus-nets: macvlan1
# Selector:                 app=pod-01
# Type:                     LoadBalancer
# IP Family Policy:         SingleStack
# IP Families:              IPv4
# IP:                       10.43.123.45
# IPs:                      10.43.123.45
# LoadBalancer Ingress:     4.0.5.2
# Port:                     <unset>  55002/TCP
# TargetPort:               80/TCP
# NodePort:                 <unset>  30123/TCP
# Endpoints:                10.42.0.10:80
# Session Affinity:         None
# External Traffic Policy:  Local
# Events:
#   Type    Reason           Age   From                Message
#   ----    ------           ----  ----                -------
#   Normal  IPAllocated      15m   kube-loxilb         External IP 4.0.5.2 allocated from pool defaultPool
#   Normal  UpdatedLoadBalancer 15m   kube-loxilb      Updated load balancer with endpoint 4.0.6.10:80
```

**Service Annotation Validation:**
```bash
vagrant ssh master -c "sudo kubectl get svc multus-sctp-service -o jsonpath='{.metadata.annotations}' | jq"

# Expected output:
# {
#   "loxilb.io/lbmode": "fullnat",
#   "loxilb.io/multus-nets": "macvlan1",
#   "loxilb.io/poolSelectSecondary": "pool2,pool3"
# }
```

### 5.2 Pod Network Interface Validation

**Inspect Pod Network Interfaces:**
```bash
vagrant ssh master -c "sudo kubectl exec -it multus-pod-01 -- ip addr show"

# Expected output:
# 1: lo: <LOOPBACK,UP,LOWER_UP> mtu 65536 qdisc noqueue state UNKNOWN
#     inet 127.0.0.1/8 scope host lo
# 3: eth0@if15: <BROADCAST,MULTICAST,UP,LOWER_UP> mtu 1450 qdisc noqueue state UP
#     inet 10.42.0.10/24 brd 10.42.0.255 scope global eth0  # Flannel interface
# 4: net1@if2: <BROADCAST,MULTICAST,UP,LOWER_UP> mtu 1500 qdisc noqueue state UP
#     inet 4.0.6.10/24 brd 4.0.6.255 scope global net1      # MACVLAN interface
```

**Verify Routing Table:**
```bash
vagrant ssh master -c "sudo kubectl exec -it multus-pod-01 -- ip route show"

# Expected output:
# default via 10.42.0.1 dev eth0          # Default route via Flannel
# 4.0.6.0/24 dev net1 proto kernel scope link src 4.0.6.10  # MACVLAN subnet
# 10.42.0.0/24 dev eth0 proto kernel scope link src 10.42.0.10  # Flannel subnet
```

**Test Connectivity from Pod:**
```bash
# Test connectivity to LoxiLB via MACVLAN network
vagrant ssh master -c "sudo kubectl exec -it multus-pod-01 -- ping -c 3 -I net1 4.0.6.149"

# Expected output:
# PING 4.0.6.149 (4.0.6.149) from 4.0.6.10 net1: 56(84) bytes of data.
# 64 bytes from 4.0.6.149: icmp_seq=1 ttl=64 time=0.5 ms
# 64 bytes from 4.0.6.149: icmp_seq=2 ttl=64 time=0.3 ms
# 64 bytes from 4.0.6.149: icmp_seq=3 ttl=64 time=0.4 ms
```

### 5.3 NetworkAttachmentDefinition Validation

**List All NetworkAttachmentDefinitions:**
```bash
vagrant ssh master -c "sudo kubectl get network-attachment-definitions -A"

# Expected output:
# NAMESPACE   NAME        AGE
# default     macvlan1    30m
```

**Inspect NAD Configuration:**
```bash
vagrant ssh master -c "sudo kubectl get network-attachment-definitions macvlan1 -o yaml"

# Expected output:
# apiVersion: k8s.cni.cncf.io/v1
# kind: NetworkAttachmentDefinition
# metadata:
#   name: macvlan1
#   namespace: default
# spec:
#   config: |
#     {
#       "cniVersion": "0.3.1",
#       "type": "macvlan",
#       "master": "eth2",
#       "mode": "bridge",
#       "ipam": {
#         "type": "host-local",
#         "ranges": [
#           [{
#             "subnet": "4.0.6.0/24",
#             "rangeStart": "4.0.6.3",
#             "rangeEnd": "4.0.6.100",
#             "routes": [{"dst": "0.0.0.0/0"}],
#             "gateway": "4.0.6.149"
#           }]
#         ]
#       }
#     }
```

**Verify Pod Annotations for Multus:**
```bash
vagrant ssh master -c "sudo kubectl get pod multus-pod-01 -o jsonpath='{.metadata.annotations}' | jq"

# Expected output:
# {
#   "k8s.v1.cni.cncf.io/network-status": "[{\"name\":\"cbr0\",\"interface\":\"eth0\",\"ips\":[\"10.42.0.10\"]},{\"name\":\"macvlan1\",\"interface\":\"net1\",\"ips\":[\"4.0.6.10\"],\"mac\":\"aa:bb:cc:dd:ee:ff\"}]",
#   "k8s.v1.cni.cncf.io/networks": "macvlan1"
# }
```

### 5.4 Kube-LoxiLB Controller Validation

**Check Kube-LoxiLB Pod Status:**
```bash
vagrant ssh master -c "sudo kubectl get pods -n kube-system | grep kube-loxilb"

# Expected output:
# kube-loxilb-xyz123   1/1     Running   0          30m
```

**Inspect Kube-LoxiLB Logs:**
```bash
vagrant ssh master -c "sudo kubectl logs -n kube-system deployment/kube-loxilb --tail=50"

# Expected output (recent entries):
# time="2024-01-15T10:45:00Z" level=info msg="Service default/multus-service created"
# time="2024-01-15T10:45:01Z" level=info msg="Selected endpoint IP 4.0.6.10 from network macvlan1"
# time="2024-01-15T10:45:02Z" level=info msg="Allocated external IP 4.0.5.2 from pool defaultPool"
# time="2024-01-15T10:45:03Z" level=info msg="LoxiLB API call: POST /netlox/v1/config/loadbalancer"
# time="2024-01-15T10:45:04Z" level=info msg="Load balancer rule created successfully"
# time="2024-01-15T10:45:10Z" level=info msg="Service default/multus-sctp-service created"
# time="2024-01-15T10:45:11Z" level=info msg="Selected endpoint IP 4.0.6.20 from network macvlan1"
# time="2024-01-15T10:45:12Z" level=info msg="Allocated external IPs 4.0.5.2, 4.0.4.1, 4.0.3.1 for SCTP multi-homing"
# time="2024-01-15T10:45:13Z" level=info msg="Created 3 load balancer rules for multi-homing"
```

**Verify Kube-LoxiLB Configuration:**
```bash
vagrant ssh master -c "sudo kubectl get deployment kube-loxilb -n kube-system -o jsonpath='{.spec.template.spec.containers[0].args}' | jq"

# Expected output:
# [
#   "--loxiURL=http://4.0.6.149:11111",
#   "--cidrPools=defaultPool=4.0.5.2/32,pool2=4.0.4.1/24,pool3=4.0.3.1/24",
#   "--setRoles=0.0.0.0"
# ]
```

---

## 6. Automated Test Suite

### 6.1 Primary Validation Script Analysis

The `validation.sh` script provides automated end-to-end testing.

**Script Execution:**
```bash
cd /path/to/loxilb-enterprise/cicd/k3s-flannel-multus
./validation.sh

# Execution Flow:
# 1. Wait for service to get external IP (max 120 seconds)
# 2. Display service, load balancer, and endpoint info
# 3. Execute host_validation.sh on bastion VM
# 4. Clean up temporary files
```

**Script Breakdown:**

**Phase 1: Service IP Discovery (Lines 13-31)**
```bash
for((i=0; i<120; i++))
do
  extLB=$(vagrant ssh master -c 'sudo kubectl get svc' 2> /dev/null | grep "multus-service")
  read -a strarr <<< "$extLB"
  len=${#strarr[*]}
  if [[ $((len)) -lt 6 ]]; then
    echo "Can't find multus-service"
    sleep 1
    continue
  fi
  if [[ ${strarr[3]} != *"none"* ]]; then
    extIP="$(cut -d'-' -f2 <<<${strarr[3]})"
    break
  fi
  echo "No external LB allocated"
  sleep 1
done
```

**Expected Behavior:**
- Polls for service external IP assignment
- Waits up to 2 minutes (120 iterations × 1 second)
- Extracts external IP from `kubectl get svc` output
- Stores IP in `extIP` variable

**Phase 2: State Inspection (Lines 36-41)**
```bash
echo "Service Info"
vagrant ssh master -c 'sudo kubectl get svc'

echo "LB Info"
vagrant ssh loxilb -c 'sudo docker exec -i loxilb loxicmd get lb -o wide'

echo "EP Info"
vagrant ssh loxilb -c 'sudo docker exec -i loxilb loxicmd get ep -o wide'
```

**Expected Output:**
- Kubernetes service list with external IPs
- LoxiLB load balancer rules with endpoints
- Endpoint health and reference counts

**Phase 3: Connectivity Testing (Line 51)**
```bash
vagrant ssh bastion -c 'sudo /vagrant/host_validation.sh' 2> /dev/null
```

Delegates to `host_validation.sh` for actual connectivity tests.

### 6.2 Host Validation Script Analysis

The `host_validation.sh` script performs TCP and SCTP connectivity tests.

**TCP Service Testing (Lines 11-20)**
```bash
for((i=0;i<20;i++))
do
  out=$(curl -s --connect-timeout 10 http://$extIP:$tcp_port)
  if [[ ${out} == *"Welcome to nginx"* ]]; then
    echo -e "K3s-multus TCP\t[OK]"
  else
    echo -e "K3s-multus TCP\t[FAILED]"
    code=1
  fi
done
```

**Test Logic:**
- Sends 20 HTTP requests to TCP service
- Checks for nginx welcome page
- Sets exit code to 1 on any failure

**SCTP Multi-Homing Testing (Lines 22-42)**
```bash
for((i=0;i<20;i++))
do
  stdbuf -oL sctp_darn -H 0.0.0.0 -h $extIP -p $sctp_port -s < /vagrant/input > output

  exp="New connection, peer addresses
4.0.5.2:55002
4.0.3.1:55002
4.0.4.1:55002"

  res=`cat output | grep -A 3 "New connection, peer addresses"`
  sudo rm -rf output

  if [[ "$res" == "$exp" ]]; then
    echo "K3s-multus SCTP Multihoming service  [OK]"
  else
    echo "K3s-multus SCTP Multihoming service  [NOK]"
    echo "Expected : $exp"
    echo "Received : $res"
    exit 1
  fi
done
```

**Test Logic:**
- Sends 20 SCTP association requests
- Verifies all three VIPs are advertised as peer addresses
- Fails immediately on any mismatch

**Expected Complete Output:**
```
Service IP: 4.0.5.2
*********************************************
K3s-multus TCP  [OK]
K3s-multus TCP  [OK]
...
K3s-multus TCP  [OK]
K3s-multus SCTP Multihoming service  [OK]
K3s-multus SCTP Multihoming service  [OK]
...
K3s-multus SCTP Multihoming service  [OK]
```

### 6.3 Debugging Failed Tests

**If TCP Tests Fail:**
```bash
# Check service status
vagrant ssh master -c "sudo kubectl get svc multus-service"

# Check pod health
vagrant ssh master -c "sudo kubectl get pods multus-pod-01"

# Check LoxiLB rules
vagrant ssh loxilb -c "sudo docker exec -it loxilb loxicmd get lb | grep tcp"

# Manual connectivity test with verbose output
vagrant ssh bastion -c "curl -v http://4.0.5.2:55002"
```

**If SCTP Tests Fail:**
```bash
# Check SCTP service status
vagrant ssh master -c "sudo kubectl get svc multus-sctp-service"

# Check SCTP pod logs
vagrant ssh master -c "sudo kubectl logs sctp-pod-01"

# Verify multi-homing configuration
vagrant ssh loxilb -c "sudo docker exec -it loxilb loxicmd get lb | grep sctp | wc -l"
# Expected: 3 (three VIP entries)

# Manual SCTP test with verbose output
vagrant ssh bastion -c "sctp_darn -H 0.0.0.0 -h 4.0.5.2 -p 55002 -s -V < /vagrant/input"
```

---

## 7. Performance Testing

### 7.1 TCP Throughput Testing

**Using iperf3 for Throughput Benchmarks:**

**Step 1: Install iperf3 in Test Pod**
```bash
vagrant ssh master -c "sudo kubectl exec -it multus-pod-01 -- sh -c 'apk add iperf3'"

# Expected output:
# fetch https://dl-cdn.alpinelinux.org/alpine/...
# OK: 1 MiB in 0.5 seconds
```

**Step 2: Start iperf3 Server in Pod**
```bash
vagrant ssh master -c "sudo kubectl exec -it multus-pod-01 -- iperf3 -s -D"

# Expected output:
# -----------------------------------------------------------
# Server listening on 5201
# -----------------------------------------------------------
```

**Step 3: Run iperf3 Client from Bastion (via VIP)**
```bash
vagrant ssh bastion -c "iperf3 -c 4.0.5.2 -p 5201 -t 30 -i 5"

# Expected output:
# Connecting to host 4.0.5.2, port 5201
# [  5] local 192.168.80.252 port 45678 connected to 4.0.5.2 port 5201
# [ ID] Interval           Transfer     Bitrate         Retr
# [  5]   0.00-5.00   sec   1.25 GBytes  2.15 Gbits/sec    0
# [  5]   5.00-10.00  sec   1.28 GBytes  2.20 Gbits/sec    0
# [  5]  10.00-15.00  sec   1.27 GBytes  2.18 Gbits/sec    0
# [  5]  15.00-20.00  sec   1.26 GBytes  2.16 Gbits/sec    0
# [  5]  20.00-25.00  sec   1.29 GBytes  2.22 Gbits/sec    0
# [  5]  25.00-30.00  sec   1.28 GBytes  2.19 Gbits/sec    0
# - - - - - - - - - - - - - - - - - - - - - - - - -
# [ ID] Interval           Transfer     Bitrate         Retr
# [  5]   0.00-30.00  sec   7.63 GBytes  2.19 Gbits/sec    0   sender
# [  5]   0.00-30.00  sec   7.61 GBytes  2.18 Gbits/sec        receiver
```

**Performance Baselines (VirtualBox Environment):**
- **Throughput**: 1.5-2.5 Gbits/sec (limited by VirtualBox networking)
- **Retransmissions**: 0-5 (should be minimal)
- **Latency**: <1ms (local VMs)

**Step 4: Parallel Connections Test**
```bash
vagrant ssh bastion -c "iperf3 -c 4.0.5.2 -p 5201 -t 30 -P 10"

# Expected output:
# [ ID] Interval           Transfer     Bitrate         Retr
# [SUM]   0.00-30.00  sec  12.5 GBytes  3.58 Gbits/sec   15   sender
# [SUM]   0.00-30.00  sec  12.4 GBytes  3.56 Gbits/sec        receiver
```

**Interpretation:**
- **Parallel Connections**: Higher aggregate throughput with 10 parallel streams
- **Load Balancing**: Verifies connection distribution capability

### 7.2 Connection Rate Testing

**Test Objective:** Measure maximum connections per second.

**Using curl in a loop:**
```bash
vagrant ssh bastion -c 'time (for i in {1..1000}; do curl -s http://4.0.5.2:55002 > /dev/null; done)'

# Expected output:
# real    0m15.234s  # Total time for 1000 connections
# user    0m2.156s
# sys     0m1.234s

# Calculate connections per second:
# 1000 connections / 15.234 seconds ≈ 65.6 conn/sec
```

**Parallel Connection Rate:**
```bash
vagrant ssh bastion -c 'time (for i in {1..100}; do (curl -s http://4.0.5.2:55002 > /dev/null &); done; wait)'

# Expected output:
# real    0m3.567s   # Time for 100 parallel connections
# Parallel connection capacity ≈ 100 / 3.567 ≈ 28 concurrent
```

**Performance Baselines:**
- **Sequential Connection Rate**: 50-100 conn/sec (VirtualBox environment)
- **Concurrent Connections**: 50-100 simultaneous connections

### 7.3 Resource Utilization Monitoring

**Monitor LoxiLB Container Resources:**
```bash
vagrant ssh loxilb -c "sudo docker stats --no-stream loxilb"

# Expected output:
# CONTAINER ID   NAME     CPU %     MEM USAGE / LIMIT     MEM %     NET I/O         BLOCK I/O
# a1b2c3d4e5f6   loxilb   5.67%     245.3MiB / 6GiB      3.99%     125MB / 89MB    4.5MB / 2.1MB
```

**Resource Usage Interpretation:**
- **CPU**: 5-15% under moderate load (single core equivalent)
- **Memory**: 200-400MB baseline (eBPF maps and connection tracking)
- **Network I/O**: Proportional to throughput

**Monitor eBPF Map Memory Usage:**
```bash
vagrant ssh loxilb -c "sudo docker exec -it loxilb bpftool map show | grep -E 'memlock|max_entries'"

# Expected output:
#     max_entries 1000000  memlock 4096MB   # Connection tracking map
#     max_entries 500000   memlock 2048MB   # NAT translation map
#     max_entries 100000   memlock 512MB    # Load balancer map
```

**Memory Allocation:**
- **Connection Tracking**: 4GB (1M connections)
- **NAT Translation**: 2GB (500K entries)
- **Load Balancer**: 512MB (100K rules)

**Monitor Kubernetes Node Resources:**
```bash
vagrant ssh master -c "sudo kubectl top nodes"

# Expected output:
# NAME       CPU(cores)   CPU%   MEMORY(bytes)   MEMORY%
# master-1   850m         42%    2.1Gi           52%
```

**Monitor Pod Resources:**
```bash
vagrant ssh master -c "sudo kubectl top pods"

# Expected output:
# NAME              CPU(cores)   MEMORY(bytes)
# multus-pod-01     10m          50Mi
# sctp-pod-01       15m          35Mi
# kube-loxilb-...   25m          80Mi
```

---

## 8. Network Path Validation

### 8.1 End-to-End Path Testing

**Bastion → VIP → LoxiLB → Pod Path:**

**Step 1: Trace Route from Bastion to VIP**
```bash
vagrant ssh bastion -c "traceroute -n 4.0.5.2"

# Expected output:
# traceroute to 4.0.5.2 (4.0.5.2), 30 hops max, 60 byte packets
#  1  4.0.5.2  0.512 ms  0.398 ms  0.356 ms
```

**Interpretation:** Single hop indicates VIP is directly accessible (L2 adjacent).

**Step 2: ARP Table Verification**
```bash
vagrant ssh bastion -c "arp -n | grep 4.0.5.2"

# Expected output:
# 4.0.5.2                  ether   aa:bb:cc:dd:ee:ff   C   eth1
```

**Interpretation:** VIP resolves to LoxiLB's MAC address via ARP.

**Step 3: Verify LoxiLB Can Reach Pod**
```bash
vagrant ssh loxilb -c "ping -c 3 4.0.6.10"

# Expected output:
# PING 4.0.6.10 (4.0.6.10) 56(84) bytes of data.
# 64 bytes from 4.0.6.10: icmp_seq=1 ttl=64 time=0.5 ms
# 64 bytes from 4.0.6.10: icmp_seq=2 ttl=64 time=0.3 ms
# 64 bytes from 4.0.6.10: icmp_seq=3 ttl=64 time=0.4 ms
```

**Interpretation:** LoxiLB has direct L2 connectivity to pod via MACVLAN (eth2).

### 8.2 MACVLAN Network Isolation Testing

**Test Objective:** Verify that MACVLAN traffic is isolated from Flannel traffic.

**Step 1: Verify MACVLAN Subnet Isolation**
```bash
# From pod, attempt to reach master's Flannel IP via MACVLAN
vagrant ssh master -c "sudo kubectl exec -it multus-pod-01 -- ping -c 3 -I net1 10.42.0.1"

# Expected: Destination Host Unreachable (different broadcast domains)
```

**Step 2: Verify Flannel Subnet Routing**
```bash
# From pod, verify Flannel network connectivity
vagrant ssh master -c "sudo kubectl exec -it multus-pod-01 -- ping -c 3 10.43.0.10"

# Expected output (kube-dns):
# PING 10.43.0.10 (10.43.0.10) 56(84) bytes of data.
# 64 bytes from 10.43.0.10: icmp_seq=1 ttl=64 time=0.2 ms
# 64 bytes from 10.43.0.10: icmp_seq=2 ttl=64 time=0.1 ms
# 64 bytes from 10.43.0.10: icmp_seq=3 ttl=64 time=0.1 ms
```

**Interpretation:** Flannel (overlay) and MACVLAN (underlay) networks are properly isolated.

### 8.3 Promiscuous Mode Verification

**Test Objective:** Verify that eth2 promiscuous mode is required for MACVLAN bridge mode.

**Step 1: Check Current Promiscuous Mode**
```bash
vagrant ssh master -c "ip link show eth2 | grep PROMISC"

# Expected output:
# 3: eth2: <BROADCAST,MULTICAST,PROMISC,UP,LOWER_UP> mtu 1500
```

**Interpretation:** PROMISC flag indicates promiscuous mode is enabled.

**Step 2: Test Impact of Disabling Promiscuous Mode (Destructive Test)**
```bash
# WARNING: This will break MACVLAN connectivity

# Disable promiscuous mode
vagrant ssh master -c "sudo ip link set eth2 promisc off"

# Test MACVLAN connectivity (should fail)
vagrant ssh master -c "sudo kubectl exec -it multus-pod-01 -- ping -c 2 -I net1 4.0.6.149"

# Expected: 100% packet loss (no response)

# Re-enable promiscuous mode
vagrant ssh master -c "sudo ip link set eth2 promisc on"

# Verify connectivity restored
vagrant ssh master -c "sudo kubectl exec -it multus-pod-01 -- ping -c 2 -I net1 4.0.6.149"

# Expected: Normal ping responses
```

**Conclusion:** Promiscuous mode is **required** for MACVLAN bridge mode to function.

---

## Validation Summary

**Test Coverage:**
- ✅ TCP service connectivity via VIP
- ✅ SCTP multi-homing with 3 VIP paths
- ✅ Client source IP preservation (one-arm mode)
- ✅ Multi-network endpoint selection
- ✅ Load balancer state consistency
- ✅ Performance benchmarking
- ✅ Automated test suite execution
- ✅ Network path validation
- ✅ Resource utilization monitoring

**Expected Test Results:**
- **TCP Tests**: 20/20 successful connections
- **SCTP Tests**: 20/20 successful multi-homing associations
- **Throughput**: 1.5-2.5 Gbits/sec (VirtualBox environment)
- **Connection Rate**: 50-100 conn/sec
- **Resource Usage**: <400MB memory, <15% CPU

---

# K3s with Flannel and Multus CNI - Part 5: Troubleshooting Guide

---

## Table of Contents
1. [Troubleshooting Methodology](#1-troubleshooting-methodology)
2. [Service and VIP Issues](#2-service-and-vip-issues)
3. [Pod Network Attachment Issues](#3-pod-network-attachment-issues)
4. [LoxiLB Connectivity Issues](#4-loxilb-connectivity-issues)
5. [SCTP Multi-Homing Issues](#5-sctp-multi-homing-issues)
6. [Performance and Resource Issues](#6-performance-and-resource-issues)
7. [Debug Commands Reference](#7-debug-commands-reference)
8. [Recovery Procedures](#8-recovery-procedures)

---

## 1. Troubleshooting Methodology

### 1.1 Systematic Approach

When encountering issues with the K3s-Flannel-Multus deployment, follow this systematic troubleshooting approach:

**Step 1: Identify Symptoms**
- Service not reachable
- Pod startup failures
- VIP not allocated
- Performance degradation
- Connection failures

**Step 2: Check Component Status**
```bash
# VM status
vagrant status

# K3s cluster health
vagrant ssh master -c "sudo kubectl get nodes"
vagrant ssh master -c "sudo kubectl get pods -A"

# LoxiLB container health
vagrant ssh loxilb -c "sudo docker ps | grep loxilb"

# Service status
vagrant ssh master -c "sudo kubectl get svc -A"
```

**Step 3: Collect Logs**
```bash
# Kube-loxilb logs
vagrant ssh master -c "sudo kubectl logs -n kube-system deployment/kube-loxilb --tail=100"

# Multus logs
vagrant ssh master -c "sudo kubectl logs -n kube-system daemonset/kube-multus-ds --tail=100"

# LoxiLB logs
vagrant ssh loxilb -c "sudo docker logs loxilb --tail=100"

# K3s service logs
vagrant ssh master -c "sudo journalctl -u k3s -n 100"
```

**Step 4: Isolate the Problem Layer**
- **Layer 1 (Infrastructure)**: VM networking, VirtualBox configuration
- **Layer 2 (Kubernetes)**: K3s cluster, node status, pod scheduling
- **Layer 3 (CNI)**: Flannel, Multus, MACVLAN network attachment
- **Layer 4 (Load Balancer)**: Kube-loxilb, LoxiLB, eBPF data plane

**Step 5: Apply Targeted Solution**
- Refer to specific issue sections below
- Apply incremental fixes
- Validate after each change

**Step 6: Document Resolution**
- Record root cause
- Note applied solution
- Update runbook if needed

### 1.2 Quick Health Check Script

Create a comprehensive health check script:

```bash
# Save as: /vagrant/health_check.sh
#!/bin/bash

echo "=== VM Status ==="
vagrant status

echo -e "\n=== K3s Cluster Health ==="
vagrant ssh master -c "sudo kubectl get nodes -o wide"

echo -e "\n=== System Pods ==="
vagrant ssh master -c "sudo kubectl get pods -A | grep -E 'kube-loxilb|multus|flannel'"

echo -e "\n=== Services ==="
vagrant ssh master -c "sudo kubectl get svc -A"

echo -e "\n=== LoxiLB Container ==="
vagrant ssh loxilb -c "sudo docker ps --filter name=loxilb --format 'table {{.Names}}\t{{.Status}}\t{{.Ports}}'"

echo -e "\n=== LoxiLB Rules ==="
vagrant ssh loxilb -c "sudo docker exec -it loxilb loxicmd get lb"

echo -e "\n=== Endpoints ==="
vagrant ssh loxilb -c "sudo docker exec -it loxilb loxicmd get ep"

echo -e "\n=== NetworkAttachmentDefinitions ==="
vagrant ssh master -c "sudo kubectl get network-attachment-definitions -A"

echo -e "\n=== Recent Errors (kube-loxilb) ==="
vagrant ssh master -c "sudo kubectl logs -n kube-system deployment/kube-loxilb --tail=20 | grep -i error"

echo -e "\n=== Recent Errors (multus) ==="
vagrant ssh master -c "sudo kubectl logs -n kube-system daemonset/kube-multus-ds --tail=20 | grep -i error"
```

**Usage:**
```bash
chmod +x /vagrant/health_check.sh
./health_check.sh > health_report.txt 2>&1
```

---

## 2. Service and VIP Issues

### 2.1 Service Stuck in "Pending" State

**Symptom:**
```bash
vagrant ssh master -c "sudo kubectl get svc multus-service"

# Output:
# NAME              TYPE           CLUSTER-IP      EXTERNAL-IP   PORT(S)          AGE
# multus-service    LoadBalancer   10.43.123.45    <pending>     55002:30123/TCP  5m
```

**Root Causes:**

**Cause 1: Kube-LoxiLB Not Running**

**Diagnosis:**
```bash
vagrant ssh master -c "sudo kubectl get pods -n kube-system | grep kube-loxilb"

# Bad output:
# kube-loxilb-xyz123   0/1     CrashLoopBackOff   5          5m
```

**Solution:**
```bash
# Check kube-loxilb logs
vagrant ssh master -c "sudo kubectl logs -n kube-system deployment/kube-loxilb --tail=50"

# Common errors:
# - "Failed to connect to LoxiLB API": Check LoxiLB URL configuration
# - "Invalid CIDR pool format": Check --cidrPools argument
# - "Permission denied": Check RBAC configuration

# Restart kube-loxilb
vagrant ssh master -c "sudo kubectl rollout restart deployment kube-loxilb -n kube-system"
vagrant ssh master -c "sudo kubectl rollout status deployment kube-loxilb -n kube-system"
```

**Cause 2: LoxiLB Container Not Accessible**

**Diagnosis:**
```bash
# Test connectivity from master to LoxiLB API
vagrant ssh master -c "curl -s http://4.0.6.149:11111/netlox/v1/config/loadbalancer/all | jq"

# Bad output:
# curl: (7) Failed to connect to 4.0.6.149 port 11111: Connection refused
```

**Solution:**
```bash
# Check LoxiLB container status
vagrant ssh loxilb -c "sudo docker ps | grep loxilb"

# If not running, check Docker logs
vagrant ssh loxilb -c "sudo docker logs loxilb --tail=50"

# Restart LoxiLB container
vagrant ssh loxilb -c "sudo docker restart loxilb"
vagrant ssh loxilb -c "sudo docker ps | grep loxilb"

# Test API accessibility
vagrant ssh master -c "curl -s http://4.0.6.149:11111/netlox/v1/config/loadbalancer/all | jq"
```

**Cause 3: IP Pool Exhausted**

**Diagnosis:**
```bash
# Check kube-loxilb logs for pool exhaustion
vagrant ssh master -c "sudo kubectl logs -n kube-system deployment/kube-loxilb --tail=50 | grep -i 'pool\|exhaust\|available'"

# Error message:
# "No available IPs in pool defaultPool"
```

**Solution:**
```bash
# Check current VIP allocation
vagrant ssh loxilb -c "sudo docker exec -it loxilb loxicmd get lb | awk '{print \$1}' | sort | uniq"

# Expand IP pool by editing kube-loxilb deployment
vagrant ssh master -c "sudo kubectl edit deployment kube-loxilb -n kube-system"

# Change:
# --cidrPools=defaultPool=4.0.5.2/32  (single IP)
# To:
# --cidrPools=defaultPool=4.0.5.1-4.0.5.10  (IP range)

# Or delete unused services to free IPs
vagrant ssh master -c "sudo kubectl delete svc <unused-service-name>"
```

### 2.2 VIP Allocated But Not Reachable

**Symptom:**
```bash
vagrant ssh bastion -c "curl -m 5 http://4.0.5.2:55002"

# Output:
# curl: (28) Connection timed out after 5000 milliseconds
```

**Root Causes:**

**Cause 1: No Active Endpoints**

**Diagnosis:**
```bash
# Check service endpoints
vagrant ssh master -c "sudo kubectl get endpoints multus-service"

# Bad output:
# NAME              ENDPOINTS   AGE
# multus-service    <none>      5m

# Check pod status
vagrant ssh master -c "sudo kubectl get pods -l app=pod-01"

# Bad output:
# NAME              READY   STATUS    RESTARTS   AGE
# multus-pod-01     0/1     Pending   0          5m
```

**Solution:**
```bash
# Describe pod to identify scheduling issues
vagrant ssh master -c "sudo kubectl describe pod multus-pod-01 | grep -A 10 Events"

# Common issues:
# - "FailedScheduling": Insufficient resources or node selector mismatch
# - "FailedCreatePodSandBox": CNI network attachment failure

# If pod is Pending due to resources:
vagrant ssh master -c "sudo kubectl get nodes -o jsonpath='{.items[*].status.allocatable}' | jq"

# If CNI attachment failed, check Multus logs (see Section 3)
```

**Cause 2: LoxiLB Route Missing**

**Diagnosis:**
```bash
# Check LoxiLB routing table
vagrant ssh loxilb -c "ip route show | grep 4.0.5"

# Expected:
# 4.0.5.0/24 dev eth1 proto kernel scope link src 4.0.5.2

# Check if VIP is configured on loopback (for anycast)
vagrant ssh loxilb -c "ip addr show lo | grep 4.0.5.2"

# Expected (if using anycast/DSR):
# inet 4.0.5.2/32 scope global lo
```

**Solution:**
```bash
# Add VIP to loopback (manual workaround)
vagrant ssh loxilb -c "sudo ip addr add 4.0.5.2/32 dev lo"

# Verify
vagrant ssh loxilb -c "ip addr show lo | grep 4.0.5.2"

# Test reachability
vagrant ssh bastion -c "ping -c 3 4.0.5.2"
```

**Cause 3: eBPF Program Not Loaded**

**Diagnosis:**
```bash
# Check eBPF XDP programs
vagrant ssh loxilb -c "sudo docker exec -it loxilb bpftool prog show type xdp"

# Bad output: (empty or missing loxilb programs)

# Check eBPF maps
vagrant ssh loxilb -c "sudo docker exec -it loxilb bpftool map show | grep -i lb"

# Bad output: (missing lb_map)
```

**Solution:**
```bash
# Restart LoxiLB container to reload eBPF programs
vagrant ssh loxilb -c "sudo docker restart loxilb"

# Wait for container to be healthy (30 seconds)
sleep 30

# Verify eBPF programs loaded
vagrant ssh loxilb -c "sudo docker exec -it loxilb bpftool prog show type xdp | grep loxilb"

# Expected:
# 45: xdp  name loxilb_xdp  tag abc123def456  gpl
```

### 2.3 VIP Allocated from Wrong Pool

**Symptom:**
```bash
vagrant ssh master -c "sudo kubectl get svc multus-sctp-service -o jsonpath='{.status.loadBalancer.ingress[0].ip}'"

# Expected: 4.0.5.2 (from defaultPool)
# Actual: 4.0.4.1 (from pool2)
```

**Root Cause:** Incorrect pool selection annotation or pool priority.

**Solution:**
```bash
# Check service annotations
vagrant ssh master -c "sudo kubectl get svc multus-sctp-service -o jsonpath='{.metadata.annotations}' | jq"

# Verify pool selection:
# For SCTP multi-homing, primary VIP should come from defaultPool
# Secondary VIPs from pool2 and pool3

# Delete and recreate service with correct annotations
vagrant ssh master -c "sudo kubectl delete svc multus-sctp-service"
vagrant ssh master -c "sudo kubectl apply -f /vagrant/multus/multus-sctp-service.yml"

# Verify correct VIP allocation
vagrant ssh master -c "sudo kubectl get svc multus-sctp-service -o wide"
```

---

## 3. Pod Network Attachment Issues

### 3.1 Pod Stuck in "ContainerCreating"

**Symptom:**
```bash
vagrant ssh master -c "sudo kubectl get pods multus-pod-01"

# Output:
# NAME              READY   STATUS              RESTARTS   AGE
# multus-pod-01     0/1     ContainerCreating   0          5m
```

**Root Causes:**

**Cause 1: Multus Network Attachment Failure**

**Diagnosis:**
```bash
# Describe pod to see events
vagrant ssh master -c "sudo kubectl describe pod multus-pod-01 | grep -A 20 Events"

# Error message:
# Failed to create pod sandbox: NetworkPlugin cni failed to set up pod "multus-pod-01" network:
# error adding container to network "macvlan1": failed to allocate for range 0: no IP addresses available in range set
```

**Solution:**
```bash
# Check MACVLAN IPAM range
vagrant ssh master -c "sudo kubectl get network-attachment-definitions macvlan1 -o yaml | grep -A 10 ipam"

# Verify range:
# rangeStart: "4.0.6.3"
# rangeEnd: "4.0.6.100"

# Check allocated IPs (list all pods with MACVLAN interface)
vagrant ssh master -c "sudo kubectl get pods -A -o json | jq -r '.items[] | select(.metadata.annotations.\"k8s.v1.cni.cncf.io/networks\" == \"macvlan1\") | .status.podIP'"

# If range exhausted, expand IPAM range:
vagrant ssh master -c "sudo kubectl edit network-attachment-definitions macvlan1"

# Change:
# rangeEnd: "4.0.6.100"
# To:
# rangeEnd: "4.0.6.200"

# Delete and recreate pod
vagrant ssh master -c "sudo kubectl delete pod multus-pod-01"
vagrant ssh master -c "sudo kubectl apply -f /vagrant/multus/multus-pod.yml"
```

**Cause 2: MACVLAN CNI Plugin Missing**

**Diagnosis:**
```bash
# Check if MACVLAN plugin exists
vagrant ssh master -c "ls -lh /var/lib/rancher/k3s/data/current/bin/macvlan"

# Bad output:
# ls: cannot access '/var/lib/rancher/k3s/data/current/bin/macvlan': No such file or directory

# Check Multus logs for plugin errors
vagrant ssh master -c "sudo kubectl logs -n kube-system daemonset/kube-multus-ds --tail=50 | grep -i macvlan"

# Error message:
# failed to find plugin "macvlan" in path [/opt/cni/bin]
```

**Solution:**
```bash
# Recompile and install MACVLAN plugin
vagrant ssh master -c "cd /tmp && git clone https://github.com/containernetworking/plugins.git"
vagrant ssh master -c "cd /tmp/plugins && ./build_linux.sh"
vagrant ssh master -c "sudo cp -f /tmp/plugins/bin/macvlan /var/lib/rancher/k3s/data/current/bin/"

# Verify installation
vagrant ssh master -c "ls -lh /var/lib/rancher/k3s/data/current/bin/macvlan"

# Expected output:
# -rwxr-xr-x 1 root root 3.5M Jan 15 10:38 /var/lib/rancher/k3s/data/current/bin/macvlan

# Delete and recreate pod
vagrant ssh master -c "sudo kubectl delete pod multus-pod-01"
vagrant ssh master -c "sudo kubectl apply -f /vagrant/multus/multus-pod.yml"
```

**Cause 3: Promiscuous Mode Not Enabled**

**Diagnosis:**
```bash
# Check if eth2 has promiscuous mode enabled
vagrant ssh master -c "ip link show eth2 | grep PROMISC"

# Bad output: (no PROMISC flag)
# 3: eth2: <BROADCAST,MULTICAST,UP,LOWER_UP> mtu 1500 qdisc fq_codel state UP mode DEFAULT group default qlen 1000
```

**Solution:**
```bash
# Enable promiscuous mode on eth2
vagrant ssh master -c "sudo ifconfig eth2 promisc"

# Verify
vagrant ssh master -c "ip link show eth2 | grep PROMISC"

# Expected output:
# 3: eth2: <BROADCAST,MULTICAST,PROMISC,UP,LOWER_UP> mtu 1500

# Make permanent (add to provisioning script)
# Edit /vagrant/master.sh and add after MACVLAN plugin installation:
# sudo ifconfig eth2 promisc

# Delete and recreate pod
vagrant ssh master -c "sudo kubectl delete pod multus-pod-01"
vagrant ssh master -c "sudo kubectl apply -f /vagrant/multus/multus-pod.yml"
```

### 3.2 Pod Secondary Interface Not Created

**Symptom:**
```bash
vagrant ssh master -c "sudo kubectl exec -it multus-pod-01 -- ip addr show"

# Expected: eth0 (Flannel) and net1 (MACVLAN)
# Actual: Only eth0 present
```

**Root Causes:**

**Cause 1: Missing Multus Annotation**

**Diagnosis:**
```bash
# Check pod annotations
vagrant ssh master -c "sudo kubectl get pod multus-pod-01 -o jsonpath='{.metadata.annotations}' | jq"

# Expected:
# {
#   "k8s.v1.cni.cncf.io/networks": "macvlan1"
# }

# Bad output: (annotation missing or misspelled)
```

**Solution:**
```bash
# Edit pod YAML to add annotation
vagrant ssh master -c "cat > /tmp/multus-pod-fixed.yml <<EOF
apiVersion: v1
kind: Pod
metadata:
  name: multus-pod-01
  labels:
    app: pod-01
  annotations:
    k8s.v1.cni.cncf.io/networks: macvlan1
spec:
  containers:
  - name: multus-pod-01
    image: nginx:stable-alpine
    ports:
    - containerPort: 80
EOF"

# Delete and recreate pod
vagrant ssh master -c "sudo kubectl delete pod multus-pod-01"
vagrant ssh master -c "sudo kubectl apply -f /tmp/multus-pod-fixed.yml"

# Verify secondary interface created
vagrant ssh master -c "sudo kubectl exec -it multus-pod-01 -- ip addr show net1"
```

**Cause 2: NetworkAttachmentDefinition Not Found**

**Diagnosis:**
```bash
# Check if NAD exists
vagrant ssh master -c "sudo kubectl get network-attachment-definitions macvlan1"

# Bad output:
# Error from server (NotFound): networkattachmentdefinitions.k8s.cni.cncf.io "macvlan1" not found

# Check Multus logs
vagrant ssh master -c "sudo kubectl logs -n kube-system daemonset/kube-multus-ds --tail=50 | grep -i 'macvlan1\|not found'"
```

**Solution:**
```bash
# Deploy NetworkAttachmentDefinition
vagrant ssh master -c "sudo kubectl apply -f /vagrant/multus/macvlan.yml"

# Verify NAD created
vagrant ssh master -c "sudo kubectl get network-attachment-definitions macvlan1"

# Expected output:
# NAME        AGE
# macvlan1    5s

# Delete and recreate pod
vagrant ssh master -c "sudo kubectl delete pod multus-pod-01"
vagrant ssh master -c "sudo kubectl apply -f /vagrant/multus/multus-pod.yml"
```

---

## 4. LoxiLB Connectivity Issues

### 4.1 Kube-LoxiLB Cannot Connect to LoxiLB API

**Symptom:**
```bash
vagrant ssh master -c "sudo kubectl logs -n kube-system deployment/kube-loxilb --tail=20"

# Error output:
# time="2024-01-15T11:00:00Z" level=error msg="Failed to connect to LoxiLB API at http://4.0.6.149:11111"
# time="2024-01-15T11:00:05Z" level=error msg="Retrying connection in 30 seconds..."
```

**Root Causes:**

**Cause 1: LoxiLB Container Not Running**

**Diagnosis:**
```bash
vagrant ssh loxilb -c "sudo docker ps | grep loxilb"

# Bad output: (empty or "Exited" status)
```

**Solution:**
```bash
# Check Docker logs for startup errors
vagrant ssh loxilb -c "sudo docker logs loxilb --tail=50"

# Common errors:
# - "permission denied" → Check privileged mode
# - "address already in use" → Check port conflicts
# - "eBPF not supported" → Check kernel version

# Restart LoxiLB container
vagrant ssh loxilb -c "sudo docker restart loxilb"

# If container fails to start, remove and recreate
vagrant ssh loxilb -c "sudo docker rm -f loxilb"
vagrant ssh loxilb -c "sudo /vagrant/loxilb.sh"
```

**Cause 2: Network Connectivity Issue**

**Diagnosis:**
```bash
# Test connectivity from master to LoxiLB
vagrant ssh master -c "ping -c 3 4.0.6.149"

# Bad output:
# connect: Network is unreachable

# Check master's eth2 interface (MACVLAN parent)
vagrant ssh master -c "ip addr show eth2 | grep '4.0.6'"

# Expected:
# inet 4.0.6.1/24 brd 4.0.6.255 scope global eth2
```

**Solution:**
```bash
# If eth2 not configured, check Vagrant provisioning
vagrant ssh master -c "ip addr show"

# Verify Vagrantfile network configuration:
# loxilb.vm.network :private_network, ip: "4.0.6.149", :netmask => "255.255.255.0"
# master.vm.network :private_network, ip: "4.0.6.1", :netmask => "255.255.255.0"

# Restart VMs to apply network configuration
vagrant reload master
vagrant reload loxilb

# Verify connectivity after restart
vagrant ssh master -c "ping -c 3 4.0.6.149"
```

**Cause 3: LoxiLB API Port Not Listening**

**Diagnosis:**
```bash
# Check if LoxiLB API is listening on port 11111
vagrant ssh loxilb -c "sudo docker exec -it loxilb netstat -tuln | grep 11111"

# Bad output: (empty or not in LISTEN state)
```

**Solution:**
```bash
# Check LoxiLB container logs for API startup errors
vagrant ssh loxilb -c "sudo docker logs loxilb --tail=100 | grep -i 'api\|11111\|listen'"

# Verify API server started:
# "API server started on :11111"

# If API server failed to start, restart container
vagrant ssh loxilb -c "sudo docker restart loxilb"

# Wait for API to be ready (30 seconds)
sleep 30

# Test API endpoint
vagrant ssh master -c "curl -s http://4.0.6.149:11111/netlox/v1/config/loadbalancer/all | jq"
```

### 4.2 Load Balancer Rules Not Created

**Symptom:**
```bash
vagrant ssh loxilb -c "sudo docker exec -it loxilb loxicmd get lb"

# Expected: TCP and SCTP rules for services
# Actual: Empty table or missing rules
```

**Root Causes:**

**Cause 1: Kube-LoxiLB Not Syncing Services**

**Diagnosis:**
```bash
# Check kube-loxilb logs for sync errors
vagrant ssh master -c "sudo kubectl logs -n kube-system deployment/kube-loxilb --tail=50 | grep -i 'sync\|watch\|error'"

# Error examples:
# "Failed to watch services: Unauthorized"
# "Service informer failed to sync"
```

**Solution:**
```bash
# Verify kube-loxilb RBAC permissions
vagrant ssh master -c "sudo kubectl get clusterrole kube-loxilb -o yaml | grep -A 10 rules"

# Expected permissions:
# - apiGroups: [""]
#   resources: ["services", "endpoints", "nodes"]
#   verbs: ["get", "watch", "list", "patch"]

# If RBAC missing, reapply kube-loxilb.yml
vagrant ssh master -c "sudo kubectl apply -f /vagrant/kube-loxilb.yml"

# Restart kube-loxilb to force resync
vagrant ssh master -c "sudo kubectl rollout restart deployment kube-loxilb -n kube-system"
```

**Cause 2: Service Selector Mismatch**

**Diagnosis:**
```bash
# Check service endpoints
vagrant ssh master -c "sudo kubectl get endpoints multus-service"

# Bad output:
# NAME              ENDPOINTS   AGE
# multus-service    <none>      5m

# Check if pod labels match service selector
vagrant ssh master -c "sudo kubectl get pod multus-pod-01 -o jsonpath='{.metadata.labels}' | jq"
vagrant ssh master -c "sudo kubectl get svc multus-service -o jsonpath='{.spec.selector}' | jq"

# Verify labels match:
# Pod:     {"app": "pod-01"}
# Service: {"app": "pod-01"}
```

**Solution:**
```bash
# Update pod labels to match service selector
vagrant ssh master -c "sudo kubectl label pod multus-pod-01 app=pod-01 --overwrite"

# Or update service selector to match pod labels
vagrant ssh master -c "sudo kubectl patch svc multus-service -p '{\"spec\":{\"selector\":{\"app\":\"pod-01\"}}}'"

# Verify endpoints created
vagrant ssh master -c "sudo kubectl get endpoints multus-service"

# Expected output:
# NAME              ENDPOINTS        AGE
# multus-service    10.42.0.10:80    5m

# Check if LoxiLB rule created
vagrant ssh loxilb -c "sudo docker exec -it loxilb loxicmd get lb | grep 4.0.5.2"
```

---

## 5. SCTP Multi-Homing Issues

### 5.1 Only One VIP Allocated Instead of Three

**Symptom:**
```bash
vagrant ssh loxilb -c "sudo docker exec -it loxilb loxicmd get lb | grep sctp"

# Expected: 3 entries (4.0.5.2, 4.0.4.1, 4.0.3.1)
# Actual: 1 entry (4.0.5.2)
```

**Root Causes:**

**Cause 1: Missing Secondary Pool Annotation**

**Diagnosis:**
```bash
# Check service annotations
vagrant ssh master -c "sudo kubectl get svc multus-sctp-service -o jsonpath='{.metadata.annotations}' | jq"

# Expected:
# {
#   "loxilb.io/poolSelectSecondary": "pool2,pool3",
#   "loxilb.io/lbmode": "fullnat",
#   "loxilb.io/multus-nets": "macvlan1"
# }

# Bad output: (poolSelectSecondary missing or incorrect)
```

**Solution:**
```bash
# Add secondary pool annotation to service
vagrant ssh master -c "sudo kubectl annotate svc multus-sctp-service loxilb.io/poolSelectSecondary='pool2,pool3' --overwrite"

# Verify annotation applied
vagrant ssh master -c "sudo kubectl get svc multus-sctp-service -o jsonpath='{.metadata.annotations.\"loxilb.io/poolSelectSecondary\"}'"

# Expected output:
# pool2,pool3

# Trigger kube-loxilb to recreate LB rules
vagrant ssh master -c "sudo kubectl patch svc multus-sctp-service -p '{\"metadata\":{\"labels\":{\"refresh\":\"$(date +%s)\"}}}'"

# Verify 3 VIPs created
vagrant ssh loxilb -c "sudo docker exec -it loxilb loxicmd get lb | grep sctp | wc -l"

# Expected output: 3
```

**Cause 2: Secondary Pools Not Configured in Kube-LoxiLB**

**Diagnosis:**
```bash
# Check kube-loxilb pool configuration
vagrant ssh master -c "sudo kubectl get deployment kube-loxilb -n kube-system -o jsonpath='{.spec.template.spec.containers[0].args}' | grep cidrPools"

# Expected:
# --cidrPools=defaultPool=4.0.5.2/32,pool2=4.0.4.1/24,pool3=4.0.3.1/24

# Bad output: (missing pool2 or pool3)
# --cidrPools=defaultPool=4.0.5.2/32
```

**Solution:**
```bash
# Edit kube-loxilb deployment to add pools
vagrant ssh master -c "sudo kubectl edit deployment kube-loxilb -n kube-system"

# Update args section:
# - --cidrPools=defaultPool=4.0.5.2/32,pool2=4.0.4.1/24,pool3=4.0.3.1/24

# Verify deployment updated
vagrant ssh master -c "sudo kubectl rollout status deployment kube-loxilb -n kube-system"

# Check kube-loxilb logs for pool registration
vagrant ssh master -c "sudo kubectl logs -n kube-system deployment/kube-loxilb --tail=20 | grep -i pool"

# Expected:
# "Registered CIDR pool: defaultPool=4.0.5.2/32"
# "Registered CIDR pool: pool2=4.0.4.1/24"
# "Registered CIDR pool: pool3=4.0.3.1/24"

# Delete and recreate SCTP service
vagrant ssh master -c "sudo kubectl delete svc multus-sctp-service"
vagrant ssh master -c "sudo kubectl apply -f /vagrant/multus/multus-sctp-service.yml"

# Verify 3 VIPs allocated
vagrant ssh loxilb -c "sudo docker exec -it loxilb loxicmd get lb | grep sctp"
```

### 5.2 SCTP Association Not Showing All Peer Addresses

**Symptom:**
```bash
vagrant ssh bastion -c "sctp_darn -H 0.0.0.0 -h 4.0.5.2 -p 55002 -s < /vagrant/input 2>&1 | grep -A 5 'New connection'"

# Expected: 3 peer addresses (4.0.5.2, 4.0.4.1, 4.0.3.1)
# Actual: Only 1 peer address (4.0.5.2)
```

**Root Causes:**

**Cause 1: Load Balancing Mode Not Set to "fullnat"**

**Diagnosis:**
```bash
# Check LB mode configuration
vagrant ssh loxilb -c "sudo docker exec -it loxilb loxicmd get lb -o wide | grep sctp"

# Expected: MODE = "fullnat"
# Bad output: MODE = "onearm" or "dsr"
```

**Solution:**
```bash
# SCTP multi-homing requires fullnat mode
# Update service annotation
vagrant ssh master -c "sudo kubectl annotate svc multus-sctp-service loxilb.io/lbmode='fullnat' --overwrite"

# Delete and recreate service
vagrant ssh master -c "sudo kubectl delete svc multus-sctp-service"
vagrant ssh master -c "sudo kubectl apply -f /vagrant/multus/multus-sctp-service.yml"

# Verify mode is fullnat
vagrant ssh loxilb -c "sudo docker exec -it loxilb loxicmd get lb -o wide | grep sctp | grep fullnat"

# Test SCTP multi-homing
vagrant ssh bastion -c "sctp_darn -H 0.0.0.0 -h 4.0.5.2 -p 55002 -s < /vagrant/input 2>&1 | grep -A 5 'New connection'"
```

**Cause 2: SCTP Server Not Configured for Multi-Homing**

**Diagnosis:**
```bash
# Check SCTP pod logs
vagrant ssh master -c "sudo kubectl logs sctp-pod-01"

# Verify SCTP server is listening on all interfaces (0.0.0.0)
```

**Solution:**
```bash
# SCTP server should listen on 0.0.0.0 to accept multi-homed connections
# Verify pod configuration:
vagrant ssh master -c "sudo kubectl get pod sctp-pod-01 -o yaml | grep -A 5 args"

# Expected:
# args: ["-H", "0.0.0.0", "-P", "9999", "-l"]

# If incorrect, update pod spec:
vagrant ssh master -c "sudo kubectl delete pod sctp-pod-01"
vagrant ssh master -c "sudo kubectl apply -f /vagrant/multus/multus-sctp-pod.yml"
```

---

## 6. Performance and Resource Issues

### 6.1 High Latency or Slow Response Times

**Symptom:**
```bash
vagrant ssh bastion -c "time curl -s http://4.0.5.2:55002 > /dev/null"

# Expected: real 0m0.050s
# Actual: real 0m2.500s  (2.5 seconds latency)
```

**Root Causes:**

**Cause 1: CPU Exhaustion on LoxiLB VM**

**Diagnosis:**
```bash
# Check LoxiLB VM CPU usage
vagrant ssh loxilb -c "top -bn1 | head -15"

# Bad output:
# %Cpu(s): 95.0 us,  5.0 sy,  0.0 ni,  0.0 id, ...

# Check LoxiLB container CPU
vagrant ssh loxilb -c "sudo docker stats --no-stream loxilb"

# Bad output:
# CONTAINER ID   NAME     CPU %     MEM USAGE / LIMIT
# a1b2c3d4e5f6   loxilb   98.50%    300.0MiB / 6GiB
```

**Solution:**
```bash
# Increase LoxiLB VM CPU allocation (requires VM restart)
# Edit Vagrantfile:
# vbox.customize ["modifyvm", :id, "--cpus", 6]  # Increase from 4 to 6

# Reload LoxiLB VM
vagrant reload loxilb

# Verify increased resources
vagrant ssh loxilb -c "nproc"  # Should show 6 cores
```

**Cause 2: Connection Tracking Table Exhaustion**

**Diagnosis:**
```bash
# Check connection tracking table size
vagrant ssh loxilb -c "sudo docker exec -it loxilb loxicmd get conntrack | wc -l"

# If approaching max_entries (1,000,000), connection tracking is exhausted

# Check eBPF map statistics
vagrant ssh loxilb -c "sudo docker exec -it loxilb bpftool map show name ct_map"

# Output:
# key 48B  value 96B  max_entries 1000000  memlock 4096MB
```

**Solution:**
```bash
# Reduce connection timeout to expire old entries faster
# This requires LoxiLB configuration tuning (advanced)

# Or restart LoxiLB to flush connection table
vagrant ssh loxilb -c "sudo docker restart loxilb"

# Monitor connection table growth
watch -n 5 'vagrant ssh loxilb -c "sudo docker exec -it loxilb loxicmd get conntrack | wc -l"'
```

**Cause 3: Pod Resource Limits**

**Diagnosis:**
```bash
# Check pod resource usage
vagrant ssh master -c "sudo kubectl top pods"

# Bad output:
# NAME              CPU(cores)   MEMORY(bytes)
# multus-pod-01     950m         900Mi  (near limit)

# Check pod resource limits
vagrant ssh master -c "sudo kubectl get pod multus-pod-01 -o yaml | grep -A 10 resources"
```

**Solution:**
```bash
# Increase pod resource limits (if pod has limits)
vagrant ssh master -c "sudo kubectl edit pod multus-pod-01"

# Update resources:
# resources:
#   limits:
#     cpu: "2"  # Increase from 1 to 2
#     memory: "2Gi"  # Increase from 1Gi to 2Gi

# Or delete limits for test environment
# Delete the entire "resources:" section
```

### 6.2 Memory Exhaustion

**Symptom:**
```bash
vagrant ssh loxilb -c "free -h"

# Output:
#               total        used        free      shared  buff/cache   available
# Mem:           6.0G        5.8G        100M         10M        100M        150M
# Swap:            0B          0B          0B
```

**Root Causes:**

**Cause 1: eBPF Map Over-Allocation**

**Diagnosis:**
```bash
# Check eBPF map memory usage
vagrant ssh loxilb -c "sudo docker exec -it loxilb bpftool map show | grep memlock"

# Total memlock across all maps:
# ct_map: 4096MB + nat_map: 2048MB + lb_map: 512MB = ~6.6GB
```

**Solution:**
```bash
# eBPF maps are pre-allocated at LoxiLB startup
# Reduce map sizes by modifying LoxiLB source code (advanced)

# Or increase LoxiLB VM memory allocation
# Edit Vagrantfile:
# vbox.customize ["modifyvm", :id, "--memory", 8000]  # 8GB instead of 6GB

# Reload LoxiLB VM
vagrant reload loxilb
```

**Cause 2: Memory Leak in LoxiLB**

**Diagnosis:**
```bash
# Monitor LoxiLB container memory over time
watch -n 10 'vagrant ssh loxilb -c "sudo docker stats --no-stream loxilb | grep loxilb"'

# If memory usage continuously increases without plateau, potential memory leak
```

**Solution:**
```bash
# Restart LoxiLB container to reclaim memory
vagrant ssh loxilb -c "sudo docker restart loxilb"

# Report issue to LoxiLB GitHub with logs
vagrant ssh loxilb -c "sudo docker logs loxilb --tail=500 > /vagrant/loxilb_memleak.log"
```

---

## 7. Debug Commands Reference

### 7.1 Kubernetes Debugging Commands

**Service Debugging:**
```bash
# List all services with external IPs
vagrant ssh master -c "sudo kubectl get svc -A -o wide"

# Describe service (includes events)
vagrant ssh master -c "sudo kubectl describe svc <service-name>"

# Get service YAML
vagrant ssh master -c "sudo kubectl get svc <service-name> -o yaml"

# Get service endpoints
vagrant ssh master -c "sudo kubectl get endpoints <service-name>"
```

**Pod Debugging:**
```bash
# List pods with node assignment
vagrant ssh master -c "sudo kubectl get pods -A -o wide"

# Describe pod (includes events and conditions)
vagrant ssh master -c "sudo kubectl describe pod <pod-name>"

# Get pod logs
vagrant ssh master -c "sudo kubectl logs <pod-name> -c <container-name>"

# Exec into pod for interactive debugging
vagrant ssh master -c "sudo kubectl exec -it <pod-name> -- sh"

# Check pod network interfaces
vagrant ssh master -c "sudo kubectl exec -it <pod-name> -- ip addr show"

# Check pod routing table
vagrant ssh master -c "sudo kubectl exec -it <pod-name> -- ip route show"
```

**Network Debugging:**
```bash
# List NetworkAttachmentDefinitions
vagrant ssh master -c "sudo kubectl get network-attachment-definitions -A"

# Describe NAD
vagrant ssh master -c "sudo kubectl describe network-attachment-definitions <nad-name>"

# Check Multus pod status
vagrant ssh master -c "sudo kubectl get pods -n kube-system | grep multus"

# Multus logs
vagrant ssh master -c "sudo kubectl logs -n kube-system daemonset/kube-multus-ds --tail=100"
```

**Kube-LoxiLB Debugging:**
```bash
# Check kube-loxilb pod status
vagrant ssh master -c "sudo kubectl get pods -n kube-system | grep kube-loxilb"

# Kube-loxilb logs
vagrant ssh master -c "sudo kubectl logs -n kube-system deployment/kube-loxilb --tail=100 -f"

# Check kube-loxilb configuration
vagrant ssh master -c "sudo kubectl get deployment kube-loxilb -n kube-system -o yaml | grep -A 20 args"
```

### 7.2 LoxiLB Debugging Commands

**Container Management:**
```bash
# Check LoxiLB container status
vagrant ssh loxilb -c "sudo docker ps | grep loxilb"

# LoxiLB logs
vagrant ssh loxilb -c "sudo docker logs loxilb --tail=100 -f"

# LoxiLB resource usage
vagrant ssh loxilb -c "sudo docker stats --no-stream loxilb"

# Execute commands in LoxiLB container
vagrant ssh loxilb -c "sudo docker exec -it loxilb <command>"
```

**Load Balancer State:**
```bash
# List load balancer rules
vagrant ssh loxilb -c "sudo docker exec -it loxilb loxicmd get lb"

# Detailed LB rules with endpoints
vagrant ssh loxilb -c "sudo docker exec -it loxilb loxicmd get lb -o wide"

# List endpoints
vagrant ssh loxilb -c "sudo docker exec -it loxilb loxicmd get ep"

# Connection tracking table
vagrant ssh loxilb -c "sudo docker exec -it loxilb loxicmd get conntrack"

# Connection tracking count
vagrant ssh loxilb -c "sudo docker exec -it loxilb loxicmd get conntrack | wc -l"
```

**eBPF Debugging:**
```bash
# List all eBPF programs
vagrant ssh loxilb -c "sudo docker exec -it loxilb bpftool prog show"

# List eBPF XDP programs
vagrant ssh loxilb -c "sudo docker exec -it loxilb bpftool prog show type xdp"

# List eBPF maps
vagrant ssh loxilb -c "sudo docker exec -it loxilb bpftool map show"

# Dump specific eBPF map
vagrant ssh loxilb -c "sudo docker exec -it loxilb bpftool map dump name lb_map"

# Check eBPF map statistics
vagrant ssh loxilb -c "sudo docker exec -it loxilb bpftool map show name ct_map"
```

### 7.3 Network Debugging Commands

**VM Network Interfaces:**
```bash
# Show all network interfaces
vagrant ssh <vm-name> -c "ip addr show"

# Show routing table
vagrant ssh <vm-name> -c "ip route show"

# Show ARP table
vagrant ssh <vm-name> -c "arp -n"

# Check interface promiscuous mode
vagrant ssh master -c "ip link show eth2 | grep PROMISC"
```

**Connectivity Testing:**
```bash
# Ping test
vagrant ssh bastion -c "ping -c 3 <ip-address>"

# Traceroute
vagrant ssh bastion -c "traceroute -n <ip-address>"

# Port connectivity test
vagrant ssh bastion -c "nc -zv <ip-address> <port>"

# HTTP test
vagrant ssh bastion -c "curl -v http://<ip>:<port>"

# SCTP test
vagrant ssh bastion -c "sctp_darn -H 0.0.0.0 -h <ip> -p <port> -s < /vagrant/input"
```

**Packet Capture:**
```bash
# Capture traffic on specific interface
vagrant ssh loxilb -c "sudo tcpdump -i eth1 -w /vagrant/capture.pcap -c 100"

# Capture only specific protocol
vagrant ssh loxilb -c "sudo tcpdump -i eth1 sctp -n"

# Capture with verbose output
vagrant ssh loxilb -c "sudo tcpdump -i eth2 -vvv host 4.0.6.10"
```

---

## 8. Recovery Procedures

### 8.1 Service Recovery

**Restart Service:**
```bash
# Delete and recreate service
vagrant ssh master -c "sudo kubectl delete svc <service-name>"
vagrant ssh master -c "sudo kubectl apply -f /vagrant/multus/<service-file>.yml"

# Verify service created with external IP
vagrant ssh master -c "sudo kubectl get svc <service-name> -w"
```

**Force IP Reallocation:**
```bash
# Delete service and corresponding LB rules
vagrant ssh master -c "sudo kubectl delete svc <service-name>"
vagrant ssh loxilb -c "sudo docker exec -it loxilb loxicmd delete lb <vip> --proto=<proto> --port=<port>"

# Recreate service
vagrant ssh master -c "sudo kubectl apply -f /vagrant/multus/<service-file>.yml"
```

### 8.2 Pod Recovery

**Restart Pod:**
```bash
# Delete and recreate pod
vagrant ssh master -c "sudo kubectl delete pod <pod-name>"
vagrant ssh master -c "sudo kubectl apply -f /vagrant/multus/<pod-file>.yml"

# Wait for pod to be ready
vagrant ssh master -c "sudo kubectl wait --for=condition=Ready pod/<pod-name> --timeout=60s"
```

**Force Pod Reschedule:**
```bash
# Delete pod with grace period 0 (immediate)
vagrant ssh master -c "sudo kubectl delete pod <pod-name> --grace-period=0 --force"

# Recreate pod
vagrant ssh master -c "sudo kubectl apply -f /vagrant/multus/<pod-file>.yml"
```

### 8.3 LoxiLB Recovery

**Restart LoxiLB Container:**
```bash
# Restart container (preserves configuration)
vagrant ssh loxilb -c "sudo docker restart loxilb"

# Wait for container to be healthy
sleep 30

# Verify container running
vagrant ssh loxilb -c "sudo docker ps | grep loxilb"

# Verify API accessible
vagrant ssh master -c "curl -s http://4.0.6.149:11111/netlox/v1/config/loadbalancer/all | jq"
```

**Recreate LoxiLB Container:**
```bash
# Stop and remove container
vagrant ssh loxilb -c "sudo docker stop loxilb"
vagrant ssh loxilb -c "sudo docker rm loxilb"

# Recreate container
vagrant ssh loxilb -c "sudo /vagrant/loxilb.sh"

# Verify container running
vagrant ssh loxilb -c "sudo docker ps | grep loxilb"

# Wait for eBPF programs to load
sleep 30

# Trigger kube-loxilb to repopulate LB rules
vagrant ssh master -c "sudo kubectl rollout restart deployment kube-loxilb -n kube-system"
```

### 8.4 Kube-LoxiLB Recovery

**Restart Kube-LoxiLB:**
```bash
# Restart deployment
vagrant ssh master -c "sudo kubectl rollout restart deployment kube-loxilb -n kube-system"

# Wait for rollout to complete
vagrant ssh master -c "sudo kubectl rollout status deployment kube-loxilb -n kube-system"

# Verify pod running
vagrant ssh master -c "sudo kubectl get pods -n kube-system | grep kube-loxilb"
```

**Redeploy Kube-LoxiLB:**
```bash
# Delete deployment
vagrant ssh master -c "sudo kubectl delete deployment kube-loxilb -n kube-system"

# Redeploy from manifest
vagrant ssh master -c "sudo kubectl apply -f /vagrant/kube-loxilb.yml"

# Verify deployment
vagrant ssh master -c "sudo kubectl get deployment kube-loxilb -n kube-system"
```

### 8.5 Multus CNI Recovery

**Restart Multus DaemonSet:**
```bash
# Restart daemonset
vagrant ssh master -c "sudo kubectl rollout restart daemonset kube-multus-ds -n kube-system"

# Wait for rollout
vagrant ssh master -c "sudo kubectl rollout status daemonset kube-multus-ds -n kube-system"

# Verify pod running
vagrant ssh master -c "sudo kubectl get pods -n kube-system | grep multus"
```

**Reinstall MACVLAN Plugin:**
```bash
# Recompile MACVLAN plugin
vagrant ssh master -c "cd /tmp/plugins && ./build_linux.sh"
vagrant ssh master -c "sudo cp -f /tmp/plugins/bin/macvlan /var/lib/rancher/k3s/data/current/bin/"

# Verify installation
vagrant ssh master -c "ls -lh /var/lib/rancher/k3s/data/current/bin/macvlan"

# Restart Multus to reload plugin
vagrant ssh master -c "sudo kubectl rollout restart daemonset kube-multus-ds -n kube-system"
```

### 8.6 Complete Environment Reset

**Full Environment Teardown and Rebuild:**
```bash
# From host machine in scenario directory
cd /path/to/loxilb-enterprise/cicd/k3s-flannel-multus

# Destroy all VMs
vagrant destroy -f

# Remove Vagrant state files
rm -rf .vagrant/

# Rebuild environment
vagrant up

# Wait for provisioning to complete (15-20 minutes)

# Verify deployment
./validation.sh
```

**Partial Reset (Keep VMs, Reset Kubernetes):**
```bash
# On master: Uninstall K3s
vagrant ssh master -c "sudo /usr/local/bin/k3s-uninstall.sh"

# Reprovision master
vagrant provision master

# Verify cluster
vagrant ssh master -c "sudo kubectl get nodes"
```

---

## Troubleshooting Flowchart

```
Issue Detected
    ↓
Check VM Status → VMs not running? → vagrant up
    ↓
Check K3s Cluster → Cluster down? → /vagrant/master.sh
    ↓
Check LoxiLB Container → Container stopped? → docker restart loxilb
    ↓
Check Service Status → No external IP? → Check kube-loxilb logs
    ↓
Check Pod Status → Pod pending? → Check Multus logs
    ↓
Check Connectivity → VIP not reachable? → Check LoxiLB rules
    ↓
Check Performance → High latency? → Monitor resources
    ↓
Issue Resolved ✓
```

---
# K3s with Flannel and Multus CNI - Part 6: Advanced Configuration

---

## Table of Contents
1. [Multiple MACVLAN Networks](#1-multiple-macvlan-networks)
2. [Advanced IPAM Configuration](#2-advanced-ipam-configuration)
3. [High Availability Configuration](#3-high-availability-configuration)
4. [Performance Tuning](#4-performance-tuning)
5. [Security Hardening](#5-security-hardening)
6. [Production Deployment Guidelines](#6-production-deployment-guidelines)
7. [Integration Scenarios](#7-integration-scenarios)

---

## 1. Multiple MACVLAN Networks

### 1.1 Deploying Additional MACVLAN Networks

The basic scenario uses a single MACVLAN network (`macvlan1`). For advanced use cases, you may need multiple MACVLAN networks on different VLANs or physical interfaces.

**Use Cases:**
- **Network Segmentation**: Separate frontend and backend traffic
- **Multi-Tenant Isolation**: Dedicated networks per tenant
- **Service Tiering**: Different QoS for different service classes

**Step 1: Create Additional Network Interfaces on Master VM**

Edit `Vagrantfile` to add more private networks:

```ruby
config.vm.define "master" do |master|
  master.vm.hostname = 'master-1'
  master.vm.network :private_network, ip: "192.168.80.10", :netmask => "255.255.255.0"
  master.vm.network :private_network, ip: "4.0.6.1", :netmask => "255.255.255.0"
  # Add new network for second MACVLAN
  master.vm.network :private_network, ip: "4.0.7.1", :netmask => "255.255.255.0"

  master.vm.provider :virtualbox do |vbox|
    vbox.customize ["modifyvm", :id, "--nicpromisc3", "allow-all"]  # eth2
    vbox.customize ["modifyvm", :id, "--nicpromisc4", "allow-all"]  # eth3 (new)
  end
end
```

**Step 2: Deploy Second NetworkAttachmentDefinition**

Create `macvlan2.yml`:

```yaml
apiVersion: "k8s.cni.cncf.io/v1"
kind: NetworkAttachmentDefinition
metadata:
  name: macvlan2
spec:
  config: '{
    "cniVersion": "0.3.1",
    "type": "macvlan",
    "master": "eth3",  # New interface
    "mode": "bridge",
    "ipam": {
      "type": "host-local",
      "ranges": [
        [{
          "subnet": "4.0.7.0/24",
          "rangeStart": "4.0.7.3",
          "rangeEnd": "4.0.7.100",
          "routes": [{"dst": "0.0.0.0/0"}],
          "gateway": "4.0.7.149"
        }]
      ]
    }
  }'
```

**Step 3: Deploy NetworkAttachmentDefinition**

```bash
vagrant ssh master -c "sudo kubectl apply -f /vagrant/multus/macvlan2.yml"

# Verify NAD created
vagrant ssh master -c "sudo kubectl get network-attachment-definitions"

# Expected output:
# NAME        AGE
# macvlan1    30m
# macvlan2    5s
```

**Step 4: Deploy Pod with Multiple MACVLAN Interfaces**

Create `multi-network-pod.yml`:

```yaml
apiVersion: v1
kind: Pod
metadata:
  name: multi-net-pod
  labels:
    app: multi-net
  annotations:
    # Attach to both MACVLAN networks
    k8s.v1.cni.cncf.io/networks: macvlan1, macvlan2
spec:
  containers:
  - name: nginx
    image: nginx:stable-alpine
    ports:
    - containerPort: 80
```

**Step 5: Verify Multiple Interfaces**

```bash
vagrant ssh master -c "sudo kubectl apply -f /vagrant/multus/multi-network-pod.yml"

# Wait for pod ready
vagrant ssh master -c "sudo kubectl wait --for=condition=Ready pod/multi-net-pod --timeout=60s"

# Check interfaces
vagrant ssh master -c "sudo kubectl exec -it multi-net-pod -- ip addr show"

# Expected output:
# 1: lo: <LOOPBACK,UP,LOWER_UP>
#     inet 127.0.0.1/8 scope host lo
# 3: eth0@if15: <BROADCAST,MULTICAST,UP,LOWER_UP> mtu 1450
#     inet 10.42.0.30/24 brd 10.42.0.255 scope global eth0  # Flannel
# 4: net1@if2: <BROADCAST,MULTICAST,UP,LOWER_UP> mtu 1500
#     inet 4.0.6.30/24 brd 4.0.6.255 scope global net1      # MACVLAN1
# 5: net2@if3: <BROADCAST,MULTICAST,UP,LOWER_UP> mtu 1500
#     inet 4.0.7.30/24 brd 4.0.7.255 scope global net2      # MACVLAN2
```

### 1.2 Network Selection for Load Balancing

**Scenario:** Direct LoxiLB to select endpoints from a specific MACVLAN network.

**Service Configuration for Specific Network:**

```yaml
apiVersion: v1
kind: Service
metadata:
  name: macvlan2-service
  annotations:
    loxilb.io/multus-nets: macvlan2  # Select endpoints from macvlan2
    loxilb.io/lbmode: "onearm"
spec:
  externalTrafficPolicy: Local
  loadBalancerClass: loxilb.io/loxilb
  selector:
    app: multi-net
  ports:
    - port: 55003
      targetPort: 80
      protocol: TCP
  type: LoadBalancer
```

**Verification:**

```bash
vagrant ssh master -c "sudo kubectl apply -f /vagrant/multus/macvlan2-service.yml"

# Check service external IP
vagrant ssh master -c "sudo kubectl get svc macvlan2-service"

# Verify endpoint from macvlan2 network (4.0.7.x)
vagrant ssh loxilb -c "sudo docker exec -it loxilb loxicmd get lb -o wide | grep macvlan2-service"

# Expected: ENDPOINT IP should be from 4.0.7.0/24 range
```

### 1.3 Multi-Network with Different MACVLAN Modes

MACVLAN supports different modes: **bridge**, **private**, **vepa**, **passthru**.

**Bridge Mode** (default): Pods can communicate with each other and external hosts.
**Private Mode**: Pods cannot communicate with each other, only external hosts.

**Example: Private Mode NetworkAttachmentDefinition**

```yaml
apiVersion: "k8s.cni.cncf.io/v1"
kind: NetworkAttachmentDefinition
metadata:
  name: macvlan-private
spec:
  config: '{
    "cniVersion": "0.3.1",
    "type": "macvlan",
    "master": "eth2",
    "mode": "private",  # Private mode for pod isolation
    "ipam": {
      "type": "host-local",
      "ranges": [
        [{
          "subnet": "4.0.6.0/24",
          "rangeStart": "4.0.6.101",
          "rangeEnd": "4.0.6.200",
          "gateway": "4.0.6.149"
        }]
      ]
    }
  }'
```

**Use Case:** Deploy untrusted workloads in private mode to prevent lateral movement between pods while allowing external load balancer access.

---

## 2. Advanced IPAM Configuration

### 2.1 Static IP Assignment

For services requiring predictable IPs, use static IPAM instead of host-local.

**Static IPAM NetworkAttachmentDefinition:**

```yaml
apiVersion: "k8s.cni.cncf.io/v1"
kind: NetworkAttachmentDefinition
metadata:
  name: macvlan-static
spec:
  config: '{
    "cniVersion": "0.3.1",
    "type": "macvlan",
    "master": "eth2",
    "mode": "bridge",
    "ipam": {
      "type": "static"  # Static IP configuration
    }
  }'
```

**Pod with Static IP:**

```yaml
apiVersion: v1
kind: Pod
metadata:
  name: static-ip-pod
  annotations:
    k8s.v1.cni.cncf.io/networks: '[
      {
        "name": "macvlan-static",
        "ips": ["4.0.6.50/24"],  # Hardcoded IP
        "gateway": ["4.0.6.149"]
      }
    ]'
spec:
  containers:
  - name: nginx
    image: nginx:stable-alpine
```

**Verification:**

```bash
vagrant ssh master -c "sudo kubectl apply -f /vagrant/multus/macvlan-static.yml"
vagrant ssh master -c "sudo kubectl apply -f /vagrant/multus/static-ip-pod.yml"

# Verify IP assignment
vagrant ssh master -c "sudo kubectl exec -it static-ip-pod -- ip addr show net1"

# Expected:
# 4: net1@if2: <BROADCAST,MULTICAST,UP,LOWER_UP>
#     inet 4.0.6.50/24 brd 4.0.6.255 scope global net1
```

### 2.2 DHCP IPAM Integration

For integration with existing DHCP infrastructure:

**DHCP IPAM NetworkAttachmentDefinition:**

```yaml
apiVersion: "k8s.cni.cncf.io/v1"
kind: NetworkAttachmentDefinition
metadata:
  name: macvlan-dhcp
spec:
  config: '{
    "cniVersion": "0.3.1",
    "type": "macvlan",
    "master": "eth2",
    "mode": "bridge",
    "ipam": {
      "type": "dhcp"  # Use DHCP for IP allocation
    }
  }'
```

**Prerequisites:**
- DHCP server running on 4.0.6.0/24 network
- DHCP CNI daemon running on master node

**Deploy DHCP Daemon:**

```bash
# Install DHCP CNI plugin
vagrant ssh master -c "sudo cp /tmp/plugins/bin/dhcp /var/lib/rancher/k3s/data/current/bin/"

# Start DHCP daemon
vagrant ssh master -c "sudo /var/lib/rancher/k3s/data/current/bin/dhcp daemon &"
```

### 2.3 Custom IP Pool Management

For large-scale deployments, implement custom IP pool management with Whereabouts IPAM.

**Install Whereabouts IPAM:**

```bash
vagrant ssh master -c "sudo kubectl apply -f https://raw.githubusercontent.com/k8snetworkplumbingwg/whereabouts/master/doc/crds/daemonset-install.yaml"
vagrant ssh master -c "sudo kubectl apply -f https://raw.githubusercontent.com/k8snetworkplumbingwg/whereabouts/master/doc/crds/whereabouts.cni.cncf.io_ippools.yaml"
vagrant ssh master -c "sudo kubectl apply -f https://raw.githubusercontent.com/k8snetworkplumbingwg/whereabouts/master/doc/crds/whereabouts.cni.cncf.io_overlappingrangeipreservations.yaml"
```

**Whereabouts NetworkAttachmentDefinition:**

```yaml
apiVersion: "k8s.cni.cncf.io/v1"
kind: NetworkAttachmentDefinition
metadata:
  name: macvlan-whereabouts
spec:
  config: '{
    "cniVersion": "0.3.1",
    "type": "macvlan",
    "master": "eth2",
    "mode": "bridge",
    "ipam": {
      "type": "whereabouts",
      "range": "4.0.6.0/24",
      "range_start": "4.0.6.10",
      "range_end": "4.0.6.200",
      "gateway": "4.0.6.149"
    }
  }'
```

**Benefits:**
- Cluster-wide IP coordination
- Support for overlapping IP ranges across namespaces
- IP reclamation on pod deletion

---

## 3. High Availability Configuration

### 3.1 Multiple LoxiLB Instances (Active-Passive)

For production deployments, deploy multiple LoxiLB instances for redundancy.

**Architecture:**
- **Primary LoxiLB**: Active instance handling traffic
- **Secondary LoxiLB**: Standby instance for failover
- **BGP**: Advertise VIP from active instance only

**Deploy Secondary LoxiLB VM:**

Add to `Vagrantfile`:

```ruby
config.vm.define "loxilb2" do |loxilb2|
  loxilb2.vm.hostname = 'llb2'
  loxilb2.vm.network :private_network, ip: "4.0.5.3", :netmask => "255.255.255.0"
  loxilb2.vm.network :private_network, ip: "4.0.6.150", :netmask => "255.255.255.0"
  loxilb2.vm.network :private_network, ip: "192.168.80.11", :netmask => "255.255.255.0"
  loxilb2.vm.provision :shell, :path => "loxilb.sh"
  loxilb2.vm.provider :virtualbox do |vbox|
    vbox.customize ["modifyvm", :id, "--memory", 6000]
    vbox.customize ["modifyvm", :id, "--cpus", 4]
    vbox.customize ["modifyvm", :id, "--nicpromisc2", "allow-all"]
    vbox.customize ["modifyvm", :id, "--nicpromisc3", "allow-all"]
  end
end
```

**Configure Kube-LoxiLB for Multi-Instance:**

```yaml
containers:
- name: kube-loxilb
  image: ghcr.io/loxilb-io/kube-loxilb:latest
  args:
  # Primary LoxiLB instance
  - --loxiURL=http://4.0.6.149:11111
  # Secondary LoxiLB instance (failover)
  - --loxiURL=http://4.0.6.150:11111
  - --cidrPools=defaultPool=4.0.5.2/32,pool2=4.0.4.1/24,pool3=4.0.3.1/24
  - --setRoles=0.0.0.0
  - --setBGP=65100  # BGP AS number for VIP advertisement
```

**BGP Configuration for Active-Passive:**

Configure LoxiLB instances to advertise VIPs via BGP only when active.

**On Primary LoxiLB:**
```bash
vagrant ssh loxilb -c "sudo docker exec -it loxilb loxicmd create bgp 65100 192.168.80.252"
```

**Health Check Script:**
Deploy a health check mechanism to promote secondary on primary failure.

### 3.2 Active-Active with ECMP

For maximum throughput, deploy active-active LoxiLB instances with ECMP (Equal-Cost Multi-Path) routing.

**Requirements:**
- **BGP Router**: Upstream router supporting ECMP
- **Consistent Hashing**: Ensure session persistence across instances

**Configuration:**

```yaml
# Kube-LoxiLB with multiple active instances
args:
- --loxiURL=http://4.0.6.149:11111,http://4.0.6.150:11111
- --extBGPPeers=192.168.80.1:65000  # Upstream BGP router
- --cidrPools=defaultPool=4.0.5.2/32,pool2=4.0.4.1/24,pool3=4.0.3.1/24
- --setMode=active-active
- --setHashAlgorithm=consistent  # For session persistence
```

**Verification:**

```bash
# Both LoxiLB instances should have identical LB rules
vagrant ssh loxilb -c "sudo docker exec -it loxilb loxicmd get lb"
vagrant ssh loxilb2 -c "sudo docker exec -it loxilb loxicmd get lb"

# BGP routes should show both LoxiLB instances advertising VIPs
# (Requires BGP router configuration)
```

### 3.3 Kubernetes Control Plane HA

For production, deploy K3s in high availability mode with multiple master nodes.

**3-Node Control Plane Architecture:**
- **master-1**: Primary control plane
- **master-2**: Secondary control plane
- **master-3**: Tertiary control plane
- **Embedded etcd**: Distributed datastore

**Deployment Steps:**

**Step 1: Initialize First Master**
```bash
curl -sfL https://get.k3s.io | INSTALL_K3S_VERSION=v1.22.9+k3s1 \
  INSTALL_K3S_EXEC="--cluster-init \
                    --disable traefik --disable servicelb \
                    --node-ip=${MASTER_IP}" sh -
```

**Step 2: Join Additional Masters**
```bash
# On master-2 and master-3
curl -sfL https://get.k3s.io | INSTALL_K3S_VERSION=v1.22.9+k3s1 \
  K3S_TOKEN=$(cat /vagrant/node-token) \
  INSTALL_K3S_EXEC="--server https://master-1:6443 \
                    --node-ip=${MASTER_IP}" sh -
```

**Step 3: Deploy Kube-LoxiLB with HA**
```yaml
spec:
  replicas: 3  # Deploy on each master
  affinity:
    podAntiAffinity:
      requiredDuringSchedulingIgnoredDuringExecution:
      - labelSelector:
          matchLabels:
            app: kube-loxilb-app
        topologyKey: kubernetes.io/hostname
```

---

## 4. Performance Tuning

### 4.1 eBPF Map Sizing

Optimize eBPF map sizes based on expected load.

**Connection Tracking Tuning:**

Default configuration supports 1M connections. For higher capacity:

```bash
# Modify LoxiLB source code (loxilb-ebpf/kernel/llb_kern_ct.h)
# Change:
# #define CT_MAP_ENTRIES    1000000
# To:
# #define CT_MAP_ENTRIES    5000000  (5M connections)

# Rebuild LoxiLB
cd loxilb-ebpf
make clean
make

# Note: Requires 5× memory (~20GB instead of 4GB)
```

**Load Balancer Rule Capacity:**

```bash
# Modify LoxiLB source code (loxilb-ebpf/kernel/llb_kern_lb.h)
# Change:
# #define LB_MAP_ENTRIES    100000
# To:
# #define LB_MAP_ENTRIES    500000  (500K rules)
```

### 4.2 CPU Pinning and NUMA Awareness

For bare-metal deployments, pin LoxiLB to specific CPU cores for optimal performance.

**Docker with CPU Pinning:**

```bash
docker run -u root --cap-add SYS_ADMIN \
  --restart unless-stopped \
  --privileged \
  --cpuset-cpus="0-3"  # Pin to cores 0-3 \
  --cpus="4.0"  # Limit to 4 CPUs \
  -dit -v /dev/log:/dev/log \
  --net=host \
  --name loxilb \
  ghcr.io/netlox-dev/loxilb-enterprise:latest
```

**NUMA Node Affinity:**

```bash
# Check NUMA topology
numactl --hardware

# Run LoxiLB on NUMA node 0 (where NIC is attached)
docker run --cpuset-mems="0" \  # NUMA node 0
  --cpuset-cpus="0-7" \  # Cores on NUMA node 0
  ...
```

### 4.3 Jumbo Frames

Enable jumbo frames (MTU 9000) for higher throughput on supporting infrastructure.

**Enable on Host:**

```bash
# On all VMs (loxilb, master, bastion)
vagrant ssh <vm-name> -c "sudo ip link set eth2 mtu 9000"
```

**Update NetworkAttachmentDefinition:**

```yaml
spec:
  config: '{
    "cniVersion": "0.3.1",
    "type": "macvlan",
    "master": "eth2",
    "mode": "bridge",
    "mtu": 9000,  # Jumbo frames
    "ipam": { ... }
  }'
```

**Verify:**

```bash
vagrant ssh master -c "sudo kubectl exec -it multus-pod-01 -- ip link show net1 | grep mtu"
# Expected: mtu 9000
```

### 4.4 Connection Tracking Timeout Tuning

Optimize connection tracking timeouts for different traffic patterns.

**LoxiLB Configuration:**

```bash
# Reduce TCP timeout for short-lived connections
vagrant ssh loxilb -c "sudo docker exec -it loxilb sysctl -w net.netfilter.nf_conntrack_tcp_timeout_established=300"

# Increase UDP timeout for streaming
vagrant ssh loxilb -c "sudo docker exec -it loxilb sysctl -w net.netfilter.nf_conntrack_udp_timeout=180"

# Increase SCTP timeout for long sessions
vagrant ssh loxilb -c "sudo docker exec -it loxilb sysctl -w net.netfilter.nf_conntrack_sctp_timeout=600"
```

---

## 5. Security Hardening

### 5.1 Network Policies with Multus

Apply Kubernetes NetworkPolicies to secondary networks.

**NetworkPolicy for MACVLAN Interface:**

```yaml
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: macvlan-policy
spec:
  podSelector:
    matchLabels:
      app: pod-01
  policyTypes:
  - Ingress
  - Egress
  ingress:
  # Allow only from LoxiLB (4.0.6.149)
  - from:
    - ipBlock:
        cidr: 4.0.6.149/32
    ports:
    - protocol: TCP
      port: 80
  egress:
  # Allow all egress
  - to:
    - ipBlock:
        cidr: 0.0.0.0/0
```

**Note:** NetworkPolicies apply to all pod interfaces. For per-interface policies, use CNI-specific mechanisms.

### 5.2 Pod Security Contexts

Apply security contexts to limit pod capabilities.

**Restricted Pod Security:**

```yaml
apiVersion: v1
kind: Pod
metadata:
  name: secure-pod
  annotations:
    k8s.v1.cni.cncf.io/networks: macvlan1
spec:
  securityContext:
    runAsNonRoot: true
    runAsUser: 1000
    fsGroup: 1000
    seccompProfile:
      type: RuntimeDefault
  containers:
  - name: nginx
    image: nginx:stable-alpine
    securityContext:
      allowPrivilegeEscalation: false
      capabilities:
        drop:
        - ALL
        add:
        - NET_BIND_SERVICE  # Only for binding to ports <1024
      readOnlyRootFilesystem: true
    volumeMounts:
    - name: tmp
      mountPath: /tmp
    - name: nginx-cache
      mountPath: /var/cache/nginx
  volumes:
  - name: tmp
    emptyDir: {}
  - name: nginx-cache
    emptyDir: {}
```

### 5.3 TLS for LoxiLB API

Secure LoxiLB API endpoint with TLS certificates.

**Generate Self-Signed Certificate:**

```bash
vagrant ssh loxilb -c "sudo docker exec -it loxilb openssl req -x509 -nodes -days 365 -newkey rsa:2048 \
  -keyout /etc/loxilb/server.key \
  -out /etc/loxilb/server.crt \
  -subj '/CN=loxilb.local'"
```

**Configure LoxiLB with TLS:**

```bash
# Restart LoxiLB with TLS enabled
vagrant ssh loxilb -c "sudo docker stop loxilb"
vagrant ssh loxilb -c "sudo docker run -u root --cap-add SYS_ADMIN \
  --restart unless-stopped \
  --privileged \
  -dit -v /dev/log:/dev/log \
  -v /etc/loxilb:/etc/loxilb \
  --net=host \
  --name loxilb \
  ghcr.io/netlox-dev/loxilb-enterprise:latest \
  --tls-cert=/etc/loxilb/server.crt \
  --tls-key=/etc/loxilb/server.key"
```

**Update Kube-LoxiLB:**

```yaml
args:
- --loxiURL=https://4.0.6.149:11111  # HTTPS instead of HTTP
- --tls-verify=false  # For self-signed certs (use CA cert in production)
```

### 5.4 RBAC Hardening

Apply principle of least privilege to kube-loxilb service account.

**Restricted ClusterRole:**

```yaml
kind: ClusterRole
apiVersion: rbac.authorization.k8s.io/v1
metadata:
  name: kube-loxilb-restricted
rules:
# Read-only access to services
- apiGroups: [""]
  resources: ["services"]
  verbs: ["get", "watch", "list"]
# Read-only access to endpoints
- apiGroups: [""]
  resources: ["endpoints"]
  verbs: ["get", "watch", "list"]
# Read-only access to nodes
- apiGroups: [""]
  resources: ["nodes"]
  verbs: ["get", "list"]
# Limited write access to service status only
- apiGroups: [""]
  resources: ["services/status"]
  verbs: ["patch"]
```

---

## 6. Production Deployment Guidelines

### 6.1 Resource Sizing

**LoxiLB VM Sizing:**

| Load Profile | vCPUs | Memory | Notes |
|--------------|-------|--------|-------|
| Small (< 10K conn/sec) | 4 | 8 GB | Basic deployment |
| Medium (10K-50K conn/sec) | 8 | 16 GB | Standard production |
| Large (50K-200K conn/sec) | 16 | 32 GB | High-performance |
| Extra Large (> 200K conn/sec) | 32 | 64 GB | Bare-metal recommended |

**K3s Master Node Sizing:**

| Cluster Size | vCPUs | Memory | Notes |
|--------------|-------|--------|-------|
| 1-10 nodes | 2 | 4 GB | Single master |
| 10-50 nodes | 4 | 8 GB | HA recommended |
| 50-100 nodes | 8 | 16 GB | HA required |
| 100+ nodes | 16 | 32 GB | Use full K8s instead |

### 6.2 Monitoring and Alerting

**Deploy Prometheus for Metrics Collection:**

```bash
# Install kube-prometheus-stack
vagrant ssh master -c "sudo kubectl create ns monitoring"
vagrant ssh master -c "helm install prometheus prometheus-community/kube-prometheus-stack -n monitoring"
```

**LoxiLB Metrics Endpoint:**

LoxiLB exposes Prometheus metrics at `/metrics`:

```bash
curl http://4.0.6.149:11111/metrics

# Sample metrics:
# loxilb_lb_rules_total 4
# loxilb_endpoints_total 2
# loxilb_connections_active 125
# loxilb_packets_processed_total 1234567
```

**ServiceMonitor for LoxiLB:**

```yaml
apiVersion: monitoring.coreos.com/v1
kind: ServiceMonitor
metadata:
  name: loxilb-metrics
  namespace: monitoring
spec:
  endpoints:
  - interval: 30s
    port: api
    path: /metrics
  selector:
    matchLabels:
      app: loxilb
```

**Critical Alerts:**

```yaml
apiVersion: monitoring.coreos.com/v1
kind: PrometheusRule
metadata:
  name: loxilb-alerts
  namespace: monitoring
spec:
  groups:
  - name: loxilb
    interval: 30s
    rules:
    - alert: LoxiLBDown
      expr: up{job="loxilb"} == 0
      for: 1m
      labels:
        severity: critical
      annotations:
        summary: "LoxiLB instance down"
    - alert: HighConnectionRate
      expr: rate(loxilb_connections_total[5m]) > 10000
      for: 5m
      labels:
        severity: warning
      annotations:
        summary: "High connection rate detected"
    - alert: ConnectionTableNearFull
      expr: loxilb_connections_active / loxilb_connections_max > 0.9
      for: 5m
      labels:
        severity: critical
      annotations:
        summary: "Connection tracking table > 90% full"
```

### 6.3 Backup and Disaster Recovery

**LoxiLB Configuration Backup:**

```bash
# Backup LoxiLB configuration via API
vagrant ssh loxilb -c "curl -s http://4.0.6.149:11111/netlox/v1/config/loadbalancer/all > /vagrant/loxilb-backup-\$(date +%Y%m%d).json"
```

**Kubernetes State Backup:**

```bash
# Backup K3s using Velero
vagrant ssh master -c "velero backup create k3s-backup --include-namespaces default,kube-system"

# Or manual backup
vagrant ssh master -c "sudo kubectl get all -A -o yaml > /vagrant/k3s-state-\$(date +%Y%m%d).yaml"
```

**Disaster Recovery Procedure:**

1. **Restore VMs**: Redeploy from Vagrantfile
2. **Restore K3s**: Apply backed-up manifests
3. **Restore LoxiLB**: Replay configuration via API
4. **Verify Services**: Run validation.sh

### 6.4 Upgrade Procedures

**Upgrade K3s:**

```bash
# Upgrade K3s version
vagrant ssh master -c "sudo curl -sfL https://get.k3s.io | INSTALL_K3S_VERSION=v1.23.15+k3s1 sh -"

# Verify upgrade
vagrant ssh master -c "sudo kubectl version"
```

**Upgrade LoxiLB:**

```bash
# Pull new LoxiLB image
vagrant ssh loxilb -c "sudo docker pull ghcr.io/netlox-dev/loxilb-enterprise:v0.9.5"

# Backup current configuration
vagrant ssh loxilb -c "curl -s http://localhost:11111/netlox/v1/config/loadbalancer/all > /tmp/lb-config.json"

# Recreate container with new image
vagrant ssh loxilb -c "sudo docker stop loxilb && sudo docker rm loxilb"
vagrant ssh loxilb -c "sudo docker run -u root --cap-add SYS_ADMIN \
  --restart unless-stopped --privileged -dit \
  -v /dev/log:/dev/log --net=host --name loxilb \
  ghcr.io/netlox-dev/loxilb-enterprise:v0.9.5"

# Wait for LoxiLB to be ready
sleep 30

# Trigger kube-loxilb to repopulate rules
vagrant ssh master -c "sudo kubectl rollout restart deployment kube-loxilb -n kube-system"
```

**Upgrade Multus:**

```bash
# Download new Multus DaemonSet manifest
vagrant ssh master -c "curl -O https://raw.githubusercontent.com/k8snetworkplumbingwg/multus-cni/master/deployments/multus-daemonset.yml"

# Apply updated manifest
vagrant ssh master -c "sudo kubectl apply -f multus-daemonset.yml"

# Verify rollout
vagrant ssh master -c "sudo kubectl rollout status daemonset kube-multus-ds -n kube-system"
```

---

## 7. Integration Scenarios

### 7.1 SR-IOV with Multus

For ultra-low latency and high throughput, combine SR-IOV with Multus.

**Prerequisites:**
- SR-IOV capable NIC
- SR-IOV enabled in BIOS
- Physical hardware (not VirtualBox)

**Deploy SR-IOV Device Plugin:**

```bash
vagrant ssh master -c "sudo kubectl apply -f https://raw.githubusercontent.com/k8snetworkplumbingwg/sriov-network-device-plugin/master/deployments/sriovdp-daemonset.yaml"
```

**SR-IOV NetworkAttachmentDefinition:**

```yaml
apiVersion: "k8s.cni.cncf.io/v1"
kind: NetworkAttachmentDefinition
metadata:
  name: sriov-net1
spec:
  config: '{
    "cniVersion": "0.3.1",
    "type": "sriov",
    "vlan": 100,
    "vfPool": "eth0#0-3",  # VF pool
    "ipam": {
      "type": "host-local",
      "subnet": "4.0.8.0/24",
      "rangeStart": "4.0.8.10",
      "rangeEnd": "4.0.8.100",
      "gateway": "4.0.8.1"
    }
  }'
```

**Pod with SR-IOV:**

```yaml
apiVersion: v1
kind: Pod
metadata:
  name: sriov-pod
  annotations:
    k8s.v1.cni.cncf.io/networks: sriov-net1
spec:
  containers:
  - name: app
    image: nginx:alpine
    resources:
      requests:
        intel.com/sriov: '1'  # Request 1 VF
      limits:
        intel.com/sriov: '1'
```

### 7.2 Service Mesh Integration (Linkerd)

Integrate Multus with Linkerd service mesh for advanced traffic management.

**Deploy Linkerd:**

```bash
# Install Linkerd CLI
vagrant ssh master -c "curl -sL https://run.linkerd.io/install | sh"

# Install Linkerd control plane
vagrant ssh master -c "linkerd install | sudo kubectl apply -f -"

# Verify installation
vagrant ssh master -c "linkerd check"
```

**Mesh Pod with Multus:**

```yaml
apiVersion: v1
kind: Pod
metadata:
  name: meshed-multus-pod
  annotations:
    k8s.v1.cni.cncf.io/networks: macvlan1
    linkerd.io/inject: enabled  # Linkerd sidecar injection
spec:
  containers:
  - name: app
    image: nginx:alpine
```

**Traffic Splitting with LoxiLB + Linkerd:**

```yaml
# LoxiLB handles external load balancing
# Linkerd handles internal service-to-service routing

# Service for external access via LoxiLB
apiVersion: v1
kind: Service
metadata:
  name: external-service
  annotations:
    loxilb.io/multus-nets: macvlan1
spec:
  type: LoadBalancer
  loadBalancerClass: loxilb.io/loxilb
  selector:
    app: web
  ports:
  - port: 80
---
# Linkerd TrafficSplit for canary deployment
apiVersion: split.smi-spec.io/v1alpha2
kind: TrafficSplit
metadata:
  name: web-split
spec:
  service: web
  backends:
  - service: web-v1
    weight: 90
  - service: web-v2
    weight: 10  # 10% to canary
```

### 7.3 Cilium CNI with Multus

Use Cilium as primary CNI with Multus for secondary networks.

**Deploy Cilium:**

```bash
vagrant ssh master -c "helm repo add cilium https://helm.cilium.io/"
vagrant ssh master -c "helm install cilium cilium/cilium --version 1.14.5 \
  --namespace kube-system \
  --set operator.replicas=1"
```

**Update Multus Configuration:**

```yaml
# In multus-daemonset.yml, update delegate to Cilium
delegates: [
  {
    "cniVersion": "0.3.1",
    "name": "cilium-cni-network",
    "plugins": [
      {
        "type": "cilium-cni"
      }
    ]
  }
]
```

**Benefits:**
- **eBPF-based primary networking** with Cilium
- **MACVLAN secondary networks** for legacy workloads
- **Unified eBPF data plane** for both CNIs

---

## Advanced Configuration Summary

**Key Takeaways:**

1. **Multi-Network**: Deploy multiple MACVLAN networks for network segmentation
2. **IPAM Flexibility**: Use static, DHCP, or Whereabouts IPAM as needed
3. **High Availability**: Deploy multiple LoxiLB instances with BGP for failover
4. **Performance**: Tune eBPF maps, CPU pinning, and jumbo frames for high throughput
5. **Security**: Apply NetworkPolicies, pod security contexts, and TLS
6. **Production**: Size resources appropriately, implement monitoring, and plan for DR
7. **Integration**: Combine with SR-IOV, service mesh, and advanced CNIs
---
# K3s with Flannel and Multus CNI - Part 7: Reference and Appendix

---

## Table of Contents
1. [Quick Reference Guide](#1-quick-reference-guide)
2. [Configuration File Templates](#2-configuration-file-templates)
3. [Command Reference](#3-command-reference)
4. [Network Port Table](#4-network-port-table)
5. [Environment Variables](#5-environment-variables)
6. [Glossary](#6-glossary)
7. [Useful Links and Resources](#7-useful-links-and-resources)
8. [Frequently Asked Questions](#8-frequently-asked-questions)

---

## 1. Quick Reference Guide

### 1.1 One-Page Cheat Sheet

**Deployment Commands:**
```bash
# Deploy infrastructure
cd /path/to/loxilb-enterprise/cicd/k3s-flannel-multus
vagrant up

# Run validation
./validation.sh

# Cleanup
vagrant destroy -f
```

**Common Debugging:**
```bash
# Check service external IP
vagrant ssh master -c "sudo kubectl get svc"

# Check LoxiLB rules
vagrant ssh loxilb -c "sudo docker exec -it loxilb loxicmd get lb"

# Check pod network interfaces
vagrant ssh master -c "sudo kubectl exec -it <pod-name> -- ip addr show"

# View kube-loxilb logs
vagrant ssh master -c "sudo kubectl logs -n kube-system deployment/kube-loxilb --tail=50"
```

**Critical File Locations:**
```
/vagrant/Vagrantfile                           # VM infrastructure
/vagrant/loxilb.sh                             # LoxiLB VM provisioning
/vagrant/master.sh                             # K3s master provisioning
/vagrant/kube-loxilb.yml                       # LoxiLB controller
/vagrant/multus/macvlan.yml                    # MACVLAN network
/vagrant/multus/multus-pod.yml                 # TCP service pod
/vagrant/multus/multus-service.yml             # TCP load balancer service
/vagrant/multus/multus-sctp-pod.yml            # SCTP service pod
/vagrant/multus/multus-sctp-service.yml        # SCTP multi-homing service
```

### 1.2 IP Address Quick Reference

| Component | Interface | IP Address | Subnet | Notes |
|-----------|-----------|------------|--------|-------|
| Bastion | eth1 | 192.168.80.252 | 192.168.80.0/24 | Management network |
| LoxiLB | eth1 | 4.0.5.2 | 4.0.5.0/24 | External VIP network |
| LoxiLB | eth2 | 4.0.6.149 | 4.0.6.0/24 | MACVLAN gateway |
| LoxiLB | eth0 (mgmt) | 192.168.80.11 | 192.168.80.0/24 | Management access |
| Master | eth1 | 192.168.80.10 | 192.168.80.0/24 | Kubernetes API |
| Master | eth2 | 4.0.6.1 | 4.0.6.0/24 | MACVLAN parent |
| Pods (Flannel) | eth0 | 10.42.0.0/16 | 10.42.0.0/16 | Primary CNI |
| Pods (MACVLAN) | net1 | 4.0.6.3-100 | 4.0.6.0/24 | Secondary CNI |
| VIP Pool (default) | - | 4.0.5.2/32 | - | Primary VIP |
| VIP Pool (pool2) | - | 4.0.4.1/24 | - | SCTP secondary |
| VIP Pool (pool3) | - | 4.0.3.1/24 | - | SCTP secondary |

### 1.3 Service Annotation Quick Reference

**LoxiLB Service Annotations:**

```yaml
metadata:
  annotations:
    # Multi-network endpoint selection
    loxilb.io/multus-nets: "macvlan1"

    # Load balancing mode (onearm, fullnat, dsr)
    loxilb.io/lbmode: "onearm"

    # Secondary IP pools for SCTP multi-homing
    loxilb.io/poolSelectSecondary: "pool2,pool3"

    # Session persistence (none, client-ip, cookie)
    loxilb.io/sessionAffinity: "client-ip"

    # Health check configuration
    loxilb.io/probeType: "http"
    loxilb.io/probePath: "/health"
    loxilb.io/probePort: "8080"
    loxilb.io/probeInterval: "10"
```

**Multus Pod Annotations:**

```yaml
metadata:
  annotations:
    # Single network attachment
    k8s.v1.cni.cncf.io/networks: "macvlan1"

    # Multiple network attachments
    k8s.v1.cni.cncf.io/networks: "macvlan1, macvlan2"

    # Detailed network configuration with static IP
    k8s.v1.cni.cncf.io/networks: |
      [
        {
          "name": "macvlan1",
          "ips": ["4.0.6.50/24"],
          "gateway": ["4.0.6.149"]
        }
      ]
```

---

## 2. Configuration File Templates

### 2.1 NetworkAttachmentDefinition Templates

**MACVLAN Bridge Mode (Default):**

```yaml
apiVersion: "k8s.cni.cncf.io/v1"
kind: NetworkAttachmentDefinition
metadata:
  name: macvlan-bridge
  namespace: default
spec:
  config: '{
    "cniVersion": "0.3.1",
    "type": "macvlan",
    "master": "eth2",
    "mode": "bridge",
    "ipam": {
      "type": "host-local",
      "ranges": [
        [{
          "subnet": "4.0.6.0/24",
          "rangeStart": "4.0.6.10",
          "rangeEnd": "4.0.6.100",
          "routes": [{"dst": "0.0.0.0/0"}],
          "gateway": "4.0.6.149"
        }]
      ]
    }
  }'
```

**MACVLAN Private Mode (Pod Isolation):**

```yaml
apiVersion: "k8s.cni.cncf.io/v1"
kind: NetworkAttachmentDefinition
metadata:
  name: macvlan-private
  namespace: default
spec:
  config: '{
    "cniVersion": "0.3.1",
    "type": "macvlan",
    "master": "eth2",
    "mode": "private",
    "ipam": {
      "type": "host-local",
      "ranges": [
        [{
          "subnet": "4.0.6.0/24",
          "rangeStart": "4.0.6.101",
          "rangeEnd": "4.0.6.200",
          "gateway": "4.0.6.149"
        }]
      ]
    }
  }'
```

**Static IPAM:**

```yaml
apiVersion: "k8s.cni.cncf.io/v1"
kind: NetworkAttachmentDefinition
metadata:
  name: macvlan-static
  namespace: default
spec:
  config: '{
    "cniVersion": "0.3.1",
    "type": "macvlan",
    "master": "eth2",
    "mode": "bridge",
    "ipam": {
      "type": "static"
    }
  }'
```

**DHCP IPAM:**

```yaml
apiVersion: "k8s.cni.cncf.io/v1"
kind: NetworkAttachmentDefinition
metadata:
  name: macvlan-dhcp
  namespace: default
spec:
  config: '{
    "cniVersion": "0.3.1",
    "type": "macvlan",
    "master": "eth2",
    "mode": "bridge",
    "ipam": {
      "type": "dhcp"
    }
  }'
```

**Whereabouts IPAM (Cluster-wide IP management):**

```yaml
apiVersion: "k8s.cni.cncf.io/v1"
kind: NetworkAttachmentDefinition
metadata:
  name: macvlan-whereabouts
  namespace: default
spec:
  config: '{
    "cniVersion": "0.3.1",
    "type": "macvlan",
    "master": "eth2",
    "mode": "bridge",
    "ipam": {
      "type": "whereabouts",
      "range": "4.0.6.0/24",
      "range_start": "4.0.6.10",
      "range_end": "4.0.6.200",
      "gateway": "4.0.6.149"
    }
  }'
```

### 2.2 Service Templates

**TCP Service (One-Arm Mode):**

```yaml
apiVersion: v1
kind: Service
metadata:
  name: tcp-service
  annotations:
    loxilb.io/multus-nets: "macvlan1"
    loxilb.io/lbmode: "onearm"
spec:
  type: LoadBalancer
  loadBalancerClass: loxilb.io/loxilb
  externalTrafficPolicy: Local
  selector:
    app: web-app
  ports:
    - name: http
      port: 80
      targetPort: 8080
      protocol: TCP
```

**SCTP Service (Multi-Homing):**

```yaml
apiVersion: v1
kind: Service
metadata:
  name: sctp-service
  annotations:
    loxilb.io/multus-nets: "macvlan1"
    loxilb.io/lbmode: "fullnat"
    loxilb.io/poolSelectSecondary: "pool2,pool3"
spec:
  type: LoadBalancer
  loadBalancerClass: loxilb.io/loxilb
  externalTrafficPolicy: Local
  selector:
    app: sctp-server
  ports:
    - name: sctp
      port: 9999
      targetPort: 9999
      protocol: SCTP
```

**UDP Service:**

```yaml
apiVersion: v1
kind: Service
metadata:
  name: udp-service
  annotations:
    loxilb.io/multus-nets: "macvlan1"
    loxilb.io/lbmode: "fullnat"
spec:
  type: LoadBalancer
  loadBalancerClass: loxilb.io/loxilb
  externalTrafficPolicy: Local
  selector:
    app: udp-app
  ports:
    - name: dns
      port: 53
      targetPort: 53
      protocol: UDP
```

**Service with Session Persistence:**

```yaml
apiVersion: v1
kind: Service
metadata:
  name: sticky-service
  annotations:
    loxilb.io/multus-nets: "macvlan1"
    loxilb.io/lbmode: "onearm"
    loxilb.io/sessionAffinity: "client-ip"
    loxilb.io/sessionAffinityTimeout: "3600"  # 1 hour
spec:
  type: LoadBalancer
  loadBalancerClass: loxilb.io/loxilb
  externalTrafficPolicy: Local
  selector:
    app: stateful-app
  ports:
    - port: 443
      targetPort: 443
      protocol: TCP
```

### 2.3 Pod Templates

**Single Network Pod:**

```yaml
apiVersion: v1
kind: Pod
metadata:
  name: single-net-pod
  labels:
    app: web-app
  annotations:
    k8s.v1.cni.cncf.io/networks: "macvlan1"
spec:
  containers:
  - name: nginx
    image: nginx:stable-alpine
    ports:
    - containerPort: 80
```

**Multi-Network Pod:**

```yaml
apiVersion: v1
kind: Pod
metadata:
  name: multi-net-pod
  labels:
    app: multi-tier
  annotations:
    k8s.v1.cni.cncf.io/networks: "macvlan1, macvlan2"
spec:
  containers:
  - name: app
    image: myapp:latest
    ports:
    - containerPort: 8080
```

**Pod with Static IP:**

```yaml
apiVersion: v1
kind: Pod
metadata:
  name: static-ip-pod
  labels:
    app: database
  annotations:
    k8s.v1.cni.cncf.io/networks: |
      [
        {
          "name": "macvlan-static",
          "ips": ["4.0.6.50/24"],
          "gateway": ["4.0.6.149"]
        }
      ]
spec:
  containers:
  - name: postgres
    image: postgres:14-alpine
    ports:
    - containerPort: 5432
```

### 2.4 Kube-LoxiLB Deployment Template

```yaml
apiVersion: v1
kind: ServiceAccount
metadata:
  name: kube-loxilb
  namespace: kube-system
---
kind: ClusterRole
apiVersion: rbac.authorization.k8s.io/v1
metadata:
  name: kube-loxilb
rules:
  - apiGroups: [""]
    resources: ["services", "endpoints", "nodes"]
    verbs: ["get", "watch", "list", "patch"]
---
kind: ClusterRoleBinding
apiVersion: rbac.authorization.k8s.io/v1
metadata:
  name: kube-loxilb
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: kube-loxilb
subjects:
  - kind: ServiceAccount
    name: kube-loxilb
    namespace: kube-system
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: kube-loxilb
  namespace: kube-system
  labels:
    app: kube-loxilb-app
spec:
  replicas: 1
  selector:
    matchLabels:
      app: kube-loxilb-app
  template:
    metadata:
      labels:
        app: kube-loxilb-app
    spec:
      hostNetwork: true
      tolerations:
        - effect: NoSchedule
          operator: Exists
      priorityClassName: system-node-critical
      serviceAccountName: kube-loxilb
      containers:
      - name: kube-loxilb
        image: ghcr.io/loxilb-io/kube-loxilb:latest
        imagePullPolicy: Always
        command:
        - /bin/kube-loxilb
        args:
        # LoxiLB API endpoint
        - --loxiURL=http://4.0.6.149:11111

        # IP pools configuration
        - --cidrPools=defaultPool=4.0.5.2/32,pool2=4.0.4.1/24,pool3=4.0.3.1/24

        # Node roles (0.0.0.0 = all nodes)
        - --setRoles=0.0.0.0

        # Optional: External BGP peers for VIP advertisement
        # - --extBGPPeers=192.168.80.1:65000

        # Optional: BGP AS number
        # - --setBGP=65100

        # Optional: HA mode (active-active or active-passive)
        # - --setMode=active-active
```

---

## 3. Command Reference

### 3.1 Vagrant Commands

**VM Management:**
```bash
# Start all VMs
vagrant up

# Start specific VM
vagrant up <vm-name>  # bastion, loxilb, master

# Halt all VMs (graceful shutdown)
vagrant halt

# Halt specific VM
vagrant halt <vm-name>

# Restart VM
vagrant reload <vm-name>

# Destroy all VMs (delete)
vagrant destroy -f

# Show VM status
vagrant status

# Global VM status
vagrant global-status

# SSH to VM
vagrant ssh <vm-name>

# Run command on VM
vagrant ssh <vm-name> -c "<command>"

# Reprovision VM (run provisioning scripts)
vagrant provision <vm-name>
```

### 3.2 kubectl Commands

**Service Management:**
```bash
# List services
kubectl get svc -A

# Get service details
kubectl describe svc <service-name>

# Get service YAML
kubectl get svc <service-name> -o yaml

# Get service external IP
kubectl get svc <service-name> -o jsonpath='{.status.loadBalancer.ingress[0].ip}'

# Get service endpoints
kubectl get endpoints <service-name>

# Delete service
kubectl delete svc <service-name>
```

**Pod Management:**
```bash
# List pods
kubectl get pods -A -o wide

# Get pod details
kubectl describe pod <pod-name>

# Get pod logs
kubectl logs <pod-name> [-c <container-name>]

# Follow pod logs
kubectl logs -f <pod-name>

# Execute command in pod
kubectl exec -it <pod-name> -- <command>

# Get pod network info
kubectl exec -it <pod-name> -- ip addr show

# Delete pod
kubectl delete pod <pod-name>

# Force delete pod
kubectl delete pod <pod-name> --grace-period=0 --force
```

**NetworkAttachmentDefinition Management:**
```bash
# List NADs
kubectl get network-attachment-definitions -A

# Get NAD details
kubectl describe network-attachment-definitions <nad-name>

# Get NAD YAML
kubectl get network-attachment-definitions <nad-name> -o yaml

# Delete NAD
kubectl delete network-attachment-definitions <nad-name>
```

**Deployment Management:**
```bash
# List deployments
kubectl get deployments -A

# Restart deployment
kubectl rollout restart deployment <deployment-name> -n <namespace>

# Check rollout status
kubectl rollout status deployment <deployment-name> -n <namespace>

# Scale deployment
kubectl scale deployment <deployment-name> --replicas=<count> -n <namespace>
```

**Node Management:**
```bash
# List nodes
kubectl get nodes -o wide

# Get node details
kubectl describe node <node-name>

# Cordon node (prevent scheduling)
kubectl cordon <node-name>

# Uncordon node
kubectl uncordon <node-name>

# Drain node (evict pods)
kubectl drain <node-name> --ignore-daemonsets --delete-emptydir-data
```

### 3.3 loxicmd Commands

**Load Balancer Management:**
```bash
# List load balancer rules
loxicmd get lb

# List with endpoint details
loxicmd get lb -o wide

# Delete load balancer rule
loxicmd delete lb <vip> --proto=<proto> --port=<port>

# Example: Delete TCP rule
loxicmd delete lb 4.0.5.2 --proto=tcp --port=55002
```

**Endpoint Management:**
```bash
# List endpoints
loxicmd get ep

# List with details
loxicmd get ep -o wide
```

**Connection Tracking:**
```bash
# List active connections
loxicmd get conntrack

# Count connections
loxicmd get conntrack | wc -l

# Filter by VIP
loxicmd get conntrack | grep <vip>
```

**Status and Health:**
```bash
# Get LoxiLB status
loxicmd get status

# Get version
loxicmd version
```

**BGP Management:**
```bash
# Create BGP neighbor
loxicmd create bgp <local-as> <peer-ip>

# Example: Configure BGP
loxicmd create bgp 65100 192.168.80.1

# Delete BGP neighbor
loxicmd delete bgp <peer-ip>

# Get BGP status
loxicmd get bgp
```

### 3.4 Docker Commands (for LoxiLB)

**Container Management:**
```bash
# List containers
sudo docker ps

# Container logs
sudo docker logs loxilb

# Follow logs
sudo docker logs -f loxilb

# Last 50 lines
sudo docker logs --tail=50 loxilb

# Execute command in container
sudo docker exec -it loxilb <command>

# Example: Run loxicmd
sudo docker exec -it loxilb loxicmd get lb

# Restart container
sudo docker restart loxilb

# Stop container
sudo docker stop loxilb

# Start container
sudo docker start loxilb

# Remove container
sudo docker rm -f loxilb

# Container stats
sudo docker stats --no-stream loxilb

# Inspect container
sudo docker inspect loxilb
```

**Image Management:**
```bash
# Pull latest image
sudo docker pull ghcr.io/netlox-dev/loxilb-enterprise:latest

# List images
sudo docker images | grep loxilb

# Remove image
sudo docker rmi ghcr.io/netlox-dev/loxilb-enterprise:<tag>
```

### 3.5 Network Debugging Commands

**Connectivity Testing:**
```bash
# Ping test
ping -c 3 <ip-address>

# Traceroute
traceroute <ip-address>

# TCP port test
nc -zv <ip> <port>

# HTTP test
curl -v http://<ip>:<port>

# SCTP test
sctp_darn -H 0.0.0.0 -h <ip> -p <port> -s < input
```

**Network Interface Commands:**
```bash
# Show interfaces
ip addr show

# Show specific interface
ip addr show <interface>

# Show routing table
ip route show

# Show ARP table
arp -n

# Enable promiscuous mode
sudo ifconfig <interface> promisc

# Check promiscuous mode
ip link show <interface> | grep PROMISC
```

**Packet Capture:**
```bash
# Capture on interface
sudo tcpdump -i <interface>

# Capture with filter
sudo tcpdump -i <interface> host <ip>

# Capture specific protocol
sudo tcpdump -i <interface> sctp

# Save to file
sudo tcpdump -i <interface> -w capture.pcap

# Read from file
sudo tcpdump -r capture.pcap

# Verbose output
sudo tcpdump -i <interface> -vvv
```

---

## 4. Network Port Table

| Port | Protocol | Component | Purpose | Direction |
|------|----------|-----------|---------|-----------|
| 6443 | TCP | K3s API Server | Kubernetes API | Master → Inbound |
| 10250 | TCP | Kubelet | Kubelet API | Master → Inbound |
| 11111 | TCP | LoxiLB | REST API | LoxiLB → Inbound |
| 179 | TCP | BGP (Optional) | BGP routing protocol | LoxiLB ↔ Router |
| 55002 | TCP | TCP Test Service | HTTP application traffic | VIP → Pod |
| 55002 | SCTP | SCTP Test Service | SCTP application traffic | VIP → Pod |
| 80 | TCP | Pod (nginx) | Web server | Pod → Internal |
| 9999 | SCTP | Pod (sctp-darn) | SCTP server | Pod → Internal |
| 53 | UDP | CoreDNS | DNS resolution | Cluster → Internal |
| 8472 | UDP | Flannel VXLAN | Overlay networking | Node ↔ Node |
| 22 | TCP | SSH | VM management | Host → VMs |

**Security Recommendations:**
- Restrict K3s API (6443) to management network only
- Restrict LoxiLB API (11111) to master nodes only
- Use firewall rules to block unnecessary external access
- Enable TLS for LoxiLB API in production

---

## 5. Environment Variables

### 5.1 Provisioning Script Variables

**loxilb.sh:**
```bash
LOXILB_IP          # Extracted from eth1 interface (4.0.5.2)
```

**master.sh:**
```bash
MASTER_IP          # Extracted from eth1 interface (192.168.80.10)
```

**worker.sh:**
```bash
WORKER_ADDR        # Worker node IP
MASTER_ADDR        # Read from /vagrant/master-ip
NODE_TOKEN         # Read from /vagrant/node-token
```

### 5.2 Kube-LoxiLB Environment Variables

Kube-loxilb accepts configuration via command-line arguments (not environment variables), but these can be converted:

```bash
# Example environment variable approach (requires custom entrypoint)
LOXILB_URL=http://4.0.6.149:11111
CIDR_POOLS=defaultPool=4.0.5.2/32,pool2=4.0.4.1/24,pool3=4.0.3.1/24
SET_ROLES=0.0.0.0
```

### 5.3 K3s Environment Variables

```bash
INSTALL_K3S_VERSION=v1.22.9+k3s1           # K3s version to install
INSTALL_K3S_EXEC="--disable traefik ..."   # K3s startup arguments
K3S_URL="https://${MASTER_ADDR}:6443"      # Master API URL (for workers)
K3S_TOKEN="${NODE_TOKEN}"                  # Cluster join token
```

---

## 6. Glossary

**BGP (Border Gateway Protocol):**
Routing protocol used to exchange routing information between autonomous systems. LoxiLB can use BGP to advertise VIPs to upstream routers.

**CNI (Container Network Interface):**
Specification and libraries for configuring network interfaces in Linux containers. Flannel and Multus are CNI implementations.

**DSR (Direct Server Return):**
Load balancing mode where response traffic bypasses the load balancer and goes directly from backend to client.

**eBPF (Extended Berkeley Packet Filter):**
In-kernel virtual machine that allows safe execution of programs in the Linux kernel. LoxiLB uses eBPF for high-performance packet processing.

**ECMP (Equal-Cost Multi-Path):**
Routing strategy where packets are distributed across multiple paths with equal cost for load balancing and redundancy.

**Flannel:**
Simple overlay network for Kubernetes that provides layer 3 IPv4 network between nodes.

**FULLNAT (Full Network Address Translation):**
Load balancing mode where both source and destination IPs are translated. Required for SCTP multi-homing.

**IPAM (IP Address Management):**
System for allocating and tracking IP addresses in a network. CNI plugins use IPAM to assign pod IPs.

**K3s:**
Lightweight Kubernetes distribution designed for resource-constrained environments and edge computing.

**Kube-loxilb:**
Kubernetes controller that syncs LoadBalancer services to LoxiLB via API.

**LoxiLB:**
Cloud-native load balancer built with Go and eBPF for high-performance L4/L7 load balancing.

**MACVLAN:**
Linux kernel driver that allows creating multiple virtual network interfaces with different MAC addresses on a single physical interface.

**Multus CNI:**
Meta-CNI plugin that enables attaching multiple network interfaces to Kubernetes pods.

**NAD (NetworkAttachmentDefinition):**
Kubernetes CRD used by Multus to define secondary networks.

**One-Arm Mode:**
Load balancing mode where load balancer and backends are on the same network, preserving client source IPs.

**Promiscuous Mode:**
Network interface mode where all packets are received, not just those destined for the interface's MAC address. Required for MACVLAN bridge mode.

**SCTP (Stream Control Transmission Protocol):**
Transport layer protocol designed for telephony signaling. Supports multi-homing and multi-streaming.

**SCTP Multi-Homing:**
SCTP feature where a single association can use multiple IP addresses for redundancy and failover.

**VIP (Virtual IP):**
IP address that is not tied to a specific physical network interface. Used as the entry point for load-balanced services.

**VXLAN (Virtual Extensible LAN):**
Network virtualization technology that encapsulates layer 2 Ethernet frames in UDP packets. Used by Flannel for overlay networking.

---

## 7. Useful Links and Resources

### 7.1 Official Documentation

**LoxiLB:**
- GitHub: https://github.com/loxilb-io/loxilb
- Documentation: https://loxilb-io.github.io/loxilbdocs/
- Kube-loxilb: https://github.com/loxilb-io/kube-loxilb

**Multus CNI:**
- GitHub: https://github.com/k8snetworkplumbingwg/multus-cni
- Documentation: https://github.com/k8snetworkplumbingwg/multus-cni/blob/master/docs/quickstart.md

**K3s:**
- Official Site: https://k3s.io/
- Documentation: https://docs.k3s.io/
- GitHub: https://github.com/k3s-io/k3s

**Flannel:**
- GitHub: https://github.com/flannel-io/flannel
- Documentation: https://github.com/flannel-io/flannel/blob/master/Documentation/

**Vagrant:**
- Official Site: https://www.vagrantup.com/
- Documentation: https://www.vagrantup.com/docs

### 7.2 Related Technologies

**eBPF:**
- Official Site: https://ebpf.io/
- eBPF Summit: https://ebpf.io/summit/

**SCTP:**
- RFC 4960: https://datatracker.ietf.org/doc/html/rfc4960
- Linux SCTP: https://github.com/sctp/lksctp-tools

**MACVLAN:**
- Linux Kernel Docs: https://www.kernel.org/doc/Documentation/networking/macvlan.txt

**Kubernetes:**
- Official Site: https://kubernetes.io/
- Documentation: https://kubernetes.io/docs/

**CNI Specification:**
- GitHub: https://github.com/containernetworking/cni
- Specification: https://github.com/containernetworking/cni/blob/main/SPEC.md

### 7.3 Community and Support

**LoxiLB Community:**
- Slack: https://loxilb.slack.com/
- GitHub Issues: https://github.com/loxilb-io/loxilb/issues
- GitHub Discussions: https://github.com/loxilb-io/loxilb/discussions

**Kubernetes Community:**
- Slack: https://kubernetes.slack.com/
- Forum: https://discuss.kubernetes.io/
- Stack Overflow: https://stackoverflow.com/questions/tagged/kubernetes

**CNCF (Cloud Native Computing Foundation):**
- Official Site: https://www.cncf.io/
- Landscape: https://landscape.cncf.io/

---

## 8. Frequently Asked Questions

### 8.1 General Questions

**Q: What is the primary use case for this deployment scenario?**
A: Demonstrating multi-network pod attachment with Multus CNI and LoxiLB load balancing in K3s. Key features include MACVLAN secondary networks, SCTP multi-homing, and multi-network endpoint selection.

**Q: Can this be deployed in production?**
A: This is a **test/demo scenario** using Vagrant and VirtualBox. For production, adapt the configuration for bare-metal or cloud VMs, implement high availability, and apply security hardening (see Part 6).

**Q: Why K3s instead of full Kubernetes?**
A: K3s provides a lightweight, single-binary Kubernetes distribution ideal for testing and edge deployments. The concepts demonstrated here apply equally to full Kubernetes.

**Q: What are the hardware requirements?**
A: Minimum 8 CPU cores and 12GB RAM on the host machine. For production-scale testing, use bare-metal servers with 32+ cores and 64GB+ RAM.

**Q: Does this work on Windows or macOS?**
A: Yes, via Vagrant with VirtualBox. However, performance is best on Linux hosts. Promiscuous mode support varies by hypervisor.

### 8.2 Networking Questions

**Q: Why is promiscuous mode required?**
A: MACVLAN bridge mode requires the parent interface to accept all packets, not just those for its MAC address, so virtual interfaces can receive traffic.

**Q: Can I use multiple MACVLAN networks?**
A: Yes, deploy additional NetworkAttachmentDefinitions on different parent interfaces or VLANs (see Part 6, Section 1).

**Q: What is the difference between one-arm and fullnat modes?**
A: **One-arm** preserves client source IPs but requires load balancer and backends on the same network. **Fullnat** translates both source and destination IPs, required for SCTP multi-homing.

**Q: How does SCTP multi-homing work?**
A: SCTP can use multiple IP addresses in a single association. LoxiLB advertises 3 VIPs (from defaultPool, pool2, pool3) as peer addresses, providing path redundancy.

**Q: Can I use DHCP instead of static IPAM?**
A: Yes, configure NetworkAttachmentDefinition with DHCP IPAM and run DHCP daemon (see Part 6, Section 2.2).

**Q: Does Flannel conflict with MACVLAN?**
A: No, Flannel (overlay) and MACVLAN (underlay) operate on different network layers. Flannel is the default CNI (eth0), MACVLAN is secondary (net1).

### 8.3 LoxiLB Questions

**Q: Why is the LoxiLB API exposed on eth2 (4.0.6.149) instead of eth1?**
A: eth2 is on the same network as the MACVLAN gateway, allowing kube-loxilb to communicate with LoxiLB and enabling LoxiLB to reach pod endpoints directly.

**Q: Can I deploy multiple LoxiLB instances?**
A: Yes, for high availability, deploy multiple LoxiLB instances with BGP for VIP advertisement (see Part 6, Section 3).

**Q: How are VIPs allocated?**
A: Kube-loxilb allocates VIPs from configured pools (defaultPool, pool2, pool3). Primary VIP comes from defaultPool, secondary VIPs from other pools for SCTP multi-homing.

**Q: Can I manually allocate a specific VIP?**
A: Use the `loadBalancerIP` field (deprecated in K8s 1.24+) or configure a dedicated pool with a single IP.

**Q: How do I monitor LoxiLB performance?**
A: LoxiLB exposes Prometheus metrics at `/metrics` endpoint. Deploy Prometheus and create dashboards (see Part 6, Section 6.2).

### 8.4 Multus Questions

**Q: Can a pod have more than 2 network interfaces?**
A: Yes, attach multiple networks via annotations: `k8s.v1.cni.cncf.io/networks: "macvlan1, macvlan2, macvlan3"`.

**Q: How do I assign a static IP to a pod?**
A: Use static IPAM and specify IP in pod annotation (see Part 7, Section 2.1).

**Q: Can NetworkAttachmentDefinitions be namespaced?**
A: Yes, NADs are namespace-scoped. For cluster-wide networks, create NAD in each namespace or use a shared namespace with appropriate RBAC.

**Q: Does Multus support SR-IOV?**
A: Yes, Multus works with SR-IOV CNI for high-performance networking (see Part 6, Section 7.1).

**Q: Why is the MACVLAN plugin missing in K3s?**
A: K3s does not include all CNI plugins by default. Compile MACVLAN from source (done automatically in `master.sh`).

### 8.5 Troubleshooting Questions

**Q: Service stuck in Pending state, what to check?**
A: 1) Kube-loxilb pod running? 2) LoxiLB API accessible? 3) IP pool not exhausted? 4) Check kube-loxilb logs for errors (see Part 5, Section 2.1).

**Q: Pod stuck in ContainerCreating, what to check?**
A: 1) Multus DaemonSet running? 2) MACVLAN plugin installed? 3) Promiscuous mode enabled? 4) IPAM range not exhausted? (see Part 5, Section 3.1).

**Q: VIP not reachable, what to check?**
A: 1) Pod endpoints registered? 2) LoxiLB route to VIP? 3) eBPF programs loaded? 4) Firewall rules blocking traffic? (see Part 5, Section 2.2).

**Q: SCTP multi-homing showing only 1 VIP, what to check?**
A: 1) `loxilb.io/poolSelectSecondary` annotation present? 2) pool2 and pool3 configured in kube-loxilb? 3) lbmode set to "fullnat"? (see Part 5, Section 5.1).

**Q: High latency on services, what to check?**
A: 1) CPU exhaustion on LoxiLB? 2) Connection tracking table full? 3) Pod resource limits? 4) Network congestion? (see Part 5, Section 6.1).

### 8.6 Advanced Configuration Questions

**Q: How do I configure session persistence?**
A: Use `loxilb.io/sessionAffinity` annotation with values: `client-ip` (IP-based), `cookie` (HTTP cookie), or `none` (default).

**Q: Can I use LoxiLB with other CNIs like Calico or Cilium?**
A: Yes, LoxiLB is CNI-agnostic. Use Multus to combine any primary CNI with MACVLAN secondary networks.

**Q: How do I secure the LoxiLB API?**
A: Enable TLS by providing certificate and key (see Part 6, Section 5.3). Update kube-loxilb to use HTTPS.

**Q: Can I integrate with Prometheus for monitoring?**
A: Yes, LoxiLB exposes Prometheus metrics. Create ServiceMonitor for automatic scraping (see Part 6, Section 6.2).

**Q: How do I perform rolling upgrades?**
A: For K3s: upgrade control plane → upgrade workers. For LoxiLB: deploy secondary instance → switch traffic → upgrade primary (see Part 6, Section 6.4).

---

## Documentation Series Complete

This concludes the 7-part documentation series for K3s with Flannel and Multus CNI deployment with LoxiLB load balancing.

**Series Summary:**
- **Part 1**: Overview and introduction to the scenario
- **Part 2**: Network topology and architecture deep-dive
- **Part 3**: Step-by-step configuration procedures
- **Part 4**: Comprehensive validation and testing
- **Part 5**: Troubleshooting guide for common issues
- **Part 6**: Advanced configuration and production guidelines
- **Part 7**: Reference materials and appendix (current)

**Total Documentation:** ~175KB across 7 parts, providing complete coverage from basic deployment to production-ready configuration.

**Feedback and Contributions:**
For issues, suggestions, or contributions, please visit:
https://github.com/loxilb-io/loxilb-enterprise/tree/main/cicd/k3s-flannel-multus

---

**WeKnora Metadata**:
```yaml
knowledge_base:
  category: "getting-started"
  complexity: "medium"
  deployment_mode: "external-loxilb"
  k8s_distribution: "K3s"
  protocols: "TCP, SCTP"
  cni: "Flannel, Multus, MACVLAN"
  kb_type: "User/Operator KB (Document)"
  retrieval_threshold: 0.7
  chunk_size: 800

scenario:
  name: "k3s-flannel-multus"
  github_url: "https://github.com/loxilb-io/loxilb-enterprise/tree/main/cicd/k3s-flannel-multus"

tags:
  - "k3s"
  - "multus-cni"
  - "macvlan"
  - "sctp-multihoming"
  - "external-loxilb"
  - "multi-network"
  - "nfv"
  - "5g"

search_keywords:
  - "multus cni kubernetes"
  - "kubernetes multiple networks"
  - "sctp multi-homing kubernetes"
  - "loxilb multus"
  - "macvlan kubernetes"
  - "nfv kubernetes networking"
  - "k3s secondary networks"
```

---

**Document Version**: 1.0
**Part**: 1 of 7
**Last Updated**: 2025-01-07
**Author**: LoxiLB CICD Knowledge Generation Expert
