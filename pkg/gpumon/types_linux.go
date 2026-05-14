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

package gpumon

import (
	"fmt"
	"log/slog"

	"github.com/loxilb-io/loxilb-ebpf-agent/options"
)

// NewEBPFMonitor creates an eBPF monitor - uses shared memory implementation on Linux
func NewEBPFMonitor(opts interface{}) (EBPFMonitor, error) {
	slog.Debug("NewEBPFMonitor called", "opts_type", fmt.Sprintf("%T", opts), "approach", "shared memory")

	// Handle *options.Options (from main application)
	if appOpts, ok := opts.(*options.Options); ok {
		slog.Debug("converting options.Options to config", "sampling_rate", appOpts.EBPF.SamplingRate)

		// Use production-ready shared memory monitor
		return NewEBPFMonitorReal(appOpts)
	}

	// Handle direct EBPFMonitorConfig (for backwards compatibility)
	if config, ok := opts.(*EBPFMonitorConfig); ok {
		slog.Debug("using EBPFMonitorConfig directly")
		return NewEBPFMonitorReal(config)
	}

	// Default case - use monitor with default config
	slog.Debug("using default monitor configuration")
	return NewEBPFMonitorReal(opts)
}

// NewNVMLMonitor DELETED in Phase 7 PLUG-05 Plan A (D-13). The NVML monitor
// implementation moved to pkg/drivers/nvidia/ and the orchestrator no longer
// constructs it directly — main.go does drivers.Register("nvidia",
// nvidia.New(opts)) and pkg/gpumon/monitor.go consumes it via
// driversReg.Get("nvidia"). The NVMLConfig / NewNVMLMonitorReal symbols this
// factory used now live in package nvidia.

// Note: NewPrometheusExporter and NewGRPCServer factory functions are defined
// in prometheus.go and grpc.go respectively to keep related code together.
// This file only contains platform-specific factory functions for eBPF and NVML monitors.
