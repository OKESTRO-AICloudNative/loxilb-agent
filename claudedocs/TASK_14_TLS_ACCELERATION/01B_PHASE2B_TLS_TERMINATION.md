# Phase 2B: TLS 1.3 Termination Implementation (L7 Proxy with Decryption)

**Duration**: Week 3-4 (10 days)
**Dependencies**: None (separate from passthrough)
**Mode**: **TLS Termination - Full Decryption at loxilb**
**Goal**: Enable HTTP inspection, WAF, and mTLS verification at load balancer

---

## Overview

TLS termination enables loxilb to decrypt TLS 1.3 traffic, inspect HTTP content, and optionally verify client certificates (mTLS). This is required for scenarios where plaintext access is needed for security inspection, content filtering, or legacy HTTP-only backends.

**CRITICAL: FULL TLS TERMINATION AT LOXILB**
- loxilb DOES call SSL_accept() to decrypt client traffic
- loxilb CAN verify client certificates (optional mTLS)
- loxilb CAN inspect HTTP headers and content
- loxilb forwards plaintext or re-encrypted traffic to backends

### Performance Target

```
Baseline (standard OpenSSL user-space):
Client → [User recv 20μs] → [OpenSSL decrypt 150μs] → [HTTP parse 50μs] → Backend
Total: 220 μs latency

Optimized (with io_uring + batching):
Client → [io_uring recv 5μs] → [OpenSSL decrypt 150μs] → [HTTP parse 50μs] → Backend
Total: 205 μs latency (7% improvement, mainly from reduced context switches)
```

---

## Architecture

### High-Level Flow (WITH DECRYPTION)

```
┌──────────────────────────────────────────────────────────────┐
│               USER SPACE (sockproxy.c)                       │
├──────────────────────────────────────────────────────────────┤
│                                                              │
│  CLIENT ──[TLS 1.3 Encrypted]──> loxilb                      │
│                                     ↓                        │
│                              SSL_accept()                    │
│                              (decrypt with loxilb cert)      │
│                                     ↓                        │
│                          [PLAINTEXT HTTP DATA]               │
│                                     ↓                        │
│                        Optional: verify_client_cert()        │
│                        (mTLS mode - check clientCAPath)      │
│                                     ↓                        │
│                        HTTP inspection / WAF / filtering     │
│                                     ↓                        │
│                        Forward to backend:                   │
│                        - Option A: Plaintext HTTP            │
│                        - Option B: Re-encrypt with TLS       │
│                                                              │
└──────────────────────────────────────────────────────────────┘
```

### Key Concepts

**What Termination Does:**
- ✅ TLS handshake at loxilb (SSL_accept with loxilb's server certificate)
- ✅ Optional client certificate verification (mTLS mode)
- ✅ Full access to plaintext HTTP data
- ✅ HTTP header inspection and manipulation
- ✅ WAF, content filtering, rate limiting
- ✅ Certificate forwarding to backends via X-Forwarded-Client-Cert

**What Termination Does NOT Do:**
- ❌ End-to-end encryption (TLS terminated at loxilb)
- ❌ Zero-copy kernel forwarding (must decrypt in user space)
- ❌ Backend certificate handling (client sees loxilb's certificate)

**When Termination is Required:**
- ✅ HTTP inspection needed (WAF, DLP, content filtering)
- ✅ Backend is HTTP-only (no TLS support)
- ✅ Need to verify client certificates at load balancer
- ✅ Need to inject/modify HTTP headers
- ✅ Legacy applications requiring plaintext access

**When Termination is NOT Needed:**
- ❌ Backend supports TLS natively → Use Passthrough instead
- ❌ No HTTP inspection required → Use Passthrough instead
- ❌ Want end-to-end encryption → Use Passthrough instead

---

## Certificate Requirements

### Required Certificates at loxilb

**Directory Structure:**
```bash
/etc/loxilb/certs/
├── server.crt            # loxilb's server certificate (REQUIRED)
├── server.key            # loxilb's private key (REQUIRED)
└── client_ca.crt         # CA to verify client certs (REQUIRED for mTLS)
```

**Certificate Generation Example:**

```bash
# 1. Generate loxilb server certificate (self-signed for testing)
openssl req -x509 -newkey rsa:4096 \
  -keyout /etc/loxilb/certs/server.key \
  -out /etc/loxilb/certs/server.crt \
  -days 365 -nodes \
  -subj "/CN=loxilb.example.com"

# 2. For mTLS: Generate client CA (or use existing corporate CA)
openssl req -x509 -newkey rsa:4096 \
  -keyout /tmp/client_ca.key \
  -out /etc/loxilb/certs/client_ca.crt \
  -days 3650 -nodes \
  -subj "/CN=Client-CA"

# 3. Generate client certificate signed by client CA (for testing)
openssl req -newkey rsa:2048 -nodes \
  -keyout /tmp/client.key \
  -out /tmp/client.csr \
  -subj "/CN=test-client"

openssl x509 -req -in /tmp/client.csr \
  -CA /etc/loxilb/certs/client_ca.crt \
  -CAkey /tmp/client_ca.key \
  -CAcreateserial \
  -out /tmp/client.crt \
  -days 365
```

---

## Configuration Examples

### Configuration 1: TLS Termination (No mTLS)

**Use Case:** Standard HTTPS load balancer with HTTP inspection

```bash
curl -X POST http://localhost:11111/config/loadbalancer \
  -H "Content-Type: application/json" \
  -d '{
    "serviceArguments": {
      "externalIP": "20.20.20.1",
      "port": 443,
      "protocol": "https",
      "mode": "termination",              # ← TLS termination mode
      "tls": {
        "certPath": "/etc/loxilb/certs/server.crt",
        "keyPath": "/etc/loxilb/certs/server.key",
        "minVersion": "TLS1.3",
        "cipherSuites": ["TLS_AES_256_GCM_SHA384"]
      }
    },
    "endpoints": [
      {
        "endpointIP": "10.0.1.10",
        "targetPort": 8080,               # ← HTTP backend (plaintext)
        "protocol": "http"
      },
      {
        "endpointIP": "10.0.1.11",
        "targetPort": 8080,
        "protocol": "http"
      }
    ]
  }'
```

---

### Configuration 2: TLS Termination with mTLS

**Use Case:** Zero-trust mTLS verification at load balancer

```bash
curl -X POST http://localhost:11111/config/loadbalancer \
  -H "Content-Type: application/json" \
  -d '{
    "serviceArguments": {
      "externalIP": "20.20.20.1",
      "port": 443,
      "protocol": "https",
      "mode": "termination",
      "tls": {
        "certPath": "/etc/loxilb/certs/server.crt",
        "keyPath": "/etc/loxilb/certs/server.key",
        "clientCA": "/etc/loxilb/certs/client_ca.crt",  # ← mTLS: verify clients
        "verifyClient": "required",      # ← "required", "optional", or "none"
        "forwardClientCert": true        # ← Add X-Forwarded-Client-Cert header
      }
    },
    "endpoints": [
      {
        "endpointIP": "10.0.1.10",
        "targetPort": 8080,
        "protocol": "http"
      }
    ]
  }'
```

**What happens with mTLS:**
1. Client presents certificate during TLS handshake
2. loxilb verifies certificate against `client_ca.crt`
3. If verification fails → reject connection (403 Forbidden)
4. If verification succeeds → decrypt traffic
5. Extract client certificate details (CN, SAN, serial)
6. Forward to backend with HTTP header:
   ```
   X-Forwarded-Client-Cert: -----BEGIN CERTIFICATE-----
   MIIDXTCCAkWgAwIBAgIJAKZ5...
   -----END CERTIFICATE-----
   ```

---

### Configuration 3: TLS Termination with Backend Re-Encryption

**Use Case:** Decrypt at loxilb for inspection, re-encrypt to backend

```bash
curl -X POST http://localhost:11111/config/loadbalancer \
  -H "Content-Type: application/json" \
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
    "endpoints": [
      {
        "endpointIP": "10.0.1.10",
        "targetPort": 8443,               # ← Backend uses TLS
        "protocol": "https",              # ← Re-encrypt to backend
        "tls": {
          "verifyServer": true,           # ← Verify backend cert
          "serverCA": "/etc/loxilb/certs/backend_ca.crt"
        }
      }
    ]
  }'
```

---

## Implementation Tasks

### Task 1.0: TLS Termination Core (Day 1-2)

**File**: `loxilb-ebpf/common/sockproxy_termination.c` (NEW)

```c
#include "sockproxy.h"
#include <openssl/ssl.h>
#include <openssl/err.h>
#include <openssl/x509.h>

/**
 * Setup TLS termination for client connection
 * Creates SSL context, loads certificates, performs SSL_accept()
 */
int
proxy_setup_tls_termination(proxy_fd_ent_t *client_pfe, 
                             proxy_map_ent_t *ent)
{
    SSL_CTX *ssl_ctx = ent->val.ssl_ctx;
    
    if (!ssl_ctx) {
        log_error("SSL context not initialized");
        return -1;
    }
    
    // Create SSL object for this connection
    SSL *ssl = SSL_new(ssl_ctx);
    if (!ssl) {
        log_error("Failed to create SSL object: %s", 
                  ERR_error_string(ERR_get_error(), NULL));
        return -1;
    }
    
    // Bind SSL to socket
    if (SSL_set_fd(ssl, client_pfe->fd) != 1) {
        log_error("Failed to bind SSL to socket");
        SSL_free(ssl);
        return -1;
    }
    
    // Perform TLS handshake (SSL_accept)
    int ret = SSL_accept(ssl);
    if (ret != 1) {
        int err = SSL_get_error(ssl, ret);
        log_error("SSL_accept failed: %s (error code: %d)",
                  ERR_error_string(ERR_get_error(), NULL), err);
        SSL_free(ssl);
        return -1;
    }
    
    // Store SSL object in proxy context
    client_pfe->ssl = ssl;
    client_pfe->ssl_mode = PROXY_SSL_MODE_TERMINATION;
    
    // If mTLS enabled, verify client certificate
    if (ent->val.mtls_enabled) {
        if (proxy_verify_client_certificate(client_pfe, ent) < 0) {
            log_error("Client certificate verification failed");
            SSL_free(ssl);
            client_pfe->ssl = NULL;
            return -1;
        }
    }
    
    log_info("TLS termination established: client_fd=%d version=%s cipher=%s",
             client_pfe->fd, SSL_get_version(ssl), SSL_get_cipher(ssl));
    
    return 0;
}

/**
 * Verify client certificate (mTLS mode)
 * Called after SSL_accept() if mTLS is enabled
 */
static int
proxy_verify_client_certificate(proxy_fd_ent_t *client_pfe,
                                 proxy_map_ent_t *ent)
{
    SSL *ssl = client_pfe->ssl;
    
    // Get client certificate
    X509 *client_cert = SSL_get_peer_certificate(ssl);
    if (!client_cert) {
        log_error("Client did not present certificate (mTLS required)");
        return -1;
    }
    
    // Verify certificate chain
    long verify_result = SSL_get_verify_result(ssl);
    if (verify_result != X509_V_OK) {
        log_error("Client certificate verification failed: %s",
                  X509_verify_cert_error_string(verify_result));
        X509_free(client_cert);
        return -1;
    }
    
    // Extract certificate details for logging/forwarding
    char subject[256], issuer[256];
    X509_NAME_oneline(X509_get_subject_name(client_cert), subject, sizeof(subject));
    X509_NAME_oneline(X509_get_issuer_name(client_cert), issuer, sizeof(issuer));
    
    log_info("Client certificate verified: subject=%s issuer=%s", subject, issuer);
    
    // Store certificate for forwarding to backend
    if (ent->val.forward_client_cert) {
        client_pfe->client_cert = client_cert;  // Keep reference
    } else {
        X509_free(client_cert);
    }
    
    client_pfe->ssl_mtls_verified = 1;
    
    return 0;
}

/**
 * Forward client certificate to backend via HTTP header
 * Adds X-Forwarded-Client-Cert header with PEM-encoded certificate
 */
static int
proxy_add_client_cert_header(proxy_fd_ent_t *client_pfe,
                              char *http_request, size_t *req_len)
{
    if (!client_pfe->client_cert) {
        return 0;  // No certificate to forward
    }
    
    BIO *bio = BIO_new(BIO_s_mem());
    if (!bio) {
        return -1;
    }
    
    // Convert certificate to PEM format
    if (PEM_write_bio_X509(bio, client_pfe->client_cert) != 1) {
        BIO_free(bio);
        return -1;
    }
    
    // Read PEM data
    char *pem_data;
    long pem_len = BIO_get_mem_data(bio, &pem_data);
    
    // Add header to HTTP request
    // (Simplified - real implementation needs proper HTTP parsing)
    char header[4096];
    snprintf(header, sizeof(header), 
             "X-Forwarded-Client-Cert: %.*s\r\n", 
             (int)pem_len, pem_data);
    
    // Insert header into HTTP request
    // (Implementation details omitted)
    
    BIO_free(bio);
    
    return 0;
}
```

---

### Task 1.1: SSL Context Initialization (Day 2)

**File**: `loxilb-ebpf/common/sockproxy_termination.c` (continuation)

```c
/**
 * Initialize SSL context for TLS termination
 * Called once at startup, loads certificates from filesystem
 */
SSL_CTX *
proxy_create_ssl_context(const char *cert_path, 
                         const char *key_path,
                         const char *client_ca_path,
                         int verify_client)
{
    SSL_CTX *ctx;
    
    // Create SSL context (TLS 1.3 only)
    ctx = SSL_CTX_new(TLS_server_method());
    if (!ctx) {
        log_error("Failed to create SSL context");
        return NULL;
    }
    
    // Set minimum TLS version to 1.3
    SSL_CTX_set_min_proto_version(ctx, TLS1_3_VERSION);
    
    // Load server certificate
    if (SSL_CTX_use_certificate_file(ctx, cert_path, SSL_FILETYPE_PEM) != 1) {
        log_error("Failed to load server certificate: %s", cert_path);
        SSL_CTX_free(ctx);
        return NULL;
    }
    
    // Load server private key
    if (SSL_CTX_use_PrivateKey_file(ctx, key_path, SSL_FILETYPE_PEM) != 1) {
        log_error("Failed to load server private key: %s", key_path);
        SSL_CTX_free(ctx);
        return NULL;
    }
    
    // Verify private key matches certificate
    if (SSL_CTX_check_private_key(ctx) != 1) {
        log_error("Private key does not match certificate");
        SSL_CTX_free(ctx);
        return NULL;
    }
    
    // Setup mTLS if client CA provided
    if (client_ca_path) {
        if (SSL_CTX_load_verify_locations(ctx, client_ca_path, NULL) != 1) {
            log_error("Failed to load client CA: %s", client_ca_path);
            SSL_CTX_free(ctx);
            return NULL;
        }
        
        // Set client certificate verification mode
        int verify_mode;
        if (verify_client == 1) {
            verify_mode = SSL_VERIFY_PEER | SSL_VERIFY_FAIL_IF_NO_PEER_CERT;
        } else if (verify_client == 2) {
            verify_mode = SSL_VERIFY_PEER;  // Optional
        } else {
            verify_mode = SSL_VERIFY_NONE;
        }
        
        SSL_CTX_set_verify(ctx, verify_mode, NULL);
        
        log_info("mTLS enabled: client_ca=%s verify_mode=%d", 
                 client_ca_path, verify_client);
    }
    
    log_info("SSL context created: cert=%s key=%s", cert_path, key_path);
    
    return ctx;
}
```

---

## Security Considerations

**Certificate Management:**
- ✅ loxilb's server certificate must be trusted by clients
- ✅ Client CA certificate must be kept secure (for mTLS)
- ✅ Private keys must have restricted permissions (chmod 600)
- ⚠️ Certificate rotation requires loxilb restart

**Security Trade-offs:**
- ❌ **End-to-end encryption broken** - loxilb sees plaintext
- ❌ **Single point of compromise** - if loxilb compromised, traffic decrypted
- ✅ **Enables security controls** - WAF, DLP, content filtering
- ✅ **Centralized mTLS enforcement** - single point of client verification

**Best Practices:**
- Use Hardware Security Module (HSM) for private key storage
- Enable audit logging for all decrypted traffic
- Implement certificate pinning for backend connections
- Rotate certificates regularly (automated with cert-manager)
- Monitor for certificate expiration (Prometheus alerts)

---

## Performance Optimization (Future: io_uring + Batching)

**Current Performance:**
- Latency: ~220 μs (SSL_read + SSL_write overhead)
- Throughput: 50K req/s (limited by OpenSSL user-space crypto)
- CPU: 80% (crypto dominates)

**Phase 2B Optimizations (Week 5-6):**
1. **io_uring integration**: Reduce context switches (see `02_PHASE2A_IO_URING.md`)
2. **Record batching**: Aggregate small requests to amortize overhead
3. **CPU affinity**: Pin OpenSSL crypto to specific cores

**Target Performance (Post-Optimization):**
- Latency: ~205 μs (7% improvement)
- Throughput: 100K req/s (2x improvement)
- CPU: 60% (25% reduction)

---

**Status**: 🟡 Design Complete - Implementation Pending
**Estimated Effort**: 10 days
**Risk Level**: High (OpenSSL complexity, certificate management, security implications)
