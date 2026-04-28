package options

import (
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

// TestConfigMapBackwardCompat — D-19 mechanical enforcement: manifests/configmap.yaml
// (the canonical operator-facing baseline) must continue to load + Validate cleanly
// after every Phase 5 schema addition. Un-gated by Plan 02 (the first plan that
// introduces a new field; later plans extend the assertions).
//
// Contract: missing keys take defaults that match today's hardcoded literals;
// existing keys parse without errors; Validate() returns nil.
func TestConfigMapBackwardCompat(t *testing.T) {
	// Read the verbatim ConfigMap data block. The ConfigMap is a Kubernetes
	// resource; we strip the wrapping `data: { config.yaml: | ... }` and
	// assert the inner YAML alone parses.
	raw, err := os.ReadFile("../manifests/configmap.yaml")
	require.NoError(t, err, "read manifests/configmap.yaml")

	// Extract the inner YAML from the ConfigMap data block.
	inner := extractConfigMapData(t, raw, "config.yaml")

	// Parse into a fresh Options seeded with defaults so missing keys take
	// today's hardcoded values.
	o := DefaultOptions()
	require.NoError(t, yaml.Unmarshal([]byte(inner), o), "parse inner YAML")

	// Validate against the (currently still pre-Plan-05) validators — the
	// regression contract is "the shipped ConfigMap MUST validate green".
	require.NoError(t, o.Validate(), "Validate accepts shipped ConfigMap")

	// Spot-check that key fields took correct values.
	require.Equal(t, "info", o.LogLevel)
	require.Equal(t, 5*time.Second, o.MetricsInterval)
	require.Equal(t, ":9090", o.PrometheusAddr)
	require.Equal(t, ":50051", o.GRPCAddr)
	require.Equal(t, 10240, o.EBPF.MapSizeProcStats)
	require.InEpsilon(t, 0.01, o.EBPF.SamplingRate, 1e-9)
	require.Equal(t, "loxilb.kube-system.svc.cluster.local:50051", o.Loxilb.GRPCEndpoint)

	// Phase 5 NEW field defaults — values come from DefaultOptions since the
	// ConfigMap doesn't include the new sections yet (D-20 will add them
	// post-merge). Plan 04 owns the Kubernetes.Kubeconfig default flip; this
	// test does NOT assert on that field.
	require.GreaterOrEqual(t, len(o.Paths.CUDALibSearchPaths), 8,
		"Paths default has the verbatim 8-element CUDA search list")
	require.Equal(t, "", o.Paths.MarkerLibPath,
		"Plan 05-05 Rule-1: MarkerLibPath default flipped to \"\" (discovery fallback); see options.go DefaultOptions Paths block + paths_test.go")

	// Phase 5 CONF-02 NEW field defaults — values come from DefaultOptions
	// since the ConfigMap doesn't include the thresholds section yet (D-20
	// will add them post-merge). Anchors D-19 backward-compat for the three
	// HealthScoreMin cutoff sites + the MCP analysis threshold default.
	require.Equal(t, 0.4, o.Thresholds.HealthScoreMin,
		"Thresholds.HealthScoreMin default matches the 3 cutoff literal sites (D-05)")
	require.Equal(t, 100, o.Thresholds.MCPAnalysisMemoryMB,
		"Thresholds.MCPAnalysisMemoryMB default matches MCP analysis threshold_mb fallback (analysis.go:379)")
}

// extractConfigMapData parses a Kubernetes ConfigMap YAML and returns the
// value at .data[key]. Helper avoids importing k8s API types.
func extractConfigMapData(t *testing.T, raw []byte, key string) string {
	t.Helper()
	var cm struct {
		Data map[string]string `yaml:"data"`
	}
	require.NoError(t, yaml.Unmarshal(raw, &cm))
	require.Contains(t, cm.Data, key)
	return cm.Data[key]
}
