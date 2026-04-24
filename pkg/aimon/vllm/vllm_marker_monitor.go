//go:build linux
// +build linux

/*
 * vllm_marker_monitor.go: vLLM Marker Uprobe Event Monitor
 * Copyright (c) 2024-2026 LoxiLB Authors
 *
 * SPDX-License-Identifier: Apache-2.0
 *
 * This module implements the FrameworkMonitor interface for vLLM,
 * reading uprobe events from the marker library via ring buffer.
 *
 * Provides CPU-side visibility into vLLM inference lifecycle via marker-library
 * uprobes, with phase (prefill/decode) inferred from marker call sequences.
 *
 * Reference: docs/VLLM_PRODUCTION_INSTRUMENTATION_PLAN.md
 */

package vllm

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/cilium/ebpf"
	"github.com/cilium/ebpf/link"
	"github.com/cilium/ebpf/ringbuf"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/aimon/common"
)

// Event type constants matching ai_framework_common.bpf.h
const (
	AIEventRequestArrive   = 1
	AIEventRequestComplete = 2
	AIEventRequestPreempt  = 3
	AIEventRequestError    = 4
	AIEventBatchStart      = 10
	AIEventBatchEnd        = 11
	AIEventScheduleStart   = 12
	AIEventScheduleEnd     = 13
	AIEventInferenceStart  = 20
	AIEventInferenceEnd    = 21
	AIEventPrefillStart    = 22
	AIEventPrefillEnd      = 23
	AIEventDecodeStart     = 24
	AIEventDecodeEnd       = 25
	AIEventForwardStart    = 26
	AIEventForwardEnd      = 27
	AIEventAttentionStart  = 28
	AIEventAttentionEnd    = 29
	AIEventKVCacheAlloc    = 30
	AIEventKVCacheFree     = 31
	AIEventKVCacheHit      = 32
	AIEventSampleStart     = 40
	AIEventSampleEnd       = 41
	AIEventDraftStart      = 45
	AIEventDraftEnd        = 46
	AIEventHello           = 50
)

// Framework type constant
const AIFrameworkVLLM = 1

// aiEventHeaderSize is derived from the Go struct at compile time — no magic number.
// Cross-check with C: make check-sizes confirms sizeof(struct ai_event_header).
const aiEventHeaderSize = int(unsafe.Sizeof(EventHeader{}))

// outEventChSize is the buffer size for the cross-layer event publication channel.
// Large enough to absorb bursts without blocking processEvents.
const outEventChSize = 1000

// EventHeader matches struct ai_event_header from BPF
type EventHeader struct {
	TimestampNs   uint64
	PID           uint32
	TID           uint32
	FrameworkType uint8
	EventType     uint8
	EventFlags    uint8
	Reserved      uint8
	Padding       uint32
}

// ringBufReader abstracts ringbuf.Reader for testability.
type ringBufReader interface {
	Read() (ringbuf.Record, error)
	Close() error
}

// VLLMMarkerMonitor implements the FrameworkMonitor interface for vLLM
type VLLMMarkerMonitor struct {
	mu sync.RWMutex

	// Configuration
	markerLibPath string
	bpfObjPath    string

	// eBPF resources
	collection *ebpf.Collection
	ringBuf    ringBufReader
	links      map[int][]link.Link

	// State
	initialized bool
	running     bool
	stopCh      chan struct{}
	wg          sync.WaitGroup

	// Event processing
	eventCh         chan *common.AIFrameworkEvent
	correlator      *common.EventCorrelator
	cleanupInterval time.Duration

	// Cross-layer event publication channel.
	// Populated in ProcessEvent for every processed event.
	// Subscribers (CrossLayerCorrelator) receive via EventCh().
	outEventCh       chan common.AIFrameworkEvent
	outEventsDropped uint64

	// Error recovery
	maxReconnectAttempts int
	ringbufReconnects    uint64
	ringBufFactory       func(*ebpf.Map) (ringBufReader, error)
	readBackoffs         []time.Duration

	// Metrics
	metrics        *common.VLLMMetrics
	selfMetrics    *common.AgentSelfMetrics
	instance       string
	deviceID       string
	eventsReceived uint64
	eventsDropped  uint64
	parseErrors    uint64

	// BPF-side drop tracking (US-402)
	lastBPFDropCount uint64 // snapshot from last periodicCleanup tick
	bpfDropsTotal    uint64 // cumulative delta emitted

	// Correlator eviction tracking (US-403)
	lastTimedOut uint64 // snapshot for CorrelatorEvictions delta

	// Per-process tracking
	attachedPIDs map[int]struct{}
}

// VLLMMarkerMonitorConfig holds configuration for the monitor
type VLLMMarkerMonitorConfig struct {
	MarkerLibPath        string        // Path to libvllm_markers.so
	BPFObjPath           string        // Path to compiled BPF object
	EventChanSize        int           // Event channel buffer size
	CleanupInterval      time.Duration // Stale request cleanup interval (default: 60s)
	MaxReconnectAttempts int           // Max retries before ring buffer reconnect (default: 3)
}

// NewVLLMMarkerMonitor creates a new vLLM marker monitor
func NewVLLMMarkerMonitor(cfg *VLLMMarkerMonitorConfig) *VLLMMarkerMonitor {
	markerLibPath := "/usr/local/lib/libvllm_markers.so"
	bpfObjPath := "/etc/loxilb/ebpf/vllm_marker_uprobe.bpf.o"
	eventChanSize := 10000
	cleanupInterval := 60 * time.Second
	maxReconnectAttempts := 3

	if cfg != nil {
		if cfg.MarkerLibPath != "" {
			markerLibPath = cfg.MarkerLibPath
		}
		if cfg.BPFObjPath != "" {
			bpfObjPath = cfg.BPFObjPath
		}
		if cfg.EventChanSize > 0 {
			eventChanSize = cfg.EventChanSize
		}
		if cfg.CleanupInterval > 0 {
			cleanupInterval = cfg.CleanupInterval
		}
		if cfg.MaxReconnectAttempts > 0 {
			maxReconnectAttempts = cfg.MaxReconnectAttempts
		}
	}

	return &VLLMMarkerMonitor{
		markerLibPath:        markerLibPath,
		bpfObjPath:           bpfObjPath,
		eventCh:              make(chan *common.AIFrameworkEvent, eventChanSize),
		correlator:           common.NewEventCorrelator(5*time.Minute, 10000),
		cleanupInterval:      cleanupInterval,
		maxReconnectAttempts: maxReconnectAttempts,
		ringBufFactory: func(m *ebpf.Map) (ringBufReader, error) {
			return ringbuf.NewReader(m)
		},
		readBackoffs: []time.Duration{50 * time.Millisecond, 500 * time.Millisecond, 5 * time.Second},
		outEventCh:   make(chan common.AIFrameworkEvent, outEventChSize),
		links:        make(map[int][]link.Link),
		attachedPIDs: make(map[int]struct{}),
		instance:     "localhost",
		deviceID:     "0",
	}
}

// GetFrameworkName returns the framework name
func (m *VLLMMarkerMonitor) GetFrameworkName() string {
	return "vllm"
}

// EventCh returns a read-only channel of framework events for cross-layer
// correlation. The wiring code passes this to crossCorrelator.SetVLLMEventChannel().
func (m *VLLMMarkerMonitor) EventCh() <-chan common.AIFrameworkEvent {
	return m.outEventCh
}

// SetInstanceID sets the instance identifier for this monitor
func (m *VLLMMarkerMonitor) SetInstanceID(instanceID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.instance = instanceID
}

// Initialize prepares the monitor for operation
func (m *VLLMMarkerMonitor) Initialize(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.initialized {
		return nil
	}

	// Initialize metrics
	m.metrics = common.NewVLLMMetrics()
	m.selfMetrics = common.NewAgentSelfMetrics()

	// Initialize all metrics with default values so they appear in Prometheus
	// even before any events are received
	labelValues := []string{m.instance, m.deviceID}

	// Request metrics (3 labels: instance, device_id, status)
	m.metrics.RequestsTotal.WithLabelValues(m.instance, m.deviceID, "success").Add(0)
	m.metrics.RequestsTotal.WithLabelValues(m.instance, m.deviceID, "failed").Add(0)
	m.metrics.RequestsActive.WithLabelValues(labelValues...).Set(0)

	// Error metrics (3 labels: instance, device_id, type)
	m.metrics.ErrorsTotal.WithLabelValues(m.instance, m.deviceID, "request_failed").Add(0)

	// Schedule metrics (2 labels: instance, device_id)
	m.metrics.SchedulePreemptions.WithLabelValues(labelValues...).Add(0)
	m.metrics.ScheduleRunning.WithLabelValues(labelValues...).Set(0)
	m.metrics.ScheduleWaiting.WithLabelValues(labelValues...).Set(0)
	m.metrics.ScheduleBatchSize.WithLabelValues(labelValues...).Set(0)
	// Initialize histogram so it appears in metrics even before first observation
	m.metrics.ScheduleDuration.WithLabelValues(labelValues...)

	// ScheduleTokens has 3 labels: instance, device_id, type
	for _, tokenType := range []string{"prompt", "generation"} {
		m.metrics.ScheduleTokens.WithLabelValues(m.instance, m.deviceID, tokenType).Set(0)
	}

	// Prefill metrics (2 labels: instance, device_id)
	m.metrics.PrefillRequests.WithLabelValues(labelValues...).Add(0)
	m.metrics.PrefillTokens.WithLabelValues(labelValues...).Add(0)
	// Initialize histogram so it appears in metrics even before first observation
	m.metrics.PrefillDuration.WithLabelValues(labelValues...)

	// Decode metrics (2 labels: instance, device_id)
	m.metrics.DecodeIterations.WithLabelValues(labelValues...).Add(0)
	m.metrics.DecodeTokensPerSec.WithLabelValues(labelValues...).Set(0)
	// Initialize histogram so it appears in metrics even before first observation
	m.metrics.DecodeDuration.WithLabelValues(labelValues...)

	// Forward metrics (2 labels: instance, device_id)
	m.metrics.ForwardBatchSize.WithLabelValues(labelValues...).Set(0)
	// Initialize histogram so it appears in metrics even before first observation
	m.metrics.ForwardDuration.WithLabelValues(labelValues...)

	// Sample metrics (2 labels: instance, device_id)
	m.metrics.SampleTokens.WithLabelValues(labelValues...).Add(0)
	// Initialize histogram so it appears in metrics even before first observation
	m.metrics.SampleDuration.WithLabelValues(labelValues...)

	// KV Cache metrics
	// KVCacheBlocks has 3 labels: instance, device_id, state
	// Only track 'allocated' - we don't know total capacity to track 'free'
	m.metrics.KVCacheBlocks.WithLabelValues(m.instance, m.deviceID, "allocated").Set(0)
	// KVCacheBytes and KVCacheHitRatio have 2 labels: instance, device_id
	m.metrics.KVCacheBytes.WithLabelValues(labelValues...).Set(0)
	m.metrics.KVCacheHitRatio.WithLabelValues(labelValues...).Set(0)

	m.initialized = true
	log.Printf("[vllm-marker-monitor] Initialized (lib=%s)", m.markerLibPath)
	return nil
}

// LoadEBPFPrograms loads the BPF programs
func (m *VLLMMarkerMonitor) LoadEBPFPrograms(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if !m.initialized {
		return fmt.Errorf("monitor not initialized")
	}

	// Load the BPF object file
	spec, err := ebpf.LoadCollectionSpec(m.bpfObjPath)
	if err != nil {
		return fmt.Errorf("failed to load BPF spec: %w", err)
	}

	coll, err := ebpf.NewCollection(spec)
	if err != nil {
		return fmt.Errorf("failed to create BPF collection: %w", err)
	}
	m.collection = coll

	// Open ring buffer reader
	rb, err := ringbuf.NewReader(coll.Maps["vllm_marker_events"])
	if err != nil {
		coll.Close()
		return fmt.Errorf("failed to open ring buffer: %w", err)
	}
	m.ringBuf = rb

	log.Printf("[vllm-marker-monitor] BPF programs loaded from %s", m.bpfObjPath)
	return nil
}

// AttachProbes attaches uprobes to a specific process
func (m *VLLMMarkerMonitor) AttachProbes(ctx context.Context, pid int) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.collection == nil {
		return fmt.Errorf("BPF programs not loaded")
	}

	if _, exists := m.attachedPIDs[pid]; exists {
		return nil // Already attached
	}

	// Define uprobe attachment targets
	probeTargets := []struct {
		funcName string
		progName string
	}{
		{"vllm_mark_hello", "uprobe_hello"},
		{"vllm_mark_request_arrive", "uprobe_request_arrive"},
		{"vllm_mark_request_complete", "uprobe_request_complete"},
		{"vllm_mark_request_preempt", "uprobe_request_preempt"},
		{"vllm_mark_schedule_start", "uprobe_schedule_start"},
		{"vllm_mark_schedule_end", "uprobe_schedule_end"},
		{"vllm_mark_prefill_start", "uprobe_prefill_start"},
		{"vllm_mark_prefill_end", "uprobe_prefill_end"},
		{"vllm_mark_decode_start", "uprobe_decode_start"},
		{"vllm_mark_decode_end", "uprobe_decode_end"},
		{"vllm_mark_forward_start", "uprobe_forward_start"},
		{"vllm_mark_forward_end", "uprobe_forward_end"},
		{"vllm_mark_sample_start", "uprobe_sample_start"},
		{"vllm_mark_sample_end", "uprobe_sample_end"},
		{"vllm_mark_attention_start", "uprobe_attention_start"},
		{"vllm_mark_attention_end", "uprobe_attention_end"},
		{"vllm_mark_kv_cache_alloc", "uprobe_kv_cache_alloc"},
		{"vllm_mark_kv_cache_free", "uprobe_kv_cache_free"},
		{"vllm_mark_kv_cache_hit", "uprobe_kv_cache_hit"},
		{"vllm_mark_draft_start", "uprobe_draft_start"},
		{"vllm_mark_draft_end", "uprobe_draft_end"},
	}

	// Attach uprobes
	ex, err := link.OpenExecutable(m.markerLibPath)
	if err != nil {
		return fmt.Errorf("failed to open executable %s: %w", m.markerLibPath, err)
	}

	var pidLinks []link.Link
	for _, target := range probeTargets {
		prog := m.collection.Programs[target.progName]
		if prog == nil {
			log.Printf("[vllm-marker-monitor] Warning: program %s not found", target.progName)
			continue
		}

		l, err := ex.Uprobe(target.funcName, prog, &link.UprobeOptions{
			PID: pid,
		})
		if err != nil {
			log.Printf("[vllm-marker-monitor] Warning: failed to attach uprobe %s: %v", target.funcName, err)
			if m.selfMetrics != nil {
				m.selfMetrics.UprobeAttachErrors.WithLabelValues(m.instance, target.funcName).Inc()
			}
			continue
		}
		pidLinks = append(pidLinks, l)
	}

	m.links[pid] = pidLinks
	m.attachedPIDs[pid] = struct{}{}
	log.Printf("[vllm-marker-monitor] Attached %d uprobes to PID %d", len(pidLinks), pid)
	return nil
}

// DetachProbes detaches uprobes from a specific process
func (m *VLLMMarkerMonitor) DetachProbes(ctx context.Context, pid int) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.attachedPIDs[pid]; !exists {
		return nil // Not attached
	}

	// Close only links belonging to this PID
	if pidLinks, ok := m.links[pid]; ok {
		for _, l := range pidLinks {
			l.Close()
		}
		delete(m.links, pid)
	}
	delete(m.attachedPIDs, pid)

	log.Printf("[vllm-marker-monitor] Detached uprobes from PID %d", pid)
	return nil
}

// discoverAndAttachProcesses finds Python processes using the marker library and attaches uprobes
func (m *VLLMMarkerMonitor) discoverAndAttachProcesses(ctx context.Context) error {
	// Find all Python processes
	procDir := "/proc"
	entries, err := os.ReadDir(procDir)
	if err != nil {
		return fmt.Errorf("failed to read /proc: %w", err)
	}

	attached := 0
	newlyAttached := 0
	for _, entry := range entries {
		// Skip non-numeric directories (PIDs)
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}

		// Check if already attached (must check BEFORE calling AttachProbes)
		m.mu.RLock()
		_, alreadyAttached := m.attachedPIDs[pid]
		m.mu.RUnlock()

		if alreadyAttached {
			attached++
			continue // Skip already-attached processes
		}

		// Check if this process has loaded the marker library
		mapsPath := filepath.Join(procDir, entry.Name(), "maps")
		mapsData, err := os.ReadFile(mapsPath)
		if err != nil {
			continue
		}

		// Look for libvllm_markers.so in the process memory maps
		maps := string(mapsData)
		if strings.Contains(maps, "libvllm_markers.so") {
			// Extract the actual library path from maps
			actualLibPath := m.extractLibraryPath(maps)
			if actualLibPath != "" && actualLibPath != m.markerLibPath {
				log.Printf("[vllm-marker-monitor] ⚠️  Process PID=%d loaded library from: %s", pid, actualLibPath)
				log.Printf("[vllm-marker-monitor] ⚠️  Agent configured for: %s", m.markerLibPath)
				log.Printf("[vllm-marker-monitor] 🔄 Updating library path to match running process")
				m.markerLibPath = actualLibPath
			}

			// Check cmdline to see if it's a Python process
			cmdlinePath := filepath.Join(procDir, entry.Name(), "cmdline")
			cmdline, err := os.ReadFile(cmdlinePath)
			if err != nil {
				continue
			}

			// Check if it's Python-related (python, python3, or vllm/VLLM process)
			cmdStr := strings.ToLower(string(cmdline))
			if strings.Contains(cmdStr, "python") || strings.Contains(cmdStr, "vllm") {
				log.Printf("[vllm-marker-monitor] 🔍 Found NEW vLLM process: PID=%d", pid)

				// Attach uprobes to this process
				if err := m.AttachProbes(ctx, pid); err != nil {
					log.Printf("[vllm-marker-monitor] ⚠️  Failed to attach to PID %d: %v", pid, err)
				} else {
					log.Printf("[vllm-marker-monitor] ✅ Successfully attached to PID %d", pid)
					attached++
					newlyAttached++
				}
			}
		}
	}

	if attached == 0 {
		log.Printf("[vllm-marker-monitor] ⚠️  No vLLM processes found with libvllm_markers.so loaded")
		log.Printf("[vllm-marker-monitor] Make sure vLLM is running and has imported the markers module")
		log.Printf("[vllm-marker-monitor] Check: lsof | grep libvllm_markers.so")
	} else if newlyAttached > 0 {
		log.Printf("[vllm-marker-monitor] ✅ Attached to %d vLLM process(es) (%d newly attached)", attached, newlyAttached)
	}
	// Don't log if just re-discovering already-attached processes

	return nil
}

// extractLibraryPath extracts the full path to libvllm_markers.so from /proc/PID/maps
func (m *VLLMMarkerMonitor) extractLibraryPath(maps string) string {
	// Parse maps file to find the library path
	// Format: address-range perms offset dev inode pathname
	// Example: 7e0943e06000-7e0943e07000 r--p 00000000 103:02 2134429 /path/to/libvllm_markers.so

	lines := strings.Split(maps, "\n")
	for _, line := range lines {
		if strings.Contains(line, "libvllm_markers.so") {
			// Extract the pathname (last field)
			fields := strings.Fields(line)
			if len(fields) >= 6 {
				return fields[5]
			}
		}
	}
	return ""
}

// periodicProcessDiscovery periodically checks for new vLLM processes
func (m *VLLMMarkerMonitor) periodicProcessDiscovery(ctx context.Context) {
	defer m.wg.Done()
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-m.stopCh:
			return
		case <-ticker.C:
			// Discover and attach to any new processes
			m.discoverAndAttachProcesses(ctx)
		}
	}
}

// periodicCleanup periodically evicts stale requests from the correlator
// and reads BPF-side drop counters (US-402).
func (m *VLLMMarkerMonitor) periodicCleanup(ctx context.Context) {
	defer m.wg.Done()
	ticker := time.NewTicker(m.cleanupInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-m.stopCh:
			return
		case <-ticker.C:
			removed := m.correlator.CleanupStale()
			if removed > 0 {
				log.Printf("[vllm-marker-monitor] Cleaned up %d stale requests", removed)
			}

			// Read BPF-side drop counter and emit delta (US-402)
			currentDrops := m.readBPFDropCounter()
			lastSnapshot := atomic.LoadUint64(&m.lastBPFDropCount)
			if currentDrops > lastSnapshot {
				delta := currentDrops - lastSnapshot
				atomic.AddUint64(&m.bpfDropsTotal, delta)
				if m.selfMetrics != nil {
					m.selfMetrics.RingbufBPFDropsTotal.WithLabelValues(m.instance, "vllm").Add(float64(delta))
				}
				log.Printf("[vllm-marker-monitor] BPF ring buffer drops: +%d (total=%d)",
					delta, atomic.LoadUint64(&m.bpfDropsTotal))
			}
			atomic.StoreUint64(&m.lastBPFDropCount, currentDrops)

			// Update agent self-health gauges and counters (US-403)
			if m.selfMetrics != nil {
				m.mu.RLock()
				pidCount := len(m.attachedPIDs)
				m.mu.RUnlock()
				m.selfMetrics.ActivePIDs.WithLabelValues(m.instance, "vllm").Set(float64(pidCount))
				m.selfMetrics.ActiveRequests.WithLabelValues(m.instance, "vllm").Set(float64(m.correlator.GetActiveRequests()))

				// Compute correlator eviction delta from timedOut counter
				_, _, _, timedOut, _ := m.correlator.GetStatistics()
				lastTO := atomic.LoadUint64(&m.lastTimedOut)
				if timedOut > lastTO {
					m.selfMetrics.CorrelatorEvictions.WithLabelValues(m.instance, "vllm").Add(float64(timedOut - lastTO))
				}
				atomic.StoreUint64(&m.lastTimedOut, timedOut)
			}
		}
	}
}

// Start begins event processing
func (m *VLLMMarkerMonitor) Start(ctx context.Context) error {
	m.mu.Lock()
	if m.running {
		m.mu.Unlock()
		return nil
	}
	m.mu.Unlock()

	// Initialize if not already done
	if !m.initialized {
		if err := m.Initialize(ctx); err != nil {
			return fmt.Errorf("failed to initialize: %w", err)
		}
	}

	// Load eBPF programs if not already loaded
	if m.collection == nil {
		if err := m.LoadEBPFPrograms(ctx); err != nil {
			return fmt.Errorf("failed to load eBPF programs: %w", err)
		}
	}

	m.mu.Lock()
	m.stopCh = make(chan struct{})
	m.running = true
	m.mu.Unlock()

	// Discover and attach to existing Python processes loading the marker library
	if err := m.discoverAndAttachProcesses(ctx); err != nil {
		log.Printf("[vllm-marker-monitor] Warning: Failed to discover processes: %v", err)
		log.Printf("[vllm-marker-monitor] You can manually attach to a vLLM process using AttachProbes(pid)")
	}

	// Launch background goroutines with WaitGroup tracking for graceful shutdown
	m.wg.Add(4)

	go m.readEvents(ctx)
	go m.processEvents(ctx)
	go m.periodicProcessDiscovery(ctx)
	go m.periodicCleanup(ctx)

	log.Printf("[vllm-marker-monitor] Started event processing")
	return nil
}

// readEvents reads events from the ring buffer with error classification
// and automatic reconnect. Transient errors (io.EOF or repeated errors within
// 1 second) trigger a backoff sequence. After maxReconnectAttempts consecutive
// transient failures, reconnectRingBuffer is called to recreate the reader
// without reloading the eBPF programs.
func (m *VLLMMarkerMonitor) readEvents(ctx context.Context) {
	defer m.wg.Done()

	log.Printf("[vllm-marker-monitor] Ring buffer reader started")

	readCount := uint64(0)
	consecutiveErrors := 0
	var lastErrorTime time.Time

	for {
		select {
		case <-ctx.Done():
			log.Printf("[vllm-marker-monitor] Ring buffer reader stopping (ctx done)")
			return
		case <-m.stopCh:
			log.Printf("[vllm-marker-monitor] Ring buffer reader stopping (stopCh)")
			return
		default:
		}

		record, err := m.ringBuf.Read()
		readCount++

		if readCount%10000 == 0 {
			log.Printf("[vllm-marker-monitor] Heartbeat: %d events received, %d parse errors, %d dropped, %d reconnects",
				atomic.LoadUint64(&m.eventsReceived), atomic.LoadUint64(&m.parseErrors),
				atomic.LoadUint64(&m.eventsDropped), atomic.LoadUint64(&m.ringbufReconnects))
		}

		if err != nil {
			if err == ringbuf.ErrClosed {
				log.Printf("[vllm-marker-monitor] Ring buffer closed")
				return
			}

			atomic.AddUint64(&m.parseErrors, 1)
			if m.selfMetrics != nil {
				m.selfMetrics.ParseErrorsTotal.WithLabelValues(m.instance, "vllm").Inc()
			}

			// Error classification: io.EOF or repeated errors within 1s are transient.
			now := time.Now()
			isTransient := errors.Is(err, io.EOF) ||
				(!lastErrorTime.IsZero() && now.Sub(lastErrorTime) < time.Second)
			lastErrorTime = now

			if isTransient {
				consecutiveErrors++
				if consecutiveErrors <= m.maxReconnectAttempts {
					backoffIdx := consecutiveErrors - 1
					if backoffIdx >= len(m.readBackoffs) {
						backoffIdx = len(m.readBackoffs) - 1
					}
					log.Printf("[vllm-marker-monitor] Transient read error (attempt %d/%d), backing off %v: %v",
						consecutiveErrors, m.maxReconnectAttempts, m.readBackoffs[backoffIdx], err)
					select {
					case <-time.After(m.readBackoffs[backoffIdx]):
					case <-m.stopCh:
						return
					case <-ctx.Done():
						return
					}
					continue
				}

				// Exceeded maxReconnectAttempts — attempt ring buffer reconnect
				log.Printf("[vllm-marker-monitor] Max retry attempts (%d) exceeded, attempting ring buffer reconnect",
					m.maxReconnectAttempts)
				if !m.reconnectRingBuffer(ctx, 0) {
					log.Printf("[vllm-marker-monitor] FATAL: ring buffer reconnect failed, readEvents exiting")
					return
				}
				atomic.AddUint64(&m.ringbufReconnects, 1)
				if m.selfMetrics != nil {
					m.selfMetrics.RingbufReconnectsTotal.WithLabelValues(m.instance).Inc()
				}
				consecutiveErrors = 0
				lastErrorTime = time.Time{}
				continue
			}

			// Non-transient, non-repeated error — log and continue.
			// Reset backoff counter but record time for repeat detection.
			consecutiveErrors = 0
			log.Printf("[vllm-marker-monitor] Ring buffer read error: %v", err)
			continue
		}

		// Successful read — reset error tracking
		consecutiveErrors = 0
		lastErrorTime = time.Time{}

		// Track every successful ring buffer read (US-403)
		if m.selfMetrics != nil {
			m.selfMetrics.EventsReceivedTotal.WithLabelValues(m.instance, "vllm").Inc()
			m.selfMetrics.LastEventTimestamp.WithLabelValues(m.instance, "vllm").Set(float64(time.Now().UnixNano()))
		}

		event, err := m.parseEvent(record.RawSample)
		if err != nil {
			atomic.AddUint64(&m.parseErrors, 1)
			if m.selfMetrics != nil {
				m.selfMetrics.ParseErrorsTotal.WithLabelValues(m.instance, "vllm").Inc()
			}
			log.Printf("[vllm-marker-monitor] Parse error: %v", err)
			continue
		}

		atomic.AddUint64(&m.eventsReceived, 1)

		select {
		case m.eventCh <- event:
		default:
			atomic.AddUint64(&m.eventsDropped, 1)
			if m.selfMetrics != nil {
				m.selfMetrics.EventsDroppedTotal.WithLabelValues(m.instance, "vllm").Inc()
			}
		}
	}
}

// reconnectRingBuffer closes the current ring buffer reader and recreates it
// from the existing BPF map without reloading the eBPF ELF object. This
// preserves all BPF maps (agent_stats, PID tracking) that would be destroyed
// by a full eBPF reload. Returns true on success, false if the BPF map handle
// is gone (correct signal for pod restart via Kubernetes/systemd).
func (m *VLLMMarkerMonitor) reconnectRingBuffer(ctx context.Context, cooldown time.Duration) bool {
	if cooldown > 0 {
		select {
		case <-time.After(cooldown):
		case <-m.stopCh:
			return false
		case <-ctx.Done():
			return false
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	// Close existing reader
	if m.ringBuf != nil {
		m.ringBuf.Close()
		m.ringBuf = nil
	}

	// Check if BPF map still exists
	if m.collection == nil {
		log.Printf("[vllm-marker-monitor] FATAL: BPF collection is nil, cannot reconnect ring buffer")
		return false
	}
	bpfMap := m.collection.Maps["vllm_marker_events"]
	if bpfMap == nil {
		log.Printf("[vllm-marker-monitor] FATAL: BPF ring buffer map 'vllm_marker_events' is gone")
		return false
	}

	// Attempt reader-only recreation (no eBPF ELF reload)
	rb, err := m.ringBufFactory(bpfMap)
	if err != nil {
		log.Printf("[vllm-marker-monitor] FATAL: failed to create new ring buffer reader: %v", err)
		return false
	}

	m.ringBuf = rb
	log.Printf("[vllm-marker-monitor] Ring buffer reader reconnected successfully")
	return true
}

// readBPFDropCounter reads the BPF-side event drop counter (agent_stats[1])
// from the kernel. Returns 0 gracefully if the collection or map is unavailable.
func (m *VLLMMarkerMonitor) readBPFDropCounter() uint64 {
	m.mu.RLock()
	coll := m.collection
	m.mu.RUnlock()

	if coll == nil {
		return 0
	}
	bpfMap := coll.Maps["agent_stats"]
	if bpfMap == nil {
		return 0
	}

	var value uint64
	key := uint32(1) // key=1: events_dropped
	if err := bpfMap.Lookup(key, &value); err != nil {
		return 0
	}
	return value
}

// parseEvent parses a raw event from the ring buffer
func (m *VLLMMarkerMonitor) parseEvent(data []byte) (*common.AIFrameworkEvent, error) {
	if len(data) < int(unsafe.Sizeof(EventHeader{})) {
		return nil, fmt.Errorf("event too short: %d bytes", len(data))
	}

	// Parse header
	header := EventHeader{
		TimestampNs:   binary.LittleEndian.Uint64(data[0:8]),
		PID:           binary.LittleEndian.Uint32(data[8:12]),
		TID:           binary.LittleEndian.Uint32(data[12:16]),
		FrameworkType: data[16],
		EventType:     data[17],
		EventFlags:    data[18],
		Reserved:      data[19],
		Padding:       binary.LittleEndian.Uint32(data[20:24]),
	}

	event := &common.AIFrameworkEvent{
		TimestampNs:   header.TimestampNs,
		PID:           header.PID,
		TID:           header.TID,
		FrameworkType: common.FrameworkType(header.FrameworkType),
		EventType:     common.EventType(header.EventType),
	}

	// Debug: Log every event type received
	log.Printf("[vllm-marker-monitor] 📥 Received event: type=%d pid=%d tid=%d", header.EventType, header.PID, header.TID)

	// Parse event-specific data based on type
	payloadOffset := aiEventHeaderSize
	payload := data[payloadOffset:]

	switch header.EventType {
	case AIEventHello:
		if len(payload) >= 16 {
			event.MagicNumber = binary.LittleEndian.Uint64(payload[0:8])
			event.Sequence = binary.LittleEndian.Uint32(payload[8:12])
		}

	case AIEventRequestArrive:
		if len(payload) >= 24 {
			event.RequestIDHigh = binary.LittleEndian.Uint64(payload[0:8])
			event.RequestIDLow = binary.LittleEndian.Uint64(payload[8:16])
			event.PromptTokens = binary.LittleEndian.Uint32(payload[16:20])
			log.Printf("[vllm-marker-monitor] 🟢 RequestArrive: reqID=%d-%d tokens=%d",
				event.RequestIDHigh, event.RequestIDLow, event.PromptTokens)
		}

	case AIEventRequestComplete:
		if len(payload) >= 24 {
			event.RequestIDHigh = binary.LittleEndian.Uint64(payload[0:8])
			event.RequestIDLow = binary.LittleEndian.Uint64(payload[8:16])
			event.TotalTokens = binary.LittleEndian.Uint32(payload[16:20])
			event.Status = binary.LittleEndian.Uint32(payload[20:24])
			log.Printf("[vllm-marker-monitor] ✅ RequestComplete: reqID=%d-%d tokens=%d status=%d",
				event.RequestIDHigh, event.RequestIDLow, event.TotalTokens, event.Status)
		}

	case AIEventScheduleStart:
		if len(payload) >= 8 {
			event.RunningRequests = binary.LittleEndian.Uint32(payload[0:4])
			event.WaitingRequests = binary.LittleEndian.Uint32(payload[4:8])
		}

	case AIEventScheduleEnd:
		if len(payload) >= 32 {
			event.BatchSize = binary.LittleEndian.Uint32(payload[0:4])
			event.ScheduledTokens = binary.LittleEndian.Uint32(payload[4:8])
			event.PrefillTokens = binary.LittleEndian.Uint32(payload[8:12])
			event.DecodeTokens = binary.LittleEndian.Uint32(payload[12:16])
			event.PreemptedRequests = binary.LittleEndian.Uint32(payload[16:20])
			// Validate preemption counter - if suspiciously high, likely garbage
			if event.PreemptedRequests > 10000 {
				log.Printf("[WARN] Suspicious preemption count detected: %d (likely uninitialized memory or wrong register)",
					event.PreemptedRequests)
				event.PreemptedRequests = 0
			}
			event.DurationNs = binary.LittleEndian.Uint64(payload[24:32])
			log.Printf("[DEBUG] ScheduleEnd: batch=%d tokens=%d duration_ns=%d payload_len=%d",
				event.BatchSize, event.ScheduledTokens, event.DurationNs, len(payload))
			log.Printf("[DEBUG] ScheduleEnd RAW bytes[20:32]: %v", payload[20:32])
		}

	case AIEventPrefillStart, AIEventPrefillEnd:
		if len(payload) >= 32 {
			event.RequestIDHigh = binary.LittleEndian.Uint64(payload[0:8])
			event.RequestIDLow = binary.LittleEndian.Uint64(payload[8:16])
			log.Printf("[vllm-marker-monitor] 🔵 Prefill event: type=%d reqID=%d-%d",
				header.EventType, event.RequestIDHigh, event.RequestIDLow)
			event.NumTokens = binary.LittleEndian.Uint32(payload[16:20])
			if header.EventType == AIEventPrefillEnd && len(payload) >= 32 {
				event.DurationNs = binary.LittleEndian.Uint64(payload[24:32])
			}
		}

	case AIEventDecodeStart:
		if len(payload) >= 8 {
			event.BatchSize = binary.LittleEndian.Uint32(payload[0:4])
			event.Iteration = binary.LittleEndian.Uint32(payload[4:8])
		}

	case AIEventDecodeEnd:
		if len(payload) >= 16 {
			event.BatchSize = binary.LittleEndian.Uint32(payload[0:4])
			event.TokensGenerated = binary.LittleEndian.Uint32(payload[4:8])
			event.DurationNs = binary.LittleEndian.Uint64(payload[8:16])
		}

	case AIEventForwardStart, AIEventForwardEnd:
		if len(payload) >= 8 {
			event.BatchSize = binary.LittleEndian.Uint32(payload[0:4])
			event.NumTokens = binary.LittleEndian.Uint32(payload[4:8])
			if header.EventType == AIEventForwardEnd && len(payload) >= 16 {
				event.DurationNs = binary.LittleEndian.Uint64(payload[8:16])
			}
		}

	case AIEventSampleStart, AIEventSampleEnd:
		if len(payload) >= 8 {
			event.BatchSize = binary.LittleEndian.Uint32(payload[0:4])
			if header.EventType == AIEventSampleEnd && len(payload) >= 16 {
				event.TokensSampled = binary.LittleEndian.Uint32(payload[4:8])
				event.DurationNs = binary.LittleEndian.Uint64(payload[8:16])
			}
		}

	case AIEventKVCacheAlloc, AIEventKVCacheFree:
		if len(payload) >= 32 {
			event.RequestIDHigh = binary.LittleEndian.Uint64(payload[0:8])
			event.RequestIDLow = binary.LittleEndian.Uint64(payload[8:16])
			event.Blocks = binary.LittleEndian.Uint32(payload[16:20])
			event.Bytes = binary.LittleEndian.Uint64(payload[24:32])
		}

	case AIEventKVCacheHit:
		if len(payload) >= 24 {
			event.RequestIDHigh = binary.LittleEndian.Uint64(payload[0:8])
			event.RequestIDLow = binary.LittleEndian.Uint64(payload[8:16])
			event.BlocksHit = binary.LittleEndian.Uint32(payload[16:20])
		}

	default:
		atomic.AddUint64(&m.parseErrors, 1)
		log.Printf("[vllm-marker-monitor] ⚠️  Unknown event type in parseEvent: %d", header.EventType)
	}

	return event, nil
}

// processEvents processes events from the channel
func (m *VLLMMarkerMonitor) processEvents(ctx context.Context) {
	defer m.wg.Done()
	log.Printf("[vllm-marker-monitor] 📬 Event processor started")

	for {
		select {
		case <-ctx.Done():
			log.Printf("[vllm-marker-monitor] Event processor stopping (ctx done)")
			return
		case <-m.stopCh:
			log.Printf("[vllm-marker-monitor] Event processor stopping (stopCh)")
			return
		case event := <-m.eventCh:
			m.ProcessEvent(ctx, event)
		}
	}
}

// ProcessEvent processes a single event and updates metrics
func (m *VLLMMarkerMonitor) ProcessEvent(ctx context.Context, event *common.AIFrameworkEvent) error {
	if m.metrics == nil {
		return nil
	}

	log.Printf("[vllm-marker-monitor] 🔄 ProcessEvent: type=%d", event.EventType)

	switch event.EventType {
	case common.EventType(AIEventRequestArrive):
		log.Printf("[vllm-marker-monitor] 🟢 INCREMENTING RequestsActive")
		m.metrics.RequestsActive.WithLabelValues(m.instance, m.deviceID).Inc()

	case common.EventType(AIEventRequestComplete):
		log.Printf("[vllm-marker-monitor] ✅ DECREMENTING RequestsActive (status=%d)", event.Status)
		m.metrics.RequestsActive.WithLabelValues(m.instance, m.deviceID).Dec()

		// Status codes from vLLM v1 marker implementation (output_processor.py):
		// 0 = success (generic)
		// 1 = stopped (success - hit stop token)
		// 2 = length limit (success - hit max tokens)
		// 3 = error (abort/error)
		if event.Status == 0 || event.Status == 1 || event.Status == 2 {
			// Success completion (generic, stopped, or length-capped)
			log.Printf("[vllm-marker-monitor] 📊 INCREMENTING RequestsTotal (success)")
			m.metrics.RequestsTotal.WithLabelValues(m.instance, m.deviceID, "success").Inc()
		} else if event.Status == 3 {
			// Error or abort
			log.Printf("[vllm-marker-monitor] 📊 INCREMENTING RequestsTotal (failed)")
			m.metrics.RequestsTotal.WithLabelValues(m.instance, m.deviceID, "failed").Inc()
			m.metrics.ErrorsTotal.WithLabelValues(m.instance, m.deviceID, "request_failed").Inc()
		} else {
			// Unknown status - log but count as success to avoid losing metrics
			log.Printf("[vllm-marker-monitor] ⚠️  Unknown request completion status: %d (counting as success)", event.Status)
			m.metrics.RequestsTotal.WithLabelValues(m.instance, m.deviceID, "success").Inc()
		}

	case common.EventType(AIEventScheduleStart):
		m.metrics.ScheduleRunning.WithLabelValues(m.instance, m.deviceID).Set(float64(event.RunningRequests))
		m.metrics.ScheduleWaiting.WithLabelValues(m.instance, m.deviceID).Set(float64(event.WaitingRequests))

	case common.EventType(AIEventScheduleEnd):
		durationSec := float64(event.DurationNs) / 1e9
		if durationSec > 0 && durationSec < 60 {
			m.metrics.ScheduleDuration.WithLabelValues(m.instance, m.deviceID).Observe(durationSec)
		} else if durationSec >= 60 {
			log.Printf("[WARN] Abnormally high schedule duration: %.2fs (likely vLLM performance degradation)",
				durationSec)
		}
		m.metrics.ScheduleBatchSize.WithLabelValues(m.instance, m.deviceID).Set(float64(event.BatchSize))
		// Only record valid preemption counts (already validated during parsing)
		if event.PreemptedRequests > 0 && event.PreemptedRequests < 10000 {
			m.metrics.SchedulePreemptions.WithLabelValues(m.instance, m.deviceID).Add(float64(event.PreemptedRequests))
		}

	case common.EventType(AIEventPrefillEnd):
		durationSec := float64(event.DurationNs) / 1e9
		if durationSec <= 0 {
			log.Printf("[WARN] Invalid prefill duration: %d ns (timestamp not captured or event correlation failed)",
				event.DurationNs)
			return nil
		}
		if durationSec > 30 {
			log.Printf("[WARN] Abnormally high prefill duration: %.2fs (GPU not utilized or CPU fallback)",
				durationSec)
		}
		m.metrics.PrefillDuration.WithLabelValues(m.instance, m.deviceID).Observe(durationSec)

	case common.EventType(AIEventDecodeEnd):
		durationSec := float64(event.DurationNs) / 1e9
		if durationSec <= 0 {
			log.Printf("[WARN] Invalid decode duration: %d ns", event.DurationNs)
			return nil
		}
		if durationSec > 1.0 {
			log.Printf("[WARN] Abnormally high decode duration: %.2fs (expected 0.01-0.1s, likely GPU not utilized or extreme batch size)",
				durationSec)
		}
		m.metrics.DecodeDuration.WithLabelValues(m.instance, m.deviceID).Observe(durationSec)

	case common.EventType(AIEventForwardEnd):
		durationSec := float64(event.DurationNs) / 1e9
		if durationSec <= 0 {
			log.Printf("[WARN] Invalid forward pass duration: %d ns", event.DurationNs)
			return nil
		}
		if durationSec > 1.0 {
			log.Printf("[WARN] Abnormally high forward pass duration: %.2fs (expected 0.01-0.1s, likely GPU not utilized)",
				durationSec)
		}
		m.metrics.ForwardDuration.WithLabelValues(m.instance, m.deviceID).Observe(durationSec)

	case common.EventType(AIEventSampleEnd):
		durationSec := float64(event.DurationNs) / 1e9
		m.metrics.SampleDuration.WithLabelValues(m.instance, m.deviceID).Observe(durationSec)

	case common.EventType(AIEventKVCacheAlloc):
		log.Printf("[vllm-marker-monitor] 🔓 KV Cache Alloc: %d blocks (reqID=%d-%d)",
			event.Blocks, event.RequestIDHigh, event.RequestIDLow)
		m.metrics.KVCacheBlocks.WithLabelValues(m.instance, m.deviceID, "allocated").Add(float64(event.Blocks))

	case common.EventType(AIEventKVCacheFree):
		log.Printf("[vllm-marker-monitor] 🔒 KV Cache Free: %d blocks (reqID=%d-%d)",
			event.Blocks, event.RequestIDHigh, event.RequestIDLow)
		m.metrics.KVCacheBlocks.WithLabelValues(m.instance, m.deviceID, "allocated").Sub(float64(event.Blocks))

	case common.EventType(AIEventKVCacheHit):
		// KVCache hit tracking - not available in current metrics

	default:
		atomic.AddUint64(&m.parseErrors, 1)
		log.Printf("[vllm-marker-monitor] ⚠️  Unknown event type in ProcessEvent: %d", event.EventType)
	}

	// Correlate events for request lifecycle tracking
	if m.correlator != nil {
		m.correlator.ProcessEvent(event)
	}

	// Non-blocking emit to outEventCh for cross-layer correlation.
	// Safe: processEvents exits (wg.Wait) before Stop() closes outEventCh.
	select {
	case m.outEventCh <- *event:
	default:
		atomic.AddUint64(&m.outEventsDropped, 1)
	}

	return nil
}

// GetMetrics returns the Prometheus metrics collectors
func (m *VLLMMarkerMonitor) GetMetrics() []prometheus.Collector {
	if m.metrics == nil {
		return nil
	}

	// Return all collectors from metrics registry (common + vLLM-specific + cross-layer)
	// plus agent self-health metrics (US-403)
	all := m.metrics.AllCollectors()
	if m.selfMetrics != nil {
		all = append(all, m.selfMetrics.Collectors()...)
	}
	return all
}

// Stop stops event processing
func (m *VLLMMarkerMonitor) Stop(ctx context.Context) error {
	m.mu.Lock()
	if !m.running {
		m.mu.Unlock()
		return nil
	}
	m.running = false
	m.mu.Unlock()

	// Signal all goroutines to stop
	close(m.stopCh)

	// Close ring buffer to unblock readEvents (ringBuf.Read blocks until closed).
	// Use RLock to coordinate with reconnectRingBuffer which holds the write lock
	// when swapping the reader — prevents nil-pointer race on m.ringBuf.
	m.mu.RLock()
	rb := m.ringBuf
	m.mu.RUnlock()
	if rb != nil {
		rb.Close()
	}

	// Wait for all four goroutines (readEvents, processEvents, periodicProcessDiscovery, periodicCleanup)
	waitCh := make(chan struct{})
	go func() {
		m.wg.Wait()
		close(waitCh)
	}()

	select {
	case <-waitCh:
		log.Printf("[vllm-marker-monitor] All goroutines stopped gracefully")
	case <-time.After(5 * time.Second):
		log.Printf("[vllm-marker-monitor] Stop timed out waiting for goroutines")
	}

	// Drain and close outEventCh so the orchestrator's channel range loop
	// terminates cleanly. Safe because all goroutines that write to
	// outEventCh (via ProcessEvent) have exited after wg.Wait().
drainOutCh:
	for {
		select {
		case <-m.outEventCh:
		default:
			break drainOutCh
		}
	}
	close(m.outEventCh)

	// eBPF resource cleanup happens AFTER goroutines have finished
	for _, pidLinks := range m.links {
		for _, l := range pidLinks {
			l.Close()
		}
	}

	if m.collection != nil {
		m.collection.Close()
	}

	// Reset state so a subsequent Start() can reinitialize cleanly.
	// stopCh recreation belongs in Start(); outEventCh is recreated here
	// because Stop() closed it (subscribers need the close signal).
	m.mu.Lock()
	m.stopCh = nil
	m.ringBuf = nil
	m.collection = nil
	m.links = make(map[int][]link.Link)
	m.attachedPIDs = make(map[int]struct{})
	m.outEventCh = make(chan common.AIFrameworkEvent, outEventChSize)
	m.initialized = false
	m.mu.Unlock()

	log.Printf("[vllm-marker-monitor] Stopped. Events: received=%d dropped=%d errors=%d",
		atomic.LoadUint64(&m.eventsReceived),
		atomic.LoadUint64(&m.eventsDropped),
		atomic.LoadUint64(&m.parseErrors))

	return nil
}

// GetStatistics returns monitor statistics
func (m *VLLMMarkerMonitor) GetStatistics() (received, dropped, errors uint64) {
	return atomic.LoadUint64(&m.eventsReceived),
		atomic.LoadUint64(&m.eventsDropped),
		atomic.LoadUint64(&m.parseErrors)
}

// Ensure VLLMMarkerMonitor implements FrameworkMonitor interface
var _ common.FrameworkMonitor = (*VLLMMarkerMonitor)(nil)
