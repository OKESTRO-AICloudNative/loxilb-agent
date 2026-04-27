package options

import "testing"

// TestValidateRejectsBadPort — CONF-04 D-09 port validator rejects out-of-range / non-numeric / empty ports
func TestValidateRejectsBadPort(t *testing.T) {
	t.Skip("un-gated by Plan 05 (CONF-04 expanded validation)")
}

// TestValidateRejectsBadURL — CONF-04 D-09 URL validator (scheme allowlist http|https)
func TestValidateRejectsBadURL(t *testing.T) {
	t.Skip("un-gated by Plan 05 (CONF-04 expanded validation)")
}

// TestValidateRejectsDurationOutOfBounds — CONF-04 D-09 duration bounds (per CONTEXT.md D-06)
func TestValidateRejectsDurationOutOfBounds(t *testing.T) {
	t.Skip("un-gated by Plan 05 (CONF-04 expanded validation)")
}

// TestValidateRejectsMissingPath — CONF-04 D-09 file-existence check for explicit non-empty paths
func TestValidateRejectsMissingPath(t *testing.T) {
	t.Skip("un-gated by Plan 05 (CONF-04 expanded validation)")
}

// TestValidateRejectsTraversalPath — CONF-04 D-09 path-traversal validator (T-5-01) — rejects ../etc/passwd
func TestValidateRejectsTraversalPath(t *testing.T) {
	t.Skip("un-gated by Plan 05 (CONF-04 expanded validation)")
}

// TestValidateRejectsPathOutsideAllowlist — rejects /tmp/evil even when absolute (allowlist roots only)
func TestValidateRejectsPathOutsideAllowlist(t *testing.T) {
	t.Skip("un-gated by Plan 05 (CONF-04 expanded validation)")
}

// TestValidateRejectsNullByte — explicit NUL byte rejection per RESEARCH.md path-traversal vectors
func TestValidateRejectsNullByte(t *testing.T) {
	t.Skip("un-gated by Plan 05 (CONF-04 expanded validation)")
}

// TestValidateRejectsBadMCPTransport — CONF-04 D-09 enum validator (http|stdio)
func TestValidateRejectsBadMCPTransport(t *testing.T) {
	t.Skip("un-gated by Plan 05 (CONF-04 expanded validation)")
}

// TestValidateAggregatesMultipleErrors — CONF-04 D-10 errors.Join — emit ALL failures before exit
func TestValidateAggregatesMultipleErrors(t *testing.T) {
	t.Skip("un-gated by Plan 05 (CONF-04 expanded validation)")
}
