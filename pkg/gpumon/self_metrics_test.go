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
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// PROD-03 (CONTEXT.md D-10 / D-11) — un-gated by Plan 06-03 from the Wave 0
// scaffold. Tests use isolated prometheus.NewRegistry() to avoid touching
// prometheus.DefaultRegisterer (analog: grpc_decode_test.go:65-81).
//
// Build-tag note: the Wave 0 scaffold carried `//go:build linux` so that
// imports could grow without affecting the darwin fast-loop. Plan 06-03
// drops the tag because pkg/gpumon/self_metrics.go is itself untagged
// (matches the prometheus.go / grpc.go convention) and the tests are
// stdlib + prometheus/client_golang only — both available on darwin.

// selfMetricsMu guards agentErrorsTotal swaps so tests don't race when run
// with -count > 1 (mirrors apiDecodeErrors test discipline in
// grpc_decode_test.go:65-81).
var selfMetricsMu sync.Mutex

func TestBuildInfoPopulated(t *testing.T) {
	reg := prometheus.NewRegistry()
	registerBuildInfo(reg, "v1.2.3", "abcdef0")
	mfs, err := reg.Gather()
	if err != nil {
		t.Fatalf("gather: %v", err)
	}
	var found bool
	for _, mf := range mfs {
		if mf.GetName() != "loxilb_agent_build_info" {
			continue
		}
		found = true
		if len(mf.GetMetric()) != 1 {
			t.Fatalf("want 1 sample, got %d", len(mf.GetMetric()))
		}
		labels := mf.GetMetric()[0].GetLabel()
		got := map[string]string{}
		for _, l := range labels {
			got[l.GetName()] = l.GetValue()
		}
		if got["version"] != "v1.2.3" || got["commit"] != "abcdef0" || got["go_version"] != runtime.Version() {
			t.Fatalf("labels mismatch: %#v", got)
		}
		if mf.GetMetric()[0].GetGauge().GetValue() != 1 {
			t.Fatalf("want value=1, got %v", mf.GetMetric()[0].GetGauge().GetValue())
		}
	}
	if !found {
		t.Fatal("loxilb_agent_build_info not registered")
	}
}

func TestUptimeMonotonic(t *testing.T) {
	reg := prometheus.NewRegistry()
	registerUptime(reg, time.Now().Add(-30*time.Second))

	mfs1, err := reg.Gather()
	if err != nil {
		t.Fatalf("gather 1: %v", err)
	}
	var first float64
	for _, mf := range mfs1 {
		if mf.GetName() == "loxilb_agent_uptime_seconds" {
			first = mf.GetMetric()[0].GetGauge().GetValue()
		}
	}
	if first < 29 || first > 60 {
		t.Fatalf("first sample out of range: %f", first)
	}
	time.Sleep(50 * time.Millisecond)
	mfs2, err := reg.Gather()
	if err != nil {
		t.Fatalf("gather 2: %v", err)
	}
	var second float64
	for _, mf := range mfs2 {
		if mf.GetName() == "loxilb_agent_uptime_seconds" {
			second = mf.GetMetric()[0].GetGauge().GetValue()
		}
	}
	if second <= first {
		t.Fatalf("uptime not monotonic: first=%f second=%f", first, second)
	}
}

func TestErrorsTotalAllComponentsPresent(t *testing.T) {
	selfMetricsMu.Lock()
	defer selfMetricsMu.Unlock()
	saved := agentErrorsTotal
	defer func() { agentErrorsTotal = saved }()

	reg := prometheus.NewRegistry()
	registerErrorsTotal(reg)
	mfs, err := reg.Gather()
	if err != nil {
		t.Fatalf("gather: %v", err)
	}
	for _, mf := range mfs {
		if mf.GetName() != "loxilb_agent_errors_total" {
			continue
		}
		if len(mf.GetMetric()) != 8 {
			t.Fatalf("want 8 component samples, got %d", len(mf.GetMetric()))
		}
		seen := map[string]bool{}
		for _, m := range mf.GetMetric() {
			for _, l := range m.GetLabel() {
				if l.GetName() == "component" {
					seen[l.GetValue()] = true
				}
			}
			if m.GetCounter().GetValue() != 0 {
				t.Fatalf("expected zero pre-create, got %v", m.GetCounter().GetValue())
			}
		}
		want := []string{"nvml", "ebpf", "grpc", "mcp", "prometheus", "kubernetes", "config", "cardinality"}
		for _, w := range want {
			if !seen[w] {
				t.Fatalf("missing component %q in pre-created label set", w)
			}
		}
		return
	}
	t.Fatal("loxilb_agent_errors_total not registered")
}
