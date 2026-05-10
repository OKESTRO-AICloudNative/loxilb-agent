/*
 * Copyright (c) 2024 loxilb-io
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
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
	"strings"
	"sync"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// PROD-05 / Phase 6 D-04 + D-05 tests for the gRPC UnaryServerInterceptor and
// per-handler validators.
//
// Build-tag note: this file does NOT carry //go:build linux, matching
// pkg/gpumon/grpc.go's convention (also no tag). The Wave 0 scaffold from
// Plan 06-01 carried //go:build linux; un-gating drops the tag (checker W5).

// grpcInterceptorMu guards agentErrorsTotal swaps so tests don't race when
// run in parallel with other self-metrics-touching tests.
var grpcInterceptorMu sync.Mutex

// int32Ptr is a tiny helper to construct *int32 literals — GPUHealthRequest's
// DeviceID is *int32 (pkg/gpumon/grpc.go:151), so test fixtures need pointer
// values not raw ints.
func int32Ptr(v int32) *int32 { return &v }

func ensureSelfMetricsForInterceptor(t *testing.T) {
	t.Helper()
	if agentErrorsTotal != nil {
		return
	}
	registerErrorsTotal(prometheus.NewRegistry())
}

func TestInterceptorIncrementsErrorCounter(t *testing.T) {
	grpcInterceptorMu.Lock()
	defer grpcInterceptorMu.Unlock()
	ensureSelfMetricsForInterceptor(t)

	before := testutil.ToFloat64(agentErrorsTotal.WithLabelValues("grpc"))
	info := &grpc.UnaryServerInfo{FullMethod: "/test.Method"}
	handler := func(ctx context.Context, req interface{}) (interface{}, error) {
		return nil, status.Error(codes.InvalidArgument, "test")
	}
	_, err := loxilbAgentInterceptor(context.Background(), nil, info, handler)
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("want InvalidArgument, got %v", err)
	}
	after := testutil.ToFloat64(agentErrorsTotal.WithLabelValues("grpc"))
	if after-before != 1 {
		t.Fatalf("counter delta want 1, got %v -> %v", before, after)
	}
}

func TestInterceptorRecoversPanic(t *testing.T) {
	grpcInterceptorMu.Lock()
	defer grpcInterceptorMu.Unlock()
	ensureSelfMetricsForInterceptor(t)

	before := testutil.ToFloat64(agentErrorsTotal.WithLabelValues("grpc"))
	info := &grpc.UnaryServerInfo{FullMethod: "/test.Panic"}
	handler := func(ctx context.Context, req interface{}) (interface{}, error) {
		panic("boom")
	}
	_, err := loxilbAgentInterceptor(context.Background(), nil, info, handler)
	if status.Code(err) != codes.Internal {
		t.Fatalf("want Internal after panic-recover, got %v", err)
	}
	after := testutil.ToFloat64(agentErrorsTotal.WithLabelValues("grpc"))
	if after-before != 1 {
		t.Fatalf("counter must increment on panic-recover, before=%v after=%v", before, after)
	}
}

func TestValidateRequestRejectsBadDeviceID(t *testing.T) {
	// DeviceID is *int32 (grpc.go:151). Below the -1 "all devices" sentinel.
	req := &GPUHealthRequest{
		DeviceID: int32Ptr(-2),
	}
	err := validateGPUHealthRequest(req)
	if err == nil {
		t.Fatal("want validation error for DeviceID=-2")
	}
	if !strings.Contains(err.Error(), "device_id") {
		t.Fatalf("error must mention device_id: %v", err)
	}
}

func TestValidateRequestRejectsBadEndpointIP(t *testing.T) {
	req := &GPUHealthRequest{
		EndpointIP: "not-an-ip",
	}
	err := validateGPUHealthRequest(req)
	if err == nil {
		t.Fatal("want validation error for malformed EndpointIP")
	}
	if !strings.Contains(err.Error(), "endpoint_ip") {
		t.Fatalf("error must mention endpoint_ip: %v", err)
	}
}

func TestValidateRequestAcceptsAllDevicesSentinel(t *testing.T) {
	// DeviceID = -1 (all-devices sentinel per D-04) + empty EndpointIP must validate.
	req := &GPUHealthRequest{
		DeviceID:   int32Ptr(-1),
		EndpointIP: "",
	}
	if err := validateGPUHealthRequest(req); err != nil {
		t.Fatalf("DeviceID=-1 + empty EndpointIP must validate cleanly, got %v", err)
	}
	// Unset DeviceID (nil pointer) + valid IP must validate.
	req = &GPUHealthRequest{
		DeviceID:   nil,
		EndpointIP: "192.0.2.1",
	}
	if err := validateGPUHealthRequest(req); err != nil {
		t.Fatalf("nil DeviceID + valid EndpointIP must validate, got %v", err)
	}
}
