---
id: health-score-algorithm
title: Health score algorithm
type: concept
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[health-score-renormalization]]"
  - "[[apis/grpc-getendpointhealth]]"
  - "[[reference/all-config-options]]"
tags: [concept, phase-1]
sources:
  - pkg/gpumon/health_score.go:38-98
  - pkg/gpumon/health_score.go:199-362
phase_introduced: 1
---

## What it is

The health score is a composite floating-point number in [0.0, 1.0]
that summarizes a GPU's current routing readiness. 1.0 means "route
freely"; 0.0 means "do not route". The algorithm is a weighted sum of
five component scores: temperature (25%), memory (30%), GPU
utilization (20%), throttling (15%), and ECC errors (10%). Routing
decisions derive a string `Recommendation` from the score:
`ROUTE_HERE`, `ROUTE_IF_NEEDED`, `AVOID`, or `DO_NOT_ROUTE`.

## Why it matters

This is the primary input loxilb consumes over gRPC
`GetEndpointHealth` to route inference requests. Every component
score is bounded in [0, 1] so the composite is also bounded; weights
sum to exactly 1.00 so the composite is comparable across GPUs. If any
component is wrong, routing decisions are wrong: a GPU that is
thermally throttling but reports a high overall score will receive
traffic it cannot serve at peak throughput. Phase 7 D-15 added the
deterministic renormalization formula (see [[health-score-renormalization]])
so the algorithm stays well-defined when a driver does not expose all
five components.

## How it works

Default weights live at `pkg/gpumon/health_score.go:38-47`:

| Component   | Weight | Constant            |
|-------------|--------|---------------------|
| Temperature | 0.25   | hardware protection |
| Memory      | 0.30   | primary LLM constraint |
| Utilization | 0.20   | current load indicator |
| Throttling  | 0.15   | performance impact |
| Errors      | 0.10   | reliability indicator |

Per-component scoring functions
(`pkg/gpumon/health_score.go:199-333`):

- `calculateTemperatureScore` (`:199-225`) — piecewise linear over
  optimalTemp=60°C, warningTemp=80°C, criticalTemp=90°C,
  shutdownTemp=95°C. Returns 1.0 below optimal, 0.0 above shutdown.
- `calculateMemoryScore` (`:228-257`) — utilizationRatio buckets at
  50% / 70% / 85% / 95%. 1.0 below low; 0.0 above critical.
- `calculateUtilizationScore` (`:260-285`) — same shape on GPU
  utilization with thresholds 30% / 60% / 80% / 95%.
- `calculateThrottlingScore` (`:288-307`) — 0.0 if clocks are below
  1000MHz OR `powerState > 2`; 1.0 otherwise. A binary hard-cut.
- `calculateErrorScore` (`:310-333`) — piecewise on ECC error count
  with bins 0 / 10 / 50 / 200. Minimum 0.1 at high errors.

`generateRoutingRecommendation`
(`pkg/gpumon/health_score.go:336-362`) maps the composite to one of
four strings. Note the two routing thresholds:

- ROUTE_HERE if `overallScore >= 0.7`
- ROUTE_IF_NEEDED if `>= healthScoreMin` (default 0.4, operator-
  tunable via `options.Cfg().Thresholds.HealthScoreMin` per Phase 5
  CONF-02)
- AVOID if `>= 0.2`
- DO_NOT_ROUTE otherwise

A throttling flag forces `DO_NOT_ROUTE` regardless of score
(`pkg/gpumon/health_score.go:338-340`).

Two entry points exist for backward compatibility:

- `CalculateHealthScoreFromMetrics(deviceStats, processStats)`
  (`pkg/gpumon/health_score.go:51-99`) — legacy path that takes a
  `*GPUMetrics`; preserved for the TEST-00 golden contract.
- `CalculateHealthScoreFromDriver(d, deviceID)`
  (`pkg/gpumon/health_score.go:129-197`) — Phase 7 path that reads from
  a `pkg/drivers.DeviceDriver` and renormalizes when sub-interfaces
  are absent.

## See also

- [[health-score-renormalization]] — Phase 7 D-15 W'[t] = W[t]/Σ_active formula
- [[apis/grpc-getendpointhealth]] — gRPC endpoint that returns the score (cross-cluster)
- [[reference/all-config-options]] — operator-tunable HealthScoreMin (cross-cluster)
