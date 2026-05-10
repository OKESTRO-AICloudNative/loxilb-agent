//go:build linux

/*
 * Copyright (c) 2024 loxilb-io
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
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
	"os"
	"strings"
	"testing"
)

// TestShuttingDownPrecedesCancel is a source-text lint that pins the
// PROD-02 D-02 / Pitfall 1 ordering invariant: in the SIGTERM/SIGINT case
// of main.go's first select, shuttingDown.Store(true) MUST appear lexically
// BEFORE cancel(). Without this ordering, /readyz never returns 503 in time
// for the K8s endpoints controller to deregister the pod, and in-flight RPCs
// are aborted instead of drained through the existing 10s bounded shutdown.
//
// We grep main.go via os.ReadFile + strings.Index rather than the AST so the
// test is robust against trivial reformats while still tightly tied to the
// "shutdown signal received" anchor that has been stable since Phase 3.
func TestShuttingDownPrecedesCancel(t *testing.T) {
	src, err := os.ReadFile("../../main.go")
	if err != nil {
		t.Fatalf("read main.go: %v", err)
	}
	body := string(src)

	caseStart := strings.Index(body, "shutdown signal received")
	if caseStart < 0 {
		t.Fatalf("could not find SIGTERM case anchor 'shutdown signal received' in main.go")
	}
	region := body[caseStart:]
	endIdx := strings.Index(region, "break sigLoop")
	if endIdx < 0 {
		t.Fatalf("could not find 'break sigLoop' after SIGTERM case anchor in main.go")
	}
	region = region[:endIdx]

	storeIdx := strings.Index(region, "shuttingDown.Store(true)")
	cancelIdx := strings.Index(region, "cancel()")
	if storeIdx < 0 {
		t.Fatalf("shuttingDown.Store(true) missing from SIGTERM case in main.go (PROD-02 D-02)")
	}
	if cancelIdx < 0 {
		t.Fatalf("cancel() missing from SIGTERM case in main.go")
	}
	if storeIdx > cancelIdx {
		t.Fatalf("PROD-02 D-02 / Pitfall 1 violation: shuttingDown.Store(true) at offset %d MUST precede cancel() at offset %d in the SIGTERM case of main.go",
			storeIdx, cancelIdx)
	}
}
