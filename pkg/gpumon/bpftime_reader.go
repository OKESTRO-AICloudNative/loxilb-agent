//go:build linux
// +build linux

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

/*
#cgo CPPFLAGS: -I${SRCDIR}/../../gpu-ebpf/libbpf/src/build/usr/include
#cgo LDFLAGS: ${SRCDIR}/../../gpu-ebpf/kernel/libgpudp.a -lelf -lz
// libgpudp.a contains embedded libbpf with all BPF functions

#include <stdlib.h>
#include <stdint.h>
#include <unistd.h>
#include <bpf/bpf.h>
#include <bpf/libbpf.h>
#include <sys/stat.h>
#include <fcntl.h>
#include <errno.h>
#include <string.h>

// Event structure - must match BPF program definition
struct gpu_kernel_event {
    uint32_t pid;
    uint32_t device_id;
    uint64_t exec_time_ns;
    uint64_t call_count;
    uint64_t timestamp;
    char kernel_name[32];
};

// Wrapper to check if shared memory file exists
static int shm_file_exists(const char *path) {
    struct stat st;
    return (stat(path, &st) == 0) ? 1 : 0;
}

// Forward declaration of Go callback (implemented via //export)
extern void goHandleGPUEvent(void* ctx, struct gpu_kernel_event* evt);

// Ring buffer context - stores user context pointer
struct ring_buffer_ctx {
    void* user_ctx;
};

// Global ring buffer context (freed explicitly)
static struct ring_buffer_ctx *g_rb_ctx = NULL;

// C callback that forwards to Go
static int ring_buffer_event_cb(void *ctx, void *data, size_t data_sz) {
    (void)ctx;  // Unused, we use global context
    if (g_rb_ctx == NULL) {
        return 0;
    }

    struct gpu_kernel_event *evt = (struct gpu_kernel_event*)data;

    // Validate event size
    if (data_sz < sizeof(struct gpu_kernel_event)) {
        return 0;  // Skip malformed events
    }

    // Forward to Go
    goHandleGPUEvent(g_rb_ctx->user_ctx, evt);
    return 0;
}

// Create ring buffer consumer
// Returns ring buffer pointer on success, NULL on failure
static struct ring_buffer* create_ring_buffer(int map_fd, void* user_ctx) {
    if (map_fd < 0) {
        return NULL;
    }

    // Allocate context
    g_rb_ctx = (struct ring_buffer_ctx*)malloc(sizeof(struct ring_buffer_ctx));
    if (!g_rb_ctx) {
        return NULL;
    }
    g_rb_ctx->user_ctx = user_ctx;

    // Create ring buffer with callback
    struct ring_buffer *rb = ring_buffer__new(map_fd, ring_buffer_event_cb, NULL, NULL);
    if (!rb) {
        free(g_rb_ctx);
        g_rb_ctx = NULL;
        return NULL;
    }

    return rb;
}

// Poll ring buffer for events
// Returns number of events consumed, or negative error code
static int poll_ring_buffer(struct ring_buffer *rb, int timeout_ms) {
    if (!rb) {
        return -1;
    }
    return ring_buffer__poll(rb, timeout_ms);
}

// Consume available events without blocking
static int consume_ring_buffer(struct ring_buffer *rb) {
    if (!rb) {
        return -1;
    }
    return ring_buffer__consume(rb);
}

// Free ring buffer and associated resources
static void free_ring_buffer(struct ring_buffer *rb) {
    if (rb) {
        ring_buffer__free(rb);
    }
    if (g_rb_ctx) {
        free(g_rb_ctx);
        g_rb_ctx = NULL;
    }
}

// Open a pinned BPF map from the BPF filesystem
static int open_pinned_map(const char *pin_path) {
    return bpf_obj_get(pin_path);
}

// Close a file descriptor
static int close_fd(int fd) {
    return close(fd);
}

// Read all key-value pairs from a BPF hash map
// Returns number of entries read, or negative error code
// Keys are PIDs (u32), values are u64 (calls or nanoseconds)
static int read_map_entries(int map_fd, uint32_t *keys, uint64_t *values, int max_entries) {
    uint32_t next_key, curr_key;
    uint32_t *prev_key = NULL;
    int count = 0;
    int ret;

    // Iterate through all map entries
    while (count < max_entries) {
        ret = bpf_map_get_next_key(map_fd, prev_key, &next_key);
        if (ret != 0) {
            // No more entries (ENOENT) or error
            break;
        }

        curr_key = next_key;

        // Lookup value for current key
        uint64_t value;
        ret = bpf_map_lookup_elem(map_fd, &curr_key, &value);
        if (ret == 0) {
            keys[count] = curr_key;
            values[count] = value;
            count++;
        }

        prev_key = &curr_key;
    }

    return count;
}
*/
import "C"

import (
	"fmt"
	"log"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"
)

// BpftimeReader reads GPU metrics from bpftime ring buffer or shared memory
type BpftimeReader struct {
	shmPath       string
	mapFDs        map[string]int // Map name -> FD
	lastCheckTime time.Time
	mu            sync.RWMutex
	enabled       bool

	// Legacy pinned map support (fallback)
	kernelExecTimeFD int
	callCountFD      int
	pinsInitialized  bool

	// Ring buffer support (primary path)
	ringBuf     unsafe.Pointer              // *C.struct_ring_buffer
	eventsFD    int                         // FD for events ring buffer map
	metrics     map[uint32]*GPUKernelMetric // Cached metrics updated by ring buffer
	metricsMu   sync.Mutex                  // Protects metrics map
	stopRingBuf chan struct{}               // Signal to stop ring buffer polling
	pollRunning atomic.Bool                 // Track if polling goroutine is running

	// Statistics
	eventsReceived uint64
	eventsDropped  uint64
	pollErrors     uint64
}

// NewBpftimeReader creates a new bpftime shared memory reader
func NewBpftimeReader(shmPath string) *BpftimeReader {
	if shmPath == "" {
		shmPath = "/dev/shm"
	}
	return &BpftimeReader{
		shmPath:          shmPath,
		mapFDs:           make(map[string]int),
		lastCheckTime:    time.Now(),
		enabled:          false,
		kernelExecTimeFD: -1,
		callCountFD:      -1,
		pinsInitialized:  false,
		eventsFD:         -1,
		metrics:          make(map[uint32]*GPUKernelMetric),
		stopRingBuf:      make(chan struct{}),
	}
}

// IsAvailable checks if bpftime shared memory is available
func (br *BpftimeReader) IsAvailable() bool {
	br.mu.RLock()
	defer br.mu.RUnlock()

	// Check if shared memory file exists
	shmFile := br.shmPath + "/bpftime_maps_shm"
	cPath := C.CString(shmFile)
	defer C.free(unsafe.Pointer(cPath))

	exists := C.shm_file_exists(cPath)
	return exists != 0
}

// Initialize opens the bpftime maps and prepares for reading
func (br *BpftimeReader) Initialize() error {
	br.mu.Lock()
	defer br.mu.Unlock()

	// Check if shared memory file exists
	shmFile := br.shmPath + "/bpftime_maps_shm"
	cPath := C.CString(shmFile)
	defer C.free(unsafe.Pointer(cPath))

	exists := C.shm_file_exists(cPath)
	if exists == 0 {
		return fmt.Errorf("bpftime shared memory not available at %s", shmFile)
	}

	log.Printf("[bpftime-reader] Initialized (shared memory detected at %s)", shmFile)
	br.enabled = true
	br.lastCheckTime = time.Now()
	return nil
}

// goHandleGPUEvent is the Go callback invoked from C for each ring buffer event
//
//export goHandleGPUEvent
func goHandleGPUEvent(ctx unsafe.Pointer, evt *C.struct_gpu_kernel_event) {
	if ctx == nil || evt == nil {
		return
	}

	br := (*BpftimeReader)(ctx)

	// Extract event data
	pid := uint32(evt.pid)
	deviceID := uint32(evt.device_id)
	callCount := uint64(evt.call_count)
	execTimeNs := uint64(evt.exec_time_ns)

	// Safely extract kernel name (null-terminated string)
	kernelName := C.GoString(&evt.kernel_name[0])
	if kernelName == "" {
		kernelName = "unknown"
	}

	br.metricsMu.Lock()
	defer br.metricsMu.Unlock()

	// Update or create metric using composite key (pid + deviceID)
	// For simplicity, we use PID as key but store deviceID in metric
	metric, exists := br.metrics[pid]
	if !exists {
		metric = &GPUKernelMetric{
			PID:         pid,
			DeviceID:    deviceID,
			KernelName:  kernelName,
			LastUpdated: time.Now(),
		}
		br.metrics[pid] = metric
	}

	// Update metric values
	metric.CallCount = callCount
	metric.TotalExecTimeNs = execTimeNs
	metric.DeviceID = deviceID
	metric.LastUpdated = time.Now()

	// Update kernel name if provided
	if kernelName != "unknown" && kernelName != "" {
		metric.KernelName = kernelName
	}

	// Track statistics
	atomic.AddUint64(&br.eventsReceived, 1)

	// Debug log for first few events and then periodically
	evtCount := atomic.LoadUint64(&br.eventsReceived)
	if evtCount <= 5 || evtCount%1000 == 0 {
		log.Printf("[bpftime-reader] Event #%d: PID=%d device=%d kernel=%s calls=%d exec_time=%.3f ms",
			evtCount, pid, deviceID, kernelName, callCount, float64(execTimeNs)/1e6)
	}
}

// StartRingBufferPolling starts polling the ring buffer for events
func (br *BpftimeReader) StartRingBufferPolling(eventsFD int) error {
	br.mu.Lock()
	defer br.mu.Unlock()

	if br.pollRunning.Load() {
		return fmt.Errorf("ring buffer polling already running")
	}

	if eventsFD < 0 {
		return fmt.Errorf("invalid events map FD: %d", eventsFD)
	}

	br.eventsFD = eventsFD

	// Create ring buffer with Go callback
	rb := C.create_ring_buffer(C.int(eventsFD), unsafe.Pointer(br))
	if rb == nil {
		return fmt.Errorf("failed to create ring buffer consumer")
	}

	br.ringBuf = unsafe.Pointer(rb)

	// Reset stop channel if it was closed
	select {
	case <-br.stopRingBuf:
		br.stopRingBuf = make(chan struct{})
	default:
	}

	// Start polling goroutine
	br.pollRunning.Store(true)
	go br.pollRingBuffer()

	log.Printf("[bpftime-reader] Ring buffer polling started (FD=%d)", eventsFD)
	return nil
}

// pollRingBuffer polls the ring buffer continuously until stopped
func (br *BpftimeReader) pollRingBuffer() {
	defer br.pollRunning.Store(false)

	log.Printf("[bpftime-reader] Ring buffer polling goroutine started")

	consecutiveErrors := 0
	const maxConsecutiveErrors = 10

	for {
		select {
		case <-br.stopRingBuf:
			log.Printf("[bpftime-reader] Ring buffer polling stopped (received stop signal)")
			return
		default:
			br.mu.RLock()
			rb := br.ringBuf
			br.mu.RUnlock()

			if rb == nil {
				log.Printf("[bpftime-reader] Ring buffer is nil, stopping poll")
				return
			}

			// Poll with 100ms timeout
			ret := C.poll_ring_buffer((*C.struct_ring_buffer)(rb), 100)
			if ret < 0 {
				consecutiveErrors++
				atomic.AddUint64(&br.pollErrors, 1)

				if consecutiveErrors >= maxConsecutiveErrors {
					log.Printf("[bpftime-reader] Too many consecutive poll errors (%d), backing off", consecutiveErrors)
					time.Sleep(1 * time.Second)
					consecutiveErrors = 0
				}
			} else {
				consecutiveErrors = 0
				// ret contains number of events processed
				if ret > 0 {
					log.Printf("[bpftime-reader] Processed %d events from ring buffer", ret)
				}
			}
		}
	}
}

// ReadGPUKernelStats reads GPU kernel statistics
// When ring buffer is active, returns cached metrics updated by ring buffer events
// Falls back to reading pinned maps if ring buffer is not available
func (br *BpftimeReader) ReadGPUKernelStats() ([]GPUKernelMetric, error) {
	br.mu.RLock()
	defer br.mu.RUnlock()

	if !br.enabled {
		return nil, fmt.Errorf("bpftime reader not initialized")
	}

	// If ring buffer is active, return cached metrics
	if br.ringBuf != nil {
		br.metricsMu.Lock()
		metrics := make([]GPUKernelMetric, 0, len(br.metrics))
		for _, m := range br.metrics {
			metrics = append(metrics, *m)
		}
		br.metricsMu.Unlock()
		return metrics, nil
	}

	// Fallback: Try to read from pinned maps (legacy mode)
	return br.readFromPinnedMaps()
}

// readFromPinnedMaps reads metrics from pinned BPF maps (fallback path)
func (br *BpftimeReader) readFromPinnedMaps() ([]GPUKernelMetric, error) {
	// Try opening maps from bpftime's standard pin locations
	callCountFD := br.openBpftimeMap("call_count")
	execTimeFD := br.openBpftimeMap("kernel_exec_time")

	if callCountFD < 0 || execTimeFD < 0 {
		// Maps not pinned - this is expected for bpftime shared memory mode
		return []GPUKernelMetric{}, nil
	}

	defer func() {
		if callCountFD > 0 {
			C.close_fd(C.int(callCountFD))
		}
		if execTimeFD > 0 {
			C.close_fd(C.int(execTimeFD))
		}
	}()

	// Read entries from both maps
	const maxEntries = 1024
	callKeys := make([]C.uint32_t, maxEntries)
	callValues := make([]C.uint64_t, maxEntries)
	execKeys := make([]C.uint32_t, maxEntries)
	execValues := make([]C.uint64_t, maxEntries)

	callCount := int(C.read_map_entries(C.int(callCountFD), &callKeys[0], &callValues[0], C.int(maxEntries)))
	execCount := int(C.read_map_entries(C.int(execTimeFD), &execKeys[0], &execValues[0], C.int(maxEntries)))

	// Build metrics by combining data from both maps
	metricsMap := make(map[uint32]*GPUKernelMetric)

	// Process call counts
	for i := 0; i < callCount; i++ {
		pid := uint32(callKeys[i])
		if _, exists := metricsMap[pid]; !exists {
			metricsMap[pid] = &GPUKernelMetric{
				PID:         pid,
				KernelName:  "cuda_kernel",
				LastUpdated: time.Now(),
			}
		}
		metricsMap[pid].CallCount = uint64(callValues[i])
	}

	// Process execution times
	for i := 0; i < execCount; i++ {
		pid := uint32(execKeys[i])
		if _, exists := metricsMap[pid]; !exists {
			metricsMap[pid] = &GPUKernelMetric{
				PID:         pid,
				KernelName:  "cuda_kernel",
				LastUpdated: time.Now(),
			}
		}
		metricsMap[pid].TotalExecTimeNs = uint64(execValues[i])
	}

	// Convert to slice
	metrics := make([]GPUKernelMetric, 0, len(metricsMap))
	for _, m := range metricsMap {
		metrics = append(metrics, *m)
	}

	return metrics, nil
}

// openBpftimeMap tries to open a bpftime map by name
// Returns FD on success, -1 on failure
func (br *BpftimeReader) openBpftimeMap(mapName string) int {
	// Try standard bpftime pin locations
	pinPaths := []string{
		fmt.Sprintf("/sys/fs/bpf/bpftime_%s", mapName),
		fmt.Sprintf("/sys/fs/bpf/%s", mapName),
		fmt.Sprintf("/sys/fs/bpf/gpu_device_monitor/%s", mapName),
	}

	for _, path := range pinPaths {
		cPath := C.CString(path)
		fd := C.open_pinned_map(cPath)
		C.free(unsafe.Pointer(cPath))

		if fd > 0 {
			log.Printf("[bpftime-reader] Opened pinned map %s from %s (FD=%d)", mapName, path, fd)
			return int(fd)
		}
	}

	return -1
}

// GetStatistics returns reader statistics
func (br *BpftimeReader) GetStatistics() (eventsReceived, eventsDropped, pollErrors uint64) {
	return atomic.LoadUint64(&br.eventsReceived),
		atomic.LoadUint64(&br.eventsDropped),
		atomic.LoadUint64(&br.pollErrors)
}

// GetMetricsCount returns the number of tracked PIDs
func (br *BpftimeReader) GetMetricsCount() int {
	br.metricsMu.Lock()
	defer br.metricsMu.Unlock()
	return len(br.metrics)
}

// ClearMetrics clears all cached metrics
func (br *BpftimeReader) ClearMetrics() {
	br.metricsMu.Lock()
	defer br.metricsMu.Unlock()
	br.metrics = make(map[uint32]*GPUKernelMetric)
}

// Close cleans up resources
func (br *BpftimeReader) Close() {
	br.mu.Lock()
	defer br.mu.Unlock()

	// Stop ring buffer polling
	if br.pollRunning.Load() {
		close(br.stopRingBuf)
		// Wait for polling to stop (with timeout)
		for i := 0; i < 50 && br.pollRunning.Load(); i++ {
			time.Sleep(10 * time.Millisecond)
		}
	}

	// Free ring buffer
	if br.ringBuf != nil {
		C.free_ring_buffer((*C.struct_ring_buffer)(br.ringBuf))
		br.ringBuf = nil
		log.Printf("[bpftime-reader] Ring buffer freed")
	}

	// Close all map FDs
	for name, fd := range br.mapFDs {
		if fd > 0 {
			C.close_fd(C.int(fd))
			log.Printf("[bpftime-reader] Closed map: %s", name)
		}
	}

	// Log final statistics
	evtRecv, evtDrop, pollErr := br.GetStatistics()
	log.Printf("[bpftime-reader] Closed. Stats: events_received=%d events_dropped=%d poll_errors=%d",
		evtRecv, evtDrop, pollErr)

	br.mapFDs = make(map[string]int)
	br.enabled = false
}

// GetLastCheckTime returns when the reader last checked availability
func (br *BpftimeReader) GetLastCheckTime() time.Time {
	br.mu.RLock()
	defer br.mu.RUnlock()
	return br.lastCheckTime
}

// IsRingBufferActive returns true if ring buffer polling is active
func (br *BpftimeReader) IsRingBufferActive() bool {
	return br.pollRunning.Load()
}
