//go:build linux

package vllm

import (
	"encoding/binary"
	"testing"
)

// FuzzParseEvent is a native Go fuzz target (Go 1.18+) that pins the
// panic-free invariant of parseEvent against arbitrary byte input.
//
// Per .planning/phases/09-test-suite-narrowed/09-RESEARCH.md §"Pattern 2:
// Native Go fuzz target", the invariant is: parseEvent NEVER panics on any
// input bytes — it must return either (nil, err) or (*AIFrameworkEvent, nil).
// The implicit non-panic IS the assertion; fuzz mode reports any panic as a
// failure and writes a reproducer to testdata/fuzz/FuzzParseEvent/.
//
// Per 09-RESEARCH.md §"Pitfall 3: Fuzz target consumes infinite CI time",
// callers MUST bound this with -fuzztime on every invocation. Dev uses
// `-fuzztime=10s`; the AWS sweep in plan 09-07 escalates to `-fuzztime=60s`.
//
// Seed corpus (≥3 seeds per RESEARCH §Pattern 2):
//  1. Well-formed RequestArrive blob — exercises the happy path.
//  2. Truncated header (1 byte) — exercises the header bounds-check.
//  3. Invalid event-type byte at offset 17 — exercises the default branch.
//  4. Well-formed Hello blob — additional happy-path seed for the
//     hello-magic-number branch.
func FuzzParseEvent(f *testing.F) {
	// Seed 1: well-formed RequestArrive — header (24 bytes) + payload (24 bytes).
	seedRequestArrive := make([]byte, aiEventHeaderSize+24)
	buildHeader(seedRequestArrive, 1234, 5678, AIFrameworkVLLM, AIEventRequestArrive)
	binary.LittleEndian.PutUint64(seedRequestArrive[aiEventHeaderSize+0:aiEventHeaderSize+8], 0xDEADBEEF12345678)
	binary.LittleEndian.PutUint64(seedRequestArrive[aiEventHeaderSize+8:aiEventHeaderSize+16], 0xCAFEBABE87654321)
	binary.LittleEndian.PutUint32(seedRequestArrive[aiEventHeaderSize+16:aiEventHeaderSize+20], 512)
	f.Add(seedRequestArrive)

	// Seed 2: truncated header — single byte, far short of aiEventHeaderSize.
	f.Add([]byte{0x00})

	// Seed 3: invalid event-type byte at offset 17 (the eventType slot per
	// buildHeader at parse_test.go:18). Header length is exactly
	// aiEventHeaderSize so the header bounds-check passes but the switch
	// falls into the default branch.
	seedInvalidType := make([]byte, aiEventHeaderSize)
	buildHeader(seedInvalidType, 1234, 5678, AIFrameworkVLLM, 0x00) // any uint8 — will be clobbered
	seedInvalidType[17] = 0xFF
	f.Add(seedInvalidType)

	// Seed 4 (optional, per plan 09-04 Task 2 <behavior>): well-formed Hello
	// blob — exercises the magic-number / sequence parsing path.
	seedHello := make([]byte, aiEventHeaderSize+16)
	buildHeader(seedHello, 1234, 5678, AIFrameworkVLLM, AIEventHello)
	binary.LittleEndian.PutUint64(seedHello[aiEventHeaderSize+0:aiEventHeaderSize+8], 0x1234567890ABCDEF)
	binary.LittleEndian.PutUint32(seedHello[aiEventHeaderSize+8:aiEventHeaderSize+12], 42)
	f.Add(seedHello)

	f.Fuzz(func(t *testing.T, buf []byte) {
		m := &VLLMMarkerMonitor{}
		// The non-panic is the invariant — fuzz mode reports any panic as a
		// failure and writes a reproducer. We deliberately discard both
		// returns: the parseEvent contract permits (event, nil) OR (nil, err)
		// for any input, so no explicit assertion on the tuple is valid here.
		_, _ = m.parseEvent(buf)
	})
}
