/*
 * Copyright (c) 2024 loxilb-io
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
	"time"
)

// GPUMetrics represents device-level GPU metrics
type GPUMetrics struct {
	DeviceID           int     `json:"device_id"`
	DeviceName         string  `json:"device_name"`
	Temperature        int32   `json:"temperature_c"`
	PowerUsage         uint32  `json:"power_usage_mw"`
	MemoryTotal        uint64  `json:"memory_total_bytes"`
	MemoryUsed         uint64  `json:"memory_used_bytes"`
	MemoryFree         uint64  `json:"memory_free_bytes"`
	GPUUtilization     uint32  `json:"gpu_utilization_pct"`
	MemoryUtilization  uint32  `json:"memory_utilization_pct"`
	IsThrottling       bool    `json:"is_throttling"`
	ECCErrors          uint64  `json:"ecc_errors"`
	ClockSM            uint32  `json:"clock_sm_mhz"`
	ClockMemory        uint32  `json:"clock_memory_mhz"`
	LastUpdate         time.Time `json:"last_update"`
}

// ProcessMetrics represents per-process GPU usage metrics
type ProcessMetrics struct {
	PID                uint32    `json:"pid"`
	ProcessName        string    `json:"process_name"`
	GPUMemoryAllocated uint64    `json:"gpu_memory_allocated_bytes"`
	KernelLaunches     uint64    `json:"kernel_launches"`
	GPUTime            uint64    `json:"gpu_time_us"`
	GPUDeviceID        int       `json:"gpu_device_id"`
	PodName            string    `json:"pod_name,omitempty"`
	Namespace          string    `json:"namespace,omitempty"`
	ContainerID        string    `json:"container_id,omitempty"`
	LastUpdate         time.Time `json:"last_update"`
}

// HealthScore represents composite health scoring for routing decisions
type HealthScore struct {
	Overall        float64   `json:"overall"`         // 0.0-1.0, 1.0 = healthy
	GPU            float64   `json:"gpu"`             // GPU utilization factor
	Memory         float64   `json:"memory"`          // Available memory factor
	Temperature    float64   `json:"temperature"`     // Thermal state factor
	Throttling     bool      `json:"throttling"`      // Throttling detected
	ErrorRate      float64   `json:"error_rate"`      // ECC errors, retries
	Recommendation string    `json:"recommendation"`  // ROUTE_HERE, AVOID, DO_NOT_ROUTE
	LastUpdate     time.Time `json:"last_update"`
}

// EBPFMonitor interface for eBPF data plane monitoring
type EBPFMonitor interface {
	Start(ctx context.Context) error
	Stop() error
	GetProcessStats() map[uint32]*ProcessMetrics
}

// NVMLMonitor interface for NVML device monitoring
type NVMLMonitor interface {
	Start(ctx context.Context) error
	Stop() error
	GetDeviceStats() map[int]*GPUMetrics
	GetDeviceCount() int
}

// PrometheusExporter interface for metrics export
type PrometheusExporter interface {
	Start(ctx context.Context) error
	Stop() error
	UpdateMetrics(gpuMetrics map[int]*GPUMetrics, processMetrics map[uint32]*ProcessMetrics)
}

// GRPCServer interface for API server
type GRPCServer interface {
	Start(ctx context.Context) error
	Stop() error
}

// Mock implementations for development/testing (real implementations in separate files)

type mockEBPFMonitor struct{}

// NewEBPFMonitor creates an eBPF monitor - uses real implementation on Linux if available
func NewEBPFMonitor(opts interface{}) (EBPFMonitor, error) {
	// Try real implementation first (on Linux with eBPF support)
	if config, ok := opts.(*EBPFMonitorConfig); ok {
		return NewEBPFMonitorReal(config)
	}
	// Fall back to mock for development/testing
	return &mockEBPFMonitor{}, nil
}

func (m *mockEBPFMonitor) Start(ctx context.Context) error {
	return nil
}

func (m *mockEBPFMonitor) Stop() error {
	return nil
}

func (m *mockEBPFMonitor) GetProcessStats() map[uint32]*ProcessMetrics {
	return make(map[uint32]*ProcessMetrics)
}

type mockNVMLMonitor struct{}

// NewNVMLMonitor creates an NVML monitor - uses real implementation on Linux if available
func NewNVMLMonitor(opts interface{}) (NVMLMonitor, error) {
	// Try real implementation first (on Linux with NVML)
	if config, ok := opts.(*NVMLConfig); ok {
		return NewNVMLMonitorReal(config)
	}
	// Fall back to mock for development/testing
	return &mockNVMLMonitor{}, nil
}

func (m *mockNVMLMonitor) Start(ctx context.Context) error {
	return nil
}

func (m *mockNVMLMonitor) Stop() error {
	return nil
}

func (m *mockNVMLMonitor) GetDeviceStats() map[int]*GPUMetrics {
	return make(map[int]*GPUMetrics)
}

func (m *mockNVMLMonitor) GetDeviceCount() int {
	return 0
}

type mockPrometheusExporter struct{}

func (e *mockPrometheusExporter) Start(ctx context.Context) error {
	return nil
}

func (e *mockPrometheusExporter) Stop() error {
	return nil
}

func (e *mockPrometheusExporter) UpdateMetrics(gpuMetrics map[int]*GPUMetrics, processMetrics map[uint32]*ProcessMetrics) {
}

type mockGRPCServer struct{}

func (s *mockGRPCServer) Start(ctx context.Context) error {
	return nil
}

func (s *mockGRPCServer) Stop() error {
	return nil
}