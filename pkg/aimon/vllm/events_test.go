//go:build linux

package vllm

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestParseEvent_MalformedLengthPrefix exercises the header bounds-check
// (parseEvent line 859) by feeding inputs shorter than aiEventHeaderSize.
// Each subtest asserts:
//   - parseEvent does not panic
//   - parseEvent returns (nil, non-nil err)
//
// This pins the panic-free invariant on the malformed-length-prefix branch
// per plan 09-04 must_haves.truths.
func TestParseEvent_MalformedLengthPrefix(t *testing.T) {
	// well-formed-but-truncated: build a full header then slice off the
	// last byte. Exercises the bounds-check on a structurally valid prefix
	// (catches off-by-one regressions where parseEvent treats
	// aiEventHeaderSize-1 as "close enough").
	wellFormedTruncated := make([]byte, aiEventHeaderSize)
	buildHeader(wellFormedTruncated, 1234, 5678, AIFrameworkVLLM, AIEventRequestArrive)
	wellFormedTruncated = wellFormedTruncated[:aiEventHeaderSize-1]

	cases := []struct {
		name string
		buf  []byte
	}{
		{
			name: "empty",
			buf:  []byte{},
		},
		{
			name: "single_byte",
			buf:  []byte{0x00},
		},
		{
			name: "header_minus_one_zero_filled",
			buf:  make([]byte, aiEventHeaderSize-1),
		},
		{
			name: "header_minus_one_well_formed_truncated",
			buf:  wellFormedTruncated,
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			m := &VLLMMarkerMonitor{}

			require.NotPanics(t, func() {
				_, _ = m.parseEvent(tc.buf)
			}, "parseEvent must not panic on malformed-length-prefix input")

			event, err := m.parseEvent(tc.buf)
			require.Nil(t, event, "event must be nil for short header")
			require.Error(t, err, "error must be non-nil for short header")
		})
	}
}

// TestParseEvent_TruncatedPayload_PerEventType exercises every event-type
// payload-guard threshold in parseEvent (lines 890-1013). For each handled
// event-type, supply a valid header but a payload shorter than the
// branch-specific `if len(payload) >= N` threshold.
//
// Production behavior on truncated payload (verified against
// vllm_marker_monitor.go lines 890-1013): the branch simply skips field
// extraction and returns (event, nil) with zero/default payload fields.
// The load-bearing assertion is the non-panic invariant — assertions on the
// (event, err) tuple are non-fatal (assert.*) so the test does not falsely
// fail if the parser's tolerant-mode contract is later tightened.
//
// Coverage map (payload threshold per event-type, from
// vllm_marker_monitor.go):
//
//	AIEventRequestArrive  (1):  payload >= 24
//	AIEventScheduleStart  (12): payload >= 8
//	AIEventDecodeEnd      (25): payload >= 16
//	AIEventForwardStart   (26): payload >= 8
//	AIEventSampleStart    (40): payload >= 8
//	AIEventKVCacheAlloc   (30): payload >= 32
//
// 6 subtests > the 5-subtest minimum mandated by 09-04-PLAN <behavior>.
func TestParseEvent_TruncatedPayload_PerEventType(t *testing.T) {
	cases := []struct {
		name         string
		eventType    uint8
		threshold    int // smallest payload length that activates the branch
		truncatedLen int // strictly less than threshold to force the skip-path
	}{
		{
			name:         "RequestArrive_payload_lt_24",
			eventType:    AIEventRequestArrive,
			threshold:    24,
			truncatedLen: 23,
		},
		{
			name:         "ScheduleStart_payload_lt_8",
			eventType:    AIEventScheduleStart,
			threshold:    8,
			truncatedLen: 7,
		},
		{
			name:         "DecodeEnd_payload_lt_16",
			eventType:    AIEventDecodeEnd,
			threshold:    16,
			truncatedLen: 15,
		},
		{
			name:         "ForwardStart_payload_lt_8",
			eventType:    AIEventForwardStart,
			threshold:    8,
			truncatedLen: 7,
		},
		{
			name:         "SampleStart_payload_lt_8",
			eventType:    AIEventSampleStart,
			threshold:    8,
			truncatedLen: 7,
		},
		{
			name:         "KVCacheAlloc_payload_lt_32",
			eventType:    AIEventKVCacheAlloc,
			threshold:    32,
			truncatedLen: 31,
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			// require.Less ensures we configured the table sanely — if
			// truncatedLen >= threshold the test would silently pass without
			// exercising the bounds-check branch.
			require.Less(t, tc.truncatedLen, tc.threshold,
				"misconfigured table: truncatedLen must be < threshold")

			buf := make([]byte, aiEventHeaderSize+tc.truncatedLen)
			buildHeader(buf, 1234, 5678, AIFrameworkVLLM, tc.eventType)
			// Optionally seed the truncated payload with a recognizable byte
			// so a panic on out-of-bounds read reproduces deterministically.
			for i := aiEventHeaderSize; i < len(buf); i++ {
				buf[i] = 0xAB
			}

			m := &VLLMMarkerMonitor{}

			require.NotPanics(t, func() {
				_, _ = m.parseEvent(buf)
			}, "parseEvent must not panic on truncated payload (eventType=%d, payload_len=%d)",
				tc.eventType, tc.truncatedLen)

			event, err := m.parseEvent(buf)
			// Tolerant-parser contract: either (event, nil) with zero payload
			// fields, or (nil, err) — never (nil, nil) and never panic.
			if err == nil {
				require.NotNil(t, event,
					"on nil error parseEvent must return a non-nil event")
			} else {
				require.Nil(t, event,
					"on non-nil error parseEvent must return a nil event")
			}
		})
	}
}

// TestParseEvent_InvalidTypeTag exercises the default branch of parseEvent
// (vllm_marker_monitor.go line 1010) which is hit by any event-type byte
// not enumerated in the switch.
//
// Per 09-04-PLAN <behavior>: this test asserts ONLY non-panic + the
// either-error-or-nil-event tuple invariant. The parse-errors counter
// behavior is already covered by eventtype_test.go:147
// (TestParseEventUnknownTypeIncrementsUnknownCounter) and MUST NOT be
// re-asserted here.
//
// Sentinel selection: there is no `AIEventMax` constant in this package, so
// the subtests sweep three points in the unallocated event-type space:
//   - 0x00 (below the first allocated value AIEventRequestArrive=1)
//   - 0x05 (gap between RequestError=4 and BatchStart=10)
//   - 0xFF (top of the uint8 range, well above AIEventHello=50)
func TestParseEvent_InvalidTypeTag(t *testing.T) {
	cases := []struct {
		name        string
		invalidType uint8
	}{
		{
			name:        "type_0x00_below_min",
			invalidType: 0x00,
		},
		{
			name:        "type_0x05_gap_between_defined",
			invalidType: 0x05,
		},
		{
			name:        "type_0xFF_far_above_max",
			invalidType: 0xFF,
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			buf := make([]byte, aiEventHeaderSize)
			buildHeader(buf, 1234, 5678, AIFrameworkVLLM, tc.invalidType)

			m := &VLLMMarkerMonitor{}

			require.NotPanics(t, func() {
				_, _ = m.parseEvent(buf)
			}, "parseEvent must not panic on invalid type-tag 0x%02X", tc.invalidType)

			event, err := m.parseEvent(buf)
			if err == nil {
				require.NotNil(t, event,
					"on nil error parseEvent must return a non-nil event (default branch returns event)")
			} else {
				require.Nil(t, event,
					"on non-nil error parseEvent must return a nil event")
			}
		})
	}
}
