# Phase 5: Dynamic Configuration - Context

**Gathered:** 2026-04-27
**Status:** Ready for planning
**Mode:** `/gsd-discuss-phase 5 --auto` — gray areas auto-resolved with recommended defaults; full audit trail in 05-DISCUSSION-LOG.md.

<domain>
## Phase Boundary

Move all hardcoded paths and constants behind validated configuration so operators can re-tune the agent without recompiling. Six requirements span library-path discovery, constant exposure, K8s endpoint overrides, validation, observability of effective config, and SIGHUP hot-reload:

**Configuration surface (CONF-01..03):**
- **CONF-01** — Hardcoded library paths (CUDA `libcudart.so` 8-path search list in `pkg/gpumon/cuda_uprobe.go:957–986`, `libvllm_markers.so` at 3 sites in `pkg/gpumon/monitor.go:103,134` + `pkg/aimon/vllm/vllm_marker_monitor.go:170` + `pkg/gpumon/vllm_hello_monitor.go:349`, eBPF `.bpf.o` path at 3 sites in `pkg/gpumon/types.go:179` + `pkg/gpumon/gpuebpf_linux.go:85` + `pkg/gpumon/cuda_uprobe.go:249`) moved to a single `paths` config group with operator override + intelligent discovery fallback (the existing `findCUDARuntimeLibrary` + `/proc/<pid>/maps` scan logic is retained as the *fallback*, not the *only* source).
- **CONF-02** — Hardcoded numeric constants moved to a `thresholds` config group: health-score threshold `0.4` (5 sites in `pkg/gpumon/health_score.go:115,150,178,226,242` + `pkg/gpumon/nvml_linux.go:470` + `pkg/gpumon/grpc.go:258`), MCP analysis `threshold_mb=100` (`pkg/mcp/tools/analysis.go:379`), and any other tunables surfaced by the planner's grep audit. Existing `EBPFConfig.{MapSizeProcStats=10240, RingbufSizeMB=16, SamplingRate=0.01}` and `NVMLConfig.PollingInterval=1s` already configurable — Phase 5 documents and re-validates their bounds, no schema change.
- **CONF-03** — K8s service endpoint defaulted to `loxilb.kube-system.svc.cluster.local:50051` (`options/options.go:154`) is already in `LoxilbConfig.GRPCEndpoint`. Phase 5 confirms operators can override both namespace AND hostname via config-file + CLI flag (existing `--grpc-addr` controls the *server* side; need to verify a CLI flag exists for the *client/loxilb* side or add `--loxilb-grpc-endpoint`). Kubeconfig default `/etc/kubernetes/admin.conf` (`options/options.go:150`) gets a tightened default of `""` (in-cluster config) — already shipped that way in `manifests/configmap.yaml:71`; align the Go default.

**Validation + observability + reload (CONF-04..06):**
- **CONF-04** — Expand the existing `Options.Validate()` (`options/options.go:387`) with: port format (`net.SplitHostPort` + numeric range 1–65535), URL format (`url.Parse` + scheme allow-list `http/https/grpc/grpc+tls`), duration bounds (per-key min/max — e.g., `MetricsInterval` ∈ `[100ms, 10m]`, `HealthCheckInterval` ∈ `[10ms, 1m]`), file path existence checks for explicit (non-empty) paths, MCP transport enum (`http|stdio` — already validated indirectly), and **library path traversal validation** (reject `../` or absolute path escape attempts in `CUDALibPaths` / `MarkerLibPath` / `BPFObjectPath` per REQUIREMENTS.md CONF-04 wording). Validation is fail-fast at startup with one structured `slog.Error` per invalid field, then `os.Exit(1)`.
- **CONF-05** — Single `slog.Info("effective_configuration", …)` banner emitted exactly once after `LoadConfigWithOverrides` completes (in `main.go:runAgent` between line 119 and 137), listing every non-zero key in deterministic (alphabetical) order. Redaction is a designed extension point — Phase 5 ships with no actual secrets in `Options`; the redaction allow-list/deny-list is a stub annotated `TODO Phase 6 SEC-01: redact tls.cert_key, tls.client_ca_password, ...` so SEC-01 cert/key fields drop in cleanly.
- **CONF-06** — `SIGHUP` handler installed in `main.go` (alongside the existing `SIGINT|SIGTERM` notification at line 161): on signal, re-read the config file, validate it, then for each changed key consult a hard-coded **safely-reloadable allow-list**:
  - **Reloadable live**: `LogLevel`, `LogFormat`, `TraceLevel`, `MetricsInterval`, `Loxilb.HealthCheckInterval`, `NVML.PollingInterval`, all `EBPFConfig.{Enable*, FallbackEnabled, HealthCheck}` boolean toggles (NOT `MapSizeProcStats`/`RingbufSizeMB`/`SamplingRate` — those bind to BPF map sizes), `EnableCommonProbe`/`EnableVLLMMonitoring`/`EnableVLLMHelloTracing` (start/stop subsystem on toggle change — defer to D-15 if scope-creep), and the new `Thresholds` config group (CONF-02 health threshold, MCP analysis threshold).
  - **Unsafe — slog.Warn + ignore until restart**: `PrometheusAddr`, `GRPCAddr`, `MCPAddr` (listener bound at startup), `MCPTransport` (transport type bound), `EBPFConfig.MapSizeProcStats`/`RingbufSizeMB`/`SamplingRate` (map allocation sizes), `EBPFConfig.ProbeStrategy` (probe attach decision), `Paths.CUDALibPaths`/`MarkerLibPath`/`BPFObjectPath` (uprobe attachment is one-shot at startup), `Kubernetes.{Enabled,Kubeconfig}` (informer wiring), `GPUIDs`, `InstanceID`, `ConfigFile` itself. SIGHUP also re-emits the CONF-05 startup banner so operators see the post-reload effective config.

**Not in this phase:**
- gRPC TLS/mTLS config (`tls.{enabled, cert_path, key_path, ca_path, require_client_cert}`) — Phase 6 SEC-01. CONF-04 redaction policy + CONF-05 banner stub leave the slot for these fields; CONF-04 path-existence validator already covers cert/key path checks for free.
- `/healthz` + `/readyz` endpoints — Phase 6 PROD-02 (CONF-04 still validates `PrometheusAddr` so the HTTP server it backs is reachable).
- `agent_build_info` / `agent_uptime_seconds` / `agent_errors_total` self-metrics — Phase 6 PROD-03.
- WaitGroup/errgroup propagation extension — Phase 3 DEP-03 already shipped the bounded shutdown; Phase 6 PROD-01 is the surface-completion. Phase 5 does not touch the lifecycle code.
- Cardinality guards on Prometheus labels — Phase 6 PROD-04.
- Auto-reload on file change (`fsnotify`-style) — explicitly OUT OF SCOPE; SIGHUP is the only reload trigger per REQUIREMENTS.md CONF-06 wording. (Deferred — see deferred ideas.)
- Environment-variable config layer (e.g., `LOXILB_AGENT_LOG_LEVEL`) — REQUIREMENTS.md CONF-03 says "config file and environment variables", BUT no env-var precedence is currently implemented for the rest of `Options`. Phase 5 D-13 below scopes env-var support narrowly to the K8s endpoint *only* (the literal CONF-03 wording) and defers a full env-var layer to v2. (Deferred — see deferred ideas.)
- Plugin/driver registration config keys — Phase 7 PLUG-01..04.
- K8s pod-label/annotation enrichment config — Phase 8 K8S-01/03.
- Auto-discovery feature-flag config — Phase 8 K8S-08.
- CI/CD pipeline config (`make ci`) — Phase 11 CICD-05.

</domain>

<decisions>
## Implementation Decisions

### CONF-01 — Library path discovery

- **D-01: New `Paths` config group on `Options`.** Introduce `options.PathsConfig` (lives in `options/options.go`, sibling of `EBPFConfig`/`NVMLConfig`/`KubernetesConfig`/`LoxilbConfig`). Fields:
  ```go
  type PathsConfig struct {
      CUDALibSearchPaths []string `yaml:"cuda_lib_search_paths"` // explicit override of the 8-path search list
      MarkerLibPath      string   `yaml:"marker_lib_path"`       // libvllm_markers.so absolute path
      BPFObjectPath      string   `yaml:"bpf_object_path"`       // cuda_runtime_trace.bpf.o absolute path
  }
  ```
  Defaults preserve **all** current hardcoded values verbatim (8-element CUDA search list, `/usr/local/lib/libvllm_markers.so`, `/opt/loxilb/cuda_runtime_trace.bpf.o`) so existing deployments keep working without a config change. The pre-existing top-level `Options.CUDALibPaths` (operator-supplied *additional* paths, currently a CLI flag) is preserved unchanged for backward compatibility — `cuda_lib_search_paths` overrides the *built-in* defaults; `cuda_lib_paths` *extends* them. Both flow into `findCUDARuntimeLibrary`.
- **D-02: Tiered discovery preserved.** The existing 3-tier discovery in `pkg/gpumon/cuda_uprobe.go` (config override → built-in path list → `/proc/<pid>/maps` scan via `scanProcMapsForCUDART` / `discoverAllCUDARuntimeLibraries`) stays — Phase 5 only changes the *source* of tiers 1 and 2 from hardcoded literals to `Paths.CUDALibSearchPaths` and the new defaults. Tier 3 `/proc/maps` scan is untouched. Same model applies to `MarkerLibPath`: explicit config wins, default ships with `/usr/local/lib/libvllm_markers.so`, `extractLibraryPath` `/proc/<pid>/maps` scan (`pkg/aimon/vllm/vllm_marker_monitor.go:516`) is the runtime fallback.
- **D-03: Three-site `MarkerLibPath` consolidation.** The same `/usr/local/lib/libvllm_markers.so` literal appears at `pkg/gpumon/monitor.go:103`, `pkg/gpumon/monitor.go:134`, `pkg/gpumon/vllm_hello_monitor.go:349`, and `pkg/aimon/vllm/vllm_marker_monitor.go:170`. All four sites read from `opts.Paths.MarkerLibPath` after Phase 5 (or its package-level `markerLibPath` variable for `vllm_marker_monitor.go` which has its own constructor — planner threads `opts` through). Single literal in `options.DefaultOptions()`.
- **D-04: BPF object path consolidation.** `gpu-ebpf/programs/.output/cuda_runtime_trace.bpf.o` (relative path used in dev) appears in `pkg/gpumon/types.go:179` + `pkg/gpumon/gpuebpf_linux.go:85`; `/opt/loxilb/cuda_runtime_trace.bpf.o` (absolute path used in production) appears in `pkg/gpumon/cuda_uprobe.go:249`. The runtime path uses **embedded bytecode** (Phase 2.1 `bpf2go`-generated `cudaTrace_bpfel.go`), so the `.bpf.o` *file path* is mostly historical — Phase 5 keeps the field for parity but defaults to the prod path `/opt/loxilb/cuda_runtime_trace.bpf.o` (not the dev relative path) since embedded bytecode is the canonical loader and the file path is only a fallback for an out-of-tree probe customization. Planner verifies which sites actually open the file (vs reference the field for diagnostic logging) and consolidates accordingly.

### CONF-02 — Numeric constants

- **D-05: New `Thresholds` config group.** Introduce `options.ThresholdsConfig` (sibling of `EBPFConfig`):
  ```go
  type ThresholdsConfig struct {
      // Health score band cutoff: scores ≥ HealthScoreMin yield ROUTE_HERE/AVOID;
      // below it yields DO_NOT_ROUTE. 5 hardcoded sites in pkg/gpumon/health_score.go,
      // 1 in nvml_linux.go, 1 default in grpc.go (minScore for routing requests).
      HealthScoreMin float64 `yaml:"health_score_min"`           // default 0.4
      // MCP analysis tool threshold for "high memory" classification (MB).
      MCPAnalysisMemoryMB int `yaml:"mcp_analysis_memory_mb"`     // default 100
  }
  ```
  Defaults match current literals exactly. The 5 sites in `health_score.go` that use `0.4` as a *band-edge* coefficient (e.g., `0.7 - 0.4*(temp-warningTemp)/(criticalTemp-warningTemp)` at line 115) are NOT externalized — those are mathematical band shapes, not thresholds. Only the *cutoff* uses (`overall >= 0.4` at line 242 + `Overall >= 0.4` at `nvml_linux.go:470` + `minScore = 0.4` at `grpc.go:258`) bind to `HealthScoreMin`. Planner re-greps with `\b0\.4\b` to confirm the cutoff/coefficient distinction before externalizing.
- **D-06: Existing tunables stay where they are.** `EBPFConfig.MapSizeProcStats=10240`, `EBPFConfig.RingbufSizeMB=16`, `EBPFConfig.SamplingRate=0.01`, `NVMLConfig.PollingInterval=1s`, `MetricsInterval=5s`, `Loxilb.HealthCheckInterval=100ms` are already in the YAML schema. Phase 5 only **expands `Validate()`** (D-09 below) to add bounds: `MapSizeProcStats ∈ [256, 1_048_576]`, `RingbufSizeMB ∈ [1, 1024]`, `SamplingRate ∈ (0.0, 1.0]` (already validated; tighten the message), `PollingInterval ∈ [100ms, 1m]`, `MetricsInterval ∈ [100ms, 10m]`, `HealthCheckInterval ∈ [10ms, 1m]`.
- **D-07: No new "bag of tunables".** Resist scope creep — the planner does NOT externalize every numeric literal it greps. The criterion is REQUIREMENTS.md CONF-02 wording: *"hardcoded constants (health score threshold 0.4, shared memory sizes, consumer lag thresholds) made configurable"*. Health-score threshold = D-05; shared memory sizes = `MapSizeProcStats` + `RingbufSizeMB` (already configurable per D-06); consumer lag thresholds — planner greps for `lag` / `LagThreshold` / `lag_threshold`; if a hardcoded constant is found in `pkg/aimon/common/event_correlator.go` or similar, it joins `ThresholdsConfig` as `EventCorrelatorLagMs`. If no such literal exists today (the term may be from the original spec for code that was never written), CONF-02 closes with the two thresholds in D-05 plus the bounds-validation expansion in D-06; planner notes the absence in the audit doc.

### CONF-03 — K8s service endpoints

- **D-08: Existing `Loxilb.GRPCEndpoint` is already overridable.** No schema change — `loxilb.kube-system.svc.cluster.local:50051` (`options/options.go:154`) is the default; operators override via `loxilb.grpc_endpoint` in YAML or env var. Phase 5 adds:
  1. **CLI flag**: `--loxilb-grpc-endpoint` mapped to `opts.Loxilb.GRPCEndpoint` (today only the YAML path works; main.go has no CLI flag for this — verify and add if absent).
  2. **Env var**: `LOXILB_AGENT_LOXILB_GRPC_ENDPOINT` (CONF-03 wording explicitly mentions env vars). Per D-13 below, env-var support is added narrowly for this single key, NOT a generic env-var layer over all of `Options`. Implementation: `os.LookupEnv` check after CLI override pass, before `Validate()`.
  3. **Kubeconfig default tightening**: `Kubernetes.Kubeconfig = ""` (in-cluster) replaces the current `/etc/kubernetes/admin.conf` literal in `options/options.go:150`. The configmap already ships `kubeconfig: ""` per `manifests/configmap.yaml:71`; aligning the Go default fixes the disagreement. Standalone-binary operators who need an out-of-cluster path set it in YAML.

### CONF-04 — Validation expansion

- **D-09: Add per-field validators inline in the existing `Options.Validate()`.** Approach: extend the existing function in `options/options.go:387–458` with new blocks per field group; do NOT introduce a separate `validators.go` file or a third-party schema library (`go-validator`, `cuelang`, JSON Schema) — REQUIREMENTS.md CONF-04 doesn't mandate one and a new dep imports a class of risks (slow startup, schema-drift). New validators (each its own block, ~5–15 lines each, following the existing `if cond { return fmt.Errorf(...) }` pattern):
  1. **Port format** (`PrometheusAddr`, `GRPCAddr`, `MCPAddr`): `net.SplitHostPort` + numeric port range check `1..65535`. Reject empty host AND empty port (allow `:9090` form — empty host means "all interfaces" which is the existing behavior).
  2. **URL format** (`MCPPrometheusURL`, `Loxilb.GRPCEndpoint` if it ever takes `grpc://...` form — today it's `host:port`): `url.Parse` for `MCPPrometheusURL`, scheme allow-list `http|https`. `Loxilb.GRPCEndpoint` validates as `host:port` via `net.SplitHostPort` (no scheme).
  3. **Duration bounds** (per D-06): per-key `min ≤ d ≤ max` checks.
  4. **File path existence** (`Paths.MarkerLibPath`, `Paths.BPFObjectPath` when non-empty; `Kubernetes.Kubeconfig` when non-empty): `os.Stat`. Empty string skips the check (means "use discovery fallback" or "in-cluster").
  5. **MCP transport enum**: already in `pkg/mcp/config.go` indirectly; add explicit `validTransports := map[string]bool{"http": true, "stdio": true}` check to `Options.Validate()`.
  6. **Library path traversal** (`Paths.CUDALibSearchPaths`, `Paths.MarkerLibPath`, `Paths.BPFObjectPath`, `CUDALibPaths`): reject any element that contains `..` segment or that resolves (via `filepath.Clean`) to a path outside one of the allowed roots `["/usr", "/opt", "/var/lib/loxilb-agent", "/etc/loxilb-agent"]`. The allowlist is hardcoded; operators with non-standard layouts override it via a separate `paths.allowed_roots` config key (D-Discretion: planner decides whether this escape hatch makes the cut for v1 or defers).
- **D-10: Fail-fast on first invalid value, but emit ALL invalid values before exit.** Existing `Validate()` returns on first error — that hides downstream mistakes. New pattern: collect errors in `[]error`, emit one `slog.Error("config validation failed", "field", name, "value", val, "error", e.Error())` per failure, then return `errors.Join(errs...)` (Go 1.20+; we're on 1.24). `runAgent` checks the joined error and `os.Exit(1)` after all are logged. Operator sees a complete remediation list, not a one-error-per-restart drip.

### CONF-05 — Startup banner

- **D-11: Single `slog.Info("effective_configuration", ...)` call.** Lands in `main.go:runAgent` immediately after `slog.SetDefault` (line 135) and before `detectInstanceID` (line 138) — so the banner uses the correct configured handler/level/format. Implementation: a new `options.Options.LogEffectiveConfig(logger *slog.Logger)` method emits ONE `slog.Info` call with all non-zero fields as attributes in alphabetical key order. Total attribute count ≈ 30 — acceptable in JSON mode (single line, ops-grepable); in text mode it produces a wide line which is fine because slog text already wraps at terminal width. Re-emitted on SIGHUP per CONF-06.
- **D-12: Redaction allow-list stub.** Today `Options` has zero secret fields (no passwords, no cert/key bytes, no auth tokens — cert/key *paths* are not secrets). Phase 5 ships with NO active redaction logic, but the `LogEffectiveConfig` method has a documented extension point:
  ```go
  // redactedKeys lists any key whose value should be replaced with "[REDACTED]"
  // before logging. Empty in Phase 5; Phase 6 SEC-01 adds tls.cert_password,
  // and any future bearer-token / mTLS-private-key bytes fields. NOT path
  // fields — a cert path is not a secret.
  var redactedKeys = map[string]bool{}
  ```
  The hook ensures Phase 6 can drop in `redactedKeys["tls.cert_password"] = true` without re-architecting the banner.

### CONF-06 — SIGHUP hot-reload

- **D-13: Narrow env-var support for CONF-03 only.** The full Options struct does not gain env-var precedence. Generic env-var layering would require either viper (heavyweight new dep — rejected) or a hand-rolled `LOXILB_AGENT_*` prefix scheme over every leaf field (~40 fields × validation + tests = scope explosion). Phase 5 honors REQUIREMENTS.md CONF-03 literal wording by adding env-var support for the single endpoint key it names: `LOXILB_AGENT_LOXILB_GRPC_ENDPOINT`. Anything beyond that defers to v2.
- **D-14: Allow-list-driven SIGHUP reload.** Implementation lives in a new `options/reload.go` file (Linux + Darwin — SIGHUP is POSIX, no platform-stub split needed). Pattern:
  ```go
  // reloadableKeys enumerates config keys safely changeable at runtime.
  // Anything not in this set logs a slog.Warn on SIGHUP and is preserved
  // from the live Options (NOT replaced with the file value).
  var reloadableKeys = map[string]reloader{
      "log_level":            (*Options).reloadLogLevel,
      "log_format":           (*Options).reloadLogFormat,
      "trace_level":          (*Options).reloadTraceLevel,
      "metrics_interval":     (*Options).reloadMetricsInterval,
      "loxilb.health_check_interval": (*Options).reloadLoxilbHealthCheckInterval,
      "nvml.polling_interval": (*Options).reloadNVMLPollingInterval,
      "thresholds.health_score_min":  (*Options).reloadHealthScoreMin,
      "thresholds.mcp_analysis_memory_mb": (*Options).reloadMCPMemoryMB,
      "ebpf.enable_kprobes":   (*Options).reloadEBPFEnableKprobes,
      "ebpf.enable_uprobes":   (*Options).reloadEBPFEnableUprobes,
      "ebpf.fallback_enabled": (*Options).reloadEBPFFallback,
      "ebpf.health_check":     (*Options).reloadEBPFHealthCheck,
      "health_check":          (*Options).reloadHealthCheck,
  }
  ```
  Each `reloader` is a method that the live runtime can apply (e.g., re-set `slog.SetDefault` for log_level/format, push the new threshold to whichever subsystem reads it). Sites that read these values today MUST switch from "read once at boot" to "read via accessor" so the live update propagates — planner identifies the read sites in RESEARCH and refactors them as part of the CONF-06 plan.
- **D-15: Subsystem-toggle (Enable*) bool keys are NON-reloadable in Phase 5.** Toggling `EnableMCPServer` or `EnableCommonProbe` live requires starting/stopping a goroutine + listener, which intersects with Phase 6 PROD-01 graceful-shutdown work and Phase 7 PLUG-04 lifecycle management. Phase 5 declares these UNSAFE-on-SIGHUP — operators get a `slog.Warn("config key requires restart", "key", "enable_mcp_server")` and the live process keeps the original value. Phase 6 (or a Phase 5.x amendment) can promote them.
- **D-16: SIGHUP re-emits the CONF-05 startup banner.** After applying the allow-listed reloads, the handler calls `opts.LogEffectiveConfig(logger)` again so operators see the post-reload state. Plus a single `slog.Info("config reloaded", "applied", N, "warned", M, "rejected", K)` summary line. If validation of the reloaded file fails, the live `*Options` is left untouched; one `slog.Error("config reload failed — keeping live config", "error", err)` line and continue.
- **D-17: SIGHUP handler installation site.** In `main.go:runAgent`, extend the existing `signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)` (line 161) to also receive `syscall.SIGHUP`. The first `select` (line 227) gains a third case: on SIGHUP, call `opts.Reload(opts.ConfigFile, logger)` (the new method) and stay in the select loop (do NOT cancel the context). Existing two-select discipline preserved.

### Cross-cutting design

- **D-18: Single options package, no migration to a `pkg/config` rename.** REQUIREMENTS.md and prior phases already standardize on `options/` as the package home. Phase 5 expands the package; it does NOT rename to `pkg/config` or split `Options` across multiple files unless the planner finds the file growing past ~600 lines (current size is 458). If a split happens, suggested layout: `options.go` (Options struct + DefaultOptions), `loader.go` (LoadConfigWithOverrides), `validate.go` (Validate + new validators), `reload.go` (CONF-06 reload logic), `banner.go` (CONF-05 LogEffectiveConfig).
- **D-19: Backward compatibility is a hard contract.** Existing config files (anything `manifests/configmap.yaml` ships, anything operators have on disk) MUST continue to load + run unchanged after Phase 5. Three rules: (1) every new field has a default that matches today's hardcoded value, (2) no existing field is renamed or removed (`Options.CUDALibPaths` stays alongside the new `Paths.CUDALibSearchPaths`), (3) YAML keys use `omitempty` semantics — missing keys take defaults, never error. Planner adds at least one regression test that loads `manifests/configmap.yaml` verbatim into `Options` and asserts equivalent behavior pre/post Phase 5.
- **D-20: ConfigMap update follows Go change.** Once `PathsConfig` + `ThresholdsConfig` land, `manifests/configmap.yaml` (currently 78 lines) gets the new sections appended with comment headers (mirrors the existing `# eBPF configuration` / `# loxilb load balancer integration` sections). Single commit alongside the Go schema change for atomicity. Comments document the discovery fallback so operators understand "leave blank to auto-discover" semantics.

### Testing & commit discipline

- **D-21: Wave 0 t.Skip scaffolds — REQUIRED for Phase 5.** Following the Phase 2 D-23 / Phase 2.1 D-14 / Phase 3 D-17 precedent (Phase 4 D-20 carved out because Phase 4 added zero new code paths). Phase 5 introduces multiple new code paths (validation expansion, banner emit, SIGHUP handler, reload logic, env-var read), each of which needs a matching test in Wave 1+. Wave 0 plan ships:
  - `options/options_validation_test.go` — `TestValidateRejectsBadPort`, `TestValidateRejectsBadURL`, `TestValidateRejectsTraversalPath`, `TestValidateAggregatesMultipleErrors` (all `t.Skip("un-gated by Plan 04 (CONF-04 expanded validation)")`)
  - `options/banner_test.go` — `TestLogEffectiveConfigDeterministicOrder`, `TestLogEffectiveConfigRedactionStub` (`t.Skip("un-gated by Plan 05 (CONF-05 banner)")`)
  - `options/reload_test.go` — `TestSIGHUPAppliesReloadable`, `TestSIGHUPWarnsOnUnsafe`, `TestSIGHUPReEmitsBanner` (`t.Skip("un-gated by Plan 06 (CONF-06 SIGHUP)")`)
  - `options/paths_test.go` — `TestPathsDefaultsMatchHardcoded`, `TestPathsExplicitOverridesDiscovery` (`t.Skip("un-gated by Plan 02 (CONF-01 paths)")`)
  Stdlib-only imports per the established pattern; testify/etc. land with the un-gating plan.
- **D-22: Per-requirement atomic commits.** Six requirements (CONF-01..06) → six work commits + one Wave-0 commit + one phase-close docs commit = **8 commits**. Sequence:
  1. `chore(05-01): wave 0 t.Skip scaffolds for CONF-01..06`
  2. `feat(05-02): paths config group with discovery fallback (CONF-01)` — `PathsConfig`, default-preserving migration of 3+8+3 hardcoded sites, un-gate `paths_test.go`
  3. `feat(05-03): thresholds config group + bounds validation (CONF-02)` — `ThresholdsConfig`, externalize 3 cutoff sites, expand `Validate()` bounds, un-gate threshold-relevant tests
  4. `feat(05-04): k8s endpoint env-var + cli + tightened defaults (CONF-03)` — `--loxilb-grpc-endpoint` flag, `LOXILB_AGENT_LOXILB_GRPC_ENDPOINT` env-var, `Kubernetes.Kubeconfig=""` default
  5. `feat(05-05): expanded validation with aggregated errors (CONF-04)` — port/URL/duration/path/enum/traversal validators, `errors.Join`, un-gate `options_validation_test.go`
  6. `feat(05-06): effective configuration banner (CONF-05)` — `LogEffectiveConfig`, redaction stub, integration in `main.go`, un-gate `banner_test.go`
  7. `feat(05-07): SIGHUP hot-reload of allow-listed keys (CONF-06)` — `reload.go`, allow-list, accessor refactor for live-readable keys, un-gate `reload_test.go`
  8. `docs(05-08): close phase 5 — checkbox flips + ROADMAP plan count`
- **D-23: D-07 build-discipline gate binds.** All seven work commits touch `options/` — but `options/` is non-cgo, so the strict letter of PROJECT.md §Constraints D-07 ("plans whose `<verify>` block touches `pkg/commonmon/`, `pkg/gpumon/`, `pkg/aimon/`, or any cgo file") technically does not bind. HOWEVER, CONF-01 D-03 + D-04 site-migrations (`pkg/gpumon/monitor.go`, `pkg/gpumon/vllm_hello_monitor.go`, `pkg/aimon/vllm/vllm_marker_monitor.go`, `pkg/gpumon/types.go`, `pkg/gpumon/gpuebpf_linux.go`, `pkg/gpumon/cuda_uprobe.go`) DO touch `pkg/gpumon/` + `pkg/aimon/`. Commits 02, 03, 06, 07 trigger the binding remote-gate. Commits 01, 05 are options-only test/validation files (no cgo touch) — Darwin fast-loop sufficient. Commit 04 is options-only schema. Commit 08 is docs. Final test triple per commit:
  - `make build && GOOS=darwin go vet ./...` on every commit (Darwin fast-loop)
  - `./scripts/remote-gate.sh "make build"` on commits 02, 03, 06, 07 (Linux remote gate)
  - `go test ./options/... ./pkg/gpumon/...` (relevant unit tests stay green) on every commit
- **D-24: Regression-baseline tests stay green.** All four prior-phase test files (`pkg/gpumon/golden_test.go`, `pkg/gpumon/kernel_metrics_test.go`, `pkg/gpumon/nvml_graceful_test.go`, `pkg/commonmon/monitor_errgroup_test.go`) are the per-commit gate. Phase 5 must not regress any: the gRPC golden fixtures in particular pin the `loxilb_agent_health_score` + routing-decision logic that CONF-02 D-05 externalizes the threshold for — the golden tests assume `0.4` cutoff, so changing the *default* breaks them; preserving the *default* keeps them green even after the threshold is configurable. Same pattern as Phase 2.1 D-22.
- **D-25: In-phase docs alignment commit (matches Phase 1 D-17 / Phase 2.1 D-16 / Phase 3 D-20 / Phase 4 D-21).** Commit 08 flips:
  - `PROJECT.md §Active` checkboxes for "Dynamic configuration — intelligent library path discovery, configurable constants, SIGHUP hot-reload"
  - `REQUIREMENTS.md §Dynamic Configuration` — flip CONF-01..06 from `[ ]` to `[x]` + Traceability table Status column from Pending to Complete
  - `ROADMAP.md §Phase 5` — fill in `**Plans**: 8 plans` (matching D-22 commit count) + flip `[ ]` to `[x]` on the phase line
  - `ROADMAP.md §Progress table` — Phase 5 row from `0/TBD, Not started` to `8/8, Complete, 2026-MM-DD`
  Single atomic commit, lands AFTER the 7 work commits. No source code in this commit.

### Claude's Discretion

- **Whether `paths.allowed_roots` is a configurable escape hatch (D-09 path-traversal validator).** Recommended: ship Phase 5 with the hardcoded allowlist (`/usr`, `/opt`, `/var/lib/loxilb-agent`, `/etc/loxilb-agent`) and a clear error message; if operators with non-standard layouts surface in real deployments, promote the allowlist to `Paths.AllowedRoots` in a Phase 5.x amendment. YAGNI for v1.
- **Banner key-value renderer shape.** D-11 specifies "alphabetical key order, all non-zero fields as attributes". Planner picks: (a) reflection-based recursive walk of `Options` (~50 lines, generic, handles future fields automatically), or (b) hand-written enumeration (~80 lines, explicit, breaks if a field is added without updating the banner). Reflection is recommended; hand-written is acceptable if the planner judges reflection too magical for this codebase.
- **Whether `LogEffectiveConfig` is a method on `*Options` or a free function.** Method is conventional; free function is testable without an `Options` instance. Recommended: method, to match the existing `LoadConfigWithOverrides` and `Validate` patterns.
- **`errors.Join` vs `multierror`-style accumulation.** D-10 specifies `errors.Join` (Go 1.20+ stdlib). `hashicorp/go-multierror` is also viable but a new dep — rejected per D-19 backward-compatibility / no-new-dep stance.
- **SIGHUP atomicity — copy-then-swap or in-place mutation.** Recommended: build a new `*Options` from the file, validate it fully, then atomic-swap a `*atomic.Pointer[Options]` reference (or guard a single mutex around the live `*Options`). Mutation in place risks partial reload visibility.
- **Whether to surface the "ignored on SIGHUP" warning as a Prometheus counter** (e.g., `loxilb_agent_config_reload_warnings_total`). Phase 6 PROD-03 owns agent self-metrics; if the planner judges this useful for ops visibility, fold it under PROD-03 in Phase 6 — not Phase 5.
- **Eight-commit count flexibility.** D-22 specifies 8 atomic commits as the strawman. If the planner finds CONF-04 + CONF-05 trivially small, they may merge into a single commit (7 total); if CONF-06 needs a pre-refactor commit to introduce accessors before reload (D-14), it splits to 9. Either is acceptable; the binding constraint is "atomic per requirement, with the test triple green after each".
- **Order of CONF-04 vs CONF-01..03 commits.** D-22 puts CONF-04 (validation) AFTER CONF-01..03 (which add new fields that need validation). Alternative: scaffold the new validators against future field shapes BEFORE adding fields. Recommended: keep the D-22 order — it matches the Phase 2/2.1/3 pattern of "code first, then validate".
- **Whether to consolidate the four `MarkerLibPath` literal sites in commit 02 vs spread across commits.** Recommended: single commit (commit 02) — atomic site migration with one defaults-preservation commit message keeps the reverter's life simple if the change ever needs rolling back.
- **Whether `make check-deps` (Phase 4 BUILD-03) gets a Phase 5 extension to verify config-file existence at startup.** Recommended: NO — `check-deps` is build-time tooling, config validation is runtime (CONF-04). Crossing the streams hurts both.

</decisions>

<canonical_refs>
## Canonical References

**Downstream agents MUST read these before planning or implementing.**

### Phase scope + success criteria (authoritative)
- `.planning/ROADMAP.md` §Phase 5 — Goal, Requirements (CONF-01..06), 5 Success Criteria
- `.planning/REQUIREMENTS.md` §Dynamic Configuration (CONF-01..06) — full requirement text including the env-var wording (CONF-03), library-path-traversal wording (CONF-04), startup-banner wording (CONF-05), SIGHUP semantics (CONF-06)
- `.planning/PROJECT.md` §Active + §Constraints + §Key Decisions — backward-compat with operator config files (D-19), Go ≥1.21 floor (DEP-05), **D-07 build-discipline gate** (PROJECT.md §Constraints; binds commits 02/03/06/07 per D-23)
- `.planning/STATE.md` §Accumulated Context — full prior-decision log; Phase 4 closure note 2026-04-27

### Prior-phase context (read for inheritance patterns)
- `.planning/phases/04-build-system-stub-consistency/04-CONTEXT.md` §D-19 (per-requirement atomic commits with cgo-touching ones binding remote-gate) + §D-21 (in-phase docs alignment commit) + §D-22 (regression-baseline test triple) — Phase 5 D-22..D-25 inherit
- `.planning/phases/03-dependency-modernization/03-CONTEXT.md` §D-17 (Wave 0 t.Skip scaffolds with skip-reason encoding the un-gating plan) — Phase 5 D-21 inherits
- `.planning/phases/03-dependency-modernization/03-CONTEXT.md` §D-04 (NVMLConfig shape preservation discipline) — CONF-02 D-06 follows the same shape-preserving expansion stance
- `.planning/phases/02.1-kernel-metrics-recovery-inserted/02.1-CONTEXT.md` §D-13..D-16 — atomic-commits + in-phase docs alignment template (Phase 5 D-22 + D-25 inherit)
- `.planning/phases/02-critical-bug-fixes/02-CONTEXT.md` §D-22 (close-as-non-issue precedent — applicable to CONF-02 D-07 if "consumer lag thresholds" turns out to have no current literal) + §D-03/D-05 (slog handler install at single site — CONF-06 D-14 reload preserves single-install discipline) + §D-25..D-26 (per-requirement atomic commit + ordering)
- `.planning/phases/01-dead-code-removal/01-CONTEXT.md` §D-19 — TEST-00 retraction + honest-nil-fix precedent (CONF-02 D-07 inherits if lag-threshold turns out absent)
- `.planning/phases/02.0.5-phase1-build-gate-closure-inserted/02.0.5-CONTEXT.md` — Linux build-gate enforcement (D-07 origin); Phase 5 commits 02/03/06/07 bind the gate per D-23

### Codebase baseline (read-only reference)
- `.planning/codebase/STRUCTURE.md` §`options/` + §Naming Conventions — confirms `options/` package home (D-18 cites)
- `.planning/codebase/CONVENTIONS.md` §Configuration + §Logging — codifies slog single-install + structured-key-value attribute style (D-11 banner inherits)
- `.planning/codebase/CONCERNS.md` §Configuration — pre-Phase-5 tech-debt entries (hardcoded paths, missing env-var support, no SIGHUP handler) that Phase 5 closes
- `.planning/codebase/STACK.md` — confirms current deps (no viper, no cuelang, no go-validator); D-09 + D-19 hold "no new dep" line
- `.planning/codebase/ARCHITECTURE.md` — overall agent architecture for context on which subsystems consume which config keys

### Implementation anchors (files to modify / read)
- **CONF-01 (paths):**
  - `options/options.go:54–55` — existing `Options.CUDALibPaths` (preserved unchanged per D-01)
  - `options/options.go:113–169` — `DefaultOptions()` — D-01 adds `Paths: PathsConfig{...}` block
  - `options/options.go:171–384` — `LoadConfigWithOverrides` — D-08 adds env-var read for `LOXILB_AGENT_LOXILB_GRPC_ENDPOINT`
  - `pkg/gpumon/cuda_uprobe.go:957–986` — `findCUDARuntimeLibrary` — D-02 reads from `opts.Paths.CUDALibSearchPaths` (or default), preserves Tier 3 `/proc/maps` scan unchanged
  - `pkg/gpumon/cuda_uprobe.go:249` — `BPFObjectPath: "/opt/loxilb/cuda_runtime_trace.bpf.o"` — D-04 reads from `opts.Paths.BPFObjectPath`
  - `pkg/gpumon/types.go:179` — `CUDAUprobeBPFPath:` default — D-04
  - `pkg/gpumon/gpuebpf_linux.go:85` — `CUDAUprobeBPFPath:` default — D-04
  - `pkg/gpumon/monitor.go:103,134` — two `LibraryPath: "/usr/local/lib/libvllm_markers.so"` literals — D-03 reads from `opts.Paths.MarkerLibPath`
  - `pkg/gpumon/vllm_hello_monitor.go:349` — `LibraryPath:` literal — D-03
  - `pkg/aimon/vllm/vllm_marker_monitor.go:170` — `markerLibPath := "/usr/local/lib/libvllm_markers.so"` literal — D-03 (constructor takes `opts`)
- **CONF-02 (thresholds):**
  - `pkg/gpumon/health_score.go:115,150,178,226,242` — five `0.4` literals; planner distinguishes the *cutoff* (line 242) from the four *band-edge coefficients* (lines 115/150/178/226) per D-05 — only line 242 binds to `Thresholds.HealthScoreMin`; other four stay as math constants
  - `pkg/gpumon/nvml_linux.go:470` — `case score.Overall >= 0.4` — D-05 cutoff site, binds
  - `pkg/gpumon/grpc.go:258` — `minScore = 0.4 // Default minimum` — D-05 cutoff site, binds
  - `pkg/mcp/tools/analysis.go:379` — `thresholdMB := request.GetInt("threshold_mb", 100)` — D-05 binds the `100` default to `Thresholds.MCPAnalysisMemoryMB`
- **CONF-03 (k8s endpoints):**
  - `options/options.go:154` — `GRPCEndpoint: "loxilb.kube-system.svc.cluster.local:50051"` — D-08 unchanged default
  - `options/options.go:150` — `Kubeconfig: "/etc/kubernetes/admin.conf"` — D-08 changes default to `""`
  - `main.go:54–87` — CLI flag definitions — D-08 adds `--loxilb-grpc-endpoint`
  - `manifests/configmap.yaml:71` — `kubeconfig: ""` — already correct; D-08 aligns the Go default
  - `manifests/configmap.yaml:74–77` — `loxilb:` block — D-20 reflects any schema additions
- **CONF-04 (validation):**
  - `options/options.go:387–458` — `Options.Validate()` — D-09 expansion + D-10 error aggregation
  - New file: `options/validators.go` — only if `options.go` exceeds ~600 lines after expansion (D-18 split rule)
- **CONF-05 (banner):**
  - `main.go:117–137` — config load + slog install — D-11 inserts `LogEffectiveConfig` call
  - New file: `options/banner.go` — `LogEffectiveConfig` method (or section in `options.go`)
- **CONF-06 (SIGHUP):**
  - `main.go:160–162` — signal channel + `signal.Notify` — D-17 adds `syscall.SIGHUP`
  - `main.go:227–233` — first select — D-17 adds SIGHUP case
  - New file: `options/reload.go` — D-14 `reloadableKeys` table + per-key `reloader` methods
  - Many files: read sites for reloadable keys must switch to accessors. Planner identifies via grep (e.g., `grep -rn 'opts\.LogLevel\|cfg\.LogLevel\|HealthScoreMin' --include='*.go'`) and refactors as part of CONF-06 plan
- **D-21 (Wave 0):**
  - New files: `options/options_validation_test.go`, `options/banner_test.go`, `options/reload_test.go`, `options/paths_test.go` — all `t.Skip` with un-gate-plan markers per D-21

### Build-discipline gate
- `scripts/remote-gate.sh` — Linux testbed gate (PROJECT.md §Constraints D-07); MUST be invoked for commits 02/03/06/07 per D-23

### External library / spec reference
- Go `errors.Join` (stdlib, Go 1.20+) — https://pkg.go.dev/errors#Join — D-10 aggregation primitive
- Go `os.LookupEnv` — https://pkg.go.dev/os#LookupEnv — D-13 narrow env-var read
- Go `signal.Notify` + `syscall.SIGHUP` — https://pkg.go.dev/os/signal — D-17 handler install
- Go `filepath.Clean` — https://pkg.go.dev/path/filepath#Clean — D-09 traversal validator
- Go `net.SplitHostPort` — https://pkg.go.dev/net#SplitHostPort — D-09 port validator
- Go `net/url.Parse` — https://pkg.go.dev/net/url#Parse — D-09 URL validator
- Go `sync/atomic.Pointer[T]` (Go 1.19+) — https://pkg.go.dev/sync/atomic#Pointer — D-Discretion atomic options swap on reload

</canonical_refs>

<code_context>
## Existing Code Insights

### Reusable Assets
- **`options.Options` + `LoadConfigWithOverrides` + `Validate`** — full CLI/YAML/defaults precedence machinery already shipped (BUG-06 D-03 + D-05 + Phase 3 DEP-02 lineage). Phase 5 expands; does not rebuild.
- **`pkg/gpumon/cuda_uprobe.go:findCUDARuntimeLibrary` + `discoverAllCUDARuntimeLibraries` + `scanProcMapsForCUDART`** — full 3-tier discovery already implemented. CONF-01 D-02 only redirects tiers 1+2 sources from hardcoded literals to config; Tier 3 untouched.
- **`pkg/aimon/vllm/vllm_marker_monitor.go:extractLibraryPath`** — `/proc/<pid>/maps` scan for `libvllm_markers.so`. CONF-01 D-03 preserves this as runtime fallback.
- **slog single-install discipline** (BUG-06 D-05) — D-11 banner + D-14 SIGHUP reloadable `LogLevel`/`LogFormat` reuse the existing single install site at `main.go:135`; reload wraps `slog.SetDefault` correctly.
- **Phase 3 DEP-03 errgroup bounded shutdown** — `main.go:152–253` lifecycle is the model for adding a SIGHUP case without breaking the two-select discipline (D-17).
- **`manifests/configmap.yaml`** — current 78-line YAML is the regression baseline (D-19 backward-compat test loads it verbatim).
- **Phase 4 audit-doc precedent** (`STUB-01-AUDIT.md`, `DEAD-06-AUDIT.md`) — if CONF-02 D-07 finds zero hardcoded "consumer lag thresholds" in the current codebase, an `.planning/phases/05-dynamic-configuration/CONF-02-AUDIT.md` records the absence for transparency (mirrors Phase 4 STUB-01-AUDIT.md template).
- **D-07 remote-gate** — Linux build-gate Phase 5 commits 02/03/06/07 bind per D-23.

### Established Patterns (carried forward)
- **Per-requirement atomic commits + Darwin fast-loop + remote-gate for cgo touch** (Phase 2 D-25 + Phase 3 D-18 + Phase 4 D-19 + PROJECT.md §Constraints D-07) — D-22 + D-23 follow.
- **In-phase docs alignment commit at phase close** (Phase 1 D-17 + Phase 2.1 D-16 + Phase 3 D-20 + Phase 4 D-21) — D-25 follows.
- **Wave 0 t.Skip scaffolds when adding new code paths** (Phase 2 D-23 + Phase 2.1 D-14 + Phase 3 D-17; Phase 4 D-20 explicit carve-out) — D-21 follows; Phase 5 has new code paths so the pattern applies.
- **Single install / single read site for cross-cutting state** (Phase 2 D-05 slog install discipline) — D-11 banner emit at single site; D-14 reload methods preserve the discipline.
- **Backward-compat-by-default-preservation** (Phase 3 D-04 NVMLConfig shape) — D-19 holds: every new field's default matches today's hardcoded value.
- **No new top-level deps** (Phase 4 D-Discretion `golangci-lint` exclusion + STACK.md as the source of truth) — D-09 + D-19 hold the line on viper/cuelang/go-validator/multierror.

### Integration Points
- `options/options.go` (full file, 458 lines) — CONF-01..06 schema additions + validation expansion + reload + banner
- `main.go:117–137` — load + validate + banner sequence (D-11)
- `main.go:160–233` — signal handling + select loop (D-17 SIGHUP)
- `pkg/gpumon/cuda_uprobe.go` — discovery wiring (D-02)
- `pkg/gpumon/{monitor.go, vllm_hello_monitor.go, types.go, gpuebpf_linux.go}` — path-literal site migration (D-03 + D-04)
- `pkg/gpumon/{health_score.go, nvml_linux.go, grpc.go}` — health-score cutoff site migration (D-05)
- `pkg/aimon/vllm/vllm_marker_monitor.go` — marker path site migration (D-03)
- `pkg/mcp/tools/analysis.go` — MCP analysis threshold migration (D-05)
- `manifests/configmap.yaml` — schema mirror (D-20)
- `PROJECT.md` + `REQUIREMENTS.md` + `ROADMAP.md` — D-25 phase-close docs alignment

### Known Landmines
- **Health-score `0.4` is overloaded.** Five sites in `health_score.go` use it as a *band-edge coefficient* (mathematical shape — `0.7 - 0.4*x`), one site as a *cutoff threshold* (`overall >= 0.4`). Externalizing all five breaks the band shapes. D-05 explicitly only externalizes the cutoff sites; planner re-greps to confirm.
- **`/usr/local/lib/libvllm_markers.so` literal at FOUR sites** (not three — `pkg/gpumon/monitor.go:103` AND `:134` are separate). Atomic site migration in commit 02 must hit all four.
- **`bpf_object_path` is mostly historical.** Phase 2.1 `bpf2go` embedded bytecode is the canonical loader; the file path field is a fallback. Externalizing it is correct per CONF-01 wording but the field is rarely read at runtime — planner verifies which sites still open the file (likely just `cuda_uprobe.go:249` constructor parameter; the embedded bytecode loader at `gpuebpf_linux.go` does NOT open the file). Single field, three default-defining sites.
- **`Kubernetes.Kubeconfig` default disagreement** — Go default is `/etc/kubernetes/admin.conf` (`options/options.go:150`); YAML ships `""` (`manifests/configmap.yaml:71`). Operators using the YAML get in-cluster config (correct); operators relying on the Go default get a path that may not exist on a non-master node. D-08 fixes the Go default to `""`.
- **`runAgent` line ordering matters.** D-11 banner emits AFTER `slog.SetDefault` (line 135) so it uses the configured handler/level. Banner BEFORE that line would log at default INFO/text and miss any operator log-level override.
- **SIGHUP read-site refactor surface.** Reloadable keys (LogLevel, LogFormat, TraceLevel, MetricsInterval, NVML.PollingInterval, Loxilb.HealthCheckInterval, Thresholds.HealthScoreMin, Thresholds.MCPAnalysisMemoryMB, EBPFConfig.{Enable*, FallbackEnabled, HealthCheck}, HealthCheck) are read by ~15 sites today as `opts.Field` direct reads. CONF-06 D-14 requires switching to accessors so reload propagates. Planner does this refactor in commit 07; size estimate: 10–25 line changes across 8–12 files.
- **Two-select discipline preservation (D-17).** Adding SIGHUP as a third case in the first select MUST keep the second select (`done` vs `shutdownCtx.Done()`) untouched. SIGHUP loops the first select; only SIGINT/SIGTERM/`gctx.Done()` falls through to the bounded shutdown wait.
- **Banner attribute count.** ~30 attributes is fine for slog JSON (single line); slog text wraps but stays grepable. Test suite asserts deterministic key ordering — flaky test if iteration order is non-deterministic (use sorted-keys helper).
- **Env-var precedence ordering.** D-08 + D-13 — env-var read happens AFTER YAML load + AFTER CLI overrides for `LOXILB_AGENT_LOXILB_GRPC_ENDPOINT` only? Planner picks: CLI > env-var > YAML > default. Document the order in the Options struct doc-comment to prevent drift.
- **`tests/phase1/check_no_dup_types.sh` retirement** (Phase 4 D-Discretion bullet 3) — if Phase 4 D-Discretion was taken and the script moved to `scripts/`, Phase 5 STUB-discipline regression-greps for new duplicate types (e.g., a duplicate `PathsConfig` accidentally introduced in `pkg/gpumon/`). Planner re-runs whatever location the script lives at.
- **D-23 remote-gate trigger map.** Planner double-checks each commit's `<verify>` block touch list before deciding to invoke the gate. False negatives (skipping the gate when it should fire) are the failure mode that cost Phase 1 → Phase 2.0.5; false positives (invoking the gate when not needed) are merely slow.

</code_context>

<specifics>
## Specific Ideas

- **Three-tier path discovery is the operator-friendly model.** Tier 1: explicit config wins. Tier 2: built-in defaults (today's hardcoded list, now in `DefaultOptions()`). Tier 3: runtime probe (`/proc/maps`). This matches Kubernetes's volume-discovery + libcontainer's path-resolution patterns and is what operators expect from cloud-native agents. Phase 5 D-01 + D-02 codify this.
- **Validation is the highest-value Phase 5 work.** The agent today silently does the wrong thing on a malformed config (e.g., bad `MetricsInterval`, missing path, out-of-range port) — it boots and degrades unpredictably. D-09 + D-10 + D-19 are the user-facing improvement: operator runs `loxilb-agent --config bad.yaml`, sees a complete remediation list of every invalid field, fixes all in one pass. Currently they fix one, restart, hit the next — N restarts for N errors.
- **SIGHUP reload allow-list is the conservative choice.** Phase 5 only reloads keys that have well-understood live-update semantics (log level, threshold, polling interval). Listener addresses, eBPF map sizes, probe attachment — all of these would require Phase 6/7 lifecycle work to reload safely. D-14 + D-15 ship the conservative subset; future phases promote keys as the lifecycle code matures.
- **Backward compatibility is non-negotiable.** Operators have config files on disk (in ConfigMaps, in environment-specific YAML files, in their internal docs). D-19 is the binding contract: no field rename, no default change that alters runtime behavior, no validation tightening that rejects a previously-accepted file. Test the contract by loading `manifests/configmap.yaml` verbatim — if that fails, the change is wrong.
- **The `Kubernetes.Kubeconfig` default disagreement is a latent bug.** Go ships `/etc/kubernetes/admin.conf`; YAML ships `""`. Operators who never read a config file (e.g., bare-metal standalone) get a path that requires root access and may not exist. D-08 fixes the Go default to match the operationally-correct `""` (in-cluster). Low-risk change, high-clarity outcome.
- **`bpf_object_path` is mostly cosmetic, but include it for completeness.** REQUIREMENTS.md CONF-01 names it explicitly; the field IS used by some non-canonical loader paths. D-04 externalizes it; planner verifies the actual read sites.
- **D-15 conservative scope on `Enable*` keys is intentional.** Toggling `EnableMCPServer` live means starting/stopping a goroutine + closing/binding a listener — that's Phase 6 PROD-01 graceful-shutdown work. Phase 5 says "restart required, here's why"; Phase 6 (or a Phase 5.x amendment) promotes them.
- **Env-var support is narrowly scoped per CONF-03 wording.** REQUIREMENTS.md CONF-03 says "K8s service endpoints configurable via config file and environment variables". Generic env-var layering over all 40+ Options fields is a different (larger) problem. Phase 5 D-13 reads `LOXILB_AGENT_LOXILB_GRPC_ENDPOINT` — the literal CONF-03 surface — and defers the broader question to v2.
- **The `make check-deps` target (Phase 4 BUILD-03) is build-time; CONF-04 is runtime.** Resist the temptation to merge them — they answer different questions for different audiences (developer setting up a build host vs. operator deploying to production).
- **Config-banner redaction stub matters.** Phase 6 SEC-01 will add `tls.cert_password` (or similar) and the banner MUST not log it. D-12 ships the empty allow-list as a documented hook so the SEC-01 PR is one-line.

</specifics>

<deferred>
## Deferred Ideas

- **Generic environment-variable precedence layer over all `Options` fields.** Phase 5 only honors the CONF-03 literal (`LOXILB_AGENT_LOXILB_GRPC_ENDPOINT`). Generic `LOXILB_AGENT_*` prefix support over every leaf field is v2 / OPS work — large scope, security implications (env-var leaks), and `viper`-class dependency drift.
- **Auto-reload on file change (`fsnotify` watcher).** REQUIREMENTS.md CONF-06 explicitly names SIGHUP as the reload trigger. fsnotify is a different UX (no operator awareness of when reload happens) and brings a non-stdlib dependency. Defer to v2 if operator demand surfaces.
- **`paths.allowed_roots` as configurable escape hatch** (D-09 path-traversal validator). Hardcoded allow-list ships with `/usr`, `/opt`, `/var/lib/loxilb-agent`, `/etc/loxilb-agent`. If operators with non-standard layouts surface, promote to a Phase 5.x amendment.
- **`Enable*` subsystem-toggle live-reload** (D-15). Toggling `EnableMCPServer` etc. live requires Phase 6/7 lifecycle work. Phase 5 says "restart required"; later phases promote.
- **JSON Schema / cuelang config validation.** D-09 explicitly rejects new schema-validation deps for v1. Could revisit in v2 if config grows past ~80 fields and operator self-service demands a schema export endpoint.
- **`gRPCEndpoint` URL validator (`grpc://...` scheme).** D-09 validates as `host:port`; `grpc://` URI form is a possible future expansion when TLS lands (Phase 6 SEC-01). Defer.
- **Configurable `EBPFConfig.SamplingRate` minimum > 0.0 floor.** Today CONF-04 D-09 keeps `(0.0, 1.0]`. Operationally `SamplingRate=0.0` would disable sampling silently — debatable whether the bound should reject `0.0` explicitly or treat it as "disable". Defer until ops experience surfaces a failure mode.
- **Prometheus counter `loxilb_agent_config_reload_warnings_total{key}`** for SIGHUP-rejected keys. Phase 6 PROD-03 owns agent self-metrics; fold there.
- **Banner key-value renderer reflection vs hand-written debate** (D-Discretion). Recommended reflection; if planner finds the codebase prefers explicit enumeration, hand-written is acceptable.
- **`tls.cert_password` and other Phase 6 SEC-01 fields** — D-12 leaves the redaction allow-list as an empty stub for SEC-01 to fill.
- **Phase 5 → Phase 6 PROD-01 lifecycle coupling.** Some keys want live reload (D-15) but need Phase 6 graceful-restart machinery to do it safely. A Phase 5.x amendment can promote keys once that machinery lands.
- **Multi-source config layering** (e.g., merge K8s ConfigMap projection + standalone YAML file + env vars + CLI). YAGNI; current single-file model works.
- **Phase 5 audit doc for absent literals** (CONF-02 D-07 fallback if no "consumer lag thresholds" found). Mirrors Phase 4 STUB-01-AUDIT.md template; created only if the planner's grep audit finds zero matches.
- **Roadmap progress-table sync for prior phases** (Phase 4 deferred-ideas list also flagged this). Phase 5 D-25 phase-close commit can fold opportunistically. Not mandatory.

</deferred>

---

*Phase: 05-dynamic-configuration*
*Context gathered: 2026-04-27*
