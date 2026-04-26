//go:build linux

package commonmon

import "testing"

// TestCommonMonitorErrgroupCleanShutdown is the Wave 0 scaffold for DEP-03 D-10/D-12.
// Un-gated by Plan 07 (pkg/commonmon/monitor.go errgroup conversion).
// When un-gated, asserts that CommonMonitor.Stop() returns from the internal
// errgroup.Wait() within 1s of m.cancel() and does NOT propagate context.Canceled
// as an error.
func TestCommonMonitorErrgroupCleanShutdown(t *testing.T) {
	t.Skip("not yet implemented; un-gated by Plan 07 (pkg/commonmon/monitor.go)")
}
