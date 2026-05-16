---
phase: 09-test-suite-narrowed
plan: 05
subsystem: testing
tags: [go, testify, race, per-cpu, plugin-registry, mockRichDriver, probes, boundary-decode]

requires:
  - phase: 09-test-suite-narrowed/04
    provides: TEST-03 vLLM parseEvent unit tests + FuzzParseEvent
provides:
  - TEST-04 per-driver and per-probe collector coverage extensions (spans BOTH collector and plugin 60% gates per CONTEXT.md D-13)
  - Extended pkg/commonmon/collectors_per_cpu_test.go covering NetworkCollector + ParseTier1Stats aggregation boundaries
  - New pkg/drivers/nvidia/registry_test.go with mockRichDriver + sub-interface coverage (Pitfall 5 mitigation)
  - Symmetric TestDecodeEvent_TruncatedBuffer across scheduler / memory / thermal probe test files
affects: [09-06, 09-07]

tech-stack:
  added: []
  patterns:
    - "Local mockRichDriver per package per PATTERNS.md S4 (mocks in test files, never cross-imported)"
    - "Sub-interface type-assertion coverage via mockRichDriver — Pitfall 5 mitigation (avoid silent skip of health_score throttle/ECC branches)"
    - "Symmetric extension across sibling probe test files — same test concept (_TruncatedBuffer) lands in all three packages"
    - "Boundary-input table sweep (0, 1, sizeOf-1, exactly sizeOf) for wire-format decode guards"
    - "BPFMapReader.ReadPerCPUArray invalid-FD branch exercised without needing a real eBPF map"

key-files:
  created:
    - pkg/drivers/nvidia/registry_test.go
  modified:
    - pkg/commonmon/collectors_per_cpu_test.go
    - pkg/probes/scheduler/scheduler_test.go
    - pkg/probes/memory/memory_test.go
    - pkg/probes/thermal/thermal_test.go

key-decisions:
  - "pkg/drivers/nvidia/registry_test.go intentionally LEFT UNTAGGED (no //go:build linux). Plan Task 2 said add the tag iff existing pkg/drivers/nvidia/*.go source files are Linux-tagged — driver.go and doc.go are cross-platform; only the NVML/eBPF internals (nvml_linux.go, gpuebpf_linux.go) are Linux-tagged. This test exercises only the cross-vendor pkg/drivers.Registry path via a local mockRichDriver double, no NVML/eBPF/kernel symbols, so it compiles and runs on both Darwin and Linux. Verified Darwin go test -race -count=1 PASS."
  - "Local mockRichDriver per PATTERNS.md S4 mock-location rule — verbatim copy of the canonical pattern from pkg/drivers/registry_test.go lines 156-168. NOT cross-imported because (a) the original lives in `package drivers` test file (untyped to nvidia package); (b) doing so would also flip the import cycle (nvidia imports drivers, not the reverse)."
  - "Symmetric extension category = boundary-input decode rejection (TestDecodeEvent_TruncatedBuffer) chosen over degraded-sink path because slowSink already covers the saturated-Sink case in TestPushSemantics; truncated-buffer is the unaddressed decode-side seam that a future wire-format change could regress silently. Same concept landed in all three probe files per plan acceptance criteria."
  - "collectors_per_cpu_test.go extension references NetworkCollector directly (Test1: TestNetworkCollectorReadStatsMapInvalidFD constructs a NetworkCollector + calls UpdateMetricsFromBPFMaps to exercise the readStatsMap -1 FD short-circuit branch end-to-end). The two additional tests (TestParseTier1StatsAggregationBoundary, TestParseTier1StatsRejectsShortBuffer) walk the SAME aggregation loop body from collectors.go:128-138 across all four counters AND the M<N partial-population boundary that the pre-fix hardcoded-CPU bug would have missed."
  - "Single atomic commit per D-11 covers exactly 5 test files + 1 SUMMARY (6 paths total). No production .go file under pkg/commonmon/, pkg/drivers/, or pkg/probes/ touched — verified via git diff --stat HEAD."
  - "Darwin baseline failure `pkg/commonmon vet: undefined: DefaultCommonMonitorConfig` under GOOS=linux + CGO_ENABLED=0 is PRE-EXISTING (monitor.go is cgo-tagged; cannot cross-compile cgo from Darwin). Verified by reproducing on baseline 197a1ee. Out of scope per plan verify-block (Darwin: vet-only; Linux test gated to Plan 09-07 AWS sweep)."

requirements-completed: [TEST-04]

duration: ~30min
completed: 2026-05-16
---

# Phase 09 Plan 05: TEST-04 Per-Driver and Per-Probe Coverage Extensions Summary

**Five existing test files extended (one created where absent) with named subtests targeting the two 60% gate seams: per-CPU collector aggregation (`pkg/commonmon`) plus driver/probe plugin coverage (`pkg/drivers/nvidia` + `pkg/probes/{scheduler,memory,thermal}`). All new mocks use the canonical `mockRichDriver` pattern (Pitfall 5 mitigation). Single atomic commit per D-11. Darwin vet clean; Linux race-test gated to Plan 09-07.**

## What Was Built

### File-by-file: tests added per SUT seam

| File | Tests Added | SUT Seam Covered |
| ---- | ----------- | ---------------- |
| `pkg/commonmon/collectors_per_cpu_test.go` (modified) | 3 new top-level tests + 7 subtests (`TestNetworkCollectorReadStatsMapInvalidFD`, `TestParseTier1StatsAggregationBoundary` w/ 3 subtests, `TestParseTier1StatsRejectsShortBuffer` w/ 3 subtests) | `NetworkCollector` construction + `UpdateMetricsFromBPFMaps` -1 FD short-circuit (collectors.go:91-110); `BPFMapReader.ReadPerCPUArray` invalid-FD guard (bpf_reader.go:49-51); the `ParseTier1Stats` + accumulation loop from `readStatsMap` (collectors.go:128-138) across all four counters AND the M<N partial-population boundary; `ParseTier1Stats` short-buffer guard (bpf_reader.go:173-176). |
| `pkg/drivers/nvidia/registry_test.go` (created) | 3 new top-level tests (`TestNVIDIADriver_Registry_ConcurrentRegister`, `TestNVIDIADriver_SubInterfaceAssertions`, `TestNVIDIADriver_Registry_LifecycleDegrades`) | `pkg/drivers.Registry` Register/Get/GetAll under N=100 goroutine `-race` stress; `mockRichDriver` Pitfall 5 type-assertion gates (`DeviceThermals`, `DeviceECC`, `DeviceProcessMetrics`); D-06 degrade-and-continue contract (`InitializeAll` + `ShutdownAll` with one failing, one healthy `mockRichDriver`). |
| `pkg/probes/scheduler/scheduler_test.go` (modified) | 1 new top-level test + 5 subtests (`TestDecodeEvent_TruncatedBuffer` with empty/one_byte/sixteen_bytes/just_under_threshold/exactly_switch_event_size cases) | `schedulerProbe.decodeEvent` size guard (scheduler_linux.go:296-298); positive-control round-trip at exactly `switchEventSize` to pin the inclusive `>=` boundary. |
| `pkg/probes/memory/memory_test.go` (modified) | 1 new top-level test + 5 subtests (`TestDecodeEvent_TruncatedBuffer`) | `memoryProbe.decodeEvent` size guard (memory_linux.go:301-303); positive-control round-trip at exactly `oomEventSize`. |
| `pkg/probes/thermal/thermal_test.go` (modified) | 1 new top-level test + 5 subtests (`TestDecodeEvent_TruncatedBuffer`) | `thermalProbe.decodeEvent` size guard (thermal_linux.go:299-301); positive-control round-trip at exactly `zoneTripEventSize`. |

### Symmetric extension concept for the probe trio

All three probe test files received the SAME extension category — `TestDecodeEvent_TruncatedBuffer` — covering the same set of size-boundary inputs:

| Concept | scheduler | memory | thermal |
| ------- | --------- | ------ | ------- |
| `empty` (0 bytes) | ✓ | ✓ | ✓ |
| `one_byte` (1 byte) | ✓ | ✓ | ✓ |
| `sixteen_bytes_matches_existing_spot_check` | ✓ | ✓ | ✓ |
| `just_under_threshold` (sizeOf-1) | ✓ | ✓ | ✓ |
| `exactly_<event>_size` (positive control) | ✓ | ✓ | ✓ |

Verification: `grep -l "_TruncatedBuffer" pkg/probes/{scheduler,memory,thermal}/*_test.go` returns all three paths.

This concept was chosen over a degraded-sink-path extension because `slowSink` already covers saturated-Sink behavior in the existing `TestPushSemantics`; the decode-side seam was the unaddressed gap. A future regression that loosens the wire-format size guard (e.g. drops the `>=` check) surfaces here, not via a runtime panic on a malformed ringbuf record.

## Coverage Delta (per Category)

### Collector category (CONTEXT.md D-13 share of 60% gate)

**Files in scope:** `pkg/commonmon`, `pkg/probes/{scheduler,memory,thermal}` (probes are linux-tagged; Darwin sees stubs only — final delta lands on Plan 09-07 AWS sweep).

**Darwin:**
- `pkg/commonmon` — vet clean. `go test ./pkg/commonmon/...` cannot run from Darwin because all tagged tests are `//go:build linux` (also `monitor.go` is cgo-tagged for libbpf; cannot cross-compile from Darwin). This matches the plan's `<verify>` expectation (Darwin: vet-only; Linux test gated to Plan 09-07 AWS sweep).
- `pkg/probes/{scheduler,memory,thermal}` — vet clean. Probe tests are `//go:build linux`; Darwin sees stub-only build (no test bodies compile).

**Linux (Plan 09-07 expected outcomes):**
- New `TestNetworkCollectorReadStatsMapInvalidFD` exercises `NewNetworkCollector` end-to-end (NewCommonProbeMetrics path + numCPUs initialization via `ebpf.PossibleCPU()` + `BPFMapReader.ReadPerCPUArray` invalid-FD branch).
- `TestParseTier1StatsAggregationBoundary` adds 3 subtests covering 4 counters × {full-pop, partial-pop M<N, zero-fill} matrix = 12 new aggregation assertions over the SAME loop body the pre-fix BUG-01 would have miscomputed.
- `TestParseTier1StatsRejectsShortBuffer` adds 3 subtests (0/1/127 bytes) pinning the short-buffer rejection contract.

### Plugin category (CONTEXT.md D-13 share of 60% gate)

**Files in scope:** `pkg/drivers/nvidia` + `pkg/probes/{scheduler,memory,thermal}`.

**Darwin:**
- `pkg/drivers/nvidia/registry_test.go` — vet clean. `go test -race -count=1 ./pkg/drivers/nvidia/` PASS (3/3 new tests under `-race`):
  - `TestNVIDIADriver_Registry_ConcurrentRegister` (100 goroutines, race-clean)
  - `TestNVIDIADriver_SubInterfaceAssertions` (Pitfall 5: plain mock NOT `DeviceThermals` / `DeviceECC` / `DeviceProcessMetrics`; rich mock IS all three; downstream sub-interface methods invoked)
  - `TestNVIDIADriver_Registry_LifecycleDegrades` (D-06 contract: failing driver flagged via `recordErr`, healthy one not; Shutdown runs on both)

The Pitfall 5 path is now exercised through the registry consumer site: when a future contract change accidentally drops a sub-interface method on `mockRichDriver`, this test fails — flagging the same regression class that, on the real `NVIDIADriver`, would have silently skipped the `health_score.go` 15% throttle weight and 10% ECC weight.

## Atomic Commit

Atomic commit covers exactly 5 test files + 1 SUMMARY (6 paths total, per acceptance criteria `≤6`):

```
pkg/commonmon/collectors_per_cpu_test.go      | +173
pkg/drivers/nvidia/registry_test.go           | +new
pkg/probes/scheduler/scheduler_test.go        | +53
pkg/probes/memory/memory_test.go              | +53
pkg/probes/thermal/thermal_test.go            | +53
.planning/phases/09-test-suite-narrowed/09-05-SUMMARY.md | +new
```

Commit message: `test(09-05): extend collector + driver + probe coverage (TEST-04)`.

Zero production `.go` files touched under `pkg/commonmon/`, `pkg/drivers/`, or `pkg/probes/` — verified by `git diff --stat HEAD` showing only test paths.

## Deviations from Plan

None. Plan executed exactly as written.

The pkg/commonmon `GOOS=linux + CGO_ENABLED=0` vet baseline error (`undefined: DefaultCommonMonitorConfig`) is **pre-existing** on the worktree base (HEAD=197a1ee) — `monitor.go` is `//go:build linux` + `import "C"`, and `go vet` under non-cgo cross-compile sees the file pruned. The plan's verify block (`Darwin: vet-only; Linux test gated to Plan 09-07 AWS sweep`) acknowledges this; the binding D-07 remote-gate sweep on AWS testbed (Plan 09-07) is the proof gate.

## Threat Flags

None. Test-only deliverable; no new production surface, no new attack surface, no new network listener, no new privileged code path. `mockRichDriver` is a local test type per PATTERNS.md S4. (Threat register T-09-05-NA accepted in the plan.)

## Known Stubs

None introduced. Existing `*Collector.ProcessEvent` no-op stubs in `pkg/commonmon/collectors.go` (Phase 7 D-03 carry-overs for sched / memory / thermal — the SUT for those probes has moved to `pkg/probes/{scheduler,memory,thermal}/`) are out of scope per plan — TEST-04 covers them through the probe-side coverage extension, not by un-stubbing the legacy commonmon shells.

## Self-Check: PASSED

- `pkg/commonmon/collectors_per_cpu_test.go` — present (modified)
- `pkg/drivers/nvidia/registry_test.go` — present (created)
- `pkg/probes/scheduler/scheduler_test.go` — present (modified)
- `pkg/probes/memory/memory_test.go` — present (modified)
- `pkg/probes/thermal/thermal_test.go` — present (modified)
- Darwin `go vet ./pkg/commonmon/... ./pkg/drivers/... ./pkg/probes/scheduler/... ./pkg/probes/memory/... ./pkg/probes/thermal/...` — exit 0
- Darwin `go test -race -count=1 -run='TestNVIDIADriver_' ./pkg/drivers/nvidia/` — PASS 3/3
- No edits to any production `.go` file under `pkg/commonmon/`, `pkg/drivers/`, `pkg/probes/` — verified via `git diff --stat HEAD`
- Commit hash + diff stat recorded post-commit below

## Next-Plan Handoff

Plan 09-06 begins with TEST-05 gRPC golden replay schema walker. The remote-gate proof of all five extended test files (and the SUMMARY.md) lands on Plan 09-07's AWS sweep, which is the binding D-07 + D-02 gate.
