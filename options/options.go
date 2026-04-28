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
	"fmt"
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

	// VLLMMarkerBPFPath points at the vllm_marker_uprobe.bpf.o object loaded by
	// the vLLM production marker monitor (pkg/aimon/vllm).
	// Default /etc/loxilb/ebpf/vllm_marker_uprobe.bpf.o (matches the absolute
	// prod path inherited from vllm_marker_monitor.go:171).
	VLLMMarkerBPFPath string `yaml:"vllm_marker_bpf_path"`

	// VLLMHelloBPFPath points at the vllm_hello_trace.bpf.o object loaded by
	// the vLLM hello-trace verification monitor (pkg/gpumon/vllm_hello_monitor).
	// Default gpu-ebpf/programs/.output/vllm_hello_trace.bpf.o.
	VLLMHelloBPFPath string `yaml:"vllm_hello_bpf_path"`
}

// ThresholdsConfig groups operator-overridable numeric thresholds used by
// routing decisions and MCP analysis tooling. Defaults match the pre-Phase-5
// hardcoded literals verbatim (D-19); operators override via YAML/CLI.
//
// CRITICAL — D-05 cutoff vs band-edge distinction:
//
// HealthScoreMin is a routing CUTOFF (overall_score >= cutoff → ROUTE_IF_NEEDED;
// below → AVOID/DO_NOT_ROUTE). It is bound at THREE sites:
//   - pkg/gpumon/health_score.go:242 (overallScore >= 0.4)
//   - pkg/gpumon/nvml_linux.go:470   (score.Overall >= 0.4)
//   - pkg/gpumon/grpc.go:258         (minScore = 0.4 // Default minimum)
//
// FOUR additional 0.4 literals in pkg/gpumon/health_score.go (lines 115, 150,
// 178, 226) are mathematical band-edge COEFFICIENTS in expressions of the
// form `0.7 - 0.4*x`, `0.5 - 0.4*y`, `0.5 - 0.4*z`, `0.6 - 0.4*float64(w)`.
// They define the SHAPE of the score curve, NOT the cutoff. They MUST stay
// as inline math constants — externalizing them would change the band shape,
// which is a different (incompatible) refactor. Phase 5 deliberately does
// not touch them.
type ThresholdsConfig struct {
	// HealthScoreMin is the cutoff below which routing recommendations
	// degrade from ROUTE_IF_NEEDED to AVOID/DO_NOT_ROUTE. Probability-shaped:
	// must be in [0.0, 1.0]. Default 0.4 (Phase 1 golden fixtures + the
	// three CUTOFF literals above).
	HealthScoreMin float64 `yaml:"health_score_min"`

	// MCPAnalysisMemoryMB is the default value for the MCP analysis tool's
	// `threshold_mb` parameter when the inbound MCP request omits it. Read
	// at pkg/mcp/tools/analysis.go:379 via request.GetInt fallback. Default 100.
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

		// Phase 5 CONF-01 — paths default block. Values copied verbatim from
		// the on-disk literals (cuda_uprobe.go:961-970 for CUDALibSearchPaths;
		// monitor.go:103,134 + vllm_hello_monitor.go:349 + vllm_marker_monitor.go:170
		// for MarkerLibPath; vllm_marker_monitor.go:171 for VLLMMarkerBPFPath;
		// types.go:179 + gpuebpf_linux.go:85 for CUDAUprobeBPFPath;
		// vllm_hello_monitor.go:348 for VLLMHelloBPFPath). D-19 backward-compat
		// requires these to match TODAY's effective behavior byte-for-byte.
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
			MarkerLibPath:     "/usr/local/lib/libvllm_markers.so",
			CUDAUprobeBPFPath: "gpu-ebpf/programs/.output/cuda_runtime_trace.bpf.o",
			VLLMMarkerBPFPath: "/etc/loxilb/ebpf/vllm_marker_uprobe.bpf.o",
			VLLMHelloBPFPath:  "gpu-ebpf/programs/.output/vllm_hello_trace.bpf.o",
		},

		// Phase 5 CONF-02 — thresholds default block. HealthScoreMin matches the
		// three CUTOFF literals (health_score.go:242, nvml_linux.go:470,
		// grpc.go:258 — band-edge coefficients at health_score.go:115/150/178/226
		// stay inline per D-05). MCPAnalysisMemoryMB matches the
		// analysis.go:379 GetInt fallback. D-19 byte-for-byte.
		Thresholds: ThresholdsConfig{
			HealthScoreMin:      0.4,
			MCPAnalysisMemoryMB: 100,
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
// Phase 5 CONF-02 (D-06) added bounds checks for the existing tunables
// (MapSizeProcStats / RingbufSizeMB / SamplingRate / NVML.PollingInterval /
// MetricsInterval / Loxilb.HealthCheckInterval) and the new
// Thresholds.{HealthScoreMin, MCPAnalysisMemoryMB} fields. Existing
// return-on-first-error semantics are preserved here; CONF-04 (Plan 05)
// will refactor to errors.Join for aggregate reporting.
func (o *Options) Validate() error {
	// MetricsInterval: [100ms, 10m]
	if o.MetricsInterval < 100*time.Millisecond || o.MetricsInterval > 10*time.Minute {
		return fmt.Errorf("metrics_interval must be in [100ms, 10m], got %s", o.MetricsInterval)
	}

	// EBPF.MapSizeProcStats: [256, 1_048_576]
	if o.EBPF.MapSizeProcStats < 256 || o.EBPF.MapSizeProcStats > 1_048_576 {
		return fmt.Errorf("ebpf.map_size_proc_stats must be in [256, 1048576], got %d", o.EBPF.MapSizeProcStats)
	}

	// EBPF.RingbufSizeMB: [1, 1024]
	if o.EBPF.RingbufSizeMB < 1 || o.EBPF.RingbufSizeMB > 1024 {
		return fmt.Errorf("ebpf.ringbuf_size_mb must be in [1, 1024], got %d", o.EBPF.RingbufSizeMB)
	}

	// EBPF.SamplingRate: (0.0, 1.0]
	if o.EBPF.SamplingRate <= 0.0 || o.EBPF.SamplingRate > 1.0 {
		return fmt.Errorf("ebpf.sampling_rate must be in (0.0, 1.0], got %f", o.EBPF.SamplingRate)
	}

	// NVML.PollingInterval: [100ms, 1m]
	if o.NVML.PollingInterval < 100*time.Millisecond || o.NVML.PollingInterval > time.Minute {
		return fmt.Errorf("nvml.polling_interval must be in [100ms, 1m], got %s", o.NVML.PollingInterval)
	}

	// Loxilb.HealthCheckInterval: [10ms, 1m]
	if o.Loxilb.HealthCheckInterval < 10*time.Millisecond || o.Loxilb.HealthCheckInterval > time.Minute {
		return fmt.Errorf("loxilb.health_check_interval must be in [10ms, 1m], got %s", o.Loxilb.HealthCheckInterval)
	}

	// Thresholds.HealthScoreMin: [0.0, 1.0] (probability-shaped cutoff)
	if o.Thresholds.HealthScoreMin < 0.0 || o.Thresholds.HealthScoreMin > 1.0 {
		return fmt.Errorf("thresholds.health_score_min must be in [0.0, 1.0], got %f", o.Thresholds.HealthScoreMin)
	}

	// Thresholds.MCPAnalysisMemoryMB: >= 0
	if o.Thresholds.MCPAnalysisMemoryMB < 0 {
		return fmt.Errorf("thresholds.mcp_analysis_memory_mb must be >= 0, got %d", o.Thresholds.MCPAnalysisMemoryMB)
	}

	if len(o.GPUIDs) == 0 {
		return fmt.Errorf("gpu_ids cannot be empty")
	}

	// Validate probe strategy
	validStrategies := map[string]bool{
		"auto":        true,
		"kprobe-only": true,
		"uprobe-only": true,
	}
	if !validStrategies[o.ProbeStrategy] {
		return fmt.Errorf("probe_strategy must be one of: auto, kprobe-only, uprobe-only")
	}

	// Validate trace level
	validTraceLevels := map[string]bool{
		"error": true,
		"warn":  true,
		"info":  true,
		"debug": true,
	}
	if !validTraceLevels[o.TraceLevel] {
		return fmt.Errorf("trace_level must be one of: error, warn, info, debug")
	}

	// Validate log_format (D-03 enum gate). Empty string is tolerated and
	// normalized to the default "text" to keep legacy configs booting.
	if o.LogFormat == "" {
		o.LogFormat = "text"
	}
	switch strings.ToLower(o.LogFormat) {
	case "text", "json":
		// valid
	default:
		return fmt.Errorf("invalid log_format %q: must be \"text\" or \"json\"", o.LogFormat)
	}

	// Validate probe categories
	if o.EnableCommonProbe && len(o.ProbeCategories) > 0 {
		validCategories := map[string]bool{
			"network":   true,
			"scheduler": true,
			"memory":    true,
			"thermal":   true,
			"all":       true,
		}
		for _, cat := range o.ProbeCategories {
			if !validCategories[cat] {
				return fmt.Errorf("invalid probe category '%s': must be one of network, scheduler, memory, thermal, all", cat)
			}
		}
	}

	return nil
}
