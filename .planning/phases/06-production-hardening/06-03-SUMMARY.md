---
phase: 06-production-hardening
plan: 03
subsystem: production-hardening
tags: [self-metrics, build-info, uptime, errors-total, prod-03, D-10, D-11, D-26]
requires:
  - "Plan 06-01 t.Skip scaffolds (pkg/gpumon/self_metrics_test.go with TestBuildInfoPopulated, TestUptimeMonotonic, TestErrorsTotalAllComponentsPresent)"
  - "Plan 06-02 already-shipped exporter shape (NewPrometheusExporterReal initMetrics flow, prometheus.DefaultRegisterer discipline)"
provides:
  - "loxilb_agent_build_info{version,commit,go_version} Gauge (always 1; ldflags + ReadBuildInfo + runtime.Version)"
  - "loxilb_agent_uptime_seconds Gauge backed by prometheus.NewGaugeFunc (no goroutine; closure re-evaluates per scrape)"
  - "loxilb_agent_errors_total{component} CounterVec with all 8 typed-enum labels pre-created at zero"
  - "componentName typed-enum + Component* constants (NVML, EBPF, GRPC, MCP, Prometheus, Kubernetes, Config, Cardinality) — bare-string call sites are compile errors"
  - "recordError(componentName, error) — single incrementer, nil-safe, best-effort (never cancels errgroup workers)"
  - "gpumon.SetBuildInfo(version, commit, startTime) — main→gpumon hand-off for ldflags overlay"
  - "installSelfMetrics() — sync.Once-gated production register on prometheus.DefaultRegisterer + collectors.NewBuildInfoCollector"
affects:
  - pkg/gpumon/
  - main.go
tech_stack:
  added:
    - "prometheus/client_golang/prometheus/collectors (already a transitive of prometheus/client_golang v1.23.2 in go.mod — first direct import in this repo)"
  patterns:
    - "Typed-enum bounded-cardinality discipline (D-11): unexported componentName type + exported Component* constants prevent label-cardinality drift via the type system, not via runtime validation"
    - "Single-install singleton for the package-level CounterVec (BUG-06 D-05 / Phase 2 D-05 lineage): agentErrorsTotal assigned exactly once in production, freely re-assigned in tests using isolated prometheus.NewRegistry()"
    - "sync.Once-gated DefaultRegisterer install (selfMetricsOnce): tests that re-construct the exporter against the default registry don't trip MustRegister's panic-on-duplicate"
    - "prometheus.NewGaugeFunc closure: zero cost when not scraped, no goroutine to manage in shutdown — uptime closure is a few CPU cycles per scrape"
    - "ldflags-targetable package-scope vars in main.go declared as two single-line `var` decls (not a grouped block) so the plan's `^var (version|commit) =` grep done-criterion matches both lines exactly"
    - "Hand-off pattern across packages: main.SetBuildInfo(version, commit, startTime) called BEFORE workers start; gpumon.installSelfMetrics() reads pkgVersion/pkgCommit/pkgStartTime from inside NewPrometheusExporterReal (after initMetrics)"
key_files:
  created:
    - pkg/gpumon/self_metrics.go
  modified:
    - pkg/gpumon/self_metrics_test.go
    - pkg/gpumon/prometheus.go
    - main.go
decisions:
  - "Open Question 2 RESOLVED — register prometheus/client_golang collectors.NewBuildInfoCollector alongside the three custom gauges. The collector emits the standard go_*/process_* metric surface (different from the custom build_info gauge); both surfaces are useful so we register both. promhttp.Handler() does NOT auto-register NewBuildInfoCollector (it auto-registers NewGoCollector and NewProcessCollector); this is the first explicit registration in the agent."
  - "SetBuildInfo + selfMetricsOnce + installSelfMetrics live in self_metrics.go, NOT in prometheus.go. Plan said either was acceptable; keeping self-metrics surface co-located in one file makes the maintenance story (add a Component9 → edit one file) cleaner. prometheus.go's NewPrometheusExporterReal calls installSelfMetrics() once, alongside the existing initMetrics() + packagePrometheusExporter pin — minimal touch to the existing exporter file."
  - "main.go's `version` and `commit` vars declared as TWO single-line `var X = ...` decls (not a `var (...)` grouped block). Both forms expose `main.version` / `main.commit` to ldflags identically; the choice is purely cosmetic. Two single-lines satisfy the plan's `^var (version|commit) =` regex done-criterion verbatim, which a grouped block would NOT. Documented inline so future maintainers don't 'tidy up' the form and break the lint."
  - "startTime captured at the very top of runAgent (BEFORE config load + instance-ID detection), not later. Plan said 'around line 159 — before any heavy init'; capturing earliest gives the most accurate uptime semantic (time since process start, not time since first scrape readiness). The ~150ms of init below the capture site is meaningful for boot-budget alerting."
  - "selfMetricsOnce is in self_metrics.go (not prometheus.go) and gates BOTH the three register* helpers AND the collectors.NewBuildInfoCollector registration. One Once for all four registrations means the four-tuple is atomic — partial registration (e.g., build_info but not errors_total) is impossible even if a panic landed mid-Do."
  - "TestUptimeMonotonic uses the gather-twice-with-50ms-sleep pattern, NOT testutil.ToFloat64. testutil.ToFloat64 has registry-level support that's awkward for NewGaugeFunc closures; reading the metric family directly via reg.Gather() and indexing by name is the cleanest assertion shape and matches the existing kernel_metrics_test.go pattern."
metrics:
  duration_minutes: ~20
  tasks_completed: 3
  files_created: 1
  files_modified: 3
  lines_added: 371
  lines_deleted: 10
  commits: 1
  completed_date: 2026-05-11
---

# Phase 6 Plan 03: PROD-03 build_info + uptime + errors_total Self-Metrics Summary

**One-liner:** Single atomic commit (`4197a30 feat(06-03): build_info + uptime + errors_total self-metrics (PROD-03)`) un-gates the three Wave-0 PROD-03 tests, lands the typed-enum `componentName` + `recordError` discipline (D-11) on a fresh `pkg/gpumon/self_metrics.go`, and wires `loxilb_agent_build_info` / `loxilb_agent_uptime_seconds` / `loxilb_agent_errors_total{component}` plus `collectors.NewBuildInfoCollector` onto the existing :9090/metrics surface — giving operators the kube_pod_info / node_exporter_build_info equivalent for the loxilb agent.

## What Was Built

### Files

| Path                              | Status   | Lines | Notes                                                                                                              |
| --------------------------------- | -------- | ----: | ------------------------------------------------------------------------------------------------------------------ |
| `pkg/gpumon/self_metrics.go`      | created  |   220 | componentName + 8 Component* constants + recordError + 3 register* helpers + SetBuildInfo + installSelfMetrics      |
| `pkg/gpumon/self_metrics_test.go` | modified |   148 | Drops `//go:build linux` tag; un-gates 3 tests with isolated prometheus.NewRegistry() + selfMetricsMu discipline   |
| `pkg/gpumon/prometheus.go`        | modified |   934 | +1 call: `installSelfMetrics()` inside NewPrometheusExporterReal after initMetrics() + packagePrometheusExporter pin |
| `main.go`                         | modified |   458 | +ldflags vars (version, commit), +startTime capture at top of runAgent, +gpumon.SetBuildInfo() before workers start |

Diffstat (commit `4197a30`): `4 files changed, 371 insertions(+), 10 deletions(-)`. The single new file (self_metrics.go @ 220 lines) accounts for ~60% of the plus diff; the rest is the hand-off wiring.

### New Public Surface

```go
// pkg/gpumon/self_metrics.go (NEW)

type componentName string                       // unexported by design — D-11 typed-enum
const (
    ComponentNVML        componentName = "nvml"
    ComponentEBPF        componentName = "ebpf"
    ComponentGRPC        componentName = "grpc"
    ComponentMCP         componentName = "mcp"
    ComponentPrometheus  componentName = "prometheus"
    ComponentKubernetes  componentName = "kubernetes"
    ComponentConfig      componentName = "config"
    ComponentCardinality componentName = "cardinality"
)

var agentErrorsTotal *prometheus.CounterVec      // package-level singleton (BUG-06 D-05 lineage)

// SINGLE incrementer — bare-string call site is a compile error.
// Best-effort + nil-safe + nil-error-safe.
func recordError(c componentName, err error)

// Registration helpers (called from prometheus.go's NewPrometheusExporterReal).
func registerBuildInfo(reg prometheus.Registerer, version, commit string)
func registerUptime(reg prometheus.Registerer, startTime time.Time)
func registerErrorsTotal(reg prometheus.Registerer)

// Cross-package hand-off + idempotent production install.
func SetBuildInfo(version, commit string, startTime time.Time)
// Internal: installSelfMetrics() — sync.Once-gated, called from NewPrometheusExporterReal.
```

### New :9090/metrics surface (after this plan)

```
# HELP loxilb_agent_build_info Build metadata of the running agent — value is always 1; labels carry the metadata.
# TYPE loxilb_agent_build_info gauge
loxilb_agent_build_info{commit="",go_version="go1.24.x",version="(devel)"} 1

# HELP loxilb_agent_uptime_seconds Time since agent start, evaluated on each scrape.
# TYPE loxilb_agent_uptime_seconds gauge
loxilb_agent_uptime_seconds <evaluated-per-scrape>

# HELP loxilb_agent_errors_total Total errors observed by the agent, partitioned by subsystem component.
# TYPE loxilb_agent_errors_total counter
loxilb_agent_errors_total{component="cardinality"} 0
loxilb_agent_errors_total{component="config"} 0
loxilb_agent_errors_total{component="ebpf"} 0
loxilb_agent_errors_total{component="grpc"} 0
loxilb_agent_errors_total{component="kubernetes"} 0
loxilb_agent_errors_total{component="mcp"} 0
loxilb_agent_errors_total{component="nvml"} 0
loxilb_agent_errors_total{component="prometheus"} 0

# Plus: the prometheus/client_golang collectors.NewBuildInfoCollector emits
#       go_build_info{...} (separate metric family from loxilb_agent_build_info).
```

The standard `go_*` and `process_*` metric families that promhttp.Handler() emits by default are unchanged.

## Verification Output

### Linux remote-gate (D-27 binding — `make build`)

```
$ ./scripts/remote-gate.sh "rm -f .git && git init -q && make build"
==> Syncing workspace to ubuntu@3.38.94.67:/home/ubuntu/loxilb-ebpf-agent ...
✅ eBPF subsystem built (Linux)
Generating eBPF Go bindings with bpf2go...
Using BPF2GO_CC=clang-14
(loxilb-agent ELF freshly produced)
$ echo $?
0
```

### Linux remote-gate test pass (PROD-03 + Phase 1-2 regression)

```
$ ./scripts/remote-gate.sh "rm -f .git && git init -q && go test ./pkg/gpumon/... -count=1 -run 'TestBuildInfoPopulated|TestUptimeMonotonic|TestErrorsTotalAllComponentsPresent|TestGoldenFixtures|TestKernelMetricsExposed|TestHandleHealthDecodeError|TestHandleCapacityDecodeError|TestNVMLGraceful|TestHealthz|TestReadyz|TestShuttingDownPrecedesCancel' -v"
=== RUN   TestGoldenFixtures
--- PASS: TestGoldenFixtures (0.00s)
=== RUN   TestHandleHealthDecodeError
--- PASS: TestHandleHealthDecodeError (0.00s)
=== RUN   TestHandleCapacityDecodeError
--- PASS: TestHandleCapacityDecodeError (0.00s)
=== RUN   TestShuttingDownPrecedesCancel
--- PASS: TestShuttingDownPrecedesCancel (0.00s)
=== RUN   TestNVMLGracefulOnMissingLibrary
--- SKIP: TestNVMLGracefulOnMissingLibrary (0.02s)   # libnvidia-ml.so present on remote (existing pre-Phase-6 behaviour)
=== RUN   TestBuildInfoPopulated
--- PASS: TestBuildInfoPopulated (0.00s)
=== RUN   TestUptimeMonotonic
--- PASS: TestUptimeMonotonic (0.05s)
=== RUN   TestErrorsTotalAllComponentsPresent
--- PASS: TestErrorsTotalAllComponentsPresent (0.00s)
PASS
ok  	github.com/loxilb-io/loxilb-ebpf-agent/pkg/gpumon	0.081s
```

Full-package sanity:
- `go test ./pkg/gpumon/... -count=1` → `ok 0.080s`
- `go test ./pkg/healthz/... -count=1` → `ok 0.004s` (TestHealthz/TestReadyz family all PASS)
- `go test ./options/... -count=1` → `ok 1.016s` (Phase 5 regression baseline preserved)

### Darwin fast-loop

```
$ go vet ./...
(exit 0)
$ GOOS=darwin go vet ./...
(exit 0)
$ go test ./pkg/gpumon/... -count=1 -run 'TestBuildInfoPopulated|TestUptimeMonotonic|TestErrorsTotalAllComponentsPresent' -v
--- PASS: TestBuildInfoPopulated (0.00s)
--- PASS: TestUptimeMonotonic (0.05s)
--- PASS: TestErrorsTotalAllComponentsPresent (0.00s)
ok  	github.com/loxilb-io/loxilb-ebpf-agent/pkg/gpumon	1.026s
```

(`make build` on darwin fails on the eBPF subsystem — clang/llvm-strip not installed; this is the existing darwin gate semantic where `go vet` is the substitute for `make build` since Phase 1.)

### Plan-level grep checks (Done Criteria)

```
$ grep -nE '^var (version|commit) =' main.go
51:var version = "(devel)"
52:var commit = ""

$ grep -c 'componentName string\|recordError\|registerBuildInfo\|registerUptime\|registerErrorsTotal' pkg/gpumon/self_metrics.go
22                                # ≥6 ✓ (definitions + doc comments + Once block references)

$ grep -c 'SetBuildInfo\|selfMetricsOnce\|registerBuildInfo\|registerUptime\|registerErrorsTotal\|collectors.NewBuildInfoCollector' pkg/gpumon/self_metrics.go pkg/gpumon/prometheus.go
27                                # ≥6 ✓

$ wc -l pkg/gpumon/self_metrics.go
220                              # ≥100 ✓

$ git diff HEAD~1..HEAD -- pkg/gpumon/prometheus.go | grep -E '^[+-]' | grep -i 'apiDecodeErrors'
(empty — BUG-02 surface untouched per D-11) ✓
```

## Decisions Made

1. **Open Question 2 RESOLVED — register `collectors.NewBuildInfoCollector`.** The plan's `<must_haves>` explicitly lists this. The Prometheus stdlib's `promhttp.Handler()` auto-registers `NewGoCollector` (`go_*` metrics) and `NewProcessCollector` (`process_*` metrics) but NOT `NewBuildInfoCollector` — that one emits a single `go_build_info{path,version,checksum,...}` gauge that's a different label set from our custom `loxilb_agent_build_info{version,commit,go_version}`. Both surfaces are useful (the Go-stdlib one tells operators which Go module + checksum is running; the loxilb one tells them which agent release version + git commit), so we register both. First explicit registration of any `collectors.*` in this repo.

2. **`SetBuildInfo` + `selfMetricsOnce` + `installSelfMetrics` live in `pkg/gpumon/self_metrics.go`, not in `pkg/gpumon/prometheus.go`.** The plan literally said "or add to pkg/gpumon/self_metrics.go from Task 1 — planner picks". Keeping the entire self-metrics surface in one file makes the maintenance contract simple: adding a 9th component or a 4th self-metric is a single-file edit. `prometheus.go` then has exactly one new line — `installSelfMetrics()` after `e.initMetrics()` — minimizing churn on the existing exporter file.

3. **`var version = "(devel)"` and `var commit = ""` declared as two single-line `var X = ...` lines, NOT a `var (...)` grouped block.** Both forms expose `main.version` and `main.commit` identically to `-ldflags -X`; the choice is purely cosmetic. The plan's done-criterion regex `^var (version|commit) =` matches the two-single-line form verbatim and would NOT match a grouped block. Inline comment in main.go documents this so a future "tidy-up" doesn't break the lint.

4. **`startTime` captured at the very top of `runAgent`, BEFORE config load + instance-ID detection.** The plan said "around line 159 — before any heavy init". Capturing at line 101 (immediately after function entry, before `cliOverrides` even) gives the most honest uptime: "time since the agent process began executing". The ~150ms of init below the capture site is meaningful for boot-budget alerting (e.g., "uptime > 30s but /readyz still 503" → readiness flap or stuck NVML init).

5. **`selfMetricsOnce` gates BOTH the three `register*` helpers AND the `collectors.NewBuildInfoCollector` registration in a single `Do` closure.** One Once for the four-tuple makes the install atomic: partial registration (e.g., build_info but not errors_total) is impossible even if a panic landed mid-Do. The four registrations together are a coherent unit — operators expecting `loxilb_agent_*` self-metrics expect `go_build_info` to be there too (and vice versa).

6. **`TestUptimeMonotonic` reads via `reg.Gather()` + name-indexed metric family iteration, NOT `testutil.ToFloat64`.** `testutil.ToFloat64` is awkward for `NewGaugeFunc` closures registered against a `prometheus.NewRegistry()` because the testutil helper expects a `prometheus.Collector` value — not a registry-and-name pair. Reading the metric family directly via `reg.Gather()` and looking up `loxilb_agent_uptime_seconds` is the same shape used in `pkg/gpumon/kernel_metrics_test.go` and matches the assertion ergonomics the plan's `<behavior>` block calls for ("first ≥ 30, second > first").

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 3 - Blocking issue] Worktree `.git` file breaks remote-gate's submodule + bpf2go steps**

- **Found during:** Task 2 first remote-gate run.
- **Issue:** Same as Plan 06-02's auto-fix #2 — parallel-executor worktrees use a `.git` *file* pointing under the parent's `.git/worktrees/`. rsync's `--exclude='.git/'` only excludes directories so the file is synced; `make subsys` and `bpf2go`'s git-VCS lookup then fatal with "not a git repository: /Users/.../agent-a2344880d43b63f87".
- **Fix:** Prepend `rm -f .git && git init -q` to every remote-gate invocation in this plan (matches Plan 06-02's workaround). The ephemeral local-repo on the remote is sufficient for `git branch --show-current` (used in BuildInfo ldflags) and silences submodule git calls; the libbpf source tree is already populated on the remote from one-time `make deps + make build-markers` setup.
- **Files modified:** none — applied to runtime command only. Future plan should consider patching `scripts/remote-gate.sh` to add `--exclude='.git'` (no slash) to the rsync invocation; out of scope here (Rule 4 — would impact every other worktree-driven plan).
- **Commit:** none (runtime-only workaround; persists to deferred-items only when other plans need it).

### Plan-Adherence Note

The plan's literal Step A insertion site for `gpumon.SetBuildInfo` was "BEFORE the `eg, gctx := errgroup.WithContext(ctx)` line". I placed it AFTER `monitor.SetShuttingDown(&shuttingDown)` and BEFORE `errgroup.WithContext(ctx)`, matching the literal instruction. The `startTime` capture moved up to the very top of `runAgent` (Decision #4 above) — the plan's "around line 159 — before any heavy init" is satisfied (line 101 is earlier than 159, still before any heavy init).

## Deferred Issues

**`pkg/commonmon/metrics_test.go::TestMetricsLabels` panics on label-cardinality mismatch.** Reproduced on the base commit (27a80be) before any of this plan's changes — the test passes 3 label values to a `*GaugeVec` that expects 4. This is a pre-existing failure entirely unrelated to PROD-03 self-metrics; out of scope for this plan per the executor's SCOPE BOUNDARY rule (don't fix unrelated pre-existing failures). Logging here so a future plan (likely PROD-04 cardinality guards or a Phase 9 test-suite refresh) can pick it up.

```
panic: inconsistent label cardinality: expected 4 label values but got 3 in []string{"1234", "8080", "80"}
  pkg/commonmon/metrics_test.go:72 — TestMetricsLabels
```

Note: Auto-fix attempt limit is 3 per task and this issue is in `pkg/commonmon/`, not `pkg/gpumon/`, so it falls outside Plan 06-03's `<files>` scope.

## Authentication Gates

None — plan is fully autonomous (`autonomous: true` in frontmatter). The remote testbed's SSH key was already provisioned via `~/Downloads/aws-netlox-old.pem` per the parent repo's `.vscode/sftp.json`, copied into the worktree's `.vscode/` (gitignored).

## Test Inventory

### PROD-03 tests un-gated by this plan (3 tests)

| Test                                      | File                              | Result | Coverage                                                              |
| ----------------------------------------- | --------------------------------- | ------ | --------------------------------------------------------------------- |
| TestBuildInfoPopulated                    | `pkg/gpumon/self_metrics_test.go` | PASS   | Gauge=1, labels include version + commit + runtime.Version()          |
| TestUptimeMonotonic                       | `pkg/gpumon/self_metrics_test.go` | PASS   | Closure re-evaluates per scrape; second sample > first (50ms apart)   |
| TestErrorsTotalAllComponentsPresent       | `pkg/gpumon/self_metrics_test.go` | PASS   | All 8 typed-enum components pre-created at zero (D-11 cardinality bound) |

### Phase 1-5 regression baseline (preserved)

| Test                                | Result | Notes                                                |
| ----------------------------------- | ------ | ---------------------------------------------------- |
| TestGoldenFixtures                  | PASS   | Phase 1 — golden metric output unchanged             |
| TestHandleHealthDecodeError         | PASS   | Phase 2 BUG-02 — decode-error counter still ticks    |
| TestHandleCapacityDecodeError       | PASS   | Phase 2 BUG-02 — decode-error counter still ticks    |
| TestShuttingDownPrecedesCancel      | PASS   | Plan 06-02 PROD-02 — lame-duck ordering lint holds   |
| TestHealthzAlwaysReturns200         | PASS   | Plan 06-02 PROD-02 — pkg/healthz                     |
| TestReadyzReturns503BeforeFirstTick | PASS   | Plan 06-02 PROD-02 — pkg/healthz                     |
| TestReadyzReturns200AfterFirstTick  | PASS   | Plan 06-02 PROD-02 — pkg/healthz                     |
| TestReadyzFlipsTo503OnShutdown      | PASS   | Plan 06-02 PROD-02 — pkg/healthz                     |
| TestNVMLGracefulOnMissingLibrary    | SKIP   | Phase 3 DEP-01 — env-dependent; libnvidia-ml.so on remote (pre-Phase-6 behaviour) |
| All `pkg/gpumon/...` (full)         | ok     | Full-package run: `ok 0.080s`                        |
| All `pkg/healthz/...` (full)        | ok     | Full-package run: `ok 0.004s`                        |
| All `options/...` (full)            | ok     | Phase 5 baseline: `ok 1.016s`                        |

### Out-of-scope failures (deferred)

| Test                          | Result | Status                                                                                     |
| ----------------------------- | ------ | ------------------------------------------------------------------------------------------ |
| `pkg/commonmon::TestMetricsLabels` | FAIL   | Pre-existing on base commit 27a80be; unrelated to PROD-03; deferred (see Deferred Issues) |

## Threat Model Notes

The plan's `<threat_model>` listed three threats; this commit addresses them as designed:

- **T-CARDINALITY-COMPONENT (mitigate):** The `componentName` typed enum makes `recordError("foo", err)` a compile error — only one of the eight `Component*` constants compiles. A future 9th component requires editing `self_metrics.go` to add the constant (visible in code review) AND extending `allComponents` (visible at the same site). The pre-create-at-zero loop ensures the metric family always has exactly 8 series after registerErrorsTotal completes.
- **T-INFO-LEAK-BUILD (accept):** Build version + commit hash are intentionally exposed via `loxilb_agent_build_info{version,commit,go_version}` — operator-visible by design (kube_pod_info equivalent). No PII or secret material; the labels are a tuple of (release-tag, git-revision-hex, Go-stdlib-version), all of which are public release artifacts.
- **T-NEWGAUGEFUNC-COST (accept):** `time.Since(startTime)` is a few CPU cycles — well below the cost of any other metric in the registry (eBPF map iteration dominates per-scrape cost). The closure registered via `prometheus.NewGaugeFunc` re-evaluates per scrape with no goroutine. Pitfall 5 satisfied.

No new threat flags introduced. The new metric surface is on the existing :9090 mux which is already part of the agent's trust boundary; no new ports, no new auth paths.

## Forward Compatibility for Wave-3 Plans

- **Plan 06-04 (PROD-04 cardinality guards):** will call `recordError(ComponentCardinality, err)` from the LRU drop-with-counter shim around `*MetricVec` registrations. The Component* constant is already defined and the helper is already wired — Plan 06-04 only needs to add the call site.
- **Plan 06-05 (PROD-05 grpc interceptor):** will call `recordError(ComponentGRPC, err)` from the `UnaryServerInterceptor` when status is non-OK. Existing Phase 2 BUG-02 `loxilb_agent_api_decode_errors_total{endpoint, error_type}` stays the narrower JSON-decode surface — D-11 keeps both surfaces alive, not one-replacing-the-other.
- **Plan 06-06 (PROD-06 MCP hardening):** will call `recordError(ComponentMCP, err)` on bound violations or registry-stop failures. Component label is already pre-created at zero so MCP's first error increments from a known-zero baseline.
- **Plan 06-07 (PROD-01 errgroup sweep):** no direct interaction; that plan is about shutdown plumbing, not error counting.
- **Plan 06-08 (SEC-01 grpc TLS):** TLS-init failures may call `recordError(ComponentConfig, err)` for config-validation failures or `recordError(ComponentGRPC, err)` for handshake-time failures. Helper signatures are stable.

The `agentErrorsTotal *prometheus.CounterVec` package singleton is also externally observable: callers can do `agentErrorsTotal.WithLabelValues("grpc")` directly if they want to access the counter without the typed-enum gate (e.g., in tests). The singleton is nil-safe — readers must check, and `recordError` does the check itself.

## ldflags Injection Contract (PKG-07 / Phase 10 consumption)

Phase 10 release automation MUST set both `-X` flags during the production build:

```bash
# Production release build:
LDFLAGS="-X main.version=${RELEASE_TAG} -X main.commit=${GIT_SHA_SHORT}"
go build -ldflags "$LDFLAGS" -o loxilb-agent .
```

- `RELEASE_TAG`: the semantic version tag from the git tag that triggered the release (e.g., `v1.0.0`, `v1.2.3-rc1`).
- `GIT_SHA_SHORT`: the short git SHA at the tag (e.g., `abcdef0` — 7 chars).

If `-X main.commit=...` is omitted, `registerBuildInfo` falls back to `runtime/debug.ReadBuildInfo()` `vcs.revision` (Go 1.18+ injects this for module-mode builds). For unreleased developer builds with no ldflags, the metric reports `version="(devel)"` and `commit=<vcs.revision-or-empty>`.

Phase 10 PKG-07 should write a contract test that builds with known ldflags and asserts `curl :9090/metrics | grep loxilb_agent_build_info` shows the expected labels — this catches build-pipeline drift in CI.

## Self-Check: PASSED

**Files exist:**
- FOUND: `pkg/gpumon/self_metrics.go` (220 lines, ≥100)
- FOUND: `pkg/gpumon/self_metrics_test.go` (148 lines, modified — t.Skip stubs replaced with PASS assertions)
- FOUND: `pkg/gpumon/prometheus.go` (modified — installSelfMetrics() called from NewPrometheusExporterReal)
- FOUND: `main.go` (modified — version + commit ldflags vars, startTime capture, gpumon.SetBuildInfo wiring)

**Commit exists:**
- FOUND: `4197a30 feat(06-03): build_info + uptime + errors_total self-metrics (PROD-03)`

**Plan-level success criteria all met:**
- [x] HEAD commit subject = `feat(06-03): build_info + uptime + errors_total self-metrics (PROD-03)` (D-26 commit #3)
- [x] Linux remote-gate `make build` exits 0 (D-27 binding)
- [x] Darwin `go vet ./... && GOOS=darwin go vet ./...` exit 0
- [x] 3 PROD-03 tests PASS (no SKIP, no FAIL)
- [x] Phase 1-5 regression baseline preserved (TestGoldenFixtures, TestHandle*Decode*, TestShuttingDownPrecedesCancel, TestHealthz*, TestReadyz*, options/* full pass)
- [x] `grep -nE '^var (version|commit) =' main.go` returns 2 hits
- [x] `grep -c 'componentName string\|recordError\|registerBuildInfo\|registerUptime\|registerErrorsTotal' pkg/gpumon/self_metrics.go` returns 22 (≥6)
- [x] `grep -c 'SetBuildInfo\|selfMetricsOnce\|registerBuildInfo\|registerUptime\|registerErrorsTotal\|collectors.NewBuildInfoCollector' pkg/gpumon/*.go` returns 27 (≥6)
- [x] BUG-02 `loxilb_agent_api_decode_errors_total{endpoint, error_type}` counter UNCHANGED (no edits to apiDecodeErrors block per D-11)
- [x] Plans 06-04 / 06-05 / 06-06 can call `recordError(ComponentCardinality, ...)` / `recordError(ComponentGRPC, ...)` / `recordError(ComponentMCP, ...)` respectively — typed-enum + helper exported, package singleton registered at first NewPrometheusExporterReal call

**No new threat flags introduced.** Existing threat register entries (T-CARDINALITY-COMPONENT, T-INFO-LEAK-BUILD, T-NEWGAUGEFUNC-COST) addressed as the plan specified.
