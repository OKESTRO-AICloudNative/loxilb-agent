---
phase: 02-critical-bug-fixes
plan: 03
status: complete
completed_at: 2026-04-24
commits:
  - 30bf1fa
  - 117ad49
files_created:
  - pkg/gpumon/vllm_marker_monitor_wrapper_stub.go
files_modified:
  - pkg/gpumon/vllm_types_stub.go
  - pkg/gpumon/common_probe_monitor_wrapper.go
requirements_delivered: [BUG-04]
---

# Plan 02-03 — BUG-04 Build-Tag & !linux Stub Fix

## Outcome

SUCC-04 met: `GOOS=darwin go vet ./...` exits 0 with the new stub in place. Darwin iteration unblocked for pkg/gpumon.

## Tasks Completed

**Task 1 — New !linux stub (D-17 naming).**
Created `pkg/gpumon/vllm_marker_monitor_wrapper_stub.go` with `//go:build !linux` single-tag form, mirroring the linux wrapper's four method surface (`Start(ctx) error`, `Stop(ctx) error`, `Close(ctx) error`, `GetMetrics() []prometheus.Collector`) plus `NewVLLMMarkerMonitor(*VLLMMarkerMonitorConfig) (*VLLMMarkerMonitor, error)` and the `VLLMMarkerMonitorConfig` field-for-field mirror.

**Task 2 — Strip dead comment (D-19).**
Deleted line 1 (`// go:build linux` — invalid leading space, silently ignored) of `pkg/gpumon/common_probe_monitor_wrapper.go`. Real tag on former-line-2 (`//go:build linux`) preserved; legacy `// +build linux` preserved for Phase 4 STUB-02.

## Commits

| SHA | Subject |
|-----|---------|
| `30bf1fa` | build(02-03): add !linux stub for VLLMMarkerMonitor (BUG-04) |
| `117ad49` | build(02-03): strip dead comment from common_probe_monitor_wrapper.go (D-19) |

Two commits, not the plan-spec'd "single commit", aligning with atomic-per-task convention used in 02-00/01/02 and preserving revert granularity.

## Drift Reconciliation

The plan/RESEARCH §BUG-04 source audit caught `common_probe_monitor_stub.go` prior-existence drift but **missed** that `pkg/gpumon/vllm_types_stub.go` already held non-canonical stubs for `VLLMMarkerMonitor`, `VLLMMarkerMonitorConfig`, `NewVLLMMarkerMonitor`, `Start`, `Close`, and `GetMetrics` on `!linux`. Creating the new D-17 stub produced `DuplicateDecl` errors (6 of them).

Resolution: moved the Marker-specific declarations out of `vllm_types_stub.go` into the new `vllm_marker_monitor_wrapper_stub.go`. Hello-family types (`VLLMHelloMonitor`, `VLLMHelloMonitorConfig`, `VLLMHelloMetrics`, constructors, methods) stay in `vllm_types_stub.go`. Dropped the now-unused `prometheus` import.

Side benefit — `Stop(ctx) error` on `VLLMMarkerMonitor` was previously **missing** on darwin; it now exists, closing a latent compile-break risk for any cross-platform caller touching Stop.

## Verification

| Gate | Result |
|------|--------|
| `GOOS=darwin go vet ./...` | exit 0 ✓ |
| `head -1` of new stub == `//go:build !linux` | ✓ |
| No `// +build` on new stub (D-17) | ✓ (0 matches) |
| Method count on new stub | 4 ✓ |
| `head -1` of common_probe_monitor_wrapper.go == `//go:build linux` | ✓ |
| Dead `// go:build linux` gone from common_probe_monitor_wrapper.go | ✓ |
| `go test -race ./pkg/commonmon/...` | pre-existing `TestMetricsLabels` FAIL only (deferred-items.md baseline) |

`make build` on Linux not exercised from darwin (`llvm-strip` missing — environmental, documented in deferred-items.md). The new stub's `//go:build !linux` prevents it from compiling on Linux; linux build path is unchanged.

## common_probe_monitor_stub.go

**Untouched** — already complete with the six-method surface per RESEARCH Drift #2. No rework.

## Before/After Header

`pkg/gpumon/common_probe_monitor_wrapper.go` first 4 lines:

```
Before:               After:
// go:build linux     //go:build linux
//go:build linux      // +build linux
// +build linux
                      /*
/*
```

## Pre-existing diagnostics (out of scope)

- `cuda_uprobe.go`: `loadCudaTrace`/`cudaTracePrograms`/`cudaTraceObjects` undefined — bpf2go generated artifacts absent on darwin.
- `commonmon.CommonMonitor`/`CommonMonitorConfig`/`NewCommonMonitor` undefined on darwin — linux-tagged symbols in `pkg/commonmon/`.
- `golden_test.go`/`grpc_decode_test.go` "No packages found" — gopls cross-tag noise on darwin.
- Style hints (`plusbuild`, `any`, `stringsseq`, `minmax`) — Phase 4 modernization territory.
