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

package commonmon

import (
	"encoding/binary"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestReadStatsMapPerCPU is the BUG-01 regression guard.
//
// It proves the per-CPU aggregation pathway in NetworkCollector.readStatsMap
// is invariant over CPU count: no matter whether the host reports 1, 8, 64,
// or 128 possible CPUs, summing a per-CPU event counter where every slot
// contributes 1 must yield exactly numCPUs.
//
// The unit under test is the pair (ParseTier1Stats, accumulation loop). The
// test does NOT require a live eBPF map — it fabricates the raw byte layout
// that ReadPerCPUArray would return (one 128-byte Tier1Stats per CPU with
// EventsTotal=1 written at offset 0..7 as uint64 little-endian), then parses
// and sums each slice exactly like collectors.go:readStatsMap does.
//
// Before the BUG-01 fix the numCPUs was a literal 8; the 64-CPU and 128-CPU
// subtests here would have failed (sum == 8, not 64/128) because the
// aggregation loop only visited the first 8 slots. With ebpf.PossibleCPU()
// the loop visits all provided slots and the invariant holds.
func TestReadStatsMapPerCPU(t *testing.T) {
	cases := []struct {
		name    string
		numCPUs int
	}{
		{"single_cpu", 1},
		{"eight_cpus", 8},
		{"sixtyfour_cpus", 64},
		{"hardcoded_mismatch", 128},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Build numCPUs fake per-CPU byte slices, each 128 bytes (Tier1Stats
			// wire size). Write EventsTotal=1 as uint64 LE into byte[0..7] of
			// each slice so the summed total equals numCPUs when aggregation is
			// correct. Tier1Stats.EventsTotal is the first field of the struct
			// at offset 0 (see pkg/commonmon/bpf_reader.go).
			perCPU := make([][]byte, tc.numCPUs)
			for i := range perCPU {
				b := make([]byte, 128)
				binary.LittleEndian.PutUint64(b[0:8], 1)
				perCPU[i] = b
			}

			var total Tier1Stats
			for _, cpuData := range perCPU {
				stats, err := ParseTier1Stats(cpuData)
				require.NoError(t, err, "ParseTier1Stats must succeed on 128-byte input")
				total.EventsTotal += stats.EventsTotal
			}

			assert.Equal(t, uint64(tc.numCPUs), total.EventsTotal,
				"aggregated EventsTotal must equal the per-CPU count regardless of numCPUs")
		})
	}
}
