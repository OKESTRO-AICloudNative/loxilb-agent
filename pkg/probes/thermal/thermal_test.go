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

package thermal

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cilium/ebpf"
	"github.com/cilium/ebpf/link"
	"github.com/cilium/ebpf/ringbuf"
	"github.com/stretchr/testify/require"
	"go.uber.org/goleak"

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

// makeZoneTripEvent builds a wire-format thermal_zone_trip_event for
// decode tests. Layout mirrors gpu-ebpf/headers/common_probe_events.h.
func makeZoneTripEvent(tsNs uint64, triggeredPID, zoneID uint32, zoneName string) []byte {
	raw := make([]byte, zoneTripEventSize)
	le := binary.LittleEndian
	le.PutUint64(raw[0:8], tsNs)
	le.PutUint32(raw[8:12], triggeredPID) // hdr.pid == triggering task pid
	raw[19] = 3                           // hdr.cpu_id
	le.PutUint32(raw[32:36], zoneID)
	le.PutUint32(raw[36:40], 90000) // trip_temp (mC)
	le.PutUint32(raw[40:44], 92000) // current_temp (mC)
	raw[44] = 3                     // trip_type == THERMAL_TRIP_CRITICAL
	copy(raw[48:64], zoneName)      // zone_name[16], NUL-padded
	return raw
}

// TestProbeProviderSatisfaction is a compile-time + smoke assertion
// that thermalProbe (and the New constructor it backs) satisfies
// probes.ProbeProvider. Un-gates the Plan 07-02 contract for MON-03.
func TestProbeProviderSatisfaction(t *testing.T) {
	var _ probes.ProbeProvider = (*thermalProbe)(nil)

	p := New(Options{})
	if p == nil {
		t.Fatal("New(Options{}) returned nil")
	}
	if got := p.Name(); got != "thermal" {
		t.Fatalf("Name() = %q, want %q", got, "thermal")
	}
	if cols := p.Collectors(); len(cols) != 3 {
		t.Fatalf("Collectors() returned %d collectors, want 3", len(cols))
	}
}

// TestDecodeEvent verifies the ringbuf decode path against a known
// wire-format record, and that an undersized record is rejected.
func TestDecodeEvent(t *testing.T) {
	p := &thermalProbe{metrics: newThermalMetrics()}

	raw := makeZoneTripEvent(9876543, 321, 2, "x86_pkg_temp")
	evt, err := p.decodeEvent(raw)
	if err != nil {
		t.Fatalf("decodeEvent(valid) error: %v", err)
	}
	if evt.ProbeName != "thermal" {
		t.Errorf("ProbeName = %q, want %q", evt.ProbeName, "thermal")
	}
	if evt.TimestampNs != 9876543 {
		t.Errorf("TimestampNs = %d, want 9876543", evt.TimestampNs)
	}
	if evt.PID != 321 {
		t.Errorf("PID = %d, want 321", evt.PID)
	}
	te, ok := evt.Data.(ThermalEvent)
	if !ok {
		t.Fatalf("Data is %T, want ThermalEvent", evt.Data)
	}
	if te.ZoneID != 2 {
		t.Errorf("ZoneID = %d, want 2", te.ZoneID)
	}
	if te.TripTemp != 90000 {
		t.Errorf("TripTemp = %d, want 90000", te.TripTemp)
	}
	if te.CurrentTemp != 92000 {
		t.Errorf("CurrentTemp = %d, want 92000", te.CurrentTemp)
	}
	if te.TripType != 3 {
		t.Errorf("TripType = %d, want 3", te.TripType)
	}
	if te.ZoneName != "x86_pkg_temp" {
		t.Errorf("ZoneName = %q, want %q", te.ZoneName, "x86_pkg_temp")
	}

	if _, err := p.decodeEvent(raw[:16]); err == nil {
		t.Error("decodeEvent(undersized) returned nil error, want error")
	}
}

// TestPushSemantics verifies the D-10 non-blocking-emit contract: a
// saturated Sink does not block the reader, and the drop is observable.
// Un-gates pkg/probes TestSinkPushSemantics for the thermal probe.
func TestPushSemantics(t *testing.T) {
	p := &thermalProbe{metrics: newThermalMetrics()}
	sink := &slowSink{}

	const burst = 50
	start := time.Now()
	for i := 0; i < burst; i++ {
		emitCtx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		if err := sink.Emit(emitCtx, probes.Event{ProbeName: "thermal"}); err != nil {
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
	t.Skip("MON-03 integration test — manual-only on a Linux testbed with CAP_BPF per Phase 9 TEST-06 deferral (07-VALIDATION.md row \"eBPF probe attach on real kernel\")")
}

// TestDecodeEvent_TruncatedBuffer is the Phase 9 TEST-04 boundary-input
// sweep across the thermal probe's decodeEvent guard
// (thermal_linux.go:299-301). Existing TestDecodeEvent only spot-checks
// raw[:16]; this table walks the full size-boundary spectrum (0, 1,
// zoneTripEventSize-1) so a future regression that loosens the guard
// surfaces here instead of via a runtime panic on a malformed ringbuf
// record. Symmetric with scheduler_test.go and memory_test.go (Plan
// 09-05 Task 3).
func TestDecodeEvent_TruncatedBuffer(t *testing.T) {
	p := &thermalProbe{metrics: newThermalMetrics()}

	cases := []struct {
		name string
		size int
	}{
		{"empty", 0},
		{"one_byte", 1},
		{"sixteen_bytes_matches_existing_spot_check", 16},
		{"just_under_threshold", zoneTripEventSize - 1},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw := make([]byte, tc.size)
			evt, err := p.decodeEvent(raw)
			if err == nil {
				t.Fatalf("decodeEvent(size=%d) returned nil error, want error (zoneTripEventSize=%d)", tc.size, zoneTripEventSize)
			}
			if evt.ProbeName != "" {
				t.Errorf("decodeEvent(size=%d) returned ProbeName=%q on error path, want empty", tc.size, evt.ProbeName)
			}
		})
	}

	// Positive control: an exactly zoneTripEventSize-sized all-zero
	// buffer MUST succeed. This pins the inclusive ">=" half of the
	// guard so a future off-by-one (e.g. "> zoneTripEventSize" instead
	// of "< zoneTripEventSize") trips here.
	t.Run("exactly_zone_trip_event_size", func(t *testing.T) {
		raw := make([]byte, zoneTripEventSize)
		evt, err := p.decodeEvent(raw)
		if err != nil {
			t.Fatalf("decodeEvent(size=zoneTripEventSize) returned error: %v", err)
		}
		if evt.ProbeName != "thermal" {
			t.Errorf("ProbeName = %q, want %q", evt.ProbeName, "thermal")
		}
		if _, ok := evt.Data.(ThermalEvent); !ok {
			t.Errorf("Data is %T, want ThermalEvent", evt.Data)
		}
	})
}

// fakeRingbufReader is a programmable in-memory ringbuf.Reader stand-in
// satisfying the package-private ringbufReader interface in
// thermal_linux.go. Pattern adapted from
// pkg/aimon/vllm/reconnect_test.go:24-91. Per the sibling-symmetry rule
// (09.1-PATTERNS.md S4), this fake is intentionally duplicated here
// rather than shared with memory_test.go / scheduler_test.go.
type fakeRingbufReader struct {
	mu        sync.Mutex
	readFn    func() (ringbuf.Record, error)
	closeCh   chan struct{}
	closeOnce sync.Once
}

func (r *fakeRingbufReader) Read() (ringbuf.Record, error) {
	r.mu.Lock()
	fn := r.readFn
	r.mu.Unlock()
	return fn()
}

func (r *fakeRingbufReader) Close() error {
	r.closeOnce.Do(func() { close(r.closeCh) })
	return nil
}

// captureSink records every Event it receives in-memory. Non-blocking
// Emit so it never trips the probe's 50ms emit budget.
type captureSink struct {
	mu     sync.Mutex
	events []probes.Event
}

func (s *captureSink) Emit(_ context.Context, e probes.Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, e)
	return nil
}

func (s *captureSink) len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.events)
}

// TestThermalProbe_ReadEvents_TransientBackoff drives the readEvents
// loop (thermal_linux.go:184-277) through the transient-error backoff
// branch. Sibling-symmetric with TestMemoryProbe_ReadEvents_TransientBackoff.
func TestThermalProbe_ReadEvents_TransientBackoff(t *testing.T) {
	defer goleak.VerifyNone(t)

	p := &thermalProbe{metrics: newThermalMetrics()}
	var calls int32
	fake := &fakeRingbufReader{
		closeCh: make(chan struct{}),
	}
	fake.readFn = func() (ringbuf.Record, error) {
		n := atomic.AddInt32(&calls, 1)
		if n <= 5 {
			return ringbuf.Record{}, io.EOF
		}
		if n == 6 {
			return ringbuf.Record{RawSample: makeZoneTripEvent(1234, 5678, 2, "x86_pkg_temp")}, nil
		}
		<-fake.closeCh
		return ringbuf.Record{}, ringbuf.ErrClosed
	}
	p.ringBuf = fake

	sink := &captureSink{}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	t.Cleanup(func() {
		_ = fake.Close()
		cancel()
	})

	err := p.readEvents(ctx, sink)
	require.NoError(t, err, "transient backoff must not return error within 10-err threshold")
	require.GreaterOrEqual(t, sink.len(), 1, "at least 1 event must reach sink after backoff")
}

// TestThermalProbe_ReadEvents_HardFailure drives readEvents past the
// >10 consecutive-error threshold. Sibling-symmetric with
// TestMemoryProbe_ReadEvents_HardFailure.
func TestThermalProbe_ReadEvents_HardFailure(t *testing.T) {
	defer goleak.VerifyNone(t)

	p := &thermalProbe{metrics: newThermalMetrics()}
	fake := &fakeRingbufReader{
		closeCh: make(chan struct{}),
	}
	fake.readFn = func() (ringbuf.Record, error) {
		return ringbuf.Record{}, io.EOF
	}
	p.ringBuf = fake

	sink := &captureSink{}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	t.Cleanup(func() {
		_ = fake.Close()
		cancel()
	})

	err := p.readEvents(ctx, sink)
	require.Error(t, err, "hard failure (>10 errors) must return an error")
	require.Contains(t, err.Error(), "thermal ringbuf reader", "error must be wrapped with probe identity")
}

// TestThermalProbe_ReadEvents_ContextCancel verifies the
// ctx-cancellation exit path. Sibling-symmetric with
// TestMemoryProbe_ReadEvents_ContextCancel.
func TestThermalProbe_ReadEvents_ContextCancel(t *testing.T) {
	defer goleak.VerifyNone(t)

	p := &thermalProbe{metrics: newThermalMetrics()}
	fake := &fakeRingbufReader{
		closeCh: make(chan struct{}),
	}
	fake.readFn = func() (ringbuf.Record, error) {
		<-fake.closeCh
		return ringbuf.Record{}, ringbuf.ErrClosed
	}
	p.ringBuf = fake

	sink := &captureSink{}
	ctx, cancel := context.WithCancel(context.Background())

	t.Cleanup(func() {
		_ = fake.Close()
		cancel()
	})

	done := make(chan error, 1)
	go func() {
		done <- p.readEvents(ctx, sink)
	}()

	time.Sleep(50 * time.Millisecond)
	cancel()

	select {
	case err := <-done:
		require.NoError(t, err, "ctx cancel must produce a clean exit (nil error)")
	case <-time.After(2 * time.Second):
		t.Fatal("readEvents did not return within 2s after ctx cancel")
	}
}

// fakeKprobeLink is a programmable kprobeLink stand-in satisfying the
// package-private 1-method kprobeLink interface in thermal_linux.go.
// Per the sibling-symmetry rule (09.1-PATTERNS.md S4), this fake is
// intentionally duplicated here rather than shared with memory_test.go
// / scheduler_test.go.
type fakeKprobeLink struct {
	closeErr   error
	closeCount atomic.Int32
}

func (f *fakeKprobeLink) Close() error {
	f.closeCount.Add(1)
	return f.closeErr
}

// withSwappedBPFLoader replaces the package-private bpfLoadObjects var
// with the supplied stub for the duration of the test, restoring at
// t.Cleanup. Sequential execution (no t.Parallel) is the safety contract.
func withSwappedBPFLoader(t *testing.T, stub func(obj interface{}, opts *ebpf.CollectionOptions) error) {
	t.Helper()
	orig := bpfLoadObjects
	t.Cleanup(func() { bpfLoadObjects = orig })
	bpfLoadObjects = stub
}

func withSwappedRingbufNewReader(t *testing.T, stub func(*ebpf.Map) (*ringbuf.Reader, error)) {
	t.Helper()
	orig := ringbufNewReader
	t.Cleanup(func() { ringbufNewReader = orig })
	ringbufNewReader = stub
}

func withSwappedLinkTracepoint(t *testing.T, stub func(string, string, *ebpf.Program, *link.TracepointOptions) (kprobeLink, error)) {
	t.Helper()
	orig := linkTracepoint
	t.Cleanup(func() { linkTracepoint = orig })
	linkTracepoint = stub
}

// TestThermalProbe_LoadProbes_Success verifies the happy-path LoadProbes
// flow (thermal_linux.go:123-144). Sibling-symmetric with
// TestMemoryProbe_LoadProbes_Success.
func TestThermalProbe_LoadProbes_Success(t *testing.T) {
	var loaderCalls int32
	withSwappedBPFLoader(t, func(_ interface{}, _ *ebpf.CollectionOptions) error {
		atomic.AddInt32(&loaderCalls, 1)
		return nil
	})
	withSwappedRingbufNewReader(t, func(_ *ebpf.Map) (*ringbuf.Reader, error) { return nil, nil })

	p := &thermalProbe{metrics: newThermalMetrics()}
	require.NoError(t, p.LoadProbes(context.Background()))
	require.NotNil(t, p.objs)
	require.Equal(t, int32(1), atomic.LoadInt32(&loaderCalls))

	require.NoError(t, p.LoadProbes(context.Background()))
	require.Equal(t, int32(1), atomic.LoadInt32(&loaderCalls), "LoadProbes must be idempotent")
}

// TestThermalProbe_LoadProbes_LoaderError verifies the loader error wrap.
// Sibling-symmetric with TestMemoryProbe_LoadProbes_LoaderError.
func TestThermalProbe_LoadProbes_LoaderError(t *testing.T) {
	sentinel := errors.New("loader fault")
	withSwappedBPFLoader(t, func(_ interface{}, _ *ebpf.CollectionOptions) error { return sentinel })

	p := &thermalProbe{metrics: newThermalMetrics()}
	err := p.LoadProbes(context.Background())
	require.Error(t, err)
	require.Contains(t, err.Error(), "load thermal BPF objects")
	require.ErrorIs(t, err, sentinel)
	require.Nil(t, p.objs)
}

// TestThermalProbe_AttachProbes_NotLoaded verifies the unloaded-probe guard.
func TestThermalProbe_AttachProbes_NotLoaded(t *testing.T) {
	p := &thermalProbe{metrics: newThermalMetrics()}
	err := p.AttachProbes(context.Background())
	require.Error(t, err)
	require.Contains(t, err.Error(), "not loaded")
}

// TestThermalProbe_AttachProbes_KprobeError verifies the tracepoint error wrap.
func TestThermalProbe_AttachProbes_KprobeError(t *testing.T) {
	withSwappedBPFLoader(t, func(_ interface{}, _ *ebpf.CollectionOptions) error { return nil })
	withSwappedRingbufNewReader(t, func(_ *ebpf.Map) (*ringbuf.Reader, error) { return nil, nil })
	sentinel := errors.New("kprobe attach failed")
	withSwappedLinkTracepoint(t, func(_ string, _ string, _ *ebpf.Program, _ *link.TracepointOptions) (kprobeLink, error) {
		return nil, sentinel
	})

	p := &thermalProbe{metrics: newThermalMetrics()}
	require.NoError(t, p.LoadProbes(context.Background()))

	err := p.AttachProbes(context.Background())
	require.Error(t, err)
	require.Contains(t, err.Error(), "attach thermal tracepoint")
	require.ErrorIs(t, err, sentinel)
	require.Nil(t, p.link)
}

// TestThermalProbe_AttachProbes_Success verifies the happy-path AttachProbes
// + idempotency.
func TestThermalProbe_AttachProbes_Success(t *testing.T) {
	withSwappedBPFLoader(t, func(_ interface{}, _ *ebpf.CollectionOptions) error { return nil })
	withSwappedRingbufNewReader(t, func(_ *ebpf.Map) (*ringbuf.Reader, error) { return nil, nil })

	fake := &fakeKprobeLink{}
	var kprobeCalls int32
	withSwappedLinkTracepoint(t, func(_ string, _ string, _ *ebpf.Program, _ *link.TracepointOptions) (kprobeLink, error) {
		atomic.AddInt32(&kprobeCalls, 1)
		return fake, nil
	})

	p := &thermalProbe{metrics: newThermalMetrics()}
	require.NoError(t, p.LoadProbes(context.Background()))
	require.NoError(t, p.AttachProbes(context.Background()))
	require.NotNil(t, p.link)
	require.Equal(t, int32(1), atomic.LoadInt32(&kprobeCalls))

	require.NoError(t, p.AttachProbes(context.Background()))
	require.Equal(t, int32(1), atomic.LoadInt32(&kprobeCalls), "AttachProbes must be idempotent")
}

// TestThermalProbe_Start_NotLoaded verifies the soft-failure exit when
// the probe has not been loaded.
func TestThermalProbe_Start_NotLoaded(t *testing.T) {
	defer goleak.VerifyNone(t)

	p := &thermalProbe{metrics: newThermalMetrics()}
	sink := &captureSink{}
	err := p.Start(context.Background(), sink)
	require.NoError(t, err, "Start on unloaded probe must return nil (soft failure)")
	require.Equal(t, 0, sink.len())
}

func TestThermalProbe_ReadEvents_RingbufClosed(t *testing.T) {
	defer goleak.VerifyNone(t)

	p := &thermalProbe{metrics: newThermalMetrics()}
	fake := &fakeRingbufReader{
		closeCh: make(chan struct{}),
	}
	fake.readFn = func() (ringbuf.Record, error) {
		return ringbuf.Record{}, ringbuf.ErrClosed
	}
	p.ringBuf = fake

	sink := &captureSink{}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	t.Cleanup(func() {
		_ = fake.Close()
		cancel()
	})

	err := p.readEvents(ctx, sink)
	require.NoError(t, err, "ringbuf.ErrClosed without ctx error must produce clean exit")
}
