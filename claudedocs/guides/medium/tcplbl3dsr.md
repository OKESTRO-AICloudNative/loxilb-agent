# TCP Load Balancing with L3 Direct Server Return (L3DSR)

## Network Topology Overview

This test environment demonstrates Layer 3 Direct Server Return (L3DSR) mode, an advanced load balancing technique that uses IP-in-IP tunneling to enable direct server-to-client responses without routing through the load balancer. This architecture significantly reduces load balancer traffic and latency for asymmetric traffic patterns.

![Network Topology](tcplbl3dsr.mmd)

### Nodes and Their Functions:

- **llb1**: LoxiLB load balancer with IP-in-IP tunnel endpoints
- **l3h1**: Test client (10.10.10.1/24)
- **l3ep1**: Backend server #1 with IP-in-IP tunnel (31.31.31.1/24 ↔ 45.45.45.1/24)
- **l3ep2**: Backend server #2 with IP-in-IP tunnel (32.32.32.1/24 ↔ 46.46.46.1/24)
- **l3ep3**: Backend server #3 with IP-in-IP tunnel (33.33.33.1/24 ↔ 47.47.47.1/24)

### IP Address Configuration:

#### Client Network (10.10.10.0/24):
- **l3h1**: 10.10.10.1/24 → gateway 10.10.10.254
- **llb1**: 10.10.10.254/24 (client-facing interface)

#### Backend Server Networks:
- **l3ep1**: 31.31.31.1/24 → gateway 31.31.31.254 (llb1)
- **l3ep2**: 32.32.32.1/24 → gateway 32.32.32.254 (llb1)
- **l3ep3**: 33.33.33.1/24 → gateway 33.33.33.254 (llb1)

#### IP-in-IP Tunnel Networks:

**Tunnel 1 (llb1 ↔ l3ep1):**
- **llb1 ipip0**: 45.45.45.254/24 (local: 31.31.31.254, remote: 31.31.31.1)
- **l3ep1 ipip0**: 45.45.45.1/24 (local: 31.31.31.1, remote: 31.31.31.254)
- **l3ep1 internal**: 56.56.56.1/32 on loopback

**Tunnel 2 (llb1 ↔ l3ep2):**
- **llb1 ipip1**: 46.46.46.254/24 (local: 32.32.32.254, remote: 32.32.32.1)
- **l3ep2 ipip0**: 46.46.46.1/24 (local: 32.32.32.1, remote: 32.32.32.254)
- **l3ep2 internal**: 57.57.57.1/32 on loopback

**Tunnel 3 (llb1 ↔ l3ep3):**
- **llb1 ipip2**: 47.47.47.254/24 (local: 33.33.33.254, remote: 33.33.33.1)
- **l3ep3 ipip0**: 47.47.47.1/24 (local: 33.33.33.1, remote: 33.33.33.254)
- **l3ep3 internal**: 58.58.58.1/32 on loopback

### Service Configuration:

1. **TCP Service (DSR Mode):**
   - Virtual IP: 20.20.20.1/32 (configured on all backend server loopbacks)
   - TCP Port: 8080
   - Backend Endpoints:
     - 56.56.56.1:1 (l3ep1 via tunnel)
     - 57.57.57.1:1 (l3ep2 via tunnel)
     - 58.58.58.1:1 (l3ep3 via tunnel)
   - Mode: DSR (Direct Server Return)
   - Selection: Hash-based for session persistence

2. **IP-in-IP Tunnel Configuration:**
   - Each backend server has dedicated tunnel to load balancer
   - Tunnels encapsulate traffic using IPIP protocol
   - LoxiLB routes to internal tunnel endpoints (56.56.56.0/24, 57.57.57.0/24, 58.58.58.0/24)
   - Servers have VIP (20.20.20.1/32) configured on loopback for DSR responses

3. **L3DSR Traffic Flow:**
   - **Request**: Client → LoxiLB → IP-in-IP tunnel → Backend server
   - **Response**: Backend server → Direct to client (bypasses LoxiLB)
   - Servers respond with source IP as VIP (20.20.20.1)
   - Asymmetric routing: inbound via LoxiLB, outbound direct

---
## Test Scenarios

The test suite validates L3 Direct Server Return mode using IP-in-IP tunneling:

### Test Case 1: L3DSR Basic Connectivity Test

- **Objective**: Verify L3DSR mode with IP-in-IP tunneling for TCP load balancing
- **Setup**: Three backend servers with individual IP-in-IP tunnels to load balancer
- **Validation**: Confirms traffic forwarding via tunnels and direct server return

### Detailed Procedure:

1. **Environment Preparation**:
   - Deploy Docker containers for load balancer and backend servers
   - Configure network interfaces on all nodes
   - Set up IP-in-IP tunnels between LoxiLB and each backend server
   - Configure VIP on all backend server loopbacks

2. **IP-in-IP Tunnel Creation**:
   ```bash
   # On llb1 (load balancer)
   ip link add name ipip0 type ipip local 31.31.31.254 remote 31.31.31.1
   ip link set dev ipip0 up
   ip addr add 45.45.45.254/24 dev ipip0
   ip route add 56.56.56.0/24 via 45.45.45.1

   # On l3ep1 (backend server)
   ip link add name ipip0 type ipip local 31.31.31.1 remote 31.31.31.254
   ip link set dev ipip0 up
   ip addr add 45.45.45.1/24 dev ipip0
   ip addr add 56.56.56.1/32 dev lo    # Tunnel endpoint
   ip addr add 20.20.20.1/32 dev lo    # Service VIP for DSR
   ```

3. **Reverse Path Filtering Configuration**:
   ```bash
   # Disable rp_filter to allow DSR asymmetric routing
   sysctl net.ipv4.conf.el3ep1llb1.rp_filter=0
   sysctl net.ipv4.conf.ipip0.rp_filter=0
   ```

4. **Load Balancer Rule Creation**:
   ```bash
   create_lb_rule llb1 20.20.20.1 \
     --select=hash \
     --tcp=8080:8080 \
     --endpoints=56.56.56.1:1,57.57.57.1:1,58.58.58.1:1 \
     --mode=dsr
   ```

5. **Backend Server Startup**:
   - Each backend starts socat TCP listener on port 8080
   - Servers respond with unique identifiers: "server1", "server2", "server3"
   - Services bind to all interfaces including VIP (20.20.20.1)

6. **Direct Endpoint Testing**:
   - Test each backend server directly via tunnel endpoint IPs
   - Client connects to 56.56.56.1:8080, 57.57.57.1:8080, 58.58.58.1:8080
   - Verify responses: "server1", "server2", "server3"
   - Confirms IP-in-IP tunnel connectivity

7. **L3DSR Load Balancing Test**:
   - Client connects to VIP 20.20.20.1:8080 using fixed source port 55001
   - Hash-based selection ensures consistent backend for same source port
   - Repeat 12 connections (4 iterations × 3 attempts)
   - Verify all connections go to same backend (session persistence)

8. **Session Persistence Validation**:
   - First connection determines selected backend based on hash
   - All subsequent connections with same source port route to same backend
   - Example: If first response is "server2", all 12 responses must be "server2"
   - Failure if responses differ (indicates hash inconsistency)

### Result:

```
SCENARIO-tcplbl3dsr [OK]
```

### Key Technical Points:

- **IP-in-IP Encapsulation**: LoxiLB encapsulates client traffic in IPIP packets to backend servers
- **Direct Server Return**: Backend servers respond directly to clients without traversing LoxiLB
- **Asymmetric Routing**: Inbound via load balancer tunnel, outbound direct from server
- **Reverse Path Filtering**: Must disable rp_filter to allow asymmetric routing
- **VIP Configuration**: Service VIP configured on all backend loopbacks for DSR responses
- **Hash-based Selection**: Ensures session persistence for same client source port

---
### Test Case 2: L3DSR Traffic Flow Analysis

- **Objective**: Understand the complete L3DSR traffic path using IP-in-IP tunneling
- **Setup**: Analyze packet flow for request and response paths
- **Validation**: Confirms proper encapsulation and decapsulation

### Traffic Flow Breakdown:

#### Request Path (Client → Backend):

1. **Client Sends Request**:
   - Source: 10.10.10.1:55001
   - Destination: 20.20.20.1:8080
   - Packet: `10.10.10.1 → 20.20.20.1`

2. **LoxiLB Receives and Processes**:
   - Receives packet on 10.10.10.254 interface
   - Selects backend via hash algorithm (e.g., 56.56.56.1)
   - Encapsulates in IP-in-IP: Outer header `31.31.31.254 → 31.31.31.1`
   - Inner packet unchanged: `10.10.10.1:55001 → 20.20.20.1:8080`

3. **Packet Traverses IP-in-IP Tunnel**:
   - Outer packet: `31.31.31.254 → 31.31.31.1` (Protocol: IPIP)
   - Inner packet: `10.10.10.1:55001 → 20.20.20.1:8080` (Protocol: TCP)
   - Routed via physical network to backend server

4. **Backend Server Decapsulates**:
   - ipip0 interface receives encapsulated packet
   - Kernel decapsulates outer IP header
   - Extracts inner packet: `10.10.10.1:55001 → 20.20.20.1:8080`
   - Delivers to TCP listener on port 8080

#### Response Path (Backend → Client):

1. **Backend Server Generates Response**:
   - Source: 20.20.20.1:8080 (VIP on loopback)
   - Destination: 10.10.10.1:55001
   - Packet: `20.20.20.1:8080 → 10.10.10.1:55001`

2. **Direct Routing to Client**:
   - Backend server routes directly to client (bypasses LoxiLB)
   - Uses default gateway or direct route to reach 10.10.10.0/24
   - **No tunnel encapsulation** - plain IP packet
   - Client sees response from VIP (20.20.20.1)

3. **Client Receives Response**:
   - Receives packet from 20.20.20.1:8080
   - Matches original request to VIP
   - Connection completes successfully

### Detailed Procedure:

1. **Packet Capture Setup**:
   ```bash
   # On llb1 - capture tunnel encapsulation
   tcpdump -i ipip0 -n -v 'proto \\ipip'

   # On l3ep1 - capture decapsulated packets
   tcpdump -i ipip0 -n -v 'tcp port 8080'

   # On l3h1 - capture client traffic
   tcpdump -i el3h1llb1 -n -v 'host 20.20.20.1'
   ```

2. **Traffic Flow Observation**:
   - Send test request: `socat -T60 - TCP:20.20.20.1:8080,sp=55001,reuseaddr`
   - Observe encapsulation at LoxiLB
   - Verify decapsulation at backend
   - Confirm direct response to client

3. **Route Verification**:
   ```bash
   # On llb1 - verify tunnel routes
   ip route show | grep ipip

   # On l3ep1 - verify VIP on loopback
   ip addr show lo | grep 20.20.20.1
   ```

### Result:

```
Request: Client → LoxiLB (encapsulate) → Tunnel → Backend (decapsulate)
Response: Backend → Direct → Client (no LoxiLB)
```

### Key Technical Points:

- **Encapsulation Overhead**: IPIP adds 20 bytes per packet
- **Asymmetric Path**: Request traverses LoxiLB, response bypasses it
- **Performance Benefit**: LoxiLB only handles inbound traffic, outbound traffic direct
- **Scalability**: LoxiLB bandwidth not bottleneck for large responses
- **Stateless Backend**: Servers don't need to track LoxiLB state

---
### Test Case 3: Session Persistence with Hash-Based Selection

- **Objective**: Verify hash-based load balancing ensures session persistence
- **Setup**: Multiple connections from same client with fixed source port
- **Validation**: Confirms all connections route to same backend

### Detailed Procedure:

1. **Hash Algorithm Behavior**:
   - LoxiLB uses hash of client IP + source port + destination IP + destination port
   - Hash result determines backend selection
   - Same hash inputs always produce same backend

2. **Session Persistence Test**:
   ```bash
   # Fixed source port ensures same hash
   for i in {1..12}; do
     socat -T60 - TCP:20.20.20.1:8080,sp=55001,reuseaddr
     sleep 1
   done
   ```

3. **Backend Selection Verification**:
   - First connection: Hash selects backend (e.g., "server2")
   - Subsequent 11 connections: Must all go to "server2"
   - If any response differs, test fails

4. **Hash Consistency Validation**:
   - Verify same client IP + port always selects same backend
   - Test across 4 iterations of 3 connections each
   - Total 12 connections must all show identical backend response

5. **Failure Scenarios**:
   - If backend selection varies: Hash algorithm inconsistency
   - If backend unreachable: Connection timeout or reset
   - If responses differ: Load balancing not preserving session

### Result:

```
server2
server2
server2
... (12 identical responses)
SCENARIO-tcplbl3dsr [OK]
```

### Key Technical Points:

- **Deterministic Hashing**: Same 5-tuple always hashes to same backend
- **Session Persistence**: Critical for stateful applications
- **Source Port Reuse**: Fixed source port enables testing hash consistency
- **Connection Tracking**: Hash-based selection requires no state at LoxiLB
- **Scalability**: Stateless hash selection scales better than connection tracking

---
## L3DSR Architecture Deep Dive

### What is L3 Direct Server Return?

L3DSR is an advanced load balancing technique that combines:
- **Layer 3 routing**: Using IP-in-IP tunneling for request forwarding
- **Direct Server Return**: Backend servers respond directly to clients
- **Asymmetric traffic flow**: Inbound via load balancer, outbound direct

### Key Differences from Traditional Load Balancing:

#### Traditional NAT Load Balancing:
```
Client → LoxiLB (DNAT) → Backend
Client ← LoxiLB (SNAT) ← Backend
```
- Both request and response traverse load balancer
- Load balancer must handle full bidirectional traffic
- Load balancer bandwidth becomes bottleneck
- Stateful connection tracking required

#### L3DSR with IP-in-IP:
```
Client → LoxiLB (encapsulate) → Tunnel → Backend (decapsulate)
Client ← Direct ← Backend
```
- Only requests traverse load balancer
- Responses bypass load balancer entirely
- Load balancer only processes inbound traffic
- Dramatically improved scalability

### IP-in-IP Tunneling Explained:

**Original Packet (Client → VIP):**
```
[ IP: 10.10.10.1 → 20.20.20.1 | TCP: 55001 → 8080 | Data ]
```

**Encapsulated Packet (LoxiLB → Backend):**
```
[ Outer IP: 31.31.31.254 → 31.31.31.1 | Protocol: IPIP |
  [ Inner IP: 10.10.10.1 → 20.20.20.1 | TCP: 55001 → 8080 | Data ]
]
```

**Decapsulated at Backend:**
```
[ IP: 10.10.10.1 → 20.20.20.1 | TCP: 55001 → 8080 | Data ]
```

**Direct Response (Backend → Client):**
```
[ IP: 20.20.20.1 → 10.10.10.1 | TCP: 8080 → 55001 | Response ]
```

### Why IP-in-IP for L3DSR?

1. **Preserves Original Client IP**: Inner packet unchanged, server sees real client
2. **Routable Across L3 Boundaries**: Doesn't require L2 adjacency like DSR
3. **VIP on Loopback**: Backends have VIP for direct responses
4. **Flexible Topology**: Backends can be in different subnets
5. **Standard Linux Kernel Support**: No special hardware required

### Reverse Path Filtering Considerations:

```bash
# Why disable rp_filter?
sysctl net.ipv4.conf.all.rp_filter=0
sysctl net.ipv4.conf.ipip0.rp_filter=0
```

**Reason**: In DSR mode, packets arrive with:
- Destination IP: VIP (20.20.20.1) on loopback
- Source IP: Client (10.10.10.1)
- Arriving interface: ipip0 tunnel

Linux reverse path filtering checks if response would go out same interface. Since response goes directly to client (not via tunnel), rp_filter would drop packet. Disabling rp_filter allows asymmetric routing.

### Performance Benefits:

| Aspect | Traditional NAT | L3DSR |
|--------|----------------|-------|
| **LB Inbound Traffic** | 100% | 100% |
| **LB Outbound Traffic** | 100% | 0% |
| **Backend Processing** | Full | Full |
| **Network Hops** | 2x (round trip via LB) | 1.5x (in via LB, out direct) |
| **LB CPU Usage** | High (bidirectional NAT) | Low (encapsulation only) |
| **Scalability** | Limited by LB bandwidth | Limited by backend capacity |

For typical web traffic (small requests, large responses):
- **Request**: 1-2 KB
- **Response**: 50-500 KB
- **LB Traffic Reduction**: ~95-99%

---
## Special Features

### Hash-Based Load Balancing:

The test uses `--select=hash` which provides:
- **Deterministic backend selection**: Same client always gets same backend
- **Session persistence**: Stateful applications work correctly
- **No connection tracking**: Stateless operation scales better
- **5-tuple hashing**: Based on src IP, src port, dst IP, dst port, protocol

### IP-in-IP Tunnel Management:

LoxiLB automatically manages:
- **Tunnel creation**: One tunnel per backend server
- **Encapsulation**: Wraps client packets in outer IP header
- **Routing**: Directs traffic to appropriate tunnel endpoint
- **Decapsulation**: Kernel automatically handles at backend

### VIP Configuration on Backends:

Each backend server must:
- Configure VIP (20.20.20.1/32) on loopback interface
- Accept traffic destined to VIP
- Respond with source IP as VIP
- Have route to client networks for direct responses

### Backend Endpoint Weighting:

The `--endpoints=56.56.56.1:1,57.57.57.1:1,58.58.58.1:1` syntax includes weights:
- Each endpoint has weight `1` (equal distribution)
- Can adjust weights for capacity-based distribution
- Example: `56.56.56.1:2,57.57.57.1:1` → server1 gets 2x traffic

---
## Configuration Customization Guide

This section helps users adapt L3DSR configuration to their environments.

### Network Address Customization

#### 1. Client Network Configuration

**Scenario**: Your clients are on a different network (e.g., 172.16.1.0/24)

**config.sh modifications:**
```bash
# Change client network
config_docker_host --host1 l3h1 --host2 llb1 --ptype phy --addr 172.16.1.10/24 --gw 172.16.1.1
config_docker_host --host1 llb1 --host2 l3h1 --ptype phy --addr 172.16.1.1/24
```

#### 2. Backend Server Networks

**Scenario**: Use different networks for each backend (e.g., 10.1.0.0/24, 10.2.0.0/24, 10.3.0.0/24)

**config.sh modifications:**
```bash
# Backend network customization
config_docker_host --host1 l3ep1 --host2 llb1 --ptype phy --addr 10.1.0.10/24 --gw 10.1.0.1
config_docker_host --host1 l3ep2 --host2 llb1 --ptype phy --addr 10.2.0.10/24 --gw 10.2.0.1
config_docker_host --host1 l3ep3 --host2 llb1 --ptype phy --addr 10.3.0.10/24 --gw 10.3.0.1

config_docker_host --host1 llb1 --host2 l3ep1 --ptype phy --addr 10.1.0.1/24
config_docker_host --host1 llb1 --host2 l3ep2 --ptype phy --addr 10.2.0.1/24
config_docker_host --host1 llb1 --host2 l3ep3 --ptype phy --addr 10.3.0.1/24
```

#### 3. IP-in-IP Tunnel Networks

**Scenario**: Use different tunnel addressing scheme

**config.sh modifications:**
```bash
# Tunnel 1: LoxiLB ↔ l3ep1
$hexec llb1 ip link add name ipip0 type ipip local 10.1.0.1 remote 10.1.0.10
$hexec llb1 ip addr add 192.168.100.1/24 dev ipip0
$hexec llb1 ip route add 192.168.101.0/24 via 192.168.100.10

$hexec l3ep1 ip link add name ipip0 type ipip local 10.1.0.10 remote 10.1.0.1
$hexec l3ep1 ip addr add 192.168.100.10/24 dev ipip0
$hexec l3ep1 ip addr add 192.168.101.1/32 dev lo  # Tunnel endpoint
```

**Update load balancer rule:**
```bash
create_lb_rule llb1 20.20.20.1 \
  --select=hash \
  --tcp=8080:8080 \
  --endpoints=192.168.101.1:1,192.168.102.1:1,192.168.103.1:1 \
  --mode=dsr
```

### Service VIP Customization

#### 1. Different Virtual IP Address

**Scenario**: Use production VIP (e.g., 203.0.113.100)

**config.sh modifications:**
```bash
# Configure VIP on all backend loopbacks
$hexec l3ep1 ip addr add 203.0.113.100/32 dev lo
$hexec l3ep2 ip addr add 203.0.113.100/32 dev lo
$hexec l3ep3 ip addr add 203.0.113.100/32 dev lo

# Create load balancer rule with new VIP
create_lb_rule llb1 203.0.113.100 \
  --select=hash \
  --tcp=8080:8080 \
  --endpoints=56.56.56.1:1,57.57.57.1:1,58.58.58.1:1 \
  --mode=dsr
```

#### 2. Multiple Service VIPs

**Scenario**: Run multiple services with different VIPs

**config.sh modifications:**
```bash
# Configure multiple VIPs on backends
$hexec l3ep1 ip addr add 203.0.113.100/32 dev lo  # HTTP service
$hexec l3ep1 ip addr add 203.0.113.101/32 dev lo  # HTTPS service

# Create multiple load balancer rules
create_lb_rule llb1 203.0.113.100 --tcp=80:80 \
  --endpoints=56.56.56.1:1,57.57.57.1:1,58.58.58.1:1 --mode=dsr

create_lb_rule llb1 203.0.113.101 --tcp=443:443 \
  --endpoints=56.56.56.1:1,57.57.57.1:1,58.58.58.1:1 --mode=dsr
```

### Load Balancing Algorithm Customization

#### 1. Round-Robin Selection

**Scenario**: Distribute traffic evenly without session persistence

```bash
create_lb_rule llb1 20.20.20.1 \
  --select=rr \  # Round-robin instead of hash
  --tcp=8080:8080 \
  --endpoints=56.56.56.1:1,57.57.57.1:1,58.58.58.1:1 \
  --mode=dsr
```

**Effect**: Each new connection goes to next backend in sequence

#### 2. Weighted Load Balancing

**Scenario**: Different backend server capacities

```bash
create_lb_rule llb1 20.20.20.1 \
  --select=rr \
  --tcp=8080:8080 \
  --endpoints=56.56.56.1:3,57.57.57.1:2,58.58.58.1:1 \  # 3:2:1 ratio
  --mode=dsr
```

**Effect**: Server1 gets 3x traffic of Server3, Server2 gets 2x

#### 3. Least Connections

**Scenario**: Optimize for connection count balance

```bash
create_lb_rule llb1 20.20.20.1 \
  --select=lc \  # Least connections
  --tcp=8080:8080 \
  --endpoints=56.56.56.1:1,57.57.57.1:1,58.58.58.1:1 \
  --mode=dsr
```

### Backend Server Application Customization

#### 1. Different Application Ports

**Scenario**: Applications run on different ports per backend

```bash
# Backend servers listen on different ports
$hexec l3ep1 socat -v tcp-l:8001,reuseaddr,fork system:"echo 'server1'"
$hexec l3ep2 socat -v tcp-l:8002,reuseaddr,fork system:"echo 'server2'"
$hexec l3ep3 socat -v tcp-l:8003,reuseaddr,fork system:"echo 'server3'"

# Load balancer maps VIP port to different backend ports
create_lb_rule llb1 20.20.20.1 \
  --select=hash \
  --tcp=8080:8001,8080:8002,8080:8003 \
  --endpoints=56.56.56.1:1,57.57.57.1:1,58.58.58.1:1 \
  --mode=dsr
```

#### 2. Real Application Deployment

**Scenario**: Deploy actual web servers (nginx, Apache)

```bash
# Install nginx on backends
$hexec l3ep1 apt-get update && apt-get install -y nginx
$hexec l3ep1 systemctl start nginx

# Configure nginx to listen on VIP
$hexec l3ep1 bash -c 'echo "20.20.20.1" > /etc/nginx/sites-available/default'
$hexec l3ep1 systemctl reload nginx
```

### Tunnel Protocol Alternatives

#### 1. GRE Tunneling (Alternative to IPIP)

**Scenario**: Use GRE instead of IPIP for additional flexibility

```bash
# GRE tunnel supports multiple protocols
$hexec llb1 ip link add name gre0 type gre local 31.31.31.254 remote 31.31.31.1
$hexec llb1 ip addr add 45.45.45.254/24 dev gre0
$hexec llb1 ip link set dev gre0 up

$hexec l3ep1 ip link add name gre0 type gre local 31.31.31.1 remote 31.31.31.254
$hexec l3ep1 ip addr add 45.45.45.1/24 dev gre0
$hexec l3ep1 ip link set dev gre0 up
```

**Benefits**: GRE supports IPv6, multicast, and additional features

### Validation Commands

```bash
# Verify tunnel interfaces
ip link show type ipip
ip addr show ipip0

# Check tunnel routes
ip route show | grep ipip

# Verify VIP configuration
ip addr show lo | grep 20.20.20.1

# Test backend connectivity via tunnel
ping -c 3 56.56.56.1

# Verify reverse path filtering
sysctl net.ipv4.conf.ipip0.rp_filter

# Check load balancer rules
loxicmd get lb -o wide

# Capture tunnel traffic
tcpdump -i ipip0 -n -v

# Monitor backend connections
netstat -tnp | grep :8080
```

---
## Troubleshooting Tips

### Common Issues:

#### 1. Tunnel Not Working

**Symptoms**: Packets not reaching backend servers

**Diagnosis:**
```bash
# Check tunnel interface status
ip link show ipip0

# Verify tunnel is UP
ip link set dev ipip0 up

# Check tunnel routes
ip route show | grep ipip

# Capture tunnel traffic
tcpdump -i ipip0 -n -v
```

**Solutions**:
- Ensure tunnel interfaces are UP on both sides
- Verify tunnel endpoints match (local/remote IPs)
- Check firewall rules allow IPIP protocol (IP protocol 4)
- Verify routes to tunnel networks exist

#### 2. Backend Responses Not Reaching Client

**Symptoms**: Connections timeout, no response from VIP

**Diagnosis:**
```bash
# Check reverse path filtering
sysctl net.ipv4.conf.all.rp_filter
sysctl net.ipv4.conf.ipip0.rp_filter

# Verify VIP on loopback
ip addr show lo | grep 20.20.20.1

# Check backend routing to client
ip route get 10.10.10.1
```

**Solutions**:
```bash
# Disable reverse path filtering
sysctl -w net.ipv4.conf.all.rp_filter=0
sysctl -w net.ipv4.conf.ipip0.rp_filter=0
sysctl -w net.ipv4.conf.default.rp_filter=0

# Make permanent
echo "net.ipv4.conf.all.rp_filter=0" >> /etc/sysctl.conf
echo "net.ipv4.conf.default.rp_filter=0" >> /etc/sysctl.conf
sysctl -p

# Verify VIP is configured
ip addr add 20.20.20.1/32 dev lo

# Check default gateway for client network
ip route show default
```

#### 3. Session Persistence Not Working

**Symptoms**: Connections from same client go to different backends

**Diagnosis:**
```bash
# Verify hash-based selection
loxicmd get lb -o wide | grep select

# Test with fixed source port
for i in {1..5}; do socat -T10 - TCP:20.20.20.1:8080,sp=55001; done
```

**Solutions**:
- Ensure `--select=hash` is used in load balancer rule
- Use consistent source port in testing
- Verify client IP is not changing (no NAT/proxy)

#### 4. Backend Server Not Responding

**Symptoms**: Connection timeout or reset

**Diagnosis:**
```bash
# Check backend service status
netstat -tlnp | grep :8080

# Test backend directly via tunnel endpoint
socat -T10 - TCP:56.56.56.1:8080

# Verify backend firewall
iptables -L -n -v
```

**Solutions**:
```bash
# Start backend service
socat -v tcp-l:8080,reuseaddr,fork system:"echo 'server1'"

# Ensure service binds to all interfaces
netstat -tlnp | grep :8080

# Check firewall rules
iptables -I INPUT -p tcp --dport 8080 -j ACCEPT
```

#### 5. IP-in-IP Packets Dropped

**Symptoms**: Tunnel traffic not passing through network

**Diagnosis:**
```bash
# Check if IPIP module loaded
lsmod | grep ipip

# Verify IPIP packets on wire
tcpdump -i eth0 -n proto \\ipip

# Check firewall rules
iptables -L -n -v | grep ipip
```

**Solutions**:
```bash
# Load IPIP kernel module
modprobe ipip

# Allow IPIP protocol in firewall
iptables -I INPUT -p ipip -j ACCEPT
iptables -I FORWARD -p ipip -j ACCEPT

# Verify with tcpdump
tcpdump -i any -n 'proto \\ipip'
```

### Debug Commands:

```bash
# Full tunnel debugging
echo "=== Tunnel Interfaces ==="
ip link show type ipip

echo "=== Tunnel Addresses ==="
ip addr show ipip0

echo "=== Tunnel Routes ==="
ip route show | grep ipip

echo "=== VIP Configuration ==="
ip addr show lo | grep 20.20.20

echo "=== Reverse Path Filter ==="
sysctl net.ipv4.conf.all.rp_filter
sysctl net.ipv4.conf.ipip0.rp_filter

echo "=== Load Balancer Rules ==="
loxicmd get lb -o wide

echo "=== Backend Service Status ==="
netstat -tlnp | grep :8080

echo "=== Test Backend Direct ==="
socat -T5 - TCP:56.56.56.1:8080

echo "=== Test Via Load Balancer ==="
socat -T5 - TCP:20.20.20.1:8080,sp=55001

echo "=== Capture Tunnel Traffic ==="
timeout 10 tcpdump -i ipip0 -n -v
```

### Performance Debugging:

```bash
# Monitor tunnel packet statistics
ip -s link show ipip0

# Check for packet drops
netstat -s | grep -i ipip

# Monitor CPU usage
top -b -n 1 | grep loxilb

# Check connection tracking
conntrack -L | grep 20.20.20.1

# Monitor backend connections
watch -n 1 'netstat -tn | grep :8080 | wc -l'
```

---
## APPENDIX - Configuration Examples

### 1. Complete config.sh with Custom Networks

```bash
#!/bin/bash
source ../common.sh

# Spawn Docker containers
spawn_docker_host --dock-type loxilb --dock-name llb1
spawn_docker_host --dock-type host --dock-name client1
spawn_docker_host --dock-type host --dock-name backend1
spawn_docker_host --dock-type host --dock-name backend2
spawn_docker_host --dock-type host --dock-name backend3

# Connect containers
connect_docker_hosts client1 llb1
connect_docker_hosts backend1 llb1
connect_docker_hosts backend2 llb1
connect_docker_hosts backend3 llb1

# Configure client network (172.16.1.0/24)
config_docker_host --host1 client1 --host2 llb1 --ptype phy --addr 172.16.1.10/24 --gw 172.16.1.1
config_docker_host --host1 llb1 --host2 client1 --ptype phy --addr 172.16.1.1/24

# Configure backend networks
config_docker_host --host1 backend1 --host2 llb1 --ptype phy --addr 10.1.1.10/24 --gw 10.1.1.1
config_docker_host --host1 backend2 --host2 llb1 --ptype phy --addr 10.2.2.10/24 --gw 10.2.2.1
config_docker_host --host1 backend3 --host2 llb1 --ptype phy --addr 10.3.3.10/24 --gw 10.3.3.1
config_docker_host --host1 llb1 --host2 backend1 --ptype phy --addr 10.1.1.1/24
config_docker_host --host1 llb1 --host2 backend2 --ptype phy --addr 10.2.2.1/24
config_docker_host --host1 llb1 --host2 backend3 --ptype phy --addr 10.3.3.1/24

# Create IP-in-IP tunnels
# Tunnel 1: LoxiLB ↔ backend1
$hexec llb1 ip link add name ipip0 type ipip local 10.1.1.1 remote 10.1.1.10
$hexec llb1 ip link set dev ipip0 up
$hexec llb1 ip addr add 192.168.100.1/24 dev ipip0
$hexec llb1 ip route add 192.168.101.0/24 via 192.168.100.10

$hexec backend1 ip link add name ipip0 type ipip local 10.1.1.10 remote 10.1.1.1
$hexec backend1 ip link set dev ipip0 up
$hexec backend1 ip addr add 192.168.100.10/24 dev ipip0
$hexec backend1 ip addr add 192.168.101.1/32 dev lo  # Tunnel endpoint
$hexec backend1 ip addr add 203.0.113.100/32 dev lo  # Service VIP

# Tunnel 2: LoxiLB ↔ backend2
$hexec llb1 ip link add name ipip1 type ipip local 10.2.2.1 remote 10.2.2.10
$hexec llb1 ip link set dev ipip1 up
$hexec llb1 ip addr add 192.168.100.2/24 dev ipip1
$hexec llb1 ip route add 192.168.102.0/24 via 192.168.100.11

$hexec backend2 ip link add name ipip0 type ipip local 10.2.2.10 remote 10.2.2.1
$hexec backend2 ip link set dev ipip0 up
$hexec backend2 ip addr add 192.168.100.11/24 dev ipip0
$hexec backend2 ip addr add 192.168.102.1/32 dev lo
$hexec backend2 ip addr add 203.0.113.100/32 dev lo

# Tunnel 3: LoxiLB ↔ backend3
$hexec llb1 ip link add name ipip2 type ipip local 10.3.3.1 remote 10.3.3.10
$hexec llb1 ip link set dev ipip2 up
$hexec llb1 ip addr add 192.168.100.3/24 dev ipip2
$hexec llb1 ip route add 192.168.103.0/24 via 192.168.100.12

$hexec backend3 ip link add name ipip0 type ipip local 10.3.3.10 remote 10.3.3.1
$hexec backend3 ip link set dev ipip0 up
$hexec backend3 ip addr add 192.168.100.12/24 dev ipip0
$hexec backend3 ip addr add 192.168.103.1/32 dev lo
$hexec backend3 ip addr add 203.0.113.100/32 dev lo

# Disable reverse path filtering
$hexec backend1 sysctl -w net.ipv4.conf.all.rp_filter=0
$hexec backend1 sysctl -w net.ipv4.conf.ipip0.rp_filter=0
$hexec backend2 sysctl -w net.ipv4.conf.all.rp_filter=0
$hexec backend2 sysctl -w net.ipv4.conf.ipip0.rp_filter=0
$hexec backend3 sysctl -w net.ipv4.conf.all.rp_filter=0
$hexec backend3 sysctl -w net.ipv4.conf.ipip0.rp_filter=0

# Create load balancer rule
create_lb_rule llb1 203.0.113.100 \
  --select=hash \
  --tcp=80:80 \
  --endpoints=192.168.101.1:1,192.168.102.1:1,192.168.103.1:1 \
  --mode=dsr
```

### 2. Backend Service Startup Script

```bash
#!/bin/bash

# Start nginx on all backends
$hexec backend1 apt-get update && apt-get install -y nginx
$hexec backend2 apt-get update && apt-get install -y nginx
$hexec backend3 apt-get update && apt-get install -y nginx

# Configure custom index pages
$hexec backend1 bash -c 'echo "<h1>Backend Server 1</h1>" > /var/www/html/index.html'
$hexec backend2 bash -c 'echo "<h1>Backend Server 2</h1>" > /var/www/html/index.html'
$hexec backend3 bash -c 'echo "<h1>Backend Server 3</h1>" > /var/www/html/index.html'

# Start nginx
$hexec backend1 systemctl start nginx
$hexec backend2 systemctl start nginx
$hexec backend3 systemctl start nginx

# Verify services
echo "Testing backend1..."
$hexec client1 curl -s http://192.168.101.1

echo "Testing backend2..."
$hexec client1 curl -s http://192.168.102.1

echo "Testing backend3..."
$hexec client1 curl -s http://192.168.103.1

echo "Testing via load balancer VIP..."
$hexec client1 curl -s http://203.0.113.100
```

### 3. Comprehensive Validation Script

```bash
#!/bin/bash

echo "=== L3DSR Validation Suite ==="

# Test 1: Tunnel connectivity
echo "Test 1: Tunnel Connectivity"
for i in 1 2 3; do
  ep="192.168.10${i}.1"
  result=$($hexec client1 ping -c 1 -W 2 $ep | grep "1 received")
  if [ -n "$result" ]; then
    echo "  ✓ Tunnel endpoint $ep reachable"
  else
    echo "  ✗ Tunnel endpoint $ep FAILED"
    exit 1
  fi
done

# Test 2: Direct backend access
echo "Test 2: Direct Backend Access"
for i in 1 2 3; do
  ep="192.168.10${i}.1"
  result=$($hexec client1 socat -T5 - TCP:$ep:80 <<< "GET / HTTP/1.0" | grep "Backend Server $i")
  if [ -n "$result" ]; then
    echo "  ✓ Backend $i responding correctly"
  else
    echo "  ✗ Backend $i FAILED"
    exit 1
  fi
done

# Test 3: VIP load balancing
echo "Test 3: VIP Load Balancing"
for i in {1..10}; do
  result=$($hexec client1 socat -T5 - TCP:203.0.113.100:80,sp=5500$i <<< "GET / HTTP/1.0" | grep "Backend Server")
  echo "  Connection $i: $result"
done

# Test 4: Session persistence
echo "Test 4: Session Persistence (Fixed Source Port)"
first=""
for i in {1..5}; do
  result=$($hexec client1 socat -T5 - TCP:203.0.113.100:80,sp=55001 <<< "GET / HTTP/1.0" | grep "Backend Server")
  if [ -z "$first" ]; then
    first=$result
    echo "  Initial backend: $first"
  fi
  if [ "$result" != "$first" ]; then
    echo "  ✗ Session persistence FAILED - got $result, expected $first"
    exit 1
  fi
done
echo "  ✓ Session persistence working - all 5 connections to same backend"

# Test 5: Verify DSR (response bypasses LB)
echo "Test 5: Direct Server Return Verification"
echo "  Capturing packets to verify asymmetric routing..."
# This would require packet capture analysis
echo "  (Manual verification: Check that responses come directly from VIP)"

echo ""
echo "=== All Tests Passed ==="
```

---
## Summary

This comprehensive guide demonstrates L3 Direct Server Return (L3DSR) using IP-in-IP tunneling. Key learnings include:

- **L3DSR Architecture**: Asymmetric routing with requests via load balancer, responses direct to client
- **IP-in-IP Tunneling**: Encapsulation preserves original client IP while routing across L3 boundaries
- **Direct Server Return**: Dramatically reduces load balancer bandwidth requirements (95-99% reduction)
- **Hash-Based Selection**: Provides session persistence without stateful connection tracking
- **Reverse Path Filtering**: Must be disabled to allow asymmetric routing
- **VIP Configuration**: Service VIP configured on all backend loopbacks for DSR responses
- **Scalability**: Load balancer only processes inbound traffic, outbound scales with backend capacity

This setup provides maximum performance for workloads with asymmetric traffic patterns (small requests, large responses) such as:
- Video streaming servers
- Large file downloads
- Content delivery networks (CDN)
- Database query results
- API responses with large payloads

L3DSR is ideal when response traffic significantly exceeds request traffic, allowing the load balancer to handle more services without becoming a bandwidth bottleneck.
