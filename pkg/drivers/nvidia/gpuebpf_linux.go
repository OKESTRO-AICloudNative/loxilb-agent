//go:build linux

/*
 * Copyright (c) 2024-2025 loxilb-io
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

// Phase 7 PLUG-05 Plan B (D-04) — relocated from pkg/gpumon/gpuebpf_linux.go.
// package rename gpumon -> nvidia. The EBPFMonitor interface (formerly in
// pkg/gpumon/types.go) is DELETED per D-13 — ebpfMonitorImpl is now a concrete
// NVIDIA-internal type and NewEBPFMonitor returns *ebpfMonitorImpl. The
// orchestrator (pkg/gpumon/monitor.go) consumes it via a local structural
// interface (ebpfKernelMonitor) injected by main.go — pkg/gpumon does NOT
// import pkg/drivers/nvidia (that would be a circular import; nvidia already
// imports gpumon for the shared GPUMetrics/gpumon.ProcessMetrics/gpumon.GPUKernelMetric/
// gpumon.CUDAProcessStats currency types). The TTL-drop RecordError path reaches the
// orchestrator's Prometheus exporter via the exported gpumon.RecordCollectionError.
package nvidia

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/loxilb-io/loxilb-ebpf-agent/options"
	gpumon "github.com/loxilb-io/loxilb-ebpf-agent/pkg/gpumon"
	"golang.org/x/sys/unix"
)

// ebpfMonitorImpl is the NVIDIA kernel-uprobe monitor (CUDA Runtime API).
//
// The previous design layered a userspace event subscriber on top of the
// kernel uprobe path; that subscriber and the GPU device monitoring it fed
// were removed in Phase 1 (DEAD-01). The kernel uprobe path is now the sole
// data source for process- and CUDA-call-level metrics.
//
// Phase 7 PLUG-05 Plan B (D-13): the EBPFMonitor interface this type used to
// implement is DELETED. ebpfMonitorImpl's exported method set is consumed by
// the orchestrator through a local structural interface — no named interface
// crosses the package boundary.
type ebpfMonitorImpl struct {
	config       *EBPFMonitorConfig
	initialized  bool
	processStats map[uint32]*gpumon.ProcessMetrics
	mu           sync.RWMutex
	wg           sync.WaitGroup

	// CUDA Uprobe Monitor (kernel uprobes with ring buffer)
	cudaUprobeMonitor        *CUDAUprobeMonitor
	cudaUprobeEnabled        bool
	cudaUprobeMonitoringMode string // single value: "kernel-uprobe"

	// Production features
	started             int64 // atomic
	healthCheckInterval time.Duration
	lastHealthCheck     time.Time

	// Lifecycle management
	stopCh            chan struct{}
	cleanupDone       chan struct{}
	emergencyShutdown int64 // atomic flag for emergency shutdown
}

// NewEBPFMonitor creates a new NVIDIA eBPF monitor backed by kernel uprobes.
//
// Phase 7 PLUG-05 Plan B (D-04 / D-13): renamed from the pre-move
// NewEBPFMonitorReal and the build-tag-agnostic NewEBPFMonitor factory that
// lived in pkg/gpumon/types_{linux,stub}.go. Returns the concrete
// *ebpfMonitorImpl (the EBPFMonitor interface is deleted). main.go calls this
// and injects the result into the orchestrator via GPUMonitor.UseEBPFMonitor.
// The non-linux build has a matching stub in gpuebpf_stub.go (STUB-01 pair).
func NewEBPFMonitor(opts interface{}) (*ebpfMonitorImpl, error) {
	var config *EBPFMonitorConfig

	// Handle both options.Options and direct EBPFMonitorConfig (same pattern as existing code)
	switch v := opts.(type) {
	case *options.Options:
		// Convert application options to monitor config. Phase 5 CONF-01:
		// CUDA uprobe BPF object path and Tier-2 lib search list flow from
		// v.Paths (operator-overridable, defaults preserve today's literals).
		config = &EBPFMonitorConfig{
			CUDALibPath:              "",             // Auto-discover system CUDA
			AdditionalCUDALibs:       v.CUDALibPaths, // Additional CUDA library paths
			SamplingRate:             uint32(v.EBPF.SamplingRate * 100),
			RingBufEnabled:           true,
			PollInterval:             100 * time.Millisecond,
			CleanupInterval:          30 * time.Second,
			AgingThresholdSec:        300,
			DebugLevel:               0,
			ProbeStrategy:            v.ProbeStrategy,
			EnableKprobes:            v.EBPF.EnableKprobes,
			EnableUprobes:            v.EBPF.EnableUprobes,
			FallbackEnabled:          v.EBPF.FallbackEnabled,
			HealthCheckEnabled:       v.HealthCheck,
			EnableCUDAUprobe:         true,
			CUDAUprobeBPFPath:        v.Paths.CUDAUprobeBPFPath,
			CUDAUprobeLibSearchPaths: v.Paths.CUDALibSearchPaths,
			CUDAUprobeMode:           "auto",
		}
		slog.Debug("ebpf monitor config created",
			"additional_cuda_libs", config.AdditionalCUDALibs,
			"cuda_lib_paths", v.CUDALibPaths)
	case *EBPFMonitorConfig:
		config = v
	default:
		// Create default config for other types
		config = DefaultEBPFConfig()
	}

	monitor := &ebpfMonitorImpl{
		config:              config,
		processStats:        make(map[uint32]*gpumon.ProcessMetrics),
		healthCheckInterval: 10 * time.Second,
		stopCh:              make(chan struct{}),
		cleanupDone:         make(chan struct{}),
	}

	return monitor, nil
}

// Start initializes and starts the eBPF monitor
func (e *ebpfMonitorImpl) Start(ctx context.Context) error {
	if !atomic.CompareAndSwapInt64(&e.started, 0, 1) {
		return fmt.Errorf("eBPF monitor already started")
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	slog.Info("starting kernel uprobe monitor")

	// Initialize CUDA Uprobe Monitor (kernel uprobes with ring buffer)
	if e.config.EnableCUDAUprobe {
		if err := e.initCUDAUprobeMonitor(ctx); err != nil {
			slog.Error("cuda uprobe monitor initialization failed", "error", err)
		} else {
			slog.Info("cuda uprobe monitor initialized", "mode", "kernel ring buffer")
		}
	}

	e.initialized = true

	// Start background monitoring routines
	e.wg.Add(1)
	go e.healthCheckRoutine(ctx)

	slog.Info("ebpf monitor started successfully",
		"cuda_uprobe", e.cudaUprobeEnabled,
		"mode", e.cudaUprobeMonitoringMode)
	return nil
}

// Stop gracefully shuts down the eBPF monitor
func (e *ebpfMonitorImpl) Stop() error {
	if !atomic.CompareAndSwapInt64(&e.started, 1, 0) {
		return nil // Already stopped
	}

	slog.Info("initiating graceful shutdown")

	// Signal all goroutines to stop
	close(e.stopCh)

	// Wait for all goroutines with timeout
	done := make(chan struct{})
	go func() {
		e.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		slog.Info("all background routines stopped gracefully")
	case <-time.After(10 * time.Second):
		slog.Warn("timeout waiting for graceful shutdown, forcing emergency shutdown")
		atomic.StoreInt64(&e.emergencyShutdown, 1)
	}

	// Cleanup resources
	e.mu.Lock()

	// Stop CUDA uprobe monitor
	if e.cudaUprobeMonitor != nil {
		slog.Info("stopping cuda uprobe monitor")
		e.cudaUprobeMonitor.Stop()
		e.cudaUprobeMonitor = nil
		e.cudaUprobeEnabled = false
	}

	if e.initialized {
		e.initialized = false
	}
	e.mu.Unlock()

	// Final statistics
	slog.Info("ebpf monitor shutdown complete")
	close(e.cleanupDone)

	return nil
}

// GetProcessStats returns current process statistics from all sources.
//
// Sources merged:
//  1. Internal process stats cache
//  2. CUDA uprobe monitor (kernel ring buffer)
func (e *ebpfMonitorImpl) GetProcessStats() map[uint32]*gpumon.ProcessMetrics {
	e.mu.RLock()
	defer e.mu.RUnlock()

	if !e.initialized {
		return make(map[uint32]*gpumon.ProcessMetrics)
	}

	// Start with internal cache
	result := make(map[uint32]*gpumon.ProcessMetrics, len(e.processStats))
	for pid, stats := range e.processStats {
		statsCopy := *stats
		result[pid] = &statsCopy
	}

	// Merge CUDA uprobe stats (kernel ring buffer)
	if e.cudaUprobeEnabled && e.cudaUprobeMonitor != nil {
		uprobeStats := e.cudaUprobeMonitor.GetProcessStats()
		for pid, stats := range uprobeStats {
			if existing, ok := result[pid]; ok {
				// Merge: prefer uprobe data as it's more accurate
				existing.GPUMemoryAllocated = stats.GPUMemoryAllocated
				existing.KernelLaunches = stats.KernelLaunches
				if stats.LastUpdate.After(existing.LastUpdate) {
					existing.LastUpdate = stats.LastUpdate
				}
			} else {
				// New process from uprobe monitor
				statsCopy := *stats
				result[pid] = &statsCopy
			}
		}
	}

	return result
}

// IsDeviceMonitoringEnabled returns whether the CUDA uprobe monitor has
// attached probes capable of populating kernel_execution_time_seconds,
// kernel_thread_execution_count, and kernel_thread_exit_time_ns. Phase 2.1
// D-07 honest state: returns true iff >=1 launch-variant AND >=1 sync-variant
// uprobe attached successfully. Replaces Phase 1 hardcoded false stub.
func (e *ebpfMonitorImpl) IsDeviceMonitoringEnabled() bool {
	mon := e.cudaUprobeMonitor
	if mon == nil {
		return false
	}
	return mon.IsDeviceMonitoringHealthy()
}

// GetKernelMetrics iterates the kernel_agg BPF map and produces a
// []gpumon.GPUKernelMetric suitable for the Prometheus updater.
//
// Flow (RESEARCH.md §Pattern 2 + §Code Examples 619-665):
//  1. TTL-drain pending_launches (two-phase; Pitfall 1 mitigation).
//  2. Iterate kernel_agg keyed (pid, func_ptr) -> {launch_count, total_exec_time_ns, last_exit_time_ns}.
//  3. For each entry:
//     a. Try symbolizer.Resolve(pid, funcPtr); on miss use placeholder
//     "kernel_0x<hex>" and enqueue async Populate (fire-and-forget
//     goroutine — RESEARCH.md §Pattern 3).
//     b. Classify via topK.ShouldEmit; K+1-th unique name becomes "other".
//     c. Build gpumon.GPUKernelMetric including METRICS-01c LastExitTimeNs.
//
// Returns (nil, nil) if the uprobe monitor is not running — callers treat
// empty result as "no data available" per the existing monitor.go guard.
func (e *ebpfMonitorImpl) GetKernelMetrics() ([]gpumon.GPUKernelMetric, error) {
	mon := e.cudaUprobeMonitor
	if mon == nil || mon.objs == nil {
		return nil, nil
	}
	aggMap := mon.objs.cudaTraceMaps.KernelAgg
	if aggMap == nil {
		return nil, nil
	}

	// Phase A: TTL drain of pending_launches — Pitfall 1 two-phase pattern.
	e.drainPendingLaunches()

	// Phase B: iterate kernel_agg.
	var (
		key cudaTraceKernelAggKey
		val cudaTraceKernelAggVal
	)
	iter := aggMap.Iterate()
	out := make([]gpumon.GPUKernelMetric, 0, 64)
	now := time.Now()
	for iter.Next(&key, &val) {
		var name string
		if mon.symbolizer != nil {
			n, hit := mon.symbolizer.Resolve(key.Pid, key.FuncPtr)
			if hit {
				name = n
			} else {
				name = placeholderName(key.FuncPtr)
				// Fire-and-forget async populate; next scrape sees the real name.
				go mon.symbolizer.Populate(key.Pid, key.FuncPtr)
			}
		} else {
			name = placeholderName(key.FuncPtr)
		}
		labeled := name
		if mon.topK != nil {
			labeled = mon.topK.ShouldEmit(key.Pid, name, now)
		}
		out = append(out, gpumon.GPUKernelMetric{
			PID:             key.Pid,
			KernelName:      labeled,
			TotalExecTimeNs: val.TotalExecTimeNs,
			CallCount:       val.LaunchCount,
			LastExitTimeNs:  val.LastExitTimeNs,
			LastUpdated:     now,
		})
	}
	if err := iter.Err(); err != nil {
		return nil, fmt.Errorf("kernel_agg iterate: %w", err)
	}
	return out, nil
}

// drainPendingLaunches iterates pending_launches and deletes entries whose
// ts_start is older than mon.pendingTTL. Uses the two-phase pattern from
// RESEARCH.md §Pattern 2 — modifying the map during Next() returns
// ErrIterationAborted (cilium/ebpf Pitfall 1).
//
// Each dropped entry increments agentCollectionErrors{collector="cuda_exec_time"}
// via the package-level exporter accessor (honest failure mode per D-04:
// unpaired launches visible as a counter, never fabricated as histogram
// samples).
func (e *ebpfMonitorImpl) drainPendingLaunches() {
	mon := e.cudaUprobeMonitor
	if mon == nil || mon.objs == nil {
		return
	}
	pendingMap := mon.objs.cudaTraceMaps.PendingLaunches
	if pendingMap == nil {
		return
	}

	// bpf_ktime_get_ns is CLOCK_MONOTONIC-since-boot. Using time.Now().UnixNano()
	// would yield wall-clock which diverges from BPF's monotonic clock and
	// produces incorrect TTL comparisons. Use monotonicNowNs to align epochs.
	nowNs := monotonicNowNs()
	ttlNs := uint64(mon.pendingTTL.Nanoseconds())

	var (
		k        cudaTracePendingLaunchKey
		v        cudaTracePendingLaunchVal
		toDelete []cudaTracePendingLaunchKey
	)
	iter := pendingMap.Iterate()
	for iter.Next(&k, &v) {
		if v.TsStart == 0 {
			continue
		}
		if nowNs > v.TsStart && (nowNs-v.TsStart) > ttlNs {
			toDelete = append(toDelete, k)
		}
	}
	if err := iter.Err(); err != nil {
		slog.Warn("pending_launches iterate failed", "err", err)
		return
	}
	if len(toDelete) == 0 {
		return
	}
	var dropped int
	for i := range toDelete {
		if err := pendingMap.Delete(&toDelete[i]); err != nil {
			slog.Debug("pending_launches delete failed", "err", err)
			continue
		}
		dropped++
	}
	if dropped > 0 {
		slog.Debug("pending_launches drained",
			"dropped", dropped,
			"ttl_s", mon.pendingTTL.Seconds())
		// Phase 7 PLUG-05 Plan B: the TTL-drop RecordError path now goes
		// through the exported gpumon.RecordCollectionError — pkg/drivers/nvidia
		// must not reach into the orchestrator's unexported exporter singleton.
		// RecordCollectionError is a no-op while the exporter is nil (agent
		// bootstrap), preserving the original getPackageExporter nil-tolerance.
		for i := 0; i < dropped; i++ {
			gpumon.RecordCollectionError("cuda_exec_time")
		}
	}
}

// monotonicNowNs returns CLOCK_MONOTONIC in nanoseconds, matching the
// bpf_ktime_get_ns BPF helper used in cuda_runtime_trace.bpf.c for ts_start.
// Using time.Now().UnixNano() would yield wall-clock which diverges from
// BPF's monotonic clock and produces incorrect TTL comparisons.
func monotonicNowNs() uint64 {
	var ts unix.Timespec
	if err := unix.ClockGettime(unix.CLOCK_MONOTONIC, &ts); err != nil {
		// On error fall back to wall clock — imperfect but drains eventually.
		return uint64(time.Now().UnixNano())
	}
	return uint64(ts.Sec)*1_000_000_000 + uint64(ts.Nsec)
}

// healthCheckRoutine performs periodic health checks
func (e *ebpfMonitorImpl) healthCheckRoutine(ctx context.Context) {
	defer e.wg.Done()

	ticker := time.NewTicker(e.healthCheckInterval)
	defer ticker.Stop()

	slog.Info("health check routine started", "interval", e.healthCheckInterval)

	for {
		select {
		case <-ctx.Done():
			return
		case <-e.stopCh:
			return
		case <-ticker.C:
			if atomic.LoadInt64(&e.emergencyShutdown) == 1 {
				return
			}
			e.performHealthCheck()
		}
	}
}

// performHealthCheck logs basic monitor liveness.
//
// Now that the device monitoring data source is removed, the only useful
// signal here is uprobe monitor liveness; producer/consumer health checks were
// removed alongside the subscriber.
func (e *ebpfMonitorImpl) performHealthCheck() {
	e.mu.RLock()
	uprobeEnabled := e.cudaUprobeEnabled
	uprobeMon := e.cudaUprobeMonitor
	e.mu.RUnlock()

	if uprobeEnabled && uprobeMon != nil {
		slog.Debug("health check",
			"cuda_uprobe", "enabled",
			"events", uprobeMon.GetEventCount())
	} else {
		slog.Debug("health check", "cuda_uprobe", "disabled")
	}

	e.lastHealthCheck = time.Now()
}

// GetDetailedStatistics returns comprehensive statistics for monitoring
func (e *ebpfMonitorImpl) GetDetailedStatistics() map[string]interface{} {
	e.mu.RLock()
	defer e.mu.RUnlock()

	result := make(map[string]interface{})

	// Basic monitor stats
	result["initialized"] = e.initialized
	result["device_monitoring_enabled"] = e.IsDeviceMonitoringEnabled()
	result["process_stats_count"] = len(e.processStats)
	result["last_health_check"] = e.lastHealthCheck
	result["monitoring_mode"] = e.cudaUprobeMonitoringMode

	// CUDA uprobe stats
	result["cuda_uprobe_enabled"] = e.cudaUprobeEnabled
	if e.cudaUprobeMonitor != nil {
		result["cuda_uprobe_events"] = e.cudaUprobeMonitor.GetEventCount()
		result["cuda_uprobe_initialized"] = e.cudaUprobeMonitor.IsInitialized()
		result["cuda_uprobe_active_allocs"] = len(e.cudaUprobeMonitor.GetActiveAllocations())
	}

	return result
}

// IsHealthy returns whether the monitor is operating normally.
//
// With the previous subscriber removed, "healthy" reduces to "initialized and
// the CUDA uprobe monitor is running" (when uprobes are enabled).
func (e *ebpfMonitorImpl) IsHealthy() bool {
	e.mu.RLock()
	defer e.mu.RUnlock()

	if !e.initialized {
		return false
	}
	if e.config.EnableCUDAUprobe {
		return e.cudaUprobeEnabled && e.cudaUprobeMonitor != nil
	}
	return true
}

// WaitForCleanupComplete waits for complete shutdown (useful for tests)
func (e *ebpfMonitorImpl) WaitForCleanupComplete(timeout time.Duration) error {
	select {
	case <-e.cleanupDone:
		return nil
	case <-time.After(timeout):
		return fmt.Errorf("cleanup did not complete within %v", timeout)
	}
}

// ============================================================================
// CUDA Uprobe Monitor Integration
// Uses kernel uprobes with ring buffer.
// ============================================================================

// initCUDAUprobeMonitor initializes the CUDA uprobe monitor for kernel-level tracing
func (e *ebpfMonitorImpl) initCUDAUprobeMonitor(ctx context.Context) error {
	config := &CUDAUprobeConfig{
		BPFObjectPath:      e.config.CUDAUprobeBPFPath,
		CUDARTPath:         e.config.CUDALibPath,
		AdditionalLibPaths: e.config.AdditionalCUDALibs,        // Pass configured additional paths
		LibSearchPaths:     e.config.CUDAUprobeLibSearchPaths,  // Phase 5 CONF-01: Tier-2 search list
		RingBufSize:        256 * 1024,                         // 256KB ring buffer
		EventChanSize:      4096,
		PollInterval:       10 * time.Millisecond,
	}

	monitor, err := NewCUDAUprobeMonitor(config)
	if err != nil {
		return fmt.Errorf("failed to create CUDA uprobe monitor: %v", err)
	}

	// Phase 2.1 (METRICS-01): wire symbolizer + top-K LRU + pending-launch TTL
	// before Start so the first ringbuf events have somewhere to be classified.
	monitor.ConfigureKernelMetrics(e.config.KernelNameTopK, e.config.PendingTTL)

	// Start the monitor
	if err := monitor.Start(ctx); err != nil {
		return fmt.Errorf("failed to start CUDA uprobe monitor: %v", err)
	}

	e.cudaUprobeMonitor = monitor
	e.cudaUprobeEnabled = true
	e.cudaUprobeMonitoringMode = "kernel-uprobe"

	slog.Info("cuda uprobe monitor started",
		"mode", e.cudaUprobeMonitoringMode,
		"bpf_path", e.config.CUDAUprobeBPFPath)
	return nil
}

// GetCUDAUprobeStats returns detailed CUDA uprobe statistics
func (e *ebpfMonitorImpl) GetCUDAUprobeStats() map[uint32]*gpumon.CUDAProcessStats {
	e.mu.RLock()
	defer e.mu.RUnlock()

	if e.cudaUprobeMonitor == nil || !e.cudaUprobeEnabled {
		return nil
	}

	return e.cudaUprobeMonitor.GetCUDAProcessStats()
}

// GetActiveAllocations returns current GPU memory allocations from uprobe monitor
func (e *ebpfMonitorImpl) GetActiveAllocations() map[uint64]*MemAllocInfo {
	e.mu.RLock()
	defer e.mu.RUnlock()

	if e.cudaUprobeMonitor == nil || !e.cudaUprobeEnabled {
		return nil
	}

	return e.cudaUprobeMonitor.GetActiveAllocations()
}

// IsCUDAUprobeEnabled returns whether CUDA uprobe monitoring is active
func (e *ebpfMonitorImpl) IsCUDAUprobeEnabled() bool {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.cudaUprobeEnabled
}

// GetMonitoringMode returns the current monitoring mode
func (e *ebpfMonitorImpl) GetMonitoringMode() string {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.cudaUprobeMonitoringMode
}
