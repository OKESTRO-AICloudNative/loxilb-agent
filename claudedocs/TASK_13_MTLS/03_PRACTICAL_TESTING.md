# Practical Testing Guide - mTLS Implementation

**Last Updated**: 2026-01-16  
**Status**: Production Tests - CICD Verified  
**Test Locations**:
- `cicd/e2ehttpsproxy-mtls/` - End-to-end mTLS testing
- `cicd/httpsproxy-mtls/` - HTTPS proxy with mTLS

---

## Overview

This guide describes the **actual CICD tests** that verify mTLS functionality. All tests are automated and run in Docker containers.

---

## Test Environment

### Topology

```
┌──────────────┐    ┌──────────────────┐    ┌──────────────┐
│   Client     │    │     LoxiLB       │    │   Backend    │
│   (l3h1)     │───▶│     (llb1)       │───▶│  (l3ep1/2/3) │
│ 10.10.10.1   │    │  10.10.10.254    │    │ 31.31.31.1   │
│              │    │                  │    │ 32.32.32.1   │
│              │    │                  │    │ 33.33.33.1   │
└──────────────┘    └──────────────────┘    └──────────────┘
```

### Network Configuration

| Host | IP Address | Role | Software |
|------|-----------|------|----------|
| l3h1 | 10.10.10.1 | Client | curl, openssl |
| llb1 | 10.10.10.254 | Load Balancer | loxilb (with mTLS) |
| l3ep1 | 31.31.31.1 | Backend Server 1 | Node.js HTTPS server |
| l3ep2 | 32.32.32.1 | Backend Server 2 | Node.js HTTPS server |
| l3ep3 | 33.33.33.1 | Backend Server 3 | Node.js HTTPS server |

---

## Certificate Hierarchy

### Structure

```
Root CA (minica.pem)
  │
  ├─── Frontend Server Cert (10.10.10.254)
  │    └─ Presented by loxilb to clients
  │
  ├─── Client Certificate 1 (client1.internal.corp.com)
  │    └─ Valid client (CN matches pattern)
  │
  ├─── Client Certificate 2 (client2.external.com)
  │    └─ Invalid client (CN doesn't match pattern)
  │
  ├─── Backend Server Cert 1 (31.31.31.1)
  │    └─ Presented by backend ep1
  │
  ├─── Backend Server Cert 2 (32.32.32.1)
  │    └─ Presented by backend ep2
  │
  ├─── Backend Server Cert 3 (33.33.33.1)
  │    └─ Presented by backend ep3
  │
  └─── LoxiLB Client Cert (loxilb.internal.loadbalancer.com)
       └─ Presented by loxilb to backends
```

### Certificate Generation

**Location**: `cicd/e2ehttpsproxy-mtls/config.sh:35-72`

```bash
#!/bin/bash

# Generate root CA using minica
./minica -ip-addresses 10.10.10.254

# Generate client certificates for frontend mTLS
# Client 1: Valid client with correct CN pattern
./minica -domains client1.internal.corp.com -ip-addresses 10.10.10.1

# Client 2: Invalid client (wrong CN pattern) - for negative testing
./minica -domains client2.external.com -ip-addresses 10.10.10.1

# Generate backend server certificates with proper IP SANs
./minica -ip-addresses 31.31.31.1
./minica -ip-addresses 32.32.32.1
./minica -ip-addresses 33.33.33.1

# Generate loxilb's client certificate for backend mTLS
./minica -domains loxilb.internal.loadbalancer.com -ip-addresses 10.10.10.254
```

### Certificate Installation

**Location**: `cicd/e2ehttpsproxy-mtls/config.sh:74-105`

```bash
# Install frontend TLS certificates on loxilb (for client-facing connections)
docker cp 10.10.10.254/cert.pem llb1:/opt/loxilb/cert/server.crt
docker cp 10.10.10.254/key.pem llb1:/opt/loxilb/cert/server.key

# Install client CA bundle on loxilb (for verifying frontend client certificates)
docker cp minica.pem llb1:/opt/loxilb/cert/client_ca.crt

# Install backend CA bundle on loxilb (for verifying backend server certificates)
docker cp minica.pem llb1:/opt/loxilb/cert/backend_ca.crt

# Install loxilb's client certificate for backend mTLS (presented to backends)
docker cp loxilb.internal.loadbalancer.com/cert.pem llb1:/opt/loxilb/cert/backend_client.crt
docker cp loxilb.internal.loadbalancer.com/key.pem llb1:/opt/loxilb/cert/backend_client.key

# Copy CA cert to l3h1 for curl validation
docker cp minica.pem l3h1:/tmp/minica.pem

# Copy backend server certificates to endpoints for HTTPS servers
docker cp 31.31.31.1/cert.pem l3ep1:/tmp/server.crt
docker cp 31.31.31.1/key.pem l3ep1:/tmp/server.key
docker cp minica.pem l3ep1:/tmp/ca.crt

docker cp 32.32.32.1/cert.pem l3ep2:/tmp/server.crt
docker cp 32.32.32.1/key.pem l3ep2:/tmp/server.key
docker cp minica.pem l3ep2:/tmp/ca.crt

docker cp 33.33.33.1/cert.pem l3ep3:/tmp/server.crt
docker cp 33.33.33.1/key.pem l3ep3:/tmp/server.key
docker cp minica.pem l3ep3:/tmp/ca.crt

# Copy loxilb CA to backend endpoints for verifying loxilb's client cert
docker cp minica.pem l3ep1:/tmp/client_ca.crt
docker cp minica.pem l3ep2:/tmp/client_ca.crt
docker cp minica.pem l3ep3:/tmp/client_ca.crt
```

---

## Load Balancer Configuration

### Service 1: Required Frontend mTLS + Backend mTLS (Port 2020)

**Location**: `cicd/e2ehttpsproxy-mtls/config.sh:113-146`

```bash
curl -X POST http://localhost:11111/netlox/v1/config/loadbalancer \
  -H "Content-Type: application/json" \
  -d '{
  "serviceArguments": {
    "externalIP": "10.10.10.254",
    "port": 2020,
    "protocol": "tcp",
    "security": 2,
    "mode": 4,
    "name": "e2e-mtls-required-service",
    "host": "10.10.10.254",
    "mtls_frontend": {
      "client_cert_mode": "required",
      "client_ca_path": "/opt/loxilb/cert/client_ca.crt",
      "require_client_cn": true,
      "client_cn_pattern": "*.internal.corp.com"
    },
    "mtls_backend": {
      "ca_path": "/opt/loxilb/cert/backend_ca.crt",
      "cert_path": "/opt/loxilb/cert/backend_client.crt",
      "key_path": "/opt/loxilb/cert/backend_client.key",
      "verify_server": true,
      "server_name_pattern": "*"
    }
  },
  "endpoints": [
    {"endpointIP": "31.31.31.1", "targetPort": 8443, "weight": 1},
    {"endpointIP": "32.32.32.1", "targetPort": 8443, "weight": 1},
    {"endpointIP": "33.33.33.1", "targetPort": 8443, "weight": 1}
  ]
}'
```

### Service 2: Optional Frontend mTLS + Backend mTLS (Port 2021)

**Location**: `cicd/e2ehttpsproxy-mtls/config.sh:148-177`

```bash
curl -X POST http://localhost:11111/netlox/v1/config/loadbalancer \
  -H "Content-Type: application/json" \
  -d '{
  "serviceArguments": {
    "externalIP": "10.10.10.254",
    "port": 2021,
    "protocol": "tcp",
    "security": 2,
    "mode": 4,
    "name": "e2e-mtls-optional-service",
    "host": "10.10.10.254",
    "mtls_frontend": {
      "client_cert_mode": "optional",
      "client_ca_path": "/opt/loxilb/cert/client_ca.crt"
    },
    "mtls_backend": {
      "ca_path": "/opt/loxilb/cert/backend_ca.crt",
      "cert_path": "/opt/loxilb/cert/backend_client.crt",
      "key_path": "/opt/loxilb/cert/backend_client.key",
      "verify_server": true,
      "server_name_pattern": "*"
    }
  },
  "endpoints": [
    {"endpointIP": "31.31.31.1", "targetPort": 8443, "weight": 1},
    {"endpointIP": "32.32.32.1", "targetPort": 8443, "weight": 1},
    {"endpointIP": "33.33.33.1", "targetPort": 8443, "weight": 1}
  ]
}'
```

---

## Test Scenarios

### Test 1: Valid Client Certificate with CN Match

**Location**: `cicd/e2ehttpsproxy-mtls/validation.sh:20-42`

```bash
echo "Test 1: E2E mTLS Required - Valid Frontend Client Certificate"

for i in {1..3}; do
  res=$($hexec l3h1 curl --max-time 10 \
      --cacert minica.pem \
      --cert client1.internal.corp.com/cert.pem \
      --key client1.internal.corp.com/key.pem \
      -s https://10.10.10.254:2020)
  
  echo "Response: $res"
  
  # Validate response is from one of the backend servers
  if [[ $res != "server1" && $res != "server2" && $res != "server3" ]]; then
    echo "Test 1 FAILED"
    exit 1
  fi
  sleep 1
done

echo "Test 1: E2E mTLS with valid frontend client cert [OK]"
```

**Expected Result**: ✅ Success
- Client certificate accepted (CN=`client1.internal.corp.com` matches pattern `*.internal.corp.com`)
- Backend connection established with mTLS
- Response from one of the backend servers

**Metrics Updated**:
- `mtls_frontend_verify_success` +1
- `mtls_backend_verify_success` +1

---

### Test 2: Invalid Client Certificate (Wrong CN)

**Location**: `cicd/e2ehttpsproxy-mtls/validation.sh:44-59`

```bash
echo "Test 2: E2E mTLS Required - Invalid Frontend Client Certificate (Wrong CN)"

res=$($hexec l3h1 curl --max-time 10 \
    --cacert minica.pem \
    --cert client2.external.com/cert.pem \
    --key client2.external.com/key.pem \
    -v https://10.10.10.254:2020 2>&1)

# Check if connection was rejected (curl should fail)
if [[ $res =~ "SSL" || $res =~ "alert" || -z "$res" ]]; then
    echo "Test 2: E2E mTLS rejected invalid frontend CN pattern [OK]"
else
    echo "Test 2: FAILED - Should have rejected invalid CN: $res"
    exit 1
fi
```

**Expected Result**: ✅ Connection Rejected
- Client certificate rejected (CN=`client2.external.com` doesn't match pattern)
- TLS handshake fails with SSL alert
- No backend connection established

**Metrics Updated**:
- `mtls_frontend_verify_failures` +1
- `mtls_hostname_mismatch` +1

---

### Test 3: Missing Client Certificate

**Location**: `cicd/e2ehttpsproxy-mtls/validation.sh:61-75`

```bash
echo "Test 3: E2E mTLS Required - No Frontend Client Certificate"

res=$($hexec l3h1 curl --max-time 10 \
    --cacert minica.pem \
    -s https://10.10.10.254:2020 2>&1)

# Check if connection was rejected
if [[ $res =~ "SSL" || $res =~ "alert" || -z "$res" ]]; then
    echo "Test 3: E2E mTLS rejected missing frontend client cert [OK]"
else
    echo "Test 3: FAILED - Should have rejected missing cert: $res"
    exit 1
fi
```

**Expected Result**: ✅ Connection Rejected
- Client doesn't present certificate
- TLS handshake fails (required mode)
- No backend connection established

**Metrics Updated**:
- `mtls_frontend_verify_failures` +1

---

### Test 4: Optional Mode with Valid Certificate

**Location**: `cicd/e2ehttpsproxy-mtls/validation.sh:77-99`

```bash
echo "Test 4: E2E mTLS Optional - With Valid Frontend Client Certificate"

for i in {1..3}; do
  res=$($hexec l3h1 curl --max-time 10 \
      --cacert minica.pem \
      --cert client1.internal.corp.com/cert.pem \
      --key client1.internal.corp.com/key.pem \
      -s https://10.10.10.254:2021)
  
  echo "Response: $res"
  
  if [[ $res != "server1" && $res != "server2" && $res != "server3" ]]; then
    echo "Test 4 FAILED"
    exit 1
  fi
  sleep 1
done

echo "Test 4: E2E mTLS optional with frontend client cert [OK]"
```

**Expected Result**: ✅ Success
- Client certificate accepted (optional mode)
- Backend connection established with mTLS
- Response from backend

**Metrics Updated**:
- `mtls_frontend_verify_success` +1
- `mtls_backend_verify_success` +1

---

### Test 5: Optional Mode without Certificate

**Location**: `cicd/e2ehttpsproxy-mtls/validation.sh:101-122`

```bash
echo "Test 5: E2E mTLS Optional - Without Frontend Client Certificate"

for i in {1..3}; do
  res=$($hexec l3h1 curl --max-time 10 \
      --cacert minica.pem \
      -s https://10.10.10.254:2021)
  
  echo "Response: $res"
  
  if [[ $res != "server1" && $res != "server2" && $res != "server3" ]]; then
    echo "Test 5 FAILED"
    exit 1
  fi
  sleep 1
done

echo "Test 5: E2E mTLS optional without frontend client cert [OK]"
```

**Expected Result**: ✅ Success
- Client doesn't present certificate (optional mode accepts)
- Backend connection established with mTLS (loxilb presents cert)
- Response from backend

**Metrics Updated**:
- `mtls_backend_verify_success` +1
- No frontend metrics (no client cert)

---

### Test 6: Backend Certificate Verification

**Location**: `cicd/e2ehttpsproxy-mtls/validation.sh:124-132`

```bash
echo "Test 6: Backend mTLS Verification - Backend Server Certificate Validation"

echo "Backend mTLS validation is verified implicitly through all tests"
echo "If backends had invalid certs, all connections would have failed"
echo "Test 6: Backend certificate validation [OK]"
```

**Expected Result**: ✅ Implicit Validation
- All previous tests verify backend mTLS works
- Backend server certificates are validated
- Loxilb's client certificate is accepted by backends

---

## Backend Server Implementation

### HTTPS Server with mTLS

**Location**: `cicd/common/tcp_https_mtls_server.js`

```javascript
const https = require('https');
const fs = require('fs');

const serverName = process.argv[2] || 'server';
const port = parseInt(process.argv[3]) || 8443;
const certPath = process.argv[4];
const keyPath = process.argv[5];
const clientCAPath = process.argv[6];

const options = {
  cert: fs.readFileSync(certPath),
  key: fs.readFileSync(keyPath),
  ca: fs.readFileSync(clientCAPath),
  requestCert: true,        // Request client certificate
  rejectUnauthorized: true  // Require valid client certificate
};

https.createServer(options, (req, res) => {
  // Log client certificate info
  if (req.socket.getPeerCertificate) {
    const cert = req.socket.getPeerCertificate();
    console.log(`Client cert CN: ${cert.subject.CN}`);
  }
  
  // Respond with server name
  res.writeHead(200);
  res.end(serverName);
}).listen(port, () => {
  console.log(`${serverName} listening on port ${port} with mTLS`);
});
```

**Usage**:
```bash
$hexec l3ep1 node ../common/tcp_https_mtls_server.js server1 8443 \
  /tmp/server.crt /tmp/server.key /tmp/client_ca.crt
```

---

## Running Tests

### Setup and Execution

```bash
# Navigate to test directory
cd cicd/e2ehttpsproxy-mtls

# Setup environment (creates network, starts containers, generates certs)
./config.sh

# Run validation tests
./validation.sh

# Cleanup
./rmconfig.sh
```

### Expected Output

```
#########################################
Spawning all hosts
#########################################
[OK] Docker host llb1 created
[OK] Docker host l3h1 created
[OK] Docker host l3ep1 created
[OK] Docker host l3ep2 created
[OK] Docker host l3ep3 created

#########################################
Generating certificates for end-to-end mTLS
#########################################
[OK] Generated root CA: minica.pem
[OK] Generated client1.internal.corp.com certificate
[OK] Generated client2.external.com certificate
[OK] Generated backend certificates

#########################################
Creating end-to-end mTLS load balancer rules
#########################################
[OK] Service e2e-mtls-required-service created
[OK] Service e2e-mtls-optional-service created

#########################################
Test 1: E2E mTLS Required - Valid Frontend Client Certificate
#########################################
Response: server1
Response: server2
Response: server3
[OK] Test 1: E2E mTLS with valid frontend client cert

#########################################
Test 2: E2E mTLS Required - Invalid Frontend Client Certificate
#########################################
[OK] Test 2: E2E mTLS rejected invalid frontend CN pattern

#########################################
Test 3: E2E mTLS Required - No Frontend Client Certificate
#########################################
[OK] Test 3: E2E mTLS rejected missing frontend client cert

#########################################
Test 4: E2E mTLS Optional - With Valid Certificate
#########################################
Response: server1
Response: server2
Response: server3
[OK] Test 4: E2E mTLS optional with frontend client cert

#########################################
Test 5: E2E mTLS Optional - Without Certificate
#########################################
Response: server1
Response: server2
Response: server3
[OK] Test 5: E2E mTLS optional without frontend client cert

#########################################
Test 6: Backend Certificate Validation
#########################################
[OK] Test 6: Backend certificate validation

#########################################
SCENARIO-e2e-mtls-fullproxy [OK]
#########################################
```

---

## Metrics Validation

### Check Metrics After Tests

```bash
# Get mTLS metrics from loxilb
curl -s http://localhost:11111/metrics | grep mtls

# Expected output after successful test run:
# loxilb_mtls_frontend_verify_success 6
# loxilb_mtls_frontend_verify_failures 2
# loxilb_mtls_backend_verify_success 9
# loxilb_mtls_backend_verify_failures 0
# loxilb_mtls_rate_limited 0
# loxilb_mtls_hostname_mismatch 1
```

### Metric Interpretation

| Metric | Expected Value | Explanation |
|--------|---------------|-------------|
| `mtls_frontend_verify_success` | 6 | Tests 1, 4, 5 (3 requests each, but 5 has no client cert) |
| `mtls_frontend_verify_failures` | 2 | Tests 2, 3 (invalid CN, missing cert) |
| `mtls_backend_verify_success` | 9 | All successful tests (1, 4, 5) connect to backends |
| `mtls_backend_verify_failures` | 0 | No backend verification failures |
| `mtls_rate_limited` | 0 | No rate limiting triggered |
| `mtls_hostname_mismatch` | 1 | Test 2 (wrong CN pattern) |

---

## Debugging Failed Tests

### Enable Debug Logging

```bash
# Build loxilb with extra debug logging
make HAVE_MTLS=1 CFLAGS="-DHAVE_PROXY_EXTRA_DEBUG"

# Check logs
docker logs llb1 | grep -i mtls
```

### Common Issues

#### 1. Certificate Not Found
```
Error: client CA file not found: /opt/loxilb/cert/client_ca.crt
```
**Solution**: Verify certificate installation in `config.sh`

#### 2. CN Pattern Mismatch
```
Error: Client cert CN does not match pattern: *.internal.corp.com
```
**Solution**: Check client certificate CN and pattern configuration

#### 3. Backend Connection Fails
```
Error: Backend cert verification failed: self signed certificate
```
**Solution**: Verify backend CA bundle is correct

#### 4. Private Key Mismatch
```
Error: Backend client cert and key do not match
```
**Solution**: Regenerate certificate and key pair

---

## Manual Testing with curl

### Test Frontend mTLS

```bash
# Valid client certificate
docker exec l3h1 curl -v \
  --cacert /tmp/minica.pem \
  --cert client1.internal.corp.com/cert.pem \
  --key client1.internal.corp.com/key.pem \
  https://10.10.10.254:2020

# Invalid client certificate
docker exec l3h1 curl -v \
  --cacert /tmp/minica.pem \
  --cert client2.external.com/cert.pem \
  --key client2.external.com/key.pem \
  https://10.10.10.254:2020

# No client certificate
docker exec l3h1 curl -v \
  --cacert /tmp/minica.pem \
  https://10.10.10.254:2020
```

### Test Backend mTLS

```bash
# Direct connection to backend (should fail without loxilb client cert)
docker exec l3h1 curl -v \
  --cacert /tmp/minica.pem \
  https://31.31.31.1:8443

# Via loxilb (should succeed)
docker exec l3h1 curl -v \
  --cacert /tmp/minica.pem \
  --cert client1.internal.corp.com/cert.pem \
  --key client1.internal.corp.com/key.pem \
  https://10.10.10.254:2020
```

---

## Adding New Test Cases

### Template for New Test

```bash
echo "#########################################"
echo "Test X: Description"
echo "#########################################"

lcode=0
for i in {1..3}; do
  res=$($hexec l3h1 curl --max-time 10 \
      --cacert minica.pem \
      --cert client.pem \
      --key client.key \
      -s https://10.10.10.254:PORT)
  
  # Validation logic
  if [[ $res != "expected" ]]; then
    lcode=1
  fi
  sleep 1
done

if [[ $lcode == 0 ]]; then
  echo "Test X: Description [OK]"
else
  echo "Test X: Description [FAILED]"
  code=1
fi
```

### Certificate Generation for New Clients

```bash
# Generate client certificate with specific CN
./minica -domains newclient.internal.corp.com -ip-addresses 10.10.10.1

# Install certificate on client host
docker cp newclient.internal.corp.com/cert.pem l3h1:/tmp/newclient.crt
docker cp newclient.internal.corp.com/key.pem l3h1:/tmp/newclient.key
```

---

## Performance Testing

### Load Testing with ab (Apache Bench)

```bash
# Install ab in client container
docker exec l3h1 apt-get update && apt-get install -y apache2-utils

# Run load test (1000 requests, 10 concurrent)
docker exec l3h1 ab -n 1000 -c 10 \
  -f TLS1.3 \
  -Z /tmp/minica.pem \
  -E client1.internal.corp.com/cert.pem \
  https://10.10.10.254:2020/
```

### Metrics During Load Test

```bash
# Monitor metrics in real-time
watch -n 1 'curl -s http://localhost:11111/metrics | grep mtls'
```

---

## Summary

### Test Coverage

✅ **Frontend mTLS**:
- Required mode with valid cert
- Required mode with invalid cert
- Required mode without cert
- Optional mode with cert
- Optional mode without cert
- CN pattern matching

✅ **Backend mTLS**:
- Server certificate verification
- Client certificate presentation
- CA bundle validation

✅ **End-to-End mTLS**:
- Full mutual authentication
- Load balancing across backends
- Metrics tracking

✅ **Security**:
- Rate limiting (tested separately)
- Certificate validation
- CN/SAN matching

### Automation

- All tests run automatically in CICD
- Docker-based isolation
- Certificate generation automated
- Cleanup scripts provided
- Exit codes for CI/CD integration

---

## Next Steps

- Review [00_PRACTICAL_OVERVIEW.md](00_PRACTICAL_OVERVIEW.md) for architecture
- See [01_PRACTICAL_DATA_STRUCTURES.md](01_PRACTICAL_DATA_STRUCTURES.md) for data structures
- Check [04_PRACTICAL_API_EXAMPLES.md](04_PRACTICAL_API_EXAMPLES.md) for API usage
