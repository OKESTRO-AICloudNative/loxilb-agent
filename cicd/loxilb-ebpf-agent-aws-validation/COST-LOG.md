# AWS Testbed Cost Log

Operators update this after each pipeline run. v1.0 indicative budget: **~$300 on-demand / ~$100 spot** for the full Phase 8 validation campaign (~30 full pipeline iterations).

## Cost reference (ap-northeast-2, 2026-05 snapshot)

| Resource | On-demand | Spot (typical) |
|---|---|---|
| g5.xlarge × 2 | $2.816 / hr | ~$0.90 / hr |
| t3.medium × 1 | $0.052 / hr | — |
| t3.small × 1 | $0.026 / hr | — |
| EBS gp3 (30 + 30 + 100 + 100 = 260 GB) | ~$0.026 / hr | ~$0.026 / hr |
| **Total** | **~$2.92 / hr** | **~$1.00 / hr** |

A full pipeline (provision + deploy + 7 waves + teardown) typically takes 2.5–3 hours.

## Run log

| Date | Operator | Mode | Waves | Duration | Cost (est) | Outcome | Notes |
|---|---|---|---|---|---|---|---|

<!-- Append entries below this line in reverse-chronological order -->

| 2026-05-20 | SeokHwan + Claude | on-demand | 0-6 + L5/L6 (v8 final) | ~2h (across v1-v8 with infra reuse) | ~$6 | PASS | **Phase 09.7 CI/CD automation cold-validate cycle.** 8 pipeline iterations (v1-v8): v1-v5 progressively fixed 4 pre-existing Dockerfile bugs (bpftool virtual pkg, invalid COPY syntax, marker make default-target, missing gcc/pkg-config); v6 fixed AGENT_IMAGE tag mismatch + proved manual L5/L6 PASS in isolation (cuda_alloc_count=439, ratio=94.7%); v7 fixed Wave 0 (rsynced workspace, no git) + Wave 5.1 (no --gpus all under NVML mask); v8 fixed agent_docker_run/stop race + --restart=no for test runs. **Final v8 result: PIPELINE: SUCCESS, 7/7 Waves PASS, L5/L6 5/5 + 4/4 + 11/11 PASS, auto-teardown.** All 8 fixes are permanent (not workarounds). |
| 2026-05-19 → 2026-05-20 | SeokHwan | on-demand | continuous | ~38h | ~$95 | PARTIAL PASS | Phase 09.6/09.7 cycle. Long-lived testbed from 09.6 accuracy sweep through 09.7-01..04 execution + Wave 6 harness fix (commit `82a8ff4`) + GAP-09.6-01 closure via manual Path A (cuda_alloc_count=221, ratio=94.7%). Validate-l1-l4.sh found to FORCE Path B; closure proved via manual orchestration (see `.planning/phases/09.7-cuda-driver-api-probe-fix/09.7-03-SUMMARY.md`). |
| 2026-05-19 | SeokHwan | on-demand | 0-5 PASS, 6 FAIL | ~2h | ~$5.80 | FAIL | Wave 6 fail surfaced 2 bugs: (1) `grep -cE \|\| echo 0` produces `0\n0` crashing bash arithmetic; (2) `CAP_SYS_ADMIN` required alongside granular caps on kernel 6.8+. Both fixed in commit `82a8ff4`. |
| 2026-05-18 | SeokHwan | on-demand | 0-6 | ~3h | ~$8.50 | PASS | Phase 09.6 GAP discovery cycle — `cuda_alloc_count=0` under real vLLM inference. Root cause traced to PyTorch routing via libcuda.so (Driver API, not Runtime API). Phase 09.7 opened. |
| 2026-05-17 | SeokHwan | on-demand | 0-6 | ~3h | ~$8.50 | PASS | Phase 09.1 closing run — coverage targets met after D-14 amendment. v1.0 test-readiness gate GREEN. |
| 2026-05-16 | SeokHwan | on-demand | 0-5 + L4 markers | ~3h | ~$3-4 | PASS | F-08B + F-01 closure cycle. SIGTERM SLO 7973ms (was 10000ms force-exit); F-08B sitecustomize.py bind-mount moved to stdlib path. |
| 2026-05-15 | SeokHwan | on-demand | 0-5 multi-cycle | ~14h (8 cycles) | ~$14 | PASS | Phase 8 main validation campaign. F-01..F-08 surfaced and closed across 8 provision/teardown cycles. |
