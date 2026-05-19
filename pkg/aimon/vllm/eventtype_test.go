//go:build linux

package vllm

import (
	"sync/atomic"
	"testing"

	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/aimon/common"
)

// TestEventTypeValues asserts that every Go EventType constant matches
// the corresponding AI_EVENT_* #define in ai_framework_common.bpf.h.
// This test prevents silent drift between the C and Go enumerations.
func TestEventTypeValues(t *testing.T) {
	// Test local vllm package constants (used in parseEvent switch)
	localTests := []struct {
		name  string
		got   uint8
		want  uint8
	}{
		{"AIEventRequestArrive", AIEventRequestArrive, 1},
		{"AIEventRequestComplete", AIEventRequestComplete, 2},
		{"AIEventRequestPreempt", AIEventRequestPreempt, 3},
		{"AIEventRequestError", AIEventRequestError, 4},
		{"AIEventBatchStart", AIEventBatchStart, 10},
		{"AIEventBatchEnd", AIEventBatchEnd, 11},
		{"AIEventScheduleStart", AIEventScheduleStart, 12},
		{"AIEventScheduleEnd", AIEventScheduleEnd, 13},
		{"AIEventInferenceStart", AIEventInferenceStart, 20},
		{"AIEventInferenceEnd", AIEventInferenceEnd, 21},
		{"AIEventPrefillStart", AIEventPrefillStart, 22},
		{"AIEventPrefillEnd", AIEventPrefillEnd, 23},
		{"AIEventDecodeStart", AIEventDecodeStart, 24},
		{"AIEventDecodeEnd", AIEventDecodeEnd, 25},
		{"AIEventForwardStart", AIEventForwardStart, 26},
		{"AIEventForwardEnd", AIEventForwardEnd, 27},
		{"AIEventAttentionStart", AIEventAttentionStart, 28},
		{"AIEventAttentionEnd", AIEventAttentionEnd, 29},
		{"AIEventKVCacheAlloc", AIEventKVCacheAlloc, 30},
		{"AIEventKVCacheFree", AIEventKVCacheFree, 31},
		{"AIEventKVCacheHit", AIEventKVCacheHit, 32},
		{"AIEventSampleStart", AIEventSampleStart, 40},
		{"AIEventSampleEnd", AIEventSampleEnd, 41},
		{"AIEventDraftStart", AIEventDraftStart, 45},
		{"AIEventDraftEnd", AIEventDraftEnd, 46},
		{"AIEventHello", AIEventHello, 50},
	}

	for _, tt := range localTests {
		t.Run("local/"+tt.name, func(t *testing.T) {
			if tt.got != tt.want {
				t.Errorf("%s = %d; want %d (must match AI_EVENT_* in ai_framework_common.bpf.h)",
					tt.name, tt.got, tt.want)
			}
		})
	}

	// Test common package EventType constants (used in ProcessEvent switch)
	commonTests := []struct {
		name string
		got  common.EventType
		want common.EventType
	}{
		{"EventRequestArrive", common.EventRequestArrive, 1},
		{"EventRequestComplete", common.EventRequestComplete, 2},
		{"EventRequestPreempt", common.EventRequestPreempt, 3},
		{"EventRequestError", common.EventRequestError, 4},
		{"EventBatchStart", common.EventBatchStart, 10},
		{"EventBatchEnd", common.EventBatchEnd, 11},
		{"EventScheduleStart", common.EventScheduleStart, 12},
		{"EventScheduleEnd", common.EventScheduleEnd, 13},
		{"EventInferenceStart", common.EventInferenceStart, 20},
		{"EventInferenceEnd", common.EventInferenceEnd, 21},
		{"EventPrefillStart", common.EventPrefillStart, 22},
		{"EventPrefillEnd", common.EventPrefillEnd, 23},
		{"EventDecodeStart", common.EventDecodeStart, 24},
		{"EventDecodeEnd", common.EventDecodeEnd, 25},
		{"EventForwardStart", common.EventForwardStart, 26},
		{"EventForwardEnd", common.EventForwardEnd, 27},
		{"EventAttentionStart", common.EventAttentionStart, 28},
		{"EventAttentionEnd", common.EventAttentionEnd, 29},
		{"EventCacheAlloc", common.EventCacheAlloc, 30},
		{"EventCacheFree", common.EventCacheFree, 31},
		{"EventCacheHit", common.EventCacheHit, 32},
		{"EventSampleStart", common.EventSampleStart, 40},
		{"EventSampleEnd", common.EventSampleEnd, 41},
		{"EventDraftStart", common.EventDraftStart, 45},
		{"EventDraftEnd", common.EventDraftEnd, 46},
		{"EventHello", common.EventHello, 50},
	}

	for _, tt := range commonTests {
		t.Run("common/"+tt.name, func(t *testing.T) {
			if tt.got != tt.want {
				t.Errorf("%s = %d; want %d (must match AI_EVENT_* in ai_framework_common.bpf.h)",
					tt.name, tt.got, tt.want)
			}
		})
	}

	// Verify local and common constants are consistent with each other
	crossCheckTests := []struct {
		name       string
		local      uint8
		commonType common.EventType
	}{
		{"RequestArrive", AIEventRequestArrive, common.EventRequestArrive},
		{"RequestComplete", AIEventRequestComplete, common.EventRequestComplete},
		{"RequestPreempt", AIEventRequestPreempt, common.EventRequestPreempt},
		{"RequestError", AIEventRequestError, common.EventRequestError},
		{"BatchStart", AIEventBatchStart, common.EventBatchStart},
		{"BatchEnd", AIEventBatchEnd, common.EventBatchEnd},
		{"ScheduleStart", AIEventScheduleStart, common.EventScheduleStart},
		{"ScheduleEnd", AIEventScheduleEnd, common.EventScheduleEnd},
		{"InferenceStart", AIEventInferenceStart, common.EventInferenceStart},
		{"InferenceEnd", AIEventInferenceEnd, common.EventInferenceEnd},
		{"PrefillStart", AIEventPrefillStart, common.EventPrefillStart},
		{"PrefillEnd", AIEventPrefillEnd, common.EventPrefillEnd},
		{"DecodeStart", AIEventDecodeStart, common.EventDecodeStart},
		{"DecodeEnd", AIEventDecodeEnd, common.EventDecodeEnd},
		{"ForwardStart", AIEventForwardStart, common.EventForwardStart},
		{"ForwardEnd", AIEventForwardEnd, common.EventForwardEnd},
		{"AttentionStart", AIEventAttentionStart, common.EventAttentionStart},
		{"AttentionEnd", AIEventAttentionEnd, common.EventAttentionEnd},
		{"KVCacheAlloc", AIEventKVCacheAlloc, common.EventCacheAlloc},
		{"KVCacheFree", AIEventKVCacheFree, common.EventCacheFree},
		{"KVCacheHit", AIEventKVCacheHit, common.EventCacheHit},
		{"SampleStart", AIEventSampleStart, common.EventSampleStart},
		{"SampleEnd", AIEventSampleEnd, common.EventSampleEnd},
		{"DraftStart", AIEventDraftStart, common.EventDraftStart},
		{"DraftEnd", AIEventDraftEnd, common.EventDraftEnd},
		{"Hello", AIEventHello, common.EventHello},
	}

	for _, tt := range crossCheckTests {
		t.Run("crosscheck/"+tt.name, func(t *testing.T) {
			if tt.local != uint8(tt.commonType) {
				t.Errorf("local AIEvent%s (%d) != common.Event%s (%d)",
					tt.name, tt.local, tt.name, tt.commonType)
			}
		})
	}
}

// TestParseEventUnknownTypeIncrementsUnknownCounter verifies that parseEvent
// increments unknownEventTypes (not parseErrors) when encountering an unknown event type.
func TestParseEventUnknownTypeIncrementsUnknownCounter(t *testing.T) {
	m := &VLLMMarkerMonitor{}

	// Use an event type value that doesn't match any defined constant
	unknownType := uint8(255)
	buf := make([]byte, aiEventHeaderSize)
	buildHeader(buf, 1234, 5678, AIFrameworkVLLM, unknownType)

	_, err := m.parseEvent(buf)
	if err != nil {
		t.Fatalf("parseEvent returned error for unknown type: %v", err)
	}

	if got := atomic.LoadUint64(&m.unknownEventTypes); got != 1 {
		t.Errorf("unknownEventTypes = %d; want 1 after unknown event type", got)
	}
	if m.parseErrors != 0 {
		t.Errorf("parseErrors = %d; want 0 — unknown event type must NOT increment parseErrors", m.parseErrors)
	}

	// Verify a second unknown event increments again
	_, _ = m.parseEvent(buf)
	if got := atomic.LoadUint64(&m.unknownEventTypes); got != 2 {
		t.Errorf("unknownEventTypes = %d; want 2 after two unknown events", got)
	}
	if m.parseErrors != 0 {
		t.Errorf("parseErrors = %d; want 0 after two unknown events", m.parseErrors)
	}
}
