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
	"time"

	"github.com/loxilb-io/loxilb-ebpf-agent/options"
	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/mcp/clients"
	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/mcp/discovery"
	"github.com/mark3labs/mcp-go/mcp"
)

// AnalysisToolDeps holds dependencies shared by all analysis tool handlers
type AnalysisToolDeps struct {
	Registry    *discovery.AgentRegistry
	PromClient  *clients.PrometheusClient
	AgentClient *clients.AgentAPIClient
}

// --------------------------------------------------------------------------
// Tool 2.2: analyze_latency_breakdown
// --------------------------------------------------------------------------

// NewAnalyzeLatencyBreakdownTool creates the analyze_latency_breakdown tool definition
func NewAnalyzeLatencyBreakdownTool() mcp.Tool {
	return mcp.NewTool("analyze_latency_breakdown",
		mcp.WithDescription(
			"Analyze per-layer latency breakdown for LLM inference on a node. "+
				"Returns breakdown across: network_ingress, framework_queue, batch_formation, "+
				"prefill, decode, cuda_kernel, network_egress. "+
				"Identifies the bottleneck phase and provides remediation recommendations.",
		),
		mcp.WithString("node",
			mcp.Required(),
			mcp.Description("Target agent node name"),
		),
		mcp.WithNumber("pid",
			mcp.Description("Process ID for PID-specific breakdown (optional)"),
		),
		mcp.WithString("time_range",
			mcp.Description("Analysis time range (default: '15m')"),
		),
		mcp.WithNumber("percentile",
			mcp.Description("Latency percentile: 50, 95, or 99 (default: 99)"),
		),
	)
}

// HandleAnalyzeLatencyBreakdown handles the analyze_latency_breakdown tool call
func HandleAnalyzeLatencyBreakdown(deps *AnalysisToolDeps) func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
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
		timeRange := request.GetString("time_range", "15m")
		percentile := request.GetInt("percentile", 99)

		// Try agent REST API first for detailed breakdown
		breakdown, agentErr := deps.AgentClient.AnalyzeLatency(ctx, agent.Address, pid, timeRange, percentile)
		if agentErr == nil {
			return buildLatencyResponse(node, agent, breakdown)
		}

		// Fallback: Prometheus-only latency analysis
		return buildPrometheusLatencyFallback(ctx, node, agent, deps.PromClient, timeRange)
	}
}

func buildLatencyResponse(node string, agent *discovery.AgentEndpoint, breakdown *clients.LatencyBreakdown) (*mcp.CallToolResult, error) {
	layers := make([]map[string]any, 0, len(breakdown.Layers))
	var bottleneckLayer string
	var bottleneckPct float64

	for _, l := range breakdown.Layers {
		entry := map[string]any{
			"name":       l.Name,
			"p50_ms":     l.P50Ms,
			"p95_ms":     l.P95Ms,
			"p99_ms":     l.P99Ms,
			"percentage": l.Percentage,
		}
		layers = append(layers, entry)
		if l.Percentage > bottleneckPct {
			bottleneckPct = l.Percentage
			bottleneckLayer = l.Name
		}
	}

	response := map[string]any{
		"node":        node,
		"address":     agent.Address,
		"total_p99":   breakdown.TotalP99Ms,
		"bottleneck":  bottleneckLayer,
		"layers":      layers,
		"remediation": getLatencyRemediation(bottleneckLayer),
		"source":      "agent_api",
	}

	jsonBytes, err := json.MarshalIndent(response, "", "  ")
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("failed to marshal response: %v", err)), nil
	}
	return mcp.NewToolResultText(string(jsonBytes)), nil
}

func buildPrometheusLatencyFallback(ctx context.Context, node string, agent *discovery.AgentEndpoint, prom *clients.PrometheusClient, timeRange string) (*mcp.CallToolResult, error) {
	escapedAddr := escapePromQLLabel(agent.Address)
	metrics := map[string]string{
		"inference_p99": fmt.Sprintf(`loxilb_agent_inference_latency_p99_ms{instance="%s"}`, escapedAddr),
		"network_rtt":   fmt.Sprintf(`loxilb_agent_network_rtt_avg_ms{instance="%s"}`, escapedAddr),
		"request_duration": fmt.Sprintf(`loxilb_ai_request_duration_seconds{instance="%s"}`, escapedAddr),
	}

	results := make(map[string]any)
	for name, query := range metrics {
		if val, err := prom.GetMetricValue(ctx, query); err == nil {
			results[name] = val
		}
	}

	// Compute rough breakdown from available data
	var recommendations []string
	if p99, ok := results["inference_p99"]; ok {
		if v, err := strconv.ParseFloat(p99.(string), 64); err == nil && v > 500 {
			recommendations = append(recommendations, "P99 inference latency exceeds 500ms - check batch size and GPU utilization")
		}
	}
	if rtt, ok := results["network_rtt"]; ok {
		if v, err := strconv.ParseFloat(rtt.(string), 64); err == nil && v > 10 {
			recommendations = append(recommendations, fmt.Sprintf("Network RTT %.1fms is elevated - check network path", v))
		}
	}

	response := map[string]any{
		"node":            node,
		"address":         agent.Address,
		"metrics":         results,
		"recommendations": recommendations,
		"source":          "prometheus_fallback",
		"note":            "Agent REST API unavailable. Showing Prometheus-only approximation.",
	}

	jsonBytes, err := json.MarshalIndent(response, "", "  ")
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("failed to marshal response: %v", err)), nil
	}
	return mcp.NewToolResultText(string(jsonBytes)), nil
}

// latency remediation recommendations per bottleneck layer
var latencyRemediations = map[string][]string{
	"network_ingress":   {"Check network bandwidth and MTU settings", "Verify load balancer connection pooling", "Consider HTTP/2 or gRPC multiplexing"},
	"framework_queue":   {"Increase request queue depth", "Scale up worker threads", "Check for request scheduling contention"},
	"batch_formation":   {"Reduce batch_timeout to decrease waiting time", "Adjust max_batch_size for latency vs throughput tradeoff"},
	"prefill":           {"Optimize KV cache prefill strategy", "Consider chunked prefill for long prompts", "Check GPU memory for KV cache pressure"},
	"decode":            {"Increase decode parallelism", "Check for GPU memory fragmentation", "Optimize sampling strategy"},
	"cuda_kernel":       {"Check GPU thermal throttling", "Verify CUDA compute capability compatibility", "Profile kernel occupancy"},
	"network_egress":    {"Enable response streaming", "Check output token buffer size", "Verify network egress bandwidth"},
}

func getLatencyRemediation(bottleneck string) []string {
	if recs, ok := latencyRemediations[bottleneck]; ok {
		return recs
	}
	return []string{"Run health_check for comprehensive diagnostics"}
}

// --------------------------------------------------------------------------
// Tool 2.3: analyze_gpu_utilization
// --------------------------------------------------------------------------

// NewAnalyzeGPUUtilizationTool creates the analyze_gpu_utilization tool definition
func NewAnalyzeGPUUtilizationTool() mcp.Tool {
	return mcp.NewTool("analyze_gpu_utilization",
		mcp.WithDescription(
			"Analyze GPU utilization patterns on a node. "+
				"Returns utilization statistics, idle period analysis, CUDA kernel stats, "+
				"and optimization opportunities. Identifies underutilization causes.",
		),
		mcp.WithString("node",
			mcp.Required(),
			mcp.Description("Target agent node name"),
		),
		mcp.WithNumber("pid",
			mcp.Description("Process ID for PID-specific analysis (optional)"),
		),
		mcp.WithNumber("device_id",
			mcp.Description("GPU device ID (default: all devices)"),
		),
		mcp.WithString("time_range",
			mcp.Description("Analysis time range (default: '15m')"),
		),
	)
}

// HandleAnalyzeGPUUtilization handles the analyze_gpu_utilization tool call
func HandleAnalyzeGPUUtilization(deps *AnalysisToolDeps) func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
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
		deviceID := request.GetInt("device_id", -1)
		timeRange := request.GetString("time_range", "15m")

		// Try agent REST API for detailed analysis
		analysis, agentErr := deps.AgentClient.AnalyzeGPU(ctx, agent.Address, pid, deviceID, timeRange)
		if agentErr == nil {
			return buildGPUAnalysisResponse(node, agent, analysis)
		}

		// Fallback: Prometheus-only GPU analysis
		return buildPrometheusGPUFallback(ctx, node, agent, deps.PromClient, timeRange)
	}
}

func buildGPUAnalysisResponse(node string, agent *discovery.AgentEndpoint, analysis *clients.GPUAnalysis) (*mcp.CallToolResult, error) {
	response := map[string]any{
		"node":            node,
		"address":         agent.Address,
		"utilization_pct": analysis.Utilization,
		"idle_periods":    analysis.IdlePeriods,
		"kernel_stats":    analysis.KernelStats,
		"recommendations": analysis.Recommendations,
		"source":          "agent_api",
	}

	jsonBytes, err := json.MarshalIndent(response, "", "  ")
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("failed to marshal response: %v", err)), nil
	}
	return mcp.NewToolResultText(string(jsonBytes)), nil
}

func buildPrometheusGPUFallback(ctx context.Context, node string, agent *discovery.AgentEndpoint, prom *clients.PrometheusClient, timeRange string) (*mcp.CallToolResult, error) {
	escapedAddr := escapePromQLLabel(agent.Address)

	metrics := make(map[string]any)
	var recommendations []string

	// Current utilization
	if val, err := prom.GetMetricValue(ctx, fmt.Sprintf(`avg(loxilb_agent_gpu_utilization_percent{instance="%s"})`, escapedAddr)); err == nil {
		metrics["avg_utilization_pct"] = val
		if v, e := strconv.ParseFloat(val, 64); e == nil {
			if v < 30 {
				recommendations = append(recommendations, "GPU utilization below 30% - consider increasing batch size or request concurrency")
			} else if v < 50 {
				recommendations = append(recommendations, "GPU utilization moderate - check for scheduling gaps between batches")
			}
		}
	}

	// Memory utilization
	if val, err := prom.GetMetricValue(ctx, fmt.Sprintf(`avg(loxilb_agent_gpu_memory_used_bytes{instance="%s"} / loxilb_agent_gpu_memory_total_bytes{instance="%s"}) * 100`, escapedAddr, escapedAddr)); err == nil {
		metrics["avg_memory_utilization_pct"] = val
	}

	// Temperature
	if val, err := prom.GetMetricValue(ctx, fmt.Sprintf(`max(loxilb_agent_gpu_temperature_celsius{instance="%s"})`, escapedAddr)); err == nil {
		metrics["max_temperature_c"] = val
		if v, e := strconv.ParseFloat(val, 64); e == nil && v > 85 {
			recommendations = append(recommendations, fmt.Sprintf("GPU temperature %.0f°C may cause thermal throttling", v))
		}
	}

	// Power
	if val, err := prom.GetMetricValue(ctx, fmt.Sprintf(`avg(loxilb_agent_gpu_power_watts{instance="%s"})`, escapedAddr)); err == nil {
		metrics["avg_power_watts"] = val
	}

	// Utilization trend over time range
	duration, _ := parseDuration(timeRange)
	if duration == 0 {
		duration = 15 * time.Minute
	}
	end := time.Now()
	start := end.Add(-duration)
	step := duration / 30
	if step < 15*time.Second {
		step = 15 * time.Second
	}

	if resp, err := prom.QueryRange(ctx, fmt.Sprintf(`avg(loxilb_agent_gpu_utilization_percent{instance="%s"})`, escapedAddr), start, end, step); err == nil && len(resp.Data.Result) > 0 {
		metrics["utilization_trend_points"] = len(resp.Data.Result[0].Values)
	}

	response := map[string]any{
		"node":            node,
		"address":         agent.Address,
		"metrics":         metrics,
		"recommendations": recommendations,
		"source":          "prometheus_fallback",
		"note":            "Agent REST API unavailable. Showing Prometheus-only analysis.",
	}

	jsonBytes, err := json.MarshalIndent(response, "", "  ")
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("failed to marshal response: %v", err)), nil
	}
	return mcp.NewToolResultText(string(jsonBytes)), nil
}

// --------------------------------------------------------------------------
// Tool 2.4: detect_memory_leaks
// --------------------------------------------------------------------------

// NewDetectMemoryLeaksTool creates the detect_memory_leaks tool definition
func NewDetectMemoryLeaksTool() mcp.Tool {
	return mcp.NewTool("detect_memory_leaks",
		mcp.WithDescription(
			"Detect potential CUDA memory leaks on a node. "+
				"Analyzes GPU memory allocation/deallocation patterns to identify leaks. "+
				"Returns leak severity, net leak size, leak rate, and suspected allocations.",
		),
		mcp.WithString("node",
			mcp.Required(),
			mcp.Description("Target agent node name"),
		),
		mcp.WithNumber("pid",
			mcp.Description("Process ID for PID-specific detection (optional)"),
		),
		mcp.WithString("time_range",
			mcp.Description("Analysis time range (default: '30m')"),
		),
		mcp.WithNumber("threshold_mb",
			mcp.Description("Memory growth threshold in MB to flag as leak (default: 100)"),
		),
	)
}

// HandleDetectMemoryLeaks handles the detect_memory_leaks tool call
func HandleDetectMemoryLeaks(deps *AnalysisToolDeps) func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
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
		timeRange := request.GetString("time_range", "30m")
		// Phase 5 CONF-02: MCPAnalysisMemoryMB (100 default) is operator-tunable
		// via options.Cfg().Thresholds.MCPAnalysisMemoryMB. Defensive nil-check
		// handles the case where SetLive has not yet run (Plan 06 moves the
		// canonical install site to main.go; until then, NewGPUMonitor wires it).
		defaultThresholdMB := 100
		if c := options.Cfg(); c != nil {
			defaultThresholdMB = c.Thresholds.MCPAnalysisMemoryMB
		}
		thresholdMB := request.GetInt("threshold_mb", defaultThresholdMB)

		// Try agent REST API for detailed leak detection
		result, agentErr := deps.AgentClient.DetectMemoryLeaks(ctx, agent.Address, pid, timeRange, thresholdMB)
		if agentErr == nil {
			return buildMemoryLeakResponse(node, agent, result)
		}

		// Fallback: Prometheus-based memory trend analysis
		return buildPrometheusMemoryFallback(ctx, node, agent, deps.PromClient, timeRange, thresholdMB)
	}
}

func buildMemoryLeakResponse(node string, agent *discovery.AgentEndpoint, result *clients.MemoryLeakResult) (*mcp.CallToolResult, error) {
	response := map[string]any{
		"node":          node,
		"address":       agent.Address,
		"leak_detected": result.LeakDetected,
		"severity":      result.Severity,
		"net_leak_mb":   result.NetLeakMB,
		"leak_rate_mbs": result.LeakRateMBs,
		"allocations":   result.Allocations,
		"source":        "agent_api",
	}

	var recommendations []string
	if result.LeakDetected {
		switch result.Severity {
		case "critical":
			recommendations = append(recommendations, "Immediate action required: restart affected process to reclaim memory")
			recommendations = append(recommendations, "Profile CUDA allocations with compute-sanitizer or cuda-memcheck")
		case "high":
			recommendations = append(recommendations, "Monitor memory growth rate - may require process restart within hours")
			recommendations = append(recommendations, "Check for unclosed CUDA contexts or streams")
		default:
			recommendations = append(recommendations, "Monitor memory trend - may stabilize after warmup")
		}
	}
	response["recommendations"] = recommendations

	jsonBytes, err := json.MarshalIndent(response, "", "  ")
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("failed to marshal response: %v", err)), nil
	}
	return mcp.NewToolResultText(string(jsonBytes)), nil
}

func buildPrometheusMemoryFallback(ctx context.Context, node string, agent *discovery.AgentEndpoint, prom *clients.PrometheusClient, timeRange string, thresholdMB int) (*mcp.CallToolResult, error) {
	escapedAddr := escapePromQLLabel(agent.Address)

	duration, _ := parseDuration(timeRange)
	if duration == 0 {
		duration = 30 * time.Minute
	}

	// Memory growth rate via deriv()
	derivQuery := fmt.Sprintf(`deriv(loxilb_agent_gpu_memory_used_bytes{instance="%s"}[%s])`, escapedAddr, timeRange)
	growthRateBytesPerSec := 0.0
	if val, err := prom.GetMetricValue(ctx, derivQuery); err == nil {
		growthRateBytesPerSec, _ = strconv.ParseFloat(val, 64)
	}

	// Current memory usage
	currentUsed := 0.0
	if val, err := prom.GetMetricValue(ctx, fmt.Sprintf(`loxilb_agent_gpu_memory_used_bytes{instance="%s"}`, escapedAddr)); err == nil {
		currentUsed, _ = strconv.ParseFloat(val, 64)
	}

	totalMem := 0.0
	if val, err := prom.GetMetricValue(ctx, fmt.Sprintf(`loxilb_agent_gpu_memory_total_bytes{instance="%s"}`, escapedAddr)); err == nil {
		totalMem, _ = strconv.ParseFloat(val, 64)
	}

	growthRateMBPerSec := growthRateBytesPerSec / (1024 * 1024)
	projectedGrowthMB := growthRateMBPerSec * duration.Seconds()

	leakDetected := projectedGrowthMB > float64(thresholdMB) && growthRateBytesPerSec > 0
	severity := "none"
	if leakDetected {
		if growthRateMBPerSec > 10 {
			severity = "critical"
		} else if growthRateMBPerSec > 1 {
			severity = "high"
		} else {
			severity = "medium"
		}
	}

	var recommendations []string
	if leakDetected {
		recommendations = append(recommendations, fmt.Sprintf("Memory growing at %.2f MB/s - projected %.0f MB growth over %s", growthRateMBPerSec, projectedGrowthMB, timeRange))
		if totalMem > 0 {
			remainingMB := (totalMem - currentUsed) / (1024 * 1024)
			if growthRateMBPerSec > 0 {
				timeToOOM := remainingMB / growthRateMBPerSec
				recommendations = append(recommendations, fmt.Sprintf("Estimated time to OOM: %.0f seconds (%.1f minutes)", timeToOOM, timeToOOM/60))
			}
		}
		recommendations = append(recommendations, "Use agent REST API for detailed allocation-level leak detection")
	}

	response := map[string]any{
		"node":               node,
		"address":            agent.Address,
		"leak_detected":      leakDetected,
		"severity":           severity,
		"growth_rate_mbs":    growthRateMBPerSec,
		"projected_growth_mb": projectedGrowthMB,
		"current_used_bytes": currentUsed,
		"total_bytes":        totalMem,
		"recommendations":    recommendations,
		"source":             "prometheus_fallback",
		"note":               "Agent REST API unavailable. Showing Prometheus-based trend analysis.",
	}

	jsonBytes, err := json.MarshalIndent(response, "", "  ")
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("failed to marshal response: %v", err)), nil
	}
	return mcp.NewToolResultText(string(jsonBytes)), nil
}
