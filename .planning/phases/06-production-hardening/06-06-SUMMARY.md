---
phase: 06-production-hardening
plan: 06
subsystem: mcp
tags: [PROD-06, D-17, D-18, D-19, D-20, mcp, bounds, structured-errors, idempotent-stop]
requires:
  - 06-01 (Wave-0 PROD-06 scaffolds)
  - 06-03 (build_info + uptime self-metrics groundwork — independent but shares D-26 commit cadence)
provides:
  - "validateTimeRange(start, end, step) *boundsError — shared MCP time-range validator"
  - "boundsError{Code, Message} envelope for D-20 [code] message error convention"
  - "Idempotent MCPServer.Stop (cancelFn nil-out per Pitfall 7)"
  - "slog.Debug(\"mcp_registry_stopping_via_ctx\") — D-18 audit observability for ctx-cancel-driven registry shutdown"
affects:
  - "Plan 06-07 (errgroup sweep) — can rely on Stop being idempotent under double-cancel"
  - "All future MCP tool handlers — should reuse validateTimeRange + [code] prefix convention"
tech-stack:
  added: []
  patterns:
    - "Structured error envelope with stable Code field"
    - "Idempotent shutdown via cancelFn nil-out"
    - "Bounds validation as a shared helper"
key-files:
  created:
    - pkg/mcp/tools/bounds.go
    - pkg/mcp/server_test.go
  modified:
    - pkg/mcp/tools/timeseries.go
    - pkg/mcp/tools/timeseries_bounds_test.go
    - pkg/mcp/server.go
decisions:
  - "Open Question 3 RESOLVED: AgentRegistry has no Stop() method. Path (b) chosen — keep registry shutdown ctx-cancel-driven; add slog.Debug trace for audit observability instead of fabricating a Stop method."
  - "RESEARCH Assumption A1 verified: mcp-go v0.43.2 NewToolResultError takes single (text string) arg. Used [code] message prefix encoding — works on this signature and gracefully degrades if a future API grows a two-arg form."
  - "Pitfall 8 inclusive boundary honored: max_range = 30d INCLUSIVE — exactly 30 days accepts. Error message says '(inclusive)' so the boundary is documented at the failure site."
  - "D-19 deferral preserved — no rate limiting in v1. Time-range bounds (D-17) cap cascading-Prometheus DoS surface even without rate limit."
metrics:
  duration: ~25min
  completed: 2026-05-10
---

# Phase 06 Plan 06: MCP Hardening — Time-Range Bounds + Structured Errors + Clean Registry Shutdown Summary

PROD-06 hardening for the MCP server: shared `validateTimeRange` validator with hardcoded 30d/10000-points/1s bounds (D-17), 7 timeseries error sites rewritten to `[code] message` convention (D-20), idempotent `MCPServer.Stop` with `slog.Debug("mcp_registry_stopping_via_ctx")` audit trace (D-18 + Pitfall 7).

## Tasks Completed

| # | Task                                                                                                                | Status | Commit            |
| - | ------------------------------------------------------------------------------------------------------------------- | ------ | ----------------- |
| 1 | Verify mcp.NewToolResultError signature on-disk + audit registry.go shutdown surface (audit only)                   | done   | (rolled into #5)  |
| 2 | Implement pkg/mcp/tools/bounds.go (validateTimeRange + boundsError) + un-gate 3 boundary tests                      | done   | (rolled into #5)  |
| 3 | Wire validateTimeRange into pkg/mcp/tools/timeseries.go + rewrite 7 NewToolResultError sites to [code] convention   | done   | (rolled into #5)  |
| 4 | Make MCPServer.Stop idempotent + add slog.Debug trace + relocate TestMCPStopIdempotent to pkg/mcp/server_test.go    | done   | (rolled into #5)  |
| 5 | Darwin fast-loop + Linux remote-gate + atomic D-26 commit #6                                                        | done   | _see below_       |

Plan 06-06 ships a **single atomic commit per CONTEXT.md D-26 commit #6**. Tasks 1-4 are author-side decomposition; the on-disk artifact is one commit covering all five.

## Verification Results

### Audit findings (Task 1)

| Item                                          | Source                                                           | Result                                                                      |
| --------------------------------------------- | ---------------------------------------------------------------- | --------------------------------------------------------------------------- |
| RESEARCH Assumption A1 — NewToolResultError   | `$GOMODCACHE/github.com/mark3labs/mcp-go@v0.43.2/mcp/utils.go:393` | `func NewToolResultError(text string) *CallToolResult` — **single-arg confirmed** |
| Open Question 3 — AgentRegistry.Stop()        | `pkg/mcp/discovery/registry.go`                                  | `grep -c "func.*Stop" → 0` — **method does not exist; ctx-cancel sole path** |

### Test PASS list

```
--- PASS: TestMCPStopIdempotent (0.00s)         pkg/mcp
--- PASS: TestTimeseriesRejectsRangeTooWide     pkg/mcp/tools
--- PASS: TestTimeseriesRejectsTooManyPoints    pkg/mcp/tools
--- PASS: TestTimeseriesAcceptsExactly30d       pkg/mcp/tools
```

4 / 4 PROD-06 tests pass on both Darwin (`go test ./pkg/mcp/...`) and Linux remote-gate (`./scripts/remote-gate.sh "make build && go test ./pkg/mcp/... -run 'TestTimeseries|TestMCPStopIdempotent'"`).

### Static checks

| Gate                                                                                       | Exit |
| ------------------------------------------------------------------------------------------ | ---- |
| `go vet ./...`                                                                             | 0    |
| `go build ./pkg/mcp/...`                                                                   | 0    |
| `./scripts/remote-gate.sh "make build && go test ./pkg/mcp/... -run TestTimeseries\|..."` | 0    |
| `grep -c '\[invalid_argument\]\|\[range_too_wide\]\|\[agent_unreachable\]\|\[prometheus_error\]\|\[internal\]\|\[%s\]' pkg/mcp/tools/timeseries.go` | 8 |
| `grep -nE 's\.cancelFn = nil\|mcp_registry_stopping_via_ctx' pkg/mcp/server.go`           | 2 hits |

D-28 regression baseline preserved — full `go test ./pkg/mcp/...` clean.

## NewToolResultError Sites Rewritten (D-20 Stable Codes)

All 7 existing call sites in `pkg/mcp/tools/timeseries.go` rewritten to `[code] message` prefix convention. The 8th (new) site is the validateTimeRange call introduced in Task 3.

| # | Original line | Code              | Before                                                      | After                                                                  |
| - | ------------- | ----------------- | ----------------------------------------------------------- | ---------------------------------------------------------------------- |
| 1 | 72            | invalid_argument  | `"'query' parameter is required"`                           | `"[invalid_argument] 'query' parameter is required"`                  |
| 2 | 84            | agent_unreachable | `"agent node '%s' not found in registry"`                   | `"[agent_unreachable] agent node '%s' not found in registry"`         |
| 3 | 97            | invalid_argument  | `"invalid start_time '%s': %v"`                             | `"[invalid_argument] invalid start_time '%s': %v"`                    |
| 4 | 101           | invalid_argument  | `"invalid end_time '%s': %v"`                               | `"[invalid_argument] invalid end_time '%s': %v"`                      |
| 5 | 105           | invalid_argument  | `"invalid step '%s': %v"`                                   | `"[invalid_argument] invalid step '%s': %v"`                          |
| 6 | 114           | prometheus_error  | `"prometheus query failed: %v"`                             | `"[prometheus_error] prometheus query failed: %v"`                    |
| 7 | 154           | internal          | `"failed to marshal response: %v"`                          | `"[internal] failed to marshal response: %v"`                         |
| 8 | _new_         | dynamic (be.Code) | _(none — call inserted)_                                    | `fmt.Sprintf("[%s] %s", be.Code, be.Message)` (range_too_wide / invalid_argument from validateTimeRange) |

Stable D-20 code set: `invalid_argument | range_too_wide | agent_unreachable | prometheus_error | internal`.

## D-18 Plan Deviation: Registry Shutdown via Ctx-Cancel

**CONTEXT.md D-18 wording asked for `s.registry.Stop()`** to be wired into `MCPServer.Stop`. PATTERNS.md finding #1 + RESEARCH Open Question 3 surfaced a problem: `pkg/mcp/discovery.AgentRegistry` exposes **no** Stop() method (verified at `registry.go:69-99`; the only background goroutine — `refreshAgents` loop in `Start(ctx)` — exits on `ctx.Done()`). Calling `s.registry.Stop()` would not compile.

**Path taken (PATTERNS.md option (b)):** Keep registry shutdown ctx-cancel-driven via `s.cancelFn()`, add `slog.Debug("mcp_registry_stopping_via_ctx")` to `MCPServer.Stop` immediately after `cancelFn()` so the path is visible in shutdown logs. The fixed structured key lets log aggregators alert on registry shutdown timing if needed.

**Why not add a Stop() method to AgentRegistry?** It would be dead code — the existing ctx-cancel propagation is correct and idiomatic Go. Adding an explicit Stop() that just signals the same context would obscure the actual termination path. Future contributors who want a sync-Wait barrier for the background goroutine can add `sync.WaitGroup` plus a Stop() method, but that's a Phase 7+ ergonomics polish, not a PROD-06 correctness requirement.

**Documented in three places** so the deviation isn't forgotten:

1. Top-of-file package doc in `pkg/mcp/tools/bounds.go` (next to the A1 audit note)
2. Inline comment block in `pkg/mcp/server.go` Stop body
3. This SUMMARY.md (D-18 Plan Deviation section)

## D-19 Rate-Limiting Deferral Preserved

PROD-06 explicitly does **not** introduce rate limiting. Per CONTEXT.md D-19 the MCP server is opt-in (`--enable-mcp-server`) and off-by-default; per-IP token-bucket rate limiting is deferred to v2. The hardcoded D-17 time-range bounds **bound the cascading-Prometheus-load attack surface even without rate limiting** — a runaway LLM agent hammering `query_timeseries` with `range=10y, step=1s` now gets rejected at the validator before the upstream Prometheus query is ever issued.

Promotion path documented in commit body: `x/time/rate` per-IP token bucket with hardcoded defaults if real ops surface a problem, then promote to config in a follow-on plan.

## Pitfall 8 Inclusive-Boundary Pin

`max_range` is **inclusive** at exactly 30 days. The error message reads `max_range=30d (inclusive), requested=30d 0m` (rounded to minute) so operators see the inclusivity at the failure site. Test `TestTimeseriesAcceptsExactly30d` pins this — start=now-30d, end=now, step=5m must accept (8640 points, well under 10000). 30d + 1ns rejects.

## Files Created

| File                                          | Lines | Purpose                                              |
| --------------------------------------------- | ----- | ---------------------------------------------------- |
| `pkg/mcp/tools/bounds.go`                     | ~110  | validateTimeRange + boundsError + 3 const + audit notes |
| `pkg/mcp/server_test.go`                      | ~75   | TestMCPStopIdempotent (relocated from tools/) + noopLoggerForTest helper |

## Files Modified

| File                                          | Change                                                        |
| --------------------------------------------- | ------------------------------------------------------------- |
| `pkg/mcp/tools/timeseries.go`                 | 7 NewToolResultError calls rewritten + 1 validateTimeRange call inserted |
| `pkg/mcp/tools/timeseries_bounds_test.go`     | 3 t.Skip stubs replaced with full assertions; TestMCPStopIdempotent removed (relocated) |
| `pkg/mcp/server.go`                           | Stop body: cancelFn nil-out + slog.Debug audit trace          |

## Deviations from Plan

### Documented at plan-time (not runtime deviations)

The plan itself called out the D-18 wording deviation up-front (lines 49-55 of 06-06-PLAN.md: "Plan deviation from CONTEXT.md D-18 wording"). The implementation followed the plan's stated path (b) without further deviation.

### Auto-fixed Issues

None. The plan executed cleanly:
- Audit confirmed the predicted single-arg `NewToolResultError` signature
- Audit confirmed the predicted absence of `AgentRegistry.Stop()`
- 4 / 4 tests passed on first run after edits
- `go vet ./...` clean
- Linux remote-gate green on first attempt

## Known Stubs

None. All scaffold tests un-gated (3 boundary tests + 1 idempotency test). No new stubs introduced.

## Threat Flags

None. No new trust-boundary surface introduced; the changes harden the existing MCP HTTP/stdio handler surface that was already in scope of `<threat_model>` in 06-06-PLAN.md (T-INPUT-VAL, T-DOUBLE-STOP, T-MCP-DOS — all `mitigate` or `accept (v1)` and now pinned by tests).

## Self-Check: PASSED

Commit `8dbd154` (`feat(06-06): MCP time-range bounds + structured errors + clean registry shutdown (PROD-06)`) lands all six artifacts:

| Artifact                                          | Status |
| ------------------------------------------------- | ------ |
| `pkg/mcp/tools/bounds.go`                         | FOUND  |
| `pkg/mcp/tools/timeseries.go`                     | FOUND  |
| `pkg/mcp/tools/timeseries_bounds_test.go`         | FOUND  |
| `pkg/mcp/server.go`                               | FOUND  |
| `pkg/mcp/server_test.go`                          | FOUND  |
| `.planning/phases/06-production-hardening/06-06-SUMMARY.md` | FOUND |
| Commit `8dbd154` reachable from HEAD              | FOUND  |

Truth-set assertions (post-commit):
  - `grep -c '\[code\]' pkg/mcp/tools/timeseries.go` → **8** (7 rewritten + 1 validateTimeRange call)
  - `grep -cE 's\.cancelFn = nil|mcp_registry_stopping_via_ctx' pkg/mcp/server.go` → **2**
  - Post-commit deletion check: **none** (no tracked files removed)
  - Working tree: **clean**

All success_criteria from 06-06-PLAN.md satisfied. Wave-3 sibling executors (06-04 cardinality.go/prometheus.go, 06-05 grpc_interceptor.go/grpc.go) are file-disjoint — no cross-contamination expected at orchestrator merge.
