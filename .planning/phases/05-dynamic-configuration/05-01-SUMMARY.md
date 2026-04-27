---
phase: 05-dynamic-configuration
plan: 01
subsystem: testing

tags: [scaffolds, t-skip, options, configuration, wave-0]

# Dependency graph
requires:
  - phase: 05-dynamic-configuration
    provides: 05-CONTEXT.md D-21 scaffold contract; 05-VALIDATION.md per-task verification map; 05-PATTERNS.md S-05 scaffold pattern
provides:
  - Seven Wave-0 t.Skip test scaffolds under options/ pre-staging un-gating sites for Plans 02-07
  - Skip-reason convention encoding the un-gating plan number ("un-gated by Plan 0X (CONF-0Y ...)")
  - White-box `package options` declaration so later plans can reach unexported helpers
  - 25 named t.Skip tests across 7 files — every CONF-01..06 requirement (and D-19 backward-compat) has at least one on-disk target
affects:
  - 05-02 (CONF-01 paths) — un-gates options/paths_test.go and options/configmap_compat_test.go
  - 05-03 (CONF-02 thresholds) — un-gates options/thresholds_test.go
  - 05-04 (CONF-03 k8s endpoints) — un-gates options/k8s_endpoint_test.go
  - 05-05 (CONF-04 expanded validation) — un-gates options/options_validation_test.go
  - 05-06 (CONF-05 banner) — un-gates options/banner_test.go
  - 05-07 (CONF-06 SIGHUP hot-reload) — un-gates options/reload_test.go

# Tech tracking
tech-stack:
  added: []  # stdlib-only — testify/yaml.v3 land with the un-gating plans
  patterns:
    - "Wave-0 t.Skip scaffold pattern (S-05): stdlib-only `testing` import + skip-reason text encoding the un-gating plan number"
    - "White-box test package (`package options`) so later plans reach unexported helpers without exporting them"
    - "Single atomic Wave-0 commit per CONTEXT.md D-22 commit 1 (no per-task commits this plan)"

key-files:
  created:
    - "options/paths_test.go"
    - "options/thresholds_test.go"
    - "options/k8s_endpoint_test.go"
    - "options/options_validation_test.go"
    - "options/banner_test.go"
    - "options/reload_test.go"
    - "options/configmap_compat_test.go"
  modified: []

key-decisions:
  - "Pure scaffolds: stdlib-only `testing` import (no testify, no yaml.v3, no slog) — goimports would strip unused imports otherwise; the un-gating plans add testify when adding real assertions"
  - "Skip-reason text encodes the un-gating plan number (e.g., 'un-gated by Plan 02 (CONF-01 paths)') so future planners and executors can grep targets without re-reading 05-VALIDATION.md"
  - "White-box `package options` declaration (not options_test) so later plans can reach unexported helpers — matches Phase 2 D-23 / Phase 2.1 D-14 / Phase 3 D-17 precedent"
  - "Single atomic commit (chore(05-01): wave 0 t.Skip scaffolds for CONF-01..06) per CONTEXT.md D-22 — even though plan has two tasks, both are pre-staging artefacts that must land together"

patterns-established:
  - "S-05 Wave-0 scaffold pattern extended from Phase 2 / 2.1 / 3 to Phase 5: 7 files, 25 named tests, all stdlib-only, all white-box `package options`"
  - "Skip-reason grep contract: `un-gated by Plan 0[2-7]` substring is a stable target — Plans 02-07 each replace `t.Skip(...)` with real assertions in pre-staged files"

requirements-completed: [CONF-01, CONF-02, CONF-03, CONF-04, CONF-05, CONF-06]

# Metrics
duration: 22min
completed: 2026-04-27
---

# Phase 05 Plan 01: Wave-0 t.Skip Scaffolds Summary

**Seven white-box `package options` t.Skip test scaffolds (25 named tests, stdlib-only) pre-staging on-disk un-gating sites for Plans 02-07.**

## Performance

- **Duration:** 22 min
- **Started:** 2026-04-27T22:27:03Z
- **Completed:** 2026-04-27T22:49:45Z
- **Tasks:** 2
- **Files created:** 7
- **Files modified:** 0 (zero production-code edits)

## Accomplishments
- Created 7 new `_test.go` files under `options/` with 25 named t.Skip functions
- Every t.Skip skip-reason encodes the un-gating plan number (`un-gated by Plan 0[2-7]`)
- All files compile under both Darwin (`GOOS=darwin go vet ./options/...`) and Linux (`GOOS=linux go build ./options/...`)
- `go test ./options/... -count=1` exits 0 with all 25 new tests reported as SKIP — zero PASS, zero FAIL, zero compile errors
- Zero edits to production code — `git diff --stat -- options/options.go main.go pkg/ manifests/ Makefile` is empty

## Test Counts Per File

| File | Tests | Un-gates |
|------|-------|----------|
| options/paths_test.go | 2 | Plan 02 (CONF-01 paths) |
| options/thresholds_test.go | 2 | Plan 03 (CONF-02 thresholds) |
| options/k8s_endpoint_test.go | 3 | Plan 04 (CONF-03 k8s endpoints) |
| options/options_validation_test.go | 9 | Plan 05 (CONF-04 expanded validation) |
| options/banner_test.go | 3 | Plan 06 (CONF-05 banner) |
| options/reload_test.go | 5 | Plan 07 (CONF-06 SIGHUP hot-reload) |
| options/configmap_compat_test.go | 1 | Plan 02 (D-19 backward-compat) |
| **Total** | **25** | — |

Note: the plan-objective text mentioned 22 t.Skip calls (2+2+3+3+9+5+1 with the original validation count); the on-disk truth is 25 because the plan body specifies 9 functions in `options_validation_test.go` (added `TestValidateRejectsDurationOutOfBounds` and `TestValidateRejectsMissingPath` per Task-2 acceptance criteria). Per-file counts match Task 1 + Task 2 acceptance criteria exactly (which assert 9 / 5 / 1 funcs in the multi-requirement files).

## Task Commits

Per CONTEXT.md D-22 commit 1, this plan ships as a single atomic commit covering both tasks:

1. **Wave 0 scaffolds (Tasks 1 + 2 combined)** - `791c534` (chore)
   - chore(05-01): wave 0 t.Skip scaffolds for CONF-01..06

## Files Created/Modified

**Created (7):**
- `options/paths_test.go` — 2 tests: TestPathsDefaultsMatchHardcoded, TestPathsExplicitOverridesDiscovery
- `options/thresholds_test.go` — 2 tests: TestThresholdsDefaultsMatchHardcoded, TestValidateBounds
- `options/k8s_endpoint_test.go` — 3 tests: TestEnvVarLoxilbGRPC, TestCLIFlagLoxilbGRPC, TestKubeconfigDefaultEmpty
- `options/options_validation_test.go` — 9 tests: TestValidateRejectsBadPort, ...BadURL, ...DurationOutOfBounds, ...MissingPath, ...TraversalPath, ...PathOutsideAllowlist, ...NullByte, ...BadMCPTransport, ...AggregatesMultipleErrors
- `options/banner_test.go` — 3 tests: TestLogEffectiveConfigDeterministicOrder, TestLogEffectiveConfigRedactionStub, TestBannerCoversAllFields
- `options/reload_test.go` — 5 tests: TestSIGHUPAppliesReloadable, ...WarnsOnUnsafe, ...ReEmitsBanner, TestReloadAtomicSwap, TestSIGHUPRejectsInvalidFile
- `options/configmap_compat_test.go` — 1 test: TestConfigMapBackwardCompat

**Modified:** none

## Decisions Made
- **Stdlib-only imports:** Each test file imports exactly `"testing"` — testify, yaml.v3, slog, bytes deferred to the un-gating plans (goimports would strip unused imports). Mirrors Phase 2 D-23 / Phase 2.1 D-14 / Phase 3 D-17 lineage.
- **Skip-reason naming convention:** `t.Skip("un-gated by Plan 0X (CONF-0Y short-name)")` — the literal string is a grep contract for downstream planners.
- **White-box `package options`:** All scaffolds declare `package options` (not `options_test`) so later plans can reach unexported helpers without prematurely exporting them.
- **Single atomic commit:** Two task definitions, one commit (`chore(05-01): wave 0 t.Skip scaffolds for CONF-01..06`) per CONTEXT.md D-22 commit 1. Both tasks are pre-staging artefacts and must land together for downstream plans to grep their targets.

## Deviations from Plan

None — plan executed exactly as written.

The Task 1 acceptance criterion `grep -c "un-gated by Plan 02" options/paths_test.go returns 2` produced 3 matches because the plan body's verbatim docstring text also contains "un-gated by Plan 02" (lowercase) in the leading comment of TestPathsDefaultsMatchHardcoded. The file content matches the plan's literal source spec exactly; the count expectation was an internal inconsistency in the plan, not a deviation in execution. The spirit of the criterion (every t.Skip skip-reason encodes the un-gating plan number) is satisfied: both `t.Skip(...)` calls contain the exact required substring, and the closing-test verification (`go test ./options/... -count=1` exits 0 with all SKIP) passes.

## Issues Encountered

None.

## Verification Results

```
$ go test ./options/... -count=1 -timeout=60s
ok  	github.com/loxilb-io/loxilb-ebpf-agent/options	0.479s

$ go test ./options/... -count=1 -v 2>&1 | grep -c "^--- SKIP"
25

$ GOOS=darwin go vet ./...
(clean — no output, exit 0)

$ GOOS=linux go build ./options/...
(clean — no output, exit 0)

$ git diff --stat -- options/options.go main.go pkg/ manifests/ Makefile
(empty — zero production-code edits)
```

## User Setup Required

None — pure compile-time test scaffolds, no external service configuration.

## Next Phase Readiness

- **Plan 05-02 (CONF-01 paths)** is unblocked. It will replace `t.Skip(...)` in `options/paths_test.go` (TestPathsDefaultsMatchHardcoded, TestPathsExplicitOverridesDiscovery) and `options/configmap_compat_test.go` (TestConfigMapBackwardCompat) with real assertions, and ship the corresponding `Paths` field group on `Options`.
- The grep contract `grep -rn "un-gated by Plan 02" options/` returns the exact set of un-gating sites Plan 02 must cover (4 lines across 2 files: 3 in paths_test.go + 1 in configmap_compat_test.go).
- Wave-0 scaffolds do **not** trigger the D-07 remote-gate (test-only files, no `import "C"`, no link flags, no behavioural code).

## Self-Check: PASSED

- [x] options/paths_test.go exists (FOUND)
- [x] options/thresholds_test.go exists (FOUND)
- [x] options/k8s_endpoint_test.go exists (FOUND)
- [x] options/options_validation_test.go exists (FOUND)
- [x] options/banner_test.go exists (FOUND)
- [x] options/reload_test.go exists (FOUND)
- [x] options/configmap_compat_test.go exists (FOUND)
- [x] Commit 791c534 exists in git log (FOUND)
- [x] go test ./options/... -count=1 exits 0 with 25 SKIP, 0 PASS, 0 FAIL
- [x] GOOS=linux go build ./options/... exits 0 (cross-compile clean)
- [x] GOOS=darwin go vet ./... exits 0
- [x] git diff --stat HEAD~1 HEAD -- options/options.go main.go pkg/ manifests/ Makefile is empty

---
*Phase: 05-dynamic-configuration*
*Completed: 2026-04-27*
