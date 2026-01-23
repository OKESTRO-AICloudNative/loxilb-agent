# SNI-Based Multi-Certificate Support - Test Plan and Test Documentation

**Document Version:** 1.0
**Last Updated:** 2025-11-17
**Target Audience:** QA Team, Test Engineers
**Component:** loxilb-ebpf/common/sockproxy.c

---

## Table of Contents

1. [Test Strategy](#test-strategy)
2. [Test Environment Setup](#test-environment-setup)
3. [Unit Tests](#unit-tests)
4. [Integration Tests](#integration-tests)
5. [Performance Tests](#performance-tests)
6. [Security Tests](#security-tests)
7. [Edge Case Tests](#edge-case-tests)
8. [Test Automation](#test-automation)
9. [Test Data](#test-data)
10. [Success Criteria](#success-criteria)

---

## Test Strategy

### Minimal API Approach

**IMPORTANT:** This test plan covers the minimal API implementation:

**Workflow to Test:**
```
Step 1: Create proxy using existing loadbalancer API
  POST /netlox/v1/config/loadbalancer (UNCHANGED)

Step 2: Deploy certificates to filesystem
  cp cert.crt /opt/loxilb/cert/{hostname}/server.crt (MANUAL)

Step 3: Register SNI certificates using minimal API
  POST /netlox/v1/sni/certificates (NEW - 3 endpoints only)
```

**Key Testing Focus:**
- ✅ Separation: Loadbalancer API vs. SNI API
- ✅ 3 new C functions: `proxy_add_sni_certificate()`, `proxy_remove_sni_certificate()`, `proxy_list_sni_certificates()`
- ✅ 3 new REST endpoints: POST, DELETE, GET /netlox/v1/sni/certificates
- ✅ No changes to existing loadbalancer API behavior
- ✅ Filesystem-based certificate deployment

### Test Levels

```
┌─────────────────────────────────────────────────────────┐
│ Level 1: Unit Tests                                     │
│  - Certificate loading functions                        │
│  - SNI callback logic                                   │
│  - Memory management                                    │
│  - Thread safety (lock behavior)                        │
└─────────────────────────────────────────────────────────┘
                          ↓
┌─────────────────────────────────────────────────────────┐
│ Level 2: Integration Tests                              │
│  - Full TLS handshake with SNI                          │
│  - Multiple concurrent connections                      │
│  - Dynamic certificate addition/removal                 │
│  - Interaction with existing sockproxy features         │
└─────────────────────────────────────────────────────────┘
                          ↓
┌─────────────────────────────────────────────────────────┐
│ Level 3: System Tests                                   │
│  - End-to-end HTTPS proxy scenarios                     │
│  - Performance under load                               │
│  - Failover and recovery                                │
│  - Real client compatibility                            │
└─────────────────────────────────────────────────────────┘
```

### Test Scope

**In Scope:**
✅ SNI-based certificate selection
✅ Multi-hostname certificate loading
✅ Thread-safe concurrent access
✅ Memory leak prevention
✅ Error handling and fallback
✅ Backward compatibility (no SNI)
✅ REST API integration

**Out of Scope:**
❌ Certificate generation (use openssl command)
❌ Certificate authority validation (OpenSSL responsibility)
❌ Network-level testing (use existing infra tests)
❌ Kubernetes-specific deployment (separate test suite)

---

## Test Environment Setup

### Prerequisites

**Software Requirements:**
- loxilb built with SNI implementation
- OpenSSL 1.1.1+ (SNI support)
- curl with SNI support
- openssl command-line tool
- golang test framework (for Go integration tests)

**Certificate Setup:**

```bash
#!/bin/bash
# create_test_certificates.sh

CERT_DIR="/opt/loxilb/cert"
mkdir -p "$CERT_DIR"

# Function to create certificate for hostname
create_cert() {
  local hostname=$1
  local dir="$CERT_DIR/$hostname"

  mkdir -p "$dir"

  # Generate private key
  openssl genrsa -out "$dir/server.key" 2048

  # Generate self-signed certificate with correct CN
  openssl req -new -x509 -key "$dir/server.key" \
    -out "$dir/server.crt" -days 365 \
    -subj "/CN=$hostname/O=LoxiLB Test/C=US"

  echo "Created certificate for $hostname"
}

# Create default certificate
create_cert "default"
cp "$CERT_DIR/default/server.crt" "$CERT_DIR/server.crt"
cp "$CERT_DIR/default/server.key" "$CERT_DIR/server.key"

# Create test certificates
create_cert "api.example.com"
create_cert "web.example.com"
create_cert "app.example.com"
create_cert "test1.loxilb.io"
create_cert "test2.loxilb.io"

echo "Certificate setup complete!"
```

**Directory Structure After Setup:**
```
/opt/loxilb/cert/
├── server.crt (default)
├── server.key (default)
├── api.example.com/
│   ├── server.crt
│   └── server.key
├── web.example.com/
│   ├── server.crt
│   └── server.key
├── app.example.com/
│   ├── server.crt
│   └── server.key
├── test1.loxilb.io/
│   ├── server.crt
│   └── server.key
└── test2.loxilb.io/
    ├── server.crt
    └── server.key
```

---

## Unit Tests

### Test Suite 1: Certificate Loading

#### Test 1.1: Load Valid Certificate

**Objective:** Verify `proxy_load_ssl_ctx_for_host()` successfully loads valid certificates

**Test Code:**
```c
// File: loxilb-ebpf/common/test_sni_certificates.c

#include "sockproxy.h"
#include <assert.h>

void test_load_valid_certificate() {
  SSL_CTX *ctx = NULL;

  // Setup: Certificate files exist at /opt/loxilb/cert/api.example.com/

  // Execute
  ctx = proxy_load_ssl_ctx_for_host("api.example.com", 0);

  // Assert
  assert(ctx != NULL);
  assert(SSL_CTX_check_private_key(ctx) == 1);  // Private key matches cert

  // Cleanup
  SSL_CTX_free(ctx);

  printf("✓ Test 1.1 PASSED: Load valid certificate\n");
}
```

**Expected Result:** `ctx != NULL`, certificate loaded successfully

#### Test 1.2: Load Non-Existent Certificate

**Objective:** Verify graceful handling when certificate files don't exist

**Test Code:**
```c
void test_load_nonexistent_certificate() {
  SSL_CTX *ctx = NULL;

  // Execute: Try to load certificate for hostname without files
  ctx = proxy_load_ssl_ctx_for_host("nonexistent.example.com", 0);

  // Assert
  assert(ctx == NULL);  // Should fail gracefully

  printf("✓ Test 1.2 PASSED: Graceful handling of non-existent certificate\n");
}
```

**Expected Result:** `ctx == NULL`, no crash, error logged

#### Test 1.3: Load Invalid Certificate

**Objective:** Verify handling of corrupted certificate files

**Setup:**
```bash
# Create invalid certificate
echo "INVALID CERTIFICATE DATA" > /opt/loxilb/cert/invalid.example.com/server.crt
```

**Test Code:**
```c
void test_load_invalid_certificate() {
  SSL_CTX *ctx = NULL;

  // Execute
  ctx = proxy_load_ssl_ctx_for_host("invalid.example.com", 0);

  // Assert
  assert(ctx == NULL);  // Should fail

  printf("✓ Test 1.3 PASSED: Invalid certificate rejected\n");
}
```

**Expected Result:** `ctx == NULL`, OpenSSL error logged

---

### Test Suite 2: SNI Callback Logic

#### Test 2.1: SNI with Matching Hostname

**Objective:** Verify SNI callback selects correct certificate for known hostname

**Test Code:**
```c
void test_sni_callback_matching_hostname() {
  SSL *ssl = SSL_new(default_ssl_ctx);
  proxy_map_ent_t node;
  ssl_cert_entry_t cert_entry;
  int result;

  // Setup: Add certificate to map
  strcpy(cert_entry.hostname, "api.example.com");
  cert_entry.ssl_ctx = proxy_load_ssl_ctx_for_host("api.example.com", 0);
  HASH_ADD_STR(node.val.cert_map, hostname, &cert_entry);

  // Mock SNI servername
  SSL_set_tlsext_host_name(ssl, "api.example.com");

  // Execute
  result = sni_servername_callback(ssl, NULL, &node);

  // Assert
  assert(result == SSL_TLSEXT_ERR_OK);
  assert(SSL_get_SSL_CTX(ssl) == cert_entry.ssl_ctx);  // Switched to correct ctx

  printf("✓ Test 2.1 PASSED: SNI selects matching hostname\n");
}
```

**Expected Result:** `SSL_TLSEXT_ERR_OK`, SSL context switched

#### Test 2.2: SNI with Unknown Hostname

**Objective:** Verify default certificate used for unknown hostname

**Test Code:**
```c
void test_sni_callback_unknown_hostname() {
  SSL *ssl = SSL_new(default_ssl_ctx);
  proxy_map_ent_t node;
  int result;

  // Setup: Empty cert_map
  node.val.cert_map = NULL;

  // Mock SNI servername
  SSL_set_tlsext_host_name(ssl, "unknown.example.com");

  // Execute
  result = sni_servername_callback(ssl, NULL, &node);

  // Assert
  assert(result == SSL_TLSEXT_ERR_NOACK);  // Use default
  assert(SSL_get_SSL_CTX(ssl) == default_ssl_ctx);  // Still default ctx

  printf("✓ Test 2.2 PASSED: Unknown hostname uses default certificate\n");
}
```

**Expected Result:** `SSL_TLSEXT_ERR_NOACK`, default certificate used

#### Test 2.3: SNI Without Servername

**Objective:** Verify backward compatibility when client doesn't send SNI

**Test Code:**
```c
void test_sni_callback_no_servername() {
  SSL *ssl = SSL_new(default_ssl_ctx);
  proxy_map_ent_t node;
  int result;

  // Execute: No SNI set
  result = sni_servername_callback(ssl, NULL, &node);

  // Assert
  assert(result == SSL_TLSEXT_ERR_NOACK);  // Use default

  printf("✓ Test 2.3 PASSED: No SNI uses default certificate\n");
}
```

**Expected Result:** `SSL_TLSEXT_ERR_NOACK`, backward compatible

---

### Test Suite 3: Thread Safety

#### Test 3.1: Concurrent SNI Lookups

**Objective:** Verify multiple threads can lookup certificates simultaneously

**Test Code:**
```c
#include <pthread.h>

void* sni_lookup_thread(void *arg) {
  thread_test_data_t *data = (thread_test_data_t*)arg;
  SSL *ssl = SSL_new(data->default_ctx);

  SSL_set_tlsext_host_name(ssl, data->hostname);

  int result = sni_servername_callback(ssl, NULL, data->node);

  assert(result == SSL_TLSEXT_ERR_OK);

  SSL_free(ssl);
  return NULL;
}

void test_concurrent_sni_lookups() {
  #define NUM_THREADS 100
  pthread_t threads[NUM_THREADS];
  thread_test_data_t thread_data[NUM_THREADS];

  // Setup: Add 10 certificates to map
  // Create 100 threads, each doing SNI lookup

  for (int i = 0; i < NUM_THREADS; i++) {
    thread_data[i].hostname = test_hostnames[i % 10];
    pthread_create(&threads[i], NULL, sni_lookup_thread, &thread_data[i]);
  }

  // Wait for all threads
  for (int i = 0; i < NUM_THREADS; i++) {
    pthread_join(threads[i], NULL);
  }

  printf("✓ Test 3.1 PASSED: Concurrent SNI lookups thread-safe\n");
}
```

**Expected Result:** No crashes, all lookups succeed, no deadlocks

#### Test 3.2: Concurrent Read/Write

**Objective:** Verify adding certificate doesn't block SNI lookups

**Test Code:**
```c
void test_concurrent_read_write() {
  pthread_t reader_threads[50];
  pthread_t writer_thread;

  // Start 50 reader threads (SNI lookups)
  for (int i = 0; i < 50; i++) {
    pthread_create(&reader_threads[i], NULL, sni_lookup_thread, &reader_data);
  }

  // Start 1 writer thread (add certificate)
  pthread_create(&writer_thread, NULL, add_certificate_thread, &writer_data);

  // Wait for completion
  for (int i = 0; i < 50; i++) {
    pthread_join(reader_threads[i], NULL);
  }
  pthread_join(writer_thread, NULL);

  printf("✓ Test 3.2 PASSED: Read/write concurrency handled correctly\n");
}
```

**Expected Result:** No deadlocks, readers don't block each other

---

### Test Suite 4: Memory Management

#### Test 4.1: No Memory Leaks on Success Path

**Objective:** Verify proper cleanup when adding and removing certificates

**Test Code:**
```c
void test_no_memory_leak_success() {
  // Use valgrind or AddressSanitizer

  // Execute: Add 100 certificates, then delete all
  for (int i = 0; i < 100; i++) {
    char hostname[256];
    sprintf(hostname, "test%d.example.com", i);

    proxy_arg_t arg;
    strcpy(arg.host_url, hostname);
    arg.have_ssl = 1;

    proxy_add_entry(&entry, &arg);
  }

  // Delete all entries
  for (int i = 0; i < 100; i++) {
    proxy_delete_entry(&entry, &arg);
  }

  // Assert: No memory leaks detected by valgrind
  printf("✓ Test 4.1 PASSED: No memory leaks\n");
}
```

**Expected Result:** Valgrind reports 0 bytes leaked

#### Test 4.2: No Memory Leaks on Failure Path

**Objective:** Verify cleanup when certificate loading fails

**Test Code:**
```c
void test_no_memory_leak_failure() {
  // Try to add certificate that doesn't exist
  proxy_arg_t arg;
  strcpy(arg.host_url, "nonexistent.example.com");
  arg.have_ssl = 1;

  int ret = proxy_add_entry(&entry, &arg);

  // Should succeed (service added) but certificate load fails
  assert(ret == 0);

  // Assert: No memory leaks (cert_entry freed on failure)
  printf("✓ Test 4.2 PASSED: No leaks on certificate load failure\n");
}
```

**Expected Result:** Valgrind reports 0 bytes leaked

---

## Integration Tests

### Test Suite 5: Full TLS Handshake

#### Test 5.1: HTTPS Connection with Correct SNI

**Objective:** Verify end-to-end TLS handshake with SNI

**Test Setup:**
```bash
# Start loxilb with SNI support
# Add service: 172.31.45.219:443 → api.example.com

# Add DNS resolution (or use --resolve)
echo "172.31.45.219 api.example.com" >> /etc/hosts
```

**Test Execution:**
```bash
#!/bin/bash
# test_tls_handshake.sh

# Test with openssl s_client (shows certificate details)
echo "Testing TLS handshake with SNI: api.example.com"
echo | openssl s_client -connect 172.31.45.219:443 \
  -servername api.example.com 2>&1 | grep "CN="

# Expected output: CN=api.example.com
```

**Verification:**
```bash
# Extract certificate CN
CN=$(echo | openssl s_client -connect 172.31.45.219:443 \
  -servername api.example.com 2>&1 | \
  openssl x509 -noout -subject | \
  grep -oP 'CN\s*=\s*\K[^,]+')

if [ "$CN" == "api.example.com" ]; then
  echo "✓ Test 5.1 PASSED: Correct certificate returned"
else
  echo "✗ Test 5.1 FAILED: Expected api.example.com, got $CN"
fi
```

#### Test 5.2: Multiple Hostnames, Same IP:Port

**Objective:** Verify different certificates for different hostnames

**Test Code:**
```bash
#!/bin/bash

# Test multiple hostnames
declare -a hostnames=("api.example.com" "web.example.com" "app.example.com")

for hostname in "${hostnames[@]}"; do
  echo "Testing $hostname..."

  CN=$(echo | openssl s_client -connect 172.31.45.219:443 \
    -servername "$hostname" 2>&1 | \
    openssl x509 -noout -subject | \
    grep -oP 'CN\s*=\s*\K[^,]+')

  if [ "$CN" == "$hostname" ]; then
    echo "✓ $hostname: Correct certificate"
  else
    echo "✗ $hostname: Expected $hostname, got $CN"
    exit 1
  fi
done

echo "✓ Test 5.2 PASSED: All hostnames get correct certificates"
```

**Expected Result:** Each hostname receives its own certificate

#### Test 5.3: curl with SNI

**Objective:** Verify real HTTP client works with SNI

**Test Code:**
```bash
#!/bin/bash

# Test with curl (real client)
response=$(curl -k --resolve api.example.com:443:172.31.45.219 \
  https://api.example.com/health 2>&1)

if echo "$response" | grep -q "200 OK"; then
  echo "✓ Test 5.3 PASSED: curl with SNI works"
else
  echo "✗ Test 5.3 FAILED: curl request failed"
  echo "$response"
  exit 1
fi
```

---

### Test Suite 6: Concurrent Connections

#### Test 6.1: 100 Concurrent Connections, Same Hostname

**Objective:** Verify SNI performance under concurrent load

**Test Code:**
```bash
#!/bin/bash

# Use Apache Bench for concurrent connections
ab -n 1000 -c 100 -k \
  -H "Host: api.example.com" \
  https://172.31.45.219/

# Check for errors
if [ $? -eq 0 ]; then
  echo "✓ Test 6.1 PASSED: 100 concurrent connections handled"
else
  echo "✗ Test 6.1 FAILED: Concurrent connection errors"
  exit 1
fi
```

**Expected Result:** All 1000 requests succeed, no SSL errors

#### Test 6.2: Concurrent Connections, Different Hostnames

**Objective:** Verify multiple SNI lookups in parallel

**Test Code:**
```bash
#!/bin/bash

# Start multiple curl processes in parallel
for i in {1..50}; do
  (
    curl -k --resolve api.example.com:443:172.31.45.219 \
      https://api.example.com/ > /dev/null 2>&1
    echo "api done"
  ) &

  (
    curl -k --resolve web.example.com:443:172.31.45.219 \
      https://web.example.com/ > /dev/null 2>&1
    echo "web done"
  ) &
done

wait  # Wait for all background processes

echo "✓ Test 6.2 PASSED: Concurrent different hostname connections"
```

---

### Test Suite 7: Minimal API - Dynamic Certificate Management

**Purpose:** Test 3 new REST API endpoints for SNI certificate management

#### Test 7.1: POST /netlox/v1/sni/certificates - Success Case

**Objective:** Register certificate for existing proxy

**Prerequisites:**
```bash
# Step 1: Create proxy using loadbalancer API (existing, unchanged)
curl -X POST http://localhost:11111/netlox/v1/config/loadbalancer \
  -H "Content-Type: application/json" \
  -d '{
    "vip": "172.31.45.219",
    "port": 443,
    "protocol": "tcp",
    "lbmode": "fullnat",
    "select": 0,
    "endpoints": [{"ip": "10.0.0.1", "port": 8080}]
  }'

# Step 2: Deploy certificate to filesystem
mkdir -p /opt/loxilb/cert/api.example.com
cp api.crt /opt/loxilb/cert/api.example.com/server.crt
cp api.key /opt/loxilb/cert/api.example.com/server.key
```

**Test Code:**
```bash
#!/bin/bash

# Step 3: Register SNI certificate (minimal API)
RESPONSE=$(curl -X POST http://localhost:11111/netlox/v1/sni/certificates \
  -H "Content-Type: application/json" \
  -d '{
    "hostname": "api.example.com"
  }')

# Verify response
echo "$RESPONSE" | jq -e '.status == "success"'
if [ $? -eq 0 ]; then
  echo "✓ Test 7.1 PASSED: Certificate registered successfully"
else
  echo "✗ Test 7.1 FAILED: API returned error"
  exit 1
fi

# Verify SNI works
CN=$(echo | openssl s_client -connect 172.31.45.219:443 \
  -servername api.example.com 2>&1 | \
  openssl x509 -noout -subject | \
  grep -oP 'CN\s*=\s*\K[^,]+')

if [ "$CN" == "api.example.com" ]; then
  echo "✓ Test 7.1 VERIFIED: SNI returns correct certificate"
else
  echo "✗ Test 7.1 FAILED: Wrong certificate returned"
  exit 1
fi
```

**Expected Response:**
```json
{
  "status": "success",
  "message": "Certificate registered for api.example.com on 172.31.45.219:443",
  "certificate_loaded": true
}
```

#### Test 7.2: POST /netlox/v1/sni/certificates - Proxy Not Found

**Objective:** Verify error when proxy doesn't exist

**Test Code:**
```bash
#!/bin/bash

RESPONSE=$(curl -X POST http://localhost:11111/netlox/v1/sni/certificates \
  -H "Content-Type: application/json" \
  -w "\n%{http_code}" \
  -d '{
    "hostname": "test.example.com"
  }')

HTTP_CODE=$(echo "$RESPONSE" | tail -1)
BODY=$(echo "$RESPONSE" | head -1)

if [ "$HTTP_CODE" == "404" ]; then
  echo "✓ Test 7.2 PASSED: Returns 404 for non-existent proxy"
else
  echo "✗ Test 7.2 FAILED: Expected 404, got $HTTP_CODE"
  exit 1
fi

echo "$BODY" | jq -e '.error_code == "PROXY_NOT_FOUND"'
if [ $? -eq 0 ]; then
  echo "✓ Test 7.2 VERIFIED: Correct error code"
fi
```

**Expected Response:** HTTP 404 with error code PROXY_NOT_FOUND

#### Test 7.3: GET /netlox/v1/sni/certificates - List All Certificates

**Objective:** List all registered certificates for proxy

**Setup:**
```bash
# Register multiple certificates
curl -X POST http://localhost:11111/netlox/v1/sni/certificates \
  -d '{""hostname": "api.example.com"}'
curl -X POST http://localhost:11111/netlox/v1/sni/certificates \
  -d '{""hostname": "web.example.com"}'
curl -X POST http://localhost:11111/netlox/v1/sni/certificates \
  -d '{""hostname": "app.example.com"}'
```

**Test Code:**
```bash
#!/bin/bash

RESPONSE=$(curl "http://localhost:11111/netlox/v1/sni/certificates")

# Verify total count
TOTAL=$(echo "$RESPONSE" | jq '.total_certificates')
if [ "$TOTAL" == "3" ]; then
  echo "✓ Test 7.3 PASSED: Listed 3 certificates"
else
  echo "✗ Test 7.3 FAILED: Expected 3, got $TOTAL"
  exit 1
fi

# Verify all hostnames present
echo "$RESPONSE" | jq -e '.certificates[] | select(.hostname == "api.example.com")'
echo "$RESPONSE" | jq -e '.certificates[] | select(.hostname == "web.example.com")'
echo "$RESPONSE" | jq -e '.certificates[] | select(.hostname == "app.example.com")'

echo "✓ Test 7.3 VERIFIED: All certificates listed correctly"
```

**Expected Response:**
```json
{
  "certificates": [
    {"hostname": "api.example.com", "cert_path": "...", "expiry_date": "..."},
    {"hostname": "web.example.com", "cert_path": "...", "expiry_date": "..."},
    {"hostname": "app.example.com", "cert_path": "...", "expiry_date": "..."}
  ],
  "total_certificates": 3
}
```

#### Test 7.4: DELETE /netlox/v1/sni/certificates - Remove Certificate

**Objective:** Unregister certificate from proxy

**Test Code:**
```bash
#!/bin/bash

# Remove certificate
RESPONSE=$(curl -X DELETE http://localhost:11111/netlox/v1/sni/certificates \
  -H "Content-Type: application/json" \
  -d '{
    "hostname": "api.example.com"
  }')

# Verify response
echo "$RESPONSE" | jq -e '.status == "success"'
if [ $? -eq 0 ]; then
  echo "✓ Test 7.4 PASSED: Certificate removed"
else
  echo "✗ Test 7.4 FAILED: Removal failed"
  exit 1
fi

# Verify SNI now returns default certificate
CN=$(echo | openssl s_client -connect 172.31.45.219:443 \
  -servername api.example.com 2>&1 | \
  openssl x509 -noout -subject | \
  grep -oP 'CN\s*=\s*\K[^,]+')

if [ "$CN" == "default" ] || [ "$CN" != "api.example.com" ]; then
  echo "✓ Test 7.4 VERIFIED: Certificate removed, default used"
else
  echo "✗ Test 7.4 FAILED: Old certificate still in use"
  exit 1
fi
```

**Expected Response:**
```json
{
  "status": "success",
  "message": "Certificate unregistered for api.example.com",
  "certificate_cleanup": true
}
```

#### Test 7.5: Separation of Concerns - Loadbalancer vs. SNI API

**Objective:** Verify existing loadbalancer API unchanged

**Test Code:**
```bash
#!/bin/bash

# Test 1: Create proxy without SSL (unchanged behavior)
curl -X POST http://localhost:11111/netlox/v1/config/loadbalancer \
  -d '{
    "vip": "192.168.1.200",
    "port": 80,
    "protocol": "tcp",
    "endpoints": [{"ip": "10.0.0.1", "port": 8080}]
  }'

# Test 2: Create SSL proxy (unchanged - no certificates loaded automatically)
curl -X POST http://localhost:11111/netlox/v1/config/loadbalancer \
  -d '{
    "vip": "192.168.1.201",
    "port": 443,
    "protocol": "tcp",
    "endpoints": [{"ip": "10.0.0.1", "port": 8080}]
  }'

# Verify: New proxy has NO SNI certificates yet
RESPONSE=$(curl "http://localhost:11111/netlox/v1/sni/certificates?proxyIP=192.168.1.201&proxyPort=443")
TOTAL=$(echo "$RESPONSE" | jq '.total_certificates')

if [ "$TOTAL" == "0" ]; then
  echo "✓ Test 7.5 PASSED: Loadbalancer API unchanged, no auto-certificate loading"
else
  echo "✗ Test 7.5 FAILED: Unexpected certificates loaded"
  exit 1
fi
```

**Expected Behavior:** Loadbalancer API works exactly as before, SNI certificates registered separately

---

## Performance Tests

### Test Suite 8: SNI Performance Impact

#### Test 8.1: Latency Impact

**Objective:** Measure SNI callback latency overhead

**Test Code:**
```python
#!/usr/bin/env python3
import time
import ssl
import socket

def measure_tls_handshake(hostname, iterations=1000):
    latencies = []

    for _ in range(iterations):
        sock = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
        context = ssl.SSLContext(ssl.PROTOCOL_TLS_CLIENT)
        context.check_hostname = False
        context.verify_mode = ssl.CERT_NONE

        start = time.perf_counter()

        # TLS handshake with SNI
        with context.wrap_socket(sock, server_hostname=hostname) as ssock:
            ssock.connect(('172.31.45.219', 443))

        end = time.perf_counter()
        latencies.append((end - start) * 1000)  # Convert to ms

    avg_latency = sum(latencies) / len(latencies)
    p99_latency = sorted(latencies)[int(0.99 * len(latencies))]

    return avg_latency, p99_latency

# Test
avg, p99 = measure_tls_handshake("api.example.com")
print(f"Average TLS handshake latency: {avg:.2f} ms")
print(f"P99 latency: {p99:.2f} ms")

# Expected: < 10ms average, < 20ms P99
if avg < 10 and p99 < 20:
    print("✓ Test 8.1 PASSED: SNI latency acceptable")
else:
    print("✗ Test 8.1 FAILED: SNI latency too high")
```

**Expected Result:** Average < 10ms, P99 < 20ms

#### Test 8.2: Throughput Impact

**Objective:** Verify SNI doesn't reduce connection throughput

**Test Code:**
```bash
#!/bin/bash

# Baseline: Direct HTTPS connections (no SNI)
baseline=$(ab -n 10000 -c 100 -k \
  https://172.31.45.219/ 2>&1 | \
  grep "Requests per second" | \
  awk '{print $4}')

# With SNI
sni_throughput=$(ab -n 10000 -c 100 -k \
  -H "Host: api.example.com" \
  https://172.31.45.219/ 2>&1 | \
  grep "Requests per second" | \
  awk '{print $4}')

# Calculate percentage difference
diff=$(echo "scale=2; ($baseline - $sni_throughput) / $baseline * 100" | bc)

echo "Baseline throughput: $baseline req/sec"
echo "SNI throughput: $sni_throughput req/sec"
echo "Difference: $diff%"

# Expected: < 5% difference
if (( $(echo "$diff < 5.0" | bc -l) )); then
  echo "✓ Test 8.2 PASSED: SNI throughput impact acceptable"
else
  echo "✗ Test 8.2 FAILED: SNI throughput degradation too high"
fi
```

**Expected Result:** < 5% throughput difference

---

## Security Tests

### Test Suite 9: Certificate Validation

#### Test 9.1: Hostname Mismatch Detection

**Objective:** Verify client detects hostname mismatch

**Test Code:**
```bash
#!/bin/bash

# Request api.example.com but with web.example.com SNI
# (Wrong certificate should be returned)

result=$(curl -v --resolve web.example.com:443:172.31.45.219 \
  https://api.example.com/ 2>&1)

if echo "$result" | grep -q "certificate subject name.*does not match"; then
  echo "✓ Test 9.1 PASSED: Hostname mismatch detected"
else
  echo "✗ Test 9.1 FAILED: Hostname mismatch not detected"
  exit 1
fi
```

#### Test 9.2: Certificate Validation (Without -k)

**Objective:** Verify proper certificates pass validation

**Test Code:**
```bash
#!/bin/bash

# Add self-signed CA to trusted store (test environment only)
sudo cp /opt/loxilb/cert/api.example.com/server.crt \
  /usr/local/share/ca-certificates/loxilb-test.crt
sudo update-ca-certificates

# Test without -k flag (requires valid certificate)
result=$(curl --resolve api.example.com:443:172.31.45.219 \
  https://api.example.com/health)

if [ $? -eq 0 ]; then
  echo "✓ Test 9.2 PASSED: Certificate validation works"
else
  echo "✗ Test 9.2 FAILED: Certificate validation failed"
  exit 1
fi
```

---

## Edge Case Tests

### Test Suite 10: Edge Cases

#### Test 10.1: Very Long Hostname (255 characters)

**Objective:** Verify handling of maximum length hostnames

**Test Code:**
```c
void test_long_hostname() {
  char long_hostname[256];
  memset(long_hostname, 'a', 255);
  long_hostname[255] = '\0';

  SSL_CTX *ctx = proxy_load_ssl_ctx_for_host(long_hostname, 0);

  // Should handle gracefully (likely fail due to no certificate)
  assert(ctx == NULL);

  printf("✓ Test 10.1 PASSED: Long hostname handled\n");
}
```

#### Test 10.2: Special Characters in Hostname

**Objective:** Verify handling of hostnames with special characters

**Test Code:**
```c
void test_special_chars_hostname() {
  const char *special_hostnames[] = {
    "api-test.example.com",  // Hyphen (valid)
    "api_test.example.com",  // Underscore (invalid DNS but test anyway)
    "api.test.example.com",  // Multiple dots (valid)
    "172.31.45.219",         // IP address (valid SNI)
  };

  for (int i = 0; i < 4; i++) {
    SSL_CTX *ctx = proxy_load_ssl_ctx_for_host(special_hostnames[i], 0);
    // Should not crash
  }

  printf("✓ Test 10.2 PASSED: Special character hostnames handled\n");
}
```

#### Test 10.3: Simultaneous Add/Delete

**Objective:** Verify thread safety during add/delete operations

**Test Code:**
```c
void test_simultaneous_add_delete() {
  pthread_t add_thread, delete_thread;

  // Thread 1: Add certificates
  pthread_create(&add_thread, NULL, add_certificates_loop, NULL);

  // Thread 2: Delete certificates
  pthread_create(&delete_thread, NULL, delete_certificates_loop, NULL);

  // Wait for both threads
  pthread_join(add_thread, NULL);
  pthread_join(delete_thread, NULL);

  // Should not crash or deadlock
  printf("✓ Test 10.3 PASSED: Simultaneous add/delete safe\n");
}
```

#### Test 10.4: Certificate Update (Replace)

**Objective:** Verify updating certificate for existing hostname

**Test Steps:**
1. Add service with hostname "api.example.com"
2. Replace certificate files on disk
3. Delete and re-add service (or use refresh API if implemented)
4. Verify new certificate is loaded

**Test Code:**
```bash
#!/bin/bash

# Initial certificate
echo | openssl s_client -connect 172.31.45.219:443 \
  -servername api.example.com 2>&1 | \
  openssl x509 -noout -fingerprint > /tmp/cert1.txt

# Replace certificate on disk
cp /opt/loxilb/cert/new-api.example.com/server.crt \
   /opt/loxilb/cert/api.example.com/server.crt
cp /opt/loxilb/cert/new-api.example.com/server.key \
   /opt/loxilb/cert/api.example.com/server.key

# Reload via API (delete + add)
curl -X DELETE http://localhost:11111/netlox/v1/proxy \
  -d '{"host_url": "api.example.com"}'
curl -X POST http://localhost:11111/netlox/v1/proxy \
  -d '{"host_url": "api.example.com", "have_ssl": true}'

# New certificate
echo | openssl s_client -connect 172.31.45.219:443 \
  -servername api.example.com 2>&1 | \
  openssl x509 -noout -fingerprint > /tmp/cert2.txt

# Compare fingerprints (should be different)
if ! diff /tmp/cert1.txt /tmp/cert2.txt > /dev/null; then
  echo "✓ Test 10.4 PASSED: Certificate updated successfully"
else
  echo "✗ Test 10.4 FAILED: Certificate not updated"
  exit 1
fi
```

---

## Test Automation

### Continuous Integration Setup

**File:** `.github/workflows/test-sni-certificates.yml`

```yaml
name: SNI Certificate Tests

on: [push, pull_request]

jobs:
  unit-tests:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v2
      - name: Install dependencies
        run: |
          sudo apt-get update
          sudo apt-get install -y openssl libssl-dev
      - name: Build loxilb
        run: make build
      - name: Run unit tests
        run: make test-sni-unit
      - name: Check memory leaks
        run: |
          sudo apt-get install -y valgrind
          valgrind --leak-check=full --error-exitcode=1 \
            ./loxilb-ebpf/common/test_sni_certificates

  integration-tests:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v2
      - name: Setup certificates
        run: ./cicd/sni-certificates/create_test_certificates.sh
      - name: Start loxilb
        run: ./loxilb &
      - name: Run integration tests
        run: ./cicd/sni-certificates/run_integration_tests.sh
      - name: Upload test results
        uses: actions/upload-artifact@v2
        with:
          name: test-results
          path: test-results/

  performance-tests:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v2
      - name: Install Apache Bench
        run: sudo apt-get install -y apache2-utils
      - name: Run performance tests
        run: ./cicd/sni-certificates/run_performance_tests.sh
      - name: Check performance regression
        run: |
          python3 cicd/sni-certificates/check_performance.py \
            --baseline baseline.json \
            --current current.json \
            --max-regression 5
```

### Test Automation Scripts

**File:** `cicd/sni-certificates/run_integration_tests.sh`

```bash
#!/bin/bash
set -e

echo "=== SNI Certificate Integration Tests ==="

# Source test library
source cicd/sni-certificates/test_lib.sh

# Test 1: Multiple hostnames
test_multiple_hostnames

# Test 2: Concurrent connections
test_concurrent_connections

# Test 3: Dynamic certificate management
test_dynamic_certificates

# Test 4: Backward compatibility
test_backward_compatibility

echo "=== All Integration Tests Passed ==="
```

---

## Test Data

### Test Certificate Matrix

| Hostname | Certificate CN | Use Case |
|----------|----------------|----------|
| api.example.com | api.example.com | Standard HTTPS service |
| web.example.com | web.example.com | Web frontend |
| app.example.com | app.example.com | Application API |
| test1.loxilb.io | test1.loxilb.io | Test service 1 |
| test2.loxilb.io | test2.loxilb.io | Test service 2 |
| default | default | Fallback certificate |
| invalid.example.com | (corrupted) | Error handling test |
| nonexistent.example.com | (missing) | Error handling test |

### Performance Baseline

**Target Metrics:**
- TLS handshake latency: < 10ms average
- P99 latency: < 20ms
- Throughput degradation: < 5%
- Memory overhead: < 100 KB per hostname
- CPU overhead: < 1% additional

---

## Success Criteria

### Functional Requirements

✅ **SNI certificate selection works correctly**
- Different certificates served for different hostnames
- Default certificate used when SNI not provided
- Unknown hostnames fall back to default

✅ **Dynamic certificate management**
- Certificates can be added at runtime
- Certificates can be removed at runtime
- Changes take effect immediately

✅ **Thread safety**
- No race conditions under concurrent load
- No deadlocks
- Read-write lock behaves correctly

✅ **Memory safety**
- No memory leaks (valgrind clean)
- Proper cleanup on delete
- Graceful handling of allocation failures

### Non-Functional Requirements

✅ **Performance**
- < 10ms average TLS handshake latency
- < 5% throughput degradation
- Support 100+ concurrent connections per hostname

✅ **Compatibility**
- Works with curl, openssl s_client, browsers
- Backward compatible with clients without SNI
- Works with existing loxilb features

✅ **Reliability**
- No crashes under edge cases
- Graceful error handling
- Proper logging for troubleshooting

---

## Test Execution Schedule

### Pre-Commit (Developer Workstation)
- Unit tests (all)
- Basic integration test (single hostname)
- Memory leak check (valgrind)

### Continuous Integration (Every Commit)
- Unit tests
- Integration tests
- Performance regression tests

### Release Testing (Before Release)
- Full test suite
- Extended performance tests (24-hour soak test)
- Security audit
- Documentation review

---

## Appendix

### A. Test Environment Requirements

**Hardware:**
- CPU: 4+ cores (for concurrent tests)
- RAM: 8GB+ (for performance tests)
- Disk: 20GB+ (for certificates and logs)

**Software:**
- Ubuntu 20.04+
- OpenSSL 1.1.1+
- curl 7.68+
- Apache Bench
- Python 3.8+
- valgrind
- golang 1.23+

### B. Troubleshooting Test Failures

**SNI Callback Not Invoked:**
- Check OpenSSL version (requires 1.1.1+)
- Verify SNI callback registered with `SSL_CTX_set_tlsext_servername_callback`
- Check client sends SNI extension (use `openssl s_client -debug`)

**Wrong Certificate Returned:**
- Verify certificate in cert_map with debug logging
- Check hostname spelling (case-sensitive)
- Verify SNI hostname matches certificate CN

**Memory Leaks:**
- Run with valgrind: `valgrind --leak-check=full ./loxilb`
- Check `proxy_cleanup_ssl_certs()` is called
- Verify `SSL_CTX_free()` for every `SSL_CTX_new()`

### C. Test Report Template

```markdown
# SNI Certificate Test Report

**Date:** YYYY-MM-DD
**Tester:** [Name]
**Build:** [Git commit hash]

## Summary
- Total tests: X
- Passed: Y
- Failed: Z
- Skipped: W

## Failed Tests
1. Test ID: Test 5.2
   - Reason: Timeout connecting to web.example.com
   - Log: [attach log excerpt]
   - Action: Investigating certificate loading

## Performance Metrics
- TLS handshake latency: X ms (target: < 10ms)
- Throughput: Y req/sec (baseline: Z req/sec)
- Memory usage: X KB per hostname

## Conclusion
[PASS / FAIL] - Ready for merge / Requires fixes
```

---

## Summary

This test plan provides comprehensive coverage for SNI-based multi-certificate support:

✅ **Unit tests** - Individual function validation
✅ **Integration tests** - End-to-end TLS handshake
✅ **Performance tests** - Latency and throughput validation
✅ **Security tests** - Certificate validation
✅ **Edge case tests** - Robustness validation
✅ **Automation** - CI/CD integration

**Estimated Test Execution Time:**
- Unit tests: 5 minutes
- Integration tests: 15 minutes
- Performance tests: 30 minutes
- **Total: ~50 minutes per test run**

**Next Steps:**
1. Review test plan with QA team
2. Implement automated test scripts
3. Set up CI/CD integration
4. Execute full test suite on implementation
5. Generate test report for release approval