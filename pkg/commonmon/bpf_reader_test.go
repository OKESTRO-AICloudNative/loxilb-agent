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
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestBpfReader_PerCPUDivergence asserts that ParseTier1Stats aggregation
// holds when per-CPU contributions are unequal. Two CPUs contribute non-zero
// EventsTotal counts (10 and 7), the remainder are zero; the aggregate must
// equal the sum (17). This pins the divergence invariant — the parser must
// not silently coalesce or drop contributions.
//
// SUT seam: ParseTier1Stats (pkg/commonmon/bpf_reader.go:173-185).
func TestBpfReader_PerCPUDivergence(t *testing.T) {
	cases := []struct {
		name     string
		numCPUs  int
		values   []uint64 // per-CPU EventsTotal values, len == numCPUs
		expected uint64
	}{
		{"two_cpus_divergent", 2, []uint64{10, 7}, 17},
		{"eight_cpus_two_populated", 8, []uint64{10, 0, 0, 0, 0, 0, 0, 7}, 17},
		{"sixtyfour_cpus_divergent", 64, makeDivergentValues(64, map[int]uint64{0: 10, 31: 7}), 17},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.numCPUs, len(tc.values), "test fixture: values length must equal numCPUs")

			perCPU := make([][]byte, tc.numCPUs)
			for i := range perCPU {
				b := make([]byte, 128)
				binary.LittleEndian.PutUint64(b[0:8], tc.values[i])
				perCPU[i] = b
			}

			var total Tier1Stats
			for _, cpuData := range perCPU {
				stats, err := ParseTier1Stats(cpuData)
				require.NoError(t, err, "ParseTier1Stats must succeed on 128-byte input")
				require.NotNil(t, stats, "ParseTier1Stats must return non-nil pointer on success")
				total.EventsTotal += stats.EventsTotal
			}

			assert.Equal(t, tc.expected, total.EventsTotal,
				"aggregated EventsTotal must equal the sum of per-CPU contributions")
		})
	}
}

// TestBpfReader_ValueRollover pins parser behavior for an extreme EventsTotal
// near uint64 max. The parser performs no rollover arithmetic — it copies the
// raw bytes into the struct field. The test asserts the value is returned
// verbatim so a future "clever" parser refactor cannot silently change the
// semantics without breaking this test.
//
// SUT seam: ParseTier1Stats (pkg/commonmon/bpf_reader.go:173-185).
func TestBpfReader_ValueRollover(t *testing.T) {
	cases := []struct {
		name  string
		value uint64
	}{
		{"max_minus_five", math.MaxUint64 - 5},
		{"max_uint64", math.MaxUint64},
		{"max_minus_one", math.MaxUint64 - 1},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := make([]byte, 128)
			binary.LittleEndian.PutUint64(b[0:8], tc.value)

			stats, err := ParseTier1Stats(b)
			require.NoError(t, err, "ParseTier1Stats must succeed on 128-byte input")
			require.NotNil(t, stats, "ParseTier1Stats must return non-nil pointer on success")
			assert.Equal(t, tc.value, stats.EventsTotal,
				"parser must return the EventsTotal value verbatim with no rollover arithmetic")
		})
	}
}

// TestBpfReader_MissingKeys asserts the aggregation invariant when some CPUs
// contribute all-zero buffers (i.e. the map did not populate them). The
// aggregate must equal the sum of the populated CPUs only — zero-valued CPUs
// contribute zero.
//
// SUT seam: ParseTier1Stats (pkg/commonmon/bpf_reader.go:173-185) +
// caller-side aggregation idiom (collectors.go:readStatsMap).
func TestBpfReader_MissingKeys(t *testing.T) {
	cases := []struct {
		name     string
		numCPUs  int
		values   []uint64
		expected uint64
	}{
		{"zero_cpus_all_zero", 4, []uint64{0, 0, 0, 0}, 0},
		{"single_cpu_zero_value", 1, []uint64{0}, 0},
		{"two_cpus_one_empty", 2, []uint64{42, 0}, 42},
		{"eight_cpus_three_populated", 8, []uint64{5, 0, 0, 11, 0, 0, 0, 7}, 23},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.numCPUs, len(tc.values), "test fixture: values length must equal numCPUs")

			perCPU := make([][]byte, tc.numCPUs)
			for i := range perCPU {
				b := make([]byte, 128)
				binary.LittleEndian.PutUint64(b[0:8], tc.values[i])
				perCPU[i] = b
			}

			var total Tier1Stats
			for _, cpuData := range perCPU {
				stats, err := ParseTier1Stats(cpuData)
				require.NoError(t, err, "ParseTier1Stats must succeed on 128-byte input")
				require.NotNil(t, stats)
				total.EventsTotal += stats.EventsTotal
			}

			assert.Equal(t, tc.expected, total.EventsTotal,
				"aggregate must equal sum of populated CPUs only; zero-valued CPUs contribute zero")
		})
	}
}

// TestBpfReader_PartialCPUPopulation simulates a numCPUs=8 host where only
// CPUs 0, 3, and 7 received eBPF map updates (others are all-zero). The
// aggregate must equal the sum of the three populated values.
//
// SUT seam: ParseTier1Stats (pkg/commonmon/bpf_reader.go:173-185).
func TestBpfReader_PartialCPUPopulation(t *testing.T) {
	cases := []struct {
		name        string
		numCPUs     int
		populated   map[int]uint64 // cpuIndex -> EventsTotal
		expectedSum uint64
	}{
		{
			name:        "eight_cpus_three_populated",
			numCPUs:     8,
			populated:   map[int]uint64{0: 100, 3: 200, 7: 300},
			expectedSum: 600,
		},
		{
			name:        "sixtyfour_cpus_sparse",
			numCPUs:     64,
			populated:   map[int]uint64{0: 1, 16: 2, 32: 4, 48: 8, 63: 16},
			expectedSum: 31,
		},
		{
			name:        "single_cpu_populated",
			numCPUs:     1,
			populated:   map[int]uint64{0: 999},
			expectedSum: 999,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			perCPU := make([][]byte, tc.numCPUs)
			for i := range perCPU {
				b := make([]byte, 128)
				if v, ok := tc.populated[i]; ok {
					binary.LittleEndian.PutUint64(b[0:8], v)
				}
				perCPU[i] = b
			}

			var total Tier1Stats
			for _, cpuData := range perCPU {
				stats, err := ParseTier1Stats(cpuData)
				require.NoError(t, err, "ParseTier1Stats must succeed on 128-byte input")
				require.NotNil(t, stats)
				total.EventsTotal += stats.EventsTotal
			}

			assert.Equal(t, tc.expectedSum, total.EventsTotal,
				"partial-population aggregate must equal sum of populated CPUs only")
		})
	}
}

// TestBpfReader_ParseTier1Stats_ShortBuffer asserts the bounds-check branch at
// pkg/commonmon/bpf_reader.go:174-175. For any input length < 128, the parser
// must return (nil, non-nil error) and must NOT panic.
//
// SUT seam: ParseTier1Stats bounds check (line 174).
func TestBpfReader_ParseTier1Stats_ShortBuffer(t *testing.T) {
	cases := []struct {
		name string
		size int
	}{
		{"empty", 0},
		{"partial_1", 1},
		{"partial_64", 64},
		{"partial_127", 127},
		{"boundary_127", 127},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := make([]byte, tc.size)

			// Must not panic on any sub-128-byte input.
			require.NotPanics(t, func() {
				_, _ = ParseTier1Stats(data)
			}, "ParseTier1Stats must not panic on short input")

			stats, err := ParseTier1Stats(data)
			require.Error(t, err, "ParseTier1Stats must return non-nil error on len(data) < 128")
			require.Nil(t, stats, "ParseTier1Stats must return nil pointer on bounds-check failure")
		})
	}
}

// TestBpfReader_ParseTier1ConnInfo_ShortBuffer asserts the bounds-check branch
// at pkg/commonmon/bpf_reader.go:207-209. For any input length < 64, the
// parser must return (nil, non-nil error) and must NOT panic.
//
// SUT seam: ParseTier1ConnInfo bounds check (line 207).
func TestBpfReader_ParseTier1ConnInfo_ShortBuffer(t *testing.T) {
	cases := []struct {
		name string
		size int
	}{
		{"empty", 0},
		{"partial_1", 1},
		{"partial_32", 32},
		{"partial_63", 63},
		{"boundary_63", 63},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := make([]byte, tc.size)

			// Must not panic on any sub-64-byte input.
			require.NotPanics(t, func() {
				_, _ = ParseTier1ConnInfo(data)
			}, "ParseTier1ConnInfo must not panic on short input")

			info, err := ParseTier1ConnInfo(data)
			require.Error(t, err, "ParseTier1ConnInfo must return non-nil error on len(data) < 64")
			require.Nil(t, info, "ParseTier1ConnInfo must return nil pointer on bounds-check failure")
		})
	}
}

// TestBpfReader_InvalidFD_PerCPUArray asserts that ReadPerCPUArray returns a
// non-nil error (and does not panic) when the reader holds an invalid file
// descriptor. This covers the "invalid map FD" branch at
// pkg/commonmon/bpf_reader.go:49-51 without requiring a real eBPF map. Same
// package as the SUT lets us set the unexported `fd` field directly.
//
// SUT seam: BPFMapReader.ReadPerCPUArray invalid-FD branch.
func TestBpfReader_InvalidFD_PerCPUArray(t *testing.T) {
	cases := []struct {
		name string
		fd   int
	}{
		{"negative_one", -1},
		{"negative_large", -999},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := &BPFMapReader{fd: tc.fd}

			require.NotPanics(t, func() {
				_, _ = r.ReadPerCPUArray(0, 128, 8)
			}, "ReadPerCPUArray must not panic on invalid fd")

			values, err := r.ReadPerCPUArray(0, 128, 8)
			require.Error(t, err, "ReadPerCPUArray must return error on invalid fd")
			require.Nil(t, values, "ReadPerCPUArray must return nil values on invalid fd")
			assert.Contains(t, err.Error(), "invalid map FD",
				"error message must identify the invalid FD branch")
		})
	}
}

// TestBpfReader_InvalidFD_IterateHashMap asserts that IterateHashMap returns a
// non-nil error (and does not panic) when the reader holds an invalid file
// descriptor. Covers the "invalid map FD" branch at
// pkg/commonmon/bpf_reader.go:222-224.
//
// SUT seam: BPFMapReader.IterateHashMap invalid-FD branch.
func TestBpfReader_InvalidFD_IterateHashMap(t *testing.T) {
	r := &BPFMapReader{fd: -1}

	require.NotPanics(t, func() {
		_ = r.IterateHashMap(8, 16, func(_, _ []byte) error { return nil })
	}, "IterateHashMap must not panic on invalid fd")

	called := false
	err := r.IterateHashMap(8, 16, func(_, _ []byte) error {
		called = true
		return nil
	})
	require.Error(t, err, "IterateHashMap must return error on invalid fd")
	assert.False(t, called, "callback must NOT be invoked when fd is invalid")
	assert.Contains(t, err.Error(), "invalid map FD",
		"error message must identify the invalid FD branch")
}

// makeDivergentValues builds a per-CPU uint64 slice of length numCPUs where
// only the indices listed in `populated` are non-zero. Used by the divergence
// table to construct sparse fixtures concisely.
func makeDivergentValues(numCPUs int, populated map[int]uint64) []uint64 {
	v := make([]uint64, numCPUs)
	for i, val := range populated {
		v[i] = val
	}
	return v
}
