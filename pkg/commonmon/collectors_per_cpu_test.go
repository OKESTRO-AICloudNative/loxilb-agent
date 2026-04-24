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

import (
	"testing"
)

// TestReadStatsMapPerCPU is the Wave 0 scaffold for BUG-01 (hardcoded
// numCPUs := 8 in pkg/commonmon/collectors.go). Every subtest body calls
// t.Skip so this file compiles and passes today. The Wave 1 BUG-01 plan
// replaces each t.Skip with the real per-CPU aggregation assertion that
// exercises the c.numCPUs field added by that plan and references
// ParseTier1Stats from bpf_reader.go plus testify assert/require helpers.
func TestReadStatsMapPerCPU(t *testing.T) {
	t.Run("single_cpu", func(t *testing.T) {
		t.Skip("Wave 1 BUG-01 plan wires full aggregation assertion (numCPUs=1)")
	})
	t.Run("eight_cpus", func(t *testing.T) {
		t.Skip("Wave 1 BUG-01 plan wires full aggregation assertion (numCPUs=8)")
	})
	t.Run("sixtyfour_cpus", func(t *testing.T) {
		t.Skip("Wave 1 BUG-01 plan wires full aggregation assertion (numCPUs=64)")
	})
	t.Run("hardcoded_mismatch", func(t *testing.T) {
		t.Skip("Wave 1 BUG-01 plan wires full aggregation assertion (numCPUs=128)")
	})
}
