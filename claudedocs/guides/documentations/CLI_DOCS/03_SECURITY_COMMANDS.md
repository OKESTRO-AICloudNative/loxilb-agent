# Security Commands Reference

**Category:** Security and Firewall  
**Command Prefixes:** `firewall`, `fw`, `ipfilter`, `synflood`, `securityrate`

---

## Command Summary

| Command | Description |
|---------|-------------|
| [`create firewall`](#create-firewall) | Create firewall rule |
| [`get firewall`](#get-firewall) | Display firewall rules |
| [`delete firewall`](#delete-firewall) | Remove firewall rule |
| [`create ipfilter`](#create-ipfilter) | Create IP whitelist/blacklist |
| [`get ipfilter`](#get-ipfilter) | Display IP filter rules |
| [`delete ipfilter`](#delete-ipfilter) | Remove IP filter rule |
| [`create synflood`](#create-synflood) | Configure SYN flood protection |
| [`get synflood`](#get-synflood) | Display SYN flood status |
| [`delete synflood`](#delete-synflood) | Disable SYN flood protection |
| [`create securityrate`](#create-securityrate) | Configure unified rate limiting |
| [`get securityrate`](#get-securityrate) | Display rate limiting status |
| [`delete securityrate`](#delete-securityrate) | Disable rate limiting |
| [`reset securityrate stats`](#reset-securityrate-stats) | Reset rate limiting statistics |

---

## Firewall Commands

### create firewall

Create a firewall rule to allow, drop, trap, redirect, or SNAT traffic.

#### Syntax

```bash
loxicmd create firewall \
  --firewallRule=<ruleKey>:<ruleValue>[,<ruleKey>:<ruleValue>...] \
  {--allow|--drop|--trap} \
  [--redirect=<portName>] \
  [--snat=<ip>[,<port>]] \
  [--record] \
  [--setmark=<value>] \
  [--egress]
```

#### Parameters

##### Required Parameters

###### `--firewallRule=<key>:<value>[,...]`
**Description:** Firewall rule matching criteria  
**Format:** Comma-separated key:value pairs

**Available Rule Keys:**

| Key | Type | Description | Example |
|-----|------|-------------|---------|
| `sourceIP` | CIDR | Source IP address/subnet | `1.2.3.4/32`, `10.0.0.0/8` |
| `destinationIP` | CIDR | Destination IP address/subnet | `192.168.1.0/24` |
| `minSourcePort` | Integer | Minimum source port | `1024` |
| `maxSourcePort` | Integer | Maximum source port | `65535` |
| `minDestinationPort` | Integer | Minimum destination port | `80` |
| `maxDestinationPort` | Integer | Maximum destination port | `443` |
| `protocol` | Integer | IP protocol number (6=TCP, 17=UDP, 1=ICMP) | `6` |
| `portName` | String | Incoming interface name | `eth0` |
| `preference` | Integer | Rule priority (higher = higher priority) | `100` |

**Examples:**
```bash
--firewallRule="sourceIP:1.2.3.4/32,destinationIP:5.6.7.8/32,preference:200"
--firewallRule="sourceIP:10.0.0.0/8,protocol:6,minDestinationPort:80,maxDestinationPort:443"
--firewallRule="sourceIP:3ffe::1/128,destinationIP:2001:db8::/32"
```

##### Action Flags (One Required)

###### `--allow`
**Description:** Permit matching traffic  
**Usage:** Whitelist rule

```bash
--allow                          # Allow traffic
```

###### `--drop`
**Description:** Silently drop matching traffic  
**Usage:** Blacklist rule (no ICMP response)

```bash
--drop                           # Drop packets
```

###### `--trap`
**Description:** Trap matching traffic for inspection  
**Usage:** Send to userspace for analysis

```bash
--trap                           # Trap packets
```

##### Optional Action Parameters

###### `--redirect=<portName>`
**Description:** Redirect matching traffic to specified interface  
**Format:** Interface name (e.g., `eth1`, `vlan100`)  
**Usage:** Traffic forwarding to alternate path

```bash
--redirect=eth1                  # Redirect to eth1
```

###### `--snat=<ip>[,<port>]`
**Description:** Source NAT configuration  
**Format:** `<IP_address>[,<port>]`  
**Usage:** Translate source IP (and optionally port)

```bash
--snat=10.10.10.1                # SNAT to 10.10.10.1 (keep original port)
--snat=10.10.10.1,3030           # SNAT to 10.10.10.1:3030
```

##### Optional Modifiers

###### `--record`
**Description:** Record/log matching packets  
**Default:** Disabled  
**Usage:** Audit logging

```bash
--record                         # Enable packet logging
```

###### `--setmark=<value>`
**Description:** Set firewall mark on matching packets  
**Type:** Unsigned 32-bit integer  
**Usage:** Integration with iptables/routing

```bash
--setmark=10                     # Set fwmark to 10
```

###### `--egress`
**Description:** Apply to egress (outbound) traffic  
**Default:** Ingress  
**Usage:** For non-K8s outbound traffic filtering

```bash
--egress                         # Egress firewall rule
```

#### Examples

##### Example 1: Allow Specific IP

```bash
loxicmd create firewall \
  --firewallRule="sourceIP:1.2.3.2/32,destinationIP:2.3.1.2/32,preference:200" \
  --allow
```

**Description:** Allow traffic from 1.2.3.2 to 2.3.1.2.

##### Example 2: Drop with Logging

```bash
loxicmd create firewall \
  --firewallRule="sourceIP:192.168.1.100/32,preference:100" \
  --drop \
  --record
```

**Description:** Drop and log all traffic from 192.168.1.100.

##### Example 3: Block IPv6 Subnet

```bash
loxicmd create firewall \
  --firewallRule="sourceIP:3ffe::1/128" \
  --drop
```

**Description:** Block traffic from IPv6 address.

##### Example 4: Port-Based Filtering

```bash
loxicmd create firewall \
  --firewallRule="protocol:6,minDestinationPort:22,maxDestinationPort:22,preference:300" \
  --drop
```

**Description:** Block SSH (TCP port 22) traffic.

##### Example 5: Redirect to Honeypot

```bash
loxicmd create firewall \
  --firewallRule="sourceIP:1.2.3.4/32,preference:500" \
  --redirect=honeypot-vlan
```

**Description:** Redirect suspicious traffic to honeypot interface.

##### Example 6: SNAT for Outbound

```bash
loxicmd create firewall \
  --firewallRule="sourceIP:192.168.1.0/24,destinationIP:8.8.8.8/32,preference:150" \
  --snat=1.2.3.4,5000 \
  --egress
```

**Description:** SNAT outbound traffic to 1.2.3.4:5000.

##### Example 7: Allow with Firewall Mark

```bash
loxicmd create firewall \
  --firewallRule="sourceIP:10.0.0.0/8,preference:200" \
  --allow \
  --setmark=100
```

**Description:** Allow and mark packets for policy routing.

---

### get firewall

Display configured firewall rules.

#### Syntax

```bash
loxicmd get firewall [-o {wide|json}]
```

#### Output Fields

| Field | Description |
|-------|-------------|
| SOURCE-IP | Source IP/CIDR |
| DEST-IP | Destination IP/CIDR |
| SRC-PORT | Source port range |
| DST-PORT | Destination port range |
| PROTO | Protocol number |
| ACTION | Rule action (allow/drop/trap/redirect/snat) |
| PREFERENCE | Rule priority |

#### Examples

```bash
# List all firewall rules
loxicmd get firewall

# JSON output
loxicmd get firewall -o json
```

---

### delete firewall

Remove a firewall rule.

#### Syntax

```bash
loxicmd delete firewall \
  --firewallRule=<ruleKey>:<ruleValue>[,...]
```

#### Examples

```bash
# Delete specific rule
loxicmd delete firewall \
  --firewallRule="sourceIP:1.2.3.4/32,destinationIP:5.6.7.8/32"

# Delete all rules (use with caution)
loxicmd delete firewall --all
```

---

## IP Filter Commands

XDP-layer IP filtering for high-performance DDoS protection.

### create ipfilter

Create IP whitelist or blacklist rule at XDP layer.

#### Syntax

```bash
loxicmd create ipfilter \
  --ipPrefix=<CIDR> \
  --action={allow|drop} \
  --filterType={whitelist|blacklist} \
  [--zone=<zone>] \
  [--priority=<priority>]
```

#### Parameters

##### Required Parameters

###### `--ipPrefix=<CIDR>`
**Description:** IP address in CIDR notation  
**Format:** IPv4 or IPv6 CIDR  
**Examples:** `192.168.1.0/24`, `10.0.0.5/32`, `2001:db8::/32`

###### `--action={allow|drop}`
**Description:** Filter action  
**Values:**
- `allow` - Permit traffic
- `drop` - Block traffic

###### `--filterType={whitelist|blacklist}`
**Description:** Map type  
**Values:**
- `whitelist` - Typically paired with `action=allow`
- `blacklist` - Typically paired with `action=drop`

##### Optional Parameters

###### `--zone=<zone>`
**Description:** Security zone  
**Default:** 0 (all zones)  
**Type:** Unsigned 16-bit integer  
**Usage:** Apply to specific zone only

###### `--priority=<priority>`
**Description:** Rule priority  
**Default:** 100  
**Range:** 1-65535  
**Usage:** Higher values = higher priority

#### Examples

##### Example 1: Blacklist Single IP

```bash
loxicmd create ipfilter \
  --ipPrefix="192.168.1.100/32" \
  --action="drop" \
  --filterType="blacklist"
```

**Description:** Block single IP at XDP layer (< 1µs overhead).

##### Example 2: Blacklist Subnet with Priority

```bash
loxicmd create ipfilter \
  --ipPrefix="10.0.0.0/24" \
  --action="drop" \
  --filterType="blacklist" \
  --priority=200
```

**Description:** Block entire subnet with high priority.

##### Example 3: Whitelist Critical IP

```bash
loxicmd create ipfilter \
  --ipPrefix="172.31.35.197/32" \
  --action="allow" \
  --filterType="whitelist" \
  --priority=1000
```

**Description:** Always allow critical IP (highest priority).

##### Example 4: Block IPv6 Range

```bash
loxicmd create ipfilter \
  --ipPrefix="2001:db8::/32" \
  --action="drop" \
  --filterType="blacklist"
```

**Description:** Block IPv6 address range.

##### Example 5: Zone-Specific Rule

```bash
loxicmd create ipfilter \
  --ipPrefix="192.168.1.0/24" \
  --action="drop" \
  --filterType="blacklist" \
  --zone=10
```

**Description:** Apply rule to specific security zone only.

#### Performance Notes

- **XDP Layer:** Filtering happens before sk_buff allocation
- **Overhead:** < 1 microsecond per packet
- **Capacity:** Supports millions of CIDR entries
- **Use Case:** High-volume DDoS protection

---

### get ipfilter

Display IP filter rules.

#### Syntax

```bash
loxicmd get ipfilter [-o {wide|json}]
```

#### Output Fields

| Field | Description |
|-------|-------------|
| IP-PREFIX | CIDR notation |
| ACTION | allow or drop |
| TYPE | whitelist or blacklist |
| ZONE | Security zone |
| PRIORITY | Rule priority |

#### Examples

```bash
# List all IP filters
loxicmd get ipfilter

# JSON output
loxicmd get ipfilter -o json
```

---

### delete ipfilter

Remove IP filter rule.

#### Syntax

```bash
loxicmd delete ipfilter \
  --ipPrefix=<CIDR> \
  --filterType={whitelist|blacklist}
```

#### Examples

```bash
# Delete blacklist entry
loxicmd delete ipfilter \
  --ipPrefix="192.168.1.100/32" \
  --filterType="blacklist"

# Delete all filters (use with caution)
loxicmd delete ipfilter --all
```

---

## SYN Flood Protection

### create synflood

Configure SYN flood protection with SYN cookies.

#### Syntax

```bash
loxicmd create synflood \
  --enabled={true|false} \
  [--maxConnections=<count>] \
  [--cookieThreshold=<count>]
```

#### Parameters

##### `--enabled={true|false}`
**Description:** Enable/disable SYN flood protection  
**Default:** false

##### `--maxConnections=<count>`
**Description:** Maximum concurrent SYN connections before triggering protection  
**Default:** 10000  
**Range:** 100-1000000

##### `--cookieThreshold=<count>`
**Description:** SYN backlog threshold to activate SYN cookies  
**Default:** 1000  
**Range:** 10-100000

#### Examples

##### Example 1: Enable with Defaults

```bash
loxicmd create synflood --enabled=true
```

##### Example 2: Custom Thresholds

```bash
loxicmd create synflood \
  --enabled=true \
  --maxConnections=50000 \
  --cookieThreshold=5000
```

**Description:** High-capacity SYN flood protection for large deployments.

---

### get synflood

Display SYN flood protection status and statistics.

#### Syntax

```bash
loxicmd get synflood [-o {wide|json}]
```

#### Output Fields

| Field | Description |
|-------|-------------|
| ENABLED | Protection status |
| MAX-CONN | Maximum connections |
| COOKIE-THRESHOLD | SYN cookie threshold |
| SYN-COUNT | Current SYN count |
| COOKIE-ACTIVATIONS | Times SYN cookies activated |

#### Examples

```bash
# Display status
loxicmd get synflood

# JSON output
loxicmd get synflood -o json
```

---

### delete synflood

Disable SYN flood protection.

#### Syntax

```bash
loxicmd delete synflood
```

#### Examples

```bash
loxicmd delete synflood
```

---

## Unified Security Rate Limiting

### create securityrate

Configure unified rate limiting for multiple attack vectors.

#### Syntax

```bash
loxicmd create securityrate \
  [--synEnabled={true|false}] \
  [--synRate=<pps>] \
  [--synBurst=<packets>] \
  [--icmpEnabled={true|false}] \
  [--icmpRate=<pps>] \
  [--icmpBurst=<packets>] \
  [--udpEnabled={true|false}] \
  [--udpRate=<pps>] \
  [--udpBurst=<packets>] \
  [--udpBandwidthMB=<mbps>]
```

#### Parameters

##### SYN Rate Limiting

###### `--synEnabled={true|false}`
**Description:** Enable TCP SYN rate limiting  
**Default:** false

###### `--synRate=<pps>`
**Description:** SYN packets per second limit  
**Default:** 1000  
**Range:** 1-1000000

###### `--synBurst=<packets>`
**Description:** SYN burst size  
**Default:** 2000  
**Range:** 1-100000

##### ICMP Rate Limiting

###### `--icmpEnabled={true|false}`
**Description:** Enable ICMP rate limiting  
**Default:** false

###### `--icmpRate=<pps>`
**Description:** ICMP packets per second limit  
**Default:** 100  
**Range:** 1-100000

###### `--icmpBurst=<packets>`
**Description:** ICMP burst size  
**Default:** 200  
**Range:** 1-10000

##### UDP Rate Limiting

###### `--udpEnabled={true|false}`
**Description:** Enable UDP rate limiting  
**Default:** false

###### `--udpRate=<pps>`
**Description:** UDP packets per second limit  
**Default:** 5000  
**Range:** 1-1000000

###### `--udpBurst=<packets>`
**Description:** UDP burst size  
**Default:** 10000  
**Range:** 1-100000

###### `--udpBandwidthMB=<mbps>`
**Description:** UDP bandwidth limit in Mbps  
**Default:** 100  
**Range:** 1-10000

#### Examples

##### Example 1: Enable All Protection

```bash
loxicmd create securityrate \
  --synEnabled=true \
  --synRate=2000 \
  --synBurst=4000 \
  --icmpEnabled=true \
  --icmpRate=100 \
  --icmpBurst=200 \
  --udpEnabled=true \
  --udpRate=10000 \
  --udpBurst=20000 \
  --udpBandwidthMB=500
```

**Description:** Comprehensive rate limiting for all attack vectors.

##### Example 2: SYN Protection Only

```bash
loxicmd create securityrate \
  --synEnabled=true \
  --synRate=5000 \
  --synBurst=10000
```

**Description:** Focus on SYN flood protection.

---

### get securityrate

Display security rate limiting status and statistics.

#### Syntax

```bash
loxicmd get securityrate [-o {wide|json}]
```

#### Output Fields

| Field | Description |
|-------|-------------|
| TYPE | Protection type (SYN/ICMP/UDP) |
| ENABLED | Status |
| RATE | Packets per second limit |
| BURST | Burst size |
| DROPPED | Total dropped packets |
| BANDWIDTH | Bandwidth limit (UDP only) |

#### Examples

```bash
# Display status
loxicmd get securityrate

# JSON output with statistics
loxicmd get securityrate -o json
```

---

### delete securityrate

Disable security rate limiting.

#### Syntax

```bash
loxicmd delete securityrate
```

#### Examples

```bash
loxicmd delete securityrate
```

---

### reset securityrate stats

Reset security rate limiting statistics.

#### Syntax

```bash
loxicmd reset securityrate stats
```

#### Examples

```bash
loxicmd reset securityrate stats
```

**Description:** Clear drop counters while keeping rate limiting active.

---

## Security Best Practices

### Defense in Depth

Combine multiple security layers:

```bash
# 1. XDP-layer IP filtering (fastest)
loxicmd create ipfilter \
  --ipPrefix="192.168.100.0/24" \
  --action="drop" \
  --filterType="blacklist"

# 2. Firewall rules (L3/L4 filtering)
loxicmd create firewall \
  --firewallRule="sourceIP:10.0.0.0/8,protocol:6,minDestinationPort:22" \
  --drop

# 3. Rate limiting (DDoS protection)
loxicmd create securityrate \
  --synEnabled=true \
  --synRate=5000 \
  --udpEnabled=true \
  --udpRate=10000

# 4. SYN flood protection (SYN cookies)
loxicmd create synflood \
  --enabled=true \
  --maxConnections=50000
```

### Priority Ordering

Use priority values to control rule evaluation:

```bash
# High priority: Whitelist critical IPs
loxicmd create ipfilter \
  --ipPrefix="192.168.1.10/32" \
  --action="allow" \
  --filterType="whitelist" \
  --priority=1000

# Medium priority: Block known bad actors
loxicmd create ipfilter \
  --ipPrefix="198.51.100.0/24" \
  --action="drop" \
  --filterType="blacklist" \
  --priority=500

# Low priority: Default drop
loxicmd create ipfilter \
  --ipPrefix="0.0.0.0/0" \
  --action="drop" \
  --filterType="blacklist" \
  --priority=1
```

---

## Related Commands

- [`get conntrack`](./06_TRACING_COMMANDS.md#get-conntrack) - View connection states
- [`create lb --sources`](./02_LOADBALANCER_COMMANDS.md#create-lb) - LB-level source filtering
- [`get status`](./09_SYSTEM_COMMANDS.md#get-status) - System resource monitoring

---

## API Mapping

| CLI Command | HTTP Method | API Endpoint |
|-------------|-------------|--------------|
| `create firewall` | POST | `/config/firewall` |
| `get firewall` | GET | `/config/firewall/all` |
| `delete firewall` | DELETE | `/config/firewall` |
| `create ipfilter` | POST | `/config/ipfilter` |
| `get ipfilter` | GET | `/config/ipfilter/all` |
| `delete ipfilter` | DELETE | `/config/ipfilter` |
| `create synflood` | POST | `/config/synflood` |
| `get synflood` | GET | `/config/synflood/all` |
| `delete synflood` | DELETE | `/config/synflood` |
| `create securityrate` | POST | `/config/securityrate` |
| `get securityrate` | GET | `/config/securityrate/all` |
| `delete securityrate` | DELETE | `/config/securityrate` |
| `reset securityrate stats` | PUT | `/config/securityrate/reset` |

---

**[← Back: Load Balancer Commands](./02_LOADBALANCER_COMMANDS.md)** | **[Back to Index](./00_CLI_REFERENCE_INDEX.md)** | **[Next: Network Commands →](./04_NETWORK_COMMANDS.md)**
