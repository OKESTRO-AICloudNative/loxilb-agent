# TLS 1.3 Performance Acceleration - Overview

**Project**: loxilb-enterprise TLS 1.3 Performance Enhancement
**Status**: Implementation Planning
**Timeline**: 6 weeks (2 weeks Phase 2A + 4 weeks Phase 2B)
**Scope**: **Two Distinct Features - Passthrough vs Termination**

---

## Executive Summary

This project provides **two separate TLS architectures** for different use cases:

### **Feature 1: TLS Passthrough (Pure L4 Forwarding)**
- eBPF kernel-space forwarding without decryption
- **NO certificate verification at loxilb** - backends handle ALL TLS
- **NO mTLS support at loxilb** - end-to-end TLS/mTLS between client and backend
- 78x latency improvement (390 μs → 5 μs)
- Use case: HTTPS APIs where backend owns TLS termination

### **Feature 2: TLS Termination (L7 Proxy with Optional mTLS)**
- Full TLS termination and decryption at loxilb
- Optional mTLS client certificate verification at loxilb
- Certificate forwarding to backends via HTTP headers
- 1.1x latency improvement with io_uring (390 μs → 360 μs)
- Use case: WAF, content inspection, legacy HTTP backends

**CRITICAL:** These are **mutually exclusive modes**. You cannot passthrough AND decrypt simultaneously.

### Performance Targets by Mode

**Mode 1: TLS Passthrough (Pure L4 Forwarding)**

| Metric | Current (User Space) | Target (eBPF Passthrough) | Improvement |
|--------|---------------------|---------------------------|-------------|
| **Latency p50** | 390 μs | 5 μs | 78x faster |
| **Latency p99** | 450 μs | 8 μs | 56x faster |
| **Throughput** | 50K req/s | 500K req/s | 10x higher |
| **CPU Usage** | 80% | 15% | 81% reduction |

**Mode 2: TLS Termination (L7 Decryption + io_uring)**

| Metric | Current (User Space) | Target (io_uring + Batching) | Improvement |
|--------|---------------------|----------------------------|-------------|
| **Latency p50** | 390 μs | 360 μs | 1.08x faster |
| **Latency p99** | 450 μs | 400 μs | 1.13x faster |
| **Throughput** | 50K req/s | 100K req/s | 2x higher |
| **CPU Usage** | 80% | 60% | 25% reduction |

---

## Problem Statement

### Current Architecture: User-Space TLS Processing

**Baseline: sockproxy.c with OpenSSL in user space**

```
Client → [Kernel recv] → [User decrypt] → [HTTP parse] → [User encrypt] → [Kernel send] → Backend
         20 μs           150 μs            50 μs           150 μs            20 μs

Total: 390 μs latency + 5 context switches + 4 memcpy operations
```

**Why We Can't Use Kernel kTLS:**
- Kernel kTLS only supports TLS 1.2 + AES-GCM
- TLS 1.3 uses different key derivation (HKDF vs PRF)
- New cipher suites (ChaCha20-Poly1305, AES-CCM) not supported
- Kernel patches exist but not in mainline (requires custom kernel build)

**Performance Bottlenecks:**
- 80% CPU utilization for crypto operations (OpenSSL in user space)
- 50K requests/second maximum throughput
- 390 μs average latency per request
- Context switches + memcpy dominate at high load

### Two Solution Approaches

**Approach 1: Avoid Decryption Entirely (Passthrough)**
- If backend supports TLS, why decrypt at loxilb?
- Forward encrypted bytes in kernel space (eBPF sockmap redirect)
- **Trade-off:** No HTTP inspection, pure L4 forwarding
- **Gain:** 78x latency reduction

**Approach 2: Optimize Decryption Path (Termination)**
- If loxilb must decrypt (WAF, legacy HTTP backends), reduce overhead
- Use io_uring zero-copy I/O and record batching
- **Trade-off:** Still decrypts, but more efficiently
- **Gain:** 2x throughput improvement

---

## Solution Architecture

### Two Separate Features (Mutually Exclusive)

```
┌─────────────────────────────────────────────────────────────┐
│           TLS 1.3 Acceleration Strategy                     │
├─────────────────────────────────────────────────────────────┤
│                                                             │
│  Feature 1: TLS PASSTHROUGH (No Decryption)                 │
│  ┌───────────────────────────────────────────────┐          │
│  │  CLIENT ══[Encrypted TLS]══> loxilb           │          │
│  │           (eBPF kernel redirect)              │          │
│  │                   ══> BACKEND (TLS endpoint)  │          │
│  │                                               │          │
│  │  - NO SSL_accept/SSL_connect at loxilb        │          │
│  │  - NO certificate verification at loxilb      │          │
│  │  - Backend handles ALL TLS (including mTLS)   │          │
│  │  - Pure L4 forwarding (sockmap redirect)      │          │
│  └───────────────────────────────────────────────┘          │
│                                                             │
│  Feature 2: TLS TERMINATION (Full Decryption)               │
│  ┌───────────────────────────────────────────────┐          │
│  │  CLIENT ──[TLS]──> loxilb ──[HTTP]──> BACKEND │          │
│  │          (decrypt)    ↓       (plaintext)     │          │
│  │                 SSL_accept()                  │          │
│  │                 verify_client_cert()          │          │
│  │                 HTTP inspection               │          │
│  │                                               │          │
│  │  - Full TLS termination at loxilb             │          │
│  │  - Optional mTLS verification at loxilb       │          │
│  │  - Certificate forwarding via HTTP headers    │          │
│  │  - Optimized with io_uring + batching         │          │
│  └───────────────────────────────────────────────┘          │
│                                                             │
└─────────────────────────────────────────────────────────────┘
```

---

## Implementation Phases

### Phase 2A: TLS Passthrough (Week 1, 5 days)

**Goal:** Pure L4 forwarding without TLS decryption

**Architecture:**

```
CLIENT ══[Encrypted TLS 1.3]══> loxilb ══[eBPF sockmap]══> BACKEND
                                   ↑
                            No decryption!
                            SNI inspection only
                            (SNI is plaintext in ClientHello)
```

**Key Implementation Points:**

1. **NO SSL_accept()** - loxilb does not participate in TLS handshake
2. **NO certificate verification** - backend handles all client cert validation
3. **SNI-based routing** - Extract SNI from plaintext ClientHello packet
4. **eBPF sk_skb redirect** - Forward encrypted application data in kernel
5. **Connection tracking** - Map client socket → backend socket

**Performance Target:**
- 78x latency reduction (390 μs → 5 μs)
- 10x throughput improvement
- 81% CPU reduction

**When to Use:**
- ✅ Backend supports TLS 1.3 natively
- ✅ No HTTP inspection required
- ✅ Backend handles mTLS if needed
- ✅ Pure transit/forwarding scenario

**When NOT to Use:**
- ❌ Need WAF or content filtering
- ❌ Backend is HTTP-only
- ❌ Need to verify client certificates at loxilb
- ❌ Need to inject HTTP headers

**Deliverables:**
- `llb_kern_tls13_passthrough.c` - eBPF sockmap redirect program
- `sockproxy_tls_passthrough.c` - SNI extraction and routing
- Integration test suite

---

### Phase 2A: io_uring Integration (Week 2, 5 days)

**Goal:** Zero-copy I/O for TLS termination scenarios

**Architecture:**

```
CLIENT ──[TLS]──> loxilb ──[HTTP]──> BACKEND
        (decrypt)   ↓      (plaintext)
                io_uring
              (zero-copy)
```

**Key Implementation Points:**

1. **io_uring buffer pool** - Shared memory region (no memcpy)
2. **SSL_accept() with io_uring** - Decrypt into shared buffers
3. **Optional mTLS** - Client certificate verification at loxilb
4. **Certificate forwarding** - Add X-Forwarded-Client-Cert header

**Performance Target:**
- 2x throughput improvement
- 50% memcpy reduction
- 25% CPU reduction (compared to baseline termination)

**When to Use:**
- ✅ Need TLS termination at loxilb
- ✅ HTTP inspection required (WAF, filtering)
- ✅ Legacy HTTP-only backends
- ✅ Need mTLS verification at load balancer

**Deliverables:**
- `sockproxy_uring.c` - io_uring event loop
- `sockproxy_tls_termination.c` - TLS termination + mTLS
- Certificate forwarding implementation

---

### Phase 2B: Advanced Optimization (4 weeks)

**Priority 3: TLS Record Batching (Termination Mode Only)**

**Concept:** Aggregate small TLS records to reduce context switches.

```
Per-record processing:
1000 requests = 1000 decrypt operations = 2000 context switches

Batched processing:
1000 requests = 63 batches = 126 context switches (94% reduction!)
```

**Applies to:** TLS Termination mode only (passthrough doesn't decrypt)

**Performance Gain:**
- 15x throughput improvement
- 94% fewer context switches
- +100 μs latency (batching window trade-off)

**Deliverables:**
- Batch aggregation logic
- Adaptive batching algorithm
- Load-aware batch sizing

---

## Feature Comparison Matrix

| Aspect | TLS Passthrough | TLS Termination |
|--------|----------------|-----------------|
| **Decryption** | ❌ None (forwards encrypted) | ✅ Full (OpenSSL) |
| **Backend TLS** | ✅ Required | ❌ Optional (can be HTTP) |
| **loxilb Certificates** | ❌ None needed | ✅ Required (server cert + key) |
| **Client mTLS** | ✅ End-to-end (backend verifies) | ✅ loxilb verifies (optional) |
| **HTTP Inspection** | ❌ Not possible (encrypted) | ✅ Full access to plaintext |
| **SNI Routing** | ✅ Yes (SNI in plaintext) | ✅ Yes (after decryption) |
| **Session Affinity** | 5-tuple or source IP only | Cookie, header, or 5-tuple |
| **Latency** | ~5 μs (78x faster) | ~360 μs (1.1x faster) |
| **Throughput** | 500K req/s | 100K req/s |
| **CPU Usage** | 15% | 60% |
| **Use Cases** | HTTPS APIs, gRPC/TLS | WAF, legacy HTTP, inspection |

---

## Certificate Deployment by Mode

### Mode 1: TLS Passthrough (NO Certificates at loxilb)

**Architecture: Transparent L4 Proxy**

```
CLIENT ══[End-to-End TLS Session]══════════════> BACKEND
         │                            │             │
    client cert                   (no decrypt)  server cert
    (for mTLS)                                   + CA (for mTLS)
```

**Certificate Locations:**

**Backend Server (Required):**
```bash
/etc/ssl/backend/
├── server.crt        # Backend's TLS certificate
├── server.key        # Backend's private key
└── ca.crt            # CA to verify client certs (mTLS only)
```

**Client (For mTLS):**
```bash
/etc/ssl/client/
├── client.crt        # Client certificate (mTLS only)
└── client.key        # Client private key (mTLS only)
```

**loxilb (NO CERTIFICATES):**
```bash
/etc/loxilb/
└── config.yaml       # Only load balancer config, NO certs!
```

**Configuration Example:**
```yaml
# loxilb config for passthrough - NO certificate paths!
load_balancers:
  - vip: "10.0.0.100:443"
    protocol: tcp
    mode: passthrough              # ← Key: passthrough mode
    backends:
      - "10.0.1.10:8443"           # Backend handles TLS
      - "10.0.1.11:8443"
```

**Why No Certificates?**
- loxilb forwards encrypted bytes without decryption
- TLS handshake goes directly to backend
- Backend verifies client certificates (if mTLS)
- loxilb cannot and does not need to decrypt

---

### Mode 2: TLS Termination (Certificates Required at loxilb)

**Architecture: L7 Proxy with Decryption**

```
CLIENT ──[TLS Session]──> loxilb ──[HTTP/TLS]──> BACKEND
         │                   ↓                       │
    client cert          decrypt &              (optional
    (for mTLS)           verify certs            backend TLS)
```

**Certificate Locations:**

**loxilb (Required):**
```bash
/etc/loxilb/certs/
├── server.crt            # loxilb's server certificate
├── server.key            # loxilb's private key
└── client_ca.crt         # CA to verify client certs (mTLS only)
```

**Backend Server (Optional TLS):**
```bash
/etc/ssl/backend/
├── server.crt            # Backend cert (if loxilb→backend uses TLS)
└── server.key            # Backend key
```

**Client (For mTLS):**
```bash
/etc/ssl/client/
├── client.crt            # Client certificate (mTLS only)
└── client.key            # Client private key (mTLS only)
```

**Configuration Example:**
```yaml
# loxilb config for termination - certificates required!
load_balancers:
  - vip: "10.0.0.100:443"
    protocol: https
    mode: termination            # ← Key: termination mode
    tls:
      certPath: "/etc/loxilb/certs/server.crt"
      keyPath: "/etc/loxilb/certs/server.key"
      clientCA: "/etc/loxilb/certs/client_ca.crt"  # For mTLS
      verifyClient: "required"   # Or "optional" / "none"
      forwardClientCert: true    # Add X-Forwarded-Client-Cert header
    backends:
      - "10.0.1.10:8080"         # HTTP backend
      - "10.0.1.11:8080"
```

**Certificate Usage:**
- loxilb decrypts client TLS using its server certificate
- loxilb verifies client certificates (if mTLS enabled)
- loxilb forwards plaintext HTTP to backends
- loxilb can add client cert info to HTTP headers

---

### Certificate Rotation Impact

| Certificate | Passthrough Mode | Termination Mode |
|------------|------------------|------------------|
| **Backend cert rotation** | No downtime (rolling restart backends) | No downtime (loxilb unaffected) |
| **Client cert rotation** | No downtime (backend verifies) | No downtime (update client_ca.crt) |
| **loxilb cert rotation** | N/A (no certificates) | Brief downtime (restart loxilb) |

---
cert, _ := tls.LoadX509KeyPair("/etc/ssl/backend/server.crt", "/etc/ssl/backend/server.key")
cfg := &tls.Config{
    Certificates: []tls.Certificate{cert},
}
listener, _ := tls.Listen("tcp", ":8443", cfg)
```

#### 2. Backend (mTLS)
```bash
# Backend server certificate + CA deployment
/etc/ssl/backend/
├── server.crt        # Server certificate
├── server.key        # Server private key
└── ca.crt            # CA certificate to verify client certificates
```

**Backend mTLS configuration:**
```go
// Load server certificate
cert, _ := tls.LoadX509KeyPair("/etc/ssl/backend/server.crt", "/etc/ssl/backend/server.key")

// Load CA to verify clients
caCert, _ := ioutil.ReadFile("/etc/ssl/backend/ca.crt")
caCertPool := x509.NewCertPool()
caCertPool.AppendCertsFromPEM(caCert)

cfg := &tls.Config{
    Certificates: []tls.Certificate{cert},
    ClientAuth:   tls.RequireAndVerifyClientCert,  // Require mTLS
    ClientCAs:    caCertPool,                      // Verify client certs
}
listener, _ := tls.Listen("tcp", ":8443", cfg)
```

#### 3. Client (Regular TLS)
```bash
# No client certificate needed
# Uses system CA bundle to verify server
```

**Client TLS configuration:**
```go
cfg := &tls.Config{}
conn, _ := tls.Dial("tcp", "loxilb-vip:443", cfg)
```

#### 4. Client (mTLS)
```bash
# Client certificate deployment
/etc/ssl/client/
├── client.crt        # Client certificate
├── client.key        # Client private key
└── ca.crt            # CA certificate to verify server (optional)
```

**Client mTLS configuration:**
```go
clientCert, _ := tls.LoadX509KeyPair("/etc/ssl/client/client.crt", "/etc/ssl/client/client.key")

cfg := &tls.Config{
    Certificates: []tls.Certificate{clientCert},  // Present client cert
}
conn, _ := tls.Dial("tcp", "loxilb-vip:443", cfg)
```

#### 5. loxilb (Both TLS and mTLS)
```bash
# loxilb deployment - NO CERTIFICATES NEEDED!
/etc/loxilb/
└── config.yaml       # Load balancer configuration only
```

**loxilb configuration (certificate-free):**
```yaml
load_balancers:
  - vip: "10.0.0.100:443"
    protocol: tcp
    backends:
      - "10.0.1.10:8443"
      - "10.0.1.11:8443"
      - "10.0.1.12:8443"
    # No TLS config - transparent passthrough!
```

### Why loxilb Needs No Certificates

**TLS Passthrough = Layer 4 Transparent Proxy:**
1. **TLS handshake messages** are forwarded as opaque bytes
2. **Certificate verification** happens at the endpoints (client ↔ backend)
3. **BPF sk_skb redirect** copies encrypted data without decryption
4. **No man-in-the-middle** by design - loxilb cannot see plaintext

**Packet flow in passthrough mode:**
```
Client                loxilb               Backend
   │                    │                     │
   ├─ClientHello────────┼────────────────────→│ (opaque bytes)
   │←───────────────────┼────ServerHello──────┤ (opaque bytes)
   │←───────────────────┼────Certificate──────┤ (backend's cert)
   │←───────────────────┼──CertificateReq─────┤ (for mTLS)
   │                    │                     │
   ├─Certificate────────┼────────────────────→│ (client's cert, mTLS only)
   ├─ClientKeyExchange──┼────────────────────→│ (opaque bytes)
   │                    │                     │
   ├─[App Data]─────────┼────────────────────→│ (encrypted)
   │          ▲         │                     │
   │          └─── BPF sk_skb redirect ───────┘
```

**loxilb never:**
- Decrypts traffic
- Verifies certificates
- Participates in the TLS/mTLS handshake
- Needs its own certificate or private key

### Certificate Rotation Impact

| Certificate Type | Rotation Impact on loxilb | Downtime Required? |
|------------------|---------------------------|---------------------|
| Backend server cert | **None** - loxilb unaffected | No (rolling restart backends) |
| Client cert (mTLS) | **None** - loxilb unaffected | No (update clients independently) |
| loxilb cert | **N/A** - loxilb has no certificates! | N/A |

**Multi-tenant support:**
- Different backends can use different certificates ✅
- Different clients can use different certificates (mTLS) ✅
- loxilb routes based on Layer 4 (IP/port), not Layer 7 (SNI) ✅

---

## TLS Passthrough vs Pure eBPF L4 NAT: Critical Differences

### Why Use sockproxy.c Instead of Pure eBPF Packet Forwarding?

loxilb has **two load balancing architectures** with fundamentally different trade-offs:

#### Architecture 1: Pure eBPF L4 NAT (llb_kern_natlbfwd.c)

**Model: Transparent Packet Forwarding (Single TCP Connection)**

```
Client ←─────[Single TCP Connection]─────→ Backend
         │                          │
         └── loxilb (packet rewrite) ──┘
```

**Characteristics:**
- ✅ **Ultra-fast** (~1 μs latency in kernel eBPF)
- ✅ **Minimal memory** (stateless per packet)
- ✅ **Pure L4** (IP + port rewriting only)
- ❌ **No connection awareness** (just rewrites packets)
- ❌ **No TLS visibility** (encrypted packets are opaque)
- ❌ **Hard failures** (backend down = RST to client)

**Use cases:** DNS, simple HTTP (port 80), database replication, UDP services

---

#### Architecture 2: sockproxy.c Passthrough (This Design)

**Model: Full TCP Proxy with eBPF Acceleration**

```
Client ←──[TCP #1]──→ loxilb ←──[TCP #2]──→ Backend
           (separate     (proxy)      (separate
           handshake)                handshake)
```

**Characteristics:**
- ✅ **TLS handshake awareness** (parse ClientHello, detect TLS 1.3)
- ✅ **Graceful error handling** (backend down = proper connection closure)
- ✅ **Connection-level metrics** (latency, throughput per connection)
- ✅ **Backend health visibility** (detect failures before forwarding)
- ✅ **eBPF accelerated data path** (sockmap redirect after handshake)
- ❌ **Slightly slower** (~5 μs vs ~1 μs for initial setup)

**Use cases:** HTTPS APIs, gRPC/TLS, WebSocket/TLS, any TLS 1.3 service

---

### Session Affinity Limitations in Passthrough Mode

**CRITICAL: TLS passthrough is pure L4 load balancing!**

**✅ What works:**
- **5-tuple hash**: `hash(src_ip, src_port, dst_ip, dst_port, proto) % backends`
- **Source IP hash**: `hash(src_ip) % backends`
- **Connection persistence**: Same TCP connection → same backend (automatic)

**❌ What doesn't work (encrypted!):**
- **Session tickets**: Issued by backend, encrypted, loxilb can't see
- **Cookies**: In encrypted HTTP headers
- **HTTP headers**: All encrypted in TLS application data

---
└─────────┘                  └──────────────┘                  └─────────┘
     │                            │                                  │
     │ === CONNECTION #1 ===      │                                  │
     │ 1. TCP SYN                 │                                  │
     │ dst: 20.0.0.100:443        │                                  │
     ├───────────────────────────>│                                  │
     │                            │ User space:                      │
     │                            │ - accept() creates fd1           │
     │                            │ - Allocate proxy_fd_ent_t        │
     │                            │ - Register with notify_start()   │
     │ 2. SYN-ACK                 │                                  │
     │<───────────────────────────┤                                  │
     │ 3. ACK                     │                                  │
     ├───────────────────────────>│                                  │
     │                            │                                  │
     │                            │ === CONNECTION #2 ===            │
     │                            │ 4. Select backend (algorithm)    │
     │                            │ 5. connect() to 10.0.1.10:8443   │
     │                            │    Creates fd2                   │
     │                            ├─────────────────────────────────>│
     │                            │                                  │
     │                            │ 6. SYN-ACK from backend          │
     │                            │<─────────────────────────────────┤
     │                            │    fd2 connected                 │
     │                            │                                  │
     │ 7. TLS ClientHello         │                                  │
     ├───────────────────────────>│ recv(fd1, buf, 4096)             │
     │                            │ ↓                                │
     │                            │ PARSE TLS RECORD:                │
     │                            │ - Content Type: 0x16 (handshake) │
     │                            │ - TLS Version: 0x0303            │
     │                            │ - Length: 300 bytes              │
     │                            │ ↓                                │
     │                            │ PARSE ClientHello:               │
     │                            │ - Client Random: [32 bytes]      │
     │                            │ - Cipher Suites: [...]           │
     │                            │ - Extensions:                    │
     │                            │   * SNI: "api.example.com"       │
     │                            │   * ALPN: ["h2", "http/1.1"]     │
     │                            │   * Supported Groups: [x25519]   │
     │                            │ ↓                                │
     │                            │ DECISION LOGIC:                  │
     │                            │ - TLS 1.3 detected: YES          │
     │                            │ - Backend supports TLS 1.3: YES  │
     │                            │ - Can enable passthrough: YES    │
     │                            │ - Store SNI for routing          │
     │                            │ - Log connection metadata        │
     │                            │ ↓                                │
     │                            │ send(fd2, buf, 300)              │
     │                            ├─────────────────────────────────>│
     │                            │ 8. ClientHello forwarded         │
     │                            │                                  │
     │                            │ 9. ServerHello + Cert            │
     │                            │<─────────────────────────────────┤
     │                            │ recv(fd2)                        │
     │                            │ PARSE ServerHello                │
     │                            │ - TLS 1.3 confirmed              │
     │                            │ - Cipher: TLS_AES_128_GCM_SHA256 │
     │ 10. ServerHello + Cert     │ send(fd1)                        │
     │<───────────────────────────┤                                  │
     │                            │                                  │
     │ 11. Handshake complete     │                                  │
     │ ← ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─│─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─>│
     │                            │                                  │
     │                            │ ENABLE BPF FAST PATH:            │
     │                            │ - bpf_map_update(sockmap)        │
     │                            │ - fd1 ↔ fd2 linked               │
     │                            │ - Future encrypted data          │
     │                            │   goes through kernel            │
```

**Total latency: ~5 μs (user space processing + context switches)**
**Memory usage: Connection state (~2KB per connection)**

#### Scenario 2: Backend Server Failure During Active Connection

**eBPF L4 NAT - Hard Failure:**

```
Client uploading 10MB file:
   │
   ├─ HTTP POST /upload (chunk 1)
   │  eBPF forwards packet → Backend
   │
   ├─ HTTP POST (chunk 2)
   │  eBPF forwards packet → Backend
   │
   ├─ HTTP POST (chunk 3)
   │  eBPF forwards packet → Backend receives
   │
   │  [BACKEND PROCESS CRASHES]
   │
   ├─ HTTP POST (chunk 4)
   │  eBPF forwards packet → Backend
   │  Kernel: No socket listening
   │  Kernel: Sends TCP RST
   │
   │<─ TCP RST packet
   │  eBPF forwards RST (doesn't know what it means)
   │
   Client: Connection reset by peer
   Client: Loses entire 10MB upload
   Client: No indication it was backend failure
   
Metrics:
   - loxilb: Packet forwarded successfully (from its view)
   - Backend: No error logged (process dead)
   - Client: Generic connection error
   - Observability: NONE
```

**sockproxy.c - Graceful Handling:**

```
Client uploading 10MB file:
   │
   ├─ HTTP POST /upload (chunk 1)
   │  sockproxy.c: recv(fd1) → send(fd2)
   │  Backend: Receives chunk 1
   │
   ├─ HTTP POST (chunk 2)
   │  sockproxy.c: recv(fd1) → send(fd2)
   │  Backend: Receives chunk 2
   │
   ├─ HTTP POST (chunk 3)
   │  sockproxy.c: recv(fd1) → send(fd2)
   │  Backend: Receives chunk 3
   │
   │  [BACKEND PROCESS CRASHES]
   │
   ├─ HTTP POST (chunk 4)
   │  sockproxy.c: recv(fd1) → 4KB data
   │  sockproxy.c: send(fd2) → returns -1
   │  sockproxy.c: errno = EPIPE (broken pipe)
   │
   │  DETECTION LOGIC:
   │  - Detect backend failure in user space
   │  - Log: "Backend 10.0.1.10:8443 connection lost"
   │  - Increment metric: backend_failures_total++
   │  - Check: Can retry with different backend?
   │
   │  GRACEFUL CLOSURE:
   │  - Construct TLS alert (close_notify)
   │  - send(fd1, alert, 7 bytes)
   │
   │<─ TLS alert (close_notify)
   │  Client: TLS connection closed gracefully
   │  Client: Application sees TLS error (not network error)
   │
   │  RETRY LOGIC (if configured):
   │  - Select healthy backend: 10.0.1.11:8443
   │  - Can't resume upload (TLS session lost)
   │  - But client knows to retry from start
   
Metrics:
   - loxilb: backend_failures_total = 1
   - loxilb: Logs backend IP, error type, timestamp
   - Client: Sees TLS closure (knows it wasn't client network)
   - Observability: FULL (connection ID, duration, bytes transferred)
```

#### Scenario 3: WebSocket over TLS (wss://)

**eBPF L4 NAT - Protocol Blind:**

```
1. Client initiates WebSocket upgrade:
   GET /chat HTTP/1.1
   Upgrade: websocket
   Connection: Upgrade
   
   eBPF: Forwards encrypted packet (doesn't parse HTTP)
   Backend: Accepts upgrade
   
2. Backend responds:
   HTTP/1.1 101 Switching Protocols
   Upgrade: websocket
   
   eBPF: Forwards encrypted packet
   Client: WebSocket connection established
   
3. WebSocket frames start:
   Client sends: "Hello"
   eBPF: Forwards packet
   Backend sends: "World"
   eBPF: Forwards packet
   
4. Backend dies unexpectedly:
   Client sends: "Are you there?"
   eBPF: Forwards → Backend (dead)
   Kernel: RST packet
   eBPF: Forwards RST
   Client: SUDDEN DISCONNECT
   
   Client application:
   - WebSocket.onclose() fires
   - closeCode: 1006 (abnormal closure)
   - No way to know if it was backend or network
   - Application can't distinguish failure types
```

**sockproxy.c - Protocol Aware:**

```
1. Client initiates WebSocket upgrade:
   GET /chat HTTP/1.1
   Upgrade: websocket
   
   sockproxy.c: recv(fd1) in user space
   sockproxy.c: DETECTS "Upgrade: websocket"
   sockproxy.c: Flags connection: type = WEBSOCKET
   sockproxy.c: Logs: "WebSocket upgrade requested"
   sockproxy.c: send(fd2) to backend
   
2. Backend responds:
   HTTP/1.1 101 Switching Protocols
   
   sockproxy.c: recv(fd2)
   sockproxy.c: CONFIRMS upgrade successful
   sockproxy.c: Updates state: websocket_active = true
   sockproxy.c: Increments: websocket_connections_total++
   
3. Enable fast path:
   sockproxy.c: bpf_map_update(sockmap, fd1, fd2)
   sockproxy.c: WebSocket frames now via kernel
   
4. Backend dies unexpectedly:
   sockproxy.c: notify_start() detects fd2 closed
   sockproxy.c: KNOWS it's WebSocket connection
   
   GRACEFUL HANDLING:
   - Construct WebSocket close frame:
     Opcode: 0x8 (close)
     Payload: "Backend unavailable"
   - Encrypt close frame (TLS)
   - send(fd1, encrypted_close_frame)
   
   Client:
   - WebSocket.onclose() fires
   - closeCode: 1011 (server error)
   - reason: "Backend unavailable"
   - Application KNOWS it was backend failure
   - Can display: "Service temporarily down, retrying..."
   
   Metrics:
   - websocket_backend_failures_total = 1
   - Log: Connection ID, duration, messages sent/received
```

#### Scenario 4: gRPC Health Checks

**eBPF L4 NAT - Limited Visibility:**

```
Health Check Implementation:

Option 1: TCP health check (inadequate)
   loxilb → Backend: TCP SYN to port 50051
   Backend → loxilb: SYN-ACK
   loxilb: "Backend healthy"
   
   PROBLEM:
   - Port open != gRPC service functional
   - Backend process might be stuck/deadlocked
   - gRPC service might be rejecting requests
   - No way to verify actual gRPC functionality

Option 2: No health checks (dangerous)
   eBPF: Forwards all packets
   
   PROBLEM:
   - Client sends gRPC request
   - Backend stuck (doesn't respond)
   - Client waits... 30 seconds timeout
   - Poor user experience
   - No early detection
```

**sockproxy.c - Application-Level Health:**

```
Health Check Implementation:

1. Periodic health check (every 10 seconds):
   
   sockproxy.c: Open connection to backend
   fd = connect(backend_ip, 50051)
   
2. TLS handshake:
   sockproxy.c: SSL_connect(fd)
   
   CHECK 1: TLS handshake success?
   - NO: Mark backend unhealthy (cert expired?)
   - YES: Continue to step 3
   
3. Send gRPC health check request:
   
   // Standard gRPC health check protocol
   send_grpc_health_check(fd) {
       path: "/grpc.health.v1.Health/Check"
       content-type: "application/grpc"
       body: {} // Empty request
   }
   
4. Wait for response (timeout: 5 seconds):
   
   response = recv_with_timeout(fd, 5s)
   
   CHECK 2: Response received?
   - NO: Mark backend unhealthy (stuck?)
   - YES: Parse response
   
5. Parse gRPC response:
   
   parse_grpc_response(response) {
       status: SERVING | NOT_SERVING
   }
   
   CHECK 3: Status == SERVING?
   - NO: Mark backend unhealthy
   - YES: Mark backend healthy
   
6. Update backend state:
   
   if (all_checks_passed) {
       backend.healthy = true
       backend.consecutive_failures = 0
       log: "Backend 10.0.1.10:8443 healthy"
   } else {
       backend.healthy = false
       backend.consecutive_failures++
       log: "Backend unhealthy: " + failure_reason
       
       if (consecutive_failures >= 3) {
           remove_backend_from_pool()
           alert: "Backend persistently unhealthy"
       }
   }

RESULT:
- Clients NEVER forwarded to unhealthy backends
- Early detection of backend issues
- Detailed failure reasons (TLS? gRPC? Timeout?)
- Automatic recovery when backend recovers
```

#### Scenario 5: TLS Version Mismatch

**eBPF L4 NAT - Blind Failure:**

```
Client: Supports TLS 1.3 only
Backend: Supports TLS 1.2 only

1. Client → Backend: ClientHello (TLS 1.3)
   eBPF: Forwards packet (doesn't look inside)
   
2. Backend → Client: Alert (protocol_version)
   Backend: Rejects TLS 1.3
   eBPF: Forwards alert packet
   
3. Client: Connection failed
   Error: "protocol version not supported"
   
Observability:
   - loxilb: Knows nothing
   - No logs generated
   - No metrics updated
   - Cannot diagnose issue
   - Cannot route to TLS 1.3-capable backend
   - Admin has to manually check backend configs
```

**sockproxy.c - Version-Aware Routing:**

```
Client: Supports TLS 1.3 only
Backend Pool:
   - 10.0.1.10:8443 (TLS 1.2 only)
   - 10.0.1.11:8443 (TLS 1.3 capable)
   - 10.0.1.12:8443 (TLS 1.3 capable)

1. Client → loxilb: ClientHello (TLS 1.3)
   
   sockproxy.c: recv(fd1)
   sockproxy.c: PARSE ClientHello
   sockproxy.c: Detect: TLS 1.3 in client_version
   sockproxy.c: Log: "Client requires TLS 1.3"
   
2. Backend selection:
   
   sockproxy.c: Select backend from pool
   sockproxy.c: Try backend 10.0.1.10 first (RR algorithm)
   
3. loxilb → Backend: Connect and handshake
   
   sockproxy.c: SSL_connect(fd2) with TLS 1.3
   sockproxy.c: SSL_ERROR_PROTOCOL_VERSION returned
   
   DETECTION:
   - Backend doesn't support TLS 1.3
   - Log: "Backend 10.0.1.10 TLS version mismatch"
   - Increment: tls_version_mismatches_total++
   
4. INTELLIGENT FALLBACK:
   
   sockproxy.c: Mark backend as "TLS 1.2 only"
   sockproxy.c: Try next backend: 10.0.1.11
   sockproxy.c: SSL_connect(fd2) → SUCCESS
   sockproxy.c: TLS 1.3 handshake completes
   
5. Forward to client:
   
   sockproxy.c: Connection established
   sockproxy.c: Client gets TLS 1.3 connection
   sockproxy.c: Transparent to client (retry succeeded)
   
Observability:
   - Metric: tls_version_mismatches_total = 1
   - Log: "Backend 10.0.1.10 doesn't support TLS 1.3"
   - Log: "Retried with backend 10.0.1.11 - success"
   - Admin can see which backends need upgrade
   - Future connections skip TLS 1.2-only backends
```

### Key Limitations Summary

| Limitation | eBPF L4 NAT Impact | sockproxy.c Solution |
|------------|-------------------|----------------------|
| **No TLS parsing** | Can't detect TLS version | Parse ClientHello, detect version |
| **No protocol awareness** | Can't distinguish HTTP/gRPC/WebSocket | Parse upgrade headers, track protocol |
| **No graceful failures** | Hard RST to clients | TLS close_notify, proper cleanup |
| **No health verification** | TCP port check only | Application-level gRPC/HTTP checks |
| **No error attribution** | All errors look the same | Detailed error types and logging |
| **No connection tracking** | Can't measure connection lifetime | Full lifecycle tracking |
| **No SNI routing** | Single VIP = single backend pool | Parse SNI, route by hostname |
| **No retry logic** | Forward once, fail hard | Intelligent retry with healthy backends |

### Performance vs Observability Trade-off

```
┌─────────────────────────────────────────────────────────┐
│                   Latency Spectrum                      │
├─────────────────────────────────────────────────────────┤
│                                                         │
│  eBPF L4 NAT        sockproxy.c         TLS Termination │ 
│   (~1 μs)            (~5 μs)              (~390 μs)     │
│     │                  │                      │         │
│     ├─ Fastest         ├─ Balanced            ├─ Full   │
│     ├─ No visibility   ├─ Good visibility     │  L7     │
│     ├─ Hard failures   ├─ Graceful failures   │  features│
│     └─ Packet counters └─ Connection metrics  └─ Everything│
│                                                         │
│  Use for:            Use for:              Use for:     │
│  - DNS               - HTTPS APIs          - WAF        │
│  - Plain HTTP        - gRPC/TLS            - L7 routing │
│  - UDP services      - WebSocket/TLS       - Content    │
│  - Simple TCP        - TLS 1.3 services    │  inspection│
└─────────────────────────────────────────────────────────┘
```

**Recommendation:** For TLS services, the 4 μs extra latency of sockproxy.c TLS passthrough is worth the operational benefits: graceful error handling, connection metrics, backend health visibility, and protocol awareness. This is still **78x faster** than TLS termination while providing critical observability.

---

## mTLS Fast Path Security Model

**Critical Design Principle:** mTLS verification ALWAYS happens in user space (OpenSSL). BPF fast path is ONLY enabled AFTER successful verification.

### Verification Flow

```
1. Initial Connection (User Space - sockproxy.c):
   ┌─────────────────────────────────────────────────────┐
   │ SSL_accept() → verify_client_cert_callback()        │
   │   - Check certificate chain validity                │
   │   - Verify CN pattern (if required)                 │
   │   - Rate limit check (prevent DoS)                  │
   │   - Store verification result in pfe->ssl_mtls_verified │
   └─────────────────────────────────────────────────────┘
                        ↓
   ┌─────────────────────────────────────────────────────┐
   │ Backend TLS handshake (proxy_ssl_connect)           │
   │   - Verify backend certificate                      │
   │   - Establish TLS 1.3 session                       │
   └─────────────────────────────────────────────────────┘
                        ↓
   ┌─────────────────────────────────────────────────────┐
   │ Check passthrough eligibility:                      │
   │   ✓ Client cert verified (mtls_verified == 1)       │
   │   ✓ Backend is HTTPS (ssl_epctx != NULL)            │
   │   ✓ TLS 1.3 on both sides                           │
   └─────────────────────────────────────────────────────┘
                        ↓
   ┌─────────────────────────────────────────────────────┐
   │ Enable BPF fast path:                               │
   │   1. Store session ticket in BPF map                │
   │      (includes client_cert_verified flag)           │
   │   2. Memory barrier (__sync_synchronize)            │
   │   3. Register sockets to sockmap                    │
   └─────────────────────────────────────────────────────┘

2. Session Resumption (Periodic Re-validation):
   ┌─────────────────────────────────────────────────────┐
   │ Check session ticket expiry (every 5 minutes):      │
   │   - Look up ticket in BPF map                       │
   │   - If expired: Force new TLS handshake             │
   │   - Re-verify client certificate                    │
   │   - Update ticket timestamp                         │
   └─────────────────────────────────────────────────────┘

3. Certificate Revocation (Admin Action):
   ┌─────────────────────────────────────────────────────┐
   │ API: POST /api/v1/mtls/revoke/{cn}                  │
   │   - Delete all tickets for this CN from BPF map     │
   │   - Force client reconnection (close sockets)       │
   │   - New connection will fail cert verification      │
   └─────────────────────────────────────────────────────┘
```

### Security Guarantees

| Property | Enforcement | Notes |
|----------|------------|-------|
| Certificate validation | OpenSSL (user space) | 100% coverage, no bypasses |
| CN pattern matching | User space callback | Regex match before fast path |
| Chain verification | OpenSSL X509_verify_cert() | Full chain to CA root |
| Session expiry | BPF map TTL + periodic check | Max 5 minutes stale |
| Revocation | BPF map delete + socket close | Immediate enforcement |
| Rate limiting | User space (10/min per IP) | DoS prevention |

**NO SECURITY COMPROMISE:** BPF fast path ONLY forwards encrypted data AFTER user-space verification completes.

---

## Architecture Diagrams

### TLS Passthrough (HTTPS→HTTPS)

```
┌─────────────────────────────────────────────────────────┐
│                    KERNEL SPACE                         │
├─────────────────────────────────────────────────────────┤
│                                                         │
│  Client Socket ─────[eBPF Sockmap]───── Backend Socket  │
│       │                                         │       │
│       │  sk_skb redirect (encrypted data)       │       │
│       └─────────────────────────────────────────┘       │
│                                                         │
│  No decryption! Zero-copy redirection!                  │
│  Latency: 5 μs (kernel only)                            │
└─────────────────────────────────────────────────────────┘
                         ↕
                (only for handshake)
┌─────────────────────────────────────────────────────────┐
│                    USER SPACE                           │
├─────────────────────────────────────────────────────────┤
│  - TLS 1.3 handshake (OpenSSL)                          │
│  - mTLS certificate verification                        │
│  - Session ticket storage (BPF map)                     │
│  - Enable eBPF fast path after verification             │
└─────────────────────────────────────────────────────────┘
```

### TLS Termination (HTTPS→HTTP)

```
┌─────────────────────────────────────────────────────────┐
│                    KERNEL SPACE                         │
├─────────────────────────────────────────────────────────┤
│                                                         │
│  [Network] → [io_uring buffer pool] ← DMA               │
│              (shared memory region)                     │
│                     ↓                                   │
│              [eBPF parser]                              │
│              - Detect TLS record boundaries             │
│              - Signal user space (CQE)                  │
│                                                         │
└─────────────────────────────────────────────────────────┘
                         ↕ (zero-copy)
┌─────────────────────────────────────────────────────────┐
│                    USER SPACE                           │
├─────────────────────────────────────────────────────────┤
│  io_uring event loop:                                   │
│    while (cqe = io_uring_peek()) {                      │
│      tls_record = cqe->buf; // Already in user space!   │
│      plaintext = openssl_decrypt(tls_record);           │
│      http_parse(plaintext);                             │
│    }                                                    │
│                                                         │
│  Latency: 360 μs (2x memcpy reduction)                  │
└─────────────────────────────────────────────────────────┘
```

---

## Performance Benchmarking Plan

### Test Scenarios

**Scenario 1: TLS Passthrough (HTTPS→HTTPS)**
- Load: 1M requests (1KB payload)
- Measure: Latency (p50, p95, p99), throughput
- Expected: 5 μs latency, 500K req/s

**Scenario 2: TLS Termination (HTTPS→HTTP)**
- Load: 500K requests (2KB payload)
- Measure: CPU usage, memcpy count, context switches
- Expected: 360 μs latency, 100K req/s

**Scenario 3: Record Batching (High Load)**
- Load: 10M small requests (500B payload)
- Measure: Throughput, context switches, batch efficiency
- Expected: 750K req/s, 94% fewer syscalls

**Scenario 4: mTLS + Acceleration (Security)**
- Load: 100K connections (mTLS verification)
- Measure: Verification rate, fast path hit rate
- Expected: 99% fast path after initial handshake

### Metrics Collection

```yaml
metrics:
  latency:
    - tls13_handshake_latency_ms (histogram)
    - tls13_data_latency_us (histogram)
    - io_uring_submit_latency_us (histogram)

  throughput:
    - tls13_requests_per_second (gauge)
    - tls13_bytes_per_second (gauge)
    - ebpf_redirects_per_second (counter)

  efficiency:
    - context_switches_per_request (gauge)
    - memcpy_operations_per_request (gauge)
    - cpu_usage_percent (gauge)

  security:
    - mtls_verification_success_total (counter)
    - mtls_verification_failures_total (counter)
    - session_ticket_reuse_rate (gauge)
```

---

## Connection Lifecycle and Resource Cleanup

**Critical Design Decision:** Use LRU BPF map + explicit cleanup for optimal resource management.

### Cleanup Strategy

| Approach | Trigger | Pros | Cons |
|----------|---------|------|------|
| **LRU Auto-Eviction** | Map overflow | Zero code, race-free | Stale entries persist |
| **Explicit Cleanup** | Connection close | Immediate removal | Race conditions possible |
| **Periodic Expiry** | Timer (5 min) | Bounded staleness | Background thread needed |
| **Hybrid (Recommended)** | All of the above | Best memory + safety | Slight complexity |

**Implementation:**
1. BPF map type: `BPF_MAP_TYPE_LRU_HASH` (100K entries)
2. Cleanup hook: `proxy_release_fd_ctx()` calls `proxy_disable_tls13_passthrough()`
3. Background thread: Removes entries older than 5 minutes
4. Memory overhead: ~17.7 MB max, ~8.8 MB average with cleanup

**Connection close detection:**
- Graceful: `SSL_shutdown()` → `proxy_release_fd_ctx()`
- Abrupt: `close(fd)` → `notify_delete_ent()` → cleanup
- Error: SSL error → `ssl_err=1` → `proxy_release_fd_ctx()`
- Timeout: Idle timer → forced close → cleanup

---

## Risk Assessment

### Technical Risks

**Risk 1: io_uring Kernel Compatibility**
- **Severity**: Medium
- **Impact**: io_uring requires kernel 5.1+
- **Mitigation**: Fallback to traditional epoll for older kernels
- **Probability**: Low (most production systems on 5.x+)

**Risk 2: eBPF Complexity**
- **Severity**: High
- **Impact**: eBPF debugging difficult, kernel panics possible
- **Mitigation**: Extensive testing, eBPF verifier compliance, safe defaults
- **Probability**: Medium

**Risk 3: TLS 1.3 Encrypted Passthrough Edge Cases**
- **Severity**: Medium
- **Impact**: Renegotiation, alerts, certificate updates need user space
- **Mitigation**: Content-type filtering, fallback to user space
- **Probability**: Low (rare in production)

**Risk 4: mTLS Integration Bugs**
- **Severity**: High (security critical)
- **Impact**: Fast path might bypass certificate validation
- **Mitigation**: Comprehensive security testing, formal verification
- **Probability**: Low (strict validation gates)

### Operational Risks

**Risk 5: Performance Regression**
- **Severity**: Medium
- **Impact**: Acceleration might hurt low-load scenarios
- **Mitigation**: Feature flags, adaptive fast path activation
- **Probability**: Low

**Risk 6: Kernel Version Fragmentation**
- **Severity**: Low
- **Impact**: Different kernel versions = different performance
- **Mitigation**: Document kernel requirements, CI testing matrix
- **Probability**: Medium

---

## Success Criteria

### Functional Requirements

- ✅ TLS 1.3 passthrough works for HTTPS→HTTPS
- ✅ io_uring integration works for HTTPS→HTTP
- ✅ mTLS verification 100% coverage (no bypasses)
- ✅ Graceful fallback to user space on errors
- ✅ Session resumption with security validation

### Performance Requirements

- ✅ TLS passthrough: <10 μs latency (p99)
- ✅ TLS termination: <400 μs latency (p99)
- ✅ Throughput: >200K req/s (mixed workload)
- ✅ CPU usage: <30% at 100K req/s
- ✅ Memory overhead: <50MB for acceleration structures

### Security Requirements

- ✅ All connections undergo mTLS verification
- ✅ Session tickets expire after 5 minutes
- ✅ No certificate validation bypasses
- ✅ Audit logs for all fast path activations
- ✅ Security testing passes (fuzzing, penetration)

### Operational Requirements

- ✅ Feature flags for gradual rollout
- ✅ Prometheus metrics for all fast paths
- ✅ Troubleshooting guide for performance issues
- ✅ Kernel compatibility matrix documented
- ✅ Rollback plan for production incidents

---

## Documentation Structure

```
claudedocs/TASK_14_TLS_ACCELERATION/
├── 00_OVERVIEW.md                    (this file)
├── 01_PHASE2A_TLS_PASSTHROUGH.md     (eBPF sockmap + user-space detection)
├── 02_PHASE2A_IO_URING.md            (Zero-copy I/O with notify_* integration)
├── 03_PHASE2B_RECORD_BATCHING.md     (Batch processing - future)
├── 05_PERFORMANCE_BENCHMARKS.md      (Testing specifications)
└── 06_OPERATIONAL_GUIDE.md           (Deployment and monitoring)

Note: kTLS 1.3 backport not pursued (kernel patches unnecessary)
      OpenSSL userspace acceleration sufficient for our workloads
```

---

## Timeline

### Phase 2A: Quick Wins (Weeks 1-2)

**Week 1:**
- Day 1-2: TLS passthrough eBPF program (sk_skb)
- Day 3-4: Session ticket storage (BPF map)
- Day 5: Integration testing

**Week 2:**
- Day 1-3: io_uring buffer pool implementation
- Day 4: Zero-copy integration with OpenSSL
- Day 5: Performance benchmarking

### Phase 2B: Advanced Optimization (Weeks 3-6)

**Week 3-4:**
- Record batching eBPF aggregator
- User-space batch processor
- Adaptive batching algorithm

**Week 5-6:**
- Integration with mTLS verification
- Comprehensive security testing
- Documentation and operational guides

**Note:** Kernel kTLS 1.3 backport not pursued. OpenSSL userspace acceleration sufficient.

---

## Dependencies

### External Dependencies

- **Linux Kernel**: 5.1+ (for io_uring), 4.18+ (for eBPF sockmap)
- **libbpf**: 0.4+ for eBPF program loading
- **OpenSSL**: 1.1.1+ for TLS 1.3 support
- **liburing**: 2.0+ for io_uring API

### Internal Dependencies

- **TASK_13_MTLS**: mTLS implementation (Phase 1-4 complete)
- **sockproxy.c**: Full proxy infrastructure
- **llb_kern_sockmap.c**: Existing eBPF sockmap programs
- **sockproxy_ktls.c**: kTLS integration patterns

### Build System

```makefile
# Enable TLS 1.3 acceleration features
CFLAGS += -DHAVE_TLS13_ACCELERATION
CFLAGS += -DHAVE_IO_URING
LDFLAGS += -luring

# eBPF compilation
BPF_CFLAGS += -DHAVE_TLS13_PASSTHROUGH
```

---

## References

- **TLS 1.3 RFC**: https://datatracker.ietf.org/doc/html/rfc8446
- **io_uring Documentation**: https://kernel.dk/io_uring.pdf
- **eBPF Sockmap**: https://lwn.net/Articles/731133/
- **Kernel kTLS**: https://www.kernel.org/doc/html/latest/networking/tls.html
- **Original mTLS Plan**: `claudedocs/TASK_13_MTLS/00_PRODUCTION_OVERVIEW.md`

---

**Status**: 🟡 Ready for Phase 2A Implementation
**Next Steps**: Begin TLS passthrough eBPF program development (see 01_PHASE2A_TLS_PASSTHROUGH.md)
**Approval Required**: Architecture review, security validation

