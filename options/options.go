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
	"reflect"
	"time"

	"gopkg.in/yaml.v3"
)

// Options holds all configuration for the GPU agent
type Options struct {
	// CLI options
	ConfigFile      string        `yaml:"-"`
	LogLevel        string        `yaml:"log_level"`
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
	EnableVLLMPhaseTracing bool `yaml:"enable_vllm_phase_tracing"` // Enable vLLM phase detection
	EnableVLLMMonitoring   bool `yaml:"enable_vllm_monitoring"`    // Enable full vLLM production monitoring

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
	}
}

// LoadConfig loads configuration from file, with CLI overrides
func (o *Options) LoadConfig() error {
	// Save command-line flags before loading defaults
	cmdLineCUDALibPaths := o.CUDALibPaths
	cmdLineLogLevel := o.LogLevel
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
	cmdLineEnableVLLMPhaseTracing := o.EnableVLLMPhaseTracing
	cmdLineEnableVLLMMonitoring := o.EnableVLLMMonitoring

	// Start with defaults
	defaults := DefaultOptions()
	*o = *defaults

	// Restore command-line flags (they take precedence over defaults)
	if len(cmdLineCUDALibPaths) > 0 {
		o.CUDALibPaths = cmdLineCUDALibPaths
	}
	if cmdLineLogLevel != "info" { // "info" is the default
		o.LogLevel = cmdLineLogLevel
	}
	if !reflect.DeepEqual(cmdLineGPUIDs, []string{"all"}) { // Check if not default
		o.GPUIDs = cmdLineGPUIDs
	}
	if cmdLineMetricsInterval != 5*time.Second {
		o.MetricsInterval = cmdLineMetricsInterval
	}
	if cmdLinePrometheusAddr != ":9090" {
		o.PrometheusAddr = cmdLinePrometheusAddr
	}
	if cmdLineGRPCAddr != ":50051" {
		o.GRPCAddr = cmdLineGRPCAddr
	}
	o.TestMode = cmdLineTestMode
	o.DevMode = cmdLineDevMode
	if cmdLineProbeStrategy != "auto" {
		o.ProbeStrategy = cmdLineProbeStrategy
	}
	o.HealthCheck = cmdLineHealthCheck
	if cmdLineTraceLevel != "warn" {
		o.TraceLevel = cmdLineTraceLevel
	}
	o.ConfigFile = cmdLineConfigFile
	o.EnableVLLMHelloTracing = cmdLineEnableVLLMHelloTracing
	o.EnableVLLMPhaseTracing = cmdLineEnableVLLMPhaseTracing
	o.EnableVLLMMonitoring = cmdLineEnableVLLMMonitoring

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

			// Re-apply command-line flags after loading config (command-line takes highest precedence)
			if len(cmdLineCUDALibPaths) > 0 {
				o.CUDALibPaths = cmdLineCUDALibPaths
			}
			if cmdLineLogLevel != "info" {
				o.LogLevel = cmdLineLogLevel
			}
			if !reflect.DeepEqual(cmdLineGPUIDs, []string{"all"}) {
				o.GPUIDs = cmdLineGPUIDs
			}
			if cmdLineMetricsInterval != 5*time.Second {
				o.MetricsInterval = cmdLineMetricsInterval
			}
			if cmdLinePrometheusAddr != ":9090" {
				o.PrometheusAddr = cmdLinePrometheusAddr
			}
			if cmdLineGRPCAddr != ":50051" {
				o.GRPCAddr = cmdLineGRPCAddr
			}
			o.TestMode = cmdLineTestMode
			o.DevMode = cmdLineDevMode
			if cmdLineProbeStrategy != "auto" {
				o.ProbeStrategy = cmdLineProbeStrategy
			}
			o.HealthCheck = cmdLineHealthCheck
			if cmdLineTraceLevel != "warn" {
				o.TraceLevel = cmdLineTraceLevel
			}
		}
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

	return nil
}
