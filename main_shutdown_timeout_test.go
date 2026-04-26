//go:build linux

package main

import "testing"

// TestShutdownTimeoutFires is the Wave 0 scaffold for DEP-03 D-11.
// Un-gated by Plan 07 (main.go errgroup + WithTimeout shutdown idiom).
// When un-gated, asserts that the bounded shutdown select fires the
// shutdownCtx.Done() branch and emits a slog.Warn containing "exceeded"
// when an errgroup worker fails to drain inside the timeout window.
func TestShutdownTimeoutFires(t *testing.T) {
	t.Skip("not yet implemented; un-gated by Plan 07 (main.go shutdown idiom)")
}

// TestShutdownCleanDrain is the negative-assertion companion to
// TestShutdownTimeoutFires (DEP-03 D-12). When un-gated, asserts that
// a fast worker drains inside the timeout AND no "exceeded" overrun
// warning is emitted.
func TestShutdownCleanDrain(t *testing.T) {
	t.Skip("not yet implemented; un-gated by Plan 07 (main.go shutdown idiom)")
}
