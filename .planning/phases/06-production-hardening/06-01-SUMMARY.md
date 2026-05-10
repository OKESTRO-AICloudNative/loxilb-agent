---
phase: 06-production-hardening
plan: 01
subsystem: production-hardening
tags: [scaffold, wave-0, t-skip, stdlib-only, D-25, D-26]
requires: []
provides:
  - "pkg/healthz package (doc.go only — handlers.go landed by Plan 06-02)"
  - "Seven t.Skip test scaffolds with grep-able un-gating plan markers"
  - "Compilation gate on Darwin for platform-agnostic tests; remote-gate carve-out per D-27"
affects:
  - pkg/healthz/
  - pkg/gpumon/
  - options/
  - pkg/mcp/tools/
tech_stack:
  added: []
  patterns:
    - "Wave-0 t.Skip scaffold (Phase 2 D-23 / Phase 2.1 D-14 / Phase 3 D-17 / Phase 5 D-21 precedent)"
    - "Skip-reason text encodes un-gating plan number for grep-driven downstream un-gating"
    - "Stdlib-only test imports (D-25) — testify / prometheus/testutil / crypto/tls / x/sync deferred to un-gating commits"
key_files:
  created:
    - pkg/healthz/doc.go
    - pkg/healthz/handlers_test.go
    - pkg/gpumon/grpc_interceptor_test.go
    - pkg/gpumon/self_metrics_test.go
    - pkg/gpumon/cardinality_test.go
    - pkg/gpumon/main_shutdown_ordering_test.go
    - options/tls_test.go
    - pkg/mcp/tools/timeseries_bounds_test.go
  modified: []
decisions:
  - "Wave-0 commit is darwin-fast-loop sufficient (D-27 carve-out): test-only files, no import \"C\", no link flags, no behavioural code, so D-07 remote-gate is deferred to Plan 06-02."
  - "doc.go in pkg/healthz/ chosen over a stub handlers.go (D-21): handlers.go is owned by Plan 06-02 and would be partially-complete production code if landed here."
  - "TestMCPStopIdempotent parked under pkg/mcp/tools/ for Wave 0; Plan 06-06 may relocate to pkg/mcp/server_test.go if reaching unexported cancelFn requires same-package placement."
  - "main_shutdown_ordering_test.go lives in pkg/gpumon/ (not project root) so its //go:build linux gate matches the rest of the gpumon test scaffolds; Plan 06-02 may relocate."
metrics:
  duration_minutes: ~15
  tasks_completed: 4
  files_created: 8
  total_lines_added: 329
  commits: 1
  completed_date: 2026-05-10
---

# Phase 6 Plan 01: Wave-0 t.Skip Scaffolds Summary

**One-liner:** Landed seven `t.Skip` test scaffolds + one `pkg/healthz/doc.go` (8 files, 329 lines, 26 skipped tests) so Plans 06-02..06-08 each have a pre-compiling on-disk un-gating target referenced by grep-able skip text.

## What Was Built

A single atomic commit (`103db03 chore(06-01): wave 0 t.Skip scaffolds for PROD-01..06 + SEC-01`) creating eight new files. Every file imports only `"testing"` from the stdlib, satisfying D-25's stdlib-only constraint. No production code was touched.

### Files Added

| Path                                          | Lines | Tests | Un-gated by                                                |
| --------------------------------------------- | ----: | ----: | ---------------------------------------------------------- |
| `pkg/healthz/doc.go`                          |    30 |     0 | (package-decl placeholder; Plan 06-02 lands `handlers.go`) |
| `pkg/healthz/handlers_test.go`                |    36 |     4 | Plan 06-02 (PROD-02 health endpoints)                      |
| `pkg/gpumon/grpc_interceptor_test.go`         |    49 |     5 | Plan 06-05 (PROD-05 grpc interceptor + validators)         |
| `pkg/gpumon/self_metrics_test.go`             |    41 |     3 | Plan 06-03 (PROD-03 self-metrics)                          |
| `pkg/gpumon/cardinality_test.go`              |    41 |     3 | Plan 06-04 (PROD-04 cardinality guard)                     |
| `pkg/gpumon/main_shutdown_ordering_test.go`   |    36 |     1 | Plan 06-02 (PROD-02 D-02 SIGTERM ordering — Pitfall 1)     |
| `options/tls_test.go`                         |    51 |     6 | Plan 06-08 (SEC-01 grpc TLS/mTLS)                          |
| `pkg/mcp/tools/timeseries_bounds_test.go`     |    45 |     4 | Plan 06-06 (PROD-06 MCP time-range bounds + Stop idempotency) |
| **Total**                                     | **329** | **26** |                                                          |

### Test Names by Un-gating Plan

**Plan 06-02 (PROD-02 health endpoints + ordering lint) — 5 tests:**
- `pkg/healthz`: `TestHealthzAlwaysReturns200`, `TestReadyzReturns503BeforeFirstTick`, `TestReadyzReturns200AfterFirstTick`, `TestReadyzFlipsTo503OnShutdown`
- `pkg/gpumon`: `TestShuttingDownPrecedesCancel`

**Plan 06-03 (PROD-03 self-metrics) — 3 tests:**
- `pkg/gpumon`: `TestBuildInfoPopulated`, `TestUptimeMonotonic`, `TestErrorsTotalAllComponentsPresent`

**Plan 06-04 (PROD-04 cardinality guard) — 3 tests:**
- `pkg/gpumon`: `TestCardinalityCapDropsAndCounts`, `TestCardinalityWarnRateLimited`, `TestCardinalityAllowsAlreadySeen`

**Plan 06-05 (PROD-05 grpc interceptor + validators) — 5 tests:**
- `pkg/gpumon`: `TestInterceptorIncrementsErrorCounter`, `TestInterceptorRecoversPanic`, `TestValidateRequestRejectsBadDeviceID`, `TestValidateRequestRejectsBadEndpointIP`, `TestValidateRequestAcceptsAllDevicesSentinel`

**Plan 06-06 (PROD-06 MCP bounds + Stop idempotency) — 4 tests:**
- `pkg/mcp/tools`: `TestTimeseriesRejectsRangeTooWide`, `TestTimeseriesRejectsTooManyPoints`, `TestTimeseriesAcceptsExactly30d`, `TestMCPStopIdempotent`

**Plan 06-08 (SEC-01 grpc TLS/mTLS) — 6 tests:**
- `options`: `TestBuildTLSConfigEnabled`, `TestBuildTLSConfigRequireClientCert`, `TestBuildTLSConfigRejectsMalformedPEM`, `TestValidateRejectsEnabledWithoutCert`, `TestValidateRejectsRequireClientCertWithoutCA`, `TestReloadRejectsTLSPathChanges`

Total: **26** t.Skip tests across **7** new test files.

## Verification Output

### Darwin fast-loop (Task 4 step 1)

```
$ GOOS=darwin go vet ./pkg/healthz/... ./options/... ./pkg/mcp/tools/...
(exit 0)

$ go test ./pkg/healthz/... ./options/... ./pkg/mcp/tools/... -count=1
ok      github.com/loxilb-io/loxilb-ebpf-agent/pkg/healthz       0.408s
ok      github.com/loxilb-io/loxilb-ebpf-agent/options           1.689s
ok      github.com/loxilb-io/loxilb-ebpf-agent/pkg/mcp/tools     0.759s
(exit 0)
```

All 14 platform-agnostic tests (4 healthz + 6 options + 4 tools) report SKIP — never PASS, FAIL, or compile errors.

The four `pkg/gpumon/*_test.go` files are gated `//go:build linux` and will run at remote-gate time; their compile will be confirmed when Plan 06-02 (PROD-02) triggers the first remote-gate run of Phase 6 (D-27 carve-out).

### Production-code drift check

```
$ git diff HEAD~1 HEAD -- options/options.go main.go pkg/gpumon/prometheus.go \
    pkg/gpumon/grpc.go pkg/mcp/server.go pkg/mcp/tools/timeseries.go manifests/
(empty)
```

Confirmed: zero edits to `options/options.go`, `main.go`, `pkg/gpumon/*.go` (non-test), `pkg/mcp/tools/timeseries.go`, or `manifests/`.

### Stdlib-only import audit

Every one of the seven `_test.go` files imports exactly `"testing"` and nothing else. No `github.com/stretchr/testify/...`, no `github.com/prometheus/client_golang/prometheus/testutil`, no `crypto/tls`, no `golang.org/x/sync`. The third-party deps land at un-gate time per D-25.

### Commit metadata

```
$ git log --oneline -1
103db03 chore(06-01): wave 0 t.Skip scaffolds for PROD-01..06 + SEC-01

$ git diff HEAD~1 HEAD --stat | tail -1
 8 files changed, 329 insertions(+)
```

## Decisions Made

1. **doc.go over stub handlers.go in `pkg/healthz/` (D-21):** `pkg/healthz/handlers.go` is owned by Plan 06-02 (PROD-02 health endpoints). Landing a stub here would either (a) be partial production code, violating D-25's "no production-code edits" guarantee, or (b) declare `Liveness()` / `Readiness()` with empty bodies that immediately conflict with Plan 06-02's intended signatures. `doc.go` is the right minimum: the package compiles, `go vet` is happy, and the test file has package company. The package-doc comment cross-references D-21 and Pitfall 9 (alias guidance for future Phase 8 K8s integration coexistence).

2. **`main_shutdown_ordering_test.go` lives in `pkg/gpumon/` not project root:** This test will lint `main.go` source text via `os.ReadFile` + `strings.Index` (RESEARCH §Open Question 6). It's parked under `pkg/gpumon/` so its `//go:build linux` gate matches the rest of the gpumon test scaffolds. Plan 06-02 may relocate to project root if cleaner — that's a Plan 06-02 implementation detail, documented in the test file's package comment.

3. **`TestMCPStopIdempotent` parked under `pkg/mcp/tools/`:** It's tested for `MCPServer.Stop` which lives in `pkg/mcp/server.go`. If un-gating requires reaching an unexported `cancelFn` field on `MCPServer`, Plan 06-06 must relocate it to `pkg/mcp/server_test.go` for same-package access. The Wave-0 scaffold simply parks the t.Skip with the documented un-gating plan; the location move (if any) is a Plan 06-06 detail. Skip-reason text already names "PROD-06 MCPServer.Stop idempotency — see Pitfall 7", giving the un-gating planner the necessary context.

4. **License header text matches the plan literally ("(c) 2024"):** The plan's `<action>` block specifies `Copyright (c) 2024 loxilb-io` verbatim. Existing project files use `(c) 2024-2025` or `(c) 2024-2026`. Wave-0 scaffolds follow the plan literally — when each plan un-gates a file, it can normalize the header to the project-current year range as part of the un-gating commit (zero behaviour cost).

## Deviations from Plan

None — plan executed exactly as written.

The plan's optional Task 2 verification stanza references `./scripts/remote-gate.sh` for Linux-side `pkg/gpumon` test compilation. Per D-27 (Wave-0 darwin-fast-loop sufficient — explicit remote-gate carve-out), I did not invoke remote-gate; the four `//go:build linux` `_test.go` files were verified by `gofmt -l` (zero output) and parsed cleanly. Their compile gate is owned by Plan 06-02 which will be the first plan in Phase 6 to trigger remote-gate.

## D-27 Carve-out Note

**Wave 0 does NOT trigger D-07 remote-gate.** This is the explicit D-27 carve-out:
- Test-only files (8 of 8 are `_test.go` or `doc.go`)
- No `import "C"` blocks
- No CGO link flags
- No behavioural code paths

Per CONTEXT.md D-27: *"Wave 0 + docs-only commits are darwin-fast-loop sufficient — they do not trigger remote-gate."* Plan 06-02 (PROD-02 health endpoints) is the next plan that owns the remote-gate trigger when it adds `pkg/healthz/handlers.go` and the gpumon-side ordering hook.

## Phase 6 Pattern Continuity

This plan continues a four-phase precedent (Phase 2 D-23 → Phase 2.1 D-14 → Phase 3 D-17 → Phase 5 D-21 → Phase 6 D-25 + D-26 commit #1). Each phase opens with a single atomic Wave-0 commit that lands `t.Skip` scaffolds whose skip-text encodes the downstream un-gating plan number — making un-gating a `grep` away. Commit `103db03` is the Phase-6 instance.

## Self-Check: PASSED

**Files exist:**
- FOUND: `pkg/healthz/doc.go` (30 lines)
- FOUND: `pkg/healthz/handlers_test.go` (36 lines)
- FOUND: `pkg/gpumon/grpc_interceptor_test.go` (49 lines)
- FOUND: `pkg/gpumon/self_metrics_test.go` (41 lines)
- FOUND: `pkg/gpumon/cardinality_test.go` (41 lines)
- FOUND: `pkg/gpumon/main_shutdown_ordering_test.go` (36 lines)
- FOUND: `options/tls_test.go` (51 lines)
- FOUND: `pkg/mcp/tools/timeseries_bounds_test.go` (45 lines)

**Commit exists:**
- FOUND: `103db03 chore(06-01): wave 0 t.Skip scaffolds for PROD-01..06 + SEC-01`

**Plan-level success criteria all met:**
- [x] HEAD subject = `chore(06-01): wave 0 t.Skip scaffolds for PROD-01..06 + SEC-01`
- [x] `git diff HEAD~1 HEAD --stat` = 8 file additions, zero modifications
- [x] `go test ./pkg/healthz/... ./options/... ./pkg/mcp/tools/... -count=1` exits 0 on Darwin (14 SKIP tests)
- [x] Plans 06-02..06-08 can grep `t.Skip.*Plan 06-0[2-8]` to find their un-gate targets
- [x] Stdlib-only imports — only `"testing"` across all 7 new test files
- [x] Zero behaviour change in production code (drift diff empty against `options/options.go`, `main.go`, `pkg/gpumon/*.go` non-test, `pkg/mcp/tools/timeseries.go`, `manifests/`)

**No threat flags introduced** (Wave 0 mitigation T-WAVE0-COMPILE: stdlib-only, compile-gate enforced — no production surface change, so the Phase-6 register stays untouched).
