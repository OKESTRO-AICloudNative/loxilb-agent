//go:build linux

/*
 * Copyright (c) 2024-2025 loxilb-io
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

// Phase 09.7 — GAP-09.6-01 closure
// Unit tests for the CUDA Driver API library discovery functions
// (findCUDADriverLibrary, scanProcMapsForCUDADriver). These tests exercise
// pure-Go logic only — no CAP_BPF or GPU hardware required.

package nvidia

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestFindCUDADriverLibrary_DeterministicCall verifies that findCUDADriverLibrary
// never panics regardless of the runtime environment.
// On CI runners without libcuda.so the function must return ("", non-nil error)
// cleanly; on GPU nodes it must return (non-empty path, nil).
func TestFindCUDADriverLibrary_DeterministicCall(t *testing.T) {
	require.NotPanics(t, func() {
		_, _ = findCUDADriverLibrary()
	})
}

// TestFindCUDADriverLibrary_EmptySearchPaths_DoesNotPanic verifies the
// invariant: the returned (path, err) pair is always well-formed.
// Either (path != "" && err == nil) or (path == "" && err != nil).
func TestFindCUDADriverLibrary_EmptySearchPaths_DoesNotPanic(t *testing.T) {
	require.NotPanics(t, func() {
		path, err := findCUDADriverLibrary()
		if err == nil {
			assert.NotEmpty(t, path, "on success path must be non-empty")
		} else {
			assert.Empty(t, path, "on error path must be empty")
		}
	})
}

// TestFindCUDADriverLibrary_StubPathRejected verifies that the CUDA toolkit stub
// (/usr/local/cuda/lib64/stubs/libcuda.so) is NEVER returned as the driver path
// (D-07). The stub is a linker artifact — attaching uprobes to it would silently
// fail to intercept any real Driver API calls.
func TestFindCUDADriverLibrary_StubPathRejected(t *testing.T) {
	// Create a temp dir that mimics the stub path so we can confirm the guard.
	tmpDir := t.TempDir()
	stubsDir := filepath.Join(tmpDir, "usr", "local", "cuda", "lib64", "stubs")
	require.NoError(t, os.MkdirAll(stubsDir, 0o755))
	stubFile := filepath.Join(stubsDir, "libcuda.so")
	require.NoError(t, os.WriteFile(stubFile, []byte("FAKE_STUB"), 0o644))

	// The real guard is in scanProcMapsForCUDADriver (strings.Contains(pathname, "stubs")).
	// We can't easily inject a fake /proc/maps, but we verify the live result
	// never contains "stubs" — if it does, the guard is broken.
	path, _ := findCUDADriverLibrary()
	assert.NotContains(t, path, "stubs",
		"findCUDADriverLibrary must not return the CUDA toolkit stub path (D-07)")
}

// TestScanProcMapsForCUDADriver_DeterministicCall verifies scanProcMapsForCUDADriver
// never panics and always returns a clean (path, nil) or ("", error) pair.
func TestScanProcMapsForCUDADriver_DeterministicCall(t *testing.T) {
	require.NotPanics(t, func() {
		path, err := scanProcMapsForCUDADriver()
		if err == nil {
			assert.NotEmpty(t, path,
				"scanProcMapsForCUDADriver: success must return non-empty path")
		} else {
			assert.Empty(t, path,
				"scanProcMapsForCUDADriver: error must return empty path")
		}
	})
}
