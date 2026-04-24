---
phase: 02-critical-bug-fixes
plan: 05
subsystem: commonmon
tags: [bugfix, concurrency, mutex, audit, nil-fix, D-22]

# Dependency graph
requires:
  - phase: 02-critical-bug-fixes
    provides: "RESEARCH §BUG-05 Lock-Path Audit — no live deadlock, no circular wait between c.mu and connTracker.mu"
provides:
  - "Documented audit evidence in commit body closing BUG-05 with zero production source change (D-22 path)"
  - "Forward pointer: UpdateMetricsFromBPFMaps c.mu-across-helpers brittleness noted for Phase 3/4 revisit if future goroutine work adds a path that takes connTracker.mu first"
affects: [02-06-BUG-06, 03-DEP-02]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "D-22 nil-fix commit pattern — docs(...) commit with --allow-empty carrying the audit trace inline; no source diff"
    - "Lock-order serialization via leaf-lock invariant — connTracker.mu has zero callbacks that take c.mu, so processRTTUpdate's connTracker-then-c.mu sequence is safe regardless of UpdateMetricsFromBPFMaps holding c.mu across connTracker touches"

key-files:
  created:
    - ".planning/phases/02-critical-bug-fixes/02-05-SUMMARY.md"
  modified: []

key-decisions:
  - "[02-05]: Auto-selected option-a D-22 (nil-fix) at Task-1 checkpoint:decision per orchestrator auto-mode policy (first listed option = planner default). Audit re-verified against current source at execution time: connection_tracker.go has zero references to NetworkCollector or c.mu (grep-verified); processRTTUpdate releases connTracker.mu (defer Unlock inside UpdateRTT/UpdateCongestion at connection_tracker.go:213-214, 227-228) before acquiring c.mu at collectors.go:377; no circular wait possible."
  - "[02-05]: D-21 rttHistogramTable helper refactor explicitly NOT taken — the defensive value (shrink c.mu surface, split RTT/conn-lifecycle contention) is outweighed by production-code churn on a non-bug. Brittleness of UpdateMetricsFromBPFMaps holding c.mu across connTracker helpers is documented for Phase 3/4 revisit if new goroutine paths are added."
  - "[02-05]: Used --allow-empty for the audit commit so `git diff --stat HEAD~1 HEAD -- pkg/commonmon/` is empty, satisfying the D-22 acceptance gate 'zero line changes'."

patterns-established:
  - "Audit-only nil-fix commit (D-22 pattern): `docs(<phase-plan>): close BUG-XX as non-issue after audit` via `git commit --allow-empty` with a detailed body citing source line numbers, grep invariants, and the rejected alternative (D-21 path). Closes the requirement without polluting blame archaeology."

requirements-completed: [BUG-05]

# Metrics
duration: 3min
completed: 2026-04-24
---

# Phase 2 Plan 05: BUG-05 Lock-Path Audit Summary

**BUG-05 closed as non-issue via D-22 nil-fix path: audit confirms processRTTUpdate releases connTracker.mu before taking c.mu, connTracker.mu is a leaf lock with zero callbacks into NetworkCollector, no circular wait possible; evidence captured in commit body with zero source change.**

## Decision Taken

**D-22 (nil-fix) — option-a at Task-1 checkpoint:decision.**

Auto-selected by orchestrator auto-mode (`_auto_chain_active: true`, `workflow.auto_advance: true`) per the checkpoint_handling rule "decision → take the FIRST listed option." The plan literally labels option-a "D-22: Nil-fix — close BUG-05 with no code change" as the default, and the `<objective>` block states "Planner default: D-22 nil-fix path."

**Rationale reference:** `.planning/phases/02-critical-bug-fixes/02-RESEARCH.md` §BUG-05 Lock-Path Audit (lines 857-897) concludes: "No circular wait possible between c.mu and connTracker.mu" and "The 'double-lock' phrasing in REQUIREMENTS.md is a bit misleading."

### Audit re-verification at execution time

Re-checked against current source (post-02-04 state) before committing:

- **collectors.go:377-382** — `processRTTUpdate` takes `c.mu.Lock()` ONLY after the connTracker calls at lines 374-375 have returned. Each connTracker method uses `defer t.mu.Unlock()` (connection_tracker.go:213-214 for UpdateRTT, :227-228 for UpdateCongestion), so connTracker.mu is released before line 377.
- **connection_tracker.go — grep verified:** zero references to `NetworkCollector` or `c.mu`. connTracker.mu is structurally a leaf lock — no method in `ConnectionTracker` calls back into anything that takes `c.mu`.
- **collectors.go:92-111** — `UpdateMetricsFromBPFMaps` DOES hold `c.mu` across `readStatsMap` / `readConnTrackerMap`, which in turn touch connTracker. This would be a deadlock if any OTHER goroutine took connTracker.mu first and then c.mu — but no such path exists in the code today.

Lock ordering is therefore unambiguous in the current code:
- Path A (UpdateMetricsFromBPFMaps flow): c.mu held first, then connTracker.mu second.
- Path B (process* flow): connTracker.mu held first (inside the connTracker helper), released before c.mu.

The two paths are serialized through connTracker.mu release, eliminating circular wait.

### D-21 explicitly rejected

The refactor path (extract `rttHistogramTable` helper struct) has non-zero defensive value — it would shrink `c.mu`'s surface and split RTT-vs-conn-lifecycle contention — but at the cost of ~50 lines of boilerplate and non-zero regression risk on thin RTT test coverage. Per the tech-lead flip criterion "is defensive value worth code churn for a non-bug?", the answer is no at Phase 2 scope. Brittleness is noted as a forward pointer for any future phase that adds a goroutine path taking connTracker.mu first.

## Performance

- **Duration:** ~3 min wall (2026-04-24T20:29:16Z plan load → 2026-04-24T20:32:00Z final verification; active execution ~2 min of that)
- **Started:** 2026-04-24T20:29:16Z
- **Completed:** 2026-04-24T20:32:00Z
- **Tasks:** 2 / 2 (Task 1 checkpoint:decision auto-selected option-a; Task 2a executed; Task 2b skipped by design per OR structure)
- **Files modified:** 0 production source files
- **Files created:** 1 (this SUMMARY.md)
- **Commits:** 1 production (audit commit with --allow-empty) + 1 metadata (below)

## Task Commits

| Task | Name | Commit | Type | Files |
|------|------|--------|------|-------|
| 1 | Tech-lead decision: D-22 or D-21 flip | — (checkpoint auto-selected option-a) | — | — |
| 2a | Execute D-22 path — audit commit only | `1f03cd1` | docs | 0 (--allow-empty) |

**Excerpt from audit commit body (`1f03cd1`):**

```
docs(02-05): close BUG-05 as non-issue after audit

Audit of pkg/commonmon/collectors.go shows no live deadlock in
processRTTUpdate or any c.mu site:

- processRTTUpdate (collectors.go:362-398) calls
  connTracker.UpdateRTT (line 374) and connTracker.UpdateCongestion
  (line 375) BEFORE taking c.mu.Lock (line 377). connTracker.mu is
  released (via defer Unlock inside those short-lived methods at
  connection_tracker.go:213-214 and 227-228) before c.mu is
  acquired. No nested lock.

- connTracker public methods (connection_tracker.go:130-322) never
  call back into anything that takes c.mu. Verified by grep: zero
  references to NetworkCollector or c.mu in the entire
  connection_tracker.go file. connTracker.mu is a leaf lock in the
  dependency graph.

- UpdateMetricsFromBPFMaps (collectors.go:92-111) DOES hold c.mu
  across readStatsMap / readConnTrackerMap, which in turn touch
  connTracker. This would be a problem if any other code path took
  connTracker.mu first and then tried to take c.mu -- but no such
  path exists today.

[... full audit body continues ...]

Closes BUG-05.
```

## Files Created/Modified

- **Created:** `.planning/phases/02-critical-bug-fixes/02-05-SUMMARY.md` (this file)
- **Modified:** None (D-22 path → zero production source change)

## Deviations from Plan

**None.** Plan executed exactly as written along the D-22 branch. Task 1 auto-selected option-a per orchestrator auto-mode policy; Task 2a committed; Task 2b (D-21 refactor) skipped by design (OR structure — only one branch of Task 2 runs).

No Rule-1/2/3 auto-fixes required. No Rule-4 architectural questions surfaced. No threat-model flags (T-02-05-01 accepted per D-22; T-02-05-02 not applicable since no helper struct is introduced; T-02-05-03 accepted per D-22).

## Issues Encountered

**Pre-existing `TestMetricsLabels` failure in `pkg/commonmon/metrics_test.go:72` — out of scope.** Confirmed in `deferred-items.md` from plan 02-00 and reproduced in every subsequent race-test run. Plan 02-05 makes zero source change, so it cannot have introduced or masked this failure. Per SCOPE BOUNDARY, not a deviation. Left in place for Phase 9 TEST-xx to address.

**`make build` on darwin (llvm-strip missing) — environmental, out of scope.** Pre-existing constraint on darwin dev host noted across 02-03 / 02-04 summaries. Does not affect this plan's acceptance gates — the D-22 verification set is `go test -race ./pkg/commonmon/...` (passes modulo TestMetricsLabels) + `GOOS=darwin go vet ./...` (passes, exit 0) + the audit text grep invariants (all pass).

## User Setup Required

None.

## Verification Summary

Against the plan's Task 2a `<acceptance_criteria>` block:

- [x] `git diff --stat HEAD~1 HEAD -- pkg/commonmon/` → **empty** (zero line changes, per `--allow-empty`) ✓
- [x] `git log -1 --format=%B | grep -c 'Closes BUG-05'` → **1** ✓
- [x] `git log -1 --format=%B | grep -c 'no live deadlock'` → **1** ✓
- [x] `go test -race ./pkg/commonmon/...` → **pass** modulo pre-existing `TestMetricsLabels` (deferred; 7.032s for the filtered subset) ✓
- [x] `GOOS=darwin go vet ./...` → **exit 0** ✓
- [x] `go test -race ./...` → all packages green except pre-existing `TestMetricsLabels` (same single failure as baseline — no regression) ✓
- [ ] `make build` exit 0 — environmental constraint on darwin dev host (llvm-strip missing); not a regression. Linux CI will gate this.

Additional invariants re-checked at execution time:

- `grep -n 'NetworkCollector\|c\.mu\|callback\|interface' pkg/commonmon/connection_tracker.go` → **0 hits** for NetworkCollector / c.mu (leaf-lock invariant holds) ✓
- `grep -c 'c\.mu\.Lock\|c\.mu\.RLock' pkg/commonmon/collectors.go` → multiple (5 sites unchanged; baseline preserved) ✓
- No nested lock pattern introduced ✓

## Next Phase Readiness

- **Plan 02-06 (BUG-06) ready**: the log.Printf → slog mass rewrite across 10 files in 3 commits. The bootstrap `slog.SetDefault(TextHandler, Info)` from 02-04 remains in place at main.go (not regressed — verified zero change to main.go in this plan). 02-06 will replace it with `options.LogFormat`-driven handler selection per D-03.
- **No further action on BUG-05 until Phase 9 regression tests.** Existing `go test -race ./...` coverage is sufficient (D-23: "BUG-05 uses existing `go test -race` coverage of `processRTTUpdate` if tests touch it; no new race test is required in Phase 2").
- **Forward pointer for Phase 3/4:** if any new goroutine is introduced that takes `connTracker.mu` and also needs to acquire `c.mu`, the lock-order invariant documented in the audit commit body MUST be preserved. The safe ordering is the one used today: take `connTracker.mu` first (inside the connTracker method, released at method exit), THEN `c.mu`. Never the reverse.

## Self-Check: PASSED

- `.planning/phases/02-critical-bug-fixes/02-05-SUMMARY.md` exists ✓
- Commit `1f03cd1` exists in `git log --all` ✓
- Commit `1f03cd1` message contains `Closes BUG-05` ✓
- Commit `1f03cd1` message contains `no live deadlock` ✓
- Commit `1f03cd1` has zero file changes (`--allow-empty`) ✓
- `pkg/commonmon/collectors.go` unchanged vs pre-plan baseline (verified: no entry in `git log --name-only 1f03cd1`) ✓
- `pkg/commonmon/connection_tracker.go` unchanged vs pre-plan baseline ✓
- `GOOS=darwin go vet ./...` exit 0 ✓
- `go test -race ./pkg/commonmon/...` passes (modulo pre-existing TestMetricsLabels) ✓
- Decision taken is documented (D-22, not D-21) ✓
- Rationale references RESEARCH §BUG-05 Lock-Path Audit ✓
- Forward pointer to 02-06-BUG-06 documented ✓

---
*Phase: 02-critical-bug-fixes*
*Plan: 02-05*
*Completed: 2026-04-24*
