//go:build linux

package vllm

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
	"github.com/cilium/ebpf/ringbuf"
	"github.com/stretchr/testify/require"
	"go.uber.org/goleak"

	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/aimon/common"
)

// errCountReader returns io.EOF for the first N reads, then blocks until closed.
// After reconnect replaces this reader, the new reader returns real records.
type errCountReader struct {
	mu        sync.Mutex
	errCount  int
	maxErrors int
	closeCh   chan struct{}
	closeOnce sync.Once
}

func newErrCountReader(maxErrors int) *errCountReader {
	return &errCountReader{
		maxErrors: maxErrors,
		closeCh:   make(chan struct{}),
	}
}

func (r *errCountReader) Read() (ringbuf.Record, error) {
	r.mu.Lock()
	if r.errCount < r.maxErrors {
		r.errCount++
		r.mu.Unlock()
		return ringbuf.Record{}, io.EOF
	}
	r.mu.Unlock()

	// Block until close (simulates no-data state that triggers reconnect)
	<-r.closeCh
	return ringbuf.Record{}, ringbuf.ErrClosed
}

func (r *errCountReader) Close() error {
	r.closeOnce.Do(func() { close(r.closeCh) })
	return nil
}

// recordThenBlockReader returns pre-loaded records, then blocks until closed.
type recordThenBlockReader struct {
	mu        sync.Mutex
	records   []ringbuf.Record
	idx       int
	closeCh   chan struct{}
	closeOnce sync.Once
}

func newRecordThenBlockReader(records []ringbuf.Record) *recordThenBlockReader {
	return &recordThenBlockReader{
		records: records,
		closeCh: make(chan struct{}),
	}
}

func (r *recordThenBlockReader) Read() (ringbuf.Record, error) {
	r.mu.Lock()
	if r.idx < len(r.records) {
		rec := r.records[r.idx]
		r.idx++
		r.mu.Unlock()
		return rec, nil
	}
	r.mu.Unlock()

	<-r.closeCh
	return ringbuf.Record{}, ringbuf.ErrClosed
}

func (r *recordThenBlockReader) Close() error {
	r.closeOnce.Do(func() { close(r.closeCh) })
	return nil
}

// makeMinimalRecord builds a valid ring buffer record with just a header.
func makeMinimalRecord(eventType uint8) ringbuf.Record {
	buf := make([]byte, aiEventHeaderSize)
	binary.LittleEndian.PutUint64(buf[0:8], uint64(time.Now().UnixNano()))
	binary.LittleEndian.PutUint32(buf[8:12], 1234)  // PID
	binary.LittleEndian.PutUint32(buf[12:16], 1234)  // TID
	buf[16] = AIFrameworkVLLM                         // FrameworkType
	buf[17] = eventType                               // EventType
	return ringbuf.Record{RawSample: buf}
}

// TestReadEvents_Reconnects verifies that readEvents:
// 1. Classifies io.EOF as transient and enters backoff
// 2. After maxReconnectAttempts, calls reconnectRingBuffer
// 3. After successful reconnect, events flow again
// 4. ringbufReconnects counter is incremented
//
// Redesigned per Phase 9.1 plan 09.1-01 (RESEARCH §Pattern 1 + Pitfall 3):
//   - CRITICAL FIX #1: Drop `go mon.processEvents(ctx)` from setup — the test
//     drains mon.eventCh DIRECTLY; processEvents would compete and steal events.
//   - CRITICAL FIX #2: t.Cleanup closes BOTH readers BEFORE mon.Stop — readers
//     FIRST unblocks the readEvents goroutine (Pitfall 3 ordering); without
//     this, mon.Stop deadlocks waiting for readEvents to exit, and goleak
//     reports the leaked goroutine on test failure.
//   - Explicit require.Equal assertions on production seams:
//     ringbufReconnects atomic counter (vllm_marker_monitor.go:737) and
//     factoryCalled (per-test atomic) cross-checks ringBufFactory invocation.
func TestReadEvents_Reconnects(t *testing.T) {
	// Register goleak FIRST so it runs LAST (t.Cleanup is LIFO).
	// Reader-close + mon.Stop cleanup is registered later → fires FIRST,
	// unblocking the readEvents goroutine BEFORE goleak inspects.
	// Surfaced by 9.1-07 AWS sweep iter #1 (sequential failure on Linux):
	// `defer goleak.VerifyNone(t)` runs BEFORE any t.Cleanup, so the
	// fake reader's blocking Read() was still parked when goleak checked.
	t.Cleanup(func() { goleak.VerifyNone(t) })

	mon := NewVLLMMarkerMonitor(nil)
	mon.metrics = common.NewVLLMMetrics()
	mon.initialized = true

	// Use very short backoffs so the test completes quickly
	mon.readBackoffs = []time.Duration{1 * time.Millisecond, 2 * time.Millisecond, 3 * time.Millisecond}
	mon.maxReconnectAttempts = 3

	// Inject reader that returns io.EOF maxReconnectAttempts+1 times then
	// blocks. Production code uses `>`, not `>=`, at vllm_marker_monitor.go:710
	// (`consecutiveErrors > m.maxReconnectAttempts`), so we need ONE MORE error
	// than maxReconnectAttempts to trigger reconnect.
	initialReader := newErrCountReader(4)
	mon.ringBuf = initialReader

	// Post-reconnect: factory returns a reader pre-loaded with 2 records, then
	// blocks. Records are drained directly from mon.eventCh below (NO
	// processEvents goroutine — production drain is not the SUT here).
	postReader := newRecordThenBlockReader([]ringbuf.Record{
		makeMinimalRecord(uint8(AIEventScheduleStart)),
		makeMinimalRecord(uint8(AIEventScheduleEnd)),
	})

	var factoryCalled int32
	mon.ringBufFactory = func(_ *ebpf.Map) (ringBufReader, error) {
		atomic.AddInt32(&factoryCalled, 1)
		return postReader, nil
	}

	// Non-nil sentinel — production guard at vllm_marker_monitor.go:817-820
	// checks bpfMap != nil before invoking the factory. The factory below
	// ignores the map argument, but the guard fires BEFORE the factory call,
	// so a zero-value *ebpf.Map is sufficient (only != nil is checked, never
	// dereferenced).
	mon.collection = &ebpf.Collection{
		Maps: map[string]*ebpf.Map{"vllm_marker_events": {}},
	}

	mon.stopCh = make(chan struct{})
	mon.running = true

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Pitfall 3 ordering: readers FIRST (unblock Read), then mon.Stop (orderly
	// shutdown). Use a single closure to make ordering explicit.
	//
	// IMPORTANT: null out mon.collection BEFORE Stop. The sentinel
	// `&ebpf.Map{}` we placed in Maps has a nil internal *sys.FD, so
	// collection.Close() → map.Close() → fd.Close() would nil-panic on the
	// uninitialized FD. Production code is fine in real life because real
	// maps have real fds; the workaround is test-only.
	t.Cleanup(func() {
		_ = initialReader.Close()
		_ = postReader.Close()
		mon.mu.Lock()
		mon.collection = nil
		mon.mu.Unlock()
		_ = mon.Stop(context.Background())
	})

	mon.wg.Add(1)
	go mon.readEvents(ctx)
	// NO processEvents — test loop drains mon.eventCh directly to avoid the
	// consumer-race that caused the pre-existing skip flake.

	// Drain mon.eventCh directly (no processEvents competition).
	received := 0
	timeout := time.After(5 * time.Second)
	for received < 2 {
		select {
		case <-mon.eventCh:
			received++
		case <-timeout:
			t.Fatalf("timeout: received %d/2 events after reconnect", received)
		}
	}

	// EXPLICIT assertions on production seams (SC-3):
	require.Equal(t, uint64(1), atomic.LoadUint64(&mon.ringbufReconnects),
		"ringbufReconnects must increment exactly once after successful reconnect")
	require.Equal(t, int32(1), atomic.LoadInt32(&factoryCalled),
		"ringBufFactory must be invoked exactly once during reconnect")
}

// TestReadEvents_ReconnectFails verifies that when reconnectRingBuffer fails
// (e.g., the BPF collection has been torn down), readEvents exits cleanly
// without panicking and without incrementing the ringbufReconnects counter.
//
// Redesigned per Phase 9.1 plan 09.1-01 Task 2:
//   - Use a factory closure that always returns (nil, err) so the production
//     guard at vllm_marker_monitor.go:823-827 returns false from
//     reconnectRingBuffer, causing readEvents to exit via the `return` at
//     line 735.
//   - factoryCalled MUST be ≥1 (production attempted the factory once before
//     giving up). ringbufReconnects MUST stay 0 (no successful reconnect).
//   - Pitfall 3 cleanup: reader.Close() FIRST, then mon.Stop().
func TestReadEvents_ReconnectFails(t *testing.T) {
	// Symmetric with TestReadEvents_Reconnects: goleak in t.Cleanup so it
	// fires LAST after reader-close. This test happened to pass under the
	// `defer goleak.VerifyNone(t)` form because its body explicitly waits
	// for mon.wg via a done channel before returning, but the t.Cleanup
	// form is the correct pattern.
	t.Cleanup(func() { goleak.VerifyNone(t) })

	mon := NewVLLMMarkerMonitor(nil)
	mon.metrics = common.NewVLLMMetrics()
	mon.initialized = true
	mon.readBackoffs = []time.Duration{1 * time.Millisecond, 2 * time.Millisecond, 3 * time.Millisecond}
	mon.maxReconnectAttempts = 3

	// Reader returns io.EOF enough times to trigger reconnect
	// (consecutiveErrors > maxReconnectAttempts → 4 EOFs needed).
	initialReader := newErrCountReader(4)
	mon.ringBuf = initialReader

	// Non-nil sentinel so reconnectRingBuffer reaches the factory invocation
	// (the guard at vllm_marker_monitor.go:812-820 must be satisfied so the
	// factory error is the actual cause of failure — not the nil-collection
	// short-circuit).
	mon.collection = &ebpf.Collection{
		Maps: map[string]*ebpf.Map{"vllm_marker_events": {}},
	}

	// Factory always returns an error → reconnect fails → readEvents exits.
	simulatedErr := errors.New("simulated factory failure")
	var factoryCalled int32
	mon.ringBufFactory = func(_ *ebpf.Map) (ringBufReader, error) {
		atomic.AddInt32(&factoryCalled, 1)
		return nil, simulatedErr
	}

	mon.stopCh = make(chan struct{})
	mon.running = true

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Pitfall 3 cleanup: reader FIRST, Stop SECOND.
	// Null out collection before Stop (see TestReadEvents_Reconnects rationale).
	t.Cleanup(func() {
		_ = initialReader.Close()
		mon.mu.Lock()
		mon.collection = nil
		mon.mu.Unlock()
		_ = mon.Stop(context.Background())
	})

	// Only readEvents goroutine — no processEvents to compete on eventCh.
	mon.wg.Add(1)
	go mon.readEvents(ctx)

	// readEvents should exit on its own after the failed reconnect.
	done := make(chan struct{})
	go func() {
		mon.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		// readEvents exited cleanly — success
	case <-time.After(5 * time.Second):
		t.Fatal("readEvents did not exit after failed reconnect")
	}

	// Verify no successful reconnect was recorded.
	require.Equal(t, uint64(0), atomic.LoadUint64(&mon.ringbufReconnects),
		"ringbufReconnects must stay 0 when factory fails")
	require.GreaterOrEqual(t, atomic.LoadInt32(&factoryCalled), int32(1),
		"ringBufFactory must be invoked at least once during failed reconnect")
}

// TestReadEvents_NonTransientErrorNoReconnect verifies that a single
// non-io.EOF, non-repeated error does NOT trigger backoff or reconnect.
//
// Production logic at vllm_marker_monitor.go:702-750: an error is "transient"
// iff it is io.EOF OR it occurred within 1 second of the previous error.
// A single, isolated non-EOF error therefore takes the non-transient branch
// at line 746, which resets consecutiveErrors and does NOT invoke
// reconnectRingBuffer.
//
// Redesigned per Phase 9.1 plan 09.1-01 Task 2:
//   - Use nonTransientErrReader: emits ONE non-EOF error, then blocks on
//     closeCh (mirroring errCountReader's shape without the EOF cycle).
//   - Drive readEvents for ~200ms via a deadline check; assert both
//     counters stayed at zero.
//   - Pitfall 3 cleanup: reader.Close() FIRST, then mon.Stop().
//   - factoryCalled MUST be 0 (factory never invoked because reconnect path
//     was never taken).
//   - ringbufReconnects MUST be 0.
func TestReadEvents_NonTransientErrorNoReconnect(t *testing.T) {
	// Goleak in t.Cleanup (LIFO LAST) — same ordering fix as
	// TestReadEvents_Reconnects; without it the nonTransientErrReader's
	// blocking Read leaked the readEvents goroutine past goleak.
	t.Cleanup(func() { goleak.VerifyNone(t) })

	mon := NewVLLMMarkerMonitor(nil)
	mon.metrics = common.NewVLLMMetrics()
	mon.initialized = true
	mon.readBackoffs = []time.Duration{1 * time.Millisecond, 2 * time.Millisecond, 3 * time.Millisecond}
	mon.maxReconnectAttempts = 3

	simulatedErr := errors.New("non-transient simulated error")
	reader := newNonTransientErrReader(simulatedErr)
	mon.ringBuf = reader

	// Non-nil sentinel for consistency with the other reconnect tests.
	// Production guard at vllm_marker_monitor.go:816-819 rejects nil; this
	// test never triggers reconnect (only one non-transient error), but the
	// sentinel keeps all three tests' setups aligned.
	mon.collection = &ebpf.Collection{
		Maps: map[string]*ebpf.Map{"vllm_marker_events": {}},
	}

	// Factory MUST NOT be invoked — non-transient error path skips reconnect.
	var factoryCalled int32
	mon.ringBufFactory = func(_ *ebpf.Map) (ringBufReader, error) {
		atomic.AddInt32(&factoryCalled, 1)
		return nil, errors.New("factory should not be called in this test")
	}

	mon.stopCh = make(chan struct{})
	mon.running = true

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Pitfall 3 cleanup: reader FIRST, Stop SECOND.
	// Null out collection before Stop (see TestReadEvents_Reconnects rationale).
	t.Cleanup(func() {
		_ = reader.Close()
		mon.mu.Lock()
		mon.collection = nil
		mon.mu.Unlock()
		_ = mon.Stop(context.Background())
	})

	// Only readEvents goroutine — no processEvents to compete on eventCh.
	mon.wg.Add(1)
	go mon.readEvents(ctx)

	// Drive readEvents for ~200ms. The reader emits one error then blocks
	// indefinitely on Read; if the production code mistakenly classified the
	// error as transient, it would enter backoff and (eventually) reconnect.
	<-time.After(200 * time.Millisecond)

	require.Equal(t, int32(0), atomic.LoadInt32(&factoryCalled),
		"ringBufFactory MUST NOT be invoked when only a non-transient error occurs")
	require.Equal(t, uint64(0), atomic.LoadUint64(&mon.ringbufReconnects),
		"ringbufReconnects MUST stay 0 when reconnect path is not taken")
}

// nonTransientErrReader emits a single non-EOF error on the first Read, then
// blocks until Close. Mirrors errCountReader's shape without the EOF cycle —
// used to assert the production non-transient error branch.
type nonTransientErrReader struct {
	mu        sync.Mutex
	err       error
	errSent   bool
	closeCh   chan struct{}
	closeOnce sync.Once
}

func newNonTransientErrReader(err error) *nonTransientErrReader {
	return &nonTransientErrReader{
		err:     err,
		closeCh: make(chan struct{}),
	}
}

func (r *nonTransientErrReader) Read() (ringbuf.Record, error) {
	r.mu.Lock()
	if !r.errSent {
		r.errSent = true
		r.mu.Unlock()
		return ringbuf.Record{}, r.err
	}
	r.mu.Unlock()

	<-r.closeCh
	return ringbuf.Record{}, ringbuf.ErrClosed
}

func (r *nonTransientErrReader) Close() error {
	r.closeOnce.Do(func() { close(r.closeCh) })
	return nil
}
