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

// Package amd is a placeholder for the AMD ROCm driver implementation.
//
// Phase 7 (PLUG-06) anchors the import path so future v2 work
// (REQUIREMENTS HW-01) can land an AMD DeviceDriver via a single new
// file in this package without changing the import path or registry
// contract.
//
// To implement: provide a type implementing
// github.com/loxilb-io/loxilb-ebpf-agent/pkg/drivers.DeviceDriver
// (plus any optional sub-interfaces — DeviceThermals, DeviceECC,
// DeviceProcessMetrics) and call drivers.Register("amd", New(opts))
// from main.go.
//
// Per Phase 7 RESEARCH §5: this file is documentation only. No
// exported symbols, no func init(), no stub New() — the latter
// would mislead future implementers into thinking the package is
// partially implemented.
package amd
