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
