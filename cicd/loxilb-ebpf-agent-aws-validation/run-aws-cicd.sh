#!/bin/bash
# run-aws-cicd.sh — Full AWS loxilb-ebpf-agent validation pipeline.
#
# Pipeline: provision → deploy-vllm → [deploy-markers] → deploy-agent →
#           pre-flight → Wave 0..6 validation → teardown.
#
# deploy-markers (Phase 8 Option B) runs ONLY when VLLM_MARKERS_OVERLAY_ENABLED
# is set. When set, it also restarts deploy-vllm.sh once more so the vLLM
# containers pick up the overlay bind-mounts.
#
# Mirrors cicd/vllm-loxilb-kvcache-aws-small/run-aws-cicd.sh in shape and
# operational discipline (auto-teardown on success, preserve-on-failure for
# SSH debug, SKIP_PROVISION / SKIP_TEARDOWN flags for iteration).

set -euo pipefail
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
source "$SCRIPT_DIR/common_aws.sh"

SKIP_PROVISION="${SKIP_PROVISION:-false}"
SKIP_TEARDOWN="${SKIP_TEARDOWN:-false}"
PRESERVE_ON_FAIL="${PRESERVE_ON_FAIL:-true}"
USE_SPOT="${USE_SPOT:-false}"
WAVES="${WAVES:-all}"     # "all" or comma-separated wave numbers, e.g. "0,1,2"
# Phase 8 Option B (see ARCHITECTURE.md §5.4 + markers_overlay/README.md)
MARKERS_ENABLED="${VLLM_MARKERS_OVERLAY_ENABLED:-0}"
case "$MARKERS_ENABLED" in
  1|true|True|yes) MARKERS_ENABLED=1 ;;
  *)               MARKERS_ENABLED=0 ;;
esac
export VLLM_MARKERS_OVERLAY_ENABLED="$MARKERS_ENABLED"

# Phase 09.7 — L5/L6 accuracy gate (Driver API uprobes + Path A enforcement)
ACCURACY_CHECK="${ACCURACY_CHECK:-true}"
case "$ACCURACY_CHECK" in
  1|true|True|yes) ACCURACY_CHECK=1 ;;
  *)               ACCURACY_CHECK=0 ;;
esac

# Total step count depends on which optional steps are on
TOTAL_STEPS=5
[ "$MARKERS_ENABLED" = "1" ] && TOTAL_STEPS=$((TOTAL_STEPS + 1))
[ "$ACCURACY_CHECK" = "1" ]  && TOTAL_STEPS=$((TOTAL_STEPS + 1))

echo "============================================"
echo "loxilb-ebpf-agent AWS Validation Pipeline"
echo "Date: $(date)"
echo "Mode: $([ \"$USE_SPOT\" = true ] && echo SPOT || echo ON-DEMAND)"
echo "Waves: $WAVES"
echo "vLLM markers overlay (Option B): $([ "$MARKERS_ENABLED" = "1" ] && echo ENABLED || echo disabled)"
echo "L5/L6 accuracy check (Phase 09.7):  $([ "$ACCURACY_CHECK" = "1" ] && echo ENABLED || echo disabled)"
echo "============================================"

PIPELINE_START=$(date +%s)
PIPELINE_OK=true

# Step 1: Provision
if [ "$SKIP_PROVISION" != "true" ]; then
    echo ""; echo "=== Step 1/$TOTAL_STEPS: Provision AWS Infrastructure ==="
    USE_SPOT="$USE_SPOT" "${SCRIPT_DIR}/provision-aws-infra.sh" || { echo "FATAL: Provisioning failed"; exit 1; }
else
    echo ""; echo "=== Step 1/$TOTAL_STEPS: Provision SKIPPED ==="
fi

# Step 2: Deploy vLLM + loxilb (no overlay yet — overlay needs nodes reachable first)
echo ""; echo "=== Step 2/$TOTAL_STEPS: Deploy vLLM + loxilb ==="
# When MARKERS_ENABLED=1 we run deploy-vllm.sh TWICE: first without overlay
# (since /opt/vllm-markers/ doesn't exist yet on the nodes), then again after
# deploy-markers.sh has populated it. The second run restarts vLLM with the
# overlay bind-mounts. This keeps the overlay path optional and clean.
VLLM_MARKERS_OVERLAY_ENABLED=0 "${SCRIPT_DIR}/deploy-vllm.sh" || { echo "FATAL: vLLM/loxilb deployment failed"; PIPELINE_OK=false; }

# Step 2.5 (conditional): Deploy markers overlay + restart vLLM with overlay
NEXT_STEP=3
if [ "$MARKERS_ENABLED" = "1" ] && $PIPELINE_OK; then
    echo ""; echo "=== Step ${NEXT_STEP}/$TOTAL_STEPS: Deploy vLLM markers overlay (Option B) ==="
    "${SCRIPT_DIR}/deploy-markers.sh" || { echo "ERROR: Markers overlay distribution failed"; PIPELINE_OK=false; }
    if $PIPELINE_OK; then
        echo ""
        echo "--- Restarting vLLM containers with overlay bind-mounts ---"
        VLLM_MARKERS_OVERLAY_ENABLED=1 "${SCRIPT_DIR}/deploy-vllm.sh" || { echo "ERROR: vLLM restart with overlay failed"; PIPELINE_OK=false; }
    fi
    NEXT_STEP=$((NEXT_STEP + 1))
fi

# Step 3 (or 4): Deploy agent
if $PIPELINE_OK; then
    echo ""; echo "=== Step ${NEXT_STEP}/$TOTAL_STEPS: Deploy loxilb-ebpf-agent ==="
    "${SCRIPT_DIR}/deploy-agent.sh" || { echo "ERROR: Agent deployment failed"; PIPELINE_OK=false; }
    NEXT_STEP=$((NEXT_STEP + 1))
fi

# Step 4 (or 5): Pre-flight
if $PIPELINE_OK; then
    echo ""; echo "=== Step ${NEXT_STEP}/$TOTAL_STEPS: Pre-flight Checks ==="
    "${SCRIPT_DIR}/pre-flight-check.sh" || { echo "ERROR: Pre-flight failed"; PIPELINE_OK=false; }
    NEXT_STEP=$((NEXT_STEP + 1))
fi

# Step 5 (or 6): Wave validation
if $PIPELINE_OK; then
    echo ""; echo "=== Step ${NEXT_STEP}/$TOTAL_STEPS: Wave validation ($WAVES) ==="
    if [ "$WAVES" = "all" ]; then
        "${SCRIPT_DIR}/run-aws-validation-agent.sh" --all || { echo "ERROR: Validation failed"; PIPELINE_OK=false; }
    else
        IFS=',' read -ra W <<< "$WAVES"
        for w in "${W[@]}"; do
            "${SCRIPT_DIR}/run-aws-validation-agent.sh" --wave "$w" || { echo "ERROR: Wave $w failed"; PIPELINE_OK=false; }
        done
    fi
    NEXT_STEP=$((NEXT_STEP + 1))
fi

# Step 6/7 (conditional): L5/L6 accuracy gate (Phase 09.7 — Driver API + Path A)
# Cross-validates every metric against NVML/nvidia-smi/real-vLLM-inference ground
# truth. The [Setup-Path-A] sub-step inside validate-l1-l4.sh restarts vLLM with
# the agent already attached so the cuMemAlloc_v2 burst at model load is captured
# (closes GAP-09.6-01: cuda_alloc_count > 0 under real inference).
if [ "$ACCURACY_CHECK" = "1" ] && $PIPELINE_OK; then
    echo ""; echo "=== Step ${NEXT_STEP}/$TOTAL_STEPS: L5/L6 accuracy gate (validate-l1-l4.sh --with-accuracy-check) ==="
    "${SCRIPT_DIR}/validate-l1-l4.sh" --with-accuracy-check --skip-l2 --keep-agent --keep-vllm \
        || { echo "ERROR: L5/L6 accuracy gate failed"; PIPELINE_OK=false; }
fi

# Summary
PIPELINE_END=$(date +%s)
DURATION=$((PIPELINE_END - PIPELINE_START))
echo ""
echo "============================================"
echo "Pipeline Duration: ${DURATION}s ($((DURATION / 60))m)"
echo "============================================"

if $PIPELINE_OK; then
    echo "PIPELINE: SUCCESS"
    if [ "$SKIP_TEARDOWN" != "true" ]; then
        echo ""; echo "=== Auto-teardown (success) ==="
        "${SCRIPT_DIR}/teardown-aws-testbed.sh" --yes || echo "WARN: Teardown had issues"
    fi
    exit 0
else
    echo "PIPELINE: FAILED"
    if [ "$PRESERVE_ON_FAIL" = "true" ]; then
        echo ""; echo "=== Infrastructure PRESERVED for debugging ==="
        echo "  Inspect:  ssh -i $KEY_PATH ubuntu@<ep_pub> 'docker logs gpu-agent'"
        echo "  Teardown: ${SCRIPT_DIR}/teardown-aws-testbed.sh --yes"
    else
        echo ""; echo "=== Teardown on failure ==="
        "${SCRIPT_DIR}/teardown-aws-testbed.sh" --yes || echo "WARN: Teardown had issues"
    fi
    exit 1
fi
