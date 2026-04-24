# Phase 2: Critical Bug Fixes - Discussion Log

> **Audit trail only.** Do not use as input to planning, research, or execution agents.
> Decisions are captured in CONTEXT.md — this log preserves the alternatives considered.

**Date:** 2026-04-24
**Phase:** 02-critical-bug-fixes
**Areas discussed:** BUG-06 logger staging, BUG-03 air-gap fallback, BUG-02 error counter shape, Testing + commit discipline

---

## Gray Area Selection

| Option | Description | Selected |
|--------|-------------|----------|
| BUG-06 logger staging | ~200 log.Printf sites to rewrite. Decide: full slog sweep in Phase 2 vs batch per-package vs slip logrus→slog into Phase 2. | ✓ |
| BUG-03 air-gap fallback | Interface enum primary, DNS dial fallback — but what if BOTH fail? Fail startup vs warn + run with empty IP vs config override vs cached last-known-good. | ✓ |
| BUG-02 error counter shape | New Prometheus counter for gRPC/JSON decode errors. Labels, metric name, whether to cover JSONHandler (HTTP) too. | ✓ |
| Testing + commit discipline | Unit tests in Phase 2 or defer to Phase 9? Commit granularity. | ✓ |

**Notes:** User selected all four offered gray areas. BUG-04 stub naming and BUG-01/BUG-05 implementation mechanics were folded into the "Testing + commit discipline" discussion rather than being their own areas.

---

## BUG-06 Logger Staging

### Q1: What's the BUG-06 scope in Phase 2?

| Option | Description | Selected |
|--------|-------------|----------|
| log.Printf only (Recommended) | Honor TIER-1 §2.4: replace ~202 raw log.Printf sites with slog; leave existing logrus imports alone until Phase 3 DEP-02. | ✓ |
| log.Printf + logrus migration | Collapse BUG-06 + DEP-02 together — replace everything with slog in Phase 2. | |
| log.Printf + opportunistic logrus | Mechanical log.Printf→slog pass; additionally migrate logrus files the pass already touches. | |

**User's choice:** log.Printf only (Recommended)

### Q2: How do call sites invoke the logger?

| Option | Description | Selected |
|--------|-------------|----------|
| Direct slog.Info/Warn/Error (Recommended) | Call sites import log/slog directly. No project-local facade. | ✓ |
| Thin project facade (pkg/applog or similar) | Create pkg/log with Infof/Warnf/Errorf wrappers so Phase 3 can swap backends without touching call sites. | |
| Keep logrus API, swap backend to slog | Use a logrus→slog bridge. | |

**User's choice:** Direct slog.Info/Warn/Error (Recommended)

### Q3: Default slog output format and config knob?

| Option | Description | Selected |
|--------|-------------|----------|
| Text handler, configurable via existing log.format (Recommended) | Default slog.NewTextHandler for human reading; JSON handler selected via existing options.Config.Log.Format ("text"\|"json"). | ✓ |
| JSON handler always, no text fallback | Structured JSON everywhere, including local runs. | |
| Text handler, hardcoded, Phase 5 makes it configurable | Ship Phase 2 with a fixed text handler; defer the format knob to Phase 5 CONF-02. | |

**User's choice:** Text handler, configurable via existing log.format (Recommended)

### Q4: How to assign slog levels when migrating log.Printf calls?

| Option | Description | Selected |
|--------|-------------|----------|
| Classify by message heuristic (Recommended) | Scan each log.Printf: contains "error"/"failed"/"cannot" → slog.Error; "warn"/"slow"/"retry" → slog.Warn; everything else → slog.Info. | ✓ |
| All Info, let reviewers upgrade during review | Mechanical 1:1 to slog.Info. | |
| Keep raw messages, attribute only at obvious sites | Migrate to slog.Info without adding structured key/value attrs; only the 5-10 hottest sites get attrs. | |

**User's choice:** Classify by message heuristic (Recommended)

---

## BUG-03 Air-gap Fallback

### Q1: Which interface wins when multiple non-loopback IPv4 interfaces are up?

| Option | Description | Selected |
|--------|-------------|----------|
| First match, interface index order (Recommended) | Iterate net.Interfaces() in returned order; take first non-loopback IPv4 that's Up; skip docker0/veth* by name prefix. | ✓ |
| Deterministic sorted order | Sort interfaces alphabetically by name, then first match. | |
| Prefer non-RFC1918 (public) IPs first | Public IP > private IP. | |
| Operator-configurable interface name | Add a config key (agent.network_interface). | |

**User's choice:** First match, interface index order (Recommended)

### Q2: If BOTH interface enumeration AND DNS-dial fallback fail, what should the agent do?

| Option | Description | Selected |
|--------|-------------|----------|
| Warn + run with empty IP (Recommended) | Log slog.Warn + continue startup. Agent still useful for local Prometheus/gRPC. | ✓ |
| Fail startup with clear error | Return error from main init. | |
| Cached last-known-good from disk | Persist IP to /var/lib/loxilb-agent/last_ip. | |
| Config override (agent.local_ip) | Honor a config key first; if empty, try detection; on failure, empty. | |

**User's choice:** Warn + run with empty IP (Recommended)

### Q3: Unit test scope for detectLocalIP in Phase 2?

| Option | Description | Selected |
|--------|-------------|----------|
| Inject interface provider + test 3 scenarios (Recommended) | Refactor detectLocalIP to take a small interface-lister func; unit-test single-iface / multi-iface / no-iface paths with a fake. | ✓ |
| Integration test only, deferred to Phase 9 | Phase 2 ships the code; Phase 9 TEST-04 covers it. | |
| Both — unit + smoke test on macOS | Unit test + a `go test -tags !linux` smoke test. | |

**User's choice:** Inject interface provider + test 3 scenarios (Recommended)

---

## BUG-02 Error Counter Shape

### Q1: What's the Prometheus counter metric name?

| Option | Description | Selected |
|--------|-------------|----------|
| loxilb_agent_api_decode_errors_total (Recommended) | Covers BOTH the JSON HTTP handlers and any gRPC protobuf decode path with one metric. | ✓ |
| loxilb_agent_grpc_decode_errors_total | Exactly what TIER-1 §2.6 names — but misleading because the actual decode sites are HTTP. | |
| Split: http_decode_errors + grpc_decode_errors | Two metrics, one per transport. | |

**User's choice:** loxilb_agent_api_decode_errors_total (Recommended)

### Q2: Labels on the decode-error counter?

| Option | Description | Selected |
|--------|-------------|----------|
| {endpoint, error_type} (Recommended) | endpoint ∈ {"health", "capacity", ...}; error_type ∈ {"decode", "validation", "deadline", "unknown"}. | ✓ |
| {error_type} only | Smaller series; loses per-endpoint visibility. | |
| {endpoint} only | One counter per endpoint with no bucketing by cause. | |
| No labels — single counter | Just a total. | |

**User's choice:** {endpoint, error_type} (Recommended)

### Q3: What does the error counter cover in Phase 2?

| Option | Description | Selected |
|--------|-------------|----------|
| JSONHandler HTTP decodes only (Recommended) | The two sites REQUIREMENTS.md/TIER-1 actually point at: grpc.go:307 and :328. | ✓ |
| Also wire a gRPC interceptor for protobuf decode errors | Add a UnaryServerInterceptor — pulls in PROD-05 (Phase 6) work early. | |
| Also cover the MCP server JSON decode path | Expand to pkg/mcp/ handlers — pulls in PROD-06 (Phase 6). | |

**User's choice:** JSONHandler HTTP decodes only (Recommended)

### Q4: Logging alongside the counter: what level and what payload?

| Option | Description | Selected |
|--------|-------------|----------|
| slog.Warn with endpoint + error (Recommended) | slog.Warn("decode error", "endpoint", "health", "error", err.Error()). No request body. | ✓ |
| slog.Error with full request diagnostics | Error level + include req content-type, request-ID if any. | |
| slog.Info — visibility only, no alert weight | Just observability; don't alert. | |

**User's choice:** slog.Warn with endpoint + error (Recommended)

---

## Testing + Commit Discipline

### Q1: BUG-01 caching pattern for PossibleCPU()?

| Option | Description | Selected |
|--------|-------------|----------|
| Cache once at NetworkCollector init (Recommended) | Call ebpf.PossibleCPU() in NewNetworkCollector, store as c.numCPUs, reuse on every readStatsMap. | ✓ |
| Call each readStatsMap | No struct state added. | |
| Package-level sync.Once cache | One call ever, shared across collectors. | |

**User's choice:** Cache once at NetworkCollector init (Recommended)

### Q2: BUG-05 double-lock fix — how aggressive should the planner be?

| Option | Description | Selected |
|--------|-------------|----------|
| Targeted audit + minimal fix (Recommended) | Planner audits the actual lock path. If real, shrink scope by moving rttHistogram to a struct with its own mutex. Do NOT blanket-upgrade to sync.RWMutex. | ✓ |
| Swap c.mu to sync.RWMutex everywhere | Blanket upgrade. | |
| Refactor rttHistogram into its own struct with own mutex | Clean separation of concerns; bigger diff. | |

**User's choice:** Targeted audit + minimal fix (Recommended)

### Q3: Test coverage to land in Phase 2?

| Option | Description | Selected |
|--------|-------------|----------|
| BUG-01 + BUG-02 unit tests (Recommended) | Add: NetworkCollector test for per-CPU aggregation; JSONHandler test for malformed JSON + counter. | ✓ |
| All bugs get a regression test | Add explicit tests for BUG-01/02/03/04/05. | |
| Zero new tests in Phase 2 — defer entirely to Phase 9 | Ship fixes; Phase 9 covers them. | |

**User's choice:** BUG-01 + BUG-02 unit tests (Recommended)

### Q4: Commit discipline for Phase 2?

| Option | Description | Selected |
|--------|-------------|----------|
| One commit per BUG, BUG-06 split by package (Recommended) | BUG-01..05 get one commit each; BUG-06 splits into ~4-6 commits along package boundaries. | ✓ |
| One commit per BUG, BUG-06 as one giant commit | 6 total commits. | |
| Feature-branch per bug, squash-merge to `refactoring` | Cleaner branch history; more PR ceremony. | |

**User's choice:** One commit per BUG, BUG-06 split by package (Recommended)

---

## Claude's Discretion

- Exact heuristic word list for D-04 level classification (seeded list, planner may expand)
- Exact name-prefix skip list for D-06 bridge filtering (seed: `docker*`, `veth*`, `br-*`)
- Structure of the `rttHistogramTable` helper (D-21, if fix path is taken)
- Slog attribute key naming — snake_case default for Prometheus-label parity
- BUG-06 per-package split granularity (by directory vs by ~40-50 sites per commit)

## Deferred Ideas

- logrus → slog mass migration → Phase 3 DEP-02
- sync.RWMutex blanket upgrade → rejected; revisit only on measured contention
- gRPC UnaryServerInterceptor for protobuf decode errors → Phase 6 PROD-05
- MCP decode error counter → Phase 6 PROD-06
- Operator-configurable network interface name → Phase 5 CONF-02
- Cached-last-known-good IP on disk → rejected
- Startup banner logging effective config → Phase 5 CONF-05
- Full build-tag sweep + legacy `// +build` removal → Phase 4 STUB-02
- Broader `_stub.go` audit for every `_linux.go` → Phase 4 STUB-01
