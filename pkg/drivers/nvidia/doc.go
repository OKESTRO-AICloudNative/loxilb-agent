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

// Package nvidia implements the DeviceDriver contract from
// pkg/drivers for NVIDIA hardware. Uses github.com/NVIDIA/go-nvml
// for runtime NVML access (Phase 3 DEP-01 D-02 graceful-boot
// preserved; libnvidia-ml.so absence emits one-shot slog.Warn and
// returns deviceCount=0 cleanly).
//
// NVIDIADriver implements all 4 interfaces from pkg/drivers:
// DeviceDriver (5 core methods), DeviceThermals, DeviceECC, and
// DeviceProcessMetrics. This is the contract-validator implementation
// per D-09; future v2 drivers (AMD/Intel) cherry-pick the sub-
// interfaces they support.
//
// Phase 7 PLUG-05 Plan A — NVML files moved from pkg/gpumon/. CUDA
// uprobe files arrive in Plan 07-06 (Plan B); vLLM monitor wrappers
// in Plan 07-07 (Plan C).
//
// Internal layout is FLAT (07-RESEARCH §2 — no sub-dirs): nvml_linux.go
// / nvml_stub.go carry the platform-split internal NVML access surface
// (the nvmlMonitorImpl type); driver.go carries the NVIDIADriver adapter
// that wraps it and implements the pkg/drivers interfaces.
package nvidia
