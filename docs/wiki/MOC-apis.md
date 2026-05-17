---
id: MOC-apis
title: APIs — Map of Content
type: moc
audience: [developer, integrator]
status: stable
created: 2026-05-17
updated: 2026-05-17
related: []
tags: [api]
sources: []
phase_introduced: 9.5
---

# APIs — Map of Content

The API hub. This MOC links every API surface the agent exposes: gRPC RPCs
for the loxilb integration (health, capacity, streaming), REST endpoints for
debugging, MCP tools for the Claude AI integration, and the full Prometheus
metric catalog. Integrators wiring their systems to the agent find request /
response contracts. Developers find handler implementations and metric
declarations.

## For developers

API handlers, gRPC RPC implementations, REST routes, MCP tool wiring, and
Prometheus metric declarations.

<!-- WAVE-2-INSERT cluster-5 -->
- [[grpc-getendpointhealth]] — primary gRPC RPC consumed by loxilb (integrator-facing)
- [[grpc-querycapacity]] — capacity-side gRPC RPC for routing (integrator-facing)
- [[grpc-tls-mtls]] — Phase 6 SEC-01 opt-in TLS/mTLS
- [[grpc-interceptors]] — UnaryServerInterceptor (panic-recover, peer extraction, errors_total chokepoint)
- [[grpc-request-validation]] — Phase 6 PROD-05 per-handler validators
- [[rest-json-handlers]] — JSON-over-HTTP adapters for /api/health and /api/capacity
- [[rest-api-decode-errors]] — Phase 2 BUG-02 decode-error counter
- [[healthz-endpoint]] — K8s liveness probe (always 200)
- [[readyz-endpoint]] — K8s readiness probe with lame-duck pattern
- [[mcp-server]] — MCP server, 12 tools, Phase 6 PROD-06 idempotent shutdown
- [[mcp-tool-getcurrentmetrics]] — MCP tool: current metrics catalog
- [[mcp-tool-healthcheck]] — MCP tool: per-agent health summary
- [[mcp-tool-getprobeconfig]] — MCP tool: effective probe configuration
- [[mcp-tool-listagents]] — MCP tool: discover + status + compare agents
- [[mcp-tool-querytimeseries]] — MCP tool: range query with bounds
- [[mcp-tool-analysis]] — MCP tools: latency / GPU util / memory leak
- [[mcp-tool-diagnosis]] — MCP tools: diagnose_issue + correlate_events
- [[mcp-bounds-protection]] — Phase 6 D-17/D-20 time-range validator
- [[prometheus-exporter]] — :9090/metrics single-registration site
- [[cardinality-guards]] — Phase 6 PROD-04 cap-with-counter LRU
- [[metrics-naming-convention]] — loxilb_agent_ namespace + label rules
- [[gpu-device-metrics]] — gpu_* family (NVML, 15 series)
- [[cuda-aggregate-metrics]] — cuda_* per-PID family (11 series, guarded)
- [[kernel-uprobe-metrics]] — Phase 2.1 kernel_* family
- [[agent-self-metrics]] — Phase 6 PROD-03 agent_build_info / uptime / errors_total
- [[plugin-health-gauge]] — Phase 7 D-07 plugin_health gauge (LRU bypass)
- [[vllm-lifecycle-metrics]] — vLLM lifecycle counters
- [[vllm-phase-metrics]] — vLLM per-phase histograms (schedule/prefill/decode/sample)
- [[vllm-ingest-metrics]] — vLLM ringbuf + correlator ingest health
- [[commonmon-network-metrics]] — commonmon TCP/socket-ops series
- [[commonmon-inference-latency-metrics]] — framework-agnostic inference latency
- [[commonmon-scheduler-metrics]] — commonmon sched_* family
- [[commonmon-memory-thermal-metrics]] — commonmon memory_* + thermal_*
- [[probe-events-metrics]] — Phase 7 per-probe events_total triplets
- [[reference/all-metrics-table]] — exhaustive flat metric lookup
- [[reference/all-config-options]] — full Options schema + SIGHUP allow-list
- [[reference/cli-flags-reference]] — 27 cobra CLI flags
- [[reference/supported-platforms-matrix]] — SUPPORT-01 kernel/K8s/NVIDIA/Go/CUDA
- [[reference/go-version-matrix]] — Go ≥1.21 since Phase 3 DEP-05

## For integrators

API-related decisions, contract guarantees, and integration anchor points.

<!-- WAVE-2-INSERT cluster-7 -->
_(empty — populated by plan 9.5-07)_

## Conventions

See [[CONVENTIONS]] for the frontmatter schema, link rules, tag taxonomy, and
source-citation discipline this wiki follows.
