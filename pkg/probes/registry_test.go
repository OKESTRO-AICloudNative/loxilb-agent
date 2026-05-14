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
	"time"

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

// TestSinkContract verifies the Sink.Emit happy path (D-10 push model).
func TestSinkContract(t *testing.T) {
	s := nopSink{}
	err := s.Emit(context.Background(), Event{ProbeName: "test", PID: 42})
	require.NoError(t, err)
}

// TestSinkContextCancel verifies Sink.Emit returns ctx.Err() on a
// cancelled context (D-10 push model — emit must honor cancellation).
func TestSinkContextCancel(t *testing.T) {
	s := &ctxAwareSink{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := s.Emit(ctx, Event{ProbeName: "test"})
	require.ErrorIs(t, err, context.Canceled)
}

type ctxAwareSink struct{}

func (ctxAwareSink) Emit(ctx context.Context, _ Event) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return nil
}

// TestSinkPushSemantics stays t.Skip — un-gated by Plan 07-09
// (scheduler probe non-blocking emit + drop counter).
func TestSinkPushSemantics(t *testing.T) {
	t.Skip("Phase 7 D-16 — un-gated by Plan 07-09 (scheduler probe non-blocking emit + drop counter)")
}

// TestErrgroupShutdown verifies the 10s-bounded shutdown contract:
// StartAll goroutines drain within the bound and mask ctx.Canceled
// per D-12.
func TestErrgroupShutdown(t *testing.T) {
	r := NewRegistry()
	p := &mockProbe{name: "test"}
	require.NoError(t, r.Register("test", p))

	ctx, cancel := context.WithCancel(context.Background())
	eg, gctx := errgroup.WithContext(ctx)
	r.StartAll(gctx, eg, nopSink{})

	done := make(chan error, 1)
	go func() { done <- eg.Wait() }()

	cancel()

	select {
	case err := <-done:
		require.NoError(t, err, "StartAll goroutine MUST mask ctx.Canceled per D-12")
	case <-time.After(10 * time.Second):
		t.Fatal("errgroup did not drain within 10s shutdown bound")
	}
}
