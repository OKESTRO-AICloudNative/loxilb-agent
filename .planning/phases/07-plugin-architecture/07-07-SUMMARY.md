---
phase: 07-plugin-architecture
plan: 07
subsystem: drivers
tags: [plugin-architecture, nvidia, vllm, common-probe, health-score, cgo, file-move, git-mv, renormalization, go]

# Dependency graph
requires:
  - phase: 07-plugin-architecture
    provides: "Plan 07-05 — pkg/drivers/nvidia/ package + NVIDIADriver + DeviceThermals/DeviceECC sub-interfaces; the nvidia package state Plan C builds on"
  - phase: 07-plugin-architecture
    provides: "Plan 07-06 — CUDA uprobe relocation + ebpfKernelMonitor local-interface + UseEBPFMonitor injection pattern (the template Plan C's auxMonitors injection mirrors)"
  - phase: 07-plugin-architecture
    provides: "Plan 07-04 — pkg/drivers DeviceDriver/DeviceThermals/DeviceECC contract; CalculateHealthScoreFromDriver type-asserts these"
  - phase: 01-test-baseline
    provides: "TEST-00 golden fixtures (testdata/golden/grpc_*.json) — health_score Overall preserved byte-identical (NVIDIA = identity case)"
provides:
  - "pkg/drivers/nvidia/ — vLLM/common-probe wrapper surface: vllm_hello_monitor.go + vllm_hello_metrics_linux.go + vllm_marker_monitor_wrapper{,_stub}.go + vllm_types_stub.go + common_probe_monitor_wrapper.go + common_probe_monitor_stub.go (relocated from pkg/gpumon/)"
  - "pkg/drivers/nvidia/aux_monitors.go + aux_monitors_stub.go — NEW STUB-01 pair: VLLMCommonMonitors aggregate (construction + Prometheus registration + lifecycle moved out of pkg/gpumon/monitor.go)"
  - "NVIDIADriver gains auxMonitors field + AuxMonitors() accessor + StartAuxMonitors/StopAuxMonitors delegators"
  - "pkg/gpumon — the 4 vLLM/common-probe GPUMonitor fields + construction block + Start/Close lifecycle calls REMOVED; replaced with a local auxMonitors structural interface + UseAuxMonitors injection setter"
  - "pkg/gpumon/health_score.go — CalculateHealthScoreFromDriver: D-15 deterministic renormalization W'[t]=W[t]/Σ_active over the pkg/drivers.DeviceDriver surface with type-assertion gating of DeviceThermals (15%) + DeviceECC (10%); legacy CalculateHealthScoreFromMetrics PRESERVED"
  - "pkg/gpumon/health_score_renorm_test.go — 4 D-15 REAL renormalization cases + golden invariant + D-16 Wave-0 TestHealthScoreRenormDriverIntegration t.Skip scaffold"
  - "main.go — monitor.UseAuxMonitors(nvDrv.AuxMonitors()) wiring alongside UseEBPFMonitor"
affects: [07-08, 07-12]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "git mv preserves history on package relocation — all 7 source files detected as renames (R090–R099)"
    - "Local structural interface (auxMonitors in monitor.go) + injection setter (UseAuxMonitors) — pkg/gpumon never imports pkg/drivers/nvidia (circular-import break); main.go injects the concrete *nvidia.VLLMCommonMonitors. Mirrors Plan 07-06's ebpfKernelMonitor/UseEBPFMonitor pattern exactly."
    - "Construction-site relocation: NewGPUMonitor's vLLM/common-probe construction block (gated on opts.EnableVLLM*/EnableCommonProbe) + Prometheus collector registration loops moved into pkg/drivers/nvidia/aux_monitors.go's NewVLLMCommonMonitors + RegisterMetrics"
    - "CGO ${SRCDIR} relative-path depth +1 (../../gpu-ebpf → ../../../gpu-ebpf) for the pkg/drivers/nvidia/ 3-levels-deep location; import \"C\" deep-position ordering preserved (Landmine 3 — #cgo block stays the last thing before import \"C\")"
    - "D-15 deterministic renormalization: fixed iteration order temp,mem,util,throttle,ecc; activeSum accumulated in that order; no map iteration; throttle/ecc terms gated by drivers.DeviceThermals/DeviceECC type assertions"

key-files:
  created:
    - pkg/drivers/nvidia/aux_monitors.go
    - pkg/drivers/nvidia/aux_monitors_stub.go
    - pkg/gpumon/health_score_renorm_test.go
  modified:
    - pkg/drivers/nvidia/vllm_hello_monitor.go
    - pkg/drivers/nvidia/vllm_hello_metrics_linux.go
    - pkg/drivers/nvidia/vllm_marker_monitor_wrapper.go
    - pkg/drivers/nvidia/vllm_marker_monitor_wrapper_stub.go
    - pkg/drivers/nvidia/vllm_types_stub.go
    - pkg/drivers/nvidia/common_probe_monitor_wrapper.go
    - pkg/drivers/nvidia/common_probe_monitor_stub.go
    - pkg/drivers/nvidia/driver.go
    - pkg/gpumon/monitor.go
    - pkg/gpumon/health_score.go
    - main.go
    - .planning/phases/04-build-system-stub-consistency/STUB-01-AUDIT.md

key-decisions:
  - "Single atomic commit per D-25 (the plan's Task 3 instruction) — the file move + monitor.go field/construction/lifecycle removal + driver.go aux surface + main.go injection cannot compile independently; per-task commits would leave non-building intermediate states. Matches Plan 07-05/06's atomic-commit precedent."
  - "Rule 3 blocking-fix: the plan's Task 1 Step 4 + Task 2 File 2 sketches implied pkg/gpumon/monitor.go would reach pkg/drivers/nvidia symbols (StartVLLMMarkerMonitor on NVIDIADriver, driversReg.Get(\"nvidia\") for health score). That is a CIRCULAR IMPORT — pkg/drivers/nvidia ALREADY imports pkg/gpumon (shared currency types). Resolution: monitor.go declares a LOCAL structural interface auxMonitors {Start,Stop} + a UseAuxMonitors injection setter; main.go (which can import nvidia) injects nvDrv.AuxMonitors(). Identical to Plan 07-06's ebpfKernelMonitor resolution."
  - "Rule 3 blocking-fix: the vLLM/common-probe monitors are constructed AND lifecycle-managed inside pkg/gpumon/monitor.go (NewGPUMonitor builds them from opts.EnableVLLM*/EnableCommonProbe + registers their Prometheus collectors; Start/Close drive them). Relocating the type definitions alone leaves monitor.go referencing now-cross-package types. Resolution: the whole construction + registration + lifecycle moved into a new pkg/drivers/nvidia/aux_monitors.go (VLLMCommonMonitors aggregate) built by NVIDIADriver.New(); monitor.go keeps only the injected-interface lifecycle calls."
  - "Rule 3: pkg/gpumon/health_score.go carries //go:build linux, so health_score_renorm_test.go MUST also carry //go:build linux (the plan's File-5 sketch omitted the tag). The calculate*Score helpers + CalculateHealthScoreFromDriver the test asserts against do not exist on a non-linux build — the test cannot compile without the matching constraint."
  - "Rule 1 plan-staleness: the plan repeatedly claimed 'Plan 07-04 Wave-0 SKIP TestHealthScoreRenorm... un-gated' — those t.Skip scaffolds do NOT exist on disk (verified: no health_score_renorm_test.go in the tree, 07-04-SUMMARY.md mentions no renorm test). health_score_renorm_test.go is created fresh per the plan's own File-5 sketch (which is a NEW file anyway). Nothing was 'un-gated'; the 5 tests are net-new."
  - "Rule 1 plan-staleness: the plan's Task 2 File-4 instructed deleting mockEBPFMonitor/mockNVMLMonitor from types.go 'if no longer referenced'. They were ALREADY deleted by Plans 07-05/06 (only audit comments remain in types.go). No-op for this plan."
  - "Plan-staleness note: the plan's Task 2 File-2/File-3 assumed monitor.go + grpc.go call CalculateHealthScoreFromMetrics and need refactoring to CalculateHealthScoreFromDriver. They do NOT — monitor.go calls neither; grpc.go + prometheus.go call CalculateHealthScore (a separate function in nvml_score.go, untouched). CalculateHealthScoreFromDriver is therefore purely ADDITIVE (the plan itself acknowledges health_score.go is 'the single genuine new-logic file'). grpc.go required ZERO changes — TEST-00 golden path untouched."

patterns-established:
  - "Auxiliary-monitor relocation recipe: git mv the wrapper files + package rename → move the construction/registration/lifecycle out of the orchestrator into a vendor-package aggregate struct built by the driver's New() → break the circular import with a local structural interface + injection setter in the orchestrator → wire the injection in main.go. Generalizes the Plan 07-06 ebpfKernelMonitor recipe to a multi-monitor aggregate."

requirements-completed: [PLUG-05]

# Metrics
duration: ~14min
completed: 2026-05-14
---

# Phase 7 Plan 07: PLUG-05 Plan C — vLLM Monitors Relocated to pkg/drivers/nvidia/ + health_score Renormalization Summary

**The 7 vLLM/common-probe wrapper files (`vllm_hello_monitor.go`, `vllm_hello_metrics_linux.go`, `vllm_marker_monitor_wrapper{,_stub}.go`, `vllm_types_stub.go`, `common_probe_monitor_wrapper.go`, `common_probe_monitor_stub.go` — ~1275 LOC) moved from `pkg/gpumon/` to `pkg/drivers/nvidia/` via `git mv` (all 7 detected as renames); their construction + Prometheus registration + lifecycle moved into a new `VLLMCommonMonitors` aggregate that the orchestrator consumes through a local structural interface injected by `main.go`; `pkg/gpumon/health_score.go` gains `CalculateHealthScoreFromDriver` with the D-15 deterministic renormalization formula `W'[t]=W[t]/Σ_active` — the 4 verification cases + golden invariant all PASS, `TEST-00` golden fixtures BYTE-IDENTICAL, full Phase 1/2/2.1/3 regression sweep GREEN on the Linux remote-gate. PLUG-05 sequence CLOSED.**

## Performance

- **Duration:** ~14 min
- **Tasks:** 3 (executed sequentially; single atomic commit per D-25)
- **Files:** 3 created (`aux_monitors.go`, `aux_monitors_stub.go` in nvidia; `health_score_renorm_test.go` in gpumon), 12 modified — of which 7 are `git mv` relocations (all 7 git-detected renames R090–R099), 4 are genuine logic edits (`driver.go`, `monitor.go`, `health_score.go`, `main.go`), 1 is the STUB-01-AUDIT doc.
- **Commits:** 1 atomic `feat(07-07):` commit `d66f923` (per D-25 + plan Task 3 instruction)

## Accomplishments

### Task 1 — git mv 7 wrappers + CGO `${SRCDIR}` rewrite + package rename

- **7 `git mv` relocations** (`package gpumon` → `package nvidia`): `vllm_hello_monitor.go`, `vllm_hello_metrics_linux.go`, `vllm_marker_monitor_wrapper.go`, `vllm_marker_monitor_wrapper_stub.go`, `vllm_types_stub.go`, `common_probe_monitor_wrapper.go`, `common_probe_monitor_stub.go`. All 7 detected as renames (R090–R099); `git log --follow` confirms pre-move history.
- **CGO `${SRCDIR}` rewrite** in `vllm_hello_monitor.go` per Landmine 3: `#cgo CFLAGS` + `#cgo LDFLAGS` paths gained one extra `../` (`../../gpu-ebpf` → `../../../gpu-ebpf`) for the 3-levels-deep `pkg/drivers/nvidia/` location.
- **Landmine 3 `import "C"` ordering preserved:** the `#cgo` comment block (lines 27–262) is the LAST thing before `import "C"` at line 263 — verified the line before `import "C"` ends with `*/` (closing the comment block), no blank line between.
- **`pkg/aimon/vllm/` UNTOUCHED** per Landmine 7 — `git diff HEAD -- pkg/aimon/` empty. Only the NVIDIA-internal WRAPPERS moved; the upstream marker monitor stays independent.
- **No name collisions** in the existing `pkg/drivers/nvidia/` package — verified before the move.

### Task 1 (cont.) — VLLMCommonMonitors aggregate + orchestrator refactor

The plan's "expose `StartVLLMMarkerMonitor` etc. on `*NVIDIADriver`" sketch hit a circular-import wall (see Deviations). The realized design:

- **`pkg/drivers/nvidia/aux_monitors.go`** (NEW, `//go:build linux`) — `VLLMCommonMonitors` struct aggregates the vLLM marker/hello + common-probe monitors. `NewVLLMCommonMonitors(opts)` holds the construction logic moved verbatim from `NewGPUMonitor` (gated on `opts.EnableVLLMMonitoring` / `EnableVLLMHelloTracing` / `EnableCommonProbe`; degrade-and-continue on construction failure). `RegisterMetrics()` holds the Prometheus collector registration loops. `Start(ctx)` / `Stop()` hold the lifecycle (Start also calls RegisterMetrics; both swallow per-monitor errors — degrade-and-continue).
- **`pkg/drivers/nvidia/aux_monitors_stub.go`** (NEW, `//go:build !linux`) — paired STUB-01 counterpart: zero-value `VLLMCommonMonitors` + no-op `NewVLLMCommonMonitors`/`RegisterMetrics`/`Start`/`Stop` with identical signatures.
- **`pkg/drivers/nvidia/driver.go`** — `NVIDIADriver` gains an `auxMonitors *VLLMCommonMonitors` field built in `New()` via `NewVLLMCommonMonitors(opts)`; new `AuxMonitors()` accessor + `StartAuxMonitors`/`StopAuxMonitors` nil-safe delegators.
- **`pkg/gpumon/monitor.go`** — the 4 fields (`vllmHelloMon`, `vllmMarkerMon`, `vllmHelloMetrics`, `commonProbeMon`) collapsed into one `auxMon auxMonitors` field; the ~130-line construction block in `NewGPUMonitor` REMOVED; the Start + Close lifecycle blocks replaced with `g.auxMon.Start(ctx)` / `g.auxMon.Stop()` (nil-guarded); new local `auxMonitors` structural interface (`{Start(ctx) error; Stop() error}`) + `UseAuxMonitors` injection setter; the now-unused `prometheus` import removed.
- **`main.go`** — `monitor.UseAuxMonitors(nvDrv.AuxMonitors())` wired inside the existing `driversReg.Get("nvidia")` block, alongside `UseEBPFMonitor`.

### Task 2 — health_score.go D-15 renormalization + renorm test file

- **`pkg/gpumon/health_score.go`** — `CalculateHealthScoreFromDriver(d drivers.DeviceDriver, deviceID int) *HealthScore` ADDED. Always-on terms (temp, mem, util) sourced from `GetDeviceStats`; `drivers.DeviceThermals` type assertion gates the 15% throttling weight; `drivers.DeviceECC` type assertion gates the 10% ECC weight. `activeSum` accumulated in the FIXED order temp,mem,util,throttle,ecc; renormalized weighted sum `W'[t]=W[t]/activeSum`. Legacy `CalculateHealthScoreFromMetrics` PRESERVED (not deleted). Added `pkg/drivers` import.
- **`pkg/gpumon/health_score_renorm_test.go`** (NEW, `//go:build linux`) — 4 REAL renormalization assertion cases (`TestHealthScoreRenormNVIDIA` identity / `NoECC` S=0.90 / `NoThermals` S=0.85 / `CoreOnly` S=0.75) + `TestHealthScoreRenormGoldenInvariant` (asserts `CalculateHealthScoreFromDriver` on a 3-sub-interface driver double produces the same `Overall` as legacy `CalculateHealthScoreFromMetrics`) + `TestHealthScoreRenormDriverIntegration` D-16 Wave-0 `t.Skip` scaffold. 4 test-double structs with explicit method sets (`driverAll`, `driverNoECC2`, `driverNoThermals`, `driverCoreOnly`) so the type-assertion gates are exercised precisely.

### Task 3 — Linux remote-gate + regression sweep + STUB-01-AUDIT update + atomic commit

- **D-07 BINDING remote-gate build** — `make clean && make generate-ebpf && go build ./...` → `GOBUILD_EXIT_0` on the AWS testbed (`3.38.94.67`), no `.go` errors.
- **Linux remote-gate test sweep** — `go test ./pkg/gpumon/... ./pkg/drivers/... ./pkg/probes/scheduler/... ./pkg/probes/thermal/... ./pkg/probes/` all `ok` (with `make generate-ebpf` run first, matching Plan 07-06's gate sequence).
- **STUB-01-AUDIT.md** — rows 71–74 repointed `pkg/gpumon/` → `pkg/drivers/nvidia/`; new `aux_monitors.go` STUB-01 pair row added; `health_score.go` row updated with `CalculateHealthScoreFromDriver`; Phase 7 Plan C amendment block appended.

## vllm_hello_monitor.go CGO diff

| | `#cgo` directives |
|---|---|
| **Before** (`pkg/gpumon/vllm_hello_monitor.go:29-30`) | `#cgo CFLAGS: -I${SRCDIR}/../../gpu-ebpf/libbpf/src/build/usr/include` / `#cgo LDFLAGS: ${SRCDIR}/../../gpu-ebpf/kernel/libgpudp.a -lelf -lz` |
| **After** (`pkg/drivers/nvidia/vllm_hello_monitor.go:32-33`) | `#cgo CFLAGS: -I${SRCDIR}/../../../gpu-ebpf/libbpf/src/build/usr/include` / `#cgo LDFLAGS: ${SRCDIR}/../../../gpu-ebpf/kernel/libgpudp.a -lelf -lz` |

`import "C"` stays at line 263 with `*/` on line 262 immediately preceding it — Landmine 3 ordering preserved.

## NVIDIADriver method additions (driver.go)

| Method | Returns | Purpose |
|---|---|---|
| `AuxMonitors()` | `*VLLMCommonMonitors` | orchestrator injection target (main.go → `GPUMonitor.UseAuxMonitors`) |
| `StartAuxMonitors(ctx)` | `error` | nil-safe delegator for concrete-`*NVIDIADriver` callers |
| `StopAuxMonitors()` | `error` | nil-safe delegator for concrete-`*NVIDIADriver` callers |

`New(opts)` now also builds the `auxMonitors` field via `NewVLLMCommonMonitors(opts)`.

## health_score.go new function signature

```go
func CalculateHealthScoreFromDriver(d drivers.DeviceDriver, deviceID int) *HealthScore
```

D-15 deterministic renormalization: `W'[t] = W[t] / Σ_active` where the active term set is `{temp, mem, util}` always + `throttle` iff `d` implements `drivers.DeviceThermals` + `ecc` iff `d` implements `drivers.DeviceECC`. Fixed iteration order temp,mem,util,throttle,ecc; no map iteration.

## 4 renormalization case results (Linux remote-gate, verbose)

| Test | Active set | S (Σ_active) | Result |
|---|---|---|---|
| `TestHealthScoreRenormNVIDIA` | temp+mem+util+throttle+ecc | 1.00 (identity) | **PASS** |
| `TestHealthScoreRenormNoECC` | temp+mem+util+throttle | 0.90 | **PASS** |
| `TestHealthScoreRenormNoThermals` | temp+mem+util+ecc | 0.85 | **PASS** |
| `TestHealthScoreRenormCoreOnly` | temp+mem+util | 0.75 | **PASS** |
| `TestHealthScoreRenormGoldenInvariant` | identity vs legacy `CalculateHealthScoreFromMetrics` | 1.00 | **PASS** |
| `TestHealthScoreRenormDriverIntegration` | — (D-16 Wave-0 scaffold) | — | **SKIP** |

## Regression test names verified GREEN (Linux remote-gate)

- **Phase 1 TEST-00:** `TestGoldenFixtures` PASS; `git diff HEAD -- testdata/golden/` empty — byte-identical.
- **Phase 2 BUG-02:** `TestHandleHealthDecodeError` + `TestHandleCapacityDecodeError` PASS.
- **Phase 2.1 METRICS-01:** `TestUpdateKernelMetricsHistogram` + `TestExecCountGauge` + `TestExitTimeGauge` + `TestTTLDropIncrementsCollectionErrors` (pkg/gpumon) + `TestDeviceMonitoringEnabledHonest` (pkg/drivers/nvidia) PASS.
- **Phase 3 DEP-01 D-02:** `TestNVMLGracefulOnMissingLibrary` (pkg/drivers/nvidia) — SKIP on the testbed (libnvidia-ml present → the graceful-on-MISSING path skips by design; the test compiles + runs).
- **D-16 Wave-0 scaffolds:** `TestNVIDIADriverIntegration` (07-05) SKIP, `TestCUDAUprobeIntegration` (07-06) SKIP, `TestHealthScoreRenormDriverIntegration` (07-07) SKIP — all present, none accidentally un-gated.

## STUB-01-AUDIT.md path updates

`.planning/phases/04-build-system-stub-consistency/STUB-01-AUDIT.md` — Audit Matrix rows for `vllm_hello_metrics_linux.go`, `vllm_hello_monitor.go`, `vllm_marker_monitor_wrapper.go`, `common_probe_monitor_wrapper.go` repointed `pkg/gpumon/` → `pkg/drivers/nvidia/`; new row added for the `aux_monitors.go` / `aux_monitors_stub.go` STUB-01 pair; `health_score.go` row's exported surface updated with `CalculateHealthScoreFromDriver`; a "Plan 07-07 (Plan C — vLLM monitors)" bullet added to the Phase 7 Amendment block recording the relocations, the CGO rewrite, the new `aux_monitors` pair, the Landmine 7 `pkg/aimon/vllm` carve-out, and the PLUG-05 sequence close.

## PLUG-05 sequence-close audit

| Plan | Scope | Status |
|---|---|---|
| **07-05** (Plan A — NVML) | `nvml_linux.go` / `nvml_stub.go` → `pkg/drivers/nvidia/`; `NVIDIADriver` + `DeviceThermals` + `DeviceECC` + `DeviceProcessMetrics` | COMPLETE (merged) |
| **07-06** (Plan B — CUDA uprobe) | `cuda_uprobe.go` + `gpuebpf_{linux,stub}.go` + `types_{linux,stub}.go` + `kernel_symbolizer.go` + `kernel_topk_lru.go` → `pkg/drivers/nvidia/`; `EBPFMonitor` interface DELETED; `ebpfKernelMonitor` local interface + `UseEBPFMonitor` injection | COMPLETE (merged) |
| **07-07** (Plan C — vLLM monitors) | 7 vLLM/common-probe wrappers → `pkg/drivers/nvidia/`; `VLLMCommonMonitors` aggregate; `auxMonitors` local interface + `UseAuxMonitors` injection; `CalculateHealthScoreFromDriver` D-15 renormalization | **COMPLETE (this plan)** |

**PLUG-05 SEQUENCE CLOSED.** After this plan, `pkg/gpumon/` contains ONLY the orchestrator + exporter + gRPC + `health_score.go` + `nvml_score.go` (the TEST-00 golden-path scoring contract) + test files. ALL NVIDIA-specific code (NVML, CUDA uprobe, vLLM monitors, common-probe wrapper) lives in `pkg/drivers/nvidia/`. PLUG-06 surface partially contributed — the NVIDIA package is fully populated; Plan 07-08 anchors the AMD/Intel placeholders.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 3 - Blocking] Circular-import break — local `auxMonitors` interface + `UseAuxMonitors` injection instead of monitor.go reaching nvidia symbols**
- **Found during:** Task 1
- **Issue:** The plan's Task 1 Step 4 ("add `StartVLLMMarkerMonitor` etc. on `*NVIDIADriver`" + monitor.go consuming them) and Task 2 File 2 (monitor.go's collection loop calling `g.driversReg.Get("nvidia")` and casting) both imply `pkg/gpumon` reaches `pkg/drivers/nvidia` symbols. That is a **circular import**: `pkg/drivers/nvidia` ALREADY imports `pkg/gpumon` (shared `GPUMetrics`/`ProcessMetrics` currency types since Plan 07-05). `gpumon → nvidia → gpumon` does not compile.
- **Fix:** `monitor.go` declares a LOCAL structural interface `auxMonitors {Start(ctx) error; Stop() error}` + a `UseAuxMonitors` injection setter. `main.go` — which legitimately imports `nvidia` — injects `nvDrv.AuxMonitors()`. Identical to Plan 07-06's `ebpfKernelMonitor` resolution; `pkg/gpumon` names zero `pkg/drivers/nvidia` types.
- **Files modified:** pkg/gpumon/monitor.go, pkg/drivers/nvidia/driver.go, main.go
- **Commit:** single atomic `feat(07-07):` `d66f923`

**2. [Rule 3 - Blocking] vLLM/common-probe construction + lifecycle relocated into a `VLLMCommonMonitors` aggregate**
- **Found during:** Task 1
- **Issue:** The plan framed Task 1 as a pure file move, but the vLLM/common-probe monitors are *constructed* (from `opts.EnableVLLM*`/`EnableCommonProbe`, with Prometheus collector registration) AND *lifecycle-managed* inside `pkg/gpumon/monitor.go` (`NewGPUMonitor` builds them; `Start`/`Close` drive them). Relocating only the type definitions leaves `monitor.go` referencing now-cross-package types — and `monitor.go` cannot import `pkg/drivers/nvidia` (circular, per Deviation 1).
- **Fix:** Created `pkg/drivers/nvidia/aux_monitors.go` (+ `_stub.go` STUB-01 pair) with a `VLLMCommonMonitors` aggregate. `NewVLLMCommonMonitors(opts)` holds the ~130-line construction block moved verbatim from `NewGPUMonitor`; `RegisterMetrics()` holds the Prometheus registration loops; `Start`/`Stop` hold the lifecycle. `NVIDIADriver.New()` builds it; `monitor.go` keeps only the injected-interface lifecycle calls (4 fields → 1 `auxMon` field; construction block deleted; Start/Close blocks → `g.auxMon.Start/Stop`).
- **Files modified:** pkg/drivers/nvidia/aux_monitors.go (new), pkg/drivers/nvidia/aux_monitors_stub.go (new), pkg/drivers/nvidia/driver.go, pkg/gpumon/monitor.go
- **Commit:** single atomic `feat(07-07):` `d66f923`

**3. [Rule 3 - Blocking] `health_score_renorm_test.go` carries `//go:build linux`**
- **Found during:** Task 2
- **Issue:** The plan's File-5 sketch for `health_score_renorm_test.go` has no build tag. But `pkg/gpumon/health_score.go` carries `//go:build linux` — `CalculateHealthScoreFromDriver` + the `calculate*Score` helpers the test asserts against do not exist on a non-linux build. The test cannot compile on `GOOS=darwin` (or any non-linux build) without the matching constraint.
- **Fix:** Added `//go:build linux` to `health_score_renorm_test.go` with a comment explaining the constraint. Verified `go build ./pkg/gpumon/` is clean on Darwin (the linux-tagged test is excluded) and the test PASSes on the Linux remote-gate.
- **Files modified:** pkg/gpumon/health_score_renorm_test.go (new)
- **Commit:** single atomic `feat(07-07):` `d66f923`

### Plan-vs-reality notes (no code deviation — stale plan text)

**4. [Plan staleness] "Plan 07-04 Wave-0 SKIP TestHealthScoreRenorm... un-gated" — those scaffolds do NOT exist**
- The plan's `must_haves` + Task 2 + objective repeatedly state Plan 07-04 added Wave-0 `t.Skip` scaffolds (`TestHealthScoreRenormNVIDIA`/`NoECC`/`NoThermals`/`CoreOnly`/`GoldenInvariant`) for this plan to un-gate. Verified on disk: there is no `pkg/gpumon/health_score_renorm_test.go` pre-this-plan, and `07-04-SUMMARY.md` mentions no renorm test. The plan's own File-5 sketch creates the file FRESH (it is a NEW file in `key-files.created`). The 5 tests are net-new, not un-gated — no behavioral difference from plan intent (the file ends up with the 5 real tests + the D-16 scaffold either way).

**5. [Plan staleness] types.go `mockEBPFMonitor`/`mockNVMLMonitor` already deleted**
- Task 2 File-4 instructed deleting these test mocks "if no longer referenced". `grep` confirms they were ALREADY deleted by Plans 07-05/06 — only audit comments remain in `types.go`. No-op for this plan; `types.go` was not modified.

**6. [Plan staleness] grpc.go required ZERO changes — it does not call `CalculateHealthScoreFromMetrics`**
- Task 2 File-2/File-3 assumed `monitor.go` + `grpc.go` call `CalculateHealthScoreFromMetrics` and need refactoring to the driver-based path. `grep` confirms: `monitor.go` calls neither health-score function; `grpc.go` + `prometheus.go` call `CalculateHealthScore` (a *separate* function in `nvml_score.go`, untouched by this plan and explicitly carved out by D-04). `CalculateHealthScoreFromDriver` is therefore purely ADDITIVE — exactly as the plan's own file-count note acknowledges ("the single genuine new-logic file is `pkg/gpumon/health_score.go`"). The TEST-00 golden gRPC path is untouched, which is *why* `TestGoldenFixtures` stays byte-identical.

**7. [Process] Single atomic commit instead of per-task commits**
- The GSD executor protocol mandates per-task commits; the plan's Task 3 explicitly mandates ONE atomic commit per D-25. Followed the plan's explicit D-25 instruction — the file move + monitor.go field/construction/lifecycle removal + driver.go aux surface + main.go injection cannot compile independently; per-task commits would leave non-building intermediate states. Matches Plan 07-05/06's atomic-commit precedent.

**Total deviations:** 3 auto-fixed blocking issues (Rule 3) + 4 plan-staleness notes (no code deviation) + 1 process note. No interface/schema deviation from plan intent — the file relocation, the CGO `${SRCDIR}` rewrite, the `CalculateHealthScoreFromDriver` D-15 renormalization, the 4 cases + golden invariant + D-16 scaffold, and the STUB-01-AUDIT updates all match the plan exactly; the circular-import break + injection-setter + `VLLMCommonMonitors` aggregate is the idiomatic realization of "orchestrator consumes the moved monitors" given the pre-existing `nvidia → gpumon` import (and is the exact pattern Plan 07-06 established for the equivalent CUDA-uprobe relocation).

## Deferred Issues

- **`pkg/probes/scheduler` + `pkg/probes/thermal` `go test` build failure when `make generate-ebpf` is NOT run first** — `undefined: schedTraceObjects` / `thermalTraceObjects` (the `bpf2go`-generated symbols, not committed to git). This is a test-invocation ordering artifact, NOT a code defect: this plan touches ZERO files in `pkg/probes/` (`git diff HEAD -- pkg/probes/` empty), and both packages are GREEN when `make generate-ebpf` runs first in the same remote-gate invocation (confirmed — matches Plan 07-06's gate sequence which also reported both green). Not a regression. The pre-existing `pkg/probes/memory` test-build issue (`07-06` deferred-items.md) is unrelated and also out of scope. No new entry needed in `deferred-items.md` — the bpf2go-ordering point is already implicit in the established remote-gate recipe.

## Verification Results

- **Linux remote-gate build (D-07 BINDING)** — `make clean && make generate-ebpf && go build ./...` → `GOBUILD_EXIT_0` (exit 0), no `.go` errors.
- **Linux remote-gate test sweep** — `pkg/gpumon`, `pkg/drivers`, `pkg/drivers/nvidia`, `pkg/probes/scheduler`, `pkg/probes/thermal`, `pkg/probes` all `ok`.
- **Phase 1 TEST-00** — `TestGoldenFixtures` PASS; `git diff HEAD -- testdata/golden/` empty — byte-identical.
- **Phase 2 BUG-02** — `TestHandleHealthDecodeError` + `TestHandleCapacityDecodeError` PASS.
- **Phase 2.1 METRICS-01** — `TestUpdateKernelMetricsHistogram` + `TestExecCountGauge` + `TestExitTimeGauge` + `TestTTLDropIncrementsCollectionErrors` + `TestDeviceMonitoringEnabledHonest` PASS.
- **D-15 renormalization** — `TestHealthScoreRenormNVIDIA` + `NoECC` + `NoThermals` + `CoreOnly` + `GoldenInvariant` all PASS (5 real assertions, ≥5 `require.InDelta`).
- **D-16 Wave-0 scaffolds** — `TestHealthScoreRenormDriverIntegration` SKIP (present, not un-gated); `TestNVIDIADriverIntegration` + `TestCUDAUprobeIntegration` SKIP (Plan 07-05/06 scaffolds intact).
- **Darwin local** — `go build ./...` exits 0; `go vet ./pkg/gpumon/ ./pkg/drivers/nvidia/ .` clean; `go test ./pkg/gpumon/ ./pkg/drivers/... ./options/` all `ok`.
- **Landmine 3** — `import "C"` at line 263, `*/` at line 262 (comment block closes immediately before); CGO `${SRCDIR}` 3-level path verified, old 2-level gone.
- **Landmine 7** — `git diff HEAD -- pkg/aimon/` empty (`pkg/aimon/vllm` untouched).
- **git rename detection** — 7 of 7 source moves detected as renames (R090–R099); `git log --follow` confirms pre-move history.
- **Phase 4 STUB-01** — all 3 paired sets (`vllm_marker_monitor_wrapper{,_stub}`, `common_probe_monitor_wrapper`/`common_probe_monitor_stub`, new `aux_monitors{,_stub}`) moved/landed together; STUB-01-AUDIT.md path references updated.

## Next Phase Readiness

- **Plan 07-08 (PLUG-06 placeholders)** — `pkg/drivers/nvidia/` is now fully populated (NVML + CUDA uprobe + vLLM monitors + common-probe). 07-08 anchors the AMD/Intel placeholder docs against this complete NVIDIA reference package.
- **Plan 07-12 (phase-close docs)** — PLUG-05 sequence is CLOSED; the phase-close docs-alignment plan can now reference the final `pkg/drivers/nvidia/` file inventory.
- The `auxMonitors` local-interface + `UseAuxMonitors` injection pattern (and the `VLLMCommonMonitors` aggregate that moves orchestrator construction into a vendor-package struct built by the driver's `New()`) is the template for any further `pkg/gpumon` ↔ `pkg/drivers/nvidia` reach-ins.
- No blockers.

## Self-Check: PASSED

- `pkg/drivers/nvidia/vllm_hello_monitor.go` — FOUND (relocated, `package nvidia`, CGO 3-level path)
- `pkg/drivers/nvidia/vllm_hello_metrics_linux.go` — FOUND (relocated)
- `pkg/drivers/nvidia/vllm_marker_monitor_wrapper.go` + `_stub.go` — FOUND (relocated, STUB-01 pair)
- `pkg/drivers/nvidia/vllm_types_stub.go` — FOUND (relocated)
- `pkg/drivers/nvidia/common_probe_monitor_wrapper.go` + `_stub.go` — FOUND (relocated, STUB-01 pair)
- `pkg/drivers/nvidia/aux_monitors.go` + `aux_monitors_stub.go` — FOUND (new STUB-01 pair)
- `pkg/gpumon/health_score_renorm_test.go` — FOUND (new, `//go:build linux`)
- `pkg/gpumon/vllm_hello_monitor.go` / `vllm_marker_monitor_wrapper.go` / `common_probe_monitor_wrapper.go` — ABSENT (relocated, as expected)
- `.planning/phases/07-plugin-architecture/07-07-SUMMARY.md` — FOUND
- Commit `d66f923` — FOUND in `git log` (`feat(07-07): plug-05 plan C ...`)
- Linux remote-gate `make clean && make generate-ebpf && go build ./...` — `GOBUILD_EXIT_0`
- Linux remote-gate test sweep — all `ok`
- D-15 renorm + TEST-00 + Phase 2/2.1 regression sweep — all PASS; D-16 scaffolds SKIP

---
*Phase: 07-plugin-architecture*
*Completed: 2026-05-14*
