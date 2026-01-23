# Manual Testing Guide: HOST + URL_PREFIX L7 Load Balancing

**Feature**: Path-based routing with Longest Prefix Match (LPM)
**Version**: P6
**Date**: 2025-11-30

---

## Test Environment Setup

### Prerequisites
```bash
# 1. loxilb-enterprise running with sockproxy enabled
# 2. Multiple backend services on different ports
# 3. curl or similar HTTP client
# 4. Optional: grpcurl for HTTP/2 testing
```

### Backend Services
```bash
# Backend A (User Service) - Port 8081
python3 -m http.server 8081

# Backend B (Order Service) - Port 8082
python3 -m http.server 8082

# Backend C (Default Service) - Port 8083
python3 -m http.server 8083
```

---

## Test Scenarios

### Test 1: Basic Prefix Routing
**Objective**: Verify different path prefixes route to different backends

**Configuration (REST API)**:
```bash
# Add load balancer rule for /v1/users → Backend A
curl -X POST http://localhost:11111/netlox/v1/config/loadbalancer \
  -H "Content-Type: application/json" \
  -d '{
    "serviceArguments": {
      "externalIP": "10.10.10.254",
      "port": 2020,
      "protocol": "tcp",
      "sel": 0,
      "mode": 4,
      "host": "10.10.10.254",
      "path_prefix": "/v1/users",
      "path_match_mode": "prefix"
    },
    "endpoints": [
      {"endpointIP": "31.31.31.1", "targetPort": 8080, "weight": 1}
    ]
  }'

# Add load balancer rule for /v1/orders → Backend B
curl -X POST http://localhost:11111/netlox/v1/config/loadbalancer \
  -H "Content-Type: application/json" \
  -d '{
    "serviceArguments": {
      "externalIP": "10.10.10.254",
      "port": 2020,
      "protocol": "tcp",
      "sel": 0,
      "mode": 4,
      "host": "10.10.10.254",
      "path_prefix": "/v1/orders",
      "path_match_mode": "prefix"
    },
    "endpoints": [
      {"endpointIP": "32.32.32.1", "targetPort": 8080, "weight": 1}
    ]
  }'
```

**Configuration (loxicmd)**:
```bash
# Add load balancer rule for /v1/users → Backend A
loxicmd create lb 10.10.10.254 --tcp=2020 --endpoints=31.31.31.1:8080 \
  --mode=fullproxy --host=10.10.10.254 \
  --path-prefix=/v1/users --path-match-mode=prefix

# Add load balancer rule for /v1/orders → Backend B
loxicmd create lb 10.10.10.254 --tcp=2020 --endpoints=32.32.32.1:8080 \
  --mode=fullproxy --host=10.10.10.254 \
  --path-prefix=/v1/orders --path-match-mode=prefix
```

**Test Execution**:
```bash
# Test 1.1: Request to /v1/users
curl -H "Host: 10.10.10.254" http://10.10.10.254:2020/v1/users
# Expected: Response from Backend A (port 8081)

# Test 1.2: Request to /v1/orders
curl -H "Host: 10.10.10.254" http://10.10.10.254:2020/v1/orders
# Expected: Response from Backend B (port 8082)

# Test 1.3: Request to /v1/users/profile (sub-path)
curl -H "Host: 10.10.10.254" http://10.10.10.254:2020/v1/users/profile
# Expected: Response from Backend A (matches /v1/users prefix)

# Test 1.4: Request to /v1/orders/12345 (sub-path)
curl -H "Host: 10.10.10.254" http://10.10.10.254:2020/v1/orders/12345
# Expected: Response from Backend B (matches /v1/orders prefix)
```

**Success Criteria**:
- ✅ `/v1/users*` routes to Backend A
- ✅ `/v1/orders*` routes to Backend B
- ✅ Sub-paths correctly match parent prefix

---

### Test 2: Longest Prefix Match (LPM) Behavior
**Objective**: Verify LPM selects most specific prefix

**Configuration (REST API)**:
```bash
# Add broader prefix /v1 → Backend C
curl -X POST http://localhost:11111/netlox/v1/config/loadbalancer \
  -H "Content-Type: application/json" \
  -d '{
    "serviceArguments": {
      "externalIP": "10.10.10.254",
      "port": 2020,
      "protocol": "tcp",
      "sel": 0,
      "mode": 4,
      "host": "10.10.10.254",
      "path_prefix": "/v1",
      "path_match_mode": "prefix"
    },
    "endpoints": [
      {"endpointIP": "33.33.33.1", "targetPort": 8080, "weight": 1}
    ]
  }'

# Keep existing /v1/users and /v1/orders rules
```

**Configuration (loxicmd)**:
```bash
# Add broader prefix /v1 → Backend C
loxicmd create lb 10.10.10.254 --tcp=2020 --endpoints=33.33.33.1:8080 \
  --mode=fullproxy --host=10.10.10.254 \
  --path-prefix=/v1 --path-match-mode=prefix

# Keep existing /v1/users and /v1/orders rules from Test 1
```

**Test Execution**:
```bash
# Test 2.1: Request to /v1/users/profile
curl -H "Host: 10.10.10.254" http://10.10.10.254:2020/v1/users/profile
# Expected: Backend A (longest match: /v1/users, not /v1)

# Test 2.2: Request to /v1/products (no specific rule)
curl -H "Host: 10.10.10.254" http://10.10.10.254:2020/v1/products
# Expected: Backend C (fallback to /v1)

# Test 2.3: Request to /v1/orders/recent
curl -H "Host: 10.10.10.254" http://10.10.10.254:2020/v1/orders/recent
# Expected: Backend B (longest match: /v1/orders)

# Test 2.4: Request to /v1/analytics
curl -H "Host: 10.10.10.254" http://10.10.10.254:2020/v1/analytics
# Expected: Backend C (fallback to /v1)
```

**Success Criteria**:
- ✅ Most specific prefix wins (LPM behavior)
- ✅ Fallback to broader prefix when no exact match
- ✅ Consistent routing for same path prefix

---

### Test 3: Root Path Fallback
**Objective**: Verify root "/" fallback behavior

**Configuration (REST API)**:
```bash
# Add root path rule → Backend C (catch-all)
curl -X POST http://localhost:11111/netlox/v1/config/loadbalancer \
  -H "Content-Type: application/json" \
  -d '{
    "serviceArguments": {
      "externalIP": "10.10.10.254",
      "port": 2020,
      "protocol": "tcp",
      "sel": 0,
      "mode": 4,
      "host": "10.10.10.254",
      "path_prefix": "/",
      "path_match_mode": "prefix"
    },
    "endpoints": [
      {"endpointIP": "33.33.33.1", "targetPort": 8080, "weight": 1}
    ]
  }'
```

**Configuration (loxicmd)**:
```bash
# Add root path rule → Backend C (catch-all)
loxicmd create lb 10.10.10.254 --tcp=2020 --endpoints=33.33.33.1:8080 \
  --mode=fullproxy --host=10.10.10.254 \
  --path-prefix=/ --path-match-mode=prefix
```

**Test Execution**:
```bash
# Test 3.1: Request to /unknown/path
curl -H "Host: 10.10.10.254" http://10.10.10.254:2020/unknown/path
# Expected: Backend C (fallback to root "/")

# Test 3.2: Request to /health
curl -H "Host: 10.10.10.254" http://10.10.10.254:2020/health
# Expected: Backend C (fallback to root "/")

# Test 3.3: Request to /v2/users (no /v2 rule)
curl -H "Host: 10.10.10.254" http://10.10.10.254:2020/v2/users
# Expected: Backend C (fallback to root "/")
```

**Success Criteria**:
- ✅ Unmatched paths route to root "/" backend
- ✅ Root "/" acts as catch-all
- ✅ No request is rejected due to missing path match

---

### Test 4: Hostname-Only Fallback (Backward Compatibility)
**Objective**: Verify backward compatibility with hostname-only routing

**Configuration (REST API)**:
```bash
# Add hostname-only rule (no path_prefix)
curl -X POST http://localhost:11111/netlox/v1/config/loadbalancer \
  -H "Content-Type: application/json" \
  -d '{
    "serviceArguments": {
      "externalIP": "10.10.10.254",
      "port": 2020,
      "protocol": "tcp",
      "sel": 0,
      "mode": 4,
      "host": "10.10.10.254",
      "path_match_mode": "disabled"
    },
    "endpoints": [
      {"endpointIP": "33.33.33.1", "targetPort": 8080, "weight": 1}
    ]
  }'
```

**Configuration (loxicmd)**:
```bash
# Add hostname-only rule (no path_prefix)
loxicmd create lb 10.10.10.254 --tcp=2020 --endpoints=33.33.33.1:8080 \
  --mode=fullproxy --host=10.10.10.254 \
  --path-match-mode=disabled

# Note: --path-match-mode=disabled is the default, so it can be omitted:
loxicmd create lb 10.10.10.254 --tcp=2020 --endpoints=33.33.33.1:8080 \
  --mode=fullproxy --host=10.10.10.254
```

**Test Execution**:
```bash
# Test 4.1: Request to any path on 10.10.10.254
curl -H "Host: 10.10.10.254" http://10.10.10.254:2020/any/path/here
# Expected: Backend C (hostname-only routing)

# Test 4.2: Request to root on 10.10.10.254
curl -H "Host: 10.10.10.254" http://10.10.10.254:2020/
# Expected: Backend C (hostname-only routing)

# Test 4.3: Different path on same hostname
curl -H "Host: 10.10.10.254" http://10.10.10.254:2020/different/path
# Expected: Backend C (hostname-only routing)
```

**Success Criteria**:
- ✅ Hostname-only rules ignore path
- ✅ All paths on same hostname route to same backend
- ✅ Backward compatibility maintained

---

### Test 5: Path Match Mode: Exact
**Objective**: Verify exact path matching (not prefix)

**Configuration (REST API)**:
```bash
# Add exact match rule for /api/v1/status
curl -X POST http://localhost:11111/netlox/v1/config/loadbalancer \
  -H "Content-Type: application/json" \
  -d '{
    "serviceArguments": {
      "externalIP": "10.10.10.254",
      "port": 2020,
      "protocol": "tcp",
      "sel": 0,
      "mode": 4,
      "host": "10.10.10.254",
      "path_prefix": "/api/v1/status",
      "path_match_mode": "exact"
    },
    "endpoints": [
      {"endpointIP": "31.31.31.1", "targetPort": 8080, "weight": 1}
    ]
  }'
```

**Configuration (loxicmd)**:
```bash
# Add exact match rule for /api/v1/status
loxicmd create lb 10.10.10.254 --tcp=2020 --endpoints=31.31.31.1:8080 \
  --mode=fullproxy --host=10.10.10.254 \
  --path-prefix=/api/v1/status --path-match-mode=exact
```

**Test Execution**:
```bash
# Test 5.1: Exact path match
curl -H "Host: 10.10.10.254" http://10.10.10.254:2020/api/v1/status
# Expected: Backend A (exact match)

# Test 5.2: Sub-path should NOT match
curl -H "Host: 10.10.10.254" http://10.10.10.254:2020/api/v1/status/detail
# Expected: NOT Backend A (no exact match, should fallback)

# Test 5.3: Partial path should NOT match
curl -H "Host: 10.10.10.254" http://10.10.10.254:2020/api/v1
# Expected: NOT Backend A (no exact match, should fallback)
```

**Success Criteria**:
- ✅ Exact match only routes to configured backend
- ✅ Sub-paths do NOT match exact rules
- ✅ Prefix rules and exact rules coexist correctly

---

### Test 6: HTTP/2 Path Routing
**Objective**: Verify path routing works with HTTP/2 (gRPC)

**Prerequisites**:
```bash
# Install grpcurl if not available
# brew install grpcurl (macOS)
# apt-get install grpcurl (Linux)
```

**Configuration (REST API)**:
```bash
# Add HTTPS/HTTP2 load balancer rule
curl -X POST http://localhost:11111/netlox/v1/config/loadbalancer \
  -H "Content-Type: application/json" \
  -d '{
    "serviceArguments": {
      "externalIP": "10.10.10.254",
      "port": 8443,
      "protocol": "tcp",
      "sel": 0,
      "mode": 4,
      "host": "grpc.example.com",
      "path_prefix": "/v1.UserService",
      "path_match_mode": "prefix"
    },
    "endpoints": [
      {"endpointIP": "127.0.0.1", "targetPort": 9081, "weight": 1}
    ]
  }'
```

**Configuration (loxicmd)**:
```bash
# Add HTTPS/HTTP2 load balancer rule
loxicmd create lb 10.10.10.254 --tcp=8443 --endpoints=127.0.0.1:9081 \
  --mode=fullproxy --host=grpc.example.com \
  --path-prefix=/v1.UserService --path-match-mode=prefix
```

**Test Execution**:
```bash
# Test 6.1: HTTP/2 request with path routing
curl -v --http2 -H "Host: grpc.example.com" https://10.0.0.100:8443/v1.UserService/GetUser
# Expected: Routes to Backend A based on path

# Test 6.2: gRPC request (if gRPC server available)
grpcurl -H "Host: grpc.example.com" -plaintext 10.0.0.100:8443 v1.UserService/GetUser
# Expected: Routes to correct backend based on service path
```

**Success Criteria**:
- ✅ HTTP/2 requests route based on `:path` pseudo-header
- ✅ gRPC service paths correctly matched
- ✅ Same LPM logic applies to HTTP/2

---

### Test 7: Load Distribution Across Multiple Endpoints
**Objective**: Verify path routing works with multiple endpoints

**Configuration (REST API)**:
```bash
# Add multiple endpoints for /v1/users
curl -X POST http://localhost:11111/netlox/v1/config/loadbalancer \
  -H "Content-Type: application/json" \
  -d '{
    "serviceArguments": {
      "externalIP": "10.10.10.254",
      "port": 2020,
      "protocol": "tcp",
      "sel": 0,
      "mode": 4,
      "host": "10.10.10.254",
      "path_prefix": "/v1/users",
      "path_match_mode": "prefix"
    },
    "endpoints": [
      {"endpointIP": "31.31.31.1", "targetPort": 8080, "weight": 1},
      {"endpointIP": "32.32.32.1", "targetPort": 8080, "weight": 1},
      {"endpointIP": "33.33.33.1", "targetPort": 8080, "weight": 1}
    ]
  }'
```

**Configuration (loxicmd)**:
```bash
# Add multiple endpoints for /v1/users
loxicmd create lb 10.10.10.254 --tcp=2020 \
  --endpoints=31.31.31.1:8080,32.32.32.1:8080,33.33.33.1:8080 \
  --mode=fullproxy --host=10.10.10.254 \
  --path-prefix=/v1/users --path-match-mode=prefix
```

**Test Execution**:
```bash
# Test 7.1: Multiple requests to same path
for i in {1..10}; do
  curl -H "Host: 10.10.10.254" http://10.10.10.254:2020/v1/users
done
# Expected: Requests distributed across all 3 backends

# Test 7.2: Check distribution balance
curl -H "Host: 10.10.10.254" http://10.10.10.254:2020/v1/users | grep -o "port [0-9]*"
# Expected: Roughly equal distribution (may vary based on load balancing algorithm)
```

**Success Criteria**:
- ✅ Requests distributed across all endpoints
- ✅ Path matching happens before endpoint selection
- ✅ Load balancing algorithm respects weights

---

### Test 8: Edge Cases and Error Handling

**Test 8.1: Very Long Paths**
```bash
# Generate 300-character path (exceeds 256-byte buffer)
LONG_PATH=$(python3 -c "print('/v1/' + 'a' * 290)")
curl -H "Host: 10.10.10.254" http://10.10.10.254:2020$LONG_PATH
# Expected: Path truncated to 256 bytes, still routes correctly
```

**Test 8.2: Special Characters in Path**
```bash
# Test URL encoding
curl -H "Host: 10.10.10.254" http://10.10.10.254:2020/v1/users/%7Bid%7D
# Expected: Routes to /v1/users backend (URL decoded)

# Test query parameters
curl -H "Host: 10.10.10.254" http://10.10.10.254:2020/v1/users?id=123
# Expected: Routes to /v1/users backend (query params ignored)
```

**Test 8.3: Missing Host Header**
```bash
curl http://10.10.10.254:2020/v1/users
# Expected: Connection refused or default backend (no host match)
```

**Test 8.4: Empty Path**
```bash
curl -H "Host: 10.10.10.254" http://10.10.10.254:2020
# Expected: Routes to root "/" backend or hostname-only backend
```

**Success Criteria**:
- ✅ Long paths truncated safely without crash
- ✅ Special characters handled correctly
- ✅ Missing headers handled gracefully
- ✅ Edge cases don't cause service disruption

---

### Test 8.5: Selective Deletion of Path-Based Rules
**Objective**: Verify ability to delete specific path rules when multiple rules share VIP:Port:Protocol

**Setup**:
```bash
# Create multiple path-based rules on same VIP:Port:Protocol
loxicmd create lb 10.10.10.254 --tcp=2020 --endpoints=192.168.1.10:8080 \
  --mode=fullproxy --host=10.10.10.254 \
  --path-prefix=/v1/users --path-match-mode=prefix

loxicmd create lb 10.10.10.254 --tcp=2020 --endpoints=192.168.1.20:8080 \
  --mode=fullproxy --host=10.10.10.254 \
  --path-prefix=/v1/orders --path-match-mode=prefix

loxicmd create lb 10.10.10.254 --tcp=2020 --endpoints=192.168.1.30:8080 \
  --mode=fullproxy --host=10.10.10.254 \
  --path-prefix=/v1 --path-match-mode=prefix

# Verify all 3 rules exist
loxicmd get lb | grep "10.10.10.254.*2020"
```

**Test Execution**:
```bash
# Test 8.5.1: Delete ONLY /v1/users rule (selective deletion)
loxicmd delete lb 10.10.10.254 --tcp=2020 --host=10.10.10.254 \
  --path-prefix=/v1/users --path-match-mode=prefix

# Verify /v1/users deleted, others remain
loxicmd get lb | grep "10.10.10.254.*2020"
# Expected: Only /v1/orders and /v1 rules remain

# Test 8.5.2: Test routing after selective deletion
curl -H "Host: 10.10.10.254" http://10.10.10.254:2020/v1/users
# Expected: Routes to /v1 backend (192.168.1.30) - fallback to broader prefix

curl -H "Host: 10.10.10.254" http://10.10.10.254:2020/v1/orders
# Expected: Routes to /v1/orders backend (192.168.1.20) - still exists

# Test 8.5.3: Delete using REST API with query parameters
curl -X DELETE "http://localhost:11111/netlox/v1/config/loadbalancer/hosturl/10.10.10.254/externalipaddress/10.10.10.254/port/2020/protocol/tcp?path_prefix=/v1/orders&path_match_mode=prefix"

# Verify only /v1 remains
loxicmd get lb | grep "10.10.10.254.*2020"
# Expected: Only /v1 rule remains

# Test 8.5.4: Delete all remaining rules (bulk deletion)
loxicmd delete lb 10.10.10.254 --tcp=2020

# Verify all deleted
loxicmd get lb | grep "10.10.10.254.*2020"
# Expected: No results
```

**Success Criteria**:
- ✅ Selective deletion removes only specified path rule
- ✅ Other rules with same VIP:Port:Protocol remain intact
- ✅ Routing continues to work with remaining rules
- ✅ Bulk deletion (without path params) removes all rules
- ✅ Both REST API and loxicmd support selective deletion

---

## Performance Testing

### Test 9: Latency Measurement
**Objective**: Verify LPM doesn't add excessive latency

**Test Execution**:
```bash
# Baseline: Hostname-only routing
ab -n 1000 -c 10 -H "Host: 10.10.10.254" http://10.10.10.254:2020/

# Path-based routing (depth 2)
ab -n 1000 -c 10 -H "Host: 10.10.10.254" http://10.10.10.254:2020/v1/users

# Path-based routing (depth 3)
ab -n 1000 -c 10 -H "Host: 10.10.10.254" http://10.10.10.254:2020/v1/users/profile
```

**Success Criteria**:
- ✅ Latency increase < 100 µs vs hostname-only
- ✅ p95 latency < 1 ms
- ✅ No performance degradation under load

---

### Test 10: Memory Leak Check
**Objective**: Verify no memory leaks during rule creation

**Test Execution**:
```bash
# Monitor loxilb memory before test
ps aux | grep loxilb

# Create 1000 rules with different path prefixes
for i in {1..1000}; do
  curl -X POST http://localhost:11111/netlox/v1/config/loadbalancer \
    -H "Content-Type: application/json" \
    -d "{
      \"serviceArguments\": {
        \"externalIP\": \"10.0.0.100\",
        \"port\": $((8000 + i)),
        \"protocol\": \"tcp\",
        \"mode\": \"fullproxy\",
        \"path\": \"10.10.10.254\",
        \"path_prefix\": \"/test/$i\",
        \"path_match_mode\": \"prefix\"
      },
      \"endpoints\": [{\"endpointIP\": \"127.0.0.1\", \"targetPort\": 8081}]
    }"
done

# Monitor memory after test
ps aux | grep loxilb

# Delete all rules (REST API)
for i in {1..1000}; do
  curl -X DELETE "http://localhost:11111/netlox/v1/config/loadbalancer/10.0.0.100:$((8000 + i)):tcp"
done

# Delete all rules (loxicmd)
for i in {1..1000}; do
  loxicmd delete lb 10.0.0.100 --tcp=$((8000 + i))
done

# Check memory returns to baseline
```

**Success Criteria**:
- ✅ Memory growth < 1 MB per 1000 rules (after CGO fix)
- ✅ Memory released after rule deletion
- ✅ No continuous memory growth over time

---

## Validation Checklist

### Functional Tests
- [ ] Test 1: Basic prefix routing works
- [ ] Test 2: LPM selects longest matching prefix
- [ ] Test 3: Root "/" fallback works
- [ ] Test 4: Hostname-only backward compatibility
- [ ] Test 5: Exact match mode works correctly
- [ ] Test 6: HTTP/2 path routing works
- [ ] Test 7: Load distribution with path routing
- [ ] Test 8: Edge cases handled gracefully

### Performance Tests
- [ ] Test 9: Latency within acceptable range (< 100 µs overhead)
- [ ] Test 10: No memory leaks detected

### Integration Tests
- [ ] Works with existing loxilb features (NAT, firewall, etc.)
- [ ] Survives loxilb restart (persistent configuration)
- [ ] Metrics/monitoring show correct path routing stats

---

## Troubleshooting

### Issue: Request not routing to expected backend
**Debug Steps**:
```bash
# Check loxilb logs
tail -f /var/log/loxilb.log | grep -i "proxy\|path\|lpm"

# Verify rule configuration (REST API)
curl http://localhost:11111/netlox/v1/config/loadbalancer

# Verify rule configuration (loxicmd)
loxicmd get lb

# Get specific rule details
loxicmd get lb -o wide

# Test with verbose curl
curl -v -H "Host: 10.10.10.254" http://10.10.10.254:2020/v1/users
```

### Issue: HTTP/2 requests failing
**Debug Steps**:
```bash
# Check TLS/HTTP2 negotiation
openssl s_client -connect 10.0.0.100:8443 -alpn h2

# Verify HTTP/2 support
curl -v --http2 https://10.0.0.100:8443/
```

### Issue: Memory growing over time
**Debug Steps**:
```bash
# Monitor memory usage
watch -n 1 'ps aux | grep loxilb'

# Check for CGO memory leak fix
grep -A 1 "C.CString(w.PathPrefix)" pkg/loxinet/dpebpf_linux.go
# Should see: defer C.free(unsafe.Pointer(pathPrefixStr))
```

---

## Test Report Template

```markdown
## Test Execution Report

**Date**: YYYY-MM-DD
**Tester**: [Name]
**Environment**: [Production/Staging/Dev]

### Test Results Summary
- Total Tests: 10
- Passed: ___
- Failed: ___
- Skipped: ___

### Failed Tests Details
| Test ID | Description | Expected | Actual | Notes |
|---------|-------------|----------|--------|-------|
| Test X.Y | ... | ... | ... | ... |

### Performance Metrics
| Metric | Value | Target | Status |
|--------|-------|--------|--------|
| p50 Latency | ___ µs | < 50 µs | ✅/❌ |
| p95 Latency | ___ µs | < 100 µs | ✅/❌ |
| Memory Usage | ___ MB | < 100 MB | ✅/❌ |

### Recommendations
- [Any issues found]
- [Performance improvements needed]
- [Production readiness assessment]
```

---

## Appendix A: loxicmd Command Reference

### Create Load Balancer Rules

**Basic Syntax**:
```bash
loxicmd create lb <ExternalIP> --<protocol>=<port> --endpoints=<IP:Port>[,<IP:Port>...] \
  [--mode=<mode>] [--host=<hostname>] \
  [--path-prefix=<path>] [--path-match-mode=<disabled|prefix|exact>]
```

**Examples**:
```bash
# 1. Hostname-only routing (backward compatible)
loxicmd create lb 10.10.10.254 --tcp=2020 --endpoints=31.31.31.1:8080 \
  --mode=fullproxy --host=10.10.10.254

# 2. Path prefix routing
loxicmd create lb 10.10.10.254 --tcp=2020 --endpoints=31.31.31.1:8080 \
  --mode=fullproxy --host=10.10.10.254 \
  --path-prefix=/v1/users --path-match-mode=prefix

# 3. Exact path matching
loxicmd create lb 10.10.10.254 --tcp=2020 --endpoints=31.31.31.1:8080 \
  --mode=fullproxy --host=10.10.10.254 \
  --path-prefix=/api/status --path-match-mode=exact

# 4. Root path catch-all
loxicmd create lb 10.10.10.254 --tcp=2020 --endpoints=31.31.31.1:8080 \
  --mode=fullproxy --host=10.10.10.254 \
  --path-prefix=/ --path-match-mode=prefix

# 5. Multiple endpoints with weights
loxicmd create lb 10.10.10.254 --tcp=2020 \
  --endpoints=31.31.31.1:8080:2,32.32.32.1:8080:1 \
  --mode=fullproxy --host=10.10.10.254 \
  --path-prefix=/v1/users --path-match-mode=prefix
```

### View Load Balancer Rules

```bash
# List all load balancer rules
loxicmd get lb

# View with detailed output
loxicmd get lb -o wide

# View specific rule (if filtering supported)
loxicmd get lb | grep "10.10.10.254"
```

### Delete Load Balancer Rules

```bash
# Delete by ExternalIP:Port:Protocol
loxicmd delete lb 10.10.10.254 --tcp=2020

# Delete specific rule with host (if required)
loxicmd delete lb 10.10.10.254 --tcp=2020 --host=10.10.10.254
```

### Parameter Reference

| Parameter | Description | Values | Required |
|-----------|-------------|--------|----------|
| `<ExternalIP>` | Virtual IP address | IPv4/IPv6 | ✅ Yes |
| `--tcp=<port>` | TCP port | 1-65535 | ✅ Yes (or --udp) |
| `--udp=<port>` | UDP port | 1-65535 | ✅ Yes (or --tcp) |
| `--endpoints` | Backend endpoints | `IP:Port[:Weight]` | ✅ Yes |
| `--mode` | Proxy mode | `fullproxy`, `onearm`, `default` | ❌ No (default: onearm) |
| `--host` | HTTP Host header | Hostname/IP | ❌ No |
| `--path-prefix` | URL path prefix | `/path` | ❌ No |
| `--path-match-mode` | Path matching mode | `disabled`, `prefix`, `exact` | ❌ No (default: disabled) |
| `--sel` | Load balancing algorithm | `0`=RR, `1`=Hash, `2`=LC | ❌ No (default: 0) |

---

## Appendix B: REST API vs loxicmd Comparison

### Creating a Path-Based Load Balancer Rule

**REST API**:
```bash
curl -X POST http://localhost:11111/netlox/v1/config/loadbalancer \
  -H "Content-Type: application/json" \
  -d '{
    "serviceArguments": {
      "externalIP": "10.10.10.254",
      "port": 2020,
      "protocol": "tcp",
      "sel": 0,
      "mode": 4,
      "host": "10.10.10.254",
      "path_prefix": "/v1/users",
      "path_match_mode": "prefix"
    },
    "endpoints": [
      {"endpointIP": "31.31.31.1", "targetPort": 8080, "weight": 1}
    ]
  }'
```

**loxicmd Equivalent**:
```bash
loxicmd create lb 10.10.10.254 --tcp=2020 --endpoints=31.31.31.1:8080 \
  --mode=fullproxy --host=10.10.10.254 \
  --path-prefix=/v1/users --path-match-mode=prefix
```

### Viewing Load Balancer Rules

**REST API**:
```bash
curl http://localhost:11111/netlox/v1/config/loadbalancer | jq .
```

**loxicmd Equivalent**:
```bash
loxicmd get lb -o wide
```

### Deleting a Load Balancer Rule

**REST API**:
```bash
# Delete all rules for VIP:Port:Protocol (including all path-based rules)
curl -X DELETE http://localhost:11111/netlox/v1/config/loadbalancer/hosturl/any/externalipaddress/10.10.10.254/port/2020/protocol/tcp

# Delete SPECIFIC path-based rule only
curl -X DELETE "http://localhost:11111/netlox/v1/config/loadbalancer/hosturl/10.10.10.254/externalipaddress/10.10.10.254/port/2020/protocol/tcp?path_prefix=/v1/users&path_match_mode=prefix"
```

**loxicmd Equivalent**:
```bash
# Delete all rules for VIP:Port:Protocol (including all path-based rules)
loxicmd delete lb 10.10.10.254 --tcp=2020

# Delete SPECIFIC path-based rule only
loxicmd delete lb 10.10.10.254 --tcp=2020 --host=10.10.10.254 \
  --path-prefix=/v1/users --path-match-mode=prefix
```

**Important**: When multiple rules share the same VIP:Port:Protocol but have different path prefixes:
- Without `--path-prefix`: Deletes ALL rules matching VIP:Port:Protocol
- With `--path-prefix` and `--path-match-mode`: Deletes ONLY the specific path-based rule

---

## Appendix C: Quick Reference

### Path Match Modes
| Mode | Behavior | Example |
|------|----------|---------|
| `disabled` | Hostname-only routing (backward compat) | All paths → same backend |
| `prefix` | LPM prefix matching | `/v1/users*` → Backend A |
| `exact` | Exact path match only | `/api/status` → Backend A (not `/api/status/detail`) |

### Expected Routing Behavior
```
Configuration:
  /v1/users → Backend A
  /v1 → Backend B
  / → Backend C
  10.10.10.254 (no path) → Backend D

Request Routing:
  /v1/users/profile → Backend A (longest match)
  /v1/orders → Backend B (fallback to /v1)
  /v2/data → Backend C (fallback to /)
  [any path] on 10.10.10.254 → Backend D (hostname-only)
```

---

**END OF MANUAL TEST GUIDE**

---

## Appendix D: Complete Workflow Examples

### Example 1: Multi-Tier API Gateway Setup

**Scenario**: Route different API versions and services to different backends

**Using loxicmd**:
```bash
# Setup API Gateway on 10.10.10.254:8080

# Route /v1/users to User Service backend
loxicmd create lb 10.10.10.254 --tcp=8080 --endpoints=192.168.1.10:8080 \
  --mode=fullproxy --host=10.10.10.254 \
  --path-prefix=/v1/users --path-match-mode=prefix

# Route /v1/orders to Order Service backend
loxicmd create lb 10.10.10.254 --tcp=8080 --endpoints=192.168.1.20:8080 \
  --mode=fullproxy --host=10.10.10.254 \
  --path-prefix=/v1/orders --path-match-mode=prefix

# Route /v2 to new version backends (with multiple endpoints)
loxicmd create lb 10.10.10.254 --tcp=8080 \
  --endpoints=192.168.1.30:8080,192.168.1.31:8080,192.168.1.32:8080 \
  --mode=fullproxy --host=10.10.10.254 \
  --path-prefix=/v2 --path-match-mode=prefix

# Catch-all for legacy routes
loxicmd create lb 10.10.10.254 --tcp=8080 --endpoints=192.168.1.100:8080 \
  --mode=fullproxy --host=10.10.10.254 \
  --path-prefix=/ --path-match-mode=prefix

# Verify configuration
loxicmd get lb -o wide

# ⚠️ SELECTIVE DELETION: Remove ONLY the /v1/users rule (keep others)
loxicmd delete lb 10.10.10.254 --tcp=8080 --host=10.10.10.254 \
  --path-prefix=/v1/users --path-match-mode=prefix

# ⚠️ BULK DELETION: Remove ALL rules for this VIP:Port
loxicmd delete lb 10.10.10.254 --tcp=8080
```

**Using REST API**:
```bash
# Route /v1/users to User Service backend
curl -X POST http://localhost:11111/netlox/v1/config/loadbalancer \
  -H "Content-Type: application/json" -d '{
    "serviceArguments": {
      "externalIP": "10.10.10.254", "port": 8080, "protocol": "tcp",
      "mode": 4, "host": "10.10.10.254",
      "path_prefix": "/v1/users", "path_match_mode": "prefix"
    },
    "endpoints": [{"endpointIP": "192.168.1.10", "targetPort": 8080, "weight": 1}]
  }'

# Route /v1/orders to Order Service backend
curl -X POST http://localhost:11111/netlox/v1/config/loadbalancer \
  -H "Content-Type: application/json" -d '{
    "serviceArguments": {
      "externalIP": "10.10.10.254", "port": 8080, "protocol": "tcp",
      "mode": 4, "host": "10.10.10.254",
      "path_prefix": "/v1/orders", "path_match_mode": "prefix"
    },
    "endpoints": [{"endpointIP": "192.168.1.20", "targetPort": 8080, "weight": 1}]
  }'

# Route /v2 with load balancing across 3 backends
curl -X POST http://localhost:11111/netlox/v1/config/loadbalancer \
  -H "Content-Type: application/json" -d '{
    "serviceArguments": {
      "externalIP": "10.10.10.254", "port": 8080, "protocol": "tcp",
      "mode": 4, "host": "10.10.10.254",
      "path_prefix": "/v2", "path_match_mode": "prefix"
    },
    "endpoints": [
      {"endpointIP": "192.168.1.30", "targetPort": 8080, "weight": 1},
      {"endpointIP": "192.168.1.31", "targetPort": 8080, "weight": 1},
      {"endpointIP": "192.168.1.32", "targetPort": 8080, "weight": 1}
    ]
  }'

# Catch-all for legacy routes
curl -X POST http://localhost:11111/netlox/v1/config/loadbalancer \
  -H "Content-Type: application/json" -d '{
    "serviceArguments": {
      "externalIP": "10.10.10.254", "port": 8080, "protocol": "tcp",
      "mode": 4, "host": "10.10.10.254",
      "path_prefix": "/", "path_match_mode": "prefix"
    },
    "endpoints": [{"endpointIP": "192.168.1.100", "targetPort": 8080, "weight": 1}]
  }'

# Verify configuration
curl http://localhost:11111/netlox/v1/config/loadbalancer | jq .
```

**Testing**:
```bash
# Test /v1/users routing
curl -H "Host: 10.10.10.254" http://10.10.10.254:8080/v1/users/profile
# Expected: 192.168.1.10 (User Service)

# Test /v1/orders routing
curl -H "Host: 10.10.10.254" http://10.10.10.254:8080/v1/orders/12345
# Expected: 192.168.1.20 (Order Service)

# Test /v2 routing (load balanced)
for i in {1..6}; do
  curl -H "Host: 10.10.10.254" http://10.10.10.254:8080/v2/data
done
# Expected: Distributed across 192.168.1.30/31/32

# Test catch-all routing
curl -H "Host: 10.10.10.254" http://10.10.10.254:8080/legacy/endpoint
# Expected: 192.168.1.100 (Legacy backend)
```

---

### Example 2: Microservices Mesh with Exact Matching

**Scenario**: Different microservices with exact path endpoints

**Using loxicmd**:
```bash
# Health check endpoint (exact match)
loxicmd create lb 10.10.10.254 --tcp=9090 --endpoints=192.168.2.1:8080 \
  --mode=fullproxy --host=services.internal \
  --path-prefix=/health --path-match-mode=exact

# Metrics endpoint (exact match)
loxicmd create lb 10.10.10.254 --tcp=9090 --endpoints=192.168.2.2:8080 \
  --mode=fullproxy --host=services.internal \
  --path-prefix=/metrics --path-match-mode=exact

# Ready check endpoint (exact match)
loxicmd create lb 10.10.10.254 --tcp=9090 --endpoints=192.168.2.3:8080 \
  --mode=fullproxy --host=services.internal \
  --path-prefix=/ready --path-match-mode=exact

# All other paths go to main service
loxicmd create lb 10.10.10.254 --tcp=9090 --endpoints=192.168.2.100:8080 \
  --mode=fullproxy --host=services.internal \
  --path-prefix=/ --path-match-mode=prefix
```

**Using REST API**:
```bash
# Health check endpoint
curl -X POST http://localhost:11111/netlox/v1/config/loadbalancer \
  -H "Content-Type: application/json" -d '{
    "serviceArguments": {
      "externalIP": "10.10.10.254", "port": 9090, "protocol": "tcp",
      "mode": 4, "host": "services.internal",
      "path_prefix": "/health", "path_match_mode": "exact"
    },
    "endpoints": [{"endpointIP": "192.168.2.1", "targetPort": 8080}]
  }'

# Metrics endpoint
curl -X POST http://localhost:11111/netlox/v1/config/loadbalancer \
  -H "Content-Type: application/json" -d '{
    "serviceArguments": {
      "externalIP": "10.10.10.254", "port": 9090, "protocol": "tcp",
      "mode": 4, "host": "services.internal",
      "path_prefix": "/metrics", "path_match_mode": "exact"
    },
    "endpoints": [{"endpointIP": "192.168.2.2", "targetPort": 8080}]
  }'

# Ready check endpoint
curl -X POST http://localhost:11111/netlox/v1/config/loadbalancer \
  -H "Content-Type: application/json" -d '{
    "serviceArguments": {
      "externalIP": "10.10.10.254", "port": 9090, "protocol": "tcp",
      "mode": 4, "host": "services.internal",
      "path_prefix": "/ready", "path_match_mode": "exact"
    },
    "endpoints": [{"endpointIP": "192.168.2.3", "targetPort": 8080}]
  }'

# Catch-all
curl -X POST http://localhost:11111/netlox/v1/config/loadbalancer \
  -H "Content-Type: application/json" -d '{
    "serviceArguments": {
      "externalIP": "10.10.10.254", "port": 9090, "protocol": "tcp",
      "mode": 4, "host": "services.internal",
      "path_prefix": "/", "path_match_mode": "prefix"
    },
    "endpoints": [{"endpointIP": "192.168.2.100", "targetPort": 8080}]
  }'
```

**Testing**:
```bash
# Exact match - should route to health backend
curl -H "Host: services.internal" http://10.10.10.254:9090/health
# Expected: 192.168.2.1

# Exact match - should NOT match (sub-path)
curl -H "Host: services.internal" http://10.10.10.254:9090/health/detail
# Expected: 192.168.2.100 (catch-all, not health backend)

# Exact match - metrics
curl -H "Host: services.internal" http://10.10.10.254:9090/metrics
# Expected: 192.168.2.2

# Other paths
curl -H "Host: services.internal" http://10.10.10.254:9090/api/v1/data
# Expected: 192.168.2.100 (catch-all)
```

---

### Example 3: Gradual Migration Pattern

**Scenario**: Migrating from old API to new API gradually

**Using loxicmd**:
```bash
# New v2 implementation (higher priority - longer prefix)
loxicmd create lb 10.10.10.254 --tcp=443 --endpoints=10.0.1.10:443 \
  --mode=fullproxy --host=api.company.com \
  --path-prefix=/api/v2 --path-match-mode=prefix

# Specific v1 endpoints being migrated
loxicmd create lb 10.10.10.254 --tcp=443 --endpoints=10.0.1.20:443 \
  --mode=fullproxy --host=api.company.com \
  --path-prefix=/api/v1/users --path-match-mode=prefix

loxicmd create lb 10.10.10.254 --tcp=443 --endpoints=10.0.1.21:443 \
  --mode=fullproxy --host=api.company.com \
  --path-prefix=/api/v1/orders --path-match-mode=prefix

# Old v1 catch-all (for unmigrated endpoints)
loxicmd create lb 10.10.10.254 --tcp=443 --endpoints=10.0.0.100:443 \
  --mode=fullproxy --host=api.company.com \
  --path-prefix=/api/v1 --path-match-mode=prefix

# Legacy root catch-all
loxicmd create lb 10.10.10.254 --tcp=443 --endpoints=10.0.0.50:443 \
  --mode=fullproxy --host=api.company.com \
  --path-prefix=/ --path-match-mode=prefix
```

**Cleanup After Migration**:
```bash
# Remove old backends once migration is complete
loxicmd delete lb 10.10.10.254 --tcp=443  # May need host/path filtering
# Then recreate only new rules
```

---

**END OF MANUAL TEST GUIDE**
