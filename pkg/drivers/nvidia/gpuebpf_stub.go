//go:build !linux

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

// Phase 7 PLUG-05 Plan B (D-04 / D-14) — relocated from pkg/gpumon/gpuebpf_stub.go.
// package rename gpumon -> nvidia. Phase 4 STUB-01 paired-file invariant: this
// non-linux stub carries the identical exported signature to gpuebpf_linux.go
// (NewEBPFMonitor returning *ebpfMonitorImpl) plus a stub ebpfMonitorImpl whose
// exported method set matches the linux build's — so the orchestrator's local
// structural interface (ebpfKernelMonitor in pkg/gpumon/monitor.go) is
// satisfied on every platform. EBPFMonitorConfig + DefaultEBPFConfig now live
// in cuda_types.go (relocated from pkg/gpumon/types.go per RESEARCH §Landmine 4).
package nvidia

import (
	"context"
	"runtime"

	gpumon "github.com/loxilb-io/loxilb-ebpf-agent/pkg/gpumon"
)

// ebpfMonitorImpl is the non-linux stub of the NVIDIA kernel-uprobe monitor.
// Every exported method is a no-op / honest-empty so the orchestrator's
// degrade-and-continue path works unchanged on a non-linux build (Phase 4
// STUB-01 invariant: identical exported surface to the linux build).
type ebpfMonitorImpl struct{}

// NewEBPFMonitor returns a no-op eBPF monitor on non-Linux platforms.
// Signature matches gpuebpf_linux.go's NewEBPFMonitor exactly (STUB-01).
func NewEBPFMonitor(opts interface{}) (*ebpfMonitorImpl, error) {
	return &ebpfMonitorImpl{}, nil
}

// Start is a no-op on non-Linux platforms.
func (e *ebpfMonitorImpl) Start(ctx context.Context) error { return nil }

// Stop is a no-op on non-Linux platforms.
func (e *ebpfMonitorImpl) Stop() error { return nil }

// GetProcessStats returns an empty map on non-Linux platforms.
func (e *ebpfMonitorImpl) GetProcessStats() map[uint32]*gpumon.ProcessMetrics {
	return make(map[uint32]*gpumon.ProcessMetrics)
}

// IsDeviceMonitoringEnabled returns false on non-Linux platforms.
func (e *ebpfMonitorImpl) IsDeviceMonitoringEnabled() bool { return false }

// GetKernelMetrics returns nil/nil on non-Linux platforms.
func (e *ebpfMonitorImpl) GetKernelMetrics() ([]gpumon.GPUKernelMetric, error) {
	return nil, nil
}

// GetCUDAUprobeStats returns an empty map on non-Linux platforms.
func (e *ebpfMonitorImpl) GetCUDAUprobeStats() map[uint32]*gpumon.CUDAProcessStats {
	return make(map[uint32]*gpumon.CUDAProcessStats)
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
