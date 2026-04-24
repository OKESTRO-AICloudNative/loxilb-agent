# Phase 2 — Deferred Items

Items discovered during plan execution that are out of scope for the current plan but should be addressed later.

## From 02-00 (Wave 0 scaffolds)

### Pre-existing test failure: TestMetricsLabels

- **Location:** `pkg/commonmon/metrics_test.go:72`
- **Symptom:** `panic: inconsistent label cardinality: expected 4 label values but got 3 in []string{"1234", "8080", "80"}`
- **Discovered:** 2026-04-24 during `go test -race ./...` verification of plan 02-00
- **Confirmed pre-existing:** Fails on commit `f36ef51` (pre-plan-02-00 baseline) — not caused by any file created in plan 02-00.
- **Scope boundary:** SCOPE BOUNDARY rule (only fix issues directly caused by current task). Plan 02-00 adds three new test-file scaffolds (all `t.Skip`) that do not import or touch the metrics code path.
- **Suggested owner:** A future Wave 1 plan that already touches `pkg/commonmon/metrics.go` / `metrics_test.go` (most likely BUG-01 wiring, plan 02-01) is well-placed to fix this as a one-line label-slice correction. If none of the Wave 1 plans ends up touching those files, an explicit follow-up plan should be filed.
- **Impact on 02-00:** None — my scaffold files (`collectors_per_cpu_test.go`, `grpc_decode_test.go`, `main_test.go`) each run to SKIP with zero failures, and the phase 02-00 success criterion is "go test -race on the three new scaffolds passes", which is met. The whole-tree `go test -race ./...` non-zero exit is attributable entirely to this pre-existing `TestMetricsLabels` failure.
