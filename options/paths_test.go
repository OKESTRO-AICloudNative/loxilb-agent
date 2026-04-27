package options

import "testing"

// TestPathsDefaultsMatchHardcoded asserts that DefaultOptions().Paths
// ships the verbatim 8-element CUDA search list, /usr/local/lib/libvllm_markers.so
// marker default, and the three on-disk BPF object defaults. Backward-compat
// anchor for D-19 — un-gated by Plan 02 (CONF-01 paths).
func TestPathsDefaultsMatchHardcoded(t *testing.T) {
	t.Skip("un-gated by Plan 02 (CONF-01 paths)")
}

// TestPathsExplicitOverridesDiscovery asserts that an operator-supplied
// Paths.MarkerLibPath wins over the discovery fallback in
// pkg/aimon/vllm/vllm_marker_monitor.extractLibraryPath. Un-gated by Plan 02.
func TestPathsExplicitOverridesDiscovery(t *testing.T) {
	t.Skip("un-gated by Plan 02 (CONF-01 paths)")
}
