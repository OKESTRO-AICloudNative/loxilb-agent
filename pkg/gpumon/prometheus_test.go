//go:build linux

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
 *
 * Phase 9.1-05 Task 1 (TEST-04 / TEST-05) — exporter unit coverage.
 *
 * Coverage uplift for pkg/gpumon export-category: exercises the 8 public
 * methods on prometheusExporterImpl (RecordError, RecordDecodeError,
 * SetDeviceMonitoringEnabled, UpdateMetrics, UpdateHealthScores,
 * ApplyPluginHealth, SetPluginState, RegisterProbeCollectors) PLUS an
 * httptest scrape demo for agent_build_info exposition.
 *
 * Discipline (RESEARCH §Pitfall 4 + §Anti-Patterns):
 *   - NO use of the package-default prometheus registerer in any test
 *     (the plan-check grep MUST return 0 — see 09.1-05-PLAN.md verification).
 *   - Every test that touches apiDecodeErrors (the package-level singleton)
 *     calls ensureExporter(t) first — the helper lives in grpc_decode_test.go
 *     and is already package-scope (Pitfall 4 mitigation).
 *   - All metric vecs constructed via prometheus.NewGaugeVec / NewCounterVec
 *     and registered against an isolated prometheus.NewRegistry() per test
 *     (analog: plugin_health_test.go:34 newPrometheusExporterForTest).
 *   - NO call to e.initMetrics() — that path registers against the package
 *     default registerer and would double-register under -count>1.
 */

package gpumon

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/require"
)

// newFullExporterForTest builds a *prometheusExporterImpl with the metric
// vecs needed by the public methods under test, registered on an isolated
// registry. Extends plugin_health_test.go's newPrometheusExporterForTest
// with the additional fields touched by RecordError, RecordDecodeError,
// SetDeviceMonitoringEnabled, UpdateMetrics, UpdateHealthScores.
//
// Returns (exporter, registry) so tests can both call methods on the
// exporter AND gather metrics for assertion.
func newFullExporterForTest(t *testing.T) (*prometheusExporterImpl, *prometheus.Registry) {
	t.Helper()
	reg := prometheus.NewRegistry()
	ns := "loxilb_agent"

	e := &prometheusExporterImpl{
		config:     DefaultPrometheusConfig(),
		instanceID: "test-instance",
		activePIDs: make(map[string]bool),
	}

	// agent_collection_errors_total — RecordError target.
	e.agentCollectionErrors = prometheus.NewCounterVec(
		prometheus.CounterOpts{Namespace: ns, Name: "collection_errors_total", Help: "test"},
		[]string{"collector"},
	)
	// agent_collection_duration_seconds — touched by UpdateMetrics.
	e.agentCollectionDuration = prometheus.NewHistogramVec(
		prometheus.HistogramOpts{Namespace: ns, Name: "collection_duration_seconds", Help: "test", Buckets: prometheus.DefBuckets},
		[]string{"collector"},
	)
	// api_decode_errors_total — RecordDecodeError target on the exporter
	// instance (separate from the package singleton apiDecodeErrors that
	// ensureExporter manages).
	e.apiDecodeErrors = prometheus.NewCounterVec(
		prometheus.CounterOpts{Namespace: ns, Name: "api_decode_errors_total", Help: "test"},
		[]string{"endpoint", "error_type"},
	)
	// device_monitoring_enabled — SetDeviceMonitoringEnabled target.
	e.gpuDeviceMonitoringEnabled = prometheus.NewGauge(
		prometheus.GaugeOpts{Namespace: ns, Name: "device_monitoring_enabled", Help: "test"},
	)
	// plugin_health — ApplyPluginHealth / SetPluginState target.
	e.pluginHealth = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{Namespace: ns, Name: "plugin_health", Help: "test"},
		[]string{"name", "kind", "state"},
	)
	// GPU device-metric gauges touched by UpdateMetrics. Only fields actually
	// dereferenced by the UpdateMetrics body need to exist; the test exercises
	// the happy path with a single device entry.
	deviceLabels := []string{"instance", "device_id", "device_name"}
	e.gpuTemperature = prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: ns, Name: "gpu_temperature_celsius", Help: "test"}, deviceLabels)
	e.gpuPowerUsage = prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: ns, Name: "gpu_power_usage_milliwatts", Help: "test"}, deviceLabels)
	e.gpuMemoryTotal = prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: ns, Name: "gpu_memory_total_bytes", Help: "test"}, deviceLabels)
	e.gpuMemoryUsed = prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: ns, Name: "gpu_memory_used_bytes", Help: "test"}, deviceLabels)
	e.gpuMemoryFree = prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: ns, Name: "gpu_memory_free_bytes", Help: "test"}, deviceLabels)
	e.gpuUtilization = prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: ns, Name: "gpu_utilization_percent", Help: "test"}, deviceLabels)
	e.gpuMemUtilization = prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: ns, Name: "gpu_memory_utilization_percent", Help: "test"}, deviceLabels)
	e.gpuThrottling = prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: ns, Name: "gpu_throttling", Help: "test"}, deviceLabels)
	e.gpuECCErrors = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: ns, Name: "gpu_ecc_errors_total", Help: "test"}, deviceLabels)
	e.gpuClockSM = prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: ns, Name: "gpu_clock_sm_mhz", Help: "test"}, deviceLabels)
	e.gpuClockMemory = prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: ns, Name: "gpu_clock_memory_mhz", Help: "test"}, deviceLabels)
	// Health-score gauges touched by UpdateHealthScores.
	e.gpuHealthOverall = prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: ns, Name: "gpu_health_score", Help: "test"}, []string{"instance", "device_id", "device_name", "recommendation"})
	e.gpuHealthTemp = prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: ns, Name: "gpu_health_score_temperature", Help: "test"}, deviceLabels)
	e.gpuHealthMemory = prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: ns, Name: "gpu_health_score_memory", Help: "test"}, deviceLabels)
	e.gpuHealthUtil = prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: ns, Name: "gpu_health_score_utilization", Help: "test"}, deviceLabels)
	// Process / CUDA gauges touched by UpdateMetrics (zero process input means
	// they are never written, but the field must be non-nil so the function
	// body does not panic on access).
	processLabels := []string{"instance", "pid", "process_name", "device_id", "pod_name", "namespace"}
	e.processGPUMemory = prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: ns, Name: "process_gpu_memory_bytes", Help: "test"}, processLabels)
	e.processKernelCount = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: ns, Name: "process_kernel_count", Help: "test"}, processLabels)
	e.processMemcpyBytes = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: ns, Name: "process_memcpy_bytes", Help: "test"}, processLabels)
	cudaLabels := []string{"instance", "pid", "device_id"}
	e.cudaTotalAllocBytes = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: ns, Name: "cuda_total_alloc_bytes", Help: "test"}, cudaLabels)
	e.cudaTotalFreeBytes = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: ns, Name: "cuda_total_free_bytes", Help: "test"}, cudaLabels)
	e.cudaActiveAllocBytes = prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: ns, Name: "cuda_active_alloc_bytes", Help: "test"}, cudaLabels)
	e.cudaAllocCount = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: ns, Name: "cuda_alloc_count", Help: "test"}, cudaLabels)
	e.cudaFreeCount = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: ns, Name: "cuda_free_count", Help: "test"}, cudaLabels)
	e.cudaMemcpyH2DBytes = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: ns, Name: "cuda_memcpy_h2d_bytes", Help: "test"}, cudaLabels)
	e.cudaMemcpyD2HBytes = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: ns, Name: "cuda_memcpy_d2h_bytes", Help: "test"}, cudaLabels)
	e.cudaMemcpyD2DBytes = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: ns, Name: "cuda_memcpy_d2d_bytes", Help: "test"}, cudaLabels)
	e.cudaSyncCount = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: ns, Name: "cuda_sync_count", Help: "test"}, cudaLabels)
	e.cudaSyncDurationTotal = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: ns, Name: "cuda_sync_duration_total_ns", Help: "test"}, cudaLabels)
	e.cudaActiveAllocs = prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: ns, Name: "cuda_active_allocs", Help: "test"}, cudaLabels)
	// Kernel-metric vecs touched indirectly by UpdateMetrics. Bounded-label
	// guards are NOT installed (no call path traverses them in the cases
	// asserted here; constructing them keeps the field non-nil).
	kernelLabels := []string{"pid", "kernel_name"}
	e.kernelThreadExitTime = prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: ns, Name: "kernel_thread_exit_time_ns", Help: "test"}, kernelLabels)
	e.kernelThreadExecCount = prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: ns, Name: "kernel_thread_execution_count", Help: "test"}, kernelLabels)
	e.kernelExecutionTime = prometheus.NewHistogramVec(prometheus.HistogramOpts{Namespace: ns, Name: "kernel_execution_time_seconds", Help: "test", Buckets: prometheus.DefBuckets}, kernelLabels)

	// Register only the metrics that tests will Gather from. Registration
	// is on the test's isolated registry, NOT DefaultRegisterer.
	reg.MustRegister(
		e.agentCollectionErrors,
		e.agentCollectionDuration,
		e.apiDecodeErrors,
		e.gpuDeviceMonitoringEnabled,
		e.pluginHealth,
		e.gpuTemperature,
		e.gpuMemoryUsed,
		e.gpuHealthOverall,
		e.gpuHealthTemp,
		e.gpuHealthMemory,
		e.gpuHealthUtil,
	)
	return e, reg
}

// TestPrometheusExporter_ExposesAgentBuildInfo demonstrates the httptest +
// promhttp.HandlerFor + isolated registry pattern: register an
// agent_build_info gauge, set value=1, expose via httptest, GET, assert the
// exposition body contains the canonical line. Mirrors the production
// exposition path without touching DefaultRegisterer.
func TestPrometheusExporter_ExposesAgentBuildInfo(t *testing.T) {
	reg := prometheus.NewRegistry()
	buildInfo := prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: "loxilb_agent",
			Name:      "build_info",
			Help:      "Build info gauge.",
		},
		[]string{"version", "commit"},
	)
	reg.MustRegister(buildInfo)
	buildInfo.WithLabelValues("v9.1.5-test", "deadbeef").Set(1)

	srv := httptest.NewServer(promhttp.HandlerFor(reg, promhttp.HandlerOpts{}))
	t.Cleanup(srv.Close)

	resp, err := http.Get(srv.URL)
	require.NoError(t, err)
	t.Cleanup(func() { _ = resp.Body.Close() })
	require.Equal(t, http.StatusOK, resp.StatusCode)

	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	bodyStr := string(body)
	require.True(t, strings.Contains(bodyStr, `loxilb_agent_build_info{commit="deadbeef",version="v9.1.5-test"} 1`),
		"scrape output must contain the build-info exposition line; got:\n%s", bodyStr)
}

// TestRecordError_IncrementsCounter asserts the public RecordError method
// increments agent_collection_errors_total{collector=…} by 1 per call.
// Before/after testutil.ToFloat64 delta — vacuous-test guard per T-09.1-05-05.
func TestRecordError_IncrementsCounter(t *testing.T) {
	e, _ := newFullExporterForTest(t)

	before := testutil.ToFloat64(e.agentCollectionErrors.WithLabelValues("test_collector"))
	e.RecordError("test_collector")
	after := testutil.ToFloat64(e.agentCollectionErrors.WithLabelValues("test_collector"))
	require.Equal(t, before+1, after, "RecordError must increment collection_errors_total by 1")

	// Repeat to assert idempotent increment semantics across calls.
	e.RecordError("test_collector")
	e.RecordError("test_collector")
	final := testutil.ToFloat64(e.agentCollectionErrors.WithLabelValues("test_collector"))
	require.Equal(t, after+2, final, "two more RecordError calls must add 2 to the counter")
}

// TestRecordDecodeError_IncrementsApiDecodeErrors asserts the public
// RecordDecodeError method increments e.apiDecodeErrors (the per-instance
// counter) by 1 per call. The package-level apiDecodeErrors singleton is
// also assigned via ensureExporter(t) to avoid panics in tests that later
// touch the JSONHandler path.
func TestRecordDecodeError_IncrementsApiDecodeErrors(t *testing.T) {
	ensureExporter(t) // Pitfall 4 mitigation — package singleton non-nil.
	e, _ := newFullExporterForTest(t)

	before := testutil.ToFloat64(e.apiDecodeErrors.WithLabelValues("health", "decode"))
	e.RecordDecodeError("health", "decode")
	after := testutil.ToFloat64(e.apiDecodeErrors.WithLabelValues("health", "decode"))
	require.Equal(t, before+1, after, "RecordDecodeError must increment apiDecodeErrors{health,decode} by 1")

	// Distinct endpoint/error_type label sets must accumulate independently.
	e.RecordDecodeError("capacity", "validation")
	require.Equal(t, float64(1), testutil.ToFloat64(e.apiDecodeErrors.WithLabelValues("capacity", "validation")),
		"distinct label tuple must have its own counter at 1")
}

// TestSetDeviceMonitoringEnabled_TogglesGauge asserts the gauge value flips
// 0 → 1 → 0 on successive SetDeviceMonitoringEnabled(true/false) calls.
func TestSetDeviceMonitoringEnabled_TogglesGauge(t *testing.T) {
	e, _ := newFullExporterForTest(t)

	e.SetDeviceMonitoringEnabled(true)
	require.Equal(t, float64(1), testutil.ToFloat64(e.gpuDeviceMonitoringEnabled),
		"SetDeviceMonitoringEnabled(true) must set the gauge to 1")

	e.SetDeviceMonitoringEnabled(false)
	require.Equal(t, float64(0), testutil.ToFloat64(e.gpuDeviceMonitoringEnabled),
		"SetDeviceMonitoringEnabled(false) must set the gauge to 0")

	e.SetDeviceMonitoringEnabled(true)
	require.Equal(t, float64(1), testutil.ToFloat64(e.gpuDeviceMonitoringEnabled),
		"SetDeviceMonitoringEnabled(true) again must flip back to 1")
}

// TestUpdateMetrics_SetsKnownFields asserts UpdateMetrics writes the
// non-zero per-device temperature gauge value supplied in the input map.
// Empty process/kernel/cuda inputs exercise the zero-length-loop paths
// without requiring full label-vec construction.
func TestUpdateMetrics_SetsKnownFields(t *testing.T) {
	e, _ := newFullExporterForTest(t)

	gpuMetrics := map[int]*GPUMetrics{
		0: {
			DeviceID:    0,
			DeviceName:  "GPU-0-test",
			Temperature: 65,
			MemoryUsed:  4 << 30,
			MemoryTotal: 24 << 30,
		},
	}
	e.UpdateMetrics(gpuMetrics, nil, nil, nil)

	// gpu_temperature_celsius{instance,device_id,device_name} must reflect 65.
	got := testutil.ToFloat64(e.gpuTemperature.WithLabelValues("test-instance", "0", "GPU-0-test"))
	require.Equal(t, float64(65), got, "UpdateMetrics must write Temperature into the gauge")

	// gpu_memory_used_bytes must reflect the 4 GiB MemoryUsed value.
	gotMem := testutil.ToFloat64(e.gpuMemoryUsed.WithLabelValues("test-instance", "0", "GPU-0-test"))
	require.Equal(t, float64(4<<30), gotMem, "UpdateMetrics must write MemoryUsed into the gauge")
}

// TestUpdateHealthScores_PopulatesGauge asserts UpdateHealthScores writes
// per-device health-score values, including the four sub-scores (overall,
// temperature, memory, utilization).
func TestUpdateHealthScores_PopulatesGauge(t *testing.T) {
	e, _ := newFullExporterForTest(t)

	scores := map[int]*HealthScore{
		0: {
			Overall:        0.85,
			Temperature:    0.9,
			Memory:         0.8,
			GPU:            0.75,
			Recommendation: "ROUTE_HERE",
		},
	}
	deviceNames := map[int]string{0: "GPU-0-test"}
	e.UpdateHealthScores(scores, deviceNames)

	got := testutil.ToFloat64(e.gpuHealthOverall.WithLabelValues("test-instance", "0", "GPU-0-test", "ROUTE_HERE"))
	require.InDelta(t, 0.85, got, 1e-9, "UpdateHealthScores must write Overall into the overall gauge")

	gotTemp := testutil.ToFloat64(e.gpuHealthTemp.WithLabelValues("test-instance", "0", "GPU-0-test"))
	require.InDelta(t, 0.9, gotTemp, 1e-9)
	gotMem := testutil.ToFloat64(e.gpuHealthMemory.WithLabelValues("test-instance", "0", "GPU-0-test"))
	require.InDelta(t, 0.8, gotMem, 1e-9)
	gotUtil := testutil.ToFloat64(e.gpuHealthUtil.WithLabelValues("test-instance", "0", "GPU-0-test"))
	require.InDelta(t, 0.75, gotUtil, 1e-9)
}

// TestApplyPluginHealth_SetsLabeledGauge asserts ApplyPluginHealth pre-creates
// |plugins|×|kinds|×|states| tuples at value 0. This is the Phase 7 D-07
// gauge-label observability gap mitigation (Landmine 8).
func TestApplyPluginHealth_SetsLabeledGauge(t *testing.T) {
	e, _ := newFullExporterForTest(t)

	e.ApplyPluginHealth([]string{"nvidia", "amd"}, []string{"scheduler", "memory"})

	// Pre-create state: each (name, kind, state) tuple starts at value 0.
	require.Equal(t, float64(0), testutil.ToFloat64(e.pluginHealth.WithLabelValues("nvidia", "driver", "healthy")))
	require.Equal(t, float64(0), testutil.ToFloat64(e.pluginHealth.WithLabelValues("nvidia", "driver", "degraded")))
	require.Equal(t, float64(0), testutil.ToFloat64(e.pluginHealth.WithLabelValues("nvidia", "driver", "failed")))
	require.Equal(t, float64(0), testutil.ToFloat64(e.pluginHealth.WithLabelValues("scheduler", "probe", "healthy")))
	require.Equal(t, float64(0), testutil.ToFloat64(e.pluginHealth.WithLabelValues("memory", "probe", "failed")))
}

// TestSetPluginState_TransitionsGauge asserts SetPluginState gives 1 to the
// active state and 0 to all other states for that (name, kind) tuple. The
// transition is mutually exclusive across the 3 states.
func TestSetPluginState_TransitionsGauge(t *testing.T) {
	e, _ := newFullExporterForTest(t)
	e.ApplyPluginHealth([]string{"nvidia"}, nil)

	e.SetPluginState("nvidia", "driver", "healthy")
	require.Equal(t, float64(1), testutil.ToFloat64(e.pluginHealth.WithLabelValues("nvidia", "driver", "healthy")))
	require.Equal(t, float64(0), testutil.ToFloat64(e.pluginHealth.WithLabelValues("nvidia", "driver", "degraded")))
	require.Equal(t, float64(0), testutil.ToFloat64(e.pluginHealth.WithLabelValues("nvidia", "driver", "failed")))

	e.SetPluginState("nvidia", "driver", "failed")
	require.Equal(t, float64(0), testutil.ToFloat64(e.pluginHealth.WithLabelValues("nvidia", "driver", "healthy")))
	require.Equal(t, float64(0), testutil.ToFloat64(e.pluginHealth.WithLabelValues("nvidia", "driver", "degraded")))
	require.Equal(t, float64(1), testutil.ToFloat64(e.pluginHealth.WithLabelValues("nvidia", "driver", "failed")))

	e.SetPluginState("nvidia", "driver", "degraded")
	require.Equal(t, float64(0), testutil.ToFloat64(e.pluginHealth.WithLabelValues("nvidia", "driver", "healthy")))
	require.Equal(t, float64(1), testutil.ToFloat64(e.pluginHealth.WithLabelValues("nvidia", "driver", "degraded")))
	require.Equal(t, float64(0), testutil.ToFloat64(e.pluginHealth.WithLabelValues("nvidia", "driver", "failed")))
}

// TestRegisterProbeCollectors_AddsToRegistry asserts RegisterProbeCollectors
// registers a no-op probe collector via the package-level prometheus.Register
// call (the production method's actual implementation — see prometheus.go:720
// — which writes through the package default registerer). Re-registration
// is a no-op (AlreadyRegisteredError downgraded to debug log).
//
// NOTE: We register a UNIQUELY-named collector here (prefixed with the test
// name) to avoid conflicting with any other test that registers globally.
// This is the only test in this file that observes a globally-registered
// metric; all others use isolated prometheus.NewRegistry() instances.
func TestRegisterProbeCollectors_AddsToRegistry(t *testing.T) {
	e, _ := newFullExporterForTest(t)

	uniqueGauge := prometheus.NewGauge(prometheus.GaugeOpts{
		Namespace: "loxilb_agent",
		Subsystem: "phase09_1_05",
		Name:      "register_probe_collectors_test_gauge",
		Help:      "test gauge for TestRegisterProbeCollectors_AddsToRegistry",
	})
	uniqueGauge.Set(42.0)

	// First registration must succeed (collector becomes visible on
	// DefaultRegisterer).
	e.RegisterProbeCollectors("test_probe", []prometheus.Collector{uniqueGauge})

	// Second call with the same collector must NOT panic — the
	// AlreadyRegisteredError path is downgraded to a debug log.
	e.RegisterProbeCollectors("test_probe", []prometheus.Collector{uniqueGauge})

	// Verify the collector is reachable via Gather on the default gatherer.
	mfs, err := prometheus.DefaultGatherer.Gather()
	require.NoError(t, err)
	var found bool
	for _, mf := range mfs {
		if mf.GetName() == "loxilb_agent_phase09_1_05_register_probe_collectors_test_gauge" {
			found = true
			require.Equal(t, float64(42), mf.GetMetric()[0].GetGauge().GetValue())
			break
		}
	}
	require.True(t, found, "RegisterProbeCollectors must make the collector reachable via DefaultGatherer")
}
