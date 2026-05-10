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
	"errors"
	"fmt"
	"log/slog"
	"net"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"
)

// PROD-05 / Phase 6 D-04 + D-05.
//
// loxilbAgentInterceptor is the single UnaryServerInterceptor registered
// on the gRPC server at pkg/gpumon/grpc.go:102. It handles four
// cross-cutting concerns:
//   1. per-RPC slog.Debug log (method, peer_addr, peer_cn, status, latency_ms)
//   2. agent_errors_total{component="grpc"} increment on non-OK status
//   3. panic-recover -> codes.Internal (agent must not crash on one bad RPC)
//   4. peer.FromContext extraction; TLS PeerCertificates[0].Subject.CommonName
//      surfaces in peer_cn (SEC-01 hook for Plan 06-08)
//
// Authz stays implicit (D-05): when tls.require_client_cert=true, the
// configured CA is the trust anchor; no per-CN allow-list in v1.
//
// Build-tag convention: this file (grpc_interceptor.go) carries NO
// //go:build linux tag, matching pkg/gpumon/grpc.go (also no tag) which is
// the closest analog. Pure-Go production sources in pkg/gpumon/ do not carry
// the linux tag; only CGO-bound files (gpuebpf_linux.go, nvml_linux.go,
// types_linux.go) do. Checker W5 verified.
func loxilbAgentInterceptor(
	ctx context.Context,
	req interface{},
	info *grpc.UnaryServerInfo,
	handler grpc.UnaryHandler,
) (resp interface{}, err error) {
	start := time.Now()

	// Peer extraction (cheap; nil-safe — peer.FromContext returns
	// (nil, false) on plaintext / non-grpc context).
	var peerAddr, peerCN string
	if p, ok := peer.FromContext(ctx); ok {
		if p.Addr != nil {
			peerAddr = p.Addr.String()
		}
		if tlsInfo, ok := p.AuthInfo.(credentials.TLSInfo); ok {
			if len(tlsInfo.State.PeerCertificates) > 0 {
				peerCN = tlsInfo.State.PeerCertificates[0].Subject.CommonName
			}
		}
	}

	// Panic-recover (D-04 cross-cutting concern #3). MUST happen via
	// defer so it covers any panic in the handler call below.
	defer func() {
		if r := recover(); r != nil {
			slog.Error("grpc panic recovered",
				"method", info.FullMethod, "panic", fmt.Sprintf("%v", r))
			recordError(ComponentGRPC, fmt.Errorf("panic: %v", r))
			err = status.Error(codes.Internal, "internal server error")
		}
	}()

	resp, err = handler(ctx, req)

	statusCode := codes.OK
	if err != nil {
		statusCode = status.Code(err)
		recordError(ComponentGRPC, err) // D-11 typed-enum increment
	}

	slog.Debug("grpc rpc",
		"method", info.FullMethod,
		"peer_addr", peerAddr,
		"peer_cn", peerCN,
		"status", statusCode.String(),
		"latency_ms", time.Since(start).Milliseconds(),
	)
	return resp, err
}

// validateGPUHealthRequest enforces D-04 input bounds on
// pkg/gpumon/grpc.go:149-153 GPUHealthRequest:
//   - DeviceID is *int32 (nil = unset is allowed); when non-nil, *DeviceID
//     must be >= -1 (-1 sentinel = "all devices" per D-04)
//   - EndpointIP, when non-empty, parses as net.ParseIP
//
// GPUHealthRequest has NO MinHealthScore field (verified at grpc.go:149-153).
// The MinHealthScore bounds check lives in validateCapacityRequest only.
//
// Returns errors.Join aggregation (Phase 5 D-10 lineage) so the operator
// gets all failures at once. Caller wraps the returned error with
// status.Error(codes.InvalidArgument, err.Error()).
func validateGPUHealthRequest(r *GPUHealthRequest) error {
	if r == nil {
		return fmt.Errorf("request is nil")
	}
	var errs []error
	if r.DeviceID != nil && *r.DeviceID < -1 {
		errs = append(errs, fmt.Errorf("device_id must be >= -1 (-1 = all devices), got %d", *r.DeviceID))
	}
	if r.EndpointIP != "" && net.ParseIP(r.EndpointIP) == nil {
		errs = append(errs, fmt.Errorf("endpoint_ip is not a valid IP: %q", r.EndpointIP))
	}
	return errors.Join(errs...)
}

// validateCapacityRequest enforces D-04 bounds on
// pkg/gpumon/grpc.go:173-176 CapacityRequest:
//   - MinHealthScore is float64 ∈ [0.0, 1.0]; the existing handler at
//     grpc.go:256-265 treats MinHealthScore == 0 as "unset → fall back to
//     Thresholds.HealthScoreMin", so 0 is a valid value (not a violation).
//     Reject only values that are negative or > 1.
//
// Returns errors.Join aggregation (Phase 5 D-10 lineage). Caller wraps the
// returned error with status.Error(codes.InvalidArgument, err.Error()).
func validateCapacityRequest(r *CapacityRequest) error {
	if r == nil {
		return fmt.Errorf("request is nil")
	}
	var errs []error
	if r.MinHealthScore < 0 || r.MinHealthScore > 1 {
		errs = append(errs, fmt.Errorf("min_health_score must be in [0.0, 1.0] (0 = unset → defaults to Thresholds.HealthScoreMin), got %f", r.MinHealthScore))
	}
	return errors.Join(errs...)
}
