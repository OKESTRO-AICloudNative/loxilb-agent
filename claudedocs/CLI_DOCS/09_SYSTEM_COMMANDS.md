# System Management Commands Reference

**Category:** System Configuration and Monitoring  
**Command Prefixes:** `param`, `status`, `prometheus`, `netlink`

---

## Command Summary

| Command | Description |
|---------|-------------|
| **System Parameters** | |
| [`set param`](#set-param) | Set system parameter |
| [`get param`](#get-param) | Display system parameters |
| **System Status** | |
| [`get status`](#get-status) | Display system status and version |
| **Prometheus Integration** | |
| [`create prometheus`](#create-prometheus) | Configure Prometheus metrics |
| [`get prometheus`](#get-prometheus) | Display Prometheus configuration |
| [`delete prometheus`](#delete-prometheus) | Remove Prometheus configuration |
| **Network Link Information** | |
| [`get netlink`](#get-netlink) | Display netlink information |

---

## System Parameters

### Overview

System parameters control global LoxiLB behavior and performance characteristics. These are runtime-configurable settings that affect:
- **Logging** - Debug levels and output
- **Performance** - Buffer sizes, timeouts
- **Features** - Enable/disable specific capabilities
- **Limits** - Connection tracking, session tables

---

### set param

Configure a system parameter.

#### Syntax

```bash
loxicmd set param <PARAMETER> <VALUE>
```

#### Common Parameters

##### Log Level

```bash
loxicmd set param loglevel {debug|info|warning|error}
```

**Description:** Control logging verbosity  
**Default:** info  
**Usage:**
- `debug` - Detailed debugging (high volume)
- `info` - Normal operations
- `warning` - Warnings only
- `error` - Errors only

##### Connection Tracking Timeout

```bash
loxicmd set param conntrack.timeout <SECONDS>
```

**Description:** Connection tracking entry timeout  
**Default:** 3600 (1 hour)  
**Range:** 60-86400  
**Usage:** Lower for high-churn environments

##### TCP Timeout

```bash
loxicmd set param tcp.timeout <SECONDS>
```

**Description:** TCP connection timeout  
**Default:** 900 (15 minutes)  
**Range:** 60-7200

##### UDP Timeout

```bash
loxicmd set param udp.timeout <SECONDS>
```

**Description:** UDP session timeout  
**Default:** 180 (3 minutes)  
**Range:** 30-3600

##### ICMP Timeout

```bash
loxicmd set param icmp.timeout <SECONDS>
```

**Description:** ICMP session timeout  
**Default:** 30  
**Range:** 10-300

##### Conntrack Table Size

```bash
loxicmd set param conntrack.maxsize <COUNT>
```

**Description:** Maximum connection tracking entries  
**Default:** 1000000  
**Range:** 100000-10000000  
**Usage:** Increase for high-connection environments

##### Health Check Interval

```bash
loxicmd set param healthcheck.interval <SECONDS>
```

**Description:** Default health check interval  
**Default:** 30  
**Range:** 5-300

##### Health Check Timeout

```bash
loxicmd set param healthcheck.timeout <SECONDS>
```

**Description:** Health check timeout  
**Default:** 5  
**Range:** 1-60

##### BGP Keep-Alive

```bash
loxicmd set param bgp.keepalive <SECONDS>
```

**Description:** BGP keep-alive timer  
**Default:** 60  
**Range:** 1-65535

##### BGP Hold Time

```bash
loxicmd set param bgp.holdtime <SECONDS>
```

**Description:** BGP hold timer  
**Default:** 180  
**Range:** 3-65535  
**Usage:** Must be at least 3x keep-alive

##### API Rate Limit

```bash
loxicmd set param api.ratelimit <REQUESTS_PER_SEC>
```

**Description:** API request rate limit  
**Default:** 1000  
**Range:** 100-10000

##### Enable IPv6

```bash
loxicmd set param ipv6.enable {true|false}
```

**Description:** Enable IPv6 support  
**Default:** true

##### Enable Prometheus

```bash
loxicmd set param prometheus.enable {true|false}
```

**Description:** Enable Prometheus metrics  
**Default:** true

##### Prometheus Port

```bash
loxicmd set param prometheus.port <PORT>
```

**Description:** Prometheus metrics port  
**Default:** 8080  
**Range:** 1024-65535

#### Examples

##### Example 1: Debug Logging

```bash
# Enable debug logging
loxicmd set param loglevel debug

# Run tests or reproduce issue

# Restore normal logging
loxicmd set param loglevel info
```

##### Example 2: Optimize for Short Connections

```bash
# Reduce timeouts for short-lived connections
loxicmd set param tcp.timeout 300
loxicmd set param udp.timeout 60
loxicmd set param conntrack.timeout 300
```

**Description:** Suitable for API gateway scenarios with many short connections.

##### Example 3: High-Capacity Configuration

```bash
# Increase limits for large deployments
loxicmd set param conntrack.maxsize 5000000
loxicmd set param api.ratelimit 5000
```

##### Example 4: Production BGP Tuning

```bash
# Conservative BGP timers for stability
loxicmd set param bgp.keepalive 60
loxicmd set param bgp.holdtime 180
```

##### Example 5: Aggressive Health Checking

```bash
# Fast failure detection
loxicmd set param healthcheck.interval 10
loxicmd set param healthcheck.timeout 3
```

---

### get param

Display system parameters and current values.

#### Syntax

```bash
loxicmd get param [<PARAMETER>] [-o {wide|json}]
```

#### Description

- Without `<PARAMETER>`: Display all parameters
- With `<PARAMETER>`: Display specific parameter value

#### Output Fields

| Field | Description |
|-------|-------------|
| PARAMETER | Parameter name |
| VALUE | Current value |
| DEFAULT | Default value |
| DESCRIPTION | Parameter description |

#### Examples

##### Display All Parameters

```bash
$ loxicmd get param

PARAMETER                VALUE      DEFAULT    DESCRIPTION
loglevel                 info       info       Logging verbosity level
conntrack.timeout        3600       3600       Connection tracking timeout (sec)
conntrack.maxsize        1000000    1000000    Max connection tracking entries
tcp.timeout              900        900        TCP connection timeout (sec)
udp.timeout              180        180        UDP session timeout (sec)
icmp.timeout             30         30         ICMP session timeout (sec)
healthcheck.interval     30         30         Health check interval (sec)
healthcheck.timeout      5          5          Health check timeout (sec)
bgp.keepalive            60         60         BGP keep-alive timer (sec)
bgp.holdtime             180        180        BGP hold timer (sec)
api.ratelimit            1000       1000       API rate limit (req/sec)
ipv6.enable              true       true       IPv6 support
prometheus.enable        true       true       Prometheus metrics
prometheus.port          8080       8080       Prometheus port
```

##### Display Specific Parameter

```bash
$ loxicmd get param loglevel

PARAMETER  VALUE  DEFAULT  DESCRIPTION
loglevel   info   info     Logging verbosity level
```

##### JSON Output

```bash
$ loxicmd get param -o json
{
  "parameters": [
    {
      "name": "loglevel",
      "value": "info",
      "default": "info",
      "description": "Logging verbosity level"
    },
    {
      "name": "conntrack.timeout",
      "value": 3600,
      "default": 3600,
      "description": "Connection tracking timeout (sec)"
    }
    // ... more parameters
  ]
}
```

---

## System Status

### get status

Display system status information including version, uptime, and resource usage.

#### Syntax

```bash
loxicmd get status [-o {wide|json}]
```

#### Output Fields

| Field | Description |
|-------|-------------|
| VERSION | LoxiLB version |
| BUILD-DATE | Build timestamp |
| GIT-COMMIT | Git commit hash |
| UPTIME | System uptime |
| HOSTNAME | System hostname |
| OS | Operating system |
| ARCH | CPU architecture |
| GO-VERSION | Go runtime version |
| GOROUTINES | Active goroutines |
| CPU-CORES | Available CPU cores |
| MEMORY-USAGE | Current memory usage |
| CONNECTIONS | Active connections |
| LOAD-BALANCERS | Number of load balancers |
| ENDPOINTS | Total endpoints |

#### Examples

##### Basic Status

```bash
$ loxicmd get status

VERSION         BUILD-DATE           UPTIME      HOSTNAME      CONNECTIONS  LBS
0.9.8.3-beta   2024-12-15T10:30:00  3d5h15m     loxilb-01    125847       15
```

##### Wide Format

```bash
$ loxicmd get status -o wide

VERSION         BUILD-DATE           GIT-COMMIT  UPTIME      HOSTNAME   OS      ARCH   GO-VERSION  GOROUTINES  CPU  MEMORY   CONNECTIONS  LBS  ENDPOINTS
0.9.8.3-beta   2024-12-15T10:30:00  a1b2c3d    3d5h15m     loxilb-01  Linux   amd64  go1.21.5    124        8    2.5GB    125847       15   45
```

##### JSON Output

```bash
$ loxicmd get status -o json
{
  "version": "0.9.8.3-beta",
  "buildDate": "2024-12-15T10:30:00Z",
  "gitCommit": "a1b2c3d4e5f6",
  "uptime": "3d5h15m30s",
  "hostname": "loxilb-01",
  "os": "Linux",
  "arch": "amd64",
  "goVersion": "go1.21.5",
  "goroutines": 124,
  "cpuCores": 8,
  "memoryUsage": "2.5GB",
  "connections": 125847,
  "loadBalancers": 15,
  "endpoints": 45
}
```

---

## Prometheus Integration

### Overview

LoxiLB exports metrics in Prometheus format for monitoring and alerting:
- **Connection metrics** - Active connections, rates
- **Load balancer metrics** - Packets, bytes per LB
- **Endpoint metrics** - Health status, response times
- **System metrics** - CPU, memory, goroutines
- **Performance metrics** - Latency, throughput

Metrics are exposed via HTTP endpoint (default: `:8080/metrics`).

---

### create prometheus

Configure Prometheus metrics endpoint.

#### Syntax

```bash
loxicmd create prometheus \
  [--port=<PORT>] \
  [--path=<PATH>] \
  [--enable={true|false}]
```

#### Parameters

##### `--port=<PORT>`
**Description:** Prometheus HTTP port  
**Default:** 8080  
**Range:** 1024-65535

##### `--path=<PATH>`
**Description:** Metrics endpoint path  
**Default:** `/metrics`  
**Format:** Must start with `/`

##### `--enable={true|false}`
**Description:** Enable/disable metrics export  
**Default:** true

#### Examples

##### Example 1: Default Configuration

```bash
loxicmd create prometheus
```

**Result:** Metrics available at `http://<loxilb-ip>:8080/metrics`

##### Example 2: Custom Port

```bash
loxicmd create prometheus --port=9090
```

**Result:** Metrics at `http://<loxilb-ip>:9090/metrics`

##### Example 3: Custom Path

```bash
loxicmd create prometheus --port=8080 --path=/loxilb/metrics
```

**Result:** Metrics at `http://<loxilb-ip>:8080/loxilb/metrics`

---

### get prometheus

Display Prometheus configuration.

#### Syntax

```bash
loxicmd get prometheus [-o {wide|json}]
```

#### Output Fields

| Field | Description |
|-------|-------------|
| PORT | Prometheus port |
| PATH | Metrics endpoint path |
| ENABLED | Status (true/false) |
| METRICS-COUNT | Number of metrics exported |
| LAST-SCRAPE | Last scrape timestamp |

#### Examples

```bash
$ loxicmd get prometheus

PORT  PATH      ENABLED  METRICS-COUNT  LAST-SCRAPE
8080  /metrics  true     145            2s ago
```

---

### delete prometheus

Disable Prometheus metrics export.

#### Syntax

```bash
loxicmd delete prometheus
```

#### Description

Stops the Prometheus metrics HTTP server.

#### Examples

```bash
loxicmd delete prometheus
```

---

### Prometheus Metrics Examples

#### Key Metrics Exported

```prometheus
# Connection metrics
loxilb_connections_total 125847
loxilb_connections_active 15432
loxilb_connections_rate 1250

# Load balancer metrics
loxilb_lb_packets_total{lb="192.168.100.10"} 5234567
loxilb_lb_bytes_total{lb="192.168.100.10"} 2147483648
loxilb_lb_connections{lb="192.168.100.10"} 543

# Endpoint metrics
loxilb_endpoint_health{endpoint="10.0.0.1:8080"} 1
loxilb_endpoint_response_time{endpoint="10.0.0.1:8080"} 0.015

# System metrics
loxilb_cpu_usage_percent 45.2
loxilb_memory_usage_bytes 2684354560
loxilb_goroutines 124
```

#### Prometheus Configuration

```yaml
# prometheus.yml
global:
  scrape_interval: 15s
  evaluation_interval: 15s

scrape_configs:
  - job_name: 'loxilb'
    static_configs:
      - targets: ['192.168.1.10:8080', '192.168.1.11:8080']
        labels:
          environment: 'production'
          region: 'us-east-1'
```

#### Example Prometheus Queries

```promql
# Connection rate
rate(loxilb_connections_total[5m])

# Top 5 load balancers by traffic
topk(5, rate(loxilb_lb_bytes_total[5m]))

# Endpoint health status
avg(loxilb_endpoint_health) by (endpoint)

# Average response time
avg(loxilb_endpoint_response_time) by (endpoint)

# Memory usage percentage
(loxilb_memory_usage_bytes / loxilb_memory_total_bytes) * 100
```

#### Grafana Dashboard Example

```json
{
  "dashboard": {
    "title": "LoxiLB Monitoring",
    "panels": [
      {
        "title": "Connection Rate",
        "targets": [
          {
            "expr": "rate(loxilb_connections_total[5m])"
          }
        ]
      },
      {
        "title": "Load Balancer Traffic",
        "targets": [
          {
            "expr": "rate(loxilb_lb_bytes_total[5m])"
          }
        ]
      },
      {
        "title": "Endpoint Health",
        "targets": [
          {
            "expr": "loxilb_endpoint_health"
          }
        ]
      }
    ]
  }
}
```

---

## Network Link Information

### get netlink

Display netlink information including interface details and kernel statistics.

#### Syntax

```bash
loxicmd get netlink [-o {wide|json}]
```

#### Description

Shows low-level network interface information from the kernel via netlink:
- Interface indices
- Link layer addresses
- MTU values
- Operational state
- Statistics counters

#### Output Fields

| Field | Description |
|-------|-------------|
| INTERFACE | Interface name |
| INDEX | Interface index |
| TYPE | Interface type (ether, vlan, bond, etc.) |
| STATE | Operational state (up/down) |
| MTU | Maximum Transmission Unit |
| MAC | Hardware address |
| TX-PACKETS | Transmitted packets |
| TX-BYTES | Transmitted bytes |
| RX-PACKETS | Received packets |
| RX-BYTES | Received bytes |
| TX-ERRORS | Transmission errors |
| RX-ERRORS | Receive errors |

#### Examples

##### Basic Output

```bash
$ loxicmd get netlink

INTERFACE  INDEX  TYPE   STATE  MTU   MAC                TX-PKT     RX-PKT
lo         1      loop   up     65536 00:00:00:00:00:00  125847    125847
eth0       2      ether  up     1500  52:54:00:12:34:56  9876543   8765432
eth1       3      ether  up     1500  52:54:00:ab:cd:ef  5432109   4321098
vlan100    4      vlan   up     1500  52:54:00:12:34:56  234567    123456
bond0      5      bond   up     1500  52:54:00:99:88:77  7654321   6543210
```

##### Wide Format

```bash
$ loxicmd get netlink -o wide

INTERFACE  INDEX  TYPE   STATE  MTU   MAC                TX-PKT     TX-BYTES    RX-PKT     RX-BYTES    TX-ERR  RX-ERR
eth0       2      ether  up     1500  52:54:00:12:34:56  9876543   8765432109  8765432   7654321098  0       0
eth1       3      ether  up     1500  52:54:00:ab:cd:ef  5432109   4321098765  4321098   3210987654  0       0
vlan100    4      vlan   up     1500  52:54:00:12:34:56  234567    198765432   123456    98765432    0       0
bond0      5      bond   up     1500  52:54:00:99:88:77  7654321   6543210987  6543210   5432109876  0       0
```

##### JSON Output

```bash
$ loxicmd get netlink -o json
{
  "interfaces": [
    {
      "name": "eth0",
      "index": 2,
      "type": "ether",
      "state": "up",
      "mtu": 1500,
      "mac": "52:54:00:12:34:56",
      "statistics": {
        "txPackets": 9876543,
        "txBytes": 8765432109,
        "rxPackets": 8765432,
        "rxBytes": 7654321098,
        "txErrors": 0,
        "rxErrors": 0
      }
    }
    // ... more interfaces
  ]
}
```

---

## Complete System Management Example

```bash
# Step 1: Check system status
loxicmd get status

# Step 2: Configure for production
loxicmd set param loglevel info
loxicmd set param conntrack.maxsize 5000000
loxicmd set param tcp.timeout 900
loxicmd set param udp.timeout 180
loxicmd set param healthcheck.interval 30
loxicmd set param healthcheck.timeout 5
loxicmd set param api.ratelimit 5000

# Step 3: Verify parameters
loxicmd get param

# Step 4: Enable Prometheus on custom port
loxicmd create prometheus --port=9090

# Step 5: Verify Prometheus
loxicmd get prometheus

# Step 6: Test metrics endpoint
curl http://localhost:9090/metrics

# Step 7: Check network interfaces
loxicmd get netlink

# Step 8: Monitor system status
watch -n 5 'loxicmd get status'
```

---

## System Monitoring Script

```bash
#!/bin/bash
# monitor_loxilb.sh - System health monitoring

# Color codes
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m' # No Color

# Check system status
echo "=== LoxiLB System Status ==="
loxicmd get status -o wide

# Check parameters
echo -e "\n=== Critical Parameters ==="
for param in loglevel conntrack.maxsize tcp.timeout; do
  value=$(loxicmd get param $param | grep -v PARAMETER | awk '{print $2}')
  echo "$param: $value"
done

# Check connection count
echo -e "\n=== Connection Statistics ==="
connections=$(loxicmd get status | grep -o '[0-9]* active connections' | awk '{print $1}')
max_connections=$(loxicmd get param conntrack.maxsize | grep -v PARAMETER | awk '{print $2}')
usage=$((connections * 100 / max_connections))

if [ $usage -gt 80 ]; then
  echo -e "${RED}WARNING: Connection usage at ${usage}%${NC}"
elif [ $usage -gt 60 ]; then
  echo -e "${YELLOW}CAUTION: Connection usage at ${usage}%${NC}"
else
  echo -e "${GREEN}OK: Connection usage at ${usage}%${NC}"
fi

# Check interface errors
echo -e "\n=== Interface Errors ==="
loxicmd get netlink -o wide | awk 'NR>1 && ($10>0 || $11>0) {
  printf "INTERFACE: %s, TX-ERR: %s, RX-ERR: %s\n", $1, $10, $11
}'

# Check Prometheus
echo -e "\n=== Prometheus Status ==="
loxicmd get prometheus
```

Make executable:
```bash
chmod +x monitor_loxilb.sh
```

Run periodically:
```bash
# Run every minute
*/1 * * * * /usr/local/bin/monitor_loxilb.sh >> /var/log/loxilb_monitor.log 2>&1
```

---

## Troubleshooting

### High Memory Usage

```bash
# Check current memory
loxicmd get status -o wide | grep MEMORY

# Check connection count
loxicmd get conntrack | wc -l

# Reduce connection timeout if needed
loxicmd set param conntrack.timeout 1800
loxicmd set param tcp.timeout 600
```

### Connection Table Full

```bash
# Check current vs max
loxicmd get param conntrack.maxsize

# Increase limit
loxicmd set param conntrack.maxsize 5000000
```

### Prometheus Not Accessible

```bash
# Check configuration
loxicmd get prometheus

# Verify port is listening
netstat -tlnp | grep <prometheus-port>

# Check firewall
sudo iptables -L -n | grep <prometheus-port>

# Re-create if needed
loxicmd delete prometheus
loxicmd create prometheus --port=8080
```

### Interface Errors

```bash
# Check netlink stats
loxicmd get netlink -o wide

# Look for TX/RX errors
# Common causes:
# - MTU mismatch
# - Bad cables/NICs
# - Oversubscription
# - Buffer exhaustion

# Check system logs
dmesg | tail -50
journalctl -u loxilb -n 50
```

---

## Related Commands

- [`get conntrack`](./06_TRACING_COMMANDS.md#get-conntrack) - Connection tracking table
- [`get port`](./06_TRACING_COMMANDS.md#get-port) - Interface statistics
- [`get status`](#get-status) - System status

---

## API Mapping

| CLI Command | HTTP Method | API Endpoint |
|-------------|-------------|--------------|
| `set param` | POST | `/config/params` |
| `get param` | GET | `/config/params` or `/config/params/{name}` |
| `get status` | GET | `/status` |
| `create prometheus` | POST | `/config/prometheus` |
| `get prometheus` | GET | `/config/prometheus` |
| `delete prometheus` | DELETE | `/config/prometheus` |
| `get netlink` | GET | `/config/netlink/all` |

---

**[← Back: Advanced Commands](./08_ADVANCED_COMMANDS.md)** | **[Back to Index](./00_CLI_REFERENCE_INDEX.md)** | **[Next: Config Management →](./10_CONFIG_MANAGEMENT.md)**
