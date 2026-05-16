# Phase 9: Test Suite (narrowed) - Discussion Log

> **Audit trail only.** Do not use as input to planning, research, or execution agents.
> Decisions are captured in CONTEXT.md — this log preserves the alternatives considered.

**Date:** 2026-05-16
**Phase:** 9-test-suite-narrowed
**Areas discussed:** AWS testbed scope, Pre-existing failure policy, Plan structure & cadence, Coverage gate enforcement

---

## AWS Testbed Scope

### Q1: Does Phase 9 extend validate-l1-l4.sh to assert real-inference markers, or stay at unit-test level?

| Option | Description | Selected |
|--------|-------------|----------|
| Unit-only + Linux remote-gate | Phase 9 stays at unit-test level; real-inference assertion deferred. Zero AWS spend. | ✓ |
| Add one AWS cycle for L4 real-inference assertion | Extend harness to assert real-inference marker counts. ~$3-4 spend. | |
| Defer entirely to Phase 11 CICD | Skip both unit AWS extension AND treat real-inference assertion as Phase 11's job. | |

**User's choice:** Unit-only + Linux remote-gate

### Q2: Linux gate cadence given persistent testbed is gone

| Option | Description | Selected |
|--------|-------------|----------|
| Single AWS sweep at phase close | All plans dev on Darwin; one AWS provision+teardown cycle near phase close. ~$3-4 once. | ✓ |
| Darwin-only for Phase 9; Linux gate moves to Phase 11 | First real Linux test run is in CI. Zero AWS spend for Phase 9. | |
| AWS sweep at end of each Linux-tagged plan | Stricter D-07 honoring; ~$3-4 × ~3-5 plans. | |
| Mid-phase + phase-close sweeps | Two AWS cycles. ~$6-8 total. | |

**User's choice:** Single AWS sweep at phase close
**Notes:** User clarified scripts/remote-gate.sh exists but the original testbed was torn down at Phase 8 close — every Linux gate now requires fresh AWS infrastructure provisioning.

### Q3: Sweep instance type (after clarifying agent runs on GPU node, not LB node)

| Option | Description | Selected |
|--------|-------------|----------|
| Single g5.xlarge: build + go test -race ./... | One g5.xlarge (A10G), reuses agent's runtime substrate. ~$1-2 spot. | ✓ |
| Reuse Phase 8 4-node provision script untouched | Higher cost (~$3-4) but zero new scaffolding. | |
| Add a new minimal Phase 9 testbed script | New run-unit-tests-aws.sh, reusable. | |

**User's choice:** Single g5.xlarge: build + go test -race ./...
**Notes:** User clarified Phase 8 topology — loxilb-ebpf-agent runs on g5.xlarge GPU nodes (l3ep1, l3ep3); loxilb runs on t3.medium (llb1); client on t3.small (l3h1). Phase 9 only needs the agent's runtime substrate.

### Q4: Golden fixture assertion strictness

| Option | Description | Selected |
|--------|-------------|----------|
| Field-name + type-name match | Walk JSON; assert key + JSON-type-compatible value. Additive-tolerant. | ✓ |
| Strict key-set equality | Both directions must match. | |
| Sub-schema match + required-field list | Like option 1 plus required-field allowlist. | |

**User's choice:** Field-name + type-name match (additive-tolerant)
**Notes:** Matches Phase 1 D-03 wording exactly.

---

## Pre-existing Failure Policy

### Q1: Blanket fix-or-carry policy

| Option | Description | Selected |
|--------|-------------|----------|
| Fix all three in Phase 9 | Dedicated plan for the 3 known failures before any new tests. Cleanest signal. | ✓ |
| Fix only compile-blocker; carry runtime ones | Fix probes/memory uint16; t.Skip the other two. | |
| Carry all three as t.Skip | All three quarantined with deferred-items.md entry. | |
| Per-failure case-by-case | Decide each independently in follow-up questions. | |

**User's choice:** Fix all three in Phase 9

### Q2: Fix organization within Phase 9

| Option | Description | Selected |
|--------|-------------|----------|
| Dedicated 'pre-existing fixes' plan first | Plan 09-01 fixes all three; subsequent plans build on green baseline. | ✓ |
| Fold each fix into its owning package's TEST plan | Tighter colocation but dual-purpose plans. | |
| One plan per fix (3 plans up front) | Highest review granularity; 3 extra commits. | |

**User's choice:** Dedicated 'pre-existing fixes' plan first

### Q3: What counts as 'fixed' for runtime failures

| Option | Description | Selected |
|--------|-------------|----------|
| Root-cause analysis + targeted fix | Identify whether test or production is wrong; fix accordingly with writeup. | ✓ |
| Minimal-change to make tests pass | Smallest change to green test; risk: papers over bugs. | |
| Investigate first, then decide per-failure | Plan 09-01 first investigates, then commits or escalates. | |

**User's choice:** Root-cause analysis + targeted fix

### Q4: Newly-discovered pre-existing failures from AWS sweep

| Option | Description | Selected |
|--------|-------------|----------|
| Phase 9 fixes all surfaced pre-existing failures | Plan 09-01 may expand; budget for it. | ✓ |
| Fix only the three known today; carry newly-discovered | Predictable scope; SC1 stays soft. | |
| Triage threshold: fix small/test-side, defer production-side | Pragmatic; needs judgement at fix time. | |

**User's choice:** Phase 9 fixes all surfaced pre-existing failures

---

## Plan Structure & Cadence

### Q1: Plan organization

| Option | Description | Selected |
|--------|-------------|----------|
| 1 fixes plan + 1 plan per TEST-XX | 7 plans total: 09-01 + 09-02..06 + 09-07. | ✓ |
| Wave-based by package group | 6 waves, package-aligned; risk: wave 2 dual-purpose. | |
| Single atomic plan (Phase 8.5 style) | All test work in one plan + one commit. Unwieldy. | |
| Hybrid: fixes plan + 2-3 grouped plans | 4 plans; medium granularity. | |

**User's choice:** 1 fixes plan + 1 plan per TEST-XX

### Q2: Plan ordering (sequential vs parallel)

| Option | Description | Selected |
|--------|-------------|----------|
| Strictly sequential | 09-01 → 09-02 → ... → 09-07, one at a time. | ✓ |
| Parallel waves after 09-01 | Fan out 09-02..06 concurrently. | |
| Two waves only | 09-01 first, then 09-02..07 all parallel. | |

**User's choice:** Strictly sequential

### Q3: Commit cadence

| Option | Description | Selected |
|--------|-------------|----------|
| Single atomic commit per plan | Rollback granularity = whole plan. Phase 7/8.5 style. | ✓ |
| Commit per task within plan | Finer-grained git log; harder rollback. | |
| Two commits per plan: tests + verification | Separates code from artifacts. | |

**User's choice:** Single atomic commit per plan

### Q4: Phase-close housekeeping

| Option | Description | Selected |
|--------|-------------|----------|
| Plan 09-07 includes the doc-alignment commit | Last plan covers race audit + ROADMAP/REQ/STATE/PROJECT flips. | ✓ |
| Separate Plan 09-08 = phase-close docs | 8 plans total. | |
| Doc-alignment in the same commit as 09-07 | Functionally identical to option 1. | |

**User's choice:** Plan 09-07 includes the doc-alignment commit

---

## Coverage Gate Enforcement

### Q1: Core package mapping

| Option | Description | Selected |
|--------|-------------|----------|
| vllm=pkg/aimon/vllm + pkg/aimon/common, collector=pkg/commonmon + pkg/probes/*, export=pkg/gpumon, plugin=pkg/drivers/* + pkg/probes/* | Most literal ROADMAP mapping. | ✓ |
| Narrower: vllm=pkg/aimon/vllm, collector=pkg/commonmon, export=pkg/gpumon, plugin=pkg/drivers + pkg/probes | Cleaner boundaries; lower total LOC under gate. | |
| Decide per-package what counts (whitelist) | Most precise; risk: bikeshedding. | |

**User's choice:** Most literal mapping (includes pkg/aimon/common + pkg/probes/* shared between collector and plugin)

### Q2: Threshold strictness

| Option | Description | Selected |
|--------|-------------|----------|
| Hard gate, per-category aggregate | Each of 4 categories ≥60% combined. | ✓ |
| Hard gate, single global aggregate | 60% across union of all core packages. | |
| Aspirational target, report-only | Measure and report; below 60% carries to Phase 11. | |
| Hard gate, per-package | Every individual package ≥60%. Most rigid. | |

**User's choice:** Hard gate, per-category aggregate

### Q3: Where coverage is measured

| Option | Description | Selected |
|--------|-------------|----------|
| Darwin during dev, Linux on phase-close sweep | Hard gate enforced against Linux number. | ✓ |
| Linux-only | Only AWS sweep coverage counts. | |
| Both, must agree within ±5% | Adds rigor; //go:build linux inflates Linux number. | |

**User's choice:** Darwin during dev, Linux on phase-close sweep

### Q4: Tooling

| Option | Description | Selected |
|--------|-------------|----------|
| Makefile target + per-category script | `make test-coverage` per-category; Phase 11 inherits. | ✓ |
| Inline in `make test` | Augment existing target; slower dev iteration. | |
| External tool (go-test-coverage) | YAML config; adds dep. | |
| go.sum-tracked script in scripts/ | Hand-rolled shell wrapper. | |

**User's choice:** Makefile target + per-category script

---

## Claude's Discretion

- Fuzz target structure (TEST-03) — seed corpora and target shape at planner discretion
- Mock pattern for DeviceDriver / ProbeProvider — extend pkg/gpumon/types.go inline mocks
- deferred-items.md format — continue Phase 5/7 established pattern
- Plan executor mode — default GSD executor (single-thread; no worktree fan-out needed)

## Deferred Ideas

- L4 harness real-inference marker assertion extension — Phase 8 follow-up
- Plugin hot-reload SIGHUP — open question from Phase 5
- OpenTelemetry tracing tests — v1.0 out-of-scope
- AMD/Intel driver tests — v2
- GitHub Actions matrix wiring — Phase 11 CICD-01
