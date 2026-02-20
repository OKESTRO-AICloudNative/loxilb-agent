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

package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/loxilb-io/loxilb-ebpf-agent/options"
	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/gpumon"
	mcpserver "github.com/loxilb-io/loxilb-ebpf-agent/pkg/mcp"
	"github.com/sirupsen/logrus"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

var BuildInfo string

func main() {
	var opts options.Options

	rootCmd := &cobra.Command{
		Use:   "loxilb-agent",
		Short: "loxilb GPU-aware observability agent",
		Long: `GPU-aware observability agent for loxilb load balancer.
Provides real-time GPU resource monitoring and intelligent endpoint health management.`,
		Version: BuildInfo,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runAgent(&opts, cmd)
		},
	}

	// Add command-line flags
	rootCmd.PersistentFlags().StringVarP(&opts.ConfigFile, "config", "c", "/etc/loxilb-agent/config.yaml", "Config file path")
	rootCmd.PersistentFlags().StringVar(&opts.LogLevel, "log-level", "info", "Log level (debug, info, warn, error)")
	rootCmd.PersistentFlags().StringVar(&opts.InstanceID, "instance-id", "", "Node instance identifier (auto-detected if not specified)")
	rootCmd.PersistentFlags().StringSliceVar(&opts.GPUIDs, "gpu-ids", []string{"all"}, "GPU IDs to monitor (comma-separated or 'all')")
	rootCmd.PersistentFlags().DurationVar(&opts.MetricsInterval, "metrics-interval", 5*time.Second, "Metrics collection interval")
	rootCmd.PersistentFlags().StringVar(&opts.PrometheusAddr, "prometheus-addr", ":9090", "Prometheus metrics server address")
	rootCmd.PersistentFlags().StringVar(&opts.GRPCAddr, "grpc-addr", ":50051", "gRPC API server address")
	rootCmd.PersistentFlags().BoolVar(&opts.TestMode, "test-mode", false, "Run in test mode (collect but don't send to loxilb)")
	rootCmd.PersistentFlags().BoolVar(&opts.DevMode, "dev-mode", false, "Enable development mode features")

	// CUDA configuration
	rootCmd.PersistentFlags().StringSliceVar(&opts.CUDALibPaths, "cuda-lib-paths", []string{}, "Additional CUDA library paths (e.g., PyTorch bundled libcudart.so)")

	// vLLM monitoring flags
	rootCmd.PersistentFlags().BoolVar(&opts.EnableVLLMHelloTracing, "enable-vllm-hello-tracing", false, "Enable vLLM hello world marker tracing (verification)")
	rootCmd.PersistentFlags().BoolVar(&opts.EnableVLLMPhaseTracing, "enable-vllm-phase-tracing", false, "Enable vLLM prefill/decode phase detection")
	rootCmd.PersistentFlags().BoolVar(&opts.EnableVLLMMonitoring, "enable-vllm-monitoring", false, "Enable full vLLM production monitoring (20+ markers)")

	// Common Probe (Tier 1) monitoring flags
	rootCmd.PersistentFlags().BoolVar(&opts.EnableCommonProbe, "enable-common-probe", false, "Enable Tier 1 Common Probe monitoring (framework-agnostic)")
	rootCmd.PersistentFlags().StringSliceVar(&opts.ProbeCategories, "probe-categories", []string{"network"}, "Probe categories: network, scheduler, memory, thermal (comma-separated)")

	// Production monitoring flags
	rootCmd.PersistentFlags().StringVar(&opts.ProbeStrategy, "probe-strategy", "auto", "eBPF probe strategy (auto, kprobe-only, uprobe-only, hybrid)")
	rootCmd.PersistentFlags().BoolVar(&opts.HealthCheck, "health-check", true, "Enable probe health monitoring")
	rootCmd.PersistentFlags().StringVar(&opts.TraceLevel, "trace-level", "warn", "eBPF trace level (error, warn, info, debug)")

	// MCP server flags
	rootCmd.PersistentFlags().BoolVar(&opts.EnableMCPServer, "enable-mcp-server", false, "Enable MCP (Model Context Protocol) server")
	rootCmd.PersistentFlags().StringVar(&opts.MCPAddr, "mcp-addr", ":8888", "MCP server bind address")
	rootCmd.PersistentFlags().StringVar(&opts.MCPPrometheusURL, "mcp-prometheus-url", "http://localhost:9090", "Prometheus URL for MCP server queries")
	rootCmd.PersistentFlags().StringVar(&opts.MCPTransport, "mcp-transport", "http", "MCP transport type (http or stdio)")

	if err := rootCmd.Execute(); err != nil {
		logrus.Fatal(err)
	}
}

func runAgent(opts *options.Options, cmd *cobra.Command) error {
	// Collect which flags were explicitly set by user
	cliOverrides := make(map[string]bool)
	cmd.Flags().Visit(func(f *pflag.Flag) {
		cliOverrides[f.Name] = true
	})

	// Set up logging
	logLevel, err := logrus.ParseLevel(opts.LogLevel)
	if err != nil {
		return fmt.Errorf("invalid log level: %v", err)
	}
	logrus.SetLevel(logLevel)

	if opts.DevMode {
		logrus.SetFormatter(&logrus.TextFormatter{
			FullTimestamp: true,
			ForceColors:   true,
		})
	}

	// Debug: Log CUDA lib paths from command line
	logrus.WithFields(logrus.Fields{
		"cuda_lib_paths": opts.CUDALibPaths,
		"count":          len(opts.CUDALibPaths),
	}).Debug("Command-line CUDA lib paths parsed")

	logrus.WithField("version", BuildInfo).Info("Starting loxilb eBPF GPU agent")

	// Load configuration with CLI overrides
	if err := opts.LoadConfigWithOverrides(cliOverrides); err != nil {
		return fmt.Errorf("failed to load config: %v", err)
	}

	// Auto-detect instance ID if not specified
	if opts.InstanceID == "" {
		opts.InstanceID = detectInstanceID()
		logrus.WithField("instance_id", opts.InstanceID).Info("Auto-detected instance identifier")
	} else {
		logrus.WithField("instance_id", opts.InstanceID).Info("Using specified instance identifier")
	}

	// Create GPU monitor
	monitor, err := gpumon.NewGPUMonitor(opts)
	if err != nil {
		return fmt.Errorf("failed to create GPU monitor: %v", err)
	}
	defer monitor.Close()

	// Set up graceful shutdown
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	// Start monitor
	if err := monitor.Start(ctx); err != nil {
		return fmt.Errorf("failed to start monitor: %v", err)
	}

	// Start MCP server if enabled
	var mcpSrv *mcpserver.MCPServer
	if opts.EnableMCPServer {
		mcpCfg := mcpserver.DefaultMCPConfig()
		mcpCfg.Enabled = true
		mcpCfg.BindAddr = opts.MCPAddr
		mcpCfg.Transport = opts.MCPTransport
		mcpCfg.PrometheusURL = opts.MCPPrometheusURL
		// Enable Prometheus Service Discovery by default
		mcpCfg.Discovery.Method = "prometheus"
		mcpCfg.Discovery.PrometheusSD.URL = opts.MCPPrometheusURL
		mcpCfg.Discovery.PrometheusSD.JobLabel = "loxilb-agent" // Default job name

		var err error
		mcpSrv, err = mcpserver.NewMCPServer(mcpCfg)
		if err != nil {
			return fmt.Errorf("failed to create MCP server: %v", err)
		}

		if err := mcpSrv.Start(ctx); err != nil {
			return fmt.Errorf("failed to start MCP server: %v", err)
		}
		logrus.WithField("addr", opts.MCPAddr).Info("MCP server started")
	}

	logrus.Info("GPU agent started successfully")

	// Wait for shutdown signal
	<-sigCh
	logrus.Info("Shutdown signal received, stopping agent...")

	// Stop MCP server
	if mcpSrv != nil {
		mcpSrv.Stop()
	}

	// Give monitor time to clean up
	cancel()
	time.Sleep(2 * time.Second)

	logrus.Info("GPU agent stopped")
	return nil
}

// detectInstanceID attempts to determine a unique instance identifier for this node
// Priority: External IP > Internal IP > Hostname
func detectInstanceID() string {
	// Try to get external IP first (for cloud environments)
	if externalIP := getExternalIP(); externalIP != "" {
		return externalIP
	}

	// Try to get primary internal IP
	if internalIP := getInternalIP(); internalIP != "" {
		return internalIP
	}

	// Fallback to hostname
	if hostname, err := os.Hostname(); err == nil {
		return hostname
	}

	// Ultimate fallback
	return "localhost"
}

// getExternalIP attempts to get the primary outbound IP address
func getExternalIP() string {
	// Connect to a public IP to determine outbound interface
	// This doesn't actually send data, just resolves the routing
	conn, err := net.Dial("udp", "8.8.8.8:80")
	if err != nil {
		return ""
	}
	defer conn.Close()

	localAddr := conn.LocalAddr().(*net.UDPAddr)
	return localAddr.IP.String()
}

// getInternalIP gets the first non-loopback IP address
func getInternalIP() string {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return ""
	}

	for _, addr := range addrs {
		if ipnet, ok := addr.(*net.IPNet); ok && !ipnet.IP.IsLoopback() {
			if ipnet.IP.To4() != nil {
				return ipnet.IP.String()
			}
		}
	}
	return ""
}
