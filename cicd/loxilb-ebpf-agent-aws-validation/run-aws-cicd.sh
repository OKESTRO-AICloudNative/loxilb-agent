#!/bin/bash
# run-aws-cicd.sh — Full AWS loxilb-ebpf-agent validation pipeline.
#
# Pipeline: provision → deploy-vllm → deploy-agent → pre-flight →
#           Wave 0..6 validation → teardown.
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

echo "============================================"
echo "loxilb-ebpf-agent AWS Validation Pipeline"
echo "Date: $(date)"
echo "Mode: $([ \"$USE_SPOT\" = true ] && echo SPOT || echo ON-DEMAND)"
echo "Waves: $WAVES"
echo "============================================"

PIPELINE_START=$(date +%s)
PIPELINE_OK=true

# Step 1: Provision
if [ "$SKIP_PROVISION" != "true" ]; then
    echo ""; echo "=== Step 1/5: Provision AWS Infrastructure ==="
    USE_SPOT="$USE_SPOT" "${SCRIPT_DIR}/provision-aws-infra.sh" || { echo "FATAL: Provisioning failed"; exit 1; }
else
    echo ""; echo "=== Step 1/5: Provision SKIPPED ==="
fi

# Step 2: Deploy vLLM + loxilb
echo ""; echo "=== Step 2/5: Deploy vLLM + loxilb ==="
"${SCRIPT_DIR}/deploy-vllm.sh" || { echo "FATAL: vLLM/loxilb deployment failed"; PIPELINE_OK=false; }

# Step 3: Deploy agent
if $PIPELINE_OK; then
    echo ""; echo "=== Step 3/5: Deploy loxilb-ebpf-agent ==="
    "${SCRIPT_DIR}/deploy-agent.sh" || { echo "ERROR: Agent deployment failed"; PIPELINE_OK=false; }
fi

# Step 4: Pre-flight
if $PIPELINE_OK; then
    echo ""; echo "=== Step 4/5: Pre-flight Checks ==="
    "${SCRIPT_DIR}/pre-flight-check.sh" || { echo "ERROR: Pre-flight failed"; PIPELINE_OK=false; }
fi

# Step 5: Wave validation
if $PIPELINE_OK; then
    echo ""; echo "=== Step 5/5: Wave validation ($WAVES) ==="
    if [ "$WAVES" = "all" ]; then
        "${SCRIPT_DIR}/run-aws-validation-agent.sh" --all || { echo "ERROR: Validation failed"; PIPELINE_OK=false; }
    else
        IFS=',' read -ra W <<< "$WAVES"
        for w in "${W[@]}"; do
            "${SCRIPT_DIR}/run-aws-validation-agent.sh" --wave "$w" || { echo "ERROR: Wave $w failed"; PIPELINE_OK=false; }
        done
    fi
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
