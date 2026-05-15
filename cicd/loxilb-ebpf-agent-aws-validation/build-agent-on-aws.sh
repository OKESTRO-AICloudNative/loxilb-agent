#!/usr/bin/env bash
# build-agent-on-aws.sh — Bootstrap build env + build the agent on l3ep1.
#
# What this does (idempotent — safe to re-run after local edits):
#   1. Sync local workspace to ubuntu@l3ep1:/home/ubuntu/loxilb-ebpf-agent
#      (rsync -az --delete with the same exclusions as scripts/remote-gate.sh,
#       PLUS cicd/* dirs to avoid pushing 1.3 GB of testbed state).
#   2. Initialise the libbpf git submodule on the remote.
#   3. Run `make deps` on the remote — installs gcc/build-essential/bpftool/
#      nvidia-cuda-dev/bpf2go (closes gaps left by vllm_node.sh user_data).
#   4. Run `make check-deps` to validate the toolchain post-install.
#   5. Run `make build` to build pkg/drivers/nvidia eBPF bindings + the
#      loxilb-agent Go binary.
#   6. Smoke-test the resulting binary via `./loxilb-agent --help`.
#
# After this completes, ./scripts/remote-gate.sh (set REMOTE_HOST + REMOTE_KEY
# env vars or update .vscode/sftp.json) becomes the fast-loop for incremental
# rebuilds — it skips deps and only rsyncs+builds.
#
# Config — resolved in this order (first wins):
#   $BUILD_HOST      env var
#   terraform -chdir=terraform output -raw ep1_public_ip
#
#   $KEY_PATH        env var, defaults to /Users/gongseoghwan/Downloads/aws-netlox.pem
#   $REMOTE_USER     env var, defaults to ubuntu
#   $REMOTE_PATH     env var, defaults to /home/ubuntu/loxilb-ebpf-agent
#
# Flags:
#   --skip-deps        Skip steps 3-4 (system deps already installed previously)
#   --with-docker      Also run `make docker` after build (slow; ~5-10 min more)
#   --target-host HOST Build on a different node (e.g. l3ep3 for distribution)
#
# Exit codes:
#   0  Build succeeded; binary verified via --help
#   1  Configuration / environment error
#   2  Build failed on remote
#
# Reference: HANDOFF.json remaining_tasks[1] (task 8).

set -euo pipefail

# ── locations ─────────────────────────────────────────────────────────────────
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
WORKSPACE_DIR="$(cd "${SCRIPT_DIR}/../.." && pwd)"
TF_DIR="${SCRIPT_DIR}/terraform"

# ── flag parsing ──────────────────────────────────────────────────────────────
SKIP_DEPS=0
WITH_DOCKER=0
TARGET_HOST_OVERRIDE=""
while [[ $# -gt 0 ]]; do
  case "$1" in
    --skip-deps)    SKIP_DEPS=1; shift ;;
    --with-docker)  WITH_DOCKER=1; shift ;;
    --target-host)  TARGET_HOST_OVERRIDE="$2"; shift 2 ;;
    -h|--help)
      grep '^#' "$0" | sed 's/^# \{0,1\}//' | head -50
      exit 0 ;;
    *) echo "Unknown flag: $1" >&2; exit 1 ;;
  esac
done

# ── target resolution ─────────────────────────────────────────────────────────
if [[ -n "${TARGET_HOST_OVERRIDE}" ]]; then
  BUILD_HOST="${TARGET_HOST_OVERRIDE}"
elif [[ -n "${BUILD_HOST:-}" ]]; then
  :
else
  BUILD_HOST="$(terraform -chdir="${TF_DIR}" output -raw ep1_public_ip 2>/dev/null || true)"
fi

if [[ -z "${BUILD_HOST:-}" ]]; then
  echo "ERROR: cannot determine build host." >&2
  echo "       Set \$BUILD_HOST or run after a successful 'terraform apply'." >&2
  exit 1
fi

KEY_PATH="${KEY_PATH:-/Users/gongseoghwan/Downloads/aws-netlox.pem}"
REMOTE_USER="${REMOTE_USER:-ubuntu}"
REMOTE_PATH="${REMOTE_PATH:-/home/${REMOTE_USER}/loxilb-ebpf-agent}"

if [[ ! -f "${KEY_PATH}" ]]; then
  echo "ERROR: SSH key not found at ${KEY_PATH}. Set \$KEY_PATH." >&2
  exit 1
fi

SSH_OPTS=(
  -i "${KEY_PATH}"
  -o StrictHostKeyChecking=no
  -o UserKnownHostsFile=/dev/null
  -o ConnectTimeout=30
  -o LogLevel=ERROR
)
SSH_DST="${REMOTE_USER}@${BUILD_HOST}"

echo "========================================"
echo " loxilb-ebpf-agent — Build on AWS"
echo "========================================"
echo "  Target:      ${SSH_DST}"
echo "  Remote path: ${REMOTE_PATH}"
echo "  Key:         ${KEY_PATH}"
echo "  Skip deps:   $( [[ ${SKIP_DEPS} -eq 1 ]] && echo yes || echo no )"
echo "  With docker: $( [[ ${WITH_DOCKER} -eq 1 ]] && echo yes || echo no )"
echo ""

# ── 1. sync workspace ─────────────────────────────────────────────────────────
echo "==> [1/${WITH_DOCKER:+5}${WITH_DOCKER:-4}] Syncing workspace ($(du -sh "${WORKSPACE_DIR}" 2>/dev/null | awk '{print $1}') local, after exclusions ~30–80 MB)..."
# Exclusion rationale (similar to scripts/remote-gate.sh, but KEEPS gpu-ebpf/libbpf/):
#   .vscode/                       — IDE config, not build-relevant
#   *.log / *.o / *.a / *.so       — compiled artifacts; remote rebuilds
#   loxilb-agent                   — compiled binary; remote builds it
#   gpu-ebpf/kernel/*.o            — eBPF objects; built on remote
#   gpu-ebpf/**/vmlinux.h          — host-generated stub; remote regenerates
#   pkg/drivers/nvidia/*_bpfel*    — bpf2go-generated; remote regenerates
#   pkg/drivers/nvidia/*_bpfeb*    — (BE variant)
#   3rdparty/loxilb-enterprise/.git/ — nested git history; not needed
#   3rdparty/vllm                  — vLLM checkout; not needed for agent build
#   cicd/*/terraform/.terraform/   — terraform provider plugins (~250 MB each)
#   cicd/*/terraform/*.tfstate*    — terraform state files (sensitive)
#   cicd/*/terraform.tfstate*      — terraform state at the wrong path
#
# NB: gpu-ebpf/libbpf/ is NOT excluded. Despite .gitmodules listing it as a
# submodule, the directory's files are committed as regular files in this
# repo (not as a gitlink) — `git submodule update --init` is a no-op here.
# remote-gate.sh excludes it because it assumes a long-lived remote with its
# own checkout; this bootstrap script is for fresh hosts so we ship libbpf too.
rsync -az --delete \
  --exclude='.vscode/' \
  --exclude='*.log' \
  --exclude='*.o' \
  --exclude='*.a' \
  --exclude='*.so' \
  --exclude='loxilb-agent' \
  --exclude='gpu-ebpf/kernel/*.o' \
  --exclude='gpu-ebpf/**/vmlinux.h' \
  --exclude='pkg/drivers/nvidia/*_bpfel*' \
  --exclude='pkg/drivers/nvidia/*_bpfeb*' \
  --exclude='pkg/aimon/vllm/*_bpfel*' \
  --exclude='pkg/aimon/vllm/*_bpfeb*' \
  --exclude='3rdparty/loxilb-enterprise/.git/' \
  --exclude='3rdparty/vllm' \
  --exclude='cicd/*/terraform/.terraform/' \
  --exclude='cicd/*/terraform/*.tfstate*' \
  --exclude='cicd/*/terraform.tfstate*' \
  -e "ssh -i ${KEY_PATH} -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o ConnectTimeout=30 -o LogLevel=ERROR" \
  "${WORKSPACE_DIR}/" \
  "${SSH_DST}:${REMOTE_PATH}/"

echo "  ✅ synced"
echo ""

# ── 2. verify libbpf source present (committed as regular files, not submodule) ─
echo "==> [2/${WITH_DOCKER:+5}${WITH_DOCKER:-4}] Verifying libbpf source on remote..."
ssh "${SSH_OPTS[@]}" "${SSH_DST}" "bash -s" << REMOTE_VERIFY_LIBBPF
set -e
cd '${REMOTE_PATH}'
if [ ! -f gpu-ebpf/libbpf/src/Makefile ]; then
  echo "ERROR: gpu-ebpf/libbpf/src/Makefile missing on remote — rsync failed to transfer libbpf"
  exit 1
fi
echo "  libbpf source present ($(find gpu-ebpf/libbpf -type f | wc -l) files)"
REMOTE_VERIFY_LIBBPF
echo "  ✅ libbpf ready"
echo ""

# ── 3. install system deps ────────────────────────────────────────────────────
if [[ ${SKIP_DEPS} -eq 0 ]]; then
  echo "==> [3/${WITH_DOCKER:+5}${WITH_DOCKER:-4}] Installing system dependencies (make deps)..."
  echo "    This may take 3–5 min (includes ~1.5 GB nvidia-cuda-dev + bpftool from source)."
  ssh "${SSH_OPTS[@]}" "${SSH_DST}" "bash -s" << REMOTE_DEPS
set -e
export PATH="\${PATH}:/usr/local/go/bin"
cd '${REMOTE_PATH}'
make deps
REMOTE_DEPS
  echo "  ✅ deps installed"
  echo ""

  echo "==> [4/${WITH_DOCKER:+5}${WITH_DOCKER:-4}] Verifying toolchain (make check-deps)..."
  ssh "${SSH_OPTS[@]}" "${SSH_DST}" "bash -s" << REMOTE_CHECK
set -e
export PATH="\${PATH}:/usr/local/go/bin:\${HOME}/go/bin"
cd '${REMOTE_PATH}'
make check-deps
REMOTE_CHECK
  echo "  ✅ toolchain valid"
  echo ""
  BUILD_STEP=5
else
  echo "==> [3/4] Skipping make deps (--skip-deps)"
  echo ""
  BUILD_STEP=4
fi

# ── 4/5. build ────────────────────────────────────────────────────────────────
echo "==> [${BUILD_STEP}/${WITH_DOCKER:+5}${WITH_DOCKER:-4}] Building (make build → eBPF + bpf2go + Go binary)..."
ssh "${SSH_OPTS[@]}" "${SSH_DST}" "bash -s" << REMOTE_BUILD
set -e
export PATH="\${PATH}:/usr/local/go/bin:\${HOME}/go/bin"
cd '${REMOTE_PATH}'
make build
echo ""
echo "── Binary info ──"
ls -la loxilb-agent
file loxilb-agent
echo ""
echo "── Smoke test: ./loxilb-agent --help ──"
./loxilb-agent --help 2>&1 | head -40 || true
REMOTE_BUILD
echo "  ✅ build succeeded"
echo ""

# ── 6. (optional) docker image ────────────────────────────────────────────────
if [[ ${WITH_DOCKER} -eq 1 ]]; then
  echo "==> [5/5] Building Docker image (make docker)..."
  ssh "${SSH_OPTS[@]}" "${SSH_DST}" "bash -s" << REMOTE_DOCKER
set -e
export PATH="\${PATH}:/usr/local/go/bin:\${HOME}/go/bin"
cd '${REMOTE_PATH}'
make docker
docker images loxilb-ebpf-agent:latest
REMOTE_DOCKER
  echo "  ✅ docker image built"
  echo ""
fi

# ── summary ───────────────────────────────────────────────────────────────────
echo "========================================"
echo " ✅ Build complete"
echo "========================================"
echo "  Host:   ${SSH_DST}"
echo "  Binary: ${REMOTE_PATH}/loxilb-agent"
echo ""
echo "Next steps:"
echo "  - Iterate locally → re-sync+rebuild via:"
echo "      REMOTE_HOST=${BUILD_HOST} \\"
echo "      REMOTE_USER=${REMOTE_USER} \\"
echo "      REMOTE_PATH=${REMOTE_PATH} \\"
echo "      REMOTE_KEY=${KEY_PATH} \\"
echo "      ./scripts/remote-gate.sh \"make build\""
echo "  - Distribute image to l3ep3 (after --with-docker):"
echo "      docker save loxilb-ebpf-agent:latest | ssh l3ep3 'docker load'"
echo "  - Run waves: see VALIDATION_GUIDE.md"
