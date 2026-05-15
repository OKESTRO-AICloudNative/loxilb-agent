#!/usr/bin/env bash
# teardown-aws-testbed.sh — Stop containers and destroy AWS infrastructure.
#
# Mirrors cicd/vllm-loxilb-kvcache-aws-small/teardown-aws-testbed.sh.

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TF_DIR="$SCRIPT_DIR/terraform"

SKIP_CONFIRM="${1:-}"

if [[ "$SKIP_CONFIRM" != "--yes" ]]; then
  echo "This will:"
  echo "  - Stop gpu-agent + vllm containers on l3ep1/l3ep3"
  echo "  - Stop the loxilb container on llb1"
  echo "  - Destroy all AWS infrastructure (subnet, EC2 instances, etc.)"
  echo ""
  read -r -p "Continue? [y/N] " confirm
  if [[ "$confirm" != "y" && "$confirm" != "Y" ]]; then
    echo "Aborted."
    exit 0
  fi
fi

echo "========================================"
echo " loxilb-ebpf-agent AWS — Teardown"
echo "========================================"

TF_SSH_OPTS=(-o StrictHostKeyChecking=no -o ConnectTimeout=10 -o BatchMode=yes)

echo "[1/3] Stopping containers (best effort)..."
if source "$SCRIPT_DIR/common_aws.sh" 2>/dev/null; then
  TF_SSH_OPTS+=(-i "$KEY_PATH")

  if [[ -n "${LLB_PUB:-}" ]]; then
    ssh "${TF_SSH_OPTS[@]}" ubuntu@"$LLB_PUB" 'docker rm -f loxilb 2>/dev/null; echo loxilb stopped' 2>/dev/null || \
      echo "  WARN: could not reach llb1"
  fi

  for var in EP1_PUB EP3_PUB; do
    ep_pub="${!var:-}"
    if [[ -n "$ep_pub" ]]; then
      ssh "${TF_SSH_OPTS[@]}" ubuntu@"$ep_pub" 'docker rm -f gpu-agent vllm gpu-burn 2>/dev/null; echo containers stopped' 2>/dev/null || \
        echo "  WARN: could not reach ${var%_PUB}"
    fi
  done
else
  echo "  WARN: could not source common_aws.sh — proceeding to terraform destroy"
fi

echo ""
echo "[2/3] terraform destroy..."
terraform -chdir="$TF_DIR" destroy -auto-approve

echo ""
echo "[3/3] Done."
echo "========================================"
echo " All AWS resources destroyed."
echo "========================================"
