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

func TestNewCrossLayerMetrics(t *testing.T) {
	m := NewCrossLayerMetrics()
	if m == nil {
		t.Fatal("NewCrossLayerMetrics returned nil")
	}

	// Verify all fields are non-nil
	fields := map[string]any{
		"PrefillCUDAAllocBytes":   m.PrefillCUDAAllocBytes,
		"DecodeCUDAAllocBytes":    m.DecodeCUDAAllocBytes,
		"PrefillCUDAKernels":      m.PrefillCUDAKernels,
		"RequestNetBytesReceived": m.RequestNetBytesReceived,
		"RequestNetBytesSent":     m.RequestNetBytesSent,
		"CUDAAttributionHits":     m.CUDAAttributionHits,
		"CUDAAttributionMisses":   m.CUDAAttributionMisses,
	}
	for name, field := range fields {
		if field == nil {
			t.Errorf("%s is nil", name)
		}
	}

	// Verify collectors count matches field count
	collectors := m.Collectors()
	if len(collectors) != 7 {
		t.Errorf("expected 7 collectors, got %d", len(collectors))
	}

	// Verify all collectors can be registered without conflict
	reg := prometheus.NewRegistry()
	for _, c := range collectors {
		if err := reg.Register(c); err != nil {
			t.Errorf("failed to register collector: %v", err)
		}
	}

	// Verify histogram observations work with expected labels
	m.PrefillCUDAAllocBytes.WithLabelValues("inst1", "gpu0").Observe(1 << 20) // 1MB
	m.DecodeCUDAAllocBytes.WithLabelValues("inst1", "gpu0").Observe(1 << 30)  // 1GB
	m.PrefillCUDAKernels.WithLabelValues("inst1", "gpu0").Observe(42)
	m.RequestNetBytesReceived.WithLabelValues("inst1", "gpu0").Observe(4096)
	m.RequestNetBytesSent.WithLabelValues("inst1", "gpu0").Observe(65536)

	// Verify counter observations work with expected labels
	m.CUDAAttributionHits.WithLabelValues("inst1").Inc()
	m.CUDAAttributionMisses.WithLabelValues("inst1").Inc()

	// Gather and verify namespace
	mfs, err := reg.Gather()
	if err != nil {
		t.Fatalf("failed to gather metrics: %v", err)
	}

	expectedNames := map[string]bool{
		"loxilb_vllm_prefill_cuda_alloc_bytes":       false,
		"loxilb_vllm_decode_cuda_alloc_bytes":        false,
		"loxilb_vllm_prefill_cuda_kernels":           false,
		"loxilb_vllm_request_net_bytes_received":     false,
		"loxilb_vllm_request_net_bytes_sent":         false,
		"loxilb_vllm_cuda_attribution_hits_total":    false,
		"loxilb_vllm_cuda_attribution_misses_total":  false,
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

func TestNewCrossLayerMetrics_MemoryBuckets(t *testing.T) {
	m := NewCrossLayerMetrics()

	// Register to a fresh registry
	reg := prometheus.NewRegistry()
	if err := reg.Register(m.PrefillCUDAAllocBytes); err != nil {
		t.Fatal(err)
	}

	// Observe a value to produce metric output
	m.PrefillCUDAAllocBytes.WithLabelValues("test", "0").Observe(float64(1 << 25)) // 32MB

	mfs, err := reg.Gather()
	if err != nil {
		t.Fatal(err)
	}

	if len(mfs) == 0 {
		t.Fatal("no metrics gathered")
	}

	// Find histogram and verify bucket boundaries
	for _, mf := range mfs {
		if mf.GetName() != "loxilb_vllm_prefill_cuda_alloc_bytes" {
			continue
		}
		for _, metric := range mf.GetMetric() {
			hist := metric.GetHistogram()
			buckets := hist.GetBucket()
			if len(buckets) != 17 {
				t.Errorf("expected 17 memory buckets (1MB..64GB), got %d", len(buckets))
			}
			// First bucket should be 1MB
			if buckets[0].GetUpperBound() != float64(1<<20) {
				t.Errorf("first bucket should be 1MB (%d), got %f", 1<<20, buckets[0].GetUpperBound())
			}
			// Last bucket should be 64GB
			if buckets[len(buckets)-1].GetUpperBound() != float64(1<<36) {
				t.Errorf("last bucket should be 64GB (%d), got %f", 1<<36, buckets[len(buckets)-1].GetUpperBound())
			}
		}
	}
}

func TestNewCrossLayerMetrics_KernelCountBuckets(t *testing.T) {
	m := NewCrossLayerMetrics()

	reg := prometheus.NewRegistry()
	if err := reg.Register(m.PrefillCUDAKernels); err != nil {
		t.Fatal(err)
	}

	m.PrefillCUDAKernels.WithLabelValues("test", "0").Observe(100)

	mfs, err := reg.Gather()
	if err != nil {
		t.Fatal(err)
	}

	for _, mf := range mfs {
		if mf.GetName() != "loxilb_vllm_prefill_cuda_kernels" {
			continue
		}
		for _, metric := range mf.GetMetric() {
			hist := metric.GetHistogram()
			buckets := hist.GetBucket()
			if len(buckets) != 11 {
				t.Errorf("expected 11 kernel count buckets (1..1024), got %d", len(buckets))
			}
			// First bucket: 1
			if buckets[0].GetUpperBound() != 1.0 {
				t.Errorf("first kernel bucket should be 1, got %f", buckets[0].GetUpperBound())
			}
			// Last bucket: 1024
			if buckets[len(buckets)-1].GetUpperBound() != 1024.0 {
				t.Errorf("last kernel bucket should be 1024, got %f", buckets[len(buckets)-1].GetUpperBound())
			}
		}
	}
}

func TestVLLMMetrics_AllCollectors_IncludesCrossLayer(t *testing.T) {
	m := NewVLLMMetrics()

	// CrossLayer should be initialized
	if m.CrossLayer == nil {
		t.Fatal("CrossLayer is nil in NewVLLMMetrics")
	}

	all := m.AllCollectors()

	// AllCollectors should include common + vllm + cross-layer collectors
	commonCount := len(m.CommonMetrics.Collectors())
	vllmCount := len(m.VLLMCollectors())
	crossLayerCount := len(m.CrossLayer.Collectors())
	expectedTotal := commonCount + vllmCount + crossLayerCount

	if len(all) != expectedTotal {
		t.Errorf("AllCollectors returned %d, expected %d (common=%d + vllm=%d + crossLayer=%d)",
			len(all), expectedTotal, commonCount, vllmCount, crossLayerCount)
	}
}

func TestVLLMMetrics_AllCollectors_NilGuardCrossLayer(t *testing.T) {
	m := NewVLLMMetrics()
	m.CrossLayer = nil // Simulate uninitialized cross-layer

	// Should not panic
	all := m.AllCollectors()

	// Should only have common + vllm collectors
	commonCount := len(m.CommonMetrics.Collectors())
	vllmCount := len(m.VLLMCollectors())
	expectedTotal := commonCount + vllmCount

	if len(all) != expectedTotal {
		t.Errorf("AllCollectors with nil CrossLayer returned %d, expected %d",
			len(all), expectedTotal)
	}
}
