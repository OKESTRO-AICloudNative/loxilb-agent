# loxilb mTLS Implementation - Production Documentation

**Last Updated**: 2026-01-16  
**Status**: ✅ Production - CICD Verified  
**Branch**: mtls  
**Tests**: `cicd/e2ehttpsproxy-mtls`, `cicd/httpsproxy-mtls`

---

## 🎯 Overview

This directory contains **synchronized, practical documentation** for loxilb's mTLS (Mutual TLS) implementation. Unlike the previous theoretical documentation, this reflects the **actual working code** verified through comprehensive CICD tests.

### What Changed

| Aspect | Old Docs | New Docs (2026-01-16) |
|--------|----------|----------------------|
| **Basis** | Theoretical design | Actual production code |
| **Verification** | Planned features | CICD-verified tests |
| **Code References** | Generic examples | Real file/function names |
| **API Examples** | Placeholder JSON | Working configurations |
| **Testing** | TBD | Complete test suite |

---

## ✅ What's Verified and Working

### Frontend mTLS (Client → LoxiLB)
- ✅ Client certificate verification (disabled/optional/required modes)
- ✅ CN pattern matching with wildcards (`*.internal.corp.com`)
- ✅ Rate limiting (100 failed attempts/min per IP)
- ✅ Certificate chain validation (depth 10)
- ✅ Prometheus metrics tracking

### Backend mTLS (LoxiLB → Backend Servers)
- ✅ Server certificate verification against CA bundle
- ✅ Client certificate presentation to backends
- ✅ CA bundle support (custom or system default)
- ✅ Certificate/key pair validation
- ✅ Metrics tracking

### End-to-End mTLS
- ✅ Full mutual authentication on both sides
- ✅ Independent frontend/backend configuration
- ✅ Flexible deployment modes
- ✅ Production-tested in CICD

---

## 📚 Documentation Structure (Revised)

### **Practical Guides** (Start Here) ⭐

1. **[00_PRACTICAL_OVERVIEW.md](00_PRACTICAL_OVERVIEW.md)**
   - Executive summary of working features
   - Architecture diagrams with actual data flow
   - Quick start guide
   - Key differences from old docs

2. **[01_PRACTICAL_DATA_STRUCTURES.md](01_PRACTICAL_DATA_STRUCTURES.md)**
   - Actual Go structs from `common/common.go`
   - CGO bridge structures
   - C implementation structures
   - Memory layout and marshaling
   - Real validation functions

3. **[03_PRACTICAL_TESTING.md](03_PRACTICAL_TESTING.md)**
   - Complete CICD test scenarios
   - Certificate generation scripts
   - Test execution and validation
   - Expected results and metrics
   - Debugging guide

4. **[04_PRACTICAL_API_EXAMPLES.md](04_PRACTICAL_API_EXAMPLES.md)**
   - Real working API requests from CICD
   - Complete JSON examples
   - curl commands
   - Error responses
   - Troubleshooting guide

### **Legacy Theoretical Docs** (Reference Only)

The following documents were created before implementation and contain theoretical designs that may not match the actual code. **Refer to "Practical Guides" above for accurate information**:

- `01_ARCHITECTURE.md` - Theoretical architecture (outdated)
- `02_CONFIGURATION_MODEL.md` - Proposed API design (partially implemented)
- `03_SECURITY_MODEL.md` - Security theory (mostly accurate)
- `04_DATA_STRUCTURES_C.md` - Proposed C structs (outdated)
- `05_DATA_STRUCTURES_GO.md` - Proposed Go types (outdated)
- `06_CGO_BRIDGE.md` - Theoretical CGO design (partially accurate)
- `07_FRONTEND_MTLS.md` - Frontend theory (implementation differs)
- `08_BACKEND_MTLS.md` - Backend theory (implementation differs)
- `09_METRICS_MONITORING.md` - Metrics proposal (implemented differently)
- `10_API_INTEGRATION.md` - API theory (outdated)
- `11_TESTING_STRATEGY.md` - Test plan (actual tests differ)

**⚠️ Warning**: Do not use the legacy docs for implementation. They describe a theoretical design that evolved significantly during development. Use the "Practical Guides" above instead.

---

## 🚀 Quick Start

### 1. Run CICD Tests (Recommended)

The fastest way to see mTLS working:

```bash
# Navigate to test directory
cd cicd/e2ehttpsproxy-mtls

# Setup (creates environment, generates certs, configures loxilb)
./config.sh

# Run tests
./validation.sh

# Expected output:
# Test 1: E2E mTLS with valid frontend client cert [OK]
# Test 2: E2E mTLS rejected invalid frontend CN pattern [OK]
# Test 3: E2E mTLS rejected missing frontend client cert [OK]
# Test 4: E2E mTLS optional with frontend client cert [OK]
# Test 5: E2E mTLS optional without frontend client cert [OK]
# Test 6: Backend certificate validation [OK]
# SCENARIO-e2e-mtls-fullproxy [OK]

# Cleanup
./rmconfig.sh
```

### 2. Manual Setup (For Production)

```bash
# 1. Generate certificates (using minica)
./minica -ip-addresses 10.10.10.254                          # Server cert
./minica -domains client1.internal.corp.com                  # Client cert
./minica -domains loxilb.internal.loadbalancer.com          # Backend client cert

# 2. Install certificates
docker cp 10.10.10.254/cert.pem llb1:/opt/loxilb/cert/server.crt
docker cp 10.10.10.254/key.pem llb1:/opt/loxilb/cert/server.key
docker cp minica.pem llb1:/opt/loxilb/cert/client_ca.crt
docker cp minica.pem llb1:/opt/loxilb/cert/backend_ca.crt
docker cp loxilb.internal.loadbalancer.com/cert.pem llb1:/opt/loxilb/cert/backend_client.crt
docker cp loxilb.internal.loadbalancer.com/key.pem llb1:/opt/loxilb/cert/backend_client.key

# 3. Configure load balancer
curl -X POST http://localhost:11111/netlox/v1/config/loadbalancer \
  -H "Content-Type: application/json" \
  -d '{
  "serviceArguments": {
    "externalIP": "10.10.10.254",
    "port": 2020,
    "protocol": "tcp",
    "security": 2,
    "mode": 4,
    "name": "mtls-service",
    "mtls_frontend": {
      "client_cert_mode": "required",
      "client_ca_path": "/opt/loxilb/cert/client_ca.crt",
      "require_client_cn": true,
      "client_cn_pattern": "*.internal.corp.com"
    },
    "mtls_backend": {
      "verify_server_cert": true,
      "backend_ca_path": "/opt/loxilb/cert/backend_ca.crt",
      "client_cert_path": "/opt/loxilb/cert/backend_client.crt",
      "client_key_path": "/opt/loxilb/cert/backend_client.key"
    }
  },
  "endpoints": [
    {"endpointIP": "31.31.31.1", "targetPort": 8443, "weight": 1}
  ]
}'

# 4. Test connection
curl --cacert minica.pem \
     --cert client1.internal.corp.com/cert.pem \
     --key client1.internal.corp.com/key.pem \
     https://10.10.10.254:2020

# 5. Check metrics
curl http://localhost:11111/metrics | grep mtls
```

---

## 📊 Key Implementation Files

### C Layer (loxilb-ebpf/common/)
| File | Lines | Description |
|------|-------|-------------|
| `sockproxy_mtls.h` | 65 | API definitions and structures |
| `sockproxy_mtls.c` | 600 | Core mTLS implementation |
| `sockproxy.h` | 100-108 | Metrics structure |
| `sockproxy.c` | 3340, 3449, 4164, 7351 | Integration points |

### Go Layer (pkg/, common/)
| File | Lines | Description |
|------|-------|-------------|
| `common/common.go` | 745-806 | MTLSFrontendConfig, MTLSBackendConfig |
| `common/common_mtls.go` | 36-365 | Validation functions |
| `pkg/loxinet/dpebpf_linux.go` | 51-71, 5145-5240 | CGO bridge |
| `pkg/loxinet/rules.go` | 321-322, 841-842, 2037-2038 | Rule management |
| `pkg/loxinet/dpbroker.go` | 343-344 | Data plane broker |

### CICD Tests
| Directory | Description |
|-----------|-------------|
| `cicd/e2ehttpsproxy-mtls/` | End-to-end mTLS tests (6 scenarios) |
| `cicd/httpsproxy-mtls/` | HTTPS proxy with mTLS |

---

## 🎓 Learning Path

### For New Users
1. Read [00_PRACTICAL_OVERVIEW.md](00_PRACTICAL_OVERVIEW.md) - Understand what's implemented
2. Run CICD tests - See it working
3. Review [04_PRACTICAL_API_EXAMPLES.md](04_PRACTICAL_API_EXAMPLES.md) - Learn API usage
4. Explore [03_PRACTICAL_TESTING.md](03_PRACTICAL_TESTING.md) - Understand test scenarios

### For Developers
1. Read [01_PRACTICAL_DATA_STRUCTURES.md](01_PRACTICAL_DATA_STRUCTURES.md) - Understand data structures
2. Study actual code files listed above
3. Review CICD tests for integration patterns
4. Refer to API examples for configuration patterns

### For Operators
1. Read [00_PRACTICAL_OVERVIEW.md](00_PRACTICAL_OVERVIEW.md) - Deployment scenarios
2. Review [04_PRACTICAL_API_EXAMPLES.md](04_PRACTICAL_API_EXAMPLES.md) - Configuration examples
3. Study [03_PRACTICAL_TESTING.md](03_PRACTICAL_TESTING.md) - Certificate management
4. Monitor metrics from overview doc

---

## 🔧 Common Commands

### Build with mTLS Support
```bash
make HAVE_MTLS=1
```

### Check mTLS Metrics
```bash
curl http://localhost:11111/metrics | grep mtls
```

### Validate Certificate
```bash
openssl x509 -in cert.pem -text -noout
```

### Test Client Connection
```bash
curl --cacert ca.pem --cert client.pem --key client.key https://10.10.10.254:2020
```

### Enable Debug Logging
```bash
# Build with extra debug
make HAVE_MTLS=1 CFLAGS="-DHAVE_PROXY_EXTRA_DEBUG"

# Check logs
docker logs llb1 | grep -i mtls
```

---

## 📈 Metrics Reference

### Available Metrics

```prometheus
# Frontend mTLS
loxilb_mtls_frontend_verify_success     # Successful client cert verifications
loxilb_mtls_frontend_verify_failures    # Failed client cert verifications
loxilb_mtls_hostname_mismatch           # CN/SAN validation failures

# Backend mTLS
loxilb_mtls_backend_verify_success      # Successful backend cert verifications
loxilb_mtls_backend_verify_failures     # Failed backend cert verifications

# Security
loxilb_mtls_rate_limited                # Connections blocked by rate limiting
```

### Example Queries

```prometheus
# Frontend success rate
rate(loxilb_mtls_frontend_verify_success[5m]) / 
(rate(loxilb_mtls_frontend_verify_success[5m]) + rate(loxilb_mtls_frontend_verify_failures[5m]))

# Backend error rate
rate(loxilb_mtls_backend_verify_failures[5m])

# Rate limiting events
rate(loxilb_mtls_rate_limited[5m])
```

---

## 🐛 Troubleshooting

### Certificate Not Found
```
Error: client CA file not found: /opt/loxilb/cert/client_ca.crt
```
**Solution**: Verify file exists: `docker exec llb1 ls -la /opt/loxilb/cert/`

### CN Pattern Mismatch
```
Error: Client cert CN does not match pattern: *.internal.corp.com
```
**Solution**: Check client certificate CN and pattern configuration

### Backend Connection Fails
```
Error: Backend cert verification failed: self signed certificate
```
**Solution**: Verify backend CA bundle is correct

### Private Key Mismatch
```
Error: Backend client cert and key do not match
```
**Solution**: Regenerate certificate and key pair

---

## 📞 Support

### Resources
- **Branch**: `mtls`
- **Issues**: Tag with `mtls` label
- **Docs**: `claudedocs/TASK_13_MTLS/`
- **Tests**: `cicd/e2ehttpsproxy-mtls/`, `cicd/httpsproxy-mtls/`

### Getting Help
1. Check practical guides for examples
2. Run CICD tests to verify setup
3. Review metrics for issues
4. Enable debug logging for details
5. Open issue with `mtls` label

---

## 📝 Contributing

### Updating Documentation

When making code changes:

1. **Update practical guides** to reflect new behavior
2. **Update CICD tests** to verify changes
3. **Update API examples** with new configurations
4. **Sync with actual code** - never document theoretical features

### Documentation Standards

- ✅ All examples must be from working CICD tests
- ✅ All code references must point to actual files/lines
- ✅ All metrics must match actual implementation
- ✅ All API examples must be verified working

---

## 🎉 Summary

### What You Get

✅ **Working mTLS**: Verified through CICD tests  
✅ **Practical Docs**: Synchronized with actual code  
✅ **Complete Examples**: Real API requests and curl commands  
✅ **Test Suite**: Automated validation  
✅ **Metrics**: Production monitoring  
✅ **Security**: Rate limiting, CN matching, certificate validation  

### What You Should Do

1. **Read practical guides** (not legacy docs)
2. **Run CICD tests** to verify setup
3. **Use API examples** for configuration
4. **Monitor metrics** in production
5. **Report issues** with `mtls` label

---

**Documentation Status**: ✅ Synchronized with production code (2026-01-16)
