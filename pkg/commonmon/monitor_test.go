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

package commonmon

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/loxilb-io/loxilb-ebpf-agent/options"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// repoRoot returns the absolute path to the repository root, derived from
// the location of THIS test file (pkg/commonmon/monitor_test.go is 2 levels
// deep relative to the repo root). Resolves correctly under any cwd.
//
// Per RESEARCH §Security V12, the returned path is wrapped in filepath.Clean
// to prevent any '..' traversal from escaping the repo subtree even when the
// repo is reached via a symlink chain.
func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	require.True(t, ok, "runtime.Caller(0) must succeed")
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}

// bpfAssetPath returns the absolute path to a BPF object under
// <repo-root>/gpu-ebpf/programs/. Skips ONLY when the asset has not been
// built yet (Darwin without `make ebpf` — legitimate skip, distinguishable
// from the cwd-resolution failure that Phase 9 hit).
//
// The skip wording "BPF asset not built yet" is the canonical Phase 9.1
// marker — distinct from the Phase 9 "skip: BPF asset ... not reachable
// from cwd" rot wording, so the 9.1-07 audit can grep-distinguish the two.
func bpfAssetPath(t *testing.T, name string) string {
	t.Helper()
	p := filepath.Join(repoRoot(t), "gpu-ebpf", "programs", name)
	if _, err := os.Stat(p); err != nil {
		t.Skipf("BPF asset not built yet (run `make ebpf` first): %s — %v", p, err)
	}
	return p
}

// TestDefaultCommonMonitorConfig tests default configuration
func TestDefaultCommonMonitorConfig(t *testing.T) {
	config := DefaultCommonMonitorConfig()

	assert.NotNil(t, config)
	assert.True(t, config.EnableNetwork)
	assert.True(t, config.EnableSched)
	assert.True(t, config.EnableMemory)
	assert.True(t, config.EnableThermal)
	assert.Equal(t, 8, config.RingBufferSizeMB)
	assert.Equal(t, "loxilb_agent", config.MetricsNamespace)
}

// TestNewCommonMonitor tests monitor creation
func TestNewCommonMonitor(t *testing.T) {
	config := DefaultCommonMonitorConfig()
	opts := &options.Options{
		LogLevel: "debug",
	}

	monitor, err := NewCommonMonitor(config, opts)
	require.NoError(t, err)
	require.NotNil(t, monitor)

	assert.NotNil(t, monitor.config)
	assert.NotNil(t, monitor.metrics)
	assert.NotNil(t, monitor.safetyBreaker)
	assert.False(t, monitor.running)
	assert.False(t, monitor.stopped)

	// Verify sub-collectors are created
	assert.NotNil(t, monitor.networkCollector)
	assert.NotNil(t, monitor.schedCollector)
	assert.NotNil(t, monitor.memoryCollector)
	assert.NotNil(t, monitor.thermalCollector)
}

// TestNewCommonMonitorWithNilOptions tests monitor creation with nil options
func TestNewCommonMonitorWithNilOptions(t *testing.T) {
	config := DefaultCommonMonitorConfig()

	monitor, err := NewCommonMonitor(config, nil)
	assert.Error(t, err)
	assert.Nil(t, monitor)
	assert.Contains(t, err.Error(), "options cannot be nil")
}

// TestMonitorLifecycle tests Start/Stop lifecycle semantics:
//   - Start() succeeds on a fresh monitor → IsRunning() flips to true
//   - Double-Start() returns an error containing "already running"
//   - Stop() succeeds → IsRunning() flips to false
//   - Double-Stop() is idempotent (returns nil, no error)
//
// Path is resolved via bpfAssetPath(t, "network_kprobe.o") (Phase 9.1 fix)
// so the test runs on any cwd when assets are built; on Darwin without
// `make ebpf` it skips via the helper's legitimate t.Skipf.
func TestMonitorLifecycle(t *testing.T) {
	config := DefaultCommonMonitorConfig()
	config.NetworkKprobePath = bpfAssetPath(t, "network_kprobe.o")
	opts := &options.Options{
		LogLevel: "debug",
	}

	monitor, err := NewCommonMonitor(config, opts)
	require.NoError(t, err)
	t.Cleanup(func() { _ = monitor.Stop() })

	// First Start must succeed and flip IsRunning
	require.NoError(t, monitor.Start(), "first Start() must succeed on a fresh monitor")
	require.True(t, monitor.IsRunning(), "IsRunning() must be true after successful Start()")

	// Double-Start must return an "already running" error
	err = monitor.Start()
	require.Error(t, err, "double-Start() must return an error")
	require.Contains(t, err.Error(), "already running",
		"double-Start() error must mention 'already running'")

	// Stop must succeed and flip IsRunning back to false
	require.NoError(t, monitor.Stop(), "first Stop() must succeed")
	require.False(t, monitor.IsRunning(), "IsRunning() must be false after Stop()")

	// Double-Stop must be idempotent (no error) per the production contract
	require.NoError(t, monitor.Stop(), "double-Stop() must be idempotent (no error)")
}

// TestGetStats tests statistics retrieval
func TestGetStats(t *testing.T) {
	config := DefaultCommonMonitorConfig()
	opts := &options.Options{
		LogLevel: "debug",
	}

	monitor, err := NewCommonMonitor(config, opts)
	require.NoError(t, err)

	stats := monitor.GetStats()
	require.NotNil(t, stats)

	assert.False(t, stats.Running)
	assert.True(t, stats.NetworkEnabled)
	assert.True(t, stats.SchedEnabled)
	assert.True(t, stats.MemoryEnabled)
	assert.True(t, stats.ThermalEnabled)
	assert.Equal(t, 0, stats.TracedPIDCount)
	assert.True(t, stats.SafetyBreakerArmed)
}

// TestUpdatePIDFilter tests the UpdatePIDFilter lifecycle contract:
//   - Pre-Start: must return error containing "not running"
//   - Post-Start: accepts a non-empty list, GetStats().TracedPIDCount reflects it
//   - Post-Start: accepts a 3-PID list (size change reflected in stats)
//   - Post-Start: accepts an empty slice (filter cleared)
func TestUpdatePIDFilter(t *testing.T) {
	config := DefaultCommonMonitorConfig()
	config.NetworkKprobePath = bpfAssetPath(t, "network_kprobe.o")
	opts := &options.Options{
		LogLevel: "debug",
	}

	monitor, err := NewCommonMonitor(config, opts)
	require.NoError(t, err)
	t.Cleanup(func() { _ = monitor.Stop() })

	// Pre-Start gate: UpdatePIDFilter must reject with "not running"
	err = monitor.UpdatePIDFilter([]uint32{1234, 5678})
	require.Error(t, err, "UpdatePIDFilter must error before Start()")
	require.Contains(t, err.Error(), "not running",
		"pre-Start UpdatePIDFilter error must mention 'not running'")

	require.NoError(t, monitor.Start(), "Start() must succeed")
	require.True(t, monitor.IsRunning())

	// Accept a 2-PID list (smoke baseline)
	require.NoError(t, monitor.UpdatePIDFilter([]uint32{1234, 5678}),
		"2-PID UpdatePIDFilter must succeed")
	assert.Equal(t, []uint32{1234, 5678}, monitor.config.TracePIDs,
		"config.TracePIDs must reflect the 2-PID list")
	assert.Equal(t, 2, monitor.GetStats().TracedPIDCount,
		"stats.TracedPIDCount must reflect the 2-PID list")

	// Accept a 3-PID list (size change reflected in stats)
	require.NoError(t, monitor.UpdatePIDFilter([]uint32{1234, 5678, 9012}),
		"3-PID UpdatePIDFilter must succeed")
	assert.Equal(t, 3, monitor.GetStats().TracedPIDCount,
		"stats.TracedPIDCount must update to 3 after 3-PID UpdatePIDFilter")

	// Accept an empty slice (filter cleared — explicit Phase 9.1 contract case)
	require.NoError(t, monitor.UpdatePIDFilter([]uint32{}),
		"empty UpdatePIDFilter must succeed (filter cleared)")
	assert.Equal(t, 0, monitor.GetStats().TracedPIDCount,
		"stats.TracedPIDCount must be 0 after empty UpdatePIDFilter")
}

// TestEnableDisableProbeCategory tests the EnableProbeCategory /
// DisableProbeCategory runtime contract across all 4 valid categories
// plus the unknown-category error path. Note: production exposes two
// methods (Enable... + Disable...), not the combined EnableDisable name
// referenced in some early planning docs — we exercise the actual API.
func TestEnableDisableProbeCategory(t *testing.T) {
	config := DefaultCommonMonitorConfig()
	config.NetworkKprobePath = bpfAssetPath(t, "network_kprobe.o")
	opts := &options.Options{
		LogLevel: "debug",
	}

	monitor, err := NewCommonMonitor(config, opts)
	require.NoError(t, err)
	t.Cleanup(func() { _ = monitor.Stop() })

	require.NoError(t, monitor.Start(), "Start() must succeed")
	require.True(t, monitor.IsRunning())

	// Toggle every known category through Disable → Enable; assert the
	// matching config bool flips each direction.
	cases := []struct {
		name       string
		flagGetter func() bool
	}{
		{"network", func() bool { return monitor.config.EnableNetwork }},
		{"sched", func() bool { return monitor.config.EnableSched }},
		{"memory", func() bool { return monitor.config.EnableMemory }},
		{"thermal", func() bool { return monitor.config.EnableThermal }},
	}
	for _, tc := range cases {
		tc := tc
		t.Run("toggle/"+tc.name, func(t *testing.T) {
			require.NoError(t, monitor.DisableProbeCategory(tc.name),
				"DisableProbeCategory(%q) must succeed", tc.name)
			require.False(t, tc.flagGetter(),
				"EnableXxx flag must be false after DisableProbeCategory(%q)", tc.name)

			require.NoError(t, monitor.EnableProbeCategory(tc.name),
				"EnableProbeCategory(%q) must succeed", tc.name)
			require.True(t, tc.flagGetter(),
				"EnableXxx flag must be true after EnableProbeCategory(%q)", tc.name)
		})
	}

	// Unknown category — both Enable and Disable must error with the same
	// "unknown probe category" wording.
	err = monitor.EnableProbeCategory("nonexistent_category_xyz")
	require.Error(t, err, "EnableProbeCategory must reject unknown category")
	require.Contains(t, err.Error(), "unknown probe category")

	err = monitor.DisableProbeCategory("nonexistent_category_xyz")
	require.Error(t, err, "DisableProbeCategory must reject unknown category")
	require.Contains(t, err.Error(), "unknown probe category")
}

// TestMetrics tests metrics retrieval
func TestMetrics(t *testing.T) {
	config := DefaultCommonMonitorConfig()
	opts := &options.Options{
		LogLevel: "debug",
	}

	monitor, err := NewCommonMonitor(config, opts)
	require.NoError(t, err)

	collectors := monitor.Metrics()
	assert.NotNil(t, collectors)
	assert.Greater(t, len(collectors), 0)
}

// TestPartialProbeConfiguration tests selective probe enabling
func TestPartialProbeConfiguration(t *testing.T) {
	config := &CommonMonitorConfig{
		EnableNetwork:    true,
		EnableSched:      false,
		EnableMemory:     false,
		EnableThermal:    true,
		RingBufferSizeMB: 4,
		MetricsNamespace: "test",
	}

	opts := &options.Options{
		LogLevel: "debug",
	}

	monitor, err := NewCommonMonitor(config, opts)
	require.NoError(t, err)

	// Verify only enabled collectors are created
	assert.NotNil(t, monitor.networkCollector)
	assert.Nil(t, monitor.schedCollector)
	assert.Nil(t, monitor.memoryCollector)
	assert.NotNil(t, monitor.thermalCollector)
}

// TestSafetyBreakerCreation tests safety breaker initialization
func TestSafetyBreakerCreation(t *testing.T) {
	config := DefaultCommonMonitorConfig()
	opts := &options.Options{
		LogLevel: "debug",
	}

	monitor, err := NewCommonMonitor(config, opts)
	require.NoError(t, err)

	assert.NotNil(t, monitor.safetyBreaker)

	stats := monitor.safetyBreaker.GetStats()
	assert.Equal(t, config.MaxEventsPerSec, stats.MaxEventsPerSec)
	assert.Equal(t, config.MaxProbeRuntimeNs, stats.MaxProbeRuntimeNs)
	assert.Equal(t, uint64(0), stats.TriggerCount)
}
