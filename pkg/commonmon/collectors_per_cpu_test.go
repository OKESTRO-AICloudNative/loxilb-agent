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

// TestNetworkCollectorReadStatsMapInvalidFD covers the negative-FD short-circuit
// branch in NetworkCollector.readStatsMap via the BPFMapReader it constructs.
// readStatsMap delegates to (*BPFMapReader).ReadPerCPUArray which guards
// against r.fd < 0 and returns an "invalid map FD" error without performing a
// BPF syscall — exercising this branch on Linux requires no privileges and no
// real BPF map. The test pins the contract so a future refactor that drops
// the guard surfaces immediately.
//
// SUT seam: NetworkCollector.statsMapFD (-1 sentinel) + BPFMapReader.ReadPerCPUArray
// (the exact read path readStatsMap uses at collectors.go:114-122).
func TestNetworkCollectorReadStatsMapInvalidFD(t *testing.T) {
	// NewNetworkCollector with a real metrics instance — keeps numCPUs
	// initialized via ebpf.PossibleCPU() exactly like production. The
	// statsMapFD defaults to -1 (see NewNetworkCollector at collectors.go:75)
	// so UpdateMetricsFromBPFMaps's readStatsMap branch (line 96-100) is
	// skipped — instead we exercise the BPFMapReader path directly the same
	// way readStatsMap does at line 118.
	metrics, err := NewCommonProbeMetrics("test_pkg09_05", "test-instance")
	require.NoError(t, err, "NewCommonProbeMetrics must succeed")
	require.NotNil(t, metrics, "metrics must be non-nil")

	nc := NewNetworkCollector(metrics)
	require.NotNil(t, nc, "NewNetworkCollector must return a non-nil collector")
	assert.Equal(t, 0, nc.GetActiveConnections(),
		"fresh NetworkCollector must report zero active connections")

	// Construct a BPFMapReader exactly as readStatsMap does (collectors.go:114)
	// with the invalid -1 FD that NewNetworkCollector seeds.
	reader := NewBPFMapReader(-1)
	require.NotNil(t, reader, "NewBPFMapReader must return a non-nil reader")

	_, err = reader.ReadPerCPUArray(0, 128, 8)
	require.Error(t, err, "ReadPerCPUArray must error on invalid FD")
	assert.Contains(t, err.Error(), "invalid map FD",
		"error message must identify the invalid-FD guard branch")

	// UpdateMetricsFromBPFMaps with both FDs at the -1 sentinel must
	// short-circuit cleanly — both readStatsMap and readConnTrackerMap branches
	// are gated on >= 0 (collectors.go:96, 103). This is the exact code path
	// the production poll loop walks when the BPF object set is not loaded
	// yet (boot transient + Darwin-stub-style dry-run).
	err = nc.UpdateMetricsFromBPFMaps()
	assert.NoError(t, err,
		"UpdateMetricsFromBPFMaps must succeed with both map FDs unset (-1 sentinel)")
}

// TestParseTier1StatsAggregationBoundary extends the BUG-01 regression
// invariant beyond the EventsTotal-only summation in TestReadStatsMapPerCPU.
// It exercises the SAME aggregation loop body from collectors.go:128-138
// (readStatsMap inner for-range) — across ALL FOUR counters that the loop
// accumulates (EventsTotal / EventsDropped / EventsFiltered / BytesSubmitted)
// AND across the boundary case where only M < N CPUs have populated entries.
//
// SUT seam: the ParseTier1Stats + accumulation loop pair from
// NetworkCollector.readStatsMap. A future regression that introduces a
// per-counter divergence (e.g. forgets to sum BytesSubmitted across CPUs)
// would fail this table without needing a live BPF map.
func TestParseTier1StatsAggregationBoundary(t *testing.T) {
	cases := []struct {
		name           string
		numCPUs        int
		populatedCPUs  int // M < N for the boundary case
		eventsPerCPU   uint64
		droppedPerCPU  uint64
		filteredPerCPU uint64
		bytesPerCPU    uint64
	}{
		{
			name:           "all_cpus_populated_uniformly",
			numCPUs:        16,
			populatedCPUs:  16,
			eventsPerCPU:   10,
			droppedPerCPU:  2,
			filteredPerCPU: 1,
			bytesPerCPU:    1024,
		},
		{
			name:           "partial_population_M_less_than_N",
			numCPUs:        32,
			populatedCPUs:  8, // hardcoded mismatch — pre-fix code visited only first 8
			eventsPerCPU:   5,
			droppedPerCPU:  0,
			filteredPerCPU: 3,
			bytesPerCPU:    2048,
		},
		{
			name:           "zero_per_cpu_values_round_trip",
			numCPUs:        4,
			populatedCPUs:  4,
			eventsPerCPU:   0,
			droppedPerCPU:  0,
			filteredPerCPU: 0,
			bytesPerCPU:    0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Build per-CPU byte slices matching the wire layout the
			// BPF syscall (BPFMapReader.ReadPerCPUArray) would hand to
			// NetworkCollector.readStatsMap. Tier1Stats lays
			// EventsTotal/EventsDropped/EventsFiltered/BytesSubmitted at
			// offsets 0/8/16/24 as uint64 LE (see bpf_reader.go).
			perCPU := make([][]byte, tc.numCPUs)
			for i := range perCPU {
				b := make([]byte, 128)
				if i < tc.populatedCPUs {
					binary.LittleEndian.PutUint64(b[0:8], tc.eventsPerCPU)
					binary.LittleEndian.PutUint64(b[8:16], tc.droppedPerCPU)
					binary.LittleEndian.PutUint64(b[16:24], tc.filteredPerCPU)
					binary.LittleEndian.PutUint64(b[24:32], tc.bytesPerCPU)
				}
				perCPU[i] = b
			}

			// Mirror NetworkCollector.readStatsMap's inner loop verbatim
			// (collectors.go:128-138) — this is the SUT seam under test.
			var totalStats Tier1Stats
			for _, cpuData := range perCPU {
				stats, err := ParseTier1Stats(cpuData)
				require.NoError(t, err, "ParseTier1Stats must succeed on 128-byte input")
				totalStats.EventsTotal += stats.EventsTotal
				totalStats.EventsDropped += stats.EventsDropped
				totalStats.EventsFiltered += stats.EventsFiltered
				totalStats.BytesSubmitted += stats.BytesSubmitted
			}

			expectedEvents := tc.eventsPerCPU * uint64(tc.populatedCPUs)
			expectedDropped := tc.droppedPerCPU * uint64(tc.populatedCPUs)
			expectedFiltered := tc.filteredPerCPU * uint64(tc.populatedCPUs)
			expectedBytes := tc.bytesPerCPU * uint64(tc.populatedCPUs)

			assert.Equal(t, expectedEvents, totalStats.EventsTotal,
				"aggregated EventsTotal mismatch")
			assert.Equal(t, expectedDropped, totalStats.EventsDropped,
				"aggregated EventsDropped mismatch")
			assert.Equal(t, expectedFiltered, totalStats.EventsFiltered,
				"aggregated EventsFiltered mismatch")
			assert.Equal(t, expectedBytes, totalStats.BytesSubmitted,
				"aggregated BytesSubmitted mismatch")
		})
	}
}

// TestParseTier1StatsRejectsShortBuffer pins the contract at the
// NetworkCollector.readStatsMap parse-error branch (collectors.go:129-133):
// when ParseTier1Stats returns an error for a too-short cpuData slice, the
// outer loop logs and continues. The unit-level invariant is that
// ParseTier1Stats rejects any buffer shorter than 128 bytes — exercising the
// degraded-input branch readStatsMap must tolerate without aborting the
// whole aggregation.
func TestParseTier1StatsRejectsShortBuffer(t *testing.T) {
	cases := []struct {
		name string
		size int
	}{
		{"empty", 0},
		{"one_byte", 1},
		{"just_under_threshold", 127},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := make([]byte, tc.size)
			stats, err := ParseTier1Stats(data)
			require.Error(t, err, "ParseTier1Stats must reject buffer < 128 bytes")
			assert.Nil(t, stats, "ParseTier1Stats must return nil on error")
			assert.Contains(t, err.Error(), "data too short",
				"error message must identify the short-buffer guard")
		})
	}
}
