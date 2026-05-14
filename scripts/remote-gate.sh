#!/usr/bin/env bash
# remote-gate.sh — sync loxilb-ebpf-agent workspace to remote testbed and run a command.
#
# ── Two-artifact build model ────────────────────────────────────────────────
# This project builds TWO distinct artifacts; both are needed:
#
#   1. eBPF programs + bpf2go Go bindings  →  make generate-ebpf
#      - Compiles gpu-ebpf/ C sources → .bpf.o files  (make subsys)
#      - Runs bpf2go to generate pkg/drivers/nvidia/cudatrace_x86_bpfel.go from those .o files
#      - Generated .go files are NOT committed to git; must exist before go build
#
#   2. loxilb-agent Go binary              →  go build  (or make build)
#      - Links against gpu-ebpf/kernel/libgpudp.a
#
#   'make build' calls generate-ebpf first, so a single 'make build' does both.
#
# ── One-time remote testbed setup (run manually before first 'make build') ──
#   git clone <repo> <remote_path>          # full repo needed for submodule support
#   git submodule update --init --recursive  # initialises gpu-ebpf/libbpf
#   ./scripts/remote-gate.sh "make deps"    # installs system pkgs + bpf2go
#   ./scripts/remote-gate.sh "make build-markers"  # builds libvllm_markers.so
#
# ── Common usage ────────────────────────────────────────────────────────────
#   ./scripts/remote-gate.sh "make build"              # full build (default)
#   ./scripts/remote-gate.sh "make generate-ebpf"      # eBPF + bpf2go only
#   ./scripts/remote-gate.sh "make test"
#   ./scripts/remote-gate.sh "go test ./..."
#   ./scripts/remote-gate.sh "make lint"
#   ./scripts/remote-gate.sh "GO_TEST_SCOPED"           # alias for go test ./...
#
# ── Config ──────────────────────────────────────────────────────────────────
# Read from .vscode/sftp.json or override with env vars:
#   REMOTE_HOST   REMOTE_USER   REMOTE_PATH   REMOTE_KEY

set -euo pipefail

# ── configuration ────────────────────────────────────────────────────────────
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
WORKSPACE_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
SFTP_JSON="${WORKSPACE_DIR}/.vscode/sftp.json"

# Parse sftp.json with Python (available on macOS without extra deps)
if [[ -f "${SFTP_JSON}" ]]; then
  REMOTE_HOST="${REMOTE_HOST:-$(python3 -c "import json; d=json.load(open('${SFTP_JSON}')); print(d['host'])")}"
  REMOTE_USER="${REMOTE_USER:-$(python3 -c "import json; d=json.load(open('${SFTP_JSON}')); print(d['username'])")}"
  REMOTE_PATH="${REMOTE_PATH:-$(python3 -c "import json; d=json.load(open('${SFTP_JSON}')); print(d['remotePath'])")}"
  REMOTE_KEY_RAW="$(python3 -c "import json; d=json.load(open('${SFTP_JSON}')); print(d.get('privateKeyPath',''))")"
  # Expand ~ in key path
  REMOTE_KEY="${REMOTE_KEY:-${REMOTE_KEY_RAW/\~/$HOME}}"
else
  echo "ERROR: .vscode/sftp.json not found and no env overrides set." >&2
  exit 1
fi

COMMAND="${1:-make build}"

# ── SSH options ───────────────────────────────────────────────────────────────
SSH_OPTS=(-o StrictHostKeyChecking=no -o ConnectTimeout=30)
[[ -n "${REMOTE_KEY}" ]] && SSH_OPTS+=(-i "${REMOTE_KEY}")

SSH_DST="${REMOTE_USER}@${REMOTE_HOST}"

# ── sync ─────────────────────────────────────────────────────────────────────
echo "==> Syncing workspace to ${SSH_DST}:${REMOTE_PATH} ..."
# Exclusion rationale:
#   *.o / *.a / *.so    — compiled artifacts; the remote builds its own
#   loxilb-agent        — compiled binary; built on remote
#   gpu-ebpf/kernel/*.o — eBPF object files built on remote by 'make subsys'
#   gpu-ebpf/libbpf/    — git submodule; remote must init with 'git submodule update'
#                         (remote testbed must have been set up via 'git clone')
#   gpu-ebpf/**/vmlinux.h — generated from BTF on the build host; a Darwin host
#                           falls back to a minimal stub which breaks the Linux
#                           BPF compile, so never sync vmlinux.h from local.
#   pkg/drivers/nvidia/*_bpfel* / *_bpfeb* — bpf2go-generated bindings (.go + .o);
#                                    remote-only, must survive rsync --delete.
#                                    Phase 7 PLUG-05 Plan B (D-04): the CUDA
#                                    uprobe bpf2go output relocated here from
#                                    pkg/gpumon/ with the uprobe source.
#   3rdparty/loxilb-enterprise/.git/ — nested git history; not needed for build
rsync -az --delete \
  --exclude='.git/' \
  --exclude='.vscode/' \
  --exclude='*.log' \
  --exclude='*.o' \
  --exclude='*.a' \
  --exclude='*.so' \
  --exclude='loxilb-agent' \
  --exclude='gpu-ebpf/kernel/*.o' \
  --exclude='gpu-ebpf/libbpf/' \
  --exclude='gpu-ebpf/**/vmlinux.h' \
  --exclude='pkg/drivers/nvidia/*_bpfel*' \
  --exclude='pkg/drivers/nvidia/*_bpfeb*' \
  --exclude='3rdparty/loxilb-enterprise/.git/' \
  --exclude='3rdparty/vllm' \
  -e "ssh ${SSH_OPTS[*]}" \
  "${WORKSPACE_DIR}/" \
  "${SSH_DST}:${REMOTE_PATH}/"

# ── run command on remote ─────────────────────────────────────────────────────
# Expand the special token GO_TEST_SCOPED to a plain go test command.
# (loxilb-ebpf-agent has no broken test packages to skip, so this runs all tests.)
if [[ "${COMMAND}" == *"GO_TEST_SCOPED"* ]]; then
  COMMAND="${COMMAND/GO_TEST_SCOPED/go test ./...}"
fi

echo "==> Running on remote: ${COMMAND}"
# Prepend Go binary path because SSH non-interactive shells do not source
# .bashrc/.zshrc, so /usr/local/go/bin is not on PATH by default.
ssh "${SSH_OPTS[@]}" "${SSH_DST}" \
  "export PATH=\"\${PATH}:/usr/local/go/bin\" && \
   cd '${REMOTE_PATH}' && ${COMMAND}"
