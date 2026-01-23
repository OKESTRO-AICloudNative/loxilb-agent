# Advanced Features Commands Reference

**Category:** Advanced Load Balancing and Special Features  
**Command Prefixes:** `catalog`, `sessionulcl`, `qospolicy`, `mirror`, `endpoint`

---

## Command Summary

| Command | Description |
|---------|-------------|
| **LLM/GPU Catalog Management** | |
| [`create catalog`](#create-catalog) | Create LLM service catalog |
| [`get catalog`](#get-catalog) | Display LLM catalogs |
| [`delete catalog`](#delete-catalog) | Remove catalog |
| **Session Management (5G/Mobile)** | |
| [`create sessionulcl`](#create-sessionulcl) | Create UL-CL session |
| [`get sessionulcl`](#get-sessionulcl) | Display UL-CL sessions |
| [`delete sessionulcl`](#delete-sessionulcl) | Remove session |
| **QoS Policy** | |
| [`create qospolicy`](#create-qospolicy) | Create QoS policy |
| [`get qospolicy`](#get-qospolicy) | Display QoS policies |
| [`delete qospolicy`](#delete-qospolicy) | Remove QoS policy |
| **Traffic Mirroring** | |
| [`create mirror`](#create-mirror) | Create mirror endpoint |
| [`get mirror`](#get-mirror) | Display mirrors |
| [`delete mirror`](#delete-mirror) | Remove mirror |
| [`set mirror attach`](#set-mirror-attach) | Attach mirror to interface |
| [`set mirror detach`](#set-mirror-detach) | Detach mirror |
| **Endpoint Monitoring** | |
| [`create endpoint`](#create-endpoint) | Create monitored endpoint |
| [`get endpoint`](#get-endpoint) | Display endpoints |
| [`delete endpoint`](#delete-endpoint) | Remove endpoint |

---

## LLM/GPU Catalog Management

### Overview

LoxiLB provides **GPU-aware load balancing** for AI/ML workloads, particularly Large Language Models (LLMs). Catalogs define:
- **GPU Resource Requirements** - Memory, compute capabilities
- **Inference Endpoints** - Model-specific backends
- **Intelligent Scheduling** - Route based on GPU availability
- **Cost Optimization** - Balance load across GPU resources

This enables LoxiLB to act as an intelligent gateway for LLM inference services, directing requests to backends with appropriate GPU resources.

---

### create catalog

Create an LLM service catalog entry.

#### Syntax

```bash
loxicmd create catalog \
  --catalogName=<NAME> \
  --modelName=<MODEL> \
  --endpoint=<IP>:<PORT> \
  [--gpuMemoryMB=<MB>] \
  [--gpuCount=<COUNT>] \
  [--maxTokens=<TOKENS>] \
  [--contextWindow=<SIZE>] \
  [--batch-size=<SIZE>]
```

#### Parameters

##### `--catalogName=<NAME>`
**Description:** Catalog entry identifier  
**Format:** Alphanumeric string  
**Examples:** `llama-70b-prod`, `gpt-j-6b-dev`

##### `--modelName=<MODEL>`
**Description:** LLM model name and version  
**Format:** String  
**Examples:** 
- `llama-2-70b-chat`
- `mistral-7b-instruct`
- `gpt-j-6b`
- `falcon-40b`

##### `--endpoint=<IP>:<PORT>`
**Description:** Backend endpoint running the model  
**Format:** IP:PORT  
**Example:** `10.0.0.1:8000`

##### `--gpuMemoryMB=<MB>`
**Description:** GPU memory required (MB)  
**Range:** 1024-81920  
**Examples:**
- 7B models: 6000-8000 MB
- 13B models: 12000-16000 MB
- 70B models: 40000-80000 MB

##### `--gpuCount=<COUNT>`
**Description:** Number of GPUs required  
**Range:** 1-8  
**Default:** 1

##### `--maxTokens=<TOKENS>`
**Description:** Maximum tokens per request  
**Range:** 512-32768  
**Default:** 2048

##### `--contextWindow=<SIZE>`
**Description:** Model context window size  
**Examples:** 2048, 4096, 8192, 32768

##### `--batch-size=<SIZE>`
**Description:** Inference batch size  
**Range:** 1-64  
**Default:** 1

#### Examples

##### Example 1: Llama 2 70B Catalog

```bash
loxicmd create catalog \
  --catalogName=llama-70b-prod \
  --modelName=llama-2-70b-chat \
  --endpoint=10.0.0.10:8000 \
  --gpuMemoryMB=45000 \
  --gpuCount=4 \
  --maxTokens=4096 \
  --contextWindow=4096 \
  --batch-size=8
```

**Description:** 70B model requiring 4 GPUs with 45GB memory.

##### Example 2: Mistral 7B Catalog

```bash
loxicmd create catalog \
  --catalogName=mistral-7b-fast \
  --modelName=mistral-7b-instruct-v0.2 \
  --endpoint=10.0.0.20:8000 \
  --gpuMemoryMB=7000 \
  --gpuCount=1 \
  --maxTokens=8192 \
  --contextWindow=8192 \
  --batch-size=16
```

**Description:** Efficient 7B model on single GPU.

##### Example 3: Multiple Backend Endpoints

```bash
# Backend 1 - High-memory GPU node
loxicmd create catalog \
  --catalogName=gpt-j-6b-node1 \
  --modelName=gpt-j-6b \
  --endpoint=10.0.0.30:8000 \
  --gpuMemoryMB=12000 \
  --gpuCount=1

# Backend 2 - Different node
loxicmd create catalog \
  --catalogName=gpt-j-6b-node2 \
  --modelName=gpt-j-6b \
  --endpoint=10.0.0.31:8000 \
  --gpuMemoryMB=12000 \
  --gpuCount=1

# Backend 3 - Different node
loxicmd create catalog \
  --catalogName=gpt-j-6b-node3 \
  --modelName=gpt-j-6b \
  --endpoint=10.0.0.32:8000 \
  --gpuMemoryMB=12000 \
  --gpuCount=1
```

**Description:** Distribute same model across multiple GPU nodes.

---

### get catalog

Display LLM service catalogs.

#### Syntax

```bash
loxicmd get catalog [-o {wide|json}]
```

#### Output Fields

| Field | Description |
|-------|-------------|
| CATALOG-NAME | Catalog identifier |
| MODEL-NAME | LLM model name |
| ENDPOINT | Backend IP:PORT |
| GPU-MEMORY-MB | GPU memory requirement |
| GPU-COUNT | Number of GPUs needed |
| MAX-TOKENS | Maximum token limit |
| CONTEXT-WINDOW | Context window size |
| BATCH-SIZE | Inference batch size |
| STATUS | Endpoint health status |

#### Examples

```bash
$ loxicmd get catalog

CATALOG-NAME      MODEL-NAME            ENDPOINT         GPU-MEM  GPU-COUNT  MAX-TOKENS  STATUS
llama-70b-prod   llama-2-70b-chat      10.0.0.10:8000  45000    4          4096        active
mistral-7b-fast  mistral-7b-instruct   10.0.0.20:8000  7000     1          8192        active
gpt-j-6b-node1   gpt-j-6b              10.0.0.30:8000  12000    1          2048        active
gpt-j-6b-node2   gpt-j-6b              10.0.0.31:8000  12000    1          2048        active
```

```bash
$ loxicmd get catalog -o wide

CATALOG-NAME      MODEL-NAME            ENDPOINT         GPU-MEM  GPU-COUNT  MAX-TOKENS  CONTEXT  BATCH  REQUESTS  AVG-LATENCY  STATUS
llama-70b-prod   llama-2-70b-chat      10.0.0.10:8000  45000    4          4096        4096     8      1245      450ms        active
mistral-7b-fast  mistral-7b-instruct   10.0.0.20:8000  7000     1          8192        8192     16     5632      125ms        active
```

---

### delete catalog

Remove an LLM service catalog entry.

#### Syntax

```bash
loxicmd delete catalog --catalogName=<NAME>
```

#### Examples

```bash
loxicmd delete catalog --catalogName=llama-70b-prod
```

---

### GPU-Aware Load Balancing Integration

Catalogs work with standard load balancers to enable GPU-aware routing:

```bash
# Step 1: Create catalog entries
loxicmd create catalog \
  --catalogName=mistral-7b-gpu1 \
  --modelName=mistral-7b-instruct \
  --endpoint=10.0.0.10:8000 \
  --gpuMemoryMB=7000

loxicmd create catalog \
  --catalogName=mistral-7b-gpu2 \
  --modelName=mistral-7b-instruct \
  --endpoint=10.0.0.11:8000 \
  --gpuMemoryMB=7000

# Step 2: Create load balancer referencing catalogs
loxicmd create lb 192.168.100.50 \
  --tcp=80:8000 \
  --endpoints=10.0.0.10:1,10.0.0.11:1 \
  --select=hash \
  --catalog=mistral-7b-instruct

# Step 3: Verify
loxicmd get catalog
loxicmd get lb
```

**Result:** Requests routed based on GPU availability and resource requirements.

---

## Session Management (5G/Mobile)

### Overview

LoxiLB supports **UL-CL (Uplink Classifier)** sessions for 5G mobile networks, enabling:
- **Local breakout** - Direct internet access from edge
- **Session-based routing** - Per-subscriber traffic steering
- **QoS enforcement** - Differentiated service levels
- **3GPP compliance** - Standards-based implementation

---

### create sessionulcl

Create a UL-CL session for 5G/mobile traffic.

#### Syntax

```bash
loxicmd create sessionulcl \
  --ulclIdent=<ID> \
  --args=<ARGS>
```

#### Parameters

##### `--ulclIdent=<ID>`
**Description:** Session identifier  
**Format:** String or numeric ID  
**Usage:** Unique per subscriber/PDU session

##### `--args=<ARGS>`
**Description:** Session-specific arguments  
**Format:** JSON-encoded session parameters  
**Contains:**
- UE IP address
- QoS flow identifiers
- Tunnel endpoint IDs (TEID)
- Traffic filters

#### Examples

##### Example 1: Basic UL-CL Session

```bash
loxicmd create sessionulcl \
  --ulclIdent=12345 \
  --args='{"ue_ip":"10.60.0.1","qfi":9,"teid":"0x1000"}'
```

##### Example 2: Multiple QoS Flows

```bash
loxicmd create sessionulcl \
  --ulclIdent=12346 \
  --args='{"ue_ip":"10.60.0.2","qfi":[5,7,9],"teid":"0x1001"}'
```

---

### get sessionulcl

Display UL-CL sessions.

#### Syntax

```bash
loxicmd get sessionulcl [-o {wide|json}]
```

#### Output Fields

| Field | Description |
|-------|-------------|
| ULCL-ID | Session identifier |
| UE-IP | User equipment IP |
| QFI | QoS Flow Identifier |
| TEID | Tunnel Endpoint ID |
| STATE | Session state |
| PACKETS | Packet count |
| BYTES | Byte count |

#### Examples

```bash
$ loxicmd get sessionulcl

ULCL-ID  UE-IP       QFI  TEID    STATE    PACKETS    BYTES
12345    10.60.0.1   9    0x1000  active   125847     52847252
12346    10.60.0.2   5,7  0x1001  active   98234      41234567
```

---

### delete sessionulcl

Remove a UL-CL session.

#### Syntax

```bash
loxicmd delete sessionulcl --ulclIdent=<ID>
```

#### Examples

```bash
loxicmd delete sessionulcl --ulclIdent=12345
```

---

## QoS Policy Commands

### Overview

Quality of Service policies enable traffic prioritization and rate limiting:
- **Traffic classification** - Match based on protocol, port, DSCP
- **Rate limiting** - Committed/Peak information rates
- **Priority queuing** - Differentiated service levels
- **Policer actions** - Drop, mark, or shape

---

### create qospolicy

Create a QoS policy.

#### Syntax

```bash
loxicmd create qospolicy \
  --name=<NAME> \
  --cir=<RATE> \
  --pir=<RATE> \
  --cbs=<BYTES> \
  --pbs=<BYTES> \
  [--match=<CRITERIA>]
```

#### Parameters

##### `--name=<NAME>`
**Description:** Policy name  
**Format:** Alphanumeric string

##### `--cir=<RATE>`
**Description:** Committed Information Rate (bps)  
**Format:** Integer with optional suffix (K, M, G)  
**Examples:** `10M`, `100M`, `1G`

##### `--pir=<RATE>`
**Description:** Peak Information Rate (bps)  
**Format:** Integer with optional suffix  
**Usage:** Must be >= CIR

##### `--cbs=<BYTES>`
**Description:** Committed Burst Size (bytes)  
**Format:** Integer  
**Recommendation:** 1-2x average packet size

##### `--pbs=<BYTES>`
**Description:** Peak Burst Size (bytes)  
**Format:** Integer  
**Recommendation:** 2-4x CBS

##### `--match=<CRITERIA>`
**Description:** Traffic matching criteria  
**Format:** JSON-encoded match conditions  
**Fields:**
- `protocol`: tcp, udp, icmp
- `src_ip`: Source IP/CIDR
- `dst_ip`: Destination IP/CIDR
- `src_port`: Source port
- `dst_port`: Destination port
- `dscp`: DSCP value

#### Examples

##### Example 1: Voice Traffic QoS

```bash
loxicmd create qospolicy \
  --name=voice-traffic \
  --cir=10M \
  --pir=15M \
  --cbs=64000 \
  --pbs=128000 \
  --match='{"protocol":"udp","dst_port":"5060","dscp":46}'
```

**Description:** Guarantee 10Mbps for SIP voice traffic.

##### Example 2: Video Conferencing

```bash
loxicmd create qospolicy \
  --name=video-conf \
  --cir=50M \
  --pir=100M \
  --cbs=256000 \
  --pbs=512000 \
  --match='{"protocol":"udp","dst_port":"3478-3481"}'
```

##### Example 3: Per-Subnet Rate Limit

```bash
loxicmd create qospolicy \
  --name=guest-network \
  --cir=5M \
  --pir=10M \
  --cbs=64000 \
  --pbs=128000 \
  --match='{"src_ip":"192.168.50.0/24"}'
```

**Description:** Limit guest network to 5Mbps.

---

### get qospolicy

Display QoS policies.

#### Syntax

```bash
loxicmd get qospolicy [-o {wide|json}]
```

#### Output Fields

| Field | Description |
|-------|-------------|
| NAME | Policy name |
| CIR | Committed rate |
| PIR | Peak rate |
| CBS | Committed burst |
| PBS | Peak burst |
| MATCH | Match criteria summary |
| PACKETS | Matched packets |
| DROPPED | Dropped packets |

#### Examples

```bash
$ loxicmd get qospolicy

NAME          CIR    PIR    CBS      PBS      MATCH            PACKETS    DROPPED
voice-traffic 10M    15M    64000    128000   udp/5060/dscp46  125847    23
video-conf    50M    100M   256000   512000   udp/3478-3481    98234     0
guest-network 5M     10M    64000    128000   192.168.50.0/24  234567    12456
```

---

### delete qospolicy

Remove a QoS policy.

#### Syntax

```bash
loxicmd delete qospolicy --name=<NAME>
```

#### Examples

```bash
loxicmd delete qospolicy --name=voice-traffic
```

---

## Traffic Mirroring Commands

### Overview

Traffic mirroring (port mirroring/SPAN) duplicates packets to monitoring tools:
- **Network analysis** - Wireshark, tcpdump
- **Security monitoring** - IDS/IPS systems
- **Performance analysis** - Application performance monitoring
- **Compliance** - Traffic recording

---

### create mirror

Create a traffic mirror endpoint.

#### Syntax

```bash
loxicmd create mirror <MIRROR-ID> \
  --targetIP=<IP> \
  [--targetPort=<PORT>]
```

#### Parameters

##### `<MIRROR-ID>`
**Description:** Mirror identifier  
**Format:** Numeric ID  
**Range:** 1-65535

##### `--targetIP=<IP>`
**Description:** Destination IP for mirrored traffic  
**Format:** IPv4 address  
**Usage:** IP of monitoring tool

##### `--targetPort=<PORT>`
**Description:** Destination UDP port  
**Format:** Port number  
**Default:** 4789 (VXLAN)

#### Examples

##### Example 1: Basic Mirror

```bash
loxicmd create mirror 1 --targetIP=192.168.1.100
```

##### Example 2: Custom Port

```bash
loxicmd create mirror 2 --targetIP=10.0.0.50 --targetPort=5000
```

---

### get mirror

Display traffic mirrors.

#### Syntax

```bash
loxicmd get mirror [-o {wide|json}]
```

#### Output Fields

| Field | Description |
|-------|-------------|
| MIRROR-ID | Mirror identifier |
| TARGET-IP | Destination IP |
| TARGET-PORT | Destination port |
| INTERFACES | Attached interfaces |
| PACKETS | Mirrored packets |
| BYTES | Mirrored bytes |

#### Examples

```bash
$ loxicmd get mirror

MIRROR-ID  TARGET-IP      TARGET-PORT  INTERFACES  PACKETS   BYTES
1          192.168.1.100  4789         eth0        125847    52847252
2          10.0.0.50      5000         eth1,eth2   98234     41234567
```

---

### delete mirror

Remove a traffic mirror.

#### Syntax

```bash
loxicmd delete mirror <MIRROR-ID>
```

#### Examples

```bash
loxicmd delete mirror 1
```

---

### set mirror attach

Attach a traffic mirror to an interface.

#### Syntax

```bash
loxicmd set mirror attach <MIRROR-ID> --interface=<IFNAME>
```

#### Parameters

##### `<MIRROR-ID>`
**Description:** Mirror to attach

##### `--interface=<IFNAME>`
**Description:** Interface to mirror traffic from  
**Format:** Interface name  
**Examples:** `eth0`, `bond0`, `vlan100`

#### Examples

```bash
# Mirror traffic from eth0
loxicmd set mirror attach 1 --interface=eth0

# Mirror from multiple interfaces
loxicmd set mirror attach 1 --interface=eth1
loxicmd set mirror attach 1 --interface=eth2
```

---

### set mirror detach

Detach a traffic mirror from an interface.

#### Syntax

```bash
loxicmd set mirror detach <MIRROR-ID> --interface=<IFNAME>
```

#### Examples

```bash
loxicmd set mirror detach 1 --interface=eth0
```

---

### Traffic Mirroring Example

```bash
# Step 1: Set up monitoring server at 192.168.1.100
# (run tcpdump or Wireshark on this host)

# Step 2: Create mirror
loxicmd create mirror 1 --targetIP=192.168.1.100

# Step 3: Attach to production interface
loxicmd set mirror attach 1 --interface=eth0

# Step 4: Verify
loxicmd get mirror

# Step 5: On monitoring server
# sudo tcpdump -i eth0 -n udp port 4789

# Step 6: When done, detach
loxicmd set mirror detach 1 --interface=eth0
loxicmd delete mirror 1
```

---

## Endpoint Monitoring Commands

### Overview

Endpoint monitoring tracks backend health beyond simple TCP checks:
- **HTTP health checks** - Status code validation
- **Custom probes** - Application-specific checks
- **Response time tracking** - SLA monitoring
- **Automatic failover** - Remove unhealthy endpoints

---

### create endpoint

Create a monitored endpoint.

#### Syntax

```bash
loxicmd create endpoint \
  --endpointIP=<IP> \
  --protocol={tcp|udp|http|https} \
  --port=<PORT> \
  [--interval=<SEC>] \
  [--timeout=<SEC>] \
  [--retry=<COUNT>] \
  [--httpPath=<PATH>] \
  [--httpMethod={GET|POST|HEAD}] \
  [--expectedStatus=<CODE>]
```

#### Parameters

##### `--endpointIP=<IP>`
**Description:** Backend IP address to monitor

##### `--protocol={tcp|udp|http|https}`
**Description:** Health check protocol

##### `--port=<PORT>`
**Description:** Service port

##### `--interval=<SEC>`
**Description:** Check interval in seconds  
**Default:** 30  
**Range:** 5-300

##### `--timeout=<SEC>`
**Description:** Check timeout  
**Default:** 5  
**Range:** 1-60

##### `--retry=<COUNT>`
**Description:** Retry count before marking down  
**Default:** 3  
**Range:** 1-10

##### `--httpPath=<PATH>`
**Description:** HTTP health check path  
**Default:** `/`  
**Usage:** For protocol=http or https

##### `--httpMethod={GET|POST|HEAD}`
**Description:** HTTP method  
**Default:** GET

##### `--expectedStatus=<CODE>`
**Description:** Expected HTTP status code  
**Default:** 200  
**Examples:** 200, 204, 301

#### Examples

##### Example 1: Simple TCP Check

```bash
loxicmd create endpoint \
  --endpointIP=10.0.0.1 \
  --protocol=tcp \
  --port=8080 \
  --interval=10 \
  --timeout=3 \
  --retry=2
```

##### Example 2: HTTP Health Check

```bash
loxicmd create endpoint \
  --endpointIP=10.0.0.2 \
  --protocol=http \
  --port=80 \
  --httpPath=/health \
  --httpMethod=GET \
  --expectedStatus=200 \
  --interval=15 \
  --timeout=5
```

##### Example 3: HTTPS with Custom Path

```bash
loxicmd create endpoint \
  --endpointIP=10.0.0.3 \
  --protocol=https \
  --port=443 \
  --httpPath=/api/v1/health \
  --expectedStatus=204 \
  --interval=30
```

---

### get endpoint

Display monitored endpoints.

#### Syntax

```bash
loxicmd get endpoint [-o {wide|json}]
```

#### Output Fields

| Field | Description |
|-------|-------------|
| ENDPOINT-IP | Backend IP |
| PROTOCOL | Check protocol |
| PORT | Service port |
| STATUS | Health status (up/down) |
| RESPONSE-TIME | Average response time |
| LAST-CHECK | Time of last check |
| UPTIME | Time in current state |
| FAILURES | Consecutive failures |

#### Examples

```bash
$ loxicmd get endpoint

ENDPOINT-IP  PROTOCOL  PORT  STATUS  RESPONSE-TIME  LAST-CHECK  UPTIME   FAILURES
10.0.0.1     tcp       8080  up      2ms            5s          3h15m    0
10.0.0.2     http      80    up      15ms           3s          3h15m    0
10.0.0.3     https     443   down    -              1m          0s       5
```

---

### delete endpoint

Remove endpoint monitoring.

#### Syntax

```bash
loxicmd delete endpoint --endpointIP=<IP> --port=<PORT>
```

#### Examples

```bash
loxicmd delete endpoint --endpointIP=10.0.0.1 --port=8080
```

---

## Complete Advanced Configuration Example

```bash
# GPU-Aware LLM Load Balancer with QoS and Monitoring

# Step 1: Create LLM catalogs
loxicmd create catalog \
  --catalogName=mistral-7b-gpu1 \
  --modelName=mistral-7b-instruct \
  --endpoint=10.0.0.10:8000 \
  --gpuMemoryMB=7000 \
  --gpuCount=1

loxicmd create catalog \
  --catalogName=mistral-7b-gpu2 \
  --modelName=mistral-7b-instruct \
  --endpoint=10.0.0.11:8000 \
  --gpuMemoryMB=7000 \
  --gpuCount=1

# Step 2: Create QoS policy for API traffic
loxicmd create qospolicy \
  --name=llm-api-priority \
  --cir=100M \
  --pir=200M \
  --cbs=512000 \
  --pbs=1024000 \
  --match='{"protocol":"tcp","dst_port":"8080"}'

# Step 3: Set up endpoint monitoring
loxicmd create endpoint \
  --endpointIP=10.0.0.10 \
  --protocol=http \
  --port=8000 \
  --httpPath=/v1/health \
  --interval=15

loxicmd create endpoint \
  --endpointIP=10.0.0.11 \
  --protocol=http \
  --port=8000 \
  --httpPath=/v1/health \
  --interval=15

# Step 4: Create GPU-aware load balancer
loxicmd create lb 192.168.100.100 \
  --tcp=8080:8000 \
  --endpoints=10.0.0.10:1,10.0.0.11:1 \
  --select=hash \
  --catalog=mistral-7b-instruct

# Step 5: Set up traffic mirroring for analysis
loxicmd create mirror 1 --targetIP=192.168.1.200
loxicmd set mirror attach 1 --interface=eth0

# Step 6: Verify configuration
loxicmd get catalog
loxicmd get qospolicy
loxicmd get endpoint
loxicmd get lb
loxicmd get mirror

# Step 7: Test LLM inference
curl -X POST http://192.168.100.100:8080/v1/completions \
  -H "Content-Type: application/json" \
  -d '{"prompt":"Hello, how are you?","max_tokens":100}'
```

---

## Related Commands

- [`create lb --catalog`](./02_LOADBALANCER_COMMANDS.md#create-lb) - GPU-aware load balancer
- [`create trace`](./06_TRACING_COMMANDS.md#create-trace) - Monitor LLM requests
- [`get port`](./06_TRACING_COMMANDS.md#get-port) - Interface statistics

---

## API Mapping

| CLI Command | HTTP Method | API Endpoint |
|-------------|-------------|--------------|
| `create catalog` | POST | `/config/catalog` |
| `get catalog` | GET | `/config/catalog/all` |
| `delete catalog` | DELETE | `/config/catalog/{catalog_name}` |
| `create sessionulcl` | POST | `/config/sessionulcl` |
| `get sessionulcl` | GET | `/config/sessionulcl/all` |
| `delete sessionulcl` | DELETE | `/config/sessionulcl/{ulcl_ident}` |
| `create qospolicy` | POST | `/config/qospolicy` |
| `get qospolicy` | GET | `/config/qospolicy/all` |
| `delete qospolicy` | DELETE | `/config/qospolicy/{name}` |
| `create mirror` | POST | `/config/mirror` |
| `get mirror` | GET | `/config/mirror/all` |
| `delete mirror` | DELETE | `/config/mirror/{mirror_id}` |
| `set mirror attach` | POST | `/config/mirror/attach` |
| `set mirror detach` | DELETE | `/config/mirror/detach` |
| `create endpoint` | POST | `/config/endpoint` |
| `get endpoint` | GET | `/config/endpoint/all` |
| `delete endpoint` | DELETE | `/config/endpoint` |

---

**[← Back: HA Commands](./07_HA_COMMANDS.md)** | **[Back to Index](./00_CLI_REFERENCE_INDEX.md)** | **[Next: System Commands →](./09_SYSTEM_COMMANDS.md)**
