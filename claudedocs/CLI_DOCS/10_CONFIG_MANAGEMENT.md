# Configuration Management Reference

**Category:** Configuration Persistence and Management  
**Command Prefixes:** `save`, `apply`

---

## Command Summary

| Command | Description |
|---------|-------------|
| [`save --help`](#save-configuration) | Display save options |
| [`save`](#save-configuration) | Save current running configuration |
| [`save <interface>`](#save-interface-configuration) | Save interface-specific configuration |
| [`apply --help`](#apply-configuration) | Display apply options |
| [`apply`](#apply-configuration) | Apply saved configuration |
| [`apply <interface>`](#apply-interface-configuration) | Apply interface-specific configuration |

---

## Configuration Management Overview

LoxiLB provides **persistent configuration** management to:
- **Save running config** - Export current configuration to files
- **Restore on reboot** - Automatically apply saved configuration
- **Version control** - Manage configuration history
- **Interface-specific** - Save/apply per network interface
- **YAML format** - Human-readable and editable

### Configuration Storage

By default, LoxiLB stores configurations in:
- **Global config:** `/etc/loxilb/config.yaml`
- **Interface configs:** `/etc/loxilb/interface/<interface>.yaml`
- **Backup location:** `/etc/loxilb/backup/`

---

## Save Configuration

### save

Save the current running configuration to persistent storage.

#### Syntax

```bash
loxicmd save [OPTIONS]
```

#### Options

##### `--help`
Display save command help and options.

```bash
loxicmd save --help
```

##### `--output=<PATH>`
Specify custom output file path.

```bash
loxicmd save --output=/backup/config-$(date +%Y%m%d).yaml
```

**Default:** `/etc/loxilb/config.yaml`

##### `--format={yaml|json}`
Specify output format.

```bash
loxicmd save --format=json --output=/backup/config.json
```

**Default:** yaml

##### `--include=<SECTIONS>`
Save only specific configuration sections.

```bash
loxicmd save --include=loadbalancer,firewall
```

**Sections:**
- `loadbalancer` - Load balancer rules
- `firewall` - Firewall rules
- `ipfilter` - IP filters
- `route` - Static routes
- `vlan` - VLAN configuration
- `vxlan` - VXLAN tunnels
- `bgp` - BGP configuration
- `bfd` - BFD sessions
- `sni` - SNI certificates
- `trace` - Tracing configuration
- `qos` - QoS policies
- `mirror` - Traffic mirrors
- `params` - System parameters

##### `--exclude=<SECTIONS>`
Exclude specific configuration sections.

```bash
loxicmd save --exclude=trace,mirror
```

#### Description

The `save` command exports the current running configuration to a YAML file that can be:
- Restored after reboot
- Version controlled with Git
- Edited manually for bulk changes
- Backed up for disaster recovery
- Shared across LoxiLB instances

#### Examples

##### Example 1: Basic Save

```bash
loxicmd save
```

**Result:** Configuration saved to `/etc/loxilb/config.yaml`

##### Example 2: Timestamped Backup

```bash
loxicmd save --output=/backup/loxilb-config-$(date +%Y%m%d-%H%M%S).yaml
```

**Result:** `/backup/loxilb-config-20241231-143022.yaml`

##### Example 3: Save Only Load Balancers

```bash
loxicmd save --include=loadbalancer --output=/backup/lb-only.yaml
```

##### Example 4: Save Everything Except Traces

```bash
loxicmd save --exclude=trace,mirror
```

##### Example 5: JSON Format

```bash
loxicmd save --format=json --output=/backup/config.json
```

---

### save (interface-specific)

Save configuration for a specific network interface.

#### Syntax

```bash
loxicmd save <INTERFACE>
```

#### Parameters

##### `<INTERFACE>`
**Description:** Network interface name  
**Examples:** `eth0`, `eth1`, `bond0`, `vlan100`

#### Description

Saves interface-specific configuration including:
- IP addresses
- VLANs
- VXLANs
- Routes via this interface
- Interface parameters

#### Examples

```bash
# Save eth0 configuration
loxicmd save eth0

# Save bond0 configuration
loxicmd save bond0

# Save VLAN configuration
loxicmd save vlan100
```

**Result:** Configuration saved to `/etc/loxilb/interface/<interface>.yaml`

---

## Saved Configuration Format

### Example: config.yaml

```yaml
# LoxiLB Configuration
# Generated: 2024-12-31T14:30:22Z
# Version: 0.9.8.3-beta

system:
  hostname: loxilb-01
  loglevel: info
  parameters:
    - name: conntrack.maxsize
      value: 5000000
    - name: tcp.timeout
      value: 900
    - name: udp.timeout
      value: 180

loadbalancers:
  - serviceIP: 192.168.100.10
    protocol: tcp
    servicePort: 80
    backends:
      - endpoint: 10.0.0.1:8080
        weight: 1
      - endpoint: 10.0.0.2:8080
        weight: 1
    select: roundrobin
    mode: fullnat
    bgp: true
  
  - serviceIP: 192.168.100.20
    protocol: tcp
    servicePort: 443
    backends:
      - endpoint: 10.0.0.1:8443
        weight: 1
      - endpoint: 10.0.0.2:8443
        weight: 1
    select: hash
    mode: fullnat
    bgp: true

firewall:
  - rule: "allow-http"
    sourceIP: 0.0.0.0/0
    destinationIP: 192.168.100.10
    protocol: tcp
    destinationPort: 80
    preference: 100

  - rule: "allow-https"
    sourceIP: 0.0.0.0/0
    destinationIP: 192.168.100.0/24
    protocol: tcp
    destinationPort: 443
    preference: 100

routes:
  - destinationPrefix: 0.0.0.0/0
    gateway: 192.168.1.1
    metric: 100

  - destinationPrefix: 10.0.0.0/8
    gateway: 192.168.1.254
    metric: 50

vlans:
  - vlanID: 100
    memberInterface: eth0
    tagged: false

  - vlanID: 200
    memberInterface: eth0
    tagged: true

bgp:
  global:
    routerID: 1.1.1.1
    localAS: 65000
    listenPort: 179
  
  neighbors:
    - ip: 192.168.1.1
      remoteAS: 65001
    
    - ip: 192.168.1.2
      remoteAS: 65001
  
  policies:
    definedSets:
      - type: prefix
        name: service-networks
        prefixes:
          - 192.168.100.0/24
    
    definitions:
      - name: advertise-services
        statements:
          - name: allow-services
            action: accept
            prefixSet: service-networks
    
    apply:
      - neighbor: 192.168.1.1
        policy: advertise-services
        type: export

bfd:
  - remoteIP: 192.168.1.1
    interval: 100
    multiplier: 3

sni:
  - name: example.com
    certificate: |
      -----BEGIN CERTIFICATE-----
      MIIDXTCCAkWgAwIBAgIJAK...
      -----END CERTIFICATE-----
    privateKey: |
      -----BEGIN PRIVATE KEY-----
      MIIEvQIBADANBgkqhki...
      -----END PRIVATE KEY-----

prometheus:
  enabled: true
  port: 8080
  path: /metrics
```

---

## Apply Configuration

### apply

Load and apply saved configuration to the running system.

#### Syntax

```bash
loxicmd apply [OPTIONS]
```

#### Options

##### `--help`
Display apply command help and options.

```bash
loxicmd apply --help
```

##### `--input=<PATH>`
Specify custom input file path.

```bash
loxicmd apply --input=/backup/config-20241231.yaml
```

**Default:** `/etc/loxilb/config.yaml`

##### `--format={yaml|json}`
Specify input file format.

```bash
loxicmd apply --format=json --input=/backup/config.json
```

**Default:** yaml (auto-detected from file extension)

##### `--dry-run`
Validate configuration without applying changes.

```bash
loxicmd apply --dry-run
```

**Usage:** Check for errors before applying

##### `--force`
Force apply even if validation warnings exist.

```bash
loxicmd apply --force
```

**Warning:** Use cautiously

##### `--sections=<SECTIONS>`
Apply only specific configuration sections.

```bash
loxicmd apply --sections=loadbalancer,firewall
```

##### `--merge`
Merge with existing configuration instead of replacing.

```bash
loxicmd apply --merge --input=/updates/new-lb.yaml
```

**Default:** Replace existing configuration

#### Description

The `apply` command loads a saved configuration file and applies it to the running system. This is typically used:
- After system reboot
- To restore from backup
- To deploy configuration updates
- To synchronize multiple LoxiLB instances

#### Examples

##### Example 1: Apply Default Config

```bash
loxicmd apply
```

**Result:** Loads and applies `/etc/loxilb/config.yaml`

##### Example 2: Apply Backup

```bash
loxicmd apply --input=/backup/config-20241231-143022.yaml
```

##### Example 3: Dry Run

```bash
# Validate before applying
loxicmd apply --dry-run

# If validation passes, apply
loxicmd apply
```

##### Example 4: Apply Specific Sections

```bash
# Only apply load balancer changes
loxicmd apply --sections=loadbalancer

# Apply firewall and routes
loxicmd apply --sections=firewall,route
```

##### Example 5: Merge Configuration

```bash
# Add new load balancers without affecting existing
loxicmd apply --merge --input=/updates/new-services.yaml
```

##### Example 6: Apply JSON Config

```bash
loxicmd apply --format=json --input=/config/deployment.json
```

---

### apply (interface-specific)

Apply saved configuration for a specific network interface.

#### Syntax

```bash
loxicmd apply <INTERFACE>
```

#### Parameters

##### `<INTERFACE>`
**Description:** Network interface name  
**Examples:** `eth0`, `eth1`, `bond0`, `vlan100`

#### Examples

```bash
# Apply eth0 configuration
loxicmd apply eth0

# Apply bond0 configuration
loxicmd apply bond0

# Apply VLAN configuration
loxicmd apply vlan100
```

**Result:** Configuration loaded from `/etc/loxilb/interface/<interface>.yaml`

---

## Configuration Workflows

### Workflow 1: Initial Deployment

```bash
# Step 1: Configure system manually
loxicmd create lb 192.168.100.10 --tcp=80:8080 --endpoints=10.0.0.1:1,10.0.0.2:1
loxicmd create firewall allow-http --sourceIP=0.0.0.0/0 --protocol=tcp --dport=80

# Step 2: Save configuration
loxicmd save

# Step 3: Backup configuration
cp /etc/loxilb/config.yaml /backup/initial-config-$(date +%Y%m%d).yaml

# Step 4: Version control
cd /etc/loxilb
git init
git add config.yaml
git commit -m "Initial LoxiLB configuration"
```

### Workflow 2: Configuration Update

```bash
# Step 1: Backup current config
loxicmd save --output=/backup/pre-update-$(date +%Y%m%d-%H%M%S).yaml

# Step 2: Make changes
loxicmd create lb 192.168.100.20 --tcp=443:8443 --endpoints=10.0.0.3:1

# Step 3: Save new config
loxicmd save

# Step 4: Test (if issues, restore backup)
# curl http://192.168.100.20:443

# Step 5: Commit to version control
cd /etc/loxilb
git add config.yaml
git commit -m "Added HTTPS load balancer"
```

### Workflow 3: Disaster Recovery

```bash
# Scenario: System crashed, need to restore

# Step 1: Install fresh LoxiLB
# (installation steps)

# Step 2: Restore from backup
loxicmd apply --input=/backup/config-20241231-143022.yaml

# Step 3: Verify configuration
loxicmd get lb
loxicmd get firewall
loxicmd get route

# Step 4: Test connectivity
# (run tests)

# Step 5: Resume production
```

### Workflow 4: Multi-Instance Synchronization

```bash
# Synchronize configuration across cluster

# On master instance
loxicmd save --output=/shared/cluster-config.yaml

# On standby instances
loxicmd apply --input=/shared/cluster-config.yaml

# Automate with script
#!/bin/bash
# sync_config.sh
MASTER="loxilb-master.example.com"
CONFIG="/shared/cluster-config.yaml"

# Pull from master
scp $MASTER:/etc/loxilb/config.yaml $CONFIG

# Apply locally
loxicmd apply --input=$CONFIG

# Run every 5 minutes
# */5 * * * * /usr/local/bin/sync_config.sh
```

### Workflow 5: Staged Rollout

```bash
# Step 1: Test in dev environment
loxicmd apply --input=/configs/dev-config.yaml
# (run tests)

# Step 2: Deploy to staging
scp /configs/dev-config.yaml staging:/etc/loxilb/config.yaml
ssh staging 'loxicmd apply'
# (run tests)

# Step 3: Deploy to production
loxicmd apply --dry-run --input=/configs/dev-config.yaml
loxicmd apply --input=/configs/dev-config.yaml
```

---

## Advanced Configuration Management

### Configuration Validation Script

```bash
#!/bin/bash
# validate_config.sh - Validate LoxiLB configuration

CONFIG_FILE="${1:-/etc/loxilb/config.yaml}"

echo "Validating configuration: $CONFIG_FILE"

# Check file exists
if [ ! -f "$CONFIG_FILE" ]; then
  echo "ERROR: Configuration file not found"
  exit 1
fi

# Validate YAML syntax
if ! python3 -c "import yaml; yaml.safe_load(open('$CONFIG_FILE'))" 2>/dev/null; then
  echo "ERROR: Invalid YAML syntax"
  exit 1
fi

# Dry run
if ! loxicmd apply --dry-run --input="$CONFIG_FILE"; then
  echo "ERROR: Configuration validation failed"
  exit 1
fi

echo "Configuration is valid"
exit 0
```

### Automated Backup Script

```bash
#!/bin/bash
# backup_config.sh - Automated configuration backup

BACKUP_DIR="/backup/loxilb"
RETENTION_DAYS=30
TIMESTAMP=$(date +%Y%m%d-%H%M%S)

# Create backup directory
mkdir -p $BACKUP_DIR

# Save current configuration
loxicmd save --output=$BACKUP_DIR/config-$TIMESTAMP.yaml

# Compress
gzip $BACKUP_DIR/config-$TIMESTAMP.yaml

# Remove old backups
find $BACKUP_DIR -name "config-*.yaml.gz" -mtime +$RETENTION_DAYS -delete

echo "Backup saved: $BACKUP_DIR/config-$TIMESTAMP.yaml.gz"

# Run daily at 2 AM
# 0 2 * * * /usr/local/bin/backup_config.sh
```

### Configuration Diff Script

```bash
#!/bin/bash
# config_diff.sh - Compare configurations

CONFIG1="${1:-/etc/loxilb/config.yaml}"
CONFIG2="${2:-/backup/config-latest.yaml}"

echo "Comparing configurations:"
echo "  Current: $CONFIG1"
echo "  Backup:  $CONFIG2"
echo

# Show differences
diff -u $CONFIG1 $CONFIG2 | colordiff

# Summary
if diff -q $CONFIG1 $CONFIG2 > /dev/null; then
  echo -e "\n✓ Configurations are identical"
else
  echo -e "\n⚠ Configurations differ"
fi
```

### Configuration Rollback Script

```bash
#!/bin/bash
# rollback_config.sh - Rollback to previous configuration

BACKUP_DIR="/backup/loxilb"

# Find most recent backup
LATEST_BACKUP=$(ls -t $BACKUP_DIR/config-*.yaml.gz | head -1)

if [ -z "$LATEST_BACKUP" ]; then
  echo "ERROR: No backups found"
  exit 1
fi

echo "Rolling back to: $LATEST_BACKUP"

# Decompress if needed
if [[ $LATEST_BACKUP == *.gz ]]; then
  TEMP_FILE="/tmp/rollback-config.yaml"
  gunzip -c $LATEST_BACKUP > $TEMP_FILE
else
  TEMP_FILE=$LATEST_BACKUP
fi

# Validate before applying
if ! loxicmd apply --dry-run --input=$TEMP_FILE; then
  echo "ERROR: Backup validation failed"
  exit 1
fi

# Apply
loxicmd apply --input=$TEMP_FILE

echo "Rollback complete"
```

---

## Systemd Integration

### Automatic Configuration Apply on Boot

Create systemd service:

```bash
# /etc/systemd/system/loxilb-config.service
[Unit]
Description=LoxiLB Configuration Apply
After=loxilb.service
Requires=loxilb.service

[Service]
Type=oneshot
ExecStart=/usr/local/bin/loxicmd apply
RemainAfterExit=yes

[Install]
WantedBy=multi-user.target
```

Enable service:

```bash
sudo systemctl daemon-reload
sudo systemctl enable loxilb-config.service
```

### Automatic Configuration Save on Shutdown

```bash
# /etc/systemd/system/loxilb-save.service
[Unit]
Description=LoxiLB Configuration Save
Before=shutdown.target reboot.target halt.target
DefaultDependencies=no

[Service]
Type=oneshot
ExecStart=/usr/local/bin/loxicmd save
RemainAfterExit=yes

[Install]
WantedBy=halt.target reboot.target shutdown.target
```

Enable service:

```bash
sudo systemctl daemon-reload
sudo systemctl enable loxilb-save.service
```

---

## Troubleshooting

### Configuration Not Persisting

```bash
# Check if save succeeded
loxicmd save
echo $?  # Should be 0

# Verify file exists
ls -la /etc/loxilb/config.yaml

# Check permissions
ls -la /etc/loxilb/

# Ensure directory is writable
sudo chmod 755 /etc/loxilb
sudo chown loxilb:loxilb /etc/loxilb
```

### Apply Fails with Errors

```bash
# Validate configuration
loxicmd apply --dry-run

# Check YAML syntax
python3 -c "import yaml; yaml.safe_load(open('/etc/loxilb/config.yaml'))"

# Examine errors
loxicmd apply 2>&1 | tee /tmp/apply-errors.log

# Apply in sections to isolate issue
loxicmd apply --sections=loadbalancer
loxicmd apply --sections=firewall
loxicmd apply --sections=route
```

### Configuration Conflicts

```bash
# Check current state
loxicmd get lb
loxicmd get firewall

# Clear existing configuration
# (delete conflicting resources manually)

# Apply with force
loxicmd apply --force
```

### Backup Not Found

```bash
# List available backups
ls -lth /backup/loxilb/

# Check backup script
systemctl status loxilb-backup.timer
journalctl -u loxilb-backup.service

# Manual backup
loxicmd save --output=/backup/loxilb/manual-backup-$(date +%Y%m%d).yaml
```

---

## Best Practices

### 1. Regular Backups

```bash
# Daily automated backups
0 2 * * * /usr/local/bin/backup_config.sh

# Before major changes
loxicmd save --output=/backup/pre-change-$(date +%Y%m%d-%H%M%S).yaml
```

### 2. Version Control

```bash
# Track all configuration changes
cd /etc/loxilb
git init
git add config.yaml
git commit -m "Initial configuration"

# After each change
loxicmd save
cd /etc/loxilb
git add config.yaml
git commit -m "Added HTTPS load balancer"
git push origin main
```

### 3. Always Dry Run

```bash
# Always validate before applying
loxicmd apply --dry-run
if [ $? -eq 0 ]; then
  loxicmd apply
fi
```

### 4. Document Changes

```yaml
# Add comments to config.yaml
# Change log:
# - 2024-12-31: Added HTTPS load balancer (John Doe)
# - 2024-12-30: Updated firewall rules (Jane Smith)
```

### 5. Test in Non-Production First

```bash
# Never test directly in production
# Always test in dev/staging first
```

---

## Related Commands

- [`get lb`](./02_LOADBALANCER_COMMANDS.md#get-lb) - Verify load balancer config
- [`get firewall`](./03_SECURITY_COMMANDS.md#get-firewall) - Verify firewall config
- [`get status`](./09_SYSTEM_COMMANDS.md#get-status) - System status

---

## API Mapping

| CLI Command | HTTP Method | API Endpoint |
|-------------|-------------|--------------|
| `save` | GET | `/config/all` (export) |
| `apply` | POST | `/config/all` (import) |

**Note:** Configuration save/apply operations are primarily CLI-focused. The REST API provides individual resource endpoints for programmatic access.

---

**[← Back: System Commands](./09_SYSTEM_COMMANDS.md)** | **[Back to Index](./00_CLI_REFERENCE_INDEX.md)** | **[Next: Auth Commands →](./11_AUTH_COMMANDS.md)**
