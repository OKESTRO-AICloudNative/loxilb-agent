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

package drivers

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

// mockDriver is a minimal test double implementing DeviceDriver.
type mockDriver struct {
	name    string
	initErr error
	initCnt int
	shutCnt int
}

func (m *mockDriver) Initialize(ctx context.Context) error     { m.initCnt++; return m.initErr }
func (m *mockDriver) GetDeviceCount() (int, error)             { return 0, nil }
func (m *mockDriver) GetDeviceInfo(int) (*DeviceInfo, error)   { return &DeviceInfo{}, nil }
func (m *mockDriver) GetDeviceStats(int) (*DeviceStats, error) { return &DeviceStats{}, nil }
func (m *mockDriver) Shutdown(ctx context.Context) error       { m.shutCnt++; return nil }

// TestRegistryRegisterDuplicateError covers PLUG-03 D-05 — duplicate name returns error.
func TestRegistryRegisterDuplicateError(t *testing.T) {
	r := NewRegistry()
	require.NoError(t, r.Register("first", &mockDriver{name: "first"}))
	err := r.Register("first", &mockDriver{name: "second"})
	require.Error(t, err, "duplicate Register must return error per D-05")
	require.Contains(t, err.Error(), `"first" already registered`)
}

// TestRegistryGetAllShallowCopy verifies GetAll returns an independent map
// (mirrors pkg/aimon/common/monitor_interface.go:236-247).
func TestRegistryGetAllShallowCopy(t *testing.T) {
	r := NewRegistry()
	_ = r.Register("a", &mockDriver{name: "a"})
	m := r.GetAll()
	require.Len(t, m, 1)
	// Mutating the returned map must not affect the registry.
	delete(m, "a")
	_, ok := r.Get("a")
	require.True(t, ok, "GetAll must return shallow copy; mutation of returned map must not affect registry")
}

// TestRegistryConcurrent exercises the RWMutex under 100 goroutines.
// Run via `go test -race ./pkg/drivers/`.
func TestRegistryConcurrent(t *testing.T) {
	r := NewRegistry()
	const N = 100
	var wg sync.WaitGroup
	wg.Add(N)
	for i := 0; i < N; i++ {
		i := i
		go func() {
			defer wg.Done()
			_ = r.Register(fmt.Sprintf("d%d", i), &mockDriver{name: fmt.Sprintf("d%d", i)})
			_, _ = r.Get(fmt.Sprintf("d%d", i))
			_ = r.GetAll()
		}()
	}
	wg.Wait()
	require.Len(t, r.GetAll(), N)
}

// TestInitializeDegrade verifies the D-06 degrade-and-continue contract:
// a failing Initialize logs slog.Warn, invokes the recordErr callback,
// marks plugin_health state=failed, and the agent keeps running.
func TestInitializeDegrade(t *testing.T) {
	sink := &fakePluginHealthSink{states: map[string]string{}}
	errs := map[string]error{}
	recordErr := func(name string, err error) { errs[name] = err }

	r := NewRegistry()
	boom := &mockDriver{name: "boom", initErr: errors.New("simulated initialize failure")}
	happy := &mockDriver{name: "happy"}
	require.NoError(t, r.Register("boom", boom))
	require.NoError(t, r.Register("happy", happy))

	// D-06: no error return — degrade-and-continue via callback.
	r.InitializeAll(context.Background(), recordErr, sink)

	require.Equal(t, "failed", sink.states["boom/driver"])
	require.Equal(t, "healthy", sink.states["happy/driver"])
	require.Equal(t, 1, boom.initCnt, "boom Initialize called once")
	require.Equal(t, 1, happy.initCnt, "happy Initialize called once")
	require.Contains(t, errs, "boom", "recordErr callback invoked for failing driver")
	require.NotContains(t, errs, "happy", "recordErr callback NOT invoked for healthy driver")
}

// fakePluginHealthSink — minimal test double for PluginHealthSink.
type fakePluginHealthSink struct {
	states map[string]string // key: "name/kind"
}

func (f *fakePluginHealthSink) SetPluginState(name, kind, state string) {
	f.states[name+"/"+kind] = state
}

// TestDeviceDriverInterface verifies the mock satisfies DeviceDriver
// (un-gated here because the interface compiles; deeper integration
// gated until Plan 07-05 lands NVIDIADriver).
func TestDeviceDriverInterface(t *testing.T) {
	var _ DeviceDriver = (*mockDriver)(nil)
	r := NewRegistry()
	md := &mockDriver{}
	require.NoError(t, r.Register("mock", md))
	r.InitializeAll(context.Background(), nil, nil)
	require.Equal(t, 1, md.initCnt)
	r.ShutdownAll(context.Background())
	require.Equal(t, 1, md.shutCnt)
}

// TestInitializeAllSwallowsErrorsPerD06 — renamed from
// TestInitializeAllFailFast — Plan 07-04 swap from fail-fast (Plan
// 07-03 stub) to callback-based degrade-and-continue (D-06 + revision
// iter-2 Option A).
func TestInitializeAllSwallowsErrorsPerD06(t *testing.T) {
	r := NewRegistry()
	md := &mockDriver{name: "mock", initErr: errors.New("boom")}
	require.NoError(t, r.Register("mock", md))
	// InitializeAll signature: ctx, recordErr callback, health sink.
	// Both callback args allowed to be nil (test convenience).
	r.InitializeAll(context.Background(), nil, nil)
	require.Equal(t, 1, md.initCnt, "Initialize still called even though it errored")
}

// mockRichDriver implements DeviceDriver + all 3 sub-interfaces
// (DeviceThermals / DeviceECC / DeviceProcessMetrics) — the in-package
// analog of pkg/drivers/nvidia.NVIDIADriver. driver_test.go's package is
// `drivers`, so it cannot import pkg/drivers/nvidia directly (that would
// be an import cycle: nvidia imports drivers). The NVIDIADriver's own
// compile-time interface satisfaction is asserted in
// pkg/drivers/nvidia/nvml_test.go (the `var _ drivers.DeviceThermals =
// (*NVIDIADriver)(nil)` block); this double exercises the type-assertion
// gating behavior that core consumers (health_score.go) rely on.
type mockRichDriver struct {
	mockDriver
}

func (m *mockRichDriver) GetThrottlingState(int) (*ThrottlingState, error) {
	return &ThrottlingState{}, nil
}
func (m *mockRichDriver) GetECCErrors(int) (*ECCStats, error) {
	return &ECCStats{}, nil
}
func (m *mockRichDriver) GetProcessMetrics() (map[uint32]*ProcessMetrics, error) {
	return map[uint32]*ProcessMetrics{}, nil
}

// TestSubInterfaceAssertion — un-gated by Plan 07-05 (D-16). Verifies the
// Go-idiomatic type-assertion gating of the optional sub-interfaces: a
// core-only driver does NOT satisfy DeviceThermals/ECC/ProcessMetrics, a
// rich driver does. This is the assertion pattern health_score.go uses to
// gate vendor-specific scoring terms (D-15).
func TestSubInterfaceAssertion(t *testing.T) {
	var core DeviceDriver = (*mockDriver)(nil)
	_, ok := core.(DeviceThermals)
	require.False(t, ok, "core-only driver must NOT satisfy DeviceThermals")
	_, ok = core.(DeviceECC)
	require.False(t, ok, "core-only driver must NOT satisfy DeviceECC")
	_, ok = core.(DeviceProcessMetrics)
	require.False(t, ok, "core-only driver must NOT satisfy DeviceProcessMetrics")

	var rich DeviceDriver = (*mockRichDriver)(nil)
	_, ok = rich.(DeviceThermals)
	require.True(t, ok, "rich driver must satisfy DeviceThermals")
	_, ok = rich.(DeviceECC)
	require.True(t, ok, "rich driver must satisfy DeviceECC")
	_, ok = rich.(DeviceProcessMetrics)
	require.True(t, ok, "rich driver must satisfy DeviceProcessMetrics")
}

// TestDeviceInfoStatsMinimalFieldSet — un-gated by Plan 07-05 (D-16).
// Confirms the DeviceInfo / DeviceStats minimal field set that
// pkg/drivers/nvidia.NVIDIADriver populates from pkg/gpumon GPUMetrics
// round-trips through the abstract types without loss of the
// orchestrator-consumed fields.
func TestDeviceInfoStatsMinimalFieldSet(t *testing.T) {
	di := &DeviceInfo{Index: 0, UUID: "GPU-test-uuid", Name: "test-gpu", PCIeBus: "0000:01:00.0"}
	require.Equal(t, 0, di.Index)
	require.NotEmpty(t, di.UUID)
	require.Equal(t, "test-gpu", di.Name)

	ds := &DeviceStats{Temperature: 50, MemoryUsed: 1024, MemoryTotal: 8192, GPUUtilization: 42}
	require.Equal(t, uint32(50), ds.Temperature)
	require.Equal(t, uint64(8192), ds.MemoryTotal)
	require.Equal(t, uint32(42), ds.GPUUtilization)

	ts := &ThrottlingState{IsThrottling: true, ClockSM: 1500, ClockMemory: 9000}
	require.True(t, ts.IsThrottling)

	ecc := &ECCStats{CorrectedErrors: 3, UncorrectedErrors: 1}
	require.Equal(t, uint64(4), ecc.CorrectedErrors+ecc.UncorrectedErrors)

	pm := &ProcessMetrics{PID: 1234, Name: "vllm", GPUMemAllocated: 2048, KernelLaunches: 99}
	require.Equal(t, uint32(1234), pm.PID)
	require.Equal(t, "vllm", pm.Name)
}
