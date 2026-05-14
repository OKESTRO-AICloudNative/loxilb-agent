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

// Package drivers defines the DeviceDriver plugin contract used by
// pkg/gpumon's orchestrator to consume vendor-specific GPU hardware
// abstractions. NVIDIA NVML is the first implementation
// (pkg/drivers/nvidia/, landed in Plan 07-05); AMD ROCm and Intel
// Level-Zero are anchored as placeholder packages (Plan 07-08) for v2
// (HW-01/02/03).
//
// Phase 7 PLUG-01/PLUG-03/PLUG-04 — see
// .planning/phases/07-plugin-architecture/.
package drivers
