# Phase 9 — Deferred Items

This file tracks out-of-scope discoveries surfaced during Phase 9 plan execution.
Per project SCOPE BOUNDARY rule, out-of-scope items are logged here rather than
auto-fixed. They feed into the next planning cycle.

## Surfaced during Plan 09-01

_None yet. Plan 09-01 fixed two test-side drifts (TestMetricsLabels label-arg,
TestReadEvents_Reconnects nil-map sentinel) and documented one already-landed fix
(pkg/probes/memory uint16(int16(-100)) cast at commit 161be4d). No new out-of-scope
findings surfaced during execution._

## Surfaced during later Phase 9 plans

_Reserved for Plans 09-02..07. Per CONTEXT.md D-08, AWS-sweep findings from Plan
09-07 populate here if any post-baseline regressions appear._

### Surfaced during Plan 09-02 (TEST-01 bpf_reader)

- `pkg/commonmon/monitor_test.go` and `pkg/commonmon/monitor_errgroup_test.go`
  reference undefined symbols `DefaultCommonMonitorConfig` and `NewCommonMonitor`
  on Linux build. Pre-existing; surfaces on `GOOS=linux go vet
  ./pkg/commonmon/...`. Plan 09-07 AWS sweep will hard-fail on this unless
  addressed. Out-of-scope for Plan 09-02 (test-only scope) — needs a follow-up
  plan to either restore the missing symbols or remove the dead tests.

### Surfaced during Plan 09-07 (TEST-07 + phase close)

- **Plan 09-07 Task 2 (AWS sweep) deferred.** Operator chose "run the sweep
  later" at the human-action checkpoint on 2026-05-16. Task 1 (Makefile
  `test-coverage` target + `scripts/test-coverage.sh`, 60% per-category D-13/D-14
  gate) merged to `refactoring` at commit `ca18937`. Task 3 (transcribe
  AWS-sweep numbers into `09-VERIFICATION.md` + flip ROADMAP/REQUIREMENTS/
  STATE/PROJECT phase-close flags) is NOT executed. Phase 9 stays at 6/7 plans
  complete. **To resume:** run the AWS recipe in `09-07-PLAN.md` Task 2
  `<how-to-verify>`, then re-run `/gsd:execute-phase 9` and answer the
  resume-signal with `approved: race=PASS, coverage={vllm=NN.N%,
  collector=NN.N%, export=NN.N%, plugin=NN.N%}, fuzz=PASS, teardown=PASS`.
  Phase verification, code-review, and roadmap completion are intentionally
  held until the sweep numbers land — Phase 9 is not "complete" without
  canonical Linux measurements (D-15).
