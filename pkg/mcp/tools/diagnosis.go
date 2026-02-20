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

package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/mcp/clients"
	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/mcp/discovery"
	"github.com/mark3labs/mcp-go/mcp"
)

// DiagnosisToolDeps holds dependencies for diagnosis tool handlers
type DiagnosisToolDeps struct {
	Registry    *discovery.AgentRegistry
	PromClient  *clients.PrometheusClient
	AgentClient *clients.AgentAPIClient
}

// --------------------------------------------------------------------------
// Tool 2.5: diagnose_issue
// --------------------------------------------------------------------------

// validSymptoms defines the allowed symptom enum values
var validSymptoms = map[string]bool{
	"high_latency":         true,
	"memory_leak":          true,
	"low_throughput":       true,
	"gpu_underutilization": true,
	"connection_errors":    true,
	"request_failures":     true,
}

// NewDiagnoseIssueTool creates the diagnose_issue MCP tool definition
func NewDiagnoseIssueTool() mcp.Tool {
	return mcp.NewTool("diagnose_issue",
		mcp.WithDescription(
			"Diagnose a reported issue on a node using multi-source root cause analysis. "+
				"Combines Prometheus metrics and agent data to identify root cause. "+
				"Supported symptoms: high_latency, memory_leak, low_throughput, "+
				"gpu_underutilization, connection_errors, request_failures.",
		),
		mcp.WithString("node",
			mcp.Required(),
			mcp.Description("Target agent node name"),
		),
		mcp.WithString("symptom",
			mcp.Required(),
			mcp.Description("Observed symptom: high_latency, memory_leak, low_throughput, gpu_underutilization, connection_errors, request_failures"),
		),
		mcp.WithNumber("pid",
			mcp.Description("Process ID for PID-specific diagnosis (optional)"),
		),
		mcp.WithString("time_range",
			mcp.Description("Analysis time range (default: '15m')"),
		),
	)
}

// diagnosisEvidence represents a single piece of evidence in a diagnosis
type diagnosisEvidence struct {
	Source   string `json:"source"`
	Metric   string `json:"metric"`
	Value    string `json:"value"`
	Severity string `json:"severity"`
	Detail   string `json:"detail"`
}

// HandleDiagnoseIssue handles the diagnose_issue tool call
func HandleDiagnoseIssue(deps *DiagnosisToolDeps) func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		node, err := request.RequireString("node")
		if err != nil {
			return mcp.NewToolResultError("'node' parameter is required"), nil
		}
		symptom, err := request.RequireString("symptom")
		if err != nil {
			return mcp.NewToolResultError("'symptom' parameter is required"), nil
		}

		if !validSymptoms[symptom] {
			return mcp.NewToolResultError(fmt.Sprintf("invalid symptom '%s'. Valid: high_latency, memory_leak, low_throughput, gpu_underutilization, connection_errors, request_failures", symptom)), nil
		}

		agent, ok := deps.Registry.GetAgent(node)
		if !ok {
			return mcp.NewToolResultError(fmt.Sprintf("agent node '%s' not found in registry", node)), nil
		}

		timeRange := request.GetString("time_range", "15m")

		// Collect evidence based on symptom
		var evidence []diagnosisEvidence
		var rootCause string
		var confidence float64
		var contributing []string
		var remediation []string

		switch symptom {
		case "high_latency":
			evidence, rootCause, confidence, contributing, remediation = diagnoseHighLatency(ctx, deps, agent, timeRange)
		case "memory_leak":
			evidence, rootCause, confidence, contributing, remediation = diagnoseMemoryLeak(ctx, deps, agent, timeRange)
		case "low_throughput":
			evidence, rootCause, confidence, contributing, remediation = diagnoseLowThroughput(ctx, deps, agent, timeRange)
		case "gpu_underutilization":
			evidence, rootCause, confidence, contributing, remediation = diagnoseGPUUnderutilization(ctx, deps, agent, timeRange)
		case "connection_errors":
			evidence, rootCause, confidence, contributing, remediation = diagnoseConnectionErrors(ctx, deps, agent, timeRange)
		case "request_failures":
			evidence, rootCause, confidence, contributing, remediation = diagnoseRequestFailures(ctx, deps, agent, timeRange)
		}

		response := map[string]any{
			"node":                 node,
			"symptom":              symptom,
			"root_cause":           rootCause,
			"confidence":           confidence,
			"evidence":             evidence,
			"contributing_factors": contributing,
			"remediation":          remediation,
		}

		jsonBytes, err := json.MarshalIndent(response, "", "  ")
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("failed to marshal response: %v", err)), nil
		}
		return mcp.NewToolResultText(string(jsonBytes)), nil
	}
}

// --- Diagnostic decision trees ---

func diagnoseHighLatency(ctx context.Context, deps *DiagnosisToolDeps, agent *discovery.AgentEndpoint, timeRange string) ([]diagnosisEvidence, string, float64, []string, []string) {
	addr := escapePromQLLabel(agent.Address)
	var evidence []diagnosisEvidence
	var contributing []string
	rootCause := "undetermined"
	confidence := 0.0

	// Check inference latency
	if val, err := deps.PromClient.GetMetricValue(ctx, fmt.Sprintf(`loxilb_agent_inference_latency_p99_ms{instance="%s"}`, addr)); err == nil {
		v, _ := strconv.ParseFloat(val, 64)
		sev := severityFromLatency(v)
		evidence = append(evidence, diagnosisEvidence{Source: "prometheus", Metric: "inference_latency_p99_ms", Value: val, Severity: sev, Detail: fmt.Sprintf("P99 latency: %.0fms", v)})
		if v > 1000 {
			confidence += 0.3
		}
	} else {
		evidence = append(evidence, diagnosisEvidence{Source: "system", Metric: "inference_latency_p99_ms", Value: "error", Severity: "warning", Detail: fmt.Sprintf("Query failed: %v", err)})
	}

	// Check latency trend over time range
	if val, err := deps.PromClient.GetMetricValue(ctx, fmt.Sprintf(`deriv(loxilb_agent_inference_latency_p99_ms{instance="%s"}[%s])`, addr, timeRange)); err == nil {
		v, _ := strconv.ParseFloat(val, 64)
		if v > 10 {
			evidence = append(evidence, diagnosisEvidence{Source: "prometheus", Metric: "latency_trend", Value: fmt.Sprintf("%.2f", v), Severity: "warning", Detail: fmt.Sprintf("Latency increasing at %.1f ms/s over %s", v, timeRange)})
			contributing = append(contributing, "Latency trending upward")
			confidence += 0.1
		}
	}

	// Check GPU utilization
	if val, err := deps.PromClient.GetMetricValue(ctx, fmt.Sprintf(`avg(loxilb_agent_gpu_utilization_percent{instance="%s"})`, addr)); err == nil {
		v, _ := strconv.ParseFloat(val, 64)
		evidence = append(evidence, diagnosisEvidence{Source: "prometheus", Metric: "gpu_utilization_pct", Value: val, Severity: "info", Detail: fmt.Sprintf("GPU utilization: %.1f%%", v)})
		if v > 95 {
			rootCause = "GPU saturation causing queuing delays"
			confidence += 0.4
			contributing = append(contributing, "GPU compute fully saturated")
		}
	}

	// Check batch size
	if val, err := deps.PromClient.GetMetricValue(ctx, fmt.Sprintf(`avg(loxilb_ai_batch_size{instance="%s"})`, addr)); err == nil {
		v, _ := strconv.ParseFloat(val, 64)
		evidence = append(evidence, diagnosisEvidence{Source: "prometheus", Metric: "batch_size", Value: val, Severity: "info", Detail: fmt.Sprintf("Average batch size: %.1f", v)})
		if v > 64 {
			contributing = append(contributing, "Large batch sizes increase per-request latency")
		}
	}

	// Check network RTT
	if val, err := deps.PromClient.GetMetricValue(ctx, fmt.Sprintf(`loxilb_agent_network_rtt_avg_ms{instance="%s"}`, addr)); err == nil {
		v, _ := strconv.ParseFloat(val, 64)
		evidence = append(evidence, diagnosisEvidence{Source: "prometheus", Metric: "network_rtt_ms", Value: val, Severity: severityFromRTT(v), Detail: fmt.Sprintf("Network RTT: %.1fms", v)})
		if v > 50 {
			if rootCause == "undetermined" {
				rootCause = "Network latency contributing to high E2E latency"
			}
			confidence += 0.2
			contributing = append(contributing, "Elevated network round-trip time")
		}
	}

	// Check temperature for throttling
	if val, err := deps.PromClient.GetMetricValue(ctx, fmt.Sprintf(`max(loxilb_agent_gpu_temperature_celsius{instance="%s"})`, addr)); err == nil {
		v, _ := strconv.ParseFloat(val, 64)
		if v > 85 {
			evidence = append(evidence, diagnosisEvidence{Source: "prometheus", Metric: "gpu_temperature_c", Value: val, Severity: "warning", Detail: fmt.Sprintf("GPU temperature: %.0f°C (throttling likely)", v)})
			contributing = append(contributing, "Thermal throttling reducing GPU clock speed")
			confidence += 0.1
		}
	}

	if rootCause == "undetermined" && len(evidence) > 0 {
		rootCause = "Multiple factors contributing to latency"
		confidence = 0.3
	}

	remediation := []string{
		"Run analyze_latency_breakdown for per-layer details",
		"Check batch configuration if batch size is high",
		"Verify GPU is not thermally throttled",
	}

	return evidence, rootCause, clampConfidence(confidence), contributing, remediation
}

func diagnoseMemoryLeak(ctx context.Context, deps *DiagnosisToolDeps, agent *discovery.AgentEndpoint, timeRange string) ([]diagnosisEvidence, string, float64, []string, []string) {
	addr := escapePromQLLabel(agent.Address)
	var evidence []diagnosisEvidence
	var contributing []string
	rootCause := "undetermined"
	confidence := 0.0

	// Memory growth rate
	if val, err := deps.PromClient.GetMetricValue(ctx, fmt.Sprintf(`deriv(loxilb_agent_gpu_memory_used_bytes{instance="%s"}[%s])`, addr, timeRange)); err == nil {
		v, _ := strconv.ParseFloat(val, 64)
		rateMB := v / (1024 * 1024)
		sev := "info"
		if rateMB > 10 {
			sev = "critical"
			rootCause = "Rapid GPU memory growth detected - likely CUDA memory leak"
			confidence += 0.5
		} else if rateMB > 1 {
			sev = "warning"
			rootCause = "Gradual GPU memory growth detected - possible leak or cache growth"
			confidence += 0.3
		}
		evidence = append(evidence, diagnosisEvidence{Source: "prometheus", Metric: "memory_growth_rate_mbs", Value: fmt.Sprintf("%.2f", rateMB), Severity: sev, Detail: fmt.Sprintf("Memory growing at %.2f MB/s", rateMB)})
	}

	// Current memory utilization
	if val, err := deps.PromClient.GetMetricValue(ctx, fmt.Sprintf(`loxilb_agent_gpu_memory_used_bytes{instance="%s"} / loxilb_agent_gpu_memory_total_bytes{instance="%s"}`, addr, addr)); err == nil {
		v, _ := strconv.ParseFloat(val, 64)
		pct := v * 100
		evidence = append(evidence, diagnosisEvidence{Source: "prometheus", Metric: "memory_utilization_pct", Value: fmt.Sprintf("%.1f", pct), Severity: severityFromMemory(pct), Detail: fmt.Sprintf("GPU memory utilization: %.1f%%", pct)})
		if pct > 90 {
			confidence += 0.2
			contributing = append(contributing, "GPU memory near capacity")
		}
	} else {
		evidence = append(evidence, diagnosisEvidence{Source: "system", Metric: "memory_utilization_pct", Value: "error", Severity: "warning", Detail: fmt.Sprintf("Query failed: %v", err)})
	}

	// KV cache usage
	if val, err := deps.PromClient.GetMetricValue(ctx, fmt.Sprintf(`loxilb_ai_kv_cache_hit_ratio{instance="%s"}`, addr)); err == nil {
		v, _ := strconv.ParseFloat(val, 64)
		evidence = append(evidence, diagnosisEvidence{Source: "prometheus", Metric: "kv_cache_hit_ratio", Value: val, Severity: "info", Detail: fmt.Sprintf("KV cache hit ratio: %.2f", v)})
		if v < 0.5 {
			contributing = append(contributing, "Low KV cache hit ratio may indicate cache eviction pressure")
		}
	}

	remediation := []string{
		"Run detect_memory_leaks for detailed allocation tracking",
		"Check for unclosed CUDA contexts or streams",
		"Monitor with cuda-memcheck or compute-sanitizer",
		"Consider process restart if memory is near capacity",
	}

	return evidence, rootCause, clampConfidence(confidence), contributing, remediation
}

func diagnoseLowThroughput(ctx context.Context, deps *DiagnosisToolDeps, agent *discovery.AgentEndpoint, timeRange string) ([]diagnosisEvidence, string, float64, []string, []string) {
	addr := escapePromQLLabel(agent.Address)
	var evidence []diagnosisEvidence
	var contributing []string
	rootCause := "undetermined"
	confidence := 0.0

	// Request rate
	if val, err := deps.PromClient.GetMetricValue(ctx, fmt.Sprintf(`loxilb_agent_inference_requests_per_sec{instance="%s"}`, addr)); err == nil {
		v, _ := strconv.ParseFloat(val, 64)
		evidence = append(evidence, diagnosisEvidence{Source: "prometheus", Metric: "requests_per_sec", Value: val, Severity: "info", Detail: fmt.Sprintf("Current throughput: %.1f req/s", v)})
	}

	// Throughput trend
	if val, err := deps.PromClient.GetMetricValue(ctx, fmt.Sprintf(`deriv(loxilb_agent_inference_requests_per_sec{instance="%s"}[%s])`, addr, timeRange)); err == nil {
		v, _ := strconv.ParseFloat(val, 64)
		if v < -0.1 {
			evidence = append(evidence, diagnosisEvidence{Source: "prometheus", Metric: "throughput_trend", Value: fmt.Sprintf("%.3f", v), Severity: "warning", Detail: fmt.Sprintf("Throughput declining at %.2f req/s² over %s", v, timeRange)})
			contributing = append(contributing, "Throughput trending downward")
		}
	}

	// GPU utilization - if low, throughput limited by request rate
	if val, err := deps.PromClient.GetMetricValue(ctx, fmt.Sprintf(`avg(loxilb_agent_gpu_utilization_percent{instance="%s"})`, addr)); err == nil {
		v, _ := strconv.ParseFloat(val, 64)
		evidence = append(evidence, diagnosisEvidence{Source: "prometheus", Metric: "gpu_utilization_pct", Value: val, Severity: "info", Detail: fmt.Sprintf("GPU utilization: %.1f%%", v)})
		if v < 50 {
			rootCause = "GPU underutilized - throughput limited by request rate or batch configuration"
			confidence += 0.4
			contributing = append(contributing, "Low GPU utilization suggests insufficient request volume")
		} else if v > 95 {
			rootCause = "GPU saturated - throughput limited by compute capacity"
			confidence += 0.4
			contributing = append(contributing, "GPU fully saturated, no additional compute headroom")
		}
	}

	// Batch size
	if val, err := deps.PromClient.GetMetricValue(ctx, fmt.Sprintf(`avg(loxilb_ai_batch_size{instance="%s"})`, addr)); err == nil {
		v, _ := strconv.ParseFloat(val, 64)
		evidence = append(evidence, diagnosisEvidence{Source: "prometheus", Metric: "batch_size", Value: val, Severity: "info", Detail: fmt.Sprintf("Average batch size: %.1f", v)})
		if v < 4 {
			contributing = append(contributing, "Small batch size limits throughput efficiency")
			confidence += 0.2
		}
	}

	remediation := []string{
		"Run analyze_gpu_utilization for detailed GPU analysis",
		"Increase max_batch_size if GPU has headroom",
		"Check for request queuing or scheduling bottlenecks",
		"Verify network ingress is not a bottleneck",
	}

	return evidence, rootCause, clampConfidence(confidence), contributing, remediation
}

func diagnoseGPUUnderutilization(ctx context.Context, deps *DiagnosisToolDeps, agent *discovery.AgentEndpoint, timeRange string) ([]diagnosisEvidence, string, float64, []string, []string) {
	addr := escapePromQLLabel(agent.Address)
	var evidence []diagnosisEvidence
	var contributing []string
	rootCause := "undetermined"
	confidence := 0.0

	// GPU utilization
	if val, err := deps.PromClient.GetMetricValue(ctx, fmt.Sprintf(`avg_over_time(loxilb_agent_gpu_utilization_percent{instance="%s"}[%s])`, addr, timeRange)); err == nil {
		v, _ := strconv.ParseFloat(val, 64)
		sev := "info"
		if v < 20 {
			sev = "critical"
		} else if v < 50 {
			sev = "warning"
		}
		evidence = append(evidence, diagnosisEvidence{Source: "prometheus", Metric: "gpu_utilization_pct", Value: val, Severity: sev, Detail: fmt.Sprintf("GPU utilization: %.1f%%", v)})
	}

	// Request rate - low requests = expected underutilization
	if val, err := deps.PromClient.GetMetricValue(ctx, fmt.Sprintf(`loxilb_agent_inference_requests_per_sec{instance="%s"}`, addr)); err == nil {
		v, _ := strconv.ParseFloat(val, 64)
		evidence = append(evidence, diagnosisEvidence{Source: "prometheus", Metric: "requests_per_sec", Value: val, Severity: "info", Detail: fmt.Sprintf("Request rate: %.1f/s", v)})
		if v < 1 {
			rootCause = "Low request volume - GPU idle due to insufficient workload"
			confidence += 0.5
			contributing = append(contributing, "Request rate below 1/s")
		}
	}

	// Batch size - small batches mean more idle time
	if val, err := deps.PromClient.GetMetricValue(ctx, fmt.Sprintf(`avg(loxilb_ai_batch_size{instance="%s"})`, addr)); err == nil {
		v, _ := strconv.ParseFloat(val, 64)
		evidence = append(evidence, diagnosisEvidence{Source: "prometheus", Metric: "batch_size", Value: val, Severity: "info", Detail: fmt.Sprintf("Average batch size: %.1f", v)})
		if v < 4 {
			contributing = append(contributing, "Small batch sizes reduce GPU parallelism")
			confidence += 0.2
		}
	}

	if rootCause == "undetermined" {
		rootCause = "GPU underutilization without clear single cause"
		confidence = 0.3
	}

	remediation := []string{
		"Run analyze_gpu_utilization for idle period analysis",
		"Increase batch_timeout to allow larger batches",
		"Consider consolidating workloads to fewer GPUs",
		"Check if CUDA streams are configured for concurrency",
	}

	return evidence, rootCause, clampConfidence(confidence), contributing, remediation
}

func diagnoseConnectionErrors(ctx context.Context, deps *DiagnosisToolDeps, agent *discovery.AgentEndpoint, timeRange string) ([]diagnosisEvidence, string, float64, []string, []string) {
	addr := escapePromQLLabel(agent.Address)
	var evidence []diagnosisEvidence
	var contributing []string
	rootCause := "undetermined"
	confidence := 0.0

	// Network error rate over time range
	if val, err := deps.PromClient.GetMetricValue(ctx, fmt.Sprintf(`rate(loxilb_agent_network_errors_total{instance="%s"}[%s])`, addr, timeRange)); err == nil {
		v, _ := strconv.ParseFloat(val, 64)
		sev := "info"
		if v > 10 {
			sev = "critical"
			rootCause = "High network error rate indicates active connectivity issues"
			confidence += 0.5
		} else if v > 1 {
			sev = "warning"
			rootCause = "Elevated network error rate"
			confidence += 0.3
		}
		evidence = append(evidence, diagnosisEvidence{Source: "prometheus", Metric: "network_error_rate", Value: fmt.Sprintf("%.2f", v), Severity: sev, Detail: fmt.Sprintf("Network error rate: %.2f/s over %s", v, timeRange)})
	}

	// Network RTT
	if val, err := deps.PromClient.GetMetricValue(ctx, fmt.Sprintf(`loxilb_agent_network_rtt_avg_ms{instance="%s"}`, addr)); err == nil {
		v, _ := strconv.ParseFloat(val, 64)
		evidence = append(evidence, diagnosisEvidence{Source: "prometheus", Metric: "network_rtt_ms", Value: val, Severity: severityFromRTT(v), Detail: fmt.Sprintf("Network RTT: %.1fms", v)})
		if v > 100 {
			contributing = append(contributing, "Very high network latency may cause connection timeouts")
			confidence += 0.2
		}
	}

	// Agent health - use the specific agent passed in
	if !agent.Healthy {
		evidence = append(evidence, diagnosisEvidence{Source: "registry", Metric: "agent_healthy", Value: "false", Severity: "critical", Detail: "Agent health check failing"})
		contributing = append(contributing, "Agent itself is unhealthy")
		confidence += 0.2
	}

	remediation := []string{
		"Check network connectivity to agent node",
		"Verify firewall rules and security groups",
		"Check DNS resolution and service discovery",
		"Review load balancer connection limits",
	}

	return evidence, rootCause, clampConfidence(confidence), contributing, remediation
}

func diagnoseRequestFailures(ctx context.Context, deps *DiagnosisToolDeps, agent *discovery.AgentEndpoint, timeRange string) ([]diagnosisEvidence, string, float64, []string, []string) {
	addr := escapePromQLLabel(agent.Address)
	var evidence []diagnosisEvidence
	var contributing []string
	rootCause := "undetermined"
	confidence := 0.0

	// Collection error rate over time range
	if val, err := deps.PromClient.GetMetricValue(ctx, fmt.Sprintf(`rate(loxilb_agent_collection_errors_total{instance="%s"}[%s])`, addr, timeRange)); err == nil {
		v, _ := strconv.ParseFloat(val, 64)
		if v > 1 {
			evidence = append(evidence, diagnosisEvidence{Source: "prometheus", Metric: "collection_error_rate", Value: fmt.Sprintf("%.2f", v), Severity: "warning", Detail: fmt.Sprintf("Collection error rate: %.2f/s over %s", v, timeRange)})
			contributing = append(contributing, "Active collection errors indicate probe instability")
		}
	}

	// GPU health score
	if val, err := deps.PromClient.GetMetricValue(ctx, fmt.Sprintf(`avg(loxilb_agent_gpu_health_score_overall{instance="%s"})`, addr)); err == nil {
		v, _ := strconv.ParseFloat(val, 64)
		sev := "info"
		if v < 0.3 {
			sev = "critical"
			rootCause = "GPU health critically degraded - likely causing request failures"
			confidence += 0.4
		} else if v < 0.5 {
			sev = "warning"
			contributing = append(contributing, "GPU health degraded")
		}
		evidence = append(evidence, diagnosisEvidence{Source: "prometheus", Metric: "gpu_health_score", Value: val, Severity: sev, Detail: fmt.Sprintf("GPU health score: %.2f", v)})
	}

	// Memory pressure
	if val, err := deps.PromClient.GetMetricValue(ctx, fmt.Sprintf(`loxilb_agent_gpu_memory_used_bytes{instance="%s"} / loxilb_agent_gpu_memory_total_bytes{instance="%s"}`, addr, addr)); err == nil {
		v, _ := strconv.ParseFloat(val, 64)
		pct := v * 100
		if pct > 95 {
			evidence = append(evidence, diagnosisEvidence{Source: "prometheus", Metric: "memory_utilization_pct", Value: fmt.Sprintf("%.1f", pct), Severity: "critical", Detail: fmt.Sprintf("GPU memory: %.1f%% - OOM risk", pct)})
			if rootCause == "undetermined" {
				rootCause = "GPU memory exhaustion causing request failures (OOM)"
			}
			confidence += 0.4
			contributing = append(contributing, "GPU memory near capacity - OOM kills likely")
		}
	}

	remediation := []string{
		"Run health_check for comprehensive status",
		"Run detect_memory_leaks if memory pressure detected",
		"Check application logs for error details",
		"Verify GPU hardware health with nvidia-smi",
	}

	return evidence, rootCause, clampConfidence(confidence), contributing, remediation
}

// --- Helper functions ---

func severityFromLatency(ms float64) string {
	if ms > 2000 {
		return "critical"
	} else if ms > 500 {
		return "warning"
	}
	return "info"
}

func severityFromRTT(ms float64) string {
	if ms > 100 {
		return "critical"
	} else if ms > 20 {
		return "warning"
	}
	return "info"
}

func severityFromMemory(pct float64) string {
	if pct > 95 {
		return "critical"
	} else if pct > 85 {
		return "warning"
	}
	return "info"
}

func clampConfidence(c float64) float64 {
	if c > 1.0 {
		return 1.0
	}
	if c < 0.0 {
		return 0.0
	}
	return c
}

// --------------------------------------------------------------------------
// Tool 2.6: correlate_events
// --------------------------------------------------------------------------

// NewCorrelateEventsTool creates the correlate_events MCP tool definition
func NewCorrelateEventsTool() mcp.Tool {
	return mcp.NewTool("correlate_events",
		mcp.WithDescription(
			"Correlate events across eBPF probe layers for a specific request. "+
				"Traces a request through common_probe → vllm_probe → cuda_probe layers. "+
				"Returns an ordered event timeline with E2E latency breakdown. "+
				"Requires agent REST API support for event correlation.",
		),
		mcp.WithString("node",
			mcp.Required(),
			mcp.Description("Target agent node name"),
		),
		mcp.WithNumber("pid",
			mcp.Description("Process ID to correlate events for (optional)"),
		),
		mcp.WithString("request_id",
			mcp.Description("Hex request ID from common_probe ring buffer (optional)"),
		),
		mcp.WithNumber("time_window_ms",
			mcp.Description("Time window in milliseconds to search for events (default: 5000)"),
		),
	)
}

// HandleCorrelateEvents handles the correlate_events tool call
func HandleCorrelateEvents(deps *DiagnosisToolDeps) func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		node, err := request.RequireString("node")
		if err != nil {
			return mcp.NewToolResultError("'node' parameter is required"), nil
		}

		agent, ok := deps.Registry.GetAgent(node)
		if !ok {
			return mcp.NewToolResultError(fmt.Sprintf("agent node '%s' not found in registry", node)), nil
		}

		pid := request.GetInt("pid", 0)
		requestID := request.GetString("request_id", "")
		timeWindowMs := request.GetInt("time_window_ms", 5000)

		// This tool requires agent REST API - no Prometheus fallback
		events, err := deps.AgentClient.GetCorrelatedEvents(ctx, agent.Address, pid, requestID, timeWindowMs)
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf(
				"Event correlation unavailable for node '%s': %v. "+
					"This feature requires agent REST API support (/api/v1/events endpoint).", node, err)), nil
		}

		// Build event timeline grouped by layer
		layerEvents := make(map[string][]map[string]any)
		for _, e := range events.Events {
			entry := map[string]any{
				"timestamp_ns": e.TimestampNs,
				"event_type":   e.EventType,
			}
			if e.DurationUs > 0 {
				entry["duration_us"] = e.DurationUs
			}
			if e.Details != "" {
				entry["details"] = e.Details
			}
			layerEvents[e.Layer] = append(layerEvents[e.Layer], entry)
		}

		// Check completeness
		expectedLayers := []string{"common_probe", "vllm_probe", "cuda_probe"}
		var missingLayers []string
		for _, l := range expectedLayers {
			if _, ok := layerEvents[l]; !ok {
				missingLayers = append(missingLayers, l)
			}
		}

		response := map[string]any{
			"node":           node,
			"request_id":     events.RequestID,
			"e2e_latency_ms": events.E2ELatency,
			"complete":       events.Complete,
			"total_events":   len(events.Events),
			"layer_events":   layerEvents,
			"missing_layers": missingLayers,
		}

		jsonBytes, err := json.MarshalIndent(response, "", "  ")
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("failed to marshal response: %v", err)), nil
		}
		return mcp.NewToolResultText(string(jsonBytes)), nil
	}
}
