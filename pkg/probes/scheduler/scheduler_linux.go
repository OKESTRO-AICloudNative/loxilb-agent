//go:build linux

//go:generate go run github.com/cilium/ebpf/cmd/bpf2go -target amd64 schedTrace ./scheduler.bpf.c -- -I../../../gpu-ebpf/headers -I../../../gpu-ebpf/libbpf/src/build/usr/include -I../../../gpu-ebpf/programs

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
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cilium/ebpf"
	"github.com/cilium/ebpf/link"
	"github.com/cilium/ebpf/ringbuf"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/probes"
)

// ringbufReader abstracts ringbuf.Reader for testability.
// Mirrors the seam shipped at pkg/aimon/vllm/vllm_marker_monitor.go:103-107.
// *ringbuf.Reader (returned by ringbuf.NewReader) satisfies this interface
// via its existing Read() (Record, error) and Close() error methods, so
// production wiring is unchanged.
type ringbufReader interface {
	Read() (ringbuf.Record, error)
	Close() error
}

// kprobeLink abstracts link.Link for testability. We only call Close()
// from DetachProbes, so a 1-method interface suffices and avoids the
// unexported isLink() that prevents non-link-package fakes. link.Link
// satisfies this interface via its existing Close() error method, so
// production wiring is unchanged.
type kprobeLink interface {
	Close() error
}

// ringbufNewReader is the package-private factory indirection enabling
// test injection. Production code uses ringbuf.NewReader; tests in
// scheduler_test.go may override this var to inject a fake reader factory.
var ringbufNewReader = ringbuf.NewReader

// bpfLoadObjects is the package-private factory indirection enabling
// test injection of the BPF-object loader. Production code uses
// loadSchedTraceObjects (bpf2go-generated); tests may override.
var bpfLoadObjects = loadSchedTraceObjects

// linkTracepoint is the package-private factory indirection enabling
// test injection of link.Tracepoint. Production code uses link.Tracepoint;
// tests may override to return a fake kprobeLink. The adapter pattern
// is needed because the production link.Tracepoint returns link.Link (which
// has an unexported isLink() method) — we narrow to kprobeLink at the
// seam so tests can inject a Close-only fake.
//
// BUG-SCHED fix: the scheduler probe previously used kprobe/finish_task_switch,
// which fails on kernel >=5.14 where GCC IPA-SRA renames the function to
// finish_task_switch.isra.0. The tp/sched/sched_switch tracepoint is stable
// across all kernel versions and replaces the kprobe approach.
var linkTracepoint = func(group, name string, prog *ebpf.Program, opts *link.TracepointOptions) (kprobeLink, error) {
	return link.Tracepoint(group, name, prog, opts)
}

// tracepointGroup and tracepointName identify the sched_switch tracepoint
// that scheduler.bpf.c attaches to.
const tracepointGroup = "sched"
const tracepointName = "sched_switch"

// switchEventSize is the wire size of struct sched_switch_event from
// gpu-ebpf/headers/common_probe_events.h: a 32-byte tier1_event_header
// followed by prev_pid(4) + next_pid(4) + prev_state(8) +
// runqueue_latency_ns(8) + prev_comm[16] = 64 bytes total. decodeEvent
// rejects anything shorter.
const switchEventSize = 64

// Options is the per-probe config. Plan 07-09 ships an empty Options
// struct — operators control activation via opts.Probes.Scheduler.Enabled
// (Plan 07-03 surface); per-probe tuning lands in future plans. The
// struct is kept (not dropped) so the New signature is stable for
// future additive fields.
type Options struct{}

// SwitchEvent is the decoded scheduler context-switch event. It is
// carried as probes.Event.Data so Sink consumers can downcast by
// ProbeName == "scheduler" without re-parsing the raw ringbuf bytes.
type SwitchEvent struct {
	TimestampNs       uint64
	PrevPID           uint32
	NextPID           uint32
	PrevState         uint64
	RunqueueLatencyNs uint64
	CPUID             uint8
	EventFlags        uint8
}

// New constructs a scheduler probe. Returns a *schedulerProbe that
// satisfies probes.ProbeProvider.
func New(_ Options) probes.ProbeProvider {
	return &schedulerProbe{metrics: newSchedulerMetrics()}
}

// Compile-time assertion that schedulerProbe satisfies the contract.
var _ probes.ProbeProvider = (*schedulerProbe)(nil)

type schedulerProbe struct {
	mu      sync.Mutex
	objs    *schedTraceObjects
	link    kprobeLink
	ringBuf ringbufReader
	metrics *schedulerMetrics

	eventsDropped atomic.Uint64
	parseErrors   atomic.Uint64
}

func (p *schedulerProbe) Name() string { return "scheduler" }

// Stats returns the probe's in-process drop/parse-error counters. These
// mirror the Prometheus counters (m.metrics.eventsDropped /
// m.metrics.parseErrors) and exist for direct-inspection callers and
// tests that do not scrape /metrics. WR-04 (07-REVIEW.md): adds the
// missing consumer so the atomic fields are no longer write-only.
func (p *schedulerProbe) Stats() (eventsDropped, parseErrors uint64) {
	return p.eventsDropped.Load(), p.parseErrors.Load()
}

// LoadProbes loads the BPF object and opens the ringbuf reader.
// Idempotent — a second call after a successful load is a no-op.
// The ctx parameter is mandated by probes.ProbeProvider but is currently unused — BPF object load and kprobe attach are blocking, non-cancellable calls; ctx is reserved for a future cancellable-load implementation (WR-05, 07-REVIEW.md).
func (p *schedulerProbe) LoadProbes(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.objs != nil {
		return nil
	}

	objs := &schedTraceObjects{}
	if err := bpfLoadObjects(objs, nil); err != nil {
		return fmt.Errorf("load scheduler BPF objects: %w", err)
	}

	rb, err := ringbufNewReader(objs.SchedEvents)
	if err != nil {
		_ = objs.Close()
		return fmt.Errorf("open scheduler ringbuf: %w", err)
	}

	p.objs = objs
	p.ringBuf = rb
	return nil
}

// AttachProbes attaches the tracepoint program to sched/sched_switch.
// Idempotent — safe to call after a previous DetachProbes.
// The ctx parameter is mandated by probes.ProbeProvider but is currently unused — BPF object load and tracepoint attach are blocking, non-cancellable calls; ctx is reserved for a future cancellable-load implementation (WR-05, 07-REVIEW.md).
func (p *schedulerProbe) AttachProbes(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.objs == nil {
		return errors.New("scheduler probe not loaded")
	}
	if p.link != nil {
		return nil
	}
	tp, err := linkTracepoint(tracepointGroup, tracepointName, p.objs.SchedulerSwitch, nil)
	if err != nil {
		return fmt.Errorf("attach scheduler tracepoint %s/%s: %w", tracepointGroup, tracepointName, err)
	}
	p.link = tp
	return nil
}

// DetachProbes detaches the kprobe, closes the ringbuf reader, and
// unloads the BPF objects. Best-effort — all steps run even if an
// earlier one errors.
func (p *schedulerProbe) DetachProbes(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.link != nil {
		_ = p.link.Close()
		p.link = nil
	}
	if p.ringBuf != nil {
		_ = p.ringBuf.Close()
		p.ringBuf = nil
	}
	if p.objs != nil {
		_ = p.objs.Close()
		p.objs = nil
	}
	return nil
}

// Start runs the ringbuf consumer loop until ctx is cancelled. It is
// invoked on the parent errgroup by probes.Registry.StartAll (Phase 3
// DEP-03 D-06 errgroup join); on ctx.Done it drains, detaches, and
// returns nil so the errgroup shuts down cleanly within the Phase 6
// PROD-01 10s bound.
func (p *schedulerProbe) Start(ctx context.Context, sink probes.Sink) error {
	return p.readEvents(ctx, sink)
}

// readEvents is the canonical push-model ringbuf reader, modelled on
// pkg/aimon/vllm/vllm_marker_monitor.go:660-770 (transient-error
// backoff) and :1171-1177 (non-blocking emit + drop counter).
func (p *schedulerProbe) readEvents(ctx context.Context, sink probes.Sink) error {
	p.mu.Lock()
	rb := p.ringBuf
	p.mu.Unlock()
	if rb == nil {
		// LoadProbes/AttachProbes failed (degrade-and-continue — the
		// probe is already marked failed in agent_plugin_health).
		// Returning nil keeps this a SOFT failure: the probe does
		// nothing, but it does NOT cancel sibling errgroup workers.
		// The hard-failure path (a non-context error from a running
		// reader) is reserved for genuine runtime faults.
		slog.Warn("scheduler probe not started", "reason", "not loaded")
		return nil
	}

	// On ctx cancellation OR an external DetachProbes (which closes the
	// ringbuf without cancelling ctx), the watcher must terminate so
	// defer wg.Wait() can return. watcherDone is closed (deferred BEFORE
	// wg.Wait() so it runs FIRST on every return path) to unblock the
	// watcher on the non-ctx exit path. CR-02 fix (07-REVIEW.md).
	watcherDone := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		select {
		case <-ctx.Done():
			_ = rb.Close()
		case <-watcherDone:
		}
	}()
	defer wg.Wait()
	defer close(watcherDone)

	var consecutiveErrors int
	var lastErrorTime time.Time

	for {
		select {
		case <-ctx.Done():
			slog.Info("scheduler probe stopping", "reason", "ctx done")
			_ = p.DetachProbes(context.Background())
			return nil
		default:
		}

		record, err := rb.Read()
		if err != nil {
			if errors.Is(err, ringbuf.ErrClosed) {
				// Reader closed — either by the ctx watcher above
				// (clean shutdown) or by DetachProbes.
				if ctx.Err() != nil {
					_ = p.DetachProbes(context.Background())
					return nil
				}
				return nil
			}
			// Transient-error backoff: tolerate short bursts, fail
			// hard only on a sustained error storm.
			if time.Since(lastErrorTime) > time.Second {
				consecutiveErrors = 0
			}
			consecutiveErrors++
			lastErrorTime = time.Now()
			if consecutiveErrors > 10 {
				return fmt.Errorf("scheduler ringbuf reader: %w", err)
			}
			time.Sleep(50 * time.Millisecond)
			continue
		}
		consecutiveErrors = 0

		evt, perr := p.decodeEvent(record.RawSample)
		if perr != nil {
			p.parseErrors.Add(1)
			p.metrics.parseErrors.Inc()
			continue
		}

		// Non-blocking emit (pattern from
		// pkg/aimon/vllm/vllm_marker_monitor.go:1171-1177). The Sink
		// contract (D-10) caps Emit at the ringbuf read cycle; on
		// saturation we drop and count rather than block the reader.
		emitCtx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
		emitErr := sink.Emit(emitCtx, evt)
		cancel()
		if emitErr != nil {
			p.eventsDropped.Add(1)
			p.metrics.eventsDropped.Inc()
		}

		p.metrics.RecordEvent(evt)
	}
}

// decodeEvent decodes a raw sched_switch_event from the ringbuf into a
// probes.Event. Layout per gpu-ebpf/headers/common_probe_events.h
// (struct sched_switch_event, __attribute__((packed))):
//
//	hdr.timestamp_ns   uint64  @ 0
//	hdr.pid            uint32  @ 8
//	hdr.tid            uint32  @ 12
//	hdr.framework_type uint8   @ 16
//	hdr.event_type     uint8   @ 17
//	hdr.event_flags    uint8   @ 18
//	hdr.cpu_id         uint8   @ 19
//	hdr.correlation_id uint32  @ 20
//	hdr.context_data   uint64  @ 24
//	prev_pid           uint32  @ 32
//	next_pid           uint32  @ 36
//	prev_state         uint64  @ 40
//	runqueue_latency   uint64  @ 48
//	prev_comm[16]      bytes   @ 56
func (p *schedulerProbe) decodeEvent(raw []byte) (probes.Event, error) {
	if len(raw) < switchEventSize {
		return probes.Event{}, fmt.Errorf("scheduler event too small: %d bytes (want >= %d)", len(raw), switchEventSize)
	}
	le := binary.LittleEndian
	se := SwitchEvent{
		TimestampNs:       le.Uint64(raw[0:8]),
		EventFlags:        raw[18],
		CPUID:             raw[19],
		PrevPID:           le.Uint32(raw[32:36]),
		NextPID:           le.Uint32(raw[36:40]),
		PrevState:         le.Uint64(raw[40:48]),
		RunqueueLatencyNs: le.Uint64(raw[48:56]),
	}
	return probes.Event{
		ProbeName:   "scheduler",
		TimestampNs: se.TimestampNs,
		PID:         le.Uint32(raw[8:12]),
		Data:        se,
	}, nil
}

// Collectors returns the probe's Prometheus collectors. Registered by
// probes.Registry consumers at startup (Plan 07-04 surface).
func (p *schedulerProbe) Collectors() []prometheus.Collector {
	return p.metrics.AllCollectors()
}
