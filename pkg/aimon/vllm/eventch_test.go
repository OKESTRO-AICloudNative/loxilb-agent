//go:build linux
// +build linux

package vllm

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/aimon/common"
)

// TestVLLMMarkerMonitor_EventChPublishes verifies that calling ProcessEvent
// with a RequestComplete event results in one item on EventCh().
func TestVLLMMarkerMonitor_EventChPublishes(t *testing.T) {
	mon := NewVLLMMarkerMonitor(nil)

	// Initialize metrics so ProcessEvent doesn't early-return
	mon.metrics = common.NewVLLMMetrics()
	mon.instance = "test"
	mon.deviceID = "0"

	// Create a RequestComplete event
	event := &common.AIFrameworkEvent{
		TimestampNs:   1000,
		PID:           42,
		TID:           42,
		FrameworkType: common.FrameworkVLLM,
		EventType:     common.EventRequestComplete,
		RequestIDHigh: 1,
		RequestIDLow:  2,
		TotalTokens:   100,
		Status:        0, // success
	}

	// Call ProcessEvent directly — should emit to outEventCh
	if err := mon.ProcessEvent(context.Background(), event); err != nil {
		t.Fatalf("ProcessEvent returned error: %v", err)
	}

	// Assert the event was received on EventCh
	select {
	case received := <-mon.EventCh():
		if received.PID != 42 {
			t.Errorf("expected PID 42, got %d", received.PID)
		}
		if received.EventType != common.EventRequestComplete {
			t.Errorf("expected EventRequestComplete, got %d", received.EventType)
		}
		if received.RequestIDHigh != 1 || received.RequestIDLow != 2 {
			t.Errorf("request ID mismatch: got %d-%d", received.RequestIDHigh, received.RequestIDLow)
		}
	case <-time.After(1 * time.Second):
		t.Fatal("timed out waiting for event on EventCh()")
	}
}

// TestVLLMMarkerMonitor_EventChNonBlocking verifies that ProcessEvent does
// not block when outEventCh is full, and increments the drop counter.
func TestVLLMMarkerMonitor_EventChNonBlocking(t *testing.T) {
	mon := NewVLLMMarkerMonitor(nil)
	mon.metrics = common.NewVLLMMetrics()
	mon.instance = "test"
	mon.deviceID = "0"

	// Fill the outEventCh to capacity
	for i := 0; i < outEventChSize; i++ {
		mon.outEventCh <- common.AIFrameworkEvent{}
	}

	// ProcessEvent must not block even with a full channel
	event := &common.AIFrameworkEvent{
		EventType: common.EventRequestComplete,
		Status:    0,
	}

	done := make(chan struct{})
	go func() {
		mon.ProcessEvent(context.Background(), event)
		close(done)
	}()

	select {
	case <-done:
		// Good — didn't block
	case <-time.After(1 * time.Second):
		t.Fatal("ProcessEvent blocked on full outEventCh")
	}

	if atomic.LoadUint64(&mon.outEventsDropped) == 0 {
		t.Error("expected outEventsDropped > 0 when channel is full")
	}
}

// TestVLLMMarkerMonitor_EventChAllTypes verifies that all event types
// (not just RequestComplete) are published to EventCh.
func TestVLLMMarkerMonitor_EventChAllTypes(t *testing.T) {
	mon := NewVLLMMarkerMonitor(nil)
	mon.metrics = common.NewVLLMMetrics()
	mon.instance = "test"
	mon.deviceID = "0"

	eventTypes := []common.EventType{
		common.EventRequestArrive,
		common.EventScheduleStart,
		common.EventScheduleEnd,
		common.EventPrefillEnd,
		common.EventDecodeEnd,
		common.EventRequestComplete,
	}

	ctx := context.Background()
	for _, et := range eventTypes {
		event := &common.AIFrameworkEvent{
			EventType: et,
			PID:       100,
		}
		// PrefillEnd and DecodeEnd early-return if DurationNs == 0.
		if et == common.EventPrefillEnd || et == common.EventDecodeEnd {
			event.DurationNs = 1000000 // 1ms
		}
		mon.ProcessEvent(ctx, event)
	}

	// Should receive all events
	for i, expected := range eventTypes {
		select {
		case received := <-mon.EventCh():
			if received.EventType != expected {
				t.Errorf("event %d: expected type %d, got %d", i, expected, received.EventType)
			}
		case <-time.After(1 * time.Second):
			t.Fatalf("timed out waiting for event %d (type %d)", i, expected)
		}
	}
}
