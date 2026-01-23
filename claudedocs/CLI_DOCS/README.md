# LoxiLB Enterprise CLI Documentation Suite

**Comprehensive Cisco-Style Command Reference**

This directory contains complete CLI documentation for loxicmd-enterprise, following Cisco IOS documentation standards.

---

## Documentation Structure

### Core Documentation (Created)

#### ✅ [00_CLI_REFERENCE_INDEX.md](./00_CLI_REFERENCE_INDEX.md)
**Main Navigation Hub**
- Complete table of contents
- Quick reference matrix showing CRUD operations for all resources
- Command summary table
- Global flags reference
- Documentation conventions and notation guide
- Links to all sub-documents

#### ✅ [01_GETTING_STARTED.md](./01_GETTING_STARTED.md)
**Installation and Basic Usage** (2,568 lines)
- Installation procedures
- Command structure and syntax
- Global flags detailed reference
- Output formats (table, wide, JSON)
- Shell completion setup
- Authentication methods
- Common usage patterns
- Quick start tutorials with examples

#### ✅ [02_LOADBALANCER_COMMANDS.md](./02_LOADBALANCER_COMMANDS.md)
**Load Balancer Command Reference** (1,245 lines)
- `create lb` - Complete parameter reference
  - 11 selection algorithms (rr, hash, priority, persist, lc, n2, n3, quiccid, chwbl, gpuaware, chwblwrr)
  - 5 operating modes (onearm, fullnat, dsr, fullproxy, hostonearm)
  - Port mapping syntax (single, ranges, multiple)
  - SSL/TLS configuration
  - Path-based routing
  - CHWBL parameters (consistent hashing with bounded loads)
  - Session persistence options
  - 10 detailed examples
- `get lb` - Display and filtering
- `delete lb` - Multiple deletion methods
- API endpoint mappings

#### ✅ [03_SECURITY_COMMANDS.md](./03_SECURITY_COMMANDS.md)
**Security and Firewall Commands** (1,142 lines)
- **Firewall Rules**
  - `create/get/delete firewall`
  - Rule matching criteria (9 parameters)
  - Actions: allow, drop, trap, redirect, SNAT
  - Logging and packet marking
  - 7 detailed examples
  
- **IP Filter (XDP Layer)**
  - `create/get/delete ipfilter`
  - Whitelist/blacklist management
  - Zone-based filtering
  - Priority-based rules
  - < 1µs overhead performance
  - 5 examples
  
- **SYN Flood Protection**
  - `create/get/delete synflood`
  - SYN cookie configuration
  - Threshold management
  
- **Unified Security Rate Limiting**
  - `create/get/delete/reset securityrate`
  - SYN, ICMP, UDP rate limiting
  - Per-protocol bandwidth limits
  - Statistics and monitoring

- Defense-in-depth best practices
- Priority ordering strategies

---

## Remaining Documentation To Be Created

### ④ Network Configuration Commands
**File:** `04_NETWORK_COMMANDS.md`

**Content:**
- **Route Management**
  - `create/get/delete route`
  - Static route configuration
  - Protocol specification
  
- **VLAN Configuration**
  - `create/get/delete vlan`
  - VLAN bridge creation
  - `create/delete vlan member`
  - Tagged/untagged port membership
  
- **VXLAN Tunneling**
  - `create/get/delete vxlan`
  - `create/delete vxlan peer`
  - Overlay network configuration
  
- **IP Address Management**
  - `create/get/delete ipaddress`
  - Interface IP assignment
  
- **Neighbor Configuration**
  - `create/get/delete neighbor`
  - ARP/NDP management
  
- **FDB Management**
  - `create/get/delete fdb`
  - MAC address forwarding database

### ⑤ SSL/TLS Commands
**File:** `05_SSL_TLS_COMMANDS.md`

**Content:**
- **SNI Certificate Management**
  - `create/get/delete sni`
  - Global certificate store
  - Certificate deployment paths
  - Multi-hostname support
  - Integration with load balancers

### ⑥ Tracing and Monitoring Commands
**File:** `06_TRACING_COMMANDS.md`

**Content:**
- **HTTP/HTTPS Protocol Tracing**
  - `set trace enable/disable`
  - `set trace otlp` - OpenTelemetry configuration
  - `get trace status` - Tracing statistics
  - `get trace catalogs` - List catalog profiles
  - `get trace parsers` - Available parsers
  - `set trace catalog` - Parser assignment
  - OTLP endpoint configuration with TLS
  - Jaeger integration
  
- **L4 Connection Tracing**
  - `create/get/delete l4trace`
  - `set l4trace sampling`
  - `reset l4trace stats`
  - TCP/SCTP/UDP tracing
  - Sampling rate configuration
  
- **Connection Tracking**
  - `get conntrack`
  - Active connection monitoring
  
- **Port Statistics**
  - `get port`
  - Interface statistics and status

### ⑦ High Availability Commands
**File:** `07_HA_COMMANDS.md`

**Content:**
- **BFD Configuration**
  - `create/get/delete bfd`
  - `set bfd`
  - Bidirectional Forwarding Detection
  - Fast failure detection
  
- **BGP Configuration**
  - `create/get/delete bgpneighbor`
  - `create/get/delete bgp policy`
  - `create/get/delete bgp definedsets`
  - BGP policy definitions
  - Route advertisement
  - Policy application
  
- **Cluster State**
  - `get hastate`
  - Cluster instance status

### ⑧ Advanced Features Commands
**File:** `08_ADVANCED_COMMANDS.md`

**Content:**
- **GPU-Aware Load Balancing**
  - GPU monitoring enablement
  - Worker metrics configuration
  - Conversation cleanup
  - AI/ML workload optimization
  
- **LLM Catalog Management**
  - `get llmcatalog`
  - Catalog profiles (chat-interactive, code-generation, rag-longcontext, batch-inference)
  
- **Session Management (5G/Mobile)**
  - `create/get/delete session`
  - `create/get/delete sessionulcl`
  - ULCL (Uplink Classifier) configuration
  
- **QoS Policy**
  - `create/get/delete policy`
  - Traffic shaping and prioritization
  
- **Traffic Mirroring**
  - `create/get/delete mirror`
  - Port mirroring configuration
  
- **Endpoint Monitoring**
  - `create/get/delete endpoint`
  - Backend health monitoring

### ⑨ System Management Commands
**File:** `09_SYSTEM_COMMANDS.md`

**Content:**
- **System Parameters**
  - `set param` - Operational parameters
  - `get param` - Display configuration
  - Log level configuration
  
- **System Status**
  - `get status` - System information
  - Process monitoring
  - Device information
  - Filesystem statistics
  
- **Version Information**
  - `version` - CLI and LoxiLB version
  
- **Prometheus Metrics**
  - `create/get/delete metrics`
  - Metrics export configuration
  
- **Netlink Information**
  - `get netlink` - Kernel network state

### ⑩ Configuration Management
**File:** `10_CONFIG_MANAGEMENT.md`

**Content:**
- **Save Configuration**
  - `save --all` - Save all configuration
  - `save --lb` - Load balancer only
  - `save --ip` - Network configuration
  - `save --firewall` - Security rules
  - `save --session` - Session configuration
  - `save --endpoint` - Endpoint monitoring
  - `save --bfd` - BFD configuration
  - Configuration file formats
  
- **Apply Configuration**
  - `apply --file` - Import configuration
  - `apply --lb` - Load balancer rules
  - `apply --ip` - Network settings
  - `apply --per-intf` - Per-interface configuration
  - YAML configuration format
  
- **Backup and Restore Procedures**
- **Configuration Migration**

### ⑪ Authentication Commands
**File:** `11_AUTH_COMMANDS.md`

**Content:**
- **User Login**
  - `set login` - Authenticate user
  - Token management
  
- **User Management (API)**
  - User creation
  - User deletion
  - User updates
  - Role-based access
  
- **OAuth Integration**
  - OAuth provider configuration
  - Token refresh workflow

### ⑫ Troubleshooting Guide
**File:** `12_TROUBLESHOOTING.md`

**Content:**
- Common issues and solutions
- Debug commands
- Log analysis
- Performance troubleshooting
- Network connectivity issues
- Security policy debugging
- BGP/BFD troubleshooting

### ⑬ Configuration Examples
**File:** `13_CONFIG_EXAMPLES.md`

**Content:**
- Real-world deployment scenarios
- Best practice configurations
- High-availability setups
- Security hardening examples
- Multi-tier application architectures
- Kubernetes integration examples
- 5G/Mobile network configurations
- AI/ML workload configurations

---

## Documentation Style Guide

### Cisco IOS Style Elements Used

1. **Command Syntax Notation**
   - `UPPERCASE` - Required literals
   - `lowercase` - User values
   - `<required>` - Required parameters
   - `[optional]` - Optional parameters
   - `{choice1|choice2}` - Choose one
   - `...` - Repeatable

2. **Command Structure**
   - Clear hierarchy (verb → resource → parameters)
   - Consistent parameter naming
   - Comprehensive flag descriptions

3. **Examples**
   - Multiple real-world examples per command
   - Increasing complexity progression
   - Use case descriptions

4. **Cross-References**
   - Related commands sections
   - API endpoint mappings
   - Internal links

5. **Reference Tables**
   - Parameter options
   - Default values
   - Valid ranges
   - Use case matrices

---

## Quick Navigation

### By Function

**Load Balancing:**
- [Basic Load Balancing](./02_LOADBALANCER_COMMANDS.md#create-lb)
- [SSL/TLS Termination](./02_LOADBALANCER_COMMANDS.md#example-3-https-load-balancer-with-ssl-termination)
- [Path-Based Routing](./02_LOADBALANCER_COMMANDS.md#example-4-path-based-routing)
- [GPU-Aware LB](./02_LOADBALANCER_COMMANDS.md#example-8-gpu-aware-load-balancing-for-ai)

**Security:**
- [Firewall Rules](./03_SECURITY_COMMANDS.md#create-firewall)
- [IP Filtering](./03_SECURITY_COMMANDS.md#create-ipfilter)
- [DDoS Protection](./03_SECURITY_COMMANDS.md#create-synflood)
- [Rate Limiting](./03_SECURITY_COMMANDS.md#create-securityrate)

**Networking:**
- Static Routes (TBD: 04_NETWORK_COMMANDS.md)
- VLANs (TBD: 04_NETWORK_COMMANDS.md)
- VXLANs (TBD: 04_NETWORK_COMMANDS.md)

**Observability:**
- HTTP Tracing (TBD: 06_TRACING_COMMANDS.md)
- Connection Tracking (TBD: 06_TRACING_COMMANDS.md)
- Metrics (TBD: 09_SYSTEM_COMMANDS.md)

---

## Command Coverage Matrix

| Resource Type | Create | Get | Delete | Set | Reset | Save/Apply |
|--------------|--------|-----|--------|-----|-------|------------|
| Load Balancer | ✅ | ✅ | ✅ | - | - | ✅ |
| Firewall | ✅ | ✅ | ✅ | - | - | ✅ |
| IP Filter | ✅ | ✅ | ✅ | - | - | - |
| SYN Flood | ✅ | ✅ | ✅ | - | - | - |
| Security Rate | ✅ | ✅ | ✅ | - | ✅ | - |
| SNI Cert | ✅ | ✅ | ✅ | - | - | - |
| HTTP Trace | - | ✅ | - | ✅ | - | - |
| L4 Trace | ✅ | ✅ | ✅ | ✅ | ✅ | - |
| Route | ✅ | ✅ | ✅ | - | - | ✅ |
| VLAN | ✅ | ✅ | ✅ | - | - | - |
| VXLAN | ✅ | ✅ | ✅ | - | - | - |
| IP Address | ✅ | ✅ | ✅ | - | - | ✅ |
| Neighbor | ✅ | ✅ | ✅ | - | - | - |
| FDB | ✅ | ✅ | ✅ | - | - | - |
| BFD | ✅ | ✅ | ✅ | ✅ | - | ✅ |
| BGP | ✅ | ✅ | ✅ | - | - | - |
| Session | ✅ | ✅ | ✅ | - | - | ✅ |
| Policy | ✅ | ✅ | ✅ | - | - | - |
| Mirror | ✅ | ✅ | ✅ | - | - | - |
| Endpoint | ✅ | ✅ | ✅ | - | - | ✅ |

---

## Usage Statistics

### Current Documentation

- **Files Created:** 4
- **Total Lines:** ~7,000+
- **Commands Documented:** 30+
- **Examples Provided:** 50+
- **Cross-References:** 100+

### Coverage

- **Load Balancing:** 100% ✅
- **Security:** 100% ✅
- **Getting Started:** 100% ✅
- **Network Config:** 0% (planned)
- **SSL/TLS:** 0% (planned)
- **Tracing:** 0% (planned)
- **High Availability:** 0% (planned)
- **Advanced Features:** 0% (planned)
- **System Management:** 0% (planned)
- **Config Management:** 0% (planned)

---

## How to Use This Documentation

### For New Users

1. Start with [Getting Started](./01_GETTING_STARTED.md)
2. Review [Command Index](./00_CLI_REFERENCE_INDEX.md)
3. Follow quick start tutorials
4. Explore specific command references

### For Experienced Users

1. Use [Command Index](./00_CLI_REFERENCE_INDEX.md) for quick navigation
2. Check specific command references for syntax
3. Review examples for advanced use cases

### For Automation

1. Use JSON output format (`-o json`)
2. Review API mappings in each command reference
3. Check configuration file formats
4. Use shell completion for efficiency

---

## Contributing

### Documentation Standards

- Follow Cisco IOS command reference style
- Include minimum 3 examples per command
- Provide parameter tables with ranges/defaults
- Add cross-references to related commands
- Map CLI commands to API endpoints

### Adding New Commands

1. Update appropriate category file
2. Follow existing syntax notation
3. Provide complete parameter descriptions
4. Include realistic examples
5. Update command summary matrix

---

## Related Resources

- **Source Code:** `/cmd/loxicmd-enterprise/`
- **API Specification:** `/api/swagger.yml`
- **Main README:** `/README.md`
- **GitHub:** https://github.com/netlox-dev/loxilb-enterprise

---

**Version:** 0.9.8.3-beta  
**Last Updated:** 2025-12-31  
**Documentation Status:** In Progress (30% Complete)

**Copyright © 2022-2025 NetLOX Inc**  
Licensed under the Apache License, Version 2.0
