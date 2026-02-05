//go:build !linux
// +build !linux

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

package gpumon

import (
	"context"
	"fmt"
)

// Stub implementations for vLLM monitoring types on non-Linux platforms

// VLLMPhaseMonitor stub
type VLLMPhaseMonitor struct{}

// VLLMMetricsExporter stub
type VLLMMetricsExporter struct{}

// VLLMHelloMonitor stub
type VLLMHelloMonitor struct{}

// VLLMMarkerMonitor stub
type VLLMMarkerMonitor struct{}

// VLLMHelloMetrics stub
type VLLMHelloMetrics struct{}

// VLLMPhaseMetrics stub
type VLLMPhaseMetrics struct{}

// VLLMPhaseSummary stub
type VLLMPhaseSummary struct{}

// VLLMPhaseConfig stub
type VLLMPhaseConfig struct{}

// VLLMMetricsConfig stub
type VLLMMetricsConfig struct {
	Namespace string
}

// VLLMHelloMonitorConfig stub
type VLLMHelloMonitorConfig struct {
	BPFObjectPath string
	LibraryPath   string
	EnableMetrics bool
}

// VLLMMarkerMonitorConfig stub
type VLLMMarkerMonitorConfig struct {
	BPFObjectPath string
	LibraryPath   string
	EnableMetrics bool
}

// NewVLLMPhaseMonitor stub
func NewVLLMPhaseMonitor(cfg interface{}) *VLLMPhaseMonitor {
	return &VLLMPhaseMonitor{}
}

// NewVLLMMetricsExporter stub
func NewVLLMMetricsExporter(monitor *VLLMPhaseMonitor, cfg *VLLMMetricsConfig) *VLLMMetricsExporter {
	return &VLLMMetricsExporter{}
}

// NewVLLMHelloMonitor stub
func NewVLLMHelloMonitor(cfg *VLLMHelloMonitorConfig) (*VLLMHelloMonitor, error) {
	return nil, fmt.Errorf("vLLM monitoring not supported on non-Linux platforms")
}

// NewVLLMMarkerMonitor stub
func NewVLLMMarkerMonitor(cfg *VLLMMarkerMonitorConfig) (*VLLMMarkerMonitor, error) {
	return nil, fmt.Errorf("vLLM monitoring not supported on non-Linux platforms")
}

// NewVLLMHelloMetrics stub
func NewVLLMHelloMetrics(namespace string) *VLLMHelloMetrics {
	return &VLLMHelloMetrics{}
}

// VLLMPhaseMonitor stub methods
func (m *VLLMPhaseMonitor) IsAvailable() bool {
	return false
}

func (m *VLLMPhaseMonitor) Initialize() error {
	return fmt.Errorf("not supported on non-Linux platforms")
}

func (m *VLLMPhaseMonitor) StartPolling() error {
	return fmt.Errorf("not supported on non-Linux platforms")
}

func (m *VLLMPhaseMonitor) Close() error {
	return nil
}

func (m *VLLMPhaseMonitor) GetPrefillMetrics() (*VLLMPhaseMetrics, error) {
	return nil, fmt.Errorf("not supported on non-Linux platforms")
}

func (m *VLLMPhaseMonitor) GetDecodeMetrics() (*VLLMPhaseMetrics, error) {
	return nil, fmt.Errorf("not supported on non-Linux platforms")
}

func (m *VLLMPhaseMonitor) GetRawSummaries() (*VLLMPhaseSummary, *VLLMPhaseSummary) {
	return nil, nil
}

func (m *VLLMPhaseMonitor) GetConfig() (*VLLMPhaseConfig, error) {
	return nil, fmt.Errorf("not supported on non-Linux platforms")
}

func (m *VLLMPhaseMonitor) GetStatistics() (uint64, uint64, uint64) {
	return 0, 0, 0
}

// VLLMMetricsExporter stub methods
func (e *VLLMMetricsExporter) Register() error {
	return nil // Silent no-op on non-Linux
}

func (e *VLLMMetricsExporter) Unregister() {
	// Silent no-op on non-Linux
}

func (e *VLLMMetricsExporter) Update() error {
	return nil // Silent no-op on non-Linux
}

func (e *VLLMMetricsExporter) GetMonitor() *VLLMPhaseMonitor {
	return nil
}

// VLLMHelloMonitor stub methods
func (m *VLLMHelloMonitor) Start(ctx context.Context) error {
	return fmt.Errorf("not supported on non-Linux platforms")
}

func (m *VLLMHelloMonitor) Stop() {
	// Silent no-op
}

// VLLMMarkerMonitor stub methods
func (m *VLLMMarkerMonitor) Start(ctx context.Context) error {
	return fmt.Errorf("not supported on non-Linux platforms")
}

func (m *VLLMMarkerMonitor) Close(ctx context.Context) error {
	return nil
}

// VLLMHelloMetrics stub methods
func (m *VLLMHelloMetrics) Register() error {
	return nil // Silent no-op on non-Linux
}

func (m *VLLMHelloMetrics) Unregister() {
	// Silent no-op
}
