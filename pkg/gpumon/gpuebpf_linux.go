//go:build linux
// +build linux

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

package gpumon

import (
	"context"
	"fmt"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"github.com/loxilb-io/loxilb-ebpf-agent/options"
)

// ebpfMonitorImpl implements EBPFMonitor using kernel uprobes (CUDA Runtime API).
//
// The previous design layered a userspace event subscriber on top of the
// kernel uprobe path; that subscriber and the GPU device monitoring it fed
// were removed in Phase 1 (DEAD-01). The kernel uprobe path is now the sole
// data source for process- and CUDA-call-level metrics.
type ebpfMonitorImpl struct {
	config       *EBPFMonitorConfig
	initialized  bool
	processStats map[uint32]*ProcessMetrics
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
	performanceMetrics  map[string]interface{}
	metricsMu           sync.RWMutex

	// Lifecycle management
	stopCh            chan struct{}
	cleanupDone       chan struct{}
	emergencyShutdown int64 // atomic flag for emergency shutdown
}

// NewEBPFMonitorReal creates a new eBPF monitor backed by kernel uprobes.
func NewEBPFMonitorReal(opts interface{}) (EBPFMonitor, error) {
	var config *EBPFMonitorConfig

	// Handle both options.Options and direct EBPFMonitorConfig (same pattern as existing code)
	switch v := opts.(type) {
	case *options.Options:
		// Convert application options to monitor config
		config = &EBPFMonitorConfig{
			CUDALibPath:        "",             // Auto-discover system CUDA
			AdditionalCUDALibs: v.CUDALibPaths, // Additional CUDA library paths
			SamplingRate:       uint32(v.EBPF.SamplingRate * 100),
			RingBufEnabled:     true,
			PollInterval:       100 * time.Millisecond,
			CleanupInterval:    30 * time.Second,
			AgingThresholdSec:  300,
			DebugLevel:         0,
			ProbeStrategy:      v.ProbeStrategy,
			EnableKprobes:      v.EBPF.EnableKprobes,
			EnableUprobes:      v.EBPF.EnableUprobes,
			FallbackEnabled:    v.EBPF.FallbackEnabled,
			HealthCheckEnabled: v.HealthCheck,
			EnableCUDAUprobe:   true,
			CUDAUprobeBPFPath:  "gpu-ebpf/programs/.output/cuda_runtime_trace.bpf.o",
			CUDAUprobeMode:     "auto",
		}
		log.Printf("[ebpf-monitor] DEBUG: Config created with AdditionalCUDALibs: %v (from v.CUDALibPaths: %v)",
			config.AdditionalCUDALibs, v.CUDALibPaths)
	case *EBPFMonitorConfig:
		config = v
	default:
		// Create default config for other types
		config = DefaultEBPFConfig()
	}

	monitor := &ebpfMonitorImpl{
		config:              config,
		processStats:        make(map[uint32]*ProcessMetrics),
		healthCheckInterval: 10 * time.Second,
		performanceMetrics:  make(map[string]interface{}),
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

	log.Printf("[ebpf-monitor] Starting kernel uprobe monitor")

	// Initialize CUDA Uprobe Monitor (kernel uprobes with ring buffer)
	if e.config.EnableCUDAUprobe {
		if err := e.initCUDAUprobeMonitor(ctx); err != nil {
			log.Printf("[ebpf-monitor] CUDA uprobe monitor initialization failed: %v", err)
		} else {
			log.Printf("[ebpf-monitor] CUDA uprobe monitor initialized (kernel ring buffer mode)")
		}
	}

	e.initialized = true

	// Start background monitoring routines
	e.wg.Add(1)
	go e.healthCheckRoutine(ctx)

	e.wg.Add(1)
	go e.performanceMonitoringRoutine(ctx)

	log.Printf("[ebpf-monitor] Started successfully (cuda_uprobe=%v, mode=%s)",
		e.cudaUprobeEnabled, e.cudaUprobeMonitoringMode)
	return nil
}

// Stop gracefully shuts down the eBPF monitor
func (e *ebpfMonitorImpl) Stop() error {
	if !atomic.CompareAndSwapInt64(&e.started, 1, 0) {
		return nil // Already stopped
	}

	log.Printf("[ebpf-monitor] Initiating graceful shutdown")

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
		log.Printf("[ebpf-monitor] All background routines stopped gracefully")
	case <-time.After(10 * time.Second):
		log.Printf("[ebpf-monitor] Timeout waiting for graceful shutdown, forcing emergency shutdown")
		atomic.StoreInt64(&e.emergencyShutdown, 1)
	}

	// Cleanup resources
	e.mu.Lock()

	// Stop CUDA uprobe monitor
	if e.cudaUprobeMonitor != nil {
		log.Printf("[ebpf-monitor] Stopping CUDA uprobe monitor")
		e.cudaUprobeMonitor.Stop()
		e.cudaUprobeMonitor = nil
		e.cudaUprobeEnabled = false
	}

	if e.initialized {
		e.initialized = false
	}
	e.mu.Unlock()

	// Final statistics
	log.Printf("[ebpf-monitor] Shutdown complete")
	close(e.cleanupDone)

	return nil
}

// GetProcessStats returns current process statistics from all sources.
//
// Sources merged:
//  1. Internal process stats cache
//  2. CUDA uprobe monitor (kernel ring buffer)
func (e *ebpfMonitorImpl) GetProcessStats() map[uint32]*ProcessMetrics {
	e.mu.RLock()
	defer e.mu.RUnlock()

	if !e.initialized {
		return make(map[uint32]*ProcessMetrics)
	}

	// Start with internal cache
	result := make(map[uint32]*ProcessMetrics, len(e.processStats))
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

// IsDeviceMonitoringEnabled returns whether GPU device-internal monitoring is active.
//
// The previous device monitor was removed in Phase 1 (DEAD-01). The four
// kernel-execution Prometheus metrics (loxilb_agent_kernel_*) registered by
// prometheus.go remain as scaffolding so external scrapers do not break, but
// they will emit zero/no samples until Phase 2.1 wires a replacement source.
// This method therefore always returns false.
func (e *ebpfMonitorImpl) IsDeviceMonitoringEnabled() bool {
	return false
}

// GetKernelMetrics returns GPU kernel-execution metrics.
//
// The data source for these metrics was
// removed in Phase 1 (DEAD-01). Phase 2.1 (METRICS-01) will repopulate from a
// replacement source. Until then this returns an empty slice; callers should
// treat the result as "no data available" rather than an error.
func (e *ebpfMonitorImpl) GetKernelMetrics() ([]GPUKernelMetric, error) {
	return nil, nil
}

// healthCheckRoutine performs periodic health checks
func (e *ebpfMonitorImpl) healthCheckRoutine(ctx context.Context) {
	defer e.wg.Done()

	ticker := time.NewTicker(e.healthCheckInterval)
	defer ticker.Stop()

	log.Printf("[ebpf-monitor] Health check routine started (interval=%v)", e.healthCheckInterval)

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
		log.Printf("[ebpf-monitor] Health check: cuda_uprobe=enabled, events=%d",
			uprobeMon.GetEventCount())
	} else {
		log.Printf("[ebpf-monitor] Health check: cuda_uprobe=disabled")
	}

	e.lastHealthCheck = time.Now()
}

// performanceMonitoringRoutine monitors performance metrics
func (e *ebpfMonitorImpl) performanceMonitoringRoutine(ctx context.Context) {
	defer e.wg.Done()

	ticker := time.NewTicker(1 * time.Minute) // Monitor every minute
	defer ticker.Stop()

	log.Printf("[ebpf-monitor] Performance monitoring routine started")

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
			e.updateAndLogPerformanceMetrics()
		}
	}
}

// updateAndLogPerformanceMetrics logs comprehensive performance metrics
func (e *ebpfMonitorImpl) updateAndLogPerformanceMetrics() {
	e.mu.RLock()
	uprobeMon := e.cudaUprobeMonitor
	uprobeEnabled := e.cudaUprobeEnabled
	e.mu.RUnlock()

	if !uprobeEnabled || uprobeMon == nil {
		return
	}

	now := time.Now()
	eventCount := uprobeMon.GetEventCount()

	e.metricsMu.Lock()
	e.performanceMetrics["last_update"] = now
	e.performanceMetrics["cuda_uprobe_events"] = eventCount
	e.performanceMetrics["uptime"] = now.Sub(time.Unix(atomic.LoadInt64(&e.started), 0))
	e.metricsMu.Unlock()

	log.Printf("[ebpf-monitor] Performance: cuda_uprobe_events=%d, uptime=%v",
		eventCount, now.Sub(time.Unix(atomic.LoadInt64(&e.started), 0)))
}

// GetDetailedStatistics returns comprehensive statistics for monitoring
func (e *ebpfMonitorImpl) GetDetailedStatistics() map[string]interface{} {
	e.mu.RLock()
	defer e.mu.RUnlock()

	result := make(map[string]interface{})

	// Basic monitor stats
	result["initialized"] = e.initialized
	result["device_monitoring_enabled"] = false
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

	// Performance metrics
	e.metricsMu.RLock()
	for key, value := range e.performanceMetrics {
		result["perf_"+key] = value
	}
	e.metricsMu.RUnlock()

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
		AdditionalLibPaths: e.config.AdditionalCUDALibs, // Pass configured additional paths
		RingBufSize:        256 * 1024,                  // 256KB ring buffer
		EventChanSize:      4096,
		PollInterval:       10 * time.Millisecond,
	}

	monitor, err := NewCUDAUprobeMonitor(config)
	if err != nil {
		return fmt.Errorf("failed to create CUDA uprobe monitor: %v", err)
	}

	// Start the monitor
	if err := monitor.Start(ctx); err != nil {
		return fmt.Errorf("failed to start CUDA uprobe monitor: %v", err)
	}

	e.cudaUprobeMonitor = monitor
	e.cudaUprobeEnabled = true
	e.cudaUprobeMonitoringMode = "kernel-uprobe"

	log.Printf("[ebpf-monitor] CUDA uprobe monitor started (mode=%s, bpf=%s)",
		e.cudaUprobeMonitoringMode, e.config.CUDAUprobeBPFPath)
	return nil
}

// GetCUDAUprobeStats returns detailed CUDA uprobe statistics
func (e *ebpfMonitorImpl) GetCUDAUprobeStats() map[uint32]*CUDAProcessStats {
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
