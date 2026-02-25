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

package common

import (
	"testing"
	"time"
)

// TestCleanupStale_RemovesOldRequests inserts 10 requests with ArriveTime
// backdated by 10 minutes, calls CleanupStale(), asserts all 10 removed.
func TestCleanupStale_RemovesOldRequests(t *testing.T) {
	// Use 5-minute timeout so 10-minute-old requests are stale
	c := NewEventCorrelator(5*time.Minute, 10000)

	// Insert 10 requests via ProcessEvent
	for i := uint64(0); i < 10; i++ {
		c.ProcessEvent(&AIFrameworkEvent{
			EventType:     EventRequestArrive,
			RequestIDHigh: i,
			RequestIDLow:  0,
			PID:           1000,
		})
	}

	if c.GetActiveRequests() != 10 {
		t.Fatalf("expected 10 active requests, got %d", c.GetActiveRequests())
	}

	// Backdate all requests by 10 minutes
	c.mu.Lock()
	tenMinAgo := time.Now().Add(-10 * time.Minute)
	for _, state := range c.requests {
		state.ArriveTime = tenMinAgo
	}
	c.mu.Unlock()

	// CleanupStale should remove all 10
	removed := c.CleanupStale()
	if removed != 10 {
		t.Errorf("expected 10 removed, got %d", removed)
	}

	if c.GetActiveRequests() != 0 {
		t.Errorf("expected 0 active requests after cleanup, got %d", c.GetActiveRequests())
	}

	// Verify arrival queue is also empty
	c.mu.RLock()
	queueLen := c.arrivalQueue.Len()
	c.mu.RUnlock()
	if queueLen != 0 {
		t.Errorf("expected arrivalQueue.Len()=0 after cleanup, got %d", queueLen)
	}
}

// TestEvictOldest_NoLeakOnCompletion verifies that completing a request
// normally removes it from the arrival queue, so evictOldest has nothing
// to evict and the queue length is zero.
func TestEvictOldest_NoLeakOnCompletion(t *testing.T) {
	c := NewEventCorrelator(5*time.Minute, 10000)

	// Arrive
	c.ProcessEvent(&AIFrameworkEvent{
		EventType:     EventRequestArrive,
		RequestIDHigh: 42,
		RequestIDLow:  0,
		PID:           1000,
	})

	if c.GetActiveRequests() != 1 {
		t.Fatalf("expected 1 active request, got %d", c.GetActiveRequests())
	}

	// Complete
	c.ProcessEvent(&AIFrameworkEvent{
		EventType:     EventRequestComplete,
		RequestIDHigh: 42,
		RequestIDLow:  0,
		PID:           1000,
	})

	if c.GetActiveRequests() != 0 {
		t.Fatalf("expected 0 active requests after completion, got %d", c.GetActiveRequests())
	}

	// The queue should be empty because handleRequestComplete removed the element
	c.mu.RLock()
	queueLen := c.arrivalQueue.Len()
	c.mu.RUnlock()
	if queueLen != 0 {
		t.Errorf("expected arrivalQueue.Len()=0 after completion, got %d", queueLen)
	}

	// Calling evictOldest should be a no-op (nothing to evict)
	c.mu.Lock()
	c.evictOldest()
	c.mu.Unlock()

	// Verify no spurious eviction counter increment
	_, _, _, _, evicted := c.GetStatistics()
	if evicted != 0 {
		t.Errorf("expected lastEvictedCount=0, got %d", evicted)
	}
}

// TestEvictOldest_FIFOOrder verifies that eviction happens in arrival order.
func TestEvictOldest_FIFOOrder(t *testing.T) {
	// maxRequests=3 to force eviction on 4th arrival
	c := NewEventCorrelator(5*time.Minute, 3)

	// Insert 3 requests
	for i := uint64(1); i <= 3; i++ {
		c.ProcessEvent(&AIFrameworkEvent{
			EventType:     EventRequestArrive,
			RequestIDHigh: i,
			RequestIDLow:  0,
			PID:           1000,
		})
	}

	if c.GetActiveRequests() != 3 {
		t.Fatalf("expected 3 active requests, got %d", c.GetActiveRequests())
	}

	// 4th request should trigger eviction of request #1 (oldest)
	c.ProcessEvent(&AIFrameworkEvent{
		EventType:     EventRequestArrive,
		RequestIDHigh: 4,
		RequestIDLow:  0,
		PID:           1000,
	})

	if c.GetActiveRequests() != 3 {
		t.Errorf("expected 3 active requests after eviction, got %d", c.GetActiveRequests())
	}

	// Request #1 should have been evicted
	if c.GetRequest(1, 0, 1000) != nil {
		t.Error("request #1 should have been evicted (FIFO oldest)")
	}

	// Requests #2, #3, #4 should still exist
	for i := uint64(2); i <= 4; i++ {
		if c.GetRequest(i, 0, 1000) == nil {
			t.Errorf("request #%d should still exist", i)
		}
	}

	_, _, _, _, evicted := c.GetStatistics()
	if evicted != 1 {
		t.Errorf("expected lastEvictedCount=1, got %d", evicted)
	}
}

// TestEvictOldest_LazyDeletion verifies that completed requests in the queue
// are lazily skipped during eviction.
func TestEvictOldest_LazyDeletion(t *testing.T) {
	// maxRequests=3
	c := NewEventCorrelator(5*time.Minute, 3)

	// Insert 3 requests
	for i := uint64(1); i <= 3; i++ {
		c.ProcessEvent(&AIFrameworkEvent{
			EventType:     EventRequestArrive,
			RequestIDHigh: i,
			RequestIDLow:  0,
			PID:           1000,
		})
	}

	// Complete request #1 (removes from map AND queue via handleRequestComplete)
	c.ProcessEvent(&AIFrameworkEvent{
		EventType:     EventRequestComplete,
		RequestIDHigh: 1,
		RequestIDLow:  0,
		PID:           1000,
	})

	// Now we have 2 active requests (#2, #3). Insert #4 should fit without eviction.
	c.ProcessEvent(&AIFrameworkEvent{
		EventType:     EventRequestArrive,
		RequestIDHigh: 4,
		RequestIDLow:  0,
		PID:           1000,
	})

	if c.GetActiveRequests() != 3 {
		t.Fatalf("expected 3 active requests, got %d", c.GetActiveRequests())
	}

	// Insert #5 should trigger eviction of #2 (the oldest remaining)
	c.ProcessEvent(&AIFrameworkEvent{
		EventType:     EventRequestArrive,
		RequestIDHigh: 5,
		RequestIDLow:  0,
		PID:           1000,
	})

	if c.GetActiveRequests() != 3 {
		t.Errorf("expected 3 active after lazy eviction, got %d", c.GetActiveRequests())
	}

	// #2 should be evicted (the oldest still-active)
	if c.GetRequest(2, 0, 1000) != nil {
		t.Error("request #2 should have been evicted")
	}

	// #3, #4, #5 should still exist
	for _, id := range []uint64{3, 4, 5} {
		if c.GetRequest(id, 0, 1000) == nil {
			t.Errorf("request #%d should still exist", id)
		}
	}
}

// TestGetStatistics_ReturnsEvictedCount verifies the 5th return value.
func TestGetStatistics_ReturnsEvictedCount(t *testing.T) {
	c := NewEventCorrelator(5*time.Minute, 2)

	// Insert 2 requests
	c.ProcessEvent(&AIFrameworkEvent{
		EventType:     EventRequestArrive,
		RequestIDHigh: 1,
		PID:           1000,
	})
	c.ProcessEvent(&AIFrameworkEvent{
		EventType:     EventRequestArrive,
		RequestIDHigh: 2,
		PID:           1000,
	})

	// Insert 3rd triggers eviction of 1st
	c.ProcessEvent(&AIFrameworkEvent{
		EventType:     EventRequestArrive,
		RequestIDHigh: 3,
		PID:           1000,
	})

	total, completed, _, timedOut, evicted := c.GetStatistics()
	if total != 3 {
		t.Errorf("expected total=3, got %d", total)
	}
	if completed != 0 {
		t.Errorf("expected completed=0, got %d", completed)
	}
	if timedOut != 1 {
		t.Errorf("expected timedOut=1, got %d", timedOut)
	}
	if evicted != 1 {
		t.Errorf("expected evicted=1, got %d", evicted)
	}
}

// TestTimeWindow_ContainsNs verifies TimeWindow.ContainsNs boundary behavior.
func TestTimeWindow_ContainsNs(t *testing.T) {
	tests := []struct {
		name   string
		window TimeWindow
		tsNs   uint64
		want   bool
	}{
		{
			name:   "inside closed window",
			window: TimeWindow{StartNs: 100, EndNs: 200},
			tsNs:   150,
			want:   true,
		},
		{
			name:   "at start boundary",
			window: TimeWindow{StartNs: 100, EndNs: 200},
			tsNs:   100,
			want:   true,
		},
		{
			name:   "at end boundary",
			window: TimeWindow{StartNs: 100, EndNs: 200},
			tsNs:   200,
			want:   true,
		},
		{
			name:   "before start",
			window: TimeWindow{StartNs: 100, EndNs: 200},
			tsNs:   99,
			want:   false,
		},
		{
			name:   "after end",
			window: TimeWindow{StartNs: 100, EndNs: 200},
			tsNs:   201,
			want:   false,
		},
		{
			name:   "open window (EndNs=0) never contains",
			window: TimeWindow{StartNs: 100, EndNs: 0},
			tsNs:   150,
			want:   false,
		},
		{
			name:   "zero window (both zero) never contains",
			window: TimeWindow{StartNs: 0, EndNs: 0},
			tsNs:   0,
			want:   false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.window.ContainsNs(tt.tsNs); got != tt.want {
				t.Errorf("ContainsNs(%d) = %v, want %v", tt.tsNs, got, tt.want)
			}
		})
	}
}

// TestRequestState_PhaseWindows verifies that prefill and decode phase windows
// are set correctly through the full event lifecycle.
func TestRequestState_PhaseWindows(t *testing.T) {
	c := NewEventCorrelator(5*time.Minute, 10000)
	pid := uint32(1000)

	// Arrive
	c.ProcessEvent(&AIFrameworkEvent{
		EventType:     EventRequestArrive,
		RequestIDHigh: 1,
		RequestIDLow:  0,
		PID:           pid,
		TimestampNs:   100,
	})

	// Prefill start
	state := c.ProcessEvent(&AIFrameworkEvent{
		EventType:     EventPrefillStart,
		RequestIDHigh: 1,
		RequestIDLow:  0,
		PID:           pid,
		TimestampNs:   200,
	})
	if state.PrefillWindow.StartNs != 200 {
		t.Errorf("PrefillWindow.StartNs = %d, want 200", state.PrefillWindow.StartNs)
	}
	if state.currentPhase != "prefill" {
		t.Errorf("currentPhase = %q, want 'prefill'", state.currentPhase)
	}

	// Prefill end
	state = c.ProcessEvent(&AIFrameworkEvent{
		EventType:     EventPrefillEnd,
		RequestIDHigh: 1,
		RequestIDLow:  0,
		PID:           pid,
		TimestampNs:   500,
	})
	if state.PrefillWindow.EndNs != 500 {
		t.Errorf("PrefillWindow.EndNs = %d, want 500", state.PrefillWindow.EndNs)
	}
	if state.currentPhase != "" {
		t.Errorf("currentPhase = %q, want '' after prefill end", state.currentPhase)
	}
	if !state.PrefillWindow.ContainsNs(300) {
		t.Error("PrefillWindow should contain timestamp 300")
	}

	// Decode iteration 1
	state = c.ProcessEvent(&AIFrameworkEvent{
		EventType:     EventDecodeStart,
		RequestIDHigh: 1,
		RequestIDLow:  0,
		PID:           pid,
		TimestampNs:   600,
	})
	if len(state.DecodeWindows) != 1 {
		t.Fatalf("len(DecodeWindows) = %d, want 1", len(state.DecodeWindows))
	}
	if state.DecodeWindows[0].StartNs != 600 {
		t.Errorf("DecodeWindows[0].StartNs = %d, want 600", state.DecodeWindows[0].StartNs)
	}
	if state.currentPhase != "decode" {
		t.Errorf("currentPhase = %q, want 'decode'", state.currentPhase)
	}

	state = c.ProcessEvent(&AIFrameworkEvent{
		EventType:     EventDecodeEnd,
		RequestIDHigh: 1,
		RequestIDLow:  0,
		PID:           pid,
		TimestampNs:   700,
	})
	if state.DecodeWindows[0].EndNs != 700 {
		t.Errorf("DecodeWindows[0].EndNs = %d, want 700", state.DecodeWindows[0].EndNs)
	}
	if state.currentPhase != "" {
		t.Errorf("currentPhase = %q, want '' after decode end", state.currentPhase)
	}

	// Decode iteration 2
	c.ProcessEvent(&AIFrameworkEvent{
		EventType:     EventDecodeStart,
		RequestIDHigh: 1,
		RequestIDLow:  0,
		PID:           pid,
		TimestampNs:   800,
	})
	state = c.ProcessEvent(&AIFrameworkEvent{
		EventType:     EventDecodeEnd,
		RequestIDHigh: 1,
		RequestIDLow:  0,
		PID:           pid,
		TimestampNs:   900,
	})
	if len(state.DecodeWindows) != 2 {
		t.Fatalf("len(DecodeWindows) = %d, want 2 after 2 iterations", len(state.DecodeWindows))
	}
	if state.DecodeWindows[1].StartNs != 800 || state.DecodeWindows[1].EndNs != 900 {
		t.Errorf("DecodeWindows[1] = {%d, %d}, want {800, 900}",
			state.DecodeWindows[1].StartNs, state.DecodeWindows[1].EndNs)
	}
}

// TestLookupActiveRequestForPID_HitsCorrectWindow verifies that
// LookupActiveRequestForPID matches on phase windows and falls back
// to most-recently-arrived when no window matches.
func TestLookupActiveRequestForPID_HitsCorrectWindow(t *testing.T) {
	c := NewEventCorrelator(5*time.Minute, 10000)
	pid := uint32(2000)

	// Request A: prefill at [100, 200]
	c.ProcessEvent(&AIFrameworkEvent{
		EventType:     EventRequestArrive,
		RequestIDHigh: 10,
		RequestIDLow:  0,
		PID:           pid,
		TimestampNs:   50,
	})
	c.ProcessEvent(&AIFrameworkEvent{
		EventType:     EventPrefillStart,
		RequestIDHigh: 10,
		RequestIDLow:  0,
		PID:           pid,
		TimestampNs:   100,
	})
	c.ProcessEvent(&AIFrameworkEvent{
		EventType:     EventPrefillEnd,
		RequestIDHigh: 10,
		RequestIDLow:  0,
		PID:           pid,
		TimestampNs:   200,
	})

	// Request B: decode at [300, 400]
	c.ProcessEvent(&AIFrameworkEvent{
		EventType:     EventRequestArrive,
		RequestIDHigh: 20,
		RequestIDLow:  0,
		PID:           pid,
		TimestampNs:   250,
	})
	c.ProcessEvent(&AIFrameworkEvent{
		EventType:     EventDecodeStart,
		RequestIDHigh: 20,
		RequestIDLow:  0,
		PID:           pid,
		TimestampNs:   300,
	})
	c.ProcessEvent(&AIFrameworkEvent{
		EventType:     EventDecodeEnd,
		RequestIDHigh: 20,
		RequestIDLow:  0,
		PID:           pid,
		TimestampNs:   400,
	})

	// Timestamp inside A's prefill window should find A
	result := c.LookupActiveRequestForPID(pid, 150)
	if result == nil {
		t.Fatal("expected to find request A for ts=150")
	}
	if result.RequestIDHigh != 10 {
		t.Errorf("expected request A (high=10), got high=%d", result.RequestIDHigh)
	}

	// Timestamp inside B's decode window should find B
	result = c.LookupActiveRequestForPID(pid, 350)
	if result == nil {
		t.Fatal("expected to find request B for ts=350")
	}
	if result.RequestIDHigh != 20 {
		t.Errorf("expected request B (high=20), got high=%d", result.RequestIDHigh)
	}

	// Timestamp outside all windows should fallback to most-recently-arrived (B)
	result = c.LookupActiveRequestForPID(pid, 500)
	if result == nil {
		t.Fatal("expected fallback to most-recently-arrived for ts=500")
	}
	if result.RequestIDHigh != 20 {
		t.Errorf("expected fallback to request B (high=20), got high=%d", result.RequestIDHigh)
	}

	// Unknown PID should return nil
	result = c.LookupActiveRequestForPID(9999, 150)
	if result != nil {
		t.Error("expected nil for unknown PID")
	}
}

// TestPIDIndex_CleanedUpOnCompletion asserts that pidIndex entries are removed
// when a request completes, and that the outer PID map is deleted when the last
// request for that PID completes.
func TestPIDIndex_CleanedUpOnCompletion(t *testing.T) {
	c := NewEventCorrelator(5*time.Minute, 10000)
	pid := uint32(3000)

	// Insert two requests for the same PID
	c.ProcessEvent(&AIFrameworkEvent{
		EventType:     EventRequestArrive,
		RequestIDHigh: 1,
		RequestIDLow:  0,
		PID:           pid,
	})
	c.ProcessEvent(&AIFrameworkEvent{
		EventType:     EventRequestArrive,
		RequestIDHigh: 2,
		RequestIDLow:  0,
		PID:           pid,
	})

	// Verify pidIndex has 2 entries for this PID
	c.mu.RLock()
	if len(c.pidIndex[pid]) != 2 {
		t.Errorf("expected pidIndex[%d] to have 2 entries, got %d", pid, len(c.pidIndex[pid]))
	}
	c.mu.RUnlock()

	// Complete request 1
	c.ProcessEvent(&AIFrameworkEvent{
		EventType:     EventRequestComplete,
		RequestIDHigh: 1,
		RequestIDLow:  0,
		PID:           pid,
	})

	// pidIndex should still have the PID with 1 entry
	c.mu.RLock()
	if len(c.pidIndex[pid]) != 1 {
		t.Errorf("after completing req 1, expected pidIndex[%d] to have 1 entry, got %d",
			pid, len(c.pidIndex[pid]))
	}
	c.mu.RUnlock()

	// Complete request 2
	c.ProcessEvent(&AIFrameworkEvent{
		EventType:     EventRequestComplete,
		RequestIDHigh: 2,
		RequestIDLow:  0,
		PID:           pid,
	})

	// pidIndex should no longer have this PID at all
	c.mu.RLock()
	_, exists := c.pidIndex[pid]
	c.mu.RUnlock()
	if exists {
		t.Errorf("expected pidIndex[%d] to be deleted after all requests complete", pid)
	}

	// LookupActiveRequestForPID should return nil
	if c.LookupActiveRequestForPID(pid, 0) != nil {
		t.Error("expected nil from LookupActiveRequestForPID after all requests complete")
	}
}

// TestPIDIndex_CleanedUpByCleanupStale asserts that pidIndex entries are
// removed when CleanupStale removes stale requests.
func TestPIDIndex_CleanedUpByCleanupStale(t *testing.T) {
	c := NewEventCorrelator(5*time.Minute, 10000)
	pid := uint32(4000)

	c.ProcessEvent(&AIFrameworkEvent{
		EventType:     EventRequestArrive,
		RequestIDHigh: 1,
		RequestIDLow:  0,
		PID:           pid,
	})

	// Backdate the request
	c.mu.Lock()
	for _, state := range c.requests {
		state.ArriveTime = time.Now().Add(-10 * time.Minute)
	}
	c.mu.Unlock()

	removed := c.CleanupStale()
	if removed != 1 {
		t.Errorf("expected 1 removed, got %d", removed)
	}

	// pidIndex should be cleaned up
	c.mu.RLock()
	_, exists := c.pidIndex[pid]
	c.mu.RUnlock()
	if exists {
		t.Error("expected pidIndex to be cleaned up after CleanupStale")
	}
}

// BenchmarkEvictOldest benchmarks FIFO eviction with 10,000 active requests.
func BenchmarkEvictOldest(b *testing.B) {
	const numRequests = 10000
	c := NewEventCorrelator(5*time.Minute, numRequests+b.N)

	// Pre-populate with 10,000 requests
	for i := uint64(0); i < numRequests; i++ {
		c.ProcessEvent(&AIFrameworkEvent{
			EventType:     EventRequestArrive,
			RequestIDHigh: i,
			RequestIDLow:  0,
			PID:           1000,
		})
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		c.mu.Lock()
		c.evictOldest()
		c.mu.Unlock()
	}
}
