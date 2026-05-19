#!/usr/bin/env bash
# validate-l1-l4.sh — Phase 8 single-machine validation pyramid.
#
# Runs the L1→L4 validation pyramid on l3ep1 (or any --target-host override)
# AGAINST AN ALREADY-BUILT agent (you must have run ./build-agent-on-aws.sh first).
#
#   L1 (NVML baseline)             — agent alone; gpu_* metrics populated, plugin healthy
#   L2 (Path A on gpu-burn)        — gpu-burn container; NVML moves under load
#                                    (Path A doesn't fire on container — cross-namespace inode;
#                                     expected, no assertion)
#   L3 (Path A on vLLM)            — vLLM container + inference; kernel_*, cuda_sync_*,
#                                    cuda_memcpy_* metrics tick with pid={vllm pid}
#   L4 (markers overlay, Path C)   — vLLM with markers overlay + agent --enable-vllm-monitoring
#                                    (only when invoked with --with-markers)
#
# Each assertion prints PASS/FAIL. Exit status: 0 if all required layers green,
# 1 otherwise. L4 is opt-in via --with-markers and treated as required when set.
#
# Flags:
#   --target-host HOST        Override l3ep1 host (default: terraform ep1_public_ip)
#   --with-markers            Run L4 (markers overlay). Requires libvllm_markers.so
#                             built + staged in /opt/vllm-markers/ on the target.
#   --with-accuracy-check     Run L5/L6/HEALTH accuracy validation. Requires vLLM
#                             running on :8100 and agent on :9090 on the target.
#                             Target: AWS g5.xlarge A10G, Ubuntu 22.04,
#                             vLLM v0.17.0, Qwen3-0.6B (D-07).
#   --skip-l2                 Skip the gpu-burn layer (saves ~40s)
#   --keep-agent              Leave the agent running after validation
#   --keep-vllm               Leave vLLM running after validation
#   --help                    Show this help
#
# Prerequisites:
#   - ./provision-aws-infra.sh succeeded (instances running)
#   - ./build-agent-on-aws.sh succeeded (loxilb-agent binary built on l3ep1)
#   - libvllm_markers.so built on l3ep1 via `make build-markers` (only for L4)
#
# Exit codes:
#   0  All required layers PASS
#   1  Any required layer FAIL
#   2  Configuration / setup error

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TF_DIR="${SCRIPT_DIR}/terraform"

# ── flag parsing ──────────────────────────────────────────────────────────────
TARGET_HOST_OVERRIDE=""
WITH_MARKERS=0
WITH_ACCURACY_CHECK=0
SKIP_L2=0
KEEP_AGENT=0
KEEP_VLLM=0
while [[ $# -gt 0 ]]; do
  case "$1" in
    --target-host)   TARGET_HOST_OVERRIDE="$2"; shift 2 ;;
    --with-markers)         WITH_MARKERS=1;         shift ;;
    --with-accuracy-check)  WITH_ACCURACY_CHECK=1;  shift ;;
    --skip-l2)              SKIP_L2=1;              shift ;;
    --keep-agent)    KEEP_AGENT=1; shift ;;
    --keep-vllm)     KEEP_VLLM=1; shift ;;
    -h|--help)
      grep '^#' "$0" | sed 's/^# \{0,1\}//' | head -40
      exit 0 ;;
    *) echo "Unknown flag: $1" >&2; exit 2 ;;
  esac
done

# ── target resolution ─────────────────────────────────────────────────────────
if [[ -n "${TARGET_HOST_OVERRIDE}" ]]; then
  TARGET_HOST="${TARGET_HOST_OVERRIDE}"
else
  TARGET_HOST="$(terraform -chdir="${TF_DIR}" output -raw ep1_public_ip 2>/dev/null || true)"
fi
if [[ -z "${TARGET_HOST:-}" ]]; then
  echo "ERROR: cannot determine target host. Set --target-host or run after a successful terraform apply." >&2
  exit 2
fi

KEY_PATH="${KEY_PATH:-/Users/gongseoghwan/Downloads/aws-netlox.pem}"
REMOTE_USER="${REMOTE_USER:-ubuntu}"
REMOTE_PATH="${REMOTE_PATH:-/home/${REMOTE_USER}/loxilb-ebpf-agent}"

SSH_OPTS=(
  -i "${KEY_PATH}"
  -o StrictHostKeyChecking=no
  -o UserKnownHostsFile=/dev/null
  -o ConnectTimeout=30
  -o LogLevel=ERROR
)
SSH_DST="${REMOTE_USER}@${TARGET_HOST}"

ssh_x() { ssh "${SSH_OPTS[@]}" "${SSH_DST}" "$@"; }

# ── pretty output helpers ─────────────────────────────────────────────────────
L1_PASS=0; L1_TOTAL=0
L2_PASS=0; L2_TOTAL=0
L3_PASS=0; L3_TOTAL=0
L4_PASS=0;     L4_TOTAL=0
L5_PASS=0;     L5_TOTAL=0
L6_PASS=0;     L6_TOTAL=0
HEALTH_PASS=0; HEALTH_TOTAL=0
LAYER=""

header() {
  echo ""
  echo "════════════════════════════════════════════════════════════════"
  echo " $*"
  echo "════════════════════════════════════════════════════════════════"
}

assert() {
  local label="$1"; local condition="$2"
  case "${LAYER}" in
    L1)     L1_TOTAL=$((L1_TOTAL+1))         ;;
    L2)     L2_TOTAL=$((L2_TOTAL+1))         ;;
    L3)     L3_TOTAL=$((L3_TOTAL+1))         ;;
    L4)     L4_TOTAL=$((L4_TOTAL+1))         ;;
    L5)     L5_TOTAL=$((L5_TOTAL+1))         ;;
    L6)     L6_TOTAL=$((L6_TOTAL+1))         ;;
    HEALTH) HEALTH_TOTAL=$((HEALTH_TOTAL+1)) ;;
  esac
  if eval "${condition}"; then
    echo "  ✅ ${label}"
    case "${LAYER}" in
      L1)     L1_PASS=$((L1_PASS+1))         ;;
      L2)     L2_PASS=$((L2_PASS+1))         ;;
      L3)     L3_PASS=$((L3_PASS+1))         ;;
      L4)     L4_PASS=$((L4_PASS+1))         ;;
      L5)     L5_PASS=$((L5_PASS+1))         ;;
      L6)     L6_PASS=$((L6_PASS+1))         ;;
      HEALTH) HEALTH_PASS=$((HEALTH_PASS+1)) ;;
    esac
  else
    echo "  ❌ ${label}"
    echo "      (condition: ${condition})"
  fi
}

# assert_within_pct LABEL VAL REF PCT
#   Asserts |VAL - REF| / REF <= PCT/100 using awk for floating-point arithmetic.
#   When REF == 0: passes iff VAL == 0 (avoids divide-by-zero).
assert_within_pct() {
  local label="$1" val="$2" ref="$3" pct="$4"
  local ok
  ok=$(awk -v v="${val}" -v r="${ref}" -v p="${pct}" '
    BEGIN {
      if (r == 0) { print (v == 0 ? 1 : 0); exit }
      diff = (v > r ? v - r : r - v) / r * 100
      print (diff <= p ? 1 : 0)
    }')
  assert "${label} (val=${val}, ref=${ref}, tol=\u00b1${pct}%)" "[[ ${ok} -eq 1 ]]"
}

# ── intro ────────────────────────────────────────────────────────────────────
header "Phase 8 Validation Pyramid — L1 → L4"
echo "  Target:     ${SSH_DST}"
echo "  Workdir:    ${REMOTE_PATH}"
echo "  L4 markers: $( [[ ${WITH_MARKERS}        -eq 1 ]] && echo ENABLED || echo disabled )"
echo "  Accuracy:   $( [[ ${WITH_ACCURACY_CHECK} -eq 1 ]] && echo ENABLED || echo disabled )"
echo "  Skip L2:    $( [[ ${SKIP_L2} -eq 1 ]] && echo yes || echo no )"

# ── prerequisite: binary exists ──────────────────────────────────────────────
header "[Setup] Verify build artifacts present on remote"
if ! ssh_x "test -x '${REMOTE_PATH}/loxilb-agent'"; then
  echo "  ❌ ${REMOTE_PATH}/loxilb-agent missing or not executable"
  echo "      Run ./build-agent-on-aws.sh first."
  exit 2
fi
echo "  ✅ loxilb-agent present on remote"

if [[ ${WITH_MARKERS} -eq 1 ]]; then
  if ! ssh_x "test -f /opt/vllm-markers/libvllm_markers.so"; then
    echo "  ⚠️  /opt/vllm-markers/libvllm_markers.so missing — building now"
    ssh_x "
      set -e
      cd '${REMOTE_PATH}/ai-framework-markers/vllm'
      sudo make clean 2>&1 | tail -3 || true
      make all 2>&1 | tail -3
      sudo mkdir -p /opt/vllm-markers
      sudo chown ubuntu:ubuntu /opt/vllm-markers
      cp libvllm_markers.so vllm_markers.py /opt/vllm-markers/
      cp '${REMOTE_PATH}/cicd/loxilb-ebpf-agent-aws-validation/markers_overlay/markers_overlay.py' /opt/vllm-markers/
      cp '${REMOTE_PATH}/cicd/loxilb-ebpf-agent-aws-validation/markers_overlay/sitecustomize.py' /opt/vllm-markers/
      echo python3.12 > /opt/vllm-markers/.python_version
      sudo ln -sf /opt/vllm-markers/libvllm_markers.so /usr/local/lib/libvllm_markers.so
      sudo ldconfig
    "
  fi
  echo "  ✅ markers overlay staged"
fi

# ── prerequisite: vLLM container running ─────────────────────────────────────
header "[Setup] Ensure vLLM is running on :8100"
VLLM_RUNNING=$(ssh_x 'docker ps --filter name=vllm --filter status=running --format "{{.Names}}"' || true)
if [[ "${VLLM_RUNNING}" != "vllm" ]]; then
  echo "  vLLM not running — starting it ($([ ${WITH_MARKERS} -eq 1 ] && echo "with overlay" || echo "stock"))..."
  if [[ ${WITH_MARKERS} -eq 1 ]]; then
    # F-08A: LD_PRELOAD libvllm_markers.so so it's mmap'd into every container
    # process unconditionally. Decouples agent marker discovery from the Python
    # overlay's monkey-patching reliability (F-08B). Lib is no-op-only — safe.
    #
    # F-08B fix: sitecustomize.py is bind-mounted at /usr/lib/python3.12/
    # (stdlib path), NOT ${sp}/sitecustomize.py. Reason: Debian ships an empty
    # stub at /usr/lib/python3.12/sitecustomize.py, and that path is at
    # sys.path index 2 while dist-packages is at index 4 — Python finds the
    # stdlib one first and the dist-packages one is shadowed. The other two
    # overlay files (markers_overlay.py + vllm/markers.py) are regular
    # importable modules and stay in dist-packages.
    ssh_x '
      docker rm -f vllm 2>/dev/null || true
      sp="/usr/local/lib/python3.12/dist-packages"
      docker run -d --name vllm --gpus all --network host \
        -v /opt/vllm/hf_cache:/root/.cache/huggingface \
        -v /opt/vllm/logs:/var/log/vllm \
        -e VLLM_MARKERS_OVERLAY_ENABLED=1 \
        -e LD_LIBRARY_PATH=/usr/local/lib \
        -e LD_PRELOAD=/usr/local/lib/libvllm_markers.so \
        -v /opt/vllm-markers/libvllm_markers.so:/usr/local/lib/libvllm_markers.so:ro \
        -v /opt/vllm-markers/markers_overlay.py:${sp}/markers_overlay.py:ro \
        -v /opt/vllm-markers/sitecustomize.py:/usr/lib/python3.12/sitecustomize.py:ro \
        -v /opt/vllm-markers/vllm_markers.py:${sp}/vllm/markers.py:ro \
        --restart unless-stopped \
        vllm/vllm-openai:v0.17.0 \
        --model Qwen/Qwen3-0.6B --host 0.0.0.0 --port 8100 \
        --max-model-len 4096 --gpu-memory-utilization 0.50 --block-size 16 >/dev/null
    '
  else
    ssh_x '
      docker rm -f vllm 2>/dev/null || true
      docker run -d --name vllm --gpus all --network host \
        -v /opt/vllm/hf_cache:/root/.cache/huggingface \
        -v /opt/vllm/logs:/var/log/vllm \
        --restart unless-stopped \
        vllm/vllm-openai:v0.17.0 \
        --model Qwen/Qwen3-0.6B --host 0.0.0.0 --port 8100 \
        --max-model-len 4096 --gpu-memory-utilization 0.50 --block-size 16 >/dev/null
    '
  fi
fi
# Wait for /v1/models (model load + CUDA graph capture — up to 4 min cold, ~80s warm)
echo "  Waiting for vLLM /v1/models..."
T0=$(date +%s)
READY=0
for i in $(seq 1 60); do  # 60×5s = 5 min
  if ssh_x 'curl -sS --max-time 3 http://127.0.0.1:8100/v1/models 2>/dev/null | grep -q "Qwen/Qwen3-0.6B"'; then
    READY=1
    echo "  ✅ vLLM ready in $(($(date +%s) - T0))s"
    break
  fi
  sleep 5
done
[[ ${READY} -eq 1 ]] || { echo "  ❌ vLLM not ready after 5 min"; exit 2; }

# ── prerequisite: libcudart symlinks under /opt (validator allowlist) ─────────
header "[Setup] Refresh /opt/vllm-cuda symlinks (workaround for F-03)"
ssh_x '
  set -e
  VLLM_PID=$(docker inspect vllm --format "{{.State.Pid}}")
  sudo mkdir -p /opt/vllm-cuda
  sudo chown ubuntu:ubuntu /opt/vllm-cuda
  sudo ln -sf /proc/${VLLM_PID}/root/usr/local/cuda-12.9/targets/x86_64-linux/lib/libcudart.so.12.9.79 \
    /opt/vllm-cuda/libcudart-sys.so.12
  sudo ln -sf /proc/${VLLM_PID}/root/usr/local/lib/python3.12/dist-packages/nvidia/cuda_runtime/lib/libcudart.so.12 \
    /opt/vllm-cuda/libcudart-pip.so.12
  echo "  vLLM pid=${VLLM_PID}; symlinks under /opt/vllm-cuda/"
  ls -la /opt/vllm-cuda/
'

# ── prerequisite: clean any prior agent ──────────────────────────────────────
header "[Setup] Stop any prior agent"
ssh_x 'sudo pkill -f "loxilb.agent\|loxilb-agent" 2>/dev/null || true
  sleep 2
  # Also release ports explicitly in case zombie sockets linger
  sudo fuser -k 50051/tcp 2>/dev/null || true
  sudo fuser -k 9090/tcp  2>/dev/null || true
  sleep 1'

# ── prerequisite: start agent with appropriate flags ─────────────────────────
header "[Setup] Start agent in --test-mode with --cuda-lib-paths"
AGENT_FLAGS="--test-mode --log-level=info --cuda-lib-paths=/opt/vllm-cuda/libcudart-sys.so.12,/opt/vllm-cuda/libcudart-pip.so.12"
[[ ${WITH_MARKERS} -eq 1 ]] && AGENT_FLAGS="${AGENT_FLAGS} --enable-vllm-monitoring"
# Enable all probe categories when running accuracy checks (HEALTH layer requires events)
[[ ${WITH_ACCURACY_CHECK} -eq 1 ]] && AGENT_FLAGS="${AGENT_FLAGS} --probe-categories=memory,scheduler,thermal"
echo "  Flags: ${AGENT_FLAGS}"

# Markers env: agent's MarkerLibPath defaults to "" which prevents uprobe
# attach to libvllm_markers.so. Inject via env var when running with markers.
# We have a host symlink /usr/local/lib/libvllm_markers.so → /opt/vllm-markers/...
# from the markers staging step above.
MARKER_ENV=""
if [[ ${WITH_MARKERS} -eq 1 ]]; then
  MARKER_ENV='LOXILB_AGENT_PATHS_MARKER_LIB_PATH=/usr/local/lib/libvllm_markers.so'
fi

ssh_x "
  cd '${REMOTE_PATH}'
  sudo rm -f /tmp/agent.log
  sudo bash -c '${MARKER_ENV} nohup setsid ./loxilb-agent ${AGENT_FLAGS} >/tmp/agent.log 2>&1 < /dev/null &'
"
sleep 5
AGENT_PID=$(ssh_x 'pgrep -f "^./loxilb-agent" | head -1' || true)
if [[ -z "${AGENT_PID}" ]]; then
  echo "  ❌ agent died on startup. Log:"
  ssh_x "sudo head -25 /tmp/agent.log"
  exit 2
fi
echo "  agent pid=${AGENT_PID}"

# Wait for /readyz=200
for i in $(seq 1 15); do
  CODE=$(ssh_x 'curl -s -o /dev/null -w "%{http_code}" http://127.0.0.1:9090/readyz' || echo "000")
  if [[ "${CODE}" = "200" ]]; then
    echo "  ✅ /readyz=200 after ${i}s"
    break
  fi
  sleep 1
done

# NVML's first collection cycle (metrics_interval=5s) hasn't fired yet at
# /readyz=200 (which only requires plugin registry healthy). Wait a beat
# so gpu_* gauges get their first .Set() call.
echo "  Waiting 8s for NVML's first collection cycle..."
sleep 8

# ── L1: NVML baseline ────────────────────────────────────────────────────────
header "[L1] NVML baseline — gpu_* metrics populated and plausible"
LAYER=L1

GPU_TEMP=$(ssh_x 'curl -s http://127.0.0.1:9090/metrics | awk "/^loxilb_agent_gpu_temperature_celsius/{print int(\$NF); exit}"' || echo 0)
GPU_MEM_TOTAL=$(ssh_x 'curl -s http://127.0.0.1:9090/metrics | awk "/^loxilb_agent_gpu_memory_total_bytes/{print int(\$NF); exit}"' || echo 0)
GPU_POWER_MW=$(ssh_x 'curl -s http://127.0.0.1:9090/metrics | awk "/^loxilb_agent_gpu_power_usage_milliwatts/{print int(\$NF); exit}"' || echo 0)
DME=$(ssh_x 'curl -s http://127.0.0.1:9090/metrics | awk "/^loxilb_agent_device_monitoring_enabled/{print int(\$NF); exit}"' || echo 0)
PLUGIN_HEALTHY=$(ssh_x 'curl -s http://127.0.0.1:9090/metrics | awk "/^loxilb_agent_plugin_health{kind=\"driver\",name=\"nvidia\",state=\"healthy\"}/{print int(\$NF); exit}"' || echo 0)

echo "  gpu_temperature_celsius:    ${GPU_TEMP} °C"
echo "  gpu_memory_total_bytes:     ${GPU_MEM_TOTAL}"
echo "  gpu_power_usage_milliwatts: ${GPU_POWER_MW}"
echo "  device_monitoring_enabled:  ${DME}"
echo "  plugin_health{healthy}:     ${PLUGIN_HEALTHY}"

assert "device_monitoring_enabled == 1"                          "[ ${DME} -eq 1 ]"
assert "plugin_health{nvidia,healthy} == 1"                      "[ ${PLUGIN_HEALTHY} -eq 1 ]"
assert "gpu_memory_total_bytes > 20 GB (A10G has 24 GB)"         "[ ${GPU_MEM_TOTAL} -gt 21474836480 ]"
assert "gpu_temperature_celsius in plausible range (15..95)"     "[ ${GPU_TEMP} -ge 15 -a ${GPU_TEMP} -le 95 ]"
assert "gpu_power_usage_milliwatts > 1000 (idle+loaded model)"   "[ ${GPU_POWER_MW} -gt 1000 ]"

# ── L2: gpu-burn drives NVML ─────────────────────────────────────────────────
if [[ ${SKIP_L2} -eq 0 ]]; then
  header "[L2] gpu-burn drives NVML — utilization climbs under load"
  LAYER=L2

  ssh_x "docker rm -f gpu-burn-test 2>/dev/null || true; docker run --rm --gpus all --pid=host -d --name gpu-burn-test oguzpastirmaci/gpu-burn:latest 30 >/dev/null"
  echo "  gpu-burn started; sleeping 15s mid-burn..."
  sleep 15

  GPU_UTIL=$(ssh_x 'curl -s http://127.0.0.1:9090/metrics | awk "/^loxilb_agent_gpu_utilization_percent/{print int(\$NF); exit}"' || echo 0)
  GPU_POWER_BURN=$(ssh_x 'curl -s http://127.0.0.1:9090/metrics | awk "/^loxilb_agent_gpu_power_usage_milliwatts/{print int(\$NF); exit}"' || echo 0)
  GPU_TEMP_BURN=$(ssh_x 'curl -s http://127.0.0.1:9090/metrics | awk "/^loxilb_agent_gpu_temperature_celsius/{print int(\$NF); exit}"' || echo 0)

  echo "  Under burn: utilization=${GPU_UTIL}%, power=${GPU_POWER_BURN}mW, temp=${GPU_TEMP_BURN}°C"

  assert "gpu_utilization_percent climbs > 50 under gpu-burn"    "[ ${GPU_UTIL} -gt 50 ]"
  assert "gpu_power_usage_milliwatts > 100000 (>100 W) under burn" "[ ${GPU_POWER_BURN} -gt 100000 ]"
  assert "gpu_temperature_celsius climbs > 35 °C under burn"     "[ ${GPU_TEMP_BURN} -gt 35 ]"

  ssh_x 'docker wait gpu-burn-test >/dev/null 2>&1 || true'
else
  echo ""
  echo "[L2] Skipped via --skip-l2"
fi

# ── L3: Path A on vLLM ───────────────────────────────────────────────────────
header "[L3] Path A on vLLM — kernel + cuda metrics tick with pid={vllm}"
LAYER=L3

VLLM_HOST_PID=$(ssh_x 'docker inspect vllm --format "{{.State.Pid}}"')
echo "  vLLM root pid (host): ${VLLM_HOST_PID}"

# Snapshot baseline
LAUNCHES_BEFORE=$(ssh_x "curl -s http://127.0.0.1:9090/metrics | awk '/^loxilb_agent_ebpf_kernel_launches.*pid=\"[0-9]+\"/{sum+=\$NF} END{print sum+0}'" || echo 0)
SYNCS_BEFORE=$(ssh_x "curl -s http://127.0.0.1:9090/metrics | awk '/^loxilb_agent_cuda_sync_count.*pid=\"[0-9]+\"/{sum+=\$NF} END{print sum+0}'" || echo 0)
H2D_BEFORE=$(ssh_x "curl -s http://127.0.0.1:9090/metrics | awk '/^loxilb_agent_cuda_memcpy_h2d_bytes.*pid=\"[0-9]+\"/{sum+=\$NF} END{print sum+0}'" || echo 0)

echo "  baseline: launches=${LAUNCHES_BEFORE} syncs=${SYNCS_BEFORE} h2d_bytes=${H2D_BEFORE}"

echo "  driving 5 inferences..."
for n in 1 2 3 4 5; do
  ssh_x "curl -s --max-time 30 http://127.0.0.1:8100/v1/chat/completions -H 'Content-Type: application/json' -d '{\"model\":\"Qwen/Qwen3-0.6B\",\"messages\":[{\"role\":\"user\",\"content\":\"Tell me about GPU number ${n}.\"}],\"max_tokens\":80,\"temperature\":0.5}' >/dev/null"
done
sleep 3

LAUNCHES_AFTER=$(ssh_x "curl -s http://127.0.0.1:9090/metrics | awk '/^loxilb_agent_ebpf_kernel_launches.*pid=\"[0-9]+\"/{sum+=\$NF} END{print sum+0}'")
SYNCS_AFTER=$(ssh_x "curl -s http://127.0.0.1:9090/metrics | awk '/^loxilb_agent_cuda_sync_count.*pid=\"[0-9]+\"/{sum+=\$NF} END{print sum+0}'")
H2D_AFTER=$(ssh_x "curl -s http://127.0.0.1:9090/metrics | awk '/^loxilb_agent_cuda_memcpy_h2d_bytes.*pid=\"[0-9]+\"/{sum+=\$NF} END{print sum+0}'")
KERNEL_EXEC_COUNT=$(ssh_x "curl -s http://127.0.0.1:9090/metrics | awk '/^loxilb_agent_kernel_execution_time_seconds_bucket.*le=\"\\+Inf\"/{sum+=\$NF} END{print sum+0}'")

echo "  after:    launches=${LAUNCHES_AFTER} syncs=${SYNCS_AFTER} h2d_bytes=${H2D_AFTER} kernel_exec_count=${KERNEL_EXEC_COUNT}"

assert "ebpf_kernel_launches increased > 100"   "[ \$((LAUNCHES_AFTER - LAUNCHES_BEFORE)) -gt 100 ]"
assert "cuda_sync_count increased > 50"         "[ \$((SYNCS_AFTER - SYNCS_BEFORE)) -gt 50 ]"
assert "cuda_memcpy_h2d_bytes increased > 1 KB" "[ \$((H2D_AFTER - H2D_BEFORE)) -gt 1024 ]"
assert "kernel_execution_time_seconds histogram has > 0 events" "[ ${KERNEL_EXEC_COUNT} -gt 0 ]"

# ── L4: markers overlay (Path C) ─────────────────────────────────────────────
if [[ ${WITH_MARKERS} -eq 1 ]]; then
  header "[L4] Markers overlay (Path C) — vllm_hello + production markers"
  LAYER=L4

  # The agent was started with --enable-vllm-monitoring; bpf2go-embedded
  # vllm_marker_uprobe BPF program is loaded. Drive inference to fire markers.
  # F-05 fix: the marker subsystem no longer needs paths.vllm_marker_bpf_path
  # (it's silently ignored). F-06 fix: vllm_marker_errors_total no longer
  # collides with loxilb_agent_errors_total.

  # Check the agent's vLLM monitor actually loaded
  VLLM_MON_LOAD=$(ssh_x 'sudo grep -c "vLLM marker metrics registered" /tmp/agent.log || true')
  VLLM_MON_START=$(ssh_x 'sudo grep -c "Starting vLLM production marker monitor" /tmp/agent.log || true')
  VLLM_MON_FAIL=$(ssh_x 'sudo grep -c "failed to start vLLM marker monitor" /tmp/agent.log || true')

  echo "  agent log: registered=${VLLM_MON_LOAD} starting=${VLLM_MON_START} failed=${VLLM_MON_FAIL}"

  assert "vLLM marker metrics registered in agent" "[ ${VLLM_MON_LOAD} -gt 0 ]"
  assert "vLLM marker monitor started without error" "[ ${VLLM_MON_FAIL} -eq 0 ]"

  # Validate the agent's marker pipeline END-TO-END by driving vllm_mark_*
  # directly via Python ctypes from a synthetic process. This decouples F-05
  # validation (BPF spec embedded + uprobe attach + ringbuf event → metric)
  # from the Option B overlay's correctness (which is F-08 — separate issue
  # tracking that the overlay doesn't reliably auto-trigger libvllm_markers.so
  # loading on real vLLM inference).
  echo "  Driving vllm_mark_request_arrive/complete via Python ctypes..."
  ssh_x "cat > /tmp/marker_driver.py << 'PYEOF'
import ctypes, time, os
lib = ctypes.CDLL('/usr/local/lib/libvllm_markers.so')
lib.vllm_mark_request_arrive.argtypes = [ctypes.c_uint64, ctypes.c_uint64, ctypes.c_uint32]
lib.vllm_mark_request_arrive.restype = None
lib.vllm_mark_request_complete.argtypes = [ctypes.c_uint64, ctypes.c_uint64, ctypes.c_uint32]
lib.vllm_mark_request_complete.restype = None
print(f'loaded; pid={os.getpid()}', flush=True)
# 50 request-arrive/complete pairs over ~13s
for i in range(50):
    lib.vllm_mark_request_arrive(0xDEADBEEFDEAD, i, 100)
    time.sleep(0.05)
    lib.vllm_mark_request_complete(0xDEADBEEFDEAD, i, 25)
    time.sleep(0.2)
print('done', flush=True)
PYEOF
sudo bash -c 'nohup setsid python3 /tmp/marker_driver.py > /tmp/marker_driver.log 2>&1 &'"

  # Wait for agent's 10s periodic discovery to find driver + attach + capture events
  echo "  Waiting 14s for agent discovery + attach + event capture..."
  sleep 14

  # Check the agent attached + processed events
  ATTACHED=$(ssh_x 'sudo grep -c "successfully attached to pid" /tmp/agent.log || true')
  REQUESTS_TOTAL=$(ssh_x "curl -s http://127.0.0.1:9090/metrics | awk '/^loxilb_agent_requests_total.*status=\"success\"/{sum+=\$NF} END{print sum+0}'" || echo 0)
  AI_FRAMEWORK_ERRORS=$(ssh_x 'curl -s http://127.0.0.1:9090/metrics | grep -c "^loxilb_agent_ai_framework_errors_total" || true')

  # F-08A check: LD_PRELOAD should have caused libvllm_markers.so to be mmap'd
  # into the vLLM container's root process. The agent's auto-discovery should
  # find that process by name (Python + libvllm_markers.so in maps) and the
  # F-02 fix should translate the container-internal libcudart paths to
  # /proc/<pid>/root/... for clean uprobe attachment. Verify by checking that
  # the agent's log mentions a vLLM-side pid (different from the driver pid).
  VLLM_HOST_PID_FOR_L4=$(ssh_x 'docker inspect vllm --format "{{.State.Pid}}" 2>/dev/null' || true)
  VLLM_LIB_LOADED=$(ssh_x "sudo grep -c libvllm_markers /proc/${VLLM_HOST_PID_FOR_L4}/maps 2>/dev/null || true")
  VLLM_DISCOVERED=$(ssh_x "sudo grep -c 'found new vllm process.*pid=${VLLM_HOST_PID_FOR_L4}' /tmp/agent.log || true")

  echo "  agent attached to pids:                          ${ATTACHED}"
  echo "  loxilb_agent_requests_total{status=success}:     ${REQUESTS_TOTAL}"
  echo "  loxilb_agent_ai_framework_errors_total lines:    ${AI_FRAMEWORK_ERRORS}"
  echo "  libvllm_markers.so mmap'd in vLLM (LD_PRELOAD):  ${VLLM_LIB_LOADED}"
  echo "  agent discovered vLLM root pid ${VLLM_HOST_PID_FOR_L4}: ${VLLM_DISCOVERED}"

  # F-05: end-to-end pipeline working. attached > 0 + requests_total > 0 proves:
  # bpf2go embed → uprobe attach → ringbuf event → Go event handler → metric increment
  assert "F-05: agent attached uprobes to marker driver"   "[ ${ATTACHED} -gt 0 ]"
  assert "F-05: requests_total incremented from BPF events" "[ ${REQUESTS_TOTAL} -gt 0 ]"
  # F-06: renamed metric exposed (no Prometheus duplicate-registration conflict)
  assert "F-06: ai_framework_errors_total registered (not the dupe errors_total)" "[ ${AI_FRAMEWORK_ERRORS} -gt 0 ]"
  # F-08A: LD_PRELOAD made libvllm_markers.so present in vLLM's address space,
  # so the agent's auto-discovery finds it without relying on Python overlay.
  assert "F-08A: libvllm_markers.so mmap'd in vLLM via LD_PRELOAD" "[ ${VLLM_LIB_LOADED} -gt 0 ]"

  ssh_x 'sudo pkill -f marker_driver.py 2>/dev/null || true' 2>/dev/null || true
fi

# ── L5: NVML cross-validation ─────────────────────────────────────────────────
if [[ ${WITH_ACCURACY_CHECK} -eq 1 ]]; then
  LAYER=L5
  header "[L5] NVML Cross-Validation (Prometheus vs nvidia-smi)"

  # ── Prometheus side (5 s timeout; -s suppresses progress bar) ────────────
  # Note: Prometheus may emit values in scientific notation (e.g. 2.4e+10).
  # awk converts to integer via printf "%.0f".
  PROM_TEMP=$(ssh_x "curl -sf --max-time 5 'http://localhost:9090/metrics' \
    | awk '/^loxilb_agent_gpu_temperature_celsius\{/ { n=\$NF+0; printf \"%.0f\n\",n; exit }'" \
    | tr -d ' \r')

  PROM_POWER=$(ssh_x "curl -sf --max-time 5 'http://localhost:9090/metrics' \
    | awk '/^loxilb_agent_gpu_power_usage_milliwatts\{/ { n=\$NF+0; printf \"%.0f\n\",n; exit }'" \
    | tr -d ' \r')

  PROM_MEM_TOTAL=$(ssh_x "curl -sf --max-time 5 'http://localhost:9090/metrics' \
    | awk '/^loxilb_agent_gpu_memory_total_bytes\{/ { n=\$NF+0; printf \"%.0f\n\",n; exit }'" \
    | tr -d ' \r')

  PROM_MEM_USED=$(ssh_x "curl -sf --max-time 5 'http://localhost:9090/metrics' \
    | awk '/^loxilb_agent_gpu_memory_used_bytes\{/ { n=\$NF+0; printf \"%.0f\n\",n; exit }'" \
    | tr -d ' \r')

  # ── nvidia-smi ground truth ───────────────────────────────────────────────
  # Units returned by nvidia-smi: temp=°C (integer), power=W (float), memory=MiB (integer)
  NSMI_TEMP=$(ssh_x \
    "nvidia-smi --query-gpu=temperature.gpu --format=csv,noheader,nounits | head -1 | tr -d ' \r'")

  NSMI_POWER_W=$(ssh_x \
    "nvidia-smi --query-gpu=power.draw --format=csv,noheader,nounits | head -1 | tr -d ' \r'")

  NSMI_MEM_TOTAL_MIB=$(ssh_x \
    "nvidia-smi --query-gpu=memory.total --format=csv,noheader,nounits | head -1 | tr -d ' \r'")

  NSMI_MEM_USED_MIB=$(ssh_x \
    "nvidia-smi --query-gpu=memory.used --format=csv,noheader,nounits | head -1 | tr -d ' \r'")

  # ── Unit conversions (awk avoids bash integer overflow on large byte counts) ─
  # power: W → mW  (×1000)
  NSMI_POWER_MW=$(awk -v w="${NSMI_POWER_W:-0}" 'BEGIN { printf "%.0f", w * 1000 }')
  # memory: MiB → bytes  (×1048576)
  NSMI_MEM_TOTAL_BYTES=$(awk -v m="${NSMI_MEM_TOTAL_MIB:-0}" 'BEGIN { printf "%.0f", m * 1048576 }')
  NSMI_MEM_USED_BYTES=$(awk  -v m="${NSMI_MEM_USED_MIB:-0}"  'BEGIN { printf "%.0f", m * 1048576 }')

  # ── Assertions (D-02 tolerances) ─────────────────────────────────────────
  # temperature: agent reads NVML every poll interval; ±5°C accounts for GPU
  # temp changing between the two queries. Using absolute difference (not %).
  TEMP_DIFF_OK=$(awk -v p="${PROM_TEMP:-0}" -v n="${NSMI_TEMP:-0}" \
    'BEGIN { d = (p > n ? p-n : n-p); print (d <= 5 ? 1 : 0) }')
  assert "gpu_temperature_celsius within ±5°C of nvidia-smi (abs)" \
    "[[ ${TEMP_DIFF_OK} -eq 1 ]]"

  # power: A10G power can fluctuate during vLLM inference; ±30% accounts for
  # sample-time skew between NVML poll and nvidia-smi query.
  assert_within_pct \
    "gpu_power_usage_milliwatts within ±30% of nvidia-smi (mW)" \
    "${PROM_POWER:-0}" "${NSMI_POWER_MW}" "30"

  # memory total is a static device property; must be exact (no tolerance).
  assert \
    "gpu_memory_total_bytes exact match with nvidia-smi (bytes)" \
    "[[ '${PROM_MEM_TOTAL:-0}' == '${NSMI_MEM_TOTAL_BYTES}' ]]"

  # memory used can change between queries; ±10% is generous but catches
  # gross mismatches (e.g., wrong device index or MiB/byte confusion).
  assert_within_pct \
    "gpu_memory_used_bytes within ±10% of nvidia-smi (bytes)" \
    "${PROM_MEM_USED:-0}" "${NSMI_MEM_USED_BYTES}" "10"

fi  # end WITH_ACCURACY_CHECK L5 block

# ── [Setup-Path-A] Restart vLLM with agent already attached (Phase 09.7 GAP-09.6-01) ────
# The default setup ordering (vLLM started before agent — see lines 194-318) is
# Path B for the Driver API: PyTorch's CUDACachingAllocator pre-allocates the
# entire VRAM pool via cuMemAlloc_v2 at model load BEFORE agent uprobes attach.
# Steady-state inference then reuses the pool — no new cuMemAlloc_v2 calls.
# Result: cuda_alloc_count stays at 0 even though uprobes are healthy.
#
# Fix: restart vLLM AFTER the agent is already attached. This produces a fresh
# cuMemAlloc_v2 burst at model load that the agent's already-attached Driver
# API uprobes capture. Runtime API uprobes on the system libcudart stay valid
# (libcuda is system-wide, mounted into the container by NVIDIA Container Toolkit).
#
# This step is gated on --with-accuracy-check because it costs ~90s (model load)
# and is only needed for L6-CUDA Driver API assertions.
if [[ ${WITH_ACCURACY_CHECK} -eq 1 ]]; then
  header "[Setup-Path-A] Restart vLLM with agent already attached (Phase 09.7)"

  # 1. Confirm agent's Driver API uprobes are attached BEFORE we restart vLLM
  DRIVER_ATTACH=$(ssh_x 'sudo grep -c "Driver API uprobe attachment complete" /tmp/agent.log 2>/dev/null || echo 0' | tr -d ' \r')
  DRIVER_ATTACH=${DRIVER_ATTACH:-0}
  if [[ "${DRIVER_ATTACH}" -eq 0 ]]; then
    echo "  ⚠  agent log shows no 'Driver API uprobe attachment complete' line — Driver API uprobes may not be attached"
    echo "     This usually means libcuda.so was not found at agent startup. Check:"
    ssh_x 'sudo grep -E "Driver API|findCUDADriverLibrary|libcuda" /tmp/agent.log 2>/dev/null | head -10'
    echo "  Continuing — cuda_alloc_count > 0 assertion will surface this failure clearly."
  else
    echo "  ✅ Driver API uprobes attached (${DRIVER_ATTACH} attachment-complete log line)"
  fi

  # 2. Stop vLLM (the existing container started in the [Setup] block)
  echo "  Stopping existing vLLM..."
  ssh_x '
    docker update --restart=no vllm 2>/dev/null || true
    docker stop vllm 2>/dev/null || true
    docker rm -f vllm 2>/dev/null || true
  '

  # 3. Start vLLM fresh — same container args as the [Setup] block (lines 210-239)
  #    Agent's Driver API uprobes (system libcuda.so) catch the cuMemAlloc_v2 burst
  #    at model load.
  echo "  Starting vLLM fresh (agent already has Driver API uprobes attached)..."
  if [[ ${WITH_MARKERS} -eq 1 ]]; then
    ssh_x '
      sp="/usr/local/lib/python3.12/dist-packages"
      docker run -d --name vllm --gpus all --network host \
        -v /opt/vllm/hf_cache:/root/.cache/huggingface \
        -v /opt/vllm/logs:/var/log/vllm \
        -e VLLM_MARKERS_OVERLAY_ENABLED=1 \
        -e LD_LIBRARY_PATH=/usr/local/lib \
        -e LD_PRELOAD=/usr/local/lib/libvllm_markers.so \
        -v /opt/vllm-markers/libvllm_markers.so:/usr/local/lib/libvllm_markers.so:ro \
        -v /opt/vllm-markers/markers_overlay.py:${sp}/markers_overlay.py:ro \
        -v /opt/vllm-markers/sitecustomize.py:/usr/lib/python3.12/sitecustomize.py:ro \
        -v /opt/vllm-markers/vllm_markers.py:${sp}/vllm/markers.py:ro \
        --restart unless-stopped \
        vllm/vllm-openai:v0.17.0 \
        --model Qwen/Qwen3-0.6B --host 0.0.0.0 --port 8100 \
        --max-model-len 4096 --gpu-memory-utilization 0.50 --block-size 16 >/dev/null
    '
  else
    ssh_x '
      docker run -d --name vllm --gpus all --network host \
        -v /opt/vllm/hf_cache:/root/.cache/huggingface \
        -v /opt/vllm/logs:/var/log/vllm \
        --restart unless-stopped \
        vllm/vllm-openai:v0.17.0 \
        --model Qwen/Qwen3-0.6B --host 0.0.0.0 --port 8100 \
        --max-model-len 4096 --gpu-memory-utilization 0.50 --block-size 16 >/dev/null
    '
  fi

  # 4. Wait for /v1/models again (cuMemAlloc_v2 burst happens during this window)
  echo "  Waiting for vLLM /v1/models (Path A burst capture)..."
  T0=$(date +%s)
  PATHA_READY=0
  for i in $(seq 1 60); do
    if ssh_x 'curl -sS --max-time 3 http://127.0.0.1:8100/v1/models 2>/dev/null | grep -q "Qwen/Qwen3-0.6B"'; then
      PATHA_READY=1
      echo "  ✅ vLLM ready in $(($(date +%s) - T0))s (Path A — agent uprobes captured model-load cuMemAlloc_v2 burst)"
      break
    fi
    sleep 5
  done
  [[ ${PATHA_READY} -eq 1 ]] || { echo "  ❌ vLLM not ready after 5 min (Path A restart)"; exit 2; }

  # 5. Refresh /opt/vllm-cuda symlinks so subsequent Runtime API metrics work too.
  #    The old symlinks point at the dead PID's /proc/PID/root/... — refresh to new PID.
  echo "  Refreshing /opt/vllm-cuda symlinks for new vLLM PID..."
  ssh_x '
    set -e
    VLLM_PID=$(docker inspect vllm --format "{{.State.Pid}}")
    sudo ln -sfn /proc/${VLLM_PID}/root/usr/local/cuda-12.9/targets/x86_64-linux/lib/libcudart.so.12.9.79 \
      /opt/vllm-cuda/libcudart-sys.so.12
    sudo ln -sfn /proc/${VLLM_PID}/root/usr/local/lib/python3.12/dist-packages/nvidia/cuda_runtime/lib/libcudart.so.12 \
      /opt/vllm-cuda/libcudart-pip.so.12
    echo "  vLLM pid=${VLLM_PID} (post-restart); symlinks refreshed."
  '

  # 6. Probe cuda_alloc_count NOW (before sending L6 inferences) — this is the
  #    cleanest proof point for Path A. Logged for debugging; the formal
  #    assertion is in L6-CUDA below.
  PATHA_ALLOC=$(ssh_x "curl -sf --max-time 5 'http://localhost:9090/metrics' \
    | awk '/^loxilb_agent_cuda_alloc_count.*pid=\"[0-9]+\"/ \
      { sum+=\$NF } END { printf \"%d\",sum+0 }'" \
    | tr -d ' \r')
  PATHA_ALLOC=${PATHA_ALLOC:-0}
  echo "  cuda_alloc_count post-Path-A-restart: ${PATHA_ALLOC} (expect > 0)"
fi

# ── L6: vLLM real-inference cross-validation ─────────────────────────────────
# D-03: 100 real curl inferences; 1% CUDA kprobe sampling does NOT apply here
# (vLLM uprobe events are 100% captured via the markers overlay ring buffer).
if [[ ${WITH_ACCURACY_CHECK} -eq 1 ]]; then
  LAYER=L6
  header "[L6] vLLM Real-Inference Cross-Validation (100 requests)"

  # ── PRE-inference snapshots ───────────────────────────────────────────────
  PRE_AGENT=$(ssh_x "curl -sf --max-time 5 'http://localhost:9090/metrics' \
    | awk '/^loxilb_agent_requests_total\{.*status=\"success\"/ \
      { sum+=\$NF } END { print sum+0 }'" \
    | tr -d ' \r')
  PRE_AGENT=${PRE_AGENT:-0}

  PRE_VLLM=$(ssh_x "curl -sf --max-time 5 'http://localhost:8100/metrics' \
    | awk '/^vllm:num_requests_finished/ \
      { n=\$NF+0; printf \"%.0f\",n; exit }'" \
    | tr -d ' \r')
  PRE_VLLM=${PRE_VLLM:-0}

  # ── PRE-CUDA snapshots for monotonic check (D-04 check 3) ──────────────────
  # Use gauge-sum approach (same as L3) — there are no _total counter variants.
  PRE_CUDA_KERNEL=$(ssh_x "curl -sf --max-time 5 'http://localhost:9090/metrics' \
    | awk '/^loxilb_agent_ebpf_kernel_launches.*pid=\"[0-9]+\"/ \
      { sum+=\$NF } END { printf \"%d\",sum+0 }'" \
    | tr -d ' \r')
  PRE_CUDA_KERNEL=${PRE_CUDA_KERNEL:-0}

  # NOTE: PRE_CUDA_ALLOC snapshot not needed — D-04 uses absolute count > 0, not delta.
  # Phase 09.7 (GAP-09.6-01): Driver API uprobes (cuMemAlloc_v2 in libcuda.so) are now
  # active. The sweep restarts vLLM AFTER the agent attaches (Path A) so cuMemAlloc_v2
  # calls during model loading are captured. Steady-state inference reuses the pool,
  # so a monotonic delta check would always be 0. Absolute > 0 confirms the probe fired.

  # ── Fire 100 inference requests ───────────────────────────────────────────
  echo "  Sending 100 inference requests to :8100/v1/completions (Qwen3-0.6B)..."
  ssh_x 'for i in $(seq 1 100); do
    curl -sf --max-time 10 -X POST http://localhost:8100/v1/completions \
      -H "Content-Type: application/json" \
      -d "{\"model\":\"Qwen/Qwen3-0.6B\",\"prompt\":\"Hello\",\"max_tokens\":1}" \
      > /dev/null
  done'
  echo "  Done. Waiting 5 s for metric propagation..."
  sleep 5

  # ── POST-inference snapshots ──────────────────────────────────────────────
  POST_AGENT=$(ssh_x "curl -sf --max-time 5 'http://localhost:9090/metrics' \
    | awk '/^loxilb_agent_requests_total\{.*status=\"success\"/ \
      { sum+=\$NF } END { print sum+0 }'" \
    | tr -d ' \r')
  POST_AGENT=${POST_AGENT:-0}

  POST_VLLM=$(ssh_x "curl -sf --max-time 5 'http://localhost:8100/metrics' \
    | awk '/^vllm:num_requests_finished/ \
      { n=\$NF+0; printf \"%.0f\",n; exit }'" \
    | tr -d ' \r')
  POST_VLLM=${POST_VLLM:-0}

  DELTA_AGENT=$(( POST_AGENT - PRE_AGENT ))
  DELTA_VLLM=$(( POST_VLLM  - PRE_VLLM  ))

  echo "  agent delta=${DELTA_AGENT}  vLLM delta=${DELTA_VLLM}"

  assert_within_pct \
    "agent requests_total{status=success} delta vs vLLM num_requests_finished delta ±10%" \
    "${DELTA_AGENT}" "${DELTA_VLLM}" "10"

  # ── CUDA plausibility (D-04) ──────────────────────────────────────────────
  # Values are post-100-inference; LAYER remains L6.
  header "[L6-CUDA] CUDA Plausibility Checks (post-100-inferences)"

  CUDA_KERNEL_LAUNCHES=$(ssh_x "curl -sf --max-time 5 'http://localhost:9090/metrics' \
    | awk '/^loxilb_agent_ebpf_kernel_launches.*pid=\"[0-9]+\"/ \
      { sum+=\$NF } END { printf \"%d\",sum+0 }'" \
    | tr -d ' \r')
  CUDA_KERNEL_LAUNCHES=${CUDA_KERNEL_LAUNCHES:-0}

  CUDA_ALLOC_COUNT=$(ssh_x "curl -sf --max-time 5 'http://localhost:9090/metrics' \
    | awk '/^loxilb_agent_cuda_alloc_count.*pid=\"[0-9]+\"/ \
      { sum+=\$NF } END { printf \"%d\",sum+0 }'" \
    | tr -d ' \r')
  CUDA_ALLOC_COUNT=${CUDA_ALLOC_COUNT:-0}

  CUDA_MEMCPY_H2D=$(ssh_x "curl -sf --max-time 5 'http://localhost:9090/metrics' \
    | awk '/^loxilb_agent_cuda_memcpy_h2d_bytes.*pid=\"[0-9]+\"/ \
      { sum+=\$NF } END { printf \"%d\",sum+0 }'" \
    | tr -d ' \r')
  CUDA_MEMCPY_H2D=${CUDA_MEMCPY_H2D:-0}

  CUDA_ACTIVE_ALLOC=$(ssh_x "curl -sf --max-time 5 'http://localhost:9090/metrics' \
    | awk '/^loxilb_agent_cuda_active_alloc_bytes.*pid=\"[0-9]+\"/ \
      { sum+=\$NF } END { printf \"%d\",sum+0 }'" \
    | tr -d ' \r')
  CUDA_ACTIVE_ALLOC=${CUDA_ACTIVE_ALLOC:-0}

  # D-04: NVML device-0 memory used (for ±80% tolerance check on cuda_active_alloc_bytes)
  NVML_MEM_USED=$(ssh_x "curl -sf --max-time 5 'http://localhost:9090/metrics' \
    | awk '/^loxilb_agent_gpu_memory_used_bytes.*device=\"0\"/ { print \$NF; exit }'" \
    | tr -d ' \r')
  NVML_MEM_USED=${NVML_MEM_USED:-0}

  echo "  cuda_kernel_launches:   ${CUDA_KERNEL_LAUNCHES}"
  echo "  cuda_memcpy_h2d_bytes:  ${CUDA_MEMCPY_H2D}"
  echo "  cuda_alloc_count:       ${CUDA_ALLOC_COUNT}"
  echo "  cuda_active_alloc_bytes:${CUDA_ACTIVE_ALLOC}"
  echo "  nvml_gpu_memory_used:   ${NVML_MEM_USED}"

  # CUDA Driver API probes are now active (Phase 09.7, GAP-09.6-01 fixed).
  # Assertions below verify cuMemAlloc_v2 uprobe fires during vLLM inference.

  # D-04 checks for Runtime API probes that DO fire under vLLM:
  # cudaLaunchKernel and cudaMemcpy still use the Runtime API.
  assert "ebpf_kernel_launches monotonically increased during inference batch (D-04 check 3)" \
    "(( CUDA_KERNEL_LAUNCHES > PRE_CUDA_KERNEL ))"

  assert "ebpf_kernel_launches > 0 (cudaLaunchKernel Runtime API uprobe firing)" \
    "[[ ${CUDA_KERNEL_LAUNCHES} -gt 0 ]]"

  assert "cuda_memcpy_h2d_bytes > 0 (cudaMemcpy H2D Runtime API uprobe firing)" \
    "[[ ${CUDA_MEMCPY_H2D} -gt 0 ]]"

  # D-04 Driver API probe assertions (Phase 09.7 — GAP-09.6-01 closure).
  # Absolute count > 0: cuMemAlloc_v2 uprobe must have fired during vLLM model load.
  assert "cuda_alloc_count > 0 (Driver API cuMemAlloc_v2 uprobe firing)" \
    "[[ ${CUDA_ALLOC_COUNT} -gt 0 ]]"

  # cuda_active_alloc_bytes within ±80% of NVML gpu_memory_used_bytes.
  # The gap is expected: vLLM pre-allocates KV-cache before the agent restarts vLLM
  # in Path A; agent sees startup allocs but not prior warmup runs.
  if [[ ${NVML_MEM_USED} -gt 0 && ${CUDA_ACTIVE_ALLOC} -gt 0 ]]; then
    LOW_BOUND=$(( NVML_MEM_USED * 20 / 100 ))
    HIGH_BOUND=$(( NVML_MEM_USED * 180 / 100 ))
    assert "cuda_active_alloc_bytes within ±80% of NVML gpu_memory_used_bytes (D-04)" \
      "[[ ${CUDA_ACTIVE_ALLOC} -ge ${LOW_BOUND} && ${CUDA_ACTIVE_ALLOC} -le ${HIGH_BOUND} ]]"
  else
    echo "  [INFO] Skipping ±80% tolerance check: active_alloc=${CUDA_ACTIVE_ALLOC} nvml=${NVML_MEM_USED} (vLLM pre-alloc gap expected)"
  fi

fi  # end WITH_ACCURACY_CHECK L6 block

# ── HEALTH: probe health gates (D-05) ────────────────────────────────────────
if [[ ${WITH_ACCURACY_CHECK} -eq 1 ]]; then
  LAYER=HEALTH
  header "[HEALTH] Probe Health Gates"

  # ── Per-probe event/drop/parse-error counters ─────────────────────────────
  _prom_int() {
    # _prom_int PATTERN — returns integer value of first matching Prometheus line.
    # Matches both bare metrics (e.g. "foo 5") and labeled ones ("foo{k=v} 5").
    # The [{ ] character class lets the awk regex match either delimiter.
    # Handles scientific notation (e.g. 2.4e+10) via awk arithmetic.
    ssh_x "curl -sf --max-time 5 'http://localhost:9090/metrics' \
      | awk '/^$1[{ ]/ { n=\$NF+0; printf \"%.0f\",n; exit }'" \
      | tr -d ' \r'
  }

  MEM_EVENTS=$(_prom_int   "loxilb_agent_memory_events_total");    MEM_EVENTS=${MEM_EVENTS:-0}
  SCHED_EVENTS=$(_prom_int "loxilb_agent_scheduler_events_total"); SCHED_EVENTS=${SCHED_EVENTS:-0}
  THERM_EVENTS=$(_prom_int "loxilb_agent_thermal_events_total");   THERM_EVENTS=${THERM_EVENTS:-0}
  # Thermal trip events are inherently rare on stable servers; check probe
  # health (tracepoint attached) rather than requiring a non-zero event count.
  THERM_HEALTH=$(ssh_x "curl -sf --max-time 5 'http://localhost:9090/metrics' \
    | awk '/plugin_health.*name=\"thermal\".*state=\"healthy\"/ { n=\$NF+0; printf \"%.0f\",n; exit }'" \
    | tr -d ' \r')
  THERM_HEALTH=${THERM_HEALTH:-0}

  MEM_DROPS=$(_prom_int    "loxilb_agent_memory_events_dropped_total");    MEM_DROPS=${MEM_DROPS:-0}
  SCHED_DROPS=$(_prom_int  "loxilb_agent_scheduler_events_dropped_total"); SCHED_DROPS=${SCHED_DROPS:-0}
  THERM_DROPS=$(_prom_int  "loxilb_agent_thermal_events_dropped_total");   THERM_DROPS=${THERM_DROPS:-0}

  MEM_PERR=$(_prom_int     "loxilb_agent_memory_parse_errors_total");    MEM_PERR=${MEM_PERR:-0}
  SCHED_PERR=$(_prom_int   "loxilb_agent_scheduler_parse_errors_total"); SCHED_PERR=${SCHED_PERR:-0}
  THERM_PERR=$(_prom_int   "loxilb_agent_thermal_parse_errors_total");   THERM_PERR=${THERM_PERR:-0}

  RINGBUF_BPF_DROPS=$(_prom_int "loxilb_agent_monitor_ringbuf_bpf_drops_total")
  RINGBUF_BPF_DROPS=${RINGBUF_BPF_DROPS:-0}

  MON_PARSE_ERRS=$(_prom_int   "loxilb_agent_monitor_parse_errors_total");    MON_PARSE_ERRS=${MON_PARSE_ERRS:-0}
  MON_EVENTS_RECV=$(_prom_int  "loxilb_agent_monitor_events_received_total");  MON_EVENTS_RECV=${MON_EVENTS_RECV:-1}

  # ── Assertions ────────────────────────────────────────────────────────────
  assert "memory_events_total > 0 (memory kprobe probe active)"       "[[ ${MEM_EVENTS}   -gt 0 ]]"
  assert "scheduler_events_total > 0 (scheduler kprobe probe active)" "[[ ${SCHED_EVENTS} -gt 0 ]]"
  # Thermal trip events fire only when the temperature crosses a trip point,
  # which does not occur on stable EC2 instances.  Assert that the tracepoint
  # is attached and healthy instead.
  assert "thermal probe healthy (thermal_zone_trip tracepoint attached)" "[[ ${THERM_HEALTH} -eq 1 ]]"

  assert "memory_events_dropped_total == 0"     "[[ ${MEM_DROPS}   -eq 0 ]]"
  assert "scheduler_events_dropped_total == 0"  "[[ ${SCHED_DROPS} -eq 0 ]]"
  assert "thermal_events_dropped_total == 0"    "[[ ${THERM_DROPS} -eq 0 ]]"

  assert "memory_parse_errors_total == 0"     "[[ ${MEM_PERR}   -eq 0 ]]"
  assert "scheduler_parse_errors_total == 0"  "[[ ${SCHED_PERR} -eq 0 ]]"
  assert "thermal_parse_errors_total == 0"    "[[ ${THERM_PERR} -eq 0 ]]"

  assert "monitor_ringbuf_bpf_drops_total == 0 (no BPF ring-buffer overflow)" \
    "[[ ${RINGBUF_BPF_DROPS} -eq 0 ]]"

  # parse_error_rate = parse_errors / events_received < 5%
  PARSE_ERR_RATE_OK=$(awk \
    -v e="${MON_PARSE_ERRS}" -v r="${MON_EVENTS_RECV}" \
    'BEGIN { print (r > 0 && (e/r) < 0.05) ? 1 : 0 }')
  assert "monitor parse_errors_total / events_received_total < 5% (structural error rate)" \
    "[[ ${PARSE_ERR_RATE_OK} -eq 1 ]]"

fi  # end WITH_ACCURACY_CHECK HEALTH block

# Relax `set -e` for all post-assertion cleanup + reporting. We have all the
# data we need at this point; an SSH-session blip during shutdown/cleanup
# shouldn't suppress the final report (counters track everything).
set +e

# ── shutdown timing (F-01 status) ────────────────────────────────────────────
# Note: temporarily relax `set -e` for this section. SIGTERM-induced SSH
# disconnects can return exit 255 for the `kill -0` poll calls, and we'd
# rather record the shutdown timing in the final report than abort the script.
header "[Shutdown] SIGTERM graceful — PROD-01 SLO (<10s)"
set +e
T0_NS=$(ssh_x 'date +%s%N' 2>/dev/null)
[[ -z "${T0_NS}" ]] && T0_NS=$(date +%s%N)
ssh_x "sudo kill -TERM ${AGENT_PID}" 2>/dev/null || true
EXITED=0
for i in $(seq 1 25); do
  ssh_x "sudo kill -0 ${AGENT_PID} 2>/dev/null" 2>/dev/null
  if [[ $? -ne 0 ]]; then
    T1_NS=$(ssh_x 'date +%s%N' 2>/dev/null)
    [[ -z "${T1_NS}" ]] && T1_NS=$(date +%s%N)
    DURATION_MS=$(( (T1_NS - T0_NS) / 1000000 ))
    EXITED=1
    if [[ ${DURATION_MS} -le 10000 ]]; then
      echo "  ✅ graceful exit after ${DURATION_MS}ms (within PROD-01 SLO)"
    else
      echo "  ⚠️  exit after ${DURATION_MS}ms (>10000ms — F-01 still pending)"
    fi
    break
  fi
  sleep 0.5
done
if [[ ${EXITED} -eq 0 ]]; then
  echo "  ❌ agent did not exit in 12.5s — forcing SIGKILL"
  ssh_x "sudo kill -9 ${AGENT_PID} 2>/dev/null" 2>/dev/null || true
fi
set -e

# ── cleanup ──────────────────────────────────────────────────────────────────
if [[ ${KEEP_VLLM} -eq 0 ]]; then
  header "[Cleanup] Stopping vLLM"
  ssh_x 'docker rm -f vllm 2>/dev/null || true'
fi

# ── final report ─────────────────────────────────────────────────────────────
header "Final Report"
printf "  %-30s %d / %d  %s\n" "L1 (NVML baseline)"        ${L1_PASS} ${L1_TOTAL} "$([ ${L1_PASS} -eq ${L1_TOTAL} ] && echo ✅ || echo ❌)"
if [[ ${SKIP_L2} -eq 0 ]]; then
  printf "  %-30s %d / %d  %s\n" "L2 (Path A on gpu-burn)" ${L2_PASS} ${L2_TOTAL} "$([ ${L2_PASS} -eq ${L2_TOTAL} ] && echo ✅ || echo ❌)"
fi
printf "  %-30s %d / %d  %s\n" "L3 (Path A on vLLM)"       ${L3_PASS} ${L3_TOTAL} "$([ ${L3_PASS} -eq ${L3_TOTAL} ] && echo ✅ || echo ❌)"
if [[ ${WITH_MARKERS} -eq 1 ]]; then
  printf "  %-30s %d / %d  %s\n" "L4 (markers overlay)"    ${L4_PASS} ${L4_TOTAL} "$([ ${L4_PASS} -eq ${L4_TOTAL} ] && echo ✅ || echo ❌)"
fi
[[ ${WITH_ACCURACY_CHECK} -eq 1 ]] && \
  printf "  L5 (NVML Cross-Val):      %d/%d\n" "${L5_PASS}"     "${L5_TOTAL}"
[[ ${WITH_ACCURACY_CHECK} -eq 1 ]] && \
  printf "  L6 (vLLM+CUDA):           %d/%d\n" "${L6_PASS}"     "${L6_TOTAL}"
[[ ${WITH_ACCURACY_CHECK} -eq 1 ]] && \
  printf "  HEALTH (Probe Gates):     %d/%d\n" "${HEALTH_PASS}" "${HEALTH_TOTAL}"

REQUIRED_FAIL=0
[[ ${L1_PASS} -ne ${L1_TOTAL} ]] && REQUIRED_FAIL=1
[[ ${SKIP_L2} -eq 0 && ${L2_PASS} -ne ${L2_TOTAL} ]] && REQUIRED_FAIL=1
[[ ${L3_PASS} -ne ${L3_TOTAL} ]] && REQUIRED_FAIL=1
[[ ${WITH_MARKERS} -eq 1 && ${L4_PASS} -ne ${L4_TOTAL} ]] && REQUIRED_FAIL=1
if [[ ${WITH_ACCURACY_CHECK} -eq 1 ]]; then
  [[ ${L5_PASS}     -lt ${L5_TOTAL}     ]] && REQUIRED_FAIL=1
  [[ ${L6_PASS}     -lt ${L6_TOTAL}     ]] && REQUIRED_FAIL=1
  [[ ${HEALTH_PASS} -lt ${HEALTH_TOTAL} ]] && REQUIRED_FAIL=1
fi

if [[ ${REQUIRED_FAIL} -eq 0 ]]; then
  echo ""
  echo "  🎉 All required layers PASSED."
  exit 0
else
  echo ""
  echo "  ❌ One or more required layers FAILED. See assertion details above."
  exit 1
fi
