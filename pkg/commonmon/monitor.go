//go:build linux

/*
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
 */

package commonmon

/*
// Pin libbpf headers to the in-tree submodule build artifact (D-03; phase 02.0.5).
#cgo CFLAGS: -I${SRCDIR}/../../gpu-ebpf/libbpf/src/build/usr/include
#cgo LDFLAGS: ${SRCDIR}/../../gpu-ebpf/kernel/libgpudp.a -lelf -lz

#include <stdlib.h>
#include <stdint.h>
#include <unistd.h>
#include <bpf/bpf.h>
#include <bpf/libbpf.h>
#include <errno.h>
#include <string.h>

// Load BPF object file
static struct bpf_object* load_bpf_object(const char *path) {
    struct bpf_object *obj;
    int err;

    obj = bpf_object__open(path);
    if (!obj) {
        return NULL;
    }

    err = bpf_object__load(obj);
    if (err) {
        bpf_object__close(obj);
        return NULL;
    }

    return obj;
}

// Attach kprobe to a kernel function
static struct bpf_link* attach_kprobe(struct bpf_object *obj, const char *prog_name, const char *func_name) {
    struct bpf_program *prog;
    struct bpf_link *link;

    prog = bpf_object__find_program_by_name(obj, prog_name);
    if (!prog) {
        return NULL;
    }

    // Attach kprobe (retprobe=false)
    link = bpf_program__attach_kprobe(prog, false, func_name);
    return link;
}

// Attach kretprobe to a kernel function
static struct bpf_link* attach_kretprobe(struct bpf_object *obj, const char *prog_name, const char *func_name) {
    struct bpf_program *prog;
    struct bpf_link *link;

    prog = bpf_object__find_program_by_name(obj, prog_name);
    if (!prog) {
        return NULL;
    }

    // Attach kretprobe (retprobe=true)
    link = bpf_program__attach_kprobe(prog, true, func_name);
    return link;
}

// Get ring buffer FD from BPF object
static int get_ringbuf_fd(struct bpf_object *obj, const char *map_name) {
    struct bpf_map *map;

    map = bpf_object__find_map_by_name(obj, map_name);
    if (!map) {
        return -1;
    }

    return bpf_map__fd(map);
}

// Get BPF map FD
static int get_map_fd(struct bpf_object *obj, const char *map_name) {
    struct bpf_map *map;

    map = bpf_object__find_map_by_name(obj, map_name);
    if (!map) {
        return -1;
    }

    return bpf_map__fd(map);
}

// Cleanup functions
static void close_bpf_link(struct bpf_link *link) {
    if (link) {
        bpf_link__destroy(link);
    }
}

static void close_bpf_object(struct bpf_object *obj) {
    if (obj) {
        bpf_object__close(obj);
    }
}

// Ring buffer callback for common probe events
typedef int (*ring_buffer_sample_fn)(void *ctx, void *data, size_t size);

// Forward declaration of Go callback
extern int goHandleCommonProbeEvent(uintptr_t handle, void* data, size_t size);

// Ring buffer context - stores monitor handle
struct common_probe_ring_buffer_ctx {
    uintptr_t monitor_handle;
};

// Global ring buffer context
static struct common_probe_ring_buffer_ctx *g_common_probe_ctx = NULL;

// C callback that forwards to Go
static int ring_buffer_event_cb_common_probe(void *ctx, void *data, size_t data_sz) {
    (void)ctx;  // Unused
    if (g_common_probe_ctx == NULL) {
        return 0;
    }
    return goHandleCommonProbeEvent(g_common_probe_ctx->monitor_handle, data, data_sz);
}

// Create ring buffer reader using libbpf
static struct ring_buffer* create_common_probe_ringbuf_reader(int map_fd, uintptr_t handle) {
    if (map_fd < 0) {
        return NULL;
    }

    // Allocate context
    g_common_probe_ctx = (struct common_probe_ring_buffer_ctx*)malloc(sizeof(struct common_probe_ring_buffer_ctx));
    if (!g_common_probe_ctx) {
        return NULL;
    }
    g_common_probe_ctx->monitor_handle = handle;

    // Create ring buffer with callback
    struct ring_buffer *rb = ring_buffer__new(map_fd, ring_buffer_event_cb_common_probe, NULL, NULL);
    if (!rb) {
        free(g_common_probe_ctx);
        g_common_probe_ctx = NULL;
        return NULL;
    }

    return rb;
}

// Poll ring buffer
static int poll_common_probe_ringbuf(struct ring_buffer *rb, int timeout_ms) {
    return ring_buffer__poll(rb, timeout_ms);
}

// Read single event from ring buffer (non-blocking peek)
static int read_ringbuf_event(int ringbuf_fd, void *buf, size_t buf_size) {
    // Use bpf_map_lookup_elem to peek at ring buffer
    // This is a simplified version - real implementation needs proper ring buffer handling
    return -1; // Not implemented yet - requires complex ring buffer logic
}

// Cleanup ring buffer
static void close_common_probe_ringbuf(struct ring_buffer *rb) {
    if (rb) {
        ring_buffer__free(rb);
    }
    if (g_common_probe_ctx) {
        free(g_common_probe_ctx);
        g_common_probe_ctx = NULL;
    }
}
*/
import "C"

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"
	"unsafe"

	"github.com/loxilb-io/loxilb-ebpf-agent/options"
	"github.com/prometheus/client_golang/prometheus"
	"golang.org/x/sync/errgroup"
)

// Global handle registry for monitors (avoids CGO pointer issues)
var (
	commonMonitorHandles   = make(map[uintptr]*CommonMonitor)
	commonMonitorHandlesMu sync.RWMutex
	nextCommonHandle       uintptr = 1
)

// registerCommonMonitor stores a monitor and returns a handle
func registerCommonMonitor(m *CommonMonitor) uintptr {
	commonMonitorHandlesMu.Lock()
	defer commonMonitorHandlesMu.Unlock()
	handle := nextCommonHandle
	nextCommonHandle++
	commonMonitorHandles[handle] = m
	return handle
}

// unregisterCommonMonitor removes a monitor from the registry
func unregisterCommonMonitor(handle uintptr) {
	commonMonitorHandlesMu.Lock()
	defer commonMonitorHandlesMu.Unlock()
	delete(commonMonitorHandles, handle)
}

// getCommonMonitor retrieves a monitor by handle
func getCommonMonitor(handle uintptr) *CommonMonitor {
	commonMonitorHandlesMu.RLock()
	defer commonMonitorHandlesMu.RUnlock()
	return commonMonitorHandles[handle]
}

// CommonMonitorConfig configures the Tier 1 common probe monitor
type CommonMonitorConfig struct {
	// Node identification
	InstanceID string // Node instance identifier

	// Enable specific probe categories
	EnableNetwork bool
	EnableSched   bool
	EnableMemory  bool
	EnableThermal bool

	// Ring buffer configuration
	RingBufferSizeMB int // Ring buffer size in MB (default: 8MB)

	// PID filtering
	TracePIDs []uint32 // Empty = trace all PIDs

	// Sampling configuration
	NetworkSampleRate int // Sample 1 in N network events (0 = no sampling)
	SchedSampleRate   int // Sample 1 in N scheduler events
	MemorySampleRate  int // Sample 1 in N memory events
	ThermalSampleRate int // Sample 1 in N thermal events

	// Safety limits
	MaxEventsPerSec   int   // Maximum events per second before safety breaker
	MaxProbeRuntimeNs int64 // Maximum probe runtime before safety trigger

	// Metrics configuration
	MetricsNamespace string // Prometheus namespace (default: "loxilb_agent")

	// eBPF program paths
	NetworkKprobePath  string // Path to network_kprobe.o
	NetworkSockopsPath string // Path to network_sockops.o
}

// DefaultCommonMonitorConfig returns the default configuration
func DefaultCommonMonitorConfig() *CommonMonitorConfig {
	return &CommonMonitorConfig{
		EnableNetwork:     true,
		EnableSched:       true,
		EnableMemory:      true,
		EnableThermal:     true,
		RingBufferSizeMB:  8,
		TracePIDs:         nil, // Empty = trace all
		NetworkSampleRate: 0,   // No sampling
		SchedSampleRate:   10,  // Sample 1 in 10
		MemorySampleRate:  100, // Sample 1 in 100
		ThermalSampleRate: 10,  // Sample 1 in 10
		MaxEventsPerSec:   10000,
		MaxProbeRuntimeNs: 50000, // 50 microseconds
		MetricsNamespace:  "loxilb_agent",
	}
}

// CommonMonitor manages Tier 1 common probe eBPF programs
type CommonMonitor struct {
	config *CommonMonitorConfig
	opts   *options.Options

	// eBPF objects for network probes
	networkKprobeObj  *C.struct_bpf_object
	networkSockopsObj *C.struct_bpf_object

	// BPF links for kprobes
	kprobeSendMsg    *C.struct_bpf_link
	kprobeRecvMsg    *C.struct_bpf_link
	kprobeRetransmit *C.struct_bpf_link
	kprobeConnect    *C.struct_bpf_link
	kprobeClose      *C.struct_bpf_link

	// BPF links for kretprobes (for latency measurement)
	kretprobeSendMsg *C.struct_bpf_link
	kretprobeConnect *C.struct_bpf_link

	// Ring buffer for event delivery
	ringbuf   *C.struct_ring_buffer
	ringbufFD int

	// Handle for CGO callbacks
	handle uintptr

	// BPF map file descriptors
	statsMapFD    int
	connTrackerFD int
	pidFilterFD   int

	// Sub-monitors for each probe category
	networkCollector *NetworkCollector
	schedCollector   *SchedCollector
	memoryCollector  *MemoryCollector
	thermalCollector *ThermalCollector

	// Metrics and statistics
	metrics       *CommonProbeMetrics
	safetyBreaker *SafetyBreaker

	// Lifecycle management
	// Phase 3 DEP-03 (D-10): the previous sync.WaitGroup is replaced by an
	// internal errgroup.Group + derived egCtx. egCtx is cancelled either by
	// m.cancel() (clean Stop) or by any worker returning a non-nil error
	// (errgroup propagation per D-12).
	ctx    context.Context
	cancel context.CancelFunc
	eg     *errgroup.Group
	egCtx  context.Context
	mu     sync.RWMutex

	running bool
	stopped bool
}

// NewCommonMonitor creates a new Tier 1 common probe monitor
func NewCommonMonitor(config *CommonMonitorConfig, opts *options.Options) (*CommonMonitor, error) {
	if config == nil {
		config = DefaultCommonMonitorConfig()
	}

	if opts == nil {
		return nil, fmt.Errorf("options cannot be nil")
	}

	ctx, cancel := context.WithCancel(context.Background())
	// Phase 3 DEP-03 (D-10): internal errgroup.WithContext for goroutine
	// coordination. egCtx fires either when m.cancel() runs (clean shutdown)
	// or when any worker returns a non-nil error (errgroup propagation).
	eg, egCtx := errgroup.WithContext(ctx)

	m := &CommonMonitor{
		config:        config,
		opts:          opts,
		ctx:           ctx,
		cancel:        cancel,
		eg:            eg,
		egCtx:         egCtx,
		ringbufFD:     -1,
		statsMapFD:    -1,
		connTrackerFD: -1,
		pidFilterFD:   -1,
	}

	// Initialize metrics
	metrics, err := NewCommonProbeMetrics(config.MetricsNamespace, config.InstanceID)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("failed to create metrics: %w", err)
	}
	m.metrics = metrics

	// Initialize safety breaker
	m.safetyBreaker = NewSafetyBreaker(
		config.MaxEventsPerSec,
		config.MaxProbeRuntimeNs,
		m.detachAllProbes,
	)

	// Initialize sub-collectors
	if config.EnableNetwork {
		m.networkCollector = NewNetworkCollector(metrics)
	}
	if config.EnableSched {
		m.schedCollector = NewSchedCollector(metrics)
	}
	if config.EnableMemory {
		m.memoryCollector = NewMemoryCollector(metrics)
	}
	if config.EnableThermal {
		m.thermalCollector = NewThermalCollector(metrics)
	}

	slog.Info("[CommonMon] Tier 1 Common Monitor created successfully")
	return m, nil
}

// Start loads eBPF programs and starts event processing
func (m *CommonMonitor) Start() error {
	m.mu.Lock()
	if m.running {
		m.mu.Unlock()
		return fmt.Errorf("monitor already running")
	}
	if m.stopped {
		m.mu.Unlock()
		return fmt.Errorf("monitor already stopped")
	}
	m.running = true
	m.mu.Unlock()

	slog.Info("[CommonMon] Starting Tier 1 Common Monitor...")

	// Phase 2: Load eBPF programs
	if m.config.EnableNetwork {
		if err := m.loadNetworkProbes(); err != nil {
			// Mutex already unlocked above (line 298), so don't unlock again
			m.running = false
			return fmt.Errorf("failed to load network probes: %w", err)
		}
	}

	// Phase 7 MON-01/02/03: Load scheduler, memory, thermal probes when ProbeProvider plugins are implemented

	// Configure PID filter if specified
	if len(m.config.TracePIDs) > 0 {
		slog.Info("[CommonMon] Configuring PID filter", "pid_count", len(m.config.TracePIDs))
		if err := m.updatePIDFilterMap(); err != nil {
			slog.Warn("[CommonMon] Failed to update PID filter", "error", err.Error())
		}
	}

	// Phase 3 DEP-03 (D-10/D-12): spawn long-lived workers via the internal
	// errgroup. Each worker honors D-12 — context.Canceled is masked to nil;
	// only "real" errors propagate to cancel siblings.
	m.eg.Go(m.processEvents)

	m.eg.Go(func() error {
		if err := m.safetyBreaker.Monitor(m.egCtx); err != nil {
			if errors.Is(err, context.Canceled) {
				return nil // D-12
			}
			return fmt.Errorf("safety breaker: %w", err)
		}
		return nil
	})

	slog.Info("[CommonMon] Tier 1 Common Monitor started successfully")
	return nil
}

// loadNetworkProbes loads and attaches network eBPF programs
func (m *CommonMonitor) loadNetworkProbes() error {
	slog.Info("[CommonMon] Loading network eBPF programs...")

	// Default paths if not specified
	if m.config.NetworkKprobePath == "" {
		m.config.NetworkKprobePath = "gpu-ebpf/programs/network_kprobe.o"
	}

	// Load network kprobe program
	cKprobePath := C.CString(m.config.NetworkKprobePath)
	defer C.free(unsafe.Pointer(cKprobePath))

	m.networkKprobeObj = C.load_bpf_object(cKprobePath)
	if m.networkKprobeObj == nil {
		return fmt.Errorf("failed to load network kprobe BPF object from %s", m.config.NetworkKprobePath)
	}
	slog.Info("[CommonMon] ✅ Loaded network kprobe BPF object", "path", m.config.NetworkKprobePath)

	// Attach kprobe to tcp_sendmsg
	cProgSend := C.CString("tier1_tcp_sendmsg")
	cFuncSend := C.CString("tcp_sendmsg")
	defer C.free(unsafe.Pointer(cProgSend))
	defer C.free(unsafe.Pointer(cFuncSend))

	m.kprobeSendMsg = C.attach_kprobe(m.networkKprobeObj, cProgSend, cFuncSend)
	if m.kprobeSendMsg == nil {
		C.close_bpf_object(m.networkKprobeObj)
		m.networkKprobeObj = nil
		return fmt.Errorf("failed to attach kprobe to tcp_sendmsg")
	}
	slog.Info("[CommonMon] ✅ Attached kprobe to tcp_sendmsg")

	// Attach kretprobe to tcp_sendmsg for latency measurement
	cProgSendRet := C.CString("tier1_tcp_sendmsg_ret")
	defer C.free(unsafe.Pointer(cProgSendRet))

	m.kretprobeSendMsg = C.attach_kretprobe(m.networkKprobeObj, cProgSendRet, cFuncSend)
	if m.kretprobeSendMsg == nil {
		slog.Warn("[CommonMon] ⚠️  Failed to attach kretprobe to tcp_sendmsg (latency tracking disabled)")
		// Don't fail - kretprobe is optional for latency tracking
	} else {
		slog.Info("[CommonMon] ✅ Attached kretprobe to tcp_sendmsg (latency tracking enabled)")
	}

	// Attach kprobe to tcp_recvmsg
	cProgRecv := C.CString("tier1_tcp_recvmsg")
	cFuncRecv := C.CString("tcp_recvmsg")
	defer C.free(unsafe.Pointer(cProgRecv))
	defer C.free(unsafe.Pointer(cFuncRecv))

	m.kprobeRecvMsg = C.attach_kprobe(m.networkKprobeObj, cProgRecv, cFuncRecv)
	if m.kprobeRecvMsg == nil {
		C.close_bpf_link(m.kprobeSendMsg)
		C.close_bpf_object(m.networkKprobeObj)
		m.kprobeSendMsg = nil
		m.networkKprobeObj = nil
		return fmt.Errorf("failed to attach kprobe to tcp_recvmsg")
	}
	slog.Info("[CommonMon] ✅ Attached kprobe to tcp_recvmsg")

	// Attach kprobe to tcp_retransmit_skb
	cProgRetrans := C.CString("tier1_tcp_retransmit")
	cFuncRetrans := C.CString("tcp_retransmit_skb")
	defer C.free(unsafe.Pointer(cProgRetrans))
	defer C.free(unsafe.Pointer(cFuncRetrans))

	m.kprobeRetransmit = C.attach_kprobe(m.networkKprobeObj, cProgRetrans, cFuncRetrans)
	if m.kprobeRetransmit == nil {
		C.close_bpf_link(m.kprobeRecvMsg)
		C.close_bpf_link(m.kprobeSendMsg)
		C.close_bpf_object(m.networkKprobeObj)
		m.kprobeRetransmit = nil
		m.kprobeRecvMsg = nil
		m.kprobeSendMsg = nil
		m.networkKprobeObj = nil
		return fmt.Errorf("failed to attach kprobe to tcp_retransmit_skb")
	}
	slog.Info("[CommonMon] ✅ Attached kprobe to tcp_retransmit_skb")

	// Attach kprobe to tcp_v4_connect for connection establishment
	cProgConnect := C.CString("tier1_tcp_v4_connect")
	cFuncConnect := C.CString("tcp_v4_connect")
	defer C.free(unsafe.Pointer(cProgConnect))
	defer C.free(unsafe.Pointer(cFuncConnect))

	m.kprobeConnect = C.attach_kprobe(m.networkKprobeObj, cProgConnect, cFuncConnect)
	if m.kprobeConnect == nil {
		slog.Warn("[CommonMon] ⚠️  Failed to attach kprobe to tcp_v4_connect (connection tracking limited)")
		// Don't fail - connection tracking is optional
	} else {
		slog.Info("[CommonMon] ✅ Attached kprobe to tcp_v4_connect")

		// Attach kretprobe for connection success
		cProgConnectRet := C.CString("tier1_tcp_v4_connect_ret")
		defer C.free(unsafe.Pointer(cProgConnectRet))

		m.kretprobeConnect = C.attach_kretprobe(m.networkKprobeObj, cProgConnectRet, cFuncConnect)
		if m.kretprobeConnect == nil {
			slog.Warn("[CommonMon] ⚠️  Failed to attach kretprobe to tcp_v4_connect")
		} else {
			slog.Info("[CommonMon] ✅ Attached kretprobe to tcp_v4_connect (connection establishment tracking enabled)")
		}
	}

	// Attach kprobe to tcp_close for connection termination
	cProgClose := C.CString("tier1_tcp_close")
	cFuncClose := C.CString("tcp_close")
	defer C.free(unsafe.Pointer(cProgClose))
	defer C.free(unsafe.Pointer(cFuncClose))

	m.kprobeClose = C.attach_kprobe(m.networkKprobeObj, cProgClose, cFuncClose)
	if m.kprobeClose == nil {
		slog.Warn("[CommonMon] ⚠️  Failed to attach kprobe to tcp_close (connection termination tracking limited)")
		// Don't fail - connection tracking is optional
	} else {
		slog.Info("[CommonMon] ✅ Attached kprobe to tcp_close")
	}

	// Get ring buffer FD
	cRingbufMap := C.CString("common_probe_events")
	defer C.free(unsafe.Pointer(cRingbufMap))

	ringbufFD := C.get_ringbuf_fd(m.networkKprobeObj, cRingbufMap)
	if ringbufFD < 0 {
		m.detachNetworkProbes()
		return fmt.Errorf("failed to get ring buffer FD")
	}
	m.ringbufFD = int(ringbufFD)
	slog.Info("[CommonMon] ✅ Ring buffer FD acquired", "ringbuf_fd", m.ringbufFD)

	// Register monitor and get handle (avoids CGO pointer issues)
	m.handle = registerCommonMonitor(m)

	// Create ring buffer reader using libbpf (follows vLLM pattern)
	m.ringbuf = C.create_common_probe_ringbuf_reader(ringbufFD, C.uintptr_t(m.handle))
	if m.ringbuf == nil {
		m.detachNetworkProbes()
		unregisterCommonMonitor(m.handle)
		return fmt.Errorf("failed to create ring buffer reader")
	}
	slog.Info("[CommonMon] ✅ Ring buffer reader created successfully")

	// Get BPF map FDs
	cStatsMap := C.CString("tier1_stats_map")
	cConnMap := C.CString("tier1_conn_tracker")
	cPIDMap := C.CString("tier1_pid_filter")
	defer C.free(unsafe.Pointer(cStatsMap))
	defer C.free(unsafe.Pointer(cConnMap))
	defer C.free(unsafe.Pointer(cPIDMap))

	m.statsMapFD = int(C.get_map_fd(m.networkKprobeObj, cStatsMap))
	m.connTrackerFD = int(C.get_map_fd(m.networkKprobeObj, cConnMap))
	m.pidFilterFD = int(C.get_map_fd(m.networkKprobeObj, cPIDMap))

	// Pass BPF map FDs to network collector for reading
	if m.networkCollector != nil {
		m.networkCollector.SetBPFMapFDs(m.statsMapFD, m.connTrackerFD)
		slog.Info("[CommonMon] ✅ BPF map FDs passed to NetworkCollector")
	}

	slog.Info("[CommonMon] ✅ Network probes loaded and attached successfully")
	return nil
}

// detachNetworkProbes cleans up network probe attachments
func (m *CommonMonitor) detachNetworkProbes() {
	// Close ring buffer first
	if m.ringbuf != nil {
		C.close_common_probe_ringbuf(m.ringbuf)
		m.ringbuf = nil
	}

	// Unregister monitor handle
	if m.handle != 0 {
		unregisterCommonMonitor(m.handle)
		m.handle = 0
	}

	if m.kprobeRetransmit != nil {
		C.close_bpf_link(m.kprobeRetransmit)
		m.kprobeRetransmit = nil
	}
	if m.kprobeConnect != nil {
		C.close_bpf_link(m.kprobeConnect)
		m.kprobeConnect = nil
	}
	if m.kprobeClose != nil {
		C.close_bpf_link(m.kprobeClose)
		m.kprobeClose = nil
	}
	if m.kprobeRecvMsg != nil {
		C.close_bpf_link(m.kprobeRecvMsg)
		m.kprobeRecvMsg = nil
	}
	if m.kretprobeSendMsg != nil {
		C.close_bpf_link(m.kretprobeSendMsg)
		m.kretprobeSendMsg = nil
	}
	if m.kretprobeConnect != nil {
		C.close_bpf_link(m.kretprobeConnect)
		m.kretprobeConnect = nil
	}
	if m.kprobeSendMsg != nil {
		C.close_bpf_link(m.kprobeSendMsg)
		m.kprobeSendMsg = nil
	}
	if m.networkKprobeObj != nil {
		C.close_bpf_object(m.networkKprobeObj)
		m.networkKprobeObj = nil
	}
}

// updatePIDFilterMap updates the PID filter BPF map
func (m *CommonMonitor) updatePIDFilterMap() error {
	if m.pidFilterFD < 0 {
		return fmt.Errorf("PID filter map not loaded")
	}

	// Phase 2: BPF syscall to update map entries with PIDs — not yet implemented
	// For now, log that it's not yet implemented
	slog.Warn("[CommonMon] PID filter map update not yet fully implemented")
	return nil
}

// processEvents reads events from the ring buffer and dispatches to
// sub-collectors. Phase 3 DEP-03 (D-10/D-12): converted from a wg-managed
// goroutine to an errgroup worker. Returns nil on context.Canceled (clean
// shutdown); only "real" errors propagate to cancel siblings.
func (m *CommonMonitor) processEvents() error {
	slog.Info("[CommonMon] Event processing loop started")

	// Start a separate errgroup worker for periodic stats updates from BPF
	// maps. Spawning via m.eg.Go (not a bare goroutine) keeps the stats loop
	// inside the same drain barrier as the parent processEvents loop —
	// m.eg.Wait() in Stop() blocks until BOTH return.
	m.eg.Go(func() error {
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()

		for {
			select {
			case <-m.egCtx.Done():
				slog.Debug("[CommonMon] Stats update loop stopped")
				if errors.Is(m.egCtx.Err(), context.Canceled) {
					return nil // D-12
				}
				return m.egCtx.Err()
			case <-ticker.C:
				m.updateStats()
			}
		}
	})

	// Check if ring buffer is available
	if m.ringbuf == nil {
		slog.Warn("[CommonMon] Ring buffer not available, stats-only mode")
		<-m.egCtx.Done()
		if errors.Is(m.egCtx.Err(), context.Canceled) {
			return nil // D-12
		}
		return m.egCtx.Err()
	}

	slog.Info("[CommonMon] Ring buffer polling started (libbpf pattern)")

	// Main event polling loop using libbpf's ring_buffer__poll
	for {
		select {
		case <-m.egCtx.Done():
			slog.Info("[CommonMon] Event processing stopped")
			if errors.Is(m.egCtx.Err(), context.Canceled) {
				return nil // D-12
			}
			return m.egCtx.Err()
		default:
			// Poll ring buffer with 100ms timeout
			// Callback goHandleCommonProbeEvent will be invoked for each event
			ret := C.poll_common_probe_ringbuf(m.ringbuf, 100)
			if ret < 0 {
				slog.Debug("[CommonMon] Ring buffer poll error", "ret", ret)
			}
		}
	}
}

//export goHandleCommonProbeEvent
func goHandleCommonProbeEvent(handle C.uintptr_t, data unsafe.Pointer, size C.size_t) C.int {
	// Get monitor by handle
	monitor := getCommonMonitor(uintptr(handle))
	if monitor == nil {
		return -1
	}

	// Convert C data to Go slice (no copy, just wrapping)
	eventData := C.GoBytes(data, C.int(size))

	// Get network collector and process event
	monitor.mu.RLock()
	collector := monitor.networkCollector
	monitor.mu.RUnlock()

	if collector != nil {
		if err := collector.ProcessEvent(eventData); err != nil {
			slog.Debug("[CommonMon] Event processing error", "error", err.Error())
			return -1
		}
	}

	return 0
}

// updateStats updates internal statistics
func (m *CommonMonitor) updateStats() {
	// Read from BPF maps and update Prometheus metrics
	m.mu.RLock()
	running := m.running
	networkCollector := m.networkCollector
	m.mu.RUnlock()

	if !running {
		return
	}

	// Update network metrics from BPF maps
	if networkCollector != nil {
		if err := networkCollector.UpdateMetricsFromBPFMaps(); err != nil {
			slog.Debug("[CommonMon] Failed to update network metrics", "error", err.Error())
		}
	}

	// Phase 7 MON-01/02/03: Update scheduler, memory, thermal metrics when ProbeProvider plugins are implemented
	slog.Debug("[CommonMon] Statistics updated from BPF maps")
}

// Stop gracefully shuts down the monitor
func (m *CommonMonitor) Stop() error {
	m.mu.Lock()
	if !m.running || m.stopped {
		m.mu.Unlock()
		return nil
	}
	m.stopped = true
	m.mu.Unlock()

	slog.Info("[CommonMon] Stopping Tier 1 Common Monitor...")

	// Cancel context to signal goroutines (Phase 3 DEP-03 D-10/D-12)
	m.cancel()

	// Wait for goroutines to finish via the internal errgroup. context.Canceled
	// is masked here too — Stop() returns nil on a clean shutdown per D-12;
	// only "real" errors from a worker get logged as a warning (we still
	// proceed to cleanup() because the context is already cancelled).
	if err := m.eg.Wait(); err != nil && !errors.Is(err, context.Canceled) {
		slog.Warn("commonmon errgroup returned error", "error", err.Error())
	}

	// Cleanup eBPF resources
	m.cleanup()

	m.mu.Lock()
	m.running = false
	m.mu.Unlock()

	slog.Info("[CommonMon] Tier 1 Common Monitor stopped successfully")
	return nil
}

// cleanup releases all eBPF resources
func (m *CommonMonitor) cleanup() {
	m.mu.Lock()
	defer m.mu.Unlock()

	slog.Info("[CommonMon] Cleaning up eBPF resources...")

	// Detach network probes
	if m.config.EnableNetwork {
		m.detachNetworkProbes()
		slog.Info("[CommonMon] ✅ Network probes detached")
	}

	// Reset FDs
	m.ringbufFD = -1
	m.statsMapFD = -1
	m.connTrackerFD = -1
	m.pidFilterFD = -1

	slog.Info("[CommonMon] Cleanup complete")
}

// detachAllProbes is called by safety breaker when limits exceeded
func (m *CommonMonitor) detachAllProbes() {
	slog.Warn("[CommonMon] Safety breaker triggered - detaching all probes!")

	m.mu.Lock()
	defer m.mu.Unlock()

	// Detach network probes
	if m.config.EnableNetwork {
		m.detachNetworkProbes()
	}

	// Phase 7 MON-01/02/03: Detach scheduler, memory, thermal probes when ProbeProvider plugins are implemented

	m.metrics.safetyBreakerTriggered.WithLabelValues().Inc()
	slog.Error("[CommonMon] All common probes detached due to safety limits")
}

// Metrics returns the Prometheus metrics registry
func (m *CommonMonitor) Metrics() []prometheus.Collector {
	return m.metrics.Collectors()
}

// GetMetrics returns the Prometheus metrics registry (alias for Metrics)
func (m *CommonMonitor) GetMetrics() []prometheus.Collector {
	return m.Metrics()
}

// GetStats returns current monitor statistics
func (m *CommonMonitor) GetStats() *MonitorStats {
	m.mu.RLock()
	defer m.mu.RUnlock()

	stats := &MonitorStats{
		Running:            m.running,
		NetworkEnabled:     m.config.EnableNetwork,
		SchedEnabled:       m.config.EnableSched,
		MemoryEnabled:      m.config.EnableMemory,
		ThermalEnabled:     m.config.EnableThermal,
		TracedPIDCount:     len(m.config.TracePIDs),
		SafetyBreakerArmed: m.safetyBreaker != nil,
	}

	// Phase 2: Add eBPF statistics from maps — not yet implemented
	return stats
}

// MonitorStats holds current monitor statistics
type MonitorStats struct {
	Running            bool
	NetworkEnabled     bool
	SchedEnabled       bool
	MemoryEnabled      bool
	ThermalEnabled     bool
	TracedPIDCount     int
	SafetyBreakerArmed bool

	// Will be populated in Phase 2
	EventsTotal    uint64
	EventsDropped  uint64
	EventsFiltered uint64
	BytesSubmitted uint64
}

// IsRunning returns true if monitor is running
func (m *CommonMonitor) IsRunning() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.running
}

// UpdatePIDFilter updates the PID filter at runtime
func (m *CommonMonitor) UpdatePIDFilter(pids []uint32) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if !m.running {
		return fmt.Errorf("monitor not running")
	}

	m.config.TracePIDs = pids

	// Phase 2: Update BPF map with new PID filter — not yet implemented
	slog.Info("[CommonMon] Updated PID filter", "pid_count", len(pids))

	return nil
}

// EnableProbeCategory enables a specific probe category at runtime
func (m *CommonMonitor) EnableProbeCategory(category string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if !m.running {
		return fmt.Errorf("monitor not running")
	}

	switch category {
	case "network":
		m.config.EnableNetwork = true
		slog.Info("[CommonMon] Enabled network probes")
	case "sched":
		m.config.EnableSched = true
		slog.Info("[CommonMon] Enabled scheduler probes")
	case "memory":
		m.config.EnableMemory = true
		slog.Info("[CommonMon] Enabled memory probes")
	case "thermal":
		m.config.EnableThermal = true
		slog.Info("[CommonMon] Enabled thermal probes")
	default:
		return fmt.Errorf("unknown probe category: %s", category)
	}

	// Phase 2: Attach corresponding eBPF programs — not yet implemented

	return nil
}

// DisableProbeCategory disables a specific probe category at runtime
func (m *CommonMonitor) DisableProbeCategory(category string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if !m.running {
		return fmt.Errorf("monitor not running")
	}

	switch category {
	case "network":
		m.config.EnableNetwork = false
		slog.Info("[CommonMon] Disabled network probes")
	case "sched":
		m.config.EnableSched = false
		slog.Info("[CommonMon] Disabled scheduler probes")
	case "memory":
		m.config.EnableMemory = false
		slog.Info("[CommonMon] Disabled memory probes")
	case "thermal":
		m.config.EnableThermal = false
		slog.Info("[CommonMon] Disabled thermal probes")
	default:
		return fmt.Errorf("unknown probe category: %s", category)
	}

	// Phase 2: Detach corresponding eBPF programs — not yet implemented

	return nil
}
