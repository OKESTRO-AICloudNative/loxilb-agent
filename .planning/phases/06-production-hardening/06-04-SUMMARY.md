---
phase: 06-production-hardening
plan: 04
type: execute
status: complete
self_check: PASSED
requirements: [PROD-04]
commits:
  - sha: a508361
    subject: "feat(06-04): cardinality cap-with-counter guard on kernel/process metrics (PROD-04)"
---

# Plan 06-04 — BoundedLabelGuard cardinality cap (PROD-04)

## What was built

`BoundedLabelGuard` cap-with-counter shim in `pkg/gpumon/cardinality.go`. Four variable-cardinality Prometheus metric families wrapped at 1024 distinct label tuples per family (D-12 strawman). On cap-hit: drop the new tuple, increment `loxilb_agent_errors_total{component="cardinality"}` via `recordError(ComponentCardinality, err)` (Plan 06-03 hook), and emit a 1-per-minute `slog.Warn`.

**Wrapped families (D-13):**
- `loxilb_agent_kernel_execution_time_seconds{pid, kernel_name}`
- `loxilb_agent_kernel_thread_execution_count{pid, kernel_name}`
- `loxilb_agent_kernel_thread_exit_time_ns{pid, kernel_name}`
- `loxilb_agent_process_*{pid, pod_name}` + `cuda_*` family

**Bypass list (D-13 — literal-bound, NOT routed through the shim):**
- `gpu_*{instance, device_id, device_name}` — bounded by physical GPU count
- `agent_errors_total{component}` — 8-value typed enum from Plan 06-03
- `loxilb_agent_api_decode_errors_total{endpoint, error_type}` — 8-combo fixed taxonomy (Phase 2 BUG-02 D-11)

## Key design decisions

- **Cap-with-counter, NOT recency LRU** (Pitfall 2): prometheus.client_golang's *MetricVec retains old label tuples until `DeleteLabelValues` is called explicitly. A naive recency-LRU would diverge from Prometheus state — the metric would keep reporting stale (often zero) values forever, defeating the bound.
- **kernelGuard + processGuard fields** on `prometheusExporterImpl` initialised in `NewPrometheusExporterReal`.
- **onDrop callback** wired to `recordError(ComponentCardinality, err)` from Plan 06-03.

## Files modified

- `pkg/gpumon/cardinality.go` — NEW, 116 lines: BoundedLabelGuard struct + NewBoundedLabelGuard + Allow method
- `pkg/gpumon/cardinality_test.go` — un-gated 3 scaffold tests (0 t.Skip remaining)
- `pkg/gpumon/prometheus.go` — kernelGuard/processGuard fields + Allow() gate at WithLabelValues call sites

## Build / test gates

- Darwin: `go vet ./...` + `GOOS=darwin go vet ./...` exit 0
- Linux remote-gate (`scripts/remote-gate.sh "make build"`): exit 0 — D-27 binding
- Race detector: clean
- Regression baseline preserved: TestKernelMetricsExposed family, TestUpdateKernelMetricsHistogram, TestExecCountGauge, TestExitTimeGauge, TestGoldenFixtures, TestHandleHealthDecodeError, TestHandleCapacityDecodeError, TestBuildInfoPopulated, TestUptimeMonotonic, TestErrorsTotalAllComponentsPresent

## Self-Check: PASSED

All success criteria satisfied. SUMMARY.md was synthesized by the orchestrator from the atomic feat commit message after the executor agent hit its usage limit before writing SUMMARY.md inline. Feature work itself is complete and committed.
