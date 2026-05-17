---
id: mcp-tool-analysis
title: MCP analysis tools — latency, GPU utilization, memory leak
type: api
audience: [developer]
status: experimental
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[mcp-server]]"
  - "[[mcp-bounds-protection]]"
  - "[[mcp-tool-querytimeseries]]"
tags: [api, phase-6]
sources:
  - pkg/mcp/tools/analysis.go:44-69
  - pkg/mcp/tools/analysis.go:200-224
  - pkg/mcp/tools/analysis.go:342-366
  - pkg/mcp/tools/analysis.go:69-508
phase_introduced: 1
---

## What it is

Three Phase 2 MCP analysis tools registered together in
`pkg/mcp/tools/analysis.go`:

- `analyze_latency_breakdown` — decomposes inference latency into
  phases (schedule / prefill / decode / sample) and identifies the
  dominant contributor.
- `analyze_gpu_utilization` — checks GPU utilization vs memory headroom
  to call out under- or over-subscribed devices.
- `detect_memory_leaks` — looks for monotonic growth in
  `cuda_active_alloc_bytes` over a tunable window and threshold.

All three accept a `threshold_mb` parameter for the memory-leak
detector; when omitted, the value falls back to
`Thresholds.MCPAnalysisMemoryMB` (Phase 5 CONF-02 default `100`).

## Why it matters

These tools translate ad-hoc PromQL pipelines an experienced SRE would
type by hand into one-call structured tools an LLM can compose. The
analysis tools share the [[mcp-bounds-protection]] guards on time
windows so a wide query cannot saturate Prometheus, and they return
machine-readable verdicts (`dominant_phase`, `is_under_utilized`,
`leak_suspected`) the LLM can branch on without re-parsing the
underlying numeric series.

## How it works

**`analyze_latency_breakdown`** (`pkg/mcp/tools/analysis.go:44-200`):

Schema declares `node` (required) + `time_range` (default `1h`). The
handler fans out four Prometheus range queries
(`vllm_schedule_duration_seconds`, `vllm_prefill_duration_seconds`,
`vllm_decode_duration_seconds`, `vllm_sample_duration_seconds`), sums
each, computes the dominant phase, and returns the breakdown +
percentage contribution per phase. Time-range bounds are checked via
the shared validator before each Prometheus call.

**`analyze_gpu_utilization`** (`pkg/mcp/tools/analysis.go:200-342`):

Schema declares `node` + `time_range`. The handler queries
`loxilb_agent_gpu_utilization_percent` and
`loxilb_agent_gpu_memory_used_bytes` / `gpu_memory_total_bytes`,
classifies each device as `OK`, `UNDER_UTILIZED`, or `OVER_UTILIZED`,
and surfaces a recommendation per device.

**`detect_memory_leaks`** (`pkg/mcp/tools/analysis.go:342-508`):

Schema declares `node` + `time_range` + optional `threshold_mb`. The
handler queries `loxilb_agent_cuda_active_alloc_bytes`, fits a linear
slope across the window, and flags PIDs whose slope exceeds
`threshold_mb` per the window. `threshold_mb` defaults via
`request.GetInt("threshold_mb", Thresholds.MCPAnalysisMemoryMB)` — the
operator-tunable lever from Phase 5 CONF-02.

All three tools wire `AnalysisToolDeps` (registry + Prometheus client +
shared `AgentAPIClient`); per-Prometheus failure surfaces as a
`[prometheus_error]` MCP error per [[mcp-bounds-protection]].

## See also

- [[mcp-server]] — registers all three tools
- [[mcp-bounds-protection]] — time-range bounds enforcement
- [[mcp-tool-querytimeseries]] — lower-level raw timeseries access
