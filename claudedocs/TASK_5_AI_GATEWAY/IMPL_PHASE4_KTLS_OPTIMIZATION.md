# Phase 4: kTLS Optimization & Operational Features

**Priority**: 🟡 P2 - HIGH (Production Quality)  
**Effort**: 2 weeks, 1 engineer  
**Dependencies**: Linux kernel 5.2+, OpenSSL 3.4.1  
**Target**: Full-duplex kTLS, timeout configuration, observability

---

## 1. Problem Statement

### Current Limitations

**1.1 kTLS RX Offload (Currently TX-only)**
```c
// sockproxy_ktls.c:481 - Only TX offload reliably enabled
ret = setsockopt(fd, SOL_TLS, TLS_TX, tx_crypto, sizeof(*tx_crypto));
// RX offload attempted but may fail silently
ret = setsockopt(fd, SOL_TLS, TLS_RX, rx_crypto, sizeof(*rx_crypto));
```

**Performance Impact**:
- TX (transmit) offload: ✅ Kernel encrypts outgoing data (fast)
- RX (receive) offload: ❌ Userspace OpenSSL decrypts incoming data (slow)
- **50% performance loss** - only half the traffic gets kernel acceleration

**1.2 Hardcoded Timeouts**
```c
// sockproxy.c:780 - Fixed 5-minute timeout for all operations
timeout.tv_sec = 300;  // Too aggressive for long LLM inference
timeout.tv_usec = 0;
setsockopt(fd, SOL_SOCKET, SO_RCVTIMEO, &timeout, sizeof(timeout));
```

**Problem**: LLM inference times vary widely:
- Chat completion: 1-5 seconds
- Code generation: 10-30 seconds
- Long-context processing: 60-300 seconds
- Batch inference: 300+ seconds

**1.3 Missing Observability**
- No Prometheus metrics for kTLS offload status
- No per-endpoint latency histograms
- No connection timeout statistics
- No HTTP/2 stream multiplexing metrics

---

## 2. Technical Background

### 2.1 kTLS RX Offload Requirements

**Kernel Support Matrix**:
| Kernel Version | TX Offload | RX Offload | Notes |
|----------------|------------|------------|-------|
| 4.13 - 5.1 | ✅ AES-GCM | ❌ Not supported | TX only |
| 5.2 - 5.10 | ✅ AES-GCM | ✅ AES-GCM (basic) | May have bugs |
| 5.11+ | ✅ AES-GCM | ✅ AES-GCM (stable) | Production-ready |
| 6.0+ | ✅ AES-GCM, ChaCha20 | ✅ AES-GCM, ChaCha20 | Full support |

**Critical Requirements for RX Offload**:
1. **Kernel >= 5.2**: Earlier versions lack RX support
2. **Sequence Number Sync**: Must match OpenSSL's sequence tracking
3. **Empty Receive Buffer**: Cannot enable RX if data already buffered
4. **TLS Record Alignment**: Kernel needs full TLS records, not fragments

### 2.2 Timeout Considerations for LLM Workloads

**Inference Time by Model Type**:
```
┌─────────────────────────────────────────────────────────┐
│ Model Type        │ Avg Time │ P99 Time │ Recommended  │
├───────────────────┼──────────┼──────────┼──────────────┤
│ Chat (GPT-3.5)    │ 2s       │ 5s       │ 30s          │
│ Chat (GPT-4)      │ 5s       │ 15s      │ 60s          │
│ Code Gen (Codex)  │ 10s      │ 30s      │ 120s         │
│ Long Context      │ 30s      │ 120s     │ 300s         │
│ Batch Inference   │ 60s      │ 300s     │ 600s         │
└─────────────────────────────────────────────────────────┘
```

**Keepalive Strategy**:
- **Idle Detection**: 120s → Start TCP keepalive probes
- **Probe Interval**: 30s → Send probe every 30s
- **Probe Count**: 3 → 3 failed probes = dead connection
- **Total Timeout**: 120 + (30 × 3) = 210s before declaring dead

---

## 3. Implementation Design

## 3.1 kTLS RX Offload Enhancement

### Problem Analysis

**Current Issue** (from sockproxy_ktls.c:481):
```c
// Step 2: Configure TX crypto
ret = setsockopt(fd, SOL_TLS, TLS_TX, tx_crypto, sizeof(*tx_crypto));
if (ret < 0) {
  log_error("[kTLS] TLS_TX failed: %s", strerror(errno));
  return -1;
}

// Step 3: Configure RX crypto (MAY FAIL SILENTLY)
ret = setsockopt(fd, SOL_TLS, TLS_RX, rx_crypto, sizeof(*rx_crypto));
if (ret < 0) {
  log_warn("[kTLS] TLS_RX failed: %s", strerror(errno));
  // ❌ BUG: We log but don't handle the failure properly!
  // Result: Asymmetric performance (TX kernel, RX userspace)
}
```

**Root Causes**:
1. **Kernel version too old**: RX offload requires kernel >= 5.2
2. **Buffered receive data**: Kernel can't enable RX if socket has pending data
3. **Sequence number mismatch**: OpenSSL and kernel out of sync
4. **Missing diagnostic logging**: We don't know WHY RX failed

### Solution: Enhanced RX Offload with Diagnostics

```c
// sockproxy_ktls.c - Enhance ktls_init_socket()

/**
 * Initialize kernel TLS with full-duplex offload (TX + RX)
 * 
 * This function attempts to enable both TX and RX offload.
 * If RX fails, we fall back to TX-only mode (50% offload).
 * 
 * Diagnostics:
 * - Kernel version check (RX needs >= 5.2)
 * - Socket buffer state check
 * - Sequence number validation
 * - Detailed error logging
 * 
 * @param fd Socket file descriptor
 * @param tx_crypto TX crypto parameters
 * @param rx_crypto RX crypto parameters
 * @return 0=full duplex, 1=TX only, -1=error
 */
int ktls_init_socket_enhanced(int fd,
                                struct tls12_crypto_info_aes_gcm_128 *tx_crypto,
                                struct tls12_crypto_info_aes_gcm_128 *rx_crypto)
{
  int ret;
  int tx_ok = 0, rx_ok = 0;

  // ============================================================
  // DIAGNOSTIC 1: Check kernel version
  // ============================================================
  struct utsname uts;
  uname(&uts);
  
  int major, minor;
  sscanf(uts.release, "%d.%d", &major, &minor);
  
  int rx_supported = (major > 5) || (major == 5 && minor >= 2);
  
  if (!rx_supported) {
    log_warn("[kTLS] fd=%d: Kernel %d.%d does not support RX offload (need >= 5.2)",
             fd, major, minor);
    log_warn("[kTLS] fd=%d: Will run in TX-only mode (50%% offload)", fd);
  }

  // ============================================================
  // DIAGNOSTIC 2: Check socket buffer state BEFORE TLS_TX
  // ============================================================
  int pending_out = 0, pending_in = 0;
  
  // Check outgoing buffer (data waiting to send)
  if (ioctl(fd, TIOCOUTQ, &pending_out) == 0 && pending_out > 0) {
    log_warn("[kTLS] fd=%d: Send buffer has %d bytes pending (flushing...)",
             fd, pending_out);
    
    // Wait for flush (up to 100ms)
    for (int i = 0; i < 10 && pending_out > 0; i++) {
      usleep(10000);  // 10ms
      ioctl(fd, TIOCOUTQ, &pending_out);
    }
    
    if (pending_out > 0) {
      log_error("[kTLS] fd=%d: Send buffer still has %d bytes, cannot enable TX",
                fd, pending_out);
      return -1;
    }
  }
  
  // Check incoming buffer (data waiting to read)
  if (ioctl(fd, FIONREAD, &pending_in) == 0 && pending_in > 0) {
    log_warn("[kTLS] fd=%d: Receive buffer has %d bytes pending", fd, pending_in);
    log_warn("[kTLS] fd=%d: RX offload will likely fail (buffer not empty)", fd);
    // Note: We continue because TX may still work
  }

  // ============================================================
  // Step 1: Enable TCP ULP (Upper Layer Protocol)
  // ============================================================
  const char *ulp_name = "tls";
  ret = setsockopt(fd, SOL_TCP, TCP_ULP, ulp_name, strlen(ulp_name));
  if (ret < 0) {
    int err = errno;
    
    if (err == EEXIST) {
      log_debug("[kTLS] fd=%d: TCP_ULP already attached", fd);
    } else if (err == ENOENT) {
      log_error("[kTLS] fd=%d: TLS kernel module not loaded (modprobe tls)", fd);
      return -1;
    } else {
      log_error("[kTLS] fd=%d: TCP_ULP failed: %s", fd, strerror(err));
      return -1;
    }
  }

  // ============================================================
  // Step 2: Configure TX (transmit) offload
  // ============================================================
  log_debug("[kTLS] fd=%d: Configuring TLS_TX...", fd);
  
  ret = setsockopt(fd, SOL_TLS, TLS_TX, tx_crypto, sizeof(*tx_crypto));
  if (ret < 0) {
    int err = errno;
    log_error("[kTLS] fd=%d: TLS_TX failed: %s (errno=%d)", fd, strerror(err), err);
    
    // Enhanced diagnostics
    if (err == EBUSY) {
      log_error("[kTLS] fd=%d: Socket busy (data in send buffer?)", fd);
    } else if (err == EINVAL) {
      log_error("[kTLS] fd=%d: Invalid crypto parameters", fd);
      log_error("[kTLS] fd=%d:   version=0x%x, cipher=%u",
                fd, tx_crypto->info.version, tx_crypto->info.cipher_type);
    } else if (err == ENOPROTOOPT) {
      log_error("[kTLS] fd=%d: Kernel TLS not supported (recompile kernel?)", fd);
    }
    
    return -1;
  }
  
  tx_ok = 1;
  log_info("[kTLS] ✓ TX offload enabled on fd=%d", fd);

  // ============================================================
  // Step 3: Configure RX (receive) offload
  // ============================================================
  if (!rx_supported) {
    log_info("[kTLS] fd=%d: Skipping RX (kernel too old)", fd);
    return 1;  // TX-only mode
  }
  
  log_debug("[kTLS] fd=%d: Configuring TLS_RX...", fd);
  
  ret = setsockopt(fd, SOL_TLS, TLS_RX, rx_crypto, sizeof(*rx_crypto));
  if (ret < 0) {
    int err = errno;
    log_warn("[kTLS] fd=%d: TLS_RX failed: %s (errno=%d)", fd, strerror(err), err);
    
    // Enhanced diagnostics
    if (err == EBUSY) {
      log_warn("[kTLS] fd=%d: RX buffer not empty (%d bytes pending)",
               fd, pending_in);
      log_warn("[kTLS] fd=%d: This happens if OpenSSL pre-read handshake data", fd);
    } else if (err == EINVAL) {
      log_warn("[kTLS] fd=%d: Invalid RX crypto parameters", fd);
      log_warn("[kTLS] fd=%d:   version=0x%x, cipher=%u, rec_seq=%02x%02x...",
               fd, rx_crypto->info.version, rx_crypto->info.cipher_type,
               rx_crypto->rec_seq[0], rx_crypto->rec_seq[1]);
    } else if (err == ENOPROTOOPT) {
      log_warn("[kTLS] fd=%d: RX offload not compiled in kernel", fd);
    }
    
    log_warn("[kTLS] fd=%d: Running in TX-only mode (50%% offload)", fd);
    
    __atomic_fetch_add(&g_ktls_cfg.fallbacks, 1, __ATOMIC_RELAXED);
    return 1;  // TX-only mode (partial success)
  }
  
  rx_ok = 1;
  log_info("[kTLS] ✓ RX offload enabled on fd=%d", fd);

  // ============================================================
  // Step 4: Verify both TX and RX are active
  // ============================================================
  
  // Read back TLS_TX to verify
  struct tls12_crypto_info_aes_gcm_128 verify_tx;
  socklen_t optlen = sizeof(verify_tx);
  ret = getsockopt(fd, SOL_TLS, TLS_TX, &verify_tx, &optlen);
  if (ret != 0 || verify_tx.info.version != TLS_1_2_VERSION) {
    log_error("[kTLS] fd=%d: TLS_TX verification failed!", fd);
    return -1;
  }
  
  // Read back TLS_RX to verify
  struct tls12_crypto_info_aes_gcm_128 verify_rx;
  optlen = sizeof(verify_rx);
  ret = getsockopt(fd, SOL_TLS, TLS_RX, &verify_rx, &optlen);
  if (ret != 0 || verify_rx.info.version != TLS_1_2_VERSION) {
    log_warn("[kTLS] fd=%d: TLS_RX verification failed (TX-only mode)", fd);
    return 1;  // TX-only
  }

  // ============================================================
  // Step 5: Performance tuning (socket buffers)
  // ============================================================
  int so_buf = 6553500;  // 6.5 MB for high-throughput
  
  ret = setsockopt(fd, SOL_SOCKET, SO_SNDBUF, &so_buf, sizeof(so_buf));
  if (ret < 0) {
    log_warn("[kTLS] fd=%d: Failed to set SO_SNDBUF: %s", fd, strerror(errno));
  }
  
  ret = setsockopt(fd, SOL_SOCKET, SO_RCVBUF, &so_buf, sizeof(so_buf));
  if (ret < 0) {
    log_warn("[kTLS] fd=%d: Failed to set SO_RCVBUF: %s", fd, strerror(errno));
  }

  log_info("[kTLS] ✓✓ Full-duplex offload enabled on fd=%d (TX+RX)", fd);
  __atomic_fetch_add(&g_ktls_cfg.successful, 1, __ATOMIC_RELAXED);
  
  return 0;  // Full duplex
}
```

---

## 3.2 Configurable Timeouts

### Data Structures

```c
// sockproxy.h - Add timeout configuration

struct proxy_timeout_config {
  uint32_t read_timeout_sec;        // Socket read timeout (0 = infinite)
  uint32_t write_timeout_sec;       // Socket write timeout
  uint32_t connect_timeout_sec;     // Connection establishment timeout
  uint32_t keepalive_idle_sec;      // TCP keepalive idle time
  uint32_t keepalive_interval_sec;  // TCP keepalive probe interval
  uint32_t keepalive_probes;        // TCP keepalive probe count
  uint32_t ssl_handshake_timeout_sec; // SSL handshake timeout
};

// Add to proxy_arg_t
struct proxy_arg {
  // ... existing fields ...
  struct proxy_timeout_config timeouts;  // Per-service timeout config
};
```

### Configuration File

```yaml
# /opt/loxilb/conf/timeout-config.yaml

services:
  - name: "vllm-chat"
    host: "0.0.0.0"
    port: 8080
    protocol: "https"
    
    timeouts:
      read: 60              # 60s for chat completions
      write: 30             # 30s write timeout
      connect: 10           # 10s to establish connection
      ssl_handshake: 10     # 10s for TLS handshake
      
      keepalive:
        idle: 120           # Start probes after 120s idle
        interval: 30        # Probe every 30s
        probes: 3           # 3 failed probes = dead
  
  - name: "vllm-batch"
    host: "0.0.0.0"
    port: 8081
    protocol: "https"
    
    timeouts:
      read: 600             # 10 minutes for batch inference
      write: 60
      connect: 10
      ssl_handshake: 10
      
      keepalive:
        idle: 300           # 5 minutes idle before probes
        interval: 60        # Probe every 60s
        probes: 5           # 5 failed probes = dead
```

### Implementation

```c
// sockproxy.c - Apply timeout configuration

/**
 * Configure socket timeouts from proxy_timeout_config
 * 
 * This applies:
 * 1. SO_RCVTIMEO - Read timeout
 * 2. SO_SNDTIMEO - Write timeout
 * 3. TCP_USER_TIMEOUT - Overall TCP timeout
 * 4. SO_KEEPALIVE + TCP_KEEPIDLE/INTVL/CNT - Keepalive
 * 
 * @param fd Socket file descriptor
 * @param cfg Timeout configuration
 * @return 0 on success, -1 on error
 */
int proxy_apply_timeouts(int fd, struct proxy_timeout_config *cfg)
{
  int ret;

  // ============================================================
  // 1. Read Timeout (SO_RCVTIMEO)
  // ============================================================
  if (cfg->read_timeout_sec > 0) {
    struct timeval timeout;
    timeout.tv_sec = cfg->read_timeout_sec;
    timeout.tv_usec = 0;
    
    ret = setsockopt(fd, SOL_SOCKET, SO_RCVTIMEO, &timeout, sizeof(timeout));
    if (ret < 0) {
      log_error("[Timeout] fd=%d: Failed to set SO_RCVTIMEO: %s",
                fd, strerror(errno));
      return -1;
    }
    
    log_debug("[Timeout] fd=%d: Read timeout = %us", fd, cfg->read_timeout_sec);
  }

  // ============================================================
  // 2. Write Timeout (SO_SNDTIMEO)
  // ============================================================
  if (cfg->write_timeout_sec > 0) {
    struct timeval timeout;
    timeout.tv_sec = cfg->write_timeout_sec;
    timeout.tv_usec = 0;
    
    ret = setsockopt(fd, SOL_SOCKET, SO_SNDTIMEO, &timeout, sizeof(timeout));
    if (ret < 0) {
      log_error("[Timeout] fd=%d: Failed to set SO_SNDTIMEO: %s",
                fd, strerror(errno));
      return -1;
    }
    
    log_debug("[Timeout] fd=%d: Write timeout = %us", fd, cfg->write_timeout_sec);
  }

  // ============================================================
  // 3. TCP User Timeout (Linux-specific)
  // ============================================================
  // This is the overall TCP timeout (SYN retransmits + data retransmits)
  uint32_t tcp_user_timeout_ms = cfg->read_timeout_sec * 1000;
  if (tcp_user_timeout_ms > 0) {
    ret = setsockopt(fd, IPPROTO_TCP, TCP_USER_TIMEOUT,
                      &tcp_user_timeout_ms, sizeof(tcp_user_timeout_ms));
    if (ret < 0) {
      log_warn("[Timeout] fd=%d: Failed to set TCP_USER_TIMEOUT: %s",
               fd, strerror(errno));
      // Not critical - continue
    } else {
      log_debug("[Timeout] fd=%d: TCP_USER_TIMEOUT = %ums", fd, tcp_user_timeout_ms);
    }
  }

  // ============================================================
  // 4. TCP Keepalive
  // ============================================================
  if (cfg->keepalive_idle_sec > 0) {
    int keepalive = 1;
    ret = setsockopt(fd, SOL_SOCKET, SO_KEEPALIVE, &keepalive, sizeof(keepalive));
    if (ret < 0) {
      log_error("[Timeout] fd=%d: Failed to enable SO_KEEPALIVE: %s",
                fd, strerror(errno));
      return -1;
    }
    
    // TCP_KEEPIDLE: Idle time before sending probes
    int idle = cfg->keepalive_idle_sec;
    ret = setsockopt(fd, IPPROTO_TCP, TCP_KEEPIDLE, &idle, sizeof(idle));
    if (ret < 0) {
      log_error("[Timeout] fd=%d: Failed to set TCP_KEEPIDLE: %s",
                fd, strerror(errno));
      return -1;
    }
    
    // TCP_KEEPINTVL: Interval between probes
    int interval = cfg->keepalive_interval_sec;
    ret = setsockopt(fd, IPPROTO_TCP, TCP_KEEPINTVL, &interval, sizeof(interval));
    if (ret < 0) {
      log_error("[Timeout] fd=%d: Failed to set TCP_KEEPINTVL: %s",
                fd, strerror(errno));
      return -1;
    }
    
    // TCP_KEEPCNT: Number of failed probes before declaring dead
    int probes = cfg->keepalive_probes;
    ret = setsockopt(fd, IPPROTO_TCP, TCP_KEEPCNT, &probes, sizeof(probes));
    if (ret < 0) {
      log_error("[Timeout] fd=%d: Failed to set TCP_KEEPCNT: %s",
                fd, strerror(errno));
      return -1;
    }
    
    log_info("[Timeout] fd=%d: Keepalive: idle=%us, interval=%us, probes=%u",
             fd, idle, interval, probes);
  }

  return 0;
}

/**
 * Modify proxy_sock_init() to apply timeouts
 */
static int
proxy_sock_init(uint32_t IP, uint16_t port, uint8_t protocol)
{
  int fd = socket(AF_INET, SOCK_STREAM, 0);
  // ... existing socket setup ...

  // *** NEW: Apply timeout configuration ***
  if (proxy_struct->timeout_cfg) {
    proxy_apply_timeouts(fd, proxy_struct->timeout_cfg);
  }

  return fd;
}
```

---

## 3.3 Prometheus Metrics

### Metric Definitions

```go
// pkg/prometheus/prometheus.go - Add new metrics

var (
  // kTLS offload statistics
  ktlsOffloadAttempts = prometheus.NewCounter(prometheus.CounterOpts{
    Name: "loxilb_ktls_offload_attempts_total",
    Help: "Total kTLS offload attempts",
  })

  ktlsOffloadSuccess = prometheus.NewCounterVec(prometheus.CounterOpts{
    Name: "loxilb_ktls_offload_success_total",
    Help: "Successful kTLS offload (by mode: full_duplex, tx_only)",
  }, []string{"mode"})

  ktlsOffloadFailures = prometheus.NewCounter(prometheus.CounterOpts{
    Name: "loxilb_ktls_offload_failures_total",
    Help: "Failed kTLS offload attempts",
  })

  // Connection timeouts
  connectionTimeouts = prometheus.NewCounterVec(prometheus.CounterOpts{
    Name: "loxilb_connection_timeouts_total",
    Help: "Connection timeouts (by type: read, write, connect)",
  }, []string{"type"})

  // Endpoint latency histogram
  endpointLatency = prometheus.NewHistogramVec(prometheus.HistogramOpts{
    Name: "loxilb_endpoint_latency_seconds",
    Help: "Backend endpoint latency distribution",
    Buckets: []float64{0.001, 0.005, 0.01, 0.05, 0.1, 0.5, 1, 5, 10, 30, 60, 120, 300},
  }, []string{"endpoint", "tls_version"})

  // HTTP/2 stream metrics
  http2Streams = prometheus.NewGaugeVec(prometheus.GaugeOpts{
    Name: "loxilb_http2_active_streams",
    Help: "Active HTTP/2 streams",
  }, []string{"endpoint"})

  http2FramesTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
    Name: "loxilb_http2_frames_total",
    Help: "HTTP/2 frames (by type: HEADERS, DATA, SETTINGS)",
  }, []string{"type", "direction"})
)

func init() {
  prometheus.MustRegister(ktlsOffloadAttempts)
  prometheus.MustRegister(ktlsOffloadSuccess)
  prometheus.MustRegister(ktlsOffloadFailures)
  prometheus.MustRegister(connectionTimeouts)
  prometheus.MustRegister(endpointLatency)
  prometheus.MustRegister(http2Streams)
  prometheus.MustRegister(http2FramesTotal)
}
```

### Integration

```c
// sockproxy_ktls.c - Update metrics

int ktls_init_socket_enhanced(int fd, /* ... */)
{
  __atomic_fetch_add(&g_ktls_cfg.attempts, 1, __ATOMIC_RELAXED);
  
  int ret = ktls_init_socket_internal(fd, tx_crypto, rx_crypto);
  
  if (ret == 0) {
    // Full duplex
    __atomic_fetch_add(&g_ktls_cfg.full_duplex, 1, __ATOMIC_RELAXED);
  } else if (ret == 1) {
    // TX-only
    __atomic_fetch_add(&g_ktls_cfg.tx_only, 1, __ATOMIC_RELAXED);
  } else {
    // Failure
    __atomic_fetch_add(&g_ktls_cfg.failures, 1, __ATOMIC_RELAXED);
  }
  
  return ret;
}
```

---

## 4. Testing Strategy

### 4.1 kTLS RX Offload Test

```bash
#!/bin/bash
# test_ktls_rx.sh - Verify RX offload works

echo "=== Test 1: Check kernel version ==="
uname -r
# Expected: >= 5.2.0

echo "=== Test 2: Check TLS module loaded ==="
lsmod | grep tls
# Expected: tls kernel module

echo "=== Test 3: Verify RX offload with ss command ==="
# Start LoxiLB
./loxilb --ktlssupport --loglevel=debug &
LOXILB_PID=$!

# Make HTTPS request
curl -k https://localhost:8080/health

# Check socket state
ss -tni | grep -A 5 "8080"
# Expected: "tls" in socket options

# Check LoxiLB logs
grep "RX offload enabled" /var/log/loxilb/loxilb.log
# Expected: "✓ RX offload enabled on fd=X"

kill $LOXILB_PID
```

### 4.2 Timeout Test

```bash
#!/bin/bash
# test_timeouts.sh - Verify timeout configuration

echo "=== Test 1: Short timeout (should fail) ==="
# Configure 5s read timeout
cat > /tmp/timeout-test.yaml <<EOF
timeouts:
  read: 5
EOF

# Send request that takes 10s (will timeout)
curl -k https://localhost:8080/v1/chat/completions \
  -H "Content-Type: application/json" \
  -d '{"model": "gpt-4", "messages": [{"role": "user", "content": "Count to 100 slowly"}]}'
# Expected: Timeout after 5s

echo "=== Test 2: Long timeout (should succeed) ==="
# Configure 60s read timeout
cat > /tmp/timeout-test.yaml <<EOF
timeouts:
  read: 60
EOF

# Same request (will succeed)
curl -k https://localhost:8080/v1/chat/completions \
  -H "Content-Type: application/json" \
  -d '{"model": "gpt-4", "messages": [{"role": "user", "content": "Hello"}]}'
# Expected: Success
```

---

## 5. Rollout Plan

### Week 1: kTLS RX Enhancement
- [ ] Day 1-2: Implement `ktls_init_socket_enhanced()` with diagnostics
- [ ] Day 3: Add kernel version detection
- [ ] Day 4: Add socket buffer state checks
- [ ] Day 5: Integration testing on kernel 5.2, 5.11, 6.0

### Week 2: Timeouts & Observability
- [ ] Day 1-2: Implement timeout configuration (YAML + API)
- [ ] Day 3: Implement `proxy_apply_timeouts()`
- [ ] Day 4: Add Prometheus metrics
- [ ] Day 5: End-to-end testing & documentation

---

## 6. Acceptance Criteria

### kTLS
- [ ] RX offload works on kernel >= 5.2
- [ ] Graceful fallback to TX-only on older kernels
- [ ] Performance: Full duplex 2x faster than TX-only
- [ ] Diagnostic logging shows WHY RX failed

### Timeouts
- [ ] Per-service timeout configuration works
- [ ] Read/write timeouts enforced correctly
- [ ] TCP keepalive detects dead connections
- [ ] No false timeouts for long inference tasks

### Observability
- [ ] Prometheus metrics exported at `/metrics`
- [ ] kTLS offload rate visible
- [ ] Latency histograms per endpoint
- [ ] HTTP/2 stream count tracked

---

## 7. Performance Benchmarks

### kTLS Full Duplex vs TX-Only

```bash
# Benchmark: Full duplex (TX+RX offload)
wrk -t 4 -c 100 -d 30s https://localhost:8080/health
# Expected: ~50K req/s

# Benchmark: TX-only (RX in userspace)
# (Force by using kernel < 5.2)
wrk -t 4 -c 100 -d 30s https://localhost:8080/health
# Expected: ~25K req/s (50% slower)
```

### Timeout Impact

```bash
# No timeout (baseline)
ab -n 10000 -c 100 https://localhost:8080/health
# Expected: 0 timeouts

# Short timeout (5s)
ab -n 10000 -c 100 -t 5 https://localhost:8080/v1/chat/completions
# Expected: Some timeouts for slow requests
```

---

## 8. Success Metrics

- **kTLS RX**: >80% of connections use full-duplex offload (kernel 5.2+)
- **Timeouts**: <1% false timeout rate
- **Observability**: All metrics available in Prometheus
- **Performance**: Full-duplex 2x faster than TX-only
