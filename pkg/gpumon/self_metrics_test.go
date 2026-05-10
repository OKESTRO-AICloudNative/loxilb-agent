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
	"testing"
)

// Wave 0 (Plan 06-01) scaffolds for PROD-03 (CONTEXT.md D-25).
// Un-gated by Plan 06-03 (PROD-03 self-metrics) — that plan adds
// agentBuildInfo, agentStartTime, agentErrorsTotal *prometheus.CounterVec,
// and the Component* enum (ComponentGRPC|...|ComponentCardinality), then
// replaces these t.Skip calls with prometheus/testutil assertions.

func TestBuildInfoPopulated(t *testing.T) {
	t.Skip("Wave 0 scaffold — un-gated by Plan 06-03 (PROD-03 self-metrics)")
}

func TestUptimeMonotonic(t *testing.T) {
	t.Skip("Wave 0 scaffold — un-gated by Plan 06-03 (PROD-03 self-metrics)")
}

func TestErrorsTotalAllComponentsPresent(t *testing.T) {
	t.Skip("Wave 0 scaffold — un-gated by Plan 06-03 (PROD-03 self-metrics)")
}
