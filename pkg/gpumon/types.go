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
	DeviceID          int       `json:"device_id"`
	DeviceName        string    `json:"device_name"`
	Temperature       int32     `json:"temperature_c"`
	PowerUsage        uint32    `json:"power_usage_mw"`
	MemoryTotal       uint64    `json:"memory_total_bytes"`
	MemoryUsed        uint64    `json:"memory_used_bytes"`
	MemoryFree        uint64    `json:"memory_free_bytes"`
	GPUUtilization    uint32    `json:"gpu_utilization_pct"`
	MemoryUtilization uint32    `json:"memory_utilization_pct"`
	IsThrottling      bool      `json:"is_throttling"`
	ECCErrors         uint64    `json:"ecc_errors"`
	ClockSM           uint32    `json:"clock_sm_mhz"`
	ClockMemory       uint32    `json:"clock_memory_mhz"`
	LastUpdate        time.Time `json:"last_update"`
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

// CUDAProcessStats aggregates CUDA operations per process (from uprobe monitor)
type CUDAProcessStats struct {
	PID                 uint32 `json:"pid"`
	TotalAllocBytes     uint64 `json:"total_alloc_bytes"`
	TotalFreeBytes      uint64 `json:"total_free_bytes"`
	ActiveAllocBytes    uint64 `json:"active_alloc_bytes"` // Current allocated
	AllocCount          uint64 `json:"alloc_count"`
	FreeCount           uint64 `json:"free_count"`
	MemcpyH2DBytes      uint64 `json:"memcpy_h2d_bytes"`
	MemcpyD2HBytes      uint64 `json:"memcpy_d2h_bytes"`
	MemcpyD2DBytes      uint64 `json:"memcpy_d2d_bytes"`
	KernelLaunchCount   uint64 `json:"kernel_launch_count"`
	SyncCount           uint64 `json:"sync_count"`
	TotalSyncDurationNs uint64 `json:"total_sync_duration_ns"`
	LastUpdateNs        uint64 `json:"last_update_ns"`
	DeviceID            uint32 `json:"device_id"`
}

// GPUKernelMetric represents GPU kernel execution metrics.
//
// Populated by Phase 2.1 (METRICS-01a/b/c) from the kernel_agg BPF hash map,
// aggregated per (pid, func_ptr) and resolved to demangled kernel names via
// the kernel_symbolizer (D-06). Values are CPU-side approximations: exec time
// is cudaLaunchKernel -> next stream-sync delta (D-02), not on-device kernel
// execution time (see CUPTI backlog: METRICS-02).
type GPUKernelMetric struct {
	PID             uint32    `json:"pid"`                // Process ID
	DeviceID        uint32    `json:"device_id"`          // GPU device ID
	TotalExecTimeNs uint64    `json:"total_exec_time_ns"` // Sum of observed launch->sync deltas (ns)
	CallCount       uint64    `json:"call_count"`         // Number of observed paired launches
	KernelName      string    `json:"kernel_name"`        // Demangled symbol; "other" if beyond top-K; "kernel_0x<ptr>" on symbolizer miss
	LastUpdated     time.Time `json:"last_updated"`       // Last time this metric was updated
	LastExitTimeNs  uint64    `json:"last_exit_time_ns"`  // METRICS-01c: ns-since-boot when most recent paired sync closed a pending launch for this (pid, kernel)
}

// GPUEventType represents types of GPU events.
//
// The previous event-stream consumer was removed in Phase 1 (DEAD-01). The
// enum and GPUEvent struct are retained as a typed vocabulary for any
// future event source.
type GPUEventType uint32

const (
	GPUEventKernelStart   GPUEventType = 1
	GPUEventKernelEnd     GPUEventType = 2
	GPUEventMemoryAlloc   GPUEventType = 3
	GPUEventMemoryFree    GPUEventType = 4
	GPUEventProcessStart  GPUEventType = 5
	GPUEventProcessEnd    GPUEventType = 6
	GPUEventError         GPUEventType = 7
	GPUEventStatsSnapshot GPUEventType = 8
	GPUEventCleanupMarker GPUEventType = 9
	GPUEventHeartbeat     GPUEventType = 10
)

// GPUEvent represents a GPU event observed from a kernel/userspace probe.
type GPUEvent struct {
	Timestamp  time.Time
	EventType  GPUEventType
	PID        uint32
	DeviceID   uint32
	SequenceID uint32

	// Event-specific data
	KernelName    string
	DurationNs    uint64
	CallCount     uint64
	BlockDim      [3]uint32
	GridDim       [3]uint32
	MemoryAddress uint64
	MemorySize    uint64
	ProcessName   string
}

// EBPFMonitorConfig + DefaultEBPFConfig MOVED in Phase 7 PLUG-05 Plan B
// (D-04 / RESEARCH §Landmine 4). They are NVIDIA-specific CUDA-uprobe
// configuration and now live in pkg/drivers/nvidia/cuda_types.go alongside
// the uprobe code they configure. The orchestrator no longer references this
// config directly — main.go builds the eBPF monitor via
// nvidia.NewEBPFMonitor(opts) and injects it through GPUMonitor.UseEBPFMonitor.

type HealthScore struct {
	Overall        float64   `json:"overall"`        // 0.0-1.0, 1.0 = healthy
	GPU            float64   `json:"gpu"`            // GPU utilization factor
	Memory         float64   `json:"memory"`         // Available memory factor
	Temperature    float64   `json:"temperature"`    // Thermal state factor
	Throttling     bool      `json:"throttling"`     // Throttling detected
	ErrorRate      float64   `json:"error_rate"`     // ECC errors, retries
	Recommendation string    `json:"recommendation"` // ROUTE_HERE, AVOID, DO_NOT_ROUTE
	LastUpdate     time.Time `json:"last_update"`
}

// EBPFMonitor interface DELETED in Phase 7 PLUG-05 Plan B (D-13).
// pkg/probes.ProbeProvider subsumes the kernel-probe contract;
// pkg/drivers/nvidia (cuda_uprobe + gpuebpf) is the NVIDIA-internal
// kernel-metric collection path. The orchestrator consumes it via a local
// structural interface (ebpfKernelMonitor in monitor.go) — pkg/gpumon does
// NOT import pkg/drivers/nvidia (that would be a circular import; nvidia
// already imports gpumon for the shared GPUMetrics / ProcessMetrics /
// GPUKernelMetric / CUDAProcessStats currency types). main.go constructs the
// concrete *ebpfMonitorImpl via nvidia.NewEBPFMonitor(opts) and injects it
// through GPUMonitor.UseEBPFMonitor. The mockEBPFMonitor test double was
// deleted alongside the interface.

// NVMLMonitor interface DELETED in Phase 7 PLUG-05 Plan A (D-13).
// pkg/drivers.DeviceDriver subsumes the contract; pkg/drivers/nvidia.NVIDIADriver
// is the implementation. Orchestrator consumes via driversRegistry.Get("nvidia").
// The NVML monitor implementation (nvmlMonitorImpl) moved to
// pkg/drivers/nvidia/nvml_{linux,stub}.go alongside this interface deletion.

// PrometheusExporter interface for metrics export
type PrometheusExporter interface {
	Start(ctx context.Context) error
	Stop() error
	UpdateMetrics(gpuMetrics map[int]*GPUMetrics, processMetrics map[uint32]*ProcessMetrics, kernelMetrics []GPUKernelMetric, cudaStats map[uint32]*CUDAProcessStats)
}

// GRPCServer interface for API server
type GRPCServer interface {
	Start(ctx context.Context) error
	Stop() error
}

// Mock implementations for development/testing (real implementations in separate files)

// mockEBPFMonitor DELETED in Phase 7 PLUG-05 Plan B (D-13) alongside the
// EBPFMonitor interface. The eBPF monitor implementation moved to
// pkg/drivers/nvidia/; tests that need a fake kernel monitor implement the
// orchestrator's local ebpfKernelMonitor interface (see monitor.go).

// mockNVMLMonitor DELETED in Phase 7 PLUG-05 Plan A (D-13) alongside the
// NVMLMonitor interface. The orchestrator no longer constructs an NVML
// monitor directly — it consumes pkg/drivers.DeviceDriver via the drivers
// registry. Tests that need a fake driver use the pkg/drivers test doubles.

type mockPrometheusExporter struct{}

func (e *mockPrometheusExporter) Start(ctx context.Context) error {
	return nil
}

func (e *mockPrometheusExporter) Stop() error {
	return nil
}

func (e *mockPrometheusExporter) UpdateMetrics(gpuMetrics map[int]*GPUMetrics, processMetrics map[uint32]*ProcessMetrics, kernelMetrics []GPUKernelMetric, cudaStats map[uint32]*CUDAProcessStats) {
}

type mockGRPCServer struct{}

func (s *mockGRPCServer) Start(ctx context.Context) error {
	return nil
}

func (s *mockGRPCServer) Stop() error {
	return nil
}
