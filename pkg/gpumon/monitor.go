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

package gpumon

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/loxilb-io/loxilb-ebpf-agent/options"
	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/drivers"
	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/probes"
	"github.com/prometheus/client_golang/prometheus"
	"golang.org/x/sync/errgroup"
)

// nvmlPollingTuner is the optional capability a driver MAY expose to let
// the CONF-06 SIGHUP reload path retune its polling interval at runtime.
// pkg/drivers/nvidia.NVIDIADriver's internal nvmlMonitorImpl satisfies it;
// the orchestrator type-asserts rather than widening the pkg/drivers
// DeviceDriver contract (Phase 7 D-13 keeps the registry surface narrow).
type nvmlPollingTuner interface {
	SetPollingInterval(d time.Duration)
}

// ebpfKernelMonitor is the orchestrator's LOCAL structural interface for the
// NVIDIA kernel-uprobe monitor. Phase 7 PLUG-05 Plan B (D-13): the named
// EBPFMonitor interface in types.go is DELETED; the concrete *ebpfMonitorImpl
// lives in pkg/drivers/nvidia/. pkg/gpumon CANNOT import pkg/drivers/nvidia
// (circular — nvidia already imports gpumon for the shared currency types),
// so the orchestrator declares this local interface and main.go injects a
// value that satisfies it structurally via UseEBPFMonitor. Mirrors the
// nvmlPollingTuner local-interface pattern Plan 07-05 established.
type ebpfKernelMonitor interface {
	Start(ctx context.Context) error
	Stop() error
	GetProcessStats() map[uint32]*ProcessMetrics
	IsDeviceMonitoringEnabled() bool
	GetKernelMetrics() ([]GPUKernelMetric, error)
	GetCUDAUprobeStats() map[uint32]*CUDAProcessStats
}

// GPUMonitor is the main GPU monitoring component
type GPUMonitor struct {
	opts     *options.Options
	ebpfMon  ebpfKernelMonitor
	exporter PrometheusExporter
	grpcAPI  GRPCServer

	// Phase 7 PLUG-05 D-13: the nvmlMon field is DELETED. The NVML
	// monitor implementation moved to pkg/drivers/nvidia/ and the
	// orchestrator now reaches NVIDIA exclusively through the drivers
	// registry — g.driversReg.Get("nvidia") returns a
	// drivers.DeviceDriver. collectAndProcess adapts DeviceStats back
	// to the orchestrator-internal GPUMetrics currency via
	// driverStatsToGPUMetrics so the TEST-00 golden contract on
	// GetGPUMetrics() is byte-identical.

	// vLLM monitoring components
	vllmHelloMon     *VLLMHelloMonitor
	vllmMarkerMon    *VLLMMarkerMonitor
	vllmHelloMetrics *VLLMHelloMetrics

	// Common Probe (Tier 1) monitoring
	commonProbeMon *CommonProbeMonitor

	mu      sync.RWMutex
	running bool
	stopCh  chan struct{}

	// PROD-02 D-01: one-shot boot-complete flag flipped to true after the
	// first successful collectAndProcess tick. /readyz reads this via
	// ReadyFlag(); never flips back (Pitfall 6).
	monitorReady atomic.Bool
	// PROD-02 D-02: pointer to main-owned shutting-down flag set via
	// SetShuttingDown before workers start. /readyz returns 503 the moment
	// this is true (lame-duck pattern; flipped BEFORE cancel() in main.go's
	// SIGTERM case — Pitfall 1).
	shuttingDown *atomic.Bool

	// Cached metrics
	lastGPUMetrics     map[int]*GPUMetrics
	lastProcessMetrics map[uint32]*ProcessMetrics
	lastUpdate         time.Time

	// metricsTicker is the metrics-collection ticker. Promoted from a local
	// variable in monitorLoop so SetMetricsInterval (CONF-06 SIGHUP) can call
	// ticker.Reset(d) at runtime. nil before monitorLoop starts; SetMetricsInterval
	// is a no-op until then.
	metricsTicker *time.Ticker

	// PROD-01 D-14: parent errgroup propagated to grpcServer + prometheus
	// exporter via UseErrgroup. Wired by main.go BEFORE Start() so inner
	// server goroutines join the parent group at construction time.
	eg *errgroup.Group

	// Phase 7 PLUG-04 D-06: optional plugin registries (nil if not
	// wired). Landmine 5: tests using a zero-value GPUMonitor MUST NOT
	// panic — every method that touches these does a nil check first.
	driversReg *drivers.Registry
	probesReg  *probes.Registry
}

// UseErrgroup wires the parent errgroup so the gRPC server and Prometheus
// exporter goroutines spawned inside Start join via eg.Go and propagate
// errors up through eg.Wait() in main.go (PROD-01 D-14). Must be called
// BEFORE Start. nil clears the wiring.
func (g *GPUMonitor) UseErrgroup(eg *errgroup.Group) { g.eg = eg }

// UseEBPFMonitor injects the NVIDIA kernel-uprobe monitor into the
// orchestrator. Phase 7 PLUG-05 Plan B (D-04 / D-13): the eBPF monitor
// implementation moved to pkg/drivers/nvidia/ and pkg/gpumon cannot import
// that package (circular import). main.go constructs the concrete
// *nvidia.ebpfMonitorImpl via nvidia.NewEBPFMonitor(opts) — which satisfies
// the local ebpfKernelMonitor interface structurally — and injects it here
// BEFORE monitor.Start. nil clears the wiring (tests / disabled builds);
// every g.ebpfMon access is nil-guarded.
func (g *GPUMonitor) UseEBPFMonitor(m ebpfKernelMonitor) {
	g.ebpfMon = m
}

// UseDriversRegistry plumbs the drivers registry into the orchestrator.
// Called from main.go AFTER drivers are registered, BEFORE
// monitor.Start. Phase 7 PLUG-04 D-06 entry point.
func (g *GPUMonitor) UseDriversRegistry(r *drivers.Registry) {
	g.driversReg = r
}

// UseProbesRegistry plumbs the probes registry into the orchestrator.
// Called from main.go alongside UseDriversRegistry.
func (g *GPUMonitor) UseProbesRegistry(r *probes.Registry) {
	g.probesReg = r
}

// GetExporter returns the orchestrator's Prometheus exporter as the narrow
// PluginHealthSink interface (Phase 7 PLUG-04 D-07). main.go uses it to
// pre-create the agent_plugin_health gauge label tuples after the registries
// are populated and before the first /metrics scrape (Landmine 8 timing).
// Returns nil when the exporter is a mock (tests) — callers must nil-check.
//
// PluginHealthSink here is satisfied structurally by *prometheusExporterImpl;
// the additional ApplyPluginHealth method is reached via type assertion in
// main.go. Returning the concrete type keeps the accessor honest while the
// interface keeps the import surface narrow.
func (g *GPUMonitor) GetExporter() *prometheusExporterImpl {
	if impl, ok := g.exporter.(*prometheusExporterImpl); ok {
		return impl
	}
	return nil
}

// NewGPUMonitor creates a new GPU monitor instance
func NewGPUMonitor(opts *options.Options) (*GPUMonitor, error) {
	slog.Debug("[GPU-Monitor] NewGPUMonitor called")
	slog.Debug("[GPU-Monitor] EnableVLLMHelloTracing flag value", "enable_vllm_hello_tracing", opts.EnableVLLMHelloTracing)

	// Phase 5 Plan 06 (CONF-05 banner) D-11: the canonical live-config install
	// site lives in main.go (between slog.SetDefault and detectInstanceID),
	// so accessor reads in pkg/gpumon/{health_score,nvml_linux,grpc}.go and
	// pkg/mcp/tools/analysis.go always resolve via options.Cfg() before any
	// goroutine started by NewGPUMonitor runs. The Plan 03 bootstrap call that
	// previously lived here was removed in Plan 06 — single-install discipline
	// (D-11) ensures one source of truth for the live config snapshot.
	monitor := &GPUMonitor{
		opts:   opts,
		stopCh: make(chan struct{}),
	}

	// Phase 7 PLUG-05 Plan B D-13: the eBPF (CUDA-uprobe) monitor is no
	// longer constructed here. Its implementation moved to
	// pkg/drivers/nvidia/ and pkg/gpumon cannot import that package
	// (circular). main.go builds it via nvidia.NewEBPFMonitor(opts) and
	// injects it through UseEBPFMonitor before Start. g.ebpfMon stays nil
	// until then; every collectAndProcess access is nil-guarded
	// (degrade-and-continue — Landmine 5 nil-safety contract).

	// Phase 7 PLUG-05 D-13: the NVML monitor is no longer constructed here.
	// main.go does drivers.Register("nvidia", nvidia.New(opts)) and hands
	// the registry to the orchestrator via UseDriversRegistry; the registry's
	// InitializeAll (invoked from Start, below) brings the driver up with the
	// degrade-and-continue path (D-06).

	// Initialize Prometheus exporter
	exporter, err := NewPrometheusExporter(opts)
	if err != nil {
		return nil, fmt.Errorf("failed to create Prometheus exporter: %v", err)
	}
	monitor.exporter = exporter

	// PROD-02 D-21: wire the monitor back-pointer into the real exporter so
	// the /readyz mux registration (in Start) can read monitor.ReadyFlag()
	// and monitor.ShuttingDownFlag(). Mock exporters (tests) skip this; the
	// healthz.Readiness factory is nil-safe.
	if impl, ok := exporter.(*prometheusExporterImpl); ok {
		impl.WithMonitor(monitor)
	}

	// Initialize gRPC API server
	grpcAPI, err := NewGRPCServer(opts, monitor)
	if err != nil {
		return nil, fmt.Errorf("failed to create gRPC server: %v", err)
	}
	monitor.grpcAPI = grpcAPI

	// Initialize vLLM monitoring components if enabled
	slog.Debug("[GPU-Monitor] Checking vLLM monitoring flags",
		"hello", opts.EnableVLLMHelloTracing,
		"production", opts.EnableVLLMMonitoring)

	if opts.EnableVLLMMonitoring {
		slog.Info("[GPU-Monitor] Creating vLLM production marker monitor...")
		// Phase 5 CONF-01: BPF object + marker library paths come from
		// opts.Paths (operator-overridable; defaults preserve today's literals).
		vllmMarkerMon, err := NewVLLMMarkerMonitor(&VLLMMarkerMonitorConfig{
			BPFObjectPath: opts.Paths.VLLMMarkerBPFPath,
			LibraryPath:   opts.Paths.MarkerLibPath,
			EnableMetrics: true,
			InstanceID:    opts.InstanceID,
		})
		if err != nil {
			slog.Warn("Failed to create vLLM marker monitor", "error", err.Error())
		} else {
			monitor.vllmMarkerMon = vllmMarkerMon
			slog.Info("vLLM production monitoring initialized")

			// Register vLLM marker metrics with Prometheus
			vllmMetrics := vllmMarkerMon.GetMetrics()
			if vllmMetrics != nil && len(vllmMetrics) > 0 {
				for _, collector := range vllmMetrics {
					if err := prometheus.Register(collector); err != nil {
						// Ignore already registered errors (may happen in tests)
						if _, ok := err.(prometheus.AlreadyRegisteredError); !ok {
							slog.Warn("[GPU-Monitor] Failed to register vLLM metric", "error", err.Error())
						}
					}
				}
				slog.Info("[GPU-Monitor] vLLM marker metrics registered with Prometheus",
					"collectors", len(vllmMetrics))
			} else {
				slog.Warn("[GPU-Monitor] No vLLM marker metrics available to register")
			}
		}
	} else if opts.EnableVLLMHelloTracing {
		slog.Info("[GPU-Monitor] Creating vLLM hello monitor...")
		// Phase 5 CONF-01: BPF object + marker library paths come from
		// opts.Paths (operator-overridable; defaults preserve today's literals).
		vllmHelloMon, err := NewVLLMHelloMonitor(&VLLMHelloMonitorConfig{
			BPFObjectPath: opts.Paths.VLLMHelloBPFPath,
			LibraryPath:   opts.Paths.MarkerLibPath, // Use full path for ELF parsing
			EnableMetrics: true,
		})
		if err != nil {
			slog.Warn("Failed to create vLLM hello monitor", "error", err.Error())
		} else {
			monitor.vllmHelloMon = vllmHelloMon
			slog.Info("vLLM hello tracing monitor initialized")
		}
	} else {
		slog.Debug("[GPU-Monitor] vLLM monitoring is disabled")
	}

	// Initialize vLLM hello world metrics (for verification testing)
	if opts.EnableVLLMHelloTracing && monitor.vllmHelloMon != nil {
		helloMetrics := NewVLLMHelloMetrics("gpu_agent")
		if err := helloMetrics.Register(); err != nil {
			slog.Warn("[GPU-Monitor] Failed to register vLLM hello metrics", "error", err.Error())
		} else {
			monitor.vllmHelloMetrics = helloMetrics
			slog.Info("[GPU-Monitor] vLLM hello metrics registered with Prometheus")
		}
	}

	// Initialize Common Probe (Tier 1) monitoring if enabled
	if opts.EnableCommonProbe {
		slog.Info("[GPU-Monitor] Initializing Tier 1 Common Probe monitor...")

		// Parse probe categories
		commonProbeConfig := &CommonProbeMonitorConfig{
			EnableNetwork:      false,
			EnableScheduler:    false,
			EnableMemory:       false,
			EnableThermal:      false,
			RingBufferSizeMB:   8,
			MetricsNamespace:   "loxilb_agent",
			NetworkKprobePath:  "gpu-ebpf/programs/network_kprobe.o",
			NetworkSockopsPath: "gpu-ebpf/programs/network_sockops.o",
		}

		for _, category := range opts.ProbeCategories {
			switch category {
			case "network":
				commonProbeConfig.EnableNetwork = true
			case "scheduler":
				commonProbeConfig.EnableScheduler = true
			case "memory":
				commonProbeConfig.EnableMemory = true
			case "thermal":
				commonProbeConfig.EnableThermal = true
			default:
				slog.Warn("[GPU-Monitor] Unknown probe category", "category", category)
			}
		}

		commonProbeMon, err := NewCommonProbeMonitor(commonProbeConfig, opts)
		if err != nil {
			slog.Warn("Failed to create Common Probe monitor", "error", err.Error())
		} else {
			monitor.commonProbeMon = commonProbeMon
			slog.Info("Common Probe (Tier 1) monitoring initialized")

			// Register Common Probe metrics with Prometheus
			commonProbeMetrics := commonProbeMon.GetMetrics()
			if commonProbeMetrics != nil && len(commonProbeMetrics) > 0 {
				slog.Info("[GPU-Monitor] Attempting to register Common Probe collectors",
					"count", len(commonProbeMetrics))
				registeredCount := 0
				for i, collector := range commonProbeMetrics {
					if err := prometheus.Register(collector); err != nil {
						// Ignore already registered errors
						if _, ok := err.(prometheus.AlreadyRegisteredError); !ok {
							slog.Warn("[GPU-Monitor] Failed to register Common Probe metric",
								"index", i, "error", err.Error())
						} else {
							slog.Debug("[GPU-Monitor] Metric already registered (OK)", "index", i)
							registeredCount++
						}
					} else {
						slog.Debug("[GPU-Monitor] Successfully registered metric", "index", i)
						registeredCount++
					}
				}
				slog.Info("[GPU-Monitor] Common Probe metrics registered with Prometheus",
					"registered", registeredCount, "total", len(commonProbeMetrics))
			} else {
				slog.Warn("[GPU-Monitor] No Common Probe metrics to register!")
			}
		}
	}

	return monitor, nil
}

// Start begins GPU monitoring
func (g *GPUMonitor) Start(ctx context.Context) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.running {
		return fmt.Errorf("monitor already running")
	}

	slog.Info("Starting GPU monitor components...")

	// Start eBPF monitoring. Phase 7 PLUG-05 Plan B D-13: g.ebpfMon is
	// injected by main.go via UseEBPFMonitor (nil in tests / non-linux
	// builds where the monitor is not wired). nil-guarded — a missing eBPF
	// monitor degrades to "no kernel-uprobe metrics", it does not abort the
	// agent (Landmine 5 nil-safety contract).
	if g.ebpfMon != nil {
		if err := g.ebpfMon.Start(ctx); err != nil {
			return fmt.Errorf("failed to start eBPF monitor: %v", err)
		}
	}

	// Phase 7 PLUG-05 D-13: NVML is no longer started explicitly here.
	// The drivers registry's InitializeAll (invoked below, after the
	// exporter is up) brings the NVIDIA driver online via the D-06
	// degrade-and-continue path — a failed NVML init logs + marks the
	// plugin failed but does NOT abort the agent (Phase 6 D-01 /readyz
	// predicate untouched).

	// PROD-01 D-14: propagate the parent errgroup to inner servers BEFORE
	// invoking their Start methods so their Serve / ListenAndServe +
	// ctx-watcher goroutines join via eg.Go and surface errors through
	// main.go's eg.Wait(). Type assertions (mirror of the WithMonitor
	// pattern at NewGPUMonitor) — mock servers in tests don't implement
	// UseErrgroup and silently skip the wiring.
	if g.eg != nil {
		if impl, ok := g.exporter.(*prometheusExporterImpl); ok {
			impl.UseErrgroup(g.eg)
		}
		if impl, ok := g.grpcAPI.(*grpcServerImpl); ok {
			impl.UseErrgroup(g.eg)
		}
	}

	// Start Prometheus exporter
	if err := g.exporter.Start(ctx); err != nil {
		return fmt.Errorf("failed to start Prometheus exporter: %v", err)
	}

	// Start gRPC API server
	if err := g.grpcAPI.Start(ctx); err != nil {
		return fmt.Errorf("failed to start gRPC server: %v", err)
	}

	// Phase 7 PLUG-04 D-06 (revision iter-2 Option A): initialize the
	// plugin registries with the degrade-and-continue path. The
	// orchestrator hands the registries a recordErr closure built by
	// MakePluginErrorRecorder() — pkg/drivers and pkg/probes do NOT
	// import pkg/gpumon; they receive the callback at runtime.
	//
	// Runs AFTER the exporter is started (so the agent_plugin_health
	// gauge is registered) and BEFORE monitorLoop's first collection
	// tick (Landmine 8: complete the gauge label space before the
	// first scrape). A failed plugin is logged + counted + marked
	// failed in agent_plugin_health, but the agent stays Ready —
	// Phase 6 D-01 /readyz predicate is untouched (D-07).
	if g.driversReg != nil || g.probesReg != nil {
		var healthSink *prometheusExporterImpl
		if impl, ok := g.exporter.(*prometheusExporterImpl); ok {
			healthSink = impl
		}
		var driverNames, probeNames []string
		if g.driversReg != nil {
			for name := range g.driversReg.GetAll() {
				driverNames = append(driverNames, name)
			}
		}
		if g.probesReg != nil {
			for name := range g.probesReg.GetAll() {
				probeNames = append(probeNames, name)
			}
		}
		if healthSink != nil {
			healthSink.ApplyPluginHealth(driverNames, probeNames)
		}
		if g.driversReg != nil {
			// healthSink is typed *prometheusExporterImpl; pass nil
			// explicitly when the exporter is a mock so the registry's
			// nil-guard path is exercised.
			if healthSink != nil {
				g.driversReg.InitializeAll(ctx, MakePluginErrorRecorder(), healthSink)
			} else {
				g.driversReg.InitializeAll(ctx, MakePluginErrorRecorder(), nil)
			}
		}
		if g.probesReg != nil {
			if healthSink != nil {
				g.probesReg.LoadAndAttachAll(ctx, MakePluginErrorRecorder(), healthSink)
			} else {
				g.probesReg.LoadAndAttachAll(ctx, MakePluginErrorRecorder(), nil)
			}
			// Phase 7 MON-01 D-10 + Phase 3 DEP-03 D-06: spawn each
			// probe's ringbuf reader goroutine on the parent errgroup,
			// AFTER LoadAndAttachAll so p.ringBuf is open before
			// Start reads it. A probe that failed Load/Attach above is
			// already marked failed (degrade-and-continue); its Start
			// is still spawned but exits cleanly. StartAll is a no-op
			// when the parent errgroup was not wired (mock-exporter
			// tests) — the probe goroutines simply do not run.
			if g.eg != nil {
				g.probesReg.StartAll(ctx, g.eg, newProbesSink())
			}
		}
	}

	// Start vLLM monitoring if enabled
	if g.vllmMarkerMon != nil {
		if err := g.vllmMarkerMon.Start(ctx); err != nil {
			slog.Warn("Failed to start vLLM marker monitor", "error", err.Error())
		} else {
			slog.Info("vLLM production monitoring enabled")
		}
	} else if g.vllmHelloMon != nil {
		if err := g.vllmHelloMon.Start(ctx); err != nil {
			slog.Warn("Failed to start vLLM hello monitor", "error", err.Error())
		} else {
			slog.Info("vLLM hello tracing enabled")
		}
	}

	// Start Common Probe monitoring if enabled
	if g.commonProbeMon != nil {
		if err := g.commonProbeMon.Start(ctx); err != nil {
			slog.Warn("Failed to start Common Probe monitor", "error", err.Error())
		} else {
			slog.Info("Common Probe (Tier 1) monitoring enabled")
		}
	}

	// Start main monitoring loop
	go g.monitorLoop(ctx)

	g.running = true
	return nil
}

// Close shuts down the GPU monitor
func (g *GPUMonitor) Close() error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if !g.running {
		return nil
	}

	slog.Info("Stopping GPU monitor...")

	// Signal stop
	close(g.stopCh)

	// Stop components
	if g.grpcAPI != nil {
		g.grpcAPI.Stop()
	}

	if g.exporter != nil {
		g.exporter.Stop()
	}

	// Stop vLLM monitors
	if g.vllmMarkerMon != nil {
		g.vllmMarkerMon.Close(context.Background())
	}
	if g.vllmHelloMon != nil {
		g.vllmHelloMon.Stop()
	}

	// Phase 7 PLUG-05 D-13: shut NVIDIA (and any other registered driver)
	// down through the registry instead of a direct g.nvmlMon.Stop().
	// ShutdownAll is best-effort — errors are swallowed (mirrors the
	// pre-Phase-7 g.nvmlMon.Stop() whose error was already discarded).
	if g.driversReg != nil {
		g.driversReg.ShutdownAll(context.Background())
	}

	if g.ebpfMon != nil {
		g.ebpfMon.Stop()
	}

	g.running = false
	return nil
}

// monitorLoop runs the main monitoring cycle
func (g *GPUMonitor) monitorLoop(ctx context.Context) {
	g.metricsTicker = time.NewTicker(g.opts.MetricsInterval)
	defer g.metricsTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-g.stopCh:
			return
		case <-g.metricsTicker.C:
			g.collectAndProcess()
		}
	}
}

// SetMetricsInterval updates the metrics-collection ticker interval at runtime.
// Called by the CONF-06 SIGHUP reload path via options.SetReloadHooks. No-op
// if monitorLoop has not yet run (ticker is nil before the collection loop
// initializes).
func (g *GPUMonitor) SetMetricsInterval(d time.Duration) {
	if g.metricsTicker != nil {
		g.metricsTicker.Reset(d)
	}
}

// IsReady reports whether the GPU monitor has completed at least one
// successful collection tick (PROD-02 D-01). Read by /readyz via the
// ReadyFlag pointer captured by healthz.Readiness.
func (g *GPUMonitor) IsReady() bool { return g.monitorReady.Load() }

// ReadyFlag exposes the monitorReady atomic.Bool by pointer so the
// pkg/healthz.Readiness factory can read it without importing pkg/gpumon
// (dep direction: prometheus -> healthz <- monitor, D-21).
func (g *GPUMonitor) ReadyFlag() *atomic.Bool { return &g.monitorReady }

// SetShuttingDown wires the main-owned shutting-down flag into the monitor
// (PROD-02 D-02) so /readyz can observe lame-duck transitions. Called once
// during agent init before workers start; safe to call with nil to clear.
func (g *GPUMonitor) SetShuttingDown(p *atomic.Bool) { g.shuttingDown = p }

// ShuttingDownFlag exposes the wired pointer (may be nil if main has not yet
// called SetShuttingDown). healthz.Readiness is nil-safe so a nil return is
// treated as "not shutting down" by the readiness handler.
func (g *GPUMonitor) ShuttingDownFlag() *atomic.Bool { return g.shuttingDown }

// SetNVMLPollingInterval pass-through for the CONF-06 SIGHUP reload path,
// wired by main.go via options.SetReloadHooks. Phase 7 PLUG-05 D-13: the
// orchestrator no longer holds a concrete NVML pointer — it looks the
// NVIDIA driver up in the registry and type-asserts the optional
// nvmlPollingTuner capability. If the driver is absent or does not expose
// retuning, this is a clean no-op (degrade gracefully — the SIGHUP reload
// of every other key still succeeds).
func (g *GPUMonitor) SetNVMLPollingInterval(d time.Duration) {
	if g.driversReg == nil {
		return
	}
	drv, ok := g.driversReg.Get("nvidia")
	if !ok {
		return
	}
	if tuner, ok := drv.(nvmlPollingTuner); ok {
		tuner.SetPollingInterval(d)
	}
}

// driverStatsToGPUMetrics adapts the abstract pkg/drivers.DeviceStats
// (+ optional sub-interface results) back to the orchestrator's existing
// GPUMetrics type. Phase 7 D-13 keeps GPUMetrics as the orchestrator-internal
// currency until a future refactor unifies the types (out of Phase 7 scope —
// the TEST-00 golden contract reads GPUMetrics through GetGPUMetrics()).
//
// The adapter is unexported; it is called only by collectAndProcess.
func driverStatsToGPUMetrics(idx int, ds *drivers.DeviceStats, info *drivers.DeviceInfo, t *drivers.ThrottlingState, ecc *drivers.ECCStats) *GPUMetrics {
	m := &GPUMetrics{
		DeviceID:          idx,
		Temperature:       int32(ds.Temperature),
		PowerUsage:        ds.PowerUsage,
		MemoryUsed:        ds.MemoryUsed,
		MemoryTotal:       ds.MemoryTotal,
		MemoryFree:        ds.MemoryFree,
		GPUUtilization:    ds.GPUUtilization,
		MemoryUtilization: ds.MemoryUtilization,
		ClockSM:           ds.SMClock,
		ClockMemory:       ds.MemClock,
		LastUpdate:        time.Now(),
	}
	if info != nil {
		m.DeviceName = info.Name
	}
	if t != nil {
		m.IsThrottling = t.IsThrottling
	}
	if ecc != nil {
		m.ECCErrors = ecc.CorrectedErrors + ecc.UncorrectedErrors
	}
	return m
}

// collectNVIDIADeviceStats reaches the NVIDIA driver through the drivers
// registry (Phase 7 D-13) and reconstructs the orchestrator's per-device
// GPUMetrics map. Returns an empty (non-nil) map when the registry or the
// nvidia driver is absent — degrade-and-continue per D-06, the exporter sees
// empty maps instead of a panic.
func (g *GPUMonitor) collectNVIDIADeviceStats() map[int]*GPUMetrics {
	out := make(map[int]*GPUMetrics)
	if g.driversReg == nil {
		return out
	}
	drv, ok := g.driversReg.Get("nvidia")
	if !ok {
		return out
	}
	count, err := drv.GetDeviceCount()
	if err != nil {
		slog.Warn("[TRACE] nvidia GetDeviceCount failed", "error", err.Error())
		return out
	}
	thermals, _ := drv.(drivers.DeviceThermals)
	eccDrv, _ := drv.(drivers.DeviceECC)
	for i := 0; i < count; i++ {
		ds, err := drv.GetDeviceStats(i)
		if err != nil {
			continue
		}
		info, _ := drv.GetDeviceInfo(i)
		var ts *drivers.ThrottlingState
		if thermals != nil {
			ts, _ = thermals.GetThrottlingState(i)
		}
		var ecc *drivers.ECCStats
		if eccDrv != nil {
			ecc, _ = eccDrv.GetECCErrors(i)
		}
		out[i] = driverStatsToGPUMetrics(i, ds, info, ts, ecc)
	}
	return out
}

// collectNVIDIAProcessMetrics reaches the NVIDIA driver through the registry
// and adapts its DeviceProcessMetrics sub-interface result back to the
// orchestrator's ProcessMetrics map. Empty (non-nil) map on absence.
func (g *GPUMonitor) collectNVIDIAProcessMetrics() map[uint32]*ProcessMetrics {
	out := make(map[uint32]*ProcessMetrics)
	if g.driversReg == nil {
		return out
	}
	drv, ok := g.driversReg.Get("nvidia")
	if !ok {
		return out
	}
	pmDrv, ok := drv.(drivers.DeviceProcessMetrics)
	if !ok {
		return out
	}
	procs, err := pmDrv.GetProcessMetrics()
	if err != nil {
		slog.Warn("[TRACE] nvidia GetProcessMetrics failed", "error", err.Error())
		return out
	}
	for pid, pm := range procs {
		out[pid] = &ProcessMetrics{
			PID:                pm.PID,
			ProcessName:        pm.Name,
			GPUMemoryAllocated: pm.GPUMemAllocated,
			KernelLaunches:     pm.KernelLaunches,
			LastUpdate:         time.Now(),
		}
	}
	return out
}

// collectAndProcess performs one cycle of data collection and processing
func (g *GPUMonitor) collectAndProcess() {
	// PROD-02 D-01 first-tick flip — defer so it fires once on normal return.
	// CompareAndSwap ensures slog.Info fires exactly one time over the agent
	// lifetime. One-shot per Pitfall 6 — does NOT flip back on later errors.
	defer func() {
		if g.monitorReady.CompareAndSwap(false, true) {
			slog.Info("monitor ready — first collection cycle complete")
		}
	}()

	start := time.Now()

	slog.Debug("[TRACE] collectAndProcess: Starting collection cycle")

	// Collect GPU device metrics from the NVIDIA driver via the registry
	// (Phase 7 D-13: registry-mediated — no concrete NVML pointer here).
	gpuMetrics := g.collectNVIDIADeviceStats()
	slog.Debug("[TRACE] nvidia driver GetDeviceStats returned", "gpu_count", len(gpuMetrics))
	for id, m := range gpuMetrics {
		slog.Debug("[TRACE] GPU device metrics",
			"device_id", id,
			"device_name", m.DeviceName,
			"temp_c", m.Temperature,
			"mem_used_mb", m.MemoryUsed/(1024*1024),
			"mem_total_mb", m.MemoryTotal/(1024*1024),
			"gpu_util_pct", m.GPUUtilization)
	}

	// Collect process metrics from NVML (authoritative for memory) and eBPF (for CUDA operations)
	var processMetrics map[uint32]*ProcessMetrics

	// Step 1: Get NVML per-process memory (ground truth from driver) — via
	// the drivers registry's DeviceProcessMetrics sub-interface (D-13).
	nvmlProcessMetrics := g.collectNVIDIAProcessMetrics()
	slog.Debug("[TRACE] nvidia driver GetProcessMetrics returned", "nvml_process_count", len(nvmlProcessMetrics))
	for pid, m := range nvmlProcessMetrics {
		slog.Debug("[TRACE] NVML process memory",
			"pid", pid,
			"gpu_mem_mb", m.GPUMemoryAllocated/(1024*1024),
			"device_id", m.GPUDeviceID)
	}

	// Step 2: Get eBPF CUDA operation metrics
	var ebpfProcessMetrics map[uint32]*ProcessMetrics
	if g.ebpfMon != nil {
		ebpfProcessMetrics = g.ebpfMon.GetProcessStats()
		slog.Debug("[TRACE] eBPF GetProcessStats returned", "ebpf_process_count", len(ebpfProcessMetrics))
		for pid, m := range ebpfProcessMetrics {
			slog.Debug("[TRACE] eBPF process metrics",
				"pid", pid,
				"gpu_mem_mb", m.GPUMemoryAllocated/(1024*1024),
				"kernel_cnt", m.KernelLaunches,
				"device_id", m.GPUDeviceID)
		}
	} else {
		ebpfProcessMetrics = make(map[uint32]*ProcessMetrics)
	}

	// Step 3: Merge NVML and eBPF data (NVML memory takes precedence)
	processMetrics = make(map[uint32]*ProcessMetrics)

	// Start with NVML process data (authoritative memory values)
	for pid, nvmlMetrics := range nvmlProcessMetrics {
		metricsCopy := *nvmlMetrics
		processMetrics[pid] = &metricsCopy
	}

	// Merge in eBPF CUDA operation counts
	for pid, ebpfMetrics := range ebpfProcessMetrics {
		if existing, ok := processMetrics[pid]; ok {
			// Process exists in both - merge CUDA operation data from eBPF
			existing.KernelLaunches = ebpfMetrics.KernelLaunches
			// Keep NVML memory value (more accurate for vLLM/PyTorch)
			slog.Debug("[TRACE] Merged NVML + eBPF process data (NVML memory used)",
				"pid", pid,
				"nvml_mem_mb", existing.GPUMemoryAllocated/(1024*1024),
				"ebpf_mem_mb", ebpfMetrics.GPUMemoryAllocated/(1024*1024),
				"kernel_count", existing.KernelLaunches)
		} else {
			// Process only in eBPF (might be very new or exiting)
			metricsCopy := *ebpfMetrics
			processMetrics[pid] = &metricsCopy
			slog.Debug("[TRACE] Process only in eBPF data (NVML hasn't seen it yet)",
				"pid", pid,
				"gpu_mem_mb", metricsCopy.GPUMemoryAllocated/(1024*1024))
		}
	}

	slog.Info("[TRACE] Final merged process metrics count", "merged_process_count", len(processMetrics))

	// Collect GPU kernel metrics (Phase 2.1 METRICS-01: source is the
	// kernel_agg BPF hash map, iterated by ebpfMonitorImpl.GetKernelMetrics).
	var kernelMetrics []GPUKernelMetric
	if g.ebpfMon != nil && g.ebpfMon.IsDeviceMonitoringEnabled() {
		metrics, err := g.ebpfMon.GetKernelMetrics()
		if err != nil {
			slog.Warn("[GPU-DEVICE] Failed to read kernel metrics", "error", err.Error())
		} else {
			kernelMetrics = metrics
			slog.Debug("[GPU-DEVICE] Read kernel metrics", "kernel_count", len(kernelMetrics))
			// Log individual kernel metrics
			for _, km := range kernelMetrics {
				slog.Debug("[GPU-DEVICE] Kernel metrics",
					"pid", km.PID,
					"kernel_name", km.KernelName,
					"call_count", km.CallCount,
					"exec_time_ms", km.TotalExecTimeNs/1e6)
			}
		}
	}

	// Collect detailed CUDA statistics from uprobe monitor
	var cudaStats map[uint32]*CUDAProcessStats
	if g.ebpfMon != nil {
		cudaStats = g.ebpfMon.GetCUDAUprobeStats()
		slog.Debug("[TRACE] CUDA uprobe stats retrieved", "cuda_stats_count", len(cudaStats))
		// Log individual CUDA stats for debugging
		for pid, stats := range cudaStats {
			slog.Debug("[TRACE] CUDA process stats",
				"pid", pid,
				"active_alloc_mb", stats.ActiveAllocBytes/(1024*1024),
				"total_alloc_mb", stats.TotalAllocBytes/(1024*1024),
				"alloc_count", stats.AllocCount,
				"free_count", stats.FreeCount,
				"memcpy_h2d_mb", stats.MemcpyH2DBytes/(1024*1024),
				"memcpy_d2h_mb", stats.MemcpyD2HBytes/(1024*1024),
				"sync_count", stats.SyncCount,
				"sync_duration_ms", stats.TotalSyncDurationNs/1e6)
		}
	} else {
		cudaStats = make(map[uint32]*CUDAProcessStats)
		slog.Warn("[TRACE] ebpfMon is nil, using empty CUDA stats")
	}

	// Update cached metrics
	g.mu.Lock()
	g.lastGPUMetrics = gpuMetrics
	g.lastProcessMetrics = processMetrics
	g.lastUpdate = time.Now()
	g.mu.Unlock()

	// Update Prometheus metrics
	if g.exporter != nil {
		slog.Debug("[TRACE] Calling exporter.UpdateMetrics",
			"gpu_count", len(gpuMetrics),
			"process_count", len(processMetrics),
			"kernel_count", len(kernelMetrics),
			"cuda_count", len(cudaStats))
		g.exporter.UpdateMetrics(gpuMetrics, processMetrics, kernelMetrics, cudaStats)

		// Update GPU device monitoring status (Phase 1 MVP). Phase 7
		// PLUG-05 Plan B D-13: g.ebpfMon may be nil (not injected) — a nil
		// monitor reports device monitoring as disabled (honest false).
		if promExporter, ok := g.exporter.(*prometheusExporterImpl); ok {
			deviceMonEnabled := g.ebpfMon != nil && g.ebpfMon.IsDeviceMonitoringEnabled()
			promExporter.SetDeviceMonitoringEnabled(deviceMonEnabled)
		}
	} else {
		slog.Warn("[TRACE] exporter is nil, skipping UpdateMetrics")
	}

	duration := time.Since(start)
	// CONF-06 SIGHUP: read metrics_interval via options.Cfg() so the warn
	// threshold tracks the live (post-reload) value rather than the boot-time
	// snapshot. Falls back to g.opts when Cfg() returns nil (early-boot tests).
	intervalForWarn := g.opts.MetricsInterval
	if live := options.Cfg(); live != nil {
		intervalForWarn = live.MetricsInterval
	}
	if duration > intervalForWarn/2 {
		slog.Warn("Monitoring cycle took longer than expected",
			"duration", duration,
			"gpu_devices", len(gpuMetrics),
			"processes", len(processMetrics))
	} else {
		slog.Debug("GPU monitoring cycle completed",
			"duration", duration,
			"gpu_devices", len(gpuMetrics),
			"processes", len(processMetrics))
	}
}

// GetGPUMetrics returns current GPU metrics
func (g *GPUMonitor) GetGPUMetrics() map[int]*GPUMetrics {
	g.mu.RLock()
	defer g.mu.RUnlock()

	if g.lastGPUMetrics == nil {
		return make(map[int]*GPUMetrics)
	}

	// Return a copy to avoid race conditions
	result := make(map[int]*GPUMetrics, len(g.lastGPUMetrics))
	for id, metrics := range g.lastGPUMetrics {
		metricsCopy := *metrics
		result[id] = &metricsCopy
	}

	return result
}

// GetProcessMetrics returns current process metrics
func (g *GPUMonitor) GetProcessMetrics() map[uint32]*ProcessMetrics {
	g.mu.RLock()
	defer g.mu.RUnlock()

	if g.lastProcessMetrics == nil {
		return make(map[uint32]*ProcessMetrics)
	}

	// Return a copy to avoid race conditions
	result := make(map[uint32]*ProcessMetrics, len(g.lastProcessMetrics))
	for pid, metrics := range g.lastProcessMetrics {
		metricsCopy := *metrics
		result[pid] = &metricsCopy
	}

	return result
}
