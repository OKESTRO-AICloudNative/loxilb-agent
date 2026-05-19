//go:build linux

//go:generate go run github.com/cilium/ebpf/cmd/bpf2go -target amd64 thermalTrace ./thermal.bpf.c -- -I../../../gpu-ebpf/headers -I../../../gpu-ebpf/libbpf/src/build/usr/include -I../../../gpu-ebpf/programs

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
// thermal_test.go may override this var to inject a fake reader factory.
var ringbufNewReader = ringbuf.NewReader

// bpfLoadObjects is the package-private factory indirection enabling
// test injection of the BPF-object loader. Production code uses
// loadThermalTraceObjects (bpf2go-generated); tests may override.
var bpfLoadObjects = loadThermalTraceObjects

// linkTracepoint is the package-private factory indirection enabling
// test injection of link.Tracepoint. Production code uses link.Tracepoint;
// tests may override to return a fake kprobeLink.
//
// BUG-THERMAL fix: the thermal probe previously used kprobe/thermal_zone_trip,
// which fails because thermal_zone_trip is implemented as a kernel tracepoint,
// not as a kprobeable function symbol. The tp/thermal/thermal_zone_trip
// tracepoint is the correct attachment point.
var linkTracepoint = func(group, name string, prog *ebpf.Program, opts *link.TracepointOptions) (kprobeLink, error) {
	return link.Tracepoint(group, name, prog, opts)
}

// tracepointGroup and tracepointName identify the thermal_zone_trip tracepoint
// that thermal.bpf.c attaches to.
const tracepointGroup = "thermal"
const tracepointName = "thermal_zone_trip"

// zoneTripEventSize is the wire size of struct thermal_zone_trip_event
// from gpu-ebpf/headers/common_probe_events.h: a 32-byte
// tier1_event_header followed by zone_id(4) + trip_temp(4) +
// current_temp(4) + trip_type(1) + reserved[3] + zone_name[16] = 64
// bytes total (the struct is __attribute__((packed))). decodeEvent
// rejects anything shorter.
const zoneTripEventSize = 64

// Options is the per-probe config. Plan 07-11 ships an empty Options
// struct — operators control activation via opts.Probes.Thermal.Enabled
// (Plan 07-03 surface); per-probe tuning lands in future plans. The
// struct is kept (not dropped) so the New signature is stable for
// future additive fields.
type Options struct{}

// ThermalEvent is the decoded thermal-pressure zone-trip event. It is
// carried as probes.Event.Data so Sink consumers can downcast by
// ProbeName == "thermal" without re-parsing the raw ringbuf bytes.
type ThermalEvent struct {
	TimestampNs uint64
	ZoneID      uint32
	TripTemp    uint32
	CurrentTemp uint32
	TripType    uint8
	ZoneName    string
	CPUID       uint8
	EventFlags  uint8
}

// New constructs a thermal probe. Returns a *thermalProbe that
// satisfies probes.ProbeProvider.
func New(_ Options) probes.ProbeProvider {
	return &thermalProbe{metrics: newThermalMetrics()}
}

// Compile-time assertion that thermalProbe satisfies the contract.
var _ probes.ProbeProvider = (*thermalProbe)(nil)

type thermalProbe struct {
	mu      sync.Mutex
	objs    *thermalTraceObjects
	link    kprobeLink
	ringBuf ringbufReader
	metrics *thermalMetrics

	eventsDropped atomic.Uint64
	parseErrors   atomic.Uint64
}

func (p *thermalProbe) Name() string { return "thermal" }

// Stats returns the probe's in-process drop/parse-error counters. These
// mirror the Prometheus counters (m.metrics.eventsDropped /
// m.metrics.parseErrors) and exist for direct-inspection callers and
// tests that do not scrape /metrics. WR-04 (07-REVIEW.md): adds the
// missing consumer so the atomic fields are no longer write-only.
func (p *thermalProbe) Stats() (eventsDropped, parseErrors uint64) {
	return p.eventsDropped.Load(), p.parseErrors.Load()
}

// LoadProbes loads the BPF object and opens the ringbuf reader.
// Idempotent — a second call after a successful load is a no-op.
// The ctx parameter is mandated by probes.ProbeProvider but is currently unused — BPF object load and kprobe attach are blocking, non-cancellable calls; ctx is reserved for a future cancellable-load implementation (WR-05, 07-REVIEW.md).
func (p *thermalProbe) LoadProbes(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.objs != nil {
		return nil
	}

	objs := &thermalTraceObjects{}
	if err := bpfLoadObjects(objs, nil); err != nil {
		return fmt.Errorf("load thermal BPF objects: %w", err)
	}

	rb, err := ringbufNewReader(objs.ThermalEvents)
	if err != nil {
		_ = objs.Close()
		return fmt.Errorf("open thermal ringbuf: %w", err)
	}

	p.objs = objs
	p.ringBuf = rb
	return nil
}

// AttachProbes attaches the tracepoint program to thermal/thermal_zone_trip.
// Idempotent — safe to call after a previous DetachProbes.
// The ctx parameter is mandated by probes.ProbeProvider but is currently unused — BPF object load and tracepoint attach are blocking, non-cancellable calls; ctx is reserved for a future cancellable-load implementation (WR-05, 07-REVIEW.md).
func (p *thermalProbe) AttachProbes(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.objs == nil {
		return errors.New("thermal probe not loaded")
	}
	if p.link != nil {
		return nil
	}
	tp, err := linkTracepoint(tracepointGroup, tracepointName, p.objs.ThermalZoneTripProbe, nil)
	if err != nil {
		return fmt.Errorf("attach thermal tracepoint %s/%s: %w", tracepointGroup, tracepointName, err)
	}
	p.link = tp
	return nil
}

// DetachProbes detaches the kprobe, closes the ringbuf reader, and
// unloads the BPF objects. Best-effort — all steps run even if an
// earlier one errors.
func (p *thermalProbe) DetachProbes(ctx context.Context) error {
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
func (p *thermalProbe) Start(ctx context.Context, sink probes.Sink) error {
	return p.readEvents(ctx, sink)
}

// readEvents is the canonical push-model ringbuf reader, modelled on
// pkg/aimon/vllm/vllm_marker_monitor.go:660-770 (transient-error
// backoff) and :1171-1177 (non-blocking emit + drop counter).
func (p *thermalProbe) readEvents(ctx context.Context, sink probes.Sink) error {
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
		slog.Warn("thermal probe not started", "reason", "not loaded")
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
			slog.Info("thermal probe stopping", "reason", "ctx done")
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
				return fmt.Errorf("thermal ringbuf reader: %w", err)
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

// decodeEvent decodes a raw thermal_zone_trip_event from the ringbuf
// into a probes.Event. Layout per
// gpu-ebpf/headers/common_probe_events.h (struct
// thermal_zone_trip_event, __attribute__((packed))):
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
//	zone_id            uint32  @ 32
//	trip_temp          uint32  @ 36
//	current_temp       uint32  @ 40
//	trip_type          uint8   @ 44
//	reserved[3]        bytes   @ 45
//	zone_name[16]      bytes   @ 48
func (p *thermalProbe) decodeEvent(raw []byte) (probes.Event, error) {
	if len(raw) < zoneTripEventSize {
		return probes.Event{}, fmt.Errorf("thermal event too small: %d bytes (want >= %d)", len(raw), zoneTripEventSize)
	}
	le := binary.LittleEndian
	te := ThermalEvent{
		TimestampNs: le.Uint64(raw[0:8]),
		EventFlags:  raw[18],
		CPUID:       raw[19],
		ZoneID:      le.Uint32(raw[32:36]),
		TripTemp:    le.Uint32(raw[36:40]),
		CurrentTemp: le.Uint32(raw[40:44]),
		TripType:    raw[44],
		ZoneName:    decodeCString(raw[48:64]),
	}
	return probes.Event{
		ProbeName:   "thermal",
		TimestampNs: te.TimestampNs,
		PID:         le.Uint32(raw[8:12]),
		Data:        te,
	}, nil
}

// decodeCString trims a fixed-width NUL-padded C char array to its Go
// string content (everything before the first NUL byte).
func decodeCString(b []byte) string {
	for i, c := range b {
		if c == 0 {
			return string(b[:i])
		}
	}
	return string(b)
}

// Collectors returns the probe's Prometheus collectors. Registered by
// probes.Registry consumers at startup (Plan 07-04 surface).
func (p *thermalProbe) Collectors() []prometheus.Collector {
	return p.metrics.AllCollectors()
}
