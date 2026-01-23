# LoxiLB Enterprise CLI Command Catalog

## Complete Inventory of loxicmd-enterprise Commands

This document provides a comprehensive catalog of all CLI commands available in the loxicmd-enterprise tool, organized by category and resource type.

---

## Table of Contents

1. [CREATE Commands](#create-commands)
2. [GET Commands](#get-commands)
3. [DELETE Commands](#delete-commands)
4. [SET Commands](#set-commands)
5. [RESET Commands](#reset-commands)
6. [DUMP Commands](#dump-commands)

---

## CREATE Commands

### LoadBalancer (lb)

**Syntax:**
```bash
loxicmd create lb IP [options]
```

**Full Command:**
```
create lb IP [--select=<rr|hash|priority|persist|lc|n2|n3|quiccid|chwbl|gpuaware|chwblwrr>] 
            [--tcp=<ports>:<targetPorts>] 
            [--udp=<ports>:<targetPorts>] 
            [--sctp=<ports>:<targetPorts>] 
            [--icmp] 
            [--mark=<val>] 
            [--secips=<ip>,] 
            [--sources=<ip>,] 
            [--endpoints=<ip>:<weight>,] 
            [--mode=<onearm|fullnat|dsr|fullproxy|hostonearm>] 
            [--bgp] 
            [--monitor] 
            [--inatimeout=<to>] 
            [--name=<service-name>] 
            [--attachEP] 
            [--detachEP] 
            [--security=<https|e2ehttps|none>] 
            [--host=<url>] 
            [--path-prefix=<path>] 
            [--path-match-mode=<disabled|prefix|exact>] 
            [--ppv2en] 
            [--egress]
            [--llm-type=<catalog-name>]
            [--trace-type=<trace-type>]
            [--backend-protocol=<http1|http2>]
            [--session-header-name=<header>]
            [--chwbl-prefix-hash-level=<level>]
            [--chwbl-prefix-hash-flags=<flags>]
            [--chwbl-mean-load-factor=<factor>]
            [--chwbl-replication=<replication>]
            [--chwbl-enable-cache-salt]
```

**Description:** Create a LoadBalancer rule with various selection algorithms, protocols, modes, and security options.

**Select Options:**
- `rr` - Round-robin selection
- `hash` - Hash-based selection
- `priority` - Weighted round-robin priority
- `persist` - Sender-based persistence
- `lc` - Least connection
- `n2` - N2 interface params (fullproxy only)
- `n3` - N3 interface params
- `quiccid` - QUIC CID-based
- `chwbl` - Consistent hash with bounded loads (fullproxy only)
- `gpuaware` - GPU-aware selection
- `chwblwrr` - Weighted round-robin consistent hash (fullproxy only)

**Mode Options:**
- `onearm` - LB puts LB-IP as srcIP
- `fullnat` - LB puts Service IP as srcIP
- `dsr` - Direct Server Return (hash only)
- `fullproxy` - L7 proxy mode
- `hostonearm` - Host one-arm mode

**Path Match Mode Options:**
- `disabled` - Hostname-only routing (default)
- `prefix` - Longest Prefix Match (LPM) routing
- `exact` - Exact path match only

**Examples:**
```bash
# Basic TCP load balancer
loxicmd create lb 192.168.0.200 --tcp=80:32015 --endpoints=10.212.0.1:1,10.212.0.2:1,10.212.0.3:1

# Port range mapping
loxicmd create lb 192.168.0.200 --tcp=8080-8081:32015 --endpoints=10.212.0.1:1,10.212.0.2:1

# Multi-target port range
loxicmd create lb 192.168.0.200 --tcp=5000:5201-5300 --endpoints=10.212.0.1:1,10.212.0.2:1

# With HTTPS security
loxicmd create lb 192.168.0.200 --tcp=80:32015 --endpoints=10.212.0.1:1 --security=https

# With hostname-based routing
loxicmd create lb 192.168.0.200 --tcp=80:32015 --endpoints=10.212.0.1:1 --host=loxilb.io

# With path prefix matching
loxicmd create lb 192.168.0.200 --tcp=80:32015 --endpoints=10.212.0.1:1 --host=loxilb.io --path-prefix=/v1/users --path-match-mode=prefix

# With exact path matching
loxicmd create lb 192.168.0.200 --tcp=80:32015 --endpoints=10.212.0.1:1 --host=api.example.com --path-prefix=/api/v1/status --path-match-mode=exact

# With service name
loxicmd create lb 192.168.0.200 --tcp=80:32015 --name="http-service" --endpoints=10.212.0.1:1,10.212.0.2:1

# With session persistence and custom header
loxicmd create lb 192.168.0.200 --tcp=80:32015 --endpoints=10.212.0.1:1,10.212.0.2:1 --select=persist --session-header-name=mcp-session-id

# CHWBL (Consistent Hash with Bounded Loads)
loxicmd create lb 192.168.0.200 --tcp=80:8080 --mode=fullproxy --select=chwbl --endpoints=10.0.0.1:1,10.0.0.2:1,10.0.0.3:1 --chwbl-prefix-hash-level=2 --chwbl-mean-load-factor=125 --chwbl-replication=100

# CHWBL with weighted round-robin
loxicmd create lb 192.168.0.200 --tcp=80:8080 --mode=fullproxy --select=chwblwrr --endpoints=10.0.0.1:80,10.0.0.2:20 --chwbl-prefix-hash-level=2 --chwbl-mean-load-factor=125 --chwbl-replication=100
```

**Aliases:** `Loadbalancer`, `lb`, `loadbalancers`

---

### Firewall (firewall/fw)

**Syntax:**
```bash
loxicmd create firewall --firewallRule=<ruleKey>:<ruleValue>, [options]
```

**Full Command:**
```
create firewall --firewallRule=<ruleKey>:<ruleValue>, 
                [--allow] 
                [--drop] 
                [--trap] 
                [--record] 
                [--egress] 
                [--redirect=<PortName>] 
                [--snat=<IP>[,<Port>]]
                [--setmark=<FwMark>]
```

**Description:** Create a firewall rule with various actions and matching criteria.

**Firewall Rule Keys:**
- `sourceIP` - Source IP in CIDR notation
- `destinationIP` - Destination IP in CIDR notation
- `minSourcePort` - Minimum source port range
- `maxSourcePort` - Maximum source port range
- `minDestinationPort` - Minimum destination port range
- `maxDestinationPort` - Maximum destination port range
- `protocol` - Protocol number
- `portName` - Incoming port name
- `preference` - User preference for ordering

**Examples:**
```bash
# Allow rule
loxicmd create firewall --firewallRule="sourceIP:1.2.3.2/32,destinationIP:2.3.1.2/32,preference:200" --allow

# Allow with recording
loxicmd create firewall --firewallRule="sourceIP:1.2.3.2/32,destinationIP:2.3.1.2/32,preference:200" --allow --record

# Allow with mark
loxicmd create firewall --firewallRule="sourceIP:1.2.3.2/32,destinationIP:2.3.1.2/32,preference:200" --allow --setmark=10

# Drop rule
loxicmd create firewall --firewallRule="sourceIP:1.2.3.2/32,destinationIP:2.3.1.2/32,preference:200" --drop

# IPv6 drop rule
loxicmd create firewall --firewallRule="sourceIP:3ffe::1/128" --drop

# Trap rule
loxicmd create firewall --firewallRule="sourceIP:1.2.3.2/32,destinationIP:2.3.1.2/32,preference:200" --trap

# Redirect rule
loxicmd create firewall --firewallRule="sourceIP:1.2.3.2/32,destinationIP:2.3.1.2/32,preference:200" --redirect=eth1

# SNAT rule with port
loxicmd create firewall --firewallRule="sourceIP:1.2.3.2/32,destinationIP:2.3.1.2/32,preference:200" --snat=10.10.10.1,3030

# SNAT without port change
loxicmd create firewall --firewallRule="sourceIP:1.2.3.2/32,destinationIP:2.3.1.2/32,preference:200" --snat=10.10.10.1

# Egress SNAT rule
loxicmd create firewall --firewallRule="sourceIP:1.2.3.2/32,destinationIP:2.3.1.2/32,preference:200" --snat=10.10.10.1,3030 --egress
```

**Aliases:** `Firewall`, `fw`, `firewalls`

---

### Route (route)

**Syntax:**
```bash
loxicmd create route <DestinationIPNet> <gateway> [--proto=<protocol>]
```

**Description:** Create a static route (equivalent to `ip route add <DestinationIPNet> via <gateway> proto <protocol>`).

**Examples:**
```bash
# Static route with protocol
loxicmd create route 192.168.212.0/24 172.17.0.254 --proto=static

# Static route (default)
loxicmd create route 192.168.212.0/24 172.17.0.254
```

---

### VLAN (vlan)

**Syntax:**
```bash
loxicmd create vlan <Vid>
```

**Description:** Create a VLAN bridge (equivalent to `brctl addbr vlan$<Vid>`).

**Examples:**
```bash
loxicmd create vlan 100
```

---

### VLAN Member (vlanmember)

**Syntax:**
```bash
loxicmd create vlanmember <Vid> <DeviceName> [--tagged=<true|false>]
```

**Description:** Add a member to a VLAN bridge (equivalent to `brctl addif vlan<Vid> <DeviceName>.<tagged>`).

**Examples:**
```bash
# Tagged VLAN member
loxicmd create vlanmember 100 eno7 --tagged=true

# Untagged VLAN member
loxicmd create vlanmember 100 eno7
```

**Aliases:** `vlanMember`, `vlan-member`, `vlan_member`

---

### L4 Trace (l4trace)

**Syntax:**
```bash
loxicmd create l4trace [--sampling=<rate>]
```

**Description:** Enable distributed tracing for TCP/SCTP/UDP connections with configurable sampling rate.

**Examples:**
```bash
# 100% sampling (trace all connections)
loxicmd create l4trace --sampling 100

# 10% sampling (production mode)
loxicmd create l4trace --sampling 10
```

---

### IP Filter (ipfilter/ipf)

**Syntax:**
```bash
loxicmd create ipfilter --ipPrefix=<CIDR> --action=<allow|drop> --filterType=<whitelist|blacklist> [options]
```

**Full Command:**
```
create ipfilter --ipPrefix=<CIDR> 
                --action=<allow|drop> 
                --filterType=<whitelist|blacklist> 
                [--zone=<zone>] 
                [--priority=<priority>]
```

**Description:** Create an XDP-layer IP filter rule for DDoS protection with <1µs overhead.

**Arguments:**
- `--ipPrefix` - IP address in CIDR notation (required)
- `--action` - Filter action: `allow` or `drop` (required)
- `--filterType` - Map type: `whitelist` or `blacklist` (required)
- `--zone` - Security zone (0=all zones, default: 0)
- `--priority` - Rule priority (1-65535, default: 100, higher=more important)

**Examples:**
```bash
# Block a single IP
loxicmd create ipfilter --ipPrefix="192.168.1.100/32" --action="drop" --filterType="blacklist"

# Block subnet with high priority
loxicmd create ipfilter --ipPrefix="10.0.0.0/24" --action="drop" --filterType="blacklist" --priority=200

# Whitelist specific IP
loxicmd create ipfilter --ipPrefix="172.31.35.197/32" --action="allow" --filterType="whitelist" --priority=1000

# Block IPv6 range
loxicmd create ipfilter --ipPrefix="2001:db8::/32" --action="drop" --filterType="blacklist"

# Zone-specific rule
loxicmd create ipfilter --ipPrefix="192.168.1.0/24" --action="drop" --filterType="blacklist" --zone=10
```

**Aliases:** `IPFilter`, `ipf`, `ip-filter`

---

### SNI Certificate (sni)

**Syntax:**
```bash
loxicmd create sni HOSTNAME [--cert-path=<path>]
```

**Description:** Register an SNI certificate globally that can be shared by all proxies. Certificate files must be deployed to the filesystem before registration.

**File Locations:**
- Default path: `/opt/loxilb/cert/{hostname}/server.crt` and `server.key`
- Custom path: Specify with `--cert-path` option

**Examples:**
```bash
# Register with default path
loxicmd create sni api.example.com

# Register with custom path
loxicmd create sni web.example.com --cert-path=/custom/path/
```

---

### BFD Session (bfd)

**Syntax:**
```bash
loxicmd create bfd remoteIP [options]
```

**Full Command:**
```
create bfd remoteIP [--instance=<instance>] 
                    [--sourceIP=<source-IP>] 
                    [--interval=<interval>] 
                    [--retryCount=<count>]
```

**Description:** Create a BFD (Bidirectional Forwarding Detection) session for HA failover.

**Examples:**
```bash
loxicmd create bfd 32.32.32.2 --instance=default --sourceIP=32.32.32.1 --interval=200000 --retryCount=3
```

**Aliases:** `bfd-session`

---

### BGP Neighbor (bgpneighbor)

**Syntax:**
```bash
loxicmd create bgpneighbor <PeerIP> <ASN> [options]
```

**Full Command:**
```
create bgpneighbor <PeerIP> <ASN> [--remotePort=<remoteBGPPort>] [--setMultiHtop]
```

**Description:** Create a BGP neighbor relationship.

**Examples:**
```bash
loxicmd create bgpneighbor 10.10.10.1 64512
```

**Aliases:** `bgpnei`, `bgpneigh`

---

### Session (session)

**Syntax:**
```bash
loxicmd create session <userID> <sessionIP> --accessNetworkTunnel=<TeID>:<TunnelIP> --coreNetworkTunnel=<TeID>:<TunnelIP>
```

**Description:** Create a mobile network session with GTP tunnel endpoints.

**Examples:**
```bash
loxicmd create session user1 192.168.20.1 --accessNetworkTunnel=1:1.232.16.1 --coreNetworkTunnel=1:1.233.16.1
```

**Aliases:** `sessions`

---

### Session UL/CL (sessionulcl/ulcl)

**Syntax:**
```bash
loxicmd create sessionulcl <userID> --ulclArgs=<QFI>:<ulclIP>,...
```

**Description:** Create Session Uplink Classifier for mobile networks.

**Examples:**
```bash
loxicmd create sessionulcl user1 --ulclArgs=16:192.33.125.1
```

**Aliases:** `ulcl`, `sessionulcls`, `ulcls`

---

### Endpoint (endpoint/ep)

**Syntax:**
```bash
loxicmd create endpoint IP [options]
```

**Full Command:**
```
create endpoint IP [--name=<id>] 
                   [--probetype=<http|https|ping|tcp|udp|sctp|none>] 
                   [--probereq=<uri>] 
                   [--proberesp=<response>] 
                   [--probeport=<port>] 
                   [--period=<seconds>] 
                   [--retries=<count>]
```

**Description:** Create a load balancer endpoint for health monitoring.

**Probe Types:**
- `ping` - ICMP ping (default)
- `http` - HTTP health check
- `https` - HTTPS health check
- `tcp` - TCP connection check
- `udp` - UDP check
- `sctp` - SCTP check
- `none` - No probing

**Examples:**
```bash
loxicmd create endpoint 32.32.32.1 --name=32.32.32.1_http_8080 --probetype=http --probeport=8080 --period=60 --retries=2
```

**Aliases:** `Endpoint`, `ep`, `endpoints`

---

### Neighbor (neighbor/nei)

**Syntax:**
```bash
loxicmd create neighbor <DeviceIP> <DeviceName> [--macAddress=<MAC>]
```

**Description:** Create a neighbor entry (equivalent to `ip neigh add <DeviceIP> dev <device> lladdr <MAC>`).

**Examples:**
```bash
loxicmd create neighbor 192.168.0.1 eno7 --macAddress=aa:aa:aa:aa:aa:aa
```

**Aliases:** `nei`, `neigh`

---

### FDB (fdb)

**Syntax:**
```bash
loxicmd create fdb <MacAddress> <DeviceName>
```

**Description:** Create a forwarding database entry (equivalent to `bridge fdb add <MacAddress> dev <device>`).

**Examples:**
```bash
loxicmd create fdb aa:aa:aa:aa:bb:bb eno7
```

---

### VXLAN (vxlan)

**Syntax:**
```bash
loxicmd create vxlan <VxlanID> <EndpointDeviceName>
```

**Description:** Create a VXLAN tunnel interface.

**Examples:**
```bash
loxicmd create vxlan 100 eno7
```

---

### VXLAN Peer (vxlanpeer)

**Syntax:**
```bash
loxicmd create vxlanpeer <Vnid> <PeerIP>
```

**Description:** Add a peer to a VXLAN tunnel.

**Examples:**
```bash
loxicmd create vxlanpeer 100 30.1.3.1
```

**Aliases:** `vxlanPeer`, `vxlan-peer`, `vxlan_peer`

---

### Policy (policy/pol)

**Syntax:**
```bash
loxicmd create policy IDENT --rate=<Peak>:<Committed> --target=<ObjectName>:<Attachment> [options]
```

**Full Command:**
```
create policy IDENT --rate=<Peak>:<Committed> 
                    --target=<ObjectName>:<Attachment> 
                    [--block-size=<Excess>:<Committed>] 
                    [--color] 
                    [--pol-type=<0|1>]
```

**Description:** Create a traffic policing policy (TrTCM or SrTCM).

**Policy Types:**
- `0` - TrTCM (Two Rate Three Color Marker)
- `1` - SrTCM (Single Rate Three Color Marker)

**Examples:**
```bash
# Basic policy
loxicmd create policy pol-hs0 --rate=100:100 --target=hs0:1

# With block size
loxicmd create policy pol-hs1 --rate=100:100 --target=hs0:1 --block-size=12000:6000

# Color-aware policy
loxicmd create policy pol-hs1 --rate=100:100 --target=hs0:1 --color

# Specify policy type
loxicmd create policy pol-hs1 --rate=100:100 --target=hs0:1 --color --pol-type 0
```

**Aliases:** `pol`, `policys`, `pols`, `polices`

---

### Mirror (mirror/mirr)

**Syntax:**
```bash
loxicmd create mirror <mirrorIdent> --mirrorInfo=<InfoOption>:<InfoValue>,... --targetObject=<options>
```

**Full Command:**
```
create mirror <mirrorIdent> --mirrorInfo=<InfoOption>:<InfoValue>,... 
                            --targetObject=attachement:<port1,rule2>,mirrObjName:<ObjectName>
```

**Description:** Create a traffic mirroring configuration (SPAN/RSPAN/ERSPAN).

**Mirror Info Options:**
- `type` - Mirroring type (0=SPAN, 1=RSPAN, 2=ERSPAN)
- `port` - Port where mirrored traffic is sent
- `vlan` - VLAN ID for RSPAN
- `remoteIP` - Remote IP for ERSPAN tunnel
- `sourceIP` - Source IP for ERSPAN tunnel
- `tunnelID` - Tunnel ID for ERSPAN

**Examples:**
```bash
loxicmd create mirror mirr-1 --mirrorInfo="type:0,port:hs0" --targetObject="attachement:1,mirrObjName:hs1"
```

**Aliases:** `mirr`, `mirrors`

---

### IP Address (ip/ipaddress)

**Syntax:**
```bash
loxicmd create ip <DeviceIPNet> <device>
```

**Description:** Create an IPv4 address on a device (equivalent to `ip addr add <DeviceIPNet> dev <device>`).

**Examples:**
```bash
loxicmd create ip 192.168.0.1/24 eno7
```

**Aliases:** `ipv4address`, `ipv4`, `ipaddress`

---

### SYN Flood Protection (synflood)

**Syntax:**
```bash
loxicmd create synflood --synThreshold=<num> --cookieThreshold=<num> [--whitelistIps=<IPs>]
```

**Description:** Enable XDP-layer SYN flood protection with configurable thresholds and whitelist.

**Arguments:**
- `--synThreshold` - Maximum SYN packets per second before blocking (required)
- `--cookieThreshold` - SYN rate to activate SYN cookies (required, must be < synThreshold)
- `--whitelistIps` - Comma-separated list of whitelisted IPs in CIDR notation (optional)

**Examples:**
```bash
# Basic protection (100 SYNs/sec max, cookies at 50 SYNs/sec)
loxicmd create synflood --synThreshold=100 --cookieThreshold=50

# With whitelisted IPs
loxicmd create synflood --synThreshold=200 --cookieThreshold=100 --whitelistIps="10.0.0.1/32,192.168.1.0/24"

# Strict protection (low thresholds)
loxicmd create synflood --synThreshold=50 --cookieThreshold=20

# Lenient protection (high thresholds)
loxicmd create synflood --synThreshold=1000 --cookieThreshold=500
```

**Aliases:** `SYNFlood`, `synf`, `syn-flood`

---

### Security Rate Limiting (securityrate)

**Syntax:**
```bash
loxicmd create securityrate [options]
```

**Full Command:**
```
create securityrate [--synEnabled=<true|false>] 
                    [--synThreshold=<num>] 
                    [--cookieThreshold=<num>] 
                    [--connRateEnabled=<true|false>] 
                    [--ratePerSec=<num>] 
                    [--concurrentLimit=<num>] 
                    [--udpEnabled=<true|false>] 
                    [--udpPktThreshold=<num>] 
                    [--udpBandwidthMB=<num>] 
                    [--whitelistIps=<IPs>]
```

**Description:** Configure unified security rate limiting (SYN flood + connection rate + UDP flood protection).

**Default Values:**
- `synEnabled`: true
- `synThreshold`: 100
- `cookieThreshold`: 50
- `connRateEnabled`: false
- `ratePerSec`: 50
- `concurrentLimit`: 200
- `udpEnabled`: false
- `udpPktThreshold`: 1000
- `udpBandwidthMB`: 100

**Examples:**
```bash
# Enable all protections
loxicmd create securityrate --synEnabled=true --connRateEnabled=true --udpEnabled=true

# Custom thresholds
loxicmd create securityrate --synThreshold=200 --cookieThreshold=100 --ratePerSec=100 --concurrentLimit=500
```

---

## GET Commands

### LoadBalancer (lb)

**Syntax:**
```bash
loxicmd get loadbalancer [--servName=<name>]
```

**Description:** Display load balancer rules and endpoint information.

**Options:**
- `--servName` - Filter by service name
- `-o wide` - Show extended information (secondary IPs, sources, host, paths, catalog, etc.)
- `-o json` - Output in JSON format

**Examples:**
```bash
# Show all load balancers
loxicmd get loadbalancer

# Show specific service
loxicmd get loadbalancer --servName=http-service

# Show with extended details
loxicmd get loadbalancer -o wide

# JSON output
loxicmd get loadbalancer -o json
```

**Aliases:** `lb`, `loadbalancers`, `lbs`

---

### Trace Status (trace)

**Syntax:**
```bash
loxicmd get trace <subcommand>
```

**Subcommands:**
- `status` - Get HTTP/HTTPS tracing status
- `otlp` - Get OTLP endpoint configuration
- `catalogs` - List all loaded trace catalogs
- `parsers` - List all available trace parsers
- `catalog-parser` - Get catalog-parser mappings

**Description:** Get tracing status, OTLP configuration, catalogs, and parser information.

**Examples:**
```bash
# Get tracing status
loxicmd get trace status

# Get OTLP configuration
loxicmd get trace otlp

# List all catalogs
loxicmd get trace catalogs

# List all parsers
loxicmd get trace parsers

# Get catalog-parser mappings
loxicmd get trace catalog-parser
```

---

### L4 Trace (l4trace)

**Syntax:**
```bash
loxicmd get l4trace
```

**Description:** Display L4 connection tracing configuration and statistics including:
- Enabled status and sampling rate
- Total events, sampled events, dropped events
- Protocol-specific counters (TCP, SCTP, UDP)
- Connection lifecycle events (new, established, closed, timeout, reset, error)

**Examples:**
```bash
loxicmd get l4trace
```

---

### Firewall (firewall/fw)

**Syntax:**
```bash
loxicmd get firewall
```

**Description:** Display firewall rules.

**Examples:**
```bash
loxicmd get firewall
```

**Aliases:** `fw`, `firewalls`

---

### IP Filter (ipfilter)

**Syntax:**
```bash
loxicmd get ipfilter
```

**Description:** Display IP filter rules (whitelist/blacklist).

**Examples:**
```bash
loxicmd get ipfilter
```

**Aliases:** `ipf`, `ip-filter`

---

### SNI Certificate (sni)

**Syntax:**
```bash
loxicmd get sni
```

**Description:** Display registered SNI certificates.

**Examples:**
```bash
loxicmd get sni
```

---

### BFD Session (bfd)

**Syntax:**
```bash
loxicmd get bfd
```

**Description:** Display BFD sessions and their status.

**Examples:**
```bash
loxicmd get bfd
```

---

### BGP Neighbor (bgpneighbor)

**Syntax:**
```bash
loxicmd get bgpneighbor
```

**Description:** Display BGP neighbor information.

**Examples:**
```bash
loxicmd get bgpneighbor
```

**Aliases:** `bgpnei`, `bgpneigh`

---

### Conntrack (conntrack/ct)

**Syntax:**
```bash
loxicmd get conntrack
```

**Description:** Display connection tracking entries.

**Examples:**
```bash
loxicmd get conntrack
```

**Aliases:** `ct`

---

### Endpoint (endpoint/ep)

**Syntax:**
```bash
loxicmd get endpoint
```

**Description:** Display endpoint health monitoring information.

**Examples:**
```bash
loxicmd get endpoint
```

**Aliases:** `ep`, `endpoints`

---

### FDB (fdb)

**Syntax:**
```bash
loxicmd get fdb
```

**Description:** Display forwarding database entries.

**Examples:**
```bash
loxicmd get fdb
```

---

### HA State (hastate)

**Syntax:**
```bash
loxicmd get hastate
```

**Description:** Display high availability state information.

**Examples:**
```bash
loxicmd get hastate
```

---

### IP Address (ipaddress/ip)

**Syntax:**
```bash
loxicmd get ipaddress
```

**Description:** Display IP addresses configured on devices.

**Examples:**
```bash
loxicmd get ipaddress
```

**Aliases:** `ip`, `ipv4`

---

### LB Version (lbversion)

**Syntax:**
```bash
loxicmd get lbversion
```

**Description:** Display LoxiLB version information.

**Examples:**
```bash
loxicmd get lbversion
```

---

### LLM Catalog (llmcatalog)

**Syntax:**
```bash
loxicmd get llmcatalog
```

**Description:** Display loaded LLM catalog configurations.

**Examples:**
```bash
loxicmd get llmcatalog
```

---

### Mirror (mirror)

**Syntax:**
```bash
loxicmd get mirror
```

**Description:** Display traffic mirroring configurations.

**Examples:**
```bash
loxicmd get mirror
```

---

### Neighbor (neighbor/nei)

**Syntax:**
```bash
loxicmd get neighbor
```

**Description:** Display neighbor table entries.

**Examples:**
```bash
loxicmd get neighbor
```

**Aliases:** `nei`, `neigh`

---

### Netlink (netlink)

**Syntax:**
```bash
loxicmd get netlink
```

**Description:** Display netlink interface information.

**Examples:**
```bash
loxicmd get netlink
```

---

### Parameter (param)

**Syntax:**
```bash
loxicmd get param
```

**Description:** Display system parameters and configuration.

**Examples:**
```bash
loxicmd get param
```

---

### Policy (policy/pol)

**Syntax:**
```bash
loxicmd get policy
```

**Description:** Display traffic policing policies.

**Examples:**
```bash
loxicmd get policy
```

**Aliases:** `pol`, `policys`

---

### Port (port)

**Syntax:**
```bash
loxicmd get port
```

**Description:** Display port information and statistics.

**Examples:**
```bash
loxicmd get port
```

---

### Route (route)

**Syntax:**
```bash
loxicmd get route
```

**Description:** Display routing table.

**Examples:**
```bash
loxicmd get route
```

---

### Security Rate (securityrate)

**Syntax:**
```bash
loxicmd get securityrate
```

**Description:** Display security rate limiting configuration and statistics.

**Examples:**
```bash
loxicmd get securityrate
```

---

### Session (session)

**Syntax:**
```bash
loxicmd get session
```

**Description:** Display mobile network sessions.

**Examples:**
```bash
loxicmd get session
```

---

### Session UL/CL (sessionulcl/ulcl)

**Syntax:**
```bash
loxicmd get sessionulcl
```

**Description:** Display session uplink classifier information.

**Examples:**
```bash
loxicmd get sessionulcl
```

**Aliases:** `ulcl`

---

### Status (status)

**Syntax:**
```bash
loxicmd get status
```

**Description:** Display overall system status.

**Examples:**
```bash
loxicmd get status
```

---

### SYN Flood (synflood)

**Syntax:**
```bash
loxicmd get synflood
```

**Description:** Display SYN flood protection status and statistics.

**Examples:**
```bash
loxicmd get synflood
```

---

### VLAN (vlan)

**Syntax:**
```bash
loxicmd get vlan
```

**Description:** Display VLAN configurations.

**Examples:**
```bash
loxicmd get vlan
```

---

### VXLAN (vxlan)

**Syntax:**
```bash
loxicmd get vxlan
```

**Description:** Display VXLAN tunnel configurations.

**Examples:**
```bash
loxicmd get vxlan
```

---

## DELETE Commands

### LoadBalancer (lb)

**Syntax:**
```bash
loxicmd delete lb IP [--tcp=<port>] [--udp=<port>] [--sctp=<port>]
```

**Description:** Delete a load balancer rule.

**Examples:**
```bash
loxicmd delete lb 192.168.0.200 --tcp=80
```

**Aliases:** `Loadbalancer`, `loadbalancers`

---

### Firewall (firewall/fw)

**Syntax:**
```bash
loxicmd delete firewall --firewallRule=<ruleKey>:<ruleValue>,...
```

**Description:** Delete a firewall rule.

**Examples:**
```bash
loxicmd delete firewall --firewallRule="sourceIP:1.2.3.2/32,destinationIP:2.3.1.2/32"
```

**Aliases:** `fw`, `firewalls`

---

### Route (route)

**Syntax:**
```bash
loxicmd delete route <DestinationIPNet> <gateway>
```

**Description:** Delete a static route.

**Examples:**
```bash
loxicmd delete route 192.168.212.0/24 172.17.0.254
```

---

### VLAN (vlan)

**Syntax:**
```bash
loxicmd delete vlan <Vid>
```

**Description:** Delete a VLAN bridge.

**Examples:**
```bash
loxicmd delete vlan 100
```

---

### VLAN Member (vlanmember)

**Syntax:**
```bash
loxicmd delete vlanmember <Vid> <DeviceName>
```

**Description:** Remove a member from a VLAN bridge.

**Examples:**
```bash
loxicmd delete vlanmember 100 eno7
```

**Aliases:** `vlanMember`, `vlan-member`, `vlan_member`

---

### L4 Trace (l4trace)

**Syntax:**
```bash
loxicmd delete l4trace
```

**Description:** Disable L4 connection tracing.

**Examples:**
```bash
loxicmd delete l4trace
```

---

### Trace Catalog Parser (trace catalog-parser)

**Syntax:**
```bash
loxicmd delete trace catalog-parser --catalog-id=<id>
```

**Description:** Remove parser assignment for a catalog, reverting to path-based or default parser selection.

**Examples:**
```bash
loxicmd delete trace catalog-parser --catalog-id=1
```

---

### IP Filter (ipfilter)

**Syntax:**
```bash
loxicmd delete ipfilter --ipPrefix=<CIDR> --filterType=<whitelist|blacklist>
```

**Description:** Delete an IP filter rule.

**Examples:**
```bash
loxicmd delete ipfilter --ipPrefix="192.168.1.100/32" --filterType="blacklist"
```

**Aliases:** `ipf`, `ip-filter`

---

### SNI Certificate (sni)

**Syntax:**
```bash
loxicmd delete sni HOSTNAME
```

**Description:** Unregister an SNI certificate.

**Examples:**
```bash
loxicmd delete sni api.example.com
```

---

### BFD Session (bfd)

**Syntax:**
```bash
loxicmd delete bfd remoteIP
```

**Description:** Delete a BFD session.

**Examples:**
```bash
loxicmd delete bfd 32.32.32.2
```

---

### BGP Neighbor (bgpneighbor)

**Syntax:**
```bash
loxicmd delete bgpneighbor <PeerIP>
```

**Description:** Delete a BGP neighbor.

**Examples:**
```bash
loxicmd delete bgpneighbor 10.10.10.1
```

**Aliases:** `bgpnei`, `bgpneigh`

---

### Endpoint (endpoint/ep)

**Syntax:**
```bash
loxicmd delete endpoint IP
```

**Description:** Delete an endpoint health monitor.

**Examples:**
```bash
loxicmd delete endpoint 32.32.32.1
```

**Aliases:** `ep`, `endpoints`

---

### FDB (fdb)

**Syntax:**
```bash
loxicmd delete fdb <MacAddress> <DeviceName>
```

**Description:** Delete a forwarding database entry.

**Examples:**
```bash
loxicmd delete fdb aa:aa:aa:aa:bb:bb eno7
```

---

### IP Address (ip/ipaddress)

**Syntax:**
```bash
loxicmd delete ip <DeviceIPNet> <device>
```

**Description:** Delete an IPv4 address from a device.

**Examples:**
```bash
loxicmd delete ip 192.168.0.1/24 eno7
```

**Aliases:** `ipaddress`, `ipv4`

---

### Mirror (mirror)

**Syntax:**
```bash
loxicmd delete mirror <mirrorIdent>
```

**Description:** Delete a traffic mirroring configuration.

**Examples:**
```bash
loxicmd delete mirror mirr-1
```

**Aliases:** `mirr`

---

### Neighbor (neighbor/nei)

**Syntax:**
```bash
loxicmd delete neighbor <DeviceIP> <DeviceName>
```

**Description:** Delete a neighbor entry.

**Examples:**
```bash
loxicmd delete neighbor 192.168.0.1 eno7
```

**Aliases:** `nei`, `neigh`

---

### Policy (policy/pol)

**Syntax:**
```bash
loxicmd delete policy IDENT
```

**Description:** Delete a traffic policing policy.

**Examples:**
```bash
loxicmd delete policy pol-hs0
```

**Aliases:** `pol`, `policys`

---

### Security Rate (securityrate)

**Syntax:**
```bash
loxicmd delete securityrate
```

**Description:** Disable security rate limiting.

**Examples:**
```bash
loxicmd delete securityrate
```

---

### Session (session)

**Syntax:**
```bash
loxicmd delete session <userID>
```

**Description:** Delete a mobile network session.

**Examples:**
```bash
loxicmd delete session user1
```

---

### Session UL/CL (sessionulcl/ulcl)

**Syntax:**
```bash
loxicmd delete sessionulcl <userID>
```

**Description:** Delete a session uplink classifier.

**Examples:**
```bash
loxicmd delete sessionulcl user1
```

**Aliases:** `ulcl`

---

### SYN Flood (synflood)

**Syntax:**
```bash
loxicmd delete synflood
```

**Description:** Disable SYN flood protection.

**Examples:**
```bash
loxicmd delete synflood
```

---

### VXLAN (vxlan)

**Syntax:**
```bash
loxicmd delete vxlan <VxlanID>
```

**Description:** Delete a VXLAN tunnel.

**Examples:**
```bash
loxicmd delete vxlan 100
```

---

### VXLAN Peer (vxlanpeer)

**Syntax:**
```bash
loxicmd delete vxlanpeer <Vnid> <PeerIP>
```

**Description:** Remove a peer from a VXLAN tunnel.

**Examples:**
```bash
loxicmd delete vxlanpeer 100 30.1.3.1
```

**Aliases:** `vxlanPeer`, `vxlan-peer`, `vxlan_peer`

---

## SET Commands

### Trace Enable (trace enable)

**Syntax:**
```bash
loxicmd set trace enable
```

**Description:** Enable HTTP/HTTPS protocol tracing for all traffic passing through loxilb proxy.

**Examples:**
```bash
loxicmd set trace enable
```

---

### Trace Disable (trace disable)

**Syntax:**
```bash
loxicmd set trace disable
```

**Description:** Disable HTTP/HTTPS protocol tracing.

**Examples:**
```bash
loxicmd set trace disable
```

---

### Trace OTLP (trace otlp)

**Syntax:**
```bash
loxicmd set trace otlp [options]
```

**Full Command:**
```
set trace otlp [--endpoint=<address>] 
               [--protocol=<grpc|http>] 
               [--use-tls] 
               [--tls-skip-verify]
```

**Description:** Configure OTLP (OpenTelemetry Protocol) endpoint for trace export.

**Examples:**
```bash
# Set OTLP endpoint with gRPC
loxicmd set trace otlp --endpoint="localhost:4317" --protocol=grpc

# Set OTLP endpoint with HTTP
loxicmd set trace otlp --endpoint="http://localhost:4318" --protocol=http

# Set with TLS
loxicmd set trace otlp --endpoint="jaeger:4317" --protocol=grpc --use-tls

# Set with TLS skip verify
loxicmd set trace otlp --endpoint="jaeger:4317" --protocol=grpc --use-tls --tls-skip-verify
```

---

### Trace Catalog Parser (trace catalog-parser)

**Syntax:**
```bash
loxicmd set trace catalog-parser --catalog-id=<id> --parser-name=<name>
```

**Description:** Assign a specific parser to a catalog, overriding path-based routing.

**Examples:**
```bash
# Assign OpenAI parser to catalog 1
loxicmd set trace catalog-parser --catalog-id=1 --parser-name=openai

# Assign Anthropic parser to catalog 2
loxicmd set trace catalog-parser --catalog-id=2 --parser-name=anthropic

# Assign mock parser to catalog 3
loxicmd set trace catalog-parser --catalog-id=3 --parser-name=mock
```

---

### L4 Trace Sampling (l4trace-sampling)

**Syntax:**
```bash
loxicmd set l4trace-sampling --rate=<0-100>
```

**Description:** Update L4 connection tracing sampling rate (percentage of connections to trace).

**Examples:**
```bash
# 50% sampling
loxicmd set l4trace-sampling --rate 50

# 10% sampling (light overhead)
loxicmd set l4trace-sampling --rate 10

# 100% sampling (trace all)
loxicmd set l4trace-sampling --rate 100
```

---

### Login (login)

**Syntax:**
```bash
loxicmd set login [options]
```

**Description:** Configure authentication credentials for API access.

**Examples:**
```bash
loxicmd set login --username=admin --password=secret
```

---

### BFD (bfd)

**Syntax:**
```bash
loxicmd set bfd remoteIP [options]
```

**Description:** Update BFD session configuration.

**Examples:**
```bash
loxicmd set bfd 32.32.32.2 --interval=100000 --retryCount=5
```

---

### Parameter (param)

**Syntax:**
```bash
loxicmd set param [options]
```

**Description:** Set system parameters and configuration.

**Examples:**
```bash
loxicmd set param --option=value
```

---

## RESET Commands

### L4 Trace Stats (l4trace-stats)

**Syntax:**
```bash
loxicmd reset l4trace-stats
```

**Description:** Clear all L4 connection tracing statistics counters.

**Examples:**
```bash
loxicmd reset l4trace-stats
```

---

### Security Rate Stats (securityrate-stats)

**Syntax:**
```bash
loxicmd reset securityrate-stats
```

**Description:** Reset security rate limiting statistics.

**Examples:**
```bash
loxicmd reset securityrate-stats
```

---

## DUMP Commands

### Save Configuration (save)

**Syntax:**
```bash
loxicmd save [--path=<directory>]
```

**Description:** Save current configuration to files.

**Examples:**
```bash
# Save to default path
loxicmd save

# Save to custom path
loxicmd save --path=/etc/loxilb/
```

---

### Apply Configuration (apply)

**Syntax:**
```bash
loxicmd apply [--path=<directory>]
```

**Description:** Apply configuration from saved files.

**Examples:**
```bash
# Apply from default path
loxicmd apply

# Apply from custom path
loxicmd apply --path=/etc/loxilb/
```

---

## Global Flags

All commands support these global flags:

- `-o, --output` - Output format: `table`, `wide`, or `json`
- `--server` - LoxiLB server address (default: localhost)
- `--port` - LoxiLB API port (default: 11111)
- `--timeout` - Request timeout in seconds
- `--help` - Show help information

**Examples:**
```bash
# JSON output
loxicmd get lb -o json

# Wide table output
loxicmd get lb -o wide

# Connect to remote server
loxicmd --server 192.168.1.100 --port 8080 get lb

# With timeout
loxicmd --timeout 30 get lb
```

---

## Command Summary by Category

### Network Configuration
- `create/delete/get route` - Static routing
- `create/delete/get neighbor` - ARP/neighbor table
- `create/delete/get ip` - IP address management
- `create/delete/get vlan` - VLAN configuration
- `create/delete/get vlanmember` - VLAN membership
- `create/delete/get vxlan` - VXLAN tunnels
- `create/delete/get vxlanpeer` - VXLAN peers
- `create/delete/get fdb` - Forwarding database

### Load Balancing
- `create/delete/get lb` - Load balancer rules
- `create/delete/get endpoint` - Health monitoring
- `create/delete/get session` - Mobile sessions (GTP)
- `create/delete/get sessionulcl` - Session UL/CL

### Security & Filtering
- `create/delete/get firewall` - Firewall rules
- `create/delete/get ipfilter` - IP whitelist/blacklist
- `create/delete/get synflood` - SYN flood protection
- `create/delete/get securityrate` - Unified rate limiting
- `reset securityrate-stats` - Reset rate limit stats

### SSL/TLS
- `create/delete/get sni` - SNI certificate management

### High Availability
- `create/delete/get bfd` - BFD sessions
- `set bfd` - BFD configuration
- `get hastate` - HA state

### BGP Routing
- `create/delete/get bgpneighbor` - BGP neighbors

### Traffic Management
- `create/delete/get policy` - Traffic policing
- `create/delete/get mirror` - Traffic mirroring

### Observability & Tracing
- `create/delete/get l4trace` - L4 connection tracing
- `set l4trace-sampling` - L4 sampling rate
- `reset l4trace-stats` - Reset L4 stats
- `get/set/delete trace` - HTTP/HTTPS tracing
- `set trace enable/disable` - Enable/disable tracing
- `set trace otlp` - Configure OTLP endpoint
- `get trace status/otlp/catalogs/parsers` - Trace info

### System Management
- `get status` - System status
- `get param` - System parameters
- `set param` - Configure parameters
- `get lbversion` - Version info
- `get llmcatalog` - LLM catalogs
- `get port` - Port statistics
- `get netlink` - Network interfaces
- `get conntrack` - Connection tracking
- `save/apply` - Configuration persistence
- `set login` - Authentication

---

## Resource Types Summary

| Resource Type | Create | Get | Delete | Set | Reset | Aliases |
|--------------|--------|-----|--------|-----|-------|---------|
| loadbalancer | ✓ | ✓ | ✓ | - | - | lb, lbs |
| firewall | ✓ | ✓ | ✓ | - | - | fw |
| route | ✓ | ✓ | ✓ | - | - | - |
| vlan | ✓ | ✓ | ✓ | - | - | - |
| vlanmember | ✓ | - | ✓ | - | - | vlan-member |
| l4trace | ✓ | ✓ | ✓ | ✓ | ✓ | - |
| trace | - | ✓ | ✓ | ✓ | - | - |
| ipfilter | ✓ | ✓ | ✓ | - | - | ipf |
| sni | ✓ | ✓ | ✓ | - | - | - |
| bfd | ✓ | ✓ | ✓ | ✓ | - | bfd-session |
| bgpneighbor | ✓ | ✓ | ✓ | - | - | bgpnei |
| session | ✓ | ✓ | ✓ | - | - | - |
| sessionulcl | ✓ | ✓ | ✓ | - | - | ulcl |
| endpoint | ✓ | ✓ | ✓ | - | - | ep |
| neighbor | ✓ | ✓ | ✓ | - | - | nei |
| fdb | ✓ | ✓ | ✓ | - | - | - |
| vxlan | ✓ | ✓ | ✓ | - | - | - |
| vxlanpeer | ✓ | - | ✓ | - | - | vxlan-peer |
| policy | ✓ | ✓ | ✓ | - | - | pol |
| mirror | ✓ | ✓ | ✓ | - | - | mirr |
| ip | ✓ | ✓ | ✓ | - | - | ipaddress |
| synflood | ✓ | ✓ | ✓ | - | - | - |
| securityrate | ✓ | ✓ | ✓ | - | ✓ | - |
| hastate | - | ✓ | - | - | - | - |
| conntrack | - | ✓ | - | - | - | ct |
| lbversion | - | ✓ | - | - | - | - |
| llmcatalog | - | ✓ | - | - | - | - |
| port | - | ✓ | - | - | - | - |
| netlink | - | ✓ | - | - | - | - |
| param | - | ✓ | - | ✓ | - | - |
| status | - | ✓ | - | - | - | - |

---

## Additional Notes

### Port Range Syntax
- Single port: `80:8080`
- Port range source: `8080-8081:32015`
- Port range target: `5000:5201-5300`

### IP/CIDR Notation
- IPv4: `192.168.1.0/24`
- IPv6: `2001:db8::/32`
- Single IP: `10.0.0.1/32`

### Weight Syntax
Endpoints are specified as `IP:Weight` pairs, e.g., `10.0.0.1:80,10.0.0.2:20`

### Protocol Numbers
Common protocol numbers:
- TCP: 6
- UDP: 17
- ICMP: 1
- SCTP: 132

### Attachment Types
For policies and mirrors, attachment types indicate where the policy/mirror is applied:
- Port-based attachment
- Rule-based attachment

---

## Version Information

This catalog documents the CLI commands as of the current loxilb-enterprise codebase.
For the most up-to-date information, use `loxicmd <command> --help`.

---

*End of CLI Command Catalog*
