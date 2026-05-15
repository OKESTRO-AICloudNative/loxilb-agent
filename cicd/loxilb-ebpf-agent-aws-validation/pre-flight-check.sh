#!/usr/bin/env bash
# pre-flight-check.sh — 15 checks before running validation waves.
#
# Extends the kvcache testbed's 11-check pattern with 4 agent-specific checks
# (agent /healthz, /readyz, /metrics, gRPC :50051 reachability).
#
# Exit 0 if no FAIL (WARN allowed), 1 on any FAIL.

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

source "$SCRIPT_DIR/common_aws.sh"

PASS=0
FAIL=0
WARN=0
RESULTS=()

_p() { PASS=$((PASS+1)); RESULTS+=("PASS  $1"); echo "  PASS  $1"; }
_f() { FAIL=$((FAIL+1)); RESULTS+=("FAIL  $1"); echo "  FAIL  $1"; }
_w() { WARN=$((WARN+1)); RESULTS+=("WARN  $1"); echo "  WARN  $1"; }

echo "========================================"
echo " Pre-flight Check: loxilb-ebpf-agent testbed"
echo "========================================"

# --- [1] SSH reachability ---
echo "[1/15] SSH reachability (4 nodes)..."
for node in "llb1:$LLB_PUB" "l3h1:$CLIENT_PUB" "l3ep1:$EP1_PUB" "l3ep3:$EP3_PUB"; do
  label="${node%%:*}"; pub="${node##*:}"
  if ssh "${SSH_OPTS[@]}" ubuntu@"$pub" 'echo ok' >/dev/null 2>&1; then
    _p "SSH $label ($pub)"
  else
    _f "SSH $label ($pub)"
  fi
done

# --- [2] GPU drivers on both GPU nodes ---
echo "[2/15] GPU drivers (nvidia-smi)..."
for n in 1 3; do
  var="EP${n}_PUB"; pub="${!var}"
  if ssh "${SSH_OPTS[@]}" ubuntu@"$pub" 'nvidia-smi' >/dev/null 2>&1; then
    _p "GPU driver l3ep$n"
  else
    _f "GPU driver l3ep$n — check /var/log/user-data.log"
  fi
done

# --- [3] vLLM /health endpoints ---
echo "[3/15] vLLM health endpoints..."
if ssh "${SSH_OPTS[@]}" ubuntu@"$EP1_PUB" 'curl -sf http://localhost:8100/health' >/dev/null 2>&1; then _p "vLLM l3ep1:8100"; else _f "vLLM l3ep1:8100"; fi
if ssh "${SSH_OPTS[@]}" ubuntu@"$EP3_PUB" 'curl -sf http://localhost:8200/health' >/dev/null 2>&1; then _p "vLLM l3ep3:8200"; else _f "vLLM l3ep3:8200"; fi

# --- [4] loxilb REST API ---
echo "[4/15] loxilb REST API (llb1:11111)..."
CODE=$(ssh "${SSH_OPTS[@]}" ubuntu@"$LLB_PUB" \
  "curl --connect-timeout 5 -s -o /dev/null -w '%{http_code}' http://localhost:11111/netlox/v1/config/loadbalancer/all 2>/dev/null || echo 000" 2>/dev/null) || true
if [[ "${CODE:-000}" =~ ^2 ]]; then _p "loxilb REST API (HTTP $CODE)"; else _f "loxilb REST API (HTTP $CODE)"; fi

# --- [5] loxilb Prometheus metrics ---
echo "[5/15] loxilb Prometheus metrics endpoint..."
PCODE=$(ssh "${SSH_OPTS[@]}" ubuntu@"$LLB_PUB" \
  "curl --connect-timeout 5 -s -o /dev/null -w '%{http_code}' http://localhost:11111/netlox/v1/metrics 2>/dev/null || echo 000" 2>/dev/null) || true
if [[ "${PCODE:-000}" =~ ^2 ]]; then _p "loxilb /metrics (HTTP $PCODE)"; else _w "loxilb /metrics (HTTP $PCODE)"; fi

# --- [6] LB rule :9000 P/D mode ---
echo "[6/15] LB rule :9000 P/D mode configured..."
LB_CFG=$(ssh "${SSH_OPTS[@]}" ubuntu@"$LLB_PUB" "curl -s http://localhost:11111/netlox/v1/config/loadbalancer/all 2>/dev/null") || true
if echo "$LB_CFG" | grep -q '"port":9000'; then _p ":9000 LB rule present"; else _f ":9000 LB rule missing"; fi

# --- [7] LB rule :9001 baseline ---
echo "[7/15] LB rule :9001 baseline configured..."
if echo "$LB_CFG" | grep -q '"port":9001'; then _p ":9001 LB rule present"; else _w ":9001 LB rule missing"; fi

# --- [8-11] AGENT-SPECIFIC: container running on each GPU node ---
echo "[8/15] Agent container running on l3ep1..."
if ssh "${SSH_OPTS[@]}" ubuntu@"$EP1_PUB" 'docker ps --filter name=gpu-agent --format "{{.Status}}" | grep -q Up' 2>/dev/null; then
  _p "agent container running on l3ep1"
else
  _f "agent container NOT running on l3ep1 — try ./deploy-agent.sh"
fi

echo "[9/15] Agent container running on l3ep3..."
if ssh "${SSH_OPTS[@]}" ubuntu@"$EP3_PUB" 'docker ps --filter name=gpu-agent --format "{{.Status}}" | grep -q Up' 2>/dev/null; then
  _p "agent container running on l3ep3"
else
  _f "agent container NOT running on l3ep3 — try ./deploy-agent.sh"
fi

# --- [10] Agent /healthz on both nodes ---
echo "[10/15] Agent /healthz endpoint..."
for n in 1 3; do
  var="EP${n}_PUB"; pub="${!var}"
  H_CODE=$(ssh "${SSH_OPTS[@]}" ubuntu@"$pub" \
    "curl --connect-timeout 5 -s -o /dev/null -w '%{http_code}' http://localhost:9090/healthz 2>/dev/null || echo 000" 2>/dev/null) || true
  if [[ "${H_CODE:-000}" == "200" ]]; then _p "agent /healthz on l3ep$n"; else _f "agent /healthz on l3ep$n (HTTP $H_CODE)"; fi
done

# --- [11] Agent /readyz on both nodes ---
echo "[11/15] Agent /readyz endpoint..."
for n in 1 3; do
  var="EP${n}_PUB"; pub="${!var}"
  R_CODE=$(ssh "${SSH_OPTS[@]}" ubuntu@"$pub" \
    "curl --connect-timeout 5 -s -o /dev/null -w '%{http_code}' http://localhost:9090/readyz 2>/dev/null || echo 000" 2>/dev/null) || true
  if [[ "${R_CODE:-000}" == "200" ]]; then _p "agent /readyz on l3ep$n"; else _w "agent /readyz on l3ep$n (HTTP $R_CODE — may need ≥1 collection cycle)"; fi
done

# --- [12] Agent /metrics on both nodes ---
echo "[12/15] Agent /metrics endpoint..."
for n in 1 3; do
  var="EP${n}_PUB"; pub="${!var}"
  M_CODE=$(ssh "${SSH_OPTS[@]}" ubuntu@"$pub" \
    "curl --connect-timeout 5 -s -o /dev/null -w '%{http_code}' http://localhost:9090/metrics 2>/dev/null || echo 000" 2>/dev/null) || true
  if [[ "${M_CODE:-000}" == "200" ]]; then _p "agent /metrics on l3ep$n"; else _f "agent /metrics on l3ep$n (HTTP $M_CODE)"; fi
done

# --- [13] Agent gRPC :50051 reachable ---
echo "[13/15] Agent gRPC :50051 reachable from client..."
for n in 1 3; do
  var="EP${n}_PRIV"; priv="${!var}"
  GRPC_CHECK=$(ssh "${SSH_OPTS[@]}" ubuntu@"$CLIENT_PUB" \
    "timeout 5 bash -c '</dev/tcp/${priv}/50051' 2>/dev/null && echo ok || echo fail" 2>/dev/null) || true
  if [[ "$GRPC_CHECK" == "ok" ]]; then _p "gRPC :50051 on l3ep$n ($priv)"; else _f "gRPC :50051 on l3ep$n ($priv)"; fi
done

# --- [14] grpcurl present on client ---
echo "[14/15] grpcurl present on client..."
if ssh "${SSH_OPTS[@]}" ubuntu@"$CLIENT_PUB" 'which grpcurl' >/dev/null 2>&1; then _p "grpcurl on client"; else _f "grpcurl missing on client"; fi

# --- [15] eBPF programs loaded on both GPU nodes ---
echo "[15/15] eBPF programs loaded in kernel (bpftool prog list)..."
for n in 1 3; do
  var="EP${n}_PUB"; pub="${!var}"
  if ssh "${SSH_OPTS[@]}" ubuntu@"$pub" 'sudo bpftool prog list 2>/dev/null | grep -qE "kprobe|uprobe"' 2>/dev/null; then
    _p "eBPF programs attached on l3ep$n"
  else
    _w "no eBPF programs visible on l3ep$n (Wave 2 will surface uprobes once vLLM CUDA traffic flows)"
  fi
done

# --- Summary ---
echo ""
echo "========================================"
printf " Results: %d passed  %d failed  %d warnings\n" "$PASS" "$FAIL" "$WARN"
echo "========================================"

if [[ $FAIL -gt 0 ]]; then
  echo ""
  echo "Troubleshooting:"
  echo "  Agent logs:    ssh -i $KEY_PATH ubuntu@<ep_pub> 'docker logs gpu-agent --tail 200'"
  echo "  vLLM logs:     ssh -i $KEY_PATH ubuntu@<ep_pub> 'docker logs vllm --tail 200'"
  echo "  loxilb logs:   ssh -i $KEY_PATH ubuntu@$LLB_PUB 'docker logs loxilb --tail 200'"
  echo "  Redeploy agent: $SCRIPT_DIR/deploy-agent.sh"
  exit 1
fi

echo "Pre-flight passed. Run: ./run-aws-validation-agent.sh --wave 0"
