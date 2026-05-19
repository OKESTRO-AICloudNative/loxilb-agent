/*
 * Copyright (c) 2024-2025 loxilb-io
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
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/loxilb-io/loxilb-ebpf-agent/options"
	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/healthz"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"golang.org/x/sync/errgroup"
)

// apiDecodeErrors is a package-level handle on the BUG-02 decode-error counter
// so grpc.go's JSONHandler methods can increment it without a dependency
// injection through JSONHandler. Assigned at NewPrometheusExporterReal
// construction; tests may also assign a fresh CounterVec on an isolated
// registry to avoid touching prometheus.DefaultRegisterer.
var apiDecodeErrors *prometheus.CounterVec

// packagePrometheusExporter is the singleton exporter instance used by
// the kernel-uprobe TTL-drop path (drainPendingLaunches) to report drops via
// RecordError("cuda_exec_time"). Set once by NewPrometheusExporterReal;
// readers tolerate nil (drain is silent during agent bootstrap before the
// exporter is constructed). Mirrors the apiDecodeErrors singleton pattern.
var packagePrometheusExporter *prometheusExporterImpl

// RecordCollectionError increments collection_errors_total{collector=<c>} on
// the orchestrator's Prometheus exporter singleton. Exported in Phase 7
// PLUG-05 Plan B (D-04) so the relocated pkg/drivers/nvidia kernel-uprobe
// code (gpuebpf_linux.go drainPendingLaunches) can report TTL-expired
// unpaired-launch drops WITHOUT reaching into the orchestrator's unexported
// exporter singleton. No-op while the singleton is nil (agent bootstrap
// before NewPrometheusExporterReal runs) — preserves the pre-move
// getPackageExporter nil-tolerance contract verbatim.
func RecordCollectionError(collector string) {
	if e := packagePrometheusExporter; e != nil {
		e.RecordError(collector)
	}
}

// PrometheusConfig holds configuration for Prometheus exporter
type PrometheusConfig struct {
	ListenAddr string
	MetricPath string
	Namespace  string
	InstanceID string // Node instance identifier
}

// DefaultPrometheusConfig returns default Prometheus configuration
func DefaultPrometheusConfig() *PrometheusConfig {
	return &PrometheusConfig{
		ListenAddr: ":9090",
		MetricPath: "/metrics",
		Namespace:  "loxilb_agent",
	}
}

// cudaCounterSnap holds the last-seen cumulative values from the eBPF CUDA uprobe
// for a single (pid, deviceID) pair. Used by UpdateMetrics to compute per-interval
// deltas so we can call CounterVec.Add(delta) instead of GaugeVec.Set(total).
type cudaCounterSnap struct {
	TotalAllocBytes     uint64
	TotalFreeBytes      uint64
	AllocCount          uint64
	FreeCount           uint64
	MemcpyH2DBytes      uint64
	MemcpyD2HBytes      uint64
	MemcpyD2DBytes      uint64
	SyncCount           uint64
	TotalSyncDurationNs uint64
}

// prometheusExporterImpl implements PrometheusExporter interface
type prometheusExporterImpl struct {
	config  *PrometheusConfig
	server  *http.Server
	running bool
	mu      sync.RWMutex

	// PROD-01 D-14: parent errgroup wired via UseErrgroup before Start.
	// nil-safe; falls back to inline goroutines (D-23 backward compat).
	eg *errgroup.Group

	// PROD-02 D-21: optional back-pointer to the owning GPUMonitor so the mux
	// can register /readyz with monitor.ReadyFlag()/ShuttingDownFlag(). Wired
	// via WithMonitor() during NewGPUMonitor; nil-tolerant — if unset, /readyz
	// is registered with nil flags and healthz.Readiness reports 503 forever.
	monitor *GPUMonitor

	// Instance identifier
	instanceID string

	// Track active PIDs for cleanup
	activePIDs map[string]bool // key: "pid_deviceid"
	pidsMu     sync.Mutex

	// GPU Device Metrics
	gpuTemperature    *prometheus.GaugeVec
	gpuPowerUsage     *prometheus.GaugeVec
	gpuMemoryTotal    *prometheus.GaugeVec
	gpuMemoryUsed     *prometheus.GaugeVec
	gpuMemoryFree     *prometheus.GaugeVec
	gpuUtilization    *prometheus.GaugeVec
	gpuMemUtilization *prometheus.GaugeVec
	gpuThrottling     *prometheus.GaugeVec
	gpuECCErrors      *prometheus.CounterVec
	gpuClockSM        *prometheus.GaugeVec
	gpuClockMemory    *prometheus.GaugeVec

	// Health Score Metrics
	gpuHealthOverall *prometheus.GaugeVec
	gpuHealthTemp    *prometheus.GaugeVec
	gpuHealthMemory  *prometheus.GaugeVec
	gpuHealthUtil    *prometheus.GaugeVec

	// Process Metrics (eBPF-collected)
	processGPUMemory   *prometheus.GaugeVec
	processKernelCount *prometheus.CounterVec // BUG-GAUGE fix: cumulative eBPF value → Counter
	processMemcpyBytes *prometheus.CounterVec // BUG-GAUGE fix: cumulative eBPF value → Counter

	// CUDA Uprobe Metrics (detailed CUDA runtime tracing)
	// BUG-GAUGE fix: all "Cumulative" metrics changed from GaugeVec to CounterVec.
	// Gauges cannot increase-only; PromQL rate() on a Gauge gives wrong results
	// when the agent restarts and the Gauge jumps from 0 back to the eBPF cumulative total.
	cudaTotalAllocBytes   *prometheus.CounterVec
	cudaTotalFreeBytes    *prometheus.CounterVec
	cudaActiveAllocBytes  *prometheus.GaugeVec  // truly instantaneous — stays Gauge
	cudaAllocCount        *prometheus.CounterVec
	cudaFreeCount         *prometheus.CounterVec
	cudaMemcpyH2DBytes    *prometheus.CounterVec
	cudaMemcpyD2HBytes    *prometheus.CounterVec
	cudaMemcpyD2DBytes    *prometheus.CounterVec
	cudaSyncCount         *prometheus.CounterVec
	cudaSyncDurationTotal *prometheus.CounterVec
	cudaActiveAllocs      *prometheus.GaugeVec   // truly instantaneous — stays Gauge

	// Delta-tracking maps for Counter metrics.
	// Prometheus Counter only supports .Add(delta); we track the last-seen eBPF
	// cumulative value per label-set so we can compute delta = new − prev.
	prevStatsMu   sync.Mutex
	prevProcStats map[string]uint64           // key "pid_deviceId" → last KernelLaunches
	prevCUDAStats map[string]*cudaCounterSnap // key "pid_deviceId" → last snapshot

	// Agent Metrics
	agentCollectionDuration *prometheus.HistogramVec
	agentCollectionErrors   *prometheus.CounterVec
	apiDecodeErrors         *prometheus.CounterVec // BUG-02: API request decode errors

	// GPU Device-Internal Metrics scaffolding.
	// The previous data source for these metrics was removed in Phase 1
	// (DEAD-01). Names and registration are preserved as the contract with
	// external scrapers; values will repopulate when Phase 2.1 (METRICS-01)
	// wires a replacement source.
	kernelThreadExitTime       *prometheus.GaugeVec
	kernelThreadExecCount      *prometheus.GaugeVec
	kernelExecutionTime        *prometheus.HistogramVec
	gpuDeviceMonitoringEnabled prometheus.Gauge

	// PROD-04 D-12: cap-with-counter cardinality guards on
	// {pid, kernel_name} and {pid, pod_name}-keyed metric families.
	// Hardcoded 1024 cap per D-12 strawman; promote to ThresholdsConfig
	// in a 6.x amendment if ops report the bound. D-13 bypass list:
	// gpu_*{device_id, device_name}, agent_errors_total{component}, and
	// loxilb_agent_api_decode_errors_total{endpoint, error_type} are
	// NOT routed through this shim — their cardinality is bounded by
	// the physical/typed-enum surface, not by workload behaviour.
	kernelGuard  *BoundedLabelGuard
	processGuard *BoundedLabelGuard

	// Phase 7 PLUG-04 D-07: agent_plugin_health gauge with bounded
	// cardinality (|plugins| × {driver,probe} × {healthy,degraded,failed}).
	// Does NOT route through Phase 6 PROD-04 cardinality LRU (D-13 explicit
	// carve-out) — the registered plugin set is finite + known at startup.
	pluginHealth *prometheus.GaugeVec
}

// NewPrometheusExporter creates a Prometheus exporter - wrapper that handles both real and mock
func NewPrometheusExporter(opts interface{}) (PrometheusExporter, error) {
	if config, ok := opts.(*options.Options); ok {
		promConfig := &PrometheusConfig{
			ListenAddr: config.PrometheusAddr,
			MetricPath: "/metrics",
			Namespace:  "loxilb_agent",
			InstanceID: config.InstanceID,
		}
		return NewPrometheusExporterReal(promConfig)
	}

	// Direct config passed
	if config, ok := opts.(*PrometheusConfig); ok {
		return NewPrometheusExporterReal(config)
	}

	// Default config
	return NewPrometheusExporterReal(DefaultPrometheusConfig())
}

// NewPrometheusExporterReal creates a real Prometheus exporter
func NewPrometheusExporterReal(config *PrometheusConfig) (PrometheusExporter, error) {
	if config == nil {
		config = DefaultPrometheusConfig()
	}

	e := &prometheusExporterImpl{
		config:        config,
		instanceID:    config.InstanceID,
		activePIDs:    make(map[string]bool),
		prevProcStats: make(map[string]uint64),
		prevCUDAStats: make(map[string]*cudaCounterSnap),
	}

	e.initMetrics()

	// Phase 2.1 (D-04): pin singleton handle so gpuebpf_linux.go
	// drainPendingLaunches can record TTL drops without dependency injection.
	packagePrometheusExporter = e

	// PROD-03 D-10/D-11 (Plan 06-03): register the three agent self-metrics
	// (build_info / uptime_seconds / errors_total) on
	// prometheus.DefaultRegisterer alongside collectors.NewBuildInfoCollector.
	// Idempotent via sync.Once so test runs that re-construct the exporter
	// (-count=2, or grpc_decode_test.go's ensureExporter path) don't double-
	// register and panic.
	installSelfMetrics()

	// PROD-04 D-12 + Landmine #6 (Plan 06-04): cap-with-counter cardinality
	// guards on the four variable-cardinality metric families. On cap-hit
	// the onDrop callback routes to recordError(ComponentCardinality, err)
	// which increments loxilb_agent_errors_total{component="cardinality"};
	// the guard also emits a 1-per-minute slog.Warn (rate-limited inside
	// BoundedLabelGuard.Allow). Cap value 1024 is a planner-chosen sane
	// default per D-12 strawman; not configurable in v1.
	e.kernelGuard = NewBoundedLabelGuard("loxilb_agent_kernel_*", 1024, func(labels []string) {
		recordError(ComponentCardinality, fmt.Errorf("kernel cardinality cap hit: %v", labels))
	})
	e.processGuard = NewBoundedLabelGuard("loxilb_agent_process_*", 1024, func(labels []string) {
		recordError(ComponentCardinality, fmt.Errorf("process cardinality cap hit: %v", labels))
	})

	return e, nil
}

// WithMonitor wires the owning GPUMonitor into the exporter so the mux can
// register /readyz against monitor.ReadyFlag()/ShuttingDownFlag() (PROD-02
// D-21). Returns the concrete impl pointer so callers (NewGPUMonitor) can
// chain or assign without an extra cast. Nil-safe: callers may skip this
// for tests; in that case /readyz is wired with nil flags and the readiness
// handler reports 503 indefinitely (correct behaviour for un-wired tests).
func (e *prometheusExporterImpl) WithMonitor(m *GPUMonitor) *prometheusExporterImpl {
	e.monitor = m
	return e
}

// initMetrics initializes all Prometheus metrics
func (e *prometheusExporterImpl) initMetrics() {
	ns := e.config.Namespace

	// GPU Device Metrics
	e.gpuTemperature = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: ns,
			Name:      "gpu_temperature_celsius",
			Help:      "GPU temperature in Celsius",
		},
		[]string{"instance", "device_id", "device_name"},
	)

	e.gpuPowerUsage = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: ns,
			Name:      "gpu_power_usage_milliwatts",
			Help:      "GPU power usage in milliwatts",
		},
		[]string{"instance", "device_id", "device_name"},
	)

	e.gpuMemoryTotal = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: ns,
			Name:      "gpu_memory_total_bytes",
			Help:      "Total GPU memory in bytes",
		},
		[]string{"instance", "device_id", "device_name"},
	)

	e.gpuMemoryUsed = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: ns,
			Name:      "gpu_memory_used_bytes",
			Help:      "Used GPU memory in bytes",
		},
		[]string{"instance", "device_id", "device_name"},
	)

	e.gpuMemoryFree = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: ns,
			Name:      "gpu_memory_free_bytes",
			Help:      "Free GPU memory in bytes",
		},
		[]string{"instance", "device_id", "device_name"},
	)

	e.gpuUtilization = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: ns,
			Name:      "gpu_utilization_percent",
			Help:      "GPU utilization percentage",
		},
		[]string{"instance", "device_id", "device_name"},
	)

	e.gpuMemUtilization = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: ns,
			Name:      "gpu_memory_utilization_percent",
			Help:      "GPU memory utilization percentage",
		},
		[]string{"instance", "device_id", "device_name"},
	)

	e.gpuThrottling = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: ns,
			Name:      "gpu_throttling",
			Help:      "GPU throttling status (1 = throttling, 0 = normal)",
		},
		[]string{"instance", "device_id", "device_name"},
	)

	e.gpuECCErrors = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: ns,
			Name:      "gpu_ecc_errors_total",
			Help:      "Total GPU ECC errors",
		},
		[]string{"instance", "device_id", "device_name"},
	)

	e.gpuClockSM = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: ns,
			Name:      "gpu_clock_sm_mhz",
			Help:      "GPU SM clock speed in MHz",
		},
		[]string{"instance", "device_id", "device_name"},
	)

	e.gpuClockMemory = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: ns,
			Name:      "gpu_clock_memory_mhz",
			Help:      "GPU memory clock speed in MHz",
		},
		[]string{"instance", "device_id", "device_name"},
	)

	// Health Score Metrics
	e.gpuHealthOverall = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: ns,
			Name:      "gpu_health_score_overall",
			Help:      "Overall GPU health score (0.0-1.0)",
		},
		[]string{"instance", "device_id", "device_name", "recommendation"},
	)

	e.gpuHealthTemp = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: ns,
			Name:      "gpu_health_score_temperature",
			Help:      "GPU temperature health score (0.0-1.0)",
		},
		[]string{"instance", "device_id", "device_name"},
	)

	e.gpuHealthMemory = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: ns,
			Name:      "gpu_health_score_memory",
			Help:      "GPU memory health score (0.0-1.0)",
		},
		[]string{"instance", "device_id", "device_name"},
	)

	e.gpuHealthUtil = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: ns,
			Name:      "gpu_health_score_utilization",
			Help:      "GPU utilization health score (0.0-1.0)",
		},
		[]string{"instance", "device_id", "device_name"},
	)

	// Process Metrics
	e.processGPUMemory = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: ns,
			Name:      "process_gpu_memory_bytes",
			Help:      "GPU memory allocated by process",
		},
		[]string{"instance", "pid", "device_id", "pod_name", "namespace"},
	)

	e.processKernelCount = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: ns,
			Name:      "ebpf_kernel_launches",
			Help:      "Total CUDA kernel launches by process (eBPF, cumulative)",
		},
		[]string{"instance", "pid", "device_id", "pod_name", "namespace"},
	)

	e.processMemcpyBytes = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: ns,
			Name:      "ebpf_memcpy_bytes",
			Help:      "Total bytes transferred via cudaMemcpy by process (eBPF, cumulative)",
		},
		[]string{"instance", "pid", "device_id", "pod_name", "namespace"},
	)

	// CUDA Uprobe Metrics - detailed runtime API tracing
	e.cudaTotalAllocBytes = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: ns,
			Name:      "cuda_total_alloc_bytes",
			Help:      "Total CUDA memory allocated by process (bytes, cumulative)",
		},
		[]string{"instance", "pid", "device_id", "pod_name", "namespace"},
	)

	e.cudaTotalFreeBytes = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: ns,
			Name:      "cuda_total_free_bytes",
			Help:      "Total CUDA memory freed by process (bytes, cumulative)",
		},
		[]string{"instance", "pid", "device_id", "pod_name", "namespace"},
	)

	e.cudaActiveAllocBytes = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: ns,
			Name:      "cuda_active_alloc_bytes",
			Help:      "Currently allocated CUDA memory by process (bytes)",
		},
		[]string{"instance", "pid", "device_id", "pod_name", "namespace"},
	)

	e.cudaAllocCount = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: ns,
			Name:      "cuda_alloc_count",
			Help:      "Total CUDA memory allocation calls by process (cumulative)",
		},
		[]string{"instance", "pid", "device_id", "pod_name", "namespace"},
	)

	e.cudaFreeCount = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: ns,
			Name:      "cuda_free_count",
			Help:      "Total CUDA memory free calls by process (cumulative)",
		},
		[]string{"instance", "pid", "device_id", "pod_name", "namespace"},
	)

	e.cudaMemcpyH2DBytes = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: ns,
			Name:      "cuda_memcpy_h2d_bytes",
			Help:      "Total bytes copied Host-to-Device by process (cumulative)",
		},
		[]string{"instance", "pid", "device_id", "pod_name", "namespace"},
	)

	e.cudaMemcpyD2HBytes = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: ns,
			Name:      "cuda_memcpy_d2h_bytes",
			Help:      "Total bytes copied Device-to-Host by process (cumulative)",
		},
		[]string{"instance", "pid", "device_id", "pod_name", "namespace"},
	)

	e.cudaMemcpyD2DBytes = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: ns,
			Name:      "cuda_memcpy_d2d_bytes",
			Help:      "Total bytes copied Device-to-Device by process (cumulative)",
		},
		[]string{"instance", "pid", "device_id", "pod_name", "namespace"},
	)

	e.cudaSyncCount = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: ns,
			Name:      "cuda_sync_count",
			Help:      "Total CUDA synchronization calls by process (cumulative)",
		},
		[]string{"instance", "pid", "device_id", "pod_name", "namespace"},
	)

	e.cudaSyncDurationTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: ns,
			Name:      "cuda_sync_duration_total_ns",
			Help:      "Total CUDA synchronization duration in nanoseconds by process (cumulative)",
		},
		[]string{"instance", "pid", "device_id", "pod_name", "namespace"},
	)

	e.cudaActiveAllocs = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: ns,
			Name:      "cuda_active_allocations",
			Help:      "Number of active (not yet freed) CUDA memory allocations by process",
		},
		[]string{"instance", "pid", "device_id", "pod_name", "namespace"},
	)

	// Agent Metrics
	e.agentCollectionDuration = prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Namespace: ns,
			Name:      "collection_duration_seconds",
			Help:      "Time spent collecting metrics",
			Buckets:   prometheus.DefBuckets,
		},
		[]string{"collector"},
	)

	e.agentCollectionErrors = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: ns,
			Name:      "collection_errors_total",
			Help:      "Total collection errors",
		},
		[]string{"collector"},
	)

	// BUG-02: API request decode-error counter. Labels bounded at
	// endpoint × error_type per D-11 (4 error_types × 2 endpoints ≤ 8 series).
	// Label values are compile-time constants — never user data.
	e.apiDecodeErrors = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: ns,
			Name:      "api_decode_errors_total",
			Help:      "API request decode errors by endpoint and error type",
		},
		[]string{"endpoint", "error_type"},
	)
	// Assign package-level singleton so grpc.go can increment the counter
	// without routing through a handler-level dependency injection.
	apiDecodeErrors = e.apiDecodeErrors

	// Phase 1 MVP: GPU Device-Internal Metrics (GPU kernel instrumentation)
	// These metrics come from eBPF programs running INSIDE GPU kernels

	// Per-(pid, kernel_name) last-observed sync close (Phase 2.1 METRICS-01c / D-11).
	// thread_id + block_id were SASS-level labels (bpftime device-side data source);
	// CPU-side uprobes cannot observe them, so dropped honestly per D-11.
	e.kernelThreadExitTime = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: ns,
			Name:      "kernel_thread_exit_time_ns",
			Help: "Timestamp (ns since boot) when the most recent pending launch " +
				"for this (pid, kernel_name) was closed by a sync uprobe. " +
				"Approximation from CPU-side uprobe pairing; not on-device kernel exit.",
		},
		[]string{"pid", "kernel_name"},
	)

	// Per-(pid, kernel_name) launch count (Phase 2.1 METRICS-01b / D-11).
	e.kernelThreadExecCount = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: ns,
			Name:      "kernel_thread_execution_count",
			Help: "Per-(pid, kernel_name) CUDA kernel launch count observed via " +
				"uprobe. Approximation: counts calls to cudaLaunchKernel* not " +
				"on-device thread executions.",
		},
		[]string{"pid", "kernel_name"},
	)

	// Per-(pid, kernel_name) cudaLaunchKernel→sync delta (Phase 2.1 METRICS-01a / D-10).
	// Histogram buckets inherited unchanged per RESEARCH.md §Histogram Bucket
	// Analysis — retune is Phase 6 PROD-04 scope.
	e.kernelExecutionTime = prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Namespace: ns,
			Name:      "kernel_execution_time_seconds",
			Help: "Wall-clock duration from cudaLaunchKernel to the next observed " +
				"stream-sync on the same CUDA stream. Approximation of on-device " +
				"kernel execution time; not measured on-device.",
			Buckets: []float64{.000001, .00001, .0001, .001, .01, .1, 1}, // 1μs to 1s
		},
		[]string{"pid", "kernel_name"},
	)

	// GPU device monitoring status
	e.gpuDeviceMonitoringEnabled = prometheus.NewGauge(
		prometheus.GaugeOpts{
			Namespace: ns,
			Name:      "device_monitoring_enabled",
			Help:      "GPU device-side monitoring status (0=disabled, 1=enabled)",
		},
	)

	// Phase 7 PLUG-04 D-07: agent_plugin_health gauge.
	// Bounded cardinality — labels are (registered plugin name) ×
	// {driver,probe} × {healthy,degraded,failed}. NOT routed through the
	// PROD-04 cardinality LRU (D-13 explicit carve-out): the registered
	// plugin set is finite and known at startup, so there is no
	// workload-driven label explosion to guard against.
	e.pluginHealth = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: ns,
			Name:      "plugin_health",
			Help: "Plugin health state — 1 if the plugin is in the given state, 0 otherwise. " +
				"Labels: name (plugin name), kind (driver|probe), state (healthy|degraded|failed). " +
				"Mutually exclusive states per plugin. Bounded cardinality per D-07 " +
				"(not routed through PROD-04 LRU).",
		},
		[]string{"name", "kind", "state"},
	)

	// Register all metrics
	prometheus.MustRegister(
		e.gpuTemperature,
		e.gpuPowerUsage,
		e.gpuMemoryTotal,
		e.gpuMemoryUsed,
		e.gpuMemoryFree,
		e.gpuUtilization,
		e.gpuMemUtilization,
		e.gpuThrottling,
		e.gpuECCErrors,
		e.gpuClockSM,
		e.gpuClockMemory,
		e.gpuHealthOverall,
		e.gpuHealthTemp,
		e.gpuHealthMemory,
		e.gpuHealthUtil,
		e.processGPUMemory,
		e.processKernelCount,
		e.processMemcpyBytes,
		// CUDA Uprobe metrics
		e.cudaTotalAllocBytes,
		e.cudaTotalFreeBytes,
		e.cudaActiveAllocBytes,
		e.cudaAllocCount,
		e.cudaFreeCount,
		e.cudaMemcpyH2DBytes,
		e.cudaMemcpyD2HBytes,
		e.cudaMemcpyD2DBytes,
		e.cudaSyncCount,
		e.cudaSyncDurationTotal,
		e.cudaActiveAllocs,
		e.agentCollectionDuration,
		e.agentCollectionErrors,
		e.apiDecodeErrors,
		// Phase 1 MVP: GPU device-internal metrics
		e.kernelThreadExitTime,
		e.kernelThreadExecCount,
		e.kernelExecutionTime,
		e.gpuDeviceMonitoringEnabled,
		// Phase 7 PLUG-04 D-07: plugin lifecycle health
		e.pluginHealth,
	)
}

// ApplyPluginHealth pre-creates all (name, kind, state) tuples at 0.
// Called from the orchestrator (GPUMonitor.Start) AFTER registries are
// populated and BEFORE the first /metrics scrape so the first scrape
// sees a complete label space (avoids Phase 7 Landmine 8: gauge label
// observability gap).
//
// Per D-07: |plugins| × |kinds| × |states| = bounded cardinality, NOT
// routed through Phase 6 PROD-04 cardinality LRU (D-13 carve-out).
func (e *prometheusExporterImpl) ApplyPluginHealth(driverNames []string, probeNames []string) {
	states := []string{"healthy", "degraded", "failed"}
	for _, name := range driverNames {
		for _, s := range states {
			e.pluginHealth.WithLabelValues(name, "driver", s).Set(0)
		}
	}
	for _, name := range probeNames {
		for _, s := range states {
			e.pluginHealth.WithLabelValues(name, "probe", s).Set(0)
		}
	}
}

// SetPluginState updates the plugin_health gauge for a single plugin.
// states are mutually exclusive — setting one state to 1 sets the
// others to 0. Called by the drivers/probes registries from
// InitializeAll/LoadAndAttachAll via the PluginHealthSink interface
// hook (no pkg/gpumon import — narrow interface satisfied implicitly
// by structural typing).
func (e *prometheusExporterImpl) SetPluginState(name, kind, newState string) {
	states := []string{"healthy", "degraded", "failed"}
	for _, s := range states {
		if s == newState {
			e.pluginHealth.WithLabelValues(name, kind, s).Set(1)
		} else {
			e.pluginHealth.WithLabelValues(name, kind, s).Set(0)
		}
	}
}

// RegisterProbeCollectors registers a probe's Prometheus collectors with
// the default registry. Called by the orchestrator (GPUMonitor.Start)
// for every registered ProbeProvider after probesReg.LoadAndAttachAll,
// so the scheduler/memory/thermal probe metrics appear at /metrics.
//
// Closes the SC-5 gap (07-VERIFICATION.md gaps[0]): ProbeProvider
// .Collectors() returns the counters but nothing previously registered
// them. An AlreadyRegisteredError is downgraded to a debug log so a
// Start retry (or a duplicate registration) is harmless rather than
// fatal.
func (e *prometheusExporterImpl) RegisterProbeCollectors(probeName string, collectors []prometheus.Collector) {
	for _, c := range collectors {
		if err := prometheus.Register(c); err != nil {
			var are prometheus.AlreadyRegisteredError
			if errors.As(err, &are) {
				slog.Debug("probe collector already registered", "probe", probeName)
				continue
			}
			slog.Warn("failed to register probe collector", "probe", probeName, "error", err.Error())
			continue
		}
	}
}

// Start begins the Prometheus HTTP server
func (e *prometheusExporterImpl) Start(ctx context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.running {
		return fmt.Errorf("Prometheus exporter already running")
	}

	mux := http.NewServeMux()
	mux.Handle(e.config.MetricPath, promhttp.Handler())

	// PROD-02 D-03 / D-21: register /healthz (liveness) + /readyz (readiness)
	// on the same mux as /metrics. /health is kept as a deprecated alias
	// delegating to the same Liveness handler so existing operator dashboards
	// and probes don't regress (06-RESEARCH Open Question 1 RESOLVED — keep
	// /health as alias).
	liveness := healthz.Liveness()
	mux.HandleFunc("/healthz", liveness)
	mux.HandleFunc("/health", liveness) // legacy alias — deprecated in Phase 6.x
	var readyFlag, shutFlag *atomic.Bool
	if e.monitor != nil {
		readyFlag = e.monitor.ReadyFlag()
		shutFlag = e.monitor.ShuttingDownFlag()
	}
	mux.HandleFunc("/readyz", healthz.Readiness(readyFlag, shutFlag))

	e.server = &http.Server{
		Addr:    e.config.ListenAddr,
		Handler: mux,
	}

	e.running = true

	// PROD-01 D-14: when eg is wired, ListenAndServe + ctx-watcher run
	// inside the parent errgroup so errors surface via eg.Wait() and the
	// ctx-cancel-driven Shutdown completes deterministically inside the
	// 10s parent shutdown bound. 5s sub-timeout keeps the local drain
	// well under the parent bound. Fallback (nil eg) preserves prior
	// inline goroutine pattern for direct callers (D-23).
	if e.eg != nil {
		e.eg.Go(func() error {
			slog.Info("prometheus server starting", "addr", e.config.ListenAddr)
			if err := e.server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				return fmt.Errorf("prometheus listen: %w", err)
			}
			return nil
		})
		e.eg.Go(func() error {
			<-ctx.Done()
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			// WR-07 (07-REVIEW.md): clear the running flag on the errgroup
			// shutdown path so e.running reflects reality — otherwise a
			// Start() retry between ctx-cancel and an explicit Stop()
			// falsely errors "already running".
			defer func() {
				e.mu.Lock()
				e.running = false
				e.mu.Unlock()
			}()
			if err := e.server.Shutdown(shutdownCtx); err != nil {
				return fmt.Errorf("prometheus shutdown: %w", err)
			}
			return nil
		})
		return nil
	}

	go func() {
		slog.Info("prometheus server starting", "addr", e.config.ListenAddr)
		if err := e.server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("prometheus server error", "error", err.Error())
		}
	}()

	// Handle context cancellation
	go func() {
		<-ctx.Done()
		e.Stop()
	}()

	return nil
}

// UseErrgroup wires the parent errgroup so Start's ListenAndServe + ctx-watcher
// goroutines join via eg.Go and propagate errors up through eg.Wait()
// (PROD-01 D-14). Must be called BEFORE Start. nil clears the wiring.
func (e *prometheusExporterImpl) UseErrgroup(eg *errgroup.Group) { e.eg = eg }

// Stop shuts down the Prometheus HTTP server
func (e *prometheusExporterImpl) Stop() error {
	e.mu.Lock()
	defer e.mu.Unlock()

	if !e.running {
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if e.server != nil {
		if err := e.server.Shutdown(ctx); err != nil {
			slog.Error("prometheus shutdown error", "error", err)
		}
	}

	e.running = false
	slog.Info("prometheus server stopped")

	return nil
}

// UpdateMetrics updates all metrics with current data
func (e *prometheusExporterImpl) UpdateMetrics(gpuMetrics map[int]*GPUMetrics, processMetrics map[uint32]*ProcessMetrics, kernelMetrics []GPUKernelMetric, cudaStats map[uint32]*CUDAProcessStats) {
	start := time.Now()

	slog.Debug("prometheus UpdateMetrics",
		"gpu_metrics", len(gpuMetrics),
		"process_metrics", len(processMetrics),
		"kernel_metrics", len(kernelMetrics),
		"cuda_stats", len(cudaStats))

	// Update GPU device metrics.
	// PROD-04 D-13 (Plan 06-04): the gpu_*{instance, device_id, device_name}
	// family is NOT routed through e.kernelGuard / e.processGuard — its
	// cardinality is bounded by the physical GPU count (typically 1-8 per
	// node), not by workload behaviour. Future contributors must NOT wrap
	// these WithLabelValues sites in BoundedLabelGuard.Allow; doing so
	// would gate per-device updates on an unrelated workload-PID seen-set.
	for _, metrics := range gpuMetrics {
		deviceID := fmt.Sprintf("%d", metrics.DeviceID)
		deviceName := metrics.DeviceName
		if deviceName == "" {
			deviceName = fmt.Sprintf("GPU-%d", metrics.DeviceID)
		}

		slog.Debug("prometheus setting gpu metrics",
			"device_id", deviceID,
			"device_name", deviceName,
			"temperature_c", metrics.Temperature,
			"gpu_utilization_pct", metrics.GPUUtilization,
			"memory_used_mb", metrics.MemoryUsed/(1024*1024),
			"memory_total_mb", metrics.MemoryTotal/(1024*1024))

		e.gpuTemperature.WithLabelValues(e.instanceID, deviceID, deviceName).Set(float64(metrics.Temperature))
		e.gpuPowerUsage.WithLabelValues(e.instanceID, deviceID, deviceName).Set(float64(metrics.PowerUsage))
		e.gpuMemoryTotal.WithLabelValues(e.instanceID, deviceID, deviceName).Set(float64(metrics.MemoryTotal))
		e.gpuMemoryUsed.WithLabelValues(e.instanceID, deviceID, deviceName).Set(float64(metrics.MemoryUsed))
		e.gpuMemoryFree.WithLabelValues(e.instanceID, deviceID, deviceName).Set(float64(metrics.MemoryFree))
		e.gpuUtilization.WithLabelValues(e.instanceID, deviceID, deviceName).Set(float64(metrics.GPUUtilization))
		e.gpuMemUtilization.WithLabelValues(e.instanceID, deviceID, deviceName).Set(float64(metrics.MemoryUtilization))
		e.gpuClockSM.WithLabelValues(e.instanceID, deviceID, deviceName).Set(float64(metrics.ClockSM))
		e.gpuClockMemory.WithLabelValues(e.instanceID, deviceID, deviceName).Set(float64(metrics.ClockMemory))

		if metrics.IsThrottling {
			e.gpuThrottling.WithLabelValues(e.instanceID, deviceID, deviceName).Set(1)
		} else {
			e.gpuThrottling.WithLabelValues(e.instanceID, deviceID, deviceName).Set(0)
		}

		// Calculate and update health score
		healthScore := CalculateHealthScore(metrics, nil)
		slog.Debug("prometheus health score",
			"device_id", deviceID,
			"overall", healthScore.Overall,
			"recommendation", healthScore.Recommendation)
		e.gpuHealthOverall.WithLabelValues(e.instanceID, deviceID, deviceName, healthScore.Recommendation).Set(healthScore.Overall)
		e.gpuHealthTemp.WithLabelValues(e.instanceID, deviceID, deviceName).Set(healthScore.Temperature)
		e.gpuHealthMemory.WithLabelValues(e.instanceID, deviceID, deviceName).Set(healthScore.Memory)
		e.gpuHealthUtil.WithLabelValues(e.instanceID, deviceID, deviceName).Set(healthScore.GPU)
	}

	currentPIDs := make(map[string]bool)

	for _, metrics := range processMetrics {
		pid := fmt.Sprintf("%d", metrics.PID)
		deviceID := fmt.Sprintf("%d", metrics.GPUDeviceID)
		podName := metrics.PodName
		if podName == "" {
			podName = "unknown"
		}
		namespace := metrics.Namespace
		if namespace == "" {
			namespace = "unknown"
		}

		// Track this PID as active
		pidKey := fmt.Sprintf("%s_%s", pid, deviceID)
		currentPIDs[pidKey] = true

		slog.Debug("prometheus setting process metrics",
			"pid", pid,
			"device_id", deviceID,
			"memory_mb", metrics.GPUMemoryAllocated/(1024*1024),
			"kernel_launches", metrics.KernelLaunches)

		// Set eBPF-collected metrics (all cumulative values from uprobe tracing).
		// PROD-04 D-12 + Landmine #6: gate on (pid, podName) — the
		// workload-controlled label tuple per D-12. instanceID is fixed
		// (single agent), deviceID and namespace are bounded surfaces.
		if e.processGuard.Allow(pid, podName) {
			e.processGPUMemory.WithLabelValues(e.instanceID, pid, deviceID, podName, namespace).Set(float64(metrics.GPUMemoryAllocated))

			// BUG-GAUGE fix: Counter requires Add(delta), not Set(total).
			e.prevStatsMu.Lock()
			prevKL := e.prevProcStats[pidKey]
			if metrics.KernelLaunches > prevKL {
				e.processKernelCount.WithLabelValues(e.instanceID, pid, deviceID, podName, namespace).Add(float64(metrics.KernelLaunches - prevKL))
			}
			e.prevProcStats[pidKey] = metrics.KernelLaunches
			e.prevStatsMu.Unlock()
		}

		// Note: MemcpyBytes not yet implemented in eBPF collector
		// e.processMemcpyBytes.WithLabelValues(e.instanceID, pid, deviceID, podName, namespace).Set(float64(metrics.MemcpyBytes))
	}

	// Update CUDA uprobe metrics (detailed CUDA runtime tracing)
	for pid, cudaStat := range cudaStats {
		pidStr := fmt.Sprintf("%d", pid)
		deviceID := fmt.Sprintf("%d", cudaStat.DeviceID)

		// Try to get pod/namespace from processMetrics if available
		podName := "unknown"
		namespace := "unknown"
		if pm, exists := processMetrics[pid]; exists {
			if pm.PodName != "" {
				podName = pm.PodName
			}
			if pm.Namespace != "" {
				namespace = pm.Namespace
			}
		}

		// Track this PID as active
		pidKey := fmt.Sprintf("%s_%s", pidStr, deviceID)
		currentPIDs[pidKey] = true

		slog.Debug("prometheus setting cuda metrics",
			"pid", pidStr,
			"device_id", deviceID,
			"active_mb", cudaStat.ActiveAllocBytes/(1024*1024),
			"alloc_count", cudaStat.AllocCount,
			"free_count", cudaStat.FreeCount,
			"sync_count", cudaStat.SyncCount)

		// Set all CUDA-specific metrics.
		// PROD-04 D-12 + Landmine #6: gate on (pidStr, podName) — same
		// {pid, pod_name} workload-controlled tuple as the process_*
		// block; sharing processGuard's cap (single 1024 budget for the
		// entire workload-PID-driven explosion across both families).
		if e.processGuard.Allow(pidStr, podName) {
			// BUG-GAUGE fix: cumulative metrics are now CounterVec.
			// Compute per-interval deltas against the previous snapshot.
			e.prevStatsMu.Lock()
			prev, exists := e.prevCUDAStats[pidKey]
			if !exists {
				prev = &cudaCounterSnap{}
				e.prevCUDAStats[pidKey] = prev
			}
			labels := []string{e.instanceID, pidStr, deviceID, podName, namespace}
			addDelta := func(cv *prometheus.CounterVec, cur, p uint64) {
				if cur > p {
					cv.WithLabelValues(labels...).Add(float64(cur - p))
				}
			}
			addDelta(e.cudaTotalAllocBytes, cudaStat.TotalAllocBytes, prev.TotalAllocBytes)
			addDelta(e.cudaTotalFreeBytes, cudaStat.TotalFreeBytes, prev.TotalFreeBytes)
			addDelta(e.cudaAllocCount, cudaStat.AllocCount, prev.AllocCount)
			addDelta(e.cudaFreeCount, cudaStat.FreeCount, prev.FreeCount)
			addDelta(e.cudaMemcpyH2DBytes, cudaStat.MemcpyH2DBytes, prev.MemcpyH2DBytes)
			addDelta(e.cudaMemcpyD2HBytes, cudaStat.MemcpyD2HBytes, prev.MemcpyD2HBytes)
			addDelta(e.cudaMemcpyD2DBytes, cudaStat.MemcpyD2DBytes, prev.MemcpyD2DBytes)
			addDelta(e.cudaSyncCount, cudaStat.SyncCount, prev.SyncCount)
			addDelta(e.cudaSyncDurationTotal, cudaStat.TotalSyncDurationNs, prev.TotalSyncDurationNs)
			// Update snapshot
			prev.TotalAllocBytes = cudaStat.TotalAllocBytes
			prev.TotalFreeBytes = cudaStat.TotalFreeBytes
			prev.AllocCount = cudaStat.AllocCount
			prev.FreeCount = cudaStat.FreeCount
			prev.MemcpyH2DBytes = cudaStat.MemcpyH2DBytes
			prev.MemcpyD2HBytes = cudaStat.MemcpyD2HBytes
			prev.MemcpyD2DBytes = cudaStat.MemcpyD2DBytes
			prev.SyncCount = cudaStat.SyncCount
			prev.TotalSyncDurationNs = cudaStat.TotalSyncDurationNs
			e.prevStatsMu.Unlock()

			// Instantaneous gauges (can go up and down):
			e.cudaActiveAllocBytes.WithLabelValues(e.instanceID, pidStr, deviceID, podName, namespace).Set(float64(cudaStat.ActiveAllocBytes))

			// Count active allocations (we'll need to get this from the monitor)
			// For now, we can estimate: allocCount - freeCount
			activeAllocCount := int64(cudaStat.AllocCount) - int64(cudaStat.FreeCount)
			if activeAllocCount < 0 {
				activeAllocCount = 0
			}
			e.cudaActiveAllocs.WithLabelValues(e.instanceID, pidStr, deviceID, podName, namespace).Set(float64(activeAllocCount))
		}
	}

	// CRITICAL: Delete metrics for PIDs that are no longer active (instant cleanup)
	e.pidsMu.Lock()
	for oldPidKey := range e.activePIDs {
		if !currentPIDs[oldPidKey] {
			// PID disappeared - delete its metrics
			parts := strings.Split(oldPidKey, "_")
			if len(parts) == 2 {
				pid := parts[0]
				deviceID := parts[1]
				slog.Debug("removing prometheus metrics for exited process",
					"pid", pid,
					"device_id", deviceID)

				// Delete from all process metric vectors
				e.processGPUMemory.DeleteLabelValues(pid, deviceID, "unknown", "unknown")
				e.processKernelCount.DeleteLabelValues(pid, deviceID, "unknown", "unknown")
				// Try common pod/namespace combinations in case they were set
				e.processGPUMemory.DeleteLabelValues(pid, deviceID, "", "")
				e.processKernelCount.DeleteLabelValues(pid, deviceID, "", "")

				// Delete CUDA uprobe metrics
				e.cudaTotalAllocBytes.DeleteLabelValues(pid, deviceID, "unknown", "unknown")
				e.cudaTotalFreeBytes.DeleteLabelValues(pid, deviceID, "unknown", "unknown")
				e.cudaActiveAllocBytes.DeleteLabelValues(pid, deviceID, "unknown", "unknown")
				e.cudaAllocCount.DeleteLabelValues(pid, deviceID, "unknown", "unknown")
				e.cudaFreeCount.DeleteLabelValues(pid, deviceID, "unknown", "unknown")
				e.cudaMemcpyH2DBytes.DeleteLabelValues(pid, deviceID, "unknown", "unknown")
				e.cudaMemcpyD2HBytes.DeleteLabelValues(pid, deviceID, "unknown", "unknown")
				e.cudaMemcpyD2DBytes.DeleteLabelValues(pid, deviceID, "unknown", "unknown")
				e.cudaSyncCount.DeleteLabelValues(pid, deviceID, "unknown", "unknown")
				e.cudaSyncDurationTotal.DeleteLabelValues(pid, deviceID, "unknown", "unknown")
				e.cudaActiveAllocs.DeleteLabelValues(pid, deviceID, "unknown", "unknown")
			}
		}
	}
	e.activePIDs = currentPIDs
	e.pidsMu.Unlock()

	// Update GPU kernel-execution metrics (Phase 2.1 METRICS-01a/b/c).
	// Source: kernel_agg BPF hash map iterated by ebpfMonitorImpl.GetKernelMetrics.
	if len(kernelMetrics) > 0 {
		slog.Debug("updating kernel metrics in prometheus", "count", len(kernelMetrics))
		for _, kernel := range kernelMetrics {
			pidStr := fmt.Sprintf("%d", kernel.PID)
			kernelName := kernel.KernelName
			if kernelName == "" {
				kernelName = "unknown"
			}

			// PROD-04 D-12 + Landmine #6: gate on (pidStr, kernelName)
			// for all three METRICS-01a/b/c metric families. Single
			// Allow call covers the three Observe/Set sites because
			// they share the {pid, kernel_name} label tuple — one
			// distinct tuple in the seen-set, three metric updates.
			if e.kernelGuard.Allow(pidStr, kernelName) {
				// METRICS-01a: observe (pid, kernel_name) -> exec time (s) histogram
				if kernel.TotalExecTimeNs > 0 {
					execTimeSec := float64(kernel.TotalExecTimeNs) / 1e9
					e.kernelExecutionTime.WithLabelValues(pidStr, kernelName).Observe(execTimeSec)
					slog.Debug("gpu kernel exec time observed",
						"kernel_name", kernelName,
						"pid", pidStr,
						"call_count", kernel.CallCount,
						"total_ms", execTimeSec*1000)
				}

				// METRICS-01b: gauge (pid, kernel_name) -> launch count
				if kernel.CallCount > 0 {
					e.kernelThreadExecCount.WithLabelValues(pidStr, kernelName).Set(float64(kernel.CallCount))
				}

				// METRICS-01c: gauge (pid, kernel_name) -> last sync-observed exit timestamp (ns)
				if kernel.LastExitTimeNs > 0 {
					e.kernelThreadExitTime.WithLabelValues(pidStr, kernelName).Set(float64(kernel.LastExitTimeNs))
				}
			}
		}
	} else {
		// Phase 2.1 landed — the "data source pending" debug comment is
		// retired. Empty kernelMetrics now means no observed launches in
		// the scrape window (or no attached CUDA processes), not a missing
		// data source.
		slog.Debug("no kernel metrics in scrape window")
	}

	// Record collection duration
	duration := time.Since(start).Seconds()
	e.agentCollectionDuration.WithLabelValues("prometheus").Observe(duration)

	if len(gpuMetrics) == 0 {
		slog.Warn("prometheus update: no gpu metrics received, check nvml monitor")
	}
}

// UpdateHealthScores updates health score metrics
func (e *prometheusExporterImpl) UpdateHealthScores(scores map[int]*HealthScore, deviceNames map[int]string) {
	for deviceID, score := range scores {
		id := fmt.Sprintf("%d", deviceID)
		name := deviceNames[deviceID]
		if name == "" {
			name = fmt.Sprintf("GPU-%d", deviceID)
		}

		e.gpuHealthOverall.WithLabelValues(e.instanceID, id, name, score.Recommendation).Set(score.Overall)
		e.gpuHealthTemp.WithLabelValues(e.instanceID, id, name).Set(score.Temperature)
		e.gpuHealthMemory.WithLabelValues(e.instanceID, id, name).Set(score.Memory)
		e.gpuHealthUtil.WithLabelValues(e.instanceID, id, name).Set(score.GPU)
	}
}

// RecordError records a collection error
func (e *prometheusExporterImpl) RecordError(collector string) {
	e.agentCollectionErrors.WithLabelValues(collector).Inc()
}

// RecordDecodeError increments the API decode-error counter for the given
// endpoint and error type. Called from JSONHandler.HandleHealth /
// HandleCapacity when json.Decoder.Decode returns a non-nil error (BUG-02).
// endpoint is one of {"health","capacity"} today; error_type is one of
// {"decode","validation","deadline","unknown"} per D-11.
//
// PROD-04 D-13 (Plan 06-04): apiDecodeErrors is NOT routed through any
// BoundedLabelGuard — its cardinality is a fixed 2×4=8-tuple taxonomy
// (Phase 2 BUG-02 D-11). Same applies to agent_errors_total{component}
// (8-value typed enum from PROD-03 / Plan 06-03 D-11). Future contributors
// must NOT wrap these counters; doing so would block legitimate error
// accounting on an unrelated workload-PID seen-set.
func (e *prometheusExporterImpl) RecordDecodeError(endpoint, errorType string) {
	e.apiDecodeErrors.WithLabelValues(endpoint, errorType).Inc()
}

// SetDeviceMonitoringEnabled updates the GPU device monitoring status metric (Phase 1 MVP)
func (e *prometheusExporterImpl) SetDeviceMonitoringEnabled(enabled bool) {
	if enabled {
		e.gpuDeviceMonitoringEnabled.Set(1)
	} else {
		e.gpuDeviceMonitoringEnabled.Set(0)
	}
}
