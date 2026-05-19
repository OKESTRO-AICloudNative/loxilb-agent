/*
 * Copyright (c) 2024 loxilb-io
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

package options

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"gopkg.in/yaml.v3"
)

// Options holds all configuration for the GPU agent
type Options struct {
	// CLI options
	ConfigFile string `yaml:"-"`
	LogLevel   string `yaml:"log_level"`
	// LogFormat selects the slog handler for stderr output.
	// Values: "text" (default, human-readable) or "json" (structured, ops).
	// Added Phase 2 BUG-06 D-03; Phase 3 DEP-02 will reuse for logrus→slog migration.
	LogFormat       string        `yaml:"log_format"`
	InstanceID      string        `yaml:"instance_id"` // Node instance identifier (hostname or IP)
	GPUIDs          []string      `yaml:"gpu_ids"`
	MetricsInterval time.Duration `yaml:"metrics_interval"`
	PrometheusAddr  string        `yaml:"prometheus_addr"`
	GRPCAddr        string        `yaml:"grpc_addr"`
	TestMode        bool          `yaml:"test_mode"`
	DevMode         bool          `yaml:"dev_mode"`

	// Production monitoring options
	ProbeStrategy string `yaml:"probe_strategy"` // auto, kprobe-only, uprobe-only
	HealthCheck   bool   `yaml:"health_check"`   // Enable probe health monitoring
	TraceLevel    string `yaml:"trace_level"`    // eBPF trace level (error, warn, info, debug)

	// eBPF configuration
	EBPF EBPFConfig `yaml:"ebpf"`

	// CUDA configuration
	CUDALibPaths []string `yaml:"cuda_lib_paths"` // Additional CUDA library paths (e.g., PyTorch bundled)

	// vLLM monitoring configuration
	EnableVLLMHelloTracing bool `yaml:"enable_vllm_hello_tracing"` // Enable vLLM hello world tracing
	EnableVLLMMonitoring   bool `yaml:"enable_vllm_monitoring"`    // Enable full vLLM production monitoring

	// Common Probe (Tier 1) monitoring configuration
	EnableCommonProbe bool     `yaml:"enable_common_probe"` // Enable Tier 1 Common Probe monitoring
	ProbeCategories   []string `yaml:"probe_categories"`    // Probe categories (network, scheduler, memory, thermal)

	// MCP server configuration
	EnableMCPServer  bool   `yaml:"enable_mcp_server"`
	MCPAddr          string `yaml:"mcp_addr"`
	MCPPrometheusURL string `yaml:"mcp_prometheus_url"`
	MCPTransport     string `yaml:"mcp_transport"` // "http" or "stdio"

	// NVML configuration
	NVML NVMLConfig `yaml:"nvml"`

	// Kubernetes configuration
	Kubernetes KubernetesConfig `yaml:"kubernetes"`

	// loxilb integration
	Loxilb LoxilbConfig `yaml:"loxilb"`

	// Paths holds operator-overridable library and BPF object paths.
	// Phase 5 CONF-01 — see PathsConfig docs. Defaults preserve the pre-Phase-5
	// hardcoded literals verbatim per D-19 backward-compat.
	Paths PathsConfig `yaml:"paths"`

	// Thresholds holds operator-overridable numeric routing/analysis thresholds.
	// Phase 5 CONF-02 — see ThresholdsConfig docs. Defaults preserve the
	// pre-Phase-5 hardcoded literals verbatim per D-19 backward-compat.
	Thresholds ThresholdsConfig `yaml:"thresholds"`

	// TLS holds optional gRPC TLS/mTLS configuration (Phase 6 SEC-01 D-06).
	// Defaults preserve plaintext mode (Phase 5 D-19 / D-23 backward compat).
	// See TLSConfig docs.
	TLS TLSConfig `yaml:"tls"`

	// Phase 7 PLUG-03 D-05/D-08: per-plugin enable flags.
	// Drivers default Enabled=true (NVIDIA always-on today). Probes default
	// Enabled=false (preserves the --enable-common-probe opt-in pattern).
	// New YAML sections are omitempty so manifests/configmap.yaml continues
	// to load without these keys (Phase 5 D-19 backward-compat).
	Drivers DriversConfig `yaml:"drivers,omitempty"`
	Probes  ProbesConfig  `yaml:"probes,omitempty"`
}

// DriversConfig holds per-driver enable flags. Phase 7 PLUG-03 D-05.
// NVIDIA defaults true; AMD/Intel are v2 placeholders (Plan 07-08).
type DriversConfig struct {
	NVIDIA DriverEnableConfig `yaml:"nvidia,omitempty"`
}

// DriverEnableConfig is the per-driver enable toggle. Future drivers
// extend with vendor-specific fields (e.g., DeviceIDs subset).
type DriverEnableConfig struct {
	Enabled bool `yaml:"enabled"`
}

// ProbesConfig holds per-probe enable flags. Phase 7 PLUG-03 D-05.
// All probes default false (preserves --enable-common-probe opt-in
// pattern + Phase 5 D-19 backward-compat per D-08).
type ProbesConfig struct {
	Scheduler ProbeEnableConfig `yaml:"scheduler,omitempty"`
	Memory    ProbeEnableConfig `yaml:"memory,omitempty"`
	Thermal   ProbeEnableConfig `yaml:"thermal,omitempty"`
	Network   ProbeEnableConfig `yaml:"network,omitempty"`
}

// ProbeEnableConfig is the per-probe enable toggle.
type ProbeEnableConfig struct {
	Enabled bool `yaml:"enabled"`
}

// PathsConfig groups operator-overridable library and BPF object paths.
// Defaults match the pre-Phase-5 hardcoded literals verbatim (D-19); operators
// override via YAML/CLI. The runtime three-tier discovery (config → built-in
// defaults → /proc/<pid>/maps scan) is preserved unchanged: only the source of
// tiers 1 + 2 moves from hardcoded literals to these fields.
type PathsConfig struct {
	// CUDALibSearchPaths is the Tier-2 (built-in) library search list used by
	// findCUDARuntimeLibrary. Defaults match pkg/gpumon/cuda_uprobe.go on-disk
	// 8-element list (CUDA 12.6 → 12.x → 11.x → generic → system fallbacks).
	// Operators override; Tier-3 /proc/maps fallback is unchanged regardless.
	CUDALibSearchPaths []string `yaml:"cuda_lib_search_paths"`

	// CUDADriverLibSearchPaths is the fallback search list for the CUDA Driver
	// API library (libcuda.so). Used by findCUDADriverLibrary() when the
	// /proc/<pid>/maps scan finds no loaded instance.
	// DO NOT include /usr/local/cuda/lib64/stubs/libcuda.so (stub — D-07).
	CUDADriverLibSearchPaths []string `yaml:"cuda_driver_lib_search_paths"`

	// MarkerLibPath is the absolute path to libvllm_markers.so used by the
	// four ELF-parser sites (monitor.go:103, monitor.go:134,
	// vllm_hello_monitor.go:349, vllm_marker_monitor.go:170).
	// Default /usr/local/lib/libvllm_markers.so.
	MarkerLibPath string `yaml:"marker_lib_path"`

	// CUDAUprobeBPFPath points at the cuda_runtime_trace.bpf.o object loaded by
	// the CUDA uprobe monitor. Default gpu-ebpf/programs/.output/cuda_runtime_trace.bpf.o
	// (preserves the on-disk default in types.go + gpuebpf_linux.go; the prod
	// /opt/loxilb/... path becomes operator-set via YAML).
	CUDAUprobeBPFPath string `yaml:"cuda_uprobe_bpf_path"`

	// VLLMMarkerBPFPath was the path to the vllm_marker_uprobe.bpf.o object
	// loaded by the vLLM production marker monitor (pkg/aimon/vllm).
	//
	// DEPRECATED (F-05, Phase 8 testbed): the BPF spec is now embedded in the
	// agent binary via bpf2go (see go:generate directive on
	// pkg/aimon/vllm/vllm_marker_monitor.go and Makefile generate-ebpf target).
	// The key is parsed and validated for backward compat with existing
	// configs, but its value is no longer consulted at runtime.
	VLLMMarkerBPFPath string `yaml:"vllm_marker_bpf_path"`

	// VLLMHelloBPFPath was the path to the vllm_hello_trace.bpf.o object
	// loaded by the vLLM hello-trace verification monitor.
	//
	// DEPRECATED (F-05, Phase 8 testbed): the BPF spec is now embedded in the
	// agent binary via bpf2go (see go:generate directive on
	// pkg/drivers/nvidia/vllm_hello_monitor.go and Makefile generate-ebpf target).
	// The key is parsed and validated for backward compat with existing
	// configs, but its value is no longer consulted at runtime.
	VLLMHelloBPFPath string `yaml:"vllm_hello_bpf_path"`
}

// ThresholdsConfig groups operator-overridable numeric thresholds used by
// routing decisions and MCP analysis tooling. Defaults match the pre-Phase-5
// hardcoded literals verbatim (D-19); operators override via YAML/CLI.
//
// CRITICAL — D-05 cutoff vs band-edge distinction:
//
// HealthScoreMin is a routing CUTOFF (overall_score >= cutoff → ROUTE_IF_NEEDED;
// below → AVOID/DO_NOT_ROUTE). It is consumed at THREE sites (cited by Go
// symbol — not line number — so the references survive future edits):
//   - generateRoutingRecommendation in pkg/gpumon/health_score.go
//     (overallScore >= healthScoreMin)
//   - CalculateHealthScore in pkg/gpumon/nvml_score.go
//     (score.Overall >= healthScoreMin) — NOTE: this scoring code was
//     formerly in pkg/gpumon/nvml_linux.go, which relocated to
//     pkg/drivers/nvidia/ during the Phase 7 PLUG-05 refactor; the cutoff
//     consumer now lives in nvml_score.go
//   - (*grpcServerImpl).QueryCapacity in pkg/gpumon/grpc.go
//     (minScore default, then healthScore.Overall >= minScore)
//
// FOUR additional 0.4 literals in generateRoutingRecommendation and the
// calculate*Score helpers in pkg/gpumon/health_score.go are mathematical
// band-edge COEFFICIENTS in expressions of the form `0.7 - 0.4*x`,
// `0.5 - 0.4*y`, `0.5 - 0.4*z`, `0.6 - 0.4*float64(w)`. They define the
// SHAPE of the score curve, NOT the cutoff. They MUST stay as inline math
// constants — externalizing them would change the band shape, which is a
// different (incompatible) refactor. Phase 5 deliberately does not touch them.
type ThresholdsConfig struct {
	// HealthScoreMin is the cutoff below which routing recommendations
	// degrade from ROUTE_IF_NEEDED to AVOID/DO_NOT_ROUTE. Probability-shaped:
	// must be in [0.0, 1.0]. Default 0.4 (Phase 1 golden fixtures + the
	// three CUTOFF literals above).
	HealthScoreMin float64 `yaml:"health_score_min"`

	// MCPAnalysisMemoryMB is the default value for the MCP analysis tool's
	// `threshold_mb` parameter when the inbound MCP request omits it. Read
	// by the analysis tool's threshold_mb handler in pkg/mcp/tools/analysis.go
	// via the request.GetInt fallback. Default 100.
	MCPAnalysisMemoryMB int `yaml:"mcp_analysis_memory_mb"`
}

// liveOptions holds the current effective configuration. SetLive is called
// by main.go after LoadConfigWithOverrides + Validate at boot, and by the
// Phase 5 Plan 07 SIGHUP reload. Cfg() returns the snapshot pointer; readers
// MUST treat the returned *Options as read-only (no mutation).
//
// Plan 02 ships the primitive WITHOUT calling SetLive from main.go — the
// canonical install site is the Plan 06 banner-emit task. Plan 03 is the
// first reader (HealthScoreMin); Plan 07 is the second (SIGHUP swap).
//
// A nil return from Cfg() means SetLive has not yet been called; callers
// MUST handle this (e.g., fall back to DefaultOptions or a struct field).
var liveOptions atomic.Pointer[Options]

// SetLive atomically publishes opts as the current effective configuration.
// Subsequent Cfg() calls observe the new value.
func SetLive(opts *Options) { liveOptions.Store(opts) }

// Cfg returns the current effective configuration snapshot, or nil if
// SetLive has not been called yet. Callers MUST handle the nil case.
func Cfg() *Options { return liveOptions.Load() }

// EBPFConfig holds eBPF-specific configuration
type EBPFConfig struct {
	MapSizeProcStats int     `yaml:"map_size_proc_stats"`
	RingbufSizeMB    int     `yaml:"ringbuf_size_mb"`
	SamplingRate     float64 `yaml:"sampling_rate"`

	// Production eBPF features
	ProbeStrategy   string `yaml:"probe_strategy"`   // Fallback if not set via CLI
	EnableKprobes   bool   `yaml:"enable_kprobes"`   // Enable kernel probes
	EnableUprobes   bool   `yaml:"enable_uprobes"`   // Enable userspace probes
	FallbackEnabled bool   `yaml:"fallback_enabled"` // Enable automatic fallback
	HealthCheck     bool   `yaml:"health_check"`     // Enable probe health monitoring
}

// NVMLConfig holds NVML-specific configuration
type NVMLConfig struct {
	Enabled         bool          `yaml:"enabled"`
	PollingInterval time.Duration `yaml:"polling_interval"`
}

// KubernetesConfig holds Kubernetes integration settings
type KubernetesConfig struct {
	Enabled    bool   `yaml:"enabled"`
	Kubeconfig string `yaml:"kubeconfig"`
}

// LoxilbConfig holds loxilb integration settings
type LoxilbConfig struct {
	GRPCEndpoint        string        `yaml:"grpc_endpoint"`
	HealthCheckInterval time.Duration `yaml:"health_check_interval"`
	Enabled             bool          `yaml:"enabled"`
}

// TLSConfig groups optional gRPC TLS/mTLS configuration. Defaults to disabled.
// Plain-text-when-TLS-on is refused by go-grpc transport layer (Phase 6 D-09).
//
// IMPORTANT (Pitfall 3 / Landmine #3): cert/key/CA paths are PATHS, NOT
// SECRETS. They MUST NOT be added to options/banner.go redactedKeys —
// operators expect them visible in the effective_configuration banner so
// they can verify which file the agent loaded. The Phase 5 CONF-05 D-12
// redactedKeys map stays EMPTY after SEC-01.
type TLSConfig struct {
	Enabled           bool   `yaml:"enabled"`             // default false (plaintext)
	CertPath          string `yaml:"cert_path"`           // server cert PEM (required when Enabled=true)
	KeyPath           string `yaml:"key_path"`            // server key PEM  (required when Enabled=true)
	CAPath            string `yaml:"ca_path"`             // CA bundle      (required when RequireClientCert=true)
	RequireClientCert bool   `yaml:"require_client_cert"` // mTLS gate; default false
}

// DefaultOptions returns default configuration
func DefaultOptions() *Options {
	return &Options{
		LogLevel:        "info",
		LogFormat:       "text", // D-03 default — human-readable TextHandler
		GPUIDs:          []string{"all"},
		MetricsInterval: 5 * time.Second,
		PrometheusAddr:  ":9090",
		GRPCAddr:        ":50051",
		TestMode:        false,
		DevMode:         false,

		// Production monitoring defaults
		ProbeStrategy: "auto", // Try kprobe first, fallback to uprobe
		HealthCheck:   true,   // Enable probe health monitoring
		TraceLevel:    "warn", // Moderate eBPF tracing

		EBPF: EBPFConfig{
			MapSizeProcStats: 10240,
			RingbufSizeMB:    16,
			SamplingRate:     0.01, // 1% sampling

			// Production eBPF defaults
			ProbeStrategy:   "auto",
			EnableKprobes:   true,
			EnableUprobes:   true,
			FallbackEnabled: true,
			HealthCheck:     true,
		},

		NVML: NVMLConfig{
			Enabled:         true,
			PollingInterval: 1 * time.Second,
		},

		Kubernetes: KubernetesConfig{
			Enabled: false,
			// Phase 5 CONF-03 D-08: in-cluster default. Aligns with the shipped
			// manifests/configmap.yaml:71 (`kubeconfig: ""`). Operators with an
			// out-of-cluster kubeconfig set this via YAML or env.
			Kubeconfig: "",
		},

		Loxilb: LoxilbConfig{
			GRPCEndpoint:        "loxilb.kube-system.svc.cluster.local:50051",
			HealthCheckInterval: 100 * time.Millisecond,
			Enabled:             true,
		},

		// Phase 5 CONF-01 — paths default block.
		//
		// CUDALibSearchPaths is shipped verbatim from cuda_uprobe.go:961-970
		// (8-element list, all under /usr — passes Plan 05-05 traversal validator).
		//
		// Plan 05-05 (CONF-04) Rule-1 amendment: the four BPF/marker path fields
		// (MarkerLibPath, CUDAUprobeBPFPath, VLLMMarkerBPFPath, VLLMHelloBPFPath)
		// originally shipped on-disk literals. Plan 05's expanded Validate() runs
		// path-existence + traversal validators on these fields when non-empty,
		// and three of those literals fail validation on a clean host:
		//   - "/usr/local/lib/libvllm_markers.so": not present on dev/CI hosts (existence)
		//   - "gpu-ebpf/programs/.output/cuda_runtime_trace.bpf.o": relative (traversal)
		//   - "gpu-ebpf/programs/.output/vllm_hello_trace.bpf.o": relative (traversal)
		//   - "/etc/loxilb/ebpf/vllm_marker_uprobe.bpf.o": outside the allowlist roots
		//     {/usr,/opt,/var/lib/loxilb-agent,/etc/loxilb-agent,/lib,/lib64} (traversal)
		//
		// Rather than weakening the validators (which would defeat T-5-01
		// mitigation) or expanding the allowlist to include /etc/loxilb plus the
		// build-output relative path, the defaults flip to empty strings.
		// Empty == "use discovery fallback" (the established semantics of the
		// runtime three-tier discovery: explicit config > built-in defaults >
		// /proc/maps probe). Operators with explicit absolute install paths set
		// them via YAML/CLI; operators using K8s-deployed binaries with embedded
		// bytecode (cuda_runtime_trace) need no override; operators using on-host
		// dev builds set the explicit path. D-19 backward-compat is preserved
		// because manifests/configmap.yaml does not currently set these keys, so
		// the configmap's behavior is unchanged (Validate accepts empty defaults).
		Paths: PathsConfig{
			CUDALibSearchPaths: []string{
				"/usr/local/cuda-12.6/lib64/libcudart.so", // CUDA 12.6 primary
				"/usr/local/cuda-12.6/lib64/libcudart.so.12",
				"/usr/local/cuda-12/lib64/libcudart.so", // CUDA 12.x generic
				"/usr/local/cuda-12/lib64/libcudart.so.12",
				"/usr/local/cuda-11/lib64/libcudart.so",  // CUDA 11.x
				"/usr/local/cuda/lib64/libcudart.so",     // Generic symlink
				"/usr/lib/x86_64-linux-gnu/libcudart.so", // System library
				"/usr/lib64/libcudart.so",
			},
			CUDADriverLibSearchPaths: []string{
				"/lib/x86_64-linux-gnu/libcuda.so.1",     // Ubuntu 24.04 primary (confirmed on ep1)
				"/lib/x86_64-linux-gnu/libcuda.so",
				"/usr/lib/x86_64-linux-gnu/libcuda.so.1", // Ubuntu alternate
				"/usr/lib/x86_64-linux-gnu/libcuda.so",
				"/usr/lib64/libcuda.so.1",
				"/usr/lib64/libcuda.so",
			},
			MarkerLibPath:     "", // discover via /proc/<pid>/maps; operator overrides via YAML
			CUDAUprobeBPFPath: "", // embedded bytecode (bpf2go); explicit override loads from file
			VLLMMarkerBPFPath: "", // /etc/loxilb/ebpf/vllm_marker_uprobe.bpf.o is operator-set in K8s
			VLLMHelloBPFPath:  "", // operator-set; runtime requires explicit value when feature enabled
		},

		// Phase 5 CONF-02 — thresholds default block. HealthScoreMin matches
		// the three CUTOFF literals consumed by generateRoutingRecommendation
		// (pkg/gpumon/health_score.go), CalculateHealthScore
		// (pkg/gpumon/nvml_score.go — formerly nvml_linux.go before the Phase 7
		// PLUG-05 relocation to pkg/drivers/nvidia/), and
		// (*grpcServerImpl).QueryCapacity (pkg/gpumon/grpc.go); the band-edge
		// coefficients in the same calculate*Score helpers stay inline per
		// D-05. MCPAnalysisMemoryMB matches the GetInt fallback in the analysis
		// tool's threshold_mb handler (pkg/mcp/tools/analysis.go). D-19
		// byte-for-byte.
		Thresholds: ThresholdsConfig{
			HealthScoreMin:      0.4,
			MCPAnalysisMemoryMB: 100,
		},

		// Phase 6 SEC-01 D-06 — TLS default block. All zero-value so existing
		// operator deployments boot plaintext exactly as today (D-19 / D-23
		// backward compat). Operators flip Enabled=true + supply cert/key paths
		// (and optionally CA + RequireClientCert) to opt into TLS/mTLS.
		TLS: TLSConfig{
			Enabled:           false,
			CertPath:          "",
			KeyPath:           "",
			CAPath:            "",
			RequireClientCert: false,
		},

		// Phase 7 PLUG-03 D-08 — per-plugin enable defaults. Drivers default
		// Enabled=true (NVIDIA is always-on today). Probes default
		// Enabled=false (preserves the --enable-common-probe opt-in pattern
		// + Phase 5 D-19 backward-compat).
		Drivers: DriversConfig{
			NVIDIA: DriverEnableConfig{Enabled: true},
		},
		Probes: ProbesConfig{
			Scheduler: ProbeEnableConfig{Enabled: false},
			Memory:    ProbeEnableConfig{Enabled: false},
			Thermal:   ProbeEnableConfig{Enabled: false},
			Network:   ProbeEnableConfig{Enabled: false},
		},

		// Common Probe (Tier 1) defaults
		EnableCommonProbe: false,               // Disabled by default
		ProbeCategories:   []string{"network"}, // Network only by default

		// MCP server defaults
		EnableMCPServer:  false,
		MCPAddr:          ":8888",
		MCPPrometheusURL: "http://localhost:9090",
		MCPTransport:     "http",
	}
}

// LoadConfig loads configuration from file, with CLI overrides
// Deprecated: Use LoadConfigWithOverrides instead
func (o *Options) LoadConfig() error {
	return o.LoadConfigWithOverrides(nil)
}

// LoadConfigWithOverrides loads configuration with explicit tracking of CLI overrides
func (o *Options) LoadConfigWithOverrides(cliOverrides map[string]bool) error {
	// Save command-line flags before any modifications
	cmdLineCUDALibPaths := o.CUDALibPaths
	cmdLineLogLevel := o.LogLevel
	cmdLineLogFormat := o.LogFormat
	cmdLineInstanceID := o.InstanceID
	cmdLineGPUIDs := o.GPUIDs
	cmdLineMetricsInterval := o.MetricsInterval
	cmdLinePrometheusAddr := o.PrometheusAddr
	cmdLineGRPCAddr := o.GRPCAddr
	cmdLineTestMode := o.TestMode
	cmdLineDevMode := o.DevMode
	cmdLineProbeStrategy := o.ProbeStrategy
	cmdLineHealthCheck := o.HealthCheck
	cmdLineTraceLevel := o.TraceLevel
	cmdLineConfigFile := o.ConfigFile
	cmdLineEnableVLLMHelloTracing := o.EnableVLLMHelloTracing
	cmdLineEnableVLLMMonitoring := o.EnableVLLMMonitoring
	cmdLineEnableCommonProbe := o.EnableCommonProbe
	cmdLineProbeCategories := o.ProbeCategories
	cmdLineEnableMCPServer := o.EnableMCPServer
	cmdLineMCPAddr := o.MCPAddr
	cmdLineMCPPrometheusURL := o.MCPPrometheusURL
	cmdLineMCPTransport := o.MCPTransport
	// Phase 5 CONF-03 — loxilb gRPC endpoint operator override.
	cmdLineLoxilbGRPCEndpoint := o.Loxilb.GRPCEndpoint
	// Phase 7 PLUG-03 D-08 — per-plugin enable overrides. CLI > env > YAML
	// > default precedence (Phase 5 CONF-03 D-13); the env layer is not
	// wired for these keys in Phase 7, so the chain is CLI > YAML > default.
	cmdLineDriversNVIDIAEnabled := o.Drivers.NVIDIA.Enabled
	cmdLineProbesSchedulerEnabled := o.Probes.Scheduler.Enabled
	cmdLineProbesMemoryEnabled := o.Probes.Memory.Enabled
	cmdLineProbesThermalEnabled := o.Probes.Thermal.Enabled
	// WR-02 (07-REVIEW.md): Probes.Network has NO CLI override here by
	// design. main.go does not register a --probes-network-enabled cobra
	// flag — the network probe package does not exist yet (its relocation
	// from pkg/commonmon is deferred to Phase 7.x per main.go's flag-block
	// comment). With no CLI flag there is nothing to save/restore; the
	// Network field is set via YAML only. When the network probe lands,
	// add the flag in main.go AND the save/restore lines here together.

	// Start with defaults
	defaults := DefaultOptions()
	*o = *defaults

	// Helper function to check if a flag was explicitly set by user
	wasSet := func(flagName string) bool {
		if cliOverrides == nil {
			return false
		}
		return cliOverrides[flagName]
	}

	// Restore command-line flags (they take precedence over defaults)
	if wasSet("cuda-lib-paths") {
		o.CUDALibPaths = cmdLineCUDALibPaths
	}
	if wasSet("log-level") {
		o.LogLevel = cmdLineLogLevel
	}
	if wasSet("log-format") {
		o.LogFormat = cmdLineLogFormat
	}
	if wasSet("instance-id") {
		o.InstanceID = cmdLineInstanceID
	}
	if wasSet("gpu-ids") {
		o.GPUIDs = cmdLineGPUIDs
	}
	if wasSet("metrics-interval") {
		o.MetricsInterval = cmdLineMetricsInterval
	}
	if wasSet("prometheus-addr") {
		o.PrometheusAddr = cmdLinePrometheusAddr
	}
	if wasSet("grpc-addr") {
		o.GRPCAddr = cmdLineGRPCAddr
	}
	if wasSet("test-mode") {
		o.TestMode = cmdLineTestMode
	}
	if wasSet("dev-mode") {
		o.DevMode = cmdLineDevMode
	}
	if wasSet("probe-strategy") {
		o.ProbeStrategy = cmdLineProbeStrategy
	}
	if wasSet("health-check") {
		o.HealthCheck = cmdLineHealthCheck
	}
	if wasSet("trace-level") {
		o.TraceLevel = cmdLineTraceLevel
	}
	if wasSet("config") {
		o.ConfigFile = cmdLineConfigFile
	}
	if wasSet("enable-vllm-hello-tracing") {
		o.EnableVLLMHelloTracing = cmdLineEnableVLLMHelloTracing
	}
	if wasSet("enable-vllm-monitoring") {
		o.EnableVLLMMonitoring = cmdLineEnableVLLMMonitoring
	}
	if wasSet("enable-common-probe") {
		o.EnableCommonProbe = cmdLineEnableCommonProbe
	}
	if wasSet("probe-categories") {
		o.ProbeCategories = cmdLineProbeCategories
		// BUG-PROBEINIT fix: --probe-categories implies --enable-common-probe
		// unless the user explicitly disabled it via --enable-common-probe=false.
		if !wasSet("enable-common-probe") {
			o.EnableCommonProbe = true
		}
	}
	if wasSet("enable-mcp-server") {
		o.EnableMCPServer = cmdLineEnableMCPServer
	}
	if wasSet("mcp-addr") {
		o.MCPAddr = cmdLineMCPAddr
	}
	if wasSet("mcp-prometheus-url") {
		o.MCPPrometheusURL = cmdLineMCPPrometheusURL
	}
	if wasSet("mcp-transport") {
		o.MCPTransport = cmdLineMCPTransport
	}
	if wasSet("loxilb-grpc-endpoint") {
		o.Loxilb.GRPCEndpoint = cmdLineLoxilbGRPCEndpoint
	}
	if wasSet("drivers-nvidia-enabled") {
		o.Drivers.NVIDIA.Enabled = cmdLineDriversNVIDIAEnabled
	}
	if wasSet("probes-scheduler-enabled") {
		o.Probes.Scheduler.Enabled = cmdLineProbesSchedulerEnabled
	}
	if wasSet("probes-memory-enabled") {
		o.Probes.Memory.Enabled = cmdLineProbesMemoryEnabled
	}
	if wasSet("probes-thermal-enabled") {
		o.Probes.Thermal.Enabled = cmdLineProbesThermalEnabled
	}

	// Load from config file if exists
	if o.ConfigFile != "" {
		if _, err := os.Stat(o.ConfigFile); err == nil {
			data, err := os.ReadFile(o.ConfigFile)
			if err != nil {
				return fmt.Errorf("failed to read config file: %v", err)
			}

			if err := yaml.Unmarshal(data, o); err != nil {
				return fmt.Errorf("failed to parse config file: %v", err)
			}

			// Re-apply ALL command-line flags after loading config (command-line takes highest precedence)
			if wasSet("cuda-lib-paths") {
				o.CUDALibPaths = cmdLineCUDALibPaths
			}
			if wasSet("log-level") {
				o.LogLevel = cmdLineLogLevel
			}
			if wasSet("log-format") {
				o.LogFormat = cmdLineLogFormat
			}
			if wasSet("instance-id") {
				o.InstanceID = cmdLineInstanceID
			}
			if wasSet("gpu-ids") {
				o.GPUIDs = cmdLineGPUIDs
			}
			if wasSet("metrics-interval") {
				o.MetricsInterval = cmdLineMetricsInterval
			}
			if wasSet("prometheus-addr") {
				o.PrometheusAddr = cmdLinePrometheusAddr
			}
			if wasSet("grpc-addr") {
				o.GRPCAddr = cmdLineGRPCAddr
			}
			if wasSet("test-mode") {
				o.TestMode = cmdLineTestMode
			}
			if wasSet("dev-mode") {
				o.DevMode = cmdLineDevMode
			}
			if wasSet("probe-strategy") {
				o.ProbeStrategy = cmdLineProbeStrategy
			}
			if wasSet("health-check") {
				o.HealthCheck = cmdLineHealthCheck
			}
			if wasSet("trace-level") {
				o.TraceLevel = cmdLineTraceLevel
			}
			if wasSet("enable-vllm-hello-tracing") {
				o.EnableVLLMHelloTracing = cmdLineEnableVLLMHelloTracing
			}
			if wasSet("enable-vllm-monitoring") {
				o.EnableVLLMMonitoring = cmdLineEnableVLLMMonitoring
			}
			if wasSet("enable-common-probe") {
				o.EnableCommonProbe = cmdLineEnableCommonProbe
			}
			if wasSet("probe-categories") {
				o.ProbeCategories = cmdLineProbeCategories
				// BUG-PROBEINIT fix: --probe-categories implies --enable-common-probe
				// unless the user explicitly disabled it via --enable-common-probe=false.
				if !wasSet("enable-common-probe") {
					o.EnableCommonProbe = true
				}
			}
			if wasSet("enable-mcp-server") {
				o.EnableMCPServer = cmdLineEnableMCPServer
			}
			if wasSet("mcp-addr") {
				o.MCPAddr = cmdLineMCPAddr
			}
			if wasSet("mcp-prometheus-url") {
				o.MCPPrometheusURL = cmdLineMCPPrometheusURL
			}
			if wasSet("mcp-transport") {
				o.MCPTransport = cmdLineMCPTransport
			}
			if wasSet("loxilb-grpc-endpoint") {
				o.Loxilb.GRPCEndpoint = cmdLineLoxilbGRPCEndpoint
			}
			if wasSet("drivers-nvidia-enabled") {
				o.Drivers.NVIDIA.Enabled = cmdLineDriversNVIDIAEnabled
			}
			if wasSet("probes-scheduler-enabled") {
				o.Probes.Scheduler.Enabled = cmdLineProbesSchedulerEnabled
			}
			if wasSet("probes-memory-enabled") {
				o.Probes.Memory.Enabled = cmdLineProbesMemoryEnabled
			}
			if wasSet("probes-thermal-enabled") {
				o.Probes.Thermal.Enabled = cmdLineProbesThermalEnabled
			}
		}
	}

	// Sync top-level convenience fields to specific EBPF config
	// 1. If set via CLI, always propagate to ensure runtime flags take precedence
	if wasSet("probe-strategy") {
		o.EBPF.ProbeStrategy = o.ProbeStrategy
	}
	if wasSet("health-check") {
		o.EBPF.HealthCheck = o.HealthCheck
	}

	// 2. If set via config file (and nested value is default), propagate
	// If top-level is custom but nested is default "auto", use top-level
	if o.ProbeStrategy != "auto" && o.EBPF.ProbeStrategy == "auto" {
		o.EBPF.ProbeStrategy = o.ProbeStrategy
	}
	// If top-level is disabled (false) but nested is default (true), disable nested
	// (Assumes default is true for both)
	if !o.HealthCheck && o.EBPF.HealthCheck {
		o.EBPF.HealthCheck = false
	}

	// Phase 5 CONF-03 (D-13): narrow env-var support — Loxilb.GRPCEndpoint only.
	// Precedence (highest→lowest): CLI > env-var > YAML > default. The env-var
	// read MUST run AFTER both YAML load and CLI re-apply blocks, otherwise YAML
	// or CLI could overwrite the env value. Generic env-var layering over
	// Options is deferred to v2 per D-13 narrow scope.
	if !wasSet("loxilb-grpc-endpoint") {
		if v, ok := os.LookupEnv("LOXILB_AGENT_LOXILB_GRPC_ENDPOINT"); ok {
			o.Loxilb.GRPCEndpoint = v
		}
	}

	// Validate configuration
	return o.Validate()
}

// Validate checks configuration for consistency.
//
// Phase 5 CONF-04 (D-09 + D-10): Validate aggregates ALL validation failures
// using errors.Join, emitting one structured slog.Error per failure (not
// return-on-first-error). Operators see a complete remediation list rather
// than fixing one error per restart. Each per-failure log line uses
// `slog.Error("config validation failed", "field", ..., "value", ...,
// "error", ...)`. The returned error is errors.Join(errs...) — nil if no
// failures.
//
// Plan-05-05 Task 1 lands the errors.Join + record-helper aggregation
// scaffold and converts the prior return-on-first-error checks (bounds
// from Plan 05-03; probe-strategy / trace-level / log-format / probe-
// categories enums from earlier phases). Plan-05-05 Task 2 adds the
// new validators (port / URL / transport / path-existence / library
// path traversal) — those calls + their helpers in options/validators.go
// (D-18 file split) land alongside un-gating options_validation_test.go.
//
// Receiver-mutation note: Validate normalizes empty LogFormat to "text"
// (preserved verbatim from the pre-CONF-04 implementation to keep
// legacy configs booting). Plan 07 atomic-swap callers should call
// Validate on a fresh *Options copy if mutation is unacceptable; for
// the typical boot path (LoadConfigWithOverrides -> Validate -> SetLive)
// the normalization is benign.
func (o *Options) Validate() error {
	var errs []error
	logger := slog.Default()

	// record collects a per-field validation failure: emits one structured
	// slog.Error and appends to errs. nil err is a no-op.
	record := func(field, value string, err error) {
		if err == nil {
			return
		}
		logger.Error("config validation failed",
			"field", field,
			"value", value,
			"error", err.Error())
		errs = append(errs, err)
	}

	// --- Port format (Plan 05-05 / CONF-04 D-09) ---
	record("prometheus_addr", o.PrometheusAddr,
		validateHostPort("prometheus_addr", o.PrometheusAddr))
	record("grpc_addr", o.GRPCAddr,
		validateHostPort("grpc_addr", o.GRPCAddr))
	record("mcp_addr", o.MCPAddr,
		validateHostPort("mcp_addr", o.MCPAddr))

	// --- host:port (no scheme): Loxilb.GRPCEndpoint (T-5-02 mitigation) ---
	record("loxilb.grpc_endpoint", o.Loxilb.GRPCEndpoint,
		validateHostPort("loxilb.grpc_endpoint", o.Loxilb.GRPCEndpoint))

	// --- URL with scheme allowlist {http, https}: MCPPrometheusURL ---
	record("mcp_prometheus_url", o.MCPPrometheusURL,
		validateURL("mcp_prometheus_url", o.MCPPrometheusURL, []string{"http", "https"}))

	// --- MCP transport enum (http|stdio) ---
	record("mcp_transport", o.MCPTransport, validateMCPTransport(o.MCPTransport))

	// --- File-path existence (only if non-empty: empty == discovery / in-cluster) ---
	record("paths.marker_lib_path", o.Paths.MarkerLibPath,
		validateExplicitPathExists("paths.marker_lib_path", o.Paths.MarkerLibPath))
	record("paths.cuda_uprobe_bpf_path", o.Paths.CUDAUprobeBPFPath,
		validateExplicitPathExists("paths.cuda_uprobe_bpf_path", o.Paths.CUDAUprobeBPFPath))
	record("paths.vllm_marker_bpf_path", o.Paths.VLLMMarkerBPFPath,
		validateExplicitPathExists("paths.vllm_marker_bpf_path", o.Paths.VLLMMarkerBPFPath))
	record("paths.vllm_hello_bpf_path", o.Paths.VLLMHelloBPFPath,
		validateExplicitPathExists("paths.vllm_hello_bpf_path", o.Paths.VLLMHelloBPFPath))
	record("kubernetes.kubeconfig", o.Kubernetes.Kubeconfig,
		validateExplicitPathExists("kubernetes.kubeconfig", o.Kubernetes.Kubeconfig))

	// --- Library path traversal (T-5-01 mitigation) ---
	// defaultAllowedLibraryRoots is the v1 hardcoded 6-root allowlist
	// (defined in options/validators.go per D-18 file split).
	for i, p := range o.Paths.CUDALibSearchPaths {
		field := fmt.Sprintf("paths.cuda_lib_search_paths[%d]", i)
		record(field, p, validateLibraryPath(field, p, defaultAllowedLibraryRoots))
	}
	for i, p := range o.CUDALibPaths {
		field := fmt.Sprintf("cuda_lib_paths[%d]", i)
		record(field, p, validateLibraryPath(field, p, defaultAllowedLibraryRoots))
	}
	record("paths.marker_lib_path", o.Paths.MarkerLibPath,
		validateLibraryPath("paths.marker_lib_path", o.Paths.MarkerLibPath, defaultAllowedLibraryRoots))
	record("paths.cuda_uprobe_bpf_path", o.Paths.CUDAUprobeBPFPath,
		validateLibraryPath("paths.cuda_uprobe_bpf_path", o.Paths.CUDAUprobeBPFPath, defaultAllowedLibraryRoots))
	record("paths.vllm_marker_bpf_path", o.Paths.VLLMMarkerBPFPath,
		validateLibraryPath("paths.vllm_marker_bpf_path", o.Paths.VLLMMarkerBPFPath, defaultAllowedLibraryRoots))
	record("paths.vllm_hello_bpf_path", o.Paths.VLLMHelloBPFPath,
		validateLibraryPath("paths.vllm_hello_bpf_path", o.Paths.VLLMHelloBPFPath, defaultAllowedLibraryRoots))

	// --- Bounds checks (Plan 05-03 / CONF-02 D-06) ---
	// MetricsInterval: [100ms, 10m]
	if o.MetricsInterval < 100*time.Millisecond || o.MetricsInterval > 10*time.Minute {
		record("metrics_interval", o.MetricsInterval.String(),
			fmt.Errorf("metrics_interval must be in [100ms, 10m], got %s", o.MetricsInterval))
	}

	// EBPF.MapSizeProcStats: [256, 1_048_576]
	if o.EBPF.MapSizeProcStats < 256 || o.EBPF.MapSizeProcStats > 1_048_576 {
		record("ebpf.map_size_proc_stats", fmt.Sprintf("%d", o.EBPF.MapSizeProcStats),
			fmt.Errorf("ebpf.map_size_proc_stats must be in [256, 1048576], got %d", o.EBPF.MapSizeProcStats))
	}

	// EBPF.RingbufSizeMB: [1, 1024]
	if o.EBPF.RingbufSizeMB < 1 || o.EBPF.RingbufSizeMB > 1024 {
		record("ebpf.ringbuf_size_mb", fmt.Sprintf("%d", o.EBPF.RingbufSizeMB),
			fmt.Errorf("ebpf.ringbuf_size_mb must be in [1, 1024], got %d", o.EBPF.RingbufSizeMB))
	}

	// EBPF.SamplingRate: (0.0, 1.0]
	if o.EBPF.SamplingRate <= 0.0 || o.EBPF.SamplingRate > 1.0 {
		record("ebpf.sampling_rate", fmt.Sprintf("%f", o.EBPF.SamplingRate),
			fmt.Errorf("ebpf.sampling_rate must be in (0.0, 1.0], got %f", o.EBPF.SamplingRate))
	}

	// NVML.PollingInterval: [100ms, 1m]
	if o.NVML.PollingInterval < 100*time.Millisecond || o.NVML.PollingInterval > time.Minute {
		record("nvml.polling_interval", o.NVML.PollingInterval.String(),
			fmt.Errorf("nvml.polling_interval must be in [100ms, 1m], got %s", o.NVML.PollingInterval))
	}

	// Loxilb.HealthCheckInterval: [10ms, 1m]
	if o.Loxilb.HealthCheckInterval < 10*time.Millisecond || o.Loxilb.HealthCheckInterval > time.Minute {
		record("loxilb.health_check_interval", o.Loxilb.HealthCheckInterval.String(),
			fmt.Errorf("loxilb.health_check_interval must be in [10ms, 1m], got %s", o.Loxilb.HealthCheckInterval))
	}

	// Thresholds.HealthScoreMin: [0.0, 1.0] (probability-shaped cutoff)
	if o.Thresholds.HealthScoreMin < 0.0 || o.Thresholds.HealthScoreMin > 1.0 {
		record("thresholds.health_score_min", fmt.Sprintf("%f", o.Thresholds.HealthScoreMin),
			fmt.Errorf("thresholds.health_score_min must be in [0.0, 1.0], got %f", o.Thresholds.HealthScoreMin))
	}

	// Thresholds.MCPAnalysisMemoryMB: >= 0
	if o.Thresholds.MCPAnalysisMemoryMB < 0 {
		record("thresholds.mcp_analysis_memory_mb", fmt.Sprintf("%d", o.Thresholds.MCPAnalysisMemoryMB),
			fmt.Errorf("thresholds.mcp_analysis_memory_mb must be >= 0, got %d", o.Thresholds.MCPAnalysisMemoryMB))
	}

	// --- Existing structural / enum checks (converted from return-on-first-error) ---
	if len(o.GPUIDs) == 0 {
		record("gpu_ids", "",
			fmt.Errorf("gpu_ids cannot be empty"))
	}

	// Probe strategy enum
	validStrategies := map[string]bool{
		"auto":        true,
		"kprobe-only": true,
		"uprobe-only": true,
	}
	if !validStrategies[o.ProbeStrategy] {
		record("probe_strategy", o.ProbeStrategy,
			fmt.Errorf("probe_strategy must be one of: auto, kprobe-only, uprobe-only"))
	}

	// Trace level enum
	validTraceLevels := map[string]bool{
		"error": true,
		"warn":  true,
		"info":  true,
		"debug": true,
	}
	if !validTraceLevels[o.TraceLevel] {
		record("trace_level", o.TraceLevel,
			fmt.Errorf("trace_level must be one of: error, warn, info, debug"))
	}

	// Validate log_format (D-03 enum gate). Empty string is tolerated and
	// normalized to the default "text" to keep legacy configs booting.
	// This is the ONE intentional mutation Validate performs; it is benign
	// (no observable difference for callers running on a fresh *Options
	// from DefaultOptions, where LogFormat is already "text") and is
	// preserved verbatim from the pre-CONF-04 implementation to avoid
	// regressing legacy-config behavior.
	if o.LogFormat == "" {
		o.LogFormat = "text"
	}
	switch strings.ToLower(o.LogFormat) {
	case "text", "json":
		// valid
	default:
		record("log_format", o.LogFormat,
			fmt.Errorf("invalid log_format %q: must be \"text\" or \"json\"", o.LogFormat))
	}

	// Probe categories enum (validated whenever ProbeCategories is set)
	if len(o.ProbeCategories) > 0 {
		validCategories := map[string]bool{
			"network":   true,
			"scheduler": true,
			"memory":    true,
			"thermal":   true,
			"all":       true,
		}
		for _, cat := range o.ProbeCategories {
			if !validCategories[cat] {
				record("probe_categories", cat,
					fmt.Errorf("invalid probe category '%s': must be one of network, scheduler, memory, thermal, all", cat))
			}
		}

		// BUG-PROBEINIT fix part 2: propagate ProbeCategories to per-probe
		// Enabled flags so pkg/probes/* ProbeProviders get registered in main.go.
		// This ensures --probe-categories=scheduler,thermal activates the
		// self-contained pkg/probes/scheduler and pkg/probes/thermal providers
		// without requiring --probes-scheduler-enabled=true as a separate flag.
		for _, cat := range o.ProbeCategories {
			switch cat {
			case "scheduler":
				o.Probes.Scheduler.Enabled = true
			case "memory":
				o.Probes.Memory.Enabled = true
			case "thermal":
				o.Probes.Thermal.Enabled = true
			case "network":
				o.Probes.Network.Enabled = true
			case "all":
				o.Probes.Scheduler.Enabled = true
				o.Probes.Memory.Enabled = true
				o.Probes.Thermal.Enabled = true
				o.Probes.Network.Enabled = true
			}
		}
	}

	// --- Phase 6 SEC-01 D-07 cross-field TLS rules ---
	//
	// The existing Phase 5 CONF-04 path-existence + library-path-traversal
	// validators do NOT apply to tls.* paths (those validators are wired only
	// to Paths.* and Kubernetes.Kubeconfig). SEC-01 adds explicit
	// validateExplicitPathExists calls here so a malformed/missing cert/key/CA
	// path is rejected at Validate time, alongside the cross-field presence
	// rules (Enabled=true requires cert + key; RequireClientCert=true requires
	// CA). BuildTLSConfig defends in depth at startup via tls.LoadX509KeyPair
	// (catches PEM that exists but doesn't parse).
	if o.TLS.Enabled {
		if o.TLS.CertPath == "" {
			record("tls.cert_path", "",
				fmt.Errorf("tls.enabled=true requires tls.cert_path"))
		} else {
			record("tls.cert_path", o.TLS.CertPath,
				validateExplicitPathExists("tls.cert_path", o.TLS.CertPath))
		}
		if o.TLS.KeyPath == "" {
			record("tls.key_path", "",
				fmt.Errorf("tls.enabled=true requires tls.key_path"))
		} else {
			record("tls.key_path", o.TLS.KeyPath,
				validateExplicitPathExists("tls.key_path", o.TLS.KeyPath))
		}
	}
	if o.TLS.RequireClientCert {
		if o.TLS.CAPath == "" {
			record("tls.ca_path", "",
				fmt.Errorf("tls.require_client_cert=true requires tls.ca_path"))
		} else {
			record("tls.ca_path", o.TLS.CAPath,
				validateExplicitPathExists("tls.ca_path", o.TLS.CAPath))
		}
	}

	// errors.Join returns nil if errs is empty.
	return errors.Join(errs...)
}
