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

// TestMonitorLifecycle tests start and stop
func TestMonitorLifecycle(t *testing.T) {
	config := DefaultCommonMonitorConfig()
	config.NetworkKprobePath = bpfAssetPath(t, "network_kprobe.o")
	opts := &options.Options{
		LogLevel: "debug",
	}

	monitor, err := NewCommonMonitor(config, opts)
	require.NoError(t, err)

	// Test start
	err = monitor.Start()
	assert.NoError(t, err)
	assert.True(t, monitor.IsRunning())

	// Test double start
	err = monitor.Start()
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "already running")

	// Test stop
	err = monitor.Stop()
	assert.NoError(t, err)
	assert.False(t, monitor.IsRunning())

	// Test double stop
	err = monitor.Stop()
	assert.NoError(t, err) // Should not error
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

// TestUpdatePIDFilter tests PID filter updates
func TestUpdatePIDFilter(t *testing.T) {
	config := DefaultCommonMonitorConfig()
	config.NetworkKprobePath = bpfAssetPath(t, "network_kprobe.o")
	opts := &options.Options{
		LogLevel: "debug",
	}

	monitor, err := NewCommonMonitor(config, opts)
	require.NoError(t, err)

	// Cannot update PID filter when not running
	err = monitor.UpdatePIDFilter([]uint32{1234, 5678})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "not running")

	// Start monitor
	err = monitor.Start()
	require.NoError(t, err)

	// Update PID filter
	err = monitor.UpdatePIDFilter([]uint32{1234, 5678})
	assert.NoError(t, err)
	assert.Equal(t, []uint32{1234, 5678}, monitor.config.TracePIDs)

	stats := monitor.GetStats()
	assert.Equal(t, 2, stats.TracedPIDCount)

	// Cleanup
	monitor.Stop()
}

// TestEnableDisableProbeCategory tests dynamic probe control
func TestEnableDisableProbeCategory(t *testing.T) {
	config := DefaultCommonMonitorConfig()
	config.NetworkKprobePath = bpfAssetPath(t, "network_kprobe.o")
	opts := &options.Options{
		LogLevel: "debug",
	}

	monitor, err := NewCommonMonitor(config, opts)
	require.NoError(t, err)

	// Start monitor
	err = monitor.Start()
	require.NoError(t, err)
	defer monitor.Stop()

	// Disable network probes
	err = monitor.DisableProbeCategory("network")
	assert.NoError(t, err)
	assert.False(t, monitor.config.EnableNetwork)

	// Re-enable network probes
	err = monitor.EnableProbeCategory("network")
	assert.NoError(t, err)
	assert.True(t, monitor.config.EnableNetwork)

	// Test invalid category
	err = monitor.EnableProbeCategory("invalid")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "unknown probe category")

	err = monitor.DisableProbeCategory("invalid")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "unknown probe category")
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
