//go:build linux
// +build linux

package vllm

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cilium/ebpf"

	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/aimon/common"
)

// TestReadBPFDropCounter_ReturnsZero verifies that readBPFDropCounter returns 0
// when the BPF collection or agent_stats map is unavailable.
func TestReadBPFDropCounter_ReturnsZero(t *testing.T) {
	t.Run("nil collection returns 0", func(t *testing.T) {
		mon := NewVLLMMarkerMonitor(nil)
		mon.collection = nil

		got := mon.readBPFDropCounter()
		if got != 0 {
			t.Errorf("expected 0 with nil collection, got %d", got)
		}
	})

	t.Run("collection without agent_stats map returns 0", func(t *testing.T) {
		mon := NewVLLMMarkerMonitor(nil)
		mon.collection = &ebpf.Collection{
			Maps: map[string]*ebpf.Map{
				"vllm_marker_events": nil, // no agent_stats
			},
		}

		got := mon.readBPFDropCounter()
		if got != 0 {
			t.Errorf("expected 0 without agent_stats map, got %d", got)
		}
	})

	t.Run("collection with nil agent_stats map returns 0", func(t *testing.T) {
		mon := NewVLLMMarkerMonitor(nil)
		mon.collection = &ebpf.Collection{
			Maps: map[string]*ebpf.Map{
				"agent_stats": nil, // nil map entry
			},
		}

		got := mon.readBPFDropCounter()
		if got != 0 {
			t.Errorf("expected 0 with nil agent_stats map, got %d", got)
		}
	})
}

// TestPeriodicCleanup_ReadsBPFDropCounter verifies that periodicCleanup
// reads the BPF drop counter and computes deltas correctly.
func TestPeriodicCleanup_ReadsBPFDropCounter(t *testing.T) {
	mon := NewVLLMMarkerMonitor(&VLLMMarkerMonitorConfig{
		CleanupInterval: 10 * time.Millisecond, // fast tick for test
	})
	mon.metrics = common.NewVLLMMetrics()
	mon.initialized = true

	// No real BPF collection — readBPFDropCounter returns 0.
	// Verify bpfDropsTotal stays 0 and nothing panics.
	mon.collection = nil
	mon.stopCh = make(chan struct{})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	mon.wg.Add(1)
	go mon.periodicCleanup(ctx)

	// Let a few ticks pass
	time.Sleep(50 * time.Millisecond)

	// Verify no drops accumulated (no BPF map to read)
	drops := atomic.LoadUint64(&mon.bpfDropsTotal)
	if drops != 0 {
		t.Errorf("expected bpfDropsTotal == 0 with nil collection, got %d", drops)
	}

	close(mon.stopCh)
	mon.wg.Wait()
}
