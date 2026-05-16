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
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// makeEvent builds a minimal AIFrameworkEvent for the slim EventCorrelator
// lifecycle path. Only EventType, RequestIDHigh, RequestIDLow, and PID are
// load-bearing; other fields are zero-valued.
func makeEvent(et EventType, high, low uint64, pid uint32) *AIFrameworkEvent {
	return &AIFrameworkEvent{
		EventType:     et,
		RequestIDHigh: high,
		RequestIDLow:  low,
		PID:           pid,
	}
}

// assertStats fails the test if the correlator's 5-tuple statistics do not
// match the expected (total, completed, preempted, timedOut, evicted) shape.
// evicted is always 0 in the slim path — preserved in the tuple for source
// compatibility with the prior signature.
func assertStats(t *testing.T, c *EventCorrelator, total, completed, preempted, timedOut, evicted uint64) {
	t.Helper()
	got1, got2, got3, got4, got5 := c.GetStatistics()
	if got1 != total || got2 != completed || got3 != preempted || got4 != timedOut || got5 != evicted {
		t.Fatalf("GetStatistics mismatch: got (%d, %d, %d, %d, %d), want (%d, %d, %d, %d, %d)",
			got1, got2, got3, got4, got5, total, completed, preempted, timedOut, evicted)
	}
}

// TestProcessEvent_ArriveIncrementsActive asserts that the first
// EventRequestArrive for a key increments active+total; repeated arrives for
// the same key are idempotent (sync.Map.LoadOrStore returns loaded=true);
// distinct keys count independently.
func TestProcessEvent_ArriveIncrementsActive(t *testing.T) {
	c := NewEventCorrelator(5*time.Minute, 10000)

	c.ProcessEvent(makeEvent(EventRequestArrive, 1, 2, 42))
	if got := c.GetActiveRequests(); got != 1 {
		t.Fatalf("after 1 arrive: active=%d, want 1", got)
	}
	assertStats(t, c, 1, 0, 0, 0, 0)

	// Repeat the same arrive: idempotent, state unchanged.
	c.ProcessEvent(makeEvent(EventRequestArrive, 1, 2, 42))
	if got := c.GetActiveRequests(); got != 1 {
		t.Fatalf("after repeat arrive: active=%d, want 1 (idempotent)", got)
	}
	assertStats(t, c, 1, 0, 0, 0, 0)

	// Distinct key counts separately.
	c.ProcessEvent(makeEvent(EventRequestArrive, 3, 4, 99))
	if got := c.GetActiveRequests(); got != 2 {
		t.Fatalf("after distinct arrive: active=%d, want 2", got)
	}
	assertStats(t, c, 2, 0, 0, 0, 0)
}

// TestProcessEvent_CompleteDecrementsActive asserts that EventRequestComplete
// removes the seen entry, decrements activeReqs, and increments completed.
// Repeated complete or unseen-key complete are no-ops.
func TestProcessEvent_CompleteDecrementsActive(t *testing.T) {
	c := NewEventCorrelator(5*time.Minute, 10000)

	c.ProcessEvent(makeEvent(EventRequestArrive, 1, 2, 42))
	c.ProcessEvent(makeEvent(EventRequestComplete, 1, 2, 42))
	if got := c.GetActiveRequests(); got != 0 {
		t.Fatalf("after complete: active=%d, want 0", got)
	}
	assertStats(t, c, 1, 1, 0, 0, 0)

	// Repeat complete: already removed, no-op.
	c.ProcessEvent(makeEvent(EventRequestComplete, 1, 2, 42))
	assertStats(t, c, 1, 1, 0, 0, 0)
	if got := c.GetActiveRequests(); got != 0 {
		t.Fatalf("after repeat complete: active=%d, want 0", got)
	}

	// Complete for an unseen key: no-op.
	c.ProcessEvent(makeEvent(EventRequestComplete, 9, 9, 999))
	assertStats(t, c, 1, 1, 0, 0, 0)
}

// TestProcessEvent_PreemptCountedSeparately asserts that preempt and complete
// counters are independent. Table-driven across 3 keys (1 complete + 2
// preempt).
func TestProcessEvent_PreemptCountedSeparately(t *testing.T) {
	c := NewEventCorrelator(5*time.Minute, 10000)

	// Single arrive→preempt round-trip.
	c.ProcessEvent(makeEvent(EventRequestArrive, 1, 2, 42))
	c.ProcessEvent(makeEvent(EventRequestPreempt, 1, 2, 42))
	if got := c.GetActiveRequests(); got != 0 {
		t.Fatalf("after preempt: active=%d, want 0", got)
	}
	assertStats(t, c, 1, 0, 1, 0, 0)

	// Table: 3 distinct keys, 1 completed, 2 preempted.
	keys := []requestKey{
		{High: 10, Low: 1, PID: 100},
		{High: 10, Low: 2, PID: 100},
		{High: 10, Low: 3, PID: 100},
	}
	for _, k := range keys {
		c.ProcessEvent(makeEvent(EventRequestArrive, k.High, k.Low, k.PID))
	}
	c.ProcessEvent(makeEvent(EventRequestComplete, keys[0].High, keys[0].Low, keys[0].PID))
	c.ProcessEvent(makeEvent(EventRequestPreempt, keys[1].High, keys[1].Low, keys[1].PID))
	c.ProcessEvent(makeEvent(EventRequestPreempt, keys[2].High, keys[2].Low, keys[2].PID))

	if got := c.GetActiveRequests(); got != 0 {
		t.Fatalf("after 3-key flush: active=%d, want 0", got)
	}
	// total: 1 (initial) + 3 (table) = 4
	// completed: 1 (table)
	// preempted: 1 (initial) + 2 (table) = 3
	assertStats(t, c, 4, 1, 3, 0, 0)
}

// TestCleanupStale_BackdatedEntriesEvicted inserts N=3 backdated arrives,
// then 1 fresh arrive, calls CleanupStale, asserts only the 3 backdated
// entries are removed. A second immediate call returns 0.
func TestCleanupStale_BackdatedEntriesEvicted(t *testing.T) {
	c := NewEventCorrelator(100*time.Millisecond, 10000)

	// 3 backdated arrives.
	c.ProcessEvent(makeEvent(EventRequestArrive, 1, 1, 42))
	c.ProcessEvent(makeEvent(EventRequestArrive, 1, 2, 42))
	c.ProcessEvent(makeEvent(EventRequestArrive, 1, 3, 42))

	// Sleep past the eviction window.
	time.Sleep(150 * time.Millisecond)

	// 1 fresh arrive after the window.
	c.ProcessEvent(makeEvent(EventRequestArrive, 2, 1, 42))

	removed := c.CleanupStale()
	if removed != 3 {
		t.Fatalf("CleanupStale: removed=%d, want 3", removed)
	}
	if got := c.GetActiveRequests(); got != 1 {
		t.Fatalf("after CleanupStale: active=%d, want 1 (only fresh entry survives)", got)
	}
	// total=4 (4 arrives), timedOut=3 (3 evicted), completed/preempted/evicted=0.
	assertStats(t, c, 4, 0, 0, 3, 0)

	// Second immediate call: fresh entry not yet stale.
	removed = c.CleanupStale()
	if removed != 0 {
		t.Fatalf("second CleanupStale: removed=%d, want 0 (fresh entry not stale)", removed)
	}
}

// TestProcessEvent_ConcurrentSafeUnderRace spawns 10 goroutines, each
// processing 100 events with distinct keys. After all goroutines join, the
// total counter must equal the number of arrives and the seen+active+completed
// invariant must hold. Designed to run under `go test -race`.
func TestProcessEvent_ConcurrentSafeUnderRace(t *testing.T) {
	c := NewEventCorrelator(5*time.Minute, 100000)

	const goroutines = 10
	const perGoroutine = 100
	const totalArrives = goroutines * perGoroutine

	var wg sync.WaitGroup
	var keyCounter atomic.Uint64

	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func(gid int) {
			defer wg.Done()
			for i := 0; i < perGoroutine; i++ {
				k := keyCounter.Add(1)
				// Arrive then complete on every other iteration; arrive-only on the rest.
				c.ProcessEvent(makeEvent(EventRequestArrive, k, k, uint32(gid)))
				if i%2 == 0 {
					c.ProcessEvent(makeEvent(EventRequestComplete, k, k, uint32(gid)))
				}
			}
		}(g)
	}
	wg.Wait()

	total, completed, preempted, timedOut, evicted := c.GetStatistics()
	if total != totalArrives {
		t.Fatalf("total=%d, want %d", total, totalArrives)
	}
	if preempted != 0 || timedOut != 0 || evicted != 0 {
		t.Fatalf("non-zero preempted/timedOut/evicted: (%d, %d, %d)", preempted, timedOut, evicted)
	}
	// completed + active = total
	active := uint64(c.GetActiveRequests())
	if completed+active != total {
		t.Fatalf("invariant violated: completed(%d) + active(%d) != total(%d)", completed, active, total)
	}
}
