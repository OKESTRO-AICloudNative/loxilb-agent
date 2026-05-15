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
 * Phase 7 gap-closure Plan 07-17 (SC-3 / PLUG-06): binding acceptance test
 * for the multi-driver collection path. collectDeviceStats now iterates
 * driversReg.GetAll() and namespaces each driver's device indices via a
 * monotonic globalIdx so a multi-driver node does not collide on index 0.
 *
 * WHY THIS FILE EXISTS (and is NOT build-tagged): the single-driver NVIDIA
 * golden fixtures in golden_test.go are byte-identical by construction on a
 * single-driver node — they prove the v1 NVIDIA-only path did not regress,
 * but prove NOTHING about the 2+-driver globalIdx namespacing that is the
 * actual SC-3/PLUG-06 deliverable (07-VERIFICATION.md truth #3).
 * collectDeviceStats lives in monitor.go, which is build-tag-agnostic
 * orchestrator code (no //go:build linux) — so this test is Darwin-runnable
 * and gives the multi-driver code path its first real automated coverage.
 * It is the regression gate for threat T-0717-01 (device-index collision).
 */

package gpumon

import (
	"context"
	"testing"

	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/drivers"
	"github.com/stretchr/testify/require"
)

// fakeDriverA is a test-double DeviceDriver with a CONFIGURABLE device
// count. The health_score_renorm_test.go fakes hardcode GetDeviceCount() = 1
// and cannot exercise the multi-device namespacing, so this file declares
// its own. Field values from GetDeviceStats are not load-bearing for this
// test — uniqueness of the resulting map keys is.
type fakeDriverA struct {
	count int
}

func (d *fakeDriverA) Initialize(context.Context) error { return nil }
func (d *fakeDriverA) GetDeviceCount() (int, error)     { return d.count, nil }
func (d *fakeDriverA) GetDeviceInfo(int) (*drivers.DeviceInfo, error) {
	return &drivers.DeviceInfo{}, nil
}
func (d *fakeDriverA) GetDeviceStats(int) (*drivers.DeviceStats, error) {
	return &drivers.DeviceStats{}, nil
}
func (d *fakeDriverA) Shutdown(context.Context) error { return nil }

// fakeDriverB is a second test-double DeviceDriver with a DIFFERENT
// configurable device count, so the test proves BOTH drivers' devices land
// in the merged map with distinct globalIdx keys.
type fakeDriverB struct {
	count int
}

func (d *fakeDriverB) Initialize(context.Context) error { return nil }
func (d *fakeDriverB) GetDeviceCount() (int, error)     { return d.count, nil }
func (d *fakeDriverB) GetDeviceInfo(int) (*drivers.DeviceInfo, error) {
	return &drivers.DeviceInfo{}, nil
}
func (d *fakeDriverB) GetDeviceStats(int) (*drivers.DeviceStats, error) {
	return &drivers.DeviceStats{}, nil
}
func (d *fakeDriverB) Shutdown(context.Context) error { return nil }

// TestCollectDeviceStatsMultiDriver is the binding acceptance criterion for
// the SC-3/PLUG-06 multi-driver deliverable. It registers two fake drivers
// with device counts 2 and 3, calls collectDeviceStats(), and proves the
// result has count_A + count_B = 5 entries with unique globalIdx keys
// {0,1,2,3,4} — no index collision between drivers. If the collection loop
// had collided on index 0, len(out) would be 3, not 5.
func TestCollectDeviceStatsMultiDriver(t *testing.T) {
	const (
		countA = 2
		countB = 3
		want   = countA + countB
	)

	reg := drivers.NewRegistry()
	// Names are deliberately NOT "nvidia" — proves the loop is genuinely
	// name-agnostic. "alpha" and "beta" sort unambiguously.
	require.NoError(t, reg.Register("alpha", &fakeDriverA{count: countA}))
	require.NoError(t, reg.Register("beta", &fakeDriverB{count: countB}))

	g := &GPUMonitor{}
	g.UseDriversRegistry(reg)

	out := g.collectDeviceStats()

	// Binding criterion: count_A + count_B entries proves BOTH drivers'
	// GetDeviceStats() were called, not just one.
	require.Len(t, out, want,
		"collectDeviceStats must return count_A+count_B device-stat entries — "+
			"both registered drivers' GetDeviceStats() must be called")

	// Every entry must have a UNIQUE map key and the key set must be
	// exactly {0..want-1} with no gaps and no collision — proving the
	// globalIdx namespacing assigned a distinct index per device across
	// BOTH drivers.
	keys := make(map[int]bool, len(out))
	for k, v := range out {
		require.NotNil(t, v, "device-stat entry for globalIdx %d must be non-nil", k)
		keys[k] = true
	}
	require.Len(t, keys, want, "every globalIdx key must be unique (no collision between drivers)")
	for i := 0; i < want; i++ {
		require.True(t, keys[i], "globalIdx key set must contain %d (no gaps in namespacing)", i)
	}
}
