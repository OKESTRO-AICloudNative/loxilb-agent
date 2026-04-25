//go:build linux
// +build linux

/*
 * Copyright (c) 2024-2026 loxilb-io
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

package gpumon

import (
	"testing"
)

// TestUpdateKernelMetricsHistogram (METRICS-01a) — asserts kernel_execution_time_seconds
// histogram records exec-time observation per fabricated GPUKernelMetric using the
// {pid, kernel_name} label schema (D-10). Fake-feeder fills isolated registry via the
// ensureKernelExporter(t) helper landed in Plan 04. Scaffold from 02.1-VALIDATION.md §Wave 0.
func TestUpdateKernelMetricsHistogram(t *testing.T) {
	t.Skip("METRICS-01a scaffold — un-gated by Plan 04 (GetKernelMetrics wiring)")
}

// TestExecCountGauge (METRICS-01b) — asserts kernel_thread_execution_count gauge
// matches GPUKernelMetric.CallCount per (pid, kernel_name) label pair (D-11).
func TestExecCountGauge(t *testing.T) {
	t.Skip("METRICS-01b scaffold — un-gated by Plan 04 (GetKernelMetrics wiring)")
}

// TestExitTimeGauge (METRICS-01c) — asserts kernel_thread_exit_time_ns gauge
// matches GPUKernelMetric.LastExitTimeNs per (pid, kernel_name) label pair (D-11).
// LastExitTimeNs is the new field added to GPUKernelMetric by Plan 02.
func TestExitTimeGauge(t *testing.T) {
	t.Skip("METRICS-01c scaffold — un-gated by Plan 04 (GetKernelMetrics wiring)")
}

// TestDeviceMonitoringEnabledHonest (METRICS-01d) — table-driven asserting
// device_monitoring_enabled gauge is 0 when no launch or no sync uprobes attached,
// 1 when >=1 of each attached (D-07).
func TestDeviceMonitoringEnabledHonest(t *testing.T) {
	t.Skip("METRICS-01d scaffold — un-gated by Plan 04 (IsDeviceMonitoringEnabled wiring)")
}

// TestTTLDropIncrementsCollectionErrors (D-04) — asserts agentCollectionErrors
// {collector="cuda_exec_time"} increments by 1 per unpaired launch dropped after
// PendingTTL; no fake histogram sample is emitted for dropped launches.
func TestTTLDropIncrementsCollectionErrors(t *testing.T) {
	t.Skip("D-04 TTL drop scaffold — un-gated by Plan 04 (drainPendingLaunches wiring)")
}
