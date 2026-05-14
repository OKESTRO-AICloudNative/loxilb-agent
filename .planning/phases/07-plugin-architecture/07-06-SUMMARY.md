---
phase: 07-plugin-architecture
plan: 06
subsystem: drivers
tags: [plugin-architecture, nvidia, cuda-uprobe, ebpf, bpf2go, cgo, file-move, go, git-mv]

# Dependency graph
requires:
  - phase: 07-plugin-architecture
    provides: "Plan 07-05 — pkg/drivers/nvidia/ package + NVIDIADriver + NVML files + nvml_test.go Wave-0 scaffold; the nvidia package state Plan B builds on"
  - phase: 07-plugin-architecture
    provides: "Plan 07-09/10/11 — Makefile generate-ebpf per-package recipe-line pattern (probe-side calls; Plan B lands the NVIDIA-side path swap)"
  - phase: 02.1-kernel-metrics-recovery
    provides: "METRICS-01a/b/c/d kernel-uprobe metrics wired end-to-end — preserved verbatim through the move"
provides:
  - "pkg/drivers/nvidia/ — CUDA uprobe surface: cuda_uprobe.go + cuda_types.go + gpuebpf_{linux,stub}.go + types_{linux,stub}.go + kernel_symbolizer.go + kernel_topk_lru.go (relocated from pkg/gpumon/)"
  - "pkg/gpumon — EBPFMonitor interface DELETED (D-13); orchestrator consumes the kernel-uprobe monitor via a local structural interface (ebpfKernelMonitor) injected by main.go"
  - "EBPFMonitorConfig + DefaultEBPFConfig MOVED to pkg/drivers/nvidia/cuda_types.go (RESEARCH §Landmine 4)"
  - "NVIDIADriver gains ebpfMonitor field + EBPFMonitor() accessor + GetKernelMetrics + IsDeviceMonitoringEnabled methods"
  - "GPUMonitor.UseEBPFMonitor injection setter; main.go wires nvidia driver's EBPFMonitor() into the orchestrator"
  - "gpumon.RecordCollectionError — exported package-level func for the relocated TTL-drop RecordError path"
  - "Makefile generate-ebpf — NVIDIA bpf2go call site repointed pkg/gpumon → pkg/drivers/nvidia"
  - "pkg/drivers/nvidia/cuda_uprobe_test.go — D-16 Wave-0 t.Skip scaffold (TestCUDAUprobeIntegration)"
affects: [07-07]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "git mv preserves history on package relocation; 7 of 10 files detected as renames, 3 (gpuebpf_stub/types_linux/types_stub) substantively rewritten as audit/real stubs"
    - "Local structural interface (ebpfKernelMonitor in monitor.go) replaces the deleted EBPFMonitor named interface — mirrors Plan 07-05's nvmlPollingTuner pattern; pkg/gpumon never imports pkg/drivers/nvidia (circular-import break)"
    - "Construction-site relocation: NewEBPFMonitor moved to pkg/drivers/nvidia; main.go builds it (via nvidia.New → NVIDIADriver.EBPFMonitor()) and injects it through GPUMonitor.UseEBPFMonitor"
    - "Exported gpumon.RecordCollectionError replaces the unexported getPackageExporter()/packagePrometheusExporter reach-in — the relocated drainPendingLaunches calls the exported func instead"
    - "bpf2go //go:generate relative path depth +1 (../../gpu-ebpf → ../../../gpu-ebpf) for the pkg/drivers/nvidia/ 3-levels-deep location"

key-files:
  created:
    - pkg/drivers/nvidia/cuda_uprobe_test.go
    - pkg/drivers/nvidia/kernel_metrics_test.go
  modified:
    - pkg/drivers/nvidia/cuda_uprobe.go
    - pkg/drivers/nvidia/cuda_types.go
    - pkg/drivers/nvidia/gpuebpf_linux.go
    - pkg/drivers/nvidia/gpuebpf_stub.go
    - pkg/drivers/nvidia/types_linux.go
    - pkg/drivers/nvidia/types_stub.go
    - pkg/drivers/nvidia/kernel_symbolizer.go
    - pkg/drivers/nvidia/kernel_topk_lru.go
    - pkg/drivers/nvidia/topk_lru_test.go
    - pkg/drivers/nvidia/kernel_symbolizer_test.go
    - pkg/drivers/nvidia/driver.go
    - pkg/gpumon/types.go
    - pkg/gpumon/monitor.go
    - pkg/gpumon/prometheus.go
    - pkg/gpumon/kernel_metrics_test.go
    - main.go
    - Makefile
    - scripts/remote-gate.sh
    - .planning/phases/04-build-system-stub-consistency/STUB-01-AUDIT.md
    - .planning/phases/07-plugin-architecture/deferred-items.md

key-decisions:
  - "Single atomic commit per D-25 (the plan's Task 4 instruction) — the move + interface deletion + orchestrator refactor + main.go injection cannot compile independently; per-task commits would leave non-building intermediate states. Matches Plan 07-05's atomic-commit precedent."
  - "Rule 3 blocking-fix: the plan's Task 3 sketch said monitor.go should import pkg/drivers/nvidia and type-assert *nvidia.NVIDIADriver. That is a CIRCULAR IMPORT — pkg/drivers/nvidia ALREADY imports pkg/gpumon for the shared GPUMetrics/ProcessMetrics/GPUKernelMetric/CUDAProcessStats currency types (Plan 07-05). Resolution: monitor.go declares a LOCAL structural interface ebpfKernelMonitor + a UseEBPFMonitor injection setter; main.go (which can import nvidia) constructs and injects. Mirrors Plan 07-05's nvmlPollingTuner local-interface pattern exactly."
  - "Rule 3 blocking-fix: gpuebpf_linux.go's drainPendingLaunches reached the orchestrator's exporter via the unexported getPackageExporter()/packagePrometheusExporter. After the move that is cross-package + unexported. Resolution: added exported gpumon.RecordCollectionError(collector) — nil-tolerant (no-op while the exporter singleton is unset, preserving the pre-move getPackageExporter nil-tolerance verbatim); deleted the getPackageExporter helper."
  - "Rule 3 blocking-fix: the NewEBPFMonitor type-switch dispatcher in types_linux.go/types_stub.go was a duplicate of gpuebpf_linux.go's NewEBPFMonitor (which performs the identical *options.Options / *EBPFMonitorConfig / default switch and returns the concrete *ebpfMonitorImpl). Deleted both dispatcher copies; types_{linux,stub}.go reduced to near-empty audit stubs retained as the STUB-01 paired set."
  - "Rule 3 split: kernel_metrics_test.go's TestDeviceMonitoringEnabledHonest constructs &CUDAUprobeMonitor{} (which moved to nvidia). pkg/gpumon cannot import pkg/drivers/nvidia. Moved that one test function to a new pkg/drivers/nvidia/kernel_metrics_test.go; the other 4 METRICS-01 tests (exporter-level — use only GPUKernelMetric which stays in gpumon) stay in pkg/gpumon/kernel_metrics_test.go per RESEARCH §Landmine 12."
  - "Rule 2: NVIDIADriver gains an ebpfMonitor field built in New() so the driver carries the full NVIDIA surface; main.go reaches the eBPF monitor via the driver's EBPFMonitor() accessor (rather than a second separate construction) — single construction site, the driver owns the NVIDIA kernel-uprobe lifecycle."
  - "Rule 1 bug: scripts/remote-gate.sh rsync --exclude was pkg/gpumon/*_bpfel* — stale after the move; the remote-gate would --delete the regenerated pkg/drivers/nvidia/cudatrace_x86_bpfel.go (Landmine 2). Repointed the exclude to pkg/drivers/nvidia/*_bpfel*."
  - "Rule 1 bug: monitor.go collectAndProcess line `promExporter.SetDeviceMonitoringEnabled(g.ebpfMon.IsDeviceMonitoringEnabled())` was not nil-guarded — g.ebpfMon can now be nil (injection is external/optional). Guarded: nil monitor → device monitoring reported as honest false."

patterns-established:
  - "CGO/bpf2go-heavy file relocation recipe: make clean (Landmine 2) → git mv → package rename + bpf2go path depth+1 + cross-package type qualification → break circular-import reach-ins with exported funcs / local structural interfaces / injection setters → regenerate bpf2go at new path → remote-gate Linux build+test"
  - "When a moved file reaches into the origin package's unexported singleton, export a thin nil-tolerant package-level forwarder rather than exporting the singleton or the impl type"

requirements-completed: [PLUG-05]

# Metrics
duration: ~25min
completed: 2026-05-14
---

# Phase 7 Plan 06: PLUG-05 Plan B — CUDA Uprobe + eBPF Go Bindings Relocated to pkg/drivers/nvidia/ Summary

**The CUDA uprobe + eBPF Go binding surface (~2300 LOC: `cuda_uprobe.go`, `cuda_types.go`, `gpuebpf_{linux,stub}.go`, `types_{linux,stub}.go`, `kernel_symbolizer.go`, `kernel_topk_lru.go`) moved from `pkg/gpumon/` to `pkg/drivers/nvidia/` via `git mv`; the `bpf2go` `//go:generate` directive + Makefile call site were rewritten one path-level deeper; the `EBPFMonitor` interface is DELETED (D-13) and the orchestrator consumes the relocated monitor through a local structural interface injected by `main.go` — Phase 2.1 METRICS-01 + TEST-00 golden + Phase 3 NVML graceful-boot all GREEN on the Linux remote-gate.**

## Performance

- **Duration:** ~25 min
- **Tasks:** 4 (executed sequentially; single atomic commit per D-25)
- **Files:** 2 created (`cuda_uprobe_test.go`, `kernel_metrics_test.go` in nvidia), 18 modified (10 of which are `git mv` relocations — 7 git-detected renames + 3 substantively-rewritten stubs)
- **Commits:** 1 atomic `feat(07-06):` commit (per D-25 + plan Task 4 instruction)

## Accomplishments

### Task 1 — D-16 Wave-0 t.Skip scaffold

- **`pkg/drivers/nvidia/cuda_uprobe_test.go`** (NEW, `//go:build linux`) — `TestCUDAUprobeIntegration` `t.Skip` scaffold reserving the CUDA uprobe behavioral-attach slot for Phase 9 TEST-06. Skip reason carries the un-gating ref. stdlib `testing` only. Mirrors the Plan 07-05 `nvml_test.go` + Plan 07-01 `driver_test.go` convention.

### Task 2 — git mv 10 files + bpf2go path rewrite + package rename

- **`make clean`** ran BEFORE the move (Landmine 2) — confirmed no stale `pkg/gpumon/cudatrace*` existed.
- **10 `git mv` relocations** (`package gpumon` → `package nvidia`): `cuda_uprobe.go`, `cuda_types.go`, `gpuebpf_linux.go`, `gpuebpf_stub.go`, `types_linux.go`, `types_stub.go`, `kernel_symbolizer.go`, `kernel_topk_lru.go` + 2 test files (`topk_lru_test.go`, `kernel_symbolizer_test.go`).
- **bpf2go `//go:generate` directive rewritten** in `cuda_uprobe.go`: `../../gpu-ebpf/...` → `../../../gpu-ebpf/...` (3 levels deep from `pkg/drivers/nvidia/` vs 2 from `pkg/gpumon/`). Verified the old 2-level path is gone.
- **Cross-package type qualification:** `cuda_uprobe.go` + `gpuebpf_linux.go` + `gpuebpf_stub.go` qualify the orchestrator-shared `ProcessMetrics` / `GPUKernelMetric` / `CUDAProcessStats` types as `gpumon.*` via the `gpumon` import alias (these stay in `pkg/gpumon/types.go`).
- **`EBPFMonitorConfig` + `DefaultEBPFConfig` MOVED** to `pkg/drivers/nvidia/cuda_types.go` (RESEARCH §Landmine 4) — the orchestrator no longer references them.
- **Landmine 3 (`import "C"` ordering):** N/A — `gpuebpf_linux.go` is pure-Go using `github.com/cilium/ebpf`; it has **no** `#cgo` directives or `import "C"` (verified — RESEARCH's CGO concern applies to `vllm_hello_monitor.go`, which is Plan 07-07's scope).
- **bpf2go regenerated** at the new path on the Linux remote-gate — `pkg/drivers/nvidia/cudatrace_x86_bpfel.go` (14959 bytes) exists; `pkg/gpumon/cudatrace_x86_bpfel.go` confirmed gone.

### Task 3 — Makefile path + EBPFMonitor deletion + orchestrator refactor + driver methods

- **Makefile `generate-ebpf`** — NVIDIA-side call site `cd pkg/gpumon && ...` → `cd pkg/drivers/nvidia && ...`; header/clean comment paths repointed to `pkg/drivers/nvidia/cudatrace_x86_bpfel.go`. Probe-side `cd pkg/probes/{scheduler,memory,thermal}` calls untouched (those landed in Plans 07-09/10/11).
- **`pkg/gpumon/types.go`** — `EBPFMonitor` interface DELETED with audit comment (D-13); `mockEBPFMonitor` test double deleted; `EBPFMonitorConfig` + `DefaultEBPFConfig` deleted (moved to nvidia); unused `options` import removed. `GPUMetrics` / `ProcessMetrics` / `GPUKernelMetric` / `CUDAProcessStats` / `HealthScore` retained (orchestrator currency types).
- **`pkg/gpumon/monitor.go`** — added local `ebpfKernelMonitor` structural interface (the 6 methods the orchestrator consumes: `Start`, `Stop`, `GetProcessStats`, `IsDeviceMonitoringEnabled`, `GetKernelMetrics`, `GetCUDAUprobeStats`); `g.ebpfMon` field retyped from `EBPFMonitor` to `ebpfKernelMonitor`; `NewGPUMonitor` no longer constructs the eBPF monitor; new `UseEBPFMonitor` injection setter; `g.ebpfMon.Start` + `SetDeviceMonitoringEnabled` call sites nil-guarded.
- **`pkg/gpumon/prometheus.go`** — added exported `RecordCollectionError(collector string)` package-level forwarder (nil-tolerant) for the relocated `drainPendingLaunches` TTL-drop path.
- **`pkg/drivers/nvidia/driver.go`** — `NVIDIADriver` gains an `ebpfMonitor *ebpfMonitorImpl` field built in `New()`; new `EBPFMonitor()` accessor + `GetKernelMetrics` + `IsDeviceMonitoringEnabled` delegating methods.
- **`main.go`** — injects the NVIDIA eBPF monitor into the orchestrator: `driversReg.Get("nvidia").(*nvidia.NVIDIADriver).EBPFMonitor()` → `monitor.UseEBPFMonitor(...)`.
- **`pkg/gpumon/gpuebpf_linux.go`** — `NewEBPFMonitorReal` renamed to `NewEBPFMonitor`, returns concrete `*ebpfMonitorImpl`; `getPackageExporter` helper deleted; `drainPendingLaunches` TTL-drop calls `gpumon.RecordCollectionError("cuda_exec_time")`.
- **`pkg/drivers/nvidia/gpuebpf_stub.go`** — rewritten as the real non-linux STUB-01 pair: stub `ebpfMonitorImpl` with the identical exported method set (`Start`/`Stop`/`GetProcessStats`/`IsDeviceMonitoringEnabled`/`GetKernelMetrics`/`GetCUDAUprobeStats`) + `NewEBPFMonitor` returning it; `DeviceStats` + `GetNumCPUs` carried over.
- **`pkg/drivers/nvidia/types_{linux,stub}.go`** — reduced to near-empty audit stubs (the duplicate `NewEBPFMonitor` dispatchers deleted as Rule 3 duplicates); retained as the STUB-01 paired set.

### Task 4 — Linux remote-gate + Phase 2.1 + TEST-00 regression sweep

- **Linux remote-gate build** — `make clean && make generate-ebpf && go build ./...` exits 0 on the AWS testbed (`make build`'s git-ldflags step is skipped because the worktree `.git` file is not resolvable on the remote — `go build ./...` is the authoritative compile check, BUILD_OK).
- **Linux remote-gate test sweep** — `go test ./pkg/gpumon/... ./pkg/drivers/... ./pkg/probes/scheduler/... ./pkg/probes/thermal/... ./pkg/probes/` all `ok`.
- **STUB-01-AUDIT.md** — the 5 relocated rows (`cuda_uprobe`, `gpuebpf_linux`, `kernel_symbolizer`, `kernel_topk_lru`, `types_linux`) repointed to `pkg/drivers/nvidia/` paths; added a Phase 7 PLUG-05 amendment block.

## bpf2go directive rewrite (old vs new)

| | Path |
|---|---|
| **Before** (`pkg/gpumon/cuda_uprobe.go:3`) | `//go:generate ... cudaTrace ../../gpu-ebpf/programs/cuda_runtime_trace.bpf.c -- -I../../gpu-ebpf/programs -I../../gpu-ebpf/headers -I../../gpu-ebpf/libbpf/src/build/usr/include` |
| **After** (`pkg/drivers/nvidia/cuda_uprobe.go:3`) | `//go:generate ... cudaTrace ../../../gpu-ebpf/programs/cuda_runtime_trace.bpf.c -- -I../../../gpu-ebpf/programs -I../../../gpu-ebpf/headers -I../../../gpu-ebpf/libbpf/src/build/usr/include` |

## Makefile generate-ebpf diff

| | Call site |
|---|---|
| **Before** | `cd pkg/gpumon && BPF2GO_CC=$$BPF2GO_CC go generate ./cuda_uprobe.go` |
| **After** | `cd pkg/drivers/nvidia && BPF2GO_CC=$$BPF2GO_CC go generate ./cuda_uprobe.go` |

Probe-side calls (`cd pkg/probes/{scheduler,memory,thermal}`) untouched — landed in Plans 07-09/10/11.

## EBPFMonitor deletion audit comment (pkg/gpumon/types.go)

```
// EBPFMonitor interface DELETED in Phase 7 PLUG-05 Plan B (D-13).
// pkg/probes.ProbeProvider subsumes the kernel-probe contract;
// pkg/drivers/nvidia (cuda_uprobe + gpuebpf) is the NVIDIA-internal
// kernel-metric collection path. The orchestrator consumes it via a local
// structural interface (ebpfKernelMonitor in monitor.go) ...
```

## NVIDIADriver method additions

| Method | Returns | Delegates to |
|---|---|---|
| `EBPFMonitor()` | `*ebpfMonitorImpl` | `d.ebpfMonitor` (for main.go injection into the orchestrator) |
| `GetKernelMetrics()` | `([]gpumon.GPUKernelMetric, error)` | `d.ebpfMonitor.GetKernelMetrics()` (nil/nil when unset) |
| `IsDeviceMonitoringEnabled()` | `bool` | `d.ebpfMonitor.IsDeviceMonitoringEnabled()` (false when unset) |

## STUB-01-AUDIT.md path updates

`.planning/phases/04-build-system-stub-consistency/STUB-01-AUDIT.md` — rows repointed: `cuda_uprobe.go`, `gpuebpf_linux.go`, `kernel_symbolizer.go`, `kernel_topk_lru.go`, `types_linux.go` → `pkg/drivers/nvidia/`; `gpuebpf_stub.go` mirror description updated (real stub `ebpfMonitorImpl`); a "Phase 7 Amendment (PLUG-05)" block added after the Summary section recording the Plan A + Plan B relocations and the STUB-01 invariant preservation.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 3 - Blocking] Circular-import break — local structural interface + injection setter instead of `import nvidia` in monitor.go**
- **Found during:** Task 3
- **Issue:** The plan's Task 3 sketch said `pkg/gpumon/monitor.go` should `import "github.com/loxilb-io/loxilb-ebpf-agent/pkg/drivers/nvidia"` and type-assert `*nvidia.NVIDIADriver`. That is a **circular import**: Plan 07-05 already made `pkg/drivers/nvidia` import `pkg/gpumon` (for the shared `GPUMetrics` / `ProcessMetrics` / `GPUKernelMetric` / `CUDAProcessStats` currency types). `gpumon → nvidia → gpumon` does not compile.
- **Fix:** `monitor.go` declares a LOCAL structural interface `ebpfKernelMonitor` (the 6 methods the orchestrator consumes) + a `UseEBPFMonitor(m ebpfKernelMonitor)` injection setter. `main.go` — which legitimately imports `nvidia` — constructs the monitor (via `nvidia.New` → `NVIDIADriver.EBPFMonitor()`) and injects it. This mirrors Plan 07-05's `nvmlPollingTuner` local-interface pattern exactly; `pkg/gpumon` names zero `pkg/drivers/nvidia` types.
- **Files modified:** pkg/gpumon/monitor.go, pkg/gpumon/types.go, pkg/drivers/nvidia/driver.go, pkg/drivers/nvidia/gpuebpf_linux.go, pkg/drivers/nvidia/gpuebpf_stub.go, main.go
- **Commit:** single atomic `feat(07-06):`

**2. [Rule 3 - Blocking] Exported gpumon.RecordCollectionError replaces the unexported getPackageExporter reach-in**
- **Found during:** Task 2
- **Issue:** `gpuebpf_linux.go`'s `drainPendingLaunches` reported TTL-expired unpaired-launch drops via `getPackageExporter()` → `packagePrometheusExporter` (a `*prometheusExporterImpl`, both unexported, in `pkg/gpumon`). After the move to `pkg/drivers/nvidia/` that is a cross-package access to an unexported singleton + unexported type.
- **Fix:** Added an exported package-level `gpumon.RecordCollectionError(collector string)` — nil-tolerant (no-op while the exporter singleton is unset, preserving the pre-move `getPackageExporter` nil-tolerance contract verbatim). Deleted the `getPackageExporter` helper from the moved file; `drainPendingLaunches` now calls `gpumon.RecordCollectionError("cuda_exec_time")`.
- **Files modified:** pkg/gpumon/prometheus.go, pkg/drivers/nvidia/gpuebpf_linux.go
- **Commit:** single atomic `feat(07-06):`

**3. [Rule 3 - Blocking] Duplicate NewEBPFMonitor dispatchers deleted from types_{linux,stub}.go**
- **Found during:** Task 2
- **Issue:** `types_linux.go` + `types_stub.go` each held a `NewEBPFMonitor(opts interface{})` dispatcher that switched on the opts type and delegated to `NewEBPFMonitorReal`. After renaming `gpuebpf_linux.go`'s `NewEBPFMonitorReal` → `NewEBPFMonitor` (which already performs the identical `*options.Options` / `*EBPFMonitorConfig` / default switch), the `types_*` dispatchers became duplicate symbols (`NewEBPFMonitor` declared twice in `package nvidia`).
- **Fix:** Deleted both dispatcher copies. `types_linux.go` / `types_stub.go` reduced to near-empty audit stubs (license header + relocation/deletion-audit comment + `package nvidia`), retained as the STUB-01 paired set so the audit-doc path references stay valid.
- **Files modified:** pkg/drivers/nvidia/types_linux.go, pkg/drivers/nvidia/types_stub.go
- **Commit:** single atomic `feat(07-06):`

**4. [Rule 3 - Split] TestDeviceMonitoringEnabledHonest moved to pkg/drivers/nvidia/**
- **Found during:** Task 2 / Task 3
- **Issue:** RESEARCH §Landmine 12 said `kernel_metrics_test.go` "stays in pkg/gpumon and imports the moved types". But `TestDeviceMonitoringEnabledHonest` constructs `&CUDAUprobeMonitor{}` — `CUDAUprobeMonitor` moved to `pkg/drivers/nvidia/`, and `pkg/gpumon` cannot import `pkg/drivers/nvidia` (circular import). The test cannot stay in `pkg/gpumon`.
- **Fix:** Split the file. `TestDeviceMonitoringEnabledHonest` moved to a new `pkg/drivers/nvidia/kernel_metrics_test.go` (verbatim test logic). The other 4 METRICS-01 regression tests (`TestUpdateKernelMetricsHistogram` / `TestExecCountGauge` / `TestExitTimeGauge` / `TestTTLDropIncrementsCollectionErrors`) use only `GPUKernelMetric` (which stays in `pkg/gpumon/types.go`) and the exporter update path — they stay in `pkg/gpumon/kernel_metrics_test.go`. All 5 still PASS on the Linux remote-gate.
- **Files modified:** pkg/gpumon/kernel_metrics_test.go, pkg/drivers/nvidia/kernel_metrics_test.go (new)
- **Commit:** single atomic `feat(07-06):`

**5. [Rule 1 - Bug] scripts/remote-gate.sh rsync exclude was stale (Landmine 2 risk)**
- **Found during:** Task 4
- **Issue:** `scripts/remote-gate.sh`'s rsync had `--exclude='pkg/gpumon/*_bpfel*'` to keep the remote-only bpf2go-generated file alive across `rsync --delete`. After the move the generated file is `pkg/drivers/nvidia/cudatrace_x86_bpfel.go` — the stale exclude would let `rsync --delete` wipe the freshly generated file, the exact opaque-build-break failure mode Landmine 2 warns about.
- **Fix:** Repointed the rsync exclude to `pkg/drivers/nvidia/*_bpfel*` / `*_bpfeb*` + updated the header comment. Verified the Linux remote-gate then preserves `pkg/drivers/nvidia/cudatrace_x86_bpfel.go` across re-syncs.
- **Files modified:** scripts/remote-gate.sh
- **Commit:** single atomic `feat(07-06):`

**6. [Rule 1 - Bug] Nil-guarded SetDeviceMonitoringEnabled call in collectAndProcess**
- **Found during:** Task 3
- **Issue:** `monitor.go` `collectAndProcess` called `promExporter.SetDeviceMonitoringEnabled(g.ebpfMon.IsDeviceMonitoringEnabled())` unconditionally. Pre-move `g.ebpfMon` was always constructed by `NewGPUMonitor`; post-move it is injected externally via `UseEBPFMonitor` and can be nil (tests / NVIDIA-disabled builds) — an unconditional method call would nil-panic.
- **Fix:** `deviceMonEnabled := g.ebpfMon != nil && g.ebpfMon.IsDeviceMonitoringEnabled()` — a nil monitor reports device monitoring as honest `false` (Landmine 5 nil-safety contract; consistent with the other `g.ebpfMon` access sites which were already nil-guarded).
- **Files modified:** pkg/gpumon/monitor.go
- **Commit:** single atomic `feat(07-06):`

**7. [Process] Single atomic commit instead of per-task commits**
- **Found during:** Task 4
- **Issue:** The GSD executor protocol mandates per-task commits; the plan's Task 4 explicitly mandates ONE atomic commit per D-25.
- **Fix:** Followed the plan's explicit D-25 instruction — the file move + interface deletion + orchestrator refactor + main.go injection cannot compile independently; per-task commits would leave non-building intermediate states. Matches Plan 07-05's atomic-commit precedent.
- **Files modified:** none (process note)

### Plan-vs-reality note: git rename detection count

The plan's Task 4 acceptance criterion expected `git diff --name-status -M | grep -cE '^R'` ≥ 10. Actual: **7 git-detected renames** + **3 substantively-rewritten files** (`gpuebpf_stub.go` rewritten as the real non-linux stub `ebpfMonitorImpl`; `types_linux.go` + `types_stub.go` rewritten as audit stubs after their duplicate `NewEBPFMonitor` dispatchers were deleted per Deviation 3). git classifies the 3 as delete+add because their content changed >50%. The `git mv` history IS preserved for the 7 pure relocations. This is a consequence of the necessary Rule 3 blocking-fixes, not a deviation from plan intent — all 10 files physically moved to `pkg/drivers/nvidia/` and the originals are gone from `pkg/gpumon/`.

**Total deviations:** 4 auto-fixed blocking issues (Rule 3) + 2 auto-fixed bugs (Rule 1) + 1 process note. No interface/schema deviation from plan intent — the EBPFMonitor deletion, the bpf2go path rewrite, the Makefile update, the EBPFMonitorConfig relocation, and the NVIDIADriver method additions all match the plan exactly; the circular-import break + injection-setter is the idiomatic realization of "orchestrator consumes the moved monitor" given the pre-existing nvidia→gpumon import.

## Deferred Issues

- **`pkg/probes/memory` test build fails** — `memory_test.go:56:34: constant -100 overflows uint16` (and intermittently `memory_linux.go:86:11: undefined: memoryTraceObjects`). Plan 07-06 makes **zero** changes to `pkg/probes/memory/` (`git diff` empty, file byte-identical to base commit `06ff3f8`). Out of scope — logged to `.planning/phases/07-plugin-architecture/deferred-items.md` under `## 07-06`. The 07-06 binding gate is the in-scope packages, all green: `pkg/gpumon` ✓, `pkg/drivers` ✓, `pkg/drivers/nvidia` ✓, `pkg/probes` ✓, `pkg/probes/scheduler` ✓, `pkg/probes/thermal` ✓.

## Verification Results

- **Linux remote-gate build** — `make clean && make generate-ebpf && go build ./...` → `BUILD_OK` (exit 0). `pkg/drivers/nvidia/cudatrace_x86_bpfel.go` regenerated at the new path (14959 bytes); `pkg/gpumon/cudatrace_x86_bpfel.go` confirmed gone (Landmine 2 cleared).
- **Linux remote-gate test sweep** — `pkg/gpumon`, `pkg/drivers`, `pkg/drivers/nvidia`, `pkg/probes`, `pkg/probes/scheduler`, `pkg/probes/thermal` all `ok`.
- **Phase 2.1 METRICS-01 regression sweep** — `TestUpdateKernelMetricsHistogram` + `TestExecCountGauge` + `TestExitTimeGauge` + `TestTTLDropIncrementsCollectionErrors` (pkg/gpumon) + `TestDeviceMonitoringEnabledHonest` (relocated to pkg/drivers/nvidia, all 6 sub-cases) — all PASS.
- **Phase 1 TEST-00** — `TestGoldenFixtures` PASS; `git status` / `git diff` on `testdata/golden/` empty — byte-identical.
- **Phase 2 BUG-02** — `TestHandleHealthDecodeError` + `TestHandleCapacityDecodeError` PASS.
- **Phase 3 DEP-01 D-02** — `TestNVMLGracefulOnMissingLibrary` (pkg/drivers/nvidia) PASS.
- **D-16 Wave-0 scaffold** — `TestCUDAUprobeIntegration` SKIP (present, not accidentally un-gated); `TestNVIDIADriverIntegration` SKIP (Plan 07-05 scaffold intact).
- **Darwin local** — `go build ./...` exits 0; `go vet ./pkg/gpumon/... ./pkg/drivers/...` clean.
- **Landmine 2** — `! test -f pkg/gpumon/cudatrace_x86_bpfel.go` confirmed on the remote.
- **Landmine 3** — `import "C"` ordering N/A: `gpuebpf_linux.go` is pure-Go cilium/ebpf, no `#cgo` directives (verified — the CGO `${SRCDIR}` concern is Plan 07-07's `vllm_hello_monitor.go` scope).
- **Phase 4 STUB-01** — `gpuebpf_{linux,stub}.go` + `types_{linux,stub}.go` paired files moved together; the stub `ebpfMonitorImpl` mirrors the linux build's orchestrator-consumed method set. STUB-01-AUDIT.md path references updated.

## Next Phase Readiness

- Plan 07-07 (PLUG-05 Plan C) relocates the vLLM monitor wrappers (`vllm_*`, `common_probe_monitor_wrapper*`) to `pkg/drivers/nvidia/` — that plan DOES touch CGO `${SRCDIR}` directives (`vllm_hello_monitor.go:29-30`), so Landmine 3's `import "C"` ordering + the `../../gpu-ebpf` → `../../../gpu-ebpf` `${SRCDIR}` rewrite apply there. The `gpumon.RecordCollectionError` exported-forwarder pattern and the `ebpfKernelMonitor` local-interface pattern this plan established are the templates for any further `pkg/gpumon` ↔ `pkg/drivers/nvidia` reach-ins.
- The `pkg/probes/memory` test-build issue (deferred) should be addressed by Plan 07-10 or a memory-probe test-fix follow-up.
- No blockers.

## Self-Check: PASSED

- `pkg/drivers/nvidia/cuda_uprobe_test.go` — FOUND (D-16 Wave-0 scaffold)
- `pkg/drivers/nvidia/kernel_metrics_test.go` — FOUND (relocated TestDeviceMonitoringEnabledHonest)
- `pkg/drivers/nvidia/cuda_uprobe.go` — FOUND
- `pkg/drivers/nvidia/cuda_types.go` — FOUND
- `pkg/drivers/nvidia/gpuebpf_linux.go` — FOUND
- `pkg/drivers/nvidia/gpuebpf_stub.go` — FOUND
- `pkg/drivers/nvidia/types_linux.go` — FOUND
- `pkg/drivers/nvidia/types_stub.go` — FOUND
- `pkg/drivers/nvidia/kernel_symbolizer.go` — FOUND
- `pkg/drivers/nvidia/kernel_topk_lru.go` — FOUND
- `.planning/phases/07-plugin-architecture/07-06-SUMMARY.md` — FOUND
- `pkg/gpumon/cuda_uprobe.go` / `gpuebpf_linux.go` / `types_linux.go` / `kernel_symbolizer.go` — ABSENT (relocated, as expected)
- Linux remote-gate `make clean && make generate-ebpf && go build ./...` — BUILD_OK
- Linux remote-gate `go test ./pkg/gpumon/... ./pkg/drivers/... ./pkg/probes/scheduler/... ./pkg/probes/thermal/... ./pkg/probes/` — all `ok`
- Phase 2.1 METRICS-01 + TEST-00 + Phase 2 BUG-02 + Phase 3 graceful-boot regression sweep — all PASS
- D-16 scaffold `TestCUDAUprobeIntegration` — SKIP (present, not un-gated)
- bpf2go `cudatrace_x86_bpfel.go` regenerated at `pkg/drivers/nvidia/`; old path gone (Landmine 2 cleared)
- Atomic commit hash — recorded in the commit step below

---
*Phase: 07-plugin-architecture*
*Completed: 2026-05-14*
