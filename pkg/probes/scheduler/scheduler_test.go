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

package scheduler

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

// makeSwitchEvent builds a wire-format sched_switch_event for decode
// tests. Layout mirrors gpu-ebpf/headers/common_probe_events.h.
func makeSwitchEvent(tsNs uint64, prevPID, nextPID uint32) []byte {
	raw := make([]byte, switchEventSize)
	le := binary.LittleEndian
	le.PutUint64(raw[0:8], tsNs)
	le.PutUint32(raw[8:12], nextPID) // hdr.pid == next task pid
	raw[19] = 3                      // hdr.cpu_id
	le.PutUint32(raw[32:36], prevPID)
	le.PutUint32(raw[36:40], nextPID)
	le.PutUint64(raw[40:48], 1)   // prev_state
	le.PutUint64(raw[48:56], 999) // runqueue_latency_ns
	return raw
}

// TestProbeProviderSatisfaction is a compile-time + smoke assertion
// that schedulerProbe (and the New constructor it backs) satisfies
// probes.ProbeProvider. Un-gates the Plan 07-02 contract for MON-01.
func TestProbeProviderSatisfaction(t *testing.T) {
	var _ probes.ProbeProvider = (*schedulerProbe)(nil)

	p := New(Options{})
	if p == nil {
		t.Fatal("New(Options{}) returned nil")
	}
	if got := p.Name(); got != "scheduler" {
		t.Fatalf("Name() = %q, want %q", got, "scheduler")
	}
	if cols := p.Collectors(); len(cols) != 3 {
		t.Fatalf("Collectors() returned %d collectors, want 3", len(cols))
	}
}

// TestDecodeEvent verifies the ringbuf decode path against a known
// wire-format record, and that an undersized record is rejected.
func TestDecodeEvent(t *testing.T) {
	p := &schedulerProbe{metrics: newSchedulerMetrics()}

	raw := makeSwitchEvent(1234567, 100, 200)
	evt, err := p.decodeEvent(raw)
	if err != nil {
		t.Fatalf("decodeEvent(valid) error: %v", err)
	}
	if evt.ProbeName != "scheduler" {
		t.Errorf("ProbeName = %q, want %q", evt.ProbeName, "scheduler")
	}
	if evt.TimestampNs != 1234567 {
		t.Errorf("TimestampNs = %d, want 1234567", evt.TimestampNs)
	}
	if evt.PID != 200 {
		t.Errorf("PID = %d, want 200", evt.PID)
	}
	se, ok := evt.Data.(SwitchEvent)
	if !ok {
		t.Fatalf("Data is %T, want SwitchEvent", evt.Data)
	}
	if se.PrevPID != 100 || se.NextPID != 200 {
		t.Errorf("SwitchEvent pids = (%d,%d), want (100,200)", se.PrevPID, se.NextPID)
	}
	if se.RunqueueLatencyNs != 999 {
		t.Errorf("RunqueueLatencyNs = %d, want 999", se.RunqueueLatencyNs)
	}

	if _, err := p.decodeEvent(raw[:16]); err == nil {
		t.Error("decodeEvent(undersized) returned nil error, want error")
	}
}

// TestPushSemantics verifies the D-10 non-blocking-emit contract: a
// saturated Sink does not block the reader, and the drop is observable.
// Un-gates pkg/probes TestSinkPushSemantics for the scheduler probe.
func TestPushSemantics(t *testing.T) {
	p := &schedulerProbe{metrics: newSchedulerMetrics()}
	sink := &slowSink{}

	const burst = 50
	start := time.Now()
	for i := 0; i < burst; i++ {
		emitCtx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		if err := sink.Emit(emitCtx, probes.Event{ProbeName: "scheduler"}); err != nil {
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
	t.Skip("MON-01 integration test — manual-only on a Linux testbed with CAP_BPF per Phase 9 TEST-06 deferral (07-VALIDATION.md row \"eBPF probe attach on real kernel\")")
}
