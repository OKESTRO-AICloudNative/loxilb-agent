---
id: decision-test-seam-discipline
title: Test-seam discipline (four canonical patterns)
type: decision
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[test-seam-discipline]]"
  - "[[hardware/nvml-interface-injection]]"
  - "[[vllm-marker-reconnect]]"
  - "[[troubleshoot-double-prometheus-registration]]"
  - "[[decision-wiki-vault-format]]"
tags: [decision, phase-9.1]
sources:
  - .planning/PROJECT.md
  - .planning/STATE.md
phase_introduced: "9.1"
---

## What was decided

Phase 9.1 codified four canonical test-seam patterns that any agent code
hooking into kernel or driver state MUST follow to remain hermetically
testable: (1) **`nvml.Interface` injection** — production code holds an
`nvml.Interface`, tests pass a fake; the real go-nvml binding is one
implementation; (2) **`ebpfLoad` var indirection** — production code calls
through a package-level `var ebpfLoad = realLoad`, tests reassign to a
stub returning a synthetic collection; (3) **`ringbufReader` interface** —
the ringbuf consumer takes an interface, not the concrete
`ringbuf.Reader`, so tests can drive synthetic events; (4) **`runtime.Caller(0)`
+ `bpfAssetPath` indirection** — the asset path resolves through a helper
that tests override to point at a test-fixture binary. Together they
form the agent's hermetic-test contract.

## Why

The agent's most interesting code is in the kernel-attached and
driver-attached paths — those are where the bugs live and those are
where the operator-facing behavior is decided. Without seams, the only
way to test those paths is end-to-end with a real GPU and a real kernel,
which moves test execution from a developer's laptop (seconds) to a CI
GPU tier (minutes, expensive, capacity-constrained). The four patterns
each isolate exactly one "external" dependency — NVML, BPF load,
ringbuf reads, asset paths — so unit tests can drive the production
code path against synthetic inputs with no real driver or kernel
involvement. The discipline emerged from Phase 9 (coverage closure) where
the un-seam-able sections of the codebase were obvious by their coverage
gaps; Phase 9.1 froze the patterns and rewrote the holdouts to use them.

## Consequences

Future code adding kernel-attached or driver-attached logic MUST use one
of the four patterns. New constructors take an interface or accept a
package-level var as their dependency; the production wire-up sets the
real implementation, tests set a fake. Code-review enforces the rule —
adding a direct `nvml.Init()` call, a direct `bpfLoad()` call, or a
direct `prometheus.MustRegister(...)` against the default registry is a
review block. The seams enabled the Phase 9.1 D-14 amendment (see
[[decision-coverage-amended-d14]]) — without them, 60% on `vllm` and
`collector` would have been unreachable. Concrete realizations: NVML at
[[hardware/nvml-interface-injection]], ringbuf at [[vllm-marker-reconnect]],
isolated Prometheus registry at
[[troubleshoot-double-prometheus-registration]].

## See also

- [[test-seam-discipline]] — concept-level summary
- [[hardware/nvml-interface-injection]] — pattern 1 in implementation
- [[vllm-marker-reconnect]] — pattern 3 in implementation
- [[troubleshoot-double-prometheus-registration]] — registry-seam diagnostic
