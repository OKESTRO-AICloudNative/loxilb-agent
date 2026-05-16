---
phase: 09-test-suite-narrowed
plan: 06
subsystem: testing
tags: [grpc, golden-fixture, schema-walker, reflect, json, contract-tests]

# Dependency graph
requires:
  - phase: 01-dead-code-removal
    provides: "TEST-00 capture-side TestGoldenFixtures (pkg/gpumon/golden_test.go) producing testdata/golden/grpc_*.json"
  - phase: 09-test-suite-narrowed
    provides: "Plans 09-01..05 green baseline; AWS sweep handoff via 09-07"
provides:
  - "Schema-only golden-fixture replay (TEST-05) — `assertJSONSchemaSubset` walker + 4 walker unit tests + 2 replay tests"
  - "Phase 8 D-12 contract pin: pkg/gpumon/grpc.go GetEndpointHealth + QueryCapacity response shapes are now load-bearing — any future refactor that drops a key or changes a Kind fails at Plan 09-07's AWS sweep"
  - "Reusable, value-blind, additive-tolerant JSON schema walker (~30 LOC, no external deps)"
affects:
  - "09-07 (TEST-07 race audit + coverage gate + phase close)"
  - "10-* / 11-* — any plan that touches pkg/gpumon/grpc.go inherits the contract gate"

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "JSON schema walker pattern — recursive type-switch over interface{}, value-blind, additive-tolerant (RESEARCH.md §Pattern 3)"
    - "In-process gRPC contract test — call SUT directly with zero-value monitor, marshal to JSON, walk vs disk-loaded golden (no proto, no reflection, no grpcurl required)"

key-files:
  created:
    - "pkg/gpumon/golden_replay_test.go — walker helper + 4 walker unit tests + 2 replay tests (200 LOC, `//go:build linux`)"
    - ".planning/phases/09-test-suite-narrowed/09-06-SUMMARY.md"
  modified: []

key-decisions:
  - "Inline single-file layout: walker, walker unit tests, and replay tests all live in golden_replay_test.go behind `//go:build linux`. PATTERNS.md noted an optional Darwin-runnable split (golden_replay_helpers.go) — rejected for simplicity per the plan's recommendation; walker unit tests run on the AWS sweep alongside the replay tests, Darwin still vets the file."
  - "Walker is VALUE-BLIND by contract (Pitfall 4). TestAssertJSONSchemaSubset_Tolerance pins this — `assertJSONSchemaSubset(0.0, 999.0)` returns nil. Any future change that introduces value comparison fails the test immediately."
  - "Walker is ADDITIVE-TOLERANT (CONTEXT.md D-04). TestAssertJSONSchemaSubset_Additive pins forward compat — pkg/gpumon/grpc.go can grow new fields without breaking the contract; only field REMOVAL or KIND change breaks."

patterns-established:
  - "Pattern: recursive walker with path-prefix accumulator (`$`, `$.devices`, `$.device_capacity[0].name`) yields debuggable contract-drift errors."
  - "Pattern: in-process gRPC replay reuses the capture-side `newGRPCServerForTesting(t)` helper — same SUT, same zero-value monitor, no test-server lifecycle to manage."

requirements-completed: [TEST-05]

# Metrics
duration: 5min
completed: 2026-05-16
---

# Phase 09-06: gRPC Golden-Fixture Schema-Only Replay Summary

**Schema-only gRPC contract replay via a 30-LOC value-blind, additive-tolerant JSON walker — pins GetEndpointHealth and QueryCapacity response shapes as the load-bearing loxilb contract per Phase 8 D-12.**

## Performance

- **Duration:** 5 min
- **Started:** 2026-05-16T13:32:00Z
- **Completed:** 2026-05-16T13:37:00Z
- **Tasks:** 2 (bundled into one atomic commit per D-11)
- **Files modified:** 1 new test file + 1 new SUMMARY (= 2 paths in the atomic commit)

## Accomplishments

- `assertJSONSchemaSubset(path string, golden, live interface{}) error` walker landed at `pkg/gpumon/golden_replay_test.go` — ~30 LOC, no external deps, recursion + path-prefix accumulator.
- Four walker unit tests pin the correctness modes: Mismatch (fails), Additive (passes), MissingKey (fails), Tolerance (value-blind passes).
- Two replay tests (`TestGoldenReplay_GetEndpointHealth`, `TestGoldenReplay_QueryCapacity`) call the in-process gRPC server with a zero-value `GPUMonitor` (reusing `newGRPCServerForTesting(t)` from the capture-side `pkg/gpumon/golden_test.go`) and assert the live response shape matches the on-disk golden JSON.
- Phase 8 D-12 invariant proved: `pkg/gpumon/grpc.go`, `pkg/gpumon/golden_test.go`, and `testdata/golden/*.json` are UNCHANGED in this commit (the contract is pinned, not redefined).

## Walker Contract

The walker (`pkg/gpumon/golden_replay_test.go` lines 56-91) implements Phase 1 D-03 verbatim, re-articulated in CONTEXT.md D-04:

1. **Map vs non-map at same path → error.** Type-switch case `map[string]interface{}` requires `live` to assert as `map[string]interface{}`; otherwise returns a path-prefixed `kind mismatch` error.
2. **Per-key recursion + additive tolerance.** For each key `K` in `golden`: `K` MUST exist in `live` (else `missing in live response` error); recurse on `golden[K]` vs `live[K]`. Extra keys in `live` (not in `golden`) are TOLERATED — this is the forward-compat lever that lets pkg/gpumon/grpc.go grow without breaking loxilb.
3. **Slice vs non-slice at same path → error.** Both slices: if either is empty, accept; else recurse on `golden[0]` vs `live[0]` (representative shape).
4. **nil golden → accept** (no constraint, lets the capture side write `null` JSON values).
5. **Scalar default → reflect.Kind comparison only.** `reflect.TypeOf(golden).Kind() != reflect.TypeOf(live).Kind()` returns a path-prefixed `type mismatch` error. **VALUES ARE NEVER COMPARED** (Pitfall 4 protection, pinned by `TestAssertJSONSchemaSubset_Tolerance`).

**Path accumulator:** `path string` carries through every recursion call (`$`, `$.devices`, `$.devices[0].name`) so any contract-drift error names the exact JSON path that broke.

## Tests Landed and Contract Aspects Pinned

| Test | Kind | Aspect Pinned |
|------|------|---------------|
| `TestAssertJSONSchemaSubset_Mismatch` | Walker unit | Scalar Kind mismatch must fail with path-prefixed error |
| `TestAssertJSONSchemaSubset_Additive` | Walker unit | Extra keys in `live` (not in `golden`) MUST be tolerated — forward compat |
| `TestAssertJSONSchemaSubset_MissingKey` | Walker unit | Missing golden key MUST fail with path-prefixed error — Phase 8 D-12 enforcement |
| `TestAssertJSONSchemaSubset_Tolerance` | Walker unit | Walker is VALUE-BLIND — only Kind matters; values may drift (Pitfall 4) |
| `TestGoldenReplay_GetEndpointHealth` | Replay | `pkg/gpumon/grpc.go` GetEndpointHealth response shape preserved against `testdata/golden/grpc_GetEndpointHealth.json` |
| `TestGoldenReplay_QueryCapacity` | Replay | `pkg/gpumon/grpc.go` QueryCapacity response shape preserved against `testdata/golden/grpc_QueryCapacity.json` |

## Coverage Delta

**Darwin (dev sanity):** `go vet ./pkg/gpumon/...` exits 0; `GOOS=linux go vet ./pkg/gpumon/...` exits 0; `GOOS=linux go test -c -o /dev/null ./pkg/gpumon/` exits 0. The `//go:build linux` build tag means the new tests do not execute on Darwin — they are gated to the AWS sweep per CONTEXT.md D-02.

**Linux (Plan 09-07 AWS sweep, pending):** All six tests (4 walker unit + 2 replay) execute under `go test -race -run 'TestGoldenReplay_|TestAssertJSONSchemaSubset_' -count=1 ./pkg/gpumon/...`. Pre-commit pkg/gpumon Linux coverage will rise — the new tests exercise `grpcServerImpl.GetEndpointHealth` and `grpcServerImpl.QueryCapacity` happy paths end-to-end against real JSON marshalling. The Linux coverage number is canonical per D-15.

## Files Created/Modified

- `pkg/gpumon/golden_replay_test.go` (NEW, 200 LOC, `//go:build linux`) — the entire deliverable.
- `.planning/phases/09-test-suite-narrowed/09-06-SUMMARY.md` (NEW, this file).

`git diff HEAD~1 HEAD --name-only` returns exactly 2 paths — single atomic commit per D-11.

## Phase 8 D-12 Invariant Proof

`git diff HEAD~1 HEAD -- pkg/gpumon/grpc.go pkg/gpumon/golden_test.go testdata/golden/` returns empty. The gRPC schema contract is now PINNED, not REDEFINED. Any future PR that touches `pkg/gpumon/grpc.go` and drops a key, renames a field, or changes a JSON Kind will fail at Plan 09-07's AWS sweep — the replay tests are now the enforcement gate.

## Decisions Made

- **Inline single-file layout.** Walker, walker unit tests, and replay tests all live in `pkg/gpumon/golden_replay_test.go` behind `//go:build linux`. The PATTERNS.md optional Darwin-runnable split (golden_replay_helpers.go) was rejected for simplicity per the plan's recommendation; Darwin still vets the file, Linux runs the tests at AWS-sweep time.
- **Walker is VALUE-BLIND by contract.** `TestAssertJSONSchemaSubset_Tolerance` is the load-bearing regression gate against accidental value-comparison "improvements".
- **Walker is ADDITIVE-TOLERANT.** `TestAssertJSONSchemaSubset_Additive` pins the forward-compat semantics — pkg/gpumon/grpc.go can grow new fields without contract churn.

## Deviations from Plan

None — plan executed exactly as written. Walker matches PATTERNS.md §"Schema walker (NEW helper, ~30 LOC)" near-verbatim with the path accumulator. The four walker unit tests + two replay tests are implemented as the plan's `<behavior>` dictated. Single atomic commit per D-11. No edits to `pkg/gpumon/grpc.go`, `pkg/gpumon/golden_test.go`, or `testdata/golden/*.json` (Phase 8 D-12 boundary respected).

## Issues Encountered

None.

## Next Phase Readiness

Plan 09-07 begins with TEST-07 race audit + coverage gate + phase close. The Phase 9 AWS sweep gate is now armed with six new Linux-only tests (4 walker unit + 2 replay) that pin the gRPC contract. Pre-conditions for Plan 09-07:

- All 09-01..06 commits land on the worktree-agent branch and merge cleanly to the phase branch.
- Plan 09-07 inherits the full Phase 9 unit-test surface and the schema replay gate.
- D-16 `make test-coverage` target enforces the 60% per-category gate; `pkg/gpumon` (export category) is now exercised by the replay tests on top of existing golden_test, plugin_health_test, kernel_metrics_test, etc.

---
*Phase: 09-test-suite-narrowed*
*Plan: 06 — TEST-05 gRPC golden-fixture schema-only replay*
*Completed: 2026-05-16*
