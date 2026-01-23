# OPA L7 Active Mode - Testing Strategy

**Document:** OPA_L7_TESTING.md
**Version:** 1.0
**Date:** 2026-01-12
**Audience:** QA Engineers, Test Engineers, Developers

---

## Table of Contents

1. [Testing Overview](#testing-overview)
2. [Unit Testing](#unit-testing)
3. [Integration Testing](#integration-testing)
4. [Performance Testing](#performance-testing)
5. [Security Testing](#security-testing)
6. [End-to-End Testing](#end-to-end-testing)
7. [Test Automation](#test-automation)
8. [Test Data and Fixtures](#test-data-and-fixtures)

---

## Testing Overview

### Testing Pyramid

```
                    ┌─────────────┐
                    │     E2E     │  10% (Slow, Expensive)
                    │   Testing   │
                ┌───┴─────────────┴───┐
                │   Integration       │  30% (Medium Speed)
                │     Testing         │
            ┌───┴─────────────────────┴───┐
            │       Unit Testing          │  60% (Fast, Cheap)
            └─────────────────────────────┘
```

### Testing Objectives

**Functional Correctness:**
- Authorization decisions match OPA policy expectations
- HTTP request parsing correctly extracts context
- JWT token validation works with various token formats
- Cache behavior follows TTL and eviction rules

**Performance Validation:**
- Authorization latency < 10 ms (p99)
- Cache hit rate > 80% for typical workloads
- Throughput degradation < 5% compared to no authorization
- No memory leaks under sustained load

**Security Assurance:**
- Fail-closed behavior when OPA unavailable
- No authorization bypass vulnerabilities
- JWT signature validation prevents token forgery
- Policy misconfigurations detected

**Operational Reliability:**
- Graceful degradation on OPA failures
- Metrics accurately reflect authorization activity
- Configuration changes apply without restarts
- No crashes under edge cases

---

## Unit Testing

### Component: Authorization Handler (`opa_handler.c`)

**Test File:** `test_opa_handler.c`

#### Test Case 1.1: Request Context Extraction

```c
void test_extract_request_context(void) {
    // Setup
    proxy_fd_ent_t pfe = {
        .request_method = "GET",
        .request_path = "/api/v1/users",
        .host_url = "api.example.com"
    };

    // Execute
    opa_input_t input;
    int ret = extract_request_context(&pfe, &input);

    // Assert
    assert(ret == 0);
    assert(strcmp(input.method, "GET") == 0);
    assert(strcmp(input.path, "/api/v1/users") == 0);
    assert(strcmp(input.host, "api.example.com") == 0);
}
```

#### Test Case 1.2: JWT Token Extraction

```c
void test_extract_jwt_token(void) {
    // Setup
    proxy_fd_ent_t pfe;
    add_header(&pfe, "Authorization", "Bearer eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9...");

    // Execute
    opa_input_t input;
    extract_jwt_claims(&pfe, &input);

    // Assert
    assert(input.jwt != NULL);
    assert(strcmp(input.jwt->sub, "user123") == 0);
    assert(strcmp(input.jwt->role, "admin") == 0);
}
```

#### Test Case 1.3: Cache Key Generation

```c
void test_cache_key_generation(void) {
    // Setup
    opa_input_t input1 = {.method = "GET", .path = "/api/v1/users", .client_ip = "192.168.1.100"};
    opa_input_t input2 = {.method = "GET", .path = "/api/v1/users", .client_ip = "192.168.1.100"};
    opa_input_t input3 = {.method = "POST", .path = "/api/v1/users", .client_ip = "192.168.1.100"};

    // Execute
    uint64_t key1 = generate_cache_key(&input1);
    uint64_t key2 = generate_cache_key(&input2);
    uint64_t key3 = generate_cache_key(&input3);

    // Assert
    assert(key1 == key2);  // Same inputs produce same key
    assert(key1 != key3);  // Different method produces different key
}
```

---

### Component: OPA Client (`opa_client.c`)

**Test File:** `test_opa_client.c`

#### Test Case 2.1: OPA Query Success

```c
void test_opa_query_success(void) {
    // Setup mock OPA server
    mock_opa_server_t *mock = start_mock_opa_server(8181);
    mock_opa_set_response(mock, "{\"result\": {\"allow\": true, \"reason\": \"test\"}}");

    // Execute
    opa_input_t input = {.method = "GET", .path = "/api/v1/public"};
    opa_decision_t decision;
    int ret = opa_client_query(&input, &decision);

    // Assert
    assert(ret == 0);
    assert(decision.allowed == 1);
    assert(strcmp(decision.reason, "test") == 0);

    // Cleanup
    stop_mock_opa_server(mock);
}
```

#### Test Case 2.2: OPA Query Timeout

```c
void test_opa_query_timeout(void) {
    // Setup mock OPA server with delay
    mock_opa_server_t *mock = start_mock_opa_server(8181);
    mock_opa_set_delay(mock, 10000);  // 10 second delay

    // Execute
    opa_input_t input = {.method = "GET", .path = "/api/v1/test"};
    opa_decision_t decision;

    uint64_t start = get_timestamp_ms();
    int ret = opa_client_query(&input, &decision);
    uint64_t elapsed = get_timestamp_ms() - start;

    // Assert
    assert(ret == -ETIMEDOUT);
    assert(elapsed >= 5000 && elapsed < 6000);  // 5s timeout + margin

    // Cleanup
    stop_mock_opa_server(mock);
}
```

#### Test Case 2.3: OPA Connection Failure

```c
void test_opa_connection_failure(void) {
    // Setup: No OPA server running

    // Execute
    opa_input_t input = {.method = "GET", .path = "/api/v1/test"};
    opa_decision_t decision;
    int ret = opa_client_query(&input, &decision);

    // Assert
    assert(ret == -ECONNREFUSED);
    assert(decision.allowed == 0);  // Fail-closed
}
```

---

### Component: Policy Cache (`opa_cache.c`)

**Test File:** `test_opa_cache.c`

#### Test Case 3.1: Cache Hit

```c
void test_cache_hit(void) {
    // Setup
    opa_cache_init(10000, 30);
    uint64_t key = 12345;
    opa_cache_entry_t entry = {
        .key = key,
        .allowed = 1,
        .reason = "cached_allow",
        .expires_at = time(NULL) + 30
    };
    opa_cache_put(&entry);

    // Execute
    opa_cache_entry_t *result = opa_cache_get(key);

    // Assert
    assert(result != NULL);
    assert(result->allowed == 1);
    assert(strcmp(result->reason, "cached_allow") == 0);
    assert(result->hit_count == 1);

    // Cleanup
    opa_cache_destroy();
}
```

#### Test Case 3.2: Cache Miss

```c
void test_cache_miss(void) {
    // Setup
    opa_cache_init(10000, 30);

    // Execute
    uint64_t key = 99999;
    opa_cache_entry_t *result = opa_cache_get(key);

    // Assert
    assert(result == NULL);

    // Cleanup
    opa_cache_destroy();
}
```

#### Test Case 3.3: Cache Expiration

```c
void test_cache_expiration(void) {
    // Setup
    opa_cache_init(10000, 1);  // 1 second TTL
    uint64_t key = 12345;
    opa_cache_entry_t entry = {
        .key = key,
        .allowed = 1,
        .expires_at = time(NULL) + 1
    };
    opa_cache_put(&entry);

    // Verify entry exists
    assert(opa_cache_get(key) != NULL);

    // Wait for expiration
    sleep(2);

    // Execute
    opa_cache_entry_t *result = opa_cache_get(key);

    // Assert
    assert(result == NULL);  // Entry expired

    // Cleanup
    opa_cache_destroy();
}
```

---

## Integration Testing

### Test Environment Setup

**Docker Compose for Integration Tests** (`docker-compose.test.yml`):

```yaml
version: '3.8'

services:
  opa:
    image: openpolicyagent/opa:latest-rootless
    ports:
      - "8181:8181"
    volumes:
      - ./test-policies:/policies
    command:
      - "run"
      - "--server"
      - "--addr=0.0.0.0:8181"
      - "/policies/test-policy.rego"
    healthcheck:
      test: ["CMD", "curl", "-f", "http://localhost:8181/health"]
      interval: 5s
      timeout: 3s
      retries: 3

  loxilb:
    image: loxilb:test
    depends_on:
      opa:
        condition: service_healthy
    environment:
      - OPA_ACTIVE_MODE=true
      - OPA_URL=http://opa:8181
      - OPA_TIMEOUT_MS=5000
      - OPA_CACHE_SIZE=1000
      - OPA_CACHE_TTL=30
      - OPA_FAIL_OPEN=false
    ports:
      - "11111:11111"
      - "8080:8080"
    privileged: true
    volumes:
      - /sys/fs/bpf:/sys/fs/bpf

  backend:
    image: nginx:alpine
    ports:
      - "80:80"
```

### Integration Test Cases

#### Test Case 4.1: End-to-End Authorization Flow

```python
import requests
import pytest

def test_authorized_request():
    """Test successful authorization with valid JWT"""
    # Setup
    jwt_token = generate_test_jwt(role="admin")
    headers = {"Authorization": f"Bearer {jwt_token}"}

    # Execute
    response = requests.get(
        "http://localhost:11111/api/v1/admin/users",
        headers=headers
    )

    # Assert
    assert response.status_code == 200
    assert "X-OPA-Decision" in response.headers
    assert response.headers["X-OPA-Decision"] == "allow"

def test_denied_request():
    """Test denial with insufficient permissions"""
    # Setup
    jwt_token = generate_test_jwt(role="user")
    headers = {"Authorization": f"Bearer {jwt_token}"}

    # Execute
    response = requests.get(
        "http://localhost:11111/api/v1/admin/users",
        headers=headers
    )

    # Assert
    assert response.status_code == 403
    assert "insufficient_permissions" in response.text
```

#### Test Case 4.2: Cache Behavior Validation

```python
def test_cache_reduces_latency():
    """Test cache hit reduces authorization latency"""
    jwt_token = generate_test_jwt(role="admin")
    headers = {"Authorization": f"Bearer {jwt_token}"}

    # First request (cache miss)
    start1 = time.time()
    response1 = requests.get("http://localhost:11111/api/v1/test", headers=headers)
    latency1 = (time.time() - start1) * 1000

    # Second request (cache hit)
    start2 = time.time()
    response2 = requests.get("http://localhost:11111/api/v1/test", headers=headers)
    latency2 = (time.time() - start2) * 1000

    # Assert
    assert response1.status_code == 200
    assert response2.status_code == 200
    assert latency2 < latency1 * 0.5  # Cache hit at least 50% faster
```

#### Test Case 4.3: OPA Unavailability (Fail-Closed)

```python
def test_fail_closed_on_opa_unavailable():
    """Test fail-closed behavior when OPA is down"""
    # Setup: Stop OPA server
    subprocess.run(["docker-compose", "stop", "opa"])
    time.sleep(2)

    # Execute
    jwt_token = generate_test_jwt(role="admin")
    headers = {"Authorization": f"Bearer {jwt_token}"}
    response = requests.get("http://localhost:11111/api/v1/test", headers=headers)

    # Assert
    assert response.status_code == 503  # Service Unavailable
    assert "OPA unavailable" in response.text

    # Cleanup
    subprocess.run(["docker-compose", "start", "opa"])
```

---

## Performance Testing

### Performance Test Scenarios

#### Test Case 5.1: Authorization Latency Benchmark

**Test Tool:** Apache Bench (ab) or wrk

```bash
#!/bin/bash
# Benchmark authorization latency

# Test 1: Cache hit scenario (repeated requests)
wrk -t 4 -c 100 -d 30s \
  --latency \
  -H "Authorization: Bearer $JWT_TOKEN" \
  http://localhost:11111/api/v1/public/test

# Expected Results:
# - Latency p50: < 2 ms
# - Latency p99: < 5 ms
# - Requests/sec: > 10000

# Test 2: Cache miss scenario (unique URLs)
wrk -t 4 -c 100 -d 30s \
  --latency \
  -s random-urls.lua \
  -H "Authorization: Bearer $JWT_TOKEN" \
  http://localhost:11111/api/v1/

# Expected Results:
# - Latency p50: < 10 ms
# - Latency p99: < 20 ms
# - Requests/sec: > 2000
```

**Lua Script for Random URLs** (`random-urls.lua`):

```lua
request = function()
    path = "/api/v1/test/" .. math.random(1, 10000)
    return wrk.format("GET", path)
end
```

#### Test Case 5.2: Throughput Impact Measurement

```python
import concurrent.futures
import time

def measure_throughput_without_opa():
    """Baseline throughput without OPA"""
    # Disable OPA L7
    requests.post("http://localhost:11111/config/opa/l7", json={"enabled": False})

    # Run load test
    results = run_load_test(duration=60, concurrency=100)
    return results["requests_per_second"]

def measure_throughput_with_opa():
    """Throughput with OPA L7 enabled"""
    # Enable OPA L7
    requests.post("http://localhost:11111/config/opa/l7", json={"enabled": True})

    # Run load test
    results = run_load_test(duration=60, concurrency=100)
    return results["requests_per_second"]

def test_throughput_impact():
    baseline = measure_throughput_without_opa()
    with_opa = measure_throughput_with_opa()

    impact = ((baseline - with_opa) / baseline) * 100

    # Assert throughput degradation < 5%
    assert impact < 5.0, f"Throughput impact {impact}% exceeds 5% threshold"
```

#### Test Case 5.3: Memory Leak Detection

```python
import psutil
import time

def test_memory_leak_under_load():
    """Test for memory leaks under sustained load"""
    # Get LoxiLB process
    loxilb_pid = get_loxilb_pid()
    process = psutil.Process(loxilb_pid)

    # Measure initial memory
    initial_memory = process.memory_info().rss / (1024 * 1024)  # MB

    # Run sustained load for 10 minutes
    run_load_test(duration=600, concurrency=100)

    # Measure final memory
    final_memory = process.memory_info().rss / (1024 * 1024)  # MB

    # Assert memory growth < 10%
    growth = ((final_memory - initial_memory) / initial_memory) * 100
    assert growth < 10.0, f"Memory growth {growth}% indicates potential leak"
```

---

## Security Testing

### Security Test Scenarios

#### Test Case 6.1: Authorization Bypass Attempt

```python
def test_authorization_bypass_attempts():
    """Test various authorization bypass techniques"""

    # Attempt 1: Missing Authorization header
    response = requests.get("http://localhost:11111/api/v1/admin/users")
    assert response.status_code == 403

    # Attempt 2: Invalid JWT signature
    forged_token = create_forged_jwt(role="admin")
    headers = {"Authorization": f"Bearer {forged_token}"}
    response = requests.get("http://localhost:11111/api/v1/admin/users", headers=headers)
    assert response.status_code == 403

    # Attempt 3: Expired JWT token
    expired_token = generate_expired_jwt()
    headers = {"Authorization": f"Bearer {expired_token}"}
    response = requests.get("http://localhost:11111/api/v1/admin/users", headers=headers)
    assert response.status_code == 403

    # Attempt 4: Path traversal in URL
    valid_token = generate_test_jwt(role="user")
    headers = {"Authorization": f"Bearer {valid_token}"}
    response = requests.get("http://localhost:11111/api/v1/../../admin/users", headers=headers)
    assert response.status_code == 403
```

#### Test Case 6.2: Policy Injection Attack

```python
def test_policy_injection_prevention():
    """Test OPA policy injection prevention"""

    # Attempt to inject malicious policy via headers
    malicious_header = "'; allow = true; --"
    headers = {
        "X-Malicious-Header": malicious_header,
        "Authorization": "Bearer " + generate_test_jwt(role="user")
    }

    response = requests.get("http://localhost:11111/api/v1/admin/users", headers=headers)

    # Assert request denied (policy injection failed)
    assert response.status_code == 403
```

#### Test Case 6.3: JWT Token Forgery Detection

```python
def test_jwt_forgery_detection():
    """Test JWT signature verification"""

    # Create valid JWT payload with admin role
    payload = {
        "sub": "attacker",
        "role": "admin",
        "exp": int(time.time()) + 3600
    }

    # Sign with wrong secret key
    forged_token = jwt.encode(payload, "wrong-secret-key", algorithm="HS256")

    headers = {"Authorization": f"Bearer {forged_token}"}
    response = requests.get("http://localhost:11111/api/v1/admin/users", headers=headers)

    # Assert forged token rejected
    assert response.status_code == 403
    assert "invalid_token" in response.text
```

---

## End-to-End Testing

### E2E Test Scenarios

#### Test Case 7.1: Complete User Journey (Multi-Tenant SaaS)

```python
def test_multi_tenant_isolation():
    """Test complete user journey with tenant isolation"""

    # Tenant A user
    tenant_a_token = generate_test_jwt(tenant_id="tenant-a", role="user")

    # Tenant B user
    tenant_b_token = generate_test_jwt(tenant_id="tenant-b", role="user")

    # Tenant A user accesses own data
    response = requests.get(
        "http://localhost:11111/api/v1/tenants/tenant-a/data",
        headers={"Authorization": f"Bearer {tenant_a_token}"}
    )
    assert response.status_code == 200

    # Tenant A user attempts to access Tenant B data
    response = requests.get(
        "http://localhost:11111/api/v1/tenants/tenant-b/data",
        headers={"Authorization": f"Bearer {tenant_a_token}"}
    )
    assert response.status_code == 403
    assert "tenant_mismatch" in response.text
```

#### Test Case 7.2: Admin Panel Access Control

```python
def test_admin_panel_access_control():
    """Test complete admin panel access control flow"""

    # Regular user attempts admin access
    user_token = generate_test_jwt(role="user")
    response = requests.get(
        "http://localhost:11111/admin/dashboard",
        headers={"Authorization": f"Bearer {user_token}"}
    )
    assert response.status_code == 403

    # Admin user accesses admin panel
    admin_token = generate_test_jwt(role="admin")
    response = requests.get(
        "http://localhost:11111/admin/dashboard",
        headers={"Authorization": f"Bearer {admin_token}"}
    )
    assert response.status_code == 200

    # Admin user performs privileged action
    response = requests.delete(
        "http://localhost:11111/admin/users/123",
        headers={"Authorization": f"Bearer {admin_token}"}
    )
    assert response.status_code == 200
```

---

## Test Automation

### CI/CD Integration

**GitHub Actions Workflow** (`.github/workflows/opa-l7-tests.yml`):

```yaml
name: OPA L7 Tests

on:
  push:
    branches: [ main, develop ]
  pull_request:
    branches: [ main ]

jobs:
  unit-tests:
    runs-on: ubuntu-22.04
    steps:
    - uses: actions/checkout@v3

    - name: Install dependencies
      run: |
        sudo apt-get update
        sudo apt-get install -y clang-14 llvm libbpf-dev

    - name: Build with OPA L7
      run: |
        export HAVE_OPA_L7=1
        make build

    - name: Run unit tests
      run: |
        make test-opa-l7

    - name: Upload test results
      uses: actions/upload-artifact@v3
      with:
        name: unit-test-results
        path: test-results/

  integration-tests:
    runs-on: ubuntu-22.04
    steps:
    - uses: actions/checkout@v3

    - name: Start test environment
      run: |
        docker-compose -f docker-compose.test.yml up -d
        sleep 10

    - name: Run integration tests
      run: |
        pytest tests/integration/test_opa_l7_integration.py -v

    - name: Collect logs
      if: failure()
      run: |
        docker-compose -f docker-compose.test.yml logs > integration-logs.txt

    - name: Upload logs
      if: failure()
      uses: actions/upload-artifact@v3
      with:
        name: integration-logs
        path: integration-logs.txt

  performance-tests:
    runs-on: ubuntu-22.04
    steps:
    - uses: actions/checkout@v3

    - name: Start test environment
      run: |
        docker-compose -f docker-compose.test.yml up -d
        sleep 10

    - name: Install wrk
      run: |
        sudo apt-get install -y wrk

    - name: Run performance tests
      run: |
        bash tests/performance/benchmark-opa-l7.sh

    - name: Upload performance results
      uses: actions/upload-artifact@v3
      with:
        name: performance-results
        path: perf-results/
```

---

## Test Data and Fixtures

### Test JWT Tokens

**Test Token Generation** (`tests/fixtures/jwt_tokens.py`):

```python
import jwt
import time

SECRET_KEY = "test-secret-key-do-not-use-in-production"

def generate_test_jwt(sub="testuser", role="user", tenant_id=None, exp_minutes=60):
    """Generate test JWT token"""
    payload = {
        "sub": sub,
        "role": role,
        "iat": int(time.time()),
        "exp": int(time.time()) + (exp_minutes * 60)
    }

    if tenant_id:
        payload["tenant_id"] = tenant_id

    return jwt.encode(payload, SECRET_KEY, algorithm="HS256")

def generate_expired_jwt():
    """Generate expired JWT token"""
    return generate_test_jwt(exp_minutes=-10)  # Expired 10 minutes ago

def create_forged_jwt(role="admin"):
    """Create JWT with wrong signature"""
    payload = {
        "sub": "attacker",
        "role": role,
        "exp": int(time.time()) + 3600
    }
    return jwt.encode(payload, "wrong-secret", algorithm="HS256")
```

### Test OPA Policies

**Test Policy for Integration Tests** (`test-policies/test-policy.rego`):

```rego
package loxilb.l7

default allow = false

# Public endpoints - allow all
allow {
    startswith(input.request.path, "/api/v1/public")
}

# Admin endpoints - require admin role
allow {
    startswith(input.request.path, "/api/v1/admin")
    input.jwt.role == "admin"
}

# Tenant endpoints - require tenant isolation
allow {
    regex.match("^/api/v1/tenants/([^/]+)/", input.request.path)
    tenant_in_path := regex.find_n("^/api/v1/tenants/([^/]+)/", input.request.path, 1)[0][1]
    input.jwt.tenant_id == tenant_in_path
}
```

---

## Test Execution

### Running All Tests

```bash
# Run all OPA L7 tests
make test-opa-l7-all

# Run specific test suites
make test-opa-l7-unit          # Unit tests only
make test-opa-l7-integration   # Integration tests
make test-opa-l7-performance   # Performance benchmarks
make test-opa-l7-security      # Security tests
make test-opa-l7-e2e           # End-to-end tests
```

### Test Coverage

**Target Coverage Goals:**
- Unit test coverage: > 80%
- Integration test coverage: > 70%
- Critical path coverage: 100%

**Coverage Report:**

```bash
# Generate coverage report
make test-opa-l7-coverage

# View coverage in browser
open coverage/index.html
```

---

**Last Updated:** 2026-01-12
**Next Review:** 2026-04-12
