//go:build linux
// +build linux

package vllm

import (
	"context"
	"sync"
	"testing"
	"time"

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
	mon.running = true
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	mon.wg.Add(3)
	go mon.readEvents(ctx)
	go mon.processEvents(ctx)
	// Use a lightweight replacement for periodicProcessDiscovery that
	// respects stopCh without scanning /proc.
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
	mon.running = true

	ctx := context.Background()
	mon.wg.Add(3)
	go mon.readEvents(ctx)
	go mon.processEvents(ctx)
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
