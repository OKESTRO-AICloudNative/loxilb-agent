---
gsd_state_version: 1.0
milestone: v1.0
milestone_name: milestone
status: planning
stopped_at: Phase 1 CONTEXT.md extended with D-13..D-18 (bpftime grid-analysis metrics gap — Option A)
last_updated: "2026-04-22T07:18:07.824Z"
last_activity: 2026-04-21 -- Phase 1 context discussion captured 12 decisions across TEST-00 scope, grep verification, DEAD-04 stub handling, and scope edges. See .planning/phases/01-dead-code-removal/01-CONTEXT.md (local, gitignored)
progress:
  total_phases: 12
  completed_phases: 0
  total_plans: 8
  completed_plans: 0
  percent: 0
---

# Project State

## Project Reference

See: .planning/PROJECT.md (updated 2026-03-29)

**Core value:** Reliably collect GPU metrics, correlate with inference stages, and expose actionable health data to loxilb -- with clean architecture extensible to NPU/IPU hardware.
**Current focus:** Phase 1: Dead Code Removal

## Current Position

Phase: 1 of 11 (Dead Code Removal)
Plan: 0 of TBD in current phase
Status: Context gathered — ready for planning
Last activity: 2026-04-21 -- Phase 1 context discussion captured 12 decisions across TEST-00 scope, grep verification, DEAD-04 stub handling, and scope edges. See .planning/phases/01-dead-code-removal/01-CONTEXT.md (local, gitignored)

Progress: [░░░░░░░░░░] 0%

## Performance Metrics

**Velocity:**

- Total plans completed: 0
- Average duration: -
- Total execution time: 0 hours

**By Phase:**

| Phase | Plans | Total | Avg/Plan |
|-------|-------|-------|----------|
| - | - | - | - |

**Recent Trend:**

- Last 5 plans: none yet
- Trend: N/A

## Accumulated Context

### Decisions

Decisions are logged in PROJECT.md Key Decisions table.
Recent decisions affecting current work:

- [Roadmap]: 11-phase structure derived from 64 requirements -- dead code first, plugin architecture after hardening, K8s integration, packaging, then CI/CD last
- [Roadmap]: BUILD + STUB merged into Phase 4; K8s Integration (Phase 8) after Plugin Architecture; Packaging (Phase 10) after Tests
- [Research]: Use ebpf.PossibleCPU() not runtime.NumCPU() for per-CPU map sizing (BUG-01)
- [Research]: bpftime removal requires full grep audit before any file deletion (36+ tentacles in core files)
- [Review 2026-03-30]: K8S-01 scoped down from full auto-discovery to K8s label enrichment (resolves FEATURES.md anti-feature contradiction)
- [Review 2026-03-30]: K8S-02 v1 approach is reference InitContainer spec (not auto-injection); Mutating Webhook deferred to v2
- [Review 2026-03-30]: TEST-00 added as Phase 1 pre-work — capture gRPC golden fixtures before any code deletion
- [Review 2026-03-30]: PKG-03 scoped to amd64-only initially; ARM64 is follow-on due to CGO NVML cross-compilation complexity
- [Review 2026-03-30]: Phase 7 split into Tier A (interfaces+registration) and Tier B (NVIDIA refactor, conditional on Phases 1-6 stability)
- [Review 2026-03-30]: K8S-00 added — fleet controller architecture design doc required before K8S-04/05/06 planning
- [Review 2026-03-30]: BUG-04 stubs must have identical method signatures, not just exist; new stubs use `//go:build` only

### Pending Todos

- [ ] Capture gRPC API golden fixtures (TEST-00) before Phase 1 code deletion begins
- [ ] Verify bpf2go per-program CO-RE compatibility before Phase 3 migration
- [ ] Assess whether dual correlator (EventCorrelator + CrossLayerCorrelator) is necessary or can be simplified
- [ ] Review mcp-go v0.43.2 → v0.46.0 API diff for breaking changes before DEP bump
- [ ] Fleet controller architecture design doc (K8S-00) must be completed before K8S-04/05/06 planning

### Blockers/Concerns

- Phase 1 critical path: bpftime has 36+ references in gpuebpf_linux.go beyond the 3 dedicated files -- incomplete removal causes silent runtime failures. Makefile `deps` target (lines 204-236) also references LLVM-17/Boost as bpftime deps.
- Phase 1 pre-work: TEST-00 golden fixtures MUST be captured before any code deletion (PITFALLS.md Pitfall 6)
- Phase 2 build tag bug: common_probe_monitor_wrapper.go line 1 has `// go:build linux` (invalid space) — silently ignored by Go compiler
- Phase 3 research needed: bpf2go migration for vLLM monitor and common probe eBPF programs needs per-program CO-RE compatibility verification
- Phase 3→4 interaction: go-nvml (DEP-01) still uses CGO internally; NVML stub pattern may become partially redundant — coordinate with STUB-01
- Phase 7 two-tier scope: Tier A (PLUG-01/02/03/04 — interfaces, registration, graceful degradation) is cleanup-compatible. Tier B (PLUG-05/06 — refactor NVIDIA into plugin) is architectural redesign that proceeds ONLY if Phases 1-6 completed cleanly. If earlier phases had significant rework, Tier B defers to future milestone.
- Phase 8 K8S-01: Scoped down from full auto-discovery to K8s label enrichment (FEATURES.md anti-feature resolution)
- Phase 8 K8S-02: Auto-injection requires Mutating Admission Webhook — v1 provides reference spec, webhook is v2
- Phase 8 K8S-04/05/06: Fleet controller is a new binary/service -- needs architecture design doc before planning (gRPC schema, data store, failure handling)
- Phase 10 PKG-03: ARM64 multi-arch with CGO NVML is complex — scoped to amd64-only initially
- Phase 10 scope: Helm chart + install script + release automation is significant infrastructure work

## Session Continuity

Last session: --stopped-at
Stopped at: Phase 1 CONTEXT.md extended with D-13..D-18 (bpftime grid-analysis metrics gap — Option A)
Resume file: --resume-file

**Planned Phase:** 01 (Dead Code Removal) — 8 plans — 2026-04-21T14:10:35.511Z
