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

package gpumon

import (
	"context"
	"log/slog"

	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/probes"
)

// probesSinkAdapter is the orchestrator's probes.Sink implementation
// (Phase 7 D-10). ProbeProvider.Start goroutines call Emit per decoded
// event; the adapter fans them out.
//
// Plan 07-09 ships the minimal contract-honoring sink: it respects the
// ctx-cancel contract (Emit returns ctx.Err() so a probe goroutine can
// drain + detach + return within the Phase 6 PROD-01 10s shutdown
// bound) and routes events to slog at debug level. Per-probe
// Prometheus accounting already lives in each probe's own Collectors()
// (e.g. pkg/probes/scheduler/collector.go); richer per-ProbeName
// fanout (correlation, gRPC enrichment) lands with Phase 8 K8s pod
// enrichment.
type probesSinkAdapter struct{}

// newProbesSink constructs the orchestrator's probes.Sink.
func newProbesSink() probes.Sink { return &probesSinkAdapter{} }

// Compile-time assertion.
var _ probes.Sink = (*probesSinkAdapter)(nil)

// Emit consumes one probe event. It is non-blocking by construction —
// it only logs — and honors the D-10 ctx-cancel contract.
func (a *probesSinkAdapter) Emit(ctx context.Context, evt probes.Event) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	slog.Debug("probe event",
		"probe", evt.ProbeName,
		"pid", evt.PID,
		"timestamp_ns", evt.TimestampNs)
	return nil
}
