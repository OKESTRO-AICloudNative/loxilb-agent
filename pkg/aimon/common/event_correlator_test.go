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
