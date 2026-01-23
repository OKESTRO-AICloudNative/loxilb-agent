# NAT64 TCP Protocol Translation CICD Scenario

ref: https://github.com/loxilb-io/loxilb/tree/main/cicd/nat64tcp

## Overview

The **nat64tcp** scenario validates LoxiLB's **IPv6-to-IPv4 protocol translation (NAT64)** capability with TCP protocol handling. This test demonstrates how LoxiLB can bridge IPv6-only external clients with IPv4-only backend services, enabling dual-stack interoperability.

## Network Topology

| Component | Role | IPv4 Address | IPv6 Address |
|-----------|------|--------------|--------------|
| **llb1** | Load Balancer | 10.10.10.254 | 2613:6cea:4420:208::2 |
| **l3h1** | Client Host | 10.10.10.1 | 2613:6cea:4420:208::1 |
| **l3ep1** | Backend Server 1 | 31.31.31.1 | 2614:6cea:4420:208::1 |
| **l3ep2** | Backend Server 2 | 32.32.32.1 | 2615:6cea:4420:208::1 |
| **l3ep3** | Backend Server 3 | 33.33.33.1 | 2616:6cea:4420:208::1 |

```
┌─────────────────────────────────────────────────┐
│           LoxiLB (llb1)                         │
│  IPv4: 10.10.10.254  IPv6: 2001::1             │
│  VIP1: 2001::1 / VIP2: 2613:6cea:4420:208::2   │
└────┬──────────────┬──────────────┬──────────────┘
     │              │              │
   eth0           eth1           eth2
     │              │              │
┌────▼────┐  ┌──────▼──────┐ ┌────▼─────┐
│ l3h1    │  │ l3ep1       │ │ l3ep2/3  │
│ Client  │  │ Backend 1   │ │ Backends │
│ :8080   │  │ :8080       │ │ :8080    │
└─────────┘  └─────────────┘ └──────────┘
```

## Configuration

### Dual-Stack Setup

**IPv6 Enablement:**
```bash
net.ipv6.conf.all.disable_ipv6=0      # Enable IPv6
net.ipv6.conf.all.forwarding=1        # Enable IPv6 forwarding
```

**Offload Disable:**
```bash
ethtool --offload [iface] rx off tx off  # Disable RX/TX offload
ethtool -K [iface] gso off               # Disable GSO
```
Required for accurate eBPF packet processing.

### Load Balancer Configuration

**Two Virtual IPs Created:**

```bash
# VIP 1: 2001::1 (IPv6 loopback)
loxicmd create lb 2001::1 --tcp=2020:8080 \
  --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1

# VIP 2: 2613:6cea:4420:208::2 (Link-local IPv6)
loxicmd create lb 2613:6cea:4420:208::2 --tcp=2020:8080 \
  --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1
```

**Service Details:**
- Protocol: TCP
- External Port: 2020 (IPv6)
- Internal Port: 8080 (IPv4 backend)
- Backend Endpoints: 3 IPv4 servers
- Load Balancing: Round-robin

## NAT64 Translation Flow

### Forward Path (IPv6 Client → IPv4 Backend)

| Stage | Source | Destination | Protocol | Action |
|-------|--------|-------------|----------|--------|
| 1 | 2613::1 | 2613::2:2020 | IPv6/TCP | TCP SYN from client |
| 2 | LoxiLB | - | - | Receive at VIP |
| 3 | - | - | - | **NAT64: IPv6→IPv4** |
| 4 | 10.10.10.254 | 31.31.31.1:8080 | IPv4/TCP | Forward to backend |
| 5 | Backend | - | IPv4/TCP | TCP server receives |

### Return Path (IPv4 Backend → IPv6 Client)

| Stage | Source | Destination | Protocol | Action |
|-------|--------|-------------|----------|--------|
| 1 | 31.31.31.1:8080 | 10.10.10.254 | IPv4/TCP | Response packet |
| 2 | LoxiLB | - | - | Reverse path NAT |
| 3 | - | - | - | **NAT64: IPv4→IPv6** |
| 4 | 2613::2:2020 | 2613::1 | IPv6/TCP | Send to client |
| 5 | Client | - | IPv6/TCP | Receive response |

## Validation Tests

### Phase 1: Server Health Check
```bash
# Start TCP servers on all backends
hexec l3ep1 node ../common/tcp_server.js server1
hexec l3ep2 node ../common/tcp_server.js server2
hexec l3ep3 node ../common/tcp_server.js server3

# Verify direct IPv4 connectivity
curl l3ep1:8080  → "server1"
curl l3ep2:8080  → "server2"
curl l3ep3:8080  → "server3"
```

### Phase 2: VIP Warmup
```bash
# Establish initial connections
curl [2001::1]:2020
curl [2613:6cea:4420:208::2]:2020
# Wait for LB stabilization
```

### Phase 3: Load Distribution Testing

Tests both VIPs with **8 iterations** (2 VIPs × 4 rounds):

```
For each VIP:
  For each round (4 rounds):
    For each endpoint (3 endpoints):
      curl [VIP]:2020
      Verify round-robin distribution
      Expected: server1 → server2 → server3 → server1
```

**Test Metrics:**
- Total Requests: 24 per VIP
- Success Criteria: Perfect round-robin (each server processes 8 requests)
- Expected Latency: < 10 seconds per request
- Failure Tolerance: Any deviation = FAILURE

## TCP Connection Lifecycle

```
Client (IPv6)          LoxiLB          Backend (IPv4)
     │                   │                   │
     ├─── SYN [2020] ───>│                   │
     │  (IPv6 packet)    │                   │
     │                   ├─ NAT64 ──────────>│
     │                   │   SYN [8080]      │
     │                   │  (IPv4 packet)    │
     │                   │<── SYN-ACK ───────┤
     │<─ SYN-ACK [2020] ─┤                   │
     │  (IPv6 packet)    │                   │
     ├─── ACK [2020] ───>│                   │
     ├─ GET / [2020] ───>│                   │
     │                   ├─ NAT64 ──────────>│
     │                   │   GET / [8080]    │
     │<─── Data [2020] ──┤<─ NAT64 ──────────┤
     │<─── FIN [2020] ───┤<─ NAT64 ──────────┤
```

## TCP-Specific Handling

### Checksum Recalculation
- **IPv6 → IPv4:** Full TCP checksum recalculated
  - Includes new IPv4 pseudo-header
  - Updates for port translation (2020 → 8080)

- **IPv4 → IPv6:** Full TCP checksum recalculated
  - Includes IPv6 pseudo-header
  - Updates for port translation (8080 → 2020)

### MSS (Maximum Segment Size) Handling
- IPv6 standard MSS: 1280 bytes
- IPv4 standard MSS: 1500 bytes
- LoxiLB adjusts MSS option in SYN packets during translation

## Success Criteria

**Test Passes If:**
- ✅ All 3 backend servers start successfully
- ✅ Direct IPv4 connections work
- ✅ Both VIPs become accessible via IPv6
- ✅ Round-robin distribution verified
- ✅ All requests complete within timeout
- ✅ No packet loss or retransmissions

**Test Fails If:**
- ❌ Any server fails to start
- ❌ Health check times out
- ❌ VIP unreachable via IPv6
- ❌ Round-robin pattern breaks
- ❌ Request timeout exceeds 10 seconds
- ❌ Response mismatch (wrong server ID)

## Configuration Files

| File | Purpose |
|------|---------|
| `config.sh` | Network setup, IPv6 config, LB rules |
| `validation.sh` | Health check + load distribution testing |
| `rmconfig.sh` | Cleanup and teardown |

## Summary

The **nat64tcp** scenario validates LoxiLB's core NAT64 capabilities:

1. **IPv6 client ingress** handling with proper VIP termination
2. **IPv4 backend egress** with load distribution
3. **Bidirectional state tracking** for TCP connections
4. **Round-robin load balancing** with equal distribution
5. **Protocol translation** accuracy (IPv6 ↔ IPv4)
6. **Dual-stack networking** configuration

This ensures LoxiLB can reliably translate IPv6 traffic to IPv4 backends while maintaining connection integrity and load distribution fairness, suitable for bridging IPv6-only networks with IPv4-only services.
