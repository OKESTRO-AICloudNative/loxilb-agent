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

package nvidia

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/NVIDIA/go-nvml/pkg/nvml"
	"github.com/stretchr/testify/require"

	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/drivers"
	gpumon "github.com/loxilb-io/loxilb-ebpf-agent/pkg/gpumon"
)

// Compile-time assertions that NVIDIADriver satisfies all 4 interfaces
// from pkg/drivers. PLUG-05 D-09 contract validator — NVIDIA is the
// implementation that proves the layered DeviceDriver design.
var (
	_ drivers.DeviceDriver         = (*NVIDIADriver)(nil)
	_ drivers.DeviceThermals       = (*NVIDIADriver)(nil)
	_ drivers.DeviceECC            = (*NVIDIADriver)(nil)
	_ drivers.DeviceProcessMetrics = (*NVIDIADriver)(nil)
)

// TestNVIDIADriverIntegration is the Phase 7 D-16 Wave-0 t.Skip scaffold
// for the NVML behavioral integration path. The compile-time `var _ =`
// assertions above prove the interface SHAPE; this scaffold reserves the
// slot for the behavioral test that exercises real NVML device reads.
// Mirrors the Plan 07-01 pkg/drivers/driver_test.go scaffold pattern
// (TestDeviceDriverInterface / TestSubInterfaceAssertion).
//
// Linux-gated because the NVML integration path it reserves is Linux-only
// (matches the //go:build linux tag on nvml_linux.go); a non-linux build
// sees nvml_stub.go with no integration scaffold needed.
//
// Phase 9.1 plan 9.1-02 (TEST-04) KEEPS this scaffold UNCHANGED and adds
// the new fake-driven TestNVMLMonitor_* tests below it.
func TestNVIDIADriverIntegration(t *testing.T) {
	t.Skip("Phase 7 D-16 — un-gated by Phase 9 TEST-06: NVML integration, requires real GPU hardware")
}

// ──────────────────────────────────────────────────────────────────────────
// Phase 9.1 plan 9.1-02 (TEST-04) — fake-driven unit tests using fakeNVMLLib
// + fakeDevice from fake_nvml_test.go. Drives nvmlMonitorImpl through the 5
// lifecycle paths + throttle/ECC decode + multi-GPU process aggregation
// without real libnvidia-ml.so.
// ──────────────────────────────────────────────────────────────────────────

// newNVMLTestMonitor constructs nvmlMonitorImpl directly with the injected fake
// lib. Bypasses NewNVMLMonitorReal (whose nvml.New() default-on would shadow
// the fake). Returns a monitor with a short polling interval so the initial
// pollLoop pass completes quickly in throttle/ECC/multi-GPU decode tests.
//
// Renamed from newTestMonitor (9.1-02) to newNVMLTestMonitor during 9.1-07
// AWS sweep — collided with cuda_uprobe_test.go's newTestMonitor (9.1-03).
// Both files are //go:build linux so the conflict was invisible on Darwin
// (Rule 3 blocking-issue fix per RESEARCH §Pattern 7 decision rule).
func newNVMLTestMonitor(fake *fakeNVMLLib) *nvmlMonitorImpl {
	cfg := DefaultNVMLConfig()
	cfg.PollingInterval = 25 * time.Millisecond
	return &nvmlMonitorImpl{
		lib:          fake,
		config:       cfg,
		deviceStats:  map[int]*gpumon.GPUMetrics{},
		processStats: map[uint32]*gpumon.ProcessMetrics{},
	}
}

// waitForDeviceStats polls m.GetDeviceStats until the per-device entry is
// populated by the initial pollLoop tick. Returns the snapshot or fails the
// test on timeout. Centralizes the eventually-poll pattern used by the
// throttle/ECC/multi-GPU decode tests below.
func waitForDeviceStats(t *testing.T, m *nvmlMonitorImpl, deviceID int) *gpumon.GPUMetrics {
	t.Helper()
	var snap *gpumon.GPUMetrics
	require.Eventually(t, func() bool {
		stats := m.GetDeviceStats()
		if s, ok := stats[deviceID]; ok && s != nil {
			snap = s
			return true
		}
		return false
	}, 2*time.Second, 10*time.Millisecond, "deviceStats[%d] must be populated by pollLoop", deviceID)
	return snap
}

// waitForProcessMetrics polls m.GetProcessMetrics until at least one PID
// shows up — the multi-GPU aggregation test's gate.
func waitForProcessMetrics(t *testing.T, m *nvmlMonitorImpl, pid uint32) *gpumon.ProcessMetrics {
	t.Helper()
	var snap *gpumon.ProcessMetrics
	require.Eventually(t, func() bool {
		stats := m.GetProcessMetrics()
		if s, ok := stats[pid]; ok && s != nil {
			snap = s
			return true
		}
		return false
	}, 2*time.Second, 10*time.Millisecond, "processStats[%d] must be populated by pollLoop", pid)
	return snap
}

// ── Test 1 ────────────────────────────────────────────────────────────────
// Happy path: 2 devices, Start succeeds, deviceCount=2, Stop calls Shutdown.
func TestNVMLMonitor_Start_HappyPath_TwoDevices(t *testing.T) {
	fake := &fakeNVMLLib{
		deviceCount: 2,
		devices: map[int]*fakeDevice{
			0: {name: "A10G-0", temp: 65, memInfo: nvml.Memory{Total: 24 << 30, Used: 8 << 30, Free: 16 << 30}},
			1: {name: "A10G-1", temp: 72, memInfo: nvml.Memory{Total: 24 << 30, Used: 16 << 30, Free: 8 << 30}},
		},
	}
	m := newNVMLTestMonitor(fake)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	require.NoError(t, m.Start(ctx), "Start must succeed with 2 healthy devices")
	require.Equal(t, 2, m.GetDeviceCount(), "deviceCount must reflect fake.deviceCount")

	t.Cleanup(func() { _ = m.Stop() })

	// Stop is called via t.Cleanup; verify via a synchronous Stop here too so
	// the assertion below sees shutdownCalled before cleanup runs.
	require.NoError(t, m.Stop(), "Stop must not error on healthy lifecycle")
	require.Equal(t, 1, fake.shutdownCalled, "Stop must call Shutdown exactly once on the fake lib")
}

// ── Test 2 ────────────────────────────────────────────────────────────────
// DEP-01 D-02 graceful: LIBRARY_NOT_FOUND must NOT error.
func TestNVMLMonitor_Start_LibraryNotFound_Graceful(t *testing.T) {
	fake := &fakeNVMLLib{initErr: nvml.ERROR_LIBRARY_NOT_FOUND}
	m := newNVMLTestMonitor(fake)
	t.Cleanup(func() { _ = m.Stop() })

	require.NoError(t, m.Start(context.Background()),
		"DEP-01 D-02 graceful path: LIBRARY_NOT_FOUND must NOT error")
	require.Equal(t, 0, m.GetDeviceCount(),
		"deviceCount must be 0 in graceful path")
	require.Empty(t, m.GetDeviceStats(),
		"deviceStats must be empty in graceful path")
}

// ── Test 3 ────────────────────────────────────────────────────────────────
// DRIVER_NOT_LOADED currently surfaces as a hard error from Start.
// This pins the contract: only LIBRARY_NOT_FOUND is graceful per D-02; all
// other init failures (including DRIVER_NOT_LOADED) return an error so the
// operator gets a clear signal.
func TestNVMLMonitor_Start_DriverNotLoaded_ReturnsError(t *testing.T) {
	fake := &fakeNVMLLib{initErr: nvml.ERROR_DRIVER_NOT_LOADED}
	m := newNVMLTestMonitor(fake)
	t.Cleanup(func() { _ = m.Stop() })

	err := m.Start(context.Background())
	require.Error(t, err,
		"DRIVER_NOT_LOADED must surface as error (not graceful — D-02 only covers LIBRARY_NOT_FOUND)")
	require.Contains(t, err.Error(), "failed to initialize NVML",
		"error message must identify the init failure source")
}

// ── Test 4 ────────────────────────────────────────────────────────────────
// NO_PERMISSION must surface as a hard error so operators see the cap drop.
func TestNVMLMonitor_Start_NoPermission_ReturnsError(t *testing.T) {
	fake := &fakeNVMLLib{initErr: nvml.ERROR_NO_PERMISSION}
	m := newNVMLTestMonitor(fake)
	t.Cleanup(func() { _ = m.Stop() })

	err := m.Start(context.Background())
	require.Error(t, err, "NO_PERMISSION must surface as error")
	require.Contains(t, err.Error(), "failed to initialize NVML")
}

// ── Test 5 ────────────────────────────────────────────────────────────────
// Device-handle failure partway through enumeration: deviceCount=2 but the
// fake's devices map only has index 0; DeviceGetHandleByIndex(1) returns
// ERROR_INVALID_ARGUMENT. Per nvml_linux.go:158-160, Start calls Shutdown
// and returns an error — verify both.
func TestNVMLMonitor_Start_DeviceHandleFailure_ShutdownAndError(t *testing.T) {
	fake := &fakeNVMLLib{
		deviceCount: 2,
		devices: map[int]*fakeDevice{
			0: {name: "A10G-0"},
			// 1: missing on purpose
		},
	}
	m := newNVMLTestMonitor(fake)
	t.Cleanup(func() { _ = m.Stop() })

	err := m.Start(context.Background())
	require.Error(t, err, "missing device handle must surface as error")
	require.Contains(t, err.Error(), "failed to get device handle for GPU 1",
		"error must identify which device index failed")
	require.Equal(t, 1, fake.shutdownCalled,
		"Start must call Shutdown on the partial-failure path (nvml_linux.go:158)")
}

// ── Test 6 ────────────────────────────────────────────────────────────────
// throttleMaskAny: thermal slowdown bit set → IsThrottling=true.
func TestNVMLMonitor_ThrottleDecode_ThermalActive(t *testing.T) {
	fake := &fakeNVMLLib{
		deviceCount: 1,
		devices: map[int]*fakeDevice{
			0: {
				name:     "A10G-0",
				temp:     90,
				memInfo:  nvml.Memory{Total: 24 << 30, Used: 1 << 30, Free: 23 << 30},
				throttle: uint64(nvml.ClocksThrottleReasonSwThermalSlowdown),
			},
		},
	}
	m := newNVMLTestMonitor(fake)
	t.Cleanup(func() { _ = m.Stop() })

	require.NoError(t, m.Start(context.Background()))
	snap := waitForDeviceStats(t, m, 0)
	require.True(t, snap.IsThrottling,
		"thermal slowdown bit must set IsThrottling=true via throttleMaskAny (nvml_linux.go:289-293, :325-327)")
}

// ── Test 7 ────────────────────────────────────────────────────────────────
// throttleMaskAny: zero reasons → IsThrottling=false.
func TestNVMLMonitor_ThrottleDecode_NoReasons(t *testing.T) {
	fake := &fakeNVMLLib{
		deviceCount: 1,
		devices: map[int]*fakeDevice{
			0: {
				name:     "A10G-0",
				memInfo:  nvml.Memory{Total: 24 << 30, Used: 1 << 30, Free: 23 << 30},
				throttle: 0,
			},
		},
	}
	m := newNVMLTestMonitor(fake)
	t.Cleanup(func() { _ = m.Stop() })

	require.NoError(t, m.Start(context.Background()))
	snap := waitForDeviceStats(t, m, 0)
	require.False(t, snap.IsThrottling,
		"zero throttle reasons must yield IsThrottling=false")
}

// ── Test 8 ────────────────────────────────────────────────────────────────
// ECC decode: non-zero uncorrected errors flow through to metrics.
func TestNVMLMonitor_ECCDecode_Nonzero(t *testing.T) {
	fake := &fakeNVMLLib{
		deviceCount: 1,
		devices: map[int]*fakeDevice{
			0: {
				name:      "A10G-0",
				memInfo:   nvml.Memory{Total: 24 << 30, Used: 1 << 30, Free: 23 << 30},
				eccErrors: 42,
			},
		},
	}
	m := newNVMLTestMonitor(fake)
	t.Cleanup(func() { _ = m.Stop() })

	require.NoError(t, m.Start(context.Background()))
	snap := waitForDeviceStats(t, m, 0)
	require.Equal(t, uint64(42), snap.ECCErrors,
		"non-zero ECC error count must be exposed in GPUMetrics.ECCErrors (nvml_linux.go:328-330)")
}

// ── Test 9 ────────────────────────────────────────────────────────────────
// ECC decode: zero is a valid count too.
func TestNVMLMonitor_ECCDecode_Zero(t *testing.T) {
	fake := &fakeNVMLLib{
		deviceCount: 1,
		devices: map[int]*fakeDevice{
			0: {
				name:      "A10G-0",
				memInfo:   nvml.Memory{Total: 24 << 30, Used: 1 << 30, Free: 23 << 30},
				eccErrors: 0,
			},
		},
	}
	m := newNVMLTestMonitor(fake)
	t.Cleanup(func() { _ = m.Stop() })

	require.NoError(t, m.Start(context.Background()))
	snap := waitForDeviceStats(t, m, 0)
	require.Equal(t, uint64(0), snap.ECCErrors,
		"zero ECC errors must round-trip as zero (no spurious decoding)")
}

// ── Test 10 ───────────────────────────────────────────────────────────────
// Multi-GPU process aggregation: the same PID running on 2 devices, each
// reporting 4GiB GPU memory. Per nvml_linux.go:352-365, the second
// observation accumulates into the same entry — final total must be 8GiB.
func TestNVMLMonitor_MultiGPUProcessAggregation(t *testing.T) {
	procSpan := nvml.ProcessInfo{Pid: 1234, UsedGpuMemory: 4 << 30}
	fake := &fakeNVMLLib{
		deviceCount: 2,
		devices: map[int]*fakeDevice{
			0: {
				name:    "A10G-0",
				memInfo: nvml.Memory{Total: 24 << 30, Used: 4 << 30, Free: 20 << 30},
				procs:   []nvml.ProcessInfo{procSpan},
			},
			1: {
				name:    "A10G-1",
				memInfo: nvml.Memory{Total: 24 << 30, Used: 4 << 30, Free: 20 << 30},
				procs:   []nvml.ProcessInfo{procSpan},
			},
		},
	}
	m := newNVMLTestMonitor(fake)
	t.Cleanup(func() { _ = m.Stop() })

	require.NoError(t, m.Start(context.Background()))
	pm := waitForProcessMetrics(t, m, 1234)
	require.Equal(t, uint64(8)<<30, pm.GPUMemoryAllocated,
		"PID 1234 spanning 2 devices @ 4GiB each must aggregate to 8GiB (nvml_linux.go:355-356)")
}

// ── Test 11 (extra: race-safety of GetDeviceStats during pollLoop) ────────
// The pollLoop concurrently writes deviceStats under statsMu.Lock while
// callers read under RLock. Run a tight read loop alongside Start so
// `-race` surfaces any missing lock.
func TestNVMLMonitor_GetDeviceStats_RaceSafeDuringPolling(t *testing.T) {
	fake := &fakeNVMLLib{
		deviceCount: 1,
		devices: map[int]*fakeDevice{
			0: {name: "A10G-0", memInfo: nvml.Memory{Total: 24 << 30, Used: 1 << 30, Free: 23 << 30}},
		},
	}
	m := newNVMLTestMonitor(fake)
	require.NoError(t, m.Start(context.Background()))
	t.Cleanup(func() { _ = m.Stop() })

	ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer cancel()

	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-ctx.Done():
					return
				default:
					_ = m.GetDeviceStats()
					_ = m.GetProcessMetrics()
				}
			}
		}()
	}
	wg.Wait()
}
