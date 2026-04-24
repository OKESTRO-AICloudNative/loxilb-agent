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
#cgo LDFLAGS: -lnvidia-ml

#include <nvml.h>
#include <stdlib.h>
#include <string.h>

// Error code wrapper
static inline int nvml_init_wrapper(void) {
    return (int)nvmlInit_v2();
}

static inline int nvml_shutdown_wrapper(void) {
    return (int)nvmlShutdown();
}

static inline int nvml_device_get_count_wrapper(unsigned int *count) {
    return (int)nvmlDeviceGetCount_v2(count);
}

static inline int nvml_device_get_handle_wrapper(unsigned int index, nvmlDevice_t *device) {
    return (int)nvmlDeviceGetHandleByIndex_v2(index, device);
}

static inline int nvml_device_get_name_wrapper(nvmlDevice_t device, char *name, unsigned int len) {
    return (int)nvmlDeviceGetName(device, name, len);
}

static inline int nvml_device_get_temperature_wrapper(nvmlDevice_t device, nvmlTemperatureSensors_t sensor, unsigned int *temp) {
    return (int)nvmlDeviceGetTemperature(device, sensor, temp);
}

static inline int nvml_device_get_power_usage_wrapper(nvmlDevice_t device, unsigned int *power) {
    return (int)nvmlDeviceGetPowerUsage(device, power);
}

static inline int nvml_device_get_memory_info_wrapper(nvmlDevice_t device, nvmlMemory_t *memory) {
    return (int)nvmlDeviceGetMemoryInfo(device, memory);
}

static inline int nvml_device_get_utilization_wrapper(nvmlDevice_t device, nvmlUtilization_t *util) {
    return (int)nvmlDeviceGetUtilizationRates(device, util);
}

static inline int nvml_device_get_clock_wrapper(nvmlDevice_t device, nvmlClockType_t type, unsigned int *clock) {
    return (int)nvmlDeviceGetClockInfo(device, type, clock);
}

static inline int nvml_device_get_throttle_reasons_wrapper(nvmlDevice_t device, unsigned long long *reasons) {
    return (int)nvmlDeviceGetCurrentClocksThrottleReasons(device, reasons);
}

static inline int nvml_device_get_ecc_errors_wrapper(nvmlDevice_t device,
    nvmlMemoryErrorType_t errorType, nvmlEccCounterType_t counterType, unsigned long long *count) {
    return (int)nvmlDeviceGetTotalEccErrors(device, errorType, counterType, count);
}

static inline int nvml_device_get_pcie_throughput_wrapper(nvmlDevice_t device,
    nvmlPcieUtilCounter_t counter, unsigned int *value) {
    return (int)nvmlDeviceGetPcieThroughput(device, counter, value);
}

// Per-process GPU memory tracking
static inline int nvml_device_get_compute_running_processes_wrapper(nvmlDevice_t device,
    unsigned int *infoCount, nvmlProcessInfo_t *infos) {
    return (int)nvmlDeviceGetComputeRunningProcesses(device, infoCount, infos);
}

// Throttle reason constants - use #define for CGO compatibility
#define NVML_THROTTLE_GPU_IDLE         0x0000000000000001ULL
#define NVML_THROTTLE_HW_SLOWDOWN      0x0000000000000008ULL
#define NVML_THROTTLE_HW_THERMAL       0x0000000000000040ULL
#define NVML_THROTTLE_HW_POWER_BRAKE   0x0000000000000080ULL
#define NVML_THROTTLE_SW_POWER_CAP     0x0000000000000004ULL
#define NVML_THROTTLE_SW_THERMAL       0x0000000000000020ULL

*/
import "C"

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"
	"unsafe"
)

// NVMLConfig holds configuration for NVML monitor
type NVMLConfig struct {
	PollingInterval time.Duration
	DeviceIDs       []int // Specific devices to monitor, empty = all
	DebugLevel      int
}

// DefaultNVMLConfig returns default NVML configuration
func DefaultNVMLConfig() *NVMLConfig {
	return &NVMLConfig{
		PollingInterval: 1 * time.Second,
		DeviceIDs:       nil, // Monitor all devices
		DebugLevel:      0,
	}
}

// nvmlMonitorImpl implements NVMLMonitor interface
type nvmlMonitorImpl struct {
	config      *NVMLConfig
	initialized bool
	running     bool
	ctx         context.Context
	cancel      context.CancelFunc
	wg          sync.WaitGroup
	mu          sync.RWMutex

	deviceCount  int
	devices      []C.nvmlDevice_t
	deviceStats  map[int]*GPUMetrics
	processStats map[uint32]*ProcessMetrics // Per-process memory from NVML
	statsMu      sync.RWMutex
}

// NewNVMLMonitorReal creates a real NVML monitor implementation
func NewNVMLMonitorReal(config *NVMLConfig) (NVMLMonitor, error) {
	if config == nil {
		config = DefaultNVMLConfig()
	}

	return &nvmlMonitorImpl{
		config:       config,
		deviceStats:  make(map[int]*GPUMetrics),
		processStats: make(map[uint32]*ProcessMetrics),
	}, nil
}

// Start initializes NVML and starts monitoring
func (n *nvmlMonitorImpl) Start(ctx context.Context) error {
	n.mu.Lock()
	defer n.mu.Unlock()

	if n.running {
		return fmt.Errorf("NVML monitor already running")
	}

	// Initialize NVML
	ret := C.nvml_init_wrapper()
	if ret != 0 {
		return fmt.Errorf("failed to initialize NVML: %d", ret)
	}

	n.initialized = true

	// Get device count
	var count C.uint
	ret = C.nvml_device_get_count_wrapper(&count)
	if ret != 0 {
		C.nvml_shutdown_wrapper()
		return fmt.Errorf("failed to get device count: %d", ret)
	}

	n.deviceCount = int(count)
	if n.deviceCount == 0 {
		C.nvml_shutdown_wrapper()
		return fmt.Errorf("no NVIDIA GPUs found")
	}

	// Get device handles
	n.devices = make([]C.nvmlDevice_t, n.deviceCount)
	for i := 0; i < n.deviceCount; i++ {
		ret = C.nvml_device_get_handle_wrapper(C.uint(i), &n.devices[i])
		if ret != 0 {
			C.nvml_shutdown_wrapper()
			return fmt.Errorf("failed to get device handle for GPU %d: %d", i, ret)
		}
	}

	// Start monitoring goroutine
	n.ctx, n.cancel = context.WithCancel(ctx)
	n.running = true

	n.wg.Add(1)
	go n.pollLoop()

	slog.Info("nvml monitor started", "gpu_count", n.deviceCount)

	return nil
}

// Stop shuts down NVML monitoring
func (n *nvmlMonitorImpl) Stop() error {
	n.mu.Lock()
	defer n.mu.Unlock()

	if !n.running {
		return nil
	}

	// Signal goroutines to stop
	if n.cancel != nil {
		n.cancel()
	}

	// Wait for goroutines
	n.wg.Wait()

	// Shutdown NVML
	if n.initialized {
		C.nvml_shutdown_wrapper()
		n.initialized = false
	}

	n.running = false
	slog.Info("nvml monitor stopped")

	return nil
}

// GetDeviceStats returns current device statistics
func (n *nvmlMonitorImpl) GetDeviceStats() map[int]*GPUMetrics {
	n.statsMu.RLock()
	defer n.statsMu.RUnlock()

	// Return a copy
	result := make(map[int]*GPUMetrics, len(n.deviceStats))
	for id, stats := range n.deviceStats {
		statsCopy := *stats
		result[id] = &statsCopy
	}

	return result
}

// GetDeviceCount returns number of GPU devices
func (n *nvmlMonitorImpl) GetDeviceCount() int {
	return n.deviceCount
}

// pollLoop continuously polls NVML for device stats and process info
func (n *nvmlMonitorImpl) pollLoop() {
	defer n.wg.Done()

	ticker := time.NewTicker(n.config.PollingInterval)
	defer ticker.Stop()

	// Initial collection
	n.collectDeviceStats()
	n.collectProcessStats()

	for {
		select {
		case <-n.ctx.Done():
			return
		case <-ticker.C:
			n.collectDeviceStats()
			n.collectProcessStats()
		}
	}
}

// collectDeviceStats reads metrics from all GPU devices
func (n *nvmlMonitorImpl) collectDeviceStats() {
	newStats := make(map[int]*GPUMetrics)

	slog.Debug("nvml collectDeviceStats", "device_count", n.deviceCount)

	for i := 0; i < n.deviceCount; i++ {
		// Check if we should monitor this device
		if len(n.config.DeviceIDs) > 0 {
			found := false
			for _, id := range n.config.DeviceIDs {
				if id == i {
					found = true
					break
				}
			}
			if !found {
				continue
			}
		}

		metrics := n.collectDeviceMetrics(i)
		if metrics != nil {
			newStats[i] = metrics
			slog.Debug("nvml device metrics",
				"device_id", i,
				"device_name", metrics.DeviceName,
				"temperature_c", metrics.Temperature,
				"memory_used_mb", metrics.MemoryUsed/(1024*1024),
				"memory_total_mb", metrics.MemoryTotal/(1024*1024),
				"gpu_utilization_pct", metrics.GPUUtilization)
		}
	}

	n.statsMu.Lock()
	n.deviceStats = newStats
	n.statsMu.Unlock()

	slog.Debug("nvml collectDeviceStats complete", "collected_count", len(newStats))
}

// collectDeviceMetrics collects metrics for a single device
func (n *nvmlMonitorImpl) collectDeviceMetrics(deviceIndex int) *GPUMetrics {
	device := n.devices[deviceIndex]
	metrics := &GPUMetrics{
		DeviceID:   deviceIndex,
		LastUpdate: time.Now(),
	}

	// Device name
	name := make([]C.char, 64)
	if C.nvml_device_get_name_wrapper(device, &name[0], 64) == 0 {
		metrics.DeviceName = C.GoString(&name[0])
	}

	// Temperature
	var temp C.uint
	if C.nvml_device_get_temperature_wrapper(device, C.NVML_TEMPERATURE_GPU, &temp) == 0 {
		metrics.Temperature = int32(temp)
	}

	// Power usage (in milliwatts)
	var power C.uint
	if C.nvml_device_get_power_usage_wrapper(device, &power) == 0 {
		metrics.PowerUsage = uint32(power)
	}

	// Memory info
	var memInfo C.nvmlMemory_t
	if C.nvml_device_get_memory_info_wrapper(device, &memInfo) == 0 {
		metrics.MemoryTotal = uint64(memInfo.total)
		metrics.MemoryUsed = uint64(memInfo.used)
		metrics.MemoryFree = uint64(memInfo.free)
	}

	// Utilization rates
	var util C.nvmlUtilization_t
	if C.nvml_device_get_utilization_wrapper(device, &util) == 0 {
		metrics.GPUUtilization = uint32(util.gpu)
		metrics.MemoryUtilization = uint32(util.memory)
	}

	// Clock speeds
	var clockSM, clockMem C.uint
	if C.nvml_device_get_clock_wrapper(device, C.NVML_CLOCK_SM, &clockSM) == 0 {
		metrics.ClockSM = uint32(clockSM)
	}
	if C.nvml_device_get_clock_wrapper(device, C.NVML_CLOCK_MEM, &clockMem) == 0 {
		metrics.ClockMemory = uint32(clockMem)
	}

	// Throttling status
	var throttleReasons C.ulonglong
	if C.nvml_device_get_throttle_reasons_wrapper(device, &throttleReasons) == 0 {
		// Check for thermal or power-related throttling
		thermalThrottle := throttleReasons & (C.NVML_THROTTLE_HW_THERMAL | C.NVML_THROTTLE_SW_THERMAL)
		powerThrottle := throttleReasons & (C.NVML_THROTTLE_HW_POWER_BRAKE | C.NVML_THROTTLE_SW_POWER_CAP | C.NVML_THROTTLE_HW_SLOWDOWN)
		metrics.IsThrottling = thermalThrottle != 0 || powerThrottle != 0
	}

	// ECC errors (if supported)
	var eccErrors C.ulonglong
	if C.nvml_device_get_ecc_errors_wrapper(device, C.NVML_MEMORY_ERROR_TYPE_UNCORRECTED,
		C.NVML_VOLATILE_ECC, &eccErrors) == 0 {
		metrics.ECCErrors = uint64(eccErrors)
	}

	return metrics
}

// collectProcessStats collects per-process GPU memory usage from NVML
func (n *nvmlMonitorImpl) collectProcessStats() {
	newProcessStats := make(map[uint32]*ProcessMetrics)

	slog.Debug("nvml collectProcessStats start", "device_count", n.deviceCount)

	for i := 0; i < n.deviceCount; i++ {
		device := n.devices[i]

		// First call to get the count
		var count C.uint = 0
		ret := C.nvml_device_get_compute_running_processes_wrapper(device, &count, nil)

		if ret != C.NVML_SUCCESS && ret != C.NVML_ERROR_INSUFFICIENT_SIZE {
			slog.Debug("nvml failed to get process count", "device_id", i, "ret", ret)
			continue
		}

		if count == 0 {
			slog.Debug("nvml no processes running on device", "device_id", i)
			continue
		}

		// Allocate buffer and get actual process info
		processInfos := make([]C.nvmlProcessInfo_t, count)
		ret = C.nvml_device_get_compute_running_processes_wrapper(device, &count, &processInfos[0])

		if ret != C.NVML_SUCCESS {
			slog.Debug("nvml failed to get process info", "device_id", i, "ret", ret)
			continue
		}

		slog.Debug("nvml found processes on device", "count", count, "device_id", i)

		// Process each PID
		for j := C.uint(0); j < count; j++ {
			info := processInfos[j]
			pid := uint32(info.pid)
			memUsed := uint64(info.usedGpuMemory)

			// Create or update process metrics
			if existing, ok := newProcessStats[pid]; ok {
				// Process is using multiple GPUs - sum the memory
				existing.GPUMemoryAllocated += memUsed
			} else {
				newProcessStats[pid] = &ProcessMetrics{
					PID:                pid,
					GPUDeviceID:        i,
					GPUMemoryAllocated: memUsed,
					LastUpdate:         time.Now(),
					// CUDA operation counts will be filled by CUDA uprobe monitor
				}
			}

			slog.Debug("nvml pid gpu memory",
				"pid", pid,
				"device_id", i,
				"memory_mb", memUsed/(1024*1024))
		}
	}

	// Update process stats atomically
	n.statsMu.Lock()
	n.processStats = newProcessStats
	n.statsMu.Unlock()

	slog.Debug("nvml collectProcessStats complete", "process_count", len(newProcessStats))
}

// GetProcessMetrics returns per-process GPU memory metrics from NVML
func (n *nvmlMonitorImpl) GetProcessMetrics() map[uint32]*ProcessMetrics {
	n.statsMu.RLock()
	defer n.statsMu.RUnlock()

	// Return a copy to avoid race conditions
	result := make(map[uint32]*ProcessMetrics, len(n.processStats))
	for pid, metrics := range n.processStats {
		metricsCopy := *metrics
		result[pid] = &metricsCopy
	}

	return result
}

// GetDeviceMetrics returns metrics for a specific device
func (n *nvmlMonitorImpl) GetDeviceMetrics(deviceID int) (*GPUMetrics, error) {
	n.statsMu.RLock()
	defer n.statsMu.RUnlock()

	metrics, ok := n.deviceStats[deviceID]
	if !ok {
		return nil, fmt.Errorf("device %d not found", deviceID)
	}

	metricsCopy := *metrics
	return &metricsCopy, nil
}

// SimpleHealthScoreConfig holds configuration for simple health scoring (nvml-based)
type SimpleHealthScoreConfig struct {
	// Temperature thresholds (Celsius)
	TempWarning  int32 // Default: 75
	TempCritical int32 // Default: 85

	// Memory thresholds (percentage)
	MemoryWarning  float64 // Default: 0.85 (85%)
	MemoryCritical float64 // Default: 0.95 (95%)

	// Utilization thresholds
	UtilizationHigh float64 // Default: 0.9 (90%)

	// Error thresholds
	ECCErrorThreshold uint64 // Default: 10

	// Weights for composite score (should sum to 1.0)
	WeightTemperature float64
	WeightMemory      float64
	WeightUtilization float64
	WeightThrottling  float64
	WeightErrors      float64
}

// DefaultHealthScoreConfig returns default health scoring configuration
func DefaultHealthScoreConfig() *SimpleHealthScoreConfig {
	return &SimpleHealthScoreConfig{
		TempWarning:       75,
		TempCritical:      85,
		MemoryWarning:     0.85,
		MemoryCritical:    0.95,
		UtilizationHigh:   0.90,
		ECCErrorThreshold: 10,
		WeightTemperature: 0.25,
		WeightMemory:      0.30,
		WeightUtilization: 0.20,
		WeightThrottling:  0.15,
		WeightErrors:      0.10,
	}
}

// CalculateHealthScore computes health score for a GPU device
func CalculateHealthScore(metrics *GPUMetrics, config *SimpleHealthScoreConfig) *HealthScore {
	if config == nil {
		config = DefaultHealthScoreConfig()
	}

	score := &HealthScore{
		LastUpdate: time.Now(),
	}

	// Temperature score (1.0 = cool, 0.0 = critical)
	if metrics.Temperature <= config.TempWarning {
		score.Temperature = 1.0
	} else if metrics.Temperature >= config.TempCritical {
		score.Temperature = 0.0
	} else {
		// Linear interpolation between warning and critical
		score.Temperature = float64(config.TempCritical-metrics.Temperature) /
			float64(config.TempCritical-config.TempWarning)
	}

	// Memory score (1.0 = plenty free, 0.0 = full)
	if metrics.MemoryTotal > 0 {
		usedRatio := float64(metrics.MemoryUsed) / float64(metrics.MemoryTotal)
		if usedRatio <= config.MemoryWarning {
			score.Memory = 1.0 - (usedRatio/config.MemoryWarning)*0.3 // Scale 1.0 -> 0.7
		} else if usedRatio >= config.MemoryCritical {
			score.Memory = 0.0
		} else {
			// Linear interpolation
			score.Memory = 0.7 * (config.MemoryCritical - usedRatio) /
				(config.MemoryCritical - config.MemoryWarning)
		}
	} else {
		score.Memory = 0.5 // Unknown
	}

	// GPU utilization score (higher utilization = lower availability)
	utilRatio := float64(metrics.GPUUtilization) / 100.0
	if utilRatio <= config.UtilizationHigh {
		score.GPU = 1.0 - (utilRatio * 0.3) // Scale 1.0 -> 0.7
	} else {
		score.GPU = 0.7 * (1.0 - utilRatio) / (1.0 - config.UtilizationHigh)
	}

	// Throttling score (binary: 1.0 = not throttling, 0.0 = throttling)
	score.Throttling = metrics.IsThrottling
	throttleScore := 1.0
	if metrics.IsThrottling {
		throttleScore = 0.0
	}

	// Error score (1.0 = no errors, decreases with errors)
	errorScore := 1.0
	if metrics.ECCErrors > 0 {
		if metrics.ECCErrors >= config.ECCErrorThreshold {
			errorScore = 0.0
		} else {
			errorScore = 1.0 - float64(metrics.ECCErrors)/float64(config.ECCErrorThreshold)
		}
	}
	score.ErrorRate = 1.0 - errorScore

	// Calculate overall weighted score
	score.Overall = score.Temperature*config.WeightTemperature +
		score.Memory*config.WeightMemory +
		score.GPU*config.WeightUtilization +
		throttleScore*config.WeightThrottling +
		errorScore*config.WeightErrors

	// Determine recommendation
	if score.Overall >= 0.7 && !metrics.IsThrottling {
		score.Recommendation = "ROUTE_HERE"
	} else if score.Overall >= 0.4 && !metrics.IsThrottling {
		score.Recommendation = "ROUTE_IF_NEEDED"
	} else if score.Overall >= 0.2 {
		score.Recommendation = "AVOID"
	} else {
		score.Recommendation = "DO_NOT_ROUTE"
	}

	return score
}

// CalculateAllHealthScores computes health scores for all monitored devices
func (n *nvmlMonitorImpl) CalculateAllHealthScores(config *SimpleHealthScoreConfig) map[int]*HealthScore {
	n.statsMu.RLock()
	defer n.statsMu.RUnlock()

	scores := make(map[int]*HealthScore, len(n.deviceStats))
	for id, metrics := range n.deviceStats {
		scores[id] = CalculateHealthScore(metrics, config)
	}

	return scores
}

// Memory helpers for C strings
func cStringFree(p *C.char) {
	C.free(unsafe.Pointer(p))
}
