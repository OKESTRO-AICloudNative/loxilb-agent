//go:build !linux

/*
 * Copyright (c) 2024-2026 loxilb-io
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 *
 * Non-Linux stub for the Tier 1 vLLM Marker Monitor. The real implementation
 * lives in vllm_marker_monitor_wrapper.go (//go:build linux). The macOS dev
 * build only needs enough surface to compile pkg/drivers/nvidia without
 * pulling in the kernel-only vLLM marker hookup. Every exported method
 * signature here mirrors the Linux side exactly (BUG-04 / D-18).
 *
 * Phase 7 PLUG-05 Plan C (D-04): relocated from pkg/gpumon/ to
 * pkg/drivers/nvidia/ as the STUB-01 paired counterpart of
 * vllm_marker_monitor_wrapper.go.
 */

package nvidia

import (
	"context"
	"fmt"

	"github.com/prometheus/client_golang/prometheus"
)

// VLLMMarkerMonitorConfig mirrors the fields declared on the Linux side
// (pkg/gpumon/vllm_marker_monitor_wrapper.go:36-41). Keep field-for-field
// identical — callers in cross-platform code construct this struct and
// the compiler reports any drift immediately.
type VLLMMarkerMonitorConfig struct {
	BPFObjectPath string
	LibraryPath   string
	EnableMetrics bool
	InstanceID    string
}

// VLLMMarkerMonitor stub — zero-value struct. Matches the shape of
// CommonProbeMonitor's stub.
type VLLMMarkerMonitor struct{}

// NewVLLMMarkerMonitor is unsupported on non-Linux. Returns (nil, error)
// so Go's nil-check idiom catches the fallthrough at call sites.
func NewVLLMMarkerMonitor(config *VLLMMarkerMonitorConfig) (*VLLMMarkerMonitor, error) {
	return nil, fmt.Errorf("vLLM marker monitor not supported on non-Linux platforms")
}

// Start — returns error on non-Linux (fail-fast contract, matches
// CommonProbeMonitor.Start stub semantics).
func (v *VLLMMarkerMonitor) Start(ctx context.Context) error {
	return fmt.Errorf("not supported on non-Linux platforms")
}

// Stop — idempotent no-op on non-Linux.
func (v *VLLMMarkerMonitor) Stop(ctx context.Context) error { return nil }

// Close — idempotent no-op on non-Linux.
func (v *VLLMMarkerMonitor) Close(ctx context.Context) error { return nil }

// GetMetrics — nil collectors on non-Linux (no Prometheus registration).
func (v *VLLMMarkerMonitor) GetMetrics() []prometheus.Collector { return nil }
