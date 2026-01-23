# mTLS Configuration Model - API Design

**Part 2 of 15** | [← Architecture](01_ARCHITECTURE.md) | [Index](00_INDEX.md) | [Next: Security Model →](03_SECURITY_MODEL.md)

---

## Overview

This document defines the mTLS configuration API design, showing how operators configure different mTLS deployment scenarios through loxilb's REST API and CLI.

---

## Configuration Principles

1. **Backward Compatibility**: Existing `Security` field (LBServPlain/HTTPS/E2EHTTPS) remains unchanged
2. **Opt-in mTLS**: New optional fields for mTLS configuration
3. **Independent Controls**: Frontend and backend mTLS configured separately
4. **Sensible Defaults**: Works with minimal configuration

---

## Configuration Structure

### Go API Types (common/common.go)

```go
// LbServiceArg - Extended with mTLS support
type LbServiceArg struct {
    // Existing fields...
    ServIP          string `json:"externalIP"`
    ServPort        uint16 `json:"port"`
    Proto           string `json:"protocol"`
    Security        LBSec  `json:"lbsec"`  // Existing: Plain/HTTPS/E2EHTTPS
    Mode            LBMode `json:"mode"`
    
    // NEW: mTLS Configuration (optional)
    MTLSFrontend    *MTLSFrontendConfig `json:"mtls_frontend,omitempty"`
    MTLSBackend     *MTLSBackendConfig  `json:"mtls_backend,omitempty"`
}

// MTLSFrontendConfig - Client certificate verification
type MTLSFrontendConfig struct {
    // Client certificate requirement level
    ClientCertMode   string `json:"client_cert_mode"`  // "disabled", "optional", "required"
    
    // Client CA certificate bundle (PEM format)
    ClientCAPath     string `json:"client_ca_path,omitempty"`
    
    // Inline CA certificate data (alternative to path)
    ClientCACertData string `json:"client_ca_cert_data,omitempty"`
    
    // Optional: Require specific CN pattern in client cert
    RequireClientCN  bool   `json:"require_client_cn,omitempty"`
    ClientCNPattern  string `json:"client_cn_pattern,omitempty"`  // e.g., "*.example.com"
}

// MTLSBackendConfig - Backend server certificate verification + client cert
type MTLSBackendConfig struct {
    // Enable backend server certificate verification
    VerifyServerCert bool   `json:"verify_server_cert"`
    
    // Backend CA certificate bundle (PEM format)
    // If empty, uses system CA store (/etc/ssl/certs/)
    BackendCAPath    string `json:"backend_ca_path,omitempty"`
    
    // Client certificate for backend mTLS (loxilb authenticates to backend)
    ClientCertPath   string `json:"client_cert_path,omitempty"`
    ClientKeyPath    string `json:"client_key_path,omitempty"`
    
    // Optional: Inline certificate data
    ClientCertData   string `json:"client_cert_data,omitempty"`
    ClientKeyData    string `json:"client_key_data,omitempty"`
}
```

### Validation Rules

```go
// Validate validates MTLSFrontendConfig
func (m *MTLSFrontendConfig) Validate() error {
    // Validate client_cert_mode
    validModes := map[string]bool{
        "disabled": true,
        "optional": true,
        "required": true,
    }
    if !validModes[m.ClientCertMode] {
        return fmt.Errorf("invalid client_cert_mode: %s (must be disabled/optional/required)", 
                          m.ClientCertMode)
    }
    
    // If mode is not disabled, require CA path or data
    if m.ClientCertMode != "disabled" {
        if m.ClientCAPath == "" && m.ClientCACertData == "" {
            return fmt.Errorf("client_ca_path or client_ca_cert_data required when client_cert_mode is %s", 
                              m.ClientCertMode)
        }
        
        // If path provided, validate file exists
        if m.ClientCAPath != "" {
            if !fileExists(m.ClientCAPath) {
                return fmt.Errorf("client CA file not found: %s", m.ClientCAPath)
            }
        }
        
        // If data provided, validate PEM format
        if m.ClientCACertData != "" {
            if err := validatePEMFormat(m.ClientCACertData); err != nil {
                return fmt.Errorf("invalid client CA certificate data: %w", err)
            }
        }
    }
    
    // Validate CN pattern if required
    if m.RequireClientCN && m.ClientCNPattern == "" {
        return fmt.Errorf("client_cn_pattern required when require_client_cn is true")
    }
    
    return nil
}

// Validate validates MTLSBackendConfig
func (m *MTLSBackendConfig) Validate() error {
    // If client cert/key provided, both must be present
    hasCertPath := m.ClientCertPath != ""
    hasKeyPath := m.ClientKeyPath != ""
    hasCertData := m.ClientCertData != ""
    hasKeyData := m.ClientKeyData != ""
    
    if (hasCertPath || hasKeyPath) && !(hasCertPath && hasKeyPath) {
        return fmt.Errorf("both client_cert_path and client_key_path must be provided")
    }
    
    if (hasCertData || hasKeyData) && !(hasCertData && hasKeyData) {
        return fmt.Errorf("both client_cert_data and client_key_data must be provided")
    }
    
    // Validate file existence for path-based config
    if hasCertPath {
        if !fileExists(m.ClientCertPath) {
            return fmt.Errorf("client certificate file not found: %s", m.ClientCertPath)
        }
        if !fileExists(m.ClientKeyPath) {
            return fmt.Errorf("client key file not found: %s", m.ClientKeyPath)
        }
    }
    
    // Validate PEM format for data-based config
    if hasCertData {
        if err := validatePEMFormat(m.ClientCertData); err != nil {
            return fmt.Errorf("invalid client certificate data: %w", err)
        }
    }
    
    // Backend CA validation
    if m.VerifyServerCert && m.BackendCAPath != "" {
        if !fileExists(m.BackendCAPath) {
            // Try system CA paths as fallback
            systemCAs := []string{
                "/etc/ssl/certs/ca-certificates.crt",  // Debian/Ubuntu
                "/etc/pki/tls/certs/ca-bundle.crt",    // CentOS/RHEL
                "/etc/ssl/ca-bundle.pem",              // OpenSUSE
            }
            found := false
            for _, sysCA := range systemCAs {
                if fileExists(sysCA) {
                    m.BackendCAPath = sysCA
                    found = true
                    break
                }
            }
            if !found {
                return fmt.Errorf("backend CA file not found: %s", m.BackendCAPath)
            }
        }
    }
    
    return nil
}
```

---

## Configuration Scenarios

### Scenario 1: TLS Termination Only (No mTLS)

**Use Case**: Standard HTTPS load balancer with SSL offload

```json
{
  "service_arguments": {
    "externalIP": "10.10.10.254",
    "port": 443,
    "protocol": "tcp",
    "mode": "fullproxy",
    "lbsec": "https"
  },
  "endpoints": [
    {"endpointIP": "192.168.1.10", "targetPort": 8080},
    {"endpointIP": "192.168.1.11", "targetPort": 8080}
  ]
}
```

**Result**: Client → HTTPS → LoxiLB → HTTP → Backend

---

### Scenario 2: Frontend mTLS (Optional Client Cert)

**Use Case**: Accept connections with or without client certificates

```json
{
  "service_arguments": {
    "externalIP": "10.10.10.254",
    "port": 443,
    "protocol": "tcp",
    "mode": "fullproxy",
    "lbsec": "https",
    "mtls_frontend": {
      "client_cert_mode": "optional",
      "client_ca_path": "/opt/loxilb/cert/client_ca_bundle.crt"
    }
  },
  "endpoints": [
    {"endpointIP": "192.168.1.10", "targetPort": 8080}
  ]
}
```

**Result**: 
- Clients with valid cert → Accepted
- Clients without cert → Accepted
- Clients with invalid cert → Rejected

---

### Scenario 3: Frontend mTLS (Required Client Cert)

**Use Case**: Zero-trust gateway, only authenticated clients allowed

```json
{
  "service_arguments": {
    "externalIP": "10.10.10.254",
    "port": 443,
    "protocol": "tcp",
    "mode": "fullproxy",
    "lbsec": "https",
    "mtls_frontend": {
      "client_cert_mode": "required",
      "client_ca_path": "/opt/loxilb/cert/client_ca_bundle.crt",
      "require_client_cn": true,
      "client_cn_pattern": "*.corp.example.com"
    }
  },
  "endpoints": [
    {"endpointIP": "192.168.1.10", "targetPort": 8080}
  ]
}
```

**Result**:
- Clients with valid cert matching CN pattern → Accepted
- Clients without cert → Rejected (TLS handshake fails)
- Clients with invalid cert → Rejected
- Clients with cert not matching CN pattern → Rejected

---

### Scenario 4: Backend mTLS (Server Cert Verification Only)

**Use Case**: Verify backend server identity, loxilb authenticates to backend with cert

```json
{
  "service_arguments": {
    "externalIP": "10.10.10.254",
    "port": 443,
    "protocol": "tcp",
    "mode": "fullproxy",
    "lbsec": "e2ehttps",
    "mtls_backend": {
      "verify_server_cert": true,
      "backend_ca_path": "/opt/loxilb/cert/backend_ca_bundle.crt"
    }
  },
  "endpoints": [
    {"endpointIP": "192.168.1.10", "targetPort": 8443}
  ]
}
```

**Result**: Client → HTTPS → LoxiLB → HTTPS (verify backend) → Backend

---

### Scenario 5: Backend mTLS (Full - Server Verification + Client Cert)

**Use Case**: Backend requires mTLS, loxilb authenticates with client cert

```json
{
  "service_arguments": {
    "externalIP": "10.10.10.254",
    "port": 443,
    "protocol": "tcp",
    "mode": "fullproxy",
    "lbsec": "e2ehttps",
    "mtls_backend": {
      "verify_server_cert": true,
      "backend_ca_path": "/opt/loxilb/cert/backend_ca_bundle.crt",
      "client_cert_path": "/opt/loxilb/cert/loxilb_client.crt",
      "client_key_path": "/opt/loxilb/cert/loxilb_client.key"
    }
  },
  "endpoints": [
    {"endpointIP": "192.168.1.10", "targetPort": 8443}
  ]
}
```

**Result**: LoxiLB presents client cert to backend, backend authenticates loxilb

---

### Scenario 6: End-to-End mTLS (Full Zero-Trust)

**Use Case**: Complete mutual authentication on both sides

```json
{
  "service_arguments": {
    "externalIP": "10.10.10.254",
    "port": 443,
    "protocol": "tcp",
    "mode": "fullproxy",
    "lbsec": "e2ehttps",
    "mtls_frontend": {
      "client_cert_mode": "required",
      "client_ca_path": "/opt/loxilb/cert/client_ca_bundle.crt"
    },
    "mtls_backend": {
      "verify_server_cert": true,
      "backend_ca_path": "/opt/loxilb/cert/backend_ca_bundle.crt",
      "client_cert_path": "/opt/loxilb/cert/loxilb_client.crt",
      "client_key_path": "/opt/loxilb/cert/loxilb_client.key"
    }
  },
  "endpoints": [
    {"endpointIP": "192.168.1.10", "targetPort": 8443}
  ]
}
```

**Result**: Full mTLS on both frontend and backend

---

## CLI Command Examples

### loxicmd Integration

```bash
# Scenario 1: TLS Termination (no mTLS)
loxicmd create lb 10.10.10.254 --tcp=443:8080 \
  --endpoints=192.168.1.10:8080,192.168.1.11:8080 \
  --mode=fullproxy \
  --security=https

# Scenario 2: Frontend mTLS (optional)
loxicmd create lb 10.10.10.254 --tcp=443:8080 \
  --endpoints=192.168.1.10:8080 \
  --mode=fullproxy \
  --security=https \
  --mtls-frontend-mode=optional \
  --mtls-client-ca=/opt/loxilb/cert/client_ca_bundle.crt

# Scenario 3: Frontend mTLS (required)
loxicmd create lb 10.10.10.254 --tcp=443:8080 \
  --endpoints=192.168.1.10:8080 \
  --mode=fullproxy \
  --security=https \
  --mtls-frontend-mode=required \
  --mtls-client-ca=/opt/loxilb/cert/client_ca_bundle.crt \
  --mtls-require-cn \
  --mtls-client-cn-pattern="*.corp.example.com"

# Scenario 4: Backend mTLS (verify only)
loxicmd create lb 10.10.10.254 --tcp=443:8443 \
  --endpoints=192.168.1.10:8443 \
  --mode=fullproxy \
  --security=e2ehttps \
  --mtls-backend-verify \
  --mtls-backend-ca=/opt/loxilb/cert/backend_ca_bundle.crt

# Scenario 5: Backend mTLS (full)
loxicmd create lb 10.10.10.254 --tcp=443:8443 \
  --endpoints=192.168.1.10:8443 \
  --mode=fullproxy \
  --security=e2ehttps \
  --mtls-backend-verify \
  --mtls-backend-ca=/opt/loxilb/cert/backend_ca_bundle.crt \
  --mtls-backend-client-cert=/opt/loxilb/cert/loxilb_client.crt \
  --mtls-backend-client-key=/opt/loxilb/cert/loxilb_client.key

# Scenario 6: End-to-End mTLS
loxicmd create lb 10.10.10.254 --tcp=443:8443 \
  --endpoints=192.168.1.10:8443 \
  --mode=fullproxy \
  --security=e2ehttps \
  --mtls-frontend-mode=required \
  --mtls-client-ca=/opt/loxilb/cert/client_ca_bundle.crt \
  --mtls-backend-verify \
  --mtls-backend-ca=/opt/loxilb/cert/backend_ca_bundle.crt \
  --mtls-backend-client-cert=/opt/loxilb/cert/loxilb_client.crt \
  --mtls-backend-client-key=/opt/loxilb/cert/loxilb_client.key
```

---

## Kubernetes Integration (kube-loxilb)

### Service Annotation Pattern

```yaml
apiVersion: v1
kind: Service
metadata:
  name: myapp-mtls
  annotations:
    loxilb.io/lbmode: "fullproxy"
    loxilb.io/liveness: "yes"
    
    # Frontend mTLS configuration
    loxilb.io/mtls-frontend-mode: "required"
    loxilb.io/mtls-client-ca: "client-ca-secret"  # Secret name
    
    # Backend mTLS configuration
    loxilb.io/mtls-backend-verify: "true"
    loxilb.io/mtls-backend-ca: "backend-ca-secret"
    loxilb.io/mtls-backend-client-cert: "loxilb-client-cert-secret"
spec:
  type: LoadBalancer
  selector:
    app: myapp
  ports:
  - port: 443
    targetPort: 8443
    protocol: TCP
```

### Certificate Secret Format

```yaml
# Client CA Bundle Secret
apiVersion: v1
kind: Secret
metadata:
  name: client-ca-secret
  namespace: kube-system
type: Opaque
data:
  ca-bundle.crt: <base64-encoded-ca-bundle>

---
# Backend CA Bundle Secret
apiVersion: v1
kind: Secret
metadata:
  name: backend-ca-secret
  namespace: kube-system
type: Opaque
data:
  ca-bundle.crt: <base64-encoded-ca-bundle>

---
# LoxiLB Client Certificate Secret (for backend mTLS)
apiVersion: v1
kind: Secret
metadata:
  name: loxilb-client-cert-secret
  namespace: kube-system
type: kubernetes.io/tls
data:
  tls.crt: <base64-encoded-cert>
  tls.key: <base64-encoded-key>
```

---

## REST API Specification (OpenAPI)

### Swagger Definition Update

```yaml
# api/swagger.yml

paths:
  /config/loadbalancer:
    post:
      summary: Create or update load balancer rule with mTLS support
      parameters:
        - name: attr
          in: body
          required: true
          schema:
            $ref: '#/definitions/LoadBalancerModel'

definitions:
  LoadBalancerModel:
    type: object
    properties:
      service_arguments:
        $ref: '#/definitions/LoadBalancerService'
      endpoints:
        type: array
        items:
          $ref: '#/definitions/LoadBalancerEndpoint'
  
  LoadBalancerService:
    type: object
    properties:
      externalIP:
        type: string
      port:
        type: integer
      protocol:
        type: string
      mode:
        type: string
        enum: [default, onearm, fullnat, dsr, fullproxy, hostonearm]
      lbsec:
        type: string
        enum: [plain, https, e2ehttps]
      
      # NEW: mTLS Frontend Configuration
      mtls_frontend:
        $ref: '#/definitions/MTLSFrontendConfig'
      
      # NEW: mTLS Backend Configuration
      mtls_backend:
        $ref: '#/definitions/MTLSBackendConfig'
  
  MTLSFrontendConfig:
    type: object
    properties:
      client_cert_mode:
        type: string
        enum: [disabled, optional, required]
        description: Client certificate requirement level
      client_ca_path:
        type: string
        description: Path to client CA bundle (PEM format)
      client_ca_cert_data:
        type: string
        description: Inline client CA certificate data (base64-encoded PEM)
      require_client_cn:
        type: boolean
        description: Require specific CN pattern in client certificate
      client_cn_pattern:
        type: string
        description: Required CN pattern (e.g., "*.example.com")
  
  MTLSBackendConfig:
    type: object
    properties:
      verify_server_cert:
        type: boolean
        description: Enable backend server certificate verification
      backend_ca_path:
        type: string
        description: Path to backend CA bundle (defaults to system CAs)
      client_cert_path:
        type: string
        description: Path to client certificate for backend mTLS
      client_key_path:
        type: string
        description: Path to client private key for backend mTLS
      client_cert_data:
        type: string
        description: Inline client certificate data (base64-encoded PEM)
      client_key_data:
        type: string
        description: Inline client key data (base64-encoded PEM)
```

---

## Configuration Best Practices

### 1. Certificate File Organization

```
/opt/loxilb/cert/
├── rootCA.crt                      # System root CA (existing)
├── server.crt                      # Frontend server cert (existing)
├── server.key                      # Frontend server key (existing)
│
├── client_ca_bundle.crt            # NEW: Default client CA bundle
├── backend_ca_bundle.crt           # NEW: Default backend CA bundle
├── loxilb_client.crt               # NEW: LoxiLB client cert (for backend mTLS)
├── loxilb_client.key               # NEW: LoxiLB client key
│
└── example.com/                    # Per-hostname configuration
    ├── server.crt                  # SNI-specific server cert
    ├── server.key                  # SNI-specific server key
    ├── client_ca_bundle.crt        # SNI-specific client CA
    └── backend_ca_bundle.crt       # SNI-specific backend CA
```

### 2. CA Bundle Format

```pem
-----BEGIN CERTIFICATE-----
MIIDXTCCAkWgAwIBAgIJAKL0UG... (Root CA)
-----END CERTIFICATE-----
-----BEGIN CERTIFICATE-----
MIIDXTCCAkWgAwIBAgIJAKL0UG... (Intermediate CA)
-----END CERTIFICATE-----
```

### 3. Security Recommendations

- **Required mode for production**: Use `client_cert_mode: "required"` for production zero-trust
- **Separate CA bundles**: Don't mix client and backend CAs
- **Regular rotation**: Rotate certificates before expiry (monitor with Prometheus)
- **Private key protection**: Restrict permissions to 0600
- **CN validation**: Enable `require_client_cn` for additional security

### 4. Performance Optimization

- **Session resumption**: Enable TLS session tickets
- **Connection pooling**: Use persistent backend connections
- **Certificate caching**: LoxiLB caches SSL_CTX (no reload on each connection)

---

## Configuration Compatibility Matrix

| Security Mode | Frontend mTLS | Backend mTLS | Valid | Notes |
|---------------|---------------|--------------|-------|-------|
| plain | N/A | N/A | ✅ | HTTP only, no TLS |
| https | disabled | N/A | ✅ | TLS termination |
| https | optional | N/A | ✅ | Optional client cert |
| https | required | N/A | ✅ | Mandatory client cert |
| https | Any | verify | ❌ | **Invalid**: Backend is HTTP in HTTPS mode |
| e2ehttps | disabled | disabled | ✅ | E2E TLS, no verification |
| e2ehttps | disabled | verify | ✅ | Backend cert verification |
| e2ehttps | disabled | verify + client_cert | ✅ | Backend mTLS |
| e2ehttps | optional | verify + client_cert | ✅ | Frontend optional, backend mTLS |
| e2ehttps | required | verify + client_cert | ✅ | **Full E2E mTLS** |

---

**[← Architecture](01_ARCHITECTURE.md)** | **[Index](00_INDEX.md)** | **[Next: Security Model →](03_SECURITY_MODEL.md)**
