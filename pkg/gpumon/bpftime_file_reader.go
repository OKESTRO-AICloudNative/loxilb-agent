//go:build linux
// +build linux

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
	"encoding/json"
	"fmt"
	"io/ioutil"
	"log"
	"os"
	"strconv"
	"sync"
	"time"
)

// BpftimeFileReader reads GPU metrics from JSON file exported by bpftime monitor
type BpftimeFileReader struct {
	statsFile     string
	lastCheckTime time.Time
	lastModTime   time.Time
	mu            sync.RWMutex
	enabled       bool

	// Statistics
	readCount    uint64
	errorCount   uint64
	lastReadTime time.Time
}

// BpftimeStatsFile represents the JSON structure exported by the C monitor
type BpftimeStatsFile struct {
	Timestamp            int64                      `json:"timestamp"`
	Source               string                     `json:"source"`
	KernelExecutionTimes map[string]uint64          `json:"kernel_execution_times"`
	CallCounts           map[string]uint64          `json:"call_counts"`
	LatestEvents         map[string]BpftimeEventData `json:"latest_events"`
}

// BpftimeEventData represents event data from the JSON file
type BpftimeEventData struct {
	PID          uint32 `json:"pid"`
	DeviceID     uint32 `json:"device_id"`
	ExecTimeNs   uint64 `json:"exec_time_ns"`
	CallCount    uint64 `json:"call_count"`
	Timestamp    uint64 `json:"timestamp"`
	KernelName   string `json:"kernel_name"`
}

// NewBpftimeFileReader creates a new file-based bpftime reader
func NewBpftimeFileReader(statsFile string) *BpftimeFileReader {
	if statsFile == "" {
		statsFile = "/tmp/gpu_monitor_stats.json"
	}
	return &BpftimeFileReader{
		statsFile:     statsFile,
		lastCheckTime: time.Now(),
		enabled:       false,
	}
}

// IsAvailable checks if the stats file exists and is recent
func (br *BpftimeFileReader) IsAvailable() bool {
	br.mu.RLock()
	defer br.mu.RUnlock()

	info, err := os.Stat(br.statsFile)
	if err != nil {
		return false
	}

	// Check if file was modified recently (within last 5 seconds)
	age := time.Since(info.ModTime())
	return age < 5*time.Second
}

// Initialize prepares the file reader
func (br *BpftimeFileReader) Initialize() error {
	br.mu.Lock()
	defer br.mu.Unlock()

	info, err := os.Stat(br.statsFile)
	if err != nil {
		return fmt.Errorf("bpftime stats file not available at %s: %v", br.statsFile, err)
	}

	br.lastModTime = info.ModTime()
	br.enabled = true
	br.lastCheckTime = time.Now()

	log.Printf("[bpftime-file-reader] Initialized (stats file: %s)", br.statsFile)
	return nil
}

// ReadGPUKernelStats reads GPU kernel statistics from the JSON file
func (br *BpftimeFileReader) ReadGPUKernelStats() ([]GPUKernelMetric, error) {
	br.mu.RLock()
	defer br.mu.RUnlock()

	if !br.enabled {
		return nil, fmt.Errorf("bpftime file reader not initialized")
	}

	// Check if file has been modified since last read
	info, err := os.Stat(br.statsFile)
	if err != nil {
		br.errorCount++
		return nil, fmt.Errorf("failed to stat stats file: %v", err)
	}

	// Skip read if file hasn't changed
	if !info.ModTime().After(br.lastModTime) {
		// Return empty slice if no new data
		return []GPUKernelMetric{}, nil
	}

	// Read the JSON file
	data, err := ioutil.ReadFile(br.statsFile)
	if err != nil {
		br.errorCount++
		return nil, fmt.Errorf("failed to read stats file: %v", err)
	}

	// Parse JSON
	var stats BpftimeStatsFile
	if err := json.Unmarshal(data, &stats); err != nil {
		br.errorCount++
		return nil, fmt.Errorf("failed to parse stats JSON: %v", err)
	}

	// Update tracking
	br.lastModTime = info.ModTime()
	br.readCount++
	br.lastReadTime = time.Now()

	// Convert to GPUKernelMetric format
	metrics := make([]GPUKernelMetric, 0)

	// Process metrics from both call counts and execution times
	processedPIDs := make(map[uint32]bool)

	// First, process latest events (most complete data)
	for pidStr, event := range stats.LatestEvents {
		pid, err := strconv.ParseUint(pidStr, 10, 32)
		if err != nil {
			continue
		}

		metric := GPUKernelMetric{
			PID:              uint32(pid),
			DeviceID:         event.DeviceID,
			CallCount:        event.CallCount,
			TotalExecTimeNs:  event.ExecTimeNs,
			KernelName:       event.KernelName,
			LastUpdated:      time.Unix(stats.Timestamp, 0),
		}

		if metric.KernelName == "" {
			metric.KernelName = "cuda_kernel"
		}

		metrics = append(metrics, metric)
		processedPIDs[uint32(pid)] = true
	}

	// Then, process any remaining PIDs from call counts or execution times
	allPIDs := make(map[string]bool)
	for pidStr := range stats.CallCounts {
		allPIDs[pidStr] = true
	}
	for pidStr := range stats.KernelExecutionTimes {
		allPIDs[pidStr] = true
	}

	for pidStr := range allPIDs {
		pid, err := strconv.ParseUint(pidStr, 10, 32)
		if err != nil {
			continue
		}

		// Skip if already processed from events
		if processedPIDs[uint32(pid)] {
			continue
		}

		metric := GPUKernelMetric{
			PID:         uint32(pid),
			KernelName:  "cuda_kernel",
			LastUpdated: time.Unix(stats.Timestamp, 0),
		}

		if callCount, exists := stats.CallCounts[pidStr]; exists {
			metric.CallCount = callCount
		}

		if execTime, exists := stats.KernelExecutionTimes[pidStr]; exists {
			metric.TotalExecTimeNs = execTime
		}

		metrics = append(metrics, metric)
	}

	if len(metrics) > 0 {
		log.Printf("[bpftime-file-reader] Read %d GPU metrics from stats file", len(metrics))
	}

	return metrics, nil
}

// GetStatistics returns reader statistics
func (br *BpftimeFileReader) GetStatistics() (readCount, errorCount uint64, lastReadTime time.Time) {
	br.mu.RLock()
	defer br.mu.RUnlock()
	return br.readCount, br.errorCount, br.lastReadTime
}

// Close cleans up resources
func (br *BpftimeFileReader) Close() {
	br.mu.Lock()
	defer br.mu.Unlock()

	log.Printf("[bpftime-file-reader] Closed. Stats: read_count=%d error_count=%d",
		br.readCount, br.errorCount)

	br.enabled = false
}

// GetLastCheckTime returns when the reader last checked availability
func (br *BpftimeFileReader) GetLastCheckTime() time.Time {
	br.mu.RLock()
	defer br.mu.RUnlock()
	return br.lastCheckTime
}