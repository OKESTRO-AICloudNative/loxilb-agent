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
	"log"

	"github.com/loxilb-io/loxilb-ebpf-agent/options"
)

// NewEBPFMonitor creates an eBPF monitor - uses shared memory implementation on Linux
func NewEBPFMonitor(opts interface{}) (EBPFMonitor, error) {
	log.Printf("[TRACE] NewEBPFMonitor called with opts type: %T (using shared memory approach)", opts)

	// Handle *options.Options (from main application)
	if appOpts, ok := opts.(*options.Options); ok {
		log.Printf("[TRACE] Converting *options.Options to config (sampling_rate=%.2f)", appOpts.EBPF.SamplingRate)

		// Use production-ready shared memory monitor
		return NewEBPFMonitorReal(appOpts)
	}

	// Handle direct EBPFMonitorConfig (for backwards compatibility)
	if config, ok := opts.(*EBPFMonitorConfig); ok {
		log.Printf("[TRACE] Using EBPFMonitorConfig directly")
		return NewEBPFMonitorReal(config)
	}

	// Default case - use monitor with default config
	log.Printf("[TRACE] Using default monitor configuration")
	return NewEBPFMonitorReal(opts)
}

// NewNVMLMonitor creates an NVML monitor - uses real implementation on Linux
func NewNVMLMonitor(opts interface{}) (NVMLMonitor, error) {
	log.Printf("[TRACE] NewNVMLMonitor called with opts type: %T", opts)

	// Handle *options.Options (from main application)
	if appOpts, ok := opts.(*options.Options); ok {
		log.Printf("[TRACE] Converting *options.Options to *NVMLConfig (enabled=%v)", appOpts.NVML.Enabled)
		if !appOpts.NVML.Enabled {
			log.Printf("[TRACE] NVML disabled in config, using mock")
			return &mockNVMLMonitor{}, nil
		}
		config := &NVMLConfig{
			PollingInterval: appOpts.NVML.PollingInterval,
			DeviceIDs:       nil, // Monitor all devices by default
		}
		return NewNVMLMonitorReal(config)
	}

	// Handle direct *NVMLConfig (from gpumon package)
	if config, ok := opts.(*NVMLConfig); ok {
		log.Printf("[TRACE] Using direct *NVMLConfig")
		return NewNVMLMonitorReal(config)
	}

	// Fall back to mock for development/testing
	log.Printf("[WARN] NewNVMLMonitor: Unknown opts type %T, using mock implementation", opts)
	return &mockNVMLMonitor{}, nil
}

// Note: NewPrometheusExporter and NewGRPCServer factory functions are defined
// in prometheus.go and grpc.go respectively to keep related code together.
// This file only contains platform-specific factory functions for eBPF and NVML monitors.
