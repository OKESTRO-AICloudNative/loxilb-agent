//go:build linux
// +build linux

package vllm

import (
	"context"
	"testing"

	"github.com/cilium/ebpf/link"

	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/aimon/common"
)

// TestDetachProbes_DoesNotAffectOtherPIDs verifies that detaching uprobes
// from one PID does not close or remove links belonging to other PIDs.
func TestDetachProbes_DoesNotAffectOtherPIDs(t *testing.T) {
	mon := NewVLLMMarkerMonitor(nil)
	mon.metrics = common.NewVLLMMetrics()

	pid1 := 1001
	pid2 := 1002

	// Populate per-PID link entries directly.
	// pid1 gets an empty slice (DetachProbes will iterate it with no Close calls).
	// pid2 gets a slice with a known length — DetachProbes(pid1) must not touch it.
	mon.links[pid1] = []link.Link{}
	mon.links[pid2] = make([]link.Link, 3) // 3 nil entries, never iterated by DetachProbes(pid1)

	mon.attachedPIDs[pid1] = struct{}{}
	mon.attachedPIDs[pid2] = struct{}{}

	// Detach pid1 only
	err := mon.DetachProbes(context.Background(), pid1)
	if err != nil {
		t.Fatalf("DetachProbes(%d) returned error: %v", pid1, err)
	}

	// pid1 must be fully removed
	if _, ok := mon.links[pid1]; ok {
		t.Errorf("m.links[%d] should be absent after DetachProbes", pid1)
	}
	if _, ok := mon.attachedPIDs[pid1]; ok {
		t.Errorf("m.attachedPIDs[%d] should be absent after DetachProbes", pid1)
	}

	// pid2 must be completely untouched
	pid2Links, ok := mon.links[pid2]
	if !ok {
		t.Fatalf("m.links[%d] should still exist after DetachProbes(%d)", pid2, pid1)
	}
	if len(pid2Links) != 3 {
		t.Errorf("m.links[%d] length = %d, want 3", pid2, len(pid2Links))
	}
	if _, ok := mon.attachedPIDs[pid2]; !ok {
		t.Errorf("m.attachedPIDs[%d] should still exist after DetachProbes(%d)", pid2, pid1)
	}
}

// TestStop_ClosesAllPIDLinks verifies that Stop() closes links for all PIDs
// and resets the links map to empty.
func TestStop_ClosesAllPIDLinks(t *testing.T) {
	mon := NewVLLMMarkerMonitor(nil)
	mon.metrics = common.NewVLLMMetrics()
	mon.initialized = true

	// Manually wire up minimal state for Stop() to succeed.
	mon.stopCh = make(chan struct{})
	mon.running = true
	mon.ringBuf = newMockRingBufReader()

	// Populate per-PID links with empty slices (Stop iterates + closes all,
	// but empty slices mean no actual Close calls on nil link.Link values).
	mon.links[100] = []link.Link{}
	mon.links[200] = []link.Link{}
	mon.attachedPIDs[100] = struct{}{}
	mon.attachedPIDs[200] = struct{}{}

	// Launch goroutines that Stop() waits for.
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

	if err := mon.Stop(ctx); err != nil {
		t.Fatalf("Stop returned error: %v", err)
	}

	if len(mon.links) != 0 {
		t.Errorf("len(m.links) = %d after Stop, want 0", len(mon.links))
	}
}
