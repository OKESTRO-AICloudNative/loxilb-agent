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
// pkg/gpumon/topk_lru_test.go alongside its implementation file
// kernel_topk_lru.go. package rename gpumon -> nvidia.
package nvidia

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestKernelTopKEvictsToOther (D-12) — table-driven: first K unique kernel names
// per PID keep their real label; the K+1-th unique name is relabeled "other".
// The kernelTopK type + ShouldEmit(pid, kernelName, now) method land in Plan 03.
func TestKernelTopKEvictsToOther(t *testing.T) {
	cases := []struct {
		name   string
		K      int
		inputs []string
		want   []string
	}{
		{
			name:   "all within K",
			K:      3,
			inputs: []string{"a", "b", "c"},
			want:   []string{"a", "b", "c"},
		},
		{
			name:   "K+1 returns other, earlier stay",
			K:      3,
			inputs: []string{"a", "b", "c", "d"},
			want:   []string{"a", "b", "c", "other"},
		},
		{
			name:   "repeat-hits stay at real label",
			K:      2,
			inputs: []string{"a", "b", "a", "b", "a"},
			want:   []string{"a", "b", "a", "b", "a"},
		},
		{
			name:   "new names after full always other",
			K:      2,
			inputs: []string{"a", "b", "c", "d"},
			want:   []string{"a", "b", "other", "other"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tk := newKernelTopK(tc.K)
			now := time.Now()
			got := make([]string, 0, len(tc.inputs))
			for _, n := range tc.inputs {
				got = append(got, tk.ShouldEmit(1000, n, now))
			}
			require.Equal(t, tc.want, got)
		})
	}
}

// TestKernelTopKPerPIDIsolation (D-12 + §Pitfall 4) — asserts that top-K LRU entries
// are keyed per-PID; exhausting PID=A's K slots does not evict PID=B's entries.
func TestKernelTopKPerPIDIsolation(t *testing.T) {
	tk := newKernelTopK(2)
	now := time.Now()

	// PID A fills its slots.
	require.Equal(t, "a1", tk.ShouldEmit(100, "a1", now))
	require.Equal(t, "a2", tk.ShouldEmit(100, "a2", now))
	// PID A: third name -> "other"
	require.Equal(t, "other", tk.ShouldEmit(100, "a3", now))

	// PID B independently fills its own slots.
	require.Equal(t, "b1", tk.ShouldEmit(200, "b1", now))
	require.Equal(t, "b2", tk.ShouldEmit(200, "b2", now))
	// PID B isolation: "b1" must still resolve to "b1" (not "other").
	require.Equal(t, "b1", tk.ShouldEmit(200, "b1", now))

	require.Equal(t, 2, tk.Len(100))
	require.Equal(t, 2, tk.Len(200))

	// ForgetPID drops one without touching the other.
	tk.ForgetPID(100)
	require.Equal(t, 0, tk.Len(100))
	require.Equal(t, 2, tk.Len(200))

	// Verify ShouldEmit is stable for PID-not-seen after Forget (label namespace fresh).
	require.Equal(t, "a1", tk.ShouldEmit(100, "a1", now))
}
