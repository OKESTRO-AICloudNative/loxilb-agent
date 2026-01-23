#!/bin/bash
# mTLS API Cleanup Script
# Usage: ./cleanup_mtls_test.sh

LOXILB_URL="http://localhost:11111"

echo "Cleaning up mTLS test services..."

# Delete test services
curl -X DELETE ${LOXILB_URL}/netlox/v1/config/loadbalancer/name/mtls-frontend-test && echo " ✓ Deleted mtls-frontend-test"
curl -X DELETE ${LOXILB_URL}/netlox/v1/config/loadbalancer/name/mtls-backend-test && echo " ✓ Deleted mtls-backend-test"
curl -X DELETE ${LOXILB_URL}/netlox/v1/config/loadbalancer/name/mtls-e2e-test && echo " ✓ Deleted mtls-e2e-test"

echo ""
echo "Cleanup complete!"
