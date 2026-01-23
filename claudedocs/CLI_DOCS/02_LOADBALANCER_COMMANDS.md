# Load Balancer Commands Reference

**Category:** Load Balancing  
**Command Prefix:** `lb`, `loadbalancer`

---

## Command Summary

| Command | Description |
|---------|-------------|
| [`create lb`](#create-lb) | Create a new load balancer service |
| [`get lb`](#get-lb) | Display load balancer information |
| [`delete lb`](#delete-lb) | Remove a load balancer service |

---

## create lb

Create a new load balancer service with specified endpoints and configuration.

### Syntax

```bash
loxicmd create lb <EXTERNAL-IP> \
  [--tcp=<port>:<targetPort>[,<port>:<targetPort>...]] \
  [--udp=<port>:<targetPort>[,<port>:<targetPort>...]] \
  [--sctp=<port>:<targetPort>[,<port>:<targetPort>...]] \
  [--icmp] \
  [--endpoints=<ip>:<weight>[,<ip>:<weight>...]] \
  [--select={rr|hash|priority|persist|lc|n2|n3|quiccid|chwbl|gpuaware|chwblwrr}] \
  [--mode={onearm|fullnat|dsr|fullproxy|hostonearm}] \
  [--bgp] \
  [--monitor] \
  [--security={https|e2ehttps|none}] \
  [--host=<hostname>] \
  [--path-prefix=<path>] \
  [--path-match-mode={disabled|prefix|exact}] \
  [--backend-protocol={http|https}] \
  [--name=<service-name>] \
  [--secips=<ip>[,<ip>...]] \
  [--sources=<ip>[,<ip>...]] \
  [--mark=<value>] \
  [--inatimeout=<seconds>] \
  [--ppv2en] \
  [--egress] \
  [--llmtype=<catalog-name>] \
  [--trace-type=<catalog-id>] \
  [--session-header-name=<header>] \
  [--chwbl-prefix-hash-level=<1-3>] \
  [--chwbl-prefix-hash-flags=<0-3>] \
  [--chwbl-mean-load-factor=<100-200>] \
  [--chwbl-replication=<1-100>] \
  [--chwbl-enable-cache-salt] \
  [--attachEP] \
  [--detachEP]
```

### Parameters

#### Required Parameters

##### `<EXTERNAL-IP>`
**Description:** External (virtual) IP address for the load balancer service  
**Format:** IPv4 or IPv6 address  
**Examples:** `192.168.0.200`, `2001:db8::1`

#### Protocol Flags (At least one required)

##### `--tcp=<port>:<targetPort>`
**Description:** TCP port mapping from external port to backend target port  
**Format:** 
- Single port: `<port>:<targetPort>` (e.g., `80:8080`)
- Port range: `<port_start>-<port_end>:<targetPort>` (e.g., `8080-8081:8080`)
- Target range: `<port>:<targetPort_start>-<targetPort_end>` (e.g., `5000:5201-5300`)
- Multiple mappings: `<port1>:<targetPort1>,<port2>:<targetPort2>`

**Examples:**
```bash
--tcp=80:8080                    # Single port
--tcp=8080-8081:32015            # Source port range
--tcp=5000:5201-5300             # Target port range
--tcp=80:8080,443:8443           # Multiple ports
```

##### `--udp=<port>:<targetPort>`
**Description:** UDP port mapping  
**Format:** Same as --tcp  
**Examples:**
```bash
--udp=53:5353                    # DNS forwarding
--udp=1194:1194                  # OpenVPN
```

##### `--sctp=<port>:<targetPort>`
**Description:** SCTP port mapping (for telecom/5G workloads)  
**Format:** Same as --tcp  
**Examples:**
```bash
--sctp=38412:38412               # NGAP (5G N2 interface)
--sctp=2905:2905                 # M3UA
```

##### `--icmp`
**Description:** Enable ICMP load balancing  
**Default:** Disabled  
**Usage:** Used for ICMP-based health monitoring or specialized networking

#### Optional Parameters

##### `--endpoints=<ip>:<weight>[,<ip>:<weight>...]`
**Description:** Backend endpoint configuration with load distribution weights  
**Format:** `<IP_address>:<weight>`  
**Weight Range:** 1-100 (higher = more traffic)  
**Default Weight:** 1

**Examples:**
```bash
--endpoints=10.0.0.1:1,10.0.0.2:1                    # Equal distribution
--endpoints=10.0.0.1:80,10.0.0.2:20                  # 80% to first, 20% to second
--endpoints=10.0.0.1:1,10.0.0.2:1,10.0.0.3:1         # Three equal backends
```

##### `--select={rr|hash|priority|persist|lc|n2|n3|quiccid|chwbl|gpuaware|chwblwrr}`
**Description:** Load balancing algorithm selection  
**Default:** `rr` (round-robin)

**Selection Algorithms:**

| Algorithm | Description | Use Case |
|-----------|-------------|----------|
| `rr` | Round-robin | Simple rotation through endpoints |
| `hash` | Hash-based (5-tuple) | Session affinity based on connection parameters |
| `priority` | Weighted round-robin | Weight-based distribution (use with endpoint weights) |
| `persist` | Source IP persistence | Same client always to same backend |
| `lc` | Least connections | Route to endpoint with fewest active connections |
| `n2` | N2 interface params | 5G control plane (requires fullproxy mode) |
| `n3` | N3 interface params | 5G user plane routing |
| `quiccid` | QUIC Connection ID | QUIC protocol-aware routing |
| `chwbl` | Consistent hash with bounded loads | Advanced consistent hashing (fullproxy only) |
| `gpuaware` | GPU-aware scheduling | AI/ML workloads with GPU metrics |
| `chwblwrr` | Weighted consistent hash | Weight-proportional consistent hashing with bounded loads |

**Examples:**
```bash
--select=rr                      # Default round-robin
--select=hash                    # Session affinity
--select=priority                # Use endpoint weights
--select=persist                 # Sticky sessions
--select=lc                      # Least connections
--select=chwbl                   # Consistent hashing (advanced)
--select=gpuaware                # GPU-aware (AI workloads)
```

##### `--mode={onearm|fullnat|fullproxy|dsr|hostonearm}`
**Description:** Load balancer operating mode  
**Default:** `default` (onearm)

**Operating Modes:**

| Mode | Description | Use Case | Return Traffic |
|------|-------------|----------|----------------|
| `onearm` | LB uses its own IP as source | Simple NAT mode | Via LB |
| `fullnat` | LB uses service IP as source | Full NAT translation | Via LB |
| `dsr` | Direct Server Return | High performance | Direct to client |
| `fullproxy` | L7 proxy mode | HTTP/HTTPS inspection, SSL termination | Via LB |
| `hostonearm` | Host-based one-arm | Container/pod environments | Via LB |

**Notes:**
- `dsr` requires same subnet or routing configuration
- `dsr` only works with `hash` selection algorithm
- `fullproxy` required for L7 features (host routing, path matching, SSL)
- `fullproxy` required for `n2`, `chwbl`, `chwblwrr` algorithms

**Examples:**
```bash
--mode=onearm                    # Default NAT mode
--mode=fullnat                   # Full NAT
--mode=dsr                       # Direct return (must use --select=hash)
--mode=fullproxy                 # L7 proxy for HTTP/HTTPS
--mode=hostonearm                # For containers
```

##### `--bgp`
**Description:** Enable BGP advertisement for this service IP  
**Default:** Disabled  
**Usage:** Automatically advertise the external IP via BGP (requires BGP configuration)

```bash
--bgp                            # Enable BGP advertisement
```

##### `--monitor`
**Description:** Enable endpoint health monitoring  
**Default:** Enabled  
**Usage:** Periodic health checks to backend endpoints

```bash
--monitor=false                  # Disable health monitoring
```

##### `--security={https|e2ehttps|none}`
**Description:** SSL/TLS security mode  
**Default:** `none`  
**Requirements:** Requires `fullproxy` mode

**Security Modes:**

| Mode | Description | Certificate Location |
|------|-------------|---------------------|
| `none` | No SSL/TLS | N/A |
| `https` | SSL termination at LB | LB only |
| `e2ehttps` | End-to-end encryption | LB and backends |

**Examples:**
```bash
--security=https                 # Terminate SSL at LB
--security=e2ehttps              # Encrypt to backends too
```

##### `--host=<hostname>`
**Description:** Virtual host routing (SNI-based)  
**Format:** Fully qualified domain name  
**Requirements:** Requires `fullproxy` mode and `--security=https` or `--security=e2ehttps`  
**Usage:** Route based on HTTP Host header or TLS SNI

**Examples:**
```bash
--host=api.example.com           # Route traffic for this hostname
--host=www.example.com           # Different rule for different hostname
```

##### `--path-prefix=<path>`
**Description:** URL path prefix for routing  
**Format:** URI path starting with `/`  
**Requirements:** Requires `fullproxy` mode and `--host`  
**Usage:** Combine with host for path-based routing

**Examples:**
```bash
--path-prefix=/api/v1            # Match /api/v1/*
--path-prefix=/users             # Match /users/*
--path-prefix=/                  # Match all paths (root)
```

##### `--path-match-mode={disabled|prefix|exact}`
**Description:** Path matching algorithm  
**Default:** `disabled` (hostname-only routing)  
**Requirements:** Requires `--path-prefix`

**Match Modes:**

| Mode | Description | Example |
|------|-------------|---------|
| `disabled` | Ignore path, host-only | Any path matches |
| `prefix` | Longest Prefix Match (LPM) | `/api/v1` matches `/api/v1/users` |
| `exact` | Exact path match only | `/api/status` matches only `/api/status` |

**Examples:**
```bash
--path-match-mode=prefix         # LPM routing
--path-match-mode=exact          # Exact match only
--path-match-mode=disabled       # Host-only (default)
```

##### `--backend-protocol={http|https}`
**Description:** Protocol to use when connecting to backends  
**Default:** `http`  
**Usage:** Use `https` for end-to-end encryption

```bash
--backend-protocol=https         # Encrypt to backends
```

##### `--name=<service-name>`
**Description:** Friendly name for the load balancer rule  
**Format:** Alphanumeric string  
**Usage:** Easier identification and management

```bash
--name=http-service              # Name the rule
--name=api-gateway               # Descriptive name
```

##### `--secips=<ip>[,<ip>...]`
**Description:** Secondary IP addresses for the service  
**Format:** Comma-separated IP list  
**Usage:** Multiple IPs for the same service (anycast-like)

```bash
--secips=192.168.0.201,192.168.0.202
```

##### `--sources=<ip>[,<ip>...]`
**Description:** Source IP whitelist (allowed clients)  
**Format:** CIDR notation, comma-separated  
**Usage:** Restrict access to specific source IPs

```bash
--sources=10.0.0.0/8,192.168.1.0/24    # Allow these subnets
--sources=1.2.3.4/32                    # Allow single IP
```

##### `--mark=<value>`
**Description:** Set packet mark value for iptables integration  
**Type:** Unsigned 32-bit integer  
**Usage:** Integration with Linux firewall rules

```bash
--mark=100                       # Set mark to 100
```

##### `--inatimeout=<seconds>`
**Description:** Inactive connection timeout  
**Default:** System default (typically 300 seconds)  
**Range:** 1-3600 seconds  
**Usage:** Timeout for idle connections

```bash
--inatimeout=600                 # 10 minute timeout
--inatimeout=60                  # 1 minute timeout
```

##### `--ppv2en`
**Description:** Enable PROXY Protocol v2  
**Default:** Disabled  
**Usage:** Preserve client IP information when forwarding to backends  
**Compatibility:** Backend must support PROXY protocol

```bash
--ppv2en                         # Enable PROXY protocol
```

##### `--egress`
**Description:** Mark as egress load balancer  
**Default:** Ingress  
**Usage:** For outbound traffic load balancing

```bash
--egress                         # Egress mode
```

##### `--llmtype=<catalog-name>`
**Description:** LLM catalog profile for AI workloads  
**Format:** Catalog name from `/config/llm-catalogs`  
**Usage:** Apply AI/ML-specific optimizations

**Available Catalogs:**
- `chat-interactive` - Real-time chat applications
- `code-generation` - Code completion services
- `rag-longcontext` - Retrieval augmented generation
- `batch-inference` - Batch processing

```bash
--llmtype=chat-interactive       # Optimize for chat
--llmtype=code-generation        # Optimize for code gen
```

##### `--trace-type=<catalog-id>`
**Description:** Apply tracing catalog for protocol analysis  
**Format:** Catalog ID from trace system  
**Usage:** Enable protocol-specific tracing

```bash
--trace-type=http-standard       # Standard HTTP tracing
```

##### `--session-header-name=<header>`
**Description:** HTTP header for session persistence  
**Requirements:** Requires `--select=persist` and `fullproxy` mode  
**Usage:** Extract session ID from custom header

```bash
--session-header-name=X-Session-ID       # Use custom header
--session-header-name=mcp-session-id     # MCP session header
```

#### CHWBL (Consistent Hash with Bounded Loads) Parameters

Advanced parameters for `--select=chwbl` and `--select=chwblwrr`:

##### `--chwbl-prefix-hash-level=<1-3>`
**Description:** Number of URI path segments to include in hash  
**Default:** 2  
**Range:** 1-3  
**Usage:** Control hash key granularity

```bash
--chwbl-prefix-hash-level=2      # Hash first 2 path segments
# /api/v1/users -> hash("/api/v1")
```

##### `--chwbl-prefix-hash-flags=<0-3>`
**Description:** Additional hash input flags  
**Default:** 0  
**Values:**
- `0` - Path only
- `1` - Include query string
- `2` - Include HTTP method
- `3` - Both query and method

```bash
--chwbl-prefix-hash-flags=3      # Include query & method
```

##### `--chwbl-mean-load-factor=<100-200>`
**Description:** Target load balance factor (percentage)  
**Default:** 125  
**Range:** 100-200  
**Usage:** 125 = allow 25% imbalance, 100 = perfect balance

```bash
--chwbl-mean-load-factor=125     # Default
--chwbl-mean-load-factor=110     # Stricter balance
```

##### `--chwbl-replication=<1-100>`
**Description:** Virtual node replication factor  
**Default:** 10  
**Range:** 1-100  
**Usage:** Higher = better distribution, more memory

```bash
--chwbl-replication=100          # Maximum distribution
--chwbl-replication=10           # Default
```

##### `--chwbl-enable-cache-salt`
**Description:** Enable cache key salting  
**Default:** Disabled  
**Usage:** Prevent hash collision attacks

```bash
--chwbl-enable-cache-salt        # Enable salting
```

#### Endpoint Management Flags

##### `--attachEP`
**Description:** Attach endpoint to existing load balancer  
**Usage:** Add new backends to running service

```bash
--attachEP                       # Add mode
```

##### `--detachEP`
**Description:** Detach endpoint from existing load balancer  
**Usage:** Remove backends from running service

```bash
--detachEP                       # Remove mode
```

---

### Examples

#### Example 1: Simple HTTP Load Balancer

```bash
loxicmd create lb 192.168.0.200 \
  --tcp=80:8080 \
  --endpoints=10.0.0.1:1,10.0.0.2:1,10.0.0.3:1
```

**Description:** Basic HTTP load balancer with round-robin across three backends.

#### Example 2: Port Range Load Balancing

```bash
loxicmd create lb 192.168.0.200 \
  --tcp=8080-8081:32015 \
  --endpoints=10.212.0.1:1,10.212.0.2:1
```

**Description:** Load balance ports 8080 and 8081 to backend port 32015.

#### Example 3: HTTPS Load Balancer with SSL Termination

```bash
# First, register certificate
loxicmd create sni api.example.com

# Then create HTTPS LB
loxicmd create lb 192.168.0.200 \
  --tcp=443:8080 \
  --endpoints=10.0.0.1:1,10.0.0.2:1 \
  --security=https \
  --host=api.example.com \
  --mode=fullproxy
```

**Description:** HTTPS load balancer with SSL termination and host-based routing.

#### Example 4: Path-Based Routing

```bash
loxicmd create lb 192.168.0.200 \
  --tcp=80:8080 \
  --endpoints=10.0.0.1:1,10.0.0.2:1 \
  --host=api.example.com \
  --path-prefix=/v1/users \
  --path-match-mode=prefix \
  --mode=fullproxy
```

**Description:** Route `/v1/users/*` requests to specific backends.

#### Example 5: Weighted Round-Robin

```bash
loxicmd create lb 192.168.0.200 \
  --tcp=80:8080 \
  --endpoints=10.0.0.1:80,10.0.0.2:20 \
  --select=priority
```

**Description:** 80% of traffic to first backend, 20% to second.

#### Example 6: Persistent Sessions with Custom Header

```bash
loxicmd create lb 192.168.0.200 \
  --tcp=80:8080 \
  --endpoints=10.0.0.1:1,10.0.0.2:1 \
  --select=persist \
  --session-header-name=X-Session-ID \
  --mode=fullproxy
```

**Description:** Session affinity based on custom HTTP header.

#### Example 7: Consistent Hash with Bounded Loads (CHWBL)

```bash
loxicmd create lb 192.168.0.200 \
  --tcp=80:8080 \
  --mode=fullproxy \
  --select=chwbl \
  --endpoints=10.0.0.1:1,10.0.0.2:1,10.0.0.3:1 \
  --chwbl-prefix-hash-level=2 \
  --chwbl-mean-load-factor=125 \
  --chwbl-replication=100
```

**Description:** Advanced consistent hashing with load balancing guarantees.

#### Example 8: GPU-Aware Load Balancing for AI

```bash
loxicmd create lb 192.168.0.200 \
  --tcp=80:8080 \
  --endpoints=10.0.0.1:1,10.0.0.2:1 \
  --select=gpuaware \
  --llmtype=chat-interactive \
  --mode=fullproxy
```

**Description:** AI workload routing based on GPU metrics.

#### Example 9: DSR (Direct Server Return) Mode

```bash
loxicmd create lb 192.168.0.200 \
  --tcp=80:80 \
  --endpoints=10.0.0.1:1,10.0.0.2:1 \
  --mode=dsr \
  --select=hash
```

**Description:** High-performance mode with direct return traffic.

#### Example 10: BGP-Announced Service

```bash
loxicmd create lb 192.168.0.200 \
  --tcp=80:8080 \
  --endpoints=10.0.0.1:1,10.0.0.2:1 \
  --bgp
```

**Description:** Load balancer with automatic BGP route advertisement.

---

## get lb

Display load balancer service information.

### Syntax

```bash
loxicmd get lb [--servName=<service-name>] [-o {wide|json}]
```

### Parameters

#### Optional Parameters

##### `--servName=<service-name>`
**Description:** Filter by service name  
**Usage:** Display specific service only

```bash
loxicmd get lb --servName=http-service
```

### Output Fields

#### Default Table Output

| Field | Description |
|-------|-------------|
| EXT-IP | External (virtual) IP address |
| PORT | External port (or port range) |
| PROTO | Protocol (tcp, udp, sctp, icmp) |
| SELECT | Selection algorithm |
| ENDPOINTS | Backend endpoints with weights |

#### Wide Output (`-o wide`)

Additional fields:
| Field | Description |
|-------|-------------|
| MODE | Operating mode |
| BGP | BGP announcement status |
| MONITOR | Health monitoring status |
| SECURITY | SSL/TLS mode |
| HOST | Virtual hostname |
| PATH | Path prefix |
| NAME | Service name |

### Examples

#### Example 1: List All Load Balancers

```bash
$ loxicmd get lb

EXT-IP          PORT  PROTO  SELECT  ENDPOINTS                          
192.168.0.200   80    tcp    rr      10.0.0.1:8080:1, 10.0.0.2:8080:1
192.168.0.201   443   tcp    hash    10.0.0.3:8443:1, 10.0.0.4:8443:1
```

#### Example 2: Wide Output

```bash
$ loxicmd get lb -o wide

EXT-IP          PORT  PROTO  SELECT  MODE      BGP  MONITOR  SECURITY  ENDPOINTS                          
192.168.0.200   80    tcp    rr      default   no   yes      none      10.0.0.1:8080:1, 10.0.0.2:8080:1
192.168.0.201   443   tcp    hash    fullproxy yes  yes      https     10.0.0.3:8443:1, 10.0.0.4:8443:1
```

#### Example 3: JSON Output

```bash
$ loxicmd get lb -o json | jq .

{
  "lbAttr": [
    {
      "serviceArguments": {
        "externalIP": "192.168.0.200",
        "port": 80,
        "protocol": "tcp",
        "sel": 0,
        "mode": 0
      },
      "endpoints": [
        {
          "endpointIP": "10.0.0.1",
          "targetPort": 8080,
          "weight": 1,
          "state": "active"
        }
      ]
    }
  ]
}
```

#### Example 4: Filter by Service Name

```bash
$ loxicmd get lb --servName=api-gateway

EXT-IP          PORT  PROTO  SELECT  ENDPOINTS                          
192.168.0.200   443   tcp    persist 10.0.0.1:8443:1, 10.0.0.2:8443:1
```

---

## delete lb

Remove a load balancer service.

### Syntax

```bash
# Delete by external IP, port, and protocol
loxicmd delete lb <EXTERNAL-IP> <PORT> <PROTOCOL> [--bgp]

# Delete by service name
loxicmd delete lb --name=<service-name>

# Delete by host and path
loxicmd delete lb <EXTERNAL-IP> <PORT> <PROTOCOL> \
  --host=<hostname> \
  [--path-prefix=<path>] \
  [--path-match-mode={disabled|prefix|exact}]

# Delete all load balancers
loxicmd delete lb --all
```

### Parameters

#### Deletion Methods

**Method 1: By IP/Port/Protocol**
```bash
loxicmd delete lb <EXTERNAL-IP> <PORT> <PROTOCOL>
```

**Method 2: By Service Name**
```bash
loxicmd delete lb --name=<service-name>
```

**Method 3: By Host/Path**
```bash
loxicmd delete lb <EXTERNAL-IP> <PORT> <PROTOCOL> \
  --host=<hostname> \
  --path-prefix=<path>
```

**Method 4: Delete All**
```bash
loxicmd delete lb --all
```

#### Optional Parameters

##### `--bgp`
**Description:** Also withdraw BGP announcement  
**Usage:** For BGP-announced services

```bash
--bgp                            # Withdraw from BGP
```

### Examples

#### Example 1: Delete by IP/Port/Protocol

```bash
loxicmd delete lb 192.168.0.200 80 tcp
```

#### Example 2: Delete by Service Name

```bash
loxicmd delete lb --name=http-service
```

#### Example 3: Delete with BGP Withdrawal

```bash
loxicmd delete lb 192.168.0.200 80 tcp --bgp
```

#### Example 4: Delete Specific Host/Path Rule

```bash
loxicmd delete lb 192.168.0.200 80 tcp \
  --host=api.example.com \
  --path-prefix=/v1/users \
  --path-match-mode=prefix
```

#### Example 5: Delete All Load Balancers

```bash
loxicmd delete lb --all
```

**Warning:** This removes ALL load balancer services. Use with caution!

---

## Related Commands

- [`get conntrack`](./06_TRACING_COMMANDS.md#get-conntrack) - View active connections
- [`create endpoint`](./08_ADVANCED_COMMANDS.md#create-endpoint) - Configure endpoint monitoring
- [`create sni`](./05_SSL_TLS_COMMANDS.md#create-sni) - Register SSL certificates
- [`create bgpneighbor`](./07_HA_COMMANDS.md#create-bgpneighbor) - Configure BGP for service announcement

---

## API Mapping

| CLI Command | HTTP Method | API Endpoint |
|-------------|-------------|--------------|
| `create lb` | POST | `/config/loadbalancer` |
| `get lb` | GET | `/config/loadbalancer/all` |
| `delete lb` (by IP) | DELETE | `/config/loadbalancer/externalipaddress/{ip}/port/{port}/protocol/{proto}` |
| `delete lb` (by name) | DELETE | `/config/loadbalancer/name/{name}` |
| `delete lb` (all) | DELETE | `/config/loadbalancer/all` |

---

**[Back to Index](./00_CLI_REFERENCE_INDEX.md)** | **[Next: Security Commands →](./03_SECURITY_COMMANDS.md)**
