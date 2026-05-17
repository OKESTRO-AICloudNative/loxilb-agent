---
id: decision-degrade-and-continue
title: Degrade-and-continue on plugin failure
type: decision
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[degrade-and-continue]]"
  - "[[plugin-health-gauge]]"
tags: [decision, phase-7]
sources:
  - .planning/phases/07-plugin-architecture/07-CONTEXT.md
phase_introduced: 7
---

## What was decided

Phase 7 D-06 made plugin-Initialize failure non-fatal. When a `DeviceDriver`
or `ProbeProvider` returns an error from its `Initialize(...)` call, the
registry marks that plugin with `state=failed`, sets the corresponding
`agent_plugin_health{name="<plugin>", state="failed"} 1` gauge value, and
the agent continues without it. The same applies to `Load` and `Attach`
failures further down the lifecycle. The agent process never refuses to
start because a single plugin failed; the agent only refuses to start
when the *core* (errgroup, options loader, gRPC server) cannot bring
itself up.

## Why

The agent runs in heterogeneous environments: GPU nodes with NVIDIA, CPU-only
nodes with no driver, mixed clusters where some pods have CUDA bind-mounted
and others don't, CI runners with kernel-too-old, edge devices with
restricted capabilities. A strict "all plugins must Initialize successfully"
rule would crash-loop the agent on any non-trivial fleet. Degrade-and-continue
fits the reality that the agent is a *fleet observer*, not a per-host
correctness checker — emitting "this plugin failed" via a gauge is more
useful than emitting "this node refused to start" via a crash.

## Consequences

`agent_plugin_health` is the canonical alerting signal for plugin failures
(see [[plugin-health-gauge]]). Operators alert on `state="failed"` rather
than on agent exit codes. The semantics also propagate: a probe's Sink
errors don't tear down the agent, the registry just stops dispatching to
that Sink. The Phase 7 D-07 `plugin_health` gauge is registered with an
LRU-bypass path (see [[plugin-health-gauge]]) precisely so this signal is
never silently dropped under cardinality pressure. Concrete realization
in [[degrade-and-continue]].

## See also

- [[degrade-and-continue]] — the policy in implementation form
- [[plugin-health-gauge]] — the alerting signal
