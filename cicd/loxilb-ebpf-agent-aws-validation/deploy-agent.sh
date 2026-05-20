#!/usr/bin/env bash
# deploy-agent.sh — Build the agent on l3ep1, distribute image to l3ep3, run containers.
#
# Phase 09.7+ remote-build flow (replaces pre-09.7 local-docker-save flow):
#
#   1. build-agent-on-aws.sh --with-docker  on l3ep1
#        → rsync workspace → make deps → make build → make docker
#        → produces loxilb-ebpf-agent:latest on l3ep1 (Makefile `dock=` var)
#   2. docker save | ssh l3ep3 docker load
#        → fans the image from l3ep1 to l3ep3 (no local docker needed)
#   3. agent_docker_run N <mode>  on each GPU node
#
# Why remote build?
#   - PROJECT.md §Constraints D-07: the agent has eBPF C source, kernel-version-
#     matched headers, libnvidia-ml CGO, and //go:build linux gates — macOS
#     cannot produce the production artifact correctly. The Linux remote-gate
#     is the binding build target.
#   - This avoids requiring Docker Desktop on operator macOS workstations.
#
# Image distribution strategy (D-03):
#   - No registry push. docker save | ssh docker load (l3ep1 → l3ep3).
#   - Promotion to GHCR happens in Phase 10 PKG-07.
#
# Prerequisites:
#   - provision-aws-infra.sh has completed (GPU nodes reachable).
#   - SSH key path resolvable (TF_VAR_key_path or terraform output).
#
# Modes (controlled by AGENT_MODE env var):
#   AGENT_MODE=privileged   — Waves 1-5 default (--privileged + SYS_ADMIN)
#   AGENT_MODE=capabilities — Wave 6 K8S-07 dress rehearsal
#                             (CAP_BPF/PERFMON/NET_ADMIN/SYS_PTRACE/SYS_ADMIN, no --privileged)
#
# Flags:
#   SKIP_BUILD=true    Skip the remote build step (image already on l3ep1)

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"

source "$SCRIPT_DIR/common_aws.sh"

AGENT_MODE="${AGENT_MODE:-privileged}"
SKIP_BUILD="${SKIP_BUILD:-false}"

echo "========================================"
echo " Deploy loxilb-ebpf-agent (remote-build flow)"
echo "========================================"
echo "  Agent image : $AGENT_IMAGE"
echo "  Mode        : $AGENT_MODE"
echo "  Build host  : l3ep1 ($EP1_PUB)"
echo "  Target nodes: l3ep1 ($EP1_PUB), l3ep3 ($EP3_PUB)"
echo "  Skip build  : $SKIP_BUILD"
echo ""

# --- Step 1: Build agent + docker image on l3ep1 ---
if [[ "$SKIP_BUILD" != "true" ]]; then
  echo "[1/4] Building agent + Docker image on l3ep1..."
  # build-agent-on-aws.sh handles: rsync workspace → make deps → make build → make docker
  KEY_PATH="$KEY_PATH" "${SCRIPT_DIR}/build-agent-on-aws.sh" --with-docker \
    || { echo "ERROR: build-agent-on-aws.sh failed" >&2; exit 1; }
  echo ""
else
  echo "[1/4] Build SKIPPED (SKIP_BUILD=true) — assuming $AGENT_IMAGE already on l3ep1"
fi

# --- Step 2: Verify image exists on l3ep1 ---
echo "[2/4] Verifying $AGENT_IMAGE on l3ep1..."
if ! ssh "${SSH_OPTS[@]}" "ubuntu@${EP1_PUB}" "docker image inspect $AGENT_IMAGE >/dev/null 2>&1"; then
  echo "ERROR: $AGENT_IMAGE not found on l3ep1." >&2
  echo "  Re-run without SKIP_BUILD=true, or check the build output." >&2
  exit 1
fi
echo "  ✅ Image present on l3ep1"

# --- Step 3: Fan out the image from l3ep1 to l3ep3 ---
echo "[3/4] Fanning image l3ep1 → l3ep3 (docker save | ssh docker load)..."
# Pipe over SSH — no intermediate tarball on local disk, no local docker needed.
# Use the EP1 private IP to keep transfer inside the VPC.
ssh "${SSH_OPTS[@]}" "ubuntu@${EP1_PUB}" \
  "docker save $AGENT_IMAGE | gzip -1" \
  | ssh "${SSH_OPTS[@]}" "ubuntu@${EP3_PUB}" \
    "gunzip | docker load" \
  || { echo "ERROR: image fan-out l3ep1 → l3ep3 failed" >&2; exit 1; }
echo "  ✅ Image distributed to l3ep3"

# Verify on l3ep3
if ! ssh "${SSH_OPTS[@]}" "ubuntu@${EP3_PUB}" "docker image inspect $AGENT_IMAGE >/dev/null 2>&1"; then
  echo "ERROR: $AGENT_IMAGE not found on l3ep3 after fan-out." >&2
  exit 1
fi
echo "  ✅ Image verified on l3ep3"

# --- Step 4: Run the agent container in the requested mode ---
echo "[4/4] Starting agent containers ($AGENT_MODE mode)..."
agent_docker_run 1 "$AGENT_MODE"
agent_docker_run 3 "$AGENT_MODE"

# --- Wait for readiness ---
echo ""
echo "Waiting for agent /readyz on both nodes..."
wait_agent_all

echo ""
echo "========================================"
echo " Agent deployment ready"
echo "========================================"
echo ""
echo "Sanity checks:"
echo "  ssh -i $KEY_PATH ubuntu@$EP1_PUB 'curl -s http://localhost:9090/healthz'"
echo "  ssh -i $KEY_PATH ubuntu@$EP1_PUB 'curl -s http://localhost:9090/readyz'"
echo "  ssh -i $KEY_PATH ubuntu@$EP1_PUB 'curl -s http://localhost:9090/metrics | head -50'"
echo ""
echo "Next: ./pre-flight-check.sh"
