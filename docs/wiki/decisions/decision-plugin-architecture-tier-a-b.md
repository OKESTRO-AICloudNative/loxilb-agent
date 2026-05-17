---
id: decision-plugin-architecture-tier-a-b
title: Plugin architecture phased as Tier A then Tier B
type: decision
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[plugin-architecture]]"
  - "[[driver-interface]]"
  - "[[probe-provider-interface]]"
tags: [decision, phase-7]
sources:
  - .planning/phases/07-plugin-architecture/07-CONTEXT.md
phase_introduced: 7
---

## What was decided

Phase 7 (plugin architecture) was split into two execution tiers and
sequenced. **Tier A** (PLUG-01 .. PLUG-04) landed first: the `DeviceDriver`
and `ProbeProvider` Go interfaces, the two registries with degrade-and-
continue semantics, and the plugin lifecycle state machine (Initialize →
Load → Attach → Start → Stop). **Tier B** (PLUG-05, PLUG-06, MON-01,
MON-02, MON-03) landed second, conditional on Tier A stability: the NVIDIA
driver refactor into `pkg/drivers/nvidia/`, plus three reference
ProbeProvider implementations (scheduler / memory / thermal) demonstrating
the contract works end-to-end.

## Why

Tier B is an architectural refactor — moving production code out of the
monolithic `pkg/gpumon/` into `pkg/drivers/nvidia/` and into per-probe
packages. The refactor is straightforward when the *interface* is stable
and reflexively painful when the interface is still moving. Sequencing
Tier A first locked the contract; Tier B then refactored against a fixed
target. Decoupling them also gave Phase 7 an early "this works" signal
(Tier A unit tests + a tiny golden-path integration test) without
committing to the full refactor surface. The decision allowed Tier B to
proceed only after Phases 1-6 demonstrated overall agent stability.

## Consequences

Tier A and Tier B both shipped (Phases 1-6 were stable enough). The
NVIDIA driver now lives at `pkg/drivers/nvidia/`, exposing the
`DeviceDriver` 5 core methods + 3 optional sub-interfaces (see
[[driver-interface]]). The three reference probes live at
`pkg/probes/{scheduler,memory,thermal}/` and demonstrate the
`ProbeProvider` 6-method contract (see [[probe-provider-interface]]).
Future drivers (AMD ROCm, Intel Level-Zero) plug into the registry
without touching the orchestrator; future probes follow the same pattern.
The plugin architecture concept is now the agent's central organizing
principle (see [[plugin-architecture]]).

## See also

- [[plugin-architecture]] — the architecture overview
- [[driver-interface]] — `DeviceDriver` contract
- [[probe-provider-interface]] — `ProbeProvider` contract
