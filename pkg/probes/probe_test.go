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

package probes

import "testing"

// Phase 7 Wave-0 t.Skip scaffolds per CONTEXT.md D-16.
// Each test is un-gated by the plan referenced in its Skip reason.

func TestSinkContract(t *testing.T) {
	t.Skip("Phase 7 D-16 — un-gated by Plan 07-04 (Sink.Emit signature + plugin_health sink integration per D-07/D-10)")
}

func TestSinkContextCancel(t *testing.T) {
	t.Skip("Phase 7 D-16 — un-gated by Plan 07-04 (Sink.Emit returns ctx.Err() on cancelled context — required by Landmine 10 dichotomy)")
}

func TestSinkPushSemantics(t *testing.T) {
	t.Skip("Phase 7 D-16 — un-gated by Plan 07-09 (scheduler probe non-blocking emit + drop counter; analog pkg/aimon/vllm/vllm_marker_monitor.go:1171-1177)")
}

func TestErrgroupShutdown(t *testing.T) {
	t.Skip("Phase 7 D-16 — un-gated by Plan 07-03 (probe goroutines join main.go parent errgroup; ctx-cancel reaps within 10s per Phase 6 PROD-01 D-13)")
}
