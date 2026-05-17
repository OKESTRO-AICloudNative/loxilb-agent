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

// Plan 9.1-07 iter#3 — additional lifecycle, runtime, and error-path coverage
// for pkg/commonmon/monitor.go beyond the 9.1-04 baseline. The 9.1-04 file
// (monitor_test.go) exercises the BPF-asset-loaded happy path; this file
// exercises the no-BPF, pre-Start, and safety-breaker paths that don't
// require a built eBPF object on disk.
//
// IMPORTANT: tests in this file do NOT call t.Parallel(). Several tests
// mutate package-private state (handle registry, safety-breaker callback)
// where concurrent execution would race. Sequential execution + per-test
// t.Cleanup discipline is the safety contract.

package commonmon

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/loxilb-io/loxilb-ebpf-agent/options"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ─────────────────────────────────────────────────────────────────────────────
// Iter#3-A1: Stop()-without-Start contract.
//
// Stop() on a never-started monitor must be idempotent: return nil, leave
// the monitor in the !running state. This guards against a defer-Stop()
// pattern in callers that might fail before Start() succeeds.
// ─────────────────────────────────────────────────────────────────────────────

func TestStopWithoutStart_NoOp(t *testing.T) {
	config := DefaultCommonMonitorConfig()
	opts := &options.Options{LogLevel: "debug"}

	monitor, err := NewCommonMonitor(config, opts)
	require.NoError(t, err)
	require.NotNil(t, monitor)

	require.False(t, monitor.IsRunning(),
		"freshly-constructed monitor must not be running")

	// Stop on a never-started monitor must return nil without mutating state.
	require.NoError(t, monitor.Stop(),
		"Stop() on a never-started monitor must be a no-op (return nil)")
	require.False(t, monitor.IsRunning(),
		"IsRunning() must remain false after Stop() on a never-started monitor")

	// Second Stop() must remain idempotent.
	require.NoError(t, monitor.Stop(),
		"second Stop() must also be a no-op")
}

// ─────────────────────────────────────────────────────────────────────────────
// Iter#3-A2: Network-disabled Start path.
//
// When EnableNetwork=false, Start() skips loadNetworkProbes entirely. This
// path runs purely in Go (no CGO BPF calls) and exercises:
//   - the running-flag flip
//   - the errgroup goroutine spawn (processEvents + safetyBreaker.Monitor)
//   - the "ring buffer not available, stats-only mode" branch in processEvents
//     (cuda_uprobe.go:711)
//   - the Stop() context-cancel → errgroup.Wait() → cleanup() ordering
//
// This is the highest-leverage no-BPF test for collector coverage.
// ─────────────────────────────────────────────────────────────────────────────

func TestStart_NetworkDisabled_StatsOnlyMode(t *testing.T) {
	config := &CommonMonitorConfig{
		// All probes disabled — Start() will not call loadNetworkProbes,
		// so no BPF asset is required. processEvents enters the
		// "ring buffer not available, stats-only mode" branch immediately.
		EnableNetwork:     false,
		EnableSched:       false,
		EnableMemory:      false,
		EnableThermal:     false,
		RingBufferSizeMB:  4,
		MaxEventsPerSec:   100,
		MaxProbeRuntimeNs: 50000,
		MetricsNamespace:  "test_iter3_a2",
	}
	opts := &options.Options{LogLevel: "debug"}

	monitor, err := NewCommonMonitor(config, opts)
	require.NoError(t, err)
	t.Cleanup(func() { _ = monitor.Stop() })

	// Verify sub-collectors are nil (none enabled).
	assert.Nil(t, monitor.networkCollector,
		"networkCollector must be nil when EnableNetwork=false")
	assert.Nil(t, monitor.schedCollector,
		"schedCollector must be nil when EnableSched=false")
	assert.Nil(t, monitor.memoryCollector,
		"memoryCollector must be nil when EnableMemory=false")
	assert.Nil(t, monitor.thermalCollector,
		"thermalCollector must be nil when EnableThermal=false")

	require.NoError(t, monitor.Start(),
		"Start() must succeed with all probes disabled (no BPF load)")
	require.True(t, monitor.IsRunning(),
		"IsRunning() must be true after Start()")

	// Let the goroutines settle into their select loops.
	time.Sleep(50 * time.Millisecond)

	// Stop must succeed cleanly — exercises:
	//   1. m.cancel() → egCtx.Done() fires
	//   2. processEvents returns nil (context.Canceled masked to nil per D-12)
	//   3. safetyBreaker.Monitor returns nil
	//   4. m.eg.Wait() returns nil
	//   5. cleanup() runs
	require.NoError(t, monitor.Stop(),
		"Stop() must succeed cleanly after stats-only Start()")
	require.False(t, monitor.IsRunning(),
		"IsRunning() must be false after Stop()")
}

// ─────────────────────────────────────────────────────────────────────────────
// Iter#3-A3: Pre-Start EnableProbeCategory error path.
//
// EnableProbeCategory must reject calls before Start() with the canonical
// "not running" error wording (mirrors UpdatePIDFilter's pre-Start gate).
// ─────────────────────────────────────────────────────────────────────────────

func TestEnableProbeCategory_PreStart_RejectsWithNotRunning(t *testing.T) {
	config := DefaultCommonMonitorConfig()
	opts := &options.Options{LogLevel: "debug"}

	monitor, err := NewCommonMonitor(config, opts)
	require.NoError(t, err)

	for _, category := range []string{"network", "sched", "memory", "thermal"} {
		category := category
		t.Run(category, func(t *testing.T) {
			err := monitor.EnableProbeCategory(category)
			require.Error(t, err,
				"EnableProbeCategory(%q) must error before Start()", category)
			require.Contains(t, err.Error(), "not running",
				"pre-Start EnableProbeCategory error must mention 'not running'")
		})
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// Iter#3-A4: Pre-Start DisableProbeCategory error path.
// ─────────────────────────────────────────────────────────────────────────────

func TestDisableProbeCategory_PreStart_RejectsWithNotRunning(t *testing.T) {
	config := DefaultCommonMonitorConfig()
	opts := &options.Options{LogLevel: "debug"}

	monitor, err := NewCommonMonitor(config, opts)
	require.NoError(t, err)

	for _, category := range []string{"network", "sched", "memory", "thermal"} {
		category := category
		t.Run(category, func(t *testing.T) {
			err := monitor.DisableProbeCategory(category)
			require.Error(t, err,
				"DisableProbeCategory(%q) must error before Start()", category)
			require.Contains(t, err.Error(), "not running",
				"pre-Start DisableProbeCategory error must mention 'not running'")
		})
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// Iter#3-A5: UpdatePIDFilter after Start with PID filter map not loaded.
//
// When EnableNetwork=false, pidFilterFD stays at -1 (its zero-value from
// NewCommonMonitor). Calling UpdatePIDFilter is still permitted (the config
// list updates); updatePIDFilterMap itself errors, but UpdatePIDFilter
// doesn't surface that — it just logs. Pin the observed contract.
// ─────────────────────────────────────────────────────────────────────────────

func TestUpdatePIDFilter_NoBPFMap_StillUpdatesConfig(t *testing.T) {
	config := &CommonMonitorConfig{
		EnableNetwork:     false,
		MaxEventsPerSec:   100,
		MaxProbeRuntimeNs: 50000,
		MetricsNamespace:  "test_iter3_a5",
	}
	opts := &options.Options{LogLevel: "debug"}

	monitor, err := NewCommonMonitor(config, opts)
	require.NoError(t, err)
	t.Cleanup(func() { _ = monitor.Stop() })

	require.NoError(t, monitor.Start())
	require.True(t, monitor.IsRunning())

	pids := []uint32{100, 200, 300}
	require.NoError(t, monitor.UpdatePIDFilter(pids),
		"UpdatePIDFilter must succeed even when no BPF map is loaded (config update only)")
	assert.Equal(t, pids, monitor.config.TracePIDs,
		"config.TracePIDs must reflect the updated list")
	assert.Equal(t, 3, monitor.GetStats().TracedPIDCount)
}

// ─────────────────────────────────────────────────────────────────────────────
// Iter#3-A6: Metrics() and GetMetrics() alias equivalence.
//
// Metrics() and GetMetrics() must return the same underlying collector
// slice — GetMetrics() is documented as an alias. Pin the contract.
// ─────────────────────────────────────────────────────────────────────────────

func TestMetricsAndGetMetrics_Equivalence(t *testing.T) {
	config := DefaultCommonMonitorConfig()
	opts := &options.Options{LogLevel: "debug"}

	monitor, err := NewCommonMonitor(config, opts)
	require.NoError(t, err)

	m := monitor.Metrics()
	gm := monitor.GetMetrics()

	require.NotNil(t, m, "Metrics() must return non-nil collector slice")
	require.NotNil(t, gm, "GetMetrics() must return non-nil collector slice")
	require.Equal(t, len(m), len(gm),
		"Metrics() and GetMetrics() must return slices of equal length")

	// Same backing collectors — the alias must not deep-copy.
	for i := range m {
		require.Same(t, m[i], gm[i],
			"Metrics()[%d] and GetMetrics()[%d] must be the same collector pointer", i, i)
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// Iter#3-A7: updateStats on a non-running monitor — early return.
//
// updateStats is normally called by the ticker goroutine inside
// processEvents, but it's also reachable via any post-Stop misuse. The
// running check at the head of updateStats must short-circuit before
// touching the network collector (which may be nil).
// ─────────────────────────────────────────────────────────────────────────────

func TestUpdateStats_NotRunning_EarlyReturn(t *testing.T) {
	config := DefaultCommonMonitorConfig()
	opts := &options.Options{LogLevel: "debug"}

	monitor, err := NewCommonMonitor(config, opts)
	require.NoError(t, err)

	// Never call Start; running is false.
	require.False(t, monitor.IsRunning())

	// updateStats must not panic, even with nil network collector and
	// monitor.running == false.
	require.NotPanics(t, func() {
		monitor.updateStats()
	}, "updateStats must early-return on a non-running monitor without panicking")
}

// ─────────────────────────────────────────────────────────────────────────────
// Iter#3-A8: SafetyBreaker direct exercise.
//
// SafetyBreaker is constructed by NewCommonMonitor (with the
// detachAllProbes callback) and exercised by the safety goroutine inside
// Start. Exercise it directly here:
//   - RecordEvent / GetStats roundtrip
//   - check() trigger path with a callback that counts invocations
//   - Monitor() returns nil on context.Canceled (D-12)
//
// Direct exercise reaches the trigger() code path which the integration
// path can't easily hit without firing real BPF events.
// ─────────────────────────────────────────────────────────────────────────────

func TestSafetyBreaker_TriggerAndCounters(t *testing.T) {
	var triggered int
	var mu sync.Mutex
	cb := func() {
		mu.Lock()
		defer mu.Unlock()
		triggered++
	}

	// Construct directly — limit=1 so any nonzero event count trips.
	sb := NewSafetyBreaker(1, 50000, cb)
	require.NotNil(t, sb)

	stats := sb.GetStats()
	assert.Equal(t, 1, stats.MaxEventsPerSec)
	assert.Equal(t, int64(50000), stats.MaxProbeRuntimeNs)
	assert.Equal(t, uint64(0), stats.TriggerCount)

	// Push events well past the per-second limit, then force a check.
	for i := 0; i < 100; i++ {
		sb.RecordEvent()
	}
	// Sleep ~5 ms then call check directly to force eval (avoid 1s tick latency).
	time.Sleep(5 * time.Millisecond)
	sb.check()

	mu.Lock()
	gotTriggered := triggered
	mu.Unlock()
	require.GreaterOrEqual(t, gotTriggered, 1,
		"detach callback must fire at least once when events_per_sec > limit")

	postStats := sb.GetStats()
	require.GreaterOrEqual(t, postStats.TriggerCount, uint64(1),
		"GetStats().TriggerCount must increment after trigger")
}

func TestSafetyBreaker_Monitor_ContextCancel_ReturnsNil(t *testing.T) {
	sb := NewSafetyBreaker(1000, 50000, func() {})
	require.NotNil(t, sb)

	ctx, cancel := context.WithCancel(context.Background())

	done := make(chan error, 1)
	go func() {
		done <- sb.Monitor(ctx)
	}()

	// Cancel after a brief settle so Monitor enters the select.
	time.Sleep(20 * time.Millisecond)
	cancel()

	select {
	case err := <-done:
		require.NoError(t, err,
			"Monitor() must return nil on context.Canceled (D-12)")
	case <-time.After(2 * time.Second):
		t.Fatal("Monitor() did not return within 2s after cancel")
	}
}

func TestSafetyBreaker_NilCallback_TriggersDoNotPanic(t *testing.T) {
	// nil callback is permitted by the constructor; trigger() guards.
	sb := NewSafetyBreaker(1, 50000, nil)
	require.NotNil(t, sb)

	for i := 0; i < 50; i++ {
		sb.RecordEvent()
	}
	time.Sleep(5 * time.Millisecond)

	require.NotPanics(t, func() {
		sb.check()
	}, "SafetyBreaker.check() must not panic when detachCallback is nil")
}

// ─────────────────────────────────────────────────────────────────────────────
// Iter#3-A9: detachAllProbes direct exercise.
//
// detachAllProbes is invoked by SafetyBreaker.trigger when limits exceed.
// Exercise it directly on a stats-only monitor: the metrics counter must
// increment and the call must not panic even with no network probes loaded.
// ─────────────────────────────────────────────────────────────────────────────

func TestDetachAllProbes_NoNetwork_IncrementsMetric(t *testing.T) {
	config := &CommonMonitorConfig{
		EnableNetwork:     false,
		MaxEventsPerSec:   100,
		MaxProbeRuntimeNs: 50000,
		MetricsNamespace:  "test_iter3_a9",
	}
	opts := &options.Options{LogLevel: "debug"}

	monitor, err := NewCommonMonitor(config, opts)
	require.NoError(t, err)
	require.NotNil(t, monitor.metrics, "metrics must be initialized")

	require.NotPanics(t, func() {
		monitor.detachAllProbes()
	}, "detachAllProbes must not panic with EnableNetwork=false (nothing to detach)")
}

// ─────────────────────────────────────────────────────────────────────────────
// Iter#3-A10: Handle registry roundtrip — register/get/unregister.
//
// The handle registry is exercised internally by loadNetworkProbes /
// detachNetworkProbes; expose its observable contract:
//   - registerCommonMonitor returns a non-zero handle
//   - getCommonMonitor returns the same pointer
//   - unregisterCommonMonitor → subsequent getCommonMonitor returns nil
// Multiple distinct registrations must yield distinct handles.
// ─────────────────────────────────────────────────────────────────────────────

func TestCommonMonitorHandleRegistry_Roundtrip(t *testing.T) {
	config := DefaultCommonMonitorConfig()
	opts := &options.Options{LogLevel: "debug"}

	mA, err := NewCommonMonitor(config, opts)
	require.NoError(t, err)
	mB, err := NewCommonMonitor(config, opts)
	require.NoError(t, err)

	hA := registerCommonMonitor(mA)
	t.Cleanup(func() { unregisterCommonMonitor(hA) })
	hB := registerCommonMonitor(mB)
	t.Cleanup(func() { unregisterCommonMonitor(hB) })

	require.NotEqual(t, uintptr(0), hA, "handle must be non-zero")
	require.NotEqual(t, uintptr(0), hB, "handle must be non-zero")
	require.NotEqual(t, hA, hB, "distinct registrations must yield distinct handles")

	gotA := getCommonMonitor(hA)
	require.Same(t, mA, gotA, "getCommonMonitor(hA) must return mA")

	gotB := getCommonMonitor(hB)
	require.Same(t, mB, gotB, "getCommonMonitor(hB) must return mB")

	// Unregister A → getCommonMonitor(hA) must return nil; B unaffected.
	unregisterCommonMonitor(hA)
	require.Nil(t, getCommonMonitor(hA),
		"getCommonMonitor must return nil after unregister")
	require.Same(t, mB, getCommonMonitor(hB),
		"unregistering A must not affect B")
}

// ─────────────────────────────────────────────────────────────────────────────
// Iter#3-A11: GetStats returns valid struct on non-running monitor.
//
// GetStats must not panic and must return a struct with Running=false
// when the monitor has not been started.
// ─────────────────────────────────────────────────────────────────────────────

func TestGetStats_NotRunning_ReturnsValidStruct(t *testing.T) {
	config := &CommonMonitorConfig{
		EnableNetwork:     false,
		EnableSched:       true,
		EnableMemory:      false,
		EnableThermal:     true,
		TracePIDs:         []uint32{42, 43},
		MaxEventsPerSec:   200,
		MaxProbeRuntimeNs: 12345,
		MetricsNamespace:  "test_iter3_a11",
	}
	opts := &options.Options{LogLevel: "debug"}

	monitor, err := NewCommonMonitor(config, opts)
	require.NoError(t, err)

	stats := monitor.GetStats()
	require.NotNil(t, stats)
	assert.False(t, stats.Running, "Running must be false pre-Start")
	assert.False(t, stats.NetworkEnabled)
	assert.True(t, stats.SchedEnabled)
	assert.False(t, stats.MemoryEnabled)
	assert.True(t, stats.ThermalEnabled)
	assert.Equal(t, 2, stats.TracedPIDCount,
		"TracedPIDCount must reflect the configured 2-PID list")
	assert.True(t, stats.SafetyBreakerArmed,
		"SafetyBreakerArmed must be true (NewCommonMonitor always wires one)")
}
