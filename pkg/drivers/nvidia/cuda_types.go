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

// Phase 7 PLUG-05 Plan B (D-04) — relocated from pkg/gpumon/cuda_types.go.
// package rename gpumon -> nvidia. Per RESEARCH §Landmine 4, EBPFMonitorConfig
// + DefaultEBPFConfig (formerly in pkg/gpumon/types.go) were moved into this
// file alongside the CUDA uprobe code — the orchestrator no longer references
// them directly post-move.
package nvidia

import (
	"time"

	"github.com/loxilb-io/loxilb-ebpf-agent/options"
)

// This file mirrors the C structures from gpu_trace_events.h for direct
// ring buffer consumption from kernel uprobes (cuda_runtime_trace.bpf.c).
//
// The structures here are used by cuda_uprobe.go to parse events received
// from the kernel ring buffer WITHOUT shared memory IPC.

// CUDATraceEventType matches enum gpu_event_type in gpu_trace_events.h.
// This is for kernel uprobe events (cuda_runtime_trace.bpf.c).
// Distinct from GPUEventType, which describes events at the
// process/device-monitoring level.
type CUDATraceEventType uint32

const (
	// CPU-side CUDA Runtime API events (Phase 1)
	CUDAEventMalloc      CUDATraceEventType = 1
	CUDAEventFree        CUDATraceEventType = 2
	CUDAEventMallocAsync CUDATraceEventType = 3
	CUDAEventFreeAsync   CUDATraceEventType = 4
	CUDAEventMallocHost  CUDATraceEventType = 5
	CUDAEventFreeHost    CUDATraceEventType = 6
	CUDAEventMemInfo     CUDATraceEventType = 7

	// Transfer operations
	CUDAEventMemcpy      CUDATraceEventType = 10
	CUDAEventMemcpyAsync CUDATraceEventType = 11
	CUDAEventMemset      CUDATraceEventType = 12
	CUDAEventMemsetAsync CUDATraceEventType = 13

	// Kernel operations
	CUDAEventKernelLaunch CUDATraceEventType = 20
	CUDAEventSetDevice    CUDATraceEventType = 21

	// Synchronization operations
	CUDAEventDeviceSync CUDATraceEventType = 30
	CUDAEventStreamSync CUDATraceEventType = 31
	CUDAEventEventSync  CUDATraceEventType = 32

	// Process lifecycle events
	CUDAEventProcessExit CUDATraceEventType = 40

	// GPU-side kernel execution events (reserved enum values; producer
	// removed in Phase 1 DEAD-01).
	CUDAEventKernelEntry    CUDATraceEventType = 100
	CUDAEventKernelExit     CUDATraceEventType = 101
	CUDAEventWarpDivergence CUDATraceEventType = 102

	// Diagnostic events
	CUDAEventLeakDetected CUDATraceEventType = 200
	CUDAEventTraceError   CUDATraceEventType = 201
)

// String returns human-readable event type name
func (t CUDATraceEventType) String() string {
	switch t {
	case CUDAEventMalloc:
		return "cudaMalloc"
	case CUDAEventFree:
		return "cudaFree"
	case CUDAEventMallocAsync:
		return "cudaMallocAsync"
	case CUDAEventFreeAsync:
		return "cudaFreeAsync"
	case CUDAEventMallocHost:
		return "cudaMallocHost"
	case CUDAEventFreeHost:
		return "cudaFreeHost"
	case CUDAEventMemInfo:
		return "cudaMemGetInfo"
	case CUDAEventMemcpy:
		return "cudaMemcpy"
	case CUDAEventMemcpyAsync:
		return "cudaMemcpyAsync"
	case CUDAEventMemset:
		return "cudaMemset"
	case CUDAEventMemsetAsync:
		return "cudaMemsetAsync"
	case CUDAEventKernelLaunch:
		return "cudaLaunchKernel"
	case CUDAEventSetDevice:
		return "cudaSetDevice"
	case CUDAEventDeviceSync:
		return "cudaDeviceSynchronize"
	case CUDAEventStreamSync:
		return "cudaStreamSynchronize"
	case CUDAEventEventSync:
		return "cudaEventSynchronize"
	case CUDAEventProcessExit:
		return "PROCESS_EXIT"
	case CUDAEventKernelEntry:
		return "GPU_KERNEL_ENTRY"
	case CUDAEventKernelExit:
		return "GPU_KERNEL_EXIT"
	case CUDAEventWarpDivergence:
		return "GPU_WARP_DIVERGENCE"
	case CUDAEventLeakDetected:
		return "MEMORY_LEAK"
	case CUDAEventTraceError:
		return "ERROR"
	default:
		return "UNKNOWN"
	}
}

// CUDAMemcpyKind matches enum cuda_memcpy_kind
type CUDAMemcpyKind uint32

const (
	CUDAMemcpyHostToHost     CUDAMemcpyKind = 0
	CUDAMemcpyHostToDevice   CUDAMemcpyKind = 1
	CUDAMemcpyDeviceToHost   CUDAMemcpyKind = 2
	CUDAMemcpyDeviceToDevice CUDAMemcpyKind = 3
	CUDAMemcpyDefault        CUDAMemcpyKind = 4
)

// String returns human-readable memcpy direction
func (k CUDAMemcpyKind) String() string {
	switch k {
	case CUDAMemcpyHostToHost:
		return "H2H"
	case CUDAMemcpyHostToDevice:
		return "H2D"
	case CUDAMemcpyDeviceToHost:
		return "D2H"
	case CUDAMemcpyDeviceToDevice:
		return "D2D"
	case CUDAMemcpyDefault:
		return "DEFAULT"
	default:
		return "UNKNOWN"
	}
}

// CUDATraceEventHeader is the fixed header portion (40 bytes)
type CUDATraceEventHeader struct {
	TimestampNs   uint64             // bpf_ktime_get_ns()
	EventType     CUDATraceEventType // enum gpu_event_type
	PID           uint32
	TID           uint32
	DeviceID      uint32
	ErrorCode     int32 // cudaError_t return value (-1 for N/A)
	Flags         uint32
	CorrelationID uint64 // Links API call → kernel execution
}

// MemoryEventData for malloc/free operations
type MemoryEventData struct {
	Ptr        uint64 // Device pointer
	Size       uint64 // Allocation size
	Stream     uint64 // For async operations (0 = sync)
	DurationNs uint64 // Duration for exit probes
}

// MemcpyEventData for memcpy operations
type MemcpyEventData struct {
	Dst        uint64         // Destination pointer
	Src        uint64         // Source pointer
	Count      uint64         // Bytes transferred
	Kind       CUDAMemcpyKind // Transfer direction
	Reserved   uint32
	Stream     uint64
	DurationNs uint64
}

// MemsetEventData for memset operations
type MemsetEventData struct {
	DevPtr     uint64 // Device pointer
	Value      uint32 // Value to set
	Reserved   uint32
	Count      uint64 // Bytes to set
	Stream     uint64
	DurationNs uint64
}

// KernelLaunchEventData for kernel launch operations
type KernelLaunchEventData struct {
	FuncPtr                uint64 // Kernel function pointer
	GridX, GridY, GridZ    uint32 // Grid dimensions
	BlockX, BlockY, BlockZ uint32 // Block dimensions
	SharedMem              uint32 // Shared memory size
	Reserved               uint32
	Stream                 uint64 // CUDA stream
}

// SyncEventData for synchronization operations
type SyncEventData struct {
	Stream     uint64 // 0 for device sync
	Event      uint64 // For event sync
	DurationNs uint64
}

// DeviceEventData for device info operations
type DeviceEventData struct {
	Device     uint32
	Reserved   uint32
	FreeBytes  uint64 // For cudaMemGetInfo
	TotalBytes uint64 // For cudaMemGetInfo
}

// LeakEventData for memory leak detection
type LeakEventData struct {
	Ptr            uint64
	Size           uint64
	AllocTimestamp uint64
	AgeNs          uint64
}

// CUDATraceEvent is the complete event structure (256 bytes max)
// This mirrors struct gpu_trace_event in gpu_trace_events.h
type CUDATraceEvent struct {
	Header CUDATraceEventHeader

	// Payload - only one of these is valid based on EventType
	Memory MemoryEventData
	Memcpy MemcpyEventData
	Memset MemsetEventData
	Kernel KernelLaunchEventData
	Sync   SyncEventData
	Device DeviceEventData
	Leak   LeakEventData
}

// Ring buffer and map size constants (from gpu_trace_events.h)
const (
	// Ring buffer size - 256KB default for the kernel uprobe ring buffer
	GPUTraceRingbufSize = 256 * 1024

	// Map sizes
	GPUTraceMaxAllocs       = 1024
	GPUTraceMaxPending      = 512
	GPUTraceMaxCorrelations = 256
	GPUTraceMaxDevices      = 16
)

// MemAllocInfo tracks active memory allocations (for leak detection)
type MemAllocInfo struct {
	Size          uint64 // Allocation size in bytes
	Timestamp     uint64 // When allocated (ns)
	PID           uint32 // Process that allocated
	TID           uint32 // Thread that allocated
	CorrelationID uint64 // Link to operations using this memory
	DeviceID      uint32 // Which GPU device
	IsAsync       uint8  // cudaMallocAsync flag
	IsHost        uint8  // cudaMallocHost flag
	Reserved      [2]uint8
}

// KernelLaunchInfo links cudaLaunchKernel to GPU kernel execution
type KernelLaunchInfo struct {
	FuncPtr                uint64
	TimestampNs            uint64
	PID                    uint32
	TID                    uint32
	GridX, GridY, GridZ    uint32
	BlockX, BlockY, BlockZ uint32
	SharedMem              uint32
	Stream                 uint64
}

// EBPFMonitorConfig holds configuration for eBPF monitor.
//
// Phase 7 PLUG-05 Plan B (D-04 / RESEARCH §Landmine 4): relocated from
// pkg/gpumon/types.go into the nvidia driver package alongside the CUDA
// uprobe code it configures. The orchestrator (pkg/gpumon) no longer
// references this struct directly post-move — main.go constructs the eBPF
// monitor via nvidia.NewEBPFMonitor(opts) and injects it.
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
		SamplingRate:      1,
		RingBufEnabled:    true,
		PollInterval:      100 * time.Millisecond,
		CleanupInterval:   30 * time.Second,
		AgingThresholdSec: 300,
		DebugLevel:        0,
		ProbeStrategy:     "auto",
		EnableKprobes:     true,
		EnableUprobes:     true,
		FallbackEnabled:   true,
		HealthCheckEnabled: true,
		TraceLevel:        0,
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
