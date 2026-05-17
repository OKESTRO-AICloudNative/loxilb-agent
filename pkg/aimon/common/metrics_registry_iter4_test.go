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

// Plan 09.1-07 iter#4 (Wave 3 coverage closure):
// extend pkg/aimon/common coverage by exercising metrics_registry.go's
// Collectors / Register / MustRegister / VLLMCollectors / AllCollectors —
// all 0% in iter#3. Each test uses prometheus.NewRegistry() for isolation
// per the 9.1-05 Pitfall 4 pattern (do NOT use prometheus.DefaultRegisterer
// across tests; double-register panics).

package common

import (
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCommonMetricsCollectorsReturns11 verifies the Collectors() getter at
// metrics_registry.go:166-180 returns all 11 metric fields. Pin for any
// future refactor that drops or adds a metric without updating the slice.
func TestCommonMetricsCollectorsReturns11(t *testing.T) {
	m := NewCommonMetrics("test_iter4_common_collectors")
	require.NotNil(t, m)

	collectors := m.Collectors()
	assert.Len(t, collectors, 11,
		"CommonMetrics.Collectors() must return exactly 11 metrics (frameworkInfo + 4 request + 2 batch + 2 inference + 2 memory + errors)")
	for i, c := range collectors {
		assert.NotNil(t, c, "collector %d must be non-nil", i)
	}
}

// TestCommonMetricsRegisterSuccess verifies the Register() loop at
// metrics_registry.go:183-190 — every collector registers cleanly against
// a fresh registry. Coverage pin for the loop body's success path.
func TestCommonMetricsRegisterSuccess(t *testing.T) {
	m := NewCommonMetrics("test_iter4_common_register")
	reg := prometheus.NewRegistry()

	err := m.Register(reg)
	assert.NoError(t, err, "Register() against fresh registry must succeed")

	// Exercise a label combination so Gather has something to return
	// (prometheus.Vec types yield no metric families until WithLabelValues
	// has been called at least once per child).
	m.RequestsTotal.WithLabelValues("inst", "0", "success").Inc()
	mfs, err := reg.Gather()
	require.NoError(t, err)
	assert.NotEmpty(t, mfs, "gather must return at least the registered metrics after WithLabelValues")
}

// TestCommonMetricsRegisterDuplicateFails covers the early-return at
// metrics_registry.go:185-187 — a Register call against a registry that
// already has the same metric must surface the AlreadyRegisteredError.
// This is the safety contract for the loop.
func TestCommonMetricsRegisterDuplicateFails(t *testing.T) {
	m := NewCommonMetrics("test_iter4_common_register_dup")
	reg := prometheus.NewRegistry()

	require.NoError(t, m.Register(reg), "first Register must succeed")
	err := m.Register(reg)
	require.Error(t, err, "second Register against same registry must fail")
}

// TestCommonMetricsMustRegister verifies the MustRegister loop at
// metrics_registry.go:193-197. The function panics on failure — we use
// recover() to assert NO panic on first registration. NB: MustRegister
// registers against the package-global prometheus.DefaultRegisterer, so we
// use a unique namespace to avoid collisions with any other test.
func TestCommonMetricsMustRegisterFirstTime(t *testing.T) {
	m := NewCommonMetrics("test_iter4_common_must_register_first")

	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("first MustRegister must not panic, got: %v", r)
		}
	}()

	m.MustRegister()
}

// TestVLLMMetricsCollectorsReturns19 verifies the VLLMCollectors() getter
// at metrics_registry.go:424-446 returns all 19 vLLM-specific metrics.
func TestVLLMMetricsCollectorsReturns19(t *testing.T) {
	m := NewVLLMMetrics()
	require.NotNil(t, m)
	require.NotNil(t, m.CommonMetrics, "VLLMMetrics must embed CommonMetrics")

	vllmOnly := m.VLLMCollectors()
	assert.Len(t, vllmOnly, 19,
		"VLLMCollectors() must return exactly 19 vLLM-specific metrics")
	for i, c := range vllmOnly {
		assert.NotNil(t, c, "vLLM collector %d must be non-nil", i)
	}
}

// TestVLLMMetricsAllCollectorsReturnsCommonPlusVLLM verifies the
// AllCollectors() join at metrics_registry.go:449-453. Sum must equal
// 11 (common) + 19 (vLLM) = 30.
func TestVLLMMetricsAllCollectorsReturnsCommonPlusVLLM(t *testing.T) {
	m := NewVLLMMetrics()
	all := m.AllCollectors()
	assert.Len(t, all, 30,
		"AllCollectors() must equal CommonMetrics.Collectors() (11) + VLLMCollectors() (19)")
	for i, c := range all {
		assert.NotNil(t, c, "all-collector %d must be non-nil", i)
	}
}

// TestVLLMMetricsAllCollectorsRegisterClean verifies AllCollectors() output
// registers cleanly against a fresh registry — useful as a smoke test that
// no two metrics share a name (which would cause Prometheus to reject the
// second one). The F-06 fix mentioned in metrics_registry.go:147 renamed
// ErrorsTotal to ai_framework_errors_total to avoid this collision.
func TestVLLMMetricsAllCollectorsRegisterClean(t *testing.T) {
	m := NewVLLMMetrics()
	reg := prometheus.NewRegistry()

	all := m.AllCollectors()
	for i, c := range all {
		err := reg.Register(c)
		require.NoError(t, err,
			"collector %d failed to register (likely name collision): %v", i, err)
	}
}

// TestNewVLLMMetricsAllFieldsNonNil pins the constructor invariant — every
// declared field on VLLMMetrics must be initialized to a non-nil collector.
// A future addition that forgets to wire a field would surface here.
func TestNewVLLMMetricsAllFieldsNonNil(t *testing.T) {
	m := NewVLLMMetrics()
	require.NotNil(t, m)

	fields := map[string]interface{}{
		"ScheduleDuration":    m.ScheduleDuration,
		"ScheduleBatchSize":   m.ScheduleBatchSize,
		"ScheduleTokens":      m.ScheduleTokens,
		"ScheduleRunning":     m.ScheduleRunning,
		"ScheduleWaiting":     m.ScheduleWaiting,
		"SchedulePreemptions": m.SchedulePreemptions,
		"PrefillDuration":     m.PrefillDuration,
		"PrefillTokens":       m.PrefillTokens,
		"PrefillRequests":     m.PrefillRequests,
		"DecodeDuration":      m.DecodeDuration,
		"DecodeIterations":    m.DecodeIterations,
		"DecodeTokensPerSec":  m.DecodeTokensPerSec,
		"ForwardDuration":     m.ForwardDuration,
		"ForwardBatchSize":    m.ForwardBatchSize,
		"SampleDuration":      m.SampleDuration,
		"SampleTokens":        m.SampleTokens,
		"KVCacheBlocks":       m.KVCacheBlocks,
		"KVCacheBytes":        m.KVCacheBytes,
		"KVCacheHitRatio":     m.KVCacheHitRatio,
	}
	for name, field := range fields {
		assert.NotNil(t, field, "VLLMMetrics.%s must be non-nil after NewVLLMMetrics()", name)
	}
}

// TestNewCommonMetricsAllFieldsNonNil pins the constructor invariant for
// CommonMetrics. Mirror of the VLLMMetrics test above.
func TestNewCommonMetricsAllFieldsNonNil(t *testing.T) {
	m := NewCommonMetrics("test_iter4_common_fields")
	require.NotNil(t, m)

	fields := map[string]interface{}{
		"FrameworkInfo":     m.FrameworkInfo,
		"RequestsTotal":     m.RequestsTotal,
		"RequestsActive":    m.RequestsActive,
		"RequestDuration":   m.RequestDuration,
		"BatchSize":         m.BatchSize,
		"BatchDuration":     m.BatchDuration,
		"InferenceDuration": m.InferenceDuration,
		"InferenceTokens":   m.InferenceTokens,
		"MemoryAllocated":   m.MemoryAllocated,
		"MemoryFreed":       m.MemoryFreed,
		"ErrorsTotal":       m.ErrorsTotal,
	}
	for name, field := range fields {
		assert.NotNil(t, field, "CommonMetrics.%s must be non-nil after NewCommonMetrics()", name)
	}
}

// TestVLLMMetricsExerciseLabels verifies every vLLM-specific metric accepts
// the documented label combinations without panicking. Catches future
// refactors that change a metric's label tuple without updating callers.
func TestVLLMMetricsExerciseLabels(t *testing.T) {
	m := NewVLLMMetrics()
	const instance, deviceID = "test-inst", "0"

	// Schedule
	m.ScheduleDuration.WithLabelValues(instance, deviceID).Observe(0.001)
	m.ScheduleBatchSize.WithLabelValues(instance, deviceID).Set(8)
	m.ScheduleTokens.WithLabelValues(instance, deviceID, "prompt").Set(100)
	m.ScheduleRunning.WithLabelValues(instance, deviceID).Set(3)
	m.ScheduleWaiting.WithLabelValues(instance, deviceID).Set(7)
	m.SchedulePreemptions.WithLabelValues(instance, deviceID).Inc()

	// Prefill
	m.PrefillDuration.WithLabelValues(instance, deviceID).Observe(0.01)
	m.PrefillTokens.WithLabelValues(instance, deviceID).Inc()
	m.PrefillRequests.WithLabelValues(instance, deviceID).Inc()

	// Decode
	m.DecodeDuration.WithLabelValues(instance, deviceID).Observe(0.03)
	m.DecodeIterations.WithLabelValues(instance, deviceID).Inc()
	m.DecodeTokensPerSec.WithLabelValues(instance, deviceID).Set(500)

	// Forward
	m.ForwardDuration.WithLabelValues(instance, deviceID).Observe(0.05)
	m.ForwardBatchSize.WithLabelValues(instance, deviceID).Set(8)

	// Sample
	m.SampleDuration.WithLabelValues(instance, deviceID).Observe(0.001)
	m.SampleTokens.WithLabelValues(instance, deviceID).Inc()

	// KV Cache
	m.KVCacheBlocks.WithLabelValues(instance, deviceID, "allocated").Set(16)
	m.KVCacheBytes.WithLabelValues(instance, deviceID).Set(1024)
	m.KVCacheHitRatio.WithLabelValues(instance, deviceID).Set(0.85)
}

// TestCommonMetricsExerciseLabels verifies every common metric accepts its
// documented label combinations.
func TestCommonMetricsExerciseLabels(t *testing.T) {
	m := NewCommonMetrics("test_iter4_common_exercise")

	m.FrameworkInfo.WithLabelValues("v1.0", "test-inst", "test-cluster").Set(1)
	m.RequestsTotal.WithLabelValues("inst", "0", "success").Inc()
	m.RequestsActive.WithLabelValues("inst", "0").Set(3)
	m.RequestDuration.WithLabelValues("inst", "0", "decode").Observe(0.05)
	m.BatchSize.WithLabelValues("inst", "0").Set(8)
	m.BatchDuration.WithLabelValues("inst", "0").Observe(0.1)
	m.InferenceDuration.WithLabelValues("inst", "0", "decode").Observe(0.05)
	m.InferenceTokens.WithLabelValues("inst", "0", "decode").Inc()
	m.MemoryAllocated.WithLabelValues("inst", "0", "kv_cache").Set(1024)
	m.MemoryFreed.WithLabelValues("inst", "0", "kv_cache").Inc()
	m.ErrorsTotal.WithLabelValues("inst", "0", "parse").Inc()
}
