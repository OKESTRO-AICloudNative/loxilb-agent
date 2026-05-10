/*
 * Copyright (c) 2024 loxilb-io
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

// Package tools — bounds.go owns shared validators for MCP tool input.
//
// PROD-06 / Phase 6 D-17 + D-20:
//   - validateTimeRange enforces hardcoded time-range bounds shared by all
//     tools that accept (start, end, step) args. v1 hardcodes; promote to
//     ThresholdsConfig in a 6.x amendment if real deployments hit the bounds.
//   - boundsError carries a stable Code field that MCP tool handlers
//     surface as the [code] prefix in mcp.NewToolResultError messages.
//
// RESEARCH Assumption A1 (verified at Plan 06-06 commit time): mcp-go
// v0.43.2 NewToolResultError takes a single message string (see
// $GOMODCACHE/github.com/mark3labs/mcp-go@v0.43.2/mcp/utils.go:393:
// `func NewToolResultError(text string) *CallToolResult`). The [code]
// prefix encoding is the conservative form that works with this signature
// and would also work if the API later grew a two-arg shape.
//
// PATTERNS.md finding #1 (Open Question 3 RESOLVED): pkg/mcp/discovery
// .AgentRegistry has no explicit Stop() method (verified at registry.go:
// 69-99 — `grep -c "func.*Stop" pkg/mcp/discovery/registry.go` returns 0).
// MCPServer.Stop relies on context cancellation to unwind the registry's
// refreshAgents loop; an explicit slog.Debug trace in server.go documents
// that path for future contributors.
package tools

import (
	"fmt"
	"time"
)

const (
	// mcpMaxRange is the maximum allowed (end - start) per D-17, inclusive
	// per Pitfall 8. Matches "30 days" without off-by-one rejection.
	mcpMaxRange = 30 * 24 * time.Hour
	// mcpMinStep normalizes ultra-fine resolution to a 1-second floor.
	// Operator-supplied step < 1s silently raises to 1s before points
	// computation; this prevents int division by zero / overflow.
	mcpMinStep = time.Second
	// mcpMaxPoints is the maximum number of timeseries points returned in
	// a single query. Caps cascading Prometheus query cost.
	mcpMaxPoints = 10000
)

// boundsError is the structured-error envelope returned by validateTimeRange
// (and other Phase 6+ MCP validators). Tool handlers convert it to
// mcp.NewToolResultError(fmt.Sprintf("[%s] %s", e.Code, e.Message)) per D-20.
//
// Code values are the stable D-20 set:
//   - "invalid_argument"   — bad caller input (parse failure, out-of-order)
//   - "range_too_wide"     — bounds violation (max_range or max_points)
//   - "agent_unreachable"  — discovery / network failure
//   - "prometheus_error"   — upstream Prometheus failure
//   - "internal"           — unexpected condition (marshal failure, etc.)
type boundsError struct {
	Code    string
	Message string
}

func (e *boundsError) Error() string { return e.Message }

// validateTimeRange enforces D-17 hardcoded bounds. Returns nil on accept
// (range valid + within bounds). Returns *boundsError with Code one of
// {"invalid_argument", "range_too_wide"} on rejection.
//
// Pitfall 8: mcpMaxRange is INCLUSIVE — exactly 30 days is accepted. The
// error message ("max_range=30d (inclusive)") makes the inclusivity
// explicit so off-by-one rejections don't surface mysteriously.
//
// Step normalization: any step < 1s is silently raised to 1s before
// computing the points budget. This matches D-17 "min_step = 1s" and
// guards against division by zero.
func validateTimeRange(start, end time.Time, step time.Duration) *boundsError {
	if !end.After(start) {
		return &boundsError{
			Code:    "invalid_argument",
			Message: "end_time must be after start_time",
		}
	}
	rng := end.Sub(start)
	if rng > mcpMaxRange {
		return &boundsError{
			Code:    "range_too_wide",
			Message: fmt.Sprintf("max_range=30d (inclusive), requested=%s", rng.Round(time.Minute)),
		}
	}
	if step < mcpMinStep {
		step = mcpMinStep
	}
	points := int(rng / step)
	if points > mcpMaxPoints {
		return &boundsError{
			Code: "range_too_wide",
			Message: fmt.Sprintf("max_points=%d, requested=%d (range=%s, step=%s)",
				mcpMaxPoints, points, rng, step),
		}
	}
	return nil
}
