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
	"bytes"
	"io"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/require"
)

// fakeResponseWriter is a minimal test stand-in for the grpc.go ResponseWriter
// interface (Header/Write/WriteHeader). It captures body + status for later
// assertion if tests ever need to inspect the response shape.
type fakeResponseWriter struct {
	header map[string][]string
	body   bytes.Buffer
	status int
}

func (f *fakeResponseWriter) Header() map[string][]string {
	if f.header == nil {
		f.header = make(map[string][]string)
	}
	return f.header
}

func (f *fakeResponseWriter) Write(b []byte) (int, error) { return f.body.Write(b) }
func (f *fakeResponseWriter) WriteHeader(s int)           { f.status = s }

// ensureExporter guarantees the package-level apiDecodeErrors CounterVec (see
// prometheus.go) is assigned before the handler runs. We use an isolated
// prometheus.NewRegistry() + a freshly-built CounterVec with the production
// shape, then assign the package-level singleton directly. This sidesteps
// NewPrometheusExporterReal entirely — that constructor uses
// prometheus.DefaultRegisterer, which would panic on second registration if
// any other test (now or later) also wired through the real exporter path.
//
// double-registration resolution: Option a — isolated test registry. Chosen
// after inspecting golden_test.go: that file constructs grpcServerImpl
// directly and never calls NewPrometheusExporterReal, so nothing else in the
// package touches DefaultRegisterer today. Option (a) is strictly additive and
// cannot break existing tests even if future tests introduce their own
// exporter constructions.
func ensureExporter(t *testing.T) {
	t.Helper()
	if apiDecodeErrors != nil {
		return
	}
	reg := prometheus.NewRegistry()
	cv := prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: "loxilb_agent",
			Name:      "api_decode_errors_total",
			Help:      "API request decode errors by endpoint and error type",
		},
		[]string{"endpoint", "error_type"},
	)
	reg.MustRegister(cv)
	apiDecodeErrors = cv
}

// TestHandleHealthDecodeError (BUG-02) — asserts apiDecodeErrors increments
// on malformed JSON to HandleHealth. Double-registration resolution: Option (a)
// (isolated test registry; see ensureExporter docstring).
func TestHandleHealthDecodeError(t *testing.T) {
	ensureExporter(t)
	handler := NewJSONHandler(newGRPCServerForTesting(t))

	req := Request{Body: io.NopCloser(strings.NewReader("{not json"))}
	w := &fakeResponseWriter{}

	before := testutil.ToFloat64(apiDecodeErrors.WithLabelValues("health", "decode"))
	handler.HandleHealth(w, req)
	after := testutil.ToFloat64(apiDecodeErrors.WithLabelValues("health", "decode"))

	require.Equal(t, before+1, after, "apiDecodeErrors{health,decode} must increment by 1 on malformed JSON")
}

// TestHandleCapacityDecodeError (BUG-02) — analog of TestHandleHealthDecodeError
// for HandleCapacity. Double-registration resolution: Option (a).
func TestHandleCapacityDecodeError(t *testing.T) {
	ensureExporter(t)
	handler := NewJSONHandler(newGRPCServerForTesting(t))

	req := Request{Body: io.NopCloser(strings.NewReader("{not json"))}
	w := &fakeResponseWriter{}

	before := testutil.ToFloat64(apiDecodeErrors.WithLabelValues("capacity", "decode"))
	handler.HandleCapacity(w, req)
	after := testutil.ToFloat64(apiDecodeErrors.WithLabelValues("capacity", "decode"))

	require.Equal(t, before+1, after, "apiDecodeErrors{capacity,decode} must increment by 1 on malformed JSON")
}
