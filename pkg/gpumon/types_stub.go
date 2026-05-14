//go:build !linux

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
	"log/slog"

	"github.com/loxilb-io/loxilb-ebpf-agent/options"
)

// NewEBPFMonitor creates an eBPF monitor - returns mock on non-Linux platforms
func NewEBPFMonitor(opts interface{}) (EBPFMonitor, error) {
	slog.Debug("NewEBPFMonitor on non-linux, using mock")

	// Handle *options.Options for compatibility
	if appOpts, ok := opts.(*options.Options); ok {
		slog.Debug("options received", "sampling_rate", appOpts.EBPF.SamplingRate)
	}

	return &mockEBPFMonitor{}, nil
}

// NewNVMLMonitor DELETED in Phase 7 PLUG-05 Plan A (D-13). See the matching
// note in types_linux.go — the orchestrator consumes NVIDIA via the drivers
// registry; the NVML monitor implementation moved to pkg/drivers/nvidia/.
