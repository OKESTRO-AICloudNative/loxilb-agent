# TCP Load Balancing with Direct Server Return (DSR) Mode

ref: https://github.com/loxilb-io/loxilb/tree/main/cicd/tcplbdsr1

## Network Topology Overview

The tcplbdsr1 scenario demonstrates TCP load balancing using Direct Server Return (DSR) mode, where response traffic bypasses the load balancer and flows directly from backend servers to clients. This architecture minimizes latency and reduces load balancer throughput requirements.

![Network Topology](tcplbdsr1.png)

### Nodes and Their Functions:

- **llb1**: LoxiLB load balancer instance (L3 router with DSR support)
- **l3h1**: Test client host (192.168.10.10.1/24)
- **l3ep1**: Backend server 1 (31.31.31.1/24 + 20.20.20.1/32 loopback)
- **l3ep2**: Backend server 2 (32.32.32.1/24 + 20.20.20.1/32 loopback)
- **l3ep3**: Backend server 3 (33.33.33.1/24 + 20.20.20.1/32 loopback)

### IP Address Configuration:

#### Client Network (10.10.10.0/24):
- **l3h1**: 10.10.10.1/24 (client host)
- **llb1**: 10.10.10.254/24 (gateway for client)

#### Backend Networks (Separate L3 segments):
- **Endpoint 1 Network (31.31.31.0/24)**:
  - l3ep1: 31.31.31.1/24
  - llb1: 31.31.31.254/24 (gateway)

- **Endpoint 2 Network (32.32.32.0/24)**:
  - l3ep2: 32.32.32.1/24
  - llb1: 32.32.32.254/24 (gateway)

- **Endpoint 3 Network (33.33.33.0/24)**:
  - l3ep3: 33.33.33.1/24
  - llb1: 33.33.33.254/24 (gateway)

#### Service Virtual IP (Loopback):
- **VIP**: 20.20.20.1/32 configured on loopback interface of all backend servers
- **Service Port**: TCP 2020
- **Access**: Client connects to 20.20.20.1:2020, load balancer forwards to backend endpoints

### DSR Architecture:

```
Request Flow (via Load Balancer):
Client (10.10.10.1)
  → LoxiLB (10.10.10.254)
  → Backend Server (31.31.31.1/32.32.32.1/33.33.33.1)

Response Flow (Direct Server Return):
Backend Server (31.31.31.1/32.32.32.1/33.33.33.1)
  → Client (10.10.10.1)
  [BYPASSES LOAD BALANCER]
```

### Service Configuration:

1. **TCP DSR Service:**
   - Virtual IP: 20.20.20.1/32
   - TCP Port: 2020
   - Load Balancing Mode: DSR (Direct Server Return)
   - Selection Algorithm: Hash-based (session persistence)
   - Endpoints:
     - 31.31.31.1:1 (weight 1)
     - 32.32.32.1:1 (weight 1)
     - 33.33.33.1:1 (weight 1)

2. **DSR-Specific Configuration:**
   - Service VIP (20.20.20.1) configured as loopback on ALL backend servers
   - LoxiLB rewrites MAC address (L2 DSR) to forward packets
   - Backend servers respond directly to client with source IP = VIP
   - Hash-based selection ensures same source port → same backend

---
## Test Scenarios

The test suite validates DSR mode TCP load balancing with session persistence and direct server return behavior.

### Test Case 1: Backend Server Health Check

- **Objective**: Verify all backend servers are operational before load balancing tests
- **Setup**: Three socat TCP servers listening on port 2020
- **Validation**: Direct connection to each backend server's real IP confirms server availability

### Detailed Procedure:

1. **Backend Server Startup**:
   - **l3ep1**: Start socat TCP server on port 2020
     ```bash
     socat -v -T0.05 tcp-l:2020,reuseaddr,fork system:"echo 'server1'; cat"
     ```
   - **l3ep2**: Start socat TCP server on port 2020
     ```bash
     socat -v -T0.05 tcp-l:2020,reuseaddr,fork system:"echo 'server2'; cat"
     ```
   - **l3ep3**: Start socat TCP server on port 2020
     ```bash
     socat -v -T0.05 tcp-l:2020,reuseaddr,fork system:"echo 'server3'; cat"
     ```

2. **Loopback VIP Configuration**:
   - Each backend server configures service VIP on loopback:
     ```bash
     # On l3ep1, l3ep2, l3ep3
     ip addr add 20.20.20.1/32 dev lo
     ```
   - This allows servers to accept packets destined for VIP and respond with source IP = VIP

3. **Health Check Testing**:
   - From l3h1, connect directly to each backend's real IP:
     ```bash
     # Test endpoint 1
     socat -T10 - TCP:31.31.31.1:2020
     # Expected: "server1"

     # Test endpoint 2
     socat -T10 - TCP:32.32.32.1:2020
     # Expected: "server2"

     # Test endpoint 3
     socat -T10 - TCP:33.33.33.1:2020
     # Expected: "server3"
     ```

4. **Validation Logic**:
   - Each server must respond with its unique identifier
   - Timeout after 10 connection attempts indicates server failure
   - All three servers must be UP before proceeding to load balancing tests

### Result:

```
server1 UP
server2 UP
server3 UP
```

### Key Technical Points:

- Direct connectivity test bypasses load balancer for health verification
- Each server has unique response identifier for tracking
- Loopback VIP (20.20.20.1/32) must be configured before DSR can work
- Health check ensures backend readiness for DSR load balancing

---
### Test Case 2: DSR Session Persistence with Hash-Based Selection

- **Objective**: Verify hash-based load balancing maintains session persistence in DSR mode
- **Setup**: Client connects to VIP with fixed source port
- **Validation**: Multiple connections from same source port must reach same backend server

### Detailed Procedure:

1. **LoxiLB Configuration**:
   - Create load balancer rule with DSR mode:
     ```bash
     loxicmd create lb 20.20.20.1 \
       --select=hash \
       --tcp=2020:2020 \
       --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1 \
       --mode=dsr
     ```
   - Hash-based selection calculates hash from client IP:port
   - Same hash → same backend server (session persistence)

2. **DSR Mode Behavior**:
   - **Request Path**:
     1. Client sends packet: src=10.10.10.1:55001, dst=20.20.20.1:2020
     2. LoxiLB receives packet, calculates hash from source IP:port
     3. Hash selects backend (e.g., 31.31.31.1)
     4. LoxiLB rewrites MAC address to backend's MAC
     5. LoxiLB forwards packet with dst IP still = 20.20.20.1
     6. Backend receives packet because VIP is on its loopback

   - **Response Path**:
     1. Backend responds with src=20.20.20.1:2020, dst=10.10.10.1:55001
     2. Response goes DIRECTLY to client (bypasses load balancer)
     3. Client receives response from VIP (doesn't see backend IP)

3. **Session Persistence Testing**:
   - Client makes 3 connections with same source port (55001):
     ```bash
     for i in {0..2}; do
       socat -T10 - TCP:20.20.20.1:2020,sp=55001,reuseaddr
     done
     ```
   - `sp=55001`: Forces same source port for all connections
   - `reuseaddr`: Allows port reuse for repeated connections

4. **Validation Logic**:
   - First connection establishes which server hash selects (e.g., "server2")
   - Second and third connections MUST return same server identifier
   - If different server responds, session persistence FAILED
   - Validates hash algorithm consistency

5. **Expected Behavior**:
   ```
   Connection 1: server2
   Connection 2: server2
   Connection 3: server2
   ```

### Result:

```
SCENARIO-tcplbdsr1 [OK]
```

### Key Technical Points:

- **Hash-Based Selection**: Ensures deterministic backend selection
  - Hash input: Client source IP + source port
  - Same input → same hash → same backend

- **DSR Mode Advantages**:
  - Response traffic bypasses load balancer (reduced latency)
  - Load balancer only handles request traffic (50% traffic reduction)
  - Suitable for high-throughput scenarios

- **DSR Mode Requirements**:
  - Service VIP MUST be configured on backend server loopbacks
  - Backends must have route back to client network
  - MAC address rewriting for L2 DSR forwarding

- **Session Persistence Verification**:
  - Fixed source port ensures consistent hashing
  - Critical for stateful applications (shopping carts, user sessions)
  - Validates load balancer state synchronization

---
### Test Case 3: Cleanup and Resource Management

- **Objective**: Properly terminate backend services and release resources
- **Setup**: Running socat processes on all backend servers
- **Validation**: All processes terminated cleanly

### Detailed Procedure:

1. **Process Termination**:
   - Kill all socat processes on backend servers:
     ```bash
     # On l3ep1
     killall -9 socat

     # On l3ep2
     killall -9 socat

     # On l3ep3
     killall -9 socat
     ```

2. **Resource Cleanup**:
   - Ensures no orphaned TCP listeners remain
   - Prevents port conflicts in subsequent test runs
   - Clean state for next test scenario

### Result:

```
All backend services terminated successfully
```

### Key Technical Points:

- Proper cleanup prevents resource leaks in CI/CD environments
- Ensures test repeatability and isolation
- Critical for automated testing pipelines

---
## Special DSR Mode Features

### Direct Server Return Architecture:

DSR mode provides significant performance benefits for high-throughput scenarios by allowing backend servers to respond directly to clients without traversing the load balancer.

#### Traditional NAT Mode vs DSR Mode:

**NAT Mode (Full-Proxy):**
```
Request:  Client → LB → Backend
Response: Backend → LB → Client

Load Balancer handles 100% of traffic (request + response)
```

**DSR Mode (Direct Server Return):**
```
Request:  Client → LB → Backend
Response: Backend → Client (DIRECT)

Load Balancer handles only 50% of traffic (request only)
```

#### DSR Mode Technical Implementation:

1. **Loopback VIP Configuration**:
   - Service VIP (20.20.20.1) configured on loopback of ALL backends
   - Allows backends to accept packets destined for VIP
   - Enables backends to respond with source IP = VIP

2. **MAC Address Rewriting (L2 DSR)**:
   - LoxiLB receives packet: dst=20.20.20.1 (VIP)
   - LoxiLB rewrites destination MAC to selected backend's MAC
   - LoxiLB forwards packet with dst IP still = VIP
   - Backend accepts packet because VIP is on loopback

3. **Direct Response Path**:
   - Backend constructs response: src=20.20.20.1, dst=client_IP
   - Backend routes response directly to client (not via LB)
   - Client receives response from VIP (transparent)

### Hash-Based Load Balancing:

#### Selection Algorithm:

```
Hash = hash(client_src_ip, client_src_port, protocol)
Backend = endpoints[Hash % num_endpoints]
```

#### Session Persistence Behavior:

- **Same Source Port**: Always selects same backend
  - Example: 10.10.10.1:55001 → always backend 2

- **Different Source Port**: May select different backend
  - Example: 10.10.10.1:55002 → may select backend 1 or 3

- **Persistent Connections**: Long-lived connections stay on same backend
  - Database connections, WebSocket sessions, gRPC streams

#### Hash vs Round-Robin:

| Feature | Hash-Based | Round-Robin |
|---------|-----------|-------------|
| Session Persistence | ✅ Yes | ❌ No |
| Load Distribution | ⚠️ Depends on client diversity | ✅ Even |
| Stateful Applications | ✅ Ideal | ❌ Not suitable |
| Cache Efficiency | ✅ High (same backend) | ❌ Low (random backend) |
| Backend Failure Impact | ⚠️ Affects same clients | ✅ Distributed |

### DSR Mode Limitations:

1. **Same Subnet Requirement** (for L2 DSR):
   - Load balancer and backends must share L2 connectivity
   - MAC address rewriting requires L2 adjacency

2. **Loopback Configuration Overhead**:
   - Each backend must configure service VIP on loopback
   - Manual or automated configuration required

3. **Return Path Routing**:
   - Backends must have valid route back to client networks
   - May require additional routing configuration

4. **Limited Protocol Support**:
   - Works with TCP, UDP
   - Not suitable for protocols requiring stateful inspection

5. **Asymmetric Traffic Flow**:
   - Monitoring/debugging more complex (request and response on different paths)
   - Flow-based logging captures only one direction

### DSR Mode Use Cases:

#### Ideal Scenarios:

1. **High-Throughput Applications**:
   - Video streaming servers
   - Large file downloads
   - Content delivery networks (CDN origin servers)

2. **Response-Heavy Workloads**:
   - Database queries (small request, large result set)
   - API responses with large payloads
   - Report generation services

3. **Performance-Critical Services**:
   - Real-time gaming servers
   - Financial trading platforms
   - Low-latency microservices

#### Not Recommended For:

1. **Small Response Sizes**:
   - Simple API endpoints (JSON responses)
   - Health check endpoints
   - Minimal performance gain, added complexity

2. **Stateful Inspection Requirements**:
   - Application-layer firewalls
   - Deep packet inspection
   - Protocol-aware load balancing

3. **Cross-Datacenter Load Balancing**:
   - L2 adjacency not available
   - Complex routing configurations required

---
## Test Execution Flow

1. **Environment Setup**:
   - Spawn Docker containers (llb1, l3h1, l3ep1, l3ep2, l3ep3)
   - Configure L3 networking between all nodes
   - LoxiLB acts as L3 gateway for all segments

2. **Service VIP Configuration**:
   - Configure 20.20.20.1/32 on loopback of all backend servers
   - Enables DSR mode operation

3. **Backend Service Startup**:
   - Start socat TCP servers on all endpoints (port 2020)
   - Each server returns unique identifier

4. **Load Balancer Configuration**:
   - Create DSR mode load balancer with hash-based selection
   - Service VIP: 20.20.20.1, Port: 2020
   - Endpoints: 31.31.31.1, 32.32.32.1, 33.33.33.1

5. **Health Validation**:
   - Direct connectivity test to each backend server
   - Verify all servers operational

6. **Session Persistence Testing**:
   - Multiple connections with same source port
   - Verify hash-based selection consistency

7. **Cleanup**:
   - Terminate all backend services
   - Release resources

---
## Key Technology Features Demonstrated

1. **Direct Server Return (DSR) Mode**: Response traffic bypasses load balancer for improved performance
2. **Hash-Based Load Balancing**: Deterministic backend selection for session persistence
3. **L2 DSR Implementation**: MAC address rewriting for transparent forwarding
4. **Loopback VIP Configuration**: Service VIP on backend server loopback interfaces
5. **Session Persistence**: Same client source port always reaches same backend
6. **Asymmetric Traffic Flow**: Request via load balancer, response direct to client
7. **High-Performance Load Balancing**: Reduced load balancer throughput requirements

---
## Configuration Files

### Key Configuration Scripts:

- **config.sh**: Environment setup with Docker networking and LoxiLB DSR configuration
- **validation.sh**: Backend health checks and session persistence testing
- **common.sh**: Shared utilities for Docker container management

### DSR Configuration Command:

```bash
loxicmd create lb 20.20.20.1 \
  --select=hash \
  --tcp=2020:2020 \
  --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1 \
  --mode=dsr
```

**Parameters Explained:**

- `20.20.20.1`: Service Virtual IP (VIP)
- `--select=hash`: Hash-based load balancing for session persistence
- `--tcp=2020:2020`: TCP service, external port 2020 → backend port 2020
- `--endpoints`: Backend server IPs with equal weights (1:1:1)
- `--mode=dsr`: Enable Direct Server Return mode

---
## APPENDIX - DSR Configuration Details

### 1. Backend Server Loopback Configuration

Each backend server must configure the service VIP on its loopback interface:

```bash
# On l3ep1, l3ep2, l3ep3
ip addr add 20.20.20.1/32 dev lo

# Verify configuration
ip addr show lo

# Expected output:
1: lo: <LOOPBACK,UP,LOWER_UP> mtu 65536 qdisc noqueue state UNKNOWN
    inet 127.0.0.1/8 scope host lo
    inet 20.20.20.1/32 scope global lo
```

**Why This is Required:**

- Loopback VIP allows backend to accept packets destined for 20.20.20.1
- Backend can respond with source IP = 20.20.20.1 (VIP)
- Critical for DSR mode operation

### 2. Network Topology Configuration

**Client Network (config.sh):**
```bash
# Client host configuration
config_docker_host --host1 l3h1 --host2 llb1 \
  --ptype phy --addr 10.10.10.1/24 --gw 10.10.10.254

# LoxiLB gateway configuration
config_docker_host --host1 llb1 --host2 l3h1 \
  --ptype phy --addr 10.10.10.254/24
```

**Backend Networks (config.sh):**
```bash
# Endpoint 1 network
config_docker_host --host1 l3ep1 --host2 llb1 \
  --ptype phy --addr 31.31.31.1/24 --gw 31.31.31.254
config_docker_host --host1 llb1 --host2 l3ep1 \
  --ptype phy --addr 31.31.31.254/24

# Endpoint 2 network
config_docker_host --host1 l3ep2 --host2 llb1 \
  --ptype phy --addr 32.32.32.1/24 --gw 32.32.32.254
config_docker_host --host1 llb1 --host2 l3ep2 \
  --ptype phy --addr 32.32.32.254/24

# Endpoint 3 network
config_docker_host --host1 l3ep3 --host2 llb1 \
  --ptype phy --addr 33.33.33.1/24 --gw 33.33.33.254
config_docker_host --host1 llb1 --host2 l3ep3 \
  --ptype phy --addr 33.33.33.254/24
```

### 3. Backend Service Configuration

**Socat TCP Server (validation.sh):**
```bash
# Server 1 on l3ep1
socat -v -T0.05 tcp-l:2020,reuseaddr,fork \
  system:"echo 'server1'; cat"

# Server 2 on l3ep2
socat -v -T0.05 tcp-l:2020,reuseaddr,fork \
  system:"echo 'server2'; cat"

# Server 3 on l3ep3
socat -v -T0.05 tcp-l:2020,reuseaddr,fork \
  system:"echo 'server3'; cat"
```

**Parameter Explanation:**

- `-v`: Verbose mode for debugging
- `-T0.05`: Timeout 0.05 seconds for idle connections
- `tcp-l:2020`: Listen on TCP port 2020
- `reuseaddr`: Allow address reuse (TIME_WAIT handling)
- `fork`: Fork new process for each connection
- `system:"echo 'server1'; cat"`: Execute command and respond with identifier

### 4. Client Testing Commands

**Direct Backend Testing (validation.sh):**
```bash
# Test each backend directly
socat -T10 - TCP:31.31.31.1:2020  # Returns "server1"
socat -T10 - TCP:32.32.32.1:2020  # Returns "server2"
socat -T10 - TCP:33.33.33.1:2020  # Returns "server3"
```

**Load Balancer Testing with Session Persistence (validation.sh):**
```bash
# Connect via VIP with fixed source port (55001)
socat -T10 - TCP:20.20.20.1:2020,sp=55001,reuseaddr

# Multiple iterations (validation.sh loop)
for j in {0..2}; do
  res=$(socat -T10 - TCP:20.20.20.1:2020,sp=55001,reuseaddr)
  echo $res  # Should always return same server
done
```

**Parameter Explanation:**

- `-T10`: Connection timeout 10 seconds
- `-`: Read from stdin, write to stdout
- `TCP:20.20.20.1:2020`: Connect to VIP on port 2020
- `sp=55001`: Set source port to 55001 (session persistence testing)
- `reuseaddr`: Allow port reuse for repeated connections

### 5. LoxiLB DSR Configuration Command

**Full Command:**
```bash
loxicmd create lb 20.20.20.1 \
  --select=hash \
  --tcp=2020:2020 \
  --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1 \
  --mode=dsr
```

**Alternative Selection Algorithms:**

```bash
# Round-robin (no session persistence)
loxicmd create lb 20.20.20.1 \
  --select=rr \
  --tcp=2020:2020 \
  --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1 \
  --mode=dsr

# Least connections
loxicmd create lb 20.20.20.1 \
  --select=lc \
  --tcp=2020:2020 \
  --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1 \
  --mode=dsr
```

**Weighted Endpoints:**
```bash
# Unequal load distribution (2:1:1 ratio)
loxicmd create lb 20.20.20.1 \
  --select=hash \
  --tcp=2020:2020 \
  --endpoints=31.31.31.1:2,32.32.32.1:1,33.33.33.1:1 \
  --mode=dsr
```

### 6. DSR Mode Packet Flow Details

**Request Path (Client → Backend):**

```
Step 1 - Client Sends Request:
  Src: 10.10.10.1:55001
  Dst: 20.20.20.1:2020

Step 2 - LoxiLB Receives Request:
  - Calculates hash: hash(10.10.10.1, 55001, TCP)
  - Selects backend: 31.31.31.1 (example)

Step 3 - LoxiLB Forwards (L2 DSR):
  - Rewrites destination MAC to backend's MAC
  - Keeps destination IP as VIP: 20.20.20.1
  - Forwards packet to selected backend

Step 4 - Backend Receives Request:
  - Accepts packet because 20.20.20.1 is on loopback
  - Processes request, generates response
```

**Response Path (Backend → Client - Direct):**

```
Step 1 - Backend Sends Response:
  Src: 20.20.20.1:2020 (VIP, not backend IP)
  Dst: 10.10.10.1:55001 (original client)

Step 2 - Routing:
  - Backend's default gateway routes to client network
  - Response BYPASSES load balancer

Step 3 - Client Receives Response:
  - Sees response from VIP (20.20.20.1)
  - Client unaware of backend server's real IP
  - Transparent load balancing maintained
```

### 7. Validation Script Logic

**Health Check Logic (validation.sh):**
```bash
servArr=( "server1" "server2" "server3" )
ep=( "31.31.31.1" "32.32.32.1" "33.33.33.1" )

for j in {0..2}; do
  res=$(socat -T10 - TCP:${ep[j]}:2020)
  if [[ $res == "${servArr[j]}" ]]; then
    echo "$res UP"
  else
    echo "Waiting for ${servArr[j]}(${ep[j]})"
    # Retry up to 10 times with 1 second delay
  fi
done
```

**Session Persistence Validation (validation.sh):**
```bash
for j in {0..2}; do
  res=$(socat -T10 - TCP:20.20.20.1:2020,sp=55001,reuseaddr)

  # First connection establishes expected backend
  if [[ $exp == "" ]]; then
    exp=$res
  fi

  # Subsequent connections must match first
  if [[ $exp != $res ]]; then
    code=1  # Session persistence FAILED
  fi
done

if [[ $code == 0 ]]; then
  echo "SCENARIO-tcplbdsr1 [OK]"
else
  echo "SCENARIO-tcplbdsr1 [FAILED]"
fi
```

---
## Configuration Customization Guide

This section helps users adapt the DSR configuration to specific network environments and requirements.

### Network Customization

#### 1. Change IP Address Ranges

**Scenario**: Your environment uses different IP ranges.

**Example**: Use 192.168.1.0/24 for client network, 10.0.x.0/24 for backend networks.

**config.sh modifications:**
```bash
# Client network (192.168.1.0/24)
config_docker_host --host1 l3h1 --host2 llb1 \
  --ptype phy --addr 192.168.1.1/24 --gw 192.168.1.254
config_docker_host --host1 llb1 --host2 l3h1 \
  --ptype phy --addr 192.168.1.254/24

# Backend networks (10.0.x.0/24)
config_docker_host --host1 l3ep1 --host2 llb1 \
  --ptype phy --addr 10.0.1.1/24 --gw 10.0.1.254
config_docker_host --host1 llb1 --host2 l3ep1 \
  --ptype phy --addr 10.0.1.254/24

config_docker_host --host1 l3ep2 --host2 llb1 \
  --ptype phy --addr 10.0.2.1/24 --gw 10.0.2.254
config_docker_host --host1 llb1 --host2 l3ep2 \
  --ptype phy --addr 10.0.2.254/24

config_docker_host --host1 l3ep3 --host2 llb1 \
  --ptype phy --addr 10.0.3.1/24 --gw 10.0.3.254
config_docker_host --host1 llb1 --host2 l3ep3 \
  --ptype phy --addr 10.0.3.254/24

# Update endpoint configuration
loxicmd create lb 20.20.20.1 \
  --select=hash --tcp=2020:2020 \
  --endpoints=10.0.1.1:1,10.0.2.1:1,10.0.3.1:1 \
  --mode=dsr
```

#### 2. Change Service VIP

**Scenario**: Use a different VIP that fits your network addressing scheme.

**Example**: Use 172.16.100.1 as service VIP.

**config.sh modifications:**
```bash
# Update loopback VIP on all backends
$hexec l3ep1 ip addr add 172.16.100.1/32 dev lo
$hexec l3ep2 ip addr add 172.16.100.1/32 dev lo
$hexec l3ep3 ip addr add 172.16.100.1/32 dev lo

# Update load balancer configuration
$dexec llb1 loxicmd create lb 172.16.100.1 \
  --select=hash --tcp=2020:2020 \
  --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1 \
  --mode=dsr
```

**validation.sh modifications:**
```bash
# Update client test commands
socat -T10 - TCP:172.16.100.1:2020,sp=55001,reuseaddr
```

### Load Balancing Algorithm Customization

#### 1. Round-Robin Selection

**Scenario**: You want even distribution across backends without session persistence.

**config.sh modification:**
```bash
loxicmd create lb 20.20.20.1 \
  --select=rr \
  --tcp=2020:2020 \
  --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1 \
  --mode=dsr
```

**Expected behavior**: Each new connection goes to next backend in rotation.

#### 2. Weighted Load Distribution

**Scenario**: Backend servers have different capacities.

**Example**: Server 1 has 2x capacity of servers 2 and 3.

**config.sh modification:**
```bash
loxicmd create lb 20.20.20.1 \
  --select=hash \
  --tcp=2020:2020 \
  --endpoints=31.31.31.1:2,32.32.32.1:1,33.33.33.1:1 \
  --mode=dsr
```

**Expected behavior**: Server 1 receives ~50% of connections, servers 2 and 3 each receive ~25%.

#### 3. Least Connections Selection

**Scenario**: You want to send new connections to the backend with fewest active connections.

**config.sh modification:**
```bash
loxicmd create lb 20.20.20.1 \
  --select=lc \
  --tcp=2020:2020 \
  --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1 \
  --mode=dsr
```

**Expected behavior**: LoxiLB tracks connection counts and routes to least busy backend.

### Service Port Customization

#### 1. Different External and Backend Ports

**Scenario**: External service runs on port 80, backend servers listen on port 8080.

**config.sh modification:**
```bash
loxicmd create lb 20.20.20.1 \
  --select=hash \
  --tcp=80:8080 \
  --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1 \
  --mode=dsr
```

**Backend server modification:**
```bash
# Update backend server listening port
socat -v -T0.05 tcp-l:8080,reuseaddr,fork \
  system:"echo 'server1'; cat"
```

**Client test modification:**
```bash
# Connect to port 80
socat -T10 - TCP:20.20.20.1:80,sp=55001,reuseaddr
```

#### 2. Multiple Service Ports

**Scenario**: Load balance both HTTP (80) and HTTPS (443).

**config.sh modification:**
```bash
# HTTP service
loxicmd create lb 20.20.20.1 \
  --select=hash \
  --tcp=80:80 \
  --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1 \
  --mode=dsr

# HTTPS service (same VIP, different port)
loxicmd create lb 20.20.20.1 \
  --select=hash \
  --tcp=443:443 \
  --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1 \
  --mode=dsr
```

### Backend Server Customization

#### 1. Add/Remove Backend Servers

**Scenario**: Scale to 5 backend servers or reduce to 2.

**5 Backend Servers:**
```bash
# Spawn additional hosts (config.sh)
spawn_docker_host --dock-type host --dock-name l3ep4
spawn_docker_host --dock-type host --dock-name l3ep5

# Network configuration
config_docker_host --host1 l3ep4 --host2 llb1 \
  --ptype phy --addr 34.34.34.1/24 --gw 34.34.34.254
config_docker_host --host1 llb1 --host2 l3ep4 \
  --ptype phy --addr 34.34.34.254/24

config_docker_host --host1 l3ep5 --host2 llb1 \
  --ptype phy --addr 35.35.35.1/24 --gw 35.35.35.254
config_docker_host --host1 llb1 --host2 l3ep5 \
  --ptype phy --addr 35.35.35.254/24

# Loopback VIP configuration
$hexec l3ep4 ip addr add 20.20.20.1/32 dev lo
$hexec l3ep5 ip addr add 20.20.20.1/32 dev lo

# Update load balancer configuration
loxicmd create lb 20.20.20.1 \
  --select=hash --tcp=2020:2020 \
  --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1,34.34.34.1:1,35.35.35.1:1 \
  --mode=dsr
```

**2 Backend Servers:**
```bash
# Remove l3ep3 from configuration
# Update load balancer configuration
loxicmd create lb 20.20.20.1 \
  --select=hash --tcp=2020:2020 \
  --endpoints=31.31.31.1:1,32.32.32.1:1 \
  --mode=dsr
```

#### 2. Change Backend Application

**Scenario**: Replace socat with nginx web server.

**Backend server modification:**
```bash
# Install and start nginx on backends
apt-get update && apt-get install -y nginx

# Configure nginx to listen on port 2020
cat > /etc/nginx/sites-available/default <<EOF
server {
    listen 2020;
    server_name _;

    location / {
        return 200 'Backend: $hostname\n';
        add_header Content-Type text/plain;
    }
}
EOF

# Start nginx
systemctl start nginx
```

**Validation modification:**
```bash
# Test with curl instead of socat
curl -s --connect-timeout 10 http://20.20.20.1:2020
```

### Validation Customization

#### 1. Change Connection Timeout

**Scenario**: Backend servers have slower response times.

**validation.sh modification:**
```bash
# Increase timeout from 10 to 30 seconds
socat -T30 - TCP:20.20.20.1:2020,sp=55001,reuseaddr
```

#### 2. Increase Session Persistence Test Iterations

**Scenario**: Test session persistence with more connections for statistical confidence.

**validation.sh modification:**
```bash
# Increase from 3 to 100 iterations
for j in {0..99}; do
  res=$(socat -T10 - TCP:20.20.20.1:2020,sp=55001,reuseaddr)
  if [[ $exp == "" ]]; then
    exp=$res
  fi
  if [[ $exp != $res ]]; then
    code=1
  fi
done
```

#### 3. Test Multiple Source Ports

**Scenario**: Validate hash distribution across different client ports.

**validation.sh modification:**
```bash
# Test multiple source ports
for port in 55001 55002 55003 55004 55005; do
  echo "Testing source port: $port"
  for i in {0..2}; do
    res=$(socat -T10 - TCP:20.20.20.1:2020,sp=$port,reuseaddr)
    echo "  Connection $i: $res"
  done
done
```

### Advanced DSR Customization

#### 1. Enable Connection Tracking

**Scenario**: Monitor connection state for debugging.

**LoxiLB configuration:**
```bash
# Enable connection tracking in LoxiLB
loxicmd create lb 20.20.20.1 \
  --select=hash --tcp=2020:2020 \
  --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1 \
  --mode=dsr \
  --track=true
```

#### 2. Configure Health Checks

**Scenario**: Automatically detect and remove failed backends.

**LoxiLB configuration:**
```bash
# Add health check probe
loxicmd create lb 20.20.20.1 \
  --select=hash --tcp=2020:2020 \
  --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1 \
  --mode=dsr \
  --probe=tcp \
  --probe-port=2020 \
  --probe-interval=5 \
  --probe-timeout=2 \
  --probe-retries=3
```

**Parameters:**
- `--probe=tcp`: TCP health check type
- `--probe-port=2020`: Port to probe
- `--probe-interval=5`: Check every 5 seconds
- `--probe-timeout=2`: 2 second probe timeout
- `--probe-retries=3`: 3 failed probes before marking down

#### 3. Session Timeout Configuration

**Scenario**: Configure how long idle connections are tracked.

**LoxiLB configuration:**
```bash
loxicmd create lb 20.20.20.1 \
  --select=hash --tcp=2020:2020 \
  --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1 \
  --mode=dsr \
  --timeout=300  # 5 minutes idle timeout
```

### Validation Commands for Custom Configuration

```bash
# Verify VIP loopback configuration on backends
docker exec l3ep1 ip addr show lo | grep 20.20.20.1

# Check LoxiLB load balancer rules
docker exec llb1 loxicmd get lb -o wide

# Monitor active connections
docker exec llb1 loxicmd get ct | grep 20.20.20.1

# Test connectivity with debugging
socat -v -T10 - TCP:20.20.20.1:2020,sp=55001,reuseaddr

# Verify routing on backend servers
docker exec l3ep1 ip route show

# Check backend server listening ports
docker exec l3ep1 netstat -tuln | grep 2020
```

This customization guide enables adaptation of the DSR scenario to various network topologies, load balancing algorithms, backend configurations, and testing requirements.

---
## Troubleshooting Tips

### Common Issues:

#### 1. Session Persistence Not Working

**Symptom**: Different backends respond to same source port connections.

**Possible Causes:**
- Hash algorithm not configured (`--select=hash` missing)
- Source port not fixed in client test
- Connection tracking state cleared between tests

**Debug Commands:**
```bash
# Verify load balancer configuration
docker exec llb1 loxicmd get lb -o wide

# Check connection tracking table
docker exec llb1 loxicmd get ct | grep 20.20.20.1

# Test with explicit source port
socat -v -T10 - TCP:20.20.20.1:2020,sp=55001,reuseaddr
```

**Solution:**
```bash
# Ensure hash selection mode
loxicmd create lb 20.20.20.1 --select=hash ...

# Use fixed source port in testing
socat ... TCP:20.20.20.1:2020,sp=55001,reuseaddr
```

#### 2. Backend Servers Not Responding

**Symptom**: Connection timeout when accessing VIP.

**Possible Causes:**
- Service VIP not configured on backend loopback
- Backend service not listening on port 2020
- Firewall blocking traffic

**Debug Commands:**
```bash
# Check loopback VIP configuration
docker exec l3ep1 ip addr show lo | grep 20.20.20.1

# Verify service listening
docker exec l3ep1 netstat -tuln | grep 2020

# Test direct backend connectivity
socat -T10 - TCP:31.31.31.1:2020
```

**Solution:**
```bash
# Add VIP to loopback
docker exec l3ep1 ip addr add 20.20.20.1/32 dev lo

# Restart backend service
docker exec l3ep1 socat -v -T0.05 tcp-l:2020,reuseaddr,fork \
  system:"echo 'server1'; cat"
```

#### 3. DSR Response Not Reaching Client

**Symptom**: Request forwarded to backend, but client doesn't receive response.

**Possible Causes:**
- Backend missing route back to client network
- Source IP rewriting not disabled (should stay as VIP)
- Firewall on return path

**Debug Commands:**
```bash
# Check backend routing table
docker exec l3ep1 ip route show

# Verify default gateway
docker exec l3ep1 ip route get 10.10.10.1

# Capture packets on backend
docker exec l3ep1 tcpdump -i any -n tcp port 2020

# Capture packets on client
docker exec l3h1 tcpdump -i any -n tcp port 2020
```

**Solution:**
```bash
# Ensure backend has route to client network
docker exec l3ep1 ip route add 10.10.10.0/24 via 31.31.31.254

# Verify DSR mode is enabled
docker exec llb1 loxicmd get lb -o wide | grep mode
```

#### 4. LoxiLB Not Forwarding Traffic

**Symptom**: Traffic reaches LoxiLB but not forwarded to backends.

**Possible Causes:**
- Load balancer rule not created
- Endpoints not configured correctly
- Network connectivity issue between LoxiLB and backends

**Debug Commands:**
```bash
# Check load balancer rules
docker exec llb1 loxicmd get lb

# Verify endpoint configuration
docker exec llb1 loxicmd get lb -o wide

# Test LoxiLB to backend connectivity
docker exec llb1 ping -c 3 31.31.31.1

# Check LoxiLB logs
docker exec llb1 journalctl -u loxilb -f
```

**Solution:**
```bash
# Recreate load balancer rule
docker exec llb1 loxicmd delete lb 20.20.20.1 --tcp=2020:2020
docker exec llb1 loxicmd create lb 20.20.20.1 \
  --select=hash --tcp=2020:2020 \
  --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1 \
  --mode=dsr

# Verify network connectivity
docker exec llb1 ping -c 3 31.31.31.1
```

#### 5. Client Cannot Reach VIP

**Symptom**: Client connection to VIP times out immediately.

**Possible Causes:**
- Client missing route to VIP network
- LoxiLB not responding to ARP requests
- Network connectivity issue

**Debug Commands:**
```bash
# Check client routing
docker exec l3h1 ip route show

# Test connectivity to LoxiLB
docker exec l3h1 ping -c 3 10.10.10.254

# Verify VIP is configured
docker exec llb1 loxicmd get lb | grep 20.20.20.1

# Capture ARP traffic
docker exec l3h1 tcpdump -i any -n arp
```

**Solution:**
```bash
# Ensure client has route to VIP via LoxiLB
docker exec l3h1 ip route add 20.20.20.1/32 via 10.10.10.254

# Verify load balancer is running
docker exec llb1 ps aux | grep loxilb
```

### Advanced Debug Commands:

```bash
# Full packet capture on LoxiLB (all interfaces)
docker exec llb1 tcpdump -i any -n -s0 -w /tmp/loxilb.pcap

# Monitor connection tracking in real-time
docker exec llb1 loxicmd get ct --watch

# Check eBPF program statistics
docker exec llb1 bpftool prog show

# Verify eBPF map contents
docker exec llb1 bpftool map dump name loxilb_lb

# Monitor load balancer statistics
docker exec llb1 loxicmd get lb --stats

# Check backend endpoint status
docker exec llb1 loxicmd get endpoint
```

### Performance Issues:

#### 1. High Latency

**Possible Causes:**
- Backend server overloaded
- Network congestion
- Inefficient hash distribution

**Debug Commands:**
```bash
# Check backend server load
docker exec l3ep1 top -bn1 | head -20

# Monitor connection distribution
docker exec llb1 loxicmd get lb --stats

# Test latency to each backend
docker exec l3h1 ping -c 10 31.31.31.1
```

**Solution:**
- Add more backend servers
- Use weighted load balancing based on capacity
- Optimize backend application performance

#### 2. Connection Failures

**Possible Causes:**
- Backend health check failures
- Connection table overflow
- Resource exhaustion

**Debug Commands:**
```bash
# Check endpoint health status
docker exec llb1 loxicmd get endpoint

# Monitor connection table size
docker exec llb1 loxicmd get ct | wc -l

# Check system resources
docker exec llb1 free -m
docker exec llb1 df -h
```

**Solution:**
- Configure health checks with appropriate timeouts
- Increase connection table size
- Monitor and manage system resources

---
## Summary

This comprehensive guide demonstrates TCP load balancing with Direct Server Return (DSR) mode using LoxiLB. Key learnings include:

- **DSR Architecture**: Response traffic bypasses load balancer for improved performance
- **Hash-Based Selection**: Deterministic backend selection provides session persistence
- **Loopback VIP Configuration**: Service VIP must be configured on all backend servers
- **Asymmetric Traffic Flow**: Requests via load balancer, responses direct to client
- **Performance Benefits**: 50% reduction in load balancer throughput requirements
- **Session Persistence**: Same client source port always reaches same backend server

This setup is ideal for high-throughput scenarios where response payload size significantly exceeds request size, such as video streaming, large file downloads, database query results, and content delivery applications.
