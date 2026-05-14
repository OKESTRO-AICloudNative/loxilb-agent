//go:build linux

/*
 * vllm_marker_monitor_wrapper.go: Wrapper for vLLM Production Marker Monitor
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
 * This wrapper bridges the aimon/vllm package marker monitor with the
 * NVIDIA driver package for seamless integration.
 *
 * Phase 7 PLUG-05 Plan C (D-04): relocated from pkg/gpumon/ to
 * pkg/drivers/nvidia/. The wrapper is NVIDIA-internal; the orchestrator
 * reaches its lifecycle via NVIDIADriver methods (StartVLLMMarkerMonitor,
 * etc.). pkg/aimon/vllm (the upstream marker monitor) is UNTOUCHED per
 * Landmine 7.
 */

package nvidia

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/aimon/vllm"
	"github.com/prometheus/client_golang/prometheus"
)

// VLLMMarkerMonitorConfig holds configuration for the vLLM production marker monitor
type VLLMMarkerMonitorConfig struct {
	BPFObjectPath string // Path to vllm_marker_uprobe.o
	LibraryPath   string // Path to libvllm_markers.so
	EnableMetrics bool   // Enable Prometheus metrics
	InstanceID    string // Node instance identifier
}

// VLLMMarkerMonitor wraps the aimon vLLM marker monitor for gpumon integration
type VLLMMarkerMonitor struct {
	monitor *vllm.VLLMMarkerMonitor
	config  *VLLMMarkerMonitorConfig
}

// NewVLLMMarkerMonitor creates a new vLLM production marker monitor instance
func NewVLLMMarkerMonitor(config *VLLMMarkerMonitorConfig) (*VLLMMarkerMonitor, error) {
	slog.Info("[vllm-marker] Initializing vLLM production marker monitor...")
	slog.Debug("[vllm-marker] Configuration",
		"bpf_object", config.BPFObjectPath,
		"library", config.LibraryPath)

	// Create the underlying aimon vLLM marker monitor
	aimonConfig := &vllm.VLLMMarkerMonitorConfig{
		MarkerLibPath: config.LibraryPath,
		BPFObjPath:    config.BPFObjectPath,
		EventChanSize: 10000, // Event channel buffer
	}

	aimonMonitor := vllm.NewVLLMMarkerMonitor(aimonConfig)

	// Set instance ID if provided
	if config.InstanceID != "" {
		aimonMonitor.SetInstanceID(config.InstanceID)
		slog.Debug("[vllm-marker] Instance ID set", "instance_id", config.InstanceID)
	}

	// Initialize immediately so metrics are available for registration
	if err := aimonMonitor.Initialize(context.Background()); err != nil {
		return nil, fmt.Errorf("failed to initialize vLLM marker monitor: %w", err)
	}

	wrapper := &VLLMMarkerMonitor{
		monitor: aimonMonitor,
		config:  config,
	}

	slog.Info("[vllm-marker] ✅ vLLM production marker monitor created")
	return wrapper, nil
}

// Start begins monitoring vLLM marker events
func (v *VLLMMarkerMonitor) Start(ctx context.Context) error {
	slog.Info("[vllm-marker] Starting vLLM production marker monitor...")

	// Start event processing (Initialize was already called in NewVLLMMarkerMonitor)
	if err := v.monitor.Start(ctx); err != nil {
		return fmt.Errorf("failed to start vLLM marker monitor: %w", err)
	}

	slog.Info("[vllm-marker] ✅ vLLM production marker monitor started")
	slog.Info("[vllm-marker] Monitoring 20+ marker functions for full inference lifecycle")
	slog.Info("[vllm-marker] Events: request_arrive, schedule_*, prefill_*, decode_*, forward_*, sample_*, kv_cache_*")

	return nil
}

// Stop halts the monitor
func (v *VLLMMarkerMonitor) Stop(ctx context.Context) error {
	if v.monitor != nil {
		return v.monitor.Stop(ctx)
	}
	return nil
}

// Close cleans up resources. Delegates to Stop — they are
// behaviourally identical (IN-06, 07-REVIEW.md).
func (v *VLLMMarkerMonitor) Close(ctx context.Context) error {
	return v.Stop(ctx)
}

// GetMetrics returns Prometheus collectors for vLLM marker metrics
func (v *VLLMMarkerMonitor) GetMetrics() []prometheus.Collector {
	if v.monitor == nil {
		return nil
	}
	return v.monitor.GetMetrics()
}
