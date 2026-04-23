#!/usr/bin/env bash
# check_no_dup_types.sh — Phase 1 Success Criterion #4.
# Audits duplicate type definitions for NVMLConfig, SimpleHealthScoreConfig,
# VLLMMarkerMonitorConfig. Per RESEARCH §DEAD-06 Duplicate Definition Audit,
# legitimate linux/!linux build-tag pairs are expected and OK.
#
# Expected counts (research-verified, see DEAD-06-AUDIT.md from Plan 05):
#   NVMLConfig: 3  (pkg/gpumon/nvml_linux.go, pkg/gpumon/nvml_stub.go, options/options.go — different package/shape)
#   SimpleHealthScoreConfig: 2 (pkg/gpumon/nvml_linux.go, pkg/gpumon/nvml_stub.go)
#   VLLMMarkerMonitorConfig: 3 (pkg/aimon/vllm/, pkg/gpumon/vllm_marker_monitor_wrapper.go, pkg/gpumon/vllm_types_stub.go)
#
# Script exits 0 if counts match expectations; non-zero otherwise.

set -euo pipefail

echo "==> Checking duplicate type definitions (build-tag twins expected)..."

declare -A EXPECTED=(
  [NVMLConfig]=3
  [SimpleHealthScoreConfig]=2
  [VLLMMarkerMonitorConfig]=3
)

FAIL=0
for T in "${!EXPECTED[@]}"; do
  COUNT=$(rg -l "^type ${T} struct" pkg/ options/ 2>/dev/null | wc -l | tr -d ' ')
  EXP="${EXPECTED[$T]}"
  if [[ "$COUNT" != "$EXP" ]]; then
    echo "FAIL: $T has $COUNT definitions (expected $EXP)" >&2
    rg -n "^type ${T} struct" pkg/ options/ >&2 || true
    FAIL=1
  else
    echo "  OK: $T = $COUNT definition(s) (expected $EXP)"
  fi
done

if [[ "$FAIL" != "0" ]]; then
  exit 1
fi

echo "OK: duplicate-type audit passed (build-tag stub pairs per DEAD-06-AUDIT.md)"
