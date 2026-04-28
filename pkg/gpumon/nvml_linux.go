//go:build linux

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

// Phase 3 Plan 02 (DEP-01) — replaces 86 inline-CGO wrappers and the former
// link-flag against the NVML library with the github.com/NVIDIA/go-nvml typed
// binding. libnvidia-ml.so is now loaded at runtime via dlopen by go-nvml,
// so the agent builds without libnvidia-ml-dev installed.
//
// Throttle reason mapping (former C #defines -> go-nvml constants):
//   GPU_IDLE       (0x01) -> nvml.ClocksThrottleReasonGpuIdle
//   SW_POWER_CAP   (0x04) -> nvml.ClocksThrottleReasonSwPowerCap
//   HW_SLOWDOWN    (0x08) -> nvml.ClocksThrottleReasonHwSlowdown
//   SW_THERMAL     (0x20) -> nvml.ClocksThrottleReasonSwThermalSlowdown
//   HW_THERMAL     (0x40) -> nvml.ClocksThrottleReasonHwThermalSlowdown
//   HW_POWER_BRAKE (0x80) -> nvml.ClocksThrottleReasonHwPowerBrakeSlowdown

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/NVIDIA/go-nvml/pkg/nvml"
	"github.com/loxilb-io/loxilb-ebpf-agent/options"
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
	devices      []nvml.Device
	deviceStats  map[int]*GPUMetrics
	processStats map[uint32]*ProcessMetrics // Per-process memory from NVML
	statsMu      sync.RWMutex

	// pollingTicker is the NVML polling ticker. Promoted from a local in
	// pollLoop so SetPollingInterval (CONF-06 SIGHUP) can call ticker.Reset(d)
	// at runtime. nil before pollLoop runs; SetPollingInterval is a no-op
	// until then.
	pollingTicker *time.Ticker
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

// Start initializes NVML and starts monitoring.
//
// DEP-01 D-02 graceful path: when libnvidia-ml.so is absent at runtime,
// nvml.Init() returns ERROR_LIBRARY_NOT_FOUND -- emit one-shot slog.Warn,
// leave deviceCount=0 / deviceStats empty, mark running so Stop() is a
// no-op, and return nil so the agent boots on CPU-only / air-gapped hosts.
// Other init failures (DRIVER_NOT_LOADED, NO_PERMISSION, ...) surface as
// real errors per Pitfall 1.
func (n *nvmlMonitorImpl) Start(ctx context.Context) error {
	n.mu.Lock()
	defer n.mu.Unlock()

	if n.running {
		return fmt.Errorf("NVML monitor already running")
	}

	rc := nvml.Init()
	if rc != nvml.SUCCESS {
		if rc == nvml.ERROR_LIBRARY_NOT_FOUND {
			slog.Warn("nvml unavailable — GPU device metrics will be empty",
				"error", nvml.ErrorString(rc))
			n.deviceCount = 0
			n.deviceStats = make(map[int]*GPUMetrics)
			n.running = true
			// No pollLoop spawned — short-circuit per D-02 step 4.
			return nil
		}
		return fmt.Errorf("failed to initialize NVML: %s", nvml.ErrorString(rc))
	}
	n.initialized = true

	count, rc := nvml.DeviceGetCount()
	if rc != nvml.SUCCESS {
		nvml.Shutdown()
		n.initialized = false
		return fmt.Errorf("failed to get device count: %s", nvml.ErrorString(rc))
	}
	n.deviceCount = count

	if n.deviceCount == 0 {
		nvml.Shutdown()
		n.initialized = false
		return fmt.Errorf("no NVIDIA GPUs found")
	}

	n.devices = make([]nvml.Device, n.deviceCount)
	for i := 0; i < n.deviceCount; i++ {
		dev, drc := nvml.DeviceGetHandleByIndex(i)
		if drc != nvml.SUCCESS {
			nvml.Shutdown()
			n.initialized = false
			return fmt.Errorf("failed to get device handle for GPU %d: %s", i, nvml.ErrorString(drc))
		}
		n.devices[i] = dev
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
	if n.cancel != nil {
		n.cancel()
	}
	n.wg.Wait() // no-op when graceful path skipped pollLoop
	if n.initialized {
		if rc := nvml.Shutdown(); rc != nvml.SUCCESS {
			slog.Warn("nvml shutdown returned error", "error", nvml.ErrorString(rc))
		}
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
	result := make(map[int]*GPUMetrics, len(n.deviceStats))
	for id, stats := range n.deviceStats {
		sc := *stats
		result[id] = &sc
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

	n.pollingTicker = time.NewTicker(n.config.PollingInterval)
	defer n.pollingTicker.Stop()

	// Initial collection
	n.collectDeviceStats()
	n.collectProcessStats()

	for {
		select {
		case <-n.ctx.Done():
			return
		case <-n.pollingTicker.C:
			n.collectDeviceStats()
			n.collectProcessStats()
		}
	}
}

// SetPollingInterval updates the NVML polling ticker interval at runtime.
// CONF-06 SIGHUP reload path. No-op if pollLoop has not yet started (ticker
// is nil) — this matches the DEP-01 D-02 graceful path where libnvidia-ml.so
// is absent and pollLoop never spawned.
func (n *nvmlMonitorImpl) SetPollingInterval(d time.Duration) {
	if n.pollingTicker != nil {
		n.pollingTicker.Reset(d)
	}
}

// shouldMonitorDevice reports whether device i is in the monitored set.
func (n *nvmlMonitorImpl) shouldMonitorDevice(i int) bool {
	if len(n.config.DeviceIDs) == 0 {
		return true
	}
	for _, id := range n.config.DeviceIDs {
		if id == i {
			return true
		}
	}
	return false
}

// collectDeviceStats reads metrics from all GPU devices
func (n *nvmlMonitorImpl) collectDeviceStats() {
	newStats := make(map[int]*GPUMetrics)
	slog.Debug("nvml collectDeviceStats", "device_count", n.deviceCount)
	for i := 0; i < n.deviceCount; i++ {
		if !n.shouldMonitorDevice(i) {
			continue
		}
		metrics := n.collectDeviceMetrics(i)
		if metrics != nil {
			newStats[i] = metrics
			slog.Debug("nvml device metrics",
				"device_id", i, "device_name", metrics.DeviceName,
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

// throttleMaskAny is the bitmask of throttle reasons that are interpreted
// as the device actively throttling (matches the legacy CGO behavior at
// nvml_linux.go:373-378 pre-rewrite).
const throttleMaskAny = nvml.ClocksThrottleReasonHwThermalSlowdown |
	nvml.ClocksThrottleReasonSwThermalSlowdown |
	nvml.ClocksThrottleReasonHwPowerBrakeSlowdown |
	nvml.ClocksThrottleReasonSwPowerCap |
	nvml.ClocksThrottleReasonHwSlowdown

// collectDeviceMetrics collects metrics for a single device
func (n *nvmlMonitorImpl) collectDeviceMetrics(deviceIndex int) *GPUMetrics {
	device := n.devices[deviceIndex]
	metrics := &GPUMetrics{DeviceID: deviceIndex, LastUpdate: time.Now()}

	if name, rc := device.GetName(); rc == nvml.SUCCESS {
		metrics.DeviceName = name
	}
	if temp, rc := device.GetTemperature(nvml.TEMPERATURE_GPU); rc == nvml.SUCCESS {
		metrics.Temperature = int32(temp)
	}
	if power, rc := device.GetPowerUsage(); rc == nvml.SUCCESS {
		metrics.PowerUsage = power // milliwatts
	}
	if mem, rc := device.GetMemoryInfo(); rc == nvml.SUCCESS {
		metrics.MemoryTotal = mem.Total
		metrics.MemoryUsed = mem.Used
		metrics.MemoryFree = mem.Free
	}
	if util, rc := device.GetUtilizationRates(); rc == nvml.SUCCESS {
		metrics.GPUUtilization = util.Gpu
		metrics.MemoryUtilization = util.Memory
	}
	if clockSM, rc := device.GetClockInfo(nvml.CLOCK_SM); rc == nvml.SUCCESS {
		metrics.ClockSM = clockSM
	}
	if clockMem, rc := device.GetClockInfo(nvml.CLOCK_MEM); rc == nvml.SUCCESS {
		metrics.ClockMemory = clockMem
	}
	// Throttling: legacy bitmask semantics preserved via throttleMaskAny.
	if reasons, rc := device.GetCurrentClocksThrottleReasons(); rc == nvml.SUCCESS {
		metrics.IsThrottling = reasons&throttleMaskAny != 0
	}
	if eccErrors, rc := device.GetTotalEccErrors(nvml.MEMORY_ERROR_TYPE_UNCORRECTED, nvml.VOLATILE_ECC); rc == nvml.SUCCESS {
		metrics.ECCErrors = eccErrors
	}
	return metrics
}

// collectProcessStats collects per-process GPU memory usage from NVML
func (n *nvmlMonitorImpl) collectProcessStats() {
	newProcessStats := make(map[uint32]*ProcessMetrics)

	slog.Debug("nvml collectProcessStats start", "device_count", n.deviceCount)

	for i := 0; i < n.deviceCount; i++ {
		device := n.devices[i]
		procs, rc := device.GetComputeRunningProcesses()
		if rc != nvml.SUCCESS {
			slog.Debug("nvml failed to get process info", "device_id", i, "error", nvml.ErrorString(rc))
			continue
		}
		if len(procs) == 0 {
			slog.Debug("nvml no processes running on device", "device_id", i)
			continue
		}
		slog.Debug("nvml found processes on device", "count", len(procs), "device_id", i)
		for _, info := range procs {
			pid, memUsed := info.Pid, info.UsedGpuMemory
			if existing, ok := newProcessStats[pid]; ok {
				// Process spanning multiple GPUs: sum memory.
				existing.GPUMemoryAllocated += memUsed
			} else {
				newProcessStats[pid] = &ProcessMetrics{
					PID:                pid,
					GPUDeviceID:        i,
					GPUMemoryAllocated: memUsed,
					LastUpdate:         time.Now(),
				}
			}
			slog.Debug("nvml pid gpu memory", "pid", pid, "device_id", i, "memory_mb", memUsed/(1024*1024))
		}
	}
	n.statsMu.Lock()
	n.processStats = newProcessStats
	n.statsMu.Unlock()
	slog.Debug("nvml collectProcessStats complete", "process_count", len(newProcessStats))
}

// GetProcessMetrics returns per-process GPU memory metrics from NVML
func (n *nvmlMonitorImpl) GetProcessMetrics() map[uint32]*ProcessMetrics {
	n.statsMu.RLock()
	defer n.statsMu.RUnlock()
	result := make(map[uint32]*ProcessMetrics, len(n.processStats))
	for pid, metrics := range n.processStats {
		mc := *metrics
		result[pid] = &mc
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
	mc := *metrics
	return &mc, nil
}

// SimpleHealthScoreConfig holds configuration for simple health scoring (nvml-based).
// Defaults: temp 75/85 C, mem 0.85/0.95, util 0.90, ECC 10, weights sum to 1.0.
type SimpleHealthScoreConfig struct {
	TempWarning       int32
	TempCritical      int32
	MemoryWarning     float64
	MemoryCritical    float64
	UtilizationHigh   float64
	ECCErrorThreshold uint64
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
	score := &HealthScore{LastUpdate: time.Now()}

	// Temperature: 1.0 cool, 0.0 critical, linear between warning and critical.
	if metrics.Temperature <= config.TempWarning {
		score.Temperature = 1.0
	} else if metrics.Temperature >= config.TempCritical {
		score.Temperature = 0.0
	} else {
		score.Temperature = float64(config.TempCritical-metrics.Temperature) /
			float64(config.TempCritical-config.TempWarning)
	}

	// Memory: 1.0 plenty free, 0.0 full.
	if metrics.MemoryTotal > 0 {
		usedRatio := float64(metrics.MemoryUsed) / float64(metrics.MemoryTotal)
		switch {
		case usedRatio <= config.MemoryWarning:
			score.Memory = 1.0 - (usedRatio/config.MemoryWarning)*0.3 // 1.0 -> 0.7
		case usedRatio >= config.MemoryCritical:
			score.Memory = 0.0
		default:
			score.Memory = 0.7 * (config.MemoryCritical - usedRatio) /
				(config.MemoryCritical - config.MemoryWarning)
		}
	} else {
		score.Memory = 0.5 // unknown
	}

	// GPU utilization (higher = lower availability).
	utilRatio := float64(metrics.GPUUtilization) / 100.0
	if utilRatio <= config.UtilizationHigh {
		score.GPU = 1.0 - (utilRatio * 0.3) // 1.0 -> 0.7
	} else {
		score.GPU = 0.7 * (1.0 - utilRatio) / (1.0 - config.UtilizationHigh)
	}

	// Throttling: binary.
	score.Throttling = metrics.IsThrottling
	throttleScore := 1.0
	if metrics.IsThrottling {
		throttleScore = 0.0
	}

	// ECC errors: 1.0 none, 0.0 at/above threshold.
	errorScore := 1.0
	if metrics.ECCErrors > 0 {
		if metrics.ECCErrors >= config.ECCErrorThreshold {
			errorScore = 0.0
		} else {
			errorScore = 1.0 - float64(metrics.ECCErrors)/float64(config.ECCErrorThreshold)
		}
	}
	score.ErrorRate = 1.0 - errorScore

	score.Overall = score.Temperature*config.WeightTemperature +
		score.Memory*config.WeightMemory +
		score.GPU*config.WeightUtilization +
		throttleScore*config.WeightThrottling +
		errorScore*config.WeightErrors

	// Phase 5 CONF-02: HealthScoreMin (default zero-point-four) cutoff is
	// operator-tunable via options.Cfg().Thresholds.HealthScoreMin.
	// Defensive nil guard for callers that bypass NewGPUMonitor.
	healthScoreMin := 0.4
	if c := options.Cfg(); c != nil {
		healthScoreMin = c.Thresholds.HealthScoreMin
	}
	switch {
	case score.Overall >= 0.7 && !metrics.IsThrottling:
		score.Recommendation = "ROUTE_HERE"
	case score.Overall >= healthScoreMin && !metrics.IsThrottling:
		score.Recommendation = "ROUTE_IF_NEEDED"
	case score.Overall >= 0.2:
		score.Recommendation = "AVOID"
	default:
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
