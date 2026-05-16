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

// TEST-02 (Plan 09-03): Fresh unit tests for pkg/commonmon/connection_tracker.go.
//
// Covers FIFO eviction ordering at capacity, EMA convergence at alpha=7/8,
// first-sample bootstrap, time-decayed stale cleanup, capacity-overflow
// guard, ThroughputBps/RetransRate zero-input guards, and concurrent access
// under RWMutex (N=100 goroutines + -race).
//
// NO //go:build tag — the SUT (connection_tracker.go line 1) has no build
// constraint, so the tests must be cross-platform and run on both Darwin
// and Linux.
//
// Field naming follows the actual SUT in pkg/commonmon/connection_tracker.go:
//   - Per-connection struct: ConnectionInfo (not "ConnectionStats" — that's
//     the aggregate type at line 351).
//   - EMA field on RTTStats: AvgUs (not "SmoothedRTTUs").
//   - Connection-start timestamp: EstablishedAt (not "FirstSeen").
//   - RTTStats.UpdateRTT signature: (rttUs, varUs uint32).
//
// Concurrency analog: pkg/drivers/registry_test.go:67-83 (N=100 goroutines,
// sync.WaitGroup, post-Wait length assertion under -race).

package commonmon

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// makeKey constructs a unique ConnectionKey for index i. Distinct SrcPort
// values guarantee unique map keys across the FIFO/concurrency tests.
func makeKey(i int) ConnectionKey {
	return ConnectionKey{
		SrcAddr: "10.0.0.1",
		DstAddr: "10.0.0.2",
		SrcPort: uint16(10000 + i),
		DstPort: 8080,
	}
}

// TestConnectionTracker_FIFOEviction exercises the capacity-bound FIFO
// eviction in GetOrCreate (connection_tracker.go:142-152). When the
// tracker is at cap and cleanup yields no stale entries, the oldest
// entry (by LastActivity) is evicted.
//
// The test backs-dates each prior entry's LastActivity by a large delta
// after insertion so that ordering is deterministic — relying on
// real-time spacing between Go map ops is flaky on busy CI hosts.
func TestConnectionTracker_FIFOEviction(t *testing.T) {
	cases := []struct {
		name      string
		cap       int
		insertN   int
		wantLen   int
		oldestIdx int // index of the key that MUST be evicted
	}{
		{"cap_1_insert_2", 1, 2, 1, 0},
		{"cap_2_insert_3", 2, 3, 2, 0},
		{"cap_5_insert_10", 5, 10, 5, 0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// staleTimeout very large so cleanupStaleLocked is a no-op
			// and FIFO eviction is the path actually under test.
			tracker := NewConnectionTracker(tc.cap, 1*time.Hour)

			now := time.Now()
			for i := 0; i < tc.insertN; i++ {
				info := tracker.GetOrCreate(makeKey(i))
				require.NotNil(t, info, "GetOrCreate must not return nil")
				// Force monotonically-increasing LastActivity so the oldest
				// entry is unambiguous regardless of map iteration order.
				tracker.mu.Lock()
				if v, ok := tracker.connections[makeKey(i)]; ok {
					v.LastActivity = now.Add(time.Duration(i) * time.Second)
				}
				tracker.mu.Unlock()
			}

			tracker.mu.RLock()
			gotLen := len(tracker.connections)
			_, oldestStillPresent := tracker.connections[makeKey(tc.oldestIdx)]
			tracker.mu.RUnlock()

			assert.Equal(t, tc.wantLen, gotLen,
				"after inserting %d into cap-%d tracker, len must be %d",
				tc.insertN, tc.cap, tc.wantLen)
			assert.False(t, oldestStillPresent,
				"oldest key (idx=%d) must be evicted when over cap", tc.oldestIdx)
		})
	}
}

// TestConnectionTracker_EMAConvergence verifies that RTTStats.UpdateRTT
// (lines 49-69) converges toward steady-state input at alpha=7/8.
//
// Math (real-valued): After k samples of constant input V starting from
// initial AvgUs=S, AvgUs = V + (S-V)*(7/8)^k. For k=50, (7/8)^50 ≈ 0.00128.
//
// Integer-truncation correction: The SUT uses uint32 integer division
// `/ 8` at line 67, so each step can truncate up to 7/8 of a unit. The
// steady-state floor is V (when AvgUs == V, the next value is also V),
// but the trajectory from S<V approaches V from below and may settle a
// few units short of V due to accumulated truncation. The realistic
// bound is therefore an absolute tolerance of ~8 units (one truncation
// step) plus a relative slack for the small `(7/8)^50` residual.
// 2% relative tolerance comfortably contains both error sources for the
// values exercised here.
func TestConnectionTracker_EMAConvergence(t *testing.T) {
	cases := []struct {
		name        string
		firstSample uint32
		steadyValue uint32
		samples     int
		tolerance   float64 // fractional tolerance vs steadyValue
	}{
		// Tolerance widened to 2% (from 1%) to absorb the integer-/8
		// truncation floor in the SUT (line 67) — see comment above.
		{"converge_to_1000us", 100, 1000, 50, 0.02},
		{"converge_to_500us", 50, 500, 50, 0.02},
		{"step_input", 2000, 800, 50, 0.02},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := &RTTStats{}
			// First sample bootstraps AvgUs to firstSample (line 63-64).
			s.UpdateRTT(tc.firstSample, 0)
			require.Equal(t, tc.firstSample, s.AvgUs,
				"first sample must bootstrap AvgUs (line 63-64)")

			for i := 0; i < tc.samples; i++ {
				s.UpdateRTT(tc.steadyValue, 0)
			}

			diff := float64(s.AvgUs) - float64(tc.steadyValue)
			if diff < 0 {
				diff = -diff
			}
			tol := float64(tc.steadyValue) * tc.tolerance
			assert.LessOrEqual(t, diff, tol,
				"after %d samples of %d, AvgUs=%d must be within %.2f%% of %d",
				tc.samples, tc.steadyValue, s.AvgUs, tc.tolerance*100, tc.steadyValue)
		})
	}
}

// TestConnectionTracker_FirstSampleBootstrap covers the bootstrap branch
// at connection_tracker.go:63-64. The first sample must set AvgUs to the
// raw rttUs value, NOT compute a fractional EMA blend from zero.
func TestConnectionTracker_FirstSampleBootstrap(t *testing.T) {
	s := &RTTStats{}
	require.Equal(t, uint32(0), s.AvgUs, "fresh RTTStats must have AvgUs==0")

	s.UpdateRTT(2000, 0)

	assert.Equal(t, uint32(2000), s.AvgUs,
		"first UpdateRTT must bootstrap AvgUs to raw value (line 63-64)")
	assert.Equal(t, uint32(2000), s.LastUs, "LastUs must equal raw sample")
	assert.Equal(t, uint32(2000), s.MinUs, "MinUs must equal raw sample on first call")
	assert.Equal(t, uint32(2000), s.MaxUs, "MaxUs must equal raw sample on first call")
	assert.Equal(t, uint32(1), s.SampleCnt, "SampleCnt must be 1 after one UpdateRTT")
}

// TestConnectionTracker_CleanupStale exercises cleanupStaleLocked
// (lines 298-310). Entries whose LastActivity is older than staleTimeout
// must be removed; younger entries must remain.
//
// We use the public CleanupStaleConnections wrapper (line 291) which
// acquires the write lock and calls cleanupStaleLocked.
func TestConnectionTracker_CleanupStale(t *testing.T) {
	cases := []struct {
		name         string
		staleTimeout time.Duration
		// ageOffsets[i] = how long ago entry i was last active
		ageOffsets    []time.Duration
		wantRemaining int
	}{
		{
			name:          "none_stale",
			staleTimeout:  10 * time.Second,
			ageOffsets:    []time.Duration{1 * time.Second, 2 * time.Second, 3 * time.Second},
			wantRemaining: 3,
		},
		{
			name:          "all_stale",
			staleTimeout:  10 * time.Second,
			ageOffsets:    []time.Duration{20 * time.Second, 30 * time.Second, 40 * time.Second},
			wantRemaining: 0,
		},
		{
			name:          "mixed",
			staleTimeout:  10 * time.Second,
			ageOffsets:    []time.Duration{1 * time.Second, 30 * time.Second, 5 * time.Second, 60 * time.Second},
			wantRemaining: 2, // entries 0 and 2 stay
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tracker := NewConnectionTracker(1000, tc.staleTimeout)
			now := time.Now()

			for i, age := range tc.ageOffsets {
				_ = tracker.GetOrCreate(makeKey(i))
				tracker.mu.Lock()
				if v, ok := tracker.connections[makeKey(i)]; ok {
					v.LastActivity = now.Add(-age)
				}
				tracker.mu.Unlock()
			}

			removed := tracker.CleanupStaleConnections()
			remaining := tracker.GetActiveCount()

			assert.Equal(t, tc.wantRemaining, remaining,
				"after cleanup, %d entries must remain; got %d (removed %d)",
				tc.wantRemaining, remaining, removed)
			assert.Equal(t, len(tc.ageOffsets)-tc.wantRemaining, removed,
				"removed count must equal stale-count")
		})
	}
}

// TestConnectionTracker_CapacityOverflow exercises the at-cap-no-stale
// fall-through path (GetOrCreate lines 142-152): when cleanup yields no
// stale entries because staleTimeout is long, the oldest LastActivity
// entry is evicted on the next insert.
func TestConnectionTracker_CapacityOverflow(t *testing.T) {
	tracker := NewConnectionTracker(2, 1*time.Hour) // long stale → cleanup is no-op

	now := time.Now()
	for i := 0; i < 3; i++ {
		_ = tracker.GetOrCreate(makeKey(i))
		tracker.mu.Lock()
		if v, ok := tracker.connections[makeKey(i)]; ok {
			// Force key 0 to be the strictly-oldest LastActivity.
			v.LastActivity = now.Add(time.Duration(i) * time.Second)
		}
		tracker.mu.Unlock()
	}

	tracker.mu.RLock()
	gotLen := len(tracker.connections)
	_, key0Present := tracker.connections[makeKey(0)]
	_, key1Present := tracker.connections[makeKey(1)]
	_, key2Present := tracker.connections[makeKey(2)]
	tracker.mu.RUnlock()

	assert.Equal(t, 2, gotLen, "cap=2 tracker must hold exactly 2 entries after 3 inserts")
	assert.False(t, key0Present, "key 0 (oldest LastActivity) must be evicted")
	assert.True(t, key1Present, "key 1 must remain")
	assert.True(t, key2Present, "key 2 (newest) must remain")
}

// TestConnectionTracker_ThroughputBps_ZeroDuration covers the duration
// guard at connection_tracker.go:90. When EstablishedAt is effectively
// "now" (duration < 1ms), ThroughputBps must return 0 without panicking
// on divide-by-zero.
func TestConnectionTracker_ThroughputBps_ZeroDuration(t *testing.T) {
	c := &ConnectionInfo{
		EstablishedAt: time.Now(),
		BytesSent:     1000,
		BytesRecv:     2000,
	}

	var got float64
	require.NotPanics(t, func() {
		got = c.ThroughputBps()
	}, "ThroughputBps must not panic when duration < 1ms")

	assert.Equal(t, float64(0), got,
		"ThroughputBps with sub-millisecond duration must return 0 (line 90 guard)")
}

// TestConnectionTracker_RetransRate_ZeroPackets covers the zero-packet
// guard at connection_tracker.go:100. When PacketsSent+PacketsRecv == 0,
// RetransRate must return 0 without panicking on divide-by-zero.
func TestConnectionTracker_RetransRate_ZeroPackets(t *testing.T) {
	c := &ConnectionInfo{
		PacketsSent:  0,
		PacketsRecv:  0,
		RetransCount: 5, // would yield NaN/Inf without the guard
	}

	var got float64
	require.NotPanics(t, func() {
		got = c.RetransRate()
	}, "RetransRate must not panic when total packets == 0")

	assert.Equal(t, float64(0), got,
		"RetransRate with zero packets must return 0 (line 100 guard)")
}

// TestConnectionTracker_ConcurrentAccess is the canonical RWMutex
// stress test, mirroring pkg/drivers/registry_test.go:67-83. With N=100
// goroutines each calling GetOrCreate + UpdateRTT, `go test -race` must
// report zero data races, and the post-Wait connection count must
// equal N (cap is well above N, so no eviction occurs).
//
// Per RESEARCH.md §"Pitfall 2", -race only detects races on code that
// actually executes concurrently; the WaitGroup+goroutine pattern below
// guarantees true parallel execution of the RWMutex-guarded paths.
func TestConnectionTracker_ConcurrentAccess(t *testing.T) {
	const N = 100
	tracker := NewConnectionTracker(N*2, 1*time.Hour)

	var wg sync.WaitGroup
	wg.Add(N)
	for i := 0; i < N; i++ {
		i := i
		go func() {
			defer wg.Done()
			key := ConnectionKey{
				SrcAddr: fmt.Sprintf("10.1.%d.1", i%256),
				DstAddr: "10.2.0.1",
				SrcPort: uint16(20000 + i),
				DstPort: 8080,
			}
			info := tracker.GetOrCreate(key)
			_ = info // GetOrCreate already returns the *ConnectionInfo; we
			// exercise it via the lock-acquiring wrappers below to keep
			// the race detector focused on the RWMutex paths in the SUT,
			// not on direct field mutation by the test.
			tracker.UpdateRTT(key, uint32(i)*100+1, 0)
			tracker.RecordSend(key, 64)
			tracker.RecordRecv(key, 64)
			_, _ = tracker.GetInfo(key)
		}()
	}
	wg.Wait()

	require.Equal(t, N, tracker.GetActiveCount(),
		"after N=%d concurrent unique inserts, tracker must hold exactly N entries", N)

	// Sanity: every UpdateRTT call should have produced AvgUs > 0 on the
	// stored entry. Use GetAllConnections (read-locked snapshot) for the
	// final assertion to avoid any direct shared-field access.
	all := tracker.GetAllConnections()
	require.Len(t, all, N)
	for _, c := range all {
		assert.NotZero(t, c.RTT.AvgUs, "every concurrent UpdateRTT must update AvgUs")
		assert.NotZero(t, c.RTT.SampleCnt, "every concurrent UpdateRTT must increment SampleCnt")
	}
}
