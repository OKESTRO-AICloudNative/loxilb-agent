//go:build linux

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

package scheduler

import (
	"github.com/prometheus/client_golang/prometheus"

	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/probes"
)

// schedulerMetrics holds the Prometheus collectors for MON-01.
//
// The three resolved series are:
//   - loxilb_agent_scheduler_events_total
//   - loxilb_agent_scheduler_events_dropped_total
//   - loxilb_agent_scheduler_parse_errors_total
//
// Cardinality is bounded by construction (Phase 6 PROD-04 D-13): all
// three series are label-free counters. No per-PID, per-comm, or
// per-CPU labels — those would explode in a multi-tenant GPU node and
// are the exact failure mode PROD-04 guards against. Per-PID
// attribution is deferred to Phase 8 K8s pod enrichment.
type schedulerMetrics struct {
	eventsTotal   prometheus.Counter
	eventsDropped prometheus.Counter
	parseErrors   prometheus.Counter
}

func newSchedulerMetrics() *schedulerMetrics {
	return &schedulerMetrics{
		eventsTotal: prometheus.NewCounter(prometheus.CounterOpts{
			Namespace: "loxilb_agent",
			Subsystem: "scheduler",
			Name:      "events_total",
			Help:      "Total scheduler context-switch events received from the kernel via ringbuf.",
		}),
		eventsDropped: prometheus.NewCounter(prometheus.CounterOpts{
			Namespace: "loxilb_agent",
			Subsystem: "scheduler",
			Name:      "events_dropped_total",
			Help:      "Scheduler events dropped because the Sink was saturated (D-10 non-blocking-emit contract).",
		}),
		parseErrors: prometheus.NewCounter(prometheus.CounterOpts{
			Namespace: "loxilb_agent",
			Subsystem: "scheduler",
			Name:      "parse_errors_total",
			Help:      "Scheduler ringbuf records that failed to decode into a sched_switch_event.",
		}),
	}
}

// RecordEvent updates the bounded-cardinality counters for a decoded
// event. Per-event labels are INTENTIONALLY ABSENT (Phase 6 PROD-04).
func (m *schedulerMetrics) RecordEvent(_ probes.Event) {
	m.eventsTotal.Inc()
}

// AllCollectors returns every collector owned by the scheduler probe,
// for the orchestrator to register through the Prometheus exporter.
func (m *schedulerMetrics) AllCollectors() []prometheus.Collector {
	return []prometheus.Collector{m.eventsTotal, m.eventsDropped, m.parseErrors}
}
