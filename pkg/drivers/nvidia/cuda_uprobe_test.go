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

//go:build linux

package nvidia

import "testing"

// TestCUDAUprobeIntegration is the Phase 7 D-16 Wave-0 t.Skip scaffold
// for the CUDA uprobe behavioral attach path. The CUDA uprobe code
// (cuda_uprobe.go + gpuebpf_linux.go) moves into this package in Task 2;
// this scaffold reserves the slot for the behavioral test that
// exercises a real uprobe attach against libcudart. Mirrors the Plan
// 07-05 nvml_test.go scaffold pattern (TestNVIDIADriverIntegration)
// and the Plan 07-01 driver_test.go convention.
//
// Un-gated by Phase 9 TEST-06 (plugin lifecycle integration tests).
func TestCUDAUprobeIntegration(t *testing.T) {
	t.Skip("Phase 7 D-16 — un-gated by Phase 9 TEST-06: CUDA uprobe attach, requires CAP_BPF + Linux + NVIDIA driver")
}
