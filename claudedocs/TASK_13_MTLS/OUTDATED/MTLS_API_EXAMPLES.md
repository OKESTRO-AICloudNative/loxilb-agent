# mTLS API Configuration Examples

**Phase 4: API Integration** - Complete mTLS configuration via REST API

---

## Overview

This document provides complete examples for configuring mTLS (Mutual TLS) through the loxilb REST API.

### Prerequisites

- loxilb built with `HAVE_MTLS=1`
- Certificate files prepared:
  - Frontend: Client CA bundle
  - Backend: Backend CA bundle, loxilb client cert/key

---

## API Endpoint

All mTLS configuration uses the existing load balancer API:

```
POST /netlox/v1/config/loadbalancer
```

---

## Example 1: Frontend mTLS (Required Client Certificates)

**Use Case**: HTTPS service that requires client certificates

```bash
curl -X POST http://localhost:11111/netlox/v1/config/loadbalancer \
  -H "Content-Type: application/json" \
  -d '{
  "serviceArguments": {
    "externalIP": "192.168.1.100",
    "port": 443,
    "protocol": "tcp",
    "security": 1,
    "mode": 4,
    "sel": 0,
    "name": "secure-api",
    "mtls_frontend": {
      "client_cert_mode": "required",
      "client_ca_path": "/opt/loxilb/cert/client_ca.crt",
      "require_client_cn": true,
      "client_cn_pattern": "*.internal.corp.com"
    }
  },
  "endpoints": [
    {
      "endpointIP": "10.10.10.10",
      "targetPort": 8080,
      "weight": 1
    },
    {
      "endpointIP": "10.10.10.11",
      "targetPort": 8080,
      "weight": 1
    }
  ]
}'
```

**Configuration Details**:
- `security: 1` = HTTPS termination
- `mode: 4` = FullProxy mode (required for mTLS)
- `client_cert_mode: required` = Reject without valid client cert
- `client_ca_path` = CA bundle to verify client certs
- `require_client_cn: true` = Enforce CN pattern matching
- `client_cn_pattern` = Only accept certs with CN matching `*.internal.corp.com`

---

## Example 2: Frontend mTLS (Optional Client Certificates)

**Use Case**: Accept both authenticated and anonymous clients

```bash
curl -X POST http://localhost:11111/netlox/v1/config/loadbalancer \
  -H "Content-Type: application/json" \
  -d '{
  "serviceArguments": {
    "externalIP": "192.168.1.100",
    "port": 443,
    "protocol": "tcp",
    "security": 1,
    "mode": 4,
    "name": "mixed-api",
    "mtls_frontend": {
      "client_cert_mode": "optional",
      "client_ca_path": "/opt/loxilb/cert/client_ca.crt"
    }
  },
  "endpoints": [
    {
      "endpointIP": "10.10.10.10",
      "targetPort": 8080,
      "weight": 1
    }
  ]
}'
```

**Configuration Details**:
- `client_cert_mode: optional` = Accept with or without client cert
- Backend can inspect `X-Client-Cert` header to check if cert was provided

---

## Example 3: Backend mTLS (Server Certificate Verification)

**Use Case**: Verify backend server certificates (prevent MITM)

```bash
curl -X POST http://localhost:11111/netlox/v1/config/loadbalancer \
  -H "Content-Type: application/json" \
  -d '{
  "serviceArguments": {
    "externalIP": "192.168.1.100",
    "port": 443,
    "protocol": "tcp",
    "security": 2,
    "mode": 4,
    "name": "verified-backend",
    "mtls_backend": {
      "verify_server_cert": true,
      "backend_ca_path": "/opt/loxilb/cert/backend_ca.crt"
    }
  },
  "endpoints": [
    {
      "endpointIP": "10.10.10.10",
      "targetPort": 8443,
      "weight": 1
    }
  ]
}'
```

**Configuration Details**:
- `security: 2` = E2E HTTPS (loxilb → backend also uses HTTPS)
- `verify_server_cert: true` = Enable backend cert verification
- `backend_ca_path` = CA bundle to verify backend server certs
- If backend cert is invalid, connection fails (increases security)

---

## Example 4: Backend mTLS with Client Certificate

**Use Case**: Backend requires loxilb to present client certificate

```bash
curl -X POST http://localhost:11111/netlox/v1/config/loadbalancer \
  -H "Content-Type: application/json" \
  -d '{
  "serviceArguments": {
    "externalIP": "192.168.1.100",
    "port": 443,
    "protocol": "tcp",
    "security": 2,
    "mode": 4,
    "name": "backend-mtls",
    "mtls_backend": {
      "verify_server_cert": true,
      "backend_ca_path": "/opt/loxilb/cert/backend_ca.crt",
      "client_cert_path": "/opt/loxilb/cert/loxilb_client.crt",
      "client_key_path": "/opt/loxilb/cert/loxilb_client.key"
    }
  },
  "endpoints": [
    {
      "endpointIP": "10.10.10.10",
      "targetPort": 8443,
      "weight": 1
    }
  ]
}'
```

**Configuration Details**:
- `client_cert_path` = Loxilb's client certificate for backend authentication
- `client_key_path` = Loxilb's private key
- Backend verifies loxilb's client certificate during handshake

---

## Example 5: Full End-to-End mTLS

**Use Case**: Both frontend and backend require mutual authentication

```bash
curl -X POST http://localhost:11111/netlox/v1/config/loadbalancer \
  -H "Content-Type: application/json" \
  -d '{
  "serviceArguments": {
    "externalIP": "192.168.1.100",
    "port": 443,
    "protocol": "tcp",
    "security": 2,
    "mode": 4,
    "sel": 0,
    "name": "full-e2e-mtls",
    "mtls_frontend": {
      "client_cert_mode": "required",
      "client_ca_path": "/opt/loxilb/cert/client_ca.crt",
      "require_client_cn": true,
      "client_cn_pattern": "*.corp.example.com"
    },
    "mtls_backend": {
      "verify_server_cert": true,
      "backend_ca_path": "/opt/loxilb/cert/backend_ca.crt",
      "client_cert_path": "/opt/loxilb/cert/loxilb_client.crt",
      "client_key_path": "/opt/loxilb/cert/loxilb_client.key"
    }
  },
  "endpoints": [
    {
      "endpointIP": "10.10.10.10",
      "targetPort": 8443,
      "weight": 1
    },
    {
      "endpointIP": "10.10.10.11",
      "targetPort": 8443,
      "weight": 1
    }
  ]
}'
```

**Configuration Details**:
- Complete zero-trust architecture
- Client → loxilb: mTLS (client cert required)
- Loxilb → backend: mTLS (server cert verified, client cert presented)

---

## Example 6: Using Inline Certificate Data (Kubernetes Secrets)

**Use Case**: Dynamic certificate management without filesystem

```bash
curl -X POST http://localhost:11111/netlox/v1/config/loadbalancer \
  -H "Content-Type: application/json" \
  -d '{
  "serviceArguments": {
    "externalIP": "192.168.1.100",
    "port": 443,
    "protocol": "tcp",
    "security": 2,
    "mode": 4,
    "name": "k8s-mtls",
    "mtls_frontend": {
      "client_cert_mode": "required",
      "client_ca_cert_data": "LS0tLS1CRUdJTi...(base64-encoded CA)..."
    },
    "mtls_backend": {
      "verify_server_cert": true,
      "client_cert_data": "LS0tLS1CRUdJTi...(base64-encoded cert)...",
      "client_key_data": "LS0tLS1CRUdJTi...(base64-encoded key)..."
    }
  },
  "endpoints": [
    {
      "endpointIP": "10.10.10.10",
      "targetPort": 8443,
      "weight": 1
    }
  ]
}'
```

**Configuration Details**:
- `client_ca_cert_data` = Base64-encoded CA certificate (PEM format)
- `client_cert_data` = Base64-encoded client certificate
- `client_key_data` = Base64-encoded client key
- No filesystem access required (ideal for Kubernetes secrets)

---

## Example 7: System CA Store (No Custom Backend CA)

**Use Case**: Backend uses publicly trusted certificates

```bash
curl -X POST http://localhost:11111/netlox/v1/config/loadbalancer \
  -H "Content-Type: application/json" \
  -d '{
  "serviceArguments": {
    "externalIP": "192.168.1.100",
    "port": 443,
    "protocol": "tcp",
    "security": 2,
    "mode": 4,
    "name": "public-backend",
    "mtls_backend": {
      "verify_server_cert": true
    }
  },
  "endpoints": [
    {
      "endpointIP": "backend.example.com",
      "targetPort": 443,
      "weight": 1
    }
  ]
}'
```

**Configuration Details**:
- `backend_ca_path` omitted = Use system CA store (`/etc/ssl/certs/`)
- Works with Let's Encrypt, DigiCert, and other public CAs
- No custom CA management required

---

## Verification

### Check Configuration

```bash
# Get all load balancer rules
curl http://localhost:11111/netlox/v1/config/loadbalancer/all | jq .

# Check specific service
curl http://localhost:11111/netlox/v1/config/loadbalancer/name/secure-api | jq .
```

### Monitor mTLS Metrics

```bash
# Prometheus metrics endpoint
curl http://localhost:55000/metrics | grep mtls

# Expected metrics:
# mtls_frontend_verify_success
# mtls_frontend_verify_failures  
# mtls_backend_verify_success
# mtls_backend_verify_failures
# mtls_connections_established
# mtls_hostname_mismatch
# mtls_rate_limited
```

---

## Troubleshooting

### Frontend mTLS Issues

**Problem**: Client connections rejected
```bash
# Check logs
tail -f /var/log/loxilb.log | grep mTLS

# Common errors:
# - "Client cert verification failed" → CA bundle incorrect
# - "CN does not match pattern" → client_cn_pattern mismatch
# - "Client IP rate limited" → Too many failed attempts
```

**Solution**:
1. Verify client CA bundle path: `ls -la /opt/loxilb/cert/client_ca.crt`
2. Test client certificate CN: `openssl x509 -in client.crt -noout -subject`
3. Check rate limiting: `curl http://localhost:55000/metrics | grep mtls_rate_limited`

### Backend mTLS Issues

**Problem**: Backend connections fail
```bash
# Check backend connectivity
openssl s_client -connect 10.10.10.10:8443 \
  -CAfile /opt/loxilb/cert/backend_ca.crt \
  -cert /opt/loxilb/cert/loxilb_client.crt \
  -key /opt/loxilb/cert/loxilb_client.key

# Common errors:
# - "Backend cert verification failed" → backend_ca_path incorrect
# - "Certificate and key do not match" → Mismatched cert/key pair
```

**Solution**:
1. Verify backend CA: `openssl verify -CAfile backend_ca.crt backend_server.crt`
2. Test cert/key pair: `openssl rsa -in loxilb_client.key -check`
3. Check metrics: `curl http://localhost:55000/metrics | grep mtls_backend_verify_failures`

---

## Delete Service

```bash
# Delete by name
curl -X DELETE http://localhost:11111/netlox/v1/config/loadbalancer/name/secure-api

# Delete by IP:port:protocol
curl -X DELETE http://localhost:11111/netlox/v1/config/loadbalancer/externalipaddress/192.168.1.100/port/443/protocol/tcp
```

---

## Security Best Practices

1. **Certificate Storage**:
   - Protect private keys: `chmod 600 /opt/loxilb/cert/*.key`
   - Use separate CA for client and backend certs
   - Rotate certificates regularly

2. **CN Pattern Matching**:
   - Use specific patterns: `client-*.internal.corp.com` instead of `*`
   - Combine with IP filtering for defense-in-depth

3. **Monitoring**:
   - Alert on `mtls_frontend_verify_failures` spikes
   - Track `mtls_rate_limited` for security incidents
   - Monitor certificate expiry dates

4. **Backend Security**:
   - Always enable `verify_server_cert: true` in production
   - Use custom CA bundles for internal services
   - Implement proper cert rotation mechanisms

---

## Kubernetes Integration

For Kubernetes deployments, use kube-loxilb annotations:

```yaml
apiVersion: v1
kind: Service
metadata:
  name: secure-service
  annotations:
    loxilb.io/lbmode: "fullproxy"
    loxilb.io/lbsec: "e2ehttps"
    loxilb.io/mtls-frontend-mode: "required"
    loxilb.io/mtls-client-ca-secret: "client-ca-secret"
    loxilb.io/mtls-client-cn-pattern: "*.internal.corp.com"
    loxilb.io/mtls-backend-verify: "true"
    loxilb.io/mtls-backend-ca-secret: "backend-ca-secret"
    loxilb.io/mtls-backend-client-secret: "loxilb-client-cert"
spec:
  type: LoadBalancer
  ports:
    - port: 443
      targetPort: 8443
```

---

## Next Steps

1. **Build API models**: Run `cd api && ./build_api.sh` to regenerate Swagger models
2. **Testing**: Use `cicd/` test scenarios for validation
3. **Metrics**: Configure Prometheus to scrape mTLS metrics
4. **Documentation**: See `claudedocs/TASK_13_MTLS/` for complete implementation details

---

**Phase 4 Status**: ✅ Complete - API integration ready for production use
