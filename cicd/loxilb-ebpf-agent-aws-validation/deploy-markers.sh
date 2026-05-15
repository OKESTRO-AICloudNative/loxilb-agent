#!/usr/bin/env bash
# deploy-markers.sh — Build libvllm_markers.so locally and distribute the
# overlay (libvllm_markers.so + vllm_markers.py + markers_overlay.py +
# sitecustomize.py) to /opt/vllm-markers/ on every GPU node.
#
# Phase 8 Option B from ARCHITECTURE.md §5.4: exercises the agent's vLLM
# marker subsystem (Path C) without forking or rebuilding vLLM.
#
# This script is a NO-OP unless VLLM_MARKERS_OVERLAY_ENABLED is set.
# run-aws-cicd.sh calls it conditionally between deploy-vllm.sh and
# deploy-agent.sh when the env var is set.
#
# Manual invocation:
#   VLLM_MARKERS_OVERLAY_ENABLED=true ./deploy-markers.sh
#
# Prerequisites:
#   - GPU nodes provisioned and reachable (provision-aws-infra.sh complete)
#   - vLLM containers deployed (deploy-vllm.sh complete) — we will RESTART
#     the vLLM containers with the overlay bind-mounts at the end.
#   - Local toolchain to build libvllm_markers.so: gcc, make
#     (already required by the repo's own `make build-markers` target)

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"
OVERLAY_DIR="$SCRIPT_DIR/markers_overlay"

ENABLED="${VLLM_MARKERS_OVERLAY_ENABLED:-0}"
case "$ENABLED" in
  1|true|True|yes)
    :
    ;;
  *)
    echo "deploy-markers.sh: VLLM_MARKERS_OVERLAY_ENABLED is not set — skipping (this is fine)"
    exit 0
    ;;
esac

source "$SCRIPT_DIR/common_aws.sh"

echo "========================================"
echo " Deploy vLLM markers overlay (Option B)"
echo "========================================"
echo "  Target nodes : l3ep1 ($EP1_PUB), l3ep3 ($EP3_PUB)"
echo "  Overlay dir  : $OVERLAY_DIR"
echo "  Repo root    : $REPO_ROOT"
echo ""

# --- Step 1: build libvllm_markers.so locally ----------------------------
echo "[1/4] Building libvllm_markers.so locally..."
LIB_DIR="$REPO_ROOT/ai-framework-markers/vllm"
if [[ ! -d "$LIB_DIR" ]]; then
  echo "ERROR: $LIB_DIR not found — is this the right repo?" >&2
  exit 1
fi

(
  cd "$LIB_DIR"
  # Build only — don't run `make install` (that would touch host /usr/local/lib).
  # The Makefile's default `all` target builds libvllm_markers.so.
  make clean >/dev/null 2>&1 || true
  make
)

if [[ ! -f "$LIB_DIR/libvllm_markers.so" ]]; then
  echo "ERROR: libvllm_markers.so was not produced by make" >&2
  exit 1
fi
LIB_SIZE=$(du -h "$LIB_DIR/libvllm_markers.so" | awk '{print $1}')
echo "  Built: $LIB_DIR/libvllm_markers.so ($LIB_SIZE)"

# --- Step 2: stage overlay tarball ----------------------------------------
echo "[2/4] Staging overlay tarball..."
STAGE_DIR=$(mktemp -d -t vllm-markers-stage-XXXXXX)
trap 'rm -rf "$STAGE_DIR"' EXIT

cp "$LIB_DIR/libvllm_markers.so"            "$STAGE_DIR/libvllm_markers.so"
cp "$LIB_DIR/vllm_markers.py"               "$STAGE_DIR/vllm_markers.py"
cp "$OVERLAY_DIR/markers_overlay.py"        "$STAGE_DIR/markers_overlay.py"
cp "$OVERLAY_DIR/sitecustomize.py"          "$STAGE_DIR/sitecustomize.py"
cp "$OVERLAY_DIR/README.md"                 "$STAGE_DIR/README.md"

TARBALL="$STAGE_DIR/vllm-markers.tar"
tar -cf "$TARBALL" -C "$STAGE_DIR" \
  libvllm_markers.so vllm_markers.py markers_overlay.py sitecustomize.py README.md
TAR_SIZE=$(du -h "$TARBALL" | awk '{print $1}')
echo "  Staged: $TARBALL ($TAR_SIZE)"

# --- Step 3: distribute to each GPU node ----------------------------------
echo "[3/4] Distributing to GPU nodes..."
for idx in 1 3; do
  var="EP${idx}_PUB"
  ep_pub="${!var}"
  echo "  l3ep${idx} ($ep_pub)..."
  ssh "${SSH_OPTS[@]}" "ubuntu@${ep_pub}" "sudo mkdir -p /opt/vllm-markers && sudo chown ubuntu:ubuntu /opt/vllm-markers"
  scp "${SCP_OPTS[@]}" "$TARBALL" "ubuntu@${ep_pub}:/tmp/vllm-markers.tar"
  ssh "${SSH_OPTS[@]}" "ubuntu@${ep_pub}" "
    tar -xf /tmp/vllm-markers.tar -C /opt/vllm-markers/
    rm -f /tmp/vllm-markers.tar
    ls -la /opt/vllm-markers/
  "
done

# --- Step 4: detect Python version inside the vLLM container --------------
# The vllm/vllm-openai:v0.17.0 image ships Python 3.12 today, but if that
# changes the sitecustomize.py bind-mount target path needs to follow.
# deploy-vllm.sh reads this value from /opt/vllm-markers/.python_version
# on each GPU node when it restarts vLLM with the overlay mounts.
echo "[4/4] Detecting Python version inside vLLM container on l3ep1..."
PY_VER=$(ssh "${SSH_OPTS[@]}" ubuntu@"$EP1_PUB" \
  "docker run --rm $VLLM_IMAGE python3 -c 'import sys; print(f\"python{sys.version_info.major}.{sys.version_info.minor}\")'" \
  2>/dev/null | tail -1)

if [[ -z "$PY_VER" || ! "$PY_VER" =~ ^python3\.[0-9]+$ ]]; then
  echo "WARN: could not detect Python version inside vLLM container (got: $PY_VER). Defaulting to python3.12." >&2
  PY_VER="python3.12"
fi
echo "  vLLM container Python: $PY_VER"

# Write to BOTH GPU nodes so deploy-vllm.sh sees a consistent answer
for idx in 1 3; do
  var="EP${idx}_PUB"
  ep_pub="${!var}"
  ssh "${SSH_OPTS[@]}" "ubuntu@${ep_pub}" "echo '$PY_VER' > /opt/vllm-markers/.python_version"
done

# --- Done -----------------------------------------------------------------
echo ""
echo "========================================"
echo " Markers overlay distributed"
echo "========================================"
echo ""
echo "Files placed in /opt/vllm-markers/ on l3ep1 + l3ep3:"
echo "  libvllm_markers.so      (the 21 no-op uprobe attach points)"
echo "  vllm_markers.py         (ctypes shim — becomes vllm/markers.py inside the container)"
echo "  markers_overlay.py      (lazy meta-path finder + monkey-patches)"
echo "  sitecustomize.py        (Python startup hook)"
echo "  .python_version         ($PY_VER — used by deploy-vllm.sh)"
echo ""
echo "Next: ./deploy-vllm.sh will pick up VLLM_MARKERS_OVERLAY_ENABLED and"
echo "      bind-mount the overlay files into the vLLM containers."
echo ""
echo "If you ran this manually (vLLM already deployed), re-run deploy-vllm.sh"
echo "with the env var set to restart vLLM with the overlay mounts:"
echo ""
echo "  VLLM_MARKERS_OVERLAY_ENABLED=true ./deploy-vllm.sh"
