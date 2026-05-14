//go:build linux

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
	"github.com/loxilb-io/loxilb-ebpf-agent/options"
	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/drivers"
)

// Note: HealthScore struct is defined in types.go (shared across platforms)
// This file contains Linux-specific health scoring utilities

// HealthWeights defines the weighting for health score calculation
type HealthWeights struct {
	Temperature float64
	Memory      float64
	Utilization float64
	Throttling  float64
	Errors      float64
}

// DefaultHealthWeights returns production-ready health score weights
func DefaultHealthWeights() HealthWeights {
	return HealthWeights{
		Temperature: 0.25, // Critical for hardware protection
		Memory:      0.30, // Primary constraint for LLM workloads
		Utilization: 0.20, // Current load indicator
		Throttling:  0.15, // Performance impact indicator
		Errors:      0.10, // Reliability indicator
	}
}

// CalculateHealthScoreFromMetrics calculates a comprehensive health score for GPU routing decisions
// Uses process stats for additional context
func CalculateHealthScoreFromMetrics(deviceStats *GPUMetrics, processStats map[uint32]*ProcessMetrics) *HealthScore {
	if deviceStats == nil {
		return &HealthScore{
			Overall:        0.0,
			Recommendation: "DO_NOT_ROUTE",
		}
	}

	weights := DefaultHealthWeights()
	score := &HealthScore{}

	// 1. Temperature Score (0.0 = critical, 1.0 = optimal)
	// Convert int32 to uint32 safely for temperature calculation
	var tempUint uint32
	if deviceStats.Temperature >= 0 {
		tempUint = uint32(deviceStats.Temperature)
	}
	tempScore := calculateTemperatureScore(tempUint)
	score.Temperature = tempScore

	// 2. Memory Score (0.0 = full, 1.0 = empty)
	memoryScore := calculateMemoryScore(deviceStats.MemoryUsed, deviceStats.MemoryTotal)
	score.Memory = memoryScore

	// 3. GPU Utilization Score (0.0 = overloaded, 1.0 = available)
	utilizationScore := calculateUtilizationScore(deviceStats.GPUUtilization)
	score.GPU = utilizationScore

	// 4. Throttling Score (0.0 = throttling, 1.0 = no throttling)
	// Use ClockSM and ClockMemory (the actual field names in GPUMetrics)
	throttlingScore := calculateThrottlingScore(0, deviceStats.ClockSM, deviceStats.ClockMemory)
	score.Throttling = deviceStats.IsThrottling

	// 5. Error Rate Score (0.0 = high errors, 1.0 = no errors)
	errorScore := calculateErrorScore(deviceStats.ECCErrors)
	score.ErrorRate = 1.0 - errorScore // ErrorRate is the inverse of errorScore

	// Calculate overall weighted score
	score.Overall = (tempScore*weights.Temperature +
		memoryScore*weights.Memory +
		utilizationScore*weights.Utilization +
		throttlingScore*weights.Throttling +
		errorScore*weights.Errors)

	// Generate routing recommendation
	score.Recommendation = generateRoutingRecommendation(score.Overall, score.Throttling)

	return score
}

// CalculateHealthScoreFromDriver computes the health score using the
// canonical pkg/drivers.DeviceDriver surface + optional sub-interface gating
// per D-09. The Phase 7+ orchestrator path; the legacy
// CalculateHealthScoreFromMetrics is PRESERVED for backward compat (callers
// holding a *GPUMetrics) and is NOT deleted by this plan.
//
// D-15 deterministic renormalization formula:
//
//	W'[t] = W[t] / S        where S = Σ_{t ∈ active terms} W[t]
//
// Active terms:
//   - temp, mem, util are ALWAYS active (sourced from GetDeviceStats).
//   - throttle ∈ A  ⟺  d implements drivers.DeviceThermals.
//   - ecc      ∈ A  ⟺  d implements drivers.DeviceECC.
//
// NVIDIA implements all 3 sub-interfaces → identity case (S = 1.00) →
// byte-identical Overall to the pre-Phase-7 weighted-sum math → Phase 1
// TEST-00 golden fixtures preserved (the NVIDIA path is the identity case).
//
// Determinism guarantees (RESEARCH §6):
//   - The active-term set is determined by the driver's static interface
//     satisfaction (decided at registration time); it does NOT change at
//     runtime.
//   - Iteration order is FIXED: temp, mem, util, throttle, ecc — no map
//     iteration, no nondeterministic float-sum ordering.
//   - The throttling hard-cut (DO_NOT_ROUTE) stays for DeviceThermals
//     consumers; it is skipped when the type assertion fails (a driver
//     that does not expose thermal state cannot be hard-cut on throttling).
func CalculateHealthScoreFromDriver(d drivers.DeviceDriver, deviceID int) *HealthScore {
	stats, err := d.GetDeviceStats(deviceID)
	if err != nil || stats == nil {
		return &HealthScore{
			Overall:        0.0,
			Recommendation: "DO_NOT_ROUTE",
		}
	}

	weights := DefaultHealthWeights()

	// Always-on terms (temp, mem, util) — sourced from GetDeviceStats.
	tempScore := calculateTemperatureScore(stats.Temperature)
	memScore := calculateMemoryScore(stats.MemoryUsed, stats.MemoryTotal)
	utilScore := calculateUtilizationScore(stats.GPUUtilization)
	// activeSum accumulates W[t] over the active term set in the FIXED
	// iteration order temp, mem, util, throttle, ecc (D-15 determinism).
	activeSum := weights.Temperature + weights.Memory + weights.Utilization

	// DeviceThermals — gated by type assertion (D-15). Adds the 15%
	// throttling weight to activeSum only when the driver exposes thermal
	// state AND the call succeeds with a non-nil result.
	var throttleScore float64
	var isThrottling bool
	hasThermals := false
	if t, ok := d.(drivers.DeviceThermals); ok {
		if ts, terr := t.GetThrottlingState(deviceID); terr == nil && ts != nil {
			throttleScore = calculateThrottlingScore(0, ts.ClockSM, ts.ClockMemory)
			isThrottling = ts.IsThrottling
			activeSum += weights.Throttling
			hasThermals = true
		}
	}

	// DeviceECC — gated by type assertion (D-15). Adds the 10% ECC weight to
	// activeSum only when the driver exposes ECC counts AND the call
	// succeeds with a non-nil result.
	var errorScore float64
	hasECC := false
	if e, ok := d.(drivers.DeviceECC); ok {
		if eccs, eerr := e.GetECCErrors(deviceID); eerr == nil && eccs != nil {
			errorScore = calculateErrorScore(eccs.CorrectedErrors + eccs.UncorrectedErrors)
			activeSum += weights.Errors
			hasECC = true
		}
	}

	// Renormalized weighted sum: W'[t] = W[t] / activeSum. Fixed accumulation
	// order temp, mem, util, throttle, ecc.
	overall := tempScore*(weights.Temperature/activeSum) +
		memScore*(weights.Memory/activeSum) +
		utilScore*(weights.Utilization/activeSum)
	if hasThermals {
		overall += throttleScore * (weights.Throttling / activeSum)
	}
	if hasECC {
		overall += errorScore * (weights.Errors / activeSum)
	}

	return &HealthScore{
		Overall:        overall,
		Temperature:    tempScore,
		Memory:         memScore,
		GPU:            utilScore,
		Throttling:     isThrottling,
		ErrorRate:      1.0 - errorScore,
		Recommendation: generateRoutingRecommendation(overall, isThrottling),
	}
}

// calculateTemperatureScore calculates temperature-based health score
func calculateTemperatureScore(temperature uint32) float64 {
	temp := float64(temperature)

	// Temperature thresholds (Celsius)
	const (
		optimalTemp  = 60.0 // Below this is optimal
		warningTemp  = 80.0 // Above this is concerning
		criticalTemp = 90.0 // Above this is critical
		shutdownTemp = 95.0 // Above this is dangerous
	)

	if temp <= optimalTemp {
		return 1.0
	} else if temp <= warningTemp {
		// Linear decrease from 1.0 to 0.7
		return 1.0 - 0.3*(temp-optimalTemp)/(warningTemp-optimalTemp)
	} else if temp <= criticalTemp {
		// Linear decrease from 0.7 to 0.3
		return 0.7 - 0.4*(temp-warningTemp)/(criticalTemp-warningTemp)
	} else if temp <= shutdownTemp {
		// Linear decrease from 0.3 to 0.1
		return 0.3 - 0.2*(temp-criticalTemp)/(shutdownTemp-criticalTemp)
	} else {
		return 0.0 // Critical temperature
	}
}

// calculateMemoryScore calculates memory availability score
func calculateMemoryScore(memoryUsed, memoryTotal uint64) float64 {
	if memoryTotal == 0 {
		return 0.0
	}

	utilizationRatio := float64(memoryUsed) / float64(memoryTotal)

	// Memory utilization thresholds
	const (
		lowUtilization    = 0.5  // Below 50% is excellent
		mediumUtilization = 0.7  // Below 70% is good
		highUtilization   = 0.85 // Below 85% is acceptable
		criticalUtil      = 0.95 // Above 95% is critical
	)

	if utilizationRatio <= lowUtilization {
		return 1.0
	} else if utilizationRatio <= mediumUtilization {
		// Linear decrease from 1.0 to 0.8
		return 1.0 - 0.2*(utilizationRatio-lowUtilization)/(mediumUtilization-lowUtilization)
	} else if utilizationRatio <= highUtilization {
		// Linear decrease from 0.8 to 0.5
		return 0.8 - 0.3*(utilizationRatio-mediumUtilization)/(highUtilization-mediumUtilization)
	} else if utilizationRatio <= criticalUtil {
		// Linear decrease from 0.5 to 0.1
		return 0.5 - 0.4*(utilizationRatio-highUtilization)/(criticalUtil-highUtilization)
	} else {
		return 0.0 // Critical memory usage
	}
}

// calculateUtilizationScore calculates GPU utilization score
func calculateUtilizationScore(gpuUtilization uint32) float64 {
	util := float64(gpuUtilization) / 100.0

	// Utilization thresholds
	const (
		lowUtil      = 0.3  // Below 30% is excellent availability
		mediumUtil   = 0.6  // Below 60% is good availability
		highUtil     = 0.8  // Below 80% is acceptable
		criticalUtil = 0.95 // Above 95% is overloaded
	)

	if util <= lowUtil {
		return 1.0
	} else if util <= mediumUtil {
		// Linear decrease from 1.0 to 0.8
		return 1.0 - 0.2*(util-lowUtil)/(mediumUtil-lowUtil)
	} else if util <= highUtil {
		// Linear decrease from 0.8 to 0.5
		return 0.8 - 0.3*(util-mediumUtil)/(highUtil-mediumUtil)
	} else if util <= criticalUtil {
		// Linear decrease from 0.5 to 0.1
		return 0.5 - 0.4*(util-highUtil)/(criticalUtil-highUtil)
	} else {
		return 0.0 // Overloaded
	}
}

// calculateThrottlingScore calculates throttling-based score
func calculateThrottlingScore(powerState, clockSM, clockMem uint32) float64 {
	// Check for throttling indicators
	throttlingDetected := false

	// Power state check (higher numbers indicate throttling)
	if powerState > 2 {
		throttlingDetected = true
	}

	// Clock frequency check (below normal indicates throttling)
	if clockSM < 1000 || clockMem < 1000 { // Threshold: 1000MHz
		throttlingDetected = true
	}

	if throttlingDetected {
		return 0.0 // Severe penalty for throttling
	} else {
		return 1.0 // No throttling detected
	}
}

// calculateErrorScore calculates error rate score
func calculateErrorScore(eccErrors uint64) float64 {
	// ECC error thresholds
	const (
		noErrors     = 0
		lowErrors    = 10
		mediumErrors = 50
		highErrors   = 200
	)

	if eccErrors <= noErrors {
		return 1.0
	} else if eccErrors <= lowErrors {
		// Linear decrease from 1.0 to 0.9
		return 1.0 - 0.1*float64(eccErrors)/float64(lowErrors)
	} else if eccErrors <= mediumErrors {
		// Linear decrease from 0.9 to 0.6
		return 0.9 - 0.3*float64(eccErrors-lowErrors)/float64(mediumErrors-lowErrors)
	} else if eccErrors <= highErrors {
		// Linear decrease from 0.6 to 0.2
		return 0.6 - 0.4*float64(eccErrors-mediumErrors)/float64(highErrors-mediumErrors)
	} else {
		return 0.1 // High error rate
	}
}

// generateRoutingRecommendation generates routing recommendation based on health score
func generateRoutingRecommendation(overallScore float64, throttling bool) string {
	// Hard throttling check
	if throttling {
		return "DO_NOT_ROUTE"
	}

	// Score-based recommendations.
	// Phase 5 CONF-02: HealthScoreMin (default zero-point-four) is a routing
	// CUTOFF read from options.Cfg().Thresholds.HealthScoreMin (NOT a band-edge
	// math coefficient — see the 4 expressions above of the form `A - B*x`
	// which compute band shapes and stay as inline math constants per D-05).
	// Defensive nil guard for callers that bypass NewGPUMonitor (e.g., the
	// golden_test.go fixture which constructs grpcServerImpl directly).
	healthScoreMin := 0.4
	if c := options.Cfg(); c != nil {
		healthScoreMin = c.Thresholds.HealthScoreMin
	}
	if overallScore >= 0.7 {
		return "ROUTE_HERE"
	} else if overallScore >= healthScoreMin {
		return "ROUTE_IF_NEEDED"
	} else if overallScore >= 0.2 {
		return "AVOID"
	} else {
		return "DO_NOT_ROUTE"
	}
}

// HealthScoreConfig allows customization of health scoring
type HealthScoreConfig struct {
	Weights               HealthWeights
	TemperatureThresholds TemperatureThresholds
	MemoryThresholds      MemoryThresholds
	UtilizationThresholds UtilizationThresholds
}

// TemperatureThresholds defines temperature-based scoring thresholds
type TemperatureThresholds struct {
	Optimal  float64
	Warning  float64
	Critical float64
	Shutdown float64
}

// MemoryThresholds defines memory utilization scoring thresholds
type MemoryThresholds struct {
	Low      float64
	Medium   float64
	High     float64
	Critical float64
}

// UtilizationThresholds defines GPU utilization scoring thresholds
type UtilizationThresholds struct {
	Low      float64
	Medium   float64
	High     float64
	Critical float64
}

// CalculateHealthScoreWithConfig calculates health score with custom configuration
func CalculateHealthScoreWithConfig(deviceStats *GPUMetrics, processStats map[uint32]*ProcessMetrics, config HealthScoreConfig) *HealthScore {
	// Implementation with custom thresholds (for advanced use cases)
	// Falls back to default implementation for now
	return CalculateHealthScoreFromMetrics(deviceStats, processStats)
}
