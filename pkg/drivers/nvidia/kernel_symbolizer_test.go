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

// Phase 7 PLUG-05 Plan B (D-04 / RESEARCH §Landmine 12) — relocated from
// pkg/gpumon/kernel_symbolizer_test.go alongside its implementation file
// kernel_symbolizer.go. package rename gpumon -> nvidia.
package nvidia

import (
	"container/list"
	"testing"

	"github.com/stretchr/testify/require"
)

// seedSymbolizer injects (pid, funcPtr) -> name directly into the symbolizer
// cache, bypassing the /proc + ELF + demangle pipeline. Used to drive
// Resolve/Forget semantics without a kernel-side fixture.
//
// Mirror of the pattern established in grpc_decode_test.go:66 ensureExporter:
// build isolated state, drive the path under test, assert the outcome.
func seedSymbolizer(s *kernelSymbolizer, pid uint32, funcPtr uint64, name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.cache[pid]
	if !ok {
		p = &pidSymCache{
			entries: make(map[uint64]*list.Element),
			lru:     list.New(),
		}
		s.cache[pid] = p
	}
	el := p.lru.PushFront(symCacheEntry{funcPtr: funcPtr, name: name})
	p.entries[funcPtr] = el
}

// TestKernelSymbolizerResolveHit (D-06) — pre-populate kernelSymbolizer.cache
// with a (pid, funcPtr) -> demangledName entry and assert Resolve(pid, funcPtr)
// returns (name, true). Type kernelSymbolizer + Resolve method land in Plan 03.
func TestKernelSymbolizerResolveHit(t *testing.T) {
	s := newKernelSymbolizer(512)
	seedSymbolizer(s, 1234, 0xdeadbeef, "myKernel(float*, int)")

	name, ok := s.Resolve(1234, 0xdeadbeef)
	require.True(t, ok, "Resolve must hit for seeded entry")
	require.Equal(t, "myKernel(float*, int)", name)

	_, miss := s.Resolve(1234, 0xcafebabe)
	require.False(t, miss, "Resolve must miss for unseeded funcPtr")
}

// TestKernelSymbolizerForgetOnPIDExit (D-06 + §Pitfall 5) — pre-populate cache
// for pid=P, call Forget(P), then assert Resolve(P, anyFuncPtr) returns ("", false).
// Pitfall 5 is PID reuse after process exit; Forget is called from the
// CUDAEventProcessExit handler wired in Plan 03.
func TestKernelSymbolizerForgetOnPIDExit(t *testing.T) {
	s := newKernelSymbolizer(512)
	seedSymbolizer(s, 777, 0x1000, "foo")
	seedSymbolizer(s, 777, 0x2000, "bar")

	// Both resolve before Forget.
	_, ok1 := s.Resolve(777, 0x1000)
	_, ok2 := s.Resolve(777, 0x2000)
	require.True(t, ok1 && ok2)

	s.Forget(777)

	_, miss1 := s.Resolve(777, 0x1000)
	_, miss2 := s.Resolve(777, 0x2000)
	require.False(t, miss1, "Forget must drop all pid entries")
	require.False(t, miss2, "Forget must drop all pid entries")
}

// TestKernelSymbolizerPerPIDIsolation (D-06 + §Pitfall 4) — pre-populate cache
// for pid=A with funcPtr=F -> "kernelA", and pid=B with funcPtr=F -> "kernelB".
// Assert Resolve(A, F) = "kernelA" and Resolve(B, F) = "kernelB". Pitfall 4 is
// ASLR-induced func_ptr aliasing across processes; cache MUST key by (pid, funcPtr).
func TestKernelSymbolizerPerPIDIsolation(t *testing.T) {
	s := newKernelSymbolizer(512)
	const funcPtr uint64 = 0x7fff12340000
	seedSymbolizer(s, 100, funcPtr, "kernelA")
	seedSymbolizer(s, 200, funcPtr, "kernelB")

	a, okA := s.Resolve(100, funcPtr)
	b, okB := s.Resolve(200, funcPtr)
	require.True(t, okA)
	require.True(t, okB)
	require.Equal(t, "kernelA", a)
	require.Equal(t, "kernelB", b)
}

// TestPlaceholderName — ensures the placeholder format is stable.
func TestPlaceholderName(t *testing.T) {
	require.Equal(t, "kernel_0xdeadbeef", placeholderName(0xdeadbeef))
	require.Equal(t, "kernel_0x0", placeholderName(0))
}
