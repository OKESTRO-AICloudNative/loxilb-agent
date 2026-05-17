---
id: decision-event-correlator-simplification
title: EventCorrelator simplification (net -400 LOC)
type: decision
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[event-correlator-slim]]"
  - "[[vllm-lifecycle-metrics]]"
tags: [decision, vllm, phase-8.5]
sources:
  - .planning/phases/08.5-cross-layer-correlation-simplification/08.5-CONTEXT.md
phase_introduced: "8.5"
---

## What was decided

Phase 8.5 deleted the 269-line `CrossLayerCorrelator` package outright (zero
callers, never wired) and slimmed the surviving `EventCorrelator` from
466 lines to ~40. After the simplification, `EventCorrelator` is a thin
counter over the vLLM lifecycle event stream — it increments
`vllm_active_requests` on enqueue and decrements on complete, with the
phase histograms maintained alongside. There is no cross-layer correlation
state, no in-memory join across CUDA and vLLM streams, no PID-to-pod
attribution beyond what the marker monitor itself emits.

## Why

The original correlator was speculative. It was designed to join CUDA
kernel-launch events with vLLM phase events to produce per-request GPU
attribution, but loxilb (the only consumer of the agent's gRPC API) never
asked for that signal — loxilb routes on endpoint health + capacity, not
on per-request GPU breakdown. The correlator was ~700 lines of state
management, eviction policies, and join logic that fed no consumer. Phase
9's coverage-closure work flagged it explicitly: spending engineering
budget testing a feature with zero callers is wasteful. Cutting it
dropped the surface area Phase 9 had to honestly test from ~700 lines to
~40, freed three Prometheus metric families from the agent's namespace,
and left `vllm_active_requests` (the only correlator output anyone
actually used) intact.

## Consequences

`vllm_active_requests` is unchanged externally — operators and dashboards
see the same series. The agent's vLLM-side code path is `~17:1 net delete`
(deleted lines ÷ added lines). Phase 9 tested the slim
`EventCorrelator` thoroughly (one of the four canonical hermetic-test
patterns — see [[decision-test-seam-discipline]]). Future work that needs
cross-layer correlation must motivate the correlator with a concrete
consumer; bringing back the speculative version is a non-starter without
new requirements. See [[event-correlator-slim]] for the slim
implementation and [[vllm-lifecycle-metrics]] for the surviving counter
contract.

## See also

- [[event-correlator-slim]] — the slim implementation
- [[vllm-lifecycle-metrics]] — the surviving counter contract
