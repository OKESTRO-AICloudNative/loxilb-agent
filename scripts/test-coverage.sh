#!/usr/bin/env bash
# test-coverage.sh — per-category Go coverage gate (Phase 9 D-14 + D-16; canonical Linux measurement per D-15)
#
# Invoked by `make test-coverage`. Measures coverage across the four categories defined in
# Phase 9 CONTEXT.md D-13 and enforces the hard 60.0% threshold per D-14. Exits non-zero
# (FAIL=1) on any category miss so the Makefile target propagates failure to remote-gate.sh.
#
# Categories (D-13 verbatim):
#   vllm      — pkg/aimon/vllm + pkg/aimon/common
#   collector — pkg/commonmon + pkg/probes
#   export    — pkg/gpumon
#   plugin    — pkg/drivers + pkg/probes
#
# Conventions:
#   - `-covermode=atomic` mandatory under `-race` per D-15
#   - `awk '/^total:/ {print $3}'` — `go tool cover -func` output format is stable
#   - Numeric comparison via awk (not bash arithmetic) to handle float thresholds (D-16)
#
# Per-category coverprofile files are written to /tmp/coverage-<cat>.out for later inspection.

set -euo pipefail

THRESHOLD=60.0

declare -A CATEGORIES=(
  [vllm]="./pkg/aimon/vllm/... ./pkg/aimon/common/..."
  [collector]="./pkg/commonmon/... ./pkg/probes/..."
  [export]="./pkg/gpumon/..."
  [plugin]="./pkg/drivers/... ./pkg/probes/..."
)

FAIL=0
for cat in "${!CATEGORIES[@]}"; do
  paths=${CATEGORIES[$cat]}
  pkgs=$(echo "$paths" | tr ' ' ',')
  out="/tmp/coverage-$cat.out"
  echo "==> $cat: $paths"
  # shellcheck disable=SC2086
  go test -coverpkg="$pkgs" -coverprofile="$out" -covermode=atomic $paths >/dev/null
  pct=$(go tool cover -func="$out" | awk '/^total:/ {print $3}' | sed 's/%//')
  printf "    %s coverage: %.1f%%\n" "$cat" "$pct"
  if awk "BEGIN{exit !($pct < $THRESHOLD)}"; then
    echo "    FAIL: $cat coverage $pct% < $THRESHOLD%"
    FAIL=1
  fi
done

exit $FAIL
