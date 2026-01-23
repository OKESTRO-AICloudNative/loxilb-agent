# K3s Cluster with LoxiLB Load Balancer - Dual-Stack IPv4/IPv6 Configuration Guide

**Complexity Level**: Medium
**Deployment Mode**: External LoxiLB with K3s Cluster
**Network Stack**: Dual-Stack (IPv4 + IPv6)
**CNI**: Flannel
**Key Features**: IPv6 Load Balancing, Dual-Stack Networking, One-Arm Mode, Proxy NDP

---

## Executive Summary

This comprehensive guide provides detailed configuration procedures for deploying a Kubernetes K3s cluster with external LoxiLB load balancer in a dual-stack IPv4/IPv6 environment. The implementation demonstrates LoxiLB's capability to handle both IPv4 and IPv6 traffic simultaneously, utilizing Flannel CNI for container networking and implementing one-arm load balancing mode to preserve client source IP addresses.

The architecture showcases enterprise-grade dual-stack networking patterns suitable for modern cloud-native applications requiring IPv6 support while maintaining IPv4 compatibility. This configuration is particularly relevant for:

- **Telecommunications Infrastructure**: 5G networks and telco applications requiring IPv6 support
- **Modern Cloud Deployments**: Organizations transitioning to IPv6 or operating dual-stack environments
- **Global Service Delivery**: Applications serving regions with varying IPv4/IPv6 adoption rates
- **Future-Proof Architecture**: Preparing infrastructure for IPv6-first networking

### Key Deployment Characteristics

| Characteristic | Value | Description |
|---|---|---|
| **Kubernetes Distribution** | K3s v1.25.16+k3s4 | Lightweight Kubernetes optimized for edge and IoT |
| **CNI Plugin** | Flannel with IPv6 Masquerade | Dual-stack overlay networking |
| **Load Balancer** | LoxiLB Enterprise (External) | eBPF-based L4 load balancer |
| **Load Balancing Mode** | One-Arm (onearm) | Preserves client source IP |
| **IPAM Strategy** | IPv6 IPAM with Static Pool | IPv6 address allocation for services |
| **Network Stack** | Dual-Stack (IPv4 + IPv6) | Simultaneous IPv4/IPv6 support |
| **Orchestration** | Vagrant Multi-VM | Automated infrastructure provisioning |
| **IPv6 Features** | Proxy NDP, Route Advertisement | IPv6 neighbor discovery and routing |

### Architecture Highlights

- **Dual-Stack Pod and Service Networks**: K3s configured with both IPv4 and IPv6 CIDRs for pods (2001:cafe:42::/56, 192.169.0.0/16) and services (2001:cafe:43::/112, 172.16.0.0/24)
- **IPv6-First Load Balancing**: Services exposed via IPv6 VIPs (3ffe:cafe::1) with full IPv6 routing support
- **Client IP Preservation**: One-arm mode maintains original client IPv6 addresses for logging and security
- **Simplified Validation**: Dedicated host VM for streamlined testing and verification
- **Production-Ready**: Enterprise LoxiLB image with full IPv6 protocol support

---

## 1. Introduction

### 1.1 Purpose and Scope

This document provides comprehensive configuration guidance for implementing a dual-stack IPv4/IPv6 Kubernetes environment using K3s and external LoxiLB load balancer. The guide covers:

- Multi-VM infrastructure provisioning with Vagrant
- Dual-stack K3s cluster installation and configuration
- External LoxiLB load balancer deployment with IPv6 support
- Service exposure via IPv6 VIPs with one-arm load balancing
- Validation procedures for dual-stack connectivity
- Troubleshooting techniques for IPv6 networking issues

### 1.2 Target Audience

This guide is intended for:

- **Network Engineers**: Designing dual-stack load balancing architectures
- **Kubernetes Administrators**: Managing K3s clusters with IPv6 support
- **DevOps Engineers**: Deploying cloud-native applications in dual-stack environments
- **System Architects**: Evaluating LoxiLB for IPv6 load balancing use cases
- **Telecommunications Engineers**: Implementing 5G infrastructure with IPv6 requirements

### 1.3 Dual-Stack Networking Overview

**Dual-stack networking** enables simultaneous operation of IPv4 and IPv6 protocols on the same network infrastructure. This approach provides:

- **Backward Compatibility**: Existing IPv4 applications continue to function
- **IPv6 Transition Path**: Gradual migration to IPv6 without service disruption
- **Protocol Flexibility**: Applications can choose optimal protocol based on connectivity
- **Global Reach**: Support for IPv6-only clients and IPv4-only legacy systems

**Kubernetes Dual-Stack Support** (Beta in K8s 1.21+, GA in 1.23+):
- Pods receive both IPv4 and IPv6 addresses
- Services can be exposed via either protocol or both
- DNS returns both A (IPv4) and AAAA (IPv6) records
- CNI plugins manage dual-stack pod networking

**LoxiLB IPv6 Capabilities**:
- Full IPv6 protocol support in eBPF data plane
- IPv6 IPAM for service VIP allocation
- Proxy NDP for IPv6 neighbor discovery
- One-arm mode preserving IPv6 source addresses
- Dual-stack health checks and monitoring

### 1.4 Prerequisites

Before proceeding with this deployment, ensure the following prerequisites are met:

**Software Requirements**:
- Vagrant 2.2.0 or later with VirtualBox provider
- Host system with IPv6 networking enabled
- Minimum 14 GB available RAM (host: 4GB, loxilb: 6GB, master: 4GB)
- Ubuntu 22.04 base box (bento/ubuntu-22.04)
- Git for repository access

**Knowledge Requirements**:
- Familiarity with Kubernetes concepts and kubectl
- Understanding of IPv6 addressing and routing
- Basic knowledge of Vagrant and VirtualBox
- Linux networking fundamentals
- Container networking concepts

**Network Requirements**:
- Private network connectivity between VMs
- No conflicting IPv6 address allocations
- IPv6 forwarding enabled on host system

---

## 2. Network Topology and Architecture

### 2.1 Physical and Logical Topology

The dual-stack K3s with external LoxiLB deployment consists of three primary virtual machines interconnected via private networks:

```
┌─────────────────────────────────────────────────────────────────────────────┐
│                           Dual-Stack K3s Environment                         │
│                                                                              │
│  ┌─────────────────┐         ┌──────────────────┐       ┌────────────────┐ │
│  │   Host VM       │         │   LoxiLB VM      │       │  Master VM     │ │
│  │  (Test Client)  │         │  (Load Balancer) │       │ (K3s Control)  │ │
│  ├─────────────────┤         ├──────────────────┤       ├────────────────┤ │
│  │ Ubuntu 22.04    │         │ Ubuntu 22.04     │       │ Ubuntu 22.04   │ │
│  │ 4GB RAM, 2 CPU  │         │ 6GB RAM, 4 CPU   │       │ 4GB RAM, 2 CPU │ │
│  │                 │         │                  │       │                │ │
│  │ eth2 (ext net)  │         │ eth1 (mgmt net)  │       │ eth1 (mgmt)    │ │
│  │ 3ffe:cafe::8/64 │◄────────┤ 2001:cafe:43::2  │◄──────┤ 2001:cafe:43::4│ │
│  │ (Proxy NDP)     │         │ 192.168.80.9     │       │ 192.168.80.10  │ │
│  │                 │         │                  │       │                │ │
│  │                 │         │ eth2 (ext net)   │       │ K3s Components:│ │
│  │                 │◄────────┤ 3ffe:cafe::9/64  │       │ - API Server   │ │
│  │                 │         │                  │       │ - Controller   │ │
│  │ Docker Engine   │         │ LoxiLB Container │       │ - Scheduler    │ │
│  │ (for testing)   │         │ (eBPF dataplane) │       │ - Flannel CNI  │ │
│  └─────────────────┘         └──────────────────┘       └────────────────┘ │
│         ▲                             │                         │           │
│         │                             ▼                         ▼           │
│         │                    ┌──────────────────────────────────────┐      │
│         │                    │    Service VIPs (IPv6)               │      │
│         └────────────────────┤    3ffe:cafe::1 → nginx-lb1-ipv6    │      │
│                              │    (One-Arm Mode, ExternalTrafficP..)│      │
│                              └──────────────────────────────────────┘      │
│                                                                              │
│  Network Segments:                                                           │
│  ┌────────────────────────────────────────────────────────────────────┐    │
│  │ Management Network (eth1):                                         │    │
│  │  - IPv6: 2001:cafe:43::/112                                        │    │
│  │  - IPv4: 192.168.80.0/24                                           │    │
│  │  - Purpose: K3s API, kube-loxilb communication, VM management      │    │
│  └────────────────────────────────────────────────────────────────────┘    │
│                                                                              │
│  ┌────────────────────────────────────────────────────────────────────┐    │
│  │ External Network (eth2):                                           │    │
│  │  - IPv6: 3ffe:cafe::/64                                            │    │
│  │  - Purpose: Service VIPs, client traffic, Proxy NDP               │    │
│  │  - LoxiLB: 3ffe:cafe::9 (LB endpoint)                             │    │
│  │  - Host: 3ffe:cafe::8 (test client)                               │    │
│  └────────────────────────────────────────────────────────────────────┘    │
│                                                                              │
│  ┌────────────────────────────────────────────────────────────────────┐    │
│  │ K3s Cluster Networks (Dual-Stack):                                 │    │
│  │  - Pod CIDR: 2001:cafe:42::/56 (IPv6), 192.169.0.0/16 (IPv4)     │    │
│  │  - Service CIDR: 2001:cafe:43::/112 (IPv6), 172.16.0.0/24 (IPv4) │    │
│  │  - CNI: Flannel with IPv6 masquerading enabled                    │    │
│  └────────────────────────────────────────────────────────────────────┘    │
└─────────────────────────────────────────────────────────────────────────────┘

Traffic Flow (IPv6 Service):
1. Client (host VM) sends request to VIP 3ffe:cafe::1:55002
2. Proxy NDP resolves VIP to LoxiLB MAC address (3ffe:cafe::9)
3. LoxiLB receives packet, performs L4 load balancing in eBPF
4. One-arm mode preserves client source IP (3ffe:cafe::8)
5. Backend pod (nginx) receives request with original client IP
6. Response flows: Pod → LoxiLB → Client (via same path)
```

### 2.2 Component Descriptions

#### 2.2.1 Host VM (Test Client)

**Role**: Dedicated testing and validation platform for dual-stack services

**Network Configuration**:
- **eth2 (External Network)**: 3ffe:cafe::8/64
  - Primary interface for service connectivity testing
  - Proxy NDP enabled for VIP resolution
  - Route to service VIPs via LoxiLB

**Software Stack**:
- Ubuntu 22.04 LTS
- Docker Engine (for containerized testing if needed)
- IPv6 networking fully enabled
- curl and standard testing utilities

**Key Characteristics**:
- Simplified topology compared to previous scenarios (no complex Docker networking)
- Dedicated purpose reduces testing complexity
- Proxy NDP configuration enables direct VIP connectivity
- No K3s components running on this VM

#### 2.2.2 LoxiLB VM (Load Balancer)

**Role**: External eBPF-based L4 load balancer with dual-stack support

**Network Configuration**:
- **eth1 (Management Network)**:
  - IPv6: 2001:cafe:43::2/112
  - IPv4: 192.168.80.9/24
  - Purpose: kube-loxilb API communication, K3s API access
- **eth2 (External Network)**: 3ffe:cafe::9/64
  - Service VIP traffic ingress/egress
  - Proxy NDP responder for service VIPs

**Software Stack**:
- Ubuntu 22.04 LTS
- Docker Engine
- LoxiLB Enterprise container:
  - eBPF dataplane for high-performance packet processing
  - Full IPv6 protocol support
  - One-arm mode implementation
  - REST API on port 11111

**Load Balancing Configuration**:
- **Mode**: One-Arm (preserves client source IP)
- **IPAM**: IPv6 pool management
- **VIP Advertisement**: Proxy NDP for IPv6 neighbor discovery
- **Health Checks**: L4 health monitoring of backend pods

**Resource Allocation**:
- 6 GB RAM (highest in topology for eBPF map storage)
- 4 vCPUs (for parallel packet processing)

#### 2.2.3 Master VM (K3s Control Plane)

**Role**: Kubernetes control plane and single-node cluster

**Network Configuration**:
- **eth1 (Management Network)**:
  - IPv6: 2001:cafe:43::4/112
  - IPv4: 192.168.80.10/24
  - Default IPv6 route via LoxiLB (2001:cafe:43::2)

**K3s Configuration**:
- **Version**: v1.25.16+k3s4
- **Disabled Components**:
  - Traefik ingress (not needed)
  - ServiceLB (replaced by LoxiLB)
  - Cloud controller (external environment)
- **Cluster CIDRs**:
  - Pod CIDR: 2001:cafe:42::/56 (IPv6), 192.169.0.0/16 (IPv4)
  - Service CIDR: 2001:cafe:43::/112 (IPv6), 172.16.0.0/24 (IPv4)
- **Flannel CNI**:
  - IPv6 masquerading enabled
  - Dual-stack pod networking
- **Node IPs**:
  - Primary: 2001:cafe:43::4 (IPv6)
  - Secondary: 192.168.80.10 (IPv4)

**Deployed Components**:
- kube-loxilb operator (for LoxiLB integration)
- nginx-test-ipv6 pod (validation workload)

**Resource Allocation**:
- 4 GB RAM
- 2 vCPUs

**Note on Worker Nodes**: This deployment runs as a single-node cluster. While worker.sh script exists in the scenario directory for potential multi-node expansion, the default Vagrantfile does not provision worker VMs. The architecture demonstrates that LoxiLB dual-stack functionality operates effectively even in minimal single-node deployments.

### 2.3 IP Addressing Scheme

#### Management Network (eth1)

| Component | IPv6 Address | IPv4 Address | Subnet | Purpose |
|---|---|---|---|---|
| LoxiLB | 2001:cafe:43::2 | 192.168.80.9 | /112, /24 | kube-loxilb API endpoint |
| Master | 2001:cafe:43::4 | 192.168.80.10 | /112, /24 | K3s API server |

**Network Characteristics**:
- Dual-stack management plane
- Small IPv6 subnet (/112 = 65,536 addresses)
- IPv4 class C private network
- K3s API listens on 2001:cafe:43::4:6443

#### External Network (eth2)

| Component | IPv6 Address | Subnet | Purpose |
|---|---|---|---|
| LoxiLB | 3ffe:cafe::9 | /64 | Service traffic endpoint |
| Host | 3ffe:cafe::8 | /64 | Test client |
| Service VIPs | 3ffe:cafe::1 (example) | /64 | Load balanced services |

**Network Characteristics**:
- IPv6-only external network (no IPv4 on eth2)
- Large address space (/64 = 18 quintillion addresses)
- Uses 3ffe::/16 (6bone documentation prefix, deprecated but used for testing)
- Proxy NDP enables VIP reachability

#### K3s Cluster Networks

| Network Type | IPv6 CIDR | IPv4 CIDR | Scope |
|---|---|---|---|
| Pod Network | 2001:cafe:42::/56 | 192.169.0.0/16 | Pods across cluster |
| Service Network | 2001:cafe:43::/112 | 172.16.0.0/24 | ClusterIP services |

**Pod Network**:
- IPv6: /56 subnet allows 256 /64 networks (one per node in large clusters)
- IPv4: Class B private network (65,536 addresses)
- Managed by Flannel CNI with VXLAN encapsulation

**Service Network**:
- IPv6: /112 subnet allows 65,536 service IPs
- IPv4: Class C network (254 usable IPs)
- Allocated by kube-apiserver IPAM

**Important Note**: The Service CIDR (2001:cafe:43::/112) overlaps with the management network (2001:cafe:43::2, 2001:cafe:43::4). This is intentional in K3s dual-stack configurations where services are typically accessed via ClusterIP (internal) or LoadBalancer VIPs (external network). External LoadBalancer services receive VIPs from the external network pool (3ffe:cafe::/64), not the service CIDR.

### 2.4 Traffic Flow Analysis

#### IPv6 Service Request Flow (One-Arm Mode)

```
┌─────────┐                                           ┌─────────────┐
│  Host   │                                           │   Master    │
│  VM     │                                           │   (K3s)     │
│         │                                           │             │
│ Source: │     ┌─────────────────────────────┐      │ ┌─────────┐ │
│ 3ffe:   │────▶│       LoxiLB VM             │      │ │ nginx   │ │
│ cafe::8 │     │  (eBPF Load Balancer)       │      │ │  pod    │ │
│         │     │                             │      │ │         │ │
│ Dest:   │     │ 1. Receive on VIP           │      │ │ Listens │ │
│ 3ffe:   │     │    3ffe:cafe::1:55002       │      │ │ :80     │ │
│ cafe::1 │     │    (Proxy NDP resolution)   │      │ │         │ │
│ :55002  │     │                             │      │ │ Sees:   │ │
│         │     │ 2. eBPF Load Balancing:     │      │ │ Source: │ │
│         │     │    - Hash client IP+port    │─────▶│ │ 3ffe:   │ │
│         │     │    - Select backend pod     │      │ │ cafe::8 │ │
│         │     │    - DNAT to pod IP:80      │      │ │         │ │
│         │     │                             │      │ │ Dest:   │ │
│         │     │ 3. One-Arm Mode:            │      │ │ <podIP> │ │
│         │     │    - Preserve client src IP │      │ │ :80     │ │
│         │     │    - Forward to pod         │      │ │         │ │
│         │     │                             │      │ └─────────┘ │
│         │     │ 4. Response Path:           │◀─────┤             │
│         │◀────┤    - Pod sends to LoxiLB   │      │ (Response   │
│         │     │    - SNAT back to VIP       │      │  routed to  │
│         │     │    - Return to client       │      │  LoxiLB)    │
│         │     │                             │      │             │
└─────────┘     └─────────────────────────────┘      └─────────────┘

Packet Details at Each Hop:

1. Client → LoxiLB (Initial Request):
   - Src IP: 3ffe:cafe::8, Src Port: <ephemeral>
   - Dst IP: 3ffe:cafe::1, Dst Port: 55002
   - Ethernet: Client MAC → LoxiLB MAC (via Proxy NDP)

2. LoxiLB → Pod (After DNAT):
   - Src IP: 3ffe:cafe::8 (preserved!), Src Port: <ephemeral>
   - Dst IP: 2001:cafe:42::<pod_suffix>, Dst Port: 80
   - Routing: Via Flannel overlay to master node

3. Pod → LoxiLB (Response):
   - Src IP: 2001:cafe:42::<pod_suffix>, Src Port: 80
   - Dst IP: 3ffe:cafe::8, Dst Port: <ephemeral>
   - Routing: Default route via LoxiLB (2001:cafe:43::2)

4. LoxiLB → Client (After SNAT):
   - Src IP: 3ffe:cafe::1, Src Port: 55002
   - Dst IP: 3ffe:cafe::8, Dst Port: <ephemeral>
   - eBPF conntrack maintains session state
```

**Key Observations**:
- **Client IP Preservation**: Pod sees original client IPv6 address (3ffe:cafe::8)
- **Stateful Processing**: LoxiLB maintains connection tracking in eBPF maps
- **Proxy NDP Role**: Enables VIP reachability without routing protocols
- **Return Path Optimization**: Pods route responses through LoxiLB by default gateway
- **No Source NAT on Ingress**: One-arm mode avoids SNAT, preserving client identity

#### Proxy NDP Mechanism

**Neighbor Discovery Protocol (NDP)** is IPv6's equivalent of ARP in IPv4. Proxy NDP allows LoxiLB to respond to neighbor solicitations for service VIPs:

```
Host VM (3ffe:cafe::8) wants to reach VIP 3ffe:cafe::1:

1. Host sends Neighbor Solicitation (NS):
   - "Who has 3ffe:cafe::1?"
   - Multicast to ff02::1:ff00:1 (solicited-node multicast)

2. LoxiLB (with Proxy NDP) responds with Neighbor Advertisement (NA):
   - "3ffe:cafe::1 is at <LoxiLB_MAC_address>"
   - Target: 3ffe:cafe::1
   - Link-layer address: LoxiLB eth2 MAC

3. Host updates neighbor cache:
   - 3ffe:cafe::1 → LoxiLB MAC
   - Subsequent packets sent directly to LoxiLB

4. LoxiLB receives packets destined to VIP:
   - eBPF program processes L4 load balancing
   - Packets forwarded to backend pods
```

**Configuration**:
```bash
# On host VM (host.sh)
sysctl net.ipv6.conf.all.proxy_ndp=1
sysctl net.ipv6.conf.default.proxy_ndp=1
sysctl net.ipv6.conf.eth2.proxy_ndp=1
```

**Why Proxy NDP is Critical**:
- VIPs (3ffe:cafe::1) are not assigned to any physical interface
- Without Proxy NDP, hosts cannot resolve VIP MAC addresses
- LoxiLB acts as proxy, claiming ownership of VIP addresses
- Alternative approaches (routing protocols) are more complex for this simple topology

### 2.5 Key Architectural Differences from Other Scenarios

| Aspect | k3s-flannel-cluster (IPv4) | k3s-flannel-cluster-dual-stack (This Guide) |
|---|---|---|
| **Network Stack** | IPv4 only | Dual-stack (IPv4 + IPv6) |
| **Service VIPs** | 123.123.123.x (IPv4) | 3ffe:cafe::1 (IPv6) |
| **VIP Resolution** | Routing via BGP or static | Proxy NDP |
| **Test Client** | External router (r1) | Dedicated host VM |
| **Management Network** | IPv4 only (192.168.80.x) | Dual-stack (2001:cafe:43::x + 192.168.80.x) |
| **Pod CIDR** | 10.42.0.0/16 | 2001:cafe:42::/56 + 192.169.0.0/16 |
| **Service CIDR** | 10.43.0.0/16 | 2001:cafe:43::/112 + 172.16.0.0/24 |
| **K3s Options** | Standard | --cluster-cidr (dual), --service-cidr (dual), --flannel-ipv6-masq |
| **kube-loxilb Args** | IPv4 IPAM | IPv4 IPAM (IPv6 via service annotations) |
| **Complexity** | Multi-protocol (TCP/UDP/SCTP) | Focused on IPv6 demonstration |

**Why These Differences Matter**:
- **Dual-stack** requires careful CIDR planning to avoid conflicts
- **Proxy NDP** is simpler than BGP for small deployments but doesn't scale
- **Dedicated host VM** reduces topology complexity for focused IPv6 testing
- **IPv6 IPAM annotation** (`loxilb.io/ipam: "ipv6"`) required per-service

---

## 3. Configuration Procedures

### 3.1 Infrastructure Provisioning

#### 3.1.1 Environment Preparation

**Step 1: Verify Host System IPv6 Support**

```bash
# Check IPv6 kernel module
lsmod | grep ipv6

# Expected output:
# ipv6                  XYZ  YY

# Verify IPv6 forwarding capability
sysctl net.ipv6.conf.all.forwarding

# If disabled, enable temporarily (required for VM routing)
sudo sysctl -w net.ipv6.conf.all.forwarding=1
```

**Step 2: Clone LoxiLB Repository**

```bash
# Clone repository
git clone https://github.com/loxilb-io/loxilb-enterprise.git
cd loxilb-enterprise/cicd/k3s-flannel-cluster-dual-stack

# Verify scenario files
ls -la

# Expected files:
# config.sh, validation.sh, Vagrantfile
# host.sh, loxilb.sh, master.sh, worker.sh
# nginx6.yml, kube-loxilb.yml, host_validation.sh, wait_ready.sh
```

**Step 3: Vagrant Environment Check**

```bash
# Verify Vagrant installation
vagrant version

# Minimum version: 2.2.0
# Recommended: 2.3.0+

# Check VirtualBox provider
VBoxManage --version

# Verify sufficient resources
# Required: 14 GB RAM (host: 4GB, loxilb: 6GB, master: 4GB)
free -h

# Check disk space (minimum 20 GB free)
df -h
```

#### 3.1.2 Vagrant Multi-VM Deployment

**Step 1: Review Vagrantfile Configuration**

The Vagrantfile defines three VMs with specific resource allocations and provisioning scripts:

```ruby
# Key VM definitions
Vagrant.configure("2") do |config|
  config.vm.box = "bento/ubuntu-22.04"  # Ubuntu 22.04 LTS base

  # Host VM - Test client
  config.vm.define "host" do |host|
    host.vm.hostname = 'host'
    host.vm.network :private_network, ip: "192.168.80.8", :netmask => "255.255.255.0"
    host.vm.network :private_network, ip: "10.10.10.8", :netmask => "255.255.255.0"
    host.vm.provision :shell, :path => "host.sh"
    host.vm.provider :virtualbox do |vbox|
      vbox.customize ["modifyvm", :id, "--memory", 4096]
      vbox.customize ["modifyvm", :id, "--cpus", 2]
    end
  end

  # LoxiLB VM - Load balancer
  config.vm.define "loxilb" do |loxilb|
    loxilb.vm.hostname = 'loxilb'
    loxilb.vm.network :private_network, ip: "192.168.80.9", :netmask => "255.255.255.0"
    loxilb.vm.network :private_network, ip: "10.10.10.9", :netmask => "255.255.255.0"
    loxilb.vm.provision :shell, :path => "loxilb.sh"
    loxilb.vm.provider :virtualbox do |vbox|
      vbox.customize ["modifyvm", :id, "--memory", 6144]
      vbox.customize ["modifyvm", :id, "--cpus", 4]
    end
  end

  # Master VM - K3s control plane
  config.vm.define "master" do |master|
    master.vm.hostname = 'master'
    master.vm.network :private_network, ip: "192.168.80.10", :netmask => "255.255.255.0"
    master.vm.network :private_network, ip: "10.10.10.10", :netmask => "255.255.255.0"
    master.vm.provision :shell, :path => "master.sh"
    master.vm.provider :virtualbox do |vbox|
      vbox.customize ["modifyvm", :id, "--memory", 4096]
      vbox.customize ["modifyvm", :id, "--cpus", 2]
    end
  end
end
```

**Network Interface Mapping**:
- **eth0**: NAT interface (automatic, Vagrant management)
- **eth1**: 192.168.80.0/24 (management network, dual-stack with IPv6)
- **eth2**: 10.10.10.0/24 (external network, will be configured with IPv6)

**Step 2: Launch Vagrant Environment**

```bash
# Option A: Using config.sh launcher (recommended)
./config.sh

# This script performs:
# 1. vagrant destroy -f (clean previous deployments)
# 2. vagrant up (provision all VMs)

# Option B: Manual Vagrant commands
vagrant destroy -f    # Clean previous deployments
vagrant up            # Start all VMs in order
```

**Provisioning Timeline**:
```
Time | VM     | Activity
-----|--------|------------------------------------------------------
0:00 | host   | Ubuntu 22.04 base image download (if not cached)
0:30 | host   | Provisioning: IPv6 config, Proxy NDP, Docker install
2:00 | loxilb | Provisioning: IPv6 config, Docker, LoxiLB container
4:00 | master | Provisioning: IPv6 config, K3s install, kube-loxilb
6:00 | master | Application deployment: nginx6.yml
7:00 | All    | Validation readiness wait
```

**Expected Total Time**: 7-10 minutes (varies by network speed and host resources)

#### 3.1.3 VM Provisioning Details

**Host VM Provisioning (host.sh)**

```bash
#!/bin/bash

# Configure IPv6 on external network interface (eth2 → 10.10.10.x)
ip addr add 3ffe:cafe::8/64 dev eth2

# Enable Proxy NDP for service VIP resolution
sysctl net.ipv6.conf.all.proxy_ndp=1
sysctl net.ipv6.conf.default.proxy_ndp=1
sysctl net.ipv6.conf.eth2.proxy_ndp=1

# Install Docker (for potential containerized testing)
apt-get update
apt-get install -y software-properties-common
curl -fsSL https://download.docker.com/linux/ubuntu/gpg | sudo apt-key add -
add-apt-repository -y "deb [arch=amd64] https://download.docker.com/linux/ubuntu $(lsb_release -cs) stable"
apt-get update
apt-get install -y docker-ce
```

**Key Configuration Points**:
- IPv6 address 3ffe:cafe::8 configured on eth2 (external network)
- Proxy NDP enabled on all interfaces and eth2 specifically
- Docker installation for testing flexibility

**LoxiLB VM Provisioning (loxilb.sh)**

```bash
#!/bin/bash

# Extract LoxiLB IP from management interface (eth1)
export LOXILB_IP=$(ip a | grep global | grep -v '10.0.2.15' | grep -v '192.168.80' | awk '{print $2}' | cut -f1 -d '/')

# Configure management network IPv6 (eth1 → 192.168.80.x)
ip addr add 2001:cafe:43::2/112 dev eth1

# Configure external network IPv6 (eth2 → 10.10.10.x)
ip addr add 3ffe:cafe::9/64 dev eth2

# Install Docker
apt-get update
apt-get install -y software-properties-common
curl -fsSL https://download.docker.com/linux/ubuntu/gpg | sudo apt-key add -
add-apt-repository -y "deb [arch=amd64] https://download.docker.com/linux/ubuntu $(lsb_release -cs) stable"
apt-get update
apt-get install -y docker-ce

# Launch LoxiLB Enterprise container
docker run -u root --cap-add SYS_ADMIN --restart unless-stopped --privileged -dit \
  -v /dev/log:/dev/log \
  --net=host \
  --entrypoint /root/loxilb-io/loxilb/loxilb \
  --name loxilb \
  ghcr.io/netlox-dev/loxilb-enterprise:latest

# Save LoxiLB IP to shared Vagrant folder for kube-loxilb configuration
echo $LOXILB_IP > /vagrant/loxilb-ip
```

**Key Configuration Points**:
- Dual IPv6 addresses: 2001:cafe:43::2 (management), 3ffe:cafe::9 (external)
- LoxiLB runs in privileged mode with host networking
- `--cap-add SYS_ADMIN` required for eBPF program loading
- Entrypoint explicitly set to loxilb binary
- IP address shared via /vagrant for kube-loxilb configuration

**Master VM Provisioning (master.sh)**

```bash
#!/bin/bash

# Extract master IP from management interface
export MASTER_IP=$(ip a | grep global | grep -v '10.0.2.15' | grep '192.168.80' | awk '{print $2}' | cut -f1 -d '/')

# Configure management network IPv6
ip addr add 2001:cafe:43::4/112 dev eth1

# Set default IPv6 route via LoxiLB
ip -6 route add default via 2001:cafe:43::2

# Update /etc/hosts for IPv6 resolution
echo '2001:cafe:43::4 master master' | sudo tee -a /etc/hosts

# Install K3s with dual-stack configuration
curl -sfL https://get.k3s.io | \
  INSTALL_K3S_VERSION="v1.25.16+k3s4" \
  INSTALL_K3S_EXEC="server \
    --disable traefik \
    --disable servicelb \
    --disable-cloud-controller \
    --cluster-cidr=2001:cafe:42::/56,192.169.0.0/16 \
    --service-cidr=2001:cafe:43::/112,172.16.0.0/24 \
    --disable-network-policy \
    --node-ip=2001:cafe:43::4,192.168.80.10 \
    --node-external-ip=2001:cafe:43::4,192.168.80.10 \
    --flannel-ipv6-masq" \
  sh -

# Share K3s access credentials via Vagrant folder
echo $MASTER_IP > /vagrant/master-ip
sudo cp /var/lib/rancher/k3s/server/node-token /vagrant/node-token
sudo cp /etc/rancher/k3s/k3s.yaml /vagrant/k3s.yaml
sudo sed -i -e "s/127.0.0.1/${MASTER_IP}/g" /vagrant/k3s.yaml

# Deploy kube-loxilb operator
sudo kubectl apply -f /vagrant/kube-loxilb.yml

# Wait for kube-loxilb to be ready
sleep 60

# Deploy IPv6 nginx service
sudo kubectl apply -f /vagrant/nginx6.yml

# Wait for all pods to be ready
/vagrant/wait_ready.sh
```

**Critical K3s Dual-Stack Configuration**:
- `--cluster-cidr=2001:cafe:42::/56,192.169.0.0/16`: Dual-stack pod network
- `--service-cidr=2001:cafe:43::/112,172.16.0.0/24`: Dual-stack service network
- `--node-ip=2001:cafe:43::4,192.168.80.10`: Node advertises both IPv6 and IPv4
- `--flannel-ipv6-masq`: Enables IPv6 NAT for pod egress traffic
- `--disable servicelb`: Disables built-in Klipper load balancer (using LoxiLB)

**Why These Options Matter**:
- Without `--flannel-ipv6-masq`, pod IPv6 traffic would require routable addresses
- Dual CIDRs must be comma-separated, IPv6 first (K8s convention)
- Disabling servicelb prevents conflicts with LoxiLB

### 3.2 LoxiLB Configuration

#### 3.2.1 LoxiLB Container Verification

**Step 1: Verify Container Status**

```bash
# SSH into LoxiLB VM
vagrant ssh loxilb

# Check container status
docker ps

# Expected output:
# CONTAINER ID   IMAGE                                        STATUS         PORTS     NAMES
# <container_id> ghcr.io/netlox-dev/loxilb-enterprise:latest Up X minutes             loxilb
```

**Step 2: Verify LoxiLB Process**

```bash
# Check LoxiLB process inside container
docker exec loxilb ps aux | grep loxilb

# Expected output:
# root     1  0.X  X.X  <mem>  <mem>  ?  Ssl  <time>  0:XX  /root/loxilb-io/loxilb/loxilb

# Check eBPF programs loaded
docker exec loxilb bpftool prog list | grep loxilb

# Expected output (multiple eBPF programs):
# XX: xdp  name <prog_name>  tag <hash>  gpl
# YY: sched_cls  name <prog_name>  tag <hash>  gpl
```

**Step 3: Verify Network Configuration**

```bash
# Check IPv6 addresses
ip -6 addr show

# Expected output includes:
# eth1: 2001:cafe:43::2/112 (management)
# eth2: 3ffe:cafe::9/64 (external)

# Verify IPv6 routing
ip -6 route show

# Expected output:
# 2001:cafe:43::/112 dev eth1 proto kernel metric 256
# 3ffe:cafe::/64 dev eth2 proto kernel metric 256

# Test connectivity to K3s master
ping6 -c 3 2001:cafe:43::4

# Expected: successful ping responses
```

#### 3.2.2 LoxiLB API Access

**Step 1: Verify API Server**

```bash
# From LoxiLB VM
curl -X GET http://localhost:11111/netlox/v1/config/loadbalancer/all

# Expected output (initially empty):
# {
#   "lbAttr": []
# }

# From host system (via management IP)
curl -X GET http://192.168.80.9:11111/netlox/v1/config/loadbalancer/all
```

**Step 2: API Endpoint Reference**

| Endpoint | Method | Purpose |
|---|---|---|
| `/netlox/v1/config/loadbalancer/all` | GET | List all load balancer rules |
| `/netlox/v1/config/loadbalancer` | POST | Create load balancer rule |
| `/netlox/v1/config/endpoint/all` | GET | List all backend endpoints |
| `/netlox/v1/status/conntrack` | GET | View active connections |

**Note**: In this deployment, load balancer rules are created automatically by kube-loxilb operator when LoadBalancer services are deployed. Manual API calls are typically not required.

#### 3.2.3 Proxy NDP Configuration Verification

**Step 1: Verify Proxy NDP Kernel Settings**

```bash
# On host VM
vagrant ssh host

# Check Proxy NDP settings
sysctl net.ipv6.conf.all.proxy_ndp
sysctl net.ipv6.conf.eth2.proxy_ndp

# Expected output:
# net.ipv6.conf.all.proxy_ndp = 1
# net.ipv6.conf.eth2.proxy_ndp = 1
```

**Step 2: Test NDP Resolution**

```bash
# From host VM, attempt to resolve service VIP (after service deployment)
# This will be tested in validation section after nginx6.yml is deployed

# View neighbor cache
ip -6 neigh show dev eth2

# After service deployment, expected entry:
# 3ffe:cafe::1 lladdr <LoxiLB_MAC> REACHABLE
```

**How Proxy NDP Works in This Deployment**:
1. Host VM sends Neighbor Solicitation for VIP (3ffe:cafe::1)
2. LoxiLB kernel (with proxy_ndp=1) intercepts the solicitation
3. LoxiLB responds with its own MAC address
4. Host caches the VIP → LoxiLB MAC mapping
5. All traffic to VIP is sent to LoxiLB at L2 layer

### 3.3 Kubernetes Configuration

#### 3.3.1 K3s Cluster Verification

**Step 1: Access K3s Master**

```bash
# SSH into master VM
vagrant ssh master

# Verify K3s service status
sudo systemctl status k3s

# Expected output:
# ● k3s.service - Lightweight Kubernetes
#    Loaded: loaded (/etc/systemd/system/k3s.service; enabled)
#    Active: active (running) since <time>
```

**Step 2: Verify Cluster Health**

```bash
# Check node status
sudo kubectl get nodes -o wide

# Expected output:
# NAME     STATUS   ROLES                  AGE   VERSION         INTERNAL-IP             EXTERNAL-IP             OS-IMAGE
# master   Ready    control-plane,master   Xm    v1.25.16+k3s4   2001:cafe:43::4,192... 2001:cafe:43::4,192...  Ubuntu 22.04 LTS

# Check system pods
sudo kubectl get pods -A

# Expected output includes:
# NAMESPACE     NAME                              READY   STATUS
# kube-system   coredns-...                       1/1     Running
# kube-system   local-path-provisioner-...        1/1     Running
# kube-system   metrics-server-...                1/1     Running
# kube-system   kube-loxilb-...                   1/1     Running
```

**Step 3: Verify Dual-Stack Configuration**

```bash
# Check cluster CIDRs
sudo kubectl cluster-info dump | grep -i cidr

# Expected output:
# --cluster-cidr=2001:cafe:42::/56,192.169.0.0/16
# --service-cidr=2001:cafe:43::/112,172.16.0.0/24

# Check node IP families
sudo kubectl get nodes -o jsonpath='{.items[*].status.addresses}' | jq

# Expected output includes both IPv6 and IPv4 addresses:
# [
#   {"address": "2001:cafe:43::4", "type": "InternalIP"},
#   {"address": "192.168.80.10", "type": "InternalIP"},
#   ...
# ]
```

#### 3.3.2 kube-loxilb Deployment

**Step 1: Review kube-loxilb Configuration**

The kube-loxilb.yml manifest defines the operator that integrates K3s with LoxiLB:

```yaml
# Key components from kube-loxilb.yml

# Deployment specification
apiVersion: apps/v1
kind: Deployment
metadata:
  name: kube-loxilb
  namespace: kube-system
spec:
  replicas: 1
  template:
    spec:
      hostNetwork: true  # Access to host networking for K3s API
      serviceAccountName: kube-loxilb
      containers:
      - name: kube-loxilb
        image: ghcr.io/loxilb-io/kube-loxilb:latest
        command:
        - /bin/kube-loxilb
        args:
        - --loxiURL=http://192.168.80.9:11111  # LoxiLB API endpoint (IPv4 mgmt)
        - --cidrPools=defaultPool=123.123.123.1/24  # IPv4 VIP pool (not used for IPv6)
        - --setRoles=0.0.0.0  # Accept from all K3s nodes
        - --v=4  # Verbose logging
```

**Important Notes**:
- `--loxiURL` uses IPv4 management IP (192.168.80.9) for API communication
- `--cidrPools` defines IPv4 VIP pool, but IPv6 services use per-service annotations
- No `--setBGP` argument (not using BGP in this deployment)

**Step 2: Verify kube-loxilb Deployment**

```bash
# Check kube-loxilb pod status
sudo kubectl get pods -n kube-system -l app=loxilb

# Expected output:
# NAME                           READY   STATUS    RESTARTS   AGE
# kube-loxilb-<random_suffix>    1/1     Running   0          Xm

# View kube-loxilb logs
sudo kubectl logs -n kube-system -l app=loxilb --tail=50

# Expected log entries:
# I0101 12:00:00.000000       1 main.go:XXX] Starting kube-loxilb
# I0101 12:00:00.000000       1 main.go:XXX] loxiURL: http://192.168.80.9:11111
# I0101 12:00:00.000000       1 service_controller.go:XXX] Watching for service events
```

**Step 3: Test LoxiLB API Connectivity**

```bash
# From master VM, test connectivity to LoxiLB API
curl -X GET http://192.168.80.9:11111/netlox/v1/config/loadbalancer/all

# Expected output (initially empty if no services deployed yet):
# {"lbAttr": []}

# If connection fails, check:
# 1. LoxiLB container is running on loxilb VM
# 2. Network connectivity: ping 192.168.80.9
# 3. Firewall rules on loxilb VM
```

#### 3.3.3 IPv6 Service Deployment

**Step 1: Review nginx6.yml Manifest**

```yaml
# nginx6.yml - IPv6-enabled nginx service

apiVersion: v1
kind: Service
metadata:
  name: nginx-lb1-ipv6
  annotations:
    # Specify one-arm load balancing mode (preserves client IP)
    loxilb.io/lbmode: "onearm"

    # Specify IPv6 IPAM (critical for IPv6 VIP allocation)
    loxilb.io/ipam: "ipv6"
spec:
  # External traffic policy Local for source IP preservation
  externalTrafficPolicy: Local

  # Use LoxiLB as load balancer class
  loadBalancerClass: loxilb.io/loxilb

  selector:
    what: nginx-test-ipv6

  ports:
    - port: 55002        # External port on VIP
      targetPort: 80     # Container port

  type: LoadBalancer

  # IP family preference (IPv6 first)
  ipFamilies:
    - IPv6

---
apiVersion: v1
kind: Pod
metadata:
  name: nginx-test-ipv6
  labels:
    what: nginx-test-ipv6
spec:
  containers:
    - name: nginx-test-ipv6
      image: ghcr.io/loxilb-io/nginx:stable
      ports:
        - containerPort: 80
```

**Key Annotations**:
- `loxilb.io/lbmode: "onearm"`: Enables client IP preservation
- `loxilb.io/ipam: "ipv6"`: Instructs LoxiLB to allocate IPv6 VIP from external network
- `externalTrafficPolicy: Local`: Routes to local endpoints only (required for one-arm mode)

**Step 2: Verify Service Deployment**

```bash
# Check service status
sudo kubectl get svc nginx-lb1-ipv6

# Expected output:
# NAME              TYPE           CLUSTER-IP        EXTERNAL-IP     PORT(S)          AGE
# nginx-lb1-ipv6    LoadBalancer   <IPv6_ClusterIP>  3ffe:cafe::1    55002:XXXXX/TCP  Xm

# Important: EXTERNAL-IP should show an IPv6 address (3ffe:cafe::1)

# Check pod status
sudo kubectl get pod nginx-test-ipv6

# Expected output:
# NAME               READY   STATUS    RESTARTS   AGE
# nginx-test-ipv6    1/1     Running   0          Xm

# Get detailed pod information
sudo kubectl describe pod nginx-test-ipv6

# Verify pod has both IPv6 and IPv4 addresses:
# IP:           2001:cafe:42::<suffix>  (IPv6 from pod CIDR)
# IPs:
#   IP:         2001:cafe:42::<suffix>
#   IP:         192.169.<subnet>.<host>
```

**Step 3: Verify LoxiLB Rule Creation**

```bash
# From master VM, query LoxiLB API for load balancer rules
curl -X GET http://192.168.80.9:11111/netlox/v1/config/loadbalancer/all | jq

# Expected output (jq formatted):
# {
#   "lbAttr": [
#     {
#       "serviceArguments": {
#         "externalIP": "3ffe:cafe::1",
#         "port": 55002,
#         "protocol": "tcp",
#         "sel": 0,
#         "mode": "onearm"
#       },
#       "endpoints": [
#         {
#           "endpointIP": "2001:cafe:42::<suffix>",
#           "targetPort": 80,
#           "weight": 1
#         }
#       ]
#     }
#   ]
# }
```

**What This Confirms**:
- LoxiLB received service creation event from kube-loxilb
- IPv6 VIP (3ffe:cafe::1) assigned to service
- Backend endpoint (pod IPv6 address) registered
- One-arm mode configured correctly

#### 3.3.4 Retrieve Service VIP

**Step 1: Extract External IP**

```bash
# Method 1: kubectl get svc
sudo kubectl get svc nginx-lb1-ipv6 -o jsonpath='{.status.loadBalancer.ingress[0].ip}'

# Expected output:
# 3ffe:cafe::1

# Method 2: Save to validation file (as done by master.sh)
sudo kubectl get svc nginx-lb1-ipv6 -o jsonpath='{.status.loadBalancer.ingress[0].ip}' > /vagrant/extIP

# This file is used by host_validation.sh for automated testing
```

**Step 2: Verify VIP Accessibility**

```bash
# From master VM (via Flannel overlay)
curl -s http://[2001:cafe:42::<pod_ipv6>]:80

# Expected output:
# <!DOCTYPE html>
# <html>
# <head>
# <title>Welcome to nginx!</title>
# ...

# This confirms pod is reachable directly (testing pod network)
```

**Common Issues**:
- If EXTERNAL-IP shows `<pending>`: kube-loxilb may not be connecting to LoxiLB API
  - Check kube-loxilb logs: `kubectl logs -n kube-system -l app=loxilb`
  - Verify LoxiLB API accessibility: `curl http://192.168.80.9:11111/netlox/v1/config/loadbalancer/all`
- If EXTERNAL-IP shows IPv4 address: `loxilb.io/ipam: "ipv6"` annotation missing or incorrect

---

## 4. Validation and Testing

### 4.1 Connectivity Testing

#### 4.1.1 Basic IPv6 Connectivity

**Step 1: Verify Inter-VM IPv6 Connectivity**

```bash
# From host VM
vagrant ssh host

# Test connectivity to LoxiLB external interface
ping6 -c 3 3ffe:cafe::9

# Expected output:
# PING 3ffe:cafe::9(3ffe:cafe::9) 56 data bytes
# 64 bytes from 3ffe:cafe::9: icmp_seq=1 ttl=64 time=X.XX ms
# 64 bytes from 3ffe:cafe::9: icmp_seq=2 ttl=64 time=X.XX ms
# 64 bytes from 3ffe:cafe::9: icmp_seq=3 ttl=64 time=X.XX ms

# Test connectivity to master via management network
ping6 -c 3 2001:cafe:43::4

# Expected output: successful ping responses
```

**Step 2: Verify IPv6 Routing**

```bash
# From host VM, check routing table
ip -6 route show

# Expected output:
# 3ffe:cafe::/64 dev eth2 proto kernel metric 256
# fe80::/64 dev eth1 proto kernel metric 256
# fe80::/64 dev eth2 proto kernel metric 256

# Test route to service VIP (after service deployment)
ip -6 route get 3ffe:cafe::1

# Expected output:
# 3ffe:cafe::1 dev eth2 src 3ffe:cafe::8 metric 256
```

#### 4.1.2 Service VIP Testing

**Step 1: Automated Validation Script**

The deployment includes `host_validation.sh` which performs automated testing:

```bash
#!/bin/bash
extIP=$(cat /vagrant/extIP)  # Read VIP from shared file

mode="default"
tcp_port=55002
code=0

echo TCP Service IP: $extIP

# Display route to VIP
ip -6 route list match $extIP | grep $extIP -A 2

echo -e "\n*********************************************"
echo "Testing Service"
echo "*********************************************"

# Test 20 iterations
for((i=0;i<20;i++))
do
  out=$(curl -s --connect-timeout 10 http://[$extIP]:$tcp_port)
  if [[ ${out} == *"Welcome to nginx"* ]]; then
    echo -e "dual-stack TCP\t($mode)\t[OK]"
  else
    echo -e "dual-stack TCP\t($mode)\t[FAILED]"
    code=1
  fi
done

exit $code
```

**Run Validation**:

```bash
# Method 1: Via validation.sh (runs host_validation.sh on host VM)
./validation.sh

# Method 2: Directly on host VM
vagrant ssh host
/vagrant/host_validation.sh
```

**Expected Output**:

```
TCP Service IP: 3ffe:cafe::1
3ffe:cafe::1 dev eth2 src 3ffe:cafe::8 metric 256

*********************************************
Testing Service
*********************************************
dual-stack TCP	(default)	[OK]
dual-stack TCP	(default)	[OK]
dual-stack TCP	(default)	[OK]
... (20 iterations)
dual-stack TCP	(default)	[OK]
```

**Step 2: Manual curl Testing**

```bash
# From host VM
vagrant ssh host

# Read service VIP
extIP=$(cat /vagrant/extIP)
echo "Service VIP: $extIP"

# Test HTTP request (note the square brackets for IPv6)
curl -v http://[$extIP]:55002

# Expected output:
# * Trying 3ffe:cafe::1:55002...
# * Connected to 3ffe:cafe::1 (3ffe:cafe::1) port 55002
# > GET / HTTP/1.1
# > Host: [3ffe:cafe::1]:55002
# ...
# < HTTP/1.1 200 OK
# < Server: nginx/1.XX.X
# <!DOCTYPE html>
# <html>
# <head>
# <title>Welcome to nginx!</title>
# ...
```

**Step 3: Test Client IP Preservation**

```bash
# From host VM, make request and check nginx access logs

# Trigger request
curl -s http://[3ffe:cafe::1]:55002 > /dev/null

# From master VM, check nginx pod logs
vagrant ssh master
sudo kubectl logs nginx-test-ipv6

# Expected log entry showing host VM IPv6 address:
# 3ffe:cafe::8 - - [DD/MMM/YYYY:HH:MM:SS +0000] "GET / HTTP/1.1" 200 XXX "-" "curl/X.XX.X"

# Key verification: Source IP is 3ffe:cafe::8 (host VM), not LoxiLB IP
# This confirms one-arm mode is preserving client source IP
```

#### 4.1.3 Load Balancing Verification

**Step 1: Multiple Backend Testing (Scale Deployment)**

```bash
# From master VM
vagrant ssh master

# Scale nginx deployment to 3 replicas
sudo kubectl scale deployment nginx-test-ipv6 --replicas=3

# Wait for pods to be ready
sudo kubectl wait --for=condition=ready pod -l what=nginx-test-ipv6 --timeout=60s

# Verify all pods are running
sudo kubectl get pods -l what=nginx-test-ipv6 -o wide

# Expected output:
# NAME                                READY   STATUS    IP (IPv6)
# nginx-test-ipv6-<suffix1>           1/1     Running   2001:cafe:42::<ip1>
# nginx-test-ipv6-<suffix2>           1/1     Running   2001:cafe:42::<ip2>
# nginx-test-ipv6-<suffix3>           1/1     Running   2001:cafe:42::<ip3>
```

**Note**: The original nginx6.yml uses a Pod, not a Deployment. To test true load balancing, you would need to convert it to a Deployment manifest or manually create multiple pods with the same labels.

**Step 2: Connection Distribution Testing**

```bash
# From host VM, make multiple requests and observe distribution

for i in {1..30}; do
  curl -s http://[3ffe:cafe::1]:55002 > /dev/null
  echo "Request $i completed"
  sleep 0.1
done

# From master VM, check logs on all pods
sudo kubectl logs -l what=nginx-test-ipv6 --tail=30

# Expected: Requests distributed across all pods (hash-based load balancing)
# LoxiLB uses 5-tuple hash (src IP, dst IP, src port, dst port, protocol)
```

**Step 3: LoxiLB Connection Tracking**

```bash
# From LoxiLB VM
vagrant ssh loxilb

# Query active connections via API
curl -s http://localhost:11111/netlox/v1/status/conntrack | jq

# Expected output (active connections):
# [
#   {
#     "destinationIP": "3ffe:cafe::1",
#     "destinationPort": "55002",
#     "sourceIP": "3ffe:cafe::8",
#     "sourcePort": "<ephemeral_port>",
#     "protocol": "tcp",
#     "state": "ESTABLISHED"
#   }
# ]
```

### 4.2 Performance Testing

#### 4.2.1 Throughput Testing with iperf3

**Step 1: Deploy iperf3 Server in Cluster**

```yaml
# iperf3-server.yml
apiVersion: v1
kind: Service
metadata:
  name: iperf3-ipv6
  annotations:
    loxilb.io/lbmode: "onearm"
    loxilb.io/ipam: "ipv6"
spec:
  externalTrafficPolicy: Local
  loadBalancerClass: loxilb.io/loxilb
  selector:
    app: iperf3-server
  ports:
    - port: 5201
      targetPort: 5201
  type: LoadBalancer
  ipFamilies:
    - IPv6

---
apiVersion: v1
kind: Pod
metadata:
  name: iperf3-server
  labels:
    app: iperf3-server
spec:
  containers:
    - name: iperf3
      image: networkstatic/iperf3
      command: ["iperf3", "-s"]
      ports:
        - containerPort: 5201
```

```bash
# Apply manifest
vagrant ssh master
sudo kubectl apply -f iperf3-server.yml

# Get VIP
sudo kubectl get svc iperf3-ipv6 -o jsonpath='{.status.loadBalancer.ingress[0].ip}'
# Example: 3ffe:cafe::2
```

**Step 2: Run iperf3 Client from Host VM**

```bash
# From host VM
vagrant ssh host

# Install iperf3
sudo apt-get install -y iperf3

# Run throughput test (IPv6)
iperf3 -c 3ffe:cafe::2 -p 5201 -t 30

# Expected output:
# Connecting to host 3ffe:cafe::2, port 5201
# [  5] local 3ffe:cafe::8 port XXXXX connected to 3ffe:cafe::2 port 5201
# [ ID] Interval           Transfer     Bitrate         Retr
# [  5]   0.00-30.00  sec  X.XX GBytes  XXX Mbits/sec    X             sender
# [  5]   0.00-30.00  sec  X.XX GBytes  XXX Mbits/sec                  receiver

# Run parallel streams test
iperf3 -c 3ffe:cafe::2 -p 5201 -P 10 -t 30

# Expected: Higher aggregate throughput with parallel streams
```

**Baseline Performance Expectations**:
- **Single stream**: 1-5 Gbps (depends on host CPU and eBPF efficiency)
- **Parallel streams**: 5-10 Gbps (with 10 parallel connections)
- **Latency**: <1ms (local VM environment)

**Performance Factors**:
- VirtualBox network performance (typically limited to 1-5 Gbps)
- Host CPU capabilities (eBPF processing)
- Memory bandwidth (eBPF map lookups)

#### 4.2.2 Latency Testing

```bash
# From host VM, measure RTT latency

# Method 1: Ping6 to pod IP (direct, no LoxiLB)
ping6 -c 100 2001:cafe:42::<pod_ipv6> | grep rtt

# Expected output:
# rtt min/avg/max/mdev = 0.XXX/0.XXX/0.XXX/0.XXX ms

# Method 2: HTTP latency via curl (through LoxiLB)
for i in {1..100}; do
  curl -s -o /dev/null -w "%{time_total}\n" http://[3ffe:cafe::1]:55002
done | awk '{ sum += $1; count++ } END { print "Average:", sum/count * 1000, "ms" }'

# Expected output:
# Average: X.XX ms (should be <10ms for local environment)
```

**Latency Breakdown**:
- **NDP resolution**: ~1ms (first packet only, then cached)
- **eBPF processing**: ~100-500μs (per packet)
- **Network transit**: ~0.1-1ms (VirtualBox internal network)
- **Pod processing**: ~1-5ms (nginx response generation)

### 4.3 High Availability Testing

**Note**: This single-node deployment does not include HA features like keepalived or multiple LoxiLB instances. For HA scenarios, refer to the k3s-flannel guide which demonstrates VRRP-based failover.

#### 4.3.1 Pod Failure Recovery

**Test Pod Resilience**:

```bash
# From master VM
vagrant ssh master

# Delete nginx pod
sudo kubectl delete pod nginx-test-ipv6

# Watch pod recreation (if using Deployment)
sudo kubectl get pods -w -l what=nginx-test-ipv6

# Test service availability during pod recreation
# From host VM (run in parallel with deletion)
while true; do
  curl -s http://[3ffe:cafe::1]:55002 | grep "Welcome to nginx" && echo "OK" || echo "FAIL"
  sleep 1
done

# Expected: Brief interruption (<5 seconds), then automatic recovery
```

**Expected Behavior**:
- Single pod: ~5-10 second downtime during recreation
- Multiple pods (with Deployment): Zero downtime (traffic routes to healthy pods)

#### 4.3.2 LoxiLB Container Restart

```bash
# From LoxiLB VM
vagrant ssh loxilb

# Restart LoxiLB container
docker restart loxilb

# Watch container startup
docker logs -f loxilb

# Test service availability (from host VM during restart)
while true; do
  curl -s --connect-timeout 2 http://[3ffe:cafe::1]:55002 | grep "Welcome" && echo "OK" || echo "FAIL"
  sleep 1
done

# Expected: 10-30 second interruption during restart, then recovery
```

**Recovery Process**:
1. Container stops, eBPF programs detach
2. kube-loxilb detects API unavailability
3. Container starts, eBPF programs reload
4. kube-loxilb reconnects and reprograms rules
5. Service VIPs restored

### 4.4 Failure Scenarios and Recovery

#### 4.4.1 Network Partition Testing

**Simulate Management Network Failure**:

```bash
# From LoxiLB VM
vagrant ssh loxilb

# Temporarily disable management interface
sudo ip link set eth1 down

# Wait 10 seconds
sleep 10

# Re-enable interface
sudo ip link set eth1 up
```

**Expected Behavior**:
- Existing connections continue (eBPF dataplane unaffected)
- New service deployments fail (kube-loxilb cannot reach LoxiLB API)
- Automatic recovery after interface restoration

**Verification**:

```bash
# From host VM, test service availability during partition
while true; do
  curl -s http://[3ffe:cafe::1]:55002 && echo "OK" || echo "FAIL"
  sleep 1
done

# Expected: Continuous availability (data plane independent of control plane)
```

#### 4.4.2 K3s Master Failure

**Simulate Master VM Failure**:

```bash
# From host system
vagrant halt master

# Test service availability (from host VM)
curl -s http://[3ffe:cafe::1]:55002

# Expected: Service remains available (LoxiLB continues forwarding)
# Note: No new pods can be scheduled, existing pods continue serving
```

**Recovery**:

```bash
# Restore master VM
vagrant up master

# Wait for K3s to restart (~60 seconds)

# Verify cluster recovery
vagrant ssh master
sudo kubectl get nodes
```

---

## 5. Monitoring and Troubleshooting

### 5.1 Monitoring Tools and Commands

#### 5.1.1 LoxiLB Monitoring

**API-Based Monitoring**:

```bash
# List all load balancer rules
curl -s http://192.168.80.9:11111/netlox/v1/config/loadbalancer/all | jq

# View active connections
curl -s http://192.168.80.9:11111/netlox/v1/status/conntrack | jq

# Check LoxiLB status
curl -s http://192.168.80.9:11111/netlox/v1/status | jq
```

**eBPF Program Monitoring**:

```bash
# From LoxiLB VM
vagrant ssh loxilb

# List loaded eBPF programs
docker exec loxilb bpftool prog list | grep loxilb

# View eBPF map statistics
docker exec loxilb bpftool map list

# Dump specific map contents (example: connection tracking)
docker exec loxilb bpftool map dump id <map_id>
```

**Container Resource Monitoring**:

```bash
# Monitor LoxiLB container resources
docker stats loxilb

# Expected output:
# CONTAINER  CPU %   MEM USAGE / LIMIT     MEM %   NET I/O
# loxilb     X.XX%   XXX MiB / 6 GiB       X.XX%   XX MB / XX MB
```

#### 5.1.2 Kubernetes Monitoring

**Service and Pod Monitoring**:

```bash
# From master VM
vagrant ssh master

# Watch service status
sudo kubectl get svc -w

# Watch pod status
sudo kubectl get pods -w

# View pod resource usage
sudo kubectl top pods

# View node resource usage
sudo kubectl top nodes
```

**Event Monitoring**:

```bash
# View cluster events
sudo kubectl get events --sort-by='.lastTimestamp'

# Watch events in real-time
sudo kubectl get events -w

# Filter service-related events
sudo kubectl get events --field-selector involvedObject.kind=Service
```

**kube-loxilb Monitoring**:

```bash
# View kube-loxilb logs
sudo kubectl logs -n kube-system -l app=loxilb --tail=100 -f

# Check kube-loxilb status
sudo kubectl describe deployment -n kube-system kube-loxilb

# View kube-loxilb events
sudo kubectl get events -n kube-system --field-selector involvedObject.name=kube-loxilb
```

#### 5.1.3 Network Monitoring

**IPv6 Connectivity Monitoring**:

```bash
# Monitor IPv6 neighbor cache (from host VM)
watch -n 1 'ip -6 neigh show dev eth2'

# Monitor IPv6 routes
watch -n 1 'ip -6 route show'

# Continuous ping monitoring
ping6 -i 1 3ffe:cafe::1
```

**Packet Capture**:

```bash
# From host VM, capture traffic to service VIP
sudo tcpdump -i eth2 -n -vv 'host 3ffe:cafe::1 and port 55002'

# Expected output during curl request:
# 3ffe:cafe::8.XXXXX > 3ffe:cafe::1.55002: Flags [S], seq ...
# 3ffe:cafe::1.55002 > 3ffe:cafe::8.XXXXX: Flags [S.], seq ...

# From LoxiLB VM, capture traffic on external interface
vagrant ssh loxilb
sudo tcpdump -i eth2 -n -vv 'port 55002'
```

**Connection Tracking**:

```bash
# From LoxiLB VM, monitor conntrack entries
watch -n 1 'docker exec loxilb conntrack -L | grep 3ffe:cafe'

# Expected output:
# tcp  6  ESTABLISHED  src=3ffe:cafe::8  dst=3ffe:cafe::1  sport=XXXXX  dport=55002  ...
```

### 5.2 Common Issues and Solutions

#### 5.2.1 Service VIP Not Assigned (EXTERNAL-IP Pending)

**Symptoms**:
```bash
sudo kubectl get svc nginx-lb1-ipv6
# NAME              TYPE           EXTERNAL-IP   PORT(S)
# nginx-lb1-ipv6    LoadBalancer   <pending>     55002:XXXXX/TCP
```

**Troubleshooting Steps**:

```bash
# Step 1: Check kube-loxilb pod status
sudo kubectl get pods -n kube-system -l app=loxilb

# If pod is not running:
sudo kubectl describe pod -n kube-system -l app=loxilb
# Check Events section for errors

# Step 2: Check kube-loxilb logs
sudo kubectl logs -n kube-system -l app=loxilb --tail=100

# Look for errors like:
# - "failed to connect to loxiURL"
# - "unable to allocate IP"

# Step 3: Test LoxiLB API connectivity from master
curl -v http://192.168.80.9:11111/netlox/v1/config/loadbalancer/all

# If connection fails:
# - Check LoxiLB container is running: docker ps
# - Check network connectivity: ping 192.168.80.9
```

**Common Causes and Fixes**:

| Cause | Fix |
|---|---|
| LoxiLB container not running | `docker start loxilb` or restart VM |
| kube-loxilb wrong --loxiURL | Edit kube-loxilb.yml, correct IP, redeploy |
| Service missing `loxilb.io/ipam` annotation | Add `loxilb.io/ipam: "ipv6"` to service metadata |
| Network partition (eth1 down) | `sudo ip link set eth1 up` on loxilb VM |

#### 5.2.2 Service Not Reachable from Host VM

**Symptoms**:
```bash
curl -v http://[3ffe:cafe::1]:55002
# curl: (7) Failed to connect to 3ffe:cafe::1 port 55002: Connection timed out
```

**Troubleshooting Steps**:

```bash
# Step 1: Verify service has EXTERNAL-IP
sudo kubectl get svc nginx-lb1-ipv6

# If pending, see Issue 5.2.1

# Step 2: Test IPv6 connectivity to LoxiLB
ping6 -c 3 3ffe:cafe::9

# If ping fails:
# - Check eth2 IP configuration: ip -6 addr show dev eth2
# - Verify both VMs have 3ffe:cafe::/64 on eth2

# Step 3: Check NDP resolution
ip -6 neigh show dev eth2 | grep 3ffe:cafe::1

# If VIP not in neighbor cache:
# - Verify Proxy NDP enabled: sysctl net.ipv6.conf.eth2.proxy_ndp
# - Trigger ARP-like discovery: ping6 -c 1 3ffe:cafe::1

# Step 4: Check LoxiLB rule
curl -s http://192.168.80.9:11111/netlox/v1/config/loadbalancer/all | jq

# Verify rule exists with correct VIP and backend

# Step 5: Check pod is running and ready
sudo kubectl get pods nginx-test-ipv6

# If not running, check pod logs:
sudo kubectl logs nginx-test-ipv6
```

**Common Causes and Fixes**:

| Cause | Fix |
|---|---|
| Proxy NDP not enabled | `sysctl -w net.ipv6.conf.eth2.proxy_ndp=1` on host VM |
| VIP not advertised | Check LoxiLB logs: `docker logs loxilb` |
| Pod not ready | `kubectl describe pod nginx-test-ipv6` for details |
| eBPF program not loaded | Restart LoxiLB: `docker restart loxilb` |

#### 5.2.3 Client IP Not Preserved in Pod Logs

**Symptoms**:
```bash
# Pod logs show LoxiLB IP instead of client IP
sudo kubectl logs nginx-test-ipv6
# 3ffe:cafe::9 - - [DD/MMM/YYYY] ...  # Should be 3ffe:cafe::8
```

**Troubleshooting Steps**:

```bash
# Step 1: Verify service annotation
sudo kubectl get svc nginx-lb1-ipv6 -o yaml | grep lbmode

# Expected:
# loxilb.io/lbmode: "onearm"

# If missing or different, patch service:
sudo kubectl annotate svc nginx-lb1-ipv6 loxilb.io/lbmode=onearm --overwrite

# Step 2: Verify externalTrafficPolicy
sudo kubectl get svc nginx-lb1-ipv6 -o yaml | grep externalTrafficPolicy

# Expected:
# externalTrafficPolicy: Local

# If Cluster, patch service:
sudo kubectl patch svc nginx-lb1-ipv6 -p '{"spec":{"externalTrafficPolicy":"Local"}}'

# Step 3: Verify LoxiLB rule mode
curl -s http://192.168.80.9:11111/netlox/v1/config/loadbalancer/all | jq '.lbAttr[].serviceArguments.mode'

# Expected:
# "onearm"

# Step 4: Check pod routing
sudo kubectl exec nginx-test-ipv6 -- ip -6 route show

# Pod should have default route via LoxiLB (for return traffic)
```

**Common Causes and Fixes**:

| Cause | Fix |
|---|---|
| Missing `loxilb.io/lbmode` annotation | Add annotation, delete and recreate service |
| `externalTrafficPolicy: Cluster` | Change to `Local` |
| LoxiLB in FULLNAT mode | Check annotation, restart kube-loxilb pod |
| Incorrect return path | Verify pod's default gateway points to LoxiLB |

#### 5.2.4 K3s Not Starting (Dual-Stack Configuration Issues)

**Symptoms**:
```bash
sudo systemctl status k3s
# ● k3s.service - Lightweight Kubernetes
#    Active: failed (Result: exit-code)
```

**Troubleshooting Steps**:

```bash
# Step 1: Check K3s logs
sudo journalctl -u k3s -n 100 --no-pager

# Look for errors like:
# - "invalid CIDR"
# - "failed to initialize network"

# Step 2: Verify dual-stack CIDR format
# Correct format: --cluster-cidr=<ipv6_cidr>,<ipv4_cidr>
# Note: IPv6 must be first

# Step 3: Check IPv6 kernel support
lsmod | grep ipv6
sysctl net.ipv6.conf.all.disable_ipv6

# If IPv6 disabled:
sudo sysctl -w net.ipv6.conf.all.disable_ipv6=0

# Step 4: Check node IP configuration
ip -6 addr show dev eth1

# Verify 2001:cafe:43::4/112 is configured

# Step 5: Test IPv6 connectivity
ping6 -c 3 2001:cafe:43::2

# If ping fails, check LoxiLB VM eth1 configuration
```

**Common Causes and Fixes**:

| Cause | Fix |
|---|---|
| IPv6 disabled in kernel | Enable via sysctl |
| Incorrect CIDR format | Fix --cluster-cidr and --service-cidr arguments |
| Missing IPv6 address on eth1 | Manually add: `ip addr add 2001:cafe:43::4/112 dev eth1` |
| Flannel IPv6 masquerade not enabled | Add `--flannel-ipv6-masq` to K3s args |

### 5.3 Diagnostic Commands Reference

#### LoxiLB Diagnostics

| Command | Purpose |
|---|---|
| `curl http://192.168.80.9:11111/netlox/v1/config/loadbalancer/all` | List all load balancer rules |
| `curl http://192.168.80.9:11111/netlox/v1/status/conntrack` | View active connections |
| `docker logs loxilb` | View LoxiLB logs |
| `docker exec loxilb bpftool prog list` | List eBPF programs |
| `docker exec loxilb bpftool map list` | List eBPF maps |
| `docker exec loxilb ip -6 addr` | View IPv6 addresses in container |

#### Kubernetes Diagnostics

| Command | Purpose |
|---|---|
| `kubectl get svc -o wide` | List services with IPs |
| `kubectl describe svc <service_name>` | Detailed service information |
| `kubectl logs -n kube-system -l app=loxilb` | kube-loxilb operator logs |
| `kubectl get events --sort-by='.lastTimestamp'` | Recent cluster events |
| `kubectl get pods -o wide` | List pods with IPs and nodes |
| `kubectl exec <pod> -- ip -6 addr` | View IPv6 addresses in pod |

#### Network Diagnostics

| Command | Purpose |
|---|---|
| `ip -6 addr show` | List IPv6 addresses |
| `ip -6 route show` | IPv6 routing table |
| `ip -6 neigh show` | IPv6 neighbor cache (NDP) |
| `ping6 <ipv6_address>` | Test IPv6 connectivity |
| `tcpdump -i eth2 'ip6'` | Capture IPv6 traffic |
| `sysctl net.ipv6.conf.eth2.proxy_ndp` | Check Proxy NDP status |

---

## 6. Advanced Configuration Topics

### 6.1 Multiple Service Deployments

#### 6.1.1 UDP Service Example

```yaml
# udp-ipv6-service.yml
apiVersion: v1
kind: Service
metadata:
  name: udp-echo-ipv6
  annotations:
    loxilb.io/lbmode: "default"  # UDP typically uses default mode
    loxilb.io/ipam: "ipv6"
spec:
  loadBalancerClass: loxilb.io/loxilb
  selector:
    app: udp-echo
  ports:
    - protocol: UDP
      port: 9999
      targetPort: 9999
  type: LoadBalancer
  ipFamilies:
    - IPv6

---
apiVersion: v1
kind: Pod
metadata:
  name: udp-echo-server
  labels:
    app: udp-echo
spec:
  containers:
    - name: udp-echo
      image: mendhak/udp-listener
      ports:
        - containerPort: 9999
          protocol: UDP
```

**Deployment and Testing**:

```bash
# Deploy UDP service
sudo kubectl apply -f udp-ipv6-service.yml

# Get VIP
sudo kubectl get svc udp-echo-ipv6 -o jsonpath='{.status.loadBalancer.ingress[0].ip}'
# Example: 3ffe:cafe::2

# Test from host VM (using netcat with IPv6)
echo "Hello UDP" | nc -u -6 3ffe:cafe::2 9999

# Expected: Echo response with "Hello UDP"
```

#### 6.1.2 SCTP Service (for Telco Applications)

```yaml
# sctp-ipv6-service.yml
apiVersion: v1
kind: Service
metadata:
  name: sctp-test-ipv6
  annotations:
    loxilb.io/lbmode: "default"
    loxilb.io/ipam: "ipv6"
spec:
  loadBalancerClass: loxilb.io/loxilb
  selector:
    app: sctp-server
  ports:
    - protocol: SCTP
      port: 9999
      targetPort: 9999
  type: LoadBalancer
  ipFamilies:
    - IPv6

---
apiVersion: v1
kind: Pod
metadata:
  name: sctp-server
  labels:
    app: sctp-server
spec:
  containers:
    - name: sctp-server
      image: ghcr.io/loxilb-io/sctp-test:latest
      ports:
        - containerPort: 9999
          protocol: SCTP
```

**Testing SCTP**:

```bash
# Install SCTP tools on host VM
sudo apt-get install -y lksctp-tools

# Test SCTP connectivity
sctp_test -H 3ffe:cafe::3 -P 9999 -l

# Expected: SCTP association established, data transfer successful
```

**Why SCTP in IPv6 Matters**:
- SCTP is critical for 5G signaling protocols (N2, N4 interfaces)
- Multi-homing capability benefits from dual-stack networking
- IPv6 is the preferred protocol for next-generation telco infrastructure

### 6.2 Custom VIP Assignment

By default, LoxiLB auto-assigns VIPs from the external network range. To request a specific VIP:

```yaml
apiVersion: v1
kind: Service
metadata:
  name: nginx-custom-vip
  annotations:
    loxilb.io/lbmode: "onearm"
    loxilb.io/ipam: "ipv6"
    loxilb.io/staticIP: "3ffe:cafe::50"  # Requested VIP
spec:
  loadBalancerClass: loxilb.io/loxilb
  selector:
    app: nginx
  ports:
    - port: 80
  type: LoadBalancer
  ipFamilies:
    - IPv6
```

**Verification**:

```bash
sudo kubectl get svc nginx-custom-vip -o jsonpath='{.status.loadBalancer.ingress[0].ip}'
# Expected: 3ffe:cafe::50 (if available)
```

**Important Notes**:
- Requested VIP must be within the external network range (3ffe:cafe::/64)
- If VIP is already in use, service will remain in pending state
- Manual IP management can lead to conflicts; use with caution

### 6.3 Health Check Configuration

LoxiLB performs L4 health checks by default. For custom health check behavior:

```yaml
apiVersion: v1
kind: Service
metadata:
  name: nginx-custom-health
  annotations:
    loxilb.io/lbmode: "onearm"
    loxilb.io/ipam: "ipv6"
    loxilb.io/probetype: "http"
    loxilb.io/probepath: "/health"
    loxilb.io/probeinterval: "10"  # seconds
    loxilb.io/proberetries: "3"
spec:
  loadBalancerClass: loxilb.io/loxilb
  selector:
    app: nginx
  ports:
    - port: 80
  type: LoadBalancer
  ipFamilies:
    - IPv6
```

**Health Check Parameters**:
- `probetype`: `http`, `https`, `tcp`, `udp`, `ping`
- `probepath`: HTTP(S) endpoint to check (default: `/`)
- `probeinterval`: Seconds between checks (default: 10)
- `proberetries`: Failed attempts before marking unhealthy (default: 3)

**Verification**:

```bash
# Query LoxiLB API for health check status
curl -s http://192.168.80.9:11111/netlox/v1/config/endpoint/all | jq

# Expected output includes:
# {
#   "endpointIP": "2001:cafe:42::<pod_ip>",
#   "state": "active",  # or "inactive" if health check fails
#   "healthCheck": {
#     "type": "http",
#     "path": "/health"
#   }
# }
```

### 6.4 Session Persistence (Affinity)

For applications requiring session stickiness, LoxiLB supports multiple affinity modes:

```yaml
apiVersion: v1
kind: Service
metadata:
  name: nginx-sticky-session
  annotations:
    loxilb.io/lbmode: "onearm"
    loxilb.io/ipam: "ipv6"
    loxilb.io/sessionaffinity: "clientip"  # or "cookie" (HTTP only)
    loxilb.io/sessionaffinity-timeout: "3600"  # seconds
spec:
  loadBalancerClass: loxilb.io/loxilb
  selector:
    app: nginx
  ports:
    - port: 80
  type: LoadBalancer
  ipFamilies:
    - IPv6
```

**Session Affinity Options**:
- `clientip`: Hash-based persistence using client IPv6 address
- `cookie`: HTTP cookie-based persistence (L7, requires HTTP inspection)
- `timeout`: Session persistence duration in seconds

**Testing Session Persistence**:

```bash
# From host VM, make multiple requests from same source IP
for i in {1..10}; do
  curl -s http://[3ffe:cafe::1]:80 | grep "Server address"
done

# Expected: All requests routed to same backend pod
# (Server address should be consistent across all responses)
```

### 6.5 Multi-Protocol Services (Dual-Stack Access)

To expose a service via both IPv4 and IPv6:

```yaml
apiVersion: v1
kind: Service
metadata:
  name: nginx-dual-stack
  annotations:
    loxilb.io/lbmode: "onearm"
    # Do NOT specify loxilb.io/ipam for dual-stack auto-assignment
spec:
  loadBalancerClass: loxilb.io/loxilb
  selector:
    app: nginx
  ports:
    - port: 80
  type: LoadBalancer
  ipFamilyPolicy: PreferDualStack  # or RequireDualStack
  ipFamilies:
    - IPv6
    - IPv4
```

**Verification**:

```bash
sudo kubectl get svc nginx-dual-stack -o yaml | grep -A 5 loadBalancer

# Expected output:
# status:
#   loadBalancer:
#     ingress:
#     - ip: 3ffe:cafe::1   # IPv6 VIP
#     - ip: 123.123.123.1  # IPv4 VIP
```

**Testing Dual-Stack Access**:

```bash
# From host VM (IPv6)
curl -6 http://[3ffe:cafe::1]:80

# From host VM (IPv4, if host has IPv4 route to 123.123.123.x)
curl -4 http://123.123.123.1:80
```

**Note**: Dual-stack requires appropriate routing for both protocols. This deployment focuses on IPv6; full dual-stack requires additional IPv4 network configuration on host VM.

---

## 7. Best Practices and Recommendations

### 7.1 Production Deployment Considerations

#### 7.1.1 High Availability Architecture

For production environments, enhance this single-node deployment with:

1. **Multiple LoxiLB Instances**:
   - Deploy 2+ LoxiLB VMs with keepalived for VRRP
   - Shared VIP for kube-loxilb API access
   - BFD for fast failover detection
   - Reference: k3s-flannel guide (Section 7.1)

2. **Multi-Master K3s Cluster**:
   - 3+ master nodes for control plane HA
   - Etcd quorum for state consistency
   - Distributed kube-loxilb instances
   - Reference: K3s documentation on HA setup

3. **Worker Node Scaling**:
   - Separate worker nodes for workload isolation
   - Use worker.sh script for node provisioning
   - Configure pod anti-affinity for resilience

#### 7.1.2 IPv6 Addressing Strategy

**IPv6 Prefix Allocation**:
- **Avoid 3ffe::/16**: Deprecated 6bone prefix, use for testing only
- **Production Prefixes**:
  - **Public**: Request from ISP or RIR (e.g., 2001:db8::/32 for documentation)
  - **Private**: Use Unique Local Addresses (ULA) fc00::/7
  - **Example Production Layout**:
    ```
    2001:db8:100::/48   (Organization prefix)
      └─ 2001:db8:100:1::/64   (Management network)
      └─ 2001:db8:100:2::/64   (External network)
      └─ 2001:db8:100:10::/56  (K3s pod CIDR)
      └─ 2001:db8:100:20::/64  (K3s service CIDR)
    ```

**Addressing Best Practices**:
- Use /64 for all link networks (allows SLAAC)
- Reserve low addresses (::1 - ::ff) for infrastructure
- Document address allocation in IPAM system
- Implement IPv6 security (RA guard, ND inspection)

#### 7.1.3 Security Hardening

**Network Security**:
```bash
# Implement IPv6 firewall on LoxiLB VM
ip6tables -A INPUT -p icmpv6 --icmpv6-type neighbor-solicitation -j ACCEPT
ip6tables -A INPUT -p icmpv6 --icmpv6-type neighbor-advertisement -j ACCEPT
ip6tables -A INPUT -p icmpv6 --icmpv6-type router-solicitation -j ACCEPT
ip6tables -A INPUT -p icmpv6 --icmpv6-type router-advertisement -j DROP  # No RA on servers
ip6tables -A INPUT -i eth1 -s 2001:cafe:43::/112 -j ACCEPT  # Management network
ip6tables -A INPUT -i eth2 -s 3ffe:cafe::/64 -j ACCEPT  # External network
ip6tables -A INPUT -j DROP  # Default deny

# Save rules
ip6tables-save > /etc/iptables/rules.v6
```

**Kubernetes Security**:
```yaml
# Apply NetworkPolicy to restrict pod-to-pod communication
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: nginx-ingress-only
spec:
  podSelector:
    matchLabels:
      app: nginx
  policyTypes:
  - Ingress
  ingress:
  - from:
    - ipBlock:
        cidr: 3ffe:cafe::/64  # Allow only from external network
    ports:
    - protocol: TCP
      port: 80
```

**LoxiLB Security**:
- Enable TLS for API access in production
- Implement authentication for API endpoints
- Restrict API access to kube-loxilb source IPs
- Regular security updates for LoxiLB container image

### 7.2 Performance Optimization

#### 7.2.1 eBPF Tuning

**CPU Affinity for LoxiLB**:
```bash
# Pin LoxiLB container to specific CPUs (improve cache efficiency)
docker update --cpuset-cpus="0,1" loxilb
```

**eBPF Map Size Tuning**:
```bash
# For high-connection environments, increase eBPF map limits
# Edit LoxiLB startup args (modify loxilb.sh before provisioning)
docker run ... \
  --env LOXILB_MAX_CONNTRACK=1000000 \
  --env LOXILB_MAX_ENDPOINTS=10000 \
  ... ghcr.io/netlox-dev/loxilb-enterprise:latest
```

**NIC Optimization**:
```bash
# Enable NIC offloading for IPv6
ethtool -K eth2 rx-checksumming on
ethtool -K eth2 tx-checksumming on
ethtool -K eth2 tso on
ethtool -K eth2 gso on
```

#### 7.2.2 K3s Optimization

**Kubelet Configuration**:
```yaml
# /etc/rancher/k3s/kubelet.config
apiVersion: kubelet.config.k8s.io/v1beta1
kind: KubeletConfiguration
maxPods: 200  # Increase pod limit per node
podPidsLimit: 4096  # Allow more processes per pod
evictionHard:
  memory.available: "200Mi"  # Adjust based on workload
```

**Flannel CNI Tuning**:
```bash
# Increase Flannel MTU for better performance (if network supports)
# Edit K3s startup args in master.sh
--flannel-backend=vxlan --flannel-mtu=8951
```

### 7.3 Monitoring and Observability

#### 7.3.1 Prometheus Integration

**Deploy Prometheus to Monitor LoxiLB**:

```yaml
# prometheus-config.yml
apiVersion: v1
kind: ConfigMap
metadata:
  name: prometheus-config
data:
  prometheus.yml: |
    scrape_configs:
    - job_name: 'loxilb'
      static_configs:
      - targets: ['192.168.80.9:11111']  # LoxiLB metrics endpoint
      metrics_path: '/netlox/v1/metrics'
      scheme: http
```

**Key LoxiLB Metrics**:
- `loxilb_service_active`: Number of active services
- `loxilb_endpoint_active`: Number of healthy backends
- `loxilb_connection_active`: Active connections
- `loxilb_packet_rate`: Packets per second
- `loxilb_byte_rate`: Throughput in bytes/sec

#### 7.3.2 Logging Best Practices

**Centralized Logging**:
```yaml
# Deploy Fluent Bit for log aggregation
apiVersion: v1
kind: ConfigMap
metadata:
  name: fluent-bit-config
data:
  fluent-bit.conf: |
    [INPUT]
        Name              tail
        Path              /var/log/containers/*loxilb*.log
        Parser            docker
        Tag               kube.loxilb
    [OUTPUT]
        Name              es
        Match             kube.loxilb
        Host              elasticsearch.logging.svc
        Port              9200
```

**LoxiLB Debug Logging**:
```bash
# Enable verbose logging in LoxiLB (modify loxilb.sh)
docker run ... \
  --env LOXILB_LOG_LEVEL=debug \
  ... ghcr.io/netlox-dev/loxilb-enterprise:latest
```

### 7.4 Backup and Disaster Recovery

#### 7.4.1 Configuration Backup

**K3s Cluster Backup**:
```bash
# Backup etcd data and K3s configuration
sudo systemctl stop k3s
sudo tar czf k3s-backup-$(date +%Y%m%d).tar.gz \
  /var/lib/rancher/k3s/server/db \
  /etc/rancher/k3s \
  /var/lib/rancher/k3s/server/tls

sudo systemctl start k3s
```

**LoxiLB Configuration Backup**:
```bash
# Export all load balancer rules
curl -s http://192.168.80.9:11111/netlox/v1/config/loadbalancer/all > loxilb-config-$(date +%Y%m%d).json

# Backup LoxiLB persistent data (if using persistent volumes)
docker cp loxilb:/var/log/loxilb ./loxilb-logs-backup/
```

#### 7.4.2 Disaster Recovery Plan

**Recovery Procedure**:
1. **Restore Infrastructure**: Redeploy VMs via Vagrant
2. **Restore K3s**: Extract etcd backup, restart K3s
3. **Restore Services**: Reapply service manifests (kube-loxilb auto-reprograms LoxiLB)
4. **Verify Connectivity**: Run validation.sh to confirm services

**RTO/RPO Targets**:
- **Recovery Time Objective (RTO)**: <15 minutes (with automation)
- **Recovery Point Objective (RPO)**: <5 minutes (with frequent etcd snapshots)

### 7.5 IPv6 Migration Strategy

For organizations transitioning from IPv4 to dual-stack:

**Phase 1: Assessment (Weeks 1-2)**
- Inventory IPv4-only applications
- Identify IPv6 compatibility issues
- Plan address allocation strategy

**Phase 2: Pilot Deployment (Weeks 3-4)**
- Deploy dual-stack K3s cluster (this guide)
- Migrate non-critical applications
- Validate IPv6 connectivity and performance

**Phase 3: Progressive Rollout (Weeks 5-8)**
- Migrate critical applications incrementally
- Implement IPv6 monitoring and alerting
- Train operations team on IPv6 troubleshooting

**Phase 4: IPv4 Deprecation (Weeks 9-12)**
- Gradually reduce IPv4 service exposure
- Monitor IPv6-only client connectivity
- Maintain IPv4 fallback for legacy systems

---

## 8. Reference Information

### 8.1 Configuration File Summary

| File | Purpose | Key Configurations |
|---|---|---|
| **Vagrantfile** | VM definitions | 3 VMs: host (4GB), loxilb (6GB), master (4GB) |
| **host.sh** | Host VM provisioning | IPv6: 3ffe:cafe::8, Proxy NDP, Docker |
| **loxilb.sh** | LoxiLB VM provisioning | IPv6: 2001:cafe:43::2, 3ffe:cafe::9, LoxiLB container |
| **master.sh** | K3s master provisioning | IPv6: 2001:cafe:43::4, K3s dual-stack, kube-loxilb |
| **kube-loxilb.yml** | LoxiLB operator | API URL, CIDR pools, RBAC |
| **nginx6.yml** | IPv6 service demo | One-arm mode, IPv6 IPAM, ExternalTrafficPolicy |
| **validation.sh** | Test orchestration | Delegates to host_validation.sh |
| **host_validation.sh** | Service testing | 20 iterations, curl to VIP |

### 8.2 Network Port Reference

| Component | Protocol | Port | Purpose |
|---|---|---|---|
| **K3s API Server** | TCP | 6443 | Kubernetes API access |
| **LoxiLB API** | HTTP | 11111 | REST API for configuration |
| **kube-loxilb** | TCP | 6443 | K3s API access |
| **nginx Service** | TCP | 55002 | External service port (VIP) |
| **nginx Pod** | TCP | 80 | Container port |
| **Flannel VXLAN** | UDP | 8472 | Pod overlay networking |

### 8.3 IPv6 Address Allocation Table

| Network | Prefix | Usage | Assigned IPs |
|---|---|---|---|
| **Management** | 2001:cafe:43::/112 | K3s API, LoxiLB API | ::2 (loxilb), ::4 (master) |
| **External** | 3ffe:cafe::/64 | Service VIPs, client traffic | ::8 (host), ::9 (loxilb), ::1 (VIP) |
| **Pod CIDR** | 2001:cafe:42::/56 | Pod IPv6 addresses | Dynamically assigned by Flannel |
| **Service CIDR** | 2001:cafe:43::/112 | ClusterIP services | Dynamically assigned by K3s |

### 8.4 Key Differences from IPv4-Only Deployment

| Aspect | IPv4-Only (k3s-flannel-cluster) | Dual-Stack (This Guide) |
|---|---|---|
| **VIP Protocol** | IPv4 (123.123.123.x) | IPv6 (3ffe:cafe::1) |
| **VIP Discovery** | Routing (BGP/static) | Proxy NDP |
| **Pod Addressing** | IPv4 only (10.42.0.0/16) | Dual-stack (2001:cafe:42::/56 + 192.169.0.0/16) |
| **Service Addressing** | IPv4 only (10.43.0.0/16) | Dual-stack (2001:cafe:43::/112 + 172.16.0.0/24) |
| **K3s Arguments** | Standard | --cluster-cidr (dual), --flannel-ipv6-masq |
| **Service Annotations** | Standard | Requires `loxilb.io/ipam: "ipv6"` |
| **Test Client** | External router VM | Dedicated host VM with Proxy NDP |

### 8.5 Glossary of Terms

- **Dual-Stack**: Simultaneous operation of IPv4 and IPv6 protocols
- **Proxy NDP**: IPv6 equivalent of Proxy ARP, enables VIP reachability without routing
- **One-Arm Mode**: Load balancing technique preserving client source IP
- **IPAM**: IP Address Management, automated IP allocation
- **ExternalTrafficPolicy**: K8s setting controlling traffic routing to pods
- **eBPF**: Extended Berkeley Packet Filter, kernel-level programmable packet processing
- **NDP**: Neighbor Discovery Protocol, IPv6 equivalent of ARP
- **Flannel**: Kubernetes CNI plugin providing overlay networking
- **kube-loxilb**: Kubernetes operator integrating LoxiLB with K8s services
- **VIP**: Virtual IP address for load-balanced services

### 8.6 Useful Links

**LoxiLB Resources**:
- LoxiLB GitHub: https://github.com/loxilb-io/loxilb
- LoxiLB Documentation: https://loxilb-io.github.io/loxilbdocs/
- kube-loxilb GitHub: https://github.com/loxilb-io/kube-loxilb

**K3s Resources**:
- K3s Documentation: https://docs.k3s.io/
- K3s Dual-Stack Guide: https://docs.k3s.io/installation/network-options#dual-stack
- Flannel CNI: https://github.com/flannel-io/flannel

**IPv6 Resources**:
- IPv6 Address Planning: https://www.ripe.net/publications/docs/ripe-690
- RFC 4193 (Unique Local IPv6 Addresses): https://tools.ietf.org/html/rfc4193
- RFC 4861 (Neighbor Discovery): https://tools.ietf.org/html/rfc4861

**eBPF Resources**:
- eBPF Documentation: https://ebpf.io/
- BPF Performance Tools: http://www.brendangregg.com/ebpf.html

---

## WeKnora Knowledge Base Metadata

**Document Classification**:
```yaml
knowledge_base:
  category: "getting-started"
  complexity: "medium"
  deployment_mode: "external-loxilb"
  k8s_distribution: "K3s"
  protocols: "IPv6, TCP, UDP"
  network_stack: "dual-stack"
  kb_type: "User/Operator KB (Document)"
  retrieval_threshold: 0.7
  chunk_size: 800

scenario:
  name: "k3s-flannel-cluster-dual-stack"
  github_url: "https://github.com/loxilb-io/loxilb-enterprise/tree/main/cicd/k3s-flannel-cluster-dual-stack"

tags:
  - "k3s"
  - "flannel"
  - "ipv6"
  - "dual-stack"
  - "external-loxilb"
  - "one-arm-mode"
  - "proxy-ndp"
  - "vagrant"

search_keywords:
  - "k3s ipv6 load balancer"
  - "dual-stack kubernetes"
  - "loxilb ipv6"
  - "proxy ndp kubernetes"
  - "flannel ipv6"
  - "kubernetes ipv6 services"
  - "one-arm mode ipv6"
  - "ebpf ipv6 load balancer"

related_scenarios:
  - "k3s-flannel"
  - "k3s-flannel-cluster"
  - "k3s-calico-dual-stack"
```

---

**Document Version**: 1.0
**Last Updated**: 2025-01-06
**Author**: LoxiLB CICD Knowledge Generation Expert
**Review Status**: Ready for Production
**Total Pages**: 35+ equivalent pages
**Estimated Reading Time**: 60-90 minutes
