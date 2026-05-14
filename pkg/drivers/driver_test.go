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

// Phase 7 Wave-0 driver-interface scaffolds per CONTEXT.md D-16.
//
// Plan 07-03 promoted the registry/interface tests into registry_test.go
// (TestDeviceDriverInterface is now un-gated there; TestSubInterfaceAssertion
// and TestDeviceInfoStatsMinimalFieldSet stay t.Skip there, un-gated by
// Plan 07-05). This file is intentionally left with no test functions —
// the Wave-0 scaffolds it originally carried were moved, not deleted, to
// keep a single owner for the DeviceDriver contract tests.
