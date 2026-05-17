---
id: decision-coverage-amended-d14
title: Phase 9.1 D-14 coverage bar amendment
type: decision
audience: [developer, user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[test-seam-discipline]]"
  - "[[decision-test-seam-discipline]]"
tags: [decision, phase-9.1]
sources:
  - .planning/phases/09.1-coverage-closure-production-ready-uplift/09.1-VERIFICATION.md
  - .planning/REQUIREMENTS.md
phase_introduced: "9.1"
---

## What was decided

On 2026-05-17 the operator approved an amendment to Phase 9 D-14, the
production-readiness coverage gate. The original D-14 required 60% line
coverage on each of four categories: `vllm`, `collector`, `export`,
`plugin`. The amended D-14 keeps the 60% bar on `vllm` (achieved 67.3%)
and `collector` (achieved 68.2%) and reduces the bar to 50% on `export`
(achieved 51.5%) and `plugin` (achieved 51.6%) for the v1.0 ship. A v1.1
follow-up tracks closing the 60% bar on `export` and `plugin` once eBPF
integration testing with `CAP_BPF` + real GPU CI is in place.

## Why

The `export` and `plugin` categories include code paths that the agent's
unit tests cannot honestly exercise without a kernel-attached BPF runtime
or a real GPU. The agent's hermetic test infrastructure (the four
canonical test seams — see [[decision-test-seam-discipline]]) covers what
*can* be tested with mocks and stubs; the residual uncovered lines are the
ones that talk to the kernel and the hardware directly. Reaching 60% on
those lines requires a CI tier that provisions GPU nodes with the agent's
capability set and runs end-to-end traffic through it. That tier is
architecturally separate from unit-test scope and was not in Phase 9.1's
budget. Rather than block v1.0 on infrastructure that solves a different
problem, the amendment ships v1.0 at the achievable bar and tracks the
remaining gap as v1.1 work.

## Consequences

The v1.0 test-readiness gate is GREEN. The amendment is recorded as a
2026-05-17 line in `.planning/REQUIREMENTS.md` immediately below the
original D-14 statement, and `09.1-VERIFICATION.md` contains the
amendment's rationale and the achieved-vs-required numbers in detail.
Future doc phases (Phase 10.5 onwards) inherit the amendment — the wiki
treats 50% as the v1.0 bar for those two categories and the 60% target
as the v1.1 commitment. The amendment establishes the precedent for
operator-approved gate adjustments in this project: cite the operator
decision date, record the achieved-vs-required deltas, and document the
follow-up scope so the decision is auditable.

## See also

- [[test-seam-discipline]] — the four canonical hermetic-test patterns
- [[decision-test-seam-discipline]] — the test-seam decision record
