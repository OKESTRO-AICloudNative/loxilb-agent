ref : https://github.com/loxilb-io/loxilb/tree/main/cicd/tcplbcps
## Network Topology Overview

The tcplbcps (TCP Load Balancer Connections Per Second) test environment creates a simple Docker-based performance testing setup to measure and compare TCP connection establishment performance (CPS - Connections Per Second) between LoxiLB and Linux IPVS. This scenario focuses on benchmarking connection handling capacity using the TCP_CRR (Connection Rate Request) test methodology.

![Network Topology](cicd-tcplbcps.mmd)

### Nodes and Their Functions:

- **llb1**: LoxiLB load balancer container (also used for IPVS testing)
- **l3h1**: Test client host running netperf benchmarks (10.10.10.1)
- **l3ep1**: Primary backend server running netserver (31.31.31.1)
- **l3ep2**: Secondary backend server (32.32.32.1) - configured but not used in current tests
- **l3ep3**: Tertiary backend server (33.33.33.1) - configured but not used in current tests

### IP Address Configuration:

#### Client Network (10.10.10.0/24):
- **l3h1**: 10.10.10.1 (test client)
- **llb1**: 10.10.10.254 (gateway)

#### Backend Networks:
- **l3ep1**: 31.31.31.1 (backend server, netserver on port 12865)
- **llb1-ep1 interface**: 31.31.31.254 (gateway)
- **l3ep2**: 32.32.32.1 (reserved backend)
- **llb1-ep2 interface**: 32.32.32.254 (gateway)
- **l3ep3**: 33.33.33.1 (reserved backend)
- **llb1-ep3 interface**: 33.33.33.254 (gateway)

#### Virtual Service IP:
- **VIP**: 20.20.20.1 (load balancer virtual IP for all 150 services)

### Load Balancer Configuration:

1. **LoxiLB Configuration (150 TCP Services):**
   - Virtual IP: 20.20.20.1
   - TCP Ports: 12865-13014 (150 consecutive ports)
   - Backend: 31.31.31.1:1 (single endpoint per service)
   - Configuration: Created via loxicmd CLI
   - Method: Round-robin load balancing

2. **IPVS Configuration (150 TCP Services):**
   - Virtual IP: 20.20.20.1/32 (assigned to loopback)
   - TCP Ports: 12865-13014 (150 consecutive ports)
   - Backend: 31.31.31.1:port (matching port forwarding)
   - Scheduler: Round-robin (-s rr)
   - Method: Masquerading (-m)

### Performance Testing Methodology:

1. **TCP_CRR (Connection Rate Request) Test:**
   - Protocol: TCP
   - Test Type: Connection establishment rate measurement
   - Concurrent Tests: 50 parallel netperf instances
   - Client IP: 10.10.10.1
   - Server VIP: 20.20.20.1
   - Port Range: 12866-12915 (50 ports from the 150 configured)
   - Duration: 15 seconds per test
   - Metric: Total connections per second (CPS)

2. **Test Flow:**
   - Each netperf instance creates rapid TCP connection open/close cycles
   - Measures how many complete connection cycles can be performed per second
   - Tests load balancer connection tracking and NAT performance
   - Stresses both control plane (connection setup) and data plane (packet processing)

---
## Test Scenarios

The test suite validates TCP connection establishment performance between LoxiLB and Linux IPVS:

### Test Case 1: LoxiLB CPS Performance Benchmark

- **Objective**: Measure LoxiLB's TCP connections per second (CPS) handling capacity
- **Setup**: 150 TCP load balancing rules configured via loxicmd
- **Validation**: Confirms connection establishment rate using netperf TCP_CRR test

### Detailed Procedure:

1. **Environment Preparation**:
   - Deploy Docker containers: llb1 (LoxiLB), l3h1 (client), l3ep1-3 (backends)
   - Configure L3 networking with proper routing
   - Start netserver on l3ep1 listening on port 12865

2. **LoxiLB Service Configuration**:
   - Execute `/root/llb_cfg_add.sh` on llb1 container
   - Creates 150 load balancing rules (ports 12865-13014)
   - Each rule maps VIP 20.20.20.1:port → backend 31.31.31.1:1
   ```bash
   for ((i=1,port=12865;i<=150;i++,port++))
   do
     loxicmd create lb 20.20.20.1 --tcp=$port:$port --endpoints=31.31.31.1:1
   done
   ```

3. **Performance Testing**:
   - Wait 5 seconds for configuration to stabilize
   - Execute netperf benchmark from l3h1: `./netperf.sh 50`
   - Spawns 50 parallel netperf TCP_CRR instances
   - Each instance tests connection establishment rate to different ports (12866-12915)
   - Test duration: 15 seconds per instance

4. **Metric Collection**:
   - Each netperf instance outputs connection rate (connections/sec)
   - Results are aggregated to calculate total CPS
   - Formula: `total_cps = sum(cps_per_instance)`

5. **Cleanup**:
   - Execute `/root/llb_cfg_del.sh` to remove all 150 load balancing rules
   - Prevents interference with subsequent IPVS test

### Result:

```
loxilb-cps perf
[Total CPS value displayed]
```

### Key Technical Points:

- This test validates LoxiLB's eBPF-based connection tracking performance
- Measures control plane (loxicmd API) and data plane (packet processing) efficiency
- 150 services configured to test scalability under load
- TCP_CRR specifically stresses connection establishment, not throughput
- Single backend endpoint simplifies testing to focus on load balancer performance

---
### Test Case 2: IPVS CPS Performance Benchmark

- **Objective**: Measure Linux IPVS CPS performance for comparison with LoxiLB
- **Setup**: 150 TCP IPVS virtual services configured via ipvsadm
- **Validation**: Confirms connection establishment rate using same netperf methodology

### Detailed Procedure:

1. **IPVS Preparation**:
   - Wait 20 seconds after LoxiLB cleanup to ensure clean state
   - Terminate any running loxilb processes
   - Clean existing TC filters from all interfaces
   - Assign VIP 20.20.20.1/32 to loopback interface

2. **IPVS Service Configuration**:
   - Execute `/root/ipvs_cfg_add.sh` on llb1 container
   - Creates 150 IPVS virtual services (ports 12865-13014)
   - Each rule maps VIP 20.20.20.1:port → backend 31.31.31.1:port
   ```bash
   for ((i=1,port=12865;i<=150;i++,port++))
   do
     ipvsadm -A -t 20.20.20.1:$port -s rr
     ipvsadm -a -t 20.20.20.1:$port -r 31.31.31.1:$port -m
   done
   ```

3. **Performance Testing**:
   - Wait 10 seconds for IPVS configuration to stabilize
   - Execute same netperf benchmark: `./netperf.sh 50`
   - Identical test parameters as LoxiLB test for fair comparison
   - 50 parallel TCP_CRR instances testing ports 12866-12915

4. **Metric Collection**:
   - Collect per-instance connection rates
   - Aggregate to calculate total IPVS CPS
   - Direct comparison with LoxiLB performance

5. **Cleanup**:
   - Wait 5 seconds after test completion
   - Execute `/root/ipvs_cfg_del.sh` to remove all IPVS rules
   - Delete VIP from loopback interface
   - Restart loxilb process for subsequent tests

### Result:

```
ipvs-cps perf
[Total CPS value displayed]
SCENARIO-tcplbcps [OK]
```

### Key Technical Points:

- This test validates Linux IPVS kernel module performance
- Uses masquerading mode (-m) for NAT-based load balancing
- Round-robin scheduler (-s rr) matches LoxiLB configuration
- Same test methodology ensures fair performance comparison
- IPVS represents mature, well-established Linux load balancing technology

---
### Test Case 3: Performance Comparison Analysis

- **Objective**: Compare LoxiLB and IPVS connection establishment performance
- **Setup**: Analyze results from Test Cases 1 and 2
- **Validation**: Understand performance characteristics and architectural differences

### Analysis Points:

1. **Architecture Comparison**:
   - **LoxiLB**: eBPF-based data plane with user-space control plane
   - **IPVS**: Kernel module with direct kernel integration
   - Both use connection tracking and NAT for load balancing

2. **Configuration Overhead**:
   - **LoxiLB**: REST API and loxicmd CLI configuration
   - **IPVS**: Direct ipvsadm system calls
   - Configuration time impacts test preparation but not runtime performance

3. **Connection Handling**:
   - **TCP_CRR Test**: Rapid connection open/close cycles
   - Stresses connection table management and state cleanup
   - Tests connection tracking scalability (150 services × connection rate)

4. **Performance Factors**:
   - eBPF program efficiency (LoxiLB)
   - Kernel netfilter integration (IPVS)
   - Memory allocation for connection tracking
   - CPU scheduling and context switching
   - NAT translation overhead

5. **Scalability Considerations**:
   - 150 concurrent services test configuration scalability
   - 50 parallel netperf instances test concurrent connection handling
   - Real-world workloads often have fewer services but higher connection rates

### Key Metrics to Compare:

- **Total CPS**: Aggregate connections per second across all instances
- **Consistency**: Variance across parallel test instances
- **Resource Usage**: CPU and memory consumption during tests
- **Latency**: Connection establishment time (implicit in CPS)

### Expected Performance Characteristics:

- **IPVS**: Mature, optimized kernel implementation with predictable performance
- **LoxiLB**: eBPF-based implementation with potential for optimization and flexibility
- Both should handle thousands of connections per second efficiently
- Performance differences highlight architectural trade-offs between kernel modules and eBPF

---
## Special Integration Features

### 1. Performance Testing Methodology

The tcplbcps scenario demonstrates systematic performance benchmarking:

- **Netperf TCP_CRR**: Industry-standard connection rate testing tool
- **Parallel Execution**: 50 concurrent instances simulate realistic load
- **Automated Aggregation**: Script-based result collection and summation
- **Controlled Environment**: Docker containers ensure reproducible testing

### 2. Direct Performance Comparison

This scenario uniquely provides head-to-head comparison:

- **Identical Test Parameters**: Same VIP, ports, backend, and client configuration
- **Sequential Testing**: Clean separation between LoxiLB and IPVS tests prevents interference
- **Same Hardware**: Both tests run on same physical/virtual infrastructure
- **Objective Metrics**: Quantitative CPS measurements enable direct comparison

### 3. Multi-Service Scalability Testing

Testing 150 concurrent services validates:

- **Configuration Scalability**: Can control plane handle bulk service creation?
- **Data Plane Efficiency**: Does connection tracking performance degrade with many services?
- **Memory Management**: Are resources properly allocated and released?
- **State Management**: Can load balancer maintain state for 150 × connection_rate concurrent connections?

### 4. Clean State Management

Proper cleanup between tests ensures accuracy:

- **Service Deletion**: All LoxiLB rules removed before IPVS testing
- **Process Management**: loxilb terminated before IPVS, restarted after
- **Network Cleanup**: TC filters and IP addresses properly removed
- **Timing**: Adequate wait times prevent race conditions

---
## Configuration Customization Guide

### Adjusting Test Scale

**Modify Number of Services:**

Edit `llb_cfg_add.sh` and `ipvs_cfg_add.sh`:
```bash
# Change from 150 to desired number of services
for ((i=1,port=12865;i<=100;i++,port++))  # 100 services instead of 150
do
  loxicmd create lb 20.20.20.1 --tcp=$port:$port --endpoints=31.31.31.1:1
done
```

**Modify Parallel Test Instances:**

Edit `validation.sh` to change netperf concurrency:
```bash
# Change from 50 to desired concurrent instances
$hexec l3h1 ./netperf.sh 30  # 30 parallel instances instead of 50
```

**Adjust Port Range:**

Edit `netperf.sh` to modify tested port range:
```bash
# Test ports 12866-12895 (30 ports)
for ((i=1,port=12866;i<=30;i++,port++))
do
    netperf -L 10.10.10.1 -H 20.20.20.1 -t TCP_CRR -- -P ,$port > perf$i &
done
```

### Backend Configuration

**Add Multiple Endpoints:**

Modify `llb_cfg_add.sh` for load balancing across multiple backends:
```bash
# Round-robin across three backends
loxicmd create lb 20.20.20.1 --tcp=$port:$port \
  --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1
```

**Start Netserver on Additional Backends:**

Edit `config.sh` to activate l3ep2 and l3ep3:
```bash
$hexec l3ep1 netserver -4 -p 12865
$hexec l3ep2 netserver -4 -p 12865
$hexec l3ep3 netserver -4 -p 12865
```

### Test Duration and Timing

**Modify Netperf Test Duration:**

Edit `netperf.sh` to adjust test length:
```bash
# Change sleep duration (default 15 seconds)
sleep 30  # Longer test for more stable results

# Or use explicit netperf duration
netperf -L 10.10.10.1 -H 20.20.20.1 -t TCP_CRR -l 30 -- -P ,$port > perf$i &
```

**Adjust Stabilization Waits:**

Edit `validation.sh` for different settling times:
```bash
$dexec llb1 /root/llb_cfg_add.sh
sleep 10  # Increase from 5 to 10 seconds for complex configurations
echo "loxilb-cps perf"
```

### Load Balancing Algorithm

**Change LoxiLB Selection Policy:**

While not exposed in this scenario, LoxiLB supports multiple algorithms:
```bash
# Example: Add --select roundrobin to loxicmd (if supported in API)
loxicmd create lb 20.20.20.1 --tcp=$port:$port \
  --endpoints=31.31.31.1:1 --select=roundrobin
```

**Change IPVS Scheduler:**

Edit `ipvs_cfg_add.sh` to use different scheduler:
```bash
# Change from rr (round-robin) to other schedulers
ipvsadm -A -t 20.20.20.1:$port -s wrr  # Weighted round-robin
ipvsadm -A -t 20.20.20.1:$port -s lc   # Least connection
ipvsadm -A -t 20.20.20.1:$port -s wlc  # Weighted least connection
```

### Network Configuration

**Modify IP Addressing:**

Edit `config.sh` to change network topology:
```bash
# Change client network to 192.168.1.0/24
config_docker_host --host1 l3h1 --host2 llb1 --ptype phy \
  --addr 192.168.1.1/24 --gw 192.168.1.254

# Update VIP in service configuration scripts accordingly
```

**Add Network Isolation:**

Implement VLAN or network namespace separation for more realistic testing.

---
## Troubleshooting

### Common Issues and Solutions

**Issue 1: Netperf Results Show Zero CPS**

**Symptoms:**
- Netperf completes but total CPS is 0 or very low
- Test appears to run but no connections established

**Debug Steps:**
```bash
# Verify netserver is running on backend
docker exec -it l3ep1 ps aux | grep netserver

# Check if VIP is configured
docker exec -it llb1 ip addr show | grep 20.20.20.1

# Verify LoxiLB rules are created
docker exec -it llb1 loxicmd get lb

# Test basic connectivity
docker exec -it l3h1 ping -c 3 20.20.20.1
docker exec -it l3h1 telnet 20.20.20.1 12865
```

**Solutions:**
- Ensure netserver started before LoxiLB configuration
- Verify VIP 20.20.20.1 is assigned (for IPVS) or routable (for LoxiLB)
- Check that load balancing rules are properly created
- Increase wait time after configuration before testing

---

**Issue 2: IPVS Test Interferes with LoxiLB**

**Symptoms:**
- IPVS test shows errors or unexpected performance
- LoxiLB rules still present during IPVS testing

**Debug Steps:**
```bash
# Verify LoxiLB rules are deleted
docker exec -it llb1 loxicmd get lb

# Check if loxilb process is still running
docker exec -it llb1 ps aux | grep loxilb

# Verify TC filters are cleaned
docker exec -it llb1 tc filter show
```

**Solutions:**
- Ensure `llb_cfg_del.sh` runs successfully
- Add explicit verification in validation script:
  ```bash
  $dexec llb1 /root/llb_cfg_del.sh
  sleep 5
  # Verify cleanup
  $dexec llb1 loxicmd get lb | grep -q "20.20.20.1" && echo "ERROR: Rules not deleted"
  ```
- Increase wait time between tests (change `sleep 20` to `sleep 30`)

---

**Issue 3: Inconsistent Performance Results**

**Symptoms:**
- Large variance between test runs
- Some netperf instances fail or timeout

**Debug Steps:**
```bash
# Check system load during test
docker exec -it llb1 top -b -n 1

# Verify no resource constraints
docker stats llb1 l3h1 l3ep1

# Check for network drops
docker exec -it llb1 ip -s link

# Examine individual netperf result files
docker exec -it l3h1 cat perf1 perf2 perf3
```

**Solutions:**
- Reduce concurrent netperf instances (e.g., from 50 to 30)
- Increase test duration for more stable averages
- Ensure system has sufficient CPU and memory resources
- Run multiple iterations and average results
- Check for other processes consuming resources

---

**Issue 4: Port Conflicts or Out of Range**

**Symptoms:**
- Services fail to bind to ports
- Netperf cannot connect to some ports

**Debug Steps:**
```bash
# Check which ports are in use
docker exec -it l3ep1 netstat -tuln | grep 1286

# Verify port range in scripts matches
grep "port=" llb_cfg_add.sh ipvs_cfg_add.sh netperf.sh

# Test individual port manually
docker exec -it l3h1 nc -zv 20.20.20.1 12865
```

**Solutions:**
- Ensure netserver is listening on base port (12865)
- Verify port range consistency across all scripts
- Check that netserver can handle multiple connections
- Ensure no other services are using the port range

---

**Issue 5: Docker Container Networking Issues**

**Symptoms:**
- Containers cannot reach each other
- Routing failures between networks

**Debug Steps:**
```bash
# Verify container connections
docker network inspect bridge

# Check routing tables
docker exec -it llb1 ip route
docker exec -it l3h1 ip route

# Test connectivity between containers
docker exec -it l3h1 ping -c 3 10.10.10.254
docker exec -it l3h1 ping -c 3 31.31.31.1
```

**Solutions:**
- Re-run `config.sh` to recreate network configuration
- Verify all `connect_docker_hosts` commands succeeded
- Check that gateways are properly configured
- Ensure IP forwarding is enabled in llb1:
  ```bash
  docker exec -it llb1 sysctl net.ipv4.ip_forward
  docker exec -it llb1 sysctl -w net.ipv4.ip_forward=1
  ```

---

**Issue 6: Performance Degradation Over Time**

**Symptoms:**
- First test shows good performance, subsequent tests degrade
- Connection table exhaustion or memory leaks

**Debug Steps:**
```bash
# Check connection tracking table
docker exec -it llb1 cat /proc/net/nf_conntrack | wc -l

# Monitor memory usage
docker exec -it llb1 free -m

# Check for stale connections
docker exec -it llb1 conntrack -L | grep 20.20.20.1
```

**Solutions:**
- Increase connection tracking table size:
  ```bash
  docker exec -it llb1 sysctl -w net.netfilter.nf_conntrack_max=131072
  ```
- Add explicit connection cleanup between tests
- Restart containers between test runs for clean state
- Use `rmconfig.sh` and re-run `config.sh` for fresh environment

---

**Issue 7: Netperf Script Fails to Aggregate Results**

**Symptoms:**
- Script completes but shows syntax errors
- Total calculation fails with "invalid arithmetic operator"

**Debug Steps:**
```bash
# Check individual result files
docker exec -it l3h1 ls -la perf*
docker exec -it l3h1 cat perf1

# Verify bc (calculator) is installed
docker exec -it l3h1 which bc

# Test manual calculation
docker exec -it l3h1 sh -c 'echo "100 + 200" | bc'
```

**Solutions:**
- Ensure `bc` utility is installed in l3h1 container
- Verify netperf output format hasn't changed
- Add error handling to netperf.sh:
  ```bash
  a=$(awk '/per sec/{getline;getline; print}' perf$i | xargs | cut -d ' ' -f 6)
  if [ -z "$a" ]; then a=0; fi  # Handle empty results
  total=$(echo "$total + $a" | bc)
  ```

---

### Debug Commands Reference

**LoxiLB Status:**
```bash
# Check LoxiLB service status
docker exec -it llb1 loxicmd get lb

# View connection tracking
docker exec -it llb1 loxicmd get conntrack

# Check LoxiLB logs
docker logs llb1

# Verify eBPF programs loaded
docker exec -it llb1 bpftool prog list
```

**IPVS Status:**
```bash
# List IPVS services
docker exec -it llb1 ipvsadm -L -n

# Show connection statistics
docker exec -it llb1 ipvsadm -L -n --stats

# View real-time connections
docker exec -it llb1 ipvsadm -L -n --rate
```

**Network Verification:**
```bash
# Test path from client to VIP
docker exec -it l3h1 traceroute 20.20.20.1

# Capture traffic for analysis
docker exec -it llb1 tcpdump -i any -n host 20.20.20.1 -c 100

# Monitor real-time connections
docker exec -it llb1 watch -n 1 'ss -ant | grep 20.20.20.1'
```

**Performance Analysis:**
```bash
# CPU usage per container
docker stats --no-stream llb1 l3h1 l3ep1

# System resource limits
docker exec -it llb1 ulimit -a

# Check for packet drops
docker exec -it llb1 netstat -s | grep -i drop
```

---
## APPENDIX

### A. Configuration File Examples

**llb_cfg_add.sh - LoxiLB Service Configuration**
```bash
#!/bin/bash

# Creates 150 load balancing rules for CPS testing
# VIP: 20.20.20.1, Ports: 12865-13014
# Backend: 31.31.31.1:1 (single endpoint)

for ((i=1,port=12865;i<=150;i++,port++))
do
  loxicmd create lb 20.20.20.1 --tcp=$port:$port --endpoints=31.31.31.1:1 >> /dev/null
done
```

**ipvs_cfg_add.sh - IPVS Service Configuration**
```bash
#!/bin/bash

# Stop LoxiLB to prevent interference
pkill -9 loxilb

# Clean TC filters from all interfaces
for iface in $(ifconfig | cut -d ' ' -f1| tr ':' '\n' | awk NF)
do
  tc filter del dev $iface ingress >> /dev/null 2>&1;
done

# Assign VIP to loopback
ip addr add 20.20.20.1/32 dev lo

# Create 150 IPVS virtual services
# Scheduler: round-robin (-s rr)
# Method: masquerading (-m)
for ((i=1,port=12865;i<=150;i++,port++))
do
  ipvsadm -A -t 20.20.20.1:$port -s rr
  ipvsadm -a -t 20.20.20.1:$port -r 31.31.31.1:$port -m
done
```

**netperf.sh - Performance Test Script**
```bash
#!/bin/bash
count=$1  # Number of parallel netperf instances

# Launch parallel TCP_CRR tests
for ((i=1,port=12866;i<=count;i++,port++))
do
    # TCP_CRR: Connection Rate Request test
    # Measures connection establishment performance
    netperf -L 10.10.10.1 -H 20.20.20.1 -t TCP_CRR -- -P ,$port > perf$i &
done

# Wait for tests to complete
sleep 15

# Aggregate results from all instances
total=0
for ((i=1;i<=count;i++))
do
 # Extract CPS from netperf output
 a=`awk '/per sec/{getline;getline; print}' perf$i | xargs | cut -d ' ' -f 6`
 total=`echo "$total + $a" | bc`
done

# Display total CPS
echo $total

# Cleanup result files
rm -fr perf*
```

### B. Test Execution Flow

**Complete Test Sequence:**
```
1. Environment Setup (config.sh)
   ├─ Create Docker containers (llb1, l3h1, l3ep1-3)
   ├─ Configure L3 networking
   ├─ Start netserver on l3ep1:12865
   └─ Copy test scripts to llb1

2. LoxiLB Performance Test
   ├─ Execute llb_cfg_add.sh (create 150 services)
   ├─ Wait 5 seconds for stabilization
   ├─ Run netperf.sh 50 (50 parallel CPS tests)
   ├─ Collect and display total CPS
   └─ Execute llb_cfg_del.sh (cleanup)

3. IPVS Performance Test
   ├─ Wait 20 seconds for clean state
   ├─ Execute ipvs_cfg_add.sh (create 150 IPVS rules)
   ├─ Wait 10 seconds for stabilization
   ├─ Run netperf.sh 50 (same CPS test)
   ├─ Collect and display total CPS
   └─ Execute ipvs_cfg_del.sh (cleanup)

4. Environment Cleanup (rmconfig.sh)
   ├─ Disconnect all Docker networks
   └─ Delete all containers
```

### C. Performance Metrics Interpretation

**TCP_CRR Metrics:**
- **Connections Per Second (CPS)**: Primary metric showing connection establishment rate
- **Higher CPS**: Better performance in handling rapid connection cycles
- **Lower CPS**: Potential bottlenecks in connection tracking, NAT, or state management

**Factors Affecting CPS:**
- Load balancer architecture (eBPF vs kernel module)
- Connection table management efficiency
- NAT translation overhead
- CPU and memory resources
- Number of concurrent services
- Backend response time

**Typical Performance Ranges:**
- **Modern Load Balancers**: 10,000 - 100,000+ CPS depending on hardware
- **IPVS on Standard Hardware**: 20,000 - 50,000 CPS typical
- **LoxiLB eBPF**: Performance varies by implementation and optimization

### D. Network Topology Details

**Physical Layer:**
```
l3h1 (Client)
  └─ eth0: 10.10.10.1/24 → llb1:10.10.10.254

llb1 (Load Balancer)
  ├─ eth0: 10.10.10.254/24 → l3h1
  ├─ eth1: 31.31.31.254/24 → l3ep1
  ├─ eth2: 32.32.32.254/24 → l3ep2
  └─ eth3: 33.33.33.254/24 → l3ep3

l3ep1 (Primary Backend)
  └─ eth0: 31.31.31.1/24 → llb1

l3ep2 (Reserved Backend)
  └─ eth0: 32.32.32.1/24 → llb1

l3ep3 (Reserved Backend)
  └─ eth0: 33.33.33.1/24 → llb1
```

**Logical Service Layer:**
```
VIP: 20.20.20.1
  ├─ TCP 12865 → 31.31.31.1:1
  ├─ TCP 12866 → 31.31.31.1:1
  ├─ ...
  └─ TCP 13014 → 31.31.31.1:1
     (150 total services)
```

### E. Related Test Scenarios

For additional load balancer testing scenarios, see:
- `tcplb/` - Basic TCP load balancing functionality
- `udplb/` - UDP load balancing performance
- `iperf3lb/` - Throughput testing with iperf3
- `tcpkali/` - Alternative TCP performance testing
- `tcpsctpperf/` - Combined TCP and SCTP performance benchmarks

Each scenario focuses on different performance aspects and testing methodologies.
