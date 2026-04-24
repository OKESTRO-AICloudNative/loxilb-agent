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
	ProbeStrategy string `yaml:"probe_strategy"` // auto, kprobe-only, uprobe-only, hybrid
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
}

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
			Enabled:    false,
			Kubeconfig: "/etc/kubernetes/admin.conf",
		},

		Loxilb: LoxilbConfig{
			GRPCEndpoint:        "loxilb.kube-system.svc.cluster.local:50051",
			HealthCheckInterval: 100 * time.Millisecond,
			Enabled:             true,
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

	// Validate configuration
	return o.Validate()
}

// Validate checks configuration for consistency
func (o *Options) Validate() error {
	if o.MetricsInterval <= 0 {
		return fmt.Errorf("metrics_interval must be positive")
	}

	if o.EBPF.MapSizeProcStats <= 0 {
		return fmt.Errorf("ebpf.map_size_proc_stats must be positive")
	}

	if o.EBPF.RingbufSizeMB <= 0 {
		return fmt.Errorf("ebpf.ringbuf_size_mb must be positive")
	}

	if o.EBPF.SamplingRate <= 0 || o.EBPF.SamplingRate > 1.0 {
		return fmt.Errorf("ebpf.sampling_rate must be between 0.0 and 1.0")
	}

	if len(o.GPUIDs) == 0 {
		return fmt.Errorf("gpu_ids cannot be empty")
	}

	// Validate probe strategy
	validStrategies := map[string]bool{
		"auto":        true,
		"kprobe-only": true,
		"uprobe-only": true,
		"hybrid":      true,
	}
	if !validStrategies[o.ProbeStrategy] {
		return fmt.Errorf("probe_strategy must be one of: auto, kprobe-only, uprobe-only, hybrid")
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
