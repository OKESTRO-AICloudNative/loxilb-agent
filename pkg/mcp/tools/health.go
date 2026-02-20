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

// NewHealthCheckTool creates the health_check MCP tool definition
func NewHealthCheckTool() mcp.Tool {
	return mcp.NewTool("health_check",
		mcp.WithDescription(
			"Perform a health check on a loxilb-ebpf-agent node. "+
				"Returns health scores for various categories (probes, metrics, performance, resources). "+
				"Health scores range from 0.0 (unhealthy) to 1.0 (healthy) with routing recommendations.",
		),
		mcp.WithString("node",
			mcp.Required(),
			mcp.Description("Target agent node name"),
		),
		mcp.WithString("checks",
			mcp.Description("Comma-separated check categories: probes, metrics, performance, resources, all (default: all)"),
		),
	)
}

// HealthToolDeps holds dependencies for the health tool handler
type HealthToolDeps struct {
	Registry   *discovery.AgentRegistry
	PromClient *clients.PrometheusClient
}

// healthCheckResult represents a single health check category result
type healthCheckResult struct {
	Score          float64  `json:"score"`
	Status         string   `json:"status"`
	Details        string   `json:"details,omitempty"`
	Recommendations []string `json:"recommendations,omitempty"`
}

// HandleHealthCheck handles the health_check tool call
func HandleHealthCheck(deps *HealthToolDeps) func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		node, err := request.RequireString("node")
		if err != nil {
			return mcp.NewToolResultError("'node' parameter is required"), nil
		}

		agent, ok := deps.Registry.GetAgent(node)
		if !ok {
			return mcp.NewToolResultError(fmt.Sprintf("agent node '%s' not found in registry", node)), nil
		}

		checksStr := request.GetString("checks", "all")
		checks := parseChecks(checksStr)

		results := make(map[string]*healthCheckResult)
		var overallScore float64
		var count int

		for _, check := range checks {
			var result *healthCheckResult
			switch check {
			case "probes":
				result = checkProbes(ctx, deps.PromClient, agent)
			case "metrics":
				result = checkMetrics(ctx, deps.PromClient, agent)
			case "performance":
				result = checkPerformance(ctx, deps.PromClient, agent)
			case "resources":
				result = checkResources(ctx, deps.PromClient, agent)
			default:
				continue
			}
			results[check] = result
			overallScore += result.Score
			count++
		}

		if count > 0 {
			overallScore /= float64(count)
		}

		recommendation := "ROUTE_HERE"
		if overallScore < 0.3 {
			recommendation = "DO_NOT_ROUTE"
		} else if overallScore < 0.5 {
			recommendation = "AVOID"
		} else if overallScore < 0.7 {
			recommendation = "ROUTE_IF_NEEDED"
		}

		response := map[string]any{
			"node":           node,
			"address":        agent.Address,
			"agent_healthy":  agent.Healthy,
			"overall_score":  overallScore,
			"recommendation": recommendation,
			"checks":         results,
		}

		jsonBytes, err := json.MarshalIndent(response, "", "  ")
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("failed to marshal response: %v", err)), nil
		}

		return mcp.NewToolResultText(string(jsonBytes)), nil
	}
}

func parseChecks(s string) []string {
	if s == "all" || s == "" {
		return []string{"probes", "metrics", "performance", "resources"}
	}
	var checks []string
	for _, c := range splitAndTrim(s) {
		switch c {
		case "probes", "metrics", "performance", "resources":
			checks = append(checks, c)
		}
	}
	if len(checks) == 0 {
		return []string{"probes", "metrics", "performance", "resources"}
	}
	return checks
}

func splitAndTrim(s string) []string {
	var parts []string
	current := ""
	for _, c := range s {
		if c == ',' {
			if current != "" {
				parts = append(parts, current)
			}
			current = ""
		} else if c != ' ' {
			current += string(c)
		}
	}
	if current != "" {
		parts = append(parts, current)
	}
	return parts
}

func checkProbes(ctx context.Context, prom *clients.PrometheusClient, agent *discovery.AgentEndpoint) *healthCheckResult {
	result := &healthCheckResult{Score: 1.0, Status: "healthy"}

	// Check if agent is reachable
	if !agent.Healthy {
		result.Score = 0.0
		result.Status = "unhealthy"
		result.Details = "Agent health check failed"
		result.Recommendations = append(result.Recommendations, "Verify agent process is running")
		return result
	}

	// Check eBPF probe status via Prometheus
	val, err := prom.GetMetricValue(ctx, fmt.Sprintf(`loxilb_agent_collection_errors_total{instance="%s"}`, escapePromQLLabel(agent.Address)))
	if err == nil {
		errorCount, _ := strconv.ParseFloat(val, 64)
		if errorCount > 100 {
			result.Score = 0.3
			result.Status = "degraded"
			result.Details = fmt.Sprintf("High collection error count: %.0f", errorCount)
			result.Recommendations = append(result.Recommendations, "Check eBPF probe health and kernel compatibility")
		} else if errorCount > 10 {
			result.Score = 0.7
			result.Status = "warning"
			result.Details = fmt.Sprintf("Elevated collection errors: %.0f", errorCount)
		}
	}

	return result
}

func checkMetrics(ctx context.Context, prom *clients.PrometheusClient, agent *discovery.AgentEndpoint) *healthCheckResult {
	result := &healthCheckResult{Score: 1.0, Status: "healthy"}

	// Check metric freshness - are metrics being collected?
	query := fmt.Sprintf(`time() - loxilb_agent_collection_duration_seconds{instance="%s"}`, escapePromQLLabel(agent.Address))
	val, err := prom.GetMetricValue(ctx, query)
	if err != nil {
		result.Score = 0.5
		result.Status = "unknown"
		result.Details = "Unable to determine metric freshness"
		result.Recommendations = append(result.Recommendations, "Verify Prometheus is scraping the agent")
		return result
	}

	staleness, _ := strconv.ParseFloat(val, 64)
	if staleness > 60 {
		result.Score = 0.3
		result.Status = "stale"
		result.Details = fmt.Sprintf("Metrics are %.0f seconds old", staleness)
		result.Recommendations = append(result.Recommendations, "Check agent collection pipeline")
	} else if staleness > 30 {
		result.Score = 0.7
		result.Status = "warning"
		result.Details = fmt.Sprintf("Metrics are %.0f seconds old", staleness)
	}

	return result
}

func checkPerformance(ctx context.Context, prom *clients.PrometheusClient, agent *discovery.AgentEndpoint) *healthCheckResult {
	result := &healthCheckResult{Score: 1.0, Status: "healthy"}

	// Check GPU health score
	val, err := prom.GetMetricValue(ctx, fmt.Sprintf(`loxilb_agent_gpu_health_score_overall{instance="%s"}`, escapePromQLLabel(agent.Address)))
	if err == nil {
		healthScore, _ := strconv.ParseFloat(val, 64)
		result.Score = healthScore

		if healthScore < 0.3 {
			result.Status = "critical"
			result.Recommendations = append(result.Recommendations, "GPU performance critically degraded, consider removing from rotation")
		} else if healthScore < 0.5 {
			result.Status = "degraded"
			result.Recommendations = append(result.Recommendations, "GPU performance degraded, monitor closely")
		} else if healthScore < 0.7 {
			result.Status = "warning"
		}
	} else {
		result.Score = 0.5
		result.Status = "unknown"
		result.Details = "GPU health score unavailable"
	}

	// Check inference latency
	latVal, err := prom.GetMetricValue(ctx, fmt.Sprintf(`loxilb_agent_inference_latency_p99_ms{instance="%s"}`, escapePromQLLabel(agent.Address)))
	if err == nil {
		latency, _ := strconv.ParseFloat(latVal, 64)
		if latency > 1000 {
			result.Score *= 0.5
			result.Recommendations = append(result.Recommendations, fmt.Sprintf("High P99 inference latency: %.0fms", latency))
		} else if latency > 500 {
			result.Score *= 0.8
			result.Recommendations = append(result.Recommendations, fmt.Sprintf("Elevated P99 inference latency: %.0fms", latency))
		}
	}

	result.Details = fmt.Sprintf("Performance score: %.2f", result.Score)
	return result
}

func checkResources(ctx context.Context, prom *clients.PrometheusClient, agent *discovery.AgentEndpoint) *healthCheckResult {
	result := &healthCheckResult{Score: 1.0, Status: "healthy"}

	// Check GPU memory utilization
	usedVal, err := prom.GetMetricValue(ctx, fmt.Sprintf(`loxilb_agent_gpu_memory_used_bytes{instance="%s"}`, escapePromQLLabel(agent.Address)))
	totalVal, err2 := prom.GetMetricValue(ctx, fmt.Sprintf(`loxilb_agent_gpu_memory_total_bytes{instance="%s"}`, escapePromQLLabel(agent.Address)))

	if err == nil && err2 == nil {
		used, _ := strconv.ParseFloat(usedVal, 64)
		total, _ := strconv.ParseFloat(totalVal, 64)
		if total > 0 {
			utilization := used / total
			result.Score = 1.0 - utilization
			if utilization > 0.95 {
				result.Status = "critical"
				result.Recommendations = append(result.Recommendations, fmt.Sprintf("GPU memory nearly full: %.1f%% used", utilization*100))
			} else if utilization > 0.85 {
				result.Status = "warning"
				result.Recommendations = append(result.Recommendations, fmt.Sprintf("GPU memory high: %.1f%% used", utilization*100))
			}
			result.Details = fmt.Sprintf("GPU memory: %.1f%% used (%.0f / %.0f bytes)", utilization*100, used, total)
		}
	} else {
		result.Score = 0.5
		result.Status = "unknown"
		result.Details = "GPU memory metrics unavailable"
	}

	// Check GPU temperature
	tempVal, err := prom.GetMetricValue(ctx, fmt.Sprintf(`loxilb_agent_gpu_temperature_celsius{instance="%s"}`, escapePromQLLabel(agent.Address)))
	if err == nil {
		temp, _ := strconv.ParseFloat(tempVal, 64)
		if temp > 90 {
			result.Score *= 0.3
			result.Recommendations = append(result.Recommendations, fmt.Sprintf("GPU temperature critical: %.0f°C", temp))
		} else if temp > 80 {
			result.Score *= 0.7
			result.Recommendations = append(result.Recommendations, fmt.Sprintf("GPU temperature elevated: %.0f°C", temp))
		}
	}

	return result
}
