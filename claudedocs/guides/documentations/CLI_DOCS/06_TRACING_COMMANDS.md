# Tracing and Monitoring Commands Reference

**Category:** Observability and Monitoring  
**Command Prefixes:** `trace`, `l4trace`, `conntrack`, `port`

---

## Command Summary

| Command | Description |
|---------|-------------|
| **HTTP/HTTPS Tracing** | |
| [`set trace enable`](#set-trace-enable) | Enable HTTP/HTTPS protocol tracing |
| [`set trace disable`](#set-trace-disable) | Disable HTTP/HTTPS tracing |
| [`get trace status`](#get-trace-status) | Display tracing status and statistics |
| [`set trace otlp`](#set-trace-otlp) | Configure OTLP endpoint |
| [`get trace otlp`](#get-trace-otlp) | Display OTLP configuration |
| [`get trace catalogs`](#get-trace-catalogs) | List available trace catalogs |
| [`get trace parsers`](#get-trace-parsers) | List available parsers |
| [`get trace catalog parser`](#get-trace-catalog-parser) | Get parser assignment |
| [`set trace catalog parser`](#set-trace-catalog-parser) | Assign parser to catalog |
| [`delete trace catalog parser`](#delete-trace-catalog-parser) | Remove parser assignment |
| **L4 Connection Tracing** | |
| [`create l4trace`](#create-l4trace) | Enable L4 connection tracing |
| [`get l4trace`](#get-l4trace) | Display L4 tracing status |
| [`delete l4trace`](#delete-l4trace) | Disable L4 tracing |
| [`set l4trace sampling`](#set-l4trace-sampling) | Update sampling rate |
| [`reset l4trace stats`](#reset-l4trace-stats) | Reset L4 statistics |
| **Connection Tracking** | |
| [`get conntrack`](#get-conntrack) | Display connection tracking table |
| **Port Statistics** | |
| [`get port`](#get-port) | Display interface statistics |

---

## HTTP/HTTPS Protocol Tracing

### Overview

LoxiLB provides distributed tracing for HTTP/HTTPS traffic with:
- **OpenTelemetry Integration** - Export to Jaeger, Zipkin, or any OTLP-compatible backend
- **Ring Buffer Architecture** - High-performance event capture
- **Protocol Parsers** - Extensible parser framework for different protocols
- **Catalog Profiles** - Pre-configured templates for common scenarios
- **TLS Security** - Secure trace export with mutual TLS

---

### set trace enable

Enable HTTP/HTTPS protocol tracing for all traffic passing through fullproxy load balancers.

#### Syntax

```bash
loxicmd set trace enable
```

#### Description

Enables distributed tracing with the following behavior:
- Captures HTTP/HTTPS request/response events
- Emits events to ring buffers
- Exports to configured OTLP endpoint (if configured)
- Minimal performance overhead (< 5% latency increase)

#### Examples

```bash
# Enable tracing
loxicmd set trace enable
```

**Output:**
```
HTTP/HTTPS tracing enabled successfully
```

---

### set trace disable

Disable HTTP/HTTPS protocol tracing.

#### Syntax

```bash
loxicmd set trace disable
```

#### Examples

```bash
# Disable tracing
loxicmd set trace disable
```

**Output:**
```
HTTP/HTTPS tracing disabled successfully
```

---

### get trace status

Display current tracing status, ring buffer statistics, and configuration.

#### Syntax

```bash
loxicmd get trace status [-o {wide|json}]
```

#### Output Fields

| Field | Description |
|-------|-------------|
| ENABLED | Tracing status (true/false) |
| EVENTS-CAPTURED | Total events captured |
| EVENTS-EXPORTED | Events sent to OTLP |
| BUFFER-SIZE | Ring buffer capacity |
| BUFFER-USAGE | Current buffer utilization (%) |
| OTLP-ENDPOINT | Configured OTLP endpoint |
| OTLP-STATUS | OTLP connection status |

#### Examples

##### Example 1: Check Status

```bash
$ loxicmd get trace status

ENABLED  EVENTS-CAPTURED  EVENTS-EXPORTED  BUFFER-USAGE  OTLP-STATUS
true     156842          156842           12%           connected
```

##### Example 2: JSON Output

```bash
$ loxicmd get trace status -o json

{
  "enabled": true,
  "statistics": {
    "eventsCaptured": 156842,
    "eventsExported": 156842,
    "eventsDropped": 0,
    "bufferSize": 1048576,
    "bufferUsage": 0.12
  },
  "otlp": {
    "endpoint": "jaeger.example.com:4317",
    "protocol": "grpc",
    "status": "connected",
    "tlsEnabled": true
  }
}
```

---

### set trace otlp

Configure OpenTelemetry Protocol (OTLP) endpoint for trace export.

#### Syntax

```bash
loxicmd set trace otlp \
  --endpoint=<HOST:PORT> \
  [--protocol={grpc|http}] \
  [--use-tls] \
  [--tls-skip-verify] \
  [--tls-cert=<PATH>] \
  [--tls-key=<PATH>] \
  [--tls-ca=<PATH>]
```

#### Parameters

##### `--endpoint=<HOST:PORT>`
**Description:** OTLP receiver endpoint  
**Format:** `hostname:port` or `ip:port`  
**Examples:** `jaeger.example.com:4317`, `127.0.0.1:4317`

##### `--protocol={grpc|http}`
**Description:** OTLP protocol  
**Default:** `grpc`  
**Values:**
- `grpc` - OTLP/gRPC (recommended, port 4317)
- `http` - OTLP/HTTP (port 4318)

##### `--use-tls`
**Description:** Enable TLS for trace export  
**Default:** Disabled

##### `--tls-skip-verify`
**Description:** Skip TLS certificate verification  
**Default:** false  
**Usage:** For self-signed certificates (not recommended for production)

##### `--tls-cert=<PATH>`
**Description:** Client certificate path for mutual TLS  
**Format:** Path to PEM file

##### `--tls-key=<PATH>`
**Description:** Client private key path for mutual TLS  
**Format:** Path to PEM file

##### `--tls-ca=<PATH>`
**Description:** CA certificate path for server verification  
**Format:** Path to PEM file

#### Examples

##### Example 1: Basic OTLP Configuration

```bash
loxicmd set trace otlp --endpoint=jaeger.example.com:4317
```

##### Example 2: OTLP with TLS

```bash
loxicmd set trace otlp \
  --endpoint=jaeger.example.com:4317 \
  --protocol=grpc \
  --use-tls \
  --tls-ca=/etc/ssl/certs/ca.crt
```

##### Example 3: Mutual TLS (mTLS)

```bash
loxicmd set trace otlp \
  --endpoint=jaeger.example.com:4317 \
  --use-tls \
  --tls-cert=/etc/loxilb/tls/client.crt \
  --tls-key=/etc/loxilb/tls/client.key \
  --tls-ca=/etc/loxilb/tls/ca.crt
```

##### Example 4: Development (Skip Verify)

```bash
loxicmd set trace otlp \
  --endpoint=localhost:4317 \
  --use-tls \
  --tls-skip-verify
```

---

### get trace otlp

Display OTLP endpoint configuration.

#### Syntax

```bash
loxicmd get trace otlp [-o {wide|json}]
```

#### Examples

```bash
$ loxicmd get trace otlp

ENDPOINT                PROTOCOL  TLS     STATUS
jaeger.example.com:4317 grpc      enabled connected
```

---

### get trace catalogs

List all available trace catalog profiles loaded from YAML files.

#### Syntax

```bash
loxicmd get trace catalogs [-o {wide|json}]
```

#### Description

Catalogs define pre-configured tracing behavior for different service types.

#### Examples

```bash
$ loxicmd get trace catalogs

CATALOG-ID          DESCRIPTION                      PARSER      SAMPLING
default             Default HTTP tracing             http-std    100%
chat-interactive    Real-time chat applications      http-chat   100%
code-generation     Code completion services         http-api    50%
rag-longcontext     Retrieval augmented generation   http-rag    100%
batch-inference     Batch processing                 http-batch  10%
```

---

### get trace parsers

List all available protocol parsers.

#### Syntax

```bash
loxicmd get trace parsers [-o {wide|json}]
```

#### Examples

```bash
$ loxicmd get trace parsers

PARSER-NAME  PROTOCOL  DESCRIPTION
http-std     HTTP/1.1  Standard HTTP parser
http2-std    HTTP/2    HTTP/2 parser
grpc-std     gRPC      gRPC parser
http-chat    HTTP      Chat-optimized parser
http-api     HTTP      API-focused parser
```

---

### get trace catalog parser

Get the parser assigned to a specific catalog.

#### Syntax

```bash
loxicmd get trace catalog <CATALOG-ID> parser [-o {wide|json}]
```

#### Examples

```bash
$ loxicmd get trace catalog chat-interactive parser

CATALOG-ID         PARSER-NAME  ASSIGNED-DATE
chat-interactive   http-chat    2025-12-30
```

---

### set trace catalog parser

Assign or update the parser for a catalog.

#### Syntax

```bash
loxicmd set trace catalog <CATALOG-ID> parser <PARSER-NAME>
```

#### Examples

```bash
# Assign parser to catalog
loxicmd set trace catalog chat-interactive parser http-chat

# Change parser
loxicmd set trace catalog default parser http2-std
```

---

### delete trace catalog parser

Remove parser assignment from a catalog (reverts to default).

#### Syntax

```bash
loxicmd delete trace catalog <CATALOG-ID> parser
```

#### Examples

```bash
loxicmd delete trace catalog chat-interactive parser
```

---

## L4 Connection Tracing

### Overview

L4 tracing captures TCP/SCTP/UDP connection lifecycle events:
- Connection establishment
- Data transfer statistics
- Connection termination
- Latency metrics
- Sampling-based capture for production environments

---

### create l4trace

Enable L4 connection tracing with configurable sampling rate.

#### Syntax

```bash
loxicmd create l4trace [--sampling=<RATE>]
```

#### Parameters

##### `--sampling=<RATE>`
**Description:** Sampling rate percentage  
**Default:** 100  
**Range:** 0-100  
**Usage:**
- `100` - Trace all connections (development/testing)
- `10` - Trace 10% of connections (production)
- `1` - Trace 1% of connections (high-volume production)

#### Examples

##### Example 1: Enable with Full Sampling

```bash
loxicmd create l4trace --sampling=100
```

**Output:**
```
L4 tracing enabled successfully
```

##### Example 2: Production Sampling

```bash
loxicmd create l4trace --sampling=10
```

**Description:** Trace 10% of connections for production monitoring.

---

### get l4trace

Display L4 tracing status and statistics.

#### Syntax

```bash
loxicmd get l4trace [-o {wide|json}]
```

#### Output Fields

| Field | Description |
|-------|-------------|
| ENABLED | L4 tracing status |
| SAMPLING-RATE | Current sampling percentage |
| CONNECTIONS-TRACED | Total connections traced |
| ACTIVE-TRACES | Currently active traces |
| EVENTS-CAPTURED | Total L4 events |
| EVENTS-EXPORTED | Events sent to OTLP |

#### Examples

```bash
$ loxicmd get l4trace

ENABLED  SAMPLING  CONNECTIONS  ACTIVE  EVENTS-CAPTURED
true     10%       45672       128     2284320
```

---

### delete l4trace

Disable L4 connection tracing.

#### Syntax

```bash
loxicmd delete l4trace
```

#### Examples

```bash
loxicmd delete l4trace
```

---

### set l4trace sampling

Update L4 tracing sampling rate without disabling tracing.

#### Syntax

```bash
loxicmd set l4trace sampling <RATE>
```

#### Examples

```bash
# Reduce sampling for high load
loxicmd set l4trace sampling 5

# Increase sampling for debugging
loxicmd set l4trace sampling 50
```

---

### reset l4trace stats

Reset L4 tracing statistics counters.

#### Syntax

```bash
loxicmd reset l4trace stats
```

#### Examples

```bash
loxicmd reset l4trace stats
```

**Description:** Clears counters while keeping L4 tracing active.

---

## Connection Tracking

### get conntrack

Display active connection tracking entries.

#### Syntax

```bash
loxicmd get conntrack [-o {wide|json}]
```

#### Description

Shows currently active connections tracked by LoxiLB, including:
- Load-balanced connections
- Firewall-tracked connections
- NAT sessions

#### Output Fields

| Field | Description |
|-------|-------------|
| PROTO | Protocol (TCP/UDP/SCTP/ICMP) |
| SRC-IP | Source IP:port |
| DST-IP | Destination IP:port |
| STATE | Connection state |
| PACKETS | Packet count |
| BYTES | Byte count |
| AGE | Connection age |

#### Examples

##### Example 1: Display All Connections

```bash
$ loxicmd get conntrack

PROTO  SRC-IP              DST-IP              STATE        PACKETS  BYTES      AGE
tcp    192.168.1.100:5234  10.0.0.1:8080      ESTABLISHED  1542     2048576    120s
tcp    192.168.1.101:5235  10.0.0.2:8080      ESTABLISHED  892      1245632    95s
udp    192.168.1.102:6543  10.0.0.3:53        UNREPLIED    12       1024       5s
```

##### Example 2: JSON Output for Monitoring

```bash
$ loxicmd get conntrack -o json | jq '.[] | select(.protocol == "tcp")'
```

##### Example 3: Count Active Connections

```bash
$ loxicmd get conntrack -o json | jq 'length'
```

---

## Port Statistics

### get port

Display network interface statistics and status.

#### Syntax

```bash
loxicmd get port [-o {wide|json}]
```

#### Output Fields

| Field | Description |
|-------|-------------|
| PORT | Interface name |
| STATE | Interface state (up/down) |
| RX-PACKETS | Received packets |
| TX-PACKETS | Transmitted packets |
| RX-BYTES | Received bytes |
| TX-BYTES | Transmitted bytes |
| RX-ERRORS | Receive errors |
| TX-ERRORS | Transmit errors |
| RX-DROPS | Receive drops |
| TX-DROPS | Transmit drops |

#### Examples

##### Example 1: Display All Ports

```bash
$ loxicmd get port

PORT     STATE  RX-PACKETS   TX-PACKETS   RX-BYTES     TX-BYTES
eth0     up     15684920     12456890     20971520000  8388608000
eth1     up     8456234      9234567      10485760000  11534336000
vlan100  up     2345678      2345678      3145728000   3145728000
```

##### Example 2: Wide Output

```bash
$ loxicmd get port -o wide

PORT     STATE  RX-PKT      TX-PKT      RX-BYTES    TX-BYTES    RX-ERR  TX-ERR  RX-DROP  TX-DROP
eth0     up     15684920    12456890    20971520000 8388608000  0       0       12       0
eth1     up     8456234     9234567     10485760000 11534336000 0       0       5        0
```

##### Example 3: Monitor Specific Interface

```bash
# Watch interface statistics
watch -n 1 'loxicmd get port -o json | jq ".[] | select(.portName == \"eth0\")"'
```

---

## Complete Tracing Setup Example

### Jaeger Integration

```bash
# Step 1: Deploy Jaeger (example using Docker)
docker run -d --name jaeger \
  -p 4317:4317 \
  -p 16686:16686 \
  jaegertracing/all-in-one:latest

# Step 2: Configure OTLP endpoint in LoxiLB
loxicmd set trace otlp --endpoint=127.0.0.1:4317 --protocol=grpc

# Step 3: Enable HTTP/HTTPS tracing
loxicmd set trace enable

# Step 4: Enable L4 tracing with sampling
loxicmd create l4trace --sampling=10

# Step 5: Verify configuration
loxicmd get trace status
loxicmd get l4trace

# Step 6: Create traced load balancer
loxicmd create lb 192.168.0.200 \
  --tcp=443:8080 \
  --endpoints=10.0.0.1:1,10.0.0.2:1 \
  --security=https \
  --host=api.example.com \
  --mode=fullproxy \
  --trace-type=default

# Step 7: Generate some traffic
curl https://api.example.com/test

# Step 8: View traces in Jaeger UI
# Open http://localhost:16686 in browser
```

### Production Tracing Configuration

```bash
# Secure OTLP with mutual TLS
loxicmd set trace otlp \
  --endpoint=traces.company.com:4317 \
  --protocol=grpc \
  --use-tls \
  --tls-cert=/etc/loxilb/tls/client.crt \
  --tls-key=/etc/loxilb/tls/client.key \
  --tls-ca=/etc/loxilb/tls/ca.crt

# Enable HTTP tracing (full sampling for HTTP)
loxicmd set trace enable

# Enable L4 tracing (reduced sampling for scale)
loxicmd create l4trace --sampling=5

# Assign optimized parsers
loxicmd set trace catalog chat-interactive parser http-chat
loxicmd set trace catalog code-generation parser http-api
```

---

## Monitoring and Alerting

### Connection Monitoring Script

```bash
#!/bin/bash
# Monitor connection count and alert on threshold

THRESHOLD=10000

while true; do
  CONN_COUNT=$(loxicmd get conntrack -o json | jq 'length')
  
  if [ $CONN_COUNT -gt $THRESHOLD ]; then
    echo "ALERT: Connection count ($CONN_COUNT) exceeds threshold ($THRESHOLD)"
    # Send alert (email, Slack, PagerDuty, etc.)
  fi
  
  sleep 60
done
```

### Trace Export Monitoring

```bash
#!/bin/bash
# Monitor trace export health

STATUS=$(loxicmd get trace status -o json)
EXPORTED=$(echo $STATUS | jq '.statistics.eventsExported')
DROPPED=$(echo $STATUS | jq '.statistics.eventsDropped')

if [ $DROPPED -gt 0 ]; then
  echo "WARNING: $DROPPED trace events dropped"
  # Check OTLP endpoint connectivity
  # Consider increasing buffer size or reducing sampling
fi
```

---

## Related Commands

- [`create lb --trace-type`](./02_LOADBALANCER_COMMANDS.md#--trace-typecatalog-id) - Assign trace catalog to load balancer
- [`create lb --mode=fullproxy`](./02_LOADBALANCER_COMMANDS.md#--modeonearmfullnatdsrfullproxyhostonearm) - Required for HTTP tracing
- [`get status`](./09_SYSTEM_COMMANDS.md#get-status) - System resource monitoring

---

## API Mapping

| CLI Command | HTTP Method | API Endpoint |
|-------------|-------------|--------------|
| `set trace enable` | POST | `/config/trace/enable` |
| `set trace disable` | POST | `/config/trace/disable` |
| `get trace status` | GET | `/config/trace/status` |
| `set trace otlp` | POST | `/config/trace/otlp` |
| `get trace otlp` | GET | `/config/trace/otlp` |
| `get trace catalogs` | GET | `/config/trace/catalogs` |
| `get trace parsers` | GET | `/config/trace/parsers` |
| `get trace catalog parser` | GET | `/config/trace/catalog/{catalog_id}/parser` |
| `set trace catalog parser` | PUT | `/config/trace/catalog/{catalog_id}/parser` |
| `delete trace catalog parser` | DELETE | `/config/trace/catalog/{catalog_id}/parser` |
| `create l4trace` | POST | `/config/l4trace/enable` |
| `get l4trace` | GET | `/config/l4trace/status` |
| `delete l4trace` | POST | `/config/l4trace/disable` |
| `set l4trace sampling` | PUT | `/config/l4trace/sampling` |
| `reset l4trace stats` | POST | `/config/l4trace/stats/reset` |
| `get conntrack` | GET | `/config/conntrack/all` |
| `get port` | GET | `/config/port/all` |

---

**[← Back: SSL/TLS Commands](./05_SSL_TLS_COMMANDS.md)** | **[Back to Index](./00_CLI_REFERENCE_INDEX.md)** | **[Next: HA Commands →](./07_HA_COMMANDS.md)**
