---
phase: 07-plugin-architecture
plan: 05
subsystem: drivers
tags: [plugin-architecture, nvidia, nvml, device-driver, file-move, go, git-mv]

# Dependency graph
requires:
  - phase: 07-plugin-architecture
    provides: "Plan 07-01 DeviceDriver interface + 3 sub-interfaces (pkg/drivers/driver.go) — NVIDIADriver implements all 4"
  - phase: 07-plugin-architecture
    provides: "Plan 07-03 drivers.Registry + main.go staged Register call sites + DriversConfig schema"
  - phase: 07-plugin-architecture
    provides: "Plan 07-04 UseDriversRegistry hook + InitializeAll degrade-and-continue + agent_plugin_health gauge + ApplyPluginHealth"
  - phase: 03-dependency-modernization
    provides: "DEP-01 D-02 NVML graceful-boot (go-nvml runtime dlopen) — preserved verbatim through the move"
provides:
  - "pkg/drivers/nvidia/ — NVML driver package: nvml_linux.go + nvml_stub.go (relocated) + driver.go (NVIDIADriver adapter) + doc.go + nvml_test.go"
  - "NVIDIADriver — implements drivers.DeviceDriver + DeviceThermals + DeviceECC + DeviceProcessMetrics (D-09 contract validator)"
  - "pkg/gpumon — NVMLMonitor interface DELETED (D-13); orchestrator consumes drivers.Get(\"nvidia\")"
  - "pkg/drivers/registry.go + pkg/probes/registry.go — Names() helpers (Landmine 8 pre-create input)"
  - "main.go — drivers.Register(\"nvidia\", nvidia.New(opts)) call site + ApplyPluginHealth pre-create"
  - "pkg/drivers — TestSubInterfaceAssertion + TestDeviceInfoStatsMinimalFieldSet un-gated (D-16)"
affects: [07-06, 07-07]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "git mv preserves history on package relocation; package rename gpumon -> nvidia + import-path rewrite"
    - "Adapter wrapping: NVIDIADriver wraps internal *nvmlMonitorImpl, translates gpumon.GPUMetrics <-> drivers.DeviceStats/DeviceInfo/ThrottlingState/ECCStats"
    - "Optional capability via local type-assertion interface (nvmlPollingTuner in monitor.go) — avoids widening the pkg/drivers DeviceDriver contract for the CONF-06 SIGHUP retune"
    - "Concern split on move: the NVML-anchored CalculateHealthScore + SimpleHealthScoreConfig stayed in pkg/gpumon (TEST-00 golden-path consumers) while the NVML monitor moved out"

key-files:
  created:
    - pkg/drivers/nvidia/driver.go
    - pkg/drivers/nvidia/doc.go
    - pkg/drivers/nvidia/nvml_test.go
    - pkg/gpumon/nvml_score.go
    - pkg/gpumon/nvml_score_stub.go
  modified:
    - pkg/drivers/nvidia/nvml_linux.go
    - pkg/drivers/nvidia/nvml_stub.go
    - pkg/drivers/nvidia/nvml_graceful_test.go
    - pkg/gpumon/types.go
    - pkg/gpumon/types_linux.go
    - pkg/gpumon/types_stub.go
    - pkg/gpumon/monitor.go
    - pkg/drivers/registry.go
    - pkg/drivers/registry_test.go
    - pkg/probes/registry.go
    - main.go
    - .planning/phases/04-build-system-stub-consistency/STUB-01-AUDIT.md

key-decisions:
  - "Single atomic commit per D-25 (the plan's explicit Task 3 instruction) — the move + interface deletion + orchestrator refactor cannot compile independently, so per-task commits would leave intermediate non-building states. The plan's must_haves + acceptance criteria (git log -1 starts with feat(07-05): + rename detection across HEAD~1) require one commit."
  - "Rule 3 blocking-fix: the plan's idealized sketch assumed nvml_{linux,stub}.go could move wholesale. Reality — CalculateHealthScore / SimpleHealthScoreConfig / DefaultHealthScoreConfig are consumed by pkg/gpumon/grpc.go + prometheus.go (TEST-00 golden path) and NVMLConfig / NewNVMLMonitorReal by types_linux.go. Split the files: the NVML monitor (nvmlMonitorImpl + NVMLConfig + NewNVMLMonitorReal) moved to pkg/drivers/nvidia/; the scoring helpers stayed in pkg/gpumon as new nvml_score.go / nvml_score_stub.go (code preserved VERBATIM — no behavior change)."
  - "Rule 3 blocking-fix: NewNVMLMonitor in types_linux.go / types_stub.go returned the now-deleted NVMLMonitor interface and was dead once monitor.go stopped calling it — deleted both with audit comments (the orchestrator consumes drivers.Get(\"nvidia\") per D-13)."
  - "NVIDIADriver exposes SetPollingInterval as an extra method (NOT a pkg/drivers interface). monitor.go's SetNVMLPollingInterval type-asserts a local nvmlPollingTuner interface — keeps the registry surface narrow (D-13) while preserving the CONF-06 SIGHUP NVML-retune behavior."
  - "ApplyPluginHealth wired in main.go per the plan acceptance criterion; monitor.Start (Plan 07-04) re-applies it idempotently — both coexist, main.go closes the early-scrape timing window (Landmine 8)."

patterns-established:
  - "Driver package relocation recipe: git mv the _linux/_stub pair + test, package rename, import-path rewrite, split out symbols that stay-behind consumers depend on, create the DeviceDriver adapter"
  - "Optional driver capability not in the core interface: expose an extra method on the concrete driver + a local type-assertion interface in the consumer"

requirements-completed: [PLUG-05]

# Metrics
duration: ~75min
completed: 2026-05-14
---

# Phase 7 Plan 05: PLUG-05 Plan A — NVIDIA NVML Relocated to pkg/drivers/nvidia/ Summary

**The NVIDIA NVML monitor moved from `pkg/gpumon/` to `pkg/drivers/nvidia/` via `git mv` (history preserved), `NVIDIADriver` now implements the full `pkg/drivers` contract (DeviceDriver + 3 sub-interfaces), the subsumed `NVMLMonitor` interface is deleted, the orchestrator consumes NVIDIA exclusively through `drivers.Get("nvidia")`, and `main.go` lands the first concrete `drivers.Register("nvidia", nvidia.New(opts))` — TEST-00 golden fixtures byte-identical and Phase 3 NVML graceful-boot intact.**

## Performance

- **Duration:** ~75 min
- **Tasks:** 3 (executed sequentially; single atomic commit per D-25)
- **Files:** 5 created, 12 modified (3 of those are `git mv` relocations)
- **Commits:** 1 atomic `feat(07-05):` commit (per D-25 + plan Task 3 instruction)

## Accomplishments

### Task 1 — NVML pair relocated + NVIDIADriver adapter created

- **`git mv` relocations** (history preserved — `git log --follow` works):
  - `pkg/gpumon/nvml_linux.go` → `pkg/drivers/nvidia/nvml_linux.go` (`package gpumon` → `package nvidia`)
  - `pkg/gpumon/nvml_stub.go` → `pkg/drivers/nvidia/nvml_stub.go`
  - `pkg/gpumon/nvml_graceful_test.go` → `pkg/drivers/nvidia/nvml_graceful_test.go`
- **`pkg/drivers/nvidia/nvml_linux.go`** — package rename; the orchestrator-shared `GPUMetrics` / `ProcessMetrics` / `HealthScore` types referenced via the `gpumon` import alias; `NewNVMLMonitorReal` now returns the concrete `*nvmlMonitorImpl` (the `NVMLMonitor` interface is deleted, D-13); Phase 3 DEP-01 D-02 `ERROR_LIBRARY_NOT_FOUND` graceful-boot path preserved **verbatim**.
- **`pkg/drivers/nvidia/nvml_stub.go`** — rewritten as the Phase 4 STUB-01 paired non-Linux stub: identical exported signatures (`NVMLConfig`, `DefaultNVMLConfig`, `NewNVMLMonitorReal`) + a stub `nvmlMonitorImpl` with no-op / `runtime.GOOS`-error methods.
- **`pkg/drivers/nvidia/driver.go`** (NEW) — `NVIDIADriver` adapter wrapping `*nvmlMonitorImpl`, implementing all 4 `pkg/drivers` interfaces (see method map below) + `New(opts *options.Options) *NVIDIADriver`.
- **`pkg/drivers/nvidia/doc.go`** (NEW) — package doc anchoring the FLAT layout (07-RESEARCH §2).
- **`pkg/drivers/nvidia/nvml_test.go`** (NEW, `//go:build linux`) — 4 compile-time interface-satisfaction assertions + the D-16 Wave-0 `t.Skip` scaffold `TestNVIDIADriverIntegration`.
- **STUB-01-AUDIT.md** — the `pkg/gpumon/nvml_linux.go` row updated to the new `pkg/drivers/nvidia/` path with a Phase 7 relocation note.

### Task 2 — NVMLMonitor interface deleted; orchestrator refactored to the registry

- **`pkg/gpumon/types.go`** — `NVMLMonitor` interface DELETED (D-13) with an audit comment at the deletion site; the `mockNVMLMonitor` test double deleted alongside it. `GPUMetrics`, `ProcessMetrics`, `EBPFMonitor`, `EBPFMonitorConfig` all retained.
- **`pkg/gpumon/types_linux.go` + `types_stub.go`** — `NewNVMLMonitor` factory DELETED (Rule 3 blocking-fix — it returned the deleted interface and became dead code once `monitor.go` stopped calling it; audit comments left in place).
- **`pkg/gpumon/monitor.go`** — the `nvmlMon NVMLMonitor` struct field DELETED. `NewGPUMonitor` no longer constructs an NVML monitor. `Start` no longer calls `g.nvmlMon.Start` (the registry `InitializeAll` brings NVIDIA up via the D-06 degrade-and-continue path). `Close` shuts NVIDIA down via `g.driversReg.ShutdownAll`. `collectAndProcess` reaches NVIDIA through two new helpers — `collectNVIDIADeviceStats` / `collectNVIDIAProcessMetrics` — that call `g.driversReg.Get("nvidia")` and adapt `drivers.DeviceStats` (+ `DeviceInfo` + `ThrottlingState` + `ECCStats`) back to `GPUMetrics` via the new unexported `driverStatsToGPUMetrics` adapter. `SetNVMLPollingInterval` type-asserts the local `nvmlPollingTuner` interface on the registry driver.
- **`pkg/gpumon/nvml_score.go` + `nvml_score_stub.go`** (NEW pair) — `SimpleHealthScoreConfig`, `DefaultHealthScoreConfig`, `CalculateHealthScore` preserved **verbatim** from the pre-move `nvml_linux.go` / `nvml_stub.go`. These stayed in `pkg/gpumon` because `grpc.go` + `prometheus.go` call `CalculateHealthScore` on the TEST-00 golden path (D-04 forbids touching that contract).

### Task 3 — main.go Register + un-gate Plan 07-01 SKIPs + Linux remote-gate

- **`main.go`** — `TODO(07-05)` replaced with the real `drivers.Register("nvidia", nvidia.New(opts))` (gated on `opts.Drivers.NVIDIA.Enabled`); `nvidia` import added; the `plugin_registered_pending` log line for `nvidia` removed (scheduler/memory/thermal staging kept); `exporter.ApplyPluginHealth(driversReg.Names(), probesReg.Names())` pre-create wired (Landmine 8); per-plan `TODO(07-09/10/11)` markers retained.
- **`pkg/drivers/registry.go` + `pkg/probes/registry.go`** — `Names()` helper added to both (sorted, stable — input to `ApplyPluginHealth`).
- **`pkg/gpumon/monitor.go`** — `GetExporter()` accessor added.
- **`pkg/drivers/registry_test.go`** — `TestSubInterfaceAssertion` + `TestDeviceInfoStatsMinimalFieldSet` un-gated (D-16): real assertions using the in-package `mockDriver` + new `mockRichDriver` test doubles (the `drivers` package cannot import `pkg/drivers/nvidia` — that would be an import cycle; NVIDIADriver's own interface satisfaction is asserted in `nvml_test.go`).

## NVIDIADriver method → internal NVML mapping

| pkg/drivers interface method | NVIDIADriver implementation | internal nvmlMonitorImpl call |
|---|---|---|
| `Initialize(ctx)` | `d.monitor.Start(ctx)` | `Start` (Phase 3 graceful-boot path) |
| `GetDeviceCount()` | `d.monitor.GetDeviceCount(), nil` | `GetDeviceCount` |
| `GetDeviceInfo(id)` | `DeviceInfo{Index, Name}` from device map | `GetDeviceStats()[id]` |
| `GetDeviceStats(id)` | `DeviceStats{Temperature, PowerUsage, Memory*, *Utilization, SMClock←ClockSM, MemClock←ClockMemory}` | `GetDeviceStats()[id]` |
| `Shutdown(ctx)` | `d.monitor.Stop()` | `Stop` |
| `GetThrottlingState(id)` (DeviceThermals) | `ThrottlingState{IsThrottling, ClockSM, ClockMemory}` | `GetDeviceStats()[id]` |
| `GetECCErrors(id)` (DeviceECC) | `ECCStats{UncorrectedErrors←ECCErrors, CorrectedErrors=0}` | `GetDeviceStats()[id]` |
| `GetProcessMetrics()` (DeviceProcessMetrics) | `map[pid]ProcessMetrics{PID, Name←ProcessName, GPUMemAllocated←GPUMemoryAllocated, KernelLaunches}` | `GetProcessMetrics()` |
| `SetPollingInterval(d)` (extra — not a pkg/drivers interface) | `d.monitor.SetPollingInterval(d)` | `SetPollingInterval` |

Deleted interface: **`NVMLMonitor`** (pkg/gpumon/types.go) — subsumed by `drivers.DeviceDriver` + the 3 sub-interfaces per D-13.

D-16 Wave-0 scaffold landed: **`TestNVIDIADriverIntegration`** (`pkg/drivers/nvidia/nvml_test.go`, `t.Skip` — un-gated by Phase 9 TEST-06).

## main.go insertion points

- **Imports** (~line 34): added `pkg/drivers/nvidia`.
- **Register call site** (`runAgent`, ~lines 245-252): `if opts.Drivers.NVIDIA.Enabled { driversReg.Register("nvidia", nvidia.New(opts)) }` replacing the `TODO(07-05)` comment.
- **ApplyPluginHealth pre-create** (~lines 264-270): `if exporter := monitor.GetExporter(); exporter != nil { exporter.ApplyPluginHealth(driversReg.Names(), probesReg.Names()) }` after `UseDriversRegistry`/`UseProbesRegistry`.

## Regression tests verified (Linux remote-gate)

- **`TestGoldenFixtures`** — PASS; `testdata/golden/grpc_*.json` byte-identical (`git status` clean — TEST-00 D-19 contract guarded).
- **`TestNVMLGracefulOnMissingLibrary`** — relocated to `pkg/drivers/nvidia/`, test body unchanged; `pkg/drivers/nvidia` package tests `ok` on the Linux testbed (Phase 3 DEP-01 D-02 preserved).
- **`TestDeviceDriverInterface` / `TestSubInterfaceAssertion` / `TestDeviceInfoStatsMinimalFieldSet`** — all PASS (Plan 07-01 SKIPs un-gated).
- **`TestNVIDIADriverIntegration`** — SKIP (D-16 scaffold, still gated until Phase 9 TEST-06).

## STUB-01-AUDIT.md path updates

- `.planning/phases/04-build-system-stub-consistency/STUB-01-AUDIT.md` — the NVML row repointed `pkg/gpumon/nvml_linux.go` → `pkg/drivers/nvidia/nvml_linux.go` and `nvml_stub.go` → `pkg/drivers/nvidia/nvml_stub.go`, with a Phase 7 relocation note recording that `SimpleHealthScoreConfig` / `CalculateHealthScore` stayed in `pkg/gpumon`.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 3 - Blocking] File-split on move — scoring helpers stayed in pkg/gpumon**
- **Found during:** Task 1
- **Issue:** The plan's idealized Task 1 sketch assumed `nvml_{linux,stub}.go` could move wholesale. Reality: `CalculateHealthScore`, `SimpleHealthScoreConfig`, `DefaultHealthScoreConfig` (defined in those files) are consumed by `pkg/gpumon/grpc.go:284,342` + `pkg/gpumon/prometheus.go:850` — the TEST-00 golden path. A wholesale `git mv` would break `pkg/gpumon` compilation.
- **Fix:** Split the files. The NVML *monitor* (`nvmlMonitorImpl` + `NVMLConfig` + `NewNVMLMonitorReal`) moved to `pkg/drivers/nvidia/`. The scoring helpers stayed in `pkg/gpumon` as new `nvml_score.go` / `nvml_score_stub.go` (a Phase 4 STUB-01 paired set) — code preserved **verbatim**, zero behavior change. `pkg/drivers/nvidia`'s `CalculateAllHealthScores` now delegates to `gpumon.CalculateHealthScore` so the scoring math has one definition.
- **Files modified:** pkg/drivers/nvidia/nvml_linux.go, pkg/drivers/nvidia/nvml_stub.go, pkg/gpumon/nvml_score.go (new), pkg/gpumon/nvml_score_stub.go (new)
- **Commit:** single atomic `feat(07-05):`

**2. [Rule 3 - Blocking] NewNVMLMonitor factory deleted from types_linux.go / types_stub.go**
- **Found during:** Task 2
- **Issue:** `NewNVMLMonitor` (in `types_linux.go` + `types_stub.go`) returned the `NVMLMonitor` interface being deleted by D-13 and used `mockNVMLMonitor` / `NVMLConfig` / `NewNVMLMonitorReal`. Once `monitor.go` was refactored to consume `drivers.Get("nvidia")`, `NewNVMLMonitor` had zero callers.
- **Fix:** Deleted `NewNVMLMonitor` from both files (audit comments left in place pointing to the registry path). The plan's Task 2 scoped only `types.go` + `monitor.go`, but the interface deletion necessarily breaks `types_linux.go`/`types_stub.go` — a direct consequence of the in-scope D-13 change.
- **Files modified:** pkg/gpumon/types_linux.go, pkg/gpumon/types_stub.go
- **Commit:** single atomic `feat(07-05):`

**3. [Rule 3 - Blocking] SetPollingInterval preserved via local type-assertion interface**
- **Found during:** Task 2
- **Issue:** `GPUMonitor.SetNVMLPollingInterval` (CONF-06 SIGHUP reload, wired from `main.go`) called `g.nvmlMon.SetPollingInterval(d)`. After deleting the `nvmlMon` field, the registry returns `drivers.DeviceDriver` which has no `SetPollingInterval` — and widening the `pkg/drivers` core interface for an NVIDIA-specific retune is scope creep against D-13's "keep the registry surface narrow".
- **Fix:** `NVIDIADriver` exposes `SetPollingInterval` as an extra method (not a `pkg/drivers` interface). `monitor.go` declares a local `nvmlPollingTuner` interface and type-asserts the registry driver against it — degrade-gracefully no-op if absent. Preserves the SIGHUP NVML-retune behavior with zero `pkg/drivers` contract change.
- **Files modified:** pkg/drivers/nvidia/driver.go, pkg/gpumon/monitor.go
- **Commit:** single atomic `feat(07-05):`

**4. [Process] Single atomic commit instead of per-task commits**
- **Found during:** Task 3
- **Issue:** The GSD executor protocol mandates per-task commits; the plan's Task 3 explicitly mandates ONE atomic commit per D-25.
- **Fix:** Followed the plan's explicit D-25 instruction — the move + interface deletion + orchestrator refactor cannot compile independently, so per-task commits would leave non-building intermediate states. The plan's must_haves + Task 3 acceptance criteria (`git log -1 --format=%s` starts with `feat(07-05):`, `git diff --name-status HEAD~1 HEAD` rename detection) both require a single commit. D-25 takes precedence here.
- **Files modified:** none (process note)

**Total deviations:** 3 auto-fixed blocking issues + 1 process note. No interface/schema deviation from plan intent — the NVMLMonitor → DeviceDriver mapping, the interface deletion, and the registry-mediated orchestrator refactor all match the plan exactly.

## Deferred Issues

The plan's `./scripts/remote-gate.sh` Linux gate was run successfully from this worktree (the main repo's `.vscode/sftp.json` was copied in as gitignored config) — `make generate-ebpf && go build ./...` exits 0, and `go test ./pkg/gpumon/... ./pkg/drivers/... ./pkg/probes/... -count=1 -race` is `ok` for all 4 packages. No deferred items.

Pre-existing cross-compile noise (`GOOS=linux go build` from a darwin host fails on vendored `go-nvml` `undefined: Return` + bpf2go-generated `cudaTrace*` symbols) is already logged in `.planning/phases/07-plugin-architecture/deferred-items.md` from Plan 07-03 — not caused by this plan; the authoritative Linux check is the remote-gate, which passes.

## Verification Results

- **Linux remote-gate** `make generate-ebpf && go build ./...` → `BUILD_OK` (exit 0).
- **Linux remote-gate** `go test ./pkg/gpumon/... ./pkg/drivers/... ./pkg/probes/... -count=1 -timeout=180s -race` → `ok` for `gpumon`, `drivers`, `drivers/nvidia`, `probes`; `RACE_EXIT=0`.
- **Darwin local** `go build ./...` exits 0; `go vet ./pkg/drivers/... ./pkg/probes/...` clean.
- `testdata/golden/grpc_*.json` — `git status` clean, byte-identical (TEST-00 invariant).
- All Task 1/2/3 grep-based acceptance criteria pass (file existence, package names, build tags, interface assertions, NVMLMonitor deletion + audit comment, registry fields, `drivers.Register` call site, TODO removal, un-gated tests).
- Phase 4 STUB-01 invariant: every `_linux.go` has a matching `_stub.go` with identical exported signatures — `pkg/drivers/nvidia/nvml_{linux,stub}.go` and `pkg/gpumon/nvml_score{,_stub}.go`.

## Next Phase Readiness

- Plan 07-06 (PLUG-05 Plan B) relocates the CUDA uprobe files (`cuda_uprobe.go`, `cuda_types.go`, `gpuebpf_linux.go`, `types_linux.go`/`types_stub.go`) to `pkg/drivers/nvidia/` — `types_linux.go`/`types_stub.go` are now slimmer (the `NewNVMLMonitor` factory is gone), which simplifies that move.
- Plan 07-07 (PLUG-05 Plan C) relocates the vLLM monitor wrappers and refactors `health_score.go` for the D-15 sub-interface-gated renormalization — the `NVIDIADriver` sub-interface assertions this plan landed are the gates that refactor will consume.
- The `nvml_score.go` / `nvml_score_stub.go` split is a known follow-up: a future plan may unify `CalculateHealthScore` with `health_score.go`'s `CalculateHealthScoreFromMetrics` (two scoring functions coexist today — out of Phase 7 scope, no behavior change).
- No blockers.

## Self-Check: PASSED

- `pkg/drivers/nvidia/nvml_linux.go` — FOUND
- `pkg/drivers/nvidia/nvml_stub.go` — FOUND
- `pkg/drivers/nvidia/driver.go` — FOUND
- `pkg/drivers/nvidia/doc.go` — FOUND
- `pkg/drivers/nvidia/nvml_test.go` — FOUND
- `pkg/drivers/nvidia/nvml_graceful_test.go` — FOUND
- `pkg/gpumon/nvml_score.go` — FOUND
- `pkg/gpumon/nvml_score_stub.go` — FOUND
- `pkg/gpumon/nvml_linux.go` — ABSENT (relocated, as expected)
- `pkg/gpumon/nvml_stub.go` — ABSENT (relocated, as expected)
- Linux remote-gate build + race tests — PASS (BUILD_OK, RACE_EXIT=0)
- Atomic commit `8c591bb` — FOUND (`feat(07-05): plug-05 plan A — NVIDIA NVML relocated to pkg/drivers/nvidia/`)
- `git diff --name-status HEAD~1 HEAD -M | grep -cE '^R.*nvml_(linux|stub).go'` → 2 (rename detection captured both file moves)
- `git log --follow pkg/drivers/nvidia/nvml_linux.go` shows pre-move history — `git mv` preserved history

---
*Phase: 07-plugin-architecture*
*Completed: 2026-05-14*
