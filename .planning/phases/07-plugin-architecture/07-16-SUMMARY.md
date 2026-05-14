---
phase: 07-plugin-architecture
plan: 16
subsystem: gpumon-prometheus
tags: [prometheus, probes, gap-closure, SC-5, WR-07, D-06]
requires:
  - pkg/probes/probe.go (ProbeProvider.Collectors())
  - pkg/probes/registry.go (Registry.GetAll())
provides:
  - prometheusExporterImpl.RegisterProbeCollectors — idempotent probe-collector registration
  - GPUMonitor.Start wiring — probe Collectors() registered after LoadAndAttachAll
  - WR-07 fix — errgroup ctx-watcher clears e.running after Shutdown
affects:
  - pkg/gpumon/prometheus.go
  - pkg/gpumon/monitor.go
tech-stack:
  added: []
  patterns:
    - "prometheus.Register (not MustRegister) + AlreadyRegisteredError downgrade for idempotent registration"
    - "defer-based state-flag clear in errgroup goroutine so it runs on both success and error paths"
key-files:
  created: []
  modified:
    - pkg/gpumon/prometheus.go
    - pkg/gpumon/monitor.go
decisions:
  - "AlreadyRegisteredError appears twice via grep (doc-comment mention + code) — plan's literal '/returns 1' acceptance count was an authoring oversight; the plan's own verbatim code snippet inevitably produces 2. Functional verify chain unaffected (grep -c returning 2 still exits 0)."
metrics:
  duration: ~8min
  tasks: 2
  files: 2
  completed: 2026-05-15
---

# Phase 7 Plan 16: Probe Collector Registration + WR-07 Exporter State Summary

Wires the scheduler/memory/thermal probe Prometheus collectors into the default registry so their metrics actually reach `:9090/metrics`, and makes the exporter's `running` state flag honest on the errgroup shutdown path.

## What Was Done

### Task 1 — `RegisterProbeCollectors` + WR-07 fix (commit f112ceb)

**Part A:** Added `RegisterProbeCollectors(probeName string, collectors []prometheus.Collector)` to `prometheusExporterImpl`, placed immediately after `SetPluginState`. It iterates the collectors and calls `prometheus.Register` (not `MustRegister`), downgrading `prometheus.AlreadyRegisteredError` to a debug log and any other error to a warning — so a Start retry or duplicate registration is harmless rather than fatal (closes SC-5 BLOCKER from 07-VERIFICATION.md gaps[0]).

**Part B (WR-07):** The errgroup ctx-watcher in `prometheusExporterImpl.Start` previously called `e.server.Shutdown` but never cleared `e.running`. Added a `defer func() { e.mu.Lock(); e.running = false; e.mu.Unlock() }()` immediately after the `shutdownCtx` setup so the flag is cleared whether `Shutdown` succeeds or errors. The non-errgroup fallback path (which routes through `e.Stop()`) and the explicit `Stop()` method were left untouched. `e.mu` is a `sync.RWMutex`; `.Lock()`/`.Unlock()` are valid on it (consistent with `Start`/`Stop`).

### Task 2 — Wire probe collector registration into `GPUMonitor.Start` (commit d2e39b6)

Inserted, inside the `if g.probesReg != nil` block, a registration loop BETWEEN `LoadAndAttachAll(...)` and the `if g.eg != nil { StartAll(...) }` call:

```go
if healthSink != nil {
    for name, p := range g.probesReg.GetAll() {
        healthSink.RegisterProbeCollectors(name, p.Collectors())
    }
}
```

`healthSink` (the typed `*prometheusExporterImpl`, already in scope from monitor.go:332-335) is nil for a mock exporter, so mock-exporter tests are unaffected. Registration runs after Load/Attach (the collectors exist regardless of attach success) and before StartAll.

## Verification

- `go build ./...` — exits 0 on Darwin
- `go test ./pkg/gpumon/... -count=1` — PASS
- `go test ./pkg/probes/... -count=1` — PASS (`pkg/probes/memory|scheduler|thermal` show `[no test files]` on Darwin, as expected — their tests are `//go:build linux`)
- D-06 cross-phase no-regression gate:
  - `grep -c '"plugin"' pkg/gpumon/self_metrics.go` returns 3 (>= 1 — allow-list value intact)
  - `go test ./pkg/gpumon/... -run 'TestComponentPluginAllowed|TestAllComponentsCardinalityNine|TestErrorsTotalAllComponentsPresent' -count=1` — PASS (all three dedicated allow-list tests green)
- grep acceptance criteria:
  - `RegisterProbeCollectors` in prometheus.go: 1 ✓
  - `e.running = false` in prometheus.go: 2 (Stop() + new errgroup defer) ✓
  - `WR-07` in prometheus.go: 1 ✓
  - `RegisterProbeCollectors` in monitor.go: 1 ✓
  - `p.Collectors()` in monitor.go: 1 ✓
  - `SC-5 gap closure` in monitor.go: 1 ✓
  - position check: the monitor.go `RegisterProbeCollectors` call (line 375) is after `LoadAndAttachAll` (line 362/364) and before `StartAll` (line 387) ✓

The actual `:9090/metrics` scrape showing `loxilb_agent_scheduler_events_total` et al. is human-verified on Linux (07-VERIFICATION.md human_verification item #3) — out of this plan's Darwin automated scope.

## Deviations from Plan

### Plan-text staleness (CLAUDE.md Rule 1 — on-disk truth over stale literal)

**1. [Rule 1 - Plan staleness] `AlreadyRegisteredError` grep count is 2, not 1**
- **Found during:** Task 1 verification
- **Issue:** Task 1 acceptance criteria states `grep -c "AlreadyRegisteredError" pkg/gpumon/prometheus.go` "returns 1". The plan's own verbatim code snippet for `RegisterProbeCollectors` contains the token twice — once in the doc comment ("An AlreadyRegisteredError is downgraded...") and once in the code (`var are prometheus.AlreadyRegisteredError`). Implementing the snippet exactly as the plan prescribes inevitably yields a count of 2.
- **Resolution:** Implemented the plan's snippet verbatim (functionally correct). The expected count of 1 was an authoring oversight. The `<verify>` automated block uses `grep -c ... && ...` — `grep -c` returning 2 still exits 0, so the verify chain passes. Only the human-readable acceptance_criteria literal was off.
- **Files modified:** none beyond the planned edit
- **Commit:** f112ceb

No other deviations — both tasks executed as written.

## No Known Stubs

Scanned both modified files: no hardcoded empty values flowing to UI, no placeholder text, no unwired data sources. `RegisterProbeCollectors` and the Start-path wiring are fully functional.

## No Threat Flags

No new network endpoints, auth paths, file access, or schema changes introduced. The change is additive registration of pre-existing, bounded-cardinality, label-free probe counters into the existing `:9090/metrics` surface (T-0716-01/02 from the plan's threat register are mitigated by construction; T-0716-03 WR-07 is the correctness hardening this plan delivers; T-0716-04 D-06 allow-list verified un-regressed).

## Self-Check: PASSED

- `pkg/gpumon/prometheus.go` — FOUND (modified, contains `RegisterProbeCollectors`)
- `pkg/gpumon/monitor.go` — FOUND (modified, contains `RegisterProbeCollectors` call)
- Commit f112ceb — FOUND
- Commit d2e39b6 — FOUND
