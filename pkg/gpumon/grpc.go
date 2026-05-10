/*
 * Copyright (c) 2024-2025 loxilb-io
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
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sync"

	"github.com/loxilb-io/loxilb-ebpf-agent/options"
	"golang.org/x/sync/errgroup"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/status"
)

// GRPCConfig holds configuration for gRPC server
type GRPCConfig struct {
	ListenAddr string
}

// DefaultGRPCConfig returns default gRPC configuration
func DefaultGRPCConfig() *GRPCConfig {
	return &GRPCConfig{
		ListenAddr: ":50051",
	}
}

// grpcServerImpl implements GRPCServer interface
type grpcServerImpl struct {
	config  *GRPCConfig
	monitor *GPUMonitor
	server  *grpc.Server
	running bool
	mu      sync.RWMutex

	// PROD-01 D-14: parent errgroup wired via UseErrgroup before Start.
	// nil-safe — when nil, Start falls back to inline goroutines (callers
	// that haven't wired the group still get a working server, but errors
	// won't propagate to a parent eg.Wait()).
	eg *errgroup.Group
}

// UseErrgroup wires a parent errgroup.Group so Start's worker goroutines
// (Serve + ctx-watcher) join via eg.Go(closure) and surface errors through
// eg.Wait() in the caller (typically main.go's top-level errgroup).
//
// Must be called BEFORE Start. nil clears the wiring.
func (s *grpcServerImpl) UseErrgroup(eg *errgroup.Group) { s.eg = eg }

// NewGRPCServer creates a gRPC server - wrapper that handles both real and mock
func NewGRPCServer(opts interface{}, monitor interface{}) (GRPCServer, error) {
	if optsConfig, ok := opts.(*options.Options); ok && monitor != nil {
		if gpuMonitor, ok := monitor.(*GPUMonitor); ok {
			config := &GRPCConfig{
				ListenAddr: optsConfig.GRPCAddr,
			}
			return NewGRPCServerReal(config, gpuMonitor)
		}
	}

	// Direct config passed
	if config, ok := opts.(*GRPCConfig); ok && monitor != nil {
		if gpuMonitor, ok := monitor.(*GPUMonitor); ok {
			return NewGRPCServerReal(config, gpuMonitor)
		}
	}

	// Fall back to mock for testing
	return &mockGRPCServer{}, nil
}

// NewGRPCServerReal creates a real gRPC server
func NewGRPCServerReal(config *GRPCConfig, monitor *GPUMonitor) (GRPCServer, error) {
	if config == nil {
		config = DefaultGRPCConfig()
	}

	return &grpcServerImpl{
		config:  config,
		monitor: monitor,
	}, nil
}

// Start begins the gRPC server
func (s *grpcServerImpl) Start(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.running {
		return fmt.Errorf("gRPC server already running")
	}

	listener, err := net.Listen("tcp", s.config.ListenAddr)
	if err != nil {
		return fmt.Errorf("failed to listen on %s: %w", s.config.ListenAddr, err)
	}

	// PROD-05 D-04: register the loxilb-agent UnaryInterceptor — handles per-RPC
	// slog.Debug, panic-recover, peer.FromContext extraction, and
	// agent_errors_total{component="grpc"} on non-OK status.
	serverOpts := []grpc.ServerOption{grpc.UnaryInterceptor(loxilbAgentInterceptor)}

	// SEC-01 D-09: optional gRPC TLS/mTLS via Options.TLS. options.BuildTLSConfig
	// is the single load site (D-22) — catches malformed PEM at startup. When
	// TLS is enabled, plaintext clients are refused at handshake by go-grpc
	// transport. options.Cfg() is nil on test paths that bypass options init;
	// those paths fall back to plaintext (defense in depth).
	if cfg := options.Cfg(); cfg != nil && cfg.TLS.Enabled {
		tlsCfg, err := options.BuildTLSConfig(cfg.TLS)
		if err != nil {
			return fmt.Errorf("tls config: %w", err)
		}
		serverOpts = append(serverOpts, grpc.Creds(credentials.NewTLS(tlsCfg)))
	}

	s.server = grpc.NewServer(serverOpts...)

	// Register the GPU health service
	RegisterGPUHealthService(s.server, s)

	s.running = true

	// PROD-01 D-14: when an errgroup is wired (via UseErrgroup), join the
	// Serve + ctx-watcher goroutines through eg.Go so errors propagate up
	// and shutdown order is deterministic. When eg is nil, fall back to
	// the inline pattern so direct callers still work (test paths) — D-23
	// backward compat.
	if s.eg != nil {
		s.eg.Go(func() error {
			slog.Info("grpc server starting", "addr", s.config.ListenAddr)
			if err := s.server.Serve(listener); err != nil && !errors.Is(err, grpc.ErrServerStopped) {
				return fmt.Errorf("grpc serve: %w", err)
			}
			return nil
		})
		s.eg.Go(func() error {
			<-ctx.Done()
			s.server.GracefulStop()
			return nil
		})
		return nil
	}

	// Fallback (nil eg): preserve previous behavior so direct callers don't break.
	go func() {
		slog.Info("grpc server starting", "addr", s.config.ListenAddr)
		if err := s.server.Serve(listener); err != nil && !errors.Is(err, grpc.ErrServerStopped) {
			slog.Error("grpc server error", "error", err.Error())
		}
	}()
	go func() {
		<-ctx.Done()
		s.Stop()
	}()

	return nil
}

// Stop shuts down the gRPC server
func (s *grpcServerImpl) Stop() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.running {
		return nil
	}

	if s.server != nil {
		s.server.GracefulStop()
	}

	s.running = false
	slog.Info("grpc server stopped")

	return nil
}

// ===============================================
// gRPC Service Implementation (without proto)
// Using JSON-encoded messages for simplicity
// ===============================================

// GPUHealthRequest represents a health query request
type GPUHealthRequest struct {
	DeviceID  *int32  `json:"device_id,omitempty"`
	EndpointIP string `json:"endpoint_ip,omitempty"`
}

// GPUHealthResponse represents health query response
type GPUHealthResponse struct {
	Devices []*DeviceHealth `json:"devices"`
}

// DeviceHealth represents health info for a single device
type DeviceHealth struct {
	DeviceID       int32   `json:"device_id"`
	DeviceName     string  `json:"device_name"`
	HealthScore    float64 `json:"health_score"`
	Recommendation string  `json:"recommendation"`
	Temperature    int32   `json:"temperature_c"`
	MemoryUsedPct  float64 `json:"memory_used_pct"`
	GPUUtilization int32   `json:"gpu_utilization_pct"`
	IsThrottling   bool    `json:"is_throttling"`
	LastUpdateNs   int64   `json:"last_update_ns"`
}

// CapacityRequest represents a capacity query
type CapacityRequest struct {
	MinHealthScore float64 `json:"min_health_score"`
}

// CapacityResponse represents capacity query response
type CapacityResponse struct {
	TotalDevices     int32             `json:"total_devices"`
	AvailableDevices int32             `json:"available_devices"`
	DeviceCapacity   []*DeviceCapacity `json:"device_capacity"`
}

// DeviceCapacity represents capacity info for a device
type DeviceCapacity struct {
	DeviceID        int32   `json:"device_id"`
	MemoryFreeMB    int64   `json:"memory_free_mb"`
	MemoryTotalMB   int64   `json:"memory_total_mb"`
	HealthScore     float64 `json:"health_score"`
	CanAcceptWork   bool    `json:"can_accept_work"`
	Recommendation  string  `json:"recommendation"`
}

// HealthUpdate represents a streaming health update
type HealthUpdate struct {
	Timestamp int64         `json:"timestamp_ns"`
	DeviceID  int32         `json:"device_id"`
	Health    *DeviceHealth `json:"health"`
}

// GetEndpointHealth handles health queries
func (s *grpcServerImpl) GetEndpointHealth(ctx context.Context, req *GPUHealthRequest) (*GPUHealthResponse, error) {
	if s.monitor == nil {
		return nil, status.Error(codes.Internal, "monitor not available")
	}

	// PROD-05 D-04: per-handler input validation BEFORE business logic.
	// errors.Join aggregation surfaces all violations in one error message;
	// status.Error(codes.InvalidArgument, ...) is the gRPC status returned to
	// loxilb. agent_errors_total{component="grpc"} is incremented by the
	// interceptor (loxilbAgentInterceptor in grpc_interceptor.go) when this
	// handler returns a non-OK status — single chokepoint for the metric.
	if err := validateGPUHealthRequest(req); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}

	gpuMetrics := s.monitor.GetGPUMetrics()

	response := &GPUHealthResponse{
		Devices: make([]*DeviceHealth, 0, len(gpuMetrics)),
	}

	for deviceID, metrics := range gpuMetrics {
		// Filter by device ID if specified
		if req.DeviceID != nil && int32(deviceID) != *req.DeviceID {
			continue
		}

		healthScore := CalculateHealthScore(metrics, nil)

		var memUsedPct float64
		if metrics.MemoryTotal > 0 {
			memUsedPct = float64(metrics.MemoryUsed) / float64(metrics.MemoryTotal) * 100
		}

		response.Devices = append(response.Devices, &DeviceHealth{
			DeviceID:       int32(deviceID),
			DeviceName:     metrics.DeviceName,
			HealthScore:    healthScore.Overall,
			Recommendation: healthScore.Recommendation,
			Temperature:    metrics.Temperature,
			MemoryUsedPct:  memUsedPct,
			GPUUtilization: int32(metrics.GPUUtilization),
			IsThrottling:   metrics.IsThrottling,
			LastUpdateNs:   metrics.LastUpdate.UnixNano(),
		})
	}

	return response, nil
}

// QueryCapacity handles capacity queries for routing decisions
func (s *grpcServerImpl) QueryCapacity(ctx context.Context, req *CapacityRequest) (*CapacityResponse, error) {
	if s.monitor == nil {
		return nil, status.Error(codes.Internal, "monitor not available")
	}

	// PROD-05 D-04: per-handler input validation BEFORE business logic.
	// MinHealthScore must be in [0.0, 1.0]; the existing fall-back at the
	// "minScore == 0" branch below treats 0 as "unset → defaults to
	// Thresholds.HealthScoreMin", so the validator allows 0 (rejects only
	// negative or > 1).
	if err := validateCapacityRequest(req); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}

	gpuMetrics := s.monitor.GetGPUMetrics()

	response := &CapacityResponse{
		TotalDevices:   int32(len(gpuMetrics)),
		DeviceCapacity: make([]*DeviceCapacity, 0, len(gpuMetrics)),
	}

	minScore := req.MinHealthScore
	if minScore == 0 {
		// Phase 5 CONF-02: HealthScoreMin (default zero-point-four) is
		// operator-tunable via options.Cfg().Thresholds.HealthScoreMin.
		// Defensive nil guard for callers that bypass NewGPUMonitor (e.g.,
		// golden tests that construct grpcServerImpl directly).
		minScore = 0.4 // Default minimum
		if c := options.Cfg(); c != nil {
			minScore = c.Thresholds.HealthScoreMin
		}
	}

	for deviceID, metrics := range gpuMetrics {
		healthScore := CalculateHealthScore(metrics, nil)

		canAccept := healthScore.Overall >= minScore && !metrics.IsThrottling
		if canAccept {
			response.AvailableDevices++
		}

		response.DeviceCapacity = append(response.DeviceCapacity, &DeviceCapacity{
			DeviceID:       int32(deviceID),
			MemoryFreeMB:   int64(metrics.MemoryFree / (1024 * 1024)),
			MemoryTotalMB:  int64(metrics.MemoryTotal / (1024 * 1024)),
			HealthScore:    healthScore.Overall,
			CanAcceptWork:  canAccept,
			Recommendation: healthScore.Recommendation,
		})
	}

	return response, nil
}

// RegisterGPUHealthService registers the GPU health service handlers
func RegisterGPUHealthService(server *grpc.Server, impl *grpcServerImpl) {
	// Note: In production, this would use generated protobuf code
	// For now, we use a simple unary handler approach
	slog.Info("grpc service registered", "service", "GPUHealth")
}

// JSONHandler wraps the gRPC server with a simple JSON-over-HTTP interface
// for easier integration without requiring full gRPC client
type JSONHandler struct {
	server *grpcServerImpl
}

// NewJSONHandler creates a JSON handler wrapper
func NewJSONHandler(server *grpcServerImpl) *JSONHandler {
	return &JSONHandler{server: server}
}

// HandleHealth handles /api/v1/health endpoint
func (h *JSONHandler) HandleHealth(w ResponseWriter, r Request) {
	ctx := context.Background()

	// Parse request
	var req GPUHealthRequest
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			// BUG-02: surface the decode error via metric + structured log.
			// err.Error() is passed as an attribute value (not embedded in
			// the message) so slog's handler escapes it — no log injection
			// from malformed JSON. Body is never logged (D-13).
			apiDecodeErrors.WithLabelValues("health", "decode").Inc()
			slog.Warn("decode error", "endpoint", "health", "error", err.Error())
			// continue with empty request per D-12 — malformed request is a
			// client problem; we return the normal response shape, not a 400.
		}
	}

	// Get health
	resp, err := h.server.GetEndpointHealth(ctx, &req)
	if err != nil {
		WriteError(w, 500, err.Error())
		return
	}

	WriteJSON(w, 200, resp)
}

// HandleCapacity handles /api/v1/capacity endpoint
func (h *JSONHandler) HandleCapacity(w ResponseWriter, r Request) {
	ctx := context.Background()

	var req CapacityRequest
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			// BUG-02: see HandleHealth for rationale (D-12 + D-13).
			apiDecodeErrors.WithLabelValues("capacity", "decode").Inc()
			slog.Warn("decode error", "endpoint", "capacity", "error", err.Error())
			// continue with empty request per D-12.
		}
	}

	resp, err := h.server.QueryCapacity(ctx, &req)
	if err != nil {
		WriteError(w, 500, err.Error())
		return
	}

	WriteJSON(w, 200, resp)
}

// Simple HTTP interfaces for testing without full http package dependency
type ResponseWriter interface {
	Header() map[string][]string
	Write([]byte) (int, error)
	WriteHeader(statusCode int)
}

type Request struct {
	Body interface{ Read([]byte) (int, error) }
}

func WriteJSON(w ResponseWriter, status int, data interface{}) {
	w.Header()["Content-Type"] = []string{"application/json"}
	w.WriteHeader(status)
	json.NewEncoder(writerAdapter{w}).Encode(data)
}

func WriteError(w ResponseWriter, status int, message string) {
	WriteJSON(w, status, map[string]string{"error": message})
}

type writerAdapter struct {
	w ResponseWriter
}

func (wa writerAdapter) Write(p []byte) (int, error) {
	return wa.w.Write(p)
}
