---
id: grpc-getendpointhealth
title: GetEndpointHealth gRPC RPC
type: api
audience: [developer, integrator]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[architecture/health-score-algorithm]]"
  - "[[grpc-tls-mtls]]"
  - "[[grpc-request-validation]]"
  - "[[grpc-interceptors]]"
  - "[[grpc-querycapacity]]"
  - "[[integrations/loxilb-integration]]"
tags: [api, grpc, phase-1]
sources:
  - pkg/gpumon/grpc.go:257-305
  - pkg/gpumon/grpc.go:203-225
phase_introduced: 1
---

## What it is

`GetEndpointHealth` is the primary gRPC RPC the loxilb load balancer
consumes to make GPU-aware routing decisions. The handler accepts a
`GPUHealthRequest` (`device_id *int32`, `endpoint_ip string`), iterates
all known GPU devices, computes a composite health score per device via
`CalculateHealthScore`, and returns a `GPUHealthResponse` with one
`DeviceHealth` entry per device that matched the optional device-ID
filter.

## Why it matters

`GetEndpointHealth` is the contract that converts in-process GPU state
into a routing input loxilb can act on. The response carries both the
composite score and the per-component breakdown (temperature, memory
utilization, throttling state) plus a `Recommendation` string —
`ROUTE_HERE`, `ROUTE_IF_NEEDED`, `AVOID`, or `DO_NOT_ROUTE`. Phase 8
D-12 locked this contract so loxilb's routing logic can evolve
independently of the agent's collection internals. Every loxilb routing
decision for inference traffic depends on this RPC returning correct
device-level signal.

## How it works

1. Validation: `validateGPUHealthRequest` runs first
   (`pkg/gpumon/grpc.go:268-270`). `DeviceID` non-nil must be `>= -1`
   (-1 = "all devices" sentinel); non-empty `EndpointIP` must parse as
   `net.ParseIP`. Failures return `status.Error(codes.InvalidArgument, ...)`
   via `errors.Join` aggregation. See [[grpc-request-validation]].
2. The handler reads in-process metrics via `s.monitor.GetGPUMetrics()`
   (`pkg/gpumon/grpc.go:272`).
3. For each device the handler calls
   `CalculateHealthScore(metrics, nil)` and packs the result into a
   `DeviceHealth` struct with `device_id`, `device_name`, `health_score`,
   `recommendation`, `temperature_c`, `memory_used_pct`,
   `gpu_utilization_pct`, `is_throttling`, `last_update_ns`
   (`pkg/gpumon/grpc.go:278-302`).
4. Non-OK status codes are observed by the
   `loxilbAgentInterceptor` and accounted in
   `agent_errors_total{component="grpc"}` — see [[grpc-interceptors]].

Request / response JSON shape lives in the same file at
`pkg/gpumon/grpc.go:203-225`. The gRPC server registers this handler
through `RegisterGPUHealthService` at `pkg/gpumon/grpc.go:362-367`.

## See also

- [[architecture/health-score-algorithm]] — composite scoring used here
- [[grpc-tls-mtls]] — optional TLS/mTLS at the transport layer
- [[grpc-request-validation]] — shared validator helpers
- [[grpc-interceptors]] — `agent_errors_total` accounting
- [[grpc-querycapacity]] — sibling capacity RPC
- [[integrations/loxilb-integration]] — consumer contract
