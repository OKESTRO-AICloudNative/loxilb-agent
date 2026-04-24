---
phase: 02-critical-bug-fixes
plan: 05
type: execute
wave: 2
depends_on: [00, 01]
files_modified:
  - pkg/commonmon/collectors.go
autonomous: false
requirements: [BUG-05]
tags: [bugfix, concurrency, mutex, refactor]

must_haves:
  truths:
    - "BUG-05 audit decision is explicit and documented in the commit body: either (a) D-21 fix applied via rttHistogramTable helper, OR (b) D-22 nil-fix with audit evidence"
    - "If D-21 path: c.rttHistogram field is gone from NetworkCollector; replaced by c.rttTable *rttHistogramTable; all three call sites (processRTTUpdate, processConnClosed, GetRTTStats) route through the new table's methods; c.mu no longer wraps rttHistogram access"
    - "If D-22 path: no code change; commit message documents trace evidence ruling out deadlock"
    - "go test -race ./... passes (race detector catches any regression either way)"
    - "processRTTUpdate behavior unchanged externally — same RTT stats update effect observable through GetRTTStats"
  artifacts:
    - path: "pkg/commonmon/collectors.go"
      provides: "BUG-05 audit outcome applied — either helper-struct refactor (D-21) or unchanged (D-22)"
      contains: "rttTable OR audit-note comment referencing BUG-05"
  key_links:
    - from: "D-21 path: NetworkCollector struct"
      to: "rttHistogramTable helper struct"
      via: "field `rttTable *rttHistogramTable`"
      pattern: "rttTable\\s+\\*rttHistogramTable"
    - from: "D-21 path: processRTTUpdate method"
      to: "rttHistogramTable.Update method"
      via: "c.rttTable.Update(key, rttUs, varUs)"
      pattern: "c\\.rttTable\\.Update"
---

<objective>
Fix BUG-05 OR close as non-issue per explicit audit decision.

**Planner default: D-22 nil-fix path.** Per RESEARCH §BUG-05 Audit the only plausible deadlock (`UpdateMetricsFromBPFMaps` holds `c.mu` across `readStatsMap` → `connTracker.mu`) is not exploitable from any code path today because `connTracker`'s methods never re-enter `c.mu`. Circular wait is structurally impossible.

**Tech-lead flip decision at the checkpoint:** Approve D-22 (no code change, audit doc in commit body) OR flip to D-21 (apply `rttHistogramTable` helper refactor). The D-21 path has defensive value (lock-scope hygiene + RTT-vs-conn-lifecycle contention split) but is not strictly required.

Purpose: Either eliminate a brittle lock-shape (D-21) or formally close a reported risk that isn't real (D-22). Both outcomes are Phase 2 closures for BUG-05.
Output (D-22 — default): 0 production changes; commit message captures audit evidence: `docs(net): close BUG-05 as non-issue after audit`.
Output (D-21 — if flipped): `pkg/commonmon/collectors.go` refactored; commit: `fix(net): shrink rttHistogram lock scope (BUG-05)`.
</objective>

<execution_context>
@$HOME/.claude/get-shit-done/workflows/execute-plan.md
@$HOME/.claude/get-shit-done/templates/summary.md
</execution_context>

<context>
@.planning/phases/02-critical-bug-fixes/02-CONTEXT.md
@.planning/phases/02-critical-bug-fixes/02-RESEARCH.md
@.planning/phases/02-critical-bug-fixes/02-PATTERNS.md

<interfaces>
<!-- Audit target sites (VERIFIED RESEARCH §BUG-05) -->
From pkg/commonmon/collectors.go:
```
Line 67-68: SetBPFMapFDs — c.mu.Lock + 2-field write + Unlock, no outbound calls
Line 75-76: UpdateMetricsFromBPFMaps — c.mu.Lock + readStatsMap + readConnTrackerMap + Unlock (held across helper calls)
Line 344-380: processRTTUpdate — connTracker.UpdateRTT/UpdateCongestion BEFORE c.mu.Lock; c.mu scope = rttHistogram mutation only
Line 442-445: processConnEstablished — connTracker.GetOrCreate BEFORE c.mu.Lock; c.mu scope = activeConns/metrics
Line 470-474: processConnClosed — c.mu.Lock + activeConns/rttHistogram deletes + Unlock
Line 485-487: GetRTTStats — c.mu.RLock + return rttHistogram[connKey] + RUnlock
Line 492-494: GetActiveConnections — c.mu.RLock + return activeConns + RUnlock
```

From pkg/commonmon/connection_tracker.go:
```
Lines 107-249: Every public method takes `t.mu.Lock()`; no callbacks into anything outside itself.
```

<!-- D-21 REFACTOR SHAPE (if flipped) -->
```go
type rttHistogramTable struct {
    mu   sync.Mutex
    data map[string]*RTTStats
}
func newRTTHistogramTable() *rttHistogramTable
func (t *rttHistogramTable) Update(key string, rttUs, varUs uint32)
func (t *rttHistogramTable) Delete(key string)
func (t *rttHistogramTable) Get(key string) *RTTStats
```
</interfaces>
</context>

<tasks>

<task type="checkpoint:decision" gate="blocking">
  <name>Task 1: Tech-lead decision — D-22 (default) or D-21 flip</name>
  <decision>Apply BUG-05 fix path D-21 (code refactor) or D-22 (nil-fix with audit doc)?</decision>
  <context>
RESEARCH §BUG-05 Lock-Path Audit concludes:

- **No live deadlock.** `processRTTUpdate` releases `connTracker.mu` (implicitly, via short-lived `UpdateRTT`/`UpdateCongestion` calls) before taking `c.mu`. `connTracker`'s public methods never call back into anything that takes `c.mu`. Circular wait between `c.mu` and `connTracker.mu` is structurally impossible in the code as it stands.
- **Brittle lock shape.** `UpdateMetricsFromBPFMaps` (line 75-76) holds `c.mu` across helper calls that reach `connTracker`. No deadlock today, but any future edit adding another `connTracker` call path in a different goroutine could surface one.
- **Contention.** `c.mu` protects `rttHistogram`, `activeConns`, and delta counters. Splitting `rttHistogram` into its own mutex halves update contention between RTT updates and connection lifecycle events.

Tech lead's call — based on "is defensive value worth code churn?"
  </context>
  <options>
    <option id="option-a">
      <name>D-22: Nil-fix — close BUG-05 with no code change</name>
      <pros>
        - Zero diff. Zero regression risk.
        - Honest: no live deadlock demonstrable; fabricating a code change for a non-bug pollutes blame/diff archaeology.
        - Matches D-22 explicit permission.
      </pros>
      <cons>
        - Leaves lock-scope hygiene concern (UpdateMetricsFromBPFMaps holding c.mu across helpers) for a future phase.
        - Leaves RTT-vs-conn-lifecycle contention unsplit.
      </cons>
    </option>
    <option id="option-b">
      <name>D-21: Refactor — extract rttHistogramTable helper struct</name>
      <pros>
        - Removes one source of lock contention between RTT and conn-lifecycle events.
        - Shrinks c.mu's surface → easier to reason about future locking changes.
        - Matches D-21 explicit fix path.
      </pros>
      <cons>
        - Touches production code for a non-bug.
        - Adds ~50 lines of boilerplate (helper struct + 3 methods).
        - Test coverage on RTT tracking is thin; regression risk non-zero if the rewrite is subtle.
      </cons>
    </option>
  </options>
  <resume-signal>Select: option-a (D-22 nil-fix — default) or option-b (D-21 refactor — flip). Record decision in commit body.</resume-signal>
</task>

<task type="auto" tdd="false">
  <name>Task 2a: Execute D-22 path — audit commit only, no code change (IF option-a selected in Task 1)</name>
  <files>pkg/commonmon/collectors.go</files>
  <read_first>
    - pkg/commonmon/collectors.go (lines 344-380 — confirm processRTTUpdate shape matches RESEARCH audit)
    - pkg/commonmon/connection_tracker.go (lines 107-249 — confirm no callbacks into NetworkCollector)
    - .planning/phases/02-critical-bug-fixes/02-RESEARCH.md §BUG-05 Lock-Path Audit
  </read_first>
  <action>
(Execute ONLY if Task 1 decision was option-a.)

Do NOT change any source file. The outcome is:
1. Stage a commit with NO file changes in `pkg/commonmon/collectors.go` or any other source file.
2. Commit message body MUST include the audit trace inline:

```
docs(net): close BUG-05 as non-issue after audit

Audit of pkg/commonmon/collectors.go shows no live deadlock in
processRTTUpdate or any c.mu site:

- processRTTUpdate (line 344) calls connTracker.UpdateRTT and
  connTracker.UpdateCongestion BEFORE taking c.mu.Lock (line 359).
  connTracker.mu is released (via defer Unlock inside those methods)
  before c.mu is acquired. No nested lock.

- connTracker public methods (connection_tracker.go:107-249) never
  call back into anything that takes c.mu. connTracker.mu is a leaf
  lock in the dependency graph.

- UpdateMetricsFromBPFMaps (line 75-76) DOES hold c.mu across
  readStatsMap / readConnTrackerMap, which in turn touch connTracker.
  This would be a problem if any other code path took connTracker.mu
  first and then tried to take c.mu — but no such path exists today.

- Lock ordering is therefore unambiguous: c.mu can be held first,
  connTracker.mu second (UpdateMetricsFromBPFMaps flow), OR
  connTracker.mu held first, c.mu second (process* flow). The two
  paths are serialized through connTracker.mu release, eliminating
  circular wait.

No code change in Phase 2. Brittleness concern is noted for Phase 3/4
revisit if further goroutine work is added. Decision recorded per D-22.

Closes BUG-05.
```

Verification: `git log -1 --format=%B` should contain the audit text. `go test -race ./...` must pass (a nil change cannot regress anything, but we run the race detector as a final sanity check).

The commit IS the artifact for this path — the plan's `files_modified` frontmatter entry is informational (listing the file the audit pertains to), not a literal edit.
  </action>
  <acceptance_criteria>
    - Running `git diff --stat HEAD~1 HEAD -- pkg/commonmon/` shows zero line changes (commit has no code diff)
    - `git log -1 --format=%B | grep -c 'Closes BUG-05'` equals 1
    - `git log -1 --format=%B | grep -c 'no live deadlock'` equals 1
    - `go test -race ./...` exit 0
    - `make build` exit 0
    - `GOOS=darwin go vet ./...` exit 0
  </acceptance_criteria>
  <verify>
    <automated>make build && GOOS=darwin go vet ./... && go test -race ./... && git log -1 --format=%B | grep -q 'Closes BUG-05'</automated>
  </verify>
  <done>Audit commit exists. BUG-05 is closed with documented evidence. No source change applied.</done>
</task>

<task type="auto" tdd="true">
  <name>Task 2b: Execute D-21 path — extract rttHistogramTable helper (IF option-b selected in Task 1)</name>
  <files>pkg/commonmon/collectors.go</files>
  <read_first>
    - pkg/commonmon/collectors.go (lines 29-50 struct; 53-63 constructor; 344-380 processRTTUpdate; 470-474 processConnClosed; 485-487 GetRTTStats)
    - pkg/commonmon/connection_tracker.go (lines 107-249 — in-package mutex-owning-struct idiom to mirror)
    - .planning/phases/02-critical-bug-fixes/02-PATTERNS.md §`pkg/commonmon/collectors.go (MOD — BUG-01 + BUG-05)` BUG-05 helper-struct pattern
    - .planning/phases/02-critical-bug-fixes/02-RESEARCH.md §BUG-05 Lock-Path Audit + Code Examples → BUG-05 rttHistogramTable
    - .planning/phases/02-critical-bug-fixes/02-RESEARCH.md §Pitfall 6 (stale c.rttHistogram references)
  </read_first>
  <behavior>
    - Before: `c.rttHistogram map[string]*RTTStats` protected by `c.mu` (along with other fields). Three call sites access it under Lock/RLock.
    - After: `c.rttHistogram` field is REMOVED. Replaced by `c.rttTable *rttHistogramTable` — the helper owns its own `sync.Mutex`. Three call sites route through `c.rttTable.Update / Delete / Get`. `c.mu` is no longer touched for RTT data.
    - External behavior: `GetRTTStats` still returns the same thing; `processRTTUpdate` still updates; `processConnClosed` still deletes. Observable-behavior-equivalent.
  </behavior>
  <action>
(Execute ONLY if Task 1 decision was option-b.)

**Step 1: Add the helper struct.** Anywhere in `pkg/commonmon/collectors.go` (convention: near top, below `NetworkCollector` struct definition), add:

```go
// rttHistogramTable is a mutex-owning container for per-connection RTT stats.
// Introduced in Phase 2 BUG-05 D-21 to shrink NetworkCollector.mu's surface.
// Parallels the in-package pattern from connection_tracker.go where each
// container owns its own sync.Mutex and every public method locks it first.
type rttHistogramTable struct {
    mu   sync.Mutex
    data map[string]*RTTStats
}

func newRTTHistogramTable() *rttHistogramTable {
    return &rttHistogramTable{data: make(map[string]*RTTStats)}
}

func (t *rttHistogramTable) Update(key string, rttUs, varUs uint32) {
    t.mu.Lock()
    defer t.mu.Unlock()
    if t.data[key] == nil {
        t.data[key] = &RTTStats{}
    }
    t.data[key].UpdateRTT(rttUs, varUs)
}

func (t *rttHistogramTable) Delete(key string) {
    t.mu.Lock()
    defer t.mu.Unlock()
    delete(t.data, key)
}

func (t *rttHistogramTable) Get(key string) *RTTStats {
    t.mu.Lock()
    defer t.mu.Unlock()
    return t.data[key]
}
```

**Note on `RTTStats.UpdateRTT` signature:** verify it exists with signature `UpdateRTT(rttUs, varUs uint32)` (reading RTTStats type in this file or connection_tracker.go). If the actual signature differs, adapt the `Update` method body accordingly. Keep the SAME semantic outcome.

**Step 2: Replace struct field.** In `NetworkCollector` struct (lines 29-50), remove `rttHistogram map[string]*RTTStats` entirely. Add `rttTable *rttHistogramTable` in its place. BUG-01 plan already added `numCPUs int` — leave that alone.

**Step 3: Update constructor.** In `NewNetworkCollector` (post BUG-01), remove `rttHistogram: make(map[string]*RTTStats),`. Add `rttTable: newRTTHistogramTable(),`.

**Step 4: Rewrite processRTTUpdate call site (lines ~359-364).** Current pattern (before rewrite) takes `c.mu.Lock`, touches `c.rttHistogram[...]`, `Unlock`. Replace with a single line:

```go
// OLD:
//   c.mu.Lock()
//   if c.rttHistogram[connKey.String()] == nil {
//       c.rttHistogram[connKey.String()] = &RTTStats{}
//   }
//   c.rttHistogram[connKey.String()].UpdateRTT(evt.RTTUs, evt.RTTVarUs)
//   c.mu.Unlock()

// NEW:
c.rttTable.Update(connKey.String(), evt.RTTUs, evt.RTTVarUs)
```

**Step 5: Rewrite processConnClosed call site (line ~472).** Currently contains `delete(c.rttHistogram, connKey.String())` inside a `c.mu.Lock/Unlock` block. Move the delete OUT of the c.mu block and route through the table:

```go
// OLD (inside the c.mu.Lock block):
//   delete(c.rttHistogram, connKey.String())

// NEW (call before or after the c.mu block, outside):
c.rttTable.Delete(connKey.String())
```

Be careful to leave the OTHER deletes inside the c.mu block untouched (e.g., `delete(c.activeConns, ...)` — activeConns stays on c.mu).

**Step 6: Rewrite GetRTTStats (lines 485-487).** Currently `c.mu.RLock + return c.rttHistogram[connKey] + RUnlock`. Replace with:

```go
func (c *NetworkCollector) GetRTTStats(connKey string) *RTTStats {
    return c.rttTable.Get(connKey)
}
```

No more `c.mu` touch here.

**Step 7: Grep for any residual `c.rttHistogram` reference.** Per RESEARCH Pitfall 6:
```
grep -n 'c\.rttHistogram' pkg/commonmon/collectors.go
```
Expected: zero hits after the rewrite. Any residual hit is a missed call site — fix before commit.

**Step 8: Run `goimports -w pkg/commonmon/collectors.go` and `make build && GOOS=darwin go vet ./... && go test -race ./...`** — all three must stay green.

**Tests:** No new test file required (per D-23: "BUG-05 uses existing `go test -race` coverage of `processRTTUpdate` if tests touch it; no new race test is required in Phase 2"). The existing `go test -race ./pkg/commonmon/...` suite catches regressions.
  </action>
  <acceptance_criteria>
    - `! grep -n 'c\.rttHistogram' pkg/commonmon/collectors.go` (Pitfall 6 — no residuals)
    - `grep -c 'type rttHistogramTable struct' pkg/commonmon/collectors.go` equals 1
    - `grep -c 'func newRTTHistogramTable' pkg/commonmon/collectors.go` equals 1
    - `grep -c 'func (t \*rttHistogramTable) Update' pkg/commonmon/collectors.go` equals 1
    - `grep -c 'func (t \*rttHistogramTable) Delete' pkg/commonmon/collectors.go` equals 1
    - `grep -c 'func (t \*rttHistogramTable) Get' pkg/commonmon/collectors.go` equals 1
    - `grep -c 'rttTable\s*\*rttHistogramTable' pkg/commonmon/collectors.go` equals 1 (field)
    - `grep -c 'rttTable: newRTTHistogramTable' pkg/commonmon/collectors.go` equals 1 (constructor wiring)
    - `grep -c 'c\.rttTable\.Update' pkg/commonmon/collectors.go` equals 1
    - `grep -c 'c\.rttTable\.Delete' pkg/commonmon/collectors.go` equals 1
    - `grep -c 'c\.rttTable\.Get' pkg/commonmon/collectors.go` equals 1
    - `make build` exit 0
    - `GOOS=darwin go vet ./...` exit 0
    - `go test -race ./pkg/commonmon/...` exit 0
    - `go test -race ./...` exit 0 (global regression)
  </acceptance_criteria>
  <verify>
    <automated>make build && GOOS=darwin go vet ./... && go test -race ./... && ! grep -q 'c\.rttHistogram' pkg/commonmon/collectors.go && grep -c 'c\.rttTable' pkg/commonmon/collectors.go | awk '{exit ($1 >= 3) ? 0 : 1}'</automated>
  </verify>
  <done>rttHistogramTable helper owns its mutex; c.mu no longer wraps rttHistogram access; three call sites rewired; global race-test suite green.</done>
</task>

</tasks>

<threat_model>
## Trust Boundaries

BUG-05 is a pure-concurrency fix (or non-fix). No external interfaces are exposed or modified. No input crosses any trust boundary.

## STRIDE Threat Register

| Threat ID | Category | Component | Disposition | Mitigation Plan |
|-----------|----------|-----------|-------------|-----------------|
| T-02-05-01 | Denial of Service | deadlock between c.mu and connTracker.mu | mitigate (D-21) or accept (D-22) | D-21 eliminates shared field; D-22 documents the audit evidence. Go race detector catches runtime violations in CI. |
| T-02-05-02 | Tampering | concurrent map write panic if new code path skips the table helper | mitigate (D-21 only) | rttHistogramTable methods are the sole access surface; field is package-private. Future edits must go through `Update/Delete/Get`. |
| T-02-05-03 | Denial of Service | contention between RTT updates and conn lifecycle events | mitigate (D-21) or accept (D-22) | D-21 splits the locks; D-22 leaves shared contention — acceptable under current load. |
</threat_model>

<verification>
After Task 1 checkpoint + Task 2 (a OR b) executes:
- `make build && GOOS=darwin go vet ./... && go test -race ./...` all green
- If D-21: no residual `c.rttHistogram` grep hits
- If D-22: git log commit message includes audit evidence block
- `go test -run TestGoldenFixtures ./pkg/gpumon/...` — PASS (no schema change)
</verification>

<success_criteria>
- Either option-a (D-22) or option-b (D-21) is executed — planner does not default without the checkpoint.
- Commit message clearly records which path and why.
- No race condition introduced; `go test -race ./...` remains green.
- Phase 2 SUCC-05 unaffected (this is a different SUCC tier).
</success_criteria>

<output>
After completion, create `.planning/phases/02-critical-bug-fixes/02-05-SUMMARY.md` capturing:
- The checkpoint decision (D-21 or D-22)
- Rationale reference (RESEARCH §BUG-05 Audit section)
- Commit SHA + message excerpt (audit block OR refactor diff)
- If D-21: diff of the three call-site rewrites
- Pointer forward to BUG-06 (next plan) — no further action on BUG-05 until Phase 9 regression tests
</output>
