//go:build linux
// +build linux

package vllm

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/cilium/ebpf"
	"github.com/cilium/ebpf/ringbuf"
	"go.uber.org/goleak"

	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/aimon/common"
)

// mockRingBufReader simulates a ringbuf.Reader for testing.
// Read blocks until Close is called, then returns ringbuf.ErrClosed.
type mockRingBufReader struct {
	closeOnce sync.Once
	closeCh   chan struct{}
}

func newMockRingBufReader() *mockRingBufReader {
	return &mockRingBufReader{closeCh: make(chan struct{})}
}

func (m *mockRingBufReader) Read() (ringbuf.Record, error) {
	<-m.closeCh
	return ringbuf.Record{}, ringbuf.ErrClosed
}

func (m *mockRingBufReader) Close() error {
	m.closeOnce.Do(func() { close(m.closeCh) })
	return nil
}

// TestVLLMMarkerMonitorStop_NoLeaks verifies that Start+Stop leaves no
// goroutine leaks. It uses goleak to detect any lingering goroutines.
func TestVLLMMarkerMonitorStop_NoLeaks(t *testing.T) {
	defer goleak.VerifyNone(t)

	mon := NewVLLMMarkerMonitor(nil)

	// Initialize metrics so processEvents can function
	mon.metrics = common.NewVLLMMetrics()
	mon.initialized = true

	// Inject mock ring buffer (bypasses LoadEBPFPrograms)
	mon.ringBuf = newMockRingBufReader()

	// Manually wire up the goroutine lifecycle that Start() performs,
	// without needing real BPF programs or /proc scanning.
	mon.stopCh = make(chan struct{})
	mon.running = true
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	mon.wg.Add(4)
	go mon.readEvents(ctx)
	go mon.processEvents(ctx)
	// Use lightweight replacements for periodicProcessDiscovery and
	// periodicCleanup that respect stopCh without scanning /proc.
	go func() {
		defer mon.wg.Done()
		<-mon.stopCh
	}()
	go func() {
		defer mon.wg.Done()
		<-mon.stopCh
	}()

	// Give goroutines time to start
	time.Sleep(10 * time.Millisecond)

	// Stop should drain all goroutines within the 5s timeout
	if err := mon.Stop(ctx); err != nil {
		t.Fatalf("Stop returned error: %v", err)
	}
}

// TestVLLMMarkerMonitorStop_Idempotent verifies that calling Stop twice
// does not panic or return an error.
func TestVLLMMarkerMonitorStop_Idempotent(t *testing.T) {
	defer goleak.VerifyNone(t)

	mon := NewVLLMMarkerMonitor(nil)
	mon.metrics = common.NewVLLMMetrics()
	mon.initialized = true
	mon.ringBuf = newMockRingBufReader()
	mon.stopCh = make(chan struct{})
	mon.running = true

	ctx := context.Background()
	mon.wg.Add(4)
	go mon.readEvents(ctx)
	go mon.processEvents(ctx)
	go func() {
		defer mon.wg.Done()
		<-mon.stopCh
	}()
	go func() {
		defer mon.wg.Done()
		<-mon.stopCh
	}()

	time.Sleep(10 * time.Millisecond)

	if err := mon.Stop(ctx); err != nil {
		t.Fatalf("first Stop returned error: %v", err)
	}

	// Second Stop should be a no-op (running is already false)
	if err := mon.Stop(ctx); err != nil {
		t.Fatalf("second Stop returned error: %v", err)
	}
}

// TestRestartSafe is an alias so that -run TestRestart matches the restart
// safety test (the full name TestVLLMMarkerMonitorRestartSafe does not contain
// the contiguous substring "TestRestart").
func TestRestartSafe(t *testing.T) {
	TestVLLMMarkerMonitorRestartSafe(t)
}

// TestVLLMMarkerMonitorRestartSafe verifies that Stop() followed by Start()
// succeeds without panicking on a closed channel. This is the core US-204 test.
func TestVLLMMarkerMonitorRestartSafe(t *testing.T) {
	defer goleak.VerifyNone(t)

	mon := NewVLLMMarkerMonitor(nil)
	ctx := context.Background()

	// --- First cycle: manual setup (bypasses real BPF) ---
	mon.metrics = common.NewVLLMMetrics()
	mon.initialized = true
	mon.ringBuf = newMockRingBufReader()
	mon.stopCh = make(chan struct{})
	mon.running = true

	mon.wg.Add(4)
	go mon.readEvents(ctx)
	go mon.processEvents(ctx)
	go func() {
		defer mon.wg.Done()
		<-mon.stopCh
	}()
	go func() {
		defer mon.wg.Done()
		<-mon.stopCh
	}()

	time.Sleep(10 * time.Millisecond)

	// --- Stop: should cleanly tear down all state ---
	if err := mon.Stop(ctx); err != nil {
		t.Fatalf("Stop returned error: %v", err)
	}

	// Verify Stop() properly reset state for restartability
	if mon.running {
		t.Error("running should be false after Stop")
	}
	if mon.initialized {
		t.Error("initialized should be false after Stop")
	}
	if mon.collection != nil {
		t.Error("collection should be nil after Stop")
	}
	if mon.ringBuf != nil {
		t.Error("ringBuf should be nil after Stop")
	}
	if mon.stopCh != nil {
		t.Error("stopCh should be nil after Stop")
	}

	// --- Second cycle: re-inject mocks, then call Start() ---
	// Initialize() is pure Go (creates metrics), so let Start() call it.
	// Pre-set collection + ringBuf to bypass LoadEBPFPrograms (needs real BPF).
	mon.collection = &ebpf.Collection{}
	mon.ringBuf = newMockRingBufReader()

	// Start() must not panic on the previously-closed stopCh
	if err := mon.Start(ctx); err != nil {
		t.Fatalf("second Start returned error: %v", err)
	}

	// Verify second Start() re-initialized state
	if !mon.running {
		t.Error("running should be true after second Start")
	}
	if !mon.initialized {
		t.Error("initialized should be true after second Start (Initialize called)")
	}
	if mon.stopCh == nil {
		t.Error("stopCh should be recreated by Start")
	}

	time.Sleep(10 * time.Millisecond)

	// --- Final cleanup ---
	if err := mon.Stop(ctx); err != nil {
		t.Fatalf("final Stop returned error: %v", err)
	}
}
