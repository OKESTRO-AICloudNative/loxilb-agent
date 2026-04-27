package options

import "testing"

// TestSIGHUPAppliesReloadable — CONF-06 D-14: log_level/format, intervals, thresholds reload live
func TestSIGHUPAppliesReloadable(t *testing.T) {
	t.Skip("un-gated by Plan 07 (CONF-06 SIGHUP hot-reload)")
}

// TestSIGHUPWarnsOnUnsafe — CONF-06 D-15 + RESEARCH amendment: listener addrs, BPF map sizes,
// EBPF.Enable*/FallbackEnabled/HealthCheck warn-and-ignore until restart
func TestSIGHUPWarnsOnUnsafe(t *testing.T) {
	t.Skip("un-gated by Plan 07 (CONF-06 SIGHUP hot-reload)")
}

// TestSIGHUPReEmitsBanner — CONF-06 D-16: post-reload state visible to operators
func TestSIGHUPReEmitsBanner(t *testing.T) {
	t.Skip("un-gated by Plan 07 (CONF-06 SIGHUP hot-reload)")
}

// TestReloadAtomicSwap — CONF-06 D-Discretion: atomic.Pointer[Options] race-free under concurrent readers
func TestReloadAtomicSwap(t *testing.T) {
	t.Skip("un-gated by Plan 07 (CONF-06 SIGHUP hot-reload)")
}

// TestSIGHUPRejectsInvalidFile — CONF-06 D-16: invalid reloaded YAML preserves the live *Options
func TestSIGHUPRejectsInvalidFile(t *testing.T) {
	t.Skip("un-gated by Plan 07 (CONF-06 SIGHUP hot-reload)")
}
