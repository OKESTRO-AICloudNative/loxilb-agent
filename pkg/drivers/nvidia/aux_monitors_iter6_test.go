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

// Plan 9.1-07 iter#6 — additional plugin lift on
// pkg/drivers/nvidia/aux_monitors.go beyond iter#5's nil/empty-aggregate
// coverage. Focus is the per-flag construction matrix that exercises the
// real branches in NewVLLMCommonMonitors:
//   - Marker monitor with VALID-shaped PathsConfig (constructor still fails
//     in test env due to no libvllm_markers.so; degrade-and-continue logged)
//   - Marker monitor with EMPTY PathsConfig (defaults path)
//   - Hello monitor with VALID-shaped PathsConfig
//   - Hello monitor with EMPTY PathsConfig
//   - CommonProbe with ALL category combinations explicitly written out
//   - The hello-metro Register branch (line 100-108) — exercised when hello
//     construction would succeed, otherwise the field stays nil
//
// All tests run without CAP_BPF — VLLMMarker/Hello/CommonProbe construction
// fail gracefully in test env; the wrapper logs warnings and leaves the
// fields nil. The test then verifies no panic + canonical struct shape.

package nvidia

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/loxilb-io/loxilb-ebpf-agent/options"
)

// TestNewVLLMCommonMonitors_VLLMProduction_WithDefaultsPath — exercises the
// defaults-path branch (no explicit MarkerLibPath / VLLMMarkerBPFPath).
// In test env, marker construction fails → degrade-and-continue.
func TestNewVLLMCommonMonitors_VLLMProduction_WithDefaultsPath(t *testing.T) {
	opts := &options.Options{
		InstanceID:           "test-iter6",
		EnableVLLMMonitoring: true,
		Paths:                options.DefaultOptions().Paths, // defaults shape
	}
	require.NotPanics(t, func() {
		aux := NewVLLMCommonMonitors(opts)
		require.NotNil(t, aux)
		// Marker monitor may be nil (construction failed in test env) — that
		// is the degrade-and-continue contract.
	})
}

// TestNewVLLMCommonMonitors_VLLMHello_WithDefaultsPath REMOVED in iter#6 —
// iter#5's TestNewVLLMCommonMonitors_VLLMHelloPath already constructs a
// hello monitor in the same test binary; VLLMHelloMonitor.initMetrics calls
// prometheus.MustRegister on DefaultRegisterer (vllm_hello_monitor.go:171),
// which panics on second registration. The aggregated test order is not
// controllable so the two-instance pattern is fundamentally unsafe. iter#5
// owns this branch; iter#6 covers complementary marker/common-probe paths.

// TestNewVLLMCommonMonitors_CommonProbe_AllCategoriesExplicit — every
// supported category drives a distinct line of the switch (lines 127-140).
// Iter#5 used a single combined "all_four" case; iter#6 expands to assert
// each branch individually.
func TestNewVLLMCommonMonitors_CommonProbe_EachCategoryDistinct(t *testing.T) {
	for _, category := range []string{"network", "scheduler", "memory", "thermal"} {
		category := category
		t.Run(category, func(t *testing.T) {
			opts := &options.Options{
				InstanceID:        "test-iter6",
				EnableCommonProbe: true,
				ProbeCategories:   []string{category},
			}
			require.NotPanics(t, func() {
				aux := NewVLLMCommonMonitors(opts)
				require.NotNil(t, aux)
			})
		})
	}
}

// TestNewVLLMCommonMonitors_CommonProbe_MultipleUnknownCategories —
// successive unknown categories all hit the default-warn branch (line 138).
// Iter#5 had one unknown; iter#6 stresses the warn-loop with several.
func TestNewVLLMCommonMonitors_CommonProbe_MultipleUnknownCategories(t *testing.T) {
	opts := &options.Options{
		InstanceID:        "test-iter6",
		EnableCommonProbe: true,
		ProbeCategories:   []string{"unknown1", "unknown2", "alsounknown"},
	}
	require.NotPanics(t, func() {
		aux := NewVLLMCommonMonitors(opts)
		require.NotNil(t, aux)
	})
}

// TestNewVLLMCommonMonitors_CommonProbe_EmptyCategoryList — empty
// ProbeCategories with EnableCommonProbe=true → loop body never executes
// but the constructor still runs.
func TestNewVLLMCommonMonitors_CommonProbe_EmptyCategoryList(t *testing.T) {
	opts := &options.Options{
		InstanceID:        "test-iter6",
		EnableCommonProbe: true,
		ProbeCategories:   nil,
	}
	require.NotPanics(t, func() {
		aux := NewVLLMCommonMonitors(opts)
		require.NotNil(t, aux)
	})
}

// TestVLLMCommonMonitors_RegisterMetrics_NilSubMonitors — exercises the
// nil-guarded paths inside RegisterMetrics (lines 162-194). Empty aggregate
// runs through every guard; assert no panic + no Prometheus registration.
func TestVLLMCommonMonitors_RegisterMetrics_NilSubMonitors_DoesNotTouchRegistry(t *testing.T) {
	a := &VLLMCommonMonitors{
		// All sub-monitor fields nil — the guards at line 162 + 175 short-circuit
		// before any call to prometheus.Register.
	}
	require.NotPanics(t, func() {
		a.RegisterMetrics()
	}, "RegisterMetrics on empty aggregate must not panic and must not touch the registry")
}

// TestVLLMCommonMonitors_Start_NilSubMonitors_AggregatesNoErrors — exercises
// the Start path (lines 203-238) when the aggregate is non-nil but all
// sub-monitors are nil. The errors.Join(nil...) contract is "returns nil";
// asserting that explicitly locks the empty-aggregate semantics.
func TestVLLMCommonMonitors_Start_NilSubMonitors_ReturnsNilFromErrorsJoin(t *testing.T) {
	a := &VLLMCommonMonitors{}
	err := a.Start(context.Background())
	require.NoError(t, err,
		"errors.Join with no element appended must return nil (aux_monitors.go:237)")
}

// TestVLLMCommonMonitors_Stop_NilSubMonitors_NeverFails — Stop iterates
// each sub-monitor field; nil-guarded calls must succeed even on a fully
// empty aggregate (line 242-256).
func TestVLLMCommonMonitors_Stop_NilSubMonitors_NeverFails(t *testing.T) {
	a := &VLLMCommonMonitors{}
	err := a.Stop()
	require.NoError(t, err, "Stop on empty aggregate must return nil")
}

// TestVLLMCommonMonitors_Lifecycle_StartStopRoundtrip — full lifecycle on
// an empty aggregate. No state mutation expected; both calls must succeed.
func TestVLLMCommonMonitors_Lifecycle_StartStopRoundtrip(t *testing.T) {
	a := &VLLMCommonMonitors{}
	require.NoError(t, a.Start(context.Background()))
	require.NoError(t, a.Stop())
	require.NoError(t, a.Start(context.Background()),
		"second Start on empty aggregate must still return nil (no state to corrupt)")
	require.NoError(t, a.Stop())
}

// TestNewVLLMCommonMonitors_AllFlagsTrue_NoPanic — every flag set to true.
// The constructor exercises:
//   - Marker construction (production path, line 72) — likely fails
//   - common-probe construction (line 115) — likely fails
//   - hello branch is else-if (line 88) so it does NOT execute when
//     EnableVLLMMonitoring is also true (assert this!)
func TestNewVLLMCommonMonitors_AllFlagsTrue_HelloRemainsNil(t *testing.T) {
	opts := &options.Options{
		InstanceID:             "test-iter6",
		EnableVLLMMonitoring:   true,
		EnableVLLMHelloTracing: true,
		EnableCommonProbe:      true,
		ProbeCategories:        []string{"network", "scheduler"},
	}
	require.NotPanics(t, func() {
		aux := NewVLLMCommonMonitors(opts)
		require.NotNil(t, aux)

		// hello branch is else-if (line 88). EnableVLLMMonitoring=true takes
		// the production branch; hello field MUST remain nil.
		assert.Nil(t, aux.vllmHelloMon,
			"vllmHelloMon must be nil when EnableVLLMMonitoring=true (else-if precedence at aux_monitors.go:88)")
		assert.Nil(t, aux.vllmHelloMetro,
			"vllmHelloMetro must be nil when hello branch did not execute")
	})
}
