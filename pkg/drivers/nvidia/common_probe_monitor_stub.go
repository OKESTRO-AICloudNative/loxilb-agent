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
 *
 * Non-Linux stub for the Tier 1 Common Probe Monitor. The real implementation
 * lives in common_probe_monitor_wrapper.go (//go:build linux). The macOS dev
 * build only needs enough surface to compile pkg/drivers/nvidia without
 * pulling in the kernel-only commonmon package.
 *
 * Phase 7 PLUG-05 Plan C (D-04): relocated from pkg/gpumon/ to
 * pkg/drivers/nvidia/ as the STUB-01 paired counterpart of
 * common_probe_monitor_wrapper.go.
 */

package nvidia

import (
	"context"
	"fmt"
	"time"

	"github.com/loxilb-io/loxilb-ebpf-agent/options"
	"github.com/prometheus/client_golang/prometheus"
)

// CommonProbeMonitorConfig stub mirrors the fields used by gpumon.NewGPUMonitor.
type CommonProbeMonitorConfig struct {
	EnableNetwork      bool
	EnableScheduler    bool
	EnableMemory       bool
	EnableThermal      bool
	PIDs               []uint32
	RingBufferSizeMB   int
	EventChannelSize   int
	SafetyRateLimit    int
	SafetyCooldown     time.Duration
	MetricsNamespace   string
	NetworkKprobePath  string
	NetworkSockopsPath string
}

// CommonProbeMonitor stub.
type CommonProbeMonitor struct{}

// NewCommonProbeMonitor returns an error on non-Linux platforms; the kernel
// probe surface depends on libbpf which is Linux-only.
func NewCommonProbeMonitor(config *CommonProbeMonitorConfig, opts *options.Options) (*CommonProbeMonitor, error) {
	return nil, fmt.Errorf("Common Probe monitor not supported on non-Linux platforms")
}

// Start is a no-op on non-Linux.
func (c *CommonProbeMonitor) Start(ctx context.Context) error {
	return fmt.Errorf("not supported on non-Linux platforms")
}

// Stop is a no-op on non-Linux.
func (c *CommonProbeMonitor) Stop(ctx context.Context) error {
	return nil
}

// Close is a no-op on non-Linux.
func (c *CommonProbeMonitor) Close(ctx context.Context) error {
	return nil
}

// GetMetrics returns nil on non-Linux (no Prometheus collectors to register).
func (c *CommonProbeMonitor) GetMetrics() []prometheus.Collector {
	return nil
}

// GetStats returns an empty map on non-Linux.
func (c *CommonProbeMonitor) GetStats() map[string]interface{} {
	return map[string]interface{}{}
}

// UpdatePIDFilter is a no-op on non-Linux.
func (c *CommonProbeMonitor) UpdatePIDFilter(pids []uint32) error {
	return fmt.Errorf("not supported on non-Linux platforms")
}
