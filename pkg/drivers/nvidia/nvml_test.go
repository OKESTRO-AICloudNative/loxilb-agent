//go:build linux

/*
 * Copyright (c) 2024-2026 LoxiLB Authors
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

import (
	"testing"

	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/drivers"
)

// Compile-time assertions that NVIDIADriver satisfies all 4 interfaces
// from pkg/drivers. PLUG-05 D-09 contract validator — NVIDIA is the
// implementation that proves the layered DeviceDriver design.
var (
	_ drivers.DeviceDriver         = (*NVIDIADriver)(nil)
	_ drivers.DeviceThermals       = (*NVIDIADriver)(nil)
	_ drivers.DeviceECC            = (*NVIDIADriver)(nil)
	_ drivers.DeviceProcessMetrics = (*NVIDIADriver)(nil)
)

// TestNVIDIADriverIntegration is the Phase 7 D-16 Wave-0 t.Skip scaffold
// for the NVML behavioral integration path. The compile-time `var _ =`
// assertions above prove the interface SHAPE; this scaffold reserves the
// slot for the behavioral test that exercises real NVML device reads.
// Mirrors the Plan 07-01 pkg/drivers/driver_test.go scaffold pattern
// (TestDeviceDriverInterface / TestSubInterfaceAssertion).
//
// Linux-gated because the NVML integration path it reserves is Linux-only
// (matches the //go:build linux tag on nvml_linux.go); a non-linux build
// sees nvml_stub.go with no integration scaffold needed.
func TestNVIDIADriverIntegration(t *testing.T) {
	t.Skip("Phase 7 D-16 — un-gated by Phase 9 TEST-06: NVML integration, requires real GPU hardware")
}
