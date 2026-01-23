# NAT66 TCP Protocol Translation CICD Scenario

ref: https://github.com/loxilb-io/loxilb/tree/main/cicd/nat66tcp

## Overview

**NAT66TCP** validates **IPv6-to-IPv6 Network Address Translation (NAT66)** with TCP protocol. Unlike NAT64 (which translates between IPv6 and IPv4), NAT66 performs **address-only translation within IPv6**, making it fundamentally different in complexity and use cases.

**Key Characteristic:** NAT66 = IPv6 ↔ IPv6 address translation (no protocol conversion)

## Network Architecture

| Host | Role | IPv4 Address | IPv6 Address | Purpose |
|------|------|--------------|--------------|---------|
| **llb1** | LoxiLB | 10.10.10.254 | 2001::1 (loopback) | Load balancer |
| **l3h1** | Client | 10.10.10.1 | 2613:6cea:4420:208::1 | Traffic source |
| **l3ep1** | Backend 1 | 31.31.31.1 | 2614:6cea:4420:208::1 | TCP server :8080 |
| **l3ep2** | Backend 2 | 32.32.32.1 | 2615:6cea:4420:208::1 | TCP server :8080 |
| **l3ep3** | Backend 3 | 33.33.33.1 | 2616:6cea:4420:208::1 | TCP server :8080 |

**Address Pattern:**
- Backend 1: `2614:6cea:4420:208::1`
- Backend 2: `2615:6cea:4420:208::1`
- Backend 3: `2616:6cea:4420:208::1`

Different IPv6 subnets separated by `:1` and `:2` pairs (`:2` = LoxiLB gateway)

## Load Balancer Configuration

```bash
# IPv4 Mixed Mode LB (for reference)
loxicmd create lb 20.20.20.1 --tcp=2020:8080 \
  --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1

# Pure IPv6 LB (Primary NAT66 scenario)
loxicmd create lb 2001::1 --tcp=2020:8080 \
  --endpoints=2614:6cea:4420:208::1:1,2615:6cea:4420:208::1:1,2616:6cea:4420:208::1:1
```

**Service Details:**
- VIP: `2001::1` (IPv6 loopback on LoxiLB)
- Service Port: `2020` (client-facing)
- Backend Port: `8080` (server-side)
- Endpoints: 3 IPv6 addresses (native IPv6 backends, no protocol translation)
- Protocol: TCP
- Algorithm: Round-robin with sequence tracking

## Validation Approach

### Phase 1: Server Startup
```bash
# Start 3 Node.js TCP servers
hexec l3ep1 node ../common/tcp_server.js server1 &
hexec l3ep2 node ../common/tcp_server.js server2 &
hexec l3ep3 node ../common/tcp_server.js server3 &
```

Each server returns its identifier on port 8080: `server1`, `server2`, `server3`

### Phase 2: Load Balancer Testing
```bash
# Client connects to VIP via IPv6
res=$(hexec l3h1 curl -s -j -6 --max-time 10 '[2001::1]:2020')
```

**Test Loop:**
- 4 outer iterations
- 3 inner iterations per outer
- **Total:** 12 HTTP requests to LB VIP
- **Curl Flags:** `-6` forces IPv6, `-j` ignores cookies

### Phase 3: Load Distribution Validation

Expected round-robin sequence:
```
server1 → server2 → server3 → server1 → server2 → server3 → ...
```

**Validation Logic:**
```bash
# Extract server ID
ids=$(echo "${res//[!0-9]/}")

# Verify sequence
if [[ $nid != $((ids)) ]]; then
  echo "Expected server$nid got server$((ids))"
  code=1
fi

# Update expectation
nid=$((($ids + 1) % 4))
if [[ $nid == 0 ]]; then nid=1; fi
```

## NAT66 vs NAT64 Differences

| Aspect | NAT64 | NAT66 |
|--------|-------|-------|
| **Protocol** | IPv6 ↔ IPv4 translation | IPv6 ↔ IPv6 translation |
| **Address Families** | Mixed (different families) | Same family (IPv6 only) |
| **Complexity** | High (header conversion) | Lower (address-only) |
| **Use Case** | IPv6 clients → IPv4 services | IPv6 prefix routing/PA |
| **Code Path** | `xlate_proto=1` check | No protocol translation |
| **Test VIP** | Mixed IPv4 + IPv6 | Pure IPv6 (2001::1) |
| **Backend Format** | IPv4 addresses | IPv6 addresses |

### Kernel Implementation

NAT66 **skips protocol translation logic** and only performs address mapping:

```c
/* NAT66: Check if addresses are IPv6 */
return (xf->l34m.saddr[1] | xf->l34m.saddr[2] | xf->l34m.saddr[3] |
        xf->l34m.daddr[1] | xf->l34m.daddr[2] | xf->l34m.daddr[3]) != 0;
```

## TCP-Specific Handling

### Protocol Support
- **Flag:** `--tcp=2020:8080` specifies TCP protocol
- **Port Translation:** 2020 (client) → 8080 (server)
- **Connection Tracking:** Full TCP state machine
  - SYN → SYN+ACK → ACK sequence
  - Stateful connection tracking for NAT reverse flows
  - Connection timeout handling

### TCP Considerations in NAT66
1. **Checksum Recalculation:** TCP checksums recomputed due to address changes
2. **Sequence Number Preservation:** TCP sequence numbers unchanged (L4 layer)
3. **Source Port Translation:** NAT66 may translate source ports for multiplexing
4. **MSS Adjustment:** Maximum segment size adjusted based on header changes (minimal in IPv6↔IPv6)

## Configuration Flow

```
Host Setup (sysctl IPv6 enable)
    ↓
Network Connectivity (Docker bridges/links)
    ↓
IPv6 Address Assignment (via ip addr add)
    ↓
Offload Disabling (ethtool: rx/tx/gso off)
    ↓
Load Balancer Creation (loxicmd create lb)
    ↓
Validation: Server Startup
    ↓
Validation: LB Connectivity
    ↓
Validation: Round-Robin Distribution
```

### Hardware Offload Disabled

```bash
hexec l3h1 ethtool --offload el3h1llb1 rx off tx off
hexec l3h1 ethtool -K el3h1llb1 gso off
```

Critical for **accurate NAT66 testing** - offload engines might bypass eBPF NAT66 translation logic.

## Validation Results

### Connectivity Tests
- Direct IPv6 connectivity to each backend on `:8080`
- 10-second timeout per server
- Validates TCP servers are responsive

### Load Distribution
- 12 total requests (4 × 3 pattern)
- Verifies round-robin sequence
- Accepts any starting point
- Checks cyclic distribution (1→2→3→1...)

### Exit Codes
- `0`: All tests passed (correct round-robin)
- `1`: Test failed (missing servers or wrong distribution)

## Related Scenarios

The NAT66 implementation includes three protocol variants:

```
/cicd/
├── nat66tcp/        ← TCP-based NAT66 (this scenario)
├── nat66udp/        ← UDP-based NAT66
└── nat66sctp/       ← SCTP-based NAT66
```

All follow identical architecture but use different transport protocols:
- **TCP:** Connection-oriented, ordered delivery
- **UDP:** Connectionless, no state tracking
- **SCTP:** Multi-stream, multi-homing capable

## Production Use Cases

NAT66 is typically used for:
- **IPv6 Address Space Management:** Translating between internal/external IPv6 prefixes
- **IPv6 Multi-homing:** Supporting multiple IPv6 provider prefixes transparently
- **PA to PI Migration:** Enabling PA→PI transitions without client changes
- **IPv6 Load Balancing:** Pure IPv6 environments requiring address-based load distribution
- **IPv6 Microservices:** Kubernetes service mesh with IPv6-only pod networks

## Configuration Files

| File | Purpose |
|------|---------|
| `config.sh` | Network setup, IPv6 config, LB rules |
| `validation.sh` | Round-robin distribution testing |
| `rmconfig.sh` | Cleanup and teardown |

## Summary

| Dimension | Details |
|-----------|---------|
| **Test Type** | Functional NAT66 TCP load balancing |
| **Protocol** | IPv6 ↔ IPv6 address translation (TCP) |
| **Backends** | 3 IPv6 TCP servers on port 8080 |
| **Virtual IP** | 2001::1 on port 2020 |
| **Translation** | Address-only, no protocol conversion |
| **Validation** | Round-robin across 3 endpoints |
| **Test Pattern** | 12 requests (4 × 3) with sequence verification |
| **Success Criteria** | Cyclic distribution 1→2→3→1... |
| **Offloading** | Disabled (TSO/GSO/RX checksum) |
| **Performance** | eBPF-based data plane acceleration |

This NAT66TCP scenario validates LoxiLB's ability to perform stateful IPv6-to-IPv6 load balancing with proper address translation and round-robin distribution across multiple backend endpoints.
