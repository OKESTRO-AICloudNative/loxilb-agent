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

// TestInitializeDegrade stays t.Skip until Plan 07-04 swaps the
// fail-fast InitializeAll body for the degrade-and-continue body.
func TestInitializeDegrade(t *testing.T) {
	t.Skip("Phase 7 D-16 — un-gated by Plan 07-04 (degrade-and-continue body swap + agent_plugin_health gauge wiring)")
}

// TestDeviceDriverInterface verifies the mock satisfies DeviceDriver
// (un-gated here because the interface compiles; deeper integration
// gated until Plan 07-05 lands NVIDIADriver).
func TestDeviceDriverInterface(t *testing.T) {
	var _ DeviceDriver = (*mockDriver)(nil)
	r := NewRegistry()
	md := &mockDriver{}
	require.NoError(t, r.Register("mock", md))
	require.NoError(t, r.InitializeAll(context.Background()))
	require.Equal(t, 1, md.initCnt)
	r.ShutdownAll(context.Background())
	require.Equal(t, 1, md.shutCnt)
}

// TestInitializeAllFailFast — Plan 07-03 ships fail-fast body;
// Plan 07-04 will REPLACE this with degrade-and-continue assertions.
func TestInitializeAllFailFast(t *testing.T) {
	r := NewRegistry()
	md := &mockDriver{initErr: errors.New("boom")}
	require.NoError(t, r.Register("mock", md))
	err := r.InitializeAll(context.Background())
	require.Error(t, err, "Plan 07-03 stub semantics: first Initialize error propagates")
	require.Contains(t, err.Error(), "driver mock initialize")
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
