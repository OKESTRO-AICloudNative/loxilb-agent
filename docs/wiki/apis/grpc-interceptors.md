---
id: grpc-interceptors
title: gRPC unary interceptor
type: concept
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[grpc-getendpointhealth]]"
  - "[[grpc-querycapacity]]"
  - "[[grpc-request-validation]]"
  - "[[grpc-tls-mtls]]"
  - "[[apis/agent-self-metrics]]"
tags: [api, grpc, phase-6]
sources:
  - pkg/gpumon/grpc_interceptor.go:53-102
  - pkg/gpumon/grpc.go:121
phase_introduced: 6
---

## What it is

`loxilbAgentInterceptor` is the single `grpc.UnaryServerInterceptor`
registered on the agent's gRPC server. It wraps every gRPC handler with
four cross-cutting concerns: per-RPC structured logging, panic recovery,
peer extraction (including TLS client CN), and a single chokepoint for
the `agent_errors_total{component="grpc"}` counter on non-OK status
codes.

## Why it matters

Without the interceptor, every handler in `pkg/gpumon/grpc.go` would
need to log its own RPC traces, recover its own panics, and increment
its own error counter. That duplication is exactly the kind of
cross-cutting drift Phase 6 D-04 closed: handlers do business logic
only; the interceptor owns observability and the safety net. A panic
inside `GetEndpointHealth` cannot crash the agent because the interceptor
recovers it and returns `codes.Internal`; this is load-bearing for the
agent's PROD-01 "must not crash on one bad RPC" goal.

## How it works

Registration is a one-line `grpc.ServerOption` at
`pkg/gpumon/grpc.go:121`:

```go
serverOpts := []grpc.ServerOption{grpc.UnaryInterceptor(loxilbAgentInterceptor)}
```

The interceptor body lives at `pkg/gpumon/grpc_interceptor.go:53-102`
and runs in this order:

1. **Peer extraction** (`pkg/gpumon/grpc_interceptor.go:63-73`):
   `peer.FromContext` returns `(nil, false)` on plaintext / non-grpc
   contexts; nil-safe. When the connection is TLS,
   `tlsInfo.State.PeerCertificates[0].Subject.CommonName` surfaces in
   the per-RPC log as `peer_cn` — this is the [[grpc-tls-mtls]] hook.
2. **Panic recovery** (`pkg/gpumon/grpc_interceptor.go:77-84`):
   `defer recover` converts any panic to `codes.Internal` and increments
   `agent_errors_total{component="grpc"}` via `recordError`.
3. **Handler dispatch** (`pkg/gpumon/grpc_interceptor.go:86`):
   `handler(ctx, req)` runs the per-RPC body.
4. **Error accounting** (`pkg/gpumon/grpc_interceptor.go:88-92`):
   Non-OK status codes trip `recordError(ComponentGRPC, err)` — the
   single increment site for the GRPC component of
   `loxilb_agent_errors_total`.
5. **Per-RPC structured log** (`pkg/gpumon/grpc_interceptor.go:94-100`):
   `slog.Debug` emits `method`, `peer_addr`, `peer_cn`, `status`,
   `latency_ms`. Debug level keeps production logs quiet; flip
   `--log-level=debug` to see traces.

Authorization stays implicit per D-05: when
`tls.require_client_cert=true`, the configured CA is the trust anchor;
v1 does not implement a per-CN allow-list.

## See also

- [[grpc-getendpointhealth]] — handler wrapped by this interceptor
- [[grpc-querycapacity]] — handler wrapped by this interceptor
- [[grpc-request-validation]] — runs inside the handler, after the interceptor sets up
- [[grpc-tls-mtls]] — source of `peer_cn` field
- [[apis/agent-self-metrics]] — `loxilb_agent_errors_total` definition
