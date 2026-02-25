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
	"fmt"
	"sync"
	"time"
)

// TimeWindow represents a nanosecond-precision time range for an inference phase.
type TimeWindow struct {
	StartNs uint64
	EndNs   uint64
}

// ContainsNs returns true if tsNs falls within this closed window.
// A window with EndNs == 0 is considered open (not yet closed) and never contains anything.
func (w TimeWindow) ContainsNs(tsNs uint64) bool {
	return w.EndNs > 0 && tsNs >= w.StartNs && tsNs <= w.EndNs
}

// CUDAPhaseStats accumulates CUDA statistics attributed to inference phases.
type CUDAPhaseStats struct {
	PrefillMemAllocBytes uint64
	DecodeMemAllocBytes  uint64
	PrefillKernelCount   uint64
	DecodeKernelCount    uint64
	PrefillKernelNs      uint64
	DecodeKernelNs       uint64
}

// NetworkStats tracks network-level statistics for a request.
type NetworkStats struct {
	SrcAddr      string
	DstAddr      string
	BytesReceived uint64
	BytesSent    uint64
	RTTUs        uint32
	Retransmits  uint32
}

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

	// Phase windows for cross-layer correlation
	PrefillWindow TimeWindow
	DecodeWindows []TimeWindow
	CUDA          CUDAPhaseStats
	Network       NetworkStats
	currentPhase  string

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

	// pidIndex provides O(1) PID → request lookup for cross-layer correlation.
	// Outer key is PID, inner key is "high:low" request ID string.
	// Maintained in lock-step with requests map: added in handleRequestArrive,
	// removed in handleRequestComplete and CleanupStale.
	pidIndex map[uint32]map[string]*RequestState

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
		pidIndex:       make(map[uint32]map[string]*RequestState),
		arrivalQueue:   list.New(),
		requestTimeout: requestTimeout,
		maxRequests:    maxRequests,
	}
}

// pidIndexKey returns the string key used in pidIndex for a request ID pair.
func pidIndexKey(high, low uint64) string {
	return fmt.Sprintf("%d:%d", high, low)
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

	// Maintain pidIndex in lock-step
	reqID := pidIndexKey(key.high, key.low)
	if c.pidIndex[key.pid] == nil {
		c.pidIndex[key.pid] = make(map[string]*RequestState)
	}
	c.pidIndex[key.pid][reqID] = state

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

	// Remove from pidIndex in lock-step
	reqID := pidIndexKey(key.high, key.low)
	if pidMap, ok := c.pidIndex[key.pid]; ok {
		delete(pidMap, reqID)
		if len(pidMap) == 0 {
			delete(c.pidIndex, key.pid)
		}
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
		// Maintain pidIndex for implicit request creation
		reqID := pidIndexKey(key.high, key.low)
		if c.pidIndex[key.pid] == nil {
			c.pidIndex[key.pid] = make(map[string]*RequestState)
		}
		c.pidIndex[key.pid][reqID] = state
	}

	state.InPrefill = true
	state.PrefillStartNs = event.TimestampNs
	state.PromptTokens = event.Tokens
	state.currentPhase = "prefill"
	state.PrefillWindow.StartNs = event.TimestampNs
	return state
}

func (c *EventCorrelator) handlePrefillEnd(key requestKey, event *AIFrameworkEvent) *RequestState {
	state, ok := c.requests[key]
	if !ok {
		return nil
	}

	state.InPrefill = false
	state.PrefillEndNs = event.TimestampNs
	state.currentPhase = ""
	state.PrefillWindow.EndNs = event.TimestampNs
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
	state.currentPhase = "decode"
	state.DecodeWindows = append(state.DecodeWindows, TimeWindow{StartNs: event.TimestampNs})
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
	state.currentPhase = ""
	// Close the last decode window (bounds-check before indexing)
	if n := len(state.DecodeWindows); n > 0 {
		state.DecodeWindows[n-1].EndNs = event.TimestampNs
	}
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
		// Remove from pidIndex in lock-step
		reqID := pidIndexKey(key.high, key.low)
		if pidMap, ok := c.pidIndex[key.pid]; ok {
			delete(pidMap, reqID)
			if len(pidMap) == 0 {
				delete(c.pidIndex, key.pid)
			}
		}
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
			// Remove from pidIndex in lock-step
			reqID := pidIndexKey(k.high, k.low)
			if pidMap, ok := c.pidIndex[k.pid]; ok {
				delete(pidMap, reqID)
				if len(pidMap) == 0 {
					delete(c.pidIndex, k.pid)
				}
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

// LookupActiveRequestForPID finds the active request for a PID whose phase
// window contains the given timestamp. Uses pidIndex for O(1) PID lookup,
// then scans only that PID's typically 1-3 requests — NO full scan of all
// active requests across all PIDs.
// Returns the most-recently-arrived request for the PID as fallback if no
// phase window matches.
func (c *EventCorrelator) LookupActiveRequestForPID(pid uint32, tsNs uint64) *RequestState {
	c.mu.RLock()
	defer c.mu.RUnlock()

	pidMap, ok := c.pidIndex[pid]
	if !ok || len(pidMap) == 0 {
		return nil
	}

	// Scan the PID's requests for a phase window containing tsNs
	var fallback *RequestState
	for _, state := range pidMap {
		// Check prefill window
		if state.PrefillWindow.ContainsNs(tsNs) {
			return state
		}
		// Check decode windows
		for _, dw := range state.DecodeWindows {
			if dw.ContainsNs(tsNs) {
				return state
			}
		}
		// Track most-recently-arrived as fallback
		if fallback == nil || state.ArriveTime.After(fallback.ArriveTime) {
			fallback = state
		}
	}

	return fallback
}
