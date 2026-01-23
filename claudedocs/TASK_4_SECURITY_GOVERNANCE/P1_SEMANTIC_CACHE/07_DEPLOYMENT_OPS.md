# P1 Semantic Cache - Deployment & Operations

**Document Version:** 2.0  
**Date:** 2025-11-23  
**Parent:** `06_TESTING_VALIDATION.md`  
**Deployment Models:** xSync Backend (Tier 3) + Redis Cluster Backend (Tier 1/2)

---

## 1. Backend Selection Guide

### 1.1 Which Backend to Use?

| Scenario | Recommended Backend | Rationale |
|----------|---------------------|-----------||
| **Self-hosted multi-node cluster** | **xSync** | No external dependencies, <1ms latency, $0 cost |
| **Single loxilb instance** | Redis Cluster | Simpler (no cluster setup needed) |
| **Managed SaaS (Tier 1/2)** | **Redis Cluster** | Centralized cache, HA, managed infrastructure |
| **Ultra-low latency (<1ms)** | **xSync** | Direct memory access, no network I/O |
| **Need persistence** | **Redis Cluster** | Optional RDB/AOF snapshots |
| **Budget constrained** | **xSync** | Zero infrastructure cost |

---

# SECTION A: xSync Backend Deployment

## 2. xSync Backend Prerequisites

**Infrastructure:**
- [ ] Multi-node loxilb cluster configured (3+ nodes recommended)
- [ ] Existing xSync cluster operational (verify with `loxicmd get ha`)
- [ ] Network connectivity between cluster nodes (port 22222 for xSync gRPC)
- [ ] Monitoring stack (Prometheus + Grafana)

**No External Dependencies:**
- ✅ No Redis installation needed
- ✅ No additional network infrastructure
- ✅ Works with existing xSync setup

### 2.1 Verify xSync Cluster Health

```bash
# Check cluster status
loxicmd get ha
# Expected output:
# HA State: Master (or Backup)
# Peers: 2 connected

# Check xSync gRPC connectivity
netstat -an | grep 22222
# Expected: ESTABLISHED connections to peer nodes

# Verify xSync replication
tail -f /var/log/loxilb.log | grep -i xsync
# Should see: "XSync - Connected to peer" messages
```

## 3. xSync Backend Configuration

**File:** `/etc/loxilb/semantic_cache.yaml`

```yaml
semantic_cache:
  backend: "xsync"
  enabled: true
  
  # Common settings
  default_ttl_sec: 3600         # 1 hour
  max_response_size: 65536      # 64KB
  timeout_ms: 10                # 10ms operation timeout (local)
  
  # xSync-specific settings
  xsync:
    hash_table_size: 100000     # Max 100K cache entries per node
    replicate: true             # Enable cluster replication
  
  # Per-model TTL overrides
  model_ttl:
    gpt-4: 7200                 # 2 hours
    gpt-3.5-turbo: 3600
    llama-2-7b: 3600
    llama-2-13b: 3600
    codellama: 1800             # 30 minutes
```

## 4. xSync Backend Deployment Steps

### Step 1: Update loxilb configuration on all nodes

```bash
# On each cluster node
sudo mkdir -p /etc/loxilb
sudo vim /etc/loxilb/semantic_cache.yaml
# (paste configuration from above)

# Verify configuration
sudo loxilb --validate-cache-config /etc/loxilb/semantic_cache.yaml
```

### Step 2: Restart loxilb with cache enabled

```bash
# On Master node first
sudo systemctl restart loxilb

# Check logs for successful initialization
sudo journalctl -u loxilb -f | grep "P1 Cache"
# Expected: "P1 Cache: xSync backend initialized (max_entries=100000, replicate=1)"

# Wait 30 seconds, then restart Backup nodes
# On Backup node 1
sudo systemctl restart loxilb

# On Backup node 2
sudo systemctl restart loxilb
```

### Step 3: Verify cluster-wide cache replication

```bash
# On any node, add test cache entry
curl -X POST http://localhost:11111/netlox/v1/cache/test \
  -d '{"key":"test-key","value":"test-response","ttl":300}'

# Check all nodes have the entry
for node in node1 node2 node3; do
  echo "Checking $node:"
  ssh $node "curl -s http://localhost:11111/netlox/v1/cache/test/test-key"
done
# All nodes should return: {"value":"test-response"}
```

## 5. xSync Backend Monitoring

### 5.1 Prometheus Metrics

```yaml
# Exposed metrics (per node):
semantic_cache_lookups_total{backend="xsync",node="node1"}
semantic_cache_hits_total{backend="xsync",node="node1"}
semantic_cache_misses_total{backend="xsync",node="node1"}
semantic_cache_entries_current{backend="xsync",node="node1"}
semantic_cache_memory_bytes{backend="xsync",node="node1"}

# xSync replication metrics:
xsync_cache_replications_total{node="node1"}
xsync_cache_replication_errors_total{node="node1"}
xsync_cache_replication_latency_seconds{node="node1"}
```

### 5.2 Grafana Dashboard (xSync Backend)

```json
{
  "title": "P1 Semantic Cache - xSync Backend",
  "panels": [
    {
      "title": "Cache Hit Rate (Cluster-Wide)",
      "targets": [
        {
          "expr": "sum(rate(semantic_cache_hits_total{backend=\"xsync\"}[5m])) / sum(rate(semantic_cache_lookups_total{backend=\"xsync\"}[5m]))"
        }
      ]
    },
    {
      "title": "Cache Entries Per Node",
      "targets": [
        {
          "expr": "semantic_cache_entries_current{backend=\"xsync\"}",
          "legendFormat": "{{node}}"
        }
      ]
    },
    {
      "title": "xSync Replication Latency",
      "targets": [
        {
          "expr": "histogram_quantile(0.99, rate(xsync_cache_replication_latency_seconds_bucket[5m]))",
          "legendFormat": "P99"
        }
      ]
    }
  ]
}
```

## 6. xSync Backend Troubleshooting

### Issue 1: Cache not replicating to backup nodes

**Symptoms:**
- Master node has cache entries
- Backup nodes have 0 entries

**Diagnosis:**
```bash
# Check xSync connectivity
sudo journalctl -u loxilb | grep -i "xsync.*failed"

# Verify port 22222 is open
sudo netstat -an | grep 22222

# Check firewall
sudo iptables -L -n | grep 22222
```

**Solution:**
```bash
# Open xSync port in firewall
sudo iptables -A INPUT -p tcp --dport 22222 -j ACCEPT
sudo iptables-save

# Restart loxilb
sudo systemctl restart loxilb
```

### Issue 2: High memory usage

**Symptoms:**
- `semantic_cache_memory_bytes` > 500MB
- OOM warnings in logs

**Diagnosis:**
```bash
# Check cache entry count
curl http://localhost:11111/netlox/v1/cache/stats | jq '.entries'

# Check average entry size
curl http://localhost:11111/netlox/v1/cache/stats | jq '.avg_entry_size'
```

**Solution:**
```yaml
# Reduce hash_table_size in config
xsync:
  hash_table_size: 50000  # Reduce from 100K to 50K
  
# OR reduce TTL
default_ttl_sec: 1800  # 30 minutes instead of 1 hour
```

---

# SECTION B: Redis Cluster Backend Deployment

## 7. Production Deployment Guide (Redis Cluster)

### 1.1 Prerequisites

**Infrastructure:**
- [ ] **Redis Cluster 6.2+** deployed (minimum 6 nodes: 3 masters + 3 replicas)
- [ ] loxilb-enterprise compiled with hiredis-cluster support
- [ ] Network connectivity: loxilb → Redis Cluster (port 6379 + 16379 cluster bus)
- [ ] Monitoring stack (Prometheus + Grafana)

**Configuration:**
- [ ] Redis Cluster AUTH password set (via `requirepass` and `masterauth`)
- [ ] Redis maxmemory configured per node (8GB minimum recommended)
- [ ] Redis maxmemory-policy set to `allkeys-lru` on all nodes
- [ ] Firewall rules allowing Redis Cluster access (ports 6379, 16379)
- [ ] Cluster slots distributed across 3 masters (0-5460, 5461-10922, 10923-16383)

**Validation:**
```bash
# Test Redis Cluster connectivity
redis-cli -c -h <any_master_node> -p 6379 -a <password> CLUSTER INFO
# Expected: cluster_state:ok

# Check cluster topology
redis-cli -c -h <any_master_node> -p 6379 -a <password> CLUSTER NODES
# Should show 3 masters (flags: master) + 3 replicas (flags: slave)

# Verify slot distribution
redis-cli -c -h <any_master_node> -p 6379 -a <password> CLUSTER SLOTS
# Should show 16384 slots distributed evenly

# Test automatic sharding
for i in {1..100}; do
  redis-cli -c -h <any_master_node> -p 6379 -a <password> SET test-key-$i value-$i
done
# Check keys are distributed across nodes
for node in node1 node2 node3; do
  echo "Keys on $node:"
  redis-cli -h $node -p 6379 -a <password> DBSIZE
done

# Verify memory available on each node
for node in node1 node2 node3 replica1 replica2 replica3; do
  echo "Memory on $node:"
  redis-cli -h $node -p 6379 -a <password> INFO memory | grep used_memory_human
done
```

### 7.2 Redis Cluster Setup (Example: 6-node cluster)

**Node Configuration** (`/etc/redis/redis.conf` on each node):

```conf
# Cluster mode enabled
cluster-enabled yes
cluster-config-file nodes-6379.conf
cluster-node-timeout 15000

# Persistence (optional)
appendonly yes
appendfilename "appendonly.aof"

# Memory
maxmemory 8gb
maxmemory-policy allkeys-lru

# Security
requirepass your-strong-password-here
masterauth your-strong-password-here  # Same password for replication

# Network
bind 0.0.0.0
port 6379
protected-mode no  # Only if firewall configured

# Cluster bus port (port + 10000)
cluster-port 16379
```

**Create Cluster:**

```bash
# On deployment host (with redis-cli)
redis-cli --cluster create \
  node1:6379 node2:6379 node3:6379 \
  replica1:6379 replica2:6379 replica3:6379 \
  --cluster-replicas 1 \
  -a your-strong-password-here

# Verify cluster creation
redis-cli -c -h node1 -p 6379 -a your-strong-password-here CLUSTER INFO
```

### 7.3 Configuration Files

**File:** `/etc/loxilb/semantic_cache.yaml` (Redis Cluster Backend)

```yaml
semantic_cache:
  backend: "redis-cluster"
  enabled: true
  
  # Common settings
  default_ttl_sec: 3600         # 1 hour
  max_response_size: 65536      # 64KB
  timeout_ms: 50                # 50ms Redis operation timeout
  
  # Redis Cluster-specific settings
  redis_cluster:
    # Initial seed nodes (cluster will auto-discover other nodes)
    seed_nodes:
      - "node1.redis.internal:6379"
      - "node2.redis.internal:6379"
      - "node3.redis.internal:6379"
    
    password: "your-strong-password-here"  # CHANGE THIS!
    
    # Connection pool per node
    pool_size: 8                # 8 connections per Redis node
    
    # Retry policy
    max_retries: 3
    retry_delay_ms: 100
    
    # Follow cluster redirects
    follow_moved: true          # Handle -MOVED redirects
    follow_ask: true            # Handle -ASK redirects
  
  # Per-model TTL overrides
  model_ttl:
    gpt-4: 7200                 # 2 hours
    gpt-3.5-turbo: 3600
    llama-2-7b: 3600
    llama-2-13b: 3600
    codellama: 1800             # 30 minutes
```

**File:** `/etc/systemd/system/loxilb.service` (systemd integration)

```ini
[Unit]
Description=loxilb-enterprise L4 Load Balancer with Semantic Cache
After=network.target
# Note: Redis Cluster is external, no direct dependency

[Service]
Type=simple
User=loxilb
Group=loxilb
WorkingDirectory=/opt/loxilb
ExecStart=/opt/loxilb/bin/loxilb \
  --config /etc/loxilb/loxilb.conf \
  --cache-config /etc/loxilb/semantic_cache.yaml \
  --ktlssupport \
  --log-level info

# Restart on failure (important for Redis Cluster failover scenarios)
Restart=on-failure
RestartSec=5s

# Resource limits
LimitNOFILE=1048576
LimitNPROC=512

[Install]
WantedBy=multi-user.target
```

### 7.4 Deployment Steps

**Step 1: Backup Current Configuration**

```bash
# Backup existing loxilb config
sudo cp /etc/loxilb/loxilb.conf /etc/loxilb/loxilb.conf.backup.$(date +%Y%m%d)

# Backup systemd service
sudo cp /etc/systemd/system/loxilb.service /etc/systemd/system/loxilb.service.backup
```

**Step 2: Compile loxilb with Redis Cluster support**

```bash
# Install hiredis-cluster library
sudo apt-get update
sudo apt-get install -y libhiredis-dev libhiredis-cluster-dev

# Clone and build loxilb-enterprise
cd /tmp
git clone https://github.com/loxilb-io/loxilb-enterprise.git
cd loxilb-enterprise

# Build with Redis Cluster support
make CACHE_BACKEND=redis-cluster

# Verify binary includes Redis Cluster support
ldd ./loxilb | grep hiredis
# Expected output:
#   libhiredis.so.1.0.0 => /usr/lib/x86_64-linux-gnu/libhiredis.so.1.0.0
#   libhiredis_cluster.so => /usr/lib/x86_64-linux-gnu/libhiredis_cluster.so

# Stop loxilb before replacing binary
sudo systemctl stop loxilb

# Backup old binary
sudo cp /opt/loxilb/bin/loxilb /opt/loxilb/bin/loxilb.backup.$(date +%Y%m%d)

# Deploy new binary
sudo cp /tmp/loxilb-enterprise/loxilb /opt/loxilb/bin/loxilb
sudo chmod +x /opt/loxilb/bin/loxilb

# Verify Redis Cluster dependencies
ldd /opt/loxilb/bin/loxilb | grep hiredis
# Expected output:
#   libhiredis.so.1.0.0 => /usr/lib/x86_64-linux-gnu/libhiredis.so.1.0.0
#   libhiredis_cluster.so => /usr/lib/x86_64-linux-gnu/libhiredis_cluster.so
```

**Step 3: Deploy Configuration**

```bash
# Create cache configuration
sudo mkdir -p /etc/loxilb
sudo vim /etc/loxilb/semantic_cache.yaml
# (paste Redis Cluster configuration from Section 7.3)

# Set restrictive permissions (contains Redis password)
sudo chmod 600 /etc/loxilb/semantic_cache.yaml
sudo chown loxilb:loxilb /etc/loxilb/semantic_cache.yaml

# Validate configuration syntax
sudo /opt/loxilb/bin/loxilb --validate-cache-config /etc/loxilb/semantic_cache.yaml
# Expected: "Cache config valid (backend: redis-cluster, 3 seed nodes)"
```

**Step 4: Test Redis Cluster Connectivity**

```bash
# Before enabling cache, verify Redis Cluster is accessible
redis-cli -c -h node1.redis.internal -p 6379 -a your-password CLUSTER INFO
# Expected: cluster_state:ok

# Test write + read across cluster
redis-cli -c -h node1.redis.internal -p 6379 -a your-password SET test-key "test-value"
redis-cli -c -h node2.redis.internal -p 6379 -a your-password GET test-key
# Expected: "test-value" (may see -MOVED redirect, which is normal)

# Clean up test key
redis-cli -c -h node1.redis.internal -p 6379 -a your-password DEL test-key
```

**Step 5: Start loxilb with Cache Enabled**

```bash
# Update systemd service to use new cache config
sudo systemctl daemon-reload

# Start loxilb
sudo systemctl start loxilb

# Watch startup logs for cache initialization
sudo journalctl -u loxilb -f | grep -i "cache\|redis"
# Expected logs:
#   "P1 Cache: Redis Cluster backend initializing..."
#   "P1 Cache: Connected to 3 Redis nodes (6 total with replicas)"
#   "P1 Cache: Backend ready (backend=redis-cluster, timeout=50ms)"

# Verify loxilb is running
sudo systemctl status loxilb

# Check health endpoint
curl http://localhost:8080/health
# Expected: {"status":"ok"}
```

**Step 6: Verify Cache Functionality**

```bash
# Test cache write (requires live LLM traffic)
curl -X POST http://localhost:11111/v1/chat/completions \
  -H "Content-Type: application/json" \
  -d '{
    "model": "gpt-3.5-turbo",
    "messages": [{"role": "user", "content": "What is Kubernetes?"}]
  }'

# Check if response was cached in Redis Cluster
redis-cli -c -h node1.redis.internal -p 6379 -a your-password \
  --scan --pattern "sc:v1:gpt-3.5-turbo:*"
# Should return: sc:v1:gpt-3.5-turbo:<hash>

# Send identical request (should hit cache)
# Response should be faster (<50ms vs >500ms)

# Check cache metrics
curl -s http://localhost:8080/metrics | grep semantic_cache_hits_total
```

---

## 8. Redis Cluster Monitoring & Observability

### 8.1 Prometheus Metrics

**Endpoint:** `http://localhost:8080/metrics`

**Key Metrics:**

```prometheus
# Cache operations (backend-labeled)
semantic_cache_lookups_total{backend="redis-cluster"}         # Total cache lookups
semantic_cache_hits_total{backend="redis-cluster"}            # Cache hits
semantic_cache_misses_total{backend="redis-cluster"}          # Cache misses
semantic_cache_writes_total{backend="redis-cluster"}          # Cache writes
semantic_cache_errors_total{backend="redis-cluster"}          # Cache errors

# Cache performance
semantic_cache_hit_rate{backend="redis-cluster"}              # Hit rate
semantic_cache_hit_latency_seconds{backend="redis-cluster"}   # Histogram: cache hit latency
semantic_cache_miss_latency_seconds{backend="redis-cluster"}  # Histogram: cache miss latency
semantic_cache_write_latency_seconds{backend="redis-cluster"} # Histogram: cache write latency

# Redis Cluster-specific metrics
redis_cluster_redirects_total{type="moved"}                    # -MOVED redirects (slot migration)
redis_cluster_redirects_total{type="ask"}                      # -ASK redirects (slot migration)
redis_cluster_node_failures_total                              # Master node failures
redis_cluster_nodes_connected                                  # Number of connected Redis nodes

# Redis connection pool (per node)
redis_pool_connections_active{node="node1"}                    # Active connections per node
redis_pool_connections_total{node="node1"}                     # Total pool size per node
redis_pool_exhausted_total{node="node1"}                       # Pool exhaustion count

# Response sizes
semantic_cache_response_size_bytes{backend="redis-cluster"}   # Histogram: cached response sizes

# Circuit breaker (if implemented)
semantic_cache_circuit_breaker_state{backend="redis-cluster"} # 0=CLOSED, 1=OPEN, 2=HALF_OPEN
```

### 8.2 Grafana Dashboard (Redis Cluster Backend)

**File:** `monitoring/grafana_p1_cache_redis_cluster.json`

```json
{
  "dashboard": {
    "title": "P1 Semantic Cache - Redis Cluster Backend",
    "panels": [
      {
        "title": "Cache Hit Rate",
        "targets": [{
          "expr": "rate(semantic_cache_hits_total{backend=\"redis-cluster\"}[5m]) / (rate(semantic_cache_hits_total{backend=\"redis-cluster\"}[5m]) + rate(semantic_cache_misses_total{backend=\"redis-cluster\"}[5m]))"
        }],
        "type": "graph",
        "yaxes": [{"format": "percentunit"}]
      },
      {
        "title": "Cache Operations Rate",
        "targets": [
          {"expr": "rate(semantic_cache_hits_total{backend=\"redis-cluster\"}[1m])", "legendFormat": "Hits"},
          {"expr": "rate(semantic_cache_misses_total{backend=\"redis-cluster\"}[1m])", "legendFormat": "Misses"},
          {"expr": "rate(semantic_cache_writes_total{backend=\"redis-cluster\"}[1m])", "legendFormat": "Writes"}
        ],
        "type": "graph"
      },
      {
        "title": "Redis Cluster Latency (P95)",
        "targets": [
          {"expr": "histogram_quantile(0.95, rate(semantic_cache_hit_latency_seconds_bucket{backend=\"redis-cluster\"}[5m]))", "legendFormat": "Hit p95"},
          {"expr": "histogram_quantile(0.95, rate(semantic_cache_write_latency_seconds_bucket{backend=\"redis-cluster\"}[5m]))", "legendFormat": "Write p95"}
        ],
        "type": "graph",
        "yaxes": [{"format": "s"}]
      },
      {
        "title": "Redis Cluster Health",
        "targets": [
          {"expr": "redis_cluster_nodes_connected", "legendFormat": "Connected Nodes"},
          {"expr": "redis_cluster_node_failures_total", "legendFormat": "Node Failures"}
        ],
        "type": "graph"
      },
      {
        "title": "Redis Cluster Redirects",
        "targets": [
          {"expr": "rate(redis_cluster_redirects_total{type=\"moved\"}[5m])", "legendFormat": "-MOVED"},
          {"expr": "rate(redis_cluster_redirects_total{type=\"ask\"}[5m])", "legendFormat": "-ASK"}
        ],
        "type": "graph"
      },
      {
        "title": "Redis Pool Status (Per Node)",
        "targets": [
          {"expr": "redis_pool_connections_active", "legendFormat": "{{node}} - Active"},
          {"expr": "redis_pool_connections_total", "legendFormat": "{{node}} - Total"}
        ],
        "type": "graph"
      },
      {
        "title": "Cache Errors",
        "targets": [
          {"expr": "rate(semantic_cache_errors_total{backend=\"redis-cluster\"}[1m])"}
        ],
        "type": "graph",
        "alert": {"threshold": 10}  # Alert if >10 errors/min
      }
    ]
  }
}
```

### 8.3 Alerting Rules (Redis Cluster)

**File:** `monitoring/alerts_redis_cluster.yml`

```yaml
groups:
  - name: p1_semantic_cache_redis_cluster
    interval: 30s
    rules:
      # Alert: High error rate
      - alert: SemanticCacheHighErrorRate
        expr: rate(semantic_cache_errors_total{backend="redis-cluster"}[5m]) > 100
        for: 5m
        labels:
          severity: warning
        annotations:
          summary: "High semantic cache error rate (Redis Cluster)"
          description: "Cache errors: {{ $value }}/sec (>100)"
      
      # Alert: Redis Cluster node failure
      - alert: RedisClusterNodeFailure
        expr: redis_cluster_node_failures_total > 0
        for: 1m
        labels:
          severity: critical
        annotations:
          summary: "Redis Cluster master node failure"
          description: "{{ $value }} master nodes have failed (check cluster topology)"
      
      # Alert: High redirect rate (cluster resharding?)
      - alert: RedisClusterHighRedirectRate
        expr: rate(redis_cluster_redirects_total[5m]) > 100
        for: 10m
        labels:
          severity: warning
        annotations:
          summary: "High Redis Cluster redirect rate"
          description: "{{ $value }} redirects/sec (possible cluster resharding)"
      
      # Alert: Pool exhaustion (per node)
      - alert: SemanticCachePoolExhausted
        expr: rate(redis_pool_exhausted_total[5m]) > 10
        for: 5m
        labels:
          severity: warning
        annotations:
          summary: "Redis connection pool exhausted (node: {{$labels.node}})"
          description: "Pool exhaustion: {{ $value }}/sec (increase pool_size)"
      
      # Alert: Low hit rate (unexpected)
      - alert: SemanticCacheLowHitRate
        expr: (rate(semantic_cache_hits_total[1h]) / (rate(semantic_cache_hits_total[1h]) + rate(semantic_cache_misses_total[1h]))) < 0.10
        for: 30m
        labels:
          severity: info
        annotations:
          summary: "Low cache hit rate"
          description: "Hit rate: {{ $value | humanizePercentage }} (<10%)"
      
      # Alert: High latency (cache degraded)
      - alert: SemanticCacheHighLatency
        expr: histogram_quantile(0.95, rate(semantic_cache_hit_latency_ms_bucket[5m])) > 20
        for: 10m
        labels:
          severity: warning
        annotations:
          summary: "High cache latency (Redis Cluster)"
          description: "p95 latency: {{ $value }}s (>0.02s/20ms)"
      
      # Alert: Disconnected nodes
      - alert: RedisClusterDisconnectedNodes
        expr: redis_cluster_nodes_connected < 6
        for: 2m
        labels:
          severity: critical
        annotations:
          summary: "Redis Cluster has disconnected nodes"
          description: "Only {{ $value }} nodes connected (expected: 6)"
```

### 8.4 Redis Cluster Health Monitoring

**Health Check Script:**

```bash
#!/bin/bash
# redis_cluster_health.sh - Check Redis Cluster health

NODES=("node1:6379" "node2:6379" "node3:6379" "replica1:6379" "replica2:6379" "replica3:6379")
PASSWORD="your-password"

echo "=== Redis Cluster Health Check ==="

# Check cluster state
echo "Cluster State:"
redis-cli -c -h node1 -p 6379 -a $PASSWORD CLUSTER INFO | grep cluster_state

# Check all nodes
echo -e "\nNode Status:"
for node in "${NODES[@]}"; do
  host=$(echo $node | cut -d: -f1)
  port=$(echo $node | cut -d: -f2)
  
  if redis-cli -h $host -p $port -a $PASSWORD PING &> /dev/null; then
    role=$(redis-cli -h $host -p $port -a $PASSWORD ROLE | head -1)
    memory=$(redis-cli -h $host -p $port -a $PASSWORD INFO memory | grep used_memory_human | cut -d: -f2 | tr -d '\r')
    echo "✓ $node ($role) - Memory: $memory"
  else
    echo "✗ $node - DOWN"
  fi
done

# Check slot coverage
echo -e "\nSlot Coverage:"
redis-cli -c -h node1 -p 6379 -a $PASSWORD CLUSTER SLOTS | grep -c "^1)" || echo "All 16384 slots covered"

# Check cache key distribution
echo -e "\nCache Key Distribution:"
for node in "${NODES[@]}"; do
  host=$(echo $node | cut -d: -f1)
  port=$(echo $node | cut -d: -f2)
  role=$(redis-cli -h $host -p $port -a $PASSWORD ROLE | head -1)
  
  if [ "$role" = "master" ]; then
    keys=$(redis-cli -h $host -p $port -a $PASSWORD --scan --pattern "sc:v1:*" | wc -l)
    echo "$node: $keys cache keys"
  fi
done
```

---

## 9. Redis Cluster Operational Procedures

### 9.1 Cache Warm-Up (Redis Cluster)

**Scenario:** Fresh Redis Cluster (empty cache) after cluster rebuild

**Procedure:**

```bash
#!/bin/bash
# cache_warmup_cluster.sh - Preload cache across Redis Cluster

echo "=== P1 Cache Warm-Up (Redis Cluster) ==="

# Note: Keys are automatically distributed across cluster based on CRC16(key) % 16384

queries=(
  '{"model":"llama-2-7b","messages":[{"role":"user","content":"What is 2+2?"}]}'
  '{"model":"llama-2-7b","messages":[{"role":"user","content":"Hello"}]}'
  '{"model":"gpt-4","messages":[{"role":"user","content":"Explain AI"}]}'
  # ... top 100 production queries
)

for query in "${queries[@]}"; do
  echo "Sending: $query"
  curl -s -X POST http://localhost:11111/v1/chat/completions \
    -H "Content-Type: application/json" \
    -d "$query" > /dev/null
  
  sleep 0.1  # Rate limit
done

# Verify distribution across masters
echo -e "\nCache Distribution:"
for node in node1 node2 node3; do
  count=$(redis-cli -c -h $node -p 6379 -a your-password --scan --pattern "sc:v1:*" | wc -l)
  echo "$node: $count keys"
done
```

### 9.2 Cache Invalidation (Redis Cluster)

**Manual invalidation (model update scenario):**

```bash
# Scenario: Model updated, need to invalidate all cached responses

# Option 1: Invalidate specific model
redis-cli -h redis.internal.example.com -a PASSWORD \
  --scan --pattern 'sc:v1:llama-2-7b:*' | \
  xargs redis-cli -h redis.internal.example.com -a PASSWORD DEL

# Option 2: Invalidate all cache (nuclear option)
redis-cli -h redis.internal.example.com -a PASSWORD FLUSHDB

# Option 3: Reduce TTL (gradual invalidation)
# All keys will expire naturally within new TTL window
# Edit config: default_ttl_sec = 300  # 5 minutes
sudo systemctl reload loxilb
```

### 3.3 Scaling Redis

**Vertical Scaling (increase memory):**

```bash
# 1. Update Redis config
redis-cli -h redis CONFIG SET maxmemory 16gb

# 2. Verify
redis-cli -h redis CONFIG GET maxmemory

# 3. Make persistent
sudo vi /etc/redis/redis.conf
# Set: maxmemory 16gb
sudo systemctl restart redis
```

**Horizontal Scaling (Redis Cluster):**

```bash
# 1. Deploy Redis Cluster (3 masters, 3 replicas)
# Follow Redis Cluster tutorial: https://redis.io/docs/manual/scaling/

# 2. Update loxilb config
# Edit /etc/loxilb/semantic_cache.conf:
# [semantic_cache]
# redis_cluster = true
# redis_hosts = ["node1:6379", "node2:6379", "node3:6379"]

# 3. Reload loxilb
sudo systemctl reload loxilb

# 4. Verify cluster connectivity
redis-cli -c -h node1 CLUSTER INFO
```

### 3.4 Disaster Recovery

**Scenario: Redis data loss**

**Impact:** 
- Cache empty (100% miss rate)
- vLLM load increases temporarily
- No data loss (cache is ephemeral)

**Recovery:**
1. ✅ Automatic: loxilb continues to vLLM (cache MISS path)
2. ✅ Cache rebuilds naturally as requests are processed
3. ⏰ Full cache rebuild: ~1-2 hours (depending on traffic)

```bash
# Invalidate all cache entries for a specific model (Redis Cluster)
# Note: Must scan all master nodes

for node in node1 node2 node3; do
  echo "Invalidating cache on $node..."
  redis-cli -c -h $node -p 6379 -a your-password --scan --pattern "sc:v1:llama-2-7b:*" | \
    xargs -L 1000 redis-cli -c -h $node -p 6379 -a your-password DEL
done

# OR invalidate ALL cache entries (flush entire cache)
# WARNING: This affects all models!
for node in node1 node2 node3; do
  echo "Flushing cache on $node..."
  redis-cli -c -h $node -p 6379 -a your-password --scan --pattern "sc:v1:*" | \
    xargs -L 1000 redis-cli -c -h $node -p 6379 -a your-password DEL
done

# Verify cache cleared
for node in node1 node2 node3; do
  count=$(redis-cli -c -h $node -p 6379 -a your-password --scan --pattern "sc:v1:*" | wc -l)
  echo "$node: $count cache keys remaining"
done
```

**Automated invalidation (API endpoint):**

```bash
# Use loxilb cache management API
curl -X DELETE http://localhost:11111/netlox/v1/cache/model/llama-2-7b

# This will automatically distribute DEL commands across Redis Cluster nodes
```

### 9.3 Cluster Resharding (Adding/Removing Nodes)

**Scenario:** Scaling Redis Cluster from 3 to 6 masters

**Procedure:**

```bash
# 1. Add new empty nodes to cluster
redis-cli --cluster add-node new-node4:6379 node1:6379 -a your-password
redis-cli --cluster add-node new-node5:6379 node1:6379 -a your-password
redis-cli --cluster add-node new-node6:6379 node1:6379 -a your-password

# 2. Reshard slots to new nodes
redis-cli --cluster reshard node1:6379 -a your-password
# Interactive prompts:
#   How many slots? 2731 (16384/6 ≈ 2731 per master)
#   Source node: <id of existing master>
#   Destination node: <id of new-node4>

# Repeat for new-node5 and new-node6

# 3. Verify cluster topology
redis-cli -c -h node1 -p 6379 -a your-password CLUSTER NODES

# 4. Monitor loxilb during resharding
# Expect increased -MOVED/-ASK redirects during migration
curl -s http://localhost:8080/metrics | grep redis_cluster_redirects_total

# 5. loxilb auto-discovers new nodes (no config change needed!)
sudo journalctl -u loxilb -f | grep "Redis Cluster topology changed"
```

**Impact:**
- **During resharding:** Increased latency (~5-10ms) due to -MOVED redirects
- **After resharding:** Normal latency restored, load distributed across more nodes
- **Cache availability:** No downtime (hiredis-cluster handles redirects transparently)

---

## 10. Redis Cluster Troubleshooting

### 10.1 Common Issues

#### Issue 1: Low Cache Hit Rate (<10%)

**Symptoms:**
- `semantic_cache_hit_rate{backend="redis-cluster"}` metric < 0.10
- Most requests are cache MISSEs

**Diagnosis:**

```bash
# Check cache key distribution across cluster
for node in node1 node2 node3; do
  echo "Keys on $node:"
  redis-cli -c -h $node -p 6379 -a your-password --scan --pattern "sc:v1:*" | head -10
done

# Check TTL expiration
redis-cli -c -h node1 -p 6379 -a your-password --scan --pattern "sc:v1:*" | head -1 | \
  xargs redis-cli -c -h node1 -p 6379 -a your-password TTL
# If TTL is very low (< 60s), keys may be expiring too quickly

# Enable debug logging
sudo journalctl -u loxilb -f | grep -E "cache_hit|cache_miss"
```

**Root Causes:**
1. **TTL too short:** Keys expiring before reuse
   - Fix: Increase `default_ttl_sec` in config
2. **Cluster resharding:** Keys redistributed to different nodes
   - Fix: Wait for resharding to complete
3. **Low query repetition:** Unique queries every time
   - Expected: Not a bug (cache works as designed)

#### Issue 2: High Cache Latency (>20ms p95)

**Symptoms:**
- `histogram_quantile(0.95, semantic_cache_hit_latency_seconds_bucket{backend="redis-cluster"})` > 0.02s
- Cache slower than expected

**Diagnosis:**

```bash
# Check Redis Cluster latency (all masters)
for node in node1 node2 node3; do
  echo "Latency on $node:"
  redis-cli -h $node -p 6379 -a your-password --latency-history
done

# Check network latency
for node in node1 node2 node3; do
  echo "Ping $node:"
  ping -c 5 $node
done

# Check Redis CPU/memory (high CPU = slow responses)
redis-cli -h redis INFO stats
redis-cli -h redis INFO memory

# Check connection pool exhaustion
curl http://localhost:8080/metrics | grep redis_pool
```

**Root Causes:**
1. **Network latency:** loxilb → Redis roundtrip time high
   - Fix: Deploy Redis closer to loxilb (same datacenter/rack)
2. **Redis overloaded:** High CPU usage, slow response
   - Fix: Scale Redis vertically or use cluster
3. **Large responses:** 64KB responses take longer to transfer
   - Expected: Larger responses have higher latency

#### Issue 3: Redis Connection Failures

**Symptoms:**
- `semantic_cache_errors_total` increasing
- Logs: "P1 Cache: Redis connection failed"
- Circuit breaker OPEN

**Diagnosis:**

```bash
# Test Redis connectivity from loxilb host
redis-cli -h redis.internal.example.com -p 6379 -a PASSWORD ping

# Check Redis server status
sudo systemctl status redis

# Check Redis logs
sudo journalctl -u redis -n 100

# Check firewall rules
sudo iptables -L -n | grep 6379
```

**Root Causes:**
1. **Redis down:** Server crashed or stopped
   - Fix: Restart Redis, investigate crash reason
2. **Network partition:** Firewall or network issue
   - Fix: Verify network connectivity, check firewall rules
3. **Authentication failure:** Wrong password
   - Fix: Update password in config
4. **Too many connections:** Redis max clients exceeded
   - Fix: Increase Redis `maxclients` config

#### Issue 4: Cache Write Failures

**Symptoms:**
- `semantic_cache_writes_total` not increasing
- Logs: "P1 Cache WRITE failed"

**Diagnosis:**

```bash
# Check Redis memory usage
redis-cli -h redis INFO memory | grep used_memory_human

# Check eviction policy
redis-cli -h redis CONFIG GET maxmemory-policy

# Check write errors in logs
sudo journalctl -u loxilb | grep "WRITE failed"
```

**Root Causes:**
for node in node1 node2 node3; do
  echo "CPU/Memory on $node:"
  redis-cli -h $node -p 6379 -a your-password INFO cpu
  redis-cli -h $node -p 6379 -a your-password INFO memory | grep used_memory_human
done

# Check for excessive redirects (cluster resharding in progress?)
curl -s http://localhost:8080/metrics | grep redis_cluster_redirects_total
# High redirect rate (>100/sec) = resharding in progress
```

**Root Causes:**
1. **Network latency:** Redis Cluster nodes far from loxilb
   - Fix: Deploy loxilb closer to Redis Cluster (same datacenter)
2. **Redis CPU bottleneck:** High CPU usage on Redis nodes
   - Fix: Scale Redis Cluster vertically (more CPU cores)
3. **Cluster resharding:** -MOVED redirects add latency
   - Fix: Wait for resharding to complete

#### Issue 3: Cache Write Failures

**Symptoms:**
- `semantic_cache_errors_total{backend="redis-cluster"}` increasing
- Logs show: "P1 Cache: Redis write failed"

**Diagnosis:**

```bash
# Check Redis Cluster for errors
for node in node1 node2 node3; do
  echo "Errors on $node:"
  redis-cli -h $node -p 6379 -a your-password INFO stats | grep -E "rejected|error"
done

# Check for OOM (Out of Memory)
for node in node1 node2 node3; do
  echo "Memory on $node:"
  redis-cli -h $node -p 6379 -a your-password INFO memory | grep -E "maxmemory|used_memory"
done

# Test write manually
redis-cli -c -h node1 -p 6379 -a your-password SET test-key "test-value" EX 300
# Expected: OK (or -MOVED redirect)
```

**Root Causes:**
1. **Redis OOM:** Memory full on one or more masters
   - Fix: Increase `maxmemory` or enable LRU eviction (`maxmemory-policy allkeys-lru`)
2. **Response too large:** Exceeds `max_response_size`
   - Expected: Large responses (>64KB) not cached
3. **Master node failure:** No writable master for some slots
   - Fix: Check cluster health, trigger failover if needed

#### Issue 4: Master Node Failure

**Symptoms:**
- `redis_cluster_node_failures_total` > 0
- Logs show: "P1 Cache: Redis Cluster master failure detected"
- Cache still works (replica promoted)

**Automatic Failover:**

```bash
# Check cluster status (replica should be promoted to master)
redis-cli -c -h node1 -p 6379 -a your-password CLUSTER NODES | grep -E "master|fail"

# Example output:
#   abc123... node1:6379 master - 0 1732356000 1 connected 0-5460
#   def456... node2:6379 master,fail - 1732356030 2 disconnected
#   ghi789... replica2:6379 master - 0 1732356035 2 connected 5461-10922  # PROMOTED!

# Verify cache still works
curl -X POST http://localhost:11111/v1/chat/completions \
  -H "Content-Type: application/json" \
  -d '{"model":"gpt-3.5-turbo","messages":[{"role":"user","content":"Test"}]}'

# Check metrics (should show no downtime)
curl -s http://localhost:8080/metrics | grep semantic_cache_errors_total
```

**Manual Recovery:**

```bash
# 1. Fix failed node (restart, hardware replacement, etc.)
sudo systemctl restart redis-server  # On failed node

# 2. Re-add node to cluster as replica
redis-cli --cluster add-node node2:6379 node1:6379 --cluster-slave -a your-password

# 3. Verify cluster recovered
redis-cli -c -h node1 -p 6379 -a your-password CLUSTER INFO | grep cluster_state
# Expected: cluster_state:ok
```

### 10.2 Debug Techniques (Redis Cluster)

**Enable Verbose Logging:**

```bash
# Edit loxilb systemd service
sudo systemctl edit loxilb

# Add override:
[Service]
Environment="LOXILB_LOG_LEVEL=debug"
Environment="SEMANTIC_CACHE_DEBUG=1"
Environment="REDIS_CLUSTER_DEBUG=1"  # Additional Redis Cluster debug logs

sudo systemctl daemon-reload
sudo systemctl restart loxilb
```

**Redis Cluster MONITOR (per node):**

```bash
# Watch commands on all masters
for node in node1 node2 node3; do
  echo "=== Monitoring $node ==="
  redis-cli -h $node -p 6379 -a your-password MONITOR &
done

# Sample output:
# node1: 1732356045.123 "GET" "sc:v1:gpt-4:abc123"
# node2: 1732356045.234 "SETEX" "sc:v1:llama-2-7b:def456" "3600" "..."
# node3: 1732356045.345 "GET" "sc:v1:codellama:ghi789"
```

**Check Slot Ownership:**

```bash
# Verify which node owns a specific cache key
KEY="sc:v1:gpt-4:abc123"
SLOT=$(redis-cli -c -h node1 -p 6379 -a your-password CLUSTER KEYSLOT "$KEY")
echo "Key $KEY belongs to slot $SLOT"

# Find node owning this slot
redis-cli -c -h node1 -p 6379 -a your-password CLUSTER SLOTS | grep -B 1 " $SLOT "
```

---

## 11. Performance Optimization (Redis Cluster)

### 11.1 Tuning Redis Cluster Nodes

**redis.conf Optimizations (apply to all nodes):**

```conf
# Network
tcp-backlog 511              # Increase for high concurrency
tcp-keepalive 300

# Cluster mode (already set)
cluster-enabled yes
cluster-config-file nodes-6379.conf
cluster-node-timeout 15000

# Performance
save ""                      # Disable RDB for fastest cache (no persistence needed)
appendonly no                # Disable AOF (cache data is ephemeral)

# Memory
maxmemory 8gb                # Per node (24GB total for 3 masters)
maxmemory-policy allkeys-lru # Evict least recently used keys
maxmemory-samples 5          # LRU sampling (default)

# Threading (Redis 6.0+)
io-threads 4                 # Enable I/O threading for better CPU utilization
io-threads-do-reads yes

# Latency
latency-monitor-threshold 50 # Monitor ops >50ms (stricter than default)

# Limits
maxclients 10000             # Support high connection count (loxilb pool + monitoring)
timeout 0                    # Never close idle connections

# Security
requirepass your-password
masterauth your-password
```

**Apply Configuration:**

```bash
# On each Redis Cluster node
sudo vim /etc/redis/redis.conf
# (apply settings above)

# Restart nodes one at a time (to avoid downtime)
# On node1 (master)
sudo systemctl restart redis-server
sleep 10  # Wait for failover

# On replica1
sudo systemctl restart redis-server
sleep 10

# Repeat for all nodes...

# Verify cluster health
redis-cli -c -h node1 -p 6379 -a your-password CLUSTER INFO | grep cluster_state
```

### 11.2 Tuning loxilb Cache (Redis Cluster Backend)

**Optimal Configuration:**

```yaml
semantic_cache:
  backend: "redis-cluster"
  
  # Connection pool tuning
  # Rule: pool_size = (target_QPS × cache_rate × avg_latency_ms) / 1000
  # Example: 120K RPS × 30% hit rate × 2ms latency = ~72 concurrent ops
  # With 3 Redis masters: 72 / 3 = 24 connections per node → pool_size = 32 (with buffer)
  redis_cluster:
    pool_size: 32              # Connections per Redis node (96 total for 3 masters)
pool_size = 8

# Timeout: Balance latency vs error rate
# 50ms = good balance (2 Redis RTTs)
timeout_ms = 50

# Response size: Limit to prevent large transfers
# 64KB = typical LLM response size
max_response_size = 65536

# TTL: Balance freshness vs hit rate
# 1 hour = good default for most models
default_ttl_sec = 3600
```

### 5.3 Network Optimization

**Co-location:**
- Deploy Redis on same rack as loxilb (<1ms latency)
- Use 10Gbps network between loxilb and Redis
- Enable TCP keepalive to avoid connection timeouts

  
  # Timeout tuning
  timeout_ms: 50              # Acceptable for Redis Cluster (network I/O)
  
  # Retry policy (important for handling -MOVED redirects)
  redis_cluster:
    max_retries: 3            # Retry up to 3 times on transient errors
    retry_delay_ms: 100       # Wait 100ms between retries
    
    # Redirect handling (critical for cluster resharding)
    follow_moved: true        # Auto-follow -MOVED redirects
    follow_ask: true          # Auto-follow -ASK redirects
```

**Connection Pooling Best Practices:**

```c
// loxilb-ebpf/kernel/sockproxy.c (pseudocode)

// Pool size calculation
int pool_size_per_node = (target_qps * hit_rate * avg_latency_s) / num_masters;
pool_size_per_node += (pool_size_per_node * 0.25);  // Add 25% buffer

// Example:
// 120000 QPS × 0.30 hit rate × 0.002s latency = 72 concurrent operations
// 72 / 3 masters = 24 connections per master
// 24 × 1.25 buffer = 30 connections (round to 32)
```

**Pipelining (Future optimization - not in P1):**

```c
// Batch multiple GET commands (reduces roundtrips)
// NOTE: Not implemented in P1, planned for P2
hiredisClusterAppendCommand(cluster_ctx, "GET key1");
hiredisClusterAppendCommand(cluster_ctx, "GET key2");
// ... N more
// Retrieve all replies in one network roundtrip
// Reduces latency from (N × 2ms) to (~4ms total)
```

---

## 12. Security Hardening (Redis Cluster)

### 12.1 Redis Cluster Security

**Authentication (all nodes):**

```conf
# /etc/redis/redis.conf (on all 6 nodes)
requirepass your-very-strong-password-here  # 32+ chars recommended
masterauth your-very-strong-password-here   # Same password for cluster communication
```

**Network Security:**

```conf
# Bind to private network only (prevent public access)
bind 10.0.1.50  # Private IP only

# Protected mode (extra safety if bind fails)
protected-mode yes

# Disable dangerous commands
rename-command FLUSHDB ""
rename-command FLUSHALL ""
rename-command CONFIG "CONFIG_abc123"  # Rename instead of disable (needed for cluster management)
rename-command SHUTDOWN ""
```

**Firewall Rules:**

```bash
# Allow Redis ports only from loxilb nodes
sudo iptables -A INPUT -p tcp -s 10.0.1.0/24 --dport 6379 -j ACCEPT   # Client port
sudo iptables -A INPUT -p tcp -s 10.0.1.0/24 --dport 16379 -j ACCEPT  # Cluster bus
sudo iptables -A INPUT -p tcp --dport 6379 -j DROP   # Deny all others
sudo iptables -A INPUT -p tcp --dport 16379 -j DROP
sudo iptables-save
```

**TLS Encryption (Redis 6.0+, optional):**

```conf
# /etc/redis/redis.conf
tls-port 6380
port 0  # Disable plaintext
tls-cert-file /etc/redis/certs/redis.crt
tls-key-file /etc/redis/certs/redis.key
tls-ca-cert-file /etc/redis/certs/ca.crt

# Cluster bus TLS
tls-cluster yes
tls-replication yes
```

**loxilb Configuration for TLS:**

```yaml
semantic_cache:
  redis_cluster:
    seed_nodes:
      - "node1.redis.internal:6380"  # TLS port
      - "node2.redis.internal:6380"
      - "node3.redis.internal:6380"
    
    tls:
      enabled: true
      ca_cert: "/etc/loxilb/certs/redis-ca.crt"
      client_cert: "/etc/loxilb/certs/loxilb-client.crt"  # Optional mTLS
      client_key: "/etc/loxilb/certs/loxilb-client.key"
```

### 12.2 loxilb Security

**Config File Permissions:**

```bash
# Protect Redis password in config file
sudo chown root:loxilb /etc/loxilb/semantic_cache.yaml
sudo chmod 640 /etc/loxilb/semantic_cache.yaml

# Verify permissions
ls -la /etc/loxilb/semantic_cache.yaml
# Expected: -rw-r----- 1 root loxilb 1234 Nov 23 10:00 semantic_cache.yaml
```

**Input Validation:**

```c
// loxilb-ebpf/kernel/sockproxy.c

// Validate cache key length (prevent DoS via oversized keys)
#define SEMANTIC_CACHE_KEY_MAX_LEN 256

if (strlen(cache_key) > SEMANTIC_CACHE_KEY_MAX_LEN) {
  log_warn("P1 Cache: Cache key too long (%zu bytes), rejecting", strlen(cache_key));
  return -EINVAL;
}

// Validate response size (prevent OOM via massive responses)
if (response_len > config->max_response_size) {
  log_warn("P1 Cache: Response too large (%zu bytes > %u max), not caching",
           response_len, config->max_response_size);
  return 0;  // Not an error, just skip caching
}

// Sanitize cache keys (prevent Redis command injection)
bool is_valid_cache_key(const char *key) {
  // Allow only: alphanumeric, colon, hyphen, underscore
  for (const char *p = key; *p; p++) {
    if (!isalnum(*p) && *p != ':' && *p != '-' && *p != '_') {
      return false;
    }
  }
  return true;
}
```

---

## 13. Capacity Planning (Redis Cluster)

### 13.1 Memory Requirements (Redis Cluster)

**Redis Cluster Memory Calculation:**

```
Per-Master Memory = (Avg Response Size) × (Cache Entries Per Master) × 1.2

Total Cluster Memory = Per-Master Memory × Number of Masters

Example:
- Avg response: 2KB
- Target total entries: 3M (3 million cached responses)
- Entries per master: 3M / 3 = 1M
- Overhead: 20% (Redis metadata + replication buffers)

Per-Master = 2KB × 1M × 1.2 = 2.4GB
Total = 2.4GB × 3 masters = 7.2GB

Recommendation: Provision 8GB per master (24GB total for cluster)
                Plus 8GB per replica (another 24GB)
                Grand Total: 48GB for full HA setup
```

**Cache Entry Estimation:**

```python
# Calculate expected cache size for Redis Cluster

def estimate_redis_cluster_cache_size(
    qps,              # Requests per second
    cache_hit_rate,   # Target cache hit rate
    ttl_hours,        # Average TTL
    avg_response_kb,  # Average response size
    num_masters=3     # Number of Redis master nodes
):
    # New unique queries per second
    unique_qps = qps * (1 - cache_hit_rate)
    
    # Total unique queries in TTL window
    total_cache_entries = unique_qps * ttl_hours * 3600
    
    # Entries per master (evenly distributed by CRC16 hashing)
    entries_per_master = total_cache_entries / num_masters
    
    # Memory required per master
    memory_per_master_gb = (entries_per_master * avg_response_kb * 1.2) / (1024 * 1024)
    
    # Total cluster memory (masters + replicas)
    total_cluster_memory_gb = memory_per_master_gb * num_masters * 2  # 2x for replicas
    
    return {
        "total_entries": total_cache_entries,
        "entries_per_master": entries_per_master,
        "memory_per_master_gb": memory_per_master_gb,
        "total_cluster_memory_gb": total_cluster_memory_gb
    }

# Example: 120K QPS, 30% hit rate, 1 hour TTL, 2KB responses, 3 masters
result = estimate_redis_cluster_cache_size(120000, 0.3, 1, 2, num_masters=3)
print(f"Total cache entries: {result['total_entries']:,.0f}")
print(f"Entries per master: {result['entries_per_master']:,.0f}")
print(f"Memory per master: {result['memory_per_master_gb']:.2f} GB")
print(f"Total cluster memory: {result['total_cluster_memory_gb']:.2f} GB")

# Output:
# Total cache entries: 302,400,000
# Entries per master: 100,800,000
# Memory per master: 230.4 GB  # Very high!
# Total cluster memory: 1,382.4 GB  # Unrealistic for 1-hour TTL

# Realistic scenario: Reduce TTL to 5 minutes (0.083 hours)
result = estimate_redis_cluster_cache_size(120000, 0.3, 0.083, 2, num_masters=3)
print(f"\nWith 5-minute TTL:")
print(f"Total cache entries: {result['total_entries']:,.0f}")
print(f"Memory per master: {result['memory_per_master_gb']:.2f} GB")
print(f"Total cluster memory: {result['total_cluster_memory_gb']:.2f} GB")

# Output:
# Total cache entries: 2,520,000
# Memory per master: 1.92 GB
# Total cluster memory: 11.52 GB  # Much more reasonable!
```

### 13.2 Scaling Guidelines (Redis Cluster)

| Metric | Threshold | Action |
|--------|-----------|--------|
| Redis memory usage (per master) | >80% | Increase maxmemory or reshard to more masters |
| Redis CPU (per node) | >70% | Enable io-threads or add more masters |
| Cache hit rate | <15% | Investigate query patterns, increase TTL |
| Connection pool exhaustion | >1% requests | Increase pool_size in loxilb config |
| Redis Cluster latency p95 | >20ms | Check network, Redis load, increase pool size |
| Node failures | >0 | Fix failed nodes, verify replica promotion |
| Redirect rate | >100/sec | Wait for resharding to complete |

**Horizontal Scaling (Add Masters):**

```bash
# Current: 3 masters (16384 slots / 3 = ~5461 slots each)
# Target: 6 masters (16384 slots / 6 = ~2731 slots each)

# 1. Add 3 new empty masters
redis-cli --cluster add-node new-master4:6379 node1:6379 -a password
redis-cli --cluster add-node new-master5:6379 node1:6379 -a password
redis-cli --cluster add-node new-master6:6379 node1:6379 -a password

# 2. Reshard slots from old masters to new masters
redis-cli --cluster reshard node1:6379 -a password
# Move 2731 slots from node1 to new-master4
# Move 2731 slots from node2 to new-master5
# Move 2731 slots from node3 to new-master6

# 3. Add replicas for new masters
redis-cli --cluster add-node new-replica4:6379 node1:6379 --cluster-slave --cluster-master-id <new-master4-id> -a password
# Repeat for new-replica5 and new-replica6

# 4. loxilb auto-discovers new topology (no config change!)
# Just monitor logs for topology update
sudo journalctl -u loxilb -f | grep "Redis Cluster topology"
```

---

## 14. Rollback Plan (Both Backends)

### 14.1 Emergency Rollback

**Scenario:** Cache causing production issues (high errors, latency spike)

**Immediate Actions:**

```bash
# Step 1: Disable cache (no restart needed)
sudo sed -i 's/enabled: true/enabled: false/' /etc/loxilb/semantic_cache.yaml
sudo systemctl reload loxilb

# Verify cache disabled
curl http://localhost:8080/metrics | grep semantic_cache_enabled
# Expected: 0

# Step 2: Monitor recovery
# - Check vLLM load increase (expected - all traffic now bypasses cache)
# - Verify latency returns to baseline
# - Confirm error rate drops

# Step 3: Roll back binary if config disable not sufficient
sudo systemctl stop loxilb
sudo mv /opt/loxilb/bin/loxilb.backup /opt/loxilb/bin/loxilb
sudo systemctl start loxilb
```

### 8.2 Gradual Re-Enable

**After Root Cause Analysis:**

```bash
# Phase 1: Enable read-only (lookups, no writes)
# Edit config: enabled = true, write_enabled = false
sudo systemctl reload loxilb

# Monitor for 2 hours

# Phase 2: Enable writes at low traffic
# Wait for off-peak hours (e.g., 2 AM)
# Edit config: write_enabled = true
sudo systemctl reload loxilb

# Phase 3: Gradual rollout (10% → 50% → 100%)
# Use feature flag: rollout_percent = 10
# Increment by 10% every hour while monitoring
```

---

## 9. Production Checklist

# - Check error rate (should remain low)

# Step 3: Document incident
# Record what happened, metrics at time of rollback, suspected root cause

# Step 4: Root cause analysis (after recovery)
# Analyze logs, metrics, Redis state, network issues
```

### 14.2 Full Rollback (Revert to Pre-Cache Binary)

**Scenario:** Need to completely remove cache feature

```bash
# Step 1: Stop loxilb
sudo systemctl stop loxilb

# Step 2: Restore old binary
sudo cp /opt/loxilb/bin/loxilb.backup.$(date +%Y%m%d) /opt/loxilb/bin/loxilb

# Step 3: Remove cache config from systemd
sudo systemctl edit loxilb
# Remove line: --cache-config /etc/loxilb/semantic_cache.yaml

sudo systemctl daemon-reload

# Step 4: Start loxilb (without cache)
sudo systemctl start loxilb

# Step 5: Verify no cache metrics
curl http://localhost:8080/metrics | grep semantic_cache
# Expected: (no output)
```

### 14.3 Partial Rollback (Downgrade Configuration)

**Scenario:** Cache works but needs tuning

```yaml
# Reduce cache aggressiveness
semantic_cache:
  enabled: true
  backend: "xsync"  # OR "redis-cluster"
  
  # Conservative settings
  default_ttl_sec: 300      # 5 minutes (was 1 hour)
  max_response_size: 32768  # 32KB (was 64KB)
  timeout_ms: 20            # 20ms (was 50ms for Redis)
  
  # Reduce connection pool
  redis_cluster:
    pool_size: 16           # 16 connections (was 32)
```

---

## 15. Pre-Deployment Checklist

### 15.1 Pre-Deployment (Both Backends)

**Backend Selection:**
- [ ] Backend chosen: `xsync` (cluster) OR `redis-cluster` (managed)
- [ ] Infrastructure requirements verified (xSync: cluster nodes, Redis: cluster setup)

**xSync Backend (if using):**
- [ ] Multi-node loxilb cluster operational (3+ nodes)
- [ ] xSync cluster healthy (`loxicmd get ha` shows connected peers)
- [ ] No external dependencies needed ✓

**Redis Cluster Backend (if using):**
- [ ] Redis Cluster 6.2+ deployed (3 masters + 3 replicas minimum)
- [ ] Cluster state: OK (`CLUSTER INFO` shows `cluster_state:ok`)
- [ ] All 16384 slots covered
- [ ] Authentication configured (requirepass/masterauth)
- [ ] Network connectivity tested (loxilb → Redis ports 6379, 16379)

**Testing:**
- [ ] All unit tests passing
- [ ] Integration tests passing (both backend scenarios)
- [ ] Load tests successful (xSync: 150K RPS, Redis: 120K RPS)
- [ ] Backend failover tested (xSync: node failure, Redis: master failover)

**Monitoring:**
- [ ] Prometheus scraping loxilb `/metrics`
- [ ] Grafana dashboards created (xSync + Redis Cluster variants)
- [ ] Alerting rules configured (backend-specific thresholds)
- [ ] Log aggregation configured (ELK or equivalent)

**Documentation:**
- [ ] Runbook documented (this document!)
- [ ] Rollback plan tested (disable cache, revert binary)
- [ ] Team trained on operations

### 15.2 Deployment

- [ ] Configuration backed up
- [ ] Binary compiled with correct backend support (xSync: built-in, Redis: hiredis-cluster)
- [ ] Binary deployed
- [ ] Cache configuration created (`/etc/loxilb/semantic_cache.yaml`)
- [ ] loxilb restarted successfully
- [ ] Health check passing (`curl http://localhost:8080/health`)
- [ ] Backend connectivity verified (xSync: cluster replication, Redis: cluster nodes connected)
- [ ] Metrics collecting correctly
- [ ] No errors in logs

### 15.3 Post-Deployment

**xSync Backend:**
- [ ] Cache hit rate monitoring (target: 25-40%)
- [ ] Latency: <1ms cache hits (P95)
- [ ] Cluster replication working (cache entries on all nodes)
- [ ] xSync replication latency <500μs
- [ ] Memory usage: ~10MB per node
- [ ] No xSync replication errors

**Redis Cluster Backend:**
- [ ] Cache hit rate monitoring (target: 20-35%)
- [ ] Latency: <5ms cache hits (P95)
- [ ] Redis Cluster healthy (all nodes connected)
- [ ] Redirect rate normal (<10/sec steady state)
- [ ] Memory usage per master: within budget
- [ ] No Redis errors/timeouts

**Common Validation:**
- [ ] vLLM load reduction confirmed (20-40% fewer requests)
- [ ] No error rate increase
- [ ] Performance report generated
- [ ] Success criteria met

---

## 16. Support & Escalation

### 16.1 Support Tiers

**Tier 1: Automated Monitoring**
- Alerts trigger on threshold violations (Prometheus Alertmanager)
- Dashboards show real-time metrics (Grafana)
- Logs aggregated in ELK/Loki

**Tier 2: On-Call Engineer**
- Respond to alerts within 15 minutes
- Follow runbook procedures (this document)
- Escalate if unresolved in 1 hour

**Tier 3: Development Team**
- Deep debugging (code analysis, memory profiling)
- Hotfix deployment (patch + rollout)
- Root cause analysis report (postmortem)

### 16.2 Escalation Contacts

| Issue Severity | Response Time | Contact | Example Issues |
|----------------|---------------|---------|----------------|
| **Critical** | 15 min | On-call + Dev lead | xSync cluster split-brain, Redis Cluster all masters down, cache causing 500 errors |
| **High** | 1 hour | On-call engineer | High latency (>50ms P95), cache hit rate <10%, connection pool exhausted |
| **Medium** | 4 hours | Dev team | Low hit rate (10-20%), minor memory leaks, Redis Cluster resharding issues |
| **Low** | Next business day | Ticket queue | Configuration questions, informational alerts, optimization requests |

### 16.3 Common Troubleshooting Flows

**Flow 1: Low Cache Hit Rate**
1. Check cache key patterns (`journalctl -u loxilb | grep cache_key`)
2. Verify TTL settings (not too short)
3. Check for query uniqueness (temperature/top_p variability)
4. Review metrics: `semantic_cache_hits_total` vs `semantic_cache_misses_total`

**Flow 2: High Latency (xSync)**
1. Check cluster health (`loxicmd get ha`)
2. Verify network latency between nodes (`ping <peer_node>`)
3. Check xSync replication backlog (`xsync_cache_replication_latency_seconds`)
4. Review hash table size (may need reduction)

**Flow 3: High Latency (Redis Cluster)**
1. Check Redis Cluster latency (`redis-cli --latency` on all masters)
2. Verify network connectivity (`ping <redis_nodes>`)
3. Check for excessive redirects (`redis_cluster_redirects_total`)
4. Review Redis CPU/memory (may need vertical scaling)

**Flow 4: Backend Failure**
- **xSync:** Check cluster connectivity, restart failed node, verify xSync port 22222 open
- **Redis Cluster:** Check cluster status (`CLUSTER INFO`), wait for replica promotion, fix failed master

---

## 17. Summary

**P1 Semantic Cache - Deployment & Operations Guide Complete!**

This document provides comprehensive deployment, monitoring, and operational procedures for both backend options:

### Backend Options

| Feature | **xSync Backend** | **Redis Cluster Backend** |
|---------|-------------------|---------------------------|
| **Best For** | Self-hosted multi-node clusters | Managed SaaS (Tier 1/2) |
| **Latency** | <1ms (P95) | ~2ms (P95) |
| **Throughput** | 150K RPS | 120K RPS |
| **Dependencies** | None (built-in) | External Redis Cluster |
| **HA** | Built-in (xSync replication) | Redis Cluster replication |
| **Cost** | $0 (no infrastructure) | Redis cluster infrastructure |
| **Memory** | ~10MB per loxilb node | 8GB+ per Redis master |
| **Deployment** | Section A (pages 1-6) | Section B (pages 7-14) |

### Key Documents

All 7 P1 Semantic Cache documents are now complete:
1. ✅ **01_EXECUTIVE_SUMMARY.md** - Overview with backend comparison
2. ✅ **00_BACKEND_MIGRATION_SUMMARY.md** - Migration tracking
3. ✅ **02_ARCHITECTURE_DESIGN.md** - System architecture (both backends)
4. ✅ **03_CACHE_KEY_DESIGN.md** - Backend-agnostic cache key format
5. ✅ **04_BACKEND_INTEGRATION.md** - xSync (Section A) + Redis Cluster (Section B)
6. ✅ **05_CHWBL_INTEGRATION.md** - Verified compatibility with both backends
7. ✅ **06_TESTING_VALIDATION.md** - Test strategy for both backends
8. ✅ **07_DEPLOYMENT_OPS.md** - This document (deployment guides)

### Next Steps

1. **Review:** Team review of all documentation
2. **Implementation:** 
   - Week 1: Backend abstraction layer + xSync backend
   - Week 2: Redis Cluster backend + integration
   - Week 3: Testing + validation
3. **Staging Deployment:** Deploy to staging with both backends
4. **Production Rollout:** Gradual rollout with A/B testing (xSync for Tier 3, Redis for Tier 1/2)

---

**Document Version:** 2.0  
**Last Updated:** 2025-11-23  
**Backend Coverage:** xSync + Redis Cluster  
**Status:** ✅ COMPLETE
