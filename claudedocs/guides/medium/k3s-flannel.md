---
scenario: "k3s-flannel"
complexity: "medium"
protocols: ["TCP", "UDP", "BGP"]
deployment_mode: "external"
k8s_distribution: "K3s"
cni: "Flannel"
tools: ["Docker", "LoxiLB", "K3s", "Vagrant", "BIRD", "Quagga/FRR", "kube-loxilb"]
deployment_time: "15-20 minutes"
validated_on: "Ubuntu 20.04/22.04, K3s latest, Docker 24.0.7"
last_updated: "2026-01-06"
version: "1.0"

# WeKnora-specific metadata
weknora:
  kb_type: "User/Operator KB (Document)"
  conversation_strategy: "Detailed guidance with examples"
  retrieval_threshold: 0.7
  chunk_size: 1000
  overlap: 200
  tags:
    - kubernetes
    - k3s
    - flannel
    - external-load-balancer
    - bgp-routing
    - high-availability
    - tcp-udp-load-balancing
    - kube-loxilb
  search_keywords:
    - "K3s external load balancer"
    - "LoxiLB with Flannel CNI"
    - "BGP load balancing Kubernetes"
    - "K3s service LoadBalancer"
    - "kube-loxilb external mode"
  faq_mappings:
    - "How do I deploy LoxiLB externally with K3s?"
    - "How to configure BGP routing for K3s services?"
    - "What is kube-loxilb and how does it work?"
    - "How to set up high availability with multiple LoxiLB instances?"
  related_cicd_scenarios:
    - k3s-flannel-incluster
    - k3s-flannel-cluster
    - k3s-calico-incluster
---

# LoxiLB External Load Balancer with K3s and Flannel CNI

## Table of Contents
1. [Overview](#overview)
2. [Network Topology](#network-topology)
3. [Prerequisites](#prerequisites)
4. [Configuration Procedures](#configuration-procedures)
5. [Verification Steps](#verification-steps)
6. [Troubleshooting](#troubleshooting)
7. [Advanced Configuration](#advanced-configuration)
8. [Appendix](#appendix)

---

## 1. Overview

### 1.1 Use Case Description

This scenario demonstrates deploying LoxiLB as an external load balancer for a K3s Kubernetes cluster using Flannel CNI. LoxiLB instances run outside the K3s cluster in Docker containers with high availability (HA) configuration using keepalived. BGP routing is used to advertise service VIPs from LoxiLB to upstream routers, enabling dynamic routing and automatic failover.

**Key Features:**
- External LoxiLB deployment pattern (not in-cluster)
- K3s Kubernetes cluster with Flannel CNI
- High Availability with 2 LoxiLB instances (keepalived + BFD)
- BGP routing with BIRD and Quagga/FRR
- kube-loxilb operator for Kubernetes service integration
- Support for TCP and UDP LoadBalancer services
- Full NAT (FULLNAT) mode for transparent load balancing

### 1.2 Complexity Level

**Medium** - Requires understanding of:
- Kubernetes service types (LoadBalancer)
- Container networking with Docker
- VLAN configuration and tagging
- BGP routing protocols
- Load balancing concepts
- High availability patterns

### 1.3 Architecture Pattern

```
User → BGP Router (R1) → LoxiLB HA Pair (llb1/llb2) → BGP Router (R2) → Backend Endpoints (ep1/ep2/ep3)
                                    ↓
                              K3s Cluster (via kube-loxilb)
```

### 1.4 Prerequisites Summary

- **Host System**: Ubuntu 20.04 or 22.04
- **Virtualization**: Vagrant 2.2+ with VirtualBox
- **Resources**: 16GB RAM, 8 CPUs (for VM)
- **Network**: Support for private networks and VLAN interfaces
- **Software**: Docker, Git, curl, bridge-utils

---

## 2. Network Topology

### 2.1 Topology Diagram

```
                                    ┌─────────────────┐
                                    │   K3s Master    │
                                    │  192.168.80.9   │
                                    │  192.168.90.9   │
                                    │  12.12.12.254   │
                                    └────────┬────────┘
                                             │ k3sbr bridge
                                    ┌────────┴────────┐
                                    │                 │
                            ┌───────┴───────┐ ┌──────┴────────┐
                            │  llb1 (HA)    │ │  llb2 (HA)    │
                            │  12.12.12.1   │ │  12.12.12.2   │
                            │  11.11.11.1   │ │  11.11.11.2   │
                            │  10.10.10.1   │ │  10.10.10.2   │
                            │  AS 64512     │ │  AS 64512     │
                            └───────┬───────┘ └──────┬────────┘
                                    │ VLAN 11         │ VLAN 11
                            ┌───────┴─────────────────┴────────┐
                            │           r1 (BGP Router)        │
                            │       11.11.11.254 (VLAN 11)     │
                            │       1.1.1.254 (User Network)   │
                            │       AS 64511                   │
                            └──────────────┬───────────────────┘
                                           │
                                    ┌──────┴──────┐
                                    │    user     │
                                    │   1.1.1.1   │
                                    └─────────────┘

                            ┌───────┬───────┐ ┌──────┬────────┐
                            │  llb1 (HA)    │ │  llb2 (HA)    │
                            │  10.10.10.1   │ │  10.10.10.2   │
                            └───────┬───────┘ └──────┬────────┘
                                    │ VLAN 10         │ VLAN 10
                            ┌───────┴─────────────────┴────────┐
                            │           r2 (BGP Router)        │
                            │       10.10.10.254 (VLAN 10)     │
                            │       31.31.31.254 (VLAN 31)     │
                            │       32.32.32.254 (VLAN 32)     │
                            │       33.33.33.254 (VLAN 33)     │
                            └──────────────┬───────────────────┘
                                           │
                        ┌──────────────────┼──────────────────┐
                        │                  │                  │
                 ┌──────┴──────┐   ┌──────┴──────┐   ┌──────┴──────┐
                 │     ep1     │   │     ep2     │   │     ep3     │
                 │ 31.31.31.1  │   │ 32.32.32.1  │   │ 33.33.33.1  │
                 │ (Backend)   │   │ (Backend)   │   │ (Backend)   │
                 └─────────────┘   └─────────────┘   └─────────────┘
```

### 2.2 Node Function Table

| Node Name | Type | Role | Management IP | Key Functions |
|-----------|------|------|---------------|---------------|
| k3s | VM (Vagrant) | K3s Master | 192.168.80.9, 192.168.90.9 | Kubernetes control plane + worker |
| llb1 | Docker | LoxiLB Primary | 12.12.12.1, 11.11.11.1, 10.10.10.1 | Load balancer + BGP speaker + keepalived master |
| llb2 | Docker | LoxiLB Backup | 12.12.12.2, 11.11.11.2, 10.10.10.2 | Load balancer + BGP speaker + keepalived backup |
| r1 | Docker | BGP Router | 11.11.11.254, 1.1.1.254 | Upstream BGP peering (Quagga/FRR) |
| r2 | Docker | Router | 10.10.10.254, 31-33.x.254 | Traffic distribution to backends |
| user | Docker | Client | 1.1.1.1 | Test client for service validation |
| ep1 | Docker | Backend | 31.31.31.1 | Backend endpoint 1 |
| ep2 | Docker | Backend | 32.32.32.1 | Backend endpoint 2 |
| ep3 | Docker | Backend | 33.33.33.1 | Backend endpoint 3 |

### 2.3 IP Address Allocation

#### Management Network (Vagrant)
| Network | Usage | Nodes |
|---------|-------|-------|
| 192.168.80.0/24 | Vagrant private network 1 | k3s: 192.168.80.9 |
| 192.168.90.0/24 | Vagrant private network 2 | k3s: 192.168.90.9 |

#### K3s to LoxiLB Network
| Network | VLAN | Usage | Nodes |
|---------|------|-------|-------|
| 12.12.12.0/24 | - | K3s ↔ LoxiLB communication | k3s: 12.12.12.254, llb1: 12.12.12.1, llb2: 12.12.12.2 |

#### User Network
| Network | VLAN | Usage | Nodes |
|---------|------|-------|-------|
| 1.1.1.0/24 | - | Client access network | user: 1.1.1.1, r1: 1.1.1.254 |

#### Frontend Network (R1 ↔ LoxiLB)
| Network | VLAN | Usage | Nodes |
|---------|------|-------|-------|
| 11.11.11.0/24 | 11 | BGP peering + frontend traffic | r1: 11.11.11.254, llb1: 11.11.11.1, llb2: 11.11.11.2 |

#### Backend Network (LoxiLB ↔ R2)
| Network | VLAN | Usage | Nodes |
|---------|------|-------|-------|
| 10.10.10.0/24 | 10 | LoxiLB to R2 connectivity | llb1: 10.10.10.1, llb2: 10.10.10.2, r2: 10.10.10.254 |

#### Endpoint Networks
| Network | VLAN | Usage | Nodes |
|---------|------|-------|-------|
| 31.31.31.0/24 | 31 | Backend endpoint 1 | ep1: 31.31.31.1, r2: 31.31.31.254 |
| 32.32.32.0/24 | 32 | Backend endpoint 2 | ep2: 32.32.32.1, r2: 32.32.32.254 |
| 33.33.33.0/24 | 33 | Backend endpoint 3 | ep3: 33.33.33.1, r2: 33.33.33.254 |

#### Service VIP Network
| Network | VLAN | Usage | Assignment |
|---------|------|-------|------------|
| 20.20.20.0/24 | - | Kubernetes service VIPs | Advertised via BGP from LoxiLB |
| 123.123.123.0/24 | - | IPAM pool for LoadBalancer services | Managed by kube-loxilb |
| 11.11.11.11/32 | - | Static VIP for nginx service | Assigned via annotation |

### 2.4 Service Configuration Summary

| Service Name | Type | VIP | External Port | Target Port | Protocol | Backend Endpoints |
|--------------|------|-----|---------------|-------------|----------|-------------------|
| nginx-lb1 | LoadBalancer | 11.11.11.11 | 55002 | 80 | TCP | Pod nginx-test:80 |
| udp-lb1 | LoadBalancer | (Dynamic) | 55003 | 33333 | UDP | Pod udp-test:33333 |

**Load Balancing Mode**: FULLNAT (Full NAT) - Both source and destination addresses are translated

### 2.5 BGP Configuration Summary

#### BGP AS Numbers
- **LoxiLB instances (llb1/llb2)**: AS 64512
- **R1 (Quagga/FRR)**: AS 64511
- **K3s BIRD**: AS 64514

#### BGP Peering Relationships

**llb1 BGP Peers:**
- r1 (11.11.11.254) - AS 64511 (upstream)
- k3s BIRD (12.12.12.254) - AS 64514 (control plane)
- r2 (10.10.10.254) - AS 64512 (backend routing)

**llb2 BGP Peers:**
- r1 (11.11.11.254) - AS 64511 (upstream)
- k3s BIRD (12.12.12.254) - AS 64514 (control plane)
- r2 (10.10.10.254) - AS 64512 (backend routing)

**K3s BIRD BGP Peers:**
- llb1 (12.12.12.1) - AS 64512
- llb2 (12.12.12.2) - AS 64512

**R1 BGP Peers:**
- llb1 (11.11.11.1) - AS 64512
- llb2 (11.11.11.2) - AS 64512

---

## 3. Prerequisites

### 3.1 System Requirements

#### Host System
- **Operating System**: Ubuntu 20.04 LTS or 22.04 LTS
- **CPU**: Minimum 8 cores (for VM allocation)
- **Memory**: Minimum 20GB RAM (16GB for VM, 4GB for host)
- **Disk**: Minimum 50GB free space
- **Virtualization**: Hardware virtualization support (VT-x/AMD-V enabled)

#### Software Requirements
- **Vagrant**: Version 2.2.0 or higher
- **VirtualBox**: Version 6.0 or higher
- **Git**: For cloning LoxiLB repository
- **Docker**: Version 20.10 or higher (installed in VM)

### 3.2 Software Installation

#### Install Vagrant and VirtualBox

```bash
# Update package index
sudo apt-get update

# Install VirtualBox
sudo apt-get install -y virtualbox virtualbox-ext-pack

# Install Vagrant
wget -O- https://apt.releases.hashicorp.com/gpg | sudo gpg --dearmor -o /usr/share/keyrings/hashicorp-archive-keyring.gpg
echo "deb [signed-by=/usr/share/keyrings/hashicorp-archive-keyring.gpg] https://apt.releases.hashicorp.com $(lsb_release -cs) main" | sudo tee /etc/apt/sources.list.d/hashicorp.list
sudo apt-get update
sudo apt-get install -y vagrant

# Verify installations
vagrant --version
VBoxManage --version
```

**Expected Output:**
```
Vagrant 2.3.x
7.0.x...
```

#### Install Git

```bash
sudo apt-get install -y git

# Verify installation
git --version
```

**Expected Output:**
```
git version 2.x.x
```

### 3.3 Clone LoxiLB Repository

```bash
# Create workspace directory
mkdir -p ~/loxilb-testing
cd ~/loxilb-testing

# Clone LoxiLB repository with submodules
git clone --recurse-submodules https://github.com/loxilb-io/loxilb.git

# Navigate to scenario directory
cd loxilb/cicd/k3s-flannel

# Verify files exist
ls -la
```

**Expected Files:**
```
config.sh           - Main scenario launcher
config-k3s.sh       - K3s VM configuration script
validation.sh       - Validation wrapper
validation-k3s.sh   - Actual validation script
Vagrantfile         - VM definition
kube-loxilb.yml     - kube-loxilb operator manifest
nginx-svc-lb1.yml   - Nginx LoadBalancer service
udp-svc-lb.yml      - UDP LoadBalancer service
bird_config/        - BIRD BGP configuration
r1_config/          - R1 router BGP configuration
r2_config/          - R2 router BGP configuration (if exists)
keepalived_config1/ - Keepalived config for llb1
keepalived_config2/ - Keepalived config for llb2
```

### 3.4 Network Requirements

#### Vagrant Private Networks

Vagrant will automatically create private networks:
- **Network 1**: 192.168.80.0/24 - Primary management
- **Network 2**: 192.168.90.0/24 - Secondary management

These networks are created by VirtualBox and require no manual configuration.

#### Linux Bridge Support

Ensure your kernel supports Linux bridges (should be enabled by default):

```bash
# Check if bridge module is loaded
lsmod | grep bridge

# If not loaded, load it
sudo modprobe bridge

# Verify bridge-utils is available (will be installed in VM)
which brctl
```

---

## 4. Configuration Procedures

### 4.1 Scenario Deployment

#### Step 1: Start Vagrant VM

```bash
# From the k3s-flannel directory
cd ~/loxilb-testing/loxilb/cicd/k3s-flannel

# Launch VM (uses Ubuntu 20.04 by default)
./config.sh

# Or specify Ubuntu 22.04
./config.sh 1 22.04
```

**What Happens:**
1. Vagrant downloads the base box (first time only, ~1-2GB)
2. Creates a VM with 16GB RAM and 8 CPUs
3. Configures two private network interfaces
4. Provisions the VM by running `config-k3s.sh`

**Expected Output:**
```
Bringing machine 'k3s' up with 'virtualbox' provider...
==> k3s: Importing base box 'sysnet4admin/Ubuntu-k8s'...
==> k3s: Matching MAC address for NAT networking...
==> k3s: Setting the name of the VM: k3s-flannel_k3s_...
==> k3s: Configuring and enabling network interfaces...
==> k3s: Running provisioner: shell...
```

**Time Required**: 10-15 minutes (first run with box download)

#### Step 2: Automated Configuration Inside VM

The `config-k3s.sh` script runs automatically during VM provisioning and performs the following steps:

**2.1 Install Required Packages**

```bash
# Updates package index and installs dependencies
apt-get update
apt-get install -y software-properties-common docker-ce curl wget iperf bridge-utils net-tools bird2
```

**2.2 Clone LoxiLB Repository**

```bash
# Inside VM (/home/vagrant/)
git clone --recurse-submodules https://github.com/loxilb-io/loxilb.git
cd loxilb/cicd/k3s-flannel
```

**2.3 Spawn Docker Containers**

```bash
# LoxiLB instances with BGP and keepalived
spawn_docker_host --dock-type loxilb --dock-name llb1 --with-bgp yes --with-ka in
spawn_docker_host --dock-type loxilb --dock-name llb2 --with-bgp yes --with-ka in

# Backend endpoints
spawn_docker_host --dock-type host --dock-name ep1
spawn_docker_host --dock-type host --dock-name ep2
spawn_docker_host --dock-type host --dock-name ep3

# BGP routers
spawn_docker_host --dock-type host --dock-name r1 --with-bgp yes --bgp-config $(pwd)/r1_config
spawn_docker_host --dock-type host --dock-name r2 --with-bgp yes --bgp-config $(pwd)/r2_config

# Test client
spawn_docker_host --dock-type host --dock-name user
```

**Verification:**
```bash
# SSH into VM
vagrant ssh k3s

# Check running containers
sudo docker ps

# Expected output shows 8 containers: llb1, llb2, r1, r2, ep1, ep2, ep3, user
```

**2.4 Create Network Connections**

The script creates virtual ethernet connections between containers:

```bash
# Connect containers in sequence
connect_docker_hosts user r1
connect_docker_hosts r1 llb1
connect_docker_hosts r1 llb2
connect_docker_hosts llb1 r2
connect_docker_hosts llb2 r2
connect_docker_hosts r2 ep1
connect_docker_hosts r2 ep2
connect_docker_hosts r2 ep3
```

**Verification:**
```bash
# Check network namespaces
sudo ip netns list

# Expected output: llb1, llb2, r1, r2, ep1, ep2, ep3, user
```

**2.5 Create K3s to LoxiLB Bridge**

```bash
# Create veth pair for llb1
sudo ip link add ellb1sys type veth peer name esysllb1
sudo ip link set ellb1sys netns llb1
sudo ip -n llb1 link set ellb1sys up
sudo ip -n llb1 addr add 12.12.12.1/24 dev ellb1sys
sudo ip link set esysllb1 up

# Create veth pair for llb2
sudo ip link add ellb2sys type veth peer name esysllb2
sudo ip link set ellb2sys netns llb2
sudo ip -n llb2 link set ellb2sys up
sudo ip -n llb2 addr add 12.12.12.2/24 dev ellb2sys
sudo ip link set esysllb2 up

# Create bridge and connect veths
sudo brctl addbr k3sbr
sudo brctl addif k3sbr esysllb2
sudo brctl addif k3sbr esysllb1
sudo ip link set k3sbr up
sudo ip addr add 12.12.12.254/24 dev k3sbr
```

**Verification:**
```bash
# Check bridge configuration
sudo brctl show k3sbr

# Expected output:
# bridge name   bridge id           STP enabled interfaces
# k3sbr        8000.xxxxxxxxxxxx   no          esysllb1
#                                               esysllb2

# Test connectivity to LoxiLB instances
ping -c 3 12.12.12.1
ping -c 3 12.12.12.2
```

**2.6 Configure IP Addresses and VLANs**

The script configures all IP addresses and VLAN interfaces. Key configurations:

```bash
# User network
config_docker_host --host1 user --host2 r1 --ptype phy --addr 1.1.1.1/24 --gw 1.1.1.254
config_docker_host --host1 r1 --host2 user --ptype phy --addr 1.1.1.254/24

# Frontend network (VLAN 11) - R1 to LoxiLB
create_docker_host_vlan --host1 r1 --host2 llb1 --id 11 --ptype untagged
create_docker_host_vlan --host1 llb1 --host2 r1 --id 11 --ptype untagged
config_docker_host --host1 r1 --host2 llb1 --ptype vlan --id 11 --addr 11.11.11.254/24 --gw 11.11.11.11
config_docker_host --host1 llb1 --host2 r1 --ptype vlan --id 11 --addr 11.11.11.1/24

create_docker_host_vlan --host1 r1 --host2 llb2 --id 11 --ptype untagged
create_docker_host_vlan --host1 llb2 --host2 r1 --id 11 --ptype untagged
config_docker_host --host1 llb2 --host2 r1 --ptype vlan --id 11 --addr 11.11.11.2/24

# Backend network (VLAN 10) - LoxiLB to R2
create_docker_host_vlan --host1 llb1 --host2 r2 --id 10 --ptype untagged
config_docker_host --host1 llb1 --host2 r2 --ptype vlan --id 10 --addr 10.10.10.1/24

create_docker_host_vlan --host1 llb2 --host2 r2 --id 10 --ptype untagged
config_docker_host --host1 llb2 --host2 r2 --ptype vlan --id 10 --addr 10.10.10.2/24

create_docker_host_vlan --host1 r2 --host2 llb1 --id 10 --ptype untagged
create_docker_host_vlan --host1 r2 --host2 llb2 --id 10 --ptype untagged
config_docker_host --host1 r2 --host2 llb1 --ptype vlan --id 10 --addr 10.10.10.254/24

# Endpoint networks (VLANs 31, 32, 33)
# EP1 - VLAN 31
create_docker_host_vlan --host1 r2 --host2 ep1 --id 31 --ptype untagged
config_docker_host --host1 r2 --host2 ep1 --ptype vlan --id 31 --addr 31.31.31.254/24
create_docker_host_vlan --host1 ep1 --host2 r2 --id 31 --ptype untagged
config_docker_host --host1 ep1 --host2 r2 --ptype vlan --id 31 --addr 31.31.31.1/24 --gw 31.31.31.254

# EP2 - VLAN 32
create_docker_host_vlan --host1 r2 --host2 ep2 --id 32 --ptype untagged
config_docker_host --host1 r2 --host2 ep2 --ptype vlan --id 32 --addr 32.32.32.254/24
create_docker_host_vlan --host1 ep2 --host2 r2 --id 32 --ptype untagged
config_docker_host --host1 ep2 --host2 r2 --ptype vlan --id 32 --addr 32.32.32.1/24 --gw 32.32.32.254

# EP3 - VLAN 33
create_docker_host_vlan --host1 r2 --host2 ep3 --id 33 --ptype untagged
config_docker_host --host1 r2 --host2 ep3 --ptype vlan --id 33 --addr 33.33.33.254/24
create_docker_host_vlan --host1 ep3 --host2 r2 --id 33 --ptype untagged
config_docker_host --host1 ep3 --host2 r2 --ptype vlan --id 33 --addr 33.33.33.1/24 --gw 33.33.33.254
```

**Verification:**
```bash
# Check VLAN interfaces in llb1
sudo docker exec llb1 ip addr show

# Expected output includes: eth0, eth1, eth1.11, eth2.10, ellb1sys

# Check IP routing in r2
sudo docker exec r2 ip route

# Should show routes to all endpoint networks
```

**2.7 Configure Static Routes**

```bash
# Add route on r1 for service VIP (advertised via BGP)
sudo docker exec r1 ip route add 20.20.20.1/32 via 11.11.11.11
```

**2.8 Create Load Balancing Rules**

```bash
# Create LB rule on llb1 (automatically synced with llb2 via keepalived)
create_lb_rule llb1 20.20.20.1 --tcp=2020:8080 --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1 --mode=fullnat --bgp

# Create LB rule on llb2 (for HA)
create_lb_rule llb2 20.20.20.1 --tcp=2020:8080 --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1 --mode=fullnat --bgp
```

**Parameters Explained:**
- `20.20.20.1` - Virtual IP (VIP) for the service
- `--tcp=2020:8080` - Frontend port 2020 maps to backend port 8080
- `--endpoints=...` - Backend endpoint IPs with weight (1 = equal weight)
- `--mode=fullnat` - Full NAT mode (SNAT + DNAT)
- `--bgp` - Advertise VIP via BGP

**Verification:**
```bash
# Check LB rules on llb1
sudo docker exec llb1 loxicmd get lb -o wide

# Expected output:
# EXT IP        PORT  PROTO  SEL  OPER  MODE      ENDPOINTS
# 20.20.20.1    2020  tcp    rr   true  fullnat   31.31.31.1:1,32.32.32.1:1,33.33.33.1:1
```

**2.9 Wait for Keepalived Initialization**

```bash
# Wait 60 seconds for keepalived VRRP election
sleep 60
```

**Verification:**
```bash
# Check keepalived status on llb1 (should be MASTER)
sudo docker exec llb1 loxicmd get ha

# Expected output shows one instance as MASTER, one as BACKUP
```

#### Step 3: Install K3s

**3.1 K3s Installation (Inside VM)**

```bash
# Install K3s with external cloud controller
curl -sfL https://get.k3s.io | \
  INSTALL_K3S_EXEC="server --disable traefik --disable servicelb --disable-cloud-controller --kubelet-arg cloud-provider=external" \
  K3S_KUBECONFIG_MODE="644" \
  sh -

# Wait for K3s to be ready
sleep 10
```

**Parameters Explained:**
- `--disable traefik` - Disable built-in ingress controller
- `--disable servicelb` - Disable default service load balancer (we use LoxiLB)
- `--disable-cloud-controller` - Disable default cloud controller
- `--kubelet-arg cloud-provider=external` - Enable external cloud provider (loxi-ccm)
- `K3S_KUBECONFIG_MODE="644"` - Make kubeconfig readable by all users

**3.2 Configure Kubectl Access**

```bash
# kubeconfig is automatically created at /etc/rancher/k3s/k3s.yaml
export KUBECONFIG=/etc/rancher/k3s/k3s.yaml

# Verify kubectl works
kubectl get nodes

# Expected output:
# NAME   STATUS   ROLES                  AGE   VERSION
# k3s    Ready    control-plane,master   1m    v1.28.x+k3s1
```

**3.3 Remove Node Taints**

```bash
# Remove cloud provider taint (if present)
kubectl taint nodes --all node.cloudprovider.kubernetes.io/uninitialized=false:NoSchedule-

# Expected output:
# node/k3s untainted
# OR
# error: taint "node.cloudprovider.kubernetes.io/uninitialized:NoSchedule" not found
```

**3.4 Install loxi-ccm (LoxiLB Cloud Controller Manager)**

```bash
# Install loxi-ccm for K3s
kubectl apply -f https://github.com/loxilb-io/loxi-ccm/raw/master/manifests/loxi-ccm-k3s.yaml

# Verify loxi-ccm is running
kubectl get pods -n kube-system | grep loxi-ccm

# Expected output:
# loxi-ccm-xxxxx   1/1   Running   0   30s
```

**What is loxi-ccm?**
- Cloud Controller Manager for LoxiLB
- Watches Kubernetes Service resources
- Communicates with kube-loxilb to provision load balancers
- Handles node lifecycle events

#### Step 4: Configure BGP Routing

**4.1 Install BIRD2 on K3s Node**

```bash
# Install BIRD2 routing daemon
sudo apt-get update
sudo apt-get install -y bird2

# Verify installation
bird --version

# Expected output:
# BIRD version 2.x.x
```

**4.2 Configure BIRD2**

```bash
# Copy BIRD configuration from scenario
sudo cp -f bird_config/bird.conf /etc/bird/bird.conf

# Create log file
sudo touch /var/log/bird.log
sudo chown bird:bird /var/log/bird.log

# Restart BIRD
sudo systemctl restart bird

# Check BIRD status
sudo systemctl status bird

# Expected output:
# ● bird.service - BIRD Internet Routing Daemon
#   Loaded: loaded...
#   Active: active (running)...
```

**BIRD Configuration Details** (`bird.conf`):

```
# Router ID (K3s node IP on k3sbr)
router id 12.12.12.254;

# BGP peer to llb1 (AS 64512)
protocol bgp llb1 {
  local 12.12.12.254 as 64514;
  neighbor 12.12.12.1 as 64512;

  ipv4 {
    import filter import_my_routes;  # Accept routes except default
    export all;                       # Advertise all local routes
  };
}

# BGP peer to llb2 (AS 64512)
protocol bgp llb2 {
  local 12.12.12.254 as 64514;
  neighbor 12.12.12.2 as 64512;

  ipv4 {
    import filter import_my_routes;
    export all;
  };
}

# Filter to reject default route
filter import_my_routes {
  if (net = 0.0.0.0/0) then {
    reject;
  }
  accept;
}
```

**Verification:**
```bash
# Check BIRD BGP sessions
sudo birdc show protocols

# Expected output:
# BIRD 2.x.x ready.
# Name       Proto      Table      State  Since         Info
# llb1       BGP        ---        up     13:45:23.123  Established
# llb2       BGP        ---        up     13:45:24.456  Established

# Check learned routes from LoxiLB
sudo birdc show route protocol llb1

# Should show routes advertised by LoxiLB (e.g., service VIPs)
```

**4.3 Verify BGP on R1**

R1 uses Quagga/FRR BGP, configured during container spawn.

**R1 BGP Configuration** (`r1_config/bgpd.conf`):

```
router bgp 64511
bgp router-id 11.11.11.254
neighbor 11.11.11.1 remote-as 64512  # llb1
neighbor 11.11.11.2 remote-as 64512  # llb2
redistribute kernel
redistribute connected
```

**Verification:**
```bash
# Check BGP status on r1
sudo docker exec r1 vtysh -c "show bgp summary"

# Expected output:
# BGP router identifier 11.11.11.254, local AS number 64511
# Neighbor        V    AS   MsgRcvd MsgSent   Up/Down State
# 11.11.11.1      4 64512        xx      xx   00:xx:xx Established
# 11.11.11.2      4 64512        xx      xx   00:xx:xx Established

# Check learned routes
sudo docker exec r1 vtysh -c "show ip route bgp"

# Should show VIPs learned from LoxiLB
```

**4.4 Verify BGP on LoxiLB Instances**

```bash
# Check BGP neighbors on llb1
sudo docker exec llb1 gobgp neighbor

# Expected output:
# Peer          AS  Up/Down State       |#Received  Accepted
# 11.11.11.254  64511  xx:xx:xx Establ      x         x
# 12.12.12.254  64514  xx:xx:xx Establ      x         x
# 10.10.10.254  64512  xx:xx:xx Establ      x         x

# Check advertised routes from llb1
sudo docker exec llb1 gobgp global rib -a ipv4

# Should show VIPs being advertised (20.20.20.1, etc.)
```

#### Step 5: Deploy Kubernetes Services

**5.1 Wait for Cluster Readiness**

```bash
# Wait for all system pods to be ready
kubectl wait --for=condition=Ready pods --all -n kube-system --timeout=300s

# Verify all pods are running
kubectl get pods -A

# Expected output: All pods in Running state
# kube-system   coredns-xxx                        1/1   Running
# kube-system   local-path-provisioner-xxx         1/1   Running
# kube-system   loxi-ccm-xxx                       1/1   Running
# kube-system   metrics-server-xxx                 1/1   Running
```

**5.2 Deploy kube-loxilb Operator**

```bash
# Apply kube-loxilb manifest
kubectl apply -f kube-loxilb.yml

# Wait for deployment to be ready
sleep 15

# Verify kube-loxilb is running
kubectl get pods -n kube-system | grep kube-loxilb

# Expected output:
# kube-loxilb-xxxxx   1/1   Running   0   20s
```

**kube-loxilb Configuration** (from `kube-loxilb.yml`):

```yaml
args:
  - --loxiURL=http://12.12.12.1:11111,http://12.12.12.2:11111  # LoxiLB API endpoints
  - --cidrPools=defaultPool=123.123.123.1/24                    # IP pool for LoadBalancer services
  - --setBGP=64512                                               # BGP AS number for LoxiLB
  - --extBGPPeers=10.10.10.254:64512,12.12.12.254:64514,11.11.11.254:64511  # External BGP peers
```

**Verification:**
```bash
# Check kube-loxilb logs
kubectl logs -n kube-system deployment/kube-loxilb

# Should show successful connection to LoxiLB instances:
# Successfully connected to loxilb at http://12.12.12.1:11111
# Successfully connected to loxilb at http://12.12.12.2:11111
```

**5.3 Deploy Nginx LoadBalancer Service**

```bash
# Deploy nginx pod and LoadBalancer service
kubectl apply -f nginx-svc-lb1.yml

# Wait for service to be provisioned
sleep 10

# Check service status
kubectl get svc nginx-lb1

# Expected output:
# NAME        TYPE           CLUSTER-IP      EXTERNAL-IP      PORT(S)          AGE
# nginx-lb1   LoadBalancer   10.43.x.x       11-11-11-11      55002:xxxxx/TCP  15s
```

**Service Configuration** (from `nginx-svc-lb1.yml`):

```yaml
apiVersion: v1
kind: Service
metadata:
  name: nginx-lb1
  annotations:
    loxilb.io/staticIP: "11.11.11.11"     # Request specific IP
    loxilb.io/lbmode: "fullnat"           # Use FULLNAT mode
spec:
  externalTrafficPolicy: Local             # Preserve client IP visibility
  loadBalancerClass: loxilb.io/loxilb     # Use LoxiLB as load balancer
  selector:
    what: nginx-test
  ports:
    - port: 55002
      targetPort: 80
  type: LoadBalancer
```

**Verification:**
```bash
# Check pod is running
kubectl get pods nginx-test

# Expected output:
# NAME         READY   STATUS    RESTARTS   AGE
# nginx-test   1/1     Running   0          20s

# Verify load balancer rule was created on LoxiLB
sudo docker exec llb1 loxicmd get lb | grep 11.11.11.11

# Expected output shows rule with nginx pod IP as endpoint
```

**5.4 Deploy UDP LoadBalancer Service**

```bash
# Deploy UDP echo service
kubectl apply -f udp-svc-lb.yml

# Wait for service to be provisioned
sleep 30

# Check service status
kubectl get svc udp-lb1

# Expected output:
# NAME      TYPE           CLUSTER-IP      EXTERNAL-IP      PORT(S)           AGE
# udp-lb1   LoadBalancer   10.43.x.x       123-123-123-x    55003:xxxxx/UDP   35s
```

**Service Configuration** (from `udp-svc-lb.yml`):

```yaml
apiVersion: v1
kind: Service
metadata:
  name: udp-lb1
  annotations:
    loxilb.io/liveness: "yes"             # Enable liveness checks
    loxilb.io/lbmode: "fullnat"           # Use FULLNAT mode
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

**Verification:**
```bash
# Check UDP pod is running
kubectl get pods udp-test

# Expected output:
# NAME       READY   STATUS    RESTARTS   AGE
# udp-test   1/1     Running   0          40s

# Verify UDP LB rule on LoxiLB
sudo docker exec llb1 loxicmd get lb | grep udp

# Should show UDP rule with service IP from pool
```

### 4.2 Manual Verification Commands

After deployment completes, you can verify the configuration manually:

```bash
# SSH into VM
vagrant ssh k3s

# Check all Docker containers are running
sudo docker ps --format "table {{.Names}}\t{{.Status}}\t{{.Ports}}"

# Check Kubernetes services
kubectl get svc --all-namespaces

# Check kube-loxilb logs for service creation
kubectl logs -n kube-system deployment/kube-loxilb --tail=50

# Check LoxiLB status on both instances
sudo docker exec llb1 loxicmd get lb -o wide
sudo docker exec llb2 loxicmd get lb -o wide

# Check keepalived HA status
sudo docker exec llb1 loxicmd get ha
sudo docker exec llb2 loxicmd get ha

# Check BGP sessions on K3s node
sudo birdc show protocols all llb1

# Check BGP routes learned
sudo birdc show route protocol llb1
sudo birdc show route protocol llb2
```

---

## 5. Verification Steps

### 5.1 Automated Validation

The scenario includes automated validation that runs after deployment:

```bash
# From host machine (outside VM)
cd ~/loxilb-testing/loxilb/cicd/k3s-flannel

# Run validation
./validation.sh

# This executes validation-k3s.sh inside the VM
```

### 5.2 Manual Service Testing

#### Test 1: TCP LoadBalancer (Nginx) Service

```bash
# SSH into VM
vagrant ssh k3s

# Get the external IP assigned to nginx-lb1
export NGINX_VIP=$(kubectl get svc nginx-lb1 -o jsonpath='{.status.loadBalancer.ingress[0].ip}' | tr '-' '.')

echo "Nginx VIP: $NGINX_VIP"

# Test from user container (client)
sudo docker exec user curl -s --connect-timeout 10 http://$NGINX_VIP:55002

# Expected output:
# <!DOCTYPE html>
# <html>
# <head>
# <title>Welcome to nginx!</title>
# ...
```

**Success Criteria:**
- ✅ Receives complete nginx welcome page HTML
- ✅ Response time < 1 second
- ✅ No connection errors

**What This Tests:**
- BGP route advertisement from LoxiLB to R1
- Static route on R1 forwarding to LoxiLB VIP
- LoxiLB load balancing to Kubernetes pod
- Return traffic through NAT
- Full end-to-end connectivity

#### Test 2: UDP LoadBalancer Service

```bash
# Get UDP service external IP
export UDP_VIP=$(kubectl get svc udp-lb1 -o jsonpath='{.status.loadBalancer.ingress[0].ip}' | tr '-' '.')

echo "UDP VIP: $UDP_VIP"

# Test UDP echo service from user container
sudo docker exec user timeout 30 /vagrant/../common/udp_client $UDP_VIP 55003

# Expected output:
# Client: Hello
# Server: Hello
```

**Success Criteria:**
- ✅ Receives echo response from server
- ✅ UDP packets successfully traversed load balancer
- ✅ No packet loss

**What This Tests:**
- UDP load balancing functionality
- Stateless UDP connection tracking
- UDP NAT behavior
- Liveness probes for UDP (if configured)

#### Test 3: Load Balancing Distribution (Extended Test)

```bash
# Test load distribution across requests
for i in {1..100}; do
  sudo docker exec user curl -s http://$NGINX_VIP:55002 -o /dev/null
done

# Check endpoint statistics on LoxiLB
sudo docker exec llb1 loxicmd get lb -o wide

# Expected output shows hit counts distributed across endpoints
```

#### Test 4: High Availability Failover Test

**4.1 Check Initial HA Status**

```bash
# Check which LoxiLB instance is MASTER
sudo docker exec llb1 loxicmd get ha
sudo docker exec llb2 loxicmd get ha

# Expected output:
# Instance   State   VIP              Priority
# inst1      MASTER  11.11.11.11      100
```

**4.2 Simulate Master Failure**

```bash
# Stop keepalived on current master (assuming llb1 is master)
sudo docker exec llb1 pkill keepalived

# Wait for VRRP election (3-5 seconds)
sleep 5

# Check new HA status
sudo docker exec llb1 loxicmd get ha
sudo docker exec llb2 loxicmd get ha

# Expected: llb2 is now MASTER
```

**4.3 Verify Service Continuity During Failover**

```bash
# Test service availability during failover
# Run this in parallel with the keepalived stop above
while true; do
  sudo docker exec user curl -s --connect-timeout 2 http://$NGINX_VIP:55002 -o /dev/null && echo "Success" || echo "Failed"
  sleep 1
done

# Expected: 1-2 failures during failover, then success continues
```

**4.4 Restore Master**

```bash
# Restart keepalived on original master
sudo docker exec llb1 /etc/init.d/keepalived start

# Wait for stabilization
sleep 10

# Check final HA state
sudo docker exec llb1 loxicmd get ha
sudo docker exec llb2 loxicmd get ha

# May remain on llb2 or return to llb1 depending on priority configuration
```

**Success Criteria:**
- ✅ Failover completes within 5 seconds
- ✅ Service experiences < 3 seconds downtime
- ✅ BGP routes updated automatically
- ✅ New master takes over VIP

### 5.3 BGP Routing Verification

#### Verify BGP Sessions

```bash
# Check BGP on K3s node (BIRD)
sudo birdc show protocols all

# Expected output:
# llb1     BGP      ---        up     ...  Established
# llb2     BGP      ---        up     ...  Established

# Check learned routes
sudo birdc show route

# Should show VIPs advertised by LoxiLB
```

#### Verify BGP on LoxiLB

```bash
# Check BGP neighbors on llb1
sudo docker exec llb1 gobgp neighbor

# Expected output shows 3 neighbors in Established state:
# Peer          AS  Up/Down State       |#Received  Accepted
# 11.11.11.254  64511  xx:xx:xx Establ      x         x     (R1)
# 12.12.12.254  64514  xx:xx:xx Establ      x         x     (K3s BIRD)
# 10.10.10.254  64512  xx:xx:xx Establ      x         x     (R2)

# Check advertised routes
sudo docker exec llb1 gobgp global rib -a ipv4

# Should include service VIPs (11.11.11.11, 123.123.123.x)
```

#### Verify BGP on R1

```bash
# Check BGP summary on r1
sudo docker exec r1 vtysh -c "show bgp summary"

# Expected output shows llb1 and llb2 as Established

# Check received routes
sudo docker exec r1 vtysh -c "show ip route bgp"

# Should show VIPs with next-hop pointing to LoxiLB instances
```

### 5.4 Kubernetes Integration Verification

```bash
# Check all services have external IPs assigned
kubectl get svc --all-namespaces -o wide | grep LoadBalancer

# Check kube-loxilb operator logs for any errors
kubectl logs -n kube-system deployment/kube-loxilb --tail=100

# Verify loxi-ccm is healthy
kubectl get pods -n kube-system -l app=loxi-ccm

# Check for any events related to service provisioning
kubectl get events --sort-by='.lastTimestamp' | grep -i loadbalancer
```

### 5.5 Network Connectivity Tests

#### Test 1: Container-to-Container Connectivity

```bash
# Test user to r1
sudo docker exec user ping -c 3 1.1.1.254

# Test llb1 to r1 (VLAN 11)
sudo docker exec llb1 ping -c 3 11.11.11.254

# Test llb1 to r2 (VLAN 10)
sudo docker exec llb1 ping -c 3 10.10.10.254

# Test r2 to endpoints
sudo docker exec r2 ping -c 3 31.31.31.1
sudo docker exec r2 ping -c 3 32.32.32.1
sudo docker exec r2 ping -c 3 33.33.33.1

# All should succeed with 0% packet loss
```

#### Test 2: K3s to LoxiLB Connectivity

```bash
# From K3s node to llb1
ping -c 3 12.12.12.1

# From K3s node to llb2
ping -c 3 12.12.12.2

# Test LoxiLB API connectivity
curl -s http://12.12.12.1:11111/netlox/v1/config/loadbalancer/all | jq

# Should return JSON array of load balancer rules
```

### 5.6 Performance Testing (Optional)

#### HTTP Load Test

```bash
# Install Apache Bench (ab) in user container
sudo docker exec -it user bash
apt-get update && apt-get install -y apache2-utils

# Run load test
ab -n 10000 -c 100 http://$NGINX_VIP:55002/

# Expected output:
# Requests per second: >1000
# Failed requests: 0
```

#### UDP Throughput Test

```bash
# Use iperf for UDP testing
# On server side (in one of the pods):
kubectl exec -it udp-test -- iperf3 -s -p 33333

# On client side (from user container):
sudo docker exec user iperf3 -c $UDP_VIP -u -p 55003 -b 100M -t 30

# Check throughput and packet loss
```

---

## 6. Troubleshooting

### 6.1 Common Issues and Solutions

#### Issue 1: Vagrant VM Fails to Start

**Symptoms:**
- Error: "VT-x is disabled in BIOS"
- Error: "Vagrant failed to initialize at a very early stage"

**Diagnosis:**
```bash
# Check virtualization support
egrep -c '(vmx|svm)' /proc/cpuinfo

# Should return > 0
```

**Solution:**
1. Enable VT-x/AMD-V in BIOS
2. Verify VirtualBox is installed correctly:
   ```bash
   vboxmanage --version
   ```
3. Try restarting VirtualBox service:
   ```bash
   sudo systemctl restart vboxdrv
   ```

#### Issue 2: Docker Containers Not Starting

**Symptoms:**
- "Error response from daemon: Conflict. The container name is already in use"
- Containers exit immediately after starting

**Diagnosis:**
```bash
# Check container status
vagrant ssh k3s
sudo docker ps -a

# Check container logs
sudo docker logs llb1
```

**Solution:**
```bash
# Remove existing containers and restart
cd /home/vagrant/loxilb/cicd/k3s-flannel

# Clean up
sudo ./rmconfig-k3s.sh

# Restart configuration
sudo ./config-k3s.sh
```

#### Issue 3: K3s Services Not Getting External IPs

**Symptoms:**
- `kubectl get svc` shows `<pending>` for EXTERNAL-IP
- Service remains in pending state for > 2 minutes

**Diagnosis:**
```bash
# Check kube-loxilb pod status
kubectl get pods -n kube-system | grep kube-loxilb

# Check kube-loxilb logs for errors
kubectl logs -n kube-system deployment/kube-loxilb

# Check loxi-ccm status
kubectl get pods -n kube-system | grep loxi-ccm
kubectl logs -n kube-system deployment/loxi-ccm
```

**Common Causes:**
1. **kube-loxilb cannot connect to LoxiLB:**
   ```bash
   # Test connectivity from K3s to LoxiLB
   curl http://12.12.12.1:11111/netlox/v1/config/loadbalancer/all

   # Should return JSON, not connection refused
   ```

   **Solution:**
   - Verify bridge k3sbr is configured: `brctl show k3sbr`
   - Verify IPs on LoxiLB: `sudo docker exec llb1 ip addr show ellb1sys`
   - Restart kube-loxilb: `kubectl delete pod -n kube-system -l app=loxilb`

2. **IP pool exhausted:**
   ```bash
   # Check kube-loxilb configuration
   kubectl get deployment -n kube-system kube-loxilb -o yaml | grep cidrPools

   # Should show: --cidrPools=defaultPool=123.123.123.1/24
   ```

   **Solution:**
   - Expand CIDR pool in kube-loxilb.yml
   - Delete and recreate services to get new IPs

3. **Service annotation errors:**
   ```yaml
   # Incorrect:
   loxilb.io/staticIP: 11.11.11.11  # Wrong format

   # Correct:
   loxilb.io/staticIP: "11.11.11.11"  # Must be string
   ```

#### Issue 4: BGP Sessions Not Establishing

**Symptoms:**
- BGP neighbor state shows "Connect" or "Active" instead of "Established"
- Routes not being advertised/received

**Diagnosis:**
```bash
# Check BGP status on K3s node
sudo birdc show protocols all

# Check BIRD configuration
sudo cat /etc/bird/bird.conf | grep -A 10 "protocol bgp"

# Check BGP on LoxiLB
sudo docker exec llb1 gobgp neighbor

# Check connectivity
ping -c 3 12.12.12.1
```

**Common Causes:**

1. **Wrong AS numbers:**
   ```bash
   # Verify AS numbers match configuration
   # K3s BIRD: AS 64514
   # LoxiLB: AS 64512
   # R1: AS 64511

   sudo birdc show protocols all llb1 | grep "Local AS"
   ```

   **Solution:**
   - Fix AS numbers in /etc/bird/bird.conf
   - Restart BIRD: `sudo systemctl restart bird`

2. **Firewall blocking BGP (TCP 179):**
   ```bash
   # Check if BGP port is accessible
   sudo docker exec llb1 nc -zv 12.12.12.254 179
   ```

   **Solution:**
   - Disable firewall or allow BGP: `sudo ufw allow 179/tcp`

3. **BIRD not running:**
   ```bash
   sudo systemctl status bird
   ```

   **Solution:**
   ```bash
   sudo systemctl restart bird
   sudo systemctl enable bird
   ```

#### Issue 5: Service Traffic Not Working

**Symptoms:**
- curl to service VIP times out or connection refused
- BGP is up, service has EXTERNAL-IP, but no response

**Diagnosis:**
```bash
# Step 1: Verify LB rule exists
sudo docker exec llb1 loxicmd get lb | grep $VIP

# Step 2: Check endpoints are healthy
sudo docker exec llb1 loxicmd get ep

# Step 3: Verify BGP route advertisement
sudo birdc show route protocol llb1 | grep $VIP

# Step 4: Check route on r1
sudo docker exec r1 ip route | grep $VIP

# Step 5: Test from user container
sudo docker exec user curl -v http://$VIP:55002
```

**Common Causes:**

1. **Pods not ready:**
   ```bash
   kubectl get pods -o wide

   # Check pod logs
   kubectl logs nginx-test
   ```

   **Solution:**
   - Wait for pods to reach Running state
   - Check for image pull errors: `kubectl describe pod nginx-test`

2. **LB rule not created:**
   ```bash
   # Verify rule on both LoxiLB instances
   sudo docker exec llb1 loxicmd get lb -o wide
   sudo docker exec llb2 loxicmd get lb -o wide
   ```

   **Solution:**
   ```bash
   # Manually create rule if missing
   sudo docker exec llb1 loxicmd create lb 11.11.11.11 --tcp=55002:80 \
     --endpoints=<pod-ip>:80 --mode=fullnat
   ```

3. **Wrong endpoint IPs:**
   ```bash
   # Get actual pod IPs
   kubectl get pods -o wide

   # Compare with LoxiLB endpoints
   sudo docker exec llb1 loxicmd get lb -o wide
   ```

   **Solution:**
   - Delete and recreate service to refresh endpoints

4. **Return traffic path issues:**
   ```bash
   # Check NAT state on LoxiLB
   sudo docker exec llb1 loxicmd get ct

   # Verify r2 can route to pod network
   sudo docker exec r2 ip route
   ```

#### Issue 6: High Availability Not Working

**Symptoms:**
- Both instances show MASTER or both show BACKUP
- Failover does not occur when master stops
- VIP not responding during failover

**Diagnosis:**
```bash
# Check keepalived status
sudo docker exec llb1 loxicmd get ha
sudo docker exec llb2 loxicmd get ha

# Check keepalived process
sudo docker exec llb1 ps aux | grep keepalived
sudo docker exec llb2 ps aux | grep keepalived

# Check BFD session (used for failover detection)
sudo docker exec llb1 loxicmd get bfd
```

**Solution:**

1. **Keepalived not running:**
   ```bash
   sudo docker exec llb1 /etc/init.d/keepalived start
   sudo docker exec llb2 /etc/init.d/keepalived start
   ```

2. **Priority conflict:**
   Check keepalived configuration and ensure different priorities:
   ```bash
   # llb1 should have higher priority (e.g., 100)
   # llb2 should have lower priority (e.g., 90)
   ```

3. **Network connectivity issues:**
   ```bash
   # Verify llb1 and llb2 can communicate
   sudo docker exec llb1 ping -c 3 10.10.10.2
   sudo docker exec llb2 ping -c 3 10.10.10.1
   ```

### 6.2 Debug Commands Reference

#### Container and Network Information

```bash
# List all containers
sudo docker ps -a

# Check container network namespaces
sudo ip netns list

# Check interfaces in container
sudo docker exec <container> ip addr show

# Check routes in container
sudo docker exec <container> ip route

# Check bridge configuration
sudo brctl show

# Check VLAN interfaces
sudo docker exec llb1 ip -d link show | grep vlan
```

#### LoxiLB Debug Commands

```bash
# Get all load balancer rules
sudo docker exec llb1 loxicmd get lb -o wide

# Get endpoints
sudo docker exec llb1 loxicmd get ep -o wide

# Get connection tracking table
sudo docker exec llb1 loxicmd get ct

# Get HA status and configuration
sudo docker exec llb1 loxicmd get ha

# Get BFD sessions
sudo docker exec llb1 loxicmd get bfd

# Get BGP information
sudo docker exec llb1 gobgp neighbor
sudo docker exec llb1 gobgp global rib -a ipv4

# Check loxilb service status
sudo docker exec llb1 ps aux | grep loxilb
```

#### Kubernetes Debug Commands

```bash
# Get all resources in all namespaces
kubectl get all -A

# Describe service for events
kubectl describe svc nginx-lb1

# Check service endpoints
kubectl get endpoints nginx-lb1

# Get pod IPs
kubectl get pods -o wide

# Check kube-loxilb configuration
kubectl get cm -n kube-system kube-loxilb -o yaml

# View operator logs
kubectl logs -n kube-system deployment/kube-loxilb --tail=200 -f
```

#### BGP Debug Commands

```bash
# BIRD (K3s node)
sudo birdc show protocols all
sudo birdc show route all
sudo birdc show route protocol llb1
sudo birdc configure check  # Verify config syntax
sudo systemctl restart bird

# Quagga/FRR (R1)
sudo docker exec r1 vtysh -c "show bgp summary"
sudo docker exec r1 vtysh -c "show ip bgp"
sudo docker exec r1 vtysh -c "show ip bgp neighbors"
sudo docker exec r1 vtysh -c "show ip route bgp"

# GoBGP (LoxiLB)
sudo docker exec llb1 gobgp neighbor
sudo docker exec llb1 gobgp neighbor <peer-ip>
sudo docker exec llb1 gobgp global rib -a ipv4
sudo docker exec llb1 gobgp global rib add <prefix>
```

#### Packet Capture

```bash
# Capture traffic on K3s bridge
sudo tcpdump -i k3sbr -n

# Capture BGP traffic
sudo tcpdump -i any port 179 -n -v

# Capture on LoxiLB interface
sudo docker exec llb1 tcpdump -i ellb1sys -n

# Capture on specific VLAN
sudo docker exec llb1 tcpdump -i eth1.11 -n

# Capture service traffic
sudo tcpdump -i any host 11.11.11.11 -n -v
```

### 6.3 Recovery Procedures

#### Full Scenario Reset

```bash
# From host machine
cd ~/loxilb-testing/loxilb/cicd/k3s-flannel

# Destroy VM completely
vagrant destroy -f

# Remove any cached state
rm -rf .vagrant/

# Start fresh
./config.sh
```

#### Restart Services Without Full Reset

```bash
# SSH into VM
vagrant ssh k3s

# Restart Docker containers
cd /home/vagrant/loxilb/cicd/k3s-flannel
sudo ./rmconfig-k3s.sh  # Remove containers
sudo ./config-k3s.sh    # Recreate containers (will skip K3s install)

# Or restart individual containers
sudo docker restart llb1
sudo docker restart llb2

# Restart K3s
sudo systemctl restart k3s

# Restart BIRD
sudo systemctl restart bird
```

#### Reset Kubernetes Services

```bash
# Delete services
kubectl delete -f nginx-svc-lb1.yml
kubectl delete -f udp-svc-lb.yml

# Wait for cleanup
sleep 10

# Recreate services
kubectl apply -f nginx-svc-lb1.yml
kubectl apply -f udp-svc-lb.yml
```

---

## 7. Advanced Configuration

### 7.1 Customizing Service Configuration

#### Static IP Allocation

By default, nginx-lb1 uses a static IP. To change it:

```yaml
# Edit nginx-svc-lb1.yml
metadata:
  annotations:
    loxilb.io/staticIP: "11.11.11.20"  # Change to desired IP
```

**Important:** Ensure the IP is:
- Within the BGP advertised range
- Not conflicting with other services
- Reachable via configured routes

#### Load Balancing Mode

LoxiLB supports multiple load balancing modes:

```yaml
metadata:
  annotations:
    loxilb.io/lbmode: "fullnat"  # Full NAT (default)
    # OR
    loxilb.io/lbmode: "onearm"   # One-arm mode (Direct Server Return)
    # OR
    loxilb.io/lbmode: "default"  # Standard NAT
```

**Mode Comparison:**

| Mode | SNAT | DNAT | Return Path | Use Case |
|------|------|------|-------------|----------|
| fullnat | Yes | Yes | Via LoxiLB | External clients, different networks |
| onearm | No | Yes | Direct to client | Same L2 domain, preserves client IP |
| default | Yes | Yes | Asymmetric | Standard configurations |

#### Session Affinity

Enable client IP-based session persistence:

```yaml
metadata:
  annotations:
    loxilb.io/probetype: "none"          # Disable probes for static affinity
    loxilb.io/sessionAffinity: "client"  # Client IP affinity
    loxilb.io/timeout: "3600"            # Session timeout (seconds)
```

#### Health Checks

Configure endpoint health monitoring:

```yaml
metadata:
  annotations:
    loxilb.io/liveness: "yes"            # Enable liveness probes
    loxilb.io/livenessProbeType: "http"  # HTTP, TCP, or UDP
    loxilb.io/livenessProbePort: "80"    # Port to probe
    loxilb.io/livenessPath: "/health"    # HTTP path
    loxilb.io/livenessInterval: "10"     # Probe interval (seconds)
    loxilb.io/livenessTimeout: "5"       # Probe timeout (seconds)
    loxilb.io/livenessRetries: "3"       # Retries before marking down
```

### 7.2 BGP Configuration Customization

#### Adding More BGP Peers

To add additional upstream routers:

**On LoxiLB (GoBGP):**

```bash
# Add new neighbor dynamically
sudo docker exec llb1 gobgp neighbor add <peer-ip> as <peer-asn>

# Or edit configuration and restart
sudo docker exec llb1 vi /etc/gobgp/gobgpd.conf
sudo docker restart llb1
```

**On K3s Node (BIRD):**

Edit `/etc/bird/bird.conf`:

```
protocol bgp newpeer {
  local 12.12.12.254 as 64514;
  neighbor <peer-ip> as <peer-asn>;

  ipv4 {
    import filter import_my_routes;
    export all;
  };
}
```

Reload BIRD:
```bash
sudo birdc configure
```

#### BGP Route Filtering

Add filters to control which routes are advertised:

**BIRD Configuration:**

```
# Only advertise specific prefixes
filter export_lb_routes {
  if (net ~ 123.123.123.0/24) then accept;
  if (net ~ 20.20.20.0/24) then accept;
  reject;
}

protocol bgp llb1 {
  ...
  ipv4 {
    import filter import_my_routes;
    export filter export_lb_routes;  # Use custom filter
  };
}
```

#### BGP Communities

Tag routes with BGP communities:

```bash
# On LoxiLB with GoBGP
sudo docker exec llb1 gobgp global rib add 20.20.20.1/32 \
  nexthop 11.11.11.1 \
  community 64512:100
```

### 7.3 High Availability Tuning

#### Keepalived Configuration

Adjust failover behavior by modifying keepalived configuration:

```bash
# Access keepalived config on llb1
sudo docker exec -it llb1 vi /etc/keepalived/keepalived.conf
```

**Key Parameters:**

```
vrrp_instance VI_1 {
    state MASTER              # Initial state
    interface eth1            # VRRP interface
    virtual_router_id 51      # Must match across instances
    priority 100              # Higher = preferred master (llb2 should be < 100)
    advert_int 1              # Advertisement interval (seconds)

    authentication {
        auth_type PASS
        auth_pass <password>  # Must match across instances
    }

    virtual_ipaddress {
        11.11.11.11/24        # VIP
    }
}
```

#### BFD Configuration

BFD provides faster failure detection than VRRP:

```bash
# Configure BFD session
sudo docker exec llb1 loxicmd create bfd <peer-ip> --interval=300 --multiplier=3

# Check BFD status
sudo docker exec llb1 loxicmd get bfd
```

**BFD Parameters:**
- **interval**: Packet interval in milliseconds (100-1000ms)
- **multiplier**: Detection multiplier (3-10)
- **Failure detection time** = interval × multiplier

### 7.4 Multi-Cluster Configuration

To extend this scenario for multi-cluster:

1. **Add More K3s Clusters:**
   - Deploy additional VMs with K3s
   - Connect to same LoxiLB instances via bridge
   - Configure unique CIDR pools per cluster

2. **Configure kube-loxilb for Each Cluster:**

```yaml
# Cluster 1
args:
  - --loxiURL=http://12.12.12.1:11111,http://12.12.12.2:11111
  - --cidrPools=cluster1Pool=123.123.123.0/26  # 64 IPs

# Cluster 2
args:
  - --loxiURL=http://12.12.12.1:11111,http://12.12.12.2:11111
  - --cidrPools=cluster2Pool=123.123.123.64/26  # Next 64 IPs
```

3. **BGP Route Aggregation:**

Configure route summarization on LoxiLB to advertise aggregated prefixes:

```bash
sudo docker exec llb1 gobgp global rib add 123.123.123.0/24 nexthop 0.0.0.0
```

### 7.5 Security Hardening

#### TLS for LoxiLB API

Secure communication between kube-loxilb and LoxiLB:

```bash
# Generate certificates
openssl req -x509 -newkey rsa:4096 -keyout loxilb-key.pem -out loxilb-cert.pem -days 365 -nodes

# Configure LoxiLB to use TLS
sudo docker exec llb1 vi /etc/loxilb/loxilb.conf
```

Update kube-loxilb to use HTTPS:

```yaml
args:
  - --loxiURL=https://12.12.12.1:11111,https://12.12.12.2:11111
  - --loxiCert=/path/to/cert.pem
```

#### Network Policies

Restrict pod-to-pod communication:

```yaml
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: deny-all-ingress
spec:
  podSelector: {}
  policyTypes:
  - Ingress
---
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: allow-lb-to-nginx
spec:
  podSelector:
    matchLabels:
      what: nginx-test
  policyTypes:
  - Ingress
  ingress:
  - from:
    - ipBlock:
        cidr: 10.10.10.0/24  # LoxiLB backend network
    ports:
    - protocol: TCP
      port: 80
```

#### BGP Authentication

Enable MD5 authentication for BGP sessions:

**BIRD Configuration:**

```
protocol bgp llb1 {
  local 12.12.12.254 as 64514;
  neighbor 12.12.12.1 as 64512;
  password "secure_bgp_password";

  ipv4 {
    import filter import_my_routes;
    export all;
  };
}
```

**GoBGP Configuration:**

```bash
sudo docker exec llb1 gobgp neighbor add 12.12.12.254 as 64514 \
  --password="secure_bgp_password"
```

### 7.6 Performance Optimization

#### eBPF Tuning

LoxiLB uses eBPF for data plane. Optimize for performance:

```bash
# Increase eBPF map sizes
sudo docker exec llb1 vi /etc/loxilb/loxilb.conf

# Add configuration:
# {
#   "ebpf": {
#     "conntrack_size": 1000000,  # Connection tracking table size
#     "nat_size": 500000,          # NAT table size
#     "lb_size": 10000             # Load balancer rules
#   }
# }

# Restart LoxiLB
sudo docker restart llb1 llb2
```

#### CPU Affinity

Pin LoxiLB to specific CPU cores:

```bash
# Create LoxiLB with CPU affinity
docker run -d --name llb1 \
  --cpuset-cpus="0,1" \  # Use cores 0 and 1
  --privileged \
  ghcr.io/loxilb-io/loxilb:latest
```

#### Kernel Tuning

Optimize network stack parameters:

```bash
# Increase connection tracking
sudo sysctl -w net.netfilter.nf_conntrack_max=1000000

# TCP settings for high throughput
sudo sysctl -w net.ipv4.tcp_rmem="4096 87380 16777216"
sudo sysctl -w net.ipv4.tcp_wmem="4096 65536 16777216"
sudo sysctl -w net.core.rmem_max=16777216
sudo sysctl -w net.core.wmem_max=16777216

# Enable BBR congestion control
sudo sysctl -w net.ipv4.tcp_congestion_control=bbr
```

---

## 8. Appendix

### 8.1 Complete Configuration File Reference

#### Vagrantfile

Located at: `cicd/k3s-flannel/Vagrantfile`

```ruby
# -*- mode: ruby -*-
# vi: set ft=ruby :

workers = (ENV['WORKERS'] || "1").to_i
box_name = (ENV['VAGRANT_BOX'] || "sysnet4admin/Ubuntu-k8s")
box_version = (ENV['VAGRANT_BOX_VERSION'] || "0.7.1")

Vagrant.configure("2") do |config|
  config.vm.box = "#{box_name}"
  config.vm.box_version = "#{box_version}"

  if Vagrant.has_plugin?("vagrant-vbguest")
    config.vbguest.auto_update = false
  end

  config.vm.define "k3s" do |k3s|
    k3s.vm.hostname = 'k3s'
    k3s.vm.network :private_network, ip: "192.168.80.9", :netmask => "255.255.255.0"
    k3s.vm.network :private_network, ip: "192.168.90.9", :netmask => "255.255.255.0"
    k3s.vm.provision :shell, :path => "config-k3s.sh"
    k3s.vm.provider :virtualbox do |vbox|
        vbox.customize ["modifyvm", :id, "--memory", 16384]
        vbox.customize ["modifyvm", :id, "--cpus", 8]
    end
  end
end
```

#### BIRD Configuration (K3s Node)

Located at: `cicd/k3s-flannel/bird_config/bird.conf`

**Key Sections:**

```
# Router ID
router id 12.12.12.254;

# Kernel protocol - export routes to kernel routing table
protocol kernel {
  ipv4 {
    export all;
  };
}

# Direct protocol - learn directly connected routes
protocol direct {
  ipv4;
}

# BGP import filter - reject default route
filter import_my_routes {
  if (net = 0.0.0.0/0) then {
    reject;
  }
  accept;
}

# BGP peer to llb1
protocol bgp llb1 {
  local 12.12.12.254 as 64514;
  neighbor 12.12.12.1 as 64512;

  ipv4 {
    import filter import_my_routes;
    export all;
  };
}

# BGP peer to llb2
protocol bgp llb2 {
  local 12.12.12.254 as 64514;
  neighbor 12.12.12.2 as 64512;

  ipv4 {
    import filter import_my_routes;
    export all;
  };
}
```

#### Quagga BGP Configuration (R1)

Located at: `cicd/k3s-flannel/r1_config/bgpd.conf`

```
!
password zebra
enable password zebra
log file /var/log/quagga/bgpd.log
router bgp 64511
bgp router-id 11.11.11.254
neighbor 11.11.11.1 remote-as 64512
neighbor 11.11.11.2 remote-as 64512
redistribute kernel
redistribute connected
!
```

#### kube-loxilb Manifest

Located at: `cicd/k3s-flannel/kube-loxilb.yml`

**Key Sections:**

```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: kube-loxilb
  namespace: kube-system
spec:
  replicas: 1
  selector:
    matchLabels:
      app: loxilb
  template:
    metadata:
      labels:
        app: loxilb
    spec:
      hostNetwork: true
      serviceAccountName: kube-loxilb
      containers:
      - name: kube-loxilb
        image: ghcr.io/loxilb-io/kube-loxilb:latest
        imagePullPolicy: Always
        command:
        - /bin/kube-loxilb
        args:
        # LoxiLB API endpoints
        - --loxiURL=http://12.12.12.1:11111,http://12.12.12.2:11111
        # IP pool for LoadBalancer services
        - --cidrPools=defaultPool=123.123.123.1/24
        # BGP configuration
        - --setBGP=64512
        - --extBGPPeers=10.10.10.254:64512,12.12.12.254:64514,11.11.11.254:64511
```

### 8.2 LoxiLB Command Reference (loxicmd)

#### Load Balancer Commands

```bash
# List all LB rules
loxicmd get lb
loxicmd get lb -o wide  # Detailed output

# Create LB rule
loxicmd create lb <vip> --tcp=<ext_port>:<backend_port> \
  --endpoints=<ip>:<weight>,<ip>:<weight> \
  --mode=[fullnat|onearm|default] \
  [--bgp] [--monitor]

# Delete LB rule
loxicmd delete lb <vip> --tcp=<ext_port>:<backend_port>

# Examples:
loxicmd create lb 20.20.20.1 --tcp=80:8080 --endpoints=10.0.0.1:1,10.0.0.2:1 --mode=fullnat --bgp
loxicmd create lb 20.20.20.2 --udp=53:53 --endpoints=10.0.0.3:1 --mode=onearm
```

#### Endpoint Commands

```bash
# List endpoints
loxicmd get ep
loxicmd get ep -o wide

# Endpoint health is automatically managed by liveness probes
```

#### HA Commands

```bash
# Get HA status
loxicmd get ha

# Configure HA (advanced)
loxicmd create ha --instance=<name> --vip=<vip> --priority=<priority>
```

#### Connection Tracking

```bash
# View active connections
loxicmd get ct

# Clear connection tracking table
loxicmd delete ct --all
```

#### BFD Commands

```bash
# List BFD sessions
loxicmd get bfd

# Create BFD session
loxicmd create bfd <remote-ip> --interval=<ms> --multiplier=<n>

# Delete BFD session
loxicmd delete bfd <remote-ip>
```

### 8.3 kubectl Command Reference

#### Service Management

```bash
# List services
kubectl get svc
kubectl get svc -A  # All namespaces
kubectl get svc -o wide  # Show additional info

# Describe service (shows events)
kubectl describe svc <service-name>

# Get service YAML
kubectl get svc <service-name> -o yaml

# Edit service
kubectl edit svc <service-name>

# Delete service
kubectl delete svc <service-name>
```

#### Pod Management

```bash
# List pods
kubectl get pods
kubectl get pods -A -o wide  # All namespaces with IPs

# Describe pod
kubectl describe pod <pod-name>

# Pod logs
kubectl logs <pod-name>
kubectl logs <pod-name> -f  # Follow logs

# Execute command in pod
kubectl exec -it <pod-name> -- /bin/bash

# Delete pod
kubectl delete pod <pod-name>
```

#### Debugging Commands

```bash
# Get all resources
kubectl get all -A

# Get events
kubectl get events --sort-by='.lastTimestamp'

# Check resource usage
kubectl top nodes
kubectl top pods

# Port forwarding
kubectl port-forward svc/<service-name> <local-port>:<service-port>
```

### 8.4 GoBGP Command Reference (LoxiLB)

#### Neighbor Management

```bash
# Show BGP neighbors
gobgp neighbor

# Show specific neighbor details
gobgp neighbor <peer-ip>

# Add neighbor
gobgp neighbor add <peer-ip> as <asn>

# Delete neighbor
gobgp neighbor delete <peer-ip>
```

#### Route Management

```bash
# Show global RIB
gobgp global rib -a ipv4

# Add route
gobgp global rib add <prefix> nexthop <ip>

# Delete route
gobgp global rib del <prefix>

# Show advertised routes to neighbor
gobgp neighbor <peer-ip> adj-out

# Show received routes from neighbor
gobgp neighbor <peer-ip> adj-in
```

### 8.5 Docker Command Reference

#### Container Management

```bash
# List containers
docker ps
docker ps -a  # Include stopped containers

# Start/stop/restart container
docker start <container>
docker stop <container>
docker restart <container>

# Execute command in container
docker exec <container> <command>
docker exec -it <container> /bin/bash  # Interactive shell

# View logs
docker logs <container>
docker logs -f <container>  # Follow logs

# Inspect container
docker inspect <container>
```

#### Network Management

```bash
# List networks
docker network ls

# Inspect network
docker network inspect <network>

# Connect container to network
docker network connect <network> <container>
```

### 8.6 Useful Network Commands

#### Connectivity Testing

```bash
# ICMP ping
ping -c 3 <ip>

# TCP port check
nc -zv <ip> <port>
telnet <ip> <port>

# HTTP test
curl -v http://<ip>:<port>
curl -I http://<ip>:<port>  # Headers only

# UDP test
nc -u <ip> <port>
```

#### Route and Interface Commands

```bash
# Show interfaces
ip addr show
ip link show

# Show routes
ip route
ip route get <destination-ip>

# Show ARP table
ip neigh
arp -a

# Show listening ports
netstat -tulpn
ss -tulpn
```

#### Packet Capture

```bash
# Basic capture
tcpdump -i <interface>

# Capture specific host
tcpdump -i <interface> host <ip>

# Capture specific port
tcpdump -i <interface> port <port>

# Capture and save to file
tcpdump -i <interface> -w <file.pcap>

# Read from file
tcpdump -r <file.pcap>

# Verbose output
tcpdump -i <interface> -v -n
```

### 8.7 Architecture Diagrams

#### Data Flow for TCP Service Request

```
1. Client Request:
   user (1.1.1.1) → r1 (1.1.1.254)

2. BGP Route Lookup:
   r1: Route to 11.11.11.11 via 11.11.11.1 or 11.11.11.2 (ECMP)

3. Forward to LoxiLB:
   r1 (11.11.11.254) → llb1 (11.11.11.1) [VLAN 11]

4. LoxiLB Load Balancing:
   llb1: Lookup LB rule for 11.11.11.11:55002
   llb1: Select backend endpoint (round-robin)
   llb1: FULLNAT transformation:
         - SNAT: 1.1.1.1 → 10.10.10.1
         - DNAT: 11.11.11.11:55002 → <pod-ip>:80

5. Forward to K3s Pod:
   llb1 (10.10.10.1) → r2 (10.10.10.254) → Pod IP

6. Response Path:
   Pod → r2 → llb1
   llb1: Reverse NAT (SNAT + DNAT)
   llb1 → r1 → user
```

#### BGP Route Advertisement Flow

```
1. Service Created in K3s:
   kubectl apply -f nginx-svc-lb1.yml

2. kube-loxilb Watches Service:
   kube-loxilb detects LoadBalancer service
   Allocates IP from CIDR pool OR uses staticIP annotation

3. kube-loxilb Programs LoxiLB:
   HTTP POST to LoxiLB API: Create LB rule
   Include --bgp flag to advertise route

4. LoxiLB Advertises via BGP:
   llb1 → Advertise 11.11.11.11/32 via GoBGP to:
     - r1 (AS 64511)
     - K3s BIRD (AS 64514)
     - r2 (AS 64512)

5. Route Propagation:
   r1: Installs route to 11.11.11.11 via 11.11.11.1 (llb1)
   K3s: Learns route (for pod egress traffic)
   r2: Learns route (for return traffic)

6. Traffic Flow Enabled:
   External clients can now reach 11.11.11.11
```

#### High Availability Failover Sequence

```
Normal Operation:
  llb1: MASTER (priority 100)
  llb2: BACKUP (priority 90)
  VIP 11.11.11.11 assigned to llb1

Failure Detection:
  1. llb1 keepalived process stops/crashes
  2. llb2 detects missing VRRP advertisements (3 seconds)
  3. llb2: Transition to MASTER state

Failover Actions:
  1. llb2: Assign VIP 11.11.11.11 to interface
  2. llb2: Send gratuitous ARP for VIP
  3. llb2: Start BGP advertisement of VIP
  4. r1: Updates next-hop for 11.11.11.11 to llb2
  5. New traffic flows to llb2

Total Failover Time: 3-5 seconds
Service Downtime: 1-3 seconds (during BGP convergence)

Recovery:
  1. llb1 keepalived restarts
  2. llb1: Back to MASTER (higher priority)
  3. llb2: Graceful transition to BACKUP
  4. VIP moves back to llb1
  5. BGP routes updated
```

### 8.8 Acronyms and Terminology

| Term | Definition |
|------|------------|
| **AS** | Autonomous System - Routing domain in BGP |
| **BGP** | Border Gateway Protocol - Routing protocol for path selection |
| **BIRD** | BIRD Internet Routing Daemon - Open source routing software |
| **BFD** | Bidirectional Forwarding Detection - Fast failure detection protocol |
| **CCM** | Cloud Controller Manager - Kubernetes cloud provider interface |
| **CNI** | Container Network Interface - Kubernetes networking plugin standard |
| **DNAT** | Destination NAT - Translate destination IP/port |
| **DSR** | Direct Server Return - Traffic returns directly to client |
| **ECMP** | Equal-Cost Multi-Path - Load balancing across equal routes |
| **eBPF** | Extended Berkeley Packet Filter - Kernel programmability framework |
| **Flannel** | Simple overlay network CNI for Kubernetes |
| **FULLNAT** | Full NAT - Both SNAT and DNAT applied |
| **GoBGP** | BGP implementation in Go used by LoxiLB |
| **HA** | High Availability - Fault tolerance through redundancy |
| **K3s** | Lightweight Kubernetes distribution |
| **keepalived** | VRRP implementation for HA |
| **kube-loxilb** | Kubernetes operator for LoxiLB integration |
| **LoadBalancer** | Kubernetes service type for external load balancing |
| **LoxiLB** | eBPF-based load balancer for cloud-native environments |
| **NAT** | Network Address Translation |
| **Quagga/FRR** | Open source routing software suite |
| **SNAT** | Source NAT - Translate source IP/port |
| **VIP** | Virtual IP - IP address shared by HA instances |
| **VLAN** | Virtual LAN - Layer 2 network segmentation |
| **VRRP** | Virtual Router Redundancy Protocol - HA protocol for routers |

### 8.9 References and Additional Resources

#### Official Documentation

- **LoxiLB Documentation**: https://loxilb-io.github.io/loxilbdocs/
- **LoxiLB GitHub**: https://github.com/loxilb-io/loxilb
- **kube-loxilb GitHub**: https://github.com/loxilb-io/kube-loxilb
- **K3s Documentation**: https://docs.k3s.io/
- **BIRD Documentation**: https://bird.network.cz/
- **GoBGP Documentation**: https://github.com/osrg/gobgp

#### Related Scenarios

- **k3s-flannel-incluster**: LoxiLB deployed inside K3s cluster
- **k3s-flannel-cluster**: Multi-node K3s with LoxiLB
- **k3s-calico-incluster**: Same pattern with Calico CNI
- **k8s-calico-ipsec-ha**: Complex HA with IPSec tunnels

#### Community and Support

- **LoxiLB Slack**: https://loxilb.slack.com
- **GitHub Issues**: https://github.com/loxilb-io/loxilb/issues
- **Documentation**: https://loxilb-io.github.io/loxilbdocs/

---

## Conclusion

This guide provides a complete reference for deploying and operating LoxiLB as an external load balancer with K3s and Flannel CNI. The scenario demonstrates production-ready patterns including BGP routing, high availability, and Kubernetes integration.

**Key Takeaways:**

1. **External LoxiLB Pattern**: LoxiLB runs outside the cluster, connected via bridge, providing centralized load balancing for multiple clusters.

2. **BGP Integration**: Dynamic route advertisement enables automatic traffic steering and multi-path routing through ECMP.

3. **High Availability**: Keepalived + BFD provides sub-5-second failover with automatic VIP migration and BGP convergence.

4. **kube-loxilb Operator**: Seamless Kubernetes integration translates Service resources to load balancer rules.

5. **Production Ready**: FULLNAT mode, health checks, session persistence, and monitoring make this suitable for real-world deployments.

For additional scenarios, customizations, or troubleshooting assistance, refer to the official LoxiLB documentation and community resources.

---

**Document Version**: 1.0
**Last Updated**: 2026-01-06
**Validated With**: LoxiLB v0.9.x, K3s v1.28+, Ubuntu 20.04/22.04
**Feedback**: https://github.com/loxilb-io/loxilb/issues
