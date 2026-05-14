//go:build linux

/*
 * Copyright (c) 2024-2026 loxilb-io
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

// Phase 7 PLUG-05 Plan B (D-04 / RESEARCH §Landmine 12) — TestDeviceMonitoringEnabledHonest
// relocated here from pkg/gpumon/kernel_metrics_test.go. It exercises
// CUDAUprobeMonitor.IsDeviceMonitoringHealthy, and CUDAUprobeMonitor moved
// into this package with the CUDA uprobe surface — pkg/gpumon cannot import
// pkg/drivers/nvidia (circular import). The other Phase 2.1 METRICS-01
// regression tests (TestUpdateKernelMetricsHistogram / TestExecCountGauge /
// TestExitTimeGauge / TestTTLDropIncrementsCollectionErrors) exercise the
// orchestrator's Prometheus exporter surface and stay in
// pkg/gpumon/kernel_metrics_test.go.
package nvidia

import (
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestDeviceMonitoringEnabledHonest (METRICS-01d / D-07) — table-driven: iff
// initialized AND launchVariants >= 1 AND syncVariants >= 1 → true; else false.
func TestDeviceMonitoringEnabledHonest(t *testing.T) {
	cases := []struct {
		name        string
		initialized bool
		launchCount int32
		syncCount   int32
		want        bool
	}{
		{"uninitialized", false, 5, 5, false},
		{"initialized but no launches attached", true, 0, 5, false},
		{"initialized but no syncs attached", true, 5, 0, false},
		{"initialized + 1 launch + 1 sync = healthy", true, 1, 1, true},
		{"initialized + many of each = healthy", true, 9, 3, true},
		{"fully zero", true, 0, 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := &CUDAUprobeMonitor{initialized: tc.initialized}
			m.attached.launchVariants.Store(tc.launchCount)
			m.attached.syncVariants.Store(tc.syncCount)
			got := m.IsDeviceMonitoringHealthy()
			require.Equal(t, tc.want, got)
		})
	}
	// Smoke-test: unused atomic reference just to pin the atomic.Int32 import
	// to this file in case the test gets trimmed to the last case alone.
	var pinAtomic atomic.Int32
	pinAtomic.Store(0)
	_ = pinAtomic.Load()
}
