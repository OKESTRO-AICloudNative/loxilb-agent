//go:build !linux
// +build !linux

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

// NewNVMLMonitor creates an NVML monitor - returns mock on non-Linux platforms
func NewNVMLMonitor(opts interface{}) (NVMLMonitor, error) {
	slog.Debug("NewNVMLMonitor on non-linux, using mock")

	// Handle *options.Options for compatibility
	if appOpts, ok := opts.(*options.Options); ok {
		slog.Debug("nvml enabled in options", "enabled", appOpts.NVML.Enabled)
	}

	return &mockNVMLMonitor{}, nil
}
