# Phase 2: Critical Bug Fixes - Context

**Gathered:** 2026-04-24
**Status:** Ready for planning

<domain>
## Phase Boundary

Fix six correctness bugs — BUG-01 (hardcoded CPU count feeding wrong per-CPU aggregation), BUG-02 (silent JSON decode errors in API handlers), BUG-03 (air-gap-hostile local IP detection), BUG-04 (missing `!linux` stubs for two wrapper files), BUG-05 (double-lock risk in `processRTTUpdate`), BUG-06 (~202 raw `log.Printf` calls replaced with `log/slog`) — so the agent produces correct metrics on any hardware and surfaces errors visibly. Bug fixes only: no refactoring, no new features, no migration of existing logrus sites.

**Not in this phase:**
- The 4 Prometheus metrics lost with bpftime removal (Phase 2.1 METRICS-01a-d)
- `logrus → slog` mass migration (Phase 3 DEP-02)
- Broader `_stub.go` audit for every `_linux.go` file (Phase 4 STUB-01)
- `build tag` sweep beyond the two files BUG-04 names (Phase 4 STUB-02)
- Centralized config validation and library-path checks (Phase 5 CONF-04)
- gRPC interceptor / full PROD-05 error handling (Phase 6)
- MCP server hardening (Phase 6 PROD-06)

</domain>

<decisions>
## Implementation Decisions

### BUG-06 — Logger staging (log.Printf → slog)
- **D-01: Scope is raw `log.Printf` only.** Phase 2 replaces the ~202 remaining raw `log.Printf` sites (post-Phase-1) with `log/slog`. Existing `logrus` imports stay untouched in this phase; the `logrus → slog` mass migration is Phase 3 DEP-02. Logrus and slog coexist during Phase 2. Honors TIER-1-cleanup.md §2.4 scope boundary.
- **D-02: Call sites use `log/slog` directly — no project facade.** No `pkg/applog` or similar wrapper. Call sites call `slog.Info`/`slog.Warn`/`slog.Error` directly with key/value attrs. Stdlib-idiomatic; zero new package surface to maintain.
- **D-03: Default handler is `slog.NewTextHandler`, JSON selectable via existing `options.Config.Log.Format`.** Reuses the already-present `log.format` config knob (values `"text"` | `"json"`). Default `"text"` for human reading on local/dev; operators flip to `"json"` for structured logging in prod. No new config key.
- **D-04: Level assignment uses a message-content heuristic during migration.** For each `log.Printf` being rewritten: message contains `"error"` / `"failed"` / `"cannot"` → `slog.Error`; contains `"warn"` / `"slow"` / `"retry"` → `slog.Warn`; otherwise → `slog.Info`. Reviewers upgrade obvious misclassifications during PR review. Avoids the trap of "everything becomes Info and loses severity signal forever."
- **D-05: One logger initialization site.** `main.go` builds the handler once during startup (reading `options.Config.Log.Format` and level), installs it via `slog.SetDefault`, then every call site uses the default logger. Agent-wide consistency; no per-package `slog.New(...)` calls.

### BUG-03 — Air-gap IP detection
- **D-06: Interface enumeration first, DNS dial second, both best-effort.** Per TIER-1 §2.4 pseudocode: iterate `net.Interfaces()`, skip loopback and down interfaces, skip bridge-like names (`docker*`, `veth*`, `br-*`) by name prefix, take the first non-loopback IPv4 found. Fall back to `net.Dial("udp", "8.8.8.8:80")` if enumeration yielded nothing.
- **D-07: Multiple interfaces up → first-match in `net.Interfaces()` order.** Deterministic per kernel boot (matches default routing on typical GPU nodes). No sorting, no public-vs-private preference. Operators who need a specific interface can override in Phase 5 via a new config key (deferred — not a Phase 2 concern).
- **D-08: When BOTH paths fail (true air-gap, no default route) → warn and run with empty local IP.** `slog.Warn("local IP unresolved — some metrics and endpoint-reporting will be unlabeled", …)` then continue startup. Agent remains useful as a local Prometheus/gRPC source even without a resolved self-IP; loxilb receives an empty self-IP field. Rationale: observability agents MUST boot; bricking the agent on a benign network edge case is worse than a labeled-empty metric. Bug is fixed when the failure is **visible** (warn log), not when it is fatal.
- **D-09: Refactor `detectLocalIP` to accept an injectable interface-lister.** Signature roughly `func detectLocalIP(lister func() ([]net.Interface, error), dialer func() (net.IP, error)) (net.IP, error)`. Production path passes `net.Interfaces` + a closure over `net.Dial`. Unit tests pass fakes. Keeps Phase 2 tests hermetic (no real network I/O).

### BUG-02 — Decode-error counter
- **D-10: New Prometheus counter `loxilb_agent_api_decode_errors_total`.** Single metric name covering JSON HTTP handlers today and any future protobuf gRPC decode sites — the `api` prefix covers both transports without baking `grpc` or `http` into the metric name. Registered with the existing Prometheus registry in `pkg/gpumon/prometheus.go`.
- **D-11: Labels = `{endpoint, error_type}`, bounded sets only.** `endpoint` ∈ {`"health"`, `"capacity"`, …}; `error_type` ∈ {`"decode"`, `"validation"`, `"deadline"`, `"unknown"`}. No request-data, no free-form strings in labels (aligns with PROD-04 cardinality guard). TIER-1 §2.5 mitigation accepted verbatim.
- **D-12: Phase 2 scope is the JSONHandler HTTP decode sites only.** `pkg/gpumon/grpc.go:307` (`HandleHealth`) and `:328` (`HandleCapacity`) — the two sites BUG-02 and TIER-1 §2.6 cite. The file is named `grpc.go` but those handlers are HTTP-over-JSON, not protobuf gRPC. A gRPC `UnaryServerInterceptor` for protobuf decode errors is Phase 6 PROD-05 work; MCP decode sites are Phase 6 PROD-06. Counter schema is designed so both can extend later without renaming.
- **D-13: Log alongside the counter at `slog.Warn` with `endpoint` + `error` attrs.** `slog.Warn("decode error", "endpoint", "health", "error", err.Error())`. Warn level because a malformed request is a client problem; no request body in the log (avoids user-data leak).

### BUG-01 — Hardcoded CPU count
- **D-14: Replace `numCPUs := 8` at `pkg/commonmon/collectors.go:98` with `ebpf.PossibleCPU()` from `github.com/cilium/ebpf`.** NOT `runtime.NumCPU()` — per-CPU eBPF maps are sized by kernel possible CPUs, which differs from container-visible logical CPUs. Landmine confirmed at collectors.go:98: the existing TODO (`// TODO: Get actual CPU count from runtime.NumCPU()`) documents the wrong fix and must be removed or rewritten — otherwise a future contributor "closes the TODO" by reintroducing the bug.
- **D-15: Cache once at `NewNetworkCollector`, store as `c.numCPUs`.** One call to `ebpf.PossibleCPU()` at collector construction; log the value via `slog.Info("per-CPU map size", "cpus", n)` so operators can verify on startup (foreshadows CONF-05 Phase 5 startup banner). Covers the CPU-hotplug race TIER-1 §2.5 flags.

### BUG-04 — `!linux` stubs for wrapper files
- **D-16: Files live in `pkg/gpumon/`, not `pkg/aimon/`.** TIER-1-cleanup.md §2.6 lists the wrapper files under `pkg/aimon/vllm/` and `pkg/aimon/common/` — **this is wrong**. Actual locations are `pkg/gpumon/vllm_marker_monitor_wrapper.go` and `pkg/gpumon/common_probe_monitor_wrapper.go` (REQUIREMENTS.md BUG-04 is correct). Planner must follow REQUIREMENTS.md on path; treat TIER-1 §2.6 as advisory only for this one item.
- **D-17: Create `pkg/gpumon/vllm_marker_monitor_wrapper_stub.go` + `pkg/gpumon/common_probe_monitor_wrapper_stub.go` with `//go:build !linux` only.** No legacy `// +build` line. Use `_stub.go` suffix (matches STRUCTURE.md convention — `nvml_stub.go`, `types_stub.go`, `gpuebpf_stub.go` already follow it).
- **D-18: Stub methods must match linux-side exported signatures exactly.**
  - `VLLMMarkerMonitor`: `Start`, `Stop`, `Close`, `GetMetrics`
  - `CommonProbeMonitor`: `Start`, `Stop`, `Close`, `GetMetrics`, `GetStats`, `UpdatePIDFilter`
  Each stub returns zero-values / nil errors / empty structs appropriately. Verified by `GOOS=darwin go vet ./...` returning zero errors at commit close (SUCC-04).
- **D-19: Strip the dead `// go:build linux` comment at `pkg/gpumon/common_probe_monitor_wrapper.go` line 1.** Line 2 has the correct `//go:build linux` + line 3 has legacy `// +build linux` — the line-1 commented-out form is confusing noise. Remove line 1. Leave the valid line-2 tag. Legacy `// +build` on line 3 stays (pre-Phase-4 cleanup).

### BUG-05 — Double-lock risk in `processRTTUpdate`
- **D-20: Planner must audit the actual lock path before choosing a fix.** `pkg/commonmon/collectors.go:344` `processRTTUpdate` calls `c.connTracker.UpdateRTT` / `UpdateCongestion` (which own a separate mutex on `connTracker`), then `c.mu.Lock()` on `NetworkCollector` for the `rttHistogram` map mutation. The "double-lock risk" is the cross-object sequence, not nested calls on the same mutex. Planner reads both lock sites and confirms the deadlock path.
- **D-21: Minimal fix — shrink lock scope, do NOT blanket-upgrade to `sync.RWMutex`.** If the audit confirms a real risk: move the `rttHistogram` map mutation into a helper method on a small struct that owns its own mutex (e.g., `type rttHistogramTable struct { mu sync.Mutex; data map[string]*RTTStats }`). Keep `c.mu` unchanged for the rest of the file. Blanket `sync.RWMutex` upgrade is out of scope.
- **D-22: If no real risk is found** (ordering makes deadlock impossible, or the second lock is reentrant-safe): document the finding in the commit body + close BUG-05 with no code change. Honest nil-fix is acceptable.

### Testing & Commit Discipline
- **D-23: Three new unit tests in Phase 2 (all in `pkg/commonmon/` and `pkg/gpumon/` alongside their targets).**
  - `collectors_per_cpu_test.go` — feeds fake per-CPU byte arrays of length 1, 8, 64, 128 to the aggregation path; asserts totals are correct regardless of CPU count (covers BUG-01).
  - `grpc_decode_test.go` — sends malformed JSON to `HandleHealth` / `HandleCapacity`; asserts the decode counter increments with the expected `{endpoint, error_type}` labels and that a `slog.Warn` fires (covers BUG-02).
  - `detect_local_ip_test.go` in `main_test.go` (or split to `netdetect.go` + test) — exercises single-iface / multi-iface / no-iface paths through the injected lister (covers BUG-03, per D-09).
  BUG-04 is covered by the existing `GOOS=darwin go vet ./...` gate. BUG-05 uses existing `go test -race` coverage of `processRTTUpdate` if tests touch it; no new race test is required in Phase 2.
- **D-24: Broader test backfill deferred to Phase 9.** TEST-01..08 own the fresh test suite. Phase 2 ships exactly three new test files — just enough to regression-guard the bugs we fix.
- **D-25: Commit plan — 5 single-BUG commits + BUG-06 split by package.**
  1. `fix(collectors): use ebpf.PossibleCPU() for per-CPU map sizing (BUG-01)`
  2. `fix(api): count JSON decode errors (BUG-02)`
  3. `fix(net): interface enumeration primary, DNS fallback (BUG-03)`
  4. `build: add !linux stubs for gpumon wrappers (BUG-04)`
  5. `fix(net): shrink rttHistogram lock scope (BUG-05)` — or `docs(net): close BUG-05 as non-issue after audit` per D-22
  6-N. `refactor(<pkg>): migrate log.Printf to slog (BUG-06 part <k>)` — split along package boundaries (`pkg/gpumon`, `pkg/commonmon`, `pkg/aimon/vllm`, `pkg/mcp`, `main.go` + `options/`). Estimated 4-6 BUG-06 commits.
  Total Phase 2 commits: ~9-11. Every commit ends with `make build && GOOS=darwin go vet ./...` green. Matches TIER-1 §2.6 commit discipline.
- **D-26: Commit ordering — BUG-06 last.** Ordering: BUG-01 → BUG-02 → BUG-03 → BUG-04 → BUG-05 → BUG-06 batches. Logger migration touches every file, so running it last minimizes merge conflicts if earlier BUGs need rework. Every BUG-0{1..5} commit lands in the logger state it inherits (still log.Printf if that file hasn't been BUG-06'd yet); by BUG-06 close, zero raw log.Printf remains.

### Claude's Discretion
- Exact heuristic word list for D-04 level classification (start with the seeded set; planner may expand based on grep results)
- Exact name-prefix skip list for D-06 bridge filtering (`docker*`, `veth*`, `br-*` is the seed; planner audits one real node's `ip link` for anything else)
- Structure of the `rttHistogramTable` helper in D-21 (if fix path is taken) — field names, method names, placement (in-file vs new file)
- Slog attribute key naming — default to snake_case (`pod_name`, `device_id`, `error_type`) for consistency with Prometheus label style
- Whether BUG-06 per-package commit splits by directory or by file-count target (~40-50 sites per commit as a rough cap)

</decisions>

<canonical_refs>
## Canonical References

**Downstream agents MUST read these before planning or implementing.**

### Phase scope + success criteria (authoritative)
- `.planning/ROADMAP.md` §Phase 2 — Goal, requirements (BUG-01..06), 5 success criteria
- `.planning/REQUIREMENTS.md` §Critical Bug Fixes — full requirement text for BUG-01..06 (note: BUG-04 file paths in REQUIREMENTS.md are correct; TIER-1 §2.6 is wrong — see D-16)
- `.planning/PROJECT.md` §Active + §Constraints — logger preference (slog), Go 1.21+, backward-compat with gRPC API
- `.planning/STATE.md` §Accumulated Context — BUG-01 `ebpf.PossibleCPU()` research note, Phase 2 build-tag bug note on `common_probe_monitor_wrapper.go` line 1

### Implementation design (committed, referenced verbatim)
- `claudedocs/guides/documentations/TIER-1-cleanup.md` §Phase 2 (§2.1–§2.6) — executive summary, architectural design (BUG-01 container-cgroup trap, BUG-03 air-gap pseudocode), risks, implementation appendix (file-edit table, log.Printf hotspots, commit discipline). **CAVEAT:** §2.6 wrapper file paths are incorrect — follow REQUIREMENTS.md BUG-04 on locations (D-16).

### Phase 1 exit state (what Phase 2 starts from)
- `.planning/phases/01-dead-code-removal/01-CONTEXT.md` §D-13..D-19 — bpftime purge + TEST-00 reframing; confirms `testdata/golden/grpc_GetEndpointHealth.json` + `grpc_QueryCapacity.json` are the regression baseline Phase 2 must not break
- `.planning/phases/01-dead-code-removal/01-VALIDATION.md` — Phase 1 close-gate evidence (SUCC-01..06 all pass)

### Codebase baseline (read-only reference)
- `.planning/codebase/STRUCTURE.md` §`pkg/gpumon/` + §Naming Conventions — confirms `_stub.go` suffix is the existing pattern (D-17)
- `.planning/codebase/CONCERNS.md` §Hardcoded Values + §Error Handling Gaps + §Concurrency & Resource Management — maps BUG-01/02/05 to the concern entries already logged

### Source files Phase 2 edits (baseline locations, post-Phase-1)
- `pkg/commonmon/collectors.go:98` — BUG-01 hardcoded `numCPUs := 8` + misleading TODO
- `pkg/commonmon/collectors.go:344` (`processRTTUpdate`) — BUG-05 audit target
- `pkg/gpumon/grpc.go:307,:328` (`HandleHealth`, `HandleCapacity`) — BUG-02 silent decode sites (actually HTTP/JSON, not protobuf gRPC — see D-12)
- `main.go:~222` (`getExternalIP`, `getInternalIP`) — BUG-03 detection refactor target
- `pkg/gpumon/vllm_marker_monitor_wrapper.go` (line 1 `//go:build linux` — OK) — BUG-04 stub pair target
- `pkg/gpumon/common_probe_monitor_wrapper.go` (line 1 dead `// go:build linux` comment — D-19 strips it) — BUG-04 stub pair target
- `pkg/gpumon/prometheus.go` — BUG-02 counter registration site

### Test regression baseline
- `testdata/golden/grpc_GetEndpointHealth.json` + `testdata/golden/grpc_QueryCapacity.json` — captured at Phase 1 close; Phase 2 edits must not change protobuf schema (values may drift)
- `pkg/gpumon/golden_test.go` — existing harness Phase 2 extends for the new BUG-02 test

</canonical_refs>

<code_context>
## Existing Code Insights

### Reusable Assets
- **`log/slog` stdlib** — target logger; Go 1.24.0 (per go.mod) is well beyond the 1.21 requirement.
- **`github.com/cilium/ebpf`** — already imported; `ebpf.PossibleCPU()` is one line, no new dep (BUG-01).
- **`options.Config.Log.Format`** — existing config key (see `options/options.go`); reused by D-03 for text vs JSON handler selection.
- **Existing `prometheus.MustRegister` surface in `pkg/gpumon/prometheus.go`** — BUG-02 counter registration slots in with the existing pattern; no new registry plumbing.
- **`testdata/golden/grpc_*.json` + `pkg/gpumon/golden_test.go`** — Phase 1 captured the regression baseline; Phase 2's BUG-02 test extends this harness rather than creating a new one.

### Established Patterns (confirmed by grep)
- `_linux.go` / `_stub.go` naming pair for platform-specific files (STRUCTURE.md §Naming Conventions). D-17 follows this.
- `//go:build <tag>` on line 1 for build-tagged files. D-17/D-19 enforce this (no `// +build` on new files).
- `logrus` is used across `pkg/commonmon/`, `pkg/gpumon/`, `pkg/aimon/`, `pkg/mcp/` — Phase 2 does NOT touch these (D-01).
- `log.Printf` raw calls concentrate in `pkg/aimon/vllm/vllm_marker_monitor.go` (65), `pkg/gpumon/gpuebpf_linux.go` (50), and ~87 scattered across other files — hotspot table in TIER-1 §2.6.

### Integration Points
- `main.go` — logger init site for D-05; also hosts the `detectLocalIP` refactor target (BUG-03).
- `pkg/commonmon/collectors.go` `NewNetworkCollector` — D-15 cache init site for PossibleCPU.
- `pkg/gpumon/prometheus.go` — BUG-02 counter lands here, registered with the same `prometheus.DefaultRegisterer` used by the existing metrics.

### Integration Points for Verification
- `make build` (Linux) — must pass at every commit.
- `GOOS=darwin go vet ./...` — must pass at every commit (covers BUG-04 SUCC-04).
- `go test -race ./...` — must pass at phase close; catches any BUG-05 regression.
- `go test -run TestGoldenFixtures ./pkg/gpumon/...` — gRPC golden schema check; must pass at every commit.

</code_context>

<specifics>
## Specific Ideas

- **TIER-1-cleanup.md §2.6 has a wrong file path for BUG-04.** Wrapper files live in `pkg/gpumon/`, not `pkg/aimon/vllm/` + `pkg/aimon/common/`. REQUIREMENTS.md BUG-04 is correct. This is a landmine the planner must navigate — use REQUIREMENTS.md paths, not the TIER-1 ones. Surfaced as D-16 above.
- **`common_probe_monitor_wrapper.go` line 1** has a commented-out `// go:build linux` (invalid leading space) **and** line 2 has the correct `//go:build linux` **and** line 3 has legacy `// +build linux`. The actual compile-tag is line 2. D-19 strips line 1 only; legacy `// +build` on line 3 is Phase 4 STUB-02 cleanup, not Phase 2.
- **BUG-05 may be a nil-fix.** The "double-lock" phrasing in REQUIREMENTS.md suggests nested lock acquisition on `c.mu`, but reading the code (collectors.go:344–370), the only `c.mu.Lock()` is a single clean scope around a map mutation. The real risk is cross-object: `c.connTracker.UpdateRTT` / `UpdateCongestion` hold the `connTracker`'s own mutex; if any code path ever acquires `c.mu` first and then calls into the connTracker while another path acquires `connTracker.mu` then `c.mu`, that's the deadlock. D-20 requires the planner to trace this explicitly. D-22 permits closing BUG-05 with no code change if audit clears it.
- **Phase 1 TEST-00 outcome affects Phase 2 test strategy.** TEST-00 (D-19 of Phase 1) shipped only the gRPC golden fixtures — no Prometheus metric-name baseline. So the Phase 2 BUG-02 test (D-23) cannot compare against a pre-Phase-2 metric-name snapshot — it must directly assert the new counter emits with the right labels. Captured correctly in D-23.
- **Phase 2.1 is INSERTED between Phase 2 and Phase 3** (re-adds 4 bpftime metrics via kernel uprobes). Phase 2 must not touch `pkg/gpumon/prometheus.go` in ways that collide with the new metric registrations Phase 2.1 will add. BUG-02's single new counter is low-risk, but the planner should register it alongside the existing counters (not in a new block) so Phase 2.1 doesn't have to reconcile layout differences.

</specifics>

<deferred>
## Deferred Ideas

- **`logrus → slog` mass migration** — explicitly deferred to Phase 3 DEP-02 per D-01. If the logrus surface turns out to be smaller than expected during Phase 2 migration work, tech-lead may slip it into Phase 2, but the default plan keeps them separate.
- **`sync.RWMutex` blanket upgrade of `NetworkCollector.mu`** — considered and rejected (D-21). If measurement in a future phase shows reader-contention problems, revisit then; Phase 2 does a targeted fix only.
- **gRPC `UnaryServerInterceptor` for protobuf decode errors** — Phase 6 PROD-05. Counter schema (D-10/D-11) is designed to extend cleanly when that lands.
- **MCP decode error counter** — Phase 6 PROD-06. Same counter can extend or a sibling metric can be added.
- **Operator-configurable network interface name** — optional config key `agent.network_interface` for D-06. Deferred to Phase 5 CONF-02. Phase 2 uses first-match only.
- **Cached-last-known-good IP on disk** — stateful fallback considered for D-08 and rejected; operability cost outweighs the gain for the air-gap edge case.
- **Startup banner logging effective config** — Phase 5 CONF-05 scope. The `slog.Info("per-CPU map size", "cpus", n)` in D-15 is a single line that happens to preview what CONF-05 will formalize; not a scope expansion.
- **Full build-tag sweep + legacy `// +build` removal** — Phase 4 STUB-02. D-19 only strips the one dead comment line in `common_probe_monitor_wrapper.go` that's directly causing confusion today.
- **Broader `_stub.go` audit for every `_linux.go`** — Phase 4 STUB-01. BUG-04 handles the two wrapper files REQUIREMENTS.md names; STUB-01 is the catch-all sweep.

</deferred>

---

*Phase: 02-critical-bug-fixes*
*Context gathered: 2026-04-24*
