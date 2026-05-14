---
phase: 07-plugin-architecture
plan: 01
subsystem: infra
tags: [plugin-architecture, device-driver, interface, go, gpu, nvml]

# Dependency graph
requires:
  - phase: 06-production-hardening
    provides: clean Phases 1-6 completion gating Tier B; recordError typed-enum (extended in 07-03/07-04)
provides:
  - "pkg/drivers package — new leaf-clean Go package"
  - "DeviceDriver interface — 5 core methods (Initialize, GetDeviceCount, GetDeviceInfo, GetDeviceStats, Shutdown)"
  - "DeviceThermals + DeviceECC + DeviceProcessMetrics — 3 optional sub-interfaces (D-09 layered design)"
  - "DeviceInfo + DeviceStats + ProcessMetrics + ThrottlingState + ECCStats — 5 shared types"
  - "Wave-0 t.Skip scaffold (D-16) — driver_test.go with 3 tests un-gated by Plan 07-05"
affects: [07-02-probeprovider-sink, 07-03-registries, 07-04-lifecycle-health, 07-05-nvidia-refactor]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Layered interface design: core required interface + optional sub-interfaces gated by type assertion (Go-idiomatic per io.Reader/io.ReaderAt)"
    - "Consumer-driven minimal type subset: DeviceInfo/DeviceStats derive from pkg/gpumon/types.go GPUMetrics fields actually read by consumers"
    - "Wave-0 t.Skip scaffold (D-16) extended from Phases 02-00/02.1-01/03-01/05-01/06-01 to Phase 7"

key-files:
  created:
    - pkg/drivers/driver.go
    - pkg/drivers/doc.go
    - pkg/drivers/driver_test.go
  modified: []

key-decisions:
  - "DeviceInfo/DeviceStats field set finalized as consumer-driven minimal subset (RESEARCH §3 Open Question #3 closed): DeviceInfo = Index/UUID/Name/PCIeBus; DeviceStats = Temperature/PowerUsage/MemoryUsed/MemoryTotal/MemoryFree/GPUUtilization/MemoryUtilization/SMClock/MemClock"
  - "SMClock/MemClock kept in DeviceStats AND surfaced via DeviceThermals.GetThrottlingState ThrottlingState.ClockSM/ClockMemory — per plan code blocks; no duplication concern flagged by planner"
  - "pkg/drivers is leaf-clean — imports only context; zero internal package deps confirmed via go list -deps"

patterns-established:
  - "Layered DeviceDriver contract: core 5-method interface + 3 optional sub-interfaces; consumers type-assert to gate vendor-specific capability"
  - "Wave-0 scaffold Skip-reason text encodes 'un-gated by Plan 07-NN (descriptor)' for grep-driven downstream un-gating"

requirements-completed: [PLUG-01]

# Metrics
duration: 5min
completed: 2026-05-14
---

# Phase 7 Plan 01: DeviceDriver Interface Surface Summary

**Layered DeviceDriver plugin contract — 5 core methods + DeviceThermals/DeviceECC/DeviceProcessMetrics sub-interfaces + 5 shared types in a new leaf-clean pkg/drivers package**

## Performance

- **Duration:** ~5 min
- **Started:** 2026-05-14T05:27:00Z
- **Completed:** 2026-05-14T05:31:35Z
- **Tasks:** 3
- **Files modified:** 3 (all created)

## Accomplishments

- Declared the `DeviceDriver` interface (PLUG-01) — 5 core methods every vendor driver must implement: `Initialize`, `GetDeviceCount`, `GetDeviceInfo`, `GetDeviceStats`, `Shutdown`.
- Declared 3 optional sub-interfaces per D-09 layered design: `DeviceThermals`, `DeviceECC`, `DeviceProcessMetrics` — core consumers type-assert to gate vendor-specific behavior (Go-idiomatic per io.Reader/io.ReaderAt).
- Declared 5 shared types — `DeviceInfo`, `DeviceStats`, `ProcessMetrics`, `ThrottlingState`, `ECCStats` — as the consumer-driven minimal subset of `pkg/gpumon/types.go` GPUMetrics (RESEARCH §3 Open Question #3 closed).
- Shipped Wave-0 t.Skip scaffold (D-16) — `driver_test.go` with 3 tests (`TestDeviceDriverInterface`, `TestSubInterfaceAssertion`, `TestDeviceInfoStatsMinimalFieldSet`), each un-gated by Plan 07-05.
- New `pkg/drivers` package is leaf-clean: imports only `context`, no CGO, no `init()`, no build tags. Zero touches to existing code.

## Task Commits

All three tasks shipped in a single atomic commit per the plan's Task 3 instruction (D-25 discipline — interface + scaffold cannot be meaningfully split):

1. **Task 1: Wave-0 t.Skip scaffold (D-16) — driver_test.go** — `635d822` (feat)
2. **Task 2: Declare DeviceDriver + 3 sub-interfaces + shared types** — `635d822` (feat)
3. **Task 3: Verify build, vet, t.Skip, and commit** — `635d822` (feat)

_Single atomic commit `635d822` covers all 3 files per Task 3's "single atomic commit" instruction._

## Files Created/Modified

- `pkg/drivers/driver.go` — `DeviceDriver` core 5-method interface + `DeviceThermals`/`DeviceECC`/`DeviceProcessMetrics` sub-interfaces + 5 shared types (`DeviceInfo`, `DeviceStats`, `ProcessMetrics`, `ThrottlingState`, `ECCStats`). Imports only `context`.
- `pkg/drivers/doc.go` — package documentation anchor; references future v2 hardware (AMD/Intel placeholder packages, Plan 07-08).
- `pkg/drivers/driver_test.go` — 3 Wave-0 `t.Skip` tests (`package drivers` white-box, stdlib `testing` only), each Skip reason encoding `un-gated by Plan 07-05`.

## Interface Signatures Locked

```go
type DeviceDriver interface {
    Initialize(ctx context.Context) error
    GetDeviceCount() (int, error)
    GetDeviceInfo(deviceID int) (*DeviceInfo, error)
    GetDeviceStats(deviceID int) (*DeviceStats, error)
    Shutdown(ctx context.Context) error
}
type DeviceThermals interface       { GetThrottlingState(deviceID int) (*ThrottlingState, error) }
type DeviceECC interface            { GetECCErrors(deviceID int) (*ECCStats, error) }
type DeviceProcessMetrics interface { GetProcessMetrics() (map[uint32]*ProcessMetrics, error) }
```

Shared type field sets:
- `DeviceInfo`: `Index int`, `UUID string`, `Name string`, `PCIeBus string`
- `DeviceStats`: `Temperature/PowerUsage uint32`, `MemoryUsed/MemoryTotal/MemoryFree uint64`, `GPUUtilization/MemoryUtilization/SMClock/MemClock uint32`
- `ProcessMetrics`: `PID uint32`, `Name string`, `GPUMemAllocated/KernelLaunches uint64`
- `ThrottlingState`: `IsThrottling bool`, `ClockSM/ClockMemory uint32`
- `ECCStats`: `CorrectedErrors/UncorrectedErrors uint64`

## Wave-0 Test Names (un-gating refs)

| Test | Un-gated by |
|------|-------------|
| `TestDeviceDriverInterface` | Plan 07-05 (NVIDIADriver satisfies core 5 methods) |
| `TestSubInterfaceAssertion` | Plan 07-05 (NVIDIADriver satisfies 3 sub-interfaces; type-assertion gating per D-09) |
| `TestDeviceInfoStatsMinimalFieldSet` | Plan 07-05 (DeviceInfo/DeviceStats round-trip from GPUMetrics) |

## Plan 07-02..05 Un-gating Refs

- **Plan 07-02** — adds `ProbeProvider` + `Sink` interfaces (sibling `pkg/probes` package).
- **Plan 07-03** — adds sibling `Registry` types (`pkg/drivers/registry.go` + `pkg/probes/registry.go`) + `main.go` `Register` wiring.
- **Plan 07-04** — wires lifecycle (degrade-and-continue) + `agent_plugin_health` gauge + type-assertion gates in `pkg/gpumon/health_score.go`.
- **Plan 07-05** — lands `pkg/drivers/nvidia/` NVIDIADriver implementing `DeviceDriver` + all 3 sub-interfaces; un-gates all 3 Wave-0 tests.

## Decisions Made

- **DeviceInfo/DeviceStats field set finalized** (RESEARCH §3 Open Question #3 closed): implemented verbatim from the plan's Task 2 code block — the planner resolved the open question by specifying the exact consumer-driven subset. `DeviceInfo` carries static identity (Index/UUID/Name/PCIeBus); `DeviceStats` carries per-poll snapshot (9 numeric fields). SMClock/MemClock appear in both `DeviceStats` and `ThrottlingState` per the plan's code blocks — the planner's doc-comment notes the throttling-state path is the canonical one for health-score consumption.
- **Leaf-clean package confirmed**: `go list -deps ./pkg/drivers/` shows zero internal package dependencies; only stdlib `context` imported. Doc-comment references to `pkg/gpumon/*` paths are comments only, not imports.

## Deviations from Plan

None - plan executed exactly as written. The plan's Task 2/Task 1 `<action>` code blocks were implemented verbatim.

## Issues Encountered

- **`grep -c "t.Skip"` acceptance criterion vs. comment text:** the plan's own example test-file code contained a comment line with the literal substring `t.Skip` ("Phase 7 Wave-0 t.Skip scaffolds"), which made `grep -c "t.Skip"` return 4 instead of the expected 3. Resolved by rewording the comment to "Phase 7 Wave-0 scaffolds" (no semantic change; the 3 `t.Skip()` call sites are intact). This is a cosmetic alignment of the file with its own acceptance criterion, not a deviation from plan intent.
- **`go test` SKIP-count verification:** `go test` without `-v` does not print `SKIP` lines, so the plan's `grep -c SKIP` check initially returned 0. Re-ran with `-v` to confirm 3 `--- SKIP` lines, 0 `--- FAIL`. The package compiles and tests pass either way.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- The `DeviceDriver` contract surface is locked and compiles green on Linux + Darwin (`go vet` clean on both via `GOOS=` cross-check).
- Plan 07-02 (ProbeProvider + Sink) and Plan 07-03 (registries) can proceed — both are Wave-1 and depend on this interface surface existing.
- No blockers. The `pkg/drivers/{amd,intel}` placeholder packages and `pkg/drivers/nvidia` implementation land in later plans (07-08, 07-05 respectively) — not required for downstream Wave-1 work.

## Self-Check: PASSED

- `pkg/drivers/driver.go` — FOUND
- `pkg/drivers/doc.go` — FOUND
- `pkg/drivers/driver_test.go` — FOUND
- Commit `635d822` — FOUND (`feat(07-01): plug-01 — DeviceDriver interface + 3 sub-interfaces (D-09)`)
- `go vet ./pkg/drivers/...` exits 0; `go test -v` shows 3 SKIP / 0 FAIL; cross-platform vet (darwin+linux) clean
- `git diff HEAD~1 HEAD` touches exactly 3 files, all under `pkg/drivers/`; zero touches to pkg/gpumon, pkg/commonmon, pkg/aimon, main.go

---
*Phase: 07-plugin-architecture*
*Completed: 2026-05-14*
