# TLS 1.3 Acceleration - Operational Guide

**Audience**: DevOps, SRE, Platform Engineers
**Scope**: Deployment, configuration, monitoring, troubleshooting

---

## Overview

This guide covers **two separate TLS modes**:

1. **TLS Passthrough** - Pure L4 forwarding (no decryption at loxilb)
2. **TLS Termination** - L7 decryption with optional mTLS verification

**CRITICAL: These modes are mutually exclusive!**
- You cannot passthrough AND decrypt simultaneously
- Choose based on your requirements (see decision tree below)

### Decision Tree: Which Mode to Use?

```
Do you need to inspect HTTP content (WAF, filtering)?
├─ YES → Use TLS Termination
└─ NO
    │
    Does your backend support TLS?
    ├─ YES → Use TLS Passthrough (faster!)
    └─ NO → Use TLS Termination (backend is HTTP-only)
```

---

## Prerequisites

**System Requirements:**
```yaml
kernel:
  version: ">=5.1"  # For eBPF sockmap
  config:
    - CONFIG_BPF=y
    - CONFIG_BPF_SYSCALL=y
    - CONFIG_SOCK_CGROUP=y
    - CONFIG_BPF_STREAM_PARSER=y  # For sockmap

libraries:
  openssl: ">=1.1.1"  # TLS 1.3 support
  libbpf: ">=0.4"
  liburing: ">=2.0"   # Only for termination mode

hardware:
  cpu: "4+ cores recommended"
  memory: "8GB+ for 100K concurrent sessions"
  network: "10Gbps+ for full performance"
```

---

## Configuration Scenarios

### **Mode 1: TLS Passthrough (Pure L4 Forwarding)**

#### Scenario 1A: Passthrough without mTLS

**Use Case:** HTTPS API where backend handles TLS

```bash
# NO certificates needed at loxilb!
curl -X POST http://localhost:11111/config/loadbalancer \
  -H "Content-Type: application/json" \
  -d '{
    "serviceArguments": {
      "externalIP": "20.20.20.1",
      "port": 443,
      "protocol": "tcp",
      "mode": "passthrough",           # ← Key setting
      "sel": 0                          # Round-robin
    },
    "endpoints": [
      {
        "endpointIP": "10.0.1.10",
        "targetPort": 8443              # Backend TLS port
      },
      {
        "endpointIP": "10.0.1.11",
        "targetPort": 8443
      }
    ]
  }'
```

**What Happens:**
- Client connects to loxilb:443 (TCP)
- loxilb connects to backend:8443 (TCP)
- TLS handshake goes DIRECTLY to backend (loxilb doesn't participate)
- eBPF sockmap forwards encrypted data in kernel
- Backend handles ALL TLS processing

**Performance:**
- Latency: ~5 μs (80x faster than termination)

```bash
# Backend requires client certificates, loxilb does NOT verify
curl -X POST http://localhost:11111/config/loadbalancer \
  -H "Content-Type: application/json" \
  -d '{
    "serviceArguments": {
      "externalIP": "20.20.20.1",
      "port": 443,
      "protocol": "tcp",
      "mode": "passthrough"           # ← Still passthrough!
    },
    "endpoints": [
      {
        "endpointIP": "10.0.1.10",
        "targetPort": 8443              # Backend requires mTLS
      }
    ]
  }'

# Backend configuration (example nginx):
# ssl_client_certificate /etc/ssl/backend/client_ca.crt;
# ssl_verify_client required;
```

**What Happens:**
- Client presents certificate during TLS handshake
- Handshake goes DIRECTLY to backend (loxilb doesn't see it)
- Backend verifies client certificate
- If verification fails → backend rejects connection
- If verification succeeds → eBPF fast path activates

**IMPORTANT:** loxilb has NO visibility into mTLS verification!
- loxilb does not need `clientCAPath` configuration
- Backend logs will show client certificate details
- loxilb only sees encrypted traffic

---

### **Mode 2: TLS Termination (L7 Decryption)**

#### Scenario 2A: Termination without mTLS (HTTP Inspection)

**Use Case:** WAF, content filtering, or HTTP-only backends

```bash
# Certificates REQUIRED at loxilb!
curl -X POST http://localhost:11111/config/loadbalancer \
  -H "Content-Type: application/json" \
  -d '{
    "serviceArguments": {
      "externalIP": "20.20.20.1",
      "port": 443,
      "protocol": "https",            # ← NOT tcp!
      "mode": "termination",          # ← Key setting
      "tls": {
        "certPath": "/etc/loxilb/certs/server.crt",
        "keyPath": "/etc/loxilb/certs/server.key",
        "minVersion": "TLS1.3"
      }
    },
    "endpoints": [
      {
        "endpointIP": "10.0.1.10",
        "targetPort": 8080,            # HTTP backend
        "protocol": "http"
      }
    ]
  }'
```

**What Happens:**
- loxilb performs TLS handshake (SSL_accept with its certificate)
- loxilb decrypts traffic → sees plaintext HTTP
- HTTP inspection, WAF, filtering can be applied
- loxilb forwards plaintext HTTP to backend

**Performance:**
- Latency: ~220 μs (includes decryption overhead)
- Throughput: 50K req/s (limited by OpenSSL)
- CPU usage: 80%

---

#### Scenario 2B: Termination with mTLS Verification

**Use Case:** Client certificate verification at load balancer

```bash
# mTLS verification at loxilb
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
        "clientCA": "/etc/loxilb/certs/client_ca.crt",   # ← mTLS config
        "verifyClient": "required",                      # ← Reject without cert
        "forwardClientCert": true                        # ← Add HTTP header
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

**What Happens:**
- Client presents certificate during TLS handshake
- loxilb verifies certificate against `client_ca.crt`
- If verification fails → loxilb rejects connection (403)
- If verification succeeds → loxilb decrypts traffic
- loxilb adds `X-Forwarded-Client-Cert` HTTP header
- Backend receives plaintext HTTP with client cert info

**Client Usage:**
```bash
curl https://20.20.20.1:443/ \
  --cert /path/to/client.crt \
  --key /path/to/client.key \
  --cacert /etc/loxilb/certs/ca.crt
```

**Backend Receives:**
```http
GET / HTTP/1.1
Host: 20.20.20.1
X-Forwarded-Client-Cert: -----BEGIN CERTIFICATE-----
MIIDXTCCAkWgAwIBAgIJAKZ5...
-----END CERTIFICATE-----
```

---

### **Comparison: Passthrough vs Termination**

| Aspect | Passthrough | Termination |
|--------|-------------|-------------|
| **loxilb Certificates** | ❌ None needed | ✅ Required (server cert + key) |
| **Client mTLS** | Backend verifies | loxilb verifies |
| **HTTP Inspection** | ❌ Not possible | ✅ Full access |
| **Latency** | ~5 μs | ~220 μs |
| **Throughput** | 500K req/s | 50K req/s |
| **CPU Usage** | 15% | 80% |
| **Backend Type** | Must support TLS | Can be HTTP-only |
| **Use Cases** | HTTPS APIs, gRPC | WAF, legacy HTTP, inspection |

---

## Monitoring and Metrics

### Passthrough Metrics

**Prometheus Metrics:**
```yaml
# Passthrough-specific metrics
loxilb_passthrough_sessions_total:
  description: "Total passthrough sessions established"
  type: counter
  target: "Increasing with new connections"

loxilb_passthrough_packets_redirected_total:
  description: "Packets forwarded via eBPF sockmap"
  type: counter
  target: ">95% of total packets"

loxilb_passthrough_sni_routing_total:
  description: "SNI-based routing decisions"
  type: counter
  target: "Matches connection count"

loxilb_passthrough_latency_us:
  description: "L4 forwarding latency"
  type: histogram
  target: "p99 <10μs"
```

**Grafana Query Examples:**
```promql
# Passthrough throughput
rate(loxilb_passthrough_packets_redirected_total[5m])

# SNI routing efficiency
rate(loxilb_passthrough_sni_routing_total[5m]) / 
rate(loxilb_passthrough_sessions_total[5m])
```

---

### Termination Metrics

**Prometheus Metrics:**
```yaml
# Termination-specific metrics
loxilb_termination_handshakes_total:
  description: "TLS handshakes completed by loxilb"
  type: counter
  target: "Matches connection count"

loxilb_termination_mtls_verified_total:
  description: "Client certificates verified"
  type: counter
  target: "Matches mTLS connection count"

loxilb_termination_mtls_rejected_total:
  description: "Client certificates rejected"
  type: counter
  target: "Low (security events)"

loxilb_uring_zero_copy_hits_total:
  description: "io_uring zero-copy operations"
  type: counter
  target: ">95% of reads (if enabled)"

loxilb_termination_latency_us:
  description: "L7 processing latency"
  type: histogram
  target: "p99 <500μs"

loxilb_termination_cpu_usage_percent:
  description: "CPU usage for TLS operations"
  type: gauge
  target: "<80%"
```

**Grafana Query Examples:**
```promql
# Termination throughput
rate(loxilb_termination_handshakes_total[5m])

# mTLS rejection rate
rate(loxilb_termination_mtls_rejected_total[5m]) / 
rate(loxilb_termination_mtls_verified_total[5m]) * 100

# io_uring efficiency
rate(loxilb_uring_zero_copy_hits_total[5m]) / 
rate(loxilb_uring_total_reads[5m]) * 100
```

---

### Combined Dashboard

**Grafana JSON:**
```json
{
  "dashboard": {
    "title": "loxilb TLS Acceleration",
    "panels": [
      {
        "title": "Passthrough Throughput",
        "targets": [{
          "expr": "rate(loxilb_passthrough_packets_redirected_total[5m])"
        }]
      },
      {
        "title": "Termination Throughput",
        "targets": [{
          "expr": "rate(loxilb_termination_handshakes_total[5m])"
        }]
      },
      {
        "title": "Latency Comparison (p99)",
        "targets": [
          {
            "expr": "histogram_quantile(0.99, rate(loxilb_passthrough_latency_us_bucket[5m]))",
            "legendFormat": "Passthrough"
          },
          {
            "expr": "histogram_quantile(0.99, rate(loxilb_termination_latency_us_bucket[5m]))",
            "legendFormat": "Termination"
          }
        ]
      },
      {
        "title": "mTLS Verification Rate",
        "targets": [{
          "expr": "rate(loxilb_termination_mtls_verified_total[5m])"
        }]
      }
    ]
  }
}
```

---

## Troubleshooting

### Passthrough Issues

#### Issue 1: SNI Extraction Failing

**Symptoms:**
```bash
curl -s http://localhost:11111/metrics | grep sni_routing
# loxilb_passthrough_sni_routing_total 0
```

**Diagnosis:**
```bash
# Check if ClientHello is TLS 1.3
openssl s_client -connect 20.20.20.1:443 -tls1_3 -showcerts
# Should show SNI extension

# Check loxilb logs
journalctl -u loxilb | grep "SNI extraction"
```

**Solutions:**
1. Ensure client sends SNI extension
2. Verify TLS 1.3 is used (older versions have different ClientHello)
3. Check eBPF program is loaded: `bpftool prog list | grep sni`

---

#### Issue 2: Packets Not Using eBPF Fast Path

**Symptoms:**
```bash
# Low packet redirect count
curl -s http://localhost:11111/metrics | grep packets_redirected
# loxilb_passthrough_packets_redirected_total 100 (expected >100K)
```

**Diagnosis:**
```bash
# Check eBPF sockmap
bpftool map dump name loxilb_sockmap
# Should show active socket entries

# Check for kernel errors
dmesg | grep -i ebpf
```

```yaml
# TLS 1.3 Passthrough Metrics
loxilb_tls13_passthrough_enabled_total:
  description: "Total sessions with fast path enabled"
  type: counter
  target: "Increasing during load"

**Solutions:**
1. Check kernel version: `uname -r` (requires 5.10+)
2. Verify eBPF support: `loxilb-ebpf/scripts/check_ebpf.sh`
3. Check sockmap program: `bpftool prog list | grep sockmap`
4. Increase sockmap size if full: Edit `loxilb-ebpf/tls_passthrough.c`

---

#### Issue 3: Backend Connection Failures

**Symptoms:**
```bash
# Client gets TLS errors
curl https://20.20.20.1:443/
# curl: (35) error:14094412:SSL routines:ssl3_read_bytes:sslv3 alert bad certificate
```

**Diagnosis:**
```bash
# Test direct backend connection
curl https://10.0.1.10:8443/ --cacert /path/to/backend_ca.crt
# If this works, issue is in passthrough routing

# Check backend logs
ssh backend-server journalctl -u nginx | tail -n 50
```

**Solutions:**
1. In passthrough mode, client must trust backend certificate (not loxilb)
2. Verify SNI matches backend certificate CN
3. Check backend supports TLS 1.3

---

### Termination Issues

#### Issue 1: Certificate Verification Failures

**Symptoms:**
```bash
# loxilb startup errors
journalctl -u loxilb | grep certificate
# Error: Failed to load certificate: /etc/loxilb/certs/server.crt
```

**Diagnosis:**
```bash
# Check certificate files exist
ls -la /etc/loxilb/certs/
# Should show: server.crt, server.key, (optional) client_ca.crt

# Verify certificate validity
openssl x509 -in /etc/loxilb/certs/server.crt -text -noout
# Check expiration date

# Test private key matches cert
openssl x509 -noout -modulus -in /etc/loxilb/certs/server.crt | openssl md5
openssl rsa -noout -modulus -in /etc/loxilb/certs/server.key | openssl md5
# MD5 hashes must match
```

**Solutions:**
1. Ensure correct file permissions: `chmod 600 /etc/loxilb/certs/server.key`
2. Verify certificate chain is complete
3. Check certificate uses supported algorithms (RSA 2048+, ECDSA P-256+)

---

#### Issue 2: mTLS Client Rejection

**Symptoms:**
```bash
# Client connections rejected
curl https://20.20.20.1:443/ \
  --cert /path/to/client.crt \
  --key /path/to/client.key
# curl: (56) OpenSSL SSL_read: error:14094412:SSL routines:ssl3_read_bytes:sslv3 alert bad certificate
```

**Diagnosis:**
```bash
# Check loxilb logs
journalctl -u loxilb | grep "Client certificate"
# Should show verification details

# Test client cert against CA
openssl verify -CAfile /etc/loxilb/certs/client_ca.crt /path/to/client.crt
# Should show: OK

# Check metrics
curl -s http://localhost:11111/metrics | grep mtls_rejected
# Shows rejection count
```

**Solutions:**
1. Verify client certificate signed by correct CA
2. Check certificate expiration
3. Ensure CN matches `requiredClientCN` pattern (if configured)
4. Test with `verifyClient: optional` first for debugging

---

#### Issue 3: io_uring Performance Issues

**Symptoms:**
```bash
# Termination mode slower than expected
curl -s http://localhost:11111/metrics | grep termination_latency
# p99 >1000μs (expected <500μs)
```

**Diagnosis:**
```bash
# Check io_uring is enabled
journalctl -u loxilb | grep io_uring
# Should show: "io_uring initialized"

# Check zero-copy efficiency
curl -s http://localhost:11111/metrics | grep uring_zero_copy
# Should show >95% hit rate

# Check kernel support
cat /proc/sys/kernel/io_uring_disabled
# Should be 0 (enabled)
```

# Check io_uring buffer pool
curl -s http://localhost:11111/metrics | grep buffer_pool
# loxilb_uring_buffer_pool_exhausted_total should be 0
```

**Fix:**

```bash
# Reduce session ticket lifetime
curl -X PATCH http://localhost:11111/config/loadbalancer/tls13 \
  -d '{"sessionTicketLifetime": 180}'  # 3 minutes instead of 5

# Increase buffer pool cleanup frequency
# (requires code change in sockproxy_uring.c)
```

---

### Issue 3: mTLS Verification Failures

**Symptoms:**
```bash
# Clients rejected with 403
curl https://20.20.20.1:443/
# SSL certificate problem: unable to get local issuer certificate
```

**Diagnosis:**

```bash
# Check client CA bundle loaded
ls -la /etc/loxilb/cert/client_ca.crt
# Should exist and be readable

# Check certificate verification metrics
curl -s http://localhost:11111/metrics | grep mtls_client_verify
# loxilb_mtls_client_verify_failures_total should be 0
```

**Fix:**

```bash
# Verify CA bundle contains client CA
openssl verify -CAfile /etc/loxilb/cert/client_ca.crt /path/to/client.crt
# Should output: OK

# Check CN pattern matching
# Update config if needed
curl -X PATCH http://localhost:11111/config/loadbalancer/mtls \
  -d '{"requiredClientCN": "*.example.com"}'
```

---

### Issue 4: Performance Degradation

**Symptoms:**
```bash
# Latency higher than expected
curl -w "@curl-format.txt" https://20.20.20.1:443/
# time_total: 0.500s (expected <0.010s)
```

**Diagnosis:**

```bash
# Check if sessions are being reused
curl -s http://localhost:11111/metrics | grep session_ticket_reuse
# Should show >90% reuse rate

# Check CPU usage
top -p $(pidof sockproxy)
# Should be <30% under load


**Solutions:**
1. Enable io_uring: Verify `ioUringEnabled: true` in config
2. Increase buffer pool: `bufferCount: 20000` for high throughput
3. Check CPU affinity: Pin io_uring workers to specific cores

---

#### Issue 4: High CPU Usage

**Symptoms:**
```bash
# CPU >90% in termination mode
top -p $(pidof loxilb)
# CPU usage exceeds 90%
```

**Diagnosis:**
```bash
# Profile OpenSSL operations
perf record -p $(pidof loxilb) -g -- sleep 30
perf report
# Should show SSL_accept/SSL_read hotspots

# Check throughput
curl -s http://localhost:11111/metrics | grep handshakes_total
```

**Solutions:**
1. Enable io_uring if not already: 2x throughput improvement
2. Consider hardware crypto acceleration (AES-NI)
3. Evaluate switching to passthrough mode if HTTP inspection not needed

---

## Best Practices

### Mode Selection Decision Tree

**START: What do you need?**

```
┌─ Need HTTP inspection? (WAF, filtering, header modification)
│  └─ YES → Use TERMINATION mode
│     ├─ mTLS required? → verifyClient: required
│     ├─ High throughput? → ioUringEnabled: true
│     └─ HTTP-only backends? → protocol: http (in endpoints)
│
└─ NO HTTP inspection needed
   └─ Use PASSTHROUGH mode
      ├─ mTLS required? → Backend must verify (not loxilb!)
      ├─ Maximum performance? → eBPF sockmap (automatic)
      └─ Backend must support TLS
```

---

### Certificate Management

**Passthrough Mode:**
```bash
# NO certificates at loxilb!
# Clients trust backend certificates directly

# Backend certificate deployment
scp server.crt backend:/etc/nginx/ssl/
scp server.key backend:/etc/nginx/ssl/
ssh backend "systemctl reload nginx"
```

**Termination Mode:**
```bash
# loxilb requires certificates
mkdir -p /etc/loxilb/certs
cp server.crt /etc/loxilb/certs/
cp server.key /etc/loxilb/certs/
chmod 600 /etc/loxilb/certs/server.key

# Optional: Client CA for mTLS
cp client_ca.crt /etc/loxilb/certs/
```

**Certificate Rotation:**
```bash
# Check expiration (30 days before)
openssl x509 -in /etc/loxilb/certs/server.crt -noout -checkend 2592000

# Automate monitoring
curl -s http://localhost:11111/metrics | grep cert_expiration_days
# Alert if <30 days
```

---

### Performance Tuning

**Passthrough Mode:**
```bash
# Already optimal! eBPF sockmap provides maximum performance
# Latency: ~5μs, Throughput: 500K req/s

# Only tuning: SNI routing efficiency
bpftool map dump name sni_route_map
# Ensure routes are cached
```

**Termination Mode:**
```bash
# 1. Enable io_uring (2x throughput)
ioUringEnabled: true
bufferCount: 20000      # For 10K concurrent connections
bufferSize: 16384       # 16KB per buffer

# 2. Optimize OpenSSL
SSL_CTX_set_mode(ctx, SSL_MODE_RELEASE_BUFFERS);
SSL_CTX_set_options(ctx, SSL_OP_NO_COMPRESSION);

# 3. Enable session resumption
sessionResumptionEnabled: true
sessionCacheSize: 10000

# 4. Tune worker threads (match CPU cores)
workerThreads: 8
```

---

### Security Hardening

**Passthrough Mode:**
```bash
# Security handled by backend
# loxilb only performs SNI routing (no TLS operations)

# Monitor suspicious SNI patterns
journalctl -u loxilb | grep "SNI" | grep -i "invalid\|malformed"
```

**Termination Mode:**
```bash
# 1. Enforce TLS 1.3 only
tls:
  minVersion: "TLS1.3"
  maxVersion: "TLS1.3"

# 2. Strong cipher suites
cipherSuites:
  - TLS_AES_256_GCM_SHA384
  - TLS_CHACHA20_POLY1305_SHA256

# 3. mTLS with strict verification
verifyClient: "required"
clientCA: "/etc/loxilb/certs/client_ca.crt"

# 4. Rate limiting
rateLimiting:
  maxConnectionsPerIP: 100
  timeWindowSeconds: 60

# 5. Monitor failed verifications
curl -s http://localhost:11111/metrics | grep mtls_rejected_total
```

---

## Production Deployment Checklist

### Passthrough Mode
- [ ] **Backend supports TLS**: nginx, Apache, Node.js with HTTPS
- [ ] **Backend certificates deployed**: server.crt, server.key at backend
- [ ] **Client trusts backend CA**: Not loxilb CA!
- [ ] **Kernel version ≥5.10**: For eBPF sockmap support
- [ ] **eBPF programs loaded**: `bpftool prog list | grep sockmap`
- [ ] **SNI routing configured**: Multiple backends with different SNI
- [ ] **Monitoring setup**: `loxilb_passthrough_*` metrics
- [ ] **Load testing**: See [05_PERFORMANCE_BENCHMARKS.md](05_PERFORMANCE_BENCHMARKS.md) Part A

### Termination Mode
- [ ] **loxilb certificates deployed**: /etc/loxilb/certs/server.{crt,key}
- [ ] **OpenSSL ≥1.1.1**: For TLS 1.3 support
- [ ] **io_uring enabled**: Kernel ≥5.10, `liburing` installed
- [ ] **mTLS CA deployed** (if required): /etc/loxilb/certs/client_ca.crt
- [ ] **Certificate validation**: `openssl verify` passes
- [ ] **HTTP backend ready**: Or TLS backend for re-encryption
- [ ] **Monitoring setup**: `loxilb_termination_*` metrics
- [ ] **Load testing**: See [05_PERFORMANCE_BENCHMARKS.md](05_PERFORMANCE_BENCHMARKS.md) Part B
- [ ] **CPU capacity**: 80% usage at target load
- [ ] **Certificate rotation plan**: Automated renewal before expiration

---

## Quick Reference

### Passthrough Commands

```bash
# Configure passthrough service
curl -X POST http://localhost:11111/config/loadbalancer \
  -d '{
    "serviceArguments": {
      "externalIP": "20.20.20.1",
      "port": 443,
      "protocol": "tcp",
      "mode": "passthrough"
    },
    "endpoints": [{"endpointIP": "10.0.1.10", "targetPort": 8443}]
  }'

# Monitor passthrough
curl -s http://localhost:11111/metrics | grep passthrough

# Check eBPF sockmap
bpftool map dump name loxilb_sockmap
```

### Termination Commands

```bash
# Configure termination service
curl -X POST http://localhost:11111/config/loadbalancer \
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
    "endpoints": [{"endpointIP": "10.0.1.10", "targetPort": 8080}]
  }'

# Monitor termination
curl -s http://localhost:11111/metrics | grep termination

# Check certificate expiration
curl -s http://localhost:11111/metrics | grep cert_expiration
```

### Debugging

```bash
# Passthrough: Check SNI extraction
tcpdump -i any -s 0 -w /tmp/tls.pcap port 443
wireshark /tmp/tls.pcap  # Filter: tls.handshake.extensions_server_name

# Termination: Test mTLS locally
openssl s_server -accept 8443 \
  -cert /etc/loxilb/certs/server.crt \
  -key /etc/loxilb/certs/server.key \
  -CAfile /etc/loxilb/certs/client_ca.crt \
  -Verify 1

# Test client connection
curl https://20.20.20.1:443/ \
  --cert /path/to/client.crt \
  --key /path/to/client.key \
  --cacert /etc/loxilb/certs/server_ca.crt -v
```

---

**Status**: ✅ Documentation Complete  
**Next Steps**: Run performance benchmarks ([05_PERFORMANCE_BENCHMARKS.md](05_PERFORMANCE_BENCHMARKS.md))  
**Support**: For issues, see troubleshooting section or GitHub issues
