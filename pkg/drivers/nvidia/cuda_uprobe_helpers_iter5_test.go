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

// Plan 9.1-07 iter#5 — plugin coverage uplift for the helper functions in
// cuda_uprobe.go that were not exercised by iter#3:
//
//   - Close() — line 1100-1103, wraps Stop() and returns nil.
//   - findCUDARuntimeLibrary() — line 1110-1133, exercises the searchPaths
//     fall-through plus the /proc-scan fallback (Tier-3).
//   - scanProcMapsForCUDART() — line 1136-1165, opens /proc and scans for
//     libcudart-bearing process maps.
//   - isPIDDir() — line 1168-1175, pure string predicate.
//   - scanMapsFile() — line 1178-1202, parses a /proc/<pid>/maps text fixture.
//
// All tests run without CAP_BPF. Filesystem-fixture tests use t.TempDir.

package nvidia

import (
	"os"
	"path/filepath"
	"regexp"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCUDAUprobeMonitor_Close_WrappingStop verifies that Close on a
// not-running monitor returns nil (Stop's CAS short-circuits at line 985-987).
// We construct directly to avoid touching the constructor's /proc scan.
func TestCUDAUprobeMonitor_Close_WrappingStop(t *testing.T) {
	m := &CUDAUprobeMonitor{
		stopCh: make(chan struct{}),
	}
	// running=0 already; Close → Stop short-circuits.
	err := m.Close()
	require.NoError(t, err, "Close on never-started monitor must return nil")
}

// TestCUDAUprobeMonitor_Close_AfterRunningCAS verifies the running=1 → 0
// transition path: when running is set to 1, Stop's CAS succeeds, closes the
// stopCh, and cleanup runs against an empty links slice.
func TestCUDAUprobeMonitor_Close_AfterRunningCAS(t *testing.T) {
	m := &CUDAUprobeMonitor{
		stopCh: make(chan struct{}),
	}
	atomic.StoreInt64(&m.running, 1)

	require.NotPanics(t, func() {
		err := m.Close()
		assert.NoError(t, err)
	}, "Close after running=1 must not panic on empty links/objs")

	// After Close, running is reset to 0.
	assert.Equal(t, int64(0), atomic.LoadInt64(&m.running),
		"Close must reset running=0")
}

// TestIsPIDDir_Predicate exercises the digit-string predicate (line 1168-1175):
// returns true iff all chars are digits AND the string is non-empty.
func TestIsPIDDir_Predicate(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want bool
	}{
		{"empty_string_is_false", "", false},
		{"single_digit_is_true", "5", true},
		{"all_digits_is_true", "12345", true},
		{"leading_letter_is_false", "p123", false},
		{"trailing_letter_is_false", "123p", false},
		{"all_letters_is_false", "abc", false},
		{"mixed_alnum_is_false", "1a2", false},
		{"dash_is_false", "-1", false},
		{"dot_is_false", "1.5", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := isPIDDir(tc.in)
			assert.Equal(t, tc.want, got, "isPIDDir(%q)", tc.in)
		})
	}
}

// TestScanMapsFile_FindsCUDART writes a synthetic /proc/<pid>/maps fixture
// containing a libcudart.so line and asserts scanMapsFile extracts the path.
func TestScanMapsFile_FindsCUDART(t *testing.T) {
	dir := t.TempDir()
	mapsPath := filepath.Join(dir, "maps")

	content := `00400000-00401000 r-xp 00000000 fd:00 1234 /usr/bin/python3
7f0000000000-7f0000001000 r-xp 00000000 fd:00 5678 /usr/local/cuda/lib64/libcudart.so.12.0
7fff00000000-7fff00001000 rw-p 00000000 00:00 0 [stack]
`
	require.NoError(t, os.WriteFile(mapsPath, []byte(content), 0o644))

	pattern := regexp.MustCompile(`libcudart\.so[.\d]*`)
	got, err := scanMapsFile(mapsPath, pattern)
	require.NoError(t, err)
	assert.Equal(t, "/usr/local/cuda/lib64/libcudart.so.12.0", got,
		"scanMapsFile must extract the libcudart pathname (last field)")
}

// TestScanMapsFile_NoMatch — a maps file with no libcudart line returns
// ("", nil) per the function contract.
func TestScanMapsFile_NoMatch(t *testing.T) {
	dir := t.TempDir()
	mapsPath := filepath.Join(dir, "maps")

	content := `00400000-00401000 r-xp 00000000 fd:00 1234 /usr/bin/python3
7f0000000000-7f0000001000 r-xp 00000000 fd:00 5678 /usr/lib/x86_64-linux-gnu/libc.so.6
`
	require.NoError(t, os.WriteFile(mapsPath, []byte(content), 0o644))

	pattern := regexp.MustCompile(`libcudart\.so[.\d]*`)
	got, err := scanMapsFile(mapsPath, pattern)
	require.NoError(t, err, "no-match path must return nil error")
	assert.Empty(t, got, "no-match path must return empty string")
}

// TestScanMapsFile_FileMissing — open failure returns an error.
func TestScanMapsFile_FileMissing(t *testing.T) {
	pattern := regexp.MustCompile(`libcudart`)
	_, err := scanMapsFile("/nonexistent/path/maps", pattern)
	require.Error(t, err, "missing file must return error")
}

// TestScanMapsFile_ShortLine — a line with <6 fields fails the format check
// and is skipped (no false positive).
func TestScanMapsFile_ShortLine(t *testing.T) {
	dir := t.TempDir()
	mapsPath := filepath.Join(dir, "maps")
	// This line MATCHES the regex but has only 3 fields → skipped.
	content := "libcudart.so junk\n"
	require.NoError(t, os.WriteFile(mapsPath, []byte(content), 0o644))

	pattern := regexp.MustCompile(`libcudart\.so[.\d]*`)
	got, err := scanMapsFile(mapsPath, pattern)
	require.NoError(t, err)
	assert.Empty(t, got, "short-line entries must not be returned")
}

// TestFindCUDARuntimeLibrary_NotFound — passing an empty searchPaths AND
// having no /proc-scan match (the test process is unlikely to have
// libcudart loaded) → returns the "not found" error.
//
// We pass an explicit non-empty slice with a guaranteed-missing path so the
// fall-through to scanProcMapsForCUDART happens; if the test env happens
// to have a real CUDA process running we'd get a path back. We accept
// either outcome: error-or-success-with-path are both valid for a function
// that scans the system, but we MUST get a non-panic deterministic call.
func TestFindCUDARuntimeLibrary_DeterministicCall(t *testing.T) {
	require.NotPanics(t, func() {
		_, _ = findCUDARuntimeLibrary([]string{"/nonexistent/libcudart.so"})
	}, "findCUDARuntimeLibrary must not panic for any input")
}

// TestFindCUDARuntimeLibrary_EmptySearchPaths_FallsBackToDefaults — empty
// slice triggers the defaults fallback at line 1114-1116. Same
// deterministic-call assertion: the function MUST run without panic.
func TestFindCUDARuntimeLibrary_EmptySearchPaths_FallsBackToDefaults(t *testing.T) {
	require.NotPanics(t, func() {
		_, _ = findCUDARuntimeLibrary([]string{})
	}, "empty searchPaths must not panic (fall back to defaults)")
}

// TestFindCUDARuntimeLibrary_HitsCustomPath — when searchPaths contains a
// path that exists, the first iteration's os.Stat succeeds and the function
// returns that path immediately (no /proc scan).
func TestFindCUDARuntimeLibrary_HitsCustomPath(t *testing.T) {
	// /dev/null exists on Linux; the function uses os.Stat which doesn't
	// care whether the file is a real ELF. Any existing path satisfies
	// the os.Stat check at line 1118-1122.
	got, err := findCUDARuntimeLibrary([]string{"/dev/null", "/etc/passwd"})
	require.NoError(t, err)
	assert.Equal(t, "/dev/null", got,
		"first-existing path must be returned (no further iteration)")
}

// TestScanProcMapsForCUDART_DeterministicCall — scanProcMapsForCUDART
// opens /proc, walks PID dirs, and may or may not find a libcudart-loading
// process. The test runs deterministically (no panic, returns either a
// path or "no CUDA process found").
func TestScanProcMapsForCUDART_DeterministicCall(t *testing.T) {
	require.NotPanics(t, func() {
		_, _ = scanProcMapsForCUDART()
	}, "scanProcMapsForCUDART must not panic on any /proc layout")
}
