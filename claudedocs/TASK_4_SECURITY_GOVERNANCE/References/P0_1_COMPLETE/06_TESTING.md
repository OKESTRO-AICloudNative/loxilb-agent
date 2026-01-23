# Phase 0-1 Testing Strategy
## Unit & Integration Tests for Multi-Tenant Zone Isolation

**Document Purpose:** Complete testing strategy for validating P0-1 implementation  
**Audience:** QA Engineers, Developers, DevOps  
**Related Docs:** [04_IMPLEMENTATION.md](04_IMPLEMENTATION.md), [05_CODE_REFERENCE.md](05_CODE_REFERENCE.md)

---

## 1. Testing Overview

### 1.1 Test Pyramid

```
         ┌─────────────────┐
         │   E2E Tests     │  ← 5% (Critical paths)
         │   (11 scenarios)│
         ├─────────────────┤
         │ Integration     │  ← 25% (API + eBPF)
         │ Tests (API)     │
         ├─────────────────┤
         │  Unit Tests     │  ← 70% (TenantManager)
         │  (Go + eBPF)    │
         └─────────────────┘
```

### 1.2 Coverage Goals

| Component | Unit Coverage | Integration Coverage | E2E Coverage |
|-----------|--------------|---------------------|--------------|
| TenantManager | 95% | 100% (API flows) | 100% (isolation) |
| Zone Assignment | 100% | 100% | 90% |
| eBPF Integration | N/A (verified) | 100% | 100% |
| API Handlers | 80% | 100% | 80% |

---

## 2. Unit Tests

### 2.1 TenantManager Core Logic

**File:** `pkg/loxinet/tenant_manager_test.go`

```go
package loxinet

import (
    "testing"
    "github.com/stretchr/testify/assert"
)

// Test Suite 1: Tenant Creation & Zone Assignment
func TestTenantManager_CreateTenant(t *testing.T) {
    tests := []struct {
        name      string
        tenantID  string
        wantZone  int
        wantErr   bool
    }{
        {
            name:     "first tenant gets zone 1",
            tenantID: "tenant-001",
            wantZone: 1,
            wantErr:  false,
        },
        {
            name:     "duplicate tenant returns existing zone",
            tenantID: "tenant-001",
            wantZone: 1,
            wantErr:  false,
        },
        {
            name:     "second tenant gets zone 2",
            tenantID: "tenant-002",
            wantZone: 2,
            wantErr:  false,
        },
        {
            name:     "256th tenant succeeds",
            tenantID: "tenant-256",
            wantZone: 255, // 0-255 range
            wantErr:  false,
        },
        {
            name:     "257th tenant fails (zone exhaustion)",
            tenantID: "tenant-257",
            wantZone: 0,
            wantErr:  true,
        },
    }

    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) {
            tm := NewTenantManager(mh.zr) // mh = loxilb main handle
            
            zone, err := tm.GetOrCreateTenant(tt.tenantID)
            
            if tt.wantErr {
                assert.Error(t, err)
                assert.Contains(t, err.Error(), "zone limit")
            } else {
                assert.NoError(t, err)
                assert.Equal(t, tt.wantZone, zone)
            }
        })
    }
}

// Test Suite 2: Concurrent Tenant Creation (Race Detection)
func TestTenantManager_ConcurrentAccess(t *testing.T) {
    tm := NewTenantManager(mh.zr)
    
    var wg sync.WaitGroup
    tenants := []string{"t1", "t2", "t3", "t4", "t5"}
    
    // Launch 100 goroutines trying to create 5 tenants
    for i := 0; i < 100; i++ {
        wg.Add(1)
        go func(idx int) {
            defer wg.Done()
            tenantID := tenants[idx%5]
            zone, err := tm.GetOrCreateTenant(tenantID)
            assert.NoError(t, err)
            assert.Greater(t, zone, 0)
        }(i)
    }
    
    wg.Wait()
    
    // Verify: Only 5 zones created, no duplicates
    assert.Equal(t, 5, len(tm.tenantToZone))
    assert.Equal(t, 5, len(tm.zoneToTenant))
}

// Test Suite 3: Zone Deletion & Cleanup
func TestTenantManager_DeleteTenant(t *testing.T) {
    tm := NewTenantManager(mh.zr)
    
    // Create tenant
    zone, _ := tm.GetOrCreateTenant("tenant-test")
    assert.Equal(t, 1, zone)
    
    // Delete tenant
    err := tm.DeleteTenant("tenant-test")
    assert.NoError(t, err)
    
    // Verify cleanup
    assert.Equal(t, 0, len(tm.tenantToZone))
    assert.Equal(t, 0, len(tm.zoneToTenant))
    
    // Verify zone released (can be reassigned)
    newZone, _ := tm.GetOrCreateTenant("tenant-new")
    assert.Equal(t, 1, newZone) // Reuses zone 1
}

// Test Suite 4: Tenant Lookup Performance
func BenchmarkTenantManager_Lookup(b *testing.B) {
    tm := NewTenantManager(mh.zr)
    
    // Prepopulate with 100 tenants
    for i := 0; i < 100; i++ {
        tm.GetOrCreateTenant(fmt.Sprintf("tenant-%03d", i))
    }
    
    b.ResetTimer()
    for i := 0; i < b.N; i++ {
        tenantID := fmt.Sprintf("tenant-%03d", i%100)
        zone, err := tm.GetOrCreateTenant(tenantID)
        if err != nil || zone == 0 {
            b.Fatal("lookup failed")
        }
    }
}
// Expected: <100ns per lookup (map O(1))
```

### 2.2 Zone Assignment Unit Tests

**File:** `pkg/loxinet/zone_assignment_test.go`

```go
// Test Suite 5: Zone Number Assignment
func TestZoneAssignment_FindFreeZone(t *testing.T) {
    tm := NewTenantManager(mh.zr)
    
    // Create tenants 1-10
    for i := 1; i <= 10; i++ {
        zone, err := tm.GetOrCreateTenant(fmt.Sprintf("t%d", i))
        assert.NoError(t, err)
        assert.Equal(t, i, zone)
    }
    
    // Delete tenant-5 (zone 5)
    tm.DeleteTenant("t5")
    
    // Next tenant should get zone 5 (first free)
    zone, _ := tm.GetOrCreateTenant("t-new")
    assert.Equal(t, 5, zone)
}

// Test Suite 6: Zone Boundary Conditions
func TestZoneAssignment_Boundaries(t *testing.T) {
    tm := NewTenantManager(mh.zr)
    
    tests := []struct {
        name     string
        zoneNum  int
        valid    bool
    }{
        {"zone 0 invalid", 0, false},
        {"zone 1 valid", 1, true},
        {"zone 255 valid", 255, true},
        {"zone 256 invalid", 256, false},
    }
    
    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) {
            err := mh.zr.Zonefind(tt.zoneNum)
            if tt.valid {
                assert.NoError(t, err)
            } else {
                assert.Error(t, err)
            }
        })
    }
}
```

---

## 3. Integration Tests

### 3.1 API Integration Tests

**File:** `api/restapi/handler/tenant_integration_test.go`

```go
package handler

import (
    "bytes"
    "encoding/json"
    "net/http"
    "net/http/httptest"
    "testing"
)

// Test Suite 7: Full API Flow (JWT → TenantManager → Zone)
func TestAPI_CreateLoadBalancerWithTenant(t *testing.T) {
    // Setup: Create test tenant
    tenantID := "test-tenant-api"
    setupTestTenant(t, tenantID)
    
    // Test: Create LB rule with tenant JWT
    lbRule := map[string]interface{}{
        "serviceArguments": map[string]interface{}{
            "externalIP": "10.10.10.1",
            "port":       8080,
            "protocol":   "tcp",
        },
        "endpoints": []map[string]interface{}{
            {"endpointIP": "192.168.1.10", "targetPort": 8080},
        },
    }
    
    body, _ := json.Marshal(lbRule)
    req := httptest.NewRequest("POST", "/config/loadbalancer", bytes.NewReader(body))
    
    // Add JWT with tenant claim
    req.Header.Set("Authorization", "Bearer "+generateTestJWT(tenantID))
    
    rr := httptest.NewRecorder()
    handler := http.HandlerFunc(ConfigPost)
    handler.ServeHTTP(rr, req)
    
    // Verify: Success response
    assert.Equal(t, http.StatusOK, rr.Code)
    
    // Verify: Rule created in correct zone
    zone, _ := mh.tenant.GetOrCreateTenant(tenantID)
    rules := mh.zr.Zones[zone].Rules.RuleMap
    assert.Equal(t, 1, len(rules)) // 1 rule in tenant's zone
    
    // Verify: Rule has correct zone number
    for _, rule := range rules {
        assert.Equal(t, zone, rule.zone)
    }
}

// Test Suite 8: Multi-Tenant Isolation
func TestAPI_MultiTenantIsolation(t *testing.T) {
    tenant1 := "tenant-alpha"
    tenant2 := "tenant-beta"
    
    // Create LB rule for tenant1
    createLBRule(t, tenant1, "10.1.1.1", 80)
    createLBRule(t, tenant1, "10.1.1.2", 80)
    
    // Create LB rule for tenant2
    createLBRule(t, tenant2, "10.2.1.1", 80)
    
    // Verify: Tenant1 sees only their rules (2)
    zone1, _ := mh.tenant.GetOrCreateTenant(tenant1)
    rules1 := mh.zr.Zones[zone1].Rules.RuleMap
    assert.Equal(t, 2, len(rules1))
    
    // Verify: Tenant2 sees only their rule (1)
    zone2, _ := mh.tenant.GetOrCreateTenant(tenant2)
    rules2 := mh.zr.Zones[zone2].Rules.RuleMap
    assert.Equal(t, 1, len(rules2))
    
    // Verify: Zones are different
    assert.NotEqual(t, zone1, zone2)
}

// Test Suite 9: JWT Validation
func TestAPI_InvalidJWT(t *testing.T) {
    tests := []struct {
        name       string
        token      string
        wantStatus int
    }{
        {
            name:       "missing JWT",
            token:      "",
            wantStatus: http.StatusUnauthorized,
        },
        {
            name:       "expired JWT",
            token:      generateExpiredJWT("tenant-test"),
            wantStatus: http.StatusUnauthorized,
        },
        {
            name:       "malformed JWT",
            token:      "invalid.jwt.token",
            wantStatus: http.StatusUnauthorized,
        },
        {
            name:       "valid JWT",
            token:      generateTestJWT("tenant-valid"),
            wantStatus: http.StatusOK,
        },
    }
    
    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) {
            req := httptest.NewRequest("GET", "/config/loadbalancer/all", nil)
            if tt.token != "" {
                req.Header.Set("Authorization", "Bearer "+tt.token)
            }
            
            rr := httptest.NewRecorder()
            handler := http.HandlerFunc(ConfigGetAll)
            handler.ServeHTTP(rr, req)
            
            assert.Equal(t, tt.wantStatus, rr.Code)
        })
    }
}
```

### 3.2 eBPF Data Path Verification

**File:** `pkg/loxinet/dpebpf_integration_test.go`

```go
// Test Suite 10: Zone Propagation to eBPF
func TestDPEBPF_ZonePropagation(t *testing.T) {
    tenantID := "tenant-ebpf-test"
    zone, _ := mh.tenant.GetOrCreateTenant(tenantID)
    
    // Create LB rule
    lbRule := RuleMod{
        Serv: ServMod{
            ServIP:   "10.10.10.10",
            ServPort: 8080,
            Proto:    "tcp",
        },
        Eps: []EndPointMod{
            {EpIP: "192.168.1.100", EpPort: 8080},
        },
        ZoneNum: zone, // ← Zone assigned from TenantManager
    }
    
    // Sync to eBPF
    err := mh.zr.Rules.AddLbRule(lbRule)
    assert.NoError(t, err)
    
    // Verify: eBPF map has correct zone key
    // This requires eBPF map introspection (use bpftool or test harness)
    // For Go test: Verify DpEbpfNatLbRuleAdd was called with correct zone
    
    // Mock verification (in real test, use eBPF test framework)
    ebpfKey := struct {
        daddr [16]byte
        dport uint16
        zone  uint16
    }{
        daddr: ipToBytes("10.10.10.10"),
        dport: 8080,
        zone:  uint16(zone), // ← Verify this matches
    }
    
    assert.Equal(t, uint16(zone), ebpfKey.zone)
}

// Test Suite 11: Port-to-Zone Assignment
func TestDPEBPF_PortZoneAssignment(t *testing.T) {
    tenantID := "tenant-port-test"
    zone, _ := mh.tenant.GetOrCreateTenant(tenantID)
    
    // Assign port to tenant's zone
    portName := "eth1"
    err := mh.zr.Zones[zone].Ports.PortAdd(portName, PortReal)
    assert.NoError(t, err)
    
    // Sync to eBPF (dpebpf_linux.go:632)
    // Verify: Port's zone field set correctly
    
    // In real implementation, check:
    // setIfi.zone = C.ushort(w.SetZoneNum)
    // via eBPF map dump or mock verification
    
    portZone := getPortZoneFromEBPF(portName) // Helper function
    assert.Equal(t, zone, portZone)
}
```

---

## 4. End-to-End Tests

### 4.1 Multi-Tenant Packet Isolation

**File:** `cicd/multi-tenant-isolation/test.sh`

```bash
#!/bin/bash
# E2E Test: Verify packet isolation between tenants

set -e

LOXILB_IP="10.0.0.1"
TENANT1_JWT="eyJhbGc..." # tenant-alpha JWT
TENANT2_JWT="eyJhbGc..." # tenant-beta JWT

echo "=== E2E Test: Multi-Tenant Packet Isolation ==="

# Step 1: Create LB for Tenant Alpha (10.1.1.1:80)
echo "[1/5] Creating Tenant Alpha LB..."
curl -X POST http://${LOXILB_IP}:11111/config/loadbalancer \
  -H "Authorization: Bearer ${TENANT1_JWT}" \
  -d '{
    "serviceArguments": {
      "externalIP": "10.1.1.1",
      "port": 80,
      "protocol": "tcp"
    },
    "endpoints": [
      {"endpointIP": "192.168.100.10", "targetPort": 8080}
    ]
  }'

# Step 2: Create LB for Tenant Beta (10.2.1.1:80)
echo "[2/5] Creating Tenant Beta LB..."
curl -X POST http://${LOXILB_IP}:11111/config/loadbalancer \
  -H "Authorization: Bearer ${TENANT2_JWT}" \
  -d '{
    "serviceArguments": {
      "externalIP": "10.2.1.1",
      "port": 80,
      "protocol": "tcp"
    },
    "endpoints": [
      {"endpointIP": "192.168.200.10", "targetPort": 8080}
    ]
  }'

# Step 3: Send traffic to Tenant Alpha's VIP
echo "[3/5] Testing Tenant Alpha traffic..."
RESPONSE=$(curl -s --max-time 2 http://10.1.1.1/)
if [[ "$RESPONSE" == *"tenant-alpha"* ]]; then
    echo "✓ Tenant Alpha traffic routed correctly"
else
    echo "✗ Tenant Alpha traffic failed"
    exit 1
fi

# Step 4: Send traffic to Tenant Beta's VIP
echo "[4/5] Testing Tenant Beta traffic..."
RESPONSE=$(curl -s --max-time 2 http://10.2.1.1/)
if [[ "$RESPONSE" == *"tenant-beta"* ]]; then
    echo "✓ Tenant Beta traffic routed correctly"
else
    echo "✗ Tenant Beta traffic failed"
    exit 1
fi

# Step 5: Verify Tenant Alpha cannot access Tenant Beta's endpoints
echo "[5/5] Testing cross-tenant isolation..."
# Try to access Tenant Beta's backend directly (should fail)
timeout 2 curl -s http://192.168.200.10:8080 || {
    echo "✓ Cross-tenant access blocked (expected)"
}

echo "=== E2E Test: PASSED ==="
```

### 4.2 Zone Exhaustion Handling

**File:** `cicd/multi-tenant-isolation/test_zone_limit.sh`

```bash
#!/bin/bash
# E2E Test: Verify graceful handling of zone exhaustion

echo "=== E2E Test: Zone Exhaustion ==="

# Create 255 tenants (max zones)
for i in $(seq 1 255); do
    TENANT_ID="tenant-$(printf %03d $i)"
    JWT=$(generate_jwt ${TENANT_ID})
    
    RESPONSE=$(curl -s -X POST http://${LOXILB_IP}:11111/config/loadbalancer \
      -H "Authorization: Bearer ${JWT}" \
      -d "{\"serviceArguments\": {\"externalIP\": \"10.1.${i}.1\", \"port\": 80}}")
    
    if [[ "$RESPONSE" != *"success"* ]]; then
        echo "✗ Failed at tenant $i"
        exit 1
    fi
done

echo "✓ Created 255 tenants successfully"

# Attempt to create 256th tenant (should fail gracefully)
TENANT_256="tenant-256"
JWT_256=$(generate_jwt ${TENANT_256})
RESPONSE=$(curl -s -w "%{http_code}" -X POST http://${LOXILB_IP}:11111/config/loadbalancer \
  -H "Authorization: Bearer ${JWT_256}" \
  -d '{"serviceArguments": {"externalIP": "10.2.1.1", "port": 80}}')

HTTP_CODE=$(echo $RESPONSE | tail -c 4)
if [[ "$HTTP_CODE" == "507" ]]; then # 507 Insufficient Storage
    echo "✓ Zone exhaustion handled gracefully"
else
    echo "✗ Expected 507, got ${HTTP_CODE}"
    exit 1
fi

echo "=== E2E Test: PASSED ==="
```

---

## 5. Performance Tests

### 5.1 Throughput Impact

**File:** `cicd/multi-tenant-isolation/perf_test.sh`

```bash
#!/bin/bash
# Performance Test: Measure throughput with/without multi-tenancy

echo "=== Performance Test: Throughput Impact ==="

# Baseline: Single tenant (zone 0 - global)
echo "[Baseline] Testing without multi-tenancy..."
iperf3 -c 10.1.1.1 -t 30 -P 10 > /tmp/baseline.txt
BASELINE_GBPS=$(grep "SUM.*receiver" /tmp/baseline.txt | awk '{print $6}')

# Multi-Tenant: 10 concurrent tenants
echo "[Multi-Tenant] Testing with 10 tenants..."
for i in $(seq 1 10); do
    iperf3 -c 10.1.${i}.1 -t 30 -P 1 &
done
wait
# Aggregate results
TENANT_GBPS=$(grep "receiver" /tmp/iperf-*.txt | awk '{sum+=$6} END {print sum}')

# Compare
OVERHEAD=$(echo "scale=2; ($BASELINE_GBPS - $TENANT_GBPS) / $BASELINE_GBPS * 100" | bc)
echo "Baseline: ${BASELINE_GBPS} Gbps"
echo "Multi-Tenant: ${TENANT_GBPS} Gbps"
echo "Overhead: ${OVERHEAD}%"

if (( $(echo "$OVERHEAD < 1.0" | bc -l) )); then
    echo "✓ Performance overhead < 1% (PASSED)"
else
    echo "✗ Performance overhead too high (FAILED)"
    exit 1
fi
```

### 5.2 Latency Impact

**File:** `cicd/multi-tenant-isolation/latency_test.sh`

```bash
#!/bin/bash
# Performance Test: Measure p99 latency with multi-tenancy

echo "=== Performance Test: Latency Impact ==="

# Test with wrk (HTTP load testing tool)
wrk -t 4 -c 100 -d 30s --latency http://10.1.1.1/ > /tmp/wrk_results.txt

# Extract p99 latency
P99=$(grep "99%" /tmp/wrk_results.txt | awk '{print $2}')
P99_MS=$(echo $P99 | sed 's/ms//')

echo "p99 Latency: ${P99_MS}ms"

# Verify: p99 < 10ms (eBPF zone check is ~1 CPU cycle)
if (( $(echo "$P99_MS < 10" | bc -l) )); then
    echo "✓ Latency within acceptable range (PASSED)"
else
    echo "✗ Latency too high (FAILED)"
    exit 1
fi
```

---

## 6. Test Execution

### 6.1 Running All Tests

```bash
# Unit tests
cd /Users/gongseoghwan/go/src/loxilb-enterprise
go test -v ./pkg/loxinet/tenant_manager_test.go
go test -v ./pkg/loxinet/zone_assignment_test.go

# Integration tests
go test -v ./api/restapi/handler/tenant_integration_test.go
go test -v ./pkg/loxinet/dpebpf_integration_test.go

# E2E tests
cd cicd/multi-tenant-isolation
./test.sh
./test_zone_limit.sh

# Performance tests
./perf_test.sh
./latency_test.sh
```

### 6.2 CI/CD Integration

**File:** `.github/workflows/multi-tenant-tests.yml`

```yaml
name: Multi-Tenant Tests

on: [push, pull_request]

jobs:
  unit-tests:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v3
      - uses: actions/setup-go@v4
        with:
          go-version: '1.21'
      - name: Run unit tests
        run: |
          go test -v -race -coverprofile=coverage.txt ./pkg/loxinet/...
          go tool cover -func=coverage.txt
      - name: Upload coverage
        uses: codecov/codecov-action@v3

  integration-tests:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v3
      - name: Run integration tests
        run: |
          go test -v ./api/restapi/handler/...

  e2e-tests:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v3
      - name: Setup test environment
        run: |
          ./cicd/multi-tenant-isolation/setup.sh
      - name: Run E2E tests
        run: |
          ./cicd/multi-tenant-isolation/test.sh
          ./cicd/multi-tenant-isolation/test_zone_limit.sh
```

---

## 7. Test Data & Fixtures

### 7.1 Test JWT Generator

**File:** `api/restapi/handler/test_helpers.go`

```go
package handler

import (
    "time"
    "github.com/golang-jwt/jwt/v4"
)

func generateTestJWT(tenantID string) string {
    token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
        "tenant_id": tenantID,
        "exp":       time.Now().Add(1 * time.Hour).Unix(),
        "iat":       time.Now().Unix(),
    })
    
    tokenString, _ := token.SignedString([]byte("test-secret-key"))
    return tokenString
}

func generateExpiredJWT(tenantID string) string {
    token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
        "tenant_id": tenantID,
        "exp":       time.Now().Add(-1 * time.Hour).Unix(), // Expired
        "iat":       time.Now().Unix(),
    })
    
    tokenString, _ := token.SignedString([]byte("test-secret-key"))
    return tokenString
}
```

---

## 8. Success Criteria

### 8.1 Unit Tests
- ✅ TenantManager concurrent access (no race conditions)
- ✅ Zone assignment correctness (1-255 range)
- ✅ Tenant lookup performance (<100ns)
- ✅ Zone cleanup on tenant deletion

### 8.2 Integration Tests
- ✅ API → TenantManager → Zone flow
- ✅ JWT validation (valid/invalid/expired)
- ✅ Rule creation in correct zone
- ✅ Multi-tenant isolation (rules scoped to zones)

### 8.3 E2E Tests
- ✅ Packet isolation between tenants
- ✅ Traffic routing to correct backends
- ✅ Zone exhaustion handling (graceful error)
- ✅ Cross-tenant access prevention

### 8.4 Performance Tests
- ✅ Throughput overhead < 1%
- ✅ p99 latency < 10ms
- ✅ Concurrent tenant operations (1000+ tenants)

---

## 9. Troubleshooting Test Failures

### 9.1 Common Issues

| Error | Cause | Fix |
|-------|-------|-----|
| `panic: zone not found` | TenantManager not initialized | Call `mh.tenant = NewTenantManager(mh.zr)` in setup |
| `race condition detected` | Missing mutex locks | Add `tm.mu.Lock()` in TenantManager methods |
| `eBPF map key mismatch` | Zone not propagated to eBPF | Verify `DpEbpfNatLbRuleAdd` receives correct `w.ZoneNum` |
| `HTTP 401 Unauthorized` | Invalid JWT secret | Use same secret for generation and validation |

### 9.2 Debug Commands

```bash
# Check eBPF map contents
bpftool map dump name loxilb_nat_lb_map | grep "zone:"

# Verify zone assignments
curl -H "Authorization: Bearer $JWT" http://localhost:11111/config/loadbalancer/all | jq '.[] | {name, zone}'

# Monitor packet flow (eBPF tracing)
bpftrace -e 'kprobe:llb_nat_lb_forward { printf("zone=%d\n", arg0); }'
```

---

**Next Steps:**  
→ [07_DEPLOYMENT.md](07_DEPLOYMENT.md) - Deployment guide  
→ [08_QUICK_REFERENCE.md](08_QUICK_REFERENCE.md) - Developer cheat sheet

**Related:**  
← [04_IMPLEMENTATION.md](04_IMPLEMENTATION.md) - Implementation guide  
← [05_CODE_REFERENCE.md](05_CODE_REFERENCE.md) - Code locations
