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

// ebpfMonitorImpl implements EBPFMonitor with shared memory approach
type ebpfMonitorImpl struct {
	config                  *EBPFMonitorConfig
	initialized             bool
	deviceMonitoringEnabled bool
	processStats            map[uint32]*ProcessMetrics
	mu                      sync.RWMutex
	wg                      sync.WaitGroup

	// Replace file-based components with shared memory
	sharedMemorySubscriber *SharedMemorySubscriber
	subscriberConfig       *SharedMemorySubscriberConfig

	// CUDA Uprobe Monitor (kernel uprobes with ring buffer - Phase 2)
	cudaUprobeMonitor        *CUDAUprobeMonitor
	cudaUprobeEnabled        bool
	cudaUprobeMonitoringMode string // "kernel-uprobe", "bpftime-shm", "hybrid"

	// Production features
	started             int64 // atomic
	healthCheckInterval time.Duration
	lastHealthCheck     time.Time
	memoryLeakThreshold uint64
	performanceMetrics  map[string]interface{}
	metricsMu           sync.RWMutex

	// Lifecycle management
	stopCh            chan struct{}
	cleanupDone       chan struct{}
	emergencyShutdown int64 // atomic flag for emergency shutdown
}

// NewEBPFMonitorReal creates a new eBPF monitor with shared memory support
func NewEBPFMonitorReal(opts interface{}) (EBPFMonitor, error) {
	var config *EBPFMonitorConfig

	// Handle both options.Options and direct EBPFMonitorConfig (same pattern as existing code)
	switch v := opts.(type) {
	case *options.Options:
		// Convert application options to monitor config
		config = &EBPFMonitorConfig{
			CUDALibPath:        "",             // Auto-discover system CUDA
			AdditionalCUDALibs: v.CUDALibPaths, // NEW: Additional CUDA library paths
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

	// Production-ready subscriber configuration
	subscriberConfig := &SharedMemorySubscriberConfig{
		CleanupIntervalSeconds:   30,
		MemoryThresholdMB:        200,   // Increased for production
		MaxConsumerLagEvents:     16384, // Increased buffer
		HeartbeatIntervalSeconds: 5,     // More frequent heartbeats
		EnableAutoCleanup:        true,
		EnableMemoryTracking:     true,
		EnablePerformanceMetrics: true,
	}

	monitor := &ebpfMonitorImpl{
		config:              config,
		processStats:        make(map[uint32]*ProcessMetrics),
		subscriberConfig:    subscriberConfig,
		healthCheckInterval: 10 * time.Second,  // Reduced from 30s for faster response
		memoryLeakThreshold: 500 * 1024 * 1024, // 500MB threshold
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

	log.Printf("[ebpf-monitor] Starting with dual-mode monitoring (uprobe + shared memory)")

	// Phase 2: Initialize CUDA Uprobe Monitor (kernel uprobes with ring buffer)
	if e.config.EnableCUDAUprobe && e.config.CUDAUprobeMode != "bpftime-only" {
		if err := e.initCUDAUprobeMonitor(ctx); err != nil {
			log.Printf("[ebpf-monitor] ⚠️  CUDA uprobe monitor initialization failed: %v", err)
			log.Printf("[ebpf-monitor] Falling back to bpftime shared memory mode")
		} else {
			log.Printf("[ebpf-monitor] ✅ CUDA uprobe monitor initialized (kernel ring buffer mode)")
		}
	}

	// Initialize shared memory subscriber
	subscriber, err := NewSharedMemorySubscriber(e.subscriberConfig)
	if err != nil {
		// Shared memory not available - gracefully degrade to no device monitoring
		log.Printf("[ebpf-monitor] ⚠️  Shared memory producer not detected: %v", err)
		log.Printf("[ebpf-monitor] This is normal if GPU device monitor isn't running yet")
		log.Printf("[ebpf-monitor] To enable GPU device monitoring:")
		log.Printf("[ebpf-monitor]   1. Build producer: make -C gpu-ebpf ENABLE_GPU_DEVICE=1")
		log.Printf("[ebpf-monitor]   2. Start producer: sudo LD_PRELOAD=~/.bpftime/libbpftime-syscall-server.so ./gpu_device_monitor &")
		log.Printf("[ebpf-monitor] Continuing in process-monitoring-only mode...")

		e.sharedMemorySubscriber = nil
		e.initialized = true
		e.deviceMonitoringEnabled = false

		log.Printf("[ebpf-monitor] ✅ Started successfully (device_monitoring=false, process_monitoring=true)")
		return nil
	}

	e.sharedMemorySubscriber = subscriber
	e.initialized = true

	// Check if GPU device monitoring should be enabled
	if e.config.EnableGPUDeviceReader {
		// Test shared memory availability
		stats := subscriber.GetProductionStatistics()
		if stats != nil {
			producerHealthy := stats["producer_healthy"].(bool)
			log.Printf("[ebpf-monitor] Producer health check: healthy=%v, stats=%+v", producerHealthy, stats)
			if producerHealthy {
				log.Printf("[ebpf-monitor] ✅ Shared memory producer detected and healthy")
				e.deviceMonitoringEnabled = true
			} else {
				log.Printf("[ebpf-monitor] ⚠️ Shared memory producer not healthy, device monitoring disabled")
				log.Printf("[ebpf-monitor] This usually means the producer hasn't sent a heartbeat in 60s")
				log.Printf("[ebpf-monitor] Check if gpu_device_monitor is running and active")
				e.deviceMonitoringEnabled = false
			}
		} else {
			log.Printf("[ebpf-monitor] ⚠️ Could not get production statistics")
			e.deviceMonitoringEnabled = false
		}
	}

	// Start background monitoring routines
	e.wg.Add(1)
	go e.healthCheckRoutine(ctx)

	e.wg.Add(1)
	go e.performanceMonitoringRoutine(ctx)

	// Note: Removed reconnectRoutine - healthCheckRoutine now handles all recovery
	// This eliminates race conditions and simplifies the state machine

	// Start enhanced polling with production parameters
	if e.deviceMonitoringEnabled && e.sharedMemorySubscriber != nil {
		pollInterval := 100 * time.Millisecond // High frequency for production
		maxEventsPerPoll := 1000               // Process up to 1000 events per poll

		e.sharedMemorySubscriber.StartPolling(pollInterval, maxEventsPerPoll)
		log.Printf("[ebpf-monitor] Started polling (interval=%v, max_events=%d)",
			pollInterval, maxEventsPerPoll)
	}

	log.Printf("[ebpf-monitor] ✅ Started successfully (device_monitoring=%v, cuda_uprobe=%v, mode=%s)",
		e.deviceMonitoringEnabled, e.cudaUprobeEnabled, e.cudaUprobeMonitoringMode)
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

	// Stop CUDA uprobe monitor (Phase 2)
	if e.cudaUprobeMonitor != nil {
		log.Printf("[ebpf-monitor] Stopping CUDA uprobe monitor")
		e.cudaUprobeMonitor.Stop()
		e.cudaUprobeMonitor = nil
		e.cudaUprobeEnabled = false
	}

	// Stop shared memory subscriber (Phase 1 - bpftime)
	if e.sharedMemorySubscriber != nil {
		if err := e.sharedMemorySubscriber.Close(); err != nil {
			log.Printf("[ebpf-monitor] Error closing shared memory subscriber: %v", err)
		}
		e.sharedMemorySubscriber = nil
	}

	if e.initialized {
		e.initialized = false
		e.deviceMonitoringEnabled = false
	}
	e.mu.Unlock()

	// Final statistics
	log.Printf("[ebpf-monitor] ✅ Shutdown complete")
	close(e.cleanupDone)

	return nil
}

// GetProcessStats returns current process statistics from all sources
// Merges data from:
// 1. CUDA uprobe monitor (kernel ring buffer - Phase 2)
// 2. Shared memory subscriber (bpftime - Phase 1)
// 3. Internal process stats cache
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

	// Merge CUDA uprobe stats (Phase 2 - kernel ring buffer)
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

// IsDeviceMonitoringEnabled returns whether device monitoring is active
func (e *ebpfMonitorImpl) IsDeviceMonitoringEnabled() bool {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.deviceMonitoringEnabled
}

// GetKernelMetrics returns GPU kernel metrics using shared memory approach
func (e *ebpfMonitorImpl) GetKernelMetrics() ([]GPUKernelMetric, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()

	if !e.deviceMonitoringEnabled {
		return nil, nil
	}

	if e.sharedMemorySubscriber == nil {
		return nil, fmt.Errorf("enhanced shared memory subscriber not available")
	}

	// Use shared memory approach instead of file-based
	metrics, err := e.sharedMemorySubscriber.GetKernelMetrics()
	if err != nil {
		return nil, fmt.Errorf("failed to get kernel metrics from shared memory: %v", err)
	}

	// Update performance metrics
	e.updatePerformanceMetrics(len(metrics))

	return metrics, nil
}

// sharedMemoryReconnectRoutine attempts to reconnect to shared memory when it becomes available
func (e *ebpfMonitorImpl) sharedMemoryReconnectRoutine(ctx context.Context) {
	defer e.wg.Done()

	retryInterval := 30 * time.Second // Check every 30 seconds
	ticker := time.NewTicker(retryInterval)
	defer ticker.Stop()

	log.Printf("[ebpf-monitor] 🔄 Shared memory reconnection routine started (checking every %v)", retryInterval)
	attemptCount := 0

	for {
		select {
		case <-ctx.Done():
			log.Printf("[ebpf-monitor] Shared memory reconnection routine stopped")
			return
		case <-e.stopCh:
			return
		case <-ticker.C:
			// Check if device monitoring is already enabled
			e.mu.RLock()
			alreadyEnabled := e.deviceMonitoringEnabled
			e.mu.RUnlock()

			if alreadyEnabled {
				// Device monitoring already active, stop trying
				log.Printf("[ebpf-monitor] ✅ Device monitoring already active, stopping reconnection routine")
				return
			}

			attemptCount++

			// Try to reconnect or check health of existing subscriber
			e.mu.Lock()
			existingSubscriber := e.sharedMemorySubscriber
			e.mu.Unlock()

			var subscriber *SharedMemorySubscriber
			var err error

			if existingSubscriber != nil {
				// We have a subscriber, check if producer is now healthy
				stats := existingSubscriber.GetProductionStatistics()
				if stats != nil && stats["producer_healthy"].(bool) {
					// Existing subscriber is now healthy, reset position to skip old events
					if err := existingSubscriber.ResetToCurrentPosition(); err != nil {
						log.Printf("[ebpf-monitor] ⚠️ Failed to reset consumer position: %v", err)
						continue
					}
					subscriber = existingSubscriber
					log.Printf("[ebpf-monitor] 🎉 Existing subscriber detected healthy producer and reset to current position!")
				} else {
					// Still unhealthy
					if attemptCount%10 == 0 {
						log.Printf("[ebpf-monitor] 🔍 Still waiting for GPU device monitor producer (attempt %d)...", attemptCount)
					}
					continue
				}
			} else {
				// No subscriber yet, try to create one
				subscriber, err = NewSharedMemorySubscriber(e.subscriberConfig)
				if err != nil {
					if attemptCount%10 == 0 {
						log.Printf("[ebpf-monitor] 🔍 Still waiting for GPU device monitor producer (attempt %d)...", attemptCount)
					}
					continue
				}
			}

			// Successfully have a healthy subscriber!
			e.mu.Lock()
			if existingSubscriber == nil {
				e.sharedMemorySubscriber = subscriber
			}
			e.deviceMonitoringEnabled = true
			e.mu.Unlock()

			// Start polling
			pollInterval := 100 * time.Millisecond
			maxEventsPerPoll := 1000
			subscriber.StartPolling(pollInterval, maxEventsPerPoll)

			log.Printf("[ebpf-monitor] 🎉 GPU device monitoring now ENABLED (started polling)")
			return
		}
	}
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

// performHealthCheck checks system health and takes corrective action
// This routine now handles ALL state transitions:
// - Initial connection attempts (when subscriber is nil)
// - Producer health monitoring (when subscriber exists)
// - Automatic recovery from producer failures
func (e *ebpfMonitorImpl) performHealthCheck() {
	e.mu.RLock()
	subscriber := e.sharedMemorySubscriber
	enableGPUReader := e.config.EnableGPUDeviceReader
	e.mu.RUnlock()

	// Case 1: No subscriber exists - try to create one
	if subscriber == nil && enableGPUReader {
		newSubscriber, err := NewSharedMemorySubscriber(e.subscriberConfig)
		if err != nil {
			// Shared memory not available yet - this is normal
			return
		}

		// Check if new subscriber is healthy
		stats := newSubscriber.GetProductionStatistics()
		if stats == nil || !stats["producer_healthy"].(bool) {
			// Producer not healthy, close subscriber and wait
			newSubscriber.Close()
			return
		}

		// Success! We have a healthy connection
		e.mu.Lock()
		e.sharedMemorySubscriber = newSubscriber
		e.deviceMonitoringEnabled = true
		e.mu.Unlock()

		// Start polling
		pollInterval := 100 * time.Millisecond
		maxEventsPerPoll := 1000
		newSubscriber.StartPolling(pollInterval, maxEventsPerPoll)

		log.Printf("[ebpf-monitor] 🎉 Connected to GPU device monitor and started polling")
		return
	}

	// Case 2: Subscriber exists - monitor its health
	if subscriber == nil {
		return
	}

	stats := subscriber.GetProductionStatistics()
	if stats == nil {
		log.Printf("[ebpf-monitor] ⚠️ Unable to get production statistics during health check")
		return
	}

	// Check memory usage
	memoryUsageMB := stats["memory_usage_mb"].(uint64)
	if memoryUsageMB > e.memoryLeakThreshold/(1024*1024) {
		log.Printf("[ebpf-monitor] 🚨 Memory usage critical: %d MB (threshold: %d MB)",
			memoryUsageMB, e.memoryLeakThreshold/(1024*1024))
	}

	// Check producer health
	producerHealthy := stats["producer_healthy"].(bool)
	e.mu.RLock()
	wasEnabled := e.deviceMonitoringEnabled
	e.mu.RUnlock()

	if !producerHealthy {
		if wasEnabled {
			log.Printf("[ebpf-monitor] ⚠️ Producer became unhealthy, disabling device monitoring and stopping polling")
			e.mu.Lock()
			e.deviceMonitoringEnabled = false
			e.mu.Unlock()

			// Stop polling to avoid wasting CPU
			if subscriber.IsPolling() {
				subscriber.StopPolling()
			}
		}
	} else {
		// Producer is healthy
		if !wasEnabled {
			// Producer recovered! Reset to current position and re-enable
			log.Printf("[ebpf-monitor] 🎉 Producer recovered! Resetting consumer position...")
			if err := subscriber.ResetToCurrentPosition(); err != nil {
				log.Printf("[ebpf-monitor] ⚠️ Failed to reset position: %v", err)
			} else {
				e.mu.Lock()
				e.deviceMonitoringEnabled = true
				e.mu.Unlock()

				// Restart polling if not already active
				if !subscriber.IsPolling() {
					pollInterval := 100 * time.Millisecond
					maxEventsPerPoll := 1000
					subscriber.StartPolling(pollInterval, maxEventsPerPoll)
					log.Printf("[ebpf-monitor] ✅ Device monitoring re-enabled and polling restarted")
				} else {
					log.Printf("[ebpf-monitor] ✅ Device monitoring re-enabled (polling already active)")
				}
			}
		}
	}

	// Check consumer lag
	if stats["consumer_lagging"].(bool) {
		log.Printf("[ebpf-monitor] ⚠️ Consumer lagging behind producer")
	}

	// Log health summary
	log.Printf("[ebpf-monitor] Health check: mem=%dMB, events_read=%v, producer_healthy=%v, consumer_lagging=%v",
		memoryUsageMB, stats["events_read"], stats["producer_healthy"], stats["consumer_lagging"])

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

// updatePerformanceMetrics updates performance tracking
func (e *ebpfMonitorImpl) updatePerformanceMetrics(kernelMetricsCount int) {
	e.metricsMu.Lock()
	defer e.metricsMu.Unlock()

	now := time.Now()
	e.performanceMetrics["last_update"] = now
	e.performanceMetrics["kernel_metrics_count"] = kernelMetricsCount
	e.performanceMetrics["uptime"] = now.Sub(time.Unix(atomic.LoadInt64(&e.started), 0))
}

// updateAndLogPerformanceMetrics logs comprehensive performance metrics
func (e *ebpfMonitorImpl) updateAndLogPerformanceMetrics() {
	e.mu.RLock()
	subscriber := e.sharedMemorySubscriber
	e.mu.RUnlock()

	if subscriber == nil {
		return
	}

	stats := subscriber.GetProductionStatistics()
	if stats == nil {
		return
	}

	e.metricsMu.Lock()
	// Merge subscriber stats with our performance metrics
	for key, value := range stats {
		e.performanceMetrics[key] = value
	}
	e.metricsMu.Unlock()

	// Log key performance indicators
	log.Printf("[ebpf-monitor] Performance: events/min=%.1f, memory=%dMB, avg_processing=%v, cached_metrics=%d",
		float64(stats["events_read"].(uint64))/time.Since(e.lastHealthCheck).Minutes(),
		stats["memory_usage_mb"],
		stats["avg_processing_time"],
		stats["cached_metrics"])
}

// GetDetailedStatistics returns comprehensive statistics for monitoring
func (e *ebpfMonitorImpl) GetDetailedStatistics() map[string]interface{} {
	e.mu.RLock()
	defer e.mu.RUnlock()

	result := make(map[string]interface{})

	// Basic monitor stats
	result["initialized"] = e.initialized
	result["device_monitoring_enabled"] = e.deviceMonitoringEnabled
	result["process_stats_count"] = len(e.processStats)
	result["last_health_check"] = e.lastHealthCheck
	result["monitoring_mode"] = e.cudaUprobeMonitoringMode

	// CUDA uprobe stats (Phase 2)
	result["cuda_uprobe_enabled"] = e.cudaUprobeEnabled
	if e.cudaUprobeMonitor != nil {
		result["cuda_uprobe_events"] = e.cudaUprobeMonitor.GetEventCount()
		result["cuda_uprobe_initialized"] = e.cudaUprobeMonitor.IsInitialized()
		result["cuda_uprobe_active_allocs"] = len(e.cudaUprobeMonitor.GetActiveAllocations())
	}

	// Shared memory subscriber stats (Phase 1 - bpftime)
	if e.sharedMemorySubscriber != nil {
		subscriberStats := e.sharedMemorySubscriber.GetProductionStatistics()
		if subscriberStats != nil {
			for key, value := range subscriberStats {
				result["subscriber_"+key] = value
			}
		}
	}

	// Performance metrics
	e.metricsMu.RLock()
	for key, value := range e.performanceMetrics {
		result["perf_"+key] = value
	}
	e.metricsMu.RUnlock()

	return result
}

// IsHealthy returns whether the enhanced monitor is operating normally
func (e *ebpfMonitorImpl) IsHealthy() bool {
	e.mu.RLock()
	defer e.mu.RUnlock()

	if !e.initialized || e.sharedMemorySubscriber == nil {
		return false
	}

	stats := e.sharedMemorySubscriber.GetProductionStatistics()
	if stats == nil {
		return false
	}

	// Health criteria
	producerHealthy := stats["producer_healthy"].(bool)
	memoryUsageOK := stats["memory_usage_mb"].(uint64) < e.memoryLeakThreshold/(1024*1024)
	notLagging := !stats["consumer_lagging"].(bool)

	return producerHealthy && memoryUsageOK && notLagging
}

// ForceCleanup performs emergency cleanup (useful for production operations)
func (e *ebpfMonitorImpl) ForceCleanup() error {
	e.mu.RLock()
	subscriber := e.sharedMemorySubscriber
	e.mu.RUnlock()

	if subscriber == nil {
		return fmt.Errorf("shared memory subscriber not available")
	}

	log.Printf("[ebpf-monitor] Performing forced cleanup")

	// This will trigger the cleanup routine immediately
	stats := subscriber.GetProductionStatistics()
	if stats != nil {
		log.Printf("[ebpf-monitor] Pre-cleanup stats: %+v", stats)
	}

	// The subscriber's internal cleanup will handle memory deallocation
	return nil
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
// CUDA Uprobe Monitor Integration (Phase 2)
// Uses kernel uprobes with ring buffer - NO shared memory IPC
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

	// Determine monitoring mode
	if e.config.CUDAUprobeMode == "kernel-only" {
		e.cudaUprobeMonitoringMode = "kernel-uprobe"
	} else {
		e.cudaUprobeMonitoringMode = "hybrid" // Both kernel uprobe and bpftime
	}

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
