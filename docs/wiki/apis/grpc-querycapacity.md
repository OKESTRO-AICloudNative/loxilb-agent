---
id: grpc-querycapacity
title: QueryCapacity gRPC RPC
type: api
audience: [developer, integrator]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[grpc-getendpointhealth]]"
  - "[[architecture/health-score-algorithm]]"
  - "[[grpc-request-validation]]"
  - "[[integrations/loxilb-integration]]"
tags: [api, grpc, phase-1]
sources:
  - pkg/gpumon/grpc.go:307-360
  - pkg/gpumon/grpc.go:228-247
phase_introduced: 1
---

## What it is

`QueryCapacity` is the capacity-side gRPC RPC the loxilb load balancer
calls to ask "which devices can accept work right now?" The handler
accepts a `CapacityRequest` (`min_health_score float64`) and returns
a `CapacityResponse` with the total device count, available device
count, and per-device `DeviceCapacity` rows summarizing free GPU memory,
the composite health score, and a boolean `can_accept_work` flag.

## Why it matters

While [[grpc-getendpointhealth]] returns rich per-device telemetry,
`QueryCapacity` is the routing-decision shortcut: it folds the health
score and the throttling state into a single boolean and exposes free
memory in MB so loxilb can match request size to remaining capacity.
The default `MinHealthScore` comes from
`options.Cfg().Thresholds.HealthScoreMin` (Phase 5 CONF-02 — currently
`0.4`), so operators can tune the cutoff via YAML/CLI without code
changes.

## How it works

1. Validation: `validateCapacityRequest` runs first
   (`pkg/gpumon/grpc.go:318-320`). `MinHealthScore` must be in
   `[0.0, 1.0]`; `0` is intentionally accepted and treated as "unset" so
   the handler falls back to the operator-tunable default.
2. The handler reads `s.monitor.GetGPUMetrics()` and resolves the
   effective `minScore`: caller-supplied if non-zero, otherwise
   `options.Cfg().Thresholds.HealthScoreMin` (defensive nil guard at
   `pkg/gpumon/grpc.go:329-339`).
3. For each device the handler computes the composite score with
   `CalculateHealthScore`. A device is `can_accept_work=true` when
   `healthScore.Overall >= minScore && !metrics.IsThrottling`
   (`pkg/gpumon/grpc.go:344`). Available devices are counted into the
   top-level `AvailableDevices` field.
4. Free memory is reported in MB (bytes / 1024 / 1024) at
   `pkg/gpumon/grpc.go:351-352`; this is what loxilb uses to match
   request KV-cache footprint against remaining headroom.

## See also

- [[grpc-getendpointhealth]] — richer per-device health response
- [[architecture/health-score-algorithm]] — composite scoring used here
- [[grpc-request-validation]] — `MinHealthScore` bounds check
- [[integrations/loxilb-integration]] — consumer contract
