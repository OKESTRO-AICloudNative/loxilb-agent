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
 */

package gpumon

// Phase 7 PLUG-05 Plan A (D-04): the NVML monitor moved to
// pkg/drivers/nvidia/, but the SimpleHealthScoreConfig type and the
// CalculateHealthScore function stay HERE — pkg/gpumon/grpc.go and
// pkg/gpumon/prometheus.go call CalculateHealthScore on the TEST-00
// golden-fixture path, and D-04 forbids any behavior change to that
// contract. The code is preserved VERBATIM from the pre-move
// pkg/gpumon/nvml_linux.go (no logic edits) — only the file boundary
// changed. health_score.go's broader scoring refactor is Plan 07-07.

import (
	"time"

	"github.com/loxilb-io/loxilb-ebpf-agent/options"
)

// SimpleHealthScoreConfig holds configuration for simple health scoring (nvml-based).
// Defaults: temp 75/85 C, mem 0.85/0.95, util 0.90, ECC 10, weights sum to 1.0.
type SimpleHealthScoreConfig struct {
	TempWarning       int32
	TempCritical      int32
	MemoryWarning     float64
	MemoryCritical    float64
	UtilizationHigh   float64
	ECCErrorThreshold uint64
	WeightTemperature float64
	WeightMemory      float64
	WeightUtilization float64
	WeightThrottling  float64
	WeightErrors      float64
}

// DefaultHealthScoreConfig returns default health scoring configuration
func DefaultHealthScoreConfig() *SimpleHealthScoreConfig {
	return &SimpleHealthScoreConfig{
		TempWarning:       75,
		TempCritical:      85,
		MemoryWarning:     0.85,
		MemoryCritical:    0.95,
		UtilizationHigh:   0.90,
		ECCErrorThreshold: 10,
		WeightTemperature: 0.25,
		WeightMemory:      0.30,
		WeightUtilization: 0.20,
		WeightThrottling:  0.15,
		WeightErrors:      0.10,
	}
}

// CalculateHealthScore computes health score for a GPU device
func CalculateHealthScore(metrics *GPUMetrics, config *SimpleHealthScoreConfig) *HealthScore {
	if config == nil {
		config = DefaultHealthScoreConfig()
	}
	score := &HealthScore{LastUpdate: time.Now()}

	// Temperature: 1.0 cool, 0.0 critical, linear between warning and critical.
	if metrics.Temperature <= config.TempWarning {
		score.Temperature = 1.0
	} else if metrics.Temperature >= config.TempCritical {
		score.Temperature = 0.0
	} else {
		score.Temperature = float64(config.TempCritical-metrics.Temperature) /
			float64(config.TempCritical-config.TempWarning)
	}

	// Memory: 1.0 plenty free, 0.0 full.
	if metrics.MemoryTotal > 0 {
		usedRatio := float64(metrics.MemoryUsed) / float64(metrics.MemoryTotal)
		switch {
		case usedRatio <= config.MemoryWarning:
			score.Memory = 1.0 - (usedRatio/config.MemoryWarning)*0.3 // 1.0 -> 0.7
		case usedRatio >= config.MemoryCritical:
			score.Memory = 0.0
		default:
			score.Memory = 0.7 * (config.MemoryCritical - usedRatio) /
				(config.MemoryCritical - config.MemoryWarning)
		}
	} else {
		score.Memory = 0.5 // unknown
	}

	// GPU utilization (higher = lower availability).
	utilRatio := float64(metrics.GPUUtilization) / 100.0
	if utilRatio <= config.UtilizationHigh {
		score.GPU = 1.0 - (utilRatio * 0.3) // 1.0 -> 0.7
	} else {
		score.GPU = 0.7 * (1.0 - utilRatio) / (1.0 - config.UtilizationHigh)
	}

	// Throttling: binary.
	score.Throttling = metrics.IsThrottling
	throttleScore := 1.0
	if metrics.IsThrottling {
		throttleScore = 0.0
	}

	// ECC errors: 1.0 none, 0.0 at/above threshold.
	errorScore := 1.0
	if metrics.ECCErrors > 0 {
		if metrics.ECCErrors >= config.ECCErrorThreshold {
			errorScore = 0.0
		} else {
			errorScore = 1.0 - float64(metrics.ECCErrors)/float64(config.ECCErrorThreshold)
		}
	}
	score.ErrorRate = 1.0 - errorScore

	score.Overall = score.Temperature*config.WeightTemperature +
		score.Memory*config.WeightMemory +
		score.GPU*config.WeightUtilization +
		throttleScore*config.WeightThrottling +
		errorScore*config.WeightErrors

	// Phase 5 CONF-02: HealthScoreMin (default zero-point-four) cutoff is
	// operator-tunable via options.Cfg().Thresholds.HealthScoreMin.
	// Defensive nil guard for callers that bypass NewGPUMonitor.
	healthScoreMin := 0.4
	if c := options.Cfg(); c != nil {
		healthScoreMin = c.Thresholds.HealthScoreMin
	}
	switch {
	case score.Overall >= 0.7 && !metrics.IsThrottling:
		score.Recommendation = "ROUTE_HERE"
	case score.Overall >= healthScoreMin && !metrics.IsThrottling:
		score.Recommendation = "ROUTE_IF_NEEDED"
	case score.Overall >= 0.2:
		score.Recommendation = "AVOID"
	default:
		score.Recommendation = "DO_NOT_ROUTE"
	}
	return score
}
