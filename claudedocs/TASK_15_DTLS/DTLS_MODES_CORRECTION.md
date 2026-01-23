# dTLS Architecture Correction: Proxy vs Transit Modes

**Date:** 2026-01-05  
**Status:** CRITICAL CORRECTION  
**Issue:** Original design mixed proxy and transit modes, had duplicate backend selection

---

## Problem Identified

The original design had **two critical errors**:

1. **Duplicate Backend Selection:**
   - User-space selected backend during handshake
   - eBPF selected backend again during packet forwarding
   - This is inefficient and contradictory!

2. **Missing Transit Mode:**
   - Only designed Proxy mode (LoxiLB terminates dTLS)
   - Forgot Transit mode (LoxiLB just forwards encrypted packets)
   - Transit mode is simpler and more common!

---

## Corrected Architecture: Two Distinct Modes

### Mode A: dTLS Transit (Passthrough) - SIMPLER, MORE COMMON

**Use Case:** Backend handles dTLS termination (LoxiLB just load balances)

```
┌────────────────────────────────────────────────────────────┐
│        MODE A: dTLS TRANSIT (PASSTHROUGH)                  │
│        ✅ No decryption, ✅ No user-space crypto           │
└────────────────────────────────────────────────────────────┘

CLIENT
  │
  ├─ Send dTLS encrypted packet (ClientHello, Application Data)
  │
  ▼
XDP Ingress (eBPF) - llb_kern_entry.c
  ├─ Parse Ethernet/IP/UDP headers
  ├─ Check: is this dTLS? (port 443, content type 0x14-0x17)
  │  └─ YES → mark as dTLS (for monitoring)
  │
  ├─ Lookup NAT rule:
  │  struct dp_nat_key key = {
  │    .daddr = VIP (20.20.20.1),
  │    .dport = 443,
  │    .l4proto = IPPROTO_UDP,
  │  };
  │
  ├─ Select backend: dp_sel_nat_ep(ctx, xf, nat_act)
  │  • Round-Robin, Hash, Least-Conn, etc.
  │  • This is the ONLY backend selection!
  │
  ├─ Perform NAT:
  │  dp_set_udp_dst_ip(ctx, xf, backend_ip);
  │  dp_set_udp_dport(ctx, xf, backend_port);
  │
  ├─ Connection tracking (CT):
  │  dp_do_ct(ctx, xf);  // Remember this flow
  │
  └─ Forward encrypted packet to backend:
     return bpf_redirect(*oif, 0);

BACKEND
  │
  ├─ Receives encrypted dTLS packet
  ├─ dTLS handshake with client (directly, LoxiLB is transparent)
  ├─ Decrypts application data
  └─ Processes request

BACKEND RESPONSE (Return Path)
  │
  ▼
XDP Egress (eBPF)
  ├─ Reverse CT lookup (find original client)
  ├─ SNAT back to VIP:
  │  dp_set_udp_src_ip(ctx, xf, VIP);
  │  dp_set_udp_sport(ctx, xf, 443);
  │
  └─ Send encrypted response to client:
     return bpf_redirect(*client_oif, 0);

CLIENT
  │
  └─ Receives encrypted dTLS response from "VIP" (actually from backend)
```

**Key Points:**
- ✅ **NO user-space crypto worker** - LoxiLB doesn't decrypt
- ✅ **NO AF_XDP** - just regular XDP forwarding
- ✅ **NO OpenSSL** - backend handles all crypto
- ✅ **Backend selection happens ONCE** - in eBPF only
- ✅ **100% reuses existing UDP NAT/LB code**
- ✅ **Performance:** ~1µs latency (same as plain UDP)

**When to Use Transit Mode:**
- Backend servers can handle dTLS (have private keys)
- Want maximum performance (no decryption overhead)
- Need end-to-end encryption (client → backend)
- Simple deployment (LoxiLB just load balances)

**Example Configuration:**
```bash
# Transit mode - just regular UDP load balancing!
loxicmd create lb 20.20.20.1 --udp=443:4433 \
  --endpoints=192.168.1.10:1,192.168.1.11:1 \
  --select=rr \
  --mode=dsr  # or fullnat
  
# Optional: Enable dTLS detection for monitoring
loxicmd set lb 20.20.20.1 --dtls-detect=true
```

---

### Mode B: dTLS Proxy (Terminating) - COMPLEX, LESS COMMON

**Use Case:** LoxiLB terminates dTLS (has private key), backend receives plaintext

```
┌────────────────────────────────────────────────────────────┐
│        MODE B: dTLS PROXY (TERMINATING)                    │
│        ⚠️ Decryption required, ⚠️ User-space crypto        │
└────────────────────────────────────────────────────────────┘

CLIENT
  │
  ├─ Send dTLS encrypted packet (ClientHello)
  │
  ▼
XDP Ingress (eBPF) - llb_kern_dtls.c
  ├─ Parse Ethernet/IP/UDP headers
  ├─ Detect dTLS packet (port 443, content type check)
  │
  ├─ Lookup session: bpf_map_lookup_elem(&dtls_session_map, &key)
  │  │
  │  ├─ [NOT FOUND] → New connection
  │  │   └─ Redirect to user-space handshake:
  │  │      bpf_redirect_map(&xsk_handshake_map, queue_id, 0)
  │  │
  │  ├─ [FOUND: state=HANDSHAKE] → Handshake in progress
  │  │   └─ Redirect to user-space handshake:
  │  │      bpf_redirect_map(&xsk_handshake_map, queue_id, 0)
  │  │
  │  └─ [FOUND: state=DATA] → Established session
  │      └─ Redirect to user-space crypto worker:
  │         bpf_redirect_map(&xsk_decrypt_map, queue_id, 0)
  │
  └─ (No eBPF NAT here - user-space will handle it!)

User-Space Handshake Worker - sockproxy_dtls.c
  ├─ Receive ClientHello via AF_XDP
  ├─ Perform dTLS handshake:
  │  • Cookie exchange (DoS protection)
  │  • Certificate validation
  │  • Key exchange (ECDHE)
  │  • SSL_accept() completes handshake
  │
  ├─ SELECT BACKEND (Application-Level Routing):
  │  • Parse SNI (Server Name Indication)
  │  • Parse ALPN (Application-Layer Protocol Negotiation)
  │  • Custom logic (e.g., route *.api.com to API servers)
  │  • backend = select_backend_by_sni(sni);
  │
  └─ Store session in eBPF:
     struct dtls_session_state session = {
       .state = DTLS_DATA,
       .backend_ip = backend.ip,    // ← Backend selected HERE!
       .backend_port = backend.port,
       .cipher_suite = AES_128_GCM,
       // ... other fields
     };
     bpf_map_update_elem(dtls_session_map_fd, &key, &session, BPF_ANY);

User-Space Crypto Worker - sockproxy_dtls.c
  ├─ Receive encrypted Application Data via AF_XDP
  ├─ Decrypt: SSL_read(ssl, plaintext, len)
  ├─ Lookup backend from session:
  │  backend_ip = session->backend_ip;   // ← NO backend selection here!
  │  backend_port = session->backend_port;
  │
  ├─ Rewrite packet headers:
  │  udp->dest = backend_port;
  │  ip->daddr = backend_ip;
  │
  ├─ Send plaintext to eBPF for forwarding:
  │  xsk_ring_prod__tx_desc(&xsk_to_nat->tx) = plaintext_pkt;
  │  xsk_ring_prod__submit(&xsk_to_nat->tx, 1);
  │
  └─ (eBPF just forwards - no NAT, no backend selection!)

eBPF Forwarding (llb_kern_entry.c)
  ├─ Receive plaintext UDP packet from user-space
  ├─ Packet already has backend IP/port (set by user-space)
  │
  ├─ Optional: Update connection tracking for reverse path
  │  dp_do_ct(ctx, xf);
  │
  └─ Forward to backend:
     return bpf_redirect(*oif, 0);

BACKEND
  │
  ├─ Receives plaintext UDP packet
  ├─ NO dTLS handshake (LoxiLB already handled it)
  ├─ Processes application data directly
  └─ Sends plaintext response

BACKEND RESPONSE (Return Path)
  │
  ▼
eBPF Egress (llb_kern_entry.c)
  ├─ Parse plaintext UDP response from backend
  ├─ Lookup dTLS session (reverse CT or session map)
  │
  └─ Redirect to user-space for encryption:
     bpf_redirect_map(&xsk_encrypt_map, 0, 0);

User-Space Encryption Worker
  ├─ Receive plaintext response
  ├─ Encrypt: SSL_write(ssl, plaintext, len) → ciphertext
  ├─ Update dTLS record header (sequence, epoch, etc.)
  │
  └─ Send encrypted response directly to client:
     sendto(client_sockfd, encrypted_response, len, 0, &client_addr);

CLIENT
  │
  └─ Receives encrypted dTLS response from LoxiLB
```

**Key Points:**
- ⚠️ **Backend selection happens ONCE** - during handshake in user-space
- ⚠️ **Session stores backend IP/port** - eBPF just reads it
- ⚠️ **NO dp_sel_nat_ep() after decryption** - backend already chosen
- ⚠️ **Application-level routing possible** - SNI, ALPN, HTTP headers
- ⚠️ **More complex** - requires AF_XDP, OpenSSL, session management

**When to Use Proxy Mode:**
- LoxiLB has TLS certificate (acts as endpoint)
- Need application-level routing (SNI-based, HTTP header-based)
- Backend servers don't support dTLS
- Want to inspect/modify application data
- Compliance requires TLS termination at edge

**Example Configuration:**
```bash
# Proxy mode - LoxiLB terminates dTLS
loxicmd create lb 20.20.20.1 --udp=443:8080 \
  --endpoints=192.168.1.10:1,192.168.1.11:1 \
  --dtls-proxy=true \
  --cert=/etc/loxilb/server.crt \
  --key=/etc/loxilb/server.key

# SNI-based routing
loxicmd create lb 20.20.20.1 --udp=443:8080 \
  --dtls-proxy=true \
  --sni-route="api.example.com:192.168.1.10,www.example.com:192.168.1.11"
```

---

## Comparison: Transit vs Proxy

| Aspect | Transit Mode | Proxy Mode |
|--------|-------------|------------|
| **Decryption** | ❌ No (backend handles) | ✅ Yes (LoxiLB handles) |
| **Certificate** | Backend has private key | LoxiLB has private key |
| **Backend Selection** | eBPF only (L4: RR, Hash, etc.) | User-space (L7: SNI, ALPN, HTTP) |
| **Selection Timing** | Per-packet (stateless) or CT | Once during handshake |
| **AF_XDP Needed** | ❌ No | ✅ Yes |
| **OpenSSL Needed** | ❌ No | ✅ Yes |
| **User-Space Crypto** | ❌ No | ✅ Yes |
| **Latency** | ~1µs (same as UDP) | ~15µs (crypto overhead) |
| **Throughput** | 40+ Gbps (line rate) | 7-10 Gbps (crypto limited) |
| **Complexity** | Low (reuse existing code) | High (new architecture) |
| **Reuses L4 NAT/LB** | ✅ 100% | ⚠️ Partially (only for plain forwarding) |
| **Use Case** | Standard load balancing | Application-level routing |

---

## Which Mode Should We Implement First?

### **Recommendation: Transit Mode (MVP)**

**Reasons:**
1. **Simpler:** Just UDP load balancing with dTLS detection
2. **Faster:** No crypto overhead
3. **Lower Risk:** Reuses 100% existing code
4. **More Common:** Most users want L4 load balancing
5. **No AF_XDP:** Avoids the complex infrastructure

**MVP Implementation (2-4 Weeks):**
```
Week 1-2: dTLS Detection
  ├─ Add is_dtls_packet() to existing XDP code
  ├─ Add dTLS-specific statistics
  └─ Test with existing UDP load balancing

Week 3-4: Testing & Documentation
  ├─ Load testing (iperf3 with dTLS)
  ├─ Verify all LB algorithms work (RR, Hash, etc.)
  └─ Documentation and examples

Deliverable: dTLS transit load balancing at 40+ Gbps
```

### **Future: Proxy Mode (6 Months)**

After Transit mode is stable, implement Proxy mode for advanced use cases:
- SNI-based routing
- HTTP/3 inspection
- Edge TLS termination

---

## Corrected Flow for Transit Mode (Recommended)

```
┌─────────────────────────────────────────────────────────────┐
│  CORRECTED: dTLS TRANSIT MODE (SINGLE BACKEND SELECTION)   │
└─────────────────────────────────────────────────────────────┘

CLIENT PACKET (Encrypted dTLS)
  │
  ├─ [Eth][IP][UDP:443][dTLS][Encrypted Payload]
  │
  ▼
1. XDP Ingress - llb_kern_entry.c
   ├─ Parse: dp_parse_packet(ctx, &xf)
   ├─ Detect: is_dtls = check_dtls_packet(&xf)  // Optional
   │
   ├─ NAT Lookup:
   │  key = {.daddr=VIP, .dport=443, .proto=UDP}
   │  nat_act = bpf_map_lookup_elem(&nat_map, &key)
   │
   ├─ Backend Selection (ONLY TIME!):
   │  ep_idx = dp_sel_nat_ep(ctx, &xf, nat_act)
   │  └─ Selects based on: RR, Hash(src_ip), LC, etc.
   │
   ├─ DNAT:
   │  dp_set_udp_dst_ip(ctx, &xf, nat_act->nxfrms[ep_idx].nat_xip)
   │  dp_set_udp_dport(ctx, &xf, nat_act->nxfrms[ep_idx].nat_xport)
   │
   ├─ CT: dp_do_ct(ctx, &xf)  // Track for reverse path
   │
   └─ Forward (still encrypted!):
      return bpf_redirect(*oif, 0)

BACKEND
  │
  ├─ Receives: [Eth][IP][UDP:4433][dTLS][Encrypted Payload]
  ├─ dTLS handshake with client (through LoxiLB)
  ├─ Decrypts application data
  ├─ Processes request
  └─ Sends encrypted response

2. XDP Egress - llb_kern_entry.c
   ├─ CT Lookup (reverse): find client
   │
   ├─ SNAT:
   │  dp_set_udp_src_ip(ctx, &xf, VIP)
   │  dp_set_udp_sport(ctx, &xf, 443)
   │
   └─ Forward to client (still encrypted!):
      return bpf_redirect(*client_oif, 0)

CLIENT
  │
  └─ Receives: [Eth][IP][UDP:443][dTLS][Encrypted Payload]

TOTAL LATENCY: ~1µs (same as plain UDP!)
THROUGHPUT: Line rate (40+ Gbps)
```

---

## Summary of Corrections

### ❌ **Original Design (WRONG):**
```
Handshake Phase:
  User-space: backend = select_backend_by_sni(sni)  ← Selection #1
  Store in session: session.backend_ip = backend.ip

Data Phase:
  eBPF: ep_idx = dp_sel_nat_ep(ctx, xf, nat_act)    ← Selection #2
  
Problem: Two selections! Which one is used? Contradictory!
```

### ✅ **Transit Mode (CORRECT):**
```
XDP Ingress:
  ep_idx = dp_sel_nat_ep(ctx, xf, nat_act)  ← Only selection
  dp_set_udp_dst_ip/dport(backend)
  forward encrypted packet

No user-space, no decryption, no second selection!
```

### ✅ **Proxy Mode (CORRECT):**
```
Handshake Phase:
  User-space: backend = select_backend_by_sni(sni)  ← Only selection
  Store: session.backend_ip = backend.ip

Data Phase:
  User-space: decrypt packet
  Read backend from session: backend_ip = session.backend_ip
  Rewrite headers: ip.daddr = backend_ip
  Forward plaintext packet

No eBPF backend selection after handshake!
```

---

## Implementation Recommendation

**Start with Transit Mode:**
1. Add `is_dtls_packet()` detection (~50 LOC)
2. Add dTLS statistics tracking (~50 LOC)
3. Test with existing UDP load balancing (0 LOC change!)
4. Document and deploy

**Total effort: 2-4 weeks**

**Later, add Proxy Mode for advanced use cases:**
1. AF_XDP infrastructure (4-8 weeks)
2. User-space crypto worker (4-8 weeks)
3. SNI-based routing (2-4 weeks)

**Total effort: 10-20 weeks**

---

## Questions for Team

1. **Do we need Proxy mode at all?**
   - Most use cases = Transit mode (backend handles dTLS)
   - Proxy mode is complex and slower

2. **Should we start with Transit mode MVP?**
   - 2-4 weeks vs 6 months
   - Proves dTLS load balancing works
   - Can add Proxy mode later if needed

3. **What's the actual use case?**
   - If backend has certificate → Transit mode
   - If LoxiLB must inspect traffic → Proxy mode
   - If doing SNI routing → Proxy mode
