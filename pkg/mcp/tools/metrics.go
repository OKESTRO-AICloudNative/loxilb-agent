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
	"strings"
	"time"

	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/mcp/clients"
	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/mcp/discovery"
	"github.com/mark3labs/mcp-go/mcp"
)

// escapePromQLLabel escapes a label value for safe use in PromQL exact match.
// This prevents PromQL injection via crafted agent addresses.
func escapePromQLLabel(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	s = strings.ReplaceAll(s, "\n", `\n`)
	return s
}

// Metric name mappings from existing prometheus exporters
var metricQueries = map[string]string{
	// GPU metrics (from pkg/gpumon/prometheus.go)
	"gpu_temperature":  `loxilb_agent_gpu_temperature_celsius{instance="%s"}`,
	"gpu_utilization":  `loxilb_agent_gpu_utilization_percent{instance="%s"}`,
	"gpu_memory_used":  `loxilb_agent_gpu_memory_used_bytes{instance="%s"}`,
	"gpu_memory_total": `loxilb_agent_gpu_memory_total_bytes{instance="%s"}`,
	"gpu_power":        `loxilb_agent_gpu_power_watts{instance="%s"}`,
	"gpu_health":       `loxilb_agent_gpu_health_score_overall{instance="%s"}`,

	// Common probe metrics (from pkg/commonmon/metrics.go)
	"network_rtt":         `loxilb_agent_network_rtt_avg_ms{instance="%s"}`,
	"inference_latency":   `loxilb_agent_inference_latency_p99_ms{instance="%s"}`,
	"inference_throughput": `loxilb_agent_inference_requests_per_sec{instance="%s"}`,
	"network_errors":      `loxilb_agent_network_errors_total{instance="%s"}`,

	// AI/vLLM metrics (from pkg/aimon/common/metrics_registry.go)
	"request_duration": `loxilb_ai_request_duration_seconds{instance="%s"}`,
	"batch_size":       `loxilb_ai_batch_size{instance="%s"}`,
	"kv_cache_usage":   `loxilb_ai_kv_cache_hit_ratio{instance="%s"}`,
}

// allMetricCategories lists all available metric categories
var allMetricCategories = []string{
	"gpu_temperature", "gpu_utilization", "gpu_memory_used", "gpu_memory_total",
	"gpu_power", "gpu_health",
	"network_rtt", "inference_latency", "inference_throughput", "network_errors",
	"request_duration", "batch_size", "kv_cache_usage",
}

// NewGetCurrentMetricsTool creates the get_current_metrics MCP tool definition
func NewGetCurrentMetricsTool() mcp.Tool {
	return mcp.NewTool("get_current_metrics",
		mcp.WithDescription(
			"Get current monitoring metrics from a loxilb-ebpf-agent node. "+
				"Queries Prometheus for GPU, network, and AI inference metrics. "+
				"Available metric categories: gpu_temperature, gpu_utilization, gpu_memory_used, "+
				"gpu_memory_total, gpu_power, gpu_health, network_rtt, inference_latency, "+
				"inference_throughput, network_errors, request_duration, batch_size, kv_cache_usage",
		),
		mcp.WithString("node",
			mcp.Required(),
			mcp.Description("Target agent node name"),
		),
		mcp.WithArray("metrics",
			mcp.Description("List of metric categories to query. If empty, returns all available metrics"),
		),
		mcp.WithString("time_range",
			mcp.Description("Time range for metrics (e.g., '5m', '1h', '24h'). If empty, returns current instant values"),
		),
	)
}

// MetricsToolDeps holds dependencies for the metrics tool handler
type MetricsToolDeps struct {
	Registry   *discovery.AgentRegistry
	PromClient *clients.PrometheusClient
}

// HandleGetCurrentMetrics handles the get_current_metrics tool call
func HandleGetCurrentMetrics(deps *MetricsToolDeps) func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		node, err := request.RequireString("node")
		if err != nil {
			return mcp.NewToolResultError("'node' parameter is required"), nil
		}

		// Resolve agent from registry
		agent, ok := deps.Registry.GetAgent(node)
		if !ok {
			return mcp.NewToolResultError(fmt.Sprintf("agent node '%s' not found in registry", node)), nil
		}

		// Determine which metrics to query
		requestedMetrics := request.GetStringSlice("metrics", allMetricCategories)

		timeRange := request.GetString("time_range", "")

		// Query each metric
		results := make(map[string]any)
		var errors []string

		for _, metricName := range requestedMetrics {
			queryTemplate, ok := metricQueries[metricName]
			if !ok {
				errors = append(errors, fmt.Sprintf("unknown metric: %s", metricName))
				continue
			}

			query := fmt.Sprintf(queryTemplate, escapePromQLLabel(agent.Address))

			if timeRange != "" {
				// Range query
				duration, err := parseDuration(timeRange)
				if err != nil {
					errors = append(errors, fmt.Sprintf("invalid time_range '%s': %v", timeRange, err))
					continue
				}
				end := time.Now()
				start := end.Add(-duration)
				step := duration / 60 // ~60 data points
				if step < time.Second {
					step = time.Second
				}

				resp, err := deps.PromClient.QueryRange(ctx, query, start, end, step)
				if err != nil {
					errors = append(errors, fmt.Sprintf("%s: %v", metricName, err))
					continue
				}
				results[metricName] = resp.Data.Result
			} else {
				// Instant query
				resp, err := deps.PromClient.QueryInstant(ctx, query)
				if err != nil {
					errors = append(errors, fmt.Sprintf("%s: %v", metricName, err))
					continue
				}
				results[metricName] = resp.Data.Result
			}
		}

		response := map[string]any{
			"node":    node,
			"address": agent.Address,
			"healthy": agent.Healthy,
			"metrics": results,
		}
		if len(errors) > 0 {
			response["errors"] = errors
		}

		jsonBytes, err := json.MarshalIndent(response, "", "  ")
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("failed to marshal response: %v", err)), nil
		}

		return mcp.NewToolResultText(string(jsonBytes)), nil
	}
}

func parseDuration(s string) (time.Duration, error) {
	// Support Prometheus-style durations: 5m, 1h, 24h, 7d
	if strings.HasSuffix(s, "d") {
		s = strings.TrimSuffix(s, "d") + "h"
		// Multiply by 24 for days
		d, err := time.ParseDuration(s)
		if err != nil {
			return 0, err
		}
		return d * 24, nil
	}
	return time.ParseDuration(s)
}
