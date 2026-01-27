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
	"log"

	"github.com/loxilb-io/loxilb-ebpf-agent/options"
)

// NewEBPFMonitor creates an eBPF monitor - returns mock on non-Linux platforms
func NewEBPFMonitor(opts interface{}) (EBPFMonitor, error) {
	log.Printf("[TRACE] NewEBPFMonitor called on non-Linux platform, using mock")

	// Handle *options.Options for compatibility
	if appOpts, ok := opts.(*options.Options); ok {
		log.Printf("[TRACE] Options received: sampling_rate=%.2f", appOpts.EBPF.SamplingRate)
	}

	return &mockEBPFMonitor{}, nil
}

// NewNVMLMonitor creates an NVML monitor - returns mock on non-Linux platforms
func NewNVMLMonitor(opts interface{}) (NVMLMonitor, error) {
	log.Printf("[TRACE] NewNVMLMonitor called on non-Linux platform, using mock")

	// Handle *options.Options for compatibility
	if appOpts, ok := opts.(*options.Options); ok {
		log.Printf("[TRACE] NVML enabled in options: %v", appOpts.NVML.Enabled)
	}

	return &mockNVMLMonitor{}, nil
}
