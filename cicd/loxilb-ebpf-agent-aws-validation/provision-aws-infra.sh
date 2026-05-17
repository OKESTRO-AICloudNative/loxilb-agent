#!/usr/bin/env bash
# provision-aws-infra.sh — Provision AWS infrastructure for the loxilb-ebpf-agent testbed.
#
# Creates 4 EC2 instances in the existing MainVPC (ap-northeast-2):
#   llb1   (t3.medium,   172.31.97.10) — loxilb LB :9000-9001 + REST :11111
#   l3h1   (t3.small,    172.31.97.11) — client + gpu-burn driver
#   l3ep1  (g5.xlarge,   172.31.97.21) — vLLM :8100 + AGENT :9090/:50051/:8888
#   l3ep3  (g5.xlarge,   172.31.97.31) — vLLM :8200 + AGENT :9090/:50051/:8888
#
# Idempotent: safe to run multiple times (terraform is idempotent).
# After completion, run: ./deploy-vllm.sh (then ./deploy-agent.sh)
#
# Prerequisites:
#   export TF_VAR_key_name="aws-netlox"
#   export TF_VAR_key_path="/path/to/aws-netlox.pem"
#   export TF_VAR_allowed_ssh_cidr="your.ip.addr/32"   # optional, defaults to 0.0.0.0/0
#   USE_SPOT=true                                      # optional, sets TF_VAR_use_spot=true
#
# AWS credentials must be configured (AWS_PROFILE or AWS_ACCESS_KEY_ID/etc.)

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TF_DIR="$SCRIPT_DIR/terraform"

USE_SPOT="${USE_SPOT:-false}"
if [[ "$USE_SPOT" == "true" ]]; then
  export TF_VAR_use_spot=true
  echo "Mode: SPOT instances (saves ~\$2/hr per g5.xlarge in ap-northeast-2)"
else
  export TF_VAR_use_spot=false
  echo "Mode: ON-DEMAND instances"
fi

echo "========================================"
echo " loxilb-ebpf-agent AWS — Provision Infra"
echo "========================================"
echo ""

# --- Step 1: Terraform init ---
echo "[1/3] Initializing Terraform..."
terraform -chdir="$TF_DIR" init -upgrade
echo ""

# --- Step 2: Terraform apply ---
echo "[2/3] Applying Terraform (creates 4 EC2 instances)..."
terraform -chdir="$TF_DIR" apply -auto-approve
echo ""

# --- Step 3: Wait for SSH + GPU readiness on all nodes ---
echo "[3/3] Waiting for all nodes to become ready..."
echo "  Note: GPU nodes reboot after driver install (~5-8 min)"
echo "  SSH wait timeout per node: ~35 min (70 × 30s)"
echo ""

source "$SCRIPT_DIR/common_aws.sh"
wait_ssh_all

# --- Summary ---
echo ""
echo "========================================"
echo " Infrastructure ready"
echo "========================================"
printf "  %-22s %-20s %s\n" "Node" "Public IP" "Private IP"
printf "  %-22s %-20s %s\n" "----" "---------" "----------"
printf "  %-22s %-20s %s\n" "llb1 (loxilb)"      "$LLB_PUB"    "$LLB_PRIV"
printf "  %-22s %-20s %s\n" "l3h1 (client)"      "$CLIENT_PUB" "$CLIENT_PRIV"
printf "  %-22s %-20s %s\n" "l3ep1 (vLLM+agent)" "$EP1_PUB"    "$EP1_PRIV"
printf "  %-22s %-20s %s\n" "l3ep3 (vLLM+agent)" "$EP3_PUB"    "$EP3_PRIV"
echo ""
echo "Next:"
echo "  ./deploy-vllm.sh   # deploys vLLM containers + loxilb"
echo "  ./deploy-agent.sh  # deploys the loxilb-ebpf-agent container"
