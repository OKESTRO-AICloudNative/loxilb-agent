//go:build linux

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

package nvidia

import (
	"context"
	"errors"
	"testing"

	"github.com/cilium/ebpf"
	"github.com/cilium/ebpf/link"
	"github.com/stretchr/testify/require"
)

// TestCUDAUprobeIntegration is the Phase 7 D-16 Wave-0 t.Skip scaffold
// for the CUDA uprobe behavioral attach path. The CUDA uprobe code
// (cuda_uprobe.go + gpuebpf_linux.go) moves into this package in Task 2;
// this scaffold reserves the slot for the behavioral test that
// exercises a real uprobe attach against libcudart. Mirrors the Plan
// 07-05 nvml_test.go scaffold pattern (TestNVIDIADriverIntegration)
// and the Plan 07-01 driver_test.go convention.
//
// Un-gated by Phase 9 TEST-06 (plugin lifecycle integration tests).
func TestCUDAUprobeIntegration(t *testing.T) {
	t.Skip("Phase 7 D-16 — un-gated by Phase 9 TEST-06: CUDA uprobe attach, requires CAP_BPF + Linux + NVIDIA driver")
}

// ─────────────────────────────────────────────────────────────────────────────
// Plan 9.1-03 unit tests — var-swap-injected coverage for loadEBPF +
// findProgramByName + parseEventFromBytes. These run without CAP_BPF or
// any GPU/CUDA toolchain because all eBPF/link/ringbuf entry points are
// intercepted via the package-private var indirections introduced in
// cuda_uprobe.go (see `var ebpfLoad = loadCudaTrace` etc.).
//
// IMPORTANT: tests in this section do NOT call t.Parallel(). The var-swap
// pattern is global to the package, so concurrent tests would race on the
// shared vars. Sequential execution + per-test t.Cleanup restore is the
// safety contract (threat T-09.1-03-03 in plan threat_model).
// ─────────────────────────────────────────────────────────────────────────────

// newTestMonitor constructs a CUDAUprobeMonitor with a non-discovery
// CUDARTPath so NewCUDAUprobeMonitor short-circuits the
// findCUDARuntimeLibrary scan. /dev/null exists on Linux and is a real
// file; filepath.EvalSymlinks succeeds, allCudartPaths becomes
// [/dev/null], and link.OpenExecutable (indirected via linkOpenExe in
// the tests below) is the next operation gated by the var-swap.
func newTestMonitor(t *testing.T) *CUDAUprobeMonitor {
	t.Helper()
	m, err := NewCUDAUprobeMonitor(&CUDAUprobeConfig{
		CUDARTPath:     "/dev/null",
		LibSearchPaths: []string{},
		RingBufSize:    4096,
		EventChanSize:  16,
	})
	require.NoError(t, err, "NewCUDAUprobeMonitor must succeed with /dev/null CUDARTPath")
	return m
}

// TestCUDAUprobeMonitor_LoadEBPF_LoaderError exercises the ebpfLoad
// failure path at cuda_uprobe.go:loadEBPF lines 462-466. The injected
// sentinel error must propagate through Start's "failed to load eBPF
// program: ..." wrapper.
func TestCUDAUprobeMonitor_LoadEBPF_LoaderError(t *testing.T) {
	orig := ebpfLoad
	t.Cleanup(func() { ebpfLoad = orig })
	ebpfLoad = func() (*ebpf.CollectionSpec, error) {
		return nil, errors.New("simulated load failure")
	}

	m := newTestMonitor(t)
	err := m.Start(context.Background())
	require.Error(t, err, "Start must propagate ebpfLoad error")
	require.Contains(t, err.Error(), "simulated load failure",
		"sentinel error must appear in wrapped chain")
	require.Contains(t, err.Error(), "failed to load eBPF",
		"Start must wrap with 'failed to load eBPF' prefix")
}

// TestCUDAUprobeMonitor_LoadEBPF_ObjectsError exercises the
// ebpfLoadObjects failure path at cuda_uprobe.go:loadEBPF lines 470-473.
// ebpfLoad returns a non-nil zero-value CollectionSpec so the code path
// reaches LoadObjects; LoadObjects then returns the sentinel.
func TestCUDAUprobeMonitor_LoadEBPF_ObjectsError(t *testing.T) {
	origLoad := ebpfLoad
	origLoadObjs := ebpfLoadObjects
	t.Cleanup(func() {
		ebpfLoad = origLoad
		ebpfLoadObjects = origLoadObjs
	})
	ebpfLoad = func() (*ebpf.CollectionSpec, error) {
		return &ebpf.CollectionSpec{}, nil
	}
	ebpfLoadObjects = func(obj interface{}, opts *ebpf.CollectionOptions) error {
		return errors.New("simulated objects failure")
	}

	m := newTestMonitor(t)
	err := m.Start(context.Background())
	require.Error(t, err, "Start must propagate ebpfLoadObjects error")
	require.Contains(t, err.Error(), "simulated objects failure",
		"sentinel error must appear in wrapped chain")
	require.Contains(t, err.Error(), "failed to load eBPF objects",
		"loadEBPF must wrap with 'failed to load eBPF objects' prefix")
}

// TestCUDAUprobeMonitor_OpenExecutable_Failure exercises the linkOpenExe
// failure path at cuda_uprobe.go:attachUprobes line 513. linkOpenExe
// failures are non-fatal per-library (the loop continues to the next
// path), but when ALL targets fail, attachUprobes returns "no uprobes
// attached to any library" which Start wraps as "failed to attach
// uprobes: ...".
func TestCUDAUprobeMonitor_OpenExecutable_Failure(t *testing.T) {
	origLoad := ebpfLoad
	origLoadObjs := ebpfLoadObjects
	origOpenExe := linkOpenExe
	t.Cleanup(func() {
		ebpfLoad = origLoad
		ebpfLoadObjects = origLoadObjs
		linkOpenExe = origOpenExe
	})

	// ebpfLoad + ebpfLoadObjects must succeed so the code path reaches
	// attachUprobes. The zero-value cudaTraceObjects is acceptable here
	// because findProgramByName's reflection over an all-nil
	// cudaTracePrograms returns nil for every lookup — but the loop
	// still calls linkOpenExe per library path, which is where the
	// failure is injected.
	ebpfLoad = func() (*ebpf.CollectionSpec, error) {
		return &ebpf.CollectionSpec{}, nil
	}
	ebpfLoadObjects = func(obj interface{}, opts *ebpf.CollectionOptions) error {
		return nil
	}
	linkOpenExe = func(path string) (*link.Executable, error) {
		return nil, errors.New("simulated open failure")
	}

	m := newTestMonitor(t)
	err := m.Start(context.Background())
	require.Error(t, err, "Start must surface attachUprobes failure when all OpenExecutable calls fail")
	require.Contains(t, err.Error(), "no uprobes attached",
		"attachUprobes must return 'no uprobes attached' when every linkOpenExe fails")
	require.Contains(t, err.Error(), "failed to attach uprobes",
		"Start must wrap with 'failed to attach uprobes' prefix")
}

// ─────────────────────────────────────────────────────────────────────────────
// findProgramByName reflection-based lookup tests (Plan 9.1-03 Task 3).
//
// IMPORTANT (RESEARCH §Pitfall 2): these tests construct the REAL bpf2go-
// generated `cudaTracePrograms` struct, NOT a hand-rolled lookalike.
// findProgramByName iterates ALL fields of the supplied struct via
// reflection — a substitute struct with different fields would walk over
// the wrong shape and produce false negatives (or false positives). The
// only fields we populate are the ones under test; remaining fields stay
// at the nil zero-value (their interface() asserts to *ebpf.Program but
// the value-is-nil check in production is implicit through callers).
// ─────────────────────────────────────────────────────────────────────────────

// TestFindProgramByName_TracepointConversion exercises the tp/ prefix
// branch at cuda_uprobe.go:89-113. SEC("tp/sched/sched_process_exit")
// must resolve to the TraceSchedProcessExit struct field.
func TestFindProgramByName_TracepointConversion(t *testing.T) {
	progs := &cudaTracePrograms{
		TraceSchedProcessExit: &ebpf.Program{}, // zero-value pointer is sufficient
	}
	found := findProgramByName(progs, "tp/sched/sched_process_exit")
	require.NotNil(t, found,
		"tp/sched/sched_process_exit must resolve to TraceSchedProcessExit")
	require.Same(t, progs.TraceSchedProcessExit, found,
		"resolved program must be the exact pointer from the struct field")
}

// TestFindProgramByName_UprobeEntry exercises the uprobe/ prefix branch
// at cuda_uprobe.go:117-122 + 127 (suffix "Entry"). SEC("uprobe/cudaMalloc")
// must resolve to the TraceCudaMallocEntry field per the comment at
// cuda_uprobe.go:81.
func TestFindProgramByName_UprobeEntry(t *testing.T) {
	progs := &cudaTracePrograms{
		TraceCudaMallocEntry: &ebpf.Program{},
	}
	found := findProgramByName(progs, "uprobe/cudaMalloc")
	require.NotNil(t, found,
		"uprobe/cudaMalloc must resolve to TraceCudaMallocEntry (per cuda_uprobe.go:81)")
	require.Same(t, progs.TraceCudaMallocEntry, found,
		"resolved program must be the exact pointer from the struct field")
}

// TestFindProgramByName_UretprobeExit exercises the uretprobe/ prefix
// branch at cuda_uprobe.go:114-116 + 127 (suffix "Exit").
// SEC("uretprobe/cudaMalloc") must resolve to TraceCudaMallocExit per
// cuda_uprobe.go:82.
func TestFindProgramByName_UretprobeExit(t *testing.T) {
	progs := &cudaTracePrograms{
		TraceCudaMallocExit: &ebpf.Program{},
	}
	found := findProgramByName(progs, "uretprobe/cudaMalloc")
	require.NotNil(t, found,
		"uretprobe/cudaMalloc must resolve to TraceCudaMallocExit (per cuda_uprobe.go:82)")
	require.Same(t, progs.TraceCudaMallocExit, found,
		"resolved program must be the exact pointer from the struct field")
}

// TestFindProgramByName_UnknownPrefix exercises the "neither tp/ nor
// uprobe/ nor uretprobe/" branch at cuda_uprobe.go:120-122. Names not
// matching any known prefix must return nil without panicking.
func TestFindProgramByName_UnknownPrefix(t *testing.T) {
	progs := &cudaTracePrograms{}
	found := findProgramByName(progs, "kprobe/somethingElse")
	require.Nil(t, found,
		"unrecognized prefix must return nil")
}

// TestFindProgramByName_MissingField exercises the "field exists but value
// is nil" path. The reflection finds the matching field name but the
// interface assertion to *ebpf.Program succeeds with a nil pointer —
// production callers check `if prog := findProgramByName(...); prog != nil`
// so the contract is "return whatever the struct holds". This test pins
// that contract: a zero-value cudaTracePrograms returns nil from
// findProgramByName for any valid prefix.
func TestFindProgramByName_MissingField(t *testing.T) {
	progs := &cudaTracePrograms{} // all fields nil
	found := findProgramByName(progs, "tp/sched/sched_process_exit")
	require.Nil(t, found,
		"valid prefix against zero-value cudaTracePrograms must return nil")
}

// TestFindProgramByName_MalformedTpName exercises the tp/ early-return at
// cuda_uprobe.go:91-93. A tp/ name with the wrong number of slash-separated
// parts (not exactly 2 after the tp/ prefix) is silently funneled into the
// reflection loop with an empty funcName — the function must still return
// nil rather than panic.
func TestFindProgramByName_MalformedTpName(t *testing.T) {
	progs := &cudaTracePrograms{}
	require.NotPanics(t, func() {
		_ = findProgramByName(progs, "tp/only_one_part")
	}, "malformed tp/ name must not panic")
	found := findProgramByName(progs, "tp/only_one_part")
	require.Nil(t, found, "malformed tp/ name must return nil")
}

// ─────────────────────────────────────────────────────────────────────────────
// parseEventFromBytes tests (Plan 9.1-03 Task 3). Note: the plan-level
// `done` criterion refers to "decodeEvent"; the actual production function
// name is `parseEventFromBytes` (cuda_uprobe.go:1182). The plan name is a
// generic synonym for the same SUT.
//
// Pattern S6 (RESEARCH §Pattern S6): malformed inputs must NEVER panic.
// require.NotPanics wraps each call to pin that invariant separately from
// the (event, err) tuple assertion.
// ─────────────────────────────────────────────────────────────────────────────

// TestParseEventFromBytes_TruncatedBuffer exercises the bounds-check at
// cuda_uprobe.go:1183. Any buffer < 40 bytes must return a non-nil error
// without reading past the slice end.
func TestParseEventFromBytes_TruncatedBuffer(t *testing.T) {
	cases := []struct {
		name string
		buf  []byte
	}{
		{name: "zero_length", buf: []byte{}},
		{name: "single_byte", buf: []byte{0x42}},
		{name: "header_minus_one", buf: make([]byte, 39)},
		{name: "two_bytes", buf: []byte{0x01, 0x02}},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			require.NotPanics(t, func() {
				_, _ = parseEventFromBytes(tc.buf)
			}, "parseEventFromBytes must not panic on truncated input")

			event, err := parseEventFromBytes(tc.buf)
			require.Nil(t, event,
				"event must be nil when input is shorter than header (%d < 40)", len(tc.buf))
			require.Error(t, err,
				"error must be non-nil for truncated buffer (got %d bytes)", len(tc.buf))
			require.Contains(t, err.Error(), "too short",
				"error must mention 'too short' (per cuda_uprobe.go:1184)")
		})
	}
}

// TestParseEventFromBytes_MinimumHeader exercises the success path for the
// minimum-length input. A 40-byte zero-filled buffer satisfies the header
// bounds check; EventType is zero (no known case matches in the switch at
// cuda_uprobe.go:1217-1247), so parseEventFromBytes returns (event, nil)
// with the header fields decoded as zeros. The load-bearing assertion is
// the non-panic invariant and the non-error outcome.
func TestParseEventFromBytes_MinimumHeader(t *testing.T) {
	buf := make([]byte, 40) // exactly header size, all zeros

	require.NotPanics(t, func() {
		_, _ = parseEventFromBytes(buf)
	}, "parseEventFromBytes must not panic on minimum-length input")

	event, err := parseEventFromBytes(buf)
	require.NoError(t, err,
		"40-byte buffer must decode successfully (header complete, EventType=0 hits default switch case)")
	require.NotNil(t, event, "event must be non-nil on success")
}
