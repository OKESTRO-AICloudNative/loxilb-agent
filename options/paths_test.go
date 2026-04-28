package options

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPathsDefaultsMatchHardcoded asserts that DefaultOptions().Paths
// ships the verbatim 8-element CUDA search list and the four BPF/marker path
// fields default to "" (discovery fallback). Anchored by Plan 02 (CONF-01
// paths) and amended by Plan 05-05 (CONF-04) Rule-1 fix:
//
// The original Plan 02 defaults shipped on-disk literals for the 4 BPF/marker
// fields, but three of those literals fail Plan 05-05's expanded Validate()
// (file-existence on /usr/local/lib/libvllm_markers.so on a clean host;
// traversal-validator-rejects-relative on the two gpu-ebpf/programs/.output
// paths; allowlist-rejects-/etc/loxilb on /etc/loxilb/ebpf/...). The fix
// flips the four defaults to empty so DefaultOptions().Validate() returns
// nil; operators set explicit absolute paths via YAML/CLI, and the runtime
// three-tier discovery (explicit > built-in > /proc/maps probe) preserves
// production semantics. The CUDA search list (all under /usr) passes the
// traversal validator unchanged and stays as the verbatim 8-element literal.
//
// D-19 backward-compat is preserved because manifests/configmap.yaml does
// not currently set these keys (the configmap test still passes).
func TestPathsDefaultsMatchHardcoded(t *testing.T) {
	expectedCUDA := []string{
		"/usr/local/cuda-12.6/lib64/libcudart.so",
		"/usr/local/cuda-12.6/lib64/libcudart.so.12",
		"/usr/local/cuda-12/lib64/libcudart.so",
		"/usr/local/cuda-12/lib64/libcudart.so.12",
		"/usr/local/cuda-11/lib64/libcudart.so",
		"/usr/local/cuda/lib64/libcudart.so",
		"/usr/lib/x86_64-linux-gnu/libcudart.so",
		"/usr/lib64/libcudart.so",
	}
	o := DefaultOptions()
	require.Equal(t, expectedCUDA, o.Paths.CUDALibSearchPaths,
		"DefaultOptions().Paths.CUDALibSearchPaths must match cuda_uprobe.go on-disk list verbatim")
	require.Equal(t, "", o.Paths.MarkerLibPath,
		"Plan 05-05 Rule-1: MarkerLibPath default flipped to \"\" (discover via /proc/maps); operator overrides via YAML")
	require.Equal(t, "", o.Paths.CUDAUprobeBPFPath,
		"Plan 05-05 Rule-1: CUDAUprobeBPFPath default flipped to \"\" (embedded bytecode); operator overrides via YAML")
	require.Equal(t, "", o.Paths.VLLMMarkerBPFPath,
		"Plan 05-05 Rule-1: VLLMMarkerBPFPath default flipped to \"\" (operator-set in K8s deployment)")
	require.Equal(t, "", o.Paths.VLLMHelloBPFPath,
		"Plan 05-05 Rule-1: VLLMHelloBPFPath default flipped to \"\" (operator-set when feature enabled)")
}

// TestPathsExplicitOverridesDiscovery asserts that an operator-supplied
// Paths.MarkerLibPath wins over the discovery fallback in
// pkg/aimon/vllm/vllm_marker_monitor.extractLibraryPath. Un-gated by Plan 02.
//
// The actual /proc/maps fallback is exercised by integration tests; this test
// asserts the field-read precedence: when a non-empty explicit value is set,
// it is preserved and is NOT overwritten by DefaultOptions.
func TestPathsExplicitOverridesDiscovery(t *testing.T) {
	custom := "/opt/vendor-x/libvllm_markers.so"
	customCUDA := []string{"/opt/vendor-x/cuda/lib/libcudart.so"}

	o := DefaultOptions()
	o.Paths.MarkerLibPath = custom
	o.Paths.CUDALibSearchPaths = customCUDA
	o.Paths.CUDAUprobeBPFPath = "/opt/vendor-x/ebpf/cuda_runtime_trace.bpf.o"
	o.Paths.VLLMMarkerBPFPath = "/opt/vendor-x/ebpf/vllm_marker_uprobe.bpf.o"
	o.Paths.VLLMHelloBPFPath = "/opt/vendor-x/ebpf/vllm_hello_trace.bpf.o"

	require.Equal(t, custom, o.Paths.MarkerLibPath,
		"explicit MarkerLibPath must NOT be overwritten by default fallback")
	require.Equal(t, customCUDA, o.Paths.CUDALibSearchPaths,
		"explicit CUDALibSearchPaths must NOT be overwritten by default fallback")
	require.Equal(t, "/opt/vendor-x/ebpf/cuda_runtime_trace.bpf.o", o.Paths.CUDAUprobeBPFPath)
	require.Equal(t, "/opt/vendor-x/ebpf/vllm_marker_uprobe.bpf.o", o.Paths.VLLMMarkerBPFPath)
	require.Equal(t, "/opt/vendor-x/ebpf/vllm_hello_trace.bpf.o", o.Paths.VLLMHelloBPFPath)

	// A fresh DefaultOptions() must NOT see the operator override (no global state).
	fresh := DefaultOptions()
	require.NotEqual(t, custom, fresh.Paths.MarkerLibPath,
		"DefaultOptions() must return a fresh copy uncontaminated by prior mutations")
	// Plan 05-05 Rule-1: MarkerLibPath default flipped to "" (discovery fallback).
	require.Equal(t, "", fresh.Paths.MarkerLibPath)
}
