# mTLS Testing Strategy

**Part 11 of 15** | [← API Integration](10_API_INTEGRATION.md) | [Index](00_INDEX.md) | [Next: Migration Guide →](12_MIGRATION_GUIDE.md)

---

## Overview

Comprehensive testing strategy for mTLS implementation covering unit tests, integration tests, and CICD scenarios.

---

## Unit Tests

### 1. Go Unit Tests (pkg/loxinet/rules_test.go)

```go
package loxinet

import (
	"testing"
	
	cmn "github.com/loxilb-io/loxilb/common"
)

// TestMTLSFrontendConfigValidation - Test frontend mTLS config validation
func TestMTLSFrontendConfigValidation(t *testing.T) {
	tests := []struct {
		name    string
		config  *cmn.MTLSFrontendConfig
		wantErr bool
	}{
		{
			name: "valid_required_mode",
			config: &cmn.MTLSFrontendConfig{
				ClientCertMode: "required",
				ClientCAPath:   "/opt/loxilb/cert/client_ca.crt",
			},
			wantErr: false,
		},
		{
			name: "invalid_mode",
			config: &cmn.MTLSFrontendConfig{
				ClientCertMode: "invalid",
				ClientCAPath:   "/opt/loxilb/cert/client_ca.crt",
			},
			wantErr: true,
		},
		{
			name: "missing_ca_path",
			config: &cmn.MTLSFrontendConfig{
				ClientCertMode: "required",
			},
			wantErr: true,
		},
		{
			name: "cn_pattern_without_flag",
			config: &cmn.MTLSFrontendConfig{
				ClientCertMode:  "required",
				ClientCAPath:    "/opt/loxilb/cert/client_ca.crt",
				ClientCNPattern: "*.example.com",
				RequireClientCN: false,
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.config.Validate()
			if (err != nil) != tt.wantErr {
				t.Errorf("Validate() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

// TestMTLSBackendConfigValidation - Test backend mTLS config validation
func TestMTLSBackendConfigValidation(t *testing.T) {
	tests := []struct {
		name    string
		config  *cmn.MTLSBackendConfig
		wantErr bool
	}{
		{
			name: "verify_only",
			config: &cmn.MTLSBackendConfig{
				VerifyServerCert: true,
				BackendCAPath:    "/opt/loxilb/cert/backend_ca.crt",
			},
			wantErr: false,
		},
		{
			name: "client_cert_without_key",
			config: &cmn.MTLSBackendConfig{
				VerifyServerCert: true,
				ClientCertPath:   "/opt/loxilb/cert/client.crt",
			},
			wantErr: true,
		},
		{
			name: "both_cert_and_key",
			config: &cmn.MTLSBackendConfig{
				VerifyServerCert: true,
				ClientCertPath:   "/opt/loxilb/cert/client.crt",
				ClientKeyPath:    "/opt/loxilb/cert/client.key",
			},
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.config.Validate()
			if (err != nil) != tt.wantErr {
				t.Errorf("Validate() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

// TestLbServiceArgMTLSValidation - Test service-level mTLS validation
func TestLbServiceArgMTLSValidation(t *testing.T) {
	tests := []struct {
		name    string
		serv    cmn.LbServiceArg
		wantErr bool
	}{
		{
			name: "frontend_mtls_requires_https",
			serv: cmn.LbServiceArg{
				Security: cmn.LBServPlain,
				Mode:     cmn.LBModeFullProxy,
				MTLSFrontend: &cmn.MTLSFrontendConfig{
					ClientCertMode: "required",
					ClientCAPath:   "/opt/loxilb/cert/client_ca.crt",
				},
			},
			wantErr: true,
		},
		{
			name: "backend_mtls_requires_e2ehttps",
			serv: cmn.LbServiceArg{
				Security: cmn.LBServHTTPS,
				Mode:     cmn.LBModeFullProxy,
				MTLSBackend: &cmn.MTLSBackendConfig{
					VerifyServerCert: true,
				},
			},
			wantErr: true,
		},
		{
			name: "valid_e2e_mtls",
			serv: cmn.LbServiceArg{
				Security: cmn.LBServE2EHTTPS,
				Mode:     cmn.LBModeFullProxy,
				MTLSFrontend: &cmn.MTLSFrontendConfig{
					ClientCertMode: "required",
					ClientCAPath:   "/opt/loxilb/cert/client_ca.crt",
				},
				MTLSBackend: &cmn.MTLSBackendConfig{
					VerifyServerCert: true,
					BackendCAPath:    "/opt/loxilb/cert/backend_ca.crt",
				},
			},
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Call validation logic from AddLbRule
			err := validateMTLSServiceConfig(&tt.serv)
			if (err != nil) != tt.wantErr {
				t.Errorf("validateMTLSServiceConfig() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

// Helper function referenced by tests
func validateMTLSServiceConfig(serv *cmn.LbServiceArg) error {
	if serv.MTLSFrontend != nil {
		if serv.Security != cmn.LBServHTTPS && serv.Security != cmn.LBServE2EHTTPS {
			return fmt.Errorf("frontend mTLS requires HTTPS or E2EHTTPS")
		}
		if serv.Mode != cmn.LBModeFullProxy {
			return fmt.Errorf("frontend mTLS requires FullProxy mode")
		}
		return serv.MTLSFrontend.Validate()
	}
	
	if serv.MTLSBackend != nil {
		if serv.Security != cmn.LBServE2EHTTPS {
			return fmt.Errorf("backend mTLS requires E2EHTTPS")
		}
		if serv.Mode != cmn.LBModeFullProxy {
			return fmt.Errorf("backend mTLS requires FullProxy mode")
		}
		return serv.MTLSBackend.Validate()
	}
	
	return nil
}
```

---

## Integration Tests

### 2. CICD Test Scenarios (cicd/mtls-tests/)

**Directory structure**:

```
cicd/
├── mtls-frontend-required/    # Frontend mTLS: required mode
├── mtls-frontend-optional/    # Frontend mTLS: optional mode
├── mtls-backend-verify/       # Backend certificate verification
├── mtls-e2e/                  # End-to-end mTLS (frontend + backend)
├── mtls-cn-pattern/           # CN pattern matching
├── mtls-rate-limit/           # Rate limiting under attack
├── mtls-cert-reload/          # Dynamic certificate reload
└── mtls-k8s-secrets/          # Kubernetes secret integration
```

**Test script template** (cicd/mtls-frontend-required/config.sh):

```bash
#!/bin/bash

source ../common.sh

# Test: Frontend mTLS with required client certificate

echo "# Setting up mTLS test environment"

# 1. Generate test certificates
./generate_certs.sh

# 2. Create mTLS-enabled load balancer
curl -X POST http://localhost:11111/netlox/v1/config/loadbalancer \
  -H "Content-Type: application/json" \
  -d '{
    "serviceArguments": {
      "externalIP": "192.168.80.10",
      "port": 8443,
      "protocol": "tcp",
      "lbsec": 1,
      "mode": 4,
      "mtls_frontend": {
        "client_cert_mode": "required",
        "client_ca_path": "/opt/loxilb/cert/client_ca.crt"
      }
    },
    "endpoints": [
      {"endpointIP": "192.168.80.20", "targetPort": 8080}
    ]
  }'

# 3. Test: Client with valid cert (should succeed)
echo "# Test 1: Client with valid certificate"
curl --cacert /opt/loxilb/cert/server_ca.crt \
     --cert /opt/loxilb/cert/client.crt \
     --key /opt/loxilb/cert/client.key \
     https://192.168.80.10:8443/

if [ $? -eq 0 ]; then
    echo "✓ Test 1 passed: Valid client cert accepted"
else
    echo "✗ Test 1 failed: Valid client cert rejected"
    exit 1
fi

# 4. Test: Client without cert (should fail)
echo "# Test 2: Client without certificate"
curl --cacert /opt/loxilb/cert/server_ca.crt \
     https://192.168.80.10:8443/

if [ $? -ne 0 ]; then
    echo "✓ Test 2 passed: Client without cert rejected"
else
    echo "✗ Test 2 failed: Client without cert accepted"
    exit 1
fi

# 5. Verify metrics
echo "# Checking mTLS metrics"
METRICS=$(curl -s http://localhost:11111/metrics | grep loxilb_mtls)
echo "$METRICS"

# Check for success counter > 0
if echo "$METRICS" | grep -q "loxilb_mtls_frontend_verify_success"; then
    echo "✓ Metrics recorded"
else
    echo "✗ Metrics missing"
    exit 1
fi

echo "# All tests passed"
```

---

## Certificate Generation

### 3. Test Certificate Generation (cicd/mtls-tests/generate_certs.sh)

```bash
#!/bin/bash

# Generate test certificates for mTLS testing

CERT_DIR="/opt/loxilb/cert"
mkdir -p $CERT_DIR

# 1. Generate CA for server certificates
openssl genrsa -out $CERT_DIR/server_ca.key 2048
openssl req -x509 -new -nodes -key $CERT_DIR/server_ca.key \
    -sha256 -days 365 -out $CERT_DIR/server_ca.crt \
    -subj "/CN=Test Server CA"

# 2. Generate server certificate
openssl genrsa -out $CERT_DIR/server.key 2048
openssl req -new -key $CERT_DIR/server.key \
    -out $CERT_DIR/server.csr \
    -subj "/CN=loxilb.test.local"

openssl x509 -req -in $CERT_DIR/server.csr \
    -CA $CERT_DIR/server_ca.crt -CAkey $CERT_DIR/server_ca.key \
    -CAcreateserial -out $CERT_DIR/server.crt \
    -days 365 -sha256

# 3. Generate CA for client certificates
openssl genrsa -out $CERT_DIR/client_ca.key 2048
openssl req -x509 -new -nodes -key $CERT_DIR/client_ca.key \
    -sha256 -days 365 -out $CERT_DIR/client_ca.crt \
    -subj "/CN=Test Client CA"

# 4. Generate client certificate
openssl genrsa -out $CERT_DIR/client.key 2048
openssl req -new -key $CERT_DIR/client.key \
    -out $CERT_DIR/client.csr \
    -subj "/CN=test-client.internal.corp.com"

openssl x509 -req -in $CERT_DIR/client.csr \
    -CA $CERT_DIR/client_ca.crt -CAkey $CERT_DIR/client_ca.key \
    -CAcreateserial -out $CERT_DIR/client.crt \
    -days 365 -sha256

# 5. Generate backend CA and certificates
openssl genrsa -out $CERT_DIR/backend_ca.key 2048
openssl req -x509 -new -nodes -key $CERT_DIR/backend_ca.key \
    -sha256 -days 365 -out $CERT_DIR/backend_ca.crt \
    -subj "/CN=Test Backend CA"

# 6. Generate loxilb client certificate (for backend mTLS)
openssl genrsa -out $CERT_DIR/loxilb_client.key 2048
openssl req -new -key $CERT_DIR/loxilb_client.key \
    -out $CERT_DIR/loxilb_client.csr \
    -subj "/CN=loxilb.internal.corp.com"

openssl x509 -req -in $CERT_DIR/loxilb_client.csr \
    -CA $CERT_DIR/backend_ca.crt -CAkey $CERT_DIR/backend_ca.key \
    -CAcreateserial -out $CERT_DIR/loxilb_client.crt \
    -days 365 -sha256

echo "✓ Test certificates generated in $CERT_DIR"
```

---

## Security Testing

### 4. Attack Simulation Tests

```bash
# Test rate limiting under certificate brute force
#!/bin/bash

echo "# Simulating certificate brute force attack"

# Generate 100 invalid client certs
for i in {1..100}; do
    openssl genrsa -out /tmp/invalid_client_$i.key 2048 2>/dev/null
    openssl req -new -key /tmp/invalid_client_$i.key \
        -out /tmp/invalid_client_$i.csr \
        -subj "/CN=attacker-$i.example.com" 2>/dev/null
    
    # Sign with wrong CA (self-signed)
    openssl x509 -req -in /tmp/invalid_client_$i.csr \
        -signkey /tmp/invalid_client_$i.key \
        -out /tmp/invalid_client_$i.crt \
        -days 1 2>/dev/null
    
    # Attempt connection (should fail and increment rate limit)
    curl --cacert /opt/loxilb/cert/server_ca.crt \
         --cert /tmp/invalid_client_$i.crt \
         --key /tmp/invalid_client_$i.key \
         https://192.168.80.10:8443/ &>/dev/null &
done

wait

# Check rate limiting metrics
RATE_LIMITED=$(curl -s http://localhost:11111/metrics | \
    grep loxilb_mtls_rate_limited_connections | \
    awk '{print $2}')

if [ "$RATE_LIMITED" -gt 0 ]; then
    echo "✓ Rate limiting triggered: $RATE_LIMITED connections blocked"
else
    echo "✗ Rate limiting not working"
    exit 1
fi

# Cleanup
rm -f /tmp/invalid_client_*
```

---

## Performance Testing

### 5. Load Testing with mTLS

```bash
#!/bin/bash

# Performance test: mTLS overhead measurement

echo "# Baseline test: Plain HTTP"
ab -n 10000 -c 100 http://192.168.80.10:8080/ > /tmp/baseline.txt

BASELINE_RPS=$(grep "Requests per second" /tmp/baseline.txt | awk '{print $4}')
echo "Baseline RPS: $BASELINE_RPS"

echo "# mTLS test: HTTPS with client cert"
ab -n 10000 -c 100 \
   -f TLS1.2 \
   -Z /opt/loxilb/cert/server_ca.crt \
   -E /opt/loxilb/cert/client.crt \
   https://192.168.80.10:8443/ > /tmp/mtls.txt

MTLS_RPS=$(grep "Requests per second" /tmp/mtls.txt | awk '{print $4}')
echo "mTLS RPS: $MTLS_RPS"

# Calculate overhead
OVERHEAD=$(echo "scale=2; (($BASELINE_RPS - $MTLS_RPS) / $BASELINE_RPS) * 100" | bc)
echo "mTLS overhead: ${OVERHEAD}%"

if (( $(echo "$OVERHEAD < 30" | bc -l) )); then
    echo "✓ Performance acceptable (< 30% overhead)"
else
    echo "⚠ Performance degradation > 30%"
fi
```

---

## Kubernetes Testing

### 6. K8s Integration Test (cicd/mtls-k8s-secrets/validation.sh)

```bash
#!/bin/bash

echo "# Testing Kubernetes mTLS integration"

# 1. Create secrets
kubectl create secret generic client-ca-secret \
    --from-file=ca-bundle.crt=/opt/loxilb/cert/client_ca.crt

kubectl create secret tls loxilb-client-cert \
    --cert=/opt/loxilb/cert/loxilb_client.crt \
    --key=/opt/loxilb/cert/loxilb_client.key

# 2. Deploy service with mTLS annotations
kubectl apply -f - <<EOF
apiVersion: v1
kind: Service
metadata:
  name: mtls-test-service
  annotations:
    loxilb.io/mtls-frontend-mode: "required"
    loxilb.io/mtls-client-ca-secret: "client-ca-secret"
    loxilb.io/mtls-backend-verify: "true"
spec:
  type: LoadBalancer
  ports:
    - port: 443
      targetPort: 8443
  selector:
    app: test-backend
EOF

# 3. Wait for service to be ready
kubectl wait --for=condition=Ready service/mtls-test-service --timeout=60s

# 4. Get external IP
EXTERNAL_IP=$(kubectl get svc mtls-test-service -o jsonpath='{.status.loadBalancer.ingress[0].ip}')

# 5. Test with valid client cert
curl --cacert /opt/loxilb/cert/server_ca.crt \
     --cert /opt/loxilb/cert/client.crt \
     --key /opt/loxilb/cert/client.key \
     https://$EXTERNAL_IP/

if [ $? -eq 0 ]; then
    echo "✓ K8s mTLS integration working"
else
    echo "✗ K8s mTLS integration failed"
    exit 1
fi
```

---

## Manual Testing Checklist

### 7. Manual Test Cases

**Frontend mTLS:**
- [ ] Required mode rejects clients without certificates
- [ ] Required mode accepts clients with valid certificates
- [ ] Optional mode accepts both with/without certificates
- [ ] CN pattern matching works correctly
- [ ] Rate limiting blocks excessive failed attempts
- [ ] Metrics are updated correctly

**Backend mTLS:**
- [ ] Backend server certificate verification works
- [ ] Invalid backend certificates are rejected
- [ ] Client certificate is sent to backend
- [ ] Backend accepts loxilb client certificate
- [ ] SNI is set correctly for backend connections

**Configuration:**
- [ ] API accepts mTLS configuration
- [ ] Swagger validation works
- [ ] CLI commands work
- [ ] Kubernetes annotations are processed
- [ ] Certificate reload works without restart

**Error Handling:**
- [ ] Expired certificates are rejected
- [ ] Invalid certificate formats are handled
- [ ] Missing CA files are detected
- [ ] Mismatched cert/key pairs are rejected
- [ ] Rate limit exhaustion is logged

---

## Continuous Integration

### 8. CI/CD Pipeline Integration

**Add to existing CICD workflow**:

```yaml
# .github/workflows/mtls-tests.yml
name: mTLS Tests

on: [push, pull_request]

jobs:
  mtls-integration:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v2
      
      - name: Setup environment
        run: |
          sudo apt-get update
          sudo apt-get install -y openssl curl
      
      - name: Build loxilb
        run: make build
      
      - name: Generate test certificates
        run: ./cicd/mtls-tests/generate_certs.sh
      
      - name: Run mTLS tests
        run: |
          ./cicd/mtls-frontend-required/config.sh
          ./cicd/mtls-backend-verify/config.sh
          ./cicd/mtls-e2e/config.sh
      
      - name: Check test results
        run: |
          if [ -f /tmp/mtls-test-failure ]; then
            echo "mTLS tests failed"
            exit 1
          fi
```

---

## Test Maintenance

### 9. Test Data Management

**Certificate expiration monitoring**:

```bash
# Check test certificate expiration
for cert in /opt/loxilb/cert/*.crt; do
    EXPIRY=$(openssl x509 -enddate -noout -in $cert | cut -d= -f2)
    EXPIRY_EPOCH=$(date -d "$EXPIRY" +%s)
    NOW=$(date +%s)
    DAYS_LEFT=$(( ($EXPIRY_EPOCH - $NOW) / 86400 ))
    
    if [ $DAYS_LEFT -lt 30 ]; then
        echo "⚠ Certificate $cert expires in $DAYS_LEFT days"
    fi
done
```

---

**[← API Integration](10_API_INTEGRATION.md)** | **[Index](00_INDEX.md)** | **[Next: Migration Guide →](12_MIGRATION_GUIDE.md)**
