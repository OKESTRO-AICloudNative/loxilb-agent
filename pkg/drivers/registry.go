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

package drivers

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"sync"
)

// PluginHealthSink updates the agent_plugin_health gauge for a single
// plugin. Implemented by *gpumon.prometheusExporterImpl (Plan 07-04
// wired into the orchestrator via GPUMonitor.UseDriversRegistry).
//
// Decoupled here so pkg/drivers/ does not import pkg/gpumon's exporter
// type directly — the orchestrator (pkg/gpumon/monitor.go) provides
// the concrete implementation at runtime through method-set
// satisfaction (structural typing).
type PluginHealthSink interface {
	SetPluginState(name, kind, state string)
}

// Registry manages registered DeviceDriver plugins.
//
// Locking conventions (mirror MonitorRegistry at
// pkg/aimon/common/monitor_interface.go:194-201):
//   - mu protects the drivers map from concurrent access.
//   - Register takes a write lock (mu.Lock).
//   - Get / GetAll take a read lock (mu.RLock).
//   - InitializeAll / ShutdownAll take a read lock to iterate; they do
//     not modify the map, only call methods on the contained drivers.
//
// Phase 7 D-06 inversion: unlike MonitorRegistry.StartAll which fails
// fast on first error, InitializeAll degrades-and-continues — failing
// drivers are logged, reported via the recordErr callback, and marked
// failed in agent_plugin_health, and the agent keeps running.
type Registry struct {
	mu      sync.RWMutex
	drivers map[string]DeviceDriver
}

// NewRegistry constructs an empty driver registry.
func NewRegistry() *Registry {
	return &Registry{drivers: make(map[string]DeviceDriver)}
}

// Register adds a driver to the registry. Returns an error if name is
// already registered — surfaces duplicates at startup (D-05) rather
// than silently overwriting.
func (r *Registry) Register(name string, d DeviceDriver) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, dup := r.drivers[name]; dup {
		return fmt.Errorf("driver %q already registered", name)
	}
	r.drivers[name] = d
	return nil
}

// Get returns the registered driver by name. Returns false if not found.
func (r *Registry) Get(name string) (DeviceDriver, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	d, ok := r.drivers[name]
	return d, ok
}

// GetAll returns a shallow copy of all registered drivers. The returned
// map is independent of the registry's internal state and safe to
// iterate without holding any lock.
func (r *Registry) GetAll() map[string]DeviceDriver {
	r.mu.RLock()
	defer r.mu.RUnlock()
	result := make(map[string]DeviceDriver, len(r.drivers))
	for k, v := range r.drivers {
		result[k] = v
	}
	return result
}

// Names returns a stable (sorted) slice of registered driver names.
// Used by main.go to pre-create the agent_plugin_health gauge label
// tuples before the first /metrics scrape (Phase 7 PLUG-04 Landmine 8 —
// registration timing fix).
func (r *Registry) Names() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, 0, len(r.drivers))
	for k := range r.drivers {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// InitializeAll calls Initialize on every registered driver.
// Failed drivers are reported via the recordErr callback (which the
// orchestrator wires to gpumon.MakePluginErrorRecorder) and marked
// failed in agent_plugin_health via the health sink (D-06 degrade-
// and-continue). The agent keeps running with the remaining drivers.
//
// Inverts the MonitorRegistry.StartAll fail-fast semantics
// (pkg/aimon/common/monitor_interface.go:250-259). Plan 07-04
// implementation per CONTEXT.md D-06 + Phase 3 DEP-01 D-02 NVML
// graceful-boot precedent.
//
// REVISION ITER-2 Option A: recordErr is supplied as a callback so
// pkg/drivers does NOT import pkg/gpumon (break-the-cycle). If
// recordErr is nil, failures are logged via slog.Warn only.
// health may also be nil during testing.
func (r *Registry) InitializeAll(ctx context.Context, recordErr func(name string, err error), health PluginHealthSink) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for name, d := range r.drivers {
		if err := d.Initialize(ctx); err != nil {
			slog.Warn("plugin disabled", "name", name, "kind", "driver", "err", err)
			if recordErr != nil {
				recordErr(name, err)
			}
			if health != nil {
				health.SetPluginState(name, "driver", "failed")
			}
			continue
		}
		if health != nil {
			health.SetPluginState(name, "driver", "healthy")
		}
	}
}

// ShutdownAll calls Shutdown on every registered driver, best-effort.
// Errors are not propagated (mirrors pkg/aimon/common/monitor_interface.go
// StopAll semantics).
func (r *Registry) ShutdownAll(ctx context.Context) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, d := range r.drivers {
		_ = d.Shutdown(ctx)
	}
}
