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

package nvidia

// Phase 3 Plan 02 (DEP-01) — replaces 86 inline-CGO wrappers and the former
// link-flag against the NVML library with the github.com/NVIDIA/go-nvml typed
// binding. libnvidia-ml.so is now loaded at runtime via dlopen by go-nvml,
// so the agent builds without libnvidia-ml-dev installed.
//
// Phase 7 PLUG-05 Plan A (D-04) — relocated from pkg/gpumon/nvml_linux.go.
// package rename gpumon -> nvidia; the orchestrator-shared GPUMetrics /
// ProcessMetrics / HealthScore types stay in pkg/gpumon and are referenced
// via the `gpumon` import alias. The NVMLMonitor interface (D-13) is DELETED
// from pkg/gpumon/types.go — NewNVMLMonitorReal now returns the concrete
// *nvmlMonitorImpl, which the NVIDIADriver adapter in driver.go wraps to
// implement pkg/drivers.DeviceDriver + the 3 sub-interfaces (D-09).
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
	gpumon "github.com/loxilb-io/loxilb-ebpf-agent/pkg/gpumon"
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

// nvmlMonitorImpl is the internal NVML access surface. Phase 7 D-13 deleted
// the pkg/gpumon NVMLMonitor interface — the NVIDIADriver adapter in driver.go
// wraps *nvmlMonitorImpl to satisfy pkg/drivers.DeviceDriver + sub-interfaces.
type nvmlMonitorImpl struct {
	// lib is the nvml library handle; injected for testing, defaults to
	// nvml.New() in NewNVMLMonitorReal. Phase 9.1 TEST-04 plan 9.1-02
	// introduces this seam so fake_nvml_test.go can drive Start/Stop/decode
	// lifecycles without real libnvidia-ml.so. Production callers never
	// construct nvmlMonitorImpl directly (the field is unexported and the
	// type is unexported), so the seam cannot leak fakes into production.
	lib         nvml.Interface
	config      *NVMLConfig
	initialized bool
	running     bool
	ctx         context.Context
	cancel      context.CancelFunc
	wg          sync.WaitGroup
	mu          sync.RWMutex

	deviceCount  int
	devices      []nvml.Device
	deviceStats  map[int]*gpumon.GPUMetrics
	processStats map[uint32]*gpumon.ProcessMetrics // Per-process memory from NVML
	statsMu      sync.RWMutex

	// pollingTicker is the NVML polling ticker. Promoted from a local in
	// pollLoop so SetPollingInterval (CONF-06 SIGHUP) can call ticker.Reset(d)
	// at runtime. nil before pollLoop runs; SetPollingInterval is a no-op
	// until then.
	pollingTicker *time.Ticker
}

// NewNVMLMonitorReal creates a real NVML monitor implementation. Phase 7
// D-13: returns the concrete *nvmlMonitorImpl (the NVMLMonitor interface
// is deleted). driver.go's NVIDIADriver wraps this.
func NewNVMLMonitorReal(config *NVMLConfig) (*nvmlMonitorImpl, error) {
	if config == nil {
		config = DefaultNVMLConfig()
	}

	return &nvmlMonitorImpl{
		lib:          nvml.New(), // Phase 9.1 plan 9.1-02 TEST-04: production default; tests inject a fake.
		config:       config,
		deviceStats:  make(map[int]*gpumon.GPUMetrics),
		processStats: make(map[uint32]*gpumon.ProcessMetrics),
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

	rc := n.lib.Init()
	if rc != nvml.SUCCESS {
		if rc == nvml.ERROR_LIBRARY_NOT_FOUND {
			slog.Warn("nvml unavailable — GPU device metrics will be empty",
				"error", n.lib.ErrorString(rc))
			n.deviceCount = 0
			n.deviceStats = make(map[int]*gpumon.GPUMetrics)
			n.running = true
			// No pollLoop spawned — short-circuit per D-02 step 4.
			return nil
		}
		return fmt.Errorf("failed to initialize NVML: %s", n.lib.ErrorString(rc))
	}
	n.initialized = true

	count, rc := n.lib.DeviceGetCount()
	if rc != nvml.SUCCESS {
		n.lib.Shutdown()
		n.initialized = false
		return fmt.Errorf("failed to get device count: %s", n.lib.ErrorString(rc))
	}
	n.deviceCount = count

	if n.deviceCount == 0 {
		n.lib.Shutdown()
		n.initialized = false
		return fmt.Errorf("no NVIDIA GPUs found")
	}

	n.devices = make([]nvml.Device, n.deviceCount)
	for i := 0; i < n.deviceCount; i++ {
		dev, drc := n.lib.DeviceGetHandleByIndex(i)
		if drc != nvml.SUCCESS {
			n.lib.Shutdown()
			n.initialized = false
			return fmt.Errorf("failed to get device handle for GPU %d: %s", i, n.lib.ErrorString(drc))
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
		if rc := n.lib.Shutdown(); rc != nvml.SUCCESS {
			slog.Warn("nvml shutdown returned error", "error", n.lib.ErrorString(rc))
		}
		n.initialized = false
	}
	n.running = false
	slog.Info("nvml monitor stopped")
	return nil
}

// GetDeviceStats returns current device statistics
func (n *nvmlMonitorImpl) GetDeviceStats() map[int]*gpumon.GPUMetrics {
	n.statsMu.RLock()
	defer n.statsMu.RUnlock()
	result := make(map[int]*gpumon.GPUMetrics, len(n.deviceStats))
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
	newStats := make(map[int]*gpumon.GPUMetrics)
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
func (n *nvmlMonitorImpl) collectDeviceMetrics(deviceIndex int) *gpumon.GPUMetrics {
	device := n.devices[deviceIndex]
	metrics := &gpumon.GPUMetrics{DeviceID: deviceIndex, LastUpdate: time.Now()}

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
	newProcessStats := make(map[uint32]*gpumon.ProcessMetrics)

	slog.Debug("nvml collectProcessStats start", "device_count", n.deviceCount)

	for i := 0; i < n.deviceCount; i++ {
		device := n.devices[i]
		procs, rc := device.GetComputeRunningProcesses()
		if rc != nvml.SUCCESS {
			slog.Debug("nvml failed to get process info", "device_id", i, "error", n.lib.ErrorString(rc))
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
				newProcessStats[pid] = &gpumon.ProcessMetrics{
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
func (n *nvmlMonitorImpl) GetProcessMetrics() map[uint32]*gpumon.ProcessMetrics {
	n.statsMu.RLock()
	defer n.statsMu.RUnlock()
	result := make(map[uint32]*gpumon.ProcessMetrics, len(n.processStats))
	for pid, metrics := range n.processStats {
		mc := *metrics
		result[pid] = &mc
	}
	return result
}

// GetDeviceMetrics returns metrics for a specific device
func (n *nvmlMonitorImpl) GetDeviceMetrics(deviceID int) (*gpumon.GPUMetrics, error) {
	n.statsMu.RLock()
	defer n.statsMu.RUnlock()
	metrics, ok := n.deviceStats[deviceID]
	if !ok {
		return nil, fmt.Errorf("device %d not found", deviceID)
	}
	mc := *metrics
	return &mc, nil
}

// CalculateAllHealthScores computes health scores for all monitored devices.
//
// Phase 7 PLUG-05 Plan A: the SimpleHealthScoreConfig type + the
// CalculateHealthScore function stay in pkg/gpumon (consumed by the
// orchestrator's grpc.go / prometheus.go on the TEST-00 golden path —
// D-04 forbids any behavior change to that contract). This driver-side
// helper delegates to gpumon.CalculateHealthScore so the scoring math
// has exactly one definition.
func (n *nvmlMonitorImpl) CalculateAllHealthScores(config *gpumon.SimpleHealthScoreConfig) map[int]*gpumon.HealthScore {
	n.statsMu.RLock()
	defer n.statsMu.RUnlock()

	scores := make(map[int]*gpumon.HealthScore, len(n.deviceStats))
	for id, metrics := range n.deviceStats {
		scores[id] = gpumon.CalculateHealthScore(metrics, config)
	}

	return scores
}
