# Phase 5: Dynamic Configuration - Pattern Map

**Mapped:** 2026-04-27
**Files analyzed:** 22 (5 new, 17 modified — incl. ConfigMap)
**Analogs found:** 22 / 22 — every new and modified file has a high-quality precedent in the existing tree.

## File Classification

### New files (Phase 5 creates)

| New file | Role | Data Flow | Closest Analog | Match Quality |
|----------|------|-----------|----------------|---------------|
| `options/banner.go` | config (banner emit method on `*Options`) | request-response (one-shot logging, called from main + reload) | `options/options.go` (`Options.Validate` method-on-`*Options` pattern) | exact role + data flow |
| `options/reload.go` | config (SIGHUP handler + reloadable allow-list) | event-driven (signal-triggered) | `main.go:160–233` (signal.Notify + select-driven cancel pattern); `options/options.go:178–384` (LoadConfigWithOverrides for the file re-read half) | role-match (event-driven config) |
| `options/validators.go` (OPTIONAL — only if `options.go` > 600 lines after CONF-04 expansion, per D-18) | config (per-field validators) | request-response (called by `Validate()`) | `options/options.go:387–458` (existing `Validate()` body) | exact |
| `options/options_validation_test.go` (Wave 0) | test | request-response (assertion on `Validate()`) | `pkg/gpumon/nvml_graceful_test.go` (stdlib + testify, behavior assertion w/ slog buffer) | role-match (unit test, behavior assertion) |
| `options/banner_test.go` (Wave 0) | test | request-response | `pkg/gpumon/nvml_graceful_test.go` (slog buffer capture pattern) | exact |
| `options/reload_test.go` (Wave 0) | test | event-driven | `pkg/commonmon/monitor_errgroup_test.go` (lifecycle/timeout assertion pattern) | role-match |
| `options/paths_test.go` (Wave 0) | test | request-response | `pkg/gpumon/golden_test.go` (default-shape regression pattern) | role-match |
| `options/thresholds_test.go` (Wave 0, recommended per RESEARCH §"Wave 0 Gaps") | test | request-response | same as above | role-match |
| `options/k8s_endpoint_test.go` (Wave 0, recommended) | test | request-response (CLI/env precedence assertion) | `options/options.go:178–384` (cmdLine* save/restore precedence semantics being asserted) | role-match |
| `options/configmap_compat_test.go` (Wave 0, recommended D-19 enforcement) | test | request-response (round-trip parse) | `pkg/gpumon/golden_test.go` (read-from-disk + assert-shape) | exact |
| **CONF-02 audit doc** (`.planning/phases/05-dynamic-configuration/CONF-02-AUDIT.md`) — only if grep finds zero "consumer lag thresholds" literals | docs | n/a | `.planning/phases/04-build-system-stub-consistency/STUB-01-AUDIT.md` (Phase 4 absence-recording precedent) | exact |

### Modified files (Phase 5 edits)

| Modified file | Role | Data Flow | Why edited | Closest Analog (for the edit) | Match Quality |
|---------------|------|-----------|------------|--------------------------------|---------------|
| `options/options.go` | config (Options struct + DefaultOptions + LoadConfigWithOverrides + Validate) | request-response | Add `PathsConfig` + `ThresholdsConfig` structs + defaults; add env-var read; expand `Validate()`; add `atomic.Pointer[Options]` Cfg() accessor | Self — line 95–111 `NVMLConfig`/`KubernetesConfig`/`LoxilbConfig` shape is the template for new groups | exact |
| `main.go` | application entry (signal handling + slog install + lifecycle) | event-driven | Add `--loxilb-grpc-endpoint` CLI flag; add `syscall.SIGHUP` to `signal.Notify`; add SIGHUP case in first select; insert `LogEffectiveConfig` call after `slog.SetDefault` | Self — line 56–87 (`PersistentFlags` block), line 161 (`signal.Notify`), line 227–233 (first select) | exact |
| `pkg/gpumon/cuda_uprobe.go` | service (eBPF program loader + uprobe attacher) | event-driven | Replace hardcoded 8-element search list (lines 961–970) and `BPFObjectPath` default (line 249) with `opts.Paths.CUDALibSearchPaths` / `opts.Paths.CUDAUprobeBPFPath` | Self lines 957–987 (3-tier discovery — Tier 1 + Tier 2 sources change; Tier 3 untouched) | exact |
| `pkg/gpumon/types.go` | config (default config struct definitions) | n/a | Replace hardcoded `CUDAUprobeBPFPath` default at line 179 with `opts.Paths.CUDAUprobeBPFPath` | Self line 179 (existing default literal site) | exact |
| `pkg/gpumon/gpuebpf_linux.go` | service (eBPF loader for cuda runtime) | request-response | Same as types.go — line 85 default | Self line 85 | exact |
| `pkg/gpumon/monitor.go` | service (top-level GPU monitor) | event-driven | Lines 103 + 134: replace `LibraryPath: "/usr/local/lib/libvllm_markers.so"` with `opts.Paths.MarkerLibPath`; CONF-06: wrap `time.NewTicker(g.opts.MetricsInterval)` (line 335) for `ticker.Reset` on reload | Self lines 103,134 (literal sites), line 335 (ticker create) | exact |
| `pkg/gpumon/vllm_hello_monitor.go` | service (vLLM hello-world tracer) | event-driven | Line 349: `LibraryPath` literal → `opts.Paths.MarkerLibPath`; line 348: `bpf_object_path` default → `opts.Paths.VLLMHelloBPFPath` | Self line 349, 418 (CGO file open via `bpfObjectPath`) | exact |
| `pkg/gpumon/health_score.go` | service (health score computation) | request-response | Line 242: `overallScore >= 0.4` → `overallScore >= options.Cfg().Thresholds.HealthScoreMin`. Lines 115/150/178/226 (band-edge coefficients) **stay as math constants** per D-05. | Self line 242 (cutoff site, distinguished from band-edge coefficients) | exact |
| `pkg/gpumon/nvml_linux.go` | service (NVML device monitor) | event-driven | Line 470: `score.Overall >= 0.4` cutoff → accessor; line 201 (`time.NewTicker(n.config.PollingInterval)`) → wrap for CONF-06 `ticker.Reset` | Self line 201, 470 | exact |
| `pkg/gpumon/grpc.go` | service (gRPC server handlers) | request-response | Line 258: `minScore = 0.4 // Default minimum` → accessor read | Self line 258 | exact |
| `pkg/aimon/vllm/vllm_marker_monitor.go` | service (vLLM marker uprobe attacher) | event-driven | Line 170: `markerLibPath := "/usr/local/lib/libvllm_markers.so"` → constructor arg from `opts.Paths.MarkerLibPath`; line 171: `bpfObjPath` literal → `opts.Paths.VLLMMarkerBPFPath` | Self lines 161, 170, 171 | exact |
| `pkg/mcp/tools/analysis.go` | service (MCP analysis tool) | request-response | Line 379: `request.GetInt("threshold_mb", 100)` → use `options.Cfg().Thresholds.MCPAnalysisMemoryMB` as the default fallback when request omits the parameter | Self line 379 | exact |
| `manifests/configmap.yaml` | config artifact (K8s ConfigMap) | n/a | Append `paths:` and `thresholds:` blocks mirroring the new structs; comment headers (D-20) | Self lines 28–37 (ebpf:), 63–66 (nvml:), 73–77 (loxilb:) — established block-comment pattern | exact |
| `PROJECT.md`, `REQUIREMENTS.md`, `ROADMAP.md` | docs | n/a | Phase-close checkbox flips (D-25) | Phase 4 commit `683d9ec` "docs(state): record phase 4 complete" | exact (recurring phase-close pattern) |

---

## Pattern Assignments

### `options/banner.go` (NEW — config method on `*Options`, request-response)

**Analog:** `options/options.go` lines 386–458 — the existing `Options.Validate()` method.

**Imports pattern** (`options/options.go` lines 17–26):
```go
package options

import (
	"fmt"
	"os"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)
```
Banner adds only `"log/slog"` and `"sort"` — stdlib-only, matches the no-new-dep stance (CONTEXT.md D-09 / D-19).

**Method-on-`*Options` shape** (analog at `options/options.go:387`):
```go
// Validate checks configuration for consistency
func (o *Options) Validate() error {
    if o.MetricsInterval <= 0 {
        return fmt.Errorf("metrics_interval must be positive")
    }
    // ...
}
```
Apply: `func (o *Options) LogEffectiveConfig(logger *slog.Logger)` — same receiver style, same package-level placement (CONTEXT.md D-Discretion bullet 3).

**slog attribute style** (analog at `main.go:114, 140, 142`):
```go
slog.Info("starting loxilb eBPF GPU agent", "version", BuildInfo)
slog.Info("auto-detected instance identifier", "instance_id", opts.InstanceID)
```
Apply: hand-written explicit attribute pairs (RESEARCH.md §"Banner Renderer" — codebase prefers explicit over reflection). RESEARCH.md provides the full ~80-line pair list at lines 378–438 of `05-RESEARCH.md`.

**Single-emit discipline** (analog at `main.go:135` — Phase 2 BUG-06 D-05):
```go
slog.SetDefault(slog.New(slogHandler))
```
Apply: banner is emitted exactly once per startup AND once per SIGHUP — same single-call discipline that BUG-06 established for slog handler install.

**Redaction stub** — RESEARCH.md §"Banner Renderer" lines 440–443:
```go
// redactedKeys lists keys whose values must be replaced with "[REDACTED]" in
// the banner. Empty in Phase 5; Phase 6 SEC-01 fills it (e.g., tls.cert_password).
var redactedKeys = map[string]bool{}
```

---

### `options/reload.go` (NEW — config event-driven SIGHUP handler)

**Analog (signal handling):** `main.go:160–233` — existing two-select discipline + `signal.Notify` pattern.

**Signal channel + Notify pattern** (`main.go:160–161`):
```go
sigCh := make(chan os.Signal, 1)
signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
```
Apply: Phase 5 extends to `signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)` (D-17). The added line lives in `main.go`; `options/reload.go` only owns the per-key reloader functions.

**Two-select discipline preservation** (`main.go:227–233`):
```go
select {
case sig := <-sigCh:
    slog.Info("shutdown signal received", "signal", sig.String())
    cancel()
case <-gctx.Done():
    slog.Warn("worker error triggered shutdown")
}
```
Apply: SIGHUP becomes a **third case** in this same `select`, but instead of `cancel()` it calls `opts.Reload(opts.ConfigFile, logger)` and stays in a loop (the select must be wrapped in `for { ... }` or pulled into an inner helper so SIGHUP loops while SIGINT/SIGTERM/`gctx.Done()` falls through to bounded shutdown). The second `select` (line 244–251) is **untouched** — CONTEXT.md "Known Landmines" §two-select-discipline preservation (line 302).

**File re-read pattern** (`options/options.go:283–293`):
```go
if o.ConfigFile != "" {
    if _, err := os.Stat(o.ConfigFile); err == nil {
        data, err := os.ReadFile(o.ConfigFile)
        if err != nil {
            return fmt.Errorf("failed to read config file: %v", err)
        }
        if err := yaml.Unmarshal(data, o); err != nil {
            return fmt.Errorf("failed to parse config file: %v", err)
        }
        // ...
    }
}
```
Apply: `Reload` builds a **fresh** `*Options` (not mutate-in-place), runs the same parse + Validate sequence, then atomic-swaps via `liveOptions.Store(newOpts)` (RESEARCH.md §"Atomic Options Swap" lines 254–276).

**Reloadable allow-list shape** (RESEARCH.md §"Read-Site Refactor Surface"; CONTEXT.md D-14):
```go
// reloadableKeys enumerates config keys safely changeable at runtime.
var reloadableKeys = map[string]reloader{
    "log_level":  (*Options).reloadLogLevel,
    "log_format": (*Options).reloadLogFormat,
    "metrics_interval":              (*Options).reloadMetricsInterval,
    "loxilb.health_check_interval":  (*Options).reloadLoxilbHealthCheckInterval,
    "nvml.polling_interval":         (*Options).reloadNVMLPollingInterval,
    "thresholds.health_score_min":      (*Options).reloadHealthScoreMin,
    "thresholds.mcp_analysis_memory_mb": (*Options).reloadMCPMemoryMB,
}
```
**RESEARCH.md amendment to CONTEXT.md D-14:** drop `trace_level` (kernel-side eBPF map update not implemented); drop the `EBPFConfig.{EnableKprobes, EnableUprobes, FallbackEnabled, HealthCheck}` keys (same lifecycle dependency as the `Enable*` carve-out in D-15) — see RESEARCH.md "Open Questions" #2 and #3.

**Slog warn on unsafe key** (analog at `main.go:232`):
```go
slog.Warn("worker error triggered shutdown")
```
Apply: `slog.Warn("config key requires restart", "key", "enable_mcp_server")` — same `slog.Warn(message, ...attrs)` shape (CONTEXT.md D-15).

**Atomic swap primitive** (RESEARCH.md §"Atomic Options Swap" lines 254–276):
```go
// in options/options.go (or new options/atomic.go)
var liveOptions atomic.Pointer[Options]

func SetLive(opts *Options) { liveOptions.Store(opts) }
func Cfg() *Options          { return liveOptions.Load() }
```
**Already-imported precedent:** `pkg/gpumon/cuda_uprobe.go:60`, `pkg/gpumon/gpuebpf_linux.go:26`, `pkg/aimon/vllm/vllm_marker_monitor.go:32`, `pkg/aimon/common/cross_layer_correlator.go:24`, `pkg/gpumon/vllm_hello_monitor.go:267` — `sync/atomic` is already a familiar import in this tree.

---

### `options/validators.go` (NEW, optional — config request-response)

**Analog:** `options/options.go:387–458` — the existing `Validate()` body.

**Existing per-field block style** (`options/options.go:408–416`):
```go
// Validate probe strategy
validStrategies := map[string]bool{
    "auto":        true,
    "kprobe-only": true,
    "uprobe-only": true,
}
if !validStrategies[o.ProbeStrategy] {
    return fmt.Errorf("probe_strategy must be one of: auto, kprobe-only, uprobe-only")
}
```
Apply: each new validator (port format, URL format, duration bounds, file path existence, MCP transport enum, library path traversal — CONTEXT.md D-09 list) is a small `if cond { return fmt.Errorf(...) }` block in the same style, but **with `errors.Join` aggregation** instead of early return (CONTEXT.md D-10; RESEARCH.md §"Errors.Join Pattern" lines 196–214).

**Error aggregation** (RESEARCH.md §"Errors.Join Pattern" lines 199–214):
```go
func (o *Options) Validate() error {
    var errs []error
    logger := slog.Default()
    if err := validatePort("prometheus_addr", o.PrometheusAddr); err != nil {
        logger.Error("config validation failed",
            "field", "prometheus_addr",
            "value", o.PrometheusAddr,
            "error", err.Error())
        errs = append(errs, err)
    }
    // ... one block per validator ...
    return errors.Join(errs...)
}
```

**Path traversal validator** (RESEARCH.md §"Path Traversal Validation" lines 122–148):
```go
func validateLibraryPath(field, p string, allowedRoots []string) error {
    if p == "" { return nil }
    if strings.ContainsRune(p, '\x00') {
        return fmt.Errorf("%s: NUL byte in path (rejected)", field)
    }
    cleaned := filepath.Clean(p)
    if !filepath.IsAbs(cleaned) {
        return fmt.Errorf("%s: path %q must be absolute", field, p)
    }
    for _, root := range allowedRoots {
        rootClean := filepath.Clean(root)
        if cleaned == rootClean || strings.HasPrefix(cleaned, rootClean+string(filepath.Separator)) {
            return nil
        }
    }
    return fmt.Errorf("%s: path %q not under any allowed root %v", field, p, allowedRoots)
}
```

---

### `options/options_validation_test.go` (Wave 0 t.Skip scaffold — test, request-response)

**Analog (stdlib-only test pattern + slog buffer capture):** `pkg/gpumon/nvml_graceful_test.go`.

**Imports + buffer-capture skeleton** (`pkg/gpumon/nvml_graceful_test.go` lines 5–14, 32–37):
```go
import (
    "bytes"
    "context"
    "log/slog"
    "testing"
    "time"
    // ...
)

var buf bytes.Buffer
prev := slog.Default()
slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{
    Level: slog.LevelDebug,
})))
t.Cleanup(func() { slog.SetDefault(prev) })
```
Apply: every CONF-04 test that asserts the structured-error emission wraps slog with a `bytes.Buffer` and asserts on the JSON output via `require.Contains(t, buf.String(), "...")`.

**Wave 0 t.Skip scaffold shape** — Phase 5 has no in-tree exemplar (Phase 2/2.1/3 scaffolds were already un-gated by the time of writing). The shape per CONTEXT.md D-21:
```go
package options

import "testing"

// TestValidateRejectsBadPort asserts CONF-04 D-09 port-format validator
// rejects malformed PrometheusAddr values.
func TestValidateRejectsBadPort(t *testing.T) {
    t.Skip("un-gated by Plan 05 (CONF-04 expanded validation)")
}
```
**Critical scaffold convention** (Phase 2 D-23 / Phase 2.1 D-14 / Phase 3 D-17 lineage; cited in CONTEXT.md D-21): the `t.Skip(...)` message **encodes the un-gating plan number** ("Plan 05") so the planner can grep for the un-gating site when the corresponding plan ships.

**Stdlib-only imports in scaffold** (RESEARCH.md §"Wave 0 Gaps" line 510): scaffolds use only `"testing"`; testify et al. land with the un-gating plan to keep `goimports` from stripping unused imports.

---

### `options/banner_test.go` (Wave 0 — test)

**Analog:** `pkg/gpumon/nvml_graceful_test.go` (same slog buffer pattern as above) — used to assert banner content + redaction stub behavior post un-gate.

**Banner deterministic-order assertion shape** (RESEARCH.md "Open Questions" #5 — recommends a reflection-based `TestBannerCoversAllFields` to catch "added a field, forgot the banner" mistake):
```go
// TestBannerCoversAllFields uses reflection to walk the Options struct and
// assert every exported leaf field appears as a key in the LogEffectiveConfig
// banner output. Catches schema drift between Options shape and banner pair list.
func TestBannerCoversAllFields(t *testing.T) {
    t.Skip("un-gated by Plan 06 (CONF-05 banner)")
}
```

---

### `options/reload_test.go` (Wave 0 — test, event-driven)

**Analog:** `pkg/commonmon/monitor_errgroup_test.go` — asserts lifecycle within bounded timeout.

**Bounded-wait pattern** (`pkg/commonmon/monitor_errgroup_test.go` lines 58–66):
```go
done := make(chan error, 1)
go func() { done <- monitor.Stop() }()

select {
case err := <-done:
    require.NoError(t, err, "Stop must NOT return context.Canceled per D-12")
case <-time.After(1 * time.Second):
    t.Fatal("Stop() did not return within 1s — errgroup did not drain")
}
```
Apply: `TestSIGHUPAppliesReloadable` sends `syscall.SIGHUP` to the test process, then waits with a bounded timeout for `liveOptions.Load()` to reflect the new value. (Testing SIGHUP directly is tricky but feasible via `syscall.Kill(os.Getpid(), syscall.SIGHUP)`; preferred approach in RESEARCH.md is to call the `Reload(...)` method directly without going through the signal layer.)

**Atomic swap race assertion** (RESEARCH.md "Wave 0 Gaps" §`TestSIGHUPAtomicSwap` line 486):
```go
go test ./options/... -run TestSIGHUPAtomicSwap -race -v
```
Apply: spawn N reader goroutines calling `options.Cfg()`, swap the live pointer mid-flight, assert no reader sees a torn read.

---

### `options/paths_test.go` + `options/thresholds_test.go` + `options/k8s_endpoint_test.go` (Wave 0 — tests)

**Analog:** `pkg/gpumon/golden_test.go` lines 41–67 — file-on-disk read + shape assertion.

**Read-baseline-from-disk pattern** (`pkg/gpumon/golden_test.go` lines 42–43):
```go
dir := filepath.Join("..", "..", "testdata", "golden")
require.NoError(t, os.MkdirAll(dir, 0o755))
```
Apply: `paths_test.go` asserts that `DefaultOptions().Paths.CUDALibSearchPaths` matches the 8-element list from `pkg/gpumon/cuda_uprobe.go:961–970` verbatim — defaults-preserve regression per D-19.

---

### `options/configmap_compat_test.go` (Wave 0 — test, regression)

**Analog:** `pkg/gpumon/golden_test.go` (read-from-disk + shape assertion).

**Recommended shape** — RESEARCH.md §"ConfigMap Backward-Compat Test" lines 526–591:
```go
raw, err := os.ReadFile("../manifests/configmap.yaml")
require.NoError(t, err, "read manifests/configmap.yaml")
inner := extractConfigMapData(t, raw, "config.yaml")

o := DefaultOptions()
require.NoError(t, yaml.Unmarshal([]byte(inner), o), "parse inner YAML")
require.NoError(t, o.Validate(), "Phase 5 Validate accepts shipped ConfigMap")

// Spot-check pre-Phase-5 fields preserved
require.Equal(t, ":9090", o.PrometheusAddr)
require.Equal(t, "", o.Kubernetes.Kubeconfig) // D-08 default
// Spot-check Phase 5 NEW fields take defaults
require.Equal(t, 0.4, o.Thresholds.HealthScoreMin)
require.NotEmpty(t, o.Paths.CUDALibSearchPaths)
```
This test is the **mechanical D-19 enforcement** — any future schema break of the shipped ConfigMap fails this test.

---

### `options/options.go` (MODIFIED — CONF-01 / CONF-02 / CONF-03 / CONF-04 / CONF-06)

**Analog (struct addition):** `options/options.go:95–111` — existing `NVMLConfig`, `KubernetesConfig`, `LoxilbConfig`.

**Existing nested-config struct shape** (lines 94–111):
```go
// NVMLConfig holds NVML-specific configuration
type NVMLConfig struct {
    Enabled         bool          `yaml:"enabled"`
    PollingInterval time.Duration `yaml:"polling_interval"`
}

// LoxilbConfig holds loxilb integration settings
type LoxilbConfig struct {
    GRPCEndpoint        string        `yaml:"grpc_endpoint"`
    HealthCheckInterval time.Duration `yaml:"health_check_interval"`
    Enabled             bool          `yaml:"enabled"`
}
```
Apply: new `PathsConfig` + `ThresholdsConfig` siblings, same `yaml:"snake_case"` tags (CONTEXT.md D-01 / D-05; RESEARCH.md §"BPF Object Path Actual Usage" recommends THREE BPFPath fields — see RESEARCH amendment #1).

**Existing `DefaultOptions()` block style** (lines 143–157):
```go
NVML: NVMLConfig{
    Enabled:         true,
    PollingInterval: 1 * time.Second,
},
Kubernetes: KubernetesConfig{
    Enabled:    false,
    Kubeconfig: "/etc/kubernetes/admin.conf",
},
Loxilb: LoxilbConfig{
    GRPCEndpoint:        "loxilb.kube-system.svc.cluster.local:50051",
    HealthCheckInterval: 100 * time.Millisecond,
    Enabled:             true,
},
```
Apply: add `Paths: PathsConfig{...}` and `Thresholds: ThresholdsConfig{...}` blocks; **CONF-03 D-08 changes `Kubeconfig: "/etc/kubernetes/admin.conf"` → `Kubeconfig: ""`**.

**CLI override pattern** (lines 178–202 — saved `cmdLine*` vars; lines 215–281 — `wasSet(...)` restore):
```go
cmdLineLogLevel := o.LogLevel
// ...
if wasSet("log-level") {
    o.LogLevel = cmdLineLogLevel
}
```
Apply: CONF-03 D-08 adds `cmdLineLoxilbGRPCEndpoint := o.Loxilb.GRPCEndpoint` + `wasSet("loxilb-grpc-endpoint")` block in BOTH the pre-YAML save section AND the post-YAML re-apply section (lines 296–358) — match the exact 2-pass pattern.

**Env-var read** (RESEARCH.md §"Codebase Reality Check" #5: Phase 5 introduces the FIRST env-var-into-Options precedence read):
```go
// CONF-03 D-13: narrow env-var support for the K8s endpoint key only.
// Precedence (highest to lowest): CLI > env-var > YAML > default.
// This block runs AFTER YAML load and AFTER CLI re-apply but BEFORE Validate().
if !wasSet("loxilb-grpc-endpoint") {
    if v, ok := os.LookupEnv("LOXILB_AGENT_LOXILB_GRPC_ENDPOINT"); ok {
        o.Loxilb.GRPCEndpoint = v
    }
}
```
No exact in-tree analog (this is the first env-var read into Options); shape mirrors `os.LookupEnv` stdlib idiom. Existing env-var reads exist in `pkg/gpumon/types.go:158–159` (`LOXILB_AGENT_KERNEL_TOPK`/`LOXILB_AGENT_KERNEL_PENDING_TTL`) but those are read in subsystem code, not in Options.

---

### `main.go` (MODIFIED — CONF-03 / CONF-05 / CONF-06)

**CLI flag addition** — analog at `main.go:56–87`:
```go
rootCmd.PersistentFlags().StringVar(&opts.LogLevel, "log-level", "info", "Log level (debug, info, warn, error)")
// ...
rootCmd.PersistentFlags().StringVar(&opts.MCPPrometheusURL, "mcp-prometheus-url", "http://localhost:9090", "Prometheus URL for MCP server queries")
```
Apply: add `rootCmd.PersistentFlags().StringVar(&opts.Loxilb.GRPCEndpoint, "loxilb-grpc-endpoint", "loxilb.kube-system.svc.cluster.local:50051", "loxilb load balancer gRPC endpoint")` — same `StringVar` style.

**Banner emit** — analog at `main.go:135–143` (slog install + first slog.Info uses):
```go
slog.SetDefault(slog.New(slogHandler))

// Auto-detect instance ID if not specified
if opts.InstanceID == "" {
    opts.InstanceID = detectInstanceID()
    slog.Info("auto-detected instance identifier", "instance_id", opts.InstanceID)
}
```
Apply: between line 135 and line 138 (post `slog.SetDefault`, pre `detectInstanceID` per CONTEXT.md "Known Landmines" #4: banner BEFORE `slog.SetDefault` would emit at default INFO/text and miss operator overrides), insert:
```go
options.SetLive(opts)               // CONF-06 atomic.Pointer init for accessor reads
opts.LogEffectiveConfig(slog.Default())  // CONF-05 banner emit
```

**SIGHUP + 3-case select** — analog at `main.go:160–161, 227–233`:
```go
sigCh := make(chan os.Signal, 1)
signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
// ... eg.Go workers ...
select {
case sig := <-sigCh:
    slog.Info("shutdown signal received", "signal", sig.String())
    cancel()
case <-gctx.Done():
    slog.Warn("worker error triggered shutdown")
}
```
Apply (D-17): the select is wrapped in `for { ... }`; on `syscall.SIGHUP` the loop continues without canceling (`opts.Reload(opts.ConfigFile, slog.Default())` then `continue`); on `SIGINT`/`SIGTERM`/`gctx.Done()` the loop breaks and falls through to the bounded-shutdown second select (lines 235–251 unchanged). RESEARCH "Implementation Risks" #3: the second select is the LANDMINE — must NOT be touched.

---

### `pkg/gpumon/cuda_uprobe.go` (MODIFIED — CONF-01)

**Analog (the function being refactored):** lines 957–987 (`findCUDARuntimeLibrary`).

**3-tier discovery — Tier 1 (explicit) and Tier 2 (built-in defaults) source change**:
- **Today** (lines 961–970): hardcoded `standardPaths` slice literal
- **Phase 5** (D-02): `standardPaths := opts.Paths.CUDALibSearchPaths` (defaulted in `DefaultOptions` to the same 8 entries verbatim per D-19)
- **Tier 3** (lines 980–984: `scanProcMapsForCUDART`): UNTOUCHED — `/proc/maps` runtime fallback preserved

**`BPFObjectPath` default site** (line 249):
```go
return &CUDAUprobeConfig{
    BPFObjectPath: "/opt/loxilb/cuda_runtime_trace.bpf.o",
    // ...
}
```
**RESEARCH.md correction (Implementation Risk #2):** this site uses **embedded bytecode** at runtime (line 191 comment confirms: "not used with embedded bytecode"). The field is kept for diagnostic logging at line 535. Externalize the default to `opts.Paths.CUDAUprobeBPFPath` for consistency, even though no `os.Open` reads it on this path.

---

### `pkg/gpumon/{monitor.go, vllm_hello_monitor.go, types.go, gpuebpf_linux.go}` (MODIFIED — CONF-01)

**Analog:** the four-site literal block — `grep -n` confirms the FOUR sites:
```
pkg/gpumon/monitor.go:103:        LibraryPath: "/usr/local/lib/libvllm_markers.so",
pkg/gpumon/monitor.go:134:        LibraryPath: "/usr/local/lib/libvllm_markers.so", // Use full path for ELF parsing
pkg/gpumon/vllm_hello_monitor.go:349: LibraryPath: "/usr/local/lib/libvllm_markers.so",
pkg/aimon/vllm/vllm_marker_monitor.go:170: markerLibPath := "/usr/local/lib/libvllm_markers.so"
```
**Critical landmine** (CONTEXT.md "Known Landmines" #2; RESEARCH "Implementation Risks" #1): atomic site migration MUST hit ALL FOUR. Use `grep -rn 'libvllm_markers' --include='*.go'` to verify zero misses before commit.

**Site-migration shape** — every literal becomes `opts.Paths.MarkerLibPath`:
```go
// pkg/gpumon/monitor.go:103 (BEFORE)
LibraryPath: "/usr/local/lib/libvllm_markers.so",
// (AFTER)
LibraryPath: g.opts.Paths.MarkerLibPath,
```

**Three distinct BPF object defaults** (RESEARCH.md §"BPF Object Path Actual Usage" — Risk #2 schema correction):
```
pkg/gpumon/types.go:179: CUDAUprobeBPFPath: "gpu-ebpf/programs/.output/cuda_runtime_trace.bpf.o",
pkg/gpumon/gpuebpf_linux.go:85: CUDAUprobeBPFPath: "gpu-ebpf/programs/.output/cuda_runtime_trace.bpf.o",
pkg/gpumon/cuda_uprobe.go:249: BPFObjectPath: "/opt/loxilb/cuda_runtime_trace.bpf.o",
```
Apply: per RESEARCH amendment, schema gets THREE fields not one (`Paths.CUDAUprobeBPFPath`, `Paths.VLLMMarkerBPFPath`, `Paths.VLLMHelloBPFPath`). Each default site reads the corresponding new field.

---

### `pkg/gpumon/health_score.go` + `pkg/gpumon/grpc.go` + `pkg/gpumon/nvml_linux.go` (MODIFIED — CONF-02)

**Analog (the externalization decision boundary):** the five `0.4` literals in `health_score.go`, distinguished by RESEARCH.md "Codebase Reality Check" row 5 + CONTEXT.md "Known Landmines" #1:

```
pkg/gpumon/health_score.go:115:  return 0.7 - 0.4*(temp-warningTemp)/(criticalTemp-warningTemp)   <-- band-edge coefficient (DO NOT externalize)
pkg/gpumon/health_score.go:150:  return 0.5 - 0.4*(utilizationRatio-highUtilization)/(...)         <-- band-edge coefficient (DO NOT externalize)
pkg/gpumon/health_score.go:178:  return 0.5 - 0.4*(util-highUtil)/(criticalUtil-highUtil)          <-- band-edge coefficient (DO NOT externalize)
pkg/gpumon/health_score.go:226:  return 0.6 - 0.4*float64(eccErrors-mediumErrors)/...              <-- band-edge coefficient (DO NOT externalize)
pkg/gpumon/health_score.go:242:  } else if overallScore >= 0.4 {                                    <-- CUTOFF (externalize)
pkg/gpumon/grpc.go:258:          minScore = 0.4 // Default minimum                                  <-- CUTOFF (externalize)
pkg/gpumon/nvml_linux.go:470:    case score.Overall >= 0.4 && !metrics.IsThrottling:                <-- CUTOFF (externalize)
pkg/mcp/tools/analysis.go:379:   thresholdMB := request.GetInt("threshold_mb", 100)                 <-- DEFAULT (externalize)
```

**Cutoff site refactor — the recommended accessor pattern** (RESEARCH.md §"Atomic Options Swap" lines 280–289):
```go
// pkg/gpumon/grpc.go:258 (BEFORE)
minScore = 0.4 // Default minimum
// (AFTER)
minScore = options.Cfg().Thresholds.HealthScoreMin
```

**Why accessor (not snapshot at boot):** RESEARCH §"Read-Site Refactor Surface" classification — these three cutoff sites are **trivial accessor swaps** (read each time the function is called, no caching), so they propagate the SIGHUP-reloaded threshold automatically with no per-subsystem `Reload()` method needed.

---

### `pkg/aimon/vllm/vllm_marker_monitor.go` (MODIFIED — CONF-01)

**Analog:** lines 161, 170–171:
```go
MarkerLibPath        string        // Path to libvllm_markers.so
// ...
markerLibPath := "/usr/local/lib/libvllm_markers.so"
// ... line 171 has the BPF object path
```
Apply: constructor takes `opts *options.Options`; `markerLibPath` and `bpfObjPath` initialize from `opts.Paths.MarkerLibPath` and `opts.Paths.VLLMMarkerBPFPath` respectively. Existing `extractLibraryPath` `/proc/<pid>/maps` runtime fallback (line 516) remains unchanged — it is the Tier 3 fallback per CONTEXT.md D-02.

---

### `pkg/mcp/tools/analysis.go` (MODIFIED — CONF-02)

**Analog (line 379):**
```go
thresholdMB := request.GetInt("threshold_mb", 100)
```
**Refactor shape** (CONTEXT.md D-05 binds the `100` literal):
```go
thresholdMB := request.GetInt("threshold_mb", options.Cfg().Thresholds.MCPAnalysisMemoryMB)
```
Trivial-accessor-swap (read on every MCP call; SIGHUP propagates automatically).

---

### `manifests/configmap.yaml` (MODIFIED — D-20)

**Analog (existing block-with-comment-header style):** lines 28–37 (`ebpf:`), lines 63–66 (`nvml:`), lines 73–77 (`loxilb:`).

**Existing block style** (lines 28–37):
```yaml
# eBPF configuration
ebpf:
  map_size_proc_stats: 10240
  ringbuf_size_mb: 16
  sampling_rate: 0.01       # 1% sampling
  probe_strategy: auto
  enable_kprobes: true
  enable_uprobes: true
  fallback_enabled: true
  health_check: true
```
Apply (CONTEXT.md D-20): append `# Library path discovery (intelligent fallback)\npaths:\n  ...` and `# Numeric thresholds (live-reloadable via SIGHUP)\nthresholds:\n  ...` blocks at file end, mirroring the existing comment + indent + key-style.

---

## Shared Patterns

### Pattern S-01: slog single-install + structured-attr discipline
**Source:** `main.go:121–135` + `main.go:114, 140, 142, 222, 229, 232, 247, 250, 253` (every slog call uses `slog.Info(message, "key", value, ...)` shape)

**Apply to:** `options/banner.go` (CONF-05 — single emit), `options/reload.go` (CONF-06 — slog.Warn on unsafe key, slog.Info on reload summary), `options/options.go` Validate() (CONF-04 — slog.Error per failure), `main.go` SIGHUP integration (third select case logs the receipt)

**Concrete excerpt** (`main.go:114`, `main.go:229`):
```go
slog.Info("starting loxilb eBPF GPU agent", "version", BuildInfo)
slog.Info("shutdown signal received", "signal", sig.String())
```
**Discipline carried from BUG-06 D-05** (Phase 2): the slog default handler is installed at exactly ONE site (`main.go:135`); CONF-06 reload extracts this install into a helper function but preserves the single-call invariant.

### Pattern S-02: backward-compat-by-default-preservation
**Source:** Phase 3 D-04 NVMLConfig shape preservation (cited in CONTEXT.md "Established Patterns") + `options/options.go:113–169` `DefaultOptions()`

**Apply to:** every Phase 5 new field — every new `Paths.*` and `Thresholds.*` field has a default that matches the current hardcoded literal verbatim.

**Concrete excerpt** (`options/options.go:118–123`):
```go
LogLevel:        "info",
LogFormat:       "text", // D-03 default — human-readable TextHandler
GPUIDs:          []string{"all"},
MetricsInterval: 5 * time.Second,
PrometheusAddr:  ":9090",
```
**Apply to Phase 5:** `Paths.MarkerLibPath: "/usr/local/lib/libvllm_markers.so"`, `Paths.CUDAUprobeBPFPath: "/opt/loxilb/cuda_runtime_trace.bpf.o"`, `Thresholds.HealthScoreMin: 0.4`, `Thresholds.MCPAnalysisMemoryMB: 100` — every default exactly matches today's hardcoded value (CONTEXT.md D-19).

### Pattern S-03: per-requirement atomic commits + remote-gate trigger map
**Source:** Phase 4 D-19 / Phase 3 D-18 / Phase 2 D-25 (cited in CONTEXT.md D-22 + D-23). PROJECT.md §Constraints D-07 origin.

**Apply to:** all 8 work commits (CONTEXT.md D-22 sequence). Commits 02 (CONF-01), 03 (CONF-02), 06 (CONF-05 — defensive), 07 (CONF-06) MUST invoke `./scripts/remote-gate.sh "make build"` because they touch `pkg/gpumon/`, `pkg/aimon/`, or `main.go` (the runtime entry point). Commits 01, 04, 05, 08 are options-only / docs-only and run on the Darwin fast-loop.

**RESEARCH amendment** (lines 660–672): add commit 04 to the gate list defensively (touches `main.go`).

### Pattern S-04: in-phase docs alignment commit at phase close
**Source:** Phase 1 D-17 / Phase 2.1 D-16 / Phase 3 D-20 / Phase 4 D-21 (recurring); concrete prior commit `683d9ec docs(state): record phase 4 complete (7/7 plans)` (visible in git log).

**Apply to:** Phase 5 commit 08 (CONTEXT.md D-25). Single docs-only commit AFTER the 7 work commits flips: PROJECT.md §Active checkboxes, REQUIREMENTS.md §Dynamic Configuration CONF-01..06 from `[ ]` to `[x]` + Traceability table Status column from Pending to Complete, ROADMAP.md §Phase 5 plan count + completion date.

### Pattern S-05: Wave 0 t.Skip scaffold with un-gating-plan marker
**Source:** Phase 2 D-23 / Phase 2.1 D-14 / Phase 3 D-17 (cited in CONTEXT.md D-21; Phase 4 D-20 explicit carve-out because Phase 4 added zero new code paths). All prior scaffolds were un-gated by their target plans, so no in-tree files remain in scaffold state — but the **convention** is: stdlib-only imports, `t.Skip("un-gated by Plan NN (REQ-ID short description)")` message that grep'able to the un-gating commit.

**Apply to:** all Wave 0 files (CONTEXT.md D-21 lists 4; RESEARCH.md "Wave 0 Gaps" recommends 7). Every test function: `t.Skip("un-gated by Plan 0X (CONF-0X ...)")`.

### Pattern S-06: audit doc precedent for absent-by-design literals
**Source:** `.planning/phases/04-build-system-stub-consistency/STUB-01-AUDIT.md` (Phase 4 STUB-01 wrote an audit doc when the grep audit found zero matches for the suspected duplicate types). Also `DEAD-06-AUDIT.md` per same phase. Cited in CONTEXT.md "Reusable Assets" §Phase 4 audit-doc precedent.

**Apply to:** CONF-02 D-07 — if the planner's `grep -rn 'lag\|LagThreshold\|lag_threshold'` audit finds **zero** "consumer lag thresholds" literals in the current codebase (REQUIREMENTS.md CONF-02 wording mentions them explicitly), create `.planning/phases/05-dynamic-configuration/CONF-02-AUDIT.md` recording the absence and closing the requirement bullet honestly.

---

## No Analog Found

| File | Role | Data Flow | Reason |
|------|------|-----------|--------|
| (none) | — | — | Every Phase 5 file has a high-quality precedent. The closest to "no analog" is the env-var read in `LoadConfigWithOverrides` (Phase 5 introduces the FIRST env-var precedence read into Options per RESEARCH §"Codebase Reality Check" #5), but the `os.LookupEnv` stdlib idiom + the existing `wasSet` CLI-precedence machinery in `options/options.go:178–384` together provide the exact precedence-shape template; only the `os.LookupEnv` call site is novel. |

---

## Architectural Amendments to CONTEXT.md (RESEARCH.md-validated)

**Three CONTEXT.md amendments the planner must apply** (RESEARCH §"Recommended Plan Sequence" + "Open Questions"):

1. **`Paths.BPFObjectPath` is THREE fields, not one** — RESEARCH "Implementation Risks" #2: three distinct .bpf.o objects at three distinct paths. Schema:
   ```go
   type PathsConfig struct {
       CUDALibSearchPaths []string `yaml:"cuda_lib_search_paths"`
       MarkerLibPath      string   `yaml:"marker_lib_path"`
       CUDAUprobeBPFPath  string   `yaml:"cuda_uprobe_bpf_path"`
       VLLMMarkerBPFPath  string   `yaml:"vllm_marker_bpf_path"`
       VLLMHelloBPFPath   string   `yaml:"vllm_hello_bpf_path"`
   }
   ```
   Defaults: `/opt/loxilb/cuda_runtime_trace.bpf.o`, `/etc/loxilb/ebpf/vllm_marker_uprobe.bpf.o`, `gpu-ebpf/programs/.output/vllm_hello_trace.bpf.o` — verbatim today's values.

2. **Drop `trace_level` from CONF-06 D-14 reloadableKeys** — RESEARCH "Open Questions" #2: TraceLevel is fed to an eBPF map at startup as an integer; runtime updates require kernel-side cooperation that doesn't exist. Promote to Phase 5.x amendment when PLUG-04 ships eBPF map-update API.

3. **Move `EBPFConfig.{EnableKprobes, EnableUprobes, FallbackEnabled, HealthCheck}` from CONF-06 D-14 reloadable list to D-15 unsafe list** — RESEARCH "Open Questions" #3: same lifecycle-coordination requirement as the `Enable*` carve-out in D-15. CONTEXT.md D-14 is internally inconsistent with D-15 on this point.

---

## Metadata

**Analog search scope:** `options/`, `main.go`, `pkg/gpumon/`, `pkg/aimon/vllm/`, `pkg/commonmon/`, `pkg/mcp/tools/`, `manifests/`, `.planning/phases/04-*/STUB-01-AUDIT.md` (audit-doc precedent)

**Files scanned:** 22 (5 new, 17 modified) + 5 analog tests + 1 audit-doc precedent = 28 files inspected

**Pattern extraction date:** 2026-04-27
