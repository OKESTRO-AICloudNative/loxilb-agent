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

package thermal

import (
	"github.com/prometheus/client_golang/prometheus"

	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/probes"
)

// thermalMetrics holds the Prometheus collectors for MON-03.
//
// The three resolved series are:
//   - loxilb_agent_thermal_events_total
//   - loxilb_agent_thermal_events_dropped_total
//   - loxilb_agent_thermal_parse_errors_total
//
// Cardinality is bounded by construction (Phase 6 PROD-04 D-13): all
// three series are label-free counters. No per-zone, per-PID, or
// per-CPU labels — those would explode in a multi-tenant GPU node and
// are the exact failure mode PROD-04 guards against. Per-zone
// attribution is deferred to Phase 8 K8s pod enrichment.
type thermalMetrics struct {
	eventsTotal   prometheus.Counter
	eventsDropped prometheus.Counter
	parseErrors   prometheus.Counter
}

func newThermalMetrics() *thermalMetrics {
	return &thermalMetrics{
		eventsTotal: prometheus.NewCounter(prometheus.CounterOpts{
			Namespace: "loxilb_agent",
			Subsystem: "thermal",
			Name:      "events_total",
			Help:      "Total thermal-pressure zone-trip events received from the kernel via ringbuf.",
		}),
		eventsDropped: prometheus.NewCounter(prometheus.CounterOpts{
			Namespace: "loxilb_agent",
			Subsystem: "thermal",
			Name:      "events_dropped_total",
			Help:      "Thermal events dropped because the Sink was saturated (D-10 non-blocking-emit contract).",
		}),
		parseErrors: prometheus.NewCounter(prometheus.CounterOpts{
			Namespace: "loxilb_agent",
			Subsystem: "thermal",
			Name:      "parse_errors_total",
			Help:      "Thermal ringbuf records that failed to decode into a thermal_zone_trip_event.",
		}),
	}
}

// RecordEvent updates the bounded-cardinality counters for a decoded
// event. Per-event labels are INTENTIONALLY ABSENT (Phase 6 PROD-04).
func (m *thermalMetrics) RecordEvent(_ probes.Event) {
	m.eventsTotal.Inc()
}

// AllCollectors returns every collector owned by the thermal probe, for
// the orchestrator to register through the Prometheus exporter.
func (m *thermalMetrics) AllCollectors() []prometheus.Collector {
	return []prometheus.Collector{m.eventsTotal, m.eventsDropped, m.parseErrors}
}
