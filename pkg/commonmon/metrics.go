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

package commonmon

import (
	"github.com/prometheus/client_golang/prometheus"
)

// CommonProbeMetrics holds all Prometheus metrics for Tier 1 common probes
// Uses namespace "loxilb_agent" for consistency with existing metrics
type CommonProbeMetrics struct {
	namespace  string // "loxilb_agent"
	instanceID string // Node instance identifier

	// ============================================================
	// Latency Metrics (Golden Signal #1)
	// ============================================================
	inferenceLatencyP99Ms *prometheus.GaugeVec // Derived from network latency
	inferenceLatencyP95Ms *prometheus.GaugeVec
	inferenceLatencyP50Ms *prometheus.GaugeVec

	// ============================================================
	// Error Metrics (Golden Signals #2, #3)
	// ============================================================
	inferenceErrorsTotal  *prometheus.CounterVec // Derived from network errors
	inferenceTimeoutTotal *prometheus.CounterVec // Derived from TCP timeouts

	// ============================================================
	// Throughput Metrics (Golden Signal #4)
	// ============================================================
	inferenceRequestsPerSec *prometheus.GaugeVec // Derived from network activity

	// ============================================================
	// Saturation Metrics (Golden Signals #5-8)
	// ============================================================
	inferenceQueueDepth   *prometheus.GaugeVec // App-level (optional)
	cpuUtilizationPercent *prometheus.GaugeVec // From /proc/stat
	gpuMemoryUsedPercent  *prometheus.GaugeVec // From NVML (existing)
	memoryAvailableMB     *prometheus.GaugeVec // From /proc/meminfo

	// ============================================================
	// Network Health Metrics (Golden Signals #9-11)
	// ============================================================
	networkLatencyHistogram  *prometheus.HistogramVec // From sockops RTT (proper percentile calculation)
	networkLatencyP99Ms      *prometheus.GaugeVec     // Deprecated: Use histogram_quantile() instead
	networkLatencyP95Ms      *prometheus.GaugeVec     // Deprecated: Use histogram_quantile() instead
	networkLatencyP50Ms      *prometheus.GaugeVec     // Deprecated: Use histogram_quantile() instead
	networkErrorsTotal       *prometheus.CounterVec   // TCP retransmissions
	networkTimeoutsTotal     *prometheus.CounterVec   // TCP timeouts
	networkConnectionsActive *prometheus.GaugeVec     // Active connections

	// ============================================================
	// System Health Metrics (Golden Signals #12-13)
	// ============================================================
	cpuThrottleEventsTotal *prometheus.CounterVec // From cpu_frequency tracepoint
	memoryOOMKillsTotal    *prometheus.CounterVec // From oom_kill tracepoint

	// ============================================================
	// Detailed Network Metrics
	// ============================================================
	networkBytesSent            *prometheus.CounterVec
	networkBytesReceived        *prometheus.CounterVec
	networkRetransmissionsTotal *prometheus.CounterVec
	networkRTTMicroseconds      *prometheus.HistogramVec

	// Connection lifecycle tracking
	networkConnectionsTotal       *prometheus.CounterVec // Total connections seen
	networkConnectionsEstablished *prometheus.CounterVec // New connections established
	networkConnectionsClosed      *prometheus.CounterVec // Connections closed

	// Throughput (instantaneous rates)
	networkThroughputBytesSent     *prometheus.GaugeVec // Current send rate
	networkThroughputBytesReceived *prometheus.GaugeVec // Current receive rate

	// Retransmission rate
	networkRetransmissionRate *prometheus.GaugeVec // Retransmission rate per connection

	// RTT statistics (complementing histogram)
	networkRTTAvgMs *prometheus.GaugeVec // Average RTT
	networkRTTMinMs *prometheus.GaugeVec // Minimum RTT
	networkRTTMaxMs *prometheus.GaugeVec // Maximum RTT

	// ============================================================
	// Detailed Scheduler Metrics
	// ============================================================
	schedContextSwitchesTotal   *prometheus.CounterVec
	schedRunqueueLatencyP99Ms   *prometheus.GaugeVec
	schedRunqueueLatencyP95Ms   *prometheus.GaugeVec
	schedVoluntarySwitchesTotal *prometheus.CounterVec
	schedPreemptedSwitchesTotal *prometheus.CounterVec

	// ============================================================
	// Detailed Memory Metrics
	// ============================================================
	memoryPageFaultsTotal     *prometheus.CounterVec
	memoryAllocFailuresTotal  *prometheus.CounterVec
	memoryOOMKilledPID        *prometheus.GaugeVec // Last killed PID
	memoryOOMKilledPagesFreed *prometheus.CounterVec

	// ============================================================
	// Detailed Thermal Metrics
	// ============================================================
	thermalCPUFrequencyMHz        *prometheus.GaugeVec
	thermalCPUThrottleCount       *prometheus.CounterVec
	thermalZoneTemperatureCelsius *prometheus.GaugeVec
	thermalZoneTripCount          *prometheus.CounterVec

	// ============================================================
	// Internal Statistics
	// ============================================================
	commonProbeEventsTotal    *prometheus.CounterVec // Total events by type
	commonProbeEventsDropped  *prometheus.CounterVec // Dropped events
	commonProbeEventsFiltered *prometheus.CounterVec // Filtered by PID
	commonProbeBytesSubmitted *prometheus.CounterVec // Bytes submitted to ringbuf
	commonProbeErrors         *prometheus.CounterVec // Errors by type

	// Safety breaker
	safetyBreakerTriggered *prometheus.CounterVec
}

// NewCommonProbeMetrics creates a new metrics registry
func NewCommonProbeMetrics(namespace string, instanceID string) (*CommonProbeMetrics, error) {
	if namespace == "" {
		namespace = "loxilb_agent"
	}
	if instanceID == "" {
		instanceID = "localhost"
	}

	m := &CommonProbeMetrics{
		namespace:  namespace,
		instanceID: instanceID,
	}

	// ============================================================
	// Initialize Latency Metrics
	// ============================================================
	m.inferenceLatencyP99Ms = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "inference_latency_p99_ms",
			Help:      "P99 inference latency in milliseconds (derived from network latency)",
		},
		[]string{"pid", "comm"},
	)

	m.inferenceLatencyP95Ms = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "inference_latency_p95_ms",
			Help:      "P95 inference latency in milliseconds",
		},
		[]string{"pid", "comm"},
	)

	m.inferenceLatencyP50Ms = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "inference_latency_p50_ms",
			Help:      "P50 inference latency in milliseconds",
		},
		[]string{"pid", "comm"},
	)

	// ============================================================
	// Initialize Error Metrics
	// ============================================================
	m.inferenceErrorsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: namespace,
			Name:      "inference_errors_total",
			Help:      "Total inference errors (derived from network errors)",
		},
		[]string{"pid", "comm", "error_type"},
	)

	m.inferenceTimeoutTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: namespace,
			Name:      "inference_timeout_total",
			Help:      "Total inference timeouts",
		},
		[]string{"pid", "comm"},
	)

	// ============================================================
	// Initialize Throughput Metrics
	// ============================================================
	m.inferenceRequestsPerSec = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "inference_requests_per_sec",
			Help:      "Inference requests per second",
		},
		[]string{"pid", "comm"},
	)

	// ============================================================
	// Initialize Saturation Metrics
	// ============================================================
	m.cpuUtilizationPercent = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "cpu_utilization_percent",
			Help:      "CPU utilization percentage",
		},
		[]string{"cpu"},
	)

	m.memoryAvailableMB = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "memory_available_mb",
			Help:      "Available system memory in MB",
		},
		[]string{},
	)

	// ============================================================
	// Initialize Network Health Metrics
	// ============================================================
	m.networkLatencyP99Ms = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "network_latency_p99_ms",
			Help:      "DEPRECATED: P99 network latency in milliseconds. Use histogram_quantile(0.99, loxilb_agent_network_latency_seconds_bucket) instead.",
		},
		[]string{"instance", "pid", "sport", "dport"},
	)

	// Histogram for proper percentile calculation
	m.networkLatencyHistogram = prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Namespace: namespace,
			Name:      "network_latency_seconds",
			Help:      "Network latency distribution in seconds (use histogram_quantile for percentiles)",
			// Buckets: 10µs to ~10s, optimized for sub-millisecond to second range
			Buckets: []float64{
				0.00001, 0.00002, 0.00005, 0.0001, 0.0002, 0.0005, // 10µs - 500µs
				0.001, 0.002, 0.005, 0.01, 0.02, 0.05, // 1ms - 50ms
				0.1, 0.2, 0.5, 1.0, 2.0, 5.0, 10.0, // 100ms - 10s
			},
		},
		// Reverted optimization to match collectors.go usage and prevent panics
		// defined as []string{"instance", "pid", "sport", "dport"} in P99
		[]string{"instance", "pid", "sport", "dport"},
	)

	m.networkLatencyP95Ms = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "network_latency_p95_ms",
			Help:      "DEPRECATED: P95 network latency in milliseconds. Use histogram_quantile(0.95, loxilb_agent_network_latency_seconds_bucket) instead.",
		},
		[]string{"instance", "pid", "sport", "dport"},
	)

	m.networkLatencyP50Ms = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "network_latency_p50_ms",
			Help:      "DEPRECATED: P50 network latency in milliseconds. Use histogram_quantile(0.50, loxilb_agent_network_latency_seconds_bucket) instead.",
		},
		[]string{"instance", "pid", "sport", "dport"},
	)

	m.networkErrorsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: namespace,
			Name:      "network_errors_total",
			Help:      "Total network errors (TCP retransmissions, timeouts)",
		},
		[]string{"instance", "pid", "error_type"},
	)

	m.networkTimeoutsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: namespace,
			Name:      "network_timeouts_total",
			Help:      "Total network timeouts",
		},
		[]string{"instance", "pid"},
	)

	m.networkConnectionsActive = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "network_connections_active",
			Help:      "Active network connections",
		},
		[]string{"instance", "pid", "state"},
	)

	// ============================================================
	// Initialize System Health Metrics
	// ============================================================
	m.cpuThrottleEventsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: namespace,
			Name:      "cpu_throttle_events_total",
			Help:      "Total CPU throttle events (thermal)",
		},
		[]string{"cpu"},
	)

	m.memoryOOMKillsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: namespace,
			Name:      "memory_oom_kills_total",
			Help:      "Total OOM killer invocations",
		},
		[]string{},
	)

	// ============================================================
	// Initialize Detailed Network Metrics
	// ============================================================
	m.networkBytesSent = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: namespace,
			Name:      "network_bytes_sent_total",
			Help:      "Total bytes sent over network",
		},
		[]string{"instance", "pid"},
	)

	m.networkBytesReceived = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: namespace,
			Name:      "network_bytes_received_total",
			Help:      "Total bytes received from network",
		},
		[]string{"instance", "pid"},
	)

	m.networkRetransmissionsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: namespace,
			Name:      "network_retransmissions_total",
			Help:      "Total TCP retransmissions",
		},
		[]string{"instance", "pid"},
	)

	m.networkRTTMicroseconds = prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Namespace: namespace,
			Name:      "network_rtt_microseconds",
			Help:      "Network RTT histogram in microseconds",
			Buckets:   []float64{100, 500, 1000, 5000, 10000, 50000, 100000},
		},
		[]string{"instance", "pid"},
	)

	// Connection lifecycle metrics
	m.networkConnectionsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: namespace,
			Name:      "network_connections_total",
			Help:      "Total number of connections tracked",
		},
		[]string{"instance", "pid"},
	)

	m.networkConnectionsEstablished = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: namespace,
			Name:      "network_connections_established_total",
			Help:      "Total number of connections established",
		},
		[]string{"instance", "pid"},
	)

	m.networkConnectionsClosed = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: namespace,
			Name:      "network_connections_closed_total",
			Help:      "Total number of connections closed",
		},
		[]string{"instance", "pid"},
	)

	// Throughput gauges (instantaneous rates)
	m.networkThroughputBytesSent = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "network_throughput_bytes_sent",
			Help:      "Current network send throughput in bytes/sec",
		},
		[]string{"instance", "pid"},
	)

	m.networkThroughputBytesReceived = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "network_throughput_bytes_received",
			Help:      "Current network receive throughput in bytes/sec",
		},
		[]string{"instance", "pid"},
	)

	// Retransmission rate gauge
	m.networkRetransmissionRate = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "network_retransmission_rate",
			Help:      "Current retransmission rate (retransmits/sec)",
		},
		[]string{"instance", "pid"},
	)

	// RTT statistics gauges
	m.networkRTTAvgMs = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "network_rtt_avg_ms",
			Help:      "Average RTT in milliseconds",
		},
		[]string{},
	)

	m.networkRTTMinMs = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "network_rtt_min_ms",
			Help:      "Minimum RTT in milliseconds",
		},
		[]string{},
	)

	m.networkRTTMaxMs = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "network_rtt_max_ms",
			Help:      "Maximum RTT in milliseconds",
		},
		[]string{},
	)

	// ============================================================
	// Initialize Detailed Scheduler Metrics
	// ============================================================
	m.schedContextSwitchesTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: namespace,
			Name:      "sched_context_switches_total",
			Help:      "Total context switches",
		},
		[]string{"cpu"},
	)

	m.schedRunqueueLatencyP99Ms = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "sched_runqueue_latency_p99_ms",
			Help:      "P99 runqueue latency in milliseconds",
		},
		[]string{"pid", "comm"},
	)

	m.schedRunqueueLatencyP95Ms = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "sched_runqueue_latency_p95_ms",
			Help:      "P95 runqueue latency in milliseconds",
		},
		[]string{"pid", "comm"},
	)

	m.schedVoluntarySwitchesTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: namespace,
			Name:      "sched_voluntary_switches_total",
			Help:      "Total voluntary context switches",
		},
		[]string{"instance", "pid"},
	)

	m.schedPreemptedSwitchesTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: namespace,
			Name:      "sched_preempted_switches_total",
			Help:      "Total preempted context switches",
		},
		[]string{"instance", "pid"},
	)

	// ============================================================
	// Initialize Detailed Memory Metrics
	// ============================================================
	m.memoryPageFaultsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: namespace,
			Name:      "memory_page_faults_total",
			Help:      "Total page faults",
		},
		[]string{"pid", "fault_type"},
	)

	m.memoryAllocFailuresTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: namespace,
			Name:      "memory_alloc_failures_total",
			Help:      "Total memory allocation failures",
		},
		[]string{"instance", "pid"},
	)

	m.memoryOOMKilledPID = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "memory_oom_killed_pid",
			Help:      "PID of last process killed by OOM",
		},
		[]string{"comm"},
	)

	m.memoryOOMKilledPagesFreed = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: namespace,
			Name:      "memory_oom_killed_pages_freed_total",
			Help:      "Total pages freed by OOM killer",
		},
		[]string{},
	)

	// ============================================================
	// Initialize Detailed Thermal Metrics
	// ============================================================
	m.thermalCPUFrequencyMHz = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "thermal_cpu_frequency_mhz",
			Help:      "Current CPU frequency in MHz",
		},
		[]string{"cpu"},
	)

	m.thermalCPUThrottleCount = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: namespace,
			Name:      "thermal_cpu_throttle_count_total",
			Help:      "Total CPU thermal throttle events",
		},
		[]string{"cpu"},
	)

	m.thermalZoneTemperatureCelsius = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "thermal_zone_temperature_celsius",
			Help:      "Thermal zone temperature in Celsius",
		},
		[]string{"zone_id", "zone_name"},
	)

	m.thermalZoneTripCount = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: namespace,
			Name:      "thermal_zone_trip_count_total",
			Help:      "Total thermal zone trip events",
		},
		[]string{"zone_id", "trip_type"},
	)

	// ============================================================
	// Initialize Internal Statistics
	// ============================================================
	m.commonProbeEventsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: namespace,
			Name:      "common_probe_events_total",
			Help:      "Total common probe events by type",
		},
		[]string{"event_type"},
	)

	m.commonProbeEventsDropped = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: namespace,
			Name:      "common_probe_events_dropped_total",
			Help:      "Total common probe events dropped (ring buffer full)",
		},
		[]string{},
	)

	m.commonProbeEventsFiltered = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: namespace,
			Name:      "common_probe_events_filtered_total",
			Help:      "Total common probe events filtered by PID",
		},
		[]string{},
	)

	m.commonProbeBytesSubmitted = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: namespace,
			Name:      "common_probe_bytes_submitted_total",
			Help:      "Total bytes submitted to ring buffer",
		},
		[]string{},
	)

	m.commonProbeErrors = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: namespace,
			Name:      "common_probe_errors_total",
			Help:      "Total common probe errors by type",
		},
		[]string{"error_type"},
	)

	m.safetyBreakerTriggered = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: namespace,
			Name:      "safety_breaker_triggered_total",
			Help:      "Total times safety breaker was triggered",
		},
		[]string{},
	)

	// Initialize metrics with zero values to make them visible in /metrics
	// This is required for CounterVec - they don't appear until touched
	m.commonProbeEventsTotal.WithLabelValues("network").Add(0)
	m.commonProbeEventsDropped.WithLabelValues().Add(0)
	m.commonProbeErrors.WithLabelValues("parse_error").Add(0)
	m.commonProbeEventsFiltered.WithLabelValues().Add(0)
	m.commonProbeBytesSubmitted.WithLabelValues().Add(0)
	m.networkBytesSent.WithLabelValues(m.instanceID, "0").Add(0)
	m.networkBytesReceived.WithLabelValues(m.instanceID, "0").Add(0)
	m.networkConnectionsActive.WithLabelValues(m.instanceID, "0", "tcp").Set(0)
	m.networkRetransmissionsTotal.WithLabelValues(m.instanceID, "0").Add(0)

	// Initialize latency metrics (need 3 labels: pid, sport, dport)
	m.networkLatencyP99Ms.WithLabelValues(m.instanceID, "0", "0", "0").Set(0)
	m.networkLatencyP95Ms.WithLabelValues(m.instanceID, "0", "0", "0").Set(0)
	m.networkLatencyP50Ms.WithLabelValues(m.instanceID, "0", "0", "0").Set(0)

	// Initialize new connection lifecycle metrics
	m.networkConnectionsTotal.WithLabelValues(m.instanceID, "0").Add(0)
	m.networkConnectionsEstablished.WithLabelValues(m.instanceID, "0").Add(0)
	m.networkConnectionsClosed.WithLabelValues(m.instanceID, "0").Add(0)

	// Initialize throughput gauges
	m.networkThroughputBytesSent.WithLabelValues(m.instanceID, "0").Set(0)
	m.networkThroughputBytesReceived.WithLabelValues(m.instanceID, "0").Set(0)

	// Initialize retransmission rate gauge
	m.networkRetransmissionRate.WithLabelValues(m.instanceID, "0").Set(0)

	// Initialize RTT statistics gauges
	m.networkRTTAvgMs.WithLabelValues().Set(0)
	m.networkRTTMinMs.WithLabelValues().Set(0)
	m.networkRTTMaxMs.WithLabelValues().Set(0)

	return m, nil
}

// Collectors returns all metrics for registration with Prometheus
func (m *CommonProbeMetrics) Collectors() []prometheus.Collector {
	return []prometheus.Collector{
		// Latency
		m.inferenceLatencyP99Ms,
		m.inferenceLatencyP95Ms,
		m.inferenceLatencyP50Ms,

		// Errors
		m.inferenceErrorsTotal,
		m.inferenceTimeoutTotal,

		// Throughput
		m.inferenceRequestsPerSec,

		// Saturation
		m.cpuUtilizationPercent,
		m.memoryAvailableMB,

		// Network Health
		m.networkLatencyHistogram,
		m.networkLatencyP99Ms,
		m.networkLatencyP95Ms,
		m.networkLatencyP50Ms,
		m.networkErrorsTotal,
		m.networkTimeoutsTotal,
		m.networkConnectionsActive,

		// System Health
		m.cpuThrottleEventsTotal,
		m.memoryOOMKillsTotal,

		// Detailed Network
		m.networkBytesSent,
		m.networkBytesReceived,
		m.networkRetransmissionsTotal,
		m.networkRTTMicroseconds,

		// New connection lifecycle metrics
		m.networkConnectionsTotal,
		m.networkConnectionsEstablished,
		m.networkConnectionsClosed,

		// Throughput gauges
		m.networkThroughputBytesSent,
		m.networkThroughputBytesReceived,

		// Retransmission rate
		m.networkRetransmissionRate,

		// RTT statistics
		m.networkRTTAvgMs,
		m.networkRTTMinMs,
		m.networkRTTMaxMs,

		// Detailed Scheduler
		m.schedContextSwitchesTotal,
		m.schedRunqueueLatencyP99Ms,
		m.schedRunqueueLatencyP95Ms,
		m.schedVoluntarySwitchesTotal,
		m.schedPreemptedSwitchesTotal,

		// Detailed Memory
		m.memoryPageFaultsTotal,
		m.memoryAllocFailuresTotal,
		m.memoryOOMKilledPID,
		m.memoryOOMKilledPagesFreed,

		// Detailed Thermal
		m.thermalCPUFrequencyMHz,
		m.thermalCPUThrottleCount,
		m.thermalZoneTemperatureCelsius,
		m.thermalZoneTripCount,

		// Internal Statistics
		m.commonProbeEventsTotal,
		m.commonProbeEventsDropped,
		m.commonProbeEventsFiltered,
		m.commonProbeBytesSubmitted,
		m.commonProbeErrors,
		m.safetyBreakerTriggered,
	}
}
