# mTLS Security Model - Certificate Validation & Trust

**Part 3 of 15** | [← Configuration Model](02_CONFIGURATION_MODEL.md) | [Index](00_INDEX.md) | [Next: C Data Structures →](04_DATA_STRUCTURES_C.md)

---

## Overview

This document defines the security model for mTLS implementation, covering certificate validation, trust chain verification, and security hardening measures.

---

## Trust Model

### Certificate Trust Hierarchy

```
┌────────────────────────────────────────────────────────────────┐
│                     Frontend Trust Domain                      │
│                   (Client Authentication)                      │
├────────────────────────────────────────────────────────────────┤
│                                                                │
│  Client Application                                            │
│       │                                                        │
│       ├─ Client Certificate (End-Entity)                       │
│       │    Issued By: Intermediate CA                          │
│       │    Subject: CN=client.example.com                      │
│       │    Validity: 2025-01-01 to 2026-01-01                  │
│       │                                                        │
│       └─ Certificate Chain:                                    │
│            1. Client Cert                                      │
│            2. Intermediate CA                                  │
│            3. Root CA                                          │
│                                                                │
│  LoxiLB Proxy                                                  │
│       │                                                        │
│       └─ Trusted CA Store: /opt/loxilb/cert/client_ca_bundle.crt│
│            - Contains Root CA certificate                      │
│            - Contains Intermediate CA certificate (optional)   │
│            - Used by OpenSSL for chain validation              │
│                                                                │
│  Validation Steps:                                             │
│    ✓ Chain-of-trust verification (OpenSSL automatic)           │
│    ✓ Signature validation (each cert signed by issuer)         │
│    ✓ Validity period check (notBefore/notAfter)                │
│    ✓ Revocation check (CRL/OCSP - Phase 2)                     │
│    ✓ CN/SAN matching (optional, configurable)                  │
└────────────────────────────────────────────────────────────────┘

┌────────────────────────────────────────────────────────────────┐
│                     Backend Trust Domain                       │
│                  (Server Authentication)                       │
├────────────────────────────────────────────────────────────────┤
│                                                                │
│  LoxiLB Proxy                                                  │
│       │                                                        │
│       ├─ Client Certificate (for backend mTLS)                 │
│       │    Subject: CN=loxilb.internal.example.com             │
│       │    Issued By: Internal CA                              │
│       │    Purpose: Authenticate loxilb to backend             │
│       │                                                        │
│       └─ Trusted CA Store: /opt/loxilb/cert/backend_ca_bundle.crt│
│            - Contains backend server CA certificates           │
│            - Used to verify backend server certificates        │
│                                                                │
│  Backend Server                                                │
│       │                                                        │
│       └─ Server Certificate                                    │
│            Subject: CN=backend.internal.example.com            │
│            SAN: DNS:backend.internal.example.com               │
│            Issued By: Internal CA                              │
│                                                                │
│  Validation Steps:                                             │
│    ✓ Chain-of-trust verification                               │
│    ✓ Hostname matching (CN/SAN vs actual hostname)             │
│    ✓ Validity period check                                     │
│    ✓ Revocation check (CRL/OCSP - Phase 2)                     │
└────────────────────────────────────────────────────────────────┘
```

---

## Frontend mTLS Validation (Client Certificate)

### Validation Flow

```c
// Called during TLS handshake for each certificate in chain
int verify_client_cert_callback(int preverify_ok, X509_STORE_CTX *x509_ctx)
{
    // Step 1: Extract certificate information
    X509 *cert = X509_STORE_CTX_get_current_cert(x509_ctx);
    int depth = X509_STORE_CTX_get_error_depth(x509_ctx);
    int err = X509_STORE_CTX_get_error(x509_ctx);
    
    // Step 2: Check OpenSSL pre-verification result
    if (!preverify_ok) {
        // OpenSSL found an error (chain invalid, expired, unknown CA, etc.)
        log_verification_failure(cert, depth, err);
        atomic_fetch_add(&global_stats.mtls_client_verify_failures, 1);
        return 0;  // Reject
    }
    
    // Step 3: Additional checks for end-entity certificate (depth 0)
    if (depth == 0) {
        // 3a. Validity period check (redundant but explicit)
        if (is_cert_expired(cert) || is_cert_not_yet_valid(cert)) {
            return 0;  // Reject
        }
        
        // 3b. CN/SAN matching (if required by configuration)
        if (config->require_client_cn) {
            if (!matches_cn_pattern(cert, config->client_cn_pattern)) {
                log_cn_mismatch(cert, config->client_cn_pattern);
                atomic_fetch_add(&global_stats.mtls_hostname_mismatch, 1);
                return 0;  // Reject
            }
        }
        
        // 3c. Rate limiting check (prevent brute-force)
        uint32_t client_ip = get_client_ip_from_ssl(ssl);
        if (check_mtls_rate_limit(client_ip)) {
            log_rate_limit_exceeded(client_ip);
            return 0;  // Reject
        }
        
        // Success
        log_client_cert_verified(cert);
        atomic_fetch_add(&global_stats.mtls_client_verify_success, 1);
    }
    
    return 1;  // Accept
}
```

### Validation Checks

| Check | Performed By | Phase | Can Fail? | Action on Failure |
|-------|--------------|-------|-----------|-------------------|
| **Certificate Format** | OpenSSL | Pre-callback | ❌ Yes | Reject (handshake abort) |
| **Chain-of-Trust** | OpenSSL | Pre-callback | ✅ Yes | Reject (unknown CA) |
| **Signature Validity** | OpenSSL | Pre-callback | ✅ Yes | Reject (invalid signature) |
| **Validity Period** | OpenSSL + Callback | Pre-callback + Callback | ✅ Yes | Reject (expired/not-yet-valid) |
| **Depth Limit** | OpenSSL | Pre-callback | ✅ Yes | Reject (chain too long) |
| **CN/SAN Matching** | Callback | Callback | ✅ Yes (optional) | Reject (hostname mismatch) |
| **Rate Limiting** | Callback | Callback | ✅ Yes | Reject (brute-force protection) |
| **CRL Check** | OpenSSL (Phase 2) | Pre-callback | ✅ Yes | Reject (revoked) |
| **OCSP Check** | OpenSSL (Phase 2) | Pre-callback | ✅ Yes | Reject (revoked) |

### Error Handling

```c
// Error codes and corresponding metrics
typedef enum {
    MTLS_ERR_UNKNOWN_CA = X509_V_ERR_UNABLE_TO_GET_ISSUER_CERT_LOCALLY,
    MTLS_ERR_EXPIRED = X509_V_ERR_CERT_HAS_EXPIRED,
    MTLS_ERR_NOT_YET_VALID = X509_V_ERR_CERT_NOT_YET_VALID,
    MTLS_ERR_REVOKED = X509_V_ERR_CERT_REVOKED,
    MTLS_ERR_DEPTH = X509_V_ERR_CERT_CHAIN_TOO_LONG,
    MTLS_ERR_HOSTNAME = -1,  // Custom error
    MTLS_ERR_RATE_LIMIT = -2  // Custom error
} mtls_error_t;

// Map errors to metrics
void record_mtls_error(mtls_error_t err) {
    switch (err) {
        case MTLS_ERR_UNKNOWN_CA:
            atomic_fetch_add(&global_stats.mtls_unknown_ca, 1);
            break;
        case MTLS_ERR_EXPIRED:
            atomic_fetch_add(&global_stats.mtls_cert_expired, 1);
            break;
        case MTLS_ERR_NOT_YET_VALID:
            atomic_fetch_add(&global_stats.mtls_cert_not_yet_valid, 1);
            break;
        case MTLS_ERR_HOSTNAME:
            atomic_fetch_add(&global_stats.mtls_hostname_mismatch, 1);
            break;
        // ... more cases
    }
    atomic_fetch_add(&global_stats.mtls_client_verify_failures, 1);
}
```

---

## Backend mTLS Validation (Server Certificate)

### Validation Flow

```c
// Called during backend connection establishment
int verify_backend_cert_callback(int preverify_ok, X509_STORE_CTX *x509_ctx)
{
    X509 *cert = X509_STORE_CTX_get_current_cert(x509_ctx);
    int depth = X509_STORE_CTX_get_error_depth(x509_ctx);
    int err = X509_STORE_CTX_get_error(x509_ctx);
    SSL *ssl = X509_STORE_CTX_get_ex_data(x509_ctx, 
                                           SSL_get_ex_data_X509_STORE_CTX_idx());
    
    // Step 1: Check OpenSSL pre-verification
    if (!preverify_ok) {
        log_backend_verification_failure(cert, depth, err);
        atomic_fetch_add(&global_stats.mtls_backend_verify_failures, 1);
        return 0;  // Reject
    }
    
    // Step 2: Hostname verification (depth 0 only)
    if (depth == 0) {
        // Get expected hostname from endpoint configuration
        const char *expected_hostname = get_backend_hostname(ssl);
        
        // Use OpenSSL's hostname verification
        X509_VERIFY_PARAM *param = SSL_get0_param(ssl);
        X509_VERIFY_PARAM_set_hostflags(param, X509_CHECK_FLAG_NO_PARTIAL_WILDCARDS);
        
        if (!X509_check_host(cert, expected_hostname, strlen(expected_hostname), 0, NULL)) {
            log_backend_hostname_mismatch(cert, expected_hostname);
            atomic_fetch_add(&global_stats.mtls_hostname_mismatch, 1);
            return 0;  // Reject
        }
        
        log_backend_cert_verified(cert, expected_hostname);
        atomic_fetch_add(&global_stats.mtls_backend_verify_success, 1);
    }
    
    return 1;  // Accept
}
```

### Hostname Verification

Backend certificate must match the endpoint hostname/IP:

```c
// Hostname verification logic
bool verify_backend_hostname(X509 *cert, const char *expected_hostname) {
    // Priority order:
    // 1. SAN (Subject Alternative Name) - Modern standard
    // 2. CN (Common Name) - Legacy fallback
    
    // Check SAN first (DNS names and IP addresses)
    STACK_OF(GENERAL_NAME) *san_names = 
        X509_get_ext_d2i(cert, NID_subject_alt_name, NULL, NULL);
    
    if (san_names != NULL) {
        for (int i = 0; i < sk_GENERAL_NAME_num(san_names); i++) {
            GENERAL_NAME *name = sk_GENERAL_NAME_value(san_names, i);
            
            if (name->type == GEN_DNS) {
                const char *dns_name = (const char *)ASN1_STRING_get0_data(name->d.dNSName);
                if (matches_hostname(expected_hostname, dns_name)) {
                    sk_GENERAL_NAME_pop_free(san_names, GENERAL_NAME_free);
                    return true;
                }
            } else if (name->type == GEN_IPADD) {
                // IP address matching
                ASN1_OCTET_STRING *ip = name->d.iPAddress;
                if (matches_ip_address(expected_hostname, ip)) {
                    sk_GENERAL_NAME_pop_free(san_names, GENERAL_NAME_free);
                    return true;
                }
            }
        }
        sk_GENERAL_NAME_pop_free(san_names, GENERAL_NAME_free);
    }
    
    // Fallback to CN (Common Name)
    X509_NAME *subject = X509_get_subject_name(cert);
    int cn_index = X509_NAME_get_index_by_NID(subject, NID_commonName, -1);
    if (cn_index >= 0) {
        X509_NAME_ENTRY *cn_entry = X509_NAME_get_entry(subject, cn_index);
        ASN1_STRING *cn_asn1 = X509_NAME_ENTRY_get_data(cn_entry);
        const char *cn = (const char *)ASN1_STRING_get0_data(cn_asn1);
        
        if (matches_hostname(expected_hostname, cn)) {
            return true;
        }
    }
    
    return false;  // No match found
}
```

---

## Certificate Validation Depth

### Depth Limit Configuration

```c
// Maximum certificate chain depth (prevent DoS via long chains)
#define MTLS_MAX_CHAIN_DEPTH 4

// Example valid chains:
// Depth 0: End-entity certificate (client or server)
// Depth 1: Intermediate CA
// Depth 2: Intermediate CA (optional)
// Depth 3: Root CA
// Depth 4: Root CA (maximum)

// Configuration in SSL_CTX
SSL_CTX_set_verify_depth(ctx, MTLS_MAX_CHAIN_DEPTH);
```

### Typical Chain Structures

**Short Chain (Depth 2)**:
```
Depth 0: Client Certificate
         ↑ (issued by)
Depth 1: Root CA
         ✓ (trusted in client_ca_bundle.crt)
```

**Standard Chain (Depth 3)**:
```
Depth 0: Client Certificate
         ↑ (issued by)
Depth 1: Intermediate CA
         ↑ (issued by)
Depth 2: Root CA
         ✓ (trusted in client_ca_bundle.crt)
```

**Long Chain (Depth 4 - Maximum)**:
```
Depth 0: Client Certificate
         ↑ (issued by)
Depth 1: Intermediate CA Level 2
         ↑ (issued by)
Depth 2: Intermediate CA Level 1
         ↑ (issued by)
Depth 3: Root CA
         ✓ (trusted in client_ca_bundle.crt)
```

---

## Security Hardening

### 1. Rate Limiting (Brute-Force Protection)

```c
// Rate limiting configuration
#define MTLS_MAX_FAILURES_PER_IP 10     // Max failures per IP
#define MTLS_FAILURE_WINDOW_SEC 60      // Time window (60 seconds)
#define MTLS_RATE_LIMIT_MAX_ENTRIES 10000  // DoS protection

// Rate limit data structure
typedef struct mtls_rate_limit_entry {
    uint32_t ip;                  // Client IP address
    uint32_t failure_count;       // Number of failures in current window
    time_t window_start;          // Window start time
    UT_hash_handle hh;            // uthash handle
} mtls_rate_limit_entry_t;

// Rate limit check logic
int check_mtls_rate_limit(uint32_t client_ip) {
    // After 10 failed verifications from same IP in 60 seconds → reject
    // Prevents attackers from trying many stolen/forged certificates
    
    // Implementation:
    // - Track failures per IP in hash map
    // - Reset counter after 60-second window expires
    // - Periodic cleanup to prevent memory leak
    
    return (failure_count > MTLS_MAX_FAILURES_PER_IP);
}
```

### 2. Certificate Pinning (Phase 2 - Future)

```c
// Optional: Pin specific client certificate fingerprints
typedef struct mtls_cert_pin {
    char fingerprint[64];  // SHA-256 fingerprint
    char description[256]; // Human-readable description
    UT_hash_handle hh;
} mtls_cert_pin_t;

// Validation: Accept only pinned certificates
bool check_certificate_pin(X509 *cert) {
    char fingerprint[64];
    get_cert_fingerprint_sha256(cert, fingerprint);
    
    mtls_cert_pin_t *pin = NULL;
    HASH_FIND_STR(cert_pin_map, fingerprint, pin);
    
    return (pin != NULL);  // Accept only if pinned
}
```

### 3. TLS Protocol Restrictions

```c
// Enforce modern TLS versions only
SSL_CTX_set_min_proto_version(ctx, TLS1_2_VERSION);  // Minimum TLS 1.2
SSL_CTX_set_max_proto_version(ctx, TLS1_3_VERSION);  // Maximum TLS 1.3

// Disable weak ciphers
SSL_CTX_set_cipher_list(ctx, "ECDHE-RSA-AES256-GCM-SHA384:"
                              "ECDHE-RSA-AES128-GCM-SHA256:"
                              "ECDHE-RSA-CHACHA20-POLY1305");
```

### 4. Private Key Protection

```bash
# File permissions for private keys
chmod 600 /opt/loxilb/cert/server.key
chmod 600 /opt/loxilb/cert/loxilb_client.key

# Ownership
chown loxilb:loxilb /opt/loxilb/cert/*.key

# SELinux context (if enabled)
chcon -t cert_t /opt/loxilb/cert/*.key
```

---

## Certificate Revocation (Phase 2 - Future)

### CRL (Certificate Revocation List) Support

```c
// Enable CRL checking in OpenSSL
X509_STORE *store = SSL_CTX_get_cert_store(ctx);
X509_STORE_set_flags(store, X509_V_FLAG_CRL_CHECK | X509_V_FLAG_CRL_CHECK_ALL);

// Load CRL file
X509_CRL *crl = load_crl_from_file("/opt/loxilb/cert/crl.pem");
X509_STORE_add_crl(store, crl);

// CRL refresh (periodic background task)
void refresh_crl_periodically(void) {
    // Download latest CRL from CA
    // Validate CRL signature
    // Update X509_STORE with new CRL
    // Log refresh event
}
```

### OCSP (Online Certificate Status Protocol) Support

```c
// Enable OCSP stapling (server-side)
SSL_CTX_set_tlsext_status_type(ctx, TLSEXT_STATUSTYPE_ocsp);
SSL_CTX_set_tlsext_status_cb(ctx, ocsp_stapling_callback);

// OCSP verification callback
int ocsp_stapling_callback(SSL *ssl, void *arg) {
    // Extract OCSP response from TLS handshake
    // Verify OCSP response signature
    // Check certificate status (good/revoked/unknown)
    // Cache response (reduce CA load)
    
    return SSL_TLSEXT_ERR_OK;
}
```

---

## Compliance Requirements

### PCI-DSS Requirements

| Requirement | Implementation | Status |
|-------------|----------------|--------|
| **3.5.1** - Strong cryptography | TLS 1.2+ with strong ciphers | ✅ |
| **4.1** - Encryption of cardholder data | mTLS enforces encryption | ✅ |
| **8.3** - MFA for remote access | Client certificates = 2nd factor | ✅ |
| **10.2** - Audit logging | Prometheus metrics + logs | ✅ |

### HIPAA Requirements

| Requirement | Implementation | Status |
|-------------|----------------|--------|
| **164.312(a)(2)(iv)** - Encryption/Decryption | TLS 1.2+ encryption | ✅ |
| **164.312(d)** - Person/Entity Authentication | mTLS client cert auth | ✅ |
| **164.312(e)(1)** - Transmission Security | E2E mTLS | ✅ |

### Zero-Trust Architecture

| Principle | Implementation | Status |
|-----------|----------------|--------|
| **Never Trust, Always Verify** | mTLS required mode | ✅ |
| **Least Privilege Access** | CN pattern matching | ✅ |
| **Assume Breach** | Rate limiting + monitoring | ✅ |
| **Continuous Verification** | Per-request certificate check | ✅ |

---

## Security Metrics & Monitoring

### Key Security Metrics

```c
typedef struct proxy_global_stats {
    // Frontend mTLS metrics
    _Atomic uint64_t mtls_client_verify_success;
    _Atomic uint64_t mtls_client_verify_failures;
    _Atomic uint64_t mtls_unknown_ca;
    _Atomic uint64_t mtls_cert_expired;
    _Atomic uint64_t mtls_cert_not_yet_valid;
    _Atomic uint64_t mtls_hostname_mismatch;
    
    // Backend mTLS metrics
    _Atomic uint64_t mtls_backend_verify_success;
    _Atomic uint64_t mtls_backend_verify_failures;
    
    // Configuration errors
    _Atomic uint64_t mtls_config_errors;
    _Atomic uint64_t mtls_ca_load_failures;
} proxy_global_stats_t;
```

### Prometheus Alerts

```yaml
# Alert on high mTLS failure rate
- alert: HighMTLSFailureRate
  expr: rate(loxilb_mtls_client_verify_failures[5m]) > 10
  for: 5m
  labels:
    severity: warning
  annotations:
    summary: High mTLS client verification failure rate

# Alert on certificate expiry
- alert: CertificateExpiringSoon
  expr: (loxilb_certificate_expiry_seconds - time()) < 604800  # 7 days
  labels:
    severity: warning
  annotations:
    summary: Certificate expires in less than 7 days

# Alert on CA load failure
- alert: CALoadFailure
  expr: increase(loxilb_mtls_ca_load_failures[1m]) > 0
  labels:
    severity: critical
  annotations:
    summary: Failed to load CA certificate bundle
```

---

**[← Configuration Model](02_CONFIGURATION_MODEL.md)** | **[Index](00_INDEX.md)** | **[Next: C Data Structures →](04_DATA_STRUCTURES_C.md)**
