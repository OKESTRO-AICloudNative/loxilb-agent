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

		ErrorsTotal: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Namespace: namespace,
				Name:      "errors_total",
				Help:      "Total number of errors",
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

// VLLMMetrics extends CommonMetrics with vLLM-specific metrics
type VLLMMetrics struct {
	*CommonMetrics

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

// AllCollectors returns all collectors (common + vLLM-specific)
func (m *VLLMMetrics) AllCollectors() []prometheus.Collector {
	all := m.CommonMetrics.Collectors()
	return append(all, m.VLLMCollectors()...)
}
