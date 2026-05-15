#!/bin/bash
# =============================================================================
# loxilb.sh — EC2 user_data bootstrap for the loxilb load balancer node (llb1)
#
# Role:     Production loxilb container — consumes the agent's gRPC :50051
#           in Wave 4 to make routing decisions.
# Purpose:  Install Docker; do NOT pull the GHCR loxilb image here
#           (GHCR_TOKEN must NOT be written into user_data — EC2 metadata
#           endpoint 169.254.169.254/latest/user-data is reachable without
#           auth from inside the VPC).
#
# Runs as root at first boot. No reboot needed.
# =============================================================================
set -e

exec > >(tee /var/log/user-data.log) 2>&1

echo "=== loxilb_node bootstrap start: $(date -u) ==="

apt-get update
apt-get upgrade -y

apt-get install -y ca-certificates curl gnupg lsb-release jq
mkdir -p /etc/apt/keyrings
curl -fsSL https://download.docker.com/linux/ubuntu/gpg \
  | gpg --dearmor -o /etc/apt/keyrings/docker.gpg
echo \
  "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/docker.gpg] https://download.docker.com/linux/ubuntu \
  $(lsb_release -cs) stable" | tee /etc/apt/sources.list.d/docker.list > /dev/null
apt-get update
apt-get install -y docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin
usermod -aG docker ubuntu
systemctl enable docker

# --- Prepare directories ---
mkdir -p /opt/loxilb/cert /opt/loxilb/logs
chown -R ubuntu:ubuntu /opt/loxilb

# NOTE: ghcr.io image pull is handled by deploy-vllm.sh after SSH login
# with GHCR_TOKEN — never embed credentials in user_data.

echo "=== loxilb_node bootstrap complete: $(date -u) ==="
echo 'loxilb_node bootstrap complete' > /var/log/user-data-done.flag
