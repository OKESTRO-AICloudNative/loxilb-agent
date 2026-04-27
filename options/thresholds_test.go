package options

import "testing"

// TestThresholdsDefaultsMatchHardcoded asserts DefaultOptions().Thresholds
// ships HealthScoreMin=0.4 and MCPAnalysisMemoryMB=100 — preserves Phase 1
// golden fixtures + MCP analysis behaviour per D-19. Un-gated by Plan 03 (CONF-02 thresholds).
func TestThresholdsDefaultsMatchHardcoded(t *testing.T) {
	t.Skip("un-gated by Plan 03 (CONF-02 thresholds)")
}

// TestValidateBounds asserts Validate() rejects MapSizeProcStats / RingbufSizeMB /
// SamplingRate / PollingInterval / MetricsInterval / HealthCheckInterval values
// outside the bounds documented in CONTEXT.md D-06. Un-gated by Plan 03.
func TestValidateBounds(t *testing.T) {
	t.Skip("un-gated by Plan 03 (CONF-02 thresholds)")
}
