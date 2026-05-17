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

// Plan 9.1-07 iter#6 — per-file targeted export coverage closure attempt for
// pkg/gpumon/monitor.go. Targets every uncovered accessor and lifecycle
// helper that does NOT require constructing a real Prometheus exporter (the
// constructor uses prometheus.DefaultRegisterer.MustRegister which would
// panic on second use across test binaries).
//
// Symbols targeted:
//   - IsReady / ReadyFlag                      (0% → 100%)
//   - SetShuttingDown / ShuttingDownFlag       (0% → 100%)
//   - SetMetricsInterval                       (0% → 100% with ticker swap)
//   - SetNVMLPollingInterval                   (0% → 100% via registry assert path)
//   - collectDeviceStats nil-registry path     (extends multidriver coverage)
//   - collectDeviceStats GetDeviceCount-error  (extends multidriver coverage)
//   - collectDeviceStats DeviceThermals/ECC    (assertions exercised)
//   - driverStatsToGPUMetrics nil-info / nil-throttle / nil-ecc paths
//   - GetProcessMetrics nil-state + populated  (defensive-copy contract)
//   - GetGPUMetrics nil-state + populated      (mirrors GetProcessMetrics)
//
// All tests run on Darwin + Linux because monitor.go has no build-tag
// restriction. Tests use the shared fakeDriverA/fakeDriverB types from
// collect_multidriver_test.go where appropriate; iter#6 declares additional
// fakes only when sub-interface (DeviceThermals/DeviceECC/DeviceProcessMetrics)
// coverage is required.

package gpumon

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/drivers"
)

// ─────────────────────────────────────────────────────────────────────────────
// Iter#6-E1: Readiness flags (monitor.go:490-505)
// ─────────────────────────────────────────────────────────────────────────────

// TestGPUMonitor_IsReady_ZeroValueFalse — fresh monitor must report not-ready.
func TestGPUMonitor_IsReady_ZeroValueFalse(t *testing.T) {
	g := &GPUMonitor{}
	assert.False(t, g.IsReady(),
		"zero-value monitor must report IsReady=false (atomic.Bool zero default)")
}

// TestGPUMonitor_IsReady_AfterReadyFlagStore — setting the atomic via the
// pointer accessor must flip IsReady() to true.
func TestGPUMonitor_IsReady_AfterReadyFlagStore(t *testing.T) {
	g := &GPUMonitor{}
	flag := g.ReadyFlag()
	require.NotNil(t, flag, "ReadyFlag() must return a non-nil pointer")

	flag.Store(true)
	assert.True(t, g.IsReady(),
		"IsReady() must reflect external Store(true) on the ReadyFlag pointer")

	flag.Store(false)
	assert.False(t, g.IsReady(),
		"IsReady() must reflect external Store(false) on the ReadyFlag pointer")
}

// TestGPUMonitor_ReadyFlag_IsStableAcrossCalls — repeated ReadyFlag() calls
// must return the SAME pointer (no copy).
func TestGPUMonitor_ReadyFlag_IsStableAcrossCalls(t *testing.T) {
	g := &GPUMonitor{}
	p1 := g.ReadyFlag()
	p2 := g.ReadyFlag()
	assert.Same(t, p1, p2,
		"ReadyFlag must return the same pointer across calls (no defensive copy)")
}

// TestGPUMonitor_SetShuttingDown_StoresPointer — the pointer is wired in and
// later retrieved via ShuttingDownFlag().
func TestGPUMonitor_SetShuttingDown_StoresPointer(t *testing.T) {
	g := &GPUMonitor{}
	assert.Nil(t, g.ShuttingDownFlag(),
		"zero-value monitor must report nil ShuttingDownFlag")

	var sd atomic.Bool
	g.SetShuttingDown(&sd)
	assert.Same(t, &sd, g.ShuttingDownFlag(),
		"SetShuttingDown must store the pointer; ShuttingDownFlag must return it")

	// Mutate through the wired pointer; the test does NOT assert any monitor-
	// internal observation because monitor.go does not read shuttingDown
	// internally — the pointer is exposed to /readyz only.
	sd.Store(true)
	assert.True(t, g.ShuttingDownFlag().Load(),
		"the wired pointer must reflect the test-side mutation")
}

// TestGPUMonitor_SetShuttingDown_NilClearsWiring — passing nil clears the
// wiring (no panic).
func TestGPUMonitor_SetShuttingDown_NilClearsWiring(t *testing.T) {
	g := &GPUMonitor{}
	var sd atomic.Bool
	g.SetShuttingDown(&sd)
	g.SetShuttingDown(nil)
	assert.Nil(t, g.ShuttingDownFlag(),
		"SetShuttingDown(nil) must clear the wiring")
}

// ─────────────────────────────────────────────────────────────────────────────
// Iter#6-E2: SetMetricsInterval (monitor.go:481-485)
// ─────────────────────────────────────────────────────────────────────────────

// TestGPUMonitor_SetMetricsInterval_NoTickerIsNoOp — when monitorLoop has
// not run, metricsTicker is nil; SetMetricsInterval must be a no-op (no
// panic).
func TestGPUMonitor_SetMetricsInterval_NoTickerIsNoOp(t *testing.T) {
	g := &GPUMonitor{}
	require.NotPanics(t, func() {
		g.SetMetricsInterval(1 * time.Second)
	}, "SetMetricsInterval with nil metricsTicker must be a no-op (no panic)")
}

// TestGPUMonitor_SetMetricsInterval_WithTickerResets — when the ticker is
// pre-seeded (simulating post-monitorLoop state), SetMetricsInterval calls
// Reset(d). The test verifies no panic; the actual Reset semantics are an
// internal time.Ticker concern.
func TestGPUMonitor_SetMetricsInterval_WithTickerResets(t *testing.T) {
	g := &GPUMonitor{
		metricsTicker: time.NewTicker(1 * time.Second),
	}
	t.Cleanup(g.metricsTicker.Stop)

	require.NotPanics(t, func() {
		g.SetMetricsInterval(500 * time.Millisecond)
	}, "SetMetricsInterval with a live ticker must call Reset cleanly")
}

// ─────────────────────────────────────────────────────────────────────────────
// Iter#6-E3: SetNVMLPollingInterval (monitor.go:514-525)
// ─────────────────────────────────────────────────────────────────────────────

// fakeNVMLTuner satisfies the local nvmlPollingTuner interface AND
// drivers.DeviceDriver, so it can be registered in a drivers.Registry and
// then type-asserted by SetNVMLPollingInterval.
type fakeNVMLTuner struct {
	pollInterval time.Duration
	setCalls     int
}

func (f *fakeNVMLTuner) Initialize(context.Context) error { return nil }
func (f *fakeNVMLTuner) GetDeviceCount() (int, error)     { return 0, nil }
func (f *fakeNVMLTuner) GetDeviceInfo(int) (*drivers.DeviceInfo, error) {
	return &drivers.DeviceInfo{}, nil
}
func (f *fakeNVMLTuner) GetDeviceStats(int) (*drivers.DeviceStats, error) {
	return &drivers.DeviceStats{}, nil
}
func (f *fakeNVMLTuner) Shutdown(context.Context) error { return nil }
func (f *fakeNVMLTuner) SetPollingInterval(d time.Duration) {
	f.pollInterval = d
	f.setCalls++
}

// TestGPUMonitor_SetNVMLPollingInterval_NilRegistryIsNoOp — line 515-517: if
// driversReg is nil, the function is a clean no-op.
func TestGPUMonitor_SetNVMLPollingInterval_NilRegistryIsNoOp(t *testing.T) {
	g := &GPUMonitor{}
	require.NotPanics(t, func() {
		g.SetNVMLPollingInterval(1 * time.Second)
	}, "SetNVMLPollingInterval with nil driversReg must not panic")
}

// TestGPUMonitor_SetNVMLPollingInterval_AbsentDriverIsNoOp — line 518-520:
// when driversReg.Get("nvidia") returns not-found, the function is a no-op.
func TestGPUMonitor_SetNVMLPollingInterval_AbsentDriverIsNoOp(t *testing.T) {
	g := &GPUMonitor{}
	g.UseDriversRegistry(drivers.NewRegistry()) // empty registry; "nvidia" absent
	require.NotPanics(t, func() {
		g.SetNVMLPollingInterval(2 * time.Second)
	}, "SetNVMLPollingInterval with no nvidia driver must not panic")
}

// TestGPUMonitor_SetNVMLPollingInterval_DriverWithoutTunerCapabilityNoOp —
// line 521-524: when the registered driver does NOT satisfy nvmlPollingTuner,
// the type-assertion fails and the function is a no-op.
func TestGPUMonitor_SetNVMLPollingInterval_DriverWithoutCapabilityNoOp(t *testing.T) {
	reg := drivers.NewRegistry()
	require.NoError(t, reg.Register("nvidia", &fakeDriverA{count: 1})) // no SetPollingInterval method

	g := &GPUMonitor{}
	g.UseDriversRegistry(reg)
	require.NotPanics(t, func() {
		g.SetNVMLPollingInterval(3 * time.Second)
	}, "SetNVMLPollingInterval must no-op when driver lacks nvmlPollingTuner capability")
}

// TestGPUMonitor_SetNVMLPollingInterval_HappyPath — when the registered
// driver satisfies nvmlPollingTuner, SetPollingInterval is called with the
// provided duration.
func TestGPUMonitor_SetNVMLPollingInterval_HappyPath(t *testing.T) {
	tuner := &fakeNVMLTuner{}
	reg := drivers.NewRegistry()
	require.NoError(t, reg.Register("nvidia", tuner))

	g := &GPUMonitor{}
	g.UseDriversRegistry(reg)

	g.SetNVMLPollingInterval(750 * time.Millisecond)
	assert.Equal(t, 1, tuner.setCalls,
		"SetPollingInterval must have been called exactly once")
	assert.Equal(t, 750*time.Millisecond, tuner.pollInterval,
		"SetPollingInterval must receive the duration passed to SetNVMLPollingInterval")
}

// ─────────────────────────────────────────────────────────────────────────────
// Iter#6-E4: driverStatsToGPUMetrics adapter (monitor.go:534-558) — nil
// sub-interface argument paths.
// ─────────────────────────────────────────────────────────────────────────────

// TestDriverStatsToGPUMetrics_BasicMapping — non-nil DeviceStats with all
// fields populated produces a GPUMetrics with byte-identical mapping.
func TestDriverStatsToGPUMetrics_BasicMapping(t *testing.T) {
	ds := &drivers.DeviceStats{
		Temperature:       75,
		PowerUsage:        200_000,
		MemoryUsed:        8 << 30,
		MemoryTotal:       24 << 30,
		MemoryFree:        16 << 30,
		GPUUtilization:    80,
		MemoryUtilization: 50,
		SMClock:           1500,
		MemClock:          5000,
	}
	got := driverStatsToGPUMetrics(7, ds, nil, nil, nil)
	require.NotNil(t, got)
	assert.Equal(t, 7, got.DeviceID, "DeviceID must equal the passed idx")
	assert.Equal(t, int32(75), got.Temperature)
	assert.Equal(t, uint32(200_000), got.PowerUsage)
	assert.Equal(t, uint64(8<<30), got.MemoryUsed)
	assert.Equal(t, uint64(24<<30), got.MemoryTotal)
	assert.Equal(t, uint64(16<<30), got.MemoryFree)
	assert.Equal(t, uint32(80), got.GPUUtilization)
	assert.Equal(t, uint32(50), got.MemoryUtilization)
	assert.Equal(t, uint32(1500), got.ClockSM)
	assert.Equal(t, uint32(5000), got.ClockMemory)
	assert.False(t, got.LastUpdate.IsZero(),
		"LastUpdate must be set to time.Now() within the adapter")

	// Nil info, throttle, ecc → leave defaults.
	assert.Empty(t, got.DeviceName, "DeviceName must remain empty when info is nil")
	assert.False(t, got.IsThrottling, "IsThrottling must remain false when throttle is nil")
	assert.Equal(t, uint64(0), got.ECCErrors, "ECCErrors must remain 0 when ecc is nil")
}

// TestDriverStatsToGPUMetrics_WithDeviceInfo — line 548-550: info.Name flows
// into DeviceName.
func TestDriverStatsToGPUMetrics_WithDeviceInfo(t *testing.T) {
	ds := &drivers.DeviceStats{}
	info := &drivers.DeviceInfo{Name: "Test-GPU-Iter6"}
	got := driverStatsToGPUMetrics(0, ds, info, nil, nil)
	require.NotNil(t, got)
	assert.Equal(t, "Test-GPU-Iter6", got.DeviceName,
		"DeviceInfo.Name must propagate to GPUMetrics.DeviceName")
}

// TestDriverStatsToGPUMetrics_WithThrottling — line 551-553: t.IsThrottling
// flows into GPUMetrics.IsThrottling.
func TestDriverStatsToGPUMetrics_WithThrottling(t *testing.T) {
	ds := &drivers.DeviceStats{}
	throttle := &drivers.ThrottlingState{IsThrottling: true}
	got := driverStatsToGPUMetrics(0, ds, nil, throttle, nil)
	require.NotNil(t, got)
	assert.True(t, got.IsThrottling,
		"ThrottlingState.IsThrottling must propagate to GPUMetrics.IsThrottling")
}

// TestDriverStatsToGPUMetrics_WithECC — line 554-556: ecc errors are summed.
func TestDriverStatsToGPUMetrics_WithECC(t *testing.T) {
	ds := &drivers.DeviceStats{}
	ecc := &drivers.ECCStats{
		CorrectedErrors:   100,
		UncorrectedErrors: 3,
	}
	got := driverStatsToGPUMetrics(0, ds, nil, nil, ecc)
	require.NotNil(t, got)
	assert.Equal(t, uint64(103), got.ECCErrors,
		"ECCErrors must be the sum of corrected + uncorrected (monitor.go:555)")
}

// TestDriverStatsToGPUMetrics_AllSubInterfacesPopulated — full happy path.
func TestDriverStatsToGPUMetrics_AllSubInterfacesPopulated(t *testing.T) {
	ds := &drivers.DeviceStats{Temperature: 60}
	info := &drivers.DeviceInfo{Name: "Full"}
	throttle := &drivers.ThrottlingState{IsThrottling: false}
	ecc := &drivers.ECCStats{CorrectedErrors: 0, UncorrectedErrors: 0}
	got := driverStatsToGPUMetrics(42, ds, info, throttle, ecc)
	require.NotNil(t, got)
	assert.Equal(t, 42, got.DeviceID)
	assert.Equal(t, "Full", got.DeviceName)
	assert.False(t, got.IsThrottling)
	assert.Equal(t, uint64(0), got.ECCErrors)
}

// ─────────────────────────────────────────────────────────────────────────────
// Iter#6-E5: collectDeviceStats nil-registry + GetDeviceCount-error paths.
// ─────────────────────────────────────────────────────────────────────────────

// TestCollectDeviceStats_NilRegistry — line 577-579: nil driversReg returns
// an empty (non-nil) map.
func TestCollectDeviceStats_NilRegistry(t *testing.T) {
	g := &GPUMonitor{}
	out := g.collectDeviceStats()
	require.NotNil(t, out, "must return non-nil map even when registry is nil")
	assert.Empty(t, out, "nil registry → zero device entries")
}

// fakeDriverGetDeviceCountError is a DeviceDriver whose GetDeviceCount
// fails — exercises the slog.Warn + continue branch at monitor.go:593-595.
type fakeDriverGetDeviceCountError struct{}

func (f *fakeDriverGetDeviceCountError) Initialize(context.Context) error { return nil }
func (f *fakeDriverGetDeviceCountError) GetDeviceCount() (int, error) {
	return 0, errors.New("simulated GetDeviceCount failure")
}
func (f *fakeDriverGetDeviceCountError) GetDeviceInfo(int) (*drivers.DeviceInfo, error) {
	return nil, nil
}
func (f *fakeDriverGetDeviceCountError) GetDeviceStats(int) (*drivers.DeviceStats, error) {
	return nil, nil
}
func (f *fakeDriverGetDeviceCountError) Shutdown(context.Context) error { return nil }

// TestCollectDeviceStats_GetDeviceCountErrorIsSkipped — when a driver's
// GetDeviceCount errors, that driver contributes 0 entries; other drivers
// still report their devices.
func TestCollectDeviceStats_GetDeviceCountErrorIsSkipped(t *testing.T) {
	reg := drivers.NewRegistry()
	require.NoError(t, reg.Register("bad", &fakeDriverGetDeviceCountError{}))
	require.NoError(t, reg.Register("good", &fakeDriverA{count: 2}))

	g := &GPUMonitor{}
	g.UseDriversRegistry(reg)

	out := g.collectDeviceStats()
	require.Len(t, out, 2,
		"only the good driver's 2 devices must appear; bad driver's count-error path must skip cleanly")
}

// fakeDriverGetDeviceStatsError is a DeviceDriver with non-zero count whose
// GetDeviceStats fails per-device — exercises the continue branch at
// monitor.go:601-602.
type fakeDriverGetDeviceStatsError struct{ count int }

func (f *fakeDriverGetDeviceStatsError) Initialize(context.Context) error { return nil }
func (f *fakeDriverGetDeviceStatsError) GetDeviceCount() (int, error)     { return f.count, nil }
func (f *fakeDriverGetDeviceStatsError) GetDeviceInfo(int) (*drivers.DeviceInfo, error) {
	return nil, nil
}
func (f *fakeDriverGetDeviceStatsError) GetDeviceStats(int) (*drivers.DeviceStats, error) {
	return nil, errors.New("simulated GetDeviceStats failure")
}
func (f *fakeDriverGetDeviceStatsError) Shutdown(context.Context) error { return nil }

// TestCollectDeviceStats_GetDeviceStatsErrorPerDevice — when GetDeviceStats
// fails per-device, that device is skipped and globalIdx does NOT advance
// (no map entry).
func TestCollectDeviceStats_GetDeviceStatsErrorPerDevice(t *testing.T) {
	reg := drivers.NewRegistry()
	require.NoError(t, reg.Register("flaky", &fakeDriverGetDeviceStatsError{count: 3}))

	g := &GPUMonitor{}
	g.UseDriversRegistry(reg)

	out := g.collectDeviceStats()
	assert.Empty(t, out,
		"GetDeviceStats-failing driver must contribute zero entries (continue branch)")
}

// fakeDriverWithThermalsECC implements DeviceThermals + DeviceECC. The
// collectDeviceStats inner loop's type assertions at monitor.go:597-598 +
// 605-611 are then exercised against a known-shape return.
type fakeDriverWithThermalsECC struct{ count int }

func (f *fakeDriverWithThermalsECC) Initialize(context.Context) error { return nil }
func (f *fakeDriverWithThermalsECC) GetDeviceCount() (int, error)     { return f.count, nil }
func (f *fakeDriverWithThermalsECC) GetDeviceInfo(int) (*drivers.DeviceInfo, error) {
	return &drivers.DeviceInfo{Name: "WithExtras"}, nil
}
func (f *fakeDriverWithThermalsECC) GetDeviceStats(int) (*drivers.DeviceStats, error) {
	return &drivers.DeviceStats{Temperature: 80}, nil
}
func (f *fakeDriverWithThermalsECC) Shutdown(context.Context) error { return nil }
func (f *fakeDriverWithThermalsECC) GetThrottlingState(int) (*drivers.ThrottlingState, error) {
	return &drivers.ThrottlingState{IsThrottling: true}, nil
}
func (f *fakeDriverWithThermalsECC) GetECCErrors(int) (*drivers.ECCStats, error) {
	return &drivers.ECCStats{CorrectedErrors: 5}, nil
}

// TestCollectDeviceStats_WithThermalsECCSubInterfaces — exercises both
// optional sub-interface assertions; resulting GPUMetrics must reflect
// throttling+ECC.
func TestCollectDeviceStats_WithThermalsECCSubInterfaces(t *testing.T) {
	reg := drivers.NewRegistry()
	require.NoError(t, reg.Register("extras", &fakeDriverWithThermalsECC{count: 1}))

	g := &GPUMonitor{}
	g.UseDriversRegistry(reg)

	out := g.collectDeviceStats()
	require.Len(t, out, 1)

	dev, ok := out[0]
	require.True(t, ok, "globalIdx 0 must be populated")
	require.NotNil(t, dev)
	assert.Equal(t, "WithExtras", dev.DeviceName)
	assert.Equal(t, int32(80), dev.Temperature)
	assert.True(t, dev.IsThrottling,
		"DeviceThermals.GetThrottlingState assertion path must populate IsThrottling")
	assert.Equal(t, uint64(5), dev.ECCErrors,
		"DeviceECC.GetECCErrors assertion path must populate ECCErrors")
}

// ─────────────────────────────────────────────────────────────────────────────
// Iter#6-E6: GetProcessMetrics / GetGPUMetrics accessor + defensive-copy
// (monitor.go:840-875).
// ─────────────────────────────────────────────────────────────────────────────

// TestGetProcessMetrics_NilLastIsEmpty — when lastProcessMetrics is nil, the
// accessor returns an empty (non-nil) map.
func TestGetProcessMetrics_NilLastIsEmpty(t *testing.T) {
	g := &GPUMonitor{}
	out := g.GetProcessMetrics()
	require.NotNil(t, out, "must return non-nil map even when state is nil")
	assert.Empty(t, out, "zero state → zero entries")
}

// TestGetProcessMetrics_DefensiveCopy — assign a known state, fetch via
// accessor, mutate the returned map. Internal state must be unchanged.
func TestGetProcessMetrics_DefensiveCopy(t *testing.T) {
	g := &GPUMonitor{
		lastProcessMetrics: map[uint32]*ProcessMetrics{
			42: {PID: 42, GPUMemoryAllocated: 1024, KernelLaunches: 10},
		},
	}

	out := g.GetProcessMetrics()
	require.Len(t, out, 1)
	require.Contains(t, out, uint32(42))
	assert.Equal(t, uint64(1024), out[42].GPUMemoryAllocated)

	// Mutate the returned map.
	delete(out, 42)
	out[99] = &ProcessMetrics{PID: 99}

	// Internal state must remain intact.
	assert.Contains(t, g.lastProcessMetrics, uint32(42),
		"deleting from result must not affect internal state")
	assert.NotContains(t, g.lastProcessMetrics, uint32(99),
		"adding to result must not affect internal state")

	// Fetch again — must still match original.
	out2 := g.GetProcessMetrics()
	require.Contains(t, out2, uint32(42))
	assert.Equal(t, uint64(1024), out2[42].GPUMemoryAllocated)

	// Mutating the per-pid struct in the returned map must not bleed through
	// (the returned struct is a copy, not the same pointer).
	out2[42].GPUMemoryAllocated = 999_999
	assert.Equal(t, uint64(1024), g.lastProcessMetrics[42].GPUMemoryAllocated,
		"per-pid struct copies must be defensive (monitor.go:870)")
}

// TestGetGPUMetrics_NilLastIsEmpty — symmetric to GetProcessMetrics.
func TestGetGPUMetrics_NilLastIsEmpty(t *testing.T) {
	g := &GPUMonitor{}
	out := g.GetGPUMetrics()
	require.NotNil(t, out)
	assert.Empty(t, out)
}

// TestGetGPUMetrics_DefensiveCopy — mirrors TestGetProcessMetrics_DefensiveCopy.
func TestGetGPUMetrics_DefensiveCopy(t *testing.T) {
	g := &GPUMonitor{
		lastGPUMetrics: map[int]*GPUMetrics{
			0: {DeviceID: 0, DeviceName: "GPU-0", MemoryTotal: 24 << 30, MemoryUsed: 8 << 30},
		},
	}

	out := g.GetGPUMetrics()
	require.Len(t, out, 1)
	require.Contains(t, out, 0)

	// Mutate returned struct copy.
	out[0].MemoryUsed = 999_999_999
	assert.Equal(t, uint64(8<<30), g.lastGPUMetrics[0].MemoryUsed,
		"per-device struct copies must be defensive (monitor.go:851)")
}

// ─────────────────────────────────────────────────────────────────────────────
// Iter#6-E7: GetExporter on a real prometheusExporterImpl — exercises the
// type-assertion success path. We construct the impl directly (NOT via the
// constructor which would touch DefaultRegisterer) — only the struct
// identity matters for the type assertion.
// ─────────────────────────────────────────────────────────────────────────────

// TestGetExporter_RealImplReturnsValue — when monitor.exporter is the
// concrete *prometheusExporterImpl, GetExporter returns it (the success
// branch of the type assertion at monitor.go:191-194).
func TestGetExporter_RealImplReturnsValue(t *testing.T) {
	impl := &prometheusExporterImpl{} // zero-value impl; identity matters
	g := &GPUMonitor{exporter: impl}

	got := g.GetExporter()
	require.NotNil(t, got, "GetExporter must return non-nil when exporter is *prometheusExporterImpl")
	assert.Same(t, impl, got,
		"GetExporter must return the SAME pointer (no copy)")
}
