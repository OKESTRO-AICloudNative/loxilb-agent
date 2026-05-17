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

// =============================================================================
// Phase 9.1-05 Task 3 (TEST-04/TEST-05) — pure-algorithm coverage extension.
// =============================================================================
//
// Adds ≥6 new pure-algorithm test cases targeting CalculateHealthScoreFromMetrics
// + the individual scoring helpers (calculateTemperatureScore,
// calculateMemoryScore, calculateUtilizationScore, calculateThrottlingScore,
// calculateErrorScore, generateRoutingRecommendation).
//
// Coverage hot lanes:
//   - nil input (TestCalculateHealthScoreFromMetrics_NilInput)
//   - boundary inputs across each helper (table-driven)
//   - recommendation transitions across all 4 strings
//     (ROUTE_HERE, ROUTE_IF_NEEDED, AVOID, DO_NOT_ROUTE)
//
// Discipline: REUSE existing helpers (require.InDelta, table-driven pattern
// matching TestHealthScoreRenormNVIDIA at line 58-69). No new mock structs;
// the 4 driver doubles (driverAll / driverNoECC2 / driverNoThermals /
// driverCoreOnly) above are unchanged. Pure functions take primitive args
// so no fixtures needed beyond literal values.

// TestCalculateHealthScoreFromMetrics_NilInput exercises the nil-deviceStats
// guard at health_score.go:52. Per the documented contract, nil input MUST
// return Overall=0.0 + Recommendation="DO_NOT_ROUTE".
func TestCalculateHealthScoreFromMetrics_NilInput(t *testing.T) {
	hs := CalculateHealthScoreFromMetrics(nil, nil)
	require.NotNil(t, hs, "nil-input path MUST still return a non-nil HealthScore")
	require.Equal(t, 0.0, hs.Overall, "nil-input Overall MUST be exactly 0.0")
	require.Equal(t, "DO_NOT_ROUTE", hs.Recommendation,
		"nil-input Recommendation MUST be DO_NOT_ROUTE (hard-cut)")
}

// TestCalculateHealthScoreFromMetrics_TableCases exercises 6 distinct
// (input, expected-range, expected-recommendation) tuples through the
// full weighted-sum + recommendation pipeline. Score ranges are computed
// against the actual band-edge math in health_score.go, not the planner's
// hypothetical algorithm.
//
// Note: clocks at 0/0 trigger throttlingScore=0.0 (clocks<1000 → throttled),
// dragging Overall down by 0.15 vs the no-throttle case. The IsThrottling
// BOOL field on the input controls the hard-cut recommendation; the
// throttlingScore controls the weighted sum.
func TestCalculateHealthScoreFromMetrics_TableCases(t *testing.T) {
	type want struct {
		minOverall, maxOverall float64
		recommendation         string
	}
	cases := []struct {
		name string
		in   *GPUMetrics
		w    want
	}{
		// healthy idle: temp=40, mem=4%, util=5%, clocks=0 (throttle=0),
		// errors=0 → 1.0*0.25 + 1.0*0.30 + 1.0*0.20 + 0.0*0.15 + 1.0*0.10 = 0.85
		// → ROUTE_HERE (≥0.7).
		{
			name: "healthy_idle",
			in: &GPUMetrics{
				Temperature: 40, GPUUtilization: 5,
				MemoryUsed: 1 << 30, MemoryTotal: 24 << 30,
				ECCErrors: 0,
			},
			w: want{0.84, 0.86, "ROUTE_HERE"},
		},
		// thermal_throttle: IsThrottling=true forces DO_NOT_ROUTE
		// regardless of Overall (hard-cut at generateRoutingRecommendation:338).
		{
			name: "thermal_throttle_hard_cut",
			in: &GPUMetrics{
				Temperature: 85, IsThrottling: true,
				MemoryUsed: 16 << 30, MemoryTotal: 24 << 30,
			},
			w: want{0.0, 1.0, "DO_NOT_ROUTE"},
		},
		// memory_pressure: 23/24 = 95.8% > 95% → memScore=0.0.
		// Temperature=60 → 1.0; util=0 → 1.0; clocks=0 → throttle=0.0;
		// errors=0 → 1.0. Overall = 0.25 + 0 + 0.20 + 0 + 0.10 = 0.55.
		// 0.4 ≤ 0.55 < 0.7 → ROUTE_IF_NEEDED.
		{
			name: "memory_pressure",
			in: &GPUMetrics{
				Temperature: 60, GPUUtilization: 0,
				MemoryUsed: 23 << 30, MemoryTotal: 24 << 30,
			},
			w: want{0.54, 0.56, "ROUTE_IF_NEEDED"},
		},
		// degraded_compound: temp=85 (in warning..critical band → ~0.5),
		// mem=14/24 = 58% (in lowUtil..mediumUtil → linearly between 0.8 and 1.0,
		// at 0.58 → 1.0 - 0.2 * (0.58-0.5)/(0.7-0.5) = 1.0 - 0.08 = 0.92),
		// util=70% (mediumUtil..highUtil → 0.8 - 0.3*(0.7-0.6)/(0.8-0.6) = 0.65),
		// clocks=0 → throttle=0, errors=15 (lowErrors..mediumErrors → 0.9 -
		// 0.3*(15-10)/(50-10) = 0.8625).
		// Overall = 0.5*0.25 + 0.92*0.30 + 0.65*0.20 + 0*0.15 + 0.8625*0.10
		//         = 0.125 + 0.276 + 0.130 + 0 + 0.08625 ≈ 0.617 → ROUTE_IF_NEEDED.
		{
			name: "degraded_compound",
			in: &GPUMetrics{
				Temperature: 85, GPUUtilization: 70,
				MemoryUsed: 14 << 30, MemoryTotal: 24 << 30,
				ECCErrors: 15,
			},
			w: want{0.55, 0.68, "ROUTE_IF_NEEDED"},
		},
		// avoid_band: temp=92 (critical..shutdown band → 0.3 - 0.2*(92-90)/5 = 0.22),
		// mem=22/24=91.7% (highUtil..criticalUtil → 0.5 - 0.4*(0.917-0.85)/0.1 = 0.232),
		// util=90% (highUtil..criticalUtil → 0.5 - 0.4*(0.9-0.8)/(0.95-0.8) = 0.233),
		// clocks=0 → throttle=0, errors=100 (mediumErrors..highErrors → 0.6 -
		// 0.4*(100-50)/(200-50) = 0.467).
		// Overall = 0.22*0.25 + 0.232*0.30 + 0.233*0.20 + 0 + 0.467*0.10
		//         = 0.055 + 0.0696 + 0.0466 + 0 + 0.0467 ≈ 0.218 → AVOID.
		{
			name: "avoid_band",
			in: &GPUMetrics{
				Temperature: 92, GPUUtilization: 90,
				MemoryUsed: 22 << 30, MemoryTotal: 24 << 30,
				ECCErrors: 100,
			},
			w: want{0.18, 0.30, "AVOID"},
		},
		// memory_total_zero: triggers calculateMemoryScore divide-by-zero
		// guard at health_score.go:229 (returns 0.0 when memoryTotal==0).
		// Temperature=50→1.0; util=0→1.0; clocks=0→throttle=0; errors=0→1.0.
		// Overall = 1.0*0.25 + 0.0*0.30 + 1.0*0.20 + 0 + 1.0*0.10 = 0.55.
		// 0.4 ≤ 0.55 < 0.7 → ROUTE_IF_NEEDED.
		{
			name: "memory_total_zero_guard",
			in: &GPUMetrics{
				Temperature: 50, GPUUtilization: 0,
				MemoryUsed: 1 << 30, MemoryTotal: 0,
			},
			w: want{0.54, 0.56, "ROUTE_IF_NEEDED"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := CalculateHealthScoreFromMetrics(tc.in, nil)
			require.NotNil(t, got, "non-nil input MUST return a non-nil HealthScore")
			require.GreaterOrEqual(t, got.Overall, tc.w.minOverall,
				"Overall %f below expected min %f", got.Overall, tc.w.minOverall)
			require.LessOrEqual(t, got.Overall, tc.w.maxOverall,
				"Overall %f above expected max %f", got.Overall, tc.w.maxOverall)
			require.Equal(t, tc.w.recommendation, got.Recommendation,
				"Recommendation MUST match expected for Overall=%f", got.Overall)
		})
	}
}

// TestCalculateTemperatureScore_TableCases pins the piecewise temperature
// score function across all 5 bands (≤60 / 60..80 / 80..90 / 90..95 / >95).
// Asserts monotonic decrease across the bands.
func TestCalculateTemperatureScore_TableCases(t *testing.T) {
	cases := []struct {
		name string
		temp uint32
		want float64
	}{
		{"freezing_optimal", 0, 1.0},
		{"optimal_boundary", 60, 1.0},
		{"warning_midpoint", 70, 1.0 - 0.3*0.5}, // 0.85
		{"warning_boundary", 80, 0.7},
		{"critical_midpoint", 85, 0.7 - 0.4*0.5}, // 0.5
		{"critical_boundary", 90, 0.3},
		{"shutdown_midpoint", 92, 0.3 - 0.2*(2.0/5.0)}, // 0.22
		{"shutdown_boundary", 95, 0.1},
		{"dangerous", 100, 0.0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := calculateTemperatureScore(tc.temp)
			require.InDelta(t, tc.want, got, 1e-9,
				"calculateTemperatureScore(%d) = %f; want %f", tc.temp, got, tc.want)
		})
	}

	// Monotonicity guard: score MUST be non-increasing across the table.
	temps := []uint32{0, 30, 60, 70, 80, 85, 90, 92, 95, 100}
	prev := calculateTemperatureScore(temps[0])
	for _, temp := range temps[1:] {
		cur := calculateTemperatureScore(temp)
		require.LessOrEqual(t, cur, prev,
			"temperature score MUST be non-increasing: temp=%d cur=%f prev=%f", temp, cur, prev)
		prev = cur
	}
}

// TestCalculateMemoryScore_BoundaryCases pins the piecewise memory score
// function including the (memoryTotal == 0) divide-by-zero guard. Uses
// integer ratios (e.g. used=60, total=100) so the floating-point
// utilizationRatio lands exactly on the band-edge math without bit-fiddling.
func TestCalculateMemoryScore_BoundaryCases(t *testing.T) {
	cases := []struct {
		name        string
		used, total uint64
		want        float64
	}{
		{"zero_total_guard", 1 << 30, 0, 0.0},
		{"empty_used", 0, 100, 1.0},
		{"low_band_50pct_boundary", 50, 100, 1.0},
		{"medium_band_midpoint_60pct", 60, 100, 1.0 - 0.2*(0.6-0.5)/(0.7-0.5)},      // 0.9
		{"medium_band_boundary_70pct", 70, 100, 0.8},                                 // = 1.0 - 0.2 at the band edge
		{"high_band_75pct", 75, 100, 0.8 - 0.3*(0.75-0.7)/(0.85-0.7)},                // 0.7
		{"high_band_boundary_85pct", 85, 100, 0.5},                                   // = 0.8 - 0.3 at the band edge
		{"critical_band_90pct", 90, 100, 0.5 - 0.4*(0.9-0.85)/(0.95-0.85)},           // 0.3
		{"critical_band_boundary_95pct", 95, 100, 0.1},                               // = 0.5 - 0.4 at the band edge
		{"above_critical_100pct", 100, 100, 0.0},                                     // > 95% → 0.0
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := calculateMemoryScore(tc.used, tc.total)
			require.InDelta(t, tc.want, got, 1e-9,
				"calculateMemoryScore(%d, %d) = %f; want %f", tc.used, tc.total, got, tc.want)
		})
	}
}

// TestCalculateUtilizationScore_TableCases pins the piecewise utilization
// score function across all 5 bands.
func TestCalculateUtilizationScore_TableCases(t *testing.T) {
	cases := []struct {
		name string
		util uint32
		want float64
	}{
		{"idle", 0, 1.0},
		{"low_boundary", 30, 1.0},
		{"medium_band_midpoint", 45, 1.0 - 0.2*(0.45-0.3)/(0.6-0.3)},
		{"medium_boundary", 60, 0.8},
		{"high_midpoint", 70, 0.8 - 0.3*(0.7-0.6)/(0.8-0.6)},
		{"high_boundary", 80, 0.5},
		{"critical_midpoint", 87, 0.5 - 0.4*(0.87-0.8)/(0.95-0.8)},
		{"critical_boundary", 95, 0.1},
		{"overloaded", 100, 0.0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := calculateUtilizationScore(tc.util)
			require.InDelta(t, tc.want, got, 1e-9,
				"calculateUtilizationScore(%d) = %f; want %f", tc.util, got, tc.want)
		})
	}
}

// TestCalculateThrottlingScore_TableCases pins the binary throttling-detection
// logic: any of {powerState>2, clockSM<1000, clockMem<1000} ⇒ 0.0, else 1.0.
func TestCalculateThrottlingScore_TableCases(t *testing.T) {
	cases := []struct {
		name                          string
		powerState, clockSM, clockMem uint32
		want                          float64
	}{
		{"no_throttle", 0, 1500, 6000, 1.0},
		{"power_state_throttle", 3, 1500, 6000, 0.0},
		{"power_state_boundary_ok", 2, 1500, 6000, 1.0},
		{"sm_clock_throttle", 0, 999, 6000, 0.0},
		{"sm_clock_boundary_ok", 0, 1000, 6000, 1.0},
		{"mem_clock_throttle", 0, 1500, 999, 0.0},
		{"mem_clock_boundary_ok", 0, 1500, 1000, 1.0},
		{"all_zero_throttle", 0, 0, 0, 0.0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := calculateThrottlingScore(tc.powerState, tc.clockSM, tc.clockMem)
			require.InDelta(t, tc.want, got, 1e-9)
		})
	}
}

// TestCalculateErrorScore_NonzeroECC pins the piecewise ECC-error score
// function across all 5 bands (0 / ≤10 / ≤50 / ≤200 / >200).
func TestCalculateErrorScore_NonzeroECC(t *testing.T) {
	cases := []struct {
		name   string
		errors uint64
		want   float64
	}{
		{"no_errors", 0, 1.0},
		{"low_midpoint", 5, 1.0 - 0.1*(5.0/10.0)}, // 0.95
		{"low_boundary", 10, 0.9},
		{"medium_midpoint", 30, 0.9 - 0.3*(30.0-10.0)/(50.0-10.0)}, // 0.75
		{"medium_boundary", 50, 0.6},
		{"high_midpoint", 125, 0.6 - 0.4*(125.0-50.0)/(200.0-50.0)}, // 0.4
		{"high_boundary", 200, 0.2},
		{"saturated", 1000, 0.1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := calculateErrorScore(tc.errors)
			require.InDelta(t, tc.want, got, 1e-9,
				"calculateErrorScore(%d) = %f; want %f", tc.errors, got, tc.want)
		})
	}
}

// TestRecommendationTransitions covers each of the 4 routing recommendation
// strings (ROUTE_HERE, ROUTE_IF_NEEDED, AVOID, DO_NOT_ROUTE) at well-defined
// score boundaries. Locks the score→string mapping in
// generateRoutingRecommendation against accidental regression.
func TestRecommendationTransitions(t *testing.T) {
	cases := []struct {
		name        string
		score       float64
		throttling  bool
		want        string
	}{
		{"hard_cut_by_throttling", 0.99, true, "DO_NOT_ROUTE"},
		{"hard_cut_zero_throttle_too", 0.0, true, "DO_NOT_ROUTE"},
		{"route_here_top", 1.0, false, "ROUTE_HERE"},
		{"route_here_threshold", 0.7, false, "ROUTE_HERE"},
		{"route_if_needed_just_below_route_here", 0.69, false, "ROUTE_IF_NEEDED"},
		{"route_if_needed_threshold", 0.4, false, "ROUTE_IF_NEEDED"},
		{"avoid_just_below_route_if_needed", 0.39, false, "AVOID"},
		{"avoid_threshold", 0.2, false, "AVOID"},
		{"do_not_route_just_below_avoid", 0.19, false, "DO_NOT_ROUTE"},
		{"do_not_route_zero", 0.0, false, "DO_NOT_ROUTE"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := generateRoutingRecommendation(tc.score, tc.throttling)
			require.Equal(t, tc.want, got,
				"generateRoutingRecommendation(%f, %t) = %q; want %q", tc.score, tc.throttling, got, tc.want)
		})
	}
}
