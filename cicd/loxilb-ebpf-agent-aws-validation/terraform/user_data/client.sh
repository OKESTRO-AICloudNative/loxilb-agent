#!/bin/bash
# =============================================================================
# client.sh — EC2 user_data bootstrap for the client / request driver (l3h1)
#
# Role:     Sends OpenAI-completions HTTP requests through loxilb,
#           runs gpu-burn driver remotely for Wave 4 saturation,
#           runs grpcurl/curl-based agent gRPC validation in Wave 1/4.
# Purpose:  Install Python, pip packages, grpcurl, curl, jq.
#
# Runs as root at first boot. No reboot needed.
# =============================================================================
set -e

exec > >(tee /var/log/user-data.log) 2>&1

echo "=== client bootstrap start: $(date -u) ==="

apt-get update
apt-get upgrade -y

# --- CLI tools ---
apt-get install -y curl python3 python3-pip git jq wget netcat-openbsd ca-certificates

# --- grpcurl (Wave 1 + Wave 4 gRPC checks) ---
GRPCURL_VERSION="1.9.1"
curl -fsSL \
  "https://github.com/fullstorydev/grpcurl/releases/download/v${GRPCURL_VERSION}/grpcurl_${GRPCURL_VERSION}_linux_x86_64.tar.gz" \
  -o /tmp/grpcurl.tgz
tar -xzf /tmp/grpcurl.tgz -C /usr/local/bin grpcurl
chmod +x /usr/local/bin/grpcurl
rm -f /tmp/grpcurl.tgz

# --- Python packages for inference clients + metric scraping ---
pip3 install httpx fastapi "uvicorn[standard]" requests

mkdir -p /tmp/benchmark /tmp/validation-out

echo "=== client bootstrap complete: $(date -u) ==="
echo 'client bootstrap complete' > /var/log/user-data-done.flag
