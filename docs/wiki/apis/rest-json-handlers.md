---
id: rest-json-handlers
title: REST JSON handlers for health and capacity
type: api
audience: [developer, user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[grpc-getendpointhealth]]"
  - "[[grpc-querycapacity]]"
  - "[[rest-api-decode-errors]]"
tags: [api, phase-1]
sources:
  - pkg/gpumon/grpc.go:369-430
phase_introduced: 1
---

## What it is

`JSONHandler` wraps the gRPC server with a JSON-over-HTTP adapter so
clients that cannot speak gRPC can still query GPU health and capacity.
The wrapper exposes two HTTP endpoints: `HandleHealth` calls through to
`GetEndpointHealth`, and `HandleCapacity` calls through to
`QueryCapacity`. Request bodies are JSON-decoded into the same
`GPUHealthRequest` / `CapacityRequest` structs the gRPC handlers
consume; responses are JSON-encoded with `Content-Type:
application/json`.

## Why it matters

`curl`, `httpie`, lightweight client libraries, and ad-hoc operator
scripts can all hit these endpoints without a gRPC stub. The two HTTP
endpoints are also the integration surface used by browser-side
debugging UIs and lightweight Prometheus-ecosystem tooling. Crucially,
the JSON adapter shares the same request validation + business logic
as the gRPC path — there is exactly one validation site for each input
shape (see [[grpc-request-validation]]), so changes propagate
automatically.

## How it works

`NewJSONHandler` (`pkg/gpumon/grpc.go:376-378`) wraps a
`*grpcServerImpl` so both protocols share state.

**`HandleHealth`** (`pkg/gpumon/grpc.go:381-407`):

1. Decodes the request body via `json.NewDecoder(r.Body).Decode(&req)`.
2. On decode error: emits a `slog.Warn` with the endpoint label and
   error message, increments
   `loxilb_agent_api_decode_errors_total{endpoint="health"}`, and
   continues with the zero-value request per D-12. The empty request is
   semantically "no device filter" — every device is returned.
3. Calls `h.server.GetEndpointHealth(ctx, &req)`.
4. On handler error: writes a 500 with the error message via
   `WriteError(w, 500, err.Error())`.
5. Otherwise writes the response JSON via `WriteJSON(w, 200, resp)`.

**`HandleCapacity`** (`pkg/gpumon/grpc.go:410-430`) follows the same
shape: decode → log+count on decode failure → dispatch
`QueryCapacity` → write JSON.

`WriteJSON` (`pkg/gpumon/grpc.go:443-447`) sets the `Content-Type`
header to `application/json` before writing the status code and
encoding the payload through `json.NewEncoder`.

The `ResponseWriter` and `Request` interfaces (`pkg/gpumon/grpc.go:433-441`)
are minimal — they intentionally do NOT depend on `net/http` so the
handlers compose into either the standard HTTP serve mux or any
alternative HTTP-shaped router.

## See also

- [[grpc-getendpointhealth]] — gRPC handler reused by HandleHealth
- [[grpc-querycapacity]] — gRPC handler reused by HandleCapacity
- [[rest-api-decode-errors]] — the decode-error counter increments here
