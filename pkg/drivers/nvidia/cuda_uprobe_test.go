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
