//go:build linux

/*
 * Copyright (c) 2024-2026 loxilb-io
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at:
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 */

// Package commonmon compile-only regression test for the D-03 cgo CFLAGS pin
// (phase 02.0.5). Existence of this file under //go:build linux means: if cgo
// cannot resolve <bpf/bpf.h> via the in-tree libbpf submodule headers at
// gpu-ebpf/libbpf/src/build/usr/include/, the package fails to compile and
// `go test ./pkg/commonmon/...` exits nonzero. No runtime assertion is needed;
// the build IS the test.
//
// Remove only when the libbpf in-tree submodule is replaced or the cgo CFLAGS
// pin is consolidated elsewhere (Phase 4 BUILD-01 / Phase 5 CONF-01 may revisit).

package commonmon

import "testing"

// TestCgoCflagsPinCompiles is a no-op; its existence under //go:build linux is
// the test. See file header comment.
func TestCgoCflagsPinCompiles(t *testing.T) {
	t.Helper()
	// intentionally empty — compile-time-only assertion
}
