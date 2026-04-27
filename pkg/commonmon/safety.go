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

package commonmon

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"
)

// SafetyBreaker implements runtime safety mechanisms for eBPF probes
// Automatically detaches probes if they exceed resource limits
type SafetyBreaker struct {
	maxEventsPerSec   int
	maxProbeRuntimeNs int64
	detachCallback    func()

	// Statistics
	eventCount    uint64
	lastResetTime time.Time
	triggerCount  uint64
	mu            sync.RWMutex
}

// NewSafetyBreaker creates a new safety breaker
func NewSafetyBreaker(maxEventsPerSec int, maxProbeRuntimeNs int64, detachCallback func()) *SafetyBreaker {
	return &SafetyBreaker{
		maxEventsPerSec:   maxEventsPerSec,
		maxProbeRuntimeNs: maxProbeRuntimeNs,
		detachCallback:    detachCallback,
		lastResetTime:     time.Now(),
	}
}

// RecordEvent records a single event
func (sb *SafetyBreaker) RecordEvent() {
	sb.mu.Lock()
	defer sb.mu.Unlock()
	sb.eventCount++
}

// Monitor runs the safety breaker monitoring loop.
// Phase 3 DEP-03 (D-10/D-12): converted from sync.WaitGroup-based signature
// to errgroup-compatible signature. context.Canceled is treated as a clean
// shutdown signal (returns nil); only "real" errors propagate to callers.
func (sb *SafetyBreaker) Monitor(ctx context.Context) error {
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	slog.Info("safety breaker monitoring started")

	for {
		select {
		case <-ctx.Done():
			slog.Info("safety breaker monitoring stopped")
			if errors.Is(ctx.Err(), context.Canceled) {
				return nil // D-12: clean shutdown is NOT an error
			}
			return ctx.Err()
		case <-ticker.C:
			sb.check()
		}
	}
}

// check evaluates current metrics and triggers safety mechanism if needed
func (sb *SafetyBreaker) check() {
	sb.mu.Lock()
	defer sb.mu.Unlock()

	now := time.Now()
	elapsed := now.Sub(sb.lastResetTime)

	// Calculate events per second
	eventsPerSec := float64(sb.eventCount) / elapsed.Seconds()

	// Check if threshold exceeded
	if eventsPerSec > float64(sb.maxEventsPerSec) {
		slog.Warn("safety breaker event rate exceeded",
			"events_per_sec", eventsPerSec,
			"limit", sb.maxEventsPerSec)
		sb.trigger()
	}

	// Reset counters
	sb.eventCount = 0
	sb.lastResetTime = now
}

// trigger activates the safety mechanism
func (sb *SafetyBreaker) trigger() {
	sb.triggerCount++
	slog.Error("safety breaker limit exceeded — triggering detach", "trigger_count", sb.triggerCount)

	if sb.detachCallback != nil {
		sb.detachCallback()
	}
}

// GetStats returns current safety breaker statistics
func (sb *SafetyBreaker) GetStats() SafetyBreakerStats {
	sb.mu.RLock()
	defer sb.mu.RUnlock()

	return SafetyBreakerStats{
		MaxEventsPerSec:   sb.maxEventsPerSec,
		MaxProbeRuntimeNs: sb.maxProbeRuntimeNs,
		CurrentEventCount: sb.eventCount,
		TriggerCount:      sb.triggerCount,
		LastResetTime:     sb.lastResetTime,
	}
}

// SafetyBreakerStats holds safety breaker statistics
type SafetyBreakerStats struct {
	MaxEventsPerSec   int
	MaxProbeRuntimeNs int64
	CurrentEventCount uint64
	TriggerCount      uint64
	LastResetTime     time.Time
}
