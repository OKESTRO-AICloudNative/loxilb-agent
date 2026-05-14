# STUB-01 + STUB-03 Audit: pkg/gpumon/ Linux-only File Stub Coverage

**Date:** 2026-04-27
**Phase:** 4 — Build System & Stub Consistency
**Source:** Mirrors Phase 1 DEAD-06-AUDIT.md template
**Verdict:** PASS — all 11 Linux-tagged files satisfy ROADMAP §Phase 4 success criteria #3 + #4
**Caller invariant at audit time:** `GOOS=darwin go vet ./...` exits 0

---

## Summary

11 Linux-tagged files in `pkg/gpumon/` enumerated. Audit verdict:

- **6 files MIRROR_OK** (matched `_stub.go` covers all reachable exports)
- **5 files NO_CALLER** (Linux-only by reachability — no non-Linux callers exist; no stub needed)
- **0 files MIRROR_GAP**

Cross-platform compilation gate `GOOS=darwin go vet ./...` PASSES at audit time.
Honest-nil-fix outcome per Phase 1 D-19 + Phase 2 D-22 + Phase 3 D-16 precedent.

The non-pkg/gpumon caller scan (executed at audit time, repo-wide):

```bash
for sym in CUDAUprobeMonitor CUDAUprobeConfig NewCUDAUprobeMonitor DefaultCUDAUprobeConfig \
           HealthWeights DefaultHealthWeights CalculateHealthScoreFromMetrics \
           CalculateHealthScoreWithConfig HealthScoreConfig TemperatureThresholds \
           MemoryThresholds UtilizationThresholds VLLMHelloMonitor NewVLLMHelloMonitor \
           VLLMHelloMetrics NewVLLMHelloMetrics VLLMHelloMonitorConfig OtherLabel; do
    grep -rln "\b${sym}\b" --include="*.go" | grep -v 3rdparty | grep -v "pkg/gpumon/" | grep -v "_test.go"
done
```

Result: empty (zero hits across all 18 symbols). Confirms RESEARCH.md Finding 2.

---

## Phase 7 Amendment (PLUG-05)

The Audit Matrix below was authored in Phase 4 anchored to `pkg/gpumon/` paths.
Phase 7 PLUG-05 relocated the NVIDIA-specific Linux-tagged files to
`pkg/drivers/nvidia/` in three sequenced plans; the matrix rows have been
repointed in-place to the new paths (the STUB-01 paired-file invariant is
preserved — every relocated `_linux.go` keeps its matching `_stub.go` with
identical exported signatures):

- **Plan 07-05 (Plan A — NVML):** `nvml_linux.go` / `nvml_stub.go` → `pkg/drivers/nvidia/`.
- **Plan 07-06 (Plan B — CUDA uprobe):** `cuda_uprobe.go`, `cuda_types.go`,
  `gpuebpf_linux.go` / `gpuebpf_stub.go`, `types_linux.go` / `types_stub.go`,
  `kernel_symbolizer.go`, `kernel_topk_lru.go` → `pkg/drivers/nvidia/`. The
  CUDA uprobe + eBPF Go binding pairs (`gpuebpf_{linux,stub}.go`,
  `types_{linux,stub}.go`) moved together — STUB-01 invariant preserved across
  the move. The `EBPFMonitor` interface was DELETED (D-13); `NewEBPFMonitor`
  returns the concrete `*ebpfMonitorImpl`.
- **Plan 07-07 (Plan C — vLLM monitors):** `vllm_hello_monitor.go`,
  `vllm_hello_metrics_linux.go`, `vllm_marker_monitor_wrapper.go` /
  `vllm_marker_monitor_wrapper_stub.go`, `vllm_types_stub.go`,
  `common_probe_monitor_wrapper.go` / `common_probe_monitor_stub.go` →
  `pkg/drivers/nvidia/`. The two STUB-01 wrapper pairs
  (`vllm_marker_monitor_wrapper{,_stub}.go`,
  `common_probe_monitor_wrapper`/`common_probe_monitor_stub.go`) moved
  together — STUB-01 invariant preserved. `vllm_hello_monitor.go` (CGO,
  Linux-only) + `vllm_hello_metrics_linux.go` are mirrored by
  `vllm_types_stub.go`. CGO `${SRCDIR}` paths rewritten one level deeper
  (`../../gpu-ebpf` → `../../../gpu-ebpf`) per Landmine 3; `import "C"`
  ordering preserved. New STUB-01 pair landed alongside the move:
  `aux_monitors.go` / `aux_monitors_stub.go` (`VLLMCommonMonitors` aggregate —
  the orchestrator-injected lifecycle surface). PLUG-05 sequence CLOSED.

Files NOT relocated (stay in `pkg/gpumon/` — orchestrator surface): `health_score.go`.
`pkg/aimon/vllm/` (the upstream marker monitor) is UNTOUCHED per Landmine 7 —
only the NVIDIA-internal WRAPPERS moved.

---

## Audit Matrix

| File | Build Tag | Exported Surface | Non-Linux Callers | Stub Mirror | Verdict | Notes |
|------|-----------|------------------|-------------------|-------------|---------|-------|
| pkg/drivers/nvidia/cuda_uprobe.go | `//go:build linux` (explicit) | `CUDAUprobeMonitor` (struct + 14 methods), `CUDAUprobeConfig`, `NewCUDAUprobeMonitor`, `DefaultCUDAUprobeConfig` | 0 | n/a (internal — reached via `gpuebpf_linux.go`) | NO_CALLER | Phase 7 PLUG-05 Plan B relocated the CUDA uprobe surface from pkg/gpumon/ to pkg/drivers/nvidia/ (D-04). Internal to `ebpfMonitorImpl` path; `gpuebpf_stub.go` covers cross-platform `NewEBPFMonitor`. bpf2go `//go:generate` rewritten `../../gpu-ebpf` → `../../../gpu-ebpf`. |
| pkg/drivers/nvidia/gpuebpf_linux.go | `_linux.go` suffix | `NewEBPFMonitor`, `ebpfMonitorImpl` methods (`Start`, `Stop`, `GetProcessStats`, `IsDeviceMonitoringEnabled`, `GetKernelMetrics`, `GetDetailedStatistics`, `IsHealthy`, `WaitForCleanupComplete`, `GetCUDAUprobeStats`, `GetActiveAllocations`, `IsCUDAUprobeEnabled`, `GetMonitoringMode`) | 0 | `pkg/drivers/nvidia/gpuebpf_stub.go` (`NewEBPFMonitor` returns no-op `*ebpfMonitorImpl`; stub `ebpfMonitorImpl` mirrors the orchestrator-consumed method set) | MIRROR_OK | Phase 7 PLUG-05 Plan B relocated the pair from pkg/gpumon/ (D-04 / D-14). The EBPFMonitor interface was DELETED (D-13); `NewEBPFMonitor` now returns the concrete `*ebpfMonitorImpl`. Stub method set: `Start`/`Stop`/`GetProcessStats`/`IsDeviceMonitoringEnabled`/`GetKernelMetrics`/`GetCUDAUprobeStats`. |
| pkg/gpumon/health_score.go | `//go:build linux` (explicit) | `HealthWeights`, `DefaultHealthWeights`, `CalculateHealthScoreFromMetrics`, `CalculateHealthScoreFromDriver`, `HealthScoreConfig`, `TemperatureThresholds`, `MemoryThresholds`, `UtilizationThresholds`, `CalculateHealthScoreWithConfig` | 0 | n/a (no caller) | NO_CALLER | Comprehensive scoring API exported but NEVER called from outside `pkg/gpumon` — RESEARCH.md Finding 2 confirmed via repo-wide grep. Phase 7 PLUG-05 Plan C ADDED `CalculateHealthScoreFromDriver` (D-15 deterministic renormalization over the `pkg/drivers.DeviceDriver` surface); legacy `CalculateHealthScoreFromMetrics` PRESERVED. STAYS in `pkg/gpumon/` — orchestrator scoring surface, not relocated. |
| pkg/drivers/nvidia/kernel_symbolizer.go | `//go:build linux` (explicit) | (all unexported — `kernelSymbolizer`, `pidSymCache`, `symCacheEntry` types + lowercase methods) | 0 | n/a (unexported) | NO_CALLER | Phase 7 PLUG-05 Plan B relocated this NVIDIA-specific Phase 2.1 helper from pkg/gpumon/ to pkg/drivers/nvidia/ (D-04 / D-13 / RESEARCH §Landmine 12). Internal helper to `cuda_uprobe.go` path. |
| pkg/drivers/nvidia/kernel_topk_lru.go | `//go:build linux` (explicit) | `OtherLabel` (const) | 0 | n/a (no external caller) | NO_CALLER | Phase 7 PLUG-05 Plan B relocated this NVIDIA-specific Phase 2.1 helper from pkg/gpumon/ to pkg/drivers/nvidia/ (D-04 / D-13 / RESEARCH §Landmine 12). All types/methods unexported; only `OtherLabel` const exported. |
| pkg/drivers/nvidia/nvml_linux.go | `_linux.go` suffix | `NVMLConfig`, `DefaultNVMLConfig`, `NewNVMLMonitorReal`, `nvmlMonitorImpl` methods (`Start`, `Stop`, `GetDeviceStats`, `GetDeviceCount`, `GetProcessMetrics`, `GetDeviceMetrics`, `CalculateAllHealthScores`) | (callers within pkg/drivers/nvidia + the NVIDIADriver adapter) | `pkg/drivers/nvidia/nvml_stub.go` (matching signatures) | MIRROR_OK | Phase 7 PLUG-05 Plan A relocated NVML pair from pkg/gpumon/ to pkg/drivers/nvidia/. `SimpleHealthScoreConfig` / `DefaultHealthScoreConfig` / `CalculateHealthScore` stayed in pkg/gpumon (orchestrator TEST-00 golden-path scoring contract — D-04 forbids touching it). Phase 3 DEP-01 graceful-boot surface preserved verbatim. |
| pkg/drivers/nvidia/types_linux.go | `_linux.go` suffix | (none — near-empty post-Plan-B; `NewEBPFMonitor` dispatcher DELETED as a Rule 3 duplicate, `NewNVMLMonitor` already deleted in Plan A) | 0 | `pkg/drivers/nvidia/types_stub.go` (matching near-empty audit-stub) | MIRROR_OK | Phase 7 PLUG-05 Plan B relocated the pair from pkg/gpumon/ (D-04 / D-14). The pre-move `NewEBPFMonitor` type-switch dispatcher was a duplicate of `gpuebpf_linux.go`'s `NewEBPFMonitor` (which performs the same `*options.Options` / `*EBPFMonitorConfig` / default switch) — deleted. `NewNVMLMonitor` was already deleted in Plan A (D-13). Both files retained as the STUB-01 paired set so audit-doc path references stay valid. |
| pkg/drivers/nvidia/vllm_hello_metrics_linux.go | `_linux.go` suffix | `VLLMHelloMetrics`, `NewVLLMHelloMetrics`, `Register`, `Unregister` | 0 | `vllm_types_stub.go` (no-op stubs) | MIRROR_OK | Phase 7 PLUG-05 Plan C relocated from pkg/gpumon/ to pkg/drivers/nvidia/ (D-04). Stub provides empty struct + no-op `Register`/`Unregister`. |
| pkg/drivers/nvidia/vllm_hello_monitor.go | `//go:build linux` (explicit) | `VLLMHelloMonitor`, `NewVLLMHelloMonitor`, `VLLMHelloMonitorConfig`, `Start`, `Stop`, `GetStatistics`, `IsEnabled` | 0 | `vllm_types_stub.go` (no-op stubs) | MIRROR_OK | Phase 7 PLUG-05 Plan C relocated from pkg/gpumon/ to pkg/drivers/nvidia/ (D-04). CGO `${SRCDIR}` paths rewritten `../../gpu-ebpf` → `../../../gpu-ebpf` per Landmine 3; `import "C"` deep-position ordering preserved. Stub provides empty struct + `Start`/`Stop` returning nil. |
| pkg/drivers/nvidia/vllm_marker_monitor_wrapper.go | `//go:build linux` (explicit) | `VLLMMarkerMonitorConfig`, `VLLMMarkerMonitor`, `NewVLLMMarkerMonitor`, `Start`, `Stop`, `Close`, `GetMetrics` | 0 | `vllm_marker_monitor_wrapper_stub.go` (Phase 2 BUG-04 stub) | MIRROR_OK | Phase 7 PLUG-05 Plan C relocated the pair from pkg/gpumon/ to pkg/drivers/nvidia/ (D-04). Phase 2 BUG-04 D-17 created the stub with identical exported method signatures — preserved across the move. |
| pkg/drivers/nvidia/common_probe_monitor_wrapper.go | `//go:build linux` (explicit) | `CommonProbeMonitorConfig`, `CommonProbeMonitor`, `NewCommonProbeMonitor`, `Start`, `Stop`, `Close`, `GetMetrics`, `GetStats`, `UpdatePIDFilter` | 0 | `common_probe_monitor_stub.go` (Phase 2 BUG-04 stub) | MIRROR_OK | Phase 7 PLUG-05 Plan C relocated the pair from pkg/gpumon/ to pkg/drivers/nvidia/ (D-04). Phase 2 BUG-04 D-17 created the stub with identical exported method signatures — preserved across the move. |
| pkg/drivers/nvidia/aux_monitors.go | `//go:build linux` (explicit) | `VLLMCommonMonitors`, `NewVLLMCommonMonitors`, `RegisterMetrics`, `Start`, `Stop` | (orchestrator via injected `auxMonitors` local interface) | `pkg/drivers/nvidia/aux_monitors_stub.go` (matching signatures — zero-value struct, no-op `RegisterMetrics`/`Start`/`Stop`) | MIRROR_OK | Phase 7 PLUG-05 Plan C NEW STUB-01 pair. `VLLMCommonMonitors` aggregates the relocated vLLM marker/hello + common-probe monitors; the construction + lifecycle logic moved out of `pkg/gpumon/monitor.go`'s `NewGPUMonitor`/`Start`/`Close`. `main.go` injects it into the orchestrator via `GPUMonitor.UseAuxMonitors` (the orchestrator's local `auxMonitors` structural interface — no circular import). |

---

## STUB-03 Duplicate-Types Verification

Per CONTEXT.md D-18 — re-run the existing DEAD-06 audit script:

```
$ bash tests/phase1/check_no_dup_types.sh
==> Checking duplicate type definitions (build-tag twins expected)...
  OK: SimpleHealthScoreConfig = 2 definition(s) (expected 2)
  OK: NVMLConfig = 3 definition(s) (expected 3)
  OK: VLLMMarkerMonitorConfig = 3 definition(s) (expected 3)
OK: duplicate-type audit passed (build-tag stub pairs per DEAD-06-AUDIT.md)
exit code: 0
```

**Result:** PASS — Phase 3 DEP-01 (go-nvml swap, Phase 3 D-01..D-05) preserved the
`NVMLConfig` shape verbatim per Phase 3 D-04. No new duplicate types introduced. The
three known build-tag-pair types (`NVMLConfig`, `SimpleHealthScoreConfig`,
`VLLMMarkerMonitorConfig`) remain legitimate per Phase 1 DEAD-06-AUDIT.md.

---

## Conclusion

STUB-01 + STUB-03 close as honest-nil-fix per Phase 2 D-22 / Phase 1 D-19 / Phase 3 D-16
precedent. ROADMAP §Phase 4 success criteria 3 + 4 satisfied:

- **#3** ("Every `_linux.go` file has a corresponding `_stub.go`") — 5 of 5 `_linux.go`-suffix
  files have matched `_stub.go` (gpuebpf, nvml, types, vllm_hello_metrics-via-vllm_types,
  common_probe_monitor_wrapper). The 6 explicit-tag files (cuda_uprobe, health_score,
  kernel_symbolizer, kernel_topk_lru, vllm_hello_monitor, vllm_marker_monitor_wrapper) are
  covered by the wrapper-stub pattern (vllm_hello_monitor → vllm_types_stub.go;
  vllm_marker_monitor_wrapper → its own stub) or are internal-only with zero non-Linux
  callers.

- **#4** ("All platform-specific files use `//go:build linux` / `//go:build !linux` syntax
  consistently") — pending STUB-02 (Plan 04-06) repo-wide legacy `// +build` sweep. Audit
  confirms every Linux-tagged file already has the modern `//go:build` directive in
  addition to the legacy form. STUB-02 will delete the redundant legacy line.

No new `_stub.go` files needed. No source code changes by this audit document.

---

*Audit document: STUB-01-AUDIT.md*
*Phase: 04-build-system-stub-consistency*
*Compiled: 2026-04-27*
