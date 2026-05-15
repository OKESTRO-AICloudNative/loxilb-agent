#!/usr/bin/env bash
# deploy-vllm.sh — Deploy vLLM containers + loxilb onto provisioned AWS nodes.
#
# Mirrors cicd/vllm-loxilb-kvcache-aws-small/deploy-vllm.sh but configures only
# the two LB rules this testbed needs:
#   :9000 — P/D disaggregation (l3ep1 prefill, l3ep3 decode)
#   :9001 — Baseline non-P/D round-robin (l3ep1 only) for Wave 4 routing-flip
#
# After this script completes, run ./deploy-agent.sh.

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

echo "========================================"
echo " Deploy vLLM + loxilb"
echo "========================================"

source "$SCRIPT_DIR/common_aws.sh"

echo "Topology:"
echo "  llb1  (loxilb)        : $LLB_PUB ($LLB_PRIV)"
echo "  l3h1  (client)        : $CLIENT_PUB ($CLIENT_PRIV)"
echo "  l3ep1 (vLLM+agent)    : $EP1_PUB ($EP1_PRIV)"
echo "  l3ep3 (vLLM+agent)    : $EP3_PUB ($EP3_PRIV)"
echo "  vLLM image            : $VLLM_IMAGE"
echo "  loxilb image          : $LOXILB_IMAGE"
echo ""

# --- Step 1: Start prefill vLLM on l3ep1:8100 ---
echo "[1/5] Starting vLLM prefill on l3ep1:8100..."
ssh "${SSH_OPTS[@]}" ubuntu@"$EP1_PUB" "
  docker rm -f vllm 2>/dev/null || true
  docker run -d --name vllm \
    --gpus all \
    --network host \
    -v /opt/vllm/hf_cache:/root/.cache/huggingface \
    -v /opt/vllm/logs:/var/log/vllm \
    --restart unless-stopped \
    $VLLM_IMAGE \
    --model Qwen/Qwen3-0.6B \
    --host 0.0.0.0 --port 8100 \
    --max-model-len 4096 \
    --gpu-memory-utilization 0.50 \
    --block-size 16
"
echo "  l3ep1: container started"

# --- Step 2: Start decode vLLM on l3ep3:8200 ---
echo "[2/5] Starting vLLM decode on l3ep3:8200..."
ssh "${SSH_OPTS[@]}" ubuntu@"$EP3_PUB" "
  docker rm -f vllm 2>/dev/null || true
  docker run -d --name vllm \
    --gpus all \
    --network host \
    -v /opt/vllm/hf_cache:/root/.cache/huggingface \
    -v /opt/vllm/logs:/var/log/vllm \
    --restart unless-stopped \
    $VLLM_IMAGE \
    --model Qwen/Qwen3-0.6B \
    --host 0.0.0.0 --port 8200 \
    --max-model-len 4096 \
    --gpu-memory-utilization 0.50 \
    --block-size 16
"
echo "  l3ep3: container started"

# --- Step 3: Wait for vLLM health (Qwen3-0.6B model load: ~5-10 min) ---
echo "[3/5] Waiting for both vLLM instances to be healthy..."
wait_vllm_all

# --- Step 4: Pull and start loxilb ---
echo "[4/5] Pulling and starting loxilb on llb1..."

if [[ -z "${GHCR_USER:-}" || -z "${GHCR_TOKEN:-}" ]]; then
  echo "ERROR: GHCR_USER and GHCR_TOKEN must be exported before running this script." >&2
  echo "  export GHCR_USER='your-github-username'" >&2
  echo "  export GHCR_TOKEN='your-ghcr-pat'" >&2
  exit 1
fi

ssh "${SSH_OPTS[@]}" ubuntu@"$LLB_PUB" \
  "echo '$GHCR_TOKEN' | docker login ghcr.io -u '$GHCR_USER' --password-stdin"
ssh "${SSH_OPTS[@]}" ubuntu@"$LLB_PUB" "docker pull $LOXILB_IMAGE"

ssh "${SSH_OPTS[@]}" ubuntu@"$LLB_PUB" "(docker stop loxilb && sleep 5 && docker rm loxilb) 2>/dev/null || true"
ssh "${SSH_OPTS[@]}" ubuntu@"$LLB_PUB" \
  "docker run -u root --cap-add SYS_ADMIN --restart unless-stopped --privileged \
   --network host -dit \
   -v /dev/log:/dev/log \
   -v /opt/loxilb/cert:/opt/loxilb/cert \
   -v /opt/loxilb/logs:/var/log/loxilb \
   --name loxilb \
   $LOXILB_IMAGE -p"

wait_loxilb_ready

# --- Step 5: Configure LB rules ---
echo "[5/5] Configuring LB rules..."
echo "  :9000 (P/D disagg)  →  l3ep1:8100 (prefill) + l3ep3:8200 (decode)"
echo "  :9001 (baseline)    →  l3ep1:8100 (single backend, for routing-flip)"

ssh "${SSH_OPTS[@]}" ubuntu@"$LLB_PUB" "
  curl -sS -X POST http://localhost:11111/netlox/v1/config/loadbalancer \
    -H 'Content-Type: application/json' \
    -d '{
      \"serviceArguments\": {
        \"externalIP\": \"$LLB_PRIV\", \"port\": 9000, \"protocol\": \"tcp\",
        \"sel\": 0, \"mode\": 4, \"security\": 0,
        \"pd_disagg_mode\": true, \"pd_cache_aware_mode\": false,
        \"pd_session_ttl_sec\": 30, \"host\": \"$LLB_PRIV\"
      },
      \"endpoints\": [
        {\"endpointIP\": \"$EP1_PRIV\", \"targetPort\": 8100, \"weight\": 1, \"ep_role\": 1, \"nixl_port\": 5600},
        {\"endpointIP\": \"$EP3_PRIV\", \"targetPort\": 8200, \"weight\": 1, \"ep_role\": 2, \"nixl_port\": 5600}
      ]
    }' > /dev/null
"
echo "  :9000 P/D LB rule configured"

ssh "${SSH_OPTS[@]}" ubuntu@"$LLB_PUB" "
  curl -sS -X POST http://localhost:11111/netlox/v1/config/loadbalancer \
    -H 'Content-Type: application/json' \
    -d '{
      \"serviceArguments\": {
        \"externalIP\": \"$LLB_PRIV\", \"port\": 9001, \"protocol\": \"tcp\",
        \"sel\": 0, \"mode\": 4, \"security\": 0,
        \"sse_mode\": true, \"pd_disagg_mode\": false, \"pd_cache_aware_mode\": false,
        \"host\": \"$LLB_PRIV\"
      },
      \"endpoints\": [
        {\"endpointIP\": \"$EP1_PRIV\", \"targetPort\": 8100, \"weight\": 1, \"ep_role\": 0}
      ]
    }' > /dev/null
"
echo "  :9001 baseline LB rule configured"

echo ""
echo "========================================"
echo " vLLM + loxilb deployment ready"
echo "========================================"
echo ""
echo "Next:"
echo "  ./deploy-agent.sh   # deploys loxilb-ebpf-agent on l3ep1 + l3ep3"
