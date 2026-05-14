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

// Phase 7 PLUG-05 Plan B (D-04 / D-13 / RESEARCH §Landmine 12) — relocated
// from pkg/gpumon/kernel_topk_lru.go. package rename gpumon -> nvidia.
// NVIDIA-specific Phase 2.1 METRICS-01 cardinality helper; moves alongside
// kernel_symbolizer.go and the CUDA uprobe surface.
package nvidia

import (
	"log/slog"
	"sync"
	"time"

	lru "github.com/hashicorp/golang-lru/v2"
)

// kernelTopK bounds the per-PID (pid, kernel_name) cardinality emitted to
// Prometheus to K (default 128 per D-12). The K+1-th distinct kernel name
// for a given PID is relabeled "other"; earlier names keep their real label
// (RESEARCH.md §Pattern 5 design note: "full AND new -> other").
//
// Isolation: the outer map is keyed by PID, so PID A exhausting its K slots
// does not evict PID B's entries. PIDs are dropped on process-exit via
// ForgetPID(pid), wired from cuda_uprobe.go CUDAEventProcessExit (Plan 04).
type kernelTopK struct {
	mu     sync.Mutex
	perPID map[uint32]*lru.Cache[string, time.Time]
	k      int
}

// OtherLabel is the sentinel kernel_name value for kernels beyond top-K.
const OtherLabel = "other"

// newKernelTopK constructs a kernelTopK with K-slot capacity per PID.
// A non-positive value is replaced with the default 128 per D-12.
func newKernelTopK(k int) *kernelTopK {
	if k <= 0 {
		k = 128
	}
	return &kernelTopK{
		perPID: make(map[uint32]*lru.Cache[string, time.Time]),
		k:      k,
	}
}

// ShouldEmit returns the kernel_name label to use for a (pid, kernelName)
// sighting at time `now`:
//   - If kernelName is already in pid's top-K, returns kernelName and bumps recency.
//   - If pid's top-K has capacity, adds kernelName and returns kernelName.
//   - If pid's top-K is full and kernelName is new, returns OtherLabel
//     ("other") WITHOUT evicting — existing top-K names keep their slots.
func (t *kernelTopK) ShouldEmit(pid uint32, kernelName string, now time.Time) string {
	t.mu.Lock()
	defer t.mu.Unlock()

	c, ok := t.perPID[pid]
	if !ok {
		var err error
		c, err = lru.NewWithEvict[string, time.Time](t.k, func(k string, _ time.Time) {
			slog.Debug("kernel top-K eviction", "pid", pid, "kernel", k)
		})
		if err != nil {
			// NewWithEvict only errors on size <= 0; defensive only.
			return OtherLabel
		}
		t.perPID[pid] = c
	}
	// Peek so that *checking presence* does not bump recency.
	if _, present := c.Peek(kernelName); present {
		// Bump recency for truly active kernels.
		c.Add(kernelName, now)
		return kernelName
	}
	// Not present. Only add if we have capacity; otherwise relabel.
	if c.Len() >= t.k {
		return OtherLabel
	}
	c.Add(kernelName, now)
	return kernelName
}

// ForgetPID drops all top-K state for pid. Called from CUDAEventProcessExit
// handler in Plan 04 (§Pitfall 5: PID reuse hygiene).
func (t *kernelTopK) ForgetPID(pid uint32) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.perPID, pid)
}

// Len returns the number of distinct kernel names currently tracked for pid.
// Exposed only to keep tests from needing to call the package-internal LRU.
func (t *kernelTopK) Len(pid uint32) int {
	t.mu.Lock()
	defer t.mu.Unlock()
	c, ok := t.perPID[pid]
	if !ok {
		return 0
	}
	return c.Len()
}
