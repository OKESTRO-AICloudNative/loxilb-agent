#!/usr/bin/env bash
# deploy-agent.sh — Build the loxilb-ebpf-agent locally, save its image, scp it
# to both GPU nodes, docker-load it, and run it as a container.
#
# v1.0 image distribution strategy (D-03):
#   - No registry push. `docker save` + `scp` + `docker load`.
#   - Promotion to GHCR happens in Phase 10 PKG-07.
#
# Prerequisites:
#   - Local `make docker-build` has produced loxilb/ebpf-agent:latest
#     (override with AGENT_IMAGE env var if a different tag is used).
#   - provision-aws-infra.sh has completed (GPU nodes reachable).
#
# Modes (controlled by AGENT_MODE env var):
#   AGENT_MODE=privileged   — Waves 1-5 default (--privileged + SYS_ADMIN)
#   AGENT_MODE=capabilities — Wave 6 K8S-07 dress rehearsal (CAP_BPF/PERFMON/NET_ADMIN, no --privileged)

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"

source "$SCRIPT_DIR/common_aws.sh"

AGENT_MODE="${AGENT_MODE:-privileged}"
AGENT_IMAGE_TAR="/tmp/loxilb-ebpf-agent.tar"

echo "========================================"
echo " Deploy loxilb-ebpf-agent"
echo "========================================"
echo "  Agent image : $AGENT_IMAGE"
echo "  Mode        : $AGENT_MODE"
echo "  Target nodes: l3ep1 ($EP1_PUB), l3ep3 ($EP3_PUB)"
echo ""

# --- Step 1: Verify the image exists locally ---
echo "[1/4] Verifying local agent image..."
if ! docker image inspect "$AGENT_IMAGE" >/dev/null 2>&1; then
  echo "ERROR: $AGENT_IMAGE not found locally." >&2
  echo "  Run 'make docker-build' in the repo root first, or override AGENT_IMAGE." >&2
  exit 1
fi
echo "  Found: $AGENT_IMAGE"

# --- Step 2: Save the image to a tarball ---
echo "[2/4] Saving agent image to tarball..."
docker save "$AGENT_IMAGE" -o "$AGENT_IMAGE_TAR"
TARBALL_SIZE=$(du -h "$AGENT_IMAGE_TAR" | awk '{print $1}')
echo "  Saved: $AGENT_IMAGE_TAR ($TARBALL_SIZE)"

# --- Step 3: scp + docker load on each GPU node ---
for idx in 1 3; do
  var="EP${idx}_PUB"
  ep_pub="${!var}"
  echo "[3/4] Distributing to l3ep${idx} ($ep_pub)..."
  scp "${SCP_OPTS[@]}" "$AGENT_IMAGE_TAR" "ubuntu@${ep_pub}:/tmp/loxilb-ebpf-agent.tar"
  ssh "${SSH_OPTS[@]}" "ubuntu@${ep_pub}" "docker load -i /tmp/loxilb-ebpf-agent.tar && rm -f /tmp/loxilb-ebpf-agent.tar"
  echo "  l3ep${idx}: image loaded"
done

# --- Step 4: Run the agent container in the requested mode ---
echo "[4/4] Starting agent containers ($AGENT_MODE mode)..."
agent_docker_run 1 "$AGENT_MODE"
agent_docker_run 3 "$AGENT_MODE"

# --- Wait for readiness ---
echo ""
echo "Waiting for agent /readyz on both nodes..."
wait_agent_all

# --- Local cleanup ---
rm -f "$AGENT_IMAGE_TAR"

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
