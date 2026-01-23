# Phase 2A: TLS 1.3 Passthrough Implementation (Pure L4 Forwarding)

**Duration**: Week 1 (5 days)
**Dependencies**: None
**Mode**: **Pure Passthrough - NO Decryption at loxilb**
**Goal**: 78x latency reduction for HTTPS→HTTPS scenarios

---

## Overview

TLS passthrough enables loxilb to forward encrypted TLS 1.3 traffic directly in kernel space **without any decryption**. loxilb acts as a pure Layer 4 proxy, establishing separate TCP connections to client and backend, then using eBPF sockmap for zero-copy kernel forwarding of encrypted data.

**CRITICAL: NO TLS TERMINATION AT LOXILB**
- loxilb does NOT call SSL_accept() or SSL_connect()
- loxilb does NOT verify any certificates (client or server)
- loxilb does NOT see plaintext data
- Backend handles ALL TLS processing including mTLS if required

### Performance Target

```
Before (user-space proxy):
Client → [User recv 20μs] → [User send 20μs] → Backend
Total: 40 μs latency per packet + context switches

After (eBPF passthrough):
Client → [eBPF sockmap redirect 0.5μs] → Backend
Total: 0.5 μs latency (80x faster!)
```

---

## Architecture

### High-Level Flow (NO DECRYPTION)

```
┌──────────────────────────────────────────────────────────────┐
│                  KERNEL SPACE (eBPF)                         │
├──────────────────────────────────────────────────────────────┤
│                                                              │
│  Client Socket ────[BPF Sockmap]──── Backend Socket          │
│       │                                         │            │
│       │  sk_skb/stream_verdict                 │             │
│       │  (redirect encrypted bytes)            │             │
│       └─────────────────────────────────────────┘            │
│                                                              │
│  BPF Maps:                                                   │
│  - sock_proxy_map: Client fd → Backend fd mapping            │
│  - passthrough_stats: Performance metrics                    │
│                                                              │
└──────────────────────────────────────────────────────────────┘
                         ↕
        (only for connection setup/teardown)
┌──────────────────────────────────────────────────────────────┐
│               USER SPACE (sockproxy.c)                       │
├──────────────────────────────────────────────────────────────┤
│                                                              │
│  1. TCP Connection Setup:                                    │
│     - accept() client connection                             │
│     - connect() to backend                                   │
│     - SNI-based backend selection (optional)                 │
│                                                              │
│  2. Enable eBPF Fast Path:                                   │
│     - Register sockets to BPF sockmap                        │
│     - All subsequent data via kernel!                        │
│                                                              │
│  3. Connection Teardown:                                     │
│     - Detect FIN/RST via event loop                          │
│     - Clean up sockmap entries                               │
│                                                              │
│  NO TLS OPERATIONS: No SSL_accept/SSL_connect/SSL_read!      │
│                                                              │
└──────────────────────────────────────────────────────────────┘
```

### Key Concepts

**What Passthrough Does:**
- ✅ Accept TCP connections from clients
- ✅ Establish TCP connections to backends
- ✅ Extract SNI from ClientHello for routing (SNI is plaintext)
- ✅ Forward encrypted TLS records via eBPF sockmap
- ✅ Track connection state for graceful cleanup

**What Passthrough Does NOT Do:**
- ❌ TLS handshake (no SSL_accept/SSL_connect)
- ❌ Certificate verification (no mTLS verification)
- ❌ Decryption/encryption (no access to plaintext)
- ❌ HTTP inspection (all data is encrypted)

**When Passthrough Works:**
- ✅ HTTPS→HTTPS (backend supports TLS)
- ✅ Client and backend handle TLS end-to-end
- ✅ No HTTP inspection required
- ✅ Backend handles mTLS if needed

**When Passthrough Does NOT Work:**
- ❌ HTTPS→HTTP (must decrypt for backend)
- ❌ Need WAF or content filtering
- ❌ Need to verify client certificates at loxilb
- ❌ Need to inject HTTP headers

---

## Configuration Example

**API Configuration for Passthrough Mode:**

```bash
# Enable passthrough mode for a load balancer
curl -X POST http://localhost:11111/config/loadbalancer \
  -H "Content-Type: application/json" \
  -d '{
    "serviceArguments": {
      "externalIP": "20.20.20.1",
      "port": 443,
      "protocol": "tcp",
      "mode": "passthrough",              # ← Key: passthrough mode
      "sniRouting": [                     # ← Optional SNI-based routing
        {
          "hostname": "api.example.com",
          "backend": "10.0.1.10:8443"
        },
        {
          "hostname": "web.example.com",
          "backend": "10.0.1.20:8443"
        }
      ]
    },
    "endpoints": [
      {
        "endpointIP": "10.0.1.10",
        "targetPort": 8443
      },
      {
        "endpointIP": "10.0.1.20",
        "targetPort": 8443
      }
    ]
  }'
```

**IMPORTANT:** NO certificate configuration needed for passthrough mode!

---

## Security Considerations

**End-to-End Encryption:**
- ✅ TLS session is between client and backend (not terminated at loxilb)
- ✅ loxilb cannot see plaintext data
- ✅ Perfect forward secrecy preserved
- ✅ Backend controls all TLS settings (cipher suites, TLS version, etc.)

**Certificate Management:**
- ✅ Backend handles server certificates
- ✅ Backend handles client certificate verification (mTLS)
- ✅ No certificate deployment needed at loxilb
- ✅ Certificate rotation affects only backends, not loxilb

**Threat Model:**
- loxilb as Layer 4 proxy cannot perform man-in-the-middle attacks
- loxilb cannot decrypt traffic even if compromised
- Backend logs show actual client IP (if configured)

---

**Status**: 🟢 Ready for Implementation
**Estimated Effort**: 5 days
**Risk Level**: Low (simpler than termination, no OpenSSL complexity)
