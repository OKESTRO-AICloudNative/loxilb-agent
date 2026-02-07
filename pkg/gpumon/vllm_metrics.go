//go:build linux
// +build linux

/*
 * vllm_metrics.go: vLLM Phase Detection Prometheus Metrics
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
 * This module provides Prometheus metrics for vLLM prefill/decode phase
 * detection, enabling observability of LLM inference workload patterns.
 *
 * Metrics exposed:
 * - vllm_phase_invocations_total: Total invocations per phase
 * - vllm_phase_duration_seconds_total: Total duration per phase
 * - vllm_phase_duration_seconds_avg: Average duration per phase
 * - vllm_phase_duration_seconds_p50/p95/p99: Duration percentiles
 * - vllm_phase_grid_size_avg: Average grid size per phase
 * - vllm_phase_rate_per_second: Invocation rate per phase
 * - vllm_phase_enabled: Phase detection enabled status
 * - vllm_phase_threshold: Current grid size threshold
 *
 * Reference: docs/VLLM_BPFTIME_IMPLEMENTATION.md
 */

package gpumon

import (
	"fmt"
	"log"
	"sync"

	"github.com/prometheus/client_golang/prometheus"
)

// VLLMMetricsExporter exports vLLM phase detection metrics to Prometheus
type VLLMMetricsExporter struct {
	monitor   *VLLMPhaseMonitor
	namespace string
	mu        sync.RWMutex
	enabled   bool

	// Phase metrics
	phaseInvocationsTotal *prometheus.GaugeVec
	phaseDurationTotal    *prometheus.GaugeVec
	phaseDurationAvg      *prometheus.GaugeVec
	phaseDurationMin      *prometheus.GaugeVec
	phaseDurationMax      *prometheus.GaugeVec
	phaseDurationP50      *prometheus.GaugeVec
	phaseDurationP95      *prometheus.GaugeVec
	phaseDurationP99      *prometheus.GaugeVec
	phaseGridSizeAvg      *prometheus.GaugeVec
	phaseGridSizeMin      *prometheus.GaugeVec
	phaseGridSizeMax      *prometheus.GaugeVec
	phaseRatePerSecond    *prometheus.GaugeVec

	// Histogram buckets for duration distribution
	phaseDurationHistogram *prometheus.GaugeVec

	// Configuration metrics
	phaseEnabled   prometheus.Gauge
	phaseThreshold prometheus.Gauge

	// Monitor health metrics
	monitorPollCount     prometheus.Gauge
	monitorPollErrors    prometheus.Gauge
	monitorConfigUpdates prometheus.Gauge

	// Track registration state
	registered bool
}

// VLLMMetricsConfig holds configuration for the metrics exporter
type VLLMMetricsConfig struct {
	Namespace string // Prometheus namespace prefix
}

// NewVLLMMetricsExporter creates a new vLLM metrics exporter
func NewVLLMMetricsExporter(monitor *VLLMPhaseMonitor, cfg *VLLMMetricsConfig) *VLLMMetricsExporter {
	namespace := "loxilb_agent"
	if cfg != nil && cfg.Namespace != "" {
		namespace = cfg.Namespace
	}

	e := &VLLMMetricsExporter{
		monitor:   monitor,
		namespace: namespace,
		enabled:   false,
	}

	e.initMetrics()
	return e
}

// initMetrics initializes all Prometheus metrics
func (e *VLLMMetricsExporter) initMetrics() {
	ns := e.namespace
	phaseLabels := []string{"phase"} // "prefill" or "decode"

	// Phase invocation metrics
	e.phaseInvocationsTotal = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: ns,
			Subsystem: "vllm",
			Name:      "phase_invocations_total",
			Help:      "Total number of kernel invocations per inference phase",
		},
		phaseLabels,
	)

	// Duration metrics (in seconds for Prometheus convention)
	e.phaseDurationTotal = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: ns,
			Subsystem: "vllm",
			Name:      "phase_duration_seconds_total",
			Help:      "Total duration spent in each inference phase (seconds)",
		},
		phaseLabels,
	)

	e.phaseDurationAvg = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: ns,
			Subsystem: "vllm",
			Name:      "phase_duration_seconds_avg",
			Help:      "Average duration per invocation in each phase (seconds)",
		},
		phaseLabels,
	)

	e.phaseDurationMin = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: ns,
			Subsystem: "vllm",
			Name:      "phase_duration_seconds_min",
			Help:      "Minimum duration observed in each phase (seconds)",
		},
		phaseLabels,
	)

	e.phaseDurationMax = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: ns,
			Subsystem: "vllm",
			Name:      "phase_duration_seconds_max",
			Help:      "Maximum duration observed in each phase (seconds)",
		},
		phaseLabels,
	)

	// Percentile metrics (estimated from histogram)
	e.phaseDurationP50 = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: ns,
			Subsystem: "vllm",
			Name:      "phase_duration_seconds_p50",
			Help:      "Estimated 50th percentile (median) duration per phase (seconds)",
		},
		phaseLabels,
	)

	e.phaseDurationP95 = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: ns,
			Subsystem: "vllm",
			Name:      "phase_duration_seconds_p95",
			Help:      "Estimated 95th percentile duration per phase (seconds)",
		},
		phaseLabels,
	)

	e.phaseDurationP99 = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: ns,
			Subsystem: "vllm",
			Name:      "phase_duration_seconds_p99",
			Help:      "Estimated 99th percentile duration per phase (seconds)",
		},
		phaseLabels,
	)

	// Grid size metrics (useful for understanding workload characteristics)
	e.phaseGridSizeAvg = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: ns,
			Subsystem: "vllm",
			Name:      "phase_grid_size_avg",
			Help:      "Average CUDA grid size (total blocks) per phase",
		},
		phaseLabels,
	)

	e.phaseGridSizeMin = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: ns,
			Subsystem: "vllm",
			Name:      "phase_grid_size_min",
			Help:      "Minimum CUDA grid size observed per phase",
		},
		phaseLabels,
	)

	e.phaseGridSizeMax = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: ns,
			Subsystem: "vllm",
			Name:      "phase_grid_size_max",
			Help:      "Maximum CUDA grid size observed per phase",
		},
		phaseLabels,
	)

	// Rate metrics
	e.phaseRatePerSecond = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: ns,
			Subsystem: "vllm",
			Name:      "phase_rate_per_second",
			Help:      "Current invocation rate per phase (invocations/second)",
		},
		phaseLabels,
	)

	// Histogram bucket counts (for detailed distribution analysis)
	// Buckets: 0-1ms, 1-10ms, 10-100ms, >100ms
	e.phaseDurationHistogram = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: ns,
			Subsystem: "vllm",
			Name:      "phase_duration_histogram_bucket",
			Help:      "Duration histogram bucket counts per phase",
		},
		[]string{"phase", "bucket"},
	)

	// Configuration metrics
	e.phaseEnabled = prometheus.NewGauge(
		prometheus.GaugeOpts{
			Namespace: ns,
			Subsystem: "vllm",
			Name:      "phase_detection_enabled",
			Help:      "Whether vLLM phase detection is enabled (0=disabled, 1=enabled)",
		},
	)

	e.phaseThreshold = prometheus.NewGauge(
		prometheus.GaugeOpts{
			Namespace: ns,
			Subsystem: "vllm",
			Name:      "phase_grid_threshold",
			Help:      "Grid size threshold for prefill/decode classification",
		},
	)

	// Monitor health metrics
	e.monitorPollCount = prometheus.NewGauge(
		prometheus.GaugeOpts{
			Namespace: ns,
			Subsystem: "vllm",
			Name:      "monitor_poll_count_total",
			Help:      "Total number of BPF map polls",
		},
	)

	e.monitorPollErrors = prometheus.NewGauge(
		prometheus.GaugeOpts{
			Namespace: ns,
			Subsystem: "vllm",
			Name:      "monitor_poll_errors_total",
			Help:      "Total number of BPF map poll errors",
		},
	)

	e.monitorConfigUpdates = prometheus.NewGauge(
		prometheus.GaugeOpts{
			Namespace: ns,
			Subsystem: "vllm",
			Name:      "monitor_config_updates_total",
			Help:      "Total number of configuration updates",
		},
	)
}

// Register registers all metrics with Prometheus
func (e *VLLMMetricsExporter) Register() error {
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.registered {
		return nil
	}

	collectors := []prometheus.Collector{
		e.phaseInvocationsTotal,
		e.phaseDurationTotal,
		e.phaseDurationAvg,
		e.phaseDurationMin,
		e.phaseDurationMax,
		e.phaseDurationP50,
		e.phaseDurationP95,
		e.phaseDurationP99,
		e.phaseGridSizeAvg,
		e.phaseGridSizeMin,
		e.phaseGridSizeMax,
		e.phaseRatePerSecond,
		e.phaseDurationHistogram,
		e.phaseEnabled,
		e.phaseThreshold,
		e.monitorPollCount,
		e.monitorPollErrors,
		e.monitorConfigUpdates,
	}

	for _, c := range collectors {
		if err := prometheus.Register(c); err != nil {
			// If already registered, continue (may happen in tests)
			if _, ok := err.(prometheus.AlreadyRegisteredError); !ok {
				return err
			}
		}
	}

	e.registered = true
	e.enabled = true
	log.Printf("[vllm-metrics] Prometheus metrics registered")
	return nil
}

// Unregister unregisters all metrics from Prometheus
func (e *VLLMMetricsExporter) Unregister() {
	e.mu.Lock()
	defer e.mu.Unlock()

	if !e.registered {
		return
	}

	prometheus.Unregister(e.phaseInvocationsTotal)
	prometheus.Unregister(e.phaseDurationTotal)
	prometheus.Unregister(e.phaseDurationAvg)
	prometheus.Unregister(e.phaseDurationMin)
	prometheus.Unregister(e.phaseDurationMax)
	prometheus.Unregister(e.phaseDurationP50)
	prometheus.Unregister(e.phaseDurationP95)
	prometheus.Unregister(e.phaseDurationP99)
	prometheus.Unregister(e.phaseGridSizeAvg)
	prometheus.Unregister(e.phaseGridSizeMin)
	prometheus.Unregister(e.phaseGridSizeMax)
	prometheus.Unregister(e.phaseRatePerSecond)
	prometheus.Unregister(e.phaseDurationHistogram)
	prometheus.Unregister(e.phaseEnabled)
	prometheus.Unregister(e.phaseThreshold)
	prometheus.Unregister(e.monitorPollCount)
	prometheus.Unregister(e.monitorPollErrors)
	prometheus.Unregister(e.monitorConfigUpdates)

	e.registered = false
	e.enabled = false
	log.Printf("[vllm-metrics] Prometheus metrics unregistered")
}

// Update fetches the latest metrics from the monitor and updates Prometheus
func (e *VLLMMetricsExporter) Update() error {
	e.mu.RLock()
	defer e.mu.RUnlock()

	if !e.enabled || e.monitor == nil {
		return nil
	}

	// Update prefill metrics
	if prefill, err := e.monitor.GetPrefillMetrics(); err == nil {
		e.updatePhaseMetrics("prefill", prefill)
	}

	// Update decode metrics
	if decode, err := e.monitor.GetDecodeMetrics(); err == nil {
		e.updatePhaseMetrics("decode", decode)
	}

	// Update histogram bucket counts
	if prefillSummary, decodeSummary := e.monitor.GetRawSummaries(); prefillSummary != nil {
		e.updateHistogramBuckets("prefill", prefillSummary)
		e.updateHistogramBuckets("decode", decodeSummary)
	}

	// Update configuration metrics
	if config, err := e.monitor.GetConfig(); err == nil {
		if config.Enabled != 0 {
			e.phaseEnabled.Set(1)
		} else {
			e.phaseEnabled.Set(0)
		}
		e.phaseThreshold.Set(float64(config.PrefillGridThreshold))
	}

	// Update monitor health metrics
	pollCount, pollErrors, configUpdates := e.monitor.GetStatistics()
	e.monitorPollCount.Set(float64(pollCount))
	e.monitorPollErrors.Set(float64(pollErrors))
	e.monitorConfigUpdates.Set(float64(configUpdates))

	return nil
}

// updatePhaseMetrics updates all metrics for a specific phase
func (e *VLLMMetricsExporter) updatePhaseMetrics(phase string, metrics *VLLMPhaseMetrics) {
	labels := prometheus.Labels{"phase": phase}

	e.phaseInvocationsTotal.With(labels).Set(float64(metrics.TotalInvocations))

	// Convert nanoseconds to seconds for Prometheus convention
	e.phaseDurationTotal.With(labels).Set(float64(metrics.TotalDurationNs) / 1e9)
	e.phaseDurationAvg.With(labels).Set(metrics.AvgDurationNs / 1e9)
	e.phaseDurationMin.With(labels).Set(float64(metrics.MinDurationNs) / 1e9)
	e.phaseDurationMax.With(labels).Set(float64(metrics.MaxDurationNs) / 1e9)

	// Convert microseconds to seconds for percentiles
	e.phaseDurationP50.With(labels).Set(metrics.P50DurationUs / 1e6)
	e.phaseDurationP95.With(labels).Set(metrics.P95DurationUs / 1e6)
	e.phaseDurationP99.With(labels).Set(metrics.P99DurationUs / 1e6)

	// Grid size metrics
	e.phaseGridSizeAvg.With(labels).Set(metrics.AvgGridSize)
	e.phaseGridSizeMin.With(labels).Set(float64(metrics.MinGridSize))
	e.phaseGridSizeMax.With(labels).Set(float64(metrics.MaxGridSize))

	// Rate metric
	e.phaseRatePerSecond.With(labels).Set(metrics.InvocationsPerSec)
}

// updateHistogramBuckets updates histogram bucket counts for a phase
func (e *VLLMMetricsExporter) updateHistogramBuckets(phase string, summary *VLLMPhaseSummary) {
	// Bucket: 0-1ms
	e.phaseDurationHistogram.With(prometheus.Labels{
		"phase":  phase,
		"bucket": "0_1ms",
	}).Set(float64(summary.Hist0_1ms))

	// Bucket: 1-10ms
	e.phaseDurationHistogram.With(prometheus.Labels{
		"phase":  phase,
		"bucket": "1_10ms",
	}).Set(float64(summary.Hist1_10ms))

	// Bucket: 10-100ms
	e.phaseDurationHistogram.With(prometheus.Labels{
		"phase":  phase,
		"bucket": "10_100ms",
	}).Set(float64(summary.Hist10_100ms))

	// Bucket: >100ms
	e.phaseDurationHistogram.With(prometheus.Labels{
		"phase":  phase,
		"bucket": "100ms_plus",
	}).Set(float64(summary.Hist100msPlus))
}

// IsEnabled returns whether the exporter is enabled
func (e *VLLMMetricsExporter) IsEnabled() bool {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.enabled
}

// SetEnabled enables or disables metric updates
func (e *VLLMMetricsExporter) SetEnabled(enabled bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.enabled = enabled
}

// GetMonitor returns the underlying phase monitor
func (e *VLLMMetricsExporter) GetMonitor() *VLLMPhaseMonitor {
	return e.monitor
}

// ============================================================
// Hello World Metrics for Verification
// ============================================================

// VLLMHelloMetrics provides metrics for the hello world verification test
type VLLMHelloMetrics struct {
	namespace string
	mu        sync.RWMutex

	// Hello event counter
	helloEventsTotal *prometheus.CounterVec

	// Last hello event info
	lastHelloTimestamp prometheus.Gauge
	lastHelloSequence  prometheus.Gauge
	lastHelloPID       prometheus.Gauge

	registered bool
}

// NewVLLMHelloMetrics creates a new hello world metrics exporter
func NewVLLMHelloMetrics(namespace string) *VLLMHelloMetrics {
	if namespace == "" {
		namespace = "loxilb_agent"
	}

	m := &VLLMHelloMetrics{
		namespace: namespace,
	}

	m.helloEventsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: namespace,
			Subsystem: "vllm",
			Name:      "hello_events_total",
			Help:      "Total number of hello marker events received",
		},
		[]string{"pid"},
	)

	m.lastHelloTimestamp = prometheus.NewGauge(
		prometheus.GaugeOpts{
			Namespace: namespace,
			Subsystem: "vllm",
			Name:      "hello_last_timestamp_ns",
			Help:      "Timestamp of the last hello event (nanoseconds)",
		},
	)

	m.lastHelloSequence = prometheus.NewGauge(
		prometheus.GaugeOpts{
			Namespace: namespace,
			Subsystem: "vllm",
			Name:      "hello_last_sequence",
			Help:      "Sequence number of the last hello event",
		},
	)

	m.lastHelloPID = prometheus.NewGauge(
		prometheus.GaugeOpts{
			Namespace: namespace,
			Subsystem: "vllm",
			Name:      "hello_last_pid",
			Help:      "PID of the last hello event",
		},
	)

	return m
}

// Register registers hello world metrics with Prometheus
func (m *VLLMHelloMetrics) Register() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.registered {
		return nil
	}

	collectors := []prometheus.Collector{
		m.helloEventsTotal,
		m.lastHelloTimestamp,
		m.lastHelloSequence,
		m.lastHelloPID,
	}

	for _, c := range collectors {
		if err := prometheus.Register(c); err != nil {
			if _, ok := err.(prometheus.AlreadyRegisteredError); !ok {
				return err
			}
		}
	}

	m.registered = true
	log.Printf("[vllm-hello-metrics] Hello world metrics registered")
	return nil
}

// RecordHelloEvent records a hello marker event
func (m *VLLMHelloMetrics) RecordHelloEvent(pid uint32, sequence uint32, timestampNs uint64) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if !m.registered {
		return
	}

	pidStr := fmt.Sprintf("%d", pid)
	m.helloEventsTotal.WithLabelValues(pidStr).Inc()
	m.lastHelloTimestamp.Set(float64(timestampNs))
	m.lastHelloSequence.Set(float64(sequence))
	m.lastHelloPID.Set(float64(pid))
}
