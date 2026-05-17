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

// Plan 9.1-07 iter#5 — export coverage uplift for the GPUMonitor builder
// methods at pkg/gpumon/monitor.go lines 141-178:
//
//   - UseErrgroup(*errgroup.Group)
//   - UseEBPFMonitor(ebpfKernelMonitor)
//   - UseAuxMonitors(auxMonitors)
//   - UseDriversRegistry(*drivers.Registry)
//   - UseProbesRegistry(*probes.Registry)
//   - GetExporter() *prometheusExporterImpl
//
// All five Use* methods are simple setters with no side-effects; the test
// asserts field state after assignment. GetExporter is a typed accessor;
// it returns nil when the exporter is a mock, else the concrete impl.
//
// These methods are part of the main.go wiring contract and MUST be covered
// to lock the public API surface. Build tag is omitted so the file compiles
// on both Linux and Darwin (no platform-specific dependencies).

package gpumon

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"

	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/drivers"
	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/probes"
)

// TestGPUMonitor_UseErrgroup_SetsField — assigns and clears the errgroup pointer.
func TestGPUMonitor_UseErrgroup_SetsField(t *testing.T) {
	g := &GPUMonitor{}
	eg, _ := errgroup.WithContext(context.Background())

	g.UseErrgroup(eg)
	assert.Same(t, eg, g.eg, "UseErrgroup must assign the pointer")

	g.UseErrgroup(nil)
	assert.Nil(t, g.eg, "nil UseErrgroup must clear the wiring")
}

// fakeEBPFKernelMonitor satisfies the ebpfKernelMonitor structural
// interface (declared in monitor.go) with no-op implementations. We use it
// to verify UseEBPFMonitor stores the injected value verbatim.
type fakeEBPFKernelMonitor struct {
	stopped bool
}

func (f *fakeEBPFKernelMonitor) Start(ctx context.Context) error          { return nil }
func (f *fakeEBPFKernelMonitor) Stop() error                              { f.stopped = true; return nil }
func (f *fakeEBPFKernelMonitor) GetProcessStats() map[uint32]*ProcessMetrics { return nil }
func (f *fakeEBPFKernelMonitor) IsDeviceMonitoringEnabled() bool          { return false }
func (f *fakeEBPFKernelMonitor) GetKernelMetrics() ([]GPUKernelMetric, error) {
	return nil, nil
}
func (f *fakeEBPFKernelMonitor) GetCUDAUprobeStats() map[uint32]*CUDAProcessStats {
	return nil
}

// TestGPUMonitor_UseEBPFMonitor_StoresInjection — UseEBPFMonitor must store
// the interface value; nil clears it.
func TestGPUMonitor_UseEBPFMonitor_StoresInjection(t *testing.T) {
	g := &GPUMonitor{}
	f := &fakeEBPFKernelMonitor{}

	g.UseEBPFMonitor(f)
	require.NotNil(t, g.ebpfMon)
	// Interface-equality: stored value must satisfy the interface.
	assert.Equal(t, f, g.ebpfMon)

	g.UseEBPFMonitor(nil)
	assert.Nil(t, g.ebpfMon, "nil UseEBPFMonitor must clear the wiring")
}

// fakeAuxMonitors satisfies the auxMonitors structural interface.
type fakeAuxMonitors struct {
	startCalls int
	stopCalls  int
}

func (f *fakeAuxMonitors) Start(ctx context.Context) error {
	f.startCalls++
	return nil
}
func (f *fakeAuxMonitors) Stop() error { f.stopCalls++; return nil }

// TestGPUMonitor_UseAuxMonitors_StoresInjection — UseAuxMonitors must store
// the interface value; nil clears it.
func TestGPUMonitor_UseAuxMonitors_StoresInjection(t *testing.T) {
	g := &GPUMonitor{}
	f := &fakeAuxMonitors{}

	g.UseAuxMonitors(f)
	require.NotNil(t, g.auxMon)
	assert.Equal(t, f, g.auxMon)

	g.UseAuxMonitors(nil)
	assert.Nil(t, g.auxMon, "nil UseAuxMonitors must clear the wiring")
}

// TestGPUMonitor_UseDriversRegistry_StoresPointer — the registry pointer
// is stored verbatim; nil clears the field.
func TestGPUMonitor_UseDriversRegistry_StoresPointer(t *testing.T) {
	g := &GPUMonitor{}
	r := drivers.NewRegistry()

	g.UseDriversRegistry(r)
	assert.Same(t, r, g.driversReg, "drivers registry pointer must be stored")

	g.UseDriversRegistry(nil)
	assert.Nil(t, g.driversReg, "nil UseDriversRegistry must clear the wiring")
}

// TestGPUMonitor_UseProbesRegistry_StoresPointer — analog for the probes
// registry setter.
func TestGPUMonitor_UseProbesRegistry_StoresPointer(t *testing.T) {
	g := &GPUMonitor{}
	r := probes.NewRegistry()

	g.UseProbesRegistry(r)
	assert.Same(t, r, g.probesReg, "probes registry pointer must be stored")

	g.UseProbesRegistry(nil)
	assert.Nil(t, g.probesReg, "nil UseProbesRegistry must clear the wiring")
}

// TestGPUMonitor_GetExporter_NilOnMock — when monitor.exporter is a mock,
// GetExporter returns nil (the type-assertion to *prometheusExporterImpl
// fails on the mock type).
func TestGPUMonitor_GetExporter_NilOnMock(t *testing.T) {
	g := &GPUMonitor{
		exporter: &mockPrometheusExporter{},
	}
	got := g.GetExporter()
	assert.Nil(t, got, "GetExporter must return nil when exporter is not the real impl")
}

// TestGPUMonitor_GetExporter_ZeroExporter_Nil — a zero-value GPUMonitor with
// nil exporter must return nil (no panic on the type assertion).
func TestGPUMonitor_GetExporter_ZeroExporter_Nil(t *testing.T) {
	g := &GPUMonitor{}
	got := g.GetExporter()
	assert.Nil(t, got, "GetExporter on zero-value monitor must return nil")
}
