#!/bin/bash
# mTLS API Testing Script
# Usage: ./test_mtls_api.sh

set -e

LOXILB_URL="http://localhost:11111"
METRICS_URL="http://localhost:55000"

echo "==================================="
echo "mTLS API Testing Suite"
echo "==================================="

# Test 1: Frontend mTLS (Required)
echo ""
echo "Test 1: Creating frontend mTLS service (required client cert)..."
curl -X POST ${LOXILB_URL}/netlox/v1/config/loadbalancer \
  -H "Content-Type: application/json" \
  -d '{
  "serviceArguments": {
    "externalIP": "192.168.1.100",
    "port": 8443,
    "protocol": "tcp",
    "security": 1,
    "mode": 4,
    "sel": 0,
    "name": "mtls-frontend-test",
    "mtls_frontend": {
      "client_cert_mode": "required",
      "client_ca_path": "/opt/loxilb/cert/client_ca.crt",
      "require_client_cn": true,
      "client_cn_pattern": "*.test.local"
    }
  },
  "endpoints": [
    {
      "endpointIP": "10.10.10.10",
      "targetPort": 8080,
      "weight": 1
    }
  ]
}' && echo " ✓ Success"

sleep 2

# Test 2: Backend mTLS (Server verification)
echo ""
echo "Test 2: Creating backend mTLS service (server cert verification)..."
curl -X POST ${LOXILB_URL}/netlox/v1/config/loadbalancer \
  -H "Content-Type: application/json" \
  -d '{
  "serviceArguments": {
    "externalIP": "192.168.1.101",
    "port": 8444,
    "protocol": "tcp",
    "security": 2,
    "mode": 4,
    "sel": 0,
    "name": "mtls-backend-test",
    "mtls_backend": {
      "verify_server_cert": true,
      "backend_ca_path": "/opt/loxilb/cert/backend_ca.crt"
    }
  },
  "endpoints": [
    {
      "endpointIP": "10.10.10.20",
      "targetPort": 8443,
      "weight": 1
    }
  ]
}' && echo " ✓ Success"

sleep 2

# Test 3: Full E2E mTLS
echo ""
echo "Test 3: Creating full E2E mTLS service..."
curl -X POST ${LOXILB_URL}/netlox/v1/config/loadbalancer \
  -H "Content-Type: application/json" \
  -d '{
  "serviceArguments": {
    "externalIP": "192.168.1.102",
    "port": 8445,
    "protocol": "tcp",
    "security": 2,
    "mode": 4,
    "sel": 0,
    "name": "mtls-e2e-test",
    "mtls_frontend": {
      "client_cert_mode": "required",
      "client_ca_path": "/opt/loxilb/cert/client_ca.crt"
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
      "endpointIP": "10.10.10.30",
      "targetPort": 8443,
      "weight": 1
    }
  ]
}' && echo " ✓ Success"

sleep 2

# Verify services
echo ""
echo "==================================="
echo "Verifying created services..."
echo "==================================="
curl -s ${LOXILB_URL}/netlox/v1/config/loadbalancer/all | jq '.[] | {name: .serviceArguments.name, mtls_frontend: .serviceArguments.mtls_frontend, mtls_backend: .serviceArguments.mtls_backend}'

# Check metrics
echo ""
echo "==================================="
echo "Checking mTLS metrics..."
echo "==================================="
curl -s ${METRICS_URL}/metrics | grep "^mtls_" || echo "No mTLS metrics yet (need traffic)"

echo ""
echo "==================================="
echo "Test setup complete!"
echo "==================================="
echo ""
echo "Next steps:"
echo "1. Test with client: curl --cert client.crt --key client.key https://192.168.1.100:8443"
echo "2. Monitor metrics: watch 'curl -s ${METRICS_URL}/metrics | grep mtls'"
echo "3. Check logs: tail -f /var/log/loxilb.log | grep mTLS"
echo ""
echo "Cleanup: Run ./cleanup_mtls_test.sh"
