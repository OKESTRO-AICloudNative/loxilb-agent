//go:build linux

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

// Plan 9.1-07 iter#5 — export coverage uplift for
// pkg/gpumon/health_score.go::CalculateHealthScoreWithConfig.
//
// CalculateHealthScoreWithConfig (line 397-401) is a thin wrapper that
// delegates to CalculateHealthScoreFromMetrics, ignoring the custom config
// passed in. The function exists as a forward-compat API surface; the
// passing of a HealthScoreConfig value must not alter the result. The tests
// pin that contract: identical inputs MUST produce identical Overall and
// Recommendation regardless of the config (custom weights are documented as
// "not yet implemented; falls back to default").
//
// We also exercise the DefaultHealthWeights helper to ensure the production
// weights table is byte-identical to the documented values.

package gpumon

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDefaultHealthWeights_ProductionValues pins each weight to its
// canonical value. Sum must equal exactly 1.00 (documented invariant).
func TestDefaultHealthWeights_ProductionValues(t *testing.T) {
	w := DefaultHealthWeights()
	assert.InDelta(t, 0.25, w.Temperature, 1e-9)
	assert.InDelta(t, 0.30, w.Memory, 1e-9)
	assert.InDelta(t, 0.20, w.Utilization, 1e-9)
	assert.InDelta(t, 0.15, w.Throttling, 1e-9)
	assert.InDelta(t, 0.10, w.Errors, 1e-9)

	sum := w.Temperature + w.Memory + w.Utilization + w.Throttling + w.Errors
	assert.InDelta(t, 1.0, sum, 1e-9,
		"weights MUST sum to exactly 1.0 (renormalization invariant)")
}

// TestCalculateHealthScoreWithConfig_NilInput — nil deviceStats → 0.0 +
// DO_NOT_ROUTE (via the inner CalculateHealthScoreFromMetrics nil guard).
func TestCalculateHealthScoreWithConfig_NilInput(t *testing.T) {
	cfg := HealthScoreConfig{
		Weights: DefaultHealthWeights(),
	}
	hs := CalculateHealthScoreWithConfig(nil, nil, cfg)
	require.NotNil(t, hs)
	assert.Equal(t, 0.0, hs.Overall)
	assert.Equal(t, "DO_NOT_ROUTE", hs.Recommendation)
}

// TestCalculateHealthScoreWithConfig_DelegatesIdentically — the wrapper
// must produce a result byte-identical to CalculateHealthScoreFromMetrics
// for the same input, regardless of the config (the function currently
// ignores the config and falls back to defaults; this test pins that
// contract so a future implementation cannot silently change behavior).
func TestCalculateHealthScoreWithConfig_DelegatesIdentically(t *testing.T) {
	stats := &GPUMetrics{
		Temperature:    70,
		GPUUtilization: 50,
		MemoryUsed:     12 << 30,
		MemoryTotal:    24 << 30,
		ECCErrors:      3,
		ClockSM:        1500,
		ClockMemory:    6000,
	}

	cases := []struct {
		name string
		cfg  HealthScoreConfig
	}{
		{
			name: "default_config",
			cfg:  HealthScoreConfig{Weights: DefaultHealthWeights()},
		},
		{
			name: "zero_value_config",
			cfg:  HealthScoreConfig{},
		},
		{
			name: "custom_weights_ignored_today",
			cfg: HealthScoreConfig{
				Weights: HealthWeights{
					Temperature: 0.5, Memory: 0.5, Utilization: 0.0,
					Throttling: 0.0, Errors: 0.0,
				},
			},
		},
	}

	expected := CalculateHealthScoreFromMetrics(stats, nil)
	require.NotNil(t, expected)

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := CalculateHealthScoreWithConfig(stats, nil, tc.cfg)
			require.NotNil(t, got)
			assert.InDelta(t, expected.Overall, got.Overall, 1e-12,
				"Overall must match the default-config result (contract: config currently ignored)")
			assert.Equal(t, expected.Recommendation, got.Recommendation,
				"Recommendation must match the default-config result")
			assert.InDelta(t, expected.Temperature, got.Temperature, 1e-12)
			assert.InDelta(t, expected.Memory, got.Memory, 1e-12)
			assert.InDelta(t, expected.GPU, got.GPU, 1e-12)
		})
	}
}

// TestCalculateHealthScoreWithConfig_AllStateBands — exercises the wrapper
// across each band of the temperature/memory/utilization curves to ensure
// the delegation path is reachable for every input regime.
func TestCalculateHealthScoreWithConfig_AllStateBands(t *testing.T) {
	cases := []struct {
		name        string
		stats       *GPUMetrics
		minOverall  float64
		maxOverall  float64
	}{
		{
			name: "idle_healthy",
			stats: &GPUMetrics{
				Temperature: 40, GPUUtilization: 5,
				MemoryUsed: 1 << 30, MemoryTotal: 24 << 30,
				ECCErrors: 0,
			},
			minOverall: 0.5, maxOverall: 1.0,
		},
		{
			name: "memory_pressure",
			stats: &GPUMetrics{
				Temperature: 60, GPUUtilization: 0,
				MemoryUsed: 23 << 30, MemoryTotal: 24 << 30,
			},
			minOverall: 0.4, maxOverall: 0.7,
		},
		{
			name: "thermal_extreme",
			stats: &GPUMetrics{
				Temperature: 100, GPUUtilization: 95,
				MemoryUsed: 23 << 30, MemoryTotal: 24 << 30,
				ECCErrors: 500,
			},
			minOverall: 0.0, maxOverall: 0.3,
		},
	}

	cfg := HealthScoreConfig{Weights: DefaultHealthWeights()}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := CalculateHealthScoreWithConfig(tc.stats, nil, cfg)
			require.NotNil(t, got)
			assert.GreaterOrEqual(t, got.Overall, tc.minOverall,
				"Overall %f < min %f", got.Overall, tc.minOverall)
			assert.LessOrEqual(t, got.Overall, tc.maxOverall,
				"Overall %f > max %f", got.Overall, tc.maxOverall)
		})
	}
}
