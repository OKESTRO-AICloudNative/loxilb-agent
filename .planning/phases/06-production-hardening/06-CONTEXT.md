# Phase 6: Production Hardening - Context

**Gathered:** 2026-05-10
**Status:** Ready for planning
**Mode:** `/gsd-discuss-phase 6` — interactive default mode; full audit trail in 06-DISCUSSION-LOG.md.

<domain>
## Phase Boundary

The agent becomes operationally trustworthy: it reports its own health, shuts down cleanly within 10s of SIGTERM, validates inputs and returns structured errors, hardens its MCP surface, and supports optional TLS/mTLS on the loxilb↔agent gRPC channel. Seven requirements:

**Lifecycle + observability (PROD-01..03):**
- **PROD-01** — Graceful-shutdown completion: every long-lived goroutine drains via the `errgroup.WithContext` already installed at `main.go:185` (Phase 3 DEP-03); 10s bounded shutdown via the existing `select` at `main.go:285` is the timer (Phase 3 D-11). Phase 6 sweeps any context-only / silent-return goroutines remaining in `pkg/gpumon` (collectAndProcess loop, exporter HTTP server, gRPC server, MCP server) so they all return through `eg.Wait()` instead of best-effort context cancellation.
- **PROD-02** — `/healthz` (liveness) + `/readyz` (readiness) handlers added to the existing `http.ServeMux` that serves `/metrics` on `pkg/gpumon/prometheus.go:589` (`PrometheusAddr`, default `:9090`). Predicate per D-01: `/readyz` returns 200 once the GPU monitor has completed ≥1 collection cycle; flips to 503 on SIGTERM (lame-duck pattern, D-02). `/healthz` returns 200 from boot until the process exits.
- **PROD-03** — Three new self-metrics on the same Prometheus registry (`pkg/gpumon/prometheus.go`):
  - `loxilb_agent_build_info{version, commit, go_version}` Gauge=1 — populated from `runtime/debug.ReadBuildInfo()` augmented with `-ldflags "-X"` injection for `version`/`commit` (D-09).
  - `loxilb_agent_uptime_seconds` Gauge — `time.Since(startTime).Seconds()` re-set on each scrape via `prometheus.NewGaugeFunc` (no goroutine).
  - `loxilb_agent_errors_total{component}` Counter — bounded `component` label set: `nvml | ebpf | grpc | mcp | prometheus | kubernetes | config | cardinality` (D-10). The Phase 2 BUG-02 `loxilb_agent_api_decode_errors_total{endpoint, error_type}` counter stays unchanged — it is a *decode*-specific surface, not the general errors counter.

**Defensive surface (PROD-04..06):**
- **PROD-04** — Cardinality guards on the existing kernel-metrics labels `{pid, kernel_name}` (Phase 2.1 METRICS-01a..d) and any other variable-cardinality label set the planner's grep audit surfaces. Drop-with-counter pattern (D-11): a per-metric LRU bounds the active label-set count at 1024; on cap, the new label is dropped, `agent_errors_total{component="cardinality"}` increments, and a once-per-minute slog.Warn fires.
- **PROD-05** — `UnaryServerInterceptor` registered on the gRPC server at `pkg/gpumon/grpc.go:102` (`grpc.NewServer(grpc.UnaryInterceptor(...))` site). Interceptor responsibilities: per-RPC slog.Debug log (method, latency, peer, status), `agent_errors_total{component="grpc"}` increment on non-OK status, panic-recover. Per-handler `validateRequest()` helpers run inside `GetEndpointHealth` / `QueryCapacity` (D-04). Authz stays implicit — when `tls.require_client_cert: true`, the configured CA is the trust anchor; no per-CN allow-list in v1 (D-05).
- **PROD-06** — MCP server hardening: bounded time-range queries (D-07: max_range=30d, max_step=1h, max_points=10000 — hardcoded in tool handlers), structured `mcp.NewToolResultError` on bound violations, explicit `s.registry.Stop()` invocation in `pkg/mcp/server.go:217 (MCPServer.Stop)`. NO rate limiting in v1 — MCP is opt-in (`--enable-mcp-server`) and off-by-default; deferred to v2.

**Security (SEC-01):**
- **SEC-01** — gRPC TLS/mTLS via new `Options.TLS` config group (D-06): `tls.{enabled, cert_path, key_path, ca_path, require_client_cert}`. When `tls.enabled=true`: server loads cert/key, refuses plaintext connections; with `tls.require_client_cert=true` it additionally verifies the peer cert chain against the configured CA. Default plaintext for backward compatibility (Phase 5 D-19). Cert/key paths land on Phase 5 D-15's UNSAFE-on-SIGHUP allow-list (D-08) — restart required for cert rotation in v1. Phase 5 D-12 `redactedKeys` stub is now populated: the cert/key/CA *paths* are NOT secrets and are NOT redacted — paths are operator-visible by design. (No password/secret fields in the v1 schema.)

**Not in this phase:**
- Plugin / driver / probe interfaces — Phase 7 PLUG-01..06, MON-01..03
- K8s pod/label enrichment, fleet controller, marker InitContainer reference — Phase 8 K8S-00..08
- Fresh test suite (TEST-01..08) — Phase 9
- Static binary, Docker images, Helm charts, install script, release automation, SBOM, cosign — Phase 10
- CI lint/test/release pipeline — Phase 11
- Auto-rotate TLS via SPIFFE/SPIRE — deferred (D-Discretion)
- fsnotify-based cert/config auto-reload — explicitly rejected (Phase 5 deferred); SIGHUP is the only reload trigger
- Phase 5 D-15 Enable* SIGHUP promotion (`EnableMCPServer` / `EnableCommonProbe` / `EnableVLLMMonitoring` live toggles) — deferred to Phase 6.x amendment if real ops need it; intersects Phase 7 PLUG-04 lifecycle and is risky to ship alongside the foundational hardening work
- Per-CN client allow-list / bearer-token authz on gRPC — v2 (D-05)
- MCP per-client / global rate limiting — v2 (D-07)
- gRPC server protobuf IDL (CONCERNS.md "gRPC without protobuf IDL") — staying on JSON-over-gRPC + per-handler validators per D-04; debt rolls to v2
- Configurable health endpoint port — `/healthz` + `/readyz` mux on Prometheus :9090 per D-03; separate listener deferred (D-Discretion)
- Configurable MCP time-range bounds — hardcoded for v1 per D-07; promote to ThresholdsConfig in a Phase 6.x amendment if real deployments need it

</domain>

<decisions>
## Implementation Decisions

### PROD-02 — Health endpoints

- **D-01: `/readyz` predicate is `≥1 collection cycle finished` (boot-complete).** The handler reads an `atomic.Bool` (e.g., `monitorReady`) that `pkg/gpumon/monitor.go:collectAndProcess` flips to `true` after its first successful tick (default `MetricsInterval=5s`). Stable signal, doesn't flap on transient NVML hiccups, matches typical "agent has data to serve" semantic. Subsystem-level detail (nvml=ok, ebpf=attached, kubernetes=watching) is NOT served by `/readyz`; if operators need it, follow-on `/healthz` body extension is a Phase 6.x amendment (D-Discretion).
- **D-02: Lame-duck on SIGTERM — `/readyz` flips to 503 immediately.** Implementation: a second `atomic.Bool` (e.g., `shuttingDown`) that the SIGTERM/SIGINT case in the existing `main.go` first `select` (around line 270 — adjacent to where the errgroup `cancel()` fires) sets to `true` BEFORE `cancel()`. The `/readyz` handler returns 503 when `shuttingDown` is true OR `monitorReady` is false. K8s endpoints controller deregisters the pod, kube-proxy stops routing, in-flight requests drain via the existing 10s bounded shutdown (Phase 3 D-11). `/healthz` keeps returning 200 until process exit so kubelet doesn't kill the pod prematurely.
- **D-03: Mux `/healthz` + `/readyz` on the existing Prometheus `:9090` server.** `pkg/gpumon/prometheus.go:589` constructs `http.Server{Handler: mux}`; the same `http.ServeMux` that registers `/metrics` registers the two new probes. One port to expose in K8s, one TLS surface to manage if it ever needs TLS, no new listener goroutine, no new errgroup worker, no new graceful-shutdown surface. Matches the Prometheus exporter convention. Separate `health.addr` config field deferred (D-Discretion) — if operators need to hide `/metrics` behind auth while leaving probes open, they front the agent with an HTTP proxy.

### PROD-05 — gRPC server hardening

- **D-04: Stay on JSON-over-gRPC + add UnaryServerInterceptor + per-handler validators.** Current `grpcServerImpl` at `pkg/gpumon/grpc.go:75` registers `RegisterGPUHealthService` (line 105) with a custom codec marshaling Go structs (`GPUHealthRequest`, `CapacityRequest`) as JSON inside the gRPC envelope. CONCERNS.md flags this as a debt (no `.proto`, `grpcurl` doesn't work) — Phase 6 does NOT close that debt; it stays a v2 item. Phase 6 ships:
  1. `grpc.NewServer(grpc.UnaryInterceptor(loxilbAgentInterceptor))` at line 102 — registered interceptor handles the four cross-cutting concerns: slog.Debug per-RPC log (`method`, `peer`, `latency_ms`, `status_code`); `agent_errors_total{component="grpc"}` increment when status is non-OK; panic-recover that logs and converts to `codes.Internal`; common header parsing (no auth headers in v1).
  2. Per-handler `validateRequest()` helpers in `GetEndpointHealth` (line 203) and `QueryCapacity` (line 244) — `MinHealthScore ∈ [0.0, 1.0]`, `DeviceID ≥ -1` (-1 = "all devices"), `EndpointIP` parses as `net.ParseIP` when non-empty. Validation failures return `status.Error(codes.InvalidArgument, "...")` with stable error messages; loxilb client receives proper gRPC status codes instead of generic `codes.Unknown`.
  3. Existing Phase 2 BUG-02 `loxilb_agent_api_decode_errors_total{endpoint, error_type}` counter (`pkg/gpumon/prometheus.go`) stays untouched — that surface covers JSON decode errors on the HTTP path; gRPC validation errors increment the new `agent_errors_total{component="grpc"}` instead.
- **D-05: mTLS CA is the only authz gate in v1 — no per-CN client allow-list.** When `tls.require_client_cert: true`, anyone presenting a cert signed by the configured CA is trusted to call `GetEndpointHealth` / `QueryCapacity` / `StreamHealthUpdates`. This matches typical service-mesh trust models (loxilb owns the CA, distributes client certs to its own components). A `tls.allowed_client_cns` allow-list closes a real attack surface (a stolen-but-CA-signed cert can still call you) but is YAGNI for v1 — defer to v2 if ops demand surfaces. The interceptor extracts `peer.FromContext(ctx)` and logs `peer_addr` + `peer_cn` (from the verified chain) but does NOT enforce on the CN.

### SEC-01 — gRPC TLS/mTLS

- **D-06: New `Options.TLS` config group.** Lives in `options/options.go`, sibling of `Loxilb` / `Kubernetes` / `Paths` / `Thresholds`:
  ```go
  type TLSConfig struct {
      Enabled            bool   `yaml:"enabled"`             // default false (plaintext)
      CertPath           string `yaml:"cert_path"`           // server cert PEM (required when enabled)
      KeyPath            string `yaml:"key_path"`            // server key PEM (required when enabled)
      CAPath             string `yaml:"ca_path"`             // CA bundle (required when require_client_cert)
      RequireClientCert  bool   `yaml:"require_client_cert"` // default false; mTLS when true
  }
  ```
  Defaults preserve backward compatibility (Phase 5 D-19): `Enabled=false`, all paths empty. `manifests/configmap.yaml` ships with the `tls:` section either absent (zero-value defaults work) OR present-with-defaults so operators see the schema (planner picks; recommended: present-with-defaults + comments explaining each field).
- **D-07-style validators on TLS paths.** Phase 5 CONF-04 `os.Stat` path-existence + traversal-allowlist validators apply to `cert_path` / `key_path` / `ca_path` automatically when each is non-empty (paths are inside the same operator-controlled allowlist as `Paths.MarkerLibPath`). New cross-field rule in `Options.Validate()`: when `Enabled=true`, both `CertPath` AND `KeyPath` MUST be non-empty + readable; when `RequireClientCert=true`, `CAPath` MUST also be non-empty + readable. `errors.Join` aggregation per Phase 5 D-10 — operator gets all three failures at once, not one-per-restart.
- **D-08: Cert/key/CA paths on Phase 5 D-15's UNSAFE-on-SIGHUP allow-list — restart required for v1.** SIGHUP that mutates any of `tls.{enabled, cert_path, key_path, ca_path, require_client_cert}` logs `slog.Warn("config key requires restart", "key", "tls.cert_path")` and the live process keeps the original `*tls.Config`. cert-manager-driven rotation triggers a pod restart through normal K8s rolling-update mechanics. SIGHUP-driven cert hot-swap (atomic `*tls.Config` swap via `GetConfigForClient` callback) is a Phase 6.x amendment if rotation cadence demands it. This decision matches Phase 5 D-15's Enable* deferral logic: anything that touches a goroutine/listener lifecycle is restart-only in v1.
- **D-09: Plain-text-when-TLS-on is refused at handshake.** Implementation: `grpc.Creds(credentials.NewTLS(tlsCfg))` in `grpc.NewServer` options when `Enabled=true`. Built-in go-grpc handshake fails plaintext clients with `transport: authentication handshake failed: tls: first record does not look like a TLS handshake`. No custom guard needed — go-grpc handles it. When `RequireClientCert=true`, `tlsCfg.ClientAuth = tls.RequireAndVerifyClientCert` + `tlsCfg.ClientCAs = caPool`.

### PROD-03 — Self-metrics

- **D-10: `agent_build_info` source = `runtime/debug.ReadBuildInfo()` + `-ldflags -X` overlay.** The `loxilb_agent_build_info{version, commit, go_version}` gauge populates as follows:
  - `go_version` = `runtime.Version()` (always available)
  - `commit` = `debug.ReadBuildInfo().Settings["vcs.revision"]` (Go 1.18+ injects this for module-mode builds); fallback empty string if absent
  - `version` = `-ldflags "-X main.version=v1.0.0"` injected at release time; falls back to `(devel)` for unreleased builds
  Single registration in `pkg/gpumon/prometheus.go` alongside the existing metric registrations. Variables live in `main.go` package scope (`var version = "(devel)"`) so ldflags can target them. PKG-07 (Phase 10 release automation) consumes this contract — the planner notes the dep so PKG-07 doesn't reinvent it.
- **D-11: `agent_errors_total{component}` taxonomy is bounded — 8 components.** Allowed values: `nvml | ebpf | grpc | mcp | prometheus | kubernetes | config | cardinality`. Enforced by an internal helper `recordError(component string, err error)` that REJECTS unknown component names at compile time via a typed enum or an unexported `componentName` type with constants — avoids label-cardinality explosion from typos. Existing Phase 2 BUG-02 `loxilb_agent_api_decode_errors_total{endpoint, error_type}` is the SEPARATE, narrower decode-error surface; it does NOT collapse into `agent_errors_total{component="api"}` because the `error_type` label captures decode/validation/deadline distinctions that the new counter doesn't.

### PROD-04 — Cardinality guards

- **D-12: Drop-with-counter, per-metric LRU bound at 1024.** Variable-cardinality labels in scope (planner audits with `grep -rn 'WithLabelValues\|MustRegister' pkg/`):
  - `loxilb_agent_kernel_execution_time_seconds{pid, kernel_name}` (Phase 2.1 METRICS-01a)
  - `loxilb_agent_kernel_thread_execution_count{pid, kernel_name}` (Phase 2.1 METRICS-01b)
  - `loxilb_agent_kernel_thread_exit_time_ns{pid, kernel_name}` (Phase 2.1 METRICS-01c)
  - `loxilb_agent_process_*{pid, process_name}` family
  - any others surfaced by the audit
  
  Implementation: a bounded LRU per metric (e.g., `hashicorp/golang-lru/v2` already in go.mod from Phase 2.1 D-12) wrapping the `*prometheus.CounterVec` / `*prometheus.GaugeVec` so `WithLabelValues` calls go through a guarded shim. On cap-hit: drop the new label set, increment `agent_errors_total{component="cardinality"}`, emit a once-per-minute slog.Warn with the metric name + dropped label values. Cap value (1024) is a planner-chosen sane default; not configurable in v1 (deferred to ThresholdsConfig if ops demand).
- **D-13: Bounded label sets stay literal-bound.** Already-bounded labels like `agent_errors_total{component}` (8 values, D-11), `loxilb_agent_api_decode_errors_total{endpoint, error_type}` (2 endpoints × 4 error_types = 8 combos, Phase 2 D-11), `gpu_*{device_id, device_name}` (cardinality bounded by physical GPU count) are NOT routed through the LRU shim — the shim only protects metrics with operator/workload-controlled labels. Audit doc records the binding for each label set.

### PROD-01 — Graceful shutdown

- **D-14: Sweep, don't refactor.** The `errgroup.WithContext` skeleton at `main.go:185` + 10s bounded `<-shutdownCtx.Done()` at `main.go:285` + `signal.Notify(SIGINT/SIGTERM/SIGHUP)` at `main.go:172` (Phase 3 DEP-03 + Phase 5 CONF-06) is the existing scaffold. Phase 6 PROD-01 audits remaining goroutines that are NOT yet in the errgroup and folds them in:
  - `pkg/gpumon/grpc.go:109,117` — two unmanaged goroutines (one runs `server.Serve(listener)`, one waits on `ctx.Done()` and calls `Stop()`). The `Serve` goroutine returns when `GracefulStop()` runs but doesn't propagate the error. Refactor `grpcServerImpl.Start` to return a function that the parent errgroup calls (`eg.Go(func() error { return s.server.Serve(listener) })`) and drop the inline goroutines.
  - `pkg/gpumon/prometheus.go:server.ListenAndServe` (planner audits the exact pattern) — exporter HTTP server; same treatment.
  - `pkg/mcp/server.go:Stop` (line 217) + `pkg/mcp/discovery/registry.go` registry goroutines — `MCPServer.Stop()` stays the public surface but the ctx-propagation path needs to be deterministic so `eg.Wait()` in main.go sees the MCP shutdown error if any.
  - `pkg/gpumon/monitor.go:collectAndProcess` loop — already context-cancellation-aware; verify it returns on `ctx.Done()` and logs at slog.Info.
- **D-15: Phase 5 D-15 Enable* SIGHUP promotion is DEFERRED.** `EnableMCPServer` / `EnableCommonProbe` / `EnableVLLMMonitoring` stay restart-required in Phase 6. Rationale: live-toggling a subsystem requires per-subsystem `Start()` / `Stop()` symmetry under errgroup, which intersects Phase 7 PLUG-04 graceful-degradation work. PROD-01 sweeps existing goroutines into the errgroup; it does NOT introduce dynamic add/remove of workers. Promote in a Phase 6.x amendment AFTER Phase 7 PLUG-04 lands the lifecycle hooks.
- **D-16: 10s bound is hardcoded in v1.** Configurable shutdown timeout (Phase 3 D-11 deferred-idea, Phase 5 deferred-ideas list bullet 1) stays deferred. K8s `terminationGracePeriodSeconds: 30` gives 20s headroom on top of the 10s drain. If operators report 10s-too-tight in real deployments, promote to `ThresholdsConfig.ShutdownTimeout` in a Phase 6.x amendment.

### PROD-06 — MCP server hardening

- **D-17: Hardcoded time-range bounds in v1 — `max_range=30d`, `max_step=1h`, `max_points=10000`.** Bounds enforced inside `pkg/mcp/tools/timeseries.go` (and any other tool that takes time-range args — planner audits) via a shared `validateTimeRange(start, end, step)` helper. Bound violations return `mcp.NewToolResultError("range_too_wide", "max_range=30d, requested=...")` with structured fields. Configurable bounds (`ThresholdsConfig.MCPMaxRange/MCPMaxStep/MCPMaxPoints`) deferred to a Phase 6.x amendment if real deployments hit them.
- **D-18: Explicit `s.registry.Stop()` in `MCPServer.Stop` (`pkg/mcp/server.go:217`).** Audit shows `MCPServer.Stop` exists but the planner verifies it explicitly cancels the registry context AND waits for the registry's discovery + health-check goroutines to exit. Add a per-call slog.Debug ("mcp_registry_stopped") so the shutdown trace is observable. Tie into PROD-01 D-14 — the parent `eg.Wait()` should see the MCP shutdown completion.
- **D-19: NO rate limiting in v1.** MCP is opt-in (`--enable-mcp-server`) and off-by-default. A token-bucket per-client (IP) or global QPS cap would close a real DoS surface (a runaway LLM agent hammering the endpoint with timeseries queries that cascade into Prometheus load) but adds tunables, memory footprint (one bucket per IP), and config fields. Deferred to v2; if real ops surface a problem, add `golang.org/x/time/rate` per-IP token bucket with hardcoded defaults first (no config), then promote to config in a follow-on.
- **D-20: Structured errors throughout.** Every MCP tool that currently returns a plain string error converts to `mcp.NewToolResultError(code, message)` with stable `code` values (`invalid_argument`, `range_too_wide`, `agent_unreachable`, `prometheus_error`, `internal`). LLM-side tool callers can switch on `code`; humans still read `message`. Planner greps `pkg/mcp/tools/*.go` for current error returns and rewrites them.

### Cross-cutting design

- **D-21: New `pkg/healthz` package — minimal scope.** A small package owning the two `http.HandlerFunc` factories (`Liveness()`, `Readiness(monitorReady, shuttingDown *atomic.Bool)`) plus a constructor that the Prometheus exporter setup wires into the mux. Lives at `pkg/healthz/handlers.go` (~80 lines). Alternative: inline handlers in `pkg/gpumon/prometheus.go` — rejected because the `monitorReady` flag is owned by `pkg/gpumon/monitor.go` and inlining couples the exporter to the monitor; a separate package keeps the dep direction `prometheus → healthz ← monitor`.
- **D-22: Single TLS config-load site.** `options.TLSConfig` → `*tls.Config` translation lives in a new helper `options/tls.go:BuildTLSConfig() (*tls.Config, error)` that both `pkg/gpumon/grpc.go:Start` and any future TLS-using surface call. Mirrors Phase 2 D-05 single-install discipline. The helper validates cert/key files actually load (catches "file is readable but PEM is malformed" — Phase 5 D-09 only checks existence, not content).
- **D-23: Backward compatibility is non-negotiable.** Phase 5 D-19 contract holds: existing operator config files (anything `manifests/configmap.yaml` ships, anything operators have on disk) MUST continue to load + run unchanged after Phase 6. Three rules: (1) every new field has a default that matches today's behavior (TLS off, no health endpoints required to be enabled, no rate limiting); (2) no existing field is renamed or removed; (3) the gRPC API JSON contract preserved verbatim — `golden_test.go` regression tests stay green. Phase 6 verifies via the Phase 5 regression test that loads `manifests/configmap.yaml` verbatim into `Options`.
- **D-24: No new top-level dependency for TLS or interceptors.** Stdlib `crypto/tls` + `crypto/x509` cover everything needed. `go-grpc`'s built-in `credentials.NewTLS`, `grpc.UnaryInterceptor`, `peer.FromContext` cover the gRPC side. `prometheus.NewGaugeFunc` + `runtime/debug.ReadBuildInfo` cover self-metrics. No `go-spiffe`, no `protovalidate`, no `golang.org/x/time/rate` (deferred). `hashicorp/golang-lru/v2` already in go.mod (Phase 2.1 D-12) covers PROD-04 cardinality LRU.

### Testing & commit discipline

- **D-25: Wave 0 t.Skip scaffolds — REQUIRED for Phase 6.** Mirrors Phase 5 D-21 / Phase 3 D-17 / Phase 2.1 D-14 / Phase 2 D-23. Phase 6 introduces multiple new code paths (health handlers, gRPC interceptor, TLS config load, self-metrics, cardinality guard, MCP bounds), each needs a matching test in Wave 1+. Wave 0 plan ships:
  - `pkg/healthz/handlers_test.go` — `TestReadyzReturns503BeforeFirstTick`, `TestReadyzReturns200AfterFirstTick`, `TestReadyzFlipsTo503OnShutdown`, `TestHealthzAlwaysReturns200` (`t.Skip("un-gated by Plan 06-02 (PROD-02 health endpoints)")`)
  - `pkg/gpumon/grpc_interceptor_test.go` — `TestInterceptorIncrementsErrorCounter`, `TestInterceptorRecoversPanic`, `TestValidateRequestRejectsBadMinScore` (`t.Skip("un-gated by Plan 06-05 (PROD-05 grpc hardening)")`)
  - `options/tls_test.go` — `TestBuildTLSConfigEnabled`, `TestBuildTLSConfigRequireClientCert`, `TestBuildTLSConfigRejectsMissingCert` (`t.Skip("un-gated by Plan 06-07 (SEC-01 grpc TLS)")`)
  - `pkg/gpumon/self_metrics_test.go` — `TestBuildInfoPopulated`, `TestUptimeMonotonic`, `TestErrorsTotalRejectsUnknownComponent` (`t.Skip("un-gated by Plan 06-03 (PROD-03 self-metrics)")`)
  - `pkg/gpumon/cardinality_test.go` — `TestCardinalityCapDropsAndCounts`, `TestCardinalityWarnRateLimited` (`t.Skip("un-gated by Plan 06-04 (PROD-04 cardinality guards)")`)
  - `pkg/mcp/tools/timeseries_bounds_test.go` — `TestTimeseriesRejectsRangeTooWide`, `TestTimeseriesRejectsTooManyPoints` (`t.Skip("un-gated by Plan 06-06 (PROD-06 MCP hardening)")`)
  Stdlib-only imports per the established pattern; `testify` / `crypto/tls` / `prometheus/testutil` / etc. land with the un-gating plan.
- **D-26: Per-requirement atomic commits — strawman 9 commits.** Mirrors Phase 5 D-22:
  1. `chore(06-01): wave 0 t.Skip scaffolds for PROD-01..06 + SEC-01`
  2. `feat(06-02): healthz + readyz endpoints (PROD-02)` — `pkg/healthz/`, mux registration in `pkg/gpumon/prometheus.go`, `monitorReady` flip in `monitor.go:collectAndProcess`, lame-duck flip in `main.go`, un-gate `handlers_test.go`
  3. `feat(06-03): build_info + uptime + errors_total self-metrics (PROD-03)` — registrations in `pkg/gpumon/prometheus.go`, ldflags variables in `main.go`, `recordError` helper, un-gate `self_metrics_test.go`
  4. `feat(06-04): cardinality LRU guard on kernel/process metrics (PROD-04)` — guarded shim around `*MetricVec` registrations, un-gate `cardinality_test.go`
  5. `feat(06-05): grpc UnaryInterceptor + per-handler validators (PROD-05)` — `loxilbAgentInterceptor`, `validateRequest` helpers in `grpc.go:GetEndpointHealth/QueryCapacity`, un-gate `grpc_interceptor_test.go`
  6. `feat(06-06): MCP time-range bounds + structured errors + clean registry shutdown (PROD-06)` — `validateTimeRange` helper, `NewToolResultError` rewrites, `MCPServer.Stop` audit, un-gate `timeseries_bounds_test.go`
  7. `refactor(06-07): sweep grpc/exporter/MCP goroutines into top-level errgroup (PROD-01)` — `grpc.go:Start` + `prometheus.go:Start` return errgroup-friendly closures; `main.go` adopts; un-gate any related tests (mostly already covered by Phase 3 `monitor_errgroup_test.go`)
  8. `feat(06-08): grpc TLS/mTLS via Options.TLS (SEC-01)` — `TLSConfig` schema + defaults + validators, `BuildTLSConfig` helper in `options/tls.go`, `grpc.NewServer` integration, configmap.yaml `tls:` section append, un-gate `tls_test.go`
  9. `docs(06-09): close phase 6 — checkbox flips + ROADMAP plan count`
- **D-27: D-07 build-discipline gate binds heavily.** All 9 commits except 01 + 09 touch `pkg/gpumon/`, `pkg/healthz/` (new), or `pkg/mcp/`. Per PROJECT.md §Constraints D-07: every plan whose `<verify>` block touches `pkg/commonmon/`, `pkg/gpumon/`, `pkg/aimon/`, or any cgo file MUST run `./scripts/remote-gate.sh "make build"` before commit. Commit 01 (test scaffolds, no behavior) + commit 09 (docs only) are darwin-fast-loop sufficient. Commits 02..08 ALL bind the Linux remote-gate.
- **D-28: Regression-baseline tests stay green.** Per-commit triple:
  - `make build && GOOS=darwin go vet ./...` (every commit)
  - `./scripts/remote-gate.sh "make build"` (commits 02..08)
  - `go test ./...` — preserve: Phase 1 `pkg/gpumon/golden_test.go`, Phase 2 BUG-02 `pkg/gpumon/grpc_decode_test.go`, Phase 2.1 `pkg/gpumon/kernel_metrics_test.go`, Phase 3 DEP-01 `pkg/gpumon/nvml_graceful_test.go` + `pkg/commonmon/monitor_errgroup_test.go`, Phase 5 CONF-04 `options/options_validation_test.go` + CONF-05 `options/banner_test.go` + CONF-06 `options/reload_test.go`. The gRPC golden fixtures pin the `loxilb_agent_*` external contract; PROD-05 D-04 validators MUST NOT change any field name or type seen in `testdata/golden/grpc_*.json`.
- **D-29: In-phase docs alignment commit (matches Phase 1 D-17 / Phase 2.1 D-16 / Phase 3 D-20 / Phase 4 D-21 / Phase 5 D-25).** Commit 09 flips:
  - `PROJECT.md §Active` checkboxes for "Production-ready logging and observability", "Graceful shutdown with explicit WaitGroup coordination", "Proper error handling", "gRPC TLS/mTLS support for the loxilb↔agent control channel (SEC-01)"
  - `REQUIREMENTS.md §Production Hardening` — flip PROD-01..06 + SEC-01 from `[ ]` to `[x]` + Traceability table Status column from Pending to Complete
  - `ROADMAP.md §Phase 6` — fill in `**Plans**: 9 plans` (matching D-26 commit count) + flip `[ ]` to `[x]` on the phase line
  - `ROADMAP.md §Progress table` (if present) — Phase 6 row from `0/TBD, Not started` to `9/9, Complete, 2026-MM-DD`
  Single atomic commit, lands AFTER the 8 work commits. No source code in this commit.

### Claude's Discretion

- **`/healthz` body content** — minimal `200 OK\n` text vs JSON `{"status":"ok","uptime":N}`. Recommended: minimal text body — kubelet doesn't read the body, ops can hit `/metrics` for detail.
- **`/readyz` body content** — minimal `200 OK\n` / `503 Service Unavailable\n` text. Same rationale.
- **`monitorReady` storage** — package-level `*atomic.Bool` in `pkg/gpumon/monitor.go` exposed via getter, OR field on `*GPUMonitor` exposed via method. Recommended: field on `*GPUMonitor` with method `IsReady()` for testability; healthz handler factory takes the getter as a function.
- **Cardinality cap value** — 1024 is the strawman; planner may pick 256 or 4096 if grep audit suggests a tighter/looser bound is appropriate for the actual label cardinality observed in test deployments.
- **Whether `agent_uptime_seconds` is a `Gauge` updated by `prometheus.NewGaugeFunc` (one closure, no goroutine) or a regular `Gauge` updated by a ticker goroutine.** Recommended: `NewGaugeFunc` — zero-cost when not scraped, no goroutine to manage in shutdown.
- **Whether `pkg/healthz/` is a separate package or inlined in `pkg/gpumon/prometheus.go`.** Recommended per D-21: separate package, dep direction `prometheus → healthz ← monitor`, ~80 lines is past the inline-or-extract threshold.
- **Whether the gRPC interceptor logs every RPC at slog.Debug or only non-OK at slog.Warn.** Recommended: every RPC at slog.Debug (operators set `LOG_LEVEL=info` to silence), non-OK additionally increments `agent_errors_total{component="grpc"}` always.
- **TLS minimum version** — `tls.VersionTLS12` (broad compat) vs `tls.VersionTLS13` (modern only). Recommended: TLS 1.2 minimum, prefer 1.3 (`MinVersion: VersionTLS12, CipherSuites: nil` lets Go default modern suites for 1.2).
- **Whether `tls.RequireAndVerifyClientCert` is an additional ClientAuth tier vs replacing the server-only mode.** Built into the typed semantic: when `RequireClientCert=false`, `ClientAuth: tls.NoClientCert`; when `true`, `ClientAuth: tls.RequireAndVerifyClientCert`. No middle tier (`VerifyClientCertIfGiven`) — keep the binary on/off semantic clean.
- **gRPC interceptor location** — `pkg/gpumon/grpc.go` (alongside server) vs new `pkg/gpumon/grpc_interceptor.go` (separate file). Recommended: separate file once the interceptor + helpers exceed ~100 lines.
- **Whether to register `prometheus.NewBuildInfoCollector()` in addition to the custom `agent_build_info`.** The Prometheus stdlib collector emits `go_*` and `process_*` metrics — different surface; keep both. If `NewBuildInfoCollector` is already registered (planner audits), no action; if not, register it alongside the new gauges in commit 03.
- **Nine-commit count flexibility.** D-26 specifies 9 commits as the strawman. If PROD-04 cardinality LRU is small enough to merge with PROD-03 self-metrics, drop to 8. If SEC-01 TLS needs a pre-refactor commit to extract the existing `grpc.NewServer` setup, split to 10. Either acceptable; binding constraint is "atomic per requirement, with the test triple green after each".
- **Whether `agent_errors_total` increments are best-effort (just count) or also propagate up to the parent errgroup as errors.** Recommended: best-effort — the counter is observability surface; only fatal startup conditions cancel the errgroup. Per-RPC errors that increment the counter should NOT cancel siblings.
- **Whether `pkg/gpumon/grpc.go:GetEndpointHealth/QueryCapacity` validators run BEFORE or AFTER the interceptor logs the request.** Recommended: validators run inside the handler (after interceptor entry, before business logic) — interceptor log records the RPC was received; validation failure surfaces as `codes.InvalidArgument` and is logged at the interceptor exit.

</decisions>

<canonical_refs>
## Canonical References

**Downstream agents MUST read these before planning or implementing.**

### Phase scope + success criteria (authoritative)
- `.planning/ROADMAP.md` §Phase 6 — Goal, Requirements (PROD-01..06, SEC-01), 6 Success Criteria
- `.planning/REQUIREMENTS.md` §Production Hardening — full requirement text including SEC-01 TLS/mTLS wording (default plaintext, refused-when-on, optional client cert verification)
- `.planning/PROJECT.md` §Active + §Constraints + §Key Decisions — TLS-on-by-default-NO + plaintext-default-YES (D-19 backward-compat), Go ≥1.21 floor (DEP-05), **D-07 build-discipline gate** (PROJECT.md §Constraints; binds commits 02..08 per D-27)
- `.planning/STATE.md` §Accumulated Context — full prior-decision log; Phase 5 closure note 2026-04-28

### Prior-phase context (read for inheritance patterns)
- `.planning/phases/05-dynamic-configuration/05-CONTEXT.md` §D-12 (CONF-05 redactedKeys stub now populated for SEC-01) + §D-15 (UNSAFE-on-SIGHUP allow-list — SEC-01 D-08 inherits) + §D-19 (backward-compat hard contract — D-23 inherits) + §D-21 (Wave-0 t.Skip — D-25 inherits) + §D-22..D-25 (per-requirement atomic commits + remote-gate + in-phase docs alignment — D-26..D-29 inherit)
- `.planning/phases/03-dependency-modernization/03-CONTEXT.md` §D-10..D-12 (errgroup adoption + 10s bounded shutdown + context.Canceled-not-an-error semantics — PROD-01 D-14..D-16 extends) + §D-17 (fake-feeder unit tests — D-25 inherits)
- `.planning/phases/02-critical-bug-fixes/02-CONTEXT.md` §D-10..D-13 (BUG-02 decode-error counter + endpoint label set — PROD-05 D-04 preserves; agent_errors_total{component="grpc"} is the GENERAL counter, not a replacement) + §D-25..D-26 (per-requirement atomic commits + commit ordering)
- `.planning/phases/02.1-kernel-metrics-recovery-inserted/02.1-CONTEXT.md` §D-12 (hashicorp/golang-lru/v2 already in go.mod — PROD-04 D-12 reuses without new dep) + §D-13..D-16 (atomic-commits + in-phase docs alignment template)
- `.planning/phases/02.0.5-phase1-build-gate-closure-inserted/02.0.5-CONTEXT.md` — Linux build-gate enforcement (D-07 origin); Phase 6 commits 02..08 bind the gate per D-27

### Codebase baseline (read-only reference)
- `.planning/codebase/ARCHITECTURE.md` §Component Diagram + §Data Flow + §Graceful Shutdown — the existing 2s drain noted at the bottom is the Phase 3 baseline that PROD-01 already replaced; current state is the 10s bounded `select` at `main.go:285`
- `.planning/codebase/INTEGRATIONS.md` §loxilb Load Balancer — gRPC on `:50051` is SEC-01's surface; "Custom JSON-over-gRPC" wording confirms PROD-05 D-04's debt-deferral stance
- `.planning/codebase/INTEGRATIONS.md` §MCP Server — `:8888` HTTP/stdio; PROD-06 hardens this
- `.planning/codebase/INTEGRATIONS.md` §Prometheus — `:9090/metrics` mux; PROD-02 D-03 adds `/healthz` + `/readyz` here
- `.planning/codebase/CONCERNS.md` §Technical Debt §"gRPC without protobuf IDL" — explicitly noted; D-04 keeps it as v2 debt
- `.planning/codebase/CONCERNS.md` §Security Considerations §"gRPC server unauthenticated" — explicitly closed by SEC-01
- `.planning/codebase/CONCERNS.md` §Security Considerations §"MCP server unauthenticated" — PARTIALLY closed (PROD-06 hardens DoS surface, NOT auth — auth deferred to v2)
- `.planning/codebase/CONCERNS.md` §Performance Risks §"Per-collection mutex contention" — out of scope for Phase 6 (deferred performance work per PROJECT.md §Out of Scope)
- `.planning/codebase/STACK.md` — confirms current deps; D-24 holds "no new top-level dep" line
- `.planning/codebase/STRUCTURE.md` §`pkg/` + §Naming Conventions — confirms `pkg/healthz/` (D-21) follows the existing per-package layout

### Implementation anchors (files to modify / read)
- **PROD-02 (health endpoints):**
  - `pkg/gpumon/prometheus.go:67,135,589` — `http.Server` construction; D-03 mux `/healthz` + `/readyz` registration
  - `pkg/gpumon/monitor.go:collectAndProcess` — D-01 `monitorReady` flip after first successful tick
  - `main.go` first `select` (around line 270) — D-02 `shuttingDown` flip on SIGTERM/SIGINT BEFORE `cancel()`
  - New file: `pkg/healthz/handlers.go` (D-21) — `Liveness()` + `Readiness(getMonitorReady, getShuttingDown)` factories
- **PROD-03 (self-metrics):**
  - `pkg/gpumon/prometheus.go` — D-10 `agent_build_info` + `agent_uptime_seconds` + `agent_errors_total` registrations alongside existing metrics
  - `main.go` package scope — `var version = "(devel)"`, `var commit = ""`; ldflags target
  - New helper: `pkg/gpumon/errors.go` (or inline in `prometheus.go`) — `recordError(component, err)` typed-component shim per D-11
- **PROD-04 (cardinality):**
  - `pkg/gpumon/prometheus.go:114-116` (Phase 2.1 kernel metrics registrations) — D-12 wrap `WithLabelValues` in LRU shim
  - `pkg/gpumon/process_*` registrations (planner audits) — same treatment
  - New helper: `pkg/gpumon/cardinality.go` — bounded LRU shim per D-12
- **PROD-05 (gRPC hardening):**
  - `pkg/gpumon/grpc.go:102` — `grpc.NewServer(grpc.UnaryInterceptor(loxilbAgentInterceptor))`
  - `pkg/gpumon/grpc.go:203 (GetEndpointHealth)` + `pkg/gpumon/grpc.go:244 (QueryCapacity)` — D-04 `validateRequest()` calls inside handlers
  - New file: `pkg/gpumon/grpc_interceptor.go` (D-Discretion) — `loxilbAgentInterceptor` + `validateGPUHealthRequest` / `validateCapacityRequest` helpers
- **PROD-06 (MCP hardening):**
  - `pkg/mcp/tools/timeseries.go` (and any other tool with time-range args — planner audits) — D-17 `validateTimeRange` helper + `mcp.NewToolResultError` rewrites
  - `pkg/mcp/server.go:217 (MCPServer.Stop)` — D-18 explicit `s.registry.Stop()` + slog.Debug audit trail
  - `pkg/mcp/discovery/registry.go` — registry's discovery + health-check goroutines drain on context cancel
- **PROD-01 (graceful shutdown sweep):**
  - `pkg/gpumon/grpc.go:88-122 (Start)` — D-14 fold inline goroutines into errgroup-friendly return signature
  - `pkg/gpumon/prometheus.go:server.ListenAndServe` (planner audits exact site) — same treatment
  - `pkg/gpumon/monitor.go:collectAndProcess` — verify ctx-cancel-clean exit (already mostly there)
  - `main.go:185 (errgroup.WithContext)` + `main.go:215..230 (eg.Go closures)` — wrap the gRPC server + Prometheus exporter as additional `eg.Go` workers
- **SEC-01 (gRPC TLS/mTLS):**
  - `options/options.go` — D-06 `TLSConfig` group + defaults + Validate cross-field rule (per D-07-style validators)
  - `options/options.go:Validate()` — D-07-style validators wired into existing `errors.Join` aggregation
  - New file: `options/tls.go` — D-22 `BuildTLSConfig() (*tls.Config, error)` helper
  - `pkg/gpumon/grpc.go:102 (grpc.NewServer)` — `grpc.Creds(credentials.NewTLS(tlsCfg))` when `Enabled=true`
  - `manifests/configmap.yaml` — append `tls:` section with comments per D-23
- **D-25 (Wave 0):**
  - New files: `pkg/healthz/handlers_test.go`, `pkg/gpumon/grpc_interceptor_test.go`, `options/tls_test.go`, `pkg/gpumon/self_metrics_test.go`, `pkg/gpumon/cardinality_test.go`, `pkg/mcp/tools/timeseries_bounds_test.go` — all `t.Skip` with un-gate-plan markers per D-25
- **D-29 (docs alignment):**
  - `.planning/PROJECT.md` §Active checkboxes
  - `.planning/REQUIREMENTS.md` §Production Hardening + Traceability table
  - `.planning/ROADMAP.md` §Phase 6 line + Plans count

### Build-discipline gate
- `scripts/remote-gate.sh` — Linux testbed gate (PROJECT.md §Constraints D-07); MUST be invoked for commits 02..08 per D-27

### External library / spec reference
- `crypto/tls` (stdlib) — https://pkg.go.dev/crypto/tls — D-09 server config (MinVersion, ClientAuth, ClientCAs)
- `crypto/x509` (stdlib) — https://pkg.go.dev/crypto/x509 — D-22 BuildTLSConfig CA pool from PEM
- `google.golang.org/grpc/credentials` — https://pkg.go.dev/google.golang.org/grpc/credentials — `NewTLS` for D-09
- `google.golang.org/grpc.UnaryInterceptor` — https://pkg.go.dev/google.golang.org/grpc#UnaryInterceptor — D-04 interceptor registration
- `google.golang.org/grpc/peer` — https://pkg.go.dev/google.golang.org/grpc/peer — `FromContext` for client peer info in interceptor (D-05 logging)
- `runtime/debug.ReadBuildInfo` — https://pkg.go.dev/runtime/debug#ReadBuildInfo — D-10 commit/go_version source
- `prometheus.NewGaugeFunc` — https://pkg.go.dev/github.com/prometheus/client_golang/prometheus#NewGaugeFunc — D-Discretion uptime gauge
- `prometheus.NewBuildInfoCollector` — https://pkg.go.dev/github.com/prometheus/client_golang/prometheus/collectors#NewBuildInfoCollector — D-Discretion stdlib build-info
- `hashicorp/golang-lru/v2` (already in go.mod from Phase 2.1 D-12) — D-12 cardinality LRU
- `mcp.NewToolResultError` — `github.com/mark3labs/mcp-go` — D-20 structured errors

</canonical_refs>

<code_context>
## Existing Code Insights

### Reusable Assets
- **`errgroup.WithContext` skeleton at `main.go:185`** + 10s bounded `<-shutdownCtx.Done()` at `main.go:285` (Phase 3 DEP-03). PROD-01 D-14 sweeps remaining goroutines INTO this skeleton; it does NOT rebuild the lifecycle.
- **`signal.Notify(SIGINT, SIGTERM, SIGHUP)` at `main.go:172`** (Phase 5 CONF-06). PROD-02 D-02 attaches the lame-duck `shuttingDown` flip to the same SIGTERM/SIGINT case path.
- **`http.Server` at `pkg/gpumon/prometheus.go:589`** — single Prometheus exporter listener; D-03 reuses the underlying `http.ServeMux` for `/healthz` + `/readyz` registration.
- **`grpc.NewServer` at `pkg/gpumon/grpc.go:102`** — single gRPC server construction; D-04 + D-09 add `grpc.UnaryInterceptor(...)` + `grpc.Creds(...)` options here.
- **Phase 2 BUG-02 `loxilb_agent_api_decode_errors_total{endpoint, error_type}`** — separate from PROD-03 `agent_errors_total{component}`; D-11 keeps both.
- **Phase 2.1 METRICS-01a..d kernel metrics with `{pid, kernel_name}` labels** — already in `pkg/gpumon/prometheus.go:114-116`; D-12 wraps these registrations with the cardinality LRU shim.
- **Phase 5 CONF-05 `LogEffectiveConfig` banner with `redactedKeys` stub (D-12)** — SEC-01 D-06 adds new `TLS.*` fields; the redaction allow-list in CONF-05 D-12 was designed for this — but the v1 decision is "no secrets in TLS schema" (paths, not keys), so `redactedKeys` stays empty even after SEC-01 lands. Document the absence so future contributors don't add unnecessary redaction entries.
- **Phase 5 CONF-06 reload allow-list pattern (D-14 + D-15)** — SEC-01 D-08 EXTENDS the UNSAFE-on-SIGHUP allow-list to include `tls.*` keys; pattern is identical (slog.Warn + keep live config + require restart for change to take effect).
- **`pkg/mcp/server.go:217 (MCPServer.Stop)`** — exists; D-18 audits it for explicit `registry.Stop()` propagation and adds a slog.Debug trace.
- **`hashicorp/golang-lru/v2`** — already in `go.mod` from Phase 2.1 D-12 (kernel TopK); D-12 reuses for PROD-04 cardinality guard.
- **`testdata/golden/grpc_*.json`** — Phase 1 TEST-00 + Phase 2 BUG-02 + Phase 2.1 D-19 regression baseline; PROD-05 D-04 + SEC-01 D-09 MUST NOT regress these.

### Established Patterns (carried forward)
- **Per-requirement atomic commits + Darwin fast-loop + remote-gate for cgo touch** (Phase 2 D-25 + Phase 3 D-18 + Phase 4 D-19 + Phase 5 D-22 + PROJECT.md §Constraints D-07) — D-26..D-28 follow.
- **In-phase docs alignment commit at phase close** (Phase 1 D-17 + Phase 2.1 D-16 + Phase 3 D-20 + Phase 4 D-21 + Phase 5 D-25) — D-29 follows.
- **Wave 0 t.Skip scaffolds when adding new code paths** (Phase 2 D-23 + Phase 2.1 D-14 + Phase 3 D-17 + Phase 5 D-21) — D-25 follows; Phase 6 has many new code paths so the pattern applies.
- **Single install / single read site for cross-cutting state** (Phase 2 D-05 slog install discipline + Phase 5 D-11 banner emit discipline) — SEC-01 D-22 single TLS-config-load site preserves this.
- **Backward-compat-by-default-preservation** (Phase 3 D-04 + Phase 5 D-19) — D-23 holds: TLS off by default, health endpoints have no opt-in flag (always-on once Phase 6 ships), gRPC JSON contract preserved.
- **No new top-level deps** (Phase 4 D-Discretion + Phase 5 D-09 + STACK.md) — D-24 holds the line on go-spiffe/protovalidate/x/time/rate.
- **Stub-pattern discipline** (Phase 4 STUB-01..03 + Phase 2 D-17 `_stub.go` suffix) — `pkg/healthz/` is platform-agnostic (no cgo, stdlib net/http only) so no `_linux.go`/`_stub.go` split needed.

### Integration Points
- `main.go:159..285` — top-level lifecycle (errgroup + signal.Notify + bounded shutdown). PROD-01 D-14 sweeps remaining goroutines in; PROD-02 D-02 lame-duck flip; PROD-03 D-10 ldflags variables.
- `pkg/gpumon/prometheus.go` — Prometheus registry + `http.Server` + mux. PROD-02 D-03 mux registration; PROD-03 D-10 metric registrations; PROD-04 D-12 LRU shim wrapping vector metrics.
- `pkg/gpumon/grpc.go` — gRPC server. PROD-05 D-04 interceptor + validators; SEC-01 D-09 TLS creds.
- `pkg/gpumon/monitor.go:collectAndProcess` — first-tick site for `monitorReady` flip (PROD-02 D-01).
- `pkg/mcp/server.go:217 (MCPServer.Stop)` + `pkg/mcp/discovery/registry.go` — MCP shutdown surface (PROD-06 D-18).
- `pkg/mcp/tools/timeseries.go` (and other tools) — time-range bound enforcement site (PROD-06 D-17).
- `options/options.go` — `Options` schema; SEC-01 D-06 + D-07 `TLSConfig` + validators.
- New file: `options/tls.go` — D-22 `BuildTLSConfig` helper.
- New package: `pkg/healthz/` — D-21 health/readiness handler factories.
- `manifests/configmap.yaml` — TLS schema mirror (D-23).
- `PROJECT.md` + `REQUIREMENTS.md` + `ROADMAP.md` — D-29 phase-close docs alignment.

### Known Landmines
- **`pkg/gpumon/grpc.go` is a misnomer** — file is named `grpc.go` but holds BOTH a real gRPC server (`grpcServerImpl` with `grpc.NewServer` at line 102) AND an HTTP/JSON handler (`JSONHandler.HandleHealth` at line 307, Phase 2 BUG-02 site). PROD-05 D-04 hardens the gRPC server (lines 75–272); the JSON HTTP path was already hardened in Phase 2. Don't conflate the two — they have different concerns.
- **The "JSON-over-gRPC" debt is intentional in Phase 6.** D-04 explicitly stays on JSON-over-gRPC; closing the protobuf-IDL debt is v2. The interceptor + per-handler validators add structured behavior without changing the wire contract. `golden_test.go` regression catches any accidental wire-format drift.
- **`tls.cert_path` is a path, not a secret.** D-12 of CONF-05 documented `tls.cert_password` as the example for redaction; in v1 there is no such field. The redaction allow-list stays empty after SEC-01 lands. Future contributors should NOT add `tls.cert_path` to redacted keys — the path is operator-visible (and indeed expected to appear in the `effective_configuration` banner so operators can verify the file the agent loaded).
- **`/readyz` flip-to-503 timing matters.** PROD-02 D-02 sets `shuttingDown=true` BEFORE `cancel()`. If the order is reversed (cancel first, then flip), the gRPC/exporter listeners may shut down before K8s endpoints controller sees `/readyz=503`, causing in-flight requests to be dropped instead of drained. The 10s bounded `select` in `main.go:285` gives the lame-duck window time to be observed.
- **`monitorReady` is a one-shot flag.** Once flipped to `true` by `collectAndProcess`'s first tick, it stays `true`. It does NOT flip back to `false` if collection later fails — Phase 6 D-01 explicitly chose stable boot-complete semantics over flapping. If real ops need flap detection, that's a Phase 6.x amendment with its own gray area.
- **Cardinality LRU eviction semantics.** D-12 picks "drop new label sets when full" — the LRU evicts the LEAST RECENTLY USED entry, but the prometheus client library's `*MetricVec` retains the metric forever (no `DeleteLabelValues` call). Naive LRU integration would diverge: LRU evicts entry X, but Prometheus still scrapes its zero (or stale) value forever. Planner picks: either (a) call `DeleteLabelValues(...)` on eviction (active GC of Prometheus state) or (b) the LRU is a LIMIT (block new additions when full, evict only on explicit cleanup) rather than RECENCY-driven. Recommended (b): pure cap-with-counter, no LRU eviction; rename helper to "BoundedLabelGuard" if (b) chosen. Document choice in commit body.
- **TLS handshake errors don't surface in `agent_errors_total{component="grpc"}`.** The interceptor only sees RPCs that completed handshake; failed-handshake clients (plaintext when TLS on, bad cert chain) are logged by go-grpc transport layer at info level. Planner verifies the log level; if plaintext refusal needs a counter, add `agent_errors_total{component="grpc"}.WithLabelValues("handshake_failure")` via a `grpc.StatsHandler` instead. Recommended: not in v1; rely on go-grpc's internal log + `grpc_handshake_failure_total{}` if go-grpc exposes one.
- **`prometheus.NewGaugeFunc` re-evaluates the closure on every scrape.** That's fine for `agent_uptime_seconds = time.Since(startTime).Seconds()` (cheap), but a similar pattern with a heavy closure (e.g., aggregating per-CPU counters) would be expensive. PROD-03 D-Discretion's "uptime via NewGaugeFunc" is correct; future PROD-X self-metrics should evaluate cost.
- **MCP `validateTimeRange` boundaries are inclusive vs exclusive.** D-17 says `max_range=30d`; planner picks: is exactly `30 * 24h` allowed (`<=`) or rejected (`<`)? Recommended `<=` (operators picking "30 days" should not be off-by-one rejected). Document choice in tool error messages so callers see the boundary.
- **`pkg/healthz/` package name collision risk.** `healthz` is a common Go-K8s convention; if a vendored dep or future Phase 8 K8s code already imports `k8s.io/apimachinery/pkg/...healthz...`, the local package may conflict. Recommended: keep the name `healthz` and use the import alias if needed.
- **Phase 5 D-15 deferred Enable* keys are still UNSAFE-on-SIGHUP after Phase 6.** D-15 of this phase explicitly defers promotion. Document the deferral in the SIGHUP warn message so operators see "config key requires restart, see phase-7-PLUG-04" instead of just "requires restart" — improves the next person's debugging experience.

</code_context>

<specifics>
## Specific Ideas

- **Lame-duck pattern is the K8s-native way.** PROD-02 D-02 (flip /readyz to 503 on SIGTERM, keep /healthz at 200 until exit) is the well-established Kubernetes pattern for stateless agents. K8s endpoints controller deregisters the pod on /readyz=503; kube-proxy stops routing; in-flight requests drain via the 10s bounded shutdown; kubelet doesn't kill the pod prematurely because /healthz still returns 200. Standard playbook.
- **The 10s bound is conservative.** Phase 3 DEP-03 picked 10s based on typical K8s `terminationGracePeriodSeconds: 30` allowing 20s headroom. Phase 6 PROD-01 keeps the bound — if real workloads need more, promote to ThresholdsConfig. The default value matters less than the BOUND being explicit + observable (slog.Warn on overrun).
- **mTLS CA is a strong-enough authz gate for v1.** loxilb owns the agent's CA, distributes client certs to its own components, and any cert-presenting client signed by that CA is trusted. This matches typical service-mesh trust models. Per-CN allow-list closes "stolen-but-CA-signed" attacks but is a much smaller threat surface than "the agent has no auth at all" — closing the latter is SEC-01's main value.
- **Cardinality is the silent killer of Prometheus-based observability.** PROD-04's drop-with-counter (D-12) is the right pattern: silently rejecting cardinality is a bug; rejecting noisily (counter + warn log) makes the bound visible to operators. The 1024 cap is generous (most workloads have <100 PIDs).
- **`agent_build_info` is the dashboard's "what version is running" gauge.** PROD-03 D-10 follows the standard prometheus pattern (e.g., `kube_pod_info`, `node_exporter_build_info`). Dashboards that show "version drift across the fleet" depend on this.
- **Validation lives close to the handler, not in the interceptor.** PROD-05 D-04 puts `validateRequest()` calls inside `GetEndpointHealth` / `QueryCapacity` rather than in the interceptor. Reason: validation rules are handler-specific (each request type has different fields with different bounds); centralizing in the interceptor would either require reflection or per-method dispatch — both worse than per-handler calls. The interceptor handles cross-cutting concerns (logging, panic-recover, error counter); the handler owns business validation.
- **MCP rate limiting deferral is an explicit risk acceptance.** D-19 says no rate limiting in v1 because MCP is opt-in and off-by-default. If an LLM agent opens MCP and hammers the server, the worst case is Prometheus query load; the agent itself bounds time-range / max-points so the cascading-Prometheus-load attack is mitigated even without rate limiting.

</specifics>

<deferred>
## Deferred Ideas

- **Phase 5 D-15 Enable* SIGHUP promotion** (`EnableMCPServer` / `EnableCommonProbe` / `EnableVLLMMonitoring`) — Phase 6 D-15 defers; intersects Phase 7 PLUG-04 lifecycle; promote in a Phase 6.x or 7.x amendment AFTER PLUG-04 lands.
- **Subsystem-detail JSON body on `/healthz`** (operators querying for nvml/ebpf/kubernetes status) — Phase 6.x amendment if real ops need it.
- **Configurable health endpoint port** (`health.addr` config field) — operators front the agent with an HTTP proxy if they need /metrics auth-gated separately. Defer until ops surface a need.
- **TLS auto-rotate via SPIFFE/SPIRE** — production-grade rotation but heavy new dep + new failure mode. v2 candidate.
- **fsnotify-based cert auto-reload** — Phase 5 explicitly rejected fsnotify for general config; SIGHUP cert hot-swap is a Phase 6.x amendment with the same atomic-swap technique.
- **SIGHUP cert hot-swap via atomic.Pointer[tls.Config]** — Phase 6.x amendment if cert-manager rotation cadence demands it. Implementation pattern: `tls.Config{GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) { return atomicCfg.Load(), nil }}` swapped on SIGHUP.
- **Per-CN client allow-list on gRPC** (`tls.allowed_client_cns`) — closes the "stolen-but-CA-signed cert" attack. v2 if ops need it.
- **Bearer-token / JWT auth on gRPC** — v2.
- **MCP per-client (IP) token-bucket rate limiter** — v2; first-pass would use `golang.org/x/time/rate` with hardcoded defaults (no config).
- **MCP global QPS cap + per-tool concurrency semaphores** — v2 if rate-limiting alone insufficient.
- **MCP authentication** (API key, OAuth, mTLS) — v2; CONCERNS.md flags "MCP server unauthenticated"; PROD-06 hardens DoS surface only.
- **Configurable cardinality cap** (`ThresholdsConfig.CardinalityMaxLabels`) — v1 ships hardcoded 1024; promote if ops need.
- **Configurable shutdown timeout** (`ThresholdsConfig.ShutdownTimeout`) — Phase 3 D-11 + Phase 5 deferred-ideas list. v1 ships hardcoded 10s; promote in a Phase 6.x amendment if ops report 10s-too-tight.
- **Configurable MCP time-range bounds** (`ThresholdsConfig.MCPMaxRange/MCPMaxStep/MCPMaxPoints`) — v1 hardcodes; promote if needed.
- **gRPC protobuf IDL** (close CONCERNS.md "gRPC without protobuf IDL" debt) — v2; would close the `grpcurl`/reflection gap and unlock `protovalidate`-style declarative validation. Touches the loxilb client side; non-trivial scope.
- **`prometheus.NewBuildInfoCollector()` standardized stdlib build-info** — already a Discretion item; not a hard deferral.
- **gRPC handshake failure counter** (`agent_errors_total{component="grpc", reason="handshake_failure"}`) — `grpc.StatsHandler` integration; v2 candidate if ops need.
- **`/readyz` flap detection (re-flips to 503 if collection breaks for N seconds)** — v1 chose stable boot-complete. Phase 6.x amendment if ops need.
- **Subsystem-restart on `agent_errors_total{component="<x>"}` threshold** — recovery automation; out of scope for v1.
- **OpenTelemetry tracing integration on the gRPC interceptor** — Phase 11 / v2 OPS-02 candidate.
- **TLS minimum version configurable** (`tls.min_version: "1.2" | "1.3"`) — v1 hardcodes TLS 1.2 minimum (Discretion). Promote if compliance demands.

### Reviewed Todos (not folded)
None — `cross_reference_todos` returned `todo_count: 0` for Phase 6.

</deferred>

<phase_7_amendments>
### Phase 7 Amendments (recorded 2026-05-15 by Plan 07-12)

The following Phase 6 decisions were AMENDED by Phase 7 (not regressed). Phase 6 decision text above remains UNCHANGED; this section records the additive amendments for cross-phase traceability.

**D-11 (component allow-list) AMENDED by Phase 7 D-06:**

- Phase 6 D-11 fixed the typed enum at 8 values: `nvml | ebpf | grpc | mcp | prometheus | kubernetes | config | cardinality`.
- Phase 7 D-06 adds a 9th value: `plugin`. The amendment lands in `pkg/gpumon/self_metrics.go` (Plan 07-04 implementation; `ComponentPlugin componentName = "plugin"` added to the const block + `allComponents` slice).
- The unexported `componentName` type INVARIANT is preserved — `RecordPluginError(err error)` is the new exported wrapper for cross-package use from `pkg/drivers/` and `pkg/probes/`. It preserves the one-way dependency (gpumon owns the registry-of-truth for typed errors) and keeps bare-string `recordError` call sites a compile error. D-11 typed-enum invariant intact.

**D-01 (/readyz predicate) UNCHANGED by Phase 7:**

- Phase 7 D-07 explicitly carves out: failed plugins do NOT flip the agent to NotReady. The `/readyz` predicate stays exactly as Phase 6 D-01 defined it (≥1 collection cycle complete = 200). Verified by `TestReadyzUnchangedOnPluginFailure` (Plan 07-04).

**D-12/D-13 (cardinality LRU) UNCHANGED by Phase 7:**

- Phase 7's `agent_plugin_health` gauge has bounded cardinality (|plugins| × {driver,probe} × 3 states) — it does NOT route through the PROD-04 LRU shim, per the D-13 carve-out for already-bounded label sets. The Phase 6 LRU semantics are untouched.

References:
- Plan 07-04 implementation: `pkg/gpumon/self_metrics.go` ComponentPlugin addition + RecordPluginError export.
- Plan 07-04 tests: `pkg/gpumon/self_metrics_test.go` (component-allow-list + 9-component cardinality assertions); `pkg/gpumon/plugin_health_test.go` TestReadyzUnchangedOnPluginFailure.
- Phase 7 RESEARCH §8 — exact amendment edits + RecordPluginError wrapper rationale.
- Phase 7 CONTEXT D-06 — the amendment trigger.

</phase_7_amendments>

---

*Phase: 06-production-hardening*
*Context gathered: 2026-05-10*
*Phase 7 Amendments appended: 2026-05-15 (Plan 07-12) — additive only; Phase 6 decision text unchanged.*
