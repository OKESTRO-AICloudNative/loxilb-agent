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

// Phase 7 PLUG-05 Plan B (D-04 / D-14) — relocated from pkg/gpumon/types_stub.go.
// package rename gpumon -> nvidia. Phase 4 STUB-01 paired-file invariant: this
// is the non-linux half of the types_{linux,stub}.go set.
//
// The pre-move NewEBPFMonitor dispatcher that lived here returned the
// now-deleted mockEBPFMonitor (the EBPFMonitor interface is DELETED per D-13).
// Plan B's NewEBPFMonitor in gpuebpf_stub.go already returns the concrete
// non-linux *ebpfMonitorImpl stub directly — so this wrapper was a Rule 3
// duplicate symbol and is DELETED. main.go calls nvidia.NewEBPFMonitor(opts)
// directly on every platform.
//
// NewNVMLMonitor was already DELETED in Phase 7 PLUG-05 Plan A (D-13).
package nvidia
