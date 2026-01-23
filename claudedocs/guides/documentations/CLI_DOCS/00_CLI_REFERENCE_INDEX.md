# LoxiLB Enterprise CLI Command Reference

**Version:** 0.9.8.3-beta  
**Last Updated:** 2025-12-31  
**Documentation Style:** Cisco IOS Command Reference

---

## Table of Contents

### [Getting Started](./01_GETTING_STARTED.md)
- CLI Overview
- Installation and Setup
- Global Options and Flags
- Command Modes
- Output Formats
- Authentication

### Command Reference by Category

#### 1. [Load Balancing Commands](./02_LOADBALANCER_COMMANDS.md)
Complete reference for load balancer configuration and management
- `create lb` - Create load balancer rules
- `get lb` - Display load balancer information
- `delete lb` - Remove load balancer rules
- Selection algorithms, modes, and advanced features

#### 2. [Security Commands](./03_SECURITY_COMMANDS.md)
Firewall, IP filtering, and DDoS protection commands
- `create firewall` - Configure firewall rules
- `create ipfilter` - IP whitelist/blacklist management
- `create synflood` - SYN flood protection
- `create securityrate` - Unified security rate limiting
- `get/delete` operations for all security features

#### 3. [Network Configuration Commands](./04_NETWORK_COMMANDS.md)
Basic network configuration and routing
- `create route` - Static route configuration
- `create vlan` - VLAN interface management
- `create vxlan` - VXLAN tunnel configuration
- `create ipaddress` - IP address assignment
- `create neighbor` - Neighbor (ARP) configuration
- `create fdb` - Forwarding database management

#### 4. [SSL/TLS Commands](./05_SSL_TLS_COMMANDS.md)
Certificate and SSL/TLS management
- `create sni` - Register SNI certificates
- `get sni` - List SSL certificates
- `delete sni` - Remove certificates

#### 5. [Tracing and Monitoring Commands](./06_TRACING_COMMANDS.md)
Protocol tracing and connection monitoring
- `set trace enable/disable` - HTTP/HTTPS tracing control
- `set trace otlp` - OTLP endpoint configuration
- `get trace status` - Tracing status and statistics
- `create l4trace` - L4 connection tracing
- `set l4trace sampling` - L4 sampling rate control
- `get conntrack` - Connection tracking information
- `get port` - Port/interface statistics

#### 6. [High Availability Commands](./07_HA_COMMANDS.md)
BGP, BFD, and clustering configuration
- `create bfd` - BFD session configuration
- `create bgpneighbor` - BGP neighbor setup
- `create bgp policy` - BGP policy configuration
- `get hastate` - Cluster instance state
- `get bgpneighbor` - BGP neighbor status

#### 7. [Advanced Features Commands](./08_ADVANCED_COMMANDS.md)
GPU-aware load balancing, sessions, and special features
- GPU-aware load balancing configuration
- Session management (5G/mobile networks)
- QoS policy configuration
- Traffic mirroring
- Endpoint monitoring

#### 8. [System Management Commands](./09_SYSTEM_COMMANDS.md)
System configuration and operational commands
- `set param` - Operational parameters
- `get status` - System status information
- `get param` - Display configuration parameters
- `version` - Version information
- Prometheus metrics configuration

#### 9. [Configuration Management Commands](./10_CONFIG_MANAGEMENT.md)
Save, apply, and manage configurations
- `save` - Export configuration
- `apply` - Import configuration
- Configuration file formats
- Backup and restore procedures

#### 10. [Authentication and User Management](./11_AUTH_COMMANDS.md)
User authentication and access control
- `set login` - User login
- User management operations
- Token management
- OAuth integration

---

## Quick Reference Tables

### Command Summary Matrix

| Resource Type | Create | Get | Delete | Set/Update | Reset |
|--------------|--------|-----|--------|------------|-------|
| Load Balancer | ✓ | ✓ | ✓ | - | - |
| Firewall | ✓ | ✓ | ✓ | - | - |
| IP Filter | ✓ | ✓ | ✓ | - | - |
| SYN Flood | ✓ | ✓ | ✓ | - | - |
| Security Rate | ✓ | ✓ | ✓ | - | ✓ |
| SNI Certificate | ✓ | ✓ | ✓ | - | - |
| HTTP/HTTPS Trace | - | ✓ | - | ✓ | - |
| L4 Trace | ✓ | ✓ | ✓ | ✓ | ✓ |
| Route | ✓ | ✓ | ✓ | - | - |
| VLAN | ✓ | ✓ | ✓ | - | - |
| VXLAN | ✓ | ✓ | ✓ | - | - |
| IP Address | ✓ | ✓ | ✓ | - | - |
| Neighbor | ✓ | ✓ | ✓ | - | - |
| FDB | ✓ | ✓ | ✓ | - | - |
| BFD | ✓ | ✓ | ✓ | ✓ | - |
| BGP Neighbor | ✓ | ✓ | ✓ | - | - |
| Session | ✓ | ✓ | ✓ | - | - |
| Session UlCl | ✓ | ✓ | ✓ | - | - |
| Policy (QoS) | ✓ | ✓ | ✓ | - | - |
| Mirror | ✓ | ✓ | ✓ | - | - |
| Endpoint | ✓ | ✓ | ✓ | - | - |

### Common Command Patterns

```bash
# Basic CRUD operations
loxicmd create <resource> [parameters]
loxicmd get <resource>
loxicmd delete <resource> [identifier]

# Configuration management
loxicmd save --all
loxicmd apply --file <config-file>

# Monitoring and status
loxicmd get status
loxicmd get conntrack
loxicmd get trace status
```

### Global Flags (Available for All Commands)

```bash
-s, --apiserver <IP>      API server IP address (default: 127.0.0.1)
-p, --port <PORT>         API server port (default: 11111)
-t, --timeout <SECONDS>   Request timeout (default: 10)
    --protocol <PROTO>    API protocol http/https (default: http)
-o, --output <FORMAT>     Output format: wide, json (default: table)
    --token <TOKEN>       Authentication token
```

---

## Documentation Conventions

### Command Syntax Notation

- **UPPERCASE** - Required literal keywords
- **lowercase** - User-supplied values
- `<value>` - Required parameter
- `[option]` - Optional parameter
- `{choice1|choice2}` - Choose one option
- `...` - Repeatable parameter

### Examples

```bash
# Syntax notation example
create lb <IP> --tcp=<port>:<targetPort> --endpoints=<ip>:<weight>,[...]

# Actual command
create lb 192.168.0.200 --tcp=80:8080 --endpoints=10.0.0.1:1,10.0.0.2:1
```

---

## Related Documentation

- [API Reference Documentation](../api/swagger.yml)
- [LoxiLB Architecture Guide](../README.md)
- [Troubleshooting Guide](./12_TROUBLESHOOTING.md)
- [Configuration Examples](./13_CONFIG_EXAMPLES.md)

---

## Support and Resources

- **GitHub Repository**: https://github.com/netlox-dev/loxilb-enterprise
- **Issue Tracker**: https://github.com/netlox-dev/loxilb-enterprise/issues
- **Documentation**: https://loxilb.io/docs

---

**Copyright © 2022-2025 NetLOX Inc**  
Licensed under the Apache License, Version 2.0
