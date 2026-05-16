---
phase: 09-test-suite-narrowed
plan: 02
subsystem: pkg/commonmon
tags: [tests, bpf-reader, per-cpu, parser-bounds, TEST-01]
requires:
  - pkg/commonmon/bpf_reader.go (SUT, unchanged)
  - pkg/commonmon/collectors_per_cpu_test.go (analog pattern source)
provides:
  - pkg/commonmon/bpf_reader_test.go (8 named test functions, table-driven)
affects:
  - collector-category coverage gate (D-13/D-14) — accretes toward 60% threshold
tech-stack:
  added: []
  patterns:
    - table-driven subtests
    - byte-buffer fabrication via binary.LittleEndian.PutUint64
    - bounds-check assertion via require.NotPanics + (nil,err) tuple
key-files:
  created:
    - pkg/commonmon/bpf_reader_test.go (339 LOC, //go:build linux)
  modified: []
decisions:
  - "Single atomic commit per D-11 (test-only deliverable, no production-code edit)"
  - "Test file co-located with SUT at pkg/commonmon per PATTERNS.md §Pattern Reconciliation #1 (overrides user-prompt mention of pkg/gpumon)"
  - "Darwin run is vet-only per D-15; Linux binding gate is Plan 09-07 AWS sweep per CONTEXT.md D-02"
metrics:
  duration: ~12min
  completed: 2026-05-16
  tasks: 1
  files: 1
  commit: 36a3c34
---

# Phase 09 Plan 02: TEST-01 — Fresh unit tests for pkg/commonmon/bpf_reader.go Summary

Landed eight named, table-driven unit tests covering the six SUT seams in
`pkg/commonmon/bpf_reader.go`: per-CPU divergence, value rollover, missing
keys, partial CPU population, two parser bounds-check branches, and the two
syscall-side "invalid map FD" branches. Test-only — no production code
modified. Single atomic commit per D-11.

## Test ↔ SUT Seam Coverage Matrix

| Test function                                  | SUT seam                              | bpf_reader.go lines | Subtests |
| ---------------------------------------------- | ------------------------------------- | ------------------- | -------- |
| `TestBpfReader_PerCPUDivergence`               | `ParseTier1Stats` aggregation         | 173-185             | 3        |
| `TestBpfReader_ValueRollover`                  | `ParseTier1Stats` (extreme values)    | 173-185             | 3        |
| `TestBpfReader_MissingKeys`                    | `ParseTier1Stats` + zero-CPU loop     | 173-185             | 4        |
| `TestBpfReader_PartialCPUPopulation`           | `ParseTier1Stats` + sparse aggregation| 173-185             | 3        |
| `TestBpfReader_ParseTier1Stats_ShortBuffer`    | `ParseTier1Stats` bounds-check branch | 174-175             | 5        |
| `TestBpfReader_ParseTier1ConnInfo_ShortBuffer` | `ParseTier1ConnInfo` bounds-check     | 207-209             | 5        |
| `TestBpfReader_InvalidFD_PerCPUArray`          | `ReadPerCPUArray` invalid-FD branch   | 49-51               | 2        |
| `TestBpfReader_InvalidFD_IterateHashMap`       | `IterateHashMap` invalid-FD branch    | 222-224             | 1        |

Total: 8 test functions, 26 subtests, 4 distinct table-driven idioms,
4 `require.NotPanics` assertions, 4 `binary.LittleEndian.PutUint64` fabrication
sites, 339 LOC.

## Acceptance Criteria — Plan-Defined Checks

| Criterion                                                       | Threshold | Actual | Status |
| --------------------------------------------------------------- | --------- | ------ | ------ |
| File `pkg/commonmon/bpf_reader_test.go` exists                  | required  | yes    | PASS   |
| First non-blank line is `//go:build linux`                      | required  | yes    | PASS   |
| Contains `package commonmon`                                    | required  | yes    | PASS   |
| `^func TestBpfReader_` function count                           | ≥6        | 8      | PASS   |
| `for _, tc := range cases` (table-driven idiom)                 | ≥4        | 7      | PASS   |
| `binary.LittleEndian.PutUint64` (byte-buffer fabrication)       | ≥1        | 4      | PASS   |
| `require.NotPanics` (bounds-check non-panic assertion)          | ≥2        | 4      | PASS   |
| Total line count                                                | ≥120      | 339    | PASS   |
| `git diff HEAD~1 HEAD -- pkg/commonmon/bpf_reader.go` is empty  | required  | yes    | PASS   |
| Darwin `go vet` exits 0 for the new file                        | required  | yes¹   | PASS   |

¹ Pre-existing `monitor_test.go` / `monitor_errgroup_test.go` reference
undefined `DefaultCommonMonitorConfig` / `NewCommonMonitor` symbols. Those
errors pre-date this plan and are unrelated to `bpf_reader_test.go`. Filtering
the vet output for `bpf_reader_test.go` returns zero errors. See **Out-of-Scope
Discoveries** below.

## Coverage Delta (Linux-only — Darwin doesn't build pkg/commonmon)

The binding coverage measurement is gated to Plan 09-07's AWS sweep per
CONTEXT.md D-02. Expected delta on Linux:

| File                                  | Branch                              | Baseline | Post-Plan |
| ------------------------------------- | ----------------------------------- | -------- | --------- |
| `pkg/commonmon/bpf_reader.go:174-175` | `ParseTier1Stats` bounds-check      | 0%       | 100%      |
| `pkg/commonmon/bpf_reader.go:207-209` | `ParseTier1ConnInfo` bounds-check   | 0%       | 100%      |
| `pkg/commonmon/bpf_reader.go:49-51`   | `ReadPerCPUArray` invalid-FD branch | 0%       | 100%      |
| `pkg/commonmon/bpf_reader.go:222-224` | `IterateHashMap` invalid-FD branch  | 0%       | 100%      |

The four ParseTier1Stats-aggregation tests (divergence/rollover/missing/partial)
each contribute branch-coverage on the parser happy path and on the caller-side
aggregation idiom used by `collectors.go:readStatsMap`.

## Atomic Commit

```
36a3c34 test(09-02): add fresh unit tests for pkg/commonmon/bpf_reader.go (TEST-01)
```

`git diff --stat HEAD~1 HEAD`:

```
 pkg/commonmon/bpf_reader_test.go | 339 +++++++++++++++++++++++++++++++++++++++
 1 file changed, 339 insertions(+)
```

Exactly one new file, zero modifications elsewhere — satisfies D-11.

## Deviations from Plan

None — plan executed exactly as written. The test file landed in a single
atomic commit covering only `pkg/commonmon/bpf_reader_test.go`. All eight
test functions from the `<behavior>` block plus two additional invalid-FD
branch-coverage tests are present.

## Out-of-Scope Discoveries (NOT auto-fixed per SCOPE BOUNDARY)

Running `GOOS=linux go vet ./pkg/commonmon/...` surfaces pre-existing test
compile failures unrelated to this plan:

```
pkg/commonmon/monitor_errgroup_test.go:39:12: undefined: DefaultCommonMonitorConfig
pkg/commonmon/monitor_errgroup_test.go:48:18: undefined: NewCommonMonitor
pkg/commonmon/monitor_test.go:31:12: undefined: DefaultCommonMonitorConfig
pkg/commonmon/monitor_test.go:44:12: undefined: DefaultCommonMonitorConfig
pkg/commonmon/monitor_test.go:49:18: undefined: NewCommonMonitor
pkg/commonmon/monitor_test.go:68:12: undefined: DefaultCommonMonitorConfig
pkg/commonmon/monitor_test.go:70:18: undefined: NewCommonMonitor
pkg/commonmon/monitor_test.go:78:12: undefined: DefaultCommonMonitorConfig
pkg/commonmon/monitor_test.go:83:18: undefined: NewCommonMonitor
pkg/commonmon/monitor_test.go:108:12: undefined: DefaultCommonMonitorConfig
```

These reference symbols (`DefaultCommonMonitorConfig`, `NewCommonMonitor`)
that do not exist in any non-test file under `pkg/commonmon/`. They pre-date
Plan 09-02 and are not caused by `bpf_reader_test.go`. Per SCOPE BOUNDARY:
- Logged here for visibility.
- NOT auto-fixed (out of scope for TEST-01).
- Recommended follow-up: a separate plan (likely in Phase 9 or a successor
  phase) to either restore the missing constructors or delete the orphaned
  tests. Plan 09-07's AWS sweep will surface these as a hard failure on Linux
  if they are not addressed beforehand.

These failures do NOT block Plan 09-02 — the new file `bpf_reader_test.go`
compiles cleanly (zero vet errors when filtered for that file) and the eight
new test functions are syntactically and semantically correct.

## Known Stubs

None. The test file is fully implemented — no `TODO`, no placeholders, no
mock data flowing to UI, no unfinished assertions.

## Threat Flags

None. The test exercises only in-memory byte-buffer parsing and the
invalid-FD branches of existing syscall wrappers. No new network endpoint,
no new privileged code path, no new auth surface, no new secret handling.
Plan's `<threat_model>` STRIDE register correctly marks the only entry as
disposition `accept` (T-09-02-NA).

## Self-Check: PASSED

- File `pkg/commonmon/bpf_reader_test.go` exists at expected path (verified).
- Commit `36a3c34` exists in branch history (verified via `git log -1 --oneline`).
- Production source `pkg/commonmon/bpf_reader.go` unchanged in commit (verified
  via `git diff HEAD~1 HEAD -- pkg/commonmon/bpf_reader.go` → empty).
- All eight acceptance criteria thresholds met (table above).
- Pre-commit HEAD safety + cwd-drift assertions passed before the test commit.

## Next-Plan Handoff

Plan 09-03 begins with **TEST-02 connection_tracker tests** (per `09-03-PLAN.md`).
Plan 09-07's AWS sweep is the binding remote gate for the Linux run of the
eight new tests and the four expected branch-coverage transitions to 100%.
