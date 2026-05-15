//go:build linux

//go:generate go run github.com/cilium/ebpf/cmd/bpf2go -target amd64 vllmHello ../../../gpu-ebpf/programs/vllm_hello_trace.bpf.c -- -I../../../gpu-ebpf/programs -I../../../gpu-ebpf/headers -I../../../gpu-ebpf/libbpf/src/build/usr/include

/*
 * vllm_hello_monitor.go: vLLM Hello World Uprobe Monitor
 * Copyright (c) 2024-2026 loxilb-io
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
 *
 * This module loads the vLLM hello trace eBPF program and consumes
 * events from the ring buffer for end-to-end pipeline verification.
 *
 * Reference: docs/VLLM_HELLO_WORLD_QUICKSTART.md
 *
 * F-05 fix (Phase 8 testbed): refactored from a libbpf CGO wrapper to the
 * pure-Go cilium/ebpf API + bpf2go-embedded bytecode. Matches the
 * cuda_uprobe.go pattern (Phase 7 PLUG-05 Plan B) and removes ~230 lines of
 * CGO/libbpf glue. The legacy options.Paths.VLLMHelloBPFPath config key is
 * silently ignored (kept in options.go for backward compat); the BPF spec
 * is now embedded in the agent binary via go:embed via bpf2go.
 */

package nvidia

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/cilium/ebpf"
	"github.com/cilium/ebpf/link"
	"github.com/cilium/ebpf/ringbuf"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/loxilb-io/loxilb-ebpf-agent/options"
)

// VLLMEventTypeHello is the event type discriminator emitted by the
// trace_vllm_hello BPF program (must match VLLM_EVENT_TYPE_HELLO in
// gpu-ebpf/headers/vllm_hello_event.h).
const VLLMEventTypeHello uint32 = 900

// VLLMHelloEvent mirrors the C-side struct emitted by the BPF program. Field
// layout must match gpu-ebpf/headers/vllm_hello_event.h exactly (packed).
type VLLMHelloEvent struct {
	TimestampNs uint64
	EventType   uint32
	Pid         uint32
	Tid         uint32
	Reserved    uint32
	Magic       uint64
	Sequence    uint32
	Padding     uint32
}

// VLLMHelloMonitor monitors vLLM hello marker events.
type VLLMHelloMonitor struct {
	collection  *ebpf.Collection
	uprobeLink  link.Link
	ringBuf     *ringbuf.Reader
	enabled     bool
	initialized bool
	mu          sync.RWMutex
	stopCh      chan struct{}
	wg          sync.WaitGroup

	// Configuration
	libraryPath string // Path to libvllm_markers.so

	// Statistics
	eventsTotal   uint64
	eventsDropped uint64
	lastSequence  uint32
	lastPID       uint32
	lastMagic     uint64
	lastEventTime time.Time

	// Prometheus metrics
	metricsEnabled bool
	eventsCounter  prometheus.Counter
	lastSeqGauge   prometheus.Gauge
	lastPIDGauge   prometheus.Gauge
}

// VLLMHelloMonitorConfig holds configuration for the hello monitor.
//
// BPFObjectPath is retained for backward compat with callers that build the
// config from options.Paths.VLLMHelloBPFPath; it is silently ignored.
type VLLMHelloMonitorConfig struct {
	BPFObjectPath string // DEPRECATED — BPF spec is now embedded via bpf2go (F-05)
	LibraryPath   string // Path to libvllm_markers.so
	EnableMetrics bool
}

// NewVLLMHelloMonitor creates a new vLLM hello trace monitor.
//
// When config is nil, defaults are sourced from
// options.DefaultOptions().Paths.{VLLMHelloBPFPath, MarkerLibPath} so the
// PathsConfig stays the single source of truth (Phase 5 CONF-01 D-04 /
// D-19 backward-compat). VLLMHelloBPFPath is ignored as of F-05.
func NewVLLMHelloMonitor(config *VLLMHelloMonitorConfig) (*VLLMHelloMonitor, error) {
	if config == nil {
		defaults := options.DefaultOptions()
		config = &VLLMHelloMonitorConfig{
			BPFObjectPath: defaults.Paths.VLLMHelloBPFPath, // ignored
			LibraryPath:   defaults.Paths.MarkerLibPath,
			EnableMetrics: true,
		}
	}

	monitor := &VLLMHelloMonitor{
		stopCh:         make(chan struct{}),
		metricsEnabled: config.EnableMetrics,
		libraryPath:    config.LibraryPath,
	}

	if monitor.metricsEnabled {
		monitor.initMetrics()
	}

	return monitor, nil
}

// initMetrics initializes Prometheus metrics.
func (m *VLLMHelloMonitor) initMetrics() {
	m.eventsCounter = prometheus.NewCounter(
		prometheus.CounterOpts{
			Namespace: "loxilb_agent",
			Subsystem: "vllm",
			Name:      "hello_events_total",
			Help:      "Total number of hello marker events received",
		},
	)

	m.lastSeqGauge = prometheus.NewGauge(
		prometheus.GaugeOpts{
			Namespace: "loxilb_agent",
			Subsystem: "vllm",
			Name:      "hello_last_sequence",
			Help:      "Sequence number of the last hello event",
		},
	)

	m.lastPIDGauge = prometheus.NewGauge(
		prometheus.GaugeOpts{
			Namespace: "loxilb_agent",
			Subsystem: "vllm",
			Name:      "hello_last_pid",
			Help:      "PID of the last hello event",
		},
	)

	prometheus.MustRegister(m.eventsCounter)
	prometheus.MustRegister(m.lastSeqGauge)
	prometheus.MustRegister(m.lastPIDGauge)
}

// Start initializes and starts the hello trace monitor.
func (m *VLLMHelloMonitor) Start(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.initialized {
		return fmt.Errorf("hello monitor already started")
	}

	slog.Info("starting vllm hello trace monitor",
		"source", "embedded (bpf2go)",
		"library_path", m.libraryPath)

	// 1) Load embedded BPF spec via bpf2go-generated loader.
	spec, err := loadVllmHello()
	if err != nil {
		return fmt.Errorf("failed to load embedded BPF spec: %w", err)
	}

	coll, err := ebpf.NewCollection(spec)
	if err != nil {
		return fmt.Errorf("failed to create BPF collection: %w", err)
	}

	// 2) Resolve the trace_vllm_hello program by section name.
	prog := coll.Programs["trace_vllm_hello"]
	if prog == nil {
		coll.Close()
		return fmt.Errorf("program 'trace_vllm_hello' not found in BPF collection")
	}

	// 3) Attach uprobe to vllm_mark_hello inside libvllm_markers.so.
	//    pid=-1 (default) attaches system-wide so any process that loads the
	//    marker library hits the probe.
	ex, err := link.OpenExecutable(m.libraryPath)
	if err != nil {
		coll.Close()
		return fmt.Errorf("failed to open marker library %s: %w", m.libraryPath, err)
	}

	ul, err := ex.Uprobe("vllm_mark_hello", prog, nil)
	if err != nil {
		coll.Close()
		return fmt.Errorf("failed to attach uprobe vllm_mark_hello in %s: %w",
			m.libraryPath, err)
	}
	slog.Info("uprobe attached", "function", "vllm_mark_hello")

	// 4) Open ring buffer reader for the vllm_hello_events map.
	rb, err := ringbuf.NewReader(coll.Maps["vllm_hello_events"])
	if err != nil {
		ul.Close()
		coll.Close()
		return fmt.Errorf("failed to open ring buffer: %w", err)
	}

	m.collection = coll
	m.uprobeLink = ul
	m.ringBuf = rb
	m.initialized = true
	m.enabled = true

	// 5) Start event processing loop.
	m.wg.Add(1)
	go m.pollLoop(ctx)

	slog.Info("vllm hello monitor initialized and ready to receive events")
	slog.Info("to test, run a Python process that dlopens libvllm_markers.so and calls vllm_mark_hello() (e.g. the Option B markers overlay)")

	return nil
}

// pollLoop continuously reads events from the ring buffer.
func (m *VLLMHelloMonitor) pollLoop(ctx context.Context) {
	defer m.wg.Done()
	slog.Info("event polling loop started")

	eventSize := int(unsafe.Sizeof(VLLMHelloEvent{}))

	for {
		// Honour explicit stop signals first so a Close on the ringbuf doesn't
		// race a pending Read.
		select {
		case <-m.stopCh:
			slog.Info("polling loop stopped via stopCh")
			return
		case <-ctx.Done():
			slog.Info("context cancelled, stopping polling")
			return
		default:
		}

		record, err := m.ringBuf.Read()
		if err != nil {
			if errors.Is(err, ringbuf.ErrClosed) {
				slog.Info("ring buffer closed, exiting poll loop")
				return
			}
			slog.Error("ring buffer read error", "error", err)
			continue
		}

		if len(record.RawSample) < eventSize {
			atomic.AddUint64(&m.eventsDropped, 1)
			slog.Warn("ring buffer record too small",
				"got", len(record.RawSample), "want", eventSize)
			continue
		}

		var event VLLMHelloEvent
		if err := binary.Read(bytes.NewReader(record.RawSample),
			binary.LittleEndian, &event); err != nil {
			atomic.AddUint64(&m.eventsDropped, 1)
			slog.Warn("failed to decode hello event", "error", err)
			continue
		}

		m.handleEvent(&event)
	}
}

// handleEvent processes a single hello event.
func (m *VLLMHelloMonitor) handleEvent(event *VLLMHelloEvent) {
	if event.EventType != VLLMEventTypeHello {
		atomic.AddUint64(&m.eventsDropped, 1)
		slog.Warn("unexpected event type", "got", event.EventType, "want", VLLMEventTypeHello)
		return
	}

	atomic.AddUint64(&m.eventsTotal, 1)

	m.mu.Lock()
	m.lastSequence = event.Sequence
	m.lastPID = event.Pid
	m.lastMagic = event.Magic
	m.lastEventTime = time.Now()
	m.mu.Unlock()

	if m.metricsEnabled {
		m.eventsCounter.Inc()
		m.lastSeqGauge.Set(float64(event.Sequence))
		m.lastPIDGauge.Set(float64(event.Pid))
	}

	slog.Debug("vllm hello event",
		"magic", fmt.Sprintf("0x%x", event.Magic),
		"sequence", event.Sequence,
		"pid", event.Pid,
		"tid", event.Tid,
		"timestamp_ns", event.TimestampNs)
}

// Stop stops the hello trace monitor.
//
// Shutdown order: close the ringbuf reader first (so Read() unblocks with
// ringbuf.ErrClosed and the poll goroutine exits), then wait for the
// goroutine with a 2s safety timeout, then tear down uprobe link and
// collection. This sequence mirrors cuda_uprobe.go and avoids the
// goroutine-leak class that F-01 (CUDA uprobe Stop hang) is tracking.
func (m *VLLMHelloMonitor) Stop() error {
	m.mu.Lock()
	if !m.initialized {
		m.mu.Unlock()
		return nil
	}

	slog.Info("stopping hello trace monitor")

	// Signal stopCh first so the poll-loop's pre-Read select catches it.
	select {
	case <-m.stopCh:
		// Already closed
	default:
		close(m.stopCh)
	}

	m.enabled = false
	m.initialized = false

	// Snapshot resources under lock, then release lock before potentially
	// blocking on goroutine wait.
	rb := m.ringBuf
	ul := m.uprobeLink
	coll := m.collection
	m.ringBuf = nil
	m.uprobeLink = nil
	m.collection = nil
	m.mu.Unlock()

	// Close the ringbuf reader to unblock any in-flight Read() call.
	if rb != nil {
		_ = rb.Close()
	}

	// Wait for goroutine with a 2s safety bound.
	done := make(chan struct{})
	go func() {
		m.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		slog.Info("polling loop stopped gracefully")
	case <-time.After(2 * time.Second):
		slog.Warn("polling loop stop timed out (goroutine still running)")
	}

	if ul != nil {
		_ = ul.Close()
	}
	if coll != nil {
		coll.Close()
	}

	slog.Info("hello trace monitor stopped", "events_total", atomic.LoadUint64(&m.eventsTotal))

	return nil
}

// GetStatistics returns current statistics.
func (m *VLLMHelloMonitor) GetStatistics() map[string]interface{} {
	m.mu.RLock()
	defer m.mu.RUnlock()

	return map[string]interface{}{
		"enabled":        m.enabled,
		"events_total":   atomic.LoadUint64(&m.eventsTotal),
		"events_dropped": atomic.LoadUint64(&m.eventsDropped),
		"last_sequence":  m.lastSequence,
		"last_pid":       m.lastPID,
		"last_magic":     fmt.Sprintf("0x%x", m.lastMagic),
		"last_event":     m.lastEventTime.Format(time.RFC3339),
	}
}

// IsEnabled returns whether the monitor is enabled.
func (m *VLLMHelloMonitor) IsEnabled() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.enabled
}
