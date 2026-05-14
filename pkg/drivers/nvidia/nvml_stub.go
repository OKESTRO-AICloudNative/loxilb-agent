//go:build !linux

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

package nvidia

// Phase 7 PLUG-05 Plan A (D-04 / D-14) — relocated from pkg/gpumon/nvml_stub.go.
// Phase 4 STUB-01 paired-file invariant: this non-linux stub carries the
// identical exported signatures to nvml_linux.go (NVMLConfig, DefaultNVMLConfig,
// NewNVMLMonitorReal). The orchestrator-shared SimpleHealthScoreConfig /
// CalculateHealthScore symbols stay in pkg/gpumon (D-04 forbids touching the
// TEST-00 golden-path scoring contract) — they are NOT part of this package.

import (
	"context"
	"fmt"
	"runtime"
	"time"

	gpumon "github.com/loxilb-io/loxilb-ebpf-agent/pkg/gpumon"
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

// nvmlMonitorImpl is the non-Linux stub of the internal NVML access surface.
// Phase 4 STUB-01: identical type name to the linux pair so NewNVMLMonitorReal
// shares an exported signature across both build tags. All methods are no-ops
// or runtime.GOOS-aware errors; the NVIDIADriver adapter (driver.go) wraps it
// and the orchestrator's degrade-and-continue path (D-06) handles the failure.
type nvmlMonitorImpl struct{}

// NewNVMLMonitorReal returns a stub monitor on non-Linux platforms. Phase 7
// D-13: returns the concrete *nvmlMonitorImpl (the NVMLMonitor interface is
// deleted). The driver wraps it; Initialize surfaces the unsupported-platform
// error so the orchestrator marks the plugin failed (degrade-and-continue).
func NewNVMLMonitorReal(config *NVMLConfig) (*nvmlMonitorImpl, error) {
	return &nvmlMonitorImpl{}, nil
}

// Start returns an unsupported-platform error (Phase 3 DEP-01 D-06 path).
func (n *nvmlMonitorImpl) Start(ctx context.Context) error {
	return fmt.Errorf("NVML monitoring not supported on %s", runtime.GOOS)
}

// Stop is a no-op on non-Linux platforms.
func (n *nvmlMonitorImpl) Stop() error { return nil }

// GetDeviceStats returns an empty map on non-Linux platforms.
func (n *nvmlMonitorImpl) GetDeviceStats() map[int]*gpumon.GPUMetrics {
	return map[int]*gpumon.GPUMetrics{}
}

// GetDeviceCount returns 0 on non-Linux platforms.
func (n *nvmlMonitorImpl) GetDeviceCount() int { return 0 }

// GetProcessMetrics returns an empty map on non-Linux platforms.
func (n *nvmlMonitorImpl) GetProcessMetrics() map[uint32]*gpumon.ProcessMetrics {
	return map[uint32]*gpumon.ProcessMetrics{}
}

// SetPollingInterval is a no-op on non-Linux platforms (CONF-06 SIGHUP path).
func (n *nvmlMonitorImpl) SetPollingInterval(d time.Duration) {}
