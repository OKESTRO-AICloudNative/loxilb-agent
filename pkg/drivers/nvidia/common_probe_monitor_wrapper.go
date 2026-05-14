//go:build linux

/*
 * common_probe_monitor_wrapper.go: Wrapper for Tier 1 Common Probe Monitor
 * Copyright (c) 2024-2026 loxilb-io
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
 *
 * This wrapper bridges the commonmon package with the NVIDIA driver package
 * for seamless integration of framework-agnostic kernel-level monitoring.
 *
 * Phase 7 PLUG-05 Plan C (D-04): relocated from pkg/gpumon/ to
 * pkg/drivers/nvidia/. The wrapper is NVIDIA-internal; the orchestrator
 * reaches its lifecycle via NVIDIADriver methods (StartCommonProbeMonitor,
 * etc.). pkg/commonmon is UNTOUCHED.
 */

package nvidia

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/loxilb-io/loxilb-ebpf-agent/options"
	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/commonmon"
	"github.com/prometheus/client_golang/prometheus"
)

// CommonProbeMonitorConfig holds configuration for the Tier 1 Common Probe monitor
type CommonProbeMonitorConfig struct {
	// Probe categories to enable
	EnableNetwork   bool
	EnableScheduler bool
	EnableMemory    bool
	EnableThermal   bool

	// PID filter (optional, empty = monitor all processes)
	PIDs []uint32

	// eBPF configuration
	RingBufferSizeMB int
	EventChannelSize int
	SafetyRateLimit  int           // Events per second before safety breaker triggers
	SafetyCooldown   time.Duration // Cooldown period after breaker triggers
	MetricsNamespace string        // Prometheus namespace

	// Paths
	NetworkKprobePath  string
	NetworkSockopsPath string
	// Future: scheduler, memory, thermal BPF paths
}

// CommonProbeMonitor wraps the commonmon package for gpumon integration
type CommonProbeMonitor struct {
	monitor *commonmon.CommonMonitor
	config  *CommonProbeMonitorConfig
}

// NewCommonProbeMonitor creates a new Tier 1 Common Probe monitor instance
func NewCommonProbeMonitor(config *CommonProbeMonitorConfig, opts *options.Options) (*CommonProbeMonitor, error) {
	slog.Info("[common-probe] Initializing Tier 1 Common Probe monitor...")
	slog.Debug("[common-probe] Enabled categories",
		"network", config.EnableNetwork,
		"scheduler", config.EnableScheduler,
		"memory", config.EnableMemory,
		"thermal", config.EnableThermal)

	// Set defaults
	if config.RingBufferSizeMB == 0 {
		config.RingBufferSizeMB = 8
	}
	if config.MetricsNamespace == "" {
		config.MetricsNamespace = "loxilb_agent"
	}

	// Parse probe categories from opts
	enableNetwork := config.EnableNetwork
	enableSched := config.EnableScheduler
	enableMemory := config.EnableMemory
	enableThermal := config.EnableThermal

	// Also check opts.ProbeCategories if provided
	if opts != nil && len(opts.ProbeCategories) > 0 {
		// Reset flags if categories explicitly specified
		enableNetwork = false
		enableSched = false
		enableMemory = false
		enableThermal = false

		for _, category := range opts.ProbeCategories {
			switch category {
			case "network":
				enableNetwork = true
			case "scheduler":
				enableSched = true
			case "memory":
				enableMemory = true
			case "thermal":
				enableThermal = true
			case "all":
				enableNetwork = true
				enableSched = true
				enableMemory = true
				enableThermal = true
			}
		}
	}

	// Create the underlying commonmon monitor
	commonmonConfig := &commonmon.CommonMonitorConfig{
		InstanceID:         opts.InstanceID,
		EnableNetwork:      enableNetwork,
		EnableSched:        enableSched,
		EnableMemory:       enableMemory,
		EnableThermal:      enableThermal,
		RingBufferSizeMB:   config.RingBufferSizeMB,
		TracePIDs:          nil, // Empty = trace all PIDs
		NetworkSampleRate:  0,   // No sampling for network
		SchedSampleRate:    10,  // Sample 1 in 10
		MemorySampleRate:   100, // Sample 1 in 100
		ThermalSampleRate:  10,  // Sample 1 in 10
		MaxEventsPerSec:    10000,
		MaxProbeRuntimeNs:  50000, // 50 microseconds
		MetricsNamespace:   config.MetricsNamespace,
		NetworkKprobePath:  config.NetworkKprobePath, // Pass eBPF paths
		NetworkSockopsPath: config.NetworkSockopsPath,
	}

	commonMonitor, err := commonmon.NewCommonMonitor(commonmonConfig, opts)
	if err != nil {
		return nil, fmt.Errorf("failed to create common monitor: %w", err)
	}

	wrapper := &CommonProbeMonitor{
		monitor: commonMonitor,
		config:  config,
	}

	slog.Info("[common-probe] ✅ Tier 1 Common Probe monitor created")
	return wrapper, nil
}

// Start begins monitoring common probe events
func (c *CommonProbeMonitor) Start(ctx context.Context) error {
	slog.Info("[common-probe] Starting Tier 1 Common Probe monitor...")

	// Start the monitor (categories already configured in NewCommonMonitor)
	if err := c.monitor.Start(); err != nil {
		return fmt.Errorf("failed to start common monitor: %w", err)
	}

	slog.Info("[common-probe] ✅ Tier 1 Common Probe monitor started")

	// Log enabled categories
	if c.config.EnableNetwork {
		slog.Info("[common-probe] ✅ Network probes enabled")
	}
	if c.config.EnableScheduler {
		slog.Info("[common-probe] ✅ Scheduler probes enabled (Phase 3)")
	}
	if c.config.EnableMemory {
		slog.Info("[common-probe] ✅ Memory probes enabled (Phase 4)")
	}
	if c.config.EnableThermal {
		slog.Info("[common-probe] ✅ Thermal probes enabled (Phase 5)")
	}

	slog.Info("[common-probe] Monitoring: Network latency, TCP health, CPU scheduling, memory pressure")

	return nil
}

// Stop halts the monitor
func (c *CommonProbeMonitor) Stop(ctx context.Context) error {
	if c.monitor != nil {
		c.monitor.Stop()
	}
	return nil
}

// Close cleans up resources. Delegates to Stop — they are
// behaviourally identical (IN-06, 07-REVIEW.md).
func (c *CommonProbeMonitor) Close(ctx context.Context) error {
	return c.Stop(ctx)
}

// GetMetrics returns Prometheus collectors for common probe metrics
func (c *CommonProbeMonitor) GetMetrics() []prometheus.Collector {
	if c.monitor == nil {
		return nil
	}
	return c.monitor.Metrics()
}

// GetStats returns current monitoring statistics
func (c *CommonProbeMonitor) GetStats() map[string]interface{} {
	if c.monitor == nil {
		return nil
	}
	stats := c.monitor.GetStats()
	return map[string]interface{}{
		"running":              stats.Running,
		"network_enabled":      stats.NetworkEnabled,
		"sched_enabled":        stats.SchedEnabled,
		"memory_enabled":       stats.MemoryEnabled,
		"thermal_enabled":      stats.ThermalEnabled,
		"traced_pid_count":     stats.TracedPIDCount,
		"safety_breaker_armed": stats.SafetyBreakerArmed,
		"events_total":         stats.EventsTotal,
		"events_dropped":       stats.EventsDropped,
		"events_filtered":      stats.EventsFiltered,
		"bytes_submitted":      stats.BytesSubmitted,
	}
}

// UpdatePIDFilter updates the PID filter for targeted monitoring
func (c *CommonProbeMonitor) UpdatePIDFilter(pids []uint32) error {
	if c.monitor == nil {
		return fmt.Errorf("monitor not initialized")
	}
	return c.monitor.UpdatePIDFilter(pids)
}
