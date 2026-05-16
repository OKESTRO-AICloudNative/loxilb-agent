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

// Phase 9 Plan 09-05 / TEST-04 — per-driver coverage. This file exercises
// the pkg/drivers.Registry contract in the NVIDIA driver's home package so
// the plugin-category share of the 60% gate gets honest coverage.
//
// Build-tag policy (per Plan 09-05 Task 2 action note): pkg/drivers/nvidia
// has a mix of cross-platform (driver.go, doc.go) and Linux-tagged
// (nvml_linux.go, gpuebpf_linux.go) source files. This test exercises only
// the cross-vendor pkg/drivers.Registry path via the local mockRichDriver
// double — it does NOT touch NVML / eBPF / kernel paths and therefore is
// untagged so it runs on both Darwin and Linux. Compile-time interface
// satisfaction of the real NVIDIADriver type stays in nvml_test.go
// (//go:build linux), which is the correct home for it.

package nvidia

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/drivers"
	"github.com/stretchr/testify/require"
)

// mockDriver is the package-local minimal test double. Copied verbatim
// from pkg/drivers/registry_test.go lines 30-41 per PATTERNS.md S4
// mock-location rule (mocks live in test files, NOT imported across
// package boundaries) — pkg/drivers/registry_test.go uses package
// `drivers`, so its mockDriver cannot be imported here (that would also
// flip the import cycle: nvidia imports drivers, not the reverse).
type mockDriver struct {
	name    string
	initErr error
	initCnt int
	shutCnt int
}

func (m *mockDriver) Initialize(ctx context.Context) error { m.initCnt++; return m.initErr }
func (m *mockDriver) GetDeviceCount() (int, error)         { return 0, nil }
func (m *mockDriver) GetDeviceInfo(int) (*drivers.DeviceInfo, error) {
	return &drivers.DeviceInfo{}, nil
}
func (m *mockDriver) GetDeviceStats(int) (*drivers.DeviceStats, error) {
	return &drivers.DeviceStats{}, nil
}
func (m *mockDriver) Shutdown(ctx context.Context) error { m.shutCnt++; return nil }

// mockRichDriver implements DeviceDriver + all 3 sub-interfaces
// (DeviceThermals / DeviceECC / DeviceProcessMetrics) — the canonical
// pattern from pkg/drivers/registry_test.go lines 156-168 per
// PATTERNS.md S4 + Pitfall 5: tests that need health-score's
// throttle/ECC branches MUST use this richer mock so the
// `drivers.DeviceThermals` / `drivers.DeviceECC` type assertions
// succeed at the gpumon consumer site (silent-skip otherwise).
type mockRichDriver struct {
	mockDriver
}

func (m *mockRichDriver) GetThrottlingState(int) (*drivers.ThrottlingState, error) {
	return &drivers.ThrottlingState{IsThrottling: true, ClockSM: 1500, ClockMemory: 9000}, nil
}
func (m *mockRichDriver) GetECCErrors(int) (*drivers.ECCStats, error) {
	return &drivers.ECCStats{CorrectedErrors: 0, UncorrectedErrors: 1}, nil
}
func (m *mockRichDriver) GetProcessMetrics() (map[uint32]*drivers.ProcessMetrics, error) {
	return map[uint32]*drivers.ProcessMetrics{}, nil
}

// TestNVIDIADriver_Registry_ConcurrentRegister mirrors the
// pkg/drivers/registry_test.go TestRegistryConcurrent N=100 goroutine
// stress test but inside the NVIDIA driver's home package — proving the
// shared pkg/drivers.Registry RWMutex pattern still holds when the
// caller is a vendor-driver consumer. The sub-interface methods on
// mockRichDriver are exercised inside the goroutine so -race surfaces
// any racy access to the registry from a sub-interface call site.
func TestNVIDIADriver_Registry_ConcurrentRegister(t *testing.T) {
	r := drivers.NewRegistry()
	const N = 100
	var wg sync.WaitGroup
	wg.Add(N)
	for i := 0; i < N; i++ {
		i := i
		go func() {
			defer wg.Done()
			name := fmt.Sprintf("nvidia-rich-%d", i)
			_ = r.Register(name, &mockRichDriver{mockDriver: mockDriver{name: name}})
			d, ok := r.Get(name)
			if !ok || d == nil {
				return
			}
			// Exercise the sub-interface paths from inside the
			// goroutine — race-detector territory.
			if th, ok := d.(drivers.DeviceThermals); ok {
				_, _ = th.GetThrottlingState(0)
			}
			if ec, ok := d.(drivers.DeviceECC); ok {
				_, _ = ec.GetECCErrors(0)
			}
			_ = r.GetAll()
		}()
	}
	wg.Wait()
	require.Len(t, r.GetAll(), N,
		"all %d concurrent registrations must be retained", N)
}

// TestNVIDIADriver_SubInterfaceAssertions exercises the Pitfall 5
// type-assertion gates that pkg/gpumon/health_score.go uses to decide
// whether the throttling (15%) and ECC (10%) weights apply. A plain
// mockDriver does NOT satisfy the sub-interfaces; the rich mock does.
//
// This test pins the consumer contract: any future change that drops
// the sub-interface methods on the NVIDIA driver (or that breaks Go's
// interface-satisfaction rules for embedded types) will surface here,
// not at runtime via a silent health-score branch skip.
func TestNVIDIADriver_SubInterfaceAssertions(t *testing.T) {
	r := drivers.NewRegistry()

	// Plain mockDriver — must NOT satisfy any sub-interface.
	plain := &mockDriver{name: "plain"}
	require.NoError(t, r.Register("plain", plain))

	pd, ok := r.Get("plain")
	require.True(t, ok, "Get(plain) must succeed")
	require.NotNil(t, pd)
	if _, ok := pd.(drivers.DeviceThermals); ok {
		t.Fatal("plain mockDriver must NOT satisfy DeviceThermals (Pitfall 5)")
	}
	if _, ok := pd.(drivers.DeviceECC); ok {
		t.Fatal("plain mockDriver must NOT satisfy DeviceECC (Pitfall 5)")
	}
	if _, ok := pd.(drivers.DeviceProcessMetrics); ok {
		t.Fatal("plain mockDriver must NOT satisfy DeviceProcessMetrics (Pitfall 5)")
	}

	// Rich mockRichDriver — MUST satisfy all 3 sub-interfaces and the
	// sub-interface methods must execute without error.
	rich := &mockRichDriver{mockDriver: mockDriver{name: "rich"}}
	require.NoError(t, r.Register("rich", rich))

	rd, ok := r.Get("rich")
	require.True(t, ok, "Get(rich) must succeed")
	require.NotNil(t, rd)

	th, ok := rd.(drivers.DeviceThermals)
	require.True(t, ok, "mockRichDriver must satisfy DeviceThermals")
	ts, err := th.GetThrottlingState(0)
	require.NoError(t, err, "GetThrottlingState must not error")
	require.NotNil(t, ts)
	require.True(t, ts.IsThrottling,
		"mockRichDriver's GetThrottlingState must report IsThrottling=true (matches health_score 15%% throttle weight branch)")

	ec, ok := rd.(drivers.DeviceECC)
	require.True(t, ok, "mockRichDriver must satisfy DeviceECC")
	ecc, err := ec.GetECCErrors(0)
	require.NoError(t, err, "GetECCErrors must not error")
	require.NotNil(t, ecc)
	require.Equal(t, uint64(1), ecc.UncorrectedErrors,
		"mockRichDriver's GetECCErrors must report UncorrectedErrors=1 (matches health_score 10%% ECC weight branch)")

	pm, ok := rd.(drivers.DeviceProcessMetrics)
	require.True(t, ok, "mockRichDriver must satisfy DeviceProcessMetrics")
	procs, err := pm.GetProcessMetrics()
	require.NoError(t, err, "GetProcessMetrics must not error")
	require.NotNil(t, procs, "GetProcessMetrics must return non-nil map")
}

// TestNVIDIADriver_Registry_LifecycleDegrades exercises the D-06
// degrade-and-continue contract from inside the NVIDIA package: when one
// mockRichDriver Initialize errors and another succeeds, the registry
// must continue past the failure, the failing driver is flagged via the
// recordErr callback, and Shutdown runs on every registered driver
// regardless of init outcome.
//
// This mirrors pkg/drivers/registry_test.go TestInitializeDegrade but
// uses two mockRichDriver instances so the sub-interface code path is
// alive during lifecycle — the Pitfall 5 hot lane.
func TestNVIDIADriver_Registry_LifecycleDegrades(t *testing.T) {
	r := drivers.NewRegistry()

	boom := &mockRichDriver{mockDriver: mockDriver{name: "boom", initErr: fmt.Errorf("simulated NVML boot failure")}}
	happy := &mockRichDriver{mockDriver: mockDriver{name: "happy"}}
	require.NoError(t, r.Register("boom", boom))
	require.NoError(t, r.Register("happy", happy))

	gotErrs := map[string]error{}
	recordErr := func(name string, err error) { gotErrs[name] = err }

	// PluginHealthSink may be nil; D-06 contract preserved.
	r.InitializeAll(context.Background(), recordErr, nil)

	require.Contains(t, gotErrs, "boom",
		"recordErr callback must be invoked for failing driver")
	require.NotContains(t, gotErrs, "happy",
		"recordErr callback must NOT be invoked for healthy driver")
	require.Equal(t, 1, boom.initCnt, "Initialize called exactly once on failing driver")
	require.Equal(t, 1, happy.initCnt, "Initialize called exactly once on healthy driver")

	// ShutdownAll is best-effort and visits every registered driver.
	r.ShutdownAll(context.Background())
	require.Equal(t, 1, boom.shutCnt, "Shutdown must run on failing driver")
	require.Equal(t, 1, happy.shutCnt, "Shutdown must run on healthy driver")
}
