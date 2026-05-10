---
phase: 06-production-hardening
plan: 07
subsystem: lifecycle
tags: [errgroup, shutdown, lifecycle, PROD-01]
requires: [03-DEP-03, 06-02, 06-06]
provides: [grpcServerImpl.UseErrgroup, prometheusExporterImpl.UseErrgroup, GPUMonitor.UseErrgroup]
affects: [pkg/gpumon/grpc.go, pkg/gpumon/prometheus.go, pkg/gpumon/monitor.go, main.go]
key-files:
  modified: [pkg/gpumon/grpc.go, pkg/gpumon/prometheus.go, pkg/gpumon/monitor.go, main.go]
  created: [pkg/gpumon/errgroup_membership_test.go]
decisions:
  - "Path B (UseErrgroup setter) over Path A (Start signature change) — D-23 backward compat for direct callers / test harnesses"
  - "5s sub-timeout on prometheus shutdown — well under main.go's 10s parent bound (Pattern 2 §critical-mapping #4)"
  - "Type-assertion propagation in GPUMonitor.Start mirrors WithMonitor pattern at NewGPUMonitor line 115 — mock servers silently skip"
metrics:
  duration: "~1h"
  completed: 2026-05-11
---

# Phase 06 Plan 07: errgroup Sweep — gRPC + Prometheus into Top-Level eg.Wait() Summary

Folded the four remaining unmanaged goroutines (grpc.go Serve + ctx-watcher; prometheus.go ListenAndServe + ctx-watcher) into the existing Phase 3 DEP-03 errgroup scaffold so Serve / ListenAndServe errors propagate up through `main.go`'s `eg.Wait()` and shutdown order is deterministic via `GracefulStop()` / `server.Shutdown(5s)`.

## Wiring Chain

`main.go` → `monitor.UseErrgroup(eg)` (immediately after `errgroup.WithContext`, before the monitor.Start worker) → `GPUMonitor.Start` type-asserts and calls `prometheusExporterImpl.UseErrgroup(g.eg)` + `grpcServerImpl.UseErrgroup(g.eg)` BEFORE invoking each inner Start → each inner Start runs `eg.Go(Serve closure)` + `eg.Go(ctx-watcher closure)` when wired; falls back to inline goroutines when `eg == nil` (D-23).

## Commits

| # | Hash | Subject |
|---|------|---------|
| 1 | 0f8c260 | test(06-07): add failing errgroup membership tests (RED) |
| 2 | c395133 | feat(06-07): grpcServerImpl UseErrgroup + closure Start (GREEN) |
| 3 | ec2fc0d | feat(06-07): prometheusExporterImpl UseErrgroup + closure Start (GREEN) |
| 4 | f96093d | feat(06-07): wire UseErrgroup from main.go through GPUMonitor (GREEN) |

## Tests PASS

- `TestGRPCServerJoinsErrgroup`, `TestPrometheusJoinsErrgroup`, `TestMonitorWiresInnerErrgroups` (new — pin PROD-01 D-14 contract)
- `TestShuttingDownPrecedesCancel` (Phase 6 Plan 02 lame-duck regression)
- Full `pkg/gpumon/...` suite under `-race` (incl. golden fixtures, kernel metrics, decode-error counters, NVML graceful, healthz/readyz)
- Main package tests under `-race`

## Invariants Verified

- Zero `time.Sleep` in shutdown paths across grpc.go / prometheus.go / monitor.go / main.go
- D-15 / D-16 deferrals preserved (no SIGHUP promotion of EnableMCPServer; 10s shutdown bound stays hardcoded)
- D-23 backward compat: nil-eg fallback path on each Start retains the prior inline goroutine + slog.Error swallow semantic
- Phase 3 DEP-03 scaffold UNTOUCHED — only inline patterns are absorbed

## Deviations

None — plan executed as written.

## Deferred (Out-of-Scope)

- `pkg/commonmon/metrics_test.go::TestMetricsLabels` panics with pre-existing label-cardinality mismatch (4-vs-3); predates 06-07; logged in `deferred-items.md`.

## Self-Check: PASSED

- All four files modified and committed
- `errgroup_membership_test.go` exists and passes
- 4 atomic commits on `worktree-agent-aa2b3c3aef9bbf3fe`
- No edits to STATE.md or ROADMAP.md (orchestrator-owned)
