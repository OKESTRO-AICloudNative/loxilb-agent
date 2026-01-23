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

//go:build !linux
// +build !linux

package gpumon

import (
	"fmt"
	"runtime"
)

// EBPFMonitorConfig holds configuration for eBPF monitor (stub)
type EBPFMonitorConfig struct {
	CUDALibPath    string
	SamplingRate   uint32
	RingBufEnabled bool
	PollInterval   int
	DebugLevel     int
}

// DefaultEBPFConfig returns default eBPF configuration
func DefaultEBPFConfig() *EBPFMonitorConfig {
	return &EBPFMonitorConfig{}
}

// ebpfMonitorStub is a stub implementation for non-Linux platforms
type ebpfMonitorStub struct{}

// NewEBPFMonitorReal returns error on non-Linux platforms
func NewEBPFMonitorReal(config *EBPFMonitorConfig) (EBPFMonitor, error) {
	return nil, fmt.Errorf("eBPF monitoring not supported on %s", runtime.GOOS)
}

// DeviceStats holds eBPF-collected device statistics (stub)
type DeviceStats struct {
	DeviceID            int
	TotalAllocs         uint64
	TotalFrees          uint64
	TotalKernelLaunches uint64
	TotalMemcpyBytes    uint64
	ActiveProcesses     uint64
	LastUpdateNS        uint64
}

// GetNumCPUs returns the number of possible CPUs (stub)
func GetNumCPUs() int {
	return runtime.NumCPU()
}
