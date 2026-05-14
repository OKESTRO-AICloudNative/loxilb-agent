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

// Package probes defines the ProbeProvider plugin contract used by the
// gpumon orchestrator to consume kernel-side observers (kprobes,
// uprobes, tracepoints). Scheduler/memory/thermal reference
// implementations land in pkg/probes/{scheduler,memory,thermal}/
// (Plans 07-09/10/11). Network probe slot is reserved (deferred to
// Phase 7.x per RESEARCH §pkg/commonmon network relocation verdict).
//
// The push model: each probe owns a ringbuf goroutine, decodes events,
// and calls Sink.Emit per event. Probe goroutines join the parent
// errgroup at registration time (Phase 3 DEP-03 D-06 + Phase 6
// PROD-01 D-13 10s shutdown applies).
//
// Phase 7 PLUG-02/PLUG-03/PLUG-04 — see
// .planning/phases/07-plugin-architecture/.
package probes
