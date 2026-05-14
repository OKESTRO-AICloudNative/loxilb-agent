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

// TestSubInterfaceAssertion / TestDeviceInfoStatsMinimalFieldSet
// remain t.Skip — landed by Plan 07-05 (NVIDIADriver implementing
// DeviceThermals/ECC/ProcessMetrics).
func TestSubInterfaceAssertion(t *testing.T) {
	t.Skip("Phase 7 D-16 — un-gated by Plan 07-05 (NVIDIADriver implements all 3 sub-interfaces)")
}
func TestDeviceInfoStatsMinimalFieldSet(t *testing.T) {
	t.Skip("Phase 7 D-16 — un-gated by Plan 07-05 (NVIDIADriver round-trip from pkg/gpumon/types.go GPUMetrics)")
}
