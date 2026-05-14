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

// Package thermal implements MON-03: a self-contained ProbeProvider for
// kernel thermal-pressure events. Reuses gpu-ebpf/headers/tier1_thermal.bpf.h
// for event type + map definitions; ships thermal.bpf.c as the program
// source.
//
// Phase 7 D-03: the probe package owns its own .bpf.c + attach logic +
// Prometheus collectors with bounded cardinality (Phase 6 PROD-04).
// Push model per D-10 (the probe owns a ringbuf goroutine; emits to
// Sink.Emit; the goroutine joins the parent errgroup via
// probes.Registry.StartAll).
//
// Security: loading the BPF object requires CAP_BPF (or root). The
// non-Linux build (thermal_stub.go) is a no-op that returns a
// runtime.GOOS-aware error from LoadProbes so the orchestrator's
// degrade-and-continue path (D-06) marks it failed cleanly. The
// integration test that attaches the probe on a real kernel is
// deferred to the Phase 9 TEST-06 manual-only suite.
package thermal
