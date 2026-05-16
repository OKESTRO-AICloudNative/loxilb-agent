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
	"time"
)

// requestKey uniquely identifies an in-flight inference request.
type requestKey struct {
	High uint64
	Low  uint64
	PID  uint32
}

// EventCorrelator is a slim request-lifecycle tracker. It feeds the
// `vllm_active_requests` gauge by counting Arrive/Complete/Preempt
// transitions. See .planning/phases/08.5-cross-layer-correlation-simplification/.
type EventCorrelator struct {
	timeout     time.Duration
	maxRequests int // accepted for API compatibility; slim path bounds via timeout+CleanupStale, not LRU.

	seen       sync.Map // requestKey → time.Time (arrival timestamp)
	activeReqs atomic.Int64
	total      atomic.Uint64
	completed  atomic.Uint64
	preempted  atomic.Uint64
	timedOut   atomic.Uint64
}

// NewEventCorrelator creates a slim event correlator. timeout drives
// CleanupStale eviction (zero falls back to 5*time.Minute). maxRequests is
// accepted for API compatibility; the slim path does not enforce an LRU cap.
func NewEventCorrelator(timeout time.Duration, maxRequests int) *EventCorrelator {
	if timeout == 0 {
		timeout = 5 * time.Minute
	}
	if maxRequests == 0 {
		maxRequests = 10000
	}
	return &EventCorrelator{
		timeout:     timeout,
		maxRequests: maxRequests,
	}
}

// ProcessEvent updates lifecycle counters in response to vLLM marker events.
// Only EventRequestArrive / EventRequestComplete / EventRequestPreempt are
// handled; other event types are no-ops. Signature returns nothing — the sole
// caller (VLLMMarkerMonitor.ProcessEvent) already discarded the prior return.
func (c *EventCorrelator) ProcessEvent(e *AIFrameworkEvent) {
	if e == nil {
		return
	}
	key := requestKey{High: e.RequestIDHigh, Low: e.RequestIDLow, PID: e.PID}
	switch e.EventType {
	case EventRequestArrive:
		if _, loaded := c.seen.LoadOrStore(key, time.Now()); !loaded {
			c.activeReqs.Add(1)
			c.total.Add(1)
		}
	case EventRequestComplete:
		if _, loaded := c.seen.LoadAndDelete(key); loaded {
			c.activeReqs.Add(-1)
			c.completed.Add(1)
		}
	case EventRequestPreempt:
		if _, loaded := c.seen.LoadAndDelete(key); loaded {
			c.activeReqs.Add(-1)
			c.preempted.Add(1)
		}
	}
}

// GetActiveRequests returns the current in-flight request count.
func (c *EventCorrelator) GetActiveRequests() int {
	return int(c.activeReqs.Load())
}

// GetStatistics returns (total, completed, preempted, timedOut, evicted).
// The 5th element is always 0 in the slim path — no LRU eviction occurs;
// stale-eviction counts flow through timedOut.
func (c *EventCorrelator) GetStatistics() (uint64, uint64, uint64, uint64, uint64) {
	return c.total.Load(), c.completed.Load(), c.preempted.Load(), c.timedOut.Load(), 0
}

// CleanupStale removes entries older than timeout from seen, decrements
// activeReqs and increments timedOut per removal. Returns count removed.
func (c *EventCorrelator) CleanupStale() int {
	cutoff := time.Now().Add(-c.timeout)
	removed := 0
	c.seen.Range(func(k, v any) bool {
		if v.(time.Time).Before(cutoff) {
			if _, loaded := c.seen.LoadAndDelete(k); loaded {
				c.activeReqs.Add(-1)
				c.timedOut.Add(1)
				removed++
			}
		}
		return true
	})
	return removed
}
