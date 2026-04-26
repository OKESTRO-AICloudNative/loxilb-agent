//go:build linux

package gpumon

import "testing"

// TestNVMLGracefulOnMissingLibrary is the Wave 0 scaffold for DEP-01 D-02.
// Un-gated by Plan 02 (pkg/gpumon/nvml_linux.go go-nvml rewrite).
// When un-gated, asserts that nvmlMonitorImpl.Start() returns nil, deviceCount=0,
// GetDeviceStats() empty, and a slog.Warn "nvml unavailable" line is emitted
// when libnvidia-ml.so is absent at runtime.
func TestNVMLGracefulOnMissingLibrary(t *testing.T) {
	t.Skip("not yet implemented; un-gated by Plan 02 (pkg/gpumon/nvml_linux.go)")
}
