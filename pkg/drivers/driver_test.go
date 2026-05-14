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
 */

package drivers

import "testing"

// Phase 7 Wave-0 scaffolds per CONTEXT.md D-16.
// Each test is un-gated by the plan referenced in its Skip reason.

func TestDeviceDriverInterface(t *testing.T) {
	t.Skip("Phase 7 D-16 — un-gated by Plan 07-05 (pkg/drivers/nvidia/nvml_linux.go NVIDIADriver satisfies DeviceDriver core 5 methods per PLUG-01)")
}

func TestSubInterfaceAssertion(t *testing.T) {
	t.Skip("Phase 7 D-16 — un-gated by Plan 07-05 (NVIDIADriver satisfies DeviceThermals + DeviceECC + DeviceProcessMetrics; type-assertion gating per D-09)")
}

func TestDeviceInfoStatsMinimalFieldSet(t *testing.T) {
	t.Skip("Phase 7 D-16 — un-gated by Plan 07-05 (DeviceInfo/DeviceStats consumer-driven subset; round-trip from pkg/gpumon/types.go GPUMetrics)")
}
