# Getting Started with LoxiLB CLI

**Command:** `loxicmd`  
**Version:** 0.9.8.3-beta

---

## Overview

The LoxiLB Command-Line Interface (CLI) is a powerful tool for configuring and managing LoxiLB load balancer instances. Similar to Cisco IOS and other network device CLIs, loxicmd provides a consistent interface for:

- Load balancer configuration and management
- Network interface and routing configuration
- Security policy enforcement
- High availability and clustering
- System monitoring and troubleshooting
- Protocol tracing and observability

---

## Installation

### Prerequisites

- Go 1.19 or later (for building from source)
- Network connectivity to LoxiLB API server
- Valid authentication credentials (for secured deployments)

### Installing from Source

```bash
# Clone the repository
git clone https://github.com/netlox-dev/loxilb-enterprise.git
cd loxilb-enterprise/cmd/loxicmd-enterprise

# Build the CLI
make

# Install to system path (optional)
sudo cp loxicmd /usr/local/bin/
```

### Verifying Installation

```bash
# Check version
loxicmd version

# Expected output:
# Loxicmd version: 0.9.8.3-beta
# Loxicmd build info: [build information]
```

---

## Basic Usage

### Command Structure

LoxiLB CLI follows a hierarchical command structure:

```
loxicmd <verb> <resource> [parameters] [flags]
```

**Components:**
- **verb** - Action to perform (create, get, delete, set, reset, save, apply)
- **resource** - Object type (lb, firewall, route, vlan, etc.)
- **parameters** - Resource-specific arguments
- **flags** - Optional modifiers and global options

### Example Commands

```bash
# Display all load balancers
loxicmd get lb

# Create a load balancer
loxicmd create lb 192.168.0.200 --tcp=80:8080 --endpoints=10.0.0.1:1

# Delete a firewall rule
loxicmd delete firewall --firewallRule="sourceIP:1.2.3.4/32"

# Enable HTTP tracing
loxicmd set trace enable
```

---

## Global Flags

Global flags can be used with any command and control connection and output behavior.

### Connection Flags

#### `--apiserver` or `-s`
**Syntax:** `--apiserver=<IP>`  
**Default:** `127.0.0.1`  
**Description:** Specifies the LoxiLB API server IP address

```bash
# Connect to remote LoxiLB instance
loxicmd get lb --apiserver=192.168.1.100
```

#### `--port` or `-p`
**Syntax:** `--port=<PORT>`  
**Default:** `11111`  
**Description:** Specifies the API server port number

```bash
# Use custom port
loxicmd get lb --apiserver=192.168.1.100 --port=8080
```

#### `--protocol`
**Syntax:** `--protocol={http|https}`  
**Default:** `http`  
**Description:** API communication protocol

```bash
# Use HTTPS
loxicmd get lb --protocol=https --apiserver=secure.example.com
```

#### `--timeout` or `-t`
**Syntax:** `--timeout=<SECONDS>`  
**Default:** `10`  
**Description:** Request timeout in seconds

```bash
# Increase timeout for slow networks
loxicmd get lb --timeout=30
```

#### `--token`
**Syntax:** `--token=<TOKEN>`  
**Description:** Authentication token for secured API servers

```bash
# Authenticate with token
loxicmd get lb --token=eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9...
```

### Output Flags

#### `--output` or `-o`
**Syntax:** `--output={wide|json}`  
**Default:** Table format  
**Description:** Controls output formatting

**Options:**
- **(default)** - Formatted table output (human-readable)
- **wide** - Extended table with additional columns
- **json** - JSON format (machine-readable)

```bash
# Table output (default)
loxicmd get lb

# Wide table with all fields
loxicmd get lb -o wide

# JSON output for scripting
loxicmd get lb -o json
```

---

## Command Modes

Unlike Cisco IOS with multiple configuration modes, loxicmd operates in a single command mode. All configuration commands take immediate effect on the LoxiLB instance.

### Operational Mode (Default)

All commands execute in operational mode:

```bash
# Show commands (like Cisco 'show')
loxicmd get lb
loxicmd get status
loxicmd get conntrack

# Configuration commands (like Cisco 'configure terminal')
loxicmd create lb 192.168.0.200 --tcp=80:8080 --endpoints=10.0.0.1:1
loxicmd create route 192.168.212.0/24 172.17.0.254

# Deletion commands (like Cisco 'no')
loxicmd delete lb 192.168.0.200 80 tcp

# Runtime configuration (like Cisco 'set')
loxicmd set trace enable
loxicmd set param --logLevel=debug
```

---

## Output Formats

### Table Format (Default)

Human-readable tabular output with aligned columns:

```bash
$ loxicmd get lb

EXT-IP          PORT  PROTO  SELECT  ENDPOINTS                          
192.168.0.200   80    tcp    rr      10.0.0.1:8080:1, 10.0.0.2:8080:1
192.168.0.201   443   tcp    hash    10.0.0.3:8443:1, 10.0.0.4:8443:1
```

### Wide Format

Extended table with additional details:

```bash
$ loxicmd get lb -o wide

EXT-IP          PORT  PROTO  SELECT  MODE     BGP  MONITOR  ENDPOINTS                          
192.168.0.200   80    tcp    rr      default  no   yes      10.0.0.1:8080:1, 10.0.0.2:8080:1
192.168.0.201   443   tcp    hash    fullnat  yes  yes      10.0.0.3:8443:1, 10.0.0.4:8443:1
```

### JSON Format

Machine-readable JSON for automation:

```bash
$ loxicmd get lb -o json

{
  "lbAttr": [
    {
      "serviceArguments": {
        "externalIP": "192.168.0.200",
        "port": 80,
        "protocol": "tcp",
        "sel": 0
      },
      "endpoints": [
        {
          "endpointIP": "10.0.0.1",
          "targetPort": 8080,
          "weight": 1
        }
      ]
    }
  ]
}
```

---

## Command Completion

LoxiLB CLI supports shell completion for Bash, Zsh, Fish, and PowerShell.

### Bash

```bash
# Generate completion script
loxicmd completion bash > /etc/bash_completion.d/loxicmd

# Or load directly
source <(loxicmd completion bash)
```

### Zsh

```bash
# Generate completion script
loxicmd completion zsh > "${fpath[1]}/_loxicmd"

# Or add to ~/.zshrc
echo "source <(loxicmd completion zsh)" >> ~/.zshrc
```

### Fish

```bash
# Generate completion script
loxicmd completion fish > ~/.config/fish/completions/loxicmd.fish
```

### PowerShell

```powershell
# Add to PowerShell profile
loxicmd completion powershell | Out-String | Invoke-Expression
```

---

## Authentication

### Token-Based Authentication

For secured LoxiLB deployments, use token-based authentication:

```bash
# Login to obtain token
loxicmd set login --username=admin --password=secret

# Use token in subsequent commands
loxicmd get lb --token=<YOUR_TOKEN>

# Store token in environment variable
export LOXILB_TOKEN=<YOUR_TOKEN>
loxicmd get lb --token=$LOXILB_TOKEN
```

### Configuration File (Future)

Store connection details in a configuration file:

```yaml
# ~/.loxicmd/config.yaml
apiserver: 192.168.1.100
port: 11111
protocol: https
token: eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9...
```

---

## Common Usage Patterns

### Remote Management

```bash
# Set up alias for remote LoxiLB
alias loxilb-prod='loxicmd --apiserver=prod.example.com --port=11111 --protocol=https'

# Use alias
loxilb-prod get lb
loxilb-prod get status
```

### JSON Processing with jq

```bash
# Extract specific fields
loxicmd get lb -o json | jq '.lbAttr[].serviceArguments.externalIP'

# Filter by protocol
loxicmd get lb -o json | jq '.lbAttr[] | select(.serviceArguments.protocol == "tcp")'

# Count endpoints
loxicmd get lb -o json | jq '.lbAttr[].endpoints | length'
```

### Scripting

```bash
#!/bin/bash
# Backup all LoxiLB configurations

BACKUP_DIR=/var/backups/loxilb
TIMESTAMP=$(date +%Y%m%d_%H%M%S)

# Save all configurations
loxicmd save --all --config-path="${BACKUP_DIR}/loxilb_${TIMESTAMP}.yaml"

# Save individual components
loxicmd save --lb --config-path="${BACKUP_DIR}/lb_${TIMESTAMP}.yaml"
loxicmd save --firewall --config-path="${BACKUP_DIR}/fw_${TIMESTAMP}.yaml"
```

---

## Getting Help

### Command Help

Use `--help` or `-h` with any command:

```bash
# General help
loxicmd --help

# Verb-specific help
loxicmd create --help
loxicmd get --help

# Resource-specific help
loxicmd create lb --help
loxicmd get firewall --help
```

### Version Information

```bash
# Display version
loxicmd version

# Output:
# Loxicmd version: 0.9.8.3-beta
# Loxicmd build info: go1.19.5 linux/amd64
```

---

## Quick Start Tutorial

### Example 1: Basic Load Balancer

Create a simple HTTP load balancer with two backends:

```bash
# Step 1: Create load balancer
loxicmd create lb 192.168.0.200 \
  --tcp=80:8080 \
  --endpoints=10.0.0.1:1,10.0.0.2:1

# Step 2: Verify creation
loxicmd get lb

# Step 3: Check connection tracking
loxicmd get conntrack
```

### Example 2: HTTPS Load Balancer with SSL

Create an HTTPS load balancer with SSL termination:

```bash
# Step 1: Register SSL certificate
loxicmd create sni api.example.com --cert-path=/opt/certs/

# Step 2: Create HTTPS load balancer
loxicmd create lb 192.168.0.200 \
  --tcp=443:8080 \
  --endpoints=10.0.0.1:1,10.0.0.2:1 \
  --security=https \
  --host=api.example.com \
  --mode=fullproxy

# Step 3: Verify SSL certificate
loxicmd get sni
```

### Example 3: Firewall Rule

Create a firewall rule to block specific IP:

```bash
# Step 1: Create firewall rule
loxicmd create firewall \
  --firewallRule="sourceIP:192.168.1.100/32,preference:100" \
  --drop

# Step 2: Verify rule
loxicmd get firewall

# Step 3: Remove rule later
loxicmd delete firewall \
  --firewallRule="sourceIP:192.168.1.100/32"
```

---

## Next Steps

- [Load Balancing Commands](./02_LOADBALANCER_COMMANDS.md) - Detailed load balancer configuration
- [Security Commands](./03_SECURITY_COMMANDS.md) - Firewall and security policies
- [Network Commands](./04_NETWORK_COMMANDS.md) - Network configuration
- [Configuration Examples](./13_CONFIG_EXAMPLES.md) - Real-world configuration scenarios

---

**[Back to Index](./00_CLI_REFERENCE_INDEX.md)**
