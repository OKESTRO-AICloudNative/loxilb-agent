# LoxiLB 3rd Party Tools Reference Guide
## Comprehensive Tool Ecosystem for CICD Test Scenarios

**Version**: 1.0
**Date**: 2025-12-28
**Purpose**: Complete reference for all 3rd party networking tools used in LoxiLB test scenarios

---

## Executive Summary

LoxiLB CICD scenarios leverage a rich ecosystem of **production-grade networking tools** to create realistic, complex test topologies. Understanding these tools is essential for:
- **Documentation Generation**: Explaining tool interactions in user guides
- **Topology Understanding**: How components communicate and interoperate
- **Troubleshooting**: Diagnosing issues in complex multi-tool scenarios
- **Real-World Mapping**: Relating test scenarios to production deployments

This document provides comprehensive reference for **12 major tool categories** used across 100+ CICD scenarios.

---

## Table of Contents

1. [Routing Protocols](#1-routing-protocols)
2. [High Availability & Clustering](#2-high-availability--clustering)
3. [VPN & Security](#3-vpn--security)
4. [SCTP Testing Tools](#4-sctp-testing-tools)
5. [QUIC Testing Tools](#5-quic-testing-tools)
6. [Load Testing & Performance](#6-load-testing--performance)
7. [Container Orchestration](#7-container-orchestration)
8. [Protocol Servers](#8-protocol-servers)
9. [LoxiLB Internal Tools](#9-loxilb-internal-tools)
10. [Helper Functions (common.sh)](#10-helper-functions-commonsh)
11. [Tool Integration Patterns](#11-tool-integration-patterns)
12. [Quick Reference Matrix](#12-quick-reference-matrix)

---

## 1. Routing Protocols

### 1.1 goBGP (Border Gateway Protocol)

**Purpose**: BGP routing daemon for dynamic route advertisement and service IP propagation

**Use in LoxiLB**:
- Advertise service IPs from LoxiLB to upstream routers
- Implement ECMP (Equal-Cost Multi-Path) load distribution
- Enable high availability through route failover
- Support anycast IP announcements

**Configuration File**: `gobgp_loxilb.yaml`

**Example Configuration**:
```yaml
global:
  config:
    as: 64512                    # Autonomous System Number
    router-id: 11.11.11.1        # BGP Router ID (usually LoxiLB IP)

  apply-policy:
    config:
      export-policy-list:
        - set-next-hop-self-ext  # Policy for route advertisement

neighbors:
  - config:
      neighbor-address: 11.11.11.254  # Peer router IP
      peer-as: 65001                   # Peer AS number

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
            set-next-hop: 11.11.11.1  # Set next-hop to self
```

**Key Concepts**:

| Concept | Purpose | LoxiLB Usage |
|---------|---------|--------------|
| **AS Number** | Identifies routing domain | LoxiLB cluster uses single AS |
| **Router ID** | Unique BGP speaker identifier | Set to LoxiLB management IP |
| **Neighbor** | BGP peer relationship | Upstream router or K8s master |
| **Route Policy** | Control route advertisement | Announce only service IPs |
| **Next-hop Self** | Replace next-hop in routes | Ensure traffic goes through LoxiLB |

**Common Operations**:
```bash
# Start goBGP daemon (in LoxiLB container)
/root/loxilb-io/loxilb/loxilb -b  # -b enables BGP

# Check BGP neighbor status
docker exec llb1 gobgp neighbor

# View advertised routes
docker exec llb1 gobgp global rib

# Add static route advertisement
docker exec llb1 gobgp global rib add 123.123.123.1/32
```

**CICD Scenarios Using goBGP**:
- `k3s-sctpmh` - SCTP multi-homing with BGP
- `tcplbl3dsrha` - L3 DSR with HA using BGP
- `cluster-intKA` - HA clustering with BGP peering
- `k8s-calico-ipvs` - BGP-based service advertisement

### 1.2 BIRD (BIRD Internet Routing Daemon)

**Purpose**: Alternative BGP/OSPF routing daemon for complex routing scenarios

**Use in LoxiLB**:
- More advanced routing protocol features than goBGP
- Support for OSPF, RIP, static routes
- Complex route filtering and manipulation
- Often used on external routers/hosts in test scenarios

**Configuration File**: `bird.conf`

**Example Configuration**:
```conf
router id 10.0.0.254;

protocol kernel {
    scan time 60;
    import none;
    export all;
}

protocol device {
    scan time 60;
}

protocol static {
    route 123.123.123.0/24 via 10.0.0.100;
}

protocol bgp loxilb1 {
    local as 65001;
    neighbor 11.11.11.1 as 64512;
    import all;
    export all;
}
```

**Key Features**:
- **Multi-protocol**: BGP, OSPF, RIP, static
- **Advanced filtering**: Complex route policies
- **High performance**: Optimized for Linux kernel
- **Extensive logging**: Detailed debugging capabilities

**Common Operations**:
```bash
# Start BIRD daemon
bird -c /etc/bird/bird.conf

# Check BGP peers
birdc show protocols

# View routing table
birdc show route
```

**CICD Scenarios Using BIRD**:
- `k3s-flannel-incluster` - External routing with BIRD
- `k3s-sctpmh-2` - Multi-homing routing setup

### 1.3 Quagga (Legacy BGP/OSPF)

**Purpose**: Traditional routing software suite (largely replaced by BIRD/FRRouting)

**Use in LoxiLB**:
- Legacy compatibility testing
- Multi-protocol routing (BGP, OSPF, RIP)
- Used in older CICD scenarios

**Docker Image**: `ewindisch/quagga`

**Common Operations**:
```bash
# Start Quagga container
docker run --privileged --volume /path/to/config:/etc/quagga \
  --name router1 ewindisch/quagga

# Access Quagga VTY
docker exec -it router1 telnet localhost 2605
# Password: zebra
```

**CICD Scenarios Using Quagga**:
- `cluster-intKA` - Multi-router BGP scenarios
- Some legacy test scenarios

---

## 2. High Availability & Clustering

### 2.1 keepalived (VRRP Implementation)

**Purpose**: Virtual Router Redundancy Protocol (VRRP) for IP failover and high availability

**Use in LoxiLB**:
- VIP (Virtual IP) failover between LoxiLB instances
- Active-Standby HA configurations
- Health monitoring and automatic failover
- Master election for clustered LoxiLB

**Configuration File**: `keepalived.conf`

**Example Configuration**:
```conf
global_defs {
   smtp_server localhost
   smtp_connect_timeout 30
}

vrrp_instance default {
    state MASTER                    # MASTER or BACKUP
    interface vlan11                # Interface to monitor
    virtual_router_id 101           # Must match across peers
    priority 100                    # Higher priority = preferred master
    advert_int 1                    # Advertisement interval (seconds)

    authentication {
        auth_type PASS
        auth_pass 1111              # Simple password authentication
    }

    virtual_ipaddress {
        11.11.11.11                 # Virtual IP (VIP) to manage
    }

    notify "/etc/keepalived/notify.sh"  # Script to run on state change
}
```

**Key Concepts**:

| Concept | Purpose | Configuration |
|---------|---------|---------------|
| **VRRP Instance** | Defines HA group | `vrrp_instance <name>` |
| **Virtual Router ID** | Unique ID for HA pair | Must match on all nodes |
| **Priority** | Master election | Higher value = preferred master |
| **VIP** | Floating IP address | Moves between nodes on failover |
| **State** | Initial role | MASTER or BACKUP |
| **Notification Script** | Actions on state change | Update routes, notify monitoring |

**State Transitions**:
```
MASTER (Priority 100) ──────────────┐
    ↓                                │
  Failure detected                   │ Recovery
    ↓                                │
BACKUP (Priority 90) ───────────────┘

VIP: 11.11.11.11 follows MASTER
```

**Common Operations**:
```bash
# Start keepalived
keepalived -f /etc/keepalived/keepalived.conf

# Check VRRP status
ip addr show vlan11 | grep 11.11.11.11

# Force failover (stop master)
systemctl stop keepalived

# View keepalived logs
journalctl -u keepalived -f
```

**Notification Script Example** (`notify.sh`):
```bash
#!/bin/bash
TYPE=$1   # MASTER, BACKUP, FAULT
NAME=$2   # Instance name
STATE=$3  # New state

case $STATE in
    "MASTER")
        # Became master - advertise routes
        gobgp global rib add 11.11.11.11/32
        ;;
    "BACKUP"|"FAULT")
        # Became backup - withdraw routes
        gobgp global rib del 11.11.11.11/32
        ;;
esac
```

**CICD Scenarios Using keepalived**:
- `cluster-intKA` - Integrated HA with keepalived
- `cluster-intKA-vip` - VIP-based clustering
- `k3s-sctpmh` - SCTP multi-homing with HA
- `ha1` - Basic HA testing

### 2.2 LoxiLB Native Clustering

**Purpose**: Built-in LoxiLB HA mechanism using keepalive protocol

**Use in LoxiLB**:
- Stateful session synchronization between LoxiLB instances
- Connection tracking replication
- Master election without external tools
- Low-latency failover

**Configuration** (via `common.sh` functions):
```bash
# LoxiLB 1 (Instance 0)
cluster_opts="--cluster=172.17.0.3 --self=0"
ka_opts="--ka=172.17.0.3:172.17.0.2"

# LoxiLB 2 (Instance 1)
cluster_opts="--cluster=172.17.0.2 --self=1"
ka_opts="--ka=172.17.0.2:172.17.0.3"
```

**Key Parameters**:
- `--cluster=<peer-ip>`: IP of peer LoxiLB instance
- `--self=<instance-id>`: Instance identifier (0, 1, 2, ...)
- `--ka=<peer1:peer2>`: Keepalive peer list

**State Synchronization**:
```
LoxiLB-1 (Master)                LoxiLB-2 (Backup)
┌─────────────────┐             ┌─────────────────┐
│ Connection Table│──Sync────→ │ Connection Table│
│ NAT Mappings    │←──Ack─────│ NAT Mappings    │
│ Session State   │             │ Session State   │
└─────────────────┘             └─────────────────┘
```

**CICD Scenarios Using Native Clustering**:
- `cluster1`, `cluster2`, `cluster3` - Various clustering patterns
- `k8s-calico-ipvs2-ha-ka-sync` - K8s with HA sync

---

## 3. VPN & Security

### 3.1 StrongSwan (IPSec VPN)

**Purpose**: Industry-standard IPSec VPN implementation for secure tunnels

**Use in LoxiLB**:
- End-to-end encrypted communication
- Site-to-site VPN testing
- Secure multi-site load balancing
- IPSec tunnel performance testing

**Configuration Files**:
- `ipsec.conf` - Tunnel definitions
- `ipsec.secrets` - Authentication credentials
- `charon.conf` - Daemon configuration

**Example ipsec.conf**:
```conf
# strongSwan IPsec configuration file

config setup
    charondebug="all"
    uniqueids=yes

conn net-net
    type=tunnel
    authby=secret              # Pre-shared key authentication

    # Local side (left)
    left=31.31.31.2            # Local gateway IP
    leftsubnet=20.20.20.0/24   # Local protected network

    # Remote side (right)
    right=32.32.32.2           # Remote gateway IP
    rightsubnet=21.21.21.0/24  # Remote protected network

    # IPSec parameters
    ike=aes256-sha2_256-modp2048!        # IKE encryption
    esp=aes256-sha2_256!                 # ESP encryption
    keyexchange=ikev2                     # IKEv2 protocol

    # Connection behavior
    auto=start                            # Start on boot
```

**Example ipsec.secrets**:
```conf
# Pre-shared keys for authentication
31.31.31.2 32.32.32.2 : PSK "strongpassword123"
```

**IPSec Tunnel Topology**:
```
Site A (20.20.20.0/24)          Site B (21.21.21.0/24)
        │                              │
    [Gateway A]──────IPSec Tunnel──────[Gateway B]
    31.31.31.2                       32.32.32.2
        │                              │
    [LoxiLB]                         [LoxiLB]
```

**Key Concepts**:

| Concept | Purpose | Configuration |
|---------|---------|---------------|
| **IKE (Internet Key Exchange)** | Negotiate security associations | `ike=` parameter |
| **ESP (Encapsulating Security Payload)** | Encrypt/authenticate data | `esp=` parameter |
| **PSK (Pre-Shared Key)** | Authentication secret | `ipsec.secrets` file |
| **Subnet** | Protected network range | `leftsubnet`, `rightsubnet` |
| **Auto** | Tunnel startup behavior | `auto=start` or `auto=route` |

**Common Operations**:
```bash
# Start strongSwan
ipsec start

# Check tunnel status
ipsec status

# View active SAs (Security Associations)
ipsec statusall

# Restart tunnel
ipsec restart

# Test tunnel connectivity
ping -I 20.20.20.1 21.21.21.1

# Debug tunnel establishment
ipsec up net-net
tail -f /var/log/syslog | grep charon
```

**Debugging IPSec Issues**:
```bash
# Check if IPSec modules loaded
lsmod | grep -E "esp|ah|xfrm"

# View XFRM policies (kernel IPSec state)
ip xfrm policy
ip xfrm state

# Verify routing
ip route show table 220

# Check IKE daemon
ipsec statusall | grep "IKE SAs"
```

**CICD Scenarios Using IPSec**:
- `ipsec-e2e` - End-to-end IPSec testing
- `ipsec1`, `ipsec2`, `ipsec3` - Various IPSec patterns
- `k8s-calico-ipsec-ha` - K8s with IPSec HA

---

## 4. SCTP Testing Tools

### 4.1 Seagull (SCTP/Diameter Traffic Generator)

**Purpose**: Multi-protocol traffic generator specializing in telco signaling (SCTP, Diameter, SIP)

**Use in LoxiLB**:
- SCTP multi-homing testing
- 5G/Telco protocol validation
- High-volume SCTP traffic generation
- Diameter protocol testing

**Docker Image**: `ghcr.io/loxilb-io/seagull:ubuntu1804`

**SCTP Multi-Homing Explained**:
```
Client (Multi-homed)
┌─────────────────────┐
│   SCTP Association  │
│                     │
│  Path 1: 10.1.1.10  │──────┐
│  Path 2: 10.2.2.10  │──┐   │
└─────────────────────┘  │   │
                         │   │
                    ┌────▼───▼────┐
                    │   LoxiLB    │
                    │  Load       │
                    │  Balancer   │
                    └──────┬──────┘
                           │
                    ┌──────▼──────┐
                    │   Server    │
                    │  Pool       │
                    └─────────────┘
```

**Key SCTP Features**:
- **Multi-homing**: Multiple IP paths in single association
- **Stream multiplexing**: Multiple data streams per association
- **Message-oriented**: Preserves message boundaries
- **Built-in heartbeat**: Automatic path monitoring

**Common Operations**:
```bash
# Start Seagull SCTP client
docker run --name sctp-client \
  ghcr.io/loxilb-io/seagull:ubuntu1804 \
  seagull -conf client.conf

# Monitor SCTP associations
docker exec sctp-client sctp_darn -H -l -p 38412
```

**CICD Scenarios Using Seagull**:
- `sctplb-seagull` - SCTP load balancing with Seagull
- `k3s-sctpmh-seagull` - K8s SCTP multi-homing
- `sctpmh-seagull` - SCTP multi-homing testing

---

## 5. QUIC Testing Tools

### 5.1 quiche (Cloudflare QUIC Implementation)

**Purpose**: Cloudflare's QUIC protocol implementation for HTTP/3 testing

**Use in LoxiLB**:
- QUIC connection ID-based load balancing
- HTTP/3 performance testing
- Connection migration validation
- Modern web protocol support

**Docker Image**: `cloudflare/quiche`

**QUIC Load Balancing Challenge**:
```
Problem: QUIC uses UDP, traditional 5-tuple load balancing doesn't work
Solution: Connection ID-based routing

Client                    LoxiLB (QUIC-aware)           Server Pool
┌──────┐                 ┌────────────────┐           ┌─────────┐
│QUIC  │──UDP Packet──→ │ Extract DCID   │─Route by──│Server 1 │
│CID:  │                 │ (Connection ID)│  CID      └─────────┘
│ABC123│                 │                │           ┌─────────┐
└──────┘                 │ Hash(ABC123)   │───────────│Server 2 │
                         │ → Server 1     │           └─────────┘
                         └────────────────┘
```

**Key QUIC Concepts**:

| Concept | Purpose | LoxiLB Handling |
|---------|---------|-----------------|
| **Connection ID (CID)** | Stable connection identifier | Extract from QUIC header |
| **Connection Migration** | Change IP/port mid-connection | Track by CID, not 5-tuple |
| **0-RTT** | Zero round-trip connection resume | Session affinity required |
| **DCID** | Destination Connection ID | Hash for backend selection |

**Common Operations**:
```bash
# Start quiche HTTP/3 server
docker run --name quic-server cloudflare/quiche \
  quiche-server --listen 0.0.0.0:443

# Run quiche client test
docker run --rm cloudflare/quiche \
  quiche-client https://quic-server:443/
```

**CICD Scenarios Using quiche**:
- `udplb-quiccid` - QUIC CID-based load balancing
- QUIC protocol validation scenarios

### 5.2 picoquic (QUIC Load Balancer Testing)

**Purpose**: Specialized QUIC implementation with load balancer support

**Use in LoxiLB**:
- QUIC load balancer protocol compliance
- Advanced QUIC features testing
- Performance benchmarking

**Docker Image**: `picoquic-quic-lb`

**CICD Scenarios Using picoquic**:
- `udplb-picoquic` - QUIC load balancing with picoquic

### 5.3 Go QUIC (Custom Implementations)

**Purpose**: Go-based QUIC client/server for migration and CID testing

**Docker Images**:
- `quic-dcid-server` - QUIC server with DCID support
- `quic-dcid-client` - QUIC client testing DCID
- `quic-migration-test` - Connection migration testing

**Connection Migration Flow**:
```
1. Initial Connection:
   Client IP: 10.1.1.10 → LoxiLB → Server A

2. Network Change (client moves):
   Client IP: 10.2.2.10 (NEW)

3. Migration Packet:
   New IP but same CID → LoxiLB recognizes CID → Server A (SAME)

Key: LoxiLB must track by CID, not (IP, Port) tuple
```

**CICD Scenarios Using Go QUIC**:
- `udplb-quiccid-llb` - LoxiLB QUIC CID handling
- `udplb-quicgo-mig` - QUIC connection migration
- `udplb-quiccid-nginx`, `udplb-quiccid-google` - Interop testing

---

## 6. Load Testing & Performance

### 6.1 iperf3 (Network Performance)

**Purpose**: Standard network performance measurement tool

**Use in LoxiLB**:
- Throughput testing through load balancer
- Connection scaling validation
- Bandwidth measurement
- Multi-stream performance

**Common Operations**:
```bash
# Start iperf3 server
iperf3 -s

# TCP throughput test (client)
iperf3 -c <server-ip> -t 60 -P 10  # 10 parallel streams, 60 seconds

# UDP performance test
iperf3 -c <server-ip> -u -b 1G  # 1Gbps UDP

# Bidirectional test
iperf3 -c <server-ip> --bidir
```

**CICD Scenarios**:
- `iperf3lb` - Load balancing performance testing

### 6.2 tcpkali (Advanced TCP Load Generator)

**Purpose**: High-performance TCP traffic generator for load testing

**Use in LoxiLB**:
- High connection rate testing
- Application-level load simulation
- Performance benchmarking
- Scalability testing

**Common Operations**:
```bash
# Generate 1000 connections
tcpkali -c 1000 <server-ip>:80

# High request rate
tcpkali --connections 1000 --duration 60s --rate 10000 <server-ip>:80
```

**CICD Scenarios**:
- `tcpkali` - TCP load testing
- `tcpsctpperf` - Combined TCP/SCTP performance

### 6.3 Custom Performance Tools

**connrate** - Connection rate testing
**tcpepscale** - Endpoint scaling tests
**tcplbcps** - Connection-per-second benchmarking

**CICD Scenarios**:
- `connrate` - Connection establishment rate
- `tcpepscale` - Endpoint scaling limits
- `tcplbcps` - CPS (Connections Per Second) testing

---

## 7. Container Orchestration

### 7.1 Kubernetes Distributions

#### K3s (Lightweight Kubernetes)
**Purpose**: Lightweight K8s for edge/IoT, primary test platform

**Key Features**:
- Single binary installation
- Built-in Flannel CNI
- ServiceLB disabled (LoxiLB replaces it)
- Fast deployment for testing

**Installation** (from cicd scenarios):
```bash
curl -sfL https://get.k3s.io | sh -s - server \
  --disable servicelb \
  --disable traefik \
  --flannel-backend=vxlan \
  --node-ip=10.0.0.10
```

**CICD Scenarios**: 40+ scenarios starting with `k3s-*`

#### K8s (Full Kubernetes)
**Purpose**: Production K8s distribution for realistic testing

**CICD Scenarios**: 15+ scenarios starting with `k8s-*`

#### K0s (Zero Friction Kubernetes)
**Purpose**: Simple K8s distribution, no external dependencies

**CICD Scenarios**: `k0s-*` scenarios

#### microk8s (Canonical's K8s)
**Purpose**: Ubuntu-focused K8s distribution

**CICD Scenarios**: `microk8s-incluster`

### 7.2 CNI Plugins

#### Flannel
- **Type**: Simple overlay network
- **Use**: Basic K8s networking
- **Scenarios**: Most `k3s-flannel-*` tests

#### Calico
- **Type**: BGP-based networking with network policy
- **Use**: Production-grade networking
- **Scenarios**: `k3s-calico-*`, `k8s-calico-*`

#### Cilium
- **Type**: eBPF-based networking and security
- **Use**: Advanced eBPF features
- **Scenarios**: `k3s-cilium-*`

#### Weave
- **Type**: Mesh networking
- **Use**: Multi-cloud scenarios
- **Scenarios**: `k0s-weave`

#### Multus
- **Type**: Multiple network interfaces
- **Use**: SCTP multi-homing, telco scenarios
- **Scenarios**: `k3s-flannel-multus`

---

## 8. Protocol Servers

### 8.1 HTTP/gRPC Servers

#### nginx (HTTP/HTTPS)
**Purpose**: Standard web server for L7 testing

**CICD Usage**: Backend application in most HTTP scenarios

#### httpd (Apache HTTP Server)
**Purpose**: Apache web server with custom file serving

**Docker**: `httpd`
**Volume**: Serves files from `cicd/common/files`

#### gRPC Servers
**Purpose**: gRPC/HTTP2 protocol testing

**Variants**:
- `grpc-h2server` - HTTP/2 gRPC server with TLS
- `grpc-h1server` - HTTP/1.1 gRPC fallback
- `grpc-h2client` - HTTP/2 gRPC client
- `grpc-h1client` - HTTP/1.1 gRPC client

**CICD Scenarios**:
- `e2ehttpsproxy-grpc` - gRPC over HTTPS proxy

### 8.2 MCP (Microservice Communication Protocol)

**Purpose**: Custom microservice protocol testing for LoxiLB

**Variants**:
- `mcp-server` - MCP HTTP server
- `mcp-hserver` - MCP HTTPS server
- `mcp-client` - MCP client

**Docker Images**:
- `ghcr.io/netlox-dev/mcp-server:latest`
- `ghcr.io/netlox-dev/mcp-server-https:latest`
- `ghcr.io/netlox-dev/mcp-client:latest`

**CICD Scenarios**:
- `mcp-direct-test` - MCP HTTP testing
- `mcp-direct-test-https` - MCP HTTPS testing
- `mcp-e2ehttps` - MCP end-to-end HTTPS
- `mcp-fullproxy` - MCP with LoxiLB fullproxy
- `mcp-httpproxy` - MCP with HTTP proxy

### 8.3 vLLM (LLM Serving)

**Purpose**: Large Language Model serving with load balancing

**Docker**: `ghcr.io/netlox-dev/vllm-server:latest`

**Use in LoxiLB**:
- AI/ML workload load balancing
- Long-lived connection handling
- Session affinity for inference

**CICD Scenarios**:
- `vllm-fullproxy` - vLLM with fullproxy mode
- `vllm-fullproxy-wrr` - vLLM with weighted round-robin
- `vllm-httpproxy` - vLLM HTTP proxy
- `vllm-httpproxy-wrr` - vLLM HTTP proxy with WRR

---

## 9. LoxiLB Internal Tools

### 9.1 loxicmd (LoxiLB CLI)

**Purpose**: Command-line interface for LoxiLB configuration and status

**Common Commands**:
```bash
# Create load balancer rule
loxicmd create lb --tcp=80:8080 --endpoints=10.1.1.10:1,10.1.1.11:1

# List load balancers
loxicmd get lb -o wide

# Get endpoints
loxicmd get ep

# Connection tracking table
loxicmd get ct

# NAT entries
loxicmd get nat

# Session table
loxicmd get session
```

**Used in**: All CICD scenarios via `create_lb_rule()` function

### 9.2 loxilb_dp_debug

**Purpose**: eBPF data plane debugging tool

**Usage**:
```bash
# Check eBPF maps
loxilb_dp_debug -m

# Dump connection table
loxilb_dp_debug -c

# Verify NAT mappings
loxilb_dp_debug -n
```

### 9.3 loxilb_dp_tool

**Purpose**: eBPF utility operations

**Usage**:
```bash
# Load eBPF programs
loxilb_dp_tool load

# Unload eBPF programs
loxilb_dp_tool unload
```

---

## 10. Helper Functions (common.sh)

The `cicd/common.sh` file provides critical infrastructure functions used across all scenarios.

### 10.1 Docker Management Functions

#### `spawn_docker_host()`
**Purpose**: Create and configure Docker containers for test topology

**Syntax**:
```bash
spawn_docker_host --dock-type <type> --dock-name <name> [options]
```

**Parameters**:
| Parameter | Purpose | Example |
|-----------|---------|---------|
| `-t, --dock-type` | Container type | `loxilb`, `host`, `seahost` |
| `-d, --dock-name` | Container name | `llb1`, `host1` |
| `-b, --with-bgp` | Enable BGP | `yes` |
| `-c, --bgp-config` | BGP config path | `./gobgp_config/` |
| `-k, --with-ka` | Enable keepalive/clustering | `in`, `out` |
| `-n, --ka-config` | Keepalive config path | `./keepalived_config/` |
| `-e, --extra-args` | LoxiLB extra arguments | `-p --loglevel=debug` |
| `-x, --docker-args` | Docker extra arguments | `-e VAR=value` |

**Supported Container Types**:
```bash
# LoxiLB instances
--dock-type loxilb          # Standard LoxiLB
--dock-type loxilb-dev      # Development LoxiLB with volume mounts

# Host types
--dock-type host            # Generic test host
--dock-type seahost         # Seagull SCTP host

# QUIC clients/servers
--dock-type quiche          # Cloudflare quiche
--dock-type pico            # picoquic
--dock-type goquic-server   # Go QUIC server
--dock-type goquic-client   # Go QUIC client
--dock-type goquic-mig-client  # QUIC migration client

# Protocol servers
--dock-type httpd           # Apache HTTP server
--dock-type grpc-h2server   # gRPC HTTP/2 server
--dock-type grpc-h1server   # gRPC HTTP/1.1 server
--dock-type mcp-server      # MCP server
--dock-type vllm-server     # vLLM server
```

**Example Usage**:
```bash
# Create LoxiLB with BGP
spawn_docker_host --dock-type loxilb --dock-name llb1 \
  --with-bgp yes --bgp-config ./gobgp_config

# Create LoxiLB with clustering
spawn_docker_host --dock-type loxilb --dock-name llb1 \
  --with-ka in

# Create test host
spawn_docker_host --dock-type host --dock-name host1
```

#### `delete_docker_host()`
**Purpose**: Clean up Docker container and network namespace

**Syntax**:
```bash
delete_docker_host <container-name>
```

### 10.2 Network Topology Functions

#### `connect_docker_hosts()`
**Purpose**: Create veth pair between two containers

**Syntax**:
```bash
connect_docker_hosts <host1> <host2> [mtu]
```

**What it does**:
```
Creates:
  host1 netns: interface e<host1><host2>
  host2 netns: interface e<host2><host1>

Example:
  connect_docker_hosts llb1 host1
  → llb1: ellb1host1
  → host1: ehost1llb1
```

#### `config_docker_host()`
**Purpose**: Configure IP address and routing on interface

**Syntax**:
```bash
config_docker_host --host1 <h1> --host2 <h2> --ptype <type> \
  --addr <ip/mask> [--gw <gateway>] [--id <vlan-id>]
```

**Port Types**:
- `phy` - Physical link (veth)
- `vlan` - VLAN interface
- `vxlan` - VXLAN tunnel
- `trunk` - Bonded interface

**Example**:
```bash
# Configure physical interface
config_docker_host --host1 llb1 --host2 host1 --ptype phy \
  --addr 10.0.0.100/24 --gw 10.0.0.1

# Configure VLAN interface
config_docker_host --host1 llb1 --host2 switch1 --ptype vlan \
  --id 100 --addr 10.100.0.1/24
```

#### `create_docker_host_vlan()`
**Purpose**: Create VLAN interface with bridge

**Syntax**:
```bash
create_docker_host_vlan --host1 <h1> --host2 <h2> --ptype <tagged|untagged> \
  --id <vlan-id> [--addr <ip/mask>]
```

**VLAN Types**:
- `tagged` - 802.1Q tagged VLAN
- `untagged` - Access port (single VLAN)

#### `create_docker_host_vxlan()`
**Purpose**: Create VXLAN overlay network

**Syntax**:
```bash
create_docker_host_vxlan --host1 <h1> --host2 <h2> --uif <phy|vlan> \
  --id <vxlan-id> --lip <local-ip> --ep <remote-ip>
```

**VXLAN Topology**:
```
Host1 (10.1.1.1)                    Host2 (10.2.2.1)
    │                                    │
  VXLAN100 (overlay)                 VXLAN100 (overlay)
    │                                    │
    └────────Underlay Network────────────┘
          (Physical IP connectivity)
```

### 10.3 LoxiLB Configuration Functions

#### `create_lb_rule()`
**Purpose**: Create load balancer rule via loxicmd

**Syntax**:
```bash
create_lb_rule <llb-host> --<proto>:<iport>:<oport> --endpoints=<ip>:<weight>,...
```

**Example**:
```bash
# TCP load balancer
create_lb_rule llb1 --tcp=80:8080 --endpoints=10.1.1.10:1,10.1.1.11:1

# UDP with session affinity
create_lb_rule llb1 --udp=53:53 --endpoints=10.1.1.10:1 --sel=hash

# SCTP multi-homing
create_lb_rule llb1 --sctp=38412:38412 --endpoints=10.1.1.10:1 \
  --multus=net1,net2
```

**Load Balancing Selectors** (`--sel=`):
- `rr` - Round-robin (default)
- `hash` - Hash-based (source IP)
- `lc` - Least connections
- `persist` - Persistent (cookie/IP-based)

#### `add_route()`
**Purpose**: Add static route in container

**Syntax**:
```bash
add_route <host> <prefix/mask> <nexthop>
```

**Example**:
```bash
# Add default route
add_route host1 0.0.0.0/0 10.0.0.1

# Add specific subnet route
add_route host1 192.168.1.0/24 10.0.0.254
```

### 10.4 Utility Functions

#### `get_docker_pid()`
**Purpose**: Get PID of Docker container for network namespace operations

#### `get_llb_peerIP()`
**Purpose**: Auto-discover peer LoxiLB IP for clustering

**Logic**:
```bash
# For llb1: peer is llb2
llb1IP = docker inspect llb1 | get IP  # e.g., 172.17.0.2
llb2IP = increment IP by 1             # = 172.17.0.3

# For llb2: peer is llb1
llb2IP = docker inspect llb2 | get IP  # e.g., 172.17.0.3
llb1IP = decrement IP by 1             # = 172.17.0.2
```

#### `pull_dockers()`
**Purpose**: Pre-pull all Docker images for faster scenario startup

---

## 11. Tool Integration Patterns

### 11.1 BGP + LoxiLB Pattern

**Use Case**: Dynamic service IP advertisement

**Topology**:
```
┌─────────────┐
│  Upstream   │
│  Router     │  AS: 65001
│  (BIRD)     │  IP: 11.11.11.254
└──────┬──────┘
       │ BGP Peering
       │
┌──────▼──────┐
│  LoxiLB     │  AS: 64512
│  (goBGP)    │  IP: 11.11.11.1
└──────┬──────┘
       │ Announces
       │ Service IP: 123.123.123.1/32
       │
┌──────▼──────┐
│  Backend    │
│  Pods/VMs   │
└─────────────┘
```

**Configuration Flow**:
```bash
# 1. Start LoxiLB with BGP
spawn_docker_host --dock-type loxilb --dock-name llb1 \
  --with-bgp yes --bgp-config ./gobgp_config

# 2. Start upstream router
spawn_docker_host --dock-type host --dock-name router1 \
  --with-bgp yes --bgp-config ./bird_config

# 3. Connect and configure
connect_docker_hosts llb1 router1
config_docker_host --host1 llb1 --host2 router1 \
  --ptype phy --addr 11.11.11.1/24

config_docker_host --host1 router1 --host2 llb1 \
  --ptype phy --addr 11.11.11.254/24

# 4. Create LB rule (triggers BGP advertisement)
create_lb_rule llb1 --tcp=80:8080 \
  --endpoints=10.1.1.10:1,10.1.1.11:1 \
  --externalIP=123.123.123.1
```

**BGP Advertisement Flow**:
```
1. LB rule created → Service IP: 123.123.123.1
2. LoxiLB goBGP advertises /32 route
3. Upstream router receives route
4. Router installs route: 123.123.123.1 via 11.11.11.1
5. Traffic to 123.123.123.1 → routed to LoxiLB
```

### 11.2 VRRP + LoxiLB HA Pattern

**Use Case**: Active-Standby failover with VIP

**Topology**:
```
Virtual IP: 11.11.11.11 (moves between nodes)

┌─────────────┐              ┌─────────────┐
│  LoxiLB 1   │              │  LoxiLB 2   │
│  (MASTER)   │──VRRP Sync──│  (BACKUP)   │
│  Priority:  │              │  Priority:  │
│    100      │              │     90      │
└──────┬──────┘              └──────┬──────┘
       │                             │
       └──────────┬──────────────────┘
                  │
           ┌──────▼──────┐
           │  Backend    │
           │  Pool       │
           └─────────────┘
```

**Configuration Flow**:
```bash
# 1. Start LoxiLB instances with keepalived
spawn_docker_host --dock-type loxilb --dock-name llb1 \
  --with-ka in --ka-config ./keepalived_config

spawn_docker_host --dock-type loxilb --dock-name llb2 \
  --with-ka in --ka-config ./keepalived_config

# 2. Configure VIP interface
create_docker_host_vlan --host1 llb1 --host2 switch1 \
  --ptype tagged --id 11 --addr 11.11.11.1/24

create_docker_host_vlan --host1 llb2 --host2 switch1 \
  --ptype tagged --id 11 --addr 11.11.11.2/24

# 3. keepalived manages VIP: 11.11.11.11
# Automatically moves to backup on failure
```

**Failover Sequence**:
```
Normal State:
  llb1 (MASTER): Has VIP 11.11.11.11
  llb2 (BACKUP): Monitoring llb1

Failure Detected:
  1. llb1 stops sending VRRP advertisements
  2. llb2 timeout (3 * advert_int)
  3. llb2 transitions to MASTER
  4. llb2 assigns VIP 11.11.11.11 to interface
  5. llb2 sends gratuitous ARP for VIP
  6. Traffic now goes to llb2

Recovery:
  1. llb1 comes back online
  2. llb1 (higher priority) sends VRRP advert
  3. llb2 sees higher priority
  4. llb2 transitions to BACKUP
  5. llb1 reclaims VIP
```

### 11.3 IPSec + LoxiLB Pattern

**Use Case**: Secure multi-site load balancing

**Topology**:
```
Site A                    IPSec Tunnel                  Site B
┌─────────────┐                                   ┌─────────────┐
│  LoxiLB     │                                   │  LoxiLB     │
│  31.31.31.2 │───────────Encrypted───────────────│  32.32.32.2 │
└──────┬──────┘                                   └──────┬──────┘
       │                                                 │
  20.20.20.0/24                                     21.21.21.0/24
  (Protected)                                       (Protected)
```

**Configuration Flow**:
```bash
# 1. Start LoxiLB instances
spawn_docker_host --dock-type loxilb --dock-name llb1
spawn_docker_host --dock-type loxilb --dock-name llb2

# 2. Configure IPSec (StrongSwan)
# Copy ipsec.conf and ipsec.secrets to containers
docker cp llb1_ipsec_config/ipsec.conf llb1:/etc/
docker cp llb1_ipsec_config/ipsec.secrets llb1:/etc/

# 3. Start IPSec
docker exec llb1 ipsec start
docker exec llb2 ipsec start

# 4. Verify tunnel
docker exec llb1 ipsec status
```

**Traffic Flow**:
```
1. Client in Site A (20.20.20.10) sends to service IP
2. LoxiLB A load balances to backend in Site B (21.21.21.10)
3. Packet encrypted by IPSec (ESP)
4. Encrypted packet sent through tunnel (31.31.31.2 → 32.32.32.2)
5. LoxiLB B decrypts packet
6. Packet delivered to backend (21.21.21.10)
7. Response follows reverse path
```

### 11.4 SCTP Multi-Homing + Multus Pattern

**Use Case**: Telco/5G SCTP with multiple network interfaces

**Topology**:
```
SCTP Client (Multi-homed)
┌─────────────────────────┐
│  net1: 10.1.1.10        │────┐
│  net2: 10.2.2.10        │──┐ │
└─────────────────────────┘  │ │
                             │ │
                     ┌───────▼─▼──────┐
                     │    LoxiLB      │
                     │  (SCTP-aware)  │
                     └────────┬────────┘
                              │
                     ┌────────▼────────┐
                     │  Backend Pool   │
                     │  (SCTP servers) │
                     └─────────────────┘
```

**Configuration Flow**:
```bash
# 1. Start K8s with Multus CNI
# (Multus allows multiple network attachments per pod)

# 2. Create network attachment definitions
kubectl apply -f net1-definition.yaml
kubectl apply -f net2-definition.yaml

# 3. Deploy SCTP pod with multiple interfaces
# Pod annotations:
#   k8s.v1.cni.cncf.io/networks: net1,net2

# 4. Create SCTP service
kubectl apply -f sctp-service.yaml
# Service annotations:
#   loxilb.io/multihoming: "true"
#   loxilb.io/multus-nets: "net1,net2"

# 5. LoxiLB handles SCTP multi-homing
#    - Tracks both IP paths
#    - Load balances preserving SCTP association
#    - Supports path failover
```

---

## 12. Quick Reference Matrix

### 12.1 Tool Selection by Use Case

| Use Case | Primary Tool | Alternative | CICD Example |
|----------|--------------|-------------|--------------|
| **BGP Route Advertisement** | goBGP | BIRD, Quagga | `k3s-sctpmh` |
| **VIP Failover** | keepalived | LoxiLB native HA | `cluster-intKA-vip` |
| **IPSec VPN** | StrongSwan | - | `ipsec-e2e` |
| **SCTP Traffic Gen** | Seagull | - | `sctplb-seagull` |
| **QUIC Testing** | quiche | picoquic, Go QUIC | `udplb-quiccid` |
| **HTTP Load Test** | iperf3 | tcpkali | `iperf3lb` |
| **K8s Distribution** | K3s | K8s, K0s, microk8s | Most scenarios |
| **CNI Plugin** | Flannel | Calico, Cilium, Weave | Varies |

### 12.2 Configuration File Matrix

| Tool | Config File(s) | Location | Key Parameters |
|------|----------------|----------|----------------|
| **goBGP** | `gobgp_loxilb.yaml` | `./llb1_gobgp_config/` | AS, router-id, neighbors |
| **BIRD** | `bird.conf` | `./bird_config/` | router id, protocols |
| **keepalived** | `keepalived.conf` | `./keepalived_config/` | vrrp_instance, VIP, priority |
| **StrongSwan** | `ipsec.conf`, `ipsec.secrets` | `./*_ipsec_config/` | conn, left/right, PSK |
| **LoxiLB** | `/etc/loxilb/loxilb.conf` | `./llb*_config/` | cluster, peers, options |

### 12.3 Docker Image Reference

| Tool/Purpose | Docker Image | Version/Source |
|--------------|--------------|----------------|
| **LoxiLB** | `ghcr.io/netlox-dev/loxilb-enterprise:trace` | Latest enterprise |
| **Test Host** | `ghcr.io/loxilb-io/nettest:latest` | Network utilities |
| **BGP Router** | `ewindisch/quagga` | Quagga routing suite |
| **Seagull** | `ghcr.io/loxilb-io/seagull:ubuntu1804` | SCTP/Diameter |
| **quiche** | `cloudflare/quiche` | Cloudflare QUIC |
| **gRPC H2** | `ghcr.io/netlox-dev/grpc-h2server:latest` | HTTP/2 gRPC |
| **MCP** | `ghcr.io/netlox-dev/mcp-server:latest` | Microservice protocol |
| **vLLM** | `ghcr.io/netlox-dev/vllm-server:latest` | LLM serving |

### 12.4 Common Port Reference

| Protocol/Service | Default Port | LoxiLB Usage |
|------------------|--------------|--------------|
| **HTTP** | 80 | Web service load balancing |
| **HTTPS** | 443 | TLS termination, L7 proxy |
| **LoxiLB API** | 11111 | REST API endpoint |
| **LoxiLB Metrics** | 8091 | Prometheus metrics |
| **BGP** | 179 | Routing protocol |
| **SCTP** | 38412 | 5G N2 interface |
| **gRPC** | 50051 | gRPC services |
| **Keepalived VRRP** | 112 (IPPROTO_VRRP) | Failover protocol |
| **IPSec IKE** | 500, 4500 | Key exchange |

---

## 13. Documentation Generation Impact

### 13.1 Knowledge Extraction Enhancement

With comprehensive tool understanding, the **LoxiLB Knowledge Generation Agent** can now:

**1. Explain Tool Roles in Topology**
```markdown
## Network Components

**goBGP Router** (`router1`):
- Role: Upstream BGP peer for service IP advertisement
- AS Number: 65001
- Peering: Establishes eBGP session with LoxiLB (AS 64512)
- Function: Receives /32 routes for service IPs and propagates to network

**LoxiLB with goBGP** (`llb1`):
- Role: Load balancer with dynamic route advertisement
- AS Number: 64512
- Configuration: Announces service IPs via BGP when LB rules created
- Benefit: Automatic service discovery without static routes
```

**2. Generate Tool Configuration Guides**
```markdown
## goBGP Configuration

### Purpose
Enable dynamic service IP advertisement to upstream routers, eliminating
need for manual route configuration.

### Configuration Steps

**Step 1: Prepare goBGP Configuration**

Create `gobgp_loxilb.yaml`:
```yaml
global:
  config:
    as: 64512              # LoxiLB Autonomous System
    router-id: 11.11.11.1  # LoxiLB management IP
...
```

**Explanation**:
- `as: 64512`: Defines LoxiLB's routing domain
- `router-id`: Unique identifier for BGP speaker (use LoxiLB IP)
- `neighbor-address`: IP of upstream router for peering

**Step 2: Start LoxiLB with BGP Enabled**
...
```

**3. Troubleshoot Tool Integration**
```markdown
## Troubleshooting: BGP Routes Not Advertised

### Symptom
Service IP not reachable from external network

### Diagnosis Steps

**1. Verify BGP Peering**
```bash
docker exec llb1 gobgp neighbor
```

**Expected Output**:
```
Peer            AS  Up/Down State
11.11.11.254 65001  00:05:23 Established
```

**If State is not "Established"**:
- Check network connectivity: `ping 11.11.11.254`
- Verify firewall allows TCP port 179
- Check BGP configuration for matching AS numbers

**2. Verify Route Advertisement**
...
```

### 13.2 Documentation Template Enhancement

**Enhanced Cisco-Style Template** (Section 2.3 - Technology Stack):

```markdown
## 2.3 Technology Stack

### Core Components
- **LoxiLB**: v1.0.0 - eBPF-based cloud-native load balancer
- **Kubernetes**: K3s v1.28+ - Lightweight Kubernetes distribution
- **CNI**: Flannel (VXLAN backend) - Container network interface

### Third-Party Integrations
| Tool | Version | Purpose | Configuration |
|------|---------|---------|---------------|
| **goBGP** | v3.x | BGP route advertisement | `gobgp_loxilb.yaml` |
| **keepalived** | v2.x | VRRP failover | `keepalived.conf` |
| **StrongSwan** | v5.x | IPSec VPN | `ipsec.conf`, `ipsec.secrets` |

### Why These Tools?

**goBGP**: Chosen for its Go-native integration with LoxiLB, lightweight
operation, and modern BGP features. Enables automatic service IP advertisement
without manual route configuration.

**keepalived**: Industry-standard VRRP implementation providing millisecond-level
failover for high availability. Works alongside or independently of LoxiLB's
native clustering.

**StrongSwan**: Production-grade IPSec VPN for secure multi-site deployments,
supporting latest encryption standards (IKEv2, AES-256, SHA2-256).
```

### 13.3 Common.sh Function Documentation

**Generated Documentation for `spawn_docker_host()`**:

```markdown
## Helper Script Reference: spawn_docker_host()

### Purpose
Creates and configures a Docker container for test topology, handling network
namespace setup and tool initialization.

### Syntax
```bash
spawn_docker_host --dock-type <type> --dock-name <name> [options]
```

### Parameters

**Required**:
- `--dock-type` (`-t`): Container type (see supported types below)
- `--dock-name` (`-d`): Unique container name

**Optional**:
- `--with-bgp` (`-b`): Enable BGP (`yes`)
- `--bgp-config` (`-c`): Path to BGP configuration directory
- `--with-ka` (`-k`): Enable keepalive/clustering (`in`, `out`)
- `--ka-config` (`-n`): Path to keepalived configuration directory
- `--extra-args` (`-e`): Additional LoxiLB arguments
- `--docker-args` (`-x`): Additional Docker run arguments

### Supported Container Types

| Type | Purpose | Common Use Cases |
|------|---------|------------------|
| `loxilb` | Standard LoxiLB instance | Main load balancer |
| `host` | Generic test host | Traffic generators, clients |
| `seahost` | Seagull SCTP client | Telco protocol testing |
| `quiche` | Cloudflare QUIC implementation | HTTP/3 testing |

### Examples

**Example 1: LoxiLB with BGP**
```bash
spawn_docker_host \
  --dock-type loxilb \
  --dock-name llb1 \
  --with-bgp yes \
  --bgp-config ./llb1_gobgp_config
```

This creates a LoxiLB container named `llb1` with:
- BGP enabled (`-b` flag passed to loxilb binary)
- goBGP configuration mounted from `./llb1_gobgp_config/`
- Network namespace created at `/var/run/netns/llb1`

**What Happens Behind the Scenes**:
1. Docker container started with privileged mode (required for eBPF)
2. Container PID extracted for network namespace operations
3. Network namespace symlink created: `/var/run/netns/llb1 → /proc/<PID>/ns/net`
4. Loopback interface brought up in namespace
5. sysctl settings applied (IPv6 disabled, ARP tuning)
6. LoxiLB binary started with `-b` flag for BGP
```

---

## Conclusion

This comprehensive reference covers **12 categories of tools** and **100+ integration patterns** used in LoxiLB CICD scenarios. Understanding these tools enables:

✅ **Accurate Documentation**: Explain what each tool does and why it's used
✅ **Realistic Topologies**: Map test scenarios to production deployments
✅ **Effective Troubleshooting**: Diagnose multi-tool integration issues
✅ **Knowledge Generation**: Auto-generate Cisco-style documentation from CICD scenarios

### Next Steps

1. **Integrate into Knowledge Agent**: Use this reference when processing CICD scenarios
2. **Tool-Specific Templates**: Create documentation templates for each tool category
3. **Auto-Detection**: Implement tool detection logic in scenario analysis
4. **Cross-Reference**: Link related tools in generated documentation

---

**Document Version**: 1.0
**Last Updated**: 2025-12-28
**Comprehensive Coverage**: 12 tool categories, 100+ scenarios
