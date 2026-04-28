package options

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestValidateRejectsBadPort — CONF-04 D-09 port validator rejects out-of-range / non-numeric / empty ports.
// Plan 05-05 un-gate.
func TestValidateRejectsBadPort(t *testing.T) {
	o := DefaultOptions()
	o.PrometheusAddr = "localhost:99999" // out-of-range port
	err := o.Validate()
	require.Error(t, err)
	msg := err.Error()
	require.Contains(t, msg, "prometheus_addr")
	require.Contains(t, msg, "out of range")
}

// TestValidateRejectsBadURL — CONF-04 D-09 URL validator (scheme allowlist http|https).
// Plan 05-05 un-gate.
func TestValidateRejectsBadURL(t *testing.T) {
	o := DefaultOptions()
	o.MCPPrometheusURL = "ftp://prometheus.local"
	err := o.Validate()
	require.Error(t, err)
	msg := err.Error()
	require.Contains(t, msg, "mcp_prometheus_url")
	require.Contains(t, msg, "scheme")
	require.Contains(t, msg, "allowlist")
}

// TestValidateRejectsDurationOutOfBounds — CONF-04 D-09 duration bounds (per CONTEXT.md D-06).
// Plan 05-05 un-gate. Re-asserts Plan 05-03's bounds-check contract under the new
// errors.Join aggregation shape (TestValidateBounds also covers — this is a sanity
// anchor for the CONF-04 plan-level success criterion).
func TestValidateRejectsDurationOutOfBounds(t *testing.T) {
	o := DefaultOptions()
	o.MetricsInterval = 1 // 1ns — well below 100ms floor
	err := o.Validate()
	require.Error(t, err)
	require.Contains(t, err.Error(), "metrics_interval")
}

// TestValidateRejectsMissingPath — CONF-04 D-09 file-existence check for explicit non-empty paths.
// Plan 05-05 un-gate.
//
// Path chosen so it's under /usr (passes traversal — only tests existence) but
// definitely doesn't exist (matches expected error fragment "does not exist").
func TestValidateRejectsMissingPath(t *testing.T) {
	o := DefaultOptions()
	o.Paths.MarkerLibPath = "/usr/local/lib/__nonexistent_libvllm_markers.so"
	err := o.Validate()
	require.Error(t, err)
	msg := err.Error()
	require.Contains(t, msg, "paths.marker_lib_path")
	require.Contains(t, msg, "does not exist")
}

// TestValidateRejectsTraversalPath — CONF-04 D-09 path-traversal validator (T-5-01) — rejects ../etc/passwd.
// Plan 05-05 un-gate. Relative-after-Clean path triggers "must be absolute".
func TestValidateRejectsTraversalPath(t *testing.T) {
	o := DefaultOptions()
	o.Paths.MarkerLibPath = "../etc/passwd"
	err := o.Validate()
	require.Error(t, err)
	msg := err.Error()
	require.Contains(t, msg, "paths.marker_lib_path")
	require.Contains(t, msg, "must be absolute")
}

// TestValidateRejectsPathOutsideAllowlist — rejects /tmp/evil even when absolute (allowlist roots only).
// Plan 05-05 un-gate.
func TestValidateRejectsPathOutsideAllowlist(t *testing.T) {
	o := DefaultOptions()
	o.Paths.MarkerLibPath = "/tmp/evil.so"
	err := o.Validate()
	require.Error(t, err)
	msg := err.Error()
	require.Contains(t, msg, "paths.marker_lib_path")
	require.Contains(t, msg, "not under any allowed root")
}

// TestValidateRejectsNullByte — explicit NUL byte rejection per RESEARCH.md path-traversal vectors.
// Plan 05-05 un-gate.
func TestValidateRejectsNullByte(t *testing.T) {
	o := DefaultOptions()
	o.Paths.MarkerLibPath = "/usr/lib/foo\x00bar"
	err := o.Validate()
	require.Error(t, err)
	require.Contains(t, err.Error(), "NUL byte")
}

// TestValidateRejectsBadMCPTransport — CONF-04 D-09 enum validator (http|stdio).
// Plan 05-05 un-gate.
func TestValidateRejectsBadMCPTransport(t *testing.T) {
	o := DefaultOptions()
	o.MCPTransport = "ws"
	err := o.Validate()
	require.Error(t, err)
	msg := err.Error()
	require.Contains(t, msg, "mcp_transport")
	require.Contains(t, msg, "{http, stdio}")
}

// TestValidateAggregatesMultipleErrors — CONF-04 D-10 errors.Join — emit ALL failures before exit.
// Plan 05-05 un-gate. Three simultaneously-bad fields; assert all three field
// names appear in the joined err.Error() AND the Unwrap()[]error contract
// reports >= 3 children.
func TestValidateAggregatesMultipleErrors(t *testing.T) {
	o := DefaultOptions()
	o.PrometheusAddr = "bad"           // bad host:port
	o.MCPPrometheusURL = "ftp://x"     // bad scheme
	o.MCPTransport = "ws"              // bad enum
	err := o.Validate()
	require.Error(t, err)
	msg := err.Error()
	require.Contains(t, msg, "prometheus_addr")
	require.Contains(t, msg, "mcp_prometheus_url")
	require.Contains(t, msg, "mcp_transport")
	// errors.Join joins per-error .Error() strings with newlines.
	require.GreaterOrEqual(t, strings.Count(msg, "\n"), 2,
		"errors.Join concatenates errors with newlines; 3 errors -> >= 2 newlines")
	// errors.Join exposes children via Unwrap() []error
	if u, ok := err.(interface{ Unwrap() []error }); ok {
		require.GreaterOrEqual(t, len(u.Unwrap()), 3,
			"errors.Join Unwrap()[]error reports each child")
	}
}
