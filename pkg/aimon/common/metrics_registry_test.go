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

package common

import (
	"testing"

	"github.com/prometheus/client_golang/prometheus"
)

func TestAgentSelfMetrics_AllCollectors(t *testing.T) {
	m := NewAgentSelfMetrics()
	if m == nil {
		t.Fatal("NewAgentSelfMetrics returned nil")
	}

	// Verify all 10 fields are non-nil
	fields := map[string]interface{}{
		"EventsReceivedTotal":    m.EventsReceivedTotal,
		"EventsDroppedTotal":     m.EventsDroppedTotal,
		"ParseErrorsTotal":       m.ParseErrorsTotal,
		"RingbufReconnectsTotal": m.RingbufReconnectsTotal,
		"RingbufBPFDropsTotal":   m.RingbufBPFDropsTotal,
		"ActivePIDs":             m.ActivePIDs,
		"ActiveRequests":         m.ActiveRequests,
		"UprobeAttachErrors":     m.UprobeAttachErrors,
		"CorrelatorEvictions":    m.CorrelatorEvictions,
		"LastEventTimestamp":     m.LastEventTimestamp,
	}
	for name, field := range fields {
		if field == nil {
			t.Errorf("%s is nil", name)
		}
	}

	// Collectors() must return at least 10 entries
	collectors := m.Collectors()
	if len(collectors) < 10 {
		t.Errorf("expected >= 10 collectors, got %d", len(collectors))
	}

	// All collectors must register without conflict
	reg := prometheus.NewRegistry()
	for _, c := range collectors {
		if err := reg.Register(c); err != nil {
			t.Errorf("failed to register collector: %v", err)
		}
	}

	// Exercise label combinations to verify they work
	m.EventsReceivedTotal.WithLabelValues("inst1", "vllm").Inc()
	m.EventsDroppedTotal.WithLabelValues("inst1", "vllm").Inc()
	m.ParseErrorsTotal.WithLabelValues("inst1", "vllm").Inc()
	m.RingbufReconnectsTotal.WithLabelValues("inst1").Inc()
	m.RingbufBPFDropsTotal.WithLabelValues("inst1", "vllm").Inc()
	m.ActivePIDs.WithLabelValues("inst1", "vllm").Set(3)
	m.ActiveRequests.WithLabelValues("inst1", "vllm").Set(5)
	m.UprobeAttachErrors.WithLabelValues("inst1", "vllm_mark_hello").Inc()
	m.CorrelatorEvictions.WithLabelValues("inst1", "vllm").Inc()
	m.LastEventTimestamp.WithLabelValues("inst1", "vllm").Set(1.7e18)

	// Gather and verify namespace prefix
	mfs, err := reg.Gather()
	if err != nil {
		t.Fatalf("failed to gather metrics: %v", err)
	}

	expectedNames := map[string]bool{
		"loxilb_agent_monitor_events_received_total":    false,
		"loxilb_agent_monitor_events_dropped_total":     false,
		"loxilb_agent_monitor_parse_errors_total":       false,
		"loxilb_agent_monitor_ringbuf_reconnects_total": false,
		"loxilb_agent_monitor_ringbuf_bpf_drops_total":  false,
		"loxilb_agent_monitor_active_pids":              false,
		"loxilb_agent_monitor_active_requests":          false,
		"loxilb_agent_monitor_uprobe_attach_errors_total": false,
		"loxilb_agent_monitor_correlator_evictions_total": false,
		"loxilb_agent_monitor_last_event_timestamp_ns":   false,
	}

	for _, mf := range mfs {
		name := mf.GetName()
		if _, ok := expectedNames[name]; ok {
			expectedNames[name] = true
		}
	}

	for name, found := range expectedNames {
		if !found {
			t.Errorf("metric %s not found in gathered output", name)
		}
	}
}
