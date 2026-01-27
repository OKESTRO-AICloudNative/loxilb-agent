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
#define _POSIX_C_SOURCE 199309L
#include <stdlib.h>
#include <stdint.h>
#include <string.h>
#include <sys/mman.h>
#include <sys/stat.h>
#include <fcntl.h>
#include <unistd.h>
#include <errno.h>
#include <stdatomic.h>
#include <signal.h>
#include <time.h>

//  shared memory definitions with production features
#define GPU_EVENTS_MAGIC 0x47505545
#define GPU_EVENTS_VERSION 2  // Bumped for production enhancements
#define GPU_EVENTS_SHM_NAME "/gpu_events_pubsub"
#define GPU_EVENTS_MAX_EVENTS 32768  // Increased for production
#define GPU_EVENT_SIZE 128

// Production configuration constants
#define MEMORY_LEAK_THRESHOLD_MB 100
#define CLEANUP_INTERVAL_SECONDS 30
#define MAX_CONSUMER_LAG_EVENTS 8192
#define HEARTBEAT_TIMEOUT_SECONDS 60

// Event types
typedef enum {
    GPU_EVENT_KERNEL_START = 1,
    GPU_EVENT_KERNEL_END = 2,
    GPU_EVENT_MEMORY_ALLOC = 3,
    GPU_EVENT_MEMORY_FREE = 4,
    GPU_EVENT_PROCESS_START = 5,
    GPU_EVENT_PROCESS_END = 6,
    GPU_EVENT_ERROR = 7,
    GPU_EVENT_STATS_SNAPSHOT = 8,
    GPU_EVENT_CLEANUP_MARKER = 9,  // NEW: Cleanup coordination
    GPU_EVENT_HEARTBEAT = 10       // NEW: Producer heartbeat
} gpu_event_type_t;

// Event structure with production enhancements
typedef struct __attribute__((packed)) {
    uint64_t timestamp_ns;
    uint32_t event_type;
    uint32_t pid;
    uint32_t device_id;
    uint32_t sequence_id;
    uint32_t flags;          // NEW: Event flags for production features
    uint32_t reserved1;

    union {
        struct {
            uint64_t duration_ns;
            uint64_t call_count;
            uint32_t block_x, block_y, block_z;
            uint32_t grid_x, grid_y, grid_z;
            char kernel_name[60];    // Reduced for flags space
            uint32_t reserved[3];
        } kernel;

        struct {
            uint64_t address;
            uint64_t size;
            uint32_t operation;
            uint32_t flags;
            char context[72];        // Increased context space
            uint32_t reserved[1];
        } memory;

        struct {
            char process_name[64];
            uint32_t parent_pid;
            uint32_t cuda_version;
            char extra_info[20];
        } process;

        struct {
            uint64_t total_kernel_time;
            uint64_t total_kernel_calls;
            uint64_t total_memory_used;
            uint32_t active_processes;
            uint32_t active_devices;
            uint32_t cleanup_marker;     // NEW: Cleanup marker
            char reserved[56];
        } stats;

        uint8_t raw_data[92];        // Adjusted for flags
    } data;
} gpu_event_t;

//  shared memory header with production features
typedef struct __attribute__((aligned(128))) {
    // Basic header
    uint32_t magic;
    uint32_t version;
    uint32_t max_events;
    uint32_t event_size;
    uint32_t overflow_policy;
    uint32_t flags;

    // Position tracking (lock-free)
    atomic_uint_fast64_t producer_pos;
    atomic_uint_fast64_t consumer_pos;

    // Statistics
    atomic_uint_fast64_t events_produced;
    atomic_uint_fast64_t events_consumed;
    atomic_uint_fast64_t events_dropped;
    atomic_uint_fast64_t events_cleaned;     // NEW: Cleanup tracking

    // Process lifecycle management
    pid_t producer_pid;
    pid_t consumer_pid;
    uint64_t last_producer_heartbeat;
    uint64_t last_consumer_heartbeat;        // NEW: Consumer heartbeat
    uint64_t creation_timestamp;             // NEW: SHM creation time

    // Production memory management
    atomic_uint_fast64_t memory_usage_bytes; // NEW: Memory usage tracking
    atomic_uint_fast64_t peak_memory_bytes;   // NEW: Peak memory tracking
    uint64_t last_cleanup_time;              // NEW: Last cleanup timestamp
    uint32_t cleanup_threshold;              // NEW: Configurable cleanup threshold

    // Performance metrics
    atomic_uint_fast64_t total_poll_calls;   // NEW: Poll call tracking
    atomic_uint_fast64_t total_poll_time_ns; // NEW: Poll time tracking
    uint64_t avg_processing_time_ns;         // NEW: Average processing time

    uint8_t reserved[128 - 16];              // Adjusted reserved space
} gpu_events_header_t;

// Complete shared memory structure
typedef struct {
    gpu_events_header_t header;
    gpu_event_t events[GPU_EVENTS_MAX_EVENTS];
} gpu_events_shm_t;

// C helper functions
static int open_shared_memory(void) {
    return shm_open(GPU_EVENTS_SHM_NAME, O_RDWR, 0644);
}

static void* map_shared_memory(int fd, size_t size) {
    return mmap(NULL, size, PROT_READ | PROT_WRITE, MAP_SHARED, fd, 0);
}

static int unmap_shared_memory(void* addr, size_t size) {
    return munmap(addr, size);
}

static int close_fd(int fd) {
    return close(fd);
}

// Validate shared memory structure with safe memory access
static int validate_shm_structure(void* addr, size_t size) {
    if (addr == NULL || addr == MAP_FAILED) {
        return -1;
    }

    // Check if we can safely read the header
    if (size < sizeof(gpu_events_header_t)) {
        return -2;
    }

    // Use volatile to prevent compiler optimization that might skip the check
    volatile gpu_events_shm_t* shm = (volatile gpu_events_shm_t*)addr;

    // Try to read magic with memory fence
    __sync_synchronize();
    uint32_t magic = shm->header.magic;

    if (magic != GPU_EVENTS_MAGIC) {
        return -3;
    }

    // Check version
    uint32_t version = shm->header.version;
    if (version != GPU_EVENTS_VERSION) {
        return -4;
    }

    // Check max_events
    uint32_t max_events = shm->header.max_events;
    if (max_events != GPU_EVENTS_MAX_EVENTS) {
        return -5;
    }

    // Check event_size (use actual struct size, not hardcoded constant)
    uint32_t event_size = shm->header.event_size;
    if (event_size != sizeof(gpu_event_t)) {
        return -6;
    }

    return 0;
}

static int is_process_alive(pid_t pid) {
    return (pid > 0) && (kill(pid, 0) == 0 || errno != ESRCH);
}

//  atomic operations
static uint64_t atomic_load_producer_pos(gpu_events_shm_t* shm) {
    return atomic_load(&shm->header.producer_pos);
}

static uint64_t atomic_load_consumer_pos(gpu_events_shm_t* shm) {
    return atomic_load(&shm->header.consumer_pos);
}

static void atomic_store_consumer_pos(gpu_events_shm_t* shm, uint64_t pos) {
    atomic_store(&shm->header.consumer_pos, pos);
}

static uint64_t atomic_fetch_add_consumed(gpu_events_shm_t* shm, uint64_t count) {
    return atomic_fetch_add(&shm->header.events_consumed, count);
}

static uint64_t atomic_fetch_add_cleaned(gpu_events_shm_t* shm, uint64_t count) {
    return atomic_fetch_add(&shm->header.events_cleaned, count);
}

// Performance metrics tracking
static void atomic_add_poll_calls(gpu_events_shm_t* shm) {
    atomic_fetch_add(&shm->header.total_poll_calls, 1);
}

static void atomic_add_poll_time(gpu_events_shm_t* shm, uint64_t time_ns) {
    atomic_fetch_add(&shm->header.total_poll_time_ns, time_ns);
}

// Memory usage tracking
static void atomic_add_memory_usage(gpu_events_shm_t* shm, uint64_t bytes) {
    uint64_t new_usage = atomic_fetch_add(&shm->header.memory_usage_bytes, bytes) + bytes;

    // Update peak memory usage
    uint64_t current_peak = atomic_load(&shm->header.peak_memory_bytes);
    while (new_usage > current_peak &&
           !atomic_compare_exchange_weak(&shm->header.peak_memory_bytes, &current_peak, new_usage)) {
        // Keep trying until we successfully update or find a higher peak
    }
}

static void atomic_sub_memory_usage(gpu_events_shm_t* shm, uint64_t bytes) {
    atomic_fetch_sub(&shm->header.memory_usage_bytes, bytes);
}

static uint64_t get_timestamp_ns(void) {
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (uint64_t)ts.tv_sec * 1000000000ULL + ts.tv_nsec;
}

// Producer heartbeat check
static int is_producer_healthy(gpu_events_shm_t* shm) {
    uint64_t now = get_timestamp_ns();
    uint64_t last_heartbeat = shm->header.last_producer_heartbeat;
    uint64_t timeout_ns = HEARTBEAT_TIMEOUT_SECONDS * 1000000000ULL;
    uint64_t age_ns = now - last_heartbeat;

    return age_ns < timeout_ns;
}

// Get heartbeat age in seconds (for debugging)
static double get_producer_heartbeat_age_seconds(gpu_events_shm_t* shm) {
    uint64_t now = get_timestamp_ns();
    uint64_t last_heartbeat = shm->header.last_producer_heartbeat;

    if (last_heartbeat == 0) {
        return -1.0; // Never received
    }

    uint64_t age_ns = now - last_heartbeat;
    return (double)age_ns / 1000000000.0;
}

// Memory leak detection
static int is_memory_usage_excessive(gpu_events_shm_t* shm) {
    uint64_t usage_bytes = atomic_load(&shm->header.memory_usage_bytes);
    uint64_t threshold_bytes = MEMORY_LEAK_THRESHOLD_MB * 1024 * 1024;
    return usage_bytes > threshold_bytes;
}

// Consumer lag detection
static int is_consumer_lagging(gpu_events_shm_t* shm) {
    uint64_t producer_pos = atomic_load(&shm->header.producer_pos);
    uint64_t consumer_pos = atomic_load(&shm->header.consumer_pos);
    return (producer_pos - consumer_pos) > MAX_CONSUMER_LAG_EVENTS;
}
*/
import "C"

import (
	"fmt"
	"log"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"
)

// SharedMemorySubscriber with production-ready features
type SharedMemorySubscriber struct {
	shm     unsafe.Pointer // *C.gpu_events_shm_t
	shmFD   int
	shmSize uintptr
	pid     int

	// Consumer tracking
	lastConsumerPos uint64
	eventsRead      uint64
	lastHeartbeat   int64

	// Statistics
	totalEventsRead      uint64
	totalBytesRead       uint64
	totalEventsDropped   uint64
	totalEventsCleanedUp uint64
	lastReadTime         time.Time

	// Production features
	memoryUsageBytes  uint64 // Tracked memory usage
	peakMemoryBytes   uint64 // Peak memory usage
	cleanupThreshold  uint64 // Cleanup threshold in events
	lastCleanupTime   time.Time
	avgProcessingTime time.Duration

	// Control
	mu              sync.RWMutex
	active          bool
	stopCh          chan struct{}
	cleanupTicker   *time.Ticker
	heartbeatTicker *time.Ticker
	wg              sync.WaitGroup // Track goroutines for proper cleanup

	// Event processing
	eventCallbacks    map[GPUEventType]func(*GPUEvent)
	callbackMu        sync.RWMutex
	processedEvents   map[uint32]*GPUKernelMetric // Cached processed events for consumption
	processedEventsMu sync.Mutex

	// Performance monitoring
	pollCallCount uint64
	pollTimeTotal time.Duration
	pollTimeMu    sync.Mutex

	// Producer health tracking
	lastUnhealthyWarning time.Time
	unhealthyWarningMu   sync.Mutex

	// Polling control
	pollingActive atomic.Bool
	pollingStopCh chan struct{}
	pollingWg     sync.WaitGroup
}

// Production configuration
type SharedMemorySubscriberConfig struct {
	CleanupIntervalSeconds   int  // How often to run cleanup
	MemoryThresholdMB        int  // Memory usage threshold for warnings
	MaxConsumerLagEvents     int  // Maximum allowed consumer lag
	HeartbeatIntervalSeconds int  // Heartbeat interval
	EnableAutoCleanup        bool // Enable automatic cleanup
	EnableMemoryTracking     bool // Enable memory usage tracking
	EnablePerformanceMetrics bool // Enable performance monitoring
}

// DefaultSharedMemorySubscriberConfig returns production-ready default configuration
func DefaultSharedMemorySubscriberConfig() *SharedMemorySubscriberConfig {
	return &SharedMemorySubscriberConfig{
		CleanupIntervalSeconds:   30,
		MemoryThresholdMB:        100,
		MaxConsumerLagEvents:     8192,
		HeartbeatIntervalSeconds: 10,
		EnableAutoCleanup:        true,
		EnableMemoryTracking:     true,
		EnablePerformanceMetrics: true,
	}
}

// NewSharedMemorySubscriber creates a production-ready shared memory subscriber
func NewSharedMemorySubscriber(config *SharedMemorySubscriberConfig) (*SharedMemorySubscriber, error) {
	if config == nil {
		config = DefaultSharedMemorySubscriberConfig()
	}

	sub := &SharedMemorySubscriber{
		pid:              int(C.getpid()),
		shmSize:          C.sizeof_gpu_events_shm_t,
		stopCh:           make(chan struct{}),
		eventCallbacks:   make(map[GPUEventType]func(*GPUEvent)),
		processedEvents:  make(map[uint32]*GPUKernelMetric),
		cleanupThreshold: uint64(config.MaxConsumerLagEvents),
		lastCleanupTime:  time.Now(),
	}

	// Open shared memory
	fd := C.open_shared_memory()
	if fd < 0 {
		return nil, fmt.Errorf("failed to open shared memory: errno %d", fd)
	}
	sub.shmFD = int(fd)

	// Map shared memory
	ptr := C.map_shared_memory(C.int(fd), C.size_t(sub.shmSize))
	if ptr == C.MAP_FAILED || ptr == nil {
		C.close_fd(C.int(fd))
		return nil, fmt.Errorf("failed to map shared memory: ptr=%v", ptr)
	}
	sub.shm = ptr

	// Validate shared memory structure with safe C validation
	validationResult := C.validate_shm_structure(ptr, C.size_t(sub.shmSize))
	if validationResult != 0 {
		C.unmap_shared_memory(ptr, C.size_t(sub.shmSize))
		C.close_fd(C.int(fd))

		switch validationResult {
		case -1:
			return nil, fmt.Errorf("shared memory pointer is invalid (NULL or MAP_FAILED)")
		case -2:
			return nil, fmt.Errorf("shared memory size too small: %d bytes (need at least %d)", sub.shmSize, C.sizeof_gpu_events_header_t)
		case -3:
			return nil, fmt.Errorf("invalid shared memory magic number - structure may be corrupted")
		case -4:
			return nil, fmt.Errorf("shared memory version mismatch - incompatible producer/consumer versions")
		case -5:
			return nil, fmt.Errorf("max_events mismatch - structure size incompatible")
		case -6:
			return nil, fmt.Errorf("event_size mismatch - event structure incompatible")
		default:
			return nil, fmt.Errorf("shared memory validation failed with code: %d", validationResult)
		}
	}

	log.Printf("[gpu-subscriber] Shared memory validation passed")

	// Add memory synchronization with atomic operations
	// Force a load barrier to ensure all previous writes are visible
	atomic.LoadUint64(&sub.eventsRead)

	// Safely cast shared memory structure (already validated)
	shm := (*C.gpu_events_shm_t)(sub.shm)

	// Log structure information for debugging
	magic := uint32(shm.header.magic)
	version := uint32(shm.header.version)
	maxEvents := uint32(shm.header.max_events)
	log.Printf("[gpu-subscriber] SHM details - magic: 0x%x, version: %d, max_events: %d",
		magic, version, maxEvents)

	// Add memory synchronization before modifying header fields
	// Use atomic store to ensure visibility across processes
	atomic.StoreUint64(&sub.lastConsumerPos, 0)

	// Register as consumer with heartbeat
	shm.header.consumer_pid = C.pid_t(sub.pid)
	shm.header.last_consumer_heartbeat = C.uint64_t(C.get_timestamp_ns())

	// Start from current producer position (don't read old events)
	sub.lastConsumerPos = uint64(C.atomic_load_producer_pos(shm))
	C.atomic_store_consumer_pos(shm, C.uint64_t(sub.lastConsumerPos))

	sub.lastHeartbeat = time.Now().UnixNano()
	sub.active = true

	// Start production features
	if config.EnableAutoCleanup {
		sub.startCleanupRoutine(time.Duration(config.CleanupIntervalSeconds) * time.Second)
	}
	sub.startHeartbeatRoutine(time.Duration(config.HeartbeatIntervalSeconds) * time.Second)

	log.Printf("[gpu-subscriber] Created (PID=%d, starting pos=%d, version=v%d)",
		sub.pid, sub.lastConsumerPos, C.GPU_EVENTS_VERSION)
	return sub, nil
}

// startCleanupRoutine starts the automatic cleanup routine
func (s *SharedMemorySubscriber) startCleanupRoutine(interval time.Duration) {
	s.cleanupTicker = time.NewTicker(interval)
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer s.cleanupTicker.Stop()
		for {
			select {
			case <-s.stopCh:
				return
			case <-s.cleanupTicker.C:
				s.performSmartCleanup()
			}
		}
	}()
}

// startHeartbeatRoutine starts the heartbeat routine
func (s *SharedMemorySubscriber) startHeartbeatRoutine(interval time.Duration) {
	s.heartbeatTicker = time.NewTicker(interval)
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer s.heartbeatTicker.Stop()
		for {
			select {
			case <-s.stopCh:
				return
			case <-s.heartbeatTicker.C:
				s.sendHeartbeat()
			}
		}
	}()
}

// performSmartCleanup performs intelligent cleanup of consumed events
func (s *SharedMemorySubscriber) performSmartCleanup() {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.active {
		return
	}

	shm := (*C.gpu_events_shm_t)(s.shm)
	startTime := time.Now()

	// Check if cleanup is needed
	producerPos := uint64(C.atomic_load_producer_pos(shm))
	consumerPos := s.lastConsumerPos
	lagEvents := producerPos - consumerPos

	// Memory leak detection
	memoryUsage := uint64(atomic.LoadUint64(&s.memoryUsageBytes))
	peakMemory := uint64(atomic.LoadUint64(&s.peakMemoryBytes))

	// Consumer lag detection
	isLagging := lagEvents > s.cleanupThreshold

	// Producer health check
	producerHealthy := C.is_producer_healthy(shm) != 0

	if isLagging || memoryUsage > 100*1024*1024 || !producerHealthy {
		cleanedEvents := s.cleanupConsumedEvents()

		// Update cleanup statistics
		shm.header.last_cleanup_time = C.uint64_t(C.get_timestamp_ns())
		C.atomic_fetch_add_cleaned(shm, C.uint64_t(cleanedEvents))
		atomic.AddUint64(&s.totalEventsCleanedUp, cleanedEvents)

		s.lastCleanupTime = time.Now()

		log.Printf("[gpu-subscriber] Smart cleanup: cleaned=%d events, lag=%d, memory=%d MB, producer_healthy=%v, duration=%v",
			cleanedEvents, lagEvents, memoryUsage/(1024*1024), producerHealthy, time.Since(startTime))
	}

	// Update performance metrics
	s.pollTimeMu.Lock()
	if s.pollCallCount > 0 {
		shm.header.avg_processing_time_ns = C.uint64_t(s.pollTimeTotal.Nanoseconds() / time.Duration(s.pollCallCount).Nanoseconds())
	}
	s.pollTimeMu.Unlock()

	// Memory usage tracking
	s.memoryUsageBytes = memoryUsage
	s.peakMemoryBytes = peakMemory
}

// cleanupConsumedEvents removes consumed events and frees memory
func (s *SharedMemorySubscriber) cleanupConsumedEvents() uint64 {
	s.processedEventsMu.Lock()
	defer s.processedEventsMu.Unlock()

	// Clear processed events cache to free memory
	beforeCount := uint64(len(s.processedEvents))

	// Keep only recent events (last 1000)
	if len(s.processedEvents) > 1000 {
		newProcessedEvents := make(map[uint32]*GPUKernelMetric)
		count := 0

		// Keep the most recently updated events
		for pid, metric := range s.processedEvents {
			if count < 1000 && time.Since(metric.LastUpdated) < 5*time.Minute {
				newProcessedEvents[pid] = metric
			}
			count++
		}

		s.processedEvents = newProcessedEvents
	}

	// Force garbage collection to reclaim memory
	runtime.GC()

	afterCount := uint64(len(s.processedEvents))
	cleanedCount := beforeCount - afterCount

	return cleanedCount
}

// sendHeartbeat sends consumer heartbeat
func (s *SharedMemorySubscriber) sendHeartbeat() {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if !s.active {
		return
	}

	shm := (*C.gpu_events_shm_t)(s.shm)
	shm.header.last_consumer_heartbeat = C.uint64_t(C.get_timestamp_ns())
	atomic.StoreInt64(&s.lastHeartbeat, time.Now().UnixNano())
}

// PollEvents polls for new events with production features
func (s *SharedMemorySubscriber) PollEvents(maxEvents int) ([]*GPUEvent, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if !s.active {
		return nil, fmt.Errorf("subscriber not active")
	}

	startTime := time.Now()
	shm := (*C.gpu_events_shm_t)(s.shm)

	// Update performance metrics
	atomic.AddUint64(&s.pollCallCount, 1)
	C.atomic_add_poll_calls(shm)

	// Check producer health with monitoring (rate-limited warning)
	if C.is_producer_healthy(shm) == 0 {
		s.unhealthyWarningMu.Lock()
		if time.Since(s.lastUnhealthyWarning) > 60*time.Second {
			log.Printf("[gpu-subscriber] ⚠️ Producer process %d appears unhealthy (heartbeat stale, polling continues)", shm.header.producer_pid)
			s.lastUnhealthyWarning = time.Now()
		}
		s.unhealthyWarningMu.Unlock()
	}

	//  position tracking
	producerPos := uint64(C.atomic_load_producer_pos(shm))
	consumerPos := s.lastConsumerPos

	// Calculate available events with lag detection
	available := producerPos - consumerPos
	if available == 0 {
		return []*GPUEvent{}, nil // No new events
	}

	// Consumer lag warning with production thresholds
	if C.is_consumer_lagging(shm) != 0 {
		log.Printf("[gpu-subscriber] WARNING: Consumer lagging behind producer by %d events", available)
	}

	// Limit to maxEvents
	if available > uint64(maxEvents) {
		available = uint64(maxEvents)
	}

	//  overflow handling
	maxEvents64 := uint64(shm.header.max_events)
	if (producerPos - consumerPos) > maxEvents64 {
		lostEvents := (producerPos - consumerPos) - maxEvents64
		log.Printf("[gpu-subscriber] Consumer severely lagged, lost %d events", lostEvents)
		consumerPos = producerPos - maxEvents64
		available = maxEvents64
		if available > uint64(maxEvents) {
			available = uint64(maxEvents)
		}
		atomic.AddUint64(&s.totalEventsDropped, lostEvents)
	}

	// Read events with memory tracking
	events := make([]*GPUEvent, 0, available)
	memoryAllocated := uint64(0)

	for i := uint64(0); i < available; i++ {
		slot := (consumerPos + i) % maxEvents64
		eventPtr := uintptr(s.shm) + unsafe.Sizeof(C.gpu_events_header_t{}) + uintptr(slot)*uintptr(unsafe.Sizeof(C.gpu_event_t{}))

		cEvent := (*C.gpu_event_t)(unsafe.Pointer(eventPtr))
		goEvent := s.convertCEvent(cEvent)
		if goEvent != nil {
			events = append(events, goEvent)
			memoryAllocated += uint64(unsafe.Sizeof(*goEvent)) // Track memory allocation
		}
	}

	// Update positions with atomic operations
	s.lastConsumerPos = consumerPos + available
	C.atomic_store_consumer_pos(shm, C.uint64_t(s.lastConsumerPos))
	C.atomic_fetch_add_consumed(shm, C.uint64_t(available))

	// Update statistics with production monitoring
	atomic.AddUint64(&s.totalEventsRead, available)
	atomic.AddUint64(&s.totalBytesRead, available*uint64(unsafe.Sizeof(C.gpu_event_t{})))
	s.lastReadTime = time.Now()
	s.eventsRead += available

	// Track memory usage
	if memoryAllocated > 0 {
		C.atomic_add_memory_usage(shm, C.uint64_t(memoryAllocated))
	}

	// Update performance metrics
	processingTime := time.Since(startTime)
	C.atomic_add_poll_time(shm, C.uint64_t(processingTime.Nanoseconds()))
	s.pollTimeMu.Lock()
	s.pollTimeTotal += processingTime
	s.avgProcessingTime = s.pollTimeTotal / time.Duration(s.pollCallCount)
	s.pollTimeMu.Unlock()

	// Process and cache events for consumption
	s.processAndCacheEvents(events)

	// Trigger callbacks
	s.triggerCallbacks(events)

	// Performance monitoring (tracked on Go side)
	s.pollTimeMu.Lock()
	s.pollTimeTotal += processingTime
	s.pollTimeMu.Unlock()

	return events, nil
}

// processAndCacheEvents processes events and caches them as GPUKernelMetrics for consumption
func (s *SharedMemorySubscriber) processAndCacheEvents(events []*GPUEvent) {
	s.processedEventsMu.Lock()
	defer s.processedEventsMu.Unlock()

	metricsProcessed := 0
	for _, event := range events {
		// Process both individual kernel events and stats snapshots
		if event.EventType == GPUEventKernelStart || event.EventType == GPUEventKernelEnd || event.EventType == GPUEventStatsSnapshot {
			if event.KernelName != "" {
				pid := event.PID

				// Create or update GPUKernelMetric
				metric, exists := s.processedEvents[pid]
				if !exists {
					log.Printf("[gpu-subscriber] New PID detected: %d, kernel=%s", pid, event.KernelName)
					metric = &GPUKernelMetric{
						PID:         pid,
						DeviceID:    event.DeviceID,
						KernelName:  event.KernelName,
						LastUpdated: time.Now(),
					}
					s.processedEvents[pid] = metric
				}

				// Update metric with event data
				metric.CallCount = event.CallCount
				metric.TotalExecTimeNs = event.DurationNs
				metric.DeviceID = event.DeviceID
				metric.LastUpdated = time.Now()

				if event.KernelName != "" {
					metric.KernelName = event.KernelName
				}

				metricsProcessed++
			}
		}
	}

	if metricsProcessed > 0 {
		log.Printf("[gpu-subscriber] Processed %d kernel events into %d unique PIDs",
			metricsProcessed, len(s.processedEvents))
	}
}

// GetKernelMetrics returns processed kernel metrics (replacement for file/ring buffer approach)
func (s *SharedMemorySubscriber) GetKernelMetrics() ([]GPUKernelMetric, error) {
	s.processedEventsMu.Lock()
	defer s.processedEventsMu.Unlock()

	metrics := make([]GPUKernelMetric, 0, len(s.processedEvents))
	for _, metric := range s.processedEvents {
		// Only return recent metrics (last 5 minutes)
		if time.Since(metric.LastUpdated) < 5*time.Minute {
			metrics = append(metrics, *metric)
		}
	}

	return metrics, nil
}

// convertCEvent converts a C event to a Go event with production features
func (s *SharedMemorySubscriber) convertCEvent(cEvent *C.gpu_event_t) *GPUEvent {
	event := &GPUEvent{
		Timestamp:  time.Unix(0, int64(cEvent.timestamp_ns)),
		EventType:  GPUEventType(cEvent.event_type),
		PID:        uint32(cEvent.pid),
		DeviceID:   uint32(cEvent.device_id),
		SequenceID: uint32(cEvent.sequence_id),
	}

	// Access union data using unsafe pointer casting
	dataPtr := unsafe.Pointer(&cEvent.data)

	switch event.EventType {
	case GPUEventKernelStart, GPUEventKernelEnd:
		// Cast to kernel struct layout
		type kernelData struct {
			duration_ns uint64
			call_count  uint64
			block_x     uint32
			block_y     uint32
			block_z     uint32
			grid_x      uint32
			grid_y      uint32
			grid_z      uint32
			kernel_name [60]byte
		}
		kernel := (*kernelData)(dataPtr)
		event.DurationNs = kernel.duration_ns
		event.CallCount = kernel.call_count
		event.BlockDim = [3]uint32{kernel.block_x, kernel.block_y, kernel.block_z}
		event.GridDim = [3]uint32{kernel.grid_x, kernel.grid_y, kernel.grid_z}
		// Extract null-terminated string, handle non-null-terminated case
		nullIdx := -1
		for i, b := range kernel.kernel_name {
			if b == 0 {
				nullIdx = i
				break
			}
		}
		if nullIdx >= 0 {
			event.KernelName = string(kernel.kernel_name[:nullIdx])
		} else {
			// Use full array if no null terminator found
			event.KernelName = string(kernel.kernel_name[:])
		}

	case GPUEventMemoryAlloc, GPUEventMemoryFree:
		// Cast to memory struct layout
		type memoryData struct {
			address   uint64
			size      uint64
			operation uint32
			flags     uint32
			context   [72]byte
		}
		memory := (*memoryData)(dataPtr)
		event.MemoryAddress = memory.address
		event.MemorySize = memory.size

	case GPUEventProcessStart, GPUEventProcessEnd:
		// Cast to process struct layout
		type processData struct {
			process_name [64]byte
			parent_pid   uint32
			cuda_version uint32
			extra_info   [20]byte
		}
		process := (*processData)(dataPtr)
		// Extract null-terminated string
		for i, b := range process.process_name {
			if b == 0 {
				event.ProcessName = string(process.process_name[:i])
				break
			}
		}

	case GPUEventStatsSnapshot:
		// Cast to stats struct layout
		type statsData struct {
			total_kernel_time  uint64
			total_kernel_calls uint64
			total_memory_used  uint64
			active_processes   uint32
			active_devices     uint32
			cleanup_marker     uint32
			reserved           [56]byte
		}
		stats := (*statsData)(dataPtr)
		// Map stats to kernel event fields for processing
		event.DurationNs = stats.total_kernel_time
		event.CallCount = stats.total_kernel_calls
		// Note: KernelName will be empty for stats snapshots, but that's okay
		// The processAndCacheEvents function will update existing PIDs
	}

	return event
}

// ResetToCurrentPosition resets consumer position to current producer position
// This is used when recovering from disconnection to skip old buffered events
func (s *SharedMemorySubscriber) ResetToCurrentPosition() error {
	s.mu.RLock()
	if s.shm == nil {
		s.mu.RUnlock()
		return fmt.Errorf("shared memory not initialized")
	}
	shm := (*C.gpu_events_shm_t)(s.shm)
	s.mu.RUnlock()

	// Get current producer position
	currentProducerPos := uint64(C.atomic_load_producer_pos(shm))
	oldConsumerPos := atomic.LoadUint64(&s.lastConsumerPos)

	// Update consumer position to match producer
	atomic.StoreUint64(&s.lastConsumerPos, currentProducerPos)
	C.atomic_store_consumer_pos(shm, C.uint64_t(currentProducerPos))

	// Clear old cached metrics to force fresh data
	s.mu.Lock()
	s.processedEvents = make(map[uint32]*GPUKernelMetric)
	s.mu.Unlock()

	log.Printf("[gpu-subscriber] 🔄 Reset consumer position: %d → %d (skipped %d old events, cleared metric cache)",
		oldConsumerPos, currentProducerPos, currentProducerPos-oldConsumerPos)

	return nil
}

// StopPolling gracefully stops the polling loop
func (s *SharedMemorySubscriber) StopPolling() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.pollingStopCh != nil {
		close(s.pollingStopCh)
		s.pollingStopCh = nil
	}

	s.pollingActive.Store(false)
	return nil
}

// IsPolling returns whether polling is currently active
func (s *SharedMemorySubscriber) IsPolling() bool {
	return s.pollingActive.Load()
}

// GetProductionStatistics returns comprehensive production statistics
func (s *SharedMemorySubscriber) GetProductionStatistics() map[string]interface{} {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if !s.active {
		return nil
	}

	shm := (*C.gpu_events_shm_t)(s.shm)

	producerHealthy := C.is_producer_healthy(shm) != 0
	heartbeatAge := float64(C.get_producer_heartbeat_age_seconds(shm))

	stats := map[string]interface{}{
		"events_read":                atomic.LoadUint64(&s.totalEventsRead),
		"events_dropped":             atomic.LoadUint64(&s.totalEventsDropped),
		"events_cleaned_up":          atomic.LoadUint64(&s.totalEventsCleanedUp),
		"bytes_read":                 atomic.LoadUint64(&s.totalBytesRead),
		"memory_usage_mb":            s.memoryUsageBytes / (1024 * 1024),
		"peak_memory_mb":             s.peakMemoryBytes / (1024 * 1024),
		"avg_processing_time":        s.avgProcessingTime,
		"poll_calls":                 atomic.LoadUint64(&s.pollCallCount),
		"last_cleanup_time":          s.lastCleanupTime,
		"producer_healthy":           producerHealthy,
		"producer_heartbeat_age_sec": heartbeatAge,
		"consumer_lagging":           C.is_consumer_lagging(shm) != 0,
		"cached_metrics":             len(s.processedEvents),

		// Shared memory statistics
		"shm_events_produced": uint64(C.atomic_load_producer_pos(shm)),
		"shm_events_consumed": uint64(C.atomic_load_consumer_pos(shm)),
		"shm_events_cleaned":  atomic.LoadUint64(&s.totalEventsCleanedUp),
		"shm_memory_usage":    atomic.LoadUint64(&s.memoryUsageBytes),
		"shm_peak_memory":     atomic.LoadUint64(&s.peakMemoryBytes),
	}

	return stats
}

// cleanup cleans up resources with robust error handling
func (s *SharedMemorySubscriber) cleanup() {
	if s.shm != nil {
		// Clear consumer PID and perform final cleanup
		shm := (*C.gpu_events_shm_t)(s.shm)
		if int(shm.header.consumer_pid) == s.pid {
			shm.header.consumer_pid = 0
			shm.header.last_consumer_heartbeat = 0
		}

		// Final memory cleanup
		s.cleanupConsumedEvents()

		C.unmap_shared_memory(s.shm, C.size_t(s.shmSize))
		s.shm = nil
	}

	if s.shmFD >= 0 {
		C.close_fd(C.int(s.shmFD))
		s.shmFD = -1
	}
}

// Close shuts down the subscriber with production cleanup
func (s *SharedMemorySubscriber) Close() error {
	s.mu.Lock()

	if !s.active {
		s.mu.Unlock()
		return nil
	}

	log.Printf("[gpu-subscriber] Closing (PID=%d, events_read=%d, events_cleaned=%d)",
		s.pid, s.eventsRead, atomic.LoadUint64(&s.totalEventsCleanedUp))

	s.active = false

	// Stop background routines
	close(s.stopCh)

	// Release lock before waiting to avoid deadlock
	s.mu.Unlock()

	// Wait for all goroutines to finish with timeout
	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		log.Printf("[gpu-subscriber] All goroutines stopped gracefully")
	case <-time.After(5 * time.Second):
		log.Printf("[gpu-subscriber] Warning: timeout waiting for goroutines to stop")
	}

	// Reacquire lock for final cleanup
	s.mu.Lock()

	// Stop tickers
	if s.cleanupTicker != nil {
		s.cleanupTicker.Stop()
	}
	if s.heartbeatTicker != nil {
		s.heartbeatTicker.Stop()
	}

	// Final cleanup of resources
	s.cleanup()

	// Get final statistics before unlocking
	eventsRead := atomic.LoadUint64(&s.totalEventsRead)
	eventsDropped := atomic.LoadUint64(&s.totalEventsDropped)
	eventsCleaned := atomic.LoadUint64(&s.totalEventsCleanedUp)

	s.mu.Unlock()

	// Log comprehensive final statistics (after releasing lock)
	log.Printf("[gpu-subscriber] Final stats: events_read=%d, events_dropped=%d, events_cleaned=%d",
		eventsRead, eventsDropped, eventsCleaned)

	return nil
}

// RegisterEventCallback registers a callback for specific event types
func (s *SharedMemorySubscriber) RegisterEventCallback(eventType GPUEventType, callback func(*GPUEvent)) {
	s.callbackMu.Lock()
	defer s.callbackMu.Unlock()
	s.eventCallbacks[eventType] = callback
}

// triggerCallbacks triggers registered callbacks for events
func (s *SharedMemorySubscriber) triggerCallbacks(events []*GPUEvent) {
	s.callbackMu.RLock()
	defer s.callbackMu.RUnlock()

	for _, event := range events {
		if callback, exists := s.eventCallbacks[event.EventType]; exists {
			// Run callback in goroutine to avoid blocking
			go callback(event)
		}
	}
}

// StartPolling starts background polling with production features
func (s *SharedMemorySubscriber) StartPolling(interval time.Duration, maxEventsPerPoll int) {
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		log.Printf("[gpu-subscriber] Started polling (interval=%v, maxEvents=%d)",
			interval, maxEventsPerPoll)

		consecutiveErrors := 0
		const maxConsecutiveErrors = 10

		for {
			select {
			case <-s.stopCh:
				log.Printf("[gpu-subscriber] Stopped polling")
				return
			case <-ticker.C:
				// Check if still active before polling to avoid deadlock during shutdown
				s.mu.RLock()
				isActive := s.active
				s.mu.RUnlock()

				if !isActive {
					log.Printf("[gpu-subscriber] Subscriber no longer active, stopping polling")
					return
				}

				events, err := s.PollEvents(maxEventsPerPoll)
				if err != nil {
					consecutiveErrors++
					log.Printf("[gpu-subscriber] Poll error (%d/%d): %v",
						consecutiveErrors, maxConsecutiveErrors, err)

					if consecutiveErrors >= maxConsecutiveErrors {
						log.Printf("[gpu-subscriber] Too many consecutive errors, backing off")
						time.Sleep(5 * time.Second)
						consecutiveErrors = 0
					}
					continue
				}

				consecutiveErrors = 0
				if len(events) > 0 {
					// Count event types
					kernelEvents := 0
					statsEvents := 0
					for _, evt := range events {
						if evt.EventType == GPUEventKernelStart || evt.EventType == GPUEventKernelEnd {
							kernelEvents++
						} else if evt.EventType == GPUEventStatsSnapshot {
							statsEvents++
						}
					}
					log.Printf("[gpu-subscriber] Polled %d events (kernel=%d, stats=%d, cached_pids=%d)",
						len(events), kernelEvents, statsEvents, len(s.processedEvents))
				}

				// Periodic statistics logging (every 100 poll cycles)
				if s.pollCallCount%100 == 0 && s.pollCallCount > 0 {
					stats := s.GetProductionStatistics()
					if stats != nil {
						log.Printf("[gpu-subscriber] Periodic stats: mem_usage=%v MB, events_read=%v, avg_processing=%v",
							stats["memory_usage_mb"], stats["events_read"], stats["avg_processing_time"])
					}
				}
			}
		}
	}()
}
