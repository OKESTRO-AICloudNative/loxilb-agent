//go:build linux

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

// Phase 9.1 plan 9.1-02 TEST-04 — hand-rolled fake of nvml.Interface +
// nvml.Device for driving nvmlMonitorImpl through Start/Stop/decode
// lifecycles without real libnvidia-ml.so.
//
// fakeNVMLLib / fakeDevice embed nvml.Interface / nvml.Device as nil so the
// type system is satisfied for the ~150-method surface — unimplemented
// methods panic at runtime, signaling that the agent has expanded its
// nvml usage beyond the ~5 + ~9 explicitly-overridden methods. That panic
// is the intended test signal (RESEARCH §Pitfall 1): when it fires, the
// test runner surfaces it as a failure, so the fake stays narrow without
// silently masking unexpected agent behavior.
//
// Build-tag: //go:build linux — nvml.Interface references Linux-only CGO
// types (Return, EccCounterType, etc. resolve via dlopen at runtime).
// Darwin builds use nvml_stub.go and never compile this file (Pitfall 6).

package nvidia

import (
	"github.com/NVIDIA/go-nvml/pkg/nvml"
)

// fakeNVMLLib embeds nvml.Interface (nil) — unimplemented methods panic at
// runtime, signaling unexpected agent code paths. Override only the ~5
// methods the agent actually calls (per RESEARCH §Pattern 3).
type fakeNVMLLib struct {
	nvml.Interface // embed nil — satisfies type system for ~150 methods

	initErr        nvml.Return
	deviceCount    int
	devices        map[int]*fakeDevice
	shutdownCalled int
}

func (f *fakeNVMLLib) Init() nvml.Return     { return f.initErr }
func (f *fakeNVMLLib) Shutdown() nvml.Return { f.shutdownCalled++; return nvml.SUCCESS }
func (f *fakeNVMLLib) DeviceGetCount() (int, nvml.Return) {
	return f.deviceCount, nvml.SUCCESS
}
func (f *fakeNVMLLib) DeviceGetHandleByIndex(i int) (nvml.Device, nvml.Return) {
	if d, ok := f.devices[i]; ok {
		return d, nvml.SUCCESS
	}
	return nil, nvml.ERROR_INVALID_ARGUMENT
}
func (f *fakeNVMLLib) ErrorString(r nvml.Return) string { return r.Error() }

// fakeDevice embeds nvml.Device (nil) — same trick for sub-interface
// methods. Override only the ~9 methods the agent's collectDeviceMetrics /
// collectProcessStats actually call.
type fakeDevice struct {
	nvml.Device // embed nil — satisfies type system for ~140 methods

	name      string
	temp      uint32
	power     uint32
	memInfo   nvml.Memory
	util      nvml.Utilization
	clockSM   uint32
	clockMem  uint32
	throttle  uint64
	eccErrors uint64
	procs     []nvml.ProcessInfo
}

func (d *fakeDevice) GetName() (string, nvml.Return) { return d.name, nvml.SUCCESS }
func (d *fakeDevice) GetTemperature(_ nvml.TemperatureSensors) (uint32, nvml.Return) {
	return d.temp, nvml.SUCCESS
}
func (d *fakeDevice) GetPowerUsage() (uint32, nvml.Return) { return d.power, nvml.SUCCESS }
func (d *fakeDevice) GetMemoryInfo() (nvml.Memory, nvml.Return) {
	return d.memInfo, nvml.SUCCESS
}
func (d *fakeDevice) GetUtilizationRates() (nvml.Utilization, nvml.Return) {
	return d.util, nvml.SUCCESS
}
func (d *fakeDevice) GetClockInfo(t nvml.ClockType) (uint32, nvml.Return) {
	switch t {
	case nvml.CLOCK_SM:
		return d.clockSM, nvml.SUCCESS
	case nvml.CLOCK_MEM:
		return d.clockMem, nvml.SUCCESS
	default:
		return 0, nvml.SUCCESS
	}
}
func (d *fakeDevice) GetCurrentClocksThrottleReasons() (uint64, nvml.Return) {
	return d.throttle, nvml.SUCCESS
}
func (d *fakeDevice) GetTotalEccErrors(_ nvml.MemoryErrorType, _ nvml.EccCounterType) (uint64, nvml.Return) {
	return d.eccErrors, nvml.SUCCESS
}
func (d *fakeDevice) GetComputeRunningProcesses() ([]nvml.ProcessInfo, nvml.Return) {
	return d.procs, nvml.SUCCESS
}
