# Plan 07-04 Summary — Plugin Lifecycle Health + Phase 6 D-11 Amendment

**Plan:** 07-04
**Requirements:** PLUG-04
**Status:** Complete
**Completed:** 2026-05-14

## What shipped

Tier-A wrap: plugin lifecycle health surface + the degrade-and-continue path that
keeps the agent running when a plugin fails.

- **Phase 6 D-11 AMENDMENT** — `pkg/gpumon/self_metrics.go`: typed component
  allow-list grows from 8 to 9 values with `ComponentPlugin = "plugin"`. Added
  exported `RecordPluginError(err error)` helper + `MakePluginErrorRecorder()`
  closure factory so `pkg/drivers`/`pkg/probes` can record plugin errors
  *without importing pkg/gpumon* (revision iter-2 Option A — break-the-cycle).
- **`agent_plugin_health{name,kind,state}` gauge** — `pkg/gpumon/prometheus.go`:
  GaugeVec per D-07; bounded cardinality (|plugins| × {driver,probe} ×
  {healthy,degraded,failed}); NOT routed through Phase 6 PROD-04 LRU (D-13
  carve-out). `ApplyPluginHealth` pre-creates the label tuple space at startup
  (Landmine 8); `SetPluginState` does mutually-exclusive state transitions.
- **Degrade-and-continue registries** — `pkg/drivers/registry.go` +
  `pkg/probes/registry.go`: `InitializeAll`/`LoadAndAttachAll` body swap from
  the Plan 07-03 fail-fast stub to D-06 degrade-and-continue. New signature:
  `(ctx, recordErr func(name string, err error), health PluginHealthSink)`.
  A failing plugin logs `slog.Warn`, invokes `recordErr`, marks
  `agent_plugin_health{state=failed}`, and the agent keeps running.
  `PluginHealthSink` is a narrow interface satisfied structurally by the
  gpumon exporter — no reverse import.
- **Orchestrator wiring** — `pkg/gpumon/monitor.go`: `UseDriversRegistry` /
  `UseProbesRegistry` hooks on `GPUMonitor` (nil-safe per Landmine 5). `Start`
  invokes the registries' init path with `MakePluginErrorRecorder()` after the
  exporter is up and before the first scrape. `main.go`: wires both hooks.
- **Tests un-gated** — `TestInitializeDegrade` (drivers, real degrade-and-continue
  assertions + `fakePluginHealthSink` double), `TestInitializeAllFailFast` →
  `TestInitializeAllSwallowsErrorsPerD06`, `TestSinkContract` /
  `TestSinkContextCancel` / `TestErrgroupShutdown` (probes). `TestSinkPushSemantics`
  stays `t.Skip` (un-gated by Plan 07-09). `TestReadyzUnchangedOnPluginFailure` +
  `TestNoCircularImport` guard the Phase 6 D-01 /readyz invariant and the iter-2
  circular-import fix.

## Verification

- `go build ./...` exits 0
- `go test ./pkg/drivers/... ./pkg/probes/... ./pkg/gpumon/... -count=1 -race` — all PASS
- `go list -deps ./pkg/drivers/... ./pkg/probes/... | grep -c gpumon` → **0** —
  the circular-import BLOCKER fix from plan-checker iter-2 holds; `pkg/drivers`
  and `pkg/probes` never import `pkg/gpumon`.
- Phase 6 D-01 /readyz predicate unchanged — a failed plugin does NOT flip the
  agent to NotReady (degrade-and-continue).

## Key files

- Modified: `pkg/gpumon/self_metrics.go`, `pkg/gpumon/self_metrics_test.go`,
  `pkg/gpumon/prometheus.go`, `pkg/gpumon/plugin_health_test.go`,
  `pkg/gpumon/monitor.go`, `pkg/drivers/registry.go`, `pkg/drivers/registry_test.go`,
  `pkg/probes/registry.go`, `pkg/probes/registry_test.go`, `main.go`

## Commits

- `2c9379c` feat(07-04): amend Phase 6 D-11 typed enum — add ComponentPlugin + closure factory
- `5358c88` feat(07-04): register agent_plugin_health gauge + ApplyPluginHealth/SetPluginState
- `a9e947f` feat(07-04): degrade-and-continue registry bodies + orchestrator wiring + un-gate tests (D-06/D-16)

## Deviations

- **Execution interrupted** — the executor agent stalled on a network
  stream-watchdog timeout (no progress for 600s) mid-Task-3, after committing
  Tasks 1-2. The orchestrator inspected the worktree, found Task 3's source WIP
  complete and building, identified the only gap (the executor changed
  `InitializeAll`'s signature but stalled before updating `registry_test.go`),
  and completed Tasks 3-4 from the plan's exact specs. Net result matches the
  plan; only the commit split differs (3 commits instead of the plan's nominal
  single atomic commit — the executor had already split Tasks 1-2).
- The plan's Step 4 Linux remote-gate was not run (orchestrator completion path);
  local `-race` verification stands in. Flag for phase verification if the
  remote-gate is a hard requirement.

## Un-gating refs cleared

Plan 07-01/02/03 Wave-0 `t.Skip` tests now PASS: `TestInitializeDegrade`,
`TestSinkContract`, `TestSinkContextCancel`, `TestErrgroupShutdown`.
