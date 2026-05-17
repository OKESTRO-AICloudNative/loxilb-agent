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

// Plan 9.1-07 iter#6 — export coverage uplift for pkg/gpumon/grpc.go top-
// level helpers that survived iter#5 unmeasured:
//
//   - WriteError(w, status, message)        (0% → 100%)
//   - WriteJSON(w, status, data)            (covered via WriteError but pinned)
//   - DefaultGRPCConfig()                   (constructor field assertion)
//   - NewGRPCServer(...) fallback paths     (mock + real + bad-args)
//   - NewJSONHandler                        (trivial wrapper)
//
// All tests run on Darwin + Linux because grpc.go has no build-tag.

package gpumon

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// iter6FakeResponseWriter is a build-tag-agnostic stand-in for the
// ResponseWriter interface declared in grpc.go (Header/Write/WriteHeader).
// The sibling fakeResponseWriter type in grpc_decode_test.go is gated by
// //go:build linux; this stand-in lets iter#6 grpc tests run on both
// Darwin and Linux without duplicating the linux-only build constraint.
type iter6FakeResponseWriter struct {
	header map[string][]string
	body   bytes.Buffer
	status int
}

func (f *iter6FakeResponseWriter) Header() map[string][]string {
	if f.header == nil {
		f.header = make(map[string][]string)
	}
	return f.header
}

func (f *iter6FakeResponseWriter) Write(b []byte) (int, error) { return f.body.Write(b) }
func (f *iter6FakeResponseWriter) WriteHeader(s int)           { f.status = s }

// TestDefaultGRPCConfig_PopulatesListenAddr — constructor returns the
// default listen address (grpc.go:42-46).
func TestDefaultGRPCConfig_PopulatesListenAddr(t *testing.T) {
	cfg := DefaultGRPCConfig()
	require.NotNil(t, cfg, "DefaultGRPCConfig must return non-nil")
	assert.Equal(t, ":50051", cfg.ListenAddr,
		"default ListenAddr must be ':50051' (grpc.go:44)")
}

// TestWriteError_WritesStatusAndJSON — grpc.go:449-451: WriteError builds
// {"error": message} and forwards to WriteJSON with the supplied status.
// Asserts: status code stored on writer, body is valid JSON with the
// expected error field, Content-Type header set to application/json.
func TestWriteError_WritesStatusAndJSON(t *testing.T) {
	w := &iter6FakeResponseWriter{}
	WriteError(w, 500, "test-failure-iter6")

	// Status is written via WriteHeader.
	assert.Equal(t, 500, w.status,
		"WriteError must call WriteHeader with the supplied status")

	// Content-Type header is set by WriteJSON (the inner call).
	ct := w.Header()["Content-Type"]
	require.Len(t, ct, 1, "Content-Type header must be set exactly once")
	assert.Equal(t, "application/json", ct[0])

	// Body is a JSON object with the error message.
	var got map[string]string
	require.NoError(t, json.Unmarshal(w.body.Bytes(), &got),
		"WriteError body must be valid JSON")
	assert.Equal(t, "test-failure-iter6", got["error"],
		"JSON body must contain the supplied error message")
}

// TestWriteError_VariousStatusCodes — exercises a range of status codes
// (400 / 404 / 500 / 503). The writer must record each verbatim.
func TestWriteError_VariousStatusCodes(t *testing.T) {
	for _, status := range []int{400, 404, 500, 503} {
		status := status
		t.Run("status_"+itoa(status), func(t *testing.T) {
			w := &iter6FakeResponseWriter{}
			WriteError(w, status, "msg")
			assert.Equal(t, status, w.status)
		})
	}
}

// TestWriteJSON_SerializesDataStruct — grpc.go:443-447 directly: writes a
// JSON-marshaled struct + status + Content-Type.
func TestWriteJSON_SerializesDataStruct(t *testing.T) {
	type payload struct {
		Foo string `json:"foo"`
		Bar int    `json:"bar"`
	}
	w := &iter6FakeResponseWriter{}
	WriteJSON(w, 200, payload{Foo: "hi", Bar: 42})

	assert.Equal(t, 200, w.status)
	assert.Equal(t, []string{"application/json"}, w.Header()["Content-Type"])

	// Body should decode to the same shape.
	var got payload
	require.NoError(t, json.Unmarshal(w.body.Bytes(), &got))
	assert.Equal(t, "hi", got.Foo)
	assert.Equal(t, 42, got.Bar)
}

// TestNewJSONHandler_WrapsServer — the constructor is a trivial wrapper;
// asserting it returns non-nil and stores the server pointer locks that
// invariant. We construct the server directly (not via newGRPCServerForTesting
// from golden_test.go which is //go:build linux-gated) so this test runs on
// Darwin as well.
func TestNewJSONHandler_WrapsServer(t *testing.T) {
	s := &grpcServerImpl{monitor: &GPUMonitor{}}
	h := NewJSONHandler(s)
	require.NotNil(t, h, "NewJSONHandler must return a non-nil handler")
	assert.Same(t, s, h.server,
		"NewJSONHandler must store the supplied *grpcServerImpl pointer verbatim")
}

// TestNewGRPCServer_NilArgsFallback — grpc.go:71-89: when args don't match
// any known shape, NewGRPCServer falls back to the mock implementation.
// Passing nil opts AND nil monitor → mock.
func TestNewGRPCServer_NilArgsFallback(t *testing.T) {
	srv, err := NewGRPCServer(nil, nil)
	require.NoError(t, err, "NewGRPCServer must not return error on fallback path")
	require.NotNil(t, srv, "NewGRPCServer must return a non-nil server (mock)")

	// The fallback returns a mockGRPCServer (defined in types.go).
	_, isMock := srv.(*mockGRPCServer)
	assert.True(t, isMock, "fallback must return *mockGRPCServer")
}

// TestNewGRPCServer_RealConfigPath — passing a *GRPCConfig + monitor:
// constructs the real server via NewGRPCServerReal.
func TestNewGRPCServer_RealConfigPath(t *testing.T) {
	cfg := &GRPCConfig{ListenAddr: ":0"} // ":0" lets the OS pick a port if Start runs
	monitor := &GPUMonitor{}

	srv, err := NewGRPCServer(cfg, monitor)
	require.NoError(t, err)
	require.NotNil(t, srv)

	// Real path returns *grpcServerImpl.
	impl, ok := srv.(*grpcServerImpl)
	require.True(t, ok, "real path must return *grpcServerImpl")
	require.NotNil(t, impl.config)
	assert.Equal(t, ":0", impl.config.ListenAddr)
	assert.Same(t, monitor, impl.monitor)
}

// TestNewGRPCServerReal_NilConfigUsesDefault — when config is nil,
// NewGRPCServerReal falls back to DefaultGRPCConfig.
func TestNewGRPCServerReal_NilConfigUsesDefault(t *testing.T) {
	srv, err := NewGRPCServerReal(nil, &GPUMonitor{})
	require.NoError(t, err)
	require.NotNil(t, srv)

	impl, ok := srv.(*grpcServerImpl)
	require.True(t, ok)
	assert.Equal(t, ":50051", impl.config.ListenAddr,
		"nil config must fall back to DefaultGRPCConfig (':50051')")
}

// itoa is a tiny dependency-free integer-to-string helper used in the
// status-code subtest names above. Keeps the test file self-contained
// without pulling fmt or strconv into the import set.
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var digits []byte
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	return string(digits)
}

// TestWriteError_MessageWithSpecialCharacters — JSON-escape boundary
// (quote + newline + backslash). The decoded message must equal the input.
func TestWriteError_MessageWithSpecialCharacters(t *testing.T) {
	w := &iter6FakeResponseWriter{}
	msg := `quote " and newline ` + "\n" + ` and backslash \`
	WriteError(w, 422, msg)

	var got map[string]string
	require.NoError(t, json.Unmarshal(w.body.Bytes(), &got))
	assert.Equal(t, msg, got["error"],
		"WriteError must JSON-escape all special chars and preserve the original message after round-trip")
	assert.True(t, strings.Contains(w.body.String(), `\"`),
		"raw output must contain JSON-escaped quote")
}
