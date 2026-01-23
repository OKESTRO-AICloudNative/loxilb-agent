# mTLS API Integration

**Part 10 of 15** | [← Metrics & Monitoring](09_METRICS_MONITORING.md) | [Index](00_INDEX.md) | [Next: Testing Strategy →](11_TESTING_STRATEGY.md)

---

## Overview

API integration for mTLS configuration using Swagger-based auto-generation.

---

## Swagger Schema Updates

### 1. Update swagger.yml (api/swagger.yml)

**Add mTLS definitions to `LoadbalanceEntry`**:

```yaml
definitions:
  # Existing LoadbalanceEntry...
  
  MTLSFrontendConfig:
    type: object
    properties:
      client_cert_mode:
        type: string
        enum: [disabled, optional, required]
        description: "Client certificate requirement level"
      client_ca_path:
        type: string
        description: "Path to client CA certificate bundle"
      client_ca_cert_data:
        type: string
        description: "Base64-encoded CA certificate data (alternative to path)"
      require_client_cn:
        type: boolean
        description: "Require specific CN pattern"
      client_cn_pattern:
        type: string
        description: "CN pattern for validation (e.g., *.corp.example.com)"
  
  MTLSBackendConfig:
    type: object
    properties:
      verify_server_cert:
        type: boolean
        description: "Enable backend server certificate verification"
      backend_ca_path:
        type: string
        description: "Path to backend CA bundle (empty = system CA)"
      client_cert_path:
        type: string
        description: "Path to loxilb client certificate"
      client_key_path:
        type: string
        description: "Path to loxilb client private key"
      client_cert_data:
        type: string
        description: "Base64-encoded client certificate (alternative)"
      client_key_data:
        type: string
        description: "Base64-encoded client key (alternative)"
  
  # Update LoadbalanceEntry to include mTLS
  LoadbalanceEntry:
    type: object
    properties:
      # ... existing fields ...
      mtls_frontend:
        $ref: '#/definitions/MTLSFrontendConfig'
        description: "Frontend mTLS configuration (optional)"
      mtls_backend:
        $ref: '#/definitions/MTLSBackendConfig'
        description: "Backend mTLS configuration (optional)"
```

---

## REST API Endpoints

### 2. Existing Endpoints (No New Paths Required)

**mTLS configuration uses existing load balancer API**:

```
POST /netlox/v1/config/loadbalancer
```

**Request body includes mTLS fields**:

```json
{
  "serviceArguments": {
    "externalIP": "192.168.1.100",
    "port": 443,
    "protocol": "tcp",
    "lbsec": 1,
    "mode": 4,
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
  "endpoints": [...]
}
```

---

## Handler Implementation

### 3. API Handler Updates (api/restapi/handler/loadbalancer.go)

**Update existing handler to process mTLS fields**:

```go
// Existing ConfigPostLoadbalancer handler
func ConfigPostLoadbalancer(w http.ResponseWriter, r *http.Request) {
	// Existing parsing...
	var lbModel api.LoadbalanceEntry
	if err := json.NewDecoder(r.Body).Decode(&lbModel); err != nil {
		// Error handling...
		return
	}
	
	// Convert to common.LbServiceArg
	lbArgs := common.LbServiceArg{
		// Existing fields...
		ServIP:   lbModel.ServiceArguments.ExternalIP,
		ServPort: lbModel.ServiceArguments.Port,
		// ...
		
		// mTLS fields (auto-mapped by Swagger generator)
		MTLSFrontend: convertMTLSFrontend(lbModel.ServiceArguments.MTLSFrontend),
		MTLSBackend:  convertMTLSBackend(lbModel.ServiceArguments.MTLSBackend),
	}
	
	// Existing validation and rule creation...
	ret, err := apiHooks.NetLbRuleAdd(&lbArgs, endpoints, secIPs, allowedSources)
	// ...
}

// Helper converters
func convertMTLSFrontend(apiCfg *api.MTLSFrontendConfig) *common.MTLSFrontendConfig {
	if apiCfg == nil {
		return nil
	}
	return &common.MTLSFrontendConfig{
		ClientCertMode:    apiCfg.ClientCertMode,
		ClientCAPath:      apiCfg.ClientCAPath,
		ClientCACertData:  apiCfg.ClientCACertData,
		RequireClientCN:   apiCfg.RequireClientCN,
		ClientCNPattern:   apiCfg.ClientCNPattern,
	}
}

func convertMTLSBackend(apiCfg *api.MTLSBackendConfig) *common.MTLSBackendConfig {
	if apiCfg == nil {
		return nil
	}
	return &common.MTLSBackendConfig{
		VerifyServerCert:  apiCfg.VerifyServerCert,
		BackendCAPath:     apiCfg.BackendCAPath,
		ClientCertPath:    apiCfg.ClientCertPath,
		ClientKeyPath:     apiCfg.ClientKeyPath,
		ClientCertData:    apiCfg.ClientCertData,
		ClientKeyData:     apiCfg.ClientKeyData,
	}
}
```

---

## CLI Examples

### 4. loxicmd Integration

**Add mTLS support to loxicmd** (examples):

```bash
# Basic frontend mTLS (required)
loxicmd create lb 192.168.1.100:443 tcp \
  --mode=fullproxy \
  --lbsec=https \
  --mtls-frontend-mode=required \
  --mtls-client-ca=/opt/loxilb/cert/client_ca.crt

# Backend mTLS with client cert
loxicmd create lb 192.168.1.100:443 tcp \
  --mode=fullproxy \
  --lbsec=e2ehttps \
  --mtls-backend-verify=true \
  --mtls-backend-ca=/opt/loxilb/cert/backend_ca.crt \
  --mtls-backend-cert=/opt/loxilb/cert/loxilb_client.crt \
  --mtls-backend-key=/opt/loxilb/cert/loxilb_client.key

# Both frontend and backend mTLS
loxicmd create lb 192.168.1.100:443 tcp \
  --mode=fullproxy \
  --lbsec=e2ehttps \
  --mtls-frontend-mode=required \
  --mtls-client-ca=/opt/loxilb/cert/client_ca.crt \
  --mtls-client-cn-pattern="*.internal.corp.com" \
  --mtls-backend-verify=true \
  --mtls-backend-ca=/opt/loxilb/cert/backend_ca.crt
```

---

## Kubernetes Annotations

### 5. kube-loxilb Annotations

**Add mTLS annotations to kube-loxilb**:

```yaml
apiVersion: v1
kind: Service
metadata:
  name: secure-service
  annotations:
    # Frontend mTLS
    loxilb.io/mtls-frontend-mode: "required"
    loxilb.io/mtls-client-ca-secret: "client-ca-secret"
    loxilb.io/mtls-client-cn-pattern: "*.internal.corp.com"
    
    # Backend mTLS
    loxilb.io/mtls-backend-verify: "true"
    loxilb.io/mtls-backend-ca-secret: "backend-ca-secret"
    loxilb.io/mtls-backend-client-secret: "loxilb-client-cert"
spec:
  type: LoadBalancer
  ports:
    - port: 443
      targetPort: 8443
```

**Secret format**:

```yaml
# Client CA secret
apiVersion: v1
kind: Secret
metadata:
  name: client-ca-secret
type: Opaque
data:
  ca-bundle.crt: <base64-encoded-ca-bundle>

# Backend client cert secret
apiVersion: v1
kind: Secret
metadata:
  name: loxilb-client-cert
type: kubernetes.io/tls
data:
  tls.crt: <base64-encoded-cert>
  tls.key: <base64-encoded-key>
```

---

## API Response Format

### 6. GET Response Example

**GET /netlox/v1/config/loadbalancer/all** includes mTLS info:

```json
{
  "lbAttr": [
    {
      "serviceArguments": {
        "externalIP": "192.168.1.100",
        "port": 443,
        "lbsec": 1,
        "mtls_frontend": {
          "client_cert_mode": "required",
          "client_ca_path": "/opt/loxilb/cert/client_ca.crt",
          "require_client_cn": true,
          "client_cn_pattern": "*.internal.corp.com"
        },
        "mtls_backend": {
          "verify_server_cert": true,
          "backend_ca_path": "/opt/loxilb/cert/backend_ca.crt"
        }
      }
    }
  ]
}
```

---

## Validation

### 7. API-Level Validation (api/restapi/handler/validation.go)

```go
// Validate mTLS configuration at API layer
func validateMTLSConfig(lbArgs *common.LbServiceArg) error {
	// Frontend validation
	if lbArgs.MTLSFrontend != nil {
		if lbArgs.Security != common.LBServHTTPS && 
		   lbArgs.Security != common.LBServE2EHTTPS {
			return errors.New("mtls_frontend requires lbsec=https or e2ehttps")
		}
		if lbArgs.Mode != common.LBModeFullProxy {
			return errors.New("mtls_frontend requires mode=fullproxy")
		}
	}
	
	// Backend validation
	if lbArgs.MTLSBackend != nil {
		if lbArgs.Security != common.LBServE2EHTTPS {
			return errors.New("mtls_backend requires lbsec=e2ehttps")
		}
		if lbArgs.Mode != common.LBModeFullProxy {
			return errors.New("mtls_backend requires mode=fullproxy")
		}
	}
	
	return nil
}
```

---

**[← Metrics & Monitoring](09_METRICS_MONITORING.md)** | **[Index](00_INDEX.md)** | **[Next: Testing Strategy →](11_TESTING_STRATEGY.md)**
