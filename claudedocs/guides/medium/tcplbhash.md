# TCP Hash-Based Load Balancing Tutorial

## Network Topology Overview

The tcplbhash scenario demonstrates LoxiLB's hash-based load balancing algorithm for TCP connections. This setup validates session affinity behavior where connections from the same source IP and port are consistently routed to the same backend server.

```
Client Host (l3h1)                 LoxiLB (llb1)              Backend Servers
┌──────────────┐                   ┌─────────┐                ┌──────────┐
│  10.10.10.1  │───────────────────┤         ├────────────────│ l3ep1    │
│              │   10.10.10.0/24   │   LB    │  31.31.31.0/24 │31.31.31.1│
└──────────────┘                   │         │                └──────────┘
                                   │  VIP:   │                ┌──────────┐
                                   │20.20.20.1│───────────────│ l3ep2    │
                                   │         │  32.32.32.0/24 │32.32.32.1│
                                   │         │                └──────────┘
                                   │         │                ┌──────────┐
                                   │         ├────────────────│ l3ep3    │
                                   └─────────┘  33.33.33.0/24 │33.33.33.1│
                                                               └──────────┘
```

**Network Configuration:**
- **Client Network**: 10.10.10.0/24
  - Client: 10.10.10.1
  - LoxiLB Gateway: 10.10.10.254
- **Backend Network 1**: 31.31.31.0/24 (l3ep1)
- **Backend Network 2**: 32.32.32.0/24 (l3ep2)
- **Backend Network 3**: 33.33.33.0/24 (l3ep3)
- **Virtual IP**: 20.20.20.1:2020

## Node Roles and Architecture

### LoxiLB Load Balancer (llb1)
- **Role**: Hash-based TCP load balancer with session affinity
- **Interfaces**:
  - `eth1`: 10.10.10.254 (client-facing)
  - `eth2`: 31.31.31.254 (backend 1 network)
  - `eth3`: 32.32.32.254 (backend 2 network)
  - `eth4`: 33.33.33.254 (backend 3 network)
- **Load Balancing Algorithm**: Hash-based selection (--select=hash)
- **Virtual Service**: 20.20.20.1:2020 → backends:8080

### Client Host (l3h1)
- **Role**: Test client generating TCP connections
- **IP Address**: 10.10.10.1
- **Purpose**: Validates hash-based session affinity by making repeated connections from the same source port

### Backend Servers (l3ep1, l3ep2, l3ep3)
- **l3ep1**: 31.31.31.1:8080 - responds with "server1"
- **l3ep2**: 32.32.32.1:8080 - responds with "server2"
- **l3ep3**: 33.33.33.1:8080 - responds with "server3"
- **Service**: TCP echo servers using socat

## Hash-Based Load Balancing Algorithm

### Algorithm Overview
The hash-based selection algorithm ensures **session affinity** by computing a hash value from connection parameters:

```
hash = f(source_ip, source_port, destination_ip, destination_port, protocol)
selected_backend = backends[hash % backend_count]
```

### Key Characteristics

**Session Persistence:**
- Connections from the same 5-tuple (src_ip, src_port, dst_ip, dst_port, protocol) always route to the same backend
- Ensures stateful applications receive all requests from a session at the same server
- No external state storage required - affinity is deterministic

**Load Distribution:**
- Even distribution across backends when source parameters vary
- Predictable backend selection for debugging and troubleshooting
- Maintains affinity even during connection retries

**Comparison with Other Algorithms:**

| Algorithm | Session Affinity | Distribution | Use Case |
|-----------|------------------|--------------|----------|
| Hash | Yes (deterministic) | Even with varied sources | Stateful applications |
| Round-robin | No | Perfectly even | Stateless applications |
| Least-connections | No | Dynamic based on load | Mixed workload optimization |
| Random | No | Statistically even | Simple stateless services |

### Configuration

The load balancing rule uses hash-based selection:

```bash
create_lb_rule llb1 20.20.20.1 \
  --select=hash \
  --tcp=2020:8080 \
  --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1
```

**Parameters:**
- `--select=hash`: Enables hash-based backend selection
- `--tcp=2020:8080`: VIP port 2020 maps to backend port 8080
- `--endpoints`: Three backends with equal weight (1:1:1)

## Test Scenarios

### Test Scenario 1: Hash-Based Session Affinity Validation

**Objective:** Verify that connections from the same source IP and port consistently route to the same backend server.

**Prerequisites:**
```bash
# Ensure all components are running
cd /Users/gongseoghwan/go/src/loxilb-enterprise/cicd/tcplbhash
./config.sh
```

**Test Procedure:**

1. **Start backend servers**:
   ```bash
   # Each server runs on port 8080 and returns a unique identifier
   docker exec -it l3ep1 socat -v -T0.05 tcp-l:8080,reuseaddr,fork system:"echo 'server1'; cat" &
   docker exec -it l3ep2 socat -v -T0.05 tcp-l:8080,reuseaddr,fork system:"echo 'server2'; cat" &
   docker exec -it l3ep3 socat -v -T0.05 tcp-l:8080,reuseaddr,fork system:"echo 'server3'; cat" &
   ```

2. **Verify backend connectivity**:
   ```bash
   # Test direct access to each backend
   docker exec l3h1 socat -T60 - TCP:31.31.31.1:8080,reuseaddr
   # Expected output: server1

   docker exec l3h1 socat -T60 - TCP:32.32.32.1:8080,reuseaddr
   # Expected output: server2

   docker exec l3h1 socat -T60 - TCP:33.33.33.1:8080,reuseaddr
   # Expected output: server3
   ```

3. **Test hash-based affinity with fixed source port**:
   ```bash
   # Make 12 consecutive connections using the same source port (55001)
   for i in {1..12}; do
     docker exec l3h1 socat -T60 - TCP:20.20.20.1:2020,sp=55001,reuseaddr
     sleep 1
   done
   ```

4. **Expected Results**:
   - All 12 connections should return the same server identifier
   - Example: All responses are "server1", or all are "server2", or all are "server3"
   - The specific server selected depends on the hash of (10.10.10.1, 55001, 20.20.20.1, 2020, TCP)

**Validation Logic:**
```bash
# The test validates that all responses match the first response
exp=""  # Store expected response
for i in {1..12}; do
  res=$(docker exec l3h1 socat -T60 - TCP:20.20.20.1:2020,sp=55001,reuseaddr)
  if [[ $exp == "" ]]; then
    exp=$res  # First response becomes expected value
  fi
  if [[ $exp != $res ]]; then
    echo "FAILED: Expected $exp, got $res"
    exit 1
  fi
done
echo "SUCCESS: All 12 connections routed to same backend"
```

**Success Criteria:**
- 100% of connections from the same source port route to the same backend
- Zero server changes across 12 consecutive requests
- Connection establishment time < 1 second

---

### Test Scenario 2: Hash Distribution Across Multiple Source Ports

**Objective:** Verify that connections from different source ports are distributed across backend servers according to the hash algorithm.

**Test Procedure:**

1. **Test with varying source ports**:
   ```bash
   # Test 10 different source ports
   for port in {55001..55010}; do
     echo "Testing with source port $port:"
     response=$(docker exec l3h1 socat -T60 - TCP:20.20.20.1:2020,sp=$port,reuseaddr)
     echo "Port $port -> $response"
   done
   ```

2. **Analyze distribution**:
   ```bash
   # Count distribution across backends
   declare -A server_count
   for port in {55001..55100}; do
     response=$(docker exec l3h1 socat -T60 - TCP:20.20.20.1:2020,sp=$port,reuseaddr)
     ((server_count[$response]++))
   done

   echo "Distribution across 100 source ports:"
   for server in "${!server_count[@]}"; do
     echo "$server: ${server_count[$server]} connections"
   done
   ```

3. **Expected Results**:
   - Connections distributed across all three backends
   - Distribution approximately even (within 20% variance for 100 samples)
   - Example: server1: 34, server2: 33, server3: 33

**Statistical Analysis:**
```bash
# Expected distribution for 100 samples with 3 backends
# Perfect: 33.33% per backend
# Acceptable variance: ±20% (27-40 connections per backend)
# Chi-square test for distribution uniformity

expected=33.33
total=100
chi_square=0

for count in "${server_count[@]}"; do
  deviation=$(echo "($count - $expected)^2 / $expected" | bc -l)
  chi_square=$(echo "$chi_square + $deviation" | bc -l)
done

# For 3 backends (2 degrees of freedom), chi-square < 5.99 at 95% confidence
echo "Chi-square value: $chi_square"
if (( $(echo "$chi_square < 5.99" | bc -l) )); then
  echo "Distribution is statistically uniform"
else
  echo "Distribution may be non-uniform"
fi
```

**Success Criteria:**
- All three backends receive at least one connection
- Distribution variance within acceptable range (±20%)
- No single backend receives >50% of connections

---

### Test Scenario 3: Session Affinity Under Load

**Objective:** Validate that hash-based affinity is maintained under concurrent connection load.

**Test Procedure:**

1. **Generate concurrent connections from multiple source ports**:
   ```bash
   # Create 5 concurrent connection streams, each using a different source port
   for port in {55001..55005}; do
     (
       echo "Testing affinity for port $port:"
       for i in {1..20}; do
         response=$(docker exec l3h1 socat -T60 - TCP:20.20.20.1:2020,sp=$port,reuseaddr)
         echo "Port $port, attempt $i: $response"
       done
     ) &
   done
   wait
   ```

2. **Validate per-port consistency**:
   ```bash
   # For each source port, verify all responses are identical
   for port in {55001..55005}; do
     echo "Validating affinity for port $port..."
     first_response=""
     affinity_maintained=true

     for i in {1..20}; do
       response=$(docker exec l3h1 socat -T60 - TCP:20.20.20.1:2020,sp=$port,reuseaddr)

       if [[ $first_response == "" ]]; then
         first_response=$response
       elif [[ $first_response != $response ]]; then
         echo "FAILED: Port $port broke affinity at attempt $i"
         echo "Expected: $first_response, Got: $response"
         affinity_maintained=false
         break
       fi
     done

     if $affinity_maintained; then
       echo "Port $port: Affinity maintained across 20 connections -> $first_response"
     fi
   done
   ```

3. **Performance metrics**:
   ```bash
   # Measure connection establishment and response times
   for port in {55001..55005}; do
     echo "Performance metrics for port $port:"
     time_total=0
     for i in {1..10}; do
       start=$(date +%s%N)
       docker exec l3h1 socat -T60 - TCP:20.20.20.1:2020,sp=$port,reuseaddr >/dev/null
       end=$(date +%s%N)
       duration=$(( (end - start) / 1000000 ))  # Convert to milliseconds
       time_total=$((time_total + duration))
       echo "  Attempt $i: ${duration}ms"
     done
     avg_time=$((time_total / 10))
     echo "  Average: ${avg_time}ms"
   done
   ```

4. **Expected Results**:
   - Each source port maintains affinity to its assigned backend (100% consistency)
   - Average connection time < 100ms
   - Zero affinity breaks under concurrent load
   - All connections complete successfully

**Load Testing with Apache Bench:**
```bash
# Alternative: Use Apache Bench for higher concurrency
docker exec l3h1 apk add apache2-utils

# Test with 1000 requests, 10 concurrent connections
docker exec l3h1 ab -n 1000 -c 10 http://20.20.20.1:2020/

# Analyze results
echo "Expected: Even distribution across backends"
echo "Actual distribution captured from backend logs"
docker exec llb1 loxicmd get lb -o wide
```

**Success Criteria:**
- 100% affinity maintenance for each source port
- Average response time < 100ms
- Zero failed connections under load
- Backend distribution remains consistent with hash algorithm

---

## Hash Algorithm Deep Dive

### Implementation Details

The hash-based selection in LoxiLB uses the 5-tuple connection parameters to compute a consistent hash value:

```c
// Pseudo-code representation of hash calculation
struct connection_tuple {
    uint32_t src_ip;
    uint16_t src_port;
    uint32_t dst_ip;
    uint16_t dst_port;
    uint8_t  protocol;
};

uint32_t compute_hash(struct connection_tuple *tuple) {
    // Combine all fields into hash computation
    uint32_t hash = hash_function(
        tuple->src_ip,
        tuple->src_port,
        tuple->dst_ip,
        tuple->dst_port,
        tuple->protocol
    );
    return hash;
}

int select_backend(uint32_t hash, int backend_count) {
    return hash % backend_count;
}
```

### Hash Characteristics

**Determinism:**
- Same input always produces same output
- No randomness or time-dependency
- Consistent across LoxiLB restarts

**Distribution:**
- Good spread across backend pool
- Minimal clustering of similar connections
- Respects backend weights

**Performance:**
- O(1) computation time
- No state lookup required
- eBPF-optimized for high throughput

### Use Cases

**Optimal Scenarios:**
1. **Stateful applications**: Shopping carts, user sessions, WebSocket connections
2. **Connection pooling**: Database connections requiring session affinity
3. **Caching optimization**: Consistent routing improves cache hit rates
4. **Long-lived connections**: Maintain server-side connection state

**Suboptimal Scenarios:**
1. **Few distinct clients**: Limited source variation reduces distribution quality
2. **NAT scenarios**: Multiple clients behind NAT appear as same source IP
3. **Dynamic backend pools**: Adding/removing backends changes hash distribution
4. **Strict equal distribution required**: Round-robin may be more appropriate

### Monitoring Hash Distribution

```bash
# View current load balancer statistics
docker exec llb1 loxicmd get lb -o wide

# Example output interpretation:
# | SERVICE IP    | PORT | PROTOCOL | SELECT | ENDPOINTS              |
# | 20.20.20.1    | 2020 | TCP      | hash   | 31.31.31.1:8080 (234) |
# |               |      |          |        | 32.32.32.1:8080 (231) |
# |               |      |          |        | 33.33.33.1:8080 (235) |
#
# Numbers in parentheses show connection counts per backend
# Expect approximately equal distribution with varied source IPs/ports

# Check connection table for hash assignments
docker exec llb1 loxicmd get conntrack | grep "20.20.20.1:2020"

# Monitor real-time traffic distribution
watch -n 1 'docker exec llb1 loxicmd get lb -o wide'
```

## Configuration Customization

### Changing Load Balancing Algorithm

**Switch from hash to round-robin:**
```bash
# Delete existing rule
docker exec llb1 loxicmd delete lb 20.20.20.1 --tcp=2020

# Create new rule with round-robin
docker exec llb1 loxicmd create lb 20.20.20.1 \
  --select=rr \
  --tcp=2020:8080 \
  --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1

# Round-robin distributes connections sequentially
# Connection 1 -> ep1, Connection 2 -> ep2, Connection 3 -> ep3, repeat
```

**Switch to least-connections:**
```bash
docker exec llb1 loxicmd create lb 20.20.20.1 \
  --select=lc \
  --tcp=2020:8080 \
  --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1

# Least-connections routes to backend with fewest active connections
# Ideal for variable request duration
```

### Adjusting Backend Weights

Hash-based selection supports weighted backends:

```bash
# Create weighted rule: ep1 gets 50% traffic, ep2 and ep3 each get 25%
docker exec llb1 loxicmd create lb 20.20.20.1 \
  --select=hash \
  --tcp=2020:8080 \
  --endpoints=31.31.31.1:2,32.32.32.1:1,33.33.33.1:1

# Weight interpretation:
# Total weight = 2 + 1 + 1 = 4
# ep1: 2/4 = 50% of hash space
# ep2: 1/4 = 25% of hash space
# ep3: 1/4 = 25% of hash space
```

**Testing weighted distribution:**
```bash
# Generate traffic from 100 different source ports
declare -A count
for port in {55001..55100}; do
  response=$(docker exec l3h1 socat -T60 - TCP:20.20.20.1:2020,sp=$port,reuseaddr)
  ((count[$response]++))
done

# Expected distribution (approximately):
# server1: ~50 connections (50%)
# server2: ~25 connections (25%)
# server3: ~25 connections (25%)

for server in "${!count[@]}"; do
  percent=$(echo "scale=2; ${count[$server]} / 100 * 100" | bc)
  echo "$server: ${count[$server]} connections (${percent}%)"
done
```

### Health Checks and Failover

Add health checking to automatically remove failed backends:

```bash
# Create rule with health check
docker exec llb1 loxicmd create lb 20.20.20.1 \
  --select=hash \
  --tcp=2020:8080 \
  --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1 \
  --probe=tcp \
  --probetimeout=5 \
  --proberetries=3

# Health check parameters:
# --probe=tcp: TCP connection test
# --probetimeout=5: 5 second timeout
# --proberetries=3: Mark down after 3 consecutive failures
```

**Testing failover behavior:**
```bash
# Get initial backend assignment for source port 55001
initial=$(docker exec l3h1 socat -T60 - TCP:20.20.20.1:2020,sp=55001,reuseaddr)
echo "Initial backend: $initial"

# Stop the assigned backend (example: server1 at l3ep1)
docker exec l3ep1 pkill socat

# Wait for health check to detect failure (5 seconds * 3 retries = 15 seconds)
sleep 20

# Verify connection now routes to different backend
failover=$(docker exec l3h1 socat -T60 - TCP:20.20.20.1:2020,sp=55001,reuseaddr)
echo "Failover backend: $failover"

# Expected: failover != initial (hash reassignment after backend removal)

# Restart backend
docker exec l3ep1 socat -v -T0.05 tcp-l:8080,reuseaddr,fork system:"echo 'server1'; cat" &

# Wait for health check to detect recovery
sleep 10

# Verify backend is back in rotation
docker exec llb1 loxicmd get lb -o wide
```

### Session Persistence Timeout

Configure connection tracking timeout for hash-based affinity:

```bash
# Set TCP connection timeout to 30 minutes
docker exec llb1 sysctl -w net.netfilter.nf_conntrack_tcp_timeout_established=1800

# Set connection tracking table size
docker exec llb1 sysctl -w net.netfilter.nf_conntrack_max=131072

# View current connection tracking entries
docker exec llb1 loxicmd get conntrack | grep "20.20.20.1"
```

### Adding More Backends

Scale backend pool dynamically:

```bash
# Spawn additional backend server
spawn_docker_host --dock-type host --dock-name l3ep4
connect_docker_hosts l3ep4 llb1
config_docker_host --host1 l3ep4 --host2 llb1 --ptype phy --addr 34.34.34.1/24 --gw 34.34.34.254
config_docker_host --host1 llb1 --host2 l3ep4 --ptype phy --addr 34.34.34.254/24

# Start service on new backend
docker exec l3ep4 socat -v -T0.05 tcp-l:8080,reuseaddr,fork system:"echo 'server4'; cat" &

# Update load balancer rule with new backend
docker exec llb1 loxicmd delete lb 20.20.20.1 --tcp=2020
docker exec llb1 loxicmd create lb 20.20.20.1 \
  --select=hash \
  --tcp=2020:8080 \
  --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1,34.34.34.1:1

# Note: Adding backends changes hash distribution
# Existing connections may route to different backends after rule update
```

**Impact of backend pool changes:**
```bash
# Before adding backend: 3 backends, hash % 3
# After adding backend: 4 backends, hash % 4
# Result: Approximately 25% of existing source ports will remap to different backends

# Example:
# Source port 55001, hash value 1234
# Before: backend_index = 1234 % 3 = 1 (32.32.32.1)
# After:  backend_index = 1234 % 4 = 2 (33.33.33.1)
# Affinity broken due to pool size change

# Solution: Use consistent hashing for more stable remapping (future LoxiLB feature)
```

## Troubleshooting Guide

### Issue 1: Connections Route to Different Backends

**Symptom:**
```bash
# Expected: All responses identical
# Actual: Mixed responses
docker exec l3h1 socat -T60 - TCP:20.20.20.1:2020,sp=55001,reuseaddr
server1
docker exec l3h1 socat -T60 - TCP:20.20.20.1:2020,sp=55001,reuseaddr
server2  # Different backend!
```

**Possible Causes:**

1. **Load balancer rule not configured with hash selection:**
   ```bash
   # Check current configuration
   docker exec llb1 loxicmd get lb

   # Look for SELECT column - should show "hash"
   # If showing "rr" (round-robin) or "none", recreate rule:
   docker exec llb1 loxicmd delete lb 20.20.20.1 --tcp=2020
   docker exec llb1 loxicmd create lb 20.20.20.1 \
     --select=hash \
     --tcp=2020:8080 \
     --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1
   ```

2. **Connection tracking timeout expired:**
   ```bash
   # Check connection tracking timeout
   docker exec llb1 sysctl net.netfilter.nf_conntrack_tcp_timeout_established

   # Should be high enough for your use case (default 432000 = 5 days)
   # Increase if needed:
   docker exec llb1 sysctl -w net.netfilter.nf_conntrack_tcp_timeout_established=86400
   ```

3. **Backend pool changed between connections:**
   ```bash
   # Check if backends were added/removed
   docker exec llb1 loxicmd get lb -o wide

   # Verify endpoint list matches expected configuration
   # If backends changed, hash distribution changed - expected behavior
   ```

4. **Source IP/port not preserved:**
   ```bash
   # Verify SNAT is not being applied
   docker exec llb1 tcpdump -i any -n "host 20.20.20.1 and port 2020"

   # Check that source IP matches client (10.10.10.1)
   # If different, check for intermediate NAT or proxy
   ```

**Resolution Steps:**
```bash
# 1. Verify rule configuration
docker exec llb1 loxicmd get lb -o wide | grep "20.20.20.1"

# 2. Check connection tracking
docker exec llb1 loxicmd get conntrack | grep "20.20.20.1:2020"

# 3. Test with packet capture
docker exec llb1 tcpdump -i any -nn "port 2020" &
docker exec l3h1 socat -T60 - TCP:20.20.20.1:2020,sp=55001,reuseaddr

# 4. Recreate rule if necessary
docker exec llb1 loxicmd delete lb 20.20.20.1 --tcp=2020
docker exec llb1 loxicmd create lb 20.20.20.1 --select=hash --tcp=2020:8080 \
  --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1
```

---

### Issue 2: Uneven Traffic Distribution

**Symptom:**
```bash
# One backend receives significantly more traffic than others
docker exec llb1 loxicmd get lb -o wide

# Example problematic output:
# 31.31.31.1:8080 (567 connections) - 70%
# 32.32.32.1:8080 (123 connections) - 15%
# 33.33.33.1:8080 (121 connections) - 15%
```

**Possible Causes:**

1. **Limited source IP/port diversity:**
   ```bash
   # Check if all traffic comes from same or few source IPs
   docker exec llb1 tcpdump -i any -n "dst port 2020" -c 100 | \
     awk '{print $3}' | sort | uniq -c | sort -rn

   # If dominated by 1-2 source addresses, distribution will be skewed
   # Hash algorithm needs varied input for even distribution
   ```

2. **NAT concentrating multiple clients to single source IP:**
   ```bash
   # Check for NAT upstream
   docker exec l3h1 traceroute 20.20.20.1

   # If NAT present, consider using round-robin instead:
   docker exec llb1 loxicmd delete lb 20.20.20.1 --tcp=2020
   docker exec llb1 loxicmd create lb 20.20.20.1 \
     --select=rr \
     --tcp=2020:8080 \
     --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1
   ```

3. **Backend weights configured:**
   ```bash
   # Check endpoint weights
   docker exec llb1 loxicmd get lb -o wide

   # If weights are unequal (e.g., 2:1:1), distribution will reflect this
   # To make equal, set all weights to 1:
   docker exec llb1 loxicmd delete lb 20.20.20.1 --tcp=2020
   docker exec llb1 loxicmd create lb 20.20.20.1 \
     --select=hash \
     --tcp=2020:8080 \
     --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1
   ```

4. **Hash collision or poor hash function:**
   ```bash
   # Unlikely with LoxiLB's hash implementation, but verify distribution
   # Test with 1000 unique source ports
   for port in {50000..51000}; do
     docker exec l3h1 socat -T60 - TCP:20.20.20.1:2020,sp=$port,reuseaddr >/dev/null &
   done
   wait

   # Check distribution after test
   docker exec llb1 loxicmd get lb -o wide
   # Should be approximately 333 connections per backend (±10%)
   ```

**Resolution Steps:**
```bash
# 1. Identify source diversity
docker exec llb1 tcpdump -i any -n "dst port 2020" -c 100 -w /tmp/capture.pcap
docker exec llb1 tcpdump -r /tmp/capture.pcap -n | \
  awk '{print $3}' | cut -d. -f1-4 | sort | uniq -c

# 2. If low diversity, use different algorithm
docker exec llb1 loxicmd delete lb 20.20.20.1 --tcp=2020
docker exec llb1 loxicmd create lb 20.20.20.1 \
  --select=rr \  # or --select=lc for least-connections
  --tcp=2020:8080 \
  --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1

# 3. Verify weights are equal
docker exec llb1 loxicmd get lb -o wide | grep endpoints

# 4. Reset connection counters and retest
docker exec llb1 loxicmd delete lb 20.20.20.1 --tcp=2020
docker exec llb1 loxicmd create lb 20.20.20.1 --select=hash --tcp=2020:8080 \
  --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1
```

---

### Issue 3: Connection Timeouts

**Symptom:**
```bash
docker exec l3h1 socat -T60 - TCP:20.20.20.1:2020,sp=55001,reuseaddr
# No response, connection hangs or times out
```

**Diagnostic Steps:**

1. **Check backend server status:**
   ```bash
   # Verify backends are running
   docker exec l3ep1 netstat -tuln | grep 8080
   docker exec l3ep2 netstat -tuln | grep 8080
   docker exec l3ep3 netstat -tuln | grep 8080

   # Each should show:
   # tcp        0      0 0.0.0.0:8080            0.0.0.0:*               LISTEN
   ```

2. **Test direct backend connectivity:**
   ```bash
   # Bypass load balancer
   docker exec l3h1 socat -T60 - TCP:31.31.31.1:8080,reuseaddr
   docker exec l3h1 socat -T60 - TCP:32.32.32.1:8080,reuseaddr
   docker exec l3h1 socat -T60 - TCP:33.33.33.1:8080,reuseaddr

   # If these fail, problem is backend, not load balancer
   ```

3. **Check routing from client to LoxiLB:**
   ```bash
   docker exec l3h1 ping -c 3 10.10.10.254
   docker exec l3h1 traceroute 20.20.20.1

   # Should reach LoxiLB without packet loss
   ```

4. **Verify LoxiLB forwarding:**
   ```bash
   # Check if VIP is configured
   docker exec llb1 ip addr show | grep 20.20.20.1

   # Check load balancer rules
   docker exec llb1 loxicmd get lb

   # Should show rule for 20.20.20.1:2020
   ```

5. **Packet capture analysis:**
   ```bash
   # Capture on LoxiLB client interface
   docker exec llb1 tcpdump -i eth1 -nn "port 2020" &

   # Capture on backend interface
   docker exec llb1 tcpdump -i eth2 -nn "port 8080" &

   # Try connection
   docker exec l3h1 socat -T60 - TCP:20.20.20.1:2020,sp=55001,reuseaddr

   # Analyze:
   # - Client interface should show SYN to 20.20.20.1:2020
   # - Backend interface should show SYN to backend:8080
   # - If SYN not seen on backend interface, forwarding issue
   ```

**Resolution Steps:**

```bash
# 1. Restart backend servers
docker exec l3ep1 pkill socat
docker exec l3ep2 pkill socat
docker exec l3ep3 pkill socat

sleep 2

docker exec l3ep1 socat -v -T0.05 tcp-l:8080,reuseaddr,fork system:"echo 'server1'; cat" &
docker exec l3ep2 socat -v -T0.05 tcp-l:8080,reuseaddr,fork system:"echo 'server2'; cat" &
docker exec l3ep3 socat -v -T0.05 tcp-l:8080,reuseaddr,fork system:"echo 'server3'; cat" &

# 2. Verify routing
docker exec llb1 ip route show

# Should have routes to all backend networks:
# 31.31.31.0/24 dev eth2
# 32.32.32.0/24 dev eth3
# 33.33.33.0/24 dev eth4

# 3. Recreate LB rule
docker exec llb1 loxicmd delete lb 20.20.20.1 --tcp=2020
docker exec llb1 loxicmd create lb 20.20.20.1 --select=hash --tcp=2020:8080 \
  --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1

# 4. Test again
docker exec l3h1 socat -T60 - TCP:20.20.20.1:2020,sp=55001,reuseaddr
```

---

### Issue 4: Backend Added/Removed, Affinity Changed

**Symptom:**
```bash
# Before backend change: port 55001 -> server1
docker exec l3h1 socat -T60 - TCP:20.20.20.1:2020,sp=55001,reuseaddr
server1

# After adding/removing backend: port 55001 -> server2
docker exec l3h1 socat -T60 - TCP:20.20.20.1:2020,sp=55001,reuseaddr
server2  # Different backend!
```

**Explanation:**
This is **expected behavior** with hash-based load balancing when the backend pool changes. The hash calculation is:

```
backend_index = hash(connection_tuple) % backend_count
```

When `backend_count` changes, the modulo operation produces different results:

```
# With 3 backends:
backend_index = hash(10.10.10.1:55001) % 3 = 1234 % 3 = 1 (server2)

# With 4 backends:
backend_index = hash(10.10.10.1:55001) % 4 = 1234 % 4 = 2 (server3)
```

**Impact:**
- Approximately `1 - (old_count / new_count)` of existing connections will remap
- Example: 3→4 backends: `1 - (3/4) = 25%` remap
- Example: 4→3 backends: `1 - (3/4) = 25%` remap

**Mitigation Strategies:**

1. **Drain connections before backend changes:**
   ```bash
   # Mark backend as inactive (stop sending new connections)
   # This feature requires connection draining support in future LoxiLB versions

   # Current workaround: Remove backend during low-traffic period
   # Monitor active connections
   watch -n 1 'docker exec llb1 loxicmd get conntrack | grep "20.20.20.1:2020" | wc -l'

   # When connections drop to acceptable level, update pool
   docker exec llb1 loxicmd delete lb 20.20.20.1 --tcp=2020
   docker exec llb1 loxicmd create lb 20.20.20.1 --select=hash --tcp=2020:8080 \
     --endpoints=31.31.31.1:1,32.32.32.1:1  # Removed 33.33.33.1
   ```

2. **Use consistent hashing (future feature):**
   ```bash
   # Consistent hashing minimizes remapping when backends change
   # Instead of simple modulo, uses hash ring with virtual nodes
   # Remapping: ~1/N instead of ~25% (where N = backend_count)

   # Example configuration (when available):
   docker exec llb1 loxicmd create lb 20.20.20.1 \
     --select=ch \  # Consistent hashing
     --tcp=2020:8080 \
     --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1
   ```

3. **Application-level session management:**
   ```bash
   # Store session state in shared backend (Redis, database)
   # Application handles sessions regardless of backend routing
   # Hash-based affinity becomes performance optimization, not requirement
   ```

4. **Sticky sessions with timeouts:**
   ```bash
   # Accept temporary affinity loss
   # Application re-establishes session on new backend
   # Appropriate for short-lived sessions
   ```

**Monitoring backend changes:**
```bash
# Log load balancer configuration changes
docker exec llb1 loxicmd get lb -o wide > /tmp/lb_config_before.txt

# Make changes
docker exec llb1 loxicmd delete lb 20.20.20.1 --tcp=2020
docker exec llb1 loxicmd create lb 20.20.20.1 --select=hash --tcp=2020:8080 \
  --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1,34.34.34.1:1

docker exec llb1 loxicmd get lb -o wide > /tmp/lb_config_after.txt

# Compare
diff /tmp/lb_config_before.txt /tmp/lb_config_after.txt

# Test affinity impact
for port in {55001..55010}; do
  echo "Testing port $port:"
  before=$(grep "Port $port" /tmp/affinity_before.log | awk '{print $4}')
  after=$(docker exec l3h1 socat -T60 - TCP:20.20.20.1:2020,sp=$port,reuseaddr)
  if [[ $before != $after ]]; then
    echo "  Remapped: $before -> $after"
  else
    echo "  Maintained: $after"
  fi
done
```

---

### Diagnostic Commands Reference

```bash
# Load Balancer Status
docker exec llb1 loxicmd get lb                    # List all LB rules
docker exec llb1 loxicmd get lb -o wide           # Detailed view with endpoints
docker exec llb1 loxicmd get lb --vip=20.20.20.1  # Specific VIP

# Connection Tracking
docker exec llb1 loxicmd get conntrack                      # All connections
docker exec llb1 loxicmd get conntrack | grep "20.20.20.1" # VIP connections
docker exec llb1 conntrack -L                               # Kernel conntrack table

# Network Connectivity
docker exec l3h1 ping -c 3 10.10.10.254              # Client to LB
docker exec llb1 ping -c 3 31.31.31.1                # LB to backend
docker exec l3h1 traceroute 20.20.20.1               # Full path
docker exec l3h1 mtr -r -c 10 20.20.20.1             # Detailed path analysis

# Packet Capture
docker exec llb1 tcpdump -i any -nn "port 2020" -w /tmp/lb.pcap    # Capture VIP traffic
docker exec llb1 tcpdump -i eth2 -nn "port 8080"                    # Backend traffic
tcpdump -r /tmp/lb.pcap -n | head -50                               # Analyze capture

# Backend Health
docker exec l3ep1 netstat -tuln | grep 8080         # Listening sockets
docker exec l3ep1 ss -tn | grep 8080                 # Active connections
docker exec l3ep1 ps aux | grep socat                # Process status

# Performance Metrics
docker exec llb1 loxicmd get lb -o wide | grep -A5 "20.20.20.1"  # Connection counts
docker exec llb1 sar -n DEV 1 10                                   # Network throughput
docker exec llb1 top -b -n 1 | grep loxilb                        # CPU usage

# eBPF Program Status
docker exec llb1 bpftool prog list                   # Loaded eBPF programs
docker exec llb1 bpftool map list                    # eBPF maps
docker exec llb1 bpftool map dump name lb_rule_map   # LB rule map contents

# Logs
docker logs llb1                                     # LoxiLB logs
docker logs llb1 --tail 100 -f                      # Follow recent logs
docker exec llb1 journalctl -u loxilb -n 100        # Systemd logs (if applicable)
```

## APPENDIX A: Configuration Files

### config.sh - Complete Scenario Setup
```bash
#!/bin/bash

source ../common.sh

echo "#########################################"
echo "Spawning all hosts"
echo "#########################################"

# Create Docker containers for load balancer, client, and backends
spawn_docker_host --dock-type loxilb --dock-name llb1
spawn_docker_host --dock-type host --dock-name l3h1
spawn_docker_host --dock-type host --dock-name l3ep1
spawn_docker_host --dock-type host --dock-name l3ep2
spawn_docker_host --dock-type host --dock-name l3ep3

echo "#########################################"
echo "Connecting and configuring  hosts"
echo "#########################################"

# Establish network connections between containers
connect_docker_hosts l3h1 llb1
connect_docker_hosts l3ep1 llb1
connect_docker_hosts l3ep2 llb1
connect_docker_hosts l3ep3 llb1

sleep 5

# Configure Layer 3 networking
# Client network: 10.10.10.0/24
config_docker_host --host1 l3h1 --host2 llb1 --ptype phy --addr 10.10.10.1/24 --gw 10.10.10.254
config_docker_host --host1 llb1 --host2 l3h1 --ptype phy --addr 10.10.10.254/24

# Backend network 1: 31.31.31.0/24
config_docker_host --host1 l3ep1 --host2 llb1 --ptype phy --addr 31.31.31.1/24 --gw 31.31.31.254
config_docker_host --host1 llb1 --host2 l3ep1 --ptype phy --addr 31.31.31.254/24

# Backend network 2: 32.32.32.0/24
config_docker_host --host1 l3ep2 --host2 llb1 --ptype phy --addr 32.32.32.1/24 --gw 32.32.32.254
config_docker_host --host1 llb1 --host2 l3ep2 --ptype phy --addr 32.32.32.254/24

# Backend network 3: 33.33.33.0/24
config_docker_host --host1 l3ep3 --host2 llb1 --ptype phy --addr 33.33.33.1/24 --gw 33.33.33.254
config_docker_host --host1 llb1 --host2 l3ep3 --ptype phy --addr 33.33.33.254/24

sleep 5

# Create load balancer rule with hash-based selection
# VIP: 20.20.20.1:2020 -> backends:8080
# Algorithm: Hash-based (--select=hash)
# Backends: Three endpoints with equal weight (1:1:1)
create_lb_rule llb1 20.20.20.1 --select=hash --tcp=2020:8080 --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1
```

### validation.sh - Test Execution Script
```bash
#!/bin/bash
source ../common.sh
echo SCENARIO-tcplbhash

# Start backend servers - each responds with unique identifier
$hexec l3ep1 socat -v -T0.05 tcp-l:8080,reuseaddr,fork system:"echo 'server1'; cat" >/dev/null 2>&1 &
$hexec l3ep2 socat -v -T0.05 tcp-l:8080,reuseaddr,fork system:"echo 'server2'; cat" >/dev/null 2>&1 &
$hexec l3ep3 socat -v -T0.05 tcp-l:8080,reuseaddr,fork system:"echo 'server3'; cat" >/dev/null 2>&1 &

sleep 5
code=0
servArr=( "server1" "server2" "server3" )
ep=( "31.31.31.1" "32.32.32.1" "33.33.33.1" )
j=0
waitCount=0

# Verify all backend servers are reachable
while [ $j -le 2 ]
do
    res=$($hexec l3h1 socat -T60 - TCP:${ep[j]}:8080,reuseaddr)
    if [[ $res == "${servArr[j]}" ]]
    then
        echo "$res UP"
        j=$(( $j + 1 ))
    else
        echo "Waiting for ${servArr[j]}(${ep[j]})"
        waitCount=$(( $waitCount + 1 ))
        if [[ $waitCount == 10 ]];
        then
            echo "All Servers are not UP"
            echo SCENARIO-tcplbhash [FAILED]
            exit 1
        fi
    fi
    sleep 1
done

# Test hash-based affinity: 12 connections from same source port
# All should route to same backend
exp=""
for i in {1..4}
do
for j in {0..2}
do
    # Use fixed source port 55001 to test hash consistency
    res=$($hexec l3h1 socat -T60 - TCP:20.20.20.1:2020,sp=55001,reuseaddr)
    echo $res

    # Store first response as expected value
    if [[ $exp == "" ]]
    then
      exp=$res
    fi

    # Verify all subsequent responses match
    if [[ $exp != $res ]]
    then
      code=1  # Affinity broken - test failure
    fi
    sleep 1
done
done

# Report test result
if [[ $code == 0 ]]
then
    echo SCENARIO-tcplbhash [OK]
else
    echo SCENARIO-tcplbhash [FAILED]
fi

# Cleanup
sudo pkill -9 socat 2>&1 > /dev/null
exit $code
```

## APPENDIX B: Hash Algorithm Reference Implementation

### Conceptual Hash Function
```c
// Simplified representation of hash-based backend selection
#include <stdint.h>

struct conn_tuple {
    uint32_t src_ip;
    uint16_t src_port;
    uint32_t dst_ip;
    uint16_t dst_port;
    uint8_t  protocol;
};

// Example: CRC32-based hash function
uint32_t hash_connection(struct conn_tuple *tuple) {
    uint32_t hash = 0;

    // Combine all tuple fields
    hash = crc32(hash, &tuple->src_ip, sizeof(tuple->src_ip));
    hash = crc32(hash, &tuple->src_port, sizeof(tuple->src_port));
    hash = crc32(hash, &tuple->dst_ip, sizeof(tuple->dst_ip));
    hash = crc32(hash, &tuple->dst_port, sizeof(tuple->dst_port));
    hash = crc32(hash, &tuple->protocol, sizeof(tuple->protocol));

    return hash;
}

// Select backend based on hash
int select_backend(struct conn_tuple *tuple, int backend_count) {
    uint32_t hash = hash_connection(tuple);
    return hash % backend_count;
}

// Example usage:
// Connection: 10.10.10.1:55001 -> 20.20.20.1:2020 (TCP)
// struct conn_tuple tuple = {
//     .src_ip = 0x0A0A0A01,    // 10.10.10.1
//     .src_port = 55001,
//     .dst_ip = 0x14141401,    // 20.20.20.1
//     .dst_port = 2020,
//     .protocol = 6            // TCP
// };
// int backend_idx = select_backend(&tuple, 3);
// Result: backend_idx ∈ {0, 1, 2} (deterministic for this 5-tuple)
```

### Hash Distribution Simulation
```python
#!/usr/bin/env python3
import hashlib

def hash_connection(src_ip, src_port, dst_ip, dst_port, protocol):
    """Simulate hash function for connection tuple"""
    data = f"{src_ip}:{src_port}->{dst_ip}:{dst_port}/{protocol}".encode()
    hash_value = int(hashlib.sha256(data).hexdigest(), 16)
    return hash_value

def select_backend(src_ip, src_port, dst_ip, dst_port, protocol, backend_count):
    """Select backend based on hash"""
    hash_value = hash_connection(src_ip, src_port, dst_ip, dst_port, protocol)
    return hash_value % backend_count

# Simulate traffic from 100 different source ports
backends = ["31.31.31.1", "32.32.32.1", "33.33.33.1"]
distribution = {backend: 0 for backend in backends}

for port in range(55001, 55101):
    backend_idx = select_backend("10.10.10.1", port, "20.20.20.1", 2020, "TCP", 3)
    backend = backends[backend_idx]
    distribution[backend] += 1

print("Traffic distribution across 100 source ports:")
for backend, count in distribution.items():
    percentage = (count / 100) * 100
    print(f"{backend}: {count} connections ({percentage:.1f}%)")

# Expected output (approximately):
# 31.31.31.1: 33 connections (33.0%)
# 32.32.32.1: 34 connections (34.0%)
# 33.33.33.1: 33 connections (33.0%)
```

## APPENDIX C: Performance Benchmarking

### Load Testing Script
```bash
#!/bin/bash
# performance_test.sh - Comprehensive hash-based LB performance test

echo "=== LoxiLB Hash-Based Load Balancing Performance Test ==="

# Configuration
VIP="20.20.20.1"
PORT="2020"
CLIENT="l3h1"
DURATION=60  # seconds
CONCURRENT_CONNECTIONS=(1 10 50 100 200)

# Install dependencies in client container
docker exec $CLIENT apk add --no-cache apache2-utils curl

echo "Test configuration:"
echo "  VIP: $VIP:$PORT"
echo "  Duration: ${DURATION}s per test"
echo "  Concurrency levels: ${CONCURRENT_CONNECTIONS[@]}"
echo

# Function to run performance test
run_test() {
    local concurrency=$1
    local requests=$((concurrency * 100))

    echo "--- Testing with concurrency: $concurrency ---"

    # Run Apache Bench test
    result=$(docker exec $CLIENT ab -n $requests -c $concurrency -t $DURATION \
        http://$VIP:$PORT/ 2>&1)

    # Extract metrics
    rps=$(echo "$result" | grep "Requests per second" | awk '{print $4}')
    mean_time=$(echo "$result" | grep "Time per request.*mean" | head -1 | awk '{print $4}')
    failed=$(echo "$result" | grep "Failed requests" | awk '{print $3}')

    echo "  Requests per second: $rps"
    echo "  Mean time per request: ${mean_time}ms"
    echo "  Failed requests: $failed"
    echo

    # Check backend distribution
    echo "  Backend distribution:"
    docker exec llb1 loxicmd get lb -o wide | grep "20.20.20.1" -A 3
    echo
}

# Reset counters before testing
echo "Resetting load balancer..."
docker exec llb1 loxicmd delete lb $VIP --tcp=$PORT
docker exec llb1 loxicmd create lb $VIP --select=hash --tcp=$PORT:8080 \
    --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1
sleep 5

# Run tests at different concurrency levels
for concurrent in "${CONCURRENT_CONNECTIONS[@]}"; do
    run_test $concurrent
    sleep 5
done

echo "=== Performance Test Complete ==="
```

### Expected Performance Baseline
```
Typical Performance (3 backends, hash-based):
Concurrency    Requests/sec    Mean Latency    Failed Requests
-----------    ------------    ------------    ---------------
1              500-800         1.2-2.0 ms      0
10             3,000-5,000     2.0-3.5 ms      0
50             10,000-15,000   3.5-5.0 ms      0
100            15,000-20,000   5.0-7.0 ms      0
200            18,000-22,000   9.0-12.0 ms     <1%

Backend Distribution:
31.31.31.1: 33% ± 3%
32.32.32.1: 33% ± 3%
33.33.33.1: 34% ± 3%
```

## Summary

The tcplbhash scenario demonstrates LoxiLB's hash-based load balancing algorithm, which provides deterministic session affinity for TCP connections. Key takeaways:

**Hash-Based Selection Benefits:**
- **Session Persistence**: Connections from same source consistently route to same backend
- **Stateful Application Support**: Ideal for applications requiring server-side session state
- **Deterministic Routing**: Predictable backend selection for debugging and troubleshooting
- **No External State**: Affinity achieved through algorithm, not shared storage

**Trade-offs:**
- **Distribution Sensitivity**: Requires varied source IPs/ports for even distribution
- **Pool Changes Impact**: Adding/removing backends changes hash distribution
- **NAT Limitations**: Multiple clients behind NAT may concentrate to single backend

**Best Practices:**
- Use hash-based selection for stateful applications
- Monitor backend distribution with varied traffic patterns
- Plan backend pool changes during low-traffic periods
- Consider round-robin for stateless applications with NAT upstream
- Implement health checks for automatic failover

**Next Steps:**
- Explore round-robin and least-connections algorithms for comparison
- Implement session persistence with external state store (Redis)
- Test with production traffic patterns
- Configure health checks and failover mechanisms
