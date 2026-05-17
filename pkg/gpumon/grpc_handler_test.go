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
 *
 * Phase 9.1-05 Task 2 (TEST-04 / TEST-05) — gRPC handler unit coverage.
 *
 * Direct-handler tests for grpc.go:256-360 (GetEndpointHealth / QueryCapacity)
 * + grpc_interceptor.go:116-148 (validateGPUHealthRequest / validateCapacityRequest).
 * Reuses newGRPCServerForTesting from golden_test.go (no helper redefined) and
 * ensureExporter from grpc_decode_test.go (Pitfall 4: apiDecodeErrors must be
 * assigned before any handler that flows through the JSONHandler decode path).
 *
 * Discipline:
 *   - Every test calls ensureExporter(t) first (Pitfall 4 mitigation).
 *   - InvalidArgument paths assert via status.FromError(err) + codes.InvalidArgument
 *     (V5 input validation surface — PROD-05 validators).
 *   - MinScore defaulting test asserts both no-error AND non-nil response.
 *   - Multi-device pagination test asserts TotalDevices count + per-device shape.
 */

package gpumon

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// TestGetEndpointHealth_HappyPath verifies the handler returns a non-nil
// response with zero devices when called against a fresh GPUMonitor
// (GetGPUMetrics on a zero-value monitor returns an empty map).
func TestGetEndpointHealth_HappyPath(t *testing.T) {
	ensureExporter(t)
	s := newGRPCServerForTesting(t)

	req := &GPUHealthRequest{}
	resp, err := s.GetEndpointHealth(context.Background(), req)

	require.NoError(t, err)
	require.NotNil(t, resp)
	require.NotNil(t, resp.Devices, "Devices slice must be initialized (not nil)")
	require.Len(t, resp.Devices, 0, "zero-value monitor must produce zero devices")
}

// TestGetEndpointHealth_InvalidArgument exercises the V5 input validation
// surface (PROD-05). validateGPUHealthRequest rejects DeviceID < -1.
// The handler MUST wrap the validator error in codes.InvalidArgument.
func TestGetEndpointHealth_InvalidArgument(t *testing.T) {
	ensureExporter(t)
	s := newGRPCServerForTesting(t)

	bad := int32(-99) // < -1 (the -1 sentinel = "all devices" is allowed)
	req := &GPUHealthRequest{DeviceID: &bad}

	_, err := s.GetEndpointHealth(context.Background(), req)
	require.Error(t, err, "out-of-bounds DeviceID must produce an error")

	st, ok := status.FromError(err)
	require.True(t, ok, "error must be a gRPC status")
	require.Equal(t, codes.InvalidArgument, st.Code(),
		"validation failure must map to InvalidArgument (V5/PROD-05 surface)")
}

// TestGetEndpointHealth_InvalidEndpointIP exercises the second branch in
// validateGPUHealthRequest (EndpointIP must parse as net.ParseIP when set).
func TestGetEndpointHealth_InvalidEndpointIP(t *testing.T) {
	ensureExporter(t)
	s := newGRPCServerForTesting(t)

	req := &GPUHealthRequest{EndpointIP: "not-a-valid-ip"}
	_, err := s.GetEndpointHealth(context.Background(), req)
	require.Error(t, err)

	st, ok := status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.InvalidArgument, st.Code())
}

// TestQueryCapacity_HappyPath verifies the handler returns a non-nil
// response with TotalDevices=0 when called against a fresh GPUMonitor.
func TestQueryCapacity_HappyPath(t *testing.T) {
	ensureExporter(t)
	s := newGRPCServerForTesting(t)

	req := &CapacityRequest{MinHealthScore: 0.5}
	resp, err := s.QueryCapacity(context.Background(), req)

	require.NoError(t, err)
	require.NotNil(t, resp)
	require.Equal(t, int32(0), resp.TotalDevices)
	require.NotNil(t, resp.DeviceCapacity, "DeviceCapacity slice must be initialized")
}

// TestQueryCapacity_MinScoreDefault verifies that MinHealthScore=0 (the
// "unset" sentinel) does NOT trigger validation rejection. The handler's
// internal fall-back replaces 0 with Thresholds.HealthScoreMin (default 0.4).
// Per RESEARCH §Pattern 5 line 714-721 — verbatim template.
func TestQueryCapacity_MinScoreDefault(t *testing.T) {
	ensureExporter(t)
	s := newGRPCServerForTesting(t)

	req := &CapacityRequest{MinHealthScore: 0}
	resp, err := s.QueryCapacity(context.Background(), req)

	require.NoError(t, err, "MinHealthScore=0 must be the 'unset' sentinel, not a validation error")
	require.NotNil(t, resp)
	require.Equal(t, int32(0), resp.TotalDevices, "zero-value monitor → zero devices")
}

// TestQueryCapacity_InvalidArgument covers validateCapacityRequest's
// out-of-range path (MinHealthScore must be in [0.0, 1.0]).
func TestQueryCapacity_InvalidArgument(t *testing.T) {
	ensureExporter(t)
	s := newGRPCServerForTesting(t)

	// Negative MinHealthScore — invalid.
	_, err := s.QueryCapacity(context.Background(), &CapacityRequest{MinHealthScore: -0.5})
	require.Error(t, err)
	st, ok := status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.InvalidArgument, st.Code(),
		"negative MinHealthScore must map to InvalidArgument")

	// MinHealthScore > 1.0 — invalid.
	_, err = s.QueryCapacity(context.Background(), &CapacityRequest{MinHealthScore: 1.5})
	require.Error(t, err)
	st, ok = status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.InvalidArgument, st.Code())
}

// TestQueryCapacity_MultiDeviceShape exercises the per-device pagination
// path: with N>1 fake GPU metrics injected into the monitor's lastGPUMetrics
// map, the response MUST contain N DeviceCapacity entries with matching
// DeviceIDs.
func TestQueryCapacity_MultiDeviceShape(t *testing.T) {
	ensureExporter(t)
	s := newGRPCServerForTesting(t)

	// Inject N=3 fake GPU metrics. GetGPUMetrics returns a snapshot of
	// lastGPUMetrics; assigning the map directly is the minimal-coupling
	// way to populate it for handler tests.
	s.monitor.lastGPUMetrics = map[int]*GPUMetrics{
		0: {DeviceID: 0, DeviceName: "GPU-0", MemoryTotal: 24 << 30, MemoryFree: 12 << 30},
		1: {DeviceID: 1, DeviceName: "GPU-1", MemoryTotal: 24 << 30, MemoryFree: 8 << 30},
		2: {DeviceID: 2, DeviceName: "GPU-2", MemoryTotal: 24 << 30, MemoryFree: 4 << 30},
	}

	resp, err := s.QueryCapacity(context.Background(), &CapacityRequest{MinHealthScore: 0.5})
	require.NoError(t, err)
	require.NotNil(t, resp)
	require.Equal(t, int32(3), resp.TotalDevices, "TotalDevices must reflect injected device count")
	require.Len(t, resp.DeviceCapacity, 3, "DeviceCapacity must have one entry per device")

	// Collect DeviceIDs (map iteration order is non-deterministic — assert
	// set membership not slice order).
	seen := map[int32]bool{}
	for _, dc := range resp.DeviceCapacity {
		seen[dc.DeviceID] = true
		require.Equal(t, int64(24*1024), dc.MemoryTotalMB,
			"24 GiB → 24576 MiB (1024*24)")
	}
	require.True(t, seen[0])
	require.True(t, seen[1])
	require.True(t, seen[2])
}

// TestGetEndpointHealth_MultiDeviceFilter exercises the DeviceID-filtering
// branch at grpc.go:280. When DeviceID is set (and valid, >= -1), only the
// matching device is returned.
func TestGetEndpointHealth_MultiDeviceFilter(t *testing.T) {
	ensureExporter(t)
	s := newGRPCServerForTesting(t)

	s.monitor.lastGPUMetrics = map[int]*GPUMetrics{
		0: {DeviceID: 0, DeviceName: "GPU-0"},
		1: {DeviceID: 1, DeviceName: "GPU-1"},
	}

	want := int32(1)
	resp, err := s.GetEndpointHealth(context.Background(), &GPUHealthRequest{DeviceID: &want})
	require.NoError(t, err)
	require.NotNil(t, resp)
	require.Len(t, resp.Devices, 1, "DeviceID filter must restrict the response to one device")
	require.Equal(t, int32(1), resp.Devices[0].DeviceID)
	require.Equal(t, "GPU-1", resp.Devices[0].DeviceName)
}

// TestValidateGPUHealthRequest_DirectUnit table-tests the validator's
// three semantic cases: nil request (error), valid request (no error),
// out-of-bounds DeviceID (error). Direct unit assertion on the validator
// — no gRPC wrapping. Locks the V5/PROD-05 contract.
func TestValidateGPUHealthRequest_DirectUnit(t *testing.T) {
	negTwo := int32(-2)  // < -1 (invalid)
	allDevs := int32(-1) // -1 sentinel (valid: "all devices")
	dev0 := int32(0)     // valid

	cases := []struct {
		name    string
		req     *GPUHealthRequest
		wantErr bool
	}{
		{"nil_request_is_error", nil, true},
		{"empty_request_is_valid", &GPUHealthRequest{}, false},
		{"device_id_minus_one_sentinel_is_valid", &GPUHealthRequest{DeviceID: &allDevs}, false},
		{"device_id_zero_is_valid", &GPUHealthRequest{DeviceID: &dev0}, false},
		{"device_id_minus_two_is_invalid", &GPUHealthRequest{DeviceID: &negTwo}, true},
		{"endpoint_ip_garbage_is_invalid", &GPUHealthRequest{EndpointIP: "garbage"}, true},
		{"endpoint_ip_v4_is_valid", &GPUHealthRequest{EndpointIP: "10.0.0.1"}, false},
		{"endpoint_ip_v6_is_valid", &GPUHealthRequest{EndpointIP: "::1"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateGPUHealthRequest(tc.req)
			if tc.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

// TestValidateCapacityRequest_DirectUnit table-tests the second validator.
// Locks the V5/PROD-05 contract for QueryCapacity input bounds.
func TestValidateCapacityRequest_DirectUnit(t *testing.T) {
	cases := []struct {
		name    string
		req     *CapacityRequest
		wantErr bool
	}{
		{"nil_request_is_error", nil, true},
		{"min_score_zero_is_valid", &CapacityRequest{MinHealthScore: 0}, false},
		{"min_score_half_is_valid", &CapacityRequest{MinHealthScore: 0.5}, false},
		{"min_score_one_is_valid", &CapacityRequest{MinHealthScore: 1.0}, false},
		{"min_score_negative_is_invalid", &CapacityRequest{MinHealthScore: -0.1}, true},
		{"min_score_above_one_is_invalid", &CapacityRequest{MinHealthScore: 1.5}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateCapacityRequest(tc.req)
			if tc.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
		})
	}
}
