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
)

// Wave 0 (Plan 06-01) scaffolds for PROD-06 (CONTEXT.md D-25).
// Un-gated by Plan 06-06 (PROD-06 MCP time-range bounds + Stop idempotency).
// Plan 06-06 adds validateTimeRange(start, end, step) *boundsError and
// makes MCPServer.Stop idempotent (see Pitfall 7), then replaces these
// t.Skip calls with full assertions. TestMCPStopIdempotent may be relocated
// to pkg/mcp/server_test.go if reaching unexported cancelFn requires
// same-package placement — that's a Plan 06-06 implementation detail.

func TestTimeseriesRejectsRangeTooWide(t *testing.T) {
	t.Skip("Wave 0 scaffold — un-gated by Plan 06-06 (PROD-06 MCP time-range bounds)")
}

func TestTimeseriesRejectsTooManyPoints(t *testing.T) {
	t.Skip("Wave 0 scaffold — un-gated by Plan 06-06 (PROD-06 MCP time-range bounds)")
}

func TestTimeseriesAcceptsExactly30d(t *testing.T) {
	t.Skip("Wave 0 scaffold — un-gated by Plan 06-06 (PROD-06 MCP time-range bounds)")
}

func TestMCPStopIdempotent(t *testing.T) {
	t.Skip("Wave 0 scaffold — un-gated by Plan 06-06 (PROD-06 MCPServer.Stop idempotency — see Pitfall 7)")
}
