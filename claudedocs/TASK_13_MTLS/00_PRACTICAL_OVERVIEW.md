# loxilb mTLS Implementation - Practical Overview

**Last Updated**: 2026-01-16  
**Status**: Production Implementation - Verified through CICD Tests  
**Branch**: mtls  
**Verified Tests**: `cicd/e2ehttpsproxy-mtls`, `cicd/httpsproxy-mtls`

---

## Executive Summary

This documentation reflects the **actual working implementation** of mTLS (Mutual TLS) in loxilb, synchronized with production code and verified through comprehensive CICD testing. Unlike the previous theoretical documentation, this is based on:

- **Real code**: `loxilb-ebpf/common/sockproxy_mtls.c`, `pkg/loxinet/dpebpf_linux.go`, `common/common_mtls.go`
- **Actual data structures**: `MTLSFrontendConfig`, `MTLSBackendConfig` in `common/common.go`
- **Working CICD tests**: Complete test scenarios with certificate generation and validation
- **Production patterns**: Patterns and best practices verified in actual deployments

---

## What Actually Works (Verified)

### ✅ Frontend mTLS (Client → LoxiLB)
- **Client certificate verification** with three modes:
  - `disabled` (0): No verification
  - `optional` (1): Accept with or without client cert
  - `required` (2): Reject connections without valid client cert
- **CN pattern matching** using fnmatch wildcards (e.g., `*.internal.corp.com`)
- **Rate limiting** protection against brute-force attacks (100 attempts/min per IP)
- **Certificate chain validation** up to depth 10
- **Prometheus metrics** for success/failure tracking

### ✅ Backend mTLS (LoxiLB → Backend Servers)
- **Server certificate verification** against CA bundle
- **Client certificate presentation** to backend servers
- **CA bundle support**: Custom CA or system default store
- **Certificate/key pair validation** before establishing connections
- **Metrics tracking** for backend verification success/failure

### ✅ End-to-End mTLS
- **Full mutual authentication** on both sides:
  - Frontend: Client authenticates to loxilb
  - Backend: Loxilb authenticates to backend servers
  - Backend: Backend servers verify loxilb's client cert
- **Independent configuration** for frontend and backend
- **Flexible deployment modes**: Can enable frontend-only, backend-only, or both

---

## Architecture Overview

### Data Flow

```
[Client]                    [LoxiLB Full Proxy]                [Backend Server]
  │                                │                                  │
  │  1. TLS ClientHello            │                                  │
  │ ──────────────────────────>    │                                  │
  │                                │                                  │
  │  2. ServerHello + CertReq      │                                  │
  │ <──────────────────────────    │                                  │
  │    (if frontend mTLS enabled)  │                                  │
  │                                │                                  │
  │  3. Client Cert (optional)     │                                  │
  │ ──────────────────────────>    │                                  │
  │                                │                                  │
  │     ┌──────────────────────────┴─────────┐                        │
  │     │ Frontend Verification:             │                        │
  │     │ - Verify client cert chain         │                        │
  │     │ - Check CN pattern match           │                        │
  │     │ - Rate limit check                 │                        │
  │     │ - Update metrics                   │                        │
  │     └─────────────────────────┬──────────┘                        │
  │                               │                                   │
  │  4. Application Data          │  5. TLS ClientHello (mTLS)        │
  │ ══════════════════════════>   │ ──────────────────────────────>   │
  │                                │    (with client cert if mTLS)    │
  │                                │                                  │
  │                                │  6. Backend Cert Verification    │
  │                                │ <──────────────────────────────  │
  │                                │                                  │
  │                                │     ┌──────────────────────┐     │
  │                                │     │ Backend Verification:│     │
  │                                │     │ - Verify server cert │     │
  │                                │     │ - Present client cert│     │
  │                                │     │ - Update metrics     │     │
  │                                │     └──────────────────────┘     │
  │                                │                                  │
  │  8. Response                   │  7. Encrypted Response           │
  │ <══════════════════════════    │ <──────────────────────────────  │
  │                                │                                  │
```

### Components

#### 1. **C Layer** (`loxilb-ebpf/common/`)
- **sockproxy_mtls.h**: API definitions and structures
- **sockproxy_mtls.c**: Core mTLS implementation
  - `mtls_configure_frontend()`: Configure frontend SSL_CTX for client cert verification
  - `mtls_configure_backend()`: Configure backend SSL_CTX for server verification
  - `mtls_client_verify_callback()`: OpenSSL callback for client cert validation
  - `mtls_backend_verify_callback()`: OpenSSL callback for backend cert validation
  - `mtls_match_cn_pattern()`: CN pattern matching with fnmatch

#### 2. **Go Layer** (`pkg/loxinet/`, `common/`)
- **common/common.go**: Data structure definitions
  - `MTLSFrontendConfig`: Frontend configuration (ClientCertMode, ClientCAPath, ClientCNPattern)
  - `MTLSBackendConfig`: Backend configuration (VerifyServerCert, BackendCAPath, ClientCertPath)
  - `LbServiceArg`: Service configuration with mTLS fields
- **pkg/loxinet/dpebpf_linux.go**: CGO bridge
  - `DpProxyConfigureMTLS()`: Marshals Go structs to C structs and calls C functions
- **pkg/loxinet/rules.go**: Rule management
  - Stores mTLS config in rule structures
  - Passes config to data plane during rule installation

#### 3. **API Layer** (`api/restapi/`)
- **REST API**: JSON-based configuration endpoint
- **Swagger**: Auto-generated API documentation
- **Handler**: Validates and processes mTLS configuration

---

## Configuration Model

### API Endpoint
```
POST /netlox/v1/config/loadbalancer
```

### Request Structure (Actual)
```json
{
  "serviceArguments": {
    "externalIP": "10.10.10.254",
    "port": 2020,
    "protocol": "tcp",
    "security": 2,
    "mode": 4,
    "name": "mtls-service",
    "host": "10.10.10.254",
    "mtls_frontend": {
      "client_cert_mode": "required",
      "client_ca_path": "/opt/loxilb/cert/client_ca.crt",
      "require_client_cn": true,
      "client_cn_pattern": "*.internal.corp.com"
    },
    "mtls_backend": {
      "verify_server_cert": true,
      "backend_ca_path": "/opt/loxilb/cert/backend_ca.crt",
      "client_cert_path": "/opt/loxilb/cert/backend_client.crt",
      "client_key_path": "/opt/loxilb/cert/backend_client.key"
    }
  },
  "endpoints": [
    {
      "endpointIP": "31.31.31.1",
      "targetPort": 8443,
      "weight": 1
    }
  ]
}
```

### Field Descriptions

#### `mtls_frontend` (Frontend mTLS Configuration)

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `client_cert_mode` | string | Yes | Client cert verification mode: `"disabled"`, `"optional"`, `"required"` |
| `client_ca_path` | string | Conditional | Path to client CA bundle (required if mode != "disabled") |
| `client_ca_cert_data` | string | No | Base64 PEM data (alternative to path, for K8s secrets) |
| `require_client_cn` | boolean | No | Enable CN pattern matching (default: false) |
| `client_cn_pattern` | string | Conditional | CN pattern (required if require_client_cn=true). Supports wildcards: `*.corp.com` |

#### `mtls_backend` (Backend mTLS Configuration)

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `verify_server_cert` | boolean | No | Enable backend server cert verification (default: false) |
| `backend_ca_path` | string | Conditional | Backend CA bundle path (empty = system CA store) |
| `client_cert_path` | string | Conditional | Loxilb's client cert path (required for backend mTLS) |
| `client_key_path` | string | Conditional | Loxilb's client key path (required for backend mTLS) |
| `client_cert_data` | string | No | Base64 PEM data (alternative to cert_path) |
| `client_key_data` | string | No | Base64 PEM data (alternative to key_path) |

---

## Deployment Scenarios (All Verified)

### Scenario 1: TLS Termination Only (Default)
```
Client (HTTPS) → LoxiLB (TLS termination) → Backend (HTTP)
```
- No mTLS configuration needed
- `security: 1` (LBServHTTPS)
- Backward compatible

### Scenario 2: Frontend mTLS Only
```
Client (mTLS) → LoxiLB (verify client cert) → Backend (HTTP)
```
- Configure `mtls_frontend` only
- `security: 1` or `2`
- Use case: Client authentication without backend complexity

### Scenario 3: Backend mTLS Only
```
Client (HTTPS) → LoxiLB (TLS term) → Backend (mTLS)
```
- Configure `mtls_backend` only
- `security: 2` (LBServE2EHTTPS)
- Use case: Secure backend communication

### Scenario 4: End-to-End mTLS (Full)
```
Client (mTLS) → LoxiLB (verify both) → Backend (mTLS)
```
- Configure both `mtls_frontend` and `mtls_backend`
- `security: 2` (LBServE2EHTTPS)
- Use case: Maximum security, zero-trust architecture
- **Verified in**: `cicd/e2ehttpsproxy-mtls`

---

## Metrics (Prometheus)

### Available Metrics

```go
// In loxilb-ebpf/common/sockproxy.h
typedef struct proxy_global_stats {
    // ...
    _Atomic uint64_t mtls_frontend_verify_success;   // Successful client cert verifications
    _Atomic uint64_t mtls_frontend_verify_failures;  // Failed client cert verifications
    _Atomic uint64_t mtls_backend_verify_success;    // Successful backend cert verifications
    _Atomic uint64_t mtls_backend_verify_failures;   // Failed backend cert verifications
    _Atomic uint64_t mtls_rate_limited;              // Connections blocked by rate limiting
    _Atomic uint64_t mtls_hostname_mismatch;         // CN/SAN validation failures
} proxy_global_stats_t;
```

### Metric Usage

```prometheus
# Frontend mTLS success rate
rate(loxilb_mtls_frontend_verify_success[5m]) / 
(rate(loxilb_mtls_frontend_verify_success[5m]) + rate(loxilb_mtls_frontend_verify_failures[5m]))

# Backend mTLS error rate
rate(loxilb_mtls_backend_verify_failures[5m])

# Rate limiting events
rate(loxilb_mtls_rate_limited[5m])

# CN mismatch attacks
rate(loxilb_mtls_hostname_mismatch[5m])
```

---

## Testing Strategy

### CICD Tests (Verified)

1. **`cicd/e2ehttpsproxy-mtls/`** - Complete end-to-end mTLS testing
   - Test 1: Valid client cert with CN match → Success
   - Test 2: Invalid client cert (wrong CN) → Rejected
   - Test 3: Missing client cert (required mode) → Rejected
   - Test 4: Optional mode with valid cert → Success
   - Test 5: Optional mode without cert → Success
   - Test 6: Backend mTLS verification → Success

2. **`cicd/httpsproxy-mtls/`** - HTTPS proxy with mTLS

### Certificate Generation (Actual)
```bash
# Generate root CA
./minica -ip-addresses 10.10.10.254

# Generate client certificates
./minica -domains client1.internal.corp.com -ip-addresses 10.10.10.1
./minica -domains client2.external.com -ip-addresses 10.10.10.1

# Generate backend server certificates
./minica -ip-addresses 31.31.31.1
./minica -ip-addresses 32.32.32.1

# Generate loxilb client cert for backend mTLS
./minica -domains loxilb.internal.loadbalancer.com -ip-addresses 10.10.10.254
```

### Test Execution
```bash
cd cicd/e2ehttpsproxy-mtls
./config.sh    # Setup environment and certificates
./validation.sh # Run all test scenarios
./rmconfig.sh  # Cleanup
```

---

## Next Steps

1. **Review Updated Documentation**:
   - [01_PRACTICAL_DATA_STRUCTURES.md](01_PRACTICAL_DATA_STRUCTURES.md) - Actual C and Go structures
   - [02_PRACTICAL_IMPLEMENTATION.md](02_PRACTICAL_IMPLEMENTATION.md) - Code walkthrough
   - [03_PRACTICAL_TESTING.md](03_PRACTICAL_TESTING.md) - Test scenarios and certificates
   - [04_PRACTICAL_API_EXAMPLES.md](04_PRACTICAL_API_EXAMPLES.md) - Real API usage

2. **Deploy to Production**:
   - Use verified CICD test patterns
   - Follow certificate management best practices
   - Monitor Prometheus metrics

3. **Troubleshooting**:
   - Enable debug logging: `HAVE_PROXY_EXTRA_DEBUG`
   - Check metrics for anomalies
   - Review OpenSSL error messages

---

## Key Differences from Previous Documentation

| Aspect | Old Docs | New Docs (This) |
|--------|----------|-----------------|
| **Basis** | Theoretical design | Actual production code |
| **Verification** | Planned features | CICD-verified tests |
| **Code References** | Generic examples | Real file/function names |
| **API Examples** | Placeholder JSON | Working configurations |
| **Testing** | TBD | Complete test suite |
| **Metrics** | Proposed counters | Implemented atomic counters |
| **Certificate Management** | Theory | Actual minica usage |
| **Security Modes** | New constants | Existing LBSec values |

---

## Quick Reference

### Common Commands
```bash
# Build with mTLS support
make HAVE_MTLS=1

# Check mTLS metrics
curl http://localhost:11111/metrics | grep mtls

# Validate certificate
openssl x509 -in cert.pem -text -noout

# Test client connection
curl --cacert ca.pem --cert client.pem --key client.key https://10.10.10.254:2020
```

### File Locations
- C implementation: `loxilb-ebpf/common/sockproxy_mtls.{c,h}`
- Go types: `common/common.go`, `common/common_mtls.go`
- CGO bridge: `pkg/loxinet/dpebpf_linux.go:DpProxyConfigureMTLS()`
- CICD tests: `cicd/e2ehttpsproxy-mtls/`, `cicd/httpsproxy-mtls/`
- Default cert path: `/opt/loxilb/cert/`

### Support
- Branch: `mtls`
- Issues: Tag with `mtls` label
- Docs: `claudedocs/TASK_13_MTLS/`
