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
	"bytes"
	"log/slog"
	"strings"
	"sync"
	"testing"
)

// PROD-04 / Phase 6 Plan 06-04 (CONTEXT.md D-12 + Landmine #6).
// Behavioural assertions for BoundedLabelGuard cap-with-counter shim.

func TestCardinalityCapDropsAndCounts(t *testing.T) {
	var dropCount int
	var dropMu sync.Mutex
	g := NewBoundedLabelGuard("test_metric", 3, func(labels []string) {
		dropMu.Lock()
		dropCount++
		dropMu.Unlock()
	})

	want := []bool{true, true, true, false, false}
	tuples := [][]string{
		{"pid1", "kern_a"},
		{"pid2", "kern_b"},
		{"pid3", "kern_c"},
		{"pid4", "kern_d"}, // cap hit
		{"pid5", "kern_e"}, // cap hit
	}
	for i, tup := range tuples {
		got := g.Allow(tup...)
		if got != want[i] {
			t.Fatalf("tuple %d %v: want Allow=%v, got %v", i, tup, want[i], got)
		}
	}

	dropMu.Lock()
	if dropCount != 2 {
		t.Fatalf("want onDrop invoked twice, got %d", dropCount)
	}
	dropMu.Unlock()

	// Already-seen still allowed even at cap.
	if !g.Allow("pid1", "kern_a") {
		t.Fatal("already-seen tuple must remain allowed after cap-hit")
	}
}

func TestCardinalityWarnRateLimited(t *testing.T) {
	// Capture slog output to verify rate-limit.
	var buf bytes.Buffer
	saved := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})))
	defer slog.SetDefault(saved)

	g := NewBoundedLabelGuard("test_metric", 1, nil)
	g.Allow("seen") // fills the cap

	for i := 0; i < 10; i++ {
		g.Allow("overflow", string(rune('a'+i)))
	}

	warnCount := strings.Count(buf.String(), "level=WARN")
	if warnCount != 1 {
		t.Fatalf("want exactly 1 WARN line under 1/min rate-limit, got %d (buf=%q)", warnCount, buf.String())
	}
}

func TestCardinalityAllowsAlreadySeen(t *testing.T) {
	g := NewBoundedLabelGuard("test_metric", 2, nil)
	if !g.Allow("a", "x") {
		t.Fatal("first tuple must be allowed")
	}
	if !g.Allow("b", "y") {
		t.Fatal("second tuple must be allowed")
	}
	// Cap exhausted (2/2). Re-asking for already-seen must still succeed.
	if !g.Allow("a", "x") {
		t.Fatal("already-seen tuple must remain allowed even at cap")
	}
	// New tuple must be rejected.
	if g.Allow("c", "z") {
		t.Fatal("new tuple at cap must be rejected")
	}
}
