# IPsec Offload - Quick Start Guide

**Version:** 2.0  
**Date:** 2026-01-17  
**Audience:** Developers, DevOps, Product Teams

**Status:** 
- ✅ **Phase 1 COMPLETE** - REST API & strongSwan integration (January 17, 2026)
- 🚧 **Phase 2 NEXT** - eBPF fast-path bypass (6 weeks)

---

## 🎉 Phase 1 Completion - What's Available Now

### ✅ Production-Ready Features
- **18 REST API endpoints** for IPsec management
- **PSK and Certificate authentication** support
- **VTI acceleration parameters** fully configurable
- **Hot-reload** without service interruption
- **CICD validation** tests passing (`cicd/secgw1/`)

### 📚 New Documentation
- **[Phase 1 Completion Summary](IPSEC_PHASE1_COMPLETION_SUMMARY.md)** - What was built
- **[Phase 2 Revised Plan](IPSEC_PHASE2_REVISED_PLAN.md)** - eBPF offload (next 6 weeks)

---

## 🚀 Getting Started in 5 Minutes

### Step 1: Read Phase 1 Summary (2 min)
**[IPSEC_PHASE1_COMPLETION_SUMMARY.md](IPSEC_PHASE1_COMPLETION_SUMMARY.md)**
- ✅ What was built and validated
- ✅ How to use the REST APIs
- ✅ Configuration reduction: 50 lines → 10 lines
- ✅ Performance baseline: 10 Gbps kernel XFRM

### Step 2: Choose Your Deployment Scenario (1 min)
**[IPSEC_DEPLOYMENT_PROCESS.md](IPSEC_DEPLOYMENT_PROCESS.md)**

| Scenario | Use Case | Scale | Auth Method |
|----------|----------|-------|-------------|
| **Scenario 1: PSK** | Testing, lab | 10-50 tunnels | Pre-shared key |
| **Scenario 2: Certificate** ⭐ | Production | 100-1000+ tunnels | PKI certificates |
| **Scenario 3: Kubernetes** | Cloud-native | 1000+ tunnels | Automated |

**Most Common:** Start with **Scenario 2 (Certificate-Based)** for production deployments.

### Step 3: API Overview (2 min)
**[IPSEC_OFFLOAD_API.md](IPSEC_OFFLOAD_API.md)**

**Base URL:** `http://localhost:11111/netlox/v1/config/ipsec`

**Key Endpoints:**
```bash
# 1. Upload CA certificate
POST /config/ipsec/ca-certificates
{
  "name": "telco-root-ca",
  "certificate": "<PEM-encoded CA cert>"
}

# 2. Upload device certificate
POST /config/ipsec/certificates
{
  "name": "loxilb-gw-01",
  "certificate": "<PEM-encoded cert>",
  "private_key": "<PEM-encoded key>"
}

# 3. Create tunnel (certificate-based)
POST /config/ipsec/tunnels
{
  "name": "n2-tunnel-1",
  "local_addr": "7.7.7.1",
  "remote_addr": "31.31.31.1",
  "local_subnet": "192.168.1.0/24",
  "remote_subnet": "10.10.10.0/24",
  "auth_mode": "certificate",
  "certificate_name": "loxilb-gw-01",
  "remote_ca_name": "telco-root-ca",
  "ike_version": 2,
  "auto_start": true
}

# 4. List tunnels
GET /config/ipsec/tunnels/all
```

---

## 📋 Role-Specific Quick Links

### For Product Managers
1. **⭐ [PHASE 1 COMPLETION](IPSEC_PHASE1_COMPLETION_SUMMARY.md)** - What's shipped and validated
2. **[PHASE 2 PLAN](IPSEC_PHASE2_REVISED_PLAN.md)** - Next 6 weeks (eBPF offload)
3. **[OVERVIEW](IPSEC_OFFLOAD_OVERVIEW.md)** - Business case, ROI, timeline
4. **[DEPLOYMENT PROCESS](IPSEC_DEPLOYMENT_PROCESS.md)** - Customer deployment options

### For Developers
1. **⭐ [PHASE 1 COMPLETION](IPSEC_PHASE1_COMPLETION_SUMMARY.md)** - Actual implementation details
2. **⭐ [PHASE 2 REVISED PLAN](IPSEC_PHASE2_REVISED_PLAN.md)** - eBPF fast-path (6 weeks)
3. **[CERTIFICATE MANAGEMENT](CERTIFICATE_MANAGEMENT_ADDITIONS.md)** - Certificate APIs and validation
4. **[DESIGN REVIEW](DESIGN_REVIEW_SUMMARY.md)** - loxilb pattern alignment

### For DevOps/SRE
1. **⭐ [PHASE 1 COMPLETION](IPSEC_PHASE1_COMPLETION_SUMMARY.md)** - REST API usage examples
2. **[DEPLOYMENT PROCESS](IPSEC_DEPLOYMENT_PROCESS.md)** - Operational procedures
3. **[HA DEPLOYMENT PROCESS](IPSEC_HA_DEPLOYMENT.md)** - HA Operational procedures
4. **[API SPECIFICATION](IPSEC_OFFLOAD_API.md)** - REST API reference
5. **[CICD Tests](../../cicd/secgw1/)** - Working validation tests

### For QA Engineers
1. **⭐ [CICD secgw1](../../cicd/secgw1/)** - Live validation tests (passing)
2. **[PHASE 1 COMPLETION](IPSEC_PHASE1_COMPLETION_SUMMARY.md)** - Test results
3. **[TESTING PHASE 1](IPSEC_OFFLOAD_TESTING_PHASE1.md)** - Test scenarios
4. **[API SPECIFICATION](IPSEC_OFFLOAD_API.md)** - API validation

---

## 🎯 Common Workflows

### Workflow 1: Production Certificate Deployment (Most Common)

**Prerequisites:**
- CA certificate (PEM)
- Device certificate (PEM)
- Private key (PEM)

**Steps:**
```bash
# 1. Upload CA certificate
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/ca-certificates \
  -H "Content-Type: application/json" \
  -d '{
    "name": "telco-root-ca",
    "certificate": "'"$(cat ca.crt | sed 's/$/\\n/' | tr -d '\n')"'"
  }'

# 2. Upload device certificate
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/certificates \
  -H "Content-Type: application/json" \
  -d '{
    "name": "loxilb-gw-01",
    "certificate": "'"$(cat device.crt | sed 's/$/\\n/' | tr -d '\n')"'",
    "private_key": "'"$(cat device.key | sed 's/$/\\n/' | tr -d '\n')"'"
  }'

# 3. Create tunnel
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/tunnels \
  -H "Content-Type: application/json" \
  -d '{
    "name": "n2-tunnel-1",
    "local_addr": "7.7.7.1",
    "remote_addr": "31.31.31.1",
    "local_subnet": "192.168.1.0/24",
    "remote_subnet": "10.10.10.0/24",
    "auth_mode": "certificate",
    "certificate_name": "loxilb-gw-01",
    "remote_ca_name": "telco-root-ca",
    "ike_version": 2,
    "auto_start": true
  }'

# 4. Verify tunnel status
curl -X GET http://localhost:11111/netlox/v1/config/ipsec/tunnels/all | jq .
```

**Expected:** Tunnel state = "connected", IKEv2 negotiation automatic

---

### Workflow 2: Testing with PSK (Quick Setup)

**Steps:**
```bash
# Create tunnel with PSK (no certificates needed)
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/tunnels \
  -H "Content-Type: application/json" \
  -d '{
    "name": "test-tunnel",
    "local_addr": "192.168.100.10",
    "remote_addr": "192.168.100.20",
    "local_subnet": "10.0.0.0/24",
    "remote_subnet": "10.1.0.0/24",
    "auth_mode": "psk",
    "psk": "MyTestSecretKey123",
    "ike_version": 2,
    "auto_start": true
  }'

# Verify
curl -X GET http://localhost:11111/netlox/v1/config/ipsec/tunnels/test-tunnel | jq .
```

**Best For:** Lab testing, dev environments, <50 tunnels

---

### Workflow 3: Certificate Validation Before Upload

**Steps:**
```bash
# Validate certificate without installing (dry-run)
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/certificates/test-cert/validate \
  -H "Content-Type: application/json" \
  -d '{
    "certificate": "'"$(cat device.crt | sed 's/$/\\n/' | tr -d '\n')"'",
    "private_key": "'"$(cat device.key | sed 's/$/\\n/' | tr -d '\n')"'"
  }' | jq .

# Expected response:
# {
#   "valid": true,
#   "checks": {
#     "pem_format": "passed",
#     "key_certificate_match": "passed",
#     "expiration": "passed",
#     "key_strength": "passed"
#   },
#   "warnings": []
# }
```

---

## 📊 Key Metrics and Success Criteria

### Phase 1 (Weeks 1-4): strongSwan API Integration
- ✅ REST API: 22 endpoints functional
- ✅ Certificate management: Upload, validate, list, delete working
- ✅ Tunnel creation: Both PSK and certificate modes working
- ✅ IKEv2: Automatic key negotiation successful
- ✅ Config simplification: 50 lines → 10 lines JSON

### Phase 2 (Weeks 5-8): eBPF Bypass
- ✅ Fast-path: ESP packet detection in XDP
- ✅ SA map: Synchronized from kernel XFRM
- ✅ Throughput: 10 Gbps → 25 Gbps (2.5x improvement)
- ✅ Latency: 50µs → 20µs (2.5x improvement)

### Phase 3 (Weeks 9-10): Hardware Offload (Optional)
- ✅ QAT plugin: 50-100 Gbps throughput
- ✅ DPAA2 plugin: 40-80 Gbps throughput
- ✅ Inline crypto: 100 Gbps line-rate

---

## 🔍 Troubleshooting Quick Reference

### Issue: Certificate upload fails with "invalid PEM format"
**Solution:** Ensure PEM is properly base64-encoded and includes `-----BEGIN CERTIFICATE-----` header
```bash
# Validate PEM format
openssl x509 -in certificate.pem -text -noout

# Check key format
openssl rsa -in private.key -check
```

### Issue: Tunnel creation fails with "certificate not found"
**Solution:** Upload certificate first, then create tunnel
```bash
# Check if certificate exists
curl -X GET http://localhost:11111/netlox/v1/config/ipsec/certificates/all | jq .
```

### Issue: Tunnel state is "connecting" but never becomes "connected"
**Solution:** Check strongSwan logs and remote peer configuration
```bash
# Check strongSwan status
sudo ipsec status

# View logs
sudo tail -f /var/log/syslog | grep charon
```

### Issue: Certificate validation fails with "key mismatch"
**Solution:** Ensure private key matches certificate public key
```bash
# Extract public key from certificate
openssl x509 -in cert.pem -pubkey -noout > cert_pubkey.pem

# Extract public key from private key
openssl rsa -in key.pem -pubout > key_pubkey.pem

# Compare
diff cert_pubkey.pem key_pubkey.pem
```

---

## 📚 Full Documentation Structure

```
TASK_18_MOB_SEC_GW/
├── IPSEC_OFFLOAD_INDEX.md ........................ Master index (start here)
├── QUICK_START.md ................................ This file
│
├── Core Documents:
│   ├── IPSEC_OFFLOAD_OVERVIEW.md ................. Executive summary
│   ├── IPSEC_OFFLOAD_ARCHITECTURE.md ............. Technical architecture
│   ├── IPSEC_OFFLOAD_IMPLEMENTATION_PLAN.md ...... Phase-by-phase plan ⭐
│   ├── IPSEC_OFFLOAD_PERFORMANCE.md .............. Performance analysis
│   └── IPSEC_OFFLOAD_API.md ...................... REST API reference
│
├── Supplementary Documents:
│   ├── IPSEC_DEPLOYMENT_PROCESS.md ............... Operational guide ⭐
│   ├── CERTIFICATE_MANAGEMENT_ADDITIONS.md ....... Certificate infrastructure
│   ├── DESIGN_REVIEW_SUMMARY.md .................. Pattern alignment
│   ├── SWAGGER_YML_UPDATES.md .................... OpenAPI spec guide
│   └── IPSEC_OFFLOAD_TESTING_PHASE1.md ........... Test suite
│
└── Coming Soon:
    └── IPSEC_OFFLOAD_TESTING.md .................. Comprehensive test plan
```

---

## 🎓 Learning Path

### Day 1: Understand the Problem
1. Read [OVERVIEW](IPSEC_OFFLOAD_OVERVIEW.md) (15 min)
2. Review [DEPLOYMENT PROCESS](IPSEC_DEPLOYMENT_PROCESS.md) Scenario 2 (20 min)
3. Scan [API SPECIFICATION](IPSEC_OFFLOAD_API.md) Section 2 (Certificate Management) (10 min)

### Day 2: Technical Deep Dive
1. Study [ARCHITECTURE](IPSEC_OFFLOAD_ARCHITECTURE.md) (30 min)
2. Review [CERTIFICATE MANAGEMENT](CERTIFICATE_MANAGEMENT_ADDITIONS.md) (20 min)
3. Check [DESIGN REVIEW](DESIGN_REVIEW_SUMMARY.md) for loxilb patterns (15 min)

### Day 3: Implementation Planning
1. Read [IMPLEMENTATION PLAN](IPSEC_OFFLOAD_IMPLEMENTATION_PLAN.md) Phase 1 (30 min)
2. Study [SWAGGER UPDATES](SWAGGER_YML_UPDATES.md) (15 min)
3. Review [TESTING PHASE 1](IPSEC_OFFLOAD_TESTING_PHASE1.md) (20 min)

### Day 4-5: Hands-On Practice
1. Set up test environment
2. Generate test certificates (openssl)
3. Run through certificate upload workflow
4. Create test tunnels (PSK and certificate)
5. Verify with strongSwan status

---

## 🤝 Support and Contact

**Questions?**
- Technical: Check [IPSEC_OFFLOAD_INDEX.md](IPSEC_OFFLOAD_INDEX.md) for role-specific guides
- Deployment: See [IPSEC_DEPLOYMENT_PROCESS.md](IPSEC_DEPLOYMENT_PROCESS.md)
- API: Reference [IPSEC_OFFLOAD_API.md](IPSEC_OFFLOAD_API.md)
- Testing: Consult [IPSEC_OFFLOAD_TESTING_PHASE1.md](IPSEC_OFFLOAD_TESTING_PHASE1.md)

**Found an Issue?**
- Check [DESIGN_REVIEW_SUMMARY.md](DESIGN_REVIEW_SUMMARY.md) for known pattern misalignments
- Review [TROUBLESHOOTING](#-troubleshooting-quick-reference) section above

---

**Last Updated:** 2026-01-16  
**Next Review:** After Phase 1 completion (Week 6)

---

*Return to: [Documentation Index →](IPSEC_OFFLOAD_INDEX.md)*
