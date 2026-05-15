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
| _yyyy-mm-dd_ | _your-handle_ | on-demand/spot | 0-6 | _h:mm_ | $_X.XX_ | PASS/FAIL | _notes_ |

<!-- Append entries below this line in reverse-chronological order -->
