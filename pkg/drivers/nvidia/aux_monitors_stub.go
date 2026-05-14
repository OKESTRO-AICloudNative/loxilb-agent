//go:build !linux

/*
 * aux_monitors_stub.go: non-Linux stub for NVIDIA-internal auxiliary monitors.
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
 * Non-Linux stub for VLLMCommonMonitors. The real implementation lives in
 * aux_monitors.go (//go:build linux). The macOS dev build only needs enough
 * surface to compile pkg/drivers/nvidia + main.go. Every exported method
 * signature here mirrors the Linux side exactly (BUG-04 / D-18 / STUB-01).
 *
 * Phase 7 PLUG-05 Plan C (D-04): paired STUB-01 counterpart of aux_monitors.go.
 */

package nvidia

import (
	"context"

	"github.com/loxilb-io/loxilb-ebpf-agent/options"
)

// VLLMCommonMonitors stub — zero-value struct on non-Linux. The vLLM
// uprobe + common-probe kernel surface depends on libbpf/libgpudp.a which
// is Linux-only.
type VLLMCommonMonitors struct{}

// NewVLLMCommonMonitors stub — returns an empty aggregator on non-Linux.
// main.go can still construct + inject it; Start/Stop are no-ops.
func NewVLLMCommonMonitors(opts *options.Options) *VLLMCommonMonitors {
	return &VLLMCommonMonitors{}
}

// RegisterMetrics — no-op on non-Linux (no kernel collectors to register).
func (a *VLLMCommonMonitors) RegisterMetrics() {}

// Start — idempotent no-op on non-Linux.
func (a *VLLMCommonMonitors) Start(ctx context.Context) error { return nil }

// Stop — idempotent no-op on non-Linux.
func (a *VLLMCommonMonitors) Stop() error { return nil }
