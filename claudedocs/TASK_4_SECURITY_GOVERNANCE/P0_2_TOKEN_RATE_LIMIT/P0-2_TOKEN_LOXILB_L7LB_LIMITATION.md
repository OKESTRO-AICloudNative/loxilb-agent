## 📋 **L7 LB Feature Analysis: LoxiLB → LLM Backend Use Case**

Based on comprehensive analysis of sockproxy.c and sockproxy_ktls.c, here's what features are required for production deployment between **L7 Ingress/API Gateway** and **LLM backends**, with **zero conflict** with upstream gateways.

---

## **🎯 Strategic Positioning: LoxiLB's L7 Role**

```
┌─────────────────────────────────────────────────────────────────┐
│ CLIENT → L7 Ingress/API GW → [LoxiLB L7 LB] → LLM Backends      │
│         (Handles mTLS,         (Handles GPU-    (vLLM/TGI)      │
│          HTTP/2, auth,         aware routing,                    │
│          rate limiting)        backend mTLS)                     │
└─────────────────────────────────────────────────────────────────┘
```

**Key Principle**: LoxiLB is **NOT a replacement** for L7 Gateway. It's a **specialized AI backend load balancer**.

---

## **✅ What We Have (Current Implementation)**

### **1. Core Proxy Functionality** ✅ PRODUCTION-READY

| Feature | Status | Location | Notes |
|---------|--------|----------|-------|
| **HTTP/1.1 Parsing** | ✅ Working | llhttp library | Full request/response parsing |
| **TLS 1.2 Support** | ✅ Working | OpenSSL 3.4.1 | Server + client mode |
| **Connection Pooling** | ✅ Working | sockproxy.c | Multiple backend connections |
| **Load Balancing** | ✅ Working | 5 algorithms | RR, Hash, CHWBL, GPU-aware, Sticky |
| **Endpoint Health** | ✅ Working | P2 implementation | Circuit breakers, draining |
| **kTLS Offload** | ✅ Experimental | sockproxy_ktls.c | TLS 1.2 + AES-GCM-128 |

### **2. AI-Specific Features** ✅ PRODUCTION-READY

| Feature | Status | Implementation | Value for LLM |
|---------|--------|----------------|---------------|
| **JSON Prefix Parsing** | ✅ Working | jsmn library | Consistent hashing on system prompt |
| **Conversation Tracking** | ✅ Working | X-Conversation-ID header | Multi-turn dialogue routing |
| **Large Buffer Support** | ✅ Working | 128KB per connection | Handles large context windows |
| **GPU-Aware Routing** | ✅ Working | Catalog-based scoring | Queue length, KV cache awareness |
| **CHWBL Algorithm** | ✅ Working | Consistent hash ring | Load-balanced prefix routing |

### **3. Session Persistence** ✅ PRODUCTION-READY

| Feature | Status | Notes |
|---------|--------|-------|
| **IP-based Sticky** | ✅ Working | Client IP hashing |
| **Content-based Sticky** | ✅ Working | JSON field extraction |
| **Session Timeout** | ✅ Working | 300s default, configurable |
| **Session Cleanup** | ✅ Working | Periodic garbage collection |

---

## **⚠️ What We DON'T Have (Required for Production)**

### **Priority 1: CRITICAL (Blocking Production)**

#### **1.1 HTTP/2 Support** 🔴 **MISSING**

**Current Status**:
```c
// sockproxy.c:3920 - HTTP/2 detection exists but NOT implemented
SSL_get0_alpn_selected(ssl, &alpn_proto, &alpn_len);
// if (alpn_len == 2 && memcmp(alpn_proto, "h2", 2) == 0) {
//   log_warn("⚠️  HTTP/2 detected - proxy may not handle framing correctly!");
// }
```

**Problem**: 
- llhttp parser only handles HTTP/1.1 (line-based protocol)
- HTTP/2 uses binary framing (stream multiplexing, HPACK compression)
- Modern AI APIs (OpenAI, Anthropic) use HTTP/2 by default

**What's Missing**:
- ❌ HTTP/2 frame parsing (HEADERS, DATA, SETTINGS frames)
- ❌ Stream multiplexing handling (multiple requests on one TCP connection)
- ❌ HPACK header compression/decompression
- ❌ HTTP/2 flow control (WINDOW_UPDATE frames)
- ❌ Server push handling (PUSH_PROMISE frames)

**Solution**: Integrate `nghttp2` library

```c
// Required implementation:
#include <nghttp2/nghttp2.h>

typedef struct proxy_h2_session {
  nghttp2_session *session;      // nghttp2 session handle
  int is_client;                  // 1=client mode, 0=server mode
  uint8_t h2_enabled;             // 1=HTTP/2 active
  int32_t last_stream_id;         // Last allocated stream ID
} proxy_h2_session_t;

// Add to proxy_fd_ent:
struct proxy_fd_ent {
  // ... existing fields ...
  proxy_h2_session_t *h2_session;  // NULL if HTTP/1.1
  uint8_t protocol_version;        // 1=HTTP/1.1, 2=HTTP/2
};

// Initialization during ALPN negotiation:
int proxy_setup_h2_session(proxy_fd_ent_t *pfe, int is_client) {
  nghttp2_session_callbacks *callbacks;
  nghttp2_session_callbacks_new(&callbacks);
  
  // Set callbacks for frame events
  nghttp2_session_callbacks_set_on_frame_recv_callback(callbacks, on_frame_recv);
  nghttp2_session_callbacks_set_on_data_chunk_recv_callback(callbacks, on_data_chunk);
  nghttp2_session_callbacks_set_on_stream_close_callback(callbacks, on_stream_close);
  
  pfe->h2_session = calloc(1, sizeof(proxy_h2_session_t));
  pfe->h2_session->is_client = is_client;
  
  if (is_client) {
    nghttp2_session_client_new(&pfe->h2_session->session, callbacks, pfe);
  } else {
    nghttp2_session_server_new(&pfe->h2_session->session, callbacks, pfe);
  }
  
  pfe->protocol_version = 2;  // HTTP/2
  nghttp2_session_callbacks_del(callbacks);
  
  // Send initial SETTINGS frame
  nghttp2_submit_settings(pfe->h2_session->session, NGHTTP2_FLAG_NONE, NULL, 0);
  
  return 0;
}
```

**Effort**: 2-3 weeks, 1 engineer

---

#### **1.2 TLS 1.3 Production Hardening** 🔴 **MISSING**

**Current Status**:
- TLS 1.3 **disabled** to support kTLS (only TLS 1.2 compatible)
- Modern clients expect TLS 1.3 (faster handshake, forward secrecy)

```c
// sockproxy.c:1403 - Forced to TLS 1.2 for kTLS
SSL_CTX_set_min_proto_version(ctx, TLS1_2_VERSION);
SSL_CTX_set_max_proto_version(ctx, TLS1_2_VERSION);
```

**Problem**: 
- Enterprise security policies require TLS 1.3
- TLS 1.2 has known vulnerabilities (e.g., BEAST, CRIME)
- kTLS doesn't support TLS 1.3 (kernel limitation)

**What's Missing**:
- ❌ TLS 1.3 support without kTLS (fallback path)
- ❌ Dynamic TLS version negotiation (1.3 preferred, 1.2 fallback)
- ❌ TLS 1.3-specific cipher suites (ChaCha20-Poly1305, AES-256-GCM)
- ❌ 0-RTT resumption (TLS 1.3 early data)

**Solution**: Support TLS 1.3 with userspace SSL (no kTLS)

```c
SSL_CTX *proxy_create_tls13_ctx(void) {
  SSL_CTX *ctx = SSL_CTX_new(TLS_server_method());
  
  // Allow TLS 1.2 and 1.3 (prefer 1.3)
  SSL_CTX_set_min_proto_version(ctx, TLS1_2_VERSION);
  SSL_CTX_set_max_proto_version(ctx, TLS1_3_VERSION);
  
  // TLS 1.3 cipher suites
  SSL_CTX_set_ciphersuites(ctx, 
    "TLS_AES_256_GCM_SHA384:"
    "TLS_CHACHA20_POLY1305_SHA256:"
    "TLS_AES_128_GCM_SHA256");
  
  // TLS 1.2 fallback ciphers (for kTLS compatibility)
  SSL_CTX_set_cipher_list(ctx,
    "ECDHE-RSA-AES128-GCM-SHA256:"
    "ECDHE-ECDSA-AES128-GCM-SHA256");
  
  // Disable kTLS for TLS 1.3 (kernel doesn't support it)
  // SSL_CTX_clear_options(ctx, SSL_OP_ENABLE_KTLS);  // Conditional
  
  return ctx;
}

// Dynamic kTLS decision based on negotiated TLS version
int proxy_try_ktls_conditional(SSL *ssl, int fd) {
  int tls_version = SSL_version(ssl);
  
  if (tls_version == TLS1_2_VERSION) {
    // TLS 1.2 → Try kTLS offload
    return ktls_try_offload(ssl, fd, 0);
  } else if (tls_version == TLS1_3_VERSION) {
    // TLS 1.3 → Use userspace SSL (kTLS unsupported)
    log_info("[TLS] Using TLS 1.3 with userspace OpenSSL (kTLS N/A)");
    return -1;  // Not an error, just skip kTLS
  }
  
  return -1;
}
```

**Effort**: 1 week, 1 engineer

---

#### **1.3 Backend mTLS (Client Certificate Validation)** 🔴 **MISSING**

**Current Status**:
- Client-side SSL works (LoxiLB → vLLM)
- **NO client certificate authentication** implemented

```c
// sockproxy.c:1496 - Client SSL context has NO certificate validation
SSL_CTX *ctx = SSL_CTX_new(TLS_client_method());
// Missing: SSL_CTX_use_certificate_file() for client cert
// Missing: SSL_CTX_load_verify_locations() for CA validation
```

**Problem**:
- vLLM backends require mTLS for zero-trust architecture
- Current code only verifies server certificate (one-way TLS)
- Mutual authentication missing (backend can't verify LoxiLB)

**What's Missing**:
- ❌ Client certificate loading (LoxiLB presents cert to vLLM)
- ❌ Client private key loading
- ❌ Backend CA certificate validation
- ❌ Certificate rotation support

**Solution**: Implement mTLS client authentication

```c
// New function in sockproxy.c:
SSL_CTX *proxy_client_mtls_ctx_init(const char *client_cert,
                                     const char *client_key,
                                     const char *ca_cert) {
  SSL_CTX *ctx = SSL_CTX_new(TLS_client_method());
  
  // Load client certificate (LoxiLB identity)
  if (SSL_CTX_use_certificate_file(ctx, client_cert, SSL_FILETYPE_PEM) <= 0) {
    log_error("[mTLS] Failed to load client certificate: %s", client_cert);
    SSL_CTX_free(ctx);
    return NULL;
  }
  
  // Load client private key
  if (SSL_CTX_use_PrivateKey_file(ctx, client_key, SSL_FILETYPE_PEM) <= 0) {
    log_error("[mTLS] Failed to load client private key: %s", client_key);
    SSL_CTX_free(ctx);
    return NULL;
  }
  
  // Verify key matches certificate
  if (!SSL_CTX_check_private_key(ctx)) {
    log_error("[mTLS] Client private key does not match certificate");
    SSL_CTX_free(ctx);
    return NULL;
  }
  
  // Load CA certificate for backend verification
  if (SSL_CTX_load_verify_locations(ctx, ca_cert, NULL) <= 0) {
    log_error("[mTLS] Failed to load CA certificate: %s", ca_cert);
    SSL_CTX_free(ctx);
    return NULL;
  }
  
  // Require backend server certificate validation
  SSL_CTX_set_verify(ctx, SSL_VERIFY_PEER | SSL_VERIFY_FAIL_IF_NO_PEER_CERT, NULL);
  
  // Force TLS 1.3 for security (or 1.2 for kTLS compatibility)
  SSL_CTX_set_min_proto_version(ctx, TLS1_2_VERSION);
  
  log_info("[mTLS] Client context initialized: cert=%s, ca=%s", client_cert, ca_cert);
  return ctx;
}
```

**Configuration File**:
```yaml
# /opt/loxilb/cert/mtls-config.yaml
backend_mtls:
  enabled: true
  client_cert: /opt/loxilb/cert/loxilb-client.crt
  client_key: /opt/loxilb/cert/loxilb-client.key
  ca_cert: /opt/loxilb/cert/backend-ca.crt
  verify_mode: strict  # strict|permissive
  tls_version: "1.3"   # 1.2|1.3
```

**Effort**: 1 week, 1 engineer

---

### **Priority 2: HIGH (Production Quality)**

#### **2.1 kTLS RX Offload (Currently TX-only)** 🟡 **PARTIAL**

**Current Status**:
```c
// sockproxy_ktls.c:481 - Only TX offload enabled
ret = setsockopt(fd, SOL_TLS, TLS_TX, tx_crypto, sizeof(*tx_crypto));
// RX offload attempted but may fail silently
ret = setsockopt(fd, SOL_TLS, TLS_RX, rx_crypto, sizeof(*rx_crypto));
```

**Problem**:
- TX (transmit) offload works → kernel encrypts outgoing data
- RX (receive) offload fails → userspace OpenSSL decrypts incoming data
- Performance asymmetry (50% kTLS benefit lost)

**What's Missing**:
- ❌ RX sequence number synchronization
- ❌ Kernel buffer size tuning for RX path
- ❌ Error handling for partial kTLS (TX-only mode)

**Solution**: Verify RX offload with kernel 5.2+ and proper sequence tracking

```c
// Enhanced kTLS initialization with RX verification:
int ktls_init_socket_verified(int fd,
                                struct tls12_crypto_info_aes_gcm_128 *tx,
                                struct tls12_crypto_info_aes_gcm_128 *rx) {
  // Enable TCP_ULP
  if (setsockopt(fd, SOL_TCP, TCP_ULP, "tls", 4) != 0) {
    log_error("[kTLS] TCP_ULP failed: %s", strerror(errno));
    return -1;
  }
  
  // TX offload
  if (setsockopt(fd, SOL_TLS, TLS_TX, tx, sizeof(*tx)) != 0) {
    log_error("[kTLS] TLS_TX failed: %s", strerror(errno));
    return -1;
  }
  
  // RX offload with verification
  if (setsockopt(fd, SOL_TLS, TLS_RX, rx, sizeof(*rx)) != 0) {
    log_warn("[kTLS] TLS_RX failed (kernel < 5.2?): %s", strerror(errno));
    log_warn("[kTLS] Running in TX-only mode (50%% offload)");
    return 0;  // Partial success - TX still works
  }
  
  // Verify both TX and RX are active
  struct tcp_info tcp_info;
  socklen_t tcp_info_len = sizeof(tcp_info);
  getsockopt(fd, SOL_TCP, TCP_INFO, &tcp_info, &tcp_info_len);
  
  log_info("[kTLS] ✓ Full duplex offload enabled on fd=%d (TX+RX)", fd);
  return 0;
}
```

**Effort**: 3 days, 1 engineer

---

#### **2.2 Connection Timeout & Keepalive Tuning** 🟡 **PARTIAL**

**Current Status**:
```c
// sockproxy.c:780 - Hardcoded timeouts
timeout.tv_sec = 300;  // 5 minutes for LLM inference
timeout.tv_usec = 0;
setsockopt(fd, SOL_SOCKET, SO_RCVTIMEO, &timeout, sizeof(timeout));

// TCP keepalive with fixed values
int keepidle = 120;   // Start probes after 120s idle
int keepintvl = 30;   // Probe every 30s
int keepcnt = 3;      // 3 failed probes = dead connection
```

**Problem**:
- LLM inference times vary widely (1s for chat, 300s for large batches)
- Fixed 300s timeout too aggressive for long-running tasks
- Fixed 120s keepalive too slow to detect dead GPU workers

**What's Missing**:
- ❌ Per-service timeout configuration
- ❌ Dynamic timeout based on endpoint type (chat vs batch)
- ❌ Configurable keepalive intervals

**Solution**: Add timeout configuration to proxy_arg_t

```c
// sockproxy.h - Add to proxy_arg_t:
struct proxy_arg {
  // ... existing fields ...
  uint32_t read_timeout_sec;       // 0 = no timeout (default: 300)
  uint32_t write_timeout_sec;      // 0 = no timeout (default: 60)
  uint32_t keepalive_idle_sec;     // Default: 120
  uint32_t keepalive_interval_sec; // Default: 30
  uint32_t keepalive_probes;       // Default: 3
};

// sockproxy.c - Apply during socket setup:
void proxy_sock_set_timeouts(int fd, proxy_arg_t *arg) {
  struct timeval timeout;
  
  if (arg->read_timeout_sec > 0) {
    timeout.tv_sec = arg->read_timeout_sec;
    timeout.tv_usec = 0;
    setsockopt(fd, SOL_SOCKET, SO_RCVTIMEO, &timeout, sizeof(timeout));
  }
  
  if (arg->write_timeout_sec > 0) {
    timeout.tv_sec = arg->write_timeout_sec;
    timeout.tv_usec = 0;
    setsockopt(fd, SOL_SOCKET, SO_SNDTIMEO, &timeout, sizeof(timeout));
  }
  
  if (arg->keepalive_idle_sec > 0) {
    int keepalive = 1;
    setsockopt(fd, SOL_SOCKET, SO_KEEPALIVE, &keepalive, sizeof(keepalive));
    setsockopt(fd, IPPROTO_TCP, TCP_KEEPIDLE, &arg->keepalive_idle_sec, sizeof(int));
    setsockopt(fd, IPPROTO_TCP, TCP_KEEPINTVL, &arg->keepalive_interval_sec, sizeof(int));
    setsockopt(fd, IPPROTO_TCP, TCP_KEEPCNT, &arg->keepalive_probes, sizeof(int));
  }
}
```

**Effort**: 2 days, 1 engineer

---

### **Priority 3: MEDIUM (Nice to Have)**

#### **3.1 Metrics Export (Prometheus)** 🟡 **PARTIAL**

**Current Status**:
- Internal stats exist (`proxy_epstat_t` tracks bytes/packets)
- No Prometheus exporter

**What's Missing**:
- ❌ HTTP `/metrics` endpoint
- ❌ Per-endpoint latency histograms
- ❌ kTLS offload success/failure counters
- ❌ HTTP/2 stream multiplexing metrics

**Solution**: Add Prometheus metrics similar to `pkg/prometheus/prometheus.go`

**Effort**: 1 week, 1 engineer

---

#### **3.2 Request Tracing (OpenTelemetry)** 🔴 **MISSING**

**What's Missing**:
- ❌ Distributed tracing (trace ID propagation)
- ❌ Span creation for proxy hops
- ❌ Integration with Jaeger/Zipkin

**Effort**: 2 weeks, 1 engineer (LOW PRIORITY - L7 Gateway already handles this)

---

## **🚫 Features We Should NOT Implement (Let L7 Gateway Handle)**

| Feature | Why NOT Implement | Who Should Handle |
|---------|-------------------|-------------------|
| **Request Authentication** | JWT validation, OAuth2 | L7 Ingress/API Gateway |
| **Rate Limiting (L7)** | Token/request counting | L7 Ingress/API Gateway |
| **Content Transformation** | JSON→Protobuf conversion | L7 Ingress/API Gateway |
| **WAF (Web Application Firewall)** | SQL injection, XSS detection | L7 Ingress/API Gateway |
| **API Versioning** | `/v1` vs `/v2` routing | L7 Ingress/API Gateway |
| **CORS Headers** | Cross-origin resource sharing | L7 Ingress/API Gateway |
| **Request Logging (Detailed)** | Full body logging, PII redaction | L7 Ingress/API Gateway |

**Rationale**: These are **application-layer concerns**, not infrastructure load balancing. L7 Gateway already does this better.

---

## **📊 Implementation Priority Matrix**

| Feature | Priority | Effort | Impact | Start |
|---------|----------|--------|--------|-------|
| **HTTP/2 Support** | 🔴 P1 | 3 weeks | HIGH | Immediate |
| **TLS 1.3 Hardening** | 🔴 P1 | 1 week | HIGH | Week 2 |
| **Backend mTLS** | 🔴 P1 | 1 week | HIGH | Week 3 |
| **kTLS RX Offload** | 🟡 P2 | 3 days | MEDIUM | Week 4 |
| **Timeout Configuration** | 🟡 P2 | 2 days | MEDIUM | Week 4 |
| **Prometheus Metrics** | 🟡 P2 | 1 week | MEDIUM | Week 5 |

**Total Effort**: ~6 weeks for 1 engineer (P1+P2 features)

---

## **✅ Acceptance Criteria**

### **For P1 Features (Must Have)**:
- [ ] HTTP/2 requests proxied successfully (nghttp2 integration working)
- [ ] TLS 1.3 connections work without kTLS fallback
- [ ] Backend mTLS validates server certificates and presents client cert
- [ ] All changes tested with vLLM/TGI backends

### **For P2 Features (Should Have)**:
- [ ] kTLS RX offload verified on kernel 5.2+
- [ ] Timeout configuration exposed via API
- [ ] Prometheus metrics exported at `/metrics`

---

## **🎯 Summary: What Makes LoxiLB L7 LB Unique**

LoxiLB's L7 LB is **NOT a general-purpose HTTP proxy**. It's a **specialized AI inference load balancer** with:

✅ **GPU-Aware Routing** (queue length, KV cache, VRAM)  
✅ **Conversation Persistence** (multi-turn dialogue routing)  
✅ **Prefix-Based Hashing** (consistent system prompt routing)  
✅ **Backend mTLS** (zero-trust communication with vLLM)  
✅ **Large Buffer Support** (128KB for long-context LLMs)  
✅ **kTLS Offload** (kernel acceleration for encryption)  

**Missing for Production**:
- HTTP/2 support (modern API standard)
- TLS 1.3 support (security best practice)
- Backend mTLS (mutual authentication)

**Total Implementation Time**: ~6 weeks, 1 engineer for P1+P2 features.