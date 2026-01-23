---
scenario: "k3s-flannel-cluster"
complexity: "medium"
protocols: ["TCP", "UDP", "SCTP"]
deployment_mode: "external"
k8s_distribution: "K3s"
cni: "Flannel"
tools: ["Vagrant", "VirtualBox", "K3s", "Docker", "LoxiLB", "kube-loxilb"]
deployment_time: "15-20 minutes"
validated_on: "Ubuntu 20.04, K3s latest, VirtualBox 6.0+"
last_updated: "2026-01-06"
version: "1.0"

# WeKnora-specific metadata
weknora:
  kb_type: "User/Operator KB (Document)"
  conversation_strategy: "Detailed multi-node cluster guidance"
  retrieval_threshold: 0.7
  chunk_size: 1000
  overlap: 200
  tags:
    - kubernetes
    - k3s
    - flannel
    - multi-node-cluster
    - external-load-balancer
    - tcp-udp-sctp
    - kube-loxilb
    - vagrant-multi-vm
  search_keywords:
    - "K3s multi-node cluster"
    - "LoxiLB external cluster mode"
    - "K3s master worker setup"
    - "Multi-protocol load balancing"
    - "SCTP load balancing Kubernetes"
  faq_mappings:
    - "How do I deploy a multi-node K3s cluster with LoxiLB?"
    - "How to set up external LoxiLB for K3s cluster?"
    - "How to configure TCP, UDP, and SCTP load balancing?"
    - "What is one-arm load balancing mode?"
  related_cicd_scenarios:
    - k3s-flannel
    - k3s-flannel-incluster
    - k8s-calico-incluster
---

# LoxiLB External Load Balancer with Multi-Node K3s Cluster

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

This scenario demonstrates deploying an external LoxiLB load balancer for a multi-node K3s Kubernetes cluster with Flannel CNI. The architecture includes a dedicated LoxiLB VM running outside the K3s cluster, providing load balancing services for TCP, UDP, and SCTP protocols using **one-arm mode** for optimal performance in the same Layer 2 domain.

**Key Features:**
- Multi-node K3s cluster (1 master + N workers, default 1 worker)
- External LoxiLB deployment on dedicated VM
- Flannel CNI for pod networking
- kube-loxilb operator for Kubernetes integration
- Multi-protocol support: TCP (HTTP), UDP (Echo), SCTP (Telco workloads)
- One-arm load balancing mode (preserves client IP)
- Automatic service discovery and provisioning

### 1.2 Complexity Level

**Medium** - Requires understanding of:
- Multi-node Kubernetes cluster deployment
- K3s master-worker architecture
- Vagrant multi-VM orchestration
- Container networking and CNI concepts
- Load balancing modes (one-arm vs FULLNAT)
- Multi-protocol service configuration

### 1.3 Architecture Pattern

```
Client (Host Machine)
    ↓
LoxiLB VM (192.168.90.9) ← kube-loxilb operator
    ↓ (One-Arm Mode)
K3s Master VM (192.168.80.10)
    ↓ (Cluster Network)
K3s Worker VMs (192.168.80.101+)
    ↓
Application Pods (nginx, UDP echo, SCTP server)
```

**One-Arm Mode**: LoxiLB and K3s nodes share the same Layer 2 network (192.168.80.0/24), allowing direct routing without NAT on return path, preserving client source IP.

### 1.4 Prerequisites Summary

- **Host System**: Ubuntu 20.04/22.04 or macOS
- **Virtualization**: Vagrant 2.2+ with VirtualBox 6.0+
- **Resources**:
  - LoxiLB VM: 6GB RAM, 4 CPUs
  - Master VM: 4GB RAM, 2 CPUs
  - Worker VM(s): 4GB RAM, 2 CPUs per worker
  - Total: ~14GB RAM minimum (1 master + 1 worker)
- **Network**: VirtualBox host-only networking support

---

## 2. Network Topology

### 2.1 Topology Diagram

```
┌─────────────────────────────────────────────────────────────┐
│                    Host Machine                              │
│                                                              │
│  ┌────────────────┐         ┌──────────────────────────┐   │
│  │  VirtualBox    │         │   Vagrant Management     │   │
│  │  Host Network  │         │                          │   │
│  └───────┬────────┘         └──────────────────────────┘   │
│          │                                                   │
│  ┌───────┴──────────────────────────────────────────────┐  │
│  │         192.168.80.0/24 Network                       │  │
│  │         (Cluster Communication)                       │  │
│  └───┬──────────────────┬─────────────────┬─────────────┘  │
│      │                  │                 │                 │
│  ┌───┴────────────┐ ┌──┴──────────────┐ ┌┴────────────┐   │
│  │   loxilb VM    │ │  master VM      │ │ worker1 VM  │   │
│  │  192.168.80.9  │ │  192.168.80.10  │ │ 192.168.80  │   │
│  │  192.168.90.9  │ │                 │ │ .101        │   │
│  │                │ │                 │ │             │   │
│  │  ┌──────────┐  │ │  ┌───────────┐ │ │ ┌─────────┐ │   │
│  │  │ LoxiLB   │  │ │  │ K3s       │ │ │ │ K3s     │ │   │
│  │  │ Container│  │ │  │ Master    │ │ │ │ Worker  │ │   │
│  │  └──────────┘  │ │  │           │ │ │ │         │ │   │
│  │                │ │  │ ┌───────┐ │ │ │ │┌───────┐│ │   │
│  │  kube-loxilb   │ │  │ │Flannel│ │ │ │ ││Flannel││ │   │
│  │  connection    │ │  │ └───────┘ │ │ │ │└───────┘│ │   │
│  │  via 80.9:11111│ │  │           │ │ │ │         │ │   │
│  └────────────────┘ │  │  ┌──────┐ │ │ │ │ ┌─────┐ │ │   │
│                     │  │  │ Pods │ │ │ │ │ │Pods │ │ │   │
│  ┌─────────────────┴──┴──┴──────┴─┴─┴─┴─┴─┴─────┴─┘ │   │
│  │         192.168.90.0/24 Network                     │   │
│  │         (External Access - LoxiLB Only)             │   │
│  └──────────────────────────────────────────────────────┘  │
│                                                              │
│  Route: 123.123.123.1 via 192.168.90.9 (LoxiLB VIP Pool)  │
└──────────────────────────────────────────────────────────────┘

Service Flow (One-Arm Mode):
1. Client → 123.123.123.1:55002 (Service VIP)
2. Host routes to 192.168.90.9 (LoxiLB)
3. LoxiLB DNAT: 123.123.123.1 → Pod IP (preserves source IP)
4. Pod responds directly to client (no return via LoxiLB)
```

### 2.2 Node Function Table

| Node Name | Type | Role | Networks | Resources | Key Functions |
|-----------|------|------|----------|-----------|---------------|
| loxilb | VM (Vagrant) | Load Balancer | 192.168.80.9, 192.168.90.9 | 6GB RAM, 4 CPUs | External LB, Service VIP management, Multi-protocol LB |
| master | VM (Vagrant) | K3s Master | 192.168.80.10 | 4GB RAM, 2 CPUs | Kubernetes control plane, API server, Scheduler, Controller |
| worker1 | VM (Vagrant) | K3s Worker | 192.168.80.101 | 4GB RAM, 2 CPUs | Application pods, Kubelet, Container runtime |
| worker2+ | VM (Vagrant) | K3s Worker | 192.168.80.102+ | 4GB RAM, 2 CPUs | Additional workers (optional, configurable) |

### 2.3 IP Address Allocation

#### Management Networks (VirtualBox)

| Network | Usage | Nodes |
|---------|-------|-------|
| 192.168.80.0/24 | Cluster communication (K3s + LoxiLB) | loxilb: .9, master: .10, workers: .101+ |
| 192.168.90.0/24 | External access network (LoxiLB only) | loxilb: .9 |
| 10.0.2.0/24 | Vagrant NAT (default gateway) | All VMs (NAT interface) |

#### Service VIP Network

| Network | Usage | Assignment |
|---------|-------|------------|
| 123.123.123.0/24 | LoadBalancer service VIP pool | Managed by kube-loxilb, allocated to services |

**Important**: Host machine must have route: `123.123.123.1 via 192.168.90.9` to reach services.

#### Pod Networks (Flannel)

| Network | Usage | Managed By |
|---------|-------|------------|
| 10.42.0.0/16 | Pod CIDR (default K3s) | Flannel CNI |
| 10.42.0.0/24 | Master node pods | Flannel on master |
| 10.42.1.0/24 | Worker1 pods | Flannel on worker1 |
| 10.42.N.0/24 | WorkerN pods | Flannel on workerN |

### 2.4 Service Configuration Summary

| Service Name | Type | VIP | External Port | Target Port | Protocol | Backend Pods | LB Mode |
|--------------|------|-----|---------------|-------------|----------|--------------|---------|
| nginx-lb1 | LoadBalancer | 123.123.123.1 | 55002 | 80 | TCP | nginx-test:80 | onearm |
| udp-lb1 | LoadBalancer | 123.123.123.1 | 55003 | 33333 | UDP | udp-test:33333 | onearm |
| sctp-lb1 | LoadBalancer | 123.123.123.1 | 55004 | 9999 | SCTP | sctp-test:9999 | onearm |

**Load Balancing Mode**: **One-Arm** (DSR-like)
- Only DNAT applied (no SNAT)
- Preserves client source IP
- Return traffic goes directly to client
- Requires same L2 domain (all nodes on 192.168.80.0/24)

### 2.5 VM Resource Summary

**Default Configuration (1 Worker):**
- **Total RAM**: 14GB (6GB LoxiLB + 4GB Master + 4GB Worker1)
- **Total CPUs**: 8 cores (4 LoxiLB + 2 Master + 2 Worker1)

**Scaling Workers:**
- Each additional worker adds: 4GB RAM, 2 CPUs
- Set via environment variable: `export WORKERS=3` (for 3 workers)

---

## 3. Prerequisites

### 3.1 System Requirements

#### Host System
- **Operating System**: Ubuntu 20.04/22.04 LTS, macOS 11+, or Windows 10+ with WSL2
- **CPU**: Minimum 8 cores (for 1 worker), 12+ recommended
- **Memory**: Minimum 16GB RAM (20GB+ recommended)
- **Disk**: Minimum 50GB free space
- **Virtualization**: Hardware virtualization support (VT-x/AMD-V for Intel/AMD)

#### Software Requirements
- **Vagrant**: Version 2.2.0 or higher
- **VirtualBox**: Version 6.0 or higher (6.1+ recommended)
- **Git**: For cloning repositories (optional)

### 3.2 Software Installation

#### Install VirtualBox

**Ubuntu/Debian:**
```bash
# Add VirtualBox repository
wget -q https://www.virtualbox.org/download/oracle_vbox_2016.asc -O- | sudo apt-key add -
echo "deb [arch=amd64] https://download.virtualbox.org/virtualbox/debian $(lsb_release -cs) contrib" | sudo tee /etc/apt/sources.list.d/virtualbox.list

# Install VirtualBox
sudo apt-get update
sudo apt-get install -y virtualbox-6.1

# Verify installation
vboxmanage --version
```

**Expected Output:**
```
6.1.x...
```

**macOS:**
```bash
# Using Homebrew
brew install --cask virtualbox

# Or download from: https://www.virtualbox.org/wiki/Downloads
```

#### Install Vagrant

**Ubuntu/Debian:**
```bash
# Add HashiCorp repository
wget -O- https://apt.releases.hashicorp.com/gpg | sudo gpg --dearmor -o /usr/share/keyrings/hashicorp-archive-keyring.gpg
echo "deb [signed-by=/usr/share/keyrings/hashicorp-archive-keyring.gpg] https://apt.releases.hashicorp.com $(lsb_release -cs) main" | sudo tee /etc/apt/sources.list.d/hashicorp.list

# Install Vagrant
sudo apt-get update
sudo apt-get install -y vagrant

# Verify installation
vagrant --version
```

**Expected Output:**
```
Vagrant 2.3.x
```

**macOS:**
```bash
brew install vagrant
```

### 3.3 Clone LoxiLB Repository

```bash
# Create workspace
mkdir -p ~/loxilb-testing
cd ~/loxilb-testing

# Clone repository
git clone --recurse-submodules https://github.com/loxilb-io/loxilb.git

# Navigate to scenario
cd loxilb/cicd/k3s-flannel-cluster

# Verify files
ls -la
```

**Expected Files:**
```
config.sh           - Main launcher script
validation.sh       - Validation script
Vagrantfile         - Multi-VM definition
loxilb.sh          - LoxiLB VM provisioning script
master.sh          - K3s master setup script
worker.sh          - K3s worker setup script
wait_ready.sh      - Cluster readiness checker
kube-loxilb.yml    - kube-loxilb operator manifest
nginx.yml          - Nginx LoadBalancer service
udp.yml            - UDP LoadBalancer service
sctp.yml           - SCTP LoadBalancer service
rmconfig.sh        - Cleanup script
```

### 3.4 Network Requirements

#### VirtualBox Networking

Vagrant creates two private networks automatically:
- **192.168.80.0/24**: Cluster communication (host-only adapter)
- **192.168.90.0/24**: External access (host-only adapter)

Verify VirtualBox networking is enabled:

```bash
# Check VirtualBox networks
VBoxManage list hostonlyifs

# Should show two adapters (created on first run)
```

#### Host Route Configuration

The `config.sh` script automatically adds a route on the host:

```bash
# Route added by script:
sudo ip route add 123.123.123.1 via 192.168.90.9

# Verify after deployment
ip route | grep 123.123.123
```

**Expected Output:**
```
123.123.123.1 via 192.168.90.9 dev vboxnet0
```

---

## 4. Configuration Procedures

### 4.1 Quick Start Deployment

#### Step 1: Launch All VMs

```bash
# From the k3s-flannel-cluster directory
cd ~/loxilb-testing/loxilb/cicd/k3s-flannel-cluster

# Launch all VMs (default: 1 master + 1 worker + 1 loxilb)
./config.sh
```

**What Happens:**
1. Cleans up any existing VMs from previous runs
2. Launches 3 VMs in parallel:
   - `loxilb`: Load balancer VM
   - `master`: K3s master node
   - `worker1`: K3s worker node
3. Provisions each VM with respective scripts
4. Adds host route for service VIP access

**Time Required**: 10-15 minutes (first run with base box download ~1-2GB)

**Expected Output:**
```
Bringing machine 'loxilb' up with 'virtualbox' provider...
Bringing machine 'master' up with 'virtualbox' provider...
Bringing machine 'worker1' up with 'virtualbox' provider...
==> loxilb: Importing base box 'sysnet4admin/Ubuntu-k8s'...
==> master: Importing base box 'sysnet4admin/Ubuntu-k8s'...
==> worker1: Importing base box 'sysnet4admin/Ubuntu-k8s'...
...
==> loxilb: Running provisioner: shell (loxilb.sh)...
==> master: Running provisioner: shell (master.sh)...
==> worker1: Running provisioner: shell (worker.sh)...
```

#### Step 2: Configure Number of Workers (Optional)

```bash
# For 2 workers
export WORKERS=2
./config.sh

# For 3 workers
export WORKERS=3
./config.sh
```

### 4.2 Detailed Provisioning Steps

#### LoxiLB VM Provisioning (loxilb.sh)

**Automatic Steps:**

1. **Install Docker:**
   ```bash
   apt-get update
   apt-get install -y software-properties-common docker-ce
   ```

2. **Extract LoxiLB IP:**
   ```bash
   export LOXILB_IP=$(ip a | grep global | grep -v '10.0.2.15' | grep -v '192.168.80' | awk '{print $2}' | cut -f1 -d '/')
   # Result: 192.168.90.9
   ```

3. **Launch LoxiLB Container:**
   ```bash
   docker run -u root --cap-add SYS_ADMIN \
     --restart unless-stopped \
     --privileged -dit \
     -v /dev/log:/dev/log \
     --net=host \
     --name loxilb \
     ghcr.io/loxilb-io/loxilb:latest
   ```

4. **Save LoxiLB IP for Master:**
   ```bash
   echo $LOXILB_IP > /vagrant/loxilb-ip
   # Shared with master VM via Vagrant sync folder
   ```

**Verification:**
```bash
# SSH into loxilb VM
vagrant ssh loxilb

# Check LoxiLB container
sudo docker ps | grep loxilb

# Expected output:
# CONTAINER ID   IMAGE                          STATUS   PORTS   NAMES
# xxxxxxxxxxxx   ghcr.io/loxilb-io/loxilb:...  Up       -       loxilb

# Test LoxiLB API
curl -s http://localhost:11111/netlox/v1/config/loadbalancer/all | jq

# Expected: Empty array [] (no rules yet)
```

#### K3s Master VM Provisioning (master.sh)

**Automatic Steps:**

1. **Extract Master IP:**
   ```bash
   export MASTER_IP=$(ip a | grep global | grep -v '10.0.2.15' | grep '192.168.80' | awk '{print $2}' | cut -f1 -d '/')
   # Result: 192.168.80.10
   ```

2. **Install K3s (Master Mode):**
   ```bash
   curl -sfL https://get.k3s.io | \
     INSTALL_K3S_EXEC="--disable traefik --disable servicelb --disable-cloud-controller \
     --node-ip=${MASTER_IP} --node-external-ip=${MASTER_IP} \
     --bind-address=${MASTER_IP}" sh -
   ```

   **Parameters Explained:**
   - `--disable traefik`: Disable default ingress controller
   - `--disable servicelb`: Disable default load balancer (we use LoxiLB)
   - `--disable-cloud-controller`: We don't use cloud provider integration
   - `--node-ip`: Internal node IP (cluster communication)
   - `--node-external-ip`: External node IP (for external access)
   - `--bind-address`: API server bind address

3. **Share Master Configuration:**
   ```bash
   echo $MASTER_IP > /vagrant/master-ip
   sudo cp /var/lib/rancher/k3s/server/node-token /vagrant/node-token
   sudo cp /etc/rancher/k3s/k3s.yaml /vagrant/k3s.yaml
   sudo sed -i -e "s/127.0.0.1/${MASTER_IP}/g" /vagrant/k3s.yaml
   ```

   These files are shared with worker nodes via Vagrant sync folder.

4. **Deploy kube-loxilb Operator:**
   ```bash
   sudo kubectl apply -f /vagrant/kube-loxilb.yml
   ```

5. **Wait for Cluster Readiness:**
   ```bash
   /vagrant/wait_ready.sh
   # Polls until all system pods are running
   ```

**Verification:**
```bash
# SSH into master
vagrant ssh master

# Check K3s service
sudo systemctl status k3s

# Expected: active (running)

# Check nodes
sudo kubectl get nodes

# Expected output:
# NAME     STATUS   ROLES                  AGE   VERSION
# master   Ready    control-plane,master   5m    v1.28.x+k3s1

# Check system pods
sudo kubectl get pods -n kube-system

# Expected: All pods Running
# coredns-xxx                        1/1   Running
# local-path-provisioner-xxx         1/1   Running
# kube-loxilb-xxx                    1/1   Running
# metrics-server-xxx                 1/1   Running
```

#### K3s Worker VM Provisioning (worker.sh)

**Automatic Steps:**

1. **Extract Worker IP:**
   ```bash
   export WORKER_ADDR=$(ip a | grep global | grep -v '10.0.2.15' | grep '192.168.80' | awk '{print $2}' | cut -f1 -d '/')
   # Result: 192.168.80.101 (for worker1)
   ```

2. **Read Master Configuration:**
   ```bash
   export MASTER_ADDR=$(cat /vagrant/master-ip)
   export NODE_TOKEN=$(cat /vagrant/node-token)
   ```

3. **Install K3s (Agent Mode):**
   ```bash
   sudo mkdir -p /etc/rancher/k3s
   sudo cp -f /vagrant/k3s.yaml /etc/rancher/k3s/k3s.yaml

   curl -sfL https://get.k3s.io | \
     K3S_URL="https://${MASTER_ADDR}:6443" \
     K3S_TOKEN="${NODE_TOKEN}" \
     INSTALL_K3S_EXEC="--node-ip=${WORKER_ADDR} --node-external-ip=${WORKER_ADDR}" sh -
   ```

   **Parameters Explained:**
   - `K3S_URL`: Master API server endpoint
   - `K3S_TOKEN`: Authentication token from master
   - `--node-ip`: Worker internal IP
   - `--node-external-ip`: Worker external IP

4. **Deploy Application Services:**
   ```bash
   sudo kubectl apply -f /vagrant/nginx.yml
   sudo kubectl apply -f /vagrant/udp.yml
   sudo kubectl apply -f /vagrant/sctp.yml
   ```

5. **Wait for Cluster Readiness:**
   ```bash
   /vagrant/wait_ready.sh
   ```

**Verification:**
```bash
# SSH into worker1
vagrant ssh worker1

# Check K3s agent service
sudo systemctl status k3s-agent

# Expected: active (running)

# Check node joined cluster
sudo kubectl get nodes

# Expected output:
# NAME      STATUS   ROLES                  AGE   VERSION
# master    Ready    control-plane,master   10m   v1.28.x+k3s1
# worker1   Ready    <none>                 5m    v1.28.x+k3s1
```

### 4.3 Service Deployment Details

#### Nginx TCP LoadBalancer Service

**Manifest** (`nginx.yml`):
```yaml
apiVersion: v1
kind: Service
metadata:
  name: nginx-lb1
  annotations:
    loxilb.io/lbmode: "onearm"  # One-arm mode
spec:
  externalTrafficPolicy: Local   # Preserve client IP
  loadBalancerClass: loxilb.io/loxilb
  selector:
    what: nginx-test
  ports:
    - port: 55002
      targetPort: 80
  type: LoadBalancer
---
apiVersion: v1
kind: Pod
metadata:
  name: nginx-test
  labels:
    what: nginx-test
spec:
  containers:
    - name: nginx-test
      image: ghcr.io/loxilb-io/nginx:stable
      ports:
        - containerPort: 80
```

**What Happens:**
1. Worker applies manifest
2. kube-loxilb (on master) watches for LoadBalancer service
3. Allocates VIP from pool: 123.123.123.1
4. Programs LoxiLB via API: Create LB rule
5. LoxiLB creates rule: 123.123.123.1:55002 → Pod IP:80
6. Service status updated with EXTERNAL-IP

**Verification:**
```bash
# From master or worker
vagrant ssh master

# Check service
sudo kubectl get svc nginx-lb1

# Expected output:
# NAME        TYPE           CLUSTER-IP     EXTERNAL-IP     PORT(S)           AGE
# nginx-lb1   LoadBalancer   10.43.x.x      123-123-123-1   55002:xxxxx/TCP   2m

# Check pod is running
sudo kubectl get pod nginx-test

# Expected output:
# NAME         READY   STATUS    RESTARTS   AGE
# nginx-test   1/1     Running   0          2m
```

#### UDP LoadBalancer Service

**Manifest** (`udp.yml`):
```yaml
apiVersion: v1
kind: Service
metadata:
  name: udp-lb1
  annotations:
    loxilb.io/liveness: "yes"     # Enable liveness probes
    loxilb.io/lbmode: "onearm"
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
---
apiVersion: v1
kind: Pod
metadata:
  name: udp-test
  labels:
    what: udp-test
spec:
  containers:
    - name: udp-test
      image: ghcr.io/loxilb-io/udp-echo:latest
      ports:
        - containerPort: 33333
```

**Verification:**
```bash
sudo kubectl get svc udp-lb1

# Expected output:
# NAME      TYPE           CLUSTER-IP     EXTERNAL-IP     PORT(S)           AGE
# udp-lb1   LoadBalancer   10.43.x.x      123-123-123-1   55003:xxxxx/UDP   2m
```

#### SCTP LoadBalancer Service

**Manifest** (`sctp.yml`):
```yaml
apiVersion: v1
kind: Service
metadata:
  name: sctp-lb1
  annotations:
    loxilb.io/liveness: "yes"
    loxilb.io/lbmode: "onearm"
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
---
apiVersion: v1
kind: Pod
metadata:
  name: sctp-test
  labels:
    what: sctp-test
spec:
  containers:
    - name: sctp-test
      image: ghcr.io/loxilb-io/alpine-socat:latest
      command: ["sh", "-c"]
      args:
      - while true; do
          socat -v -T2 sctp-l:9999,reuseaddr,fork system:"echo 'server1'; cat";
          sleep 20;
        done;
      ports:
        - containerPort: 9999
```

**SCTP Background:**
- **Stream Control Transmission Protocol** (SCTP)
- Critical for telco/5G workloads (signaling protocols)
- Provides message boundaries and multi-streaming
- LoxiLB supports SCTP multi-homing (not used in this scenario)

**Verification:**
```bash
sudo kubectl get svc sctp-lb1

# Expected output:
# NAME       TYPE           CLUSTER-IP     EXTERNAL-IP     PORT(S)            AGE
# sctp-lb1   LoadBalancer   10.43.x.x      123-123-123-1   55004:xxxxx/SCTP   2m
```

### 4.4 kube-loxilb Configuration

**Key Configuration** (from `kube-loxilb.yml`):

```yaml
args:
  - --loxiURL=http://192.168.80.9:11111   # LoxiLB API endpoint
  - --cidrPools=defaultPool=123.123.123.1/24  # VIP pool
  # --setBGP and --extBGPPeers commented out (no BGP in this scenario)
```

**How It Works:**
1. kube-loxilb runs as deployment on master (hostNetwork mode)
2. Watches Service resources of type LoadBalancer
3. On service creation:
   - Allocates IP from CIDR pool
   - Calls LoxiLB API to create load balancing rule
   - Updates service status with EXTERNAL-IP
4. On service deletion:
   - Calls LoxiLB API to delete rule
   - Releases IP back to pool

**Verification:**
```bash
# Check kube-loxilb pod
vagrant ssh master
sudo kubectl get pods -n kube-system | grep kube-loxilb

# Expected output:
# kube-loxilb-xxxxx   1/1   Running   0   5m

# Check logs
sudo kubectl logs -n kube-system deployment/kube-loxilb --tail=50

# Should show service creation events:
# Created load balancer rule for service nginx-lb1
# Allocated IP 123.123.123.1 from pool defaultPool
```

---

## 5. Verification Steps

### 5.1 Automated Validation

```bash
# From host machine (scenario directory)
cd ~/loxilb-testing/loxilb/cicd/k3s-flannel-cluster

# Run validation script
./validation.sh
```

**What It Tests:**
1. TCP service (nginx) via HTTP GET
2. UDP service (echo) via UDP client
3. SCTP service via SCTP client

**Expected Output:**
```
Service Info
NAME        TYPE           CLUSTER-IP     EXTERNAL-IP     PORT(S)
nginx-lb1   LoadBalancer   10.43.x.x      123-123-123-1   55002:xxxxx/TCP
udp-lb1     LoadBalancer   10.43.x.x      123-123-123-1   55003:xxxxx/UDP
sctp-lb1    LoadBalancer   10.43.x.x      123-123-123-1   55004:xxxxx/SCTP

LB Info
EXT IP          PORT   PROTO  SEL  OPER  MODE     ENDPOINTS
123.123.123.1   55002  tcp    rr   true  onearm   10.42.x.x:80
123.123.123.1   55003  udp    rr   true  onearm   10.42.x.x:33333
123.123.123.1   55004  sctp   rr   true  onearm   10.42.x.x:9999

k3s-flannel-cluster (kube-loxilb) tcp [OK]
k3s-flannel-cluster (kube-loxilb) udp [OK]
k3s-flannel-cluster (kube-loxilb) sctp [OK]
```

### 5.2 Manual Service Testing

#### Test 1: TCP Service (Nginx)

```bash
# From host machine
curl http://123.123.123.1:55002

# Expected output:
# <!DOCTYPE html>
# <html>
# <head>
# <title>Welcome to nginx!</title>
# ...
```

**Success Criteria:**
- ✅ Receives complete nginx welcome page
- ✅ Response time < 1 second
- ✅ No connection errors

#### Test 2: UDP Service (Echo)

```bash
# From host machine (requires UDP client)
cd ~/loxilb-testing/loxilb/cicd/common
timeout 10 ./udp_client 123.123.123.1 55003

# Expected output:
# Sending: Hello
# Received: Hello
# Client: Hello
```

**Success Criteria:**
- ✅ Receives echo response
- ✅ Packet successfully traversed LoxiLB
- ✅ No packet loss

#### Test 3: SCTP Service

```bash
# From host machine (requires SCTP client)
cd ~/loxilb-testing/loxilb/cicd/common
timeout 10 ./sctp_client 192.168.90.1 41291 123.123.123.1 55004

# Expected output:
# Connected to SCTP server
# Received: server1
```

**Parameters Explained:**
- `192.168.90.1`: Client source IP (host IP on 90 network)
- `41291`: Client source port
- `123.123.123.1`: Service VIP
- `55004`: Service port

**Success Criteria:**
- ✅ SCTP connection established
- ✅ Receives "server1" response
- ✅ Connection closes gracefully

### 5.3 Cluster Health Verification

#### Check Cluster Nodes

```bash
vagrant ssh master
sudo kubectl get nodes -o wide

# Expected output:
# NAME      STATUS   ROLES                  AGE   VERSION        INTERNAL-IP     EXTERNAL-IP
# master    Ready    control-plane,master   20m   v1.28.x+k3s1   192.168.80.10   192.168.80.10
# worker1   Ready    <none>                 15m   v1.28.x+k3s1   192.168.80.101  192.168.80.101
```

**Verification Points:**
- ✅ All nodes show STATUS: Ready
- ✅ INTERNAL-IP and EXTERNAL-IP match expected IPs
- ✅ VERSION matches across all nodes

#### Check System Pods

```bash
sudo kubectl get pods -n kube-system

# Expected output: All pods Running
# NAME                              READY   STATUS    RESTARTS   AGE
# coredns-xxx                       1/1     Running   0          20m
# local-path-provisioner-xxx        1/1     Running   0          20m
# kube-loxilb-xxx                   1/1     Running   0          15m
# metrics-server-xxx                1/1     Running   0          20m
```

**Critical Pods:**
- `coredns`: DNS resolution for services
- `kube-loxilb`: Load balancer integration
- `metrics-server`: Resource metrics

#### Check Application Pods

```bash
sudo kubectl get pods

# Expected output:
# NAME         READY   STATUS    RESTARTS   AGE
# nginx-test   1/1     Running   0          10m
# udp-test     1/1     Running   0          10m
# sctp-test    1/1     Running   0          10m

# Check pod details
sudo kubectl describe pod nginx-test

# Verify:
# - Node: Should be on worker1 (or workerN)
# - IP: Should be in pod CIDR (10.42.x.x)
# - Status: Running
```

### 5.4 LoxiLB State Verification

#### Check Load Balancing Rules

```bash
vagrant ssh loxilb
sudo docker exec loxilb loxicmd get lb -o wide

# Expected output:
# EXT IP          PORT   PROTO  SEL  OPER  MODE     ENDPOINTS                    MONITOR
# 123.123.123.1   55002  tcp    rr   true  onearm   10.42.1.x:80                 -
# 123.123.123.1   55003  udp    rr   true  onearm   10.42.1.x:33333              default
# 123.123.123.1   55004  sctp   rr   true  onearm   10.42.1.x:9999               default
```

**Field Explanations:**
- **EXT IP**: Service VIP (external IP)
- **PORT**: External port
- **PROTO**: Protocol (tcp/udp/sctp)
- **SEL**: Selection algorithm (rr = round robin)
- **OPER**: Operational status (true = active)
- **MODE**: Load balancing mode (onearm)
- **ENDPOINTS**: Backend pod IP:port
- **MONITOR**: Health check type

#### Check Endpoints

```bash
sudo docker exec loxilb loxicmd get ep -o wide

# Expected output:
# HOST IP       PORT   PROTO  STATE   COUNTERS
# 10.42.1.x     80     tcp    active  Rx: xxx, Tx: xxx
# 10.42.1.x     33333  udp    active  Rx: xxx, Tx: xxx
# 10.42.1.x     9999   sctp   active  Rx: xxx, Tx: xxx
```

**STATE Values:**
- `active`: Endpoint is healthy and receiving traffic
- `inactive`: Failed health checks
- `disabled`: Manually disabled

### 5.5 Network Connectivity Tests

#### Test Inter-VM Connectivity

```bash
# From master to worker1
vagrant ssh master
ping -c 3 192.168.80.101

# Expected: 0% packet loss

# From master to loxilb
ping -c 3 192.168.80.9

# Expected: 0% packet loss

# From worker1 to master
vagrant ssh worker1
ping -c 3 192.168.80.10

# Expected: 0% packet loss
```

#### Test Pod-to-Pod Connectivity

```bash
vagrant ssh master

# Get pod IPs
NGINX_IP=$(sudo kubectl get pod nginx-test -o jsonpath='{.status.podIP}')
UDP_IP=$(sudo kubectl get pod udp-test -o jsonpath='{.status.podIP}')

# Test from nginx pod to UDP pod
sudo kubectl exec nginx-test -- ping -c 3 $UDP_IP

# Expected: 0% packet loss (Flannel overlay)
```

#### Test Service ClusterIP

```bash
# Get ClusterIP
NGINX_CLUSTER_IP=$(sudo kubectl get svc nginx-lb1 -o jsonpath='{.spec.clusterIP}')

# Test from master node
curl -s http://$NGINX_CLUSTER_IP:55002

# Expected: nginx welcome page
```

### 5.6 Load Distribution Test

```bash
# From host machine, send 100 requests
for i in {1..100}; do
  curl -s http://123.123.123.1:55002 -o /dev/null
done

# Check LoxiLB statistics
vagrant ssh loxilb
sudo docker exec loxilb loxicmd get lb -o wide

# Look at COUNTERS field - should show increasing Rx/Tx
```

---

## 6. Troubleshooting

### 6.1 Common Issues and Solutions

#### Issue 1: VMs Fail to Start

**Symptoms:**
- Vagrant stuck at "Waiting for machine to boot..."
- Error: "VBoxManage: error: VT-x is disabled in BIOS"
- Error: "Timeout while waiting for machine to boot"

**Diagnosis:**
```bash
# Check virtualization support
egrep -c '(vmx|svm)' /proc/cpuinfo

# Should return > 0

# Check VirtualBox kernel module
lsmod | grep vbox

# Should show vboxdrv, vboxnetflt, vboxnetadp
```

**Solution:**
1. **Enable Virtualization in BIOS/UEFI:**
   - Reboot and enter BIOS setup (usually F2, F10, or Del key)
   - Find "Intel VT-x" or "AMD-V" setting
   - Enable and save

2. **Restart VirtualBox services:**
   ```bash
   # Linux
   sudo systemctl restart vboxdrv
   sudo modprobe vboxdrv vboxnetflt vboxnetadp

   # Verify
   sudo /sbin/vboxconfig
   ```

3. **Increase boot timeout:**
   Edit Vagrantfile and add:
   ```ruby
   config.vm.boot_timeout = 600  # 10 minutes
   ```

#### Issue 2: Services Not Getting External IP

**Symptoms:**
- `kubectl get svc` shows `<pending>` for EXTERNAL-IP
- Services remain in pending state for > 2 minutes

**Diagnosis:**
```bash
# Check kube-loxilb pod
vagrant ssh master
sudo kubectl get pods -n kube-system | grep kube-loxilb

# Check logs
sudo kubectl logs -n kube-system deployment/kube-loxilb --tail=100

# Common error messages:
# - "Failed to connect to LoxiLB at http://192.168.80.9:11111"
# - "CIDR pool exhausted"
# - "Failed to create load balancer rule"
```

**Solution 1: kube-loxilb Cannot Reach LoxiLB**
```bash
# Test connectivity from master to LoxiLB
vagrant ssh master
curl -s http://192.168.80.9:11111/netlox/v1/config/loadbalancer/all

# Should return JSON (even if empty array [])

# If connection fails:
# 1. Verify LoxiLB is running
vagrant ssh loxilb
sudo docker ps | grep loxilb

# 2. Verify LoxiLB is listening
sudo netstat -tulpn | grep 11111

# 3. Restart LoxiLB if needed
sudo docker restart loxilb

# 4. Restart kube-loxilb
vagrant ssh master
sudo kubectl delete pod -n kube-system -l app=loxilb
```

**Solution 2: CIDR Pool Exhausted**
```bash
# Default pool: 123.123.123.1/24 (254 IPs)
# If you have > 254 services (unlikely in this scenario)

# Edit kube-loxilb to expand pool
vagrant ssh master
sudo kubectl edit deployment -n kube-system kube-loxilb

# Change:
# --cidrPools=defaultPool=123.123.123.1/24
# To:
# --cidrPools=defaultPool=123.123.0.0/16

# Save and exit (pod will restart automatically)
```

#### Issue 3: Cannot Access Services from Host

**Symptoms:**
- `curl http://123.123.123.1:55002` times out
- Services work from VMs but not from host

**Diagnosis:**
```bash
# Check host route exists
ip route | grep 123.123.123

# Should show: 123.123.123.1 via 192.168.90.9 dev vboxnet0

# If missing, route was not added by config.sh
```

**Solution:**
```bash
# Manually add route
sudo ip route add 123.123.123.1 via 192.168.90.9

# Make persistent (Ubuntu/Debian):
echo "123.123.123.1 via 192.168.90.9" | sudo tee -a /etc/netplan/99-loxilb.yaml

# Verify connectivity
ping -c 3 192.168.90.9

# Should succeed (LoxiLB VM reachable)

# Test service
curl -v http://123.123.123.1:55002
```

#### Issue 4: Pods Not Running

**Symptoms:**
- Pods stuck in `Pending`, `ContainerCreating`, or `CrashLoopBackOff`

**Diagnosis:**
```bash
vagrant ssh master

# Check pod status
sudo kubectl get pods -o wide

# Describe problematic pod
sudo kubectl describe pod <pod-name>

# Check events section for errors:
# - Image pull errors
# - Scheduling failures
# - Resource constraints
```

**Solution 1: Image Pull Errors**
```bash
# Error: "Failed to pull image"
# Cause: Docker Hub rate limiting or network issues

# Solution: Pre-pull images on workers
vagrant ssh worker1
sudo k3s crictl pull ghcr.io/loxilb-io/nginx:stable
sudo k3s crictl pull ghcr.io/loxilb-io/udp-echo:latest
sudo k3s crictl pull ghcr.io/loxilb-io/alpine-socat:latest

# Delete and recreate pods
vagrant ssh master
sudo kubectl delete pod nginx-test udp-test sctp-test
sudo kubectl apply -f /vagrant/nginx.yml
sudo kubectl apply -f /vagrant/udp.yml
sudo kubectl apply -f /vagrant/sctp.yml
```

**Solution 2: Insufficient Resources**
```bash
# Error: "0/1 nodes available: insufficient cpu/memory"

# Check node resources
sudo kubectl describe node worker1

# Look for:
# Allocatable: cpu: xxx, memory: xxx
# Allocated resources: cpu: xxx, memory: xxx

# If insufficient, increase worker VM resources:
# Edit Vagrantfile:
vbox.customize ["modifyvm", :id, "--memory", 8192]  # 8GB instead of 4GB
vbox.customize ["modifyvm", :id, "--cpus", 4]       # 4 CPUs instead of 2

# Restart VMs
vagrant reload worker1
```

#### Issue 5: K3s Worker Not Joining Cluster

**Symptoms:**
- Worker VM provisions successfully but node not in cluster
- `kubectl get nodes` only shows master

**Diagnosis:**
```bash
# Check worker K3s agent status
vagrant ssh worker1
sudo systemctl status k3s-agent

# If failed, check logs
sudo journalctl -u k3s-agent -n 100

# Common errors:
# - "Unable to connect to https://192.168.80.10:6443"
# - "Invalid node token"
# - "Certificate error"
```

**Solution:**
```bash
# 1. Verify master is reachable from worker
vagrant ssh worker1
curl -k https://192.168.80.10:6443

# Should return some response (even if "Unauthorized")

# 2. Check token is correct
cat /vagrant/node-token

# Should show long token string

# 3. Restart K3s agent
sudo systemctl restart k3s-agent

# 4. Check node appears in cluster (from master)
vagrant ssh master
sudo kubectl get nodes

# 5. If still failing, re-provision worker
vagrant destroy worker1 -f
vagrant up worker1
```

#### Issue 6: One-Arm Mode Not Preserving Client IP

**Symptoms:**
- Application logs show LoxiLB IP instead of real client IP
- Expected client IP preservation not working

**Diagnosis:**
```bash
# Check service annotation
vagrant ssh master
sudo kubectl get svc nginx-lb1 -o yaml | grep lbmode

# Should show: loxilb.io/lbmode: onearm

# Check externalTrafficPolicy
sudo kubectl get svc nginx-lb1 -o yaml | grep externalTrafficPolicy

# Should show: Local

# Check LoxiLB rule mode
vagrant ssh loxilb
sudo docker exec loxilb loxicmd get lb | grep MODE

# Should show: onearm
```

**Solution:**
```bash
# If mode is not onearm, fix service annotation:
vagrant ssh master

# Edit service
sudo kubectl edit svc nginx-lb1

# Add or fix annotation:
metadata:
  annotations:
    loxilb.io/lbmode: "onearm"

spec:
  externalTrafficPolicy: Local  # Important!

# Save and exit

# Check LoxiLB updated
vagrant ssh loxilb
sudo docker exec loxilb loxicmd get lb -o wide

# MODE should now show: onearm
```

### 6.2 Debug Commands Reference

#### VM and Vagrant Commands

```bash
# Check VM status
vagrant status

# SSH into specific VM
vagrant ssh loxilb
vagrant ssh master
vagrant ssh worker1

# Restart specific VM
vagrant reload loxilb
vagrant reload master

# View VM console (for boot issues)
VBoxManage list runningvms
VBoxManage showvminfo <vm-name>

# Check VM logs
vagrant ssh <vm-name>
dmesg | tail -100
journalctl -xe
```

#### Kubernetes Debug Commands

```bash
# All on master VM (vagrant ssh master):

# Cluster info
sudo kubectl cluster-info
sudo kubectl get nodes -o wide
sudo kubectl get pods -A -o wide

# Service debugging
sudo kubectl describe svc <service-name>
sudo kubectl get endpoints <service-name>
sudo kubectl get svc <service-name> -o yaml

# Pod debugging
sudo kubectl describe pod <pod-name>
sudo kubectl logs <pod-name>
sudo kubectl logs <pod-name> --previous  # Previous container instance
sudo kubectl exec -it <pod-name> -- /bin/sh

# Events
sudo kubectl get events --sort-by='.lastTimestamp'

# Network debugging
sudo kubectl run test-pod --rm -it --image=busybox -- /bin/sh
# Inside pod:
wget -O- http://<service-cluster-ip>:port
nslookup <service-name>
```

#### LoxiLB Debug Commands

```bash
# All on loxilb VM (vagrant ssh loxilb):

# Container status
sudo docker ps | grep loxilb
sudo docker logs loxilb --tail=100

# LoxiLB state
sudo docker exec loxilb loxicmd get lb -o wide
sudo docker exec loxilb loxicmd get ep -o wide
sudo docker exec loxilb loxicmd get ct  # Connection tracking

# LoxiLB logs
sudo docker exec loxilb tail -f /var/log/loxilb.log

# API test
curl -s http://localhost:11111/netlox/v1/config/loadbalancer/all | jq
```

#### Network Debug Commands

```bash
# From any VM:

# Interface info
ip addr show
ip link show

# Routing table
ip route
ip route get <destination-ip>

# Connectivity tests
ping -c 3 <ip>
traceroute <ip>
nc -zv <ip> <port>

# Packet capture
sudo tcpdump -i eth1 -n port 55002
sudo tcpdump -i eth1 -n host 123.123.123.1

# Netfilter rules (if applicable)
sudo iptables -t nat -L -n -v
```

### 6.3 Recovery Procedures

#### Full Scenario Reset

```bash
# From host machine (scenario directory)
cd ~/loxilb-testing/loxilb/cicd/k3s-flannel-cluster

# Destroy all VMs
vagrant destroy -f

# Or use cleanup script
./rmconfig.sh

# Remove Vagrant metadata
rm -rf .vagrant/

# Remove shared files
rm -f loxilb-ip master-ip node-token k3s.yaml

# Remove host route
sudo ip route del 123.123.123.1

# Start fresh
./config.sh
```

#### Restart Services Without Full Reset

```bash
# Restart LoxiLB
vagrant ssh loxilb
sudo docker restart loxilb

# Restart K3s master
vagrant ssh master
sudo systemctl restart k3s

# Restart K3s worker
vagrant ssh worker1
sudo systemctl restart k3s-agent

# Restart kube-loxilb operator
vagrant ssh master
sudo kubectl delete pod -n kube-system -l app=loxilb
```

#### Reset Services Only

```bash
vagrant ssh master

# Delete services
sudo kubectl delete -f /vagrant/nginx.yml
sudo kubectl delete -f /vagrant/udp.yml
sudo kubectl delete -f /vagrant/sctp.yml

# Wait for cleanup
sleep 10

# Recreate services
sudo kubectl apply -f /vagrant/nginx.yml
sudo kubectl apply -f /vagrant/udp.yml
sudo kubectl apply -f /vagrant/sctp.yml

# Wait for provisioning
sleep 30

# Verify
sudo kubectl get svc
```

---

## 7. Advanced Configuration

### 7.1 Scaling Workers

#### Add More Workers

```bash
# Set number of workers before deployment
export WORKERS=3

# Deploy
./config.sh

# Workers will be created as: worker1, worker2, worker3
# IPs: 192.168.80.101, 192.168.80.102, 192.168.80.103
```

#### Add Worker After Initial Deployment

```bash
# Edit Vagrantfile, change workers variable
# Or set environment variable
export WORKERS=2

# Bring up new worker
vagrant up worker2

# Verify from master
vagrant ssh master
sudo kubectl get nodes

# Should show: master, worker1, worker2
```

### 7.2 Service Configuration Customization

#### Change Load Balancing Mode

LoxiLB supports multiple modes:

```yaml
# One-arm mode (current, recommended for same L2)
annotations:
  loxilb.io/lbmode: "onearm"

# Full NAT mode (both SNAT and DNAT)
annotations:
  loxilb.io/lbmode: "fullnat"

# Default mode (standard NAT)
annotations:
  loxilb.io/lbmode: "default"
```

**When to Use:**
- **onearm**: Same L2 domain, preserves client IP, best performance
- **fullnat**: Different networks, needs SNAT for return path
- **default**: Standard NAT behavior

#### Static IP Assignment

```yaml
apiVersion: v1
kind: Service
metadata:
  name: nginx-lb1
  annotations:
    loxilb.io/lbmode: "onearm"
    loxilb.io/staticIP: "123.123.123.10"  # Request specific IP
spec:
  # ... rest of config
```

**Important**: Ensure IP is within CIDR pool (123.123.123.0/24).

#### Session Persistence

```yaml
metadata:
  annotations:
    loxilb.io/lbmode: "onearm"
    loxilb.io/sessionAffinity: "client"  # Client IP affinity
    loxilb.io/timeout: "3600"             # Session timeout (seconds)
```

#### Health Check Configuration

```yaml
metadata:
  annotations:
    loxilb.io/liveness: "yes"            # Enable health checks
    loxilb.io/livenessProbeType: "http"  # HTTP, TCP, or UDP
    loxilb.io/livenessProbePort: "80"    # Port to check
    loxilb.io/livenessPath: "/health"    # HTTP path
    loxilb.io/livenessInterval: "10"     # Seconds between probes
    loxilb.io/livenessTimeout: "5"       # Probe timeout
    loxilb.io/livenessRetries: "3"       # Retries before marking down
```

### 7.3 Expanding VIP Pool

```bash
# Edit kube-loxilb deployment
vagrant ssh master
sudo kubectl edit deployment -n kube-system kube-loxilb

# Find args section and change cidrPools:

# Single pool, larger range:
args:
  - --cidrPools=defaultPool=123.123.0.0/16  # 65,534 IPs

# Multiple pools:
args:
  - --cidrPools=defaultPool=123.123.123.0/24,premiumPool=124.124.124.0/24

# Then services can request specific pool:
metadata:
  annotations:
    loxilb.io/ipam: "premiumPool"
```

### 7.4 Resource Tuning

#### Increase VM Resources

Edit `Vagrantfile` before deployment:

```ruby
# For LoxiLB VM
loxilb.vm.provider :virtualbox do |vbox|
  vbox.customize ["modifyvm", :id, "--memory", 8192]  # 8GB
  vbox.customize ["modifyvm", :id, "--cpus", 6]       # 6 CPUs
end

# For worker VMs
worker.vm.provider :virtualbox do |vbox|
  vbox.customize ["modifyvm", :id, "--memory", 8192]  # 8GB
  vbox.customize ["modifyvm", :id, "--cpus", 4]       # 4 CPUs
end
```

Then:
```bash
vagrant reload <vm-name>
```

#### Adjust Pod Resource Limits

```yaml
apiVersion: v1
kind: Pod
metadata:
  name: nginx-test
spec:
  containers:
    - name: nginx-test
      image: ghcr.io/loxilb-io/nginx:stable
      resources:
        requests:
          cpu: "100m"
          memory: "128Mi"
        limits:
          cpu: "500m"
          memory: "512Mi"
```

### 7.5 Multi-Protocol Service Example

Single service with multiple ports:

```yaml
apiVersion: v1
kind: Service
metadata:
  name: multi-protocol-lb
  annotations:
    loxilb.io/lbmode: "onearm"
spec:
  loadBalancerClass: loxilb.io/loxilb
  externalTrafficPolicy: Local
  selector:
    app: multi-server
  ports:
    - name: http
      port: 80
      protocol: TCP
      targetPort: 8080
    - name: https
      port: 443
      protocol: TCP
      targetPort: 8443
    - name: dns-udp
      port: 53
      protocol: UDP
      targetPort: 5353
  type: LoadBalancer
```

---

## 8. Appendix

### 8.1 Complete Configuration File Reference

#### Vagrantfile

```ruby
# -*- mode: ruby -*-
# vi: set ft=ruby :

workers = (ENV['WORKERS'] || "1").to_i
box_name = (ENV['VAGRANT_BOX'] || "sysnet4admin/Ubuntu-k8s")
box_version = "0.7.1"

Vagrant.configure("2") do |config|
  config.vm.box = "#{box_name}"
  config.vm.box_version = "#{box_version}"

  # LoxiLB VM
  config.vm.define "loxilb" do |loxilb|
    loxilb.vm.hostname = 'llb1'
    loxilb.vm.network :private_network, ip: "192.168.80.9", :netmask => "255.255.255.0"
    loxilb.vm.network :private_network, ip: "192.168.90.9", :netmask => "255.255.255.0"
    loxilb.vm.provision :shell, :path => "loxilb.sh"
    loxilb.vm.provider :virtualbox do |vbox|
        vbox.customize ["modifyvm", :id, "--memory", 6000]
        vbox.customize ["modifyvm", :id, "--cpus", 4]
    end
  end

  # K3s Master VM
  config.vm.define "master" do |master|
    master.vm.hostname = 'master'
    master.vm.network :private_network, ip: "192.168.80.10", :netmask => "255.255.255.0"
    master.vm.provision :shell, :path => "master.sh"
    master.vm.provider :virtualbox do |vbox|
        vbox.customize ["modifyvm", :id, "--memory", 4096]
        vbox.customize ["modifyvm", :id, "--cpus", 2]
    end
  end

  # K3s Worker VMs (dynamic based on WORKERS env var)
  (1..workers).each do |node_number|
    config.vm.define "worker#{node_number}" do |worker|
      worker.vm.hostname = "worker#{node_number}"
      ip = node_number + 100
      worker.vm.network :private_network, ip: "192.168.80.#{ip}", :netmask => "255.255.255.0"
      worker.vm.provision :shell, :path => "worker.sh"
      worker.vm.provider :virtualbox do |vbox|
          vbox.customize ["modifyvm", :id, "--memory", 4096]
          vbox.customize ["modifyvm", :id, "--cpus", 2]
      end
    end
  end
end
```

#### wait_ready.sh

```bash
#!/bin/bash

# Wait for all system pods to be ready
while true; do
  not_ready=$(sudo kubectl get pods -n kube-system --no-headers | grep -v Running | grep -v Completed | wc -l)

  if [ "$not_ready" -eq 0 ]; then
    echo "All system pods are ready"
    break
  fi

  echo "Waiting for $not_ready pods to be ready..."
  sleep 5
done

# Additional wait for services to stabilize
sleep 10
```

### 8.2 Command Reference

#### Vagrant Commands

```bash
# VM lifecycle
vagrant up [vm-name]          # Start VM(s)
vagrant halt [vm-name]         # Stop VM(s)
vagrant reload [vm-name]       # Restart VM(s)
vagrant destroy -f [vm-name]   # Delete VM(s)
vagrant status                 # Show VM status
vagrant ssh <vm-name>          # SSH into VM

# Provisioning
vagrant provision [vm-name]    # Re-run provisioning scripts
vagrant reload --provision     # Restart and re-provision

# Global commands
vagrant global-status          # List all Vagrant VMs
vagrant global-status --prune  # Clean up stale entries
```

#### kubectl Commands (Run on Master)

```bash
# Cluster info
kubectl cluster-info
kubectl get nodes -o wide
kubectl version

# Service management
kubectl get svc [-n namespace]
kubectl describe svc <name>
kubectl get endpoints <service-name>
kubectl get svc <name> -o yaml

# Pod management
kubectl get pods [-n namespace] [-o wide]
kubectl describe pod <name>
kubectl logs <pod-name> [-f]
kubectl exec -it <pod-name> -- /bin/sh

# Debugging
kubectl get events [--sort-by='.lastTimestamp']
kubectl top nodes
kubectl top pods
kubectl run test --rm -it --image=busybox -- /bin/sh
```

#### LoxiLB Commands (loxicmd)

```bash
# On loxilb VM: sudo docker exec loxilb loxicmd <command>

# Load balancer rules
loxicmd get lb [-o wide]
loxicmd get ep [-o wide]
loxicmd get ct              # Connection tracking

# Create LB rule (manual)
loxicmd create lb <vip> --tcp=<ext_port>:<backend_port> \
  --endpoints=<ip>:<port> --mode=[onearm|fullnat|default]

# Delete LB rule
loxicmd delete lb <vip> --tcp=<ext_port>:<backend_port>
```

### 8.3 Architecture Diagrams

#### Data Flow for TCP Service (One-Arm Mode)

```
1. Client Request:
   Host (any IP) → 123.123.123.1:55002

2. Host Routing:
   Route lookup: 123.123.123.1 via 192.168.90.9
   Forward to: LoxiLB VM (192.168.90.9)

3. LoxiLB Receives on 192.168.80.9:
   Lookup: LB rule for 123.123.123.1:55002
   Select backend: 10.42.1.5:80 (nginx pod)
   Apply DNAT: 123.123.123.1:55002 → 10.42.1.5:80
   Preserve source IP: Client IP unchanged

4. Forward to Pod:
   LoxiLB → 10.42.1.5:80 (via Flannel overlay)
   Pod sees: Source IP = Client IP (preserved!)

5. Response Path (Direct):
   Pod → Client (directly, not via LoxiLB)
   Flannel routes: 10.42.1.5 → Gateway → Client

Benefits of One-Arm:
- Preserves client IP (no SNAT)
- Asymmetric routing (response bypasses LB)
- Better performance (no LB on return path)
- Requires same L2 domain
```

#### Cluster Communication Flow

```
Component Interactions:

1. Service Creation:
   kubectl apply → API Server (master)
   → Controller Manager detects LoadBalancer service
   → kube-loxilb watches service
   → Allocates IP from pool (123.123.123.1)
   → Calls LoxiLB API (192.168.80.9:11111)
   → LoxiLB creates eBPF rule
   → Updates service status with EXTERNAL-IP

2. Traffic Flow:
   Client → VIP → LoxiLB → Pod
   Pod → Client (direct return)

3. Health Monitoring:
   LoxiLB → Pod health checks
   → Marks unhealthy endpoints inactive
   → kube-loxilb syncs endpoint changes
```

### 8.4 Troubleshooting Quick Reference

| Symptom | Diagnosis | Solution |
|---------|-----------|----------|
| VMs won't start | VT-x disabled | Enable in BIOS |
| Service pending | kube-loxilb can't reach LoxiLB | Check connectivity, restart kube-loxilb |
| Can't access from host | Missing route | `sudo ip route add 123.123.123.1 via 192.168.90.9` |
| Pods not running | Image pull errors | Pre-pull images on workers |
| Worker not joining | Token/connectivity issues | Restart k3s-agent, check master reachable |
| Client IP not preserved | Wrong LB mode | Set `loxilb.io/lbmode: "onearm"` |

### 8.5 Comparison: One-Arm vs FULLNAT

| Aspect | One-Arm Mode | FULLNAT Mode |
|--------|--------------|--------------|
| **SNAT** | No | Yes |
| **DNAT** | Yes | Yes |
| **Client IP** | Preserved | Translated to LB IP |
| **Return Path** | Direct to client | Via LoxiLB |
| **Performance** | Better (asymmetric) | Good (symmetric) |
| **Network Requirement** | Same L2 domain | Can span networks |
| **Use Case** | Internal services, same VLAN | External services, different networks |
| **Configuration** | `loxilb.io/lbmode: "onearm"` | `loxilb.io/lbmode: "fullnat"` |

### 8.6 Acronyms and Terminology

| Term | Definition |
|------|------------|
| **CNI** | Container Network Interface - Kubernetes networking plugin |
| **DNAT** | Destination NAT - Translate destination IP/port |
| **DSR** | Direct Server Return - Server responds directly to client |
| **Flannel** | Simple overlay network CNI using VXLAN |
| **K3s** | Lightweight Kubernetes distribution (< 40MB binary) |
| **kube-loxilb** | Kubernetes operator for LoxiLB integration |
| **LoxiLB** | eBPF-based load balancer |
| **One-Arm** | LB mode with DNAT only, no SNAT (preserves client IP) |
| **SCTP** | Stream Control Transmission Protocol (for telco/5G) |
| **SNAT** | Source NAT - Translate source IP |
| **VIP** | Virtual IP - Service external IP |
| **Vagrant** | VM orchestration tool |

### 8.7 References and Resources

#### Official Documentation
- **LoxiLB**: https://loxilb-io.github.io/loxilbdocs/
- **K3s**: https://docs.k3s.io/
- **Vagrant**: https://www.vagrantup.com/docs
- **Flannel**: https://github.com/flannel-io/flannel

#### Related Scenarios
- **k3s-flannel**: External LoxiLB with BGP (single K3s VM)
- **k3s-flannel-incluster**: LoxiLB inside K3s cluster
- **k3s-calico-incluster**: Same pattern with Calico CNI

#### Community and Support
- **LoxiLB GitHub**: https://github.com/loxilb-io/loxilb
- **Issues**: https://github.com/loxilb-io/loxilb/issues

---

## Conclusion

This guide provides a comprehensive reference for deploying a multi-node K3s cluster with external LoxiLB load balancing using Vagrant. The scenario demonstrates production-ready patterns including multi-protocol support (TCP/UDP/SCTP), one-arm load balancing for optimal performance, and seamless Kubernetes integration via kube-loxilb.

**Key Takeaways:**

1. **Multi-Node Pattern**: Scalable architecture with dedicated master and configurable workers
2. **External LoxiLB**: Load balancer runs outside cluster for centralized management
3. **One-Arm Mode**: Preserves client source IP with direct return path for best performance
4. **Multi-Protocol**: Supports TCP, UDP, and SCTP (critical for telco/5G workloads)
5. **Vagrant Automation**: Complete infrastructure as code with easy scaling

**Deployment Summary:**
- **Setup Time**: 15-20 minutes
- **Resource Requirements**: 14GB RAM minimum (1 worker)
- **Scalability**: Add workers with single environment variable
- **Production Ready**: Suitable for development, testing, and staging environments

For production deployments, consider adding BGP routing (see k3s-flannel scenario), high availability with multiple LoxiLB instances, and monitoring with Prometheus.

---

**Document Version**: 1.0
**Last Updated**: 2026-01-06
**Validated With**: K3s v1.28+, LoxiLB v0.9.x, Vagrant 2.3+, VirtualBox 6.1+
**Feedback**: https://github.com/loxilb-io/loxilb/issues
