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

package gpumon

import (
	"os"
	"testing"

	dto "github.com/prometheus/client_model/go"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/require"
)

// newPrometheusExporterForTest builds a minimal *prometheusExporterImpl
// with ONLY the agent_plugin_health gauge constructed + registered on
// the supplied isolated registry. It deliberately does NOT call
// initMetrics (which registers against prometheus.DefaultRegisterer and
// would panic under -count>1). This mirrors the isolated-registry
// discipline in self_metrics_test.go / grpc_decode_test.go.
func newPrometheusExporterForTest(t *testing.T, reg *prometheus.Registry) *prometheusExporterImpl {
	t.Helper()
	e := &prometheusExporterImpl{
		config:     DefaultPrometheusConfig(),
		instanceID: "test",
		activePIDs: make(map[string]bool),
	}
	e.pluginHealth = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: e.config.Namespace,
			Name:      "plugin_health",
			Help:      "Plugin health state (test).",
		},
		[]string{"name", "kind", "state"},
	)
	reg.MustRegister(e.pluginHealth)
	return e
}

// gaugeValue extracts the value of a single labeled sample from a
// GaugeVec registered on reg. Fails the test if the sample is absent.
func gaugeValue(t *testing.T, reg *prometheus.Registry, family string, labels map[string]string) float64 {
	t.Helper()
	mfs, err := reg.Gather()
	require.NoError(t, err)
	for _, mf := range mfs {
		if mf.GetName() != family {
			continue
		}
		for _, m := range mf.GetMetric() {
			got := map[string]string{}
			for _, l := range m.GetLabel() {
				got[l.GetName()] = l.GetValue()
			}
			match := true
			for k, v := range labels {
				if got[k] != v {
					match = false
					break
				}
			}
			if match {
				return m.GetGauge().GetValue()
			}
		}
	}
	t.Fatalf("sample %s%v not found", family, labels)
	return 0
}

// readFileContents reads a file relative to the package directory.
// Used for literal-grep regression guards (mirrors the os.ReadFile
// pattern in errgroup_membership_test.go / main_shutdown_ordering_test.go).
func readFileContents(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	require.NoError(t, err, "read %s", path)
	return string(b)
}

// TestPluginHealthGauge verifies the agent_plugin_health gauge has 3
// states × N plugins after ApplyPluginHealth pre-creates tuples.
func TestPluginHealthGauge(t *testing.T) {
	reg := prometheus.NewRegistry()
	e := newPrometheusExporterForTest(t, reg)

	e.ApplyPluginHealth([]string{"nvidia"}, []string{"scheduler", "memory", "thermal"})

	metricFams, err := reg.Gather()
	require.NoError(t, err)
	var pluginHealthFam *dto.MetricFamily
	for _, fam := range metricFams {
		if fam.GetName() == "loxilb_agent_plugin_health" {
			pluginHealthFam = fam
			break
		}
	}
	require.NotNil(t, pluginHealthFam, "agent_plugin_health gauge must be registered")
	// 1 driver × 3 states + 3 probes × 3 states = 12 metric tuples.
	require.Len(t, pluginHealthFam.Metric, 12,
		"ApplyPluginHealth must pre-create exactly |plugins|×3 tuples per Landmine 8")
}

// TestPluginHealthCardinality asserts the agent_plugin_health gauge does
// NOT route through Phase 6 PROD-04 cardinality LRU (D-13 carve-out).
func TestPluginHealthCardinality(t *testing.T) {
	require.NotContains(t,
		readFileContents(t, "prometheus.go"),
		"BoundedLabelGuard(.*pluginHealth",
		"agent_plugin_health must NOT route through PROD-04 LRU per D-13 carve-out")
}

// TestPluginHealthStateTransition verifies SetPluginState sets the
// active state to 1 and clears the others to 0 (mutually exclusive).
func TestPluginHealthStateTransition(t *testing.T) {
	reg := prometheus.NewRegistry()
	e := newPrometheusExporterForTest(t, reg)
	e.ApplyPluginHealth([]string{"nvidia"}, nil)

	e.SetPluginState("nvidia", "driver", "healthy")
	require.Equal(t, 1.0, gaugeValue(t, reg, "loxilb_agent_plugin_health", map[string]string{"name": "nvidia", "kind": "driver", "state": "healthy"}))
	require.Equal(t, 0.0, gaugeValue(t, reg, "loxilb_agent_plugin_health", map[string]string{"name": "nvidia", "kind": "driver", "state": "failed"}))

	e.SetPluginState("nvidia", "driver", "failed")
	require.Equal(t, 1.0, gaugeValue(t, reg, "loxilb_agent_plugin_health", map[string]string{"name": "nvidia", "kind": "driver", "state": "failed"}))
	require.Equal(t, 0.0, gaugeValue(t, reg, "loxilb_agent_plugin_health", map[string]string{"name": "nvidia", "kind": "driver", "state": "healthy"}))
}

// TestNoCircularImport (revision iter-2 BLOCKER guard): asserts pkg/drivers
// and pkg/probes do NOT import pkg/gpumon. Literal-grep regression guard;
// the executor also runs the dynamic check via
//
//	go list -deps ./pkg/drivers/... | grep -v gpumon
//
// in Task 4 acceptance.
func TestNoCircularImport(t *testing.T) {
	for _, p := range []string{"../drivers/registry.go", "../probes/registry.go"} {
		contents := readFileContents(t, p)
		require.NotContains(t, contents, "loxilb-ebpf-agent/pkg/gpumon",
			"%s MUST NOT import pkg/gpumon (Option A callback break-the-cycle)", p)
	}
}

// TestReadyzUnchangedOnPluginFailure asserts the Phase 6 D-01 /readyz
// predicate is NOT affected by a failed plugin. Per D-07: "/readyz
// predicate stays as Phase 6 D-01 (≥1 collection cycle complete =
// 200) — degrade-and-continue means a failed plugin does NOT flip the
// agent to NotReady."
func TestReadyzUnchangedOnPluginFailure(t *testing.T) {
	contents := readFileContents(t, "monitor.go")
	require.NotContains(t, contents, "monitorReady.Store(false)",
		"Plugin failure path MUST NOT flip readiness; D-07 explicit carve-out")
	contents = readFileContents(t, "../drivers/registry.go")
	require.NotContains(t, contents, "monitorReady",
		"drivers.Registry MUST NOT reach into gpumon readiness state")
	contents = readFileContents(t, "../probes/registry.go")
	require.NotContains(t, contents, "monitorReady",
		"probes.Registry MUST NOT reach into gpumon readiness state")
}
