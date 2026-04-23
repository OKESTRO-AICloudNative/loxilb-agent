//go:build linux
// +build linux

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

package gpumon

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestGoldenFixtures captures pre-cleanup gRPC contract responses to
// testdata/golden/ as JSON (TEST-00 per D-01/D-02/D-03 + RESEARCH Option 2).
//
// Purpose: the gRPC server has no proto, no reflection, no registered service
// (RESEARCH Critical Open Issue). grpcurl cannot be used. This harness calls
// GetEndpointHealth and QueryCapacity in-process and marshals the Go-struct
// responses to JSON. Subsequent Phase 9 replays assert on protobuf SCHEMA
// (field names + types) only — values are permitted to drift (D-03).
//
// Run with: go test -run TestGoldenFixtures ./pkg/gpumon/...
func TestGoldenFixtures(t *testing.T) {
	dir := filepath.Join("..", "..", "testdata", "golden")
	require.NoError(t, os.MkdirAll(dir, 0o755))

	// Instantiate a bare grpcServerImpl with a zero-value monitor.
	// Per D-03 the goal is schema capture, not semantic correctness;
	// GPUMonitor.GetGPUMetrics handles a nil internal map safely
	// and returns an empty map, so the response shape is preserved.
	s := newGRPCServerForTesting(t)
	ctx := context.Background()

	// Capture GetEndpointHealth
	healthReq := &GPUHealthRequest{}
	healthResp, err := s.GetEndpointHealth(ctx, healthReq)
	require.NoError(t, err, "GetEndpointHealth must not error under zero input")
	healthJSON, err := json.MarshalIndent(healthResp, "", "  ")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "grpc_GetEndpointHealth.json"), healthJSON, 0o644))

	// Capture QueryCapacity
	capReq := &CapacityRequest{}
	capResp, err := s.QueryCapacity(ctx, capReq)
	require.NoError(t, err, "QueryCapacity must not error under zero input")
	capJSON, err := json.MarshalIndent(capResp, "", "  ")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "grpc_QueryCapacity.json"), capJSON, 0o644))
}

// newGRPCServerForTesting returns a grpcServerImpl wired to a zero-value
// *GPUMonitor. GetGPUMetrics on a fresh GPUMonitor returns an empty map
// (lastGPUMetrics is nil → make(map[int]*GPUMetrics)), which lets the
// gRPC handlers run their happy path without panicking and produces a
// valid empty-response shape suitable for schema capture.
func newGRPCServerForTesting(t *testing.T) *grpcServerImpl {
	t.Helper()
	return &grpcServerImpl{
		monitor: &GPUMonitor{},
	}
}
