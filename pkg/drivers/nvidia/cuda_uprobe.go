//go:build linux

//go:generate go run github.com/cilium/ebpf/cmd/bpf2go -target amd64 cudaTrace ../../../gpu-ebpf/programs/cuda_runtime_trace.bpf.c -- -I../../../gpu-ebpf/programs -I../../../gpu-ebpf/headers -I../../../gpu-ebpf/libbpf/src/build/usr/include

/*
 * Copyright (c) 2024-2025 loxilb-io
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

/*
 * CUDA Uprobe Monitor: Direct Go Integration with Kernel Ring Buffer
 *
 * This file implements direct consumption of CUDA Runtime API events from
 * kernel uprobes WITHOUT shared memory IPC. Uses cilium/ebpf for:
 * - Loading cuda_runtime_trace.bpf.o
 * - Attaching uprobes to libcudart.so functions
 * - Reading events from kernel ring buffer
 *
 * Implementation notes:
 * - Uses kernel uprobes attached to libcudart.so functions
 * - Streams events through a kernel ring buffer (not HASH maps + IPC)
 * - Direct Go integration via cilium/ebpf (no C IPC layer)
 *
 * Critical Implementation Lessons (from cuda_runtime_monitor.c):
 * 1. func_name specification: Always specify function name explicitly
 * 2. PID -1 for system-wide: Use -1, not 0, for system-wide tracing
 * 3. Symlink resolution: Always resolve symlinks before attaching
 * 4. CUDA version detection: Scan /proc/PID/maps for active CUDA
 * 5. Macro expansion: bpf2go approach avoids C macro issues
 */

// Phase 7 PLUG-05 Plan B (D-04) — relocated from pkg/gpumon/cuda_uprobe.go.
// package rename gpumon -> nvidia; the bpf2go go:generate directive's
// relative paths were rewritten ../../gpu-ebpf -> ../../../gpu-ebpf because
// pkg/drivers/nvidia/ is 3 levels deep vs pkg/gpumon/'s 2 (RESEARCH §10).
// The orchestrator-shared ProcessMetrics type stays in pkg/gpumon and is
// referenced via the `gpumon` import alias.
package nvidia

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cilium/ebpf"
	"github.com/cilium/ebpf/link"
	"github.com/cilium/ebpf/ringbuf"

	"github.com/loxilb-io/loxilb-ebpf-agent/options"
	gpumon "github.com/loxilb-io/loxilb-ebpf-agent/pkg/gpumon"
)

// Package-private indirections enable test injection without changing
// CUDAUprobeMonitor's public surface. Production callers use the real
// implementations; tests in the same package override via assignment +
// t.Cleanup restore (see cuda_uprobe_test.go).
//
// Trust-boundary note (Plan 9.1-03 threat T-09.1-03-01): these vars are
// package-private (lowercase) so a shipped binary cannot accidentally pick
// up a test variant — only same-package code (production + _test.go) can
// reassign them, and _test.go files are excluded from `go build`.
var (
	ebpfLoad         = loadCudaTrace
	ebpfLoadObjects  = loadCudaTraceObjects
	linkOpenExe      = link.OpenExecutable
	ringbufNewReader = ringbuf.NewReader
)

// findProgramByName searches for a program in cudaTracePrograms by name using reflection
func findProgramByName(progs *cudaTracePrograms, name string) *ebpf.Program {
	// Use reflection to iterate over program fields
	// This is needed because bpf2go generates a struct with fields, not a map
	// bpf2go converts SEC("uprobe/cudaMalloc") to field "TraceCudaMallocEntry"
	// bpf2go converts SEC("uretprobe/cudaMalloc") to field "TraceCudaMallocExit"
	// bpf2go converts SEC("tp/sched/sched_process_exit") to field "TraceSchedProcessExit"
	progValue := reflect.ValueOf(*progs)
	progType := progValue.Type()

	// Parse the search name
	var funcName, suffix string
	if strings.HasPrefix(name, "tp/") {
		// Tracepoint: tp/sched/sched_process_exit -> TraceSchedProcessExit
		parts := strings.Split(strings.TrimPrefix(name, "tp/"), "/")
		if len(parts) == 2 {
			// Convert sched_process_exit to SchedProcessExit
			funcName = parts[1]
			// Convert snake_case to CamelCase
			funcParts := strings.Split(funcName, "_")
			funcName = ""
			for _, part := range funcParts {
				funcName += strings.Title(part)
			}
		}
		searchPattern := strings.ToLower("trace" + funcName)

		for i := 0; i < progValue.NumField(); i++ {
			field := progValue.Field(i)
			fieldName := progType.Field(i).Name
			if strings.ToLower(fieldName) == searchPattern {
				if prog, ok := field.Interface().(*ebpf.Program); ok {
					return prog
				}
			}
		}
		return nil
	} else if strings.HasPrefix(name, "uretprobe/") {
		funcName = strings.TrimPrefix(name, "uretprobe/")
		suffix = "Exit"
	} else if strings.HasPrefix(name, "uprobe/") {
		funcName = strings.TrimPrefix(name, "uprobe/")
		suffix = "Entry"
	} else {
		return nil
	}

	// Build expected field name pattern: Trace + FuncName + Entry/Exit
	// Example: cudaMalloc -> TraceCudaMallocEntry
	// Example: cudaDeviceSynchronize -> TraceCudaDeviceSyncEntry (note: bpf2go abbreviates!)
	searchPattern := strings.ToLower("trace" + funcName + suffix)

	// Debug logging for sync functions
	isSync := strings.Contains(funcName, "Synchronize")

	for i := 0; i < progValue.NumField(); i++ {
		field := progValue.Field(i)
		fieldName := progType.Field(i).Name

		// Debug: log potential matches for sync functions
		if isSync && strings.Contains(strings.ToLower(fieldName), "sync") {
			slog.Debug("[CUDA-UPROBE] Checking sync program field",
				"search_pattern", searchPattern,
				"field_name", fieldName,
				"field_lower", strings.ToLower(fieldName),
				"matches", strings.ToLower(fieldName) == searchPattern)
		}

		// Match by comparing lowercase versions
		if strings.ToLower(fieldName) == searchPattern {
			if prog, ok := field.Interface().(*ebpf.Program); ok {
				return prog
			}
		}
	}

	// If not found and it's a sync function, try abbreviated version
	if isSync {
		// bpf2go might abbreviate: cudaDeviceSynchronize -> TraceCudaDeviceSyncEntry
		abbreviated := strings.Replace(funcName, "Synchronize", "Sync", 1)
		abbrevPattern := strings.ToLower("trace" + abbreviated + suffix)

		slog.Debug("[CUDA-UPROBE] Trying abbreviated sync pattern",
			"original_pattern", searchPattern,
			"abbrev_pattern", abbrevPattern)

		for i := 0; i < progValue.NumField(); i++ {
			field := progValue.Field(i)
			fieldName := progType.Field(i).Name

			if strings.ToLower(fieldName) == abbrevPattern {
				if prog, ok := field.Interface().(*ebpf.Program); ok {
					slog.Info("[CUDA-UPROBE] Found sync program with abbreviated name", "field", fieldName)
					return prog
				}
			}
		}
	}

	return nil
}

// attachCounters tracks per-variant uprobe attach success for D-07
// (METRICS-01d). Using atomic.Int32 so the accessor path
// (IsDeviceMonitoringHealthy) doesn't need to take m.mu, which is held
// during ring-buffer drain.
type attachCounters struct {
	launchVariants atomic.Int32 // any cudaLaunchKernel* or cudaGraphLaunch* success
	syncVariants   atomic.Int32 // any cuda*Synchronize success
}

// CUDAUprobeMonitor monitors CUDA Runtime API using kernel uprobes
// This provides direct ring buffer access without shared memory
type CUDAUprobeMonitor struct {
	bpfPath        string   // Path to cuda_runtime_trace.bpf.o (not used with embedded bytecode)
	cudartPath     string   // Primary path to libcudart.so (resolved)
	allCudartPaths []string // All discovered libcudart.so paths (for multi-library support)
	driverLibPath  string   // Resolved path to libcuda.so (Driver API library, Phase 09.7)

	// eBPF resources (generated by bpf2go)
	objs       *cudaTraceObjects // Generated eBPF objects
	links      []link.Link
	ringReader *ringbuf.Reader

	// Event processing
	events     chan *CUDATraceEvent
	eventCount uint64 // atomic counter

	// Aggregated metrics
	processStats map[uint32]*gpumon.CUDAProcessStats
	allocations  map[uint64]*MemAllocInfo // ptr -> alloc info
	mu           sync.RWMutex

	// Lifecycle
	running int64 // atomic
	stopCh  chan struct{}
	wg      sync.WaitGroup

	// Configuration
	ringBufSize  int
	pollInterval time.Duration

	// Status
	initialized bool

	// Phase 2.1 (METRICS-01): symbolizer + top-K LRU for kernel-name resolution
	// and cardinality control. Per-PID state invalidated via Forget/ForgetPID
	// in the CUDAEventProcessExit handler (§Pitfall 5 mitigation).
	symbolizer *kernelSymbolizer
	topK       *kernelTopK
	pendingTTL time.Duration

	// Phase 2.1 (METRICS-01d): per-variant attach counters used by
	// IsDeviceMonitoringHealthy to report honest state to Prometheus.
	// Variants increment independently so a library missing (e.g.) the
	// legacy cudaLaunchKernel symbol still reports "healthy" as long as
	// ptsz variants and ≥1 sync variant attached successfully.
	attached attachCounters
}

// CUDAUprobeConfig configuration for uprobe monitor
type CUDAUprobeConfig struct {
	BPFObjectPath      string        // Path to cuda_runtime_trace.bpf.o
	CUDARTPath         string        // Optional: explicit libcudart.so path
	AdditionalLibPaths []string      // Additional CUDA library paths (PyTorch, TensorFlow, etc.)
	RingBufSize        int           // Ring buffer size (default: 256KB)
	EventChanSize      int           // Event channel buffer size
	PollInterval       time.Duration // Ring buffer poll interval
	// LibSearchPaths is the Tier-2 (built-in) search list used by
	// findCUDARuntimeLibrary when CUDARTPath is empty. Sourced from
	// options.PathsConfig.CUDALibSearchPaths via gpuebpf_linux.go (Phase 5
	// CONF-01). When empty, NewCUDAUprobeMonitor falls back to
	// options.DefaultOptions().Paths.CUDALibSearchPaths.
	LibSearchPaths []string

	// DriverLibPath is the explicit path to libcuda.so (the CUDA Driver API library).
	// When empty, findCUDADriverLibrary() discovers it via /proc/<pid>/maps scan
	// then falls back to /lib/x86_64-linux-gnu/libcuda.so.1 (Ubuntu 24.04).
	// IMPORTANT: Do NOT point at /usr/local/cuda/lib64/stubs/libcuda.so — that is
	// a linker stub, not the real driver library (D-07).
	DriverLibPath string
}

// DefaultCUDAUprobeConfig returns default configuration. Path defaults are
// sourced from options.DefaultOptions().Paths so the CONF-01 PathsConfig is the
// single source of truth (Phase 5 D-04 + D-19 backward-compat).
func DefaultCUDAUprobeConfig() *CUDAUprobeConfig {
	defaults := options.DefaultOptions()
	return &CUDAUprobeConfig{
		BPFObjectPath:  defaults.Paths.CUDAUprobeBPFPath,
		LibSearchPaths: defaults.Paths.CUDALibSearchPaths,
		RingBufSize:    256 * 1024,
		EventChanSize:  4096,
		PollInterval:   10 * time.Millisecond,
	}
}

// CUDA function names to attach uprobes to
var cudaFunctions = []struct {
	name      string
	hasReturn bool // Whether to attach return probe
}{
	// Memory allocation
	{"cudaMalloc", true},
	{"cudaFree", true},
	{"cudaMallocAsync", true},
	{"cudaFreeAsync", true},
	{"cudaMallocHost", true},
	{"cudaFreeHost", true},
	{"cudaMallocManaged", true},
	// Memory operations
	{"cudaMemcpy", true},
	{"cudaMemcpyAsync", true},
	{"cudaMemset", true},
	{"cudaMemsetAsync", true},
	{"cudaMemGetInfo", true},
	// Kernel launch
	// Phase 2.1 D-07: legacy cudaLaunchKernel re-enabled unconditionally.
	// The env-var gate was defensive; per-variant attach counters
	// (attachCounters above) now track attachment success per symbol so a
	// missing legacy symbol simply doesn't increment launchVariants.
	{"cudaLaunchKernel", true},
	//
	// Modern CUDA kernel launch variants (CUDA 11.2+).
	// PyTorch/vLLM primarily use these instead of the legacy cudaLaunchKernel.
	{"cudaLaunchKernel_ptsz", true},    // Per-thread default stream (PyTorch uses this!)
	{"cudaLaunchKernelExC", true},      // Extended configuration
	{"cudaLaunchKernelExC_ptsz", true}, // Extended + per-thread stream
	{"__cudaLaunchKernel", true},       // Internal variant
	{"__cudaLaunchKernel_ptsz", true},  // Internal + per-thread stream
	//
	// CUDA Graph launches (vLLM uses this for optimized inference!)
	// vLLM captures kernels into graphs during warmup, then replays via cudaGraphLaunch
	{"cudaGraphLaunch", true},      // Launch captured CUDA graph
	{"cudaGraphLaunch_ptsz", true}, // Graph launch with per-thread stream
	// Synchronization
	{"cudaDeviceSynchronize", true},
	{"cudaStreamSynchronize", true},
	{"cudaEventSynchronize", true},
	// Device management
	{"cudaSetDevice", true},
	{"cudaGetDevice", true},
}

// NewCUDAUprobeMonitor creates a new uprobe-based CUDA monitor
func NewCUDAUprobeMonitor(config *CUDAUprobeConfig) (*CUDAUprobeMonitor, error) {
	if config == nil {
		config = DefaultCUDAUprobeConfig()
	}

	// Find CUDA runtime library (Critical Lesson #4). Phase 5 CONF-01:
	// Tier-2 search list is sourced from config.LibSearchPaths (which the
	// Linux EBPF monitor populates from options.PathsConfig.CUDALibSearchPaths).
	cudartPath := config.CUDARTPath
	if cudartPath == "" {
		var err error
		cudartPath, err = findCUDARuntimeLibrary(config.LibSearchPaths)
		if err != nil {
			return nil, fmt.Errorf("CUDA runtime not found: %v", err)
		}
	}

	// Resolve symlinks (Critical Lesson #3)
	realPath, err := filepath.EvalSymlinks(cudartPath)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve symlink %s: %v", cudartPath, err)
	}

	slog.Info("[CUDA-UPROBE] Initializing uprobe monitor",
		"cudart_path", cudartPath,
		"resolved", realPath,
		"bpf_path", config.BPFObjectPath)

	slog.Info("legacy cudaLaunchKernel uprobe enabled (D-07)",
		"note", "per-variant attach counter reports honest state if symbol is missing")

	// Discover ALL CUDA runtime libraries (system + PyTorch + TensorFlow + etc.)
	allCudartPaths := discoverAllCUDARuntimeLibraries(realPath, config.AdditionalLibPaths)
	if len(allCudartPaths) > 1 {
		slog.Info("[CUDA-UPROBE] Discovered multiple CUDA runtime libraries (will attach to all)",
			"primary", realPath,
			"additional", len(allCudartPaths)-1,
			"all_paths", allCudartPaths)
	} else {
		slog.Info("[CUDA-UPROBE] Using single CUDA runtime library", "path", realPath)
	}

	// Discover CUDA Driver API library (libcuda.so) for Driver API uprobes (D-01/D-02).
	// Non-fatal: if not found, attachDriverAPIUprobes() will log Warn and skip.
	driverLibPath := config.DriverLibPath
	if driverLibPath == "" {
		if found, err := findCUDADriverLibrary(); err == nil {
			driverLibPath = found
		} else {
			slog.Warn("[CUDA-UPROBE] CUDA Driver API library not found, Driver API uprobes disabled",
				"error", err.Error())
		}
	}
	if driverLibPath != "" {
		if resolvedDriver, err := filepath.EvalSymlinks(driverLibPath); err != nil {
			slog.Warn("[CUDA-UPROBE] Failed to resolve Driver API library symlink",
				"path", driverLibPath, "error", err.Error())
		} else {
			driverLibPath = resolvedDriver
		}
	}

	mon := &CUDAUprobeMonitor{
		bpfPath:        config.BPFObjectPath,
		cudartPath:     realPath,       // Primary path
		allCudartPaths: allCudartPaths, // All discovered paths for multi-attach
		driverLibPath:  driverLibPath,  // Driver API library (Phase 09.7)
		events:         make(chan *CUDATraceEvent, config.EventChanSize),
		processStats:   make(map[uint32]*gpumon.CUDAProcessStats),
		allocations:    make(map[uint64]*MemAllocInfo),
		stopCh:         make(chan struct{}),
		ringBufSize:    config.RingBufSize,
		pollInterval:   config.PollInterval,
		links:          make([]link.Link, 0),
	}

	// Store all discovered paths for multi-attach
	mon.allCudartPaths = allCudartPaths

	return mon, nil
}

// ConfigureKernelMetrics wires the Phase 2.1 symbolizer + top-K LRU into the
// monitor. Called once by ebpfMonitorImpl after the monitor is constructed.
// Idempotent: subsequent calls overwrite the state.
//
// Defaults (per D-12 / D-04): topK=128, pendingTTL=30s. Non-positive values
// fall back to those defaults. The symbolizer per-PID bound is set to topK*4
// per RESEARCH.md §Pitfall 7 sizing guidance.
func (m *CUDAUprobeMonitor) ConfigureKernelMetrics(topK int, pendingTTL time.Duration) {
	if topK <= 0 {
		topK = 128
	}
	if pendingTTL <= 0 {
		pendingTTL = 30 * time.Second
	}
	m.symbolizer = newKernelSymbolizer(topK * 4)
	m.topK = newKernelTopK(topK)
	m.pendingTTL = pendingTTL
}

// Start begins monitoring CUDA operations
func (m *CUDAUprobeMonitor) Start(ctx context.Context) error {
	if !atomic.CompareAndSwapInt64(&m.running, 0, 1) {
		return fmt.Errorf("CUDA uprobe monitor already running")
	}

	slog.Info("[CUDA-UPROBE] Starting monitor", "cudart", m.cudartPath)

	// Load eBPF collection from compiled object file
	if err := m.loadEBPF(); err != nil {
		atomic.StoreInt64(&m.running, 0)
		return fmt.Errorf("failed to load eBPF program: %v", err)
	}

	// Attach uprobes to CUDA functions
	if err := m.attachUprobes(); err != nil {
		m.cleanup()
		atomic.StoreInt64(&m.running, 0)
		return fmt.Errorf("failed to attach uprobes: %v", err)
	}

	// Attach Driver API uprobes (libcuda.so) — non-fatal per D-01.
	// Failure here does not prevent the Runtime API probes from working.
	if err := m.attachDriverAPIUprobes(); err != nil {
		slog.Warn("[CUDA-UPROBE] Driver API uprobe attachment failed (non-fatal)",
			"error", err.Error())
	}

	// Attach tracepoint for process exit detection
	if err := m.attachProcessExitTracepoint(); err != nil {
		slog.Warn("[CUDA-UPROBE] Failed to attach process exit tracepoint, cleanup will be manual", "error", err.Error())
		// Non-fatal - we can still continue with uprobes
	}

	// Create ring buffer reader
	if err := m.createRingBufferReader(); err != nil {
		m.cleanup()
		atomic.StoreInt64(&m.running, 0)
		return fmt.Errorf("failed to create ring buffer reader: %v", err)
	}

	m.initialized = true

	// Start ring buffer polling loop
	m.wg.Add(1)
	go m.ringBufferPollLoop(ctx)

	// Start event processing loop
	m.wg.Add(1)
	go m.eventProcessingLoop(ctx)

	slog.Info("[CUDA-UPROBE] Monitor started successfully", "functions", len(m.links))
	return nil
}

// loadEBPF loads the eBPF collection using generated bpf2go code
func (m *CUDAUprobeMonitor) loadEBPF() error {
	// Load collection spec from embedded bytecode (generated by bpf2go).
	// Indirected via package-private `ebpfLoad` var so tests can inject
	// failure paths without touching the bpf2go-generated symbol.
	spec, err := ebpfLoad()
	if err != nil {
		return fmt.Errorf("failed to load eBPF spec: %v", err)
	}

	// Load and assign to generated objects struct. Indirected via
	// `ebpfLoadObjects` for the same test-injection reason.
	var objs cudaTraceObjects
	if err := ebpfLoadObjects(&objs, nil); err != nil {
		return fmt.Errorf("failed to load eBPF objects: %v", err)
	}

	m.objs = &objs

	// Log available program names for debugging
	programNames := []string{}
	val := reflect.ValueOf(m.objs.cudaTracePrograms)
	typ := val.Type()
	for i := 0; i < val.NumField(); i++ {
		field := typ.Field(i)
		if prog := val.Field(i).Interface().(*ebpf.Program); prog != nil {
			programNames = append(programNames, field.Name)
		}
	}
	slog.Debug("[CUDA-UPROBE] eBPF collection loaded",
		"programs", len(spec.Programs),
		"program_names", programNames[:min(10, len(programNames))], // First 10 for brevity
		"total_programs", len(programNames))
	return nil
}

// attachUprobes attaches uprobes to CUDA runtime functions in ALL discovered libraries
func (m *CUDAUprobeMonitor) attachUprobes() error {
	// Use all discovered paths, or fallback to primary path
	targetPaths := m.allCudartPaths
	if len(targetPaths) == 0 {
		targetPaths = []string{m.cudartPath}
	}

	slog.Info("[CUDA-UPROBE] Attaching uprobes to CUDA runtime libraries",
		"libraries", len(targetPaths),
		"paths", targetPaths)

	totalAttached := 0
	libraryStats := make(map[string]int) // library -> successful attach count

	for _, cudartPath := range targetPaths {
		// Open executable for uprobe attachment. Indirected via
		// `linkOpenExe` so tests can simulate open failures without
		// requiring a real ELF library on disk.
		ex, err := linkOpenExe(cudartPath)
		if err != nil {
			slog.Warn("[CUDA-UPROBE] Failed to open executable, skipping",
				"library", cudartPath, "error", err.Error())
			continue
		}

		attachedForLib := 0
		failedFunctions := []string{}
		syncFailed := false

		slog.Debug("[CUDA-UPROBE] Starting uprobe attachment", "cudart_path", cudartPath)

		for _, fn := range cudaFunctions {
			functionFailed := false

			// Attach entry probe
			entryProgName := fmt.Sprintf("uprobe/%s", fn.name)
			if prog := findProgramByName(&m.objs.cudaTracePrograms, entryProgName); prog != nil {
				l, err := ex.Uprobe(fn.name, prog, nil)
				if err != nil {
					slog.Debug("[CUDA-UPROBE] Failed to attach entry uprobe (function may not exist in this library)",
						"function", fn.name,
						"library", cudartPath,
						"error", err.Error())
					functionFailed = true

					// Track if sync functions failed
					if strings.Contains(fn.name, "Synchronize") {
						syncFailed = true
					}
					failedFunctions = append(failedFunctions, fn.name)
					continue
				}
				m.links = append(m.links, l)
				attachedForLib++
				// Phase 2.1 D-07: per-variant attach counter
				switch {
				case strings.Contains(fn.name, "LaunchKernel") || strings.Contains(fn.name, "GraphLaunch"):
					m.attached.launchVariants.Add(1)
				case strings.Contains(fn.name, "Synchronize"):
					m.attached.syncVariants.Add(1)
				}
				slog.Debug("[CUDA-UPROBE] Attached entry uprobe",
					"function", fn.name,
					"library", cudartPath)
			} else {
				slog.Debug("[CUDA-UPROBE] Entry program not found in eBPF object", "program", entryProgName)
			}

			// Attach return probe if needed
			if fn.hasReturn && !functionFailed {
				retProgName := fmt.Sprintf("uretprobe/%s", fn.name)
				if prog := findProgramByName(&m.objs.cudaTracePrograms, retProgName); prog != nil {
					l, err := ex.Uretprobe(fn.name, prog, nil)
					if err != nil {
						slog.Debug("[CUDA-UPROBE] Failed to attach return uprobe",
							"function", fn.name,
							"library", cudartPath,
							"error", err.Error())
						continue
					}
					m.links = append(m.links, l)
					attachedForLib++
					// Phase 2.1 D-07: per-variant attach counter — same logic as entry probe.
					switch {
					case strings.Contains(fn.name, "LaunchKernel") || strings.Contains(fn.name, "GraphLaunch"):
						m.attached.launchVariants.Add(1)
					case strings.Contains(fn.name, "Synchronize"):
						m.attached.syncVariants.Add(1)
					}
					slog.Debug("[CUDA-UPROBE] Attached return uprobe",
						"function", fn.name,
						"library", cudartPath)
				}
			}
		}

		if attachedForLib > 0 {
			libraryStats[cudartPath] = attachedForLib
			totalAttached += attachedForLib
			slog.Info("[CUDA-UPROBE] Uprobes attached to library",
				"library", cudartPath,
				"attached", attachedForLib,
				"failed", len(failedFunctions))
		} else {
			slog.Warn("[CUDA-UPROBE] No uprobes attached to library", "library", cudartPath)
		}

		if syncFailed {
			slog.Warn("[CUDA-UPROBE] Some sync uprobes failed",
				"library", cudartPath,
				"failed_functions", failedFunctions)
		}
	}

	if totalAttached == 0 {
		return fmt.Errorf("no uprobes attached to any library - check BPF program names and library paths")
	}

	slog.Info("[CUDA-UPROBE] Successfully attached uprobes to multiple CUDA libraries",
		"total_probes", totalAttached,
		"libraries", len(libraryStats),
		"stats", libraryStats)

	return nil
}

// attachDriverAPIUprobes attaches uprobes to the CUDA Driver API symbols in libcuda.so.
// These are separate from the Runtime API probes in attachUprobes() because they target
// a different library. Non-fatal: symbol-not-found for any individual function logs Warn
// and continues. If driverLibPath is empty (library not found during init), returns nil
// immediately (Warn already emitted during discovery).
func (m *CUDAUprobeMonitor) attachDriverAPIUprobes() error {
	if m.driverLibPath == "" {
		slog.Warn("[CUDA-UPROBE] Driver API uprobes skipped: libcuda.so path not resolved")
		return nil
	}

	slog.Info("[CUDA-UPROBE] Attaching Driver API uprobes", "libcuda", m.driverLibPath)

	ex, err := linkOpenExe(m.driverLibPath)
	if err != nil {
		slog.Warn("[CUDA-UPROBE] Failed to open libcuda.so for Driver API uprobes",
			"path", m.driverLibPath, "error", err.Error())
		return nil // non-fatal per D-01
	}

	// driverProbes defines the Driver API symbols to attach.
	// Direct field access avoids the findProgramByName underscore-mismatch
	// with _v2 suffix (bpf2go normalizes underscores in program names).
	type driverProbe struct {
		symbol  string
		prog    *ebpf.Program
		isEntry bool // true=uprobe, false=uretprobe
	}

	probes := []driverProbe{
		{"cuMemAlloc_v2", m.objs.cudaTracePrograms.TraceCuMemAllocV2Entry, true},
		{"cuMemAlloc_v2", m.objs.cudaTracePrograms.TraceCuMemAllocV2Exit, false},
		{"cuMemFree_v2", m.objs.cudaTracePrograms.TraceCuMemFreeV2Entry, true},
		{"cuMemAllocManaged", m.objs.cudaTracePrograms.TraceCuMemAllocManagedEntry, true},
		{"cuMemAllocManaged", m.objs.cudaTracePrograms.TraceCuMemAllocManagedExit, false},
	}

	attached := 0
	for _, p := range probes {
		if p.prog == nil {
			slog.Warn("[CUDA-UPROBE] Driver API BPF program nil (bpf2go field not found)",
				"symbol", p.symbol, "is_entry", p.isEntry)
			continue
		}
		var (
			l   link.Link
			err error
		)
		if p.isEntry {
			l, err = ex.Uprobe(p.symbol, p.prog, nil)
		} else {
			l, err = ex.Uretprobe(p.symbol, p.prog, nil)
		}
		if err != nil {
			slog.Warn("[CUDA-UPROBE] Failed to attach Driver API uprobe (symbol may not exist in this libcuda.so build)",
				"symbol", p.symbol, "is_entry", p.isEntry, "error", err.Error())
			continue // non-fatal per D-01
		}
		m.links = append(m.links, l)
		attached++
		slog.Debug("[CUDA-UPROBE] Attached Driver API uprobe",
			"symbol", p.symbol, "is_entry", p.isEntry, "libcuda", m.driverLibPath)
	}

	slog.Info("[CUDA-UPROBE] Driver API uprobe attachment complete",
		"attached", attached, "total", len(probes), "libcuda", m.driverLibPath)

	return nil
}

// attachProcessExitTracepoint attaches to sched_process_exit tracepoint for automatic cleanup
func (m *CUDAUprobeMonitor) attachProcessExitTracepoint() error {
	// Find the tracepoint program
	prog := findProgramByName(&m.objs.cudaTracePrograms, "tp/sched/sched_process_exit")
	if prog == nil {
		return fmt.Errorf("sched_process_exit tracepoint program not found in eBPF object")
	}

	// Attach the tracepoint
	l, err := link.Tracepoint("sched", "sched_process_exit", prog, nil)
	if err != nil {
		return fmt.Errorf("failed to attach sched_process_exit tracepoint: %v", err)
	}

	m.links = append(m.links, l)
	slog.Info("[CUDA-UPROBE] Attached sched_process_exit tracepoint for automatic cleanup")
	return nil
}

// createRingBufferReader creates a reader for the ring buffer map
func (m *CUDAUprobeMonitor) createRingBufferReader() error {
	// Get the events ring buffer map from generated objects
	eventsMap := m.objs.cudaTraceMaps.Events
	if eventsMap == nil {
		return fmt.Errorf("events ring buffer map not found in generated objects")
	}

	// Indirected via `ringbufNewReader` so tests can swap in a fake
	// reader that returns sentinel errors / canned records.
	reader, err := ringbufNewReader(eventsMap)
	if err != nil {
		return fmt.Errorf("failed to create ring buffer reader: %v", err)
	}

	m.ringReader = reader
	slog.Debug("[CUDA-UPROBE] Ring buffer reader created")
	return nil
}

// ringBufferPollLoop continuously reads events from the ring buffer
func (m *CUDAUprobeMonitor) ringBufferPollLoop(ctx context.Context) {
	defer m.wg.Done()

	slog.Info("[CUDA-UPROBE] Ring buffer poll loop started")

	var consecutiveErrors int
	var lastErrorTime time.Time

	for {
		select {
		case <-ctx.Done():
			slog.Info("[CUDA-UPROBE] Context cancelled, stopping ring buffer poll")
			return
		case <-m.stopCh:
			slog.Info("[CUDA-UPROBE] Stop signal received, stopping ring buffer poll")
			return
		default:
			// Read from ring buffer with timeout
			record, err := m.ringReader.Read()
			if err != nil {
				if errors.Is(err, ringbuf.ErrClosed) {
					slog.Info("[CUDA-UPROBE] Ring buffer closed")
					return
				}
				// WR-01 (07-REVIEW.md): bound non-ErrClosed errors. Tolerate
				// short bursts; on a sustained storm, log and terminate the loop
				// rather than spinning at 100% CPU with zero diagnostics.
				if time.Since(lastErrorTime) > time.Second {
					consecutiveErrors = 0
				}
				consecutiveErrors++
				lastErrorTime = time.Now()
				if consecutiveErrors > 10 {
					slog.Error("[CUDA-UPROBE] ring buffer reader: sustained error storm, stopping poll loop",
						"error", err.Error(), "consecutive_errors", consecutiveErrors)
					return
				}
				slog.Warn("[CUDA-UPROBE] ring buffer read error, backing off",
					"error", err.Error(), "consecutive_errors", consecutiveErrors)
				time.Sleep(50 * time.Millisecond)
				continue
			}
			consecutiveErrors = 0

			// slog has no Trace level; downgrade to Debug per Phase 2 D-04.
			slog.Debug("[CUDA-UPROBE] Received ring buffer event", "size", len(record.RawSample))

			// Parse the event
			event, err := parseEventFromBytes(record.RawSample)
			if err != nil {
				slog.Warn("[CUDA-UPROBE] Failed to parse event", "error", err.Error())
				continue
			}

			// Log raw event type for debugging sync issues. Highlight sync
			// events with an extra is_sync attr at Warn level; non-sync events
			// log at Debug.
			if uint32(event.Header.EventType) >= 30 && uint32(event.Header.EventType) <= 32 {
				slog.Warn("[CUDA-UPROBE] Sync event from ring buffer",
					"type", event.Header.EventType,
					"type_int", uint32(event.Header.EventType),
					"pid", event.Header.PID,
					"tid", event.Header.TID,
					"is_sync", true)
			} else {
				slog.Debug("[CUDA-UPROBE] Parsed CUDA event",
					"type", event.Header.EventType,
					"type_int", uint32(event.Header.EventType),
					"pid", event.Header.PID,
					"tid", event.Header.TID)
			}

			// Send to processing channel
			select {
			case m.events <- event:
				// Event queued successfully
			default:
				// Channel full, drop event
				slog.Warn("[CUDA-UPROBE] Event channel full, dropping event")
			}
		}
	}
}

// eventProcessingLoop processes incoming events
func (m *CUDAUprobeMonitor) eventProcessingLoop(ctx context.Context) {
	defer m.wg.Done()

	slog.Info("[CUDA-UPROBE] Event processing loop started")

	for {
		select {
		case <-ctx.Done():
			slog.Info("[CUDA-UPROBE] Context cancelled, stopping event processing")
			return
		case <-m.stopCh:
			slog.Info("[CUDA-UPROBE] Stop signal received, stopping event processing")
			return
		case event, ok := <-m.events:
			if !ok {
				return
			}
			m.processEvent(event)
		}
	}
}

// processEvent handles a single GPU trace event
func (m *CUDAUprobeMonitor) processEvent(event *CUDATraceEvent) {
	atomic.AddUint64(&m.eventCount, 1)

	// Log ALL events at debug level for debugging. Sync events get extra
	// attrs (duration_ns, stream) and emit at Warn level; everything else at
	// Debug.
	if event.Header.EventType == CUDAEventDeviceSync ||
		event.Header.EventType == CUDAEventStreamSync ||
		event.Header.EventType == CUDAEventEventSync {
		slog.Warn("[CUDA-UPROBE] SYNC EVENT DETECTED",
			"event_type", event.Header.EventType,
			"event_type_int", uint32(event.Header.EventType),
			"pid", event.Header.PID,
			"tid", event.Header.TID,
			"total", atomic.LoadUint64(&m.eventCount),
			"duration_ns", event.Sync.DurationNs,
			"stream", event.Sync.Stream)
	} else {
		slog.Debug("[CUDA-UPROBE] Processing event",
			"event_type", event.Header.EventType,
			"event_type_int", uint32(event.Header.EventType),
			"pid", event.Header.PID,
			"tid", event.Header.TID,
			"total", atomic.LoadUint64(&m.eventCount))
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	// Get or create process stats
	stats, ok := m.processStats[event.Header.PID]
	if !ok {
		stats = &gpumon.CUDAProcessStats{
			PID:      event.Header.PID,
			DeviceID: event.Header.DeviceID,
		}
		m.processStats[event.Header.PID] = stats
	}
	stats.LastUpdateNs = event.Header.TimestampNs

	// Process by event type
	switch event.Header.EventType {
	case CUDAEventProcessExit:
		// Process terminated - clean up all its data
		slog.Info("[CUDA-UPROBE] Process exit detected via eBPF, cleaning up metrics",
			"pid", event.Header.PID,
			"device_id", event.Header.DeviceID,
			"active_alloc_bytes", stats.ActiveAllocBytes,
			"alloc_count", stats.AllocCount,
			"free_count", stats.FreeCount)

		// Remove process stats
		delete(m.processStats, event.Header.PID)

		// Clean up all allocations from this process
		orphanedAllocs := make([]uint64, 0)
		for ptr, info := range m.allocations {
			if info.PID == event.Header.PID {
				orphanedAllocs = append(orphanedAllocs, ptr)
			}
		}
		for _, ptr := range orphanedAllocs {
			delete(m.allocations, ptr)
		}

		if len(orphanedAllocs) > 0 {
			slog.Info("[CUDA-UPROBE] Cleaned up orphaned allocations",
				"pid", event.Header.PID,
				"cleaned_allocs", len(orphanedAllocs))
		}

		// Phase 2.1 §Pitfall 5: PID reuse hygiene. Drop symbolizer cache +
		// top-K LRU state so a later process re-using the PID starts with a
		// clean namespace.
		if m.symbolizer != nil {
			m.symbolizer.Forget(event.Header.PID)
		}
		if m.topK != nil {
			m.topK.ForgetPID(event.Header.PID)
		}

		// Early return - don't process further
		return

	case CUDAEventMalloc, CUDAEventMallocAsync, CUDAEventMallocHost:
		stats.AllocCount++
		stats.TotalAllocBytes += event.Memory.Size
		stats.ActiveAllocBytes += event.Memory.Size

		// Track allocation for leak detection
		if event.Memory.Ptr != 0 {
			m.allocations[event.Memory.Ptr] = &MemAllocInfo{
				Size:      event.Memory.Size,
				Timestamp: event.Header.TimestampNs,
				PID:       event.Header.PID,
				TID:       event.Header.TID,
				DeviceID:  event.Header.DeviceID,
			}
		}

	case CUDAEventFree, CUDAEventFreeAsync, CUDAEventFreeHost:
		stats.FreeCount++
		if info, exists := m.allocations[event.Memory.Ptr]; exists {
			stats.TotalFreeBytes += info.Size
			if stats.ActiveAllocBytes >= info.Size {
				stats.ActiveAllocBytes -= info.Size
			}
			delete(m.allocations, event.Memory.Ptr)
		}

	case CUDAEventMemcpy, CUDAEventMemcpyAsync:
		switch CUDAMemcpyKind(event.Memcpy.Kind) {
		case CUDAMemcpyHostToDevice:
			stats.MemcpyH2DBytes += event.Memcpy.Count
		case CUDAMemcpyDeviceToHost:
			stats.MemcpyD2HBytes += event.Memcpy.Count
		case CUDAMemcpyDeviceToDevice:
			stats.MemcpyD2DBytes += event.Memcpy.Count
		}

	case CUDAEventKernelLaunch:
		stats.KernelLaunchCount++

	case CUDAEventDeviceSync, CUDAEventStreamSync, CUDAEventEventSync:
		stats.SyncCount++
		stats.TotalSyncDurationNs += event.Sync.DurationNs
	}
}

// GetProcessStats returns aggregated process statistics
func (m *CUDAUprobeMonitor) GetProcessStats() map[uint32]*gpumon.ProcessMetrics {
	m.mu.RLock()
	defer m.mu.RUnlock()

	result := make(map[uint32]*gpumon.ProcessMetrics, len(m.processStats))
	for pid, stats := range m.processStats {
		result[pid] = &gpumon.ProcessMetrics{
			PID:                pid,
			GPUMemoryAllocated: stats.ActiveAllocBytes,
			KernelLaunches:     stats.KernelLaunchCount,
			GPUDeviceID:        int(stats.DeviceID),
			LastUpdate:         time.Unix(0, int64(stats.LastUpdateNs)),
		}
	}
	return result
}

// GetCUDAProcessStats returns detailed CUDA process statistics
func (m *CUDAUprobeMonitor) GetCUDAProcessStats() map[uint32]*gpumon.CUDAProcessStats {
	m.mu.RLock()
	defer m.mu.RUnlock()

	result := make(map[uint32]*gpumon.CUDAProcessStats, len(m.processStats))
	for pid, stats := range m.processStats {
		statsCopy := *stats
		result[pid] = &statsCopy
	}
	return result
}

// GetActiveAllocations returns current memory allocations
func (m *CUDAUprobeMonitor) GetActiveAllocations() map[uint64]*MemAllocInfo {
	m.mu.RLock()
	defer m.mu.RUnlock()

	result := make(map[uint64]*MemAllocInfo, len(m.allocations))
	for ptr, info := range m.allocations {
		infoCopy := *info
		result[ptr] = &infoCopy
	}
	return result
}

// GetEventCount returns total events processed
func (m *CUDAUprobeMonitor) GetEventCount() uint64 {
	return atomic.LoadUint64(&m.eventCount)
}

// IsInitialized returns whether the monitor is fully initialized
func (m *CUDAUprobeMonitor) IsInitialized() bool {
	return m.initialized
}

// IsDeviceMonitoringHealthy reports whether the monitor has (a) finished
// initialization AND (b) attached at least one launch-variant uprobe AND
// (c) attached at least one sync-variant uprobe. Feeds METRICS-01d via
// ebpfMonitorImpl.IsDeviceMonitoringEnabled (gpuebpf_linux.go).
//
// Using per-variant counters rather than a monolithic "attached" bool
// catches the common failure mode where the BPF object loads and some
// probes attach but key launch or sync uprobes were missing from the
// target libcudart (e.g., CUDA version mismatch or stripped binary).
func (m *CUDAUprobeMonitor) IsDeviceMonitoringHealthy() bool {
	return m.initialized &&
		m.attached.launchVariants.Load() > 0 &&
		m.attached.syncVariants.Load() > 0
}

// Stop halts the monitor.
//
// F-01 fix (Phase 8 testbed): the previous ordering — close(stopCh) → wg.Wait()
// → cleanup() — deadlocked because ringBufferPollLoop is blocked inside
// m.ringReader.Read(), a synchronous call that only returns on the next event
// arrival OR when the reader is explicitly closed. At shutdown with no CUDA
// activity, Read() blocks indefinitely; wg.Wait() then blocks for the full 10s
// top-level shutdown timeout (Phase 6 PROD-01 SLO breach).
//
// Correct order:
//  1. signal stopCh (defensive; the poll loop's outer select still races
//     against Read(), but if it's not currently in Read() it'll see this)
//  2. close the ring buffer reader → Read() returns ringbuf.ErrClosed → the
//     poll loop's err-path exits cleanly
//  3. wait on the wg with a 2s safety bound (matches vllm_hello_monitor.go's
//     pattern from F-05 part A)
//  4. tear down remaining resources via cleanup()
func (m *CUDAUprobeMonitor) Stop() {
	if !atomic.CompareAndSwapInt64(&m.running, 1, 0) {
		return
	}

	slog.Info("[CUDA-UPROBE] Stopping monitor")

	// 1) Defensive signal — wakes goroutines whose loop body is in the outer
	//    select rather than Read().
	close(m.stopCh)

	// 2) Unblock ringReader.Read() so the poll loop can exit.
	if m.ringReader != nil {
		_ = m.ringReader.Close()
		m.ringReader = nil
	}

	// 3) Bounded wait on the goroutines.
	done := make(chan struct{})
	go func() {
		m.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		slog.Info("[CUDA-UPROBE] All goroutines exited cleanly")
	case <-time.After(2 * time.Second):
		slog.Warn("[CUDA-UPROBE] Goroutines did not exit within 2s safety bound — proceeding to cleanup")
	}

	// 4) Release uprobe links + eBPF objects.
	m.cleanup()
}

// cleanup releases all eBPF resources.
//
// F-01 fix part 2 (Phase 8 testbed): the uprobe-link detach loop runs with
// bounded concurrency + a 1 s outer deadline. Sequential link.Close blocks
// ~50-100 ms per detach under uprobe-event-load (in-flight uprobe
// executions drain before detach returns); with 80-110 attached links
// across multi-libcudart discovery, the previous sequential loop pushed
// agent shutdown past its 10 s outer bound when F-08B enabled real event
// flow. Parallel close brings worst-case wall time from ~6 s to <200 ms.
func (m *CUDAUprobeMonitor) cleanup() {
	cleanT0 := time.Now()

	// Close ring buffer reader first
	if m.ringReader != nil {
		m.ringReader.Close()
		m.ringReader = nil
	}

	// Detach all uprobe links — parallel fan-out, 1 s outer deadline.
	// link.Close is goroutine-safe in cilium/ebpf; concurrency cap of 16
	// limits fd pressure during shutdown.
	linksT0 := time.Now()
	closed := closeLinksParallel(m.links, 16, time.Second)
	slog.Info("[CUDA-UPROBE] Uprobe links closed",
		"total", len(m.links),
		"closed", closed,
		"elapsed_ms", time.Since(linksT0).Milliseconds())
	m.links = nil

	// Close eBPF collection
	if m.objs != nil {
		m.objs.Close()
		m.objs = nil
	}

	m.initialized = false
	slog.Info("[CUDA-UPROBE] Cleanup complete",
		"total_cleanup_ms", time.Since(cleanT0).Milliseconds())
}

// closeLinksParallel detaches a slice of BPF links with bounded concurrency
// and an outer deadline. See pkg/aimon/vllm/vllm_marker_monitor.go's
// closeLinksConcurrent for the full rationale — both packages need the
// same shutdown discipline; the helper is duplicated rather than imported
// because pkg/drivers/nvidia must not depend on pkg/aimon/vllm (the
// dependency arrow points the other way through the orchestrator).
//
// F-01 fix part 2 (Phase 8 testbed).
func closeLinksParallel(links []link.Link, maxConcurrency int, deadline time.Duration) int {
	if len(links) == 0 {
		return 0
	}
	if maxConcurrency <= 0 {
		maxConcurrency = 16
	}
	sem := make(chan struct{}, maxConcurrency)
	var wg sync.WaitGroup
	var closed atomic.Int64
	for _, l := range links {
		if l == nil {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(lk link.Link) {
			defer wg.Done()
			defer func() { <-sem }()
			_ = lk.Close()
			closed.Add(1)
		}(l)
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(deadline):
		// Force-return; remaining closes complete in background.
	}
	return int(closed.Load())
}

// Close releases all resources
func (m *CUDAUprobeMonitor) Close() error {
	m.Stop()
	return nil
}

// findCUDARuntimeLibrary locates libcudart.so. The searchPaths argument is the
// Tier-2 built-in list (Phase 5 CONF-01: sourced from options.PathsConfig);
// when empty, falls back to options.DefaultOptions().Paths.CUDALibSearchPaths
// so callers without an opts handle still get the verbatim D-19 default list.
// Tier-3 /proc/<pid>/maps scan (scanProcMapsForCUDART) is unchanged.
func findCUDARuntimeLibrary(searchPaths []string) (string, error) {
	// Check CUDA toolkit paths first (prioritize newer versions). The list
	// order is meaningful — version-specific paths come BEFORE generic
	// /usr/local/cuda to avoid wrong symlinks.
	if len(searchPaths) == 0 {
		searchPaths = options.DefaultOptions().Paths.CUDALibSearchPaths
	}

	for _, path := range searchPaths {
		if _, err := os.Stat(path); err == nil {
			slog.Info("[CUDA-UPROBE] Found CUDA runtime at standard path", "path", path)
			return path, nil
		}
	}

	// Scan running CUDA processes (Critical Lesson #4)
	cudartPath, err := scanProcMapsForCUDART()
	if err == nil && cudartPath != "" {
		slog.Debug("[CUDA-UPROBE] Found CUDA runtime from running process", "path", cudartPath)
		return cudartPath, nil
	}

	return "", fmt.Errorf("libcudart.so not found in standard paths or running processes")
}

// findCUDADriverLibrary locates the real libcuda.so (CUDA Driver API).
// Discovery order (D-02):
//  1. /proc/<pid>/maps scan — finds the library from any live CUDA process
//  2. Hard fallback: well-known Ubuntu 24.04 paths (confirmed via nm on ep1)
//
// DO NOT use /usr/local/cuda/lib64/stubs/libcuda.so — that is a linker stub,
// not the real driver library (D-07).
func findCUDADriverLibrary() (string, error) {
	// Tier 1: /proc/<pid>/maps scan for any process with libcuda.so loaded
	driverPath, err := scanProcMapsForCUDADriver()
	if err == nil && driverPath != "" {
		slog.Info("[CUDA-UPROBE] Found CUDA Driver API library from running process", "path", driverPath)
		return driverPath, nil
	}

	// Tier 2: Known paths (Ubuntu 24.04 primary is /lib/x86_64-linux-gnu/, not /usr/lib/)
	fallbacks := []string{
		"/lib/x86_64-linux-gnu/libcuda.so.1",
		"/lib/x86_64-linux-gnu/libcuda.so",
		"/usr/lib/x86_64-linux-gnu/libcuda.so.1",
		"/usr/lib/x86_64-linux-gnu/libcuda.so",
		"/usr/lib64/libcuda.so.1",
		"/usr/lib64/libcuda.so",
	}
	for _, p := range fallbacks {
		if _, err := os.Stat(p); err == nil {
			slog.Info("[CUDA-UPROBE] Found CUDA Driver API library at fallback path", "path", p)
			return p, nil
		}
	}

	return "", fmt.Errorf("libcuda.so not found via /proc/maps scan or fallback paths %v", fallbacks)
}

// scanProcMapsForCUDADriver scans /proc/<pid>/maps for loaded libcuda.so (Driver API).
// Parallel to scanProcMapsForCUDART but matches libcuda.so (NOT libcudart.so).
// Excludes the CUDA toolkit stub (/stubs/libcuda.so) per D-07.
func scanProcMapsForCUDADriver() (string, error) {
	procDir, err := os.Open("/proc")
	if err != nil {
		return "", err
	}
	defer procDir.Close()

	entries, err := procDir.Readdirnames(-1)
	if err != nil {
		return "", err
	}

	// Match libcuda.so but NOT libcudart.so
	driverPattern := regexp.MustCompile(`/libcuda\.so[.\d]*$`)

	for _, entry := range entries {
		if !isPIDDir(entry) {
			continue
		}
		mapsPath := filepath.Join("/proc", entry, "maps")
		file, err := os.Open(mapsPath)
		if err != nil {
			continue
		}

		scanner := bufio.NewScanner(file)
		found := ""
		for scanner.Scan() {
			line := scanner.Text()
			fields := strings.Fields(line)
			if len(fields) < 6 {
				continue
			}
			pathname := fields[len(fields)-1]
			if driverPattern.MatchString(pathname) && !strings.Contains(pathname, "stubs") {
				found = pathname
				break
			}
		}
		file.Close()

		if found != "" {
			return found, nil
		}
	}

	return "", fmt.Errorf("no process with libcuda.so found in /proc/maps")
}

// scanProcMapsForCUDART scans /proc/<pid>/maps for loaded libcudart.so
func scanProcMapsForCUDART() (string, error) {
	procDir, err := os.Open("/proc")
	if err != nil {
		return "", err
	}
	defer procDir.Close()

	entries, err := procDir.Readdirnames(-1)
	if err != nil {
		return "", err
	}

	// Pattern to match libcudart.so paths
	cudartPattern := regexp.MustCompile(`libcudart\.so[.\d]*`)

	for _, entry := range entries {
		// Check if this is a PID directory
		if !isPIDDir(entry) {
			continue
		}

		mapsPath := filepath.Join("/proc", entry, "maps")
		cudartPath, err := scanMapsFile(mapsPath, cudartPattern)
		if err == nil && cudartPath != "" {
			return cudartPath, nil
		}
	}

	return "", fmt.Errorf("no CUDA process found")
}

// isPIDDir checks if directory name is a PID (all digits)
func isPIDDir(name string) bool {
	for _, c := range name {
		if c < '0' || c > '9' {
			return false
		}
	}
	return len(name) > 0
}

// scanMapsFile scans a /proc/<pid>/maps file for libcudart.so
func scanMapsFile(path string, pattern *regexp.Regexp) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := scanner.Text()
		if pattern.MatchString(line) {
			// Extract path from maps line
			// Format: address perms offset dev inode pathname
			fields := strings.Fields(line)
			if len(fields) >= 6 {
				pathname := fields[len(fields)-1]
				if strings.Contains(pathname, "libcudart") {
					return pathname, nil
				}
			}
		}
	}

	return "", nil
}

// parseEventFromBytes parses a raw ring buffer record into CUDATraceEvent
func parseEventFromBytes(data []byte) (*CUDATraceEvent, error) {
	if len(data) < 40 { // Minimum header size
		return nil, fmt.Errorf("data too short: %d bytes", len(data))
	}

	event := &CUDATraceEvent{}
	buf := bytes.NewReader(data)

	// Parse header
	if err := binary.Read(buf, binary.LittleEndian, &event.Header.TimestampNs); err != nil {
		return nil, err
	}
	if err := binary.Read(buf, binary.LittleEndian, &event.Header.EventType); err != nil {
		return nil, err
	}
	if err := binary.Read(buf, binary.LittleEndian, &event.Header.PID); err != nil {
		return nil, err
	}
	if err := binary.Read(buf, binary.LittleEndian, &event.Header.TID); err != nil {
		return nil, err
	}
	if err := binary.Read(buf, binary.LittleEndian, &event.Header.DeviceID); err != nil {
		return nil, err
	}
	if err := binary.Read(buf, binary.LittleEndian, &event.Header.ErrorCode); err != nil {
		return nil, err
	}
	if err := binary.Read(buf, binary.LittleEndian, &event.Header.Flags); err != nil {
		return nil, err
	}
	if err := binary.Read(buf, binary.LittleEndian, &event.Header.CorrelationID); err != nil {
		return nil, err
	}

	// Parse payload based on event type
	switch event.Header.EventType {
	case CUDAEventMalloc, CUDAEventFree, CUDAEventMallocAsync, CUDAEventFreeAsync,
		CUDAEventMallocHost, CUDAEventFreeHost:
		if err := binary.Read(buf, binary.LittleEndian, &event.Memory); err != nil {
			return nil, fmt.Errorf("decode CUDA memory payload: %w", err)
		}
	case CUDAEventMemcpy, CUDAEventMemcpyAsync:
		if err := binary.Read(buf, binary.LittleEndian, &event.Memcpy); err != nil {
			return nil, fmt.Errorf("decode CUDA memcpy payload: %w", err)
		}
	case CUDAEventMemset, CUDAEventMemsetAsync:
		if err := binary.Read(buf, binary.LittleEndian, &event.Memset); err != nil {
			return nil, fmt.Errorf("decode CUDA memset payload: %w", err)
		}
	case CUDAEventKernelLaunch:
		if err := binary.Read(buf, binary.LittleEndian, &event.Kernel); err != nil {
			return nil, fmt.Errorf("decode CUDA kernel payload: %w", err)
		}
	case CUDAEventDeviceSync, CUDAEventStreamSync, CUDAEventEventSync:
		if err := binary.Read(buf, binary.LittleEndian, &event.Sync); err != nil {
			return nil, fmt.Errorf("decode CUDA sync payload: %w", err)
		}
	case CUDAEventSetDevice, CUDAEventMemInfo:
		if err := binary.Read(buf, binary.LittleEndian, &event.Device); err != nil {
			return nil, fmt.Errorf("decode CUDA device payload: %w", err)
		}
	case CUDAEventLeakDetected:
		if err := binary.Read(buf, binary.LittleEndian, &event.Leak); err != nil {
			return nil, fmt.Errorf("decode CUDA leak payload: %w", err)
		}
	}

	return event, nil
}

// discoverAllCUDARuntimeLibraries finds ALL libcudart.so instances across the system
// This is critical for detecting PyTorch, TensorFlow, and other ML frameworks
// that bundle their own CUDA runtime instead of using the system version
func discoverAllCUDARuntimeLibraries(primaryPath string, additionalPaths []string) []string {
	pathSet := make(map[string]bool)
	pathSet[primaryPath] = true // Always include the primary path

	slog.Debug("[CUDA-UPROBE] Starting CUDA library discovery",
		"primary_path", primaryPath,
		"additional_count", len(additionalPaths),
		"additional_paths", additionalPaths)

	// Add explicitly configured additional paths
	for _, path := range additionalPaths {
		if path == "" {
			continue
		}

		slog.Debug("[CUDA-UPROBE] Processing configured path", "path", path)

		// Resolve symlinks for configured paths. EvalSymlinks may fail when the
		// chain crosses a mount namespace boundary (e.g. /opt/foo →
		// /proc/<pid>/root/usr/local/...) — lstat can't walk those paths from the
		// host, but os.Stat / link.OpenExecutable can resolve them lazily at
		// open time. Treating the failure as soft is safe: the subsequent
		// os.Stat is the real gate (and emits its own Warn if the path is
		// genuinely missing). F-07 fix: demoted from Warn to Debug to silence
		// false-positive noise from container-bind-mount scenarios.
		realPath, err := filepath.EvalSymlinks(path)
		if err != nil {
			slog.Debug("[CUDA-UPROBE] EvalSymlinks could not resolve through chain (falling back to raw path; os.Stat will be the real gate)",
				"path", path, "error", err.Error())
			realPath = path // Use original if resolution fails
		}

		// Verify the file exists
		if _, err := os.Stat(realPath); err == nil {
			if _, exists := pathSet[realPath]; !exists {
				pathSet[realPath] = true
				slog.Info("[CUDA-UPROBE] Added configured CUDA runtime library",
					"path", realPath,
					"source", "User Configured")
			}
		} else {
			slog.Warn("[CUDA-UPROBE] Configured path not found",
				"path", realPath, "error", err.Error())
		}
	}

	// Scan all running processes for loaded CUDA libraries
	procDir, err := os.Open("/proc")
	if err != nil {
		slog.Warn("[CUDA-UPROBE] Failed to open /proc for multi-library discovery", "error", err.Error())
		return []string{primaryPath}
	}
	defer procDir.Close()

	entries, err := procDir.Readdirnames(-1)
	if err != nil {
		slog.Warn("[CUDA-UPROBE] Failed to read /proc entries", "error", err.Error())
		return []string{primaryPath}
	}

	cudartPattern := regexp.MustCompile(`libcudart\.so[\.\d]*`)
	pytorchPattern := regexp.MustCompile(`torch.*libcudart|python.*site-packages.*nvidia.*cuda`)
	tensorflowPattern := regexp.MustCompile(`tensorflow.*libcudart`)

	for _, entry := range entries {
		if !isPIDDir(entry) {
			continue
		}

		mapsPath := filepath.Join("/proc", entry, "maps")
		file, err := os.Open(mapsPath)
		if err != nil {
			continue
		}

		scanner := bufio.NewScanner(file)
		for scanner.Scan() {
			line := scanner.Text()
			if !cudartPattern.MatchString(line) {
				continue
			}

			// Extract pathname from maps line
			// Format: address perms offset dev inode pathname
			fields := strings.Fields(line)
			if len(fields) < 6 {
				continue
			}

			pathname := fields[len(fields)-1]
			if !strings.Contains(pathname, "libcudart") {
				continue
			}

			// F-02 fix (Phase 8 testbed): the pathname comes from a target
			// process's view of its mount namespace. If that process is in a
			// container (different mount ns from the agent), the path doesn't
			// exist on the host filesystem and link.OpenExecutable() will fail
			// with "no such file or directory". Translate to the host-visible
			// /proc/<pid>/root/<path> form which kernel exposes regardless of
			// mount-ns boundaries. Verify by stat'ing both candidates.
			hostPath := pathname
			if _, err := os.Stat(pathname); err != nil {
				candidate := "/proc/" + entry + "/root" + pathname
				if _, err := os.Stat(candidate); err == nil {
					hostPath = candidate
				} else {
					// Path inaccessible from host (container exited between
					// /proc read and stat, or unusual mount ns). Skip.
					slog.Debug("[CUDA-UPROBE] Discovered libcudart not accessible from host, skipping",
						"pid", entry, "in_container_path", pathname)
					continue
				}
			}

			// Resolve symlinks. May fail through /proc symlinks — F-07's fix
			// demoted that to Debug; we fall back to the un-resolved hostPath.
			realPath, err := filepath.EvalSymlinks(hostPath)
			if err != nil {
				realPath = hostPath
			}

			if _, exists := pathSet[realPath]; !exists {
				pathSet[realPath] = true

				// Identify the source (PyTorch, TensorFlow, etc.). Match the
				// pathname (the in-container view) for source detection, since
				// patterns like "torch.*libcudart" describe the canonical path
				// layout, not /proc/<pid>/root/... overlays.
				var source string
				switch {
				case pytorchPattern.MatchString(pathname):
					source = "PyTorch"
				case tensorflowPattern.MatchString(pathname):
					source = "TensorFlow"
				case strings.Contains(pathname, "/usr/local/cuda"):
					source = "System CUDA"
				default:
					source = "Unknown"
				}

				slog.Info("[CUDA-UPROBE] Discovered CUDA runtime library",
					"path", realPath,
					"source", source,
					"pid", entry)
			}
		}
		file.Close()
	}

	// Convert set to sorted slice for deterministic behavior
	result := make([]string, 0, len(pathSet))
	for path := range pathSet {
		result = append(result, path)
	}

	// Sort with primary path first
	sort.Slice(result, func(i, j int) bool {
		if result[i] == primaryPath {
			return true
		}
		if result[j] == primaryPath {
			return false
		}
		return result[i] < result[j]
	})

	return result
}
