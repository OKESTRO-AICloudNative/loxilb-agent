---
id: mcp-tool-diagnosis
title: MCP diagnosis tools — diagnose_issue and correlate_events
type: api
audience: [developer]
status: experimental
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[mcp-server]]"
  - "[[mcp-bounds-protection]]"
  - "[[mcp-tool-analysis]]"
tags: [api, phase-6]
sources:
  - pkg/mcp/tools/diagnosis.go:52-87
  - pkg/mcp/tools/diagnosis.go:554-579
  - pkg/mcp/tools/diagnosis.go:87-644
phase_introduced: 1
---

## What it is

Two Phase 2 MCP diagnosis tools registered together in
`pkg/mcp/tools/diagnosis.go`:

- `diagnose_issue` — accepts a free-text symptom (e.g., "high latency",
  "GPU OOM") and produces a ranked diagnosis with the supporting
  metrics it pulled to substantiate each hypothesis.
- `correlate_events` — given a time window and an optional `node`,
  fetches scheduler / memory / thermal / GPU events from the
  configured Prometheus and surfaces co-occurring spikes.

Both tools depend on `DiagnosisToolDeps` (registry + Prometheus client
+ shared `AgentAPIClient`) so they can chain into the agent's local
REST surface when finer-grained data is needed.

## Why it matters

`diagnose_issue` lets an LLM client deliver a single-call "what's wrong
with agent X right now?" workflow instead of staging a half-dozen
Prometheus queries by hand. `correlate_events` answers the
"what else happened around the time of the alert?" question by aligning
multiple event streams (scheduler context-switches, OOM kills, thermal
trips, GPU errors) on a shared time window. The combined result is
typically enough for the LLM to propose a remediation without escalating
to a human.

## How it works

**`diagnose_issue`** (`pkg/mcp/tools/diagnosis.go:52-554`):

Schema declares `node` (required) + `symptom` (required free-text) +
`time_range` (default `15m`). The handler:

1. Resolves the agent through the registry.
2. Routes the symptom string through a pattern-matcher to pick the
   relevant metric panels (e.g., "latency" → request_duration +
   schedule_duration; "OOM" → cuda_active_alloc_bytes + memory pressure
   + scheduler preemption).
3. Runs the chosen Prometheus queries (subject to
   [[mcp-bounds-protection]] bounds).
4. Returns a structured envelope with a top-level
   `diagnosis` field, a ranked list of hypotheses, and the supporting
   metric values for each.

**`correlate_events`** (`pkg/mcp/tools/diagnosis.go:554-644`):

Schema declares `start_time` + `end_time` + optional `node`. The
handler queries multiple event-counter increments
(`scheduler_events_total`, `memory_events_total`,
`thermal_events_total`, `gpu_ecc_errors_total`, etc.), bins them on a
common time axis, and identifies windows where at least two streams
spiked together. Returns the structured correlation set so the LLM can
reason about causal chains (e.g., thermal trip → throttling → latency
spike).

Both handlers convert per-Prometheus failures into
`[prometheus_error]` MCP errors per the D-20 stable envelope and
preserve the per-call agent allow-list discipline from
[[mcp-bounds-protection]].

## See also

- [[mcp-server]] — registers both tools
- [[mcp-bounds-protection]] — shared error-code convention + bounds
- [[mcp-tool-analysis]] — single-axis analyzers used as building blocks
