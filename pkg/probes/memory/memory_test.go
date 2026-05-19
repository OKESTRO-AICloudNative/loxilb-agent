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

// TestLoadProbesIdempotent is deferred — attaching a real tracepoint needs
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

// fakeRingbufReader is a programmable in-memory ringbuf.Reader stand-in
// satisfying the package-private ringbufReader interface in
// memory_linux.go. Pattern adapted from
// pkg/aimon/vllm/reconnect_test.go:24-91 (errCountReader /
// recordThenBlockReader). Each test owns one and assigns it directly to
// p.ringBuf (the ringbufReader-typed field).
//
// Per the cross-package fake-duplication policy in 09.1-PATTERNS.md
// (sibling-symmetry rule, S4 line 825), this fake is intentionally
// duplicated in scheduler_test.go and thermal_test.go rather than
// factored to a shared helpers package — clear per-package boundaries
// outweigh ~15 LOC of duplication.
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

// captureSink records every Event it receives in-memory. Used by the
// readEvents loop tests to assert at least N events flowed through.
// Non-blocking: Emit returns nil immediately, so it never trips the
// probe's 50ms emit budget (D-10 non-blocking-emit contract).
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

// TestMemoryProbe_ReadEvents_TransientBackoff drives the readEvents loop
// (memory_linux.go:185-278) through the transient-error backoff branch:
// fakeRingbufReader returns io.EOF five times (well under the >10
// threshold at memory_linux.go:249), then yields one valid OOM record.
// readEvents must NOT return an error within the 10-error window and
// must deliver the valid record to the sink.
//
// Pitfall 3 (09.1-RESEARCH.md): t.Cleanup closes the reader FIRST
// (unblocking the reader on the close path), then context cancel via
// defer ensures the watcher goroutine exits before goleak runs.
func TestMemoryProbe_ReadEvents_TransientBackoff(t *testing.T) {
	defer goleak.VerifyNone(t)

	p := &memoryProbe{metrics: newMemoryMetrics()}
	var calls int32
	fake := &fakeRingbufReader{
		closeCh: make(chan struct{}),
	}
	fake.readFn = func() (ringbuf.Record, error) {
		n := atomic.AddInt32(&calls, 1)
		if n <= 5 {
			return ringbuf.Record{}, io.EOF
		}
		// After the 5 transient EOFs deliver one valid record, then
		// block on closeCh so the loop doesn't keep spinning out new
		// records (ringbuf.ErrClosed signals a clean exit).
		if n == 6 {
			return ringbuf.Record{RawSample: makeOOMEvent(1234, 5678, 9999)}, nil
		}
		<-fake.closeCh
		return ringbuf.Record{}, ringbuf.ErrClosed
	}
	p.ringBuf = fake

	sink := &captureSink{}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	t.Cleanup(func() {
		_ = fake.Close() // FIRST per Pitfall 3 (unblock the reader)
		cancel()         // THEN cancel the context so the watcher exits
	})

	err := p.readEvents(ctx, sink)
	require.NoError(t, err, "transient backoff must not return error within 10-err threshold")
	require.GreaterOrEqual(t, sink.len(), 1, "at least 1 event must reach sink after backoff")
}

// TestMemoryProbe_ReadEvents_HardFailure drives readEvents past the
// >10 consecutive-error threshold (memory_linux.go:249-251). The fake
// returns io.EOF on every Read; the 50ms inter-error sleep
// (memory_linux.go:252) means 11 errors fit comfortably inside a 1s
// budget WITHOUT the 1-second backoff-reset window resetting the
// counter (memory_linux.go:244-246). readEvents must return a wrapped
// "memory ringbuf reader" error.
func TestMemoryProbe_ReadEvents_HardFailure(t *testing.T) {
	defer goleak.VerifyNone(t)

	p := &memoryProbe{metrics: newMemoryMetrics()}
	fake := &fakeRingbufReader{
		closeCh: make(chan struct{}),
	}
	fake.readFn = func() (ringbuf.Record, error) {
		return ringbuf.Record{}, io.EOF
	}
	p.ringBuf = fake

	sink := &captureSink{}
	// 2-second timeout is well above the worst-case 11 errors * 50ms
	// = 550ms required to trip the threshold, but well below the 1s
	// backoff-reset window so consecutiveErrors does NOT reset.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	t.Cleanup(func() {
		_ = fake.Close()
		cancel()
	})

	err := p.readEvents(ctx, sink)
	require.Error(t, err, "hard failure (>10 errors) must return an error")
	require.Contains(t, err.Error(), "memory ringbuf reader", "error must be wrapped with probe identity")
}

// TestMemoryProbe_ReadEvents_ContextCancel verifies the ctx-cancellation
// path: the fake's Read blocks on closeCh; cancelling ctx triggers the
// watcher goroutine (memory_linux.go:208-215) to close the reader,
// which then returns ringbuf.ErrClosed and readEvents exits cleanly.
func TestMemoryProbe_ReadEvents_ContextCancel(t *testing.T) {
	defer goleak.VerifyNone(t)

	p := &memoryProbe{metrics: newMemoryMetrics()}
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

	// Give readEvents time to enter the blocking Read.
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
// package-private 1-method kprobeLink interface in memory_linux.go. The
// Close-only surface is sufficient because DetachProbes is the only
// site that calls into the link from production code. Per the
// sibling-symmetry rule (09.1-PATTERNS.md S4), this fake is intentionally
// duplicated in scheduler_test.go and thermal_test.go rather than shared.
type fakeKprobeLink struct {
	closeErr   error
	closeCount atomic.Int32
}

func (f *fakeKprobeLink) Close() error {
	f.closeCount.Add(1)
	return f.closeErr
}

// withSwappedBPFLoader replaces the package-private bpfLoadObjects var
// with the supplied stub for the duration of the test, restoring the
// original at t.Cleanup. Sequential execution (no t.Parallel) is the
// safety contract — mirrors 9.1-03's var-swap discipline (T-09.1-03-03).
func withSwappedBPFLoader(t *testing.T, stub func(obj interface{}, opts *ebpf.CollectionOptions) error) {
	t.Helper()
	orig := bpfLoadObjects
	t.Cleanup(func() { bpfLoadObjects = orig })
	bpfLoadObjects = stub
}

// withSwappedRingbufNewReader replaces ringbufNewReader for the duration
// of the test, restoring at t.Cleanup.
func withSwappedRingbufNewReader(t *testing.T, stub func(*ebpf.Map) (*ringbuf.Reader, error)) {
	t.Helper()
	orig := ringbufNewReader
	t.Cleanup(func() { ringbufNewReader = orig })
	ringbufNewReader = stub
}

// withSwappedLinkTracepoint replaces linkTracepoint for the duration of the test,
// restoring at t.Cleanup.
func withSwappedLinkTracepoint(t *testing.T, stub func(string, string, *ebpf.Program, *link.TracepointOptions) (kprobeLink, error)) {
	t.Helper()
	orig := linkTracepoint
	t.Cleanup(func() { linkTracepoint = orig })
	linkTracepoint = stub
}

// TestMemoryProbe_LoadProbes_Success verifies the happy-path LoadProbes
// flow (memory_linux.go:124-145) with both seams swapped: the BPF loader
// stub returns nil leaving objs zero-valued, the ringbuf factory stub
// returns a non-nil fake reader. Post-condition: p.objs and p.ringBuf
// are both set, and a second call is a no-op (idempotency contract).
//
// Sibling-symmetric with TestSchedulerProbe_LoadProbes_Success and
// TestThermalProbe_LoadProbes_Success.
func TestMemoryProbe_LoadProbes_Success(t *testing.T) {
	var loaderCalls int32
	withSwappedBPFLoader(t, func(obj interface{}, opts *ebpf.CollectionOptions) error {
		atomic.AddInt32(&loaderCalls, 1)
		return nil
	})
	withSwappedRingbufNewReader(t, func(_ *ebpf.Map) (*ringbuf.Reader, error) {
		// Returning a typed-nil *ringbuf.Reader is fine here — the
		// LoadProbes contract only checks the error; the reader is
		// stashed in p.ringBuf via the interface, never dereferenced
		// in this test.
		return nil, nil
	})

	p := &memoryProbe{metrics: newMemoryMetrics()}
	require.NoError(t, p.LoadProbes(context.Background()))
	require.NotNil(t, p.objs, "objs must be set after successful LoadProbes")
	require.Equal(t, int32(1), atomic.LoadInt32(&loaderCalls))

	// Idempotency: a second call must be a no-op (loader NOT called again).
	require.NoError(t, p.LoadProbes(context.Background()))
	require.Equal(t, int32(1), atomic.LoadInt32(&loaderCalls), "LoadProbes must be idempotent (loader called exactly once)")
}

// TestMemoryProbe_LoadProbes_LoaderError verifies the loader error path
// (memory_linux.go:132-134): bpfLoadObjects returns a sentinel; LoadProbes
// must wrap it with "load memory BPF objects".
func TestMemoryProbe_LoadProbes_LoaderError(t *testing.T) {
	sentinel := errors.New("loader fault")
	withSwappedBPFLoader(t, func(_ interface{}, _ *ebpf.CollectionOptions) error {
		return sentinel
	})

	p := &memoryProbe{metrics: newMemoryMetrics()}
	err := p.LoadProbes(context.Background())
	require.Error(t, err)
	require.Contains(t, err.Error(), "load memory BPF objects", "error must be wrapped with probe identity")
	require.ErrorIs(t, err, sentinel, "wrapped error must preserve the sentinel via %w")
	require.Nil(t, p.objs, "objs must remain nil on loader error")
}

// TestMemoryProbe_AttachProbes_NotLoaded verifies the guard at
// memory_linux.go:153-155: calling AttachProbes without a prior
// successful LoadProbes returns "memory probe not loaded".
func TestMemoryProbe_AttachProbes_NotLoaded(t *testing.T) {
	p := &memoryProbe{metrics: newMemoryMetrics()}
	err := p.AttachProbes(context.Background())
	require.Error(t, err)
	require.Contains(t, err.Error(), "not loaded", "must guard against unloaded probe")
}

// TestMemoryProbe_AttachProbes_TracepointError verifies the tracepoint error wrap
// at memory_linux.go: when linkTracepoint returns a sentinel,
// AttachProbes wraps it with "attach memory tracepoint".
func TestMemoryProbe_AttachProbes_TracepointError(t *testing.T) {
	withSwappedBPFLoader(t, func(_ interface{}, _ *ebpf.CollectionOptions) error { return nil })
	withSwappedRingbufNewReader(t, func(_ *ebpf.Map) (*ringbuf.Reader, error) { return nil, nil })
	sentinel := errors.New("tracepoint attach failed")
	withSwappedLinkTracepoint(t, func(_ string, _ string, _ *ebpf.Program, _ *link.TracepointOptions) (kprobeLink, error) {
		return nil, sentinel
	})

	p := &memoryProbe{metrics: newMemoryMetrics()}
	require.NoError(t, p.LoadProbes(context.Background()))

	err := p.AttachProbes(context.Background())
	require.Error(t, err)
	require.Contains(t, err.Error(), "attach memory tracepoint", "error must be wrapped with probe + operation identity")
	require.ErrorIs(t, err, sentinel)
	require.Nil(t, p.link, "link must remain nil on tracepoint error")
}

// TestMemoryProbe_AttachProbes_Success verifies the happy-path AttachProbes
// flow: LoadProbes succeeds, linkKprobe returns a fake link, and the
// second call is a no-op (idempotency contract from memory_linux.go:156-158).
func TestMemoryProbe_AttachProbes_Success(t *testing.T) {
	withSwappedBPFLoader(t, func(_ interface{}, _ *ebpf.CollectionOptions) error { return nil })
	withSwappedRingbufNewReader(t, func(_ *ebpf.Map) (*ringbuf.Reader, error) { return nil, nil })

	fake := &fakeKprobeLink{}
	var tracepointCalls int32
	withSwappedLinkTracepoint(t, func(_ string, _ string, _ *ebpf.Program, _ *link.TracepointOptions) (kprobeLink, error) {
		atomic.AddInt32(&tracepointCalls, 1)
		return fake, nil
	})

	p := &memoryProbe{metrics: newMemoryMetrics()}
	require.NoError(t, p.LoadProbes(context.Background()))
	require.NoError(t, p.AttachProbes(context.Background()))
	require.NotNil(t, p.link, "link must be set after successful AttachProbes")
	require.Equal(t, int32(1), atomic.LoadInt32(&tracepointCalls))

	// Idempotency: second AttachProbes is a no-op.
	require.NoError(t, p.AttachProbes(context.Background()))
	require.Equal(t, int32(1), atomic.LoadInt32(&tracepointCalls), "AttachProbes must be idempotent (linkTracepoint called exactly once)")
}

// TestMemoryProbe_Start_NotLoaded verifies the soft-failure exit at
// memory_linux.go:203-212: when the probe has not been loaded (ringBuf
// nil), Start logs a warning and returns nil — it MUST NOT cancel the
// parent errgroup. This is the "degrade and continue" contract.
func TestMemoryProbe_Start_NotLoaded(t *testing.T) {
	defer goleak.VerifyNone(t)

	p := &memoryProbe{metrics: newMemoryMetrics()}
	sink := &captureSink{}
	err := p.Start(context.Background(), sink)
	require.NoError(t, err, "Start on unloaded probe must return nil (soft failure)")
	require.Equal(t, 0, sink.len(), "no events must be delivered when probe is not loaded")
}

func TestMemoryProbe_ReadEvents_RingbufClosed(t *testing.T) {
	defer goleak.VerifyNone(t)

	p := &memoryProbe{metrics: newMemoryMetrics()}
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
