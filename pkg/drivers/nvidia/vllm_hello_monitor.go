//go:build linux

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
 */

package nvidia

/*
// Pin libbpf headers to the in-tree submodule build artifact (D-03; phase 02.0.5).
// Phase 7 PLUG-05 Plan C (D-04): relocated from pkg/gpumon/ to pkg/drivers/nvidia/;
// the ${SRCDIR} relative paths gain one extra ../ for the deeper location
// (Landmine 3: this #cgo comment block stays the LAST thing before import "C").
#cgo CFLAGS: -I${SRCDIR}/../../../gpu-ebpf/libbpf/src/build/usr/include
#cgo LDFLAGS: ${SRCDIR}/../../../gpu-ebpf/kernel/libgpudp.a -lelf -lz

#include <stdlib.h>
#include <stdint.h>
#include <unistd.h>
#include <bpf/bpf.h>
#include <bpf/libbpf.h>
#include <errno.h>
#include <string.h>
#include <gelf.h>
#include <fcntl.h>

// Event type constant - must match vllm_hello_event.h
#define VLLM_EVENT_TYPE_HELLO 900

// Hello event structure - must match vllm_hello_event.h
struct vllm_hello_event {
    uint64_t timestamp_ns;
    uint32_t event_type;
    uint32_t pid;
    uint32_t tid;
    uint32_t reserved;
    uint64_t magic;
    uint32_t sequence;
    uint32_t padding;
} __attribute__((packed));

// Ring buffer callback context
typedef int (*ring_buffer_sample_fn)(void *ctx, void *data, size_t size);

// Forward declaration of Go callback (implemented via //export)
extern int goHandleHelloEvent(uintptr_t handle, void* data, size_t size);

// Ring buffer context - stores monitor handle (integer, not pointer)
struct hello_ring_buffer_ctx {
    uintptr_t monitor_handle;
};

// Global ring buffer context (stores monitor handle, freed explicitly)
static struct hello_ring_buffer_ctx *g_hello_monitor_ctx = NULL;

// C callback that forwards to Go - static to avoid multiple definition
static int ring_buffer_event_cb_hello(void *ctx, void *data, size_t data_sz) {
    (void)ctx;  // Unused, we use global context
    if (g_hello_monitor_ctx == NULL) {
        return 0;
    }

    // Forward to Go with handle (no pointer passing)
    return goHandleHelloEvent(g_hello_monitor_ctx->monitor_handle, data, data_sz);
}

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

// Find symbol offset in ELF binary
// Returns the offset of the symbol, or 0 if not found
static uint64_t find_symbol_offset(const char *binary_path, const char *symbol_name) {
    int fd;
    Elf *elf;
    GElf_Ehdr ehdr;
    Elf_Scn *scn = NULL;
    GElf_Shdr shdr;
    Elf_Data *data;
    uint64_t offset = 0;

    if (elf_version(EV_CURRENT) == EV_NONE) {
        return 0;
    }

    fd = open(binary_path, O_RDONLY);
    if (fd < 0) {
        return 0;
    }

    elf = elf_begin(fd, ELF_C_READ, NULL);
    if (!elf) {
        close(fd);
        return 0;
    }

    if (gelf_getehdr(elf, &ehdr) == NULL) {
        elf_end(elf);
        close(fd);
        return 0;
    }

    // Iterate through sections to find symbol tables
    while ((scn = elf_nextscn(elf, scn)) != NULL) {
        if (gelf_getshdr(scn, &shdr) != &shdr) {
            continue;
        }

        // Look for .dynsym (dynamic symbols) or .symtab (symbol table)
        if (shdr.sh_type != SHT_SYMTAB && shdr.sh_type != SHT_DYNSYM) {
            continue;
        }

        data = elf_getdata(scn, NULL);
        if (!data) {
            continue;
        }

        int symbol_count = shdr.sh_size / shdr.sh_entsize;

        for (int i = 0; i < symbol_count; i++) {
            GElf_Sym sym;
            if (gelf_getsym(data, i, &sym) == NULL) {
                continue;
            }

            const char *name = elf_strptr(elf, shdr.sh_link, sym.st_name);
            if (name && strcmp(name, symbol_name) == 0) {
                offset = sym.st_value;
                goto cleanup;
            }
        }
    }

cleanup:
    elf_end(elf);
    close(fd);
    return offset;
}

// Attach uprobe to a function
static struct bpf_link* attach_uprobe(struct bpf_object *obj, const char *prog_name,
                                      const char *binary_path, const char *func_name) {
    struct bpf_program *prog;
    struct bpf_link *link;

    prog = bpf_object__find_program_by_name(obj, prog_name);
    if (!prog) {
        return NULL;
    }

    // Find the symbol offset in the binary
    uint64_t offset = find_symbol_offset(binary_path, func_name);
    if (offset == 0) {
        fprintf(stderr, "Failed to find symbol %s in %s\n", func_name, binary_path);
        return NULL;
    }

    // Attach uprobe using the symbol offset
    // pid=-1 means attach to all processes
    link = bpf_program__attach_uprobe(prog, false, -1, binary_path, offset);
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

// Create ring buffer reader
static struct ring_buffer* create_ringbuf_reader(int map_fd, uintptr_t handle) {
    if (map_fd < 0) {
        return NULL;
    }

    // Allocate context in C memory (stores integer handle, not pointer)
    g_hello_monitor_ctx = (struct hello_ring_buffer_ctx*)malloc(sizeof(struct hello_ring_buffer_ctx));
    if (!g_hello_monitor_ctx) {
        return NULL;
    }
    g_hello_monitor_ctx->monitor_handle = handle;

    // Create ring buffer with static callback (callback is passed internally, not from Go)
    struct ring_buffer *rb = ring_buffer__new(map_fd, ring_buffer_event_cb_hello, NULL, NULL);
    if (!rb) {
        free(g_hello_monitor_ctx);
        g_hello_monitor_ctx = NULL;
        return NULL;
    }

    return rb;
}

// Poll ring buffer
static int poll_ringbuf(struct ring_buffer *rb, int timeout_ms) {
    return ring_buffer__poll(rb, timeout_ms);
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

static void close_ringbuf(struct ring_buffer *rb) {
    if (rb) {
        ring_buffer__free(rb);
    }
    // Free and clear global context
    if (g_hello_monitor_ctx) {
        free(g_hello_monitor_ctx);
        g_hello_monitor_ctx = NULL;
    }
}
*/
import "C"

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/loxilb-io/loxilb-ebpf-agent/options"
)

// Global handle registry for monitors (avoids CGO pointer issues)
var (
	monitorHandles   = make(map[uintptr]*VLLMHelloMonitor)
	monitorHandlesMu sync.RWMutex
	nextHandle       uintptr = 1
)

// registerMonitor stores a monitor and returns a handle
func registerMonitor(m *VLLMHelloMonitor) uintptr {
	monitorHandlesMu.Lock()
	defer monitorHandlesMu.Unlock()
	handle := nextHandle
	nextHandle++
	monitorHandles[handle] = m
	return handle
}

// unregisterMonitor removes a monitor from the registry
func unregisterMonitor(handle uintptr) {
	monitorHandlesMu.Lock()
	defer monitorHandlesMu.Unlock()
	delete(monitorHandles, handle)
}

// getMonitor retrieves a monitor by handle
func getMonitor(handle uintptr) *VLLMHelloMonitor {
	monitorHandlesMu.RLock()
	defer monitorHandlesMu.RUnlock()
	return monitorHandles[handle]
}

// VLLMHelloMonitor monitors vLLM hello marker events
type VLLMHelloMonitor struct {
	bpfObj      *C.struct_bpf_object
	uprobeLink  *C.struct_bpf_link
	ringbuf     *C.struct_ring_buffer
	ringbufFD   int
	enabled     bool
	initialized bool
	mu          sync.RWMutex
	stopCh      chan struct{}
	wg          sync.WaitGroup
	handle      uintptr // Handle for CGO callbacks

	// Configuration
	bpfObjectPath string
	libraryPath   string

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

// VLLMHelloMonitorConfig holds configuration for the hello monitor
type VLLMHelloMonitorConfig struct {
	BPFObjectPath string
	LibraryPath   string // Path to libvllm_markers.so
	EnableMetrics bool
}

// NewVLLMHelloMonitor creates a new vLLM hello trace monitor.
// Phase 5 CONF-01: when config is nil, defaults are sourced from
// options.DefaultOptions().Paths.{VLLMHelloBPFPath, MarkerLibPath} so the
// PathsConfig is the single source of truth (D-04 + D-19 backward-compat).
func NewVLLMHelloMonitor(config *VLLMHelloMonitorConfig) (*VLLMHelloMonitor, error) {
	if config == nil {
		defaults := options.DefaultOptions()
		config = &VLLMHelloMonitorConfig{
			BPFObjectPath: defaults.Paths.VLLMHelloBPFPath,
			LibraryPath:   defaults.Paths.MarkerLibPath,
			EnableMetrics: true,
		}
	}

	monitor := &VLLMHelloMonitor{
		stopCh:         make(chan struct{}),
		metricsEnabled: config.EnableMetrics,
		ringbufFD:      -1,
		bpfObjectPath:  config.BPFObjectPath,
		libraryPath:    config.LibraryPath,
	}

	if monitor.metricsEnabled {
		monitor.initMetrics()
	}

	return monitor, nil
}

// initMetrics initializes Prometheus metrics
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

	// Register metrics
	prometheus.MustRegister(m.eventsCounter)
	prometheus.MustRegister(m.lastSeqGauge)
	prometheus.MustRegister(m.lastPIDGauge)
}

// Start initializes and starts the hello trace monitor
func (m *VLLMHelloMonitor) Start(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.initialized {
		return fmt.Errorf("hello monitor already started")
	}

	slog.Info("starting vllm hello trace monitor",
		"bpf_object", m.bpfObjectPath,
		"library_path", m.libraryPath)

	// Load BPF object
	cBPFPath := C.CString(m.bpfObjectPath)
	defer C.free(unsafe.Pointer(cBPFPath))

	m.bpfObj = C.load_bpf_object(cBPFPath)
	if m.bpfObj == nil {
		return fmt.Errorf("failed to load BPF object from %s", m.bpfObjectPath)
	}
	slog.Info("bpf object loaded")

	// Attach uprobe to vllm_mark_hello
	cProgName := C.CString("trace_vllm_hello")
	cLibPath := C.CString(m.libraryPath)
	cFuncName := C.CString("vllm_mark_hello")
	defer C.free(unsafe.Pointer(cProgName))
	defer C.free(unsafe.Pointer(cLibPath))
	defer C.free(unsafe.Pointer(cFuncName))

	m.uprobeLink = C.attach_uprobe(m.bpfObj, cProgName, cLibPath, cFuncName)
	if m.uprobeLink == nil {
		C.close_bpf_object(m.bpfObj)
		m.bpfObj = nil
		return fmt.Errorf("failed to attach uprobe to vllm_mark_hello in %s", m.libraryPath)
	}
	slog.Info("uprobe attached", "function", "vllm_mark_hello")

	// Get ring buffer FD
	cMapName := C.CString("vllm_hello_events")
	defer C.free(unsafe.Pointer(cMapName))

	ringbufFD := C.get_ringbuf_fd(m.bpfObj, cMapName)
	if ringbufFD < 0 {
		C.close_bpf_link(m.uprobeLink)
		C.close_bpf_object(m.bpfObj)
		m.uprobeLink = nil
		m.bpfObj = nil
		return fmt.Errorf("failed to get ring buffer FD")
	}
	m.ringbufFD = int(ringbufFD)
	slog.Info("ring buffer fd obtained", "fd", m.ringbufFD)

	// Register monitor and get handle (avoids CGO pointer issues)
	m.handle = registerMonitor(m)

	// Create ring buffer reader with handle (not pointer)
	m.ringbuf = C.create_ringbuf_reader(ringbufFD, C.uintptr_t(m.handle))
	if m.ringbuf == nil {
		C.close_bpf_link(m.uprobeLink)
		C.close_bpf_object(m.bpfObj)
		m.uprobeLink = nil
		m.bpfObj = nil
		return fmt.Errorf("failed to create ring buffer reader")
	}
	slog.Info("ring buffer reader created")

	m.initialized = true
	m.enabled = true

	// Start event processing loop
	m.wg.Add(1)
	go m.pollLoop(ctx)

	slog.Info("vllm hello monitor initialized and ready to receive events")
	slog.Info("to test run 'python3 vllm-markers/test_hello.py'")

	return nil
}

// pollLoop continuously polls the ring buffer for events
func (m *VLLMHelloMonitor) pollLoop(ctx context.Context) {
	defer m.wg.Done()

	slog.Info("event polling loop started")

	for {
		select {
		case <-m.stopCh:
			slog.Info("polling loop stopped")
			return
		case <-ctx.Done():
			slog.Info("context cancelled, stopping polling")
			return
		default:
			// Poll ring buffer with 100ms timeout
			ret := C.poll_ringbuf(m.ringbuf, 100)
			if ret < 0 {
				slog.Error("ring buffer poll error", "ret", ret)
			}
		}
	}
}

//export goHandleHelloEvent
func goHandleHelloEvent(handle C.uintptr_t, data unsafe.Pointer, size C.size_t) C.int {
	if size != C.size_t(unsafe.Sizeof(C.struct_vllm_hello_event{})) {
		return -1
	}

	// Get monitor by handle
	monitor := getMonitor(uintptr(handle))
	if monitor == nil {
		return -1
	}

	event := (*C.struct_vllm_hello_event)(data)

	// Extract event fields
	timestampNs := uint64(event.timestamp_ns)
	eventType := uint32(event.event_type)
	pid := uint32(event.pid)
	tid := uint32(event.tid)
	magic := uint64(event.magic)
	sequence := uint32(event.sequence)

	// Verify event type
	if eventType != C.VLLM_EVENT_TYPE_HELLO {
		return -1
	}

	// Update statistics
	atomic.AddUint64(&monitor.eventsTotal, 1)
	monitor.mu.Lock()
	monitor.lastSequence = sequence
	monitor.lastPID = pid
	monitor.lastMagic = magic
	monitor.lastEventTime = time.Now()
	monitor.mu.Unlock()

	// Update Prometheus metrics
	if monitor.metricsEnabled {
		monitor.eventsCounter.Inc()
		monitor.lastSeqGauge.Set(float64(sequence))
		monitor.lastPIDGauge.Set(float64(pid))
	}

	// Log the event
	slog.Debug("vllm hello event",
		"magic", fmt.Sprintf("0x%x", magic),
		"sequence", sequence,
		"pid", pid,
		"tid", tid,
		"timestamp_ns", timestampNs)

	return 0
}

// Stop stops the hello trace monitor
func (m *VLLMHelloMonitor) Stop() error {
	m.mu.Lock()
	if !m.initialized {
		m.mu.Unlock()
		return nil
	}

	slog.Info("stopping hello trace monitor")

	// Close stop channel if not already closed
	select {
	case <-m.stopCh:
		// Already closed
	default:
		close(m.stopCh)
	}

	m.enabled = false
	m.initialized = false
	m.mu.Unlock()

	// Wait for goroutines with timeout
	done := make(chan struct{})
	go func() {
		m.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		slog.Info("polling loop stopped gracefully")
	case <-time.After(2 * time.Second):
		slog.Warn("polling loop stop timed out")
	}

	// Cleanup BPF resources
	if m.ringbuf != nil {
		C.close_ringbuf(m.ringbuf)
		m.ringbuf = nil
	}

	// Unregister handle
	if m.handle != 0 {
		unregisterMonitor(m.handle)
		m.handle = 0
	}

	if m.uprobeLink != nil {
		C.close_bpf_link(m.uprobeLink)
		m.uprobeLink = nil
	}

	if m.bpfObj != nil {
		C.close_bpf_object(m.bpfObj)
		m.bpfObj = nil
	}

	slog.Info("hello trace monitor stopped", "events_total", atomic.LoadUint64(&m.eventsTotal))

	return nil
}

// GetStatistics returns current statistics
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

// IsEnabled returns whether the monitor is enabled
func (m *VLLMHelloMonitor) IsEnabled() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.enabled
}
