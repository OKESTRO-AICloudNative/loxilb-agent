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

// Plan 9.1-07 iter#5 — export coverage uplift for pkg/gpumon/grpc.go
// server lifecycle (NewGRPCServer, NewGRPCServerReal, Start, Stop,
// UseErrgroup).
//
// All tests use ephemeral ports (":0") to avoid port-bind contention; the OS
// assigns a free port at Listen() time. We exercise:
//   1. Constructor fan-out (Options-typed, GRPCConfig-typed, fallback-mock).
//   2. Default config (DefaultGRPCConfig).
//   3. UseErrgroup setter (state-only assertion).
//   4. Start success path (real bind), Stop graceful-shutdown path.
//   5. Double-Start rejection (running=true gate).
//   6. Double-Stop no-op (running=false gate).
//   7. JSONHandler wrapper construction (NewJSONHandler).

package gpumon

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"

	"github.com/loxilb-io/loxilb-ebpf-agent/options"
)

// TestDefaultGRPCConfig_ListenAddr — locks the default port.
func TestDefaultGRPCConfig_ListenAddr(t *testing.T) {
	cfg := DefaultGRPCConfig()
	require.NotNil(t, cfg)
	assert.Equal(t, ":50051", cfg.ListenAddr)
}

// TestNewGRPCServer_OptionsTyped — constructor branch at lines 72-79: when
// opts is *options.Options AND monitor is *GPUMonitor, builds a real server.
func TestNewGRPCServer_OptionsTyped(t *testing.T) {
	opts := &options.Options{GRPCAddr: ":0"}
	mon := &GPUMonitor{}

	srv, err := NewGRPCServer(opts, mon)
	require.NoError(t, err)
	require.NotNil(t, srv)

	impl, ok := srv.(*grpcServerImpl)
	require.True(t, ok, "must return real grpcServerImpl, not mock")
	assert.Equal(t, ":0", impl.config.ListenAddr)
}

// TestNewGRPCServer_ConfigTyped — constructor branch at lines 82-87: when
// opts is *GRPCConfig AND monitor is *GPUMonitor, builds a real server.
func TestNewGRPCServer_ConfigTyped(t *testing.T) {
	cfg := &GRPCConfig{ListenAddr: ":0"}
	mon := &GPUMonitor{}

	srv, err := NewGRPCServer(cfg, mon)
	require.NoError(t, err)
	require.NotNil(t, srv)

	impl, ok := srv.(*grpcServerImpl)
	require.True(t, ok, "GRPCConfig+GPUMonitor must produce real server")
	assert.Equal(t, ":0", impl.config.ListenAddr)
}

// TestNewGRPCServer_FallbackMock — when neither type-assertion matches, the
// constructor returns a mock for testing.
func TestNewGRPCServer_FallbackMock(t *testing.T) {
	// Neither typed nor with monitor → mock.
	srv, err := NewGRPCServer("not-options", nil)
	require.NoError(t, err)
	require.NotNil(t, srv)

	_, isMock := srv.(*mockGRPCServer)
	assert.True(t, isMock, "unsupported types must fall back to mock")
}

// TestNewGRPCServerReal_NilConfig — nil config falls back to DefaultGRPCConfig.
func TestNewGRPCServerReal_NilConfig(t *testing.T) {
	mon := &GPUMonitor{}
	srv, err := NewGRPCServerReal(nil, mon)
	require.NoError(t, err)
	require.NotNil(t, srv)

	impl, ok := srv.(*grpcServerImpl)
	require.True(t, ok)
	assert.Equal(t, ":50051", impl.config.ListenAddr,
		"nil config must fall back to DefaultGRPCConfig")
}

// TestGRPCServerImpl_UseErrgroup_SetsField — the setter must assign the
// errgroup pointer; nil clears it.
func TestGRPCServerImpl_UseErrgroup_SetsField(t *testing.T) {
	impl := &grpcServerImpl{}
	eg, _ := errgroup.WithContext(context.Background())

	impl.UseErrgroup(eg)
	assert.Same(t, eg, impl.eg, "UseErrgroup must assign the errgroup pointer")

	impl.UseErrgroup(nil)
	assert.Nil(t, impl.eg, "nil UseErrgroup must clear the wiring")
}

// TestGRPCServerImpl_Start_Stop_NoErrgroup_HappyPath exercises the fallback
// inline-goroutine path (lines 165-174 of grpc.go) when no errgroup is wired.
// We bind to ":0" so the OS allocates an ephemeral port — no contention with
// other tests or other instances of the suite. After a successful Start,
// running=true; Stop transitions to running=false.
func TestGRPCServerImpl_Start_Stop_NoErrgroup_HappyPath(t *testing.T) {
	cfg := &GRPCConfig{ListenAddr: "127.0.0.1:0"}
	impl, err := NewGRPCServerReal(cfg, &GPUMonitor{})
	require.NoError(t, err)
	si := impl.(*grpcServerImpl)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	require.NoError(t, si.Start(ctx))
	si.mu.RLock()
	running := si.running
	si.mu.RUnlock()
	assert.True(t, running, "Start must set running=true")

	require.NoError(t, si.Stop())
	si.mu.RLock()
	running = si.running
	si.mu.RUnlock()
	assert.False(t, running, "Stop must set running=false")
}

// TestGRPCServerImpl_DoubleStart_Rejected — second Start returns an error
// (running=true gate at lines 109-111).
func TestGRPCServerImpl_DoubleStart_Rejected(t *testing.T) {
	cfg := &GRPCConfig{ListenAddr: "127.0.0.1:0"}
	impl, err := NewGRPCServerReal(cfg, &GPUMonitor{})
	require.NoError(t, err)
	si := impl.(*grpcServerImpl)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	defer si.Stop()

	require.NoError(t, si.Start(ctx))

	err = si.Start(ctx)
	require.Error(t, err, "double Start must error")
	assert.Contains(t, err.Error(), "already running")
}

// TestGRPCServerImpl_DoubleStop_NoOp — Stop on already-stopped server is a
// no-op returning nil (line 184-186).
func TestGRPCServerImpl_DoubleStop_NoOp(t *testing.T) {
	si := &grpcServerImpl{running: false}
	err := si.Stop()
	assert.NoError(t, err, "Stop on already-stopped server must return nil no-op")
}

// TestGRPCServerImpl_Start_BindFailure — passing a host:port that cannot be
// bound (e.g., already-in-use ephemeral, or a path that net.Listen rejects)
// surfaces the listen error wrapped by Start.
func TestGRPCServerImpl_Start_BindFailure(t *testing.T) {
	// "127.0.0.1:99999" is out of valid port range and net.Listen rejects it.
	cfg := &GRPCConfig{ListenAddr: "127.0.0.1:99999"}
	impl, err := NewGRPCServerReal(cfg, &GPUMonitor{})
	require.NoError(t, err)
	si := impl.(*grpcServerImpl)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	err = si.Start(ctx)
	require.Error(t, err, "out-of-range port must produce listen error")
	assert.Contains(t, err.Error(), "failed to listen")
}

// TestGRPCServerImpl_Start_WithErrgroup exercises the errgroup-path branch
// (lines 148-161 of grpc.go). After wiring an errgroup via UseErrgroup,
// Start joins its Serve + ctx-watcher goroutines via eg.Go and returns nil.
// Canceling the context propagates GracefulStop through the eg-watcher.
func TestGRPCServerImpl_Start_WithErrgroup(t *testing.T) {
	cfg := &GRPCConfig{ListenAddr: "127.0.0.1:0"}
	impl, err := NewGRPCServerReal(cfg, &GPUMonitor{})
	require.NoError(t, err)
	si := impl.(*grpcServerImpl)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	eg, egCtx := errgroup.WithContext(ctx)
	si.UseErrgroup(eg)

	require.NoError(t, si.Start(egCtx))

	// Cancel the egCtx, then wait for goroutines to drain via eg.Wait().
	cancel()
	require.NoError(t, eg.Wait(), "errgroup-wired graceful stop must produce nil")
}

// TestNewJSONHandler_ConstructorWiring — locks the simple struct
// constructor at line 376-378.
func TestNewJSONHandler_ConstructorWiring(t *testing.T) {
	si := &grpcServerImpl{monitor: &GPUMonitor{}}
	h := NewJSONHandler(si)
	require.NotNil(t, h)
	assert.Same(t, si, h.server, "NewJSONHandler must wire the server pointer")
}
