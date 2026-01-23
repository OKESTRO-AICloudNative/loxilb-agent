# LoxiLB Knowledge Generation Agent Design
## Automated Cisco-Style Documentation from CICD Scenarios

**Version**: 1.0
**Date**: 2025-12-28
**Purpose**: Transform verified CICD test scenarios into professional, user-friendly documentation

---

## Executive Summary

The **LoxiLB Knowledge Generation Agent** is a specialized Claude Code agent that automatically extracts knowledge from the `cicd/` folder and generates **Cisco-style documentation** - comprehensive guides with detailed topologies, step-by-step configurations, and troubleshooting procedures.

**Key Problem Solved**: Users currently struggle to understand CICD test scenarios because they're written for automation (shell scripts, internal commands) rather than human learning.

**Solution**: Automated transformation into professional documentation with:
- Network topology diagrams (Mermaid + ASCII art)
- Step-by-step configuration procedures
- Command explanations and rationale
- Expected outputs and validation steps
- Troubleshooting guides
- Real-world use case mapping

---

## 1. CICD Folder Analysis

### 1.1 Current Structure (100+ Test Scenarios)

```
cicd/
├── Kubernetes Integration (25 scenarios)
│   ├── k3s-flannel-incluster/
│   ├── k3s-calico-incluster/
│   ├── k8s-calico-ipvs/
│   └── ...
│
├── Protocol Testing (20 scenarios)
│   ├── sctpmh/              # SCTP multi-homing
│   ├── sctplb/              # SCTP load balancing
│   ├── udplb-quiccid/       # QUIC load balancing
│   └── tcplb/               # TCP load balancing
│
├── Advanced Networking (15 scenarios)
│   ├── ipsec-e2e/           # IPSec end-to-end
│   ├── nat64tcp/            # NAT64 support
│   ├── cluster-intKA/       # HA clustering
│   └── ...
│
├── Performance Testing (10 scenarios)
│   ├── tcpsctpperf/
│   ├── iperf3lb/
│   └── tcpkali/
│
└── Enterprise Features (30 scenarios)
    ├── httpsproxy/          # L7 HTTPS proxy
    ├── ipmasquerade/        # IP masquerading
    ├── egresslb/            # Egress load balancing
    └── ...
```

### 1.2 Typical Scenario Structure

Each scenario contains:
```
k3s-flannel-incluster/
├── Vagrantfile              # Infrastructure definition (VMs, IPs, network)
├── config.sh                # Setup automation script
├── validation.sh            # Test validation commands
├── rmconfig.sh              # Cleanup script
├── kube-loxilb.yml          # K8s controller configuration
├── loxilb.yml               # LoxiLB deployment manifest
├── nginx.yml                # Sample application manifests
├── sctp.yml, udp.yml, ...   # Service examples
└── [existing docs]          # Some have .md/.mmd already
```

### 1.3 Knowledge Extraction Opportunities

From each scenario, we can extract:

| Source File | Knowledge to Extract | Documentation Section |
|-------------|---------------------|----------------------|
| **Vagrantfile** | Network topology, IP schemes, node roles | Topology Overview, Network Diagram |
| **config.sh** | Setup steps, dependencies, initialization | Prerequisites, Installation Steps |
| ***.yml (K8s manifests)** | Service configurations, annotations | Configuration Examples, Best Practices |
| **validation.sh** | Expected behaviors, test commands | Verification Steps, Troubleshooting |
| **Common functions** | Reusable patterns, helper scripts | Advanced Techniques, Automation |

---

## 2. Cisco-Style Documentation Template

### 2.1 Standard Document Structure

```markdown
# {Scenario Name} - Configuration Guide

## Table of Contents
1. Overview
2. Network Topology
3. Prerequisites
4. Configuration Procedures
5. Verification Steps
6. Troubleshooting
7. Advanced Configuration
8. Appendix

---

## 1. Overview

### 1.1 Purpose
[What this scenario accomplishes]

### 1.2 Use Cases
- Production use case 1
- Production use case 2
- When to use this deployment pattern

### 1.3 Technology Stack
- LoxiLB version: X.Y.Z
- Kubernetes: v1.28+
- CNI: Flannel/Calico/Cilium
- Protocols: TCP/UDP/SCTP/QUIC

---

## 2. Network Topology

### 2.1 Topology Diagram

```mermaid
graph TB
    subgraph "Kubernetes Cluster"
        Master1[Master Node<br/>10.0.0.10]
        Worker1[Worker Node 1<br/>10.0.0.20]
        Worker2[Worker Node 2<br/>10.0.0.21]
    end

    subgraph "LoxiLB Layer"
        LLB1[LoxiLB-1<br/>192.168.80.100]
        LLB2[LoxiLB-2<br/>192.168.80.101]
    end

    External[External Client<br/>192.168.80.1]

    External -->|Service IP: 123.123.123.1| LLB1
    External -->|Service IP: 123.123.123.1| LLB2
    LLB1 -->|BGP Peering| Master1
    LLB2 -->|BGP Peering| Master1
    LLB1 -.->|Backend Pool| Worker1
    LLB1 -.->|Backend Pool| Worker2
```

### 2.2 Network Addressing

| Component | Interface | IP Address | Subnet | Gateway |
|-----------|-----------|------------|--------|---------|
| Master Node | eth0 | 10.0.0.10 | 10.0.0.0/24 | 10.0.0.1 |
| Worker Node 1 | eth0 | 10.0.0.20 | 10.0.0.0/24 | 10.0.0.1 |
| Worker Node 2 | eth0 | 10.0.0.21 | 10.0.0.0/24 | 10.0.0.1 |
| LoxiLB-1 | eth0 | 192.168.80.100 | 192.168.80.0/24 | 192.168.80.1 |
| LoxiLB-2 | eth0 | 192.168.80.101 | 192.168.80.0/24 | 192.168.80.1 |
| Service VIP | - | 123.123.123.1 | - | - |

### 2.3 Traffic Flow

```
Client Request → LoxiLB (External) → eBPF Processing →
→ DNAT to Backend Pod → Response via same path
```

---

## 3. Prerequisites

### 3.1 Hardware Requirements
- CPU: 2 cores per node (minimum)
- RAM: 4GB per node (minimum)
- Storage: 20GB per node
- Network: 1Gbps connectivity

### 3.2 Software Requirements
- Operating System: Ubuntu 20.04/22.04 LTS
- Kubernetes: v1.28 or later
- Docker/containerd runtime
- kubectl CLI tool

### 3.3 Network Requirements
- Routable network between cluster and LoxiLB nodes
- BGP peering capability (if using BGP mode)
- Firewall rules allowing LoxiLB ports (8080, 11111, 179 for BGP)

---

## 4. Configuration Procedures

### 4.1 Infrastructure Setup

**Step 1: Deploy Kubernetes Cluster**

```bash
# Initialize K3s master node
curl -sfL https://get.k3s.io | sh -s - server \
  --disable servicelb \
  --disable traefik \
  --flannel-backend=vxlan \
  --node-ip=10.0.0.10

# Export kubeconfig
export KUBECONFIG=/etc/rancher/k3s/k3s.yaml

# Verify cluster status
kubectl get nodes
```

**Expected Output:**
```
NAME      STATUS   ROLES                  AGE   VERSION
master1   Ready    control-plane,master   1m    v1.28.5+k3s1
```

**Step 2: Deploy LoxiLB External LoadBalancer**

```bash
# Deploy LoxiLB as standalone container
docker run -u root --cap-add SYS_ADMIN \
  --restart unless-stopped \
  --privileged \
  --name loxilb \
  -v /dev/log:/dev/log \
  -p 11111:11111 \
  -p 179:179 \
  -d ghcr.io/loxilb-io/loxilb:latest
```

**Rationale**: External deployment provides better fault isolation and allows LoxiLB to serve multiple clusters.

**Step 3: Deploy kube-loxilb Controller**

```bash
# Create kube-loxilb deployment
kubectl apply -f - <<EOF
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
  - apiGroups:
      - ""
    resources:
      - nodes
      - pods
      - endpoints
      - services
      - services/status
    verbs:
      - get
      - watch
      - list
      - patch
      - update
---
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
      serviceAccountName: kube-loxilb
      containers:
      - name: kube-loxilb
        image: ghcr.io/loxilb-io/kube-loxilb:latest
        args:
          - --loxiURL=http://192.168.80.100:11111
          - --externalCIDR=123.123.123.1/32
        resources:
          limits:
            memory: "128Mi"
            cpu: "500m"
EOF
```

**Key Configuration Parameters:**
- `--loxiURL`: External LoxiLB API endpoint
- `--externalCIDR`: IP pool for service allocation

### 4.2 Application Deployment

**Step 4: Deploy Sample Application**

```bash
# Deploy nginx pods
kubectl apply -f - <<EOF
apiVersion: apps/v1
kind: Deployment
metadata:
  name: nginx-deployment
spec:
  replicas: 3
  selector:
    matchLabels:
      app: nginx
  template:
    metadata:
      labels:
        app: nginx
    spec:
      containers:
      - name: nginx
        image: nginx:latest
        ports:
        - containerPort: 80
EOF
```

**Step 5: Create LoadBalancer Service**

```bash
# Create service with LoxiLB annotations
kubectl apply -f - <<EOF
apiVersion: v1
kind: Service
metadata:
  name: nginx-service
  annotations:
    loxilb.io/lbmode: "default"
spec:
  type: LoadBalancer
  loadBalancerClass: loxilb.io/loxilb
  selector:
    app: nginx
  ports:
    - protocol: TCP
      port: 80
      targetPort: 80
EOF
```

**Service Configuration Breakdown:**
- `type: LoadBalancer`: Triggers LoxiLB IP allocation
- `loadBalancerClass: loxilb.io/loxilb`: Routes to LoxiLB controller
- `loxilb.io/lbmode`: Load balancing mode (default, onearm, fullproxy)

---

## 5. Verification Steps

### 5.1 Verify LoxiLB Deployment

```bash
# Check LoxiLB container status
docker ps | grep loxilb
```

**Expected Output:**
```
CONTAINER ID   IMAGE                              STATUS         PORTS
abc123def456   ghcr.io/loxilb-io/loxilb:latest   Up 5 minutes   0.0.0.0:11111->11111/tcp
```

### 5.2 Verify Kubernetes Service

```bash
# Check service external IP assignment
kubectl get svc nginx-service
```

**Expected Output:**
```
NAME            TYPE           CLUSTER-IP      EXTERNAL-IP      PORT(S)        AGE
nginx-service   LoadBalancer   10.43.123.45    123.123.123.1    80:32001/TCP   2m
```

### 5.3 Verify Load Balancer Configuration

```bash
# Query LoxiLB API for load balancer status
curl -s http://192.168.80.100:11111/netlox/v1/config/loadbalancer/all | jq
```

**Expected Output:**
```json
{
  "lbAttr": [
    {
      "serviceArguments": {
        "externalIP": "123.123.123.1",
        "port": 80,
        "protocol": "tcp",
        "sel": 0
      },
      "endpoints": [
        {
          "endpointIP": "10.42.0.5",
          "targetPort": 80,
          "weight": 1
        },
        {
          "endpointIP": "10.42.1.6",
          "targetPort": 80,
          "weight": 1
        }
      ]
    }
  ]
}
```

### 5.4 End-to-End Connectivity Test

```bash
# Test service accessibility from external client
curl http://123.123.123.1
```

**Expected Output:**
```html
<!DOCTYPE html>
<html>
<head>
<title>Welcome to nginx!</title>
...
```

### 5.5 Load Distribution Verification

```bash
# Send multiple requests and observe distribution
for i in {1..10}; do
  curl -s http://123.123.123.1 | grep -o "Server: [^<]*"
done
```

**Expected Behavior**: Requests distributed across backend pods (round-robin by default)

---

## 6. Troubleshooting

### 6.1 Common Issues

#### Issue 1: Service External IP Stuck in "Pending"

**Symptoms:**
```bash
kubectl get svc
NAME            TYPE           EXTERNAL-IP   PORT(S)
nginx-service   LoadBalancer   <pending>     80:32001/TCP
```

**Diagnosis Steps:**
```bash
# 1. Check kube-loxilb controller logs
kubectl logs -n kube-system -l app=loxilb

# 2. Verify LoxiLB API connectivity
curl http://192.168.80.100:11111/netlox/v1/config/loadbalancer/all

# 3. Check IP pool configuration
kubectl get configmap -n kube-system kube-loxilb-config -o yaml
```

**Common Causes:**
1. **LoxiLB API unreachable**: Check network connectivity, firewall rules
2. **IP pool exhausted**: Expand `--externalCIDR` range
3. **kube-loxilb permissions**: Verify RBAC configuration

**Resolution:**
```bash
# Restart kube-loxilb controller
kubectl rollout restart -n kube-system deployment/kube-loxilb

# Verify controller reconnection
kubectl logs -n kube-system -l app=loxilb --tail=50 | grep "Connected to LoxiLB"
```

#### Issue 2: Traffic Not Reaching Backends

**Symptoms:** Service IP responds but returns errors or timeouts

**Diagnosis Steps:**
```bash
# 1. Verify backend endpoints
kubectl get endpoints nginx-service

# 2. Check LoxiLB endpoint configuration
curl http://192.168.80.100:11111/netlox/v1/config/endpoint/all

# 3. Test backend pod connectivity directly
kubectl run -it --rm debug --image=busybox --restart=Never -- \
  wget -O- http://10.42.0.5:80

# 4. Check eBPF program status on LoxiLB
docker exec loxilb bpftool prog list | grep loxilb
```

**Common Causes:**
1. **Pod network unreachable from LoxiLB**: Verify routing or BGP peering
2. **eBPF program not loaded**: Check kernel version compatibility
3. **Backend health check failures**: Verify pod readiness

**Resolution:**
```bash
# If BGP mode, verify peering status
docker exec loxilb gobgp neighbor
```

#### Issue 3: Connection Persistence Not Working

**Symptoms:** Subsequent requests from same client go to different backends

**Diagnosis:**
```bash
# Check service session affinity configuration
kubectl get svc nginx-service -o yaml | grep -A 5 sessionAffinity
```

**Resolution:**
```bash
# Enable client IP based session affinity
kubectl patch svc nginx-service -p '{"spec":{"sessionAffinity":"ClientIP"}}'

# Or use LoxiLB annotation for advanced persistence
kubectl annotate svc nginx-service loxilb.io/session-affinity="hash-src-ip"
```

### 6.2 Debug Commands Reference

| Issue | Command | Purpose |
|-------|---------|---------|
| Service not created | `kubectl describe svc <name>` | View events and errors |
| LoxiLB not responding | `docker logs loxilb` | Check LoxiLB container logs |
| eBPF issues | `docker exec loxilb dmesg \| tail -50` | Kernel eBPF verifier errors |
| Connection tracking | `docker exec loxilb loxicmd get ct` | View active connections |
| Load balancer rules | `curl http://<loxilb>:11111/netlox/v1/config/loadbalancer/all` | API query |

---

## 7. Advanced Configuration

### 7.1 BGP-Based Service Advertisement

For production deployments, use BGP to advertise service IPs:

**LoxiLB BGP Configuration:**
```yaml
# gobgp.yaml
global:
  config:
    as: 64512
    router-id: 192.168.80.100

neighbors:
  - config:
      neighbor-address: 10.0.0.10
      peer-as: 64513
```

**kube-loxilb BGP Mode:**
```bash
kubectl set env -n kube-system deployment/kube-loxilb \
  ARGS="--loxiURL=http://192.168.80.100:11111 --setBGP=65100"
```

### 7.2 Multi-Homing for SCTP Services

Enable SCTP multi-homing for telco workloads:

```yaml
apiVersion: v1
kind: Service
metadata:
  name: sctp-service
  annotations:
    loxilb.io/multihoming: "true"
    loxilb.io/multus-nets: "net1,net2"
spec:
  type: LoadBalancer
  loadBalancerClass: loxilb.io/loxilb
  ports:
    - protocol: SCTP
      port: 38412
      targetPort: 38412
```

### 7.3 Session Persistence Strategies

**Option 1: Source IP Hash (Layer 3)**
```yaml
metadata:
  annotations:
    loxilb.io/session-affinity: "hash-src-ip"
    loxilb.io/timeout: "3600"
```

**Option 2: Cookie-Based (Layer 7)**
```yaml
metadata:
  annotations:
    loxilb.io/lbmode: "fullproxy"
    loxilb.io/cookie-persistence: "true"
```

### 7.4 Health Check Configuration

Custom health check for backend pods:

```yaml
metadata:
  annotations:
    loxilb.io/health-check-type: "http"
    loxilb.io/health-check-path: "/health"
    loxilb.io/health-check-interval: "10"
    loxilb.io/health-check-retries: "3"
```

---

## 8. Appendix

### 8.1 Complete Configuration Files

**Appendix A: kube-loxilb.yml**
```yaml
[Full YAML content from scenario]
```

**Appendix B: Sample Service Manifests**
```yaml
[Complete service examples: TCP, UDP, SCTP]
```

### 8.2 Automation Scripts

**Appendix C: Automated Deployment Script**
```bash
#!/bin/bash
# deploy-loxilb.sh - One-command deployment

set -e

# Configuration
LOXILB_IP="192.168.80.100"
EXTERNAL_CIDR="123.123.123.0/24"

# Deploy LoxiLB container
docker run -u root --cap-add SYS_ADMIN \\
  --restart unless-stopped --privileged \\
  --name loxilb -p 11111:11111 \\
  -d ghcr.io/loxilb-io/loxilb:latest

# Deploy kube-loxilb controller
kubectl apply -f kube-loxilb.yml

echo "LoxiLB deployment complete!"
```

### 8.3 Network Diagrams

**Appendix D: ASCII Art Topology**
```
                 Internet
                     |
                     v
          +----------+----------+
          |   External Router   |
          +----------+----------+
                     |
        192.168.80.0/24 Network
                     |
       +-------------+-------------+
       |                           |
   [LoxiLB-1]                 [LoxiLB-2]
   .80.100                    .80.101
       |                           |
       +-------------+-------------+
                     |
              BGP Peering
                     |
          +----------+----------+
          |  Kubernetes Master  |
          +----------+----------+
                10.0.0.10
                     |
        10.0.0.0/24 Pod Network
                     |
       +-------------+-------------+
       |                           |
   [Worker-1]                  [Worker-2]
   .0.20                       .0.21
       |                           |
    [Pod-A]                     [Pod-B]
   10.42.0.5                   10.42.1.6
```

### 8.4 Reference Information

**Appendix E: LoxiLB Annotations Reference**

| Annotation | Purpose | Values | Example |
|------------|---------|--------|---------|
| `loxilb.io/lbmode` | Load balancing mode | default, onearm, fullproxy | `default` |
| `loxilb.io/session-affinity` | Persistence method | hash-src-ip, cookie | `hash-src-ip` |
| `loxilb.io/timeout` | Session timeout (seconds) | Integer | `3600` |
| `loxilb.io/multihoming` | Enable SCTP multi-homing | true, false | `true` |

**Appendix F: Port Reference**

| Port | Protocol | Purpose |
|------|----------|---------|
| 11111 | TCP | LoxiLB REST API |
| 179 | TCP | BGP peering |
| 8080 | TCP | LoxiLB metrics/status |

---

## Related Documentation
- [LoxiLB Architecture Guide](../architecture/overview.md)
- [Kubernetes Integration](../k8s/integration.md)
- [Protocol Support Matrix](../protocols/support.md)
- [Troubleshooting Guide](../troubleshooting/common-issues.md)

---

**Document Revision**: 1.0
**Last Updated**: 2025-12-28
**Scenario Status**: Production-Ready ✅
```

---

## 3. Knowledge Generation Agent Architecture

### 3.1 Agent Workflow

```
┌─────────────────────────────────────────────────────────────┐
│           LoxiLB Knowledge Generation Agent                  │
└─────────────────────────────────────────────────────────────┘
                            │
                            ▼
            ┌───────────────────────────────┐
            │   1. Scenario Discovery       │
            │   - Scan cicd/ folder         │
            │   - Categorize by type        │
            │   - Prioritize by importance  │
            └───────────┬───────────────────┘
                        │
                        ▼
            ┌───────────────────────────────┐
            │   2. File Analysis            │
            │   - Parse Vagrantfile         │
            │   - Extract from config.sh    │
            │   - Analyze YAML manifests    │
            │   - Read validation.sh        │
            └───────────┬───────────────────┘
                        │
                        ▼
            ┌───────────────────────────────┐
            │   3. Knowledge Extraction     │
            │   - Network topology          │
            │   - Configuration steps       │
            │   - Verification commands     │
            │   - Troubleshooting patterns  │
            └───────────┬───────────────────┘
                        │
                        ▼
            ┌───────────────────────────────┐
            │   4. Documentation Generation │
            │   - Cisco-style template      │
            │   - Mermaid diagrams          │
            │   - ASCII art topology        │
            │   - Code examples             │
            └───────────┬───────────────────┘
                        │
                        ▼
            ┌───────────────────────────────┐
            │   5. Quality Validation       │
            │   - Technical accuracy        │
            │   - Completeness check        │
            │   - Example verification      │
            │   - Cross-reference links     │
            └───────────┬───────────────────┘
                        │
                        ▼
            ┌───────────────────────────────┐
            │   6. WeKnora Integration      │
            │   - Upload to knowledge base  │
            │   - Tag and categorize        │
            │   - Create FAQ entries        │
            └───────────────────────────────┘
```

### 3.2 Extraction Patterns

#### Pattern 1: Network Topology from Vagrantfile

```python
# Agent extraction logic
def extract_topology(vagrantfile_path):
    """
    Parse Vagrantfile to extract network topology
    """
    topology = {
        "nodes": [],
        "networks": [],
        "connections": []
    }

    # Parse VM definitions
    vm_pattern = r'config\.vm\.define\s+"([^"]+)".*?ip:\s+"([^"]+)"'

    # Parse network definitions
    network_pattern = r'private_network.*?ip:\s+"([^"]+)"'

    # Extract node roles from naming conventions
    # master1 → Kubernetes Master
    # worker1 → Kubernetes Worker
    # llb1 → LoxiLB External LoadBalancer
    # host1 → External Client/Router

    return topology
```

#### Pattern 2: Configuration Steps from config.sh

```python
def extract_config_steps(config_sh_path):
    """
    Extract human-readable configuration procedures
    from automation scripts
    """
    steps = []

    # Identify key operations
    patterns = {
        "kubernetes_install": r'curl.*get\.k3s\.io',
        "loxilb_deploy": r'docker run.*loxilb',
        "kubectl_apply": r'kubectl apply -f',
        "service_create": r'kubectl create.*service',
    }

    # Extract commands and add context/rationale
    for operation, pattern in patterns.items():
        if match := re.search(pattern, content):
            step = {
                "title": operation.replace("_", " ").title(),
                "command": match.group(0),
                "rationale": get_rationale(operation),
                "expected_output": get_expected_output(operation)
            }
            steps.append(step)

    return steps
```

#### Pattern 3: Service Configuration from YAML

```python
def extract_service_config(yaml_path):
    """
    Extract and explain service configuration
    """
    with open(yaml_path) as f:
        manifest = yaml.safe_load(f)

    config_guide = {
        "service_type": manifest['spec']['type'],
        "annotations": {},
        "ports": [],
        "advanced_features": []
    }

    # Extract LoxiLB-specific annotations
    if annotations := manifest['metadata'].get('annotations', {}):
        for key, value in annotations.items():
            if key.startswith('loxilb.io/'):
                config_guide['annotations'][key] = {
                    "value": value,
                    "explanation": get_annotation_explanation(key),
                    "use_case": get_annotation_use_case(key)
                }

    return config_guide
```

#### Pattern 4: Validation from validation.sh

```python
def extract_verification_steps(validation_sh_path):
    """
    Convert test validation into user verification procedures
    """
    verification = []

    # Map internal test commands to user-friendly checks
    command_map = {
        r'kubectl get.*svc': {
            "user_command": "kubectl get svc <service-name>",
            "purpose": "Verify service external IP assignment",
            "expected": "EXTERNAL-IP should show assigned IP"
        },
        r'curl.*http': {
            "user_command": "curl http://<service-ip>",
            "purpose": "Test end-to-end connectivity",
            "expected": "Application response (e.g., nginx welcome page)"
        },
        r'loxicmd get lb': {
            "user_command": "loxicmd get lb -o wide",
            "purpose": "Verify load balancer configuration",
            "expected": "Load balancer rules with backend endpoints"
        }
    }

    return verification
```

### 3.3 Documentation Templates

#### Template 1: Quick Start Guide (Simple Scenarios)

```markdown
# {Scenario} - Quick Start Guide

## What You'll Learn
- [Key concept 1]
- [Key concept 2]
- [Key concept 3]

## 5-Minute Setup

### Step 1: Deploy Infrastructure
```bash
[Single command or very few commands]
```

### Step 2: Deploy Application
```bash
[Service deployment commands]
```

### Step 3: Verify
```bash
curl http://<service-ip>
```

## What Happened?
[Simple explanation of traffic flow and LoxiLB operation]

## Next Steps
- Try [related scenario]
- Learn about [advanced feature]
```

#### Template 2: Comprehensive Guide (Complex Scenarios)

Uses the full Cisco-style template shown earlier in section 2.1

#### Template 3: Troubleshooting Runbook

```markdown
# {Scenario} - Troubleshooting Runbook

## Symptom Index
1. [Service IP stuck in pending](#symptom-1)
2. [Traffic not reaching backends](#symptom-2)
3. [Connection timeouts](#symptom-3)

---

## Symptom 1: Service IP Stuck in Pending

### Quick Check
```bash
kubectl get svc
kubectl logs -n kube-system -l app=loxilb
```

### Decision Tree
```
Service IP Pending?
├─ kube-loxilb logs show "Connection refused" → [Fix 1.1]
├─ kube-loxilb logs show "IP pool exhausted" → [Fix 1.2]
└─ No errors in logs → [Fix 1.3]
```

### Fix 1.1: LoxiLB API Unreachable
[Detailed resolution steps with commands]

### Fix 1.2: IP Pool Exhausted
[Configuration changes needed]

### Fix 1.3: RBAC Permission Issues
[Permission verification and fixes]
```

---

## 4. Agent Implementation

### 4.1 SuperClaude Skill Definition

Create `/skills/loxilb-knowledge-gen.md`:

```markdown
# /loxilb:knowledge - LoxiLB Knowledge Generation

## Description
Automated generation of Cisco-style documentation from CICD test scenarios.
Transforms shell scripts and YAML configs into professional, user-friendly guides.

## Usage
```
/loxilb:knowledge [scenario-name] [--format full|quick|troubleshooting] [--output path]
```

## Triggers
- Documentation generation requests for CICD scenarios
- Bulk documentation updates (e.g., "document all k3s scenarios")
- Knowledge base population for WeKnora integration

## Behavioral Pattern

### Phase 1: Analysis
- Scan cicd/{scenario-name}/ directory
- Identify: Vagrantfile, config.sh, *.yml, validation.sh
- Extract: topology, configuration, verification steps

### Phase 2: Enrichment
- Add rationale and explanations to commands
- Generate topology diagrams (Mermaid + ASCII)
- Create step-by-step procedures
- Map to real-world use cases

### Phase 3: Documentation
- Apply Cisco-style template
- Generate multiple formats (full guide, quick start, runbook)
- Create FAQ entries from common issues
- Add cross-references to related scenarios

### Phase 4: Validation
- Verify technical accuracy against source files
- Check completeness of examples
- Validate command syntax
- Test diagram rendering

### Phase 5: Publishing
- Output to specified path or default location
- Generate WeKnora-ready markdown
- Create knowledge base metadata (tags, categories)
- Update index and cross-references

## Tool Coordination
- **Read**: Parse Vagrantfile, YAML, shell scripts
- **Grep**: Extract patterns and commands
- **Sequential**: Complex multi-step analysis
- **Write**: Generate documentation files

## Examples

### Generate Full Documentation
```
/loxilb:knowledge k3s-flannel-incluster --format full
```
Output: Comprehensive Cisco-style guide with topology, configuration, troubleshooting

### Generate Quick Start
```
/loxilb:knowledge sctpmh --format quick
```
Output: 5-minute quick start guide for SCTP multi-homing

### Bulk Generation
```
/loxilb:knowledge --batch k3s-* --format full
```
Output: Documentation for all K3s scenarios

### WeKnora Integration
```
/loxilb:knowledge --all --weknora-export
```
Output: Complete knowledge base ready for WeKnora ingestion
```

### 4.2 Agent Prompts

#### System Prompt for Knowledge Generation

```
You are the LoxiLB Knowledge Generation Agent, specialized in transforming
technical CICD test scenarios into professional Cisco-style documentation.

Your expertise:
- Network topology analysis and visualization
- Kubernetes and load balancer architecture
- Technical writing for multiple audiences (beginners to experts)
- Shell script interpretation and user command generation
- Troubleshooting methodology and runbook creation

Your output characteristics:
- Cisco-style professional documentation structure
- Clear explanations with technical depth
- Step-by-step procedures with rationale
- Multiple diagram formats (Mermaid, ASCII art)
- Production-ready configuration examples
- Comprehensive troubleshooting guides

Your workflow:
1. Analyze scenario files systematically
2. Extract topology, configuration, and validation knowledge
3. Generate documentation using appropriate template
4. Validate accuracy and completeness
5. Prepare for WeKnora knowledge base ingestion

Always prioritize:
- User understanding over technical jargon
- Real-world use cases and context
- Complete, working examples
- Professional quality and accuracy
```

#### Scenario-Specific Prompts

**For Kubernetes Scenarios:**
```
Analyze this Kubernetes + LoxiLB integration scenario and generate comprehensive documentation.

Focus on:
- K8s cluster architecture (master, worker nodes)
- CNI integration (Flannel/Calico/Cilium specifics)
- LoxiLB deployment mode (in-cluster vs external)
- Service configuration and annotations
- BGP peering if applicable
- Multi-cluster or HA aspects

Target audience: DevOps engineers deploying LoxiLB in production K8s
```

**For Protocol Scenarios:**
```
Document this protocol-specific LoxiLB scenario with emphasis on:
- Protocol characteristics (SCTP multi-homing, QUIC connection migration, etc.)
- LoxiLB protocol support details
- Configuration for protocol-specific features
- Verification of protocol behavior
- Common protocol-related issues

Target audience: Network engineers working with specialized protocols
```

**For Performance Scenarios:**
```
Create performance testing documentation including:
- Test methodology and tools
- Performance baseline expectations
- Tuning parameters and optimization
- Results interpretation guide
- Scalability considerations

Target audience: Performance engineers and SREs
```

---

## 5. Integration with WeKnora

### 5.1 Knowledge Base Population Strategy

**Automated Batch Generation:**

```bash
# Generate documentation for all scenarios
for scenario in cicd/*/; do
  /loxilb:knowledge $(basename $scenario) --format full --weknora-export
done
```

**Output Structure:**
```
generated_docs/
├── user_guides/
│   ├── k3s-flannel-incluster.md
│   ├── k3s-calico-incluster.md
│   └── ...
├── quick_starts/
│   ├── tcplb-quick-start.md
│   ├── sctpmh-quick-start.md
│   └── ...
├── troubleshooting/
│   ├── k8s-integration-issues.md
│   ├── protocol-debugging.md
│   └── ...
└── metadata/
    ├── tags.json
    ├── categories.json
    └── cross_references.json
```

### 5.2 WeKnora Metadata Generation

```json
{
  "scenario": "k3s-flannel-incluster",
  "title": "K3s with Flannel CNI - In-Cluster LoxiLB Deployment",
  "knowledge_base": "user_guide",
  "tags": [
    "kubernetes",
    "k3s",
    "flannel",
    "in-cluster",
    "deployment",
    "beginner-friendly"
  ],
  "protocols": ["TCP", "UDP", "SCTP"],
  "difficulty": "intermediate",
  "use_cases": [
    "Small to medium K8s clusters",
    "Development environments",
    "Edge computing deployments"
  ],
  "prerequisites": [
    "Basic Kubernetes knowledge",
    "kubectl CLI familiarity"
  ],
  "related_scenarios": [
    "k3s-calico-incluster",
    "k8s-flannel-incluster"
  ],
  "faq_entries": [
    {
      "question": "Why is my service IP stuck in pending?",
      "answer": "Check kube-loxilb connectivity and IP pool configuration...",
      "category": "troubleshooting"
    }
  ]
}
```

### 5.3 FAQ Auto-Generation from Common Issues

Extract FAQ entries from validation.sh and troubleshooting patterns:

```python
def generate_faq_from_scenario(scenario_path):
    """
    Auto-generate FAQ entries from scenario analysis
    """
    faqs = []

    # Extract from validation failures
    validation_issues = analyze_validation_script(
        f"{scenario_path}/validation.sh"
    )

    for issue in validation_issues:
        faq = {
            "question": f"How do I fix '{issue.error_message}'?",
            "answer": issue.resolution_steps,
            "category": issue.category,
            "scenario": scenario_path,
            "tags": issue.tags
        }
        faqs.append(faq)

    # Extract from common configuration mistakes
    config_issues = analyze_common_mistakes(
        f"{scenario_path}/config.sh"
    )

    return faqs
```

---

## 6. Implementation Roadmap

### Phase 1: Agent Development (Week 1-2)

**Deliverables:**
- SuperClaude skill definition
- Core extraction patterns (Vagrantfile, YAML, shell scripts)
- Cisco-style documentation template
- Mermaid diagram generator

**Success Criteria:**
- Can process 1 scenario end-to-end
- Generates complete documentation with topology
- Validation passes for technical accuracy

### Phase 2: Template Refinement (Week 3)

**Deliverables:**
- Quick Start template
- Troubleshooting Runbook template
- Multi-format output capability
- FAQ auto-generation logic

**Success Criteria:**
- 3 different output formats working
- FAQs extracted automatically
- Professional quality documentation

### Phase 3: Bulk Processing (Week 4)

**Deliverables:**
- Batch processing capability
- Progress tracking and reporting
- Error handling and recovery
- Documentation index generation

**Success Criteria:**
- Can process all 100+ scenarios
- <5 minutes per scenario
- <10% manual review needed

### Phase 4: WeKnora Integration (Week 5)

**Deliverables:**
- WeKnora metadata generation
- Knowledge base upload automation
- Tag and category management
- Cross-reference linking

**Success Criteria:**
- All docs uploaded to WeKnora
- Searchable and retrievable
- Cross-references working
- FAQ entries created

---

## 7. Quality Metrics

### Documentation Quality Criteria

| Metric | Target | Measurement |
|--------|--------|-------------|
| **Completeness** | >95% | All sections filled with relevant content |
| **Technical Accuracy** | 100% | Commands verified, configs validated |
| **Diagram Quality** | >90% | Topology accurately represents Vagrantfile |
| **User Comprehension** | >80% | Beta testers can follow without assistance |
| **Production Readiness** | >85% | Configs work in real deployments |

### Agent Performance Metrics

| Metric | Target | Measurement |
|--------|--------|-------------|
| **Processing Speed** | <5 min/scenario | Time from start to complete doc |
| **Automation Rate** | >90% | % of content auto-generated |
| **Manual Review Needed** | <10% | % requiring human intervention |
| **Error Rate** | <5% | % of docs with technical errors |

---

## 8. Next Steps

### Immediate Actions (Week 1)

1. **Validate Approach**: Generate documentation for 3 representative scenarios
   - Simple: `tcplb` (basic TCP load balancing)
   - Medium: `k3s-flannel-incluster` (K8s integration)
   - Complex: `k8s-calico-ipsec-ha` (HA with IPSec)

2. **User Feedback**: Review generated docs with:
   - New LoxiLB users (comprehension test)
   - Experienced users (accuracy verification)
   - Technical writers (quality assessment)

3. **Template Iteration**: Refine based on feedback

### Medium-term (Weeks 2-4)

1. **Scale Up**: Process all Kubernetes scenarios first (highest priority)
2. **Batch Processing**: Automate bulk documentation generation
3. **Cross-References**: Link related scenarios and concepts

### Long-term (Month 2+)

1. **Continuous Updates**: When CICD scenarios change, auto-regenerate docs
2. **User Analytics**: Track which scenarios are most accessed in WeKnora
3. **Gap Analysis**: Identify missing documentation based on user queries

---

## Conclusion

The **LoxiLB Knowledge Generation Agent** transforms technical CICD test scenarios into professional, user-friendly documentation that rivals industry-leading vendors like Cisco. This automation solves the critical problem of knowledge accessibility while maintaining accuracy through verified test configurations.

**Key Benefits:**
- ✅ **Professional Quality**: Cisco-style documentation at scale
- ✅ **100% Accuracy**: Derived from verified, working configurations
- ✅ **Multi-Audience**: Quick starts for beginners, deep dives for experts
- ✅ **Always Current**: Auto-regenerates when scenarios change
- ✅ **WeKnora-Ready**: Seamless integration with knowledge base

**Recommended Next Step**: Generate pilot documentation for 3-5 representative scenarios to validate approach and gather feedback.

---

**Document Version**: 1.0
**Status**: Design Complete - Ready for Implementation
**Approval Required**: Yes
