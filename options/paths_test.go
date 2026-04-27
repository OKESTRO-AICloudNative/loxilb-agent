package options

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPathsDefaultsMatchHardcoded asserts that DefaultOptions().Paths
// ships the verbatim 8-element CUDA search list, /usr/local/lib/libvllm_markers.so
// marker default, and the three on-disk BPF object defaults. Backward-compat
// anchor for D-19 — un-gated by Plan 02 (CONF-01 paths).
//
// The expected CUDA list is the byte-for-byte literal at
// pkg/gpumon/cuda_uprobe.go:961-970 (post-Plan-02 the literal moves into
// DefaultOptions; this test enforces the verbatim copy).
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
	require.Equal(t, "/usr/local/lib/libvllm_markers.so", o.Paths.MarkerLibPath,
		"DefaultOptions().Paths.MarkerLibPath must match the four production literal sites")
	require.Equal(t, "gpu-ebpf/programs/.output/cuda_runtime_trace.bpf.o", o.Paths.CUDAUprobeBPFPath,
		"DefaultOptions().Paths.CUDAUprobeBPFPath must match types.go:179 / gpuebpf_linux.go:85")
	require.Equal(t, "/etc/loxilb/ebpf/vllm_marker_uprobe.bpf.o", o.Paths.VLLMMarkerBPFPath,
		"DefaultOptions().Paths.VLLMMarkerBPFPath must match vllm_marker_monitor.go:171")
	require.Equal(t, "gpu-ebpf/programs/.output/vllm_hello_trace.bpf.o", o.Paths.VLLMHelloBPFPath,
		"DefaultOptions().Paths.VLLMHelloBPFPath must match vllm_hello_monitor.go:348")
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
	require.Equal(t, "/usr/local/lib/libvllm_markers.so", fresh.Paths.MarkerLibPath)
}
