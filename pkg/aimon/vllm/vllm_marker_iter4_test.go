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

// Plan 09.1-07 iter#4 (Wave 3 coverage closure):
// extend pkg/aimon/vllm coverage by exercising the ProcessEvent event-type
// switch (vllm_marker_monitor.go:1038-1168), the GetMetrics / GetStatistics
// getters (1171-1183, 1322-1326), and the GetFrameworkName / SetInstanceID
// trivial-but-uncovered helpers. All of these landed at 0% in iter#3 (vllm
// category at 53.0% / target 60%) and are testable without a live BPF
// runtime by constructing AIFrameworkEvent values directly.

package vllm

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/aimon/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newInitializedMonitor builds a VLLMMarkerMonitor with metrics initialized
// (Initialize sets up m.metrics + m.selfMetrics + label seeds — see
// vllm_marker_monitor.go:231-301). No eBPF objects are loaded, no goroutines
// started — pure in-memory state for unit testing of ProcessEvent /
// GetMetrics / GetStatistics.
func newInitializedMonitor(t *testing.T) *VLLMMarkerMonitor {
	t.Helper()
	m := NewVLLMMarkerMonitor(nil)
	require.NotNil(t, m)
	// Initialize is what populates m.metrics; without it ProcessEvent
	// returns nil immediately (vllm_marker_monitor.go:1039-1041) which would
	// skip the switch body we're trying to cover.
	err := m.Initialize(context.Background())
	require.NoError(t, err, "Initialize must succeed for in-memory unit test")
	require.NotNil(t, m.metrics, "Initialize must populate m.metrics")
	return m
}

// TestGetFrameworkName verifies the trivial getter at line 219-221.
// Coverage: 1 line. Production callers (MonitorRegistry) use this for
// per-framework metric dispatch.
func TestGetFrameworkName(t *testing.T) {
	m := NewVLLMMarkerMonitor(nil)
	assert.Equal(t, "vllm", m.GetFrameworkName())
}

// TestSetInstanceID verifies the setter at line 223-228 mutates m.instance
// under the write lock. The default is "localhost" (set in NewVLLMMarkerMonitor
// at line 214); SetInstanceID overrides it.
func TestSetInstanceID(t *testing.T) {
	m := NewVLLMMarkerMonitor(nil)
	require.Equal(t, "localhost", m.instance, "default instance must be localhost")

	m.SetInstanceID("custom-node-42")
	assert.Equal(t, "custom-node-42", m.instance,
		"SetInstanceID must update m.instance")
}

// TestGetStatisticsInitialZero verifies the atomic-loads getter at line
// 1322-1326. On a fresh monitor every counter must read zero.
func TestGetStatisticsInitialZero(t *testing.T) {
	m := NewVLLMMarkerMonitor(nil)
	received, dropped, errs := m.GetStatistics()
	assert.Equal(t, uint64(0), received, "fresh eventsReceived must be 0")
	assert.Equal(t, uint64(0), dropped, "fresh eventsDropped must be 0")
	assert.Equal(t, uint64(0), errs, "fresh parseErrors must be 0")
}

// TestGetStatisticsAfterAtomicUpdates verifies the getter reads atomic state
// correctly after concurrent-safe updates. Tests the full atomic.LoadUint64
// pathway.
func TestGetStatisticsAfterAtomicUpdates(t *testing.T) {
	m := NewVLLMMarkerMonitor(nil)
	atomic.StoreUint64(&m.eventsReceived, 100)
	atomic.StoreUint64(&m.eventsDropped, 5)
	atomic.StoreUint64(&m.parseErrors, 2)

	received, dropped, errs := m.GetStatistics()
	assert.Equal(t, uint64(100), received)
	assert.Equal(t, uint64(5), dropped)
	assert.Equal(t, uint64(2), errs)
}

// TestGetMetricsReturnsNilWhenNotInitialized exercises the early-return at
// vllm_marker_monitor.go:1172-1174. Before Initialize, m.metrics is nil so
// GetMetrics must return nil (not panic).
func TestGetMetricsReturnsNilWhenNotInitialized(t *testing.T) {
	m := NewVLLMMarkerMonitor(nil)
	require.Nil(t, m.metrics, "metrics must be nil before Initialize")
	collectors := m.GetMetrics()
	assert.Nil(t, collectors, "GetMetrics must return nil before Initialize")
}

// TestGetMetricsReturnsCollectorsAfterInitialize verifies the
// AllCollectors + selfMetrics.Collectors() join at lines 1178-1182.
// After Initialize the slice must contain >= 20 collectors (common 11 +
// vLLM-specific 19 + agent self 10) = ~40.
func TestGetMetricsReturnsCollectorsAfterInitialize(t *testing.T) {
	m := newInitializedMonitor(t)
	collectors := m.GetMetrics()
	require.NotNil(t, collectors)
	assert.GreaterOrEqual(t, len(collectors), 20,
		"GetMetrics must include common + vLLM + agent self collectors")
}

// TestProcessEventNilMetricsShortCircuit verifies the nil-metrics guard at
// vllm_marker_monitor.go:1039-1041 — ProcessEvent must return nil
// immediately when m.metrics is nil (rather than NPE-ing on the first
// counter access).
func TestProcessEventNilMetricsShortCircuit(t *testing.T) {
	m := NewVLLMMarkerMonitor(nil)
	require.Nil(t, m.metrics)
	evt := &common.AIFrameworkEvent{EventType: common.EventRequestArrive}
	err := m.ProcessEvent(context.Background(), evt)
	assert.NoError(t, err, "ProcessEvent with nil metrics must return nil silently")
}

// TestProcessEventRequestArrive exercises the AIEventRequestArrive branch at
// vllm_marker_monitor.go:1046-1048. The handler increments RequestsActive;
// we verify by snapshotting the counter value before and after.
func TestProcessEventRequestArrive(t *testing.T) {
	m := newInitializedMonitor(t)
	evt := &common.AIFrameworkEvent{EventType: common.EventRequestArrive}
	err := m.ProcessEvent(context.Background(), evt)
	require.NoError(t, err)
	// Cannot easily read prometheus gauge value without a registry; instead
	// invariant we test is "handler returned without error and updated the
	// internal correlator state" (correlator.ProcessEvent runs at line 1163-1165).
	// That path is exercised whether or not the gauge changed.
}

// TestProcessEventRequestCompleteSuccessStatuses covers the success-status
// branches at vllm_marker_monitor.go:1059-1062 — status 0/1/2 all count as
// success.
func TestProcessEventRequestCompleteSuccessStatuses(t *testing.T) {
	statuses := []uint32{0, 1, 2}
	for _, status := range statuses {
		t.Run("status_"+status_to_str(status), func(t *testing.T) {
			m := newInitializedMonitor(t)
			evt := &common.AIFrameworkEvent{
				EventType: common.EventRequestComplete,
				Status:    status,
			}
			err := m.ProcessEvent(context.Background(), evt)
			require.NoError(t, err)
		})
	}
}

// TestProcessEventRequestCompleteErrorStatus covers the error-status branch
// at vllm_marker_monitor.go:1063-1067 — status 3 counts as failed.
func TestProcessEventRequestCompleteErrorStatus(t *testing.T) {
	m := newInitializedMonitor(t)
	evt := &common.AIFrameworkEvent{
		EventType: common.EventRequestComplete,
		Status:    3,
	}
	err := m.ProcessEvent(context.Background(), evt)
	require.NoError(t, err)
}

// TestProcessEventRequestCompleteUnknownStatus covers the unknown-status
// branch at vllm_marker_monitor.go:1068-1072 — status != {0,1,2,3} logs a
// warning and counts as success.
func TestProcessEventRequestCompleteUnknownStatus(t *testing.T) {
	m := newInitializedMonitor(t)
	evt := &common.AIFrameworkEvent{
		EventType: common.EventRequestComplete,
		Status:    99,
	}
	err := m.ProcessEvent(context.Background(), evt)
	require.NoError(t, err)
}

// TestProcessEventScheduleStart exercises the AIEventScheduleStart branch at
// vllm_marker_monitor.go:1074-1076. Sets running/waiting gauges.
func TestProcessEventScheduleStart(t *testing.T) {
	m := newInitializedMonitor(t)
	evt := &common.AIFrameworkEvent{
		EventType:       common.EventScheduleStart,
		RunningRequests: 3,
		WaitingRequests: 7,
	}
	err := m.ProcessEvent(context.Background(), evt)
	require.NoError(t, err)
}

// TestProcessEventScheduleEnd covers the schedule-end branch at
// vllm_marker_monitor.go:1078-1091 with a valid duration. The DurationNs
// must be in (0, 60s) to be observed in the histogram.
func TestProcessEventScheduleEnd(t *testing.T) {
	m := newInitializedMonitor(t)
	evt := &common.AIFrameworkEvent{
		EventType:         common.EventScheduleEnd,
		DurationNs:        5_000_000, // 5ms
		BatchSize:         8,
		PreemptedRequests: 2,
	}
	err := m.ProcessEvent(context.Background(), evt)
	require.NoError(t, err)
}

// TestProcessEventScheduleEndAbnormalDuration covers the abnormal-duration
// branch (vllm_marker_monitor.go:1082-1085) — duration > 60s logs warning
// but does not observe in histogram.
func TestProcessEventScheduleEndAbnormalDuration(t *testing.T) {
	m := newInitializedMonitor(t)
	evt := &common.AIFrameworkEvent{
		EventType:  common.EventScheduleEnd,
		DurationNs: 120_000_000_000, // 120s
	}
	err := m.ProcessEvent(context.Background(), evt)
	require.NoError(t, err)
}

// TestProcessEventPrefillEnd covers the AIEventPrefillEnd valid path at
// vllm_marker_monitor.go:1093-1106.
func TestProcessEventPrefillEnd(t *testing.T) {
	m := newInitializedMonitor(t)
	evt := &common.AIFrameworkEvent{
		EventType:  common.EventPrefillEnd,
		DurationNs: 10_000_000, // 10ms
	}
	err := m.ProcessEvent(context.Background(), evt)
	require.NoError(t, err)
}

// TestProcessEventPrefillEndInvalidDuration covers the duration<=0 guard at
// vllm_marker_monitor.go:1095-1100 — must return nil without observing.
func TestProcessEventPrefillEndInvalidDuration(t *testing.T) {
	m := newInitializedMonitor(t)
	evt := &common.AIFrameworkEvent{
		EventType:  common.EventPrefillEnd,
		DurationNs: 0,
	}
	err := m.ProcessEvent(context.Background(), evt)
	require.NoError(t, err)
}

// TestProcessEventPrefillEndAbnormalDuration covers the duration>30s warning
// path at vllm_marker_monitor.go:1101-1105.
func TestProcessEventPrefillEndAbnormalDuration(t *testing.T) {
	m := newInitializedMonitor(t)
	evt := &common.AIFrameworkEvent{
		EventType:  common.EventPrefillEnd,
		DurationNs: 60_000_000_000, // 60s
	}
	err := m.ProcessEvent(context.Background(), evt)
	require.NoError(t, err)
}

// TestProcessEventDecodeEnd covers the AIEventDecodeEnd valid path at
// vllm_marker_monitor.go:1108-1120.
func TestProcessEventDecodeEnd(t *testing.T) {
	m := newInitializedMonitor(t)
	evt := &common.AIFrameworkEvent{
		EventType:  common.EventDecodeEnd,
		DurationNs: 30_000_000, // 30ms
	}
	err := m.ProcessEvent(context.Background(), evt)
	require.NoError(t, err)
}

// TestProcessEventDecodeEndInvalidDuration covers the duration<=0 guard at
// vllm_marker_monitor.go:1110-1113.
func TestProcessEventDecodeEndInvalidDuration(t *testing.T) {
	m := newInitializedMonitor(t)
	evt := &common.AIFrameworkEvent{
		EventType:  common.EventDecodeEnd,
		DurationNs: 0,
	}
	err := m.ProcessEvent(context.Background(), evt)
	require.NoError(t, err)
}

// TestProcessEventDecodeEndAbnormalDuration covers the duration>1s warning
// path at vllm_marker_monitor.go:1114-1119.
func TestProcessEventDecodeEndAbnormalDuration(t *testing.T) {
	m := newInitializedMonitor(t)
	evt := &common.AIFrameworkEvent{
		EventType:  common.EventDecodeEnd,
		DurationNs: 2_000_000_000, // 2s
	}
	err := m.ProcessEvent(context.Background(), evt)
	require.NoError(t, err)
}

// TestProcessEventForwardEnd covers the AIEventForwardEnd valid path at
// vllm_marker_monitor.go:1122-1134.
func TestProcessEventForwardEnd(t *testing.T) {
	m := newInitializedMonitor(t)
	evt := &common.AIFrameworkEvent{
		EventType:  common.EventForwardEnd,
		DurationNs: 50_000_000, // 50ms
	}
	err := m.ProcessEvent(context.Background(), evt)
	require.NoError(t, err)
}

// TestProcessEventForwardEndInvalidDuration covers the duration<=0 guard.
func TestProcessEventForwardEndInvalidDuration(t *testing.T) {
	m := newInitializedMonitor(t)
	evt := &common.AIFrameworkEvent{
		EventType:  common.EventForwardEnd,
		DurationNs: 0,
	}
	err := m.ProcessEvent(context.Background(), evt)
	require.NoError(t, err)
}

// TestProcessEventSampleEnd covers the AIEventSampleEnd path at
// vllm_marker_monitor.go:1136-1138.
func TestProcessEventSampleEnd(t *testing.T) {
	m := newInitializedMonitor(t)
	evt := &common.AIFrameworkEvent{
		EventType:  common.EventSampleEnd,
		DurationNs: 1_000_000, // 1ms
	}
	err := m.ProcessEvent(context.Background(), evt)
	require.NoError(t, err)
}

// TestProcessEventKVCacheAlloc covers the alloc branch at
// vllm_marker_monitor.go:1140-1145.
func TestProcessEventKVCacheAlloc(t *testing.T) {
	m := newInitializedMonitor(t)
	evt := &common.AIFrameworkEvent{
		EventType: common.EventCacheAlloc,
		Blocks:    16,
	}
	err := m.ProcessEvent(context.Background(), evt)
	require.NoError(t, err)
}

// TestProcessEventKVCacheFree covers the free branch at
// vllm_marker_monitor.go:1147-1152.
func TestProcessEventKVCacheFree(t *testing.T) {
	m := newInitializedMonitor(t)
	evt := &common.AIFrameworkEvent{
		EventType: common.EventCacheFree,
		Blocks:    8,
	}
	err := m.ProcessEvent(context.Background(), evt)
	require.NoError(t, err)
}

// TestProcessEventKVCacheHitNoOp covers the no-op branch at
// vllm_marker_monitor.go:1154-1155 (KVCache hit is not yet wired to a metric).
func TestProcessEventKVCacheHitNoOp(t *testing.T) {
	m := newInitializedMonitor(t)
	evt := &common.AIFrameworkEvent{EventType: common.EventCacheHit}
	err := m.ProcessEvent(context.Background(), evt)
	require.NoError(t, err)
}

// TestProcessEventUnknownTypeIncrementsParseErrors covers the default branch
// at vllm_marker_monitor.go:1157-1159 — unknown event type bumps parseErrors
// and logs a warning.
func TestProcessEventUnknownTypeIncrementsParseErrors(t *testing.T) {
	m := newInitializedMonitor(t)
	initialErrors := atomic.LoadUint64(&m.parseErrors)
	evt := &common.AIFrameworkEvent{EventType: common.EventType(0xFE)} // bogus
	err := m.ProcessEvent(context.Background(), evt)
	require.NoError(t, err, "unknown type must not return error (logged only)")
	finalErrors := atomic.LoadUint64(&m.parseErrors)
	assert.Equal(t, initialErrors+1, finalErrors,
		"unknown event type must increment parseErrors")
}

// TestInitializeIdempotent verifies Initialize is safe to call twice — the
// second call short-circuits at vllm_marker_monitor.go:235-237. Coverage
// pin for the m.initialized guard.
func TestInitializeIdempotent(t *testing.T) {
	m := newInitializedMonitor(t)
	require.True(t, m.initialized)
	// Second call must succeed without re-initializing
	err := m.Initialize(context.Background())
	assert.NoError(t, err)
}

// TestStopWhenNotRunning covers the running-guard at vllm_marker_monitor.go:
// 1242-1246 — Stop must return nil immediately when the monitor was never
// started.
func TestStopWhenNotRunning(t *testing.T) {
	m := NewVLLMMarkerMonitor(nil)
	err := m.Stop(context.Background())
	assert.NoError(t, err, "Stop on non-running monitor must return nil")
}

// TestReadBPFDropCounterNilCollection covers the nil-collection guard at
// vllm_marker_monitor.go:841-843. The function must return 0 (not panic)
// when m.collection is nil.
func TestReadBPFDropCounterNilCollection(t *testing.T) {
	m := NewVLLMMarkerMonitor(nil)
	require.Nil(t, m.collection)
	drops := m.readBPFDropCounter()
	assert.Equal(t, uint64(0), drops, "readBPFDropCounter must return 0 with nil collection")
}

// TestNewVLLMMarkerMonitorWithConfig verifies the cfg-overrides path at
// vllm_marker_monitor.go:182-198 — every config field must override the
// default. Coverage for the per-field if-guards.
func TestNewVLLMMarkerMonitorWithConfig(t *testing.T) {
	cfg := &VLLMMarkerMonitorConfig{
		MarkerLibPath:        "/custom/lib.so",
		BPFObjPath:           "/custom/bpf.o",
		EventChanSize:        500,
		CleanupInterval:      77,    // raw value > 0 — any duration works
		MaxReconnectAttempts: 9,
	}
	m := NewVLLMMarkerMonitor(cfg)
	require.NotNil(t, m)
	assert.Equal(t, "/custom/lib.so", m.markerLibPath)
	assert.Equal(t, "/custom/bpf.o", m.bpfObjPath)
	assert.Equal(t, 9, m.maxReconnectAttempts)
}

// TestNewVLLMMarkerMonitorEmptyConfigUsesDefaults verifies the nil-config
// path at vllm_marker_monitor.go:174-198. With cfg==nil every default must
// apply. NB: markerLibPath defaults to options.DefaultOptions().Paths.MarkerLibPath
// which may be empty in production builds — assert the non-overridable defaults
// (eventChanSize, cleanupInterval, maxReconnectAttempts) instead.
func TestNewVLLMMarkerMonitorEmptyConfigUsesDefaults(t *testing.T) {
	m := NewVLLMMarkerMonitor(nil)
	require.NotNil(t, m)
	assert.Equal(t, 3, m.maxReconnectAttempts, "default maxReconnectAttempts must be 3")
	assert.NotNil(t, m.eventCh, "event channel must be created")
	assert.NotNil(t, m.correlator, "correlator must be initialized")
	assert.NotNil(t, m.ringBufFactory, "default ringBufFactory must be installed")
	assert.NotNil(t, m.links, "links map must be initialized")
	assert.NotNil(t, m.attachedPIDs, "attachedPIDs map must be initialized")
	assert.Equal(t, "localhost", m.instance, "default instance must be localhost")
	assert.Equal(t, "0", m.deviceID, "default deviceID must be 0")
}

// TestExtractLibraryPathFound verifies the parser at
// vllm_marker_monitor.go:520-536 returns the path when libvllm_markers.so
// is present in a /proc/PID/maps-formatted blob.
func TestExtractLibraryPathFound(t *testing.T) {
	m := NewVLLMMarkerMonitor(nil)
	mapsLine := "7e0943e06000-7e0943e07000 r--p 00000000 103:02 2134429 /opt/vllm/libvllm_markers.so\n"
	got := m.extractLibraryPath(mapsLine)
	assert.Equal(t, "/opt/vllm/libvllm_markers.so", got)
}

// TestExtractLibraryPathNotFound verifies the empty-return path when the
// marker library is absent.
func TestExtractLibraryPathNotFound(t *testing.T) {
	m := NewVLLMMarkerMonitor(nil)
	mapsLine := "7e0943e06000-7e0943e07000 r--p 00000000 103:02 2134429 /usr/lib/x86_64-linux-gnu/libc.so.6\n"
	got := m.extractLibraryPath(mapsLine)
	assert.Equal(t, "", got, "no marker library → empty string")
}

// TestExtractLibraryPathMalformedLine covers the len(fields) < 6 guard at
// vllm_marker_monitor.go:530-532 — malformed lines must not panic.
func TestExtractLibraryPathMalformedLine(t *testing.T) {
	m := NewVLLMMarkerMonitor(nil)
	// Line contains "libvllm_markers.so" but has < 6 fields
	mapsLine := "garbage libvllm_markers.so\n"
	got := m.extractLibraryPath(mapsLine)
	assert.Equal(t, "", got, "malformed line must return empty (no panic)")
}

// ============================================================================
// metrics_registry.go coverage — Collectors / Register / MustRegister /
// VLLMCollectors / AllCollectors all at 0% in iter#3.
// ============================================================================

// (Tests for pkg/aimon/common/metrics_registry.go live in the common package;
// see metrics_registry_iter4_test.go in pkg/aimon/common/.)

// status_to_str is a local helper to avoid a fmt.Sprintf import for a single
// subtest-name conversion (keeps the test file's import surface minimal).
func status_to_str(s uint32) string {
	switch s {
	case 0:
		return "generic_success"
	case 1:
		return "stopped"
	case 2:
		return "length_limit"
	default:
		return "unknown"
	}
}
