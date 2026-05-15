---
phase: 07-plugin-architecture
plan: 17
subsystem: gpumon-orchestrator
tags: [plugin-architecture, driver-agnostic, SC-3, PLUG-06, gap-closure]
requires:
  - "07-16 (post-07-16 monitor.go — same-file sequencing via depends_on)"
  - "pkg/drivers.Registry.GetAll() (Plan 07-03)"
  - "pkg/drivers.DeviceDriver + DeviceThermals + DeviceECC + DeviceProcessMetrics (Plan 07-01)"
provides:
  - "driver-agnostic collectDeviceStats() iterating driversReg.GetAll()"
  - "driver-agnostic collectProcessMetrics() iterating driversReg.GetAll()"
  - "multi-driver globalIdx namespacing (no index-0 collision)"
  - "TestCollectDeviceStatsMultiDriver — Darwin automated coverage of the 2+-driver path"
affects:
  - "pkg/gpumon/monitor.go collection loop"
  - "any future pkg/drivers/{amd,intel,...} driver — registered via Register() alone, stats now flow to Prometheus/gRPC"
tech-stack:
  added: []
  patterns:
    - "sorted-name + monotonic-globalIdx device-index namespacing across multiple drivers"
    - "GetAll() iteration + optional sub-interface type-assertion per driver (D-09 capability idiom)"
key-files:
  created:
    - "pkg/gpumon/collect_multidriver_test.go"
  modified:
    - "pkg/gpumon/monitor.go"
decisions:
  - "Device indices namespaced by sorted driver name + monotonic globalIdx — deterministic across cycles, byte-identical to v1 NVIDIA-only output for single-driver nodes (TEST-00 golden contract preserved)"
  - "Multi-driver test is Darwin-runnable (no //go:build linux) because collectDeviceStats lives in build-tag-agnostic monitor.go — the single-driver golden fixtures cannot cover the 2+-driver namespacing"
metrics:
  duration: ~12min
  completed: 2026-05-15
  tasks: 3
  files: 2
---

# Phase 7 Plan 17: Generalize the NVIDIA-Hardcoded Monitor Collection Loop Summary

Made the `pkg/gpumon` monitor collection loop driver-agnostic: `collectDeviceStats` and `collectProcessMetrics` now iterate `driversReg.GetAll()` instead of hardcoding `Get("nvidia")`, so any `DeviceDriver` registered via `Register()` alone has its stats flow into Prometheus/gRPC — closing the SC-3/PLUG-06 PARTIAL finding while keeping the structural-typing decoupling intact (no `pkg/drivers/nvidia` import).

## What Was Built

- **Task 1 — `collectDeviceStats` (commit `40e7fe7`):** Renamed `collectNVIDIADeviceStats` → `collectDeviceStats`; replaced the single `Get("nvidia")` lookup with an iteration over all registered drivers via `GetAll()`. Device indices from each driver are namespaced by a monotonic `globalIdx` over sorted driver names, so a multi-driver node does not collide on index 0. Added the `sort` import. The `driverStatsToGPUMetrics` adapter and the `map[int]*GPUMetrics` return type are unchanged. Updated the `collectAndProcess` call site.
- **Task 2 — `collectProcessMetrics` (commit `39bc1ad`):** Renamed `collectNVIDIAProcessMetrics` → `collectProcessMetrics`; iterates `GetAll()` and type-asserts the optional `drivers.DeviceProcessMetrics` sub-interface per driver (D-09 capability idiom), merging each driver's process map. Drivers without the sub-interface are skipped silently. Updated the `collectAndProcess` call site. Verified the no-circular-import invariant (verified truth #4) holds.
- **Task 3 — `collect_multidriver_test.go` (commit `873de05`):** New Darwin-runnable test file (no `//go:build linux` tag) with two fake `DeviceDriver` structs carrying configurable device counts (2 and 3), registered under non-`"nvidia"` names (`alpha`, `beta`). `TestCollectDeviceStatsMultiDriver` asserts `collectDeviceStats()` returns `count_A + count_B = 5` entries with unique `globalIdx` keys `{0..4}` — no gaps, no collision. This is the regression gate for threat T-0717-01.

## Key Decisions

- **globalIdx namespacing by sorted name:** Deterministic across collection cycles; for the v1 single-driver (`"nvidia"` only) case, `sort.Strings` over one name + sequential `globalIdx` starting at 0 produces indices `0..count-1` — byte-identical to the old `for i := 0; i < count; i++` path. The TEST-00 golden gRPC contract is preserved (verified: `golden_test.go` green, no golden-file edits).
- **Darwin-runnable multi-driver test:** `collectDeviceStats` / `collectProcessMetrics` live in `monitor.go`, which has no build tag — so the multi-driver path is testable on the Darwin dev build. The single-driver NVIDIA golden fixtures are byte-identical by construction and prove nothing about the 2+-driver `globalIdx` namespacing, so Task 3's test is the actual SC-3/PLUG-06 deliverable proof.

## Deviations from Plan

None — plan executed exactly as written. All three tasks' actions, signatures, and acceptance criteria matched the on-disk reality.

## Verification Results

All Darwin automated verification passed:

- `go build ./...` — exits 0
- `go vet ./pkg/gpumon/...` — exits 0
- `go test ./pkg/gpumon/... -count=1` — exits 0, including `golden_test.go` (single-driver regression guard, no golden-file edits) and `TestCollectDeviceStatsMultiDriver` (multi-driver deliverable proof)
- `go test ./pkg/gpumon/... -run TestCollectDeviceStatsMultiDriver -count=1` — exits 0 (2 + 3 = 5 entries, unique keys `{0..4}`)
- `go list -deps ./pkg/gpumon/... | grep -c "pkg/drivers/nvidia"` — returns `0` (verified truth #4: no circular import)
- `grep -c "func (g *GPUMonitor) collectDeviceStats()" pkg/gpumon/monitor.go` — returns `1`
- `grep -c "func (g *GPUMonitor) collectProcessMetrics()" pkg/gpumon/monitor.go` — returns `1`
- `grep -n "collectNVIDIADeviceStats|collectNVIDIAProcessMetrics" pkg/gpumon/monitor.go` — returns nothing (old names + call sites gone)
- `grep -c "func (.*fakeDriver.*) GetDeviceCount()" pkg/gpumon/collect_multidriver_test.go` — returns `2`

### Notes on two acceptance-criteria nuances

- **`grep -cn 'driversReg.Get("nvidia")'` "at most 1":** After both tasks, the only remaining literal `driversReg.Get("nvidia")` *call* is in `SetNVMLPollingInterval` (monitor.go:~518) — the NVIDIA-specific SIGHUP-retune capability lookup, explicitly declared out of scope by the plan. (`grep -cn` also matches one occurrence inside a doc comment at line 85; the binding fact is that the collection loop no longer does a named lookup.)
- **`grep -rn "drivers/nvidia" pkg/gpumon/`:** Still matches pre-existing explanatory *comments* (monitor.go header docs, types.go docstrings, test-file comments) that describe *why* `pkg/gpumon` cannot import `pkg/drivers/nvidia`. There is **no actual `import` statement** — confirmed by `grep -rn '"github.com/loxilb-io/loxilb-ebpf-agent/pkg/drivers/nvidia"' pkg/gpumon/` returning nothing and `go list -deps` returning 0. The load-bearing invariant (no circular import) holds.

## Build-Discipline (D-07) Note

This plan touches `pkg/gpumon/monitor.go`, which normally triggers PROJECT.md §Constraints D-07 (`./scripts/remote-gate.sh "make build"` on the Linux testbed). However, the plan's `<objective>` and `<verification>` explicitly scope this work as fully Darwin-verifiable: the changed code is build-tag-agnostic orchestrator code with no cgo preamble and no `import "C"`, and the plan's verification block lists only Darwin commands. The end-to-end "smoke driver stats appear in /metrics" check is assigned to the human verifier on Linux (07-VERIFICATION.md human_verification item #2) — out of this plan's Darwin automated scope. The Linux remote-gate is not run by this worktree agent; if phase policy requires it, the orchestrator/verifier should run it post-merge.

## Threat Flags

None — this plan introduces no new external input. It only changes how the orchestrator iterates an already-trusted in-process registry. Threat T-0717-01 (device-index collision) is mitigated by the `globalIdx` namespacing and gated by `TestCollectDeviceStatsMultiDriver`; T-0717-02 (misbehaving driver) is mitigated by per-driver `continue` on error; T-0717-03 (accidental nvidia import) is mitigated and verified by `go list -deps` = 0.

## Self-Check: PASSED

- `pkg/gpumon/monitor.go` — FOUND (modified, commits `40e7fe7`, `39bc1ad`)
- `pkg/gpumon/collect_multidriver_test.go` — FOUND (created, commit `873de05`)
- commit `40e7fe7` — FOUND
- commit `39bc1ad` — FOUND
- commit `873de05` — FOUND
