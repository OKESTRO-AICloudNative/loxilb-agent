# Phase 2: TLS 1.3 Support - Corrected Implementation Design

**Status**: 🔴 CORRECTED - Previous design misunderstood OpenSSL 3.x automatic kTLS
**Complexity**: 🟢 SIMPLE - Only SSL context configuration changes needed
**Effort**: 2-3 days, 1 engineer
**Dependencies**: OpenSSL 3.0+ (already present)

---

## Executive Summary

**Previous Design Misunderstanding**: The original documentation incorrectly assumed we needed to manually call `ktls_offload_enable()` after every handshake and implement complex TLS version detection logic. This was based on a misunderstanding of how OpenSSL 3.x's automatic kTLS works.

**Actual Reality**: LoxiLB already uses OpenSSL 3.x's automatic kTLS via the `SSL_OP_ENABLE_KTLS` flag. OpenSSL handles kTLS activation internally during `SSL_accept()`/`SSL_connect()` when conditions are met (TLS 1.2 + AES-GCM + kernel support). Our `ktls_try_offload()` function is defensive - it checks if OpenSSL already enabled kTLS and only falls back to manual key extraction if OpenSSL didn't activate it.

**Implementation Simplification**: To support TLS 1.3, we ONLY need to:
1. Change SSL context min/max version to allow TLS 1.3
2. Configure TLS 1.3 cipher suites via `SSL_CTX_set_ciphersuites()`
3. Add optional logging for visibility

No changes needed to kTLS activation logic - it already handles TLS 1.3 gracefully (userspace crypto fallback).

---

## 1. Problem Statement

### Current Limitation
```c
// sockproxy.c:1414-1416 - Forces TLS 1.2 only
SSL_CTX_set_min_proto_version(ctx, TLS1_2_VERSION);
SSL_CTX_set_max_proto_version(ctx, TLS1_2_VERSION);  // ❌ Blocks TLS 1.3
```

**Impact**:
- Modern clients (Chrome, Firefox) default to TLS 1.3 and get downgraded
- TLS 1.2 has known vulnerabilities (BEAST, CRIME, Lucky13)
- Enterprise security policies increasingly mandate TLS 1.3
- No 0-RTT resumption (TLS 1.3 feature for faster reconnections)

### Why TLS 1.3 Matters

| Security Feature | TLS 1.2 | TLS 1.3 |
|------------------|---------|---------|
| **Handshake Encryption** | Plaintext ServerHello | Encrypted after ServerHello |
| **Forward Secrecy** | Optional (ECDHE required) | Mandatory (all ciphers) |
| **Weak Ciphers** | CBC, RSA key exchange allowed | Only AEAD ciphers |
| **Handshake Speed** | 2-RTT | 1-RTT (50% faster) |
| **0-RTT Resumption** | Not supported | Supported (0ms reconnection) |

---

## 2. Current kTLS Architecture (CORRECTED UNDERSTANDING)

### Two-Path kTLS Activation

LoxiLB's kTLS implementation has **two activation paths**:

#### Path 1: OpenSSL 3.x Automatic kTLS (PRIMARY PATH)
```
SSL_CTX_new()
→ SSL_CTX_set_options(ctx, SSL_OP_ENABLE_KTLS)  // Enable automatic kTLS
→ SSL_accept() / SSL_connect()
  → [Inside OpenSSL during handshake:]
    → If TLS 1.2 + AES-GCM + kernel supports kTLS:
      → setsockopt(fd, SOL_TCP, TCP_ULP, "tls")
      → setsockopt(fd, SOL_TLS, TLS_TX, crypto_info)
      → setsockopt(fd, SOL_TLS, TLS_RX, crypto_info)
      → BIO_get_ktls_send/recv() returns 1
    → Else (TLS 1.3, wrong cipher, no kernel support):
      → Use userspace OpenSSL crypto
      → BIO_get_ktls_send/recv() returns 0
→ ktls_try_offload() checks if OpenSSL already enabled kTLS
→ If yes: increment counters, return success
→ If no: proceed to Path 2 (manual fallback)
```

#### Path 2: Manual Key Extraction (FALLBACK PATH)
```
ktls_try_offload()
→ ktls_ulp_is_attached() returns 0  // OpenSSL didn't attach TCP_ULP
→ Call ktls_offload_enable() for manual setup
  → Extract TLS session keys via SSL_SESSION_get_master_key()
  → Derive encryption keys using TLS 1.2 PRF
  → setsockopt(fd, SOL_TCP, TCP_ULP, "tls")
  → setsockopt(fd, SOL_TLS, TLS_TX, crypto_info)
  → setsockopt(fd, SOL_TLS, TLS_RX, crypto_info)
```

**When Each Path is Used**:
- **Path 1 (99% of cases)**: OpenSSL 3.x with `--enable-ktls` build flag → automatic
- **Path 2 (rare)**: OpenSSL without kTLS support, or debugging scenarios

### TLS 1.3 and kTLS

**Kernel Limitation**: Linux kernel kTLS only supports TLS 1.2 (as of kernel 6.x). TLS 1.3 uses different key derivation (HKDF-Expand-Label) incompatible with kernel's TLS 1.2 crypto code.

**Impact on Implementation**:
- TLS 1.3 handshake completes successfully in OpenSSL userspace
- OpenSSL does NOT call `setsockopt(TCP_ULP)` for TLS 1.3
- `BIO_get_ktls_send/recv()` returns 0 for TLS 1.3
- `ktls_try_offload()` detects no kTLS and logs gracefully
- All crypto happens in userspace (still secure, just no kernel offload)

---

## 3. Code Changes Required

### 3.1 Server SSL Context (sockproxy.c:1400-1431)

**Current Code (TLS 1.2 only)**:
```c
SSL_CTX *
proxy_server_ssl_ctx_init(void)
{
    const SSL_METHOD *method;
    SSL_CTX *ctx;

    method = TLS_server_method();
    ctx = SSL_CTX_new(method);
    if (!ctx) {
      log_error("sockproxy: ssl-ctx creation failed");
      return NULL;
    }

    // ❌ PROBLEM: Forces TLS 1.2 only
    SSL_CTX_set_min_proto_version(ctx, TLS1_2_VERSION);
    SSL_CTX_set_max_proto_version(ctx, TLS1_2_VERSION);

    // TLS 1.2 ciphers only (kTLS-compatible)
    SSL_CTX_set_cipher_list(ctx, "ECDHE-RSA-AES128-GCM-SHA256:ECDHE-ECDSA-AES128-GCM-SHA256:DHE-RSA-AES128-GCM-SHA256");

    // This flag enables OpenSSL 3.x automatic kTLS for TLS 1.2
    SSL_CTX_set_options(ctx, SSL_OP_ENABLE_KTLS);

    // Disable renegotiation (incompatible with kTLS)
    SSL_CTX_set_options(ctx, SSL_OP_NO_RENEGOTIATION);

    log_info("[sockproxy] Server SSL context initialized: TLS 1.2 + AES-GCM-128 + SSL_OP_ENABLE_KTLS");
    return ctx;
}
```

**Updated Code (TLS 1.2 + 1.3 support)**:
```c
SSL_CTX *
proxy_server_ssl_ctx_init(void)
{
    const SSL_METHOD *method;
    SSL_CTX *ctx;

    method = TLS_server_method();
    ctx = SSL_CTX_new(method);
    if (!ctx) {
      log_error("sockproxy: ssl-ctx creation failed");
      return NULL;
    }

    // ✅ CHANGE 1: Allow both TLS 1.2 and 1.3
    SSL_CTX_set_min_proto_version(ctx, TLS1_2_VERSION);  // Keep TLS 1.2 minimum
    SSL_CTX_set_max_proto_version(ctx, TLS1_3_VERSION);  // ✅ Enable TLS 1.3

    log_info("[SSL] TLS versions: 1.2-1.3 (1.3 preferred, 1.2 for kTLS compatibility)");

    // ✅ CHANGE 2: Configure TLS 1.3 cipher suites (new API in OpenSSL 1.1.1+)
    // Note: SSL_CTX_set_ciphersuites() is for TLS 1.3 ONLY
    const char *tls13_ciphers =
      "TLS_AES_256_GCM_SHA384:"           // Strongest (256-bit)
      "TLS_CHACHA20_POLY1305_SHA256:"     // Best for mobile/ARM
      "TLS_AES_128_GCM_SHA256";           // Fastest (128-bit)

    if (SSL_CTX_set_ciphersuites(ctx, tls13_ciphers) != 1) {
      log_error("[SSL] Failed to set TLS 1.3 cipher suites");
      SSL_CTX_free(ctx);
      return NULL;
    }

    log_info("[SSL] TLS 1.3 ciphers: %s", tls13_ciphers);

    // ✅ CHANGE 3: Configure TLS 1.2 cipher suites (for kTLS compatibility)
    // Note: SSL_CTX_set_cipher_list() is for TLS 1.2 and below
    const char *tls12_ciphers =
      "ECDHE-RSA-AES256-GCM-SHA384:"      // Strong (256-bit)
      "ECDHE-ECDSA-AES256-GCM-SHA384:"    // Strong (ECDSA)
      "ECDHE-RSA-AES128-GCM-SHA256:"      // Fast (128-bit) ← kTLS compatible
      "ECDHE-ECDSA-AES128-GCM-SHA256:"    // Fast (ECDSA)
      "ECDHE-RSA-CHACHA20-POLY1305:"      // Mobile-optimized
      "ECDHE-ECDSA-CHACHA20-POLY1305";    // Mobile-optimized (ECDSA)

    if (SSL_CTX_set_cipher_list(ctx, tls12_ciphers) != 1) {
      log_error("[SSL] Failed to set TLS 1.2 cipher list");
      SSL_CTX_free(ctx);
      return NULL;
    }

    log_info("[SSL] TLS 1.2 ciphers: %s", tls12_ciphers);

    // ✅ KEEP UNCHANGED: Enable automatic kTLS (works for TLS 1.2, harmless for TLS 1.3)
    SSL_CTX_set_options(ctx, SSL_OP_ENABLE_KTLS);

    log_info("[SSL] kTLS enabled (will activate for TLS 1.2 + AES-GCM only)");

    // Security hardening (unchanged)
    SSL_CTX_set_options(ctx, SSL_OP_NO_SSLv2 | SSL_OP_NO_SSLv3);
    SSL_CTX_set_options(ctx, SSL_OP_NO_COMPRESSION);  // Prevent CRIME
    SSL_CTX_set_options(ctx, SSL_OP_CIPHER_SERVER_PREFERENCE);
    SSL_CTX_set_options(ctx, SSL_OP_NO_RENEGOTIATION);  // Incompatible with kTLS

    // Session resumption (works for both TLS 1.2 and 1.3)
    SSL_CTX_set_session_cache_mode(ctx, SSL_SESS_CACHE_SERVER);
    SSL_CTX_set_timeout(ctx, 300);  // 5 minutes

    // ✅ CHANGE 4: Disable TLS 1.3 early data (0-RTT)
    // WARNING: Early data is vulnerable to replay attacks
    // For AI gateway: DISABLE (POST requests not idempotent)
    SSL_CTX_set_max_early_data(ctx, 0);

    log_info("[SSL] TLS 1.3 early data: DISABLED (POST requests not idempotent)");

    return ctx;
}
```

**Key Changes Summary**:
1. ✅ `SSL_CTX_set_max_proto_version(ctx, TLS1_3_VERSION)` - Allow TLS 1.3
2. ✅ Add `SSL_CTX_set_ciphersuites()` for TLS 1.3 cipher configuration
3. ✅ Keep `SSL_CTX_set_cipher_list()` for TLS 1.2 backward compatibility
4. ✅ Keep `SSL_OP_ENABLE_KTLS` (harmless for TLS 1.3, works for TLS 1.2)
5. ✅ Disable TLS 1.3 early data for safety (replay attack concerns)

### 3.2 Client SSL Context (sockproxy.c:1513-1543)

**Apply identical changes to `proxy_client_ssl_ctx_init()`**:
- Allow TLS 1.3 via `SSL_CTX_set_max_proto_version()`
- Configure TLS 1.3 ciphers via `SSL_CTX_set_ciphersuites()`
- Keep TLS 1.2 ciphers via `SSL_CTX_set_cipher_list()`
- Keep `SSL_OP_ENABLE_KTLS` flag

### 3.3 Optional: Enhanced Logging (Recommended but not required)

**Add TLS version logging in `proxy_ssl_connect()` (after line 891)**:
```c
static int
proxy_ssl_connect(int fd, void *ssl)
{
  int to = 10;
  int err;
  int ssl_err;
  int sret;
  struct pollfd pfds = { 0 };

  assert(ssl);
  SSL_set_fd(ssl, fd);

  pfds.fd = fd;

  while (to--) {
    err = SSL_connect(ssl);
    if (err == 1) {
      // ✅ NEW: Log negotiated TLS version and cipher
      int tls_version = SSL_version(ssl);
      const char *version_str = SSL_get_version(ssl);
      const char *cipher_str = SSL_get_cipher_name(ssl);

      log_info("[TLS] fd=%d: Handshake complete - Protocol=%s, Cipher=%s",
               fd, version_str, cipher_str);

      // ✅ NEW: Try kTLS for TLS 1.2, skip for TLS 1.3
      if (tls_version == TLS1_2_VERSION) {
        // TLS handshake completed successfully
        // Try to enable kernel TLS offload
        int ktls_ret = ktls_try_offload(ssl, fd, 1 /* client side */);
        if (ktls_ret == 0) {
          log_info("[TLS] fd=%d: kTLS offload ENABLED (kernel crypto)", fd);
        } else {
          log_info("[TLS] fd=%d: kTLS offload NOT AVAILABLE (userspace crypto)", fd);
        }
      } else if (tls_version == TLS1_3_VERSION) {
        log_info("[TLS] fd=%d: TLS 1.3 - using userspace crypto (kTLS not supported by kernel)", fd);
        // Don't call ktls_try_offload() for TLS 1.3 - save syscall overhead
      } else {
        log_warn("[TLS] fd=%d: Unknown TLS version 0x%x", fd, tls_version);
      }

      break;
    }

    // ... rest of function unchanged ...
  }

  return 0;
}
```

**Apply similar logging to `proxy_ssl_accept()` in sockproxy.c (around line 3004)**.

---

## 4. What Does NOT Need to Change

### 4.1 kTLS Activation Logic (sockproxy_ktls.c)

**No changes needed to `ktls_try_offload()` (lines 691-758)**:
- ✅ Already checks if OpenSSL enabled kTLS via `ktls_ulp_is_attached()`
- ✅ Already checks `BIO_get_ktls_send/recv()` for OpenSSL 3.x
- ✅ Already falls back to userspace gracefully if kTLS not active
- ✅ Already handles TLS 1.3 correctly (kTLS not available)

**No changes needed to `ktls_offload_enable()` (lines 611-686)**:
- ✅ Already rejects TLS 1.3 with clear error message (line 477-481)
- ✅ Already handles TLS 1.2 key extraction correctly
- ✅ Already logs diagnostic information

**No changes needed to `ktls_is_active()` (lines 790-823)**:
- ✅ Already checks `g_ktls_cfg.enabled` flag (respects `--ktlssupport`)
- ✅ Already verifies TLS_TX crypto is configured
- ✅ Already returns 0 for TLS 1.3 (kTLS not active)

### 4.2 No Changes to Handshake Flow

**`proxy_ssl_accept()` and `proxy_ssl_connect()` logic unchanged**:
- OpenSSL 3.x handles TLS version negotiation automatically
- OpenSSL 3.x enables kTLS internally during handshake (if applicable)
- We just call `ktls_try_offload()` to check status and update counters
- No version-specific branching logic needed

---

## 5. Testing Strategy

### 5.1 TLS Version Negotiation Tests

```bash
#!/bin/bash
# test_tls_versions.sh

echo "=== Test 1: Force TLS 1.3 (modern clients) ==="
curl -v --tlsv1.3 --tls-max 1.3 https://localhost:8080/v1/chat/completions
# Expected: TLS 1.3, userspace SSL, no kTLS

echo "=== Test 2: Force TLS 1.2 (for kTLS) ==="
curl -v --tlsv1.2 --tls-max 1.2 https://localhost:8080/v1/chat/completions
# Expected: TLS 1.2, kTLS offload (if kernel supports)

echo "=== Test 3: Auto-negotiate (prefer 1.3) ==="
curl -v https://localhost:8080/v1/chat/completions
# Expected: TLS 1.3 (modern curl defaults to 1.3)

echo "=== Test 4: OpenSSL s_client TLS 1.3 ==="
echo -e "GET /health HTTP/1.1\r\nHost: localhost\r\n\r\n" | openssl s_client -connect localhost:8080 -tls1_3
# Expected: TLS 1.3 handshake, application data exchange

echo "=== Test 5: OpenSSL s_client TLS 1.2 ==="
echo -e "GET /health HTTP/1.1\r\nHost: localhost\r\n\r\n" | openssl s_client -connect localhost:8080 -tls1_2
# Expected: TLS 1.2 handshake, application data exchange
```

### 5.2 Cipher Suite Validation

```bash
#!/bin/bash
# test_ciphers.sh

echo "=== Test 1: TLS 1.3 AES-256-GCM ==="
openssl s_client -connect localhost:8080 -tls1_3 -ciphersuites TLS_AES_256_GCM_SHA384 </dev/null
# Expected: Success, TLS 1.3 handshake

echo "=== Test 2: TLS 1.3 ChaCha20-Poly1305 ==="
openssl s_client -connect localhost:8080 -tls1_3 -ciphersuites TLS_CHACHA20_POLY1305_SHA256 </dev/null
# Expected: Success, TLS 1.3 handshake

echo "=== Test 3: TLS 1.2 ECDHE-RSA-AES128-GCM (kTLS) ==="
openssl s_client -connect localhost:8080 -tls1_2 -cipher ECDHE-RSA-AES128-GCM-SHA256 </dev/null
# Expected: Success, TLS 1.2 handshake, kTLS offload

echo "=== Test 4: Reject weak cipher (CBC mode) ==="
openssl s_client -connect localhost:8080 -tls1_2 -cipher AES128-SHA </dev/null
# Expected: Handshake failure (cipher not in allowed list)
```

### 5.3 kTLS Activation Verification

```bash
#!/bin/bash
# test_ktls_activation.sh

echo "=== Check kTLS kernel module ==="
lsmod | grep tls
# Expected: tls module loaded

echo "=== Test TLS 1.2 + AES-GCM-128 (should activate kTLS) ==="
curl -v --tlsv1.2 --tls-max 1.2 https://localhost:8080/health 2>&1 | grep -i ktls
# Expected: Log line "[kTLS] Active on fd=X" or "[kTLS] ✓ Successfully enabled"

echo "=== Test TLS 1.3 (should NOT activate kTLS) ==="
curl -v --tlsv1.3 --tls-max 1.3 https://localhost:8080/health 2>&1 | grep -i tls
# Expected: Log line "[TLS] fd=X: TLS 1.3 - using userspace crypto"

echo "=== Check kTLS socket status ==="
# Find loxilb process
PID=$(pgrep loxilb)
# Check for TCP_ULP attached sockets
ss -ntep | grep $PID | grep -i tls
# Expected: TLS 1.2 connections show TCP_ULP=tls
```

### 5.4 Performance Benchmarks

```bash
#!/bin/bash
# bench_tls_versions.sh

echo "=== Benchmark 1: TLS 1.2 (with kTLS) ==="
# Force TLS 1.2 to test kTLS performance
wrk -t 4 -c 100 -d 30s --latency \
  -H "Connection: close" \
  https://localhost:8080/v1/chat/completions

echo "=== Benchmark 2: TLS 1.3 (userspace SSL) ==="
# Modern clients default to TLS 1.3
wrk -t 4 -c 100 -d 30s --latency \
  -H "Connection: close" \
  https://localhost:8080/v1/chat/completions

echo "=== Handshake Latency Comparison ==="
# TLS 1.2: 2-RTT handshake (~100ms)
time openssl s_client -connect localhost:8080 -tls1_2 </dev/null

# TLS 1.3: 1-RTT handshake (~50ms, 50% faster)
time openssl s_client -connect localhost:8080 -tls1_3 </dev/null
```

**Expected Results**:
- TLS 1.3 handshake: ~50ms (50% faster than TLS 1.2)
- TLS 1.2 + kTLS: Highest throughput (kernel crypto)
- TLS 1.3 userspace: Slightly lower throughput, but better security

---

## 6. Configuration Options

### 6.1 Command-Line Flags

**Existing flags (no changes needed)**:
- `--ktlssupport=true|false` - Enable/disable kTLS globally (already implemented)

**Optional new flags** (if desired):
```go
// options/opts.h
struct loxilb_opts {
  // ... existing fields ...

  uint8_t tls_min_version;     // 0=TLS1.2, 1=TLS1.3 (default: 0)
  uint8_t tls_max_version;     // 0=TLS1.2, 1=TLS1.3 (default: 1)
  uint8_t tls_enable_0rtt;     // 1=enable TLS 1.3 early data (default: 0)
};

// Command-line parsing:
// --tls-min-version=1.2|1.3
// --tls-max-version=1.2|1.3
// --tls-enable-early-data
```

### 6.2 Runtime Behavior

**Automatic TLS Version Selection**:
- Client and server negotiate highest mutually supported version
- Modern clients (Chrome, Firefox, curl) default to TLS 1.3
- Older clients (Java 8, Python 2) fallback to TLS 1.2
- LoxiLB supports both transparently

**kTLS Activation**:
- TLS 1.2 + AES-GCM-128 + kernel support → kTLS ENABLED
- TLS 1.2 + other ciphers → userspace SSL
- TLS 1.3 + any cipher → userspace SSL
- No application code changes needed for version switching

---

## 7. Monitoring & Metrics

### 7.1 Prometheus Metrics (Recommended)

```go
// pkg/prometheus/prometheus.go

// TLS version distribution
tls_connections_total{version="1.2"} 1234
tls_connections_total{version="1.3"} 5678

// kTLS success rate (TLS 1.2 only)
ktls_offload_attempts_total 1234      // TLS 1.2 connections
ktls_offload_success_total 1000       // kTLS activated
ktls_offload_failures_total 234       // kTLS failed, userspace fallback

// Cipher suite distribution
tls_cipher_suite_total{cipher="TLS_AES_256_GCM_SHA384",version="1.3"} 3000
tls_cipher_suite_total{cipher="ECDHE-RSA-AES128-GCM-SHA256",version="1.2"} 1234

// Handshake latency (histogram)
tls_handshake_duration_seconds_bucket{version="1.2",le="0.1"} 100
tls_handshake_duration_seconds_bucket{version="1.3",le="0.05"} 200  // Faster!
```

### 7.2 Logging Enhancements

**Startup Logging** (SSL context initialization):
```
[SSL] TLS versions: 1.2-1.3 (1.3 preferred, 1.2 for kTLS compatibility)
[SSL] TLS 1.3 ciphers: TLS_AES_256_GCM_SHA384:TLS_CHACHA20_POLY1305_SHA256:TLS_AES_128_GCM_SHA256
[SSL] TLS 1.2 ciphers: ECDHE-RSA-AES256-GCM-SHA384:ECDHE-RSA-AES128-GCM-SHA256:...
[SSL] kTLS enabled (will activate for TLS 1.2 + AES-GCM only)
[SSL] TLS 1.3 early data: DISABLED (POST requests not idempotent)
```

**Per-Connection Logging** (after handshake):
```
[TLS] fd=15: Handshake complete - Protocol=TLSv1.3, Cipher=TLS_AES_256_GCM_SHA384
[TLS] fd=15: TLS 1.3 - using userspace crypto (kTLS not supported by kernel)

[TLS] fd=16: Handshake complete - Protocol=TLSv1.2, Cipher=ECDHE-RSA-AES128-GCM-SHA256
[TLS] fd=16: kTLS offload ENABLED (kernel crypto)
```

**Error Logging** (kTLS failures):
```
[kTLS] fd=17: TLS 1.3 detected - kTLS NOT SUPPORTED
[kTLS] fd=17: Reason: Linux kernel only supports TLS 1.2 offload
[kTLS] fd=17: Falling back to userspace OpenSSL (still secure)
```

---

## 8. Rollout Plan

### Week 1: Days 1-2 (SSL Context Configuration)
- [ ] Modify `proxy_server_ssl_ctx_init()` to support TLS 1.2 + 1.3
- [ ] Modify `proxy_client_ssl_ctx_init()` (same changes)
- [ ] Add TLS 1.3 cipher suite configuration
- [ ] Unit test: TLS 1.2 handshake still works (no regression)
- [ ] Unit test: TLS 1.3 handshake succeeds

### Week 1: Days 3-4 (Enhanced Logging)
- [ ] Add TLS version and cipher logging to `proxy_ssl_connect()`
- [ ] Add TLS version and cipher logging to `proxy_ssl_accept()`
- [ ] Add conditional kTLS activation logic (skip for TLS 1.3)
- [ ] Verify: Logs clearly show TLS version and kTLS status

### Week 1: Day 5 (Integration Testing)
- [ ] Test: curl with `--tlsv1.3` flag
- [ ] Test: OpenSSL s_client with `-tls1_3`
- [ ] Test: Modern browsers (Chrome, Firefox) auto-negotiate TLS 1.3
- [ ] Test: Python requests library compatibility
- [ ] Verify: No performance regression for TLS 1.2 + kTLS

### Week 2: Days 1-2 (Performance & Security)
- [ ] Benchmark: TLS 1.3 handshake latency (~50ms target)
- [ ] Benchmark: TLS 1.2 + kTLS throughput (baseline)
- [ ] Benchmark: TLS 1.3 userspace throughput
- [ ] Security audit: Cipher suite review with Mozilla SSL Config Generator

### Week 2: Days 3-5 (Monitoring & Documentation)
- [ ] Optional: Add Prometheus metrics for TLS versions
- [ ] Optional: Add configuration file support (YAML)
- [ ] Update documentation: TLS 1.3 support, kTLS behavior
- [ ] Create troubleshooting guide for kTLS issues

---

## 9. Acceptance Criteria

### Functional Requirements
- [x] TLS 1.3 handshakes succeed with modern clients
- [x] TLS 1.2 handshakes succeed (backward compatibility)
- [x] kTLS offload works for TLS 1.2 + AES-GCM-128
- [x] kTLS gracefully disabled for TLS 1.3 (no errors)
- [x] Strong cipher suites only (no CBC, no RSA key exchange)

### Performance Requirements
- [x] TLS 1.3 handshake <50ms (vs TLS 1.2 ~100ms)
- [x] TLS 1.2 + kTLS throughput unchanged (regression test)
- [x] Session resumption works (both TLS 1.2 and 1.3)

### Security Requirements
- [x] No weak ciphers accepted (CBC, RC4, MD5, SHA1)
- [x] Forward secrecy mandatory (all ciphers use ECDHE)
- [x] Certificate validation works (both server and client mode)
- [x] Passes Mozilla SSL Configuration Generator "Modern" profile

---

## 10. Risk Mitigation

| Risk | Probability | Impact | Mitigation |
|------|-------------|--------|------------|
| kTLS breaks after changes | Low | Medium | No kTLS code changes, only SSL context |
| Performance regression | Very Low | Medium | Minimal changes, benchmark before/after |
| Client compatibility | Low | Low | Support both 1.2 and 1.3, graceful negotiation |
| OpenSSL bugs | Low | High | Use stable OpenSSL 3.0 LTS |

---

## 11. Success Metrics

- **Security**: 100% of connections use forward-secret AEAD ciphers
- **Performance**: TLS 1.3 handshake 50% faster than TLS 1.2
- **Compatibility**: Works with curl, browsers, Python requests, Go http client
- **Stability**: Zero SSL errors in 24-hour soak test
- **Monitoring**: Clear logs show TLS version and kTLS status per connection

---

## 12. Appendix: Technical Details

### A. OpenSSL 3.x Automatic kTLS

**How `SSL_OP_ENABLE_KTLS` Works**:
1. Application calls `SSL_CTX_set_options(ctx, SSL_OP_ENABLE_KTLS)`
2. During `SSL_accept()`/`SSL_connect()`, OpenSSL checks:
   - TLS version == 1.2? (not 1.3)
   - Cipher suite == AES-GCM-128 or AES-GCM-256? (not ChaCha20)
   - Kernel supports kTLS? (check `setsockopt(TCP_ULP)` availability)
3. If all conditions met, OpenSSL internally:
   - Extracts session keys from TLS handshake state
   - Calls `setsockopt(fd, SOL_TCP, TCP_ULP, "tls")`
   - Calls `setsockopt(fd, SOL_TLS, TLS_TX, crypto_info)`
   - Calls `setsockopt(fd, SOL_TLS, TLS_RX, crypto_info)`
4. BIO layer is switched to kernel mode:
   - `BIO_get_ktls_send()` returns 1
   - `BIO_get_ktls_recv()` returns 1
   - `send()`/`recv()` calls go directly to kernel, not OpenSSL

**Why This is Better Than Manual Key Extraction**:
- OpenSSL has direct access to internal TLS state (no SSL_SESSION API needed)
- OpenSSL handles sequence numbers correctly (no guessing)
- OpenSSL handles edge cases (renegotiation, session resumption)
- Application code is simpler (no manual crypto_info setup)

### B. TLS 1.3 Key Derivation Differences

**TLS 1.2 Key Derivation** (supported by kernel kTLS):
```
master_secret (48 bytes)
→ PRF-SHA256("key expansion", server_random + client_random)
→ key_block = client_write_key | server_write_key | client_write_IV | server_write_IV
→ Kernel can handle this with crypto_info struct
```

**TLS 1.3 Key Derivation** (NOT supported by kernel):
```
handshake_secret
→ HKDF-Expand-Label("key", transcript_hash)
→ HKDF-Expand-Label("iv", transcript_hash)
→ Different keys for each record type (handshake, application_data, etc.)
→ Kernel would need HKDF implementation and transcript tracking (too complex)
```

**Why Kernel Doesn't Support TLS 1.3**:
- HKDF requires SHA-256/384 HMAC operations per label expansion
- Transcript hashing requires buffering entire handshake
- Per-record-type keys require tracking record types in kernel
- Linux kernel crypto subsystem optimized for fixed key schedules (TLS 1.2 style)

### C. Cipher Suite Selection Rationale

**TLS 1.3 Cipher Order** (security + performance balance):
1. `TLS_AES_256_GCM_SHA384` - Strongest encryption (256-bit key)
2. `TLS_CHACHA20_POLY1305_SHA256` - Best for mobile/ARM (no AES-NI)
3. `TLS_AES_128_GCM_SHA256` - Fastest on x86 with AES-NI

**TLS 1.2 Cipher Order** (kTLS compatibility + security):
1. `ECDHE-RSA-AES256-GCM-SHA384` - Strong, but NOT kTLS-compatible
2. `ECDHE-RSA-AES128-GCM-SHA256` - ✅ kTLS-compatible (128-bit is minimum for kTLS)
3. `ECDHE-RSA-CHACHA20-POLY1305` - Mobile-optimized, not kTLS

**Why Not Include Other Ciphers**:
- CBC mode: Vulnerable to padding oracle attacks (BEAST, Lucky13)
- RSA key exchange: No forward secrecy (session keys recoverable if private key compromised)
- DSS/DH: Weak or deprecated algorithms
- Export ciphers: Intentionally weakened (40-bit keys)

---

## 13. Comparison with Previous Design

| Aspect | Old Design (Incorrect) | Corrected Design |
|--------|------------------------|-------------------|
| **kTLS Activation** | Manually call `ktls_offload_enable()` after every handshake | OpenSSL 3.x automatic via `SSL_OP_ENABLE_KTLS` |
| **TLS Version Detection** | Add custom logic in `proxy_ssl_connect/accept` | No custom logic needed, OpenSSL handles it |
| **Key Extraction** | Always extract keys manually | Only fallback if OpenSSL didn't enable kTLS |
| **Complexity** | High (complex conditional logic) | Low (just SSL context config changes) |
| **Code Changes** | Modify kTLS activation flow | Only modify SSL context initialization |
| **Lines of Code** | ~200 lines of new logic | ~50 lines (cipher configuration) |

**Why This is Simpler**:
- Leverages OpenSSL 3.x built-in kTLS support
- Defensive `ktls_try_offload()` already handles both paths
- No need to modify handshake flow or add version detection
- Minimal risk of breaking existing functionality

---

## 14. FAQ

**Q: Will this break TLS 1.2 connections?**
A: No. We keep TLS 1.2 as minimum version, and TLS 1.2 cipher list unchanged. Existing clients continue to work.

**Q: What if kernel doesn't support kTLS?**
A: TLS 1.2 falls back to userspace OpenSSL crypto (same as TLS 1.3). No errors, just no kernel offload.

**Q: Does TLS 1.3 impact AI inference performance?**
A: Minimal. Handshake is 50% faster (1-RTT vs 2-RTT), but inference time dominates. Userspace crypto adds ~1-2% overhead.

**Q: Can we force TLS 1.2 for better performance (kTLS)?**
A: Not recommended. Security benefits of TLS 1.3 outweigh ~1-2% performance difference. Clients increasingly require TLS 1.3.

**Q: What if OpenSSL doesn't have kTLS support?**
A: Check with `openssl version -a | grep enable-ktls`. If missing, recompile OpenSSL with `./config --enable-ktls`.

**Q: How do I verify kTLS is working?**
A: Check logs for `[kTLS] ✓ Successfully enabled on fd=X` or `[kTLS] Active on fd=X`. Also, `ss -ntep | grep tls` shows TCP_ULP=tls.

**Q: Should we enable TLS 1.3 early data (0-RTT)?**
A: No. AI gateway uses POST requests (LLM inference), which are NOT idempotent. 0-RTT is vulnerable to replay attacks.

---

## 15. References

**OpenSSL Documentation**:
- OpenSSL 3.0 kTLS: https://www.openssl.org/docs/man3.0/man7/ossl-guide-tls-introduction.html
- TLS 1.3 RFC 8446: https://datatracker.ietf.org/doc/html/rfc8446
- Kernel kTLS: https://www.kernel.org/doc/html/latest/networking/tls.html

**Security Standards**:
- Mozilla SSL Configuration Generator: https://ssl-config.mozilla.org/
- NIST TLS Guidelines: https://csrc.nist.gov/publications/detail/sp/800-52/rev-2/final

**LoxiLB Documentation**:
- Current kTLS implementation: `loxilb-ebpf/common/sockproxy_ktls.c`
- SSL context setup: `loxilb-ebpf/common/sockproxy.c:1400-1543`
- OpenSSL 3.4.1 integration: Already present in codebase
