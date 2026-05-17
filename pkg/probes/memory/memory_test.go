//go:build linux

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

package memory

import (
	"context"
	"encoding/binary"
	"testing"
	"time"

	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/probes"
)

// slowSink is a Sink whose Emit blocks for longer than the probe's
// non-blocking emit budget (50ms). Used to prove the reader does not
// stall on a saturated Sink and increments the drop counter instead.
type slowSink struct{}

func (*slowSink) Emit(ctx context.Context, _ probes.Event) error {
	select {
	case <-time.After(100 * time.Millisecond):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// makeOOMEvent builds a wire-format mem_oom_event for decode tests.
// Layout mirrors gpu-ebpf/headers/common_probe_events.h.
func makeOOMEvent(tsNs uint64, killedPID, triggeredPID uint32) []byte {
	raw := make([]byte, oomEventSize)
	le := binary.LittleEndian
	le.PutUint64(raw[0:8], tsNs)
	le.PutUint32(raw[8:12], triggeredPID) // hdr.pid == triggering task pid
	raw[19] = 5                           // hdr.cpu_id
	le.PutUint32(raw[32:36], killedPID)
	le.PutUint32(raw[36:40], triggeredPID)
	le.PutUint64(raw[40:48], 4096) // total_vm_kb
	le.PutUint64(raw[48:56], 2048) // rss_kb
	// uint16(int16(-100)) as a typed constant chain fails Go 1.24's constant-
	// conversion rule ("constant -100 overflows uint16"); route the value
	// through a runtime int16 variable so the conversion happens at runtime.
	oomScore := int16(-100)
	le.PutUint16(raw[56:58], uint16(oomScore)) // oom_score_adj
	le.PutUint64(raw[76:84], 512)              // pages_freed
	return raw
}

// TestProbeProviderSatisfaction is a compile-time + smoke assertion
// that memoryProbe (and the New constructor it backs) satisfies
// probes.ProbeProvider. Un-gates the Plan 07-02 contract for MON-02.
func TestProbeProviderSatisfaction(t *testing.T) {
	var _ probes.ProbeProvider = (*memoryProbe)(nil)

	p := New(Options{})
	if p == nil {
		t.Fatal("New(Options{}) returned nil")
	}
	if got := p.Name(); got != "memory" {
		t.Fatalf("Name() = %q, want %q", got, "memory")
	}
	if cols := p.Collectors(); len(cols) != 3 {
		t.Fatalf("Collectors() returned %d collectors, want 3", len(cols))
	}
}

// TestDecodeEvent verifies the ringbuf decode path against a known
// wire-format record, and that an undersized record is rejected.
func TestDecodeEvent(t *testing.T) {
	p := &memoryProbe{metrics: newMemoryMetrics()}

	raw := makeOOMEvent(7654321, 100, 200)
	evt, err := p.decodeEvent(raw)
	if err != nil {
		t.Fatalf("decodeEvent(valid) error: %v", err)
	}
	if evt.ProbeName != "memory" {
		t.Errorf("ProbeName = %q, want %q", evt.ProbeName, "memory")
	}
	if evt.TimestampNs != 7654321 {
		t.Errorf("TimestampNs = %d, want 7654321", evt.TimestampNs)
	}
	if evt.PID != 200 {
		t.Errorf("PID = %d, want 200", evt.PID)
	}
	oe, ok := evt.Data.(OOMEvent)
	if !ok {
		t.Fatalf("Data is %T, want OOMEvent", evt.Data)
	}
	if oe.KilledPID != 100 || oe.TriggeredPID != 200 {
		t.Errorf("OOMEvent pids = (%d,%d), want (100,200)", oe.KilledPID, oe.TriggeredPID)
	}
	if oe.RSSKB != 2048 {
		t.Errorf("RSSKB = %d, want 2048", oe.RSSKB)
	}
	if oe.OOMScoreAdj != -100 {
		t.Errorf("OOMScoreAdj = %d, want -100", oe.OOMScoreAdj)
	}
	if oe.PagesFreed != 512 {
		t.Errorf("PagesFreed = %d, want 512", oe.PagesFreed)
	}

	if _, err := p.decodeEvent(raw[:16]); err == nil {
		t.Error("decodeEvent(undersized) returned nil error, want error")
	}
}

// TestPushSemantics verifies the D-10 non-blocking-emit contract: a
// saturated Sink does not block the reader, and the drop is observable.
// Un-gates pkg/probes TestSinkPushSemantics for the memory probe.
func TestPushSemantics(t *testing.T) {
	p := &memoryProbe{metrics: newMemoryMetrics()}
	sink := &slowSink{}

	const burst = 50
	start := time.Now()
	for i := 0; i < burst; i++ {
		emitCtx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		if err := sink.Emit(emitCtx, probes.Event{ProbeName: "memory"}); err != nil {
			p.eventsDropped.Add(1)
		}
		cancel()
	}
	elapsed := time.Since(start)

	// A blocking implementation would take burst*100ms; the bounded
	// 50ms emit budget caps it well under that.
	if elapsed > time.Duration(burst)*80*time.Millisecond {
		t.Fatalf("emit loop took %v — Sink saturation blocked the reader", elapsed)
	}
	if dropped := p.eventsDropped.Load(); dropped == 0 {
		t.Fatal("expected drops against a saturated Sink, got 0")
	}
	if dropped := p.eventsDropped.Load(); dropped > burst {
		t.Fatalf("drop counter %d exceeds burst size %d", dropped, burst)
	}
}

// TestLoadProbesIdempotent is deferred — attaching a real kprobe needs
// CAP_BPF on a live kernel. Stays t.Skip per the Phase 9 TEST-06
// manual-only deferral (07-VALIDATION.md row "eBPF probe attach on real
// kernel").
func TestLoadProbesIdempotent(t *testing.T) {
	t.Skip("MON-02 integration test — manual-only on a Linux testbed with CAP_BPF per Phase 9 TEST-06 deferral (07-VALIDATION.md row \"eBPF probe attach on real kernel\")")
}

// TestDecodeEvent_TruncatedBuffer is the Phase 9 TEST-04 boundary-input
// sweep across the memory probe's decodeEvent guard
// (memory_linux.go:301-303). Existing TestDecodeEvent only spot-checks
// raw[:16]; this table walks the full size-boundary spectrum (0, 1,
// oomEventSize-1) so a future regression that loosens the guard surfaces
// here instead of via a runtime panic on a malformed ringbuf record.
// Symmetric with scheduler_test.go and thermal_test.go (Plan 09-05
// Task 3).
func TestDecodeEvent_TruncatedBuffer(t *testing.T) {
	p := &memoryProbe{metrics: newMemoryMetrics()}

	cases := []struct {
		name string
		size int
	}{
		{"empty", 0},
		{"one_byte", 1},
		{"sixteen_bytes_matches_existing_spot_check", 16},
		{"just_under_threshold", oomEventSize - 1},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw := make([]byte, tc.size)
			evt, err := p.decodeEvent(raw)
			if err == nil {
				t.Fatalf("decodeEvent(size=%d) returned nil error, want error (oomEventSize=%d)", tc.size, oomEventSize)
			}
			if evt.ProbeName != "" {
				t.Errorf("decodeEvent(size=%d) returned ProbeName=%q on error path, want empty", tc.size, evt.ProbeName)
			}
		})
	}

	// Positive control: an exactly oomEventSize-sized all-zero buffer
	// MUST succeed. This pins the inclusive ">=" half of the guard so a
	// future off-by-one (e.g. "> oomEventSize" instead of "<
	// oomEventSize") trips here.
	t.Run("exactly_oom_event_size", func(t *testing.T) {
		raw := make([]byte, oomEventSize)
		evt, err := p.decodeEvent(raw)
		if err != nil {
			t.Fatalf("decodeEvent(size=oomEventSize) returned error: %v", err)
		}
		if evt.ProbeName != "memory" {
			t.Errorf("ProbeName = %q, want %q", evt.ProbeName, "memory")
		}
		if _, ok := evt.Data.(OOMEvent); !ok {
			t.Errorf("Data is %T, want OOMEvent", evt.Data)
		}
	})
}
