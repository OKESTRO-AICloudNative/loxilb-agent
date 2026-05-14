---
phase: 07-plugin-architecture
plan: 02
subsystem: infra
tags: [ebpf, plugin-architecture, probes, prometheus, push-model, interface]

# Dependency graph
requires:
  - phase: 03-dependency-modernization
    provides: errgroup adoption pattern (DEP-03 D-06) — probe goroutines join the parent errgroup
  - phase: 06-production-hardening
    provides: PROD-01 D-13 10s bounded shutdown — Sink.Emit ctx-cancel contract honors it
provides:
  - "pkg/probes/ package — new sibling tree to pkg/drivers/ (D-02 layout)"
  - "ProbeProvider interface (6 methods: Name, LoadProbes, AttachProbes, DetachProbes, Start, Collectors)"
  - "Sink interface — single method Emit(ctx context.Context, evt Event) error"
  - "Event struct — ProbeName + TimestampNs + PID + Data any"
  - "4 Wave-0 t.Skip test scaffolds for downstream un-gating"
affects: [07-03, 07-04, 07-09, 07-10, 07-11]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "ProbeProvider push-model contract: probe owns ringbuf goroutine, emits decoded Event to core-implemented Sink"
    - "Event.Data any downcast-by-ProbeName — core does not mandate event fields beyond ProbeName/TimestampNs/PID"
    - "Wave-0 t.Skip scaffold with un-gating plan refs encoded in Skip reason text (extended from Phases 02/02.1/03/05/06)"

key-files:
  created:
    - pkg/probes/probe.go
    - pkg/probes/doc.go
    - pkg/probes/probe_test.go
  modified: []

key-decisions:
  - "Sink signature locked: Emit(ctx context.Context, evt Event) error — ctx enables fast-fail on shutdown, return value lets probe count Sink-side backpressure (RESEARCH §4)"
  - "ProbeProvider verbs renamed from FrameworkMonitor analog: LoadProbes (not LoadEBPFPrograms), push-via-Sink (not ProcessEvent pull); AttachProbes/DetachProbes PID-agnostic (kprobes are global)"
  - "Collectors() []prometheus.Collector mirrors FrameworkMonitor.GetMetrics() for v2 unification symmetry (D-12)"
  - "doc.go reworded 'pkg/gpumon's orchestrator' -> 'the gpumon orchestrator' to satisfy plan's own forbidden-substring grep gate (Rule 1 alignment)"

patterns-established:
  - "pkg/probes/ leaf-clean package: imports only context + prometheus/client_golang, no CGO, no init(), no build tags"
  - "Skip reason text encodes 'un-gated by Plan 07-NN (descriptor)' for grep-driven downstream un-gating"

requirements-completed: [PLUG-02]

# Metrics
duration: 2min
completed: 2026-05-14
---

# Phase 7 Plan 02: ProbeProvider Push-Model Interface Summary

**ProbeProvider + Sink + Event push-model contract declared in new leaf-clean pkg/probes/ package, with 4 Wave-0 t.Skip scaffolds for downstream un-gating (D-10/D-16)**

## Performance

- **Duration:** 2 min
- **Started:** 2026-05-14T05:30:07Z
- **Completed:** 2026-05-14T05:32:02Z
- **Tasks:** 3
- **Files modified:** 3 (all created)

## Accomplishments
- New `pkg/probes/` package established as the kernel-probe sibling to `pkg/drivers/` (D-02 layout)
- `ProbeProvider` interface with 6 methods locked: `Name`, `LoadProbes`, `AttachProbes`, `DetachProbes`, `Start(ctx, sink)`, `Collectors`
- `Sink` interface locked with single method `Emit(ctx context.Context, evt Event) error` per RESEARCH §4
- `Event` struct locked with 4 fields: `ProbeName string`, `TimestampNs uint64`, `PID uint32`, `Data any`
- 4 Wave-0 `t.Skip` tests landed, each encoding its un-gating plan reference

## Task Commits

Each task was committed atomically (single atomic commit per D-25 — the 3 files cannot compile/test independently):

1. **Task 1: Wave-0 t.Skip scaffold (probe_test.go)** — `1f25011` (feat) — combined with Tasks 2/3
2. **Task 2: Declare ProbeProvider + Sink + Event (probe.go, doc.go)** — `1f25011` (feat) — combined
3. **Task 3: Verify build, vet, t.Skip, commit** — `1f25011` (feat)

Single commit `1f25011` covers all 3 files per the plan's "single atomic commit" instruction in Task 3.

## Files Created/Modified
- `pkg/probes/probe.go` — `ProbeProvider` + `Sink` interfaces and `Event` struct; imports only `context` + `prometheus/client_golang`
- `pkg/probes/doc.go` — package doc anchor; documents the push model and the Landmine 10 hard-failure/soft-failure dichotomy
- `pkg/probes/probe_test.go` — 4 Wave-0 `t.Skip` scaffolds: `TestSinkContract`, `TestSinkContextCancel`, `TestSinkPushSemantics`, `TestErrgroupShutdown`

## Interface Signatures Locked

```go
type Event struct {
    ProbeName   string  // unique across registry, stable across restarts (Prometheus label value)
    TimestampNs uint64  // kernel-side CLOCK_MONOTONIC ns since boot
    PID         uint32  // 0 if N/A
    Data        any     // probe-specific decoded struct, downcast by ProbeName
}

type Sink interface {
    Emit(ctx context.Context, evt Event) error  // MUST return ctx.Err() on cancellation
}

type ProbeProvider interface {
    Name() string
    LoadProbes(ctx context.Context) error
    AttachProbes(ctx context.Context) error
    DetachProbes(ctx context.Context) error
    Start(ctx context.Context, sink Sink) error
    Collectors() []prometheus.Collector
}
```

## Un-gating References for Downstream Plans

| Wave-0 test | Un-gated by | What it will verify |
|-------------|-------------|---------------------|
| `TestSinkContract` | Plan 07-04 | Sink.Emit signature + plugin_health sink integration (D-07/D-10) |
| `TestSinkContextCancel` | Plan 07-04 | Sink.Emit returns ctx.Err() on cancelled context (Landmine 10 dichotomy) |
| `TestSinkPushSemantics` | Plan 07-09 | scheduler probe non-blocking emit + drop counter |
| `TestErrgroupShutdown` | Plan 07-03 | probe goroutines join main.go parent errgroup; ctx-cancel reaps within 10s (Phase 6 PROD-01 D-13) |

## Decisions Made
- **doc.go wording adjustment (Rule 1 alignment):** Task 2's drafted doc comment contained the literal substring `pkg/gpumon`, which tripped the plan's own acceptance-criteria grep gate (`! grep -nE 'pkg/gpumon|...' ... returns 0 matches`). The phrase was reworded `pkg/gpumon's orchestrator` -> `the gpumon orchestrator` — same meaning, no actual import. This satisfies the plan's automated gate as written. See Deviations below.
- All interface/struct signatures taken verbatim from RESEARCH §4 + PATTERNS.md (decisions were already LOCKED upstream).

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 3 - Blocking] Reworded doc.go comment to clear the plan's forbidden-substring grep gate**
- **Found during:** Task 2 / Task 3 verification (Declare ProbeProvider + verify)
- **Issue:** The plan-supplied `doc.go` body contained the phrase "pkg/gpumon's orchestrator" in a comment. The plan's own Task 2 acceptance criterion `! grep -nE 'pkg/gpumon|import.*"C"|//go:build' pkg/probes/probe.go pkg/probes/doc.go returns 0 matches` matched that comment substring, even though there is no actual `pkg/gpumon` import (and no CGO, no build tags).
- **Fix:** Reworded the comment to "the gpumon orchestrator" — identical meaning, no package-path literal. No code/import change.
- **Files modified:** pkg/probes/doc.go
- **Verification:** `grep -nE 'pkg/gpumon|import.*"C"|//go:build' pkg/probes/probe.go pkg/probes/doc.go` exits 1 (no match); `go vet ./pkg/probes/...` exits 0; `Package probes` doc still present.
- **Committed in:** `1f25011` (single atomic commit)

---

**Total deviations:** 1 auto-fixed (1 blocking)
**Impact on plan:** Cosmetic doc-comment wording only. No interface/struct/import change. No scope creep — the fix makes the plan's own acceptance gate pass as written.

## Issues Encountered
- The plan's automated `<verify>` check for Task 3 used `go test ... | grep -c SKIP` (non-verbose). Non-verbose `go test` does not print per-test SKIP lines, so it returned 0. Verified the real outcome with `go test -v`: 4 `--- SKIP`, 0 `--- FAIL`. The plan's deeper acceptance criteria (4 test functions, all SKIP) all pass — the non-verbose grep was a plan-text imprecision, not a code defect, so no fix was applied to source.

## Verification Results
- `go vet ./pkg/probes/...` — exits 0
- `go test ./pkg/probes/... -count=1 -timeout=60s -v` — 4 `--- SKIP`, 0 `--- FAIL`, `ok`
- `GOOS=darwin go vet ./pkg/probes/...` — exits 0
- `GOOS=linux go vet ./pkg/probes/...` — exits 0
- `git diff --stat HEAD~1 HEAD` — exactly 3 files: `pkg/probes/{probe,doc,probe_test}.go`
- `git diff HEAD~1 HEAD -- pkg/gpumon/ pkg/commonmon/ pkg/aimon/ main.go pkg/drivers/` — empty (zero touches outside `pkg/probes/`)
- All Task 1/2/3 acceptance-criteria greps pass (ProbeProvider/Sink/Event counts = 1, Event fields = 4, all method signatures = 1)

## User Setup Required
None - no external service configuration required.

## Next Phase Readiness
- The kernel-probe contract surface (`ProbeProvider` + `Sink` + `Event`) is declared and compiles green on Linux + Darwin — ready for Plan 07-03 (sibling `pkg/probes/registry.go` + `main.go` Register wiring) and Plan 07-04 (lifecycle health gauge + degrade-and-continue + concrete `Sink` implementation).
- Plans 07-09/10/11 (scheduler/memory/thermal reference probes) implement `ProbeProvider` against this contract.
- No blockers. Network probe slot remains reserved (deferred to Phase 7.x per RESEARCH).

---
*Phase: 07-plugin-architecture*
*Completed: 2026-05-14*
