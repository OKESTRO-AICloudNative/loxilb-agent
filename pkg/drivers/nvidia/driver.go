/*
 * Copyright (c) 2024-2026 LoxiLB Authors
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

import (
	"context"
	"fmt"
	"time"

	"github.com/loxilb-io/loxilb-ebpf-agent/options"
	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/drivers"
	gpumon "github.com/loxilb-io/loxilb-ebpf-agent/pkg/gpumon"
)

// NVIDIADriver implements pkg/drivers.DeviceDriver + DeviceThermals +
// DeviceECC + DeviceProcessMetrics for NVIDIA hardware (the contract
// validator per D-09). Wraps the internal nvmlMonitorImpl — the runtime
// dlopen-based NVML access surface relocated from pkg/gpumon by Phase 7
// PLUG-05 Plan A.
//
// Compile-time interface satisfaction is asserted in nvml_test.go:
//
//	var _ drivers.DeviceDriver         = (*NVIDIADriver)(nil)
//	var _ drivers.DeviceThermals       = (*NVIDIADriver)(nil)
//	var _ drivers.DeviceECC            = (*NVIDIADriver)(nil)
//	var _ drivers.DeviceProcessMetrics = (*NVIDIADriver)(nil)
type NVIDIADriver struct {
	monitor *nvmlMonitorImpl // internal NVML access (moved from pkg/gpumon)

	// ebpfMonitor is the NVIDIA kernel-uprobe (CUDA-uprobe) monitor,
	// relocated from pkg/gpumon by Phase 7 PLUG-05 Plan B. It is NOT part of
	// the cross-vendor pkg/drivers.DeviceDriver contract — kernel-uprobe
	// metrics are NVIDIA-specific. The orchestrator reaches it via the
	// EBPFMonitor() accessor (main.go injects it into GPUMonitor through
	// UseEBPFMonitor); GetKernelMetrics / IsDeviceMonitoringEnabled below
	// delegate to it for callers that hold the concrete *NVIDIADriver.
	ebpfMonitor *ebpfMonitorImpl

	// auxMonitors aggregates the NVIDIA-internal auxiliary monitors — the
	// vLLM marker/hello monitors + the Tier 1 common-probe monitor —
	// relocated from pkg/gpumon by Phase 7 PLUG-05 Plan C. These are
	// CUDA-specific (uprobe on libvllm_markers.so + libgpudp.a) and NOT part
	// of the cross-vendor pkg/drivers.DeviceDriver contract. The orchestrator
	// reaches their lifecycle via the AuxMonitors() accessor (main.go injects
	// it into GPUMonitor through UseAuxMonitors).
	auxMonitors *VLLMCommonMonitors
}

// New constructs an NVIDIADriver from Options.NVML config. Phase 7 D-08:
// drivers.nvidia.enabled defaults true; main.go gates Register on
// opts.Drivers.NVIDIA.Enabled. The legacy opts.NVML.Enabled flag still
// governs whether NVML is actually polled vs. left empty (DEP-01 path).
//
// Phase 7 PLUG-05 Plan B: New also builds the NVIDIA kernel-uprobe monitor
// (ebpfMonitor) so the driver carries the full NVIDIA surface. main.go
// reaches it via EBPFMonitor() and injects it into the orchestrator.
func New(opts *options.Options) *NVIDIADriver {
	cfg := DefaultNVMLConfig()
	if opts != nil {
		if opts.NVML.PollingInterval > 0 {
			cfg.PollingInterval = opts.NVML.PollingInterval
		}
	}
	// NewNVMLMonitorReal never errors today; the error return is kept for
	// signature stability across the _linux / _stub pair.
	mon, _ := NewNVMLMonitorReal(cfg)
	// NewEBPFMonitor never errors today (same signature-stability rationale).
	ebpfMon, _ := NewEBPFMonitor(opts)
	// Phase 7 PLUG-05 Plan C: build the NVIDIA-internal auxiliary monitors
	// (vLLM marker/hello + common-probe). Construction is gated internally on
	// the opts.EnableVLLM* / opts.EnableCommonProbe flags; a disabled or
	// failed monitor stays nil (degrade-and-continue).
	auxMon := NewVLLMCommonMonitors(opts)
	return &NVIDIADriver{monitor: mon, ebpfMonitor: ebpfMon, auxMonitors: auxMon}
}

// --- DeviceDriver core 5 methods ---

// Initialize starts the internal NVML monitor. Phase 3 DEP-01 D-02
// graceful-boot semantics are preserved verbatim inside nvmlMonitorImpl.Start.
func (d *NVIDIADriver) Initialize(ctx context.Context) error {
	return d.monitor.Start(ctx)
}

// GetDeviceCount returns the number of NVIDIA GPUs visible to NVML.
func (d *NVIDIADriver) GetDeviceCount() (int, error) {
	return d.monitor.GetDeviceCount(), nil
}

// GetDeviceInfo returns the static hardware identity for a device.
func (d *NVIDIADriver) GetDeviceInfo(deviceID int) (*drivers.DeviceInfo, error) {
	stats := d.monitor.GetDeviceStats()
	m, ok := stats[deviceID]
	if !ok {
		return nil, fmt.Errorf("device %d not found", deviceID)
	}
	// GPUMetrics carries DeviceName but not UUID / PCIeBus today; those
	// stay empty until a future NVML refactor surfaces them (out of
	// Phase 7 scope — no TEST-00 golden field depends on them via this path).
	return &drivers.DeviceInfo{
		Index: m.DeviceID,
		Name:  m.DeviceName,
	}, nil
}

// GetDeviceStats returns the per-poll hardware snapshot for a device.
func (d *NVIDIADriver) GetDeviceStats(deviceID int) (*drivers.DeviceStats, error) {
	stats := d.monitor.GetDeviceStats()
	m, ok := stats[deviceID]
	if !ok {
		return nil, fmt.Errorf("device %d not found", deviceID)
	}
	var temp uint32
	if m.Temperature > 0 {
		temp = uint32(m.Temperature)
	}
	return &drivers.DeviceStats{
		Temperature:       temp,
		PowerUsage:        m.PowerUsage,
		MemoryUsed:        m.MemoryUsed,
		MemoryTotal:       m.MemoryTotal,
		MemoryFree:        m.MemoryFree,
		GPUUtilization:    m.GPUUtilization,
		MemoryUtilization: m.MemoryUtilization,
		SMClock:           m.ClockSM,
		MemClock:          m.ClockMemory,
	}, nil
}

// Shutdown stops the internal NVML monitor.
func (d *NVIDIADriver) Shutdown(ctx context.Context) error {
	return d.monitor.Stop()
}

// --- DeviceThermals sub-interface ---

// GetThrottlingState reports hardware throttling state for a device.
func (d *NVIDIADriver) GetThrottlingState(deviceID int) (*drivers.ThrottlingState, error) {
	stats := d.monitor.GetDeviceStats()
	m, ok := stats[deviceID]
	if !ok {
		return nil, fmt.Errorf("device %d not found", deviceID)
	}
	return &drivers.ThrottlingState{
		IsThrottling: m.IsThrottling,
		ClockSM:      m.ClockSM,
		ClockMemory:  m.ClockMemory,
	}, nil
}

// --- DeviceECC sub-interface ---

// GetECCErrors reports ECC error counts for a device. GPUMetrics.ECCErrors
// is a single aggregated volatile-uncorrected counter today (see
// nvml_linux.go collectDeviceMetrics) — Plan 07-05 maps it to
// UncorrectedErrors; CorrectedErrors stays 0 until a future refactor splits
// the counter (out of Phase 7 scope — no behavior change to the TEST-00
// golden contract, which reads ECCErrors via the gpumon orchestrator path).
func (d *NVIDIADriver) GetECCErrors(deviceID int) (*drivers.ECCStats, error) {
	stats := d.monitor.GetDeviceStats()
	m, ok := stats[deviceID]
	if !ok {
		return nil, fmt.Errorf("device %d not found", deviceID)
	}
	return &drivers.ECCStats{
		CorrectedErrors:   0,
		UncorrectedErrors: m.ECCErrors,
	}, nil
}

// --- DeviceProcessMetrics sub-interface ---

// GetProcessMetrics returns per-process GPU usage observed by NVML.
func (d *NVIDIADriver) GetProcessMetrics() (map[uint32]*drivers.ProcessMetrics, error) {
	internal := d.monitor.GetProcessMetrics()
	out := make(map[uint32]*drivers.ProcessMetrics, len(internal))
	for pid, pm := range internal {
		out[pid] = &drivers.ProcessMetrics{
			PID:             pm.PID,
			Name:            pm.ProcessName,
			GPUMemAllocated: pm.GPUMemoryAllocated,
			KernelLaunches:  pm.KernelLaunches,
		}
	}
	return out, nil
}

// --- optional NVML-specific capability (not a pkg/drivers interface) ---

// SetPollingInterval retunes the internal NVML polling ticker at runtime.
// CONF-06 SIGHUP reload path. NOT part of the pkg/drivers DeviceDriver
// contract — the orchestrator (pkg/gpumon/monitor.go) type-asserts this
// capability via its local nvmlPollingTuner interface so the registry
// surface stays narrow (D-13). No-op until the internal pollLoop starts.
func (d *NVIDIADriver) SetPollingInterval(dur time.Duration) {
	d.monitor.SetPollingInterval(dur)
}

// --- optional NVIDIA-specific kernel-uprobe surface (Phase 7 PLUG-05 Plan B) ---

// EBPFMonitor exposes the NVIDIA kernel-uprobe monitor so the orchestrator
// (pkg/gpumon) can inject it via GPUMonitor.UseEBPFMonitor. The return type is
// the concrete *ebpfMonitorImpl, which structurally satisfies the
// orchestrator's local ebpfKernelMonitor interface — pkg/gpumon never names a
// pkg/drivers/nvidia type (no circular import; nvidia imports gpumon, not the
// reverse). NOT part of the cross-vendor pkg/drivers contract: kernel-uprobe
// metrics are NVIDIA-specific.
func (d *NVIDIADriver) EBPFMonitor() *ebpfMonitorImpl {
	return d.ebpfMonitor
}

// GetKernelMetrics exposes the Phase 2.1 METRICS-01 kernel-uprobe metrics
// for callers that hold the concrete *NVIDIADriver. Delegates to the internal
// ebpfMonitor. NVIDIA-specific — not part of the cross-vendor DeviceDriver
// contract; the orchestrator consumes the same data through the injected
// ebpfKernelMonitor. Returns nil/nil when the eBPF monitor is unset.
func (d *NVIDIADriver) GetKernelMetrics() ([]gpumon.GPUKernelMetric, error) {
	if d.ebpfMonitor == nil {
		return nil, nil
	}
	return d.ebpfMonitor.GetKernelMetrics()
}

// IsDeviceMonitoringEnabled honors Phase 2.1 METRICS-01d (D-07 preservation):
// reports whether the CUDA uprobe monitor attached enough probes to populate
// kernel metrics (>=1 launch-variant AND >=1 sync-variant uprobe attached).
// Delegates to the internal ebpfMonitor; false when the monitor is unset.
func (d *NVIDIADriver) IsDeviceMonitoringEnabled() bool {
	if d.ebpfMonitor == nil {
		return false
	}
	return d.ebpfMonitor.IsDeviceMonitoringEnabled()
}

// --- optional NVIDIA-specific auxiliary-monitor surface (Phase 7 PLUG-05 Plan C) ---

// AuxMonitors exposes the NVIDIA-internal auxiliary monitors (vLLM marker/hello
// + common-probe) so the orchestrator (pkg/gpumon) can inject them via
// GPUMonitor.UseAuxMonitors. The return type is the concrete
// *VLLMCommonMonitors, which structurally satisfies the orchestrator's local
// auxMonitors interface — pkg/gpumon never names a pkg/drivers/nvidia type (no
// circular import; nvidia imports gpumon, not the reverse). NOT part of the
// cross-vendor pkg/drivers contract: vLLM/common-probe monitoring is
// CUDA-specific. Mirrors the EBPFMonitor() accessor pattern (Plan 07-06).
func (d *NVIDIADriver) AuxMonitors() *VLLMCommonMonitors {
	return d.auxMonitors
}

// StartVLLMMarkerMonitor / StartVLLMHelloMonitor / StartCommonProbeMonitor and
// their Stop counterparts are convenience delegators for callers that hold the
// concrete *NVIDIADriver. The orchestrator does NOT use these — it drives the
// whole auxiliary set through the injected VLLMCommonMonitors aggregate
// (AuxMonitors().Start / .Stop). They are kept for symmetry with the
// per-monitor surface pkg/gpumon previously exposed and for ad-hoc callers.

// StartAuxMonitors brings every enabled NVIDIA-internal auxiliary monitor
// online (vLLM marker OR hello, plus common-probe). nil-safe.
func (d *NVIDIADriver) StartAuxMonitors(ctx context.Context) error {
	if d.auxMonitors == nil {
		return nil
	}
	return d.auxMonitors.Start(ctx)
}

// StopAuxMonitors shuts every NVIDIA-internal auxiliary monitor down. nil-safe.
func (d *NVIDIADriver) StopAuxMonitors() error {
	if d.auxMonitors == nil {
		return nil
	}
	return d.auxMonitors.Stop()
}
