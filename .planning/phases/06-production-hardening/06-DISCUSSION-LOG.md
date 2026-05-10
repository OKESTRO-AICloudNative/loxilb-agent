# Phase 6: Production Hardening - Discussion Log

> **Audit trail only.** Do not use as input to planning, research, or execution agents.
> Decisions are captured in CONTEXT.md — this log preserves the alternatives considered.

**Date:** 2026-05-10
**Phase:** 06-production-hardening
**Areas discussed:** Readiness signal, gRPC TLS posture, gRPC validation, MCP hardening

---

## Readiness signal (PROD-02)

### Q1: What should make /readyz return 200 OK?

| Option | Description | Selected |
|--------|-------------|----------|
| Boot-complete: ≥1 collection cycle finished | /readyz returns 200 once GPUMonitor.collectAndProcess has completed at least one tick. Stable, doesn't flap on transient NVML hiccups. Subsystem detail goes in /healthz body for ops dashboards. | ✓ |
| Subsystem-nominal: all enabled subsystems healthy in last N seconds | Only when NVML, eBPF, and any enabled probe report nominal in last N seconds. Operationally true but flaps — transient driver hiccups strand pods; ECC blips could cascade restart loops. | |
| Tiered: /readyz=boot-complete; /healthz body carries subsystem detail (JSON) | K8s probe sees stable boot-complete; ops querying /healthz get per-subsystem JSON. Two endpoints, two responsibilities, one stable K8s contract. | |

**User's choice:** Boot-complete (Recommended)
**Notes:** D-01 captures this. Subsystem-detail JSON body in `/healthz` deferred to Phase 6.x amendment if ops need it.

### Q2: Where should /healthz and /readyz be served?

| Option | Description | Selected |
|--------|-------------|----------|
| Mux on the existing Prometheus :9090 server | Same http.ServeMux that serves /metrics. One port to expose, one TLS surface, no new listener goroutine. Matches Prometheus exporter convention and ROADMAP "main HTTP server" wording. | ✓ |
| Separate :8081 health port | Lets ops scrape /metrics with auth/IP-allowlist while leaving probes open for kubelet. Adds configurable port + goroutine + graceful-shutdown surface. | |
| Separate listener AND configurable port from day one | Like option 2 plus `health.addr` in YAML/CLI. Power users can route to a sidecar. Adds Phase 5 CONF schema fields late. | |

**User's choice:** Mux on Prometheus :9090 (Recommended)
**Notes:** D-03 captures this. Configurable health port deferred.

### Q3: How should /readyz behave during graceful shutdown?

| Option | Description | Selected |
|--------|-------------|----------|
| Flip to 503 immediately on SIGTERM | Lame-duck pattern: K8s endpoints controller deregisters, kube-proxy stops routing, in-flight requests drain via 10s bound, then agent stops. /healthz keeps 200 until process exit so kubelet doesn't kill prematurely. | ✓ |
| Keep returning 200 until process exits | Simpler — /readyz tracks boot-state only. K8s may route traffic during 10s drain; those requests get aborted. Loxilb retries make it tolerable but loses cleanliness. | |
| Sticky: once not-ready, stays not-ready | Plus shutdown-aware flip from option 1. Heavy-handed; works for stateless agents where restart is cheap. | |

**User's choice:** Flip to 503 on SIGTERM (Recommended)
**Notes:** D-02 captures this. The order matters: `shuttingDown=true` BEFORE `cancel()` so listeners stay up long enough for K8s to observe 503.

---

## gRPC TLS posture (SEC-01)

### Q1: TLS configuration model for the loxilb↔agent gRPC channel?

| Option | Description | Selected |
|--------|-------------|----------|
| Manual paths only — operator owns the PKI | tls.{enabled, cert_path, key_path, ca_path, require_client_cert}. Validate() rejects at startup if enabled and any required path is empty/unreadable. No auto-cert. Matches REQUIREMENTS.md SEC-01 wording exactly. | ✓ |
| Manual paths + opt-in dev self-signed mode | Adds tls.dev_self_signed flag. Auto-generates ephemeral self-signed cert at startup with SANs for loxilb endpoint. Useful for `docker run` / CI; risk: operators leave dev mode on in prod. | |
| Manual paths + auto-rotate from a known CSR endpoint (SPIFFE/SPIRE) | TLS material fetched from workload-identity provider; rotation handled by SDK. Production-grade but new dep + new failure mode. | |

**User's choice:** Manual paths only (Recommended)
**Notes:** D-06 captures this. SPIFFE/SPIRE deferred to v2.

### Q2: Should cert/key files be hot-reloadable on SIGHUP, or restart-only?

| Option | Description | Selected |
|--------|-------------|----------|
| Restart-only for v1 | tls.cert_path / tls.key_path / tls.ca_path land on Phase 5 D-15's UNSAFE-on-SIGHUP allow-list. cert-manager-driven rotation triggers a pod restart. Simplest, safest. | ✓ |
| Reload on SIGHUP — atomic *tls.Config swap | Operators run kill -HUP after rotation. Implementation: GetConfigForClient callback or sync/atomic.Pointer[tls.Config]. Adds ~60 lines + reload test; closes a real ops gap on cert-manager cadence. | |
| Auto-reload on file change (fsnotify watcher) | Zero-touch rotation. Phase 5 explicitly rejected fsnotify; adding for TLS only is inconsistent. | |

**User's choice:** Restart-only for v1 (Recommended)
**Notes:** D-08 captures this. SIGHUP cert hot-swap deferred to Phase 6.x amendment.

---

## gRPC validation (PROD-05)

### Q1: PROD-05 gRPC error handling — keep JSON-over-gRPC and harden, or introduce a proto IDL now?

| Option | Description | Selected |
|--------|-------------|----------|
| Stay JSON-over-gRPC; add UnaryInterceptor + per-handler validators | Phase 6 adds: UnaryServerInterceptor (decode/panics → grpc.Status), per-handler ValidateRequest helpers, agent_errors_total{component="grpc"} stays the error surface. Phase 2 BUG-02 decode counter unchanged. CONCERNS.md proto-IDL debt rolls to v2. | ✓ |
| Introduce .proto IDL now — close the CONCERNS.md debt | Define agent.proto, regenerate, refactor handlers to protobuf. grpcurl + reflection start working; protovalidate handles validation. Touches loxilb client side or requires JSON-compat shim during cutover. Phase 6 grows by ~3 plans. | |
| Hybrid: keep JSON wire format, add protovalidate-style schema in Go | Validation in struct tags; wire stays JSON. Cleaner for validation; new direct dep. Doesn't close protobuf-IDL debt. | |

**User's choice:** JSON-over-gRPC + UnaryInterceptor + per-handler validators (Recommended)
**Notes:** D-04 captures this. Proto IDL stays as v2 debt. Validators run inside handlers (not interceptor) per D-Discretion — handler-specific rules don't centralize cleanly.

### Q2: Should the gRPC interceptor enforce client identity (when mTLS is on), or just validate inputs?

| Option | Description | Selected |
|--------|-------------|----------|
| Validation + observability only | UnaryInterceptor logs each RPC at slog.Debug, increments agent_errors_total{component="grpc"} on non-OK, runs ValidateRequest. Authz stays implicit — mTLS handshake itself is the gate (configured CA + require_client_cert). YAGNI for v1. | ✓ |
| Validation + simple identity allow-list | When require_client_cert=true, interceptor extracts peer cert CN/SAN and checks against tls.allowed_client_cns. Closes "stolen-but-CA-signed cert" attack. Adds config field, allow-list-empty-default semantic, per-RPC overhead. | |
| Validation only — no per-RPC interceptor at all | Per-handler validation calls inline; no UnaryInterceptor. Loses per-RPC observability (latency histograms, error counters by method) which PROD-05 wording explicitly names. | |

**User's choice:** Validation + observability only (Recommended)
**Notes:** D-05 captures this. Per-CN allow-list deferred to v2.

---

## MCP hardening (PROD-06)

### Q1: PROD-06 MCP server hardening — how broad should v1 scope be?

| Option | Description | Selected |
|--------|-------------|----------|
| Time-range bounds + structured errors + clean shutdown | Tight scope. Bound time-range queries (max_range, max_step, max_points), return structured mcp.NewToolResultError on bound violations, ensure registry shutdown explicit on stop. NO rate limiting — MCP is opt-in (--enable-mcp-server) and off-by-default. | ✓ |
| Above + per-client (IP) token-bucket rate limit | Adds golang.org/x/time/rate token bucket keyed by client IP. Defaults: 100 RPS, burst 200. Closes DoS surface (runaway LLM agent hammering MCP cascading into Prometheus load). | |
| Above + global QPS cap + per-tool concurrency limit | Strongest defense; complex to tune; risk of operators silently hitting limits and blaming "slow MCP". | |

**User's choice:** Time-range bounds + structured errors + clean shutdown (Recommended)
**Notes:** D-17..D-20 capture this. Rate limiting deferred to v2.

### Q2: MCP time-range bounds — hardcoded sane defaults, or surface as configurable thresholds?

| Option | Description | Selected |
|--------|-------------|----------|
| Hardcoded defaults in v1 | max_range=30d, max_step=15s–1h auto-aligned, max_points=10000 — baked into MCP tool handlers. Operators don't tune; config schema doesn't grow. Promote in Phase 6.x amendment if real deployments hit bounds. | ✓ |
| Surface as ThresholdsConfig fields | Add MCPMaxRange / MCPMaxStep / MCPMaxPoints to Phase 5 ThresholdsConfig. Tunable from day one; ~3 schema + 3 validation + 3 reload hooks. Backward-compat preserved. | |
| Mix: max_range hardcoded; max_points configurable | Time horizon hardcoded for safety; max_points configurable for dashboard density. Inconsistent surface; tunable creep. | |

**User's choice:** Hardcoded defaults in v1 (Recommended)
**Notes:** D-17 captures this. Promote to ThresholdsConfig in Phase 6.x amendment if needed.

---

## Wrap-up: Continue or write context?

| Option | Description | Selected |
|--------|-------------|----------|
| Ready for context | Lock the 4 area decisions + Claude's discretion items into 06-CONTEXT.md and commit. Phase 5 D-15 Enable* SIGHUP promotion deferred to Phase 6.x amendment. | ✓ |
| Discuss Phase 5 D-15 Enable* SIGHUP promotion | Decide whether Phase 6 promotes EnableMCPServer / EnableCommonProbe / EnableVLLMMonitoring to SIGHUP-reloadable. | |
| Discuss PROD-04 cardinality guard policy | Decide cap-with-counter vs hard-reject; operator-visible behavior. | |
| Discuss agent_errors_total taxonomy | Lock the {component} label values now for stable dashboards. | |

**User's choice:** Ready for context (Recommended)

---

## Claude's Discretion

The user explicitly deferred to Claude on these (captured under "Claude's Discretion" in CONTEXT.md):
- `/healthz` and `/readyz` body content (text vs JSON; recommended minimal text)
- `monitorReady` storage shape (recommended field on `*GPUMonitor` with `IsReady()` method)
- Cardinality cap value (1024 strawman; planner may pick 256 / 4096 based on grep audit)
- `agent_uptime_seconds` via `prometheus.NewGaugeFunc` (no goroutine)
- `pkg/healthz/` as a separate package vs inlined (recommended separate per D-21)
- gRPC interceptor log level (recommended every RPC at Debug)
- TLS minimum version (recommended TLS 1.2 minimum, prefer 1.3)
- TLS `ClientAuth` tier semantics (recommended binary: NoClientCert vs RequireAndVerifyClientCert)
- gRPC interceptor file location (separate file once >100 lines)
- Whether to register `prometheus.NewBuildInfoCollector` alongside `agent_build_info` (planner audits)
- 9-commit count flexibility (8 or 10 acceptable per atomicity criterion)
- Whether `agent_errors_total` increments propagate up through errgroup (recommended best-effort, no propagation)
- Validator placement: inside handler (recommended) vs interceptor

Three Phase-6 requirements were not directly probed because they're more technical-than-product:
- **PROD-01** (graceful shutdown sweep) — D-14 specifies sweeping remaining goroutines into the existing errgroup; planner audits exact sites
- **PROD-03** (self-metrics) — D-10 + D-11 specify build_info source and 8-component taxonomy
- **PROD-04** (cardinality guards) — D-12 + D-13 specify drop-with-counter pattern + 1024 cap

## Deferred Ideas

(Captured in CONTEXT.md `<deferred>` section — full list there. Notable ones surfaced during discussion:)
- Phase 5 D-15 Enable* SIGHUP promotion (deferred to Phase 6.x or 7.x amendment after Phase 7 PLUG-04)
- TLS auto-rotate via SPIFFE/SPIRE (v2)
- SIGHUP cert hot-swap (Phase 6.x amendment)
- Per-CN client allow-list (v2)
- MCP per-client rate limiting (v2)
- MCP authentication (v2)
- gRPC protobuf IDL (v2; closes CONCERNS.md debt)
- Configurable health endpoint port (deferred until ops need)
- Configurable cardinality cap (Phase 6.x if ops need)
- Configurable shutdown timeout (Phase 6.x if ops need)
- Configurable MCP time-range bounds (Phase 6.x if ops need)
- /readyz flap detection (Phase 6.x if ops need)
- Subsystem-detail JSON body on /healthz (Phase 6.x if ops need)
