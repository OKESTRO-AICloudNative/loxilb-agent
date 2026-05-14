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
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/loxilb-io/loxilb-ebpf-agent/options"
	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/drivers"
	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/drivers/nvidia"
	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/gpumon"
	mcpserver "github.com/loxilb-io/loxilb-ebpf-agent/pkg/mcp"
	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/probes"
	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/probes/memory"
	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/probes/scheduler"
	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/probes/thermal"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"golang.org/x/sync/errgroup"
)

var BuildInfo string

// PROD-03 D-10 ldflags targets. Build with:
//
//	go build -ldflags "-X main.version=v1.0.0 -X main.commit=abcdef0"
//
// commit defaults to runtime/debug.ReadBuildInfo() vcs.revision when empty
// (Go 1.18+ module-mode auto-injection — see pkg/gpumon/self_metrics.go's
// registerBuildInfo). Declared as two single-line vars (rather than a grouped
// var block) so the plan's done-criterion grep `^var (version|commit) =`
// matches both lines exactly.
var version = "(devel)"
var commit = ""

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
	rootCmd.PersistentFlags().StringVar(&opts.LogFormat, "log-format", "text", "Log handler format (text, json)")
	rootCmd.PersistentFlags().StringVar(&opts.InstanceID, "instance-id", "", "Node instance identifier (auto-detected if not specified)")
	rootCmd.PersistentFlags().StringSliceVar(&opts.GPUIDs, "gpu-ids", []string{"all"}, "GPU IDs to monitor (comma-separated or 'all')")
	rootCmd.PersistentFlags().DurationVar(&opts.MetricsInterval, "metrics-interval", 5*time.Second, "Metrics collection interval")
	rootCmd.PersistentFlags().StringVar(&opts.PrometheusAddr, "prometheus-addr", ":9090", "Prometheus metrics server address")
	rootCmd.PersistentFlags().StringVar(&opts.GRPCAddr, "grpc-addr", ":50051", "gRPC API server address")
	// Phase 5 CONF-03: loxilb load balancer gRPC endpoint operator override.
	// Pairs with the LOXILB_AGENT_LOXILB_GRPC_ENDPOINT env var read in
	// LoadConfigWithOverrides; precedence is CLI > env > YAML > default.
	rootCmd.PersistentFlags().StringVar(&opts.Loxilb.GRPCEndpoint, "loxilb-grpc-endpoint", "loxilb.kube-system.svc.cluster.local:50051", "loxilb load balancer gRPC endpoint (host:port)")
	rootCmd.PersistentFlags().BoolVar(&opts.TestMode, "test-mode", false, "Run in test mode (collect but don't send to loxilb)")
	rootCmd.PersistentFlags().BoolVar(&opts.DevMode, "dev-mode", false, "Enable development mode features")

	// CUDA configuration
	rootCmd.PersistentFlags().StringSliceVar(&opts.CUDALibPaths, "cuda-lib-paths", []string{}, "Additional CUDA library paths (e.g., PyTorch bundled libcudart.so)")

	// vLLM monitoring flags
	rootCmd.PersistentFlags().BoolVar(&opts.EnableVLLMHelloTracing, "enable-vllm-hello-tracing", false, "Enable vLLM hello world marker tracing (verification)")
	rootCmd.PersistentFlags().BoolVar(&opts.EnableVLLMMonitoring, "enable-vllm-monitoring", false, "Enable full vLLM production monitoring (20+ markers)")

	// Common Probe (Tier 1) monitoring flags
	rootCmd.PersistentFlags().BoolVar(&opts.EnableCommonProbe, "enable-common-probe", false, "Enable Tier 1 Common Probe monitoring (framework-agnostic)")
	rootCmd.PersistentFlags().StringSliceVar(&opts.ProbeCategories, "probe-categories", []string{"network"}, "Probe categories: network, scheduler, memory, thermal (comma-separated)")

	// Production monitoring flags
	rootCmd.PersistentFlags().StringVar(&opts.ProbeStrategy, "probe-strategy", "auto", "eBPF probe strategy (auto, kprobe-only, uprobe-only)")
	rootCmd.PersistentFlags().BoolVar(&opts.HealthCheck, "health-check", true, "Enable probe health monitoring")
	rootCmd.PersistentFlags().StringVar(&opts.TraceLevel, "trace-level", "warn", "eBPF trace level (error, warn, info, debug)")

	// MCP server flags
	rootCmd.PersistentFlags().BoolVar(&opts.EnableMCPServer, "enable-mcp-server", false, "Enable MCP (Model Context Protocol) server")
	rootCmd.PersistentFlags().StringVar(&opts.MCPAddr, "mcp-addr", ":8888", "MCP server bind address")
	rootCmd.PersistentFlags().StringVar(&opts.MCPPrometheusURL, "mcp-prometheus-url", "http://localhost:9090", "Prometheus URL for MCP server queries")
	rootCmd.PersistentFlags().StringVar(&opts.MCPTransport, "mcp-transport", "http", "MCP transport type (http or stdio)")

	// Phase 7 PLUG-03 D-08 — per-plugin enable flags. Drivers default true
	// (NVIDIA always-on); probes default false (preserves --enable-common-probe
	// opt-in). CLI > env > YAML > default precedence (Phase 5 CONF-03 D-13).
	// --probes-network-enabled is NOT added in Phase 7 — the network probe
	// relocation is deferred to Phase 7.x.
	rootCmd.PersistentFlags().BoolVar(&opts.Drivers.NVIDIA.Enabled, "drivers-nvidia-enabled", true, "Enable NVIDIA driver plugin (default true)")
	rootCmd.PersistentFlags().BoolVar(&opts.Probes.Scheduler.Enabled, "probes-scheduler-enabled", false, "Enable scheduler probe plugin (MON-01)")
	rootCmd.PersistentFlags().BoolVar(&opts.Probes.Memory.Enabled, "probes-memory-enabled", false, "Enable memory-pressure probe plugin (MON-02)")
	rootCmd.PersistentFlags().BoolVar(&opts.Probes.Thermal.Enabled, "probes-thermal-enabled", false, "Enable thermal-pressure probe plugin (MON-03)")

	if err := rootCmd.Execute(); err != nil {
		slog.Error("rootCmd execute failed", "error", err.Error())
		os.Exit(1)
	}
}

func runAgent(opts *options.Options, cmd *cobra.Command) error {
	// PROD-03 D-10: capture start time before any heavy init so the
	// loxilb_agent_uptime_seconds gauge reflects the full lifetime of the
	// process, including config loading and instance-ID detection. Passed
	// to gpumon.SetBuildInfo below so registerUptime sees a stable origin.
	startTime := time.Now()

	// Collect which flags were explicitly set by user
	cliOverrides := make(map[string]bool)
	cmd.Flags().Visit(func(f *pflag.Flag) {
		cliOverrides[f.Name] = true
	})

	// Set up logging — Phase 3 DEP-02 D-08: the legacy SetLevel + SetFormatter
	// block (using the prior third-party structured logger) is removed. The
	// Phase 2 D-05 slog handler install below (after LoadConfigWithOverrides)
	// is the sole logger init site and reads opts.LogLevel + opts.LogFormat to
	// configure level + format. Early log lines here use the default slog
	// handler (text, INFO) until the install runs.

	// Debug: log CUDA lib paths from command line (filtered at default INFO).
	slog.Debug("command-line CUDA lib paths parsed",
		"cuda_lib_paths", opts.CUDALibPaths,
		"count", len(opts.CUDALibPaths))

	slog.Info("starting loxilb eBPF GPU agent", "version", BuildInfo)

	// Load configuration with CLI overrides
	if err := opts.LoadConfigWithOverrides(cliOverrides); err != nil {
		return fmt.Errorf("failed to load config: %v", err)
	}

	// Install slog default handler from config (BUG-06 D-03 + D-05).
	// Level: parsed from opts.LogLevel ("debug"/"info"/"warn"/"error").
	// Format: opts.LogFormat ("text" default, "json" for structured ops output).
	// Single install site per D-05; must run BEFORE detectInstanceID so BUG-03's
	// slog.Warn has a live sink. Phase 5 Plan 07 (CONF-06) extracted this into
	// installSlogHandler so the SIGHUP reload path reuses the same install.
	installSlogHandler(opts)

	// Phase 5 CONF-05 (D-11) — single canonical install + banner emit site.
	// The first call publishes the validated *Options as the live snapshot
	// read by options.Cfg() consumers (health_score / nvml / grpc / mcp
	// analysis); Plan 03's bootstrap call in pkg/gpumon/monitor.go was
	// removed in Plan 06 so this is the ONLY install site (D-11
	// single-install discipline, BUG-06 D-05 lineage).
	//
	// The second call emits the startup banner exactly once, AFTER
	// slog.SetDefault so the operator's configured handler/level/format
	// applies (CONTEXT.md "Known Landmines" #4). Plan 07 SIGHUP re-emits.
	options.SetLive(opts)
	opts.LogEffectiveConfig(slog.Default())

	// Auto-detect instance ID if not specified
	if opts.InstanceID == "" {
		opts.InstanceID = detectInstanceID()
		slog.Info("auto-detected instance identifier", "instance_id", opts.InstanceID)
	} else {
		slog.Info("using specified instance identifier", "instance_id", opts.InstanceID)
	}

	// Create GPU monitor
	monitor, err := gpumon.NewGPUMonitor(opts)
	if err != nil {
		return fmt.Errorf("failed to create GPU monitor: %v", err)
	}
	defer monitor.Close()

	// Set up graceful shutdown — Phase 3 DEP-03 (D-10/D-11/D-12).
	// errgroup.WithContext coordinates the long-lived workers; gctx fires on
	// signal cancel OR on first worker error. Bounded by a 10s shutdown
	// timeout (D-11) built from context.Background() so the timer has meaning
	// even after parent ctx is already cancelled (RESEARCH.md Pattern 2 #4).
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigCh := make(chan os.Signal, 1)
	// CONF-06: SIGHUP added so the SIGHUP-loop case in the first select
	// below can re-read the config file without taking down the agent.
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)

	// CONF-06: register lifecycle-coordinated reload sinks. The SIGHUP
	// handler calls these via options/reload.go so log-handler / interval
	// changes apply live. Registration runs AFTER NewGPUMonitor so monitor
	// is non-nil when hooks are invoked; before workers start so hooks are
	// available the moment the first SIGHUP could arrive.
	options.SetReloadHooks(options.RuntimeHooks{
		SetSlogHandler:         installSlogHandler,
		SetMetricsInterval:     monitor.SetMetricsInterval,
		SetNVMLPollingInterval: monitor.SetNVMLPollingInterval,
	})

	// PROD-02 D-02: lame-duck flag — flipped to true in the SIGTERM/SIGINT
	// case below, BEFORE cancel(), so /readyz returns 503 in time for the K8s
	// endpoints controller to deregister the pod (Pitfall 1 / D-02 ordering).
	// Wired into the monitor BEFORE workers start so the readiness handler
	// observes the lame-duck flip via monitor.ShuttingDownFlag().
	var shuttingDown atomic.Bool
	monitor.SetShuttingDown(&shuttingDown)

	// PROD-03 D-10 / D-11: hand the ldflags-injected build metadata + the
	// process start time to the gpumon package so registerBuildInfo /
	// registerUptime / registerErrorsTotal can run with real values when
	// NewPrometheusExporterReal's sync.Once gate fires. Called BEFORE workers
	// start so the first scrape of /metrics already carries the correct
	// build_info gauge and a non-zero uptime.
	gpumon.SetBuildInfo(version, commit, startTime)

	// Phase 7 PLUG-03 D-05: explicit driver + probe registration.
	// Errors surface at startup (return value, not panic) so the operator
	// sees a misconfigured plugin immediately.
	//
	// Plan 07-03 ships the registry instantiation + main.go wiring;
	// Plan 07-05 (PLUG-05 Plan A) lands the first concrete constructor —
	// drivers.Register("nvidia", nvidia.New(opts)). Probe constructors
	// (scheduler/memory/thermal) follow in Plans 07-09/10/11.
	driversReg := drivers.NewRegistry()
	probesReg := probes.NewRegistry()

	// Phase 7 PLUG-05 D-05: register the NVIDIA driver. Concrete
	// constructor landed in Plan 07-05; pkg/drivers/nvidia.New(opts)
	// wraps the relocated NVML monitor and implements DeviceDriver +
	// DeviceThermals + DeviceECC + DeviceProcessMetrics per D-09.
	// Gated on opts.Drivers.NVIDIA.Enabled (D-08 — defaults true).
	if opts.Drivers.NVIDIA.Enabled {
		if err := driversReg.Register("nvidia", nvidia.New(opts)); err != nil {
			return fmt.Errorf("register nvidia driver: %w", err)
		}
	}
	// Phase 7 MON-01 D-03: register the scheduler probe. The concrete
	// ProbeProvider lives in pkg/probes/scheduler — a self-contained
	// package that owns its scheduler.bpf.c + attach logic + bounded-
	// cardinality Prometheus collectors. Gated on
	// opts.Probes.Scheduler.Enabled (D-08 — defaults false, opt-in).
	if opts.Probes.Scheduler.Enabled {
		if err := probesReg.Register("scheduler", scheduler.New(scheduler.Options{})); err != nil {
			return fmt.Errorf("register scheduler probe: %w", err)
		}
	}
	// Phase 7 MON-02 D-03: register the memory-pressure probe. The
	// concrete ProbeProvider lives in pkg/probes/memory — a self-
	// contained package that owns its memory.bpf.c + attach logic +
	// bounded-cardinality Prometheus collectors. Gated on
	// opts.Probes.Memory.Enabled (D-08 — defaults false, opt-in).
	if opts.Probes.Memory.Enabled {
		if err := probesReg.Register("memory", memory.New(memory.Options{})); err != nil {
			return fmt.Errorf("register memory probe: %w", err)
		}
	}
	// Phase 7 MON-03 D-03: register the thermal-pressure probe. The
	// concrete ProbeProvider lives in pkg/probes/thermal — a self-
	// contained package that owns its thermal.bpf.c + attach logic +
	// bounded-cardinality Prometheus collectors. Gated on
	// opts.Probes.Thermal.Enabled (D-08 — defaults false, opt-in).
	if opts.Probes.Thermal.Enabled {
		if err := probesReg.Register("thermal", thermal.New(thermal.Options{})); err != nil {
			return fmt.Errorf("register thermal probe: %w", err)
		}
	}

	// Phase 7 PLUG-04 D-06: hand registries to orchestrator. The
	// orchestrator's Start path invokes
	// driversReg.InitializeAll(ctx, gpumon.MakePluginErrorRecorder(), exporter)
	// (revision iter-2 Option A — pkg/drivers does NOT import pkg/gpumon).
	monitor.UseDriversRegistry(driversReg)
	monitor.UseProbesRegistry(probesReg)

	// Phase 7 PLUG-05 Plan B (D-04 / D-13): inject the NVIDIA kernel-uprobe
	// (CUDA-uprobe) monitor into the orchestrator. Its implementation
	// relocated to pkg/drivers/nvidia/ in Plan 07-06; pkg/gpumon cannot
	// import that package (circular import), so the orchestrator consumes
	// the concrete *nvidia.ebpfMonitorImpl through its local
	// ebpfKernelMonitor structural interface. nvidia.New(opts) (above)
	// already built the monitor as part of the NVIDIADriver; reach it via
	// the driver's EBPFMonitor() accessor when the NVIDIA driver is
	// registered+enabled. When NVIDIA is disabled the orchestrator runs
	// with g.ebpfMon == nil — degrade-and-continue, no kernel-uprobe metrics.
	if drv, ok := driversReg.Get("nvidia"); ok {
		if nvDrv, ok := drv.(*nvidia.NVIDIADriver); ok {
			monitor.UseEBPFMonitor(nvDrv.EBPFMonitor())
			// Phase 7 PLUG-05 Plan C (D-04 / D-13): inject the NVIDIA-internal
			// auxiliary monitors (vLLM marker/hello + common-probe) into the
			// orchestrator. The 7 wrapper files relocated to
			// pkg/drivers/nvidia/ in Plan 07-07; pkg/gpumon cannot import that
			// package (circular import), so the orchestrator consumes the
			// concrete *nvidia.VLLMCommonMonitors through its local auxMonitors
			// structural interface. nvidia.New(opts) (above) already built the
			// aggregate as part of the NVIDIADriver (gated internally on
			// opts.EnableVLLM* / opts.EnableCommonProbe); reach it via the
			// driver's AuxMonitors() accessor. When NVIDIA is disabled the
			// orchestrator runs with g.auxMon == nil — degrade-and-continue, no
			// vLLM / common-probe monitoring.
			monitor.UseAuxMonitors(nvDrv.AuxMonitors())
		}
	}

	// Phase 7 PLUG-04 D-07 / Landmine 8: pre-create the agent_plugin_health
	// gauge label tuples AFTER the registries are populated and BEFORE the
	// first /metrics scrape. monitor.Start re-applies this idempotently once
	// the exporter is up; doing it here too closes the timing window for an
	// early scrape. GetExporter returns nil for a mock exporter (skip then).
	if exporter := monitor.GetExporter(); exporter != nil {
		exporter.ApplyPluginHealth(driversReg.Names(), probesReg.Names())
	}

	eg, gctx := errgroup.WithContext(ctx)

	// PROD-01 D-14: propagate the parent errgroup into GPUMonitor so the
	// inner gRPC server + Prometheus exporter goroutines (Serve /
	// ListenAndServe + ctx-watchers) join via eg.Go and surface errors
	// through eg.Wait() at line 308. Wired BEFORE the monitor.Start
	// worker so the propagation chain is in place by the time inner
	// server Start methods are invoked. (D-23 backward compat preserved
	// inside each inner server's Start fallback path.)
	monitor.UseErrgroup(eg)

	// Pre-create the MCP server (if enabled) before spawning workers so
	// errgroup.Go closures capture the final mcpSrv handle. The MCP server
	// is the only conditional top-level coordinated entity in main.go; gRPC,
	// Prometheus, and CommonMonitor are managed transitively by GPUMonitor.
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

		var mcpErr error
		mcpSrv, mcpErr = mcpserver.NewMCPServer(mcpCfg)
		if mcpErr != nil {
			return fmt.Errorf("failed to create MCP server: %v", mcpErr)
		}
	}

	// Top-level worker 1: GPU monitor. monitor.Start(gctx) is non-blocking —
	// it brings up gRPC (:50051), Prometheus exporter (:9090), and the
	// CommonMonitor transitively. The worker then blocks on gctx.Done() and
	// drives monitor.Close() on shutdown. Close() is idempotent, so the
	// `defer monitor.Close()` above acts as a safety net only.
	eg.Go(func() error {
		if err := monitor.Start(gctx); err != nil {
			return fmt.Errorf("gpu monitor: %w", err)
		}
		<-gctx.Done()
		if err := monitor.Close(); err != nil {
			return fmt.Errorf("gpu monitor close: %w", err)
		}
		return nil
	})

	// Top-level worker 2 (conditional): MCP server. Per ISSUE-001, this is
	// the ONLY other top-level coordinated entity — gRPC, Prometheus, and
	// CommonMonitor are NOT separate errgroup workers here.
	if mcpSrv != nil {
		eg.Go(func() error {
			if err := mcpSrv.Start(gctx); err != nil {
				if errors.Is(err, context.Canceled) {
					return nil // D-12
				}
				return fmt.Errorf("mcp server: %w", err)
			}
			slog.Info("MCP server started", "addr", opts.MCPAddr)
			<-gctx.Done()
			mcpSrv.Stop()
			return nil
		})
	}

	slog.Info("GPU agent started successfully")

	// First select: signal OR first-error. Two-select discipline per
	// RESEARCH.md Pattern 2 — a single fused select would conflate signal
	// handling with worker error propagation.
	//
	// CONF-06 SIGHUP loop (D-17 two-select discipline preserved): SIGHUP
	// triggers a config reload and continues the loop; SIGINT/SIGTERM and
	// worker errors break out and fall through to the bounded shutdown
	// wait below. The second select stays UNTOUCHED.
sigLoop:
	for {
		select {
		case sig := <-sigCh:
			if sig == syscall.SIGHUP {
				slog.Info("SIGHUP received — reloading config",
					"config_file", opts.ConfigFile)
				if err := opts.Reload(opts.ConfigFile, slog.Default()); err != nil {
					// Reload already structured-logged the error; the
					// SIGHUP loop continues so the agent stays alive on
					// a bad reload.
					_ = err
				}
				continue
			}
			slog.Info("shutdown signal received", "signal", sig.String())
			shuttingDown.Store(true) // PROD-02 D-02: must precede cancel() — Pitfall 1
			cancel()
			break sigLoop
		case <-gctx.Done():
			slog.Warn("worker error triggered shutdown")
			break sigLoop
		}
	}

	// Bounded shutdown wait. shutdownCtx is built from context.Background()
	// (NOT the cancelled ctx) so the 10s timer actually has meaning per
	// RESEARCH.md Pattern 2 §critical-mapping #4.
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()

	done := make(chan error, 1)
	go func() { done <- eg.Wait() }()

	select {
	case err := <-done:
		if err != nil && !errors.Is(err, context.Canceled) {
			slog.Warn("agent stopped with error", "error", err.Error())
		}
	case <-shutdownCtx.Done():
		slog.Warn("agent shutdown exceeded 10s timeout — forcing exit")
	}

	slog.Info("agent stopped")
	return nil
}

// installSlogHandler builds and installs the slog default handler from
// opts.LogLevel + opts.LogFormat. Called from runAgent at startup AND from
// the CONF-06 SIGHUP reload path (via options.SetReloadHooks) so log
// level/format changes apply live without restart. Single-install
// discipline (BUG-06 D-05) preserved: every slog handler install routes
// through this helper.
func installSlogHandler(opts *options.Options) {
	slogLevel := parseSlogLevel(opts.LogLevel)
	handlerOpts := &slog.HandlerOptions{Level: slogLevel}
	var slogHandler slog.Handler
	switch strings.ToLower(opts.LogFormat) {
	case "json":
		slogHandler = slog.NewJSONHandler(os.Stderr, handlerOpts)
	default:
		slogHandler = slog.NewTextHandler(os.Stderr, handlerOpts)
	}
	slog.SetDefault(slog.New(slogHandler))
}

// parseSlogLevel maps the opts.LogLevel string to a slog.Level. Unrecognized
// values fall back to Info so startup never panics on a typo in config.
func parseSlogLevel(s string) slog.Level {
	switch strings.ToLower(s) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

// detectInstanceID attempts to determine a unique instance identifier for this node
// Priority: detectLocalIP (iface enumeration then DNS-dial fallback) > Hostname > "localhost"
func detectInstanceID() string {
	ip, _ := detectLocalIP(net.Interfaces, ifaceAddrs, dialUDPGoogle)
	if ip != nil {
		return ip.String()
	}

	// Fallback to hostname
	if hostname, err := os.Hostname(); err == nil {
		return hostname
	}

	// Ultimate fallback
	return "localhost"
}

// ifaceLister abstracts net.Interfaces so tests can inject fake interfaces.
type ifaceLister func() ([]net.Interface, error)

// addrsLister abstracts net.Interface.Addrs() (a method, not a field) so
// tests can pair each synthetic net.Interface with a deterministic address
// list without touching the kernel networking stack.
type addrsLister func(iface net.Interface) ([]net.Addr, error)

// udpDialer abstracts the "dial a UDP address, observe local IP" trick so
// tests can inject a deterministic response (and avoid hitting 8.8.8.8 in CI).
type udpDialer func() (net.IP, error)

// detectLocalIP returns the local IPv4 using two best-effort strategies.
// Strategy 1 (air-gap-safe): enumerate non-loopback, up, non-bridge interfaces
// and return the first IPv4 address found (D-06). Iteration order is the
// kernel's net.Interfaces() order — deterministic per boot (D-07).
// Strategy 2 (fallback): dial a UDP socket to a public DNS and read the
// local address the kernel chose.
// Both fail: emit slog.Warn and return (nil, nil) — agent still boots (D-08).
// Parameter injection per D-09 keeps tests hermetic; addrsOf is separated
// from lister because net.Interface.Addrs() is a method on the struct and
// cannot be pre-populated in a test fixture.
func detectLocalIP(lister ifaceLister, addrsOf addrsLister, dialer udpDialer) (net.IP, error) {
	if ifaces, err := lister(); err == nil {
		for _, iface := range ifaces {
			if iface.Flags&net.FlagLoopback != 0 {
				continue
			}
			if iface.Flags&net.FlagUp == 0 {
				continue
			}
			// Skip bridge-like names by prefix (D-06 seed list). Operators
			// who need a specific interface can override in Phase 5 CONF-02.
			if strings.HasPrefix(iface.Name, "docker") ||
				strings.HasPrefix(iface.Name, "veth") ||
				strings.HasPrefix(iface.Name, "br-") {
				continue
			}
			addrs, _ := addrsOf(iface)
			for _, a := range addrs {
				if ipnet, ok := a.(*net.IPNet); ok &&
					!ipnet.IP.IsLoopback() &&
					ipnet.IP.To4() != nil {
					return ipnet.IP, nil
				}
			}
		}
	}
	if ip, err := dialer(); err == nil && ip != nil {
		return ip, nil
	}
	slog.Warn("local IP unresolved — some metrics and endpoint-reporting will be unlabeled")
	return nil, nil
}

// ifaceAddrs is the production addrsLister — thin wrapper over the
// net.Interface.Addrs() method so detectLocalIP can accept it as a value.
func ifaceAddrs(iface net.Interface) ([]net.Addr, error) {
	return iface.Addrs()
}

// dialUDPGoogle is the production udpDialer — dials Google DNS and reads
// the local address the kernel chose. Used when interface enumeration yields
// nothing. No data is sent; the UDP socket is closed immediately.
func dialUDPGoogle() (net.IP, error) {
	conn, err := net.Dial("udp", "8.8.8.8:80")
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	return conn.LocalAddr().(*net.UDPAddr).IP, nil
}
