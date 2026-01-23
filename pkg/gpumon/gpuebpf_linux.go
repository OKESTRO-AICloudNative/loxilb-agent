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

//go:build linux
// +build linux

package gpumon

/*
#cgo CFLAGS: -I../../gpu-ebpf/kernel -I../../gpu-ebpf/libbpf/src/build/usr/include
#cgo LDFLAGS: -L../../gpu-ebpf/kernel -lgpudp -L../../gpu-ebpf/libbpf/src -lbpf -lelf -lz

#include <stdlib.h>
#include <stdint.h>
#include "gpu_libdp.h"

// Wrapper functions for CGO-safe access
static inline int gpu_dp_init_wrapper(const char *cuda_lib_path) {
    return gpu_dp_init(cuda_lib_path);
}

static inline void gpu_dp_cleanup_wrapper(void) {
    gpu_dp_cleanup();
}

static inline int gpu_dp_is_ready_wrapper(void) {
    return gpu_dp_is_ready();
}

static inline int gpu_dp_num_possible_cpus_wrapper(void) {
    return gpu_dp_num_possible_cpus();
}

// Process stats iteration callback context
struct iter_ctx {
    void *go_callback;
    void *go_ctx;
};

*/
import "C"

import (
	"context"
	"fmt"
	"log"
	"sync"
	"time"
	"unsafe"
)

// EBPFMonitorConfig holds configuration for eBPF monitor
type EBPFMonitorConfig struct {
	CUDALibPath    string        // Path to CUDA runtime library
	SamplingRate   uint32        // Sampling rate (1=100%, 100=1%)
	RingBufEnabled bool          // Enable ring buffer events
	PollInterval   time.Duration // Interval for polling eBPF maps
	DebugLevel     int           // Debug logging level
}

// DefaultEBPFConfig returns default eBPF configuration
func DefaultEBPFConfig() *EBPFMonitorConfig {
	return &EBPFMonitorConfig{
		CUDALibPath:    "/usr/local/cuda/lib64/libcudart.so",
		SamplingRate:   1, // 100% sampling
		RingBufEnabled: true,
		PollInterval:   100 * time.Millisecond,
		DebugLevel:     0,
	}
}

// ebpfMonitorImpl implements EBPFMonitor interface using CGO
type ebpfMonitorImpl struct {
	config      *EBPFMonitorConfig
	initialized bool
	running     bool
	ctx         context.Context
	cancel      context.CancelFunc
	wg          sync.WaitGroup
	mu          sync.RWMutex

	// Cached process stats
	processStats map[uint32]*ProcessMetrics
	statsMu      sync.RWMutex
}

// NewEBPFMonitorReal creates a new real eBPF monitor implementation
func NewEBPFMonitorReal(config *EBPFMonitorConfig) (EBPFMonitor, error) {
	if config == nil {
		config = DefaultEBPFConfig()
	}

	return &ebpfMonitorImpl{
		config:       config,
		processStats: make(map[uint32]*ProcessMetrics),
	}, nil
}

// Start initializes and starts the eBPF monitor
func (e *ebpfMonitorImpl) Start(ctx context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.running {
		return fmt.Errorf("eBPF monitor already running")
	}

	// Initialize eBPF data plane
	cudaPath := C.CString(e.config.CUDALibPath)
	defer C.free(unsafe.Pointer(cudaPath))

	ret := C.gpu_dp_init_wrapper(cudaPath)
	if ret != 0 {
		return fmt.Errorf("failed to initialize eBPF data plane: %d", ret)
	}

	e.initialized = true

	// Configure monitoring
	if err := e.configure(); err != nil {
		C.gpu_dp_cleanup_wrapper()
		return fmt.Errorf("failed to configure eBPF: %w", err)
	}

	// Start monitoring goroutine
	e.ctx, e.cancel = context.WithCancel(ctx)
	e.running = true

	e.wg.Add(1)
	go e.pollLoop()

	log.Printf("[eBPF] Monitor started with config: sampling=%d, ringbuf=%v",
		e.config.SamplingRate, e.config.RingBufEnabled)

	return nil
}

// Stop shuts down the eBPF monitor
func (e *ebpfMonitorImpl) Stop() error {
	e.mu.Lock()
	defer e.mu.Unlock()

	if !e.running {
		return nil
	}

	// Signal goroutines to stop
	if e.cancel != nil {
		e.cancel()
	}

	// Wait for goroutines
	e.wg.Wait()

	// Cleanup eBPF
	if e.initialized {
		C.gpu_dp_cleanup_wrapper()
		e.initialized = false
	}

	e.running = false
	log.Printf("[eBPF] Monitor stopped")

	return nil
}

// GetProcessStats returns current process statistics
func (e *ebpfMonitorImpl) GetProcessStats() map[uint32]*ProcessMetrics {
	e.statsMu.RLock()
	defer e.statsMu.RUnlock()

	// Return a copy to avoid race conditions
	result := make(map[uint32]*ProcessMetrics, len(e.processStats))
	for pid, stats := range e.processStats {
		statsCopy := *stats
		result[pid] = &statsCopy
	}

	return result
}

// configure sets up eBPF monitoring parameters
func (e *ebpfMonitorImpl) configure() error {
	var cfg C.struct_gpu_dp_config

	cfg.enabled = C.uint32_t(1)
	cfg.sampling_rate = C.uint32_t(e.config.SamplingRate)
	if e.config.RingBufEnabled {
		cfg.ringbuf_enabled = C.uint32_t(1)
	}
	cfg.debug_level = C.uint32_t(e.config.DebugLevel)

	ret := C.gpu_dp_set_config(&cfg)
	if ret != 0 {
		return fmt.Errorf("failed to set config: %d", ret)
	}

	return nil
}

// pollLoop continuously polls eBPF maps for process stats
func (e *ebpfMonitorImpl) pollLoop() {
	defer e.wg.Done()

	ticker := time.NewTicker(e.config.PollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-e.ctx.Done():
			return
		case <-ticker.C:
			e.collectProcessStats()
		}
	}
}

// collectProcessStats reads and aggregates process statistics from eBPF maps
func (e *ebpfMonitorImpl) collectProcessStats() {
	if !C.gpu_dp_is_ready_wrapper() {
		return
	}

	numCPUs := int(C.gpu_dp_num_possible_cpus_wrapper())
	if numCPUs <= 0 {
		numCPUs = 1
	}

	// Get map file descriptor
	mapFD := C.gpu_dp_get_map_fd(C.GPU_DP_MAP_PROC_STATS)
	if mapFD < 0 {
		return
	}

	newStats := make(map[uint32]*ProcessMetrics)

	// Iterate over all entries in the process stats map
	var key, nextKey C.struct_gpu_dp_proc_key

	for {
		ret := C.bpf_map_get_next_key(C.int(mapFD), unsafe.Pointer(&key), unsafe.Pointer(&nextKey))
		if ret != 0 {
			break // No more entries
		}

		// Allocate space for per-CPU values
		valuesSize := C.size_t(numCPUs) * C.sizeof_struct_gpu_dp_proc_stats
		values := C.malloc(valuesSize)
		if values == nil {
			key = nextKey
			continue
		}

		// Lookup per-CPU values
		ret = C.bpf_map_lookup_elem(C.int(mapFD), unsafe.Pointer(&nextKey), values)
		if ret != 0 {
			C.free(values)
			key = nextKey
			continue
		}

		// Aggregate across CPUs
		var totalAllocated, totalFreed, totalKernels, totalMemcpy, totalBytes, totalSync uint64
		var lastActivity, firstSeen uint64
		active := false

		for i := 0; i < numCPUs; i++ {
			stats := (*C.struct_gpu_dp_proc_stats)(unsafe.Pointer(
				uintptr(values) + uintptr(i)*C.sizeof_struct_gpu_dp_proc_stats))

			totalAllocated += uint64(stats.gpu_mem_allocated)
			totalFreed += uint64(stats.gpu_mem_freed)
			totalKernels += uint64(stats.kernel_launches)
			totalMemcpy += uint64(stats.memcpy_calls)
			totalBytes += uint64(stats.memcpy_bytes)
			totalSync += uint64(stats.sync_calls)

			if uint64(stats.last_activity_ns) > lastActivity {
				lastActivity = uint64(stats.last_activity_ns)
			}
			if stats.first_seen_ns > 0 && (firstSeen == 0 || uint64(stats.first_seen_ns) < firstSeen) {
				firstSeen = uint64(stats.first_seen_ns)
			}
			if stats.active != 0 {
				active = true
			}
		}

		C.free(values)

		if active || totalKernels > 0 {
			pid := uint32(nextKey.pid)
			deviceID := int(nextKey.device_id)

			// Net memory usage (allocated - freed count approximation)
			netMemory := totalAllocated
			if totalFreed > 0 && netMemory > 0 {
				// Approximate: we track free count, not bytes
				// This is a simplification; real impl would track allocation sizes
			}

			newStats[pid] = &ProcessMetrics{
				PID:                pid,
				GPUMemoryAllocated: netMemory,
				KernelLaunches:     totalKernels,
				GPUDeviceID:        deviceID,
				LastUpdate:         time.Now(),
			}
		}

		key = nextKey
	}

	// Update cached stats
	e.statsMu.Lock()
	e.processStats = newStats
	e.statsMu.Unlock()
}

// GetDeviceStats retrieves device-level statistics from eBPF
func (e *ebpfMonitorImpl) GetDeviceStats(deviceID int) (*DeviceStats, error) {
	if !C.gpu_dp_is_ready_wrapper() {
		return nil, fmt.Errorf("eBPF not ready")
	}

	var stats C.struct_gpu_dp_device_stats
	ret := C.gpu_dp_get_device_stats(C.uint32_t(deviceID), &stats)
	if ret != 0 {
		return nil, fmt.Errorf("failed to get device stats: %d", ret)
	}

	return &DeviceStats{
		DeviceID:           deviceID,
		TotalAllocs:        uint64(stats.total_allocs),
		TotalFrees:         uint64(stats.total_frees),
		TotalKernelLaunches: uint64(stats.total_kernel_launches),
		TotalMemcpyBytes:   uint64(stats.total_memcpy_bytes),
		ActiveProcesses:    uint64(stats.active_processes),
		LastUpdateNS:       uint64(stats.last_update_ns),
	}, nil
}

// SetPIDDevice manually sets the GPU device for a process
func (e *ebpfMonitorImpl) SetPIDDevice(pid uint32, deviceID uint32) error {
	ret := C.gpu_dp_set_pid_device(C.uint32_t(pid), C.uint32_t(deviceID))
	if ret != 0 {
		return fmt.Errorf("failed to set PID device mapping: %d", ret)
	}
	return nil
}

// DeleteProcessStats removes tracking for a specific process
func (e *ebpfMonitorImpl) DeleteProcessStats(pid uint32, deviceID uint32) error {
	ret := C.gpu_dp_delete_proc_stats(C.uint32_t(pid), C.uint32_t(deviceID))
	if ret != 0 {
		return fmt.Errorf("failed to delete process stats: %d", ret)
	}

	e.statsMu.Lock()
	delete(e.processStats, pid)
	e.statsMu.Unlock()

	return nil
}

// DeviceStats holds eBPF-collected device statistics
type DeviceStats struct {
	DeviceID            int
	TotalAllocs         uint64
	TotalFrees          uint64
	TotalKernelLaunches uint64
	TotalMemcpyBytes    uint64
	ActiveProcesses     uint64
	LastUpdateNS        uint64
}

// IsReady checks if eBPF subsystem is ready
func (e *ebpfMonitorImpl) IsReady() bool {
	return C.gpu_dp_is_ready_wrapper() != 0
}

// GetNumCPUs returns the number of possible CPUs
func GetNumCPUs() int {
	return int(C.gpu_dp_num_possible_cpus_wrapper())
}
