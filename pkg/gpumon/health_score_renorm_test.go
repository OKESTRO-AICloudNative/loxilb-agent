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
 *
 * Phase 7 PLUG-05/06 Plan C (D-15 / D-16): regression tests for the D-15
 * deterministic renormalization formula W'[t] = W[t] / Σ_active in
 * CalculateHealthScoreFromDriver. The 4 renormalization cases + the golden
 * invariant are REAL unit assertions using explicit in-test driver doubles.
 * TestHealthScoreRenormDriverIntegration is a D-16 Wave-0 t.Skip scaffold
 * ADDED ALONGSIDE them (it supplements, it does NOT replace, the real
 * assertions) — it reserves the cross-vendor mixed-sub-interface behavioral
 * integration slot un-gated by Phase 9 TEST-06.
 *
 * Build tag: //go:build linux — health_score.go (CalculateHealthScoreFromDriver
 * + the calculate*Score helpers this file asserts against) is linux-only;
 * this test file must carry the same constraint to compile.
 */

package gpumon

import (
	"context"
	"testing"

	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/drivers"
	"github.com/stretchr/testify/require"
)

// --- D-16 Wave-0 t.Skip scaffold (revision iter-2) ---
//
// TestHealthScoreRenormDriverIntegration reserves the slot for the
// cross-vendor mixed sub-interface integration test. The 4 cases below
// (TestHealthScoreRenormNVIDIA / NoECC / NoThermals / CoreOnly) are
// REAL unit assertions using in-test driver doubles; this scaffold is
// the BEHAVIORAL integration test that runs against real registered
// vendor drivers with mixed DeviceThermals/DeviceECC support — un-gated
// by Phase 9 TEST-06. It supplements (does not replace) the real
// assertions. Mirrors the Plan 07-05 nvml_test.go + Plan 07-06
// cuda_uprobe_test.go scaffold convention.
func TestHealthScoreRenormDriverIntegration(t *testing.T) {
	t.Skip("Phase 7 D-16 — un-gated by Phase 9 TEST-06: health score across vendor drivers with mixed sub-interface support")
}

// --- Case 1: NVIDIA (all 3 sub-interfaces) — REAL assertion ---
func TestHealthScoreRenormNVIDIA(t *testing.T) {
	d := &driverAll{temp: 50, mem: 2048, memTotal: 8192, util: 30, smClock: 1500, memClock: 6000}
	hs := CalculateHealthScoreFromDriver(d, 0)
	require.NotNil(t, hs)
	// Identity case: S = 1.00 → weights {0.25, 0.30, 0.20, 0.15, 0.10}.
	expected := 0.25*calculateTemperatureScore(50) +
		0.30*calculateMemoryScore(2048, 8192) +
		0.20*calculateUtilizationScore(30) +
		0.15*calculateThrottlingScore(0, 1500, 6000) +
		0.10*calculateErrorScore(0)
	require.InDelta(t, expected, hs.Overall, 1e-9, "NVIDIA all-3 case must be identity")
}

// --- Case 2: Driver without DeviceECC — REAL assertion ---
func TestHealthScoreRenormNoECC(t *testing.T) {
	d := &driverNoECC2{temp: 50, mem: 2048, memTotal: 8192, util: 30, smClock: 1500, memClock: 6000}
	hs := CalculateHealthScoreFromDriver(d, 0)
	// S = 0.90 → renormalized weights {0.278, 0.333, 0.222, 0.167}.
	expected := (0.25/0.90)*calculateTemperatureScore(50) +
		(0.30/0.90)*calculateMemoryScore(2048, 8192) +
		(0.20/0.90)*calculateUtilizationScore(30) +
		(0.15/0.90)*calculateThrottlingScore(0, 1500, 6000)
	require.InDelta(t, expected, hs.Overall, 1e-9)
}

// --- Case 3: Driver without DeviceThermals — REAL assertion ---
func TestHealthScoreRenormNoThermals(t *testing.T) {
	d := &driverNoThermals{temp: 50, mem: 2048, memTotal: 8192, util: 30}
	hs := CalculateHealthScoreFromDriver(d, 0)
	// S = 0.85.
	expected := (0.25/0.85)*calculateTemperatureScore(50) +
		(0.30/0.85)*calculateMemoryScore(2048, 8192) +
		(0.20/0.85)*calculateUtilizationScore(30) +
		(0.10/0.85)*calculateErrorScore(0)
	require.InDelta(t, expected, hs.Overall, 1e-9)
}

// --- Case 4: Driver without either (core only) — REAL assertion ---
func TestHealthScoreRenormCoreOnly(t *testing.T) {
	d := &driverCoreOnly{temp: 50, mem: 2048, memTotal: 8192, util: 30}
	hs := CalculateHealthScoreFromDriver(d, 0)
	// S = 0.75 → matches CONTEXT.md D-15 worked example 33%/40%/27%.
	expected := (0.25/0.75)*calculateTemperatureScore(50) +
		(0.30/0.75)*calculateMemoryScore(2048, 8192) +
		(0.20/0.75)*calculateUtilizationScore(30)
	require.InDelta(t, expected, hs.Overall, 1e-9)
}

// --- Golden invariant: NVIDIA still produces identical Overall to
//
//	the Phase 1 TEST-00 reference math — REAL assertion ---
func TestHealthScoreRenormGoldenInvariant(t *testing.T) {
	d := &driverAll{temp: 65, mem: 1024, memTotal: 8192, util: 25, smClock: 1410, memClock: 5500}
	hs := CalculateHealthScoreFromDriver(d, 0)
	m := &GPUMetrics{Temperature: 65, MemoryUsed: 1024, MemoryTotal: 8192, GPUUtilization: 25, ClockSM: 1410, ClockMemory: 5500}
	expectedHS := CalculateHealthScoreFromMetrics(m, nil)
	require.InDelta(t, expectedHS.Overall, hs.Overall, 1e-9,
		"NVIDIA driverAll case MUST produce identical Overall to legacy CalculateHealthScoreFromMetrics — TEST-00 golden invariant")
}

// --- 4 test-double structs with explicit method sets ---
//
// Each struct implements a DIFFERENT subset of the pkg/drivers
// sub-interfaces so the type-assertion gates in CalculateHealthScoreFromDriver
// are exercised precisely (no accidental satisfaction).

type driverAll struct {
	temp, mem, memTotal uint64
	util                uint32
	smClock, memClock   uint32
}

// Satisfies DeviceDriver + DeviceThermals + DeviceECC.
func (d *driverAll) Initialize(context.Context) error { return nil }
func (d *driverAll) GetDeviceCount() (int, error)     { return 1, nil }
func (d *driverAll) GetDeviceInfo(int) (*drivers.DeviceInfo, error) {
	return &drivers.DeviceInfo{}, nil
}
func (d *driverAll) GetDeviceStats(int) (*drivers.DeviceStats, error) {
	return &drivers.DeviceStats{
		Temperature: uint32(d.temp), MemoryUsed: d.mem, MemoryTotal: d.memTotal,
		GPUUtilization: d.util, SMClock: d.smClock, MemClock: d.memClock,
	}, nil
}
func (d *driverAll) Shutdown(context.Context) error { return nil }
func (d *driverAll) GetThrottlingState(int) (*drivers.ThrottlingState, error) {
	return &drivers.ThrottlingState{ClockSM: d.smClock, ClockMemory: d.memClock}, nil
}
func (d *driverAll) GetECCErrors(int) (*drivers.ECCStats, error) {
	return &drivers.ECCStats{}, nil
}

type driverNoECC2 struct {
	temp, mem, memTotal uint64
	util                uint32
	smClock, memClock   uint32
}

// Implements DeviceDriver + DeviceThermals ONLY (no DeviceECC).
func (d *driverNoECC2) Initialize(context.Context) error { return nil }
func (d *driverNoECC2) GetDeviceCount() (int, error)     { return 1, nil }
func (d *driverNoECC2) GetDeviceInfo(int) (*drivers.DeviceInfo, error) {
	return &drivers.DeviceInfo{}, nil
}
func (d *driverNoECC2) GetDeviceStats(int) (*drivers.DeviceStats, error) {
	return &drivers.DeviceStats{
		Temperature: uint32(d.temp), MemoryUsed: d.mem, MemoryTotal: d.memTotal,
		GPUUtilization: d.util, SMClock: d.smClock, MemClock: d.memClock,
	}, nil
}
func (d *driverNoECC2) Shutdown(context.Context) error { return nil }
func (d *driverNoECC2) GetThrottlingState(int) (*drivers.ThrottlingState, error) {
	return &drivers.ThrottlingState{ClockSM: d.smClock, ClockMemory: d.memClock}, nil
}

type driverNoThermals struct {
	temp, mem, memTotal uint64
	util                uint32
}

// Implements DeviceDriver + DeviceECC ONLY (no DeviceThermals).
func (d *driverNoThermals) Initialize(context.Context) error { return nil }
func (d *driverNoThermals) GetDeviceCount() (int, error)     { return 1, nil }
func (d *driverNoThermals) GetDeviceInfo(int) (*drivers.DeviceInfo, error) {
	return &drivers.DeviceInfo{}, nil
}
func (d *driverNoThermals) GetDeviceStats(int) (*drivers.DeviceStats, error) {
	return &drivers.DeviceStats{
		Temperature: uint32(d.temp), MemoryUsed: d.mem, MemoryTotal: d.memTotal,
		GPUUtilization: d.util,
	}, nil
}
func (d *driverNoThermals) Shutdown(context.Context) error { return nil }
func (d *driverNoThermals) GetECCErrors(int) (*drivers.ECCStats, error) {
	return &drivers.ECCStats{}, nil
}

type driverCoreOnly struct {
	temp, mem, memTotal uint64
	util                uint32
}

// Implements DeviceDriver core ONLY (no DeviceThermals, no DeviceECC).
func (d *driverCoreOnly) Initialize(context.Context) error { return nil }
func (d *driverCoreOnly) GetDeviceCount() (int, error)     { return 1, nil }
func (d *driverCoreOnly) GetDeviceInfo(int) (*drivers.DeviceInfo, error) {
	return &drivers.DeviceInfo{}, nil
}
func (d *driverCoreOnly) GetDeviceStats(int) (*drivers.DeviceStats, error) {
	return &drivers.DeviceStats{
		Temperature: uint32(d.temp), MemoryUsed: d.mem, MemoryTotal: d.memTotal,
		GPUUtilization: d.util,
	}, nil
}
func (d *driverCoreOnly) Shutdown(context.Context) error { return nil }
