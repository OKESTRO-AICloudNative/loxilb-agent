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
panic returns.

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
