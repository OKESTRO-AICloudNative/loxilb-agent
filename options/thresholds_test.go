package options

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestThresholdsDefaultsMatchHardcoded asserts DefaultOptions().Thresholds
// ships HealthScoreMin=0.4 and MCPAnalysisMemoryMB=100 — preserves Phase 1
// golden fixtures + MCP analysis behaviour per CONTEXT.md D-19.
//
// Anchored sites for HealthScoreMin=0.4 (cutoff, NOT band-edge coefficients):
//   - pkg/gpumon/health_score.go:242 (overallScore >= 0.4)
//   - pkg/gpumon/nvml_linux.go:470   (score.Overall >= 0.4)
//   - pkg/gpumon/grpc.go:258         (minScore = 0.4)
//
// Anchored site for MCPAnalysisMemoryMB=100:
//   - pkg/mcp/tools/analysis.go:379  (request.GetInt("threshold_mb", 100))
func TestThresholdsDefaultsMatchHardcoded(t *testing.T) {
	o := DefaultOptions()
	require.Equal(t, 0.4, o.Thresholds.HealthScoreMin,
		"DefaultOptions().Thresholds.HealthScoreMin must be 0.4 (D-19 Phase 1 golden fixture)")
	require.Equal(t, 100, o.Thresholds.MCPAnalysisMemoryMB,
		"DefaultOptions().Thresholds.MCPAnalysisMemoryMB must be 100 (D-19 MCP analysis behaviour)")
}

// TestValidateBounds asserts Validate() rejects MapSizeProcStats / RingbufSizeMB /
// SamplingRate / PollingInterval / MetricsInterval / HealthCheckInterval and
// the new Thresholds.* fields when set outside the bounds documented in
// CONTEXT.md D-06. Existing return-on-first-error semantics are preserved
// (Plan 05 / CONF-04 will refactor to errors.Join — DO NOT preempt here).
func TestValidateBounds(t *testing.T) {
	t.Run("happy: DefaultOptions validates", func(t *testing.T) {
		o := DefaultOptions()
		require.NoError(t, o.Validate())
	})

	t.Run("bad MapSizeProcStats below 256", func(t *testing.T) {
		o := DefaultOptions()
		o.EBPF.MapSizeProcStats = 100
		err := o.Validate()
		require.Error(t, err)
		require.Contains(t, err.Error(), "map_size_proc_stats")
	})

	t.Run("bad RingbufSizeMB below 1", func(t *testing.T) {
		o := DefaultOptions()
		o.EBPF.RingbufSizeMB = 0
		err := o.Validate()
		require.Error(t, err)
		require.Contains(t, err.Error(), "ringbuf_size_mb")
	})

	t.Run("bad SamplingRate at boundary 0.0", func(t *testing.T) {
		o := DefaultOptions()
		o.EBPF.SamplingRate = 0.0
		err := o.Validate()
		require.Error(t, err)
		require.Contains(t, err.Error(), "sampling_rate")
	})

	t.Run("bad SamplingRate above 1.0", func(t *testing.T) {
		o := DefaultOptions()
		o.EBPF.SamplingRate = 1.5
		err := o.Validate()
		require.Error(t, err)
		require.Contains(t, err.Error(), "sampling_rate")
	})

	t.Run("bad NVML PollingInterval below 100ms", func(t *testing.T) {
		o := DefaultOptions()
		o.NVML.PollingInterval = 50 * time.Millisecond
		err := o.Validate()
		require.Error(t, err)
		require.Contains(t, err.Error(), "nvml.polling_interval")
	})

	t.Run("bad MetricsInterval below 100ms", func(t *testing.T) {
		o := DefaultOptions()
		o.MetricsInterval = 50 * time.Millisecond
		err := o.Validate()
		require.Error(t, err)
		require.Contains(t, err.Error(), "metrics_interval")
	})

	t.Run("bad Loxilb HealthCheckInterval below 10ms", func(t *testing.T) {
		o := DefaultOptions()
		o.Loxilb.HealthCheckInterval = 1 * time.Millisecond
		err := o.Validate()
		require.Error(t, err)
		require.Contains(t, err.Error(), "loxilb.health_check_interval")
	})

	t.Run("bad Thresholds HealthScoreMin negative", func(t *testing.T) {
		o := DefaultOptions()
		o.Thresholds.HealthScoreMin = -0.1
		err := o.Validate()
		require.Error(t, err)
		require.Contains(t, err.Error(), "thresholds.health_score_min")
	})

	t.Run("bad Thresholds HealthScoreMin above 1.0", func(t *testing.T) {
		o := DefaultOptions()
		o.Thresholds.HealthScoreMin = 1.5
		err := o.Validate()
		require.Error(t, err)
		require.Contains(t, err.Error(), "thresholds.health_score_min")
	})

	t.Run("bad Thresholds MCPAnalysisMemoryMB negative", func(t *testing.T) {
		o := DefaultOptions()
		o.Thresholds.MCPAnalysisMemoryMB = -1
		err := o.Validate()
		require.Error(t, err)
		require.Contains(t, err.Error(), "thresholds.mcp_analysis_memory_mb")
	})
}
