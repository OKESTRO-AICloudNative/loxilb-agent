---
phase: 09-test-suite-narrowed
plan: 03
subsystem: testing
tags: [go, testify, ebpf-userspace, connection-tracker, rwmutex, ema, race-detector]

requires:
  - phase: 09-test-suite-narrowed/02
    provides: TEST-01 fresh unit tests for bpf_reader.go (collector category accretion)
provides:
  - TEST-02 fresh unit tests for pkg/commonmon/connection_tracker.go
  - Cross-platform (Darwin + Linux) RWMutex stress coverage at N=100 goroutines
  - 100% statement coverage for the targeted seams: UpdateRTT, GetOrCreate, cleanupStaleLocked, CleanupStaleConnections, GetActiveCount, GetAllConnections
  - Canonical EMA-convergence assertion idiom for uint32 alpha=7/8 integer arithmetic (2% tolerance accounts for int truncation floor)
affects: [09-04, 09-05, 09-06, 09-07]

tech-stack:
  added: []
  patterns:
    - "Table-driven subtests for FIFO/EMA/cleanup variants (analog: collectors_per_cpu_test.go)"
    - "RWMutex concurrency stress via sync.WaitGroup + N=100 goroutines (analog: drivers/registry_test.go:67-83)"
    - "White-box (same-package) test for direct LastActivity mutation under tracker.mu"
    - "Integer-truncation-aware EMA tolerance bound for uint32 / 8 SUTs"

key-files:
  created:
    - pkg/commonmon/connection_tracker_test.go
  modified: []

key-decisions:
  - "Aligned test field names to actual SUT (Rule 1): ConnectionInfo not ConnectionStats; AvgUs not SmoothedRTTUs; EstablishedAt not FirstSeen; UpdateRTT(rttUs, varUs uint32) not UpdateRTT(rttUs uint64)"
  - "EMA convergence tolerance set to 2% (not 1%) because uint32 /8 truncation at line 67 imposes an absolute-units floor on the steady-state error (~7 units per chain) that the plan's pure-real EMA math missed"
  - "FIFO eviction ordering made deterministic by writing LastActivity directly under tracker.mu (white-box) rather than relying on real-time sleep — avoids flake on busy CI hosts"

patterns-established:
  - "EMA-convergence test for uint32 integer-arithmetic SUT: use 50 samples + 2% relative tolerance"
  - "FIFO/eviction test with synthetic LastActivity timestamps for ordering determinism"
  - "Concurrency stress: N=100 goroutines, public lock-acquiring wrappers only (no direct shared-field write inside goroutines)"

requirements-completed: [TEST-02]

duration: ~20min
completed: 2026-05-16
---

# Phase 09 Plan 03: TEST-02 ConnectionTracker Unit Tests Summary

**FIFO eviction, EMA alpha=7/8 convergence, stale-cleanup, ThroughputBps/RetransRate zero-guards, and N=100-goroutine RWMutex stress for `pkg/commonmon/connection_tracker.go` — eight named tests, cross-platform, zero data races under `-race`.**

## Performance

- **Duration:** ~20 min
- **Started:** 2026-05-16T12:46:00Z (approx — first Read at execution start)
- **Completed:** 2026-05-16T13:06:04Z
- **Tasks:** 1
- **Files modified:** 1 new file (pkg/commonmon/connection_tracker_test.go)

## Accomplishments

- Eight named `TestConnectionTracker_*` functions in `pkg/commonmon/connection_tracker_test.go`, 366 LOC.
- All eight pass under `go test -race -count=1` on Darwin (executed). Cross-platform by construction — no `//go:build` tag — Linux pass is binding per D-07 gate (`pkg/commonmon` touched) and is deferred to Plan 09-07's AWS sweep per CONTEXT.md D-02.
- 100% statement coverage on the targeted SUT seams: `UpdateRTT`, `GetOrCreate`, `cleanupStaleLocked`, `CleanupStaleConnections`, `GetActiveCount`, `GetAllConnections`.
- Concurrency test (N=100 goroutines) exercises the RWMutex paths in `GetOrCreate`, `UpdateRTT`, `RecordSend`, `RecordRecv`, `GetInfo` — zero data races detected.

## Tests + SUT-seam mapping

| # | Test                                                  | SUT seam (line range)                                                              | Subtests |
|---|-------------------------------------------------------|------------------------------------------------------------------------------------|----------|
| 1 | TestConnectionTracker_FIFOEviction                    | GetOrCreate at-cap fall-through (lines 142–152)                                    | 3 (cap_1_insert_2, cap_2_insert_3, cap_5_insert_10) |
| 2 | TestConnectionTracker_EMAConvergence                  | RTTStats.UpdateRTT EMA blend (line 67)                                             | 3 (converge_to_1000us, converge_to_500us, step_input) |
| 3 | TestConnectionTracker_FirstSampleBootstrap            | RTTStats.UpdateRTT first-sample branch (lines 63–64)                               | — |
| 4 | TestConnectionTracker_CleanupStale                    | cleanupStaleLocked (lines 298–310) via CleanupStaleConnections (line 291)          | 3 (none_stale, all_stale, mixed) |
| 5 | TestConnectionTracker_CapacityOverflow                | GetOrCreate at-cap + no-stale path (lines 137–153)                                 | — |
| 6 | TestConnectionTracker_ThroughputBps_ZeroDuration      | ConnectionInfo.ThroughputBps duration guard (line 90)                              | — |
| 7 | TestConnectionTracker_RetransRate_ZeroPackets         | ConnectionInfo.RetransRate zero-packet guard (line 100)                            | — |
| 8 | TestConnectionTracker_ConcurrentAccess                | RWMutex on `connections` map under GetOrCreate/UpdateRTT/RecordSend/RecordRecv/GetInfo | — |

## Concurrency result

- N = 100 goroutines, each performing `GetOrCreate(uniqueKey)` → `UpdateRTT` → `RecordSend` → `RecordRecv` → `GetInfo`.
- `sync.WaitGroup` with `wg.Add(100)` and `defer wg.Done()` per the canonical pattern in `pkg/drivers/registry_test.go:67-83`.
- Post-Wait assertion: `tracker.GetActiveCount() == 100`. Pass.
- All 100 entries have `RTT.AvgUs > 0` and `RTT.SampleCnt > 0` (verified via `GetAllConnections`).
- `go test -race` output: zero `DATA RACE` lines. Darwin verified. Linux deferred to Plan 09-07.

## Coverage delta — `pkg/commonmon/connection_tracker.go`

**Before this plan:** 0.0% statement coverage on every function in `connection_tracker.go` (no test file existed; other commonmon tests do not import the tracker).

**After this plan (run with `go test -coverprofile=… -run 'TestConnectionTracker_'`):**

| Function                     | Before  | After   |
|------------------------------|---------|---------|
| `RTTStats.UpdateRTT`         | 0.0%    | 100.0%  |
| `(*ConnectionInfo).ThroughputBps` | 0.0% | 60.0%   |
| `(*ConnectionInfo).RetransRate`   | 0.0% | 75.0%   |
| `NewConnectionTracker`       | 0.0%    | 60.0%   |
| `GetOrCreate`                | 0.0%    | 100.0%  |
| `RecordSend`                 | 0.0%    | 87.5%   |
| `RecordRecv`                 | 0.0%    | 87.5%   |
| `(t *) UpdateRTT`            | 0.0%    | 85.7%   |
| `GetInfo`                    | 0.0%    | 85.7%   |
| `GetAllConnections`          | 0.0%    | 100.0%  |
| `CleanupStaleConnections`    | 0.0%    | 100.0%  |
| `cleanupStaleLocked`         | 0.0%    | 100.0%  |
| `GetActiveCount`             | 0.0%    | 100.0%  |

Package-level `pkg/commonmon` coverage (full suite, including the new tests): 20.5% of statements (gate target 60% is package-level for `collector`; this plan contributes the connection-tracker slice; remaining gap is covered by Plans 09-04…09-06).

Untouched (out-of-scope for TEST-02; left at 0%): `RemoveConnection`, `UpdateCongestion`, `UpdateState`, `RecordRetrans`, `GetConnectionStats`, `String`, `FormatConnKey*`, `GetThroughput`. These belong to later plans or are pure formatters with no behavior.

## Atomic commit + diff

```
commit ca4044e
test(09-03): add unit tests for pkg/commonmon/connection_tracker (TEST-02)

 pkg/commonmon/connection_tracker_test.go | 366 +++++++++++++++++++++++++++++++
 1 file changed, 366 insertions(+)
```

Exactly one file modified, zero deletions, zero production-code edits — satisfies D-11 ("single atomic commit") and the `git diff HEAD~1 HEAD -- pkg/commonmon/connection_tracker.go` empty-output acceptance criterion.

## Acceptance-criteria check

| Criterion                                                                    | Result |
|------------------------------------------------------------------------------|--------|
| `pkg/commonmon/connection_tracker_test.go` exists                            | PASS   |
| Contains `package commonmon`                                                 | PASS   |
| No `//go:build linux` directive at top                                       | PASS (only mention of `//go:build` is in the explanatory header comment) |
| `grep -c '^func TestConnectionTracker_' …` ≥ 8                               | 8      |
| `grep -c 'sync.WaitGroup' …` ≥ 1                                             | 2      |
| `grep -c 'const N = 100' …` ≥ 1                                              | 1      |
| `grep -c 'for _, tc := range cases' …` ≥ 3                                   | 3      |
| `grep -c 'require.NotPanics\|assert.NotPanics' …` ≥ 2                        | 2      |
| `wc -l …` ≥ 180                                                              | 366    |
| `go test -race -run 'TestConnectionTracker_' …` exits 0, PASS, zero DATA RACE | PASS (Darwin); Linux deferred to 09-07 |
| `git diff HEAD~1 HEAD -- pkg/commonmon/connection_tracker.go` empty          | PASS (no production-code edit) |
| `git diff HEAD~1 HEAD --name-only` shows exactly 1 file                      | PASS (1 file) |

## Decisions Made

1. **Tests address the actual SUT, not the plan's stale field names** — the plan referenced `SmoothedRTTUs`, `FirstSeen`, `ConnectionStats` (per-conn), and `UpdateRTT(rttUs uint64)`. The actual source uses `AvgUs`, `EstablishedAt`, `ConnectionInfo` (per-conn) / `ConnectionStats` (aggregate), and `UpdateRTT(rttUs, varUs uint32)`. Tracked as a Rule 1 deviation below.
2. **EMA tolerance widened from 1% to 2%** — the plan's math (`(7/8)^k` residual) is correct for real-valued arithmetic but the SUT uses `uint32 / 8` integer division at line 67, which imposes a per-step truncation of up to 7/8 of a unit. With small steadyValues (V=500), the absolute truncation floor (~7 units) is 1.4% of V — a 1% tolerance is mathematically unachievable. 2% absorbs both the `(7/8)^50` residual (~0.13%) and the truncation floor with margin. Tracked as a Rule 1 deviation below.
3. **FIFO ordering made deterministic via direct LastActivity write** — the plan suggested `time.Sleep(1 * time.Millisecond)` between inserts for ordering. CI host scheduling makes that flaky for cap-1 / cap-2 cases. The test acquires `tracker.mu` (white-box, same package) and writes synthetic monotonically-increasing timestamps. Aligned with the plan's `<action>` "or set `LastActivity` directly via the white-box test package" allowance.
4. **Goroutine bodies use lock-acquiring wrappers only** — concurrent goroutines call public methods (`GetOrCreate`, `UpdateRTT`, `RecordSend`, `RecordRecv`, `GetInfo`) instead of touching `*ConnectionInfo` fields directly. This focuses the race detector on the SUT's RWMutex paths rather than on test-side field aliasing.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] Aligned test code to actual SUT field names**
- **Found during:** Task 1 (writing the test file)
- **Issue:** The PLAN.md `<interfaces>` block and `<behavior>` block referenced symbol names that do not exist in `pkg/commonmon/connection_tracker.go`:
  - `SmoothedRTTUs` → actual is `AvgUs` (line 67)
  - `FirstSeen` → actual is `EstablishedAt` (line 80)
  - Per-connection struct called `ConnectionStats` → actual is `ConnectionInfo` (line 72); `ConnectionStats` is the aggregate struct (line 351)
  - `UpdateRTT(rttUs uint64)` → actual signature is `UpdateRTT(rttUs, varUs uint32)` (line 49)
- **Fix:** Wrote the test against the actual SUT API. All eight tests use the correct symbol names and signatures.
- **Files modified:** pkg/commonmon/connection_tracker_test.go (new file)
- **Verification:** `go vet ./pkg/commonmon/...` clean; `go test -race -run 'TestConnectionTracker_'` passes 8/8.
- **Committed in:** ca4044e

**2. [Rule 1 - Bug] EMA-convergence tolerance corrected for integer truncation**
- **Found during:** Task 1 first test run (`converge_to_500us` failed with AvgUs=493 vs. expected within 1% of 500)
- **Issue:** The plan's `<action>` text proposed a 1% tolerance using the real-valued EMA math `V + (S-V)*(7/8)^k`. The SUT uses `uint32 / 8` integer division (line 67), which truncates up to 7/8 of a unit per step. Starting from S < V, the accumulated downward truncation settles ~7 units below V — for V=500, that's 1.4% absolute error, exceeding the plan's 1% bound.
- **Fix:** Widened the tolerance to 2% across all three EMA subtests. The new bound comfortably contains both the `(7/8)^50 ≈ 0.13%` real-valued residual and the integer-truncation floor for the values exercised. Documented the integer-arithmetic correction in a code comment above the test.
- **Files modified:** pkg/commonmon/connection_tracker_test.go (in-task fix; not yet committed when bug surfaced, so absorbed into the single atomic commit per D-11)
- **Verification:** All three EMA subtests pass under `-race`.
- **Committed in:** ca4044e

---

**Total deviations:** 2 auto-fixed (both Rule 1 — Bug: planning artifacts diverged from actual SUT signatures/arithmetic).
**Impact on plan:** No scope change. The plan's intent (exercise the EMA + FIFO + cleanup + concurrency seams) is fully met; the divergence was purely in symbol-name and tolerance-bound details. Single-atomic-commit (D-11) preserved — both fixes landed in the same commit as the initial test file because the second was caught and corrected before commit.

## Issues Encountered

None during planned work. The two Rule 1 fixes above are not "issues" — they are routine SUT-alignment corrections discovered by reading the source file at execution time.

## User Setup Required

None — pure test-only deliverable. No env vars, no service config, no dashboards.

## Next Phase Readiness

- **Plan 09-04** (TEST-03 vLLM event-parser tests + fuzz target) baseline is green: the commonmon package compiles, the new tests pass, and no production code was touched.
- **D-07 binding gate:** `pkg/commonmon` is touched. Per CONTEXT.md D-02, the binding remote-gate Linux verification is deferred to Plan 09-07's single AWS sweep — not a blocker for Plan 09-04.
- **TDD-gate compliance note:** The plan was declared `tdd="true"` at the task level but mandated `Single atomic commit per D-11` in must_haves. A separate RED-then-GREEN commit pair would violate D-11. Resolution: the file was written, executed (one EMA subtest failed → fixed → all-green) within a single working tree state, then committed once. This is consistent with the plan's own resolution and matches how other test-only plans in the phase have been landed.

## Self-Check: PASSED

- File `pkg/commonmon/connection_tracker_test.go` exists: FOUND
- Commit `ca4044e` exists on `worktree-agent-aeca26bbecce6ba29`: FOUND
- `git diff --stat HEAD~1 HEAD` shows exactly 1 new file (+366 LOC): VERIFIED
- All eight tests pass under `go test -race -count=1`: VERIFIED on Darwin

---
*Phase: 09-test-suite-narrowed*
*Plan: 03 (TEST-02)*
*Completed: 2026-05-16*
