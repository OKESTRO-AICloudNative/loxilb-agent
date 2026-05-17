//go:build linux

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

// Plan 9.1-07 iter#5 — plugin coverage uplift for
// pkg/drivers/nvidia/aux_monitors.go.
//
// VLLMCommonMonitors aggregates 4 monitors (marker, hello, hello-metro,
// common-probe). All require real eBPF assets; the wrapper degrades silently
// when construction fails. We exercise:
//   1. Nil-receiver safety on all 4 lifecycle methods.
//   2. NewVLLMCommonMonitors with nil opts (early-return path).
//   3. The full opts flag matrix (4 combinations of EnableVLLMMonitoring +
//      EnableVLLMHelloTracing + EnableCommonProbe + ProbeCategories) — each
//      run asserts no panic + no abort. Failed sub-monitors stay nil per the
//      degrade-and-continue contract.
//   4. Start/Stop on an aggregate whose sub-monitors are all nil (the
//      RegisterMetrics + errors.Join paths must be exercised).
//
// All tests run without CAP_BPF.

package nvidia

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/loxilb-io/loxilb-ebpf-agent/options"
)

// TestVLLMCommonMonitors_NilReceiver — all 4 lifecycle methods must
// no-op safely on a nil receiver (the explicit nil guards at lines 62,
// 158-160, 203-205, 242-244 of aux_monitors.go).
func TestVLLMCommonMonitors_NilReceiver(t *testing.T) {
	var a *VLLMCommonMonitors // nil pointer

	require.NotPanics(t, func() {
		a.RegisterMetrics()
	}, "RegisterMetrics on nil receiver must not panic")

	require.NotPanics(t, func() {
		err := a.Start(context.Background())
		assert.NoError(t, err, "Start on nil receiver must return nil")
	})

	require.NotPanics(t, func() {
		err := a.Stop()
		assert.NoError(t, err, "Stop on nil receiver must return nil")
	})
}

// TestNewVLLMCommonMonitors_NilOpts — line 63-65: nil opts triggers the
// early-return path returning an empty aux struct (no monitors constructed).
func TestNewVLLMCommonMonitors_NilOpts(t *testing.T) {
	aux := NewVLLMCommonMonitors(nil)
	require.NotNil(t, aux, "must return a non-nil aggregate even for nil opts")
	assert.Nil(t, aux.vllmMarkerMon, "marker monitor must be nil")
	assert.Nil(t, aux.vllmHelloMon, "hello monitor must be nil")
	assert.Nil(t, aux.vllmHelloMetro, "hello metro must be nil")
	assert.Nil(t, aux.commonProbeMon, "common probe monitor must be nil")
}

// TestNewVLLMCommonMonitors_AllDisabled — when all enable flags are false,
// no monitor is constructed; the aggregate is empty but the function still
// runs through the debug-log + flag-check branches.
func TestNewVLLMCommonMonitors_AllDisabled(t *testing.T) {
	opts := &options.Options{
		InstanceID:             "test-host",
		EnableVLLMHelloTracing: false,
		EnableVLLMMonitoring:   false,
		EnableCommonProbe:      false,
	}
	aux := NewVLLMCommonMonitors(opts)
	require.NotNil(t, aux)
	assert.Nil(t, aux.vllmMarkerMon)
	assert.Nil(t, aux.vllmHelloMon)
	assert.Nil(t, aux.commonProbeMon)
}

// TestNewVLLMCommonMonitors_VLLMProductionPath — EnableVLLMMonitoring=true
// drives the marker-monitor construction branch (lines 72-87). The construction
// MAY fail in the test env (no libvllm_markers.so) and the wrapper logs a Warn
// and leaves the field nil. We assert: no panic + no abort.
func TestNewVLLMCommonMonitors_VLLMProductionPath(t *testing.T) {
	opts := &options.Options{
		InstanceID:           "test-host",
		EnableVLLMMonitoring: true,
		Paths: options.PathsConfig{
			VLLMMarkerBPFPath: "/nonexistent.bpf.o",
			MarkerLibPath:     "",
		},
	}
	require.NotPanics(t, func() {
		aux := NewVLLMCommonMonitors(opts)
		require.NotNil(t, aux)
		// Marker monitor MAY be nil if construction failed (degrade-and-continue).
	})
}

// TestNewVLLMCommonMonitors_VLLMHelloPath — EnableVLLMHelloTracing=true (and
// EnableVLLMMonitoring=false) drives the hello-monitor branch (lines 88-109).
// The hello-metro Register call (line 104) is also reached.
func TestNewVLLMCommonMonitors_VLLMHelloPath(t *testing.T) {
	opts := &options.Options{
		InstanceID:             "test-host",
		EnableVLLMHelloTracing: true,
		EnableVLLMMonitoring:   false,
		Paths: options.PathsConfig{
			VLLMHelloBPFPath: "/nonexistent.bpf.o",
			MarkerLibPath:    "",
		},
	}
	require.NotPanics(t, func() {
		_ = NewVLLMCommonMonitors(opts)
	})
}

// TestNewVLLMCommonMonitors_VLLMMonitoringTakesPrecedence — both flags set;
// production marker takes precedence over hello (else-if at line 88).
func TestNewVLLMCommonMonitors_VLLMMonitoringTakesPrecedence(t *testing.T) {
	opts := &options.Options{
		InstanceID:             "test-host",
		EnableVLLMMonitoring:   true,
		EnableVLLMHelloTracing: true, // should be ignored (else-if)
	}
	require.NotPanics(t, func() {
		aux := NewVLLMCommonMonitors(opts)
		require.NotNil(t, aux)
		// vllmHelloMon must always be nil when EnableVLLMMonitoring=true
		// (production path executed; hello branch is else-if).
		assert.Nil(t, aux.vllmHelloMon,
			"hello monitor must be nil when production monitoring is enabled (else-if precedence)")
	})
}

// TestNewVLLMCommonMonitors_CommonProbeAllCategories — EnableCommonProbe=true
// with each of the 5 category values (network/scheduler/memory/thermal/unknown)
// exercises the inner switch (lines 127-140).
func TestNewVLLMCommonMonitors_CommonProbeAllCategories(t *testing.T) {
	cases := []struct {
		name string
		cats []string
	}{
		{"network_only", []string{"network"}},
		{"scheduler_only", []string{"scheduler"}},
		{"memory_only", []string{"memory"}},
		{"thermal_only", []string{"thermal"}},
		{"all_four", []string{"network", "scheduler", "memory", "thermal"}},
		{"unknown_warns_only", []string{"unknown_xyz"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			opts := &options.Options{
				InstanceID:        "test-host",
				EnableCommonProbe: true,
				ProbeCategories:   tc.cats,
			}
			require.NotPanics(t, func() {
				_ = NewVLLMCommonMonitors(opts)
			}, "common-probe construction must not panic for cats=%v", tc.cats)
		})
	}
}

// TestVLLMCommonMonitors_EmptyAggregate_StartStop — Start/Stop on an
// aggregate whose all sub-monitor fields are nil should:
//   - Start: call RegisterMetrics (no-op), iterate no failures, return nil
//     from errors.Join.
//   - Stop:  iterate no monitors, return nil.
// This locks the canonical degrade-and-continue contract.
func TestVLLMCommonMonitors_EmptyAggregate_StartStop(t *testing.T) {
	a := &VLLMCommonMonitors{} // all fields nil

	require.NotPanics(t, func() {
		err := a.Start(context.Background())
		assert.NoError(t, err,
			"empty aggregate Start must return nil from errors.Join (no failures to join)")
	})

	require.NotPanics(t, func() {
		err := a.Stop()
		assert.NoError(t, err, "empty aggregate Stop must return nil")
	})

	require.NotPanics(t, func() {
		a.RegisterMetrics() // also safe on empty aggregate
	})
}
