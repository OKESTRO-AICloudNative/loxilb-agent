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
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestNewSafetyBreaker tests safety breaker creation
func TestNewSafetyBreaker(t *testing.T) {
	callback := func() {
		// Callback for testing
	}

	sb := NewSafetyBreaker(1000, 50000, callback)
	require.NotNil(t, sb)

	assert.Equal(t, 1000, sb.maxEventsPerSec)
	assert.Equal(t, int64(50000), sb.maxProbeRuntimeNs)
	assert.NotNil(t, sb.detachCallback)
}

// TestSafetyBreakerRecordEvent tests event recording
func TestSafetyBreakerRecordEvent(t *testing.T) {
	sb := NewSafetyBreaker(1000, 50000, nil)

	// Record events
	for i := 0; i < 10; i++ {
		sb.RecordEvent()
	}

	stats := sb.GetStats()
	assert.Equal(t, uint64(10), stats.CurrentEventCount)
}

// TestSafetyBreakerGetStats tests statistics retrieval
func TestSafetyBreakerGetStats(t *testing.T) {
	sb := NewSafetyBreaker(1000, 50000, nil)

	sb.RecordEvent()
	sb.RecordEvent()

	stats := sb.GetStats()
	assert.Equal(t, 1000, stats.MaxEventsPerSec)
	assert.Equal(t, int64(50000), stats.MaxProbeRuntimeNs)
	assert.Equal(t, uint64(2), stats.CurrentEventCount)
	assert.Equal(t, uint64(0), stats.TriggerCount)
	assert.False(t, stats.LastResetTime.IsZero())
}

// TestSafetyBreakerTrigger tests safety mechanism trigger
func TestSafetyBreakerTrigger(t *testing.T) {
	triggered := false
	callback := func() {
		triggered = true
	}

	// Set very low limit to trigger easily
	sb := NewSafetyBreaker(5, 50000, callback)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Phase 3 DEP-03 (D-10/D-12): Monitor signature is now (ctx) error;
	// use a done channel to capture goroutine completion + return value.
	done := make(chan error, 1)
	go func() { done <- sb.Monitor(ctx) }()

	// Record many events to exceed threshold
	for i := 0; i < 100; i++ {
		sb.RecordEvent()
	}

	// Wait a bit for monitor to check
	time.Sleep(1500 * time.Millisecond)

	// Cancel context and wait for goroutine
	cancel()
	monErr := <-done
	assert.NoError(t, monErr, "context.Canceled MUST NOT propagate as a Monitor() error per D-12")

	// Verify callback was triggered
	assert.True(t, triggered, "Safety breaker should have been triggered")

	stats := sb.GetStats()
	assert.Greater(t, stats.TriggerCount, uint64(0))
}

// TestSafetyBreakerNoTrigger tests that low event rates don't trigger
func TestSafetyBreakerNoTrigger(t *testing.T) {
	triggered := false
	callback := func() {
		triggered = true
	}

	// Set high limit
	sb := NewSafetyBreaker(10000, 50000, callback)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	// Phase 3 DEP-03 (D-10/D-12): Monitor signature is now (ctx) error.
	done := make(chan error, 1)
	go func() { done <- sb.Monitor(ctx) }()

	// Record few events (below threshold)
	for i := 0; i < 10; i++ {
		sb.RecordEvent()
	}

	// Wait for context timeout
	<-ctx.Done()
	monErr := <-done
	// Note: in this test the deadline expires before cancel(); ctx.Err() ==
	// context.DeadlineExceeded, which IS surfaced by Monitor per D-12 (only
	// context.Canceled is masked). Either nil or DeadlineExceeded is
	// acceptable; both indicate clean shutdown.
	assert.True(t, monErr == nil || monErr == context.DeadlineExceeded,
		"expected nil or context.DeadlineExceeded from Monitor, got %v", monErr)

	// Verify callback was NOT triggered
	assert.False(t, triggered, "Safety breaker should not have been triggered")

	stats := sb.GetStats()
	assert.Equal(t, uint64(0), stats.TriggerCount)
}

// TestSafetyBreakerReset tests counter reset
func TestSafetyBreakerReset(t *testing.T) {
	sb := NewSafetyBreaker(1000, 50000, nil)

	// Record events
	for i := 0; i < 50; i++ {
		sb.RecordEvent()
	}

	stats1 := sb.GetStats()
	assert.Equal(t, uint64(50), stats1.CurrentEventCount)

	// Run monitor briefly to trigger reset
	ctx, cancel := context.WithCancel(context.Background())
	// Phase 3 DEP-03 (D-10/D-12): Monitor signature is now (ctx) error.
	done := make(chan error, 1)
	go func() { done <- sb.Monitor(ctx) }()

	time.Sleep(1500 * time.Millisecond)
	cancel()
	monErr := <-done
	assert.NoError(t, monErr, "context.Canceled MUST NOT propagate as a Monitor() error per D-12")

	stats2 := sb.GetStats()
	// Counter should be reset after check interval
	assert.Equal(t, uint64(0), stats2.CurrentEventCount)
}
