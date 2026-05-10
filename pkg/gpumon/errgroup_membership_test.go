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
	"os"
	"strings"
	"testing"

	"golang.org/x/sync/errgroup"
)

// TestGRPCServerJoinsErrgroup pins PROD-01 D-14: grpcServerImpl exposes
// UseErrgroup(*errgroup.Group) so its Serve + ctx-watcher goroutines join
// the parent group via eg.Go and propagate errors / shutdown order through
// eg.Wait() in main.go.
func TestGRPCServerJoinsErrgroup(t *testing.T) {
	s := &grpcServerImpl{}
	var eg errgroup.Group
	s.UseErrgroup(&eg) // compile + assignment exercise

	if s.eg != &eg {
		t.Fatalf("UseErrgroup did not wire eg field on grpcServerImpl")
	}

	src, err := os.ReadFile("grpc.go")
	if err != nil {
		t.Fatalf("read grpc.go: %v", err)
	}
	body := string(src)
	if strings.Count(body, "s.eg.Go(") < 2 {
		t.Fatalf("expected ≥2 s.eg.Go(...) call sites in grpc.go (Serve + ctx-watcher closures); got %d", strings.Count(body, "s.eg.Go("))
	}
	if !strings.Contains(body, "errors.Is(err, grpc.ErrServerStopped)") {
		t.Fatalf("expected errors.Is(err, grpc.ErrServerStopped) sentinel filtering in grpc.go (D-12)")
	}
	if !strings.Contains(body, "s.server.GracefulStop()") {
		t.Fatalf("expected GracefulStop() invocation in ctx-watcher closure")
	}
}

// TestPrometheusJoinsErrgroup pins PROD-01 D-14 for prometheusExporterImpl.
func TestPrometheusJoinsErrgroup(t *testing.T) {
	e := &prometheusExporterImpl{}
	var eg errgroup.Group
	e.UseErrgroup(&eg) // compile + assignment exercise

	if e.eg != &eg {
		t.Fatalf("UseErrgroup did not wire eg field on prometheusExporterImpl")
	}

	src, err := os.ReadFile("prometheus.go")
	if err != nil {
		t.Fatalf("read prometheus.go: %v", err)
	}
	body := string(src)
	if strings.Count(body, "e.eg.Go(") < 2 {
		t.Fatalf("expected ≥2 e.eg.Go(...) call sites in prometheus.go; got %d", strings.Count(body, "e.eg.Go("))
	}
	if !strings.Contains(body, "errors.Is(err, http.ErrServerClosed)") {
		t.Fatalf("expected errors.Is(err, http.ErrServerClosed) sentinel filtering in prometheus.go (D-12)")
	}
	if !strings.Contains(body, "e.server.Shutdown(") {
		t.Fatalf("expected e.server.Shutdown(...) invocation in ctx-watcher closure")
	}
}

// TestMonitorWiresInnerErrgroups pins PROD-01: GPUMonitor.Start propagates
// the parent errgroup to grpcServer + prometheus exporter via UseErrgroup
// BEFORE invoking their Start methods.
func TestMonitorWiresInnerErrgroups(t *testing.T) {
	src, err := os.ReadFile("monitor.go")
	if err != nil {
		t.Fatalf("read monitor.go: %v", err)
	}
	body := string(src)

	if !strings.Contains(body, "func (g *GPUMonitor) UseErrgroup(") {
		t.Fatalf("monitor.go missing GPUMonitor.UseErrgroup setter (PROD-01 D-14)")
	}
	if !strings.Contains(body, "UseErrgroup(g.eg)") {
		t.Fatalf("monitor.go missing UseErrgroup(g.eg) propagation to inner servers")
	}
}
