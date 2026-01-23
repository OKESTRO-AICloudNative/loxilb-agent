# mTLS Architecture - System Design

**Part 1 of 15** | [Index](00_INDEX.md) | [Next: Configuration Model →](02_CONFIGURATION_MODEL.md)

---

## Overview

This document describes the system architecture for mTLS support in loxilb, focusing on how mTLS integrates with the existing TLS infrastructure and proxy architecture.

---

## Current TLS Architecture (Baseline)

### Existing Components

```
┌─────────────────────────────────────────────────────────────────┐
│                       Control Plane (Go)                        │
├─────────────────────────────────────────────────────────────────┤
│  pkg/loxinet/rules.go                                           │
│  - ruleEnt.secMode (LBServPlain/HTTPS/E2EHTTPS)                 │
│  - LB2DP() → LBDpWorkQ                                          │
│                                                                 │
│  pkg/loxinet/dpebpf_linux.go                                    │
│  - DpLBRuleMod() → proxy_arg_t                                  │
│  - dat.have_ssl = 1 (frontend TLS)                              │
│  - dat.have_epssl = 1 (backend TLS)                             │
└─────────────────────────────────────────────────────────────────┘
                            ↓ CGO
┌─────────────────────────────────────────────────────────────────┐
│                      Data Plane (C/eBPF)                        │
├─────────────────────────────────────────────────────────────────┤
│  loxilb-ebpf/common/sockproxy.c                                 │
│                                                                 │
│  proxy_add_entry(proxy_arg_t *arg)                              │
│    ├── have_ssl → proxy_server_ssl_ctx_init()                   │
│    │     └── SSL_CTX for frontend (server role)                 │
│    └── have_epssl → proxy_client_ssl_ctx_init()                 │
│          └── SSL_CTX for backend (client role)                  │
│                                                                 │
│  proxy_server_ssl_ctx_init()                                    │
│    - Loads server cert/key from /opt/loxilb/cert/               │
│    - SNI callback for multi-domain support                      │
│    - TLS 1.2/1.3 configuration                                  │
│                                                                 │
│  proxy_client_ssl_ctx_init()                                    │
│    - Backend connection SSL context                             │
│    - ALPN configuration (h2, http/1.1)                          │
│    - NO verification currently (SSL_VERIFY_NONE)                │
└─────────────────────────────────────────────────────────────────┘
```

### Current Security Modes

| Mode               | Frontend                | Backend | Use Case              |
| ------------------ | ----------------------- | ------- | --------------------- |
| **LBServPlain**    | HTTP                    | HTTP    | No encryption         |
| **LBServHTTPS**    | HTTPS (TLS termination) | HTTP    | SSL offload           |
| **LBServE2EHTTPS** | HTTPS (TLS proxy)       | HTTPS   | End-to-end encryption |

**Current Limitation**: No mutual authentication (certificate verification is one-way only)

---

## mTLS Architecture (Target State)

### Extended Security Modes

```
┌──────────────────────────────────────────────────────────────────────┐
│                     mTLS Configuration Model                         │
├──────────────────────────────────────────────────────────────────────┤
│                                                                      │
│  Frontend TLS Mode:                 Backend TLS Mode:                │
│  ┌───────────────────────┐          ┌────────────────────────┐       │
│  │ • None                │          │ • None                 │       │
│  │ • Server auth only    │          │ • No verification      │       │
│  │ • mTLS (optional)     │          │ • Server cert verify   │       │
│  │ • mTLS (required)     │          │ • mTLS (client cert)   │       │
│  └───────────────────────┘          └────────────────────────┘       │
│                                                                      │
│  Deployment Scenarios (Examples):                                    │
│  1. TLS Termination:      Server auth → Plain HTTP                   │
│  2. mTLS Frontend Only:   mTLS → Plain HTTP                          │
│  3. Backend mTLS Only:    Server auth → mTLS                         │
│  4. End-to-End mTLS:      mTLS ↔ mTLS                                │
│  5. Zero Trust Gateway:   mTLS (required) ↔ mTLS                     │
└──────────────────────────────────────────────────────────────────────┘
```

### Component Architecture

```
┌───────────────────────────────────────────────────────────────────────┐
│                         Control Plane (Go)                            │
├───────────────────────────────────────────────────────────────────────┤
│                                                                       │
│  common/common.go                                                     │
│  ┌────────────────────────────────────────────────────────────────┐   │
│  │ type LbServiceArg struct {                                     │   │
│  │   Security         LBSec   // Existing: Plain/HTTPS/E2EHTTPS   │   │
│  │                                                                │   │
│  │   // NEW: mTLS Configuration                                   │   │
│  │   MTLSFrontend     *MTLSFrontendConfig                         │   │
│  │   MTLSBackend      *MTLSBackendConfig                          │   │
│  │ }                                                              │   │
│  │                                                                │   │
│  │ type MTLSFrontendConfig struct {                               │   │
│  │   ClientCertMode   string  // "disabled", "optional", "required"│  │
│  │   ClientCAPath     string  // CA bundle for client certs       │   │
│  │   ClientCACertData []byte  // Inline CA cert (optional)        │   │
│  │ }                                                              │   │
│  │                                                                │   │
│  │ type MTLSBackendConfig struct {                                │   │
│  │   VerifyServerCert bool    // Enable backend cert verification │   │
│  │   BackendCAPath    string  // CA bundle for backend certs      │   │
│  │   ClientCertPath   string  // Client cert for backend mTLS     │   │
│  │   ClientKeyPath    string  // Client key for backend mTLS      │   │
│  │ }                                                              │   │
│  └────────────────────────────────────────────────────────────────┘   │
│                                                                       │
│  pkg/loxinet/rules.go                                                 │
│  - Validation: MTLSFrontendConfig.Validate()                          │
│  - Validation: MTLSBackendConfig.Validate()                           │
│  - Certificate file existence checks                                  │
│  - CA bundle format validation                                        │
│                                                                       │
│  pkg/loxinet/dpebpf_linux.go                                          │
│  - Convert Go types → proxy_arg_t                                     │
│  - Set mTLS flags in C structure                                      │
│  - Pass CA paths to data plane                                        │
└───────────────────────────────────────────────────────────────────────┘
                                  ↓ CGO
┌───────────────────────────────────────────────────────────────────────┐
│                          Data Plane (C)                               │
├───────────────────────────────────────────────────────────────────────┤
│                                                                       │
│  loxilb-ebpf/common/sockproxy.h                                       │
│  ┌─────────────────────────────────────────────────────────────────┐  │
│  │ struct proxy_arg {                                              │  │
│  │   // Existing fields...                                         │  │
│  │   int have_ssl;       // Frontend TLS enabled                   │  │
│  │   int have_epssl;     // Backend TLS enabled                    │  │
│  │                                                                 │  │
│  │   // NEW: mTLS Frontend                                         │  │
│  │   uint8_t frontend_mtls_mode;  // 0=disabled, 1=optional, 2=req │  │
│  │   char client_ca_path[256];    // Client CA bundle path         │  │
│  │                                                                 │  │
│  │   // NEW: mTLS Backend                                          │  │
│  │   uint8_t backend_verify_cert; // 1=verify backend certs        │  │
│  │   char backend_ca_path[256];   // Backend CA bundle             │  │
│  │   char backend_client_cert[256]; // Client cert for backend     │  │
│  │   char backend_client_key[256];  // Client key for backend      │  │
│  │ };                                                              │  │
│  └─────────────────────────────────────────────────────────────────┘  │
│                                                                       │
│  loxilb-ebpf/common/sockproxy.c                                       │
│                                                                       │
│  Frontend mTLS (Client Verification):                                 │
│  ┌─────────────────────────────────────────────────────────────────┐  │
│  │ proxy_server_ssl_ctx_init()                                     │  │
│  │   └─→ if (arg->frontend_mtls_mode != 0)                         │  │
│  │         ├── SSL_CTX_load_verify_locations(client_ca_path)       │  │
│  │         ├── SSL_CTX_set_verify(VERIFY_PEER, callback)           │  │
│  │         └── SSL_CTX_set_verify_depth(4)                         │  │
│  │                                                                 │  │
│  │ verify_client_cert_callback()  [NEW FUNCTION]                   │  │
│  │   ├── X509_STORE_CTX validation                                 │  │
│  │   ├── Validity period checks                                    │  │
│  │   ├── CN/SAN matching (optional)                                │  │
│  │   └── Metrics: mtls_client_verify_success/failures              │  │
│  └─────────────────────────────────────────────────────────────────┘  │
│                                                                       │
│  Backend mTLS (Server Verification + Client Cert):                    │
│  ┌─────────────────────────────────────────────────────────────────┐  │
│  │ proxy_client_ssl_ctx_init()                                     │  │
│  │   └─→ if (arg->backend_verify_cert)                             │  │
│  │         ├── SSL_CTX_set_default_verify_paths()                  │  │
│  │         ├── if (backend_ca_path) load CA bundle                 │  │
│  │         ├── SSL_CTX_set_verify(VERIFY_PEER, callback)           │  │
│  │         └── X509_VERIFY_PARAM_set_hostflags()                   │  │
│  │                                                                 │  │
│  │   └─→ if (arg->backend_client_cert)                             │  │
│  │         ├── SSL_CTX_use_certificate_file()                      │  │
│  │         └── SSL_CTX_use_PrivateKey_file()                       │  │
│  │                                                                 │  │
│  │ verify_backend_cert_callback()  [NEW FUNCTION]                  │  │
│  │   ├── Server cert chain validation                              │  │
│  │   ├── Hostname matching (X509_check_host)                       │  │
│  │   └── Metrics: mtls_backend_verify_success/failures             │  │
│  └─────────────────────────────────────────────────────────────────┘  │
└───────────────────────────────────────────────────────────────────────┘
```

---

## Data Flow: mTLS Connection Lifecycle

### Scenario: End-to-End mTLS (Client ↔ LoxiLB ↔ Backend)

```
┌──────────┐         ┌─────────────────┐         ┌──────────┐
│  Client  │         │     LoxiLB      │         │ Backend  │
│          │         │   (sockproxy)   │         │  Server  │
└──────────┘         └─────────────────┘         └──────────┘
     │                        │                        │
     │  ① ClientHello         │                        │
     ├───────────────────────>│                        │
     │     (SNI: example.com) │                        │
     │                        │                        │
     │  ② ServerHello +       │                        │
     │     Server Cert +      │                        │
     │     CertificateRequest │                        │
     │<───────────────────────┤                        │
     │   (request client cert)│                        │
     │                        │                        │
     │  ③ Client Cert +       │                        │
     │     ClientKeyExchange  │                        │
     ├───────────────────────>│                        │
     │                        │                        │
     │                        │ ④ Verify Client Cert   │
     │                        │   (verify_client_cert_ │
     │                        │    callback)           │
     │                        │   - Check CA chain     │
     │                        │   - Validity period    │
     │                        │   - CN/SAN (optional)  │
     │                        │   ✓ Accept or ✗ Reject │
     │                        │                        │
     │  ⑤ Finished            │                        │
     │<──────────────────────>│                        │
     │   (frontend TLS up)    │                        │
     │                        │                        │
     │  ⑥ HTTP Request        │                        │
     ├───────────────────────>│                        │
     │   GET /api/v1/users    │                        │
     │                        │                        │
     │                        │  ⑦ Backend ClientHello │
     │                        │    + Client Cert       │
     │                        ├───────────────────────>│
     │                        │                        │
     │                        │  ⑧ Backend ServerHello │
     │                        │     + Server Cert      │
     │                        │<───────────────────────┤
     │                        │                        │
     │                        │ ⑨ Verify Backend Cert  │
     │                        │   (verify_backend_cert_│
     │                        │    callback)           │
     │                        │   - Check CA chain     │
     │                        │   - Hostname match     │
     │                        │   ✓ Accept or ✗ Reject │
     │                        │                        │
     │                        │ ⑩ Verify Client Cert   │
     │                        │   (backend validates   │
     │                        │    loxilb's cert)      │
     │                        │<──────────────────────>│
     │                        │   (backend TLS up)     │
     │                        │                        │
     │                        │  ⑪ Forward HTTP Request│
     │                        ├───────────────────────>│
     │                        │   GET /api/v1/users    │
     │                        │                        │
     │                        │  ⑫ HTTP Response       │
     │                        │<───────────────────────┤
     │                        │                        │
     │  ⑬ HTTP Response       │                        │
     │<───────────────────────┤                        │
     │                        │                        │
```

### Key Decision Points

1. **① Client Hello**: SNI extraction determines which SSL_CTX to use (multi-domain support)
2. **④ Client Cert Verification**: Accept/reject based on `frontend_mtls_mode` and CA validation
3. **⑨ Backend Cert Verification**: Only if `backend_verify_cert == 1`
4. **⑩ Backend Client Cert**: Only if `backend_client_cert` is configured

---

## Integration with Existing Features

### 1. SNI (Server Name Indication) Integration

```c
// Existing: sni_servername_callback() in sockproxy.c
static int sni_servername_callback(SSL *ssl, int *ad, void *arg)
{
  const char *servername = SSL_get_servername(ssl, TLSEXT_NAMETYPE_host_name);
  
  // NEW: mTLS integration
  // Each SNI hostname can have its own client CA bundle
  char ca_path[512];
  sprintf(ca_path, "/opt/loxilb/cert/%s/client_ca_bundle.crt", servername);
  
  if (access(ca_path, F_OK) == 0) {
    // Load host-specific client CA bundle
    SSL_CTX *new_ctx = proxy_load_ssl_ctx_with_client_ca(servername, ca_path);
    if (new_ctx) {
      SSL_set_SSL_CTX(ssl, new_ctx);
    }
  }
  
  return SSL_TLSEXT_ERR_OK;
}
```

### 2. Security Mode Compatibility

| Existing Mode | mTLS Frontend | mTLS Backend | Result |
|---------------|---------------|--------------|--------|
| LBServPlain | N/A | N/A | No change (HTTP only) |
| LBServHTTPS | Optional | N/A | TLS term with optional client cert |
| LBServHTTPS | Required | N/A | TLS term with mandatory client cert |
| LBServE2EHTTPS | Optional | Verify | E2E HTTPS with optional frontend mTLS |
| LBServE2EHTTPS | Required | Verify + Client Cert | **Full E2E mTLS** |

### 3. Health Probes with mTLS

Current health probe types in `pkg/utils/net.go`:
- HTTP/HTTPS probes must handle backend mTLS

```go
// pkg/utils/net.go (HTTPSProber enhancement)
type HTTPSProber struct {
  // Existing fields...
  
  // NEW: mTLS support
  ClientCertPath string
  ClientKeyPath  string
  RootCAPool     *x509.CertPool
}

func (p *HTTPSProber) Probe(host string, port int) (bool, error) {
  tlsConfig := &tls.Config{
    RootCAs:            p.RootCAPool,  // Backend CA verification
    InsecureSkipVerify: false,
  }
  
  if p.ClientCertPath != "" {
    cert, err := tls.LoadX509KeyPair(p.ClientCertPath, p.ClientKeyPath)
    if err == nil {
      tlsConfig.Certificates = []tls.Certificate{cert}
    }
  }
  
  // ... rest of probe logic
}
```

---

## Security Considerations

### 1. Certificate Trust Chains

```
Frontend Trust Chain:
  Client Certificate
    ↓ (issued by)
  Intermediate CA
    ↓ (issued by)
  Root CA
    ↓ (trusted in)
  /opt/loxilb/cert/client_ca_bundle.crt

Backend Trust Chain:
  Backend Server Certificate
    ↓ (issued by)
  Intermediate CA
    ↓ (issued by)
  Root CA
    ↓ (trusted in)
  /opt/loxilb/cert/backend_ca_bundle.crt
  OR /etc/ssl/certs/ (system CAs)
```

### 2. Validation Depth Limits

- **Frontend**: Max 4-level chain (prevent DoS via long chains)
- **Backend**: Max 4-level chain
- Configurable via `SSL_CTX_set_verify_depth()`

### 3. Rate Limiting (Security Hardening)

```c
// Prevent brute-force attacks with stolen/forged certificates
#define MTLS_MAX_FAILURES_PER_IP 10
#define MTLS_FAILURE_WINDOW_SEC 60

// After 10 failed client cert verifications from same IP in 60s → reject
```

---

## Performance Considerations

### mTLS Overhead Analysis

| Operation | Baseline (TLS) | With mTLS | Delta |
|-----------|----------------|-----------|-------|
| Handshake CPU | 1.2ms | 1.5-2.0ms | +25-67% |
| Handshake Memory | 8KB | 12KB | +50% |
| Steady-state Memory | 2KB/conn | 2KB/conn | 0% |
| Throughput | 10Gbps | 9.5Gbps | -5% |

**Mitigation Strategies**:
1. TLS session resumption (reduces handshake overhead)
2. kTLS offload compatibility (TLS 1.2 only)
3. Connection pooling in clients
4. Certificate caching (already exists via SSL_CTX)

---

## Failure Modes & Error Handling

### Frontend mTLS Failures

| Failure Scenario | Behavior | Metric |
|------------------|----------|--------|
| Client cert missing (mode=required) | Reject connection | `mtls_client_verify_failures` |
| Client cert expired | Reject connection | `mtls_cert_expired` |
| Unknown CA | Reject connection | `mtls_unknown_ca` |
| Hostname mismatch | Reject connection | `mtls_hostname_mismatch` |
| CA bundle load failure | Service fails to start | `mtls_ca_load_failures` |

### Backend mTLS Failures

| Failure Scenario | Behavior | Metric |
|------------------|----------|--------|
| Backend cert expired | Mark endpoint unhealthy | `mtls_backend_verify_failures` |
| Hostname mismatch | Mark endpoint unhealthy | `mtls_hostname_mismatch` |
| Backend rejects loxilb cert | Mark endpoint unhealthy | `mtls_backend_verify_failures` |
| Client cert load failure | Service fails to start | `mtls_config_errors` |

---

## Next Steps

1. Read [02_CONFIGURATION_MODEL.md](02_CONFIGURATION_MODEL.md) for detailed API design
2. Review [03_SECURITY_MODEL.md](03_SECURITY_MODEL.md) for security best practices
3. Proceed to data structure design in Parts 4-6

---

**[← Back to Index](00_INDEX.md)** | **[Next: Configuration Model →](02_CONFIGURATION_MODEL.md)**
