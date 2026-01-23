# Phase 2: TLS 1.3 Production Hardening

**Priority**: 🔴 P1 - CRITICAL  
**Effort**: 1 week, 1 engineer  
**Dependencies**: OpenSSL 3.4.1  
**Target**: Support TLS 1.3 with graceful kTLS fallback

---

## 1. Problem Statement

### Current Limitation
```c
// sockproxy.c:1403 - Forced to TLS 1.2 for kTLS compatibility
SSL_CTX_set_min_proto_version(ctx, TLS1_2_VERSION);
SSL_CTX_set_max_proto_version(ctx, TLS1_2_VERSION);  // ❌ TLS 1.3 disabled
```

**Critical Issues**:
- Modern clients expect TLS 1.3 (Chrome, Firefox, Safari default to 1.3)
- TLS 1.2 has known vulnerabilities (BEAST, CRIME, POODLE)
- Enterprise security policies mandate TLS 1.3
- **kTLS limitation**: Linux kernel only supports TLS 1.2 offload (TLS 1.3 unsupported)

### Security Implications

| Vulnerability | TLS 1.2 | TLS 1.3 |
|---------------|---------|---------|
| **BEAST** | Vulnerable (CBC mode) | Not vulnerable (AEAD only) |
| **CRIME** | Vulnerable (compression) | Not vulnerable (no compression) |
| **Forward Secrecy** | Optional (depends on cipher) | Mandatory (all ciphers) |
| **Handshake Encryption** | Plaintext ServerHello | Encrypted (after ServerHello) |
| **0-RTT Resumption** | Not supported | Supported (early data) |
| **Handshake Latency** | 2-RTT | 1-RTT (faster) |

### Performance Impact

**TLS 1.3 Benefits**:
- **50% faster handshake** (1-RTT vs 2-RTT)
- **Zero-RTT resumption** for returning clients (saves 1 RTT)
- **Better cipher suites** (ChaCha20-Poly1305 for mobile, AES-GCM for hardware)

**kTLS Trade-off**:
- kTLS offload **only works with TLS 1.2**
- TLS 1.3 requires **userspace OpenSSL** (no kernel offload)
- Must choose: Security (TLS 1.3) vs Performance (kTLS)

---

## 2. Technical Background

### TLS 1.2 vs TLS 1.3 Protocol Differences

#### Handshake Comparison
```
TLS 1.2 (2-RTT):
Client                                Server
------                                ------
ClientHello           -------->
                                  ServerHello
                                  Certificate
                                  ServerKeyExchange
                      <--------  ServerHelloDone
ClientKeyExchange
ChangeCipherSpec
Finished              -------->
                                  ChangeCipherSpec
                      <--------  Finished
[Application Data]    <------->  [Application Data]

Total: 2 round trips before application data


TLS 1.3 (1-RTT):
Client                                Server
------                                ------
ClientHello           -------->
  + key_share
  + signature_algorithms
                                  ServerHello
                                    + key_share
                                  {EncryptedExtensions}
                                  {Certificate}
                                  {CertificateVerify}
                      <--------  {Finished}
{Finished}            -------->
[Application Data]    <------->  [Application Data]

Total: 1 round trip before application data
{} = encrypted with handshake keys
```

### Cipher Suite Changes

**TLS 1.2 Cipher Suites** (100+ combinations):
```
TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256
TLS_ECDHE_RSA_WITH_AES_256_GCM_SHA384
TLS_ECDHE_RSA_WITH_CHACHA20_POLY1305_SHA256
TLS_RSA_WITH_AES_128_CBC_SHA256  ← INSECURE (no forward secrecy)
```

**TLS 1.3 Cipher Suites** (only 5 AEAD suites):
```
TLS_AES_128_GCM_SHA256
TLS_AES_256_GCM_SHA384
TLS_CHACHA20_POLY1305_SHA256
TLS_AES_128_CCM_SHA256
TLS_AES_128_CCM_8_SHA256
```

**Key Difference**: TLS 1.3 removes weak ciphers (CBC mode, RSA key exchange, no forward secrecy).

---

## 3. Architecture Design

### 3.1 Strategy: Dynamic TLS Version with kTLS Fallback

**Decision Tree**:
```
┌─────────────────────────────────────────────────────────────┐
│ SSL Handshake Complete                                      │
└────────────────────┬────────────────────────────────────────┘
                     │
                     ▼
           ┌─────────────────────┐
           │ What TLS version    │
           │ was negotiated?     │
           └─────────┬───────────┘
                     │
         ┌───────────┴───────────┐
         │                       │
         ▼                       ▼
  ┌──────────┐          ┌──────────────┐
  │ TLS 1.2  │          │  TLS 1.3     │
  └─────┬────┘          └──────┬───────┘
        │                      │
        ▼                      ▼
  ┌───────────────┐      ┌───────────────────┐
  │ Try kTLS      │      │ Use userspace SSL │
  │ offload       │      │ (kTLS unsupported)│
  └───┬───────────┘      └───────────────────┘
      │
      ▼
┌──────────────┐
│ Success?     │
└──┬───────────┘
   │
   ├─ Yes → Use kernel crypto (high performance)
   │
   └─ No  → Fallback to userspace OpenSSL
```

### 3.2 Implementation Approach

**Three-Tier Strategy**:

1. **Advertise both TLS 1.2 and 1.3** (let client choose)
2. **Try kTLS if TLS 1.2 negotiated** (performance path)
3. **Use userspace SSL if TLS 1.3 or kTLS fails** (compatibility path)

This gives us:
- ✅ **Security**: TLS 1.3 available for modern clients
- ✅ **Performance**: kTLS for TLS 1.2 clients (if kernel supports it)
- ✅ **Compatibility**: Graceful fallback to userspace SSL

---

## 4. Code Implementation

### 4.1 SSL Context Initialization (Server Side)

```c
// sockproxy.c:1396 - Replace proxy_server_ssl_ctx_init()

/**
 * Initialize server SSL context with TLS 1.2 + 1.3 support
 * 
 * Strategy:
 * - Advertise both TLS 1.2 and 1.3 (client chooses)
 * - Prefer strong cipher suites
 * - Enable kTLS conditionally (TLS 1.2 only)
 * 
 * @return SSL_CTX* on success, NULL on error
 */
SSL_CTX *
proxy_server_ssl_ctx_init(void)
{
  SSL_CTX *ctx = SSL_CTX_new(TLS_server_method());
  if (!ctx) {
    log_error("[SSL] SSL_CTX_new failed");
    return NULL;
  }

  // *** NEW: Support both TLS 1.2 and 1.3 ***
  // Advertise 1.3 (preferred) but allow 1.2 fallback for kTLS
  SSL_CTX_set_min_proto_version(ctx, TLS1_2_VERSION);
  SSL_CTX_set_max_proto_version(ctx, TLS1_3_VERSION);  // Enable TLS 1.3
  
  log_info("[SSL] TLS versions: 1.2-1.3 (1.3 preferred, 1.2 for kTLS compatibility)");

  // *** NEW: Configure TLS 1.3 cipher suites ***
  // Only AEAD ciphers (secure by design)
  const char *tls13_ciphers = 
    "TLS_AES_256_GCM_SHA384:"           // Best for hardware AES-NI
    "TLS_CHACHA20_POLY1305_SHA256:"     // Best for mobile/ARM
    "TLS_AES_128_GCM_SHA256";           // Fastest (lower security)
  
  if (SSL_CTX_set_ciphersuites(ctx, tls13_ciphers) != 1) {
    log_error("[SSL] Failed to set TLS 1.3 cipher suites");
    SSL_CTX_free(ctx);
    return NULL;
  }
  
  log_info("[SSL] TLS 1.3 ciphers: %s", tls13_ciphers);

  // *** NEW: Configure TLS 1.2 cipher suites (kTLS-compatible) ***
  // Only forward-secret ECDHE + AEAD (no CBC, no RSA key exchange)
  const char *tls12_ciphers =
    "ECDHE-RSA-AES256-GCM-SHA384:"      // Strong (256-bit)
    "ECDHE-ECDSA-AES256-GCM-SHA384:"    // Strong (ECDSA)
    "ECDHE-RSA-AES128-GCM-SHA256:"      // Fast (128-bit) ← kTLS compatible
    "ECDHE-ECDSA-AES128-GCM-SHA256:"    // Fast (ECDSA)
    "ECDHE-RSA-CHACHA20-POLY1305:"      // Mobile-optimized
    "ECDHE-ECDSA-CHACHA20-POLY1305";    // Mobile-optimized
  
  if (SSL_CTX_set_cipher_list(ctx, tls12_ciphers) != 1) {
    log_error("[SSL] Failed to set TLS 1.2 cipher list");
    SSL_CTX_free(ctx);
    return NULL;
  }
  
  log_info("[SSL] TLS 1.2 ciphers: %s", tls12_ciphers);

  // *** Enable kTLS at SSL_CTX level (will be conditionally used) ***
  // OpenSSL will automatically use kTLS if:
  // 1. TLS 1.2 negotiated (not 1.3)
  // 2. Cipher is AES-GCM-128 or AES-GCM-256
  // 3. Kernel supports kTLS (checked later)
  SSL_CTX_set_options(ctx, SSL_OP_ENABLE_KTLS);
  
  log_info("[SSL] kTLS enabled (will activate for TLS 1.2 + AES-GCM only)");

  // Security hardening (unchanged)
  SSL_CTX_set_options(ctx, SSL_OP_NO_SSLv2 | SSL_OP_NO_SSLv3);
  SSL_CTX_set_options(ctx, SSL_OP_NO_COMPRESSION);  // Prevent CRIME
  SSL_CTX_set_options(ctx, SSL_OP_CIPHER_SERVER_PREFERENCE);

  // Session resumption (TLS 1.2 + 1.3)
  SSL_CTX_set_session_cache_mode(ctx, SSL_SESS_CACHE_SERVER);
  SSL_CTX_set_timeout(ctx, 300);  // 5 minutes

  // *** NEW: Enable TLS 1.3 early data (0-RTT) ***
  // WARNING: Early data is vulnerable to replay attacks
  // Only enable if application is idempotent (safe to replay)
  // For LLM inference: DISABLE (POST requests not idempotent)
  SSL_CTX_set_max_early_data(ctx, 0);  // Disable 0-RTT for safety
  
  log_info("[SSL] TLS 1.3 early data: DISABLED (POST requests not idempotent)");

  return ctx;
}
```

### 4.2 Client SSL Context (for Backend Connections)

```c
// sockproxy.c:1494 - Replace proxy_client_ssl_ctx_init()

/**
 * Initialize client SSL context for backend connections
 * 
 * Strategy:
 * - Prefer TLS 1.3 for security
 * - Fallback to TLS 1.2 if backend doesn't support 1.3
 * - Support kTLS for TLS 1.2 connections
 * 
 * @return SSL_CTX* on success, NULL on error
 */
SSL_CTX *
proxy_client_ssl_ctx_init(void)
{
  SSL_CTX *ctx = SSL_CTX_new(TLS_client_method());
  if (!ctx) {
    log_error("[SSL] SSL_CTX_new (client) failed");
    return NULL;
  }

  // *** NEW: Prefer TLS 1.3, allow 1.2 fallback ***
  SSL_CTX_set_min_proto_version(ctx, TLS1_2_VERSION);
  SSL_CTX_set_max_proto_version(ctx, TLS1_3_VERSION);
  
  log_info("[SSL] Client TLS versions: 1.2-1.3 (1.3 preferred)");

  // *** TLS 1.3 cipher suites (same as server) ***
  const char *tls13_ciphers = 
    "TLS_AES_256_GCM_SHA384:"
    "TLS_CHACHA20_POLY1305_SHA256:"
    "TLS_AES_128_GCM_SHA256";
  
  SSL_CTX_set_ciphersuites(ctx, tls13_ciphers);

  // *** TLS 1.2 cipher suites (same as server) ***
  const char *tls12_ciphers =
    "ECDHE-RSA-AES256-GCM-SHA384:"
    "ECDHE-ECDSA-AES256-GCM-SHA384:"
    "ECDHE-RSA-AES128-GCM-SHA256:"
    "ECDHE-ECDSA-AES128-GCM-SHA256:"
    "ECDHE-RSA-CHACHA20-POLY1305:"
    "ECDHE-ECDSA-CHACHA20-POLY1305";
  
  SSL_CTX_set_cipher_list(ctx, tls12_ciphers);

  // Enable kTLS (conditional on TLS 1.2)
  SSL_CTX_set_options(ctx, SSL_OP_ENABLE_KTLS);

  // Load CA certificates for backend verification
  if (SSL_CTX_load_verify_locations(ctx, NULL, PROXY_SSL_CA_DIR) <= 0) {
    log_warn("[SSL] Failed to load CA certificates from %s", PROXY_SSL_CA_DIR);
  }

  // Verify backend certificates (important for security)
  SSL_CTX_set_verify(ctx, SSL_VERIFY_PEER, NULL);

  return ctx;
}
```

### 4.3 Conditional kTLS Activation

```c
// sockproxy.c:866 - Modify proxy_ssl_connect() to handle TLS version

/**
 * Perform SSL handshake and conditionally enable kTLS
 * 
 * Decision logic:
 * 1. Complete SSL handshake (TLS version negotiated)
 * 2. Check negotiated TLS version
 * 3. If TLS 1.2 + AES-GCM → Try kTLS
 * 4. If TLS 1.3 or kTLS fails → Use userspace SSL
 * 
 * @param fd Socket file descriptor
 * @param ssl SSL connection object
 * @return 0 on success, -1 on error
 */
static int
proxy_ssl_connect(int fd, void *ssl)
{
  int ret;
  SSL *s = (SSL *)ssl;

  // Perform SSL handshake
  ret = SSL_connect(s);
  if (ret <= 0) {
    int err = SSL_get_error(s, ret);
    if (err == SSL_ERROR_WANT_READ || err == SSL_ERROR_WANT_WRITE) {
      return -EAGAIN;  // Non-blocking I/O in progress
    }
    log_error("[SSL] SSL_connect failed: %d", err);
    ERR_print_errors_fp(stderr);
    return -1;
  }

  log_info("[SSL] ✓ Handshake complete on fd=%d", fd);

  // *** NEW: Check negotiated TLS version ***
  int tls_version = SSL_version(s);
  const char *version_str = SSL_get_version(s);
  const char *cipher_str = SSL_get_cipher_name(s);
  
  log_info("[SSL] fd=%d: Protocol=%s, Cipher=%s", fd, version_str, cipher_str);

  // *** NEW: Conditional kTLS activation ***
  if (tls_version == TLS1_2_VERSION) {
    // TLS 1.2 → Try kTLS offload
    log_debug("[SSL] fd=%d: TLS 1.2 detected, attempting kTLS offload", fd);
    
    int ktls_ret = ktls_try_offload(s, fd, 1);  // 1 = client mode
    if (ktls_ret == 0) {
      log_info("[SSL] ✓ kTLS offload enabled on fd=%d (kernel crypto)", fd);
    } else {
      log_info("[SSL] fd=%d: kTLS not available, using userspace OpenSSL", fd);
      // Not an error - userspace SSL still works
    }
    
  } else if (tls_version == TLS1_3_VERSION) {
    // TLS 1.3 → Cannot use kTLS (kernel limitation)
    log_info("[SSL] fd=%d: TLS 1.3 negotiated, using userspace OpenSSL", fd);
    log_info("[SSL] fd=%d: kTLS not supported for TLS 1.3 (kernel limitation)", fd);
    
  } else {
    log_warn("[SSL] fd=%d: Unknown TLS version 0x%x", fd, tls_version);
  }

  return 0;
}
```

### 4.4 Server-Side Handshake (Similar Logic)

```c
// sockproxy.c:3004 - Modify proxy_ssl_accept()

static int
proxy_ssl_accept(void *ssl, int fd)
{
  int ret;
  SSL *s = (SSL *)ssl;

  ret = SSL_accept(s);
  if (ret <= 0) {
    int err = SSL_get_error(s, ret);
    if (err == SSL_ERROR_WANT_READ || err == SSL_ERROR_WANT_WRITE) {
      return -EAGAIN;
    }
    log_error("[SSL] SSL_accept failed: %d", err);
    ERR_print_errors_fp(stderr);
    return -1;
  }

  log_info("[SSL] ✓ Accept complete on fd=%d", fd);

  // *** NEW: Check negotiated TLS version (same as client) ***
  int tls_version = SSL_version(s);
  const char *version_str = SSL_get_version(s);
  const char *cipher_str = SSL_get_cipher_name(s);
  
  log_info("[SSL] fd=%d: Protocol=%s, Cipher=%s", fd, version_str, cipher_str);

  // *** NEW: Conditional kTLS activation ***
  if (tls_version == TLS1_2_VERSION) {
    log_debug("[SSL] fd=%d: TLS 1.2 detected, attempting kTLS offload", fd);
    
    int ktls_ret = ktls_try_offload(s, fd, 0);  // 0 = server mode
    if (ktls_ret == 0) {
      log_info("[SSL] ✓ kTLS offload enabled on fd=%d (kernel crypto)", fd);
    } else {
      log_info("[SSL] fd=%d: kTLS fallback to userspace OpenSSL", fd);
    }
    
  } else if (tls_version == TLS1_3_VERSION) {
    log_info("[SSL] fd=%d: TLS 1.3 negotiated, using userspace OpenSSL", fd);
  }

  return 0;
}
```

### 4.5 Enhanced kTLS Detection (Modify sockproxy_ktls.c)

```c
// sockproxy_ktls.c:612 - Enhance ktls_offload_enable() with better error messages

int ktls_offload_enable(SSL *ssl, int fd, int is_client) {
  if (!ssl || fd < 0) {
    log_error("[kTLS] Invalid parameters");
    return -1;
  }

  // Check if TLS handshake is complete
  if (!SSL_is_init_finished(ssl)) {
    log_error("[kTLS] Handshake not complete");
    return -1;
  }

  // Get TLS version
  int tls_version = ktls_get_tls_version(ssl);
  if (tls_version < 0) {
    log_error("[kTLS] Failed to get TLS version");
    return -1;
  }

  // *** NEW: Explicit TLS 1.3 rejection with clear message ***
  if (tls_version == TLS_1_3_VERSION) {
    log_info("[kTLS] fd=%d: TLS 1.3 detected - kTLS NOT SUPPORTED", fd);
    log_info("[kTLS] fd=%d: Reason: Linux kernel only supports TLS 1.2 offload", fd);
    log_info("[kTLS] fd=%d: Falling back to userspace OpenSSL (still secure)", fd);
    __atomic_fetch_add(&g_ktls_cfg.fallbacks, 1, __ATOMIC_RELAXED);
    return -1;  // Not an error, just not supported
  }

  // Get cipher suite
  ktls_cipher_suite_t cipher = ktls_get_cipher_suite(ssl);
  if (cipher == KTLS_CIPHER_UNSUPPORTED) {
    const char *cipher_name = SSL_get_cipher_name(ssl);
    log_info("[kTLS] fd=%d: Cipher %s not supported for kTLS", fd, cipher_name);
    log_info("[kTLS] fd=%d: Supported: AES-128-GCM, AES-256-GCM", fd);
    __atomic_fetch_add(&g_ktls_cfg.fallbacks, 1, __ATOMIC_RELAXED);
    return -1;
  }

  // Only TLS 1.2 reaches here
  if (tls_version != TLS_1_2_VERSION) {
    log_error("[kTLS] fd=%d: Unexpected TLS version 0x%x", fd, tls_version);
    return -1;
  }

  if (cipher != KTLS_CIPHER_AES_GCM_128) {
    log_error("[kTLS] fd=%d: Cipher %d not implemented", fd, cipher);
    return -1;
  }
  
  log_info("[kTLS] fd=%d: TLS 1.2 + AES-GCM-128 detected, attempting kTLS offload", fd);

  // Rest of the function unchanged (extract keys, init socket)
  // ...
}
```

---

## 5. Testing Strategy

### 5.1 TLS Version Negotiation Tests

```bash
#!/bin/bash
# test_tls_versions.sh - Test TLS 1.2 and 1.3 negotiation

echo "=== Test 1: Force TLS 1.3 ==="
curl -v --tlsv1.3 --tls-max 1.3 https://localhost:8080/health
# Expected: TLS 1.3, userspace SSL

echo "=== Test 2: Force TLS 1.2 ==="
curl -v --tlsv1.2 --tls-max 1.2 https://localhost:8080/health
# Expected: TLS 1.2, kTLS offload (if kernel supports)

echo "=== Test 3: Auto-negotiate (prefer 1.3) ==="
curl -v https://localhost:8080/health
# Expected: TLS 1.3 (modern curl defaults to 1.3)

echo "=== Test 4: OpenSSL s_client TLS 1.3 ==="
echo "GET /health HTTP/1.1" | openssl s_client -connect localhost:8080 -tls1_3
# Expected: TLS 1.3 handshake

echo "=== Test 5: OpenSSL s_client TLS 1.2 ==="
echo "GET /health HTTP/1.1" | openssl s_client -connect localhost:8080 -tls1_2
# Expected: TLS 1.2 handshake
```

### 5.2 Cipher Suite Validation

```bash
#!/bin/bash
# test_ciphers.sh - Test TLS 1.3 cipher suites

echo "=== Test 1: TLS 1.3 AES-256-GCM ==="
openssl s_client -connect localhost:8080 -tls1_3 -ciphersuites TLS_AES_256_GCM_SHA384 </dev/null
# Expected: Success

echo "=== Test 2: TLS 1.3 ChaCha20-Poly1305 ==="
openssl s_client -connect localhost:8080 -tls1_3 -ciphersuites TLS_CHACHA20_POLY1305_SHA256 </dev/null
# Expected: Success

echo "=== Test 3: TLS 1.2 ECDHE-RSA-AES128-GCM ==="
openssl s_client -connect localhost:8080 -tls1_2 -cipher ECDHE-RSA-AES128-GCM-SHA256 </dev/null
# Expected: Success, kTLS offload

echo "=== Test 4: Reject weak cipher (CBC mode) ==="
openssl s_client -connect localhost:8080 -tls1_2 -cipher AES128-SHA </dev/null
# Expected: Handshake failure (cipher not in allowed list)
```

### 5.3 Performance Benchmarks

```bash
#!/bin/bash
# bench_tls_versions.sh - Compare TLS 1.2 vs 1.3 performance

echo "=== Benchmark 1: TLS 1.2 (with kTLS) ==="
wrk -t 4 -c 100 -d 30s --latency \
  -H "Connection: close" \
  https://localhost:8080/v1/chat/completions

echo "=== Benchmark 2: TLS 1.3 (userspace SSL) ==="
# Force TLS 1.3 by setting environment variable
export CURL_SSL_VERSION_TLS1_3=1
wrk -t 4 -c 100 -d 30s --latency \
  -H "Connection: close" \
  https://localhost:8080/v1/chat/completions

# Compare:
# - TLS 1.2 + kTLS: Higher throughput (kernel crypto)
# - TLS 1.3: Lower latency (1-RTT handshake)
```

---

## 6. Configuration Options

### 6.1 Command-Line Flags

```c
// options/opts.h - Add TLS configuration flags

struct loxilb_opts {
  // ... existing fields ...
  
  uint8_t tls_min_version;     // 0=TLS1.2, 1=TLS1.3 (default: 0)
  uint8_t tls_max_version;     // 0=TLS1.2, 1=TLS1.3 (default: 1)
  uint8_t tls_prefer_server;   // 1=server cipher preference (default: 1)
  uint8_t tls_enable_0rtt;     // 1=enable TLS 1.3 early data (default: 0)
};

// Command-line parsing:
// --tls-min-version=1.2|1.3
// --tls-max-version=1.2|1.3
// --tls-prefer-server-ciphers
// --tls-enable-early-data
```

### 6.2 Configuration File (YAML)

```yaml
# /opt/loxilb/conf/tls-config.yaml

tls:
  # TLS version range
  min_version: "1.2"         # Minimum: 1.2 (for kTLS compatibility)
  max_version: "1.3"         # Maximum: 1.3 (security best practice)
  
  # Cipher preferences
  prefer_server_ciphers: true  # Server chooses cipher (security)
  
  # TLS 1.3 specific
  enable_early_data: false     # 0-RTT (DANGEROUS for non-idempotent requests)
  max_early_data_size: 0       # Bytes (0 = disabled)
  
  # TLS 1.3 cipher suites (in preference order)
  tls13_ciphers:
    - TLS_AES_256_GCM_SHA384           # Strongest
    - TLS_CHACHA20_POLY1305_SHA256     # Mobile-optimized
    - TLS_AES_128_GCM_SHA256           # Fastest
  
  # TLS 1.2 cipher suites (for kTLS compatibility)
  tls12_ciphers:
    - ECDHE-RSA-AES256-GCM-SHA384
    - ECDHE-ECDSA-AES256-GCM-SHA384
    - ECDHE-RSA-AES128-GCM-SHA256      # kTLS-compatible
    - ECDHE-ECDSA-AES128-GCM-SHA256
    - ECDHE-RSA-CHACHA20-POLY1305
    - ECDHE-ECDSA-CHACHA20-POLY1305
  
  # kTLS settings
  ktls:
    enabled: true              # Global kTLS toggle
    fallback_allowed: true     # Allow userspace SSL if kTLS fails
```

---

## 7. Monitoring & Metrics

### 7.1 Prometheus Metrics

```c
// pkg/prometheus/prometheus.go - Add TLS metrics

// TLS version distribution
tls_connections_total{version="1.2"} 1234
tls_connections_total{version="1.3"} 5678

// kTLS success rate
ktls_offload_attempts_total 6912
ktls_offload_success_total 1234  // TLS 1.2 only
ktls_offload_failures_total 100
ktls_offload_fallbacks_total 5578  // TLS 1.3 + unsupported ciphers

// Cipher suite distribution
tls_cipher_suite_total{cipher="TLS_AES_256_GCM_SHA384",version="1.3"} 3000
tls_cipher_suite_total{cipher="ECDHE-RSA-AES128-GCM-SHA256",version="1.2"} 1234

// Handshake latency (histogram)
tls_handshake_duration_seconds{version="1.2",bucket="0.1"} 100
tls_handshake_duration_seconds{version="1.3",bucket="0.05"} 200  // Faster!
```

### 7.2 Logging Enhancements

```c
// sockproxy.c - Add TLS negotiation logging

log_info("[TLS] fd=%d: Handshake summary:", fd);
log_info("[TLS]   Protocol: %s", SSL_get_version(ssl));
log_info("[TLS]   Cipher: %s", SSL_get_cipher_name(ssl));
log_info("[TLS]   Session resumed: %s", SSL_session_reused(ssl) ? "YES" : "NO");
log_info("[TLS]   kTLS offload: %s", ktls_is_active(fd) ? "ENABLED" : "DISABLED");
log_info("[TLS]   Peer cert: %s", SSL_get_peer_certificate(ssl) ? "VERIFIED" : "NONE");
```

---

## 8. Rollout Plan

### Week 1: Days 1-3
- [ ] Modify `proxy_server_ssl_ctx_init()` to support TLS 1.2 + 1.3
- [ ] Modify `proxy_client_ssl_ctx_init()` (same)
- [ ] Update `proxy_ssl_connect()` and `proxy_ssl_accept()` with version detection
- [ ] Unit test: TLS 1.2 handshake still works

### Week 1: Days 4-5
- [ ] Enhance `ktls_offload_enable()` with TLS 1.3 rejection logic
- [ ] Add TLS version logging
- [ ] Test: TLS 1.3 handshake succeeds, kTLS gracefully disabled
- [ ] Verify: No performance regression for TLS 1.2 + kTLS

### Week 2: Days 1-2
- [ ] Add Prometheus metrics for TLS versions
- [ ] Add configuration file support (YAML)
- [ ] Test: Configuration changes reload correctly

### Week 2: Days 3-5
- [ ] Integration testing with curl, OpenSSL s_client
- [ ] Performance benchmarking (TLS 1.2 vs 1.3)
- [ ] Security audit (cipher suite review)
- [ ] Documentation update

---

## 9. Acceptance Criteria

### Functional Requirements
- [ ] TLS 1.3 handshakes succeed (verified with OpenSSL s_client)
- [ ] TLS 1.2 handshakes succeed (backward compatibility)
- [ ] kTLS offload works for TLS 1.2 + AES-GCM-128
- [ ] kTLS gracefully disabled for TLS 1.3 (no errors)
- [ ] Strong cipher suites only (no CBC, no RSA key exchange)

### Performance Requirements
- [ ] TLS 1.3 handshake <50ms (vs TLS 1.2 ~100ms)
- [ ] TLS 1.2 + kTLS throughput unchanged (regression test)
- [ ] Session resumption works (both TLS 1.2 and 1.3)

### Security Requirements
- [ ] No weak ciphers accepted (CBC, RC4, MD5, SHA1)
- [ ] Forward secrecy mandatory (all ciphers use ECDHE)
- [ ] Certificate validation works (both server and client mode)
- [ ] Passes Mozilla SSL Configuration Generator "Modern" profile

---

## 10. Risk Mitigation

| Risk | Probability | Impact | Mitigation |
|------|-------------|--------|------------|
| kTLS breaks TLS 1.3 | Low | High | Conditional activation (TLS 1.2 only) |
| Performance regression | Low | Medium | Benchmark TLS 1.2 + kTLS unchanged |
| Client compatibility | Medium | Low | Support both 1.2 and 1.3 |
| OpenSSL bugs | Low | High | Use stable OpenSSL 3.4.1 LTS |

---

## 11. Success Metrics

- **Security**: 100% of connections use forward-secret ciphers
- **Performance**: TLS 1.3 handshake 50% faster than TLS 1.2
- **Compatibility**: Works with curl, browsers, Python requests
- **Stability**: Zero SSL errors in 24-hour soak test
- **Monitoring**: Prometheus metrics show TLS version distribution
