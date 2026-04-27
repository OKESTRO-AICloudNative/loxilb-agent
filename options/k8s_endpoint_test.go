package options

import "testing"

// TestEnvVarLoxilbGRPC asserts LOXILB_AGENT_LOXILB_GRPC_ENDPOINT
// overrides the YAML default but loses to a CLI --loxilb-grpc-endpoint
// flag. Precedence: CLI > env > YAML > default. Un-gated by Plan 04 (CONF-03).
func TestEnvVarLoxilbGRPC(t *testing.T) {
	t.Skip("un-gated by Plan 04 (CONF-03 k8s endpoints)")
}

// TestCLIFlagLoxilbGRPC asserts --loxilb-grpc-endpoint flag is wired to
// opts.Loxilb.GRPCEndpoint via cobra PersistentFlags. Un-gated by Plan 04.
func TestCLIFlagLoxilbGRPC(t *testing.T) {
	t.Skip("un-gated by Plan 04 (CONF-03 k8s endpoints)")
}

// TestKubeconfigDefaultEmpty asserts DefaultOptions().Kubernetes.Kubeconfig
// is "" (in-cluster) — D-08 fixes the disagreement with manifests/configmap.yaml:71.
// Un-gated by Plan 04.
func TestKubeconfigDefaultEmpty(t *testing.T) {
	t.Skip("un-gated by Plan 04 (CONF-03 k8s endpoints)")
}
