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

package tools

import (
	"testing"
	"time"
)

// PROD-06 boundary tests for validateTimeRange. Wave 0 scaffolds (Plan
// 06-01) un-gated by Plan 06-06 implementation of validateTimeRange in
// pkg/mcp/tools/bounds.go. TestMCPStopIdempotent moved to
// pkg/mcp/server_test.go (same-package access required for the unexported
// cancelFn field — see Plan 06-06 Task 4).

// TestTimeseriesRejectsRangeTooWide pins D-17 max_range = 30d. A 31-day
// range must reject with Code = "range_too_wide".
func TestTimeseriesRejectsRangeTooWide(t *testing.T) {
	end := time.Now()
	start := end.Add(-31 * 24 * time.Hour)
	be := validateTimeRange(start, end, time.Minute)
	if be == nil {
		t.Fatal("31-day range must be rejected")
	}
	if be.Code != "range_too_wide" {
		t.Fatalf("want code 'range_too_wide', got %q", be.Code)
	}
}

// TestTimeseriesRejectsTooManyPoints pins D-17 max_points = 10000. A
// 10001-second range at 1s step yields 10001 points — must reject.
func TestTimeseriesRejectsTooManyPoints(t *testing.T) {
	end := time.Now()
	start := end.Add(-10001 * time.Second)
	be := validateTimeRange(start, end, time.Second)
	if be == nil {
		t.Fatal("10001 points must be rejected")
	}
	if be.Code != "range_too_wide" {
		t.Fatalf("want code 'range_too_wide', got %q", be.Code)
	}
}

// TestTimeseriesAcceptsExactly30d pins Pitfall 8 inclusive boundary:
// exactly 30 days must accept. 30*24*60 = 43200 minutes; with step = 5m
// the points budget is 8640, well under 10000.
func TestTimeseriesAcceptsExactly30d(t *testing.T) {
	end := time.Now()
	start := end.Add(-30 * 24 * time.Hour)
	be := validateTimeRange(start, end, 5*time.Minute)
	if be != nil {
		t.Fatalf("exact 30-day boundary must accept, got code=%q msg=%q",
			be.Code, be.Message)
	}
}
