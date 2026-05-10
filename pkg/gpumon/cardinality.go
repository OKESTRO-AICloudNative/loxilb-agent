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
	"log/slog"
	"strings"
	"sync"
	"time"
)

// PROD-04 / Phase 6 D-12 + Landmine #6.
//
// BoundedLabelGuard is a thread-safe, cap-with-counter shim around a
// Prometheus *MetricVec. It tracks the set of distinct label-value tuples
// observed and rejects NEW tuples once the cap is hit. Existing tuples
// continue to update normally.
//
// Why cap-with-counter and NOT a recency-driven LRU (Pitfall 2):
//
//	prometheus.client_golang's *MetricVec retains old label tuples until
//	DeleteLabelValues is called explicitly. A naive LRU that evicts entry X
//	would diverge from Prometheus state — the metric continues to expose
//	X's stale (often zero) value forever, defeating the purpose of the
//	cardinality bound.
//
// Cap-with-counter sidesteps this entirely: once N distinct tuples are
// observed, the (N+1)-th tuple is dropped. No eviction = no ghost values.
// Tradeoff: long-running pods accumulate up to N tuples even when their
// PIDs have exited; configurable cap (deferred to ThresholdsConfig in a
// 6.x amendment) lets ops tune.
//
// On cap-hit:
//  1. The new tuple is dropped (Allow returns false).
//  2. onDrop is invoked synchronously (typically wired to
//     recordError(ComponentCardinality, err) — Plan 06-03 surface).
//  3. A 1-per-minute slog.Warn fires with metric name + dropped labels;
//     the rate-limit prevents log floods under sustained cap pressure
//     (T-WARN-LOG-DOS).
type BoundedLabelGuard struct {
	mu         sync.Mutex
	seen       map[string]struct{}
	cap        int
	metricName string
	onDrop     func(droppedLabels []string)
	lastWarnAt time.Time
}

// NewBoundedLabelGuard constructs a guard for a single metric family.
// metricName is included in the slog.Warn payload on cap-hit; cap MUST
// be > 0 (panic-on-misuse). onDrop is the cap-hit callback (typically
// wired to recordError(ComponentCardinality, err) — see Plan 06-03).
func NewBoundedLabelGuard(metricName string, cap int, onDrop func([]string)) *BoundedLabelGuard {
	if cap <= 0 {
		panic("BoundedLabelGuard: cap must be > 0")
	}
	return &BoundedLabelGuard{
		seen:       make(map[string]struct{}, cap),
		cap:        cap,
		metricName: metricName,
		onDrop:     onDrop,
	}
}

// Allow reports whether labelValues are permitted to update the underlying
// metric. Returns true if labelValues are already-seen OR if the seen-set
// size is below the cap. Returns false on cap-hit and invokes onDrop +
// emits a 1-per-minute slog.Warn.
//
// Thread-safe: callers may invoke Allow concurrently from multiple
// goroutines (e.g., per-CPU map readers); the mutex serialises both the
// already-seen probe and the cap check so two concurrent NEW tuples
// cannot both squeeze past the cap.
func (g *BoundedLabelGuard) Allow(labelValues ...string) bool {
	// \x00 is a NUL separator; safe because Prometheus label values
	// cannot contain NUL bytes (rejected by the client library).
	key := strings.Join(labelValues, "\x00")
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ok := g.seen[key]; ok {
		return true
	}
	if len(g.seen) >= g.cap {
		// 1-per-minute rate-limited Warn. Cap-hit metric (the onDrop
		// callback) is the high-frequency observable channel; logs stay
		// readable.
		if time.Since(g.lastWarnAt) >= time.Minute {
			slog.Warn("cardinality cap hit — dropping new label set",
				"metric", g.metricName,
				"cap", g.cap,
				"labels", labelValues,
			)
			g.lastWarnAt = time.Now()
		}
		if g.onDrop != nil {
			g.onDrop(labelValues)
		}
		return false
	}
	g.seen[key] = struct{}{}
	return true
}
