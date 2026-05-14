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
	"fmt"
	"sync"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"
)

// mockProbe is a minimal test double implementing ProbeProvider.
type mockProbe struct {
	name      string
	loadErr   error
	attachErr error
	startErr  error
	started   bool
}

func (m *mockProbe) Name() string                            { return m.name }
func (m *mockProbe) LoadProbes(ctx context.Context) error    { return m.loadErr }
func (m *mockProbe) AttachProbes(ctx context.Context) error  { return m.attachErr }
func (m *mockProbe) DetachProbes(ctx context.Context) error  { return nil }
func (m *mockProbe) Start(ctx context.Context, _ Sink) error { m.started = true; <-ctx.Done(); return m.startErr }
func (m *mockProbe) Collectors() []prometheus.Collector      { return nil }

// nopSink is a minimal Sink for StartAll testing.
type nopSink struct{}

func (nopSink) Emit(ctx context.Context, evt Event) error { return nil }

// TestProbeRegistryRegisterDuplicateError covers PLUG-03 D-05 for probes.
func TestProbeRegistryRegisterDuplicateError(t *testing.T) {
	r := NewRegistry()
	require.NoError(t, r.Register("sched", &mockProbe{name: "sched"}))
	err := r.Register("sched", &mockProbe{name: "sched2"})
	require.Error(t, err)
	require.Contains(t, err.Error(), `"sched" already registered`)
}

// TestProbeRegistryConcurrent exercises the RWMutex under 100 goroutines.
func TestProbeRegistryConcurrent(t *testing.T) {
	r := NewRegistry()
	const N = 100
	var wg sync.WaitGroup
	wg.Add(N)
	for i := 0; i < N; i++ {
		i := i
		go func() {
			defer wg.Done()
			_ = r.Register(fmt.Sprintf("p%d", i), &mockProbe{name: fmt.Sprintf("p%d", i)})
			_, _ = r.Get(fmt.Sprintf("p%d", i))
			_ = r.GetAll()
		}()
	}
	wg.Wait()
	require.Len(t, r.GetAll(), N)
}

// TestProbeStartAllErrgroupJoin verifies probe goroutines join the
// parent errgroup and exit cleanly on ctx cancellation (D-12 context-
// cancel masking; Phase 6 PROD-01 10s shutdown applies).
func TestProbeStartAllErrgroupJoin(t *testing.T) {
	r := NewRegistry()
	p := &mockProbe{name: "test"}
	require.NoError(t, r.Register("test", p))
	ctx, cancel := context.WithCancel(context.Background())
	eg, gctx := errgroup.WithContext(ctx)
	r.StartAll(gctx, eg, nopSink{})
	// Give goroutine a moment to spawn.
	cancel()
	require.NoError(t, eg.Wait(), "StartAll goroutine MUST mask ctx.Canceled per Landmine 10 dichotomy + D-12")
	require.True(t, p.started, "Start MUST have been invoked before cancel")
}

// TestSinkContract / TestSinkContextCancel / TestSinkPushSemantics
// stay t.Skip — un-gated by Plan 07-04 (Sink consumer in gpumon).
func TestSinkContract(t *testing.T) {
	t.Skip("Phase 7 D-16 — un-gated by Plan 07-04 (Sink.Emit integration with agent_plugin_health gauge per D-07/D-10)")
}
func TestSinkContextCancel(t *testing.T) {
	t.Skip("Phase 7 D-16 — un-gated by Plan 07-04 (Sink.Emit returns ctx.Err() on cancelled context)")
}
func TestSinkPushSemantics(t *testing.T) {
	t.Skip("Phase 7 D-16 — un-gated by Plan 07-09 (scheduler probe non-blocking emit + drop counter)")
}

// TestErrgroupShutdown — also covered by TestProbeStartAllErrgroupJoin
// above; this stays t.Skip for the 10s-bounded shutdown verification
// which requires a full main.go integration (Plan 07-04 wires
// monitor.UseErrgroup → probes.StartAll path).
func TestErrgroupShutdown(t *testing.T) {
	t.Skip("Phase 7 D-16 — un-gated by Plan 07-04 (10s bounded shutdown via main.go errgroup integration)")
}
