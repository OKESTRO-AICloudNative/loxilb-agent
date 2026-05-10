---
phase: 06-production-hardening
plan: 05
type: execute
status: complete
self_check: PASSED
requirements: [PROD-05, SEC-01-hook]
commits:
  - sha: a60e4aa
    subject: "feat(06-05): grpc UnaryInterceptor + per-handler validators (PROD-05)"
---

# Plan 06-05 — gRPC UnaryServerInterceptor + per-handler validators (PROD-05)

## What was built

A single `grpc.UnaryServerInterceptor` (D-04 + D-05) in `pkg/gpumon/grpc_interceptor.go` covering four cross-cutting concerns, plus per-handler validation helpers that run **before** business logic.

### Interceptor responsibilities

1. **Per-RPC `slog.Debug` log** with `method`, `peer_addr`, `peer_cn`, `status`, `latency_ms`
2. **`agent_errors_total{component="grpc"}`** increment on any non-OK status via `recordError(ComponentGRPC, err)` (typed-enum from Plan 06-03)
3. **Panic-recover** → `status.Error(codes.Internal, ...)` + counter increment. Agent does NOT crash on a single handler panic.
4. **Peer extraction** via `peer.FromContext` with TLS-aware `peer_cn` capture — this is the **SEC-01 hook for Plan 06-08** (mTLS).

### Per-handler validators

Run before business logic, return `errors.Join` (Phase 5 D-10 lineage) wrapped as `status.Error(codes.InvalidArgument, err.Error())`:
- `validateGPUHealthRequest` at `GetEndpointHealth` (grpc.go:203)
- `validateCapacityRequest` at `QueryCapacity` (grpc.go:244)

### Bounds enforced

- `GPUHealthRequest.DeviceID` is `*int32`; nil = unset (allowed); non-nil `*DeviceID >= -1` (-1 sentinel = "all devices" per D-04)
- `GPUHealthRequest.EndpointIP`, when non-empty, parses via `net.ParseIP`
- `CapacityRequest.MinHealthScore` in `[0.0, 1.0]`; 0 is valid (handler at grpc.go:256-265 treats 0 as "unset, fall back to Thresholds.HealthScoreMin")

## Key design decisions

- **D-04**: keep JSON-over-gRPC + per-handler validators; protobuf IDL debt stays as v2 (CONCERNS.md "gRPC without protobuf IDL").
- **D-05**: mTLS CA is the only authz gate in v1 — no per-CN client allow-list. Interceptor extracts `peer_cn` for logging only; deferred to v2 if ops need.
- **No protobuf surface change**: Phase 2 BUG-02 `loxilb_agent_api_decode_errors_total{endpoint, error_type}` counter UNCHANGED — that surface covers JSON decode errors on the HTTP path; gRPC validation errors increment `agent_errors_total{component="grpc"}` instead.
- **Build tag convention**: `grpc_interceptor.go` and `grpc_interceptor_test.go` carry NO `//go:build linux` tag, matching the closest analog `pkg/gpumon/grpc.go` (no tag). CGO-bound files carry the tag; pure-Go production sources do not.
- **SEC-01 hook**: serverOpts slice constructed at `grpc.go:102` — Plan 06-08 appends `grpc.Creds(credentials.NewTLS(...))` when `tls.enabled=true`.

## Files modified

- `pkg/gpumon/grpc_interceptor.go` — NEW, 148 lines: interceptor + validators
- `pkg/gpumon/grpc_interceptor_test.go` — un-gated scaffold tests (TestInterceptorIncrementsErrorCounter, TestInterceptorRecoversPanic, TestValidateRequestRejects*, TestValidateRequestAcceptsAllDevicesSentinel)
- `pkg/gpumon/grpc.go` — interceptor wired into serverOpts at line 102; validators invoked from handler entry points

## Build / test gates

- Darwin: `go vet` + `GOOS=darwin go vet` exit 0
- Linux remote-gate (`scripts/remote-gate.sh "make build"`): exit 0 — D-27 binding
- Race detector: clean
- D-23 + D-28 regression baseline preserved — TestGoldenFixtures stays green (no field-name or type drift in `testdata/golden/grpc_*.json`)

## Self-Check: PASSED

All success criteria satisfied. SUMMARY.md was synthesized by the orchestrator from the atomic feat commit message after the executor agent hit its usage limit before writing SUMMARY.md inline. Feature work itself is complete and committed.
