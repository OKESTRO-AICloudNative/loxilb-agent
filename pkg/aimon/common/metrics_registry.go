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
	"github.com/prometheus/client_golang/prometheus"
)

// CommonMetrics defines metrics common to all AI frameworks
type CommonMetrics struct {
	// Framework info
	FrameworkInfo *prometheus.GaugeVec

	// Request metrics
	RequestsTotal   *prometheus.CounterVec
	RequestsActive  *prometheus.GaugeVec
	RequestDuration *prometheus.HistogramVec

	// Batch metrics
	BatchSize     *prometheus.GaugeVec
	BatchDuration *prometheus.HistogramVec

	// Inference metrics
	InferenceDuration *prometheus.HistogramVec
	InferenceTokens   *prometheus.CounterVec

	// Memory metrics
	MemoryAllocated *prometheus.GaugeVec
	MemoryFreed     *prometheus.CounterVec

	// Error metrics
	ErrorsTotal *prometheus.CounterVec
}

// NewCommonMetrics creates metrics with the given namespace (framework name)
func NewCommonMetrics(namespace string) *CommonMetrics {
	labels := []string{"instance", "device_id"}

	return &CommonMetrics{
		FrameworkInfo: prometheus.NewGaugeVec(
			prometheus.GaugeOpts{
				Namespace: namespace,
				Name:      "info",
				Help:      "Framework information",
			},
			[]string{"version", "instance", "cluster"},
		),

		RequestsTotal: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Namespace: namespace,
				Name:      "requests_total",
				Help:      "Total number of requests processed",
			},
			append(labels, "status"),
		),

		RequestsActive: prometheus.NewGaugeVec(
			prometheus.GaugeOpts{
				Namespace: namespace,
				Name:      "requests_active",
				Help:      "Number of currently active requests",
			},
			labels,
		),

		RequestDuration: prometheus.NewHistogramVec(
			prometheus.HistogramOpts{
				Namespace: namespace,
				Name:      "request_duration_seconds",
				Help:      "Request duration in seconds",
				Buckets:   prometheus.ExponentialBuckets(0.001, 2, 15), // 1ms to ~30s
			},
			append(labels, "phase"),
		),

		BatchSize: prometheus.NewGaugeVec(
			prometheus.GaugeOpts{
				Namespace: namespace,
				Name:      "batch_size",
				Help:      "Current batch size",
			},
			labels,
		),

		BatchDuration: prometheus.NewHistogramVec(
			prometheus.HistogramOpts{
				Namespace: namespace,
				Name:      "batch_duration_seconds",
				Help:      "Batch processing duration in seconds",
			},
			labels,
		),

		InferenceDuration: prometheus.NewHistogramVec(
			prometheus.HistogramOpts{
				Namespace: namespace,
				Name:      "inference_duration_seconds",
				Help:      "Inference duration in seconds",
				Buckets:   prometheus.ExponentialBuckets(0.0001, 2, 20), // 100us to ~100s
			},
			append(labels, "phase"),
		),

		InferenceTokens: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Namespace: namespace,
				Name:      "inference_tokens_total",
				Help:      "Total tokens processed",
			},
			append(labels, "phase"),
		),

		MemoryAllocated: prometheus.NewGaugeVec(
			prometheus.GaugeOpts{
				Namespace: namespace,
				Name:      "memory_allocated_bytes",
				Help:      "Currently allocated memory in bytes",
			},
			append(labels, "type"),
		),

		MemoryFreed: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Namespace: namespace,
				Name:      "memory_freed_bytes_total",
				Help:      "Total memory freed in bytes",
			},
			append(labels, "type"),
		),

		// F-06 fix: renamed from "errors_total" to "ai_framework_errors_total" to avoid
		// collision with the canonical {component}-labelled loxilb_agent_errors_total
		// registered by pkg/gpumon/self_metrics.go (Phase 6 PROD-04). The two have
		// different label shapes ({component} vs {instance, device_id, type}) and
		// different help strings, so Prometheus rejected the second registration.
		// This metric is the AI-framework-scoped rollup (vLLM today; PyTorch /
		// TensorFlow probes when added). The canonical agent-wide errors_total
		// keeps reporting subsystem-level errors via {component}.
		ErrorsTotal: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Namespace: namespace,
				Name:      "ai_framework_errors_total",
				Help:      "Total errors observed by AI framework probes, partitioned by instance, device, and error type.",
			},
			append(labels, "type"),
		),
	}
}

// Collectors returns all metrics as Prometheus collectors
func (m *CommonMetrics) Collectors() []prometheus.Collector {
	return []prometheus.Collector{
		m.FrameworkInfo,
		m.RequestsTotal,
		m.RequestsActive,
		m.RequestDuration,
		m.BatchSize,
		m.BatchDuration,
		m.InferenceDuration,
		m.InferenceTokens,
		m.MemoryAllocated,
		m.MemoryFreed,
		m.ErrorsTotal,
	}
}

// Register registers all metrics with the given registerer
func (m *CommonMetrics) Register(reg prometheus.Registerer) error {
	for _, c := range m.Collectors() {
		if err := reg.Register(c); err != nil {
			return err
		}
	}
	return nil
}

// MustRegister registers all metrics, panicking on error
func (m *CommonMetrics) MustRegister() {
	for _, c := range m.Collectors() {
		prometheus.MustRegister(c)
	}
}

// CrossLayerMetrics exposes per-request CUDA and network statistics
// as Prometheus histograms for cross-layer correlation dashboards.
type CrossLayerMetrics struct {
	// Per-phase CUDA memory allocation histograms
	PrefillCUDAAllocBytes *prometheus.HistogramVec
	DecodeCUDAAllocBytes  *prometheus.HistogramVec

	// Per-phase CUDA kernel launch count histogram
	PrefillCUDAKernels *prometheus.HistogramVec

	// Per-request network I/O histograms
	RequestNetBytesReceived *prometheus.HistogramVec
	RequestNetBytesSent     *prometheus.HistogramVec

	// CUDA attribution tracking counters
	CUDAAttributionHits   *prometheus.CounterVec
	CUDAAttributionMisses *prometheus.CounterVec
}

// NewCrossLayerMetrics creates cross-layer correlation metrics with
// namespace loxilb_vllm. Memory buckets are powers of 2 from 1MB to 64GB;
// kernel count buckets are 1..1024 logarithmic (base 2).
func NewCrossLayerMetrics() *CrossLayerMetrics {
	const namespace = "loxilb_vllm"

	histLabels := []string{"instance", "device_id"}
	counterLabels := []string{"instance"}

	// Powers of 2 from 1MB (2^20) to 64GB (2^36): 17 buckets
	memoryBuckets := prometheus.ExponentialBuckets(1<<20, 2, 17)

	// Logarithmic buckets from 1 to 1024 (base 2, 11 buckets)
	kernelCountBuckets := prometheus.ExponentialBuckets(1, 2, 11)

	// Network I/O buckets: powers of 2 from 1KB to 1GB (21 buckets)
	netBuckets := prometheus.ExponentialBuckets(1<<10, 2, 21)

	return &CrossLayerMetrics{
		PrefillCUDAAllocBytes: prometheus.NewHistogramVec(
			prometheus.HistogramOpts{
				Namespace: namespace,
				Name:      "prefill_cuda_alloc_bytes",
				Help:      "CUDA memory allocated during prefill phase per request",
				Buckets:   memoryBuckets,
			},
			histLabels,
		),

		DecodeCUDAAllocBytes: prometheus.NewHistogramVec(
			prometheus.HistogramOpts{
				Namespace: namespace,
				Name:      "decode_cuda_alloc_bytes",
				Help:      "CUDA memory allocated during decode phase per request",
				Buckets:   memoryBuckets,
			},
			histLabels,
		),

		PrefillCUDAKernels: prometheus.NewHistogramVec(
			prometheus.HistogramOpts{
				Namespace: namespace,
				Name:      "prefill_cuda_kernels",
				Help:      "Number of CUDA kernel launches during prefill phase per request",
				Buckets:   kernelCountBuckets,
			},
			histLabels,
		),

		RequestNetBytesReceived: prometheus.NewHistogramVec(
			prometheus.HistogramOpts{
				Namespace: namespace,
				Name:      "request_net_bytes_received",
				Help:      "Network bytes received per inference request",
				Buckets:   netBuckets,
			},
			histLabels,
		),

		RequestNetBytesSent: prometheus.NewHistogramVec(
			prometheus.HistogramOpts{
				Namespace: namespace,
				Name:      "request_net_bytes_sent",
				Help:      "Network bytes sent per inference request",
				Buckets:   netBuckets,
			},
			histLabels,
		),

		CUDAAttributionHits: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Namespace: namespace,
				Name:      "cuda_attribution_hits_total",
				Help:      "Successful CUDA-to-request attributions",
			},
			counterLabels,
		),

		CUDAAttributionMisses: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Namespace: namespace,
				Name:      "cuda_attribution_misses_total",
				Help:      "Failed CUDA-to-request attributions (no matching request found)",
			},
			counterLabels,
		),
	}
}

// Collectors returns all cross-layer metrics as Prometheus collectors.
func (m *CrossLayerMetrics) Collectors() []prometheus.Collector {
	return []prometheus.Collector{
		m.PrefillCUDAAllocBytes,
		m.DecodeCUDAAllocBytes,
		m.PrefillCUDAKernels,
		m.RequestNetBytesReceived,
		m.RequestNetBytesSent,
		m.CUDAAttributionHits,
		m.CUDAAttributionMisses,
	}
}

// VLLMMetrics extends CommonMetrics with vLLM-specific metrics
type VLLMMetrics struct {
	*CommonMetrics

	// Cross-layer correlation metrics (CUDA + network per request)
	CrossLayer *CrossLayerMetrics

	// Schedule metrics
	ScheduleDuration    *prometheus.HistogramVec
	ScheduleBatchSize   *prometheus.GaugeVec
	ScheduleTokens      *prometheus.GaugeVec
	ScheduleRunning     *prometheus.GaugeVec
	ScheduleWaiting     *prometheus.GaugeVec
	SchedulePreemptions *prometheus.CounterVec

	// Prefill metrics
	PrefillDuration *prometheus.HistogramVec
	PrefillTokens   *prometheus.CounterVec
	PrefillRequests *prometheus.CounterVec

	// Decode metrics
	DecodeDuration     *prometheus.HistogramVec
	DecodeIterations   *prometheus.CounterVec
	DecodeTokensPerSec *prometheus.GaugeVec

	// Forward metrics
	ForwardDuration  *prometheus.HistogramVec
	ForwardBatchSize *prometheus.GaugeVec

	// Sample metrics
	SampleDuration *prometheus.HistogramVec
	SampleTokens   *prometheus.CounterVec

	// KV Cache metrics
	KVCacheBlocks   *prometheus.GaugeVec
	KVCacheBytes    *prometheus.GaugeVec
	KVCacheHitRatio *prometheus.GaugeVec
}

// NewVLLMMetrics creates vLLM-specific metrics
func NewVLLMMetrics() *VLLMMetrics {
	labels := []string{"instance", "device_id"}

	return &VLLMMetrics{
		CommonMetrics: NewCommonMetrics("loxilb_agent"),
		CrossLayer:    NewCrossLayerMetrics(),

		ScheduleDuration: prometheus.NewHistogramVec(
			prometheus.HistogramOpts{
				Namespace: "loxilb_agent",
				Name:      "schedule_duration_seconds",
				Help:      "Scheduling duration in seconds",
				Buckets:   prometheus.ExponentialBuckets(0.00001, 2, 15), // 10us to ~300ms
			},
			labels,
		),

		ScheduleBatchSize: prometheus.NewGaugeVec(
			prometheus.GaugeOpts{
				Namespace: "loxilb_agent",
				Name:      "schedule_batch_size",
				Help:      "Scheduled batch size",
			},
			labels,
		),

		ScheduleTokens: prometheus.NewGaugeVec(
			prometheus.GaugeOpts{
				Namespace: "loxilb_agent",
				Name:      "schedule_tokens",
				Help:      "Scheduled tokens by type",
			},
			append(labels, "type"),
		),

		ScheduleRunning: prometheus.NewGaugeVec(
			prometheus.GaugeOpts{
				Namespace: "loxilb_agent",
				Name:      "schedule_running_requests",
				Help:      "Number of running requests at schedule start",
			},
			labels,
		),

		ScheduleWaiting: prometheus.NewGaugeVec(
			prometheus.GaugeOpts{
				Namespace: "loxilb_agent",
				Name:      "schedule_waiting_requests",
				Help:      "Number of waiting requests at schedule start",
			},
			labels,
		),

		SchedulePreemptions: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Namespace: "loxilb_agent",
				Name:      "schedule_preemptions_total",
				Help:      "Total number of request preemptions",
			},
			labels,
		),

		PrefillDuration: prometheus.NewHistogramVec(
			prometheus.HistogramOpts{
				Namespace: "loxilb_agent",
				Name:      "prefill_duration_seconds",
				Help:      "Prefill duration in seconds",
				// Extended buckets: 0.001s to 32.768s (covers slow/CPU fallback scenarios)
				Buckets: prometheus.ExponentialBuckets(0.001, 2, 16),
			},
			labels,
		),

		PrefillTokens: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Namespace: "loxilb_agent",
				Name:      "prefill_tokens_total",
				Help:      "Total prefill tokens processed",
			},
			labels,
		),

		PrefillRequests: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Namespace: "loxilb_agent",
				Name:      "prefill_requests_total",
				Help:      "Total prefill requests",
			},
			labels,
		),

		DecodeDuration: prometheus.NewHistogramVec(
			prometheus.HistogramOpts{
				Namespace: "loxilb_agent",
				Name:      "decode_duration_seconds",
				Help:      "Decode iteration duration in seconds",
				// Extended buckets: 0.0001s to 3.2768s (covers pathological cases)
				Buckets: prometheus.ExponentialBuckets(0.0001, 2, 16),
			},
			labels,
		),

		DecodeIterations: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Namespace: "loxilb_agent",
				Name:      "decode_iterations_total",
				Help:      "Total decode iterations",
			},
			labels,
		),

		DecodeTokensPerSec: prometheus.NewGaugeVec(
			prometheus.GaugeOpts{
				Namespace: "loxilb_agent",
				Name:      "decode_tokens_per_second",
				Help:      "Decode throughput in tokens per second",
			},
			labels,
		),

		ForwardDuration: prometheus.NewHistogramVec(
			prometheus.HistogramOpts{
				Namespace: "loxilb_agent",
				Name:      "forward_duration_seconds",
				Help:      "Forward pass duration in seconds",
				// Extended buckets: 0.0001s to 3.2768s
				Buckets: prometheus.ExponentialBuckets(0.0001, 2, 16),
			},
			labels,
		),

		ForwardBatchSize: prometheus.NewGaugeVec(
			prometheus.GaugeOpts{
				Namespace: "loxilb_agent",
				Name:      "forward_batch_size",
				Help:      "Forward pass batch size",
			},
			labels,
		),

		SampleDuration: prometheus.NewHistogramVec(
			prometheus.HistogramOpts{
				Namespace: "loxilb_agent",
				Name:      "sample_duration_seconds",
				Help:      "Sampling duration in seconds",
				Buckets:   prometheus.ExponentialBuckets(0.00001, 2, 15),
			},
			labels,
		),

		SampleTokens: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Namespace: "loxilb_agent",
				Name:      "sample_tokens_total",
				Help:      "Total tokens sampled",
			},
			labels,
		),

		KVCacheBlocks: prometheus.NewGaugeVec(
			prometheus.GaugeOpts{
				Namespace: "loxilb_agent",
				Name:      "kv_cache_blocks",
				Help:      "KV cache blocks by state",
			},
			append(labels, "state"),
		),

		KVCacheBytes: prometheus.NewGaugeVec(
			prometheus.GaugeOpts{
				Namespace: "loxilb_agent",
				Name:      "kv_cache_bytes",
				Help:      "KV cache memory usage in bytes",
			},
			labels,
		),

		KVCacheHitRatio: prometheus.NewGaugeVec(
			prometheus.GaugeOpts{
				Namespace: "loxilb_agent",
				Name:      "kv_cache_hit_ratio",
				Help:      "KV cache hit ratio",
			},
			labels,
		),
	}
}

// VLLMCollectors returns all vLLM-specific collectors
func (m *VLLMMetrics) VLLMCollectors() []prometheus.Collector {
	return []prometheus.Collector{
		m.ScheduleDuration,
		m.ScheduleBatchSize,
		m.ScheduleTokens,
		m.ScheduleRunning,
		m.ScheduleWaiting,
		m.SchedulePreemptions,
		m.PrefillDuration,
		m.PrefillTokens,
		m.PrefillRequests,
		m.DecodeDuration,
		m.DecodeIterations,
		m.DecodeTokensPerSec,
		m.ForwardDuration,
		m.ForwardBatchSize,
		m.SampleDuration,
		m.SampleTokens,
		m.KVCacheBlocks,
		m.KVCacheBytes,
		m.KVCacheHitRatio,
	}
}

// AllCollectors returns all collectors (common + vLLM-specific + cross-layer)
func (m *VLLMMetrics) AllCollectors() []prometheus.Collector {
	all := m.CommonMetrics.Collectors()
	all = append(all, m.VLLMCollectors()...)
	if m.CrossLayer != nil {
		all = append(all, m.CrossLayer.Collectors()...)
	}
	return all
}

// AgentSelfMetrics exposes the monitor's own operational state as Prometheus
// metrics so operators can distinguish 'vLLM idle' from 'agent broken'.
type AgentSelfMetrics struct {
	EventsReceivedTotal    *prometheus.CounterVec
	EventsDroppedTotal     *prometheus.CounterVec
	ParseErrorsTotal       *prometheus.CounterVec
	RingbufReconnectsTotal *prometheus.CounterVec
	RingbufBPFDropsTotal   *prometheus.CounterVec
	ActivePIDs             *prometheus.GaugeVec
	ActiveRequests         *prometheus.GaugeVec
	UprobeAttachErrors     *prometheus.CounterVec
	CorrelatorEvictions    *prometheus.CounterVec
	LastEventTimestamp     *prometheus.GaugeVec
}

// NewAgentSelfMetrics creates agent self-health metrics with namespace
// loxilb_agent and subsystem monitor.
func NewAgentSelfMetrics() *AgentSelfMetrics {
	const namespace = "loxilb_agent"
	const subsystem = "monitor"

	return &AgentSelfMetrics{
		EventsReceivedTotal: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Namespace: namespace,
				Subsystem: subsystem,
				Name:      "events_received_total",
				Help:      "Total events successfully received from ring buffer",
			},
			[]string{"instance", "framework"},
		),

		EventsDroppedTotal: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Namespace: namespace,
				Subsystem: subsystem,
				Name:      "events_dropped_total",
				Help:      "Total events dropped due to full channel",
			},
			[]string{"instance", "framework"},
		),

		ParseErrorsTotal: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Namespace: namespace,
				Subsystem: subsystem,
				Name:      "parse_errors_total",
				Help:      "Total event parse errors",
			},
			[]string{"instance", "framework"},
		),

		RingbufReconnectsTotal: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Namespace: namespace,
				Subsystem: subsystem,
				Name:      "ringbuf_reconnects_total",
				Help:      "Total ring buffer reader reconnect attempts",
			},
			[]string{"instance"},
		),

		RingbufBPFDropsTotal: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Namespace: namespace,
				Subsystem: subsystem,
				Name:      "ringbuf_bpf_drops_total",
				Help:      "Total events dropped by BPF ring buffer",
			},
			[]string{"instance", "framework"},
		),

		ActivePIDs: prometheus.NewGaugeVec(
			prometheus.GaugeOpts{
				Namespace: namespace,
				Subsystem: subsystem,
				Name:      "active_pids",
				Help:      "Number of currently monitored process IDs",
			},
			[]string{"instance", "framework"},
		),

		ActiveRequests: prometheus.NewGaugeVec(
			prometheus.GaugeOpts{
				Namespace: namespace,
				Subsystem: subsystem,
				Name:      "active_requests",
				Help:      "Number of active in-flight requests",
			},
			[]string{"instance", "framework"},
		),

		UprobeAttachErrors: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Namespace: namespace,
				Subsystem: subsystem,
				Name:      "uprobe_attach_errors_total",
				Help:      "Total uprobe attachment failures per symbol",
			},
			[]string{"instance", "symbol"},
		),

		CorrelatorEvictions: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Namespace: namespace,
				Subsystem: subsystem,
				Name:      "correlator_evictions_total",
				Help:      "Total correlator request evictions due to timeout",
			},
			[]string{"instance", "framework"},
		),

		LastEventTimestamp: prometheus.NewGaugeVec(
			prometheus.GaugeOpts{
				Namespace: namespace,
				Subsystem: subsystem,
				Name:      "last_event_timestamp_ns",
				Help:      "Unix timestamp in nanoseconds of the last received event",
			},
			[]string{"instance", "framework"},
		),
	}
}

// Collectors returns all agent self-health metrics as Prometheus collectors.
func (m *AgentSelfMetrics) Collectors() []prometheus.Collector {
	return []prometheus.Collector{
		m.EventsReceivedTotal,
		m.EventsDroppedTotal,
		m.ParseErrorsTotal,
		m.RingbufReconnectsTotal,
		m.RingbufBPFDropsTotal,
		m.ActivePIDs,
		m.ActiveRequests,
		m.UprobeAttachErrors,
		m.CorrelatorEvictions,
		m.LastEventTimestamp,
	}
}
