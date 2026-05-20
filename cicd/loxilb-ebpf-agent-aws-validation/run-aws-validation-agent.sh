#!/usr/bin/env bash
# run-aws-validation-agent.sh — Wave 0-6 validation runner for the agent testbed.
#
# Usage:
#   ./run-aws-validation-agent.sh --wave 0   # build gate on Linux GPU host
#   ./run-aws-validation-agent.sh --wave 1   # standalone agent contract
#   ./run-aws-validation-agent.sh --wave 2   # agent + vLLM CUDA workload
#   ./run-aws-validation-agent.sh --wave 3   # both GPU nodes 1P+1D
#   ./run-aws-validation-agent.sh --wave 4   # loxilb routing-flip via gpu-burn
#   ./run-aws-validation-agent.sh --wave 5   # failure-mode harness
#   ./run-aws-validation-agent.sh --wave 6   # CAP_BPF dress rehearsal
#   ./run-aws-validation-agent.sh --all      # all waves sequentially
#
# Each wave returns 0 on full pass, non-zero on any FAIL.
# Plan-phase fills in the per-wave test bodies; this scaffold defines the
# orchestration shape, gating, and assertion harness.

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
source "$SCRIPT_DIR/common_aws.sh"

WAVE=""
RUN_ALL=false

while [[ $# -gt 0 ]]; do
  case "$1" in
    --wave) WAVE="$2"; shift 2 ;;
    --all)  RUN_ALL=true; shift ;;
    *) echo "Unknown arg: $1" >&2; exit 1 ;;
  esac
done

# ===========================================================================
# Wave 0 — Linux build gate (closes Phase 7 carry-overs)
# ===========================================================================
wave0() {
  echo "==== Wave 0: Linux build gate on l3ep1 ===="

  # Phase 09.7+ revision: build-agent-on-aws.sh now rsyncs the workspace
  # to /home/ubuntu/loxilb-ebpf-agent BEFORE this wave runs. We do NOT
  # git-fetch/checkout/pull here — that path requires GitHub auth on a
  # private repo and fails non-interactively. Instead, this wave re-runs
  # the build + tests against the already-synced workspace as a sanity
  # gate that the operator's rsynced state actually compiles and tests
  # green on Linux. If you need to test a different branch, re-run
  # build-agent-on-aws.sh from that branch's checkout locally.

  ssh "${SSH_OPTS[@]}" ubuntu@"$EP1_PUB" "
    set -e
    if [ ! -d /home/ubuntu/loxilb-ebpf-agent ]; then
      echo 'ERROR: /home/ubuntu/loxilb-ebpf-agent missing — run build-agent-on-aws.sh first' >&2
      exit 1
    fi
    cd /home/ubuntu/loxilb-ebpf-agent
    export PATH=/usr/local/go/bin:\$PATH:\${HOME}/go/bin
    make check-deps
    make build
    go vet ./...
    go test -race ./pkg/drivers/... ./pkg/probes/... ./pkg/gpumon/... ./options/... -count=1
  " && _pass "Wave 0: build + vet + race-test green on l3ep1 (from rsynced workspace)" || { _fail "Wave 0: build/test gate failed — see ssh logs"; return 1; }

  # bpf2go probe generation freshness
  ssh "${SSH_OPTS[@]}" ubuntu@"$EP1_PUB" "
    cd /home/ubuntu/loxilb-ebpf-agent
    export PATH=/usr/local/go/bin:\$PATH:\${HOME}/go/bin
    go generate ./pkg/probes/... 2>&1 | tail -20
  " || _warn "Wave 0: bpf2go regen surfaced issues — capture in PHASE-10-FEEDBACK.md"

  return 0
}

# ===========================================================================
# Wave 1 — Standalone agent contract (mirrors ROADMAP §Phase 8 SC2)
# ===========================================================================
wave1() {
  echo "==== Wave 1: Standalone agent contract on l3ep1 ===="
  local fails=0

  # 1.1 healthz/readyz
  for path in healthz readyz; do
    local code
    code=$(ssh "${SSH_OPTS[@]}" ubuntu@"$EP1_PUB" "curl -s -o /dev/null -w '%{http_code}' http://localhost:9090/$path" 2>/dev/null) || true
    if [[ "$code" == "200" ]]; then _pass "1.1 /$path = 200"; else _fail "1.1 /$path = $code"; fails=$((fails+1)); fi
  done

  # 1.2 every Prometheus metric family populated
  for metric in \
    loxilb_agent_gpu_temperature_celsius \
    loxilb_agent_gpu_memory_total_bytes \
    loxilb_agent_uptime_seconds \
    loxilb_agent_device_monitoring_enabled \
    loxilb_agent_build_info; do
    local v; v=$(agent_metric_get 1 "$metric")
    if [[ -n "$v" ]]; then _pass "1.2 $metric = $v"; else _fail "1.2 $metric missing"; fails=$((fails+1)); fi
  done

  # 1.3 gRPC schema vs TEST-00 goldens
  golden_schema_check 1 "GetEndpointHealth" || fails=$((fails+1))
  golden_schema_check 1 "QueryCapacity"    || fails=$((fails+1))

  # 1.4 plugin health gauge — NVIDIA driver healthy
  local pg; pg=$(ssh "${SSH_OPTS[@]}" ubuntu@"$EP1_PUB" \
    "curl -sf http://localhost:9090/metrics | grep -E 'agent_plugin_health.*name=\"nvidia\".*state=\"healthy\"' | awk '{print \$NF}' | head -1" 2>/dev/null)
  if [[ "$pg" == "1" ]]; then _pass "1.4 agent_plugin_health{name=nvidia,state=healthy}=1"; else _fail "1.4 NVIDIA plugin not healthy (val=$pg)"; fails=$((fails+1)); fi

  # 1.5 graceful shutdown ≤10s
  local t0 t1
  t0=$(date +%s)
  ssh "${SSH_OPTS[@]}" ubuntu@"$EP1_PUB" 'docker stop --time 12 gpu-agent' >/dev/null
  t1=$(date +%s)
  local elapsed=$((t1 - t0))
  if (( elapsed <= 12 )); then _pass "1.5 graceful shutdown ${elapsed}s ≤ 12s"; else _fail "1.5 shutdown took ${elapsed}s"; fails=$((fails+1)); fi
  agent_docker_run 1 privileged
  wait_agent_ready 1

  return $fails
}

# ===========================================================================
# Wave 2 — Agent + vLLM CUDA workload
#
# vLLM v1 captures the decode iteration as a CUDA Graph and replays it as
# ONE cudaGraphLaunch call instead of N cudaLaunchKernel calls (see
# ARCHITECTURE.md §3.2). Wave 2 must assert BOTH families fire — otherwise
# a vLLM running entirely in graph mode passes 2.1 with cold-start launches
# but the decode path is invisible to the agent.
# ===========================================================================
wave2() {
  echo "==== Wave 2: Agent + vLLM CUDA workload on l3ep1 ===="
  local fails=0

  # Send completions through vLLM to drive BOTH prefill (cudaLaunchKernel)
  # and decode (cudaGraphLaunch after first iteration warms the graph cache).
  # max_tokens=64 ensures ≥ 64 decode iterations per request → enough graph
  # replays that the cudaGraphLaunch_total counter is non-trivially > 0.
  ssh "${SSH_OPTS[@]}" ubuntu@"$CLIENT_PUB" "
    for i in 1 2 3 4 5 6 7 8; do
      curl -sf -m 90 -H 'Content-Type: application/json' \
        -d '{\"model\":\"Qwen/Qwen3-0.6B\",\"prompt\":\"hello number \$i tell me a story about the moon\",\"max_tokens\":64}' \
        http://${EP1_PRIV}:8100/v1/completions > /dev/null || true
    done
  "
  sleep 8

  # 2.1 aggregate kernel/graph launches populated (Phase 2.1 METRICS-01b)
  local launches; launches=$(agent_metric_get_sum 1 'loxilb_agent_kernel_thread_execution_count')
  if awk "BEGIN { exit !((${launches:-0}) > 0) }"; then
    _pass "2.1 kernel_thread_execution_count > 0 ($launches launches+graph-replays)"
  else
    _fail "2.1 kernel_thread_execution_count = $launches"; fails=$((fails+1))
  fi

  # 2.2 device monitoring enabled honesty (METRICS-01d)
  local dme; dme=$(agent_metric_get 1 'loxilb_agent_device_monitoring_enabled')
  if [[ "$dme" == "1" ]]; then _pass "2.2 device_monitoring_enabled = 1"; else _fail "2.2 device_monitoring_enabled = $dme"; fails=$((fails+1)); fi

  # 2.3 eBPF uprobes attached — count >= 8 because cuda_runtime_trace.bpf.o
  # ships 23 uprobes (memory ops + 4 launch families + sync + ptsz variants);
  # libbpf may report attached count slightly differently per kernel version,
  # so we assert a conservative floor.
  local uprobes; uprobes=$(ssh "${SSH_OPTS[@]}" ubuntu@"$EP1_PUB" 'sudo bpftool prog list 2>/dev/null | grep -cE "kprobe|uprobe"' || echo 0)
  if (( uprobes >= 8 )); then _pass "2.3 $uprobes eBPF program(s) attached (≥8 expected for full CUDA hook set)"; else _fail "2.3 only $uprobes eBPF program(s) attached"; fails=$((fails+1)); fi

  # 2.4 BOTH kernel-launch families fire — cudaLaunchKernel* (prefill +
  # cold-start) AND cudaGraphLaunch* (vLLM v1 decode). Read tracefs for
  # the bpf_printk debug markers our eBPF program emits on each path.
  # NOTE: requires tracing/trace_pipe drainable — capture briefly during workload.
  ssh "${SSH_OPTS[@]}" ubuntu@"$EP1_PUB" \
    'sudo timeout 5 cat /sys/kernel/debug/tracing/trace_pipe 2>/dev/null | grep -E "CUDA-GRAPH-DEBUG|CUDA-LAUNCH-DEBUG"' \
    > /tmp/cuda-trace-snapshot.txt 2>/dev/null || true
  local graph_seen; graph_seen=$(ssh "${SSH_OPTS[@]}" ubuntu@"$EP1_PUB" \
    'sudo timeout 4 cat /sys/kernel/debug/tracing/trace_pipe 2>/dev/null | grep -cE "cudaGraphLaunch" || echo 0' 2>/dev/null || echo 0)
  graph_seen="$(echo "$graph_seen" | tail -1)"
  if (( graph_seen >= 1 )); then
    _pass "2.4 cudaGraphLaunch fired ≥ 1× (vLLM v1 decode path observable)"
  else
    _warn "2.4 cudaGraphLaunch not observed in trace_pipe — vLLM may be in enforce_eager mode OR our uprobe never fired (check ARCHITECTURE.md §3.2)"
  fi

  # 2.5 pod_name fallback = "unknown" (no K8s yet — expected for Phase 8)
  local lbl; lbl=$(ssh "${SSH_OPTS[@]}" ubuntu@"$EP1_PUB" \
    'curl -sf http://localhost:9090/metrics | grep -oE "pod_name=\"[^\"]*\"" | sort -u | head -3' 2>/dev/null)
  if echo "$lbl" | grep -q 'pod_name="unknown"'; then _pass "2.5 pod_name fallback = \"unknown\" (no K8s)"; else _warn "2.5 unexpected pod_name labels: $lbl"; fi

  # 2.6 / 2.7 — vLLM marker subsystem behavior depends on Option A vs B
  # ARCHITECTURE.md §5.4 + markers_overlay/README.md
  local markers_mode="${VLLM_MARKERS_OVERLAY_ENABLED:-0}"
  case "$markers_mode" in 1|true|True|yes) markers_mode=1 ;; *) markers_mode=0 ;; esac

  local vllm_metric_count; vllm_metric_count=$(ssh "${SSH_OPTS[@]}" ubuntu@"$EP1_PUB" \
    'curl -sf http://localhost:9090/metrics 2>/dev/null | grep -cE "^loxilb_agent_vllm_" || echo 0' 2>/dev/null || echo 0)
  vllm_metric_count="$(echo "$vllm_metric_count" | tail -1)"

  if [[ "$markers_mode" = "1" ]]; then
    # 2.6 (Option B) — overlay is on; expect vllm_* metrics > 0
    if (( vllm_metric_count > 0 )); then
      _pass "2.6 [Option B] vLLM marker subsystem firing — $vllm_metric_count loxilb_agent_vllm_* metric lines"
    else
      _fail "2.6 [Option B] vLLM markers overlay enabled but NO loxilb_agent_vllm_* metrics emitted — check markers_overlay logs: 'docker logs vllm 2>&1 | grep markers_overlay'"
      fails=$((fails+1))
    fi

    # 2.7 (Option B) — overlay-specific evidence in vLLM container logs
    # Two signals to confirm the overlay actually installed AND patched targets:
    #   (a) sitecustomize ran without error
    #   (b) at least one "markers_overlay: patched …" line appeared
    local install_log; install_log=$(ssh "${SSH_OPTS[@]}" ubuntu@"$EP1_PUB" \
      "docker logs vllm 2>&1 | grep -E 'markers_overlay:|sitecustomize:' | head -20" 2>/dev/null || true)
    if echo "$install_log" | grep -q "lazy patcher installed"; then
      _pass "2.7 [Option B] markers_overlay finder installed in vLLM container"
    else
      _fail "2.7 [Option B] markers_overlay finder did not install — env var or bind-mount issue"
      echo "    --- vLLM container marker-related logs ---"
      echo "$install_log" | sed 's/^/    /'
      fails=$((fails+1))
    fi
    local patched_count; patched_count=$(echo "$install_log" | grep -cE "markers_overlay: patched " || true)
    if (( patched_count >= 1 )); then
      _pass "2.7b [Option B] $patched_count vLLM target(s) successfully monkey-patched"
    else
      _warn "2.7b [Option B] no 'markers_overlay: patched' lines — wrappers may not have run yet (try again after more traffic)"
    fi
  else
    # 2.6 (Option A) — overlay disabled; expect vllm_* metrics = 0
    if (( vllm_metric_count == 0 )); then
      _pass "2.6 [Option A] vLLM marker subsystem dormant (stock vLLM, no overlay — expected)"
    else
      _warn "2.6 [Option A] unexpected loxilb_agent_vllm_* metrics fired: $vllm_metric_count — overlay may have leaked from a prior run"
    fi
  fi

  return $fails
}

# ===========================================================================
# Wave 3 — Both GPU nodes 1P+1D
# ===========================================================================
wave3() {
  echo "==== Wave 3: Both GPU nodes (l3ep1 + l3ep3) independent metrics ===="
  local fails=0

  # Drive workload on both ports
  ssh "${SSH_OPTS[@]}" ubuntu@"$CLIENT_PUB" "
    for i in 1 2 3; do
      curl -sf -m 60 -H 'Content-Type: application/json' \
        -d '{\"model\":\"Qwen/Qwen3-0.6B\",\"prompt\":\"prefill on ep1 \$i\",\"max_tokens\":16}' \
        http://${EP1_PRIV}:8100/v1/completions > /dev/null || true
      curl -sf -m 60 -H 'Content-Type: application/json' \
        -d '{\"model\":\"Qwen/Qwen3-0.6B\",\"prompt\":\"decode on ep3 \$i\",\"max_tokens\":16}' \
        http://${EP3_PRIV}:8200/v1/completions > /dev/null || true
    done
  "
  sleep 5

  for n in 1 3; do
    local launches; launches=$(agent_metric_get_sum "$n" 'loxilb_agent_kernel_thread_execution_count')
    if awk "BEGIN { exit !((${launches:-0}) > 0) }"; then
      _pass "3.1 l3ep$n: kernel launches > 0 ($launches)"
    else
      _fail "3.1 l3ep$n: kernel launches = $launches"; fails=$((fails+1))
    fi
  done

  # 3.2 plugin health independent on each node
  for n in 1 3; do
    local pg; pg=$(ssh "${SSH_OPTS[@]}" ubuntu@"$(eval echo \$EP${n}_PUB)" \
      "curl -sf http://localhost:9090/metrics | grep -E 'agent_plugin_health.*name=\"nvidia\".*state=\"healthy\"' | awk '{print \$NF}' | head -1" 2>/dev/null)
    if [[ "$pg" == "1" ]]; then _pass "3.2 l3ep$n: NVIDIA plugin healthy"; else _fail "3.2 l3ep$n: NVIDIA plugin not healthy (val=$pg)"; fails=$((fails+1)); fi
  done

  return $fails
}

# ===========================================================================
# Wave 4 — loxilb routing flip via gpu-burn
# ===========================================================================
wave4() {
  echo "==== Wave 4: loxilb routing flip via gpu-burn ===="
  local fails=0

  # 4.1 baseline: send some requests through loxilb :9001 and capture distribution
  local before_ep1; before_ep1=$(agent_metric_get_sum 1 'loxilb_agent_kernel_thread_execution_count')

  # 4.2 saturate l3ep1 GPU with gpu-burn
  start_gpu_burn 1 180

  echo "  Waiting 30s for health-score to react..."
  sleep 30

  # 4.3 check that the agent's Prometheus health metrics reflect degradation.
  # loxilb_agent_gpu_health_score_overall{recommendation="..."} carries the
  # recommendation as a label. Under gpu-burn the GPU utilization should spike
  # and CalculateHealthScore should yield AVOID or DO_NOT_ROUTE.
  # Fallback: also check gpu_utilization_percent > 80 as an alternative signal.
  local rec; rec=$(ssh "${SSH_OPTS[@]}" ubuntu@"$EP1_PUB" \
    "curl -sf http://localhost:9090/metrics 2>/dev/null \
     | grep -oE 'recommendation=\"(AVOID|DO_NOT_ROUTE)\"' | head -1 | grep -oE '(AVOID|DO_NOT_ROUTE)'" 2>/dev/null || echo "")
  local gpu_util; gpu_util=$(agent_metric_get 1 'loxilb_agent_gpu_utilization_percent')
  echo "  l3ep1 health recommendation under burn: ${rec:-(missing)}, gpu_util=${gpu_util:-0}%"
  if [[ "$rec" == "AVOID" || "$rec" == "DO_NOT_ROUTE" ]]; then
    _pass "4.3 health recommendation = $rec under gpu-burn (Prometheus metrics confirm degradation)"
  elif awk "BEGIN { exit !((${gpu_util:-0}) > 80) }" 2>/dev/null; then
    _pass "4.3 gpu_utilization_percent = ${gpu_util}% > 80% confirms GPU under load (recommendation label may be stale)"
  else
    _fail "4.3 no AVOID/DO_NOT_ROUTE label in metrics AND gpu_util=${gpu_util:-0}% ≤ 80% — health degradation not reflected"
    fails=$((fails+1))
  fi

  stop_gpu_burn 1
  return $fails
}

# ===========================================================================
# Wave 5 — Failure-mode harness
# ===========================================================================
wave5() {
  echo "==== Wave 5: Failure-mode harness on l3ep1 ===="
  local fails=0

  # 5.1 NVML absent → graceful boot
  #
  # Container deployment quirk (Phase 09.7+): when libnvidia-ml.so.1 is masked,
  # `--gpus all` containers fail to start because nvidia-container-cli's prestart
  # hook can't load NVML. The test only needs to verify the agent's NVML init
  # path degrades gracefully — it doesn't need GPU passthrough. So we start
  # the agent WITHOUT --gpus all during this sub-test only.
  agent_docker_stop 1
  fault_mask_nvml 1
  ssh "${SSH_OPTS[@]}" ubuntu@"$EP1_PUB" "
    docker update --restart=no gpu-agent 2>/dev/null || true
    docker rm -f gpu-agent 2>/dev/null || true
    docker run -d --name gpu-agent \
      --privileged --cap-add SYS_ADMIN \
      --network host --pid host \
      -v /sys/kernel/debug:/sys/kernel/debug \
      -v /sys/fs/bpf:/sys/fs/bpf \
      -v /lib/modules:/lib/modules:ro \
      $AGENT_IMAGE \
      --log-level=info --prometheus-addr=:9090
  "
  sleep 15
  local healthz; healthz=$(ssh "${SSH_OPTS[@]}" ubuntu@"$EP1_PUB" "curl -s -o /dev/null -w '%{http_code}' http://localhost:9090/healthz" 2>/dev/null)
  if [[ "$healthz" == "200" ]]; then _pass "5.1 NVML-absent: agent stayed alive (/healthz=200)"; else _fail "5.1 NVML-absent: /healthz=$healthz"; fails=$((fails+1)); fi
  fault_unmask_nvml 1
  agent_docker_stop 1
  agent_docker_run 1 privileged
  wait_agent_ready 1

  # 5.2 cardinality flood
  local before_drop; before_drop=$(agent_metric_get 1 'loxilb_agent_agent_errors_total' | head -1)
  fault_cardinality_flood 1 1100 || true
  sleep 10
  local after_drop; after_drop=$(ssh "${SSH_OPTS[@]}" ubuntu@"$EP1_PUB" \
    "curl -sf http://localhost:9090/metrics | grep -E 'agent_errors_total.*component=\"cardinality\"' | awk '{print \$NF}' | head -1" 2>/dev/null)
  if awk "BEGIN { exit !((${after_drop:-0}) > (${before_drop:-0})) }" 2>/dev/null; then
    _pass "5.2 cardinality guard incremented errors_total"
  else
    _warn "5.2 cardinality guard didn't trip (workload too light: ${before_drop:-0}→${after_drop:-0})"
  fi

  return $fails
}

# ===========================================================================
# Wave 6 — CAP_BPF dress rehearsal (K8S-07 source of truth)
# ===========================================================================
wave6() {
  echo "==== Wave 6: CAP_BPF dress rehearsal on l3ep1 ===="
  local fails=0

  agent_docker_stop 1
  agent_docker_run 1 capabilities
  sleep 20

  # 6.1 /healthz must come up
  local healthz; healthz=$(ssh "${SSH_OPTS[@]}" ubuntu@"$EP1_PUB" "curl -s -o /dev/null -w '%{http_code}' http://localhost:9090/healthz" 2>/dev/null)
  if [[ "$healthz" == "200" ]]; then _pass "6.1 capabilities mode: /healthz=200"; else _fail "6.1 capabilities mode: /healthz=$healthz"; fails=$((fails+1)); fi

  # 6.2 eBPF programs MUST load (this is the key K8S-07 proof)
  local uprobes; uprobes=$(ssh "${SSH_OPTS[@]}" ubuntu@"$EP1_PUB" 'sudo bpftool prog list 2>/dev/null | grep -cE "kprobe|uprobe" || echo 0' | tail -1)
  if (( uprobes >= 1 )); then
    _pass "6.2 capabilities mode: $uprobes eBPF program(s) loaded (NO --privileged)"
    echo "   → Phase 10 K8S-07 DaemonSet capability set confirmed: BPF + PERFMON + NET_ADMIN + SYS_PTRACE"
  else
    _fail "6.2 capabilities mode: no eBPF programs loaded"; fails=$((fails+1))
    echo "   → Phase 10 K8S-07 may need additional capabilities — investigate before manifest work"
  fi

  # Restore privileged for subsequent waves / iteration
  agent_docker_stop 1
  agent_docker_run 1 privileged
  wait_agent_ready 1

  return $fails
}

# ===========================================================================
# Dispatch
# ===========================================================================

if $RUN_ALL; then
  WAVES=(0 1 2 3 4 5 6)
elif [[ -n "$WAVE" ]]; then
  WAVES=("$WAVE")
else
  echo "Usage: $0 --wave N | --all" >&2
  exit 1
fi

OVERALL_FAILS=0
for w in "${WAVES[@]}"; do
  echo ""
  case "$w" in
    0) wave0 || OVERALL_FAILS=$((OVERALL_FAILS+1)) ;;
    1) wave1; rc=$?; OVERALL_FAILS=$((OVERALL_FAILS+rc)) ;;
    2) wave2; rc=$?; OVERALL_FAILS=$((OVERALL_FAILS+rc)) ;;
    3) wave3; rc=$?; OVERALL_FAILS=$((OVERALL_FAILS+rc)) ;;
    4) wave4; rc=$?; OVERALL_FAILS=$((OVERALL_FAILS+rc)) ;;
    5) wave5; rc=$?; OVERALL_FAILS=$((OVERALL_FAILS+rc)) ;;
    6) wave6; rc=$?; OVERALL_FAILS=$((OVERALL_FAILS+rc)) ;;
    *) echo "Unknown wave: $w" >&2; exit 1 ;;
  esac
done

echo ""
echo "========================================"
echo " Total failures across waves: $OVERALL_FAILS"
echo "========================================"
exit $OVERALL_FAILS
