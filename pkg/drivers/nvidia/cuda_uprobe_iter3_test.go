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

// Plan 9.1-07 iter#3 — runtime path coverage for pkg/drivers/nvidia/cuda_uprobe.go
// beyond the 9.1-03 baseline. The 9.1-03 file (cuda_uprobe_test.go) exercises
// the load/attach/parse seams via var-injection; this file exercises
// processEvent (the pure-Go event dispatcher), the getters, Stop()
// lifecycle, ConfigureKernelMetrics, closeLinksParallel, and the
// per-event-type payload-decode branches of parseEventFromBytes.
//
// All tests run without CAP_BPF or a CUDA toolchain because processEvent and
// parseEventFromBytes operate on Go data structures only — no kernel
// interaction. This is the highest-leverage no-eBPF lift for plugin coverage.
//
// IMPORTANT: tests do NOT call t.Parallel(). The cuda_uprobe.go package
// uses package-private vars (ebpfLoad/ebpfLoadObjects/linkOpenExe/ringbufNewReader)
// already swapped by sibling tests; sequential execution prevents shared-var
// races.

package nvidia

import (
	"bytes"
	"context"
	"encoding/binary"
	"testing"
	"time"

	"github.com/cilium/ebpf/link"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	gpumon "github.com/loxilb-io/loxilb-ebpf-agent/pkg/gpumon"
)

// ─────────────────────────────────────────────────────────────────────────────
// Iter#3-B1..B8: processEvent dispatcher — per-event-type semantics.
//
// processEvent (cuda_uprobe.go:769) is the pure-Go event dispatcher that
// updates m.processStats and m.allocations based on event.Header.EventType.
// Every branch is reachable from a fully-constructed CUDAUprobeMonitor
// regardless of eBPF state — no Start, no uprobe attach required.
//
// Helper newProcessEventMonitor returns a zero-state monitor suitable for
// driving processEvent calls. We deliberately skip NewCUDAUprobeMonitor
// here because it scans /proc and EvalSymlinks; constructing the struct
// directly is faster, deterministic, and exercises the same dispatcher.
// ─────────────────────────────────────────────────────────────────────────────

func newProcessEventMonitor(t *testing.T) *CUDAUprobeMonitor {
	t.Helper()
	return &CUDAUprobeMonitor{
		events:       make(chan *CUDATraceEvent, 16),
		processStats: make(map[uint32]*gpumon.CUDAProcessStats),
		allocations:  make(map[uint64]*MemAllocInfo),
		stopCh:       make(chan struct{}),
		links:        make([]link.Link, 0),
	}
}

// Iter#3-B1: Malloc + Free roundtrip — stats accumulate, allocation tracked,
// then released.
func TestProcessEvent_MallocFreeRoundtrip(t *testing.T) {
	m := newProcessEventMonitor(t)

	mallocEvt := &CUDATraceEvent{
		Header: CUDATraceEventHeader{
			TimestampNs: 1_000_000_000,
			EventType:   CUDAEventMalloc,
			PID:         12345,
			TID:         12346,
			DeviceID:    0,
		},
		Memory: MemoryEventData{
			Ptr:  0xdeadbeef,
			Size: 1024 * 1024, // 1 MiB
		},
	}
	m.processEvent(mallocEvt)

	stats := m.processStats[12345]
	require.NotNil(t, stats, "process stats must exist after Malloc")
	assert.Equal(t, uint64(1), stats.AllocCount)
	assert.Equal(t, uint64(1024*1024), stats.TotalAllocBytes)
	assert.Equal(t, uint64(1024*1024), stats.ActiveAllocBytes)

	info, ok := m.allocations[0xdeadbeef]
	require.True(t, ok, "allocation must be tracked by ptr")
	assert.Equal(t, uint64(1024*1024), info.Size)
	assert.Equal(t, uint32(12345), info.PID)

	// Free the allocation — Active drops to 0, allocations map cleared.
	freeEvt := &CUDATraceEvent{
		Header: CUDATraceEventHeader{
			TimestampNs: 2_000_000_000,
			EventType:   CUDAEventFree,
			PID:         12345,
			TID:         12346,
			DeviceID:    0,
		},
		Memory: MemoryEventData{
			Ptr: 0xdeadbeef,
		},
	}
	m.processEvent(freeEvt)

	stats = m.processStats[12345]
	require.NotNil(t, stats)
	assert.Equal(t, uint64(1), stats.FreeCount)
	assert.Equal(t, uint64(1024*1024), stats.TotalFreeBytes)
	assert.Equal(t, uint64(0), stats.ActiveAllocBytes,
		"ActiveAllocBytes must be 0 after Free")

	_, ok = m.allocations[0xdeadbeef]
	assert.False(t, ok, "allocation must be removed from tracking after Free")
}

// Iter#3-B2: MallocAsync + MallocHost variants share the same alloc path.
func TestProcessEvent_MallocVariants(t *testing.T) {
	m := newProcessEventMonitor(t)

	cases := []CUDATraceEventType{
		CUDAEventMallocAsync, CUDAEventMallocHost,
	}
	for i, evtType := range cases {
		ptr := uint64(0x1000) + uint64(i)*0x100
		evt := &CUDATraceEvent{
			Header: CUDATraceEventHeader{
				EventType: evtType,
				PID:       9999,
				DeviceID:  0,
			},
			Memory: MemoryEventData{
				Ptr:  ptr,
				Size: 512,
			},
		}
		m.processEvent(evt)
	}

	stats := m.processStats[9999]
	require.NotNil(t, stats)
	assert.Equal(t, uint64(2), stats.AllocCount,
		"Async and Host malloc variants must increment AllocCount")
	assert.Equal(t, uint64(1024), stats.TotalAllocBytes)
}

// Iter#3-B3: FreeAsync + FreeHost variants share the same free path.
func TestProcessEvent_FreeVariants(t *testing.T) {
	m := newProcessEventMonitor(t)

	// Pre-seed allocations so Free has something to consume.
	m.allocations[0x2000] = &MemAllocInfo{Size: 100, PID: 8888}
	m.allocations[0x2100] = &MemAllocInfo{Size: 200, PID: 8888}

	for i, evtType := range []CUDATraceEventType{
		CUDAEventFreeAsync, CUDAEventFreeHost,
	} {
		ptr := uint64(0x2000) + uint64(i)*0x100
		evt := &CUDATraceEvent{
			Header: CUDATraceEventHeader{
				EventType: evtType,
				PID:       8888,
				DeviceID:  0,
			},
			Memory: MemoryEventData{Ptr: ptr},
		}
		m.processEvent(evt)
	}

	stats := m.processStats[8888]
	require.NotNil(t, stats)
	assert.Equal(t, uint64(2), stats.FreeCount)
	assert.Equal(t, uint64(300), stats.TotalFreeBytes,
		"both pre-seeded allocs sum (100+200) must be tracked as Freed")
	assert.Empty(t, m.allocations,
		"allocations map must be empty after Freeing both ptrs")
}

// Iter#3-B4: Free of an unknown pointer — increments FreeCount but no
// TotalFreeBytes (the if-exists branch at cuda_uprobe.go:870).
func TestProcessEvent_FreeUnknownPtr_CountsButNoBytes(t *testing.T) {
	m := newProcessEventMonitor(t)

	freeEvt := &CUDATraceEvent{
		Header: CUDATraceEventHeader{
			EventType: CUDAEventFree,
			PID:       7777,
		},
		Memory: MemoryEventData{Ptr: 0xBADBADBAD}, // ptr never seen by Malloc
	}
	m.processEvent(freeEvt)

	stats := m.processStats[7777]
	require.NotNil(t, stats)
	assert.Equal(t, uint64(1), stats.FreeCount,
		"FreeCount must increment even on unknown ptr")
	assert.Equal(t, uint64(0), stats.TotalFreeBytes,
		"TotalFreeBytes must NOT increment when ptr is unknown")
}

// Iter#3-B5: Memcpy H2D/D2H/D2D directional accounting.
func TestProcessEvent_MemcpyDirections(t *testing.T) {
	m := newProcessEventMonitor(t)

	cases := []struct {
		kind     CUDAMemcpyKind
		count    uint64
		fieldRef func(*gpumon.CUDAProcessStats) uint64
		desc     string
	}{
		{CUDAMemcpyHostToDevice, 100, func(s *gpumon.CUDAProcessStats) uint64 { return s.MemcpyH2DBytes }, "H2D"},
		{CUDAMemcpyDeviceToHost, 200, func(s *gpumon.CUDAProcessStats) uint64 { return s.MemcpyD2HBytes }, "D2H"},
		{CUDAMemcpyDeviceToDevice, 300, func(s *gpumon.CUDAProcessStats) uint64 { return s.MemcpyD2DBytes }, "D2D"},
	}
	for _, tc := range cases {
		evt := &CUDATraceEvent{
			Header: CUDATraceEventHeader{
				EventType: CUDAEventMemcpy,
				PID:       6666,
			},
			Memcpy: MemcpyEventData{
				Kind:  tc.kind,
				Count: tc.count,
			},
		}
		m.processEvent(evt)
	}

	stats := m.processStats[6666]
	require.NotNil(t, stats)
	for _, tc := range cases {
		assert.Equal(t, tc.count, tc.fieldRef(stats),
			"Memcpy %s bytes must accumulate to its dedicated field", tc.desc)
	}

	// MemcpyAsync uses the same dispatch branch.
	asyncEvt := &CUDATraceEvent{
		Header: CUDATraceEventHeader{
			EventType: CUDAEventMemcpyAsync,
			PID:       6666,
		},
		Memcpy: MemcpyEventData{
			Kind:  CUDAMemcpyHostToDevice,
			Count: 50,
		},
	}
	m.processEvent(asyncEvt)
	stats = m.processStats[6666]
	assert.Equal(t, uint64(150), stats.MemcpyH2DBytes,
		"MemcpyAsync(H2D) must add to MemcpyH2DBytes (now 100+50)")
}

// Iter#3-B6: KernelLaunch increments KernelLaunchCount.
func TestProcessEvent_KernelLaunch_IncrementsCounter(t *testing.T) {
	m := newProcessEventMonitor(t)

	for i := 0; i < 5; i++ {
		evt := &CUDATraceEvent{
			Header: CUDATraceEventHeader{
				EventType: CUDAEventKernelLaunch,
				PID:       5555,
			},
		}
		m.processEvent(evt)
	}

	stats := m.processStats[5555]
	require.NotNil(t, stats)
	assert.Equal(t, uint64(5), stats.KernelLaunchCount,
		"5 KernelLaunch events must increment KernelLaunchCount by 5")
}

// Iter#3-B7: Sync events (Device/Stream/Event) accumulate SyncCount and
// TotalSyncDurationNs.
func TestProcessEvent_SyncEvents_AccumulateDuration(t *testing.T) {
	m := newProcessEventMonitor(t)

	cases := []struct {
		evtType  CUDATraceEventType
		duration uint64
	}{
		{CUDAEventDeviceSync, 1_000_000},
		{CUDAEventStreamSync, 2_000_000},
		{CUDAEventEventSync, 3_000_000},
	}
	for _, tc := range cases {
		evt := &CUDATraceEvent{
			Header: CUDATraceEventHeader{
				EventType: tc.evtType,
				PID:       4444,
			},
			Sync: SyncEventData{DurationNs: tc.duration},
		}
		m.processEvent(evt)
	}

	stats := m.processStats[4444]
	require.NotNil(t, stats)
	assert.Equal(t, uint64(3), stats.SyncCount,
		"3 sync events must produce SyncCount=3")
	assert.Equal(t, uint64(6_000_000), stats.TotalSyncDurationNs,
		"TotalSyncDurationNs must sum all three durations")
}

// Iter#3-B8: ProcessExit removes the PID's stats + all owned allocations.
// Also exercises the symbolizer/topK Forget paths when configured.
func TestProcessEvent_ProcessExit_FullCleanup(t *testing.T) {
	m := newProcessEventMonitor(t)
	m.ConfigureKernelMetrics(16, 5*time.Second)

	// Seed: PID 3333 has stats + 2 allocations; PID 9999 has 1 allocation.
	m.processStats[3333] = &gpumon.CUDAProcessStats{
		PID:              3333,
		AllocCount:       10,
		ActiveAllocBytes: 1024,
	}
	m.allocations[0xAAAA] = &MemAllocInfo{Size: 512, PID: 3333}
	m.allocations[0xBBBB] = &MemAllocInfo{Size: 512, PID: 3333}
	m.allocations[0xCCCC] = &MemAllocInfo{Size: 256, PID: 9999} // unrelated

	exitEvt := &CUDATraceEvent{
		Header: CUDATraceEventHeader{
			EventType: CUDAEventProcessExit,
			PID:       3333,
			DeviceID:  0,
		},
	}
	m.processEvent(exitEvt)

	// PID 3333 stats removed entirely.
	_, exists := m.processStats[3333]
	assert.False(t, exists, "processStats[3333] must be removed after ProcessExit")

	// Both PID-3333 allocations gone; the unrelated PID-9999 alloc stays.
	_, ok := m.allocations[0xAAAA]
	assert.False(t, ok, "PID-3333 alloc 0xAAAA must be removed")
	_, ok = m.allocations[0xBBBB]
	assert.False(t, ok, "PID-3333 alloc 0xBBBB must be removed")
	_, ok = m.allocations[0xCCCC]
	assert.True(t, ok, "PID-9999 alloc 0xCCCC must NOT be removed")
}

// Iter#3-B9: ProcessExit on an unknown PID — auto-creates stats then
// deletes them; allocations map untouched (no PID match). The contract is
// "no panic, idempotent".
func TestProcessEvent_ProcessExit_UnknownPID_NoOp(t *testing.T) {
	m := newProcessEventMonitor(t)

	exitEvt := &CUDATraceEvent{
		Header: CUDATraceEventHeader{
			EventType: CUDAEventProcessExit,
			PID:       0xDEAD0000,
		},
	}
	require.NotPanics(t, func() {
		m.processEvent(exitEvt)
	}, "ProcessExit on unknown PID must not panic")

	_, exists := m.processStats[0xDEAD0000]
	assert.False(t, exists, "unknown-PID ProcessExit must not leave dangling stats")
}

// ─────────────────────────────────────────────────────────────────────────────
// Iter#3-B10: Getters return defensive copies / consistent data.
// ─────────────────────────────────────────────────────────────────────────────

func TestGetters_DefensiveCopies(t *testing.T) {
	m := newProcessEventMonitor(t)
	m.processStats[1] = &gpumon.CUDAProcessStats{
		PID:              1,
		AllocCount:       5,
		ActiveAllocBytes: 1024,
		DeviceID:         2,
		LastUpdateNs:     uint64(time.Now().UnixNano()),
	}
	m.allocations[0xF00D] = &MemAllocInfo{Size: 512, PID: 1, DeviceID: 2}

	// GetProcessStats projects to ProcessMetrics — different type, so
	// mutation of the returned map cannot reach into m.processStats.
	pm := m.GetProcessStats()
	require.Len(t, pm, 1)
	require.Contains(t, pm, uint32(1))
	assert.Equal(t, uint32(1), pm[1].PID)
	assert.Equal(t, uint64(1024), pm[1].GPUMemoryAllocated)

	// Mutate the returned map — internal state must remain intact.
	delete(pm, 1)
	require.NotNil(t, m.processStats[1],
		"GetProcessStats result mutation must not affect internal state")

	// GetCUDAProcessStats returns same-type copies.
	cps := m.GetCUDAProcessStats()
	require.Len(t, cps, 1)
	cps[1].AllocCount = 999 // mutate the copy
	assert.Equal(t, uint64(5), m.processStats[1].AllocCount,
		"GetCUDAProcessStats must return defensive copies")

	// GetActiveAllocations returns copies.
	allocs := m.GetActiveAllocations()
	require.Len(t, allocs, 1)
	require.Contains(t, allocs, uint64(0xF00D))
	allocs[0xF00D].Size = 0
	assert.Equal(t, uint64(512), m.allocations[0xF00D].Size,
		"GetActiveAllocations must return defensive copies")
}

// Iter#3-B11: GetEventCount, IsInitialized, IsDeviceMonitoringHealthy
// return their zero-state values on a fresh monitor.
func TestStatusGetters_FreshMonitor(t *testing.T) {
	m := newProcessEventMonitor(t)

	assert.Equal(t, uint64(0), m.GetEventCount(),
		"GetEventCount on fresh monitor must be 0")
	assert.False(t, m.IsInitialized(),
		"IsInitialized on fresh monitor must be false")
	assert.False(t, m.IsDeviceMonitoringHealthy(),
		"IsDeviceMonitoringHealthy on fresh monitor must be false (not initialized)")
}

// Iter#3-B12: IsDeviceMonitoringHealthy requires all three:
// initialized AND launchVariants>0 AND syncVariants>0.
func TestIsDeviceMonitoringHealthy_RequiresAllThree(t *testing.T) {
	m := newProcessEventMonitor(t)

	// Initialized only — still unhealthy.
	m.initialized = true
	assert.False(t, m.IsDeviceMonitoringHealthy(),
		"initialized alone is insufficient")

	// + launchVariants — still unhealthy (missing sync).
	m.attached.launchVariants.Add(1)
	assert.False(t, m.IsDeviceMonitoringHealthy(),
		"launchVariants without syncVariants is insufficient")

	// + syncVariants — now healthy.
	m.attached.syncVariants.Add(1)
	assert.True(t, m.IsDeviceMonitoringHealthy(),
		"initialized + launchVariants + syncVariants must report healthy")

	// Clearing initialized flips back to unhealthy.
	m.initialized = false
	assert.False(t, m.IsDeviceMonitoringHealthy(),
		"clearing initialized must flip back to unhealthy")
}

// ─────────────────────────────────────────────────────────────────────────────
// Iter#3-B13: ConfigureKernelMetrics defaults + custom values.
// ─────────────────────────────────────────────────────────────────────────────

func TestConfigureKernelMetrics_DefaultsAndOverride(t *testing.T) {
	m := newProcessEventMonitor(t)

	// Zero / negative → defaults (topK=128, pendingTTL=30s).
	m.ConfigureKernelMetrics(0, 0)
	require.NotNil(t, m.symbolizer)
	require.NotNil(t, m.topK)
	assert.Equal(t, 30*time.Second, m.pendingTTL,
		"non-positive pendingTTL must default to 30s")

	m.ConfigureKernelMetrics(-5, -1*time.Second)
	assert.Equal(t, 30*time.Second, m.pendingTTL,
		"negative pendingTTL must default to 30s")

	// Custom values stick.
	m.ConfigureKernelMetrics(64, 10*time.Second)
	assert.Equal(t, 10*time.Second, m.pendingTTL)
	require.NotNil(t, m.symbolizer)
	require.NotNil(t, m.topK)
}

// ─────────────────────────────────────────────────────────────────────────────
// Iter#3-B14: Stop() when not running — no-op (the CAS at the head of
// Stop returns immediately).
// ─────────────────────────────────────────────────────────────────────────────

func TestStop_NotRunning_IsNoOp(t *testing.T) {
	m := newProcessEventMonitor(t)
	// running is 0; Stop must short-circuit without panicking or blocking.
	done := make(chan struct{})
	go func() {
		m.Stop()
		close(done)
	}()
	select {
	case <-done:
		// expected
	case <-time.After(2 * time.Second):
		t.Fatal("Stop() on a never-started monitor blocked >2s")
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// Iter#3-B15: closeLinksParallel — empty slice + nil entries + deadline.
//
// closeLinksParallel is the shutdown helper that detaches BPF links with
// bounded concurrency. Exercise:
//   - empty slice → returns 0, no goroutine leak
//   - nil entries skipped, real entries closed
//   - maxConcurrency<=0 defaults to 16
// ─────────────────────────────────────────────────────────────────────────────

func TestCloseLinksParallel_EmptySlice(t *testing.T) {
	closed := closeLinksParallel(nil, 16, time.Second)
	assert.Equal(t, 0, closed, "empty slice must return 0 closed")

	closed = closeLinksParallel([]link.Link{}, 16, time.Second)
	assert.Equal(t, 0, closed, "zero-length slice must return 0 closed")
}

func TestCloseLinksParallel_DefaultConcurrency(t *testing.T) {
	// All-nil slice — closeLinksParallel skips nil entries entirely (wg never
	// increments for nils per the loop body). Should return 0.
	links := []link.Link{nil, nil, nil}
	closed := closeLinksParallel(links, -1, time.Second) // negative → default 16
	assert.Equal(t, 0, closed, "all-nil slice must skip all entries")
}

// ─────────────────────────────────────────────────────────────────────────────
// Iter#3-B16: parseEventFromBytes per-event-type payload decode.
//
// 9.1-03 covers truncated + minimum-header. This file exercises the
// payload switch (cuda_uprobe.go:1240-1270) for each EventType.
//
// Helper makes a header-prefixed buffer + appends a payload struct.
// ─────────────────────────────────────────────────────────────────────────────

func makeEventBuffer(t *testing.T, eventType CUDATraceEventType, payload interface{}) []byte {
	t.Helper()
	buf := new(bytes.Buffer)
	// Header is 40 bytes per cuda_uprobe.go:1186; field order from the
	// parseEventFromBytes reader sequence (TimestampNs, EventType, PID,
	// TID, DeviceID, ErrorCode, Flags, CorrelationID).
	require.NoError(t, binary.Write(buf, binary.LittleEndian, uint64(1)))            // TimestampNs
	require.NoError(t, binary.Write(buf, binary.LittleEndian, uint32(eventType)))    // EventType
	require.NoError(t, binary.Write(buf, binary.LittleEndian, uint32(100)))          // PID
	require.NoError(t, binary.Write(buf, binary.LittleEndian, uint32(101)))          // TID
	require.NoError(t, binary.Write(buf, binary.LittleEndian, uint32(0)))            // DeviceID
	require.NoError(t, binary.Write(buf, binary.LittleEndian, int32(0)))             // ErrorCode
	require.NoError(t, binary.Write(buf, binary.LittleEndian, uint32(0)))            // Flags
	require.NoError(t, binary.Write(buf, binary.LittleEndian, uint64(0xC0FFEE)))     // CorrelationID
	require.Equal(t, 40, buf.Len(), "header must be exactly 40 bytes")

	if payload != nil {
		require.NoError(t, binary.Write(buf, binary.LittleEndian, payload),
			"payload write must succeed")
	}
	return buf.Bytes()
}

func TestParseEventFromBytes_MemoryPayload(t *testing.T) {
	payload := MemoryEventData{Ptr: 0xABCD, Size: 4096, Stream: 0, DurationNs: 100}
	data := makeEventBuffer(t, CUDAEventMalloc, payload)

	event, err := parseEventFromBytes(data)
	require.NoError(t, err)
	require.NotNil(t, event)
	assert.Equal(t, CUDAEventMalloc, event.Header.EventType)
	assert.Equal(t, uint32(100), event.Header.PID)
	assert.Equal(t, uint64(0xABCD), event.Memory.Ptr)
	assert.Equal(t, uint64(4096), event.Memory.Size)
}

func TestParseEventFromBytes_MemcpyPayload(t *testing.T) {
	payload := MemcpyEventData{
		Dst:    0xDDDD,
		Src:    0xCCCC,
		Count:  8192,
		Kind:   CUDAMemcpyHostToDevice,
		Stream: 0,
	}
	data := makeEventBuffer(t, CUDAEventMemcpy, payload)

	event, err := parseEventFromBytes(data)
	require.NoError(t, err)
	assert.Equal(t, uint64(8192), event.Memcpy.Count)
	assert.Equal(t, CUDAMemcpyHostToDevice, event.Memcpy.Kind)
}

func TestParseEventFromBytes_MemsetPayload(t *testing.T) {
	payload := MemsetEventData{DevPtr: 0xEEEE, Value: 0xff, Count: 256}
	data := makeEventBuffer(t, CUDAEventMemset, payload)

	event, err := parseEventFromBytes(data)
	require.NoError(t, err)
	assert.Equal(t, uint64(0xEEEE), event.Memset.DevPtr)
	assert.Equal(t, uint64(256), event.Memset.Count)
}

func TestParseEventFromBytes_KernelLaunchPayload(t *testing.T) {
	payload := KernelLaunchEventData{
		FuncPtr: 0x401000,
		GridX:   32, GridY: 16, GridZ: 1,
		BlockX: 128, BlockY: 1, BlockZ: 1,
		SharedMem: 1024,
		Stream:    0,
	}
	data := makeEventBuffer(t, CUDAEventKernelLaunch, payload)

	event, err := parseEventFromBytes(data)
	require.NoError(t, err)
	assert.Equal(t, uint64(0x401000), event.Kernel.FuncPtr)
	assert.Equal(t, uint32(32), event.Kernel.GridX)
	assert.Equal(t, uint32(128), event.Kernel.BlockX)
}

func TestParseEventFromBytes_SyncPayload(t *testing.T) {
	payload := SyncEventData{Stream: 7, Event: 0, DurationNs: 5_000_000}
	data := makeEventBuffer(t, CUDAEventDeviceSync, payload)

	event, err := parseEventFromBytes(data)
	require.NoError(t, err)
	assert.Equal(t, uint64(7), event.Sync.Stream)
	assert.Equal(t, uint64(5_000_000), event.Sync.DurationNs)
}

func TestParseEventFromBytes_DevicePayload(t *testing.T) {
	payload := DeviceEventData{Device: 1, FreeBytes: 1 << 30, TotalBytes: 1 << 32}
	data := makeEventBuffer(t, CUDAEventSetDevice, payload)

	event, err := parseEventFromBytes(data)
	require.NoError(t, err)
	assert.Equal(t, uint32(1), event.Device.Device)
	assert.Equal(t, uint64(1<<30), event.Device.FreeBytes)
}

func TestParseEventFromBytes_LeakPayload(t *testing.T) {
	payload := LeakEventData{
		Ptr:            0xDEADC0DE,
		Size:           4096,
		AllocTimestamp: 1_000_000_000,
		AgeNs:          500_000_000,
	}
	data := makeEventBuffer(t, CUDAEventLeakDetected, payload)

	event, err := parseEventFromBytes(data)
	require.NoError(t, err)
	assert.Equal(t, uint64(0xDEADC0DE), event.Leak.Ptr)
	assert.Equal(t, uint64(500_000_000), event.Leak.AgeNs)
}

func TestParseEventFromBytes_NoPayloadEventType(t *testing.T) {
	// An EventType that does NOT match any case in the payload switch
	// (e.g., CUDAEventKernelEntry = 100, no payload-decode case) must
	// succeed with header populated and payload fields at zero-value.
	data := makeEventBuffer(t, CUDAEventKernelEntry, nil)

	event, err := parseEventFromBytes(data)
	require.NoError(t, err,
		"event type with no payload-decode case must succeed (header-only decode)")
	require.NotNil(t, event)
	assert.Equal(t, CUDAEventKernelEntry, event.Header.EventType)
}

// ─────────────────────────────────────────────────────────────────────────────
// Iter#3-B17: isPIDDir — predicate used in /proc scanning.
// ─────────────────────────────────────────────────────────────────────────────

func TestIsPIDDir_AllDigits(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{"1", true},
		{"12345", true},
		{"0", true},
		{"", false},          // empty — explicit per cuda_uprobe.go:1170
		{"abc", false},
		{"123abc", false},
		{"1.2", false},
		{"-1", false},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.in, func(t *testing.T) {
			assert.Equal(t, tc.want, isPIDDir(tc.in),
				"isPIDDir(%q) must return %v", tc.in, tc.want)
		})
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// Iter#3-B18: CUDATraceEventType.String() exhaustive — covers every named
// constant + UNKNOWN fallback. Pure pure-Go, ~25 lines added coverage.
// ─────────────────────────────────────────────────────────────────────────────

func TestCUDATraceEventType_String_Exhaustive(t *testing.T) {
	cases := []struct {
		evt  CUDATraceEventType
		want string
	}{
		{CUDAEventMalloc, "cudaMalloc"},
		{CUDAEventFree, "cudaFree"},
		{CUDAEventMallocAsync, "cudaMallocAsync"},
		{CUDAEventFreeAsync, "cudaFreeAsync"},
		{CUDAEventMallocHost, "cudaMallocHost"},
		{CUDAEventFreeHost, "cudaFreeHost"},
		{CUDAEventMemInfo, "cudaMemGetInfo"},
		{CUDAEventMemcpy, "cudaMemcpy"},
		{CUDAEventMemcpyAsync, "cudaMemcpyAsync"},
		{CUDAEventMemset, "cudaMemset"},
		{CUDAEventMemsetAsync, "cudaMemsetAsync"},
		{CUDAEventKernelLaunch, "cudaLaunchKernel"},
		{CUDAEventSetDevice, "cudaSetDevice"},
		{CUDAEventDeviceSync, "cudaDeviceSynchronize"},
		{CUDAEventStreamSync, "cudaStreamSynchronize"},
		{CUDAEventEventSync, "cudaEventSynchronize"},
		{CUDAEventProcessExit, "PROCESS_EXIT"},
		{CUDAEventKernelEntry, "GPU_KERNEL_ENTRY"},
		{CUDAEventKernelExit, "GPU_KERNEL_EXIT"},
		{CUDAEventWarpDivergence, "GPU_WARP_DIVERGENCE"},
		{CUDAEventLeakDetected, "MEMORY_LEAK"},
		{CUDAEventTraceError, "ERROR"},
		{CUDATraceEventType(0xFFFFFFFF), "UNKNOWN"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.want, func(t *testing.T) {
			assert.Equal(t, tc.want, tc.evt.String(),
				"CUDATraceEventType(%d).String() must equal %q", tc.evt, tc.want)
		})
	}
}

// Iter#3-B19: CUDAMemcpyKind.String() exhaustive — same approach.
func TestCUDAMemcpyKind_String_Exhaustive(t *testing.T) {
	cases := []struct {
		kind CUDAMemcpyKind
		want string
	}{
		{CUDAMemcpyHostToHost, "H2H"},
		{CUDAMemcpyHostToDevice, "H2D"},
		{CUDAMemcpyDeviceToHost, "D2H"},
		{CUDAMemcpyDeviceToDevice, "D2D"},
		{CUDAMemcpyDefault, "DEFAULT"},
		{CUDAMemcpyKind(255), "UNKNOWN"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.want, func(t *testing.T) {
			assert.Equal(t, tc.want, tc.kind.String())
		})
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// Iter#3-B20: ringBufferPollLoop ctx-cancel exit path.
//
// ringBufferPollLoop has 3 exit paths: ctx.Done, stopCh, and ringbuf.ErrClosed.
// Cover the ctx.Done path by passing a pre-cancelled context — the loop must
// return immediately without touching m.ringReader (which is nil here).
//
// This test relies on the outer select firing BEFORE the default branch
// (which would NPE on m.ringReader.Read()). Per Go spec, when multiple
// channel cases are ready simultaneously one is chosen pseudo-randomly,
// but ctx.Done() being pre-cancelled means the default branch is NEVER
// selected (the spec guarantees default runs only when no other case is
// ready). So the pre-cancel pattern is race-free here.
// ─────────────────────────────────────────────────────────────────────────────

func TestRingBufferPollLoop_PreCancelledContext_Exits(t *testing.T) {
	m := newProcessEventMonitor(t)
	m.wg.Add(1) // ringBufferPollLoop's defer m.wg.Done() expects this

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // Cancel BEFORE the goroutine runs.

	done := make(chan struct{})
	go func() {
		m.ringBufferPollLoop(ctx)
		close(done)
	}()

	select {
	case <-done:
		// Expected — ctx.Done branch fires immediately.
	case <-time.After(2 * time.Second):
		t.Fatal("ringBufferPollLoop did not exit within 2s on pre-cancelled context")
	}
}

// Iter#3-B21: eventProcessingLoop ctx-cancel exit (mirror of B20).
func TestEventProcessingLoop_PreCancelledContext_Exits(t *testing.T) {
	m := newProcessEventMonitor(t)
	m.wg.Add(1)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	done := make(chan struct{})
	go func() {
		m.eventProcessingLoop(ctx)
		close(done)
	}()

	select {
	case <-done:
		// Expected.
	case <-time.After(2 * time.Second):
		t.Fatal("eventProcessingLoop did not exit within 2s on pre-cancelled context")
	}
}

// Iter#3-B22: eventProcessingLoop stopCh exit path.
func TestEventProcessingLoop_StopCh_Exits(t *testing.T) {
	m := newProcessEventMonitor(t)
	m.wg.Add(1)

	done := make(chan struct{})
	go func() {
		m.eventProcessingLoop(context.Background())
		close(done)
	}()

	close(m.stopCh) // Signal stop via stopCh.

	select {
	case <-done:
		// Expected.
	case <-time.After(2 * time.Second):
		t.Fatal("eventProcessingLoop did not exit within 2s on stopCh close")
	}
}

// Iter#3-B23: eventProcessingLoop processes events from the channel
// before exit. Wires a normal event through the channel + a stopCh close.
func TestEventProcessingLoop_ProcessesEventThenExits(t *testing.T) {
	m := newProcessEventMonitor(t)
	m.wg.Add(1)

	// Queue one event in advance.
	m.events <- &CUDATraceEvent{
		Header: CUDATraceEventHeader{
			EventType: CUDAEventKernelLaunch,
			PID:       7000,
		},
	}

	done := make(chan struct{})
	go func() {
		m.eventProcessingLoop(context.Background())
		close(done)
	}()

	// Give the loop a moment to process, then signal exit.
	time.Sleep(50 * time.Millisecond)
	close(m.stopCh)

	select {
	case <-done:
		// Expected exit.
	case <-time.After(2 * time.Second):
		t.Fatal("eventProcessingLoop did not exit within 2s")
	}

	stats := m.processStats[7000]
	require.NotNil(t, stats, "queued event must have been processed before exit")
	assert.Equal(t, uint64(1), stats.KernelLaunchCount)
}
