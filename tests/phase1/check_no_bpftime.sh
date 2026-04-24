#!/usr/bin/env bash
# check_no_bpftime.sh — Phase 1 Success Criterion #1 + D-16 extended gate.
# Fails with non-zero exit code if any bpftime-family reference remains
# outside the D-04/D-16 exclusion list.
#
# Usage:
#   ./tests/phase1/check_no_bpftime.sh
#   Expected: prints "OK: zero bpftime references" and exits 0.

set -euo pipefail

TERMS='bpftime|SharedMemory|shared_memory|bpftime-shm|ENABLE_GPU_DEVICE|vllm_phase_monitor|vllm_phase_detector|vllm_phase_events|loxilb_agent_vllm_phase|loxilb_agent_vllm_monitor_poll|loxilb_agent_vllm_monitor_config|EnableVLLMPhaseTracing|enable-vllm-phase-tracing|enable_vllm_phase_tracing'

echo "==> Scanning for remnant bpftime / vllm-phase references..."
if ! command -v rg >/dev/null 2>&1; then
  echo "FAIL: ripgrep (rg) is required. Install: brew install ripgrep | apt install ripgrep" >&2
  exit 2
fi

HITS=$(rg -n --hidden -e "$TERMS" . \
  --glob '!3rdparty/**' \
  --glob '!.claude/**' \
  --glob '!claudedocs/guides/documentations/**' \
  --glob '!docs/REFERENCES/**' \
  --glob '!docs/CUDA_PROBE/**' \
  --glob '!docs/VLLM_PROBE/**' \
  --glob '!testdata/golden/**' \
  --glob '!.git/**' \
  --glob '!gpu-ebpf/libbpf/**' \
  --glob '!.planning/**' \
  --glob '!tests/phase1/**' \
  --glob '!Makefile' \
  || true)

if [[ -n "$HITS" ]]; then
  echo "FAIL: remnant references found:" >&2
  echo "$HITS" >&2
  exit 1
fi

echo "OK: zero bpftime references"
