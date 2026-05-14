//go:build !linux

/*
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
 */

package nvidia

import (
	"context"
	"fmt"
)

// Stub implementations for vLLM Hello monitoring types on non-Linux platforms.
// VLLMMarkerMonitor stubs live in vllm_marker_monitor_wrapper_stub.go (D-17).
// Phase 7 PLUG-05 Plan C (D-04): relocated from pkg/gpumon/ to pkg/drivers/nvidia/
// as the STUB-01 paired counterpart of vllm_hello_monitor.go.

// VLLMHelloMonitor stub
type VLLMHelloMonitor struct{}

// VLLMHelloMetrics stub
type VLLMHelloMetrics struct{}

// VLLMHelloMonitorConfig stub
type VLLMHelloMonitorConfig struct {
	BPFObjectPath string
	LibraryPath   string
	EnableMetrics bool
}

// NewVLLMHelloMonitor stub
func NewVLLMHelloMonitor(cfg *VLLMHelloMonitorConfig) (*VLLMHelloMonitor, error) {
	return nil, fmt.Errorf("vLLM monitoring not supported on non-Linux platforms")
}

// NewVLLMHelloMetrics stub
func NewVLLMHelloMetrics(namespace string) *VLLMHelloMetrics {
	return &VLLMHelloMetrics{}
}

// VLLMHelloMonitor stub methods
func (m *VLLMHelloMonitor) Start(ctx context.Context) error {
	return fmt.Errorf("not supported on non-Linux platforms")
}

func (m *VLLMHelloMonitor) Stop() error {
	// Silent no-op on non-Linux
	return nil
}

// VLLMHelloMetrics stub methods
func (m *VLLMHelloMetrics) Register() error {
	return nil // Silent no-op on non-Linux
}

func (m *VLLMHelloMetrics) Unregister() {
	// Silent no-op
}
