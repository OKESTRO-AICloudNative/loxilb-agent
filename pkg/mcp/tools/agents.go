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
	"math"
	"strconv"
	"strings"
	"sync"

	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/mcp/clients"
	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/mcp/discovery"
	"github.com/mark3labs/mcp-go/mcp"
)

// NewListAgentsTool creates the list_agents MCP tool definition
func NewListAgentsTool() mcp.Tool {
	return mcp.NewTool("list_agents",
		mcp.WithDescription(
			"List all registered loxilb-ebpf-agent instances. "+
				"Returns agent nodes with health status, labels, and summary information. "+
				"Can filter by health status or label selectors.",
		),
		mcp.WithString("health_status",
			mcp.Description("Filter by health status: healthy, unhealthy, all (default: all)"),
		),
		mcp.WithString("label_selector",
			mcp.Description("Filter by labels in key=value format, comma-separated (e.g., 'gpu=nvidia,tier=production')"),
		),
	)
}

// NewGetAgentStatusTool creates the get_agent_status MCP tool definition
func NewGetAgentStatusTool() mcp.Tool {
	return mcp.NewTool("get_agent_status",
		mcp.WithDescription(
			"Get detailed status for a specific loxilb-ebpf-agent node. "+
				"Returns health information, key metrics summary, probe status, and uptime.",
		),
		mcp.WithString("node",
			mcp.Required(),
			mcp.Description("Target agent node name"),
		),
	)
}

// AgentToolDeps holds dependencies for agent tool handlers
type AgentToolDeps struct {
	Registry   *discovery.AgentRegistry
	PromClient *clients.PrometheusClient
}

// HandleListAgents handles the list_agents tool call
func HandleListAgents(deps *AgentToolDeps) func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		healthFilter := request.GetString("health_status", "all")
		labelSelector := request.GetString("label_selector", "")

		var agents []discovery.AgentEndpoint

		// Apply label filter if specified
		if labelSelector != "" {
			labels := parseLabelSelector(labelSelector)
			agents = deps.Registry.GetAgentsByLabel(labels)
		} else {
			agents = deps.Registry.GetAllAgents()
		}

		// Apply health filter
		if healthFilter != "all" {
			filtered := make([]discovery.AgentEndpoint, 0)
			for _, a := range agents {
				switch healthFilter {
				case "healthy":
					if a.Healthy {
						filtered = append(filtered, a)
					}
				case "unhealthy":
					if !a.Healthy {
						filtered = append(filtered, a)
					}
				}
			}
			agents = filtered
		}

		// Build response
		agentList := make([]map[string]any, 0, len(agents))
		for _, a := range agents {
			entry := map[string]any{
				"node":      a.Node,
				"address":   a.Address,
				"healthy":   a.Healthy,
				"labels":    a.Labels,
				"last_seen": a.LastSeen,
			}
			if a.LastError != "" {
				entry["last_error"] = a.LastError
			}
			agentList = append(agentList, entry)
		}

		response := map[string]any{
			"total_agents":   deps.Registry.AgentCount(),
			"filtered_count": len(agentList),
			"health_filter":  healthFilter,
			"agents":         agentList,
		}

		jsonBytes, err := json.MarshalIndent(response, "", "  ")
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("failed to marshal response: %v", err)), nil
		}

		return mcp.NewToolResultText(string(jsonBytes)), nil
	}
}

// HandleGetAgentStatus handles the get_agent_status tool call
func HandleGetAgentStatus(deps *AgentToolDeps) func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		node, err := request.RequireString("node")
		if err != nil {
			return mcp.NewToolResultError("'node' parameter is required"), nil
		}

		agent, ok := deps.Registry.GetAgent(node)
		if !ok {
			return mcp.NewToolResultError(fmt.Sprintf("agent node '%s' not found in registry", node)), nil
		}

		response := map[string]any{
			"node":       agent.Node,
			"address":    agent.Address,
			"healthy":    agent.Healthy,
			"labels":     agent.Labels,
			"last_seen":  agent.LastSeen,
			"last_error": agent.LastError,
			"fail_count": agent.FailCount,
		}

		// Fetch key metrics summary from Prometheus
		metricsSummary := make(map[string]any)

		escapedAddr := escapePromQLLabel(agent.Address)

		// GPU utilization
		if val, err := deps.PromClient.GetMetricValue(ctx,
			fmt.Sprintf(`avg(loxilb_agent_gpu_utilization_percent{instance="%s"})`, escapedAddr)); err == nil {
			metricsSummary["avg_gpu_utilization"] = val
		}

		// GPU memory
		if val, err := deps.PromClient.GetMetricValue(ctx,
			fmt.Sprintf(`avg(loxilb_agent_gpu_memory_used_bytes{instance="%s"})`, escapedAddr)); err == nil {
			metricsSummary["avg_gpu_memory_used"] = val
		}

		// GPU temperature
		if val, err := deps.PromClient.GetMetricValue(ctx,
			fmt.Sprintf(`max(loxilb_agent_gpu_temperature_celsius{instance="%s"})`, escapedAddr)); err == nil {
			metricsSummary["max_gpu_temperature"] = val
		}

		// Health score
		if val, err := deps.PromClient.GetMetricValue(ctx,
			fmt.Sprintf(`avg(loxilb_agent_gpu_health_score_overall{instance="%s"})`, escapedAddr)); err == nil {
			metricsSummary["avg_health_score"] = val
		}

		// Inference throughput (requests per second over last 5m)
		if val, err := deps.PromClient.GetMetricValue(ctx,
			fmt.Sprintf(`sum(rate(loxilb_agent_requests_total{instance="%s"}[5m]))`, escapedAddr)); err == nil {
			metricsSummary["throughput_rps"] = val
		}

		// Latency (Schedule duration P95 - closest proxy to inference overhead)
		if val, err := deps.PromClient.GetMetricValue(ctx,
			fmt.Sprintf(`histogram_quantile(0.95, sum(rate(loxilb_agent_schedule_duration_seconds_bucket{instance="%s"}[5m])) by (le))`, escapedAddr)); err == nil {
			metricsSummary["latency_p95_s"] = val
		}

		if len(metricsSummary) > 0 {
			response["metrics_summary"] = metricsSummary
		} else {
			response["metrics_summary"] = "No metrics available from Prometheus"
		}

		jsonBytes, err := json.MarshalIndent(response, "", "  ")
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("failed to marshal response: %v", err)), nil
		}

		return mcp.NewToolResultText(string(jsonBytes)), nil
	}
}

func parseLabelSelector(selector string) map[string]string {
	labels := make(map[string]string)
	for _, part := range strings.Split(selector, ",") {
		part = strings.TrimSpace(part)
		if kv := strings.SplitN(part, "=", 2); len(kv) == 2 {
			labels[strings.TrimSpace(kv[0])] = strings.TrimSpace(kv[1])
		}
	}
	return labels
}

// --------------------------------------------------------------------------
// Tool 2.7: compare_agents
// --------------------------------------------------------------------------

// NewCompareAgentsTool creates the compare_agents MCP tool definition
func NewCompareAgentsTool() mcp.Tool {
	return mcp.NewTool("compare_agents",
		mcp.WithDescription(
			"Compare performance metrics across multiple agent nodes. "+
				"Queries key metrics in parallel and returns a comparison table "+
				"with per-node values and statistical summary (min, max, avg, stddev). "+
				"Useful for identifying outliers and load imbalances.",
		),
		mcp.WithString("metrics",
			mcp.Description("Comma-separated metrics to compare: gpu_util, memory_used, temperature, latency, throughput, health_score (default: all)"),
		),
		mcp.WithString("nodes",
			mcp.Description("Comma-separated node names to compare (default: all healthy agents)"),
		),
	)
}

// comparisonMetric defines a metric for cross-node comparison
type comparisonMetric struct {
	Name  string
	Query string // PromQL template with %s for instance
}

var defaultComparisonMetrics = []comparisonMetric{
	{Name: "gpu_util_pct", Query: `avg(loxilb_agent_gpu_utilization_percent{instance="%s"})`},
	{Name: "memory_used_bytes", Query: `avg(loxilb_agent_gpu_memory_used_bytes{instance="%s"})`},
	{Name: "temperature_c", Query: `max(loxilb_agent_gpu_temperature_celsius{instance="%s"})`},
	{Name: "latency_p95_s", Query: `histogram_quantile(0.95, sum(rate(loxilb_agent_schedule_duration_seconds_bucket{instance="%s"}[5m])) by (le))`},
	{Name: "throughput_rps", Query: `sum(rate(loxilb_agent_requests_total{instance="%s"}[5m]))`},
	{Name: "health_score", Query: `avg(loxilb_agent_gpu_health_score_overall{instance="%s"})`},
}

// metricNameToComparison maps short names to their comparison metric definitions
var metricNameToComparison = func() map[string]comparisonMetric {
	m := make(map[string]comparisonMetric, len(defaultComparisonMetrics))
	shortNames := []string{"gpu_util", "memory_used", "temperature", "latency", "throughput", "health_score"}
	for i, cm := range defaultComparisonMetrics {
		m[shortNames[i]] = cm
	}
	return m
}()

// HandleCompareAgents handles the compare_agents tool call
func HandleCompareAgents(deps *AgentToolDeps) func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		metricsInput := request.GetString("metrics", "")
		nodesInput := request.GetString("nodes", "")

		// Resolve nodes
		var agents []discovery.AgentEndpoint
		if nodesInput != "" {
			for _, nodeName := range strings.Split(nodesInput, ",") {
				nodeName = strings.TrimSpace(nodeName)
				if agent, ok := deps.Registry.GetAgent(nodeName); ok {
					agents = append(agents, *agent)
				}
			}
		} else {
			agents = deps.Registry.GetHealthyAgents()
		}

		if len(agents) == 0 {
			return mcp.NewToolResultError("no agents found for comparison"), nil
		}

		// Resolve metrics
		var selectedMetrics []comparisonMetric
		if metricsInput != "" {
			for _, name := range strings.Split(metricsInput, ",") {
				name = strings.TrimSpace(name)
				if cm, ok := metricNameToComparison[name]; ok {
					selectedMetrics = append(selectedMetrics, cm)
				}
			}
		}
		if len(selectedMetrics) == 0 {
			selectedMetrics = defaultComparisonMetrics
		}

		// Query all metrics for all agents in parallel
		type nodeResult struct {
			Node    string
			Address string
			Healthy bool
			Metrics map[string]float64
		}

		results := make([]nodeResult, len(agents))
		var wg sync.WaitGroup
		for i, agent := range agents {
			wg.Add(1)
			go func(idx int, a discovery.AgentEndpoint) {
				defer wg.Done()
				escapedAddr := escapePromQLLabel(a.Address)
				nr := nodeResult{
					Node:    a.Node,
					Address: a.Address,
					Healthy: a.Healthy,
					Metrics: make(map[string]float64),
				}
				for _, cm := range selectedMetrics {
					query := fmt.Sprintf(cm.Query, escapedAddr)
					if val, err := deps.PromClient.GetMetricValue(ctx, query); err == nil {
						if f, e := strconv.ParseFloat(val, 64); e == nil && !math.IsNaN(f) {
							nr.Metrics[cm.Name] = f
						}
					}
				}
				results[idx] = nr
			}(i, agent)
		}
		wg.Wait()

		// Build per-node comparison entries
		nodeEntries := make([]map[string]any, 0, len(results))
		for _, nr := range results {
			entry := map[string]any{
				"node":    nr.Node,
				"address": nr.Address,
				"healthy": nr.Healthy,
				"metrics": nr.Metrics,
			}
			nodeEntries = append(nodeEntries, entry)
		}

		// Compute cross-node statistics per metric
		stats := make(map[string]map[string]any, len(selectedMetrics))
		for _, cm := range selectedMetrics {
			vals := make([]float64, 0, len(results))
			for _, nr := range results {
				if v, ok := nr.Metrics[cm.Name]; ok {
					vals = append(vals, v)
				}
			}
			stats[cm.Name] = computeCrossNodeStats(vals)
		}

		// Identify outliers (nodes significantly deviating from mean)
		var outliers []map[string]any
		for _, cm := range selectedMetrics {
			s := stats[cm.Name]
			avg, _ := s["avg"].(float64)
			stddev, _ := s["stddev"].(float64)
			if stddev == 0 {
				continue
			}
			for _, nr := range results {
				if v, ok := nr.Metrics[cm.Name]; ok {
					zScore := (v - avg) / stddev
					if zScore > 2.0 || zScore < -2.0 {
						direction := "below_normal"
						if zScore > 0 {
							direction = "above_normal"
						}
						outliers = append(outliers, map[string]any{
							"node":      nr.Node,
							"metric":    cm.Name,
							"value":     math.Round(v*1000) / 1000,
							"z_score":   math.Round(zScore*100) / 100,
							"direction": direction,
						})
					}
				}
			}
		}

		response := map[string]any{
			"node_count": len(nodeEntries),
			"nodes":      nodeEntries,
			"statistics": stats,
			"outliers":   outliers,
		}

		jsonBytes, err := json.MarshalIndent(response, "", "  ")
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("failed to marshal response: %v", err)), nil
		}
		return mcp.NewToolResultText(string(jsonBytes)), nil
	}
}

// computeCrossNodeStats computes min, max, avg, stddev for a slice of values
func computeCrossNodeStats(vals []float64) map[string]any {
	if len(vals) == 0 {
		return map[string]any{"count": 0}
	}

	minVal := vals[0]
	maxVal := vals[0]
	sum := 0.0
	for _, v := range vals {
		sum += v
		if v < minVal {
			minVal = v
		}
		if v > maxVal {
			maxVal = v
		}
	}

	avg := sum / float64(len(vals))

	var sqDiffSum float64
	for _, v := range vals {
		diff := v - avg
		sqDiffSum += diff * diff
	}
	stddev := math.Sqrt(sqDiffSum / float64(len(vals)))

	return map[string]any{
		"count":  len(vals),
		"min":    math.Round(minVal*1000) / 1000,
		"max":    math.Round(maxVal*1000) / 1000,
		"avg":    math.Round(avg*1000) / 1000,
		"stddev": math.Round(stddev*1000) / 1000,
	}
}
