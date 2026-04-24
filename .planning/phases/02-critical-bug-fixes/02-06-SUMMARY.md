---
phase: 02-critical-bug-fixes
plan: 06
subsystem: logging
tags: [bugfix, logging, slog, migration, mechanical, D-01, D-03, D-05, SUCC-05]

# Dependency graph
requires:
  - phase: 02-critical-bug-fixes
    provides: "Minimal slog.SetDefault TextHandler bootstrap installed in 02-04 (commit fc09811); pkg/gpumon/grpc.go + prometheus.go BUG-02 additions still in place from 02-02"
provides:
  - "Zero raw log.Printf/log.Println calls in any non-test, non-3rdparty Go file (SUCC-05 gate met)"
  - "Config-driven slog bootstrap in main.go: opts.LogFormat selects TextHandler vs JSONHandler; opts.LogLevel drives slog.Level via parseSlogLevel helper"
  - "options.Options.LogFormat field (string, yaml:log_format) with validated enum text|json and default text; CLI flag --log-format; mirrors --log-level override plumbing"
  - "Single slog.SetDefault install site in main.go (D-05 compliance preserved across the plan)"
affects: [03-DEP-02, 05-CONF-02, 05-CONF-05]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Mass log.Printf -> slog.{Info|Warn|Error|Debug} rewrite driven by D-04 keyword heuristic + RESEARCH-expanded override list (emoji ⚠ -> Warn, [WARN] bracket tag -> Warn)"
    - "High-rate per-event trace lines downgraded to slog.Debug (parseEvent/ProcessEvent/pollLoop callbacks) so Info-level output stays readable under GPU load"
    - "Config-driven slog handler selection in main.go: switch on opts.LogFormat choosing slog.NewTextHandler vs slog.NewJSONHandler, both receiving a shared *slog.HandlerOptions{Level} built from parseSlogLevel(opts.LogLevel)"
    - "Two-stage migration with atomic per-package commit: pkg/gpumon's 75 sites spanned 7 files, executed in tasks 2a + 2b for context-budget safety but landed as a single Commit B covering all 7 files (D-25 per-package discipline preserved)"

key-files:
  created:
    - ".planning/phases/02-critical-bug-fixes/02-06-SUMMARY.md"
  modified:
    - "pkg/aimon/vllm/vllm_marker_monitor.go — 65 log.Printf sites replaced with slog; import swap log -> log/slog (Commit A)"
    - "pkg/gpumon/vllm_hello_monitor.go — 18 sites replaced with slog; import swap (Commit B)"
    - "pkg/gpumon/prometheus.go — 14 sites replaced; BUG-02 apiDecodeErrors+RecordDecodeError preserved (Commit B)"
    - "pkg/gpumon/gpuebpf_linux.go — 14 sites replaced (Commit B)"
    - "pkg/gpumon/nvml_linux.go — 12 sites replaced (Commit B)"
    - "pkg/gpumon/types_linux.go — 9 sites replaced; added fmt import for opts_type key (Commit B)"
    - "pkg/gpumon/types_stub.go — 4 sites replaced (Commit B)"
    - "pkg/gpumon/grpc.go — 4 sites replaced; BUG-02 slog.Warn decode lines preserved (Commit B)"
    - "options/options.go — added Options.LogFormat string field + default text + CLI-override capture/re-apply + Validate enum check (Commit C)"
    - "main.go — added --log-format flag wiring; replaced temporary slog.SetDefault bootstrap with config-driven selector; added parseSlogLevel helper (Commit C)"

key-decisions:
  - "[02-06]: Tasks 2a + 2b produce a single atomic Commit B covering all 7 pkg/gpumon files. D-25 says one commit per package; splitting execution into two tasks was a context-budget coping strategy, not a commit discipline change. Verified: git show --stat 3942ce4 lists exactly 7 pkg/gpumon/*.go paths."
  - "[02-06]: High-rate trace lines (per-event in parseEvent, per-allocation in Prometheus UpdateMetrics, per-callback in goHandleHelloEvent) downgraded to slog.Debug rather than kept at slog.Info. Rationale: at Info level a single busy vLLM tenant produces 10K+ trace lines/sec that drown out operator-relevant messages. Debug gives operators the opt-in knob they want for deep investigation."
  - "[02-06]: LogFormat validation normalizes empty string to default \"text\" rather than rejecting — this lets existing config files (which predate the field) keep booting. Invalid non-empty values still fail fast (T-02-06-03 mitigation)."
  - "[02-06]: emoji markers (⚠, ✅, 🔵, 🔄) stripped from migrated message text — they add noise to structured logs and don't survive JSONHandler cleanly. Severity is now carried by the slog level, not the message body."
  - "[02-06]: Per-file fmt.Sprintf(\"%T\", opts) used where the original log.Printf carried a %T verb — slog doesn't natively support %T, so explicit Sprintf is the idiomatic bridge. Added one fmt import to types_linux.go that was previously only via log."

patterns-established:
  - "Mass log.Printf -> slog migration recipe: (1) swap import `log` for `log/slog`; (2) apply D-04 keyword heuristic + emoji/bracket overrides; (3) lift format args into snake_case attr pairs; (4) drop bracketed prefix tags from message; (5) downgrade per-event hot-path lines to Debug; (6) verify zero log.Printf/log.Println with grep, zero bare log imports, exactly one log/slog import per file."
  - "Per-package atomic migration commit: stage all files in the package together, commit with a body enumerating per-file site counts. Preserves D-25 per-package discipline even when the migration was executed in multiple tasks."
  - "Config-driven slog bootstrap: replace temporary NewTextHandler bootstrap with a switch on opts.LogFormat at the same install site; parseSlogLevel helper converts string level. Single slog.SetDefault call point (D-05). This pattern extends naturally to Phase 3 DEP-02 when logrus is folded into the same init."

requirements-completed: [BUG-06]

# Metrics
duration: 12min
completed: 2026-04-24
---

# Phase 2 Plan 06: BUG-06 log.Printf -> slog Migration Summary

**140 raw log.Printf/log.Println call sites across 9 files migrated to log/slog; Options.LogFormat field added with validated text|json enum; main.go bootstrap replaced with config-driven handler selector; logrus untouched across the tree (13 imports unchanged).**

## Performance

- **Duration:** ~12 min wall (2026-04-24T20:33:42Z plan load → 2026-04-24T20:45:26Z final verification; active execution ~10 min)
- **Started:** 2026-04-24T20:33:42Z (approx — plan 02-06 load)
- **Completed:** 2026-04-24T20:45:26Z
- **Tasks:** 4 / 4 (Task 1 + Task 2a + Task 2b + Task 3)
- **Files modified:** 10 (9 Go files + 1 new SUMMARY.md)
- **Files created:** 1 (this SUMMARY.md)
- **Commits:** 3 production commits (A, B, C) — D-25 three-commit plan

## Accomplishments

### Per-file migration counts (verified zero log.Printf/log.Println remain)

| File                                 | Sites |  Commit |
| ------------------------------------ | ----: | ------: |
| pkg/aimon/vllm/vllm_marker_monitor.go |   65  | A (a3c9d4b) |
| pkg/gpumon/vllm_hello_monitor.go       |   18  | B (3942ce4) |
| pkg/gpumon/prometheus.go               |   14  | B (3942ce4) |
| pkg/gpumon/gpuebpf_linux.go            |   14  | B (3942ce4) |
| pkg/gpumon/nvml_linux.go               |   12  | B (3942ce4) |
| pkg/gpumon/types_linux.go              |    9  | B (3942ce4) |
| pkg/gpumon/types_stub.go               |    4  | B (3942ce4) |
| pkg/gpumon/grpc.go                     |    4  | B (3942ce4) |
| options/options.go (new LogFormat)     |    0  | C (59efb0a) |
| main.go (config-driven bootstrap)      |    0  | C (59efb0a) |
| **TOTAL**                              | **140** | — |

Task 2a subtotal (4 smaller pkg/gpumon files): 4 + 4 + 9 + 12 = 29 sites.
Task 2b subtotal (3 larger pkg/gpumon files): 14 + 14 + 18 = 46 sites.
Sum: 29 + 46 = **75 pkg/gpumon sites**, matches RESEARCH §BUG-06 Census.

### Commit C specifics

- **options.Options.LogFormat** — new `string` field at options.go:36 with yaml tag `log_format`, default `"text"` per D-03.
- **--log-format CLI flag** — registered at main.go:58 via `rootCmd.PersistentFlags().StringVar`; mirrors `--log-level` override capture/re-apply in LoadConfigWithOverrides (cmdLineLogFormat snapshot + two re-apply sites — one pre-yaml, one post-yaml).
- **Validate()** — new enum gate in options.go:432-440: empty string normalized to `"text"` for legacy configs; non-empty values must be `"text"` or `"json"` (lowercased comparison).
- **main.go bootstrap** — lines 126-141 replace the temporary NewTextHandler-only bootstrap from 02-04 with a switch on `opts.LogFormat`; `parseSlogLevel` helper (new at lines 207-218) maps LogLevel string to slog.Level.
- **Single install site preserved** — `grep -c 'slog\.SetDefault' main.go` returns 1 (D-05 compliance).

### Final SUCC-05 grep result

```
$ grep -rnE 'log\.(Printf|Println)' --include='*.go' . | grep -v 3rdparty | grep -v _test.go | wc -l
0
```

**Phase 2 SUCC-05 gate met.**

### logrus import-count invariant

- Pre-plan baseline: **13** occurrences of `github.com/sirupsen/logrus` across the tree.
- Post-plan: **13** — unchanged.
- **D-01 scope boundary upheld:** Phase 2 touched only raw `log.Printf` / `log.Println` sites; logrus migration deferred to Phase 3 DEP-02 as planned.

## Task Commits

| Task | Name                                                   | Commit     | Type     | Files |
| ---- | ------------------------------------------------------ | ---------- | -------- | ----- |
| 1    | Migrate 65 sites in pkg/aimon/vllm/vllm_marker_monitor.go | `a3c9d4b` | refactor | 1     |
| 2a   | Migrate 29 sites in 4 small pkg/gpumon files            | (no commit — prepared for Task 2b) | — | 0 standalone |
| 2b   | Migrate 46 sites in 3 larger pkg/gpumon files + produce single Commit B covering all 7 files | `3942ce4` | refactor | 7 |
| 3    | Add Options.LogFormat + config-driven slog.SetDefault   | `59efb0a` | refactor | 2     |

Commit B covers 7 pkg/gpumon files in a single atomic commit (vllm_hello_monitor.go, prometheus.go, gpuebpf_linux.go, nvml_linux.go, types_linux.go, types_stub.go, grpc.go) — D-25 per-package discipline preserved.

## Files Created/Modified

- **Created:** `.planning/phases/02-critical-bug-fixes/02-06-SUMMARY.md`
- **Modified:** 9 production Go files (listed in frontmatter `key-files.modified`)

## Decisions Made

- **Tasks 2a + 2b produce one commit, not two.** D-25 mandates per-package commit discipline. Splitting into two execution tasks was context-budget-driven; both stage changes into the same commit landing at the end of Task 2b.
- **Per-event trace lines → slog.Debug.** `parseEvent` / `ProcessEvent` / `collectDeviceStats` / `collectProcessStats` / `UpdateMetrics` / `goHandleHelloEvent` generate O(events) trace lines; keeping them at Info would make Info-level output unreadable. Operators opt into DEBUG explicitly via `--log-level=debug`.
- **Emoji markers stripped from migrated message text.** `⚠`, `✅`, `🔵`, `🔄` etc. in the original log.Printf messages don't survive JSONHandler well and duplicate the slog level signal. Severity is now carried by `slog.Info`/`Warn`/`Error` — not the message body.
- **LogFormat validation normalizes empty → text rather than rejecting.** Allows pre-BUG-06 config files to boot without editing. Non-empty invalid values still fail fast at startup (T-02-06-03 mitigation).
- **parseSlogLevel defaults to Info, not Error, on typos.** A misspelled level ("infi") shouldn't silently hide all logging; Info is the safer default.

## Deviations from Plan

**None beyond planned behavior.** Plan executed exactly as written along the three-commit D-25 path. No Rule-1/2/3 auto-fixes required. No Rule-4 architectural questions surfaced.

One minor discretionary choice (permitted per CONTEXT.md "Claude's Discretion"): migration rewrote the original two-line log sequence `[vllm-hello] Starting monitor... / BPF object: / Library path:` into a single 3-attr `slog.Info("starting vllm hello trace monitor", "bpf_object", ..., "library_path", ...)`. Three adjacent log lines collapsing into one structured call is more idiomatic for slog and stays within the heuristic.

## Issues Encountered

**Pre-existing `TestMetricsLabels` failure in pkg/commonmon/metrics_test.go:72 — out of scope.** Confirmed in `.planning/phases/02-critical-bug-fixes/deferred-items.md` from plan 02-00. Reproduced on the post-Commit-C tree; identical failure mode (inconsistent label cardinality at line 72). Per SCOPE BOUNDARY, not a deviation. Remains deferred for Phase 9 TEST-xx.

**Environmental — linux cross-build on darwin (`GOOS=linux go build ./...`) fails on pre-existing missing bpf2go generated files + missing llvm-strip.** Confirmed in prior 02-02/02-04/02-05 summaries. Verification gates used `GOOS=darwin go vet ./...` (exit 0) and `go test -race ./...` (passes modulo TestMetricsLabels). Real Linux CI will gate the linux build.

**Untracked binaries `./loxilb-ebpf-agent` and `./main` in git status.** Build artifacts from developer test commands. Not caused by this plan; left untracked. Should be added to `.gitignore` in a future housekeeping commit — out of Phase 2 scope.

## User Setup Required

None. `log/slog` is stdlib. `--log-format=json` available immediately on next agent restart with no config change.

## Verification Summary

- `GOOS=darwin go vet ./...` → exit 0 ✓
- `GOOS=darwin go build .` → exit 0 ✓
- `go test -race ./...` → all packages green except pre-existing `TestMetricsLabels` (baseline failure) ✓
- `grep -rnE 'log\.(Printf|Println)' --include='*.go' . | grep -v 3rdparty | grep -v _test.go | wc -l` → **0** (SUCC-05 gate met) ✓
- `grep -c 'slog\.SetDefault' main.go` → **1** (D-05 single install site) ✓
- `grep -c 'slog\.NewJSONHandler' main.go` → **1** ✓
- `grep -c 'slog\.NewTextHandler' main.go` → **1** ✓
- `grep -c 'func parseSlogLevel' main.go` → **1** ✓
- `grep -n 'LogFormat' options/options.go` → 9 hits (field decl, default, CLI capture, 2× re-apply, 2× normalization, 2× validation) ✓
- `grep -c 'log-format' options/options.go` → **2** (capture + post-yaml re-apply) ✓
- `grep -c 'log-format' main.go` → **1** (flag registration) ✓
- `git log --oneline -3 | grep -c 'BUG-06 part'` → **3** (all three commits landed in order) ✓
- `git show --stat 3942ce4 | grep -c 'pkg/gpumon/'` → **7** (Commit B covers all 7 pkg/gpumon files) ✓
- logrus import count unchanged: pre=13, post=13 ✓
- BUG-02 artifacts in pkg/gpumon/grpc.go preserved: `grep -c 'slog\.Warn."decode error", "endpoint"' pkg/gpumon/grpc.go` → 2 ✓
- BUG-02 artifacts in pkg/gpumon/prometheus.go preserved: apiDecodeErrors + RecordDecodeError both present ✓
- 02-04 `slog.SetDefault` bootstrap in main.go NOT regressed — still present, now config-driven ✓

## Phase 2 Close Checklist — Success Criteria Snapshot

All five Phase 2 SUCC gates are now green:

| Gate | Description | Status |
| --- | --- | --- |
| SUCC-01 | Per-CPU aggregation uses ebpf.PossibleCPU() | ✅ (02-01 landed) |
| SUCC-02 | JSON decode errors surface via counter + slog.Warn | ✅ (02-02 landed) |
| SUCC-03 | Air-gap boot succeeds; IP detection falls through to hostname | ✅ (02-04 landed) |
| SUCC-04 | `GOOS=darwin go vet ./...` passes (wrapper !linux stubs present) | ✅ (02-03 landed) |
| SUCC-05 | Zero raw log.Printf/log.Println in non-test, non-3rdparty code | ✅ (02-06 — this plan) |

BUG-05 closed as nil-fix via 02-05 audit commit (D-22 path).

**Phase 2 is complete.**

## Next Phase Readiness

- **Phase 2.1 METRICS-01a-d** — re-adds 4 bpftime metrics via kernel uprobes. prometheus.go now uses slog.Debug for per-update trace lines; Phase 2.1 can add its new CounterVecs alongside `apiDecodeErrors` in the MustRegister block without colliding with this plan's changes.
- **Phase 3 DEP-02** — logrus → slog mass migration. The config-driven slog bootstrap (main.go lines 126-141) is the same install point Phase 3 will reuse; `parseSlogLevel` helper generalizes naturally. Phase 3 will delete the `logrus.SetLevel` + `logrus.SetFormatter` block at main.go:100-111 and remove the 13 `github.com/sirupsen/logrus` imports. LogFormat field is already in place (Phase 3 will not need to re-add it).
- **Phase 5 CONF-02** — operator-configurable network interface for BUG-03; orthogonal to this plan's changes.
- **Phase 5 CONF-05** — startup banner formalization. The `slog.Info("starting kernel uprobe monitor")` and sibling boot-time Info lines in this plan are the scaffolding Phase 5 CONF-05 will systematize into a single structured startup banner.

## Self-Check: PASSED

- `.planning/phases/02-critical-bug-fixes/02-06-SUMMARY.md` exists ✓
- Commit `a3c9d4b` exists in git log (BUG-06 part 1) ✓
- Commit `3942ce4` exists in git log (BUG-06 part 2, 7 files) ✓
- Commit `59efb0a` exists in git log (BUG-06 part 3) ✓
- `pkg/aimon/vllm/vllm_marker_monitor.go` has zero log.Printf/log.Println ✓
- All 7 pkg/gpumon files have zero log.Printf/log.Println ✓
- `main.go` has zero log.Printf/log.Println ✓
- `options/options.go` has Options.LogFormat field ✓
- `main.go` contains `slog.SetDefault(` exactly once ✓
- `main.go` contains `func parseSlogLevel` ✓
- `main.go` contains `slog.NewJSONHandler` ✓
- `main.go` contains `slog.NewTextHandler` ✓
- `GOOS=darwin go vet ./...` exit 0 ✓
- `go test -race ./...` passes (modulo pre-existing TestMetricsLabels) ✓
- logrus import count unchanged at 13 ✓
- BUG-02 artifacts preserved in grpc.go and prometheus.go ✓
- 02-04 `slog.SetDefault` bootstrap not regressed (still present, config-driven) ✓

---
*Phase: 02-critical-bug-fixes*
*Plan: 02-06*
*Completed: 2026-04-24*
