---
id: troubleshoot-double-prometheus-registration
title: Duplicate Prometheus collector registration in tests
type: troubleshooting
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[test-seam-discipline]]"
  - "[[prometheus-exporter]]"
  - "[[decision-test-seam-discipline]]"
tags: [troubleshooting, prometheus, phase-9]
sources:
  - pkg/gpumon/prometheus.go:627
  - pkg/gpumon/self_metrics.go:196
  - pkg/gpumon/self_metrics.go:218
phase_introduced: 9
---

## Symptom

`go test ./...` for the gpumon package panics with:
```
panic: duplicate metrics collector registration attempted
goroutine ... [running]:
github.com/prometheus/client_golang/prometheus.(*Registry).MustRegister(...)
        .../prometheus.go
```
The panic fires the second time a test calls a constructor that internally
invokes `prometheus.MustRegister(...)` against the *default* registry
(`prometheus.DefaultRegisterer`).

## Likely cause

The exporter registers its metric set via a single `MustRegister` call site
(`pkg/gpumon/prometheus.go:627`). When tests call the exporter constructor
multiple times within a single `go test` process, each call hits the same
process-global default registry — the first call succeeds, every subsequent
call panics. Phase 9 plan 09-01 established the canonical fix: tests
*always* construct the exporter against a *fresh* `prometheus.NewRegistry()`
in a helper (e.g. `ensureExporter(t)`). This is one of the four canonical
test-seam patterns (see [[test-seam-discipline]] and
[[decision-test-seam-discipline]]). When a new test is added that bypasses
the helper — for example, calling the production constructor directly — the
panic returns. Note that this Registerer-injection seam is only half of the
story — the self-metric family uses a `sync.Once` gate instead; see
[Two coexisting patterns](#two-coexisting-patterns) below.

## Two coexisting patterns

Production code uses TWO complementary patterns to solve
"register-once-per-process", not one. A new self-metric or exporter metric
must be routed through exactly one of them — never both, never neither.

Pattern (a) — **Registerer injection seam (Phase 9 plan 09-01).** The main
exporter metric set at `pkg/gpumon/prometheus.go:627` issues a single
`MustRegister(...)` call against an injectable `prometheus.Registerer`.
Production passes `prometheus.DefaultRegisterer`; tests pass a fresh
`prometheus.NewRegistry()` via the `ensureExporter(t)` / `newTestExporter(t)`
helper. This is the test-side seam — it makes per-test isolation possible
without locking, at the cost of every metric having to flow through the
constructor's `Registerer` argument.

Pattern (b) — **`sync.Once` gate (production-side mirror).** The three
PROD-03 self-metrics (`loxilb_agent_build_info`,
`loxilb_agent_uptime_seconds`, `loxilb_agent_errors_total{component}`) are
registered against the shared `prometheus.DefaultRegisterer` via
`installSelfMetrics()` at `pkg/gpumon/self_metrics.go:218`, which wraps the
three `MustRegister` calls in `selfMetricsOnce.Do(func() { ... })`
(`selfMetricsOnce sync.Once` declared at `pkg/gpumon/self_metrics.go:196`).
Effect: subsequent `NewPrometheusExporterReal()` calls in the same process
re-invoke `installSelfMetrics()` but `Do` is a no-op. This is the
production-side seam — it makes repeat exporter construction idempotent
without forcing every caller to plumb a custom `Registerer`. Tests that
want isolated self-metric registration bypass the gate by calling
`registerBuildInfo` / `registerUptime` / `registerErrorsTotal` directly
with their own registry argument (see the doc comment at
`self_metrics.go:191-195`).

The two patterns are complementary — tests rely on (a) to swap the
registry; production relies on (b) to make repeat exporter construction
safe against the default registry. When a new self-metric is added, it
MUST be registered inside `installSelfMetrics`'s `Do` block, OR routed
through the injectable `Registerer` path; never both.

## Diagnostic steps

1. **Confirm which test caused the panic.**
   ```
   go test -run TestSomething -v ./pkg/gpumon/...
   ```
   The panic backtrace pins the offending test file and line.

2. **Search for direct registry use in tests.**
   ```
   grep -rn 'prometheus.MustRegister\|DefaultRegisterer\|NewExporter(' pkg/gpumon/*_test.go
   ```
   Any test that doesn't go through the isolated-registry helper is a
   candidate offender. The legitimate path constructs a fresh registry per
   test:
   ```go
   reg := prometheus.NewRegistry()
   exp := newExporterFor(reg, ...) // accepts injectable Registerer
   ```

3. **Confirm the helper exists in the test file.**
   The canonical `ensureExporter(t)` (or `newTestExporter(t)`) helper should
   live in a `*_test.go` file. If it doesn't exist, the test author bypassed
   the test seam.

## Fix

Refactor the offending test to construct the exporter against
`prometheus.NewRegistry()` rather than the default registerer. If the
production code path doesn't accept a `prometheus.Registerer` parameter,
add a constructor variant that does (the Phase 9 plan 09-01 pattern). The
seam is small: change the registration site to take an injectable
`Registerer`, defaulting to `prometheus.DefaultRegisterer` in production
code, and pass a fresh `NewRegistry()` from tests. See
[[test-seam-discipline]] for all four canonical seam patterns and
[[decision-test-seam-discipline]] for the Phase 9.1 rationale.

## See also

- [[test-seam-discipline]] — Phase 9.1 canonical seams for hermetic tests
- [[prometheus-exporter]] — `:9090/metrics` single-registration site
- [[decision-test-seam-discipline]] — Phase 9.1 design decision
