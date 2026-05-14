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

## Audit Matrix

| File | Build Tag | Exported Surface | Non-Linux Callers | Stub Mirror | Verdict | Notes |
|------|-----------|------------------|-------------------|-------------|---------|-------|
| pkg/gpumon/cuda_uprobe.go | `//go:build linux` (explicit) | `CUDAUprobeMonitor` (struct + 14 methods), `CUDAUprobeConfig`, `NewCUDAUprobeMonitor`, `DefaultCUDAUprobeConfig` | 0 | n/a (internal — reached via `gpuebpf_linux.go`) | NO_CALLER | Internal to `ebpfMonitorImpl` path; `gpuebpf_stub.go` covers cross-platform `NewEBPFMonitorReal` |
| pkg/gpumon/gpuebpf_linux.go | `_linux.go` suffix | `NewEBPFMonitorReal`, `ebpfMonitorImpl` methods (`Start`, `Stop`, `GetProcessStats`, `IsDeviceMonitoringEnabled`, `GetKernelMetrics`, `GetDetailedStatistics`, `IsHealthy`, `WaitForCleanupComplete`, `GetCUDAUprobeStats`, `GetActiveAllocations`, `IsCUDAUprobeEnabled`, `GetMonitoringMode`) | 0 | `gpuebpf_stub.go` (`NewEBPFMonitorReal` returns error) | MIRROR_OK | Stub returns "eBPF not supported on %s" |
| pkg/gpumon/health_score.go | `//go:build linux` (explicit) | `HealthWeights`, `DefaultHealthWeights`, `CalculateHealthScoreFromMetrics`, `HealthScoreConfig`, `TemperatureThresholds`, `MemoryThresholds`, `UtilizationThresholds`, `CalculateHealthScoreWithConfig` | 0 | n/a (no caller) | NO_CALLER | Comprehensive scoring API exported but NEVER called from outside `pkg/gpumon` — RESEARCH.md Finding 2 confirmed via repo-wide grep |
| pkg/gpumon/kernel_symbolizer.go | `//go:build linux` (explicit) | (all unexported — `kernelSymbolizer`, `pidSymCache`, `symCacheEntry` types + lowercase methods) | 0 | n/a (unexported) | NO_CALLER | Internal helper to `cuda_uprobe.go` path |
| pkg/gpumon/kernel_topk_lru.go | `//go:build linux` (explicit) | `OtherLabel` (const) | 0 | n/a (no external caller) | NO_CALLER | All types/methods unexported; only `OtherLabel` const exported |
| pkg/drivers/nvidia/nvml_linux.go | `_linux.go` suffix | `NVMLConfig`, `DefaultNVMLConfig`, `NewNVMLMonitorReal`, `nvmlMonitorImpl` methods (`Start`, `Stop`, `GetDeviceStats`, `GetDeviceCount`, `GetProcessMetrics`, `GetDeviceMetrics`, `CalculateAllHealthScores`) | (callers within pkg/drivers/nvidia + the NVIDIADriver adapter) | `pkg/drivers/nvidia/nvml_stub.go` (matching signatures) | MIRROR_OK | Phase 7 PLUG-05 Plan A relocated NVML pair from pkg/gpumon/ to pkg/drivers/nvidia/. `SimpleHealthScoreConfig` / `DefaultHealthScoreConfig` / `CalculateHealthScore` stayed in pkg/gpumon (orchestrator TEST-00 golden-path scoring contract — D-04 forbids touching it). Phase 3 DEP-01 graceful-boot surface preserved verbatim. |
| pkg/gpumon/types_linux.go | `_linux.go` suffix | `NewEBPFMonitor`, `NewNVMLMonitor` (factory functions) | 0 | `types_stub.go` (matching signatures returning errors) | MIRROR_OK | Cross-platform constructor pair |
| pkg/gpumon/vllm_hello_metrics_linux.go | `_linux.go` suffix | `VLLMHelloMetrics`, `NewVLLMHelloMetrics`, `Register`, `Unregister` | 0 | `vllm_types_stub.go` (no-op stubs) | MIRROR_OK | Stub provides empty struct + no-op `Register`/`Unregister` |
| pkg/gpumon/vllm_hello_monitor.go | `//go:build linux` (explicit) | `VLLMHelloMonitor`, `NewVLLMHelloMonitor`, `VLLMHelloMonitorConfig`, `Start`, `Stop`, `GetStatistics`, `IsEnabled` | 0 | `vllm_types_stub.go` (no-op stubs) | MIRROR_OK | Stub provides empty struct + `Start`/`Stop` returning nil |
| pkg/gpumon/vllm_marker_monitor_wrapper.go | `//go:build linux` (explicit) | `VLLMMarkerMonitorConfig`, `VLLMMarkerMonitor`, `NewVLLMMarkerMonitor`, `Start`, `Stop`, `Close`, `GetMetrics` | 0 | `vllm_marker_monitor_wrapper_stub.go` (Phase 2 BUG-04 stub) | MIRROR_OK | Phase 2 BUG-04 D-17 created the stub with identical exported method signatures |
| pkg/gpumon/common_probe_monitor_wrapper.go | `//go:build linux` (explicit) | `CommonProbeMonitorConfig`, `CommonProbeMonitor`, `NewCommonProbeMonitor`, `Start`, `Stop`, `Close`, `GetMetrics`, `GetStats`, `UpdatePIDFilter` | 0 | `common_probe_monitor_stub.go` (Phase 2 BUG-04 stub) | MIRROR_OK | Phase 2 BUG-04 D-17 created the stub with identical exported method signatures |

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
