# K3s Calico In-Cluster CICD Scenario

ref : https://github.com/loxilb-io/loxilb/tree/main/cicd/k3s-calico-incluster

## Network Topology Overview

The test environment creates a Kubernetes (k3s) cluster using Calico CNI in an in-cluster scenario with LoxiLB deployed as DaemonSet pods within the cluster. This setup demonstrates a dual-deployment architecture where LoxiLB runs on master nodes and loxilb-peer runs on worker nodes, with BGP capabilities for route management.

![Network Topology](k3s-calico-incluster.mmd)

### Nodes and Their Functions:

- **host**: Combined BGP router (optional) and test client (192.168.80.9 + 192.168.90.9)
- **master1**: Primary Kubernetes control plane node with loxilb pod (192.168.80.10 + 192.168.90.10)
- **master2**: Secondary master node with loxilb pod (192.168.80.11 + 192.168.90.11)
- **worker1, worker2**: Kubernetes worker nodes with loxilb-peer pods (192.168.80.101-102)
- **Application pods**: nginx and UDP echo server pods for testing
- **loxilb pods**: LoxiLB instances running as DaemonSet on master nodes (primary load balancers)
- **loxilb-peer pods**: LoxiLB peer instances running as DaemonSet on worker nodes

### IP Address Configuration:

#### BGP Network (192.168.90.0/24):
- **host**: 192.168.90.9 (Optional BGP router + test client)
- **master1**: 192.168.90.10 (BGP interface)
- **master2**: 192.168.90.11 (BGP interface)

#### Kubernetes Cluster Network (192.168.80.0/24):
- **host**: 192.168.80.9 (test client interface)
- **master1**: 192.168.80.10 (cluster interface, runs loxilb)
- **master2**: 192.168.80.11 (cluster interface, runs loxilb)
- **worker1**: 192.168.80.101 (runs loxilb-peer)
- **worker2**: 192.168.80.102 (runs loxilb-peer)

#### LoxiLB Dual-Deployment Architecture:

**Master Node LoxiLB (loxilb.yml):**
- Runs on master1 and master2 via DaemonSet
- Full LoxiLB functionality with BGP support
- Command: `/root/loxilb-io/loxilb/loxilb --bgp --egr-hooks --blacklist=cali.|tunl.|vxlan[.]calico|veth.|cni[0-9a-z]`
- Blacklists Calico interfaces to avoid conflicts
- Exposes ports: 11111 (API), 1791 (BGP), 50051 (goBGP)
- Primary load balancing decision makers

**Worker Node LoxiLB-Peer (loxilb-peer.yml):**
- Runs on worker1 and worker2 via DaemonSet
- Operates in peer mode for distributed load balancing
- Command: `/root/loxilb-io/loxilb/loxilb --peer`
- Coordinates with master loxilb instances
- Exposes same ports: 11111, 1791, 50051

### Service Configuration:

1. **TCP Service (nginx-lb1):**
   - Virtual IP: Allocated from defaultPool (123.123.123.1/24)
   - TCP Port: 55002:80
   - Endpoints: nginx pod on master node
   - Mode: fullnat (Full NAT mode)
   - externalTrafficPolicy: Local
   - Load Balancer Class: loxilb.io/loxilb

2. **UDP Service (udp-lb1):**
   - Virtual IP: Allocated from defaultPool (123.123.123.1/24)
   - UDP Port: 55003:33333
   - Endpoints: udp-echo pod
   - Mode: fullnat (Full NAT mode)
   - Liveness probe: Enabled
   - externalTrafficPolicy: Local
   - Load Balancer Class: loxilb.io/loxilb

3. **BGP Configuration:**
   - LoxiLB BGP AS: 64512
   - BGP Listen Port: 1791
   - setRoles: 0.0.0.0 (enables in-cluster mode for all pods)
   - External BGP peers: Not configured in this scenario (L2 direct access)

4. **kube-loxilb Configuration:**
   - CIDR Pools: defaultPool=123.123.123.1/24
   - BGP AS: 64512
   - BGP Listen Port: 1791
   - setRoles: 0.0.0.0 (all nodes can be LoxiLB)
   - Deployed on master nodes, manages all loxilb instances

### Calico CNI Integration:

**Special Considerations:**
- LoxiLB blacklists Calico interfaces to prevent conflicts
- Blacklist patterns: `cali.|tunl.|vxlan[.]calico|veth.|cni[0-9a-z]`
- Calico version: v3.26.0
- Network policy disabled on k3s: `--disable-network-policy`
- Cluster CIDR: 10.42.0.0/16
- Flannel backend: none (using Calico instead)

---
## Test Scenarios

The test suite validates LoxiLB dual-deployment in-cluster architecture with Calico CNI in a Kubernetes environment:

### Test Case 1: TCP Service Validation with Calico CNI

- **Objective**: Verify TCP service functionality through LoxiLB in k3s in-cluster mode with Calico CNI
- **Setup**: nginx pod deployed on master1 with LoadBalancer service
- **Validation**: Confirms HTTP access to nginx service via external IP with fullnat mode

### Detailed Procedure:

1. **Environment Preparation**:
   - Deploy k3s cluster on master1 with Calico CNI integration
   - Disable k3s servicelb and traefik
   - Install Calico operator and custom resources (v3.26.0)
   - Install LoxiLB as DaemonSet on master nodes (loxilb.yml)
   - Install LoxiLB-peer as DaemonSet on worker nodes (loxilb-peer.yml)
   - Install kube-loxilb deployment for Kubernetes integration
   - Deploy nginx pod with affinity for master nodes
   - Deploy nginx LoadBalancer service with fullnat mode

2. **LoxiLB Dual-Deployment Architecture**:
   - Deploy master LoxiLB: `kubectl apply -f loxilb.yml`
   - LoxiLB pods run on master nodes with full BGP capabilities
   - Deploy worker LoxiLB-peer: `kubectl apply -f loxilb-peer.yml`
   - LoxiLB-peer pods run on worker nodes in peer mode
   - Both use hostNetwork enabled for network access
   - Calico interfaces blacklisted to prevent conflicts

3. **kube-loxilb Configuration**:
   - Deploy kube-loxilb operator: `kubectl apply -f kube-loxilb.yml`
   - Configure BGP AS 64512 with listen port 1791
   - Set setRoles=0.0.0.0 to enable in-cluster mode for all nodes
   - CIDR pool: defaultPool=123.123.123.1/24

4. **Service Discovery**:
   - Wait for LoadBalancer service to get external IP: `kubectl get svc | grep "nginx-lb1"`
   - Expected external IP: 123.123.123.1
   - Extract allocated external IP and port

5. **Service Testing**:
   - From host, perform HTTP request: `curl -s --connect-timeout 10 http://123.123.123.1:55002`
   - Verify response contains "Welcome to nginx"
   - Traffic flows: Client → Service VIP → LoxiLB (fullnat) → nginx pod

6. **Calico Integration Validation**:
   - Verify Calico pods are running: `kubectl get pods -n calico-system`
   - Check that LoxiLB doesn't interfere with Calico networking
   - Verify blacklist prevents LoxiLB from managing Calico interfaces
   - Test pod-to-pod communication through Calico overlay

### Result:

```
k3s-calico-incluster (kube-loxilb) tcp [OK]
```

### Key Technical Points:

- This test validates LoxiLB dual-deployment with Calico CNI integration
- Demonstrates interface blacklisting to prevent CNI conflicts
- Confirms fullnat mode for complete NAT transformation
- Validates externalTrafficPolicy: Local for source IP preservation at node level
- Tests master-worker coordination in distributed load balancing

---
### Test Case 2: UDP Service Validation with Liveness Probing

- **Objective**: Verify UDP service functionality with liveness probing in Calico environment
- **Setup**: UDP echo server pod with liveness-enabled LoadBalancer service
- **Validation**: Confirms UDP traffic handling and health monitoring

### Detailed Procedure:

1. **UDP Service Deployment**:
   - Deploy UDP echo server pod: `kubectl apply -f udp.yml`
   - Pod image: ghcr.io/loxilb-io/udp-echo:latest
   - Container port: 33333
   - Service type: LoadBalancer with UDP protocol

2. **Liveness Probe Configuration**:
   - Annotation: `loxilb.io/liveness: "yes"`
   - Enables health monitoring for UDP service
   - LoxiLB performs periodic health checks
   - Unhealthy endpoints removed from load balancing

3. **Service Configuration**:
   - Load balancer mode: fullnat
   - externalTrafficPolicy: Local
   - Service port: 55003
   - Target port: 33333
   - Expected VIP: Allocated from 123.123.123.1/24 pool

4. **UDP Traffic Testing**:
   - From host, use UDP client: `timeout 10 ../common/udp_client 123.123.123.1 55003`
   - Send UDP packets to service VIP
   - Verify echo response from UDP server
   - Expected response contains "Client"

5. **Liveness Validation**:
   - LoxiLB monitors UDP endpoint health
   - Check LoxiLB logs for health probe activity: `kubectl logs -n kube-system -l app=loxilb-app`
   - Verify endpoint status: `kubectl get endpoints udp-lb1`
   - Simulate pod failure and verify removal from load balancing

6. **Calico UDP Handling**:
   - Verify Calico doesn't interfere with UDP load balancing
   - Test UDP packet routing through Calico overlay
   - Confirm NAT traversal works correctly

### Result:

```
k3s-calico-incluster (kube-loxilb) udp [OK]
```

### Key Technical Points:

- This test validates UDP protocol handling with stateful tracking
- Demonstrates liveness probing for UDP services (typically stateless)
- Confirms fullnat mode works for UDP traffic
- Validates Calico compatibility with UDP load balancing
- Tests health monitoring and automatic failover

---
### Test Case 3: Multi-Protocol Service Coexistence

- **Objective**: Verify simultaneous TCP and UDP services work correctly in dual-deployment mode
- **Setup**: Both nginx and UDP services running concurrently
- **Validation**: Confirms no protocol interference and correct service isolation

### Detailed Procedure:

1. **Service Coexistence Validation**:
   - Verify both services are active: `kubectl get svc`
   - Expected: nginx-lb1 (TCP) and udp-lb1 (UDP) both have external IPs
   - Check service endpoints: `kubectl get endpoints`
   - Ensure proper endpoint distribution

2. **Concurrent Traffic Testing**:
   - Simultaneous TCP test: `curl -s http://123.123.123.1:55002`
   - Simultaneous UDP test: `udp_client 123.123.123.1 55003`
   - Verify both protocols work without interference
   - No packet loss or connection failures

3. **LoxiLB Resource Management**:
   - Check LoxiLB load balancer rules: `kubectl exec -n kube-system <loxilb-pod> -- loxicmd get lb -o wide`
   - Verify separate rules for TCP and UDP services
   - Confirm correct NAT entries
   - Check connection tracking tables

4. **Calico Network Policy Testing**:
   - Verify services work with default Calico policies
   - Test pod-to-service communication
   - Validate external-to-service access
   - Ensure Calico doesn't block legitimate traffic

5. **Master-Worker Coordination**:
   - Verify master loxilb instances manage services
   - Check peer loxilb coordination with masters
   - Test failover scenarios (master pod restart)
   - Validate service continuity during pod updates

### Result:

```
k3s-calico-incluster (kube-loxilb) multi-protocol [OK]
```

### Key Technical Points:

- Validates protocol multiplexing on same VIP pool
- Demonstrates efficient resource management
- Confirms Calico CNI doesn't impact multi-protocol handling
- Tests dual-deployment architecture under load
- Validates service isolation and security

---
## Special Kubernetes Integration Features

### kube-loxilb Integration:

- **Deployment**: Runs as a Kubernetes deployment in kube-system namespace
- **Service Discovery**: Automatically discovers services with LoadBalancer type
- **Endpoint Management**: Tracks pod endpoints and updates LoxiLB configuration
- **In-Cluster Mode**: setRoles=0.0.0.0 enables all nodes as potential LoxiLB hosts
- **BGP Capabilities**: Built-in BGP AS 64512 for route advertisement (optional)
- **Dual-Architecture Management**: Orchestrates both master and worker LoxiLB instances

### LoxiLB Dual-Deployment Architecture:

**Master Node LoxiLB (loxilb.yml):**
```yaml
apiVersion: apps/v1
kind: DaemonSet
metadata:
  name: loxilb-lb
  namespace: kube-system
spec:
  template:
    spec:
      hostNetwork: true
      affinity:
        nodeAffinity:
          requiredDuringSchedulingIgnoredDuringExecution:
            nodeSelectorTerms:
            - matchExpressions:
              - key: "node-role.kubernetes.io/master"
                operator: Exists
              - key: "node-role.kubernetes.io/control-plane"
                operator: Exists
      containers:
      - name: loxilb-app
        image: "ghcr.io/netlox-dev/loxilb-enterprise:latest"
        command: [ "/root/loxilb-io/loxilb/loxilb", "--bgp", "--egr-hooks",
                   "--blacklist=cali.|tunl.|vxlan[.]calico|veth.|cni[0-9a-z]" ]
```

**Worker Node LoxiLB-Peer (loxilb-peer.yml):**
```yaml
apiVersion: apps/v1
kind: DaemonSet
metadata:
  name: loxilb-peer
  namespace: kube-system
spec:
  template:
    spec:
      hostNetwork: true
      affinity:
        nodeAffinity:
          requiredDuringSchedulingIgnoredDuringExecution:
            nodeSelectorTerms:
            - matchExpressions:
              - key: "node-role.kubernetes.io/master"
                operator: DoesNotExist
              - key: "node-role.kubernetes.io/control-plane"
                operator: DoesNotExist
      containers:
      - name: loxilb-peer-app
        command: [ "/root/loxilb-io/loxilb/loxilb", "--peer" ]
```

### Calico CNI Integration:

**Calico Installation:**
```bash
# Install Calico operator
kubectl create -f https://raw.githubusercontent.com/projectcalico/calico/v3.26.0/manifests/tigera-operator.yaml

# Install Calico custom resources
kubectl create -f https://raw.githubusercontent.com/projectcalico/calico/v3.26.0/manifests/custom-resources.yaml
```

**K3s Configuration for Calico:**
```bash
curl -fL https://get.k3s.io | sh -s - server \
  --node-ip=192.168.80.10 \
  --disable servicelb \
  --disable traefik \
  --cluster-init \
  --external-hostname=192.168.80.10 \
  --node-external-ip=192.168.80.10 \
  --disable-cloud-controller \
  --kubelet-arg cloud-provider=external \
  --flannel-backend=none \
  --disable-network-policy \
  --cluster-cidr=10.42.0.0/16
```

**LoxiLB Calico Interface Blacklisting:**
- Prevents LoxiLB from managing Calico-created interfaces
- Blacklist patterns:
  - `cali.*` - Calico workload interfaces
  - `tunl.*` - Calico IPIP tunnel interfaces
  - `vxlan[.]calico` - Calico VXLAN interfaces
  - `veth.*` - Virtual Ethernet pairs
  - `cni[0-9a-z]` - Generic CNI interfaces

### Service Annotations and Features:

**Full NAT Mode:**
```yaml
metadata:
  annotations:
    loxilb.io/lbmode: "fullnat"
```
- Complete source and destination NAT
- Preserves service functionality in complex network topologies
- Required for certain Calico network policy scenarios

**Liveness Probing:**
```yaml
metadata:
  annotations:
    loxilb.io/liveness: "yes"
```
- Enables health monitoring for endpoints
- Supports UDP services (typically stateless)
- Automatic removal of unhealthy backends

**externalTrafficPolicy: Local:**
```yaml
spec:
  externalTrafficPolicy: Local
```
- Routes traffic only to local node endpoints
- Preserves source IP at node level
- Reduces inter-node traffic

## Test Execution Flow

1. K3s cluster installation with Calico CNI preparation
2. Calico operator and custom resources deployment
3. LoxiLB DaemonSet deployment on master nodes (loxilb.yml)
4. LoxiLB-peer DaemonSet deployment on worker nodes (loxilb-peer.yml)
5. kube-loxilb deployment for Kubernetes integration
6. Service deployments (nginx, UDP echo)
7. TCP service testing with fullnat mode
8. UDP service testing with liveness probing
9. Multi-protocol coexistence validation
10. Calico integration and policy validation

## Key Technology Features Demonstrated

1. **Dual-Deployment Architecture**: Separate LoxiLB instances on masters and workers with peer coordination
2. **Calico CNI Integration**: Seamless integration with Calico overlay networking
3. **Interface Blacklisting**: Automatic exclusion of CNI-managed interfaces
4. **Full NAT Mode**: Complete NAT transformation for complex network scenarios
5. **Multi-Protocol Support**: Simultaneous TCP and UDP services
6. **Liveness Probing**: Health monitoring for stateless protocols
7. **In-Cluster Load Balancing**: Native Kubernetes DaemonSet deployment
8. **BGP Capabilities**: Built-in BGP support for route advertisement (optional)
9. **Service Lifecycle Management**: Proper handling of service creation, deletion, and updates
10. **Network Policy Compatibility**: Works with Calico network policies

## Configuration Files

### Key YAML Files:

- **kube-loxilb.yml**: kube-loxilb deployment with in-cluster mode and BGP settings
- **loxilb.yml**: Master LoxiLB DaemonSet with full BGP capabilities
- **loxilb-peer.yml**: Worker LoxiLB-peer DaemonSet in peer mode
- **nginx.yml**: TCP/HTTP nginx service with fullnat mode
- **udp.yml**: UDP echo service with liveness probing
- **sctp.yml**: SCTP service configuration (available but not tested by default)

### Integration Components:

- **kube-loxilb**: Kubernetes operator for dual-architecture LoxiLB management
- **loxilb**: Primary load balancer instances on master nodes
- **loxilb-peer**: Distributed load balancer instances on worker nodes
- **Calico**: Container networking and network policy engine

This comprehensive test suite validates LoxiLB's dual-deployment architecture with Calico CNI, demonstrating seamless integration, interface management, and full protocol support in a cloud-native Kubernetes environment.

---

## APPENDIX - Configuration Examples

### 1. K3s Installation with Calico (master1.sh)

```bash
#!/bin/bash
sudo su
export MASTER_IP=$(ip a |grep global | grep -v '10.0.2.15' | grep -v '192.168.90' | grep '192.168.80' | awk '{print $2}' | cut -f1 -d '/')

# Install k3s with Calico preparation
curl -fL https://get.k3s.io | sh -s - server \
  --node-ip=192.168.80.10 \
  --disable servicelb \
  --disable traefik \
  --cluster-init \
  --external-hostname=192.168.80.10 \
  --node-external-ip=192.168.80.10 \
  --disable-cloud-controller \
  --kubelet-arg cloud-provider=external \
  --flannel-backend=none \
  --disable-network-policy \
  --cluster-cidr=10.42.0.0/16

sleep 60

# Save cluster credentials
echo $MASTER_IP > /vagrant/master-ip
cp /var/lib/rancher/k3s/server/node-token /vagrant/node-token
sed -i -e "s/127.0.0.1/${MASTER_IP}/g" /etc/rancher/k3s/k3s.yaml
cp /etc/rancher/k3s/k3s.yaml /vagrant/k3s.yaml

# Deploy LoxiLB components
sudo kubectl apply -f /vagrant/loxilb.yml
sudo kubectl apply -f /vagrant/kube-loxilb.yml

# Install Calico
sudo kubectl create -f https://raw.githubusercontent.com/projectcalico/calico/v3.26.0/manifests/tigera-operator.yaml
sudo kubectl create -f https://raw.githubusercontent.com/projectcalico/calico/v3.26.0/manifests/custom-resources.yaml

# Wait for cluster readiness
/vagrant/wait_ready.sh
```

### 2. kube-loxilb Configuration (kube-loxilb.yml)

```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: kube-loxilb
  namespace: kube-system
spec:
  template:
    spec:
      hostNetwork: true
      containers:
      - name: kube-loxilb
        image: ghcr.io/loxilb-io/kube-loxilb:latest
        command:
        - /bin/kube-loxilb
        args:
        # CIDR pool for service IP allocation
        - --cidrPools=defaultPool=123.123.123.1/24
        # BGP AS number for LoxiLB
        - --setBGP=64512
        # BGP listen port
        - --listenBGPPort=1791
        # Enable in-cluster mode for all nodes
        - --setRoles=0.0.0.0
        # External BGP peers (optional, commented out for L2 mode)
        #- --extBGPPeers=192.168.90.9:64511
```

### 3. Master LoxiLB DaemonSet (loxilb.yml)

```yaml
apiVersion: apps/v1
kind: DaemonSet
metadata:
  name: loxilb-lb
  namespace: kube-system
spec:
  selector:
    matchLabels:
      app: loxilb-app
  template:
    metadata:
      name: loxilb-lb
      labels:
        app: loxilb-app
    spec:
      hostNetwork: true
      dnsPolicy: ClusterFirstWithHostNet
      tolerations:
      - key: "node-role.kubernetes.io/master"
        operator: Exists
      - key: "node-role.kubernetes.io/control-plane"
        operator: Exists
      affinity:
        nodeAffinity:
          requiredDuringSchedulingIgnoredDuringExecution:
            nodeSelectorTerms:
            - matchExpressions:
              - key: "node-role.kubernetes.io/master"
                operator: Exists
              - key: "node-role.kubernetes.io/control-plane"
                operator: Exists
      containers:
      - name: loxilb-app
        image: "ghcr.io/netlox-dev/loxilb-enterprise:latest"
        command:
          - "/root/loxilb-io/loxilb/loxilb"
          - "--bgp"
          - "--egr-hooks"
          - "--blacklist=cali.|tunl.|vxlan[.]calico|veth.|cni[0-9a-z]"
        ports:
        - containerPort: 11111  # LoxiLB API
        - containerPort: 1791   # BGP
        - containerPort: 50051  # goBGP
        securityContext:
          privileged: true
          capabilities:
            add:
              - SYS_ADMIN
```

### 4. Worker LoxiLB-Peer DaemonSet (loxilb-peer.yml)

```yaml
apiVersion: apps/v1
kind: DaemonSet
metadata:
  name: loxilb-peer
  namespace: kube-system
spec:
  selector:
    matchLabels:
      app: loxilb-peer-app
  template:
    metadata:
      name: loxilb-peer
      labels:
        app: loxilb-peer-app
    spec:
      hostNetwork: true
      dnsPolicy: ClusterFirstWithHostNet
      affinity:
        nodeAffinity:
          requiredDuringSchedulingIgnoredDuringExecution:
            nodeSelectorTerms:
            - matchExpressions:
              - key: "node-role.kubernetes.io/master"
                operator: DoesNotExist
              - key: "node-role.kubernetes.io/control-plane"
                operator: DoesNotExist
      containers:
      - name: loxilb-peer-app
        image: "ghcr.io/netlox-dev/loxilb-enterprise:latest"
        command: [ "/root/loxilb-io/loxilb/loxilb", "--peer" ]
        ports:
        - containerPort: 11111
        - containerPort: 1791
        - containerPort: 50051
        securityContext:
          privileged: true
          capabilities:
            add:
              - SYS_ADMIN
```

### 5. TCP Service with Full NAT (nginx.yml)

```yaml
apiVersion: v1
kind: Service
metadata:
  name: nginx-lb1
  annotations:
    loxilb.io/lbmode: "fullnat"
spec:
  externalTrafficPolicy: Local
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
  affinity:
    nodeAffinity:
      requiredDuringSchedulingIgnoredDuringExecution:
        nodeSelectorTerms:
        - matchExpressions:
          - key: "node-role.kubernetes.io/master"
            operator: Exists
  containers:
    - name: nginx-test
      image: ghcr.io/loxilb-io/nginx:stable
      ports:
        - containerPort: 80
```

### 6. UDP Service with Liveness (udp.yml)

```yaml
apiVersion: v1
kind: Service
metadata:
  name: udp-lb1
  annotations:
   loxilb.io/liveness: "yes"
   loxilb.io/lbmode: "fullnat"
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

---

## Configuration Customization Guide

This section helps users adapt the configuration files to their specific network environment.

### Network Environment Customization

#### 1. IP Address Configuration

**Scenario**: You have different network segments in your environment.

**Example**: Your cluster uses `10.0.0.0/24` and BGP network uses `172.16.1.0/24`

**Files to modify**:

**Vagrantfile:**
```ruby
# Change BGP network (host and master BGP interfaces)
host.vm.network :private_network, ip: "172.16.1.9", :netmask => "255.255.255.0"
master.vm.network :private_network, ip: "172.16.1.10", :netmask => "255.255.255.0"  # master1
master.vm.network :private_network, ip: "172.16.1.11", :netmask => "255.255.255.0"  # master2

# Change cluster network
master.vm.network :private_network, ip: "10.0.0.10", :netmask => "255.255.255.0"   # master1
master.vm.network :private_network, ip: "10.0.0.11", :netmask => "255.255.255.0"   # master2
worker.vm.network :private_network, ip: "10.0.0.#{ip}", :netmask => "255.255.255.0" # workers
```

**master1.sh:**
```bash
# Update node IP in k3s installation
--node-ip=10.0.0.10 \
--external-hostname=10.0.0.10 \
--node-external-ip=10.0.0.10 \
```

#### 2. Service IP Pool Customization

**Scenario**: You want to use a different IP range for LoadBalancer services.

**Example**: Use `192.168.100.0/24` for service VIPs instead of `123.123.123.0/24`.

**kube-loxilb.yml:**
```yaml
args:
- --cidrPools=defaultPool=192.168.100.1/24  # Your service IP pool
```

**validation.sh:**
```bash
# Update test IP to match your pool
extIP="192.168.100.1"
```

#### 3. Calico Version Customization

**Scenario**: You need to use a different Calico version.

**master1.sh:**
```bash
# Change Calico version (e.g., v3.27.0)
sudo kubectl create -f https://raw.githubusercontent.com/projectcalico/calico/v3.27.0/manifests/tigera-operator.yaml
sudo kubectl create -f https://raw.githubusercontent.com/projectcalico/calico/v3.27.0/manifests/custom-resources.yaml
```

#### 4. Cluster CIDR Customization

**Scenario**: You want to use a different pod network range.

**master1.sh:**
```bash
# Change cluster CIDR
--cluster-cidr=10.244.0.0/16  # Your pod network
```

**Calico custom-resources.yaml** (if deploying locally):
```yaml
apiVersion: operator.tigera.io/v1
kind: Installation
metadata:
  name: default
spec:
  calicoNetwork:
    ipPools:
    - blockSize: 26
      cidr: 10.244.0.0/16  # Match k3s cluster-cidr
      encapsulation: VXLANCrossSubnet
      natOutgoing: Enabled
      nodeSelector: all()
```

### Advanced LoxiLB Configuration

#### 1. Interface Blacklist Customization

**Scenario**: You have additional interfaces to exclude from LoxiLB management.

**loxilb.yml:**
```yaml
command:
  - "/root/loxilb-io/loxilb/loxilb"
  - "--bgp"
  - "--egr-hooks"
  - "--blacklist=cali.|tunl.|vxlan[.]calico|veth.|cni[0-9a-z]|docker.|flannel."
  # Added docker and flannel interfaces to blacklist
```

#### 2. Enable BGP with External Peers

**Scenario**: You want to enable external BGP peering for route advertisement.

**kube-loxilb.yml:**
```yaml
args:
- --cidrPools=defaultPool=123.123.123.1/24
- --setBGP=64512
- --listenBGPPort=1791
- --setRoles=0.0.0.0
- --extBGPPeers=192.168.90.9:64511  # Enable external BGP peer
```

**External BGP router (bird.conf):**
```bash
router id 192.168.90.9;

protocol bgp k8smaster1 {
  local as 64511;
  neighbor 192.168.90.10 as 64512;

  ipv4 {
    import all;
    export all;
  };
}

protocol bgp k8smaster2 {
  local as 64511;
  neighbor 192.168.90.11 as 64512;

  ipv4 {
    import all;
    export all;
  };
}
```

#### 3. Multi-Pool Configuration

**Scenario**: You want multiple IP pools for different service types.

**kube-loxilb.yml:**
```yaml
args:
- --cidrPools=defaultPool=123.123.123.1/24,premiumPool=124.124.124.1/24,internalPool=10.10.10.1/24
```

**Service YAML with pool selection:**
```yaml
apiVersion: v1
kind: Service
metadata:
  name: nginx-premium
  annotations:
    loxilb.io/pool: "premiumPool"  # Use specific pool
    loxilb.io/lbmode: "fullnat"
spec:
  type: LoadBalancer
  loadBalancerClass: loxilb.io/loxilb
```

#### 4. LoxiLB Resource Limits

**Scenario**: You want to control LoxiLB resource usage.

**loxilb.yml and loxilb-peer.yml:**
```yaml
containers:
- name: loxilb-app
  resources:
    requests:
      cpu: "500m"
      memory: "512Mi"
    limits:
      cpu: "1000m"
      memory: "1Gi"
```

### Node Affinity Customization

#### 1. LoxiLB on Specific Nodes

**Scenario**: You want LoxiLB only on nodes with specific labels.

**loxilb.yml:**
```yaml
spec:
  template:
    spec:
      affinity:
        nodeAffinity:
          requiredDuringSchedulingIgnoredDuringExecution:
            nodeSelectorTerms:
            - matchExpressions:
              - key: "node-role.kubernetes.io/master"
                operator: Exists
              - key: "loxilb-enabled"        # Custom label
                operator: In
                values: ["true"]
```

**Label your nodes:**
```bash
kubectl label nodes master1 loxilb-enabled=true
kubectl label nodes master2 loxilb-enabled=true
```

#### 2. Worker LoxiLB-Peer on Specific Workers

**loxilb-peer.yml:**
```yaml
spec:
  template:
    spec:
      affinity:
        nodeAffinity:
          requiredDuringSchedulingIgnoredDuringExecution:
            nodeSelectorTerms:
            - matchExpressions:
              - key: "node-role.kubernetes.io/master"
                operator: DoesNotExist
              - key: "worker-type"           # Custom label
                operator: In
                values: ["loadbalancer"]
```

### Service Mode Customization

#### 1. OneArm Mode (DSR - Direct Server Return)

**Service YAML:**
```yaml
metadata:
  annotations:
    loxilb.io/lbmode: "onearm"  # Enable DSR mode
spec:
  externalTrafficPolicy: Local
```

#### 2. Default NAT Mode

**Service YAML:**
```yaml
metadata:
  annotations:
    loxilb.io/lbmode: "default"  # Standard NAT (not fullnat)
```

#### 3. Timeout Configuration

**Service YAML:**
```yaml
metadata:
  annotations:
    loxilb.io/timeout: "60"  # Connection timeout in seconds
```

### Validation Commands for Custom Configuration

```bash
# Verify Calico installation
kubectl get pods -n calico-system
kubectl get pods -n calico-apiserver

# Check Calico node status
kubectl get nodes -o wide
calicoctl node status

# Verify LoxiLB pods on masters
kubectl get pods -n kube-system -l app=loxilb-app -o wide

# Verify LoxiLB-peer pods on workers
kubectl get pods -n kube-system -l app=loxilb-peer-app -o wide

# Check service IP allocation
kubectl get svc -o wide

# Test TCP service
curl -s --connect-timeout 10 http://<service-ip>:55002

# Test UDP service
timeout 10 ./udp_client <service-ip> 55003

# Check LoxiLB load balancer rules
kubectl exec -n kube-system <loxilb-pod> -- loxicmd get lb -o wide

# Verify Calico network policies
kubectl get networkpolicies -A

# Check BGP sessions (if enabled)
kubectl exec -n kube-system <loxilb-pod> -- gobgp neighbor
```

---

## Troubleshooting Tips

### Common Issues:

1. **Calico pods not starting**:
   - Check k3s installation: `--flannel-backend=none` and `--disable-network-policy` required
   - Verify Calico operator: `kubectl get pods -n calico-system`
   - Check Calico installation: `kubectl get installation default -o yaml`

2. **LoxiLB pods not starting on masters**:
   - Verify node labels: `kubectl get nodes --show-labels | grep master`
   - Check DaemonSet affinity rules in loxilb.yml
   - Review pod events: `kubectl describe pod -n kube-system <loxilb-pod>`

3. **LoxiLB-peer pods not starting on workers**:
   - Verify node labels: `kubectl get nodes --show-labels`
   - Check DaemonSet anti-affinity rules in loxilb-peer.yml
   - Check hostNetwork permissions

4. **Service not getting external IP**:
   - Check kube-loxilb logs: `kubectl logs -n kube-system deployment/kube-loxilb`
   - Verify CIDR pool configuration
   - Check loadBalancerClass: must be `loxilb.io/loxilb`

5. **Traffic not reaching services**:
   - Verify service endpoints: `kubectl get endpoints <service-name>`
   - Check LoxiLB load balancer rules: `kubectl exec -n kube-system <loxilb-pod> -- loxicmd get lb`
   - Test pod connectivity through Calico: `kubectl exec <test-pod> -- ping <service-ip>`
   - Verify Calico network policies don't block traffic

6. **Calico interface conflicts**:
   - Check blacklist is applied: `kubectl logs -n kube-system <loxilb-pod> | grep blacklist`
   - Verify LoxiLB isn't managing Calico interfaces: `kubectl exec -n kube-system <loxilb-pod> -- loxicmd get port`
   - Review Calico interface names: `ip link show | grep cali`

7. **UDP service not responding**:
   - Verify liveness probe: Check annotations `loxilb.io/liveness: "yes"`
   - Check endpoint health: `kubectl get endpoints udp-lb1`
   - Test UDP connectivity: `nc -u <service-ip> <port>`

### Debug Commands:

```bash
# Check all LoxiLB components
kubectl get pods -n kube-system | grep loxilb

# Check master LoxiLB logs
kubectl logs -n kube-system -l app=loxilb-app

# Check worker LoxiLB-peer logs
kubectl logs -n kube-system -l app=loxilb-peer-app

# Check kube-loxilb logs
kubectl logs -n kube-system deployment/kube-loxilb

# Verify Calico installation
kubectl get pods -n calico-system
kubectl get installation default -o yaml

# Check Calico node status
kubectl get nodes
calicoctl node status

# Test Calico networking
kubectl run test-pod --image=busybox --rm -it -- sh
# Inside pod: ping <another-pod-ip>

# Check service configuration
kubectl get svc -o yaml <service-name>

# Verify endpoints
kubectl get endpoints <service-name> -o yaml

# Check LoxiLB load balancer state
kubectl exec -n kube-system <loxilb-pod> -- loxicmd get lb -o wide

# Check NAT entries
kubectl exec -n kube-system <loxilb-pod> -- loxicmd get conntrack

# Verify network interfaces (should not include Calico)
kubectl exec -n kube-system <loxilb-pod> -- loxicmd get port

# Test service connectivity from host
curl -v http://<service-ip>:<port>
nc -zv -u <service-ip> <udp-port>

# Check BGP status (if enabled)
kubectl exec -n kube-system <loxilb-pod> -- gobgp neighbor
kubectl exec -n kube-system <loxilb-pod> -- gobgp global rib

# Verify Calico network policies
kubectl get networkpolicies -A
kubectl describe networkpolicy <policy-name> -n <namespace>
```

### Performance Optimization:

```bash
# Enable connection tracking optimization
# In loxilb.yml, add to command:
- "--ct-max=100000"  # Increase connection tracking table size

# Enable conntrack garbage collection
- "--ct-gc-interval=60"  # Garbage collection interval in seconds

# Tune eBPF map sizes (if needed)
- "--ebpf-map-size=65536"
```

---

## Summary

This comprehensive guide demonstrates LoxiLB dual-deployment architecture with Calico CNI integration in a k3s environment. Key learnings include:

- **Dual-Deployment Architecture**: Separate LoxiLB instances on master and worker nodes with peer coordination
- **Calico CNI Integration**: Seamless integration with Calico overlay networking and automatic interface blacklisting
- **Multi-Protocol Support**: Simultaneous TCP and UDP services with fullnat mode
- **In-Cluster Load Balancing**: Cloud-native DaemonSet deployment with host network access
- **Liveness Probing**: Health monitoring for stateless protocols like UDP
- **Service Lifecycle Management**: Complete integration with Kubernetes service discovery and endpoint tracking
- **Network Policy Compatibility**: Works with Calico network policies without conflicts

This setup provides a production-ready, cloud-native load balancing solution with advanced CNI integration, suitable for Kubernetes environments requiring distributed load balancing with Calico networking.
