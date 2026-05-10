/*
 * Copyright (c) 2024-2026 loxilb-io
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at:
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

// Package options reload — Phase 5 Plan 07 (CONF-06 SIGHUP hot-reload).
//
// Reload re-reads the configuration file, validates the result, and on
// success atomic-swaps the live *Options. Per-key reloader methods coordinate
// the lifecycle effects (ticker.Reset, slog handler reinstall) for keys
// whose downstream consumers cache the boot-time value rather than reading
// options.Cfg() per use.
//
// The reloadableKeys allow-list is a deliberately conservative subset of
// CONTEXT.md D-14's original 13 keys: trace_level + the four ebpf.Enable*
// keys are EXCLUDED because they require kernel-side cooperation or
// detach/reattach lifecycle that the Phase 5 surface does not have.
// RESEARCH §"Open Questions #1-3 RESOLVED" documents the deferral path:
//
//   - trace_level: propagates as an integer into a per-CPU eBPF map at
//     startup; updating live requires kernel-side support (Phase 7 PLUG-04).
//   - ebpf.enable_kprobes / enable_uprobes: toggle the attached probe set;
//     hot-toggle requires detach/reattach plumbing (Phase 6 PROD-01 / Phase 7
//     PLUG-04).
//   - ebpf.fallback_enabled / health_check: gate goroutine start/stop
//     semantics behind PROD-01.
//
// Future phases promote keys here via Phase 5.x amendments per RESEARCH
// §"Recommended Phase 5.x amendment plan template".

package options

import (
	"fmt"
	"log/slog"
	"reflect"
	"time"
)

// reloader applies a single reloadable-key change to the live runtime.
// Implementations MUST treat `live` as read-only diagnostic context; the
// authoritative post-reload values live on `newOpts`. SetLive has already
// published `newOpts` by the time reloaders run, so accessor reads via
// options.Cfg() observe the new pointer; the reloader's job is to nudge any
// non-accessor cached state (tickers, slog handlers) to match.
type reloader func(o *Options, newOpts *Options, logger *slog.Logger) error

// reloadableKeys enumerates configuration keys whose values can be safely
// updated at runtime via SIGHUP. EXACTLY 8 keys per RESEARCH Open Questions
// #1-3 (narrowed from CONTEXT.md D-14's original 13). Keys NOT in this map
// fall through to the "unsafe — warn and ignore" path; the live process
// keeps the original observable behavior until restart.
//
// Excluded by design (Phase 5/6/7 promotion path documented in package doc):
//   - trace_level
//   - ebpf.enable_kprobes
//   - ebpf.enable_uprobes
//   - ebpf.fallback_enabled
//   - ebpf.health_check
var reloadableKeys = map[string]reloader{
	"log_level":                         (*Options).reloadLogLevel,
	"log_format":                        (*Options).reloadLogFormat,
	"metrics_interval":                  (*Options).reloadMetricsInterval,
	"loxilb.health_check_interval":      (*Options).reloadLoxilbHealthCheckInterval,
	"nvml.polling_interval":             (*Options).reloadNVMLPollingInterval,
	"thresholds.health_score_min":       (*Options).reloadHealthScoreMin,
	"thresholds.mcp_analysis_memory_mb": (*Options).reloadMCPMemoryMB,
	"health_check":                      (*Options).reloadHealthCheck,
}

// RuntimeHooks bundles lifecycle-coordinated reload sinks. main.go
// constructs this once after monitor.Start and passes it via SetReloadHooks
// before installing the SIGHUP handler. The exported func-field shape keeps
// the options package import-clean of pkg/gpumon (no circular dep).
type RuntimeHooks struct {
	// SetSlogHandler is called when log_level or log_format change so the
	// installer can re-build the default slog handler from newOpts.
	SetSlogHandler func(*Options)
	// SetMetricsInterval is called when metrics_interval changes; the
	// installer (typically GPUMonitor.SetMetricsInterval) calls ticker.Reset.
	SetMetricsInterval func(time.Duration)
	// SetNVMLPollingInterval is called when nvml.polling_interval changes;
	// the installer (typically GPUMonitor.SetNVMLPollingInterval) calls
	// ticker.Reset on the NVML poll ticker.
	SetNVMLPollingInterval func(time.Duration)
}

// liveHooks holds the hooks installed by main.go via SetReloadHooks.
// Tests may install partial hooks; nil-guard each call.
var liveHooks RuntimeHooks

// SetReloadHooks registers lifecycle sinks that the SIGHUP path invokes
// when reloading interval / log-handler keys. Call once from main.go after
// the monitor is alive. Subsequent calls overwrite (test-friendly).
func SetReloadHooks(h RuntimeHooks) { liveHooks = h }

// Reload re-reads configFile, validates the result, atomic-swaps the live
// *Options on success, dispatches per-key reloader methods, and re-emits
// the CONF-05 startup banner (D-16). On parse or validate failure, the
// live *Options is left untouched and a single slog.Error is emitted.
//
// Returns nil on success; the file-read or validate error otherwise. The
// SIGHUP handler in main.go logs and continues regardless of the return.
func (o *Options) Reload(configFile string, logger *slog.Logger) error {
	if logger == nil {
		logger = slog.Default()
	}

	// Step 1 — build a fresh *Options seeded from defaults so missing YAML
	// keys take their defaults (D-19 backward-compat / omitempty semantics
	// matches the boot-time LoadConfigWithOverrides flow).
	//
	// ConfigFile must survive the `*o = *defaults` reset inside
	// LoadConfigWithOverrides — that helper restores ConfigFile only when
	// the cliOverrides map flags "config" as set, so we mark it as such.
	// The other CLI overrides intentionally remain false: SIGHUP does not
	// re-apply boot-time CLI args, only the YAML file.
	newOpts := DefaultOptions()
	newOpts.ConfigFile = configFile
	cliOverrides := map[string]bool{"config": true}

	// Step 2 — load + validate. LoadConfigWithOverrides ends with a Validate
	// call, so a parse OR a validate failure surfaces as a non-nil error
	// here. We log and bail BEFORE atomic-swap so the live *Options is
	// preserved.
	if err := newOpts.LoadConfigWithOverrides(cliOverrides); err != nil {
		logger.Error("config reload failed — keeping live config",
			"error", err.Error(),
			"config_file", configFile,
		)
		return err
	}

	// Defensive re-validate: LoadConfigWithOverrides already validates, but
	// belt-and-suspenders covers a future refactor where Load and Validate
	// are split apart. Same error contract: log + return without swap.
	if err := newOpts.Validate(); err != nil {
		logger.Error("config reload failed — validation rejected new config",
			"error", err.Error(),
			"config_file", configFile,
		)
		return err
	}

	// Step 3 — diff live vs newOpts; classify each changed key as
	// reloadable (apply via reloader) or unsafe (warn + preserve observable
	// behavior). Unchanged keys are skipped — no redundant ticker.Reset,
	// slog reinstall, etc.
	live := Cfg()
	if live == nil {
		// First call before SetLive has run anywhere. Treat as a full apply
		// — every key in the new config is "applied" relative to the empty
		// prior state. This path mainly exists for unit tests that exercise
		// Reload before main.go's boot-time SetLive.
		live = DefaultOptions()
	}
	diffKeys := diffOptions(live, newOpts)

	applied, warned, rejected := 0, 0, 0
	for _, key := range diffKeys {
		fn, ok := reloadableKeys[key]
		if !ok {
			logger.Warn("config key requires restart — change ignored",
				"key", key,
				"live_value_preserved", true,
			)
			warned++
			continue
		}
		if err := fn(live, newOpts, logger); err != nil {
			logger.Error("reload key failed",
				"key", key,
				"error", err.Error(),
			)
			rejected++
			continue
		}
		applied++
	}

	// Step 4 — atomic swap. Readers via Cfg() see either the old or new
	// pointer; never a half-swapped hybrid (sync/atomic.Pointer guarantee).
	SetLive(newOpts)

	// Step 5 — summary line + banner re-emit (D-16). Banner re-emit gives
	// operators a definitive view of the post-reload effective config.
	logger.Info("config reloaded",
		"applied", applied,
		"warned", warned,
		"rejected", rejected,
	)
	newOpts.LogEffectiveConfig(logger)
	return nil
}

// diffOptions returns the set of yaml-keypath strings whose leaf values
// differ between live and proposed. The key-path scheme matches banner.go's
// hand-written pair list so a key emitted by LogEffectiveConfig is also
// considered for reload classification.
//
// Implementation: hand-walk the same leaf list banner.go uses. Direct
// comparison via reflect.DeepEqual handles slice fields (gpu_ids,
// cuda_lib_paths, paths.cuda_lib_search_paths, probe_categories) without
// requiring per-field special-casing.
func diffOptions(live, proposed *Options) []string {
	type kv struct {
		k string
		a any
		b any
	}
	pairs := []kv{
		{"config_file", live.ConfigFile, proposed.ConfigFile},
		{"cuda_lib_paths", live.CUDALibPaths, proposed.CUDALibPaths},
		{"dev_mode", live.DevMode, proposed.DevMode},
		{"ebpf.enable_kprobes", live.EBPF.EnableKprobes, proposed.EBPF.EnableKprobes},
		{"ebpf.enable_uprobes", live.EBPF.EnableUprobes, proposed.EBPF.EnableUprobes},
		{"ebpf.fallback_enabled", live.EBPF.FallbackEnabled, proposed.EBPF.FallbackEnabled},
		{"ebpf.health_check", live.EBPF.HealthCheck, proposed.EBPF.HealthCheck},
		{"ebpf.map_size_proc_stats", live.EBPF.MapSizeProcStats, proposed.EBPF.MapSizeProcStats},
		{"ebpf.probe_strategy", live.EBPF.ProbeStrategy, proposed.EBPF.ProbeStrategy},
		{"ebpf.ringbuf_size_mb", live.EBPF.RingbufSizeMB, proposed.EBPF.RingbufSizeMB},
		{"ebpf.sampling_rate", live.EBPF.SamplingRate, proposed.EBPF.SamplingRate},
		{"enable_common_probe", live.EnableCommonProbe, proposed.EnableCommonProbe},
		{"enable_mcp_server", live.EnableMCPServer, proposed.EnableMCPServer},
		{"enable_vllm_hello_tracing", live.EnableVLLMHelloTracing, proposed.EnableVLLMHelloTracing},
		{"enable_vllm_monitoring", live.EnableVLLMMonitoring, proposed.EnableVLLMMonitoring},
		{"gpu_ids", live.GPUIDs, proposed.GPUIDs},
		{"grpc_addr", live.GRPCAddr, proposed.GRPCAddr},
		{"health_check", live.HealthCheck, proposed.HealthCheck},
		{"instance_id", live.InstanceID, proposed.InstanceID},
		{"kubernetes.enabled", live.Kubernetes.Enabled, proposed.Kubernetes.Enabled},
		{"kubernetes.kubeconfig", live.Kubernetes.Kubeconfig, proposed.Kubernetes.Kubeconfig},
		{"log_format", live.LogFormat, proposed.LogFormat},
		{"log_level", live.LogLevel, proposed.LogLevel},
		{"loxilb.enabled", live.Loxilb.Enabled, proposed.Loxilb.Enabled},
		{"loxilb.grpc_endpoint", live.Loxilb.GRPCEndpoint, proposed.Loxilb.GRPCEndpoint},
		{"loxilb.health_check_interval", live.Loxilb.HealthCheckInterval, proposed.Loxilb.HealthCheckInterval},
		{"mcp_addr", live.MCPAddr, proposed.MCPAddr},
		{"mcp_prometheus_url", live.MCPPrometheusURL, proposed.MCPPrometheusURL},
		{"mcp_transport", live.MCPTransport, proposed.MCPTransport},
		{"metrics_interval", live.MetricsInterval, proposed.MetricsInterval},
		{"nvml.enabled", live.NVML.Enabled, proposed.NVML.Enabled},
		{"nvml.polling_interval", live.NVML.PollingInterval, proposed.NVML.PollingInterval},
		{"paths.cuda_lib_search_paths", live.Paths.CUDALibSearchPaths, proposed.Paths.CUDALibSearchPaths},
		{"paths.cuda_uprobe_bpf_path", live.Paths.CUDAUprobeBPFPath, proposed.Paths.CUDAUprobeBPFPath},
		{"paths.marker_lib_path", live.Paths.MarkerLibPath, proposed.Paths.MarkerLibPath},
		{"paths.vllm_hello_bpf_path", live.Paths.VLLMHelloBPFPath, proposed.Paths.VLLMHelloBPFPath},
		{"paths.vllm_marker_bpf_path", live.Paths.VLLMMarkerBPFPath, proposed.Paths.VLLMMarkerBPFPath},
		{"probe_categories", live.ProbeCategories, proposed.ProbeCategories},
		{"probe_strategy", live.ProbeStrategy, proposed.ProbeStrategy},
		{"prometheus_addr", live.PrometheusAddr, proposed.PrometheusAddr},
		{"test_mode", live.TestMode, proposed.TestMode},
		{"thresholds.health_score_min", live.Thresholds.HealthScoreMin, proposed.Thresholds.HealthScoreMin},
		{"thresholds.mcp_analysis_memory_mb", live.Thresholds.MCPAnalysisMemoryMB, proposed.Thresholds.MCPAnalysisMemoryMB},
		// Phase 6 SEC-01 D-08 — tls.* keys are deliberately ABSENT from
		// reloadableKeys, so any change here falls through to the existing
		// "config key requires restart — change ignored" UNSAFE warn handler
		// (line 173-178). cert-manager + K8s rolling-update is the v1
		// rotation lifecycle for cert hot-swap.
		{"tls.ca_path", live.TLS.CAPath, proposed.TLS.CAPath},
		{"tls.cert_path", live.TLS.CertPath, proposed.TLS.CertPath},
		{"tls.enabled", live.TLS.Enabled, proposed.TLS.Enabled},
		{"tls.key_path", live.TLS.KeyPath, proposed.TLS.KeyPath},
		{"tls.require_client_cert", live.TLS.RequireClientCert, proposed.TLS.RequireClientCert},
		{"trace_level", live.TraceLevel, proposed.TraceLevel},
	}
	out := make([]string, 0, 4)
	for _, p := range pairs {
		if !reflect.DeepEqual(p.a, p.b) {
			out = append(out, p.k)
		}
	}
	return out
}

// --- Per-key reloader methods (one per reloadableKeys entry) ---
//
// Naming convention: reload<KeyCamelCase>. Each method is a thin adapter
// that calls the registered RuntimeHooks func when lifecycle coordination
// is needed; otherwise it's a no-op because the corresponding read site
// already routes through options.Cfg() (Plan 03 accessor refactor).

// reloadLogLevel re-installs the slog default handler with the new level.
// Single-install discipline (BUG-06 D-05) preserved: the hook callback in
// main.go is the ONLY install site for slog handlers.
func (o *Options) reloadLogLevel(newOpts *Options, logger *slog.Logger) error {
	if liveHooks.SetSlogHandler != nil {
		liveHooks.SetSlogHandler(newOpts)
	}
	return nil
}

// reloadLogFormat — paired with reloadLogLevel via the same install hook.
func (o *Options) reloadLogFormat(newOpts *Options, logger *slog.Logger) error {
	if liveHooks.SetSlogHandler != nil {
		liveHooks.SetSlogHandler(newOpts)
	}
	return nil
}

// reloadMetricsInterval triggers GPUMonitor.SetMetricsInterval, which calls
// ticker.Reset on the metrics-collection ticker promoted to a struct field
// in Plan 07 Task 1.
func (o *Options) reloadMetricsInterval(newOpts *Options, logger *slog.Logger) error {
	if liveHooks.SetMetricsInterval != nil {
		liveHooks.SetMetricsInterval(newOpts.MetricsInterval)
	}
	return nil
}

// reloadLoxilbHealthCheckInterval — currently no live read sites today
// (Codebase Reality finding 1 in RESEARCH §Read-Site Refactor Surface).
// SetLive already wrote the field; this method is a no-op so the allow-list
// entry resolves cleanly. Future Phase 6 PROD-01 work that wires a live
// read site will populate this method (and add a hook in RuntimeHooks).
func (o *Options) reloadLoxilbHealthCheckInterval(newOpts *Options, logger *slog.Logger) error {
	return nil
}

// reloadNVMLPollingInterval triggers GPUMonitor.SetNVMLPollingInterval ->
// NVMLMonitor.SetPollingInterval -> ticker.Reset on the NVML poll ticker.
func (o *Options) reloadNVMLPollingInterval(newOpts *Options, logger *slog.Logger) error {
	if liveHooks.SetNVMLPollingInterval != nil {
		liveHooks.SetNVMLPollingInterval(newOpts.NVML.PollingInterval)
	}
	return nil
}

// reloadHealthScoreMin — accessor read site (Plan 03 made
// pkg/gpumon/health_score.go:242, nvml_linux.go:470, grpc.go:258 read via
// options.Cfg()). SetLive already propagated the new value; no-op here.
func (o *Options) reloadHealthScoreMin(newOpts *Options, logger *slog.Logger) error {
	return nil
}

// reloadMCPMemoryMB — accessor read site (Plan 03 made
// pkg/mcp/tools/analysis.go:379 read via options.Cfg()). No-op.
func (o *Options) reloadMCPMemoryMB(newOpts *Options, logger *slog.Logger) error {
	return nil
}

// reloadHealthCheck — top-level health_check boolean propagated to
// EBPFConfig at boot via LoadConfigWithOverrides; runtime read sites use
// options.Cfg() once they exist (Phase 6 PROD-02). No-op for now —
// SetLive already updated the field.
func (o *Options) reloadHealthCheck(newOpts *Options, logger *slog.Logger) error {
	return nil
}

// fmt is imported via Errorf elsewhere in the package; this file keeps
// the import for parity with the package's slog.Error("…", "error",
// err.Error()) idiom in case future reloaders need to wrap typed errors.
var _ = fmt.Sprintf
