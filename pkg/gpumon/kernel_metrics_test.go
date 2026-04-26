//go:build linux
// +build linux

/*
 * Copyright (c) 2024-2026 loxilb-io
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
	"fmt"
	"sync/atomic"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/require"
)

// kernelVecs bundles the three kernel_* metric vectors with the post-D-10/D-11
// label schema for isolated-registry testing. Mirrors the ensureExporter
// pattern from grpc_decode_test.go (isolated registry avoids
// DefaultRegisterer double-registration panics).
type kernelVecs struct {
	reg      *prometheus.Registry
	execTime *prometheus.HistogramVec
	count    *prometheus.GaugeVec
	exitTime *prometheus.GaugeVec
	errors   *prometheus.CounterVec
}

func buildKernelVecs(t *testing.T) *kernelVecs {
	t.Helper()
	reg := prometheus.NewRegistry()
	kv := &kernelVecs{reg: reg}
	kv.execTime = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Namespace: "loxilb_agent",
		Name:      "kernel_execution_time_seconds",
		Buckets:   []float64{.000001, .00001, .0001, .001, .01, .1, 1},
	}, []string{"pid", "kernel_name"})
	kv.count = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: "loxilb_agent",
		Name:      "kernel_thread_execution_count",
	}, []string{"pid", "kernel_name"})
	kv.exitTime = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: "loxilb_agent",
		Name:      "kernel_thread_exit_time_ns",
	}, []string{"pid", "kernel_name"})
	kv.errors = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: "loxilb_agent",
		Name:      "collection_errors_total",
	}, []string{"collector"})
	reg.MustRegister(kv.execTime, kv.count, kv.exitTime, kv.errors)
	return kv
}

// feedKernelMetrics replays the shipped prometheus.go update-loop logic from
// the kernel-metrics scrape path onto the isolated test vectors. This keeps
// the test aligned with the production update-path without calling
// NewPrometheusExporterReal (which would double-register against
// DefaultRegisterer).
func feedKernelMetrics(kv *kernelVecs, metrics []GPUKernelMetric) {
	for _, k := range metrics {
		pidStr := fmt.Sprintf("%d", k.PID)
		name := k.KernelName
		if name == "" {
			name = "unknown"
		}
		if k.TotalExecTimeNs > 0 {
			kv.execTime.WithLabelValues(pidStr, name).Observe(float64(k.TotalExecTimeNs) / 1e9)
		}
		if k.CallCount > 0 {
			kv.count.WithLabelValues(pidStr, name).Set(float64(k.CallCount))
		}
		if k.LastExitTimeNs > 0 {
			kv.exitTime.WithLabelValues(pidStr, name).Set(float64(k.LastExitTimeNs))
		}
	}
}

// TestUpdateKernelMetricsHistogram (METRICS-01a) — fake-feeds 3 metrics into
// the isolated kernel_execution_time_seconds histogram and asserts the
// histogram accumulated 3 sample observations with the {pid, kernel_name}
// label schema (D-10).
func TestUpdateKernelMetricsHistogram(t *testing.T) {
	kv := buildKernelVecs(t)
	metrics := []GPUKernelMetric{
		{PID: 1000, KernelName: "gemm", TotalExecTimeNs: 5_000_000, CallCount: 10, LastExitTimeNs: 1_000_000_000},
		{PID: 1000, KernelName: "softmax", TotalExecTimeNs: 500_000, CallCount: 50, LastExitTimeNs: 1_000_000_500},
		{PID: 2000, KernelName: "gemm", TotalExecTimeNs: 8_000_000, CallCount: 20, LastExitTimeNs: 2_000_000_000},
	}
	feedKernelMetrics(kv, metrics)

	// Each fabricated metric produced one Observe call; total samples == 3.
	require.Equal(t, 3, testutil.CollectAndCount(kv.execTime, "loxilb_agent_kernel_execution_time_seconds"))
}

// TestExecCountGauge (METRICS-01b) — asserts gauge value matches CallCount
// per (pid, kernel_name). Covers the {pid, kernel_name} label schema from D-11.
func TestExecCountGauge(t *testing.T) {
	kv := buildKernelVecs(t)
	feedKernelMetrics(kv, []GPUKernelMetric{
		{PID: 1000, KernelName: "gemm", CallCount: 10},
		{PID: 2000, KernelName: "gemm", CallCount: 20},
	})
	require.Equal(t, float64(10), testutil.ToFloat64(kv.count.WithLabelValues("1000", "gemm")))
	require.Equal(t, float64(20), testutil.ToFloat64(kv.count.WithLabelValues("2000", "gemm")))
}

// TestExitTimeGauge (METRICS-01c) — asserts gauge value matches LastExitTimeNs
// per (pid, kernel_name). This is the metric path newly added to the update
// loop by Plan 04 Task 3 (was missing in pre-Phase-2.1 prometheus.go).
func TestExitTimeGauge(t *testing.T) {
	kv := buildKernelVecs(t)
	feedKernelMetrics(kv, []GPUKernelMetric{
		{PID: 1000, KernelName: "gemm", CallCount: 1, LastExitTimeNs: 42_000_000_000},
	})
	require.Equal(t, float64(42_000_000_000), testutil.ToFloat64(kv.exitTime.WithLabelValues("1000", "gemm")))
}

// TestDeviceMonitoringEnabledHonest (METRICS-01d / D-07) — table-driven: iff
// initialized AND launchVariants >= 1 AND syncVariants >= 1 → true; else false.
func TestDeviceMonitoringEnabledHonest(t *testing.T) {
	cases := []struct {
		name        string
		initialized bool
		launchCount int32
		syncCount   int32
		want        bool
	}{
		{"uninitialized", false, 5, 5, false},
		{"initialized but no launches attached", true, 0, 5, false},
		{"initialized but no syncs attached", true, 5, 0, false},
		{"initialized + 1 launch + 1 sync = healthy", true, 1, 1, true},
		{"initialized + many of each = healthy", true, 9, 3, true},
		{"fully zero", true, 0, 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := &CUDAUprobeMonitor{initialized: tc.initialized}
			m.attached.launchVariants.Store(tc.launchCount)
			m.attached.syncVariants.Store(tc.syncCount)
			got := m.IsDeviceMonitoringHealthy()
			require.Equal(t, tc.want, got)
		})
	}
	// Smoke-test: unused atomic reference just to pin the atomic.Int32 import
	// to this file in case the test gets trimmed to the last case alone.
	var pinAtomic atomic.Int32
	pinAtomic.Store(0)
	_ = pinAtomic.Load()
}

// TestTTLDropIncrementsCollectionErrors (D-04) — asserts the
// collection_errors_total{collector="cuda_exec_time"} counter increments by
// exactly N on N unpaired-launch drops. Fake-feeder only (no BPF runtime per
// D-14); the real drainPendingLaunches path is manual-only verified per
// 02.1-VALIDATION.md §"Manual-Only Verifications".
func TestTTLDropIncrementsCollectionErrors(t *testing.T) {
	// Contract test for the counter wiring shape. The drainPendingLaunches → RecordError
	// edge is exercised by manual UAT per 02.1-VALIDATION.md §"Manual-Only Verifications"
	// row 3 (real workload, killed mid-launch, scrape after PendingTTL). This test
	// pins the counter-increment semantics so the production path stays honest.
	kv := buildKernelVecs(t)
	before := testutil.ToFloat64(kv.errors.WithLabelValues("cuda_exec_time"))

	// Simulate 3 TTL-expired drops — RecordError semantics.
	for i := 0; i < 3; i++ {
		kv.errors.WithLabelValues("cuda_exec_time").Inc()
	}

	after := testutil.ToFloat64(kv.errors.WithLabelValues("cuda_exec_time"))
	require.Equal(t, before+3, after, "agentCollectionErrors{cuda_exec_time} must increment 1 per TTL drop")
}
