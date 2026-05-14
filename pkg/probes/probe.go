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

import (
	"context"

	"github.com/prometheus/client_golang/prometheus"
)

// Event is a decoded probe event. Probes own the event shape — core
// does not mandate fields beyond ProbeName + TimestampNs + PID. Probe-
// specific fields land under Data and are downcast by Sink consumers
// keyed on ProbeName.
//
// Generalized from pkg/aimon/common/AIFrameworkEvent + the
// pkg/aimon/vllm/vllm_marker_monitor.go outEventCh channel-based emit
// (line 131, 1171-1177) for vendor-neutral kernel-probe usage.
type Event struct {
	// ProbeName identifies the originating probe (e.g. "scheduler",
	// "memory", "thermal"). Used by Sink to route without type-
	// asserting on Data first. MUST be unique across the registry
	// and stable across restarts (used as a Prometheus label value).
	ProbeName string

	// TimestampNs is the kernel-side event timestamp (CLOCK_MONOTONIC
	// nanoseconds since boot).
	TimestampNs uint64

	// PID is the process the event was attributed to, or 0 if N/A
	// (e.g., scheduler ctx-switch events on idle).
	PID uint32

	// Data is the probe-specific decoded struct (e.g.
	// scheduler.SwitchEvent landed in Plan 07-09). Sink consumers
	// downcast by ProbeName.
	Data any
}

// Sink consumes events emitted by ProbeProvider.Start. Core implements
// Sink to fan out into Prometheus collectors / metric updates / per-
// probe state.
//
// Implementations MUST NOT block on Emit longer than the probe's
// ringbuf read cycle (~50ms). Implementations MAY drop on saturation;
// on drop they SHOULD increment a per-probe dropped-events counter
// (mirrors pkg/aimon/vllm/vllm_marker_monitor.go:1171-1177
// outEventsDropped).
//
// On ctx cancellation Sink.Emit MUST return ctx.Err() (so the calling
// probe goroutine can drain + Detach + return cleanly within the
// Phase 6 PROD-01 10s shutdown bound).
type Sink interface {
	Emit(ctx context.Context, evt Event) error
}

// ProbeProvider is the contract every probe package implements.
// Mirrors FrameworkMonitor at pkg/aimon/common/monitor_interface.go:153-181
// with two differences:
//  1. Verbs renamed for kernel-probe context (LoadProbes instead of
//     LoadEBPFPrograms; push-via-Sink instead of ProcessEvent pull).
//  2. AttachProbes/DetachProbes are PID-agnostic — probe owns its
//     attach lifecycle internally (kprobes are global, not per-PID).
//
// See D-10 in .planning/phases/07-plugin-architecture/07-CONTEXT.md.
type ProbeProvider interface {
	// Name returns the probe name. MUST be unique across the registry
	// and stable across restarts (used as a Prometheus label value).
	Name() string

	// LoadProbes parses + loads the BPF object. Idempotent.
	LoadProbes(ctx context.Context) error

	// AttachProbes attaches loaded programs to their hook points.
	// Idempotent — safe to call after a previous Detach.
	AttachProbes(ctx context.Context) error

	// DetachProbes detaches programs and releases attach handles. Does
	// NOT unload the collection — call LoadProbes to fully tear down.
	DetachProbes(ctx context.Context) error

	// Start spawns the ringbuf consumer goroutine. The goroutine reads
	// the probe's ringbuf, decodes events, and calls sink.Emit per
	// event. Start returns once the goroutine has been spawned; the
	// goroutine itself runs until ctx is cancelled.
	//
	// Errors from the goroutine surface via the Phase 3 errgroup that
	// wraps Start (see Plan 07-03 main.go integration). On ctx.Done,
	// the goroutine drains the ringbuf, calls DetachProbes(ctx), and
	// returns.
	//
	// Per Landmine 10 (RESEARCH.md): a non-context-cancel error from
	// Start WILL cancel sibling errgroup workers — hard-failure path.
	// The soft-failure (Initialize/Load/Attach) path is documented in
	// the Registry.LoadAndAttachAll degrade-and-continue body
	// (Plan 07-04).
	Start(ctx context.Context, sink Sink) error

	// Collectors returns Prometheus collectors owned by this probe.
	// Mirrors pkg/aimon/common/monitor_interface.go:170 GetMetrics()
	// for v2 unification symmetry (D-12). Plan 07-04 calls Collectors
	// at registration time and wires them through the exporter.
	Collectors() []prometheus.Collector
}
