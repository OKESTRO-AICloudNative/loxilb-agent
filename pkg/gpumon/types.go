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

	"github.com/loxilb-io/loxilb-ebpf-agent/options"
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

// EBPFMonitorConfig holds configuration for eBPF monitor
type EBPFMonitorConfig struct {
	CUDALibPath        string        // Path to CUDA runtime library
	AdditionalCUDALibs []string      // Additional CUDA library paths (PyTorch, TensorFlow, etc.)
	SamplingRate       uint32        // Sampling rate (1=100%, 100=1%)
	RingBufEnabled     bool          // Enable ring buffer events
	PollInterval       time.Duration // Interval for polling eBPF maps
	CleanupInterval    time.Duration // Fallback cleanup interval
	AgingThresholdSec  uint32        // Fallback aging threshold
	DebugLevel         int           // Debug logging level

	// Production probe strategy configuration
	ProbeStrategy      string // auto, kprobe-only, uprobe-only
	EnableKprobes      bool   // Enable kernel probes
	EnableUprobes      bool   // Enable userspace probes
	FallbackEnabled    bool   // Enable automatic fallback
	HealthCheckEnabled bool   // Enable probe health monitoring
	TraceLevel         int    // eBPF trace level

	// CUDA Uprobe Monitoring (kernel uprobes with ring buffer)
	EnableCUDAUprobe         bool     // Enable CUDA Runtime API monitoring via kernel uprobes
	CUDAUprobeBPFPath        string   // Path to cuda_runtime_trace.bpf.o
	CUDAUprobeLibSearchPaths []string // Phase 5 CONF-01: Tier-2 search list propagated to CUDAUprobeConfig.LibSearchPaths
	CUDAUprobeMode           string   // "auto" or "kernel-only" - default "auto"

	// Phase 2.1 METRICS-01 tunables (env-var override only per D-15; full
	// config lifecycle owned by Phase 5 CONF).
	KernelNameTopK int           // D-12: max distinct (pid, kernel_name) emitted per PID; env LOXILB_AGENT_KERNEL_TOPK. Default 128.
	PendingTTL     time.Duration // D-04: pending_launches drain TTL; env LOXILB_AGENT_KERNEL_PENDING_TTL. Default 30s.
}

// DefaultEBPFConfig returns default eBPF configuration. Path defaults are
// sourced from options.DefaultOptions().Paths so the CONF-01 PathsConfig is the
// single source of truth (Phase 5 D-04 + D-19 backward-compat).
func DefaultEBPFConfig() *EBPFMonitorConfig {
	defaults := options.DefaultOptions()
	return &EBPFMonitorConfig{
		SamplingRate:          1,
		RingBufEnabled:        true,
		PollInterval:          100 * time.Millisecond,
		CleanupInterval:       30 * time.Second,
		AgingThresholdSec:     300,
		DebugLevel:            0,
		ProbeStrategy:         "auto",
		EnableKprobes:         true,
		EnableUprobes:         true,
		FallbackEnabled:       true,
		HealthCheckEnabled:    true,
		TraceLevel:            0,
		// CUDA Uprobe defaults - auto mode tries kernel uprobes first
		EnableCUDAUprobe:         true,
		CUDAUprobeBPFPath:        defaults.Paths.CUDAUprobeBPFPath,
		CUDAUprobeLibSearchPaths: defaults.Paths.CUDALibSearchPaths,
		CUDAUprobeMode:           "auto", // auto, kernel-only
		// Phase 2.1 defaults
		KernelNameTopK: 128,
		PendingTTL:     30 * time.Second,
	}
}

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

// EBPFMonitor interface for eBPF data plane monitoring
type EBPFMonitor interface {
	Start(ctx context.Context) error
	Stop() error
	GetProcessStats() map[uint32]*ProcessMetrics
	IsDeviceMonitoringEnabled() bool                  // True when GPU device-internal monitoring is wired (always false until Phase 2.1 METRICS-01)
	GetKernelMetrics() ([]GPUKernelMetric, error)     // GPU kernel metrics; returns nil/nil until Phase 2.1 wires a data source (Phase 1 DEAD-01 removed the previous source)
	GetCUDAUprobeStats() map[uint32]*CUDAProcessStats // Get detailed CUDA runtime statistics from uprobe monitor
}

// NVMLMonitor interface for NVML device monitoring
type NVMLMonitor interface {
	Start(ctx context.Context) error
	Stop() error
	GetDeviceStats() map[int]*GPUMetrics
	GetDeviceCount() int
	GetProcessMetrics() map[uint32]*ProcessMetrics // Per-process GPU memory from NVML
	// SetPollingInterval updates the NVML polling ticker interval at runtime.
	// CONF-06 SIGHUP reload path. No-op if pollLoop has not started yet.
	SetPollingInterval(d time.Duration)
}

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

type mockEBPFMonitor struct{}

func (m *mockEBPFMonitor) Start(ctx context.Context) error {
	return nil
}

func (m *mockEBPFMonitor) Stop() error {
	return nil
}

func (m *mockEBPFMonitor) GetProcessStats() map[uint32]*ProcessMetrics {
	return make(map[uint32]*ProcessMetrics)
}

func (m *mockEBPFMonitor) IsDeviceMonitoringEnabled() bool {
	return false // Mock always returns false
}

func (m *mockEBPFMonitor) GetKernelMetrics() ([]GPUKernelMetric, error) {
	return nil, nil // Mock returns empty metrics
}

func (m *mockEBPFMonitor) GetCUDAUprobeStats() map[uint32]*CUDAProcessStats {
	return make(map[uint32]*CUDAProcessStats) // Mock returns empty stats
}

type mockNVMLMonitor struct{}

func (m *mockNVMLMonitor) Start(ctx context.Context) error {
	return nil
}

func (m *mockNVMLMonitor) Stop() error {
	return nil
}

func (m *mockNVMLMonitor) GetDeviceStats() map[int]*GPUMetrics {
	return make(map[int]*GPUMetrics)
}

func (m *mockNVMLMonitor) GetProcessMetrics() map[uint32]*ProcessMetrics {
	return make(map[uint32]*ProcessMetrics)
}

func (m *mockNVMLMonitor) GetDeviceCount() int {
	return 0
}

// SetPollingInterval is a no-op for the mock; CONF-06 SIGHUP reload contract.
func (m *mockNVMLMonitor) SetPollingInterval(d time.Duration) {}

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
