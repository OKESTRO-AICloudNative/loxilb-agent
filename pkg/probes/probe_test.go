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

package probes

// Phase 7 Wave-0 probe-interface scaffolds per CONTEXT.md D-16.
//
// Plan 07-03 promoted the Sink/errgroup contract tests into
// registry_test.go (TestProbeStartAllErrgroupJoin is now un-gated there;
// TestSinkContract, TestSinkContextCancel, TestSinkPushSemantics and
// TestErrgroupShutdown stay t.Skip there, un-gated by Plans 07-04/07-09).
// This file is intentionally left with no test functions — the Wave-0
// scaffolds it originally carried were moved, not deleted, to keep a
// single owner for the ProbeProvider/Sink contract tests.
