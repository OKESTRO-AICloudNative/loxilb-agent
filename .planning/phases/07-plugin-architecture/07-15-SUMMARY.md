---
phase: 07-plugin-architecture
plan: 15
subsystem: drivers/nvidia
tags: [gap-closure, stub-pattern, error-handling, build-tags]
requires:
  - "pkg/drivers/nvidia/ NVIDIA driver package (Phase 7 PLUG-05 Plans A/B/C)"
provides:
  - "STUB-01-compliant VLLMHelloMonitor.Stop() error signature pair (linux + !linux)"
  - "VLLMCommonMonitors.Start that returns an errors.Join aggregate of aux-monitor failures"
  - "GetDetailedStatistics reporting the real device_monitoring_enabled value"
affects:
  - "pkg/gpumon/monitor.go:387 — auxMon.Start err != nil check is now live (no code change there)"
tech-stack:
  added: []
  patterns:
    - "errors.Join aggregation for degrade-and-continue start paths (mirrors options/ CONF-04)"
    - "Close-delegates-to-Stop to eliminate duplicate wrapper bodies"
key-files:
  created: []
  modified:
    - pkg/drivers/nvidia/vllm_types_stub.go
    - pkg/drivers/nvidia/common_probe_monitor_wrapper.go
    - pkg/drivers/nvidia/vllm_marker_monitor_wrapper.go
    - pkg/drivers/nvidia/aux_monitors.go
    - pkg/drivers/nvidia/gpuebpf_linux.go
decisions:
  - "IN-03 fix uses the direct e.IsDeviceMonitoringEnabled() call — confirmed lock-free (reads e.cudaUprobeMonitor without e.mu), so it is non-re-entrant under GetDetailedStatistics' e.mu.RLock()"
metrics:
  duration: ~6min
  completed: 2026-05-15
---

# Phase 7 Plan 15: NVIDIA Driver-Package Gap Closure Summary

Closed four `pkg/drivers/nvidia/` findings from 07-REVIEW/07-VERIFICATION: restored the STUB-01 build-tag-pair signature invariant for `VLLMHelloMonitor.Stop` (CR-01 BLOCKER), eliminated duplicate `Close` bodies in two wrappers (IN-06), made `VLLMCommonMonitors.Start` surface aux-monitor failures via `errors.Join` (WR-08), and made `GetDetailedStatistics` report the real `device_monitoring_enabled` value (IN-03).

## What Was Built

### Task 1 — CR-01 + IN-06 (commit b2991a1)

- **CR-01:** `vllm_types_stub.go` (`//go:build !linux`) `VLLMHelloMonitor.Stop` changed from `Stop()` (no return) to `Stop() error { return nil }`, matching the `//go:build linux` sibling in `vllm_hello_monitor.go:573`. `VLLMHelloMonitor` now has an identical method set on both platforms — the STUB-01 paired-file invariant is restored.
- **IN-06:** `CommonProbeMonitor.Close` and `VLLMMarkerMonitor.Close` rewritten to delegate (`return c.Stop(ctx)` / `return v.Stop(ctx)`) instead of carrying byte-identical duplicate bodies. The old duplicate bodies were fully removed (verified by symmetric `grep -A2` body-shape checks on both wrappers — not shadowed by a delegation line added above a stale body).

### Task 2 — WR-08 + IN-03 (commit e7d1dde)

- **WR-08:** `VLLMCommonMonitors.Start` now collects per-monitor start failures into `var errs []error` (with `fmt.Errorf("...: %w", err)` wrapping) and returns `errors.Join(errs...)`. Degrade-and-continue is preserved: every constructed monitor is still attempted and per-monitor warnings are still logged. `errors.Join(nil...)` returns nil, so the all-success path is unchanged — the orchestrator's `if err := g.auxMon.Start(ctx); err != nil` check at `monitor.go:387` is now live instead of dead. Added `errors` and `fmt` to the import block.
- **IN-03:** `GetDetailedStatistics` in `gpuebpf_linux.go` changed `result["device_monitoring_enabled"] = false` to `= e.IsDeviceMonitoringEnabled()`. Confirmed during read that `IsDeviceMonitoringEnabled` (gpuebpf_linux.go:263) reads `e.cudaUprobeMonitor` without acquiring `e.mu` — so the call is non-re-entrant under `GetDetailedStatistics`' `e.mu.RLock()`.

## Verification

- `go build ./...` exits 0 on Darwin (both tasks) — proves the CR-01 stub now has the matching method set.
- `GOOS=linux go build ./pkg/drivers/nvidia/...` clean (modulo the pre-existing vendored go-nvml cross-build artifact).
- `go vet ./pkg/drivers/...` clean (modulo the same vendored artifact, logged in deferred-items.md).
- All Task 1 + Task 2 grep acceptance criteria pass, including the symmetric body-shape greps on BOTH `CommonProbeMonitor.Close` and `VLLMMarkerMonitor.Close`:
  - `func (m *VLLMHelloMonitor) Stop() error` → 1; no-return variant → 0
  - `return c.Stop(ctx)` → 1; `return v.Stop(ctx)` → 1; both `Close` bodies are delegation-only
  - `errors.Join(errs...)` → 1; `errs = append(errs,` → 3 (marker, hello, common-probe)
  - `device_monitoring_enabled = false` → 0; `= e.IsDeviceMonitoringEnabled()` → 1
  - `"errors"` import present in aux_monitors.go

### D-07 build-discipline note

This plan touches a cgo-affected file (`gpuebpf_linux.go` carries a `#cgo` preamble) and `pkg/drivers/nvidia/` code consumed by `pkg/gpumon/`. The plan's `<verification>` block scopes the Darwin gate (`go build ./...` + `go vet ./pkg/drivers/...`) as the binding automated check for this Darwin worktree agent, with the Linux remote-gate explicitly noted as out-of-scope here ("runtime behavior is exercised on the Linux remote-gate"). Darwin gates are green; the `./scripts/remote-gate.sh "make build"` Linux gate is the orchestrator's post-merge responsibility per the Phase 7 sequential-worktree execution model.

## Deviations from Plan

None — plan executed exactly as written. The plan's pre-flight read instruction for IN-03 (confirm `IsDeviceMonitoringEnabled` is lock-free before wiring) was followed; the source is lock-free as the plan anticipated, so the direct method call was used.

## Threat Model Outcome

All four threats in the plan's STRIDE register are addressed:
- T-0715-01 (aux-monitor always-nil return) — mitigated by WR-08 fix.
- T-0715-02 (STUB-01 signature divergence) — mitigated by CR-01 fix.
- T-0715-03 (IN-06 duplicate-body false-pass) — mitigated; symmetric body-shape greps confirmed both old bodies removed.
- T-0715-04 (hardcoded false diagnostic) — resolved by IN-03 fix.

No new external inputs introduced. No threat flags raised.

## Known Stubs

None. `vllm_types_stub.go` is a legitimate `//go:build !linux` platform stub (cross-platform dev pattern), not an unfinished-work stub — its `Stop() error` now matches the linux contract, which is the entire point of the CR-01 fix.

## Commits

- `b2991a1` fix(07-15): restore STUB-01 signature pair + delegate Close to Stop
- `e7d1dde` fix(07-15): surface aux-monitor failures + honest device_monitoring_enabled

## Self-Check: PASSED

- Modified files all exist on disk: vllm_types_stub.go, common_probe_monitor_wrapper.go, vllm_marker_monitor_wrapper.go, aux_monitors.go, gpuebpf_linux.go — FOUND
- Commits b2991a1, e7d1dde present in `git log` — FOUND
