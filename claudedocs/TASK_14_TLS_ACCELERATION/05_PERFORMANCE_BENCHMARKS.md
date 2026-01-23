# Performance Benchmarking Specifications

**Purpose**: Comprehensive testing framework for TLS 1.3 acceleration
**Scope**: Separate benchmarks for Passthrough vs Termination modes
**Tools**: wrk, ab, vegeta, eBPF tracing, Prometheus

---

## Benchmark Categories

### **Part A: TLS Passthrough Benchmarks (Pure L4 Forwarding)**

These tests validate eBPF sockmap acceleration for encrypted data forwarding.

---

#### Test A1: Passthrough Latency (HTTPS→HTTPS, No mTLS)

**Scenario**: TLS passthrough without client certificates (backend handles TLS)

```bash
#!/bin/bash
# test_passthrough_latency_basic.sh

echo "=== TLS Passthrough Latency Test (No mTLS) ==="

# Setup: Backend with TLS
docker run -d --name backend-tls \
  -v $PWD/cicd/certs/backend:/certs \
  -e TLS_CERT=/certs/server.crt \
  -e TLS_KEY=/certs/server.key \
  -p 8443:443 \
  nginx:alpine

# Configure loxilb passthrough (NO certificates at loxilb!)
curl -X POST http://localhost:11111/config/loadbalancer \
  -d '{
    "serviceArguments": {
      "externalIP": "20.20.20.1",
      "port": 443,
      "protocol": "tcp",
      "mode": "passthrough"
    },
    "endpoints": [{"endpointIP": "127.0.0.1", "targetPort": 8443}]
  }'

sleep 2

# Test passthrough latency
wrk -t1 -c1 -d60s --latency \
  --cacert cicd/certs/backend/ca.crt \
  https://20.20.20.1:443/ > passthrough_results.txt

P50=$(grep "50%" passthrough_results.txt | awk '{print $2}')
P99=$(grep "99%" passthrough_results.txt | awk '{print $2}')

echo "p50 latency: $P50"
echo "p99 latency: $P99"

# Expected: <5μs for p50
if [ $(echo "$P50 < 5000" | bc) -eq 1 ]; then
  echo "✓ Passthrough p50 latency target met (<5μs)"
else
  echo "✗ Passthrough latency above target"
  exit 1
fi

docker stop backend-tls && docker rm backend-tls
```

**Expected Results:**

| Metric | Target | Validation |
|--------|--------|------------|
| p50 latency | <5 μs | ✅ |
| p99 latency | <10 μs | ✅ |
| p99.9 latency | <20 μs | ✅ |

---

#### Test A2: Passthrough with End-to-End mTLS

**Scenario**: mTLS between client and backend (loxilb does NOT verify)

```bash
#!/bin/bash
# test_passthrough_e2e_mtls.sh

echo "=== TLS Passthrough with End-to-End mTLS ==="

# Setup: Backend requiring client certificates
docker run -d --name backend-mtls \
  -v $PWD/cicd/certs/backend:/certs \
  -e TLS_CERT=/certs/server.crt \
  -e TLS_KEY=/certs/server.key \
  -e TLS_CLIENT_CA=/certs/client_ca.crt \
  -e TLS_CLIENT_VERIFY=required \
  -p 8443:443 \
  nginx:alpine

# Configure loxilb passthrough (NO clientCA at loxilb!)
curl -X POST http://localhost:11111/config/loadbalancer \
  -d '{
    "serviceArguments": {
      "externalIP": "20.20.20.1",
      "port": 443,
      "protocol": "tcp",
      "mode": "passthrough"
    },
    "endpoints": [{"endpointIP": "127.0.0.1", "targetPort": 8443}]
  }'

sleep 2

# Test 1: Client WITH valid certificate (should succeed)
echo "Test 1: Valid client certificate"
HTTP_CODE=$(curl -s -o /dev/null -w "%{http_code}" \
  --cert cicd/certs/client/client.crt \
  --key cicd/certs/client/client.key \
  --cacert cicd/certs/backend/ca.crt \
  https://20.20.20.1:443/)

if [ "$HTTP_CODE" = "200" ]; then
  echo "✓ End-to-end mTLS successful"
else
  echo "✗ End-to-end mTLS failed (HTTP $HTTP_CODE)"
  exit 1
fi

# Test 2: Client WITHOUT certificate (should fail at backend)
echo "Test 2: No client certificate (should be rejected by backend)"
HTTP_CODE=$(curl -s -o /dev/null -w "%{http_code}" \
  --cacert cicd/certs/backend/ca.crt \
  https://20.20.20.1:443/)

if [ "$HTTP_CODE" = "400" ] || [ "$HTTP_CODE" = "403" ]; then
  echo "✓ Backend correctly rejected connection without client cert"
else
  echo "✗ Backend should have rejected connection"
  exit 1
fi

docker stop backend-mtls && docker rm backend-mtls
```

**Key Validation:** loxilb should NOT participate in certificate verification!

---

### **Part B: TLS Termination Benchmarks (L7 Decryption)**

These tests validate TLS termination, mTLS verification at loxilb, and io_uring optimization.

---

#### Test B1: Termination Latency (HTTPS→HTTP)

**Scenario**: TLS termination at loxilb, plaintext to backend

```bash
#!/bin/bash
# test_latency_single_tls_passthrough.sh

echo "=== TLS 1.3 Passthrough Latency Test (Single TLS) ==="

# Baseline: User space decrypt/re-encrypt
echo "Baseline: User space TLS termination + re-encryption"
./loxilb-ebpf/common/sockproxy \
  --no-tls13-passthrough \
  --no-uring &
PROXY_PID=$!
sleep 3

wrk -t1 -c1 -d60s --latency \
  --script cicd/tls13/latency.lua \
  https://localhost:443/ > baseline_single_tls.txt

BASELINE_P99=$(grep "99%" baseline_single_tls.txt | awk '{print $2}')
kill $PROXY_PID
sleep 2

# With TLS 1.3 passthrough
echo "With TLS 1.3 passthrough enabled"
./loxilb-ebpf/common/sockproxy \
  --tls13-passthrough \
  --no-uring &
PROXY_PID=$!
sleep 3

wrk -t1 -c1 -d60s --latency \
  --script cicd/tls13/latency.lua \
  https://localhost:443/ > passthrough_single_tls.txt

PASSTHROUGH_P99=$(grep "99%" passthrough_single_tls.txt | awk '{print $2}')
kill $PROXY_PID

# Calculate improvement
echo "Baseline p99: $BASELINE_P99"
echo "Passthrough p99: $PASSTHROUGH_P99"

```bash
#!/bin/bash
# test_termination_latency_basic.sh

echo "=== TLS Termination Latency Test (HTTPS→HTTP) ==="

# Setup: HTTP-only backend
docker run -d --name backend-http \
  -p 8080:80 \
  nginx:alpine

# Configure loxilb termination (requires certificates!)
curl -X POST http://localhost:11111/config/loadbalancer \
  -d '{
    "serviceArguments": {
      "externalIP": "20.20.20.1",
      "port": 443,
      "protocol": "https",
      "mode": "termination",
      "tls": {
        "certPath": "/etc/loxilb/certs/server.crt",
        "keyPath": "/etc/loxilb/certs/server.key"
      }
    },
    "endpoints": [{"endpointIP": "127.0.0.1", "targetPort": 8080, "protocol": "http"}]
  }'

sleep 2

# Test termination latency
wrk -t4 -c100 -d60s --latency \
  --cacert /etc/loxilb/certs/ca.crt \
  https://20.20.20.1:443/ > termination_results.txt

P50=$(grep "50%" termination_results.txt | awk '{print $2}')
P99=$(grep "99%" termination_results.txt | awk '{print $2}')

echo "p50 latency: $P50"
echo "p99 latency: $P99"

# Expected: ~220μs (decryption overhead)
if [ $(echo "$P50 < 250000" | bc) -eq 1 ]; then
  echo "✓ Termination latency within expected range"
else
  echo "⚠ Termination latency higher than expected"
fi

docker stop backend-http && docker rm backend-http
```

**Expected Results:**

| Metric | Target | Notes |
|--------|--------|-------|
| p50 latency | ~220 μs | Includes SSL_accept + decrypt overhead |
| p99 latency | ~300 μs | |
| Throughput | 50K req/s | Limited by OpenSSL crypto |

---

#### Test B2: Termination with mTLS Verification

**Scenario**: loxilb verifies client certificates

```bash
#!/bin/bash
# test_termination_mtls.sh

echo "=== TLS Termination with mTLS Verification ==="

# Setup: HTTP backend
docker run -d --name backend-http -p 8080:80 nginx:alpine

# Configure loxilb termination with mTLS
curl -X POST http://localhost:11111/config/loadbalancer \
  -d '{
    "serviceArguments": {
      "externalIP": "20.20.20.1",
      "port": 443,
      "protocol": "https",
      "mode": "termination",
      "tls": {
        "certPath": "/etc/loxilb/certs/server.crt",
        "keyPath": "/etc/loxilb/certs/server.key",
        "clientCA": "/etc/loxilb/certs/client_ca.crt",
        "verifyClient": "required"
      }
    },
    "endpoints": [{"endpointIP": "127.0.0.1", "targetPort": 8080}]
  }'

sleep 2

# Test 1: Valid client certificate (should succeed)
echo "Test 1: Valid client certificate"
HTTP_CODE=$(curl -s -o /dev/null -w "%{http_code}" \
  --cert cicd/certs/client/client.crt \
  --key cicd/certs/client/client.key \
  --cacert /etc/loxilb/certs/ca.crt \
  https://20.20.20.1:443/)

if [ "$HTTP_CODE" = "200" ]; then
  echo "✓ mTLS verification successful at loxilb"
else
  echo "✗ mTLS verification failed (HTTP $HTTP_CODE)"
  exit 1
fi

# Test 2: Invalid client certificate (should be rejected by loxilb)
echo "Test 2: Invalid client certificate"
HTTP_CODE=$(curl -s -o /dev/null -w "%{http_code}" \
  --cert cicd/certs/invalid/client.crt \
  --key cicd/certs/invalid/client.key \
  --cacert /etc/loxilb/certs/ca.crt \
  https://20.20.20.1:443/)

if [ "$HTTP_CODE" = "403" ]; then
  echo "✓ loxilb correctly rejected invalid client cert"
else
  echo "✗ loxilb should have rejected connection"
  exit 1
fi

# Test 3: No client certificate (should be rejected by loxilb)
echo "Test 3: No client certificate"
HTTP_CODE=$(curl -s -o /dev/null -w "%{http_code}" \
  --cacert /etc/loxilb/certs/ca.crt \
  https://20.20.20.1:443/)

if [ "$HTTP_CODE" = "403" ]; then
  echo "✓ loxilb correctly rejected connection without client cert"
else
  echo "✗ loxilb should have rejected connection"
  exit 1
fi

docker stop backend-http && docker rm backend-http
```

**Key Validation:** loxilb MUST verify client certificates in termination mode!

---

#### Test B3: io_uring Optimization for Termination

**Scenario**: Compare termination with/without io_uring

```bash
#!/bin/bash
# test_termination_io_uring.sh

echo "=== io_uring Optimization for TLS Termination ==="

# Setup backend
docker run -d --name backend-http -p 8080:80 nginx:alpine

# Test 1: Baseline (no io_uring)
curl -X POST http://localhost:11111/config/loadbalancer \
  -d '{"mode": "termination", "optimization": "none", ...}'

wrk -t4 -c100 -d60s https://20.20.20.1:443/ > baseline.txt
BASELINE_RPS=$(grep "Requests/sec" baseline.txt | awk '{print $2}')

# Test 2: With io_uring
curl -X POST http://localhost:11111/config/loadbalancer \
  -d '{"mode": "termination", "optimization": "io_uring", ...}'

wrk -t4 -c100 -d60s https://20.20.20.1:443/ > io_uring.txt
URING_RPS=$(grep "Requests/sec" io_uring.txt | awk '{print $2}')

IMPROVEMENT=$(echo "scale=2; $URING_RPS / $BASELINE_RPS" | bc)
echo "Baseline: ${BASELINE_RPS} req/s"
echo "io_uring: ${URING_RPS} req/s"
echo "Improvement: ${IMPROVEMENT}x"

# Expected: 2x improvement
if [ $(echo "$IMPROVEMENT > 1.8" | bc) -eq 1 ]; then
  echo "✓ io_uring throughput target met (>1.8x)"
else
  echo "✗ io_uring improvement below target"
  exit 1
fi

docker stop backend-http && docker rm backend-http
```

**Expected Results:**

| Metric | Baseline | With io_uring | Improvement |
|--------|----------|--------------|-------------|
| Throughput | 50K req/s | 100K req/s | 2x |
| CPU usage | 80% | 60% | 25% reduction |
| Context switches | 200K/s | 100K/s | 50% reduction |

---

### **Comparison Matrix**

| Test | Mode | mTLS | Latency (p50) | Throughput | CPU |
|------|------|------|--------------|------------|-----|
| A1 | Passthrough | No | 3 μs | 500K req/s | 15% |
| A2 | Passthrough | Yes (at backend) | 3 μs | 500K req/s | 15% |
| B1 | Termination | No | 220 μs | 50K req/s | 80% |
| B2 | Termination | Yes (at loxilb) | 225 μs | 48K req/s | 82% |
| B3 | Termination + io_uring | No | 205 μs | 100K req/s | 60% |

---

**Status**: 🟢 Test specifications complete
**Dependencies**: Backend docker images, certificate generation scripts
fi
```

**Expected Results:**

| Metric | Baseline | Passthrough | Improvement | Target |
|--------|----------|-------------|-------------|--------|
| Throughput | 50K req/s | 500K req/s | 10x | >8x |
| CPU usage | 80% | 20% | 75% reduction | >70% |

---

### Category 3: CPU & Memory Benchmarks

**Goal**: Validate resource efficiency.

#### Test 3.1: CPU Usage Profiling

```bash
#!/bin/bash
# test_cpu_usage.sh

echo "=== CPU Usage Profiling ==="

# Start proxy with perf monitoring
./loxilb-ebpf/common/sockproxy --tls13-passthrough &
PROXY_PID=$!
sleep 3

# Record CPU usage
perf stat -p $PROXY_PID -e cycles,instructions,cache-misses \
  -I 1000 &
PERF_PID=$!

# Generate load
wrk -t8 -c200 -d120s https://localhost:443/ &
WRK_PID=$!

# Monitor CPU with top
top -b -n 120 -d 1 -p $PROXY_PID | \
  awk '/sockproxy/ {print $9}' > cpu_usage.txt

wait $WRK_PID
kill $PERF_PID
kill $PROXY_PID

# Calculate average CPU
AVG_CPU=$(awk '{sum+=$1; count++} END {print sum/count}' cpu_usage.txt)
echo "Average CPU usage: ${AVG_CPU}%"

if [ $(echo "$AVG_CPU < 30" | bc) -eq 1 ]; then
  echo "✓ CPU usage target met (<30%)"
else
  echo "⚠ CPU usage above target"
fi
```

**Expected CPU Breakdown:**

| Component | Baseline | With Acceleration | Target |
|-----------|----------|------------------|--------|
| TLS decrypt/encrypt | 60% | 5% (kTLS/eBPF) | <10% |
| memcpy operations | 15% | 5% (io_uring) | <8% |
| HTTP parsing | 10% | 10% (unchanged) | <15% |
| eBPF overhead | 0% | 3% (kernel processing) | <5% |
| **Total** | 80% | 23% | <30% |

---

#### Test 3.2: Memory Usage Profiling

```bash
#!/bin/bash
# test_memory_usage.sh

echo "=== Memory Usage Profiling ==="

# Start proxy
./loxilb-ebpf/common/sockproxy --tls13-passthrough --uring &
PROXY_PID=$!
sleep 3

# Baseline memory
BASELINE_MEM=$(ps -p $PROXY_PID -o rss= | awk '{print $1}')
echo "Baseline memory: $((BASELINE_MEM / 1024)) MB"

# Generate 100K sessions
echo "Creating 100K TLS sessions..."
for i in {1..100000}; do
  (curl -s -o /dev/null https://localhost:443/ &)
  if [ $((i % 1000)) -eq 0 ]; then
    echo "Sessions created: $i"
  fi
done

wait

# Measure memory after load
LOADED_MEM=$(ps -p $PROXY_PID -o rss= | awk '{print $1}')
echo "Memory after 100K sessions: $((LOADED_MEM / 1024)) MB"

# Calculate overhead per session
OVERHEAD_KB=$(( (LOADED_MEM - BASELINE_MEM) / 100 ))
echo "Memory overhead per session: ${OVERHEAD_KB} KB"

if [ $OVERHEAD_KB -lt 30 ]; then
  echo "✓ Memory overhead target met (<30KB per session)"
else
  echo "⚠ Memory overhead above target"
fi

kill $PROXY_PID
```

**Expected Results:**

| Metric | Target | Actual | Status |
|--------|--------|--------|--------|
| Base memory | <100 MB | - | - |
| Per-session overhead | <30 KB | - | - |
| io_uring buffer pool | ~8 MB | - | - |
| BPF map memory | ~10 MB | - | - |
| Total (100K sessions) | <130 MB | - | - |

---

### Category 4: Stability & Soak Testing

**Goal**: Validate long-term stability.

#### Test 4.1: 72-Hour Soak Test

```bash
#!/bin/bash
# test_soak_72h.sh

echo "=== 72-Hour Soak Test ==="

# Start proxy with all acceleration features
./loxilb-ebpf/common/sockproxy \
  --tls13-passthrough \
  --uring \
  --mtls-mode optional &
PROXY_PID=$!

# Start monitoring
./cicd/monitoring/collect_metrics.sh $PROXY_PID &
MONITOR_PID=$!

# Generate continuous load (50% capacity)
for i in {1..72}; do
  echo "Hour $i of 72..."

  # Varying load pattern
  wrk -t4 -c100 -d3600s https://localhost:443/ &
  WRK_PID=$!

  # Check for memory leaks every hour
  CURRENT_MEM=$(ps -p $PROXY_PID -o rss= | awk '{print $1}')
  echo "Memory at hour $i: $((CURRENT_MEM / 1024)) MB"

  # Check for crashes
  if ! ps -p $PROXY_PID > /dev/null; then
    echo "✗ Proxy crashed at hour $i"
    exit 1
  fi

  wait $WRK_PID
done

kill $MONITOR_PID
kill $PROXY_PID

# Analyze results
echo "Analyzing 72-hour metrics..."
python3 cicd/analysis/analyze_soak_test.py

echo "✅ 72-hour soak test complete"
```

**Validation Criteria:**

- ✅ No crashes or restarts
- ✅ Memory stable (±5% variance)
- ✅ Latency stable (p99 ±10%)
- ✅ No connection leaks
- ✅ No BPF map growth beyond expected

---

### Category 5: Comparison Benchmarks

**Goal**: Compare with industry standards.

#### Test 5.1: Comparison with Nginx + kTLS

```bash
#!/bin/bash
# test_comparison_nginx.sh

echo "=== Comparison: loxilb vs Nginx+kTLS ==="

# Test Nginx with kTLS
echo "Testing Nginx with kTLS..."
# (Nginx configuration with ssl_conf_command Options KTLS)
wrk -t8 -c200 -d60s https://nginx-server:443/ > nginx_ktls.txt
NGINX_RPS=$(grep "Requests/sec" nginx_ktls.txt | awk '{print $2}')

# Test loxilb with TLS 1.3 acceleration
echo "Testing loxilb with TLS 1.3 acceleration..."
wrk -t8 -c200 -d60s https://loxilb-server:443/ > loxilb_tls13.txt
LOXILB_RPS=$(grep "Requests/sec" loxilb_tls13.txt | awk '{print $2}')

# Compare
echo "Nginx+kTLS: ${NGINX_RPS} req/s"
echo "loxilb+TLS13: ${LOXILB_RPS} req/s"
RATIO=$(echo "scale=2; $LOXILB_RPS / $NGINX_RPS" | bc)
echo "Ratio: ${RATIO}x"
```

**Expected Comparison:**

| Solution | Throughput | Latency p99 | CPU Usage | Comments |
|----------|-----------|-------------|-----------|----------|
| Nginx + kTLS (TLS 1.2) | 300K req/s | 50 μs | 40% | Industry standard |
| HAProxy + kTLS | 250K req/s | 60 μs | 45% | Popular LB |
| **loxilb + TLS 1.3 passthrough** | **500K req/s** | **8 μs** | **20%** | Our solution |
| **loxilb + io_uring** | **100K req/s** | **410 μs** | **40%** | TLS termination |

---

## Summary Dashboard

**Create Grafana dashboard with these panels:**

```yaml
grafana_dashboard:
  panels:
    - title: "Latency Distribution"
      metrics:
        - tls13_passthrough_latency_p50
        - tls13_passthrough_latency_p99
        - tls13_passthrough_latency_p999

    - title: "Throughput Comparison"
      metrics:
        - baseline_requests_per_second
        - passthrough_requests_per_second
        - uring_requests_per_second

    - title: "Resource Usage"
      metrics:
        - cpu_usage_percent
        - memory_usage_mb
        - ebpf_map_memory_kb

    - title: "Fast Path Efficiency"
      metrics:
        - tls13_passthrough_redirects_total
        - tls13_passthrough_fallbacks_total
        - uring_zero_copy_hits_total
```

---

## Acceptance Criteria

All tests must pass before production deployment:

| Category | Test | Target | Status |
|----------|------|--------|--------|
| Latency | TLS passthrough p99 | <10 μs | ⏳ Pending |
| Latency | io_uring improvement | >8% | ⏳ Pending |
| Throughput | Passthrough req/s | >400K | ⏳ Pending |
| CPU | Usage under load | <30% | ⏳ Pending |
| Memory | Per-session overhead | <30 KB | ⏳ Pending |
| Stability | 72-hour soak test | No crashes | ⏳ Pending |
| Comparison | vs Nginx+kTLS | >1.5x | ⏳ Pending |

---

**Status**: 🟢 Ready for Execution
**Next**: Run benchmarks and collect results
