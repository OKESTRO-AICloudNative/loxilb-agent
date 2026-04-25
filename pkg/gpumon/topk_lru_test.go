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

// TestKernelTopKEvictsToOther (D-12) — table-driven: first K unique kernel names
// per PID keep their real label; the K+1-th unique name is relabeled "other".
// The kernelTopK type + ShouldEmit(pid, kernelName, now) method land in Plan 03.
func TestKernelTopKEvictsToOther(t *testing.T) {
	t.Skip("D-12 LRU scaffold — un-gated by Plan 03 (kernel_topk_lru.go)")
}

// TestKernelTopKPerPIDIsolation (D-12 + §Pitfall 4) — asserts that top-K LRU entries
// are keyed per-PID; exhausting PID=A's K slots does not evict PID=B's entries.
func TestKernelTopKPerPIDIsolation(t *testing.T) {
	t.Skip("D-12 LRU scaffold — un-gated by Plan 03 (kernel_topk_lru.go)")
}
