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

import "context"

// DeviceInfo is the static hardware identity returned by GetDeviceInfo.
// Consumer-driven minimal subset of pkg/gpumon/types.go GPUMetrics that
// pkg/gpumon/{prometheus,grpc,health_score}.go reads at device-info time
// (vs. per-poll). Plan 07-05 maps NVIDIA NVML onto these.
type DeviceInfo struct {
	Index   int
	UUID    string
	Name    string
	PCIeBus string
}

// DeviceStats is the per-poll hardware snapshot returned by
// GetDeviceStats. Per-pid metrics live in DeviceProcessMetrics, per-
// thermal state in DeviceThermals, per-ECC state in DeviceECC.
//
// Field set is the orchestrator-consumed subset of GPUMetrics. Health
// score (pkg/gpumon/health_score.go) consumes Temperature + MemoryUsed/
// MemoryTotal + GPUUtilization for the always-on terms; SMClock /
// MemClock are forwarded via DeviceThermals.GetThrottlingState() so
// they are NOT duplicated here.
type DeviceStats struct {
	Temperature       uint32
	PowerUsage        uint32
	MemoryUsed        uint64
	MemoryTotal       uint64
	MemoryFree        uint64
	GPUUtilization    uint32
	MemoryUtilization uint32
	SMClock           uint32
	MemClock          uint32
}

// ProcessMetrics is per-process GPU usage from DeviceProcessMetrics.
// Mirrors pkg/gpumon/types.go ProcessMetrics field set so Plan 07-05's
// NVIDIA implementation maps 1:1 without conversion churn.
type ProcessMetrics struct {
	PID             uint32
	Name            string
	GPUMemAllocated uint64
	KernelLaunches  uint64
}

// ThrottlingState is returned by DeviceThermals.GetThrottlingState.
// Mirrors the bool+clock-pair shape currently surfaced by NVIDIA via
// pkg/gpumon/nvml_linux.go throttle reasons.
type ThrottlingState struct {
	IsThrottling bool
	ClockSM      uint32
	ClockMemory  uint32
}

// ECCStats is returned by DeviceECC.GetECCErrors.
type ECCStats struct {
	CorrectedErrors   uint64
	UncorrectedErrors uint64
}

// DeviceDriver is the contract every vendor driver MUST implement.
// Core 5 methods per PLUG-01 (REQUIREMENTS.md) and D-09 in
// .planning/phases/07-plugin-architecture/07-CONTEXT.md.
//
// Each driver MAY additionally implement DeviceThermals / DeviceECC /
// DeviceProcessMetrics; core consumers (pkg/gpumon/health_score.go,
// pkg/gpumon/prometheus.go, pkg/gpumon/grpc.go) type-assert to gate
// vendor-specific behavior (D-09 layered design; Go-idiomatic per
// io.Reader/io.ReaderAt). Renormalization formula
// W'[t] = W[t]/Σ_active is documented in pkg/gpumon/health_score.go
// per D-15 (Plan 07-04 wires the type-assertion gates;
// Plan 07-05 lands NVIDIADriver implementing all 3 sub-interfaces).
type DeviceDriver interface {
	Initialize(ctx context.Context) error
	GetDeviceCount() (int, error)
	GetDeviceInfo(deviceID int) (*DeviceInfo, error)
	GetDeviceStats(deviceID int) (*DeviceStats, error)
	Shutdown(ctx context.Context) error
}

// DeviceThermals is the optional sub-interface for drivers that expose
// hardware throttling state. NVIDIA implements this (Plan 07-05).
// pkg/gpumon/health_score.go gates the 15% throttling weight on this
// assertion per D-15.
type DeviceThermals interface {
	GetThrottlingState(deviceID int) (*ThrottlingState, error)
}

// DeviceECC is the optional sub-interface for drivers that expose ECC
// error counts. NVIDIA implements this (Plan 07-05).
// pkg/gpumon/health_score.go gates the 10% ECC weight on this
// assertion per D-15.
type DeviceECC interface {
	GetECCErrors(deviceID int) (*ECCStats, error)
}

// DeviceProcessMetrics is the optional sub-interface for drivers that
// expose per-process GPU usage. NVIDIA implements this (Plan 07-05).
type DeviceProcessMetrics interface {
	GetProcessMetrics() (map[uint32]*ProcessMetrics, error)
}
