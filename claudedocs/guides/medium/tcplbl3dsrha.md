# TCP Load Balancing with L3 DSR and High Availability (BGP)

ref: https://github.com/loxilb-io/loxilb/tree/main/cicd/tcplbl3dsrha

## Network Topology Overview

The test environment creates a comprehensive L3 Direct Server Return (DSR) setup with High Availability using two LoxiLB instances (llb1 and llb2) in an active-active BGP configuration. This scenario demonstrates enterprise-grade load balancing with IP-in-IP tunneling for DSR, BGP route advertisement for VIP redundancy, and multi-path connectivity between load balancers and endpoints.

![Network Topology](tcplbl3dsrha.mmd)

### Nodes and Their Functions:

- **user**: Client node for testing load-balanced services (1.1.1.1)
- **r1**: Primary BGP router with Quagga, learns VIP routes from LoxiLB instances (1.1.1.254 + 11.11.11.254)
- **llb1**: Primary LoxiLB instance with GoBGP (11.11.11.1), handles L3 DSR load balancing
- **llb2**: Secondary LoxiLB instance with GoBGP (11.11.11.2), provides HA redundancy
- **ep1, ep2, ep3**: Backend endpoint servers running TCP services (31.31.31.1, 32.32.32.1, 33.33.33.1)
- **r2**: Backend router providing connectivity to endpoint servers (2.2.2.2 + 3.3.3.254)

### IP Address Configuration:

#### Client Network (1.1.1.0/24):
- **user**: 1.1.1.1 (test client)
- **r1**: 1.1.1.254 (gateway for client)

#### BGP Peering Network (11.11.11.0/24):
- **r1**: 11.11.11.254 (BGP router, AS 65001)
- **llb1**: 11.11.11.1 (LoxiLB instance 1, AS 64512)
- **llb2**: 11.11.11.2 (LoxiLB instance 2, AS 64512)

#### LoxiLB to Endpoint Networks:
- **VLAN 31 (31.31.31.0/24)**: llb1/llb2 to ep1
  - llb1: 31.31.31.253
  - llb2: 31.31.31.254
  - ep1: 31.31.31.1
- **VLAN 32 (32.32.32.0/24)**: llb1/llb2 to ep2
  - llb1: 32.32.32.253
  - llb2: 32.32.32.254
  - ep2: 32.32.32.1
- **VLAN 33 (33.33.33.0/24)**: llb1/llb2 to ep3
  - llb1: 33.33.33.253
  - llb2: 33.33.33.254
  - ep3: 33.33.33.1

#### Router Interconnect Network (2.2.2.0/24):
- **r1**: 2.2.2.1
- **r2**: 2.2.2.2

#### Backend Network (3.3.3.0/24):
- **r2**: 3.3.3.254 (gateway for endpoints)
- **ep1**: 3.3.3.1
- **ep2**: 3.3.3.2
- **ep3**: 3.3.3.3

#### IP-in-IP Tunnel Networks:

**llb1 Tunnels:**
- **ipip11** (llb1 ↔ ep1): 45.45.1.0/24
  - llb1: 45.45.1.254 (tunnel: 31.31.31.253 → 31.31.31.1)
  - ep1: 45.45.1.1
- **ipip12** (llb1 ↔ ep2): 46.46.1.0/24
  - llb1: 46.46.1.254 (tunnel: 32.32.32.253 → 32.32.32.1)
  - ep2: 46.46.1.1
- **ipip13** (llb1 ↔ ep3): 47.47.1.0/24
  - llb1: 47.47.1.254 (tunnel: 33.33.33.253 → 33.33.33.1)
  - ep3: 47.47.1.1

**llb2 Tunnels:**
- **ipip21** (llb2 ↔ ep1): 45.45.2.0/24
  - llb2: 45.45.2.254 (tunnel: 31.31.31.254 → 31.31.31.1)
  - ep1: 45.45.2.2
- **ipip22** (llb2 ↔ ep2): 46.46.2.0/24
  - llb2: 46.46.2.254 (tunnel: 32.32.32.254 → 32.32.32.1)
  - ep2: 46.46.2.1
- **ipip23** (llb2 ↔ ep3): 47.47.2.0/24
  - llb2: 47.47.2.254 (tunnel: 33.33.33.254 → 33.33.33.1)
  - ep3: 47.47.2.1

#### Service VIP Configuration:
- **VIP**: 20.20.20.1/32 (advertised via BGP by both llb1 and llb2)
- **Service Port**: 8080:8080 (TCP)
- **LB Mode**: DSR (Direct Server Return)
- **Selection Algorithm**: Hash-based endpoint selection

### BGP Configuration:

#### Router (r1 - Quagga):
```conf
router bgp 65001
bgp router-id 11.11.11.254
neighbor 11.11.11.1 remote-as 64512  # Peer with llb1
neighbor 11.11.11.2 remote-as 64512  # Peer with llb2
redistribute kernel
redistribute connected
```

#### LoxiLB 1 (llb1 - GoBGP):
```yaml
global:
  config:
    as: 64512
    router-id: 11.11.11.1
  apply-policy:
    export-policy-list:
      - set-next-hop-self-ext
neighbors:
  - config:
      neighbor-address: 11.11.11.254
      peer-as: 65001
```

#### LoxiLB 2 (llb2 - GoBGP):
```yaml
global:
  config:
    as: 64512
    router-id: 11.11.11.2
  apply-policy:
    export-policy-list:
      - set-next-hop-self-ext
neighbors:
  - config:
      neighbor-address: 11.11.11.254
      peer-as: 65001
```

### High Availability Configuration:

1. **Active-Active BGP Mode**:
   - Both llb1 and llb2 advertise the VIP (20.20.20.1) via BGP
   - Router r1 receives routes from both LoxiLB instances
   - Equal-cost multi-path (ECMP) routing for redundancy
   - Automatic failover if one LoxiLB instance fails

2. **Load Balancer Rules**:
   - Both llb1 and llb2 configured with identical LB rules
   - Endpoints: 56.56.56.1:1, 57.57.57.1:1, 58.58.58.1:1
   - Mode: DSR with BGP advertisement
   - Selection: Hash-based for session persistence

3. **Endpoint Loopback Configuration**:
   - Each endpoint has VIP (20.20.20.1) on loopback interface
   - Service VIPs: 56.56.56.1, 57.57.57.1, 58.58.58.1 on respective endpoints
   - Enables Direct Server Return (responses bypass load balancer)

### L3 DSR Architecture:

**Traffic Flow - Request Path:**
1. Client (user) sends request to VIP 20.20.20.1:8080
2. Router r1 forwards to llb1 or llb2 based on BGP routing
3. LoxiLB selects endpoint using hash algorithm
4. LoxiLB encapsulates packet in IP-in-IP tunnel
5. Packet arrives at endpoint via tunnel

**Traffic Flow - Response Path (DSR):**
1. Endpoint receives packet, sees VIP (20.20.20.1) as destination
2. Endpoint responds directly from VIP on loopback
3. Response goes directly to client via r2 and r1
4. LoxiLB is bypassed for return traffic (DSR benefit)

**IP-in-IP Tunneling:**
- Outer IP: LoxiLB IP → Endpoint physical IP
- Inner IP: Original client packet (Client IP → VIP)
- Endpoint decapsulates and processes original packet
- Enables DSR while maintaining proper routing

---
## Test Scenarios

The test suite validates L3 DSR functionality with High Availability using BGP-based load balancing:

### Test Case 1: L3 DSR with HA and BGP VIP Advertisement

- **Objective**: Verify L3 Direct Server Return functionality with High Availability through BGP route advertisement
- **Setup**: Two LoxiLB instances advertising VIP via BGP with IP-in-IP tunnels to endpoints
- **Validation**: Confirms session persistence and consistent endpoint selection across multiple requests

### Detailed Procedure:

1. **Environment Preparation**:
   - Deploy network topology with client (user), routers (r1, r2), LoxiLB instances (llb1, llb2), and endpoints (ep1, ep2, ep3)
   - Configure VLANs for LoxiLB-to-endpoint connectivity (VLAN 31, 32, 33)
   - Set up IP-in-IP tunnels between each LoxiLB and endpoint pair
   - Configure BGP peering between r1 and both LoxiLB instances

2. **BGP Configuration and Peering**:
   - Configure r1 with Quagga BGP (AS 65001) peering to llb1 and llb2
   - Configure llb1 with GoBGP (AS 64512, router-id 11.11.11.1) peering to r1
   - Configure llb2 with GoBGP (AS 64512, router-id 11.11.11.2) peering to r1
   - Verify BGP session establishment: `docker exec -i r1 vtysh -c "show ip bgp summary"`

3. **Endpoint Service Deployment**:
   - Start TCP echo services on endpoints:
     - ep1: `socat tcp-l:8080,reuseaddr,fork system:"echo 'server1'"`
     - ep2: `socat tcp-l:8080,reuseaddr,fork system:"echo 'server2'"`
     - ep3: `socat tcp-l:8080,reuseaddr,fork system:"echo 'server3'"`
   - Configure loopback addresses on endpoints:
     - ep1: 56.56.56.1/32, 20.20.20.1/32
     - ep2: 57.57.57.1/32, 20.20.20.1/32
     - ep3: 58.58.58.1/32, 20.20.20.1/32

4. **Load Balancer Rule Configuration**:
   - Create identical LB rules on both llb1 and llb2:
     ```bash
     loxicmd create lb 20.20.20.1 --select=hash --tcp=8080:8080 \
       --endpoints=56.56.56.1:1,57.57.57.1:1,58.58.58.1:1 \
       --mode=dsr --bgp
     ```
   - Save configuration: `loxicmd save --lb`

5. **BGP VIP Advertisement Verification**:
   - Wait for VIP advertisement via BGP
   - Verify VIP route in r1: `ip route | grep 20.20.20.1`
   - Expected: Route learned via BGP from llb1 or llb2
   - Check BGP route details: `vtysh -c "show ip bgp 20.20.20.1"`

6. **IP-in-IP Tunnel Validation**:
   - Verify tunnel interfaces on llb1:
     ```bash
     ip link show | grep ipip
     ip addr show ipip11  # Check 45.45.1.254/24
     ip addr show ipip12  # Check 46.46.1.254/24
     ip addr show ipip13  # Check 47.47.1.254/24
     ```
   - Verify tunnel interfaces on ep1:
     ```bash
     ip link show | grep ipip
     ip addr show ipip11  # Check 45.45.1.1/24
     ip addr show ipip12  # Check 45.45.2.2/24
     ```

7. **Session Persistence Testing**:
   - Perform 12 consecutive TCP connections from the same source port (15402):
     ```bash
     for i in {1..4}; do
       for j in {0..2}; do
         socat -T2 - TCP:20.20.20.1:8080,sp=15402,reuseaddr
       done
     done
     ```
   - Verify all responses come from the same endpoint (server1, server2, or server3)
   - Hash-based selection should maintain consistent endpoint for same source port

8. **Load Balancer State Verification**:
   - Check LB configuration on llb1:
     ```bash
     loxicmd get lb
     loxicmd get conntrack
     ```
   - Verify endpoint health status and connection tracking
   - Check BGP advertisement status: `gobgp global rib`

### Result:

```
SCENARIO-tcplbl3dsrha [OK]
```

### Key Technical Points:

- This test validates L3 DSR with Active-Active HA using BGP
- It confirms IP-in-IP tunneling for DSR packet delivery to endpoints
- The test verifies session persistence through hash-based endpoint selection
- BGP route advertisement provides automatic failover between LoxiLB instances
- Direct Server Return reduces load balancer load by bypassing return traffic
- Multiple VLAN connectivity ensures redundant paths to each endpoint

---
### Test Case 2: BGP Failover and Route Reconvergence

- **Objective**: Verify High Availability failover when one LoxiLB instance fails
- **Setup**: Active-Active BGP configuration with both LoxiLB instances advertising VIP
- **Validation**: Confirms automatic failover and service continuity during LoxiLB failure

### Detailed Procedure:

1. **Initial State Verification**:
   - Verify both llb1 and llb2 are advertising VIP via BGP
   - Check BGP routing table on r1:
     ```bash
     docker exec -i r1 vtysh -c "show ip bgp 20.20.20.1"
     ```
   - Expected: Multiple paths to VIP from both 11.11.11.1 and 11.11.11.2

2. **Baseline Traffic Testing**:
   - Establish baseline connectivity:
     ```bash
     socat -T2 - TCP:20.20.20.1:8080,sp=15402,reuseaddr
     ```
   - Record which endpoint is selected (server1, server2, or server3)
   - Verify consistent responses across multiple requests

3. **Primary LoxiLB Failure Simulation**:
   - Stop llb1 container:
     ```bash
     docker stop llb1
     ```
   - Monitor BGP reconvergence on r1:
     ```bash
     watch -n 1 'docker exec -i r1 vtysh -c "show ip bgp summary"'
     ```
   - Expected: BGP session to 11.11.11.1 goes down

4. **Failover Traffic Validation**:
   - Continue sending traffic during failover:
     ```bash
     for i in {1..10}; do
       socat -T2 - TCP:20.20.20.1:8080,sp=15402,reuseaddr
       echo "Request $i completed"
       sleep 1
     done
     ```
   - Measure failover time (time to first successful response after failure)
   - Verify traffic now goes through llb2

5. **Route Convergence Verification**:
   - Check routing table shows single path via llb2:
     ```bash
     docker exec -i r1 ip route get 20.20.20.1
     docker exec -i r1 vtysh -c "show ip bgp 20.20.20.1"
     ```
   - Expected: VIP route via 11.11.11.2 (llb2) only

6. **Service Continuity Testing**:
   - Verify endpoint selection remains consistent:
     ```bash
     for i in {1..5}; do
       socat -T2 - TCP:20.20.20.1:8080,sp=15402,reuseaddr
     done
     ```
   - Hash-based selection should still route to same endpoint via llb2

7. **Recovery Testing**:
   - Restart llb1:
     ```bash
     docker start llb1
     sleep 10  # Wait for BGP session establishment
     ```
   - Verify BGP session restoration:
     ```bash
     docker exec -i r1 vtysh -c "show ip bgp summary"
     ```
   - Check both paths available again:
     ```bash
     docker exec -i r1 vtysh -c "show ip bgp 20.20.20.1"
     ```

8. **Post-Recovery Traffic Distribution**:
   - Send traffic and observe routing:
     ```bash
     for i in {1..10}; do
       socat -T2 - TCP:20.20.20.1:8080,sp=15403,reuseaddr
       echo "Post-recovery request $i"
     done
     ```
   - ECMP may distribute new sessions across both LoxiLB instances

### Expected Results:

- **Failover Time**: < 5 seconds for BGP reconvergence
- **Service Continuity**: No connection failures during failover
- **Route Convergence**: Clean transition to backup LoxiLB instance
- **Session Persistence**: Same source port continues to same endpoint
- **Recovery**: Both BGP paths restored after llb1 restart

### Key Technical Points:

- BGP provides sub-5-second failover for load balancer redundancy
- ECMP allows both LoxiLB instances to share load when healthy
- Hash-based selection ensures session affinity even during failover
- Active-Active configuration eliminates idle standby resources
- IP-in-IP tunnels from both LoxiLB instances to all endpoints enable seamless failover

---
### Test Case 3: IP-in-IP Tunnel Validation and DSR Traffic Analysis

- **Objective**: Verify IP-in-IP tunneling mechanism and Direct Server Return behavior
- **Setup**: LoxiLB with IP-in-IP tunnels to endpoints configured with loopback VIPs
- **Validation**: Confirms tunnel encapsulation and DSR packet flow

### Detailed Procedure:

1. **Tunnel Interface Verification**:
   - Check tunnel interfaces on llb1:
     ```bash
     docker exec -i llb1 ip -d link show type ipip
     docker exec -i llb1 ip addr show ipip11
     docker exec -i llb1 ip addr show ipip12
     docker exec -i llb1 ip addr show ipip13
     ```
   - Expected: Three IPIP interfaces with addresses 45.45.1.254, 46.46.1.254, 47.47.1.254

2. **Endpoint Tunnel Configuration Check**:
   - Verify ep1 tunnel interfaces:
     ```bash
     docker exec -i ep1 ip -d link show type ipip
     docker exec -i ep1 ip addr show ipip11  # 45.45.1.1/24 (llb1)
     docker exec -i ep1 ip addr show ipip12  # 45.45.2.2/24 (llb2)
     ```
   - Verify loopback addresses:
     ```bash
     docker exec -i ep1 ip addr show lo
     ```
   - Expected: 56.56.56.1/32 and 20.20.20.1/32 on loopback

3. **Tunnel Connectivity Testing**:
   - Ping endpoint from llb1 via tunnel:
     ```bash
     docker exec -i llb1 ping -c 3 45.45.1.1
     docker exec -i llb1 ping -c 3 46.46.1.1
     docker exec -i llb1 ping -c 3 47.47.1.1
     ```
   - Expected: Successful ICMP echo responses via tunnels

4. **Packet Capture Setup**:
   - Capture encapsulated traffic on llb1 outgoing interface:
     ```bash
     docker exec -i llb1 tcpdump -i eth_llb1_ep1 -n proto 4 -v
     ```
   - Capture decapsulated traffic on ep1 tunnel interface:
     ```bash
     docker exec -i ep1 tcpdump -i ipip11 -n tcp port 8080 -v
     ```
   - Capture return traffic on ep1 physical interface:
     ```bash
     docker exec -i ep1 tcpdump -i eth_ep1_r2 -n src 20.20.20.1 -v
     ```

5. **Client Request Initiation**:
   - From user node, send TCP request:
     ```bash
     docker exec -i user socat -T2 - TCP:20.20.20.1:8080,sp=15402,reuseaddr
     ```

6. **Encapsulated Packet Analysis** (llb1 → ep1):
   - Expected packet structure:
     ```
     Outer IP Header:
       Src: 31.31.31.253 (llb1 interface)
       Dst: 31.31.31.1 (ep1 interface)
       Protocol: 4 (IPIP)

     Inner IP Header:
       Src: 1.1.1.1 (client)
       Dst: 20.20.20.1 (VIP)
       Protocol: 6 (TCP)

     TCP Header:
       Src Port: 15402
       Dst Port: 8080
     ```

7. **Decapsulated Packet Analysis** (ep1 tunnel interface):
   - Expected to see original packet after tunnel decapsulation:
     ```
     IP Header:
       Src: 1.1.1.1 (client)
       Dst: 20.20.20.1 (VIP on loopback)
     TCP Header:
       Src Port: 15402
       Dst Port: 8080
     ```

8. **DSR Return Traffic Analysis** (ep1 → client):
   - Expected to see response bypassing LoxiLB:
     ```
     IP Header:
       Src: 20.20.20.1 (VIP on ep1 loopback)
       Dst: 1.1.1.1 (client)
     TCP Header:
       Src Port: 8080
       Dst Port: 15402

     Routing path: ep1 → r2 → r1 → user (bypasses LoxiLB)
     ```

9. **Route Verification on Endpoints**:
   - Check routing table on ep1:
     ```bash
     docker exec -i ep1 ip route
     ```
   - Expected: Default route via r2 (3.3.3.254) for return traffic
   - Verify ep1 can route directly to client network:
     ```bash
     docker exec -i ep1 ip route get 1.1.1.1
     ```

10. **Connection Tracking Validation**:
    - Check conntrack entries on llb1:
      ```bash
      docker exec -i llb1 loxicmd get conntrack
      ```
    - Expected: Entry for 1.1.1.1:15402 → 20.20.20.1:8080
    - Verify endpoint selection recorded
    - Check connection state (ESTABLISHED)

### Expected Results:

- **Tunnel Encapsulation**: IP-in-IP packets visible on LoxiLB egress interfaces
- **Proper Decapsulation**: Endpoints receive original client packets
- **DSR Behavior**: Return traffic bypasses LoxiLB completely
- **Loopback Routing**: Endpoints respond from VIP on loopback interface
- **Path Efficiency**: Return path is optimal (ep → r2 → r1 → client)

### Key Technical Points:

- IP-in-IP tunneling preserves original client IP for logging/security
- DSR significantly reduces LoxiLB load by handling only request traffic
- Loopback VIP configuration enables endpoints to own the service IP
- Multiple tunnels from both LoxiLB instances enable redundancy
- Direct routing of return traffic improves performance and scales better
- Connection tracking on LoxiLB manages request path only

---
## Special Features

### 1. L3 Direct Server Return (DSR)

**Implementation Details:**
- Load balancer forwards requests via IP-in-IP tunneling
- Endpoints respond directly to clients bypassing load balancer
- Reduces load balancer bottleneck for bandwidth-intensive applications
- Preserves original client IP address for logging and security

**Configuration Requirements:**
- VIP configured on loopback interface of all endpoints
- Service VIP addresses (56.56.56.1, 57.57.57.1, 58.58.58.1) on loopback
- Shared VIP (20.20.20.1) on loopback for DSR responses
- IP-in-IP tunnel from each LoxiLB to each endpoint

**Benefits:**
- Asymmetric routing: Request via LB, response direct to client
- Eliminates return traffic load on load balancer
- Scales to very high bandwidth applications
- Supports multiple LoxiLB instances without response path conflicts

### 2. Active-Active High Availability with BGP

**BGP Configuration:**
- Both LoxiLB instances advertise same VIP (20.20.20.1)
- BGP AS 64512 for LoxiLB instances, AS 65001 for router
- Equal-cost multi-path (ECMP) routing at router level
- Automatic failover through BGP route withdrawal

**Failover Behavior:**
- Sub-5-second convergence time on LoxiLB failure
- Active-Active: Both instances handle traffic simultaneously
- No manual intervention required for failover
- Stateless LB allows independent operation of instances

**Load Distribution:**
- ECMP distributes new sessions across healthy LoxiLB instances
- Hash-based endpoint selection maintains session affinity
- Both LoxiLB instances can serve requests concurrently
- Router-level load distribution based on flow hashing

### 3. IP-in-IP Tunneling Architecture

**Tunnel Topology:**
- 6 tunnels total: 3 from llb1, 3 from llb2
- Each LoxiLB has tunnel to each endpoint
- Dedicated tunnel addressing: 45.45.x.0/24, 46.46.x.0/24, 47.47.x.0/24
- Allows both LoxiLB instances to reach any endpoint

**Packet Flow:**
1. Client packet arrives at LoxiLB (via BGP routing)
2. LoxiLB selects endpoint based on hash algorithm
3. Original packet encapsulated in IP-in-IP tunnel
4. Endpoint decapsulates and processes request
5. Response sent directly from VIP on loopback

**Tunnel Configuration:**
```bash
# LoxiLB side (llb1 to ep1 example)
ip link add name ipip11 type ipip local 31.31.31.253 remote 31.31.31.1
ip addr add 45.45.1.254/24 dev ipip11

# Endpoint side (ep1 from llb1)
ip link add name ipip11 type ipip local 31.31.31.1 remote 31.31.31.253
ip addr add 45.45.1.1/24 dev ipip11
```

### 4. Multi-VLAN Connectivity

**VLAN Segmentation:**
- VLAN 31: LoxiLB instances to ep1 (31.31.31.0/24)
- VLAN 32: LoxiLB instances to ep2 (32.32.32.0/24)
- VLAN 33: LoxiLB instances to ep3 (33.33.33.0/24)
- VLAN 3: Endpoints to r2 for return traffic (3.3.3.0/24)

**Redundancy Benefits:**
- Independent network paths to each endpoint
- VLAN-level isolation for troubleshooting
- Both LoxiLB instances on each VLAN for redundancy
- Separate failure domains per endpoint

### 5. Hash-based Session Persistence

**Algorithm:**
- Hash computed on client IP and source port
- Same hash always selects same endpoint
- Maintains session affinity for stateful applications
- Works across both LoxiLB instances (deterministic hashing)

**Validation:**
```bash
# Same source port (15402) always goes to same endpoint
for i in {1..12}; do
  socat -T2 - TCP:20.20.20.1:8080,sp=15402,reuseaddr
done
# Expected: All responses from same server (server1, server2, or server3)
```

**Benefits:**
- Session persistence without state synchronization
- Predictable endpoint selection for troubleshooting
- Scales well with large number of concurrent sessions
- Compatible with Active-Active HA architecture

---
## Configuration Customization

### Adding Additional LoxiLB Instances

To scale horizontally with more load balancer instances:

1. **Spawn New LoxiLB Instance**:
```bash
spawn_docker_host --dock-type loxilb --dock-name llb3 \
  --with-bgp yes --bgp-config $(pwd)/llb3_gobgp_config
```

2. **Configure BGP Peering** (llb3_gobgp_config/gobgp_loxilb.yaml):
```yaml
global:
  config:
    as: 64512
    router-id: 11.11.11.3
neighbors:
  - config:
      neighbor-address: 11.11.11.254
      peer-as: 65001
```

3. **Update Router BGP Configuration** (quagga_config1/bgpd.conf):
```conf
router bgp 65001
bgp router-id 11.11.11.254
neighbor 11.11.11.1 remote-as 64512
neighbor 11.11.11.2 remote-as 64512
neighbor 11.11.11.3 remote-as 64512  # New peer
```

4. **Configure VLAN Connectivity**:
```bash
create_docker_host_vlan --host1 r1 --host2 llb3 --id 11 --ptype untagged
create_docker_host_vlan --host1 llb3 --host2 r1 --id 11 --ptype untagged
config_docker_host --host1 llb3 --host2 r1 --ptype vlan --id 11 --addr 11.11.11.3/24

# Add VLANs to endpoints
create_docker_host_vlan --host1 llb3 --host2 ep1 --id 31 --ptype untagged
config_docker_host --host1 llb3 --host2 ep1 --ptype vlan --id 31 --addr 31.31.31.252/24
# Repeat for ep2 and ep3
```

5. **Create IP-in-IP Tunnels**:
```bash
$hexec llb3 ip link add name ipip31 type ipip local 31.31.31.252 remote 31.31.31.1
$hexec llb3 ip link set dev ipip31 up
$hexec llb3 ip addr add 45.45.3.254/24 dev ipip31
# Repeat for ep2 and ep3 tunnels

# Endpoint side (ep1)
$hexec ep1 ip link add name ipip13 type ipip local 31.31.31.1 remote 31.31.31.252
$hexec ep1 ip link set dev ipip13 up
$hexec ep1 ip addr add 45.45.3.1/24 dev ipip13
```

6. **Create Load Balancer Rules**:
```bash
create_lb_rule llb3 20.20.20.1 --select=hash --tcp=8080:8080 \
  --endpoints=56.56.56.1:1,57.57.57.1:1,58.58.58.1:1 --mode=dsr --bgp
```

**Result**: Three LoxiLB instances all advertising VIP via BGP, ECMP distributes across all three

### Adding Additional Backend Endpoints

To scale backend capacity:

1. **Spawn New Endpoint**:
```bash
spawn_docker_host --dock-type host --dock-name ep4
```

2. **Configure VLAN Connectivity to LoxiLB Instances**:
```bash
# VLAN 34 for ep4
create_docker_host_vlan --host1 llb1 --host2 ep4 --id 34 --ptype untagged
create_docker_host_vlan --host1 llb2 --host2 ep4 --id 34 --ptype untagged
config_docker_host --host1 llb1 --host2 ep4 --ptype vlan --id 34 --addr 34.34.34.253/24
config_docker_host --host1 llb2 --host2 ep4 --ptype vlan --id 34 --addr 34.34.34.254/24

create_docker_host_vlan --host1 ep4 --host2 llb1 --id 34 --ptype untagged
config_docker_host --host1 ep4 --host2 llb1 --ptype vlan --id 34 --addr 34.34.34.1/24
```

3. **Configure Backend Network Connectivity**:
```bash
create_docker_host_vlan --host1 ep4 --host2 r2 --id 3 --ptype untagged
create_docker_host_vlan --host1 r2 --host2 ep4 --id 3 --ptype untagged
config_docker_host --host1 ep4 --host2 r2 --ptype vlan --id 3 --addr 3.3.3.4/24 --gw 3.3.3.254
```

4. **Create IP-in-IP Tunnels**:
```bash
# llb1 to ep4
$hexec llb1 ip link add name ipip14 type ipip local 34.34.34.253 remote 34.34.34.1
$hexec llb1 ip link set dev ipip14 up
$hexec llb1 ip addr add 48.48.1.254/24 dev ipip14
$hexec llb1 ip route add 59.59.59.0/24 via 48.48.1.1

# llb2 to ep4
$hexec llb2 ip link add name ipip24 type ipip local 34.34.34.254 remote 34.34.34.1
$hexec llb2 ip link set dev ipip24 up
$hexec llb2 ip addr add 48.48.2.254/24 dev ipip24
$hexec llb2 ip route add 59.59.59.0/24 via 48.48.2.1

# ep4 side
$hexec ep4 ip link add name ipip41 type ipip local 34.34.34.1 remote 34.34.34.253
$hexec ep4 ip link set dev ipip41 up
$hexec ep4 ip addr add 48.48.1.1/24 dev ipip41

$hexec ep4 ip link add name ipip42 type ipip local 34.34.34.1 remote 34.34.34.254
$hexec ep4 ip link set dev ipip42 up
$hexec ep4 ip addr add 48.48.2.1/24 dev ipip42
```

5. **Configure Service VIP on Loopback**:
```bash
$hexec ep4 ip addr add 59.59.59.1/32 dev lo  # Service VIP
$hexec ep4 ip addr add 20.20.20.1/32 dev lo  # Shared VIP for DSR
```

6. **Start Service on ep4**:
```bash
$hexec ep4 socat -v -T0.05 tcp-l:8080,reuseaddr,fork system:"echo 'server4'; cat" &
```

7. **Update Load Balancer Rules**:
```bash
# Delete existing rule
$dexec llb1 loxicmd delete lb 20.20.20.1 --tcp=8080:8080

# Create with new endpoint
create_lb_rule llb1 20.20.20.1 --select=hash --tcp=8080:8080 \
  --endpoints=56.56.56.1:1,57.57.57.1:1,58.58.58.1:1,59.59.59.1:1 \
  --mode=dsr --bgp

# Repeat for llb2
```

### Modifying Selection Algorithm

**Switch to Round-Robin**:
```bash
create_lb_rule llb1 20.20.20.1 --select=rr --tcp=8080:8080 \
  --endpoints=56.56.56.1:1,57.57.57.1:1,58.58.58.1:1 --mode=dsr --bgp
```

**Switch to Least Connections**:
```bash
create_lb_rule llb1 20.20.20.1 --select=lc --tcp=8080:8080 \
  --endpoints=56.56.56.1:1,57.57.57.1:1,58.58.58.1:1 --mode=dsr --bgp
```

**Weighted Distribution** (prefer ep1):
```bash
create_lb_rule llb1 20.20.20.1 --select=rr --tcp=8080:8080 \
  --endpoints=56.56.56.1:5,57.57.57.1:1,58.58.58.1:1 --mode=dsr --bgp
```

### Changing to Fullnat Mode

To disable DSR and use Fullnat mode (LoxiLB handles both request and response):

1. **Remove Loopback VIPs from Endpoints**:
```bash
$hexec ep1 ip addr del 20.20.20.1/32 dev lo
$hexec ep2 ip addr del 20.20.20.1/32 dev lo
$hexec ep3 ip addr del 20.20.20.1/32 dev lo
```

2. **Update LB Rules to Fullnat Mode**:
```bash
create_lb_rule llb1 20.20.20.1 --select=hash --tcp=8080:8080 \
  --endpoints=56.56.56.1:1,57.57.57.1:1,58.58.58.1:1 --mode=fullnat --bgp
create_lb_rule llb2 20.20.20.1 --select=hash --tcp=8080:8080 \
  --endpoints=56.56.56.1:1,57.57.57.1:1,58.58.58.1:1 --mode=fullnat --bgp
```

**Behavioral Changes**:
- Return traffic now goes through LoxiLB instances
- Client IP is NATed to LoxiLB IP
- Endpoint sees LoxiLB IP as source, not client IP
- Symmetric routing: Request and response via LoxiLB
- Higher load on LoxiLB, but simpler endpoint configuration

---
## Troubleshooting

### BGP Peering Issues

**Symptom**: VIP not advertised to router r1

**Diagnosis**:
```bash
# Check BGP session status on r1
docker exec -i r1 vtysh -c "show ip bgp summary"

# Check BGP neighbors on llb1
docker exec -i llb1 gobgp neighbor

# Check BGP global RIB on llb1
docker exec -i llb1 gobgp global rib

# Verify network connectivity
docker exec -i r1 ping 11.11.11.1
docker exec -i r1 ping 11.11.11.2
```

**Common Causes**:
1. **BGP session not established**:
   - Verify IP connectivity on VLAN 11 network
   - Check AS numbers match configuration
   - Verify router-id configuration

2. **Route not advertised**:
   - Confirm LB rule created with `--bgp` flag
   - Check GoBGP policy configuration
   - Verify VIP is in LoxiLB routing table

**Resolution**:
```bash
# Restart BGP on LoxiLB
docker exec -i llb1 pkill gobgpd
docker restart llb1

# Reset BGP session on r1
docker exec -i r1 vtysh -c "clear ip bgp *"

# Recreate LB rule with BGP flag
$dexec llb1 loxicmd delete lb 20.20.20.1 --tcp=8080:8080
create_lb_rule llb1 20.20.20.1 --select=hash --tcp=8080:8080 \
  --endpoints=56.56.56.1:1,57.57.57.1:1,58.58.58.1:1 --mode=dsr --bgp
```

### IP-in-IP Tunnel Problems

**Symptom**: Traffic not reaching endpoints

**Diagnosis**:
```bash
# Check tunnel interfaces exist
docker exec -i llb1 ip link show type ipip

# Verify tunnel addresses
docker exec -i llb1 ip addr show ipip11

# Test tunnel connectivity
docker exec -i llb1 ping 45.45.1.1

# Check routing via tunnel
docker exec -i llb1 ip route get 56.56.56.1

# Capture tunnel traffic
docker exec -i llb1 tcpdump -i eth_llb1_ep1 -n proto 4
```

**Common Causes**:
1. **Tunnel interface down**:
   ```bash
   docker exec -i llb1 ip link set dev ipip11 up
   ```

2. **Missing routes via tunnel**:
   ```bash
   docker exec -i llb1 ip route add 56.56.56.0/24 via 45.45.1.1
   ```

3. **VLAN connectivity broken**:
   ```bash
   # Verify VLAN interface
   docker exec -i llb1 ip -d link show | grep vlan
   docker exec -i llb1 ip addr show | grep 31.31.31
   ```

**Resolution**:
```bash
# Recreate tunnel on llb1
docker exec -i llb1 ip link del ipip11
docker exec -i llb1 ip link add name ipip11 type ipip \
  local 31.31.31.253 remote 31.31.31.1
docker exec -i llb1 ip link set dev ipip11 up
docker exec -i llb1 ip addr add 45.45.1.254/24 dev ipip11
docker exec -i llb1 ip route add 56.56.56.0/24 via 45.45.1.1
```

### DSR Return Traffic Issues

**Symptom**: Client receives no response, or responses time out

**Diagnosis**:
```bash
# Verify VIP on endpoint loopback
docker exec -i ep1 ip addr show lo | grep 20.20.20.1

# Check endpoint routing table
docker exec -i ep1 ip route

# Verify endpoint can reach client network
docker exec -i ep1 ip route get 1.1.1.1

# Capture return traffic on endpoint
docker exec -i ep1 tcpdump -i eth_ep1_r2 -n src 20.20.20.1
```

**Common Causes**:
1. **Missing VIP on loopback**:
   ```bash
   docker exec -i ep1 ip addr add 20.20.20.1/32 dev lo
   ```

2. **No route to client network**:
   ```bash
   # Verify gateway configured
   docker exec -i ep1 ip route | grep default
   # Expected: default via 3.3.3.254 (r2)
   ```

3. **RP filter dropping return packets**:
   ```bash
   docker exec -i ep1 sysctl -w net.ipv4.conf.all.rp_filter=0
   docker exec -i ep1 sysctl -w net.ipv4.conf.default.rp_filter=0
   ```

**Resolution**:
```bash
# Complete endpoint DSR configuration
docker exec -i ep1 ip addr add 20.20.20.1/32 dev lo
docker exec -i ep1 ip addr add 56.56.56.1/32 dev lo
docker exec -i ep1 sysctl -w net.ipv4.conf.all.rp_filter=0
docker exec -i ep1 ip route add default via 3.3.3.254

# Test connectivity
docker exec -i ep1 ping -I 20.20.20.1 1.1.1.1
```

### Session Persistence Not Working

**Symptom**: Same source port/IP goes to different endpoints

**Diagnosis**:
```bash
# Check LB selection algorithm
docker exec -i llb1 loxicmd get lb | grep select

# Test with fixed source port
for i in {1..10}; do
  docker exec -i user socat -T2 - TCP:20.20.20.1:8080,sp=15402,reuseaddr
done

# Check conntrack entries
docker exec -i llb1 loxicmd get conntrack | grep 20.20.20.1
```

**Common Causes**:
1. **Selection algorithm is round-robin or least-connection**:
   ```bash
   # Change to hash-based
   create_lb_rule llb1 20.20.20.1 --select=hash --tcp=8080:8080 \
     --endpoints=56.56.56.1:1,57.57.57.1:1,58.58.58.1:1 --mode=dsr --bgp
   ```

2. **Different LoxiLB instances using different hash algorithms**:
   - Ensure both llb1 and llb2 have identical configuration
   - Hash must be deterministic across both instances

3. **Connection timeout causing new selection**:
   ```bash
   # Check conntrack timeout
   docker exec -i llb1 loxicmd get conntrack
   ```

### High Availability Failover Slow

**Symptom**: Failover takes >10 seconds

**Diagnosis**:
```bash
# Check BGP timers on r1
docker exec -i r1 vtysh -c "show ip bgp neighbors 11.11.11.1"

# Monitor BGP convergence
docker exec -i r1 vtysh -c "show ip bgp summary"

# Check if both LoxiLB instances advertising VIP
docker exec -i r1 vtysh -c "show ip bgp 20.20.20.1"
```

**Common Causes**:
1. **Default BGP hold timer too long (180s)**:
   - Reduce BGP timers for faster failure detection

2. **Only one LoxiLB advertising VIP**:
   - Both should advertise for proper HA

**Resolution**:

**Update Quagga BGP timers** (quagga_config1/bgpd.conf):
```conf
router bgp 65001
bgp router-id 11.11.11.254
neighbor 11.11.11.1 remote-as 64512
neighbor 11.11.11.1 timers 3 9        # keepalive 3s, hold 9s
neighbor 11.11.11.2 remote-as 64512
neighbor 11.11.11.2 timers 3 9
```

**Update GoBGP timers** (llb1_gobgp_config/gobgp_loxilb.yaml):
```yaml
neighbors:
  - config:
      neighbor-address: 11.11.11.254
      peer-as: 65001
    timers:
      config:
        keepalive-interval: 3
        hold-time: 9
```

**Result**: Failover detection reduced to <10 seconds

### Load Distribution Uneven

**Symptom**: One endpoint receives more traffic than others

**Diagnosis**:
```bash
# Check endpoint weights
docker exec -i llb1 loxicmd get lb

# Monitor traffic per endpoint
docker exec -i ep1 netstat -an | grep 8080 | wc -l
docker exec -i ep2 netstat -an | grep 8080 | wc -l
docker exec -i ep3 netstat -an | grep 8080 | wc -l

# Check conntrack distribution
docker exec -i llb1 loxicmd get conntrack | grep "56.56.56.1"
docker exec -i llb1 loxicmd get conntrack | grep "57.57.57.1"
docker exec -i llb1 loxicmd get conntrack | grep "58.58.58.1"
```

**Common Causes**:
1. **Weighted endpoint configuration**:
   - Higher weight = more traffic

2. **Hash distribution bias**:
   - Small number of clients may hash unevenly
   - More clients = better distribution

3. **Endpoint health check failing**:
   ```bash
   # Check endpoint status
   docker exec -i llb1 loxicmd get lb
   # Look for "inactive" endpoints
   ```

**Resolution**:
```bash
# Equal weights for all endpoints
create_lb_rule llb1 20.20.20.1 --select=hash --tcp=8080:8080 \
  --endpoints=56.56.56.1:1,57.57.57.1:1,58.58.58.1:1 --mode=dsr --bgp

# Or use round-robin for guaranteed even distribution
create_lb_rule llb1 20.20.20.1 --select=rr --tcp=8080:8080 \
  --endpoints=56.56.56.1:1,57.57.57.1:1,58.58.58.1:1 --mode=dsr --bgp
```

---
## APPENDIX

### A. Complete Network Configuration Script

```bash
#!/bin/bash
source ../common.sh

# Spawn hosts
spawn_docker_host --dock-type host --dock-name r1 --with-bgp yes \
  --bgp-config $(pwd)/quagga_config1
spawn_docker_host --dock-type loxilb --dock-name llb1 --with-bgp yes \
  --bgp-config $(pwd)/llb1_gobgp_config
spawn_docker_host --dock-type loxilb --dock-name llb2 --with-bgp yes \
  --bgp-config $(pwd)/llb2_gobgp_config
spawn_docker_host --dock-type host --dock-name ep1
spawn_docker_host --dock-type host --dock-name ep2
spawn_docker_host --dock-type host --dock-name ep3
spawn_docker_host --dock-type host --dock-name r2
spawn_docker_host --dock-type host --dock-name user

# Connect hosts
connect_docker_hosts user r1 8000
connect_docker_hosts r1 llb1
connect_docker_hosts r1 llb2
connect_docker_hosts llb1 ep1
connect_docker_hosts llb1 ep2
connect_docker_hosts llb1 ep3
connect_docker_hosts llb2 ep1
connect_docker_hosts llb2 ep2
connect_docker_hosts llb2 ep3
connect_docker_hosts ep1 r2
connect_docker_hosts ep2 r2
connect_docker_hosts ep3 r2
connect_docker_hosts r1 r2

# Configure client and router networks
config_docker_host --host1 user --host2 r1 --ptype phy --addr 1.1.1.1/24 --gw 1.1.1.254
config_docker_host --host1 r1 --host2 user --ptype phy --addr 1.1.1.254/24
config_docker_host --host1 r1 --host2 r2 --ptype phy --addr 2.2.2.1/24
config_docker_host --host1 r2 --host2 r1 --ptype phy --addr 2.2.2.2/24 --gw 2.2.2.1

# Configure BGP peering network (VLAN 11)
create_docker_host_vlan --host1 r1 --host2 llb1 --id 11 --ptype untagged
create_docker_host_vlan --host1 llb1 --host2 r1 --id 11 --ptype untagged
config_docker_host --host1 r1 --host2 llb1 --ptype vlan --id 11 --addr 11.11.11.254/24
config_docker_host --host1 llb1 --host2 r1 --ptype vlan --id 11 --addr 11.11.11.1/24

create_docker_host_vlan --host1 r1 --host2 llb2 --id 11 --ptype untagged
create_docker_host_vlan --host1 llb2 --host2 r1 --id 11 --ptype untagged
config_docker_host --host1 llb2 --host2 r1 --ptype vlan --id 11 --addr 11.11.11.2/24

# Configure LoxiLB to endpoint VLANs
# VLAN 31 - ep1
create_docker_host_vlan --host1 llb1 --host2 ep1 --id 31 --ptype untagged
create_docker_host_vlan --host1 llb2 --host2 ep1 --id 31 --ptype untagged
config_docker_host --host1 llb1 --host2 ep1 --ptype vlan --id 31 --addr 31.31.31.253/24
config_docker_host --host1 llb2 --host2 ep1 --ptype vlan --id 31 --addr 31.31.31.254/24

# VLAN 32 - ep2
create_docker_host_vlan --host1 llb1 --host2 ep2 --id 32 --ptype untagged
create_docker_host_vlan --host1 llb2 --host2 ep2 --id 32 --ptype untagged
config_docker_host --host1 llb1 --host2 ep2 --ptype vlan --id 32 --addr 32.32.32.253/24
config_docker_host --host1 llb2 --host2 ep2 --ptype vlan --id 32 --addr 32.32.32.254/24

# VLAN 33 - ep3
create_docker_host_vlan --host1 llb1 --host2 ep3 --id 33 --ptype untagged
create_docker_host_vlan --host1 llb2 --host2 ep3 --id 33 --ptype untagged
config_docker_host --host1 llb1 --host2 ep3 --ptype vlan --id 33 --addr 33.33.33.253/24
config_docker_host --host1 llb2 --host2 ep3 --ptype vlan --id 33 --addr 33.33.33.254/24

# Configure endpoint VLAN interfaces
create_docker_host_vlan --host1 ep1 --host2 llb1 --id 31 --ptype untagged
create_docker_host_vlan --host1 ep1 --host2 llb2 --id 31 --ptype untagged
config_docker_host --host1 ep1 --host2 llb1 --ptype vlan --id 31 --addr 31.31.31.1/24

create_docker_host_vlan --host1 ep2 --host2 llb1 --id 32 --ptype untagged
create_docker_host_vlan --host1 ep2 --host2 llb2 --id 32 --ptype untagged
config_docker_host --host1 ep2 --host2 llb1 --ptype vlan --id 32 --addr 32.32.32.1/24

create_docker_host_vlan --host1 ep3 --host2 llb1 --id 33 --ptype untagged
create_docker_host_vlan --host1 ep3 --host2 llb2 --id 33 --ptype untagged
config_docker_host --host1 ep3 --host2 llb1 --ptype vlan --id 33 --addr 33.33.33.1/24

# Configure backend network (VLAN 3)
create_docker_host_vlan --host1 r2 --host2 ep1 --id 3 --ptype untagged
create_docker_host_vlan --host1 r2 --host2 ep2 --id 3 --ptype untagged
create_docker_host_vlan --host1 r2 --host2 ep3 --id 3 --ptype untagged
config_docker_host --host1 r2 --host2 ep1 --ptype vlan --id 3 --addr 3.3.3.254/24

create_docker_host_vlan --host1 ep1 --host2 r2 --id 3 --ptype untagged
config_docker_host --host1 ep1 --host2 r2 --ptype vlan --id 3 --addr 3.3.3.1/24 --gw 3.3.3.254

create_docker_host_vlan --host1 ep2 --host2 r2 --id 3 --ptype untagged
config_docker_host --host1 ep2 --host2 r2 --ptype vlan --id 3 --addr 3.3.3.2/24 --gw 3.3.3.254

create_docker_host_vlan --host1 ep3 --host2 r2 --id 3 --ptype untagged
config_docker_host --host1 ep3 --host2 r2 --ptype vlan --id 3 --addr 3.3.3.3/24 --gw 3.3.3.254

# Configure IP-in-IP tunnels - llb1
$hexec llb1 ip link add name ipip11 type ipip local 31.31.31.253 remote 31.31.31.1
$hexec llb1 ip link set dev ipip11 up
$hexec llb1 ip addr add 45.45.1.254/24 dev ipip11
$hexec llb1 ip route add 56.56.56.0/24 via 45.45.1.1

$hexec llb1 ip link add name ipip12 type ipip local 32.32.32.253 remote 32.32.32.1
$hexec llb1 ip link set dev ipip12 up
$hexec llb1 ip addr add 46.46.1.254/24 dev ipip12
$hexec llb1 ip route add 57.57.57.0/24 via 46.46.1.1

$hexec llb1 ip link add name ipip13 type ipip local 33.33.33.253 remote 33.33.33.1
$hexec llb1 ip link set dev ipip13 up
$hexec llb1 ip addr add 47.47.1.254/24 dev ipip13
$hexec llb1 ip route add 58.58.58.0/24 via 47.47.1.1

# Configure IP-in-IP tunnels - llb2
$hexec llb2 ip link add name ipip21 type ipip local 31.31.31.254 remote 31.31.31.1
$hexec llb2 ip link set dev ipip21 up
$hexec llb2 ip addr add 45.45.2.254/24 dev ipip21
$hexec llb2 ip route add 56.56.56.0/24 via 45.45.2.1

$hexec llb2 ip link add name ipip22 type ipip local 32.32.32.254 remote 32.32.32.1
$hexec llb2 ip link set dev ipip22 up
$hexec llb2 ip addr add 46.46.2.254/24 dev ipip22
$hexec llb2 ip route add 57.57.57.0/24 via 46.46.2.1

$hexec llb2 ip link add name ipip23 type ipip local 33.33.33.254 remote 33.33.33.1
$hexec llb2 ip link set dev ipip23 up
$hexec llb2 ip addr add 47.47.2.254/24 dev ipip23
$hexec llb2 ip route add 58.58.58.0/24 via 47.47.2.1

# Configure endpoint tunnels - ep1
$hexec ep1 ip link add name ipip11 type ipip local 31.31.31.1 remote 31.31.31.253
$hexec ep1 ip link set dev ipip11 up
$hexec ep1 ip addr add 45.45.1.1/24 dev ipip11

$hexec ep1 ip link add name ipip12 type ipip local 31.31.31.1 remote 31.31.31.254
$hexec ep1 ip link set dev ipip12 up
$hexec ep1 ip addr add 45.45.2.2/24 dev ipip12

# Endpoint loopback VIPs
$hexec ep1 ip addr add 56.56.56.1/32 dev lo
$hexec ep1 ip addr add 20.20.20.1/32 dev lo

# Configure endpoint tunnels - ep2
$hexec ep2 ip link add name ipip21 type ipip local 32.32.32.1 remote 32.32.32.253
$hexec ep2 ip link set dev ipip21 up
$hexec ep2 ip addr add 46.46.1.1/24 dev ipip21

$hexec ep2 ip link add name ipip22 type ipip local 32.32.32.1 remote 32.32.32.254
$hexec ep2 ip link set dev ipip22 up
$hexec ep2 ip addr add 46.46.2.1/24 dev ipip22

$hexec ep2 ip addr add 57.57.57.1/32 dev lo
$hexec ep2 ip addr add 20.20.20.1/32 dev lo

# Configure endpoint tunnels - ep3
$hexec ep3 ip link add name ipip31 type ipip local 33.33.33.1 remote 33.33.33.253
$hexec ep3 ip link set dev ipip31 up
$hexec ep3 ip addr add 47.47.1.1/24 dev ipip31

$hexec ep3 ip link add name ipip32 type ipip local 33.33.33.1 remote 33.33.33.254
$hexec ep3 ip link set dev ipip32 up
$hexec ep3 ip addr add 47.47.2.1/24 dev ipip32

$hexec ep3 ip addr add 58.58.58.1/32 dev lo
$hexec ep3 ip addr add 20.20.20.1/32 dev lo

# Wait for BGP convergence
sleep 5

# Create load balancer rules
create_lb_rule llb1 20.20.20.1 --select=hash --tcp=8080:8080 \
  --endpoints=56.56.56.1:1,57.57.57.1:1,58.58.58.1:1 --mode=dsr --bgp
create_lb_rule llb2 20.20.20.1 --select=hash --tcp=8080:8080 \
  --endpoints=56.56.56.1:1,57.57.57.1:1,58.58.58.1:1 --mode=dsr --bgp

# Save configurations
sleep 2
$dexec llb1 loxicmd save --lb
$dexec llb2 loxicmd save --lb
```

### B. BGP Configuration Files

**quagga_config1/bgpd.conf** (Router r1):
```conf
!
password zebra
enable password zebra
log file /var/log/quagga/bgpd.log
router bgp 65001
bgp router-id 11.11.11.254
neighbor 11.11.11.1 remote-as 64512
neighbor 11.11.11.2 remote-as 64512
redistribute kernel
redistribute connected
!
```

**llb1_gobgp_config/gobgp_loxilb.yaml** (LoxiLB 1):
```yaml
global:
  config:
    as: 64512
    router-id: 11.11.11.1
  apply-policy:
    config:
      export-policy-list:
        - set-next-hop-self-ext
neighbors:
  - config:
      neighbor-address: 11.11.11.254
      peer-as: 65001
defined-sets:
  neighbor-sets:
    - neighbor-set-name: ext
      neighbor-info-list:
        - 11.11.11.254
policy-definitions:
  - name: set-next-hop-self-ext
    statements:
      - conditions:
          match-neighbor-set:
            neighbor-set: ext
        actions:
          bgp-actions:
            set-next-hop: 11.11.11.1
```

**llb2_gobgp_config/gobgp_loxilb.yaml** (LoxiLB 2):
```yaml
global:
  config:
    as: 64512
    router-id: 11.11.11.2
  apply-policy:
    config:
      export-policy-list:
        - set-next-hop-self-ext
neighbors:
  - config:
      neighbor-address: 11.11.11.254
      peer-as: 65001
defined-sets:
  neighbor-sets:
    - neighbor-set-name: ext
      neighbor-info-list:
        - 11.11.11.254
policy-definitions:
  - name: set-next-hop-self-ext
    statements:
      - conditions:
          match-neighbor-set:
            neighbor-set: ext
        actions:
          bgp-actions:
            set-next-hop: 11.11.11.2
```

### C. Validation Test Script

```bash
#!/bin/bash
source ../common.sh
echo SCENARIO-tcplbl3dsrha

# Start services on endpoints
$hexec ep1 socat -v -T0.05 tcp-l:8080,reuseaddr,fork system:"echo 'server1'; cat" >/dev/null 2>&1 &
$hexec ep2 socat -v -T0.05 tcp-l:8080,reuseaddr,fork system:"echo 'server2'; cat" >/dev/null 2>&1 &
$hexec ep3 socat -v -T0.05 tcp-l:8080,reuseaddr,fork system:"echo 'server3'; cat" >/dev/null 2>&1 &

# Wait for VIP to be advertised via BGP
function wait_vip_ready {
  i=1
  for ((;;)) do
    res=$($hexec r1 ip route | grep 20.20.20.1)
    if [[ x$res != x"" ]]; then
      echo "VIP advertised"
      break
    fi

    i=$(( $i + 1 ))
    if [[ $i -ge 40 ]]; then
      echo "VIP not found in r1. Giving up"
      exit 1
    fi
    echo "VIP not found in r1. Waiting..."
    sleep 10
  done
}

wait_vip_ready
sleep 5

# Test session persistence
code=0
exp=""
for i in {1..4}
do
  for j in {0..2}
  do
    res=$($hexec user socat -T2 - TCP:20.20.20.1:8080,sp=15402,reuseaddr)
    echo $res
    if [[ $exp == "" ]]
    then
      exp=$res  # Record first response
    fi
    if [[ $exp != $res ]]
    then
      code=1  # Session persistence failed
    fi
  done
done

if [[ $code == 0 ]]
then
  echo SCENARIO-tcplbl3dsrha [OK]
else
  echo SCENARIO-tcplbl3dsrha [FAILED]
fi

sudo pkill -9 socat 2>&1 > /dev/null
exit $code
```

### D. Common Debugging Commands

**BGP Status**:
```bash
# Check BGP summary on r1
docker exec -i r1 vtysh -c "show ip bgp summary"

# Check specific VIP route
docker exec -i r1 vtysh -c "show ip bgp 20.20.20.1"

# Check BGP neighbors on LoxiLB
docker exec -i llb1 gobgp neighbor
docker exec -i llb1 gobgp global rib
```

**Load Balancer Status**:
```bash
# View all LB rules
docker exec -i llb1 loxicmd get lb

# View connection tracking
docker exec -i llb1 loxicmd get conntrack

# Check endpoint health
docker exec -i llb1 loxicmd get ep
```

**Network Connectivity**:
```bash
# Test client to VIP
docker exec -i user ping -c 3 20.20.20.1
docker exec -i user curl -s --connect-timeout 5 http://20.20.20.1:8080

# Test tunnel connectivity
docker exec -i llb1 ping -c 3 45.45.1.1
docker exec -i llb1 ping -c 3 56.56.56.1

# Check routing
docker exec -i r1 ip route get 20.20.20.1
docker exec -i ep1 ip route get 1.1.1.1
```

**Traffic Capture**:
```bash
# Capture BGP traffic
docker exec -i r1 tcpdump -i eth_r1_llb1 -n port 179

# Capture encapsulated IPIP traffic
docker exec -i llb1 tcpdump -i eth_llb1_ep1 -n proto 4

# Capture service traffic on endpoint
docker exec -i ep1 tcpdump -i ipip11 -n tcp port 8080

# Capture DSR return traffic
docker exec -i ep1 tcpdump -i eth_ep1_r2 -n src 20.20.20.1
```

**Interface Status**:
```bash
# Check VLAN interfaces
docker exec -i llb1 ip -d link show | grep vlan
docker exec -i llb1 ip addr show | grep "31.31.31\|32.32.32\|33.33.33"

# Check tunnel interfaces
docker exec -i llb1 ip link show type ipip
docker exec -i ep1 ip link show type ipip

# Check loopback addresses
docker exec -i ep1 ip addr show lo | grep "20.20.20.1\|56.56.56.1"
```
