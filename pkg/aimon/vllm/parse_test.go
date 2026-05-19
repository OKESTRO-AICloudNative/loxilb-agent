//go:build linux

package vllm

import (
	"encoding/binary"
	"sync/atomic"
	"testing"
	"unsafe"
)

// buildHeader writes a 24-byte ai_event_header into buf at offset 0.
// Returns the number of bytes written (always aiEventHeaderSize).
func buildHeader(buf []byte, pid, tid uint32, frameworkType, eventType uint8) int {
	binary.LittleEndian.PutUint64(buf[0:8], 1000000) // timestamp_ns
	binary.LittleEndian.PutUint32(buf[8:12], pid)
	binary.LittleEndian.PutUint32(buf[12:16], tid)
	buf[16] = frameworkType
	buf[17] = eventType
	buf[18] = 0                                  // event_flags
	buf[19] = 0                                  // reserved
	binary.LittleEndian.PutUint32(buf[20:24], 0) // padding
	return aiEventHeaderSize
}

// TestAIEventHeaderSizeMatchesC verifies the Go constant equals the C struct size.
func TestAIEventHeaderSizeMatchesC(t *testing.T) {
	// unsafe.Sizeof evaluates at compile time; this test documents the expectation.
	got := int(unsafe.Sizeof(EventHeader{}))
	if got != 24 {
		t.Fatalf("EventHeader size = %d; want 24 (run 'make check-sizes' in gpu-ebpf/ to cross-check C)", got)
	}
	if aiEventHeaderSize != 24 {
		t.Fatalf("aiEventHeaderSize = %d; want 24", aiEventHeaderSize)
	}
}

// TestParseEventRequestArrive constructs a synthetic binary blob (24-byte header + known payload)
// and calls parseEvent; asserts RequestIDHigh, RequestIDLow, and PromptTokens fields parse correctly.
func TestParseEventRequestArrive(t *testing.T) {
	// event_request_arrive payload: request_id_high(8) + request_id_low(8) + prompt_tokens(4) + reserved(4) = 24 bytes
	buf := make([]byte, aiEventHeaderSize+24)
	buildHeader(buf, 1234, 5678, AIFrameworkVLLM, AIEventRequestArrive)

	payload := buf[aiEventHeaderSize:]
	binary.LittleEndian.PutUint64(payload[0:8], 0xDEADBEEF12345678)  // request_id_high
	binary.LittleEndian.PutUint64(payload[8:16], 0xCAFEBABE87654321) // request_id_low
	binary.LittleEndian.PutUint32(payload[16:20], 512)               // prompt_tokens
	binary.LittleEndian.PutUint32(payload[20:24], 0)                 // reserved

	m := &VLLMMarkerMonitor{}
	event, err := m.parseEvent(buf)
	if err != nil {
		t.Fatalf("parseEvent returned error: %v", err)
	}

	if event.RequestIDHigh != 0xDEADBEEF12345678 {
		t.Errorf("RequestIDHigh = 0x%X; want 0xDEADBEEF12345678", event.RequestIDHigh)
	}
	if event.RequestIDLow != 0xCAFEBABE87654321 {
		t.Errorf("RequestIDLow = 0x%X; want 0xCAFEBABE87654321", event.RequestIDLow)
	}
	if event.PromptTokens != 512 {
		t.Errorf("PromptTokens = %d; want 512", event.PromptTokens)
	}
	if event.PID != 1234 {
		t.Errorf("PID = %d; want 1234", event.PID)
	}
	if event.TID != 5678 {
		t.Errorf("TID = %d; want 5678", event.TID)
	}
}

// TestParseEventAllTypes verifies non-zero payload fields for multiple event types.
func TestParseEventAllTypes(t *testing.T) {
	tests := []struct {
		name      string
		eventType uint8
		payload   func(buf []byte)
		check     func(t *testing.T, m *VLLMMarkerMonitor, buf []byte)
	}{
		{
			name:      "ScheduleEnd",
			eventType: AIEventScheduleEnd,
			payload: func(buf []byte) {
				// event_schedule_end: batch_size(4) + scheduled_tokens(4) + prefill_tokens(4) +
				// decode_tokens(4) + preempted_requests(4) + reserved(4) + duration_ns(8) = 32
				binary.LittleEndian.PutUint32(buf[0:4], 8)         // batch_size
				binary.LittleEndian.PutUint32(buf[4:8], 1024)      // scheduled_tokens
				binary.LittleEndian.PutUint32(buf[8:12], 768)      // prefill_tokens
				binary.LittleEndian.PutUint32(buf[12:16], 256)     // decode_tokens
				binary.LittleEndian.PutUint32(buf[16:20], 2)       // preempted_requests
				binary.LittleEndian.PutUint32(buf[20:24], 0)       // reserved
				binary.LittleEndian.PutUint64(buf[24:32], 5000000) // duration_ns
			},
			check: func(t *testing.T, m *VLLMMarkerMonitor, buf []byte) {
				event, err := m.parseEvent(buf)
				if err != nil {
					t.Fatalf("parseEvent error: %v", err)
				}
				if event.BatchSize != 8 {
					t.Errorf("BatchSize = %d; want 8", event.BatchSize)
				}
				if event.ScheduledTokens != 1024 {
					t.Errorf("ScheduledTokens = %d; want 1024", event.ScheduledTokens)
				}
				if event.PrefillTokens != 768 {
					t.Errorf("PrefillTokens = %d; want 768", event.PrefillTokens)
				}
				if event.DecodeTokens != 256 {
					t.Errorf("DecodeTokens = %d; want 256", event.DecodeTokens)
				}
				if event.PreemptedRequests != 2 {
					t.Errorf("PreemptedRequests = %d; want 2", event.PreemptedRequests)
				}
				if event.DurationNs != 5000000 {
					t.Errorf("DurationNs = %d; want 5000000", event.DurationNs)
				}
			},
		},
		{
			name:      "PrefillEnd",
			eventType: AIEventPrefillEnd,
			payload: func(buf []byte) {
				// event_prefill_end: request_id_high(8) + request_id_low(8) + num_tokens(4) +
				// reserved(4) + duration_ns(8) = 32
				binary.LittleEndian.PutUint64(buf[0:8], 0xAAAAAAAA)
				binary.LittleEndian.PutUint64(buf[8:16], 0xBBBBBBBB)
				binary.LittleEndian.PutUint32(buf[16:20], 256)     // num_tokens
				binary.LittleEndian.PutUint32(buf[20:24], 0)       // reserved
				binary.LittleEndian.PutUint64(buf[24:32], 3000000) // duration_ns
			},
			check: func(t *testing.T, m *VLLMMarkerMonitor, buf []byte) {
				event, err := m.parseEvent(buf)
				if err != nil {
					t.Fatalf("parseEvent error: %v", err)
				}
				if event.RequestIDHigh != 0xAAAAAAAA {
					t.Errorf("RequestIDHigh = 0x%X; want 0xAAAAAAAA", event.RequestIDHigh)
				}
				if event.NumTokens != 256 {
					t.Errorf("NumTokens = %d; want 256", event.NumTokens)
				}
				if event.DurationNs != 3000000 {
					t.Errorf("DurationNs = %d; want 3000000", event.DurationNs)
				}
			},
		},
		{
			name:      "DecodeEnd",
			eventType: AIEventDecodeEnd,
			payload: func(buf []byte) {
				// event_decode_end: batch_size(4) + tokens_generated(4) + duration_ns(8) = 16
				binary.LittleEndian.PutUint32(buf[0:4], 4)       // batch_size
				binary.LittleEndian.PutUint32(buf[4:8], 32)      // tokens_generated
				binary.LittleEndian.PutUint64(buf[8:16], 100000) // duration_ns
			},
			check: func(t *testing.T, m *VLLMMarkerMonitor, buf []byte) {
				event, err := m.parseEvent(buf)
				if err != nil {
					t.Fatalf("parseEvent error: %v", err)
				}
				if event.BatchSize != 4 {
					t.Errorf("BatchSize = %d; want 4", event.BatchSize)
				}
				if event.TokensGenerated != 32 {
					t.Errorf("TokensGenerated = %d; want 32", event.TokensGenerated)
				}
				if event.DurationNs != 100000 {
					t.Errorf("DurationNs = %d; want 100000", event.DurationNs)
				}
			},
		},
		{
			name:      "KVCacheAlloc",
			eventType: AIEventKVCacheAlloc,
			payload: func(buf []byte) {
				// event_kv_cache_alloc: request_id_high(8) + request_id_low(8) +
				// blocks(4) + reserved(4) + bytes(8) = 32
				binary.LittleEndian.PutUint64(buf[0:8], 0x1111111111111111)
				binary.LittleEndian.PutUint64(buf[8:16], 0x2222222222222222)
				binary.LittleEndian.PutUint32(buf[16:20], 16)      // blocks
				binary.LittleEndian.PutUint32(buf[20:24], 0)       // reserved
				binary.LittleEndian.PutUint64(buf[24:32], 1048576) // bytes (1MB)
			},
			check: func(t *testing.T, m *VLLMMarkerMonitor, buf []byte) {
				event, err := m.parseEvent(buf)
				if err != nil {
					t.Fatalf("parseEvent error: %v", err)
				}
				if event.RequestIDHigh != 0x1111111111111111 {
					t.Errorf("RequestIDHigh = 0x%X; want 0x1111111111111111", event.RequestIDHigh)
				}
				if event.Blocks != 16 {
					t.Errorf("Blocks = %d; want 16", event.Blocks)
				}
				if event.Bytes != 1048576 {
					t.Errorf("Bytes = %d; want 1048576", event.Bytes)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Allocate buffer large enough for header + largest payload (32 bytes)
			buf := make([]byte, aiEventHeaderSize+32)
			buildHeader(buf, 100, 200, AIFrameworkVLLM, tt.eventType)
			tt.payload(buf[aiEventHeaderSize:])

			m := &VLLMMarkerMonitor{}
			tt.check(t, m, buf)
		})
	}
}

// TestParseEventTooShort verifies that parseEvent rejects data shorter than the header.
func TestParseEventTooShort(t *testing.T) {
	m := &VLLMMarkerMonitor{}

	_, err := m.parseEvent([]byte{0, 1, 2})
	if err == nil {
		t.Fatal("expected error for short data, got nil")
	}
}

// TestParseEventUnknownType verifies that event type 0xFF:
//   - does NOT return an error
//   - increments unknownEventTypes (not parseErrors)
//   - does NOT panic when selfMetrics is nil (nil-guard coverage)
func TestParseEventUnknownType(t *testing.T) {
	buf := make([]byte, aiEventHeaderSize) // header only, no payload — unknown type should not crash on empty payload
	buildHeader(buf, 9999, 1, AIFrameworkVLLM, 0xFF)

	m := &VLLMMarkerMonitor{} // selfMetrics intentionally nil — nil-guard must prevent panic
	_, err := m.parseEvent(buf)
	if err != nil {
		t.Fatalf("parseEvent returned error for unknown event type: %v", err)
	}

	got := atomic.LoadUint64(&m.unknownEventTypes)
	if got != 1 {
		t.Errorf("unknownEventTypes = %d; want 1", got)
	}

	if m.parseErrors != 0 {
		t.Errorf("parseErrors = %d; want 0 — unknown event type must NOT increment parseErrors", m.parseErrors)
	}
}
