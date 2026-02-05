//go:build linux
// +build linux

/*
 * vllm_phase_monitor.go: vLLM Prefill/Decode Phase Monitor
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
 *
 * This module reads vLLM phase detection metrics from bpftime BPF maps
 * and provides phase metrics for Prometheus export and routing decisions.
 *
 * Reference: docs/VLLM_BPFTIME_IMPLEMENTATION.md
 */

package gpumon

/*
#cgo LDFLAGS: ${SRCDIR}/../../gpu-ebpf/kernel/libgpudp.a -lelf -lz

#include <stdlib.h>
#include <stdint.h>
#include <unistd.h>
#include <bpf/bpf.h>
#include <bpf/libbpf.h>
#include <sys/stat.h>
#include <fcntl.h>
#include <errno.h>
#include <string.h>

// Phase constants - must match vllm_phase_events.h
#define VLLM_PHASE_PREFILL  0
#define VLLM_PHASE_DECODE   1
#define VLLM_PHASE_COUNT    2

// Default configuration values
#define VLLM_DEFAULT_GRID_THRESHOLD     64
#define VLLM_DEFAULT_MIN_DURATION_NS    10000

// Phase configuration structure - matches vllm_phase_events.h
struct vllm_phase_config {
    uint32_t prefill_grid_threshold;
    uint32_t min_duration_ns;
    uint32_t calibration_samples;
    uint32_t enabled;
    uint32_t flash_attn_threshold;
    uint32_t paged_attn_threshold;
    uint32_t reserved[2];
};

// Phase summary structure - matches vllm_phase_events.h
struct vllm_phase_summary {
    uint64_t total_duration_ns;
    uint64_t total_invocations;
    uint64_t last_timestamp_ns;
    uint32_t avg_grid_size;
    uint32_t max_grid_size;
    uint32_t min_grid_size;
    uint32_t reserved1;
    uint64_t hist_0_1ms;
    uint64_t hist_1_10ms;
    uint64_t hist_10_100ms;
    uint64_t hist_100ms_plus;
    uint64_t min_duration_ns;
    uint64_t max_duration_ns;
    uint64_t sum_squared_ns;
    uint64_t reserved2;
};

// Open a pinned BPF map
static int vllm_open_pinned_map(const char *pin_path) {
    return bpf_obj_get(pin_path);
}

// Close file descriptor
static int vllm_close_fd(int fd) {
    return close(fd);
}

// Read phase config from map (key=0)
static int vllm_read_config(int map_fd, struct vllm_phase_config *cfg) {
    uint32_t key = 0;
    return bpf_map_lookup_elem(map_fd, &key, cfg);
}

// Write phase config to map (key=0)
static int vllm_write_config(int map_fd, struct vllm_phase_config *cfg) {
    uint32_t key = 0;
    return bpf_map_update_elem(map_fd, &key, cfg, BPF_ANY);
}

// Read phase summary from map
// phase: 0=prefill, 1=decode
static int vllm_read_summary(int map_fd, uint32_t phase, struct vllm_phase_summary *summary) {
    return bpf_map_lookup_elem(map_fd, &phase, summary);
}

// Check if file exists
static int vllm_file_exists(const char *path) {
    struct stat st;
    return (stat(path, &st) == 0) ? 1 : 0;
}
*/
import "C"

import (
	"fmt"
	"log"
	"math"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"
)

// VLLMPhase represents the inference phase type
type VLLMPhase int

const (
	// VLLMPhasePrefill represents the prefill/prompt processing phase
	VLLMPhasePrefill VLLMPhase = 0
	// VLLMPhaseDecode represents the decode/token generation phase
	VLLMPhaseDecode VLLMPhase = 1
)

// String returns the human-readable phase name
func (p VLLMPhase) String() string {
	switch p {
	case VLLMPhasePrefill:
		return "prefill"
	case VLLMPhaseDecode:
		return "decode"
	default:
		return "unknown"
	}
}

// Default pin paths for vLLM BPF maps
const (
	VLLMPinPathConfig  = "/sys/fs/bpf/vllm_phase_config"
	VLLMPinPathSummary = "/sys/fs/bpf/vllm_phase_summary"
)

// Default configuration values
const (
	VLLMDefaultGridThreshold   = 64
	VLLMDefaultMinDurationNs   = 10000
	VLLMDefaultPollIntervalMs  = 100
)

// Histogram bucket boundaries in microseconds
const (
	VLLMHistBucket0Us = 1000   // 0-1ms
	VLLMHistBucket1Us = 10000  // 1-10ms
	VLLMHistBucket2Us = 100000 // 10-100ms
	// Bucket 3: >100ms
)

// VLLMPhaseConfig represents the configuration for phase detection
type VLLMPhaseConfig struct {
	PrefillGridThreshold uint32 // Grid size > this = prefill
	MinDurationNs        uint32 // Minimum duration to record
	CalibrationSamples   uint32 // Samples for auto-calibration
	Enabled              uint32 // 1 = enabled, 0 = disabled
	FlashAttnThreshold   uint32 // Override for Flash Attention
	PagedAttnThreshold   uint32 // Override for PagedAttention
}

// VLLMPhaseSummary contains aggregated metrics for a phase
type VLLMPhaseSummary struct {
	TotalDurationNs   uint64
	TotalInvocations  uint64
	LastTimestampNs   uint64
	AvgGridSize       uint32
	MaxGridSize       uint32
	MinGridSize       uint32
	Hist0_1ms         uint64 // < 1ms
	Hist1_10ms        uint64 // 1-10ms
	Hist10_100ms      uint64 // 10-100ms
	Hist100msPlus     uint64 // >= 100ms
	MinDurationNs     uint64
	MaxDurationNs     uint64
	SumSquaredNs      uint64 // For variance calculation
}

// VLLMPhaseMetrics provides computed metrics for a phase
type VLLMPhaseMetrics struct {
	Phase             VLLMPhase
	TotalInvocations  uint64
	TotalDurationNs   uint64
	AvgDurationNs     float64
	MinDurationNs     uint64
	MaxDurationNs     uint64
	StdDevDurationNs  float64
	AvgGridSize       float64
	MinGridSize       uint32
	MaxGridSize       uint32
	P50DurationUs     float64 // Estimated from histogram
	P95DurationUs     float64 // Estimated from histogram
	P99DurationUs     float64 // Estimated from histogram
	InvocationsPerSec float64 // Rate calculation
	LastUpdated       time.Time
}

// VLLMPhaseMonitor reads and provides vLLM phase detection metrics
type VLLMPhaseMonitor struct {
	configPinPath  string
	summaryPinPath string
	pollInterval   time.Duration

	configFD  int
	summaryFD int

	mu            sync.RWMutex
	initialized   bool
	enabled       bool
	lastPollTime  time.Time

	// Cached summaries
	prefillSummary VLLMPhaseSummary
	decodeSummary  VLLMPhaseSummary

	// Previous values for rate calculation
	prevPrefillInvocations uint64
	prevDecodeInvocations  uint64
	prevPollTime           time.Time

	// Statistics
	pollCount      uint64
	pollErrors     uint64
	configUpdates  uint64

	// Stop channel for polling goroutine
	stopCh   chan struct{}
	pollDone chan struct{}
	polling  atomic.Bool
}

// VLLMPhaseMonitorConfig holds configuration for the monitor
type VLLMPhaseMonitorConfig struct {
	ConfigPinPath  string
	SummaryPinPath string
	PollIntervalMs int
}

// NewVLLMPhaseMonitor creates a new vLLM phase monitor instance
func NewVLLMPhaseMonitor(cfg *VLLMPhaseMonitorConfig) *VLLMPhaseMonitor {
	configPath := VLLMPinPathConfig
	summaryPath := VLLMPinPathSummary
	pollInterval := time.Duration(VLLMDefaultPollIntervalMs) * time.Millisecond

	if cfg != nil {
		if cfg.ConfigPinPath != "" {
			configPath = cfg.ConfigPinPath
		}
		if cfg.SummaryPinPath != "" {
			summaryPath = cfg.SummaryPinPath
		}
		if cfg.PollIntervalMs > 0 {
			pollInterval = time.Duration(cfg.PollIntervalMs) * time.Millisecond
		}
	}

	return &VLLMPhaseMonitor{
		configPinPath:  configPath,
		summaryPinPath: summaryPath,
		pollInterval:   pollInterval,
		configFD:       -1,
		summaryFD:      -1,
		initialized:    false,
		enabled:        false,
		stopCh:         make(chan struct{}),
		pollDone:       make(chan struct{}),
	}
}

// IsAvailable checks if the vLLM phase detection BPF maps are available
func (m *VLLMPhaseMonitor) IsAvailable() bool {
	cConfigPath := C.CString(m.configPinPath)
	defer C.free(unsafe.Pointer(cConfigPath))

	cSummaryPath := C.CString(m.summaryPinPath)
	defer C.free(unsafe.Pointer(cSummaryPath))

	configExists := C.vllm_file_exists(cConfigPath)
	summaryExists := C.vllm_file_exists(cSummaryPath)

	return configExists != 0 && summaryExists != 0
}

// Initialize opens the BPF maps and starts polling
func (m *VLLMPhaseMonitor) Initialize() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.initialized {
		return nil
	}

	// Open config map
	cConfigPath := C.CString(m.configPinPath)
	defer C.free(unsafe.Pointer(cConfigPath))

	configFD := C.vllm_open_pinned_map(cConfigPath)
	if configFD < 0 {
		return fmt.Errorf("failed to open vLLM config map at %s", m.configPinPath)
	}
	m.configFD = int(configFD)

	// Open summary map
	cSummaryPath := C.CString(m.summaryPinPath)
	defer C.free(unsafe.Pointer(cSummaryPath))

	summaryFD := C.vllm_open_pinned_map(cSummaryPath)
	if summaryFD < 0 {
		C.vllm_close_fd(C.int(m.configFD))
		m.configFD = -1
		return fmt.Errorf("failed to open vLLM summary map at %s", m.summaryPinPath)
	}
	m.summaryFD = int(summaryFD)

	m.initialized = true
	m.enabled = true
	m.lastPollTime = time.Now()
	m.prevPollTime = time.Now()

	log.Printf("[vllm-phase-monitor] Initialized (config=%s, summary=%s)",
		m.configPinPath, m.summaryPinPath)

	return nil
}

// StartPolling starts the background polling goroutine
func (m *VLLMPhaseMonitor) StartPolling() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if !m.initialized {
		return fmt.Errorf("monitor not initialized")
	}

	if m.polling.Load() {
		return fmt.Errorf("polling already running")
	}

	// Reset stop channel if it was closed
	select {
	case <-m.stopCh:
		m.stopCh = make(chan struct{})
		m.pollDone = make(chan struct{})
	default:
	}

	m.polling.Store(true)
	go m.pollLoop()

	log.Printf("[vllm-phase-monitor] Polling started (interval=%v)", m.pollInterval)
	return nil
}

// pollLoop continuously polls the BPF maps
func (m *VLLMPhaseMonitor) pollLoop() {
	defer func() {
		m.polling.Store(false)
		close(m.pollDone)
	}()

	ticker := time.NewTicker(m.pollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-m.stopCh:
			log.Printf("[vllm-phase-monitor] Polling stopped")
			return
		case <-ticker.C:
			if err := m.poll(); err != nil {
				atomic.AddUint64(&m.pollErrors, 1)
				// Log only occasionally to avoid spam
				errCount := atomic.LoadUint64(&m.pollErrors)
				if errCount <= 5 || errCount%100 == 0 {
					log.Printf("[vllm-phase-monitor] Poll error #%d: %v", errCount, err)
				}
			}
		}
	}
}

// poll reads the current phase summaries from BPF maps
func (m *VLLMPhaseMonitor) poll() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if !m.initialized || m.summaryFD < 0 {
		return fmt.Errorf("not initialized")
	}

	now := time.Now()

	// Store previous values for rate calculation
	m.prevPrefillInvocations = m.prefillSummary.TotalInvocations
	m.prevDecodeInvocations = m.decodeSummary.TotalInvocations
	m.prevPollTime = m.lastPollTime

	// Read prefill summary
	var prefillSummary C.struct_vllm_phase_summary
	ret := C.vllm_read_summary(C.int(m.summaryFD), C.uint32_t(VLLMPhasePrefill), &prefillSummary)
	if ret == 0 {
		m.prefillSummary = convertCSummary(&prefillSummary)
	}

	// Read decode summary
	var decodeSummary C.struct_vllm_phase_summary
	ret = C.vllm_read_summary(C.int(m.summaryFD), C.uint32_t(VLLMPhaseDecode), &decodeSummary)
	if ret == 0 {
		m.decodeSummary = convertCSummary(&decodeSummary)
	}

	m.lastPollTime = now
	atomic.AddUint64(&m.pollCount, 1)

	return nil
}

// convertCSummary converts C struct to Go struct
func convertCSummary(cs *C.struct_vllm_phase_summary) VLLMPhaseSummary {
	return VLLMPhaseSummary{
		TotalDurationNs:  uint64(cs.total_duration_ns),
		TotalInvocations: uint64(cs.total_invocations),
		LastTimestampNs:  uint64(cs.last_timestamp_ns),
		AvgGridSize:      uint32(cs.avg_grid_size),
		MaxGridSize:      uint32(cs.max_grid_size),
		MinGridSize:      uint32(cs.min_grid_size),
		Hist0_1ms:        uint64(cs.hist_0_1ms),
		Hist1_10ms:       uint64(cs.hist_1_10ms),
		Hist10_100ms:     uint64(cs.hist_10_100ms),
		Hist100msPlus:    uint64(cs.hist_100ms_plus),
		MinDurationNs:    uint64(cs.min_duration_ns),
		MaxDurationNs:    uint64(cs.max_duration_ns),
		SumSquaredNs:     uint64(cs.sum_squared_ns),
	}
}

// GetPrefillMetrics returns computed metrics for the prefill phase
func (m *VLLMPhaseMonitor) GetPrefillMetrics() (*VLLMPhaseMetrics, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if !m.initialized {
		return nil, fmt.Errorf("monitor not initialized")
	}

	return m.computeMetrics(VLLMPhasePrefill, &m.prefillSummary,
		m.prevPrefillInvocations), nil
}

// GetDecodeMetrics returns computed metrics for the decode phase
func (m *VLLMPhaseMonitor) GetDecodeMetrics() (*VLLMPhaseMetrics, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if !m.initialized {
		return nil, fmt.Errorf("monitor not initialized")
	}

	return m.computeMetrics(VLLMPhaseDecode, &m.decodeSummary,
		m.prevDecodeInvocations), nil
}

// computeMetrics calculates derived metrics from a phase summary
func (m *VLLMPhaseMonitor) computeMetrics(phase VLLMPhase, summary *VLLMPhaseSummary,
	prevInvocations uint64) *VLLMPhaseMetrics {

	metrics := &VLLMPhaseMetrics{
		Phase:            phase,
		TotalInvocations: summary.TotalInvocations,
		TotalDurationNs:  summary.TotalDurationNs,
		MinDurationNs:    summary.MinDurationNs,
		MaxDurationNs:    summary.MaxDurationNs,
		MinGridSize:      summary.MinGridSize,
		MaxGridSize:      summary.MaxGridSize,
		LastUpdated:      m.lastPollTime,
	}

	// Calculate average duration
	if summary.TotalInvocations > 0 {
		metrics.AvgDurationNs = float64(summary.TotalDurationNs) / float64(summary.TotalInvocations)
		metrics.AvgGridSize = float64(summary.AvgGridSize)
	}

	// Calculate standard deviation
	if summary.TotalInvocations > 1 {
		// Variance = E[X^2] - E[X]^2
		mean := metrics.AvgDurationNs
		meanSquared := mean * mean
		expectedSquared := float64(summary.SumSquaredNs) / float64(summary.TotalInvocations)
		variance := expectedSquared - meanSquared
		if variance > 0 {
			metrics.StdDevDurationNs = math.Sqrt(variance)
		}
	}

	// Calculate percentiles from histogram (approximate)
	metrics.P50DurationUs, metrics.P95DurationUs, metrics.P99DurationUs =
		m.estimatePercentiles(summary)

	// Calculate invocation rate
	elapsed := m.lastPollTime.Sub(m.prevPollTime)
	if elapsed > 0 && summary.TotalInvocations > prevInvocations {
		newInvocations := summary.TotalInvocations - prevInvocations
		metrics.InvocationsPerSec = float64(newInvocations) / elapsed.Seconds()
	}

	return metrics
}

// estimatePercentiles estimates P50, P95, P99 from histogram buckets
// Uses linear interpolation within buckets
func (m *VLLMPhaseMonitor) estimatePercentiles(summary *VLLMPhaseSummary) (p50, p95, p99 float64) {
	total := summary.Hist0_1ms + summary.Hist1_10ms + summary.Hist10_100ms + summary.Hist100msPlus
	if total == 0 {
		return 0, 0, 0
	}

	// Bucket boundaries in microseconds
	buckets := []struct {
		count uint64
		minUs float64
		maxUs float64
	}{
		{summary.Hist0_1ms, 0, 1000},
		{summary.Hist1_10ms, 1000, 10000},
		{summary.Hist10_100ms, 10000, 100000},
		{summary.Hist100msPlus, 100000, 500000}, // Assume 500ms max for last bucket
	}

	// Helper function to estimate percentile
	estimatePercentile := func(percentile float64) float64 {
		target := float64(total) * percentile
		cumulative := float64(0)

		for _, bucket := range buckets {
			if bucket.count == 0 {
				continue
			}
			nextCumulative := cumulative + float64(bucket.count)
			if nextCumulative >= target {
				// Linear interpolation within bucket
				fraction := (target - cumulative) / float64(bucket.count)
				return bucket.minUs + fraction*(bucket.maxUs-bucket.minUs)
			}
			cumulative = nextCumulative
		}

		// Return max if percentile exceeds all buckets
		return buckets[len(buckets)-1].maxUs
	}

	p50 = estimatePercentile(0.50)
	p95 = estimatePercentile(0.95)
	p99 = estimatePercentile(0.99)

	return p50, p95, p99
}

// GetConfig reads the current phase detection configuration
func (m *VLLMPhaseMonitor) GetConfig() (*VLLMPhaseConfig, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if !m.initialized || m.configFD < 0 {
		return nil, fmt.Errorf("monitor not initialized")
	}

	var cConfig C.struct_vllm_phase_config
	ret := C.vllm_read_config(C.int(m.configFD), &cConfig)
	if ret != 0 {
		return nil, fmt.Errorf("failed to read config")
	}

	config := &VLLMPhaseConfig{
		PrefillGridThreshold: uint32(cConfig.prefill_grid_threshold),
		MinDurationNs:        uint32(cConfig.min_duration_ns),
		CalibrationSamples:   uint32(cConfig.calibration_samples),
		Enabled:              uint32(cConfig.enabled),
		FlashAttnThreshold:   uint32(cConfig.flash_attn_threshold),
		PagedAttnThreshold:   uint32(cConfig.paged_attn_threshold),
	}

	return config, nil
}

// SetConfig updates the phase detection configuration
func (m *VLLMPhaseMonitor) SetConfig(config *VLLMPhaseConfig) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if !m.initialized || m.configFD < 0 {
		return fmt.Errorf("monitor not initialized")
	}

	cConfig := C.struct_vllm_phase_config{
		prefill_grid_threshold: C.uint32_t(config.PrefillGridThreshold),
		min_duration_ns:        C.uint32_t(config.MinDurationNs),
		calibration_samples:    C.uint32_t(config.CalibrationSamples),
		enabled:                C.uint32_t(config.Enabled),
		flash_attn_threshold:   C.uint32_t(config.FlashAttnThreshold),
		paged_attn_threshold:   C.uint32_t(config.PagedAttnThreshold),
	}

	ret := C.vllm_write_config(C.int(m.configFD), &cConfig)
	if ret != 0 {
		return fmt.Errorf("failed to write config")
	}

	atomic.AddUint64(&m.configUpdates, 1)
	log.Printf("[vllm-phase-monitor] Config updated: threshold=%d, enabled=%d",
		config.PrefillGridThreshold, config.Enabled)

	return nil
}

// Enable enables phase detection
func (m *VLLMPhaseMonitor) Enable() error {
	config, err := m.GetConfig()
	if err != nil {
		return err
	}
	config.Enabled = 1
	return m.SetConfig(config)
}

// Disable disables phase detection
func (m *VLLMPhaseMonitor) Disable() error {
	config, err := m.GetConfig()
	if err != nil {
		return err
	}
	config.Enabled = 0
	return m.SetConfig(config)
}

// SetGridThreshold updates the grid size threshold for phase classification
func (m *VLLMPhaseMonitor) SetGridThreshold(threshold uint32) error {
	config, err := m.GetConfig()
	if err != nil {
		return err
	}
	config.PrefillGridThreshold = threshold
	return m.SetConfig(config)
}

// GetStatistics returns monitor statistics
func (m *VLLMPhaseMonitor) GetStatistics() (pollCount, pollErrors, configUpdates uint64) {
	return atomic.LoadUint64(&m.pollCount),
		atomic.LoadUint64(&m.pollErrors),
		atomic.LoadUint64(&m.configUpdates)
}

// IsEnabled returns whether the monitor is enabled
func (m *VLLMPhaseMonitor) IsEnabled() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.enabled
}

// IsPolling returns whether the polling goroutine is running
func (m *VLLMPhaseMonitor) IsPolling() bool {
	return m.polling.Load()
}

// StopPolling stops the background polling goroutine
func (m *VLLMPhaseMonitor) StopPolling() {
	if !m.polling.Load() {
		return
	}

	close(m.stopCh)

	// Wait for polling to stop with timeout
	select {
	case <-m.pollDone:
		log.Printf("[vllm-phase-monitor] Polling stopped gracefully")
	case <-time.After(2 * time.Second):
		log.Printf("[vllm-phase-monitor] Polling stop timed out")
	}
}

// Close releases all resources
func (m *VLLMPhaseMonitor) Close() {
	m.StopPolling()

	m.mu.Lock()
	defer m.mu.Unlock()

	if m.configFD >= 0 {
		C.vllm_close_fd(C.int(m.configFD))
		m.configFD = -1
	}

	if m.summaryFD >= 0 {
		C.vllm_close_fd(C.int(m.summaryFD))
		m.summaryFD = -1
	}

	// Log final statistics
	pollCount, pollErrors, configUpdates := m.GetStatistics()
	log.Printf("[vllm-phase-monitor] Closed. Stats: polls=%d errors=%d config_updates=%d",
		pollCount, pollErrors, configUpdates)

	m.initialized = false
	m.enabled = false
}

// GetRawSummaries returns the raw phase summaries for debugging
func (m *VLLMPhaseMonitor) GetRawSummaries() (prefill, decode *VLLMPhaseSummary) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	p := m.prefillSummary
	d := m.decodeSummary
	return &p, &d
}

// PollOnce performs a single poll (useful for testing)
func (m *VLLMPhaseMonitor) PollOnce() error {
	return m.poll()
}
