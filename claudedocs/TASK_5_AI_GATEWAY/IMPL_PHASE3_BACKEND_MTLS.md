        # Phase 3: Backend mTLS (Mutual TLS Authentication)

**Priority**: 🔴 P1 - CRITICAL  
**Effort**: 1 week, 1 engineer  
**Dependencies**: OpenSSL 3.4.1, Certificate infrastructure  
**Target**: Zero-trust backend authentication with client certificates

---

## 1. Problem Statement

### Current Limitation
```c
// sockproxy.c:1496 - Client SSL context has NO certificate validation
SSL_CTX *ctx = SSL_CTX_new(TLS_client_method());
// Missing: SSL_CTX_use_certificate_file() for client cert
// Missing: SSL_CTX_load_verify_locations() for CA validation
// Missing: SSL_CTX_set_verify() for mutual authentication
```

**Critical Security Gap**:
- LoxiLB can connect to backends over TLS (server certificate verified)
- Backends **cannot verify LoxiLB's identity** (no client certificate)
- This violates **zero-trust security model** (no mutual authentication)
- Vulnerable to **man-in-the-middle attacks** if backend misconfigured

### Zero-Trust Architecture Requirement

**Traditional TLS (One-Way)**:
```
┌──────────┐         TLS          ┌─────────┐
│ LoxiLB   │ ─────────────────────▶│ vLLM    │
│ (Client) │   Server cert only    │ (Server)│
└──────────┘                       └─────────┘
          ◀─ Backend can't verify LoxiLB ─
```

**mTLS (Two-Way)**:
```
┌──────────┐         mTLS         ┌─────────┐
│ LoxiLB   │ ─────────────────────▶│ vLLM    │
│ (Client) │ ◀───── Mutual ──────▶ │ (Server)│
└──────────┘    authentication     └─────────┘
    │                                   │
    ├─ Presents client cert ───────────▶
    │  (LoxiLB identity)                │
    │                                   │
    ◀─ Verifies server cert ────────────┤
       (vLLM identity)
```

**Benefits of mTLS**:
- ✅ **Backend authentication**: vLLM verifies LoxiLB is legitimate
- ✅ **Zero-trust compliance**: Every component must prove identity
- ✅ **Encrypted credentials**: No need for API keys in plaintext
- ✅ **Defense in depth**: TLS + mutual auth protects against rogue proxies

---

## 2. Technical Background

### Certificate Hierarchy

**Production PKI Infrastructure**:
```
                    ┌────────────────────────┐
                    │  Root CA               │
                    │  (Organization CA)     │
                    └───────────┬────────────┘
                                │
                    ┌───────────┴────────────┐
                    │                        │
         ┌──────────▼─────────┐   ┌─────────▼──────────┐
         │ Intermediate CA    │   │ Intermediate CA    │
         │ (LoxiLB Clients)   │   │ (vLLM Backends)    │
         └──────────┬─────────┘   └─────────┬──────────┘
                    │                        │
         ┌──────────▼─────────┐   ┌─────────▼──────────┐
         │ LoxiLB Certificate │   │ vLLM Certificate   │
         │ (Client Cert)      │   │ (Server Cert)      │
         └────────────────────┘   └────────────────────┘
```

**Certificate Validation**:
1. **Server → Client**: vLLM verifies LoxiLB's client cert against "LoxiLB Clients" CA
2. **Client → Server**: LoxiLB verifies vLLM's server cert against "vLLM Backends" CA

### Certificate Components

**LoxiLB Client Certificate** (what LoxiLB presents):
```
Subject: CN=loxilb-prod-001, O=MyOrg, C=US
Issuer: CN=LoxiLB Clients CA, O=MyOrg, C=US
Validity: 2024-01-01 to 2025-01-01
Key Usage: Digital Signature, Key Encipherment
Extended Key Usage: TLS Web Client Authentication
```

**vLLM Server Certificate** (what vLLM presents):
```
Subject: CN=vllm-backend-001.internal, O=MyOrg, C=US
Issuer: CN=vLLM Backends CA, O=MyOrg, C=US
Validity: 2024-01-01 to 2025-01-01
Key Usage: Digital Signature, Key Encipherment
Extended Key Usage: TLS Web Server Authentication
Subject Alternative Name: DNS:vllm-backend-001.internal, IP:10.0.1.100
```

---

## 3. Architecture Design

### 3.1 Certificate Storage

**Directory Structure**:
```bash
/opt/loxilb/cert/
├── mtls-config.yaml           # Configuration file
├── ca/
│   ├── root-ca.crt            # Root CA (for reference)
│   ├── backend-ca.crt         # CA for verifying vLLM server certs
│   └── backend-ca-bundle.crt  # CA bundle (root + intermediates)
├── client/
│   ├── loxilb-client.crt      # LoxiLB client certificate
│   ├── loxilb-client.key      # LoxiLB private key (PROTECT THIS!)
│   └── loxilb-client.p12      # PKCS#12 bundle (optional)
└── crl/
    └── backend-crl.pem        # Certificate Revocation List (optional)
```

**File Permissions** (CRITICAL):
```bash
# Client private key MUST be protected
chmod 400 /opt/loxilb/cert/client/loxilb-client.key
chown loxilb:loxilb /opt/loxilb/cert/client/loxilb-client.key

# Certificate files can be world-readable
chmod 644 /opt/loxilb/cert/client/loxilb-client.crt
chmod 644 /opt/loxilb/cert/ca/backend-ca.crt
```

### 3.2 Configuration File

```yaml
# /opt/loxilb/cert/mtls-config.yaml

mtls:
  # Global enable/disable (can disable mTLS for testing)
  enabled: true
  
  # Client certificate (LoxiLB identity)
  client:
    certificate: /opt/loxilb/cert/client/loxilb-client.crt
    private_key: /opt/loxilb/cert/client/loxilb-client.key
    key_password: null  # If key is encrypted (use environment variable!)
  
  # Backend server verification
  backend:
    # CA certificate for verifying backend server certs
    ca_certificate: /opt/loxilb/cert/ca/backend-ca.crt
    
    # Alternative: CA bundle (multiple CAs)
    # ca_bundle: /opt/loxilb/cert/ca/backend-ca-bundle.crt
    
    # Certificate Revocation List (optional)
    crl: /opt/loxilb/cert/crl/backend-crl.pem
    
    # Verification mode
    verify_mode: strict  # strict|permissive|none
    
    # Hostname verification (IMPORTANT for security)
    verify_hostname: true  # Verify server cert CN/SAN matches hostname
    
    # Allow self-signed certs (DANGER: only for testing!)
    allow_self_signed: false
  
  # TLS version constraints (same as Phase 2)
  tls_version:
    min: "1.2"
    max: "1.3"
  
  # Cipher suites (same as Phase 2)
  ciphers:
    tls13:
      - TLS_AES_256_GCM_SHA384
      - TLS_CHACHA20_POLY1305_SHA256
    tls12:
      - ECDHE-RSA-AES256-GCM-SHA384
      - ECDHE-RSA-AES128-GCM-SHA256
  
  # Certificate rotation (for future use)
  rotation:
    enabled: false
    check_interval_hours: 24
    renew_before_expiry_days: 30
```

---

## 4. Code Implementation

### 4.1 mTLS Context Initialization

```c
// sockproxy.c - NEW FUNCTION

/**
 * Initialize client SSL context with mTLS support
 * 
 * This replaces the old proxy_client_ssl_ctx_init() with full mTLS support:
 * 1. Load client certificate (LoxiLB identity)
 * 2. Load client private key
 * 3. Load backend CA certificate (for server verification)
 * 4. Enable strict certificate verification
 * 
 * @param client_cert Path to LoxiLB client certificate
 * @param client_key Path to LoxiLB private key
 * @param backend_ca Path to backend CA certificate
 * @param verify_mode SSL_VERIFY_PEER | SSL_VERIFY_FAIL_IF_NO_PEER_CERT
 * @return SSL_CTX* on success, NULL on error
 */
SSL_CTX *
proxy_client_mtls_ctx_init(const char *client_cert,
                            const char *client_key,
                            const char *backend_ca,
                            int verify_mode)
{
  SSL_CTX *ctx = SSL_CTX_new(TLS_client_method());
  if (!ctx) {
    log_error("[mTLS] SSL_CTX_new failed");
    return NULL;
  }

  log_info("[mTLS] Initializing client context with mTLS");

  // ============================================================
  // Step 1: Load LoxiLB Client Certificate (Identity)
  // ============================================================
  
  if (SSL_CTX_use_certificate_file(ctx, client_cert, SSL_FILETYPE_PEM) <= 0) {
    log_error("[mTLS] Failed to load client certificate: %s", client_cert);
    ERR_print_errors_fp(stderr);
    SSL_CTX_free(ctx);
    return NULL;
  }
  
  log_info("[mTLS] ✓ Loaded client certificate: %s", client_cert);

  // ============================================================
  // Step 2: Load LoxiLB Private Key
  // ============================================================
  
  if (SSL_CTX_use_PrivateKey_file(ctx, client_key, SSL_FILETYPE_PEM) <= 0) {
    log_error("[mTLS] Failed to load client private key: %s", client_key);
    ERR_print_errors_fp(stderr);
    SSL_CTX_free(ctx);
    return NULL;
  }
  
  log_info("[mTLS] ✓ Loaded client private key: %s", client_key);

  // ============================================================
  // Step 3: Verify Key Matches Certificate
  // ============================================================
  
  if (!SSL_CTX_check_private_key(ctx)) {
    log_error("[mTLS] Private key does not match certificate!");
    log_error("[mTLS] Cert: %s, Key: %s", client_cert, client_key);
    ERR_print_errors_fp(stderr);
    SSL_CTX_free(ctx);
    return NULL;
  }
  
  log_info("[mTLS] ✓ Private key matches certificate");

  // ============================================================
  // Step 4: Load Backend CA Certificate (for Server Verification)
  // ============================================================
  
  if (SSL_CTX_load_verify_locations(ctx, backend_ca, NULL) <= 0) {
    log_error("[mTLS] Failed to load backend CA certificate: %s", backend_ca);
    ERR_print_errors_fp(stderr);
    SSL_CTX_free(ctx);
    return NULL;
  }
  
  log_info("[mTLS] ✓ Loaded backend CA certificate: %s", backend_ca);

  // ============================================================
  // Step 5: Configure Certificate Verification
  // ============================================================
  
  // Set verification mode:
  // - SSL_VERIFY_PEER: Verify server certificate
  // - SSL_VERIFY_FAIL_IF_NO_PEER_CERT: Require server to send certificate
  int verify_flags = verify_mode;
  if (verify_flags == 0) {
    verify_flags = SSL_VERIFY_PEER | SSL_VERIFY_FAIL_IF_NO_PEER_CERT;
  }
  
  SSL_CTX_set_verify(ctx, verify_flags, verify_callback);
  
  // Set verification depth (how many CAs in chain)
  SSL_CTX_set_verify_depth(ctx, 3);  // Root + Intermediate + Leaf
  
  log_info("[mTLS] ✓ Certificate verification enabled (mode=0x%x, depth=3)", verify_flags);

  // ============================================================
  // Step 6: TLS Version and Cipher Configuration (from Phase 2)
  // ============================================================
  
  // Support TLS 1.2 + 1.3 (prefer 1.3)
  SSL_CTX_set_min_proto_version(ctx, TLS1_2_VERSION);
  SSL_CTX_set_max_proto_version(ctx, TLS1_3_VERSION);
  
  // TLS 1.3 cipher suites
  const char *tls13_ciphers = 
    "TLS_AES_256_GCM_SHA384:"
    "TLS_CHACHA20_POLY1305_SHA256:"
    "TLS_AES_128_GCM_SHA256";
  SSL_CTX_set_ciphersuites(ctx, tls13_ciphers);
  
  // TLS 1.2 cipher suites (kTLS-compatible)
  const char *tls12_ciphers =
    "ECDHE-RSA-AES256-GCM-SHA384:"
    "ECDHE-ECDSA-AES256-GCM-SHA384:"
    "ECDHE-RSA-AES128-GCM-SHA256:"
    "ECDHE-ECDSA-AES128-GCM-SHA256";
  SSL_CTX_set_cipher_list(ctx, tls12_ciphers);

  // ============================================================
  // Step 7: Enable kTLS (if supported)
  // ============================================================
  
  SSL_CTX_set_options(ctx, SSL_OP_ENABLE_KTLS);

  // ============================================================
  // Step 8: Security Hardening
  // ============================================================
  
  // Disable weak protocols
  SSL_CTX_set_options(ctx, SSL_OP_NO_SSLv2 | SSL_OP_NO_SSLv3 | SSL_OP_NO_TLSv1 | SSL_OP_NO_TLSv1_1);
  
  // Disable compression (CRIME attack)
  SSL_CTX_set_options(ctx, SSL_OP_NO_COMPRESSION);
  
  // Prefer server cipher order
  SSL_CTX_set_options(ctx, SSL_OP_CIPHER_SERVER_PREFERENCE);
  
  // Enable session caching (performance)
  SSL_CTX_set_session_cache_mode(ctx, SSL_SESS_CACHE_CLIENT);
  SSL_CTX_set_timeout(ctx, 300);  // 5 minutes

  log_info("[mTLS] ✓ Client context initialized successfully");
  return ctx;
}

/**
 * Custom certificate verification callback
 * 
 * This is called during SSL handshake to perform additional checks:
 * - Hostname verification (CN/SAN matches)
 * - Certificate expiry
 * - Extended Key Usage validation
 * 
 * @param preverify_ok 1 if OpenSSL's default verification passed
 * @param x509_ctx X.509 certificate context
 * @return 1 to accept certificate, 0 to reject
 */
static int verify_callback(int preverify_ok, X509_STORE_CTX *x509_ctx)
{
  if (!preverify_ok) {
    // Get error details
    int err = X509_STORE_CTX_get_error(x509_ctx);
    int depth = X509_STORE_CTX_get_error_depth(x509_ctx);
    X509 *cert = X509_STORE_CTX_get_current_cert(x509_ctx);
    
    char subject[256];
    X509_NAME_oneline(X509_get_subject_name(cert), subject, sizeof(subject));
    
    log_error("[mTLS] Certificate verification failed at depth %d:", depth);
    log_error("[mTLS]   Subject: %s", subject);
    log_error("[mTLS]   Error: %s", X509_verify_cert_error_string(err));
    
    // Specific error handling
    switch (err) {
      case X509_V_ERR_CERT_HAS_EXPIRED:
        log_error("[mTLS]   ▶ Certificate has EXPIRED");
        break;
      case X509_V_ERR_CERT_NOT_YET_VALID:
        log_error("[mTLS]   ▶ Certificate not yet valid");
        break;
      case X509_V_ERR_DEPTH_ZERO_SELF_SIGNED_CERT:
        log_error("[mTLS]   ▶ Self-signed certificate (not trusted)");
        break;
      case X509_V_ERR_UNABLE_TO_GET_ISSUER_CERT:
        log_error("[mTLS]   ▶ Cannot find issuer CA certificate");
        break;
      default:
        break;
    }
    
    return 0;  // Reject certificate
  }
  
  // Additional checks (even if preverify_ok)
  X509 *cert = X509_STORE_CTX_get_current_cert(x509_ctx);
  
  // Check Extended Key Usage (must include "TLS Web Server Authentication")
  int critical;
  EXTENDED_KEY_USAGE *ext_usage = X509_get_ext_d2i(cert, NID_ext_key_usage, &critical, NULL);
  if (ext_usage) {
    int found_server_auth = 0;
    for (int i = 0; i < sk_ASN1_OBJECT_num(ext_usage); i++) {
      ASN1_OBJECT *obj = sk_ASN1_OBJECT_value(ext_usage, i);
      if (OBJ_obj2nid(obj) == NID_server_auth) {
        found_server_auth = 1;
        break;
      }
    }
    EXTENDED_KEY_USAGE_free(ext_usage);
    
    if (!found_server_auth) {
      log_error("[mTLS] Certificate missing 'TLS Web Server Authentication' in EKU");
      return 0;  // Reject
    }
  }
  
  log_debug("[mTLS] ✓ Certificate verification passed");
  return 1;  // Accept certificate
}
```

### 4.2 Hostname Verification

```c
/**
 * Verify backend server hostname matches certificate CN/SAN
 * 
 * This MUST be called after SSL_connect() to prevent MITM attacks.
 * OpenSSL does NOT automatically verify hostname (unlike browsers).
 * 
 * @param ssl SSL connection
 * @param hostname Expected hostname (e.g., "vllm-backend-001.internal")
 * @return 1 on success, 0 on failure
 */
int verify_hostname(SSL *ssl, const char *hostname)
{
  X509 *cert = SSL_get_peer_certificate(ssl);
  if (!cert) {
    log_error("[mTLS] Server did not present certificate");
    return 0;
  }

  log_debug("[mTLS] Verifying hostname: %s", hostname);

  // Modern OpenSSL API (OpenSSL 1.1.0+)
  int ret = X509_check_host(cert, hostname, strlen(hostname), 
                             X509_CHECK_FLAG_NO_PARTIAL_WILDCARDS, NULL);
  
  if (ret == 1) {
    log_info("[mTLS] ✓ Hostname verification passed: %s", hostname);
    X509_free(cert);
    return 1;
  } else if (ret == 0) {
    log_error("[mTLS] Hostname verification FAILED: %s", hostname);
    log_error("[mTLS] Certificate does not match hostname");
    
    // Print certificate CN for debugging
    char subject[256];
    X509_NAME_oneline(X509_get_subject_name(cert), subject, sizeof(subject));
    log_error("[mTLS] Certificate Subject: %s", subject);
    
    X509_free(cert);
    return 0;
  } else {
    log_error("[mTLS] X509_check_host error: %d", ret);
    X509_free(cert);
    return 0;
  }
}
```

### 4.3 Integration with Connection Setup

```c
// sockproxy.c:928 - Modify proxy_setup_ep_connect()

static int
proxy_setup_ep_connect(uint32_t epip, uint16_t epport, uint8_t protocol,
                       void *ssl_ctx, void **ssl)
{
  int fd;
  struct sockaddr_in sa;
  int ret;

  // ... existing socket creation code ...

  // If SSL is required
  if (ssl_ctx) {
    SSL *s = SSL_new((SSL_CTX *)ssl_ctx);
    if (!s) {
      log_error("[SSL] SSL_new failed");
      close(fd);
      return -1;
    }

    SSL_set_fd(s, fd);
    
    // *** NEW: Set expected hostname for verification ***
    // Convert IP to hostname (from DNS or configuration)
    char hostname[256];
    if (get_backend_hostname(epip, hostname, sizeof(hostname)) == 0) {
      // Enable automatic hostname verification (OpenSSL 1.0.2+)
      SSL_set_hostflags(s, X509_CHECK_FLAG_NO_PARTIAL_WILDCARDS);
      SSL_set1_host(s, hostname);
      log_debug("[mTLS] Expected hostname: %s", hostname);
    } else {
      log_warn("[mTLS] Could not resolve hostname for IP %s, skipping hostname verification",
               inet_ntoa(*(struct in_addr *)&epip));
    }

    // Perform SSL handshake
    ret = proxy_ssl_connect(fd, s);
    if (ret < 0) {
      log_error("[SSL] SSL handshake failed");
      SSL_free(s);
      close(fd);
      return -1;
    }

    // *** NEW: Verify hostname manually (defense-in-depth) ***
    if (hostname[0] != '\0') {
      if (verify_hostname(s, hostname) != 1) {
        log_error("[mTLS] Hostname verification failed, closing connection");
        SSL_free(s);
        close(fd);
        return -1;
      }
    }

    // *** NEW: Log certificate details ***
    X509 *peer_cert = SSL_get_peer_certificate(s);
    if (peer_cert) {
      char subject[256];
      X509_NAME_oneline(X509_get_subject_name(peer_cert), subject, sizeof(subject));
      log_info("[mTLS] Backend certificate: %s", subject);
      
      // Check expiry
      int days, seconds;
      ASN1_TIME *not_after = X509_get_notAfter(peer_cert);
      ASN1_TIME_diff(&days, &seconds, NULL, not_after);
      if (days < 30) {
        log_warn("[mTLS] Certificate expires in %d days!", days);
      }
      
      X509_free(peer_cert);
    }

    *ssl = s;
  }

  return fd;
}

/**
 * Helper: Get backend hostname from IP address
 * 
 * This can lookup from:
 * 1. Configuration file (IP → hostname mapping)
 * 2. DNS reverse lookup (PTR record)
 * 3. Kubernetes service name (if in K8s)
 * 
 * @param ip Backend IP address (network byte order)
 * @param hostname Output buffer
 * @param hostname_len Buffer size
 * @return 0 on success, -1 on error
 */
static int
get_backend_hostname(uint32_t ip, char *hostname, size_t hostname_len)
{
  // Method 1: Lookup from configuration (PREFERRED)
  // TODO: Load from mtls-config.yaml
  
  // Method 2: DNS reverse lookup (PTR)
  struct sockaddr_in sa;
  sa.sin_family = AF_INET;
  sa.sin_addr.s_addr = ip;
  
  int ret = getnameinfo((struct sockaddr *)&sa, sizeof(sa),
                        hostname, hostname_len,
                        NULL, 0, NI_NAMEREQD);
  
  if (ret == 0) {
    log_debug("[mTLS] Resolved %s → %s", 
              inet_ntoa(sa.sin_addr), hostname);
    return 0;
  } else {
    log_debug("[mTLS] DNS reverse lookup failed for %s: %s",
              inet_ntoa(sa.sin_addr), gai_strerror(ret));
    return -1;
  }
}
```

---

## 5. Configuration Loading

### 5.1 YAML Parser Integration

```c
// sockproxy.c - NEW FUNCTION

#include <yaml.h>

typedef struct mtls_config {
  uint8_t enabled;
  char client_cert[256];
  char client_key[256];
  char backend_ca[256];
  uint8_t verify_hostname;
  uint8_t allow_self_signed;
  char verify_mode[16];  // "strict", "permissive", "none"
} mtls_config_t;

/**
 * Load mTLS configuration from YAML file
 * 
 * @param config_file Path to mtls-config.yaml
 * @param config Output configuration structure
 * @return 0 on success, -1 on error
 */
int load_mtls_config(const char *config_file, mtls_config_t *config)
{
  FILE *fp = fopen(config_file, "r");
  if (!fp) {
    log_error("[mTLS] Cannot open config file: %s", config_file);
    return -1;
  }

  yaml_parser_t parser;
  yaml_event_t event;

  if (!yaml_parser_initialize(&parser)) {
    log_error("[mTLS] Failed to initialize YAML parser");
    fclose(fp);
    return -1;
  }

  yaml_parser_set_input_file(&parser, fp);

  // Set defaults
  config->enabled = 1;
  config->verify_hostname = 1;
  config->allow_self_signed = 0;
  strcpy(config->verify_mode, "strict");

  // Parse YAML (simplified - production needs full parsing)
  int done = 0;
  while (!done) {
    if (!yaml_parser_parse(&parser, &event)) {
      log_error("[mTLS] YAML parse error");
      break;
    }

    // Handle YAML events (simplified example)
    if (event.type == YAML_SCALAR_EVENT) {
      const char *value = (const char *)event.data.scalar.value;
      
      // TODO: Implement full YAML parsing
      // This is just a placeholder - production needs proper key-value parsing
      
      if (strcmp(value, "certificate") == 0) {
        yaml_parser_parse(&parser, &event);
        strncpy(config->client_cert, (char *)event.data.scalar.value, sizeof(config->client_cert) - 1);
      }
      // ... parse other fields ...
    }

    done = (event.type == YAML_STREAM_END_EVENT);
    yaml_event_delete(&event);
  }

  yaml_parser_delete(&parser);
  fclose(fp);

  log_info("[mTLS] Configuration loaded from %s", config_file);
  log_info("[mTLS]   enabled: %d", config->enabled);
  log_info("[mTLS]   client_cert: %s", config->client_cert);
  log_info("[mTLS]   backend_ca: %s", config->backend_ca);
  
  return 0;
}
```

### 5.2 Initialization at Startup

```c
// sockproxy.c:4321 - Modify proxy_main()

int
proxy_main(sockmap_cb_t sockmap_cb, int ktls_enabled)
{
  // ... existing code ...

  // *** NEW: Load mTLS configuration ***
  mtls_config_t mtls_cfg;
  const char *mtls_config_file = "/opt/loxilb/cert/mtls-config.yaml";
  
  if (access(mtls_config_file, R_OK) == 0) {
    if (load_mtls_config(mtls_config_file, &mtls_cfg) == 0 && mtls_cfg.enabled) {
      log_info("[mTLS] Enabled - Loading client certificates");
      
      // Initialize mTLS client context (replaces old client context)
      SSL_CTX *mtls_ctx = proxy_client_mtls_ctx_init(
        mtls_cfg.client_cert,
        mtls_cfg.client_key,
        mtls_cfg.backend_ca,
        SSL_VERIFY_PEER | SSL_VERIFY_FAIL_IF_NO_PEER_CERT
      );
      
      if (!mtls_ctx) {
        log_error("[mTLS] Failed to initialize mTLS context");
        return -1;
      }
      
      // Store globally for backend connections
      proxy_struct->mtls_ctx = mtls_ctx;
      
    } else {
      log_info("[mTLS] Disabled in configuration");
    }
  } else {
    log_info("[mTLS] Config file not found: %s (using default TLS)", mtls_config_file);
  }

  // ... rest of initialization ...
}
```

---

## 6. Testing Strategy

### 6.1 Certificate Generation (for Testing)

```bash
#!/bin/bash
# generate_test_certs.sh - Generate self-signed certs for testing

set -e

CERT_DIR="/opt/loxilb/cert"
mkdir -p $CERT_DIR/{ca,client,crl}

echo "=== Generating Root CA ==="
openssl req -x509 -newkey rsa:4096 -sha256 -days 365 -nodes \
  -keyout $CERT_DIR/ca/root-ca.key \
  -out $CERT_DIR/ca/root-ca.crt \
  -subj "/CN=Test Root CA/O=LoxiLB Test/C=US"

echo "=== Generating Backend CA (for vLLM servers) ==="
openssl req -x509 -newkey rsa:4096 -sha256 -days 365 -nodes \
  -keyout $CERT_DIR/ca/backend-ca.key \
  -out $CERT_DIR/ca/backend-ca.crt \
  -subj "/CN=Backend CA/O=LoxiLB Test/C=US"

echo "=== Generating LoxiLB Client Certificate ==="
# Private key
openssl genrsa -out $CERT_DIR/client/loxilb-client.key 4096

# Certificate Signing Request
openssl req -new -key $CERT_DIR/client/loxilb-client.key \
  -out $CERT_DIR/client/loxilb-client.csr \
  -subj "/CN=loxilb-test-001/O=LoxiLB Test/C=US"

# Sign with Root CA
openssl x509 -req -in $CERT_DIR/client/loxilb-client.csr \
  -CA $CERT_DIR/ca/root-ca.crt \
  -CAkey $CERT_DIR/ca/root-ca.key \
  -CAcreateserial \
  -out $CERT_DIR/client/loxilb-client.crt \
  -days 365 -sha256 \
  -extfile <(echo "extendedKeyUsage=clientAuth")

echo "=== Generating vLLM Backend Certificate ==="
# Private key
openssl genrsa -out /tmp/vllm-backend.key 4096

# CSR with SAN (Subject Alternative Name)
openssl req -new -key /tmp/vllm-backend.key \
  -out /tmp/vllm-backend.csr \
  -subj "/CN=vllm-backend-001.internal/O=LoxiLB Test/C=US" \
  -addext "subjectAltName=DNS:vllm-backend-001.internal,IP:10.0.1.100"

# Sign with Backend CA
openssl x509 -req -in /tmp/vllm-backend.csr \
  -CA $CERT_DIR/ca/backend-ca.crt \
  -CAkey $CERT_DIR/ca/backend-ca.key \
  -CAcreateserial \
  -out /tmp/vllm-backend.crt \
  -days 365 -sha256 \
  -extfile <(echo "extendedKeyUsage=serverAuth")

echo "=== Setting Permissions ==="
chmod 400 $CERT_DIR/client/loxilb-client.key
chmod 644 $CERT_DIR/client/loxilb-client.crt
chmod 644 $CERT_DIR/ca/*.crt

echo "✓ Certificates generated successfully"
echo "LoxiLB client cert: $CERT_DIR/client/loxilb-client.crt"
echo "vLLM backend cert: /tmp/vllm-backend.crt"
```

### 6.2 Mock vLLM Server (for Testing)

```bash
#!/bin/bash
# run_mock_vllm_server.sh - Mock HTTPS server with mTLS

# Start OpenSSL s_server with mTLS
openssl s_server \
  -accept 8443 \
  -cert /tmp/vllm-backend.crt \
  -key /tmp/vllm-backend.key \
  -CAfile /opt/loxilb/cert/ca/root-ca.crt \
  -Verify 1 \
  -tls1_2 -tls1_3 \
  -www

# Test with curl (should succeed with mTLS):
curl -v --cacert /opt/loxilb/cert/ca/backend-ca.crt \
  --cert /opt/loxilb/cert/client/loxilb-client.crt \
  --key /opt/loxilb/cert/client/loxilb-client.key \
  https://localhost:8443/
```

### 6.3 Integration Test

```c
// test_mtls.c - Unit test for mTLS

#include <assert.h>
#include "sockproxy.h"

int main() {
  // Initialize mTLS context
  SSL_CTX *ctx = proxy_client_mtls_ctx_init(
    "/opt/loxilb/cert/client/loxilb-client.crt",
    "/opt/loxilb/cert/client/loxilb-client.key",
    "/opt/loxilb/cert/ca/backend-ca.crt",
    SSL_VERIFY_PEER | SSL_VERIFY_FAIL_IF_NO_PEER_CERT
  );
  
  assert(ctx != NULL);
  
  // Connect to mock server
  int fd = socket(AF_INET, SOCK_STREAM, 0);
  struct sockaddr_in sa;
  sa.sin_family = AF_INET;
  sa.sin_port = htons(8443);
  inet_pton(AF_INET, "127.0.0.1", &sa.sin_addr);
  
  assert(connect(fd, (struct sockaddr *)&sa, sizeof(sa)) == 0);
  
  // SSL handshake
  SSL *ssl = SSL_new(ctx);
  SSL_set_fd(ssl, fd);
  
  assert(SSL_connect(ssl) == 1);
  
  // Verify hostname
  assert(verify_hostname(ssl, "localhost") == 1);
  
  printf("✓ mTLS test passed\n");
  
  SSL_free(ssl);
  close(fd);
  SSL_CTX_free(ctx);
  return 0;
}
```

---

## 7. Rollout Plan

### Days 1-2: Certificate Infrastructure
- [ ] Design certificate hierarchy (Root CA, Intermediate CAs)
- [ ] Generate test certificates (self-signed for development)
- [ ] Create mtls-config.yaml template
- [ ] Document certificate generation process

### Days 3-4: Code Implementation
- [ ] Implement `proxy_client_mtls_ctx_init()`
- [ ] Implement `verify_callback()` and `verify_hostname()`
- [ ] Implement `load_mtls_config()` (YAML parsing)
- [ ] Modify `proxy_setup_ep_connect()` for mTLS

### Day 5: Testing & Integration
- [ ] Unit test: Certificate loading
- [ ] Integration test: mTLS handshake with mock server
- [ ] End-to-end test: LoxiLB → vLLM with mTLS
- [ ] Performance test: mTLS vs plain TLS overhead

---

## 8. Acceptance Criteria

- [ ] LoxiLB presents client certificate to backends
- [ ] Backend certificate verification works (CA chain validated)
- [ ] Hostname verification prevents MITM attacks
- [ ] Invalid/expired certificates rejected
- [ ] Configuration loaded from YAML file
- [ ] Graceful fallback if mTLS disabled
- [ ] Performance: <5% overhead vs plain TLS

---

## 9. Production Considerations

### Certificate Rotation
```c
// TODO: Implement certificate rotation
// - Monitor certificate expiry
// - Reload certificates without downtime
// - Graceful handling of expired certs
```

### Monitoring
```c
// Prometheus metrics
mtls_handshake_total{result="success"} 1234
mtls_handshake_total{result="failure"} 5
mtls_certificate_expiry_days{cert="loxilb-client"} 87
```

---

## 10. Success Metrics

- **Security**: 100% of backend connections use mTLS
- **Reliability**: Zero certificate validation errors in production
- **Performance**: <10ms additional latency from mTLS
- **Compliance**: Passes security audit (zero-trust requirements)
