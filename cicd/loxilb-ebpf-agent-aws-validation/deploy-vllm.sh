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

# ---------------------------------------------------------------------------
# Phase 8 Option B — vLLM markers overlay
# ---------------------------------------------------------------------------
# When VLLM_MARKERS_OVERLAY_ENABLED is set, the vLLM container's docker run
# gets four extra bind-mounts (libvllm_markers.so, vllm_markers.py,
# markers_overlay.py, sitecustomize.py) plus an env var that triggers
# sitecustomize.py to install the lazy patcher.
# See cicd/loxilb-ebpf-agent-aws-validation/markers_overlay/README.md.
MARKERS_ENABLED="${VLLM_MARKERS_OVERLAY_ENABLED:-0}"
case "$MARKERS_ENABLED" in
  1|true|True|yes) MARKERS_ENABLED=1 ;;
  *)               MARKERS_ENABLED=0 ;;
esac

# Build the docker-run overlay-flag string. Empty when disabled.
build_markers_docker_args() {
  local node_pub="$1"
  if [[ "$MARKERS_ENABLED" != "1" ]]; then
    echo ""
    return 0
  fi
  # Read the Python version detected by deploy-markers.sh and stored in
  # /opt/vllm-markers/.python_version on each GPU node. Fallback to
  # python3.12 (vllm/vllm-openai:v0.17.0 default).
  local py_ver
  py_ver=$(ssh "${SSH_OPTS[@]}" ubuntu@"$node_pub" "cat /opt/vllm-markers/.python_version 2>/dev/null || echo python3.12")
  py_ver="${py_ver:-python3.12}"
  local sp="/usr/local/lib/${py_ver}/dist-packages"
  # F-08A fix (Phase 8 testbed): LD_PRELOAD libvllm_markers.so so the library
  # is mmap'd into every process the container forks — API server, EngineCore
  # workers, child shells, everything. This is the "fail-safe" mechanism that
  # decouples the agent's marker-discovery pipeline from the Python-side
  # overlay's monkey-patching correctness (F-08B, separate). With LD_PRELOAD,
  # the agent's auto-discovery scan reliably finds vLLM processes; if the
  # overlay also patches correctly, marker events fire. If the overlay
  # misbehaves, the .so is still present so external markers can be driven.
  # libvllm_markers.so is no-op-only (all vllm_mark_* functions return without
  # side effects), so LD_PRELOAD is safe — no behaviour change to vLLM itself.
  #
  # F-08B fix: sitecustomize.py is bind-mounted at /usr/lib/python3.12/
  # (stdlib path), NOT ${sp}/sitecustomize.py. Debian ships an empty
  # /usr/lib/python3.12/sitecustomize.py at sys.path index 2 that shadows
  # our dist-packages one at index 4 — Python finds the stdlib one first.
  # markers_overlay.py + vllm/markers.py are normal importable modules
  # and stay in dist-packages.
  cat <<EOF
-e VLLM_MARKERS_OVERLAY_ENABLED=1
-e LD_LIBRARY_PATH=/usr/local/lib
-e LD_PRELOAD=/usr/local/lib/libvllm_markers.so
-v /opt/vllm-markers/libvllm_markers.so:/usr/local/lib/libvllm_markers.so:ro
-v /opt/vllm-markers/markers_overlay.py:${sp}/markers_overlay.py:ro
-v /opt/vllm-markers/sitecustomize.py:/usr/lib/python3.12/sitecustomize.py:ro
-v /opt/vllm-markers/vllm_markers.py:${sp}/vllm/markers.py:ro
EOF
}

echo "Topology:"
echo "  llb1  (loxilb)        : $LLB_PUB ($LLB_PRIV)"
echo "  l3h1  (client)        : $CLIENT_PUB ($CLIENT_PRIV)"
echo "  l3ep1 (vLLM+agent)    : $EP1_PUB ($EP1_PRIV)"
echo "  l3ep3 (vLLM+agent)    : $EP3_PUB ($EP3_PRIV)"
echo "  vLLM image            : $VLLM_IMAGE"
echo "  loxilb image          : $LOXILB_IMAGE"
echo "  vLLM markers overlay  : $([ "$MARKERS_ENABLED" = "1" ] && echo "ENABLED (Option B)" || echo "disabled (Option A — stock vLLM)")"
echo ""

# When overlay enabled, fail fast if /opt/vllm-markers/ contents don't exist
if [[ "$MARKERS_ENABLED" = "1" ]]; then
  for idx in 1 3; do
    var="EP${idx}_PUB"; ep_pub="${!var}"
    missing=$(ssh "${SSH_OPTS[@]}" ubuntu@"$ep_pub" \
      'for f in libvllm_markers.so vllm_markers.py markers_overlay.py sitecustomize.py; do
         [ -f /opt/vllm-markers/$f ] || echo $f
       done' 2>/dev/null)
    if [[ -n "$missing" ]]; then
      echo "ERROR: VLLM_MARKERS_OVERLAY_ENABLED is set but /opt/vllm-markers/ is missing:" >&2
      echo "$missing" | sed 's/^/  /' >&2
      echo "Run ./deploy-markers.sh first (or omit VLLM_MARKERS_OVERLAY_ENABLED to disable Option B)." >&2
      exit 1
    fi
  done
fi


# --- Step 1: Start prefill vLLM on l3ep1:8100 ---
echo "[1/5] Starting vLLM prefill on l3ep1:8100..."
EP1_MARKER_ARGS=$(build_markers_docker_args "$EP1_PUB")
ssh "${SSH_OPTS[@]}" ubuntu@"$EP1_PUB" "
  docker rm -f vllm 2>/dev/null || true
  docker run -d --name vllm \
    --gpus all \
    --network host \
    -v /opt/vllm/hf_cache:/root/.cache/huggingface \
    -v /opt/vllm/logs:/var/log/vllm \
    $EP1_MARKER_ARGS \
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
EP3_MARKER_ARGS=$(build_markers_docker_args "$EP3_PUB")
ssh "${SSH_OPTS[@]}" ubuntu@"$EP3_PUB" "
  docker rm -f vllm 2>/dev/null || true
  docker run -d --name vllm \
    --gpus all \
    --network host \
    -v /opt/vllm/hf_cache:/root/.cache/huggingface \
    -v /opt/vllm/logs:/var/log/vllm \
    $EP3_MARKER_ARGS \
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
