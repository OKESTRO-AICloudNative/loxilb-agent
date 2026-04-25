//go:build linux
// +build linux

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

package gpumon

import (
	"testing"
)

// TestKernelSymbolizerResolveHit (D-06) — pre-populate kernelSymbolizer.cache
// with a (pid, funcPtr) -> demangledName entry and assert Resolve(pid, funcPtr)
// returns (name, true). Type kernelSymbolizer + Resolve method land in Plan 03.
func TestKernelSymbolizerResolveHit(t *testing.T) {
	t.Skip("D-06 symbolizer scaffold — un-gated by Plan 03 (kernel_symbolizer.go)")
}

// TestKernelSymbolizerForgetOnPIDExit (D-06 + §Pitfall 5) — pre-populate cache
// for pid=P, call Forget(P), then assert Resolve(P, anyFuncPtr) returns ("", false).
// Pitfall 5 is PID reuse after process exit; Forget is called from the
// CUDAEventProcessExit handler wired in Plan 03.
func TestKernelSymbolizerForgetOnPIDExit(t *testing.T) {
	t.Skip("D-06 symbolizer scaffold — un-gated by Plan 03 (kernel_symbolizer.go)")
}

// TestKernelSymbolizerPerPIDIsolation (D-06 + §Pitfall 4) — pre-populate cache
// for pid=A with funcPtr=F -> "kernelA", and pid=B with funcPtr=F -> "kernelB".
// Assert Resolve(A, F) = "kernelA" and Resolve(B, F) = "kernelB". Pitfall 4 is
// ASLR-induced func_ptr aliasing across processes; cache MUST key by (pid, funcPtr).
func TestKernelSymbolizerPerPIDIsolation(t *testing.T) {
	t.Skip("D-06 symbolizer scaffold — un-gated by Plan 03 (kernel_symbolizer.go)")
}
