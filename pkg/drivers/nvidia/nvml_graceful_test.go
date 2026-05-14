//go:build linux

// Phase 7 PLUG-05 Plan A (D-04) — relocated from pkg/gpumon/nvml_graceful_test.go
// alongside the NVML pair. Test body unchanged: still covers Phase 3 DEP-01 D-02
// NVML graceful-boot semantics. package rename gpumon -> nvidia only.

package nvidia

import (
	"bytes"
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/NVIDIA/go-nvml/pkg/nvml"
	"github.com/stretchr/testify/require"
)

// TestNVMLGracefulOnMissingLibrary covers DEP-01 D-02: when libnvidia-ml.so is
// absent at runtime, nvmlMonitorImpl.Start() must return nil, set deviceCount=0,
// leave deviceStats empty, and emit slog.Warn "nvml unavailable".
//
// The dev/CI machine without libnvidia-ml.so IS the failure injector — no mock
// is needed. Skips on machines that DO have libnvidia-ml.so installed.
func TestNVMLGracefulOnMissingLibrary(t *testing.T) {
	// Skip guard: if libnvidia-ml.so IS present, the graceful path is not exercised.
	rc := nvml.Init()
	if rc != nvml.ERROR_LIBRARY_NOT_FOUND {
		if rc == nvml.SUCCESS {
			nvml.Shutdown()
		}
		t.Skip("libnvidia-ml.so present — graceful path not exercised on this machine")
	}

	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{
		Level: slog.LevelDebug,
	})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	cfg := DefaultNVMLConfig()
	cfg.PollingInterval = 100 * time.Millisecond
	mon, err := NewNVMLMonitorReal(cfg)
	require.NoError(t, err, "constructor must succeed")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// D-02 step 3: Start MUST return nil even when libnvidia-ml.so is absent.
	require.NoError(t, mon.Start(ctx),
		"Start should be graceful when libnvidia-ml.so is absent")

	require.Equal(t, 0, mon.GetDeviceCount(),
		"expected deviceCount 0 in graceful path")

	require.Empty(t, mon.GetDeviceStats(),
		"expected empty deviceStats in graceful path")

	require.Contains(t, buf.String(), "nvml unavailable",
		"expected slog.Warn 'nvml unavailable' line")

	require.NoError(t, mon.Stop(),
		"Stop should not error when graceful (initialized==false)")
}
