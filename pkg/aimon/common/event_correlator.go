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
	"container/list"
	"sync"
	"time"
)

// RequestState tracks the lifecycle of a single inference request
type RequestState struct {
	RequestIDHigh uint64
	RequestIDLow  uint64
	PID           uint32
	DeviceID      uint8
	FrameworkType FrameworkType

	// Timestamps
	ArriveTime      time.Time
	PrefillStartNs  uint64
	PrefillEndNs    uint64
	DecodeStartNs   uint64
	LastDecodeEndNs uint64

	// Counters
	PromptTokens     uint32
	GeneratedTokens  uint32
	DecodeIterations uint32

	// State flags
	InPrefill  bool
	InDecode   bool
	Completed  bool
	Preempted  bool
	HasError   bool
	ErrorCode  uint32

	// FIFO queue element for O(1) eviction
	queueElem *list.Element
}

// EventCorrelator correlates events across framework phases and processes
type EventCorrelator struct {
	mu       sync.RWMutex
	requests map[requestKey]*RequestState

	// FIFO arrival queue for O(1) eviction; elements are requestKey values
	arrivalQueue *list.List

	// Configuration
	requestTimeout time.Duration
	maxRequests    int

	// Statistics
	totalRequests     uint64
	completedRequests uint64
	preemptedRequests uint64
	timedOutRequests  uint64
	lastEvictedCount  uint64
}

type requestKey struct {
	high uint64
	low  uint64
	pid  uint32
}

// NewEventCorrelator creates a new event correlator
func NewEventCorrelator(requestTimeout time.Duration, maxRequests int) *EventCorrelator {
	if requestTimeout == 0 {
		requestTimeout = 5 * time.Minute
	}
	if maxRequests == 0 {
		maxRequests = 10000
	}

	return &EventCorrelator{
		requests:       make(map[requestKey]*RequestState),
		arrivalQueue:   list.New(),
		requestTimeout: requestTimeout,
		maxRequests:    maxRequests,
	}
}

// ProcessEvent processes an AI framework event and updates request state
func (c *EventCorrelator) ProcessEvent(event *AIFrameworkEvent) *RequestState {
	key := requestKey{
		high: event.RequestIDHigh,
		low:  event.RequestIDLow,
		pid:  event.PID,
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	switch event.EventType {
	case EventRequestArrive:
		return c.handleRequestArrive(key, event)
	case EventRequestComplete:
		return c.handleRequestComplete(key, event)
	case EventRequestPreempt:
		return c.handleRequestPreempt(key, event)
	case EventPrefillStart:
		return c.handlePrefillStart(key, event)
	case EventPrefillEnd:
		return c.handlePrefillEnd(key, event)
	case EventDecodeStart:
		return c.handleDecodeStart(key, event)
	case EventDecodeEnd:
		return c.handleDecodeEnd(key, event)
	default:
		// Events without request context (schedule, forward, sample)
		return nil
	}
}

func (c *EventCorrelator) handleRequestArrive(key requestKey, event *AIFrameworkEvent) *RequestState {
	// Create new request state
	state := &RequestState{
		RequestIDHigh: event.RequestIDHigh,
		RequestIDLow:  event.RequestIDLow,
		PID:           event.PID,
		DeviceID:      event.DeviceID,
		FrameworkType: event.FrameworkType,
		ArriveTime:    time.Now(),
		PromptTokens:  event.Tokens,
	}

	// Enforce max requests limit with FIFO eviction
	if len(c.requests) >= c.maxRequests {
		c.evictOldest()
	}

	c.requests[key] = state
	// Push to back of FIFO queue; store element for O(1) removal on completion
	state.queueElem = c.arrivalQueue.PushBack(key)
	c.totalRequests++
	return state
}

func (c *EventCorrelator) handleRequestComplete(key requestKey, event *AIFrameworkEvent) *RequestState {
	state, ok := c.requests[key]
	if !ok {
		return nil
	}

	state.Completed = true
	state.GeneratedTokens = event.Tokens - state.PromptTokens
	state.InPrefill = false
	state.InDecode = false

	c.completedRequests++

	// Remove from FIFO queue before deleting from map (prevents queue leak)
	if state.queueElem != nil {
		c.arrivalQueue.Remove(state.queueElem)
		state.queueElem = nil
	}

	// Remove from active tracking
	delete(c.requests, key)
	return state
}

func (c *EventCorrelator) handleRequestPreempt(key requestKey, event *AIFrameworkEvent) *RequestState {
	state, ok := c.requests[key]
	if !ok {
		return nil
	}

	state.Preempted = true
	state.InPrefill = false
	state.InDecode = false

	c.preemptedRequests++
	return state
}

func (c *EventCorrelator) handlePrefillStart(key requestKey, event *AIFrameworkEvent) *RequestState {
	state, ok := c.requests[key]
	if !ok {
		// Create implicit request state if not exists
		state = &RequestState{
			RequestIDHigh: event.RequestIDHigh,
			RequestIDLow:  event.RequestIDLow,
			PID:           event.PID,
			DeviceID:      event.DeviceID,
			FrameworkType: event.FrameworkType,
			ArriveTime:    time.Now(),
		}
		c.requests[key] = state
		// Track in FIFO queue for eviction
		state.queueElem = c.arrivalQueue.PushBack(key)
	}

	state.InPrefill = true
	state.PrefillStartNs = event.TimestampNs
	state.PromptTokens = event.Tokens
	return state
}

func (c *EventCorrelator) handlePrefillEnd(key requestKey, event *AIFrameworkEvent) *RequestState {
	state, ok := c.requests[key]
	if !ok {
		return nil
	}

	state.InPrefill = false
	state.PrefillEndNs = event.TimestampNs
	return state
}

func (c *EventCorrelator) handleDecodeStart(key requestKey, event *AIFrameworkEvent) *RequestState {
	state, ok := c.requests[key]
	if !ok {
		return nil
	}

	state.InDecode = true
	if state.DecodeStartNs == 0 {
		state.DecodeStartNs = event.TimestampNs
	}
	return state
}

func (c *EventCorrelator) handleDecodeEnd(key requestKey, event *AIFrameworkEvent) *RequestState {
	state, ok := c.requests[key]
	if !ok {
		return nil
	}

	state.LastDecodeEndNs = event.TimestampNs
	state.DecodeIterations++
	state.GeneratedTokens += event.TokensGenerated
	return state
}

// evictOldest pops the front of the FIFO arrival queue in O(1).
// Already-completed requests (removed from map but still in queue) are
// lazily skipped without any index bookkeeping.
func (c *EventCorrelator) evictOldest() {
	for c.arrivalQueue.Len() > 0 {
		front := c.arrivalQueue.Front()
		c.arrivalQueue.Remove(front)
		key := front.Value.(requestKey)

		state, exists := c.requests[key]
		if !exists {
			// Already completed — lazy deletion, skip to next
			continue
		}

		// Clear queue element reference and evict
		state.queueElem = nil
		delete(c.requests, key)
		c.timedOutRequests++
		c.lastEvictedCount++
		return
	}
}

// CleanupStale removes requests older than the timeout
func (c *EventCorrelator) CleanupStale() int {
	c.mu.Lock()
	defer c.mu.Unlock()

	cutoff := time.Now().Add(-c.requestTimeout)
	removed := 0

	for k, v := range c.requests {
		if v.ArriveTime.Before(cutoff) {
			// Remove from FIFO queue before deleting from map
			if v.queueElem != nil {
				c.arrivalQueue.Remove(v.queueElem)
				v.queueElem = nil
			}
			delete(c.requests, k)
			c.timedOutRequests++
			removed++
		}
	}

	return removed
}

// GetActiveRequests returns the number of active requests
func (c *EventCorrelator) GetActiveRequests() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return len(c.requests)
}

// GetStatistics returns correlator statistics
func (c *EventCorrelator) GetStatistics() (total, completed, preempted, timedOut, evicted uint64) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.totalRequests, c.completedRequests, c.preemptedRequests, c.timedOutRequests, c.lastEvictedCount
}

// GetRequest returns the state of a specific request
func (c *EventCorrelator) GetRequest(high, low uint64, pid uint32) *RequestState {
	c.mu.RLock()
	defer c.mu.RUnlock()

	key := requestKey{high: high, low: low, pid: pid}
	if state, ok := c.requests[key]; ok {
		// Return a copy to avoid race conditions
		copy := *state
		return &copy
	}
	return nil
}
