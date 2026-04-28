# Phase 5 Deferred Items

Out-of-scope discoveries logged during plan execution. Per executor SCOPE BOUNDARY rule, these are NOT auto-fixed by the current plan; they are tracked for future planning.

## Plan 05-02 (CONF-01 paths) — Pre-existing test failures discovered during remote-gate verification

### 1. `pkg/aimon/vllm/TestReadEvents_Reconnects` — goroutine deadlock

- **Discovered:** 2026-04-27 during Plan 05-02 remote-gate test sweep
- **Symptom:** `FAIL pkg/aimon/vllm 8.255s`; goroutine in `chan receive` state at `reconnect_test.go:160` waiting for an event that never arrives.
- **Verified pre-existing:** Stashed Plan 05-02 changes and re-ran on baseline (`refactoring` HEAD `7132d85` Plan 05-01 complete) — same failure reproduces. NOT introduced by Plan 05-02.
- **Root cause hypothesis:** Test relies on a `ringBufFactory` mock that returns a "bad" reader for the first attempt; the reconnect logic doesn't seem to cycle back into the factory call after `errors.Is(io.EOF)`. Could be a missing `ringBufFactory` invocation increment or a goroutine ordering issue. Not investigated further — out of Plan 05-02 scope.
- **Disposition:** Deferred. Document in Phase 5 close-out summary; recommend a separate bug-fix plan or fold into a Phase 6 stability sweep.
- **Reproducibility:** `./scripts/remote-gate.sh "go test ./pkg/aimon/vllm/... -run TestReadEvents_Reconnects -count=1"`

### 2. `pkg/commonmon/TestMetricsLabels` — Prometheus label cardinality panic

- **Discovered:** 2026-04-27 during Plan 05-02 remote-gate test sweep
- **Symptom:** `panic: inconsistent label cardinality: expected 4 label values but got 3 in []string{"1234", "8080", "80"}` at `pkg/commonmon/metrics_test.go:72`.
- **Verified pre-existing:** Stashed Plan 05-02 changes and re-ran on baseline — same panic reproduces. NOT introduced by Plan 05-02.
- **Root cause hypothesis:** A test-side `WithLabelValues(...)` call provides 3 values but the underlying `GaugeVec` was registered with 4 labels. Likely a metric-schema drift where the metric definition gained a label (e.g., `instance` / `device_id`) but the test wasn't updated. Not investigated further — out of Plan 05-02 scope.
- **Disposition:** Deferred. Track for Phase 6 PROD-04 (cardinality guards) or a separate bug-fix.
- **Reproducibility:** `./scripts/remote-gate.sh "go test ./pkg/commonmon/... -run TestMetricsLabels -count=1"`

### Notes on Plan 05-02 acceptance impact

Plan 05-02 acceptance criterion `./scripts/remote-gate.sh "go test ./pkg/gpumon/... ./pkg/aimon/... ./pkg/commonmon/... ./options/... -count=1 -timeout=120s" exits 0` cannot be met on the current baseline because of the two pre-existing failures above. The criterion is effectively measuring the union (Plan 05-02 changes ∪ pre-existing baseline failures); Plan 05-02 introduces zero regressions to the failing packages (verified by stash-then-rerun).

The achievable scope of Plan 05-02 verification:
- `make build` on Linux remote-gate: ✅ exit 0
- `go test ./options/...` on Linux remote-gate: ✅ exit 0
- `go test ./pkg/gpumon/...` on Linux remote-gate: ✅ exit 0 (D-24 regression baseline preserved)
- `go test ./pkg/aimon/vllm/...` on Linux remote-gate: ❌ pre-existing TestReadEvents_Reconnects deadlock (NOT a Plan 05-02 regression)
- `go test ./pkg/commonmon/...` on Linux remote-gate: ❌ pre-existing TestMetricsLabels cardinality panic (NOT a Plan 05-02 regression)

These should be addressed before Plan 05-03 if the remote-gate criterion remains binding for downstream plans, OR the criterion should be narrowed to `./pkg/gpumon/... ./options/...` (the actually-passing baseline) until the deferred items are fixed.

## Plan 07 Discoveries (2026-04-28)

- pkg/commonmon/metrics_test.go:72 TestMetricsLabels — pre-existing failure unrelated to Plan 07 (panic: inconsistent label cardinality, expected 4 got 3). Reproduced on plan-baseline (`git stash && go test`) — not introduced by SIGHUP wiring. Out of scope for Plan 07; track in Phase 6 PROD-01 hardening or filed as separate bug.
