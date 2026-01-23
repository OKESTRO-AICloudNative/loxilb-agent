# NAT66 UDP Protocol Translation CICD Scenario

ref: https://github.com/loxilb-io/loxilb/tree/main/cicd/nat66udp

## Overview

The **nat66udp** scenario validates **IPv6-to-IPv6 Network Address Translation (NAT66) with UDP protocol** functionality. This is part of the NAT66 protocol-specific testing series (TCP, UDP, SCTP variants) that ensures LoxiLB can properly translate and load balance IPv6 traffic using UDP as the transport protocol.

## Network Topology

| Component | Role | IPv4 Address | IPv6 Address |
|-----------|------|--------------|--------------|
| **llb1** | Load Balancer | 10.10.10.254 | 2001::1 (loopback), 3ffe::2 |
| **l3h1** | Client Host | 10.10.10.1 | 3ffe::1 |
| **l3ep1** | Backend Server 1 | 31.31.31.1 | 4ffe::1 |
| **l3ep2** | Backend Server 2 | 32.32.32.1 | 5ffe::1 |
| **l3ep3** | Backend Server 3 | 33.33.33.1 | 6ffe::1 |

```
┌─────────────────────────────────┐
│    LoxiLB (llb1)                │
│ IPv4: 10.10.10.254              │
│ IPv6: 2001::1 (VIP loopback)    │
└────┬──────────┬─────────┬───────┘
     │          │         │
   eth0       eth1      eth2
     │          │         │
┌────▼────┐ ┌──▼──┐ ┌────▼──────┐
│ l3h1    │ │ep1  │ │ ep2, ep3  │
│ Client  │ │Bknd1│ │ Backends  │
│ UDP     │ │:8080│ │ :8080     │
└─────────┘ └─────┘ └───────────┘
```

### IPv6 Subnet Ranges
```
Client (l3h1):     3ffe::1/64  (llb1: 3ffe::2)
Backend1 (l3ep1):  4ffe::1/64  (llb1: 4ffe::2)
Backend2 (l3ep2):  5ffe::1/64  (llb1: 5ffe::2)
Backend3 (l3ep3):  6ffe::1/64  (llb1: 6ffe::2)
```

## NAT66 UDP-Specific Configuration

**Key Difference from TCP:** Uses **UDP protocol** instead of TCP, requiring stateless or connection-tracking based load balancing.

### Load Balancer Configuration

```bash
# IPv4 TCP (baseline reference)
loxicmd create lb 20.20.20.1 --tcp=2020:8080 \
  --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1

# IPv6 TCP (NAT66 for TCP)
loxicmd create lb 2001::1 --tcp=2020:8080 \
  --endpoints=4ffe::1:1,5ffe::1:1,6ffe::1:1

# IPv6 UDP (NAT66 for UDP) - PRIMARY TEST CASE
loxicmd create lb 2001::1 --udp=2020:8080 \
  --endpoints=4ffe::1:1,5ffe::1:1,6ffe::1:1
```

**Translation Details:**
- **Virtual Service (VIP):** `2001::1:2020` (IPv6, UDP port 2020)
- **Backend Endpoints:** `4ffe::1:1`, `5ffe::1:1`, `6ffe::1:1`
- **Service Port:** 2020 → 8080 (DNAT translation)
- **Load Balancing Algorithm:** Round-robin

## UDP-Specific Implementation

### UDP Protocol Characteristics
- **Stateless:** Unlike TCP, UDP doesn't maintain connection state
- **Connectionless:** No handshake or tear-down; each packet is independent
- **Port Translation:** Requires mapping UDP source/destination ports with NAT66
- **Hash-Based Routing:** Uses 5-tuple hash (src_ip, dst_ip, src_port, dst_port, protocol)

### Server Implementation

```bash
# Three UDP servers listening on port 8080 with IPv6
hexec l3ep1 socat -v -T2 UDP6-LISTEN:8080,reuseaddr,fork \
  system:"echo 'server1'; cat" >/dev/null 2>&1 &

hexec l3ep2 socat -v -T2 UDP6-LISTEN:8080,reuseaddr,fork \
  system:"echo 'server2'; cat" >/dev/null 2>&1 &

hexec l3ep3 socat -v -T2 UDP6-LISTEN:8080,reuseaddr,fork \
  system:"echo 'server3'; cat" >/dev/null 2>&1 &
```

**Key Features:**
- **socat utility:** Bidirectional data relay for UDP IPv6 sockets
- **fork mode:** Spawns new process for each connection
- **reuseaddr:** Allows socket reuse immediately after closure
- **Response identification:** Each server echoes its identity

### Client Testing

```bash
# Client sends "hello" via UDP to VIP
res=$(hexec l3h1 bash -c "echo hello | socat -T10 - UDP:[2001::1]:2020")

# Extract server ID from response
ids=$(echo "${res//[!0-9]/}")

# Verify round-robin sequence
if [[ $nid != $((ids)) ]]; then
  echo "Expected server$nid got server$((ids))"
  code=1
fi
```

## Validation Tests

### Phase 1: Server Readiness Check
- Verifies all three backend servers are responsive
- Directly tests each endpoint without load balancer
- Client sends: `echo hello | socat - UDP:[endpoint]:8080`
- Expected: Receives "server[1-3]" identification
- Timeout: 10 iterations with 1-second intervals

### Phase 2: NAT66 UDP Load Balancing Validation
- **Outer loop:** 4 iterations (test multiple rounds)
- **Inner loop:** 3 requests per round (total 12 requests)
- **VIP Target:** `2001::1:2020` (translated to endpoints)

**Round-Robin Verification:**
```
Expected Sequence: server1 → server2 → server3 → server1 → ...

For each request:
  1. Send UDP packet to 2001::1:2020
  2. Receive response with server identification
  3. Parse numeric ID (1, 2, or 3)
  4. Verify it matches expected sequence
  5. Fail if out-of-order delivery detected
```

**Success Criteria:**
- All servers respond to direct health checks
- All requests to VIP successfully translated
- Response sequence follows round-robin pattern
- All 12 test packets complete within timeout
- Exit code 0 on success, 1 on failure

## UDP vs TCP Implementation Differences

| Aspect | TCP (nat66tcp) | UDP (nat66udp) |
|--------|----------------|----------------|
| **Protocol** | TCP with connection state | Connectionless UDP datagrams |
| **Server** | Node.js TCP server | socat UDP listener |
| **Client** | curl with IPv6 support | socat UDP sender |
| **Connection** | TCP handshake + data + FIN | Single UDP packet + response |
| **State Tracking** | Connection-based | Flow/5-tuple based |
| **IPv6 Subnets** | `2613:6cea:4420:208::/64` | `3ffe::/64`, `4ffe::/64`, etc. |
| **Port Mapping** | 2020:8080 (TCP) | 2020:8080 (UDP) |
| **Health Check** | Direct curl | Direct socat UDP query |
| **Load Balance Metric** | Per-connection | Per-packet (consistent via hashing) |

## NAT66 Translation Flow

### Outbound Direction (Client → Backend)
```
Client (l3h1):
  3ffe::1 → 2001::1:2020 (UDP packet)
            ↓
LoxiLB (llb1):
  Receives: [3ffe::1] → [2001::1:2020]
  Translates: [3ffe::1] → [4ffe::1:8080] (Round-robin: ep1, ep2, ep3)
            ↓
Server (e.g., l3ep1):
  Receives: [3ffe::2] → [4ffe::1:8080] (with NAT66)
```

### Inbound Direction (Backend → Client)
```
Server (l3ep1):
  4ffe::1:8080 → 3ffe::2 (Response UDP packet)
             ↓
LoxiLB (llb1):
  Receives: [4ffe::1:8080] → [3ffe::2]
  Reverse-NAT: [2001::1:2020] → [3ffe::1]
             ↓
Client (l3h1):
  Receives: [2001::1:2020] → [3ffe::1] (NAT66 translated back)
```

## Critical Technical Points

### IPv6 Offload Disable
```bash
ethtool --offload [iface] rx off tx off  # Disable RX/TX offload
ethtool -K [iface] gso off               # Disable GSO
```
**Reason:** eBPF-based packet processing requires packet headers in memory; hardware offloads bypass this.

### IPv6 Forwarding Enablement
```bash
sysctl net.ipv6.conf.all.forwarding=1    # Enable IPv6 routing/NAT
```

### UDP Port Notation
The configuration uses port **1** for backend endpoints (`4ffe::1:1`), representing the actual port mapping through the load balancer (2020→8080 translation).

## Expected Behavior

| Phase | Action | Expected Result | Timeout |
|-------|--------|----------------|---------|
| Setup | Spawn containers, enable IPv6 | All hosts online | 5 sec |
| Health Check | Direct UDP to each endpoint | Each server responds | 10 iterations |
| LB Test | Send UDP to 2001::1:2020 | Round-robin distribution | 4 rounds × 3 packets |
| Validation | Verify response order | server1→2→3 pattern | Per-request: 10 sec |

## Real-World NAT66 UDP Use Cases

1. **DNS Services over IPv6:** Load balancing IPv6 DNS queries (UDP port 53)
2. **NTP Time Synchronization:** UDP-based time protocol distribution
3. **DHCP6/SLAAC:** IPv6 address allocation services
4. **Game Servers:** UDP-based multiplayer gaming backend pools
5. **Streaming Services:** IPv6 media stream distribution with UDP
6. **5G/Telco:** GTP (GPRS Tunneling Protocol) over IPv6 with UDP encapsulation

## Test Suite File Organization

```
/cicd/nat66udp/
├── config.sh          # Network topology + LoxiLB configuration
├── validation.sh      # Test execution + verification logic
└── rmconfig.sh        # Cleanup and teardown
```

**Execution Flow:**
```
config.sh (setup)
  ↓
validation.sh (test)
  ├─ Server health check
  └─ NAT66 UDP load balancing test
  ↓
rmconfig.sh (cleanup)
```

## Configuration Files

| File | Purpose |
|------|---------|
| `config.sh` | Network setup, IPv6 enablement, LB rules |
| `validation.sh` | Health check + round-robin validation |
| `rmconfig.sh` | Cleanup and teardown |

## Summary

This comprehensive scenario validates that LoxiLB can properly perform **IPv6-to-IPv6 NAT translation for UDP traffic** with correct load balancing across multiple endpoints, ensuring stateless UDP packet handling with consistent per-flow routing behavior.

**Key Validations:**
- IPv6-to-IPv6 address translation (NAT66)
- UDP protocol handling (stateless)
- Round-robin load distribution
- 5-tuple flow-based routing
- Dual-stack compatibility
- eBPF data plane performance
