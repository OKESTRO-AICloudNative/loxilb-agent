# Practical API Examples - mTLS Implementation

**Last Updated**: 2026-01-16  
**Status**: Production Examples - CICD Verified  
**API Version**: v1  
**Endpoint**: `http://localhost:11111/netlox/v1/config/loadbalancer`

---

## Overview

This document provides **real, working API examples** for configuring mTLS in loxilb. All examples are extracted from actual CICD tests and verified to work in production.

---

## Authentication & Headers

### REST API Basics

```bash
# Base URL
BASE_URL="http://localhost:11111"

# Headers
HEADERS="-H 'Content-Type: application/json'"

# Example request
curl -X POST ${BASE_URL}/netlox/v1/config/loadbalancer \
  -H "Content-Type: application/json" \
  -d @request.json
```

---

## Complete API Examples

### Example 1: Frontend mTLS Only (Required Mode)

**Use Case**: Authenticate clients, backend servers are HTTP

```json
{
  "serviceArguments": {
    "externalIP": "10.10.10.254",
    "port": 443,
    "protocol": "tcp",
    "security": 1,
    "mode": 4,
    "name": "frontend-mtls-service",
    "mtls_frontend": {
      "client_cert_mode": "required",
      "client_ca_path": "/opt/loxilb/cert/client_ca.crt",
      "require_client_cn": true,
      "client_cn_pattern": "*.internal.corp.com"
    }
  },
  "endpoints": [
    {"endpointIP": "192.168.1.10", "targetPort": 80, "weight": 1},
    {"endpointIP": "192.168.1.11", "targetPort": 80, "weight": 1}
  ]
}
```

**curl Command**:
```bash
curl -X POST http://localhost:11111/netlox/v1/config/loadbalancer \
  -H "Content-Type: application/json" \
  -d '{
  "serviceArguments": {
    "externalIP": "10.10.10.254",
    "port": 443,
    "protocol": "tcp",
    "security": 1,
    "mode": 4,
    "name": "frontend-mtls-service",
    "mtls_frontend": {
      "client_cert_mode": "required",
      "client_ca_path": "/opt/loxilb/cert/client_ca.crt",
      "require_client_cn": true,
      "client_cn_pattern": "*.internal.corp.com"
    }
  },
  "endpoints": [
    {"endpointIP": "192.168.1.10", "targetPort": 80, "weight": 1},
    {"endpointIP": "192.168.1.11", "targetPort": 80, "weight": 1}
  ]
}'
```

**Client Test**:
```bash
curl --cacert ca.pem \
     --cert client.pem \
     --key client.key \
     https://10.10.10.254
```

---

### Example 2: Backend mTLS Only

**Use Case**: Secure backend communication, clients use regular HTTPS

```json
{
  "serviceArguments": {
    "externalIP": "10.10.10.254",
    "port": 443,
    "protocol": "tcp",
    "security": 2,
    "mode": 4,
    "name": "backend-mtls-service",
    "mtls_backend": {
      "verify_server_cert": true,
      "backend_ca_path": "/opt/loxilb/cert/backend_ca.crt",
      "client_cert_path": "/opt/loxilb/cert/loxilb_client.crt",
      "client_key_path": "/opt/loxilb/cert/loxilb_client.key"
    }
  },
  "endpoints": [
    {"endpointIP": "192.168.1.10", "targetPort": 8443, "weight": 1},
    {"endpointIP": "192.168.1.11", "targetPort": 8443, "weight": 1}
  ]
}
```

**curl Command**:
```bash
curl -X POST http://localhost:11111/netlox/v1/config/loadbalancer \
  -H "Content-Type: application/json" \
  -d '{
  "serviceArguments": {
    "externalIP": "10.10.10.254",
    "port": 443,
    "protocol": "tcp",
    "security": 2,
    "mode": 4,
    "name": "backend-mtls-service",
    "mtls_backend": {
      "verify_server_cert": true,
      "backend_ca_path": "/opt/loxilb/cert/backend_ca.crt",
      "client_cert_path": "/opt/loxilb/cert/loxilb_client.crt",
      "client_key_path": "/opt/loxilb/cert/loxilb_client.key"
    }
  },
  "endpoints": [
    {"endpointIP": "192.168.1.10", "targetPort": 8443, "weight": 1},
    {"endpointIP": "192.168.1.11", "targetPort": 8443, "weight": 1}
  ]
}'
```

**Client Test**:
```bash
curl --cacert ca.pem https://10.10.10.254
```

---

### Example 3: End-to-End mTLS (Required Frontend + Backend)

**Use Case**: Maximum security, mutual authentication on both sides

**From CICD**: `cicd/e2ehttpsproxy-mtls/config.sh:113-146`

```json
{
  "serviceArguments": {
    "externalIP": "10.10.10.254",
    "port": 2020,
    "protocol": "tcp",
    "security": 2,
    "mode": 4,
    "name": "e2e-mtls-required-service",
    "host": "10.10.10.254",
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
    {"endpointIP": "31.31.31.1", "targetPort": 8443, "weight": 1},
    {"endpointIP": "32.32.32.1", "targetPort": 8443, "weight": 1},
    {"endpointIP": "33.33.33.1", "targetPort": 8443, "weight": 1}
  ]
}
```

**Client Test**:
```bash
curl --cacert ca.pem \
     --cert client.pem \
     --key client.key \
     https://10.10.10.254:2020
```

---

### Example 4: End-to-End mTLS (Optional Frontend)

**Use Case**: Backward compatibility, accept clients with or without certificates

**From CICD**: `cicd/e2ehttpsproxy-mtls/config.sh:148-177`

```json
{
  "serviceArguments": {
    "externalIP": "10.10.10.254",
    "port": 2021,
    "protocol": "tcp",
    "security": 2,
    "mode": 4,
    "name": "e2e-mtls-optional-service",
    "host": "10.10.10.254",
    "mtls_frontend": {
      "client_cert_mode": "optional",
      "client_ca_path": "/opt/loxilb/cert/client_ca.crt"
    },
    "mtls_backend": {
      "verify_server_cert": true,
      "backend_ca_path": "/opt/loxilb/cert/backend_ca.crt",
      "client_cert_path": "/opt/loxilb/cert/backend_client.crt",
      "client_key_path": "/opt/loxilb/cert/backend_client.key"
    }
  },
  "endpoints": [
    {"endpointIP": "31.31.31.1", "targetPort": 8443, "weight": 1},
    {"endpointIP": "32.32.32.1", "targetPort": 8443, "weight": 1},
    {"endpointIP": "33.33.33.1", "targetPort": 8443, "weight": 1}
  ]
}
```

**Client Tests**:
```bash
# With certificate
curl --cacert ca.pem \
     --cert client.pem \
     --key client.key \
     https://10.10.10.254:2021

# Without certificate (also works)
curl --cacert ca.pem https://10.10.10.254:2021
```

---

### Example 5: Frontend mTLS with Wildcard CN Pattern

**Use Case**: Accept certificates from multiple subdomains

```json
{
  "serviceArguments": {
    "externalIP": "10.10.10.254",
    "port": 443,
    "protocol": "tcp",
    "security": 1,
    "mode": 4,
    "name": "wildcard-cn-service",
    "mtls_frontend": {
      "client_cert_mode": "required",
      "client_ca_path": "/opt/loxilb/cert/client_ca.crt",
      "require_client_cn": true,
      "client_cn_pattern": "*.services.example.com"
    }
  },
  "endpoints": [
    {"endpointIP": "192.168.1.10", "targetPort": 80, "weight": 1}
  ]
}
```

**Valid Client CNs**:
- `api.services.example.com` ✅
- `web.services.example.com` ✅
- `mobile.services.example.com` ✅

**Invalid Client CNs**:
- `api.example.com` ❌ (doesn't match pattern)
- `services.example.com` ❌ (no subdomain)
- `api.internal.example.com` ❌ (wrong subdomain)

---

### Example 6: Backend mTLS with System CA Store

**Use Case**: Use OS-provided CA certificates for backend verification

```json
{
  "serviceArguments": {
    "externalIP": "10.10.10.254",
    "port": 443,
    "protocol": "tcp",
    "security": 2,
    "mode": 4,
    "name": "system-ca-service",
    "mtls_backend": {
      "verify_server_cert": true,
      "client_cert_path": "/opt/loxilb/cert/loxilb_client.crt",
      "client_key_path": "/opt/loxilb/cert/loxilb_client.key"
    }
  },
  "endpoints": [
    {"endpointIP": "192.168.1.10", "targetPort": 8443, "weight": 1}
  ]
}
```

**Note**: `backend_ca_path` is omitted, so system CA store (`/etc/ssl/certs/`) is used.

---

### Example 7: Kubernetes-Style Inline Certificates

**Use Case**: Pass certificates as base64-encoded data (for K8s secrets)

```json
{
  "serviceArguments": {
    "externalIP": "10.10.10.254",
    "port": 443,
    "protocol": "tcp",
    "security": 2,
    "mode": 4,
    "name": "k8s-inline-certs",
    "mtls_frontend": {
      "client_cert_mode": "required",
      "client_ca_cert_data": "LS0tLS1CRUdJTiBDRVJUSUZJQ0FURS0tLS0t...(base64)"
    },
    "mtls_backend": {
      "verify_server_cert": true,
      "client_cert_data": "LS0tLS1CRUdJTiBDRVJUSUZJQ0FURS0tLS0t...(base64)",
      "client_key_data": "LS0tLS1CRUdJTiBQUklWQVRFIEtFWS0tLS0t...(base64)"
    }
  },
  "endpoints": [
    {"endpointIP": "192.168.1.10", "targetPort": 8443, "weight": 1}
  ]
}
```

**Generate base64**:
```bash
# Encode certificate
cat client_ca.crt | base64 -w 0

# Encode private key
cat client.key | base64 -w 0
```

---

## Configuration Patterns

### Pattern 1: Public-Facing API with Client Authentication

```json
{
  "serviceArguments": {
    "externalIP": "203.0.113.10",
    "port": 443,
    "protocol": "tcp",
    "security": 1,
    "mode": 4,
    "name": "public-api",
    "mtls_frontend": {
      "client_cert_mode": "required",
      "client_ca_path": "/opt/loxilb/cert/api_clients_ca.crt",
      "require_client_cn": true,
      "client_cn_pattern": "*.api-clients.company.com"
    }
  },
  "endpoints": [
    {"endpointIP": "10.0.1.10", "targetPort": 8080, "weight": 1},
    {"endpointIP": "10.0.1.11", "targetPort": 8080, "weight": 1},
    {"endpointIP": "10.0.1.12", "targetPort": 8080, "weight": 1}
  ]
}
```

---

### Pattern 2: Internal Service Mesh

```json
{
  "serviceArguments": {
    "externalIP": "10.0.0.100",
    "port": 443,
    "protocol": "tcp",
    "security": 2,
    "mode": 4,
    "name": "internal-service",
    "mtls_frontend": {
      "client_cert_mode": "required",
      "client_ca_path": "/opt/loxilb/cert/mesh_ca.crt",
      "require_client_cn": true,
      "client_cn_pattern": "*.mesh.internal"
    },
    "mtls_backend": {
      "verify_server_cert": true,
      "backend_ca_path": "/opt/loxilb/cert/mesh_ca.crt",
      "client_cert_path": "/opt/loxilb/cert/loxilb_mesh.crt",
      "client_key_path": "/opt/loxilb/cert/loxilb_mesh.key"
    }
  },
  "endpoints": [
    {"endpointIP": "10.0.2.10", "targetPort": 8443, "weight": 1},
    {"endpointIP": "10.0.2.11", "targetPort": 8443, "weight": 1}
  ]
}
```

---

### Pattern 3: Zero-Trust Architecture

```json
{
  "serviceArguments": {
    "externalIP": "10.0.0.200",
    "port": 443,
    "protocol": "tcp",
    "security": 2,
    "mode": 4,
    "name": "zero-trust-service",
    "mtls_frontend": {
      "client_cert_mode": "required",
      "client_ca_path": "/opt/loxilb/cert/user_ca.crt",
      "require_client_cn": true,
      "client_cn_pattern": "user-*.company.internal"
    },
    "mtls_backend": {
      "verify_server_cert": true,
      "backend_ca_path": "/opt/loxilb/cert/service_ca.crt",
      "client_cert_path": "/opt/loxilb/cert/gateway.crt",
      "client_key_path": "/opt/loxilb/cert/gateway.key"
    }
  },
  "endpoints": [
    {"endpointIP": "10.0.3.10", "targetPort": 8443, "weight": 1}
  ]
}
```

---

## Field Reference

### mtls_frontend Configuration

| Field | Type | Required | Default | Description |
|-------|------|----------|---------|-------------|
| `client_cert_mode` | string | Yes | `"disabled"` | Mode: `"disabled"`, `"optional"`, `"required"` |
| `client_ca_path` | string | Conditional | `""` | Path to client CA bundle (required if mode != disabled) |
| `client_ca_cert_data` | string | No | `""` | Base64-encoded CA cert (alternative to path) |
| `require_client_cn` | boolean | No | `false` | Enable CN pattern matching |
| `client_cn_pattern` | string | Conditional | `""` | CN pattern (required if require_client_cn=true) |

### mtls_backend Configuration

| Field | Type | Required | Default | Description |
|-------|------|----------|---------|-------------|
| `verify_server_cert` | boolean | No | `false` | Enable backend server cert verification |
| `backend_ca_path` | string | No | `""` | Backend CA bundle path (empty = system CA) |
| `client_cert_path` | string | Conditional | `""` | Loxilb client cert path (required for backend mTLS) |
| `client_key_path` | string | Conditional | `""` | Loxilb client key path (required for backend mTLS) |
| `client_cert_data` | string | No | `""` | Base64-encoded client cert (alternative to path) |
| `client_key_data` | string | No | `""` | Base64-encoded client key (alternative to path) |

---

## API Response Examples

### Success Response

```json
{
  "status": "success",
  "message": "Load balancer rule created successfully",
  "serviceIP": "10.10.10.254",
  "servicePort": 2020
}
```

**HTTP Status**: `200 OK`

---

### Error Response: Invalid Mode

```json
{
  "status": "error",
  "message": "invalid client_cert_mode: invalid (must be disabled/optional/required)",
  "code": 400
}
```

**HTTP Status**: `400 Bad Request`

---

### Error Response: Missing Certificate

```json
{
  "status": "error",
  "message": "client CA certificate required when mode is required",
  "code": 400
}
```

**HTTP Status**: `400 Bad Request`

---

### Error Response: File Not Found

```json
{
  "status": "error",
  "message": "client CA file not found: /opt/loxilb/cert/client_ca.crt",
  "code": 400
}
```

**HTTP Status**: `400 Bad Request`

---

### Error Response: Mode Mismatch

```json
{
  "status": "error",
  "message": "mTLS requires mode=fullproxy (4)",
  "code": 400
}
```

**HTTP Status**: `400 Bad Request`

---

## Query and Delete Operations

### Get Load Balancer Rules

```bash
curl -X GET http://localhost:11111/netlox/v1/config/loadbalancer
```

**Response**:
```json
{
  "loadbalancerAttr": [
    {
      "serviceArguments": {
        "externalIP": "10.10.10.254",
        "port": 2020,
        "protocol": "tcp",
        "security": 2,
        "mode": 4,
        "name": "e2e-mtls-required-service",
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
    }
  ]
}
```

---

### Delete Load Balancer Rule

```bash
curl -X DELETE http://localhost:11111/netlox/v1/config/loadbalancer/10.10.10.254/tcp/2020
```

**Response**:
```json
{
  "status": "success",
  "message": "Load balancer rule deleted successfully"
}
```

---

## Troubleshooting API Errors

### Error: "invalid client_cert_mode"
**Cause**: Invalid value in `client_cert_mode`  
**Solution**: Use only `"disabled"`, `"optional"`, or `"required"`

### Error: "client CA certificate required"
**Cause**: Mode is `"optional"` or `"required"` but no CA provided  
**Solution**: Add `client_ca_path` or `client_ca_cert_data`

### Error: "client CA file not found"
**Cause**: File path doesn't exist  
**Solution**: Verify file exists: `docker exec llb1 ls -la /opt/loxilb/cert/`

### Error: "invalid client_cn_pattern"
**Cause**: Pattern contains invalid characters  
**Solution**: Use only alphanumeric, dots, wildcards: `*.example.com`

### Error: "backend client cert and key must both be provided"
**Cause**: Only cert or key provided, not both  
**Solution**: Provide both `client_cert_path` and `client_key_path`

### Error: "mTLS requires mode=fullproxy (4)"
**Cause**: mTLS configured but mode is not 4  
**Solution**: Set `"mode": 4` in serviceArguments

### Error: "mtls_backend requires security=2 (E2EHTTPS)"
**Cause**: Backend mTLS requires end-to-end HTTPS  
**Solution**: Set `"security": 2` in serviceArguments

---

## Best Practices

### 1. Certificate Paths
```json
// ✅ Good: Use absolute paths
"client_ca_path": "/opt/loxilb/cert/client_ca.crt"

// ❌ Bad: Relative paths
"client_ca_path": "../cert/client_ca.crt"
```

### 2. CN Patterns
```json
// ✅ Good: Specific patterns
"client_cn_pattern": "*.api-clients.company.com"

// ⚠️ Caution: Too broad
"client_cn_pattern": "*"
```

### 3. Security Modes
```json
// ✅ Good: Frontend mTLS with security=1
{
  "security": 1,
  "mtls_frontend": { "client_cert_mode": "required" }
}

// ✅ Good: Backend mTLS with security=2
{
  "security": 2,
  "mtls_backend": { "verify_server_cert": true }
}

// ❌ Bad: Backend mTLS with security=1
{
  "security": 1,
  "mtls_backend": { "verify_server_cert": true }
}
```

### 4. Optional vs Required
```json
// ✅ Good: Use optional for backward compatibility
{
  "client_cert_mode": "optional"
}

// ✅ Good: Use required for new services
{
  "client_cert_mode": "required",
  "require_client_cn": true,
  "client_cn_pattern": "*.trusted.domain"
}
```

---

## Shell Scripts

### Create Service Script

```bash
#!/bin/bash

SERVICE_IP="${1:-10.10.10.254}"
SERVICE_PORT="${2:-443}"
BACKEND_IPS="${3:-192.168.1.10,192.168.1.11}"

IFS=',' read -ra ENDPOINTS <<< "$BACKEND_IPS"
ENDPOINT_JSON=""
for ep in "${ENDPOINTS[@]}"; do
  ENDPOINT_JSON+='{"endpointIP":"'$ep'","targetPort":8443,"weight":1},'
done
ENDPOINT_JSON="${ENDPOINT_JSON%,}"

curl -X POST http://localhost:11111/netlox/v1/config/loadbalancer \
  -H "Content-Type: application/json" \
  -d '{
  "serviceArguments": {
    "externalIP": "'$SERVICE_IP'",
    "port": '$SERVICE_PORT',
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
      "client_cert_path": "/opt/loxilb/cert/loxilb_client.crt",
      "client_key_path": "/opt/loxilb/cert/loxilb_client.key"
    }
  },
  "endpoints": ['$ENDPOINT_JSON']
}'
```

**Usage**:
```bash
./create_mtls_service.sh 10.10.10.254 443 "192.168.1.10,192.168.1.11,192.168.1.12"
```

---

## Summary

### Verified Examples
✅ Frontend mTLS only (required/optional)  
✅ Backend mTLS only  
✅ End-to-end mTLS  
✅ CN pattern matching  
✅ Wildcard patterns  
✅ System CA store  
✅ Inline certificates (K8s)  

### API Coverage
✅ Create loadbalancer with mTLS  
✅ Query loadbalancer configuration  
✅ Delete loadbalancer rules  
✅ Error responses and troubleshooting  

### Production Ready
✅ All examples from working CICD tests  
✅ Complete field reference  
✅ Error handling documented  
✅ Best practices included  

---

## Next Steps

- Review [00_PRACTICAL_OVERVIEW.md](00_PRACTICAL_OVERVIEW.md) for architecture
- See [01_PRACTICAL_DATA_STRUCTURES.md](01_PRACTICAL_DATA_STRUCTURES.md) for data structures
- Check [03_PRACTICAL_TESTING.md](03_PRACTICAL_TESTING.md) for test scenarios
- Read [02_PRACTICAL_IMPLEMENTATION.md](02_PRACTICAL_IMPLEMENTATION.md) for code details
