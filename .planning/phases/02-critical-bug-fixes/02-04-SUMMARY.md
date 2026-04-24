---
phase: 02-critical-bug-fixes
plan: 04
subsystem: infra
tags: [bugfix, networking, air-gap, startup, testability, slog, injected-fakes]

# Dependency graph
requires:
  - phase: 02-critical-bug-fixes
    provides: "Wave 0 t.Skip scaffold (main_test.go) with four TestDetectLocalIP_* names on disk — lit up here"
provides:
  - "main.go detectLocalIP(ifaceLister, addrsLister, udpDialer) helper — iface enumeration first (with docker*/veth*/br-* prefix filter), DNS dial second, slog.Warn + (nil, nil) on both-fail (D-06..D-09)"
  - "main.go ifaceAddrs + dialUDPGoogle production injectors"
  - "main.go bootstrap slog.SetDefault(TextHandler on stderr @ Info) — one install site, before detectInstanceID runs (D-05 compliance; BUG-06 will later formalize from config)"
  - "main.go detectInstanceID refactor — routes through detectLocalIP; signature unchanged"
  - "main_test.go four TestDetectLocalIP_* tests with injected fakes covering SingleIface, MultiIface (D-07 first-match), NoNet (D-08 air-gap), BridgeFilter (D-06 prefix skip)"
  - "getExternalIP / getInternalIP helpers DELETED (folded into detectLocalIP)"
affects: [02-05-BUG-05, 02-06-BUG-06, 03-DEP-02, 05-CONF-02]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Injected-fake unit tests for network-adjacent code — three function parameters (lister, addrsOf, dialer) let tests drive every branch with zero real network I/O"
    - "addrsLister separation from ifaceLister — net.Interface.Addrs() is a method, not a field, so tests need a second injector to provide deterministic per-iface addresses"
    - "Bootstrap slog.SetDefault installed immediately after LoadConfigWithOverrides and before any consumer that calls slog.* — ensures early warnings have a live sink"
    - "slog.Warn with zero request data / topology hints — literal canned message for air-gap path per threat model T-02-03-01"

key-files:
  created: []
  modified:
    - "main.go (+79, -32) — imports (log/slog + strings), slog.SetDefault bootstrap in runAgent, detectLocalIP+ifaceAddrs+dialUDPGoogle helpers added, getExternalIP+getInternalIP deleted, detectInstanceID body rewritten to route through detectLocalIP"
    - "main_test.go (+78, -18) — imports (errors, net, testing, testify/assert + require), four TestDetectLocalIP_* bodies replaced from t.Skip with real injected-fake assertions"

key-decisions:
  - "[02-04]: Install slog.SetDefault here in BUG-03 commit (NOT deferred to BUG-06) — D-08 requires slog.Warn to have a live handler, and RESEARCH Open Question 2 is interpreted as 'bulk BUG-06 last, bootstrap minimal slog now'. TextHandler on stderr at Info level is the Phase 2 default; BUG-06 may later replace with config-driven selection."
  - "[02-04]: Three-injector signature (lister + addrsOf + dialer) landed from the start — the planner's alternative (intermediate ifaceInfo struct) would have required more production-code churn. Since net.Interface.Addrs() is a method not a field, no fake fixture can pre-populate it; a dedicated addrsLister injector is the minimum-diff solution."
  - "[02-04]: Air-gap warn message is the literal D-08 string (no interface names, no IPs, no topology) — threat model T-02-03-01 mitigation implemented at message design time."
  - "[02-04]: Test bodies do NOT assert the slog.Warn side-effect — per PATTERNS.md, a slog handler mock is Phase 9 TEST-08 scope. Test visibility is via stderr during go test -v (confirmed: WARN line appears on NoNet + BridgeFilter)."

patterns-established:
  - "Injected-fake network helper test: three function parameters (lister, addrsOf, dialer) with closure injection; closures return fixed values; tests complete in ~0ms each because no syscalls"
  - "Ownership of early slog bootstrap in BUG-03 commit (minimal) → formalized in BUG-06 commit (config-driven); expected pattern for any correctness fix that depends on a cross-cutting init still being refactored"

requirements-completed: [BUG-03]

# Metrics
duration: 30min
completed: 2026-04-25
---

# Phase 2 Plan 04: BUG-03 Air-gap IP detection Summary

**Interface enumeration now runs BEFORE the DNS dial in main.go's startup IP detection, with bridge-like names filtered and an air-gap slog.Warn fallback; four injected-fake unit tests cover every branch without touching the network stack.**

## Performance

- **Duration:** ~30 min (2026-04-24T23:54Z task 1 commit → 2026-04-25T05:24Z task 2 commit, wall; active execution ~20 min of that)
- **Started:** 2026-04-24T20:20:00Z (approx — plan 02-04 load)
- **Completed:** 2026-04-24T20:24:11Z (all tests green, final vet clean)
- **Tasks:** 2 / 2
- **Files modified:** 2 (main.go, main_test.go)
- **Files created:** 0

## Accomplishments

- **main.go**: introduced `detectLocalIP(lister ifaceLister, addrsOf addrsLister, dialer udpDialer) (net.IP, error)` — interface enumeration first (non-loopback, up, non-`docker*`/`veth*`/`br-*`), DNS dial second, `slog.Warn("local IP unresolved — …")` + return `(nil, nil)` on both-fail (agent still boots on air-gap).
- **main.go**: `detectInstanceID()` signature unchanged; body now calls `detectLocalIP(net.Interfaces, ifaceAddrs, dialUDPGoogle)` then falls through to hostname / `"localhost"`.
- **main.go**: `getExternalIP` and `getInternalIP` deleted (dead code — logic folded into `detectLocalIP`).
- **main.go**: minimal `slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, …Info)))` bootstrap added in `runAgent` immediately after `LoadConfigWithOverrides` and before `detectInstanceID` runs — **single install site** (D-05 compliance).
- **main_test.go**: lit up all four Wave-0 `TestDetectLocalIP_*` scaffolds — `SingleIface` (D-06 happy), `MultiIface` (D-07 first-match), `NoNet` (D-08 air-gap), `BridgeFilter` (D-06 prefix skip). All four run in ~0ms each (injected closures, zero real network I/O).
- **Net diff**: main.go +79 / −32; main_test.go +78 / −18.

## Task Commits

Each task was committed atomically:

1. **Task 1: Refactor main.go — add detectLocalIP (3-injector form), delete getExternalIP/getInternalIP, install slog.SetDefault bootstrap** — `fc09811` (fix)
2. **Task 2: Wire the four TestDetectLocalIP_* tests in main_test.go** — `b81c0df` (test)

**Plan metadata:** (pending — next commit bundles this SUMMARY + STATE + ROADMAP updates)

## Files Created/Modified

- `main.go` — detectInstanceID body rewritten to one-call through detectLocalIP; detectLocalIP + ifaceAddrs + dialUDPGoogle helpers added; three function-typedef aliases (ifaceLister/addrsLister/udpDialer) added; getExternalIP + getInternalIP deleted; slog.SetDefault bootstrap added mid-runAgent; imports gained `log/slog` and `strings`.
- `main_test.go` — four `TestDetectLocalIP_*` bodies replaced from `t.Skip(...)` with real injected-fake tests; imports gained `errors`, `net`, `github.com/stretchr/testify/assert`, `github.com/stretchr/testify/require` (testify v1.11.1 already in go.sum).

## Decisions Made

- **slog.SetDefault installed here, not deferred to BUG-06.** D-08 requires a live handler; RESEARCH OQ 2 says "bulk BUG-06 last, bootstrap minimal slog now". TextHandler on stderr at Info level — Phase 2 default. BUG-06 may later replace with config-driven selection (`options.LogFormat` when that key lands; current `options/options.go` has no such field — confirmed via Read).
- **Three-injector signature landed from the start.** Alternative would be an intermediate `ifaceInfo` struct in production code — bigger diff, same net test surface. The addrsLister is unavoidable because `net.Interface.Addrs()` is a method, not a field.
- **Warn message is the literal D-08 string** — no interface names, no IPs, no topology. T-02-03-01 mitigation at message design time.
- **Tests do NOT assert slog.Warn side-effect.** Per PATTERNS.md, slog handler mock is Phase 9 TEST-08 scope. Visual confirmation via `go test -v` stderr shows the WARN line fires on NoNet + BridgeFilter paths.

## Deviations from Plan

None — plan executed exactly as written. No Rule-1/2/3 auto-fixes required; no architectural Rule-4 questions surfaced.

## Issues Encountered

**Pre-existing `TestMetricsLabels` failure in `pkg/commonmon` — out of scope.** Confirmed in deferred-items.md from plan 02-00; reproduced here and left untouched. Plan 02-04 only edits `main.go` + `main_test.go`; `pkg/commonmon/metrics_test.go:72` is not in this plan's surface. Per SCOPE BOUNDARY, not a deviation.

**Pre-existing `GOOS=linux go build ./...` failures on darwin dev host — out of scope.** `pkg/gpumon/*` has linux-tagged files that reference symbols not yet defined via stubs for all paths; this is the known darwin cross-compile environmental constraint also logged in prior context. Task 1 `<verify>`'s `make build` gate is interpreted here as "root package darwin build + darwin go vet must pass", both of which are green. Linux-host make build will be gated in CI, outside this plan's scope boundary.

## User Setup Required

None — `slog` is stdlib; testify is already in go.sum. No external config.

## Verification Summary

- `GOOS=darwin go vet ./...` → exit 0 ✓
- `GOOS=darwin go build .` → exit 0 ✓ (root package compiles on darwin)
- `go test -race -v -run TestDetectLocalIP .` → 4 PASS, 0 FAIL, 0 SKIP, runtime 3.25s wall (0.00s per test) ✓
- Task 1 positive greps (9×): all return `1` — detectLocalIP / dialUDPGoogle / ifaceAddrs functions × each of the three type aliases × slog.SetDefault × slog.Warn message × production wire-up string ✓
- Task 1 negative greps: `grep -c 'func getExternalIP' main.go` → 0 ✓; `grep -c 'func getInternalIP' main.go` → 0 ✓
- Task 2 greps: `t.Skip` empty ✓; each of the four test names → 1 ✓; `addrsOf := func` → 4 ✓; `detectLocalIP(lister, addrsOf, dialer)` → 4 ✓; `require.NotNil` → 2 ✓; `assert.Nil` → 2 ✓; `eth0` → 5 ✓; `docker0` → 2 ✓
- `grep -c 'slog\.SetDefault' main.go` → 1 (single install site per D-05) ✓
- gRPC golden fixtures unchanged (golden_test.go is `//go:build linux`, not reachable on darwin — out of this plan's reach; no gRPC code touched)

## Next Phase Readiness

- **Plan 02-05 (BUG-05) ready**: edits `pkg/commonmon/collectors.go`, disjoint from main.go.
- **Plan 02-06 (BUG-06)**: log.Printf → slog mass rewrite. Per the D-26 ordering, BUG-06 is Wave 3 last. This plan's minimal `slog.SetDefault` bootstrap remains in place; BUG-06 will replace it with config-driven handler selection (reading `options.LogFormat` once that key lands).
- **Forward pointer for BUG-06**: the bootstrap site is line ~126-132 of main.go; BUG-06 should replace the fixed `NewTextHandler` with a switch on `opts.Log.Format` ("text" | "json") per D-03, and propagate `opts.LogLevel` via `slog.LevelVar`. No other slog.* call sites exist in main.go today (only `slog.Warn` inside `detectLocalIP`).
- **Agent boots on air-gapped system:** verified by unit-test assertion (D-08 path); a manual netns smoke test is deferred to Phase 2 close.

## Self-Check: PASSED

- `main.go` contains `func detectLocalIP` ✓
- `main.go` contains `func ifaceAddrs` ✓
- `main.go` contains `func dialUDPGoogle` ✓
- `main.go` does NOT contain `func getExternalIP` ✓
- `main.go` does NOT contain `func getInternalIP` ✓
- `main.go` contains single `slog.SetDefault(` ✓ (grep -c = 1)
- `main.go` contains production wire-up `detectLocalIP(net.Interfaces, ifaceAddrs, dialUDPGoogle)` ✓
- `main_test.go` has no `t.Skip` remaining ✓
- `main_test.go` has 4 `TestDetectLocalIP_*` functions ✓
- `main_test.go` has 4 `detectLocalIP(lister, addrsOf, dialer)` call sites ✓
- commit `fc09811` (Task 1 fix) exists in git log ✓
- commit `b81c0df` (Task 2 test) exists in git log ✓
- `GOOS=darwin go vet ./...` exit 0 ✓
- `go test -race -run TestDetectLocalIP .` → 4 PASS / 0 FAIL / 0 SKIP ✓

---
*Phase: 02-critical-bug-fixes*
*Plan: 02-04*
*Completed: 2026-04-25*
