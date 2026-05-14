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

package probes

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"sync"

	"golang.org/x/sync/errgroup"
)

// PluginHealthSink mirrors pkg/drivers.PluginHealthSink (decoupled
// from gpumon's concrete exporter type — narrow interface satisfied
// structurally).
type PluginHealthSink interface {
	SetPluginState(name, kind, state string)
}

// Registry manages registered ProbeProvider plugins.
//
// Locking conventions mirror pkg/drivers.Registry (which mirrors
// MonitorRegistry at pkg/aimon/common/monitor_interface.go:194-201):
//   - mu protects the probes map from concurrent access.
//   - Register takes a write lock (mu.Lock).
//   - Get / GetAll take a read lock (mu.RLock).
//   - LoadAndAttachAll / StartAll / DetachAll take a read lock to
//     iterate; they do not modify the map, only call methods on the
//     contained probes.
type Registry struct {
	mu     sync.RWMutex
	probes map[string]ProbeProvider
}

// NewRegistry constructs an empty probe registry.
func NewRegistry() *Registry { return &Registry{probes: make(map[string]ProbeProvider)} }

// Register adds a probe. Returns error on duplicate name (D-05).
func (r *Registry) Register(name string, p ProbeProvider) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, dup := r.probes[name]; dup {
		return fmt.Errorf("probe %q already registered", name)
	}
	r.probes[name] = p
	return nil
}

// Get returns a probe by name.
func (r *Registry) Get(name string) (ProbeProvider, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.probes[name]
	return p, ok
}

// GetAll returns a shallow copy of all registered probes. The returned
// map is independent of the registry's internal state and safe to
// iterate without holding any lock.
func (r *Registry) GetAll() map[string]ProbeProvider {
	r.mu.RLock()
	defer r.mu.RUnlock()
	result := make(map[string]ProbeProvider, len(r.probes))
	for k, v := range r.probes {
		result[k] = v
	}
	return result
}

// Names returns a stable (sorted) slice of registered probe names.
// Sibling of pkg/drivers.Registry.Names — used by main.go to pre-create
// the agent_plugin_health gauge label tuples before the first /metrics
// scrape (Phase 7 PLUG-04 Landmine 8).
func (r *Registry) Names() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, 0, len(r.probes))
	for k := range r.probes {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// LoadAndAttachAll calls LoadProbes then AttachProbes on every probe.
// Failed probes are reported via the recordErr callback (D-06 degrade-
// and-continue — soft-failure path of the Landmine 10 dichotomy; the
// hard-failure path is StartAll, where runtime probe errors cancel
// sibling errgroup workers).
//
// REVISION ITER-2 Option A: recordErr is supplied as a callback so
// pkg/probes does NOT import pkg/gpumon (break-the-cycle). If
// recordErr is nil, failures are logged via slog.Warn only. health
// may also be nil during testing.
func (r *Registry) LoadAndAttachAll(ctx context.Context, recordErr func(name string, err error), health PluginHealthSink) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for name, p := range r.probes {
		if err := p.LoadProbes(ctx); err != nil {
			slog.Warn("plugin disabled", "name", name, "kind", "probe", "phase", "load", "err", err)
			if recordErr != nil {
				recordErr(name, fmt.Errorf("load: %w", err))
			}
			if health != nil {
				health.SetPluginState(name, "probe", "failed")
			}
			continue
		}
		if err := p.AttachProbes(ctx); err != nil {
			slog.Warn("plugin disabled", "name", name, "kind", "probe", "phase", "attach", "err", err)
			if recordErr != nil {
				recordErr(name, fmt.Errorf("attach: %w", err))
			}
			if health != nil {
				health.SetPluginState(name, "probe", "failed")
			}
			continue
		}
		if health != nil {
			health.SetPluginState(name, "probe", "healthy")
		}
	}
}

// StartAll spawns each probe's Start(ctx, sink) on the provided errgroup.
// Probe goroutines join the parent errgroup (Phase 3 DEP-03 D-06 +
// Phase 6 PROD-01 D-13 10s shutdown applies).
//
// Per Landmine 10 (RESEARCH.md §"Landmines & Surprises"): probe
// goroutines that return a non-context-cancel error WILL cancel
// sibling errgroup workers — this is the HARD failure path
// (correct behavior for a critical attach failure; operator must
// know). The SOFT failure path is in LoadAndAttachAll (D-06
// degrade-and-continue at Initialize/Load/Attach time).
//
// Pattern mirrors main.go:259-268 (gpu-monitor worker) and
// pkg/commonmon/monitor.go:448 (commonmon internal worker spawn).
func (r *Registry) StartAll(ctx context.Context, eg *errgroup.Group, sink Sink) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for name, p := range r.probes {
		name, p := name, p
		eg.Go(func() error {
			if err := p.Start(ctx, sink); err != nil {
				if errors.Is(err, context.Canceled) {
					return nil // D-12 context-cancel masking (matches main.go:259-268 pattern)
				}
				return fmt.Errorf("probe %s: %w", name, err)
			}
			return nil
		})
	}
}

// DetachAll calls DetachProbes on every probe, best-effort.
func (r *Registry) DetachAll(ctx context.Context) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, p := range r.probes {
		_ = p.DetachProbes(ctx)
	}
}
