# Project State

## Project Reference

See: .planning/PROJECT.md (updated 2026-03-29)

**Core value:** Reliably collect GPU metrics, correlate with inference stages, and expose actionable health data to loxilb -- with clean architecture extensible to NPU/IPU hardware.
**Current focus:** Phase 1: Dead Code Removal

## Current Position

Phase: 1 of 11 (Dead Code Removal)
Plan: 0 of TBD in current phase
Status: Ready to plan
Last activity: 2026-03-29 -- Roadmap expanded to 11 phases covering 62 requirements (added K8s Integration, Packaging & Distribution)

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

- [Roadmap]: 11-phase structure derived from 62 requirements -- dead code first, plugin architecture after hardening, K8s integration, packaging, then CI/CD last
- [Roadmap]: BUILD + STUB merged into Phase 4; K8s Integration (Phase 8) after Plugin Architecture; Packaging (Phase 10) after Tests
- [Research]: Use ebpf.PossibleCPU() not runtime.NumCPU() for per-CPU map sizing (BUG-01)
- [Research]: bpftime removal requires full grep audit before any file deletion (36+ tentacles in core files)

### Pending Todos

None yet.

### Blockers/Concerns

- Phase 1 critical path: bpftime has 36+ references in gpuebpf_linux.go beyond the 3 dedicated files -- incomplete removal causes silent runtime failures
- Phase 3 research needed: bpf2go migration for vLLM monitor and common probe eBPF programs needs per-program CO-RE compatibility verification
- Phase 7 sequencing: Plugin architecture is NEW functionality on a cleanup milestone -- must follow after all hardening is complete
- Phase 8 complexity: Fleet controller is a new binary/service -- needs careful architecture (gRPC between controller and agents)
- Phase 10 scope: Helm chart + install script + release automation is significant infrastructure work

## Session Continuity

Last session: 2026-03-29
Stopped at: Roadmap created, ready to plan Phase 1
Resume file: None
