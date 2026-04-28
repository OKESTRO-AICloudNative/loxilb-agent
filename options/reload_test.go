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

package options

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// resetLiveOptions restores liveOptions / liveHooks to a clean baseline so
// tests do not bleed package-global state into one another. Plan 07 keeps
// these as package-level vars (atomic.Pointer + closure func fields); the
// helper is the t.Cleanup contract every Reload test wires up.
func resetLiveOptions(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		SetLive(DefaultOptions())
		SetReloadHooks(RuntimeHooks{})
	})
}

// TestSIGHUPAppliesReloadable — CONF-06 D-14: a reloadable key (log_level)
// from the new YAML wins after Reload; the live snapshot reflects the
// post-reload value; the structured summary line is emitted with applied=1.
func TestSIGHUPAppliesReloadable(t *testing.T) {
	resetLiveOptions(t)

	live := DefaultOptions()
	live.LogLevel = "info"
	SetLive(live)

	dir := t.TempDir()
	cfg := filepath.Join(dir, "agent.yaml")
	require.NoError(t, os.WriteFile(cfg, []byte("log_level: debug\n"), 0o644))

	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo}))

	require.NoError(t, live.Reload(cfg, logger))
	require.Equal(t, "debug", Cfg().LogLevel, "live LogLevel reflects post-reload value")
	require.Contains(t, buf.String(), `"msg":"config reloaded"`, "summary line emitted")
	require.Contains(t, buf.String(), `"applied":1`, "exactly one applied key")
}

// TestSIGHUPWarnsOnUnsafe — CONF-06 D-15: an unsafe key (prometheus_addr,
// listener bound at startup) emits the warn-and-ignore audit line. The
// observable BEHAVIOR (the bound listener) cannot be re-bound at runtime;
// the in-memory Options field IS swapped via SetLive but operators see the
// warning trail so they know a restart is required to pick up the change.
func TestSIGHUPWarnsOnUnsafe(t *testing.T) {
	resetLiveOptions(t)

	live := DefaultOptions()
	SetLive(live)

	dir := t.TempDir()
	cfg := filepath.Join(dir, "agent.yaml")
	require.NoError(t, os.WriteFile(cfg, []byte("prometheus_addr: \":19090\"\n"), 0o644))

	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo}))

	require.NoError(t, live.Reload(cfg, logger))
	output := buf.String()
	require.Contains(t, output, `"msg":"config key requires restart — change ignored"`)
	require.Contains(t, output, `"key":"prometheus_addr"`)
	require.Contains(t, output, `"live_value_preserved":true`)
}

// TestSIGHUPReEmitsBanner — CONF-06 D-16: post-reload banner gives operators
// a definitive view of the new effective configuration. Reload re-calls
// LogEffectiveConfig so the "effective_configuration" line appears in the
// captured buffer.
func TestSIGHUPReEmitsBanner(t *testing.T) {
	resetLiveOptions(t)

	live := DefaultOptions()
	SetLive(live)

	dir := t.TempDir()
	cfg := filepath.Join(dir, "agent.yaml")
	require.NoError(t, os.WriteFile(cfg, []byte("log_level: debug\n"), 0o644))

	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo}))

	require.NoError(t, live.Reload(cfg, logger))
	require.Contains(t, buf.String(), `"msg":"effective_configuration"`,
		"banner re-emitted post-reload (D-16)")
}

// TestReloadAtomicSwap — CONF-06 D-Discretion: sync/atomic.Pointer guarantees
// readers see either the old or new pointer atomically. With `go test -race`
// the race detector flags any concurrent read/write that doesn't use atomic
// semantics. Bound the test by a 1s context so it does not run unbounded.
func TestReloadAtomicSwap(t *testing.T) {
	resetLiveOptions(t)

	live := DefaultOptions()
	live.LogLevel = "info"
	SetLive(live)

	dir := t.TempDir()
	cfg := filepath.Join(dir, "agent.yaml")
	require.NoError(t, os.WriteFile(cfg, []byte("log_level: debug\n"), 0o644))

	ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
	defer cancel()

	var reads atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ctx.Err() == nil {
				o := Cfg()
				require.NotNil(t, o)
				_ = o.LogLevel
				reads.Add(1)
			}
		}()
	}

	// Concurrent reloads while readers loop. Use a discard logger so the
	// banner re-emit doesn't drown stdout.
	discard := slog.New(slog.NewJSONHandler(&bytes.Buffer{}, &slog.HandlerOptions{Level: slog.LevelInfo}))
	for ctx.Err() == nil {
		_ = live.Reload(cfg, discard)
	}
	wg.Wait()
	t.Logf("reads completed without race: %d", reads.Load())
}

// TestSIGHUPRejectsInvalidFile — CONF-06 D-16: malformed YAML is rejected at
// Load time; the live snapshot is preserved; an error is logged AND
// returned. The agent never observes a half-loaded config.
func TestSIGHUPRejectsInvalidFile(t *testing.T) {
	resetLiveOptions(t)

	live := DefaultOptions()
	live.LogLevel = "info"
	SetLive(live)

	dir := t.TempDir()
	cfg := filepath.Join(dir, "agent.yaml")
	// Malformed YAML: unterminated quote produces a parse error from
	// yaml.Unmarshal in LoadConfigWithOverrides.
	require.NoError(t, os.WriteFile(cfg, []byte("log_level: \"unterminated\n"), 0o644))

	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo}))

	err := live.Reload(cfg, logger)
	require.Error(t, err, "malformed YAML must error")
	require.Equal(t, "info", Cfg().LogLevel, "live LogLevel preserved on parse failure")
	require.Contains(t, buf.String(), `"msg":"config reload failed`)
}
