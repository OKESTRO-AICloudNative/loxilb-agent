/*
 * Copyright (c) 2024 loxilb-io
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at:
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package options

import (
	"log/slog"
	"sort"
)

// redactedKeys lists keys whose values must be replaced with "[REDACTED]" in
// the banner output. Empty in Phase 5 because Options has zero secret fields
// today (cert/key paths are NOT secrets — only their byte contents would be).
//
// Phase 6 SEC-01 fills this map: when TLS cert/key password fields and any
// future bearer-token / mTLS-private-key bytes fields land, those keys are
// added here and the banner emits the literal string "[REDACTED]" in their
// place. This hook ensures SEC-01 lands without re-architecting the banner.
//
// Plan 06 ships the empty map intentionally; tests inject keys via t.Cleanup
// to exercise the redaction mechanism end-to-end.
var redactedKeys = map[string]bool{}

// LogEffectiveConfig emits a single slog.Info("effective_configuration", ...)
// banner with every Options leaf field as a key/value attribute. Keys are
// alphabetically sorted for stable diffs across runs (and across SIGHUP
// reloads — Plan 07).
//
// Phase 6 SEC-01 extends redactedKeys to swap secret values with "[REDACTED]"
// before emit; until then the map is empty and every value passes through.
//
// Called once at startup (post slog.SetDefault, pre detectInstanceID per
// CONTEXT.md "Known Landmines" #4) and once per SIGHUP reload (Plan 07).
//
// Hand-written explicit pair list (~44 entries) per RESEARCH §"Banner
// Renderer" — codebase prefers explicit slog attrs over reflection. The
// reflection-based TestBannerCoversAllFields test enforces schema-vs-banner
// coverage so future contributors who add an Options field cannot forget to
// extend this list.
func (o *Options) LogEffectiveConfig(logger *slog.Logger) {
	type kv struct {
		k string
		v any
	}
	pairs := []kv{
		{"config_file", o.ConfigFile},
		{"cuda_lib_paths", o.CUDALibPaths},
		{"dev_mode", o.DevMode},
		{"ebpf.enable_kprobes", o.EBPF.EnableKprobes},
		{"ebpf.enable_uprobes", o.EBPF.EnableUprobes},
		{"ebpf.fallback_enabled", o.EBPF.FallbackEnabled},
		{"ebpf.health_check", o.EBPF.HealthCheck},
		{"ebpf.map_size_proc_stats", o.EBPF.MapSizeProcStats},
		{"ebpf.probe_strategy", o.EBPF.ProbeStrategy},
		{"ebpf.ringbuf_size_mb", o.EBPF.RingbufSizeMB},
		{"ebpf.sampling_rate", o.EBPF.SamplingRate},
		{"enable_common_probe", o.EnableCommonProbe},
		{"enable_mcp_server", o.EnableMCPServer},
		{"enable_vllm_hello_tracing", o.EnableVLLMHelloTracing},
		{"enable_vllm_monitoring", o.EnableVLLMMonitoring},
		{"gpu_ids", o.GPUIDs},
		{"grpc_addr", o.GRPCAddr},
		{"health_check", o.HealthCheck},
		{"instance_id", o.InstanceID},
		{"kubernetes.enabled", o.Kubernetes.Enabled},
		{"kubernetes.kubeconfig", o.Kubernetes.Kubeconfig},
		{"log_format", o.LogFormat},
		{"log_level", o.LogLevel},
		{"loxilb.enabled", o.Loxilb.Enabled},
		{"loxilb.grpc_endpoint", o.Loxilb.GRPCEndpoint},
		{"loxilb.health_check_interval", o.Loxilb.HealthCheckInterval},
		{"mcp_addr", o.MCPAddr},
		{"mcp_prometheus_url", o.MCPPrometheusURL},
		{"mcp_transport", o.MCPTransport},
		{"metrics_interval", o.MetricsInterval},
		{"nvml.enabled", o.NVML.Enabled},
		{"nvml.polling_interval", o.NVML.PollingInterval},
		{"paths.cuda_lib_search_paths", o.Paths.CUDALibSearchPaths},
		{"paths.cuda_uprobe_bpf_path", o.Paths.CUDAUprobeBPFPath},
		{"paths.marker_lib_path", o.Paths.MarkerLibPath},
		{"paths.vllm_hello_bpf_path", o.Paths.VLLMHelloBPFPath},
		{"paths.vllm_marker_bpf_path", o.Paths.VLLMMarkerBPFPath},
		{"probe_categories", o.ProbeCategories},
		{"probe_strategy", o.ProbeStrategy},
		{"prometheus_addr", o.PrometheusAddr},
		{"test_mode", o.TestMode},
		{"thresholds.health_score_min", o.Thresholds.HealthScoreMin},
		{"thresholds.mcp_analysis_memory_mb", o.Thresholds.MCPAnalysisMemoryMB},
		{"trace_level", o.TraceLevel},
	}

	// Sort defensively — the literal list above is already alphabetic, but
	// sort.Slice protects against contributor edits that break ordering.
	// Deterministic key order is the contract that lets operators diff
	// startup banners across runs / reloads.
	sort.Slice(pairs, func(i, j int) bool { return pairs[i].k < pairs[j].k })

	attrs := make([]any, 0, 2*len(pairs))
	for _, p := range pairs {
		v := p.v
		if redactedKeys[p.k] {
			v = "[REDACTED]"
		}
		attrs = append(attrs, p.k, v)
	}
	logger.Info("effective_configuration", attrs...)
}
