---
id: grpc-request-validation
title: gRPC request validation
type: concept
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[grpc-interceptors]]"
  - "[[grpc-getendpointhealth]]"
  - "[[grpc-querycapacity]]"
tags: [api, grpc, phase-6]
sources:
  - pkg/gpumon/grpc_interceptor.go:116-128
  - pkg/gpumon/grpc_interceptor.go:139-148
  - pkg/gpumon/grpc.go:268-270
  - pkg/gpumon/grpc.go:318-320
phase_introduced: 6
---

## What it is

Two helper functions, `validateGPUHealthRequest` and
`validateCapacityRequest`, enforce Phase 6 D-04 input bounds on the
agent's two gRPC handlers. Each helper aggregates per-field violations
via `errors.Join` (Phase 5 D-10 lineage) so the operator receives a
single error with all failures listed. The caller wraps the joined
error with `status.Error(codes.InvalidArgument, err.Error())`.

## Why it matters

Phase 6 PROD-05 enshrined per-handler input validation BEFORE business
logic as a hard discipline: every gRPC handler the agent exposes must
reject malformed or out-of-bounds input with `codes.InvalidArgument`,
not silently coerce to a default. Without this, a client passing
`MinHealthScore=-7.5` to `QueryCapacity` would receive a "no devices
available" response (because no device clears the bogus cutoff) and
have no signal that the input was wrong. With validation, the same call
returns `InvalidArgument` and the bad-call site is forced to fix itself.

## How it works

**`validateGPUHealthRequest`** (`pkg/gpumon/grpc_interceptor.go:116-128`)
enforces:

- `DeviceID *int32` — when non-nil, `*DeviceID >= -1` (the `-1` sentinel
  means "all devices" per D-04).
- `EndpointIP string` — when non-empty, must parse as `net.ParseIP`.

Field violations are appended to an `errs []error` slice; the function
returns `errors.Join(errs...)` so the gRPC client sees every violation
in one call.

**`validateCapacityRequest`** (`pkg/gpumon/grpc_interceptor.go:139-148`)
enforces:

- `MinHealthScore float64 ∈ [0.0, 1.0]`. `0` is intentionally accepted
  and treated as "unset"; the handler then falls back to
  `Thresholds.HealthScoreMin` (see [[grpc-querycapacity]]).

Both helpers handle a nil request pointer by returning
`fmt.Errorf("request is nil")` directly — defense in depth for code
paths that bypass the standard gRPC framework wiring.

Call sites:

- `pkg/gpumon/grpc.go:268-270` — `GetEndpointHealth` invokes
  `validateGPUHealthRequest` before any business logic.
- `pkg/gpumon/grpc.go:318-320` — `QueryCapacity` invokes
  `validateCapacityRequest` before any business logic.

Non-OK status from the wrapper is observed by
[[grpc-interceptors]] and flips `agent_errors_total{component="grpc"}`.

## See also

- [[grpc-interceptors]] — wraps the handler that calls these validators
- [[grpc-getendpointhealth]] — uses `validateGPUHealthRequest`
- [[grpc-querycapacity]] — uses `validateCapacityRequest`
