# Network Configuration Commands Reference

**Category:** Network Configuration  
**Command Prefixes:** `route`, `vlan`, `vxlan`, `ipaddress`, `neighbor`, `fdb`

---

## Command Summary

| Command | Description |
|---------|-------------|
| [`create route`](#create-route) | Add static route |
| [`get route`](#get-route) | Display routing table |
| [`delete route`](#delete-route) | Remove static route |
| [`create vlan`](#create-vlan) | Create VLAN interface |
| [`get vlan`](#get-vlan) | Display VLAN configuration |
| [`delete vlan`](#delete-vlan) | Remove VLAN interface |
| [`create vlan member`](#create-vlan-member) | Add port to VLAN |
| [`delete vlan member`](#delete-vlan-member) | Remove port from VLAN |
| [`create vxlan`](#create-vxlan) | Create VXLAN tunnel |
| [`get vxlan`](#get-vxlan) | Display VXLAN configuration |
| [`delete vxlan`](#delete-vxlan) | Remove VXLAN tunnel |
| [`create vxlan peer`](#create-vxlan-peer) | Add VXLAN remote endpoint |
| [`delete vxlan peer`](#delete-vxlan-peer) | Remove VXLAN peer |
| [`create ipaddress`](#create-ipaddress) | Assign IP to interface |
| [`get ipaddress`](#get-ipaddress) | Display IP addresses |
| [`delete ipaddress`](#delete-ipaddress) | Remove IP from interface |
| [`create neighbor`](#create-neighbor) | Add ARP/NDP entry |
| [`get neighbor`](#get-neighbor) | Display neighbor table |
| [`delete neighbor`](#delete-neighbor) | Remove neighbor entry |
| [`create fdb`](#create-fdb) | Add MAC forwarding entry |
| [`get fdb`](#get-fdb) | Display forwarding database |
| [`delete fdb`](#delete-fdb) | Remove FDB entry |

---

## Route Commands

### create route

Add a static route to the routing table.

#### Syntax

```bash
loxicmd create route <DESTINATION-CIDR> <GATEWAY> [--proto=static]
```

#### Parameters

##### `<DESTINATION-CIDR>`
**Description:** Destination network in CIDR notation  
**Format:** `<IP>/<prefix_length>`  
**Examples:** `192.168.212.0/24`, `10.0.0.0/8`, `2001:db8::/32`

##### `<GATEWAY>`
**Description:** Next-hop gateway IP address  
**Format:** IPv4 or IPv6 address  
**Examples:** `172.17.0.254`, `2001:db8::1`

##### `--proto=static`
**Description:** Route protocol specification  
**Default:** None  
**Value:** `static` - Mark as static route

#### Examples

##### Example 1: Basic Static Route

```bash
loxicmd create route 192.168.212.0/24 172.17.0.254 --proto=static
```

**Description:** Route 192.168.212.0/24 network via 172.17.0.254 gateway.

##### Example 2: Default Route

```bash
loxicmd create route 0.0.0.0/0 192.168.1.1 --proto=static
```

**Description:** Set default gateway.

##### Example 3: IPv6 Route

```bash
loxicmd create route 2001:db8:1::/64 2001:db8::1 --proto=static
```

**Description:** IPv6 static route.

##### Example 4: Host Route

```bash
loxicmd create route 10.0.0.5/32 172.16.0.1 --proto=static
```

**Description:** Specific host route.

---

### get route

Display the routing table.

#### Syntax

```bash
loxicmd get route [-o {wide|json}]
```

#### Output Fields

| Field | Description |
|-------|-------------|
| DESTINATION | Destination network (CIDR) |
| GATEWAY | Next-hop IP address |
| PROTOCOL | Route protocol (static, connected, etc.) |
| METRIC | Route metric/preference |

#### Examples

```bash
# Display all routes
loxicmd get route

# JSON output
loxicmd get route -o json
```

**Sample Output:**
```
DESTINATION          GATEWAY         PROTOCOL  METRIC
192.168.212.0/24     172.17.0.254   static    0
10.0.0.0/8          192.168.1.1    static    0
0.0.0.0/0           192.168.1.1    static    0
```

---

### delete route

Remove a static route from the routing table.

#### Syntax

```bash
loxicmd delete route <DESTINATION-CIDR> [<GATEWAY>]
```

#### Parameters

##### `<DESTINATION-CIDR>`
**Description:** Destination network to remove  
**Format:** `<IP>/<prefix_length>`

##### `<GATEWAY>` (Optional)
**Description:** Gateway specification for specific route  
**Usage:** Required if multiple routes exist for same destination

#### Examples

```bash
# Delete route by destination
loxicmd delete route 192.168.212.0/24

# Delete specific route
loxicmd delete route 192.168.212.0/24 172.17.0.254

# Delete default route
loxicmd delete route 0.0.0.0/0
```

---

## VLAN Commands

### create vlan

Create a VLAN bridge interface.

#### Syntax

```bash
loxicmd create vlan <VID>
```

#### Parameters

##### `<VID>`
**Description:** VLAN ID  
**Range:** 1-4094  
**Type:** Integer

#### Examples

##### Example 1: Create VLAN 100

```bash
loxicmd create vlan 100
```

**Description:** Creates VLAN interface vlan100.  
**Equivalent to:** `brctl addbr vlan100`

##### Example 2: Multiple VLANs

```bash
loxicmd create vlan 10
loxicmd create vlan 20
loxicmd create vlan 30
```

**Description:** Create multiple VLAN interfaces.

---

### get vlan

Display VLAN configuration.

#### Syntax

```bash
loxicmd get vlan [-o {wide|json}]
```

#### Output Fields

| Field | Description |
|-------|-------------|
| VID | VLAN ID |
| MEMBERS | Member ports |
| TAGGED | Tagged/untagged status |
| STATE | Interface state (up/down) |

#### Examples

```bash
# List all VLANs
loxicmd get vlan

# JSON output
loxicmd get vlan -o json
```

**Sample Output:**
```
VID   MEMBERS              TAGGED     STATE
100   eth1,eth2           tagged     up
200   eth3                untagged   up
```

---

### delete vlan

Remove a VLAN interface.

#### Syntax

```bash
loxicmd delete vlan <VID>
```

#### Examples

```bash
# Delete VLAN 100
loxicmd delete vlan 100
```

**Note:** Remove all member ports before deleting VLAN.

---

### create vlan member

Add a physical port to a VLAN.

#### Syntax

```bash
loxicmd create vlan <VID> member <INTERFACE> --tagged={true|false}
```

#### Parameters

##### `<VID>`
**Description:** VLAN ID  
**Range:** 1-4094

##### `<INTERFACE>`
**Description:** Physical interface name  
**Format:** Interface name (e.g., `eth0`, `ens3`)

##### `--tagged={true|false}`
**Description:** Port tagging mode  
**Values:**
- `true` - Tagged port (802.1Q tagging)
- `false` - Untagged/access port

#### Examples

##### Example 1: Add Tagged Port

```bash
loxicmd create vlan 100 member eth1 --tagged=true
```

**Description:** Add eth1 as tagged member of VLAN 100.

##### Example 2: Add Untagged Port

```bash
loxicmd create vlan 100 member eth2 --tagged=false
```

**Description:** Add eth2 as access port (untagged) for VLAN 100.

##### Example 3: Trunk Port Configuration

```bash
# Add interface to multiple VLANs (trunk)
loxicmd create vlan 10 member eth0 --tagged=true
loxicmd create vlan 20 member eth0 --tagged=true
loxicmd create vlan 30 member eth0 --tagged=true
```

**Description:** Configure eth0 as trunk port carrying VLANs 10, 20, 30.

---

### delete vlan member

Remove a port from a VLAN.

#### Syntax

```bash
loxicmd delete vlan <VID> member <INTERFACE> --tagged={true|false}
```

#### Examples

```bash
# Remove tagged member
loxicmd delete vlan 100 member eth1 --tagged=true

# Remove untagged member
loxicmd delete vlan 100 member eth2 --tagged=false
```

---

## VXLAN Commands

### create vxlan

Create a VXLAN tunnel interface.

#### Syntax

```bash
loxicmd create vxlan <VNI> --endpoint=<LOCAL-IP> [--remote=<REMOTE-IP>]
```

#### Parameters

##### `<VNI>`
**Description:** VXLAN Network Identifier  
**Range:** 1-16777215 (24-bit)  
**Type:** Integer

##### `--endpoint=<LOCAL-IP>`
**Description:** Local VTEP (VXLAN Tunnel Endpoint) IP address  
**Format:** IPv4 address

##### `--remote=<REMOTE-IP>` (Optional)
**Description:** Remote VTEP IP for point-to-point tunnel  
**Format:** IPv4 address

#### Examples

##### Example 1: Create VXLAN Interface

```bash
loxicmd create vxlan 1000 --endpoint=10.0.0.1
```

**Description:** Create VXLAN with VNI 1000, local endpoint 10.0.0.1.

##### Example 2: Point-to-Point VXLAN

```bash
loxicmd create vxlan 2000 --endpoint=10.0.0.1 --remote=10.0.0.2
```

**Description:** Direct VXLAN tunnel between two endpoints.

---

### get vxlan

Display VXLAN configuration.

#### Syntax

```bash
loxicmd get vxlan [-o {wide|json}]
```

#### Output Fields

| Field | Description |
|-------|-------------|
| VNI | VXLAN Network ID |
| ENDPOINT | Local VTEP IP |
| PEERS | Remote VTEP IPs |
| STATE | Tunnel state |

#### Examples

```bash
# List all VXLAN tunnels
loxicmd get vxlan

# JSON output
loxicmd get vxlan -o json
```

**Sample Output:**
```
VNI    ENDPOINT    PEERS                        STATE
1000   10.0.0.1   10.0.0.2, 10.0.0.3          up
2000   10.0.0.1   10.0.0.4                     up
```

---

### delete vxlan

Remove a VXLAN tunnel.

#### Syntax

```bash
loxicmd delete vxlan <VNI>
```

#### Examples

```bash
# Delete VXLAN 1000
loxicmd delete vxlan 1000
```

---

### create vxlan peer

Add a remote VTEP endpoint to an existing VXLAN tunnel.

#### Syntax

```bash
loxicmd create vxlan <VNI> peer <REMOTE-IP>
```

#### Parameters

##### `<VNI>`
**Description:** Existing VXLAN Network Identifier

##### `<REMOTE-IP>`
**Description:** Remote VTEP IP address to add

#### Examples

##### Example 1: Add Single Peer

```bash
loxicmd create vxlan 1000 peer 10.0.0.2
```

**Description:** Add 10.0.0.2 as remote peer for VXLAN 1000.

##### Example 2: Multi-Peer VXLAN

```bash
# Create VXLAN
loxicmd create vxlan 1000 --endpoint=10.0.0.1

# Add multiple peers
loxicmd create vxlan 1000 peer 10.0.0.2
loxicmd create vxlan 1000 peer 10.0.0.3
loxicmd create vxlan 1000 peer 10.0.0.4
```

**Description:** Configure VXLAN with multiple remote endpoints (multicast-like).

---

### delete vxlan peer

Remove a remote VTEP from a VXLAN tunnel.

#### Syntax

```bash
loxicmd delete vxlan <VNI> peer <REMOTE-IP>
```

#### Examples

```bash
# Remove specific peer
loxicmd delete vxlan 1000 peer 10.0.0.2
```

---

## IP Address Commands

### create ipaddress

Assign an IP address to a network interface.

#### Syntax

```bash
loxicmd create ipaddress <IP>/<PREFIX> dev <INTERFACE>
```

#### Parameters

##### `<IP>/<PREFIX>`
**Description:** IP address with prefix length  
**Format:** `<IP_address>/<prefix_length>`  
**Examples:** `192.168.1.10/24`, `10.0.0.1/8`, `2001:db8::1/64`

##### `dev <INTERFACE>`
**Description:** Target interface name  
**Format:** Interface name (e.g., `eth0`, `vlan100`)

#### Examples

##### Example 1: Assign IPv4 Address

```bash
loxicmd create ipaddress 192.168.1.10/24 dev eth0
```

**Description:** Assign 192.168.1.10/24 to eth0.

##### Example 2: Assign IPv6 Address

```bash
loxicmd create ipaddress 2001:db8::1/64 dev eth0
```

**Description:** Assign IPv6 address to eth0.

##### Example 3: Multiple IPs on Interface

```bash
loxicmd create ipaddress 192.168.1.10/24 dev eth0
loxicmd create ipaddress 192.168.1.11/24 dev eth0
loxicmd create ipaddress 192.168.1.12/24 dev eth0
```

**Description:** Multiple IP addresses on same interface (IP aliasing).

##### Example 4: VLAN Interface IP

```bash
# Create VLAN first
loxicmd create vlan 100

# Assign IP to VLAN
loxicmd create ipaddress 10.0.100.1/24 dev vlan100
```

**Description:** Configure IP on VLAN interface.

---

### get ipaddress

Display IP addresses configured on interfaces.

#### Syntax

```bash
loxicmd get ipaddress [-o {wide|json}]
```

#### Output Fields

| Field | Description |
|-------|-------------|
| INTERFACE | Interface name |
| IP-ADDRESS | IP address with prefix |
| SCOPE | Address scope (global/link/host) |
| STATE | Interface state |

#### Examples

```bash
# List all IP addresses
loxicmd get ipaddress

# JSON output
loxicmd get ipaddress -o json
```

**Sample Output:**
```
INTERFACE  IP-ADDRESS         SCOPE   STATE
eth0       192.168.1.10/24   global  up
vlan100    10.0.100.1/24     global  up
lo         127.0.0.1/8       host    up
```

---

### delete ipaddress

Remove an IP address from an interface.

#### Syntax

```bash
loxicmd delete ipaddress <IP>/<PREFIX> dev <INTERFACE>
```

#### Examples

```bash
# Remove IP address
loxicmd delete ipaddress 192.168.1.10/24 dev eth0

# Remove IPv6 address
loxicmd delete ipaddress 2001:db8::1/64 dev eth0
```

---

## Neighbor Commands

### create neighbor

Add a static ARP (IPv4) or NDP (IPv6) entry.

#### Syntax

```bash
loxicmd create neighbor <IP> dev <INTERFACE> --mac=<MAC-ADDRESS>
```

#### Parameters

##### `<IP>`
**Description:** Neighbor IP address  
**Format:** IPv4 or IPv6 address

##### `dev <INTERFACE>`
**Description:** Interface where neighbor is reachable

##### `--mac=<MAC-ADDRESS>`
**Description:** MAC address of neighbor  
**Format:** Six colon-separated hex octets  
**Example:** `00:11:22:33:44:55`

#### Examples

##### Example 1: Add Static ARP Entry

```bash
loxicmd create neighbor 192.168.1.100 dev eth0 --mac=00:11:22:33:44:55
```

**Description:** Static ARP entry for 192.168.1.100.

##### Example 2: Add IPv6 Neighbor

```bash
loxicmd create neighbor 2001:db8::2 dev eth0 --mac=aa:bb:cc:dd:ee:ff
```

**Description:** Static NDP entry for IPv6 address.

##### Example 3: Gateway MAC Entry

```bash
loxicmd create neighbor 192.168.1.1 dev eth0 --mac=00:50:56:ab:cd:ef
```

**Description:** Ensure gateway MAC is always available.

---

### get neighbor

Display the neighbor table (ARP/NDP cache).

#### Syntax

```bash
loxicmd get neighbor [-o {wide|json}]
```

#### Output Fields

| Field | Description |
|-------|-------------|
| IP-ADDRESS | Neighbor IP |
| MAC-ADDRESS | Hardware address |
| INTERFACE | Interface name |
| STATE | Entry state (reachable/stale/delay) |
| TYPE | static or dynamic |

#### Examples

```bash
# Display neighbor table
loxicmd get neighbor

# JSON output
loxicmd get neighbor -o json
```

**Sample Output:**
```
IP-ADDRESS       MAC-ADDRESS        INTERFACE  STATE       TYPE
192.168.1.1     00:50:56:ab:cd:ef  eth0       reachable   static
192.168.1.100   00:11:22:33:44:55  eth0       reachable   static
192.168.1.50    aa:bb:cc:dd:ee:ff  eth0       stale       dynamic
```

---

### delete neighbor

Remove a neighbor entry.

#### Syntax

```bash
loxicmd delete neighbor <IP> dev <INTERFACE>
```

#### Examples

```bash
# Delete ARP entry
loxicmd delete neighbor 192.168.1.100 dev eth0

# Delete IPv6 neighbor
loxicmd delete neighbor 2001:db8::2 dev eth0
```

---

## FDB Commands

### create fdb

Add a MAC address to the forwarding database.

#### Syntax

```bash
loxicmd create fdb <MAC-ADDRESS> dev <INTERFACE> [--vlan=<VID>]
```

#### Parameters

##### `<MAC-ADDRESS>`
**Description:** MAC address to add  
**Format:** Six colon-separated hex octets

##### `dev <INTERFACE>`
**Description:** Interface or bridge

##### `--vlan=<VID>` (Optional)
**Description:** VLAN ID for VLAN-aware bridge  
**Range:** 1-4094

#### Examples

##### Example 1: Add Static FDB Entry

```bash
loxicmd create fdb 00:11:22:33:44:55 dev eth0
```

**Description:** Static MAC forwarding entry.

##### Example 2: VLAN-Aware FDB

```bash
loxicmd create fdb aa:bb:cc:dd:ee:ff dev vlan100 --vlan=100
```

**Description:** MAC forwarding for specific VLAN.

##### Example 3: Multiple FDB Entries

```bash
loxicmd create fdb 00:11:22:33:44:55 dev eth1
loxicmd create fdb 00:11:22:33:44:66 dev eth1
loxicmd create fdb 00:11:22:33:44:77 dev eth2
```

**Description:** Configure MAC address table.

---

### get fdb

Display the forwarding database.

#### Syntax

```bash
loxicmd get fdb [-o {wide|json}]
```

#### Output Fields

| Field | Description |
|-------|-------------|
| MAC-ADDRESS | Hardware address |
| INTERFACE | Port/interface |
| VLAN | VLAN ID (if applicable) |
| TYPE | static or learned |

#### Examples

```bash
# Display FDB
loxicmd get fdb

# JSON output
loxicmd get fdb -o json
```

**Sample Output:**
```
MAC-ADDRESS        INTERFACE  VLAN  TYPE
00:11:22:33:44:55  eth1       -     static
aa:bb:cc:dd:ee:ff  vlan100    100   static
11:22:33:44:55:66  eth0       -     learned
```

---

### delete fdb

Remove a MAC address from the forwarding database.

#### Syntax

```bash
loxicmd delete fdb <MAC-ADDRESS> dev <INTERFACE>
```

#### Examples

```bash
# Delete FDB entry
loxicmd delete fdb 00:11:22:33:44:55 dev eth1

# Delete VLAN FDB entry
loxicmd delete fdb aa:bb:cc:dd:ee:ff dev vlan100
```

---

## Network Configuration Scenarios

### Scenario 1: Basic L3 Network Setup

```bash
# 1. Assign IP addresses
loxicmd create ipaddress 192.168.1.10/24 dev eth0
loxicmd create ipaddress 10.0.0.1/24 dev eth1

# 2. Add default route
loxicmd create route 0.0.0.0/0 192.168.1.1 --proto=static

# 3. Add internal network routes
loxicmd create route 10.0.1.0/24 10.0.0.254 --proto=static

# 4. Configure static ARP for gateway
loxicmd create neighbor 192.168.1.1 dev eth0 --mac=00:50:56:ab:cd:ef
```

### Scenario 2: VLAN Segmentation

```bash
# 1. Create VLANs
loxicmd create vlan 10    # Management
loxicmd create vlan 20    # Production
loxicmd create vlan 30    # Development

# 2. Assign IPs to VLANs
loxicmd create ipaddress 10.0.10.1/24 dev vlan10
loxicmd create ipaddress 10.0.20.1/24 dev vlan20
loxicmd create ipaddress 10.0.30.1/24 dev vlan30

# 3. Configure trunk port
loxicmd create vlan 10 member eth1 --tagged=true
loxicmd create vlan 20 member eth1 --tagged=true
loxicmd create vlan 30 member eth1 --tagged=true

# 4. Configure access ports
loxicmd create vlan 10 member eth2 --tagged=false  # Management only
loxicmd create vlan 20 member eth3 --tagged=false  # Production only
```

### Scenario 3: VXLAN Overlay Network

```bash
# 1. Create VXLAN tunnels
loxicmd create vxlan 1000 --endpoint=10.0.0.1
loxicmd create vxlan 2000 --endpoint=10.0.0.1

# 2. Add remote VTEPs
loxicmd create vxlan 1000 peer 10.0.0.2
loxicmd create vxlan 1000 peer 10.0.0.3
loxicmd create vxlan 2000 peer 10.0.0.2

# 3. Bridge VXLANs to VLANs (if needed)
loxicmd create vlan 100
loxicmd create vlan 100 member vxlan1000 --tagged=false

# 4. Assign IPs to VXLAN interfaces
loxicmd create ipaddress 192.168.100.1/24 dev vxlan1000
```

---

## Related Commands

- [`create lb`](./02_LOADBALANCER_COMMANDS.md) - Requires properly configured network interfaces
- [`get port`](./06_TRACING_COMMANDS.md#get-port) - Display interface statistics
- [`create firewall`](./03_SECURITY_COMMANDS.md) - Uses interface names for filtering

---

## API Mapping

| CLI Command | HTTP Method | API Endpoint |
|-------------|-------------|--------------|
| `create route` | POST | `/config/route` |
| `get route` | GET | `/config/route/all` |
| `delete route` | DELETE | `/config/route/destinationIPNet/{ip}/{mask}` |
| `create vlan` | POST | `/config/vlan` |
| `get vlan` | GET | `/config/vlan/all` |
| `delete vlan` | DELETE | `/config/vlan/{vlan_id}` |
| `create vlan member` | POST | `/config/vlan/{vlan_id}/member` |
| `delete vlan member` | DELETE | `/config/vlan/{vlan_id}/member/{if_name}/tagged/{tagged}` |
| `create vxlan` | POST | `/config/tunnel/vxlan` |
| `get vxlan` | GET | `/config/tunnel/vxlan/all` |
| `delete vxlan` | DELETE | `/config/tunnel/vxlan/{vxlanID}` |
| `create vxlan peer` | POST | `/config/tunnel/vxlan/{vxlanID}/peer` |
| `delete vxlan peer` | DELETE | `/config/tunnel/vxlan/{vxlanID}/peer/{PeerIP}` |
| `create ipaddress` | POST | `/config/ipv4address` |
| `get ipaddress` | GET | `/config/ipv4address/all` |
| `delete ipaddress` | DELETE | `/config/ipv4address/{ip}/{mask}/dev/{if_name}` |
| `create neighbor` | POST | `/config/neighbor` |
| `get neighbor` | GET | `/config/neighbor/all` |
| `delete neighbor` | DELETE | `/config/neighbor/{ip}/dev/{if_name}` |
| `create fdb` | POST | `/config/fdb` |
| `get fdb` | GET | `/config/fdb/all` |
| `delete fdb` | DELETE | `/config/fdb/{mac}/dev/{if_name}` |

---

**[← Back: Security Commands](./03_SECURITY_COMMANDS.md)** | **[Back to Index](./00_CLI_REFERENCE_INDEX.md)** | **[Next: SSL/TLS Commands →](./05_SSL_TLS_COMMANDS.md)**
