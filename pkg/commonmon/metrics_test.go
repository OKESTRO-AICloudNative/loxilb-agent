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
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestNewCommonProbeMetrics tests metrics creation
func TestNewCommonProbeMetrics(t *testing.T) {
	metrics, err := NewCommonProbeMetrics("test_namespace", "test-instance")
	require.NoError(t, err)
	require.NotNil(t, metrics)

	assert.Equal(t, "test_namespace", metrics.namespace)

	// Verify all metrics are initialized
	assert.NotNil(t, metrics.inferenceLatencyP99Ms)
	assert.NotNil(t, metrics.networkLatencyP99Ms)
	assert.NotNil(t, metrics.cpuThrottleEventsTotal)
	assert.NotNil(t, metrics.memoryOOMKillsTotal)
	assert.NotNil(t, metrics.safetyBreakerTriggered)
}

// TestNewCommonProbeMetricsDefaultNamespace tests default namespace
func TestNewCommonProbeMetricsDefaultNamespace(t *testing.T) {
	metrics, err := NewCommonProbeMetrics("", "")
	require.NoError(t, err)
	require.NotNil(t, metrics)

	assert.Equal(t, "loxilb_agent", metrics.namespace)
}

// TestMetricsCollectors tests collector retrieval
func TestMetricsCollectors(t *testing.T) {
	metrics, err := NewCommonProbeMetrics("test", "test-instance")
	require.NoError(t, err)

	collectors := metrics.Collectors()
	assert.NotNil(t, collectors)
	assert.Greater(t, len(collectors), 38) // Should have all metrics (39 total)

	// Verify no nil collectors
	for _, collector := range collectors {
		assert.NotNil(t, collector)
	}
}

// TestMetricsLabels tests that metrics have correct labels
func TestMetricsLabels(t *testing.T) {
	metrics, err := NewCommonProbeMetrics("test", "test-instance")
	require.NoError(t, err)

	// Test network latency metric labels (4 labels: instance, pid, sport, dport
	// per pkg/commonmon/metrics.go networkLatencyP99Ms declaration; production
	// call site metrics.go:650 uses m.instanceID as the first arg)
	metrics.networkLatencyP99Ms.WithLabelValues("test-instance", "1234", "8080", "80").Set(5.0)

	// Test CPU throttle metric labels
	metrics.cpuThrottleEventsTotal.WithLabelValues("0").Inc()

	// Test OOM kill metric (no labels)
	metrics.memoryOOMKillsTotal.WithLabelValues().Inc()

	// Test inference latency metric labels
	metrics.inferenceLatencyP99Ms.WithLabelValues("1234", "test_process").Set(10.0)
}
