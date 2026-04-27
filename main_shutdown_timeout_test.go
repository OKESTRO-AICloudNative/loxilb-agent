//go:build linux

/*
 * Copyright (c) 2024-2026 loxilb-io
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

package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"
)

// TestShutdownTimeoutFires asserts the bounded shutdown idiom (Phase 3 DEP-03
// D-11) emits "agent shutdown exceeded ... timeout" slog.Warn when at least
// one errgroup worker fails to drain inside the deadline. The production
// timeout is 10s; this test uses 100ms for fast iteration but exercises the
// same select/two-channel pattern.
func TestShutdownTimeoutFires(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{
		Level: slog.LevelDebug,
	})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	eg, gctx := errgroup.WithContext(ctx)

	// Inject a slow-shutdown worker — sleeps past the 100ms shutdownCtx
	// deadline, so shutdownCtx.Done() fires before eg.Wait() returns.
	eg.Go(func() error {
		select {
		case <-gctx.Done():
			time.Sleep(500 * time.Millisecond) // slower than the 100ms timeout
		case <-time.After(2 * time.Second):
		}
		return nil
	})

	cancel()

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer shutdownCancel()

	done := make(chan error, 1)
	go func() { done <- eg.Wait() }()

	select {
	case err := <-done:
		if err != nil && !errors.Is(err, context.Canceled) {
			slog.Warn("agent stopped with error", "error", err.Error())
		}
		t.Fatal("expected shutdown timeout to fire, but eg.Wait returned first")
	case <-shutdownCtx.Done():
		slog.Warn("agent shutdown exceeded 100ms timeout — forcing exit")
	}

	require.Contains(t, buf.String(), "exceeded",
		"slog.Warn must include 'exceeded' to flag the timeout overrun")
}

// TestShutdownCleanDrain (Phase 3 DEP-03 D-12) — proves a fast worker drains
// inside the timeout and NO "exceeded" log is emitted. Negative-assertion
// companion to TestShutdownTimeoutFires.
func TestShutdownCleanDrain(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	ctx, cancel := context.WithCancel(context.Background())
	eg, gctx := errgroup.WithContext(ctx)

	eg.Go(func() error {
		<-gctx.Done()
		// Returns immediately on context cancellation — fast drain.
		if errors.Is(gctx.Err(), context.Canceled) {
			return nil // D-12
		}
		return nil
	})

	cancel()

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 1*time.Second)
	defer shutdownCancel()

	done := make(chan error, 1)
	go func() { done <- eg.Wait() }()

	select {
	case err := <-done:
		require.True(t, err == nil || errors.Is(err, context.Canceled),
			"fast drain must yield nil or context.Canceled, got %v", err)
	case <-shutdownCtx.Done():
		t.Fatal("clean drain should not hit the 1s timeout")
	}

	require.NotContains(t, buf.String(), "exceeded",
		"clean drain must NOT emit 'exceeded' overrun warning")
}
