//go:build !linux
// +build !linux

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
	"fmt"
	"runtime"
	"time"
)

// NVMLConfig holds configuration for NVML monitor (stub)
type NVMLConfig struct {
	PollingInterval time.Duration
	DeviceIDs       []int
	DebugLevel      int
}

// DefaultNVMLConfig returns default NVML configuration
func DefaultNVMLConfig() *NVMLConfig {
	return &NVMLConfig{
		PollingInterval: 1 * time.Second,
	}
}

// NewNVMLMonitorReal returns error on non-Linux platforms
func NewNVMLMonitorReal(config *NVMLConfig) (NVMLMonitor, error) {
	return nil, fmt.Errorf("NVML monitoring not supported on %s", runtime.GOOS)
}

// SimpleHealthScoreConfig holds configuration for health scoring (stub)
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

// CalculateHealthScore computes health score (stub - returns mock score)
func CalculateHealthScore(metrics *GPUMetrics, config *SimpleHealthScoreConfig) *HealthScore {
	return &HealthScore{
		Overall:        0.8,
		GPU:            0.8,
		Memory:         0.8,
		Temperature:    0.9,
		Throttling:     false,
		ErrorRate:      0.0,
		Recommendation: "ROUTE_HERE",
		LastUpdate:     time.Now(),
	}
}
