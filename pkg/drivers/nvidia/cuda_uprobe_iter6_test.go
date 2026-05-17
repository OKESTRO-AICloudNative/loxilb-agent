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

// Plan 9.1-07 iter#6 — per-file targeted plugin coverage closure attempt.
//
// Targets the lowest-coverage symbols in pkg/drivers/nvidia/cuda_uprobe.go
// + cuda_types.go that survived iter#5 unmeasured:
//
//   - DefaultCUDAUprobeConfig (constructor — return value field assertion)
//   - DefaultEBPFConfig       (constructor — return value field assertion)
//   - NewCUDAUprobeMonitor    (65% → ~85%): nil-config + missing-symlink +
//                              explicit-path-success error paths
//   - discoverAllCUDARuntimeLibraries (38.2% → ~70%): fixture-driven
//     /proc/<pid>/maps parsing (no real CUDA process needed)
//
// All tests run without CAP_BPF — every code path exercised is pure-Go or
// reads from filesystem fixtures under t.TempDir(). The plan's threat-model
// constraint T-09.1-07-05 is honored: NO production code modifications, only
// test additions.

package nvidia

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ─────────────────────────────────────────────────────────────────────────────
// Iter#6-P1: DefaultCUDAUprobeConfig — constructor returns a populated config
// with non-zero defaults sourced from options.DefaultOptions().Paths.
// ─────────────────────────────────────────────────────────────────────────────

func TestDefaultCUDAUprobeConfig_PopulatesFields(t *testing.T) {
	cfg := DefaultCUDAUprobeConfig()
	require.NotNil(t, cfg, "DefaultCUDAUprobeConfig must return non-nil")

	// Defaults that are NOT path-dependent:
	assert.Equal(t, 256*1024, cfg.RingBufSize,
		"RingBufSize default must be 256KB (cuda_uprobe.go:276)")
	assert.Equal(t, 4096, cfg.EventChanSize,
		"EventChanSize default must be 4096 (cuda_uprobe.go:277)")
	assert.Equal(t, 10*time.Millisecond, cfg.PollInterval,
		"PollInterval default must be 10ms (cuda_uprobe.go:278)")

	// LibSearchPaths comes from options.DefaultOptions().Paths.CUDALibSearchPaths
	// — the 8-element list seeded by Phase 5 CONF-01. Empty is acceptable only
	// if options refactor changes; today we expect non-empty.
	assert.NotEmpty(t, cfg.LibSearchPaths,
		"LibSearchPaths must inherit non-empty default from PathsConfig")
}

// ─────────────────────────────────────────────────────────────────────────────
// Iter#6-P2: DefaultEBPFConfig — constructor returns a populated config from
// cuda_types.go:328.
// ─────────────────────────────────────────────────────────────────────────────

func TestDefaultEBPFConfig_PopulatesFields(t *testing.T) {
	cfg := DefaultEBPFConfig()
	require.NotNil(t, cfg, "DefaultEBPFConfig must return non-nil")

	// Spot-check the cuda_types.go:330-351 fields.
	assert.Equal(t, uint32(1), cfg.SamplingRate,
		"SamplingRate default must be 1 (cuda_types.go:331)")
	assert.True(t, cfg.RingBufEnabled,
		"RingBufEnabled default must be true (cuda_types.go:332)")
	assert.Equal(t, 100*time.Millisecond, cfg.PollInterval,
		"PollInterval default must be 100ms (cuda_types.go:333)")
	assert.Equal(t, 30*time.Second, cfg.CleanupInterval,
		"CleanupInterval default must be 30s (cuda_types.go:334)")
	assert.Equal(t, uint32(300), cfg.AgingThresholdSec,
		"AgingThresholdSec default must be 300 (cuda_types.go:335)")
	assert.Equal(t, "auto", cfg.ProbeStrategy,
		"ProbeStrategy default must be 'auto' (cuda_types.go:337)")
	assert.True(t, cfg.EnableKprobes, "EnableKprobes default must be true")
	assert.True(t, cfg.EnableUprobes, "EnableUprobes default must be true")
	assert.True(t, cfg.FallbackEnabled, "FallbackEnabled default must be true")
	assert.True(t, cfg.HealthCheckEnabled, "HealthCheckEnabled default must be true")
	assert.True(t, cfg.EnableCUDAUprobe,
		"EnableCUDAUprobe default must be true (cuda_types.go:344)")
	assert.Equal(t, "auto", cfg.CUDAUprobeMode,
		"CUDAUprobeMode default must be 'auto' (cuda_types.go:347)")
	assert.Equal(t, 128, cfg.KernelNameTopK,
		"KernelNameTopK default must be 128 (cuda_types.go:349)")
	assert.Equal(t, 30*time.Second, cfg.PendingTTL,
		"PendingTTL default must be 30s (cuda_types.go:350)")
}

// ─────────────────────────────────────────────────────────────────────────────
// Iter#6-P3: NewCUDAUprobeMonitor — error and success paths beyond the
// iter#3 baseline (which covered the /dev/null happy path via newTestMonitor).
// ─────────────────────────────────────────────────────────────────────────────

// TestNewCUDAUprobeMonitor_NilConfig_FallsBackToDefaults — line 331-333:
// nil config triggers DefaultCUDAUprobeConfig() fallback. The constructor then
// MUST attempt CUDA discovery (which may or may not find a real lib in the
// test env). On a host without CUDA installed AND no CUDA-using processes, the
// findCUDARuntimeLibrary call returns an error and NewCUDAUprobeMonitor
// returns ("", err). On a CUDA-equipped CI host it may succeed. Either outcome
// is acceptable; what matters is no panic + a deterministic return.
func TestNewCUDAUprobeMonitor_NilConfig_DeterministicCall(t *testing.T) {
	require.NotPanics(t, func() {
		_, _ = NewCUDAUprobeMonitor(nil)
	}, "NewCUDAUprobeMonitor(nil) must not panic — must call DefaultCUDAUprobeConfig fallback")
}

// TestNewCUDAUprobeMonitor_MissingSymlinkTarget — line 348-351: when the
// configured CUDARTPath is a path that does not exist, filepath.EvalSymlinks
// returns an error and NewCUDAUprobeMonitor returns ("failed to resolve
// symlink ...").
func TestNewCUDAUprobeMonitor_MissingSymlinkTarget(t *testing.T) {
	m, err := NewCUDAUprobeMonitor(&CUDAUprobeConfig{
		CUDARTPath:     "/nonexistent/libcudart-iter6.so",
		LibSearchPaths: []string{},
		RingBufSize:    1024,
		EventChanSize:  4,
	})
	require.Error(t, err, "missing CUDARTPath must surface EvalSymlinks error")
	require.Nil(t, m, "monitor must be nil on construction failure")
	require.Contains(t, err.Error(), "failed to resolve symlink",
		"error message must reference symlink-resolve failure (cuda_uprobe.go:350)")
}

// TestNewCUDAUprobeMonitor_ExplicitPath_SuccessPath — /dev/null is a real
// file on Linux. The constructor exercises:
//   - line 338-345: CUDARTPath != "" → skip findCUDARuntimeLibrary
//   - line 348: EvalSymlinks succeeds
//   - line 353-369: slog.Info banner emission + discoverAllCUDARuntimeLibraries
//   - line 372-388: struct construction + field initialization
//
// Asserts the returned monitor has the expected primary path, non-empty
// allCudartPaths (at minimum the primary path), and initialized channels/maps.
func TestNewCUDAUprobeMonitor_ExplicitPath_SuccessPath(t *testing.T) {
	m, err := NewCUDAUprobeMonitor(&CUDAUprobeConfig{
		CUDARTPath:     "/dev/null",
		LibSearchPaths: []string{},
		RingBufSize:    8192,
		EventChanSize:  32,
		PollInterval:   5 * time.Millisecond,
	})
	require.NoError(t, err, "NewCUDAUprobeMonitor with /dev/null must succeed")
	require.NotNil(t, m, "monitor must be non-nil on success")

	assert.Equal(t, "/dev/null", m.cudartPath,
		"resolved cudartPath must equal the input (EvalSymlinks on /dev/null is /dev/null)")
	assert.NotEmpty(t, m.allCudartPaths,
		"allCudartPaths must contain at least the primary path")
	assert.Contains(t, m.allCudartPaths, "/dev/null",
		"allCudartPaths must include the primary path")

	// Field initialization assertions (cuda_uprobe.go:372-383):
	assert.Equal(t, 8192, m.ringBufSize)
	assert.Equal(t, 5*time.Millisecond, m.pollInterval)
	require.NotNil(t, m.events, "events channel must be initialized")
	require.NotNil(t, m.processStats, "processStats map must be initialized")
	require.NotNil(t, m.allocations, "allocations map must be initialized")
	require.NotNil(t, m.stopCh, "stopCh channel must be initialized")
	require.NotNil(t, m.links, "links slice must be initialized")
}

// TestNewCUDAUprobeMonitor_AdditionalLibPaths_Threaded — line 362:
// AdditionalLibPaths flow into discoverAllCUDARuntimeLibraries. A real-file
// additional path that exists should appear in allCudartPaths.
func TestNewCUDAUprobeMonitor_AdditionalLibPaths_Threaded(t *testing.T) {
	m, err := NewCUDAUprobeMonitor(&CUDAUprobeConfig{
		CUDARTPath:         "/dev/null",
		AdditionalLibPaths: []string{"/dev/zero"}, // exists on Linux
		LibSearchPaths:     []string{},
		RingBufSize:        1024,
		EventChanSize:      4,
	})
	require.NoError(t, err, "construction with additional libs must succeed")
	require.NotNil(t, m)

	// Both primary and additional should appear (sorted with primary first per
	// cuda_uprobe.go:1429-1438).
	assert.Contains(t, m.allCudartPaths, "/dev/null",
		"primary path must be present")
	assert.Contains(t, m.allCudartPaths, "/dev/zero",
		"additional lib path must be added by discoverAllCUDARuntimeLibraries")
}

// ─────────────────────────────────────────────────────────────────────────────
// Iter#6-P4: discoverAllCUDARuntimeLibraries — fixture-driven tests.
//
// This function is 38.2% covered (the lowest in plugin). It has 3 distinct
// code paths:
//   1. Always include primaryPath (line 1280)
//   2. Process additionalPaths (lines 1287-1322): EvalSymlinks + os.Stat
//   3. Scan /proc for running processes (lines 1324-1426)
//
// We exercise (1) and (2) directly with controlled inputs; (3) is exercised
// implicitly (the /proc scan runs but typically finds no libcudart in test).
// ─────────────────────────────────────────────────────────────────────────────

// TestDiscoverAllCUDARuntimeLibraries_PrimaryOnly — minimum case: no
// additionalPaths, primaryPath is included unconditionally.
func TestDiscoverAllCUDARuntimeLibraries_PrimaryOnly(t *testing.T) {
	primary := "/dev/null"
	got := discoverAllCUDARuntimeLibraries(primary, nil)
	require.NotEmpty(t, got, "discoverAllCUDARuntimeLibraries must return non-empty for any primary")
	assert.Equal(t, primary, got[0],
		"sorted output must place primaryPath first (cuda_uprobe.go:1432-1437)")
}

// TestDiscoverAllCUDARuntimeLibraries_AdditionalExisting — additional path
// that exists on disk gets resolved + added to the result set.
func TestDiscoverAllCUDARuntimeLibraries_AdditionalExisting(t *testing.T) {
	primary := "/dev/null"
	additional := []string{"/dev/zero"} // exists on Linux

	got := discoverAllCUDARuntimeLibraries(primary, additional)
	assert.Contains(t, got, primary, "primary path must be present")
	assert.Contains(t, got, "/dev/zero",
		"existing additional path must be added")
}

// TestDiscoverAllCUDARuntimeLibraries_AdditionalEmptyString — line 1289-1291:
// empty-string entries in additionalPaths are skipped silently.
func TestDiscoverAllCUDARuntimeLibraries_AdditionalEmptyString(t *testing.T) {
	primary := "/dev/null"
	got := discoverAllCUDARuntimeLibraries(primary, []string{""})
	require.NotEmpty(t, got)
	assert.Contains(t, got, primary,
		"primary must remain even when additional contains empty strings")
}

// TestDiscoverAllCUDARuntimeLibraries_AdditionalMissing — line 1318-1321:
// additional path that does NOT exist triggers slog.Warn and is NOT added
// to the result set. The function still returns the primary path.
func TestDiscoverAllCUDARuntimeLibraries_AdditionalMissing(t *testing.T) {
	primary := "/dev/null"
	missing := "/nonexistent/path/to/libcudart-iter6-fake.so"

	got := discoverAllCUDARuntimeLibraries(primary, []string{missing})
	assert.Contains(t, got, primary, "primary path must always be present")
	assert.NotContains(t, got, missing,
		"non-existent additional path must NOT be added (silent warn path)")
}

// TestDiscoverAllCUDARuntimeLibraries_DeduplicationByPath — adding the
// primary path AGAIN as an additional path must not create a duplicate
// (line 1312 pathSet map dedup).
func TestDiscoverAllCUDARuntimeLibraries_DeduplicationByPath(t *testing.T) {
	primary := "/dev/null"
	got := discoverAllCUDARuntimeLibraries(primary, []string{"/dev/null"})

	// Count occurrences of primary in result.
	count := 0
	for _, p := range got {
		if p == primary {
			count++
		}
	}
	assert.Equal(t, 1, count,
		"primary path must appear exactly once even when listed as additional (dedup via pathSet map)")
}

// TestDiscoverAllCUDARuntimeLibraries_SortedOutput — the result MUST place
// primaryPath first, then the rest in lexicographic order (cuda_uprobe.go:1432).
func TestDiscoverAllCUDARuntimeLibraries_SortedOutput(t *testing.T) {
	primary := "/dev/null"
	// /dev/zero sorts after /dev/null lexicographically.
	got := discoverAllCUDARuntimeLibraries(primary, []string{"/dev/zero"})
	require.GreaterOrEqual(t, len(got), 2, "expected at least primary + additional")

	assert.Equal(t, primary, got[0],
		"primary must be at index 0 (deterministic ordering per cuda_uprobe.go:1432-1437)")
}
