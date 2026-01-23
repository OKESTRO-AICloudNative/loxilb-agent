# LoxiLB TCP Load Balancing - Configuration Guide

## Overview

This guide demonstrates basic TCP load balancing using LoxiLB in a Docker-based environment. This configuration provides fundamental load balancing capabilities for TCP services across multiple backend servers with simple round-robin distribution.

**Use Case**: Basic TCP load balancing for development and testing
**Complexity Level**: Simple
**Deployment Time**: 5-10 minutes
**Prerequisites**: Docker installed

### Key Features Demonstrated

- Basic TCP load balancing across 3 backend endpoints
- Multiple virtual IP (VIP) configurations
- Round-robin load distribution
- Port range load balancing
- Docker container-based deployment

## Network Topology

```
                    ┌─────────────────┐
                    │   Client Host   │
                    │   (l3h1)        │
                    │  10.10.10.1/24  │
                    └────────┬────────┘
                             │
                             │ eth0
                    ┌────────▼────────┐
                    │   LoxiLB        │
                    │   (llb1)        │
                    │ 10.10.10.254/24 │
                    │                 │
                    │ VIPs:           │
                    │ - 20.20.20.1    │
                    │ - 20.20.20.2    │
                    │ - 10.10.10.254  │
                    │ - 10.10.10.3    │
                    └────┬──┬──┬──────┘
                         │  │  │
          ┌──────────────┘  │  └──────────────┐
          │                 │                 │
     ┌────▼────┐      ┌─────▼────┐      ┌────▼────┐
     │Endpoint1│      │Endpoint2 │      │Endpoint3│
     │ (l3ep1) │      │ (l3ep2)  │      │ (l3ep3) │
     │31.31.31.1│     │32.32.32.1│      │33.33.33.1│
     │:8080     │      │:8080     │      │:8080     │
     └──────────┘      └──────────┘      └──────────┘
```

### Node Functions

| Node | Role | IP Address | Purpose |
|------|------|------------|---------|
| **l3h1** | Test Client | 10.10.10.1/24 | Simulates external client traffic |
| **llb1** | Load Balancer | 10.10.10.254/24 | LoxiLB instance for traffic distribution |
| **l3ep1** | Backend Server 1 | 31.31.31.1/24 | TCP service endpoint (server1) |
| **l3ep2** | Backend Server 2 | 32.32.32.1/24 | TCP service endpoint (server2) |
| **l3ep3** | Backend Server 3 | 33.33.33.1/24 | TCP service endpoint (server3) |

### IP Address Configuration

#### Management Network (10.10.10.0/24)
- **Client**: 10.10.10.1 (gateway: 10.10.10.254)
- **LoxiLB**: 10.10.10.254 (primary interface)
- **LoxiLB Loopback**: 10.10.10.3/32 (additional VIP)

#### Backend Networks
- **Endpoint 1 Network**: 31.31.31.0/24
  - l3ep1: 31.31.31.1 (gateway: 31.31.31.254)
  - llb1: 31.31.31.254

- **Endpoint 2 Network**: 32.32.32.0/24
  - l3ep2: 32.32.32.1 (gateway: 32.32.32.254)
  - llb1: 32.32.32.254

- **Endpoint 3 Network**: 33.33.33.0/24
  - l3ep3: 33.33.33.1 (gateway: 33.33.33.254)
  - llb1: 33.33.33.254

### Service Configuration

This scenario demonstrates four different load balancing configurations:

| Service VIP | Port | Protocol | Backend Endpoints | Purpose |
|-------------|------|----------|-------------------|---------|
| 20.20.20.1 | 2020 | TCP | 31.31.31.1:8080, 32.32.32.1:8080, 33.33.33.1:8080 | Basic VIP load balancing |
| 10.10.10.254 | 2020 | TCP | 31.31.31.1:8080, 32.32.32.1:8080, 33.33.33.1:8080 | Gateway IP load balancing |
| 10.10.10.3 | 2020 | TCP | 31.31.31.1:8080, 32.32.32.1:8080, 33.33.33.1:8080 | Loopback IP load balancing |
| 20.20.20.2 | 1000-2000 | TCP | 31.31.31.1:8080, 32.32.32.1:8080, 33.33.33.1:8080 | Port range load balancing |

---

## Prerequisites

### System Requirements

- **Operating System**: Ubuntu 20.04/22.04, or any Linux with Docker support
- **Docker**: Version 20.10 or later
- **CPU**: 2 cores (minimum)
- **Memory**: 4 GB (minimum)
- **Network**: Internet connectivity for Docker image downloads

### Software Installation

#### Install Docker

```bash
# Update package index
sudo apt update

# Install Docker dependencies
sudo apt install -y apt-transport-https ca-certificates curl software-properties-common

# Add Docker GPG key
curl -fsSL https://download.docker.com/linux/ubuntu/gpg | sudo apt-key add -

# Add Docker repository
sudo add-apt-repository "deb [arch=amd64] https://download.docker.com/linux/ubuntu $(lsb_release -cs) stable"

# Install Docker
sudo apt update
sudo apt install -y docker-ce docker-ce-cli containerd.io

# Start and enable Docker service
sudo systemctl start docker
sudo systemctl enable docker

# Add current user to docker group (optional, for non-root access)
sudo usermod -aG docker $USER
newgrp docker

# Verify Docker installation
docker --version
docker run hello-world
```

---

## Configuration Procedures

### Step 1: Download Configuration Scripts

Clone the LoxiLB repository and navigate to the test scenario:

```bash
# Clone repository
git clone https://github.com/loxilb-io/loxilb.git
cd loxilb/cicd/tcplb

# Verify required files
ls -la
# Expected files:
# - config.sh       (environment setup)
# - validation.sh   (testing script)
# - rmconfig.sh     (cleanup script)
# - ../common.sh    (shared functions)
```

### Step 2: Deploy Infrastructure

The configuration script automates the entire deployment process:

```bash
# Make scripts executable
chmod +x config.sh validation.sh rmconfig.sh

# Run deployment script
./config.sh
```

#### What config.sh Does

The deployment script performs the following operations:

1. **Creates Docker Containers** (spawn_docker_host):
   - 1x LoxiLB container (llb1)
   - 1x Client container (l3h1)
   - 3x Backend endpoint containers (l3ep1, l3ep2, l3ep3)

2. **Establishes Network Connectivity** (connect_docker_hosts):
   - Creates veth pairs between containers
   - Links client to load balancer
   - Links load balancer to all backends

3. **Configures IP Addresses** (config_docker_host):
   - Assigns IP addresses to all interfaces
   - Sets default gateways
   - Configures routing tables

4. **Creates Load Balancer Rules** (create_lb_rule):
   - Defines 4 VIP services
   - Maps VIPs to backend endpoints
   - Configures weight distribution (equal weight: 1:1:1)

**Expected Output**:

```
#########################################
Spawning all hosts
#########################################
Creating container llb1
Creating container l3h1
Creating container l3ep1
Creating container l3ep2
Creating container l3ep3

#########################################
Connecting and configuring hosts
#########################################
Connecting l3h1 to llb1
Connecting l3ep1 to llb1
Connecting l3ep2 to llb1
Connecting l3ep3 to llb1
Configuring IP addresses...
Creating load balancer rules...
```

### Step 3: Verify Deployment

#### Check Container Status

```bash
# List all Docker containers
docker ps --format "table {{.Names}}\t{{.Status}}\t{{.Ports}}"

# Expected output:
# NAMES    STATUS              PORTS
# llb1     Up About a minute
# l3h1     Up About a minute
# l3ep1    Up About a minute
# l3ep2    Up About a minute
# l3ep3    Up About a minute
```

#### Verify Network Configuration

```bash
# Check LoxiLB container networking
docker exec llb1 ip addr show

# Check client connectivity to LoxiLB
docker exec l3h1 ping -c 3 10.10.10.254

# Check LoxiLB connectivity to endpoints
docker exec llb1 ping -c 3 31.31.31.1
docker exec llb1 ping -c 3 32.32.32.1
docker exec llb1 ping -c 3 33.33.33.1
```

#### Verify Load Balancer Rules

```bash
# Enter LoxiLB container
docker exec -it llb1 bash

# Check load balancer rules (using loxicmd)
loxicmd get lb -o wide

# Expected output shows 4 VIP rules:
# |     EXT IP     | SEC IPS | PORT  | PROTO |         BACKENDS         | MODE  |
# |----------------|---------|-------|-------|--------------------------|-------|
# | 20.20.20.1     | []      | 2020  | tcp   | 31.31.31.1:8080:1        | nat   |
# |                |         |       |       | 32.32.32.1:8080:1        |       |
# |                |         |       |       | 33.33.33.1:8080:1        |       |
# | 10.10.10.254   | []      | 2020  | tcp   | 31.31.31.1:8080:1        | nat   |
# |                |         |       |       | 32.32.32.1:8080:1        |       |
# |                |         |       |       | 33.33.33.1:8080:1        |       |
# | 10.10.10.3     | []      | 2020  | tcp   | 31.31.31.1:8080:1        | nat   |
# |                |         |       |       | 32.32.32.1:8080:1        |       |
# |                |         |       |       | 33.33.33.1:8080:1        |       |
# | 20.20.20.2     | []      | 1000- | tcp   | 31.31.31.1:8080:1        | nat   |
# |                |         | 2000  |       | 32.32.32.1:8080:1        |       |
# |                |         |       |       | 33.33.33.1:8080:1        |       |

# Check endpoint status
loxicmd get ep

# Exit container
exit
```

---

## Verification Steps

### Automated Testing

The scenario includes a comprehensive validation script:

```bash
# Run validation script
./validation.sh

# Expected output:
# SCENARIO-tcplb
# Waiting for server1(31.31.31.1)
# server1 UP
# Waiting for server2(32.32.32.1)
# server2 UP
# Waiting for server3(33.33.33.1)
# server3 UP
# Testing Service IP: 10.10.10.254
# server1
# server2
# server3
# [... repeated 4 times for round-robin verification ...]
# SCENARIO-tcplb with 10.10.10.254 [OK]
# Testing Service IP: 20.20.20.1
# [... similar output ...]
# SCENARIO-tcplb with 20.20.20.1 [OK]
# Testing Service IP: 10.10.10.3
# SCENARIO-tcplb with 10.10.10.3 [OK]
# Testing Service IP: 20.20.20.2
# SCENARIO-tcplb with 20.20.20.2 [OK]
```

### Manual Testing

#### Test Service VIP 20.20.20.1:2020

```bash
# Test connectivity from client to service VIP
docker exec l3h1 curl --max-time 10 -s 20.20.20.1:2020

# Expected responses (rotating between):
# server1
# server2
# server3

# Run multiple requests to verify round-robin
for i in {1..9}; do
  echo "Request $i: $(docker exec l3h1 curl --max-time 10 -s 20.20.20.1:2020)"
done

# Expected output shows rotation:
# Request 1: server1
# Request 2: server2
# Request 3: server3
# Request 4: server1
# Request 5: server2
# Request 6: server3
# ... (pattern repeats)
```

#### Test Gateway IP Load Balancing (10.10.10.254:2020)

```bash
# Test using gateway IP as VIP
docker exec l3h1 curl --max-time 10 -s 10.10.10.254:2020

# Verify round-robin distribution
for i in {1..6}; do
  docker exec l3h1 curl --max-time 10 -s 10.10.10.254:2020
done
```

#### Test Loopback IP Load Balancing (10.10.10.3:2020)

```bash
# Test using loopback IP as VIP
docker exec l3h1 curl --max-time 10 -s 10.10.10.3:2020

# Verify distribution
for i in {1..6}; do
  docker exec l3h1 curl --max-time 10 -s 10.10.10.3:2020
done
```

#### Test Port Range Load Balancing (20.20.20.2:1000-2000)

```bash
# Test various ports in the range
for port in 1000 1111 1500 1999 2000; do
  echo "Testing port $port:"
  docker exec l3h1 curl --max-time 10 -s 20.20.20.2:$port
done

# Expected: All ports in range should load balance to backends
```

#### Verify Direct Backend Access

```bash
# Test direct access to backends (bypassing load balancer)
docker exec l3h1 curl --max-time 10 -s 31.31.31.1:8080  # server1
docker exec l3h1 curl --max-time 10 -s 32.32.32.1:8080  # server2
docker exec l3h1 curl --max-time 10 -s 33.33.33.1:8080  # server3

# All should respond with their respective server names
```

---

## Troubleshooting

### Common Issues and Solutions

#### Issue 1: Containers Fail to Start

**Symptoms**:
```
Error: Container llb1 failed to start
```

**Diagnosis**:
```bash
# Check Docker daemon status
sudo systemctl status docker

# Check Docker logs
sudo journalctl -u docker -n 50

# Verify available resources
docker info
```

**Solution**:
```bash
# Restart Docker daemon
sudo systemctl restart docker

# Clean up stopped containers
docker container prune -f

# Retry deployment
./config.sh
```

#### Issue 2: Network Connectivity Failures

**Symptoms**:
```
ping: connect: Network is unreachable
curl: (7) Failed to connect to 20.20.20.1 port 2020: No route to host
```

**Diagnosis**:
```bash
# Check container networking
docker exec llb1 ip route show
docker exec l3h1 ip route show

# Verify veth pairs
docker exec llb1 ip link show

# Check IP addresses
docker exec llb1 ip addr show
docker exec l3h1 ip addr show
```

**Solution**:
```bash
# Clean up and redeploy
./rmconfig.sh
sleep 5
./config.sh

# Manually verify connectivity step by step
docker exec l3h1 ping -c 3 10.10.10.254
docker exec llb1 ping -c 3 31.31.31.1
```

#### Issue 3: Load Balancer Rules Not Working

**Symptoms**:
```
curl: (52) Empty reply from server
Services accessible directly but not through VIP
```

**Diagnosis**:
```bash
# Check LoxiLB status
docker exec llb1 loxicmd get lb -o wide

# Verify endpoints are healthy
docker exec llb1 loxicmd get ep

# Check backend servers are running
docker exec l3ep1 ps aux | grep node
docker exec l3ep2 ps aux | grep node
docker exec l3ep3 ps aux | grep node
```

**Solution**:
```bash
# Restart backend servers inside containers
docker exec l3ep1 pkill -9 node
docker exec l3ep2 pkill -9 node
docker exec l3ep3 pkill -9 node

# Restart servers manually
docker exec -d l3ep1 node /root/loxilb-io/loxilb/cicd/common/tcp_server.js server1
docker exec -d l3ep2 node /root/loxilb-io/loxilb/cicd/common/tcp_server.js server2
docker exec -d l3ep3 node /root/loxilb-io/loxilb/cicd/common/tcp_server.js server3

# Wait and test again
sleep 5
docker exec l3h1 curl -s 20.20.20.1:2020
```

#### Issue 4: Round-Robin Distribution Not Working

**Symptoms**:
```
All requests go to same backend
No distribution across endpoints
```

**Diagnosis**:
```bash
# Check endpoint weights
docker exec llb1 loxicmd get lb -o wide

# Verify all endpoints are alive
docker exec llb1 loxicmd get ep

# Check connection tracking
docker exec llb1 loxicmd get ct
```

**Solution**:
```bash
# Clear connection tracking (forces new distribution)
docker exec llb1 loxicmd delete ct --all

# Verify weights are equal (1:1:1)
docker exec llb1 loxicmd get lb -o wide

# Test from fresh client connection
./validation.sh
```

### Debug Commands

```bash
# Enable detailed logging in LoxiLB
docker exec llb1 loxicmd set log --level debug

# Monitor live traffic
docker exec llb1 tcpdump -i any -n port 2020 or port 8080

# Check eBPF maps (advanced)
docker exec llb1 bpftool map dump

# Restart LoxiLB container (preserves configuration)
docker restart llb1
sleep 10
docker exec llb1 loxicmd get lb
```

---

## Advanced Configuration

### Customizing Backend Weights

To modify the distribution weight across backends:

```bash
# Enter LoxiLB container
docker exec -it llb1 bash

# Delete existing rule
loxicmd delete lb 20.20.20.1 --tcp=2020:0

# Create new rule with custom weights (2:1:1 ratio)
loxicmd create lb 20.20.20.1 --tcp=2020:8080 \
  --endpoints=31.31.31.1:2,32.32.32.1:1,33.33.33.1:1

# Verify new weights
loxicmd get lb -o wide

# Exit
exit
```

### Adding Health Checks

```bash
# Create rule with health check
docker exec llb1 loxicmd create lb 20.20.20.3 --tcp=3030:8080 \
  --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1 \
  --monitor=yes --probe-type=http --probe-port=8080 --probe-req="/"

# Verify health check status
docker exec llb1 loxicmd get ep
```

### Configuring Session Persistence

```bash
# Create rule with client IP-based persistence
docker exec llb1 loxicmd create lb 20.20.20.4 --tcp=4040:8080 \
  --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1 \
  --persist=yes --persist-timeout=600

# Test persistence (same client should always hit same backend)
for i in {1..10}; do
  docker exec l3h1 curl -s 20.20.20.4:4040
done
```

---

## Cleanup Procedures

### Complete Cleanup

```bash
# Run cleanup script
./rmconfig.sh

# Verify all containers are removed
docker ps -a | grep -E "(llb1|l3h1|l3ep)"

# Expected: No output (all containers removed)
```

### Manual Cleanup (if script fails)

```bash
# Stop all test containers
docker stop llb1 l3h1 l3ep1 l3ep2 l3ep3

# Remove all test containers
docker rm -f llb1 l3h1 l3ep1 l3ep2 l3ep3

# Clean up networks
docker network prune -f

# Verify cleanup
docker ps -a
```

---

## Configuration Files Reference

### common.sh Helper Functions

The scenario uses shared functions from `../common.sh`:

#### spawn_docker_host()
**Purpose**: Creates Docker containers with specified type and name
**Usage**: `spawn_docker_host --dock-type <type> --dock-name <name>`
**Types**:
- `loxilb` - LoxiLB load balancer container
- `host` - Generic host/client container

**Example**:
```bash
spawn_docker_host --dock-type loxilb --dock-name llb1
spawn_docker_host --dock-type host --dock-name l3h1
```

#### connect_docker_hosts()
**Purpose**: Creates veth pair connection between two containers
**Usage**: `connect_docker_hosts <container1> <container2>`

**Example**:
```bash
connect_docker_hosts l3h1 llb1  # Connects client to load balancer
```

#### config_docker_host()
**Purpose**: Configures IP address and routing on container interface
**Usage**: `config_docker_host --host1 <name1> --host2 <name2> --ptype <type> --addr <ip/mask> [--gw <gateway>]`

**Parameters**:
- `--host1`: First container name
- `--host2`: Second container name
- `--ptype`: Port type (phy=physical interface)
- `--addr`: IP address with mask
- `--gw`: Default gateway (optional)

**Example**:
```bash
config_docker_host --host1 l3h1 --host2 llb1 \
  --ptype phy --addr 10.10.10.1/24 --gw 10.10.10.254
```

#### create_lb_rule()
**Purpose**: Creates load balancer rule with VIP and backend endpoints
**Usage**: `create_lb_rule <container> <vip> --tcp=<port>:<backend_port> --endpoints=<ep1>:<weight>,<ep2>:<weight>,...`

**Example**:
```bash
create_lb_rule llb1 20.20.20.1 --tcp=2020:8080 \
  --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1
```

### loxicmd Command Reference

Key loxicmd commands used in this scenario:

```bash
# Load Balancer Operations
loxicmd get lb [-o wide]          # List load balancer rules
loxicmd create lb <vip> <options>  # Create LB rule
loxicmd delete lb <vip> <options>  # Delete LB rule

# Endpoint Operations
loxicmd get ep                    # List backend endpoints and health status

# Connection Tracking
loxicmd get ct                    # Show active connections
loxicmd delete ct --all           # Clear all connection tracking entries

# Configuration
loxicmd get config                # Show LoxiLB configuration
loxicmd set log --level <level>   # Set logging level (debug/info/error)
```

---

## Key Takeaways

### Technical Concepts Demonstrated

1. **Basic Load Balancing**: Round-robin distribution across multiple backends
2. **Multiple VIP Support**: Same backends accessible via different VIPs
3. **Port Range Handling**: Single rule covering port range (1000-2000)
4. **Docker Networking**: Container-based network isolation and connectivity
5. **NAT Mode**: Default LoxiLB NAT mode for backend communication

### Best Practices

1. **Always verify connectivity** at each layer before testing load balancing
2. **Use automated testing** (validation.sh) for consistent verification
3. **Monitor endpoint health** to ensure backends are operational
4. **Clean up resources** after testing to avoid Docker resource exhaustion
5. **Check logs** when troubleshooting issues with LoxiLB or backends

### Production Considerations

**This scenario is designed for testing and development. For production deployments consider**:

- **High Availability**: Deploy multiple LoxiLB instances with clustering
- **Health Monitoring**: Configure active health probes for endpoints
- **Session Persistence**: Use persistence features for stateful applications
- **Security**: Implement proper firewall rules and access controls
- **Monitoring**: Deploy metrics collection (Prometheus, Grafana)
- **TLS/SSL**: Add TLS termination for HTTPS services
- **BGP Integration**: Use BGP for dynamic route advertisement

---

## Additional Resources

- **LoxiLB Official Documentation**: https://docs.loxilb.io/
- **LoxiLB GitHub Repository**: https://github.com/loxilb-io/loxilb
- **Docker Networking Guide**: https://docs.docker.com/network/
- **LoxiLB Community**: https://github.com/loxilb-io/loxilb/discussions

---

**Document Version**: 1.0
**Last Updated**: 2025-12-28
**Scenario Path**: `/cicd/tcplb/`
**Validated On**: Ubuntu 22.04, Docker 24.0.7
