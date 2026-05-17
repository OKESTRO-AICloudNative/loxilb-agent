---
id: loxilb-integration
title: loxilb load balancer integration
type: concept
audience: [integrator, developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[apis/grpc-getendpointhealth]]"
  - "[[apis/grpc-querycapacity]]"
  - "[[apis/grpc-tls-mtls]]"
  - "[[architecture/health-score-algorithm]]"
  - "[[integrations/kubernetes-integration]]"
tags: [integration, grpc, phase-1]
sources:
  - pkg/gpumon/grpc.go
  - pkg/gpumon/grpc.go:256-305
  - pkg/gpumon/grpc.go:307-360
  - options/options.go:265-271
  - options/options.go:330-335
phase_introduced: 1
---

## What it is

The loxilb integration is the single integration the entire agent
exists to serve. loxilb is the upstream load balancer that routes
inference traffic to GPU endpoints; the agent provides the real-time
health and capacity data loxilb uses to make routing decisions.
Topologically: each agent runs as a DaemonSet pod on every GPU node,
exposes `:50051/grpc`, and answers two RPCs that the loxilb router
calls every `HealthCheckInterval` (default 100 ms). The integration
boundary is purely outbound from loxilb's perspective — loxilb is the
client, the agent is the server.

The agent does NOT push to loxilb. loxilb pulls health and capacity
snapshots on its own schedule. This pull-model keeps the agent
stateless from loxilb's perspective: an agent restart, a crash, or a
network partition is observable as a failed gRPC call on the loxilb
side, and loxilb can mark the endpoint unhealthy without coordination
with the agent.

## Why it matters

Without this integration, the agent is observability without
actuation: Prometheus dashboards show problems but nothing reshapes
traffic. With this integration, loxilb gains GPU-aware routing — it
can drain a hot GPU, avoid an OOM-imminent endpoint, or prefer a
recently warmed KV-cache node. The agent's health-score algorithm
(see `[[architecture/health-score-algorithm]]`) collapses ~30
Prometheus signals into a single 0.0–1.0 routing score that loxilb
flips endpoint inclusion against.

The two-RPC contract is load-bearing for loxilb routing decisions:

- `GetEndpointHealth` answers "should this endpoint stay in the pool?"
  (binary inclusion).
- `QueryCapacity` answers "how much spare capacity does this endpoint
  have?" (relative weighting).

## How it works

The gRPC server lives in `pkg/gpumon/grpc.go`. The two RPC handlers
are:

- `GetEndpointHealth` at `pkg/gpumon/grpc.go:256-305` — returns a
  `GPUHealthResponse` containing the composite health score plus
  per-device contributions. The `loxilbAgentInterceptor` (registered
  at `pkg/gpumon/grpc.go:121`) wraps every call with panic-recover,
  peer extraction, and `agent_errors_total{component="grpc"}` bumps
  on non-OK status.

- `QueryCapacity` at `pkg/gpumon/grpc.go:307-360` — returns spare
  memory / spare compute fractions per device for weighted routing.

The gRPC listener is bound at `pkg/gpumon/grpc.go:113` via
`net.Listen("tcp", s.config.ListenAddr)`. The default listen address
is `:50051` (`pkg/gpumon/grpc.go:44`); operators override via the
`--grpc-addr` CLI flag or `grpc_addr` YAML key.

The loxilb-side configuration on the agent is the `LoxilbConfig`
struct at `options/options.go:265-271`:

```go
type LoxilbConfig struct {
    GRPCEndpoint        string        `yaml:"grpc_endpoint"`
    HealthCheckInterval time.Duration `yaml:"health_check_interval"`
    Enabled             bool          `yaml:"enabled"`
}
```

Defaults (from `options/options.go:330-335`):

- `GRPCEndpoint`: `loxilb.kube-system.svc.cluster.local:50051` — the
  in-cluster DNS name of the loxilb service.
- `HealthCheckInterval`: `100ms` — the cadence loxilb queries at.

Note that `LoxilbConfig.GRPCEndpoint` is the address loxilb is
*expected* to live at, not the agent's listen address. The agent
emits this in the effective-configuration banner so operators can
verify both sides agree on the target.

TLS/mTLS on the gRPC channel is opt-in via `[[apis/grpc-tls-mtls]]`
(Phase 6 SEC-01). Defaults preserve plaintext for backward
compatibility — production deployments should enable mTLS so loxilb
authenticates against the agent's certificate.

## See also

- [[apis/grpc-getendpointhealth]] — the health RPC contract
- [[apis/grpc-querycapacity]] — the capacity RPC contract
- [[apis/grpc-tls-mtls]] — opt-in TLS/mTLS on :50051
- [[architecture/health-score-algorithm]] — the composite score backing the health response
- [[integrations/kubernetes-integration]] — how loxilb-system / agent endpoints are wired in-cluster
