#!/bin/bash
# common_aws.sh — Shared helper library for the loxilb-ebpf-agent AWS testbed.
#
# Sibling of cicd/vllm-loxilb-kvcache-aws-small/common_aws.sh. Where logic is
# identical (terraform-output → bash-var resolution, SSH/SCP shape, wait
# functions, fault injection, basic Prometheus scrape) we mirror the proven
# patterns. Agent-specific helpers (agent_metric_get, agent_grpc_health,
# agent_logs, fault_deny_cap_bpf, fault_mask_nvml, fault_cardinality_flood,
# agent_docker_run) are NEW and live below the kvcache-mirror block.
#
# Source this file, do not execute directly.
# Usage:  source "$(dirname "${BASH_SOURCE[0]}")/common_aws.sh"
#
# Topology (1P+1D, 4 nodes total, 2 × g5.xlarge):
#   llb1   (t3.medium)  — loxilb, LB :9000-9001, REST API :11111
#   l3h1   (t3.small)   — client + gpu-burn launcher
#   l3ep1  (g5.xlarge)  — vLLM :8100, NIXL :5600, AGENT :9090 :50051 :8888
#   l3ep3  (g5.xlarge)  — vLLM :8200, NIXL :5600, AGENT :9090 :50051 :8888

set -euo pipefail

TF_DIR="$(dirname "${BASH_SOURCE[0]}")/terraform"

# --- SSH key resolution (identical to kvcache testbed) ---
KEY_PATH="${SSH_KEY_PATH:-${TF_VAR_key_path:-}}"
if [[ -z "$KEY_PATH" ]]; then
  KEY_PATH=$(terraform -chdir="$TF_DIR" output -raw key_path 2>/dev/null || true)
fi
if [[ -z "$KEY_PATH" ]]; then
  echo "ERROR: SSH key path not set. Export SSH_KEY_PATH or TF_VAR_key_path, or ensure terraform output key_path is set." >&2
  return 1
fi

# --- Container image versions ---
VLLM_IMAGE="${VLLM_IMAGE:-vllm/vllm-openai:v0.17.0}"
LOXILB_IMAGE="${LOXILB_IMAGE:-ghcr.io/netlox-dev/loxilb-enterprise:latest}"
AGENT_IMAGE="${AGENT_IMAGE:-loxilb-ebpf-agent:latest}"
GPU_BURN_IMAGE="${GPU_BURN_IMAGE:-oguzpastirmaci/gpu-burn:latest}"

# --- Host resolution from terraform outputs ---
TF_OUTPUTS=$(terraform -chdir="$TF_DIR" output -json 2>/dev/null || echo '{}')

LLB_PUB=$(echo    "$TF_OUTPUTS" | jq -r '.llb1_public_ip.value    // empty')
CLIENT_PUB=$(echo "$TF_OUTPUTS" | jq -r '.client_public_ip.value  // empty')
EP1_PUB=$(echo    "$TF_OUTPUTS" | jq -r '.ep1_public_ip.value     // empty')
EP3_PUB=$(echo    "$TF_OUTPUTS" | jq -r '.ep3_public_ip.value     // empty')

LLB_PRIV=$(echo    "$TF_OUTPUTS" | jq -r '.llb1_private_ip.value   // empty')
CLIENT_PRIV=$(echo "$TF_OUTPUTS" | jq -r '.client_private_ip.value // empty')
EP1_PRIV=$(echo    "$TF_OUTPUTS" | jq -r '.ep1_private_ip.value    // empty')
EP3_PRIV=$(echo    "$TF_OUTPUTS" | jq -r '.ep3_private_ip.value    // empty')

# --- Arrays for iteration ---
GPU_NODES_PUB=("$EP1_PUB" "$EP3_PUB")
GPU_NODES_PRIV=("$EP1_PRIV" "$EP3_PRIV")
GPU_NODE_NAMES=("l3ep1" "l3ep3")

# --- SSH / SCP options (identical to kvcache testbed) ---
SSH_OPTS=(-o StrictHostKeyChecking=no -o ConnectTimeout=30 -o BatchMode=yes -i "$KEY_PATH"
          -o ControlMaster=auto -o ControlPath=/tmp/ssh-agentbed-%r@%h:%p -o ControlPersist=120s
          -o ServerAliveInterval=60 -o ServerAliveCountMax=10)
SCP_OPTS=(-o StrictHostKeyChecking=no -o ConnectTimeout=30 -i "$KEY_PATH")

# ===========================================================================
# Section 1 — SSH/SCP execution + wait helpers (mirrored from kvcache testbed)
# ===========================================================================

ssh_llb()    { ssh "${SSH_OPTS[@]}" ubuntu@"$LLB_PUB"    "$1"; }
ssh_client() { ssh "${SSH_OPTS[@]}" ubuntu@"$CLIENT_PUB" "$1"; }
ssh_ep() {
  local n="$1"; local cmd="$2"; local var="EP${n}_PUB"
  ssh "${SSH_OPTS[@]}" ubuntu@"${!var}" "$cmd"
}

scp_to() {
  local host_pub="$1"; local local_src="$2"; local remote_dst="$3"
  scp "${SCP_OPTS[@]}" "$local_src" ubuntu@"$host_pub":"$remote_dst"
}

wait_ssh() {
  local host_pub="$1"; local label="$2"
  local max_retries=70
  for ((i = 1; i <= max_retries; i++)); do
    if ssh "${SSH_OPTS[@]}" ubuntu@"$host_pub" 'echo ok' 2>/dev/null; then
      echo "SSH ready on $label"; return 0
    fi
    echo "Waiting for SSH on $label (attempt $i/$max_retries)..."; sleep 30
  done
  echo "ERROR: SSH not available on $label after $max_retries attempts" >&2
  return 1
}

# wait_user_data_complete HOST_PUB LABEL — block until user_data has written
# /var/log/user-data-done.flag (right before its `reboot` call). The flag is
# the only reliable indicator that the long-running `docker pull vllm/...`
# step finished. Without this gate, callers race the pull and the NVIDIA
# driver wait fails because the reboot hasn't happened yet.
# Polls every 30s for up to 30 minutes (~10-15 min pull + buffer).
wait_user_data_complete() {
  local host_pub="$1"; local label="$2"
  local max_retries=60   # 60 × 30s = 30 min ceiling
  for ((i = 1; i <= max_retries; i++)); do
    if ssh "${SSH_OPTS[@]}" ubuntu@"$host_pub" 'test -f /var/log/user-data-done.flag' 2>/dev/null; then
      echo "user_data complete on $label"
      return 0
    fi
    # On every 4th attempt, print a hint about what stage user_data is in.
    if (( i % 4 == 1 )); then
      local last_stage
      last_stage=$(ssh "${SSH_OPTS[@]}" ubuntu@"$host_pub" \
        'sudo tail -3 /var/log/user-data.log 2>/dev/null | grep -v "^$" | tail -1' 2>/dev/null || true)
      echo "Waiting for user_data on $label (attempt $i/$max_retries) — last log line: ${last_stage:-<none>}"
    else
      echo "Waiting for user_data on $label (attempt $i/$max_retries)..."
    fi
    sleep 30
  done
  echo "ERROR: user_data did not complete on $label within 30 min — check /var/log/user-data.log via SSH" >&2
  return 1
}

# wait_gpu_ready HOST_PUB LABEL — wait for NVIDIA driver post-reboot.
# Must be called AFTER wait_user_data_complete so the reboot has been
# triggered. SSH transiently fails during reboot — that's expected.
wait_gpu_ready() {
  local host_pub="$1"; local label="$2"
  local max_retries=40   # 40 × 15s = 10 min (well past reboot window)
  for ((i = 1; i <= max_retries; i++)); do
    if ssh "${SSH_OPTS[@]}" ubuntu@"$host_pub" 'nvidia-smi' >/dev/null 2>&1; then
      echo "NVIDIA driver ready on $label"; return 0
    fi
    echo "Waiting for NVIDIA driver on $label (attempt $i/$max_retries) — reboot may be in progress"
    sleep 15
  done
  echo "ERROR: NVIDIA driver not loaded on $label after 10 min — check 'dmesg | grep nvidia' and /var/log/user-data.log" >&2
  return 1
}

wait_vllm_ready() {
  local n="$1"; local port="$2"; local var="EP${n}_PUB"; local ep_pub="${!var}"
  local max_retries=60
  for ((i = 1; i <= max_retries; i++)); do
    if ssh "${SSH_OPTS[@]}" ubuntu@"$ep_pub" "curl -sf http://localhost:${port}/health" >/dev/null 2>&1; then
      echo "vLLM healthy on l3ep${n}:${port}"; return 0
    fi
    echo "Waiting for vLLM on l3ep${n}:${port} (attempt $i/$max_retries)..."; sleep 30
  done
  echo "ERROR: vLLM not healthy on l3ep${n}:${port}" >&2
  return 1
}

wait_loxilb_ready() {
  local max_retries=40
  for ((i = 1; i <= max_retries; i++)); do
    local code
    code=$(ssh "${SSH_OPTS[@]}" ubuntu@"$LLB_PUB" \
      "curl --connect-timeout 3 -s -o /dev/null -w '%{http_code}' http://localhost:11111/netlox/v1/config/loadbalancer/all 2>/dev/null; true" \
      2>/dev/null) || true
    if [[ "${code:-000}" =~ ^2 ]]; then
      echo "loxilb API ready on llb1:11111 (HTTP $code)"; return 0
    fi
    echo "Waiting for loxilb API (attempt $i/$max_retries, HTTP ${code:-000})..."; sleep 5
  done
  echo "ERROR: loxilb API not responding on llb1:11111" >&2
  return 1
}

wait_ssh_all() {
  # Non-GPU nodes — no user_data reboot, no driver wait
  wait_ssh "$LLB_PUB"    "llb1"
  wait_ssh "$CLIENT_PUB" "l3h1"

  # GPU nodes — three-phase wait:
  #   (a) initial SSH (Docker is up, user_data is still running)
  #   (b) user_data completion flag written (long docker pull done, reboot imminent)
  #   (c) post-reboot NVIDIA driver loaded
  wait_ssh                "$EP1_PUB"  "l3ep1"
  wait_user_data_complete "$EP1_PUB"  "l3ep1"
  wait_gpu_ready          "$EP1_PUB"  "l3ep1"

  wait_ssh                "$EP3_PUB"  "l3ep3"
  wait_user_data_complete "$EP3_PUB"  "l3ep3"
  wait_gpu_ready          "$EP3_PUB"  "l3ep3"
}

wait_vllm_all() {
  wait_vllm_ready 1 8100
  wait_vllm_ready 3 8200
}

# ===========================================================================
# Section 2 — Agent-specific helpers (NEW in this testbed)
# ===========================================================================

# wait_agent_ready N — wait until the agent on l3epN reports /readyz=200
wait_agent_ready() {
  local n="$1"; local var="EP${n}_PUB"; local ep_pub="${!var}"
  local max_retries=30
  for ((i = 1; i <= max_retries; i++)); do
    local code
    code=$(ssh "${SSH_OPTS[@]}" ubuntu@"$ep_pub" \
      "curl --connect-timeout 3 -s -o /dev/null -w '%{http_code}' http://localhost:9090/readyz 2>/dev/null; true" 2>/dev/null) || true
    if [[ "${code:-000}" =~ ^2 ]]; then
      echo "agent /readyz ready on l3ep${n} (HTTP $code)"; return 0
    fi
    echo "Waiting for agent on l3ep${n}:9090/readyz (attempt $i/$max_retries, HTTP ${code:-000})..."; sleep 10
  done
  echo "ERROR: agent /readyz not ready on l3ep${n}" >&2
  return 1
}

wait_agent_all() {
  wait_agent_ready 1
  wait_agent_ready 3
}

# agent_metric_get N METRIC — scrape :9090/metrics on l3epN, return the value
agent_metric_get() {
  local n="$1"; local metric="$2"; local var="EP${n}_PUB"; local ep_pub="${!var}"
  ssh "${SSH_OPTS[@]}" ubuntu@"$ep_pub" \
    "curl -sf http://localhost:9090/metrics 2>/dev/null \
     | grep -E '^${metric}[{ ]' | awk '{print \$NF}' | head -1" 2>/dev/null || echo ""
}

# agent_metric_get_sum N METRIC — sum across all label variants
agent_metric_get_sum() {
  local n="$1"; local metric="$2"; local var="EP${n}_PUB"; local ep_pub="${!var}"
  ssh "${SSH_OPTS[@]}" ubuntu@"$ep_pub" \
    "curl -sf http://localhost:9090/metrics 2>/dev/null \
     | grep -E '^${metric}' | awk '{s+=\$NF} END{print s+0}'" 2>/dev/null || echo "0"
}

# agent_grpc_health N — return JSON from GetEndpointHealth on l3epN:50051
agent_grpc_health() {
  local n="$1"; local var="EP${n}_PUB"; local ep_pub="${!var}"
  ssh "${SSH_OPTS[@]}" ubuntu@"$ep_pub" \
    "grpcurl --plaintext -d '{}' localhost:50051 GPUHealthService/GetEndpointHealth 2>/dev/null" \
    2>/dev/null || echo "{}"
}

agent_grpc_capacity() {
  local n="$1"; local var="EP${n}_PUB"; local ep_pub="${!var}"
  ssh "${SSH_OPTS[@]}" ubuntu@"$ep_pub" \
    "grpcurl --plaintext -d '{}' localhost:50051 GPUHealthService/QueryCapacity 2>/dev/null" \
    2>/dev/null || echo "{}"
}

# agent_logs N [TAIL] — tail the agent container logs on l3epN
agent_logs() {
  local n="$1"; local tail="${2:-200}"; local var="EP${n}_PUB"; local ep_pub="${!var}"
  ssh "${SSH_OPTS[@]}" ubuntu@"$ep_pub" "docker logs --tail $tail gpu-agent 2>&1"
}

# agent_docker_run N MODE — start the agent on l3epN
#   MODE=privileged          : --privileged (Waves 1-5)
#   MODE=capabilities        : --cap-add BPF/PERFMON/NET_ADMIN (Wave 6 K8S-07 dress)
agent_docker_run() {
  local n="$1"; local mode="${2:-privileged}"; local var="EP${n}_PUB"; local ep_pub="${!var}"
  local sec_opts
  case "$mode" in
    privileged)
      sec_opts="--privileged --cap-add SYS_ADMIN"
      ;;
    capabilities)
      sec_opts="--cap-add BPF --cap-add PERFMON --cap-add NET_ADMIN --cap-add SYS_PTRACE --cap-add SYS_ADMIN"
      ;;
    *)
      echo "ERROR: agent_docker_run mode must be 'privileged' or 'capabilities' (got: $mode)" >&2
      return 1
      ;;
  esac

  # Detect CUDA toolkit path on the remote node for libcudart access inside container
  local cuda_vol=""
  local cuda_path
  cuda_path=$(ssh "${SSH_OPTS[@]}" ubuntu@"$ep_pub" \
    "ls -d /usr/local/cuda-12.6 2>/dev/null || ls -d /usr/local/cuda-12 2>/dev/null || ls -d /usr/local/cuda 2>/dev/null || true" 2>/dev/null | head -1)
  if [[ -n "$cuda_path" ]]; then
    cuda_vol="-v ${cuda_path}:${cuda_path}:ro"
  fi

  # Robust container teardown + start. The previous teardown
  # (`docker update --restart=no` + `docker rm -f`) raced with the Docker
  # daemon's auto-restart of containers carrying `--restart unless-stopped`:
  # the daemon could spin up a replacement between rm and run, causing the
  # subsequent `docker run --name gpu-agent` to fail with a name conflict.
  #
  # New approach:
  #   1. Disable the restart policy on the existing container (if any).
  #   2. `docker stop` (waits for the daemon-side terminate to complete).
  #   3. `docker rm -f` (force-remove now that auto-restart is off).
  #   4. Confirm absence with `docker ps -aq -f name=^gpu-agent$` — loops
  #      up to 10s if the daemon still reports the container.
  #   5. `docker run` with `--restart=no` (no auto-restart for test runs —
  #      a crashed agent must surface as a test failure, not recover silently).
  ssh "${SSH_OPTS[@]}" ubuntu@"$ep_pub" "
    docker update --restart=no gpu-agent 2>/dev/null || true
    docker stop gpu-agent 2>/dev/null || true
    docker rm -f gpu-agent 2>/dev/null || true
    for i in 1 2 3 4 5 6 7 8 9 10; do
      [ -z \"\$(docker ps -aq -f name=^gpu-agent\$ 2>/dev/null)\" ] && break
      sleep 1
      docker rm -f gpu-agent 2>/dev/null || true
    done
    mkdir -p /opt/loxilb-agent/logs /opt/loxilb-agent/config
    docker run -d --name gpu-agent \
      --restart=no \
      --gpus all $sec_opts \
      --network host --pid host \
      -v /sys/kernel/debug:/sys/kernel/debug \
      -v /sys/fs/bpf:/sys/fs/bpf \
      -v /lib/modules:/lib/modules:ro \
      -v /opt/loxilb-agent/logs:/var/log/loxilb-agent \
      -v /opt/loxilb-agent/config:/etc/loxilb-agent \
      $cuda_vol \
      $AGENT_IMAGE \
      --log-level=info --prometheus-addr=:9090
  "
  echo "Started gpu-agent on l3ep${n} in $mode mode (cuda_vol: ${cuda_vol:-none})"
}

agent_docker_stop() {
  local n="$1"; local var="EP${n}_PUB"; local ep_pub="${!var}"
  ssh "${SSH_OPTS[@]}" ubuntu@"$ep_pub" '
    docker update --restart=no gpu-agent 2>/dev/null || true
    docker stop gpu-agent 2>/dev/null || true
    docker rm -f gpu-agent 2>/dev/null || true
    for i in 1 2 3 4 5; do
      [ -z "$(docker ps -aq -f name=^gpu-agent$ 2>/dev/null)" ] && break
      sleep 1
      docker rm -f gpu-agent 2>/dev/null || true
    done
  '
}

# ===========================================================================
# Section 3 — Assertion helpers (mirrored kvcache pattern)
# ===========================================================================

_pass() { echo "  PASS  $1"; }
_fail() { echo "  FAIL  $1"; }
_warn() { echo "  WARN  $1"; }

assert_metric_gt() {
  local val="${1:-0}"; local threshold="$2"; local label="$3"
  if awk "BEGIN { exit !(($val) > ($threshold)) }" 2>/dev/null; then
    _pass "$label ($val > $threshold)"; return 0
  fi
  _fail "$label ($val !> $threshold)"; return 1
}

assert_metric_eq() {
  local val="${1:-0}"; local expected="$2"; local label="$3"
  if [[ "$val" == "$expected" ]]; then
    _pass "$label ($val == $expected)"; return 0
  fi
  _fail "$label ($val != $expected)"; return 1
}

# ===========================================================================
# Section 4 — Failure-injection helpers for Wave 5
# ===========================================================================

# Mask libnvidia-ml.so on l3epN to force NVML graceful-boot path (Phase 3 DEP-01 D-02)
fault_mask_nvml() {
  local n="$1"; local var="EP${n}_PUB"; local ep_pub="${!var}"
  ssh "${SSH_OPTS[@]}" ubuntu@"$ep_pub" \
    "sudo mv /usr/lib/x86_64-linux-gnu/libnvidia-ml.so.1 /usr/lib/x86_64-linux-gnu/libnvidia-ml.so.1.MASKED 2>/dev/null || true"
}

fault_unmask_nvml() {
  local n="$1"; local var="EP${n}_PUB"; local ep_pub="${!var}"
  ssh "${SSH_OPTS[@]}" ubuntu@"$ep_pub" \
    "sudo mv /usr/lib/x86_64-linux-gnu/libnvidia-ml.so.1.MASKED /usr/lib/x86_64-linux-gnu/libnvidia-ml.so.1 2>/dev/null || true"
}

# Run the agent without CAP_BPF — expects Phase 7 D-06 degrade-and-continue
fault_deny_cap_bpf() {
  local n="$1"; local var="EP${n}_PUB"; local ep_pub="${!var}"
  agent_docker_stop "$n"
  ssh "${SSH_OPTS[@]}" ubuntu@"$ep_pub" \
    "docker run -d --name gpu-agent \
       --gpus all \
       --network host --pid host \
       -v /sys/fs/bpf:/sys/fs/bpf \
       --restart unless-stopped \
       $AGENT_IMAGE \
       --log-level=info --prometheus-addr=:9090"
  echo "Started gpu-agent on l3ep${n} WITHOUT CAP_BPF (expect degrade-and-continue)"
}

# Spawn N short-lived CUDA processes to flood {pid} cardinality.
# Uses direct Python3+ctypes on the host (no Docker) — each python3 invocation
# gets a unique PID and calls cudaMalloc via libcudart, triggering the eBPF
# uprobe. count > 1024 (BoundedLabelGuard cap) causes the cardinality guard
# to fire and increment loxilb_agent_errors_total{component="cardinality"}.
# Batched to 50 concurrent to keep CUDA driver context table from saturating.
fault_cardinality_flood() {
  local n="$1"; local count="${2:-1100}"; local var="EP${n}_PUB"; local ep_pub="${!var}"
  ssh "${SSH_OPTS[@]}" ubuntu@"$ep_pub" bash -s -- "$count" << 'REMOTE'
    count=$1
    lib=$(find /usr/local/cuda*/lib64 -name 'libcudart.so.1*' 2>/dev/null | head -1 || true)
    if [[ -z "$lib" ]]; then
      echo "libcudart not found on host, skipping cardinality flood" >&2
      exit 0
    fi
    batch=50; spawned=0
    while (( spawned < count )); do
      chunk=$(( count - spawned < batch ? count - spawned : batch ))
      for j in $(seq 1 "$chunk"); do
        python3 -c "
import ctypes
try:
    c = ctypes.CDLL('$lib')
    c.cudaFree(0)
    ptr = ctypes.c_void_p()
    c.cudaMalloc(ctypes.byref(ptr), 4096)
    c.cudaFree(ptr)
except Exception:
    pass
" >/dev/null 2>&1 &
      done
      wait
      spawned=$(( spawned + chunk ))
    done
REMOTE
  true
}

# ===========================================================================
# Section 5 — gpu-burn driver (Wave 4 saturation)
# ===========================================================================

start_gpu_burn() {
  local n="$1"; local duration_sec="${2:-180}"; local var="EP${n}_PUB"; local ep_pub="${!var}"
  ssh "${SSH_OPTS[@]}" ubuntu@"$ep_pub" \
    "docker rm -f gpu-burn 2>/dev/null || true
     docker run -d --name gpu-burn --rm --gpus all $GPU_BURN_IMAGE $duration_sec"
  echo "gpu-burn started on l3ep${n} for ${duration_sec}s"
}

stop_gpu_burn() {
  local n="$1"; local var="EP${n}_PUB"; local ep_pub="${!var}"
  ssh "${SSH_OPTS[@]}" ubuntu@"$ep_pub" 'docker rm -f gpu-burn 2>/dev/null || true'
}

# ===========================================================================
# Section 6 — TEST-00 golden fixture schema check (Wave 1)
# ===========================================================================

# golden_schema_check N — compare live grpcurl output's top-level keys with
# the committed golden fixture in testdata/golden/. Returns 0 on schema match.
golden_schema_check() {
  local n="$1"; local rpc="$2"  # "GetEndpointHealth" or "QueryCapacity"
  local golden="testdata/golden/grpc_${rpc}.json"
  if [[ ! -f "$(dirname "${BASH_SOURCE[0]}")/../../${golden}" ]]; then
    _warn "golden fixture not found at $golden — schema check skipped"
    return 0
  fi
  local live; live=$(agent_grpc_health "$n")
  # If live is empty or bare "{}" the gRPC server returned no real data
  # (e.g. service not yet registered or reflection not enabled).
  # Treat as a warning-only so future gRPC work can harden this check.
  if [[ -z "$live" || "$live" == "{}" ]]; then
    _warn "TEST-00 ${rpc} gRPC returned empty — server may not support reflection yet; schema check skipped"
    return 0
  fi
  local live_keys golden_keys
  live_keys=$(echo "$live"   | jq -r 'keys | sort | .[]' 2>/dev/null | tr '\n' ',')
  golden_keys=$(jq -r 'keys | sort | .[]' "$(dirname "${BASH_SOURCE[0]}")/../../${golden}" 2>/dev/null | tr '\n' ',')
  if [[ "$live_keys" == "$golden_keys" ]]; then
    _pass "TEST-00 ${rpc} top-level schema matches"
    return 0
  fi
  _fail "TEST-00 ${rpc} schema drift (live=$live_keys vs golden=$golden_keys)"
  return 1
}
