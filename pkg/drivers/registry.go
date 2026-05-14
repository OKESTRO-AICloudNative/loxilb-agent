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
	"sync"
)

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
// drivers are logged + marked failed in agent_plugin_health, and the
// agent keeps running. Plan 07-04 wires the health hookup; this Plan
// 07-03 ships the fail-fast stub body.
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

// InitializeAll calls Initialize on every registered driver.
// Plan 07-03 stub: fail-fast on first error.
// Plan 07-04 will REPLACE the body with the full degrade-and-continue
// path (slog.Warn + gpumon.RecordPluginError + plugin_health.SetState).
func (r *Registry) InitializeAll(ctx context.Context) error {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for name, d := range r.drivers {
		if err := d.Initialize(ctx); err != nil {
			return fmt.Errorf("driver %s initialize: %w", name, err)
		}
	}
	return nil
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
