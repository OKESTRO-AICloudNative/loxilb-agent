/*
 * Copyright (c) 2024 loxilb-io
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
	"fmt"
	"runtime"
	"runtime/debug"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
)

// PROD-03 / Phase 6 D-10 + D-11.
//
// This file owns three new self-metrics + the typed-enum recordError helper.
// It mirrors pkg/gpumon/prometheus.go's apiDecodeErrors singleton pattern
// (BUG-06 D-05 single-install lineage / Phase 2 D-05).
//
// Three metrics registered here on the existing :9090/metrics surface:
//
//   - loxilb_agent_build_info{version,commit,go_version} — Gauge always 1;
//     labels populated from -ldflags -X main.version overlay +
//     runtime/debug.ReadBuildInfo() vcs.revision + runtime.Version().
//   - loxilb_agent_uptime_seconds — Gauge backed by prometheus.NewGaugeFunc
//     so the closure re-evaluates time.Since(startTime) per scrape.
//   - loxilb_agent_errors_total{component} — CounterVec partitioned by
//     8 typed-enum components (D-11). All 8 label sets pre-created at zero.
//
// Why a typed enum: D-11 keeps {component} bounded — a bare-string call site
// like recordError("foo", err) is a compile error because componentName is
// unexported. Adding a 9th component is a deliberate, code-review-visible
// event.

// componentName is the typed enum constraining agent_errors_total{component}
// values. The type is unexported by design — call-site recordError("foo", ...)
// is a compile error; only the Component* constants compile.
type componentName string

const (
	ComponentNVML        componentName = "nvml"
	ComponentEBPF        componentName = "ebpf"
	ComponentGRPC        componentName = "grpc"
	ComponentMCP         componentName = "mcp"
	ComponentPrometheus  componentName = "prometheus"
	ComponentKubernetes  componentName = "kubernetes"
	ComponentConfig      componentName = "config"
	ComponentCardinality componentName = "cardinality"
	ComponentPlugin      componentName = "plugin" // Phase 7 D-06 (amends Phase 6 D-11)
)

// allComponents is the canonical iteration order used by registerErrorsTotal
// to pre-create all label sets at zero. Tests assert presence of every
// listed value; adding a new value here is the same compile/audit moment as
// adding the matching Component* constant above.
//
// Phase 7 D-06 AMENDS Phase 6 D-11: the allow-list grew from 8 → 9 values
// with the addition of ComponentPlugin. This is a deliberate, code-review-
// visible amendment, not a regression — plugin failures (degrade-and-
// continue per CONTEXT D-06) surface through agent_errors_total{component=
// "plugin"}.
var allComponents = []componentName{
	ComponentNVML, ComponentEBPF, ComponentGRPC, ComponentMCP,
	ComponentPrometheus, ComponentKubernetes, ComponentConfig, ComponentCardinality,
	ComponentPlugin, // Phase 7 D-06
}

// agentErrorsTotal is the package-level singleton incrementer for the
// loxilb_agent_errors_total{component} counter. Assigned exactly once by
// registerErrorsTotal (single-install per BUG-06 D-05 / Phase 2 D-05).
// Tests may override by calling registerErrorsTotal against an isolated
// prometheus.NewRegistry() (mirrors apiDecodeErrors discipline).
var agentErrorsTotal *prometheus.CounterVec

// recordError is the SINGLE incrementer for agent_errors_total. Callers MUST
// use one of the Component* constants — passing a bare string is a compile
// error.
//
// Best-effort per CONTEXT.md D-Discretion: never cancels sibling errgroup
// workers and is nil-safe when the metric has not yet been registered (e.g.,
// early startup or test code paths that bypass the exporter init). A nil
// error is silently ignored — idiomatic Go: "no error" is a no-op.
func recordError(c componentName, err error) {
	if agentErrorsTotal == nil || err == nil {
		return
	}
	agentErrorsTotal.WithLabelValues(string(c)).Inc()
}

// registerBuildInfo registers loxilb_agent_build_info gauge with constant
// value 1; the labels carry the metadata. version is the -ldflags-injected
// override; commit defaults to runtime/debug.ReadBuildInfo().Settings
// ["vcs.revision"] when empty (Go 1.18+ module-mode auto-injection).
func registerBuildInfo(reg prometheus.Registerer, version, commit string) {
	if commit == "" {
		if info, ok := debug.ReadBuildInfo(); ok {
			for _, s := range info.Settings {
				if s.Key == "vcs.revision" {
					commit = s.Value
					break
				}
			}
		}
	}
	g := prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: "loxilb_agent",
			Name:      "build_info",
			Help:      "Build metadata of the running agent — value is always 1; labels carry the metadata.",
		},
		[]string{"version", "commit", "go_version"},
	)
	reg.MustRegister(g)
	g.WithLabelValues(version, commit, runtime.Version()).Set(1)
}

// registerUptime registers loxilb_agent_uptime_seconds via
// prometheus.NewGaugeFunc. The closure re-evaluates per scrape — zero cost
// when not scraped, no goroutine to manage in shutdown (D-Discretion).
// Pitfall 5: only use NewGaugeFunc for cheap closures; time.Since is a few
// CPU cycles so this fits.
func registerUptime(reg prometheus.Registerer, startTime time.Time) {
	reg.MustRegister(prometheus.NewGaugeFunc(
		prometheus.GaugeOpts{
			Namespace: "loxilb_agent",
			Name:      "uptime_seconds",
			Help:      "Time since agent start, evaluated on each scrape.",
		},
		func() float64 { return time.Since(startTime).Seconds() },
	))
}

// registerErrorsTotal registers loxilb_agent_errors_total{component} and
// pre-creates all 8 component label sets at zero so dashboards see them
// from the first scrape (avoids "no data" panels for components that
// haven't yet errored).
//
// Side effect: assigns the package-level agentErrorsTotal singleton so
// recordError can increment without a dependency injection through the
// exporter. Tests that re-register against an isolated registry (via
// prometheus.NewRegistry) overwrite the singleton; production code uses
// prometheus.DefaultRegisterer exactly once via the sync.Once gate in
// installSelfMetrics below.
func registerErrorsTotal(reg prometheus.Registerer) {
	agentErrorsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: "loxilb_agent",
			Name:      "errors_total",
			Help:      "Total errors observed by the agent, partitioned by subsystem component.",
		},
		[]string{"component"},
	)
	reg.MustRegister(agentErrorsTotal)
	for _, c := range allComponents {
		agentErrorsTotal.WithLabelValues(string(c)).Add(0)
	}
}

// SetBuildInfo wires main.go's ldflags-injected build metadata into the
// gpumon package so registerBuildInfo + registerUptime can run with real
// values. Called once during agent init from main.go BEFORE workers start
// (and therefore before NewPrometheusExporterReal triggers the
// installSelfMetrics sync.Once below).
//
// Wrapped by a separate sync.Once at install time so tests that re-construct
// the exporter against prometheus.DefaultRegisterer don't double-register
// the metrics (MustRegister panics on second register).
func SetBuildInfo(version, commit string, startTime time.Time) {
	pkgVersion = version
	pkgCommit = commit
	pkgStartTime = startTime
}

var (
	// selfMetricsOnce gates production registration against
	// prometheus.DefaultRegisterer. Tests that use isolated
	// prometheus.NewRegistry() bypass this gate by calling registerBuildInfo
	// / registerUptime / registerErrorsTotal directly with their own
	// registry argument.
	selfMetricsOnce sync.Once

	// pkgVersion / pkgCommit / pkgStartTime mirror main.go's package-scope
	// vars after SetBuildInfo runs. The defaults below match main.go's
	// defaults so an exporter that is constructed before SetBuildInfo (no
	// real release scenario, but possible in tests) still produces a valid
	// build_info sample.
	pkgVersion   = "(devel)"
	pkgCommit    = ""
	pkgStartTime time.Time
)

// installSelfMetrics registers the three PROD-03 self-metrics on
// prometheus.DefaultRegisterer plus the standard prometheus/client_golang
// collectors.NewBuildInfoCollector (RESEARCH Open Question 2 RESOLVED — adds
// the standard go_*/process_* surface alongside the custom gauges).
//
// Idempotent via selfMetricsOnce: tests that construct multiple exporters
// against the default registerer (e.g., -count=2) won't trip the panic that
// MustRegister raises on a duplicate descriptor.
//
// Called from NewPrometheusExporterReal in prometheus.go after initMetrics().
func installSelfMetrics() {
	selfMetricsOnce.Do(func() {
		if pkgStartTime.IsZero() {
			// Safety net — main.go should have called SetBuildInfo first.
			pkgStartTime = time.Now()
		}
		registerBuildInfo(prometheus.DefaultRegisterer, pkgVersion, pkgCommit)
		registerUptime(prometheus.DefaultRegisterer, pkgStartTime)
		registerErrorsTotal(prometheus.DefaultRegisterer)
		prometheus.MustRegister(collectors.NewBuildInfoCollector())
	})
}

// RecordPluginError increments agent_errors_total{component="plugin"}.
// Internal helper used by MakePluginErrorRecorder (below) and any
// pkg/gpumon-internal site that needs to surface a plugin failure.
//
// Preserves the Phase 6 D-11 typed-enum invariant: bare-string call
// sites remain a compile error because componentName stays unexported.
//
// NOTE (revision iter-2): pkg/drivers and pkg/probes do NOT call this
// function directly — they receive a callback constructed by
// MakePluginErrorRecorder() and invoked with (name, err) arguments.
// This inverts the dependency direction so the registries never need
// to import pkg/gpumon (Option A circular-import break).
func RecordPluginError(err error) { recordError(ComponentPlugin, err) }

// MakePluginErrorRecorder returns a closure of shape
//
//	func(name string, err error)
//
// that the orchestrator (pkg/gpumon/monitor.go) hands to
// pkg/drivers/registry.go.InitializeAll and
// pkg/probes/registry.go.LoadAndAttachAll. The closure wraps the
// per-plugin name into the error string and forwards through
// RecordPluginError (component=plugin) — preserving the D-11
// typed-enum invariant.
//
// Why a factory and not a package-level function? The closure
// captures the (componentName, recordError) pair so that pkg/drivers
// and pkg/probes do NOT have to name ComponentPlugin or recordError.
// They see ONLY a generic func(string, error) — zero gpumon types
// cross the package boundary.
//
// Phase 7 PLUG-04 D-06 (revision iter-2 Option A callback).
func MakePluginErrorRecorder() func(name string, err error) {
	return func(name string, err error) {
		if err == nil {
			return
		}
		recordError(ComponentPlugin, fmt.Errorf("plugin %s: %w", name, err))
	}
}
