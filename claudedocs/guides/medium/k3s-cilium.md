# K3s Cilium External LoxiLB CICD Scenario

ref: https://github.com/loxilb-io/loxilb/tree/main/cicd/k3s-cilium

## Network Topology Overview

The test environment creates a Kubernetes (k3s) cluster using Cilium CNI with external LoxiLB load balancers deployed as Docker containers outside the cluster. This setup demonstrates a high-availability dual load balancer architecture with BGP-based route advertisement and VRRP/keepalived for failover.

![Network Topology](k3s-cilium.mmd)

### Nodes and Their Functions:

- **llb1**: Primary external LoxiLB load balancer with BGP and keepalived (VIP master)
- **llb2**: Secondary external LoxiLB load balancer with BGP and keepalived (VIP backup)
- **ep1, ep2, ep3**: Backend endpoint servers (31.31.31.1, 32.32.32.1, 33.33.33.1)
- **r1**: Core BGP router connecting user network to LoxiLB instances (11.11.11.0/24)
- **r2**: Backend router connecting LoxiLB instances to endpoints (10.10.10.0/24)
- **user**: Test client simulating external user traffic (1.1.1.1)
- **k3s-host**: Kubernetes k3s cluster host running Cilium CNI

### IP Address Configuration:

#### User Access Network (1.1.1.0/24):
- **user**: 1.1.1.1 (test client)
- **r1**: 1.1.1.254 (gateway)

#### LoxiLB Frontend Network (11.11.11.0/24 - VLAN 11):
- **r1**: 11.11.11.254 (BGP peer to LoxiLBs)
- **llb1**: 11.11.11.1 (primary LoxiLB, BGP AS 64512)
- **llb2**: 11.11.11.2 (secondary LoxiLB, BGP AS 64512)
- **VRRP VIP**: 11.11.11.11 (floating IP managed by keepalived)

#### LoxiLB Backend Network (10.10.10.0/24 - VLAN 10):
- **r2**: 10.10.10.254 (backend router)
- **llb1**: 10.10.10.1 (backend interface)
- **llb2**: 10.10.10.2 (backend interface)

#### Endpoint Networks (via r2):
- **ep1**: 31.31.31.1/24 (VLAN 31)
- **ep2**: 32.32.32.1/24 (VLAN 32)
- **ep3**: 33.33.33.1/24 (VLAN 33)

#### K3s Cluster Network:
- **k3s-host to llb1**: 12.12.12.254 → 12.12.12.1 (veth pair esysllb1/ellb1sys)
- **k3s-host to llb2**: 14.14.14.254 → 14.14.14.1 (veth pair esysllb2/ellb2sys)
- **Cluster CIDR**: 10.42.0.0/16 (Cilium-managed pod network)

### LoxiLB High Availability Architecture:

**Primary LoxiLB (llb1):**
- Docker container with eBPF data plane
- BGP speaker (AS 64512, Router ID 10.10.10.1)
- keepalived MASTER state (priority 100)
- API endpoint: 12.12.12.1:11111
- Manages VIP 11.11.11.11 actively
- Full NAT mode for all services
- BGP peering: r1 (11.11.11.254), k3s-host (12.12.12.254), r2 (10.10.10.254)

**Secondary LoxiLB (llb2):**
- Docker container with eBPF data plane
- BGP speaker (AS 64512, Router ID 10.10.10.2)
- keepalived BACKUP state (priority 50)
- API endpoint: 14.14.14.1:11111
- Takes over VIP 11.11.11.11 on llb1 failure
- Synchronized configuration with llb1
- BGP peering: r1 (11.11.11.254), k3s-host (14.14.14.254), r2 (10.10.10.254)

### Service Configuration:

1. **TCP Service (nginx-lb1):**
   - Virtual IP: Allocated from defaultPool (123.123.123.1/24)
   - TCP Port: 55002:80
   - Endpoints: nginx pod in k3s cluster
   - Mode: default (standard NAT mode)
   - externalTrafficPolicy: Local
   - Load Balancer Class: loxilb.io/loxilb
   - Advertised via BGP from both LoxiLBs

2. **UDP Service (udp-lb1):**
   - Virtual IP: Allocated from defaultPool (123.123.123.1/24)
   - UDP Port: 55003:33333
   - Endpoints: udp-echo pod in k3s cluster
   - Mode: default (standard NAT mode)
   - Liveness probe: Enabled
   - externalTrafficPolicy: Local
   - Load Balancer Class: loxilb.io/loxilb
   - Advertised via BGP from both LoxiLBs

3. **BGP Configuration:**
   - LoxiLB BGP AS: 64512
   - Router BGP AS: 64511 (r1) and 64512 (r2, k3s-host)
   - BGP peering: iBGP and eBGP sessions
   - Service IP advertisement: 123.123.123.0/24 pool
   - Next-hop self policy for k3s routes

4. **kube-loxilb Configuration:**
   - CIDR Pools: defaultPool=123.123.123.1/24
   - Dual LoxiLB endpoints: http://12.12.12.1:11111,http://14.14.14.1:11111
   - Deployed in k3s cluster as Deployment
   - Manages both LoxiLB instances for redundancy

5. **VRRP/keepalived Configuration:**
   - Virtual Router ID: 51
   - VIP: 11.11.11.11/24 (floating IP on VLAN 11)
   - Authentication: PASS (password: 50051)
   - MASTER: llb1 (priority 100)
   - BACKUP: llb2 (priority 50)
   - Notification scripts for state transitions

### Cilium CNI Integration:

**Cilium Installation:**
- Installed via cilium CLI tool
- Direct integration with k3s (--flannel-backend=none)
- Cluster CIDR: 10.42.0.0/16
- Metrics server disabled for lightweight setup
- No special interface blacklisting required (external LoxiLB)

**K3s Configuration for Cilium:**
```bash
curl -sfL https://get.k3s.io | INSTALL_K3S_EXEC="server \
  --disable traefik \
  --disable servicelb \
  --disable-cloud-controller \
  --disable metrics-server \
  --kubelet-arg cloud-provider=external \
  --flannel-backend=none \
  --cluster-cidr=10.42.0.0/16" K3S_KUBECONFIG_MODE="644" sh -
```

**Cilium Features in This Scenario:**
- VXLAN overlay networking for pod-to-pod communication
- External load balancer integration via kube-loxilb
- No conflicts with external LoxiLB (separate network domains)
- Native routing for cluster services
- Support for both TCP and UDP service types

### Network Architecture Highlights:

**Multi-Tier Design:**
1. **User Tier**: External clients accessing services via VIP
2. **Load Balancer Tier**: Dual LoxiLB with HA failover
3. **Routing Tier**: BGP-enabled routers (r1, r2) for traffic distribution
4. **Backend Tier**: Endpoint servers and k3s pods
5. **Cluster Network**: Cilium CNI managing pod networking

**Traffic Flow (TCP Service Example):**
```
user (1.1.1.1)
  → r1 (1.1.1.254)
  → BGP routes to VIP 11.11.11.11 (keepalived on llb1/llb2)
  → llb1/llb2 load balances to 123.123.123.1:55002 (service VIP)
  → llb1/llb2 NAT to k3s nginx pod via 12.12.12.254 or 14.14.14.254
  → Cilium CNI routes within cluster
  → nginx pod responds
  → return path via LoxiLB NAT
```

**High Availability Mechanisms:**
- **VRRP**: keepalived manages floating VIP (11.11.11.11) with sub-second failover
- **BGP**: Both LoxiLBs advertise service routes; traffic shifts on BGP withdrawal
- **Dual API**: kube-loxilb configures both LoxiLBs simultaneously
- **Stateless Design**: Each LoxiLB maintains independent state; no session sync needed

---
## Test Scenarios

The test suite validates external LoxiLB deployment with Cilium CNI in a k3s environment with high availability:

### Test Case 1: TCP Service Validation with Cilium CNI

- **Objective**: Verify TCP service functionality through external LoxiLB in k3s with Cilium CNI
- **Setup**: nginx pod deployed in k3s cluster with LoadBalancer service via external LoxiLB
- **Validation**: Confirms HTTP access to nginx service via external IP with BGP routing

### Detailed Procedure:

1. **Environment Preparation**:
   - Deploy dual LoxiLB Docker containers (llb1, llb2)
   - Configure BGP on both LoxiLBs and routers (r1, r2)
   - Setup keepalived for VRRP high availability
   - Create network topology with VLANs and routing
   - Deploy k3s cluster with Cilium CNI integration
   - Install kube-loxilb deployment pointing to both LoxiLBs
   - Deploy nginx pod with LoadBalancer service

2. **LoxiLB Docker Deployment**:
   - Spawn llb1 with BGP and keepalived: `spawn_docker_host --dock-type loxilb --dock-name llb1 --with-bgp yes --with-ka in`
   - Spawn llb2 with BGP and keepalived: `spawn_docker_host --dock-type loxilb --dock-name llb2 --with-bgp yes --with-ka in`
   - Configure veth pairs for k3s connectivity: esysllb1/ellb1sys, esysllb2/ellb2sys
   - Both containers run with privileged mode and eBPF support

3. **BGP Configuration**:
   - llb1 BGP: AS 64512, Router ID 10.10.10.1
   - llb2 BGP: AS 64512, Router ID 10.10.10.2
   - r1 eBGP: AS 64511, peers with llb1 and llb2
   - k3s-host iBGP: AS 64512, peers with llb1 and llb2
   - Service route advertisement: 123.123.123.0/24

4. **keepalived HA Setup**:
   - VRRP instance: VI_1 (router ID 51)
   - llb1 state: MASTER (priority 100)
   - llb2 state: BACKUP (priority 50)
   - VIP: 11.11.11.11/24 on VLAN 11 interface
   - Notification scripts for state change logging

5. **K3s Cilium Installation**:
   - Install k3s with disabled servicelb and Flannel
   - Install Cilium CLI and deploy Cilium CNI: `cilium install`
   - Verify Cilium pods: `kubectl get pods -n kube-system | grep cilium`
   - Configure cluster CIDR: 10.42.0.0/16
   - Wait for Cilium to be ready (60 seconds)

6. **kube-loxilb Configuration**:
   - Deploy kube-loxilb operator: `kubectl apply -f kube-loxilb.yml`
   - Dual LoxiLB endpoints: --loxiURL=http://12.12.12.1:11111,http://14.14.14.1:11111
   - CIDR pool: --cidrPools=defaultPool=123.123.123.1/24
   - kube-loxilb configures both LoxiLBs for redundancy

7. **Service Discovery**:
   - Wait for LoadBalancer service to get external IP: `kubectl get svc | grep "nginx-lb1"`
   - Expected external IP: 123.123.123.1
   - Extract allocated external IP and port from service

8. **Service Testing**:
   - From user container, perform HTTP request: `curl -s --connect-timeout 10 http://123.123.123.1:55002`
   - Verify response contains "Welcome to nginx"
   - Traffic flows: user → r1 → VIP 11.11.11.11 (llb1) → service VIP → LoxiLB NAT → k3s pod

9. **Cilium Integration Validation**:
   - Verify Cilium pods are running: `kubectl get pods -n kube-system | grep cilium`
   - Check Cilium status: `cilium status`
   - Verify pod networking: `kubectl exec <pod> -- ping <other-pod-ip>`
   - Test external service access through LoxiLB
   - Confirm Cilium doesn't interfere with external load balancing

10. **BGP Route Validation**:
    - Check BGP neighbors on llb1: `docker exec llb1 gobgp neighbor`
    - Verify route advertisement: `docker exec llb1 gobgp global rib`
    - Confirm r1 receives routes: `docker exec r1 ip route | grep 123.123.123`
    - Validate next-hop policies are applied

### Result:

```
cilium-k3s (kube-loxilb) tcp [OK]
```

### Key Technical Points:

- This test validates external LoxiLB deployment with Cilium CNI integration
- Demonstrates high availability through VRRP and dual BGP sessions
- Confirms default NAT mode for standard load balancing
- Validates externalTrafficPolicy: Local for source IP preservation
- Tests dual LoxiLB configuration and redundancy

---
### Test Case 2: UDP Service Validation with Liveness Probing

- **Objective**: Verify UDP service functionality with liveness probing in external LoxiLB with Cilium
- **Setup**: UDP echo server pod with liveness-enabled LoadBalancer service
- **Validation**: Confirms UDP traffic handling and health monitoring through external LoxiLB

### Detailed Procedure:

1. **UDP Service Deployment**:
   - Deploy UDP echo server pod: `kubectl apply -f udp-svc-lb.yml`
   - Pod image: loxilbio/udp-echo:latest
   - Container port: 33333
   - Service type: LoadBalancer with UDP protocol

2. **Liveness Probe Configuration**:
   - Annotation: `loxilb.io/liveness: "yes"`
   - Enables health monitoring for UDP service
   - Both llb1 and llb2 perform periodic health checks
   - Unhealthy endpoints removed from load balancing pool

3. **Service Configuration**:
   - Load balancer mode: default (standard NAT)
   - externalTrafficPolicy: Local
   - Service port: 55003
   - Target port: 33333
   - Expected VIP: Allocated from 123.123.123.1/24 pool

4. **UDP Traffic Testing**:
   - From user container, use UDP client: `timeout 10 ../common/udp_client 123.123.123.1 55003`
   - Send UDP packets to service VIP
   - Verify echo response from UDP server
   - Expected response contains "Client"

5. **Liveness Validation**:
   - Both LoxiLBs monitor UDP endpoint health
   - Check llb1 health status: `docker exec llb1 loxicmd get ep`
   - Check llb2 health status: `docker exec llb2 loxicmd get ep`
   - Verify endpoint status: `kubectl get endpoints udp-lb1`
   - Simulate pod failure and verify removal from load balancing

6. **Dual LoxiLB UDP Handling**:
   - Both LoxiLBs maintain UDP connection tracking
   - Verify load balancer rules: `docker exec llb1 loxicmd get lb -o wide`
   - Test failover: stop llb1, verify llb2 takes over
   - Confirm VRRP transitions VIP correctly
   - Validate UDP service continuity during failover

7. **Cilium UDP Routing**:
   - Verify Cilium doesn't interfere with external UDP load balancing
   - Test UDP packet routing through Cilium overlay within cluster
   - Confirm NAT traversal works correctly through external LoxiLB
   - Validate pod-to-pod UDP communication (separate from external LB)

### Result:

```
cilium-k3s (kube-loxilb) udp [OK]
```

### Key Technical Points:

- This test validates UDP protocol handling with external load balancers
- Demonstrates liveness probing for UDP services (typically stateless)
- Confirms default NAT mode works for UDP traffic
- Validates Cilium compatibility with external UDP load balancing
- Tests dual LoxiLB health monitoring and failover

---
### Test Case 3: High Availability Failover and BGP Convergence

- **Objective**: Verify LoxiLB high availability failover mechanisms with BGP and VRRP
- **Setup**: Both LoxiLBs configured with services, simulate primary failure
- **Validation**: Confirms seamless failover with minimal traffic disruption

### Detailed Procedure:

1. **Initial State Verification**:
   - Verify both services are active: `kubectl get svc`
   - Expected: nginx-lb1 (TCP) and udp-lb1 (UDP) both have external IPs
   - Check keepalived state: llb1=MASTER, llb2=BACKUP
   - Verify VIP ownership: `docker exec llb1 ip addr show | grep 11.11.11.11`
   - Confirm BGP sessions: Both LoxiLBs peering with r1, r2, k3s-host

2. **BGP Route Advertisement**:
   - Check llb1 advertises routes: `docker exec llb1 gobgp global rib`
   - Check llb2 advertises routes: `docker exec llb2 gobgp global rib`
   - Verify r1 receives both advertisements: `docker exec r1 ip route show`
   - Confirm route preference (both equal-cost paths available)

3. **Traffic Baseline**:
   - Establish continuous traffic flow to TCP service
   - Establish continuous traffic flow to UDP service
   - Monitor connection success rate and latency
   - Verify traffic goes through llb1 (MASTER)

4. **Primary LoxiLB Failure Simulation**:
   - Stop llb1 container: `docker stop llb1`
   - Monitor keepalived transition on llb2: BACKUP → MASTER
   - Expected transition time: <1 second
   - Verify VIP moves to llb2: `docker exec llb2 ip addr show | grep 11.11.11.11`

5. **BGP Convergence**:
   - Monitor BGP session state changes
   - llb1 BGP sessions go down (peer unreachable)
   - r1 withdraws llb1 routes, converges to llb2 routes
   - Expected BGP convergence time: 3-5 seconds
   - Verify new routes: `docker exec r1 ip route show | grep 123.123.123`

6. **Service Continuity Validation**:
   - Test TCP service: `curl -s http://123.123.123.1:55002`
   - Test UDP service: `udp_client 123.123.123.1 55003`
   - Verify both services respond correctly
   - Confirm traffic now goes through llb2
   - Monitor any packet loss during transition

7. **Primary LoxiLB Recovery**:
   - Start llb1 container: `docker start llb1`
   - Monitor keepalived: llb1 becomes BACKUP (lower priority than MASTER llb2)
   - Verify BGP sessions re-establish
   - Confirm both LoxiLBs now advertise routes
   - No traffic disruption (llb2 remains MASTER)

8. **Load Balancer State Synchronization**:
   - Verify llb1 receives service configuration from kube-loxilb
   - Check llb1 load balancer rules: `docker exec llb1 loxicmd get lb -o wide`
   - Confirm llb1 and llb2 have identical service configurations
   - Validate both LoxiLBs can handle requests (via direct access)

9. **Manual Failback Testing** (Optional):
   - Stop llb2 to force VIP back to llb1
   - Monitor keepalived transition: llb1 BACKUP → MASTER
   - Verify services remain accessible
   - Restart llb2 and verify stable state

### Result:

```
k3s-cilium (kube-loxilb) high-availability [OK]
```

### Key Technical Points:

- Validates VRRP failover with sub-second VIP transition
- Demonstrates BGP convergence and route withdrawal
- Confirms dual LoxiLB configuration synchronization
- Tests service continuity during failure scenarios
- Validates stateless load balancing design (no session sync required)

---
## Special Kubernetes Integration Features

### kube-loxilb Integration:

- **Deployment**: Runs as a Kubernetes deployment in kube-system namespace
- **Service Discovery**: Automatically discovers services with LoadBalancer type
- **Endpoint Management**: Tracks pod endpoints and updates both LoxiLB instances
- **Dual LoxiLB Support**: Configures both llb1 and llb2 simultaneously for HA
- **External Mode**: Manages external LoxiLB containers via API endpoints

### kube-loxilb Configuration (kube-loxilb.yml):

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
        # Dual LoxiLB endpoints for high availability
        - --loxiURL=http://12.12.12.1:11111,http://14.14.14.1:11111
        # Service IP pool
        - --cidrPools=defaultPool=123.123.123.1/24
```

### External LoxiLB Docker Deployment:

**LoxiLB Container Features:**
- eBPF data plane for high-performance packet processing
- BGP speaker with full routing protocol support
- keepalived for VRRP-based high availability
- API server for Kubernetes integration (port 11111)
- Privileged mode for eBPF map access and network operations

**Docker Spawn Command (via config.sh):**
```bash
# Primary LoxiLB with BGP and keepalived
spawn_docker_host --dock-type loxilb --dock-name llb1 \
  --with-bgp yes --bgp-config $(pwd)/llb1_gobgp_config \
  --with-ka in --ka-config $(pwd)/keepalived_config1

# Secondary LoxiLB with BGP and keepalived
spawn_docker_host --dock-type loxilb --dock-name llb2 \
  --with-bgp yes --bgp-config $(pwd)/llb2_gobgp_config \
  --with-ka in --ka-config $(pwd)/keepalived_config2
```

### Cilium CNI Integration:

**Cilium Installation:**
```bash
# Install Cilium CLI
CILIUM_CLI_VERSION=$(curl -s https://raw.githubusercontent.com/cilium/cilium-cli/master/stable.txt)
CLI_ARCH=amd64
curl -L --fail --remote-name-all https://github.com/cilium/cilium-cli/releases/download/${CILIUM_CLI_VERSION}/cilium-linux-${CLI_ARCH}.tar.gz
sudo tar xzvfC cilium-linux-${CLI_ARCH}.tar.gz /usr/local/bin

# Install Cilium in k3s cluster
cilium install
```

**K3s Configuration for Cilium:**
```bash
curl -sfL https://get.k3s.io | INSTALL_K3S_EXEC="server \
  --disable traefik \
  --disable servicelb \
  --disable-cloud-controller \
  --disable metrics-server \
  --kubelet-arg cloud-provider=external \
  --flannel-backend=none \
  --cluster-cidr=10.42.0.0/16" K3S_KUBECONFIG_MODE="644" sh -
```

**Cilium Features:**
- VXLAN overlay for pod-to-pod communication
- Native routing for cluster services
- No interface conflicts with external LoxiLB
- Support for TCP, UDP, and SCTP protocols
- Integration with kube-loxilb for external load balancing

### Service Annotations and Features:

**Default NAT Mode:**
```yaml
metadata:
  annotations:
    loxilb.io/lbmode: "default"
```
- Standard source NAT for load balancing
- Simpler than fullnat, suitable for most use cases
- External LoxiLB performs NAT translation

**Liveness Probing:**
```yaml
metadata:
  annotations:
    loxilb.io/liveness: "yes"
```
- Enables health monitoring for endpoints
- Supports UDP services (typically stateless)
- Both LoxiLBs perform independent health checks
- Automatic removal of unhealthy backends

**externalTrafficPolicy: Local:**
```yaml
spec:
  externalTrafficPolicy: Local
```
- Routes traffic only to local node endpoints
- Preserves source IP at node level
- Reduces inter-node traffic
- Compatible with external LoxiLB architecture

### BGP and Routing Configuration:

**llb1 BGP Configuration (gobgp.conf):**
```toml
[global.config]
  as = 64512
  router-id = "10.10.10.1"

[[neighbors]]
  [neighbors.config]
    neighbor-address = "10.10.10.254"  # r2 (backend router)
    peer-as = 64512

[[neighbors]]
  [neighbors.config]
    neighbor-address = "12.12.12.254"  # k3s-host
    peer-as = 64512

[[neighbors]]
  [neighbors.config]
    neighbor-address = "11.11.11.254"  # r1 (eBGP peer)
    peer-as = 64511
```

**keepalived Configuration (keepalived.conf - llb1):**
```
vrrp_instance VI_1 {
    state MASTER
    interface eth1  # VLAN 11 interface
    virtual_router_id 51
    priority 100
    advert_int 1
    authentication {
        auth_type PASS
        auth_pass 50051
    }
    virtual_ipaddress {
        11.11.11.11/24
    }
    notify /etc/keepalived/notify.sh
}
```

**keepalived Configuration (keepalived.conf - llb2):**
```
vrrp_instance VI_1 {
    state BACKUP
    interface eth1  # VLAN 11 interface
    virtual_router_id 51
    priority 50
    advert_int 1
    authentication {
        auth_type PASS
        auth_pass 50051
    }
    virtual_ipaddress {
        11.11.11.11/24
    }
    notify /etc/keepalived/notify.sh
}
```

## Test Execution Flow

1. Docker container deployment for network infrastructure (llb1, llb2, r1, r2, ep1-3, user)
2. Network connectivity setup with VLANs and routing
3. Veth pair creation for k3s-to-LoxiLB connectivity
4. BGP configuration on LoxiLBs and routers
5. keepalived VRRP setup for high availability
6. K3s cluster installation with Cilium CNI
7. Cilium installation and verification
8. Bird BGP daemon installation on k3s host
9. kube-loxilb deployment for dual LoxiLB management
10. Service deployments (nginx, UDP echo)
11. TCP service testing via external LoxiLB
12. UDP service testing with liveness probing
13. High availability failover validation
14. BGP convergence and route advertisement testing

## Key Technology Features Demonstrated

1. **External LoxiLB Deployment**: Load balancers run outside k3s cluster as Docker containers
2. **High Availability**: Dual LoxiLB with VRRP/keepalived for VIP failover
3. **BGP Route Advertisement**: Multi-tier BGP architecture with iBGP and eBGP
4. **Cilium CNI Integration**: Seamless integration with Cilium overlay networking
5. **Multi-Protocol Support**: Simultaneous TCP and UDP services
6. **Liveness Probing**: Health monitoring for stateless protocols
7. **Default NAT Mode**: Standard NAT for external load balancing
8. **VLAN Segmentation**: Network isolation and traffic separation
9. **Full NAT Mode**: Available via pre-configured load balancer rules
10. **Service Lifecycle Management**: Kubernetes-native service discovery and management

## Configuration Files

### Key YAML Files:

- **kube-loxilb.yml**: kube-loxilb deployment with dual LoxiLB endpoints
- **nginx-svc-lb1.yml**: TCP/HTTP nginx service with default NAT mode
- **udp-svc-lb.yml**: UDP echo service with liveness probing
- **nginx.yml**: Basic nginx pod and service (internal cluster service)
- **sctp-svc-lb.yml**: SCTP service configuration (available but not tested by default)

### Network Configuration Scripts:

- **config.sh**: Main setup script for Docker containers, networking, and k3s
- **rmconfig.sh**: Cleanup script to remove configuration
- **validation.sh**: Automated test execution script

### BGP and HA Configuration:

- **llb1_gobgp_config/gobgp.conf**: BGP configuration for primary LoxiLB
- **llb2_gobgp_config/gobgp.conf**: BGP configuration for secondary LoxiLB
- **keepalived_config1/keepalived.conf**: VRRP configuration for llb1 (MASTER)
- **keepalived_config2/keepalived.conf**: VRRP configuration for llb2 (BACKUP)
- **r1_config/**: BGP configuration for router r1 (eBGP peer)
- **r2_config/**: BGP configuration for router r2 (backend router)
- **bird_config/bird.conf**: BGP configuration for k3s host Bird daemon

### Integration Components:

- **kube-loxilb**: Kubernetes operator for external LoxiLB management
- **LoxiLB Containers**: External load balancers with eBPF data plane
- **Cilium**: Container networking and network policy engine
- **keepalived**: VRRP daemon for high availability
- **goBGP**: BGP routing protocol implementation
- **Bird**: BGP daemon on k3s host for route learning

This comprehensive test suite validates external LoxiLB deployment with Cilium CNI, demonstrating high availability, BGP-based routing, and seamless integration with cloud-native Kubernetes environments.

---

## APPENDIX - Configuration Examples

### 1. K3s Installation with Cilium (config.sh excerpt)

```bash
#!/bin/bash

# If k3s setup exists, skip installation
if [[ -f "/usr/local/bin/k3s-uninstall.sh" ]]; then
  echo "K3s exists"
  sleep 10
else
  echo "Start K3s installation"

  # Install k3s with Cilium preparation
  curl -sfL https://get.k3s.io | INSTALL_K3S_EXEC="server \
    --disable traefik \
    --disable servicelb \
    --disable-cloud-controller \
    --disable metrics-server \
    --kubelet-arg cloud-provider=external \
    --flannel-backend=none \
    --cluster-cidr=10.42.0.0/16" K3S_KUBECONFIG_MODE="644" sh -

  sleep 10

  # Install Cilium CLI
  CILIUM_CLI_VERSION=$(curl -s https://raw.githubusercontent.com/cilium/cilium-cli/master/stable.txt)
  CLI_ARCH=amd64
  if [ "$(uname -m)" = "aarch64" ]; then CLI_ARCH=arm64; fi
  curl -L --fail --remote-name-all https://github.com/cilium/cilium-cli/releases/download/${CILIUM_CLI_VERSION}/cilium-linux-${CLI_ARCH}.tar.gz{,.sha256sum}
  sha256sum --check cilium-linux-${CLI_ARCH}.tar.gz.sha256sum
  sudo tar xzvfC cilium-linux-${CLI_ARCH}.tar.gz /usr/local/bin
  rm cilium-linux-${CLI_ARCH}.tar.gz{,.sha256sum}

  # Copy k3s config
  sudo cat /etc/rancher/k3s/k3s.yaml > ~/.kube/config

  # Install Cilium
  cilium install
  sleep 60

  # Check kubectl works
  kubectl get pods -A

  # Remove taints in k3s if any
  kubectl taint nodes --all node.cloudprovider.kubernetes.io/uninitialized=false:NoSchedule-

  echo "End K3s installation"
fi
```

### 2. kube-loxilb Configuration (kube-loxilb.yml)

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
  - apiGroups:
      - ""
    resources:
      - nodes
      - pods
      - endpoints
      - services
      - namespaces
      - services/status
    verbs:
      - get
      - watch
      - list
      - patch
      - update
  - apiGroups:
      - discovery.k8s.io
    resources:
      - endpointslices
    verbs:
      - get
      - watch
      - list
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
    app: loxilb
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
      tolerations:
        - effect: NoSchedule
          operator: Exists
        - key: CriticalAddonsOnly
          operator: Exists
        - effect: NoExecute
          operator: Exists
      priorityClassName: system-node-critical
      serviceAccountName: kube-loxilb
      terminationGracePeriodSeconds: 0
      containers:
      - name: kube-loxilb
        image: ghcr.io/loxilb-io/kube-loxilb:latest
        imagePullPolicy: Always
        command:
        - /bin/kube-loxilb
        args:
        # Dual LoxiLB endpoints for high availability
        - --loxiURL=http://12.12.12.1:11111,http://14.14.14.1:11111
        # Service IP allocation pool
        - --cidrPools=defaultPool=123.123.123.1/24
        resources:
          requests:
            cpu: "100m"
            memory: "50Mi"
          limits:
            cpu: "100m"
            memory: "50Mi"
        securityContext:
          privileged: true
          capabilities:
            add: ["NET_ADMIN", "NET_RAW"]
```

### 3. External LoxiLB Docker Deployment (config.sh excerpt)

```bash
#!/bin/bash

source ../common.sh

echo "Spawning all hosts"

# Primary LoxiLB with BGP and keepalived
spawn_docker_host --dock-type loxilb --dock-name llb1 \
  --with-bgp yes --bgp-config $(pwd)/llb1_gobgp_config \
  --with-ka in --ka-config $(pwd)/keepalived_config1

# Secondary LoxiLB with BGP and keepalived
spawn_docker_host --dock-type loxilb --dock-name llb2 \
  --with-bgp yes --bgp-config $(pwd)/llb2_gobgp_config \
  --with-ka in --ka-config $(pwd)/keepalived_config2

# Endpoint servers
spawn_docker_host --dock-type host --dock-name ep1
spawn_docker_host --dock-type host --dock-name ep2
spawn_docker_host --dock-type host --dock-name ep3

# Routers with BGP
spawn_docker_host --dock-type host --dock-name r1 \
  --with-bgp yes --bgp-config $(pwd)/r1_config
spawn_docker_host --dock-type host --dock-name r2 \
  --with-bgp yes --bgp-config $(pwd)/r2_config

# Test client
spawn_docker_host --dock-type host --dock-name user

# Network connectivity
connect_docker_hosts user r1
connect_docker_hosts r1 llb1
connect_docker_hosts r1 llb2
connect_docker_hosts llb1 r2
connect_docker_hosts llb2 r2
connect_docker_hosts r2 ep1
connect_docker_hosts r2 ep2
connect_docker_hosts r2 ep3

# Create veth pairs for k3s connectivity
sudo ip link add ellb1sys type veth peer name esysllb1
sudo ip link set ellb1sys netns llb1
sudo ip -n llb1 link set ellb1sys up
sudo ip -n llb1 addr add 12.12.12.1/24 dev ellb1sys
sudo ip link set esysllb1 up
sudo ip addr add 12.12.12.254/24 dev esysllb1

sudo ip link add ellb2sys type veth peer name esysllb2
sudo ip link set ellb2sys netns llb2
sudo ip -n llb2 link set ellb2sys up
sudo ip -n llb2 addr add 14.14.14.1/24 dev ellb2sys
sudo ip link set esysllb2 up
sudo ip addr add 14.14.14.254/24 dev esysllb2

# Configure VLANs and IP addressing
# (VLAN and IP configuration commands omitted for brevity)

# keepalive will take few seconds to be UP and running
sleep 60
```

### 4. llb1 BGP Configuration (llb1_gobgp_config/gobgp.conf)

```toml
[global.config]
  as = 64512
  router-id = "10.10.10.1"

# Peer with backend router (iBGP)
[[neighbors]]
  [neighbors.config]
    neighbor-address = "10.10.10.254"
    peer-as = 64512

# Peer with k3s host (iBGP)
[[neighbors]]
  [neighbors.config]
    neighbor-address = "12.12.12.254"
    peer-as = 64512

# Peer with r1 (eBGP)
[[neighbors]]
  [neighbors.config]
    neighbor-address = "11.11.11.254"
    peer-as = 64511

# Export policy configuration
[global.apply-policy.config]
  export-policy-list = [ "set-next-hop-self", "ext" ]

# Neighbor sets for policy application
[[defined-sets.neighbor-sets]]
  neighbor-set-name = "k3s"
  neighbor-info-list = [ "12.12.12.254", "10.10.10.254" ]

[[defined-sets.neighbor-sets]]
  neighbor-set-name = "ebgpn"
  neighbor-info-list = [ "11.11.11.254" ]

# Next-hop self policy for k3s routes
[[policy-definitions]]
  name = "set-next-hop-self"
  [[policy-definitions.statements]]
    [policy-definitions.statements.conditions.match-neighbor-set]
      neighbor-set = "k3s"
    [policy-definitions.statements.actions.bgp-actions]
      set-next-hop = "12.12.12.1"
      set-local-pref = 200

# External BGP policy
[[policy-definitions]]
  name = "ext"
  [[policy-definitions.statements]]
    [policy-definitions.statements.conditions.match-neighbor-set]
      neighbor-set = "ebgpn"
    [policy-definitions.statements.actions.bgp-actions]
      set-next-hop = "11.11.11.11"
```

### 5. keepalived Configuration for llb1 (keepalived_config1/keepalived.conf)

```
vrrp_instance VI_1 {
    state MASTER
    interface eth1
    virtual_router_id 51
    priority 100
    advert_int 1
    authentication {
        auth_type PASS
        auth_pass 50051
    }
    virtual_ipaddress {
        11.11.11.11/24
    }
    notify /etc/keepalived/notify.sh
}
```

### 6. keepalived Configuration for llb2 (keepalived_config2/keepalived.conf)

```
vrrp_instance VI_1 {
    state BACKUP
    interface eth1
    virtual_router_id 51
    priority 50
    advert_int 1
    authentication {
        auth_type PASS
        auth_pass 50051
    }
    virtual_ipaddress {
        11.11.11.11/24
    }
    notify /etc/keepalived/notify.sh
}
```

### 7. TCP Service with Default NAT (nginx-svc-lb1.yml)

```yaml
apiVersion: v1
kind: Service
metadata:
  name: nginx-lb1
  annotations:
    loxilb.io/lbmode: "default"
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
  containers:
    - name: nginx-test
      image: nginx:stable
      ports:
        - containerPort: 80
```

### 8. UDP Service with Liveness (udp-svc-lb.yml)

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
      image: loxilbio/udp-echo
      ports:
        - containerPort: 33333
```

### 9. Bird BGP Configuration (bird_config/bird.conf)

```
# Bird BGP configuration for k3s host
router id 12.12.12.254;

protocol device {
    scan time 10;
}

protocol direct {
    ipv4;
}

protocol kernel {
    ipv4 {
        export all;
    };
}

# BGP session with llb1
protocol bgp llb1 {
    local as 64512;
    neighbor 12.12.12.1 as 64512;
    ipv4 {
        import all;
        export none;
    };
}

# BGP session with llb2
protocol bgp llb2 {
    local as 64512;
    neighbor 14.14.14.1 as 64512;
    ipv4 {
        import all;
        export none;
    };
}
```

---

## Configuration Customization Guide

This section helps users adapt the configuration files to their specific network environment.

### Network Environment Customization

#### 1. IP Address Configuration

**Scenario**: You have different network segments in your environment.

**Example**: Your networks use `172.16.0.0/16` and service pool uses `10.100.0.0/24`

**Files to modify**:

**config.sh:**
```bash
# Change user network
config_docker_host --host1 user --host2 r1 --ptype phy --addr 172.16.1.1/24 --gw 172.16.1.254
config_docker_host --host1 r1 --host2 user --ptype phy --addr 172.16.1.254/24

# Change LoxiLB frontend network (VLAN 11)
config_docker_host --host1 r1 --host2 llb1 --ptype vlan --id 11 --addr 172.16.11.254/24 --gw 172.16.11.11
config_docker_host --host1 llb1 --host2 r1 --ptype vlan --id 11 --addr 172.16.11.1/24

# Update veth pair IPs for k3s connectivity
sudo ip -n llb1 addr add 172.16.20.1/24 dev ellb1sys
sudo ip addr add 172.16.20.254/24 dev esysllb1
```

**kube-loxilb.yml:**
```yaml
args:
# Update LoxiLB API endpoints
- --loxiURL=http://172.16.20.1:11111,http://172.16.21.1:11111
# Update service IP pool
- --cidrPools=defaultPool=10.100.0.1/24
```

**llb1_gobgp_config/gobgp.conf:**
```toml
[global.config]
  router-id = "172.16.10.1"  # Update router ID

[[neighbors]]
  [neighbors.config]
    neighbor-address = "172.16.20.254"  # Update k3s peer
```

#### 2. VRRP VIP Customization

**Scenario**: You want to use a different VRRP VIP.

**keepalived_config1/keepalived.conf:**
```
virtual_ipaddress {
    172.16.11.100/24  # Your custom VIP
}
```

**Update routing and BGP policies to use new VIP:**
```bash
# In config.sh, update routes to VIP
$hexec r1 ip route add <service-pool> via 172.16.11.100
```

#### 3. Service IP Pool Customization

**Scenario**: You want to use a different IP range for LoadBalancer services.

**kube-loxilb.yml:**
```yaml
args:
- --cidrPools=defaultPool=10.200.0.0/24,premiumPool=10.201.0.0/24
```

**Service YAML with pool selection:**
```yaml
metadata:
  annotations:
    loxilb.io/pool: "premiumPool"
```

#### 4. Cluster CIDR Customization

**Scenario**: You want to use a different pod network range.

**config.sh:**
```bash
# In k3s installation command
--cluster-cidr=10.244.0.0/16  # Your pod network
```

**Ensure Cilium is compatible with the CIDR (Cilium auto-detects from k3s).**

### Advanced LoxiLB Configuration

#### 1. Add More LoxiLB Instances

**Scenario**: You want to add a third LoxiLB for additional redundancy.

**config.sh:**
```bash
# Spawn third LoxiLB
spawn_docker_host --dock-type loxilb --dock-name llb3 \
  --with-bgp yes --bgp-config $(pwd)/llb3_gobgp_config \
  --with-ka in --ka-config $(pwd)/keepalived_config3

# Create veth pair for k3s connectivity
sudo ip link add ellb3sys type veth peer name esysllb3
sudo ip link set ellb3sys netns llb3
sudo ip -n llb3 link set ellb3sys up
sudo ip -n llb3 addr add 16.16.16.1/24 dev ellb3sys
sudo ip link set esysllb3 up
sudo ip addr add 16.16.16.254/24 dev esysllb3
```

**kube-loxilb.yml:**
```yaml
args:
- --loxiURL=http://12.12.12.1:11111,http://14.14.14.1:11111,http://16.16.16.1:11111
```

**keepalived_config3/keepalived.conf:**
```
vrrp_instance VI_1 {
    state BACKUP
    priority 25  # Lower than llb1 and llb2
    # ... rest of config
}
```

#### 2. Enable Full NAT Mode

**Scenario**: You need full NAT for complex network topologies.

**Service YAML:**
```yaml
metadata:
  annotations:
    loxilb.io/lbmode: "fullnat"
```

**Or configure at LoxiLB level via pre-configured rules (see config.sh):**
```bash
create_lb_rule llb1 20.20.20.1 --tcp=2020:8080 \
  --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1 \
  --mode=fullnat --bgp
```

#### 3. Adjust keepalived Priorities

**Scenario**: You want to prefer a specific LoxiLB as primary.

**keepalived_config1/keepalived.conf (llb1):**
```
priority 150  # Higher priority (was 100)
```

**keepalived_config2/keepalived.conf (llb2):**
```
priority 100  # Medium priority (was 50)
```

#### 4. BGP AS Number Customization

**Scenario**: You need to use different BGP AS numbers.

**llb1_gobgp_config/gobgp.conf:**
```toml
[global.config]
  as = 65001  # Your AS number

[[neighbors]]
  [neighbors.config]
    neighbor-address = "11.11.11.254"
    peer-as = 65000  # Peer AS number
```

**Update kube-loxilb and router configurations accordingly.**

### Cilium Customization

#### 1. Cilium IPAM Mode

**Scenario**: You want to use different Cilium IPAM modes.

**After cilium install:**
```bash
# Cluster pool IPAM (default)
cilium install

# Kubernetes host-scope IPAM
cilium install --set ipam.mode=kubernetes
```

#### 2. Cilium Tunnel Mode

**Scenario**: You want to use GENEVE instead of VXLAN.

```bash
cilium install --set tunnel=geneve
```

#### 3. Cilium Network Policies

**Scenario**: You want to enable Cilium network policies.

```bash
# Install with network policy support
cilium install --set policyEnforcementMode=default
```

**Apply network policy:**
```yaml
apiVersion: cilium.io/v2
kind: CiliumNetworkPolicy
metadata:
  name: allow-from-loxilb
spec:
  endpointSelector:
    matchLabels:
      what: nginx-test
  ingress:
  - fromCIDR:
    - 12.12.12.0/24
    - 14.14.14.0/24
```

### Validation Commands for Custom Configuration

```bash
# Verify external LoxiLB connectivity
ping -c 3 12.12.12.1
ping -c 3 14.14.14.1

# Check keepalived state
docker exec llb1 cat /var/run/keepalived.state
docker exec llb2 cat /var/run/keepalived.state

# Verify VRRP VIP
docker exec llb1 ip addr show | grep 11.11.11.11
docker exec llb2 ip addr show | grep 11.11.11.11

# Check BGP sessions
docker exec llb1 gobgp neighbor
docker exec llb2 gobgp neighbor

# Verify BGP routes
docker exec llb1 gobgp global rib
docker exec r1 ip route show | grep 123.123.123

# Check Cilium status
cilium status
kubectl get pods -n kube-system | grep cilium

# Verify service IP allocation
kubectl get svc -o wide

# Test TCP service
curl -s --connect-timeout 10 http://123.123.123.1:55002

# Test UDP service
timeout 10 ./udp_client 123.123.123.1 55003

# Check LoxiLB load balancer rules
docker exec llb1 loxicmd get lb -o wide
docker exec llb2 loxicmd get lb -o wide

# Verify endpoint health
docker exec llb1 loxicmd get ep
docker exec llb2 loxicmd get ep

# Check connection tracking
docker exec llb1 loxicmd get conntrack
docker exec llb2 loxicmd get conntrack

# Test failover
docker stop llb1
# Verify VIP moves to llb2
docker exec llb2 ip addr show | grep 11.11.11.11
# Test service still works
curl -s http://123.123.123.1:55002
# Restart llb1
docker start llb1
```

---

## Troubleshooting Tips

### Common Issues:

1. **Cilium pods not starting**:
   - Check k3s installation: `--flannel-backend=none` required
   - Verify Cilium CLI installation: `cilium version`
   - Check Cilium status: `cilium status`
   - Review Cilium logs: `kubectl logs -n kube-system -l k8s-app=cilium`

2. **LoxiLB containers not reachable**:
   - Verify veth pairs: `ip link show | grep esys`
   - Check IP addresses: `ip addr show esysllb1`
   - Test connectivity: `ping 12.12.12.1`
   - Review Docker container status: `docker ps | grep llb`

3. **keepalived VIP not failing over**:
   - Check keepalived state: `docker exec llb1 cat /var/run/keepalived.state`
   - Review keepalived logs: `docker logs llb1 | grep keepalived`
   - Verify VRRP authentication matches on both LoxiLBs
   - Check interface configuration: `docker exec llb1 ip addr show eth1`

4. **BGP sessions not established**:
   - Verify BGP configuration: `docker exec llb1 cat /etc/gobgp/gobgp.conf`
   - Check BGP neighbor status: `docker exec llb1 gobgp neighbor`
   - Review BGP logs: `docker logs llb1 | grep bgp`
   - Verify network connectivity to BGP peers

5. **Service not getting external IP**:
   - Check kube-loxilb logs: `kubectl logs -n kube-system deployment/kube-loxilb`
   - Verify CIDR pool configuration in kube-loxilb.yml
   - Check loadBalancerClass: must be `loxilb.io/loxilb`
   - Verify LoxiLB API endpoints are reachable from k3s

6. **Traffic not reaching services**:
   - Verify service endpoints: `kubectl get endpoints <service-name>`
   - Check LoxiLB load balancer rules: `docker exec llb1 loxicmd get lb`
   - Test pod connectivity: `kubectl exec <test-pod> -- curl <pod-ip>`
   - Verify routing: `docker exec r1 ip route show`
   - Check NAT entries: `docker exec llb1 loxicmd get conntrack`

7. **Cilium networking issues**:
   - Verify Cilium is running: `cilium status`
   - Check pod connectivity: `kubectl exec <pod> -- ping <other-pod-ip>`
   - Review Cilium agent logs: `kubectl logs -n kube-system -l k8s-app=cilium`
   - Test service connectivity: `kubectl run test --rm -it --image=busybox -- wget -O- http://<service-ip>`

8. **UDP service not responding**:
   - Verify liveness probe: Check annotations `loxilb.io/liveness: "yes"`
   - Check endpoint health: `docker exec llb1 loxicmd get ep`
   - Test UDP connectivity: `nc -u 123.123.123.1 55003`
   - Review LoxiLB UDP NAT: `docker exec llb1 loxicmd get conntrack | grep UDP`

### Debug Commands:

```bash
# Check all Docker containers
docker ps -a

# Check LoxiLB primary logs
docker logs llb1 | tail -100

# Check LoxiLB secondary logs
docker logs llb2 | tail -100

# Check kube-loxilb logs
kubectl logs -n kube-system deployment/kube-loxilb

# Verify Cilium installation
cilium status
kubectl get pods -n kube-system | grep cilium

# Test Cilium connectivity
cilium connectivity test

# Check BGP status on llb1
docker exec llb1 gobgp neighbor
docker exec llb1 gobgp global rib

# Check BGP status on llb2
docker exec llb2 gobgp neighbor
docker exec llb2 gobgp global rib

# Check router BGP status
docker exec r1 ip route show
docker exec r1 gobgp neighbor

# Verify keepalived state
docker exec llb1 ip addr show | grep 11.11.11.11
docker exec llb2 ip addr show | grep 11.11.11.11

# Check service configuration
kubectl get svc -o yaml nginx-lb1
kubectl get svc -o yaml udp-lb1

# Verify endpoints
kubectl get endpoints nginx-lb1 -o yaml
kubectl get endpoints udp-lb1 -o yaml

# Check LoxiLB load balancer state
docker exec llb1 loxicmd get lb -o wide
docker exec llb2 loxicmd get lb -o wide

# Check NAT entries
docker exec llb1 loxicmd get conntrack
docker exec llb2 loxicmd get conntrack

# Verify network interfaces
docker exec llb1 ip link show
docker exec llb1 ip addr show

# Test service connectivity from user
docker exec user curl -v http://123.123.123.1:55002
docker exec user nc -zv -u 123.123.123.1 55003

# Check veth pair connectivity
ping -c 3 12.12.12.1
ping -c 3 14.14.14.1

# Verify routing table on k3s host
ip route show
bird -c /etc/bird/bird.conf -p

# Test failover scenario
docker stop llb1
sleep 5
docker exec llb2 ip addr show | grep 11.11.11.11
docker exec user curl http://123.123.123.1:55002
docker start llb1
```

### Performance Optimization:

```bash
# Enable connection tracking optimization on LoxiLB
# Via Docker environment variables when spawning:
--env CT_MAX=100000  # Increase connection tracking table size
--env CT_GC_INTERVAL=60  # Garbage collection interval in seconds

# Tune eBPF map sizes (if needed)
--env EBPF_MAP_SIZE=65536

# Enable metrics for monitoring
docker exec llb1 loxicmd get metrics
docker exec llb2 loxicmd get metrics
```

---

## Summary

This comprehensive guide demonstrates external LoxiLB deployment with Cilium CNI integration in a k3s environment. Key learnings include:

- **External LoxiLB Architecture**: Load balancers deployed as Docker containers outside the cluster
- **High Availability**: Dual LoxiLB with VRRP/keepalived for sub-second VIP failover
- **BGP-Based Routing**: Multi-tier BGP architecture with iBGP and eBGP for service route advertisement
- **Cilium CNI Integration**: Seamless integration with Cilium overlay networking for pod communication
- **Multi-Protocol Support**: Simultaneous TCP and UDP services with health monitoring
- **Default NAT Mode**: Standard NAT for external load balancing (fullnat also available)
- **Service Lifecycle Management**: Complete integration with Kubernetes service discovery via kube-loxilb
- **Network Segmentation**: VLAN-based isolation and traffic separation
- **Dual API Management**: kube-loxilb configures both LoxiLBs for redundancy and synchronization

This setup provides a production-ready, cloud-native load balancing solution with high availability, suitable for Kubernetes environments requiring external load balancers with Cilium networking.
