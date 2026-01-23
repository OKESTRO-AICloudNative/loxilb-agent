# High Availability Commands Reference

**Category:** High Availability and Routing  
**Command Prefixes:** `bfd`, `bgpneighbor`, `bgp`, `hastate`

---

## Command Summary

| Command | Description |
|---------|-------------|
| **BFD (Bidirectional Forwarding Detection)** | |
| [`create bfd`](#create-bfd) | Create BFD session |
| [`get bfd`](#get-bfd) | Display BFD sessions |
| [`delete bfd`](#delete-bfd) | Remove BFD session |
| [`set bfd`](#set-bfd) | Update BFD configuration |
| **BGP Neighbor Management** | |
| [`create bgpneighbor`](#create-bgpneighbor) | Add BGP neighbor |
| [`get bgpneighbor`](#get-bgpneighbor) | Display BGP neighbors |
| [`delete bgpneighbor`](#delete-bgpneighbor) | Remove BGP neighbor |
| **BGP Global Configuration** | |
| [`create bgp global`](#create-bgp-global) | Configure BGP global settings |
| **BGP Policy Management** | |
| [`create bgp policy definedsets`](#create-bgp-policy-definedsets) | Create policy prefix sets |
| [`get bgp policy definedsets`](#get-bgp-policy-definedsets) | Display defined sets |
| [`delete bgp policy definedsets`](#delete-bgp-policy-definedsets) | Remove defined sets |
| [`create bgp policy definitions`](#create-bgp-policy-definitions) | Create BGP policies |
| [`get bgp policy definitions`](#get-bgp-policy-definitions) | Display policies |
| [`delete bgp policy definitions`](#delete-bgp-policy-definitions) | Remove policies |
| [`create bgp policy apply`](#create-bgp-policy-apply) | Apply policy to neighbor |
| [`delete bgp policy apply`](#delete-bgp-policy-apply) | Remove policy from neighbor |
| **Cluster State** | |
| [`get hastate`](#get-hastate) | Display cluster instance state |

---

## BFD Commands

### Overview

BFD (Bidirectional Forwarding Detection, RFC 5880) provides fast failure detection for network paths. LoxiLB uses BFD to:
- Detect link failures in milliseconds
- Monitor next-hop gateway availability
- Trigger fast failover for high availability

### create bfd

Create a BFD session to monitor a remote peer.

#### Syntax

```bash
loxicmd create bfd <REMOTE-IP> \
  [--interval=<MS>] \
  [--multiplier=<COUNT>] \
  [--sourceIP=<IP>]
```

#### Parameters

##### `<REMOTE-IP>`
**Description:** Remote peer IP address to monitor  
**Format:** IPv4 address

##### `--interval=<MS>`
**Description:** BFD transmission interval in milliseconds  
**Default:** 300  
**Range:** 50-60000  
**Recommendation:** 100-1000ms for production

##### `--multiplier=<COUNT>`
**Description:** Detection multiplier (missed packets before declaring failure)  
**Default:** 3  
**Range:** 3-50  
**Usage:** Detection time = interval × multiplier

##### `--sourceIP=<IP>`
**Description:** Local source IP for BFD packets  
**Format:** IPv4 address  
**Usage:** Specify local interface IP

#### Examples

##### Example 1: Basic BFD Session

```bash
loxicmd create bfd 192.168.1.1 --interval=100 --multiplier=3
```

**Description:** Detect failures in 300ms (100ms × 3).

##### Example 2: Fast Detection

```bash
loxicmd create bfd 10.0.0.1 --interval=50 --multiplier=3
```

**Description:** Detect failures in 150ms (50ms × 3) for critical links.

##### Example 3: Conservative Detection

```bash
loxicmd create bfd 172.16.0.1 --interval=1000 --multiplier=5
```

**Description:** Detect failures in 5 seconds, less aggressive for WAN links.

---

### get bfd

Display BFD session status and statistics.

#### Syntax

```bash
loxicmd get bfd [-o {wide|json}]
```

#### Output Fields

| Field | Description |
|-------|-------------|
| REMOTE-IP | Peer IP address |
| STATE | Session state (up/down/init/admin-down) |
| INTERVAL | Transmission interval (ms) |
| MULTIPLIER | Detection multiplier |
| UPTIME | Time in current state |
| TX-PACKETS | Transmitted BFD packets |
| RX-PACKETS | Received BFD packets |

#### Examples

```bash
$ loxicmd get bfd

REMOTE-IP      STATE  INTERVAL  MULTIPLIER  UPTIME
192.168.1.1   up     100       3           5h23m
10.0.0.1      up     50        3           2h15m
172.16.0.1    down   1000      5           0s
```

---

### delete bfd

Remove a BFD session.

#### Syntax

```bash
loxicmd delete bfd <REMOTE-IP>
```

#### Examples

```bash
loxicmd delete bfd 192.168.1.1
```

---

### set bfd

Update BFD session parameters.

#### Syntax

```bash
loxicmd set bfd <REMOTE-IP> \
  [--interval=<MS>] \
  [--multiplier=<COUNT>]
```

#### Examples

```bash
# Increase detection sensitivity
loxicmd set bfd 192.168.1.1 --interval=50 --multiplier=3

# Reduce sensitivity for unstable link
loxicmd set bfd 192.168.1.1 --interval=500 --multiplier=10
```

---

## BGP Commands

### Overview

LoxiLB integrates with GoBGP to provide:
- **Service IP Advertisement** - Announce load balancer VIPs via BGP
- **Route Policies** - Control route advertisement and acceptance
- **Multiple Neighbors** - Peer with multiple BGP routers
- **4-byte ASN Support** - Modern BGP features

---

### create bgpneighbor

Add a BGP neighbor peer.

#### Syntax

```bash
loxicmd create bgpneighbor <NEIGHBOR-IP> \
  --remoteAs=<ASN> \
  [--remotePort=<PORT>]
```

#### Parameters

##### `<NEIGHBOR-IP>`
**Description:** BGP neighbor IP address  
**Format:** IPv4 or IPv6 address

##### `--remoteAs=<ASN>`
**Description:** Remote Autonomous System Number  
**Range:** 1-4294967295 (4-byte ASN)  
**Examples:** `65000`, `64512`

##### `--remotePort=<PORT>`
**Description:** BGP port on remote peer  
**Default:** 179

#### Examples

##### Example 1: Add BGP Peer

```bash
loxicmd create bgpneighbor 192.168.1.1 --remoteAs=65001
```

##### Example 2: Non-Standard Port

```bash
loxicmd create bgpneighbor 10.0.0.1 --remoteAs=65002 --remotePort=1179
```

##### Example 3: Multiple Peers

```bash
loxicmd create bgpneighbor 192.168.1.1 --remoteAs=65001
loxicmd create bgpneighbor 192.168.1.2 --remoteAs=65001
loxicmd create bgpneighbor 10.0.0.1 --remoteAs=65002
```

**Description:** Establish redundant BGP peering.

---

### get bgpneighbor

Display BGP neighbor status and statistics.

#### Syntax

```bash
loxicmd get bgpneighbor [-o {wide|json}]
```

#### Output Fields

| Field | Description |
|-------|-------------|
| NEIGHBOR-IP | Peer IP address |
| REMOTE-AS | Peer ASN |
| STATE | BGP session state (Established/Idle/Active/Connect) |
| UPTIME | Time in Established state |
| PREFIXES-RX | Received route count |
| PREFIXES-TX | Advertised route count |

#### Examples

```bash
$ loxicmd get bgpneighbor

NEIGHBOR-IP    REMOTE-AS  STATE        UPTIME   RX    TX
192.168.1.1   65001      Established  3h15m    25    10
192.168.1.2   65001      Established  3h12m    25    10
10.0.0.1      65002      Idle         0s       0     0
```

---

### delete bgpneighbor

Remove a BGP neighbor.

#### Syntax

```bash
loxicmd delete bgpneighbor <NEIGHBOR-IP>
```

#### Examples

```bash
loxicmd delete bgpneighbor 192.168.1.1
```

---

### create bgp global

Configure BGP global parameters.

#### Syntax

```bash
loxicmd create bgp global \
  --routerId=<ROUTER-ID> \
  --localAs=<ASN> \
  [--listenPort=<PORT>]
```

#### Parameters

##### `--routerId=<ROUTER-ID>`
**Description:** BGP router ID  
**Format:** IPv4 address format  
**Usage:** Unique identifier for this BGP speaker

##### `--localAs=<ASN>`
**Description:** Local Autonomous System Number  
**Range:** 1-4294967295

##### `--listenPort=<PORT>`
**Description:** BGP listening port  
**Default:** 179

#### Examples

##### Example 1: Basic BGP Configuration

```bash
loxicmd create bgp global \
  --routerId=1.1.1.1 \
  --localAs=65000
```

##### Example 2: Custom Port

```bash
loxicmd create bgp global \
  --routerId=1.1.1.1 \
  --localAs=65000 \
  --listenPort=1179
```

---

## BGP Policy Commands

### create bgp policy definedsets

Create prefix sets for use in BGP policies.

#### Syntax

```bash
loxicmd create bgp policy definedsets <TYPE> <NAME> \
  --prefixes=<PREFIX>[,<PREFIX>...]
```

#### Parameters

##### `<TYPE>`
**Description:** Defined set type  
**Value:** `prefix` (currently supported)

##### `<NAME>`
**Description:** Name for this prefix set  
**Format:** Alphanumeric string

##### `--prefixes=<PREFIX>`
**Description:** Comma-separated list of IP prefixes  
**Format:** CIDR notation with optional mask length range  
**Examples:**
- `192.168.0.0/16` - Exact match
- `10.0.0.0/8..16` - Match /8 through /16
- `0.0.0.0/0` - Default route

#### Examples

##### Example 1: Define Service Networks

```bash
loxicmd create bgp policy definedsets prefix service-networks \
  --prefixes=192.168.0.0/16,10.0.0.0/16
```

##### Example 2: Define Management Networks

```bash
loxicmd create bgp policy definedsets prefix mgmt-networks \
  --prefixes=172.16.0.0/12
```

---

### get bgp policy definedsets

Display BGP policy defined sets.

#### Syntax

```bash
loxicmd get bgp policy definedsets [<TYPE>] [<NAME>] [-o {wide|json}]
```

#### Examples

```bash
# List all defined sets
loxicmd get bgp policy definedsets

# Get specific prefix set
loxicmd get bgp policy definedsets prefix service-networks
```

---

### delete bgp policy definedsets

Remove a BGP policy defined set.

#### Syntax

```bash
loxicmd delete bgp policy definedsets <TYPE> <NAME>
```

#### Examples

```bash
loxicmd delete bgp policy definedsets prefix service-networks
```

---

### create bgp policy definitions

Create BGP routing policies.

#### Syntax

```bash
loxicmd create bgp policy definitions <POLICY-NAME> \
  --statement=<NAME> \
  --action={accept|reject} \
  --prefix-set=<SET-NAME>
```

#### Parameters

##### `<POLICY-NAME>`
**Description:** Policy name  
**Format:** Alphanumeric string

##### `--statement=<NAME>`
**Description:** Policy statement name  
**Usage:** Multiple statements can exist in one policy

##### `--action={accept|reject}`
**Description:** Action to take when matched

##### `--prefix-set=<SET-NAME>`
**Description:** Reference to defined prefix set

#### Examples

##### Example 1: Advertise Service Networks

```bash
# Create prefix set
loxicmd create bgp policy definedsets prefix service-ips \
  --prefixes=192.168.0.0/16

# Create policy
loxicmd create bgp policy definitions advertise-services \
  --statement=allow-services \
  --action=accept \
  --prefix-set=service-ips
```

##### Example 2: Block Private Networks

```bash
loxicmd create bgp policy definedsets prefix private-nets \
  --prefixes=10.0.0.0/8,172.16.0.0/12,192.168.0.0/16

loxicmd create bgp policy definitions block-private \
  --statement=deny-private \
  --action=reject \
  --prefix-set=private-nets
```

---

### get bgp policy definitions

Display BGP policy definitions.

#### Syntax

```bash
loxicmd get bgp policy definitions [<POLICY-NAME>] [-o {wide|json}]
```

#### Examples

```bash
# List all policies
loxicmd get bgp policy definitions

# Get specific policy
loxicmd get bgp policy definitions advertise-services
```

---

### delete bgp policy definitions

Remove a BGP policy definition.

#### Syntax

```bash
loxicmd delete bgp policy definitions <POLICY-NAME>
```

#### Examples

```bash
loxicmd delete bgp policy definitions advertise-services
```

---

### create bgp policy apply

Apply a BGP policy to a neighbor in a specific direction.

#### Syntax

```bash
loxicmd create bgp policy apply \
  --neighbor=<NEIGHBOR-IP> \
  --policy=<POLICY-NAME> \
  --type={import|export}
```

#### Parameters

##### `--neighbor=<NEIGHBOR-IP>`
**Description:** BGP neighbor to apply policy to

##### `--policy=<POLICY-NAME>`
**Description:** Policy to apply

##### `--type={import|export}`
**Description:** Policy direction  
**Values:**
- `import` - Apply to received routes
- `export` - Apply to advertised routes

#### Examples

##### Example 1: Export Policy

```bash
loxicmd create bgp policy apply \
  --neighbor=192.168.1.1 \
  --policy=advertise-services \
  --type=export
```

**Description:** Only advertise service networks to this neighbor.

##### Example 2: Import Policy

```bash
loxicmd create bgp policy apply \
  --neighbor=10.0.0.1 \
  --policy=block-private \
  --type=import
```

**Description:** Reject private network routes from this neighbor.

---

### delete bgp policy apply

Remove an applied BGP policy from a neighbor.

#### Syntax

```bash
loxicmd delete bgp policy apply \
  --neighbor=<NEIGHBOR-IP> \
  --policy=<POLICY-NAME> \
  --type={import|export}
```

#### Examples

```bash
loxicmd delete bgp policy apply \
  --neighbor=192.168.1.1 \
  --policy=advertise-services \
  --type=export
```

---

## Cluster State Commands

### get hastate

Display high availability cluster instance state.

#### Syntax

```bash
loxicmd get hastate [-o {wide|json}]
```

#### Description

Shows the current HA state of the LoxiLB cluster, including:
- Active/standby status
- Cluster membership
- State synchronization status

#### Output Fields

| Field | Description |
|-------|-------------|
| INSTANCE | Instance identifier |
| STATE | HA state (MASTER/BACKUP/FAULT) |
| PRIORITY | VRRP priority |
| VRID | Virtual Router ID |
| PEERS | Cluster peer information |

#### Examples

```bash
$ loxicmd get hastate

INSTANCE  STATE   PRIORITY  VRID  PEERS
loxilb-1  MASTER  100       51    loxilb-2, loxilb-3
```

---

## High Availability Configuration Examples

### Example 1: Complete BGP Setup with BFD

```bash
# Step 1: Configure BGP global settings
loxicmd create bgp global \
  --routerId=1.1.1.1 \
  --localAs=65000

# Step 2: Add BGP neighbors
loxicmd create bgpneighbor 192.168.1.1 --remoteAs=65001
loxicmd create bgpneighbor 192.168.1.2 --remoteAs=65001

# Step 3: Create BFD sessions for fast failover
loxicmd create bfd 192.168.1.1 --interval=100 --multiplier=3
loxicmd create bfd 192.168.1.2 --interval=100 --multiplier=3

# Step 4: Define service IP prefix set
loxicmd create bgp policy definedsets prefix service-ips \
  --prefixes=192.168.100.0/24,192.168.101.0/24

# Step 5: Create export policy
loxicmd create bgp policy definitions advertise-lb-services \
  --statement=allow-lb \
  --action=accept \
  --prefix-set=service-ips

# Step 6: Apply policy to neighbors
loxicmd create bgp policy apply \
  --neighbor=192.168.1.1 \
  --policy=advertise-lb-services \
  --type=export

loxicmd create bgp policy apply \
  --neighbor=192.168.1.2 \
  --policy=advertise-lb-services \
  --type=export

# Step 7: Create load balancer with BGP announcement
loxicmd create lb 192.168.100.10 \
  --tcp=80:8080 \
  --endpoints=10.0.0.1:1,10.0.0.2:1 \
  --bgp

# Step 8: Verify BGP status
loxicmd get bgpneighbor
loxicmd get bfd
```

### Example 2: Selective Route Advertisement

```bash
# Advertise only production services, block others
loxicmd create bgp policy definedsets prefix prod-services \
  --prefixes=192.168.100.0/24

loxicmd create bgp policy definedsets prefix dev-services \
  --prefixes=192.168.200.0/24

# Allow production
loxicmd create bgp policy definitions prod-policy \
  --statement=allow-prod \
  --action=accept \
  --prefix-set=prod-services

# Block development
loxicmd create bgp policy definitions prod-policy \
  --statement=block-dev \
  --action=reject \
  --prefix-set=dev-services

# Apply to neighbor
loxicmd create bgp policy apply \
  --neighbor=192.168.1.1 \
  --policy=prod-policy \
  --type=export
```

### Example 3: Multi-Site BGP with Different ASNs

```bash
# Configure for multi-site
loxicmd create bgp global --routerId=1.1.1.1 --localAs=65000

# Site 1 peers (AS 65001)
loxicmd create bgpneighbor 10.1.0.1 --remoteAs=65001
loxicmd create bgpneighbor 10.1.0.2 --remoteAs=65001

# Site 2 peers (AS 65002)
loxicmd create bgpneighbor 10.2.0.1 --remoteAs=65002
loxicmd create bgpneighbor 10.2.0.2 --remoteAs=65002

# Monitor all with BFD
for ip in 10.1.0.1 10.1.0.2 10.2.0.1 10.2.0.2; do
  loxicmd create bfd $ip --interval=200 --multiplier=3
done
```

---

## Troubleshooting

### BFD Not Establishing

```bash
# Check BFD state
loxicmd get bfd

# Common issues:
# 1. Remote peer not configured for BFD
# 2. Firewall blocking UDP 3784
# 3. Incorrect interval/multiplier mismatch
# 4. Source IP routing issues

# Verify connectivity
ping <REMOTE-IP>

# Check firewall
sudo iptables -L -n | grep 3784
```

### BGP Session Not Establishing

```bash
# Check BGP state
loxicmd get bgpneighbor

# Common issues:
# 1. TCP port 179 blocked
# 2. ASN mismatch
# 3. Router ID conflict
# 4. Authentication mismatch (if configured)

# Test TCP connectivity
telnet <NEIGHBOR-IP> 179

# Verify local configuration
loxicmd get bgpneighbor -o json
```

### Routes Not Being Advertised

```bash
# Check if BGP is enabled on load balancer
loxicmd get lb -o wide | grep bgp

# Verify BGP policies
loxicmd get bgp policy definitions
loxicmd get bgp policy definedsets

# Check applied policies
loxicmd get bgp policy apply

# Ensure LB has --bgp flag
loxicmd create lb 192.168.100.10 --tcp=80:8080 --endpoints=10.0.0.1:1 --bgp
```

---

## Related Commands

- [`create lb --bgp`](./02_LOADBALANCER_COMMANDS.md#--bgp) - Enable BGP for load balancer
- [`get route`](./04_NETWORK_COMMANDS.md#get-route) - View routing table
- [`get hastate`](#get-hastate) - Check cluster state

---

## API Mapping

| CLI Command | HTTP Method | API Endpoint |
|-------------|-------------|--------------|
| `create bfd` | POST | `/config/bfd` |
| `get bfd` | GET | `/config/bfd/all` |
| `delete bfd` | DELETE | `/config/bfd/remoteIP/{remote_ip}` |
| `create bgpneighbor` | POST | `/config/bgp/neigh` |
| `get bgpneighbor` | GET | `/config/bgp/neigh/all` |
| `delete bgpneighbor` | DELETE | `/config/bgp/neigh/{ip_address}` |
| `create bgp global` | POST | `/config/bgp/global` |
| `create bgp policy definedsets` | POST | `/config/bgp/policy/definedsets/{type}` |
| `get bgp policy definedsets` | GET | `/config/bgp/policy/definedsets/{type}/{name}` |
| `delete bgp policy definedsets` | DELETE | `/config/bgp/policy/definedsets/{type}/{name}` |
| `create bgp policy definitions` | POST | `/config/bgp/policy/definitions` |
| `get bgp policy definitions` | GET | `/config/bgp/policy/definitions/all` |
| `delete bgp policy definitions` | DELETE | `/config/bgp/policy/definitions/{policy_name}` |
| `create bgp policy apply` | POST | `/config/bgp/policy/apply` |
| `delete bgp policy apply` | DELETE | `/config/bgp/policy/apply` |
| `get hastate` | GET | `/config/cistate/all` |

---

**[← Back: Tracing Commands](./06_TRACING_COMMANDS.md)** | **[Back to Index](./00_CLI_REFERENCE_INDEX.md)** | **[Next: Advanced Commands →](./08_ADVANCED_COMMANDS.md)**
