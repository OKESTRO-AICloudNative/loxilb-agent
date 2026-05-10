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

package mcp

import (
	"context"
	"io"
	"log/slog"
	"testing"
)

// TestMCPStopIdempotent enforces PROD-06 D-18 / Pitfall 7: a double Stop()
// call must not panic. The first call cancels the parent context and nils
// out s.cancelFn; the second call is a no-op.
//
// This test lives in package mcp (not pkg/mcp/tools) because it touches
// the unexported MCPServer.cancelFn field. The Wave-0 placeholder in
// pkg/mcp/tools/timeseries_bounds_test.go was removed when this test
// landed.
//
// Field names verified at pkg/mcp/server.go:34-42 (struct MCPServer):
//
//	log      *slog.Logger
//	cancelFn context.CancelFunc
func TestMCPStopIdempotent(t *testing.T) {
	// Build a minimal MCPServer that satisfies Stop's preconditions: a
	// non-nil log (Stop calls s.log.Info / s.log.Debug) and a non-nil
	// cancelFn (so the first-call branch fires). httpServer left nil —
	// the http branch is gated on `s.httpServer != nil` and we don't
	// need to exercise StreamableHTTPServer.Shutdown here.
	_, cancel := context.WithCancel(context.Background())
	s := &MCPServer{
		log:      noopLoggerForTest(t),
		cancelFn: cancel,
	}

	// First Stop: cancels the context, sets cancelFn = nil.
	s.Stop()
	if s.cancelFn != nil {
		t.Fatal("cancelFn must be nil after first Stop")
	}

	// Second Stop: must NOT panic.
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("second Stop panicked: %v", r)
		}
	}()
	s.Stop()
}

// noopLoggerForTest returns a slog.Logger that discards everything below
// the Error level. Phase 6 doesn't yet have a shared test-helper logger
// in pkg/mcp; this stays local until one materializes.
func noopLoggerForTest(t *testing.T) *slog.Logger {
	t.Helper()
	return slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelError}))
}
